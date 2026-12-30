package fsbrowser

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

func newFinalizedMemoryVirtualResult(t *testing.T, manager *virtualResultManager, id string) *virtualResultSession {
	t.Helper()
	session, err := manager.Open(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "two", Path: "/" + id + "/two"}, {Name: "one", Path: "/" + id + "/one"}}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SettleSession(id); err != nil {
		t.Fatal(err)
	}
	if diagnostics := session.backingDiagnostics(); diagnostics.Kind != virtualResultBackingMemory || diagnostics.DiskReservation != 0 {
		t.Fatalf("memory finalization changed backing: %+v", diagnostics)
	}
	return session
}

func forceFinalizedVirtualResultPromotion(manager *virtualResultManager) {
	manager.memory.mutex.Lock()
	manager.memory.storeLimit = 1
	manager.memory.mutex.Unlock()
}

func TestFinalizedMemoryVirtualResultSortPromotionSettlesAndPreservesImmutability(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 16<<20)
	session := newFinalizedMemoryVirtualResult(t, manager, "finalized-sort")
	forceFinalizedVirtualResultPromotion(manager)
	descriptor, err := session.BuildSort(context.Background(), VirtualResultSort{Column: "name", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := session.backingDiagnostics()
	if diagnostics.Kind != virtualResultBackingDisk || diagnostics.DiskReservation <= 0 || diagnostics.DiskReservation >= manager.sessionQuota || descriptor.OrderVersion != 1 {
		t.Fatalf("finalized sort promotion was not settled: descriptor=%+v diagnostics=%+v", descriptor, diagnostics)
	}
	if _, err := session.Append([]FileEntry{{Name: "late", Path: "/late"}}); !IsVirtualResultError(err, VirtualResultStorageFailure) {
		t.Fatalf("finalized result accepted append: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFinalizedMemoryVirtualResultFreezePromotionSettles(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 16<<20)
	session, err := manager.Open("finalized-freeze")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "folder", Path: "/root/folder", Kind: string(FileKindDirectory), IsDir: true}, {Name: "child", Path: "/root/folder/child"}}); err != nil {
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
	if err := manager.SettleSession(session.id); err != nil {
		t.Fatal(err)
	}
	forceFinalizedVirtualResultPromotion(manager)
	ref, summary, err := manager.FreezeSelection(selection.Token, selection.Version, "/root", operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := session.backingDiagnostics()
	if summary.SourceCount != 1 || diagnostics.Kind != virtualResultBackingDisk || diagnostics.DiskReservation <= 0 || diagnostics.DiskReservation >= manager.sessionQuota {
		t.Fatalf("finalized freeze promotion was not settled: summary=%+v diagnostics=%+v", summary, diagnostics)
	}
	if err := manager.ReleaseFrozenSelection(ref.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFinalizedSmallPromotionsDoNotExhaustFourSessionDiskPool(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 16<<20)
	sessions := make([]*virtualResultSession, 0, 5)
	for i := range 5 {
		sessions = append(sessions, newFinalizedMemoryVirtualResult(t, manager, "finalized-pool-"+string(rune('a'+i))))
	}
	forceFinalizedVirtualResultPromotion(manager)
	for _, session := range sessions {
		if _, err := session.BuildSort(context.Background(), VirtualResultSort{Column: "name", Direction: "asc"}); err != nil {
			t.Fatalf("post-finalization promotion %s: %v", session.id, err)
		}
		if reservation := manager.diskReservation(session.id); reservation <= 0 || reservation >= manager.sessionQuota {
			t.Fatalf("session %s retained conservative reservation %d", session.id, reservation)
		}
	}
	if stats := manager.Stats(); stats.DiskBackedSessions != 5 || stats.DiskReservedBytes >= 4*manager.sessionQuota {
		t.Fatalf("five finalized promotions exhausted four-session pool: %+v", stats)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentFreezeWorkspacesHaveIndependentAdmissionOwners(t *testing.T) {
	for _, releaseFirst := range []int{0, 1} {
		t.Run(string(rune('A'+releaseFirst))+"-first", func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 16<<20)
			session, err := manager.Open("concurrent-workspaces")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.Append([]FileEntry{{Name: "one", Path: "/one"}, {Name: "two", Path: "/two"}}); err != nil {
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
			baseline := manager.memory.Stats()
			type admission struct {
				index int
				owner string
			}
			entered := make(chan admission, 2)
			gates := []chan struct{}{make(chan struct{}), make(chan struct{})}
			var next atomic.Int32
			session.hooks.afterWorkspaceAdmission = func(owner string) {
				index := int(next.Add(1) - 1)
				entered <- admission{index: index, owner: owner}
				<-gates[index]
			}
			type freezeResult struct {
				ref OperationSelectionRef
				err error
			}
			results := make(chan freezeResult, 2)
			var start sync.WaitGroup
			start.Add(2)
			for range 2 {
				go func() {
					start.Done()
					start.Wait()
					ref, _, err := manager.FreezeSelection(selection.Token, selection.Version, "/", operationSelectionKindCopy)
					results <- freezeResult{ref: ref, err: err}
				}()
			}
			firstAdmission, secondAdmission := <-entered, <-entered
			if firstAdmission.owner == secondAdmission.owner {
				t.Fatalf("concurrent workspaces shared owner %q", firstAdmission.owner)
			}
			live := manager.memory.Stats()
			if live.ReservationCount != baseline.ReservationCount+2 || live.ReservedBytes <= baseline.ReservedBytes || manager.memory.Reservation(firstAdmission.owner) == 0 || manager.memory.Reservation(secondAdmission.owner) == 0 {
				t.Fatalf("concurrent workspace accounting baseline=%+v live=%+v first=%d second=%d", baseline, live, manager.memory.Reservation(firstAdmission.owner), manager.memory.Reservation(secondAdmission.owner))
			}
			session.mutex.Lock()
			workspaceReserved := session.workspaceReservedBytes
			session.mutex.Unlock()
			if workspaceReserved != manager.memory.Reservation(firstAdmission.owner)+manager.memory.Reservation(secondAdmission.owner) {
				t.Fatalf("per-session workspace accounting=%d first=%d second=%d", workspaceReserved, manager.memory.Reservation(firstAdmission.owner), manager.memory.Reservation(secondAdmission.owner))
			}
			admissions := []admission{firstAdmission, secondAdmission}
			close(gates[admissions[releaseFirst].index])
			firstResult := <-results
			if firstResult.err != nil {
				t.Fatal(firstResult.err)
			}
			remaining := admissions[1-releaseFirst].owner
			if manager.memory.Reservation(remaining) == 0 || manager.memory.Stats().ReservationCount != baseline.ReservationCount+1 {
				t.Fatalf("first release dropped live workspace %q: %+v", remaining, manager.memory.Stats())
			}
			close(gates[admissions[1-releaseFirst].index])
			secondResult := <-results
			if secondResult.err != nil {
				t.Fatal(secondResult.err)
			}
			if stats := manager.memory.Stats(); stats != baseline {
				t.Fatalf("workspace release did not restore baseline: got=%+v want=%+v", stats, baseline)
			}
			session.mutex.Lock()
			workspaceReserved = session.workspaceReservedBytes
			session.mutex.Unlock()
			if workspaceReserved != 0 {
				t.Fatalf("workspace lifetime retained %d bytes", workspaceReserved)
			}
			if err := manager.ReleaseFrozenSelection(firstResult.ref.ID); err != nil {
				t.Fatal(err)
			}
			if err := manager.ReleaseFrozenSelection(secondResult.ref.ID); err != nil {
				t.Fatal(err)
			}
			session.hooks.afterWorkspaceAdmission = nil
			if err := manager.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
