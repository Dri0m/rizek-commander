package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestArchiveBrowseCapacityBoundaryAndReservations(t *testing.T) {
	if archiveBrowseDefaultMinimumFreeBytes != 1*1024*1024*1024 {
		t.Fatalf("default minimum free bytes = %d", archiveBrowseDefaultMinimumFreeBytes)
	}
	const minimumFree = int64(10)
	const available = int64(110)
	if archiveBrowseCapacityFits(available, 0, 100, minimumFree) {
		t.Fatal("exact minimum-free boundary should be low space")
	}
	if !archiveBrowseCapacityFits(available, 0, 99, minimumFree) {
		t.Fatal("one byte above the minimum-free boundary should fit")
	}

	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     t.TempDir(),
		archiveBrowseMinimumFreeBytes: minimumFree,
		archiveBrowseSpaceProbe:       func(string) (int64, error) { return available, nil },
	})
	defer browser.Close()

	if _, known, err := browser.reserveArchiveBrowseStorage(60); err != nil || !known {
		t.Fatalf("first reservation = known %v, err %v", known, err)
	}
	if _, known, err := browser.reserveArchiveBrowseStorage(41); !known || err == nil {
		t.Fatalf("overlapping reservation = known %v, err %v", known, err)
	}
	browser.releaseArchiveBrowseStorage(60)
	if _, known, err := browser.reserveArchiveBrowseStorage(99); err != nil || !known {
		t.Fatalf("above-floor reservation after release = known %v, err %v", known, err)
	}
}

func TestArchiveBrowseReservationProbeIsAtomicWithLedgerChanges(t *testing.T) {
	probeStarted := make(chan struct{})
	probeContinue := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     t.TempDir(),
		archiveBrowseMinimumFreeBytes: 10,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			close(probeStarted)
			<-probeContinue
			return 110, nil
		},
	})
	defer browser.Close()
	browser.archiveBrowseStorageReserved = 60

	reserved := make(chan error, 1)
	go func() {
		_, _, err := browser.reserveArchiveBrowseStorage(50)
		reserved <- err
	}()
	<-probeStarted
	released := make(chan struct{})
	go func() {
		browser.releaseArchiveBrowseStorage(60)
		close(released)
	}()
	select {
	case <-released:
		t.Fatal("ledger changed while the capacity probe was in flight")
	case <-time.After(20 * time.Millisecond):
	}
	close(probeContinue)
	if err := <-reserved; err == nil {
		t.Fatal("reservation ignored bytes reserved during its capacity probe")
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("ledger release remained blocked after capacity admission")
	}
}

func TestArchiveBrowsePreflightWarnsAtThresholdAndRejectsKnownInsufficientSpace(t *testing.T) {
	root := t.TempDir()
	outer := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outer, map[string][]byte{"nested.tar": bytes.Repeat([]byte{'x'}, 8)})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     root,
		archiveBrowseWarningThreshold: 8,
		archiveBrowseMinimumFreeBytes: 4,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return archiveBrowseIndexDiskReservation + 11, nil
		},
	})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(outer)
	entry := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested.tar")

	preflight := browser.CheckArchiveBrowseIndexPreflight(ArchiveBrowseIndexRequest{SourcePath: entry.Path})
	if !preflight.MaterializationNeeded || !preflight.TemporaryBytesKnown || preflight.TemporaryBytes != 8 {
		t.Fatalf("preflight size = %#v", preflight)
	}
	if !preflight.LargePayloadWarning || preflight.WarningThresholdBytes != 8 {
		t.Fatalf("preflight warning = %#v", preflight)
	}
	if preflight.ErrorCode != ArchiveBrowseIndexInsufficientSpace {
		t.Fatalf("preflight error code = %q", preflight.ErrorCode)
	}

	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: entry.Path})
	failed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if failed.FailureCode != ArchiveBrowseIndexInsufficientSpace || !failed.TemporaryBytesKnown || failed.TemporaryBytes != 8 {
		t.Fatalf("failed start snapshot = %#v", failed)
	}
	if browser.archiveBrowseTempStore.root != "" {
		t.Fatalf("insufficient start created temporary root %q", browser.archiveBrowseTempStore.root)
	}
}

func TestArchiveBrowseProbeFailureProceedsBestEffort(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: t.TempDir(),
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return 0, errors.New("probe unavailable")
		},
	})
	defer browser.Close()
	if _, known, err := browser.reserveArchiveBrowseStorage(1024); err != nil || known {
		t.Fatalf("best-effort reservation = known %v, err %v", known, err)
	}
}

func TestArchiveBrowseLowSpacePauseRechecksOnResume(t *testing.T) {
	var available atomic.Int64
	available.Store(13)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     t.TempDir(),
		archiveBrowseMinimumFreeBytes: 10,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return available.Load(), nil
		},
	})
	defer browser.Close()
	op := newArchiveBrowseIndexOperation("low-space", "nested.zip", browser)
	op.temporaryBytesKnown = false
	ctx, cancel := context.WithCancel(context.Background())
	op.cancelFunc = cancel
	done := make(chan error, 1)
	go func() {
		var destination bytes.Buffer
		_, err := browser.copyArchiveBrowseStage(ctx, &destination, bytes.NewReader([]byte("data")), "nested.zip", -1, op)
		done <- err
	}()

	deadline := time.Now().Add(2 * time.Second)
	for op.snapshot().Status != FileOperationStatusPaused && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	paused := op.snapshot()
	if paused.Status != FileOperationStatusPaused || paused.PauseReason != ArchiveBrowsePauseLowSpace {
		t.Fatalf("low-space snapshot = %#v", paused)
	}

	op.resume()
	deadline = time.Now().Add(2 * time.Second)
	for op.snapshot().Status != FileOperationStatusPaused && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if op.snapshot().PauseReason != ArchiveBrowsePauseLowSpace {
		t.Fatalf("resume did not immediately re-pause: %#v", op.snapshot())
	}

	available.Store(15)
	op.resume()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("copy after space recovery: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("copy did not resume")
	}
}

func TestArchiveBrowseDiskIndexWaitsForHeadroomAndDrainsReservation(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "index.tar")
	createTar(t, archivePath, []tarEntry{{name: "inside.txt", contents: "inside"}})
	var available atomic.Int64
	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: root,
		archiveBrowseMemory:       newAdaptiveResultMemoryCoordinatorWithLimits(1, 1),
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return available.Load(), nil
		},
	})
	defer browser.Close()

	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
	paused := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusPaused)
	if paused.PauseReason != ArchiveBrowsePauseLowSpace {
		t.Fatalf("index capacity pause = %#v", paused)
	}
	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation + 1)
	browser.ResumeArchiveBrowseIndexOperation(start.OperationID)
	completed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.SessionID == "" {
		t.Fatalf("disk-backed index did not publish: %#v", completed)
	}
	browser.archiveBrowseIndexWG.Wait()
	browser.archiveBrowseStorageMutex.Lock()
	reserved := browser.archiveBrowseStorageReserved
	browser.archiveBrowseStorageMutex.Unlock()
	if reserved != 0 {
		t.Fatalf("completed disk index retained storage reservation: %d", reserved)
	}
}

func TestArchiveBrowseWarningDoesNotCapCompletedNestedOpen(t *testing.T) {
	root := t.TempDir()
	inner := filepath.Join(root, "inner.zip")
	createZip(t, inner, map[string]string{"inside.txt": "inside"})
	innerBytes, err := os.ReadFile(inner)
	if err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outer, map[string][]byte{"nested.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     root,
		archiveBrowseWarningThreshold: 1,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return 20 * 1024 * 1024 * 1024, nil
		},
	})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(outer)
	entry := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested.zip")
	preflight := browser.CheckArchiveBrowseIndexPreflight(ArchiveBrowseIndexRequest{SourcePath: entry.Path})
	if !preflight.LargePayloadWarning || preflight.Error != "" {
		t.Fatalf("large preflight = %#v", preflight)
	}
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: entry.Path})
	completed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.SessionID == "" {
		t.Fatalf("warning-sized nested archive did not open: %#v", completed)
	}
	browser.archiveBrowseIndexWG.Wait()
	browser.archiveBrowseStorageMutex.Lock()
	reserved := browser.archiveBrowseStorageReserved
	browser.archiveBrowseStorageMutex.Unlock()
	if reserved != 0 {
		t.Fatalf("completed nested open retained storage reservation: %d", reserved)
	}
}
