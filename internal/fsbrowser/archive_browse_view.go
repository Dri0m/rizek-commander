package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

type archiveBrowseViewOwner struct {
	archiveSessionID string
	selectionToken   string
	view             *archiveBrowseView
}

type archiveBrowseView struct {
	browser                  *Browser
	session                  *archiveBrowseSession
	release                  func() error
	nodePath                 string
	skipsMacOSClutter        bool
	descriptor               VirtualResultDescriptor
	mutex                    sync.Mutex
	orderMutex               sync.RWMutex
	active                   sync.WaitGroup
	orderID                  string
	owners                   int
	sessionOwner             bool
	closed                   bool
	hooks                    virtualResultStoreHooks
	beforeSortLock           func() error
	beforePostPublishCleanup func() error
}

type archiveBrowseSelection struct {
	mutex             sync.Mutex
	token             string
	view              *archiveBrowseView
	version           uint64
	defaultSelected   bool
	exceptions        rowIDBitset
	selectedCount     uint64
	selectedFileBytes int64
	closed            bool
}

type archiveBrowseFrozen struct {
	ref             OperationSelectionRef
	view            *archiveBrowseView
	defaultSelected bool
	exceptions      rowIDBitset
	operationKind   string
	summary         OperationSourceSummary
	releaseMemory   func()
	once            sync.Once
	releaseErr      error
}

func (b *Browser) OpenArchiveBrowseDirectory(request ArchiveBrowseDirectoryRequest) ArchiveBrowseDirectoryResult {
	parsed, ok := parseArchiveVirtualPath(request.Path)
	if !ok {
		return archiveBrowseDirectoryFailure(virtualPathDeniedError("open archive directory", request.Path))
	}
	session, node, release, found := b.leaseArchiveBrowseEntry(request.Path)
	if !found || node.Kind != FileKindDirectory {
		primary := fmt.Errorf("archive directory not found: %s", request.Path)
		if release != nil {
			primary = errors.Join(primary, release())
		}
		return archiveBrowseDirectoryFailure(primary)
	}
	if request.RefreshSource {
		if err := b.validateArchiveBrowseRefreshSource(session); err != nil {
			return archiveBrowseDirectoryFailure(errors.Join(err, release()))
		}
	}
	viewID, err := randomVirtualResultToken("archive-view")
	if err != nil {
		return archiveBrowseDirectoryFailure(errors.Join(err, release()))
	}
	generation, err := randomVirtualResultToken("generation")
	if err != nil {
		return archiveBrowseDirectoryFailure(errors.Join(err, release()))
	}
	listingPath := archiveVirtualPath(parsed.SessionID, parsed.EntryPath)
	parentPath, parentFocus := archiveListingParent(session, node)
	descriptor := VirtualResultDescriptor{
		SessionID: viewID, Generation: generation, Path: listingPath,
		DisplayPath: archiveDisplayPath(session, parsed.EntryPath), LocationKind: string(LocationKindArchive),
		ParentPath: parentPath, ParentDisplayPath: archiveDisplayPathForVirtualParent(b, parentPath), ParentFocusPath: parentFocus,
		PathSegments: archivePathSegments(session, parsed.EntryPath), Persistable: false, OrderVersion: 1,
		Sort: VirtualResultSort{Column: "name", Direction: "asc"},
	}
	skipsMacOSClutter := false
	err = session.Index.childrenOf(node.Path, func(child *archiveBrowseNode) error {
		if request.HideMacOSClutter && isMacOSClutterArchiveNode(child) {
			skipsMacOSClutter = true
			return nil
		}
		descriptor.TotalCount++
		if child.Kind == FileKindDirectory {
			descriptor.DirectoryCount++
		} else {
			descriptor.FileCount++
			if child.Kind == FileKindRegular {
				descriptor.KnownFileBytes += child.Size
			}
		}
		return nil
	})
	if err != nil {
		return archiveBrowseDirectoryFailure(errors.Join(err, release()))
	}
	descriptor.RejectedEntries = session.Index.rejected.Total
	view := &archiveBrowseView{browser: b, session: session, release: release, nodePath: node.Path, skipsMacOSClutter: skipsMacOSClutter, descriptor: descriptor, owners: 2, sessionOwner: true}
	selection, err := b.registerArchiveBrowseView(view)
	if err != nil {
		return archiveBrowseDirectoryFailure(errors.Join(err, release()))
	}
	requestedSort := normalizeVirtualSort(request.Sort)
	var cleanupWarning *VirtualResultCleanupWarning
	// Hidden clutter needs an explicit order even for name ascending, since
	// the index name order still contains the clutter children.
	if requestedSort.Column != "name" || requestedSort.Direction != "asc" || view.skipsMacOSClutter {
		sortedDescriptor, err := view.buildSort(context.Background(), descriptor.Generation, descriptor.OrderVersion, requestedSort)
		if err != nil {
			return archiveBrowseDirectoryFailure(errors.Join(err, b.closeArchiveBrowseSelection(selection.Token), view.closeSessionOwner()))
		}
		cleanupWarning = sortedDescriptor.CleanupWarning
	}
	view.mutex.Lock()
	descriptor = view.descriptor
	view.mutex.Unlock()
	descriptor.CleanupWarning = cleanupWarning
	var focusOffset *uint64
	if focus := strings.TrimSpace(request.FocusPath); focus != "" {
		for offset := uint64(0); offset < descriptor.TotalCount; offset += virtualResultMaximumPage {
			page, pageErr := view.page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: offset, Limit: virtualResultMaximumPage, Sort: descriptor.Sort})
			if pageErr != nil {
				warningErr := virtualResultCleanupWarningError("finish initial archive sort cleanup", cleanupWarning)
				return archiveBrowseDirectoryFailure(errors.Join(pageErr, warningErr, b.closeArchiveBrowseSelection(selection.Token), view.closeSessionOwner()))
			}
			for index, row := range page.Rows {
				if row.Entry.Path == focus {
					value := offset + uint64(index)
					focusOffset = &value
					break
				}
			}
			if focusOffset != nil {
				break
			}
		}
	}
	return ArchiveBrowseDirectoryResult{Descriptor: descriptor, Selection: selection, FocusOffset: focusOffset}
}

func (b *Browser) registerArchiveBrowseView(view *archiveBrowseView) (VirtualResultSelectionSnapshot, error) {
	token, err := randomVirtualResultToken("selection")
	if err != nil {
		return VirtualResultSelectionSnapshot{}, err
	}
	selection := &archiveBrowseSelection{token: token, view: view, version: 1}
	b.archiveBrowseMutex.Lock()
	if b.archiveBrowseViewsClosing || b.archiveBrowseSessions[view.session.ID] == nil {
		b.archiveBrowseMutex.Unlock()
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultClosed, Op: "publish archive directory"}
	}
	if b.archiveBrowseSelections == nil {
		b.archiveBrowseSelections = make(map[string]*archiveBrowseSelection)
	}
	b.archiveBrowseViews[view.descriptor.SessionID] = archiveBrowseViewOwner{archiveSessionID: view.session.ID, selectionToken: token, view: view}
	b.archiveBrowseSelections[token] = selection
	b.archiveBrowseMutex.Unlock()
	return selection.snapshot(), nil
}

func (b *Browser) createArchiveBrowseSelection(view *archiveBrowseView, expectedGeneration string) (VirtualResultSelectionSnapshot, error) {
	view.mutex.Lock()
	if view.closed {
		view.mutex.Unlock()
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultClosed, Op: "create selection"}
	}
	if expectedGeneration != view.descriptor.Generation {
		view.mutex.Unlock()
		return VirtualResultSelectionSnapshot{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "create selection"}
	}
	view.owners++
	view.mutex.Unlock()
	token, err := randomVirtualResultToken("selection")
	if err != nil {
		return VirtualResultSelectionSnapshot{}, errors.Join(err, view.closeOwner())
	}
	selection := &archiveBrowseSelection{token: token, view: view, version: 1}
	b.archiveBrowseMutex.Lock()
	if b.archiveBrowseViewsClosing {
		b.archiveBrowseMutex.Unlock()
		primary := &VirtualResultError{Code: VirtualResultClosed, Op: "create selection"}
		return VirtualResultSelectionSnapshot{}, errors.Join(primary, view.closeOwner())
	}
	b.archiveBrowseSelections[token] = selection
	b.archiveBrowseMutex.Unlock()
	return selection.snapshot(), nil
}

func (v *archiveBrowseView) page(request VirtualResultPageRequest) (VirtualResultPage, error) {
	v.mutex.Lock()
	if v.closed {
		v.mutex.Unlock()
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultClosed, Op: "page"}
	}
	v.active.Add(1)
	v.mutex.Unlock()
	defer v.active.Done()
	v.orderMutex.RLock()
	defer v.orderMutex.RUnlock()
	v.mutex.Lock()
	d := v.descriptor
	orderID := v.orderID
	v.mutex.Unlock()
	if request.ExpectedGeneration != d.Generation {
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "page"}
	}
	if request.ExpectedOrder != d.OrderVersion || normalizeVirtualSort(request.Sort) != d.Sort {
		return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "page"}
	}
	limit := request.Limit
	if limit <= 0 {
		limit = virtualResultDefaultPage
	}
	if limit > virtualResultMaximumPage {
		limit = virtualResultMaximumPage
	}
	page := VirtualResultPage{SessionID: d.SessionID, Generation: d.Generation, OrderVersion: d.OrderVersion, Offset: request.Offset, TotalCount: d.TotalCount, Rows: make([]VirtualResultRow, 0, limit)}
	if request.Offset >= d.TotalCount {
		return page, nil
	}
	if v.hooks.beforePage != nil {
		if err := v.hooks.beforePage(); err != nil {
			return VirtualResultPage{}, err
		}
	}
	nodes, err := v.session.Index.pageChildren(v.nodePath, orderID, request.Offset, d.TotalCount, limit)
	if err != nil {
		return VirtualResultPage{}, err
	}
	for nodeIndex := range nodes {
		node := &nodes[nodeIndex]
		page.Rows = append(page.Rows, VirtualResultRow{RowID: node.EntryID, Entry: archiveFileEntry(v.session.ID, node)})
	}
	if request.SelectionToken != "" {
		selection := v.browser.archiveBrowseSelection(request.SelectionToken)
		if selection == nil || selection.view != v {
			return VirtualResultPage{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "selection"}
		}
		selection.mutex.Lock()
		page.SelectionVersion = selection.version
		for index := range page.Rows {
			page.Rows[index].Selected = virtualResultOperationEligible(page.Rows[index].Entry) && selectedWithState(selection.defaultSelected, selection.exceptions, page.Rows[index].RowID)
		}
		selection.mutex.Unlock()
	}
	return page, nil
}

func (v *archiveBrowseView) buildSort(ctx context.Context, expectedGeneration string, expectedOrder uint64, requested VirtualResultSort) (VirtualResultDescriptor, error) {
	if v.beforeSortLock != nil {
		if err := v.beforeSortLock(); err != nil {
			return VirtualResultDescriptor{}, err
		}
	}
	v.session.SortMutex.Lock()
	defer v.session.SortMutex.Unlock()
	sortValue := normalizeVirtualSort(requested)
	v.mutex.Lock()
	if v.closed {
		v.mutex.Unlock()
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultClosed, Op: "sort"}
	}
	current := v.descriptor
	if expectedGeneration != current.Generation {
		v.mutex.Unlock()
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleGeneration, Op: "sort"}
	}
	if expectedOrder != current.OrderVersion {
		v.mutex.Unlock()
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "sort"}
	}
	v.active.Add(1)
	defer v.active.Done()
	oldOrderID := v.orderID
	v.mutex.Unlock()
	if sortValue == current.Sort && (oldOrderID != "" || !v.skipsMacOSClutter) {
		return current, nil
	}
	if sortValue.Column == "name" && sortValue.Direction == "asc" && !v.skipsMacOSClutter {
		v.orderMutex.Lock()
		defer v.orderMutex.Unlock()
		v.mutex.Lock()
		v.orderID = ""
		v.descriptor.Sort = sortValue
		v.descriptor.OrderVersion++
		result := v.descriptor
		v.mutex.Unlock()
		var cleanupErr error
		if oldOrderID != "" {
			cleanupErr = errors.Join(cleanupErr, v.cleanupOrders(oldOrderID))
		}
		if v.beforePostPublishCleanup != nil {
			if err := v.beforePostPublishCleanup(); err != nil {
				injectedErr := archiveBrowseStorageError("finish archive sort cleanup", err)
				v.browser.recordArchiveBrowseCleanupError(injectedErr)
				cleanupErr = errors.Join(cleanupErr, injectedErr)
			}
		}
		if v.session.Index.path != "" {
			settlementErr := v.browser.settleArchiveBrowseIndexCharge(v.session)
			v.browser.recordArchiveBrowseCleanupError(settlementErr)
			cleanupErr = errors.Join(cleanupErr, settlementErr)
		}
		result.CleanupWarning = virtualResultCleanupWarning(cleanupErr)
		return result, nil
	}
	token, err := randomVirtualResultToken("archive-order")
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	orderID := "archive-order-" + token
	cleanup := true
	promoted := false
	defer func() {
		if cleanup {
			v.cleanupOrders(orderID)
			if v.session.Index.path != "" && !promoted {
				_ = v.browser.settleArchiveBrowseIndexCharge(v.session)
			}
		}
	}()
	if v.hooks.beforeSortBuild != nil {
		if err := v.hooks.beforeSortBuild(); err != nil {
			return VirtualResultDescriptor{}, err
		}
	}
	promoted, err = v.session.Index.buildAdaptiveViewOrder(ctx, v.session, v.nodePath, orderID, v.session.ID, sortValue, v.skipsMacOSClutter)
	if err != nil {
		return VirtualResultDescriptor{}, err
	}
	if v.hooks.beforeSortPublish != nil {
		if err := v.hooks.beforeSortPublish(); err != nil {
			return VirtualResultDescriptor{}, err
		}
	}
	if v.session.Index.path != "" && !promoted {
		if err := v.browser.settleArchiveBrowseIndexCharge(v.session); err != nil {
			return VirtualResultDescriptor{}, err
		}
	}
	v.orderMutex.Lock()
	defer v.orderMutex.Unlock()
	v.mutex.Lock()
	if v.closed {
		v.mutex.Unlock()
		return VirtualResultDescriptor{}, &VirtualResultError{Code: VirtualResultClosed, Op: "publish archive sort"}
	}
	v.orderID = orderID
	v.descriptor.Sort = sortValue
	v.descriptor.OrderVersion++
	result := v.descriptor
	v.mutex.Unlock()
	cleanup = false
	var cleanupErr error
	if oldOrderID != "" {
		cleanupErr = errors.Join(cleanupErr, v.cleanupOrders(oldOrderID))
	}
	if v.beforePostPublishCleanup != nil {
		if err := v.beforePostPublishCleanup(); err != nil {
			injectedErr := archiveBrowseStorageError("finish archive sort cleanup", err)
			v.browser.recordArchiveBrowseCleanupError(injectedErr)
			cleanupErr = errors.Join(cleanupErr, injectedErr)
		}
	}
	if v.session.Index.path != "" && !promoted {
		settlementErr := v.browser.settleArchiveBrowseIndexCharge(v.session)
		v.browser.recordArchiveBrowseCleanupError(settlementErr)
		cleanupErr = errors.Join(cleanupErr, settlementErr)
	}
	result.CleanupWarning = virtualResultCleanupWarning(cleanupErr)
	return result, nil
}

func (b *Browser) recordArchiveBrowseCleanupError(err error) {
	if err == nil {
		return
	}
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseCleanupErr = errors.Join(b.archiveBrowseCleanupErr, err)
	b.archiveBrowseMutex.Unlock()
}

func (v *archiveBrowseView) cleanupOrders(names ...string) error {
	if err := v.session.Index.deleteViewOrders(names...); err != nil {
		cleanupErr := archiveBrowseStorageError("remove archive view order", err)
		v.browser.archiveBrowseMutex.Lock()
		v.browser.archiveBrowseCleanupErr = errors.Join(v.browser.archiveBrowseCleanupErr, cleanupErr)
		v.browser.archiveBrowseMutex.Unlock()
		return cleanupErr
	}
	return nil
}

func (v *archiveBrowseView) closeOwner() error {
	v.mutex.Lock()
	if v.owners > 0 {
		v.owners--
	}
	if v.owners != 0 || v.closed {
		v.mutex.Unlock()
		return nil
	}
	v.closed = true
	orderID := v.orderID
	v.mutex.Unlock()
	v.active.Wait()
	v.session.SortMutex.Lock()
	v.orderMutex.Lock()
	cleanupErr := v.cleanupOrders(orderID)
	v.orderMutex.Unlock()
	v.session.SortMutex.Unlock()
	v.browser.archiveBrowseMutex.Lock()
	delete(v.browser.archiveBrowseViews, v.descriptor.SessionID)
	v.browser.archiveBrowseMutex.Unlock()
	return errors.Join(cleanupErr, v.release())
}

func (v *archiveBrowseView) closeSessionOwner() error {
	v.mutex.Lock()
	if !v.sessionOwner {
		v.mutex.Unlock()
		return nil
	}
	v.sessionOwner = false
	v.mutex.Unlock()
	return v.closeOwner()
}

func (b *Browser) archiveBrowseView(sessionID string) *archiveBrowseView {
	b.archiveBrowseMutex.Lock()
	owner := b.archiveBrowseViews[sessionID]
	b.archiveBrowseMutex.Unlock()
	return owner.view
}
func (b *Browser) archiveBrowseSelection(token string) *archiveBrowseSelection {
	b.archiveBrowseMutex.Lock()
	selection := b.archiveBrowseSelections[token]
	b.archiveBrowseMutex.Unlock()
	return selection
}
func (s *archiveBrowseSelection) snapshot() VirtualResultSelectionSnapshot {
	return VirtualResultSelectionSnapshot{Token: s.token, Generation: s.view.descriptor.Generation, Version: s.version, SelectedCount: s.selectedCount, SelectedFileBytes: s.selectedFileBytes}
}
func (b *Browser) closeArchiveBrowseSelection(token string) error {
	b.archiveBrowseMutex.Lock()
	selection := b.archiveBrowseSelections[token]
	delete(b.archiveBrowseSelections, token)
	b.archiveBrowseMutex.Unlock()
	if selection != nil {
		selection.mutex.Lock()
		already := selection.closed
		selection.closed = true
		selection.mutex.Unlock()
		if !already {
			return selection.view.closeOwner()
		}
	}
	return nil
}

func (b *Browser) mutateArchiveBrowseSelection(request VirtualResultSelectionMutation) (VirtualResultSelectionSnapshot, []uint64, error) {
	selection := b.archiveBrowseSelection(request.Token)
	if selection == nil {
		return VirtualResultSelectionSnapshot{}, nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "mutate selection"}
	}
	var orderedDescriptor *VirtualResultDescriptor
	if request.Kind == VirtualSelectionToggleRange || request.Kind == VirtualSelectionToggleGroup {
		// A range is defined by one published order. Match the generic virtual
		// result lock order by holding the archive session sort gate before the
		// selection lock for the complete multi-page mutation.
		selection.view.session.SortMutex.Lock()
		defer selection.view.session.SortMutex.Unlock()
		selection.view.mutex.Lock()
		descriptor := selection.view.descriptor
		selection.view.mutex.Unlock()
		orderedDescriptor = &descriptor
	}
	selection.mutex.Lock()
	defer selection.mutex.Unlock()
	if selection.closed {
		return selection.snapshot(), nil, &VirtualResultError{Code: VirtualResultClosed, Op: "mutate selection"}
	}
	if request.ExpectedVersion != selection.version {
		return selection.snapshot(), nil, &VirtualResultError{Code: VirtualResultStaleSelection, Op: "mutate selection"}
	}
	if orderedDescriptor != nil && (request.ExpectedOrder != orderedDescriptor.OrderVersion || normalizeVirtualSort(request.Sort) != orderedDescriptor.Sort) {
		return selection.snapshot(), nil, &VirtualResultError{Code: VirtualResultStaleOrder, Op: "mutate selection"}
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
		count = selection.view.descriptor.TotalCount
		bytes = selection.view.descriptor.KnownFileBytes
	case VirtualSelectionInvertAll:
		nextDefault = !nextDefault
		count = selection.view.descriptor.TotalCount - count
		bytes = selection.view.descriptor.KnownFileBytes - bytes
	case VirtualSelectionClear:
		nextDefault = false
		next = nil
		count = 0
		bytes = 0
	case VirtualSelectionToggleRow:
		node, found, err := selection.view.session.Index.lookupID(request.RowID)
		if err != nil || !found {
			if err == nil {
				err = &VirtualResultError{Code: VirtualResultNotFound, Op: "row"}
			}
			return selection.snapshot(), nil, err
		}
		toggle(node.EntryID, archiveFileEntry(selection.view.session.ID, node))
	case VirtualSelectionToggleRange:
		start, end := request.StartOffset, request.EndOffset
		if start > end {
			start, end = end, start
		}
		for offset := start; offset <= end; {
			limit := virtualResultMaximumPage
			remaining := end - offset + 1
			if uint64(limit) > remaining {
				limit = int(remaining)
			}
			d := selection.view.descriptor
			page, err := selection.view.page(VirtualResultPageRequest{ExpectedGeneration: d.Generation, ExpectedOrder: d.OrderVersion, Offset: offset, Limit: limit, Sort: d.Sort})
			if err != nil {
				return selection.snapshot(), nil, err
			}
			if len(page.Rows) == 0 {
				break
			}
			for _, row := range page.Rows {
				toggle(row.RowID, row.Entry)
			}
			offset += uint64(len(page.Rows))
		}
	case VirtualSelectionToggleGroup:
		matcher, err := compileVirtualResultWildcard(request.Pattern, request.CaseSensitive)
		if err != nil {
			return selection.snapshot(), nil, err
		}
		everyNth, startFrom := normalizedVirtualGroupProgression(request)
		matchingPosition := uint64(0)
		descriptor := selection.view.descriptor
		for offset := uint64(0); offset < descriptor.TotalCount; {
			limit := virtualResultMaximumPage
			remaining := descriptor.TotalCount - offset
			if uint64(limit) > remaining {
				limit = int(remaining)
			}
			page, pageErr := selection.view.page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: offset, Limit: limit, Sort: descriptor.Sort})
			if pageErr != nil {
				return selection.snapshot(), nil, pageErr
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
		return selection.snapshot(), nil, &VirtualResultError{Code: VirtualResultStorageFailure, Op: "mutate selection", Err: fmt.Errorf("unknown mutation %q", request.Kind)}
	}
	selection.defaultSelected, selection.exceptions, selection.selectedCount, selection.selectedFileBytes = nextDefault, next, count, bytes
	selection.version++
	return selection.snapshot(), toggledTrackedRows, nil
}

func (b *Browser) freezeArchiveBrowseSelection(request FreezeOperationSelectionRequest) (ref OperationSelectionRef, summary OperationSourceSummary, resultErr error) {
	selection := b.archiveBrowseSelection(strings.TrimSpace(request.Token))
	if selection == nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "freeze selection"}
	}
	kind, err := normalizeOperationSelectionKind(request.OperationKind)
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, err
	}
	view := selection.view
	view.mutex.Lock()
	if view.closed {
		view.mutex.Unlock()
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultClosed, Op: "freeze selection"}
	}
	view.owners++
	view.mutex.Unlock()
	ownerPublished := false
	defer func() {
		if !ownerPublished {
			if cleanupErr := view.closeOwner(); cleanupErr != nil {
				resultErr = joinVirtualResultErrors(resultErr, cleanupErr)
				ref = OperationSelectionRef{}
				summary = OperationSourceSummary{}
			}
		}
	}()
	view.session.SortMutex.Lock()
	defer view.session.SortMutex.Unlock()
	selection.mutex.Lock()
	if selection.closed || selection.version != request.ExpectedVersion {
		snapshot := selection.version
		selection.mutex.Unlock()
		_ = snapshot
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultStaleSelection, Op: "freeze selection"}
	}
	defaultSelected, exceptions, version := selection.defaultSelected, selection.exceptions.clone(), selection.version
	selection.mutex.Unlock()
	id, err := randomVirtualResultToken("operation-selection")
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, err
	}
	ref = OperationSelectionRef{ID: id, SessionID: view.descriptor.SessionID, Generation: view.descriptor.Generation, SelectionVersion: version}
	summary = OperationSourceSummary{Preview: make([]CopySource, 0, operationSourcePreviewLimit), AffectedRoot: strings.Clone(strings.TrimSpace(request.AffectedRootPath))}
	err = view.session.Index.childrenOf(view.nodePath, func(node *archiveBrowseNode) error {
		if view.skipsMacOSClutter && isMacOSClutterArchiveNode(node) {
			return nil
		}
		entry := archiveFileEntry(view.session.ID, node)
		if !virtualResultOperationEligibleForKind(entry, kind) || !selectedWithState(defaultSelected, exceptions, node.EntryID) {
			return nil
		}
		addFrozenSummaryEntry(&summary, entry)
		return nil
	})
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, err
	}
	if summary.SourceCount == 0 {
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "freeze selection", Err: errors.New("selection is empty")}
	}
	summary.SourcesTruncated = summary.SourceCount > uint64(len(summary.Preview))
	releaseMemory, err := view.session.Index.admitFrozenState(context.Background(), view.session, "archive-freeze:"+id, archiveBrowseFrozenRetainedBytes(ref, kind, exceptions, summary))
	if err != nil {
		return OperationSelectionRef{}, OperationSourceSummary{}, err
	}
	frozen := &archiveBrowseFrozen{ref: ref, view: view, defaultSelected: defaultSelected, exceptions: exceptions, operationKind: kind, summary: summary, releaseMemory: releaseMemory}
	b.archiveBrowseMutex.Lock()
	if b.archiveBrowseViewsClosing {
		b.archiveBrowseMutex.Unlock()
		releaseMemory()
		return OperationSelectionRef{}, OperationSourceSummary{}, &VirtualResultError{Code: VirtualResultClosed, Op: "freeze selection"}
	}
	b.archiveBrowseFrozen[id] = frozen
	b.archiveBrowseMutex.Unlock()
	ownerPublished = true
	return ref, summary, nil
}

func archiveBrowseFrozenRetainedBytes(ref OperationSelectionRef, operationKind string, exceptions rowIDBitset, summary OperationSourceSummary) int64 {
	retained := int64(unsafe.Sizeof(archiveBrowseFrozen{})) + int64(cap(exceptions))*8
	retained += int64(len(ref.ID) + len(ref.SessionID) + len(ref.Generation) + len(operationKind) + len(summary.AffectedRoot))
	retained += int64(cap(summary.Preview)) * int64(unsafe.Sizeof(CopySource{}))
	for _, source := range summary.Preview {
		retained += int64(len(source.Path) + len(source.Name) + len(source.Kind))
	}
	return retained
}

func (f *archiveBrowseFrozen) forEach(fn func(CopySource) error) error {
	return f.view.session.Index.childrenOf(f.view.nodePath, func(node *archiveBrowseNode) error {
		if f.view.skipsMacOSClutter && isMacOSClutterArchiveNode(node) {
			return nil
		}
		entry := archiveFileEntry(f.view.session.ID, node)
		if !virtualResultOperationEligibleForKind(entry, f.operationKind) || !selectedWithState(f.defaultSelected, f.exceptions, node.EntryID) {
			return nil
		}
		return fn(CopySource{Path: entry.Path, Name: entry.Name, Kind: entry.Kind})
	})
}
func (f *archiveBrowseFrozen) release() error {
	if f != nil {
		f.once.Do(func() {
			if f.releaseMemory != nil {
				f.releaseMemory()
			}
			f.releaseErr = f.view.closeOwner()
		})
		return f.releaseErr
	}
	return nil
}
func (b *Browser) claimArchiveFrozen(ref OperationSelectionRef) (*archiveBrowseFrozen, bool) {
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	f := b.archiveBrowseFrozen[ref.ID]
	if f == nil || f.ref != ref {
		return nil, false
	}
	delete(b.archiveBrowseFrozen, ref.ID)
	return f, true
}
func (b *Browser) releaseArchiveFrozen(id string) (bool, error) {
	b.archiveBrowseMutex.Lock()
	f := b.archiveBrowseFrozen[id]
	delete(b.archiveBrowseFrozen, id)
	b.archiveBrowseMutex.Unlock()
	if f != nil {
		return true, f.release()
	}
	return false, nil
}

func (b *Browser) closeAllArchiveBrowseViews() {
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseViewsClosing = true
	selections := make([]*archiveBrowseSelection, 0, len(b.archiveBrowseSelections))
	for _, selection := range b.archiveBrowseSelections {
		selections = append(selections, selection)
	}
	frozen := make([]*archiveBrowseFrozen, 0, len(b.archiveBrowseFrozen))
	for _, reference := range b.archiveBrowseFrozen {
		frozen = append(frozen, reference)
	}
	views := make([]*archiveBrowseView, 0, len(b.archiveBrowseViews))
	for _, owner := range b.archiveBrowseViews {
		if owner.view != nil {
			views = append(views, owner.view)
		}
	}
	b.archiveBrowseSelections = make(map[string]*archiveBrowseSelection)
	b.archiveBrowseFrozen = make(map[string]*archiveBrowseFrozen)
	b.archiveBrowseMutex.Unlock()
	for _, reference := range frozen {
		reference.release()
	}
	for _, selection := range selections {
		selection.mutex.Lock()
		wasClosed := selection.closed
		selection.closed = true
		selection.mutex.Unlock()
		if !wasClosed {
			selection.view.closeOwner()
		}
	}
	for _, view := range views {
		view.closeSessionOwner()
	}
}

func archiveDisplayPathForVirtualParent(b *Browser, value string) string {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return value
	}
	b.archiveBrowseMutex.Lock()
	session := b.archiveBrowseSessions[parsed.SessionID]
	b.archiveBrowseMutex.Unlock()
	return archiveDisplayPath(session, parsed.EntryPath)
}
func archiveBrowseDirectoryFailure(err error) ArchiveBrowseDirectoryResult {
	result := ArchiveBrowseDirectoryResult{Error: err.Error()}
	var typed *VirtualResultError
	if errors.As(err, &typed) {
		result.ErrorCode = typed.Code
	}
	return result
}
