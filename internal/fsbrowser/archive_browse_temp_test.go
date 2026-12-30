package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type faultArchiveBrowseTempFS struct {
	osArchiveBrowseTempFS
	failCreate     bool
	failWrite      bool
	writeErr       error
	failClose      bool
	failFileChmod  bool
	failOpen       bool
	failOpenClose  bool
	failRead       bool
	failReadAt     bool
	failRemove     bool
	failRemoveAll  bool
	returnedRoot   string
	removeAllCalls []string
	writeStarted   chan struct{}
	writeContinue  chan struct{}
	openStarted    chan struct{}
	openContinue   chan struct{}
	openOnce       sync.Once
	openCloseCalls atomic.Int64
}

func (f *faultArchiveBrowseTempFS) MkdirTemp(dir string, pattern string) (string, error) {
	if f.returnedRoot != "" {
		return f.returnedRoot, nil
	}
	return f.osArchiveBrowseTempFS.MkdirTemp(dir, pattern)
}

func (f *faultArchiveBrowseTempFS) CreateTemp(dir string, pattern string) (archiveBrowseTempFile, error) {
	isNestedCandidate := strings.HasPrefix(pattern, "nested-archive-")
	if f.failCreate && isNestedCandidate {
		return nil, &os.PathError{Op: "create", Path: filepath.Join(dir, "private-candidate"), Err: errors.New("injected create failure")}
	}
	file, err := f.osArchiveBrowseTempFS.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	wrapped := &faultArchiveBrowseTempFile{
		archiveBrowseTempFile: file,
		failWrite:             f.failWrite,
		writeErr:              f.writeErr,
		failClose:             f.failClose && isNestedCandidate,
		failChmod:             f.failFileChmod && isNestedCandidate,
		writeStarted:          f.writeStarted,
		writeContinue:         f.writeContinue,
	}
	return wrapped, nil
}

func (f *faultArchiveBrowseTempFS) Open(path string) (archiveBrowseTempFile, error) {
	if f.openStarted != nil {
		f.openOnce.Do(func() { close(f.openStarted) })
	}
	if f.openContinue != nil {
		<-f.openContinue
	}
	if f.failOpen {
		return nil, &os.PathError{Op: "open", Path: path, Err: errors.New("injected open failure")}
	}
	file, err := f.osArchiveBrowseTempFS.Open(path)
	if err != nil {
		return nil, err
	}
	return &faultArchiveBrowseTempFile{
		archiveBrowseTempFile: file,
		failClose:             f.failOpenClose,
		failRead:              f.failRead,
		failReadAt:            f.failReadAt,
		closeCalls:            &f.openCloseCalls,
	}, nil
}

func (f *faultArchiveBrowseTempFS) Remove(path string) error {
	if f.failRemove {
		return &os.PathError{Op: "remove", Path: path, Err: errors.New("injected remove failure")}
	}
	return f.osArchiveBrowseTempFS.Remove(path)
}

func (f *faultArchiveBrowseTempFS) RemoveAll(path string) error {
	f.removeAllCalls = append(f.removeAllCalls, path)
	if f.failRemoveAll {
		return &os.PathError{Op: "removeall", Path: path, Err: errors.New("injected root cleanup failure")}
	}
	return f.osArchiveBrowseTempFS.RemoveAll(path)
}

type faultArchiveBrowseTempFile struct {
	archiveBrowseTempFile
	failWrite     bool
	writeErr      error
	failClose     bool
	failChmod     bool
	failRead      bool
	failReadAt    bool
	writeStarted  chan struct{}
	writeContinue chan struct{}
	writeOnce     sync.Once
	closeCalls    *atomic.Int64
}

func (f *faultArchiveBrowseTempFile) Write(p []byte) (int, error) {
	if f.writeStarted != nil {
		f.writeOnce.Do(func() { close(f.writeStarted) })
	}
	if f.writeContinue != nil {
		<-f.writeContinue
	}
	if f.failWrite {
		return 0, &os.PathError{Op: "write", Path: f.Name(), Err: errors.New("injected write failure")}
	}
	if f.writeErr != nil {
		return 0, &os.PathError{Op: "write", Path: f.Name(), Err: f.writeErr}
	}
	return f.archiveBrowseTempFile.Write(p)
}

func (f *faultArchiveBrowseTempFile) Read(p []byte) (int, error) {
	if f.failRead {
		return 0, errors.New("injected read failure at " + f.Name())
	}
	return f.archiveBrowseTempFile.Read(p)
}

func (f *faultArchiveBrowseTempFile) ReadAt(p []byte, offset int64) (int, error) {
	if f.failReadAt {
		return 0, errors.New("injected read-at failure at " + f.Name())
	}
	return f.archiveBrowseTempFile.ReadAt(p, offset)
}

func (f *faultArchiveBrowseTempFile) Close() error {
	err := f.archiveBrowseTempFile.Close()
	if f.closeCalls != nil {
		f.closeCalls.Add(1)
	}
	if f.failClose {
		return &os.PathError{Op: "close", Path: f.Name(), Err: errors.New("injected close failure")}
	}
	return err
}

func TestArchiveBrowseCompressedTarReplayWorkLimitClosesStagedSource(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suffix string
		create func(*testing.T, string, []tarEntry)
	}{
		{name: "gzip", suffix: ".tar.gz", create: createTarGzip},
		{name: "zstd", suffix: ".tar.zst", create: createTarZstd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			archivePath := filepath.Join(base, "source"+tc.suffix)
			tc.create(t, archivePath, []tarEntry{
				{name: "prefix.bin", contents: strings.Repeat("x", 1024)},
				{name: "late.txt", contents: "late"},
			})
			data, err := os.ReadFile(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			fileSystem := &faultArchiveBrowseTempFS{}
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:             NewNormalFilesystemPolicy(),
				archiveBrowseTempBaseRoot: base,
				archiveBrowseTempFS:       fileSystem,
				archiveTarWorkLimit:       1536,
			})
			defer browser.Close()
			candidate, err := browser.archiveBrowseTempStore.create()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := candidate.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := candidate.Close(); err != nil {
				t.Fatal(err)
			}
			staged := browser.archiveBrowseTempStore.publish(candidate.Name(), int64(len(data)))
			defer staged.release()
			format, err := detectArchiveFormat(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			source := archiveBrowseSource{
				Path:   archiveVirtualPath("test-source", filepath.Base(archivePath)),
				Name:   filepath.Base(archivePath),
				Format: format,
				Size:   int64(len(data)),
				Staged: staged,
			}
			reader, err := browser.openTarEntryReader(source, &archiveBrowseNode{
				Path: "late.txt", Kind: FileKindRegular, TarOrdinal: 2,
			})
			if reader != nil || !errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
				t.Fatalf("late replay = %#v, %v", reader, err)
			}
			if got := fileSystem.openCloseCalls.Load(); got != 1 {
				t.Fatalf("late replay source closes = %d; want 1", got)
			}
		})
	}
}

func (f *faultArchiveBrowseTempFile) Chmod(mode os.FileMode) error {
	if f.failChmod {
		return errors.New("injected file chmod failure at " + f.Name())
	}
	return f.archiveBrowseTempFile.Chmod(mode)
}

func TestArchiveBrowseStageFailureCleansCandidateAndRedactsPath(t *testing.T) {
	for _, tc := range []struct {
		name      string
		configure func(*faultArchiveBrowseTempFS)
	}{
		{name: "create", configure: func(fs *faultArchiveBrowseTempFS) { fs.failCreate = true }},
		{name: "write", configure: func(fs *faultArchiveBrowseTempFS) { fs.failWrite = true }},
		{name: "close", configure: func(fs *faultArchiveBrowseTempFS) { fs.failClose = true }},
		{name: "file chmod", configure: func(fs *faultArchiveBrowseTempFS) { fs.failFileChmod = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			fileSystem := &faultArchiveBrowseTempFS{}
			tc.configure(fileSystem)
			browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
			_, err := browser.stageArchiveEntry(context.Background(), session, node, nil)
			if err == nil {
				t.Fatal("expected injected staging failure")
			}
			if strings.Contains(err.Error(), base) || strings.Contains(err.Error(), "private-candidate") {
				t.Fatalf("temporary path leaked in error: %v", err)
			}
			if browser.archiveBrowseTempStore.root != "" {
				entries, readErr := os.ReadDir(browser.archiveBrowseTempStore.root)
				if readErr != nil {
					t.Fatal(readErr)
				}
				entries = archiveBrowseStagedEntries(entries)
				if len(entries) != 0 {
					t.Fatalf("failed staging leaked candidates: %#v", entries)
				}
			}
			fileSystem.failClose = false
			if err := browser.Close(); err != nil {
				t.Fatalf("close browser: %v", err)
			}
		})
	}
}

func TestArchiveBrowseENOSPCIsTypedAndCleansPartialCandidate(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{writeErr: syscall.ENOSPC}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	defer browser.Close()

	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{
		SourcePath: archiveVirtualPath(session.ID, node.Path),
	})
	failed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if failed.FailureCode != ArchiveBrowseIndexDiskExhausted {
		t.Fatalf("failure code = %q, error = %q", failed.FailureCode, failed.Error)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		browser.archiveBrowseStorageMutex.Lock()
		reserved := browser.archiveBrowseStorageReserved
		browser.archiveBrowseStorageMutex.Unlock()
		if reserved == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	browser.archiveBrowseStorageMutex.Lock()
	reserved := browser.archiveBrowseStorageReserved
	browser.archiveBrowseStorageMutex.Unlock()
	if reserved != 0 {
		t.Fatalf("ENOSPC retained storage reservation: %d", reserved)
	}
	if browser.archiveBrowseTempStore.root != "" {
		entries, err := os.ReadDir(browser.archiveBrowseTempStore.root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "nested-archive-") {
				t.Fatalf("ENOSPC retained partial candidate %q", entry.Name())
			}
		}
	}
}

func TestArchiveBrowseIndexReopenFailureReleasesStagedFile(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	staged, err := browser.stageArchiveEntry(context.Background(), session, node, nil)
	if err != nil {
		t.Fatal(err)
	}
	fileSystem.failOpen = true
	_, err = browser.createArchiveBrowseSession(context.Background(), archiveBrowseSource{
		Path: "rizek://archive/archive-1/nested.zip", Name: "nested.zip", Format: archiveFormatInfo{id: archiveFormatZip, container: true}, Size: staged.size, Staged: staged,
	}, nil)
	if err == nil {
		t.Fatal("expected staged reopen failure")
	}
	if strings.Contains(err.Error(), staged.path) || strings.Contains(err.Error(), base) {
		t.Fatalf("staged path leaked in reopen error: %v", err)
	}
	if err := staged.release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staged.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed index retained staged file: %v", err)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveBrowseSourceCloseFailureRemovesChildCandidate(t *testing.T) {
	base := t.TempDir()
	innerPath := filepath.Join(base, "inner.zip")
	createZip(t, innerPath, map[string]string{"inside.txt": "inside"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	parentPath := filepath.Join(base, "parent.zip")
	createZipWithBytes(t, parentPath, map[string][]byte{"inner.zip": innerBytes})
	parentBytes, err := os.ReadFile(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	fileSystem := &faultArchiveBrowseTempFS{}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseTempFS: fileSystem})
	file, err := browser.archiveBrowseTempStore.create()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(parentBytes); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	parentStage := browser.archiveBrowseTempStore.publish(file.Name(), int64(len(parentBytes)))
	parentSession, err := browser.createArchiveBrowseSession(context.Background(), archiveBrowseSource{
		Path: "rizek://archive/archive-outer/parent.zip", Name: "parent.zip", Format: archiveFormatInfo{id: archiveFormatZip, container: true}, Size: int64(len(parentBytes)), Staged: parentStage,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	node, found, err := parentSession.Index.lookup("inner.zip")
	if err != nil || !found {
		t.Fatalf("lookup nested archive: found=%v err=%v", found, err)
	}
	fileSystem.failOpenClose = true
	staged, err := browser.stageArchiveEntry(context.Background(), parentSession, node, nil)
	if err == nil || staged != nil {
		t.Fatalf("source-close failure stage = %#v, %v", staged, err)
	}
	if strings.Contains(err.Error(), parentStage.path) || strings.Contains(err.Error(), base) {
		t.Fatalf("source staged path leaked: %v", err)
	}
	entries, readErr := os.ReadDir(browser.archiveBrowseTempStore.root)
	if readErr != nil {
		t.Fatal(readErr)
	}
	entries = archiveBrowseStagedEntries(entries)
	if len(entries) != 1 {
		t.Fatalf("child candidate leaked after source close failure: %#v", entries)
	}
	fileSystem.failOpenClose = false
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveBrowseIndexRejectsStagedReaderCloseFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func(*testing.T, string)
	}{
		{name: "child.zip", create: func(t *testing.T, target string) { createZip(t, target, map[string]string{"inside.txt": "inside"}) }},
		{name: "child.tar", create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "inside.txt", contents: "inside"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			archivePath := filepath.Join(base, tc.name)
			tc.create(t, archivePath)
			data, err := os.ReadFile(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			fileSystem := &faultArchiveBrowseTempFS{}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseTempFS: fileSystem})
			file, err := browser.archiveBrowseTempStore.create()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(data); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			staged := browser.archiveBrowseTempStore.publish(file.Name(), int64(len(data)))
			format, err := detectArchiveFormat(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			fileSystem.failOpenClose = true
			if _, err := browser.createArchiveBrowseSession(context.Background(), archiveBrowseSource{Path: "rizek://archive/source/" + tc.name, Name: tc.name, Format: format, Size: staged.size, Staged: staged}, nil); err == nil {
				t.Fatal("expected staged index close failure")
			}
			fileSystem.failOpenClose = false
			if err := staged.release(); err != nil {
				t.Fatal(err)
			}
			if err := browser.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestArchiveBrowseStagedViewerReadFailuresArePathFree(t *testing.T) {
	for _, tc := range []struct {
		name      string
		create    func(*testing.T, string)
		configure func(*faultArchiveBrowseTempFS)
	}{
		{name: "child.zip", create: func(t *testing.T, target string) { createZip(t, target, map[string]string{"inside.txt": "inside"}) }, configure: func(fs *faultArchiveBrowseTempFS) { fs.failReadAt = true }},
		{name: "child.tar", create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "inside.txt", contents: "inside"}})
		}, configure: func(fs *faultArchiveBrowseTempFS) { fs.failRead = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			childPath := filepath.Join(base, tc.name)
			tc.create(t, childPath)
			childBytes, err := os.ReadFile(childPath)
			if err != nil {
				t.Fatal(err)
			}
			outerPath := filepath.Join(base, "outer.zip")
			createZipWithBytes(t, outerPath, map[string][]byte{tc.name: childBytes})
			fileSystem := &faultArchiveBrowseTempFS{}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseTempFS: fileSystem})
			defer browser.Close()
			outer := browser.OpenArchiveBrowseSession(outerPath)
			childEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), tc.name)
			start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: childEntry.Path})
			child := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
			inside := entryByName(t, archiveDirectoryListingForTest(t, browser, child.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inside.txt")
			stagedPath := browser.archiveBrowseSessions[child.SessionID].Staged.path
			tc.configure(fileSystem)
			viewer := browser.OpenViewer(inside.Path)
			if viewer.Error == "" {
				t.Fatal("expected injected staged viewer read failure")
			}
			if strings.Contains(viewer.Error, base) || strings.Contains(viewer.Error, stagedPath) {
				t.Fatalf("staged viewer error leaked path: %s", viewer.Error)
			}
			fileSystem.failRead = false
			fileSystem.failReadAt = false
		})
	}
}

func TestArchiveBrowseFinalRootCleanupRemovesArtifactsAndReportsRemoveFailure(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	staged, err := browser.stageArchiveEntry(context.Background(), session, node, nil)
	if err != nil {
		t.Fatal(err)
	}
	root := browser.archiveBrowseTempStore.root
	fileSystem.failRemove = true
	if err := staged.release(); err == nil {
		t.Fatal("expected injected per-file remove failure")
	}
	if _, err := os.Stat(staged.path); err != nil {
		t.Fatalf("injected remove unexpectedly deleted stage: %v", err)
	}
	fileSystem.failRemoveAll = true
	if err := browser.Close(); err == nil || strings.Contains(err.Error(), base) || strings.Contains(err.Error(), root) {
		t.Fatalf("final root cleanup failure missing or leaked a private path: %v", err)
	}
	fileSystem.failRemoveAll = false
	if err := browser.archiveBrowseTempStore.Close(); err != nil {
		t.Fatalf("successful final root cleanup retained a resolved failure: %v", err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary root remained after close: %v", err)
	}
}

func TestArchiveBrowseTempStoreNeverRemovesInjectedBaseRoot(t *testing.T) {
	base := t.TempDir()
	sentinel := filepath.Join(base, "sentinel")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileSystem := &faultArchiveBrowseTempFS{returnedRoot: base}
	store := newArchiveBrowseTempStore(base, fileSystem)
	if _, err := store.create(); err == nil {
		t.Fatal("expected unsafe temp root rejection")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if len(fileSystem.removeAllCalls) != 0 {
		t.Fatalf("unsafe base root was passed to RemoveAll: %#v", fileSystem.removeAllCalls)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Fatalf("base sentinel changed: %q, %v", got, err)
	}
}

func TestArchiveBrowseCanceledStageRemovesCandidate(t *testing.T) {
	base := t.TempDir()
	browser, session, node := archiveBrowseStageHarness(t, base, nil)
	operation := newArchiveBrowseIndexOperation("cancel-stage", "nested.zip", browser)
	operation.cancel()
	staged, err := browser.stageArchiveEntry(context.Background(), session, node, operation)
	if !errors.Is(err, errArchiveOperationCanceled) || staged != nil {
		t.Fatalf("canceled stage = %#v, %v", staged, err)
	}
	if root := browser.archiveBrowseTempStore.root; root != "" {
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			t.Fatal(readErr)
		}
		entries = archiveBrowseStagedEntries(entries)
		if len(entries) != 0 {
			t.Fatalf("canceled stage leaked candidates: %#v", entries)
		}
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCloseArchiveBrowseSessionReturnsStagedCleanupFailureAfterLogicalRemoval(t *testing.T) {
	fileSystem := &faultArchiveBrowseTempFS{}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: t.TempDir(),
		archiveBrowseTempFS:       fileSystem,
	})
	file, err := browser.archiveBrowseTempStore.create()
	if err != nil {
		t.Fatal(err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	staged := browser.archiveBrowseTempStore.publish(path, 1)
	browser.archiveBrowseSessions["staged-cleanup"] = &archiveBrowseSession{
		ID: "staged-cleanup", Staged: staged,
	}
	fileSystem.failRemove = true

	closeErr := browser.CloseArchiveBrowseSession("staged-cleanup")
	if closeErr == nil || closeErr.Error() != "archive temporary storage remove file failed" {
		t.Fatalf("active staged cleanup error = %v", closeErr)
	}
	if browser.archiveBrowseSessions["staged-cleanup"] != nil {
		t.Fatal("archive session remained registered after logical close")
	}
	if retryErr := staged.release(); retryErr == nil || retryErr.Error() != closeErr.Error() {
		t.Fatalf("staged release did not retain cleanup error: %v", retryErr)
	}
	if shutdownErr := browser.Close(); shutdownErr != nil {
		t.Fatalf("successful root shutdown retained staged cleanup failure: %v", shutdownErr)
	}
}

func TestArchiveBrowseSourceLeaseDefersParentCloseDuringStaging(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{writeStarted: make(chan struct{}), writeContinue: make(chan struct{})}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archiveVirtualPath(session.ID, node.Path)})
	select {
	case <-fileSystem.writeStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("nested staging did not reach blocked write")
	}
	browser.CloseArchiveBrowseSession(session.ID)
	browser.archiveBrowseMutex.Lock()
	retained := browser.archiveBrowseSessions[session.ID] != nil
	pins := browser.archiveBrowseSessionPins[session.ID]
	browser.archiveBrowseMutex.Unlock()
	if !retained || pins != 1 {
		t.Fatalf("source lease did not defer parent close: retained=%v pins=%d", retained, pins)
	}
	close(fileSystem.writeContinue)
	failed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if failed.Error != "archive source session was closed" {
		t.Fatalf("close-during-stage result = %#v", failed)
	}
	browser.archiveBrowseMutex.Lock()
	_, retained = browser.archiveBrowseSessions[session.ID]
	browser.archiveBrowseMutex.Unlock()
	if retained {
		t.Fatal("parent session remained after source lease release")
	}
	if root := browser.archiveBrowseTempStore.root; root != "" {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		entries = archiveBrowseStagedEntries(entries)
		if len(entries) != 0 {
			t.Fatalf("close-during-stage leaked files: %#v", entries)
		}
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func archiveBrowseStagedEntries(entries []os.DirEntry) []os.DirEntry {
	result := make([]os.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "nested-archive-") {
			result = append(result, entry)
		}
	}
	return result
}

func TestArchiveBrowseChildPublicationAtomicallyRejectsPendingParentClose(t *testing.T) {
	base := t.TempDir()
	browser, session, node := archiveBrowseStageHarness(t, base, nil)
	reached := make(chan struct{})
	continuePublish := make(chan struct{})
	browser.archiveBrowseBeforePublish = func() {
		close(reached)
		<-continuePublish
	}
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archiveVirtualPath(session.ID, node.Path)})
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("nested index did not reach publication barrier")
	}
	browser.CloseArchiveBrowseSession(session.ID)
	close(continuePublish)
	failed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if failed.Error != "archive source session was closed" || failed.SessionID != "" || failed.Path != "" {
		t.Fatalf("pending parent close published child: %#v", failed)
	}
	browser.archiveBrowseMutex.Lock()
	sessionCount := len(browser.archiveBrowseSessions)
	browser.archiveBrowseMutex.Unlock()
	if sessionCount != 0 {
		t.Fatalf("pending parent close retained sessions: %d", sessionCount)
	}
	if root := browser.archiveBrowseTempStore.root; root != "" {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		entries = archiveBrowseStagedEntries(entries)
		if len(entries) != 0 {
			t.Fatalf("pending parent close leaked staged files: %#v", entries)
		}
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveBrowseChildPublicationAtomicallyHonorsCancellation(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	reached := make(chan struct{})
	continuePublish := make(chan struct{})
	browser.archiveBrowseBeforePublish = func() {
		close(reached)
		<-continuePublish
	}
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archiveVirtualPath(session.ID, node.Path)})
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("nested index did not reach publication barrier")
	}
	browser.CancelArchiveBrowseIndexOperation(start.OperationID)
	fileSystem.failRemove = true
	close(continuePublish)
	canceled := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCanceled)
	if canceled.SessionID != "" || canceled.Path != "" || !strings.Contains(canceled.Error, "remove file failed") {
		t.Fatalf("canceled publication exposed child: %#v", canceled)
	}
	if strings.Contains(canceled.Error, base) || strings.Contains(canceled.Error, "nested-archive-") {
		t.Fatalf("canceled publication leaked private path: %#v", canceled)
	}
	browser.archiveBrowseMutex.Lock()
	sessionCount := len(browser.archiveBrowseSessions)
	parentRetained := browser.archiveBrowseSessions[session.ID] != nil
	browser.archiveBrowseMutex.Unlock()
	if sessionCount != 1 || !parentRetained {
		t.Fatalf("canceled child publication changed parent ownership: count=%d retained=%v", sessionCount, parentRetained)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserCloseWaitsForNestedStageBeforeRemovingRoot(t *testing.T) {
	base := t.TempDir()
	fileSystem := &faultArchiveBrowseTempFS{writeStarted: make(chan struct{}), writeContinue: make(chan struct{})}
	browser, session, node := archiveBrowseStageHarness(t, base, fileSystem)
	browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archiveVirtualPath(session.ID, node.Path)})
	select {
	case <-fileSystem.writeStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("nested staging did not reach blocked write")
	}
	tempRoot := browser.archiveBrowseTempStore.root
	closed := make(chan error, 1)
	go func() { closed <- browser.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("browser close returned while staging still used temp root: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(fileSystem.writeContinue)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("browser close: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("browser close did not finish after staging unblocked")
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("browser close retained nested temp root: %v", err)
	}
}

func TestArchiveBrowseViewerReadLeaseSurvivesConcurrentViewerClose(t *testing.T) {
	base := t.TempDir()
	innerPath := filepath.Join(base, "inner.zip")
	createZip(t, innerPath, map[string]string{"inside.txt": "blocked viewer read"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(base, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"inner.zip": innerBytes})
	fileSystem := &faultArchiveBrowseTempFS{}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseTempFS: fileSystem})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	innerEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inner.zip")
	index := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: innerEntry.Path})
	inner := waitForArchiveBrowseIndexStatus(t, browser, index.OperationID, FileOperationStatusCompleted)
	inside := entryByName(t, archiveDirectoryListingForTest(t, browser, inner.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inside.txt")
	viewer := browser.OpenViewer(inside.Path)
	if viewer.Error != "" {
		t.Fatal(viewer.Error)
	}
	stagedPath := browser.archiveBrowseSessions[inner.SessionID].Staged.path
	fileSystem.openStarted = make(chan struct{})
	fileSystem.openContinue = make(chan struct{})
	result := make(chan ViewerRange, 1)
	go func() { result <- browser.ReadViewerTextWindow(viewer.SessionID, 0, 0, 4, 1024) }()
	select {
	case <-fileSystem.openStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("viewer read did not reach blocked staged open")
	}
	browser.CloseArchiveBrowseSession(outer.SessionID)
	viewerClosed := make(chan error, 1)
	go func() { viewerClosed <- browser.CloseViewer(viewer.SessionID) }()
	select {
	case err := <-viewerClosed:
		t.Fatalf("viewer close returned before its in-flight read drained: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(stagedPath); err != nil {
		t.Fatalf("in-flight viewer read did not retain staged payload: %v", err)
	}
	close(fileSystem.openContinue)
	select {
	case window := <-result:
		if window.Error != "" || !rowsContainText(window.Rows, "blocked viewer read") {
			t.Fatalf("concurrent viewer close interrupted read: %#v", window)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("viewer read did not finish")
	}
	select {
	case err := <-viewerClosed:
		if err != nil {
			t.Fatalf("viewer close: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("viewer close did not finish after read drained")
	}
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("in-flight viewer lease retained stage after read: %v", err)
	}
}

func archiveBrowseStageHarness(t *testing.T, base string, fileSystem archiveBrowseTempFS) (*Browser, *archiveBrowseSession, *archiveBrowseNode) {
	t.Helper()
	innerPath := filepath.Join(base, "inner.zip")
	createZip(t, innerPath, map[string]string{"inside.txt": "inside"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(base, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"nested.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: base,
		archiveBrowseTempFS:       fileSystem,
	})
	opened := browser.OpenArchiveBrowseSession(outerPath)
	if opened.Error != "" {
		t.Fatalf("open outer archive: %s", opened.Error)
	}
	entry := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested.zip")
	parsed, ok := parseArchiveVirtualPath(entry.Path)
	if !ok {
		t.Fatalf("invalid nested archive path: %s", entry.Path)
	}
	session, node, found := browser.archiveBrowseNode(parsed.SessionID, parsed.EntryPath)
	if !found {
		t.Fatal("nested entry missing from outer archive")
	}
	return browser, session, node
}
