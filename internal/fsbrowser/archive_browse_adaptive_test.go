package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	bolt "go.etcd.io/bbolt"
)

type failNthArchiveStatFS struct {
	osArchiveBrowseTempFS
	mutex  sync.Mutex
	calls  int
	failAt int
}

func (f *failNthArchiveStatFS) Stat(path string) (os.FileInfo, error) {
	f.mutex.Lock()
	f.calls++
	fail := f.calls == f.failAt
	f.mutex.Unlock()
	if fail {
		return nil, &os.PathError{Op: "stat", Path: path, Err: errors.New("injected post-order stat failure")}
	}
	return f.osArchiveBrowseTempFS.Stat(path)
}

func (f *failNthArchiveStatFS) failNext() {
	f.mutex.Lock()
	f.failAt = f.calls + 1
	f.mutex.Unlock()
}

func TestAdaptiveArchiveBrowseSmallIndexUsesOnlySharedMemory(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "small.zip")
	createZip(t, archivePath, map[string]string{"docs/readme.txt": "hello", "other.txt": "x"})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseMemory: coordinator,
	})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	if kind := session.Index.backingKind(); kind != virtualResultBackingMemory {
		t.Fatalf("small archive backing = %s, want memory", kind)
	}
	if session.Index.path != "" || session.IndexCharge != 0 || browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("small archive retained disk state: path=%q charge=%d pool=%d", session.Index.path, session.IndexCharge, browser.archiveBrowseIndexBytes)
	}
	if browser.archiveBrowseTempStore.root != "" {
		t.Fatalf("small archive created temporary root %q", browser.archiveBrowseTempStore.root)
	}
	if stats := coordinator.Stats(); stats.ReservationCount != 1 || stats.ReservedBytes == 0 {
		t.Fatalf("small archive memory reservation = %+v", stats)
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if stats := coordinator.Stats(); stats.ReservationCount != 0 || stats.ReservedBytes != 0 {
		t.Fatalf("small archive close leaked memory reservation: %+v", stats)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptiveArchiveBrowseThresholdAndBudgetAreStrict(t *testing.T) {
	probe, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		t.Fatal(err)
	}
	probe.index.buildOrders()
	finalRetained := probe.index.retainedBytes()
	probe.abort(nil)

	for _, test := range []struct {
		name         string
		storeLimit   int64
		processLimit int64
		want         virtualResultBackingKind
	}{
		{name: "one byte below store boundary", storeLimit: finalRetained + 1, processLimit: 1 << 30, want: virtualResultBackingMemory},
		{name: "exact store boundary", storeLimit: finalRetained, processLimit: 1 << 30, want: virtualResultBackingDisk},
		{name: "exact process boundary", storeLimit: 1 << 30, processLimit: finalRetained, want: virtualResultBackingDisk},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := t.TempDir()
			archivePath := filepath.Join(base, "empty.zip")
			createZip(t, archivePath, map[string]string{})
			coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(test.storeLimit, test.processLimit)
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
				archiveBrowseMemory: coordinator,
			})
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatal(opened.Error)
			}
			session := browser.archiveBrowseSessions[opened.SessionID]
			if got := session.Index.backingKind(); got != test.want {
				t.Fatalf("backing = %s, want %s (retained=%d)", got, test.want, finalRetained)
			}
			if test.want == virtualResultBackingDisk && (session.IndexCharge == 0 || browser.archiveBrowseIndexBytes == 0) {
				t.Fatalf("promoted archive did not use separate disk admission: session=%#v pool=%d", session, browser.archiveBrowseIndexBytes)
			}
			browser.CloseArchiveBrowseSession(opened.SessionID)
			if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
				t.Fatalf("close leaked memory admission: %+v", stats)
			}
		})
	}
}

func TestAdaptiveArchiveBrowseTopLevelZipHonorsPhysicalFreeSpaceFloor(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "floor.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "content"})
	var available atomic.Int64
	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     base,
		archiveBrowseMemory:           newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<30),
		archiveBrowseMinimumFreeBytes: archiveBrowseDefaultMinimumFreeBytes,
		archiveBrowseSpaceProbe:       func(string) (int64, error) { return available.Load(), nil },
	})
	defer browser.Close()

	if opened := browser.OpenArchiveBrowseSession(archivePath); opened.Error == "" {
		t.Fatal("top-level ZIP opened at the exact free-space floor")
	}
	if len(browser.archiveBrowseSessions) != 0 || browser.archiveBrowseStorageReserved != 0 {
		t.Fatalf("rejected ZIP leaked state: sessions=%d reserved=%d", len(browser.archiveBrowseSessions), browser.archiveBrowseStorageReserved)
	}

	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation + 1)
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	if browser.archiveBrowseStorageReserved != 0 {
		t.Fatalf("successful ZIP retained physical reservation: %d", browser.archiveBrowseStorageReserved)
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
}

func TestAdaptiveArchiveBrowseMidBuildPromotionPreservesHierarchyIDsAndLocators(t *testing.T) {
	probe, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		t.Fatal(err)
	}
	if err := probe.add("first.txt", FileKindRegular, 1, 0o644, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	limit := probe.index.retainedBytes() + 1
	probe.abort(nil)
	base := t.TempDir()
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(limit, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseMemory: coordinator})
	defer browser.Close()
	builder, err := newAdaptiveArchiveBrowseIndexBuilder(browser, context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.add("first.txt", FileKindRegular, 1, 0o644, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	firstBefore, found, err := builder.memory.get("first.txt")
	if err != nil || !found {
		t.Fatalf("first memory node = %#v found=%v err=%v", firstBefore, found, err)
	}
	if err := builder.add("docs/readme.txt", FileKindRegular, 7, 0o640, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if builder.disk == nil || builder.memory != nil {
		t.Fatal("second append did not trigger a genuine mid-build promotion")
	}
	locator := archiveZipLocator{DataOffset: 11, Method: 8, CompressedSize: 5, UncompressedSize: 7, Flags: 9, CRC32: 13}
	if err := builder.setZipLocator("docs/readme.txt", locator); err != nil {
		t.Fatal(err)
	}
	index, err := builder.finish(browser.archiveBrowseTempStore)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = index.close(browser.archiveBrowseTempStore)
		browser.releaseArchiveBrowseIndexCharge(archiveBrowseIndexQuota)
	}()
	firstAfter, found, err := index.lookupID(firstBefore.EntryID)
	if err != nil || !found || firstAfter.Path != "first.txt" {
		t.Fatalf("stable imported ID = %#v found=%v err=%v", firstAfter, found, err)
	}
	docs, found, err := index.lookup("docs")
	if err != nil || !found || docs.Kind != FileKindDirectory {
		t.Fatalf("implicit directory = %#v found=%v err=%v", docs, found, err)
	}
	readme, found, err := index.lookup("docs/readme.txt")
	if err != nil || !found || readme.ZipDataOffset != locator.DataOffset || readme.ZipCRC32 != locator.CRC32 {
		t.Fatalf("imported locator = %#v found=%v err=%v", readme, found, err)
	}
}

func TestAdaptiveArchiveBrowseBuildPromotionFailurePublishesNothing(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "items.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "x"})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseMemory: coordinator,
		archiveBrowseAdaptiveHooks: archiveBrowseIndexHooks{beforePromotion: func(stage virtualResultPromotionStage) error {
			if stage == virtualResultPromotionImport {
				return errors.New("injected archive import failure")
			}
			return nil
		}},
	})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error == "" {
		t.Fatal("promotion failure published an archive session")
	}
	if len(browser.archiveBrowseSessions) != 0 || browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("failed promotion retained session/admission: sessions=%d pool=%d", len(browser.archiveBrowseSessions), browser.archiveBrowseIndexBytes)
	}
	if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		t.Fatalf("failed promotion leaked memory admission: %+v", stats)
	}
	if root := browser.archiveBrowseTempStore.root; root != "" {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "archive-index-") {
				t.Fatalf("failed promotion retained candidate %q", entry.Name())
			}
		}
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptiveArchiveBrowseDiskAdmissionIsSeparateFromGenericResults(t *testing.T) {
	base := t.TempDir()
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<30)
	manager := newVirtualResultManager(base)
	manager.memory = coordinator
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager,
		archiveBrowseTempBaseRoot: base, archiveBrowseMemory: coordinator,
	})
	defer browser.Close()
	generic, err := manager.Open("separate-pool-generic")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generic.Append([]FileEntry{{Name: "generic.txt", Path: filepath.Join(base, "generic.txt")}}); err != nil {
		t.Fatal(err)
	}
	genericReservation := manager.diskReservation(generic.id)
	if genericReservation == 0 {
		t.Fatal("generic fixture did not reserve its disk pool")
	}
	archivePath := filepath.Join(base, "separate.zip")
	createZip(t, archivePath, map[string]string{"archive.txt": "archive"})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	if browser.archiveBrowseIndexBytes == 0 {
		t.Fatal("archive fixture did not reserve its disk pool")
	}
	if got := manager.diskReservation(generic.id); got != genericReservation {
		t.Fatalf("archive admission changed generic reservation: got=%d want=%d", got, genericReservation)
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if browser.archiveBrowseIndexBytes != 0 || manager.diskReservation(generic.id) != genericReservation {
		t.Fatalf("archive release changed the wrong pool: archive=%d generic=%d", browser.archiveBrowseIndexBytes, manager.diskReservation(generic.id))
	}
}

func TestAdaptiveArchiveBrowsePublishedPromotionPreservesLiveViewOrders(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "orders.zip")
	createZip(t, archivePath, map[string]string{
		"a.txt": "aaaa", "b.bin": "b", "c.log": "ccc", "folder/item.txt": "inside",
	})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseMemory: coordinator})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	left := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "size", Direction: "asc"}})
	right := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "name", Direction: "desc"}})
	if left.Error != "" || right.Error != "" {
		t.Fatalf("open views: left=%s right=%s", left.Error, right.Error)
	}
	rightBefore := adaptiveArchiveViewNames(t, browser, right.Descriptor)
	state := browser.archiveBrowseSessions[opened.SessionID].Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()

	leftAfter, err := browser.SortVirtualResult(left.Descriptor.SessionID, left.Descriptor.Generation, left.Descriptor.OrderVersion, VirtualResultSort{Column: "extension", Direction: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	if got := session.Index.backingKind(); got != virtualResultBackingDisk {
		t.Fatalf("published sort did not promote: %s", got)
	}
	if got := adaptiveArchiveViewNames(t, browser, right.Descriptor); !reflect.DeepEqual(got, rightBefore) {
		t.Fatalf("other live view order changed across promotion: got=%v want=%v", got, rightBefore)
	}
	if got := adaptiveArchiveViewNames(t, browser, leftAfter); !reflect.DeepEqual(got, []string{"folder", "a.txt", "c.log", "b.bin"}) {
		t.Fatalf("triggering sort order = %v", got)
	}
	if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		t.Fatalf("published promotion retained memory admission: %+v", stats)
	}
	if session.IndexCharge == 0 || browser.archiveBrowseIndexBytes == 0 {
		t.Fatalf("published promotion did not settle disk admission: charge=%d pool=%d", session.IndexCharge, browser.archiveBrowseIndexBytes)
	}
	info, err := os.Stat(session.Index.path)
	if err != nil {
		t.Fatal(err)
	}
	if session.Index.size != info.Size() || session.IndexCharge != archiveBrowsePublishedCharge(info.Size()) {
		t.Fatalf("published promotion settled stale size: index=%d stat=%d charge=%d", session.Index.size, info.Size(), session.IndexCharge)
	}
}

func TestAdaptiveArchiveBrowsePublishedPromotionHonorsPhysicalFreeSpaceFloor(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "published-floor.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "aaaa", "b.bin": "b", "c.log": "ccc"})
	var available atomic.Int64
	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation + 1)
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     base,
		archiveBrowseMemory:           coordinator,
		archiveBrowseMinimumFreeBytes: archiveBrowseDefaultMinimumFreeBytes,
		archiveBrowseSpaceProbe:       func(string) (int64, error) { return available.Load(), nil },
	})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	state := session.Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()

	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation)
	if _, err := browser.SortVirtualResult(view.Descriptor.SessionID, view.Descriptor.Generation, view.Descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"}); err == nil {
		t.Fatal("published promotion succeeded at the exact free-space floor")
	}
	if session.Index.backingKind() != virtualResultBackingMemory || browser.archiveBrowseStorageReserved != 0 {
		t.Fatalf("rejected promotion changed state: backing=%s reserved=%d", session.Index.backingKind(), browser.archiveBrowseStorageReserved)
	}

	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation + 1)
	current, err := browser.GetVirtualResultDescriptor(view.Descriptor.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browser.SortVirtualResult(current.SessionID, current.Generation, current.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	if session.Index.backingKind() != virtualResultBackingDisk || browser.archiveBrowseStorageReserved != 0 {
		t.Fatalf("successful promotion state: backing=%s reserved=%d", session.Index.backingKind(), browser.archiveBrowseStorageReserved)
	}
}

func TestAdaptiveArchiveBrowseFreezeTriggersPublishedPromotion(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "freeze-promote.zip")
	contents := make(map[string]string)
	for index := 0; index < 32; index++ {
		contents[fmt.Sprintf("item-%03d.txt", index)] = "content"
	}
	createZip(t, archivePath, contents)
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseMemory: coordinator,
	})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: view.Selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if selected.Error != "" || selected.Selection.SelectedCount != uint64(len(contents)) {
		t.Fatalf("select all = %#v", selected)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	if session.Index.backingKind() != virtualResultBackingMemory {
		t.Fatal("freeze promotion fixture did not start in memory")
	}
	state := session.Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	producerRoot := strings.Repeat("x", 4096) + opened.Path
	affectedRoot := producerRoot[4096:]
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: view.Selection.Token, ExpectedVersion: selected.Selection.Version,
		AffectedRootPath: affectedRoot, OperationKind: operationSelectionKindCopy,
	})
	if frozen.Error != "" || frozen.Reference == nil || frozen.Summary.SourceCount != uint64(len(contents)) {
		t.Fatalf("freeze = %#v", frozen)
	}
	if session.Index.backingKind() != virtualResultBackingDisk {
		t.Fatal("retained freeze state did not trigger published promotion")
	}
	if stats := coordinator.Stats(); stats.ReservationCount != 1 || stats.ReservedBytes == 0 {
		t.Fatalf("promoted frozen state was not separately admitted: %+v", stats)
	}
	retainedFrozen, ok := browser.archiveBrowseFrozen[frozen.Reference.ID]
	if !ok {
		t.Fatal("published frozen state is missing")
	}
	if unsafe.StringData(retainedFrozen.summary.AffectedRoot) == unsafe.StringData(affectedRoot) {
		t.Fatal("frozen affected root retained producer string storage")
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: view.Descriptor.SessionID, ExpectedGeneration: view.Descriptor.Generation,
		ExpectedOrder: view.Descriptor.OrderVersion, Sort: view.Descriptor.Sort,
		SelectionToken: view.Selection.Token, Limit: 256,
	})
	if err != nil || page.SelectionVersion != selected.Selection.Version || len(page.Rows) != len(contents) {
		t.Fatalf("selection after freeze promotion: page=%#v err=%v", page, err)
	}
	for _, row := range page.Rows {
		if !row.Selected {
			t.Fatalf("selection lost row %d after freeze promotion", row.RowID)
		}
	}
	browser.CloseVirtualResultSelection(view.Selection.Token)
	_ = browser.CloseVirtualResultSession(view.Descriptor.SessionID)
	if browser.archiveBrowseView(view.Descriptor.SessionID) == nil {
		t.Fatal("frozen setup selection did not retain the promoted view")
	}
	if err := browser.ReleaseOperationSelection(frozen.Reference.ID); err != nil {
		t.Fatal(err)
	}
	if browser.archiveBrowseView(view.Descriptor.SessionID) != nil {
		t.Fatal("frozen setup selection release retained the promoted view")
	}
	indexPath := session.Index.path
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("final archive owner retained disk admission: %d", browser.archiveBrowseIndexBytes)
	}
	if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		t.Fatalf("final frozen owner retained shared memory: %+v", stats)
	}
	if _, err := os.Stat(indexPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("final promoted owner retained index: %v", err)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveBrowseToggleGroupNthUsesPublishedSortAndMatchedPositions(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "group-nth.zip")
	createZip(t, archivePath, map[string]string{
		"one.txt": "1", "two.txt": "22", "ignored.md": "333",
		"three.txt": "4444", "four.txt": "55555",
	})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	descriptor, err := browser.SortVirtualResult(view.Descriptor.SessionID, view.Descriptor.Generation, view.Descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	tracked := make([]uint64, len(page.Rows))
	for index, row := range page.Rows {
		tracked[index] = row.RowID
	}
	mutation := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: view.Selection.Version,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort,
		Kind: VirtualSelectionToggleGroup, Pattern: "*.txt", EveryNth: 2,
		StartFrom: 2, TrackedRowIDs: tracked,
	})
	if mutation.Error != "" {
		t.Fatal(mutation.Error)
	}
	if len(mutation.ToggledTrackedRows) != 2 {
		t.Fatalf("tracked toggles = %v", mutation.ToggledTrackedRows)
	}
	page, err = browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: 10,
		SelectionToken: view.Selection.Token,
	})
	if err != nil {
		t.Fatal(err)
	}
	selectedNames := make([]string, 0)
	for _, row := range page.Rows {
		if row.Selected {
			selectedNames = append(selectedNames, row.Entry.Name)
		}
	}
	if !reflect.DeepEqual(selectedNames, []string{"two.txt", "four.txt"}) {
		t.Fatalf("selected names = %v", selectedNames)
	}
	inverted := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: mutation.Selection.Version,
		Kind: VirtualSelectionInvertAll,
	})
	if inverted.Error != "" || inverted.Selection.SelectedCount != 3 || inverted.Selection.SelectedFileBytes != 8 {
		t.Fatalf("invert all = %+v", inverted)
	}
	if _, err := browser.SortVirtualResult(descriptor.SessionID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: "name", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	stale := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: inverted.Selection.Version,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort,
		Kind: VirtualSelectionToggleGroup, Pattern: "*.txt",
	})
	if stale.ErrorCode != VirtualResultStaleOrder || stale.Selection.Version != inverted.Selection.Version {
		t.Fatalf("stale-order mutation = %+v", stale)
	}
}

func TestAdaptiveArchiveBrowseBrowserCloseReleasesFinalOwnersAndAccounting(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "shutdown-owners.zip")
	contents := make(map[string]string)
	for index := 0; index < 64; index++ {
		contents[fmt.Sprintf("item-%03d.txt", index)] = "content"
	}
	createZip(t, archivePath, contents)
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(8*1024, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseMemory: coordinator,
	})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: view.Selection.Version, Kind: VirtualSelectionSelectAll,
	})
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: view.Selection.Token, ExpectedVersion: selected.Selection.Version,
		AffectedRootPath: opened.Path, OperationKind: operationSelectionKindCopy,
	})
	if opened.Error != "" || view.Error != "" || selected.Error != "" || frozen.Error != "" || frozen.Reference == nil {
		t.Fatalf("owner fixture: archive=%s view=%s selection=%s freeze=%s", opened.Error, view.Error, selected.Error, frozen.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	if session.Index.backingKind() != virtualResultBackingDisk || browser.archiveBrowseIndexBytes == 0 {
		t.Fatalf("shutdown fixture did not publish disk state: backing=%s pool=%d", session.Index.backingKind(), browser.archiveBrowseIndexBytes)
	}
	indexPath, tempRoot := session.Index.path, browser.archiveBrowseTempStore.root
	if _, err := os.Stat(indexPath); err != nil {
		t.Fatalf("shutdown fixture index: %v", err)
	}
	if stats := coordinator.Stats(); stats.ReservationCount != 1 || stats.ReservedBytes == 0 {
		t.Fatalf("expected frozen reservation before close: %+v", stats)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	browser.archiveBrowseMutex.Lock()
	sessions, views := len(browser.archiveBrowseSessions), len(browser.archiveBrowseViews)
	selections, frozenCount := len(browser.archiveBrowseSelections), len(browser.archiveBrowseFrozen)
	pins, pending := len(browser.archiveBrowseSessionPins), len(browser.archiveBrowseClosePending)
	failed, diskBytes := len(browser.archiveBrowseFailedCandidates), browser.archiveBrowseIndexBytes
	browser.archiveBrowseMutex.Unlock()
	if sessions != 0 || views != 0 || selections != 0 || frozenCount != 0 || pins != 0 || pending != 0 || failed != 0 || diskBytes != 0 {
		t.Fatalf("Browser.Close retained archive owners/accounting: sessions=%d views=%d selections=%d frozen=%d pins=%d pending=%d failed=%d disk=%d", sessions, views, selections, frozenCount, pins, pending, failed, diskBytes)
	}
	if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		t.Fatalf("Browser.Close retained shared memory: %+v", stats)
	}
	if _, err := os.Stat(indexPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Browser.Close retained promoted archive index: %v", err)
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Browser.Close retained archive temp root: %v", err)
	}
}

func TestAdaptiveArchiveBrowsePromotionSerializesLiveOrderRetirement(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "retire-order.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "aaaa", "b.bin": "b", "c.log": "ccc"})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseMemory: coordinator})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	left := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	right := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "size", Direction: "desc"}})
	if opened.Error != "" || left.Error != "" || right.Error != "" {
		t.Fatalf("open: archive=%s left=%s right=%s", opened.Error, left.Error, right.Error)
	}
	rightView := browser.archiveBrowseView(right.Descriptor.SessionID)
	rightView.mutex.Lock()
	rightOrderID := rightView.orderID
	rightView.mutex.Unlock()
	session := browser.archiveBrowseSessions[opened.SessionID]
	state := session.Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	publishReached := make(chan struct{})
	publishContinue := make(chan struct{})
	var publishOnce sync.Once
	state.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionPublish {
			publishOnce.Do(func() {
				close(publishReached)
				<-publishContinue
			})
		}
		return nil
	}
	sortDone := make(chan error, 1)
	go func() {
		_, err := browser.SortVirtualResult(left.Descriptor.SessionID, left.Descriptor.Generation, left.Descriptor.OrderVersion, VirtualResultSort{Column: "extension", Direction: "desc"})
		sortDone <- err
	}()
	<-publishReached
	closeDone := make(chan struct{})
	go func() {
		browser.CloseVirtualResultSelection(right.Selection.Token)
		_ = browser.CloseVirtualResultSession(right.Descriptor.SessionID)
		close(closeDone)
	}()
	select {
	case <-closeDone:
		close(publishContinue)
		t.Fatal("view order retired outside the archive session mutation gate")
	case <-time.After(25 * time.Millisecond):
	}
	close(publishContinue)
	if err := <-sortDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("view close did not finish after promotion published")
	}
	disk := session.Index.backend.(*boltArchiveBrowseIndex)
	if err := disk.db.View(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte(rightOrderID)) != nil {
			return errors.New("retired view order was resurrected")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptiveArchiveBrowsePublishedPromotionFailurePreservesState(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "failure.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "aaaa", "b.bin": "b"})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseMemory: coordinator})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	mutation := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: view.Selection.Token, ExpectedVersion: view.Selection.Version, Kind: VirtualSelectionToggleRow,
		RowID: adaptiveArchiveFirstRowID(t, browser, view.Descriptor),
	})
	if mutation.Error != "" {
		t.Fatal(mutation.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	state := session.Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	state.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionPublish {
			return errors.New("injected publish failure")
		}
		return nil
	}
	before, _ := browser.GetVirtualResultDescriptor(view.Descriptor.SessionID)
	if _, err := browser.SortVirtualResult(before.SessionID, before.Generation, before.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"}); err == nil {
		t.Fatal("injected published promotion unexpectedly succeeded")
	}
	after, err := browser.GetVirtualResultDescriptor(view.Descriptor.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, before) || session.Index.backingKind() != virtualResultBackingMemory {
		t.Fatalf("failed promotion changed authoritative state: before=%#v after=%#v backing=%s", before, after, session.Index.backingKind())
	}
	selection := browser.archiveBrowseSelection(view.Selection.Token)
	selection.mutex.Lock()
	selectedCount, version := selection.selectedCount, selection.version
	selection.mutex.Unlock()
	if selectedCount != 1 || version != mutation.Selection.Version {
		t.Fatalf("failed promotion changed selection: count=%d version=%d mutation=%#v", selectedCount, version, mutation)
	}
	if browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("failed published promotion leaked disk admission: %d", browser.archiveBrowseIndexBytes)
	}
}

func TestAdaptiveArchiveBrowsePostOrderMeasurementFailureDoesNotPublish(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "measure.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "aaaa", "b.bin": "b"})
	fileSystem := &failNthArchiveStatFS{}
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseTempFS: fileSystem, archiveBrowseMemory: coordinator,
	})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	state := session.Index.adaptive
	state.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionPublish {
			fileSystem.failNext()
		}
		return nil
	}
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	before, _ := browser.GetVirtualResultDescriptor(view.Descriptor.SessionID)
	if _, err := browser.SortVirtualResult(before.SessionID, before.Generation, before.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"}); err == nil {
		t.Fatal("post-order measurement failure published a candidate")
	}
	after, err := browser.GetVirtualResultDescriptor(before.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, before) || session.Index.backingKind() != virtualResultBackingMemory {
		t.Fatalf("measurement failure changed state: before=%#v after=%#v backing=%s", before, after, session.Index.backingKind())
	}
	if browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("measurement failure leaked disk admission: %d", browser.archiveBrowseIndexBytes)
	}
}

func TestAdaptiveArchiveBrowsePromotionCleanupFailureRetainsAdmissionForRetry(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "cleanup.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "aaaa", "b.bin": "b"})
	faults := &faultArchiveBrowseTempFS{}
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base,
		archiveBrowseTempFS: faults, archiveBrowseMemory: coordinator,
	})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if opened.Error != "" || view.Error != "" {
		t.Fatalf("open: archive=%s view=%s", opened.Error, view.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	state := session.Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	state.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionPublish {
			return errors.New("injected publish failure")
		}
		return nil
	}
	faults.failRemove = true
	if _, err := browser.SortVirtualResult(view.Descriptor.SessionID, view.Descriptor.Generation, view.Descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"}); err == nil {
		t.Fatal("promotion cleanup fixture unexpectedly succeeded")
	}
	if session.Index.backingKind() != virtualResultBackingMemory {
		t.Fatal("cleanup failure replaced the authoritative memory backing")
	}
	if browser.archiveBrowseIndexBytes != archiveBrowseIndexQuota || len(browser.archiveBrowseFailedCandidates) != 1 {
		t.Fatalf("cleanup failure released admission: pool=%d candidates=%d", browser.archiveBrowseIndexBytes, len(browser.archiveBrowseFailedCandidates))
	}
	faults.failRemove = false
	browser.retryFailedArchiveBrowseCandidates()
	if browser.archiveBrowseIndexBytes != 0 || len(browser.archiveBrowseFailedCandidates) != 0 {
		t.Fatalf("cleanup retry did not release admission: pool=%d candidates=%d", browser.archiveBrowseIndexBytes, len(browser.archiveBrowseFailedCandidates))
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("resolved promotion cleanup remained active: %v", err)
	}
}

func TestAdaptiveArchiveBrowsePromotedIndexServesViewerFlatAndSearch(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "promoted.zip")
	createZip(t, archivePath, map[string]string{"docs/readme.txt": "hello promoted archive", "other.txt": "other"})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseMemory: coordinator})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	if browser.archiveBrowseSessions[opened.SessionID].Index.backingKind() != virtualResultBackingDisk {
		t.Fatal("fixture did not promote while building")
	}
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "docs")
	readme := entryByName(t, archiveDirectoryListingForTest(t, browser, docs.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "readme.txt")
	viewer := browser.OpenViewer(readme.Path)
	if viewer.Error != "" {
		t.Fatal(viewer.Error)
	}
	window := browser.ReadViewerTextWindow(viewer.SessionID, 0, 0, 4, 1024)
	if window.Error != "" || !rowsContainText(window.Rows, "hello promoted archive") {
		t.Fatalf("promoted viewer read = %#v", window)
	}
	browser.CloseViewer(viewer.SessionID)

	flat := browser.StartFlatView(FlatViewRequest{Path: docs.Path})
	if snapshot := waitForFlatViewStatus(t, browser, flat.OperationID, FileOperationStatusCompleted); snapshot.CountedEntries != 1 {
		t.Fatalf("promoted flat snapshot = %#v", snapshot)
	}
	browser.CloseFlatView(flat.OperationID)
	search := browser.StartFileSearch(defaultFileSearchRequest(docs.Path))
	if snapshot := waitForFileSearchStatus(t, browser, search.SearchID, FileSearchStatusCompleted); snapshot.MatchCount != 1 {
		t.Fatalf("promoted search snapshot = %#v", snapshot)
	}
	browser.CloseFileSearch(search.SearchID)
}

func adaptiveArchiveFirstRowID(t *testing.T, browser *Browser, descriptor VirtualResultDescriptor) uint64 {
	t.Helper()
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: 1,
	})
	if err != nil || len(page.Rows) != 1 {
		t.Fatalf("first archive row: page=%#v err=%v", page, err)
	}
	return page.Rows[0].RowID
}

func adaptiveArchiveViewNames(t *testing.T, browser *Browser, descriptor VirtualResultDescriptor) []string {
	t.Helper()
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: virtualResultMaximumPage,
	})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(page.Rows))
	for rowIndex, row := range page.Rows {
		names[rowIndex] = row.Entry.Name
	}
	return names
}
