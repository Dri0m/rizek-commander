package fsbrowser

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestFileOperationRegistersBeforeExecutorAndRevisionsAreMonotonic(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	registered := make(chan bool, 1)
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		RequestedWorkers: 2, EffectiveWorkers: 2,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			registered <- browser.fileOperation(session.id) == session
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !<-registered {
		t.Fatal("executor ran before session registration")
	}
	before := started.Revision
	paused, err := browser.pauseFileOperation(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Revision <= before || paused.Status != FileOperationStatusPaused || !paused.EverPaused {
		t.Fatalf("pause did not advance revision: before=%d snapshot=%#v", before, paused)
	}
	resumed, err := browser.resumeFileOperation(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Revision <= paused.Revision || resumed.Status != FileOperationStatusRunning || !resumed.EverPaused {
		t.Fatalf("resume did not advance revision: paused=%d snapshot=%#v", paused.Revision, resumed)
	}

	close(release)
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	session := browser.fileOperation(started.OperationID)
	if session == nil {
		t.Fatal("attached terminal session was removed")
	}
	if updated := session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Status = FileOperationStatusRunning
	}); updated || session.snapshot().Status != FileOperationStatusCompleted {
		t.Fatal("terminal snapshot regressed")
	}
	beforeLateUpdate := session.snapshot()
	session.addTransferredBytes(100, time.Now())
	afterLateUpdate := session.snapshot()
	if afterLateUpdate.Revision != beforeLateUpdate.Revision ||
		afterLateUpdate.Progress.CompletedBytes != beforeLateUpdate.Progress.CompletedBytes ||
		afterLateUpdate.SpeedBPS != beforeLateUpdate.SpeedBPS {
		t.Fatalf("late worker update changed terminal snapshot: before=%#v after=%#v", beforeLateUpdate, afterLateUpdate)
	}
	if terminal.Revision <= resumed.Revision {
		t.Fatalf("terminal revision did not advance: resumed=%d terminal=%d", resumed.Revision, terminal.Revision)
	}
}

func TestFileOperationPauseBlocksCheckpointAndCancelWakesIt(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	ready := make(chan struct{})
	check := make(chan struct{})
	passed := make(chan error, 1)
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationMove, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			close(ready)
			<-check
			err := session.checkpoint(ctx)
			passed <- err
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	if _, err := browser.pauseFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(check)
	select {
	case err := <-passed:
		t.Fatalf("paused checkpoint passed: %v", err)
	default:
	}
	if _, err := browser.cancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-passed:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("checkpoint returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not wake paused operation")
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
}

func TestFileOperationQueuedPausePreventsStartUntilResume(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	firstRelease := make(chan struct{})
	first, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueA,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/first"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-firstRelease
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondStarted := make(chan struct{})
	second, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueA,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/second"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			close(secondStarted)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != FileOperationStatusQueued || second.QueuePosition != 1 {
		t.Fatalf("second operation was not queued: %#v", second)
	}
	if _, err := browser.pauseFileOperation(second.OperationID); err != nil {
		t.Fatal(err)
	}
	close(firstRelease)
	waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusCompleted)
	waitForCondition(t, func() bool {
		position, active := browser.fileQueues.Position(second.OperationID, FileOperationQueueA)
		snapshot, snapshotErr := browser.fileOperationSnapshot(second.OperationID)
		return active && position == 0 && snapshotErr == nil && snapshot.Status == FileOperationStatusPaused
	}, "paused queue head admission")
	select {
	case <-secondStarted:
		t.Fatal("paused queue head started")
	default:
	}
	if _, err := browser.resumeFileOperation(second.OperationID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("resumed queue head did not start")
	}
	waitForFileOperationStatus(t, browser, second.OperationID, FileOperationStatusCompleted)
}

func TestFileOperationCancelQueuedAdvancesLane(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	firstRelease := make(chan struct{})
	first, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueA,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/first"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-firstRelease
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueA,
		Source:   OperationSourceInput{Sources: []CopySource{{Path: "/second"}}},
		Executor: func(context.Context, *fileOperationSession) error { return errors.New("canceled queued executor ran") },
	})
	if err != nil {
		t.Fatal(err)
	}
	thirdStarted := make(chan struct{})
	third, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueA,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/third"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			close(thirdStarted)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browser.cancelFileOperation(second.OperationID); err != nil {
		t.Fatal(err)
	}
	canceled := waitForFileOperationStatus(t, browser, second.OperationID, FileOperationStatusCanceled)
	if canceled.Message != "Canceled." {
		t.Fatalf("unexpected queued cancel result: %#v", canceled)
	}
	close(firstRelease)
	waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusCompleted)
	select {
	case <-thirdStarted:
	case <-time.After(time.Second):
		t.Fatal("canceling queued operation did not advance lane")
	}
	waitForFileOperationStatus(t, browser, third.OperationID, FileOperationStatusCompleted)
}

func TestFileOperationDetachDoesNotCancelAndRemovesAfterAudit(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(ctx context.Context, _ *fileOperationSession) error {
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.closeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	if browser.fileOperation(started.OperationID) == nil {
		t.Fatal("running detached session was removed early")
	}
	close(release)
	waitForCondition(t, func() bool {
		return browser.fileOperation(started.OperationID) == nil
	}, "detached terminal session removal")
	waitForCondition(t, func() bool {
		audits := browser.ListOperationAudits()
		return len(audits) == 1 && audits[0].OperationID == started.OperationID && audits[0].Status == FileOperationStatusCompleted
	}, "detached operation audit")
}

func TestFileOperationCloseDetachesQueuedAndCancelingSessions(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		browser := newFileOperationTestBrowser(t)
		firstRelease := make(chan struct{})
		first, err := browser.startFileOperation(fileOperationStart{
			Kind: FileOperationCopy, Queue: FileOperationQueueA,
			Source: OperationSourceInput{Sources: []CopySource{{Path: "/first"}}},
			Executor: func(context.Context, *fileOperationSession) error {
				<-firstRelease
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		secondRan := make(chan struct{})
		second, err := browser.startFileOperation(fileOperationStart{
			Kind: FileOperationCopy, Queue: FileOperationQueueA,
			Source: OperationSourceInput{Sources: []CopySource{{Path: "/second"}}},
			Executor: func(context.Context, *fileOperationSession) error {
				close(secondRan)
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := browser.closeFileOperation(second.OperationID); err != nil {
			t.Fatal(err)
		}
		close(firstRelease)
		waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusCompleted)
		select {
		case <-secondRan:
		case <-time.After(time.Second):
			t.Fatal("detached queued operation did not run")
		}
		waitForCondition(t, func() bool {
			return browser.fileOperation(second.OperationID) == nil
		}, "detached queued session removal")
	})

	t.Run("canceling", func(t *testing.T) {
		browser := newFileOperationTestBrowser(t)
		entered := make(chan struct{})
		observedCancel := make(chan struct{})
		allowExit := make(chan struct{})
		started, err := browser.startFileOperation(fileOperationStart{
			Kind: FileOperationMove, Queue: FileOperationQueueImmediate,
			Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
			Executor: func(ctx context.Context, _ *fileOperationSession) error {
				close(entered)
				<-ctx.Done()
				close(observedCancel)
				<-allowExit
				return ctx.Err()
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		<-entered
		canceling, err := browser.cancelFileOperation(started.OperationID)
		if err != nil || canceling.Status != FileOperationStatusCanceling {
			t.Fatalf("cancel: snapshot=%#v err=%v", canceling, err)
		}
		<-observedCancel
		if err := browser.closeFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		if browser.fileOperation(started.OperationID) == nil {
			t.Fatal("canceling detached session was removed before runner exit")
		}
		close(allowExit)
		waitForCondition(t, func() bool {
			return browser.fileOperation(started.OperationID) == nil
		}, "detached canceling session removal")
	})
}

func TestFileOperationTerminalClosePreservesAudit(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source:   OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	waitForCondition(t, func() bool { return len(browser.ListOperationAudits()) == 1 }, "terminal audit")
	if err := browser.closeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	if browser.fileOperation(started.OperationID) != nil {
		t.Fatal("terminal close retained session")
	}
	if audits := browser.ListOperationAudits(); len(audits) != 1 || audits[0].OperationID != started.OperationID {
		t.Fatalf("terminal close removed audit: %#v", audits)
	}
}

func TestFileOperationCloseRejectsPausedAndPlanning(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationMove, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browser.pauseFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	if err := browser.closeFileOperation(started.OperationID); err == nil {
		t.Fatal("paused operation detached")
	}
	if browser.fileOperation(started.OperationID).detached {
		t.Fatal("paused close set detached")
	}
	if _, err := browser.resumeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)

	planning := &fileOperationSession{snapshotValue: FileOperationSnapshot{Status: FileOperationStatusPlanning}}
	browser.operationMutex.Lock()
	browser.fileOperations["planning"] = planning
	browser.operationMutex.Unlock()
	if err := browser.closeFileOperation("planning"); err == nil {
		t.Fatal("planning operation detached")
	}
	browser.removeFileOperation("planning", planning)
}

func TestFileOperationDeletePauseResumeRejectedWithoutStateChange(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationDelete, Queue: FileOperationQueueImmediate,
		DeleteMode: DeleteModeTrash,
		Source:     OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := browser.fileOperationSnapshot(started.OperationID)
	paused, err := browser.pauseFileOperation(started.OperationID)
	if err == nil || paused.Revision != before.Revision || paused.Status != before.Status {
		t.Fatalf("delete pause changed state: before=%#v after=%#v err=%v", before, paused, err)
	}
	resumed, err := browser.resumeFileOperation(started.OperationID)
	if err == nil || resumed.Revision != before.Revision || resumed.Status != before.Status {
		t.Fatalf("delete resume changed state: before=%#v after=%#v err=%v", before, resumed, err)
	}
	close(release)
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
}

func TestFileOperationSpeedLimitUpdateKeepsSessionLimiter(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		SpeedLimitBytes: 0,
		Source:          OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	session := browser.fileOperation(started.OperationID)
	limiter := session.limiter
	limited, err := browser.SetFileOperationSpeedLimit(started.OperationID, 64*1024)
	if err != nil {
		t.Fatal(err)
	}
	if session.limiter != limiter || limited.OperationID != started.OperationID ||
		limited.SpeedLimitBytes != 64*1024 || limited.Revision <= started.Revision {
		t.Fatalf("limited snapshot=%#v limiter replaced=%t", limited, session.limiter != limiter)
	}
	paused, err := browser.PauseFileOperation(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	unlimited, err := browser.SetFileOperationSpeedLimit(started.OperationID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if unlimited.Status != FileOperationStatusPaused ||
		unlimited.SpeedLimitBytes != 0 || unlimited.Revision <= paused.Revision {
		t.Fatalf("paused unlimited snapshot=%#v", unlimited)
	}
	if _, err := browser.ResumeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if _, err := browser.SetFileOperationSpeedLimit(started.OperationID, 1024); err == nil {
		t.Fatal("terminal speed update was accepted")
	}
	if after, _ := browser.GetFileOperationSnapshot(started.OperationID); after.Revision != terminal.Revision {
		t.Fatalf("rejected terminal update changed snapshot: before=%#v after=%#v", terminal, after)
	}
}

func TestFileOperationSpeedLimitUpdateValidation(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	if _, err := browser.SetFileOperationSpeedLimit("missing", 0); err == nil {
		t.Fatal("unknown operation update was accepted")
	}
	if _, err := browser.SetFileOperationSpeedLimit("missing", -1); err == nil {
		t.Fatal("negative speed update was accepted")
	}
	if _, err := browser.SetFileOperationSpeedLimit("missing", fileOperationSpeedLimitMax+1); err == nil {
		t.Fatal("out-of-range speed update was accepted")
	}
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationDelete, Queue: FileOperationQueueImmediate,
		DeleteMode: DeleteModeTrash,
		Source:     OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browser.SetFileOperationSpeedLimit(started.OperationID, 1024); err == nil {
		t.Fatal("Delete speed update was accepted")
	}
	close(release)
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
}

func TestFileOperationSpeedLimitUpdatesPlanningAndQueuedSessions(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	prepareRelease := make(chan struct{})
	planning, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationMove, Queue: FileOperationQueueB,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/planning"}}},
		Prepare: func(context.Context, *fileOperationSession) error {
			<-prepareRelease
			return nil
		},
		Executor: func(context.Context, *fileOperationSession) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	updatedPlanning, err := browser.SetFileOperationSpeedLimit(planning.OperationID, 32*1024)
	if err != nil || updatedPlanning.Status != FileOperationStatusPlanning ||
		updatedPlanning.SpeedLimitBytes != 32*1024 {
		t.Fatalf("planning update = %#v, %v", updatedPlanning, err)
	}
	close(prepareRelease)
	waitForFileOperationStatus(t, browser, planning.OperationID, FileOperationStatusCompleted)

	activeRelease := make(chan struct{})
	active, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueC,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/active"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			<-activeRelease
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueC,
		Source:   OperationSourceInput{Sources: []CopySource{{Path: "/queued"}}},
		Executor: func(context.Context, *fileOperationSession) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	updatedQueued, err := browser.SetFileOperationSpeedLimit(queued.OperationID, 16*1024)
	if err != nil || updatedQueued.Status != FileOperationStatusQueued ||
		updatedQueued.SpeedLimitBytes != 16*1024 {
		t.Fatalf("queued update = %#v, %v", updatedQueued, err)
	}
	if _, err := browser.CancelFileOperation(queued.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, queued.OperationID, FileOperationStatusCanceled)
	close(activeRelease)
	waitForFileOperationStatus(t, browser, active.OperationID, FileOperationStatusCompleted)
}

func TestBrowserCloseWaitsForFileOperationRunner(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	entered := make(chan struct{})
	observedCancel := make(chan struct{})
	allowExit := make(chan struct{})
	_, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(ctx context.Context, _ *fileOperationSession) error {
			close(entered)
			<-ctx.Done()
			close(observedCancel)
			<-allowExit
			return ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	closed := make(chan struct{})
	go func() {
		_ = browser.Close()
		close(closed)
	}()
	select {
	case <-observedCancel:
	case <-time.After(time.Second):
		t.Fatal("browser close did not cancel runner")
	}
	select {
	case <-closed:
		t.Fatal("browser close returned before runner exited")
	default:
	}
	close(allowExit)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("browser close did not finish after runner exit")
	}
}

func TestFileOperationSourceReleasedOnCompletionAndStartAfterShutdownRejected(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}},
		Executor: func(context.Context, *fileOperationSession) error {
			return errors.New("planning failed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	provider, ok := browser.fileOperation(started.OperationID).provider.(*sliceOperationSourceProvider)
	if !ok {
		t.Fatalf("unexpected provider %T", browser.fileOperation(started.OperationID).provider)
	}
	waitForCondition(t, func() bool {
		provider.mu.Lock()
		defer provider.mu.Unlock()
		return provider.released
	}, "source provider release")

	browser.CloseAllOperations()
	if _, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source:   OperationSourceInput{Sources: []CopySource{{Path: "/late"}}},
		Executor: func(context.Context, *fileOperationSession) error { return nil },
	}); err == nil {
		t.Fatal("start after shutdown was accepted")
	}
}

func TestFileOperationSnapshotBoundsSourcesAndIssues(t *testing.T) {
	browser := newFileOperationTestBrowser(t)
	sources := make([]CopySource, 12)
	for index := range sources {
		sources[index] = CopySource{Path: "/" + string(rune('a'+index))}
	}
	release := make(chan struct{})
	started, err := browser.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{Sources: sources},
		Executor: func(_ context.Context, session *fileOperationSession) error {
			for index := range fileOperationIssueLimit + 2 {
				session.addIssue(OperationIssue{Path: sources[index%len(sources)].Path})
			}
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, func() bool {
		snapshot, _ := browser.fileOperationSnapshot(started.OperationID)
		return snapshot.OmittedIssues == 2
	}, "bounded issues")
	snapshot, _ := browser.fileOperationSnapshot(started.OperationID)
	if snapshot.SourceSummary.SourceCount != 12 || len(snapshot.SourceSummary.Preview) != fileOperationSourcePreviewLimit || !snapshot.SourceSummary.SourcesTruncated {
		t.Fatalf("source summary was not bounded: %#v", snapshot.SourceSummary)
	}
	if len(snapshot.Issues) != fileOperationIssueLimit || snapshot.OmittedIssues != 2 || !snapshot.HadIssueOrError {
		t.Fatalf("issues were not bounded: count=%d omitted=%d", len(snapshot.Issues), snapshot.OmittedIssues)
	}
	close(release)
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
}

func TestFileOperationSliceAndFrozenProvidersHaveSameOrder(t *testing.T) {
	sources := []CopySource{{Path: "/b"}, {Path: "/a"}, {Path: "/c"}}
	sliceProvider, err := newSliceOperationSourceProvider(sources)
	if err != nil {
		t.Fatal(err)
	}
	var sliceOrder []string
	if err := sliceProvider.ForEach(context.Background(), func(source CopySource) error {
		sliceOrder = append(sliceOrder, source.Path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sliceOrder, []string{"/b", "/a", "/c"}) {
		t.Fatalf("slice order changed: %#v", sliceOrder)
	}

	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		virtualResults: manager,
	})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("provider-order")
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]FileEntry, len(sources))
	root := t.TempDir()
	for index, source := range sources {
		entries[index] = FileEntry{
			Name: filepath.Base(source.Path),
			Path: filepath.Join(root, filepath.Base(source.Path)),
			Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem),
		}
		sources[index].Path = entries[index].Path
	}
	if _, err := session.Append(entries); err != nil {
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
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: operationSelectionKindCopy,
	})
	if frozen.Error != "" || frozen.Reference == nil {
		t.Fatalf("freeze: %#v", frozen)
	}
	frozenProvider, err := browser.claimOperationSourceProvider(*frozen.Reference, operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	defer frozenProvider.Release()
	var frozenOrder []string
	if err := frozenProvider.ForEach(context.Background(), func(source CopySource) error {
		frozenOrder = append(frozenOrder, source.Path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var ordinaryOrder []string
	ordinaryProvider, err := newSliceOperationSourceProvider(sources)
	if err != nil {
		t.Fatal(err)
	}
	if err := ordinaryProvider.ForEach(context.Background(), func(source CopySource) error {
		ordinaryOrder = append(ordinaryOrder, source.Path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(frozenOrder, ordinaryOrder) {
		t.Fatalf("provider order differs: frozen=%#v ordinary=%#v", frozenOrder, ordinaryOrder)
	}
}

func newFileOperationTestBrowser(t *testing.T) *Browser {
	t.Helper()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	t.Cleanup(browser.CloseAllOperations)
	return browser
}

func waitForFileOperationStatus(t *testing.T, browser *Browser, id string, status FileOperationStatus) FileOperationSnapshot {
	t.Helper()
	var snapshot FileOperationSnapshot
	waitForCondition(t, func() bool {
		var err error
		snapshot, err = browser.fileOperationSnapshot(id)
		return err == nil && snapshot.Status == status
	}, "file operation status "+string(status))
	return snapshot
}

func waitForCondition(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}
