package fsbrowser

import (
	"context"
	"time"
)

// sharedFolders holds back the metadata of folders that a later part of an
// operation (an archive, a batch of Move roots) still writes into: their own
// mode may be read-only.
type sharedFolders struct {
	// lastPart maps a folder's candidate key to the last part that uses it.
	lastPart map[string]int
	held     fileOperationPlan
}

func newSharedFolders(parts []*fileOperationPlan) *sharedFolders {
	folders := &sharedFolders{lastPart: make(map[string]int)}
	for index, part := range parts {
		if part != nil {
			for _, entry := range part.Directories {
				folders.lastPart[sameNameCandidateKey(entry)] = index
			}
		}
	}
	return folders
}

// hold reports whether finishSharedFolders takes care of the folder because
// nextPart or one after it uses it.
func (folders *sharedFolders) hold(plan *fileOperationPlan, entry plannedLocalEntry, nextPart int) bool {
	if folders.lastPart[sameNameCandidateKey(entry)] < nextPart || validateLocalFinalPath(plan, entry) != nil {
		return false
	}
	folders.held.Directories = append(folders.held.Directories, entry)
	return true
}

// finishSharedFolders also runs after a cancel, when the source folders may be
// gone already, but then only for as long as a cleanup may take.
func (b *Browser) finishSharedFolders(ctx context.Context, session *fileOperationSession, folders *sharedFolders) {
	finishCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(remoteCopyTempCleanupTimeout, cancel) })
	defer stop()
	folders.held.sortDirectoryMetadata()
	for _, entry := range folders.held.DirectoryMetadata {
		_ = session.checkpoint(ctx) // waits while paused
		if finishCtx.Err() != nil {
			return
		}
		if err := b.applyCopyEndpointMetadata(finishCtx, entry, entry.Target, entry.TargetPath, operationFileOps{policy: b.fileOpsPolicy}); err != nil {
			session.addCopyWarning(entry, redactCopyEndpointError(entry.Target, err))
		}
	}
}
