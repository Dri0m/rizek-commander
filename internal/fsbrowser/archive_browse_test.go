package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type archiveBrowseReaderFunc func([]byte) (int, error)

func (f archiveBrowseReaderFunc) Read(p []byte) (int, error) {
	return f(p)
}

func TestCompressedTarWorkLimitReader(t *testing.T) {
	t.Run("zero length does not probe", func(t *testing.T) {
		readCalls := 0
		reader := newArchiveBrowseExpandedByteReader(archiveBrowseReaderFunc(func([]byte) (int, error) {
			readCalls++
			return 0, errors.New("unexpected read")
		}), 0)
		if n, err := reader.Read(nil); n != 0 || err != nil || readCalls != 0 {
			t.Fatalf("zero-length read = %d, %v; calls=%d", n, err, readCalls)
		}
	})

	t.Run("exact limit reaches clean EOF", func(t *testing.T) {
		reader := newArchiveBrowseExpandedByteReader(strings.NewReader("abc"), 3)
		got, err := io.ReadAll(reader)
		if err != nil || string(got) != "abc" {
			t.Fatalf("exact-limit read = %q, %v", got, err)
		}
	})

	t.Run("one byte over returns sentinel", func(t *testing.T) {
		reader := newArchiveBrowseExpandedByteReader(strings.NewReader("abcd"), 3)
		got, err := io.ReadAll(reader)
		if string(got) != "abc" || !errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
			t.Fatalf("over-limit read = %q, %v", got, err)
		}
	})

	t.Run("probe byte with EOF returns sentinel", func(t *testing.T) {
		reader := newArchiveBrowseExpandedByteReader(archiveBrowseReaderFunc(func(p []byte) (int, error) {
			p[0] = 'x'
			return 1, io.EOF
		}), 0)
		if n, err := reader.Read(make([]byte, 1)); n != 0 || !errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
			t.Fatalf("EOF probe = %d, %v", n, err)
		}
	})

	t.Run("underlying error before limit is preserved", func(t *testing.T) {
		injected := errors.New("injected read failure")
		reader := newArchiveBrowseExpandedByteReader(archiveBrowseReaderFunc(func([]byte) (int, error) {
			return 0, injected
		}), 10)
		if n, err := reader.Read(make([]byte, 1)); n != 0 || !errors.Is(err, injected) {
			t.Fatalf("underlying error = %d, %v", n, err)
		}
	})
}

func TestCompressedTarWorkBudget(t *testing.T) {
	transition := archiveBrowseCompressedTarWorkFloor/archiveBrowseCompressedTarWorkRatio + 1
	for _, tc := range []struct {
		name       string
		sourceSize int64
		want       int64
	}{
		{name: "unknown", sourceSize: -1, want: archiveBrowseCompressedTarWorkFloor},
		{name: "zero", want: archiveBrowseCompressedTarWorkFloor},
		{name: "tiny", sourceSize: 1, want: archiveBrowseCompressedTarWorkFloor},
		{name: "below floor transition", sourceSize: transition - 1, want: archiveBrowseCompressedTarWorkFloor},
		{name: "above floor transition", sourceSize: transition, want: transition * archiveBrowseCompressedTarWorkRatio},
		{name: "cap", sourceSize: archiveBrowseCompressedTarWorkCap/archiveBrowseCompressedTarWorkRatio + 1, want: archiveBrowseCompressedTarWorkCap},
		{name: "multiplication saturates", sourceSize: math.MaxInt64, want: archiveBrowseCompressedTarWorkCap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := archiveBrowseCompressedTarWorkBudget(tc.sourceSize, archiveBrowseCompressedTarWorkRatio); got != tc.want {
				t.Fatalf("budget(%d) = %d; want %d", tc.sourceSize, got, tc.want)
			}
		})
	}
}

func TestArchiveBrowseCompressedTarIndexWorkLimit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suffix string
		create func(*testing.T, string, []tarEntry)
	}{
		{name: "gzip", suffix: ".tar.gz", create: createTarGzip},
		{name: "zstd", suffix: ".tar.zst", create: createTarZstd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "limited"+tc.suffix)
			tc.create(t, archivePath, []tarEntry{{name: "payload.bin", contents: strings.Repeat("x", 2048)}})
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:             NewNormalFilesystemPolicy(),
				archiveBrowseTempBaseRoot: t.TempDir(),
				archiveTarWorkLimit:       512,
				archiveBrowseIndexFactory: newArchiveBrowseIndex,
			})
			defer browser.Close()
			source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
			if session != nil || !errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
				t.Fatalf("over-limit index = %#v, %v", session, err)
			}
			if len(browser.archiveBrowseSessions) != 0 {
				t.Fatalf("over-limit index published sessions: %#v", browser.archiveBrowseSessions)
			}
			entries, readErr := os.ReadDir(browser.archiveBrowseTempStore.root)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Fatalf("over-limit index retained candidates: %#v", entries)
			}
		})
	}
}

func TestArchiveBrowseCompressedTarErrorsBeforeLimitKeepPrecedence(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "source.tar.gz")
	createTarGzip(t, archivePath, []tarEntry{{name: "payload.txt", contents: "payload"}})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:       NewNormalFilesystemPolicy(),
		archiveTarWorkLimit: 1,
	})
	defer browser.Close()

	changed, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archivePath, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := browser.tarReaderForArchiveBrowseSource(context.Background(), changed, nil); !errors.Is(err, errArchiveBrowseSourceChanged) ||
		errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
		t.Fatalf("source-change precedence = %v", err)
	}

	canceledPath := filepath.Join(t.TempDir(), "canceled.tar.gz")
	createTarGzip(t, canceledPath, []tarEntry{{name: "payload.txt", contents: "payload"}})
	canceled, err := browser.archiveBrowseSourceForPath(context.Background(), canceledPath, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	progress := newArchiveBrowseIndexOperation("test-canceled-index", canceledPath, browser)
	if _, err := browser.indexTarArchiveBrowseSource(ctx, &canceled, progress); !errors.Is(err, context.Canceled) ||
		errors.Is(err, errArchiveBrowseDecompressionWorkLimit) {
		t.Fatalf("cancellation precedence = %v", err)
	}
}

func TestArchiveBrowseCompressedTarBelowLimitAndPlainTarUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suffix string
		limit  int64
		create func(*testing.T, string, []tarEntry)
	}{
		{name: "gzip below limit", suffix: ".tar.gz", limit: 4096, create: createTarGzip},
		{name: "zstd below limit", suffix: ".tar.zst", limit: 4096, create: createTarZstd},
		{name: "plain tar bypasses compressed limit", suffix: ".tar", limit: 1, create: createTar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "normal"+tc.suffix)
			tc.create(t, archivePath, []tarEntry{{name: "payload.txt", contents: "normal payload"}})
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:       NewNormalFilesystemPolicy(),
				archiveTarWorkLimit: tc.limit,
			})
			defer browser.Close()
			source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
			if err != nil {
				t.Fatalf("index normal TAR: %v", err)
			}
			node, found, err := session.Index.lookup("payload.txt")
			if err != nil || !found {
				t.Fatalf("lookup normal entry: found=%v err=%v", found, err)
			}
			reader, err := browser.openArchiveEntryReaderForNode(session, node)
			if err != nil {
				t.Fatal(err)
			}
			got, readErr := io.ReadAll(reader)
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || string(got) != "normal payload" {
				t.Fatalf("read normal entry = %q, %v, close=%v", got, readErr, closeErr)
			}
		})
	}
}

func TestArchiveBrowseZipListsParentAndNestedOnDemand(t *testing.T) {
	root := t.TempDir()
	innerZip := filepath.Join(root, "inner.zip")
	createZip(t, innerZip, map[string]string{"inside.txt": "nested"})
	innerBytes, err := os.ReadFile(innerZip)
	if err != nil {
		t.Fatal(err)
	}
	outerZip := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerZip, map[string][]byte{
		"docs/readme.txt":      []byte("hello"),
		"docs/inner.zip":       innerBytes,
		"plain.txt":            []byte("plain"),
		"implied/child.txt":    []byte("child"),
		"duplicate/name-a.txt": []byte("a"),
	})

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	result := browser.OpenArchiveBrowseSession(outerZip)
	if result.Error != "" {
		t.Fatalf("open archive browse: %s", result.Error)
	}
	if result.SessionID == "" || !IsArchivePath(result.Path) {
		t.Fatalf("expected archive path/session, got %#v", result)
	}

	listing := archiveDirectoryListingForTest(t, browser, result.Path, VirtualResultSort{Column: "name", Direction: "asc"})
	if listing.LocationKind != string(LocationKindArchive) || listing.Persistable {
		t.Fatalf("expected archive nonpersistable listing, got %#v", listing)
	}
	if listing.ParentPath != root || listing.ParentFocusPath != outerZip {
		t.Fatalf("unexpected root parent/focus: %#v", listing)
	}
	if got := nonParentNames(listing.Entries); !slices.Equal(got, []string{"docs", "duplicate", "implied", "plain.txt"}) {
		t.Fatalf("unexpected root entries: %#v", got)
	}
	plain := entryByName(t, listing, "plain.txt")
	if plain.Metadata.Available&FileEntryMetadataCompressedSize == 0 || plain.Metadata.CompressedSizeBytes <= 0 {
		t.Fatalf("ZIP compressed size missing: %#v", plain.Metadata)
	}
	if plain.Metadata.Available&FileEntryMetadataCompressionRatio == 0 {
		t.Fatalf("ZIP compression ratio missing: %#v", plain.Metadata)
	}
	if implied := entryByName(t, listing, "implied"); implied.Metadata.Supported != 0 {
		t.Fatalf("implied archive directory leaked synthetic metadata: %#v", implied.Metadata)
	}

	docs := entryByName(t, listing, "docs")
	docsListing := archiveDirectoryListingForTest(t, browser, docs.Path, VirtualResultSort{Column: "name", Direction: "asc"})
	if got := nonParentNames(docsListing.Entries); !slices.Equal(got, []string{"inner.zip", "readme.txt"}) {
		t.Fatalf("unexpected docs entries: %#v", got)
	}
	nested := entryByName(t, docsListing, "inner.zip")
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: nested.Path})
	snapshot := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if snapshot.SessionID == result.SessionID {
		t.Fatalf("nested archive should use a new session")
	}
	nestedListing := archiveDirectoryListingForTest(t, browser, snapshot.Path, VirtualResultSort{Column: "name", Direction: "asc"})
	if nestedListing.ParentPath != docs.Path || nestedListing.ParentFocusPath != nested.Path {
		t.Fatalf("unexpected nested parent/focus: %#v", nestedListing)
	}
	if got := nonParentNames(nestedListing.Entries); !slices.Equal(got, []string{"inside.txt"}) {
		t.Fatalf("unexpected nested entries: %#v", got)
	}
	nestedSession := browser.archiveBrowseSessions[snapshot.SessionID]
	if nestedSession == nil || nestedSession.Staged == nil {
		t.Fatalf("nested session did not retain a staged file handle: %#v", nestedSession)
	}
	stagedPath := nestedSession.Staged.path
	if got, err := os.ReadFile(stagedPath); err != nil || !slices.Equal(got, innerBytes) {
		t.Fatalf("staged nested archive mismatch: bytes=%d err=%v", len(got), err)
	}
	rootInfo, err := os.Stat(browser.archiveBrowseTempStore.root)
	if err != nil || rootInfo.Mode().Perm() != 0o700 {
		t.Fatalf("nested archive root mode = %v, err=%v", rootInfo, err)
	}
	fileInfo, err := os.Stat(stagedPath)
	if err != nil || fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("nested archive file mode = %v, err=%v", fileInfo, err)
	}
}

func TestArchiveBrowseLargePayloadThresholdIsWarningNotStageLimit(t *testing.T) {
	if archiveBrowseLargePayloadWarningBytes != 10*1024*1024*1024 {
		t.Fatalf("default nested archive warning = %d", archiveBrowseLargePayloadWarningBytes)
	}
	for _, tc := range []struct {
		name         string
		size         int
		reportedSize int64
		wantErr      bool
	}{
		{name: "below", size: 7},
		{name: "exact", size: 8},
		{name: "declared above", size: 9},
		{name: "actual above", size: 9, reportedSize: 8, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			outer := filepath.Join(root, "outer.zip")
			createZipWithBytes(t, outer, map[string][]byte{"nested.zip": bytes.Repeat([]byte{'x'}, tc.size)})
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:                 NewNormalFilesystemPolicy(),
				archiveBrowseWarningThreshold: 8,
				archiveBrowseTempBaseRoot:     root,
			})
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(outer)
			entry := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested.zip")
			session, node, release, found := browser.leaseArchiveBrowseEntry(entry.Path)
			if !found {
				t.Fatal("nested entry was not leasable")
			}
			defer release()
			if tc.reportedSize > 0 {
				node.Size = tc.reportedSize
			}
			staged, err := browser.stageArchiveEntry(context.Background(), session, node, nil)
			if tc.wantErr {
				if err == nil || staged != nil {
					t.Fatalf("stage result = %#v, %v", staged, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("stage nested archive: %v", err)
			}
			if staged.size != int64(tc.size) {
				t.Fatalf("staged size = %d", staged.size)
			}
			if err := staged.release(); err != nil {
				t.Fatalf("release staged archive: %v", err)
			}
		})
	}
}

func TestArchiveBrowseRejectsZipSizeAboveInt64(t *testing.T) {
	file := &zip.File{FileHeader: zip.FileHeader{Name: "huge.bin", UncompressedSize64: uint64(^uint64(0)>>1) + 1}}
	if _, err := archiveBrowseZipEntrySize(file); err == nil || !strings.Contains(err.Error(), "size is too large") {
		t.Fatalf("oversized ZIP64 entry was not rejected: %v", err)
	}
}

func TestArchiveBrowseViewerLeaseKeepsStagedChildUntilViewerCloses(t *testing.T) {
	root := t.TempDir()
	innerZip := filepath.Join(root, "inner.zip")
	createZip(t, innerZip, map[string]string{"inside.txt": "viewer keeps nested archive alive"})
	innerBytes, err := os.ReadFile(innerZip)
	if err != nil {
		t.Fatal(err)
	}
	outerZip := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerZip, map[string][]byte{"inner.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerZip)
	innerEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inner.zip")
	index := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: innerEntry.Path})
	inner := waitForArchiveBrowseIndexStatus(t, browser, index.OperationID, FileOperationStatusCompleted)
	inside := entryByName(t, archiveDirectoryListingForTest(t, browser, inner.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inside.txt")
	stagedPath := browser.archiveBrowseSessions[inner.SessionID].Staged.path

	viewer := browser.OpenViewer(inside.Path)
	if viewer.Error != "" {
		t.Fatalf("open nested viewer: %s", viewer.Error)
	}
	browser.CloseArchiveBrowseSession(outer.SessionID)
	if _, err := os.Stat(stagedPath); err != nil {
		t.Fatalf("viewer lease did not retain staged archive: %v", err)
	}
	window := browser.ReadViewerTextWindow(viewer.SessionID, 0, 0, 8, 1024)
	if window.Error != "" || !rowsContainText(window.Rows, "viewer keeps nested archive alive") {
		t.Fatalf("viewer refresh after browse close = %#v", window)
	}
	browser.CloseViewer(viewer.SessionID)
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged archive remained after viewer release: %v", err)
	}
}

func TestArchiveBrowseMalformedNestedIndexRemovesStagedFile(t *testing.T) {
	root := t.TempDir()
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"broken.zip": []byte("not a zip archive")})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: root})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	broken := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "broken.zip")
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: broken.Path})
	failed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "not a valid zip file") {
		t.Fatalf("malformed nested archive failure lost its cause: %#v", failed)
	}
	if strings.Contains(failed.Error, browser.archiveBrowseTempStore.root) {
		t.Fatalf("staged path leaked in index error: %s", failed.Error)
	}
	entries, err := os.ReadDir(browser.archiveBrowseTempStore.root)
	if err != nil {
		t.Fatal(err)
	}
	entries = archiveBrowseStagedEntries(entries)
	if len(entries) != 0 {
		t.Fatalf("malformed nested index leaked staged file: %#v", entries)
	}
}

func TestArchiveBrowseDescendantsOwnIndependentStagedFiles(t *testing.T) {
	root := t.TempDir()
	leafPath := filepath.Join(root, "leaf.zip")
	createZip(t, leafPath, map[string]string{"leaf.txt": "third level"})
	leafBytes, err := os.ReadFile(leafPath)
	if err != nil {
		t.Fatal(err)
	}
	middlePath := filepath.Join(root, "middle.zip")
	createZipWithBytes(t, middlePath, map[string][]byte{"leaf.zip": leafBytes})
	middleBytes, err := os.ReadFile(middlePath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"middle.zip": middleBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	middleEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "middle.zip")
	middleStart := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: middleEntry.Path})
	middle := waitForArchiveBrowseIndexStatus(t, browser, middleStart.OperationID, FileOperationStatusCompleted)
	leafEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, middle.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "leaf.zip")
	leafStart := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: leafEntry.Path})
	leaf := waitForArchiveBrowseIndexStatus(t, browser, leafStart.OperationID, FileOperationStatusCompleted)
	middleStage := browser.archiveBrowseSessions[middle.SessionID].Staged
	leafStage := browser.archiveBrowseSessions[leaf.SessionID].Staged
	if middleStage == nil || leafStage == nil || middleStage.path == leafStage.path {
		t.Fatalf("descendant stages were not independent: middle=%#v leaf=%#v", middleStage, leafStage)
	}
	leafFile := entryByName(t, archiveDirectoryListingForTest(t, browser, leaf.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "leaf.txt")
	viewer := browser.OpenViewer(leafFile.Path)
	if viewer.Error != "" {
		t.Fatalf("open descendant viewer: %s", viewer.Error)
	}
	browser.CloseViewer(viewer.SessionID)
	browser.CloseArchiveBrowseSession(outer.SessionID)
	for _, stagedPath := range []string{middleStage.path, leafStage.path} {
		if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("descendant stage remained after ancestor close: %s: %v", stagedPath, err)
		}
	}
}

func TestArchiveBrowseTarFamiliesIndexWithOperation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func(*testing.T, string)
	}{
		{name: "tar", create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "alpha.txt", contents: "alpha"}, {name: "docs/beta.txt", contents: "beta"}})
		}},
		{name: "tar.gz", create: func(t *testing.T, target string) {
			createTarGzip(t, target, []tarEntry{{name: "alpha.txt", contents: "alpha"}, {name: "docs/beta.txt", contents: "beta"}})
		}},
		{name: "tar.zst", create: func(t *testing.T, target string) {
			createTarZstd(t, target, []tarEntry{{name: "alpha.txt", contents: "alpha"}, {name: "docs/beta.txt", contents: "beta"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archivePath := filepath.Join(root, "bundle."+tc.name)
			tc.create(t, archivePath)
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: archivePath})
			snapshot := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
			listing := archiveDirectoryListingForTest(t, browser, snapshot.Path, VirtualResultSort{Column: "name", Direction: "asc"})
			if got := nonParentNames(listing.Entries); !slices.Equal(got, []string{"docs", "alpha.txt"}) {
				t.Fatalf("unexpected %s entries: %#v", tc.name, got)
			}
			alpha := entryByName(t, listing, "alpha.txt")
			want := FileEntryMetadataMode | FileEntryMetadataUID | FileEntryMetadataGID
			if alpha.Metadata.Available&want != want || alpha.Metadata.POSIXMode != 0o644 {
				t.Fatalf("unexpected %s TAR metadata: %#v", tc.name, alpha.Metadata)
			}
			if alpha.Metadata.Supported&(FileEntryMetadataCompressedSize|FileEntryMetadataCompressionRatio) != 0 {
				t.Fatalf("%s must not claim per-entry compression metadata: %#v", tc.name, alpha.Metadata)
			}
		})
	}
}

func TestArchiveBrowseStagesNestedContainerFormats(t *testing.T) {
	for _, tc := range []struct {
		name   string
		suffix string
		create func(*testing.T, string)
	}{
		{name: "zip", suffix: ".zip", create: func(t *testing.T, target string) {
			createZip(t, target, map[string]string{"inside.txt": "zip child"})
		}},
		{name: "tar", suffix: ".tar", create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "inside.txt", contents: "tar child"}})
		}},
		{name: "tar.gz", suffix: ".tar.gz", create: func(t *testing.T, target string) {
			createTarGzip(t, target, []tarEntry{{name: "inside.txt", contents: "gzip child"}})
		}},
		{name: "tar.zst", suffix: ".tar.zst", create: func(t *testing.T, target string) {
			createTarZstd(t, target, []tarEntry{{name: "inside.txt", contents: "zstd child"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			childPath := filepath.Join(root, "child"+tc.suffix)
			tc.create(t, childPath)
			childBytes, err := os.ReadFile(childPath)
			if err != nil {
				t.Fatal(err)
			}
			outerPath := filepath.Join(root, "outer.zip")
			createZipWithBytes(t, outerPath, map[string][]byte{filepath.Base(childPath): childBytes})
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			outer := browser.OpenArchiveBrowseSession(outerPath)
			child := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), filepath.Base(childPath))
			start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: child.Path})
			indexed := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
			if got := nonParentNames(archiveDirectoryListingForTest(t, browser, indexed.Path, VirtualResultSort{Column: "name", Direction: "asc"}).Entries); !slices.Equal(got, []string{"inside.txt"}) {
				t.Fatalf("nested %s listing = %#v", tc.name, got)
			}
			session := browser.archiveBrowseSessions[indexed.SessionID]
			if session == nil || session.Staged == nil || session.Staged.size != int64(len(childBytes)) {
				t.Fatalf("nested %s was not staged: %#v", tc.name, session)
			}
		})
	}
}

func TestArchiveBrowseStagesFromTarFamilyParents(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func(*testing.T, string, []tarEntry)
	}{
		{name: "tar", create: createTar},
		{name: "tar.gz", create: createTarGzip},
		{name: "tar.zst", create: createTarZstd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			childPath := filepath.Join(root, "child.zip")
			createZip(t, childPath, map[string]string{"inside.txt": "inside tar parent"})
			childBytes, err := os.ReadFile(childPath)
			if err != nil {
				t.Fatal(err)
			}
			parentPath := filepath.Join(root, "parent."+tc.name)
			tc.create(t, parentPath, []tarEntry{{name: "child.zip", contents: string(childBytes)}})
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			parentStart := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: parentPath})
			parent := waitForArchiveBrowseIndexStatus(t, browser, parentStart.OperationID, FileOperationStatusCompleted)
			childEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, parent.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "child.zip")
			childStart := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: childEntry.Path})
			child := waitForArchiveBrowseIndexStatus(t, browser, childStart.OperationID, FileOperationStatusCompleted)
			if got := nonParentNames(archiveDirectoryListingForTest(t, browser, child.Path, VirtualResultSort{Column: "name", Direction: "asc"}).Entries); !slices.Equal(got, []string{"inside.txt"}) {
				t.Fatalf("nested child from %s parent = %#v", tc.name, got)
			}
		})
	}
}

func TestArchiveBrowseViewerReadsEntry(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{
		"docs/readme.txt": []byte("hello from archive"),
	})

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	open := browser.OpenArchiveBrowseSession(archivePath)
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, open.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "docs")
	readme := entryByName(t, archiveDirectoryListingForTest(t, browser, docs.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "readme.txt")

	viewer := browser.OpenViewer(readme.Path)
	if viewer.Error != "" {
		t.Fatalf("open viewer: %s", viewer.Error)
	}
	view := browser.ReadViewerTextWindow(viewer.SessionID, 0, 0, 4, 1024)
	if view.Error != "" || !rowsContainText(view.Rows, "hello from archive") {
		t.Fatalf("viewer did not read archive entry: %#v", view)
	}
}

func TestArchiveBrowseRejectsUnsafeNamesAndCleanup(t *testing.T) {
	root := t.TempDir()
	unsafeZip := filepath.Join(root, "unsafe.zip")
	createZip(t, unsafeZip, map[string]string{"../escape.txt": "bad", "kept.txt": "kept"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	result := browser.OpenArchiveBrowseSession(unsafeZip)
	if result.Error != "" {
		t.Fatalf("archive with one unsafe name did not open: %s", result.Error)
	}
	// The entry is left out and counted; it is not mapped to another path.
	unsafeIndex := browser.archiveBrowseSessions[result.SessionID].Index
	if unsafeIndex.rejected.Total != 1 || !strings.Contains(unsafeIndex.rejected.summary(), "../escape.txt") {
		t.Fatalf("rejected = %#v", unsafeIndex.rejected)
	}
	if _, found, err := unsafeIndex.lookup("escape.txt"); err != nil || found {
		t.Fatalf("unsafe entry was indexed: %v, %v", found, err)
	}
	if _, found, err := unsafeIndex.lookup("kept.txt"); err != nil || !found {
		t.Fatalf("safe entry is missing: %v, %v", found, err)
	}

	safeZip := filepath.Join(root, "safe.zip")
	createZip(t, safeZip, map[string]string{"alpha.txt": "alpha"})
	open := browser.OpenArchiveBrowseSession(safeZip)
	if open.Error != "" {
		t.Fatalf("open safe archive: %s", open.Error)
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
	listing := archiveDirectoryListingForTest(t, browser, open.Path, VirtualResultSort{Column: "name", Direction: "asc"})
	if listing.Error == "" {
		t.Fatal("expected closed archive session listing error")
	}
}

func TestArchiveBrowseRejectsDuplicateAndNonDirectoryPrefixes(t *testing.T) {
	root := t.TempDir()

	duplicateZip := filepath.Join(root, "duplicate.zip")
	createZipWithByteEntries(t, duplicateZip, []zipByteEntry{
		{name: "same.txt", contents: []byte("first")},
		{name: "same.txt", contents: []byte("second")},
	})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	result := browser.OpenArchiveBrowseSession(duplicateZip)
	if result.Error != "" {
		t.Fatalf("archive with a duplicate did not open: %#v", result)
	}
	// ZIP: the first entry is listed, later ones are counted.
	index := browser.archiveBrowseSessions[result.SessionID].Index
	if node, found, err := index.lookup("same.txt"); err != nil || !found || node.Size != int64(len("first")) ||
		index.rejected.Total != 1 || index.rejected.Sample[0].Reason != "duplicate path" {
		t.Fatalf("duplicate handling: node=%#v found=%v err=%v rejected=%#v", node, found, err, index.rejected)
	}

	filePrefixZip := filepath.Join(root, "file-prefix.zip")
	createZipWithByteEntries(t, filePrefixZip, []zipByteEntry{
		{name: "prefix", contents: []byte("file")},
		{name: "prefix/child.txt", contents: []byte("child")},
	})
	result = browser.OpenArchiveBrowseSession(filePrefixZip)
	if result.Error != "" {
		t.Fatalf("archive with a path through a file did not open: %#v", result)
	}
	index = browser.archiveBrowseSessions[result.SessionID].Index
	if node, found, err := index.lookup("prefix"); err != nil || !found || node.Kind != FileKindRegular || index.rejected.Total != 1 {
		t.Fatalf("file prefix handling: node=%#v found=%v err=%v rejected=%#v", node, found, err, index.rejected)
	}

	symlinkPrefixTar := filepath.Join(root, "symlink-prefix.tar")
	createTar(t, symlinkPrefixTar, []tarEntry{
		{name: "link", typeflag: tar.TypeSymlink, linkname: "target"},
		{name: "link/child.txt", contents: "child"},
	})
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: symlinkPrefixTar})
	done := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	index = browser.archiveBrowseSessions[done.SessionID].Index
	if node, found, err := index.lookup("link"); err != nil || !found || node.Kind != FileKindSymlink || index.rejected.Total != 1 {
		t.Fatalf("symlink prefix handling: node=%#v found=%v err=%v rejected=%#v", node, found, err, index.rejected)
	}
}

func TestArchiveBrowseSessionRejectsNewLeasesAfterCloseStarts(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "closing.zip")
	createZip(t, archivePath, map[string]string{"file.txt": "contents"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()

	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	_, _, release, ok := browser.leaseArchiveBrowseEntry(opened.Path)
	if !ok {
		t.Fatal("initial archive lease was rejected")
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if _, _, secondRelease, secondOK := browser.leaseArchiveBrowseEntry(opened.Path); secondOK {
		secondRelease()
		t.Fatal("close-pending archive session accepted a new lease")
	}
	if browser.ReclaimArchiveBrowseSessionForPath(opened.Path) {
		t.Fatal("close-pending archive session was reclaimed")
	}
	if _, _, searchRelease, err := browser.pinArchiveBrowsePathForSearch(opened.Path); err == nil {
		searchRelease()
		t.Fatal("close-pending archive session accepted a search lease")
	}

	release()
	if browser.archiveBrowseSessions[opened.SessionID] != nil {
		t.Fatal("archive session remained after its final owner released")
	}
}

func TestArchiveBrowseIndexPathUTF8ByteLimit(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "8192 ASCII bytes", path: strings.Repeat("a", archiveBrowseMaxPathBytes)},
		{name: "8193 ASCII bytes", path: strings.Repeat("a", archiveBrowseMaxPathBytes+1), wantErr: true},
		{name: "8192 multibyte bytes", path: strings.Repeat("é", archiveBrowseMaxPathBytes/2)},
		{name: "8193 multibyte bytes", path: strings.Repeat("é", archiveBrowseMaxPathBytes/2) + "a", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "limit.zip")
			createZip(t, archivePath, map[string]string{tc.path: "x", "kept.txt": "kept"})
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatalf("archive did not open: %s", opened.Error)
			}
			// An oversized path costs that entry, not the archive.
			index := browser.archiveBrowseSessions[opened.SessionID].Index
			_, found, err := index.lookup(tc.path)
			if err != nil || found == tc.wantErr || (index.rejected.Total == 1) != tc.wantErr {
				t.Fatalf("found=%v err=%v rejected=%d", found, err, index.rejected.Total)
			}
		})
	}
}

func TestArchiveBrowseIndexRejectsNULAndOversizedNormalizedSymlinkTarget(t *testing.T) {
	if err := validateArchiveIndexString("entry path", "bad\x00name", false); err == nil {
		t.Fatal("NUL path was accepted")
	}
	if err := validateArchiveIndexString("symlink target", "bad\x00target", false); err == nil {
		t.Fatal("NUL symlink target was accepted")
	}
}

func createZipWithBytes(t *testing.T, target string, entries map[string][]byte) {
	t.Helper()
	ordered := make([]zipByteEntry, 0, len(entries))
	for name, contents := range entries {
		ordered = append(ordered, zipByteEntry{name: name, contents: contents})
	}
	slices.SortFunc(ordered, func(a, b zipByteEntry) int {
		return strings.Compare(a.name, b.name)
	})
	createZipWithByteEntries(t, target, ordered)
}

type zipByteEntry struct {
	name     string
	contents []byte
}

func createZipWithByteEntries(t *testing.T, target string, entries []zipByteEntry) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for _, source := range entries {
		entry, err := writer.Create(source.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(source.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func gzipBytes(t *testing.T, contents string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write([]byte(contents)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func waitForArchiveBrowseIndexStatus(t *testing.T, browser *Browser, operationID string, status FileOperationStatus) ArchiveBrowseIndexSnapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var snapshot ArchiveBrowseIndexSnapshot
	for time.Now().Before(deadline) {
		snapshot = browser.GetArchiveBrowseIndexSnapshot(operationID)
		if snapshot.Status == status {
			return snapshot
		}
		if snapshot.Status == FileOperationStatusFailed && status != FileOperationStatusFailed {
			t.Fatalf("archive browse indexing failed while waiting for %s: %#v", status, snapshot)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s, last snapshot: %#v", status, snapshot)
	return snapshot
}

func rowsContainText(rows []ViewerRow, needle string) bool {
	for _, row := range rows {
		if strings.Contains(row.Text, needle) {
			return true
		}
	}
	return false
}

// git archive and forge source tarballs start with a pax global header record.
// It must not fail the index, and it must still consume a TAR ordinal so that
// reading and extracting later entries stay aligned.
func TestArchiveBrowseTarSkipsPaxGlobalHeader(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "source.tar")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	if err := writer.WriteHeader(&tar.Header{
		Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header",
		PAXRecords: map[string]string{"comment": "0123456789abcdef0123456789abcdef01234567"},
	}); err != nil {
		t.Fatal(err)
	}
	writeTarEntries(t, writer, []tarEntry{
		{name: "project/", typeflag: tar.TypeDir},
		{name: "project/first.txt", contents: "first"},
		{name: "project/second.txt", contents: "second"},
	})
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	if _, found, err := session.Index.lookup("pax_global_header"); err != nil || found {
		t.Fatalf("pax global header was indexed as an entry: found=%t err=%v", found, err)
	}
	node, found, err := session.Index.lookup("project/second.txt")
	if err != nil || !found {
		t.Fatalf("lookup second entry: found=%t err=%v", found, err)
	}
	reader, err := browser.openArchiveEntryReaderForNode(session, node)
	if err != nil {
		t.Fatal(err)
	}
	contents, readErr := io.ReadAll(reader)
	if closeErr := reader.Close(); readErr != nil || closeErr != nil || string(contents) != "second" {
		t.Fatalf("second entry = %q, read %v, close %v", contents, readErr, closeErr)
	}

	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	terminal := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(target, "project", "first.txt"), "first")
	assertFileContents(t, filepath.Join(target, "project", "second.txt"), "second")
}
