package fsbrowser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"syscall"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

var (
	virtualResultEntriesBucket = []byte("entries")
	virtualResultMetaBucket    = []byte("meta")
)

type storedVirtualResultEntry struct {
	RowID uint64    `json:"rowId"`
	Entry FileEntry `json:"entry"`
}

type virtualResultStoreHooks struct {
	beforeAppend            func() error
	beforeAppendPublish     func()
	beforePage              func() error
	beforeSortBuild         func() error
	beforeSortPublish       func() error
	beforeSortFacadePublish func()
	beforeSortCleanup       func() error
	beforeSettlement        func() error
	afterWorkspaceAdmission func(string)
	afterFreezeSnapshot     func()
	beforeClose             func() error
	beforeRemove            func() error
	beforePromotion         func(virtualResultPromotionStage) error
}

type virtualResultPromotionStage string

const (
	virtualResultPromotionRootCreate     virtualResultPromotionStage = "root_create"
	virtualResultPromotionRootChmod      virtualResultPromotionStage = "root_chmod"
	virtualResultPromotionRootRemove     virtualResultPromotionStage = "root_remove"
	virtualResultPromotionCandidate      virtualResultPromotionStage = "candidate"
	virtualResultPromotionDatabaseCreate virtualResultPromotionStage = "database_create"
	virtualResultPromotionDatabaseChmod  virtualResultPromotionStage = "database_chmod"
	virtualResultPromotionDatabaseOpen   virtualResultPromotionStage = "database_open"
	virtualResultPromotionDatabaseInit   virtualResultPromotionStage = "database_init"
	virtualResultPromotionImport         virtualResultPromotionStage = "import"
	virtualResultPromotionValidate       virtualResultPromotionStage = "validate"
	virtualResultPromotionPublish        virtualResultPromotionStage = "publish"
	virtualResultPromotionRemove         virtualResultPromotionStage = "remove"
)

// virtualResultSession is the stable logical facade. Its identity, descriptor,
// ownership and selection state survive a memory-to-disk backing publication.
type virtualResultSession struct {
	id, generation                          string
	manager                                 *virtualResultManager
	hooks                                   virtualResultStoreHooks
	dataMutex                               sync.RWMutex // backing lookup and use
	mutex                                   sync.Mutex   // facade metadata/lifecycle
	leaseCond                               *sync.Cond
	closeDone                               chan struct{}
	closeErr, cleanupErr                    error
	nonRetryableCloseErr, retryableCloseErr error
	leases                                  int
	closing, closed, finalized              bool
	backing                                 virtualResultBacking
	backingKind                             virtualResultBackingKind
	memoryReservationKey                    string
	workspaceReservedBytes                  int64
	promotionCount                          uint64
	path                                    string   // backing path; empty for memory
	db                                      *bolt.DB // disk-only compatibility/test seam
	quota                                   int64
	chargedBytes                            int64
	totalCount, fileCount, directoryCount   uint64
	knownFileBytes                          int64
	eligibleCount                           uint64
	eligibleFileBytes                       int64
	partial, truncated                      bool
	pathValue, displayPath, locationKind    string
	parentPath, parentDisplayPath           string
	parentFocusPath                         string
	pathSegments                            []PathSegment
	persistable                             bool
	orderVersion                            uint64
	sort                                    VirtualResultSort
	sortMutex                               sync.Mutex // facade mutation/promotion gate
}

type virtualResultLease struct {
	session *virtualResultSession
	once    sync.Once
}

func newMemoryVirtualResultSession(sessionID, generation string, quota int64) *virtualResultSession {
	backing := newMemoryVirtualResultBacking()
	session := &virtualResultSession{
		id: sessionID, generation: generation, quota: quota,
		backing: backing, backingKind: virtualResultBackingMemory,
		memoryReservationKey: "virtual-result:" + generation,
		closeDone:            make(chan struct{}),
	}
	session.leaseCond = sync.NewCond(&session.mutex)
	return session
}

// openBboltVirtualResultSession remains a package-private forced-disk test seam.
func openBboltVirtualResultSession(root, sessionID, generation string, quota int64) (*virtualResultSession, error) {
	backing, err := openBboltVirtualResultBacking(root, quota)
	if err != nil {
		return nil, err
	}
	session := newMemoryVirtualResultSession(sessionID, generation, quota)
	session.backing = backing
	session.backingKind = virtualResultBackingDisk
	session.path = backing.path
	session.db = backing.db
	return session, nil
}

func (l *virtualResultLease) Release() {
	if l == nil || l.session == nil {
		return
	}
	l.once.Do(func() {
		l.session.mutex.Lock()
		l.session.leases--
		l.session.leaseCond.Broadcast()
		l.session.mutex.Unlock()
	})
}

func storageError(op string, err error) error {
	if err == nil {
		return nil
	}
	var classified *VirtualResultError
	if errors.As(err, &classified) {
		// Preserve an established storage classification across higher-level
		// promotion/import context. Keeping the original error as the cause also
		// retains joined cleanup detail without exposing backing paths.
		return &VirtualResultError{Code: classified.Code, Op: op, Err: err}
	}
	code := VirtualResultStorageFailure
	if errors.Is(err, syscall.ENOSPC) {
		code = VirtualResultDiskExhausted
	}
	if errors.Is(err, berrors.ErrMaxSizeReached) {
		code = VirtualResultQuotaExceeded
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &VirtualResultError{Code: code, Op: op, Err: err}
}

const virtualResultPrivatePathPlaceholder = "<private temporary result storage>"

// redactVirtualResultPrivatePaths preserves error identity and typed codes for
// internal handling while ensuring the rendered form is safe for Wails and
// shutdown logs. Callers pass only app-owned temporary roots/artifacts; user
// filesystem paths remain useful and are not broadly scrubbed.
func redactVirtualResultPrivatePaths(err error, privatePaths ...string) error {
	if err == nil {
		return nil
	}
	paths := make([]string, 0, len(privatePaths))
	for _, value := range privatePaths {
		value = strings.TrimSpace(value)
		if value != "" {
			paths = append(paths, value)
		}
	}
	sort.Slice(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) })
	message := err.Error()
	for _, value := range paths {
		message = strings.ReplaceAll(message, value, virtualResultPrivatePathPlaceholder)
	}
	if message == err.Error() {
		return err
	}
	return &redactedVirtualResultError{message: message, err: err}
}

type redactedVirtualResultError struct {
	message string
	err     error
}

func (e *redactedVirtualResultError) Error() string { return e.message }
func (e *redactedVirtualResultError) Unwrap() error { return e.err }

func runVirtualResultPromotionHook(hooks virtualResultStoreHooks, stage virtualResultPromotionStage, op string) error {
	if hooks.beforePromotion == nil {
		return nil
	}
	if err := hooks.beforePromotion(stage); err != nil {
		return storageError(op, err)
	}
	return nil
}

func (s *virtualResultSession) Configure(path, displayPath, locationKind string) {
	s.mutex.Lock()
	s.pathValue, s.displayPath, s.locationKind = path, displayPath, locationKind
	s.mutex.Unlock()
}

func (s *virtualResultSession) ConfigurePathMetadata(parentPath, parentDisplayPath, parentFocusPath string, pathSegments []PathSegment, persistable bool) {
	s.mutex.Lock()
	s.parentPath, s.parentDisplayPath, s.parentFocusPath = parentPath, parentDisplayPath, parentFocusPath
	s.pathSegments = append([]PathSegment(nil), pathSegments...)
	s.persistable = persistable
	s.mutex.Unlock()
}

func (s *virtualResultSession) SetPartial(partial, truncated bool) {
	s.mutex.Lock()
	s.partial, s.truncated = partial, truncated
	s.mutex.Unlock()
}

func (s *virtualResultSession) Descriptor() VirtualResultDescriptor {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return VirtualResultDescriptor{
		SessionID: s.id, Generation: s.generation, Path: s.pathValue, DisplayPath: s.displayPath, LocationKind: s.locationKind,
		ParentPath: s.parentPath, ParentDisplayPath: s.parentDisplayPath, ParentFocusPath: s.parentFocusPath,
		PathSegments: append([]PathSegment(nil), s.pathSegments...), Persistable: s.persistable,
		TotalCount: s.totalCount, FileCount: s.fileCount, DirectoryCount: s.directoryCount, KnownFileBytes: s.knownFileBytes,
		Partial: s.partial, Truncated: s.truncated, OrderVersion: s.orderVersion, Sort: s.sort,
	}
}

func (s *virtualResultSession) SettlementUsage() (int64, int64, error) {
	lease, err := s.acquireLease()
	if err != nil {
		return 0, 0, err
	}
	defer lease.Release()
	s.dataMutex.RLock()
	backing := s.backing
	usage, headroom, err := backing.SettlementUsage(s.hooks)
	s.dataMutex.RUnlock()
	if s.manager != nil {
		err = s.manager.redactCandidateError(err, backing)
	}
	return usage, headroom, err
}

func (s *virtualResultSession) acquireLease() (*virtualResultLease, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.closing || s.closed {
		return nil, &VirtualResultError{Code: VirtualResultClosed, Op: "lease"}
	}
	s.leases++
	return &virtualResultLease{session: s}, nil
}

func prepareStoredVirtualResultRows(start uint64, entries []FileEntry) []storedVirtualResultEntry {
	rows := make([]storedVirtualResultEntry, len(entries))
	for i, entry := range entries {
		owned, _ := cloneFileEntryForResultStore(entry)
		rows[i] = storedVirtualResultEntry{RowID: start + uint64(i), Entry: owned}
	}
	return rows
}

func (s *virtualResultSession) Append(entries []FileEntry) (VirtualResultAppendResult, error) {
	s.sortMutex.Lock()
	defer s.sortMutex.Unlock()
	lease, err := s.acquireLease()
	if err != nil {
		return VirtualResultAppendResult{}, err
	}
	defer lease.Release()
	if len(entries) == 0 {
		return VirtualResultAppendResult{RowIDs: []uint64{}}, nil
	}
	s.mutex.Lock()
	if s.finalized {
		s.mutex.Unlock()
		return VirtualResultAppendResult{}, storageError("append", errors.New("cannot append after finalizing result storage"))
	}
	if s.sort.Column != "" {
		s.mutex.Unlock()
		return VirtualResultAppendResult{}, storageError("append", errors.New("cannot append after publishing a sort order"))
	}
	start := s.totalCount + 1
	s.mutex.Unlock()
	rows := prepareStoredVirtualResultRows(start, entries)
	if s.hooks.beforeAppend != nil {
		if err := s.hooks.beforeAppend(); err != nil {
			typed := storageError("append", err)
			if s.manager != nil {
				typed = s.manager.redactCandidateError(typed, nil)
			}
			return VirtualResultAppendResult{}, typed
		}
	}

	s.dataMutex.Lock()
	backing := s.backing
	if backing.Kind() == virtualResultBackingMemory {
		projected := backing.ProjectedAppendBytes(rows)
		if s.manager == nil || !s.manager.memory.TryReplace(s.memoryReservationKey, projected) {
			s.dataMutex.Unlock()
			return s.promoteAndAppendLocked(rows)
		}
	}
	accepted, appendErr := backing.AppendRows(rows)
	if s.hooks.beforeAppendPublish != nil {
		s.hooks.beforeAppendPublish()
	}
	result, err := s.finishAppendLocked(rows, accepted, appendErr)
	s.dataMutex.Unlock()
	return result, err
}

// finishAppendLocked publishes facade metadata while dataMutex is held
// exclusively, keeping rows/backing and their descriptor counts atomic to Page.
func (s *virtualResultSession) finishAppendLocked(rows []storedVirtualResultEntry, accepted int, appendErr error) (VirtualResultAppendResult, error) {
	if accepted < 0 {
		accepted = 0
	}
	if accepted > len(rows) {
		accepted = len(rows)
	}
	result := VirtualResultAppendResult{RowIDs: make([]uint64, accepted), Truncated: accepted != len(rows)}
	s.mutex.Lock()
	for i, row := range rows[:accepted] {
		result.RowIDs[i] = row.RowID
		s.totalCount++
		if row.Entry.IsDir {
			s.directoryCount++
		} else {
			s.fileCount++
			if row.Entry.SizeBytes > 0 {
				s.knownFileBytes += row.Entry.SizeBytes
			}
		}
		if virtualResultOperationEligible(row.Entry) {
			s.eligibleCount++
			if !row.Entry.IsDir && row.Entry.SizeBytes > 0 {
				s.eligibleFileBytes += row.Entry.SizeBytes
			}
		}
	}
	if accepted != len(rows) {
		s.partial, s.truncated = true, true
	}
	if disk, ok := s.backing.(*bboltVirtualResultBacking); ok {
		disk.mutex.Lock()
		s.chargedBytes = disk.chargedBytes
		disk.mutex.Unlock()
	} else {
		s.chargedBytes = s.backing.RetainedBytes()
	}
	s.mutex.Unlock()
	if appendErr != nil {
		return result, appendErr
	}
	if accepted != len(rows) {
		return result, &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: "append", Err: errors.New("session result quota reached")}
	}
	return result, nil
}

func (s *virtualResultSession) promoteAndAppendLocked(rows []storedVirtualResultEntry) (VirtualResultAppendResult, error) {
	candidate, err := s.promoteCandidateLocked()
	if err != nil {
		return VirtualResultAppendResult{}, err
	}
	accepted, appendErr := candidate.AppendRows(rows)
	if appendErr != nil && !IsVirtualResultError(appendErr, VirtualResultQuotaExceeded) {
		appendErr = s.manager.redactCandidateError(appendErr, candidate)
		return VirtualResultAppendResult{}, joinVirtualResultErrors(appendErr, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	s.mutex.Lock()
	expectedCount := s.totalCount + uint64(accepted)
	s.mutex.Unlock()
	if err := candidate.Validate(expectedCount, nil, nil); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		return VirtualResultAppendResult{}, joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	for _, expected := range rows[:accepted] {
		actual, err := candidate.Row(expected.RowID)
		if err != nil || !reflect.DeepEqual(actual, expected.Entry) {
			if err == nil {
				err = errors.New("promotion candidate appended row contents differ from source")
			}
			primary := s.manager.redactCandidateError(storageError("validate promotion candidate", err), candidate)
			return VirtualResultAppendResult{}, joinVirtualResultErrors(primary, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
		}
	}
	var result VirtualResultAppendResult
	if err := s.publishDiskCandidateLocked(candidate, func() {
		if s.hooks.beforeAppendPublish != nil {
			s.hooks.beforeAppendPublish()
		}
		result, appendErr = s.finishAppendLocked(rows, accepted, appendErr)
	}); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		var postPublish *virtualResultPostPublishSettlementError
		if errors.As(err, &postPublish) {
			return result, err
		}
		return VirtualResultAppendResult{}, joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	return result, appendErr
}

func (s *virtualResultSession) promoteCandidateLocked() (*bboltVirtualResultBacking, error) {
	if s.manager != nil {
		s.manager.recordPromotionAttempt()
	}
	s.dataMutex.RLock()
	memory, ok := s.backing.(*memoryVirtualResultBacking)
	s.dataMutex.RUnlock()
	if !ok {
		return nil, storageError("promote", errors.New("memory backing is no longer authoritative"))
	}
	if err := runVirtualResultPromotionHook(s.hooks, virtualResultPromotionCandidate, "create promotion candidate"); err != nil {
		return nil, err
	}
	candidate, err := s.manager.openDiskCandidate(s.id)
	if err != nil {
		return nil, err
	}
	if err := runVirtualResultPromotionHook(s.hooks, virtualResultPromotionImport, "import promotion candidate"); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		return nil, joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	var importErr error
	importDigest := sha256.New()
	batch := make([]storedVirtualResultEntry, 0, 256)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		accepted, err := candidate.AppendRows(batch)
		if err != nil || accepted != len(batch) {
			if err == nil {
				err = errors.New("promotion candidate rejected imported rows")
			}
			return err
		}
		batch = batch[:0]
		return nil
	}
	if err := memory.AllRows(func(rowID uint64, entry FileEntry) error {
		stored := storedVirtualResultEntry{RowID: rowID, Entry: entry}
		if err := updateVirtualResultRowsDigest(importDigest, stored); err != nil {
			return err
		}
		batch = append(batch, stored)
		if len(batch) == cap(batch) {
			return flush()
		}
		return nil
	}); err != nil {
		importErr = err
	} else {
		importErr = flush()
	}
	var expectedOrder []uint64
	if importErr == nil {
		expectedOrder, err = memory.Order()
		if err != nil {
			importErr = err
		} else {
			importErr = candidate.ImportOrder(expectedOrder)
		}
	}
	if importErr != nil {
		primary := s.manager.redactCandidateError(storageError("import promotion candidate", importErr), candidate)
		return nil, joinVirtualResultErrors(primary, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	if err := runVirtualResultPromotionHook(s.hooks, virtualResultPromotionValidate, "validate promotion candidate"); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		return nil, joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	if err := candidate.Validate(memory.rowCount, expectedOrder, importDigest.Sum(nil)); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		return nil, joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	return candidate, nil
}

func (s *virtualResultSession) publishDiskCandidateLocked(candidate *bboltVirtualResultBacking, publishFacade func()) error {
	if err := runVirtualResultPromotionHook(s.hooks, virtualResultPromotionPublish, "publish promotion candidate"); err != nil {
		return err
	}
	s.dataMutex.Lock()
	old, ok := s.backing.(*memoryVirtualResultBacking)
	// The caller holds a session lease and the mutation gate. Close waits for
	// both, so lifecycle fields need not (and must not) be read under dataMutex.
	if !ok {
		s.dataMutex.Unlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "publish promotion"}
	}
	s.backing = candidate
	s.backingKind = virtualResultBackingDisk
	s.path = candidate.path
	s.db = candidate.db
	s.promotionCount++
	if publishFacade != nil {
		publishFacade()
	}
	s.dataMutex.Unlock()
	_ = old.Close(virtualResultStoreHooks{})
	if s.manager != nil {
		s.manager.memory.Release(s.memoryReservationKey)
		s.manager.recordPromotionSuccess()
		s.mutex.Lock()
		finalized := s.finalized
		s.mutex.Unlock()
		if finalized {
			if err := s.manager.settleFinalizedSessionLocked(s); err != nil {
				return &virtualResultPostPublishSettlementError{err: err}
			}
		}
	}
	return nil
}

func (s *virtualResultSession) promoteLocked() error {
	s.dataMutex.RLock()
	if s.backing.Kind() == virtualResultBackingDisk {
		s.dataMutex.RUnlock()
		return nil
	}
	s.dataMutex.RUnlock()
	candidate, err := s.promoteCandidateLocked()
	if err != nil {
		return err
	}
	if err := s.publishDiskCandidateLocked(candidate, nil); err != nil {
		err = s.manager.redactCandidateError(err, candidate)
		var postPublish *virtualResultPostPublishSettlementError
		if errors.As(err, &postPublish) {
			return err
		}
		return joinVirtualResultErrors(err, s.manager.cleanupCandidate(s.id, candidate, s.hooks))
	}
	return nil
}

func (s *virtualResultSession) Page(request VirtualResultPageRequest) (VirtualResultPage, error) {
	lease, err := s.acquireLease()
	if err != nil {
		return VirtualResultPage{}, err
	}
	defer lease.Release()
	return s.pageWithLease(request)
}

func (s *virtualResultSession) pageWithLease(request VirtualResultPageRequest) (VirtualResultPage, error) {
	limit := request.Limit
	if limit <= 0 {
		limit = virtualResultDefaultPage
	}
	if limit > virtualResultMaximumPage {
		limit = virtualResultMaximumPage
	}
	if s.hooks.beforePage != nil {
		if err := s.hooks.beforePage(); err != nil {
			typed := storageError("page", err)
			if s.manager != nil {
				typed = s.manager.redactCandidateError(typed, nil)
			}
			return VirtualResultPage{}, typed
		}
	}
	s.dataMutex.RLock()
	s.mutex.Lock()
	generation, orderVersion, sortValue, total := s.generation, s.orderVersion, s.sort, s.totalCount
	s.mutex.Unlock()
	if request.ExpectedGeneration != "" && request.ExpectedGeneration != generation {
		s.dataMutex.RUnlock()
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "page"}
	}
	if request.ExpectedOrder != orderVersion || normalizeVirtualSort(request.Sort) != sortValue {
		s.dataMutex.RUnlock()
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "page"}
	}
	rows, err := s.backing.Page(request.Offset, limit)
	s.dataMutex.RUnlock()
	if err != nil {
		return VirtualResultPage{}, err
	}
	page := VirtualResultPage{SessionID: s.id, Generation: generation, OrderVersion: orderVersion, Offset: request.Offset, TotalCount: total, Rows: rows}
	if request.SelectionToken != "" && s.manager != nil {
		selection, err := s.manager.selection(request.SelectionToken, s)
		if err != nil {
			return VirtualResultPage{}, err
		}
		selection.mutex.Lock()
		page.SelectionVersion = selection.version
		for i := range page.Rows {
			page.Rows[i].Selected = virtualResultOperationEligible(page.Rows[i].Entry) && selection.selectedLocked(page.Rows[i].RowID)
		}
		selection.mutex.Unlock()
	}
	return page, nil
}

func (s *virtualResultSession) BuildSort(ctx context.Context, requested VirtualResultSort) (VirtualResultDescriptor, error) {
	lease, err := s.acquireLease()
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	defer lease.Release()
	s.sortMutex.Lock()
	defer s.sortMutex.Unlock()
	sortValue := normalizeVirtualSort(requested)
	if sortValue.Column == "" {
		return s.Descriptor(), nil
	}
	var cleanupWarningErr error
	s.dataMutex.Lock()
	backing := s.backing
	reservedMemorySort := false
	if backing.Kind() == virtualResultBackingMemory {
		projected := backing.ProjectedSortBytes()
		if s.manager != nil && !s.manager.memory.TryReplace(s.memoryReservationKey, projected) {
			s.dataMutex.Unlock()
			if err := s.promoteLocked(); err != nil {
				var postPublish *virtualResultPostPublishSettlementError
				if !errors.As(err, &postPublish) {
					return VirtualResultDescriptor{}, err
				}
				cleanupWarningErr = joinVirtualResultErrors(cleanupWarningErr, err)
			}
			s.dataMutex.Lock()
			backing = s.backing
		} else if s.manager != nil {
			reservedMemorySort = true
		}
	}
	err = backing.BuildSort(ctx, sortValue, s.hooks)
	var publishedCleanup *virtualResultPostPublishCleanupError
	if err != nil && !errors.As(err, &publishedCleanup) {
		if reservedMemorySort {
			s.manager.memory.Reconcile(s.memoryReservationKey, backing.RetainedBytes())
		}
		s.dataMutex.Unlock()
		if s.manager != nil {
			err = s.manager.redactCandidateError(err, backing)
		}
		return VirtualResultDescriptor{}, joinVirtualResultErrors(err, cleanupWarningErr)
	}
	if reservedMemorySort {
		s.manager.memory.Reconcile(s.memoryReservationKey, backing.RetainedBytes())
	}
	if s.hooks.beforeSortFacadePublish != nil {
		s.hooks.beforeSortFacadePublish()
	}
	s.mutex.Lock()
	s.orderVersion++
	s.sort = sortValue
	if publishedCleanup != nil {
		cleanupErr := publishedCleanup.err
		if s.manager != nil {
			cleanupErr = s.manager.redactCandidateError(cleanupErr, backing)
		}
		s.cleanupErr = joinVirtualResultErrors(s.cleanupErr, cleanupErr)
		cleanupWarningErr = cleanupErr
	}
	finalized := s.finalized
	s.mutex.Unlock()
	s.dataMutex.Unlock()
	if finalized && s.manager != nil {
		cleanupWarningErr = joinVirtualResultErrors(cleanupWarningErr, s.manager.settleFinalizedSessionLocked(s))
	}
	descriptor := s.Descriptor()
	descriptor.CleanupWarning = virtualResultCleanupWarning(cleanupWarningErr)
	return descriptor, nil
}

func (s *virtualResultSession) row(rowID uint64) (FileEntry, error) {
	s.dataMutex.RLock()
	entry, err := s.backing.Row(rowID)
	s.dataMutex.RUnlock()
	return entry, err
}

func (s *virtualResultSession) allRows(fn func(uint64, FileEntry) error) error {
	s.dataMutex.RLock()
	err := s.backing.AllRows(fn)
	s.dataMutex.RUnlock()
	return err
}

func (s *virtualResultSession) recordCleanupError(err error) {
	if err == nil {
		return
	}
	s.mutex.Lock()
	s.cleanupErr = joinVirtualResultErrors(s.cleanupErr, err)
	s.mutex.Unlock()
}

func (s *virtualResultSession) Close() error {
	s.mutex.Lock()
	if s.closed {
		err := s.closeErr
		s.mutex.Unlock()
		return err
	}
	if s.closing {
		done := s.closeDone
		s.mutex.Unlock()
		<-done
		s.mutex.Lock()
		err := s.closeErr
		s.mutex.Unlock()
		return err
	}
	s.closing = true
	for s.leases > 0 {
		s.leaseCond.Wait()
	}
	s.mutex.Unlock()
	s.sortMutex.Lock()
	err := s.closeStore()
	s.sortMutex.Unlock()
	s.mutex.Lock()
	s.closed = true
	s.closeErr = err
	close(s.closeDone)
	s.mutex.Unlock()
	if s.manager != nil {
		s.manager.sessionClosed(s, err)
	}
	return err
}

func (s *virtualResultSession) closeStore() error {
	s.mutex.Lock()
	nonRetryable := s.cleanupErr
	s.mutex.Unlock()
	s.dataMutex.Lock()
	backing := s.backing
	s.backing = nil
	s.db = nil
	s.path = ""
	s.dataMutex.Unlock()
	if backing != nil {
		if disk, ok := backing.(*bboltVirtualResultBacking); ok && s.manager != nil {
			candidateErr := s.manager.cleanupCandidate(s.id, disk, s.hooks)
			if disk.Removed() {
				nonRetryable = joinVirtualResultErrors(nonRetryable, candidateErr)
			} else {
				s.mutex.Lock()
				s.retryableCloseErr = s.manager.redactCandidateError(candidateErr, backing)
				s.mutex.Unlock()
			}
		} else {
			nonRetryable = joinVirtualResultErrors(nonRetryable, backing.Close(s.hooks))
		}
	}
	if s.manager != nil {
		nonRetryable = s.manager.redactCandidateError(nonRetryable, backing)
	}
	s.mutex.Lock()
	s.nonRetryableCloseErr = nonRetryable
	retryable := s.retryableCloseErr
	s.mutex.Unlock()
	return joinVirtualResultErrors(nonRetryable, retryable)
}

func (s *virtualResultSession) backingDiagnostics() virtualResultBackingDiagnostics {
	s.dataMutex.RLock()
	diagnostics := virtualResultBackingDiagnostics{Kind: s.backingKind, PromotionCount: s.promotionCount}
	if s.backing != nil {
		diagnostics.RetainedBytes = s.backing.RetainedBytes()
		diagnostics.Path = s.backing.Path()
		if diagnostics.Path != "" {
			if info, err := os.Stat(diagnostics.Path); err == nil {
				diagnostics.AllocatedBytes = info.Size()
			}
		}
	}
	s.dataMutex.RUnlock()
	if s.manager != nil {
		if s.manager.memory != nil {
			diagnostics.MemoryReservation = s.manager.memory.Reservation(s.memoryReservationKey)
		}
		diagnostics.DiskReservation = s.manager.diskReservation(s.id)
		diagnostics.SelectionBytes = s.manager.selectionRetainedBytes(s)
	}
	return diagnostics
}

type virtualResultBackingDiagnostics struct {
	Kind              virtualResultBackingKind
	RetainedBytes     int64
	AllocatedBytes    int64
	MemoryReservation int64
	DiskReservation   int64
	SelectionBytes    int64
	Path              string
	PromotionCount    uint64
}

func joinVirtualResultErrors(current, next error) error {
	if current == nil {
		return next
	}
	if next == nil {
		return current
	}
	return errors.Join(current, next)
}

func virtualResultCleanupWarning(err error) *VirtualResultCleanupWarning {
	if err == nil {
		return nil
	}
	code := VirtualResultStorageFailure
	var classified *VirtualResultError
	if errors.As(err, &classified) {
		code = classified.Code
	}
	return &VirtualResultCleanupWarning{Code: code, Message: err.Error()}
}

func virtualResultCleanupWarningError(op string, warning *VirtualResultCleanupWarning) error {
	if warning == nil {
		return nil
	}
	return &VirtualResultError{Code: warning.Code, Op: op, Err: errors.New(warning.Message)}
}

func decodeStoredVirtualResultEntry(value []byte) (storedVirtualResultEntry, error) {
	var stored storedVirtualResultEntry
	if len(value) == 0 {
		return stored, errors.New("stored entry is missing")
	}
	if err := json.Unmarshal(value, &stored); err != nil {
		return stored, err
	}
	return stored, nil
}

func normalizeVirtualSort(value VirtualResultSort) VirtualResultSort {
	if strings.TrimSpace(value.Column) == "" {
		return VirtualResultSort{}
	}
	return VirtualResultSort{Column: string(normalizeSortColumn(value.Column)), Direction: string(normalizeSortDirection(value.Direction))}
}

func virtualResultCompositeKey(stored storedVirtualResultEntry, sortValue VirtualResultSort) []byte {
	entry := stored.Entry
	if entry.IsParent {
		return append([]byte{0}, uint64Key(stored.RowID)...)
	}
	column := SortColumn(sortValue.Column)
	key := make([]byte, 0, 32)
	if field := metadataFieldsForSort(column); field != 0 {
		key = append(key, metadataSortRank(entry, field)+1)
	}
	category := byte(2)
	if entry.IsDir {
		category = 1
	}
	key = append(key, category)
	primary := virtualResultPrimaryKey(entry, column)
	if SortDirection(sortValue.Direction) == SortDescending {
		for i := range primary {
			primary[i] = ^primary[i]
		}
	}
	key = append(key, primary...)
	key = append(key, encodeVirtualResultString(strings.ToLower(entry.Name))...)
	key = append(key, encodeVirtualResultString(entry.Path)...)
	key = append(key, uint64Key(stored.RowID)...)
	return key
}

func virtualResultPrimaryKey(entry FileEntry, column SortColumn) []byte {
	switch column {
	case SortSize:
		return sortableInt64(entry.SizeBytes)
	case SortModified:
		return sortableInt64(entry.ModifiedUnixMillis)
	case SortBaseName:
		return encodeVirtualResultString(strings.ToLower(entryBaseName(entry)))
	case SortExtension:
		return encodeVirtualResultString(strings.ToLower(entry.Extension))
	case SortKind:
		return encodeVirtualResultString(strings.ToLower(entry.Kind))
	case SortAttributes:
		return encodeVirtualResultString(strings.ToLower(entryAttributes(entry)))
	case SortSymlinkTarget:
		return encodeVirtualResultString(strings.ToLower(entry.SymlinkTarget))
	case SortPath:
		return encodeVirtualResultString(strings.ToLower(entrySortablePath(entry)))
	case SortParentFolder:
		return encodeVirtualResultString(strings.ToLower(entryParentFolder(entry)))
	case SortLocation:
		return encodeVirtualResultString(strings.ToLower(entry.LocationKind))
	case SortCreated:
		return sortableInt64(entry.Metadata.CreatedUnixMillis)
	case SortChanged:
		return sortableInt64(entry.Metadata.ChangedUnixMillis)
	case SortAccessed:
		return sortableInt64(entry.Metadata.AccessedUnixMillis)
	case SortUID:
		return uint64Key(uint64(entry.Metadata.UID))
	case SortGID:
		return uint64Key(uint64(entry.Metadata.GID))
	case SortMode, SortPermissions:
		return uint64Key(uint64(entry.Metadata.POSIXMode))
	case SortCompressedSize:
		return sortableInt64(entry.Metadata.CompressedSizeBytes)
	case SortCompressionRatio:
		return sortableFloat64(entryCompressionRatio(entry))
	default:
		return encodeVirtualResultString(strings.ToLower(entry.Name))
	}
}

func encodeVirtualResultString(value string) []byte {
	encoded := make([]byte, 0, len(value)+2)
	for _, b := range []byte(value) {
		if b == 0 {
			encoded = append(encoded, 0, 0xff)
		} else {
			encoded = append(encoded, b)
		}
	}
	return append(encoded, 0, 0)
}

func sortableInt64(value int64) []byte { return uint64Key(uint64(value) ^ (uint64(1) << 63)) }
func sortableFloat64(value float64) []byte {
	bits := math.Float64bits(value)
	if bits&(uint64(1)<<63) != 0 {
		bits = ^bits
	} else {
		bits ^= uint64(1) << 63
	}
	return uint64Key(bits)
}
func uint64Key(value uint64) []byte {
	key := make([]byte, 8)
	binary.BigEndian.PutUint64(key, value)
	return key
}

func randomVirtualResultToken(prefix string) (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", storageError("create token", err)
	}
	return prefix + "-" + hex.EncodeToString(value), nil
}
