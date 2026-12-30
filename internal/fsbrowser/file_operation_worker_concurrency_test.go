package fsbrowser

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Block the second write of every file: a serial per-root runner cannot reach
// all worker gates. No storage timing or macOS buffering assumptions are needed.
func TestMoveSelectedFilesShareTransferWorkers(t *testing.T) {
	testSelectedFilesShareTransferWorkers(t, true)
}

func TestCopySelectedFilesShareTransferWorkers(t *testing.T) {
	testSelectedFilesShareTransferWorkers(t, false)
}

func testSelectedFilesShareTransferWorkers(t *testing.T, move bool) {
	t.Helper()
	for _, remoteSource := range []bool{false, true} {
		for _, cancel := range []bool{false, true} {
			t.Run(fmt.Sprintf("sftp=%t/cancel=%t", remoteSource, cancel), func(t *testing.T) {
				source, target := t.TempDir(), t.TempDir()
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
				browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
				workerCount := 4
				var sessionID string
				if remoteSource {
					workerCount = 8
					sessionID = browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: source}).info.SessionID
				}
				payload := bytes.Repeat([]byte("abcd"), localCopyBufferSize/2)
				var sources []CopySource
				for i := range workerCount {
					name := fmt.Sprintf("photo-%d.bin", i)
					sourcePath := filepath.Join(source, name)
					mustWriteFile(t, sourcePath, payload)
					if remoteSource {
						sourcePath = encodeRemotePath(sessionID, "/"+name)
					}
					sources = append(sources, CopySource{Path: sourcePath})
				}
				entered := make(chan struct{}, workerCount)
				release := make(chan struct{})
				var releaseOnce sync.Once
				unblock := func() { releaseOnce.Do(func() { close(release) }) }
				defer unblock()
				browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
					file, temp, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
					writes := 0
					return &firstDataWriteGate{WriteCloser: file, afterWrite: func() {
						writes++
						if writes == 2 {
							entered <- struct{}{}
							<-release
						}
					}}, temp, err
				}
				var started FileOperationSnapshot
				var err error
				if move {
					started, err = browser.StartMoveOperation(MoveOperationRequest{
						Source: OperationSourceInput{Sources: sources}, TargetPath: target, TargetIsDirectory: true,
						ConflictPolicy: FileConflictSkip, Workers: workerCount, Queue: FileOperationQueueImmediate,
					})
				} else {
					started, err = browser.StartCopyOperation(CopyOperationRequest{
						Source: OperationSourceInput{Sources: sources}, TargetPath: target, TargetIsDirectory: true,
						ConflictPolicy: FileConflictSkip, Workers: workerCount, Queue: FileOperationQueueImmediate,
					})
				}
				if err != nil {
					t.Fatal(err)
				}
				deadline := time.NewTimer(3 * time.Second)
				defer deadline.Stop()
				for range workerCount {
					select {
					case <-entered:
					case <-deadline.C:
						t.Fatalf("%d selected files did not transfer concurrently", workerCount)
					}
				}
				snapshot, err := browser.GetFileOperationSnapshot(started.OperationID)
				if err != nil {
					t.Fatal(err)
				}
				if len(snapshot.Workers) != workerCount || snapshot.EffectiveWorkers != workerCount || snapshot.RequestedWorkers != workerCount {
					t.Fatalf("workers = %#v", snapshot.Workers)
				}
				paths := make(map[string]bool)
				for i, worker := range snapshot.Workers {
					if worker.Index != i+1 || worker.SourcePath == "" || worker.BytesCompleted != localCopyBufferSize || worker.BytesTotal != int64(len(payload)) {
						t.Fatalf("worker %d = %#v", i, worker)
					}
					paths[worker.SourcePath] = true
				}
				if len(paths) != workerCount {
					t.Fatalf("duplicate worker sources: %#v", snapshot.Workers)
				}
				if cancel {
					if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
						t.Fatal(err)
					}
				}
				unblock()
				status := FileOperationStatusCompleted
				if cancel {
					status = FileOperationStatusCanceled
				}
				terminal := waitForFileOperationStatus(t, browser, started.OperationID, status)
				if !cancel && (terminal.Progress.CompletedFiles != int64(workerCount) || terminal.Progress.CompletedBytes != int64(workerCount)*int64(len(payload))) {
					t.Fatalf("completion = %#v", terminal)
				}
				for i := range workerCount {
					name := fmt.Sprintf("photo-%d.bin", i)
					if cancel || !move {
						data, err := os.ReadFile(filepath.Join(source, name))
						if err != nil || !bytes.Equal(data, payload) {
							t.Fatalf("source changed: %v", err)
						}
					} else {
						assertPathMissing(t, filepath.Join(source, name))
					}
					if cancel {
						assertPathMissing(t, filepath.Join(target, name))
					} else {
						data, err := os.ReadFile(filepath.Join(target, name))
						if err != nil || !bytes.Equal(data, payload) {
							t.Fatalf("destination differs: %v", err)
						}
					}
				}
				assertNoCopyTemps(t, target)
			})
		}
	}
}

func TestConcurrentMoveKeepsIncompleteRoots(t *testing.T) {
	for _, remoteSource := range []bool{false, true} {
		t.Run(fmt.Sprintf("sftp=%t", remoteSource), func(t *testing.T) {
			source, target := t.TempDir(), t.TempDir()
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
			for _, root := range []string{"good", "bad", "skipped"} {
				mustMkdir(t, filepath.Join(source, root))
				mustWriteFile(t, filepath.Join(source, root, "one.txt"), []byte("one"))
				mustWriteFile(t, filepath.Join(source, root, "two.txt"), []byte("two"))
			}
			mustMkdir(t, filepath.Join(target, "skipped"))
			mustWriteFile(t, filepath.Join(target, "skipped", "one.txt"), []byte("original"))
			var sessionID string
			if remoteSource {
				sessionID = browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: source}).info.SessionID
			}
			var sources []CopySource
			for _, name := range []string{"bad", "good", "skipped"} {
				sourcePath := filepath.Join(source, name)
				if remoteSource {
					sourcePath = encodeRemotePath(sessionID, "/"+name)
				}
				sources = append(sources, CopySource{Path: sourcePath})
			}
			browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
				if targetPath == filepath.Join(target, "bad", "two.txt") {
					return nil, "", fmt.Errorf("injected destination failure")
				}
				return (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
			}
			terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
				Source: OperationSourceInput{Sources: sources}, TargetPath: target, TargetIsDirectory: true,
				ConflictPolicy: FileConflictSkip, Workers: 4, Queue: FileOperationQueueImmediate,
				Behavior: FileOperationBehavior{KeepPartiallyMovedRoots: true},
			})
			if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 4 || terminal.Progress.SkippedFiles != 1 || terminal.Progress.FailedFiles != 1 {
				t.Fatalf("result = %#v", terminal)
			}
			assertPathMissing(t, filepath.Join(source, "good"))
			for _, name := range []string{"one.txt", "two.txt"} {
				assertFileContents(t, filepath.Join(target, "good", name), name[:3])
				for _, root := range []string{"bad", "skipped"} {
					assertFileContents(t, filepath.Join(source, root, name), name[:3])
				}
			}
			assertFileContents(t, filepath.Join(target, "bad", "one.txt"), "one")
			assertPathMissing(t, filepath.Join(target, "bad", "two.txt"))
			assertFileContents(t, filepath.Join(target, "skipped", "one.txt"), "original")
			assertNoCopyTemps(t, target)
		})
	}
}

func TestLocalMoveCancellationBeforeSourceCleanupKeepsAllSources(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	var sources []CopySource
	for _, name := range []string{"one", "two"} {
		sourcePath := filepath.Join(source, name)
		mustWriteFile(t, sourcePath, []byte(name))
		sources = append(sources, CopySource{Path: sourcePath})
	}
	browser.localMoveHooks.beforeSourceCleanup = func(string) {
		browser.operationMutex.Lock()
		defer browser.operationMutex.Unlock()
		for _, session := range browser.fileOperations {
			session.cancel()
		}
	}
	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: sources}, TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCanceled {
		t.Fatalf("result = %#v", terminal)
	}
	for _, name := range []string{"one", "two"} {
		assertFileContents(t, filepath.Join(source, name), name)
		assertFileContents(t, filepath.Join(target, name), name)
	}
}
