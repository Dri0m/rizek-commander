package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DataDog/zstd"
)

func TestArchiveExtractionAllSupportedFormats(t *testing.T) {
	containerEntries := []tarEntry{
		{name: "folder/", typeflag: tar.TypeDir},
		{name: "folder/nested.txt", contents: "nested payload"},
		{name: "empty/", typeflag: tar.TypeDir},
		{name: "folder/link", typeflag: tar.TypeSymlink, linkname: "nested.txt"},
	}
	formats := []struct {
		name        string
		suffix      string
		create      func(*testing.T, string)
		wantPath    string
		want        string
		wantFiles   int64
		wantDirs    int64
		wantSymlink bool
	}{
		{name: "zip", suffix: ".zip", create: func(t *testing.T, target string) {
			createStructuredZip(t, target, map[string]string{"folder/nested.txt": "nested payload", "empty/.keep": "keep"})
		}, wantPath: "folder/nested.txt", want: "nested payload", wantFiles: 2, wantDirs: 2},
		{name: "tar", suffix: ".tar", create: func(t *testing.T, target string) { createTar(t, target, containerEntries) }, wantPath: "folder/nested.txt", want: "nested payload", wantFiles: 2, wantDirs: 2, wantSymlink: true},
		{name: "tar-gzip", suffix: ".tar.gz", create: func(t *testing.T, target string) { createTarGzip(t, target, containerEntries) }, wantPath: "folder/nested.txt", want: "nested payload", wantFiles: 2, wantDirs: 2, wantSymlink: true},
		{name: "tar-zstd", suffix: ".tar.zst", create: func(t *testing.T, target string) { createTarZstd(t, target, containerEntries) }, wantPath: "folder/nested.txt", want: "nested payload", wantFiles: 2, wantDirs: 2, wantSymlink: true},
		{name: "gzip", suffix: ".gz", create: func(t *testing.T, target string) { createGzipStream(t, target, "stream.txt", "gzip payload") }, wantPath: "stream.txt", want: "gzip payload", wantFiles: 1},
		{name: "zstd", suffix: ".zst", create: func(t *testing.T, target string) { createZstdStream(t, target, "zstd payload") }, wantPath: "source", want: "zstd payload", wantFiles: 1},
	}
	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "source"+tc.suffix)
			tc.create(t, archivePath)
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictSkip,
				Workers: 4, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompleted || terminal.Kind != FileOperationExtract ||
				terminal.Totals.Files != tc.wantFiles || terminal.Totals.Dirs != tc.wantDirs {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertFileContents(t, filepath.Join(target, filepath.FromSlash(tc.wantPath)), tc.want)
			if tc.wantSymlink {
				linkPath := filepath.Join(target, "folder", "link")
				info, err := os.Lstat(linkPath)
				if err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatalf("extracted link = %v, %v", info, err)
				}
				if link, err := os.Readlink(linkPath); err != nil || link != "nested.txt" {
					t.Fatalf("link target = %q, %v", link, err)
				}
			}
			assertNoCopyTemps(t, target)
			audit := archiveExtractionAudit(t, browser, terminal.OperationID)
			if audit.Kind != string(FileOperationExtract) || audit.Totals != terminal.Totals || audit.Progress != terminal.Progress {
				t.Fatalf("audit = %#v", audit)
			}
		})
	}
}

func TestArchiveExtractionCreatesMissingTargetDirectory(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"folder/item.txt": "payload"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "fixture")

	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})

	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "folder", "item.txt"), "payload")
	assertNoCopyTemps(t, target)
}

func TestDirectMultiArchiveExtractionCreatesArchiveNameFolders(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.zip")
	second := filepath.Join(root, "second.tar.gz")
	createStructuredZip(t, first, map[string]string{"item.txt": "first"})
	createTarGzip(t, second, []tarEntry{{name: "item.txt", contents: "second"}})
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		CreateArchiveFolders: true, Scope: archiveExtractionAll,
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: first, Name: "first.zip", Kind: string(FileKindRegular)},
			{Path: second, Name: "second.tar.gz", Kind: string(FileKindRegular)},
		}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 4, Queue: FileOperationQueueImmediate,
	})

	if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 2 || terminal.EffectiveWorkers != 1 {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "first", "item.txt"), "first")
	assertFileContents(t, filepath.Join(target, "second", "item.txt"), "second")
	if len(browser.archiveBrowseSessions) != 0 {
		t.Fatalf("owned archive sessions remain: %d", len(browser.archiveBrowseSessions))
	}
}

func TestDirectMultiArchiveExtractionNameClashFollowsConflictSetting(t *testing.T) {
	for _, folders := range []bool{false, true} {
		for policy, want := range map[FileConflictPolicy]map[string]string{
			FileConflictSkip:      {"same.txt": "first"},
			FileConflictOverwrite: {"same.txt": "second"},
			FileConflictKeepBoth:  {"same.txt": "first", "same (2).txt": "second"},
		} {
			t.Run(fmt.Sprintf("folders=%v/%s", folders, policy), func(t *testing.T) {
				root := t.TempDir()
				first := filepath.Join(root, "a", "one.zip")
				second := filepath.Join(root, "b", "one.zip")
				mustMkdir(t, filepath.Dir(first))
				mustMkdir(t, filepath.Dir(second))
				createStructuredZip(t, first, map[string]string{"same.txt": "first"})
				createStructuredZip(t, second, map[string]string{"same.txt": "second", "own.txt": "own"})
				target := filepath.Join(root, "target")
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

				terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
					Scope: archiveExtractionAll, CreateArchiveFolders: folders,
					Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
					TargetPath: target, ConflictPolicy: policy, Workers: 2, Queue: FileOperationQueueImmediate,
				})

				if terminal.Status == FileOperationStatusFailed || terminal.Progress.FailedFiles != 0 {
					t.Fatalf("terminal = %#v", terminal)
				}
				folder := target
				if folders {
					folder = filepath.Join(target, "one")
				}
				entries, err := os.ReadDir(folder)
				if err != nil || len(entries) != len(want)+1 {
					t.Fatalf("destination = %v, %v", entries, err)
				}
				assertFileContents(t, filepath.Join(folder, "own.txt"), "own")
				for name, contents := range want {
					assertFileContents(t, filepath.Join(folder, name), contents)
				}
				if len(browser.archiveBrowseSessions) != 0 {
					t.Fatalf("owned archive sessions remain: %d", len(browser.archiveBrowseSessions))
				}
			})
		}
	}
}

func TestDirectMultiArchiveExtractionSharesMissingTargetWithoutFolders(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.zip")
	second := filepath.Join(root, "second.zip")
	createStructuredZip(t, first, map[string]string{"first.txt": "first"})
	createStructuredZip(t, second, map[string]string{"second.txt": "second"})
	target := filepath.Join(root, "target")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		Scope: archiveExtractionAll,
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: first, Name: "first.zip", Kind: string(FileKindRegular)},
			{Path: second, Name: "second.zip", Kind: string(FileKindRegular)},
		}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})

	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "first.txt"), "first")
	assertFileContents(t, filepath.Join(target, "second.txt"), "second")
}

func TestDirectArchiveExtractionConsumesFrozenVirtualSelection(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.zip")
	second := filepath.Join(root, "second.zip")
	createStructuredZip(t, first, map[string]string{"first.txt": "first"})
	createStructuredZip(t, second, map[string]string{"second.txt": "second"})
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager})
	t.Cleanup(func() { _ = browser.Close() })
	result, err := manager.Open("archive-extract-frozen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.Append([]FileEntry{
		{Name: "first.zip", Path: first, Kind: string(FileKindRegular)},
		{Name: "second.zip", Path: second, Kind: string(FileKindRegular)},
	}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(result.id, result.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: operationSelectionKindArchiveExtract,
	})
	if frozen.Reference == nil || frozen.Error != "" {
		t.Fatalf("freeze result = %#v", frozen)
	}
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		Scope: archiveExtractionAll, Source: OperationSourceInput{SelectionRef: frozen.Reference},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.SourceSummary.SourceCount != 2 {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "first.txt"), "first")
	assertFileContents(t, filepath.Join(target, "second.txt"), "second")
}

func TestArchiveExtractionSFTPDestinationUsesWorkerCapAndStagedCommit(t *testing.T) {
	archiveRoot := t.TempDir()
	remoteRoot := t.TempDir()
	archivePath := filepath.Join(archiveRoot, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{
		"folder/a.txt": "alpha",
		"b.txt":        "bravo",
	})
	mustMkdir(t, filepath.Join(remoteRoot, "extract"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	session := openArchiveExtractionFixture(t, browser, archivePath)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/extract"),
		ConflictPolicy: FileConflictSkip, Workers: 8, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.RequestedWorkers != 8 || terminal.EffectiveWorkers != 8 {
		t.Fatalf("SFTP extraction snapshot = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "extract", "folder", "a.txt"), "alpha")
	assertFileContents(t, filepath.Join(remoteRoot, "extract", "b.txt"), "bravo")
	entries, err := os.ReadDir(filepath.Join(remoteRoot, "extract"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".rizek-") {
			t.Fatalf("staged extraction temp remained: %s", entry.Name())
		}
	}
}

func TestArchiveExtractionSFTPOverwriteWithoutSafeRenamePreservesExisting(t *testing.T) {
	root := t.TempDir()
	remoteRoot := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"existing.txt": "new"})
	mustMkdir(t, filepath.Join(remoteRoot, "extract"))
	mustWriteFile(t, filepath.Join(remoteRoot, "extract", "existing.txt"), []byte("kept"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", noReplaceArchiveRemoteFS{localRemoteFS{root: remoteRoot}})
	session := openArchiveExtractionFixture(t, browser, archivePath)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/extract"),
		ConflictPolicy: FileConflictOverwrite, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.SkippedFiles != 1 {
		t.Fatalf("unsafe SFTP overwrite result = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "extract", "existing.txt"), "kept")
	assertNoCopyTemps(t, filepath.Join(remoteRoot, "extract"))
}

func TestArchiveExtractionSFTPCancelRemovesOnlyOperationTemp(t *testing.T) {
	root := t.TempDir()
	remoteRoot := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"large.txt": strings.Repeat("x", 1<<20)})
	mustMkdir(t, filepath.Join(remoteRoot, "extract"))
	unrelated := filepath.Join(remoteRoot, "extract", ".rizek-copy-unrelated")
	mustWriteFile(t, unrelated, []byte("unrelated"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	session := openArchiveExtractionFixture(t, browser, archivePath)
	ready, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	browser.archiveExtractionHooks.beforeCheckpoint = func() {
		once.Do(func() {
			close(ready)
			<-release
		})
	}
	started, err := browser.startArchiveExtraction(archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/extract"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	browser.operationWG.Wait()
	terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
	if terminal.Status != FileOperationStatusCanceled {
		t.Fatalf("SFTP cancellation = %#v", terminal)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "extract", "large.txt"))
	assertFileContents(t, unrelated, "unrelated")
	assertOnlyUnrelatedExtractionTemp(t, filepath.Join(remoteRoot, "extract"), filepath.Base(unrelated))
}

func TestArchiveExtractionSFTPWriteFailureDoesNotCommitFinal(t *testing.T) {
	root := t.TempDir()
	remoteRoot := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"failed.txt": "payload"})
	mustMkdir(t, filepath.Join(remoteRoot, "extract"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", failingWriteArchiveRemoteFS{localRemoteFS{root: remoteRoot}})
	session := openArchiveExtractionFixture(t, browser, archivePath)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/extract"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.FailedFiles != 1 {
		t.Fatalf("SFTP write failure = %#v", terminal)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "extract", "failed.txt"))
	assertNoCopyTemps(t, filepath.Join(remoteRoot, "extract"))
}

type noReplaceArchiveRemoteFS struct{ localRemoteFS }

func (noReplaceArchiveRemoteFS) SupportsPosixRename() bool { return false }

type failingWriteArchiveRemoteFS struct{ localRemoteFS }

func (fsys failingWriteArchiveRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm os.FileMode) (remoteFile, error) {
	file, err := fsys.localRemoteFS.OpenFile(ctx, remotePath, flag, perm)
	if err != nil || flag&os.O_WRONLY == 0 {
		return file, err
	}
	return failingWriteArchiveRemoteFile{remoteFile: file}, nil
}

type failingWriteArchiveRemoteFile struct{ remoteFile }

func (failingWriteArchiveRemoteFile) Write([]byte) (int, error) {
	return 0, errors.New("injected SFTP write failure")
}

func TestArchiveExtractionSelectedFileAndDirectory(t *testing.T) {
	formats := []struct {
		name   string
		suffix string
		create func(*testing.T, string)
	}{
		{name: "zip", suffix: ".zip", create: func(t *testing.T, target string) {
			createStructuredZip(t, target, map[string]string{"folder/a.txt": "a", "folder/b.txt": "b", "other.txt": "other"})
		}},
		{name: "tar", suffix: ".tar", create: func(t *testing.T, target string) { createTar(t, target, extractionSelectionTarEntries()) }},
		{name: "tar-gzip", suffix: ".tar.gz", create: func(t *testing.T, target string) { createTarGzip(t, target, extractionSelectionTarEntries()) }},
		{name: "tar-zstd", suffix: ".tar.zst", create: func(t *testing.T, target string) { createTarZstd(t, target, extractionSelectionTarEntries()) }},
	}
	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "selected"+tc.suffix)
			tc.create(t, archivePath)
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)

			fileTarget := filepath.Join(root, "file-target")
			mustMkdir(t, fileTarget)
			fileTerminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionSelected,
				SelectedEntryIDs: []uint64{archiveExtractionEntryID(t, session, "folder/a.txt")},
				TargetPath:       fileTarget, ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
			})
			if fileTerminal.Status != FileOperationStatusCompleted || fileTerminal.Totals != (FileOperationTotals{Files: 1, Dirs: 1, Bytes: 1}) {
				t.Fatalf("selected file terminal = %#v", fileTerminal)
			}
			assertFileContents(t, filepath.Join(fileTarget, "folder", "a.txt"), "a")
			assertPathMissing(t, filepath.Join(fileTarget, "folder", "b.txt"))

			directoryTarget := filepath.Join(root, "directory-target")
			mustMkdir(t, directoryTarget)
			directoryID := archiveExtractionEntryID(t, session, "folder")
			directoryTerminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionSelected,
				SelectedEntryIDs: []uint64{directoryID, archiveExtractionEntryID(t, session, "folder/a.txt")},
				TargetPath:       directoryTarget, ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
			})
			if directoryTerminal.Status != FileOperationStatusCompleted || directoryTerminal.Totals.Files != 2 || directoryTerminal.Totals.Dirs != 1 {
				t.Fatalf("selected directory terminal = %#v", directoryTerminal)
			}
			assertFileContents(t, filepath.Join(directoryTarget, "folder", "a.txt"), "a")
			assertFileContents(t, filepath.Join(directoryTarget, "folder", "b.txt"), "b")
			assertPathMissing(t, filepath.Join(directoryTarget, "other.txt"))
		})
	}
}

func TestArchiveExtractionPreservesSupportedModeAndMtime(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "metadata.tar")
	fixed := time.Unix(1_650_000_000, 0)
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	if err := writer.WriteHeader(&tar.Header{Name: "folder/", Typeflag: tar.TypeDir, Mode: 0o750, ModTime: fixed}); err != nil {
		t.Fatal(err)
	}
	data := []byte("metadata")
	if err := writer.WriteHeader(&tar.Header{Name: "folder/file.txt", Typeflag: tar.TypeReg, Mode: 0o640, ModTime: fixed, Size: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	for _, expected := range []struct {
		path string
		mode os.FileMode
	}{{path: "folder", mode: 0o750}, {path: "folder/file.txt", mode: 0o640}} {
		info, err := os.Stat(filepath.Join(target, expected.path))
		if err != nil || info.Mode().Perm() != expected.mode || info.ModTime().Unix() != fixed.Unix() {
			t.Fatalf("metadata %s = %v, %v", expected.path, info, err)
		}
	}
}

func TestArchiveExtractionPublishesStableTotalsAndSharesLimiter(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "totals.zip")
	createOrderedStoredZip(t, archivePath, []namedPayload{{name: "a.bin", data: bytes.Repeat([]byte{'a'}, 32*1024)}, {name: "b.bin", data: bytes.Repeat([]byte{'b'}, 48*1024)}})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)

	firstWrite := make(chan struct{})
	releaseWrite := make(chan struct{})
	unblockReleaseWrite := sync.OnceFunc(func() { close(releaseWrite) })
	defer unblockReleaseWrite()
	var once sync.Once
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		return &firstDataWriteGate{WriteCloser: file, afterWrite: func() {
			once.Do(func() { close(firstWrite); <-releaseWrite })
		}}, tempPath, err
	}
	limiters := make(chan *byteRateLimiter, 2)
	browser.archiveExtractionHooks.beforeCopy = func(_ plannedLocalEntry, limiter *byteRateLimiter) { limiters <- limiter }
	started, err := browser.startArchiveExtraction(archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, SpeedLimitBytes: 1024 * 1024,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, firstWrite)
	atFirstWrite, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := FileOperationTotals{Files: 2, Bytes: 80 * 1024}
	if atFirstWrite.Status != FileOperationStatusRunning || atFirstWrite.Totals != wantTotals {
		t.Fatalf("first-write snapshot = %#v", atFirstWrite)
	}
	unblockReleaseWrite()
	browser.operationWG.Wait()
	terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
	if terminal.Status != FileOperationStatusCompleted || terminal.Totals != atFirstWrite.Totals {
		t.Fatalf("terminal = %#v", terminal)
	}
	firstLimiter, secondLimiter := <-limiters, <-limiters
	if firstLimiter == nil || firstLimiter != secondLimiter {
		t.Fatalf("ZIP workers did not share one limiter: %p %p", firstLimiter, secondLimiter)
	}
}

func TestArchiveExtractionConflictPoliciesAndIncompatibleKinds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		policy     FileConflictPolicy
		ask        bool
		want       string
		wantStatus FileOperationStatus
	}{
		{name: "skip", policy: FileConflictSkip, want: "old", wantStatus: FileOperationStatusCompleted},
		{name: "overwrite", policy: FileConflictOverwrite, want: "new", wantStatus: FileOperationStatusCompleted},
		{name: "ask-overwrite", policy: FileConflictAsk, ask: true, want: "new", wantStatus: FileOperationStatusCompleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "conflict.zip")
			createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("new")}})
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			mustWriteFile(t, filepath.Join(target, "file.txt"), []byte("old"))
			ready := make(chan struct{})
			if tc.ask {
				browser.archiveExtractionHooks.conflictReady = func() { close(ready) }
			}
			started, err := browser.startArchiveExtraction(archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: tc.policy, Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.ask {
				<-ready
				waiting := archiveExtractionSnapshot(t, browser, started.OperationID)
				if waiting.Status != FileOperationStatusWaitingConflict || !waiting.HadUserPrompt || waiting.Conflicts == nil {
					t.Fatalf("waiting conflict = %#v", waiting)
				}
				if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwrite); err != nil {
					t.Fatal(err)
				}
			}
			browser.operationWG.Wait()
			terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
			if terminal.Status != tc.wantStatus {
				t.Fatalf("terminal = %#v", terminal)
			}
			if tc.name == "skip" && (terminal.Progress.SkippedFiles != 1 || len(terminal.Issues) != 0 || terminal.HadIssueOrError) {
				t.Fatalf("expected skip result = %#v", terminal)
			}
			assertFileContents(t, filepath.Join(target, "file.txt"), tc.want)
		})
	}

	t.Run("incompatible regular over directory", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "incompatible.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("payload")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		mustMkdir(t, filepath.Join(target, "file.txt"))
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompletedWithErrors {
			t.Fatalf("terminal = %#v", terminal)
		}
		info, err := os.Stat(filepath.Join(target, "file.txt"))
		if err != nil || !info.IsDir() {
			t.Fatalf("incompatible directory was mutated: %v, %v", info, err)
		}
	})
}

func TestArchiveExtractionNeverWritesOrLinksOutsideTheTarget(t *testing.T) {
	// Nothing is written outside the extraction root and no symlink is
	// created that points outside it, whatever the archive contains.
	for _, tc := range []struct {
		name         string
		tar          bool
		create       func(*testing.T, string)
		wantStatus   FileOperationStatus
		wantFiles    map[string]string
		wantMissing  []string
		wantRejected int64
	}{
		{name: "dot-dot path", create: func(t *testing.T, target string) {
			createZip(t, target, map[string]string{"../escape.txt": "escape", "dir/../../escape.txt": "escape", "kept.txt": "kept"})
		}, wantStatus: FileOperationStatusCompleted, wantFiles: map[string]string{"kept.txt": "kept"}, wantRejected: 2},
		{name: "absolute path", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "/abs/file.txt", contents: "abs"}})
		}, wantStatus: FileOperationStatusCompleted, wantFiles: map[string]string{"abs/file.txt": "abs"}},
		{name: "duplicate path", create: func(t *testing.T, target string) {
			createZipWithByteEntries(t, target, []zipByteEntry{
				{name: "same.txt", contents: []byte("first")}, {name: "same.txt", contents: []byte("second")},
			})
		}, wantStatus: FileOperationStatusCompleted, wantFiles: map[string]string{"same.txt": "first"}, wantRejected: 1},
		{name: "escaping symlink", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{
				{name: "link", typeflag: tar.TypeSymlink, linkname: "../outside"},
				{name: "deep/link", typeflag: tar.TypeSymlink, linkname: "../../outside"},
				{name: "kept.txt", contents: "kept"},
			})
		}, wantStatus: FileOperationStatusCompletedWithErrors, wantFiles: map[string]string{"kept.txt": "kept"}, wantMissing: []string{"link", "deep/link"}},
		{name: "absolute symlink", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{
				{name: "link", typeflag: tar.TypeSymlink, linkname: "/etc/hosts"},
				{name: "inside", typeflag: tar.TypeSymlink, linkname: "kept.txt"},
				{name: "kept.txt", contents: "kept"},
			})
		}, wantStatus: FileOperationStatusCompletedWithErrors, wantFiles: map[string]string{"kept.txt": "kept", "inside": "kept"}, wantMissing: []string{"link"}},
		{name: "link routed through another link", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{
				{name: "a", typeflag: tar.TypeSymlink, linkname: "."},
				{name: "b", typeflag: tar.TypeSymlink, linkname: "a/.."},
				{name: "sub/d", typeflag: tar.TypeSymlink, linkname: "../sub"},
				{name: "e", typeflag: tar.TypeSymlink, linkname: "sub/d/../../outside"},
			})
		}, wantStatus: FileOperationStatusCompletedWithErrors, wantMissing: []string{"b", "e"}},
		{name: "write through an archive symlink", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{
				{name: "link", typeflag: tar.TypeSymlink, linkname: "../outside"},
				{name: "link/escape.txt", contents: "escape"},
			})
		}, wantStatus: FileOperationStatusCompletedWithErrors, wantMissing: []string{"link"}, wantRejected: 1},
		{name: "special files", tar: true, create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{
				{name: "pipe", typeflag: tar.TypeFifo}, {name: "device", typeflag: tar.TypeChar},
				{name: "kept.txt", contents: "kept"},
			})
		}, wantStatus: FileOperationStatusCompletedWithErrors, wantFiles: map[string]string{"kept.txt": "kept"}, wantMissing: []string{"pipe", "device"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "unsafe"+map[bool]string{true: ".tar", false: ".zip"}[tc.tar])
			tc.create(t, archivePath)
			mustMkdir(t, filepath.Join(root, "outside"))
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			marker := filepath.Join(target, "marker.txt")
			mustWriteFile(t, marker, []byte("preserved"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			if session.Index.rejected.Total != tc.wantRejected {
				t.Fatalf("rejected = %#v", session.Index.rejected)
			}
			result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if result.Status != tc.wantStatus {
				t.Fatalf("status = %s, issues = %#v", result.Status, result.Issues)
			}
			if tc.wantRejected > 0 && !strings.Contains(fmt.Sprintf("%#v", result.Issues), "cannot be represented") {
				t.Fatalf("rejected entries were not reported: %#v", result.Issues)
			}
			for name, contents := range tc.wantFiles {
				assertFileContents(t, filepath.Join(target, name), contents)
			}
			for _, name := range tc.wantMissing {
				if _, err := os.Lstat(filepath.Join(target, name)); !os.IsNotExist(err) {
					t.Fatalf("%s was created: %v", name, err)
				}
			}
			assertFileContents(t, marker, "preserved")
			assertPathMissing(t, filepath.Join(root, "escape.txt"))
			assertPathMissing(t, filepath.Join(root, "outside", "escape.txt"))
			// Every symlink that was created resolves inside the target.
			_ = filepath.WalkDir(target, func(entryPath string, entry os.DirEntry, err error) error {
				if err == nil && entry.Type()&os.ModeSymlink != 0 {
					link, _ := os.Readlink(entryPath)
					realTarget, _ := filepath.EvalSymlinks(target)
					resolved, resolveErr := filepath.EvalSymlinks(entryPath)
					if resolveErr != nil {
						// Dangling: judge where it would point.
						parent, _ := filepath.EvalSymlinks(filepath.Dir(entryPath))
						resolved = filepath.Clean(filepath.Join(parent, link))
					}
					if filepath.IsAbs(link) || !strings.HasPrefix(resolved+"/", realTarget+"/") {
						t.Errorf("symlink %s -> %s leaves the target", entryPath, link)
					}
				}
				return nil
			})
		})
	}

	t.Run("names the volume cannot tell apart", func(t *testing.T) {
		extract := func(t *testing.T, entries []namedPayload, policy FileConflictPolicy, caseSensitive bool) (FileOperationSnapshot, string) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "case.zip")
			createOrderedStoredZip(t, archivePath, entries)
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			browser.archiveExtractionHooks.caseSensitiveVolume = func(string) bool { return caseSensitive }
			session := openArchiveExtractionFixture(t, browser, archivePath)
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			return startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: policy, Workers: 2, Queue: FileOperationQueueImmediate,
			}), target
		}
		pair := []namedPayload{{name: "A.txt", data: []byte("upper")}, {name: "a.txt", data: []byte("lower")}, {name: "other.txt", data: []byte("other")}}

		// The later entry meets the earlier one like an existing file.
		terminal, target := extract(t, pair, FileConflictSkip, false)
		if terminal.Status != FileOperationStatusCompleted || terminal.Progress.CompletedFiles != 2 || terminal.Progress.SkippedFiles != 1 {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "A.txt"), "upper")
		assertFileContents(t, filepath.Join(target, "other.txt"), "other")

		// Keep both numbers the later one.
		terminal, target = extract(t, pair, FileConflictKeepBoth, false)
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("keep both = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "A.txt"), "upper")
		assertFileContents(t, filepath.Join(target, "a (2).txt"), "lower")

		terminal, target = extract(t, pair, FileConflictOverwrite, false)
		if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 2 || terminal.Progress.SkippedFiles != 1 {
			t.Fatalf("overwrite = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "a.txt"), "lower")

		// Folders merge.
		terminal, target = extract(t, []namedPayload{
			{name: "Dir/one.txt", data: []byte("one")}, {name: "dir/One.txt", data: []byte("other")},
			{name: "dir/two.txt", data: []byte("two")}, {name: "dir/sub/three.txt", data: []byte("three")},
		}, FileConflictSkip, false)
		if terminal.Status != FileOperationStatusCompleted || terminal.Progress.CompletedDirs != 3 ||
			terminal.Progress.CompletedFiles != 3 || terminal.Progress.SkippedFiles != 1 {
			t.Fatalf("folder collision = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "Dir", "one.txt"), "one")
		assertFileContents(t, filepath.Join(target, "Dir", "two.txt"), "two")
		assertFileContents(t, filepath.Join(target, "Dir", "sub", "three.txt"), "three")

		// Unicode normalization is folded even on a case-sensitive volume;
		// case is not.
		terminal, _ = extract(t, []namedPayload{
			{name: "caf\u00e9.txt", data: []byte("nfc")}, {name: "cafe\u0301.txt", data: []byte("nfd")},
		}, FileConflictSkip, true)
		if terminal.Status != FileOperationStatusCompleted || terminal.Progress.SkippedFiles != 1 {
			t.Fatalf("normalization collision = %#v", terminal)
		}
		// A case-sensitive volume holds both names of a case pair.
		terminal, target = extract(t, pair, FileConflictSkip, true)
		// The plan keeps both. (The test volume itself may be
		// case-insensitive; then the second write finds the first file and
		// is an ordinary per-entry issue, never a failed plan.)
		issues := fmt.Sprintf("%#v", terminal.Issues)
		if terminal.Status == FileOperationStatusFailed || terminal.Progress.SkippedFiles != 0 || strings.Contains(issues, "same destination name") || strings.Contains(terminal.Message, "collide") {
			t.Fatalf("case pair on a case-sensitive volume = %#v", terminal)
		}
		if sensitive, _ := volumeCaseSensitivity(target); sensitive && terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("case pair on a really case-sensitive volume = %#v", terminal)
		}

		// An entry that is never written does not take its name from one
		// that is.
		root := t.TempDir()
		tarPath := filepath.Join(root, "claim.tar")
		createTar(t, tarPath, []tarEntry{
			{name: "Link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			{name: "link", contents: "kept"},
		})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.archiveExtractionHooks.caseSensitiveVolume = func(string) bool { return false }
		session := openArchiveExtractionFixture(t, browser, tarPath)
		target = filepath.Join(root, "target")
		mustMkdir(t, target)
		terminal = startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Progress.FailedFiles != 1 {
			t.Fatalf("unsafe link next to a file = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "link"), "kept")

		// Keep both when the first of the pair is already there: both get
		// numbered names that do not meet each other.
		root = t.TempDir()
		zipPath := filepath.Join(root, "again.zip")
		createOrderedStoredZip(t, zipPath, pair)
		browser = newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.archiveExtractionHooks.caseSensitiveVolume = func(string) bool { return false }
		session = openArchiveExtractionFixture(t, browser, zipPath)
		target = filepath.Join(root, "target")
		mustMkdir(t, target)
		mustWriteFile(t, filepath.Join(target, "A.txt"), []byte("existing"))
		terminal = startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictKeepBoth, Workers: 2, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("keep both next to an existing file = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "A.txt"), "existing")
		assertFileContents(t, filepath.Join(target, "A (2).txt"), "upper")
		assertFileContents(t, filepath.Join(target, "a (3).txt"), "lower")

		if archiveCollisionKey("/t/Makefile", true) == archiveCollisionKey("/t/makefile", true) ||
			archiveCollisionKey("/t/Makefile", false) != archiveCollisionKey("/t/makefile", false) {
			t.Fatal("case folding does not follow the volume")
		}
	})

	t.Run("planner revalidates indexed path", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "indexed.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "safe.txt", data: []byte("payload")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		corruptMemoryArchiveEntryPath(t, session, "safe.txt", "../escape.txt")
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "unsafe indexed") {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertPathMissing(t, filepath.Join(root, "escape.txt"))
		assertNoCopyTemps(t, target)
	})
}

func TestArchiveExtractionWriteIntegrityAndCloseFailuresPreserveFinals(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*testing.T, *Browser)
	}{
		{name: "destination short write", configure: func(t *testing.T, browser *Browser) {
			browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
				file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
				return zeroWriteCloser{WriteCloser: file}, tempPath, err
			}
		}},
		{name: "destination close", configure: func(t *testing.T, browser *Browser) {
			browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
				file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
				return closeErrorWriteCloser{WriteCloser: file}, tempPath, err
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "failure.zip")
			createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("replacement")}})
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			finalPath := filepath.Join(target, "file.txt")
			mustWriteFile(t, finalPath, []byte("original"))
			unrelated := filepath.Join(target, ".unrelated.rizek-tmp-keep")
			mustWriteFile(t, unrelated, []byte("keep"))
			tc.configure(t, browser)
			terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 0 {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertFileContents(t, finalPath, "original")
			assertFileContents(t, unrelated, "keep")
			assertOnlyUnrelatedExtractionTemp(t, target, filepath.Base(unrelated))
		})
	}

	t.Run("ZIP CRC", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "crc.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("payload")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		node, found, err := session.Index.lookup("file.txt")
		if err != nil || !found {
			t.Fatalf("indexed ZIP node = %#v, %v", node, err)
		}
		info, err := os.Stat(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(archivePath, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteAt([]byte{'X'}, node.ZipDataOffset); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(archivePath, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		finalPath := filepath.Join(target, "file.txt")
		mustWriteFile(t, finalPath, []byte("original"))
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompletedWithErrors || !strings.Contains(joinIssueMessages(terminal.Issues), "CRC") {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertFileContents(t, finalPath, "original")
		assertNoCopyTemps(t, target)
	})

	t.Run("declared size mismatch", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "size.tar")
		createTar(t, archivePath, []tarEntry{{name: "file.txt", contents: "payload"}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		mutateMemoryArchiveNode(t, session, "file.txt", func(node *archiveBrowseNode) { node.Size++ })
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		finalPath := filepath.Join(target, "file.txt")
		mustWriteFile(t, finalPath, []byte("original"))
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompletedWithErrors || !strings.Contains(joinIssueMessages(terminal.Issues), "identity changed") {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertFileContents(t, finalPath, "original")
		assertNoCopyTemps(t, target)
	})

	for _, tc := range []struct {
		name string
		wrap func(archiveBrowseSourceFile, int64) archiveBrowseSourceFile
		want string
	}{
		{name: "ZIP short read", wrap: func(file archiveBrowseSourceFile, offset int64) archiveBrowseSourceFile {
			return &shortReadAtArchiveSourceFile{archiveBrowseSourceFile: file, cutoff: offset}
		}, want: "ended"},
		{name: "ZIP source close", wrap: func(file archiveBrowseSourceFile, _ int64) archiveBrowseSourceFile {
			return &closeErrorArchiveSourceFile{archiveBrowseSourceFile: file}
		}, want: "injected source close"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "source-failure.zip")
			createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("replacement")}})
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			node, found, err := session.Index.lookup("file.txt")
			if err != nil || !found {
				t.Fatalf("node = %#v, %v", node, err)
			}
			var opens atomic.Int64
			browser.archiveExtractionHooks.openSource = func(source archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error) {
				file, info, err := browser.openArchiveBrowseSourceFile(source)
				if err != nil {
					return nil, nil, err
				}
				if opens.Add(1) == 1 {
					return file, info, nil
				}
				return tc.wrap(file, node.ZipDataOffset), info, nil
			}
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			finalPath := filepath.Join(target, "file.txt")
			mustWriteFile(t, finalPath, []byte("original"))
			terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompletedWithErrors || !strings.Contains(joinIssueMessages(terminal.Issues), tc.want) {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertFileContents(t, finalPath, "original")
			assertNoCopyTemps(t, target)
		})
	}
}

func TestArchiveExtractionPinsArchiveSessionThroughExecution(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "pinned.zip")
	createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("payload")}})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	planned := make(chan struct{})
	releasePlan := make(chan struct{})
	unblockReleasePlan := sync.OnceFunc(func() { close(releasePlan) })
	defer unblockReleasePlan()
	browser.archiveExtractionHooks.afterPlan = func() { close(planned); <-releasePlan }
	started, err := browser.startArchiveExtraction(archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, planned)
	if err := browser.CloseArchiveBrowseSession(session.ID); err != nil {
		t.Fatal(err)
	}
	browser.archiveBrowseMutex.Lock()
	pins := browser.archiveBrowseSessionPins[session.ID]
	_, pending := browser.archiveBrowseClosePending[session.ID]
	browser.archiveBrowseMutex.Unlock()
	if pins == 0 || !pending {
		t.Fatalf("archive session was not pinned: pins=%d pending=%t", pins, pending)
	}
	unblockReleasePlan()
	browser.operationWG.Wait()
	terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "file.txt"), "payload")
}

func TestArchiveExtractionEarlierCommitRemainsOnLaterFailure(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "partial.zip")
	createOrderedStoredZip(t, archivePath, []namedPayload{{name: "a.txt", data: []byte("first")}, {name: "b.txt", data: []byte("second")}})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		if filepath.Base(targetPath) == "b.txt" {
			return closeErrorWriteCloser{WriteCloser: file}, tempPath, err
		}
		return file, tempPath, err
	}
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 1 || terminal.Progress.FailedFiles != 1 {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "a.txt"), "first")
	assertPathMissing(t, filepath.Join(target, "b.txt"))
	assertNoCopyTemps(t, target)
	audit := archiveExtractionAudit(t, browser, terminal.OperationID)
	if audit.Status != FileOperationStatusCompletedWithErrors || audit.Progress.CompletedFiles != 1 || audit.Progress.FailedFiles != 1 {
		t.Fatalf("partial audit = %#v", audit)
	}
}

func TestArchiveExtractionCancellationAndPauseCheckpoints(t *testing.T) {
	t.Run("cancel before write", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "before.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("payload")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		planned := make(chan struct{})
		releasePlan := make(chan struct{})
		unblockReleasePlan := sync.OnceFunc(func() { close(releasePlan) })
		defer unblockReleasePlan()
		browser.archiveExtractionHooks.afterPlan = func() { close(planned); <-releasePlan }
		started, err := browser.startArchiveExtraction(archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForOperationTestGate(t, planned)
		if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		unblockReleasePlan()
		browser.operationWG.Wait()
		terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
		if terminal.Status != FileOperationStatusCanceled || terminal.Progress.CompletedFiles != 0 {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertPathMissing(t, filepath.Join(target, "file.txt"))
		assertNoCopyTemps(t, target)
		if pins := archiveBrowseSessionPinsForTest(browser, session.ID); pins != 0 {
			t.Fatalf("canceled plan kept %d archive session pins", pins)
		}
	})

	t.Run("cancel while queued releases the archive session", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "queued.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "file.txt", data: []byte("payload")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		releaseFirst := make(chan struct{})
		unblockFirst := sync.OnceFunc(func() { close(releaseFirst) })
		defer unblockFirst()
		if _, err := browser.startFileOperation(fileOperationStart{
			Kind: FileOperationCopy, Queue: FileOperationQueueA,
			Source: OperationSourceInput{Sources: []CopySource{{Path: "/first"}}},
			Executor: func(context.Context, *fileOperationSession) error {
				<-releaseFirst
				return nil
			},
		}); err != nil {
			t.Fatal(err)
		}
		started, err := browser.startArchiveExtraction(archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueA,
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusQueued)
		if pins := archiveBrowseSessionPinsForTest(browser, session.ID); pins == 0 {
			t.Fatal("planned extraction did not pin its archive session")
		}
		if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		unblockFirst()
		browser.operationWG.Wait()
		if terminal := archiveExtractionSnapshot(t, browser, started.OperationID); terminal.Status != FileOperationStatusCanceled {
			t.Fatalf("terminal = %#v", terminal)
		}
		// The executor never ran; cancellation owns the release.
		waitForCondition(t, func() bool { return archiveBrowseSessionPinsForTest(browser, session.ID) == 0 }, "queued extraction pin release")
		if err := browser.CloseArchiveBrowseSession(session.ID); err != nil {
			t.Fatal(err)
		}
		browser.archiveBrowseMutex.Lock()
		_, registered := browser.archiveBrowseSessions[session.ID]
		browser.archiveBrowseMutex.Unlock()
		if registered {
			t.Fatal("archive session stayed registered after its last pin was released")
		}
		assertPathMissing(t, filepath.Join(target, "file.txt"))
	})

	for _, tc := range []struct {
		name   string
		cancel bool
	}{{name: "pause resume", cancel: false}, {name: "cancel mid-file", cancel: true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "large.zip")
			createOrderedStoredZip(t, archivePath, []namedPayload{{name: "large.bin", data: bytes.Repeat([]byte{'x'}, 2*localCopyBufferSize)}})
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			firstWrite := make(chan struct{})
			releaseWrite := make(chan struct{})
			unblockReleaseWrite := sync.OnceFunc(func() { close(releaseWrite) })
			defer unblockReleaseWrite()
			secondCheckpoint := make(chan struct{})
			var once sync.Once
			var checkpoints atomic.Int64
			browser.archiveExtractionHooks.beforeCheckpoint = func() {
				if checkpoints.Add(1) == 2 {
					close(secondCheckpoint)
				}
			}
			browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
				file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
				return &firstDataWriteGate{WriteCloser: file, afterWrite: func() { once.Do(func() { close(firstWrite); <-releaseWrite }) }}, tempPath, err
			}
			started, err := browser.startArchiveExtraction(archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if err != nil {
				t.Fatal(err)
			}
			waitForOperationTestGate(t, firstWrite)
			if tc.cancel {
				if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
					t.Fatal(err)
				}
			} else {
				paused, err := browser.PauseFileOperation(started.OperationID)
				if err != nil || paused.Status != FileOperationStatusPaused || !paused.EverPaused {
					t.Fatalf("pause = %#v, %v", paused, err)
				}
			}
			unblockReleaseWrite()
			if !tc.cancel {
				waitForOperationTestGate(t, secondCheckpoint)
				if _, err := browser.ResumeFileOperation(started.OperationID); err != nil {
					t.Fatal(err)
				}
			}
			browser.operationWG.Wait()
			terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
			if tc.cancel {
				if terminal.Status != FileOperationStatusCanceled || terminal.Progress.CompletedFiles != 0 {
					t.Fatalf("terminal = %#v", terminal)
				}
				assertPathMissing(t, filepath.Join(target, "large.bin"))
			} else {
				if terminal.Status != FileOperationStatusCompleted || !terminal.EverPaused {
					t.Fatalf("terminal = %#v", terminal)
				}
				if info, err := os.Stat(filepath.Join(target, "large.bin")); err != nil || info.Size() != 2*localCopyBufferSize {
					t.Fatalf("large output = %v, %v", info, err)
				}
			}
			assertNoCopyTemps(t, target)
		})
	}

	t.Run("cancel between entries", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "between.zip")
		createOrderedStoredZip(t, archivePath, []namedPayload{{name: "a.txt", data: []byte("a")}, {name: "b.txt", data: []byte("b")}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		second := make(chan struct{})
		releaseSecond := make(chan struct{})
		var copies atomic.Int64
		browser.archiveExtractionHooks.beforeCopy = func(_ plannedLocalEntry, _ *byteRateLimiter) {
			if copies.Add(1) == 2 {
				close(second)
				<-releaseSecond
			}
		}
		started, err := browser.startArchiveExtraction(archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if err != nil {
			t.Fatal(err)
		}
		<-second
		if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		close(releaseSecond)
		browser.operationWG.Wait()
		terminal := archiveExtractionSnapshot(t, browser, started.OperationID)
		if terminal.Status != FileOperationStatusCanceled || terminal.Progress.CompletedFiles != 1 {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "a.txt"), "a")
		assertPathMissing(t, filepath.Join(target, "b.txt"))
		assertNoCopyTemps(t, target)
	})
}

func TestArchiveExtractionTarFamilySingleOpenWorkLimitAndFinalClose(t *testing.T) {
	for _, tc := range []struct {
		name       string
		suffix     string
		create     func(*testing.T, string, []tarEntry)
		decompress bool
	}{
		{name: "tar", suffix: ".tar", create: createTar},
		{name: "tar-gzip", suffix: ".tar.gz", create: createTarGzip, decompress: true},
		{name: "tar-zstd", suffix: ".tar.zst", create: createTarZstd, decompress: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "once"+tc.suffix)
			tc.create(t, archivePath, extractionSelectionTarEntries())
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			session := openArchiveExtractionFixture(t, browser, archivePath)
			var opens, decompresses atomic.Int64
			browser.archiveExtractionHooks.openSource = func(source archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error) {
				opens.Add(1)
				return browser.openArchiveBrowseSourceFile(source)
			}
			browser.archiveExtractionHooks.beforeDecompress = func(string) { decompresses.Add(1) }
			target := filepath.Join(root, "target")
			mustMkdir(t, target)
			terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
				ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
				TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 8, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompleted || terminal.EffectiveWorkers != 1 || opens.Load() != 1 {
				t.Fatalf("terminal=%#v opens=%d", terminal, opens.Load())
			}
			wantDecompress := int64(0)
			if tc.decompress {
				wantDecompress = 1
			}
			if decompresses.Load() != wantDecompress {
				t.Fatalf("decompressions = %d", decompresses.Load())
			}
		})
	}

	t.Run("compressed work limit", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "limit.tar.gz")
		createTarGzip(t, archivePath, []tarEntry{{name: "prefix.bin", contents: string(bytes.Repeat([]byte{'x'}, 2048))}, {name: "late.txt", contents: "late"}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		browser.archiveTarWorkLimit = 1024
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionSelected,
			SelectedEntryIDs: []uint64{archiveExtractionEntryID(t, session, "late.txt")},
			TargetPath:       target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompletedWithErrors || !strings.Contains(joinIssueMessages(terminal.Issues), errArchiveBrowseDecompressionWorkLimit.Error()) {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertPathMissing(t, filepath.Join(target, "late.txt"))
		assertNoCopyTemps(t, target)
	})

	t.Run("source close is partial after commit", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "close.tar")
		createTar(t, archivePath, []tarEntry{{name: "file.txt", contents: "committed"}})
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := openArchiveExtractionFixture(t, browser, archivePath)
		browser.archiveExtractionHooks.openSource = func(source archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error) {
			file, info, err := browser.openArchiveBrowseSourceFile(source)
			if err != nil {
				return nil, nil, err
			}
			return &closeErrorArchiveSourceFile{archiveBrowseSourceFile: file}, info, nil
		}
		target := filepath.Join(root, "target")
		mustMkdir(t, target)
		terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 1 || !strings.Contains(joinIssueMessages(terminal.Issues), "injected source close") {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "file.txt"), "committed")
	})
}

type namedPayload struct {
	name string
	data []byte
}

func createOrderedStoredZip(t *testing.T, target string, entries []namedPayload) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, value := range entries {
		header := &zip.FileHeader{Name: value.name, Method: zip.Store}
		header.SetMode(0o644)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(value.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func createGzipStream(t *testing.T, target, name, contents string) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := gzip.NewWriter(file)
	writer.Name = name
	writer.ModTime = time.Unix(1_700_000_000, 0)
	if _, err := writer.Write([]byte(contents)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func createZstdStream(t *testing.T, target, contents string) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := zstd.NewWriter(file)
	if _, err := writer.Write([]byte(contents)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func extractionSelectionTarEntries() []tarEntry {
	return []tarEntry{{name: "folder/", typeflag: tar.TypeDir}, {name: "folder/a.txt", contents: "a"}, {name: "folder/b.txt", contents: "b"}, {name: "other.txt", contents: "other"}}
}

func openArchiveExtractionFixture(t *testing.T, browser *Browser, archivePath string) *archiveBrowseSession {
	t.Helper()
	source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func archiveExtractionEntryID(t *testing.T, session *archiveBrowseSession, entryPath string) uint64 {
	t.Helper()
	node, found, err := session.Index.lookup(entryPath)
	if err != nil || !found {
		t.Fatalf("archive entry %q = %#v, %v", entryPath, node, err)
	}
	return node.EntryID
}

func startAndWaitArchiveExtraction(t *testing.T, browser *Browser, request archiveExtractionRequest) FileOperationSnapshot {
	t.Helper()
	started, err := browser.startArchiveExtraction(request)
	if err != nil {
		t.Fatal(err)
	}
	browser.operationWG.Wait()
	return archiveExtractionSnapshot(t, browser, started.OperationID)
}

func archiveExtractionSnapshot(t *testing.T, browser *Browser, operationID string) FileOperationSnapshot {
	t.Helper()
	snapshot, err := browser.GetFileOperationSnapshot(operationID)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func archiveExtractionAudit(t *testing.T, browser *Browser, operationID string) OperationAuditEntry {
	t.Helper()
	for _, entry := range browser.ListOperationAudits() {
		if entry.OperationID == operationID {
			return entry
		}
	}
	t.Fatalf("archive extraction audit %q is missing", operationID)
	return OperationAuditEntry{}
}

type zeroWriteCloser struct{ io.WriteCloser }

func (writer zeroWriteCloser) Write([]byte) (int, error) { return 0, nil }

type closeErrorArchiveSourceFile struct{ archiveBrowseSourceFile }

func (file *closeErrorArchiveSourceFile) Close() error {
	return errors.Join(file.archiveBrowseSourceFile.Close(), errors.New("injected source close"))
}

type shortReadAtArchiveSourceFile struct {
	archiveBrowseSourceFile
	cutoff int64
}

func (file *shortReadAtArchiveSourceFile) ReadAt(buffer []byte, offset int64) (int, error) {
	if offset >= file.cutoff {
		return 0, io.EOF
	}
	if int64(len(buffer)) > file.cutoff-offset {
		buffer = buffer[:file.cutoff-offset]
	}
	return file.archiveBrowseSourceFile.ReadAt(buffer, offset)
}

func corruptMemoryArchiveEntryPath(t *testing.T, session *archiveBrowseSession, oldPath, newPath string) {
	t.Helper()
	index, ok := session.Index.backend.(*memoryArchiveBrowseIndex)
	if !ok {
		t.Fatalf("test archive index backend = %T", session.Index.backend)
	}
	index.mutex.Lock()
	node := index.nodesByPath[oldPath]
	if node == nil {
		index.mutex.Unlock()
		t.Fatalf("archive node %q is missing", oldPath)
	}
	delete(index.nodesByPath, oldPath)
	node.Path = newPath
	index.nodesByPath[newPath] = node
	index.mutex.Unlock()
	index.buildOrders()
}

func mutateMemoryArchiveNode(t *testing.T, session *archiveBrowseSession, entryPath string, mutate func(*archiveBrowseNode)) {
	t.Helper()
	index, ok := session.Index.backend.(*memoryArchiveBrowseIndex)
	if !ok {
		t.Fatalf("test archive index backend = %T", session.Index.backend)
	}
	index.mutex.Lock()
	node := index.nodesByPath[entryPath]
	if node == nil {
		index.mutex.Unlock()
		t.Fatalf("archive node %q is missing", entryPath)
	}
	mutate(node)
	index.mutex.Unlock()
}

func assertOnlyUnrelatedExtractionTemp(t *testing.T, root, unrelated string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".rizek-tmp-") && entry.Name() != unrelated {
			t.Fatalf("operation-owned extraction temp remains: %s", entry.Name())
		}
	}
}

func archiveBrowseSessionPinsForTest(browser *Browser, sessionID string) int {
	browser.archiveBrowseMutex.Lock()
	defer browser.archiveBrowseMutex.Unlock()
	return browser.archiveBrowseSessionPins[sessionID]
}
