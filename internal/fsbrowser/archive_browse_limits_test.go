package fsbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestArchiveIndexAsksOnceAtTheEntryThreshold(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "many.zip")
	createZip(t, zipPath, map[string]string{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"})
	tarPath := filepath.Join(root, "many.tar")
	createTar(t, tarPath, []tarEntry{{name: "a", contents: "1"}, {name: "b", contents: "2"}, {name: "c", contents: "3"}, {name: "d", contents: "4"}})
	for _, archivePath := range []string{zipPath, tarPath} {
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: t.TempDir(), archiveEntryPromptThreshold: 2,
		})

		// Continue: asked once, the whole archive is listed.
		start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
		paused := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusPaused)
		if paused.PauseReason != ArchiveBrowsePauseEntryThreshold || !strings.Contains(paused.Message, "more than 2 entries") {
			t.Fatalf("%s: pause = %#v", archivePath, paused)
		}
		browser.ResumeArchiveBrowseIndexOperation(start.OperationID)
		completed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
		if completed.ProcessedEntries < 4 || completed.PauseReason != "" {
			t.Fatalf("%s: completed = %#v", archivePath, completed)
		}

		// Cancel: the archive is not opened.
		start = browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
		waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusPaused)
		browser.CancelArchiveBrowseIndexOperation(start.OperationID)
		if canceled := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCanceled); canceled.SessionID != "" {
			t.Fatalf("%s: canceled = %#v", archivePath, canceled)
		}

		// Without a window nobody can be asked: reading goes on.
		source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		if session, err := browser.createArchiveBrowseSession(context.Background(), source, nil); err != nil || session == nil {
			t.Fatalf("%s: windowless index = %v", archivePath, err)
		}
		_ = browser.Close()
	}
}

func TestArchiveIndexAsksOnceAtTheExpansionLimit(t *testing.T) {
	root := t.TempDir()
	tarPath := filepath.Join(root, "big.tar.gz")
	createTarGzip(t, tarPath, []tarEntry{{name: "payload.bin", contents: strings.Repeat("x", 8192)}})
	streamPath := filepath.Join(root, "big.txt.gz")
	createGzipStream(t, streamPath, "big.txt", strings.Repeat("y", 8192))
	for _, archivePath := range []string{tarPath, streamPath} {
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: t.TempDir(), archiveTarWorkLimit: 512,
		})

		// Without a window the limit fails and says how to get asked.
		source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		hint := "extract from inside it"
		if archivePath == streamPath {
			hint = "in Options"
		}
		if _, err := browser.createArchiveBrowseSession(context.Background(), source, nil); !errors.Is(err, errArchiveBrowseDecompressionWorkLimit) ||
			!strings.Contains(err.Error(), hint) {
			t.Fatalf("%s: windowless index = %v", archivePath, err)
		}
		if archivePath == streamPath {
			// A single compressed file is never opened in a window.
			_ = browser.Close()
			continue
		}

		start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
		paused := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusPaused)
		if paused.PauseReason != ArchiveBrowsePauseWorkLimit {
			t.Fatalf("%s: pause = %#v", archivePath, paused)
		}
		browser.ResumeArchiveBrowseIndexOperation(start.OperationID)
		completed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)

		// The answer holds for later reads of the opened archive.
		target := filepath.Join(root, "out-"+filepath.Base(archivePath))
		mustMkdir(t, target)
		result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
			ArchivePath: archiveVirtualPath(completed.SessionID, ""), Scope: archiveExtractionAll,
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if result.Status != FileOperationStatusCompleted || result.Progress.CompletedFiles != 1 {
			t.Fatalf("%s: extraction after continuing = %#v", archivePath, result)
		}
		_ = browser.Close()
	}
}

func TestArchiveLimitPreferencesDefaultWhenAbsentAndKeepZero(t *testing.T) {
	var absent, zero ArchiveTemporaryStoragePreferences
	if err := json.Unmarshal([]byte(`{"viewerMaxEntryBytes":1048576}`), &absent); err != nil {
		t.Fatal(err)
	}
	if absent.IndexEntryPromptThreshold != 1_000_000 || absent.CompressedWorkRatio != 200 {
		t.Fatalf("absent = %#v", absent)
	}
	if err := json.Unmarshal([]byte(`{"indexEntryPromptThreshold":0,"compressedWorkRatio":0}`), &zero); err != nil {
		t.Fatal(err)
	}
	if zero.IndexEntryPromptThreshold != 0 || zero.CompressedWorkRatio != 0 {
		t.Fatalf("zero = %#v", zero)
	}
	valid := DefaultArchiveTemporaryStoragePreferences()
	valid.IndexEntryPromptThreshold, valid.CompressedWorkRatio = 0, 0
	if err := ValidateArchiveTemporaryStoragePreferences(valid); err != nil {
		t.Fatal(err)
	}
	valid.CompressedWorkRatio = -1
	if ValidateArchiveTemporaryStoragePreferences(valid) == nil {
		t.Fatal("negative ratio accepted")
	}
	// Ratio 0: no limit at all.
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	if browser.archiveWorkLimitBytes(archiveBrowseSource{Size: 10}) != archiveBrowseCompressedTarWorkFloor {
		t.Fatal("default limit is not the floor for a small archive")
	}
	// Saved settings reach the running app.
	live := DefaultArchiveTemporaryStoragePreferences()
	live.IndexEntryPromptThreshold, live.CompressedWorkRatio = 7, 0
	if err := browser.UpdateNewSessionResourceLimits(DefaultResourceLimitPreferences(), live); err != nil {
		t.Fatal(err)
	}
	if current := browser.currentArchiveTemporaryPreferences(); current.IndexEntryPromptThreshold != 7 || current.CompressedWorkRatio != 0 {
		t.Fatalf("live preferences = %#v", current)
	}
	if browser.archiveWorkLimitBytes(archiveBrowseSource{Size: 10}) != 0 {
		t.Fatal("ratio 0 still limits")
	}
	// An archive that is already open is not limited again when the
	// setting changes.
	if err := browser.UpdateNewSessionResourceLimits(DefaultResourceLimitPreferences(), DefaultArchiveTemporaryStoragePreferences()); err != nil {
		t.Fatal(err)
	}
	if browser.archiveWorkLimitBytes(archiveBrowseSource{Size: 10, fromSession: true}) != 0 || browser.archiveWorkLimitBytes(archiveBrowseSource{Size: 10}) == 0 {
		t.Fatal("open archives are limited again, or new ones are not limited")
	}
	if browser.archiveWorkLimitBytes(archiveBrowseSource{Size: 10, workLimitWaived: true}) != 0 {
		t.Fatal("a waived archive is still limited")
	}
}

func TestArchiveIndexDiskReservationIsNotTheWholeQuota(t *testing.T) {
	// The default quota is 2 GiB; opening an archive must not need that much
	// free space before a single byte of its file list is written.
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	if browser.archiveIndexQuota() != 2*GiB || browser.archiveIndexDiskReservation() != 512*MiB {
		t.Fatalf("quota = %d, reservation = %d", browser.archiveIndexQuota(), browser.archiveIndexDiskReservation())
	}
	// A quota below the estimate bounds the reservation.
	browser.archiveBrowseIndexQuota = 64 * MiB
	if browser.archiveIndexDiskReservation() != 64*MiB {
		t.Fatalf("small quota reservation = %d", browser.archiveIndexDiskReservation())
	}
}

func TestArchiveIndexOnDiskStopsAtTheFreeSpaceFloor(t *testing.T) {
	// Without a window nothing can pause: an index written to disk stops
	// with a clear error once the volume is down to the reserve, instead of
	// filling it.
	root := t.TempDir()
	archivePath := filepath.Join(root, "index.tar")
	entries := make([]tarEntry, 0, 600)
	for index := 0; index < 600; index++ {
		entries = append(entries, tarEntry{name: fmt.Sprintf("dir/file-%04d.txt", index), contents: "x"})
	}
	createTar(t, archivePath, entries)
	var available atomic.Int64
	available.Store(archiveBrowseDefaultMinimumFreeBytes + archiveBrowseIndexDiskReservation + 1)
	var probes atomic.Int64
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: root,
		archiveBrowseMemory:       newAdaptiveResultMemoryCoordinatorWithLimits(1, 1),
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			// Admission passes; afterwards the volume is at the floor.
			if probes.Add(1) > 1 {
				return archiveBrowseDefaultMinimumFreeBytes, nil
			}
			return available.Load(), nil
		},
	})
	defer browser.Close()
	source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
	var insufficient *archiveBrowseInsufficientSpaceError
	if session != nil || !errors.As(err, &insufficient) {
		t.Fatalf("index at the floor = %v, %v", session, err)
	}
	browser.archiveBrowseStorageMutex.Lock()
	reserved := browser.archiveBrowseStorageReserved
	browser.archiveBrowseStorageMutex.Unlock()
	if reserved != 0 || browser.archiveBrowseIndexBytes != 0 {
		t.Fatalf("left behind: disk reservation %d, pool charge %d", reserved, browser.archiveBrowseIndexBytes)
	}
}
