package fsbrowser

import (
	"archive/tar"
	"context"
	"fmt"
	"os"
	"testing"
)

// A real 10,000-entry TAR builds a retained memory prefix, spills to disk at
// the store threshold and must then hold no shared-memory reservation.
func TestArchiveBrowsePromotedIndexReleasesMemoryPrefix(t *testing.T) {
	archivePath := t.TempDir() + "/flat.tar"
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	for index := 0; index < 10_000; index++ {
		name := fmt.Sprintf("item-%06d.txt", index)
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: 0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(256*1024, 1<<30)
	promotionImports := 0
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseMemory: coordinator,
		archiveBrowseAdaptiveHooks: archiveBrowseIndexHooks{beforePromotion: func(stage virtualResultPromotionStage) error {
			if stage == virtualResultPromotionImport {
				promotionImports++
			}
			return nil
		}},
	})
	defer browser.Close()
	source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
	if err != nil {
		t.Fatal(err)
	}
	if kind := session.Index.backingKind(); kind != virtualResultBackingDisk {
		t.Fatalf("backing = %v, want disk", kind)
	}
	if promotionImports == 0 {
		t.Fatal("promotion did not import a retained memory prefix")
	}
	if stats := coordinator.Stats(); stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		t.Fatalf("promoted index retained shared memory: %+v", stats)
	}
}
