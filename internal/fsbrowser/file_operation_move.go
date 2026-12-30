package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

type localMoveDisposition uint8

const (
	localMoveNative localMoveDisposition = iota
	localMoveCopyDelete
	// localMoveSpellingRename renames an entry onto its own name in a different
	// letter case or Unicode normalization.
	localMoveSpellingRename
)

type localMoveRoot struct {
	ID          int
	SourcePath  string
	TargetPath  string
	Info        os.FileInfo
	Disposition localMoveDisposition
	CopyPlan    *fileOperationPlan
	// SharedName is set when another root has the same target name.
	SharedName bool
}

type localMovePlan struct {
	Roots                 []localMoveRoot
	Totals                FileOperationTotals
	CreateTargetDirectory bool
	TargetParents         []plannedTargetParent
	TargetDirectory       string
	ConflictSummary       *FileOperationConflictSummary
}

type sftpMoveRoot struct {
	ID         int
	SourcePath string
	TargetPath string
	Source     plannedCopyEndpoint
	Target     plannedCopyEndpoint
	Info       os.FileInfo
	Native     bool
	// Respelled marks a rename to another spelling of the source's own name
	// on a server that does not tell the two apart.
	Respelled bool
	CopyPlan  *fileOperationPlan
}

type sftpMovePlan struct {
	Roots                 []sftpMoveRoot
	Totals                FileOperationTotals
	CreateTargetDirectory bool
	TargetParents         []plannedTargetParent
	TargetDirectory       string
	TargetEndpoint        plannedCopyEndpoint
	ConflictSummary       *FileOperationConflictSummary
}

type localMoveHooks struct {
	renameNoReplace            func(string, string) error
	fileManagerNoReplace       func(string, string) error
	sameDevice                 func(string, string) (bool, error)
	beforeFallbackWalk         func(string)
	afterFallbackWalk          func(string)
	afterTargetDirectoryCreate func(string)
	beforeNativeRename         func(string)
	beforeSourceCleanup        func(string)
	beforeSourceRemove         func(string)
	remove                     func(string) error
}

func (b *Browser) StartMoveOperation(request MoveOperationRequest) (FileOperationSnapshot, error) {
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if !validFileOperationWorkers(request.Workers) {
		return FileOperationSnapshot{}, errors.New("move workers must be 1, 2, 4, or 8")
	}
	if request.SpeedLimitBytes < 0 || request.SpeedLimitBytes > fileOperationSpeedLimitMax {
		return FileOperationSnapshot{}, errors.New("move speed limit is out of range")
	}
	if !validFileConflictPolicy(request.ConflictPolicy) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported move conflict policy %q", request.ConflictPolicy)
	}
	behavior, behaviorErr := normalizeFileOperationBehavior(FileOperationMove, request.Behavior)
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
			return FileOperationSnapshot{}, fmt.Errorf("move target must be a local or SFTP path: %w", cleanErr)
		}
		request.TargetPath = cleanTarget
	}
	for _, source := range request.Source.Sources {
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return FileOperationSnapshot{}, errors.New("archive Move is not supported")
		}
	}

	return b.startFileOperation(fileOperationStart{
		Kind: FileOperationMove, Queue: request.Queue, Behavior: request.Behavior,
		RequestedWorkers: request.Workers, EffectiveWorkers: request.Workers,
		SpeedLimitBytes: request.SpeedLimitBytes, Source: request.Source,
		TargetPath: request.TargetPath, TargetIsDirectory: request.TargetIsDirectory,
		Prepare: func(ctx context.Context, session *fileOperationSession) error {
			return b.prepareMove(ctx, session, request)
		},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			return b.executeMove(ctx, session, request)
		},
	})
}

func (b *Browser) prepareMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	if session.provider.Summary().Capabilities.HasRemote || IsRemotePath(request.TargetPath) {
		return b.prepareSFTPMove(ctx, session, request)
	}
	return b.prepareLocalMove(ctx, session, request)
}

func (b *Browser) executeMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	session.mu.Lock()
	usesSFTP := session.sftpMovePlan != nil
	session.mu.Unlock()
	if usesSFTP {
		return b.executeSFTPMove(ctx, session, request)
	}
	return b.executeLocalMove(ctx, session, request)
}

func (b *Browser) prepareLocalMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	plan, err := b.buildLocalMovePlan(ctx, request, session.provider)
	if err != nil {
		return err
	}
	if request.ConflictPolicy != FileConflictAsk {
		resolveLocalMoveConflicts(plan, FileConflictResolution(request.ConflictPolicy), b.conflictTargetExists(ctx))
	}
	session.mu.Lock()
	session.movePlan = plan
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
			resolveLocalMoveConflicts(plan, resolution, b.conflictTargetExists(ctx))
			session.mu.Lock()
			session.conflictResolved = resolution
			session.mu.Unlock()
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	session.snapshotValue.Conflicts = nil
	if request.ConflictPolicy != FileConflictAsk {
		session.conflictResolved = FileConflictResolution(request.ConflictPolicy)
	}
	session.snapshotValue.Revision++
	session.mu.Unlock()
	return nil
}

func (b *Browser) buildLocalMovePlan(ctx context.Context, request MoveOperationRequest, provider operationSourceProvider) (*localMovePlan, error) {
	if provider == nil {
		return nil, errors.New("move source selection is unavailable")
	}
	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, _, err := decodeRemotePath(source.Path); err == nil {
			return errors.New("SFTP source cannot use the local move plan")
		}
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return errors.New("archive Move is not supported")
		}
		cleanPath, err := cleanAbsolutePath(source.Path)
		if err != nil {
			return fmt.Errorf("resolve move source: %w", err)
		}
		source.Path = cleanPath
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("move source selection is empty")
	}
	if len(sources) > 1 && !request.TargetIsDirectory {
		return nil, errors.New("multiple move sources require Into folder target mode")
	}

	targetPath := request.TargetPath
	plan := &localMovePlan{TargetDirectory: targetPath}
	var err error
	if request.TargetIsDirectory {
		targetInfo, statErr := b.fileOpsPolicy.Lstat(targetPath)
		switch {
		case statErr == nil && !targetInfo.IsDir():
			return nil, fmt.Errorf("move target is not a directory: %s", targetPath)
		case statErr == nil:
		case errors.Is(statErr, fs.ErrNotExist):
			if plan.TargetParents, err = b.planTargetParents(ctx, plannedCopyEndpoint{}, filepath.Dir(targetPath)); err != nil {
				return nil, err
			}
			if err := b.checkCreateTargetFolder(plan.TargetParents, targetPath); err != nil {
				return nil, err
			}
			plan.CreateTargetDirectory = true
		default:
			return nil, fmt.Errorf("inspect move target: %w", statErr)
		}
	} else if plan.TargetParents, err = b.planTargetParents(ctx, plannedCopyEndpoint{}, filepath.Dir(targetPath)); err != nil {
		return nil, err
	}

	rootTargets, err := operationRootTargets(sources, plannedCopyEndpoint{}, targetPath, request.TargetIsDirectory)
	if err != nil {
		return nil, err
	}
	sharedNames := sharedTargetNames(rootTargets)
	for rootID, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rootTarget := rootTargets[rootID].TargetPath
		info, err := b.fileOpsPolicy.Lstat(source.Path)
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, plannedCopyEndpoint{}, request.Behavior, err) {
				return nil, fmt.Errorf("inspect move source %s: %w", source.Path, err)
			}
			// The root stays where it is and is reported by the copy executor.
			kind := FileKind(source.Kind)
			unreadable := plannedLocalEntry{
				RootID: rootID, SourcePath: source.Path, TargetPath: rootTarget,
				Kind: kind, Info: unreadableSourceInfo(filepath.Base(source.Path), kind),
			}
			copyPlan := &fileOperationPlan{TargetDirectory: filepath.Dir(rootTarget)}
			copyPlan.addUnreadable(unreadable, unreadableSourceMessage(plannedCopyEndpoint{}, err))
			addFileOperationTotals(&plan.Totals, copyPlan.Totals)
			plan.Roots = append(plan.Roots, localMoveRoot{
				ID: rootID, SourcePath: source.Path, TargetPath: rootTarget, Info: unreadable.Info,
				Disposition: localMoveCopyDelete, CopyPlan: copyPlan,
			})
			continue
		}
		if source.Path == rootTarget {
			return nil, fmt.Errorf("move source and target are the same: %s", source.Path)
		}
		if info.IsDir() && localPathInside(rootTarget, source.Path) {
			return nil, fmt.Errorf("move target is inside source directory: %s", source.Path)
		}

		root := localMoveRoot{
			ID: rootID, SourcePath: source.Path, TargetPath: rootTarget, Info: info,
			SharedName: sharedNames[sameNameCandidateKey(rootTargets[rootID])],
		}
		switch localTargetAliasOfSource(b.fileOpsPolicy, info, rootTarget) {
		case localTargetAliasSame:
			if len(sources) != 1 || !localPathsDifferOnlyBySpelling(source.Path, rootTarget) {
				return nil, fmt.Errorf("move source and target are the same: %s", source.Path)
			}
			if separate, listErr := localDirectoryHasExactEntry(b.fileOpsPolicy, rootTarget); listErr != nil || separate {
				return nil, fmt.Errorf("move source and target are the same: %s", source.Path)
			}
			if err := b.fileOpsPolicy.CheckRename(source.Path, rootTarget); err != nil {
				return nil, err
			}
			root.Disposition = localMoveSpellingRename
			addNativeMoveTotals(&plan.Totals, info)
			plan.Roots = append(plan.Roots, root)
			continue
		case localTargetAliasInside:
			return nil, fmt.Errorf("move target is inside source directory: %s", source.Path)
		}
		_, targetErr := b.fileOpsPolicy.Lstat(rootTarget)
		targetAbsent := errors.Is(targetErr, fs.ErrNotExist)
		if targetErr != nil && !targetAbsent {
			return nil, fmt.Errorf("inspect move target %s: %w", rootTarget, targetErr)
		}
		if targetAbsent && !root.SharedName {
			policyTarget := rootTarget
			if plan.CreateTargetDirectory {
				// The final child parent does not exist yet. Authorize the source
				// and existing parent now; execution rechecks the actual child.
				policyTarget = targetPath
			}
			policyTarget = targetParentPolicyPath(plan.TargetParents, policyTarget)
			if err := b.fileOpsPolicy.CheckRename(source.Path, policyTarget); err != nil {
				return nil, err
			}
			targetParent := filepath.Dir(rootTarget)
			if plan.CreateTargetDirectory {
				targetParent = filepath.Dir(targetPath)
			}
			if len(plan.TargetParents) > 0 {
				targetParent = filepath.Dir(plan.TargetParents[0].Display)
			}
			sameDevice := b.localMoveHooks.sameDevice
			if sameDevice == nil {
				sameDevice = localMoveSameDevice
			}
			same, deviceErr := sameDevice(source.Path, targetParent)
			if deviceErr != nil || same {
				root.Disposition = localMoveNative
				addNativeMoveTotals(&plan.Totals, info)
				plan.Roots = append(plan.Roots, root)
				continue
			}
		}
		policyTarget := rootTarget
		if plan.CreateTargetDirectory {
			policyTarget = targetPath
		}
		policyTarget = targetParentPolicyPath(plan.TargetParents, policyTarget)
		if err := b.fileOpsPolicy.CheckCopyEntry(source.Path, policyTarget); err != nil {
			return nil, err
		}
		if err := b.fileOpsPolicy.CheckReplaceLeaf(source.Path); err != nil {
			return nil, err
		}
		copyPlan, err := b.buildLocalMoveCopyRoot(ctx, request, root, true)
		if err != nil {
			return nil, err
		}
		root.Disposition = localMoveCopyDelete
		root.CopyPlan = copyPlan
		addFileOperationTotals(&plan.Totals, copyPlan.Totals)
		plan.Roots = append(plan.Roots, root)
	}
	copyPlans := plan.copyPlans()
	if plan.ConflictSummary, err = b.finishConflictPlans(ctx, copyPlans...); err != nil {
		return nil, err
	}
	countUnreadableInto(plan.ConflictSummary, copyPlans...)
	return plan, nil
}

// allowNative is false when the root's own rename already failed across
// filesystems: its entries are then copied, whatever the device numbers say.
func (b *Browser) buildLocalMoveCopyRoot(ctx context.Context, request MoveOperationRequest, root localMoveRoot, allowNative bool) (*fileOperationPlan, error) {
	if b.localMoveHooks.beforeFallbackWalk != nil {
		b.localMoveHooks.beforeFallbackWalk(root.SourcePath)
	}
	info, err := b.fileOpsPolicy.Lstat(root.SourcePath)
	if err != nil {
		return nil, fmt.Errorf("inspect move source %s: %w", root.SourcePath, err)
	}
	if request.Behavior.StrictSourceChecks {
		err = validateLocalPlannedInfo(root.Info, info)
	} else {
		err = validateLocalSourceIdentity(root.Info, info)
	}
	if err != nil {
		return nil, err
	}
	sameDevice := b.localMoveHooks.sameDevice
	if sameDevice == nil {
		sameDevice = localMoveSameDevice
	}
	plan := &fileOperationPlan{
		TargetDirectory: root.TargetPath,
		// Entries of a merged directory that stay on one device are renamed.
	}
	// The all-or-nothing rule cannot hold once single entries are renamed away.
	if allowNative && !request.Behavior.KeepPartiallyMovedRoots {
		plan.nativeMove = func(entry plannedLocalEntry) bool {
			// Below a shared name another root may bring the same folder, so
			// only single files are renamed there.
			if root.SharedName && entry.Kind == FileKindDirectory {
				return false
			}
			same, err := sameDevice(entry.SourcePath, filepath.Dir(entry.TargetPath))
			if errors.Is(err, fs.ErrNotExist) {
				// The folder is still to be created.
				same, err = sameDevice(entry.SourcePath, b.nearestExistingParent(entry.TargetPath))
			}
			return err == nil && same
		}
	}
	copyRequest := moveCopyRequest(request)
	if err := b.walkLocalCopyEntry(ctx, copyRequest, plan, root.ID, root.SourcePath, root.TargetPath, info, 0, false); err != nil {
		return nil, err
	}
	if b.localMoveHooks.afterFallbackWalk != nil {
		b.localMoveHooks.afterFallbackWalk(root.SourcePath)
	}
	return plan, nil
}

func (b *Browser) executeLocalMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	session.mu.Lock()
	plan := session.movePlan
	resolution := session.conflictResolved
	session.mu.Unlock()
	if plan == nil {
		return errors.New("move plan is unavailable")
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	if err := b.createTargetParents(ctx, session, plan.TargetParents, ops); err != nil {
		return err
	}
	if plan.CreateTargetDirectory {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if err := ops.mkdir(plan.TargetDirectory, directoryPopulationMode(0)); err != nil {
			return fmt.Errorf("create move target directory: %w", err)
		}
		if b.localMoveHooks.afterTargetDirectoryCreate != nil {
			b.localMoveHooks.afterTargetDirectoryCreate(plan.TargetDirectory)
		}
	}

	// Resolve every native candidate before starting copy-backed work. A rare
	// runtime EXDEV can then be fully planned and included in the totals before
	// the first destination data write.
	for index := range plan.Roots {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		root := &plan.Roots[index]
		if root.Disposition == localMoveSpellingRename {
			if err := b.executeLocalMoveSpellingRename(session, *root); err != nil {
				session.recordMoveRootFailure(*root, err, OperationFailureStageRename)
			}
			continue
		}
		if root.Disposition != localMoveNative {
			continue
		}
		fallback, err := b.executeNativeLocalMove(session, *root)
		if err == nil && !fallback {
			continue
		}
		if err != nil {
			session.recordMoveRootFailure(*root, err, OperationFailureStageRename)
			continue
		}
		// The target was absent when this root was planned. What is there now may
		// be an item moved by an earlier root under another spelling.
		if _, err := ops.lstat(root.TargetPath); !errors.Is(err, fs.ErrNotExist) {
			problem := errors.New("destination already exists; source was left in place")
			if request.ConflictPolicy == FileConflictAsk && resolution == "" {
				problem = errors.New("destination changed and now has unresolved conflicts; source was left in place")
			}
			session.recordMoveRootFailure(*root, problem, OperationFailureStagePrepare)
			continue
		}
		copyPlan, err := b.buildLocalMoveCopyRoot(ctx, request, *root, false)
		if err == nil {
			_, err = b.finishConflictPlans(ctx, copyPlan)
		}
		if err != nil {
			session.recordMoveRootFailure(*root, err, OperationFailureStagePrepare)
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			subtractNativeMoveTotals(&snapshot.Totals, root.Info)
			addFileOperationTotals(&snapshot.Totals, copyPlan.Totals)
		})
		if request.ConflictPolicy == FileConflictAsk && resolution == "" && copyPlan.ConflictSummary != nil {
			session.recordMoveRootFailure(*root, errors.New("destination changed and now has unresolved conflicts; source was left in place"), OperationFailureStagePrepare)
			continue
		}
		if resolution != "" {
			applyConflictPolicies(FileConflictPolicy(resolution), b.conflictTargetExists(ctx), copyPlan)
		}
		root.Disposition = localMoveCopyDelete
		root.CopyPlan = copyPlan
	}

	// Feed all selected roots into the existing transfer pool. Per-root results
	// gate source cleanup; operation-wide counter deltas cannot do that once
	// files from different roots are in flight together.
	batch := &fileOperationPlan{}
	for _, root := range plan.Roots {
		if root.Disposition != localMoveCopyDelete {
			continue
		}
		if root.CopyPlan == nil {
			session.recordMoveRootFailure(root, errors.New("copy-delete plan is unavailable"), OperationFailureStagePrepare)
			continue
		}
		appendMoveCopyPlan(batch, root.CopyPlan)
	}
	if len(batch.Directories) == 0 && len(batch.Transfers) == 0 {
		return nil
	}
	session.beginMoveCopyProgress()
	defer session.endMoveCopyProgress()
	if err := b.executeLocalCopyPlan(ctx, session, moveCopyRequest(request), batch); err != nil {
		return err
	}
	for _, root := range plan.Roots {
		if root.Disposition != localMoveCopyDelete || root.CopyPlan == nil {
			continue
		}
		if session.behavior.KeepPartiallyMovedRoots && !session.moveCopyRootComplete(root.ID, root.CopyPlan) {
			continue
		}
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if err := b.finishLocalMoveCopyDelete(ctx, session, root, root.CopyPlan); err != nil {
			return err
		}
	}
	return nil
}

func (b *Browser) executeNativeLocalMove(session *fileOperationSession, root localMoveRoot) (bool, error) {
	if err := b.fileOpsPolicy.CheckRename(root.SourcePath, root.TargetPath); err != nil {
		return false, err
	}
	if b.localMoveHooks.beforeNativeRename != nil {
		b.localMoveHooks.beforeNativeRename(root.SourcePath)
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	strict := session.behavior.StrictSourceChecks
	if err := revalidateLocalSourcePath(ops, root.SourcePath, root.Info, strict, true); err != nil {
		return false, err
	}
	rename := b.localMoveHooks.renameNoReplace
	if rename == nil {
		rename = b.renameNoReplace
	}
	err := rename(root.SourcePath, root.TargetPath)
	if err == nil {
		session.recordNativeMoveCompleted(root.Info)
		return false, nil
	}
	if errors.Is(err, syscall.EXDEV) {
		return true, nil
	}
	if !isExclusiveRenameUnsupported(err) {
		return false, err
	}
	sameDevice := b.localMoveHooks.sameDevice
	if sameDevice == nil {
		sameDevice = localMoveSameDevice
	}
	same, deviceErr := sameDevice(root.SourcePath, filepath.Dir(root.TargetPath))
	if deviceErr != nil || !same {
		return true, nil
	}
	fallback := b.localMoveHooks.fileManagerNoReplace
	if fallback == nil {
		fallback = fileManagerMoveNoReplace
	}
	if err := revalidateLocalSourcePath(ops, root.SourcePath, root.Info, strict, true); err != nil {
		return false, err
	}
	if err := fallback(root.SourcePath, root.TargetPath); err != nil {
		return false, err
	}
	session.recordNativeMoveCompleted(root.Info)
	return false, nil
}

// executeLocalMoveSpellingRename renames an entry onto its own alias. The
// target "exists" only because it is the source, so a plain rename is the
// correct primitive, as in single Rename.
func (b *Browser) executeLocalMoveSpellingRename(session *fileOperationSession, root localMoveRoot) error {
	if err := b.fileOpsPolicy.CheckRename(root.SourcePath, root.TargetPath); err != nil {
		return err
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	if err := revalidateLocalSourcePath(ops, root.SourcePath, root.Info, session.behavior.StrictSourceChecks, true); err != nil {
		return err
	}
	targetInfo, err := ops.lstat(root.TargetPath)
	if err != nil || !os.SameFile(root.Info, targetInfo) {
		return errors.New("destination changed after planning; source was left in place")
	}
	if err := ops.rename(root.SourcePath, root.TargetPath); err != nil {
		return err
	}
	session.recordNativeMoveCompleted(root.Info)
	return nil
}

func (session *fileOperationSession) recordNativeMoveCompleted(info os.FileInfo) {
	session.update(func(snapshot *FileOperationSnapshot) {
		if info.IsDir() {
			snapshot.Progress.CompletedDirs++
		} else {
			snapshot.Progress.CompletedFiles++
			if info.Mode().IsRegular() {
				snapshot.Progress.CompletedBytes += info.Size()
				snapshot.Progress.VerifiedBytes += session.nativeMoveVerifiedBytes(info.Size())
			}
		}
	})
}

func (b *Browser) finishLocalMoveCopyDelete(ctx context.Context, session *fileOperationSession, root localMoveRoot, plan *fileOperationPlan) error {
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseRemovingSources
	})
	if b.localMoveHooks.beforeSourceCleanup != nil {
		b.localMoveHooks.beforeSourceCleanup(root.SourcePath)
	}
	if !session.behavior.KeepPartiallyMovedRoots {
		left, folderKept, err := b.removeTransferredMoveSources(ctx, session, plan)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		session.addMoveSourcesLeftIssue(root.SourcePath, root.TargetPath, plan, left, folderKept, err)
		return nil
	}
	if err := b.removeLocalMoveSourcePlan(ctx, session, plan); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		message := "Destination was copied, but the source could not be removed. Both source and destination may remain: " + err.Error()
		if errors.Is(err, errLocalSourceChanged) {
			message = "Copy completed, but source removal stopped because the source changed after planning. The destination and remaining source were retained."
		}
		session.addError(OperationIssue{
			Path: root.SourcePath, Target: root.TargetPath,
			Message: message,
			Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
		})
	}
	return nil
}

func (b *Browser) removeLocalMoveSourcePlan(ctx context.Context, session *fileOperationSession, plan *fileOperationPlan) error {
	ops := operationFileOps{policy: b.fileOpsPolicy}
	remove := b.localMoveHooks.remove
	if remove == nil {
		remove = ops.remove
	}
	if err := preflightLocalMoveSourcePlan(session, ops, plan); err != nil {
		return err
	}
	for _, entry := range plan.Transfers {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if session.movedByRename(entry) {
			continue
		}
		if b.localMoveHooks.beforeSourceRemove != nil {
			b.localMoveHooks.beforeSourceRemove(entry.SourcePath)
		}
		entry, transferred := session.transferredEntry(entry)
		if !transferred {
			return errLocalSourceChanged
		}
		if err := revalidateLocalMoveRemovalEntry(ops, entry, false); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := remove(entry.SourcePath); err != nil {
			return fmt.Errorf("remove source %s: %w", entry.SourcePath, err)
		}
	}
	for index := len(plan.Directories) - 1; index >= 0; index-- {
		entry := plan.Directories[index]
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if b.localMoveHooks.beforeSourceRemove != nil {
			b.localMoveHooks.beforeSourceRemove(entry.SourcePath)
		}
		if err := revalidateLocalMoveRemovalEntry(ops, entry, true); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := remove(entry.SourcePath); err != nil {
			return fmt.Errorf("remove source directory %s: %w", entry.SourcePath, err)
		}
	}
	return nil
}

// preflightLocalMoveSourcePlan checks every planned source before the first
// removal. A leaf must still be the object that was read, with the size and
// modification time it had then; no setting relaxes that.
func preflightLocalMoveSourcePlan(session *fileOperationSession, ops operationFileOps, plan *fileOperationPlan) error {
	plannedChildren := make(map[string]map[string]struct{})
	for index, entry := range append(append([]plannedLocalEntry{}, plan.Directories...), plan.Transfers...) {
		if index >= len(plan.Directories) {
			if session.movedByRename(entry) {
				continue
			}
			transferred, ok := session.transferredEntry(entry)
			if !ok {
				return errLocalSourceChanged
			}
			entry = transferred
		}
		if err := revalidateLocalMoveRemovalEntry(ops, entry, false); err != nil {
			return err
		}
		if err := refuseLockedMoveSource(ops, entry); err != nil {
			return err
		}
		parent := filepath.Dir(entry.SourcePath)
		if plannedChildren[parent] == nil {
			plannedChildren[parent] = make(map[string]struct{})
		}
		plannedChildren[parent][filepath.Base(entry.SourcePath)] = struct{}{}
	}
	for _, directory := range plan.Directories {
		children, err := ops.policy.ReadDirIdentity(directory.SourcePath, directory.Info)
		if err != nil || !sameLocalPlannedChildren(children, plannedChildren[directory.SourcePath]) {
			return errLocalSourceChanged
		}
	}
	return nil
}

// refuseLockedMoveSource keeps a whole root in place when one of its entries
// cannot be removed, before the first removal.
func refuseLockedMoveSource(ops operationFileOps, entry plannedLocalEntry) error {
	info, err := ops.lstat(entry.SourcePath)
	if err != nil {
		return errLocalSourceChanged
	}
	if sourceIsLocked(info) {
		return fmt.Errorf("%s is locked", entry.SourcePath)
	}
	return nil
}

// removeTransferredMoveSources removes every source leaf whose own transfer
// was committed, then the source directories that are empty by then. It
// returns how many planned entries stay in the source, and whether a folder
// was kept only because it still holds something. An error means the removal
// could not go on (cancellation or a lost connection).
func (b *Browser) removeTransferredMoveSources(ctx context.Context, session *fileOperationSession, plan *fileOperationPlan) (int, bool, error) {
	ops := operationFileOps{policy: b.fileOpsPolicy}
	removeLocal := b.localMoveHooks.remove
	if removeLocal == nil {
		removeLocal = ops.remove
	}
	left, folderKept := 0, false
	// revalidate and remove one entry; kept reports that it stays.
	removeEntry := func(entry plannedLocalEntry, directory bool) (kept bool, changed bool, err error) {
		if !entry.Source.isRemote() {
			if b.localMoveHooks.beforeSourceRemove != nil {
				b.localMoveHooks.beforeSourceRemove(entry.SourcePath)
			}
			if err := revalidateLocalMoveRemovalEntry(ops, entry, directory); err != nil {
				return true, true, nil
			}
			if err := ctx.Err(); err != nil {
				return true, false, err
			}
			return false, false, removeLocal(entry.SourcePath)
		}
		if err := revalidateRemoteRemovalEntry(ctx, entry, directory); err != nil {
			if errors.Is(err, errRemoteSourceChanged) {
				return true, true, nil
			}
			return true, false, redactCopyEndpointError(entry.Source, err)
		}
		if directory {
			// The server refuses a non-empty directory with a generic error,
			// so look first: a folder that still holds something just stays.
			children, listErr := b.copyEndpointReadDir(ctx, entry.Source, entry.SourcePath, entry.Info)
			if listErr != nil {
				return true, false, redactCopyEndpointError(entry.Source, listErr)
			}
			if len(children) != 0 {
				return true, true, nil
			}
			err = entry.Source.Session.RemoveDirectory(ctx, entry.Source.RemotePath)
		} else {
			err = entry.Source.Session.Remove(ctx, entry.Source.RemotePath)
		}
		return false, false, redactCopyEndpointError(entry.Source, err)
	}
	unavailable := func(entry plannedLocalEntry) bool {
		return entry.Source.isRemote() && !entry.Source.Session.filesystemAvailable()
	}
	for _, planned := range plan.Transfers {
		if err := session.checkpoint(ctx); err != nil {
			return left, folderKept, err
		}
		if session.movedByRename(planned) {
			continue
		}
		entry, transferred := session.transferredEntry(planned)
		if !transferred {
			left++
			continue
		}
		kept, changed, err := removeEntry(entry, false)
		if ctx.Err() != nil {
			return left, folderKept, ctx.Err()
		}
		if err != nil && unavailable(entry) {
			return left, folderKept, err
		}
		switch {
		case changed:
			left++
			session.addError(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: "Changed after it was copied; the source was kept.",
				Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
			})
		case err != nil || kept:
			left++
			session.addError(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: fmt.Sprintf("Destination was copied, but the source could not be removed. Both source and destination may remain: %v", err),
				Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
			})
		}
	}
	for index := len(plan.Directories) - 1; index >= 0; index-- {
		if err := session.checkpoint(ctx); err != nil {
			return left, folderKept, err
		}
		// A directory that was not created or found at the destination stays,
		// and so does one that still holds anything.
		entry, done := session.transferredEntry(plan.Directories[index])
		if !done {
			left++
			continue
		}
		kept, changed, err := removeEntry(entry, true)
		if ctx.Err() != nil {
			return left, folderKept, ctx.Err()
		}
		if err != nil && unavailable(entry) {
			return left, folderKept, err
		}
		switch {
		case changed:
			folderKept = true
		case err != nil || kept:
			left++
			session.addError(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: fmt.Sprintf("Moved, but the emptied source folder could not be removed: %v", err),
				Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
			})
		}
	}
	return left, folderKept, nil
}

// addMoveSourcesLeftIssue reports, once per selected folder, that part of it
// stays in the source. A selected file needs no summary: its own outcome says it.
func (session *fileOperationSession) addMoveSourcesLeftIssue(sourcePath string, targetPath string, plan *fileOperationPlan, left int, folderKept bool, stopped error) {
	if stopped != nil {
		session.addError(OperationIssue{
			Path: sourcePath, Target: targetPath,
			Message: "Source removal stopped; moved items may remain in the source: " + stopped.Error(),
			Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
		})
		return
	}
	if len(plan.Directories) == 0 || (left == 0 && !folderKept) {
		return
	}
	message := fmt.Sprintf("%d items were left in the source because they were skipped or failed.", left)
	switch left {
	case 0:
		message = "The source folder was kept because it is not empty."
	case 1:
		message = "1 item was left in the source because it was skipped or failed."
	}
	session.addIssue(OperationIssue{
		Path: sourcePath, Target: targetPath, Message: message,
		Stage: OperationFailureStageCleanup, Severity: OperationFailureSeverityWarning,
	})
}

func revalidateLocalMoveRemovalEntry(ops operationFileOps, entry plannedLocalEntry, requireEmptyDirectory bool) error {
	return revalidateLocalRemovalEntry(ops, entry, requireEmptyDirectory, true)
}

// revalidateLocalRemovalEntry checks an entry immediately before it is
// removed. Strict compares entry.Info including size, modification time and
// link target; relaxed (Delete only) requires the same object.
func revalidateLocalRemovalEntry(ops operationFileOps, entry plannedLocalEntry, requireEmptyDirectory bool, strict bool) error {
	before, err := ops.lstat(entry.SourcePath)
	if err == nil && strict {
		err = validateLocalPlannedInfo(entry.Info, before)
	} else if err == nil {
		err = validateLocalSourceIdentity(entry.Info, before)
	}
	if err != nil {
		return errLocalSourceChanged
	}
	if entry.Kind == FileKindSymlink && strict {
		target, err := ops.policy.Readlink(entry.SourcePath)
		if err != nil || target != entry.LinkTarget {
			return errLocalSourceChanged
		}
		after, err := ops.lstat(entry.SourcePath)
		if err != nil || validateLocalPlannedInfo(entry.Info, after) != nil || !os.SameFile(before, after) {
			return errLocalSourceChanged
		}
	}
	if requireEmptyDirectory {
		children, err := ops.policy.ReadDirIdentity(entry.SourcePath, entry.Info)
		if err != nil || len(children) != 0 {
			return errLocalSourceChanged
		}
	}
	return nil
}

func sameLocalPlannedChildren(current []os.DirEntry, planned map[string]struct{}) bool {
	if len(current) != len(planned) {
		return false
	}
	for _, child := range current {
		if _, ok := planned[child.Name()]; !ok {
			return false
		}
	}
	return true
}

func (session *fileOperationSession) recordMoveRootFailure(root localMoveRoot, err error, stage OperationFailureStage) {
	session.update(func(snapshot *FileOperationSnapshot) {
		if root.Info != nil && root.Info.IsDir() {
			snapshot.Progress.FailedDirs++
		} else {
			snapshot.Progress.FailedFiles++
		}
	})
	session.addError(OperationIssue{
		Path: root.SourcePath, Target: root.TargetPath, Message: err.Error(),
		Stage: stage, Severity: OperationFailureSeverityError,
	})
}

func moveCopyRequest(request MoveOperationRequest) CopyOperationRequest {
	return CopyOperationRequest{
		TargetPath: request.TargetPath, TargetIsDirectory: request.TargetIsDirectory,
		ConflictPolicy: request.ConflictPolicy, SpeedLimitBytes: request.SpeedLimitBytes,
		Workers: request.Workers, Queue: request.Queue, Behavior: request.Behavior,
	}
}

func resolveLocalMoveConflicts(plan *localMovePlan, resolution FileConflictResolution, exists conflictTargetExists) {
	// Every root's own target is spoken for, renamed whole or not.
	for _, root := range plan.Roots {
		exists.reserve(plannedCopyEndpoint{}, root.TargetPath)
	}
	applyConflictPolicies(FileConflictPolicy(resolution), exists, plan.copyPlans()...)
}

func (plan *localMovePlan) copyPlans() []*fileOperationPlan {
	var plans []*fileOperationPlan
	for _, root := range plan.Roots {
		if root.CopyPlan != nil {
			plans = append(plans, root.CopyPlan)
		}
	}
	return plans
}

func (b *Browser) nearestExistingParent(path string) string {
	for {
		parent := filepath.Dir(path)
		if _, err := b.fileOpsPolicy.Lstat(parent); parent == path || !errors.Is(err, fs.ErrNotExist) {
			return parent
		}
		path = parent
	}
}

func mergeFileOperationConflictSummaries(left *FileOperationConflictSummary, right *FileOperationConflictSummary) *FileOperationConflictSummary {
	if right == nil {
		return left
	}
	if left == nil {
		left = &FileOperationConflictSummary{Examples: []OperationIssue{}}
	}
	left.Overwriteable += right.Overwriteable
	left.SourceNewer += right.SourceNewer
	left.SourceNotNewer += right.SourceNotNewer
	left.OverwriteUnavailable += right.OverwriteUnavailable
	left.Incompatible += right.Incompatible
	left.Unreadable += right.Unreadable
	for _, example := range right.Examples {
		if len(left.Examples) < fileOperationConflictExampleLimit {
			left.Examples = append(left.Examples, example)
		} else {
			left.Omitted++
		}
	}
	left.Omitted += right.Omitted
	return left
}

func addNativeMoveTotals(totals *FileOperationTotals, info os.FileInfo) {
	if info.IsDir() {
		totals.Dirs++
		return
	}
	totals.Files++
	if info.Mode().IsRegular() {
		totals.Bytes += info.Size()
	}
}

func subtractNativeMoveTotals(totals *FileOperationTotals, info os.FileInfo) {
	if info.IsDir() {
		totals.Dirs--
		return
	}
	totals.Files--
	if info.Mode().IsRegular() {
		totals.Bytes -= info.Size()
	}
}

func addFileOperationTotals(target *FileOperationTotals, addition FileOperationTotals) {
	target.Files += addition.Files
	target.Dirs += addition.Dirs
	target.Bytes += addition.Bytes
}
