package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"syscall"
	"testing"
)

func TestVirtualResultSmallSessionRemainsMemoryOnly(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("small-memory")
	if err != nil {
		t.Fatal(err)
	}
	if manager.tempRoot != "" || len(manager.databasePaths()) != 0 {
		t.Fatalf("open created disk storage: root=%q paths=%v", manager.tempRoot, manager.databasePaths())
	}
	if _, err := session.Append([]FileEntry{{Name: "small", Path: "/small", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	diagnostics := session.backingDiagnostics()
	if diagnostics.Kind != virtualResultBackingMemory || diagnostics.Path != "" || diagnostics.RetainedBytes == 0 || diagnostics.MemoryReservation != diagnostics.RetainedBytes || diagnostics.DiskReservation != 0 || diagnostics.AllocatedBytes != 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.memory.validateEmpty(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualResultAppendPromotesAtExactProjectedThreshold(t *testing.T) {
	entry := FileEntry{Name: "threshold", Path: "/threshold", Kind: string(FileKindRegular)}
	probe := newMemoryVirtualResultBacking()
	projected := probe.ProjectedAppendBytes(prepareStoredVirtualResultRows(1, []FileEntry{entry}))
	for _, test := range []struct {
		name      string
		limit     int64
		wantKind  virtualResultBackingKind
		wantFiles int
	}{
		{name: "one below", limit: projected + 1, wantKind: virtualResultBackingMemory},
		{name: "exact", limit: projected, wantKind: virtualResultBackingDisk, wantFiles: 1},
		{name: "one above", limit: projected - 1, wantKind: virtualResultBackingDisk, wantFiles: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(test.limit, 1<<30)
			session, err := manager.Open("threshold")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.Append([]FileEntry{entry}); err != nil {
				t.Fatal(err)
			}
			if got := session.backingDiagnostics().Kind; got != test.wantKind {
				t.Fatalf("backing = %s, want %s (projected=%d limit=%d)", got, test.wantKind, projected, test.limit)
			}
			if test.wantFiles > 0 {
				info, err := os.Stat(session.backingDiagnostics().Path)
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf("promoted file info=%v err=%v", info, err)
				}
			}
			_ = manager.Close()
		})
	}
}

func TestVirtualResultPromotionPreservesIdentityRowsAndSelection(t *testing.T) {
	first := FileEntry{Name: "first", Path: "/first", Kind: string(FileKindRegular), SizeBytes: 4}
	second := FileEntry{Name: "second", Path: "/second", Kind: string(FileKindRegular), SizeBytes: 6}
	probe := newMemoryVirtualResultBacking()
	firstRows := prepareStoredVirtualResultRows(1, []FileEntry{first})
	if _, err := probe.AppendRows(firstRows); err != nil {
		t.Fatal(err)
	}
	secondProjected := probe.ProjectedAppendBytes(prepareStoredVirtualResultRows(2, []FileEntry{second}))

	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(secondProjected, 1<<30)
	session, err := manager.Open("promote")
	if err != nil {
		t.Fatal(err)
	}
	firstResult, err := session.Append([]FileEntry{first})
	if err != nil || !reflect.DeepEqual(firstResult.RowIDs, []uint64{1}) {
		t.Fatalf("first append=%+v err=%v", firstResult, err)
	}
	before := session.Descriptor()
	selection, err := manager.CreateSelection(session.id, before.Generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionToggleRow, RowID: 1})
	if err != nil {
		t.Fatal(err)
	}
	secondResult, err := session.Append([]FileEntry{second})
	if err != nil || !reflect.DeepEqual(secondResult.RowIDs, []uint64{2}) {
		t.Fatalf("second append=%+v err=%v", secondResult, err)
	}
	after := session.Descriptor()
	if after.SessionID != before.SessionID || after.Generation != before.Generation || after.OrderVersion != before.OrderVersion || after.TotalCount != 2 {
		t.Fatalf("identity changed: before=%+v after=%+v", before, after)
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: after.Generation, ExpectedOrder: after.OrderVersion, Sort: after.Sort, SelectionToken: selection.Token})
	if err != nil || len(page.Rows) != 2 || page.Rows[0].RowID != 1 || !page.Rows[0].Selected || page.Rows[1].RowID != 2 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if diagnostics := session.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
	diagnostics := session.backingDiagnostics()
	if diagnostics.MemoryReservation != 0 || diagnostics.DiskReservation != manager.sessionQuota || diagnostics.AllocatedBytes <= 0 {
		t.Fatalf("promoted accounting diagnostics=%+v", diagnostics)
	}
	_ = manager.Close()
}

func TestVirtualResultFailedPromotionKeepsMemoryAuthoritative(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("failed-promotion")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "kept", Path: "/kept"}}); err != nil {
		t.Fatal(err)
	}
	before := session.Descriptor()
	manager.factory = failingVirtualResultFactory{err: errors.New("candidate failed")}
	manager.memory.storeLimit = session.backingDiagnostics().RetainedBytes + 1
	if _, err := session.Append([]FileEntry{{Name: "rejected", Path: "/rejected"}}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("promotion error=%v", err)
	}
	after := session.Descriptor()
	if !reflect.DeepEqual(after, before) || session.backingDiagnostics().Kind != virtualResultBackingMemory {
		t.Fatalf("failed promotion changed state: before=%+v after=%+v diagnostics=%+v", before, after, session.backingDiagnostics())
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: before.Generation, ExpectedOrder: before.OrderVersion, Sort: before.Sort})
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Entry.Name != "kept" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	_ = manager.Close()
}

func TestVirtualResultFreezeWorkspaceCanTriggerPromotion(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("freeze-promote")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "folder", Path: "/root/folder", Kind: string(FileKindDirectory), IsDir: true}, {Name: "child", Path: "/root/folder/child", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}
	manager.memory.storeLimit = session.backingDiagnostics().RetainedBytes + 1
	ref, summary, err := manager.FreezeSelection(selection.Token, selection.Version, "/root", operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SourceCount != 1 || summary.Preview[0].Path != "/root/folder" || session.backingDiagnostics().Kind != virtualResultBackingDisk {
		t.Fatalf("summary=%+v diagnostics=%+v", summary, session.backingDiagnostics())
	}
	manager.ReleaseFrozenSelection(ref.ID)
	_ = manager.Close()
}

func TestVirtualResultMemorySortFailureRollsBackReservation(t *testing.T) {
	for _, test := range []struct {
		name string
		hook func(*virtualResultSession)
		ctx  func() context.Context
	}{
		{name: "build failure", hook: func(session *virtualResultSession) {
			session.hooks.beforeSortBuild = func() error { return syscall.ENOSPC }
		}, ctx: context.Background},
		{name: "publish failure", hook: func(session *virtualResultSession) {
			session.hooks.beforeSortPublish = func() error { return errors.New("publish failed") }
		}, ctx: context.Background},
		{name: "canceled", hook: func(*virtualResultSession) {}, ctx: func() context.Context {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
			session, err := manager.Open("sort-rollback")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.Append([]FileEntry{{Name: "b", Path: "/b"}, {Name: "a", Path: "/a"}}); err != nil {
				t.Fatal(err)
			}
			before := session.backingDiagnostics()
			test.hook(session)
			if _, err := session.BuildSort(test.ctx(), VirtualResultSort{Column: "name", Direction: "asc"}); err == nil {
				t.Fatal("sort unexpectedly succeeded")
			}
			after := session.backingDiagnostics()
			if after.RetainedBytes != before.RetainedBytes || after.MemoryReservation != before.MemoryReservation || session.Descriptor().OrderVersion != 0 {
				t.Fatalf("failed sort retained accounting/state: before=%+v after=%+v descriptor=%+v", before, after, session.Descriptor())
			}
			_ = manager.Close()
		})
	}
}

func TestVirtualResultMemoryCloseFailureDropsReferencesAndReservation(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("close-memory-failure")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "owned", Path: "/owned"}}); err != nil {
		t.Fatal(err)
	}
	backing := session.backing.(*memoryVirtualResultBacking)
	session.hooks.beforeClose = func() error { return errors.New("injected close report") }
	if err := session.Close(); !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("close error=%v", err)
	}
	if backing.RetainedBytes() != 0 || manager.memory.Reservation(session.memoryReservationKey) != 0 {
		t.Fatalf("failed close retained backing=%d reservation=%d", backing.RetainedBytes(), manager.memory.Reservation(session.memoryReservationKey))
	}
	_ = manager.Close()
}

func TestVirtualResultSharedMemoryBudgetPromotesRequestingSession(t *testing.T) {
	entry := FileEntry{Name: "small", Path: "/small", Kind: string(FileKindRegular)}
	probe := newMemoryVirtualResultBacking()
	perSession := probe.ProjectedAppendBytes(prepareStoredVirtualResultRows(1, []FileEntry{entry}))
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(perSession+1, 4*perSession+1)
	for i := range 5 {
		session, err := manager.Open(fmt.Sprintf("budget-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := session.Append([]FileEntry{entry}); err != nil {
			t.Fatal(err)
		}
		want := virtualResultBackingMemory
		if i == 4 {
			want = virtualResultBackingDisk
		}
		if got := session.backingDiagnostics().Kind; got != want {
			t.Fatalf("session %d backing=%s want=%s stats=%+v", i, got, want, manager.memory.Stats())
		}
	}
	if stats := manager.memory.Stats(); stats.ReservedBytes != 4*perSession || stats.ReservationCount != 4 {
		t.Fatalf("shared reservations=%+v", stats)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.memory.validateEmpty(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualResultOversizedAndBatchAppendPromoteWithoutLosingRows(t *testing.T) {
	for _, test := range []struct {
		name    string
		entries []FileEntry
	}{
		{name: "oversized record", entries: []FileEntry{{Name: "large", Path: "/" + string(make([]byte, 4096))}}},
		{name: "256 row batch", entries: func() []FileEntry {
			entries := make([]FileEntry, 256)
			for i := range entries {
				entries[i] = FileEntry{Name: fmt.Sprintf("row-%03d", i), Path: fmt.Sprintf("/row-%03d", i)}
			}
			return entries
		}()},
	} {
		t.Run(test.name, func(t *testing.T) {
			projection := newMemoryVirtualResultBacking().ProjectedAppendBytes(prepareStoredVirtualResultRows(1, test.entries))
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(projection, 1<<30)
			session, err := manager.Open("batch")
			if err != nil {
				t.Fatal(err)
			}
			result, err := session.Append(test.entries)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.RowIDs) != len(test.entries) || session.Descriptor().TotalCount != uint64(len(test.entries)) || session.backingDiagnostics().Kind != virtualResultBackingDisk {
				t.Fatalf("append=%+v descriptor=%+v diagnostics=%+v", result, session.Descriptor(), session.backingDiagnostics())
			}
			_ = manager.Close()
		})
	}
}

func TestVirtualResultPageReadsOldBackingDuringPromotion(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("page-during-promotion")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "first", Path: "/first"}}); err != nil {
		t.Fatal(err)
	}
	before := session.Descriptor()
	retained := session.backingDiagnostics().RetainedBytes
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = retained + 1
	manager.memory.mutex.Unlock()
	entered := make(chan struct{})
	release := make(chan struct{})
	session.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionImport {
			close(entered)
			<-release
		}
		return nil
	}
	appendDone := make(chan error, 1)
	go func() {
		_, err := session.Append([]FileEntry{{Name: "second", Path: "/second"}})
		appendDone <- err
	}()
	<-entered
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: before.Generation, ExpectedOrder: before.OrderVersion, Sort: before.Sort})
	if err != nil || len(page.Rows) != 1 || page.Rows[0].Entry.Name != "first" {
		t.Fatalf("page during promotion=%+v err=%v", page, err)
	}
	close(release)
	if err := <-appendDone; err != nil {
		t.Fatal(err)
	}
	after := session.Descriptor()
	page, err = session.Page(VirtualResultPageRequest{ExpectedGeneration: after.Generation, ExpectedOrder: after.OrderVersion, Sort: after.Sort})
	if err != nil || len(page.Rows) != 2 || session.backingDiagnostics().PromotionCount != 1 {
		t.Fatalf("page after promotion=%+v err=%v diagnostics=%+v", page, err, session.backingDiagnostics())
	}
	_ = manager.Close()
}

func TestVirtualResultConcurrentAppendSortFreezePromoteOnce(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	session, err := manager.Open("concurrent-triggers")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "b", Path: "/b"}, {Name: "a", Path: "/a"}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}
	before := session.Descriptor()
	retained := session.backingDiagnostics().RetainedBytes
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = retained + 1
	manager.memory.mutex.Unlock()
	promotionEntered := make(chan struct{})
	releasePromotion := make(chan struct{})
	session.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
		if stage == virtualResultPromotionImport {
			close(promotionEntered)
			<-releasePromotion
		}
		return nil
	}
	appendDone := make(chan struct{})
	var wg sync.WaitGroup
	var appendResult VirtualResultAppendResult
	var appendErr, sortErr, freezeErr error
	var ref OperationSelectionRef
	var summary OperationSourceSummary
	wg.Add(1)
	go func() {
		defer wg.Done()
		appendResult, appendErr = session.Append([]FileEntry{{Name: "c", Path: "/c"}})
		close(appendDone)
	}()
	<-promotionEntered
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionToggleRow, RowID: 1})
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: before.Generation, ExpectedOrder: before.OrderVersion, Sort: before.Sort, SelectionToken: selection.Token, Limit: 10})
	if err != nil || len(page.Rows) != 2 || page.Rows[0].Entry.Name != "b" || page.Rows[0].Selected || !page.Rows[1].Selected {
		t.Fatalf("page/selection during blocked promotion = %+v err=%v", page, err)
	}
	start := make(chan struct{})
	freezeSnapshotCaptured := make(chan struct{})
	continueFreeze := make(chan struct{})
	session.hooks.afterFreezeSnapshot = func() {
		close(freezeSnapshotCaptured)
		<-continueFreeze
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, sortErr = session.BuildSort(context.Background(), VirtualResultSort{Column: "name", Direction: "asc"})
	}()
	go func() {
		defer wg.Done()
		<-start
		ref, summary, freezeErr = manager.FreezeSelection(selection.Token, selection.Version, "/", operationSelectionKindCopy)
	}()
	close(start)
	<-freezeSnapshotCaptured
	close(releasePromotion)
	close(continueFreeze)
	wg.Wait()
	<-appendDone
	if appendErr != nil || sortErr != nil || freezeErr != nil {
		t.Fatalf("append err=%v sort err=%v freeze err=%v", appendErr, sortErr, freezeErr)
	}
	if !reflect.DeepEqual(appendResult.RowIDs, []uint64{3}) || summary.SourceCount != 1 || ref.ID == "" {
		t.Fatalf("trigger publications: append=%+v ref=%+v summary=%+v", appendResult, ref, summary)
	}
	after := session.Descriptor()
	if diagnostics := session.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 || after.OrderVersion != 1 || after.TotalCount != 3 {
		t.Fatalf("diagnostics=%+v descriptor=%+v", diagnostics, session.Descriptor())
	}
	page, err = session.Page(VirtualResultPageRequest{ExpectedGeneration: after.Generation, ExpectedOrder: after.OrderVersion, Sort: after.Sort, SelectionToken: selection.Token, Limit: 10})
	if err != nil || len(page.Rows) != 3 || page.Rows[0].Entry.Name != "a" || page.Rows[1].Entry.Name != "b" || page.Rows[2].Entry.Name != "c" || !page.Rows[0].Selected || page.Rows[1].Selected || !page.Rows[2].Selected {
		t.Fatalf("stable page/order/selection after triggers = %+v err=%v", page, err)
	}
	var frozenSources []string
	if err := manager.ForEachFrozenSource(ref, func(source CopySource) error {
		frozenSources = append(frozenSources, source.Name)
		return nil
	}); err != nil || !reflect.DeepEqual(frozenSources, []string{"a"}) {
		t.Fatalf("stable frozen reference = %v err=%v", frozenSources, err)
	}
	if stats := manager.Stats(); stats.PromotionAttempts != 1 || stats.PromotionSuccesses != 1 || stats.RetainedCleanupFailures != 0 {
		t.Fatalf("concurrent trigger accounting = %+v", stats)
	}
	if err := manager.ReleaseFrozenSelection(ref.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseSelection(selection.Token); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseSession(session.id); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.memory.validateEmpty(); err != nil {
		t.Fatal(err)
	}
}
