package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestArchiveOpenOperationReportsProgressDeduplicatesAndCancelsCleanly(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	payload := []byte(strings.Repeat("archive progress payload\n", 120_000))
	createZipWithBytes(t, archivePath, map[string][]byte{
		"first.txt":  payload,
		"second.txt": []byte("second"),
	})
	browser := newArchiveOpenTestBrowser(base)
	opened := openArchiveForOpenTest(t, browser, archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}

	reachedProgress := make(chan struct{})
	releaseProgress := make(chan struct{})
	var blocked atomic.Bool
	browser.archiveOpenProgressHook = func(snapshot ArchiveOpenSnapshot) {
		if snapshot.Phase == ArchiveOpenPhaseMaterializing && snapshot.ProcessedBytes > 0 && blocked.CompareAndSwap(false, true) {
			close(reachedProgress)
			<-releaseProgress
		}
	}
	var launched atomic.Int64
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		launched.Add(1)
		return "test launcher", nil
	}

	firstPath := archiveVirtualPath(opened.SessionID, "first.txt")
	started := browser.StartArchiveOpenOperation(firstPath)
	duplicate := browser.StartArchiveOpenOperation(firstPath)
	if started.OperationID == "" || duplicate.OperationID != started.OperationID {
		t.Fatalf("same-path starts were not deduplicated: %#v %#v", started, duplicate)
	}
	select {
	case <-reachedProgress:
	case <-time.After(3 * time.Second):
		t.Fatal("archive open did not publish byte progress")
	}
	progress := browser.GetArchiveOpenOperationSnapshot(started.OperationID)
	if progress.ProcessedBytes <= 0 || progress.TotalBytes != int64(len(payload)) || progress.Phase != ArchiveOpenPhaseMaterializing {
		t.Fatalf("progress snapshot = %#v", progress)
	}

	second := browser.StartArchiveOpenOperation(archiveVirtualPath(opened.SessionID, "second.txt"))
	if second.OperationID == "" || second.OperationID == started.OperationID {
		t.Fatalf("different-path operation = %#v", second)
	}
	waitForArchiveOpenStatus(t, browser, second.OperationID, FileOperationStatusCompleted)

	canceling := browser.CancelArchiveOpenOperation(started.OperationID)
	if canceling.Status != FileOperationStatusCanceling || !canceling.CancelRequested {
		t.Fatalf("cancel snapshot = %#v", canceling)
	}
	close(releaseProgress)
	canceled := waitForArchiveOpenStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if canceled.LaunchAttempted || canceled.ProcessedBytes <= 0 || canceled.Error != "" {
		t.Fatalf("canceled snapshot = %#v", canceled)
	}
	if launched.Load() != 1 {
		t.Fatalf("launcher calls = %d, want only the second operation", launched.Load())
	}
	browser.archiveBrowseStorageMutex.Lock()
	reserved := browser.archiveBrowseStorageReserved
	browser.archiveBrowseStorageMutex.Unlock()
	if reserved != 0 {
		t.Fatalf("storage reservation after cancellation = %d", reserved)
	}
	browser.archiveOpenManager.mutex.Lock()
	openRoot := browser.archiveOpenManager.root
	browser.archiveOpenManager.mutex.Unlock()
	entries, err := os.ReadDir(openRoot)
	if err != nil {
		t.Fatal(err)
	}
	openDirectories := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "open-") {
			openDirectories++
		}
	}
	if openDirectories != 1 {
		t.Fatalf("temporary open directories = %d, want only the launched second entry", openDirectories)
	}
	if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatalf("archive lease remained after cancellation: %v", err)
	}
	browser.CloseArchiveOpenOperation(started.OperationID)
	browser.CloseArchiveOpenOperation(second.OperationID)
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveOpenOperationCancelAtLaunchRetainsAttemptedArtifact(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"report.txt": []byte("payload")})
	browser := newArchiveOpenTestBrowser(base)
	opened := openArchiveForOpenTest(t, browser, archivePath)
	entryPath := archiveVirtualPath(opened.SessionID, "report.txt")
	launchStarted := make(chan string, 1)
	browser.fileOpenRunner = func(ctx context.Context, path string) (string, error) {
		launchStarted <- path
		<-ctx.Done()
		return "test launcher", ctx.Err()
	}

	started := browser.StartArchiveOpenOperation(entryPath)
	var artifactPath string
	select {
	case artifactPath = <-launchStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("launcher was not reached")
	}
	browser.CancelArchiveOpenOperation(started.OperationID)
	failed := waitForArchiveOpenStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	if !failed.LaunchAttempted || !strings.Contains(failed.Error, "Opened a temporary copy") {
		t.Fatalf("launch-race snapshot = %#v", failed)
	}
	if _, err := os.Stat(artifactPath); err != nil {
		t.Fatalf("attempted launch artifact was not retained: %v", err)
	}
	browser.archiveOpenManager.mutex.Lock()
	retained := browser.archiveOpenManager.retained
	browser.archiveOpenManager.mutex.Unlock()
	if retained != 1 {
		t.Fatalf("retained artifact count = %d", retained)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(artifactPath); err != nil {
		t.Fatalf("shutdown removed attempted launch artifact: %v", err)
	}
}

func TestArchiveOpenOperationCancelBeforeLaunchCommitPreventsLaunch(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"report.txt": []byte("payload")})
	beforeLaunch := make(chan struct{})
	releaseLaunch := make(chan struct{})
	var paused atomic.Bool
	browser := newArchiveOpenTestBrowser(base)
	browser.archiveOpenBeforeLaunchHook = func(ArchiveOpenSnapshot) {
		if paused.CompareAndSwap(false, true) {
			close(beforeLaunch)
			<-releaseLaunch
		}
	}
	var launched atomic.Int64
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		launched.Add(1)
		return "test launcher", nil
	}
	opened := openArchiveForOpenTest(t, browser, archivePath)
	started := browser.StartArchiveOpenOperation(archiveVirtualPath(opened.SessionID, "report.txt"))
	select {
	case <-beforeLaunch:
	case <-time.After(3 * time.Second):
		t.Fatal("archive open did not reach the launch commit gate")
	}
	browser.CancelArchiveOpenOperation(started.OperationID)
	close(releaseLaunch)
	canceled := waitForArchiveOpenStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if canceled.LaunchAttempted || launched.Load() != 0 {
		t.Fatalf("cancel before launch commit reached launcher: snapshot=%#v calls=%d", canceled, launched.Load())
	}
	browser.archiveOpenManager.mutex.Lock()
	retained := browser.archiveOpenManager.retained
	browser.archiveOpenManager.mutex.Unlock()
	if retained != 0 {
		t.Fatalf("cancel before launch commit retained %d artifacts", retained)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveOpenOperationShutdownCancelsDrainsAndRejectsNewStarts(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{
		"report.txt": []byte(strings.Repeat("shutdown payload\n", 120_000)),
	})
	browser := newArchiveOpenTestBrowser(base)
	opened := openArchiveForOpenTest(t, browser, archivePath)
	reachedProgress := make(chan struct{})
	releaseProgress := make(chan struct{})
	var blocked atomic.Bool
	browser.archiveOpenProgressHook = func(snapshot ArchiveOpenSnapshot) {
		if snapshot.ProcessedBytes > 0 && blocked.CompareAndSwap(false, true) {
			close(reachedProgress)
			<-releaseProgress
		}
	}
	started := browser.StartArchiveOpenOperation(archiveVirtualPath(opened.SessionID, "report.txt"))
	select {
	case <-reachedProgress:
	case <-time.After(3 * time.Second):
		t.Fatal("archive open did not begin")
	}
	closed := make(chan error, 1)
	go func() { closed <- browser.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("browser closed before archive worker drained: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseProgress)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("browser shutdown did not drain archive open")
	}
	terminal := browser.GetArchiveOpenOperationSnapshot(started.OperationID)
	if terminal.Status != FileOperationStatusCanceled {
		t.Fatalf("shutdown snapshot = %#v", terminal)
	}
	rejected := browser.StartArchiveOpenOperation("rizek://archive/late")
	if rejected.Status != FileOperationStatusFailed || !strings.Contains(rejected.Error, "closing") {
		t.Fatalf("post-shutdown start = %#v", rejected)
	}
}

func TestArchiveOpenOperationPreservesRealFailureThatRacesCancel(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"report.txt": []byte("payload")})
	quarantineStarted := make(chan struct{})
	releaseQuarantine := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: base,
		archiveOpenTempBaseRoot:   base,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return 20 * 1024 * 1024 * 1024, nil
		},
		archiveOpenQuarantine: func(context.Context, string, string) error {
			close(quarantineStarted)
			<-releaseQuarantine
			return errors.New("quarantine integrity failure")
		},
	})
	opened := openArchiveForOpenTest(t, browser, archivePath)
	started := browser.StartArchiveOpenOperation(archiveVirtualPath(opened.SessionID, "report.txt"))
	select {
	case <-quarantineStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("quarantine was not reached")
	}
	browser.CancelArchiveOpenOperation(started.OperationID)
	close(releaseQuarantine)
	failed := waitForArchiveOpenStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "quarantine integrity failure") {
		t.Fatalf("real failure racing cancel was hidden: %#v", failed)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveOpenOperationReactivationSkipsTerminalActiveMapping(t *testing.T) {
	browser := newArchiveOpenTestBrowser(t.TempDir())
	path := "rizek://archive/archive-stale/cmVwb3J0LnR4dA"
	stale := &archiveOpenOperation{
		browser: browser,
		id:      "archive-open-stale",
		path:    path,
		status:  FileOperationStatusCompleted,
		phase:   ArchiveOpenPhaseLaunching,
	}
	browser.archiveOpenOperations[stale.id] = stale
	browser.archiveOpenActiveByPath[path] = stale.id

	started := browser.StartArchiveOpenOperation(path)
	if started.OperationID == stale.id || started.OperationID == "" {
		t.Fatalf("reactivation reused terminal active mapping: %#v", started)
	}
	waitForArchiveOpenStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func waitForArchiveOpenStatus(t *testing.T, browser *Browser, operationID string, expected FileOperationStatus) ArchiveOpenSnapshot {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetArchiveOpenOperationSnapshot(operationID)
		if snapshot.Status == expected {
			return snapshot
		}
		if snapshot.Status == FileOperationStatusFailed && expected != FileOperationStatusFailed {
			t.Fatalf("archive open failed while waiting for %s: %#v", expected, snapshot)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for archive open status %s", expected)
	return ArchiveOpenSnapshot{}
}
