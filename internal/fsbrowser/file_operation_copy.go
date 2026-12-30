package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"
	"path/filepath"
)

const localCopyBufferSize = 256 * 1024

type localCopyHooks struct {
	beforeTargetParents      func()
	beforeDirectoryCreate    func(string)
	nativeExtendedAttributes func(string) bool
	openSource               func(string) (io.ReadCloser, error)
	beforeSourceOpen         func(string)
	beforeSourcePostValidate func(string)
	beforeSymlinkRead        func(string)
	createTempFile           func(string) (io.WriteCloser, string, error)
	createTempSymlink        func(string, string) (string, error)
	remove                   func(string) error
	renameNoReplace          func(string, string) error
	fileManagerNoReplace     func(string, string) error
	commitReplace            func(string, string) error
	applyBasicMetadata       func(string, os.FileInfo, metadataFileOps) error
	preserveExtendedMetadata func(string, string, os.FileInfo) error
	finalChtimes             func(string, time.Time, time.Time) error
	// beforeVerifyReadBack runs with the closed staged path before it is
	// reopened for verification.
	beforeVerifyReadBack func(string)
}

type localCopyRuntime struct {
	ops                operationFileOps
	hooks              localCopyHooks
	beforeNativeRename func(string)
	// quarantine is the download mark for everything this archive extracts.
	quarantine []byte
}

func (b *Browser) StartCopyOperation(request CopyOperationRequest) (FileOperationSnapshot, error) {
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if !validFileOperationWorkers(request.Workers) {
		return FileOperationSnapshot{}, fmt.Errorf("copy workers must be 1, 2, 4, or 8")
	}
	if request.SpeedLimitBytes < 0 || request.SpeedLimitBytes > fileOperationSpeedLimitMax {
		return FileOperationSnapshot{}, errors.New("copy speed limit is out of range")
	}
	if !validFileConflictPolicy(request.ConflictPolicy) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported copy conflict policy %q", request.ConflictPolicy)
	}
	behavior, behaviorErr := normalizeFileOperationBehavior(FileOperationCopy, request.Behavior)
	if behaviorErr != nil {
		return FileOperationSnapshot{}, behaviorErr
	}
	request.Behavior = behavior
	targetPath := TrimPathStart(request.TargetPath)
	if sessionID, remotePath, err := decodeRemotePath(targetPath); err == nil {
		request.TargetPath = encodeRemotePath(sessionID, remotePath)
	} else {
		cleanTarget, cleanErr := cleanAbsolutePath(targetPath)
		if cleanErr != nil {
			return FileOperationSnapshot{}, fmt.Errorf("copy target must be a local or SFTP path: %w", cleanErr)
		}
		request.TargetPath = cleanTarget
	}
	return b.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: request.Queue, Behavior: request.Behavior,
		RequestedWorkers: request.Workers, EffectiveWorkers: request.Workers,
		SpeedLimitBytes: request.SpeedLimitBytes, Source: request.Source,
		TargetPath: request.TargetPath, TargetIsDirectory: request.TargetIsDirectory,
		Prepare: func(ctx context.Context, session *fileOperationSession) error {
			return b.prepareCopy(ctx, session, request)
		},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			return b.executeCopy(ctx, session, request)
		},
	})
}

func (b *Browser) GetFileOperationSnapshot(operationID string) (FileOperationSnapshot, error) {
	return b.fileOperationSnapshot(operationID)
}

func (b *Browser) SetFileOperationSpeedLimit(operationID string, bytesPerSecond int64) (FileOperationSnapshot, error) {
	return b.setFileOperationSpeedLimit(operationID, bytesPerSecond)
}

func (b *Browser) ResolveFileOperationConflicts(operationID string, resolution FileConflictResolution) (FileOperationSnapshot, error) {
	session := b.fileOperation(operationID)
	if session == nil {
		return FileOperationSnapshot{}, errors.New("file operation not found")
	}
	session.mu.Lock()
	if session.snapshotValue.Status != FileOperationStatusWaitingConflict || session.conflictReady == nil {
		snapshot := cloneFileOperationSnapshot(session.snapshotValue)
		session.mu.Unlock()
		return snapshot, fmt.Errorf("file operation is not waiting for conflicts")
	}
	switch resolution {
	case ResolveFileConflictOverwrite, ResolveFileConflictSkip, ResolveFileConflictCancel,
		ResolveFileConflictOverwriteOlder, ResolveFileConflictKeepBoth, ResolveFileConflictOverwriteNonAtomic:
	default:
		snapshot := cloneFileOperationSnapshot(session.snapshotValue)
		session.mu.Unlock()
		return snapshot, fmt.Errorf("unsupported conflict resolution %q", resolution)
	}
	ready := session.conflictReady
	session.conflictReady = nil
	if resolution == ResolveFileConflictCancel {
		session.snapshotValue.Status = FileOperationStatusCanceling
		session.snapshotValue.Message = "Canceling..."
		session.cancel()
	} else {
		session.snapshotValue.Status = FileOperationStatusPlanning
		session.snapshotValue.Message = ""
		session.snapshotValue.Conflicts = nil
	}
	session.snapshotValue.Revision++
	snapshot := cloneFileOperationSnapshot(session.snapshotValue)
	session.mu.Unlock()
	ready <- resolution
	close(ready)
	return snapshot, nil
}

func (b *Browser) PauseFileOperation(operationID string) (FileOperationSnapshot, error) {
	return b.pauseFileOperation(operationID)
}

func (b *Browser) ResumeFileOperation(operationID string) (FileOperationSnapshot, error) {
	return b.resumeFileOperation(operationID)
}

func (b *Browser) CancelFileOperation(operationID string) (FileOperationSnapshot, error) {
	return b.cancelFileOperation(operationID)
}

func (b *Browser) CloseFileOperation(operationID string) error {
	return b.closeFileOperation(operationID)
}

func (b *Browser) prepareCopy(ctx context.Context, session *fileOperationSession, request CopyOperationRequest) error {
	usesSFTP := session.provider.Summary().Capabilities.HasRemote || IsRemotePath(request.TargetPath)
	usesArchive := session.provider.Summary().Capabilities.HasArchive
	var plan *fileOperationPlan
	var err error
	if usesSFTP || usesArchive {
		plan, err = b.buildSFTPCopyPlan(ctx, request, session.provider)
	} else {
		plan, err = b.buildLocalCopyPlan(ctx, request, session.provider)
	}
	if err != nil {
		return err
	}
	session.mu.Lock()
	session.copyPlan = plan
	if plan.UsesSFTP && session.snapshotValue.EffectiveWorkers > fileOperationSFTPWorkerLimit {
		session.snapshotValue.EffectiveWorkers = fileOperationSFTPWorkerLimit
	}
	session.snapshotValue.Totals = plan.Totals
	session.snapshotValue.Conflicts = cloneFileOperationSnapshot(FileOperationSnapshot{Conflicts: plan.ConflictSummary}).Conflicts
	if request.ConflictPolicy == FileConflictAsk && plan.ConflictSummary != nil {
		session.snapshotValue.Status = FileOperationStatusWaitingConflict
		session.snapshotValue.Message = "Resolve name conflicts."
		session.snapshotValue.HadUserPrompt = true
		session.conflictReady = make(chan FileConflictResolution, 1)
		ready := session.conflictReady
		session.snapshotValue.Revision++
		session.mu.Unlock()
		select {
		case resolution := <-ready:
			if resolution == ResolveFileConflictCancel {
				return context.Canceled
			}
			applyConflictPolicies(FileConflictPolicy(resolution), b.conflictTargetExists(ctx), plan)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	session.snapshotValue.Conflicts = nil
	session.snapshotValue.Revision++
	session.mu.Unlock()
	return nil
}

func (b *Browser) executeCopy(ctx context.Context, session *fileOperationSession, request CopyOperationRequest) error {
	session.mu.Lock()
	plan := session.copyPlan
	session.mu.Unlock()
	if plan == nil {
		return errors.New("copy plan is unavailable")
	}
	if plan.UsesSFTP || plan.UsesArchive {
		return b.executeSFTPCopyPlan(ctx, session, request, plan)
	}
	return b.executeLocalCopyPlan(ctx, session, request, plan)
}

func (b *Browser) executeLocalCopyPlan(ctx context.Context, session *fileOperationSession, request CopyOperationRequest, plan *fileOperationPlan) error {
	runtime := localCopyRuntime{
		ops: operationFileOps{
			policy: b.fileOpsPolicy, renameNoReplace: b.localCopyHooks.renameNoReplace,
			fileManagerNoReplace: b.localCopyHooks.fileManagerNoReplace,
		},
		hooks: b.localCopyHooks, beforeNativeRename: b.localMoveHooks.beforeNativeRename,
	}
	ops := runtime.ops
	if err := b.createTargetParents(ctx, session, plan.TargetParents, ops); err != nil {
		return err
	}
	if plan.CreateTargetDirectory {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if err := ops.mkdir(plan.TargetDirectory, directoryPopulationMode(0)); err != nil {
			return fmt.Errorf("create copy target directory: %w", err)
		}
	}

	createdDirectories := make(map[string]plannedLocalEntry)
	blockedDirectories := make(map[string]struct{})
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseCreatingDirectories
	})
	for _, entry := range plan.Directories {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if pathBlockedBy(entry.TargetPath, blockedDirectories) {
			session.recordCopySkip(entry, "Parent destination directory is unavailable.")
			continue
		}
		if entry.Action == plannedSkipIncompatible {
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopySkip(entry, "A file or symlink already exists where a directory is required.")
			continue
		}
		info, err := ops.lstat(entry.TargetPath)
		switch {
		case err == nil && info.IsDir() && entry.KeepBoth:
			// The new name was free at planning; merging into what took it
			// since would mix two folders.
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, errors.New("The new name was taken after planning."))
		case err == nil && info.IsDir():
			session.noteTransferredSource(entry, entry.Info, "")
			session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedDirs++ })
		case err == nil:
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, errors.New("Destination changed to an incompatible entry."))
		case errors.Is(err, fs.ErrNotExist):
			if runtime.hooks.beforeDirectoryCreate != nil {
				runtime.hooks.beforeDirectoryCreate(entry.TargetPath)
			}
			if err := ops.mkdir(entry.TargetPath, directoryPopulationMode(entry.Info.Mode())); err != nil {
				if !entry.KeepBoth && directoryExistsAfterMkdirFailure(ops.lstat(entry.TargetPath)) {
					session.noteTransferredSource(entry, entry.Info, "")
					session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedDirs++ })
					continue
				}
				blockedDirectories[entry.TargetPath] = struct{}{}
				session.recordCopyFailure(entry, fmt.Errorf("create directory: %w", err))
				continue
			}
			createdDirectories[entry.TargetPath] = entry
			session.noteTransferredSource(entry, entry.Info, "")
			session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedDirs++ })
		default:
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, fmt.Errorf("inspect destination directory: %w", err))
		}
	}

	effectiveWorkers := session.snapshot().EffectiveWorkers
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseTransferring
		snapshot.Workers = make([]FileOperationWorkerSnapshot, effectiveWorkers)
		for index := range snapshot.Workers {
			snapshot.Workers[index].Index = index + 1
		}
	})
	jobs := make(chan plannedLocalEntry)
	var workers sync.WaitGroup
	for workerIndex := 0; workerIndex < effectiveWorkers; workerIndex++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			for entry := range jobs {
				if ctx.Err() != nil {
					return
				}
				if pathBelowBlocked(entry.TargetPath, blockedDirectories) {
					session.recordCopySkip(entry, "Parent destination directory is unavailable.")
					continue
				}
				session.executeLocalCopyLeaf(ctx, runtime, entry, index)
			}
		}(workerIndex)
	}
sendLoop:
	for _, entry := range plan.Transfers {
		if err := session.checkpoint(ctx); err != nil {
			break
		}
		select {
		case jobs <- entry:
		case <-ctx.Done():
			break sendLoop
		}
	}
	close(jobs)
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}

	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseFinalizingMetadata
	})
	metadataOps := metadataFileOps{chmod: ops.chmod, chtimes: ops.chtimes}
	for _, entry := range plan.DirectoryMetadata {
		// Two sources can merge into one new folder; it takes after the first.
		if created, ok := createdDirectories[entry.TargetPath]; !ok || created.SourcePath != entry.SourcePath {
			continue
		}
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if err := runtime.applyBasicMetadata(entry.TargetPath, entry.Info, metadataOps); err != nil {
			session.addCopyWarning(entry, err)
		}
	}
	return nil
}

func (session *fileOperationSession) executeLocalCopyLeaf(ctx context.Context, runtime localCopyRuntime, entry plannedLocalEntry, workerIndex int) {
	ops := runtime.ops
	if entry.Action == plannedSourceUnreadable {
		session.recordCopyUnreadable(entry)
		return
	}
	if !entry.Native && entry.Kind != FileKindRegular && entry.Kind != FileKindSymlink {
		session.recordCopySkip(entry, "Unsupported special file kind.")
		return
	}
	if entry.Action == plannedSkipExisting {
		session.recordExpectedCopySkip(entry)
		return
	}
	if entry.Action == plannedSkipIncompatible {
		session.recordCopySkip(entry, entry.incompatibleMessage())
		return
	}
	if entry.Action == plannedSkipSameFile {
		session.recordCopySkip(entry, "Source and destination are the same item.")
		return
	}
	if entry.Action == plannedSkipSameName {
		session.recordCopySkip(entry, entry.Problem)
		return
	}
	if entry.Native {
		if !session.executeNativeMoveLeaf(ctx, runtime, entry) {
			return
		}
		// The rename crossed a filesystem boundary after all; copy instead.
		entry.Native = false
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Workers[workerIndex] = FileOperationWorkerSnapshot{
			Index: workerIndex + 1, SourcePath: entry.SourcePath, TargetPath: entry.TargetPath,
			BytesTotal: entry.Info.Size(),
		}
	})
	defer session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Workers[workerIndex] = FileOperationWorkerSnapshot{Index: workerIndex + 1}
	})

	var tempPath string
	committed := false
	defer func() {
		if tempPath == "" || committed {
			return
		}
		if err := runtime.remove(tempPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			session.addIssue(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: "Temporary copy cleanup failed.", Stage: OperationFailureStageCleanup,
				Severity: OperationFailureSeverityWarning,
			})
		}
	}()

	if err := session.checkpoint(ctx); err != nil {
		return
	}
	strict := session.behavior.StrictSourceChecks
	// What was actually read; a Move removes the source only if it still
	// matches this.
	var transferredInfo os.FileInfo
	transferredLink := ""
	changedDuringCopy := false
	if entry.Kind == FileKindSymlink {
		before, err := ops.lstat(entry.SourcePath)
		if err == nil && strict {
			err = validateLocalPlannedInfo(entry.Info, before)
		} else if err == nil {
			err = validateLocalSourceIdentity(entry.Info, before)
		}
		if err != nil {
			session.recordCopyFailure(entry, errLocalSourceChanged)
			return
		}
		if runtime.hooks.beforeSymlinkRead != nil {
			runtime.hooks.beforeSymlinkRead(entry.SourcePath)
		}
		linkTarget, err := ops.policy.Readlink(entry.SourcePath)
		if err != nil {
			session.recordCopyFailure(entry, errLocalSourceChanged)
			return
		}
		if strict {
			after, err := ops.lstat(entry.SourcePath)
			if err != nil || validateLocalPlannedInfo(entry.Info, after) != nil ||
				!os.SameFile(before, after) || linkTarget != entry.LinkTarget {
				session.recordCopyFailure(entry, errLocalSourceChanged)
				return
			}
		}
		transferredInfo, transferredLink = before, linkTarget
		tempPath, err = runtime.createTempSymlink(entry.TargetPath, linkTarget)
		if err != nil {
			session.recordCopyFailure(entry, fmt.Errorf("create staged symlink: %w", err))
			return
		}
		if err := session.verifyStagedSymlink(ops, tempPath, linkTarget); err != nil {
			session.recordVerifyFailure(entry, err)
			return
		}
	} else {
		// Relaxed mode keeps the entry seen at the path, to prove below that
		// the opened handle is that entry and not the target of a symlink
		// swapped in afterwards.
		var pathInfo os.FileInfo
		if strict {
			if err := revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info); err != nil {
				session.recordCopyFailure(entry, err)
				return
			}
		} else {
			var err error
			pathInfo, err = ops.lstat(entry.SourcePath)
			if err != nil || validateLocalSourceIdentity(entry.Info, pathInfo) != nil {
				session.recordCopyFailure(entry, errLocalSourceChanged)
				return
			}
		}
		if runtime.hooks.beforeSourceOpen != nil {
			runtime.hooks.beforeSourceOpen(entry.SourcePath)
		}
		source, err := runtime.openSource(entry.SourcePath)
		if err != nil {
			session.recordCopyFailure(entry, fmt.Errorf("open source: %w", err))
			return
		}
		sourceStat, ok := source.(interface {
			Stat() (os.FileInfo, error)
		})
		if !ok {
			_ = source.Close()
			session.recordCopyFailure(entry, errors.New("open source: file identity is unavailable"))
			return
		}
		openedInfo, statErr := sourceStat.Stat()
		if statErr == nil && strict {
			statErr = validateLocalPlannedInfo(entry.Info, openedInfo)
		} else if statErr == nil && !os.SameFile(pathInfo, openedInfo) {
			statErr = errLocalSourceChanged
		}
		if statErr != nil {
			_ = source.Close()
			session.recordCopyFailure(entry, errLocalSourceChanged)
			return
		}
		target, createdPath, err := runtime.createTempFile(entry.TargetPath)
		if err != nil {
			_ = source.Close()
			session.recordCopyFailure(entry, fmt.Errorf("create staged file: %w", err))
			return
		}
		tempPath = createdPath
		var limiters []streamcopy.Limiter
		if session.limiter != nil {
			limiters = []streamcopy.Limiter{session.limiter}
		}
		destination, writtenDigest := session.verifyDestination(target)
		written, copyErr := streamcopy.Copy(ctx, destination, source, streamcopy.Options{
			BufferSize:  localCopyBufferSize,
			BeforeChunk: session.checkpoint,
			Limiters:    limiters,
			OnProgress: func(progress streamcopy.Progress) {
				session.addTransferredBytes(progress.DeltaBytes, progress.At)
				session.update(func(snapshot *FileOperationSnapshot) {
					snapshot.Workers[workerIndex].BytesCompleted = progress.BytesWritten
				})
			},
			Now: session.now,
		})
		var syncErr error
		if copyErr == nil {
			syncErr = session.syncStaged(target, tempPath, ops)
		}
		stagedInfo := verifyHandleInfo(target)
		closeTargetErr := errors.Join(syncErr, target.Close())
		if copyErr != nil || closeTargetErr != nil {
			closeSourceErr := source.Close()
			if ctx.Err() != nil {
				return
			}
			session.recordCopyFailure(entry, fmt.Errorf("copy data: %w", errors.Join(copyErr, closeTargetErr, closeSourceErr)))
			return
		}
		if strict && written != entry.Info.Size() {
			_ = source.Close()
			session.recordCopyFailure(entry, fmt.Errorf("copy data: expected %d bytes, wrote %d", entry.Info.Size(), written))
			return
		}
		if err := session.verifyReadBack(ctx, writtenDigest, written, workerIndex, func() (io.ReadCloser, error) {
			return openVerifyReadBack(ctx, plannedCopyEndpoint{}, tempPath, stagedInfo, ops, runtime.hooks.beforeVerifyReadBack)
		}); err != nil {
			_ = source.Close()
			if ctx.Err() == nil {
				session.recordVerifyFailure(entry, err)
			}
			return
		}
		if runtime.hooks.beforeSourcePostValidate != nil {
			runtime.hooks.beforeSourcePostValidate(entry.SourcePath)
		}
		afterCopyInfo, statErr := sourceStat.Stat()
		if statErr == nil && strict {
			statErr = errors.Join(validateLocalPlannedInfo(entry.Info, afterCopyInfo),
				revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info))
		}
		if statErr != nil {
			_ = source.Close()
			session.recordCopyFailure(entry, errLocalSourceChanged)
			return
		}
		// The copy describes the file as it was read, not as it was planned.
		copiedInfo := entry.Info
		if !strict {
			copiedInfo = afterCopyInfo
			changedDuringCopy = sourceContentChanged(openedInfo, afterCopyInfo) || written != afterCopyInfo.Size()
			session.adjustPlannedBytes(entry.Info.Size(), written)
		}
		transferredInfo = afterCopyInfo
		metadataOps := metadataFileOps{chmod: ops.chmod, chtimes: ops.chtimes}
		if err := runtime.applyBasicMetadata(tempPath, copiedInfo, metadataOps); err != nil {
			session.addCopyWarning(entry, err)
		}
		if strict {
			if err := revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info); err != nil {
				_ = source.Close()
				session.recordCopyFailure(entry, err)
				return
			}
		}
		if session.copiesExtendedAttributes(filepath.Dir(tempPath), runtime.hooks.nativeExtendedAttributes) {
			if err := runtime.preserveExtendedMetadata(entry.SourcePath, tempPath, copiedInfo); err != nil {
				session.addCopyWarning(entry, err)
			}
		}
		if strict {
			if err := revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info); err != nil {
				_ = source.Close()
				session.recordCopyFailure(entry, err)
				return
			}
		}
		entry.Info = copiedInfo
		if err := source.Close(); err != nil {
			session.recordCopyFailure(entry, fmt.Errorf("close source: %w", err))
			return
		}
	}
	if err := session.checkpoint(ctx); err != nil {
		return
	}
	if entry.Kind == FileKindRegular && strict {
		if err := revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info); err != nil {
			session.recordCopyFailure(entry, err)
			return
		}
	}
	removeSidecar := func(string) {}
	if entry.Kind == FileKindRegular {
		removeSidecar = session.watchSidecar(ops, entry.TargetPath, runtime.hooks.nativeExtendedAttributes)
	}
	var commitErr error
	if entry.Action == plannedOverwrite {
		commitErr = runtime.commitReplace(tempPath, entry.TargetPath)
	} else {
		commitErr = commitKeepBothLocal(ops, tempPath, &entry)
	}
	if commitErr != nil {
		session.recordCopyFailure(entry, fmt.Errorf("commit staged item: %w", commitErr))
		return
	}
	committed = true
	if entry.Kind == FileKindRegular {
		if err := runtime.finalChtimes(entry.TargetPath, entry.Info.ModTime(), entry.Info.ModTime()); err != nil {
			session.addCopyWarning(entry, err)
		}
	}
	// Last: setting the times makes macOS write the companion again.
	removeSidecar(entry.TargetPath)
	if changedDuringCopy {
		session.addSourceChangedDuringCopyWarning(entry)
	} else {
		session.noteTransferredSource(entry, transferredInfo, transferredLink)
	}
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedFiles++ })
}

// executeNativeMoveLeaf moves one entry of a Move by rename. It reports true
// when the entry has to be copied instead.
func (session *fileOperationSession) executeNativeMoveLeaf(ctx context.Context, runtime localCopyRuntime, entry plannedLocalEntry) bool {
	ops := runtime.ops
	if err := session.checkpoint(ctx); err != nil {
		return false
	}
	if err := ops.policy.CheckRename(entry.SourcePath, entry.TargetPath); err != nil {
		session.recordCopyFailure(entry, err)
		return false
	}
	if runtime.beforeNativeRename != nil {
		runtime.beforeNativeRename(entry.SourcePath)
	}
	if err := revalidateLocalSourcePath(ops, entry.SourcePath, entry.Info, session.behavior.StrictSourceChecks, true); err != nil {
		session.recordCopyFailure(entry, err)
		return false
	}
	var err error
	if entry.Action == plannedOverwrite {
		// The replacement is the source itself: the destination keeps its old
		// content until the rename puts the complete new one in place.
		err = ops.commitReplace(entry.SourcePath, entry.TargetPath)
	} else {
		err = commitKeepBothLocal(ops, entry.SourcePath, &entry)
	}
	if errors.Is(err, syscall.EXDEV) && (entry.Kind == FileKindRegular || entry.Kind == FileKindSymlink) {
		return true
	}
	if err != nil {
		session.recordCopyFailure(entry, fmt.Errorf("move by rename: %w", err))
		return false
	}
	session.recordNativeMoveLeaf(entry)
	return false
}

func (runtime localCopyRuntime) openSource(path string) (io.ReadCloser, error) {
	if runtime.hooks.openSource != nil {
		return runtime.hooks.openSource(path)
	}
	return runtime.ops.open(path)
}

func (runtime localCopyRuntime) createTempFile(path string) (io.WriteCloser, string, error) {
	if runtime.hooks.createTempFile != nil {
		return runtime.hooks.createTempFile(path)
	}
	return runtime.ops.createTempFile(path)
}

func (runtime localCopyRuntime) createTempSymlink(path string, target string) (string, error) {
	if runtime.hooks.createTempSymlink != nil {
		return runtime.hooks.createTempSymlink(path, target)
	}
	return runtime.ops.createTempSymlink(path, target)
}

func (runtime localCopyRuntime) remove(path string) error {
	if runtime.hooks.remove != nil {
		return runtime.hooks.remove(path)
	}
	return runtime.ops.remove(path)
}

func (runtime localCopyRuntime) commitReplace(tempPath string, targetPath string) error {
	if runtime.hooks.commitReplace != nil {
		return runtime.hooks.commitReplace(tempPath, targetPath)
	}
	return runtime.ops.commitReplace(tempPath, targetPath)
}

func (runtime localCopyRuntime) applyBasicMetadata(path string, info os.FileInfo, ops metadataFileOps) error {
	if runtime.hooks.applyBasicMetadata != nil {
		return runtime.hooks.applyBasicMetadata(path, info, ops)
	}
	return applyCopiedBasicMetadata(path, info, ops)
}

func (runtime localCopyRuntime) preserveExtendedMetadata(source string, target string, info os.FileInfo) error {
	if runtime.hooks.preserveExtendedMetadata != nil {
		return runtime.hooks.preserveExtendedMetadata(source, target, info)
	}
	return runtime.ops.policy.PreserveCopiedMetadata(source, target, info, metadataPreserveExtended, metadataFileOps{})
}

func (runtime localCopyRuntime) finalChtimes(path string, atime time.Time, mtime time.Time) error {
	if runtime.hooks.finalChtimes != nil {
		return runtime.hooks.finalChtimes(path, atime, mtime)
	}
	return runtime.ops.chtimes(path, atime, mtime)
}

func (session *fileOperationSession) recordCopyFailure(entry plannedLocalEntry, err error) {
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) {
		if entry.Kind == FileKindDirectory {
			progress.FailedDirs++
		} else {
			progress.FailedFiles++
		}
	})
	session.addError(OperationIssue{
		Path: entry.SourcePath, Target: entry.TargetPath, Message: err.Error(),
		Stage: OperationFailureStageWriteTarget, Severity: OperationFailureSeverityError,
	})
}

func (session *fileOperationSession) recordCopySkip(entry plannedLocalEntry, message string) {
	session.recordCopySkipProgress(entry)
	session.addError(OperationIssue{
		Path: entry.SourcePath, Target: entry.TargetPath, Message: message,
		Stage: OperationFailureStagePrepare, Severity: OperationFailureSeverityError,
	})
}

func (session *fileOperationSession) recordExpectedCopySkip(entry plannedLocalEntry) {
	session.recordCopySkipProgress(entry)
}

func (session *fileOperationSession) recordCopySkipProgress(entry plannedLocalEntry) {
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) {
		if entry.Kind == FileKindDirectory {
			progress.SkippedDirs++
		} else {
			progress.SkippedFiles++
		}
	})
}

func (session *fileOperationSession) addCopyWarning(entry plannedLocalEntry, err error) {
	session.addIssue(OperationIssue{
		Path: entry.SourcePath, Target: entry.TargetPath, Message: err.Error(),
		Stage: OperationFailureStageWriteTarget, Severity: OperationFailureSeverityWarning,
	})
}

func pathBlockedBy(path string, blocked map[string]struct{}) bool {
	_, found := blocked[path]
	return found || pathBelowBlocked(path, blocked)
}

// pathBelowBlocked does not count the blocked path itself: a file with the
// name of a folder that could not be created is decided on its own.
func pathBelowBlocked(path string, blocked map[string]struct{}) bool {
	for blockedPath := range blocked {
		if localPathInside(path, blockedPath) {
			return true
		}
	}
	return false
}

// directoryExistsAfterMkdirFailure reports whether a failed mkdir left a real
// directory at the target. Network filesystems can answer "not found" to the
// check and "exists" to the mkdir for the same path; a directory that is there
// is merged into like one seen by the check. A symlink never qualifies.
func directoryExistsAfterMkdirFailure(info os.FileInfo, err error) bool {
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}
