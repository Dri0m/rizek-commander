package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestArchiveBrowseIndexBackendsShareDirectorySizeContract(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			store := newArchiveBrowseTempStore(t.TempDir(), nil)
			builder := factory.new(t, store)
			for _, item := range []struct {
				path string
				kind FileKind
				size int64
			}{
				{path: "empty", kind: FileKindDirectory},
				{path: "docs/readme.txt", kind: FileKindRegular, size: 5},
				{path: "docs/sub/readme.txt", kind: FileKindRegular, size: 7},
				{path: "docs/sub/link", kind: FileKindSymlink, size: math.MaxInt64},
				{path: "docs", kind: FileKindDirectory},
				{path: "synthetic/item.bin", kind: FileKindRegular, size: 11},
				{path: "dir/item.bin", kind: FileKindRegular, size: 13},
				{path: "directory/item.bin", kind: FileKindRegular, size: 17},
				{path: "overflow/a.bin", kind: FileKindRegular, size: math.MaxInt64 - 2},
				{path: "overflow/b.bin", kind: FileKindRegular, size: 10},
			} {
				mustAddArchiveContractNode(t, builder, item.path, item.kind, item.size, 0o644, time.Time{}, "target")
			}
			index, err := builder.finish(store)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = index.close(store) })

			for _, query := range []struct {
				root               string
				bytes, files, dirs int64
			}{
				{root: "empty", dirs: 1},
				{root: "docs", bytes: 12, files: 2, dirs: 2},
				{root: "synthetic", bytes: 11, files: 1, dirs: 1},
				{root: "dir", bytes: 13, files: 1, dirs: 1},
				{root: "overflow", bytes: math.MaxInt64, files: 2, dirs: 1},
			} {
				bytesTotal, files, dirs, err := index.directorySize(context.Background(), query.root)
				if err != nil || bytesTotal != query.bytes || files != query.files || dirs != query.dirs {
					t.Fatalf("directory size %q = bytes %d files %d dirs %d err %v, want %d/%d/%d", query.root, bytesTotal, files, dirs, err, query.bytes, query.files, query.dirs)
				}
			}

			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, _, _, err := index.directorySize(ctx, "docs"); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled directory size error = %v", err)
			}
		})
	}
}

type archiveIndexContractFactory struct {
	name string
	new  func(*testing.T, *archiveBrowseTempStore) archiveBrowseIndexBuildBackend
}

type promotedArchiveIndexContractBuilder struct {
	archiveBrowseIndexBuildBackend
	browser *Browser
	charge  *int64
}

func (b *promotedArchiveIndexContractBuilder) finish(store *archiveBrowseTempStore) (*archiveBrowseIndex, error) {
	index, err := b.archiveBrowseIndexBuildBackend.finish(store)
	if err != nil {
		return nil, err
	}
	reserved := index.reservedCharge
	index.reservedCharge = 0
	charge := archiveBrowsePublishedCharge(index.size)
	b.browser.archiveBrowseMutex.Lock()
	b.browser.archiveBrowseIndexBytes += charge - reserved
	b.browser.archiveBrowseMutex.Unlock()
	*b.charge = charge
	return index, nil
}

func archiveIndexContractFactories() []archiveIndexContractFactory {
	return []archiveIndexContractFactory{
		{name: "memory", new: func(t *testing.T, _ *archiveBrowseTempStore) archiveBrowseIndexBuildBackend {
			t.Helper()
			builder, err := newMemoryArchiveBrowseIndex()
			if err != nil {
				t.Fatal(err)
			}
			return builder
		}},
		{name: "disk", new: func(t *testing.T, store *archiveBrowseTempStore) archiveBrowseIndexBuildBackend {
			t.Helper()
			builder, err := newArchiveBrowseIndex(store)
			if err != nil {
				t.Fatal(err)
			}
			return builder
		}},
		{name: "promoted", new: func(t *testing.T, store *archiveBrowseTempStore) archiveBrowseIndexBuildBackend {
			t.Helper()
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: store.baseRoot,
				archiveBrowseMemory: newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<30),
			})
			charge := int64(0)
			t.Cleanup(func() {
				if charge > 0 {
					browser.releaseArchiveBrowseIndexCharge(charge)
				}
				_ = browser.Close()
			})
			builder, err := newAdaptiveArchiveBrowseIndexBuilder(browser, context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			return &promotedArchiveIndexContractBuilder{archiveBrowseIndexBuildBackend: builder, browser: browser, charge: &charge}
		}},
	}
}

func TestArchiveBrowseIndexBackendsShareHierarchyLocatorAndOrderContract(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			store := newArchiveBrowseTempStore(t.TempDir(), nil)
			builder := factory.new(t, store)
			modTime := time.Unix(1_700_000_000, 123_000_000)
			largeTarget := fmt.Sprintf("%s/target", string(make([]byte, 4096)))
			linkTarget := largeTarget[len(largeTarget)-6:]

			mustAddArchiveContractNode(t, builder, "z-small.txt", FileKindRegular, 1, 0o644, modTime.Add(time.Second), "")
			mustAddArchiveContractNode(t, builder, "docs/readme.txt", FileKindRegular, 7, 0o640, modTime, "")
			mustAddArchiveContractNode(t, builder, "docs", FileKindDirectory, 99, 0o750, modTime, "")
			mustAddArchiveContractNode(t, builder, "a-large.bin", FileKindRegular, 9, 0o600, modTime.Add(2*time.Second), "")
			mustAddArchiveContractNode(t, builder, "shortcut", FileKindSymlink, 0, os.ModeSymlink|0o777, modTime, linkTarget)
			metadataFields := FileEntryMetadataCreated | FileEntryMetadataChanged | FileEntryMetadataAccessed |
				FileEntryMetadataUID | FileEntryMetadataGID | FileEntryMetadataMode |
				FileEntryMetadataCompressedSize | FileEntryMetadataCompressionRatio
			for index, entryPath := range []string{"z-small.txt", "docs/readme.txt", "a-large.bin"} {
				metadata := FileEntryMetadata{
					Supported: metadataFields, Available: metadataFields,
					CreatedUnixMillis: int64(index + 1), ChangedUnixMillis: int64(index + 2), AccessedUnixMillis: int64(index + 3),
					UID: uint32(index), GID: uint32(20 - index), POSIXMode: uint32(0o600 + index),
					CompressedSizeBytes: int64(index + 1),
				}
				if err := builder.setMetadata(entryPath, metadata); err != nil {
					t.Fatal(err)
				}
			}
			if err := builder.setMetadata("docs", FileEntryMetadata{
				Supported: FileEntryMetadataMode | FileEntryMetadataUID,
				Available: FileEntryMetadataMode,
				POSIXMode: 0o750,
			}); err != nil {
				t.Fatal(err)
			}
			if err := builder.setZipLocator("docs/readme.txt", archiveZipLocator{
				DataOffset: 11, Method: 8, CompressedSize: 5, UncompressedSize: 7, Flags: 9, CRC32: 13,
			}); err != nil {
				t.Fatal(err)
			}
			if err := builder.setTarOrdinal("a-large.bin", 27, 0); err != nil {
				t.Fatal(err)
			}
			index, err := builder.finish(store)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = index.close(store) })

			docs, found, err := index.lookup("docs")
			if err != nil || !found || docs.Kind != FileKindDirectory || docs.ArchiveName != "docs" || docs.Size != 0 || docs.Mode&os.ModeDir == 0 {
				t.Fatalf("explicit directory update = %#v found=%v err=%v", docs, found, err)
			}
			readme, found, err := index.lookup("docs/readme.txt")
			if err != nil || !found || readme.ZipDataOffset != 11 || readme.ZipMethod != 8 || readme.ZipCompressedSize != 5 || readme.ZipUncompressedSize != 7 || readme.ZipFlags != 9 || readme.ZipCRC32 != 13 {
				t.Fatalf("ZIP locator = %#v found=%v err=%v", readme, found, err)
			}
			byID, found, err := index.lookupID(readme.EntryID)
			if err != nil || !found || !reflect.DeepEqual(byID, readme) {
				t.Fatalf("stable ID lookup = %#v found=%v err=%v, want %#v", byID, found, err, readme)
			}
			tarNode, found, err := index.lookup("a-large.bin")
			if err != nil || !found || tarNode.TarOrdinal != 27 {
				t.Fatalf("TAR locator = %#v found=%v err=%v", tarNode, found, err)
			}

			if factory.name == "memory" {
				memory := index.backend.(*memoryArchiveBrowseIndex)
				if unsafe.StringData(memory.nodesByPath["shortcut"].LinkTarget) == unsafe.StringData(linkTarget) {
					t.Fatal("memory backend retained producer string storage")
				}
				shortcut, found, lookupErr := index.lookup("shortcut")
				if lookupErr != nil || !found || shortcut.LinkTarget != linkTarget {
					t.Fatalf("owned link target = %#v found=%v err=%v", shortcut, found, lookupErr)
				}
				if store.root != "" {
					t.Fatalf("memory backend created temporary storage at %q", store.root)
				}
			}

			var rootNames []string
			if err := index.childrenOf("", func(node *archiveBrowseNode) error {
				rootNames = append(rootNames, node.Name)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			wantRoot := []string{"docs", "a-large.bin", "shortcut", "z-small.txt"}
			if !reflect.DeepEqual(rootNames, wantRoot) {
				t.Fatalf("permanent root order = %v, want %v", rootNames, wantRoot)
			}

			var subtree []string
			if err := index.subtree("docs", func(node *archiveBrowseNode) error {
				subtree = append(subtree, node.Path)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if want := []string{"docs", "docs/readme.txt"}; !reflect.DeepEqual(subtree, want) {
				t.Fatalf("subtree = %v, want %v", subtree, want)
			}

			defaultPage, err := index.pageChildren("", "", 1, 4, 2)
			if err != nil || len(defaultPage) != 2 || defaultPage[0].Name != "a-large.bin" || defaultPage[1].Name != "shortcut" {
				t.Fatalf("default page = %#v err=%v", defaultPage, err)
			}
			for sortIndex, sortValue := range archiveIndexContractSorts() {
				orderID := fmt.Sprintf("contract-order-%d", sortIndex)
				if err := index.buildViewOrder(context.Background(), "", orderID, "archive-contract", sortValue, false); err != nil {
					t.Fatalf("build sort %#v: %v", sortValue, err)
				}
				sortedPage, err := index.pageChildren("", orderID, 0, 4, 10)
				if err != nil {
					t.Fatalf("page sort %#v: %v", sortValue, err)
				}
				gotSorted := make([]uint64, 0, len(sortedPage))
				for _, node := range sortedPage {
					gotSorted = append(gotSorted, node.EntryID)
				}
				wantSorted := expectedArchiveContractOrder(t, index, sortValue)
				if !reflect.DeepEqual(gotSorted, wantSorted) {
					t.Fatalf("alternate order %#v = %v, want %v", sortValue, gotSorted, wantSorted)
				}
				if err := index.deleteViewOrders(orderID); err != nil {
					t.Fatal(err)
				}
				if _, err := index.pageChildren("", orderID, 0, 4, 1); !isArchiveBrowseStorageFailure(err) {
					t.Fatalf("deleted logical order error = %v, want typed storage failure", err)
				}
			}
			if _, err := index.pageChildren("", "", 4, 5, 1); !isArchiveBrowseStorageFailure(err) {
				t.Fatalf("incomplete logical order error = %v, want typed storage failure", err)
			}

			readStarted := make(chan struct{})
			readContinue := make(chan struct{})
			readDone := make(chan error, 1)
			var readOnce sync.Once
			go func() {
				readDone <- index.childrenOf("", func(*archiveBrowseNode) error {
					readOnce.Do(func() {
						close(readStarted)
						<-readContinue
					})
					return nil
				})
			}()
			<-readStarted
			closeDone := make(chan error, 1)
			go func() { closeDone <- index.close(store) }()
			select {
			case err := <-closeDone:
				close(readContinue)
				t.Fatalf("close retired a backing with an active read lease: %v", err)
			case <-time.After(25 * time.Millisecond):
			}
			close(readContinue)
			if err := <-readDone; err != nil {
				t.Fatal(err)
			}
			if err := <-closeDone; err != nil {
				t.Fatal(err)
			}
			if err := index.close(store); err != nil {
				t.Fatalf("idempotent close: %v", err)
			}
			if _, _, err := index.lookup("docs"); !IsVirtualResultError(err, VirtualResultClosed) {
				t.Fatalf("lookup after close error = %v, want closed", err)
			}
		})
	}
}

func isArchiveBrowseStorageFailure(err error) bool {
	var failure *archiveBrowseStorageFailure
	return errors.As(err, &failure)
}

func archiveIndexContractSorts() []VirtualResultSort {
	columns := []SortColumn{
		SortName, SortBaseName, SortExtension, SortSize, SortModified, SortKind,
		SortAttributes, SortSymlinkTarget, SortPath, SortParentFolder, SortLocation,
		SortCreated, SortChanged, SortAccessed, SortUID, SortGID, SortMode,
		SortPermissions, SortCompressedSize, SortCompressionRatio,
	}
	result := make([]VirtualResultSort, 0, len(columns)*2)
	for _, column := range columns {
		result = append(result,
			VirtualResultSort{Column: string(column), Direction: string(SortAscending)},
			VirtualResultSort{Column: string(column), Direction: string(SortDescending)},
		)
	}
	return result
}

func expectedArchiveContractOrder(t *testing.T, index *archiveBrowseIndex, sortValue VirtualResultSort) []uint64 {
	t.Helper()
	type expectedRow struct {
		id    uint64
		entry FileEntry
	}
	rows := make([]expectedRow, 0)
	if err := index.childrenOf("", func(node *archiveBrowseNode) error {
		rows = append(rows, expectedRow{id: node.EntryID, entry: archiveFileEntry("archive-contract", node)})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	entries := make([]FileEntry, len(rows))
	idsByPath := make(map[string]uint64, len(rows))
	for rowIndex, row := range rows {
		entries[rowIndex] = row.entry
		idsByPath[row.entry.Path] = row.id
	}
	sortEntries(entries, normalizeSortColumn(sortValue.Column), normalizeSortDirection(sortValue.Direction))
	ids := make([]uint64, len(entries))
	for entryIndex, entry := range entries {
		ids[entryIndex] = idsByPath[entry.Path]
	}
	return ids
}

func mustAddArchiveContractNode(t *testing.T, builder archiveBrowseIndexBuildBackend, entryPath string, kind FileKind, size int64, mode os.FileMode, modTime time.Time, linkTarget string) {
	t.Helper()
	if err := builder.add(entryPath, kind, size, mode, modTime, linkTarget); err != nil {
		t.Fatalf("add %q: %v", entryPath, err)
	}
}

func TestArchiveBrowseIndexBackendsRejectTheSameConflicts(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			for _, test := range []struct {
				name string
				run  func(*testing.T, archiveBrowseIndexBuildBackend)
			}{
				{name: "child below regular", run: func(t *testing.T, builder archiveBrowseIndexBuildBackend) {
					mustAddArchiveContractNode(t, builder, "plain", FileKindRegular, 1, 0o644, time.Time{}, "")
					if err := builder.add("plain/child", FileKindRegular, 1, 0o644, time.Time{}, ""); err == nil {
						t.Fatal("accepted a child below a regular file")
					}
				}},
				{name: "duplicate regular", run: func(t *testing.T, builder archiveBrowseIndexBuildBackend) {
					mustAddArchiveContractNode(t, builder, "plain", FileKindRegular, 1, 0o644, time.Time{}, "")
					if err := builder.add("plain", FileKindRegular, 1, 0o644, time.Time{}, ""); err == nil {
						t.Fatal("accepted duplicate regular path")
					}
				}},
				{name: "implied directory replaced by regular", run: func(t *testing.T, builder archiveBrowseIndexBuildBackend) {
					mustAddArchiveContractNode(t, builder, "folder/child", FileKindRegular, 1, 0o644, time.Time{}, "")
					if err := builder.add("folder", FileKindRegular, 1, 0o644, time.Time{}, ""); err == nil {
						t.Fatal("accepted regular replacement of implied directory")
					}
				}},
				{name: "path byte limit", run: func(t *testing.T, builder archiveBrowseIndexBuildBackend) {
					if err := builder.add(strings.Repeat("x", archiveBrowseMaxPathBytes+1), FileKindRegular, 1, 0o644, time.Time{}, ""); err == nil {
						t.Fatal("accepted oversized normalized path")
					}
				}},
				{name: "symlink target byte limit", run: func(t *testing.T, builder archiveBrowseIndexBuildBackend) {
					if err := builder.add("link", FileKindSymlink, 0, os.ModeSymlink|0o777, time.Time{}, strings.Repeat("x", archiveBrowseMaxPathBytes+1)); err == nil {
						t.Fatal("accepted oversized symlink target")
					}
				}},
			} {
				t.Run(test.name, func(t *testing.T) {
					store := newArchiveBrowseTempStore(t.TempDir(), nil)
					builder := factory.new(t, store)
					test.run(t, builder)
					builder.abort(store)
				})
			}
		})
	}
}

func TestArchiveBrowseIndexBackendsReplaceRepeatedDirectoryMetadata(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			store := newArchiveBrowseTempStore(t.TempDir(), nil)
			builder := factory.new(t, store)
			mustAddArchiveContractNode(t, builder, "docs", FileKindDirectory, 0, 0o755, time.Unix(1, 0), "")
			oldMetadata := FileEntryMetadata{
				Supported: FileEntryMetadataMode | FileEntryMetadataAccessed | FileEntryMetadataChanged,
				Available: FileEntryMetadataMode | FileEntryMetadataAccessed | FileEntryMetadataChanged,
				POSIXMode: 0o755, AccessedUnixMillis: 1000, ChangedUnixMillis: 2000,
			}
			if err := builder.setMetadata("docs", oldMetadata); err != nil {
				t.Fatal(err)
			}
			mustAddArchiveContractNode(t, builder, "docs", FileKindDirectory, 0, 0o700, time.Unix(2, 0), "")
			newMetadata := FileEntryMetadata{
				Supported: FileEntryMetadataMode,
				Available: FileEntryMetadataMode,
				POSIXMode: 0o700,
			}
			if err := builder.setMetadata("docs", newMetadata); err != nil {
				t.Fatal(err)
			}
			index, err := builder.finish(store)
			if err != nil {
				t.Fatal(err)
			}
			defer index.close(store)
			node, found, err := index.lookup("docs")
			if err != nil || !found {
				t.Fatalf("lookup repeated directory: found=%v err=%v", found, err)
			}
			if !reflect.DeepEqual(node.Metadata, newMetadata) {
				t.Fatalf("repeated directory metadata = %#v, want %#v", node.Metadata, newMetadata)
			}
		})
	}
}

// The adaptive builder asks for the retained size after every entry, so the
// builder keeps a running total instead of rescanning the index. This pins the
// running total to the full recount, including replaced directory records and
// locator/metadata rewrites.
func TestArchiveBrowseMemoryIndexRunningRetainedBytesMatchesRecount(t *testing.T) {
	builder, err := newMemoryArchiveBrowseIndex()
	if err != nil {
		t.Fatal(err)
	}
	defer builder.abort(nil)
	check := func(step string) {
		t.Helper()
		if running, recount := builder.retainedBytes(), builder.index.retainedBytes(); running != recount {
			t.Fatalf("after %s: running retained bytes = %d, recount = %d", step, running, recount)
		}
	}
	check("create")
	modTime := time.Unix(1_700_000_000, 0)
	for index := 0; index < 300; index++ {
		directory := fmt.Sprintf("dir-%02d/sub-%d", index%17, index%5)
		filePath := fmt.Sprintf("%s/file-%03d.txt", directory, index)
		if err := builder.add(filePath, FileKindRegular, int64(index), 0o644, modTime, ""); err != nil {
			t.Fatal(err)
		}
		check("add " + filePath)
		if err := builder.setTarOrdinal(filePath, uint64(index+1), 0); err != nil {
			t.Fatal(err)
		}
		if err := builder.setMetadata(filePath, FileEntryMetadata{}); err != nil {
			t.Fatal(err)
		}
		check("locate " + filePath)
		switch index % 3 {
		case 0:
			// An explicit record replaces the implied directory and changes
			// its retained archive name.
			if err := builder.add(directory, FileKindDirectory, 0, os.ModeDir|0o700, modTime, ""); err != nil {
				t.Fatal(err)
			}
			check("replace " + directory)
		case 1:
			linkPath := fmt.Sprintf("%s/link-%03d", directory, index)
			if err := builder.add(linkPath, FileKindSymlink, 0, os.ModeSymlink|0o777, modTime, strings.Repeat("t", index%40+1)); err != nil {
				t.Fatal(err)
			}
			check("add " + linkPath)
		}
	}
}

func TestArchiveBrowseIndexBackendsRejectOneEntryAndGoOn(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			store := newArchiveBrowseTempStore(t.TempDir(), nil)
			builder := factory.new(t, store)
			defer builder.abort(store)
			mustAddArchiveContractNode(t, builder, "plain", FileKindRegular, 1, 0o644, time.Time{}, "")
			// A conflict costs that entry only: it is reported as a
			// rejection and the builder accepts what follows.
			for _, conflict := range []string{"plain", "plain/child/deeper"} {
				err := builder.add(conflict, FileKindRegular, 2, 0o644, time.Time{}, "")
				if _, rejected := archiveEntryRejection(err); !rejected {
					t.Fatalf("add %q: %v", conflict, err)
				}
			}
			mustAddArchiveContractNode(t, builder, "after", FileKindRegular, 3, 0o644, time.Time{}, "")
			if node, found, err := builder.get("plain"); err != nil || !found || node.Size != 1 {
				t.Fatalf("first entry did not win: %#v, %v, %v", node, found, err)
			}
			// Nothing of the rejected path was left behind.
			if _, found, err := builder.get("plain/child"); err != nil || found {
				t.Fatalf("rejected entry left a parent behind: %v, %v", found, err)
			}
		})
	}
}

func TestArchiveBrowseIndexBackendsLastWinsKeepsIdentityAndDropsOldData(t *testing.T) {
	for _, factory := range archiveIndexContractFactories() {
		t.Run(factory.name, func(t *testing.T) {
			store := newArchiveBrowseTempStore(t.TempDir(), nil)
			builder := factory.new(t, store)
			defer builder.abort(store)
			builder.setLastWins()
			mustAddArchiveContractNode(t, builder, "dir/file", FileKindRegular, 1, 0o644, time.Unix(1, 0), "")
			if err := builder.setTarOrdinal("dir/file", 3, 2); err != nil {
				t.Fatal(err)
			}
			if err := builder.setMetadata("dir/file", FileEntryMetadata{
				Supported: FileEntryMetadataMode, Available: FileEntryMetadataMode, POSIXMode: 0o600,
			}); err != nil {
				t.Fatal(err)
			}
			first, _, _ := builder.get("dir/file")
			mustAddArchiveContractNode(t, builder, "dir/file", FileKindSymlink, 0, os.ModeSymlink|0o777, time.Unix(2, 0), "elsewhere")
			second, found, err := builder.get("dir/file")
			if err != nil || !found || second.EntryID != first.EntryID || second.Kind != FileKindSymlink ||
				second.LinkTarget != "elsewhere" || second.Size != 0 || second.TarOrdinal != 0 || second.LinkOrdinal != 0 ||
				second.Metadata.Available != 0 {
				t.Fatalf("replaced node = %#v (first %#v), %v", second, first, err)
			}
			// A folder and a file at one path are still a conflict.
			if _, rejected := archiveEntryRejection(builder.add("dir", FileKindRegular, 1, 0o644, time.Time{}, "")); !rejected {
				t.Fatal("file replaced a folder")
			}
			if _, rejected := archiveEntryRejection(builder.add("dir/file", FileKindDirectory, 0, 0o755, time.Time{}, "")); !rejected {
				t.Fatal("folder replaced a file")
			}
		})
	}
}
