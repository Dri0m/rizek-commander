package fsbrowser

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeArchiveBrowseEntryName(t *testing.T) {
	for _, test := range []struct {
		name, want string
		isDir      bool
		root       bool
		rejected   bool
	}{
		{name: "a/b.txt", want: "a/b.txt"},
		{name: "./a/./b.txt", want: "a/b.txt"},
		{name: "/abs//file", want: "abs/file"},
		{name: "dir/", want: "dir", isDir: true},
		{name: " lead and trail ", want: " lead and trail "},
		{name: `back\slash`, want: `back\slash`},
		{name: "./", root: true}, {name: ".", root: true}, {name: "/", root: true},
		{name: "../x", rejected: true}, {name: "a/../x", rejected: true}, {name: "..", rejected: true}, {name: "", rejected: true},
	} {
		got, isDir, err := normalizeArchiveBrowseEntryName(test.name)
		_, rejected := archiveEntryRejection(err)
		if rejected != test.rejected || (err == errArchiveEntryIsRoot) != test.root ||
			(err == nil && (got != test.want || isDir != test.isDir)) {
			t.Errorf("%q: got %q dir=%v err=%v", test.name, got, isDir, err)
		}
	}
}

func TestZipArchiveEntryNameSeparatorsAndEncoding(t *testing.T) {
	const windows, unix = uint16(0), uint16(3 << 8)
	for _, test := range []struct {
		name    string
		nonUTF8 bool
		creator uint16
		want    string
	}{
		{name: `dir\file.txt`, creator: windows, want: "dir/file.txt"},
		{name: `dir\file.txt`, creator: unix, want: `dir\file.txt`},
		{name: `dir/with\slash`, creator: windows, want: `dir/with\slash`},
		{name: "caf\x82.txt", nonUTF8: true, creator: windows, want: "café.txt"},
		{name: "café.txt", nonUTF8: true, creator: windows, want: "café.txt"},
	} {
		if got := zipArchiveEntryName(test.name, test.nonUTF8, test.creator); got != test.want {
			t.Errorf("%q: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestArchiveSymlinkStaysInside(t *testing.T) {
	for _, test := range []struct {
		position, target string
		want             bool
	}{
		{"link", "file", true}, {"a/link", "../file", true}, {"a/b/link", "../../file", true},
		{"link", "../file", false}, {"a/link", "../../file", false}, {"a/link", "b/../../../x", false},
		{"link", "/etc/hosts", false}, {"link", "", false}, {"link", `C:\x`, false},
		// A name before ".." may itself be a link, so it is never crossed.
		{"b", "a/..", false}, {"e", "sub/d/../../evil", false}, {"a/b/link", "../x/../../y", false},
		{"a", ".", true}, {"sub/d", "../sub", true}, {"a/link", "./../x", true}, {"a/link", "..", true},
	} {
		if got := archiveSymlinkStaysInside(test.position, test.target); got != test.want {
			t.Errorf("%s -> %s: got %v", test.position, test.target, got)
		}
	}
}

func TestArchiveIndexToleratesWhatTarballsContain(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "rootfs.tar")
	createTar(t, archivePath, []tarEntry{
		{name: "./", typeflag: tar.TypeDir},
		{name: "./etc/", typeflag: tar.TypeDir},
		{name: "./etc/hosts", contents: "hosts"},
		{name: "./etc/mtab", typeflag: tar.TypeSymlink, linkname: "/proc/mounts"},
		{name: "./etc/up", typeflag: tar.TypeSymlink, linkname: "../../../outside"},
		{name: "./dev/null", typeflag: tar.TypeChar},
		{name: "./dev/sda", typeflag: tar.TypeBlock},
		{name: "./run/pipe", typeflag: tar.TypeFifo},
		{name: `./odd\name`, contents: "odd"},
		{name: "./ spaced ", contents: "spaced"},
		{name: "./etc/hosts.link", typeflag: tar.TypeLink, linkname: "etc/hosts"},
		{name: "./etc/hosts", contents: "second"},
		{name: "../escape", contents: "escape"},
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	kinds := map[string]FileKind{
		"etc": FileKindDirectory, "etc/hosts": FileKindRegular, "etc/mtab": FileKindSymlink, "etc/up": FileKindSymlink,
		"dev/null": FileKindCharDevice, "dev/sda": FileKindBlockDevice, "run/pipe": FileKindFIFO,
		`odd\name`: FileKindRegular, " spaced ": FileKindRegular,
	}
	for entryPath, kind := range kinds {
		node, found, err := session.Index.lookup(entryPath)
		if err != nil || !found || node.Kind != kind {
			t.Errorf("%q: node=%#v found=%v err=%v", entryPath, node, found, err)
		}
	}
	if node, _, _ := session.Index.lookup("etc/mtab"); node == nil || node.LinkTarget != "/proc/mounts" {
		t.Errorf("absolute link target is not listed verbatim: %#v", node)
	}
	// Only the path with ".." is left out. The hard link is a file of its
	// own with the content its target had at that point; the second
	// etc/hosts replaces the first (TAR: the last entry wins).
	rejected := session.Index.rejected
	if rejected.Total != 1 || !strings.Contains(rejected.summary(), "1 entry") {
		t.Fatalf("rejected = %#v", rejected)
	}
	if node, found, _ := session.Index.lookup("etc/hosts.link"); !found || node.Kind != FileKindRegular || node.Size != int64(len("hosts")) || node.LinkOrdinal == 0 {
		t.Fatalf("hard link node = %#v", node)
	}
	if node, found, _ := session.Index.lookup("etc/hosts"); !found || node.Size != int64(len("second")) {
		t.Fatalf("last entry did not win: %#v", node)
	}

	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	// Five entries are skipped with an issue each: two links that leave the
	// target and three special files. The rest is extracted.
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 5 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "etc", "hosts"), "second")
	assertFileContents(t, filepath.Join(target, "etc", "hosts.link"), "hosts")
	assertFileContents(t, filepath.Join(target, `odd\name`), "odd")
	assertFileContents(t, filepath.Join(target, " spaced "), "spaced")
	for _, name := range []string{"etc/mtab", "etc/up", "dev/null", "dev/sda", "run/pipe"} {
		assertPathMissing(t, filepath.Join(target, name))
	}
	assertPathMissing(t, filepath.Join(root, "escape"))
}

func TestStreamArchiveEntryNameUsesTheBaseName(t *testing.T) {
	source := archiveBrowseSource{Name: "data.txt.gz", Format: archiveFormatForTest(t, "data.txt.gz")}
	for header, want := range map[string]string{
		"": "data.txt", "plain.txt": "plain.txt", "dir/inner.txt": "inner.txt",
		`C:\dir\inner.txt`: "inner.txt", "/abs/inner.txt": "inner.txt", "dir/": "data.txt", "..": "data.txt",
	} {
		got, err := streamArchiveEntryName(source, header)
		if err != nil || got != want {
			t.Errorf("header %q: got %q, %v; want %q", header, got, err, want)
		}
	}
}

func archiveFormatForTest(t *testing.T, name string) archiveFormatInfo {
	t.Helper()
	format, err := detectArchiveFormat(name)
	if err != nil {
		t.Fatal(err)
	}
	return format
}

func TestTarHardLinksAreIndependentCopies(t *testing.T) {
	for _, suffix := range []string{".tar", ".tar.gz"} {
		root := t.TempDir()
		archivePath := filepath.Join(root, "links"+suffix)
		entries := []tarEntry{
			{name: "data/original.bin", contents: "payload"},
			{name: "data/link-a", typeflag: tar.TypeLink, linkname: "data/original.bin"},
			{name: "data/link-b", typeflag: tar.TypeLink, linkname: "./data/link-a"},
			{name: "other/link-c", typeflag: tar.TypeLink, linkname: "data/original.bin"},
			{name: "data/original.bin", contents: "replaced later"},
			{name: "broken", typeflag: tar.TypeLink, linkname: "missing"},
			{name: "to-dir", typeflag: tar.TypeLink, linkname: "data"},
		}
		if suffix == ".tar" {
			createTar(t, archivePath, entries)
		} else {
			createTarGzip(t, archivePath, entries)
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		if session.Index.rejected.Total != 2 {
			t.Fatalf("%s: rejected = %#v", suffix, session.Index.rejected)
		}

		// Everything: three links share one content with a replaced original.
		all := filepath.Join(root, "all")
		mustMkdir(t, all)
		result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: all, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if result.Progress.FailedFiles != 0 || result.Progress.CompletedFiles != 4 {
			t.Fatalf("%s: extract all = %#v", suffix, result)
		}
		assertFileContents(t, filepath.Join(all, "data", "original.bin"), "replaced later")
		for _, link := range []string{"data/link-a", "data/link-b", "other/link-c"} {
			assertFileContents(t, filepath.Join(all, link), "payload")
		}
		// Independent copies, not links to each other.
		mustWriteFile(t, filepath.Join(all, "data", "link-a"), []byte("changed"))
		assertFileContents(t, filepath.Join(all, "data", "link-b"), "payload")

		// The random reader finds the link's content too.
		reader, err := browser.openArchiveEntryReader(archiveVirtualPath(session.ID, "other/link-c"))
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil || string(content) != "payload" {
			t.Fatalf("%s: link content = %q, %v", suffix, content, err)
		}
	}
}

func TestTarNamesThatAreNotUTF8AreRejectedNotMangled(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bytes.tar")
	createTar(t, archivePath, []tarEntry{
		{name: "bad\xff\xfename/file", contents: "x"},
		{name: "link", typeflag: tar.TypeSymlink, linkname: "bad\xfftarget"},
		{name: "kept.txt", contents: "kept"},
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	if _, found, err := session.Index.lookup("kept.txt"); err != nil || !found || session.Index.rejected.Total != 2 {
		t.Fatalf("found=%v err=%v rejected=%#v", found, err, session.Index.rejected)
	}
}

func TestManyTarHardLinksToOneFileNeedOnePass(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "links.tar.gz")
	entries := []tarEntry{{name: "original", contents: "payload"}}
	for index := 0; index < 20; index++ {
		entries = append(entries, tarEntry{name: fmt.Sprintf("link-%02d", index), typeflag: tar.TypeLink, linkname: "original"})
	}
	createTarGzip(t, archivePath, entries)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	opens := 0
	browser.archiveExtractionHooks.openSource = func(source archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error) {
		opens++
		return browser.openArchiveBrowseSourceFile(source)
	}
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || result.Progress.CompletedFiles != 21 || opens != 1 {
		t.Fatalf("opens = %d, result = %#v", opens, result)
	}
	assertFileContents(t, filepath.Join(target, "link-19"), "payload")
}
