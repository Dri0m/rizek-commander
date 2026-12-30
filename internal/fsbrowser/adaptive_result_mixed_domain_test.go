package fsbrowser

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestAdaptiveResultMixedDomainAdmissionAndCleanup exercises the shared-memory
// coordinator through real producer and panel lifecycles. In particular, the
// ordinary-directory request is observed once while its candidate is still
// provisional and again after the same session has been adopted by a panel.
func TestAdaptiveResultMixedDomainAdmissionAndCleanup(t *testing.T) {
	base := t.TempDir()
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(64*1024, 64*1024)
	manager := newVirtualResultManager(base)
	manager.memory = coordinator

	firstDirectory := filepath.Join(base, "adopted")
	requestingDirectory := filepath.Join(base, "requesting")
	flatRoot := filepath.Join(base, "flat")
	searchRoot := filepath.Join(base, "search")
	for _, directory := range []string{firstDirectory, requestingDirectory, flatRoot, searchRoot} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(firstDirectory, "first.txt"), []byte("first"))
	mustWriteFile(t, filepath.Join(requestingDirectory, "a.txt"), []byte("a"))
	mustWriteFile(t, filepath.Join(requestingDirectory, "b.txt"), []byte("b"))
	mustWriteFile(t, filepath.Join(flatRoot, "flat.txt"), []byte("flat"))
	mustWriteFile(t, filepath.Join(searchRoot, "search.txt"), []byte("search"))
	archivePath := filepath.Join(base, "mixed.zip")
	createZip(t, archivePath, map[string]string{"archive.txt": "archive"})

	firstBatchComplete := make(chan struct{})
	releaseRequest := make(chan struct{})
	var batchOnce sync.Once
	var releaseOnce sync.Once
	var blockRequest atomic.Bool
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:               NewNormalFilesystemPolicy(),
		virtualResults:              manager,
		archiveBrowseTempBaseRoot:   base,
		archiveBrowseMemory:         coordinator,
		directoryOpenEntryThreshold: 1,
		directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{
			batchSize: 1,
			afterBatch: func() {
				if !blockRequest.Load() {
					return
				}
				batchOnce.Do(func() {
					close(firstBatchComplete)
					<-releaseRequest
				})
			},
		},
	})
	defer func() { _ = browser.Close() }()
	defer releaseOnce.Do(func() { close(releaseRequest) })

	flat := browser.StartFlatView(FlatViewRequest{Path: flatRoot})
	if completed := waitForFlatViewStatus(t, browser, flat.OperationID, FileOperationStatusCompleted); completed.CountedEntries != 1 {
		t.Fatalf("flat fixture count = %d, want 1", completed.CountedEntries)
	}
	search := browser.StartFileSearch(FileSearchRequest{
		Path: searchRoot, Pattern: "*", MatchMode: FileSearchMatchWildcard,
		Recursive: true, IncludeFiles: true,
	})
	if completed := waitForFileSearchStatus(t, browser, search.SearchID, FileSearchStatusCompleted); completed.MatchCount != 1 {
		t.Fatalf("search fixture count = %d, want 1", completed.MatchCount)
	}

	firstOpen := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "mixed-adopted", Path: firstDirectory})
	if firstOpen.Error != "" || firstOpen.Descriptor == nil || firstOpen.Selection == nil || firstOpen.Listing != nil {
		t.Fatalf("first directory was not adopted as a virtual panel: %#v", firstOpen)
	}
	if page := mixedDomainPage(t, browser, *firstOpen.Descriptor); len(page.Rows) != 1 || page.Rows[0].Entry.Name != "first.txt" {
		t.Fatalf("first directory page = %#v", page.Rows)
	}

	archiveOpen := browser.OpenArchiveBrowseSession(archivePath)
	if archiveOpen.Error != "" {
		t.Fatal(archiveOpen.Error)
	}
	archiveSession := browser.archiveBrowseSessions[archiveOpen.SessionID]
	if archiveSession == nil {
		t.Fatal("archive session was not published")
	}
	if _, ok := archiveSession.Index.backend.(*memoryArchiveBrowseIndex); !ok {
		t.Fatalf("archive fixture unexpectedly started on disk: %T", archiveSession.Index.backend)
	}

	beforeFifth := coordinator.Stats()
	if beforeFifth.ReservationCount != 4 || beforeFifth.ReservedBytes <= 0 {
		t.Fatalf("flat, search, archive, and adopted directory did not share four memory reservations: %+v", beforeFifth)
	}
	if stats := manager.Stats(); stats.MemoryBackedSessions != 3 || stats.DiskBackedSessions != 0 || stats.DiskReservedBytes != 0 {
		t.Fatalf("unexpected generic backing state before fifth owner: %+v", stats)
	}

	// Make the first requesting-directory append land exactly on the shared
	// total. Admission is strict, so that real append must promote before it is
	// published. Both fixture names have equal length, making enumeration order
	// irrelevant to this boundary.
	entry, err := browser.decorateOrdinaryDirectoryEntry(context.Background(), requestingDirectory, mixedDomainDirEntry(t, requestingDirectory, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	probe := newMemoryVirtualResultBacking()
	projected := probe.ProjectedAppendBytes(prepareStoredVirtualResultRows(1, []FileEntry{entry}))
	if projected <= 0 || projected >= coordinator.StoreLimit() {
		t.Fatalf("invalid requesting-directory projection %d", projected)
	}
	coordinator.mutex.Lock()
	coordinator.processLimit = beforeFifth.ReservedBytes + projected
	coordinator.mutex.Unlock()

	resultDone := make(chan DirectoryOpenResult, 1)
	blockRequest.Store(true)
	go func() {
		resultDone <- browser.OpenDirectory(DirectoryOpenRequest{RequestID: "mixed-requesting", Path: requestingDirectory})
	}()
	select {
	case <-firstBatchComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out observing provisional directory candidate")
	}

	provisionalID := mixedDomainProvisionalSessionID(t, manager, flat.OperationID, search.SearchID, firstOpen.Descriptor.SessionID)
	provisional, err := manager.Session(provisionalID)
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := provisional.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
		t.Fatalf("exact shared-budget boundary did not promote provisional directory: %+v", diagnostics)
	}
	if got := coordinator.Stats(); got != beforeFifth {
		t.Fatalf("promoted provisional directory changed shared memory: got=%+v want=%+v", got, beforeFifth)
	}
	provisionalReservation := manager.diskReservation(provisionalID)
	if provisionalReservation == 0 {
		t.Fatal("provisional directory did not own a generic disk reservation")
	}
	browser.directoryOpenMutex.Lock()
	registeredRequest := browser.directoryOpenOperations["mixed-requesting"]
	browser.directoryOpenMutex.Unlock()
	if registeredRequest == nil {
		t.Fatal("provisional directory request was not registered for cancellation")
	}
	manager.mutex.Lock()
	provisionalOwners := manager.owners[provisionalID]
	provisionalSelections := len(manager.selections)
	manager.mutex.Unlock()
	if provisionalOwners != 1 || provisionalSelections != 1 {
		t.Fatalf("unexpected provisional ownership: owners=%d prior-selections=%d", provisionalOwners, provisionalSelections)
	}

	releaseOnce.Do(func() { close(releaseRequest) })
	var requestingOpen DirectoryOpenResult
	select {
	case requestingOpen = <-resultDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out adopting requesting directory")
	}
	if requestingOpen.Error != "" || requestingOpen.Descriptor == nil || requestingOpen.Selection == nil || requestingOpen.Listing != nil {
		t.Fatalf("requesting directory was not adopted as a virtual panel: %#v", requestingOpen)
	}
	if requestingOpen.Descriptor.SessionID != provisionalID {
		t.Fatalf("provisional session %q changed during adoption to %q", provisionalID, requestingOpen.Descriptor.SessionID)
	}
	if page := mixedDomainPage(t, browser, *requestingOpen.Descriptor); len(page.Rows) != 2 {
		t.Fatalf("adopted requesting directory page has %d rows, want 2", len(page.Rows))
	}
	settledGenericReservation := manager.diskReservation(provisionalID)
	if settledGenericReservation <= 0 || settledGenericReservation > provisionalReservation {
		t.Fatalf("unexpected settled generic reservation: provisional=%d settled=%d", provisionalReservation, settledGenericReservation)
	}
	manager.mutex.Lock()
	adoptedOwners := manager.owners[provisionalID]
	adoptedSelections := len(manager.selections)
	manager.mutex.Unlock()
	if adoptedOwners != 1 || adoptedSelections != 2 {
		t.Fatalf("directory ownership did not transfer to its panel: owners=%d selections=%d", adoptedOwners, adoptedSelections)
	}

	// Force a real archive view-order request to promote the already-published
	// archive index. Its 512 MiB pool is separate from the generic result pool.
	coordinator.mutex.Lock()
	coordinator.storeLimit = 1
	coordinator.processLimit = 1
	coordinator.mutex.Unlock()
	archiveView := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{
		Path: archiveOpen.Path, Sort: VirtualResultSort{Column: "size", Direction: "desc"},
	})
	if archiveView.Error != "" {
		t.Fatal(archiveView.Error)
	}
	if _, ok := archiveSession.Index.backend.(*boltArchiveBrowseIndex); !ok {
		t.Fatalf("archive view-order request did not promote its index: %T", archiveSession.Index.backend)
	}
	if browser.archiveBrowseIndexBytes <= 0 {
		t.Fatal("promoted archive index did not own an archive disk reservation")
	}
	if got := manager.diskReservation(provisionalID); got != settledGenericReservation {
		t.Fatalf("archive promotion changed generic disk owner: got=%d want=%d", got, settledGenericReservation)
	}
	if page := mixedDomainPage(t, browser, archiveView.Descriptor); len(page.Rows) != 1 || page.Rows[0].Entry.Name != "archive.txt" {
		t.Fatalf("archive descriptor/page contract failed after promotion: %#v", page.Rows)
	}

	// Release every logical owner explicitly and prove that no coordinator,
	// pool, selection, session, candidate, or cleanup accounting remains.
	browser.CloseVirtualResultSelection(archiveView.Selection.Token)
	if err := browser.CloseVirtualResultSession(archiveView.Descriptor.SessionID); err != nil {
		t.Fatal(err)
	}
	browser.CloseArchiveBrowseSession(archiveOpen.SessionID)
	browser.CloseVirtualResultSelection(requestingOpen.Selection.Token)
	browser.CloseVirtualResultSelection(firstOpen.Selection.Token)
	browser.CloseFlatView(flat.OperationID)
	browser.CloseFileSearch(search.SearchID)

	if err := coordinator.validateEmpty(); err != nil {
		t.Fatal(err)
	}
	if stats := manager.Stats(); stats.MemoryBackedSessions != 0 || stats.MemoryBackedBytes != 0 ||
		stats.DiskBackedSessions != 0 || stats.DiskBackedBytes != 0 || stats.DiskReservedBytes != 0 ||
		stats.RetainedCleanupFailures != 0 || stats.PromotionAttempts != 1 || stats.PromotionSuccesses != 1 {
		t.Fatalf("generic manager did not return to zero with one recorded promotion: %+v", stats)
	}
	manager.mutex.Lock()
	sessions, owners, selections := len(manager.sessions), len(manager.owners), len(manager.selections)
	frozen, candidates, accounting := len(manager.frozen), len(manager.retainedCandidates), len(manager.accountingFailures)
	manager.mutex.Unlock()
	if sessions != 0 || owners != 0 || selections != 0 || frozen != 0 || candidates != 0 || accounting != 0 {
		t.Fatalf("generic lifecycle leaked: sessions=%d owners=%d selections=%d frozen=%d candidates=%d accounting=%d", sessions, owners, selections, frozen, candidates, accounting)
	}
	browser.directoryOpenMutex.Lock()
	directoryRequests := len(browser.directoryOpenOperations)
	browser.directoryOpenMutex.Unlock()
	if directoryRequests != 0 {
		t.Fatalf("directory-open request registry leaked %d operations", directoryRequests)
	}
	browser.archiveBrowseMutex.Lock()
	archiveBytes := browser.archiveBrowseIndexBytes
	archiveSessions := len(browser.archiveBrowseSessions)
	archiveViews := len(browser.archiveBrowseViews)
	archiveSelections := len(browser.archiveBrowseSelections)
	archiveCandidates := len(browser.archiveBrowseFailedCandidates)
	archiveCleanupErr := browser.archiveBrowseCleanupErr
	browser.archiveBrowseMutex.Unlock()
	if archiveBytes != 0 || archiveSessions != 0 || archiveViews != 0 || archiveSelections != 0 || archiveCandidates != 0 || archiveCleanupErr != nil {
		t.Fatalf("archive lifecycle leaked: bytes=%d sessions=%d views=%d selections=%d candidates=%d cleanup=%v", archiveBytes, archiveSessions, archiveViews, archiveSelections, archiveCandidates, archiveCleanupErr)
	}
}

func mixedDomainDirEntry(t *testing.T, directory, name string) os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == name {
			return entry
		}
	}
	t.Fatalf("directory entry %q not found", name)
	return nil
}

func mixedDomainProvisionalSessionID(t *testing.T, manager *virtualResultManager, excluded ...string) string {
	t.Helper()
	excludedSet := make(map[string]struct{}, len(excluded))
	for _, sessionID := range excluded {
		excludedSet[sessionID] = struct{}{}
	}
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	var found string
	for sessionID := range manager.sessions {
		if _, skip := excludedSet[sessionID]; skip {
			continue
		}
		if found != "" {
			t.Fatalf("multiple provisional sessions found: %q and %q", found, sessionID)
		}
		found = sessionID
	}
	if found == "" {
		t.Fatal("provisional directory session not found")
	}
	return found
}

func mixedDomainPage(t *testing.T, browser *Browser, descriptor VirtualResultDescriptor) VirtualResultPage {
	t.Helper()
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	return page
}
