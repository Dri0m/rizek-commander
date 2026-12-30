package fsbrowser

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

// adaptiveArchiveBrowseIndexState owns the shared-memory reservation attached
// to a published memory-backed archive index.
type adaptiveArchiveBrowseIndexState struct {
	browser     *Browser
	coordinator *adaptiveResultMemoryCoordinator
	owner       string
	hooks       archiveBrowseIndexHooks
	releaseOnce sync.Once
}

func (s *adaptiveArchiveBrowseIndexState) releaseMemory() {
	if s == nil {
		return
	}
	s.releaseOnce.Do(func() {
		if s.coordinator != nil {
			s.coordinator.Release(s.owner)
		}
	})
}

type adaptiveArchiveBrowseIndexBuilder struct {
	lastWins     bool
	state        *adaptiveArchiveBrowseIndexState
	ctx          context.Context
	progress     *archiveBrowseIndexOperation
	memory       *memoryArchiveBrowseIndexBuilder
	disk         *archiveBrowseIndexBuilder
	diskReserved bool
	storage      *archiveBrowseStorageReservation
	finished     bool
}

type archiveBrowseFailedCandidate struct {
	cleanup func() error
	charge  int64
	err     error
}

func newAdaptiveArchiveBrowseIndexBuilder(browser *Browser, ctx context.Context, progress *archiveBrowseIndexOperation) (*adaptiveArchiveBrowseIndexBuilder, error) {
	owner, err := randomVirtualResultToken("archive-index-memory")
	if err != nil {
		return nil, err
	}
	memory, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		return nil, err
	}
	state := &adaptiveArchiveBrowseIndexState{
		browser: browser, coordinator: browser.archiveBrowseMemory,
		owner: owner, hooks: browser.archiveBrowseAdaptiveHooks,
	}
	builder := &adaptiveArchiveBrowseIndexBuilder{state: state, ctx: ctx, progress: progress, memory: memory}
	if state.coordinator == nil || !state.coordinator.TryReplace(owner, memory.retainedBytes()) {
		if err := builder.promoteBuildingIndex(); err != nil {
			builder.abort(browser.archiveBrowseTempStore)
			return nil, err
		}
	}
	return builder, nil
}

func (b *adaptiveArchiveBrowseIndexBuilder) add(entryPath string, kind FileKind, size int64, mode os.FileMode, modTime time.Time, linkTarget string) error {
	if b.disk != nil {
		return b.disk.add(entryPath, kind, size, mode, modTime, linkTarget)
	}
	if err := b.memory.add(entryPath, kind, size, mode, modTime, linkTarget); err != nil {
		return err
	}
	return b.admitOrPromote()
}

func (b *adaptiveArchiveBrowseIndexBuilder) setZipLocator(entryPath string, locator archiveZipLocator) error {
	if b.disk != nil {
		return b.disk.setZipLocator(entryPath, locator)
	}
	return b.memory.setZipLocator(entryPath, locator)
}

func (b *adaptiveArchiveBrowseIndexBuilder) setTarOrdinal(entryPath string, ordinal uint64, linkOrdinal uint64) error {
	if b.disk != nil {
		return b.disk.setTarOrdinal(entryPath, ordinal, linkOrdinal)
	}
	return b.memory.setTarOrdinal(entryPath, ordinal, linkOrdinal)
}

func (b *adaptiveArchiveBrowseIndexBuilder) setLastWins() {
	b.lastWins = true
	if b.disk != nil {
		b.disk.setLastWins()
	}
	if b.memory != nil {
		b.memory.setLastWins()
	}
}

func (b *adaptiveArchiveBrowseIndexBuilder) get(entryPath string) (*archiveBrowseNode, bool, error) {
	if b.disk != nil {
		return b.disk.get(entryPath)
	}
	return b.memory.get(entryPath)
}

func (b *adaptiveArchiveBrowseIndexBuilder) setMetadata(entryPath string, metadata FileEntryMetadata) error {
	if b.disk != nil {
		return b.disk.setMetadata(entryPath, metadata)
	}
	return b.memory.setMetadata(entryPath, metadata)
}

func (b *adaptiveArchiveBrowseIndexBuilder) admitOrPromote() error {
	if b.disk != nil {
		return nil
	}
	retained := b.memory.retainedBytes()
	if b.state.coordinator != nil && b.state.coordinator.TryReplace(b.state.owner, retained) {
		return nil
	}
	return b.promoteBuildingIndex()
}

func (b *adaptiveArchiveBrowseIndexBuilder) promoteBuildingIndex() (resultErr error) {
	quota := b.state.browser.archiveIndexQuota()
	if b.disk != nil {
		return nil
	}
	if err := runArchiveBrowsePromotionHook(b.state.hooks, virtualResultPromotionCandidate); err != nil {
		return err
	}
	if b.progress != nil {
		if err := b.progress.ensureIndexStorageReservation(b.ctx); err != nil {
			return err
		}
	} else if b.storage == nil {
		reservation, err := b.state.browser.beginArchiveBrowseStorageReservation(b.state.browser.archiveIndexDiskReservation())
		if err != nil {
			return err
		}
		b.storage = reservation
	}
	if err := b.state.browser.reserveArchiveBrowseIndex(); err != nil {
		b.releaseStorageReservation()
		return err
	}
	b.diskReserved = true
	candidate, err := newArchiveBrowseIndexWithHooksAndQuota(b.state.browser.archiveBrowseTempStore, b.state.hooks, quota)
	if err != nil {
		if cleanup, owned := claimArchiveBrowseCleanupOwnership(err); owned {
			b.state.browser.retainFailedArchiveBrowseCleanup(cleanup, quota, err)
			b.diskReserved = false
		} else {
			b.releaseDiskReservation()
		}
		b.releaseStorageReservation()
		return err
	}
	candidate.setSpaceGuard(b.state.browser.archiveIndexSpaceGuard)
	b.settleIndexStorageReservation(candidate.index.path)
	cleanup := true
	defer func() {
		if cleanup {
			if cleanupErr := candidate.abortWithError(b.state.browser.archiveBrowseTempStore); cleanupErr != nil {
				b.state.browser.retainFailedArchiveBrowseCandidate(failedArchiveBrowseBuilderIndex(candidate), quota, cleanupErr)
				b.diskReserved = false
				resultErr = errors.Join(resultErr, cleanupErr)
			} else {
				b.releaseDiskReservation()
			}
			b.releaseStorageReservation()
		}
	}()
	if err := runArchiveBrowsePromotionHook(b.state.hooks, virtualResultPromotionImport); err != nil {
		return err
	}
	snapshot, err := b.memory.index.snapshot()
	if err != nil {
		return err
	}
	if err := candidate.importSnapshot(snapshot); err != nil {
		return archiveBrowseStorageError("import archive index", err)
	}
	b.settleIndexStorageReservation(candidate.index.path)
	b.disk = candidate
	if b.lastWins {
		candidate.setLastWins()
	}
	b.memory.abort(nil)
	b.memory = nil
	b.state.releaseMemory()
	cleanup = false
	return nil
}

func (b *adaptiveArchiveBrowseIndexBuilder) checkpoint() error {
	if b.disk != nil {
		if err := b.disk.checkpoint(); err != nil {
			return err
		}
		b.settleIndexStorageReservation(b.disk.index.path)
		return nil
	}
	return b.memory.checkpoint()
}

func (b *adaptiveArchiveBrowseIndexBuilder) needsCheckpoint() bool {
	if b.disk != nil {
		return b.disk.needsCheckpoint()
	}
	return b.memory.needsCheckpoint()
}

func (b *adaptiveArchiveBrowseIndexBuilder) finish(store *archiveBrowseTempStore) (*archiveBrowseIndex, error) {
	quota := b.state.browser.archiveIndexQuota()
	if b.disk == nil {
		if b.memory.firstError != nil {
			b.abort(store)
			return nil, b.memory.firstError
		}
		b.memory.index.buildOrders()
		if b.state.coordinator == nil || !b.state.coordinator.TryReplace(b.state.owner, b.memory.index.retainedBytes()) {
			if err := b.promoteBuildingIndex(); err != nil {
				b.abort(store)
				return nil, err
			}
		}
	}
	if b.disk == nil {
		b.finished = true
		return &archiveBrowseIndex{backend: b.memory.index, adaptive: b.state}, nil
	}
	index, err := b.disk.finish(store)
	if err != nil {
		if cleanup, owned := claimArchiveBrowseCleanupOwnership(err); owned {
			b.state.browser.retainFailedArchiveBrowseCleanup(cleanup, quota, err)
			b.diskReserved = false
		} else {
			b.releaseDiskReservation()
		}
		b.releaseStorageReservation()
		return nil, err
	}
	if b.progress != nil {
		b.progress.settleIndexStorageReservation(index.size)
	} else if b.storage != nil {
		b.storage.settleBytes(index.size)
		b.releaseStorageReservation()
	}
	// Retain the adaptive state after a build-time spill so later frozen
	// selections still participate in the shared memory coordinator even though
	// the canonical hierarchy is already disk-backed.
	index.adaptive = b.state
	index.reservedCharge = quota
	b.diskReserved = false
	b.finished = true
	return index, nil
}

func (b *adaptiveArchiveBrowseIndexBuilder) settleIndexStorageReservation(path string) {
	if path == "" {
		return
	}
	if b.progress != nil {
		info, err := b.state.browser.archiveBrowseTempStore.statCandidate(path)
		if err == nil {
			b.progress.settleIndexStorageReservation(info.Size())
		}
	} else if b.storage != nil {
		b.storage.settlePath(b.state.browser.archiveBrowseTempStore, path)
	}
}

func (b *adaptiveArchiveBrowseIndexBuilder) abort(store *archiveBrowseTempStore) error {
	if b == nil || b.finished {
		return nil
	}
	var result error
	if b.memory != nil {
		result = errors.Join(result, b.memory.abort(store))
		b.memory = nil
	}
	if b.disk != nil {
		if cleanupErr := b.disk.abort(store); cleanupErr != nil {
			result = errors.Join(result, cleanupErr)
			b.state.browser.retainFailedArchiveBrowseCandidate(failedArchiveBrowseBuilderIndex(b.disk), b.state.browser.archiveIndexQuota(), cleanupErr)
			b.diskReserved = false
		}
		b.disk = nil
	}
	b.state.releaseMemory()
	b.releaseDiskReservation()
	b.releaseStorageReservation()
	return result
}

func (b *adaptiveArchiveBrowseIndexBuilder) releaseDiskReservation() {
	if b.diskReserved {
		b.state.browser.releaseArchiveBrowseIndexCharge(b.state.browser.archiveIndexQuota())
		b.diskReserved = false
	}
}

func (b *adaptiveArchiveBrowseIndexBuilder) releaseStorageReservation() {
	if b.storage != nil {
		b.storage.release()
		b.storage = nil
	}
}

func runArchiveBrowsePromotionHook(hooks archiveBrowseIndexHooks, stage virtualResultPromotionStage) error {
	if hooks.beforePromotion == nil {
		return nil
	}
	if err := hooks.beforePromotion(stage); err != nil {
		return archiveBrowseStorageError("promote archive index", err)
	}
	return nil
}

// buildAdaptiveViewOrder either admits the retained memory order or imports
// the complete hierarchy and every live logical order into one bbolt candidate
// before publishing it. The caller holds the archive session sort gate.
func (i *archiveBrowseIndex) buildAdaptiveViewOrder(ctx context.Context, session *archiveBrowseSession, parent, orderID, sessionID string, sortValue VirtualResultSort, skipMacOSClutter bool) (bool, error) {
	i.mutex.RLock()
	memory, memoryBacked := i.backend.(*memoryArchiveBrowseIndex)
	state := i.adaptive
	i.mutex.RUnlock()
	if !memoryBacked || state == nil {
		return false, i.buildViewOrder(ctx, parent, orderID, sessionID, sortValue, skipMacOSClutter)
	}
	projected := memory.projectedViewOrderBytes(parent, orderID)
	if state.coordinator != nil && state.coordinator.TryReplace(state.owner, projected) {
		err := i.buildViewOrder(ctx, parent, orderID, sessionID, sortValue, skipMacOSClutter)
		state.coordinator.Reconcile(state.owner, memory.retainedBytes())
		return false, err
	}
	err := i.promotePublishedForViewOrder(ctx, session, memory, state, parent, orderID, sessionID, sortValue, skipMacOSClutter)
	return err == nil, err
}

func (i *archiveBrowseIndex) promotePublishedForViewOrder(ctx context.Context, session *archiveBrowseSession, memory *memoryArchiveBrowseIndex, state *adaptiveArchiveBrowseIndexState, parent, orderID, sessionID string, sortValue VirtualResultSort, skipMacOSClutter bool) (resultErr error) {
	return i.promotePublished(ctx, session, memory, state, func(disk *boltArchiveBrowseIndex) error {
		return disk.buildViewOrder(ctx, parent, orderID, sessionID, sortValue, skipMacOSClutter)
	})
}

// admitFrozenState keeps the retained frozen-selection snapshot separate from
// canonical index accounting. The caller holds the archive session sort gate,
// so promotion observes and imports every authoritative live view order.
func (i *archiveBrowseIndex) admitFrozenState(ctx context.Context, session *archiveBrowseSession, owner string, projected int64) (func(), error) {
	i.mutex.RLock()
	memory, memoryBacked := i.backend.(*memoryArchiveBrowseIndex)
	state := i.adaptive
	i.mutex.RUnlock()
	if state == nil || state.coordinator == nil {
		return func() {}, nil
	}
	admit := func() (func(), error) {
		if state.coordinator.TryReplace(owner, projected) {
			return func() { state.coordinator.Release(owner) }, nil
		}
		return func() {}, &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: "freeze archive selection", Err: errors.New("shared retained-memory admission exhausted")}
	}
	if !memoryBacked {
		return admit()
	}
	current := memory.retainedBytes()
	if current+projected < state.coordinator.StoreLimit() && state.coordinator.TryReplace(owner, projected) {
		return func() { state.coordinator.Release(owner) }, nil
	}
	if err := i.promotePublished(ctx, session, memory, state, nil); err != nil {
		return func() {}, err
	}
	return admit()
}

// promotePublished imports the immutable hierarchy and every live logical
// order into one candidate. applyCandidate optionally performs the triggering
// mutation (for example, building a new view order) before publication.
func (i *archiveBrowseIndex) promotePublished(ctx context.Context, session *archiveBrowseSession, memory *memoryArchiveBrowseIndex, state *adaptiveArchiveBrowseIndexState, applyCandidate func(*boltArchiveBrowseIndex) error) (resultErr error) {
	if err := runArchiveBrowsePromotionHook(state.hooks, virtualResultPromotionCandidate); err != nil {
		return err
	}
	quota := state.browser.archiveIndexQuota()
	storage, err := state.browser.beginArchiveBrowseStorageReservation(state.browser.archiveIndexDiskReservation())
	if err != nil {
		return err
	}
	defer storage.release()
	if err := state.browser.reserveArchiveBrowseIndex(); err != nil {
		return err
	}
	reserved := true
	defer func() {
		if reserved {
			state.browser.releaseArchiveBrowseIndexCharge(quota)
		}
	}()
	candidateBuilder, err := newArchiveBrowseIndexWithHooksAndQuota(state.browser.archiveBrowseTempStore, state.hooks, quota)
	if err != nil {
		if cleanup, owned := claimArchiveBrowseCleanupOwnership(err); owned {
			state.browser.retainFailedArchiveBrowseCleanup(cleanup, quota, err)
			reserved = false
		}
		return err
	}
	candidateBuilder.setSpaceGuard(state.browser.archiveIndexSpaceGuard)
	storage.settlePath(state.browser.archiveBrowseTempStore, candidateBuilder.index.path)
	candidateFinished := false
	defer func() {
		if !candidateFinished {
			if cleanupErr := candidateBuilder.abortWithError(state.browser.archiveBrowseTempStore); cleanupErr != nil {
				state.browser.retainFailedArchiveBrowseCandidate(failedArchiveBrowseBuilderIndex(candidateBuilder), quota, cleanupErr)
				reserved = false
				resultErr = errors.Join(resultErr, cleanupErr)
			}
		}
	}()
	if err := runArchiveBrowsePromotionHook(state.hooks, virtualResultPromotionImport); err != nil {
		return err
	}
	snapshot, err := memory.snapshot()
	if err != nil {
		return err
	}
	if err := candidateBuilder.importSnapshot(snapshot); err != nil {
		return archiveBrowseStorageError("import archive index", err)
	}
	storage.settlePath(state.browser.archiveBrowseTempStore, candidateBuilder.index.path)
	candidate, err := candidateBuilder.finish(state.browser.archiveBrowseTempStore)
	if err != nil {
		return err
	}
	candidateFinished = true
	cleanupCandidate := true
	defer func() {
		if cleanupCandidate {
			if cleanupErr := candidate.close(state.browser.archiveBrowseTempStore); cleanupErr != nil {
				state.browser.retainFailedArchiveBrowseCandidate(candidate, quota, cleanupErr)
				reserved = false
				resultErr = errors.Join(resultErr, cleanupErr)
			}
		}
	}()
	disk, ok := candidate.backend.(*boltArchiveBrowseIndex)
	if !ok {
		return archiveBrowseStorageError("promote archive index", errors.New("promotion candidate is not disk-backed"))
	}
	for existingOrderID, ids := range snapshot.orders {
		if err := disk.importViewOrder(existingOrderID, ids); err != nil {
			return archiveBrowseStorageError("import archive view order", err)
		}
	}
	if applyCandidate != nil {
		if err := applyCandidate(disk); err != nil {
			return err
		}
	}
	if err := runArchiveBrowsePromotionHook(state.hooks, virtualResultPromotionPublish); err != nil {
		return err
	}
	info, err := state.browser.archiveBrowseTempStore.statCandidate(candidate.path)
	if err != nil {
		return err
	}
	if info.Size() > quota {
		return archiveBrowseQuotaError("promote archive index")
	}
	candidate.size = info.Size()
	disk.size = info.Size()
	storage.settleBytes(info.Size())

	i.mutex.Lock()
	if i.closed || i.backend != memory {
		i.mutex.Unlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "publish archive promotion"}
	}
	candidate.mutex.Lock()
	i.backend = candidate.backend
	i.path = candidate.path
	i.size = candidate.size
	candidate.backend = nil
	candidate.closed = true
	candidate.mutex.Unlock()
	i.mutex.Unlock()

	_ = memory.close(nil)
	state.releaseMemory()
	state.browser.settlePromotedArchiveBrowseIndex(session, i.size)
	reserved = false
	cleanupCandidate = false
	return nil
}

func failedArchiveBrowseBuilderIndex(builder *archiveBrowseIndexBuilder) *archiveBrowseIndex {
	if builder == nil || builder.index == nil {
		return nil
	}
	return &archiveBrowseIndex{backend: builder.index, path: builder.index.path, size: builder.index.size, closed: true}
}

func (b *Browser) retainFailedArchiveBrowseCandidate(index *archiveBrowseIndex, charge int64, cleanupErr error) {
	if b == nil || index == nil || charge <= 0 {
		return
	}
	b.retainFailedArchiveBrowseCleanup(func() error { return index.close(b.archiveBrowseTempStore) }, charge, cleanupErr)
}

func (b *Browser) retainFailedArchiveBrowseCandidateLocked(index *archiveBrowseIndex, charge int64, cleanupErr error) {
	if b == nil || index == nil || charge <= 0 {
		return
	}
	b.archiveBrowseFailedCandidates = append(b.archiveBrowseFailedCandidates, archiveBrowseFailedCandidate{
		cleanup: func() error { return index.close(b.archiveBrowseTempStore) },
		charge:  charge,
		err:     cleanupErr,
	})
}

func (b *Browser) retainFailedArchiveBrowseCleanup(cleanup func() error, charge int64, cleanupErr error) {
	if b == nil || cleanup == nil || charge <= 0 {
		return
	}
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseFailedCandidates = append(b.archiveBrowseFailedCandidates, archiveBrowseFailedCandidate{cleanup: cleanup, charge: charge, err: cleanupErr})
	b.archiveBrowseMutex.Unlock()
}

func (b *Browser) retryFailedArchiveBrowseCandidates() {
	if b == nil {
		return
	}
	b.archiveBrowseMutex.Lock()
	candidates := b.archiveBrowseFailedCandidates
	b.archiveBrowseFailedCandidates = nil
	b.archiveBrowseMutex.Unlock()
	failed := make([]archiveBrowseFailedCandidate, 0)
	for _, candidate := range candidates {
		if err := candidate.cleanup(); err != nil {
			candidate.err = err
			failed = append(failed, candidate)
			continue
		}
		b.releaseArchiveBrowseIndexCharge(candidate.charge)
	}
	if len(failed) > 0 {
		b.archiveBrowseMutex.Lock()
		b.archiveBrowseFailedCandidates = append(b.archiveBrowseFailedCandidates, failed...)
		b.archiveBrowseMutex.Unlock()
	}
}

func (b *Browser) releaseFailedArchiveBrowseCandidatesAfterRootCleanup() {
	b.archiveBrowseMutex.Lock()
	candidates := b.archiveBrowseFailedCandidates
	b.archiveBrowseFailedCandidates = nil
	for _, candidate := range candidates {
		b.archiveBrowseIndexBytes -= candidate.charge
	}
	b.archiveBrowseMutex.Unlock()
}

func (b *Browser) settlePromotedArchiveBrowseIndex(session *archiveBrowseSession, size int64) {
	charge := archiveBrowsePublishedChargeWithQuota(size, b.archiveIndexQuota())
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseIndexBytes += charge - b.archiveIndexQuota()
	session.IndexCharge = charge
	b.archiveBrowseMutex.Unlock()
}

var _ archiveBrowseIndexBuildBackend = (*adaptiveArchiveBrowseIndexBuilder)(nil)
