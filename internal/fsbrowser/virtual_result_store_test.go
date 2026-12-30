package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func forceVirtualResultDisk(manager *virtualResultManager) {
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<40)
}

func TestVirtualResultManagerSecuresFilesAndEnforcesAdmission(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.sessionQuota = 2048
	manager.processQuota = 4 * manager.sessionQuota
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<20)
	sessions := make([]*virtualResultSession, 0, 4)
	for i := 0; i < 4; i++ {
		session, err := manager.Open(string(rune('a' + i)))
		if err != nil {
			t.Fatalf("open session %d: %v", i, err)
		}
		sessions = append(sessions, session)
		if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); err != nil {
			t.Fatal(err)
		}
		dbInfo, err := os.Stat(session.path)
		if err != nil {
			t.Fatal(err)
		}
		mode := dbInfo.Mode().Perm()
		if mode != 0o600 {
			t.Fatalf("database mode = %o, want 600", mode)
		}
	}
	rootInfo, err := os.Stat(manager.tempRoot)
	if err != nil {
		t.Fatal(err)
	}
	if rootInfo.Mode().Perm() != 0o700 {
		t.Fatalf("root mode = %o, want 700", rootInfo.Mode().Perm())
	}
	fifth, err := manager.Open("fifth")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fifth.Append([]FileEntry{{Name: "x", Path: "/x"}}); !IsVirtualResultError(err, VirtualResultAdmissionDenied) {
		t.Fatalf("fifth promotion error = %v", err)
	}
	if err := manager.Settle("a", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fifth.Append([]FileEntry{{Name: "x", Path: "/x"}}); err != nil {
		t.Fatalf("promotion after settle: %v", err)
	}
	root := manager.tempRoot
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary root remains: %v", err)
	}
}

type blockingVirtualResultFactory struct {
	started chan struct{}
	release chan struct{}
}

func (f *blockingVirtualResultFactory) Open(root string, quota int64) (*bboltVirtualResultBacking, error) {
	close(f.started)
	<-f.release
	return openBboltVirtualResultBacking(root, quota)
}

func TestVirtualResultManagerCloseWaitsForInFlightPromotion(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<20)
	factory := &blockingVirtualResultFactory{started: make(chan struct{}), release: make(chan struct{})}
	manager.factory = factory
	openDone := make(chan error, 1)
	session, err := manager.Open("opening")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}})
		openDone <- err
	}()
	<-factory.started
	root := manager.tempRoot
	closeDone := make(chan error, 1)
	go func() { closeDone <- manager.Close() }()
	select {
	case err := <-closeDone:
		t.Fatalf("manager close returned while open was in flight: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(factory.release)
	if err := <-openDone; !IsVirtualResultError(err, VirtualResultClosed) {
		t.Fatalf("in-flight promotion error = %v", err)
	}
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	if manager.reserved != 0 || len(manager.reservations) != 0 || len(manager.sessions) != 0 {
		t.Fatalf("manager leaked in-flight open state: reserved=%d reservations=%v sessions=%v", manager.reserved, manager.reservations, manager.sessions)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary root remains: %v", err)
	}
	// Concurrent/idempotent close observes the completed close result.
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualResultAppendPagesStableRowsAndQuota(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	manager.sessionQuota = 4000
	manager.processQuota = 4000
	session, err := manager.Open("page")
	if err != nil {
		t.Fatal(err)
	}
	session.Configure("/root", "Root", string(LocationKindFilesystem))
	entries := make([]FileEntry, 20)
	for i := range entries {
		entries[i] = FileEntry{Name: string(rune('a' + i)), Path: filepath.Join("/root", string(rune('a'+i))), Kind: string(FileKindRegular), SizeBytes: int64(i + 1)}
	}
	result, err := session.Append(entries)
	if !IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		t.Fatalf("append error = %v", err)
	}
	if len(result.RowIDs) == 0 || len(result.RowIDs) >= len(entries) || !result.Truncated {
		t.Fatalf("unexpected append result: %+v", result)
	}
	for i, rowID := range result.RowIDs {
		if rowID != uint64(i+1) {
			t.Fatalf("row %d ID = %d", i, rowID)
		}
	}
	descriptor := session.Descriptor()
	if !descriptor.Partial || !descriptor.Truncated || descriptor.TotalCount != uint64(len(result.RowIDs)) {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: 1, Limit: 999, Sort: descriptor.Sort})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != len(result.RowIDs)-1 {
		t.Fatalf("page rows = %d", len(page.Rows))
	}
	if page.Rows[0].RowID != 2 {
		t.Fatalf("first paged row ID = %d", page.Rows[0].RowID)
	}
	if _, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: "stale", ExpectedOrder: 0}); !IsVirtualResultError(err, VirtualResultStaleGeneration) {
		t.Fatalf("stale generation error = %v", err)
	}
}

func TestVirtualResultPageSizeDefaultsAndMaximum(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("page-size")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 600)
	for i := range entries {
		entries[i] = FileEntry{Name: "item", Path: "/root/" + string(rune(i+1)), Kind: string(FileKindRegular)}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	page, err := session.Page(VirtualResultPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != virtualResultDefaultPage {
		t.Fatalf("default page size = %d", len(page.Rows))
	}
	page, err = session.Page(VirtualResultPageRequest{Limit: 999})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != virtualResultMaximumPage {
		t.Fatalf("maximum page size = %d", len(page.Rows))
	}
}

func TestVirtualResultManagerPageRequiresExpectedGeneration(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("page-generation")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Page(VirtualResultPageRequest{SessionID: session.id}); !IsVirtualResultError(err, VirtualResultStaleGeneration) {
		t.Fatalf("missing expected generation error = %v", err)
	}
	descriptor := session.Descriptor()
	page, err := manager.Page(VirtualResultPageRequest{SessionID: session.id, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort})
	if err != nil || len(page.Rows) != 1 {
		t.Fatalf("exact generation page=%+v err=%v", page, err)
	}
}

func TestVirtualResultServerSortMatchesEagerComparator(t *testing.T) {
	entries := []FileEntry{
		{Name: "[..]", Path: "/", IsParent: true, IsDir: true, Kind: string(FileKindDirectory)},
		{Name: "Zoo", Path: "/r/Zoo", IsDir: true, Kind: string(FileKindDirectory), ModifiedUnixMillis: -4},
		{Name: "alpha.TXT", Extension: "TXT", Path: "/r/alpha.TXT", ParentPath: "/r", Kind: string(FileKindRegular), SizeBytes: 9, ModifiedUnixMillis: 100, LocationKind: string(LocationKindFilesystem)},
		{Name: "Beta", Path: "/r/Beta", ParentPath: "/r", Kind: string(FileKindSymlink), SizeBytes: -1, ModifiedUnixMillis: 100, IsSymlink: true, SymlinkTarget: "/z", LocationKind: string(LocationKindRemote)},
		{Name: "a\x00b", Path: "/r/a0", ParentPath: "/r", Kind: string(FileKindRegular), SizeBytes: 9, ModifiedUnixMillis: -100, IsHidden: true, LocationKind: string(LocationKindArchive)},
		{Name: "éclair", Path: "/r/éclair", DisplayParentPath: "Shown", Kind: string(FileKindRegular), SizeBytes: 1},
		{Name: "", Path: "/r/empty", ParentPath: "", Kind: "", SizeBytes: math.MinInt64, ModifiedUnixMillis: math.MaxInt64},
		{Name: "same", Path: "/r/same", ParentPath: "/r", Kind: string(FileKindRegular), SizeBytes: math.MaxInt64, ModifiedUnixMillis: math.MinInt64},
		{Name: "same", Path: "/r/same", ParentPath: "/r", Kind: string(FileKindRegular), SizeBytes: math.MaxInt64, ModifiedUnixMillis: math.MinInt64},
		{Name: "İstanbul", Path: "/r/İstanbul", Kind: string(FileKindRegular), SizeBytes: 0, ModifiedUnixMillis: 0},
	}
	metadataFields := FileEntryMetadataCreated | FileEntryMetadataChanged | FileEntryMetadataAccessed |
		FileEntryMetadataUID | FileEntryMetadataGID | FileEntryMetadataMode |
		FileEntryMetadataCompressedSize | FileEntryMetadataCompressionRatio
	for index := range entries {
		if entries[index].IsParent {
			continue
		}
		entries[index].Metadata = FileEntryMetadata{
			Supported: metadataFields, Available: metadataFields,
			CreatedUnixMillis: int64(index), ChangedUnixMillis: int64(index * 2), AccessedUnixMillis: int64(index * 3),
			UID: uint32(index), GID: uint32(len(entries) - index), POSIXMode: uint32(0o600 + index),
			CompressedSizeBytes: int64(index + 1),
		}
		if entries[index].SizeBytes <= 0 {
			entries[index].Metadata.Available &^= FileEntryMetadataCompressionRatio
		}
	}
	entries[len(entries)-4].Metadata.Available = 0
	entries[len(entries)-4].Metadata.Loading = metadataFields
	entries[len(entries)-3].Metadata.Available = 0
	entries[len(entries)-3].Metadata.Failed = metadataFields
	entries[len(entries)-2].Metadata = FileEntryMetadata{}
	entries[len(entries)-1].Metadata.Available = 0
	columns := []SortColumn{SortName, SortBaseName, SortExtension, SortSize, SortModified, SortKind, SortAttributes, SortSymlinkTarget, SortPath, SortParentFolder, SortLocation, SortCreated, SortChanged, SortAccessed, SortUID, SortGID, SortMode, SortPermissions, SortCompressedSize, SortCompressionRatio}
	for _, backing := range []virtualResultBackingKind{virtualResultBackingMemory, virtualResultBackingDisk} {
		for _, column := range columns {
			for _, direction := range []SortDirection{SortAscending, SortDescending} {
				t.Run(string(backing)+"-"+string(column)+"-"+string(direction), func(t *testing.T) {
					manager := newVirtualResultManager(t.TempDir())
					if backing == virtualResultBackingDisk {
						forceVirtualResultDisk(manager)
					}
					session, err := manager.Open("sort")
					if err != nil {
						t.Fatal(err)
					}
					defer manager.Close()
					if _, err := session.Append(entries); err != nil {
						t.Fatal(err)
					}
					descriptor, err := session.BuildSort(context.Background(), VirtualResultSort{Column: string(column), Direction: string(direction)})
					if err != nil {
						t.Fatal(err)
					}
					page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Limit: 512, Sort: descriptor.Sort})
					if err != nil {
						t.Fatal(err)
					}
					actual := make([]FileEntry, len(page.Rows))
					for i, row := range page.Rows {
						actual[i] = row.Entry
					}
					expected := append([]FileEntry(nil), entries...)
					sortEntries(expected, column, direction)
					if !reflect.DeepEqual(actual, expected) {
						t.Fatalf("sort mismatch\nactual: %#v\nexpected:%#v", names(actual), names(expected))
					}
				})
			}
		}
	}
}

func TestVirtualResultCanceledSortKeepsPublishedOrder(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("sort")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{{Name: "b", Path: "/b"}, {Name: "a", Path: "/a"}}); err != nil {
		t.Fatal(err)
	}
	first, err := session.BuildSort(context.Background(), VirtualResultSort{Column: "name", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.BuildSort(ctx, VirtualResultSort{Column: "size", Direction: "desc"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sort error = %v", err)
	}
	after := session.Descriptor()
	if after.OrderVersion != first.OrderVersion || after.Sort != first.Sort {
		t.Fatalf("published order changed: before=%+v after=%+v", first, after)
	}
}

func TestVirtualResultSortReplacementAndCleanupLifecycle(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	session, err := manager.Open("sort-cleanup")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 700)
	for i := range entries {
		entries[i] = FileEntry{Name: fmt.Sprintf("item-%04d", len(entries)-i), Path: fmt.Sprintf("/r/%04d", i), SizeBytes: int64(i)}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "size", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	if count := virtualResultSortBucketCount(t, session); count != 1 {
		t.Fatalf("sort replacement retained %d buckets, want 1", count)
	}
	var cleanupCalls atomic.Int32
	session.hooks.beforeSortCleanup = func() error {
		if cleanupCalls.Add(1) == 2 {
			return syscall.ENOSPC
		}
		return nil
	}
	before := session.Descriptor()
	after, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "kind", Direction: "asc"})
	if err != nil {
		t.Fatalf("post-publication cleanup made authoritative sort reject: %v", err)
	}
	if after.OrderVersion != before.OrderVersion+1 || after.Sort.Column != "kind" {
		t.Fatalf("authoritative descriptor not returned after cleanup failure: before=%+v after=%+v", before, after)
	}
	if after.CleanupWarning == nil || after.CleanupWarning.Code != VirtualResultDiskExhausted || strings.Contains(after.CleanupWarning.Message, manager.tempRoot) {
		t.Fatalf("post-publication cleanup warning = %+v", after.CleanupWarning)
	}
	if count := virtualResultSortBucketCount(t, session); count != 1 {
		t.Fatalf("post-publication cleanup retained %d buckets, want only the published order", count)
	}
	session.hooks.beforeSortCleanup = nil
	if err := session.Close(); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("deferred cleanup failure was not surfaced at lifecycle close: %v", err)
	}
	if err := manager.Close(); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("manager did not retain closed-session cleanup failure: %v", err)
	}
}

func TestVirtualResultCloseWaitsForLeases(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("lease")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := session.acquireLease()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Close() }()
	select {
	case err := <-done:
		t.Fatalf("close returned while leased: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	lease.Release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not resume")
	}
}

func TestVirtualResultCloseSessionIsSingleFlight(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("single-flight")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := session.acquireLease()
	if err != nil {
		t.Fatal(err)
	}
	var closeCalls atomic.Int32
	session.hooks.beforeClose = func() error {
		closeCalls.Add(1)
		return nil
	}
	results := make(chan error, 2)
	go func() { results <- manager.CloseSession(session.id) }()
	go func() { results <- manager.CloseSession(session.id) }()
	select {
	case err := <-results:
		t.Fatalf("close returned while the shared lease was active: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	lease.Release()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if closeCalls.Load() != 1 {
		t.Fatalf("database close calls = %d, want 1", closeCalls.Load())
	}
	if _, err := manager.Session(session.id); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("closed session remains: %v", err)
	}
}

func TestVirtualResultSettlementUsesAllocatedBytesAndSortHeadroom(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	manager.sessionQuota = 32 * 1024 * 1024
	manager.processQuota = 2 * manager.sessionQuota
	session, err := manager.Open("settle-allocation")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 800)
	for i := range entries {
		entries[i] = FileEntry{Name: fmt.Sprintf("item-%04d", i), Path: fmt.Sprintf("/root/item-%04d", i), Kind: string(FileKindRegular)}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"}); err != nil {
		t.Fatal(err)
	}
	actual, headroom, err := session.SettlementUsage()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(session.path)
	if err != nil {
		t.Fatal(err)
	}
	if actual != info.Size() || headroom < 0 {
		t.Fatalf("settlement usage actual=%d size=%d headroom=%d", actual, info.Size(), headroom)
	}
	if err := manager.SettleSession(session.id); err != nil {
		t.Fatal(err)
	}
	want := min(actual+headroom, manager.sessionQuota)
	if manager.reservations[session.id] != want || manager.reserved != want {
		t.Fatalf("settled reservation=%d reserved=%d want=%d", manager.reservations[session.id], manager.reserved, want)
	}
}

func TestVirtualResultCorruptionReturnsStorageFailure(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	session, err := manager.Open("corrupt")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := session.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(virtualResultEntriesBucket).Put(uint64Key(1), []byte("not-json"))
	}); err != nil {
		t.Fatal(err)
	}
	_, err = session.Page(VirtualResultPageRequest{})
	if !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("page error = %v", err)
	}
}

type failingVirtualResultFactory struct{ err error }

func (f failingVirtualResultFactory) Open(string, int64) (*bboltVirtualResultBacking, error) {
	return nil, f.err
}
func TestVirtualResultOpenFailureReleasesAdmission(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	manager.sessionQuota = 10
	manager.processQuota = 10
	manager.factory = failingVirtualResultFactory{err: errors.New("disk full")}
	session, err := manager.Open("bad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); err == nil {
		t.Fatal("expected promotion error")
	} else if !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("promotion error is not typed: %v", err)
	}
	if manager.reserved != 0 || len(manager.reservations) != 0 {
		t.Fatalf("leaked admission: reserved=%d", manager.reserved)
	}
}

func TestVirtualResultPromotionImportPreservesQuotaClassification(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	manager.sessionQuota = 1
	manager.processQuota = 2
	session, err := manager.Open("import-quota")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "accepted", Path: "/accepted"}}); err != nil {
		t.Fatal(err)
	}
	retained := session.backingDiagnostics().RetainedBytes
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = retained + 1
	manager.memory.mutex.Unlock()
	_, err = session.Append([]FileEntry{{Name: "trigger", Path: "/trigger"}})
	var classified *VirtualResultError
	if !errors.As(err, &classified) || classified.Code != VirtualResultQuotaExceeded || !IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		t.Fatalf("promotion import quota classification=%T %v", err, err)
	}
	if descriptor := session.Descriptor(); descriptor.TotalCount != 1 || session.backingDiagnostics().Kind != virtualResultBackingMemory {
		t.Fatalf("failed import changed authoritative result: descriptor=%+v diagnostics=%+v", descriptor, session.backingDiagnostics())
	}
	_ = manager.Close()
}

func TestVirtualResultDiskExhaustionHasDistinctFailureCode(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	manager.sessionQuota = 1024
	manager.processQuota = 1024
	manager.factory = failingVirtualResultFactory{err: syscall.ENOSPC}
	diskFull, err := manager.Open("disk-full-open")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := diskFull.Append([]FileEntry{{Name: "x", Path: "/x"}}); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("promotion ENOSPC error = %v", err)
	}
	if manager.reserved != 0 || len(manager.reservations) != 0 {
		t.Fatalf("open ENOSPC leaked admission: reserved=%d", manager.reserved)
	}

	manager = newVirtualResultManager(t.TempDir())
	session, err := manager.Open("disk-full-write")
	if err != nil {
		t.Fatal(err)
	}
	session.hooks.beforeAppend = func() error { return syscall.ENOSPC }
	if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("append ENOSPC error = %v", err)
	}
	if session.Descriptor().TotalCount != 0 {
		t.Fatalf("ENOSPC append published rows: %+v", session.Descriptor())
	}
	session.hooks.beforeAppend = nil
	if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}, {Name: "y", Path: "/y"}}); err != nil {
		t.Fatal(err)
	}
	session.hooks.beforePage = func() error { return syscall.ENOSPC }
	if _, err := session.Page(VirtualResultPageRequest{}); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("page ENOSPC error = %v", err)
	}
	session.hooks.beforePage = nil
	session.hooks.beforeSortBuild = func() error { return syscall.ENOSPC }
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"}); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("sort-build ENOSPC error = %v", err)
	}
	session.hooks.beforeSortBuild = nil
	session.hooks.beforeSortPublish = func() error { return syscall.ENOSPC }
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"}); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("sort-publish ENOSPC error = %v", err)
	}
	session.hooks.beforeSortPublish = nil
	session.hooks.beforeClose = func() error { return syscall.ENOSPC }
	if err := session.Close(); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("close ENOSPC error = %v", err)
	}
	if err := manager.Close(); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("manager did not retain close ENOSPC: %v", err)
	}
}

func TestVirtualResultInjectedFailuresPreserveStateAndCleanup(t *testing.T) {
	t.Run("append", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		session, err := manager.Open("append-failure")
		if err != nil {
			t.Fatal(err)
		}
		session.hooks.beforeAppend = func() error { return errors.New("write failed") }
		if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
			t.Fatalf("append error = %v", err)
		}
		if session.Descriptor().TotalCount != 0 {
			t.Fatalf("failed append changed descriptor: %+v", session.Descriptor())
		}
		_ = manager.Close()
	})
	t.Run("page", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		session, err := manager.Open("page-failure")
		if err != nil {
			t.Fatal(err)
		}
		session.hooks.beforePage = func() error { return errors.New("read failed") }
		if _, err := session.Page(VirtualResultPageRequest{}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
			t.Fatalf("page error = %v", err)
		}
		_ = manager.Close()
	})
	t.Run("sort build and publish", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		forceVirtualResultDisk(manager)
		session, err := manager.Open("sort-failure")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := session.Append([]FileEntry{{Name: "b", Path: "/b"}, {Name: "a", Path: "/a"}}); err != nil {
			t.Fatal(err)
		}
		session.hooks.beforeSortBuild = func() error { return errors.New("build failed") }
		if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
			t.Fatalf("build error = %v", err)
		}
		if session.Descriptor().OrderVersion != 0 {
			t.Fatal("failed build published an order")
		}
		if count := virtualResultSortBucketCount(t, session); count != 0 {
			t.Fatalf("failed build leaked %d sort buckets", count)
		}
		session.hooks.beforeSortBuild = nil
		first, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"})
		if err != nil {
			t.Fatal(err)
		}
		session.hooks.beforeSortPublish = func() error { return errors.New("publish failed") }
		if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "size", Direction: "desc"}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
			t.Fatalf("publish error = %v", err)
		}
		if after := session.Descriptor(); after.OrderVersion != first.OrderVersion || after.Sort != first.Sort {
			t.Fatalf("failed publish changed order: %+v", after)
		}
		if count := virtualResultSortBucketCount(t, session); count != 1 {
			t.Fatalf("failed publish left %d sort buckets", count)
		}
		_ = manager.Close()
	})
	for _, test := range []struct {
		name     string
		hook     func(*virtualResultSession)
		expected VirtualResultErrorCode
	}{
		{name: "close", hook: func(session *virtualResultSession) {
			session.hooks.beforeClose = func() error { return errors.New("close failed") }
		}, expected: VirtualResultStorageFailure},
		{name: "remove", hook: func(session *virtualResultSession) {
			session.hooks.beforeRemove = func() error { return syscall.ENOSPC }
		}, expected: VirtualResultDiskExhausted},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			forceVirtualResultDisk(manager)
			session, err := manager.Open(test.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.Append([]FileEntry{{Name: "x", Path: "/x"}}); err != nil {
				t.Fatal(err)
			}
			path := session.path
			test.hook(session)
			if err := session.Close(); !IsVirtualResultError(err, test.expected) {
				t.Fatalf("close error = %v", err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("database remains after injected failure: %v", err)
			}
			if err := manager.Close(); !IsVirtualResultError(err, test.expected) {
				t.Fatalf("manager did not retain close failure: %v", err)
			}
		})
	}
}

func virtualResultSortBucketCount(t *testing.T, session *virtualResultSession) int {
	t.Helper()
	count := 0
	if err := session.db.View(func(tx *bolt.Tx) error {
		return tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
			if strings.HasPrefix(string(name), "order-") || strings.HasPrefix(string(name), "sort-build-") {
				count++
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	return count
}

func names(entries []FileEntry) []string {
	result := make([]string, len(entries))
	for i := range entries {
		result[i] = entries[i].Name
	}
	return result
}

func TestVirtualResultConcurrentPagesAndClose(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("concurrent")
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]FileEntry, 600)
	for i := range entries {
		entries[i] = FileEntry{Name: "x", Path: filepath.Join("/r", string(rune(i+1)))}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	d := session.Descriptor()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(offset uint64) {
			defer wg.Done()
			_, _ = session.Page(VirtualResultPageRequest{ExpectedGeneration: d.Generation, ExpectedOrder: 0, Offset: offset, Limit: 64})
		}(uint64(i * 30))
	}
	wg.Wait()
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
}
