package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

type virtualResultStoreFactory interface {
	Open(root string, quota int64) (*bboltVirtualResultBacking, error)
}

type hookedVirtualResultStoreFactory interface {
	OpenWithHooks(root string, quota int64, hooks virtualResultStoreHooks) (*bboltVirtualResultBacking, error)
}

type bboltVirtualResultStoreFactory struct{}

func (bboltVirtualResultStoreFactory) Open(root string, quota int64) (*bboltVirtualResultBacking, error) {
	return openBboltVirtualResultBacking(root, quota)
}

func (bboltVirtualResultStoreFactory) OpenWithHooks(root string, quota int64, hooks virtualResultStoreHooks) (*bboltVirtualResultBacking, error) {
	return openBboltVirtualResultBackingWithHooks(root, quota, hooks)
}

type retainedVirtualResultCandidate struct {
	mutex   sync.Mutex
	backing *bboltVirtualResultBacking
	hooks   virtualResultStoreHooks
	err     error
}

type virtualResultManagerStats struct {
	MemoryBackedSessions    int
	MemoryBackedBytes       int64
	DiskBackedSessions      int
	DiskBackedBytes         int64
	DiskReservedBytes       int64
	PromotionAttempts       uint64
	PromotionSuccesses      uint64
	RetainedCleanupFailures int
	LifecycleFailures       int
}

type virtualResultManager struct {
	mutex                      sync.Mutex
	baseTempRoot               string
	tempRoot                   string
	processQuota               int64
	sessionQuota               int64
	reserved                   int64
	reservations               map[string]int64
	sessions                   map[string]*virtualResultSession
	owners                     map[string]int
	ownerClosing               map[string]bool
	selections                 map[string]*virtualResultSelection
	frozen                     map[string]*frozenOperationSelection
	factory                    virtualResultStoreFactory
	memory                     *adaptiveResultMemoryCoordinator
	closing                    bool
	openWG                     sync.WaitGroup
	retryWG                    sync.WaitGroup
	closeDone                  chan struct{}
	closeErr                   error
	lifecycleFailures          map[string]error
	retryableLifecycleFailures map[string]error
	retainedCandidates         map[string]*retainedVirtualResultCandidate
	accountingFailures         map[string]error
	promotionAttempts          uint64
	promotionSuccesses         uint64
	rootCleanupErr             error
	tempRootHooks              virtualResultStoreHooks
}

func newVirtualResultManager(baseTempRoot string) *virtualResultManager {
	return newVirtualResultManagerWithLimits(baseTempRoot, virtualResultProcessQuota, virtualResultSessionQuota, defaultAdaptiveResultMemoryCoordinator)
}

func newVirtualResultManagerWithLimits(baseTempRoot string, processQuota, sessionQuota int64, memory *adaptiveResultMemoryCoordinator) *virtualResultManager {
	if processQuota <= 0 {
		processQuota = virtualResultProcessQuota
	}
	if sessionQuota <= 0 {
		sessionQuota = virtualResultSessionQuota
	}
	if memory == nil {
		memory = defaultAdaptiveResultMemoryCoordinator
	}
	return &virtualResultManager{
		baseTempRoot: baseTempRoot, processQuota: processQuota, sessionQuota: sessionQuota,
		reservations: make(map[string]int64), sessions: make(map[string]*virtualResultSession), owners: make(map[string]int), ownerClosing: make(map[string]bool),
		selections: make(map[string]*virtualResultSelection), frozen: make(map[string]*frozenOperationSelection),
		retainedCandidates: make(map[string]*retainedVirtualResultCandidate), accountingFailures: make(map[string]error),
		lifecycleFailures: make(map[string]error), retryableLifecycleFailures: make(map[string]error),
		factory: bboltVirtualResultStoreFactory{}, memory: memory, closeDone: make(chan struct{}),
	}
}

func (m *virtualResultManager) ensureTempRootLocked(hooks virtualResultStoreHooks) error {
	if m.tempRoot != "" {
		if m.rootCleanupErr == nil {
			return nil
		}
		if err := m.removeTempRootLocked(); err != nil {
			return err
		}
	}
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionRootCreate, "create temporary root"); err != nil {
		return err
	}
	root, err := os.MkdirTemp(m.baseTempRoot, "rizek-virtual-results-")
	if err != nil {
		return storageError("create temporary root", err)
	}
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionRootChmod, "secure temporary root"); err != nil {
		return m.rollbackTempRootLocked(root, hooks, err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return m.rollbackTempRootLocked(root, hooks, storageError("secure temporary root", err))
	}
	m.tempRoot = root
	m.tempRootHooks = hooks
	m.rootCleanupErr = nil
	return nil
}

func (m *virtualResultManager) rollbackTempRootLocked(root string, hooks virtualResultStoreHooks, primary error) error {
	m.tempRoot = root
	m.tempRootHooks = hooks
	cleanupErr := m.removeTempRootLocked()
	return redactVirtualResultPrivatePaths(joinVirtualResultErrors(primary, cleanupErr), root)
}

func (m *virtualResultManager) removeTempRootLocked() error {
	root := m.tempRoot
	if root == "" {
		m.rootCleanupErr = nil
		m.tempRootHooks = virtualResultStoreHooks{}
		return nil
	}
	if err := runVirtualResultPromotionHook(m.tempRootHooks, virtualResultPromotionRootRemove, "remove temporary root"); err != nil {
		m.rootCleanupErr = redactVirtualResultPrivatePaths(err, root)
		return m.rootCleanupErr
	}
	if err := os.RemoveAll(root); err != nil {
		m.rootCleanupErr = redactVirtualResultPrivatePaths(storageError("remove temporary root", err), root)
		return m.rootCleanupErr
	}
	m.tempRoot = ""
	m.tempRootHooks = virtualResultStoreHooks{}
	m.rootCleanupErr = nil
	return nil
}

func (m *virtualResultManager) Open(sessionID string) (*virtualResultSession, error) {
	m.mutex.Lock()
	if m.closing {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultClosed, Op: "open"}
	}
	if _, exists := m.sessions[sessionID]; exists {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultStorageFailure, Op: "open", Err: fmt.Errorf("session %q already exists", sessionID)}
	}
	if m.retainedCandidates[sessionID] != nil || m.reservations[sessionID] != 0 {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultStorageFailure, Op: "open", Err: fmt.Errorf("session %q has pending result cleanup", sessionID)}
	}
	generation, err := randomVirtualResultToken("generation")
	if err != nil {
		m.mutex.Unlock()
		return nil, err
	}
	session := newMemoryVirtualResultSession(sessionID, generation, m.sessionQuota)
	session.manager = m
	m.sessions[sessionID] = session
	m.owners[sessionID] = 1
	m.mutex.Unlock()
	return session, nil
}

func (m *virtualResultManager) openDiskCandidate(sessionID string) (*bboltVirtualResultBacking, error) {
	m.mutex.Lock()
	session := m.sessions[sessionID]
	if m.closing || session == nil {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultClosed, Op: "promote"}
	}
	if _, exists := m.reservations[sessionID]; exists {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultStorageFailure, Op: "promote", Err: errors.New("disk candidate is already reserved")}
	}
	if m.reserved+m.sessionQuota > m.processQuota {
		m.mutex.Unlock()
		return nil, &VirtualResultError{Code: VirtualResultAdmissionDenied, Op: "promote", Err: errors.New("shared result disk budget exhausted")}
	}
	if err := m.ensureTempRootLocked(session.hooks); err != nil {
		m.mutex.Unlock()
		return nil, err
	}
	m.reserved += m.sessionQuota
	m.reservations[sessionID] = m.sessionQuota
	m.openWG.Add(1)
	root, factory, quota, hooks := m.tempRoot, m.factory, m.sessionQuota, session.hooks
	m.mutex.Unlock()
	defer m.openWG.Done()

	var backing *bboltVirtualResultBacking
	var err error
	if hooked, ok := factory.(hookedVirtualResultStoreFactory); ok {
		backing, err = hooked.OpenWithHooks(root, quota, hooks)
	} else {
		backing, err = factory.Open(root, quota)
	}
	if err != nil {
		if _, ok := err.(*VirtualResultError); !ok {
			err = storageError("open database", err)
		}
		err = redactVirtualResultPrivatePaths(err, root)
		if backing == nil {
			m.releaseDiskReservation(sessionID)
			return nil, err
		}
		cleanupErr := m.cleanupCandidate(sessionID, backing, hooks)
		return nil, joinVirtualResultErrors(err, cleanupErr)
	}
	m.mutex.Lock()
	closing := m.closing || m.sessions[sessionID] == nil
	m.mutex.Unlock()
	if closing {
		primary := &VirtualResultError{Code: VirtualResultClosed, Op: "promote"}
		return nil, joinVirtualResultErrors(primary, m.cleanupCandidate(sessionID, backing, hooks))
	}
	return backing, nil
}

func (m *virtualResultManager) cleanupCandidate(sessionID string, backing *bboltVirtualResultBacking, hooks virtualResultStoreHooks) error {
	if backing == nil {
		m.releaseDiskReservation(sessionID)
		return nil
	}
	err := redactVirtualResultPrivatePaths(backing.Close(hooks), m.tempRoot, backing.Path())
	if backing.Removed() {
		m.mutex.Lock()
		delete(m.retainedCandidates, sessionID)
		m.releaseReservationLocked(sessionID)
		m.mutex.Unlock()
		return err
	}
	if err == nil {
		err = storageError("remove promotion candidate", errors.New("candidate artifact remains"))
	}
	m.mutex.Lock()
	m.retainedCandidates[sessionID] = &retainedVirtualResultCandidate{backing: backing, hooks: hooks, err: err}
	m.mutex.Unlock()
	return err
}

func (m *virtualResultManager) redactCandidateError(err error, backing virtualResultBacking) error {
	path := ""
	if backing != nil {
		path = backing.Path()
	}
	return redactVirtualResultPrivatePaths(err, m.tempRoot, path)
}

func (m *virtualResultManager) retryCandidateCleanup(sessionID string, duringClose bool) error {
	m.mutex.Lock()
	if m.closing && !duringClose {
		m.mutex.Unlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "retry candidate cleanup"}
	}
	retained := m.retainedCandidates[sessionID]
	if retained != nil && !duringClose {
		m.retryWG.Add(1)
	}
	m.mutex.Unlock()
	if retained == nil {
		return nil
	}
	if !duringClose {
		defer m.retryWG.Done()
	}
	retained.mutex.Lock()
	defer retained.mutex.Unlock()
	m.mutex.Lock()
	if m.retainedCandidates[sessionID] != retained {
		m.mutex.Unlock()
		return nil
	}
	m.mutex.Unlock()
	err := redactVirtualResultPrivatePaths(retained.backing.Close(retained.hooks), m.tempRoot, retained.backing.Path())
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if retained.backing.Removed() {
		delete(m.retainedCandidates, sessionID)
		delete(m.retryableLifecycleFailures, sessionID)
		m.releaseReservationLocked(sessionID)
		return err
	}
	if err == nil {
		err = storageError("remove promotion candidate", errors.New("candidate artifact remains"))
	}
	retained.err = err
	return err
}

func (m *virtualResultManager) releaseDiskReservation(sessionID string) {
	m.mutex.Lock()
	m.releaseReservationLocked(sessionID)
	m.mutex.Unlock()
}

func (m *virtualResultManager) diskReservation(sessionID string) int64 {
	if m == nil {
		return 0
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.reservations[sessionID]
}

func (m *virtualResultManager) Session(sessionID string) (*virtualResultSession, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	session := m.sessions[sessionID]
	if session == nil {
		return nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "session"}
	}
	return session, nil
}

func (m *virtualResultManager) Descriptor(sessionID string) (VirtualResultDescriptor, error) {
	session, err := m.Session(sessionID)
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	return session.Descriptor(), nil
}

func (m *virtualResultManager) Page(request VirtualResultPageRequest) (VirtualResultPage, error) {
	if strings.TrimSpace(request.ExpectedGeneration) == "" {
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "page", Err: errors.New("expected generation is required")}
	}
	session, err := m.Session(request.SessionID)
	if err != nil {
		return VirtualResultPage{}, err
	}
	return session.Page(request)
}

func (m *virtualResultManager) BuildSort(ctx context.Context, sessionID string, sort VirtualResultSort) (VirtualResultDescriptor, error) {
	session, err := m.Session(sessionID)
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	return session.BuildSort(ctx, sort)
}

// CloseSession releases one logical owner. Creating a panel selection adds an
// owner, allowing a producer window to detach after Feed without destroying
// the panel's result store.
func (m *virtualResultManager) CloseSession(sessionID string) error {
	var session *virtualResultSession
	m.mutex.Lock()
	if m.ownerClosing[sessionID] {
		session = m.sessions[sessionID]
	} else if m.owners[sessionID] > 0 {
		m.owners[sessionID]--
		if m.owners[sessionID] == 0 {
			delete(m.owners, sessionID)
			m.ownerClosing[sessionID] = true
			session = m.sessions[sessionID]
		}
	}
	m.mutex.Unlock()
	if session == nil {
		return nil
	}
	return session.Close()
}

func (m *virtualResultManager) recordPromotionAttempt() {
	m.mutex.Lock()
	m.promotionAttempts++
	m.mutex.Unlock()
}

func (m *virtualResultManager) recordPromotionSuccess() {
	m.mutex.Lock()
	m.promotionSuccesses++
	m.mutex.Unlock()
}

func (m *virtualResultManager) Settle(sessionID string, actualBytes, rebuildHeadroom int64) error {
	charge := actualBytes + rebuildHeadroom
	if charge < 0 {
		charge = 0
	}
	if charge > m.sessionQuota {
		charge = m.sessionQuota
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	current, exists := m.reservations[sessionID]
	if !exists {
		return &VirtualResultError{Code: VirtualResultNotFound, Op: "settle"}
	}
	m.reserved -= current - charge
	m.reservations[sessionID] = charge
	return nil
}

func (m *virtualResultManager) SettleSession(sessionID string) error {
	session, err := m.Session(sessionID)
	if err != nil {
		return err
	}
	session.sortMutex.Lock()
	defer session.sortMutex.Unlock()
	session.mutex.Lock()
	session.finalized = true
	session.mutex.Unlock()
	return m.settleFinalizedSessionLocked(session)
}

// settleFinalizedSessionLocked measures and settles an immutable session. The
// caller holds sortMutex, so no append/promotion/sort mutation can cross the
// backing measurement or its admission update.
func (m *virtualResultManager) settleFinalizedSessionLocked(session *virtualResultSession) error {
	sessionID := session.id
	if session.backingDiagnostics().Kind == virtualResultBackingMemory {
		_, _, err := session.SettlementUsage()
		m.recordAccountingFailure(sessionID, session, err)
		return err
	}
	actualBytes, rebuildHeadroom, err := session.SettlementUsage()
	if err != nil {
		// Retaining the active session's full reservation is the conservative
		// fallback when allocation cannot be measured.
		m.recordAccountingFailure(sessionID, session, err)
		return err
	}
	err = m.Settle(sessionID, actualBytes, rebuildHeadroom)
	m.recordAccountingFailure(sessionID, session, err)
	return err
}

func (m *virtualResultManager) recordAccountingFailure(sessionID string, session *virtualResultSession, err error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.sessions[sessionID] != session {
		if err != nil {
			m.lifecycleFailures[session.generation] = joinVirtualResultErrors(m.lifecycleFailures[session.generation], redactVirtualResultPrivatePaths(err, m.tempRoot))
		}
		return
	}
	if err == nil {
		delete(m.accountingFailures, sessionID)
		return
	}
	m.accountingFailures[sessionID] = redactVirtualResultPrivatePaths(err, m.tempRoot)
}

func (m *virtualResultManager) releaseReservationLocked(sessionID string) {
	if charge, exists := m.reservations[sessionID]; exists {
		m.reserved -= charge
		delete(m.reservations, sessionID)
	}
}

func (m *virtualResultManager) sessionClosed(session *virtualResultSession, closeErr error) {
	session.mutex.Lock()
	nonRetryableCloseErr := session.nonRetryableCloseErr
	retryableCloseErr := session.retryableCloseErr
	session.mutex.Unlock()
	m.mutex.Lock()
	if m.sessions[session.id] == session {
		delete(m.sessions, session.id)
	}
	delete(m.owners, session.id)
	delete(m.ownerClosing, session.id)
	for token, selection := range m.selections {
		if selection.session == session {
			delete(m.selections, token)
		}
	}
	if m.retainedCandidates[session.id] == nil {
		m.releaseReservationLocked(session.id)
	}
	if m.memory != nil {
		m.memory.Release(session.memoryReservationKey)
	}
	if nonRetryableCloseErr != nil {
		m.lifecycleFailures[session.generation] = joinVirtualResultErrors(m.lifecycleFailures[session.generation], nonRetryableCloseErr)
	}
	if retryableCloseErr != nil {
		m.retryableLifecycleFailures[session.id] = joinVirtualResultErrors(m.retryableLifecycleFailures[session.id], retryableCloseErr)
	}
	if closeErr != nil && nonRetryableCloseErr == nil && retryableCloseErr == nil {
		m.lifecycleFailures[session.generation] = joinVirtualResultErrors(m.lifecycleFailures[session.generation], closeErr)
	}
	if accountingErr := m.accountingFailures[session.id]; accountingErr != nil {
		m.lifecycleFailures[session.generation] = joinVirtualResultErrors(m.lifecycleFailures[session.generation], accountingErr)
		delete(m.accountingFailures, session.id)
	}
	m.mutex.Unlock()
}

func (m *virtualResultManager) Stats() virtualResultManagerStats {
	m.mutex.Lock()
	sessions := make([]*virtualResultSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	stats := virtualResultManagerStats{
		DiskReservedBytes:       m.reserved,
		PromotionAttempts:       m.promotionAttempts,
		PromotionSuccesses:      m.promotionSuccesses,
		RetainedCleanupFailures: len(m.retainedCandidates) + len(m.accountingFailures) + len(m.lifecycleFailures),
		LifecycleFailures:       len(m.lifecycleFailures) + len(m.retryableLifecycleFailures),
	}
	if m.rootCleanupErr != nil {
		stats.RetainedCleanupFailures++
	}
	m.mutex.Unlock()
	for _, session := range sessions {
		diagnostics := session.backingDiagnostics()
		switch diagnostics.Kind {
		case virtualResultBackingDisk:
			stats.DiskBackedSessions++
			stats.DiskBackedBytes += diagnostics.AllocatedBytes
		default:
			stats.MemoryBackedSessions++
			stats.MemoryBackedBytes += diagnostics.RetainedBytes
		}
		session.mutex.Lock()
		if session.cleanupErr != nil {
			stats.RetainedCleanupFailures++
		}
		session.mutex.Unlock()
	}
	return stats
}

func (m *virtualResultManager) Close() error {
	m.mutex.Lock()
	if m.closing {
		done := m.closeDone
		m.mutex.Unlock()
		<-done
		m.mutex.Lock()
		err := m.closeErr
		m.mutex.Unlock()
		return err
	}
	m.closing = true
	m.mutex.Unlock()

	// Promotion reserves admission before dropping the manager mutex to create a
	// candidate. Waiting here guarantees no candidate can outlive root removal.
	m.openWG.Wait()
	m.retryWG.Wait()

	m.mutex.Lock()
	sessions := make([]*virtualResultSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	frozen := make([]*frozenOperationSelection, 0, len(m.frozen))
	for _, selection := range m.frozen {
		frozen = append(frozen, selection)
	}
	m.frozen = make(map[string]*frozenOperationSelection)
	m.mutex.Unlock()
	for _, selection := range frozen {
		selection.release()
	}
	for _, session := range sessions {
		_ = session.Close()
	}
	m.mutex.Lock()
	retainedIDs := make([]string, 0, len(m.retainedCandidates))
	for sessionID := range m.retainedCandidates {
		retainedIDs = append(retainedIDs, sessionID)
	}
	m.mutex.Unlock()
	var retainedErr error
	for _, sessionID := range retainedIDs {
		retainedErr = joinVirtualResultErrors(retainedErr, m.retryCandidateCleanup(sessionID, true))
	}
	m.mutex.Lock()
	rootRemoved := m.tempRoot == ""
	rootErr := m.removeTempRootLocked()
	if rootErr == nil {
		rootRemoved = true
	}
	if rootRemoved {
		for sessionID := range m.retainedCandidates {
			delete(m.retainedCandidates, sessionID)
			delete(m.retryableLifecycleFailures, sessionID)
			m.releaseReservationLocked(sessionID)
		}
	}
	var closeErr error
	for _, lifecycleErr := range m.lifecycleFailures {
		closeErr = joinVirtualResultErrors(closeErr, lifecycleErr)
	}
	for _, lifecycleErr := range m.retryableLifecycleFailures {
		closeErr = joinVirtualResultErrors(closeErr, lifecycleErr)
	}
	if !rootRemoved {
		closeErr = joinVirtualResultErrors(closeErr, retainedErr)
		closeErr = joinVirtualResultErrors(closeErr, rootErr)
	}
	m.closeErr = closeErr
	close(m.closeDone)
	m.mutex.Unlock()
	return closeErr
}

func (b *Browser) GetVirtualResultDescriptor(sessionID string) (VirtualResultDescriptor, error) {
	if view := b.archiveBrowseView(sessionID); view != nil {
		view.mutex.Lock()
		defer view.mutex.Unlock()
		if view.closed {
			return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultClosed, Op: "descriptor"}
		}
		return view.descriptor, nil
	}
	if b.virtualResults == nil {
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultClosed, Op: "descriptor"}
	}
	return b.virtualResults.Descriptor(sessionID)
}

func (b *Browser) GetVirtualResultPage(request VirtualResultPageRequest) (VirtualResultPage, error) {
	if view := b.archiveBrowseView(request.SessionID); view != nil {
		return view.page(request)
	}
	if b.virtualResults == nil {
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultClosed, Op: "page"}
	}
	return b.virtualResults.Page(request)
}

func (b *Browser) SortVirtualResult(sessionID, expectedGeneration string, expectedOrder uint64, sort VirtualResultSort) (VirtualResultDescriptor, error) {
	if view := b.archiveBrowseView(sessionID); view != nil {
		return view.buildSort(context.Background(), expectedGeneration, expectedOrder, sort)
	}
	if b.virtualResults == nil {
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultClosed, Op: "sort"}
	}
	descriptor, err := b.virtualResults.Descriptor(sessionID)
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	if expectedGeneration != descriptor.Generation {
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "sort"}
	}
	if expectedOrder != descriptor.OrderVersion {
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "sort"}
	}
	if search := b.fileSearchSession(sessionID); search != nil {
		search.mutex.Lock()
		terminal := search.status == FileSearchStatusCompleted || search.status == FileSearchStatusStopped
		search.mutex.Unlock()
		if !terminal {
			return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "sort", Err: errors.New("search sorting is unavailable until the search stops or completes")}
		}
	}
	if flat := b.flatViewOperation(sessionID); flat != nil {
		flat.mutex.Lock()
		completed := flat.status == FileOperationStatusCompleted
		flat.mutex.Unlock()
		if !completed {
			return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "sort", Err: errors.New("flat view sorting is unavailable until scanning completes")}
		}
	}
	return b.virtualResults.BuildSort(context.Background(), sessionID, sort)
}

func (b *Browser) CloseVirtualResultSession(sessionID string) error {
	if view := b.archiveBrowseView(sessionID); view != nil {
		return view.closeSessionOwner()
	}
	if b.virtualResults == nil {
		return nil
	}
	return b.virtualResults.CloseSession(sessionID)
}
