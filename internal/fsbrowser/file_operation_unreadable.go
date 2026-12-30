package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"os"
)

// planningIssueLimit bounds the per-plan list of entries that could not be
// read; further ones are only counted.
const planningIssueLimit = 200

// sourceInspectionFatal reports whether a failed source inspection must stop
// planning instead of becoming an issue for that one entry. Cancellation, a
// lost SFTP transport, a server that returns unsafe entry names and the
// explicit abort setting stop the plan.
func sourceInspectionFatal(ctx context.Context, endpoint plannedCopyEndpoint, behavior FileOperationBehavior, err error) bool {
	if behavior.UnreadableSources == UnreadableSourcesAbort || ctx.Err() != nil ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, errUnsafeRemoteProviderName) {
		return true
	}
	return endpoint.isRemote() &&
		(!endpoint.Session.filesystemAvailable() || operationFailureIsSFTPReconnectable(err))
}

// unreadableSourceMessage keeps the cause and drops the path, which the issue
// already carries.
func unreadableSourceMessage(endpoint plannedCopyEndpoint, err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Err != nil {
		err = pathErr.Err
	}
	if endpoint.isRemote() {
		err = redactRemoteError(err)
	}
	return "Could not be read: " + err.Error()
}

// unreadableSourceInfo stands in for attributes that could not be read.
func unreadableSourceInfo(name string, kind FileKind) os.FileInfo {
	if kind == "" {
		kind = FileKindRegular
	}
	return archiveBrowseFileInfo{name: name, mode: fileModeForKind(kind)}
}

// addUnreadable plans a source entry that could not be inspected. It is never
// transferred: the executor reports it and counts it as failed, which also
// keeps Move from treating its root as fully transferred.
func (plan *fileOperationPlan) addUnreadable(entry plannedLocalEntry, message string) {
	entry.Action = plannedSourceUnreadable
	entry.Problem = message
	plan.Transfers = append(plan.Transfers, entry)
	if entry.Kind == FileKindDirectory {
		plan.Totals.Dirs++
	} else {
		plan.Totals.Files++
	}
}

// countUnreadableInto adds the plan's unreadable entries to a conflict summary
// that exists for other reasons; a per-root summary is nil without conflicts
// and would lose them.
func countUnreadableInto(summary *FileOperationConflictSummary, plans ...*fileOperationPlan) {
	if summary == nil {
		return
	}
	summary.Unreadable = 0
	for _, plan := range plans {
		if plan == nil {
			continue
		}
		for _, entry := range plan.Transfers {
			if entry.Action == plannedSourceUnreadable {
				summary.Unreadable++
			}
		}
	}
}

func (session *fileOperationSession) recordCopyUnreadable(entry plannedLocalEntry) {
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) {
		if entry.Kind == FileKindDirectory {
			progress.FailedDirs++
		} else {
			progress.FailedFiles++
		}
	})
	session.addError(OperationIssue{
		Path: entry.SourcePath, Message: entry.Problem,
		Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
	})
}
