package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveCopyCompressedTarWorkLimitPreservesDestination(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suffix string
		create func(*testing.T, string, []tarEntry)
	}{
		{name: "gzip", suffix: ".tar.gz", create: createTarGzip},
		{name: "zstd", suffix: ".tar.zst", create: createTarZstd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "source"+tc.suffix)
			tc.create(t, archivePath, []tarEntry{
				{name: "prefix.bin", contents: string(bytes.Repeat([]byte{'x'}, 1024))},
				{name: "late.txt", contents: "replacement"},
			})
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			opened := openArchiveCopyFixture(t, browser, archivePath)
			browser.archiveBrowseIndexWG.Wait()
			browser.archiveTarWorkLimit = 1536
			target := filepath.Join(root, "target.txt")
			mustWriteFile(t, target, []byte("original"))
			started, err := browser.StartCopyOperation(CopyOperationRequest{
				Source: OperationSourceInput{Sources: []CopySource{{
					Path: archiveVirtualPath(opened.SessionID, "late.txt"), Name: "late.txt", Kind: string(FileKindRegular),
				}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if err != nil {
				t.Fatal(err)
			}
			browser.operationWG.Wait()
			terminal, err := browser.GetFileOperationSnapshot(started.OperationID)
			if err != nil {
				t.Fatal(err)
			}
			if terminal.Status != FileOperationStatusCompletedWithErrors ||
				!strings.Contains(joinIssueMessages(terminal.Issues), errArchiveBrowseDecompressionWorkLimit.Error()) {
				t.Fatalf("over-limit archive copy = %#v", terminal)
			}
			assertFileContents(t, target, "original")
			assertNoCopyTemps(t, root)
		})
	}
}

func TestArchiveCopySupportedFormatsUseIndexedStructureAndReaders(t *testing.T) {
	for _, test := range []struct {
		name   string
		suffix string
		create func(*testing.T, string)
	}{
		{
			name: "zip", suffix: ".zip",
			create: func(t *testing.T, target string) {
				createStructuredZip(t, target, map[string]string{"folder/file.txt": "zip"})
			},
		},
		{
			name: "tar", suffix: ".tar",
			create: func(t *testing.T, target string) {
				createTar(t, target, archiveCopyTarEntries("tar"))
			},
		},
		{
			name: "tar-gzip", suffix: ".tar.gz",
			create: func(t *testing.T, target string) {
				createTarGzip(t, target, archiveCopyTarEntries("tar-gzip"))
			},
		},
		{
			name: "tar-zstd", suffix: ".tar.zst",
			create: func(t *testing.T, target string) {
				createTarZstd(t, target, archiveCopyTarEntries("tar-zstd"))
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "source"+test.suffix)
			test.create(t, archivePath)
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			opened := openArchiveCopyFixture(t, browser, archivePath)
			target := filepath.Join(root, "copied")
			terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Source: OperationSourceInput{Sources: []CopySource{{
					Path: archiveVirtualPath(opened.SessionID, "folder"), Name: "folder", Kind: string(FileKindDirectory),
				}}},
				TargetPath: target, ConflictPolicy: FileConflictSkip,
				Workers: 2, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 1 || terminal.Totals.Dirs != 1 {
				t.Fatalf("archive copy result = %#v", terminal)
			}
			assertFileContents(t, filepath.Join(target, "file.txt"), test.name)
			assertNoCopyTemps(t, root)
		})
	}
}

func TestArchiveCopyDirectorySymlinkEmptyClutterMultiSelectAndAudit(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "tree.tar")
	createTar(t, archivePath, []tarEntry{
		{name: "folder/", typeflag: tar.TypeDir},
		{name: "folder/file.txt", contents: "payload"},
		{name: "folder/empty/", typeflag: tar.TypeDir},
		{name: "folder/link", typeflag: tar.TypeSymlink, linkname: "file.txt"},
		{name: "folder/.DS_Store", contents: "clutter"},
		{name: "other.txt", contents: "other"},
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	folder := archiveVirtualPath(opened.SessionID, "folder")
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: archiveVirtualPath(opened.SessionID, "folder/file.txt"), Name: "file.txt", Kind: string(FileKindRegular)},
			{Path: folder, Name: "folder", Kind: string(FileKindDirectory)},
			{Path: archiveVirtualPath(opened.SessionID, "other.txt"), Name: "other.txt", Kind: string(FileKindRegular)},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, SkipMacOSClutter: true,
		Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("archive tree copy = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "folder", "file.txt"), "payload")
	assertFileContents(t, filepath.Join(target, "other.txt"), "other")
	if info, err := os.Stat(filepath.Join(target, "folder", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory = %v, %v", info, err)
	}
	if link, err := os.Readlink(filepath.Join(target, "folder", "link")); err != nil || link != "file.txt" {
		t.Fatalf("archive symlink = %q, %v", link, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "folder", ".DS_Store")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive clutter was copied: %v", err)
	}
	audit := waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Status == FileOperationStatusCompleted
	})
	if len(audit.Sources) == 0 || !strings.HasPrefix(audit.Sources[0].Path, ArchiveRootPath+"/") {
		t.Fatalf("audit leaked non-archive source path: %#v", audit.Sources)
	}
}

func TestArchiveCopyIgnoresDisplayNameAndKeepsLocalTargetWithinRoot(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "authority.zip")
	createStructuredZip(t, archivePath, map[string]string{"folder/file.txt": "payload"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	localSource := filepath.Join(root, "local-source.txt")
	mustWriteFile(t, localSource, []byte("local"))

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{
				Path: archiveVirtualPath(opened.SessionID, "folder"),
				Name: "../archive-escape", Kind: string(FileKindDirectory),
			},
			{Path: localSource, Name: "../local-escape", Kind: string(FileKindRegular)},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("archive authority copy = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "folder", "file.txt"), "payload")
	assertFileContents(t, filepath.Join(target, "local-source.txt"), "local")
	assertPathMissing(t, filepath.Join(root, "archive-escape"))
	assertPathMissing(t, filepath.Join(root, "local-escape"))

	plan := &fileOperationPlan{localFinalRoots: map[int]string{0: filepath.Join(target, "folder")}}
	entry := plannedLocalEntry{
		RootID: 0, TargetPath: filepath.Join(target, "escaped.txt"),
		Kind: FileKindRegular, Info: archiveBrowseFileInfo{name: "escaped.txt", mode: 0o644},
	}
	if !errors.Is(validateLocalFinalPath(plan, entry), errLocalCopyTargetOutsideRoot) {
		t.Fatal("archive entry outside its private final root was accepted")
	}
}

func TestArchiveCopyFrozenSelectionSurvivesPanelClose(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "frozen.zip")
	createStructuredZip(t, archivePath, map[string]string{
		"first.txt":  "first",
		"second.txt": "second",
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open archive=%s view=%s", opened.Error, view.Error)
	}
	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: view.Selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if selected.Error != "" {
		t.Fatalf("select all: %#v", selected)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: view.Selection.Token, ExpectedVersion: selected.Selection.Version,
		AffectedRootPath: opened.Path, OperationKind: operationSelectionKindCopy,
	})
	if frozen.Error != "" || frozen.Reference == nil || frozen.Summary.SourceCount != 2 {
		t.Fatalf("freeze archive copy: %#v", frozen)
	}
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	if err := browser.CloseVirtualResultSelection(view.Selection.Token); err != nil {
		t.Fatal(err)
	}
	if err := browser.CloseVirtualResultSession(view.Descriptor.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{SelectionRef: frozen.Reference},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueA,
	})
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.SourceSummary.SourceCount != 2 || !terminal.SourceSummary.Capabilities.HasArchive {
		t.Fatalf("archive source summary = %#v", terminal.SourceSummary)
	}
	assertFileContents(t, filepath.Join(target, "first.txt"), "first")
	assertFileContents(t, filepath.Join(target, "second.txt"), "second")
}

func TestArchiveCopyConflictAndClosedSourcePreserveDestination(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "closed.zip")
	createStructuredZip(t, archivePath, map[string]string{"file.txt": "new"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, target, []byte("old"))
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: archiveVirtualPath(opened.SessionID, "file.txt"), Name: "file.txt", Kind: string(FileKindRegular),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictAsk,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwrite); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompletedWithErrors)
	if !strings.Contains(joinIssueMessages(terminal.Issues), errArchiveCopySourceClosed.Error()) {
		t.Fatalf("closed archive issue = %#v", terminal.Issues)
	}
	assertFileContents(t, target, "old")
	assertNoCopyTemps(t, root)
}

func TestArchiveCopyPauseResumeCancelPreservesDestinationAndCleansTemp(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "large.tar")
	createTar(t, archivePath, []tarEntry{{
		name: "large.bin", contents: string(make([]byte, 2*localCopyBufferSize)),
	}})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	target := filepath.Join(root, "target.bin")
	mustWriteFile(t, target, []byte("original"))
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: archiveVirtualPath(opened.SessionID, "large.bin"), Name: "large.bin", Kind: string(FileKindRegular),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		SpeedLimitBytes: 1024, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Progress.CompletedBytes > 0
	})
	if _, err := browser.PauseFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusPaused)
	if _, err := browser.ResumeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if terminal.Progress.CompletedFiles != 0 {
		t.Fatalf("canceled archive copy committed a file: %#v", terminal.Progress)
	}
	assertFileContents(t, target, "original")
	assertNoCopyTemps(t, root)
}

func TestArchiveCopyClosedMixedRootDoesNotBlockIndependentLocalRoot(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "closed-mixed.zip")
	createStructuredZip(t, archivePath, map[string]string{"archived.txt": "archive"})
	localSource := filepath.Join(root, "local.txt")
	mustWriteFile(t, localSource, []byte("local"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{
				Path: archiveVirtualPath(opened.SessionID, "archived.txt"),
				Name: "archived.txt", Kind: string(FileKindRegular),
			},
			{Path: localSource, Name: "local.txt", Kind: string(FileKindRegular)},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(terminal.Issues), errArchiveCopySourceClosed.Error()) {
		t.Fatalf("mixed closed archive copy = %#v", terminal)
	}
	assertPathMissing(t, filepath.Join(target, "archived.txt"))
	assertFileContents(t, filepath.Join(target, "local.txt"), "local")
}

func TestArchiveCopyToSFTPUsesCommonStaging(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "remote.zip")
	createStructuredZip(t, archivePath, map[string]string{"file.txt": "remote payload"})
	remoteRoot := t.TempDir()
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	opened := openArchiveCopyFixture(t, browser, archivePath)
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: archiveVirtualPath(opened.SessionID, "file.txt"), Name: "file.txt", Kind: string(FileKindRegular),
		}}},
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/file.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 8, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.EffectiveWorkers != 8 {
		t.Fatalf("archive to SFTP = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "remote payload")
	assertNoCopyTemps(t, remoteRoot)
}

func TestArchiveCopyReadIntegrityErrorIsNotReportedAsClosedSource(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "changed.zip")
	createStructuredZip(t, archivePath, map[string]string{"file.txt": "payload"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	opened := openArchiveCopyFixture(t, browser, archivePath)
	if err := os.WriteFile(archivePath, []byte("changed after indexing"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target.txt")
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: archiveVirtualPath(opened.SessionID, "file.txt"), Name: "file.txt", Kind: string(FileKindRegular),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		strings.Contains(joinIssueMessages(terminal.Issues), errArchiveCopySourceClosed.Error()) {
		t.Fatalf("archive read failure = %#v", terminal)
	}
	assertPathMissing(t, target)
}

func archiveCopyTarEntries(contents string) []tarEntry {
	return []tarEntry{
		{name: "folder/", typeflag: tar.TypeDir},
		{name: "folder/file.txt", contents: contents},
	}
}

func createStructuredZip(t *testing.T, target string, files map[string]string) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	directories := make(map[string]struct{})
	for name := range files {
		directory := filepath.ToSlash(filepath.Dir(name))
		for directory != "." && directory != "/" {
			directories[strings.TrimSuffix(directory, "/")+"/"] = struct{}{}
			directory = pathDir(directory)
		}
	}
	for directory := range directories {
		header := &zip.FileHeader{Name: directory, Method: zip.Store}
		header.SetMode(os.ModeDir | 0o755)
		if _, err := writer.CreateHeader(header); err != nil {
			t.Fatal(err)
		}
	}
	for name, contents := range files {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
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

func openArchiveCopyFixture(t *testing.T, browser *Browser, archivePath string) ArchiveBrowseOpenResult {
	t.Helper()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatalf("open archive: %s", opened.Error)
	}
	if !opened.NeedsIndex {
		return opened
	}
	started := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
	indexed := waitForArchiveBrowseIndexStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	return ArchiveBrowseOpenResult{
		SessionID: indexed.SessionID, Path: indexed.Path, DisplayPath: indexed.DisplayPath, SourcePath: archivePath,
	}
}

func pathDir(value string) string {
	index := strings.LastIndex(strings.TrimSuffix(value, "/"), "/")
	if index < 0 {
		return "."
	}
	return value[:index]
}
