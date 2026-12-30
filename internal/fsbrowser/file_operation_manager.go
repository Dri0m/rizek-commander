package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const fileOperationSourcePreviewLimit = 10

type fileOperationExecutor func(context.Context, *fileOperationSession) error

type fileOperationStart struct {
	Kind              FileOperationKind
	Queue             FileOperationQueueID
	RequestedWorkers  int
	EffectiveWorkers  int
	SpeedLimitBytes   int64
	DeleteMode        DeleteMode
	ArchiveFormat     string
	Source            OperationSourceInput
	Provider          operationSourceProvider
	TargetPath        string
	TargetIsDirectory bool
	Behavior          FileOperationBehavior
	Prepare           fileOperationExecutor
	Executor          fileOperationExecutor
}

type fileOperationSession struct {
	browser  *Browser
	id       string
	kind     FileOperationKind
	queue    FileOperationQueueID
	executor fileOperationExecutor
	prepare  fileOperationExecutor
	provider operationSourceProvider

	ctx     context.Context
	cancel  context.CancelFunc
	pause   *operationPauseGate
	limiter *byteRateLimiter
	run     chan struct{}
	runOnce sync.Once

	mu                sync.Mutex
	snapshotValue     FileOperationSnapshot
	issues            boundedOperationIssues
	speed             operationSpeedTracker
	detached          bool
	executionStarted  bool
	dockCreatedMillis int64
	dockIssueRevision uint64
	dockAcknowledged  uint64
	queueAdmitted     bool
	hadErrors         bool
	behavior          FileOperationBehavior
	// transferredSources holds, for the current Move copy batch, what each
	// source leaf looked like when it was read. Removal compares against it.
	transferredSources map[string]transferredSource
	// createdTargetParents lists the missing target ancestors this operation
	// created, for the result message.
	createdTargetParents []string
	// syncDirectories are the target directories to flush at the end when
	// SyncBeforeCommit is on; nativeXattrVolumes caches the per-directory
	// answer for the "native" extended-attribute policy.
	syncDirectories   map[string]struct{}
	syncOps           operationFileOps
	deliveredSidecars map[string]struct{}
	// verifyRefusedSessions are SFTP targets that would not let an uploaded
	// file be read back; nothing more is sent to them.
	verifyRefusedSessions map[*remoteSession]struct{}
	nativeXattrVolumes    map[string]bool
	// quarantineLost is set once the target could not take the download mark.
	quarantineLost bool
	// archiveQuarantines holds the download marks of the archives a Copy reads
	// from, by archive session.
	archiveQuarantines map[string]archiveQuarantine
	// completedWithErrorsMessage replaces the generic final message.
	completedWithErrorsMessage string
	now                        func() time.Time
	copyPlan                   *fileOperationPlan
	moveCopyProgress           map[int]FileOperationProgress
	movePlan                   *localMovePlan
	sftpMovePlan               *sftpMovePlan
	deletePlan                 *localDeletePlan
	sftpDeletePlan             *sftpDeletePlan
	archiveCreatePlan          *archiveCreationPlan
	conflictReady              chan FileConflictResolution
	conflictResolved           FileConflictResolution
}

func (b *Browser) startFileOperation(request fileOperationStart) (FileOperationSnapshot, error) {
	if request.Kind != FileOperationCopy && request.Kind != FileOperationMove &&
		request.Kind != FileOperationDelete && request.Kind != FileOperationExtract &&
		request.Kind != FileOperationCreate {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported file operation kind %q", request.Kind)
	}
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if request.Executor == nil {
		return FileOperationSnapshot{}, errors.New("file operation executor is required")
	}
	provider := request.Provider
	if provider == nil {
		var err error
		provider, err = b.normalizeOperationSourceInput(request.Source, string(request.Kind))
		if err != nil {
			return FileOperationSnapshot{}, err
		}
	}
	sourceSummary := provider.Summary()
	if request.Kind == FileOperationDelete &&
		sourceSummary.Capabilities.HasLocal &&
		sourceSummary.Capabilities.HasRemote {
		_ = provider.Release()
		return FileOperationSnapshot{}, errors.New("Delete cannot mix local and SFTP sources")
	}
	if request.Kind == FileOperationDelete {
		switch {
		case sourceSummary.Capabilities.HasRemote && request.DeleteMode != DeleteModePermanent:
			_ = provider.Release()
			return FileOperationSnapshot{}, errors.New("SFTP Delete requires permanent mode")
		case sourceSummary.Capabilities.HasLocal &&
			request.DeleteMode != DeleteModeTrash &&
			request.DeleteMode != DeleteModePermanent:
			_ = provider.Release()
			return FileOperationSnapshot{}, fmt.Errorf("unsupported local Delete mode %q", request.DeleteMode)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	session := &fileOperationSession{
		browser:           b,
		kind:              request.Kind,
		queue:             request.Queue,
		executor:          request.Executor,
		prepare:           request.Prepare,
		provider:          provider,
		ctx:               ctx,
		cancel:            cancel,
		pause:             newOperationPauseGate(),
		run:               make(chan struct{}),
		now:               time.Now,
		dockCreatedMillis: time.Now().UnixMilli(),
		behavior:          request.Behavior,
	}
	if request.Kind == FileOperationCopy || request.Kind == FileOperationMove ||
		request.Kind == FileOperationExtract || request.Kind == FileOperationCreate {
		session.limiter = newByteRateLimiter(request.SpeedLimitBytes)
	}

	b.operationMutex.Lock()
	if b.operationShutdown {
		b.operationMutex.Unlock()
		cancel()
		_ = provider.Release()
		return FileOperationSnapshot{}, errors.New("browser is closing")
	}
	b.nextOperationID++
	session.id = fmt.Sprintf("%s-%d", request.Kind, b.nextOperationID)
	sourceSummary = boundedFileOperationSourceSummary(sourceSummary)
	initialStatus := FileOperationStatusQueued
	if request.Prepare != nil {
		initialStatus = FileOperationStatusPlanning
	}
	session.snapshotValue = FileOperationSnapshot{
		OperationID:       session.id,
		Revision:          1,
		Kind:              request.Kind,
		Status:            initialStatus,
		Phase:             FileOperationPhasePlanning,
		Queue:             request.Queue,
		RequestedWorkers:  request.RequestedWorkers,
		EffectiveWorkers:  request.EffectiveWorkers,
		SpeedLimitBytes:   request.SpeedLimitBytes,
		DeleteMode:        request.DeleteMode,
		ArchiveFormat:     request.ArchiveFormat,
		VerifyAfterWrite:  request.Behavior.VerifyAfterWrite,
		SourceSummary:     sourceSummary,
		TargetPath:        TrimPathStart(request.TargetPath),
		TargetIsDirectory: request.TargetIsDirectory,
		Workers:           []FileOperationWorkerSnapshot{},
		Issues:            []OperationIssue{},
	}
	b.fileOperations[session.id] = session
	b.operationWG.Add(1)
	b.operationMutex.Unlock()

	b.signalDockUpdate()
	go session.runExecutor()
	if request.Prepare != nil {
		return session.snapshot(), nil
	}
	position, err := b.fileQueues.Admit(session.id, request.Queue, b.admitFileOperation)
	if err != nil {
		session.shutdownCancel()
		return session.snapshot(), err
	}
	session.mu.Lock()
	session.queueAdmitted = true
	session.mu.Unlock()
	if position > 0 {
		session.update(func(snapshot *FileOperationSnapshot) {
			if !session.executionStarted && snapshot.Status == FileOperationStatusQueued {
				snapshot.QueuePosition = position
			}
		})
	}
	return session.snapshot(), nil
}

func (session *fileOperationSession) runExecutor() {
	defer session.browser.operationWG.Done()
	defer session.provider.Release()

	if session.prepare != nil {
		if err := session.prepare(session.ctx, session); err != nil {
			session.finish(err)
			return
		}
		if err := session.ctx.Err(); err != nil {
			session.finish(err)
			return
		}
		session.mu.Lock()
		session.queueAdmitted = true
		session.mu.Unlock()
		position, err := session.browser.fileQueues.Admit(session.id, session.queue, session.browser.admitFileOperation)
		if err != nil {
			session.mu.Lock()
			session.queueAdmitted = false
			session.mu.Unlock()
			session.finish(err)
			return
		}
		session.mu.Lock()
		if position > 0 && session.snapshotValue.Status == FileOperationStatusPlanning {
			session.snapshotValue.Status = FileOperationStatusQueued
			session.snapshotValue.QueuePosition = position
			session.snapshotValue.Revision++
		}
		session.mu.Unlock()
	}

	select {
	case <-session.run:
	case <-session.ctx.Done():
		session.finish(session.ctx.Err())
		return
	}

	err := session.executor(session.ctx, session)
	session.finish(err)
}

func (b *Browser) admitFileOperation(id string) {
	session := b.fileOperation(id)
	if session == nil {
		return
	}
	session.mu.Lock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) || session.snapshotValue.Status == FileOperationStatusCanceling {
		session.mu.Unlock()
		return
	}
	if session.snapshotValue.Status == FileOperationStatusPaused {
		session.snapshotValue.QueuePosition = 0
		session.snapshotValue.Revision++
		session.mu.Unlock()
		return
	}
	session.executionStarted = true
	session.queueAdmitted = true
	session.snapshotValue.Status = FileOperationStatusRunning
	session.snapshotValue.QueuePosition = 0
	session.snapshotValue.StartedUnixMillis = session.now().UnixMilli()
	session.snapshotValue.Revision++
	session.mu.Unlock()
	session.runOnce.Do(func() { close(session.run) })
}

func (session *fileOperationSession) finish(executorErr error) {
	session.syncTouchedDirectories()
	now := session.now()
	session.mu.Lock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) {
		session.mu.Unlock()
		return
	}
	status := FileOperationStatusCompleted
	message := ""
	if session.ctx.Err() != nil {
		status = FileOperationStatusCanceled
		message = "Canceled."
	} else if executorErr != nil {
		status = FileOperationStatusFailed
		message = executorErr.Error()
		session.snapshotValue.HadIssueOrError = true
		session.dockIssueRevision++
	} else if session.hadErrors {
		status = FileOperationStatusCompletedWithErrors
		message = "Completed with errors."
		if session.completedWithErrorsMessage != "" {
			message = session.completedWithErrorsMessage
		}
	}
	if created := session.createdTargetParentsMessage(); created != "" {
		message = strings.TrimSpace(message + " " + created)
	}
	session.snapshotValue.Status = status
	session.snapshotValue.Phase = FileOperationPhaseFinished
	session.snapshotValue.Message = message
	session.snapshotValue.FinishedUnixMillis = now.UnixMilli()
	session.snapshotValue.QueuePosition = 0
	session.snapshotValue.Issues, session.snapshotValue.OmittedIssues = session.issues.Snapshot()
	session.snapshotValue.Revision++
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	detached := session.detached
	queueAdmitted := session.queueAdmitted
	session.mu.Unlock()

	session.browser.appendFileOperationAudit(snapshot)
	session.browser.retainDockResult(session)
	if queueAdmitted {
		session.browser.fileQueues.Complete(session.id, session.queue, session.browser.admitFileOperation)
	}
	if detached {
		session.browser.removeFileOperation(session.id, session)
	}
}

func (session *fileOperationSession) snapshot() FileOperationSnapshot {
	session.mu.Lock()
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	now := session.now()
	executionStarted := session.executionStarted
	session.mu.Unlock()
	if !executionStarted && (snapshot.Status == FileOperationStatusQueued || snapshot.Status == FileOperationStatusPaused) {
		if position, queued := session.browser.fileQueues.Position(session.id, session.queue); queued {
			snapshot.QueuePosition = position
		}
	}
	snapshot.SpeedBPS = session.speed.BytesPerSecond(now)
	return snapshot
}

func (session *fileOperationSession) update(update func(*FileOperationSnapshot)) bool {
	if update == nil {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) {
		return false
	}
	update(&session.snapshotValue)
	session.snapshotValue.Revision++
	return true
}

func (session *fileOperationSession) checkpoint(ctx context.Context) error {
	return session.pause.Wait(ctx)
}

func (session *fileOperationSession) addTransferredBytes(bytes int64, now time.Time) {
	if bytes <= 0 {
		return
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) {
		return
	}
	session.speed.Add(bytes, now)
	session.snapshotValue.Progress.CompletedBytes += bytes
	session.snapshotValue.Revision++
}

func (session *fileOperationSession) addIssue(issue OperationIssue) {
	session.recordIssue(issue, true)
}

func (session *fileOperationSession) addResultIssue(issue OperationIssue) {
	session.recordIssue(issue, false)
}

func (session *fileOperationSession) recordIssue(issue OperationIssue, needsAttention bool) {
	session.mu.Lock()
	if !fileOperationStatusTerminal(session.snapshotValue.Status) {
		if needsAttention {
			session.snapshotValue.HadIssueOrError = true
			session.dockIssueRevision++
		}
		session.issues.Add(issue)
		session.snapshotValue.Issues, session.snapshotValue.OmittedIssues = session.issues.Snapshot()
		session.snapshotValue.Revision++
	}
	session.mu.Unlock()
}

func (session *fileOperationSession) addError(issue OperationIssue) {
	session.mu.Lock()
	if !fileOperationStatusTerminal(session.snapshotValue.Status) {
		session.hadErrors = true
		session.dockIssueRevision++
		session.snapshotValue.HadIssueOrError = true
		session.issues.Add(issue)
		session.snapshotValue.Issues, session.snapshotValue.OmittedIssues = session.issues.Snapshot()
		session.snapshotValue.Revision++
	}
	session.mu.Unlock()
}

func (b *Browser) fileOperation(id string) *fileOperationSession {
	b.operationMutex.Lock()
	session := b.fileOperations[strings.TrimSpace(id)]
	b.operationMutex.Unlock()
	return session
}

func (b *Browser) fileOperationSnapshot(id string) (FileOperationSnapshot, error) {
	session := b.fileOperation(id)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}
	return session.snapshot(), nil
}

func (b *Browser) setFileOperationSpeedLimit(id string, bytesPerSecond int64) (FileOperationSnapshot, error) {
	if bytesPerSecond < 0 || bytesPerSecond > fileOperationSpeedLimitMax {
		return FileOperationSnapshot{}, errors.New("file operation speed limit is out of range")
	}
	session := b.fileOperation(id)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.kind != FileOperationCopy && session.kind != FileOperationMove && session.kind != FileOperationExtract {
		return cloneFileOperationSnapshot(session.snapshotValue), errors.New("speed limits apply only to Copy, Move, and archive extraction")
	}
	switch session.snapshotValue.Status {
	case FileOperationStatusPlanning, FileOperationStatusQueued, FileOperationStatusRunning, FileOperationStatusPaused:
	default:
		return cloneFileOperationSnapshot(session.snapshotValue), fmt.Errorf(
			"file operation speed limit cannot change while %s",
			session.snapshotValue.Status,
		)
	}
	session.limiter.Set(bytesPerSecond)
	session.snapshotValue.SpeedLimitBytes = bytesPerSecond
	session.snapshotValue.Revision++
	return cloneFileOperationSnapshot(session.snapshotValue), nil
}

func (b *Browser) pauseFileOperation(id string) (FileOperationSnapshot, error) {
	session := b.fileOperation(id)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}
	if session.kind == FileOperationDelete {
		return session.snapshot(), errors.New("delete operations cannot be paused")
	}

	session.mu.Lock()
	status := session.snapshotValue.Status
	if status != FileOperationStatusQueued && status != FileOperationStatusRunning && status != FileOperationStatusPaused {
		snapshot := cloneFileOperationSnapshot(session.snapshotValue)
		session.mu.Unlock()
		return snapshot, fmt.Errorf("file operation cannot be paused while %s", status)
	}
	if status != FileOperationStatusPaused {
		session.pause.Pause()
		session.snapshotValue.Status = FileOperationStatusPaused
		session.snapshotValue.EverPaused = true
		session.snapshotValue.Revision++
	}
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	session.mu.Unlock()
	return snapshot, nil
}

func (b *Browser) resumeFileOperation(id string) (FileOperationSnapshot, error) {
	session := b.fileOperation(id)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}
	if session.kind == FileOperationDelete {
		return session.snapshot(), errors.New("delete operations cannot be resumed")
	}

	start := false
	session.mu.Lock()
	if session.snapshotValue.Status != FileOperationStatusPaused {
		snapshot := cloneFileOperationSnapshot(session.snapshotValue)
		session.mu.Unlock()
		return snapshot, nil
	}
	session.pause.Resume()
	if session.executionStarted {
		session.snapshotValue.Status = FileOperationStatusRunning
	} else if position, queued := b.fileQueues.Position(session.id, session.queue); queued && position == 0 {
		session.executionStarted = true
		session.snapshotValue.Status = FileOperationStatusRunning
		session.snapshotValue.StartedUnixMillis = session.now().UnixMilli()
		start = true
	} else {
		session.snapshotValue.Status = FileOperationStatusQueued
	}
	session.snapshotValue.Revision++
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	session.mu.Unlock()
	if start {
		session.runOnce.Do(func() { close(session.run) })
	}
	return snapshot, nil
}

func (b *Browser) cancelFileOperation(id string) (FileOperationSnapshot, error) {
	session := b.fileOperation(id)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}

	session.mu.Lock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) {
		snapshot := cloneFileOperationSnapshot(session.snapshotValue)
		session.mu.Unlock()
		return snapshot, nil
	}
	notStarted := !session.executionStarted
	queueAdmitted := session.queueAdmitted
	session.snapshotValue.Status = FileOperationStatusCanceling
	session.snapshotValue.Message = "Canceling..."
	session.snapshotValue.Revision++
	session.cancel()
	session.pause.Wake()
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	session.mu.Unlock()

	if notStarted && queueAdmitted {
		b.fileQueues.Remove(session.id, session.queue, b.admitFileOperation)
	}
	return snapshot, nil
}

func (b *Browser) closeFileOperation(id string) error {
	session := b.fileOperation(id)
	if session == nil {
		return errors.New("file operation not found")
	}

	remove := false
	session.mu.Lock()
	switch session.snapshotValue.Status {
	case FileOperationStatusQueued, FileOperationStatusRunning, FileOperationStatusCanceling:
		session.detached = true
	case FileOperationStatusCompleted, FileOperationStatusCompletedWithErrors, FileOperationStatusCanceled, FileOperationStatusFailed:
		remove = true
	default:
		session.mu.Unlock()
		return fmt.Errorf("file operation cannot close while %s", session.snapshotValue.Status)
	}
	session.mu.Unlock()
	if remove {
		info := session.dockInfo()
		b.AcknowledgeFileOperationDockResult(session.id, info.IssueRevision)
		b.removeFileOperation(session.id, session)
	}
	return nil
}

func (session *fileOperationSession) shutdownCancel() {
	session.mu.Lock()
	if !fileOperationStatusTerminal(session.snapshotValue.Status) {
		session.snapshotValue.Status = FileOperationStatusCanceling
		session.snapshotValue.Message = "Canceling..."
		session.snapshotValue.Revision++
		session.cancel()
		session.pause.Wake()
	}
	session.mu.Unlock()
}

func (b *Browser) removeFileOperation(id string, expected *fileOperationSession) {
	b.operationMutex.Lock()
	if b.fileOperations[id] == expected {
		delete(b.fileOperations, id)
	}
	b.operationMutex.Unlock()
}

func (b *Browser) appendFileOperationAudit(snapshot FileOperationSnapshot) {
	if b.operationAudit == nil {
		return
	}
	b.operationAudit.add(newFileOperationAuditEntry(fileOperationAuditRecord{
		operationID:       snapshot.OperationID,
		kind:              string(snapshot.Kind),
		status:            snapshot.Status,
		startedAt:         time.UnixMilli(snapshot.StartedUnixMillis),
		finishedAt:        time.UnixMilli(snapshot.FinishedUnixMillis),
		sources:           snapshot.SourceSummary.Preview,
		sourceCount:       int(snapshot.SourceSummary.SourceCount),
		sourcesTruncated:  snapshot.SourceSummary.SourcesTruncated,
		targetPath:        snapshot.TargetPath,
		targetIsDirectory: snapshot.TargetIsDirectory,
		plannedFiles:      snapshot.Totals.Files,
		copiedFiles: func() int64 {
			if snapshot.Kind == FileOperationCopy || snapshot.Kind == FileOperationExtract || snapshot.Kind == FileOperationCreate {
				return snapshot.Progress.CompletedFiles
			}
			return 0
		}(),
		movedFiles: func() int64 {
			if snapshot.Kind == FileOperationMove {
				return snapshot.Progress.CompletedFiles + snapshot.Progress.CompletedDirs
			}
			return 0
		}(),
		failedFiles: func() int64 {
			if snapshot.Kind == FileOperationMove {
				return snapshot.Progress.FailedFiles + snapshot.Progress.FailedDirs
			}
			return snapshot.Progress.FailedFiles
		}(),
		canceled:      snapshot.Status == FileOperationStatusCanceled,
		issues:        snapshot.Issues,
		totals:        snapshot.Totals,
		progress:      snapshot.Progress,
		message:       snapshot.Message,
		omittedIssues: snapshot.OmittedIssues,
		deleteMode:    snapshot.DeleteMode,
		archiveFormat: snapshot.ArchiveFormat,
	}))
}

func boundedFileOperationSourceSummary(summary OperationSourceSummary) OperationSourceSummary {
	summary = cloneOperationSourceSummary(summary)
	if len(summary.Preview) > fileOperationSourcePreviewLimit {
		summary.Preview = summary.Preview[:fileOperationSourcePreviewLimit]
		summary.SourcesTruncated = true
	}
	return summary
}
