package fsbrowser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"

	"golang.org/x/text/unicode/norm"
)

const (
	remoteCopyTempAttempts       = 8
	remoteCopyTempCleanupTimeout = 5 * time.Second
)

var errRemoteSourceChanged = errors.New("Source changed after planning; it was left in place.")

var (
	errLocalCopyTargetOutsideRoot = errors.New("copy target is outside its selected destination")
	errLocalCopyTempNotSibling    = errors.New("staged copy path is not a distinct same-directory sibling")
)

// SFTP v3 attributes are only best-effort change evidence; they are not a
// portable file identity and cannot eliminate remote path races.
func validateRemotePlannedInfo(planned os.FileInfo, current os.FileInfo) error {
	if planned == nil || current == nil ||
		fileKindForMode(planned.Mode()) != fileKindForMode(current.Mode()) {
		return errRemoteSourceChanged
	}
	if planned.Mode().IsRegular() && planned.Size() != current.Size() {
		return errRemoteSourceChanged
	}
	if !planned.ModTime().Equal(current.ModTime()) {
		return errRemoteSourceChanged
	}
	return nil
}

// validateRemoteSourceKind is the relaxed check: the path still names an
// entry of the planned kind.
func validateRemoteSourceKind(planned os.FileInfo, current os.FileInfo) error {
	if planned == nil || current == nil ||
		fileKindForMode(planned.Mode()) != fileKindForMode(current.Mode()) {
		return errRemoteSourceChanged
	}
	return nil
}

// revalidateRemoteSourcePath is revalidateRemotePlannedPath in strict mode and
// a kind-only check otherwise.
func revalidateRemoteSourcePath(ctx context.Context, endpoint plannedCopyEndpoint, planned os.FileInfo, strict bool) error {
	if strict {
		return revalidateRemotePlannedPath(ctx, endpoint, planned)
	}
	current, err := endpoint.Session.Lstat(ctx, endpoint.RemotePath)
	if errors.Is(err, fs.ErrNotExist) {
		return errRemoteSourceChanged
	}
	if err != nil {
		return fmt.Errorf("revalidate SFTP source: %w", redactRemoteError(err))
	}
	return validateRemoteSourceKind(planned, current)
}

func revalidateRemotePlannedPath(ctx context.Context, endpoint plannedCopyEndpoint, planned os.FileInfo) error {
	current, err := endpoint.Session.Lstat(ctx, endpoint.RemotePath)
	if errors.Is(err, fs.ErrNotExist) {
		return errRemoteSourceChanged
	}
	if err != nil {
		return fmt.Errorf("revalidate SFTP source: %w", redactRemoteError(err))
	}
	return validateRemotePlannedInfo(planned, current)
}

func revalidateRemotePlannedSymlink(ctx context.Context, entry plannedLocalEntry) error {
	if err := revalidateRemotePlannedPath(ctx, entry.Source, entry.Info); err != nil {
		return err
	}
	target, err := entry.Source.Session.ReadLink(ctx, entry.Source.RemotePath)
	if err != nil {
		return fmt.Errorf("revalidate SFTP symlink: %w", redactRemoteError(err))
	}
	if target != entry.LinkTarget {
		return errRemoteSourceChanged
	}
	return nil
}

func revalidateRemoteRemovalEntry(ctx context.Context, entry plannedLocalEntry, directoryContentsRemoved bool) error {
	if directoryContentsRemoved && entry.Info.IsDir() {
		current, err := entry.Source.Session.Lstat(ctx, entry.Source.RemotePath)
		if errors.Is(err, fs.ErrNotExist) {
			return errRemoteSourceChanged
		}
		if err != nil {
			return fmt.Errorf("revalidate SFTP source: %w", redactRemoteError(err))
		}
		if fileKindForMode(entry.Info.Mode()) != fileKindForMode(current.Mode()) {
			return errRemoteSourceChanged
		}
		return nil
	}
	if entry.Kind == FileKindSymlink {
		return revalidateRemotePlannedSymlink(ctx, entry)
	}
	return revalidateRemotePlannedPath(ctx, entry.Source, entry.Info)
}

func (b *Browser) prepareSFTPMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	plan, err := b.buildSFTPMovePlan(ctx, request, session.provider)
	if err != nil {
		return err
	}
	if request.ConflictPolicy != FileConflictAsk {
		resolveSFTPMoveConflicts(plan, FileConflictResolution(request.ConflictPolicy), b.conflictTargetExists(ctx))
	}
	session.mu.Lock()
	session.sftpMovePlan = plan
	nativeOnly := len(plan.Roots) > 0
	for _, root := range plan.Roots {
		nativeOnly = nativeOnly && root.Native
	}
	if nativeOnly {
		session.snapshotValue.EffectiveWorkers = 1
	} else if session.snapshotValue.EffectiveWorkers > fileOperationSFTPWorkerLimit {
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
			resolveSFTPMoveConflicts(plan, resolution, b.conflictTargetExists(ctx))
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

func (b *Browser) buildSFTPMovePlan(ctx context.Context, request MoveOperationRequest, provider operationSourceProvider) (*sftpMovePlan, error) {
	if provider == nil {
		return nil, errors.New("move source selection is unavailable")
	}
	if provider.Summary().Capabilities.HasArchive {
		return nil, errors.New("archive Move is not supported")
	}
	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return errors.New("archive Move is not supported")
		}
		if _, _, err := decodeRemotePath(source.Path); err != nil {
			cleanPath, cleanErr := cleanAbsolutePath(source.Path)
			if cleanErr != nil {
				return fmt.Errorf("resolve move source: %w", cleanErr)
			}
			source.Path = cleanPath
		}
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

	target, targetDisplay, err := b.resolveCopyEndpoint(request.TargetPath)
	if err != nil {
		return nil, fmt.Errorf("resolve move target: %w", err)
	}
	plan := &sftpMovePlan{
		TargetDirectory: targetDisplay,
		TargetEndpoint:  target,
	}
	targetInfo, targetErr := b.copyEndpointLstat(ctx, target, targetDisplay)
	if request.TargetIsDirectory {
		switch {
		case targetErr == nil && !targetInfo.IsDir():
			return nil, fmt.Errorf("move target is not a directory: %s", targetDisplay)
		case targetErr == nil:
		case errors.Is(targetErr, fs.ErrNotExist):
			parent := copyEndpointDir(target, targetDisplay)
			if plan.TargetParents, err = b.planTargetParents(ctx, parent, copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))); err != nil {
				return nil, err
			}
			if !target.isRemote() {
				if err := b.checkCreateTargetFolder(plan.TargetParents, targetDisplay); err != nil {
					return nil, err
				}
			}
			plan.CreateTargetDirectory = true
		default:
			return nil, fmt.Errorf("inspect move target: %w", redactCopyEndpointError(target, targetErr))
		}
	} else {
		parent := copyEndpointDir(target, targetDisplay)
		if plan.TargetParents, err = b.planTargetParents(ctx, parent, copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))); err != nil {
			return nil, err
		}
	}

	rootTargets, err := operationRootTargets(sources, target, targetDisplay, request.TargetIsDirectory)
	if err != nil {
		return nil, err
	}
	sharedNames := sharedTargetNames(rootTargets)
	for rootID, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sourceEndpoint, sourceDisplay, err := b.resolveCopyEndpoint(source.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve move source: %w", err)
		}
		info, infoErr := b.copyEndpointLstat(ctx, sourceEndpoint, sourceDisplay)
		if infoErr != nil && (len(sources) == 1 || sourceInspectionFatal(ctx, sourceEndpoint, request.Behavior, infoErr)) {
			return nil, fmt.Errorf("inspect move source %s: %w", sourceDisplay, redactCopyEndpointError(sourceEndpoint, infoErr))
		}
		rootTarget, rootTargetDisplay := rootTargets[rootID].Target, rootTargets[rootID].TargetPath
		localFinalRoot, err := localFinalRootForTarget(target, targetDisplay, rootTarget, rootTargetDisplay, request.TargetIsDirectory)
		if err != nil {
			return nil, err
		}
		if infoErr != nil {
			// The root stays where it is and is reported by the copy executor.
			kind := FileKind(source.Kind)
			unreadable := plannedLocalEntry{
				RootID: rootID, SourcePath: sourceDisplay, TargetPath: rootTargetDisplay,
				Source: sourceEndpoint, Target: rootTarget,
				Kind: kind, Info: unreadableSourceInfo(path.Base(filepath.ToSlash(sourceDisplay)), kind),
			}
			copyPlan := &fileOperationPlan{
				TargetDirectory: targetDisplay, TargetEndpoint: target,
				UsesSFTP: sourceEndpoint.isRemote() || rootTarget.isRemote(),
			}
			copyPlan.addUnreadable(unreadable, unreadableSourceMessage(sourceEndpoint, infoErr))
			addFileOperationTotals(&plan.Totals, copyPlan.Totals)
			plan.Roots = append(plan.Roots, sftpMoveRoot{
				ID: rootID, SourcePath: sourceDisplay, TargetPath: rootTargetDisplay,
				Source: sourceEndpoint, Target: rootTarget, Info: unreadable.Info, CopyPlan: copyPlan,
			})
			continue
		}
		if copyEndpointsEqual(sourceEndpoint, sourceDisplay, rootTarget, rootTargetDisplay) {
			return nil, fmt.Errorf("move source and target are the same: %s", sourceDisplay)
		}
		if info.IsDir() && copyEndpointInside(rootTarget, rootTargetDisplay, sourceEndpoint, sourceDisplay) {
			return nil, fmt.Errorf("move target is inside source directory: %s", sourceDisplay)
		}

		sharedName := sharedNames[sameNameCandidateKey(rootTargets[rootID])]
		root := sftpMoveRoot{
			ID: rootID, SourcePath: sourceDisplay, TargetPath: rootTargetDisplay,
			Source: sourceEndpoint, Target: rootTarget, Info: info,
		}
		_, rootTargetErr := b.copyEndpointLstat(ctx, rootTarget, rootTargetDisplay)
		targetAbsent := errors.Is(rootTargetErr, fs.ErrNotExist)
		if rootTargetErr != nil && !targetAbsent {
			return nil, fmt.Errorf("inspect move target %s: %w", rootTargetDisplay, redactCopyEndpointError(rootTarget, rootTargetErr))
		}
		sameSession := sourceEndpoint.isRemote() && rootTarget.isRemote() && sourceEndpoint.Session == rootTarget.Session
		if sameSession && !targetAbsent {
			// The "existing target" may be the source under another spelling.
			// Replacing it would then replace the source with itself and the
			// source removal would delete the result.
			respelled, err := remoteRespelledSource(ctx, sourceEndpoint, rootTarget)
			if err != nil {
				return nil, fmt.Errorf("inspect move target %s: %w", rootTargetDisplay, redactRemoteError(err))
			}
			if sharedName {
				if err := b.refuseReplacingSource(ctx, sourceEndpoint, rootTarget); err != nil {
					return nil, err
				}
			}
			root.Respelled = respelled
		}
		if sameSession && (targetAbsent && !sharedName || root.Respelled) {
			root.Native = true
			addNativeMoveTotals(&plan.Totals, info)
		} else {
			if !sourceEndpoint.isRemote() && !rootTarget.isRemote() {
				policyTarget := rootTargetDisplay
				if plan.CreateTargetDirectory {
					policyTarget = targetDisplay
				}
				policyTarget = targetParentPolicyPath(plan.TargetParents, policyTarget)
				if err := b.fileOpsPolicy.CheckCopyEntry(sourceDisplay, policyTarget); err != nil {
					return nil, err
				}
			}
			copyPlan := &fileOperationPlan{
				TargetDirectory: targetDisplay,
				TargetEndpoint:  target,
				UsesSFTP:        sourceEndpoint.isRemote() || rootTarget.isRemote(),
			}
			// Entries of a merged directory within one session are renamed,
			// unless the all-or-nothing rule is asked for.
			if !request.Behavior.KeepPartiallyMovedRoots {
				copyPlan.nativeMove = func(entry plannedLocalEntry) bool {
					// Below a shared name another root may bring the same
					// folder, so only single files are renamed there.
					return entry.Source.isRemote() && entry.Target.isRemote() &&
						entry.Source.Session == entry.Target.Session &&
						(!sharedName || entry.Kind != FileKindDirectory)
				}
			}
			if localFinalRoot != "" {
				copyPlan.localFinalRoots = map[int]string{rootID: localFinalRoot}
			}
			copyRequest := moveCopyRequest(request)
			guard := newRemoteTraversalGuard(b.remoteTraversalLimits)
			if err := b.walkSFTPCopyEntry(ctx, copyRequest, copyPlan, guard, rootID, sourceEndpoint, sourceDisplay, rootTarget, rootTargetDisplay, info, 0, false, nil); err != nil {
				return nil, err
			}
			root.CopyPlan = copyPlan
			addFileOperationTotals(&plan.Totals, copyPlan.Totals)
		}
		plan.Roots = append(plan.Roots, root)
	}
	copyPlans := plan.copyPlans()
	if plan.ConflictSummary, err = b.finishConflictPlans(ctx, copyPlans...); err != nil {
		return nil, err
	}
	countUnreadableInto(plan.ConflictSummary, copyPlans...)
	return plan, nil
}

func resolveSFTPMoveConflicts(plan *sftpMovePlan, resolution FileConflictResolution, exists conflictTargetExists) {
	// Every root's own target is spoken for, renamed whole or not.
	for _, root := range plan.Roots {
		exists.reserve(root.Target, root.TargetPath)
	}
	applyConflictPolicies(FileConflictPolicy(resolution), exists, plan.copyPlans()...)
	plan.ConflictSummary = nil
}

func (plan *sftpMovePlan) copyPlans() []*fileOperationPlan {
	var plans []*fileOperationPlan
	for _, root := range plan.Roots {
		if root.CopyPlan != nil {
			plans = append(plans, root.CopyPlan)
		}
	}
	return plans
}

func (b *Browser) executeSFTPMove(ctx context.Context, session *fileOperationSession, request MoveOperationRequest) error {
	session.mu.Lock()
	plan := session.sftpMovePlan
	session.mu.Unlock()
	if plan == nil {
		return errors.New("SFTP move plan is unavailable")
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	if err := b.createTargetParents(ctx, session, plan.TargetParents, ops); err != nil {
		return err
	}
	if plan.CreateTargetDirectory {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if err := validateSFTPMoveTargetDirectory(plan); err != nil {
			return err
		}
		if err := b.copyEndpointMkdir(ctx, plan.TargetEndpoint, plan.TargetDirectory, directoryPopulationMode(0), ops); err != nil {
			return fmt.Errorf("create move target directory: %w", redactCopyEndpointError(plan.TargetEndpoint, err))
		}
	}
	blockedSessions := make(map[*remoteSession]struct{})
	// Roots of different batches can share a folder.
	rootPlans := make([]*fileOperationPlan, len(plan.Roots))
	for index, root := range plan.Roots {
		rootPlans[index] = root.CopyPlan
	}
	shared := newSharedFolders(rootPlans)
	defer b.finishSharedFolders(ctx, session, shared)
	for rootIndex := 0; rootIndex < len(plan.Roots); rootIndex++ {
		root := plan.Roots[rootIndex]
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if sftpMoveRootTouchesBlockedSession(root, blockedSessions) {
			session.recordSFTPMoveRootUnscheduled(root)
			continue
		}
		if root.Native {
			session.update(func(snapshot *FileOperationSnapshot) {
				snapshot.Phase = FileOperationPhaseRemovingSources
				snapshot.Workers = []FileOperationWorkerSnapshot{{
					Index: 1, SourcePath: root.SourcePath, TargetPath: root.TargetPath,
				}}
			})
			if err := revalidateRemoteSourcePath(ctx, root.Source, root.Info, session.behavior.StrictSourceChecks); err != nil {
				session.recordSFTPMoveRootFailure(root, err, OperationFailureStageRename)
				if !root.Source.Session.filesystemAvailable() || operationFailureIsSFTPReconnectable(err) {
					blockedSessions[root.Source.Session] = struct{}{}
					session.addSFTPMoveUnscheduledIssue(plan.Roots[rootIndex+1:], root.Source.Session)
				}
				continue
			}
			rename := root.Source.Session.RenameNoReplace
			if root.Respelled && root.Source.Session.SupportsPosixRename() {
				// The target name resolves to the source itself, so plain
				// rename refuses; nothing else is replaced.
				rename = root.Source.Session.RenameReplace
			}
			if err := rename(ctx, root.Source.RemotePath, root.Target.RemotePath); err != nil {
				session.recordSFTPMoveRootFailure(root, redactRemoteError(err), OperationFailureStageRename)
				if !root.Source.Session.filesystemAvailable() || operationFailureIsSFTPReconnectable(err) {
					blockedSessions[root.Source.Session] = struct{}{}
					session.addSFTPMoveUnscheduledIssue(plan.Roots[rootIndex+1:], root.Source.Session)
				}
				continue
			}
			session.update(func(snapshot *FileOperationSnapshot) {
				if root.Info.IsDir() {
					snapshot.Progress.CompletedDirs++
				} else {
					snapshot.Progress.CompletedFiles++
					if root.Info.Mode().IsRegular() {
						snapshot.Progress.CompletedBytes += root.Info.Size()
						snapshot.Progress.VerifiedBytes += session.nativeMoveVerifiedBytes(root.Info.Size())
					}
				}
			})
			continue
		}
		if root.CopyPlan == nil {
			session.recordSFTPMoveRootFailure(root, errors.New("copy-delete plan is unavailable"), OperationFailureStagePrepare)
			continue
		}
		// Adjacent copy-backed roots sharing endpoints use one transfer pool.
		// Keep provider boundaries so an unavailable session does not stop work
		// against an unrelated session later in the selection.
		batchEnd := rootIndex + 1
		batch := &fileOperationPlan{}
		appendMoveCopyPlan(batch, root.CopyPlan)
		for batchEnd < len(plan.Roots) {
			next := plan.Roots[batchEnd]
			if next.Native || next.CopyPlan == nil ||
				next.Source.Session != root.Source.Session || next.Target.Session != root.Target.Session {
				break
			}
			appendMoveCopyPlan(batch, next.CopyPlan)
			batchEnd++
		}
		batch.finishLater = func(entry plannedLocalEntry) bool { return shared.hold(batch, entry, batchEnd) }
		session.beginMoveCopyProgress()
		providerUnavailable, err := b.executeSFTPCopyTransfers(ctx, session, moveCopyRequest(request), batch)
		if err != nil {
			session.endMoveCopyProgress()
			return err
		}
		for _, batchRoot := range plan.Roots[rootIndex:batchEnd] {
			if !session.moveCopyRootComplete(batchRoot.ID, batchRoot.CopyPlan) {
				for _, remoteSession := range sftpMoveUnavailableSessions(batchRoot, providerUnavailable) {
					if _, exists := blockedSessions[remoteSession]; exists {
						continue
					}
					blockedSessions[remoteSession] = struct{}{}
					session.addSFTPMoveUnscheduledIssue(plan.Roots[batchEnd:], remoteSession)
				}
				if session.behavior.KeepPartiallyMovedRoots || sftpMoveRootTouchesBlockedSession(batchRoot, blockedSessions) {
					continue
				}
			}
			if err := session.checkpoint(ctx); err != nil {
				session.endMoveCopyProgress()
				return err
			}
			session.update(func(snapshot *FileOperationSnapshot) {
				snapshot.Phase = FileOperationPhaseRemovingSources
			})
			if !session.behavior.KeepPartiallyMovedRoots {
				left, folderKept, err := b.removeTransferredMoveSources(ctx, session, batchRoot.CopyPlan)
				if ctx.Err() != nil {
					session.endMoveCopyProgress()
					return ctx.Err()
				}
				session.addMoveSourcesLeftIssue(batchRoot.SourcePath, batchRoot.TargetPath, batchRoot.CopyPlan, left, folderKept, err)
				continue
			}
			if err := b.removeSFTPMoveSourcePlan(ctx, session, batchRoot.CopyPlan); err != nil {
				if ctx.Err() != nil {
					session.endMoveCopyProgress()
					return ctx.Err()
				}
				message := "Destination was copied, but the source could not be removed. Both source and destination may remain: " + err.Error()
				if errors.Is(err, errLocalSourceChanged) || errors.Is(err, errRemoteSourceChanged) {
					message = "Copy completed, but source removal stopped because the source changed after planning. The destination and remaining source were retained."
				}
				session.addError(OperationIssue{
					Path: batchRoot.SourcePath, Target: batchRoot.TargetPath,
					Message: message,
					Stage:   OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
				})
			}
		}
		session.endMoveCopyProgress()
		rootIndex = batchEnd - 1
	}
	return nil
}

func sftpMoveRootTouchesBlockedSession(root sftpMoveRoot, blocked map[*remoteSession]struct{}) bool {
	if root.Source.isRemote() {
		if _, exists := blocked[root.Source.Session]; exists {
			return true
		}
	}
	if root.Target.isRemote() {
		_, exists := blocked[root.Target.Session]
		return exists
	}
	return false
}

// providerUnavailable is the copy leaves' own verdict for the batch; it is not
// re-derived from issue text, which may contain unrelated local path names.
func sftpMoveUnavailableSessions(root sftpMoveRoot, providerUnavailable bool) []*remoteSession {
	candidates := make([]*remoteSession, 0, 2)
	if root.Source.isRemote() && !root.Source.Session.filesystemAvailable() {
		candidates = append(candidates, root.Source.Session)
	}
	if root.Target.isRemote() && !root.Target.Session.filesystemAvailable() && root.Target.Session != root.Source.Session {
		candidates = append(candidates, root.Target.Session)
	}
	if providerUnavailable {
		if root.Source.isRemote() && !slices.Contains(candidates, root.Source.Session) {
			candidates = append(candidates, root.Source.Session)
		}
		if root.Target.isRemote() && !slices.Contains(candidates, root.Target.Session) {
			candidates = append(candidates, root.Target.Session)
		}
	}
	return candidates
}

func (session *fileOperationSession) addSFTPMoveUnscheduledIssue(roots []sftpMoveRoot, blocked *remoteSession) {
	count := 0
	for _, root := range roots {
		if root.Source.Session == blocked || root.Target.Session == blocked {
			count++
		}
	}
	if count > 0 {
		session.addIssue(OperationIssue{
			Message: fmt.Sprintf("%d remaining SFTP move roots were not scheduled after the session became unavailable.", count),
			Stage:   OperationFailureStageWriteTarget, Severity: OperationFailureSeverityError,
		})
	}
}

func (session *fileOperationSession) recordSFTPMoveRootUnscheduled(root sftpMoveRoot) {
	session.update(func(snapshot *FileOperationSnapshot) {
		if root.Info != nil && root.Info.IsDir() {
			snapshot.Progress.FailedDirs++
		} else {
			snapshot.Progress.FailedFiles++
		}
	})
}

func (b *Browser) removeSFTPMoveSourcePlan(ctx context.Context, session *fileOperationSession, plan *fileOperationPlan) error {
	ops := operationFileOps{policy: b.fileOpsPolicy}
	sourceChanged := func(entry plannedLocalEntry) error {
		if entry.Source.isRemote() {
			return errRemoteSourceChanged
		}
		return errLocalSourceChanged
	}
	for index, entry := range append(append([]plannedLocalEntry{}, plan.Directories...), plan.Transfers...) {
		if index >= len(plan.Directories) {
			if session.movedByRename(entry) {
				continue
			}
			// A leaf must still be what was read; no setting relaxes that.
			transferred, ok := session.transferredEntry(entry)
			if !ok {
				return sourceChanged(entry)
			}
			entry = transferred
		}
		if entry.Source.isRemote() {
			if err := session.checkpoint(ctx); err != nil {
				return err
			}
			if err := revalidateRemoteRemovalEntry(ctx, entry, false); err != nil {
				return err
			}
		} else {
			if err := revalidateLocalMoveRemovalEntry(ops, entry, false); err != nil {
				return err
			}
			if err := refuseLockedMoveSource(ops, entry); err != nil {
				return err
			}
		}
	}
	for _, entry := range plan.Transfers {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if session.movedByRename(entry) {
			continue
		}
		entry, transferred := session.transferredEntry(entry)
		if !transferred {
			return sourceChanged(entry)
		}
		var err error
		if entry.Source.isRemote() {
			err = revalidateRemoteRemovalEntry(ctx, entry, false)
			if err == nil {
				err = entry.Source.Session.Remove(ctx, entry.Source.RemotePath)
				err = redactCopyEndpointError(entry.Source, err)
			}
		} else {
			if err := revalidateLocalMoveRemovalEntry(ops, entry, false); err != nil {
				return err
			}
			err = ops.remove(entry.SourcePath)
		}
		if err != nil {
			return fmt.Errorf("remove source %s: %w", entry.SourcePath, err)
		}
	}
	for index := len(plan.Directories) - 1; index >= 0; index-- {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		entry := plan.Directories[index]
		var err error
		if entry.Source.isRemote() {
			err = revalidateRemoteRemovalEntry(ctx, entry, true)
			if err == nil {
				err = entry.Source.Session.RemoveDirectory(ctx, entry.Source.RemotePath)
				err = redactCopyEndpointError(entry.Source, err)
			}
		} else {
			if err := revalidateLocalMoveRemovalEntry(ops, entry, true); err != nil {
				return err
			}
			err = ops.remove(entry.SourcePath)
		}
		if err != nil {
			return fmt.Errorf("remove source directory %s: %w", entry.SourcePath, err)
		}
	}
	return nil
}

func (session *fileOperationSession) recordSFTPMoveRootFailure(root sftpMoveRoot, err error, stage OperationFailureStage) {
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

func (b *Browser) buildSFTPCopyPlan(ctx context.Context, request CopyOperationRequest, provider operationSourceProvider) (*fileOperationPlan, error) {
	if provider == nil {
		return nil, errors.New("copy source selection is unavailable")
	}

	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			sources = append(sources, source)
			return nil
		}
		if _, _, err := decodeRemotePath(source.Path); err != nil {
			cleanPath, cleanErr := cleanAbsolutePath(source.Path)
			if cleanErr != nil {
				return fmt.Errorf("resolve copy source: %w", cleanErr)
			}
			source.Path = cleanPath
		}
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("copy source selection is empty")
	}
	if len(sources) > 1 && !request.TargetIsDirectory {
		return nil, errors.New("multiple copy sources require Into folder target mode")
	}

	target, targetDisplay, err := b.resolveCopyEndpoint(request.TargetPath)
	if err != nil {
		return nil, fmt.Errorf("resolve copy target: %w", err)
	}
	plan := &fileOperationPlan{
		TargetDirectory: targetDisplay,
		TargetEndpoint:  target,
		UsesSFTP:        target.isRemote(),
	}
	targetInfo, targetErr := b.copyEndpointLstat(ctx, target, targetDisplay)
	if request.TargetIsDirectory {
		switch {
		case targetErr == nil && !targetInfo.IsDir():
			return nil, fmt.Errorf("copy target is not a directory: %s", targetDisplay)
		case targetErr == nil:
		case errors.Is(targetErr, fs.ErrNotExist):
			parent := copyEndpointDir(target, targetDisplay)
			if plan.TargetParents, err = b.planTargetParents(ctx, parent, copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))); err != nil {
				return nil, err
			}
			if !target.isRemote() {
				if err := b.checkCreateTargetFolder(plan.TargetParents, targetDisplay); err != nil {
					return nil, err
				}
			}
			plan.CreateTargetDirectory = true
		default:
			return nil, fmt.Errorf("inspect copy target: %w", redactCopyEndpointError(target, targetErr))
		}
	} else {
		parent := copyEndpointDir(target, targetDisplay)
		if plan.TargetParents, err = b.planTargetParents(ctx, parent, copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))); err != nil {
			return nil, err
		}
	}

	rootTargets, err := operationRootTargets(sources, target, targetDisplay, request.TargetIsDirectory)
	if err != nil {
		return nil, err
	}
	sharedNames := sharedTargetNames(rootTargets)
	for rootID, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rootTarget, rootTargetDisplay := rootTargets[rootID].Target, rootTargets[rootID].TargetPath
		if err := setLocalFinalRoot(plan, rootID, target, targetDisplay, rootTarget, rootTargetDisplay, request.TargetIsDirectory); err != nil {
			return nil, err
		}
		if _, archive := parseArchiveVirtualPath(source.Path); archive {
			if err := b.walkArchiveCopyRoot(ctx, request, plan, rootID, source, rootTarget, rootTargetDisplay); err != nil {
				if len(sources) > 1 && errors.Is(err, errArchiveCopySourceClosed) {
					sourceLeaf, err := operationCopySourceLeaf(source)
					if err != nil {
						return nil, err
					}
					kind := FileKind(source.Kind)
					if kind == "" {
						kind = FileKindRegular
					}
					info := archiveBrowseFileInfo{
						name: sourceLeaf,
						mode: fileModeForKind(kind),
					}
					entry := plannedLocalEntry{
						RootID: rootID, SourcePath: source.Path, ArchiveSourcePath: source.Path,
						TargetPath: rootTargetDisplay, Target: rootTarget,
						Kind: kind, Info: info, Action: plannedSourceUnavailable,
					}
					if err := validateLocalFinalPath(plan, entry); err != nil {
						return nil, err
					}
					plan.Transfers = append(plan.Transfers, entry)
					if kind == FileKindDirectory {
						plan.Totals.Dirs++
					} else {
						plan.Totals.Files++
					}
					plan.UsesArchive = true
					continue
				}
				return nil, err
			}
			continue
		}
		sourceEndpoint, sourceDisplay, err := b.resolveCopyEndpoint(source.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve copy source: %w", err)
		}
		plan.UsesSFTP = plan.UsesSFTP || sourceEndpoint.isRemote()
		info, err := b.copyEndpointLstat(ctx, sourceEndpoint, sourceDisplay)
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, sourceEndpoint, request.Behavior, err) {
				return nil, fmt.Errorf("inspect copy source %s: %w", sourceDisplay, redactCopyEndpointError(sourceEndpoint, err))
			}
			kind := FileKind(source.Kind)
			plan.addUnreadable(plannedLocalEntry{
				RootID: rootID, SourcePath: sourceDisplay, TargetPath: rootTargetDisplay,
				Source: sourceEndpoint, Target: rootTarget,
				Kind: kind, Info: unreadableSourceInfo(path.Base(filepath.ToSlash(sourceDisplay)), kind),
			}, unreadableSourceMessage(sourceEndpoint, err))
			continue
		}
		if copyEndpointsEqual(sourceEndpoint, sourceDisplay, rootTarget, rootTargetDisplay) {
			return nil, fmt.Errorf("copy source and target are the same: %s", sourceDisplay)
		}
		if sharedNames[sameNameCandidateKey(rootTargets[rootID])] {
			if err := b.refuseReplacingSource(ctx, sourceEndpoint, rootTarget); err != nil {
				return nil, err
			}
		}
		if info.IsDir() && copyEndpointInside(rootTarget, rootTargetDisplay, sourceEndpoint, sourceDisplay) {
			return nil, fmt.Errorf("copy target is inside source directory: %s", sourceDisplay)
		}
		if !sourceEndpoint.isRemote() && !target.isRemote() {
			policyTarget := rootTargetDisplay
			if plan.CreateTargetDirectory {
				policyTarget = targetDisplay
			}
			policyTarget = targetParentPolicyPath(plan.TargetParents, policyTarget)
			if err := b.fileOpsPolicy.CheckCopyEntry(sourceDisplay, policyTarget); err != nil {
				return nil, err
			}
		}
		guard := newRemoteTraversalGuard(b.remoteTraversalLimits)
		if err := b.walkSFTPCopyEntry(ctx, request, plan, guard, rootID, sourceEndpoint, sourceDisplay, rootTarget, rootTargetDisplay, info, 0, false, nil); err != nil {
			return nil, err
		}
	}

	if _, err := b.finishConflictPlans(ctx, plan); err != nil {
		return nil, err
	}
	applyConflictPolicies(request.ConflictPolicy, b.conflictTargetExists(ctx), plan)
	return plan, nil
}

func (b *Browser) walkSFTPCopyEntry(ctx context.Context, request CopyOperationRequest, plan *fileOperationPlan, guard *remoteTraversalGuard, rootID int, source plannedCopyEndpoint, sourceDisplay string, target plannedCopyEndpoint, targetDisplay string, info os.FileInfo, depth int, parentIncompatible bool, targetListing *remoteTargetListing) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.SkipMacOSClutter && b.shouldSkipCopyClutter(ctx, source, sourceDisplay, info) {
		return nil
	}
	entry := plannedLocalEntry{
		RootID: rootID, SourcePath: sourceDisplay, TargetPath: targetDisplay,
		Source: source, Target: target, Kind: fileKindForMode(info.Mode()), Info: info, Depth: depth,
	}
	if err := validateLocalFinalPath(plan, entry); err != nil {
		return err
	}
	if entry.Kind == FileKindSymlink {
		var err error
		if source.isRemote() {
			entry.LinkTarget, err = source.Session.ReadLink(ctx, source.RemotePath)
		} else {
			entry.LinkTarget, err = b.fileOpsPolicy.Readlink(sourceDisplay)
		}
		if err != nil {
			if sourceInspectionFatal(ctx, source, request.Behavior, err) {
				return fmt.Errorf("read copy source symlink %s: %w", sourceDisplay, redactCopyEndpointError(source, err))
			}
			plan.addUnreadable(entry, unreadableSourceMessage(source, err))
			return nil
		}
	}
	if parentIncompatible {
		entry.Action = plannedSkipIncompatible
	} else if err := b.classifyCopyTarget(ctx, &entry, targetListing); err != nil {
		return err
	} else if plan.addNativeMove(entry) {
		return nil
	}

	switch entry.Kind {
	case FileKindDirectory:
		if source.isRemote() {
			if err := guard.Enter(source.RemotePath, depth); err != nil {
				return err
			}
		}
		children, err := b.copyEndpointReadDir(ctx, source, sourceDisplay, info)
		if err != nil {
			if sourceInspectionFatal(ctx, source, request.Behavior, err) {
				return fmt.Errorf("list copy source directory %s: %w", sourceDisplay, redactCopyEndpointError(source, err))
			}
			plan.addUnreadable(entry, unreadableSourceMessage(source, err))
			return nil
		}
		plan.Directories = append(plan.Directories, entry)
		plan.Totals.Dirs++
		sort.SliceStable(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
		var childTargets *remoteTargetListing
		if len(children) > 1 {
			// One child costs one request either way.
			childTargets = b.listRemoteCopyTarget(ctx, entry)
		}
		for _, child := range children {
			var childSource plannedCopyEndpoint
			if source.isRemote() {
				childSource, err = copyEndpointProviderChild(source, child.Name())
				if err != nil {
					return err
				}
			} else {
				childSource = copyEndpointJoin(source, child.Name())
			}
			childSourceDisplay := copyEndpointDisplay(childSource, copyDisplayJoin(sourceDisplay, child.Name()))
			// A remote listing already describes the child; only a directory
			// is inspected again, so a server that follows links in listings
			// cannot lead the walk through one.
			childInfo, childInfoErr := child, error(nil)
			if !source.isRemote() || child.IsDir() {
				childInfo, childInfoErr = b.copyEndpointLstat(ctx, childSource, childSourceDisplay)
			}
			if childInfoErr != nil && sourceInspectionFatal(ctx, childSource, request.Behavior, childInfoErr) {
				return fmt.Errorf("inspect copy source %s: %w", childSourceDisplay, redactCopyEndpointError(childSource, childInfoErr))
			}
			var childTarget plannedCopyEndpoint
			if target.isRemote() {
				childTarget, err = copyEndpointProviderChild(target, child.Name())
				if err != nil {
					return err
				}
			} else {
				childTarget = copyEndpointJoin(target, child.Name())
			}
			childTargetDisplay := copyEndpointDisplay(childTarget, copyDisplayJoin(targetDisplay, child.Name()))
			if childInfoErr != nil {
				kind := fileKindForMode(child.Mode())
				plan.addUnreadable(plannedLocalEntry{
					RootID: rootID, SourcePath: childSourceDisplay, TargetPath: childTargetDisplay,
					Source: childSource, Target: childTarget,
					Kind: kind, Info: unreadableSourceInfo(child.Name(), kind), Depth: depth + 1,
				}, unreadableSourceMessage(childSource, childInfoErr))
				continue
			}
			if err := b.walkSFTPCopyEntry(ctx, request, plan, guard, rootID, childSource, childSourceDisplay, childTarget, childTargetDisplay, childInfo, depth+1, entry.Action == plannedSkipIncompatible, childTargets); err != nil {
				return err
			}
		}
	case FileKindRegular, FileKindSymlink:
		plan.Transfers = append(plan.Transfers, entry)
		plan.Totals.Files++
		if entry.Kind == FileKindRegular {
			plan.Totals.Bytes += info.Size()
		}
	default:
		plan.Totals.Files++
		plan.Transfers = append(plan.Transfers, entry)
	}
	return nil
}

// operationRootTargets returns the target of every source of a Copy or Move.
func operationRootTargets(sources []CopySource, target plannedCopyEndpoint, targetDisplay string, intoFolder bool) ([]plannedLocalEntry, error) {
	targets := make([]plannedLocalEntry, len(sources))
	for index, source := range sources {
		targets[index].Target, targets[index].TargetPath = target, targetDisplay
		if intoFolder {
			leaf, err := operationCopySourceLeaf(source)
			if err != nil {
				return nil, err
			}
			targets[index].Target = copyEndpointJoin(target, leaf)
			targets[index].TargetPath = copyEndpointDisplay(targets[index].Target, copyDisplayJoin(targetDisplay, leaf))
		}
	}
	return targets, nil
}

// refuseReplacingSource fails when a source that shares its target name is
// itself that target under another spelling: another source would replace it.
func (b *Browser) refuseReplacingSource(ctx context.Context, source plannedCopyEndpoint, target plannedCopyEndpoint) error {
	if !source.isRemote() || source.Session != target.Session ||
		remoteNameFold(source.RemotePath) != remoteNameFold(target.RemotePath) {
		return nil
	}
	if _, err := target.Session.Lstat(ctx, target.RemotePath); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if !b.sameNameTargets(ctx, map[string]sameNameListing{}, nil, plannedLocalEntry{Target: source}, plannedLocalEntry{Target: target}) {
		return nil
	}
	return fmt.Errorf("another selected item would replace the source %s", source.RemotePath)
}

// remoteNameFold maps names a case- or normalization-insensitive server may
// treat as one to the same key.
func remoteNameFold(name string) string {
	return strings.ToLower(norm.NFC.String(name))
}

func remoteNameIsASCII(name string) bool {
	for index := 0; index < len(name); index++ {
		if name[index] >= 0x80 {
			return false
		}
	}
	return true
}

// remoteRespelledSource reports whether target is source under another
// spelling: both in one directory, names equal when folded, and the directory
// lists only one of them.
func remoteRespelledSource(ctx context.Context, source plannedCopyEndpoint, target plannedCopyEndpoint) (bool, error) {
	sourceName, targetName := path.Base(source.RemotePath), path.Base(target.RemotePath)
	if path.Dir(source.RemotePath) != path.Dir(target.RemotePath) || sourceName == targetName ||
		remoteNameFold(sourceName) != remoteNameFold(targetName) {
		return false, nil
	}
	children, err := source.Session.ReadDir(ctx, path.Dir(source.RemotePath))
	if err != nil {
		return false, err
	}
	listed := 0
	for _, child := range children {
		if child.Name() == sourceName || child.Name() == targetName {
			listed++
		}
	}
	return listed < 2, nil
}

// remoteTargetListing is one existing SFTP target directory, read once so
// its children need no request each.
type remoteTargetListing struct {
	byName map[string]os.FileInfo
	folded map[string]struct{}
}

// listRemoteCopyTarget returns nil when the children must be inspected one by
// one: a local target, or a listing that failed.
func (b *Browser) listRemoteCopyTarget(ctx context.Context, directory plannedLocalEntry) *remoteTargetListing {
	if !directory.Target.isRemote() || directory.Action != plannedTransfer {
		return nil
	}
	listing := &remoteTargetListing{byName: map[string]os.FileInfo{}, folded: map[string]struct{}{}}
	if directory.TargetAbsent {
		return listing
	}
	children, err := directory.Target.Session.ReadDir(ctx, directory.Target.RemotePath)
	if err != nil {
		return nil
	}
	for _, child := range children {
		listing.byName[child.Name()] = child
		listing.folded[remoteNameFold(child.Name())] = struct{}{}
	}
	return listing
}

// lookup reports what the listing knows about a child: its attributes, or
// that it is absent. Unknown cases are a directory (a server may follow links
// in listings), a name that differs only in case or normalization from a
// listed one, and any absent non-ASCII name (the server may fold names in
// ways this side cannot predict).
func (listing *remoteTargetListing) lookup(name string) (info os.FileInfo, known bool) {
	if listing == nil {
		return nil, false
	}
	if listed, ok := listing.byName[name]; ok {
		return listed, !listed.IsDir()
	}
	_, folded := listing.folded[remoteNameFold(name)]
	return nil, !folded && remoteNameIsASCII(name)
}

func (b *Browser) classifyCopyTarget(ctx context.Context, entry *plannedLocalEntry, listing *remoteTargetListing) error {
	var info os.FileInfo
	var err error
	if listed, known := listing.lookup(path.Base(entry.Target.RemotePath)); known && entry.Target.isRemote() {
		if info = listed; info == nil {
			err = fs.ErrNotExist
		}
	} else {
		info, err = b.copyEndpointLstat(ctx, entry.Target, entry.TargetPath)
	}
	if errors.Is(err, fs.ErrNotExist) {
		entry.Action = plannedTransfer
		entry.TargetAbsent = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect copy target %s: %w", entry.TargetPath, redactCopyEndpointError(entry.Target, err))
	}
	entry.TargetInfo = info
	targetKind := fileKindForMode(info.Mode())
	if entry.Kind == FileKindDirectory && targetKind == FileKindDirectory {
		entry.Action = plannedTransfer
		return nil
	}
	if entry.Kind == FileKindDirectory || targetKind == FileKindDirectory ||
		(targetKind != FileKindRegular && targetKind != FileKindSymlink) {
		entry.Action = plannedSkipIncompatible
		return nil
	}
	if entry.Target.isRemote() && !entry.Target.Session.SupportsPosixRename() {
		if entry.Target.Session.replaceViaBackupByDefault() {
			entry.Action, entry.ViaBackup = plannedOverwrite, true
			return nil
		}
		entry.Action = plannedSkipOverwriteUnavailable
		return nil
	}
	entry.Action = plannedOverwrite
	return nil
}

func (b *Browser) resolveCopyEndpoint(value string) (plannedCopyEndpoint, string, error) {
	if sessionID, remotePath, err := decodeRemotePath(value); err == nil {
		session, ok := b.remoteSession(sessionID)
		if !ok {
			return plannedCopyEndpoint{}, "", fmt.Errorf("remote session is not open")
		}
		endpoint := plannedCopyEndpoint{Session: session, RemotePath: remotePath}
		return endpoint, encodeRemotePath(sessionID, remotePath), nil
	}
	cleanPath, err := cleanAbsolutePath(value)
	if err != nil {
		return plannedCopyEndpoint{}, "", err
	}
	return plannedCopyEndpoint{}, cleanPath, nil
}

func (b *Browser) copyEndpointLstat(ctx context.Context, endpoint plannedCopyEndpoint, display string) (os.FileInfo, error) {
	if endpoint.isRemote() {
		return endpoint.Session.Lstat(ctx, endpoint.RemotePath)
	}
	return b.fileOpsPolicy.Lstat(display)
}

func (b *Browser) copyEndpointStat(ctx context.Context, endpoint plannedCopyEndpoint, display string) (os.FileInfo, error) {
	if endpoint.isRemote() {
		return endpoint.Session.Stat(ctx, endpoint.RemotePath)
	}
	return b.fileOpsPolicy.Stat(display)
}

func (b *Browser) copyEndpointReadDir(ctx context.Context, endpoint plannedCopyEndpoint, display string, info os.FileInfo) ([]os.FileInfo, error) {
	if endpoint.isRemote() {
		return endpoint.Session.ReadDir(ctx, endpoint.RemotePath)
	}
	entries, err := b.fileOpsPolicy.ReadDirIdentity(display, info)
	if err != nil {
		return nil, err
	}
	infos := make([]os.FileInfo, 0, len(entries))
	for _, entry := range entries {
		childInfo, err := b.fileOpsPolicy.Lstat(filepath.Join(display, entry.Name()))
		if err != nil {
			// Keep the name; the caller inspects each child again and decides
			// what an unreadable one means.
			childInfo = unreadableSourceInfo(entry.Name(), fileKindForMode(entry.Type()))
		}
		infos = append(infos, childInfo)
	}
	return infos, nil
}

func (b *Browser) shouldSkipCopyClutter(ctx context.Context, endpoint plannedCopyEndpoint, display string, info os.FileInfo) bool {
	if !endpoint.isRemote() {
		return ShouldSkipMacOSClutter(display, info, b.readClutterHeader)
	}
	return ShouldSkipMacOSClutter(endpoint.RemotePath, info, func(_ string, length int) ([]byte, error) {
		reader, err := endpoint.Session.Open(ctx, endpoint.RemotePath)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		buffer := make([]byte, length)
		count, err := io.ReadFull(reader, buffer)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = nil
		}
		return buffer[:count], err
	})
}

// collapseCopySources drops repeated sources and those inside another selected
// one. The order of the rest is kept.
func collapseCopySources(sources []CopySource) []CopySource {
	identities := make([]operationSourcePathIdentity, len(sources))
	selected := make(map[string]struct{}, len(sources))
	for index, source := range sources {
		identities[index] = operationSourceIdentityForPath(source.Path)
		selected[identities[index].key()] = struct{}{}
	}
	result := make([]CopySource, 0, len(sources))
	seen := make(map[string]struct{}, len(sources))
	for index, source := range sources {
		key := identities[index].key()
		if _, repeated := seen[key]; repeated || insideSelectedSource(identities[index], selected) {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, source)
	}
	return result
}

func insideSelectedSource(identity operationSourcePathIdentity, selected map[string]struct{}) bool {
	if !identity.hierarchical {
		return false
	}
	parentOf := filepath.Dir
	if identity.posix {
		parentOf = path.Dir
	}
	for {
		parent := parentOf(identity.cleanPath)
		// "." is the root of an archive, which does not count as a folder
		// around the entries selected next to it.
		if parent == identity.cleanPath || parent == "." {
			return false
		}
		identity.cleanPath = parent
		if _, found := selected[identity.key()]; found {
			return true
		}
	}
}

func remotePathInside(candidate string, directory string) bool {
	candidate = path.Clean(candidate)
	directory = path.Clean(directory)
	if directory == "/" {
		return candidate != "/" && strings.HasPrefix(candidate, "/")
	}
	return strings.HasPrefix(candidate, strings.TrimSuffix(directory, "/")+"/")
}

func copyEndpointJoin(endpoint plannedCopyEndpoint, name string) plannedCopyEndpoint {
	if endpoint.isRemote() {
		endpoint.RemotePath = path.Join(endpoint.RemotePath, name)
	}
	return endpoint
}

func copyEndpointProviderChild(endpoint plannedCopyEndpoint, name string) (plannedCopyEndpoint, error) {
	child, err := remoteProviderChild(endpoint.RemotePath, name)
	if err != nil {
		return plannedCopyEndpoint{}, err
	}
	endpoint.RemotePath = child
	return endpoint, nil
}

func copyEndpointDir(endpoint plannedCopyEndpoint, display string) plannedCopyEndpoint {
	if endpoint.isRemote() {
		endpoint.RemotePath = path.Dir(endpoint.RemotePath)
	}
	return endpoint
}

func copyEndpointDisplay(endpoint plannedCopyEndpoint, localDisplay string) string {
	if endpoint.isRemote() {
		return encodeRemotePath(endpoint.Session.info.SessionID, endpoint.RemotePath)
	}
	return localDisplay
}

func copyDisplayJoin(display string, name string) string {
	if sessionID, remotePath, err := decodeRemotePath(display); err == nil {
		return encodeRemotePath(sessionID, path.Join(remotePath, name))
	}
	return filepath.Join(display, name)
}

func copyDisplayDir(display string) string {
	if sessionID, remotePath, err := decodeRemotePath(display); err == nil {
		return encodeRemotePath(sessionID, path.Dir(remotePath))
	}
	return filepath.Dir(display)
}

func copyEndpointKey(endpoint plannedCopyEndpoint, display string) string {
	if endpoint.isRemote() {
		return "remote:" + endpoint.Session.info.SessionID + "\x00" + path.Clean(endpoint.RemotePath)
	}
	return "local\x00" + filepath.Clean(display)
}

func copyEndpointsEqual(left plannedCopyEndpoint, leftDisplay string, right plannedCopyEndpoint, rightDisplay string) bool {
	return copyEndpointKey(left, leftDisplay) == copyEndpointKey(right, rightDisplay)
}

func copyEndpointInside(candidate plannedCopyEndpoint, candidateDisplay string, directory plannedCopyEndpoint, directoryDisplay string) bool {
	if candidate.isRemote() != directory.isRemote() {
		return false
	}
	if candidate.isRemote() {
		return candidate.Session == directory.Session && remotePathInside(candidate.RemotePath, directory.RemotePath)
	}
	return localPathInside(candidateDisplay, directoryDisplay)
}

func redactCopyEndpointError(endpoint plannedCopyEndpoint, err error) error {
	if endpoint.isRemote() {
		return redactRemoteError(err)
	}
	return err
}

func randomRemoteTempPath(finalPath string) (string, error) {
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return path.Join(path.Dir(finalPath), operationTempPrefix+hex.EncodeToString(token[:])), nil
}

func remoteMetadataMode(mode fs.FileMode) fs.FileMode {
	return mode.Perm()
}

func remoteMetadataTimes(info os.FileInfo) (time.Time, time.Time) {
	return info.ModTime(), info.ModTime()
}

func (b *Browser) executeSFTPCopyPlan(ctx context.Context, session *fileOperationSession, request CopyOperationRequest, plan *fileOperationPlan) error {
	_, err := b.executeSFTPCopyTransfers(ctx, session, request, plan)
	return err
}

// executeSFTPCopyTransfers also reports whether a copy leaf found a remote
// session unavailable and stopped scheduling the remaining transfers.
func (b *Browser) executeSFTPCopyTransfers(ctx context.Context, session *fileOperationSession, request CopyOperationRequest, plan *fileOperationPlan) (bool, error) {
	ops := operationFileOps{
		policy: b.fileOpsPolicy, renameNoReplace: b.localCopyHooks.renameNoReplace,
		fileManagerNoReplace: b.localCopyHooks.fileManagerNoReplace,
	}
	if plan.UsesArchive {
		// Read once, before the workers that use it start.
		session.archiveQuarantines = b.archiveCopyQuarantines(plan)
	}
	if err := b.createTargetParents(ctx, session, plan.TargetParents, ops); err != nil {
		return false, err
	}
	if plan.CreateTargetDirectory {
		if err := session.checkpoint(ctx); err != nil {
			return false, err
		}
		if err := validateLocalTargetDirectory(plan); err != nil {
			return false, err
		}
		if err := b.copyEndpointMkdir(ctx, plan.TargetEndpoint, plan.TargetDirectory, directoryPopulationMode(0), ops); err != nil {
			return false, fmt.Errorf("create copy target directory: %w", redactCopyEndpointError(plan.TargetEndpoint, err))
		}
	}

	createdDirectories := make(map[string]plannedLocalEntry)
	blockedDirectories := make(map[string]struct{})
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseCreatingDirectories
	})
	for _, entry := range plan.Directories {
		if err := session.checkpoint(ctx); err != nil {
			return false, err
		}
		if copyPathBlockedBy(entry.TargetPath, blockedDirectories) {
			session.recordCopySkip(entry, "Parent destination directory is unavailable.")
			continue
		}
		if err := validateLocalFinalPath(plan, entry); err != nil {
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, err)
			continue
		}
		if entry.Action == plannedSkipIncompatible {
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopySkip(entry, "A file or symlink already exists where a directory is required.")
			continue
		}
		quarantine := session.entryQuarantine(entry)
		if quarantine.err != nil {
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, quarantine.err)
			continue
		}
		info, err := b.copyEndpointLstat(ctx, entry.Target, entry.TargetPath)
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
			if err := b.copyEndpointMkdir(ctx, entry.Target, entry.TargetPath, directoryPopulationMode(entry.Info.Mode()), ops); err != nil {
				if !entry.KeepBoth && directoryExistsAfterMkdirFailure(b.copyEndpointLstat(ctx, entry.Target, entry.TargetPath)) {
					session.noteTransferredSource(entry, entry.Info, "")
					session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedDirs++ })
					continue
				}
				blockedDirectories[entry.TargetPath] = struct{}{}
				session.recordCopyFailure(entry, fmt.Errorf("create directory: %w", redactCopyEndpointError(entry.Target, err)))
				continue
			}
			if err := session.markNewDirectory(quarantine.mark, entry.TargetPath, ops, b.localCopyHooks.nativeExtendedAttributes); err != nil {
				blockedDirectories[entry.TargetPath] = struct{}{}
				session.recordCopyFailure(entry, fmt.Errorf("create directory: %w", err))
				continue
			}
			createdDirectories[entry.TargetPath] = entry
			session.noteTransferredSource(entry, entry.Info, "")
			session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedDirs++ })
		default:
			blockedDirectories[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, fmt.Errorf("inspect destination directory: %w", redactCopyEndpointError(entry.Target, err)))
		}
	}

	effectiveWorkers := request.Workers
	session.mu.Lock()
	if session.snapshotValue.EffectiveWorkers > 0 {
		effectiveWorkers = session.snapshotValue.EffectiveWorkers
	}
	session.mu.Unlock()
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseTransferring
		snapshot.Workers = make([]FileOperationWorkerSnapshot, effectiveWorkers)
		for index := range snapshot.Workers {
			snapshot.Workers[index].Index = index + 1
		}
	})
	jobs := make(chan plannedLocalEntry)
	var workers sync.WaitGroup
	var providerUnavailable atomic.Bool
	// Transfers received by a worker after the provider stopped, and transfers
	// never sent, are reported together as not scheduled.
	var dropped atomic.Int64
	scheduled := 0
	providerStopped := make(chan struct{})
	var stopProviderOnce sync.Once
	for workerIndex := 0; workerIndex < effectiveWorkers; workerIndex++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			for entry := range jobs {
				if ctx.Err() != nil {
					return
				}
				if providerUnavailable.Load() {
					dropped.Add(1)
					return
				}
				if copyPathBelowBlocked(entry.TargetPath, blockedDirectories) {
					session.recordCopySkip(entry, "Parent destination directory is unavailable.")
					continue
				}
				if b.executeSFTPCopyLeaf(ctx, session, entry, plan.localFinalRoots[entry.RootID], index, ops) {
					providerUnavailable.Store(true)
					stopProviderOnce.Do(func() { close(providerStopped) })
					return
				}
			}
		}(workerIndex)
	}
sendLoop:
	for _, entry := range plan.Transfers {
		if providerUnavailable.Load() {
			break
		}
		if err := session.checkpoint(ctx); err != nil {
			break
		}
		select {
		case jobs <- entry:
			scheduled++
		case <-providerStopped:
			break sendLoop
		case <-ctx.Done():
			break sendLoop
		}
	}
	close(jobs)
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if providerUnavailable.Load() {
		if unscheduled := int64(len(plan.Transfers)-scheduled) + dropped.Load(); unscheduled > 0 {
			session.update(func(snapshot *FileOperationSnapshot) {
				snapshot.Progress.FailedFiles += unscheduled
			})
			session.addIssue(OperationIssue{
				Message: fmt.Sprintf("%d remaining SFTP copy items were not scheduled after the session became unavailable.", unscheduled),
				Stage:   OperationFailureStageWriteTarget, Severity: OperationFailureSeverityError,
			})
		}
	}

	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseFinalizingMetadata
	})
	for _, entry := range plan.DirectoryMetadata {
		// Two sources can merge into one new folder; it takes after the first.
		if created, ok := createdDirectories[entry.TargetPath]; !ok || created.SourcePath != entry.SourcePath {
			continue
		}
		if plan.finishLater != nil && plan.finishLater(entry) {
			continue
		}
		if err := session.checkpoint(ctx); err != nil {
			return false, err
		}
		if err := validateLocalFinalPath(plan, entry); err != nil {
			session.recordCopyFailure(entry, err)
			continue
		}
		if err := b.applyCopyEndpointMetadata(ctx, entry, entry.Target, entry.TargetPath, ops); err != nil {
			session.addCopyWarning(entry, redactCopyEndpointError(entry.Target, err))
		}
	}
	return providerUnavailable.Load(), nil
}

// executeSFTPCopyLeaf returns true when a remote session is unavailable or the
// failure class shows that scheduling more work against it is not useful.
func (b *Browser) executeSFTPCopyLeaf(ctx context.Context, session *fileOperationSession, entry plannedLocalEntry, localFinalRoot string, workerIndex int, ops operationFileOps) bool {
	if entry.Action == plannedSourceUnavailable {
		session.recordCopyFailure(entry, errArchiveCopySourceClosed)
		return false
	}
	if entry.Action == plannedSourceUnreadable {
		session.recordCopyUnreadable(entry)
		return false
	}
	if !entry.Native && entry.Kind != FileKindRegular && entry.Kind != FileKindSymlink {
		session.recordCopySkip(entry, "Unsupported special file kind.")
		return false
	}
	switch entry.Action {
	case plannedSkipExisting:
		session.recordExpectedCopySkip(entry)
		return false
	case plannedSkipOverwriteUnavailable:
		session.recordCopySkip(entry, "SFTP server cannot safely replace an existing item.")
		return false
	case plannedSkipIncompatible:
		session.recordCopySkip(entry, entry.incompatibleMessage())
		return false
	case plannedSkipSameName:
		session.recordCopySkip(entry, entry.Problem)
		return false
	}
	if entry.Native {
		// Same-session Move entry: one rename instead of a download and upload.
		if err := session.checkpoint(ctx); err != nil {
			return false
		}
		err := revalidateRemoteSourcePath(ctx, entry.Source, entry.Info, session.behavior.StrictSourceChecks)
		if err == nil && entry.Action == plannedOverwrite {
			var warning string
			warning, err = replaceRemote(ctx, entry.Source.Session, entry.Source.RemotePath, entry.Target.RemotePath, entry.ViaBackup)
			if warning != "" {
				session.addCopyWarning(entry, errors.New(warning))
			}
		} else if err == nil {
			err = entry.Source.Session.RenameNoReplace(ctx, entry.Source.RemotePath, entry.Target.RemotePath)
		}
		if err == nil {
			session.recordNativeMoveLeaf(entry)
			return false
		}
		if ctx.Err() != nil {
			return false
		}
		session.recordCopyFailure(entry, fmt.Errorf("move by rename: %w", redactRemoteError(err)))
		return copyEntryRemoteUnavailable(entry, true, err)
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

	var temp plannedCopyEndpoint
	var tempDisplay string
	committed := false
	defer func() {
		if tempDisplay == "" || committed {
			return
		}
		// The single owned-temp removal must still reach the server after Cancel.
		cleanupCtx, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), remoteCopyTempCleanupTimeout)
		defer cancelCleanup()
		if err := b.removeCopyEndpoint(cleanupCtx, temp, tempDisplay, ops); err != nil && !errors.Is(err, fs.ErrNotExist) {
			session.addIssue(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: "Temporary copy cleanup failed.", Stage: OperationFailureStageCleanup,
				Severity: OperationFailureSeverityWarning,
			})
		}
	}()

	if err := session.checkpoint(ctx); err != nil {
		return false
	}
	if err := validateLocalFinalPathAgainstRoot(entry, localFinalRoot); err != nil {
		session.recordCopyFailure(entry, err)
		return false
	}
	strict := session.behavior.StrictSourceChecks
	// What was actually read; a Move removes the source only if it still
	// matches this.
	var transferredInfo os.FileInfo
	changedDuringCopy := false
	if entry.Kind == FileKindSymlink {
		if entry.Source.isRemote() {
			if strict {
				if err := revalidateRemotePlannedSymlink(ctx, entry); err != nil {
					session.recordCopyFailure(entry, err)
					return copyEntryRemoteUnavailable(entry, true, err)
				}
				transferredInfo = entry.Info
			} else {
				current, err := entry.Source.Session.Lstat(ctx, entry.Source.RemotePath)
				if err == nil {
					err = validateRemoteSourceKind(entry.Info, current)
				}
				if err == nil {
					entry.LinkTarget, err = entry.Source.Session.ReadLink(ctx, entry.Source.RemotePath)
				}
				if err != nil {
					err = redactRemoteError(err)
					session.recordCopyFailure(entry, err)
					return copyEntryRemoteUnavailable(entry, true, err)
				}
				transferredInfo = current
			}
		} else if entry.ArchiveSourcePath == "" {
			current, err := ops.lstat(entry.SourcePath)
			if err == nil && strict {
				err = validateLocalPlannedInfo(entry.Info, current)
			} else if err == nil {
				err = validateLocalSourceIdentity(entry.Info, current)
			}
			var linkTarget string
			if err == nil {
				linkTarget, err = ops.policy.Readlink(entry.SourcePath)
			}
			if err != nil || strict && linkTarget != entry.LinkTarget {
				session.recordCopyFailure(entry, errLocalSourceChanged)
				return false
			}
			entry.LinkTarget = linkTarget
			transferredInfo = current
		}
		var err error
		temp, tempDisplay, err = b.createCopyTempSymlink(ctx, entry, ops)
		if err != nil {
			session.recordCopyFailure(entry, fmt.Errorf("create staged symlink: %w", redactCopyEndpointError(entry.Target, err)))
			return copyEntryRemoteUnavailable(entry, entry.Target.isRemote(), err)
		}
		if err := validateLocalTempSibling(entry, localFinalRoot, temp, tempDisplay); err != nil {
			session.recordCopyFailure(entry, err)
			return false
		}
		if !entry.Target.isRemote() {
			if err := session.verifyStagedSymlink(ops, tempDisplay, entry.LinkTarget); err != nil {
				session.recordVerifyFailure(entry, err)
				return false
			}
		}
	} else {
		if session.verifyRefused(entry.Target) {
			session.recordVerifyFailure(entry, errVerifyNotSent)
			return false
		}
		quarantine := session.entryQuarantine(entry)
		if quarantine.err != nil {
			session.recordCopyFailure(entry, quarantine.err)
			return false
		}
		var source io.ReadCloser
		var remoteSource remoteFile
		var err error
		localSource := !entry.Source.isRemote() && entry.ArchiveSourcePath == ""
		// The source as seen when it was opened; nil for archive entries.
		var openedInfo os.FileInfo
		var localHandle interface{ Stat() (os.FileInfo, error) }
		if entry.Source.isRemote() {
			// Relaxed mode still looks at the path first: the server follows a
			// symlink on open, and one swapped in after planning must not be read.
			if err := revalidateRemoteSourcePath(ctx, entry.Source, entry.Info, strict); err != nil {
				session.recordCopyFailure(entry, err)
				return copyEntryRemoteUnavailable(entry, true, err)
			}
			remoteSource, err = entry.Source.Session.OpenFile(ctx, entry.Source.RemotePath, os.O_RDONLY, 0)
			source = remoteSource
			if err == nil {
				openedInfo, err = remoteSource.Stat()
				if err != nil {
					err = fmt.Errorf("inspect opened SFTP source: %w", redactRemoteError(err))
				} else if strict {
					err = validateRemotePlannedInfo(entry.Info, openedInfo)
				} else {
					err = validateRemoteSourceKind(entry.Info, openedInfo)
				}
			}
		} else {
			var pathInfo os.FileInfo
			if localSource && strict {
				err = revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info)
			} else if localSource {
				pathInfo, err = ops.lstat(entry.SourcePath)
				if err != nil || validateLocalSourceIdentity(entry.Info, pathInfo) != nil {
					err = errLocalSourceChanged
				}
			}
			if err == nil {
				source, err = b.openCopySource(ctx, entry, ops)
			}
			if err == nil && localSource && !strict {
				// The opened handle must be the entry seen at the path, not the
				// target of a symlink swapped in afterwards.
				handle, ok := source.(interface{ Stat() (os.FileInfo, error) })
				if ok {
					openedInfo, err = handle.Stat()
				}
				if !ok || err != nil || !os.SameFile(pathInfo, openedInfo) {
					err = errLocalSourceChanged
				}
				localHandle = handle
			}
		}
		if err != nil {
			if source != nil {
				_ = source.Close()
			}
			session.recordCopyFailure(entry, fmt.Errorf("open source: %w", redactCopyEndpointError(entry.Source, err)))
			return copyEntryRemoteUnavailable(entry, entry.Source.isRemote(), err)
		}
		target, createdEndpoint, createdDisplay, err := b.createCopyTempFile(ctx, entry, ops)
		if err != nil {
			_ = source.Close()
			session.recordCopyFailure(entry, fmt.Errorf("create staged file: %w", redactCopyEndpointError(entry.Target, err)))
			return copyEntryRemoteUnavailable(entry, entry.Target.isRemote(), err)
		}
		temp, tempDisplay = createdEndpoint, createdDisplay
		if err := validateLocalTempSibling(entry, localFinalRoot, temp, tempDisplay); err != nil {
			_ = target.Close()
			_ = source.Close()
			session.recordCopyFailure(entry, err)
			return false
		}
		var limiters []streamcopy.Limiter
		if session.limiter != nil {
			limiters = []streamcopy.Limiter{session.limiter}
		}
		destination, writtenDigest := session.verifyDestination(target)
		written, copyErr := streamcopy.Copy(ctx, destination, source, streamcopy.Options{
			BufferSize: localCopyBufferSize, BeforeChunk: session.checkpoint, Limiters: limiters,
			OnProgress: func(progress streamcopy.Progress) {
				session.addTransferredBytes(progress.DeltaBytes, progress.At)
				session.update(func(snapshot *FileOperationSnapshot) {
					snapshot.Workers[workerIndex].BytesCompleted = progress.BytesWritten
				})
			},
			Now: session.now,
		})
		var syncErr error
		if copyErr == nil && !entry.Target.isRemote() {
			syncErr = session.markQuarantine(quarantine.mark, target, tempDisplay, ops, b.localCopyHooks.nativeExtendedAttributes)
			if syncErr == nil {
				syncErr = session.syncStaged(target, tempDisplay, ops)
			}
		}
		stagedInfo := verifyHandleInfo(target)
		closeTargetErr := errors.Join(syncErr, target.Close())
		if copyErr != nil || closeTargetErr != nil {
			closeSourceErr := source.Close()
			if ctx.Err() != nil {
				return false
			}
			transferErr := errors.Join(copyErr, closeTargetErr, closeSourceErr)
			session.recordCopyFailure(entry, fmt.Errorf("copy data: %w", redactCopyTransferError(entry, transferErr)))
			return copyEntryRemoteUnavailable(entry, entry.Source.isRemote() || entry.Target.isRemote(), transferErr)
		}
		if (strict || openedInfo == nil) && written != entry.Info.Size() {
			_ = source.Close()
			session.recordCopyFailure(entry, fmt.Errorf("copy data: expected %d bytes, wrote %d", entry.Info.Size(), written))
			return false
		}
		if err := session.verifyReadBack(ctx, writtenDigest, written, workerIndex, func() (io.ReadCloser, error) {
			return openVerifyReadBack(ctx, temp, tempDisplay, stagedInfo, ops, b.localCopyHooks.beforeVerifyReadBack)
		}); err != nil {
			_ = source.Close()
			if ctx.Err() != nil {
				return false
			}
			session.noteVerifyRefused(entry.Target, err)
			session.recordVerifyFailure(entry, redactCopyEndpointError(entry.Target, err))
			return copyEntryRemoteUnavailable(entry, entry.Target.isRemote(), err)
		}
		if remoteSource != nil {
			afterCopyInfo, statErr := remoteSource.Stat()
			if statErr != nil {
				_ = source.Close()
				session.recordCopyFailure(entry, fmt.Errorf("inspect copied SFTP source: %w", redactRemoteError(statErr)))
				return copyEntryRemoteUnavailable(entry, true, statErr)
			}
			if strict {
				if err := validateRemotePlannedInfo(entry.Info, afterCopyInfo); err != nil {
					_ = source.Close()
					session.recordCopyFailure(entry, err)
					return false
				}
			} else {
				changedDuringCopy = sourceContentChanged(openedInfo, afterCopyInfo) || written != afterCopyInfo.Size()
				session.adjustPlannedBytes(entry.Info.Size(), written)
				entry.Info = afterCopyInfo
			}
			transferredInfo = afterCopyInfo
		}
		if localSource && strict {
			if err := revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info); err != nil {
				_ = source.Close()
				session.recordCopyFailure(entry, err)
				return false
			}
			transferredInfo = entry.Info
		} else if localSource {
			afterCopyInfo, statErr := localHandle.Stat()
			if statErr != nil {
				_ = source.Close()
				session.recordCopyFailure(entry, errLocalSourceChanged)
				return false
			}
			changedDuringCopy = sourceContentChanged(openedInfo, afterCopyInfo) || written != afterCopyInfo.Size()
			session.adjustPlannedBytes(entry.Info.Size(), written)
			entry.Info = afterCopyInfo
			transferredInfo = afterCopyInfo
		}
		closeSourceErr := source.Close()
		if closeSourceErr != nil {
			session.recordCopyFailure(entry, fmt.Errorf("close source: %w", redactCopyEndpointError(entry.Source, closeSourceErr)))
			return copyEntryRemoteUnavailable(entry, entry.Source.isRemote(), closeSourceErr)
		}
		if err := validateLocalTempSibling(entry, localFinalRoot, temp, tempDisplay); err != nil {
			session.recordCopyFailure(entry, err)
			return false
		}
		if err := b.applyCopyEndpointMetadata(ctx, entry, temp, tempDisplay, ops); err != nil {
			session.addCopyWarning(entry, redactCopyEndpointError(entry.Target, err))
		}
		if !entry.Source.isRemote() && entry.ArchiveSourcePath == "" && !entry.Target.isRemote() &&
			session.copiesExtendedAttributes(filepath.Dir(tempDisplay), b.localCopyHooks.nativeExtendedAttributes) {
			if err := ops.policy.PreserveCopiedMetadata(entry.SourcePath, tempDisplay, entry.Info, metadataPreserveExtended, metadataFileOps{}); err != nil {
				session.addCopyWarning(entry, err)
			}
		}
	}
	if err := session.checkpoint(ctx); err != nil {
		return false
	}
	if err := validateLocalTempSibling(entry, localFinalRoot, temp, tempDisplay); err != nil {
		session.recordCopyFailure(entry, err)
		return false
	}
	removeSidecar := func(string) {}
	if !entry.Target.isRemote() && entry.Kind == FileKindRegular {
		removeSidecar = session.watchSidecar(ops, entry.TargetPath, b.localCopyHooks.nativeExtendedAttributes)
	}
	var commitErr error
	if entry.Target.isRemote() {
		if entry.Action == plannedOverwrite {
			var warning string
			warning, commitErr = replaceRemote(ctx, entry.Target.Session, temp.RemotePath, entry.Target.RemotePath, entry.ViaBackup)
			if warning != "" {
				session.addCopyWarning(entry, errors.New(warning))
			}
		} else {
			commitErr = entry.Target.Session.RenameNoReplace(ctx, temp.RemotePath, entry.Target.RemotePath)
		}
	} else if entry.Action == plannedOverwrite {
		commitErr = ops.commitReplace(tempDisplay, entry.TargetPath)
	} else {
		plannedTarget := entry.TargetPath
		commitErr = commitKeepBothLocal(ops, tempDisplay, &entry)
		if localFinalRoot == plannedTarget {
			// A selected file that took the next number is its own root.
			localFinalRoot = entry.TargetPath
		}
	}
	if commitErr != nil {
		if entry.Target.isRemote() && entry.Action != plannedOverwrite {
			// Servers report a no-replace collision as a generic failure.
			if _, statErr := entry.Target.Session.Lstat(ctx, entry.Target.RemotePath); statErr == nil {
				commitErr = errors.New("destination already exists")
			}
		}
		session.recordCopyFailure(entry, fmt.Errorf("commit staged item: %w", redactCopyEndpointError(entry.Target, commitErr)))
		return copyEntryRemoteUnavailable(entry, entry.Target.isRemote(), commitErr)
	}
	committed = true
	if entry.Kind == FileKindRegular {
		if err := validateLocalFinalPathAgainstRoot(entry, localFinalRoot); err != nil {
			session.recordCopyFailure(entry, err)
			return false
		}
		if err := b.copyEndpointChtimes(ctx, entry.Target, entry.TargetPath, entry.Info.ModTime(), entry.Info.ModTime(), ops); err != nil {
			session.addCopyWarning(entry, redactCopyEndpointError(entry.Target, err))
		}
	}
	if entry.Kind == FileKindSymlink && entry.Source.isRemote() && !entry.Target.isRemote() &&
		!symlinkTargetStaysInside(max(0, entry.Depth-1), entry.LinkTarget) {
		// The server chose where this link leads on this Mac.
		session.addCopyWarning(entry, errors.New("Symbolic link points outside the copied item."))
	}
	// Last: setting the times makes macOS write the companion again.
	removeSidecar(entry.TargetPath)
	if changedDuringCopy {
		session.addSourceChangedDuringCopyWarning(entry)
	} else {
		session.noteTransferredSource(entry, transferredInfo, entry.LinkTarget)
	}
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.CompletedFiles++ })
	return false
}

func (b *Browser) copyEndpointMkdir(ctx context.Context, endpoint plannedCopyEndpoint, display string, mode fs.FileMode, ops operationFileOps) error {
	if endpoint.isRemote() {
		return endpoint.Session.Mkdir(ctx, endpoint.RemotePath, mode)
	}
	return ops.mkdir(display, mode)
}

func (b *Browser) openCopySource(ctx context.Context, entry plannedLocalEntry, ops operationFileOps) (io.ReadCloser, error) {
	if entry.ArchiveSourcePath != "" {
		if _, err := b.archiveEntryDescriptor(entry.ArchiveSourcePath); err != nil {
			return nil, errArchiveCopySourceClosed
		}
		reader, err := b.openArchiveEntryReader(entry.ArchiveSourcePath)
		if err != nil {
			return nil, err
		}
		return reader, nil
	}
	if entry.Source.isRemote() {
		return entry.Source.Session.Open(ctx, entry.Source.RemotePath)
	}
	return ops.open(entry.SourcePath)
}

func (b *Browser) createCopyTempFile(ctx context.Context, entry plannedLocalEntry, ops operationFileOps) (io.WriteCloser, plannedCopyEndpoint, string, error) {
	if !entry.Target.isRemote() {
		if b.localCopyHooks.createTempFile != nil {
			writer, tempPath, err := b.localCopyHooks.createTempFile(entry.TargetPath)
			return writer, plannedCopyEndpoint{}, tempPath, err
		}
		writer, tempPath, err := ops.createTempFile(entry.TargetPath)
		return writer, plannedCopyEndpoint{}, tempPath, err
	}
	for attempt := 0; attempt < remoteCopyTempAttempts; attempt++ {
		tempPath, err := randomRemoteTempPath(entry.Target.RemotePath)
		if err != nil {
			return nil, plannedCopyEndpoint{}, "", err
		}
		writer, err := entry.Target.Session.OpenFile(ctx, tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		temp := plannedCopyEndpoint{Session: entry.Target.Session, RemotePath: tempPath}
		return writer, temp, copyEndpointDisplay(temp, ""), err
	}
	return nil, plannedCopyEndpoint{}, "", errors.New("could not create a unique staged SFTP file")
}

func (b *Browser) createCopyTempSymlink(ctx context.Context, entry plannedLocalEntry, ops operationFileOps) (plannedCopyEndpoint, string, error) {
	if !entry.Target.isRemote() {
		if b.localCopyHooks.createTempSymlink != nil {
			tempPath, err := b.localCopyHooks.createTempSymlink(entry.TargetPath, entry.LinkTarget)
			return plannedCopyEndpoint{}, tempPath, err
		}
		tempPath, err := ops.createTempSymlink(entry.TargetPath, entry.LinkTarget)
		return plannedCopyEndpoint{}, tempPath, err
	}
	for attempt := 0; attempt < remoteCopyTempAttempts; attempt++ {
		tempPath, err := randomRemoteTempPath(entry.Target.RemotePath)
		if err != nil {
			return plannedCopyEndpoint{}, "", err
		}
		err = entry.Target.Session.Symlink(ctx, entry.LinkTarget, tempPath)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		temp := plannedCopyEndpoint{Session: entry.Target.Session, RemotePath: tempPath}
		return temp, copyEndpointDisplay(temp, ""), err
	}
	return plannedCopyEndpoint{}, "", errors.New("could not create a unique staged SFTP symlink")
}

func (b *Browser) removeCopyEndpoint(ctx context.Context, endpoint plannedCopyEndpoint, display string, ops operationFileOps) error {
	if endpoint.isRemote() {
		return endpoint.Session.Remove(ctx, endpoint.RemotePath)
	}
	return ops.remove(display)
}

func (b *Browser) applyCopyEndpointMetadata(ctx context.Context, entry plannedLocalEntry, endpoint plannedCopyEndpoint, display string, ops operationFileOps) error {
	if endpoint.isRemote() {
		atime, mtime := remoteMetadataTimes(entry.Info)
		return errors.Join(
			endpoint.Session.Chmod(ctx, endpoint.RemotePath, remoteMetadataMode(entry.Info.Mode())),
			endpoint.Session.Chtimes(ctx, endpoint.RemotePath, atime, mtime),
		)
	}
	return applyCopiedBasicMetadata(display, entry.Info, metadataFileOps{chmod: ops.chmod, chtimes: ops.chtimes})
}

func (b *Browser) copyEndpointChtimes(ctx context.Context, endpoint plannedCopyEndpoint, display string, atime time.Time, mtime time.Time, ops operationFileOps) error {
	if endpoint.isRemote() {
		return endpoint.Session.Chtimes(ctx, endpoint.RemotePath, atime, mtime)
	}
	return ops.chtimes(display, atime, mtime)
}

// failedRemote says whether the failing call may have reached an SFTP endpoint.
// The SFTP failure classes match message keywords, so they must not be applied
// to an error from the local side, whose text contains a local path.
func copyEntryRemoteUnavailable(entry plannedLocalEntry, failedRemote bool, err error) bool {
	return entry.Source.isRemote() && !entry.Source.Session.filesystemAvailable() ||
		entry.Target.isRemote() && !entry.Target.Session.filesystemAvailable() ||
		failedRemote && operationFailureIsSFTPReconnectable(err)
}

func redactCopyTransferError(entry plannedLocalEntry, err error) error {
	if entry.Source.isRemote() || entry.Target.isRemote() {
		return redactRemoteError(err)
	}
	return err
}

func copyPathBlockedBy(display string, blocked map[string]struct{}) bool {
	_, found := blocked[display]
	return found || copyPathBelowBlocked(display, blocked)
}

func copyPathBelowBlocked(display string, blocked map[string]struct{}) bool {
	for blockedPath := range blocked {
		if displaySession, displayRemote, displayErr := decodeRemotePath(display); displayErr == nil {
			blockedSession, blockedRemote, blockedErr := decodeRemotePath(blockedPath)
			if blockedErr == nil && displaySession == blockedSession && remotePathInside(displayRemote, blockedRemote) {
				return true
			}
			continue
		}
		if localPathInside(display, blockedPath) {
			return true
		}
	}
	return false
}

func setLocalFinalRoot(plan *fileOperationPlan, rootID int, selected plannedCopyEndpoint, selectedDisplay string, root plannedCopyEndpoint, rootDisplay string, intoFolder bool) error {
	localRoot, err := localFinalRootForTarget(selected, selectedDisplay, root, rootDisplay, intoFolder)
	if err != nil {
		return err
	}
	if localRoot == "" {
		return nil
	}
	if plan.localFinalRoots == nil {
		plan.localFinalRoots = make(map[int]string)
	}
	plan.localFinalRoots[rootID] = localRoot
	return nil
}

func localFinalRootForTarget(selected plannedCopyEndpoint, selectedDisplay string, root plannedCopyEndpoint, rootDisplay string, intoFolder bool) (string, error) {
	if root.isRemote() {
		return "", nil
	}
	if selected.isRemote() {
		return "", errLocalCopyTargetOutsideRoot
	}
	selectedClean, selectedErr := cleanAbsolutePath(selectedDisplay)
	rootClean, rootErr := cleanAbsolutePath(rootDisplay)
	if selectedErr != nil || rootErr != nil {
		return "", errLocalCopyTargetOutsideRoot
	}
	if intoFolder {
		relative, err := filepath.Rel(selectedClean, rootClean)
		if err != nil || relative == "." || filepath.IsAbs(relative) ||
			relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) ||
			filepath.Dir(rootClean) != selectedClean {
			return "", errLocalCopyTargetOutsideRoot
		}
	} else if rootClean != selectedClean {
		return "", errLocalCopyTargetOutsideRoot
	}
	return rootClean, nil
}

func validateLocalFinalPath(plan *fileOperationPlan, entry plannedLocalEntry) error {
	return validateLocalFinalPathAgainstRoot(entry, plan.localFinalRoots[entry.RootID])
}

func validateLocalFinalPathAgainstRoot(entry plannedLocalEntry, root string) error {
	if entry.Target.isRemote() {
		return nil
	}
	if root == "" || !cleanLocalPathEqualOrInside(entry.TargetPath, root) {
		return errLocalCopyTargetOutsideRoot
	}
	return nil
}

func validateLocalTempSibling(entry plannedLocalEntry, root string, temp plannedCopyEndpoint, tempDisplay string) error {
	if entry.Target.isRemote() {
		return nil
	}
	if temp.isRemote() || validateLocalFinalPathAgainstRoot(entry, root) != nil {
		return errLocalCopyTempNotSibling
	}
	finalClean, finalErr := cleanAbsolutePath(entry.TargetPath)
	tempClean, tempErr := cleanAbsolutePath(tempDisplay)
	if finalErr != nil || tempErr != nil || finalClean == tempClean ||
		filepath.Dir(finalClean) != filepath.Dir(tempClean) {
		return errLocalCopyTempNotSibling
	}
	return nil
}

func validateLocalTargetDirectory(plan *fileOperationPlan) error {
	if plan.TargetEndpoint.isRemote() {
		return nil
	}
	target, err := cleanAbsolutePath(plan.TargetDirectory)
	if err != nil || len(plan.localFinalRoots) == 0 {
		return errLocalCopyTargetOutsideRoot
	}
	for _, root := range plan.localFinalRoots {
		if filepath.Dir(root) != target {
			return errLocalCopyTargetOutsideRoot
		}
	}
	return nil
}

func validateSFTPMoveTargetDirectory(plan *sftpMovePlan) error {
	if plan.TargetEndpoint.isRemote() {
		return nil
	}
	for _, root := range plan.Roots {
		if root.CopyPlan == nil {
			return errLocalCopyTargetOutsideRoot
		}
		if err := validateLocalTargetDirectory(root.CopyPlan); err != nil {
			return err
		}
	}
	return nil
}
