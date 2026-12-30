package fsbrowser

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

type virtualResultSelection struct {
	mutex             sync.Mutex
	token             string
	session           *virtualResultSession
	version           uint64
	defaultSelected   bool
	exceptions        rowIDBitset
	selectedCount     uint64
	selectedFileBytes int64
	ownsSession       bool
}

type frozenOperationSelection struct {
	ref             OperationSelectionRef
	summary         OperationSourceSummary
	session         *virtualResultSession
	lease           *virtualResultLease
	defaultSelected bool
	exceptions      rowIDBitset
	maxRowID        uint64
	operationKind   string
	cleanupWarning  *VirtualResultCleanupWarning
	orderedEntries  []FileEntry
	ownsSession     bool
	once            sync.Once
	releaseErr      error
}

// FreezeMultiRenameSelection binds both selection and published order. It
// materializes only selected entries while holding the sort gate; later panel
// sorts therefore cannot change counter order or membership in the rename
// session.
func (m *virtualResultManager) FreezeMultiRenameSelection(request FreezeOperationSelectionRequest) (OperationSelectionRef, OperationSourceSummary, error) {
	m.mutex.Lock()
	selection := m.selections[strings.TrimSpace(request.Token)]
	if selection == nil {
		m.mutex.Unlock()
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "freeze multi-rename selection"}
	}
	lease, err := selection.session.acquireLease()
	if err == nil {
		m.owners[selection.session.id]++
	}
	m.mutex.Unlock()
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, err
	}
	release := func(primary error) (OperationSelectionRef, OperationSourceSummary, error) {
		return OperationSelectionRef{}, OperationSourceSummary{}, joinVirtualResultErrors(primary, releaseFrozenSessionOwner(selection.session, lease))
	}

	selection.session.sortMutex.Lock()
	descriptor := selection.session.Descriptor()
	if strings.TrimSpace(request.ExpectedGeneration) == "" || request.ExpectedGeneration != descriptor.Generation {
		selection.session.sortMutex.Unlock()
		return release(&VirtualResultError{Code: VirtualResultStaleGeneration, Op: "freeze multi-rename selection"})
	}
	if request.ExpectedOrder != descriptor.OrderVersion || normalizeVirtualSort(request.Sort) != descriptor.Sort {
		selection.session.sortMutex.Unlock()
		return release(&VirtualResultError{Code: VirtualResultStaleOrder, Op: "freeze multi-rename selection"})
	}
	selection.mutex.Lock()
	if request.ExpectedVersion != selection.version {
		selection.mutex.Unlock()
		selection.session.sortMutex.Unlock()
		return release(&VirtualResultError{Code: VirtualResultStaleSelection, Op: "freeze multi-rename selection"})
	}
	defaultSelected, exceptions, version, selectedCount := selection.defaultSelected, selection.exceptions.clone(), selection.version, selection.selectedCount
	selection.mutex.Unlock()
	if selectedCount > multiRenameSelectionLimit {
		selection.session.sortMutex.Unlock()
		return release(&VirtualResultError{Code: VirtualResultStorageFailure, Op: "freeze multi-rename selection", Err: fmt.Errorf("multi-rename is limited to %d selected items", multiRenameSelectionLimit)})
	}

	ordered := make([]FileEntry, 0, selectedCount)
	for offset := uint64(0); offset < descriptor.TotalCount; {
		page, pageErr := selection.session.pageWithLease(VirtualResultPageRequest{
			ExpectedGeneration: descriptor.Generation,
			ExpectedOrder:      descriptor.OrderVersion,
			Offset:             offset,
			Limit:              virtualResultMaximumPage,
			Sort:               descriptor.Sort,
		})
		if pageErr != nil {
			selection.session.sortMutex.Unlock()
			return release(pageErr)
		}
		if len(page.Rows) == 0 {
			break
		}
		for _, row := range page.Rows {
			if selectedWithState(defaultSelected, exceptions, row.RowID) && virtualResultOperationEligibleForKind(row.Entry, operationSelectionKindMultiRename) {
				ordered = append(ordered, row.Entry)
			}
		}
		offset += uint64(len(page.Rows))
	}
	selection.session.sortMutex.Unlock()
	if len(ordered) == 0 {
		return release(&VirtualResultError{Code: VirtualResultNotFound, Op: "freeze multi-rename selection", Err: errors.New("selection is empty")})
	}
	refID, err := randomVirtualResultToken("operation-selection")
	if err != nil {
		return release(err)
	}
	ref := OperationSelectionRef{ID: refID, SessionID: selection.session.id, Generation: descriptor.Generation, SelectionVersion: version, OrderVersion: descriptor.OrderVersion, Sort: descriptor.Sort}
	frozen := &frozenOperationSelection{ref: ref, session: selection.session, lease: lease, operationKind: operationSelectionKindMultiRename, ownsSession: true, orderedEntries: ordered}
	summary := OperationSourceSummary{Preview: make([]CopySource, 0, operationSourcePreviewLimit), AffectedRoot: TrimPathStart(request.AffectedRootPath)}
	for _, entry := range ordered {
		addFrozenSummaryEntry(&summary, entry)
	}
	summary.SourcesTruncated = summary.SourceCount > uint64(len(summary.Preview))
	frozen.summary = summary
	m.mutex.Lock()
	if m.closing || m.sessions[selection.session.id] != selection.session {
		m.mutex.Unlock()
		return release(&VirtualResultError{Code: VirtualResultClosed, Op: "freeze multi-rename selection"})
	}
	m.frozen[refID] = frozen
	m.mutex.Unlock()
	return ref, summary, nil
}

func (m *virtualResultManager) selectionRetainedBytes(session *virtualResultSession) int64 {
	if m == nil || session == nil {
		return 0
	}
	m.mutex.Lock()
	selections := make([]*virtualResultSelection, 0)
	for _, selection := range m.selections {
		if selection.session == session {
			selections = append(selections, selection)
		}
	}
	frozenSelections := make([]*frozenOperationSelection, 0)
	for _, frozen := range m.frozen {
		if frozen.session == session {
			frozenSelections = append(frozenSelections, frozen)
		}
	}
	m.mutex.Unlock()
	var retained int64
	for _, selection := range selections {
		selection.mutex.Lock()
		retained += int64(cap(selection.exceptions)) * 8
		selection.mutex.Unlock()
	}
	for _, frozen := range frozenSelections {
		// Frozen state is immutable after publication.
		retained += int64(cap(frozen.exceptions)) * 8
	}
	return retained
}

func (m *virtualResultManager) CreateSelection(sessionID, expectedGeneration string) (VirtualResultSelectionSnapshot, error) {
	m.mutex.Lock()
	session := m.sessions[sessionID]
	if session == nil {
		m.mutex.Unlock()
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "create selection"}
	}
	lease, err := session.acquireLease()
	m.mutex.Unlock()
	if err != nil {
		return VirtualResultSelectionSnapshot{}, err
	}
	defer lease.Release()
	if strings.TrimSpace(expectedGeneration) == "" || expectedGeneration != session.generation {
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "create selection"}
	}
	token, err := randomVirtualResultToken("selection")
	if err != nil {
		return VirtualResultSelectionSnapshot{}, err
	}
	selection := &virtualResultSelection{token: token, session: session, version: 1, ownsSession: true}
	m.mutex.Lock()
	if m.closing || m.sessions[sessionID] != session {
		m.mutex.Unlock()
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultClosed, Op: "create selection"}
	}
	m.selections[token] = selection
	m.owners[sessionID]++
	m.mutex.Unlock()
	selection.mutex.Lock()
	snapshot := selection.snapshotLocked()
	selection.mutex.Unlock()
	return snapshot, nil
}
func (m *virtualResultManager) selection(token string, expectedSession *virtualResultSession) (*virtualResultSelection, error) {
	m.mutex.Lock()
	selection := m.selections[token]
	m.mutex.Unlock()
	if selection == nil || selection.session != expectedSession {
		return nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "selection"}
	}
	return selection, nil
}
func (m *virtualResultManager) CloseSelection(token string) error {
	m.mutex.Lock()
	selection := m.selections[token]
	delete(m.selections, token)
	m.mutex.Unlock()
	if selection != nil && selection.ownsSession {
		selection.ownsSession = false
		return m.CloseSession(selection.session.id)
	}
	return nil
}

func (m *virtualResultManager) MutateSelection(request VirtualResultSelectionMutation) (VirtualResultSelectionSnapshot, error) {
	snapshot, _, err := m.MutateSelectionDetailed(request)
	return snapshot, err
}

func (m *virtualResultManager) MutateSelectionDetailed(request VirtualResultSelectionMutation) (VirtualResultSelectionSnapshot, []uint64, error) {
	m.mutex.Lock()
	selection := m.selections[request.Token]
	if selection == nil {
		m.mutex.Unlock()
		return VirtualResultSelectionSnapshot{}, nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "mutate selection"}
	}
	lease, err := selection.session.acquireLease()
	m.mutex.Unlock()
	if err != nil {
		return VirtualResultSelectionSnapshot{}, nil, err
	}
	defer lease.Release()
	var orderedDescriptor *VirtualResultDescriptor
	if request.Kind == VirtualSelectionToggleRange || request.Kind == VirtualSelectionToggleGroup {
		// Acquire the order lock before the selection lock. Page reads take the
		// data lock before marking selection state, while sort publication takes
		// order then data; this ordering avoids a range/sort/page lock cycle.
		selection.session.sortMutex.Lock()
		defer selection.session.sortMutex.Unlock()
		descriptor := selection.session.Descriptor()
		orderedDescriptor = &descriptor
	}
	selection.mutex.Lock()
	defer selection.mutex.Unlock()
	if request.ExpectedVersion != selection.version {
		return selection.snapshotLocked(), nil, &VirtualResultError{Code: VirtualResultStaleSelection, Op: "mutate selection"}
	}
	if orderedDescriptor != nil && (request.ExpectedOrder != orderedDescriptor.OrderVersion || normalizeVirtualSort(request.Sort) != orderedDescriptor.Sort) {
		return selection.snapshotLocked(), nil, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "mutate selection"}
	}
	nextDefault, next := selection.defaultSelected, selection.exceptions.clone()
	count, bytes := selection.selectedCount, selection.selectedFileBytes
	toggle := func(rowID uint64, entry FileEntry) bool {
		if !virtualResultOperationEligible(entry) {
			return false
		}
		was := selectedWithState(nextDefault, next, rowID)
		next.toggle(rowID)
		if was {
			count--
			if !entry.IsDir && entry.SizeBytes > 0 {
				bytes -= entry.SizeBytes
			}
		} else {
			count++
			if !entry.IsDir && entry.SizeBytes > 0 {
				bytes += entry.SizeBytes
			}
		}
		return true
	}
	trackedRows := trackedVirtualResultRowIDs(request.TrackedRowIDs)
	toggledTrackedRows := make([]uint64, 0)
	recordTrackedToggle := func(rowID uint64) {
		if _, tracked := trackedRows[rowID]; tracked {
			toggledTrackedRows = append(toggledTrackedRows, rowID)
		}
	}
	switch request.Kind {
	case VirtualSelectionSelectAll:
		nextDefault = true
		next = nil
		selection.session.mutex.Lock()
		count, bytes = selection.session.eligibleCount, selection.session.eligibleFileBytes
		selection.session.mutex.Unlock()
	case VirtualSelectionInvertAll:
		nextDefault = !nextDefault
		selection.session.mutex.Lock()
		count = selection.session.eligibleCount - count
		bytes = selection.session.eligibleFileBytes - bytes
		selection.session.mutex.Unlock()
	case VirtualSelectionClear:
		nextDefault = false
		next = nil
		count, bytes = 0, 0
	case VirtualSelectionToggleRow:
		entry, rowErr := selection.session.row(request.RowID)
		if rowErr != nil {
			return selection.snapshotLocked(), nil, rowErr
		}
		toggle(request.RowID, entry)
	case VirtualSelectionToggleRange:
		// A range is defined by the currently published order. Holding sortMutex
		// for the complete multi-page mutation prevents a concurrent publish from
		// mixing row offsets from two orders.
		start, end := request.StartOffset, request.EndOffset
		if start > end {
			start, end = end, start
		}
		remaining := end - start + 1
		offset := start
		for remaining > 0 {
			limit := virtualResultMaximumPage
			if uint64(limit) > remaining {
				limit = int(remaining)
			}
			descriptor := selection.session.Descriptor()
			page, pageErr := selection.session.pageWithLease(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: offset, Limit: limit, Sort: descriptor.Sort})
			if pageErr != nil {
				return selection.snapshotLocked(), nil, pageErr
			}
			if len(page.Rows) == 0 {
				break
			}
			for _, row := range page.Rows {
				toggle(row.RowID, row.Entry)
				remaining--
				if remaining == 0 {
					break
				}
			}
			offset += uint64(len(page.Rows))
		}
	case VirtualSelectionToggleGroup:
		matcher, matcherErr := compileVirtualResultWildcard(request.Pattern, request.CaseSensitive)
		if matcherErr != nil {
			return selection.snapshotLocked(), nil, matcherErr
		}
		everyNth, startFrom := normalizedVirtualGroupProgression(request)
		matchingPosition := uint64(0)
		descriptor := selection.session.Descriptor()
		for offset := uint64(0); offset < descriptor.TotalCount; {
			limit := virtualResultMaximumPage
			remaining := descriptor.TotalCount - offset
			if uint64(limit) > remaining {
				limit = int(remaining)
			}
			page, pageErr := selection.session.pageWithLease(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: offset, Limit: limit, Sort: descriptor.Sort})
			if pageErr != nil {
				return selection.snapshotLocked(), nil, pageErr
			}
			if len(page.Rows) == 0 {
				break
			}
			for _, row := range page.Rows {
				if !virtualResultOperationEligible(row.Entry) || !matcher.MatchString(row.Entry.Name) {
					continue
				}
				matchingPosition++
				if virtualGroupPositionMatches(matchingPosition, everyNth, startFrom) && toggle(row.RowID, row.Entry) {
					recordTrackedToggle(row.RowID)
				}
			}
			offset += uint64(len(page.Rows))
		}
	default:
		return selection.snapshotLocked(), nil, &VirtualResultError{Code: VirtualResultStorageFailure, Op: "mutate selection", Err: fmt.Errorf("unknown mutation %q", request.Kind)}
	}
	selection.defaultSelected, selection.exceptions, selection.selectedCount, selection.selectedFileBytes = nextDefault, next, count, bytes
	selection.version++
	return selection.snapshotLocked(), toggledTrackedRows, nil
}

func normalizedVirtualGroupProgression(request VirtualResultSelectionMutation) (uint64, uint64) {
	everyNth := request.EveryNth
	if everyNth == 0 {
		everyNth = 1
	}
	startFrom := request.StartFrom
	if startFrom == 0 {
		startFrom = everyNth
	}
	return everyNth, startFrom
}

func virtualGroupPositionMatches(position, everyNth, startFrom uint64) bool {
	return position >= startFrom && (position-startFrom)%everyNth == 0
}

func trackedVirtualResultRowIDs(rowIDs []uint64) map[uint64]struct{} {
	const maximumTrackedRows = virtualResultMaximumPage * 64
	if len(rowIDs) > maximumTrackedRows {
		rowIDs = rowIDs[:maximumTrackedRows]
	}
	tracked := make(map[uint64]struct{}, len(rowIDs))
	for _, rowID := range rowIDs {
		tracked[rowID] = struct{}{}
	}
	return tracked
}

func (s *virtualResultSelection) selectedLocked(rowID uint64) bool {
	return selectedWithState(s.defaultSelected, s.exceptions, rowID)
}
func selectedWithState(defaultSelected bool, exceptions rowIDBitset, rowID uint64) bool {
	exception := exceptions.has(rowID)
	if exception {
		return !defaultSelected
	}
	return defaultSelected
}
func (s *virtualResultSelection) snapshotLocked() VirtualResultSelectionSnapshot {
	return VirtualResultSelectionSnapshot{Token: s.token, Generation: s.session.generation, Version: s.version, SelectedCount: s.selectedCount, SelectedFileBytes: s.selectedFileBytes}
}

func (m *virtualResultManager) FreezeSelection(token string, expectedVersion uint64, affectedRoot, operationKind string) (OperationSelectionRef, OperationSourceSummary, error) {
	ref, summary, _, err := m.FreezeSelectionWithWarning(token, expectedVersion, affectedRoot, operationKind)
	return ref, summary, err
}

func (m *virtualResultManager) FreezeSelectionWithWarning(token string, expectedVersion uint64, affectedRoot, operationKind string) (OperationSelectionRef, OperationSourceSummary, *VirtualResultCleanupWarning, error) {
	normalizedKind, err := normalizeOperationSelectionKind(operationKind)
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, err
	}
	m.mutex.Lock()
	selection := m.selections[token]
	if selection == nil {
		m.mutex.Unlock()
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "freeze selection"}
	}
	lease, err := selection.session.acquireLease()
	if err == nil {
		// The immutable setup/operation reference is a logical owner, not merely
		// an in-flight call. Panel navigation can therefore release its selection
		// without synchronously closing a store still needed by the setup window.
		m.owners[selection.session.id]++
	}
	m.mutex.Unlock()
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, err
	}
	selection.mutex.Lock()
	if expectedVersion != selection.version {
		selection.mutex.Unlock()
		primary := &VirtualResultError{Code: VirtualResultStaleSelection, Op: "freeze selection"}
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, joinVirtualResultErrors(primary, releaseFrozenSessionOwner(selection.session, lease))
	}
	defaultSelected, exceptions, version := selection.defaultSelected, selection.exceptions.clone(), selection.version
	selection.session.mutex.Lock()
	maxRowID := selection.session.totalCount
	selection.session.mutex.Unlock()
	selection.mutex.Unlock()
	if selection.session.hooks.afterFreezeSnapshot != nil {
		selection.session.hooks.afterFreezeSnapshot()
	}
	refID, err := randomVirtualResultToken("operation-selection")
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, joinVirtualResultErrors(err, releaseFrozenSessionOwner(selection.session, lease))
	}
	ref := OperationSelectionRef{ID: refID, SessionID: selection.session.id, Generation: selection.session.generation, SelectionVersion: version}
	frozen := &frozenOperationSelection{ref: ref, session: selection.session, lease: lease, defaultSelected: defaultSelected, exceptions: exceptions, maxRowID: maxRowID, operationKind: normalizedKind, ownsSession: true}
	summary, err := summarizeFrozenOperationSelection(frozen, affectedRoot)
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, joinVirtualResultErrors(err, frozen.release())
	}
	if summary.SourceCount == 0 {
		primary := &VirtualResultError{Code: VirtualResultNotFound, Op: "freeze selection", Err: errors.New("selection is empty")}
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, joinVirtualResultErrors(primary, frozen.release())
	}
	summary.SourcesTruncated = summary.SourceCount > uint64(len(summary.Preview))
	frozen.summary = summary
	m.mutex.Lock()
	if m.closing || m.sessions[selection.session.id] != selection.session {
		m.mutex.Unlock()
		primary := &VirtualResultError{Code: VirtualResultClosed, Op: "freeze selection"}
		return OperationSelectionRef{}, OperationSourceSummary{}, nil, joinVirtualResultErrors(primary, frozen.release())
	}
	m.frozen[refID] = frozen
	m.mutex.Unlock()
	return ref, summary, frozen.cleanupWarning, nil
}

func summarizeFrozenOperationSelection(frozen *frozenOperationSelection, affectedRoot string) (summary OperationSourceSummary, resultErr error) {
	summary = OperationSourceSummary{Preview: make([]CopySource, 0, operationSourcePreviewLimit), AffectedRoot: affectedRoot}
	// First make a deterministic conservative workspace projection. This scan
	// retains no keys; it lets a memory-backed session promote before maps would
	// cross the normal store or shared-process threshold.
	var projectedWorkspaceBytes int64
	if err := frozen.forEach(func(_ uint64, entry FileEntry) error {
		identity := operationSourceIdentityForPath(entry.Path)
		projectedWorkspaceBytes += int64(len(identity.key()) + 64)
		if entry.IsDir || FileKind(entry.Kind) == FileKindDirectory {
			projectedWorkspaceBytes += int64(len(identity.key()) + 64)
		}
		return nil
	}); err != nil {
		return OperationSourceSummary{}, err
	}
	workspace, releaseReservation, settlementCleanupErr, err := frozen.session.newSelectionWorkspace(projectedWorkspaceBytes)
	if err != nil {
		return OperationSourceSummary{}, joinVirtualResultErrors(err, settlementCleanupErr)
	}
	frozen.cleanupWarning = virtualResultCleanupWarning(settlementCleanupErr)
	defer releaseReservation()
	defer func() {
		if resultErr != nil {
			resultErr = joinVirtualResultErrors(resultErr, settlementCleanupErr)
		}
	}()
	defer func() {
		if cleanupErr := workspace.Close(); cleanupErr != nil {
			typedCleanupErr := storageError("clean frozen selection workspace", cleanupErr)
			if resultErr == nil {
				resultErr = typedCleanupErr
				summary = OperationSourceSummary{}
			} else {
				resultErr = errors.Join(resultErr, typedCleanupErr)
			}
		}
	}()

	if err := frozen.forEach(func(_ uint64, entry FileEntry) error {
		if entry.IsDir || FileKind(entry.Kind) == FileKindDirectory {
			return workspace.AddDirectory(operationSourceIdentityForPath(entry.Path).key())
		}
		return nil
	}); err != nil {
		return OperationSourceSummary{}, storageError("index frozen selection directories", err)
	}
	if err := frozen.forEach(func(_ uint64, entry FileEntry) error {
		identity := operationSourceIdentityForPath(entry.Path)
		seen, err := workspace.MarkSeen(identity.key())
		if err != nil || seen {
			return err
		}
		covered, err := selectedDirectoryAncestorInWorkspace(identity, workspace)
		if err != nil || covered {
			return err
		}
		addFrozenSummaryEntry(&summary, entry)
		return nil
	}); err != nil {
		return OperationSourceSummary{}, storageError("summarize frozen selection", err)
	}
	summary.SourcesTruncated = summary.SourceCount > uint64(len(summary.Preview))
	return summary, nil
}

func selectedDirectoryAncestorInWorkspace(identity operationSourcePathIdentity, workspace virtualResultSelectionWorkspace) (bool, error) {
	if !identity.hierarchical {
		return false, nil
	}
	current := identity.cleanPath
	for {
		parent := filepath.Dir(current)
		if identity.posix {
			parent = path.Dir(current)
		}
		if parent == current {
			return false, nil
		}
		ancestor := identity
		ancestor.cleanPath = parent
		found, err := workspace.HasDirectory(ancestor.key())
		if err != nil {
			return false, err
		}
		if found {
			return true, nil
		}
		current = parent
	}
}

func addFrozenSummaryEntry(summary *OperationSourceSummary, entry FileEntry) {
	summary.SourceCount++
	if len(summary.Preview) < operationSourcePreviewLimit {
		summary.Preview = append(summary.Preview, CopySource{Path: entry.Path, Name: entry.Name, Kind: entry.Kind})
	}
	if !entry.IsDir && entry.SizeBytes > 0 {
		summary.KnownFileBytes += entry.SizeBytes
	}
	summary.Capabilities.HasDirectories = summary.Capabilities.HasDirectories || entry.IsDir
	switch LocationKind(entry.LocationKind) {
	case LocationKindRemote:
		summary.Capabilities.HasRemote = true
	case LocationKindArchive:
		summary.Capabilities.HasArchive = true
	default:
		summary.Capabilities.HasLocal = true
	}
}
func (m *virtualResultManager) ForEachFrozenSource(ref OperationSelectionRef, fn func(CopySource) error) error {
	m.mutex.Lock()
	frozen := m.frozen[ref.ID]
	if frozen == nil || frozen.ref != ref {
		m.mutex.Unlock()
		return &VirtualResultError{Code: VirtualResultNotFound, Op: "resolve operation selection"}
	}
	lease, err := frozen.session.acquireLease()
	m.mutex.Unlock()
	if err != nil {
		return err
	}
	defer lease.Release()
	return frozen.forEach(func(_ uint64, entry FileEntry) error {
		return fn(CopySource{Path: entry.Path, Name: entry.Name, Kind: entry.Kind})
	})
}

func (m *virtualResultManager) ReleaseFrozenSelection(refID string) error {
	m.mutex.Lock()
	frozen := m.frozen[refID]
	delete(m.frozen, refID)
	m.mutex.Unlock()
	if frozen != nil {
		return frozen.release()
	}
	return nil
}
func (f *frozenOperationSelection) forEach(fn func(uint64, FileEntry) error) error {
	if f.operationKind == operationSelectionKindMultiRename {
		for index, entry := range f.orderedEntries {
			if err := fn(uint64(index+1), entry); err != nil {
				return err
			}
		}
		return nil
	}
	return f.session.allRows(func(rowID uint64, entry FileEntry) error {
		if rowID > f.maxRowID || !virtualResultOperationEligibleForKind(entry, f.operationKind) || !selectedWithState(f.defaultSelected, f.exceptions, rowID) {
			return nil
		}
		return fn(rowID, entry)
	})
}
func (f *frozenOperationSelection) release() error {
	if f == nil {
		return nil
	}
	f.once.Do(func() {
		f.lease.Release()
		if f.ownsSession {
			f.ownsSession = false
			f.releaseErr = f.session.manager.CloseSession(f.session.id)
		}
	})
	return f.releaseErr
}

func releaseFrozenSessionOwner(session *virtualResultSession, lease *virtualResultLease) error {
	lease.Release()
	if session != nil && session.manager != nil {
		return session.manager.CloseSession(session.id)
	}
	return nil
}

func virtualResultOperationEligible(entry FileEntry) bool {
	return !entry.IsParent && FileKind(entry.Kind) != FileKindNetworkLocation
}

// rowIDBitset stores one exception bit per append-only row ID. A dense slice
// keeps selection memory bounded to roughly one bit per result, including
// during the private clone used for atomic selection mutations.
type rowIDBitset []uint64

func (bits rowIDBitset) clone() rowIDBitset {
	return append(rowIDBitset(nil), bits...)
}

func (bits rowIDBitset) has(rowID uint64) bool {
	if rowID == 0 {
		return false
	}
	index, bit := (rowID-1)/64, uint((rowID-1)%64)
	return index < uint64(len(bits)) && bits[index]&(uint64(1)<<bit) != 0
}

func (bits *rowIDBitset) toggle(rowID uint64) {
	if rowID == 0 {
		return
	}
	index, bit := (rowID-1)/64, uint((rowID-1)%64)
	if index >= uint64(len(*bits)) {
		*bits = append(*bits, make([]uint64, index-uint64(len(*bits))+1)...)
	}
	(*bits)[index] ^= uint64(1) << bit
	for len(*bits) > 0 && (*bits)[len(*bits)-1] == 0 {
		*bits = (*bits)[:len(*bits)-1]
	}
}
func compileVirtualResultWildcard(pattern string, caseSensitive bool) (*regexp.Regexp, error) {
	var source strings.Builder
	source.WriteByte('^')
	for _, char := range pattern {
		if char == '*' {
			source.WriteString(".*")
		} else {
			source.WriteString(regexp.QuoteMeta(string(char)))
		}
	}
	source.WriteByte('$')
	flags := ""
	if !caseSensitive {
		flags = "(?i)"
	}
	return regexp.Compile(flags + source.String())
}
