//go:build darwin

package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	testApprovedMark = "01c3;5f000000;Safari;11111111-2222-3333-4444-555555555555"
	testExpectedMark = "0183;5f000000;Safari;11111111-2222-3333-4444-555555555555"
)

func setTestMark(t *testing.T, path string, mark string) {
	t.Helper()
	if err := unix.Setxattr(path, quarantineAttribute, []byte(mark), 0); err != nil {
		t.Fatal(err)
	}
}

func testMark(t *testing.T, path string) string {
	t.Helper()
	value := make([]byte, 512)
	size, err := unix.Lgetxattr(path, quarantineAttribute, value)
	if errors.Is(err, unix.ENOATTR) {
		return ""
	}
	if err != nil {
		t.Fatalf("read mark of %s: %v", path, err)
	}
	return string(value[:size])
}

func assertMarks(t *testing.T, root string, want map[string]string) {
	t.Helper()
	for name, mark := range want {
		if got := testMark(t, filepath.Join(root, name)); got != mark {
			t.Errorf("mark of %q = %q, want %q", name, got, mark)
		}
	}
}

func TestWithoutQuarantineApproval(t *testing.T) {
	for value, want := range map[string]string{
		testApprovedMark: testExpectedMark, testExpectedMark: testExpectedMark,
		"0041": "0001;", "garbage": "garbage", "": "",
	} {
		if got := string(withoutQuarantineApproval([]byte(value))); got != want {
			t.Errorf("withoutQuarantineApproval(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestArchiveExtractionKeepsQuarantine(t *testing.T) {
	entries := []tarEntry{
		{name: "Tool.app/", typeflag: '5', dirMode: 0o555},
		{name: "Tool.app/run", contents: "program"},
		{name: "existing/new.txt", contents: "new"},
	}
	for name, create := range map[string]func(string){
		"a.zip": func(path string) {
			createStructuredZip(t, path, map[string]string{"Tool.app/run": "program", "existing/new.txt": "new"})
		},
		"a.tar":    func(path string) { createTar(t, path, entries) },
		"a.tar.gz": func(path string) { createTarGzip(t, path, entries) },
	} {
		for _, attributes := range []ExtendedAttributePolicy{ExtendedAttributesNative, ExtendedAttributesNever} {
			t.Run(name+"/"+string(attributes), func(t *testing.T) {
				root := t.TempDir()
				archivePath := filepath.Join(root, name)
				create(archivePath)
				setTestMark(t, archivePath, testApprovedMark)
				target := filepath.Join(root, "target")
				mustMkdir(t, target)
				mustMkdir(t, filepath.Join(target, "existing"))
				t.Cleanup(func() { _ = os.Chmod(filepath.Join(target, "Tool.app"), 0o755) })
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
				session := openArchiveExtractionFixture(t, browser, archivePath)
				terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
					ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
					TargetPath: target, ConflictPolicy: FileConflictSkip,
					Workers: 2, Queue: FileOperationQueueImmediate,
					Behavior: FileOperationBehavior{ExtendedAttributes: attributes, VerifyAfterWrite: true, SyncBeforeCommit: true},
				})
				if terminal.Status != FileOperationStatusCompleted || len(terminal.Issues) != 0 {
					t.Fatalf("terminal = %#v", terminal)
				}
				assertMarks(t, target, map[string]string{
					"Tool.app": testExpectedMark, "Tool.app/run": testExpectedMark,
					"existing": "", "existing/new.txt": testExpectedMark,
				})
				assertNoCopyTemps(t, target)
			})
		}
	}
}

func TestArchiveExtractionQuarantineOtherShapes(t *testing.T) {
	extract := func(t *testing.T, archivePath string, target string, policy FileConflictPolicy) FileOperationSnapshot {
		t.Helper()
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		return startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: policy, Workers: 1, Queue: FileOperationQueueImmediate,
		})
	}
	t.Run("program at the archive root, archive behind a symlink", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "Foo.app.zip")
		createStructuredZip(t, archivePath, map[string]string{"Contents/MacOS/foo": "program"})
		setTestMark(t, archivePath, testExpectedMark)
		link := filepath.Join(root, "link.zip")
		if err := os.Symlink(archivePath, link); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, "Foo.app")
		if terminal := extract(t, link, target, FileConflictSkip); terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertMarks(t, target, map[string]string{"": testExpectedMark, "Contents": testExpectedMark, "Contents/MacOS/foo": testExpectedMark})
	})
	t.Run("stream, overwrite and keep both", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "tool.gz")
		createGzipStream(t, archivePath, "tool", "program")
		setTestMark(t, archivePath, testExpectedMark)
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		mustWriteFile(t, filepath.Join(target, "tool"), []byte("old"))
		for _, policy := range []FileConflictPolicy{FileConflictKeepBoth, FileConflictOverwrite} {
			if terminal := extract(t, archivePath, target, policy); terminal.Status != FileOperationStatusCompleted {
				t.Fatalf("%s terminal = %#v", policy, terminal)
			}
		}
		assertMarks(t, target, map[string]string{"tool": testExpectedMark, "tool (2)": testExpectedMark})
	})
	t.Run("no mark on the archive", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "a.zip")
		createStructuredZip(t, archivePath, map[string]string{"folder/a.txt": "a"})
		target := filepath.Join(root, "target")
		if terminal := extract(t, archivePath, target, FileConflictSkip); terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertMarks(t, target, map[string]string{"folder": "", "folder/a.txt": ""})
	})
}

func TestArchiveCopyKeepsQuarantinePerArchive(t *testing.T) {
	root := t.TempDir()
	marked, plain, local := filepath.Join(root, "marked.zip"), filepath.Join(root, "plain.zip"), filepath.Join(root, "local.txt")
	createStructuredZip(t, marked, map[string]string{"Tool.app/run": "program"})
	createStructuredZip(t, plain, map[string]string{"docs/readme.txt": "text"})
	mustWriteFile(t, local, []byte("local"))
	setTestMark(t, marked, testApprovedMark)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	first := openArchiveCopyFixture(t, browser, marked)
	second := openArchiveCopyFixture(t, browser, plain)
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: archiveVirtualPath(first.SessionID, "Tool.app")},
			{Path: archiveVirtualPath(second.SessionID, "docs")},
			{Path: local},
		}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("copy = %#v", result)
	}
	assertMarks(t, target, map[string]string{
		"Tool.app": testExpectedMark, "Tool.app/run": testExpectedMark,
		"docs": "", "docs/readme.txt": "", "local.txt": "",
	})
}

func TestNestedArchiveKeepsOutermostQuarantineWithoutTheOuterFile(t *testing.T) {
	root := t.TempDir()
	inner, outer := filepath.Join(root, "inner.zip"), filepath.Join(root, "outer.zip")
	createStructuredZip(t, inner, map[string]string{"run": "program"})
	contents, err := os.ReadFile(inner)
	if err != nil {
		t.Fatal(err)
	}
	createZipWithBytes(t, outer, map[string][]byte{"inner.zip": contents})
	setTestMark(t, outer, testExpectedMark)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, outer)
	started := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archiveVirtualPath(opened.SessionID, "inner.zip")})
	nested := waitForArchiveBrowseIndexStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if err := os.Remove(outer); err != nil {
		t.Fatal(err)
	}
	copied, extracted := filepath.Join(root, "copied"), filepath.Join(root, "extracted")
	mustMkdir(t, copied)
	copyResult := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: archiveVirtualPath(nested.SessionID, "run")}}},
		TargetPath: copied, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	extractResult := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(nested.SessionID, ""), Scope: archiveExtractionAll,
		TargetPath: extracted, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if copyResult.Status != FileOperationStatusCompleted || extractResult.Status != FileOperationStatusCompleted {
		t.Fatalf("copy = %#v\nextract = %#v", copyResult, extractResult)
	}
	assertMarks(t, root, map[string]string{"copied/run": testExpectedMark, "extracted/run": testExpectedMark})
}

func TestUnknownQuarantineStopsCopyAndExtract(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "a.zip")
	createStructuredZip(t, archivePath, map[string]string{"folder/a.txt": "a"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	session.Quarantine = archiveQuarantine{err: errors.New("mark unreadable")}
	copied, extracted := filepath.Join(root, "copied"), filepath.Join(root, "extracted")
	mustMkdir(t, copied)
	copyResult := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: archiveVirtualPath(session.ID, "folder")}}},
		TargetPath: copied, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	extractResult := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: extracted, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if !strings.Contains(joinIssueMessages(copyResult.Issues), "mark unreadable") || !strings.Contains(extractResult.Message, "mark unreadable") {
		t.Fatalf("copy = %#v\nextract = %#v", copyResult, extractResult)
	}
	assertPathMissing(t, filepath.Join(copied, "folder"))
	assertPathMissing(t, extracted)
}

func TestQuarantineLeavesNoCompanionOnOtherVolumes(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "a.zip")
	createStructuredZip(t, archivePath, map[string]string{"folder/a.txt": "a"})
	setTestMark(t, archivePath, testExpectedMark)
	target := filepath.Join(root, "target")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.nativeExtendedAttributes = func(string) bool { return false }
	session := openArchiveExtractionFixture(t, browser, archivePath)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || !terminal.HadIssueOrError || len(terminal.Issues) != 1 || !strings.Contains(terminal.Issues[0].Message, "download mark") {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertMarks(t, target, map[string]string{"folder": "", "folder/a.txt": ""})
}

func TestMarkNewDirectoryRemovesWhatItCannotMark(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "new")
	mustMkdir(t, directory)
	session := &fileOperationSession{}
	ops := operationFileOps{policy: NewNormalFilesystemPolicy()}
	if err := os.Chmod(directory, 0o555); err != nil {
		t.Fatal(err)
	}
	err := session.markNewDirectory([]byte(testExpectedMark), directory, ops, func(string) bool { return true })
	if err == nil {
		t.Fatal("a read-only directory was marked")
	}
	assertPathMissing(t, directory)
}

func TestArchiveOpenMarksEntryOfApprovedArchive(t *testing.T) {
	root := t.TempDir()
	source, destination := filepath.Join(root, "a.zip"), filepath.Join(root, "entry")
	mustWriteFile(t, source, nil)
	mustWriteFile(t, destination, nil)
	setTestMark(t, source, testApprovedMark)
	if err := propagateArchiveOpenQuarantine(context.Background(), source, destination); err != nil {
		t.Fatal(err)
	}
	assertMarks(t, root, map[string]string{"entry": testExpectedMark})
}
