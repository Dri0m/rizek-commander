package fsbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func newVirtualResultFaultSession(t *testing.T, id string) (*virtualResultManager, *virtualResultSession) {
	t.Helper()
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "kept", Path: "/kept", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	retained := session.backingDiagnostics().RetainedBytes
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = retained + 1
	manager.memory.mutex.Unlock()
	return manager, session
}

func TestVirtualResultPromotionFaultMatrixPreservesAuthoritativeState(t *testing.T) {
	stages := []virtualResultPromotionStage{
		virtualResultPromotionRootCreate,
		virtualResultPromotionRootChmod,
		virtualResultPromotionCandidate,
		virtualResultPromotionDatabaseCreate,
		virtualResultPromotionDatabaseChmod,
		virtualResultPromotionDatabaseOpen,
		virtualResultPromotionDatabaseInit,
		virtualResultPromotionImport,
		virtualResultPromotionValidate,
		virtualResultPromotionPublish,
	}
	for _, stage := range stages {
		t.Run(string(stage), func(t *testing.T) {
			manager, session := newVirtualResultFaultSession(t, "fault-"+string(stage))
			injected := errors.New("injected " + string(stage) + " failure")
			session.hooks.beforePromotion = func(current virtualResultPromotionStage) error {
				if current == stage {
					return injected
				}
				return nil
			}
			before := session.Descriptor()
			_, err := session.Append([]FileEntry{{Name: "rejected", Path: "/rejected", Kind: string(FileKindRegular)}})
			if !errors.Is(err, injected) || !IsVirtualResultError(err, VirtualResultStorageFailure) {
				t.Fatalf("stage %s error = %v", stage, err)
			}
			if after := session.Descriptor(); !reflect.DeepEqual(after, before) || session.backingDiagnostics().Kind != virtualResultBackingMemory {
				t.Fatalf("stage %s changed authoritative state: before=%+v after=%+v diagnostics=%+v", stage, before, after, session.backingDiagnostics())
			}
			stats := manager.Stats()
			if stats.PromotionAttempts != 1 || stats.PromotionSuccesses != 0 || stats.RetainedCleanupFailures != 0 || stats.DiskReservedBytes != 0 {
				t.Fatalf("stage %s accounting = %+v", stage, stats)
			}
			if manager.tempRoot != "" {
				entries, readErr := os.ReadDir(manager.tempRoot)
				if readErr != nil || len(entries) != 0 {
					t.Fatalf("stage %s candidate artifacts = %v err=%v", stage, entries, readErr)
				}
			}
			session.hooks.beforePromotion = nil
			if err := manager.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVirtualResultAppendPublicationIsAtomic(t *testing.T) {
	for _, test := range []struct {
		name string
		open func(*testing.T) (*virtualResultManager, *virtualResultSession)
	}{
		{name: "memory", open: func(t *testing.T) (*virtualResultManager, *virtualResultSession) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
			session, err := manager.Open("atomic-memory")
			if err != nil {
				t.Fatal(err)
			}
			return manager, session
		}},
		{name: "promotion", open: func(t *testing.T) (*virtualResultManager, *virtualResultSession) {
			return newVirtualResultFaultSession(t, "atomic-promotion")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, session := test.open(t)
			before := session.Descriptor()
			entered := make(chan struct{})
			release := make(chan struct{})
			session.hooks.beforeAppendPublish = func() {
				close(entered)
				<-release
			}
			appendDone := make(chan error, 1)
			go func() {
				_, err := session.Append([]FileEntry{{Name: "published", Path: "/published"}})
				appendDone <- err
			}()
			<-entered
			pageStarted := make(chan struct{})
			pageDone := make(chan struct {
				page VirtualResultPage
				err  error
			}, 1)
			go func() {
				close(pageStarted)
				page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: before.Generation, ExpectedOrder: before.OrderVersion, Sort: before.Sort})
				pageDone <- struct {
					page VirtualResultPage
					err  error
				}{page: page, err: err}
			}()
			<-pageStarted
			select {
			case result := <-pageDone:
				t.Fatalf("page crossed partial append publication: page=%+v err=%v", result.page, result.err)
			case <-time.After(50 * time.Millisecond):
			}
			close(release)
			if err := <-appendDone; err != nil {
				t.Fatalf("append: %v", err)
			}
			result := <-pageDone
			if result.err != nil || result.page.TotalCount != before.TotalCount+1 || uint64(len(result.page.Rows)) != before.TotalCount+1 {
				t.Fatalf("page after atomic append = %+v err=%v", result.page, result.err)
			}
			session.hooks.beforeAppendPublish = nil
			if err := manager.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVirtualResultSortPublicationIsAtomic(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	session, err := manager.Open("atomic-sort")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "two", Path: "/two"}, {Name: "one", Path: "/one"}}); err != nil {
		t.Fatal(err)
	}
	before := session.Descriptor()
	entered := make(chan struct{})
	release := make(chan struct{})
	session.hooks.beforeSortFacadePublish = func() {
		close(entered)
		<-release
	}
	sortDone := make(chan struct {
		descriptor VirtualResultDescriptor
		err        error
	}, 1)
	go func() {
		descriptor, err := session.BuildSort(context.Background(), VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
		sortDone <- struct {
			descriptor VirtualResultDescriptor
			err        error
		}{descriptor: descriptor, err: err}
	}()
	<-entered
	pageDone := make(chan error, 1)
	go func() {
		_, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: before.Generation, ExpectedOrder: before.OrderVersion, Sort: before.Sort})
		pageDone <- err
	}()
	select {
	case err := <-pageDone:
		t.Fatalf("page crossed partial sort publication: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	sorted := <-sortDone
	if sorted.err != nil || sorted.descriptor.OrderVersion != before.OrderVersion+1 {
		t.Fatalf("sort publication = %+v err=%v", sorted.descriptor, sorted.err)
	}
	if err := <-pageDone; !IsVirtualResultError(err, VirtualResultStaleOrder) {
		t.Fatalf("old page request after sort publication = %v", err)
	}
	session.hooks.beforeSortFacadePublish = nil
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: sorted.descriptor.Generation, ExpectedOrder: sorted.descriptor.OrderVersion, Sort: sorted.descriptor.Sort})
	if err != nil || len(page.Rows) != 2 || page.Rows[0].Entry.Name != "one" {
		t.Fatalf("new sorted page = %+v err=%v", page, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualResultCandidateValidationRejectsCorruption(t *testing.T) {
	for _, test := range []struct {
		name    string
		corrupt func(*testing.T, *bboltVirtualResultBacking)
	}{
		{name: "stored row identity", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				value, err := encodeStoredVirtualResultEntry(storedVirtualResultEntry{RowID: 7, Entry: FileEntry{Name: "one", Path: "/one"}})
				if err != nil {
					return err
				}
				return tx.Bucket(virtualResultEntriesBucket).Put(uint64Key(1), value)
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "published order", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			backing.mutex.Lock()
			name := backing.orderBucket
			backing.mutex.Unlock()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				return tx.Bucket([]byte(name)).Put(uint64Key(0), uint64Key(2))
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "row contents", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				value, err := encodeStoredVirtualResultEntry(storedVirtualResultEntry{RowID: 1, Entry: FileEntry{Name: "changed", Path: "/changed"}})
				if err != nil {
					return err
				}
				return tx.Bucket(virtualResultEntriesBucket).Put(uint64Key(1), value)
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "noncontiguous order rank", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			backing.mutex.Lock()
			name := backing.orderBucket
			backing.mutex.Unlock()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				bucket := tx.Bucket([]byte(name))
				if err := bucket.Delete(uint64Key(0)); err != nil {
					return err
				}
				return bucket.Put(uint64Key(2), uint64Key(1))
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "short order key", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			backing.mutex.Lock()
			name := backing.orderBucket
			backing.mutex.Unlock()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				return tx.Bucket([]byte(name)).Put([]byte{0}, uint64Key(1))
			}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "short order value", corrupt: func(t *testing.T, backing *bboltVirtualResultBacking) {
			t.Helper()
			backing.mutex.Lock()
			name := backing.orderBucket
			backing.mutex.Unlock()
			if err := backing.db.Update(func(tx *bolt.Tx) error {
				return tx.Bucket([]byte(name)).Put(uint64Key(0), []byte{1})
			}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			backing, err := openBboltVirtualResultBacking(t.TempDir(), 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			rows := prepareStoredVirtualResultRows(1, []FileEntry{{Name: "one", Path: "/one"}, {Name: "two", Path: "/two"}})
			if accepted, err := backing.AppendRows(rows); err != nil || accepted != 2 {
				t.Fatalf("append accepted=%d err=%v", accepted, err)
			}
			if err := backing.ImportOrder([]uint64{1, 2}); err != nil {
				t.Fatal(err)
			}
			digest, err := virtualResultRowsDigest(rows)
			if err != nil {
				t.Fatal(err)
			}
			if err := backing.Validate(2, []uint64{1, 2}, digest); err != nil {
				t.Fatalf("valid candidate rejected: %v", err)
			}
			test.corrupt(t, backing)
			if err := backing.Validate(2, []uint64{1, 2}, digest); !IsVirtualResultError(err, VirtualResultStorageFailure) {
				t.Fatalf("corrupt candidate validation = %v", err)
			}
			if err := backing.Close(virtualResultStoreHooks{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func encodeStoredVirtualResultEntry(row storedVirtualResultEntry) ([]byte, error) {
	return jsonMarshalVirtualResultTestValue(row)
}

// Kept as a small seam so corruption setup remains explicit without changing
// production encoding helpers.
func jsonMarshalVirtualResultTestValue(value any) ([]byte, error) {
	return json.Marshal(value)
}

func TestVirtualResultPostPublishSettlementFailureKeepsDiskAndReservation(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	session, err := manager.Open("settlement-retry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "kept", Path: "/kept"}}); err != nil {
		t.Fatal(err)
	}
	fullReservation := manager.diskReservation(session.id)
	session.hooks.beforeSettlement = func() error { return syscall.ENOSPC }
	if err := manager.SettleSession(session.id); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("settlement failure = %v", err)
	}
	stats := manager.Stats()
	if stats.DiskBackedSessions != 1 || stats.RetainedCleanupFailures != 1 || manager.diskReservation(session.id) != fullReservation {
		t.Fatalf("failed settlement accounting = %+v reservation=%d want=%d", stats, manager.diskReservation(session.id), fullReservation)
	}
	descriptor := session.Descriptor()
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort})
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Entry.Name != "kept" {
		t.Fatalf("authoritative disk page after settlement failure = %+v err=%v", page, err)
	}
	session.hooks.beforeSettlement = nil
	if err := manager.SettleSession(session.id); err != nil {
		t.Fatalf("settlement retry: %v", err)
	}
	if stats := manager.Stats(); stats.RetainedCleanupFailures != 0 || manager.diskReservation(session.id) >= fullReservation {
		t.Fatalf("settlement retry accounting = %+v reservation=%d", stats, manager.diskReservation(session.id))
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualResultManagerStatsTrackMemoryDiskPromotionsAndCleanup(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	memorySession, err := manager.Open("memory")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memorySession.Append([]FileEntry{{Name: "memory", Path: "/memory"}}); err != nil {
		t.Fatal(err)
	}
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = 1
	manager.memory.mutex.Unlock()
	diskSession, err := manager.Open("disk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := diskSession.Append([]FileEntry{{Name: "disk", Path: "/disk"}}); err != nil {
		t.Fatal(err)
	}
	stats := manager.Stats()
	if stats.MemoryBackedSessions != 1 || stats.MemoryBackedBytes <= 0 || stats.DiskBackedSessions != 1 || stats.DiskBackedBytes <= 0 || stats.PromotionAttempts != 1 || stats.PromotionSuccesses != 1 || stats.DiskReservedBytes != manager.sessionQuota {
		t.Fatalf("aggregate stats = %+v", stats)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	stats = manager.Stats()
	if stats.MemoryBackedSessions != 0 || stats.DiskBackedSessions != 0 || stats.DiskReservedBytes != 0 || stats.RetainedCleanupFailures != 0 || stats.PromotionAttempts != 1 || stats.PromotionSuccesses != 1 {
		t.Fatalf("closed stats = %+v", stats)
	}
}

type pathLeakingVirtualResultFactory struct {
	root string
	err  error
}

func (f *pathLeakingVirtualResultFactory) Open(root string, _ int64) (*bboltVirtualResultBacking, error) {
	f.root = root
	return nil, fmt.Errorf("open %s/private.db: %w", root, f.err)
}

func TestVirtualResultWailsErrorsRedactTemporaryPaths(t *testing.T) {
	manager, session := newVirtualResultFaultSession(t, "redaction")
	sentinel := errors.New("permission denied")
	factory := &pathLeakingVirtualResultFactory{err: sentinel}
	manager.factory = factory
	_, err := session.Append([]FileEntry{{Name: "rejected", Path: "/rejected"}})
	if err == nil || !errors.Is(err, sentinel) || !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("redacted error identity/classification = %v", err)
	}
	if factory.root == "" || strings.Contains(err.Error(), factory.root) || !strings.Contains(err.Error(), virtualResultPrivatePathPlaceholder) {
		t.Fatalf("private path was not redacted: root=%q err=%q", factory.root, err)
	}
	if stats := manager.Stats(); stats.DiskReservedBytes != 0 || stats.RetainedCleanupFailures != 0 {
		t.Fatalf("redacted open failure leaked accounting: %+v", stats)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}
