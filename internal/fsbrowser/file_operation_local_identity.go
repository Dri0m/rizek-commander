package fsbrowser

import (
	"errors"
	"os"
)

var errLocalSourceChanged = errors.New("Source changed after planning; it was left in place.")

const sourceChangedDuringCopyMessage = "Changed while being copied; the copy may be inconsistent."

// validateLocalPlannedInfo is the strict check: same object as planned and,
// for a regular file, the planning snapshot's size and modification time.
func validateLocalPlannedInfo(planned os.FileInfo, current os.FileInfo) error {
	if validateLocalSourceIdentity(planned, current) != nil {
		return errLocalSourceChanged
	}
	if planned.Mode().IsRegular() && sourceContentChanged(planned, current) {
		return errLocalSourceChanged
	}
	return nil
}

// validateLocalSourceKind is the relaxed check for reading a source: the path
// still names an entry of the planned kind.
func validateLocalSourceKind(planned os.FileInfo, current os.FileInfo) error {
	if planned == nil || current == nil ||
		fileKindForMode(planned.Mode()) != fileKindForMode(current.Mode()) {
		return errLocalSourceChanged
	}
	return nil
}

// validateLocalSourceIdentity is the relaxed check for reading or removing a
// source: it is still the planned object. Size and modification time are
// ignored. Comparing the object, not only its kind, also catches a parent
// folder that was replaced by a symlink to another tree.
func validateLocalSourceIdentity(planned os.FileInfo, current os.FileInfo) error {
	if validateLocalSourceKind(planned, current) != nil || !os.SameFile(planned, current) {
		return errLocalSourceChanged
	}
	return nil
}

func sourceContentChanged(before os.FileInfo, after os.FileInfo) bool {
	return before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime())
}

func revalidateLocalPlannedPath(ops operationFileOps, path string, planned os.FileInfo) error {
	current, err := ops.lstat(path)
	if err != nil {
		return errLocalSourceChanged
	}
	return validateLocalPlannedInfo(planned, current)
}

// revalidateLocalSourcePath checks a source path before it is renamed or
// trashed as a whole: strict compares the planning snapshot, relaxed with
// identity requires the same object, relaxed without it only the same kind.
func revalidateLocalSourcePath(ops operationFileOps, path string, planned os.FileInfo, strict bool, identity bool) error {
	current, err := ops.lstat(path)
	if err != nil {
		return errLocalSourceChanged
	}
	switch {
	case strict:
		return validateLocalPlannedInfo(planned, current)
	case identity:
		return validateLocalSourceIdentity(planned, current)
	default:
		return validateLocalSourceKind(planned, current)
	}
}

// transferredSource is a Move source leaf as it was when it was read.
type transferredSource struct {
	info       os.FileInfo
	linkTarget string
	// moved is set when the entry was renamed to its target; nothing is left
	// to remove.
	moved bool
}

func (session *fileOperationSession) noteMovedSource(entry plannedLocalEntry) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.transferredSources != nil {
		session.transferredSources[entry.SourcePath] = transferredSource{moved: true}
	}
}

func (session *fileOperationSession) movedByRename(entry plannedLocalEntry) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.transferredSources[entry.SourcePath].moved
}

// recordNativeMoveLeaf counts an entry that was renamed to its target. Its
// bytes are complete at once.
func (session *fileOperationSession) recordNativeMoveLeaf(entry plannedLocalEntry) {
	session.noteMovedSource(entry)
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) {
		if entry.Kind == FileKindDirectory {
			progress.CompletedDirs++
			return
		}
		progress.CompletedFiles++
		if entry.Kind == FileKindRegular {
			progress.CompletedBytes += entry.Info.Size()
			progress.VerifiedBytes += session.nativeMoveVerifiedBytes(entry.Info.Size())
		}
	})
}

// noteTransferredSource records what was copied from a Move source leaf. A
// leaf that changed while it was read is not recorded, so it is never removed.
func (session *fileOperationSession) noteTransferredSource(entry plannedLocalEntry, info os.FileInfo, linkTarget string) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.transferredSources != nil && info != nil {
		session.transferredSources[entry.SourcePath] = transferredSource{info: info, linkTarget: linkTarget}
	}
}

// transferredEntry returns the entry as it was transferred, which is what a
// removal must still find at the source path.
func (session *fileOperationSession) transferredEntry(entry plannedLocalEntry) (plannedLocalEntry, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	transferred, ok := session.transferredSources[entry.SourcePath]
	if !ok || transferred.moved {
		return entry, false
	}
	entry.Info = transferred.info
	entry.LinkTarget = transferred.linkTarget
	return entry, true
}

// adjustPlannedBytes corrects the planned byte total when a source turned out
// to have a different size than its planning snapshot.
func (session *fileOperationSession) adjustPlannedBytes(planned int64, actual int64) {
	if planned == actual {
		return
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Totals.Bytes += actual - planned
		if snapshot.Totals.Bytes < 0 {
			snapshot.Totals.Bytes = 0
		}
	})
}

func (session *fileOperationSession) addSourceChangedDuringCopyWarning(entry plannedLocalEntry) {
	session.addIssue(OperationIssue{
		Path: entry.SourcePath, Target: entry.TargetPath, Message: sourceChangedDuringCopyMessage,
		Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityWarning,
	})
}
