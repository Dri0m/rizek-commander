package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalDeleteUsesTrashSeriallyAndRecordsPartialResult(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	failed := filepath.Join(root, "failed")
	referent := filepath.Join(t.TempDir(), "referent.txt")
	link := filepath.Join(root, "referent-link")
	mustWriteFile(t, first, []byte("first"))
	mustMkdir(t, failed)
	mustWriteFile(t, referent, []byte("referent"))
	if err := os.Symlink(referent, link); err != nil {
		t.Fatal(err)
	}

	var calls []string
	trashRoot := t.TempDir()
	browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, path string) (string, error) {
		calls = append(calls, path)
		if path == failed {
			return "", errors.New("injected Trash failure")
		}
		target := filepath.Join(trashRoot, filepath.Base(path))
		if err := os.Rename(path, target); err != nil {
			return "", err
		}
		return target, nil
	})
	browser.localDeleteHooks.remove = func(string) error {
		t.Fatal("Trash mode invoked permanent removal")
		return nil
	}

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: first, Kind: string(FileKindRegular)},
			{Path: failed, Kind: string(FileKindDirectory)},
			{Path: link, Kind: string(FileKindSymlink)},
		}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModeTrash,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors {
		t.Fatalf("unexpected terminal snapshot: %#v", terminal)
	}
	if !terminal.HadIssueOrError {
		t.Fatalf("Trash failure did not latch terminal attention: %#v", terminal)
	}
	if !reflect.DeepEqual(calls, []string{first, failed, link}) {
		t.Fatalf("Trash calls were not serial and ordered: %#v", calls)
	}
	if terminal.Progress.CompletedFiles != 2 || terminal.Progress.FailedDirs != 1 {
		t.Fatalf("unexpected delete progress: %#v", terminal.Progress)
	}
	if _, err := os.Lstat(failed); err != nil {
		t.Fatalf("Trash failure removed the source: %v", err)
	}
	if contents, err := os.ReadFile(referent); err != nil || string(contents) != "referent" {
		t.Fatalf("symlink referent was mutated: contents=%q err=%v", contents, err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink entry was not moved: %v", err)
	}
	if len(terminal.Issues) != 3 || terminal.Issues[0].Target == "" {
		t.Fatalf("resulting Trash paths and failure were not retained: %#v", terminal.Issues)
	}
	waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Status == FileOperationStatusCompletedWithErrors &&
			len(entry.Issues) == 3 &&
			entry.Issues[0].Target != ""
	})
}

func TestLocalDeleteCollapsesNestedRootsAndRejectsPolicyAndVolumeRoots(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "directory")
	child := filepath.Join(directory, "child.txt")
	mustMkdir(t, directory)
	mustWriteFile(t, child, []byte("child"))
	var calls []string
	browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, path string) (string, error) {
		calls = append(calls, path)
		return filepath.Join(root, ".trash", filepath.Base(path)), nil
	})

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: child, Kind: string(FileKindRegular)},
			{Path: directory, Kind: string(FileKindDirectory)},
		}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModeTrash,
	})
	if terminal.Status != FileOperationStatusCompleted || !reflect.DeepEqual(calls, []string{directory}) {
		t.Fatalf("nested roots were not collapsed: snapshot=%#v calls=%#v", terminal, calls)
	}
	if terminal.HadIssueOrError || len(terminal.Issues) != 1 || terminal.Issues[0].Message != "Moved to Trash." {
		t.Fatalf("successful Trash result was classified as an issue: %#v", terminal)
	}

	if _, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: root}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModeTrash,
	}); err != nil {
		t.Fatalf("start should register before planning: %v", err)
	}
	waitForCondition(t, func() bool {
		audits := browser.ListOperationAudits()
		return len(audits) >= 2 && audits[0].Status == FileOperationStatusFailed
	}, "sandbox-root policy rejection")

	outside := filepath.Join(t.TempDir(), "outside.txt")
	mustWriteFile(t, outside, []byte("outside"))
	outsideTerminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: outside}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModeTrash,
	})
	if outsideTerminal.Status != FileOperationStatusFailed || len(calls) != 1 {
		t.Fatalf("outside policy path reached Trash: snapshot=%#v calls=%#v", outsideTerminal, calls)
	}

	volumeRoot := t.TempDir()
	volumeBrowser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{volumes: []Volume{{MountPath: volumeRoot}}},
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		TrashPath: func(context.Context, string) (string, error) {
			t.Fatal("protected volume root reached Trash")
			return "", nil
		},
	})
	t.Cleanup(func() { _ = volumeBrowser.Close() })
	volumeTerminal := startAndWaitLocalDelete(t, volumeBrowser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: volumeRoot}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModeTrash,
	})
	if volumeTerminal.Status != FileOperationStatusFailed {
		t.Fatalf("volume root was not rejected: %#v", volumeTerminal)
	}
}

func TestLocalDeleteCancelBetweenRootsAndQueueFIFO(t *testing.T) {
	root := t.TempDir()
	paths := []string{
		filepath.Join(root, "one.txt"),
		filepath.Join(root, "two.txt"),
		filepath.Join(root, "three.txt"),
	}
	for _, path := range paths {
		mustWriteFile(t, path, []byte(filepath.Base(path)))
	}
	entered := make(chan string, 3)
	release := make(chan struct{})
	var mu sync.Mutex
	var calls []string
	browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, path string) (string, error) {
		mu.Lock()
		calls = append(calls, path)
		call := len(calls)
		mu.Unlock()
		entered <- path
		if call == 1 {
			<-release
		}
		return filepath.Join(root, ".trash", filepath.Base(path)), nil
	})

	first, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: paths[0]}, {Path: paths[1]},
		}},
		Queue: FileOperationQueueA,
		Mode:  DeleteModeTrash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-entered; got != paths[0] {
		t.Fatalf("unexpected first Trash call: %s", got)
	}
	second, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: paths[2]}}},
		Queue:  FileOperationQueueA,
		Mode:   DeleteModeTrash,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, second.OperationID, FileOperationStatusQueued)
	if _, err := browser.CancelFileOperation(first.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	canceled := waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusCanceled)
	if canceled.Progress.CompletedFiles != 1 {
		t.Fatalf("first root did not finish before cancellation: %#v", canceled.Progress)
	}
	waitForFileOperationStatus(t, browser, second.OperationID, FileOperationStatusCompleted)
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(calls, []string{paths[0], paths[2]}) {
		t.Fatalf("cancel or queue ordering was wrong: %#v", calls)
	}
}

func TestLocalDeleteBrowserCloseCancelsAndWaits(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "blocked.txt")
	mustWriteFile(t, path, []byte("blocked"))
	entered := make(chan struct{})
	exited := make(chan struct{})
	policy := mustSandboxFilesystemPolicy(t, root)
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  policy,
		TrashPath: func(ctx context.Context, _ string) (string, error) {
			close(entered)
			<-ctx.Done()
			close(exited)
			return "", ctx.Err()
		},
	})
	started, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: path}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModeTrash,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	done := make(chan error, 1)
	go func() { done <- browser.Close() }()
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("Browser.Close did not cancel the Trash helper")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Browser.Close returned before the Delete runner")
	}
	if snapshot := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled); snapshot.Status != FileOperationStatusCanceled {
		t.Fatalf("unexpected shutdown status: %#v", snapshot)
	}
}

func TestBrowserSelectsNativeTrashHelperByDefault(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
	})
	t.Cleanup(func() { _ = browser.Close() })
	if reflect.ValueOf(browser.trashPath).Pointer() != reflect.ValueOf(nativeTrashPath).Pointer() {
		t.Fatal("Browser did not select the platform Trash helper")
	}
}

func TestLocalDeleteRejectsRootReplacementBeforeTrash(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("planned"))
	var trashCalls int
	browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, _ string) (string, error) {
		trashCalls++
		return "", nil
	})
	browser.localDeleteHooks.beforeTrash = func(path string) {
		replaceLocalTestPath(t, path, func() error {
			return os.WriteFile(path, []byte("current"), 0o600)
		})
	}

	result := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: source}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModeTrash,
	})
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 ||
		len(result.Issues) == 0 ||
		result.Issues[len(result.Issues)-1].Message != errLocalSourceChanged.Error() {
		t.Fatalf("Trash source-change result = %#v", result)
	}
	if trashCalls != 0 {
		t.Fatalf("replacement reached Trash: calls=%d", trashCalls)
	}
	assertFileContents(t, source, "current")
}

func TestLocalPermanentDeleteRemovesExactPostorderTreeAndAuditsMode(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	nested := filepath.Join(tree, "nested")
	file := filepath.Join(tree, "alpha.txt")
	nestedFile := filepath.Join(nested, "beta.txt")
	link := filepath.Join(tree, "outside-link")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	mustMkdir(t, tree)
	mustMkdir(t, nested)
	mustWriteFile(t, file, []byte("alpha"))
	mustWriteFile(t, nestedFile, []byte("beta"))
	mustWriteFile(t, outside, []byte("outside"))
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	browser := newLocalDeleteTestBrowser(t, root, func(context.Context, string) (string, error) {
		t.Fatal("permanent Delete reached Trash")
		return "", nil
	})
	var removed []string
	browser.localDeleteHooks.remove = func(path string) error {
		removed = append(removed, path)
		return (operationFileOps{policy: browser.fileOpsPolicy}).remove(path)
	}

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: tree}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModePermanent,
	})
	if terminal.Status != FileOperationStatusCompleted ||
		terminal.DeleteMode != DeleteModePermanent ||
		terminal.Totals.Files != 3 ||
		terminal.Totals.Dirs != 2 {
		t.Fatalf("permanent Delete snapshot = %#v", terminal)
	}
	wantRemoved := []string{file, nestedFile, nested, link, tree}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("exact permanent removal order = %#v, want %#v", removed, wantRemoved)
	}
	assertPathMissing(t, tree)
	assertFileContents(t, outside, "outside")
	audit := waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Status == FileOperationStatusCompleted
	})
	if audit.DeleteMode != DeleteModePermanent {
		t.Fatalf("permanent Delete audit mode = %q", audit.DeleteMode)
	}
}

func TestLocalPermanentDeleteLeavesNewChildAndReplacementButContinuesIndependentRoot(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	plannedChild := filepath.Join(tree, "planned.txt")
	newChild := filepath.Join(tree, "new.txt")
	replaced := filepath.Join(root, "replace.txt")
	independent := filepath.Join(root, "z-independent.txt")
	mustMkdir(t, tree)
	mustWriteFile(t, plannedChild, []byte("planned"))
	mustWriteFile(t, replaced, []byte("planned"))
	mustWriteFile(t, independent, []byte("independent"))

	browser := newLocalDeleteTestBrowser(t, root, nil)
	browser.localDeleteHooks.beforePermanentRemove = func(path string) {
		switch path {
		case tree:
			mustWriteFile(t, newChild, []byte("new"))
		case replaced:
			replaceLocalTestPath(t, path, func() error {
				return os.WriteFile(path, []byte("replacement"), 0o600)
			})
		}
	}

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: tree}, {Path: replaced}, {Path: independent},
		}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModePermanent,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		terminal.Progress.FailedFiles != 1 ||
		terminal.Progress.FailedDirs != 1 ||
		!strings.Contains(joinIssueMessages(terminal.Issues), errLocalSourceChanged.Error()) {
		t.Fatalf("changed permanent Delete = %#v", terminal)
	}
	assertFileContents(t, newChild, "new")
	assertFileContents(t, replaced, "replacement")
	assertPathMissing(t, independent)
}

func TestLocalPermanentDeleteCancellationStopsBetweenExactEntries(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "one.txt")
	second := filepath.Join(root, "two.txt")
	mustWriteFile(t, first, []byte("one"))
	mustWriteFile(t, second, []byte("two"))
	entered := make(chan struct{})
	release := make(chan struct{})
	browser := newLocalDeleteTestBrowser(t, root, nil)
	browser.localDeleteHooks.beforePermanentRemove = func(path string) {
		if path == first {
			close(entered)
			<-release
		}
	}

	started, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModePermanent,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	canceled := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if canceled.Progress.CompletedFiles != 1 || canceled.DeleteMode != DeleteModePermanent {
		t.Fatalf("canceled permanent Delete = %#v", canceled)
	}
	assertPathMissing(t, first)
	assertFileContents(t, second, "two")
}

func TestDeleteModeValidationAndProtectedRoots(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalDeleteTestBrowser(t, root, nil)
	for _, mode := range []DeleteMode{"", "unknown"} {
		if _, err := browser.StartDeleteOperation(DeleteOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{Path: source}}},
			Queue:  FileOperationQueueImmediate,
			Mode:   mode,
		}); err == nil {
			t.Fatalf("Delete mode %q was accepted", mode)
		}
	}

	for _, mode := range []DeleteMode{DeleteModeTrash, DeleteModePermanent} {
		started, err := browser.StartDeleteOperation(DeleteOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{Path: root}}},
			Queue:  FileOperationQueueImmediate,
			Mode:   mode,
		})
		if err != nil {
			t.Fatalf("protected root start for %q: %v", mode, err)
		}
		terminal := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
			return fileOperationStatusTerminal(snapshot.Status)
		})
		if terminal.Status != FileOperationStatusFailed || terminal.DeleteMode != mode {
			t.Fatalf("protected root mode %q = %#v", mode, terminal)
		}
	}
}

func TestMountedLocalPermanentDeleteUsesLocalExactRemoval(t *testing.T) {
	volumeRoot := t.TempDir()
	source := filepath.Join(volumeRoot, "source.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{volumes: []Volume{{MountPath: volumeRoot}}},
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		TrashPath: func(context.Context, string) (string, error) {
			t.Fatal("mounted permanent Delete reached Trash")
			return "", nil
		},
	})
	t.Cleanup(func() { _ = browser.Close() })

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: source}}},
		Queue:  FileOperationQueueImmediate,
		Mode:   DeleteModePermanent,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("mounted permanent Delete = %#v", terminal)
	}
	assertPathMissing(t, source)
}

func newLocalDeleteTestBrowser(t *testing.T, root string, trash TrashPathFunc) *Browser {
	t.Helper()
	policy := mustSandboxFilesystemPolicy(t, root)
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  policy,
		TrashPath:      trash,
	})
	t.Cleanup(func() { _ = browser.Close() })
	return browser
}

func startAndWaitLocalDelete(t *testing.T, browser *Browser, request DeleteOperationRequest) FileOperationSnapshot {
	t.Helper()
	started, err := browser.StartDeleteOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	return waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return fileOperationStatusTerminal(snapshot.Status)
	})
}
