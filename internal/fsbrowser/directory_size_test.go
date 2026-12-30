package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectorySizeSessionCountsRegularFilesOnly(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	if err := os.Mkdir(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	mustWriteFile(t, filepath.Join(root, "nested", "beta.txt"), []byte("beta"))
	mustWriteFile(t, filepath.Join(root, "target.txt"), []byte("target"))
	mustPolicySymlink(t, filepath.Join(root, "target.txt"), filepath.Join(root, "link-to-file"))
	mustPolicySymlink(t, filepath.Join(root, "nested"), filepath.Join(root, "link-to-dir"))

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	start := browser.StartDirectorySizeCount(root)
	snapshot := waitForDirectorySizeStatus(t, browser, start.SessionID, DirectorySizeStatusCompleted)

	if snapshot.Bytes != int64(len("alpha")+len("beta")+len("target")) {
		t.Fatalf("expected regular file bytes only, got %#v", snapshot)
	}
	if snapshot.Files != 3 {
		t.Fatalf("expected 3 regular files, got %#v", snapshot)
	}
	if snapshot.Dirs != 2 {
		t.Fatalf("expected root and nested dirs only, got %#v", snapshot)
	}
}

func TestArchiveDirectorySizeUsesPublishedIndexWithoutReopeningSource(t *testing.T) {
	for _, test := range []struct {
		name      string
		configure func(*BrowserOptions)
	}{
		{name: "memory"},
		{name: "disk", configure: func(options *BrowserOptions) {
			options.archiveBrowseIndexFactory = newArchiveBrowseIndex
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "items.zip")
			createZip(t, archivePath, map[string]string{
				"docs/alpha.txt":     "alpha",
				"docs/nested/b.txt":  "beta",
				"directory/nope.txt": "not counted",
			})
			options := BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: root}
			if test.configure != nil {
				test.configure(&options)
			}
			browser := NewBrowserWithOptions(options)
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatal(opened.Error)
			}
			if err := os.Remove(archivePath); err != nil {
				t.Fatal(err)
			}

			start := browser.StartDirectorySizeCount(archiveVirtualPath(opened.SessionID, "docs"))
			snapshot := waitForDirectorySizeStatus(t, browser, start.SessionID, DirectorySizeStatusCompleted)
			if snapshot.Bytes != int64(len("alpha")+len("beta")) || snapshot.Files != 2 || snapshot.Dirs != 2 {
				t.Fatalf("archive directory size = %#v", snapshot)
			}
		})
	}
}

func TestArchiveDirectorySizeRejectsFilesAndStaleSessions(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "items.zip")
	createZip(t, archivePath, map[string]string{"docs/item.txt": "item"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	fileResult := browser.StartDirectorySizeCount(archiveVirtualPath(opened.SessionID, "docs/item.txt"))
	if fileResult.Status != DirectorySizeStatusFailed || !strings.Contains(fileResult.Error, "requires a directory") {
		t.Fatalf("archive file directory size = %#v", fileResult)
	}
	if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	stale := browser.StartDirectorySizeCount(archiveVirtualPath(opened.SessionID, "docs"))
	if stale.Status != DirectorySizeStatusFailed || !strings.Contains(stale.Error, "remains open") {
		t.Fatalf("stale archive directory size = %#v", stale)
	}
}

func TestArchiveDirectorySizeDoesNotReadIndexedSFTPSource(t *testing.T) {
	remoteRoot := t.TempDir()
	createZip(t, filepath.Join(remoteRoot, "items.zip"), map[string]string{"docs/item.txt": "item"})
	dialer := &scriptedRemoteDialer{root: remoteRoot, readStarted: make(chan struct{})}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		RemoteDialer:  dialer,
	})
	defer browser.Close()
	connected := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connected.Error != "" {
		t.Fatal(connected.Error)
	}
	builder, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.add("docs/item.txt", FileKindRegular, 4, 0o644, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	index, err := builder.finish(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser.archiveBrowseSessions["archive-sftp"] = &archiveBrowseSession{
		ID:         "archive-sftp",
		SourcePath: encodeRemotePath(connected.Session.SessionID, "/items.zip"),
		Index:      index,
	}

	start := browser.StartDirectorySizeCount(archiveVirtualPath("archive-sftp", "docs"))
	snapshot := waitForDirectorySizeStatus(t, browser, start.SessionID, DirectorySizeStatusCompleted)
	if snapshot.Bytes != 4 || snapshot.Files != 1 {
		t.Fatalf("SFTP-backed archive directory size = %#v", snapshot)
	}
	select {
	case <-dialer.readStarted:
		t.Fatal("archive directory size read the indexed SFTP source")
	default:
	}
}

func TestArchiveDirectorySizeCancellationReleasesSessionPin(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	emits := captureDirectorySizeEmits(browser)
	builder, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.add("docs/item.txt", FileKindRegular, 4, 0o644, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	index, err := builder.finish(nil)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	index.backend = &blockingArchiveDirectorySizeBackend{
		archiveBrowseIndexBackend: index.backend,
		started:                   started,
	}
	browser.archiveBrowseSessions["archive-cancel"] = &archiveBrowseSession{ID: "archive-cancel", Index: index}

	start := browser.StartDirectorySizeCount(archiveVirtualPath("archive-cancel", "docs"))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("archive directory size did not acquire the index")
	}
	if err := browser.CloseArchiveBrowseSession("archive-cancel"); err != nil {
		t.Fatal(err)
	}
	browser.CancelDirectorySizeCount(start.SessionID)
	snapshot := waitForDirectorySizeEmit(t, emits)
	if snapshot.Status != DirectorySizeStatusCanceled || !snapshot.Canceled {
		t.Fatalf("canceled archive directory size = %#v", snapshot)
	}
	browser.archiveBrowseMutex.Lock()
	session, pins := browser.archiveBrowseSessions["archive-cancel"], browser.archiveBrowseSessionPins["archive-cancel"]
	browser.archiveBrowseMutex.Unlock()
	if session != nil || pins != 0 {
		t.Fatalf("cancellation retained archive session pin: session=%p pins=%d", session, pins)
	}
}

type blockingArchiveDirectorySizeBackend struct {
	archiveBrowseIndexBackend
	started chan struct{}
}

func (b *blockingArchiveDirectorySizeBackend) directorySize(ctx context.Context, _ string) (int64, int64, int64, error) {
	close(b.started)
	<-ctx.Done()
	return 0, 0, 0, ctx.Err()
}

func TestDirectorySizeSessionEmitsCompletedSnapshot(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	emits := captureDirectorySizeEmits(browser)

	start := browser.StartDirectorySizeCount(root)
	snapshot := waitForDirectorySizeEmit(t, emits)

	if snapshot.SessionID != start.SessionID || snapshot.Status != DirectorySizeStatusCompleted {
		t.Fatalf("expected completed emit for started session, got %#v", snapshot)
	}
	if snapshot.Bytes != int64(len("alpha")) || snapshot.Files != 1 {
		t.Fatalf("expected emitted counted bytes, got %#v", snapshot)
	}
	assertNoDirectorySizeEmit(t, emits)
}

func TestDirectorySizeSessionRejectsSymlinkRoot(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	link := filepath.Join(root, "link")
	mustPolicySymlink(t, target, link)

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	snapshot := browser.StartDirectorySizeCount(link)
	if snapshot.Status != DirectorySizeStatusFailed || !strings.Contains(snapshot.Error, "symlink root") {
		t.Fatalf("expected symlink root failure, got %#v", snapshot)
	}
}

func TestDirectorySizeSessionEmitsWarningSnapshot(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	emits := captureDirectorySizeEmits(browser)
	session := registeredDirectorySizeSession(browser, "directory-size-warning", t.TempDir())
	session.addFile(42)

	snapshot := session.finish(context.Background(), errors.New("read denied"))
	browser.emitDirectorySizeTerminalSnapshot(session, snapshot)
	emitted := waitForDirectorySizeEmit(t, emits)

	if emitted.Status != DirectorySizeStatusWarning || emitted.Warning != "read denied" || emitted.Bytes != 42 {
		t.Fatalf("expected warning emit with partial bytes, got %#v", emitted)
	}
	assertNoDirectorySizeEmit(t, emits)
}

func TestDirectorySizeSessionEmitsCanceledSnapshotWhileRegistered(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	emits := captureDirectorySizeEmits(browser)
	session := registeredDirectorySizeSession(browser, "directory-size-canceled", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())

	cancel()
	snapshot := session.finish(ctx, context.Canceled)
	browser.emitDirectorySizeTerminalSnapshot(session, snapshot)
	emitted := waitForDirectorySizeEmit(t, emits)

	if emitted.Status != DirectorySizeStatusCanceled || !emitted.Canceled {
		t.Fatalf("expected canceled emit, got %#v", emitted)
	}
	assertNoDirectorySizeEmit(t, emits)
}

func TestDirectorySizeSessionDoesNotEmitAfterSessionRemoved(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	emits := captureDirectorySizeEmits(browser)
	session := registeredDirectorySizeSession(browser, "directory-size-removed", t.TempDir())

	browser.CloseDirectorySizeCount(session.sessionID)
	snapshot := session.finish(context.Background(), nil)
	browser.emitDirectorySizeTerminalSnapshot(session, snapshot)

	assertNoDirectorySizeEmit(t, emits)
}

func TestDirectorySizeSessionCloseWaitsForInFlightEmit(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	session := registeredDirectorySizeSession(browser, "directory-size-emitting", t.TempDir())
	emitting := make(chan struct{})
	releaseEmit := make(chan struct{})
	browser.SetDirectorySizeCountSnapshotEmitter(func(DirectorySizeCountSnapshot) {
		close(emitting)
		<-releaseEmit
	})

	snapshot := session.finish(context.Background(), nil)
	emitDone := make(chan struct{})
	go func() {
		browser.emitDirectorySizeTerminalSnapshot(session, snapshot)
		close(emitDone)
	}()

	select {
	case <-emitting:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for directory size emit to start")
	}

	closeDone := make(chan struct{})
	go func() {
		browser.CloseDirectorySizeCount(session.sessionID)
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("close returned while directory size emit was in flight")
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseEmit)
	select {
	case <-emitDone:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for directory size emit to finish")
	}
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for close after directory size emit")
	}
}

func TestDirectorySizeSessionValidatesSandboxPolicy(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	snapshot := browser.StartDirectorySizeCount(outside)
	if snapshot.Status != DirectorySizeStatusFailed || !strings.Contains(snapshot.Error, "sandbox") {
		t.Fatalf("expected sandbox validation failure, got %#v", snapshot)
	}
}

func captureDirectorySizeEmits(browser *Browser) chan DirectorySizeCountSnapshot {
	emits := make(chan DirectorySizeCountSnapshot, 4)
	browser.SetDirectorySizeCountSnapshotEmitter(func(snapshot DirectorySizeCountSnapshot) {
		emits <- snapshot
	})
	return emits
}

func registeredDirectorySizeSession(browser *Browser, sessionID string, path string) *directorySizeSession {
	session := newDirectorySizeSession(sessionID, path)
	browser.directorySizeMutex.Lock()
	browser.directorySizeSessions[sessionID] = session
	browser.directorySizeMutex.Unlock()
	return session
}

func waitForDirectorySizeEmit(t *testing.T, emits <-chan DirectorySizeCountSnapshot) DirectorySizeCountSnapshot {
	t.Helper()
	select {
	case snapshot := <-emits:
		return snapshot
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for directory size emit")
		return DirectorySizeCountSnapshot{}
	}
}

func assertNoDirectorySizeEmit(t *testing.T, emits <-chan DirectorySizeCountSnapshot) {
	t.Helper()
	select {
	case snapshot := <-emits:
		t.Fatalf("unexpected directory size emit: %#v", snapshot)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestDirectorySizeSessionStopsOnFirstErrorWithPartialWarning(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "aaa-counted.txt"), []byte("counted"))
	blocked := filepath.Join(root, "zzz-blocked")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatalf("mkdir blocked: %v", err)
	}
	mustWriteFile(t, filepath.Join(blocked, "hidden.txt"), []byte("hidden"))
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatalf("chmod blocked: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(blocked, 0o755)
	})

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	emits := captureDirectorySizeEmits(browser)
	start := browser.StartDirectorySizeCount(root)
	snapshot := waitForDirectorySizeTerminal(t, browser, start.SessionID)
	if snapshot.Status == DirectorySizeStatusCompleted {
		t.Skip("directory permissions did not block ReadDir on this platform")
	}

	if snapshot.Status != DirectorySizeStatusWarning || snapshot.Warning == "" {
		t.Fatalf("expected warning status, got %#v", snapshot)
	}
	if snapshot.Bytes != int64(len("counted")) || snapshot.Files != 1 {
		t.Fatalf("expected partial counted bytes before warning, got %#v", snapshot)
	}
	emitted := waitForDirectorySizeEmit(t, emits)
	if emitted.Status != DirectorySizeStatusWarning || emitted.Bytes != snapshot.Bytes || emitted.Warning != snapshot.Warning {
		t.Fatalf("expected matching warning emit, got %#v for snapshot %#v", emitted, snapshot)
	}
}

func TestDirectorySizeSessionStopsOnLstatErrorWithPartialWarning(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "aaa-counted.txt"), []byte("counted"))
	blocked := filepath.Join(root, "zzz-blocked")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatalf("mkdir blocked: %v", err)
	}
	mustWriteFile(t, filepath.Join(blocked, "hidden.txt"), []byte("hidden"))
	if err := os.Chmod(blocked, 0o444); err != nil {
		t.Fatalf("chmod blocked: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(blocked, 0o755)
	})

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	start := browser.StartDirectorySizeCount(root)
	snapshot := waitForDirectorySizeTerminal(t, browser, start.SessionID)
	if snapshot.Status == DirectorySizeStatusCompleted || !strings.Contains(snapshot.Warning, "stat") {
		t.Skip("directory permissions did not produce a child Lstat error on this platform")
	}

	if snapshot.Status != DirectorySizeStatusWarning || snapshot.Warning == "" {
		t.Fatalf("expected warning status, got %#v", snapshot)
	}
	if snapshot.Bytes != int64(len("counted")) || snapshot.Files != 1 {
		t.Fatalf("expected partial counted bytes before lstat warning, got %#v", snapshot)
	}
}

func TestDirectorySizeSessionCancelAndClose(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	start := browser.StartDirectorySizeCount(root)
	canceled := browser.CancelDirectorySizeCount(start.SessionID)
	if canceled.Status != DirectorySizeStatusCanceled && canceled.Status != DirectorySizeStatusCompleted {
		t.Fatalf("expected canceled or already completed snapshot, got %#v", canceled)
	}

	browser.CloseDirectorySizeCount(start.SessionID)
	missing := browser.GetDirectorySizeCountSnapshot(start.SessionID)
	if missing.Status != DirectorySizeStatusFailed {
		t.Fatalf("expected missing snapshot after close, got %#v", missing)
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
	closed := browser.StartDirectorySizeCount(root)
	if closed.Status != DirectorySizeStatusFailed || !strings.Contains(closed.Message, "browser is closing") {
		t.Fatalf("expected start after browser close to fail, got %#v", closed)
	}
}

func TestDirectorySizeSessionCancelSignalsRunningSession(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	session := newDirectorySizeSession("directory-size-running", root)
	session.cancelFunc = cancel

	browser.directorySizeMutex.Lock()
	browser.directorySizeSessions[session.sessionID] = session
	browser.directorySizeWG.Add(1)
	browser.directorySizeMutex.Unlock()

	go func() {
		defer browser.directorySizeWG.Done()
		<-ctx.Done()
		<-release
	}()

	canceled := browser.CancelDirectorySizeCount(session.sessionID)
	if canceled.Status != DirectorySizeStatusCanceled || !canceled.Canceled {
		t.Fatalf("expected canceled snapshot, got %#v", canceled)
	}

	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("expected cancel to signal running directory size session")
	}

	close(release)
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
}

func TestBrowserCloseWaitsForRemovedDirectorySizeCount(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	session := newDirectorySizeSession("directory-size-blocked", root)
	session.cancelFunc = cancel

	browser.directorySizeMutex.Lock()
	browser.directorySizeSessions[session.sessionID] = session
	browser.directorySizeWG.Add(1)
	browser.directorySizeMutex.Unlock()

	go func() {
		defer browser.directorySizeWG.Done()
		<-ctx.Done()
		<-release
	}()

	browser.CloseDirectorySizeCount(session.sessionID)
	if snapshot := browser.GetDirectorySizeCountSnapshot(session.sessionID); snapshot.Status != DirectorySizeStatusFailed {
		t.Fatalf("expected visible directory size count to be removed, got %#v", snapshot)
	}

	closeDone := closeBrowserAsync(browser)
	assertCloseStillWaiting(t, closeDone, "removed directory size count")
	close(release)
	waitForBrowserClose(t, closeDone)
}

func waitForDirectorySizeTerminal(t *testing.T, browser *Browser, sessionID string) DirectorySizeCountSnapshot {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetDirectorySizeCountSnapshot(sessionID)
		switch snapshot.Status {
		case DirectorySizeStatusCompleted, DirectorySizeStatusWarning, DirectorySizeStatusCanceled, DirectorySizeStatusFailed:
			return snapshot
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for directory size session %q", sessionID)
	return DirectorySizeCountSnapshot{}
}

func waitForDirectorySizeStatus(t *testing.T, browser *Browser, sessionID string, status DirectorySizeStatus) DirectorySizeCountSnapshot {
	t.Helper()
	snapshot := waitForDirectorySizeTerminal(t, browser, sessionID)
	if snapshot.Status != status {
		t.Fatalf("expected directory size status %q, got %#v", status, snapshot)
	}
	return snapshot
}
