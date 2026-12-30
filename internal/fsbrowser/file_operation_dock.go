package fsbrowser

import "sort"

// FileOperationDockInfo is a bounded, path-free presentation of one manager
// operation. It is not another operation lifecycle or a progress counter.
type FileOperationDockInfo struct {
	ID                    string
	Kind                  FileOperationKind
	Status                FileOperationStatus
	Phase                 FileOperationPhase
	Started               bool
	CreatedMillis         int64
	FinishedMillis        int64
	Bytes, CompletedBytes int64
	IssueRevision         uint64
	Acknowledged          uint64
}

func (s *fileOperationSession) dockInfo() FileOperationDockInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dockInfoLocked()
}

func (s *fileOperationSession) dockInfoLocked() FileOperationDockInfo {
	v := s.snapshotValue
	bytes, completed := v.Totals.Bytes, v.Progress.CompletedBytes
	if v.VerifyAfterWrite {
		// Every byte is written and then read back.
		bytes, completed = bytes*2, completed+v.Progress.VerifiedBytes
	}
	return FileOperationDockInfo{ID: s.id, Kind: v.Kind, Status: v.Status, Phase: v.Phase,
		Started: s.executionStarted, CreatedMillis: s.dockCreatedMillis, FinishedMillis: v.FinishedUnixMillis,
		Bytes: bytes, CompletedBytes: completed,
		IssueRevision: s.dockIssueRevision, Acknowledged: s.dockAcknowledged}
}

// FileOperationDockUpdates coalesces lifecycle notifications. Progress is read
// at a bounded cadence by the consumer; producers never wait for the Dock.
func (b *Browser) FileOperationDockUpdates() <-chan struct{} {
	b.operationMutex.Lock()
	defer b.operationMutex.Unlock()
	if b.dockUpdates == nil {
		b.dockUpdates = make(chan struct{}, 1)
	}
	return b.dockUpdates
}

func (b *Browser) signalDockUpdate() {
	b.operationMutex.Lock()
	defer b.operationMutex.Unlock()
	select {
	case b.dockUpdates <- struct{}{}:
	default:
	}
}

func (b *Browser) retainDockResult(s *fileOperationSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.dockInfoLocked()
	b.operationMutex.Lock()
	defer b.operationMutex.Unlock()
	b.dockResults = append(b.dockResults, v)
	if len(b.dockResults) > operationAuditLimit {
		b.dockResults = append([]FileOperationDockInfo(nil), b.dockResults[len(b.dockResults)-operationAuditLimit:]...)
	}
	select {
	case b.dockUpdates <- struct{}{}:
	default:
	}
}

// FileOperationDockInfos includes terminal results even after their windows
// detach. At most the audit retention limit of terminal summaries is retained.
func (b *Browser) FileOperationDockInfos() []FileOperationDockInfo {
	b.operationMutex.Lock()
	sessions := make([]*fileOperationSession, 0, len(b.fileOperations))
	for _, s := range b.fileOperations {
		sessions = append(sessions, s)
	}
	b.operationMutex.Unlock()
	byID := make(map[string]FileOperationDockInfo, len(sessions))
	for _, s := range sessions {
		byID[s.id] = s.dockInfo()
	}
	audited := map[string]bool{}
	if b.operationAudit != nil {
		for _, entry := range b.operationAudit.list() {
			audited[entry.OperationID] = true
		}
	}
	// Read retained completions last so a terminal transition wins over a
	// concurrently sampled live snapshot. No session lock under operationMutex.
	b.operationMutex.Lock()
	for _, v := range b.dockResults {
		// Retention of unrelated audit entries can evict a detached result.
		// Do not leave an attention marker whose result can no longer be reviewed.
		_, attached := byID[v.ID]
		if attached || b.operationAudit == nil || audited[v.ID] {
			byID[v.ID] = v
		}
	}
	b.operationMutex.Unlock()
	result := make([]FileOperationDockInfo, 0, len(byID))
	for _, v := range byID {
		result = append(result, v)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

// AcknowledgeFileOperationDockResult acknowledges only the issue version that
// was actually displayed. Newer issues cannot be cleared by a stale UI action.
func (b *Browser) AcknowledgeFileOperationDockResult(id string, revision uint64) {
	s := b.fileOperation(id)
	if s != nil {
		s.mu.Lock()
		if revision <= s.dockIssueRevision && revision > s.dockAcknowledged {
			s.dockAcknowledged = revision
		}
		s.mu.Unlock()
	}
	b.operationMutex.Lock()
	for i := range b.dockResults {
		v := &b.dockResults[i]
		if v.ID == id && revision <= v.IssueRevision && revision > v.Acknowledged {
			v.Acknowledged = revision
		}
	}
	b.operationMutex.Unlock()
	b.signalDockUpdate()
}
