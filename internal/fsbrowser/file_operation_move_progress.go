package fsbrowser

// appendMoveCopyPlan retains each entry's original root ID and local target
// authorization. The caller already created the shared destination directory.
func appendMoveCopyPlan(batch, plan *fileOperationPlan) {
	batch.Directories = append(batch.Directories, plan.Directories...)
	batch.Transfers = append(batch.Transfers, plan.Transfers...)
	batch.DirectoryMetadata = append(batch.DirectoryMetadata, plan.DirectoryMetadata...)
	if len(plan.localFinalRoots) > 0 && batch.localFinalRoots == nil {
		batch.localFinalRoots = make(map[int]string)
	}
	for id, root := range plan.localFinalRoots {
		batch.localFinalRoots[id] = root
	}
	batch.UsesSFTP = batch.UsesSFTP || plan.UsesSFTP
}

func (session *fileOperationSession) beginMoveCopyProgress() {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.moveCopyProgress = make(map[int]FileOperationProgress)
	session.transferredSources = make(map[string]transferredSource)
}

func (session *fileOperationSession) endMoveCopyProgress() {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.moveCopyProgress = nil
	session.transferredSources = nil
}

// Update global entry counts and the current Move batch's per-root counts under
// the same lock. Bytes remain owned by the shared destination-write tracker.
func (session *fileOperationSession) updateCopyProgress(entry plannedLocalEntry, update func(*FileOperationProgress)) {
	session.update(func(snapshot *FileOperationSnapshot) {
		update(&snapshot.Progress)
		if session.moveCopyProgress != nil {
			progress := session.moveCopyProgress[entry.RootID]
			update(&progress)
			session.moveCopyProgress[entry.RootID] = progress
		}
	})
}

func (session *fileOperationSession) moveCopyRootComplete(rootID int, plan *fileOperationPlan) bool {
	if plan == nil {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	progress := session.moveCopyProgress[rootID]
	return progress.CompletedFiles == plan.Totals.Files &&
		progress.CompletedDirs == plan.Totals.Dirs &&
		progress.SkippedFiles == 0 && progress.SkippedDirs == 0 &&
		progress.FailedFiles == 0 && progress.FailedDirs == 0
}
