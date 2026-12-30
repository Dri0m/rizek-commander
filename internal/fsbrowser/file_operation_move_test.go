package fsbrowser

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLocalMoveNativeFileAndDirectoryUseRootOnlyPlans(t *testing.T) {
	root := t.TempDir()
	fileSource := filepath.Join(root, "source.txt")
	fileTarget := filepath.Join(root, "moved.txt")
	dirSource := filepath.Join(root, "source-dir")
	dirTarget := filepath.Join(root, "moved-dir")
	mustWriteFile(t, fileSource, []byte("file"))
	mustMkdir(t, dirSource)
	mustMkdir(t, filepath.Join(dirSource, "nested"))
	mustWriteFile(t, filepath.Join(dirSource, "nested", "child.txt"), []byte("child"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var walks atomic.Int64
	browser.localMoveHooks.beforeFallbackWalk = func(string) { walks.Add(1) }

	fileResult := startAndWaitLocalMove(t, browser, moveRequest(fileSource, fileTarget))
	if fileResult.Status != FileOperationStatusCompleted ||
		fileResult.Totals != (FileOperationTotals{Files: 1, Bytes: 4}) ||
		fileResult.Progress.CompletedFiles != 1 {
		t.Fatalf("native file move = %#v", fileResult)
	}
	assertPathMissing(t, fileSource)
	assertFileContents(t, fileTarget, "file")

	dirResult := startAndWaitLocalMove(t, browser, moveRequest(dirSource, dirTarget))
	if dirResult.Status != FileOperationStatusCompleted ||
		dirResult.Totals != (FileOperationTotals{Dirs: 1}) ||
		dirResult.Progress.CompletedDirs != 1 {
		t.Fatalf("native directory move = %#v", dirResult)
	}
	if walks.Load() != 0 {
		t.Fatalf("native moves invoked recursive planning %d times", walks.Load())
	}
	assertPathMissing(t, dirSource)
	assertFileContents(t, filepath.Join(dirTarget, "nested", "child.txt"), "child")

	waitForCopyAudit(t, browser, dirResult.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Kind == string(FileOperationMove) &&
			entry.Status == FileOperationStatusCompleted &&
			entry.MovedFiles == 1 && entry.CopiedFiles == 0
	})
}

func TestLocalMoveEXDEVBuildsCompleteFallbackBeforeWrites(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "nested"))
	mustWriteFile(t, filepath.Join(source, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(source, "nested", "two.txt"), []byte("two"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		return &os.LinkError{Op: "rename", Old: source, New: target, Err: syscall.EXDEV}
	}
	var planningComplete atomic.Bool
	browser.localMoveHooks.afterFallbackWalk = func(string) {
		planningComplete.Store(true)
	}
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		if !planningComplete.Load() {
			t.Error("destination write began before fallback planning completed")
			return nil, "", errors.New("incomplete fallback plan")
		}
		return (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted ||
		result.Totals.Files != 2 || result.Totals.Dirs != 2 {
		t.Fatalf("EXDEV fallback result = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, filepath.Join(target, "one.txt"), "one")
	assertFileContents(t, filepath.Join(target, "nested", "two.txt"), "two")
	assertNoCopyTemps(t, root)
}

func TestLocalMoveLateEXDEVReplansBeforeAnyCopyBackedWrite(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	targetParent := filepath.Join(root, "to")
	knownCopySource := filepath.Join(sourceParent, "known-copy")
	lateEXDEVSource := filepath.Join(sourceParent, "late-exdev")
	mustMkdir(t, sourceParent)
	mustMkdir(t, knownCopySource)
	mustMkdir(t, lateEXDEVSource)
	mustMkdir(t, targetParent)
	mustWriteFile(t, filepath.Join(knownCopySource, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(lateEXDEVSource, "two.txt"), []byte("second"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(sourcePath string, _ string) (bool, error) {
		return sourcePath == lateEXDEVSource, nil
	}
	browser.localMoveHooks.renameNoReplace = func(oldPath string, newPath string) error {
		if oldPath != lateEXDEVSource {
			t.Errorf("unexpected native rename %s", oldPath)
			return errors.New("unexpected native rename")
		}
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: syscall.EXDEV}
	}
	firstWrite := make(chan struct{})
	releaseWrites := make(chan struct{})
	unblockReleaseWrites := sync.OnceFunc(func() { close(releaseWrites) })
	defer unblockReleaseWrites()
	var firstWriteOnce sync.Once
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		return &firstDataWriteGate{
			WriteCloser: file,
			afterWrite: func() {
				firstWriteOnce.Do(func() {
					close(firstWrite)
					<-releaseWrites
				})
			},
		}, tempPath, err
	}
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: knownCopySource}, {Path: lateEXDEVSource}}},
		TargetPath: targetParent, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, firstWrite)
	atFirstWrite, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := FileOperationTotals{Files: 2, Dirs: 2, Bytes: 9}
	if atFirstWrite.Totals != wantTotals {
		t.Fatalf("late-EXDEV first-write snapshot = %#v", atFirstWrite)
	}
	unblockReleaseWrites()
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.Totals != atFirstWrite.Totals {
		t.Fatalf("late-EXDEV totals changed after first write: first=%#v terminal=%#v", atFirstWrite.Totals, terminal.Totals)
	}
	assertPathMissing(t, knownCopySource)
	assertPathMissing(t, lateEXDEVSource)
	assertFileContents(t, filepath.Join(targetParent, "known-copy", "one.txt"), "one")
	assertFileContents(t, filepath.Join(targetParent, "late-exdev", "two.txt"), "second")
}

func TestLocalMoveExclusiveRenameUnsupportedUsesSameDeviceFileManagerFallback(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error { return unix.ENOTSUP }
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return true, nil }
	var fallbackCalls atomic.Int64
	browser.localMoveHooks.fileManagerNoReplace = func(oldPath string, newPath string) error {
		fallbackCalls.Add(1)
		return atomicRenameNoReplace(oldPath, newPath)
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted || fallbackCalls.Load() != 1 {
		t.Fatalf("FileManager fallback result = %#v, calls=%d", result, fallbackCalls.Load())
	}
	assertPathMissing(t, source)
	assertFileContents(t, target, "source")
}

func TestLocalMoveExclusiveRenameFallbackCollisionPreservesDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error { return unix.EOPNOTSUPP }
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return true, nil }
	browser.localMoveHooks.fileManagerNoReplace = func(string, string) error {
		mustWriteFile(t, target, []byte("racer"))
		return os.ErrExist
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 {
		t.Fatalf("fallback collision result = %#v", result)
	}
	assertFileContents(t, source, "source")
	assertFileContents(t, target, "racer")
}

func TestLocalMoveUnsupportedExclusiveRenameUnknownDeviceUsesCopyDelete(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error { return unix.ENOTSUP }
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) {
		return false, errors.New("device unavailable")
	}
	browser.localMoveHooks.fileManagerNoReplace = func(string, string) error {
		t.Error("FileManager must not run without same-device proof")
		return errors.New("missing same-device proof")
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("copy-delete fallback result = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, target, "source")
}

func TestLocalMoveOrdinaryNativeErrorDoesNotCopy(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		return fs.ErrPermission
	}
	var walks atomic.Int64
	browser.localMoveHooks.beforeFallbackWalk = func(string) { walks.Add(1) }

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 || walks.Load() != 0 {
		t.Fatalf("ordinary failure result = %#v, walks=%d", result, walks.Load())
	}
	assertFileContents(t, source, "source")
	assertPathMissing(t, target)
}

func TestLocalMoveDirectoryMergeSkipRetainsSourceAndOverwriteRemovesIt(t *testing.T) {
	for _, test := range []struct {
		name       string
		policy     FileConflictPolicy
		wantStatus FileOperationStatus
		wantSource bool
		wantValue  string
	}{
		{name: "skip", policy: FileConflictSkip, wantStatus: FileOperationStatusCompleted, wantSource: true, wantValue: "old"},
		{name: "overwrite", policy: FileConflictOverwrite, wantStatus: FileOperationStatusCompleted, wantSource: false, wantValue: "new"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			sourceParent := filepath.Join(root, "from")
			targetParent := filepath.Join(root, "to")
			source := filepath.Join(sourceParent, "tree")
			target := filepath.Join(targetParent, "tree")
			mustMkdir(t, sourceParent)
			mustMkdir(t, targetParent)
			mustMkdir(t, source)
			mustMkdir(t, target)
			mustWriteFile(t, filepath.Join(source, "conflict.txt"), []byte("new"))
			mustWriteFile(t, filepath.Join(source, "added.txt"), []byte("added"))
			mustWriteFile(t, filepath.Join(target, "conflict.txt"), []byte("old"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			request := moveRequest(source, targetParent)
			request.TargetIsDirectory = true
			request.ConflictPolicy = test.policy

			result := startAndWaitLocalMove(t, browser, request)
			if result.Status != test.wantStatus {
				t.Fatalf("merge result = %#v", result)
			}
			// Only the skipped file stays; one summary says so.
			if test.name == "skip" && (result.Progress.SkippedFiles != 1 || len(result.Issues) != 1 ||
				result.Issues[0].Severity != OperationFailureSeverityWarning ||
				!strings.HasPrefix(result.Issues[0].Message, "1 item was left in the source")) {
				t.Fatalf("expected skip result = %#v", result)
			}
			if test.wantSource {
				assertFileContents(t, filepath.Join(source, "conflict.txt"), "new")
				assertPathMissing(t, filepath.Join(source, "added.txt"))
			} else {
				assertPathMissing(t, source)
			}
			assertFileContents(t, filepath.Join(target, "conflict.txt"), test.wantValue)
			assertFileContents(t, filepath.Join(target, "added.txt"), "added")
		})
	}
}

func TestLocalMoveCopyFailureAndSourceRemovalFailureKeepSource(t *testing.T) {
	t.Run("copy failure", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source.txt")
		target := filepath.Join(root, "target.txt")
		mustWriteFile(t, source, []byte("source"))
		mustWriteFile(t, target, []byte("old"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
		browser.localCopyHooks.openSource = func(string) (io.ReadCloser, error) {
			return nil, errors.New("injected read failure")
		}
		request := moveRequest(source, target)
		request.ConflictPolicy = FileConflictOverwrite

		result := startAndWaitLocalMove(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors {
			t.Fatalf("copy failure result = %#v", result)
		}
		assertFileContents(t, source, "source")
		assertFileContents(t, target, "old")
	})

	t.Run("source removal failure", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source.txt")
		target := filepath.Join(root, "target.txt")
		mustWriteFile(t, source, []byte("source"))
		mustWriteFile(t, target, []byte("old"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
		browser.localMoveHooks.remove = func(path string) error {
			if path == source {
				return errors.New("injected removal failure")
			}
			return os.Remove(path)
		}
		request := moveRequest(source, target)
		request.ConflictPolicy = FileConflictOverwrite

		result := startAndWaitLocalMove(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors ||
			!strings.Contains(result.Issues[len(result.Issues)-1].Message, "Both source and destination may remain") {
			t.Fatalf("source removal result = %#v", result)
		}
		assertFileContents(t, source, "source")
		assertFileContents(t, target, "source")
	})
}

func TestLocalMoveMultipleRootsCompleteIndependently(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	targetParent := filepath.Join(root, "to")
	mustMkdir(t, sourceParent)
	mustMkdir(t, targetParent)
	first := filepath.Join(sourceParent, "first.txt")
	second := filepath.Join(sourceParent, "second.txt")
	mustWriteFile(t, first, []byte("first"))
	mustWriteFile(t, second, []byte("second"))
	mustWriteFile(t, filepath.Join(targetParent, "first.txt"), []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var walks atomic.Int64
	browser.localMoveHooks.beforeFallbackWalk = func(string) { walks.Add(1) }
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: targetParent, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted ||
		result.Totals != (FileOperationTotals{Files: 2, Bytes: 11}) ||
		result.Progress.CompletedFiles != 1 || result.Progress.SkippedFiles != 1 ||
		len(result.Issues) != 0 || result.HadIssueOrError || walks.Load() != 1 {
		t.Fatalf("multi-root result = %#v", result)
	}
	assertFileContents(t, first, "first")
	assertPathMissing(t, second)
	assertFileContents(t, filepath.Join(targetParent, "first.txt"), "existing")
	assertFileContents(t, filepath.Join(targetParent, "second.txt"), "second")
}

func TestLocalMoveCrossDeviceRootsPublishStableTotalsBeforeFirstWrite(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	targetParent := filepath.Join(root, "to")
	first := filepath.Join(sourceParent, "first")
	second := filepath.Join(sourceParent, "second")
	mustMkdir(t, sourceParent)
	mustMkdir(t, first)
	mustMkdir(t, second)
	mustMkdir(t, targetParent)
	mustWriteFile(t, filepath.Join(first, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(second, "two.txt"), []byte("second"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		t.Error("confidently cross-device root reached native rename")
		return errors.New("unexpected native rename")
	}
	firstWrite := make(chan struct{})
	releaseWrites := make(chan struct{})
	unblockReleaseWrites := sync.OnceFunc(func() { close(releaseWrites) })
	defer unblockReleaseWrites()
	var firstWriteOnce sync.Once
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		return &firstDataWriteGate{
			WriteCloser: file,
			afterWrite: func() {
				firstWriteOnce.Do(func() {
					close(firstWrite)
					<-releaseWrites
				})
			},
		}, tempPath, err
	}
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: targetParent, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, firstWrite)
	atFirstWrite, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := FileOperationTotals{Files: 2, Dirs: 2, Bytes: 9}
	if atFirstWrite.Status != FileOperationStatusRunning || atFirstWrite.Totals != wantTotals {
		t.Fatalf("first-write snapshot = %#v", atFirstWrite)
	}
	unblockReleaseWrites()
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.Totals != atFirstWrite.Totals {
		t.Fatalf("totals changed after first write: first=%#v terminal=%#v", atFirstWrite.Totals, terminal.Totals)
	}
	assertPathMissing(t, first)
	assertPathMissing(t, second)
	assertFileContents(t, filepath.Join(targetParent, "first", "one.txt"), "one")
	assertFileContents(t, filepath.Join(targetParent, "second", "two.txt"), "second")
}

func TestLocalMoveMixedNativeAndCopyDeletePlansBeforeFirstWrite(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	targetParent := filepath.Join(root, "to")
	nativeSource := filepath.Join(sourceParent, "native")
	copySource := filepath.Join(sourceParent, "copy")
	mustMkdir(t, sourceParent)
	mustMkdir(t, nativeSource)
	mustMkdir(t, copySource)
	mustMkdir(t, targetParent)
	for index := range 128 {
		child := filepath.Join(nativeSource, fmt.Sprintf("child-%03d", index), "nested.txt")
		mustMkdir(t, filepath.Dir(child))
		mustWriteFile(t, child, []byte("native"))
	}
	mustWriteFile(t, filepath.Join(copySource, "copy.txt"), []byte("copy"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(sourcePath string, _ string) (bool, error) {
		return sourcePath == nativeSource, nil
	}
	var walked []string
	browser.localMoveHooks.beforeFallbackWalk = func(sourcePath string) {
		walked = append(walked, sourcePath)
	}
	firstWrite := make(chan struct{})
	releaseWrites := make(chan struct{})
	unblockReleaseWrites := sync.OnceFunc(func() { close(releaseWrites) })
	defer unblockReleaseWrites()
	var firstWriteOnce sync.Once
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		return &firstDataWriteGate{
			WriteCloser: file,
			afterWrite: func() {
				firstWriteOnce.Do(func() {
					close(firstWrite)
					<-releaseWrites
				})
			},
		}, tempPath, err
	}
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: nativeSource}, {Path: copySource}}},
		TargetPath: targetParent, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, firstWrite)
	atFirstWrite, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := FileOperationTotals{Files: 1, Dirs: 2, Bytes: 4}
	if atFirstWrite.Totals != wantTotals || len(walked) != 1 || walked[0] != copySource {
		t.Fatalf("mixed first-write state: snapshot=%#v walked=%#v", atFirstWrite, walked)
	}
	assertPathMissing(t, nativeSource)
	assertFileContents(t, filepath.Join(targetParent, "native", "child-127", "nested.txt"), "native")
	unblockReleaseWrites()
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.Totals != atFirstWrite.Totals {
		t.Fatalf("mixed totals changed after first write: first=%#v terminal=%#v", atFirstWrite.Totals, terminal.Totals)
	}
	assertPathMissing(t, copySource)
	assertFileContents(t, filepath.Join(targetParent, "copy", "copy.txt"), "copy")
}

func TestLocalMoveCancelDuringCrossDevicePlanningDoesNotMutate(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	targetParent := filepath.Join(root, "to")
	first := filepath.Join(sourceParent, "first")
	second := filepath.Join(sourceParent, "second")
	mustMkdir(t, sourceParent)
	mustMkdir(t, first)
	mustMkdir(t, second)
	mustMkdir(t, targetParent)
	mustWriteFile(t, filepath.Join(first, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(second, "two.txt"), []byte("two"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	planningEntered := make(chan struct{})
	releasePlanning := make(chan struct{})
	unblockReleasePlanning := sync.OnceFunc(func() { close(releasePlanning) })
	defer unblockReleasePlanning()
	var planningOnce sync.Once
	browser.localMoveHooks.beforeFallbackWalk = func(string) {
		planningOnce.Do(func() {
			close(planningEntered)
			<-releasePlanning
		})
	}
	browser.localCopyHooks.createTempFile = func(string) (io.WriteCloser, string, error) {
		t.Error("cancelled planning reached destination mutation")
		return nil, "", errors.New("unexpected destination mutation")
	}
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: targetParent, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, planningEntered)
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	unblockReleasePlanning()
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	assertFileContents(t, filepath.Join(first, "one.txt"), "one")
	assertFileContents(t, filepath.Join(second, "two.txt"), "two")
	assertPathMissing(t, filepath.Join(targetParent, "first"))
	assertPathMissing(t, filepath.Join(targetParent, "second"))
}

func TestLocalMoveSecondRootPlanningErrorDoesNotStartCopyBackedWork(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	second := filepath.Join(root, "second")
	target := filepath.Join(second, "destination")
	mustWriteFile(t, first, []byte("first"))
	mustMkdir(t, second)
	mustWriteFile(t, filepath.Join(second, "child.txt"), []byte("child"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localCopyHooks.createTempFile = func(string) (io.WriteCloser, string, error) {
		t.Error("planning failure reached destination mutation")
		return nil, "", errors.New("unexpected destination mutation")
	}
	request := MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	if !strings.Contains(failed.Message, "inside source directory") {
		t.Fatalf("planning failure = %#v", failed)
	}
	assertFileContents(t, first, "first")
	assertFileContents(t, filepath.Join(second, "child.txt"), "child")
	assertPathMissing(t, target)
}

func TestLocalMoveDeviceClassificationUsesSymlinkIdentity(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source-link")
	target := filepath.Join(root, "target-link")
	if err := os.Symlink("/dev/null", source); err != nil {
		t.Fatal(err)
	}
	same, err := localMoveSameDevice(source, filepath.Dir(target))
	if err != nil {
		t.Skipf("filesystem device identity is unavailable: %v", err)
	}
	if !same {
		t.Fatal("symlink filesystem identity followed the referent")
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var walks atomic.Int64
	browser.localMoveHooks.beforeFallbackWalk = func(string) { walks.Add(1) }
	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted || walks.Load() != 0 {
		t.Fatalf("symlink native move = %#v, walks=%d", result, walks.Load())
	}
	if linkTarget, err := os.Readlink(target); err != nil || linkTarget != "/dev/null" {
		t.Fatalf("moved symlink target = %q, %v", linkTarget, err)
	}
	assertPathMissing(t, source)
}

func TestLocalMoveSymlinkRecreatesEntryWithoutFollowing(t *testing.T) {
	root := t.TempDir()
	referent := filepath.Join(root, "referent.txt")
	source := filepath.Join(root, "source-link")
	target := filepath.Join(root, "target-link")
	mustWriteFile(t, referent, []byte("referent"))
	if err := os.Symlink(referent, source); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, target, []byte("replace me"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := moveRequest(source, target)
	request.ConflictPolicy = FileConflictOverwrite

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("symlink move result = %#v", result)
	}
	assertPathMissing(t, source)
	if linkTarget, err := os.Readlink(target); err != nil || linkTarget != referent {
		t.Fatalf("moved symlink target = %q, %v", linkTarget, err)
	}
	assertFileContents(t, referent, "referent")
}

func TestLocalMoveLateEXDEVAskConflictDoesNotPromptDuringExecution(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		mustWriteFile(t, target, []byte("racer"))
		return syscall.EXDEV
	}
	request := moveRequest(source, target)
	request.ConflictPolicy = FileConflictAsk

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 ||
		!strings.Contains(result.Issues[0].Message, "unresolved conflicts") {
		t.Fatalf("late conflict result = %#v", result)
	}
	assertFileContents(t, source, "source")
	assertFileContents(t, target, "racer")
}

func moveRequest(source string, target string) MoveOperationRequest {
	return MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	}
}

func startAndWaitLocalMove(t *testing.T, browser *Browser, request MoveOperationRequest) FileOperationSnapshot {
	t.Helper()
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	return waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return fileOperationStatusTerminal(snapshot.Status)
	})
}

func TestRenamePathExclusiveRenameUnsupportedUsesFileManagerNoReplace(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		RenameNoReplace: func(string, string) error {
			return unix.ENOTSUP
		},
	})
	browser.localCopyHooks.fileManagerNoReplace = atomicRenameNoReplace

	result := browser.RenamePath(source, "target.txt")
	if result.Error != "" {
		t.Fatalf("rename fallback result = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, target, "source")
}

func TestRenamePathExclusiveRenameFallbackRacePreservesDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		RenameNoReplace: func(string, string) error {
			return unix.EOPNOTSUPP
		},
	})
	browser.beforeRenameHook = func() {
		browser.beforeRenameHook = nil
		mustWriteFile(t, target, []byte("racer"))
	}
	browser.localCopyHooks.fileManagerNoReplace = func(string, string) error {
		return os.ErrExist
	}

	result := browser.RenamePath(source, "target.txt")
	if !result.AlreadyExists || result.Error == "" {
		t.Fatalf("rename fallback collision = %#v", result)
	}
	assertFileContents(t, source, "source")
	assertFileContents(t, target, "racer")
}

func TestLocalMovePauseCancelFallbackUsesSharedSession(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.bin")
	target := filepath.Join(root, "target.bin")
	mustWriteFile(t, source, make([]byte, 2*localCopyBufferSize))
	mustWriteFile(t, target, []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	request := moveRequest(source, target)
	request.ConflictPolicy = FileConflictOverwrite
	request.SpeedLimitBytes = 1024
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Progress.CompletedBytes > 0
	})
	if _, err := browser.PauseFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	paused := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusPaused)
	if paused.Kind != FileOperationMove {
		t.Fatalf("paused operation kind = %s", paused.Kind)
	}
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	result := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if result.Progress.CompletedFiles != 0 {
		t.Fatalf("canceled fallback committed source: %#v", result)
	}
	assertFileContents(t, source, string(make([]byte, 2*localCopyBufferSize)))
	assertFileContents(t, target, "old")
	assertNoCopyTemps(t, root)
}

func TestLocalMoveIntoNewFolderUsesRootOnlyNativePlans(t *testing.T) {
	root := t.TempDir()
	sourceParent := filepath.Join(root, "from")
	mustMkdir(t, sourceParent)
	fileSource := filepath.Join(sourceParent, "source.txt")
	dirSource := filepath.Join(sourceParent, "source-dir")
	linkSource := filepath.Join(sourceParent, "source-link")
	referent := filepath.Join(root, "referent.txt")
	targetFolder := filepath.Join(root, "new-folder")
	mustWriteFile(t, fileSource, []byte("source"))
	mustMkdir(t, dirSource)
	for index := range 128 {
		child := filepath.Join(dirSource, fmt.Sprintf("child-%03d", index), "nested.txt")
		mustMkdir(t, filepath.Dir(child))
		mustWriteFile(t, child, []byte("nested"))
	}
	mustWriteFile(t, referent, []byte("referent"))
	if err := os.Symlink(referent, linkSource); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var walks atomic.Int64
	browser.localMoveHooks.beforeFallbackWalk = func(string) { walks.Add(1) }
	request := MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: fileSource},
			{Path: dirSource},
			{Path: linkSource},
		}},
		TargetPath: targetFolder, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted ||
		result.Totals != (FileOperationTotals{Files: 2, Dirs: 1, Bytes: 6}) ||
		result.Progress.CompletedFiles != 2 || result.Progress.CompletedDirs != 1 {
		t.Fatalf("Into-folder result = %#v", result)
	}
	if walks.Load() != 0 {
		t.Fatalf("Into-folder native roots invoked recursive planning %d times", walks.Load())
	}
	assertPathMissing(t, fileSource)
	assertPathMissing(t, dirSource)
	assertPathMissing(t, linkSource)
	assertFileContents(t, filepath.Join(targetFolder, "source.txt"), "source")
	assertFileContents(t, filepath.Join(targetFolder, "source-dir", "child-127", "nested.txt"), "nested")
	if linkTarget, err := os.Readlink(filepath.Join(targetFolder, "source-link")); err != nil || linkTarget != referent {
		t.Fatalf("moved link target = %q, %v", linkTarget, err)
	}
	assertFileContents(t, referent, "referent")
	waitForCopyAudit(t, browser, result.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Kind == string(FileOperationMove) &&
			entry.Status == FileOperationStatusCompleted &&
			entry.CopiedFiles == 0
	})
}

func TestLocalMoveIntoNewFolderCreatesMissingAncestors(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := moveRequest(source, filepath.Join(root, "missing", "folder"))
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || !strings.Contains(result.Message, filepath.Join(root, "missing")) {
		t.Fatalf("move into missing ancestors = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, filepath.Join(root, "missing", "folder", "source.txt"), "source")
}

func TestLocalMoveIntoNewFolderEXDEVPlansBeforeWritesAndPreservesClutter(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	targetFolder := filepath.Join(root, "new-folder")
	target := filepath.Join(targetFolder, "source")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "nested"))
	mustWriteFile(t, filepath.Join(source, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(source, "nested", "two.txt"), []byte("two"))
	mustWriteFile(t, filepath.Join(source, ".DS_Store"), []byte("clutter"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		return &os.LinkError{Op: "rename", Old: source, New: target, Err: syscall.EXDEV}
	}
	var planningComplete atomic.Bool
	browser.localMoveHooks.afterFallbackWalk = func(string) {
		planningComplete.Store(true)
	}
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		if !planningComplete.Load() {
			t.Error("destination write began before fallback planning completed")
			return nil, "", errors.New("incomplete fallback plan")
		}
		return (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
	}
	request := moveRequest(source, targetFolder)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted ||
		result.Totals != (FileOperationTotals{Files: 3, Dirs: 2, Bytes: 13}) {
		t.Fatalf("Into-folder EXDEV fallback result = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, filepath.Join(target, "one.txt"), "one")
	assertFileContents(t, filepath.Join(target, "nested", "two.txt"), "two")
	assertFileContents(t, filepath.Join(target, ".DS_Store"), "clutter")
	assertNoCopyTemps(t, root)
}

func TestLocalMoveIntoNewFolderDestinationRacePreservesSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	targetFolder := filepath.Join(root, "new-folder")
	target := filepath.Join(targetFolder, "source.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.beforeNativeRename = func(string) {
		mustWriteFile(t, target, []byte("racer"))
	}
	request := moveRequest(source, targetFolder)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 {
		t.Fatalf("Into-folder destination race result = %#v", result)
	}
	assertFileContents(t, source, "source")
	assertFileContents(t, target, "racer")
}

func TestLocalMoveIntoNewFolderCancellationKeepsExplicitDirectory(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	targetFolder := filepath.Join(root, "new-folder")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	targetCreated := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	browser.localMoveHooks.afterTargetDirectoryCreate = func(string) {
		close(targetCreated)
		<-release
	}
	request := moveRequest(source, targetFolder)
	request.TargetIsDirectory = true
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, targetCreated)
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	unblock()
	result := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if result.Progress.CompletedFiles != 0 {
		t.Fatalf("canceled Into-folder move = %#v", result)
	}
	assertFileContents(t, source, "source")
	if info, err := os.Stat(targetFolder); err != nil || !info.IsDir() {
		t.Fatalf("explicit target directory = %#v, %v", info, err)
	}
	assertPathMissing(t, filepath.Join(targetFolder, "source.txt"))
}

func TestLocalMoveIntoNewFolderQueuedCancellationDoesNotCreateDirectory(t *testing.T) {
	root := t.TempDir()
	blockerSource := filepath.Join(root, "blocker.bin")
	blockerTarget := filepath.Join(root, "blocker-copy.bin")
	source := filepath.Join(root, "source.txt")
	targetFolder := filepath.Join(root, "new-folder")
	mustWriteFile(t, blockerSource, make([]byte, 2*localCopyBufferSize))
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	blocker, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: blockerSource}}},
		TargetPath: blockerTarget, ConflictPolicy: FileConflictSkip,
		SpeedLimitBytes: 1024, Workers: 1, Queue: FileOperationQueueA,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, blocker.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Progress.CompletedBytes > 0
	})
	if _, err := browser.PauseFileOperation(blocker.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, blocker.OperationID, FileOperationStatusPaused)

	request := moveRequest(source, targetFolder)
	request.TargetIsDirectory = true
	request.Queue = FileOperationQueueA
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Status == FileOperationStatusQueued && snapshot.QueuePosition > 0
	})
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	assertFileContents(t, source, "source")
	assertPathMissing(t, targetFolder)

	if _, err := browser.CancelFileOperation(blocker.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, blocker.OperationID, FileOperationStatusCanceled)
}

func TestLocalMoveDirectorySourceRemovalUsesExactPostorder(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	targetParent := filepath.Join(root, "target")
	target := filepath.Join(targetParent, "source")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "nested"))
	mustMkdir(t, targetParent)
	mustMkdir(t, target)
	mustWriteFile(t, filepath.Join(source, "nested", "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	var removed []string
	browser.localMoveHooks.remove = func(path string) error {
		removed = append(removed, path)
		return os.Remove(path)
	}
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("postorder move result = %#v", result)
	}
	if len(removed) != 3 ||
		removed[0] != filepath.Join(source, "nested", "child.txt") ||
		removed[1] != filepath.Join(source, "nested") ||
		removed[2] != source {
		t.Fatalf("source removal order = %#v", removed)
	}
}

func TestLocalMoveRejectsNativeRootReplacementBeforeRename(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("planned"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.beforeNativeRename = func(path string) {
		replaceLocalTestPath(t, path, func() error {
			return os.WriteFile(path, []byte("current"), 0o600)
		})
	}

	strictRequest := moveRequest(source, target)
	strictRequest.Behavior = FileOperationBehavior{StrictSourceChecks: true}
	result := startAndWaitLocalMove(t, browser, strictRequest)
	if result.Status != FileOperationStatusCompletedWithErrors ||
		len(result.Issues) == 0 ||
		result.Issues[len(result.Issues)-1].Message != errLocalSourceChanged.Error() {
		t.Fatalf("native source-change result = %#v", result)
	}
	assertFileContents(t, source, "current")
	assertPathMissing(t, target)
}

func TestLocalMoveRelaxedRejectsForeignNativeRoot(t *testing.T) {
	for name, swap := range map[string]func(t *testing.T, root string){
		"replaced file": func(t *testing.T, root string) {
			// Kept beside the new file, so the inode cannot be reused.
			if err := os.Rename(filepath.Join(root, "src", "file"), filepath.Join(root, "planned")); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(root, "src", "file"), []byte("foreign"))
		},
		"parent swapped for a symlink": func(t *testing.T, root string) {
			if err := os.Rename(filepath.Join(root, "src"), filepath.Join(root, "src-old")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "other"), filepath.Join(root, "src")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, folder := range []string{"src", "other"} {
				if err := os.Mkdir(filepath.Join(root, folder), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			source, target := filepath.Join(root, "src", "file"), filepath.Join(root, "target")
			mustWriteFile(t, source, []byte("planned"))
			mustWriteFile(t, filepath.Join(root, "other", "file"), []byte("foreign"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			browser.localMoveHooks.beforeNativeRename = func(string) { swap(t, root) }

			result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
			if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 ||
				result.Issues[len(result.Issues)-1].Message != errLocalSourceChanged.Error() {
				t.Fatalf("foreign native root result = %#v", result)
			}
			assertFileContents(t, source, "foreign")
			assertPathMissing(t, target)
		})
	}
}

func TestLocalMoveCopyDeleteStopsWhenCopiedLeafIsReplaced(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("planned"))
	mustWriteFile(t, target, []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localMoveHooks.beforeSourceCleanup = func(path string) {
		if path == source {
			replaceLocalTestPath(t, path, func() error {
				return os.WriteFile(path, []byte("current"), 0o600)
			})
		}
	}
	request := moveRequest(source, target)
	request.ConflictPolicy = FileConflictOverwrite

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors ||
		len(result.Issues) == 0 ||
		!strings.Contains(result.Issues[len(result.Issues)-1].Message, "Changed after it was copied") {
		t.Fatalf("copy-delete source-change result = %#v", result)
	}
	assertFileContents(t, target, "planned")
	assertFileContents(t, source, "current")
}

func TestLocalMoveCopyDeleteStopsWhenNewChildAppears(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	targetParent := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, targetParent)
	mustMkdir(t, filepath.Join(targetParent, "source"))
	mustWriteFile(t, filepath.Join(source, "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localMoveHooks.beforeSourceRemove = func(path string) {
		if path == source {
			mustWriteFile(t, filepath.Join(source, "new-child.txt"), []byte("new"))
		}
	}
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	// A folder that gained an entry simply stays; that is not a failure.
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 1 ||
		!strings.Contains(result.Issues[0].Message, "not empty") {
		t.Fatalf("new-child cleanup result = %#v", result)
	}
	assertFileContents(t, filepath.Join(targetParent, "source", "child.txt"), "child")
	assertFileContents(t, filepath.Join(source, "new-child.txt"), "new")
	assertPathMissing(t, filepath.Join(source, "child.txt"))
}

func TestLocalMoveFrozenSelectionUsesMoveKind(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		virtualResults: manager,
	})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("move-frozen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "source.txt", Path: source, Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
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
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: operationSelectionKindMove,
	})
	if frozen.Reference == nil || frozen.Error != "" {
		t.Fatalf("freeze result = %#v", frozen)
	}
	request := moveRequest(source, target)
	request.Source = OperationSourceInput{SelectionRef: frozen.Reference}
	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("frozen move result = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, target, "source")
}
