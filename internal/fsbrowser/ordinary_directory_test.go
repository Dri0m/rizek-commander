package fsbrowser

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

type ordinaryMetadataTestInfo struct {
	name string
	size int64
	mode os.FileMode
}

func (i ordinaryMetadataTestInfo) Name() string       { return i.name }
func (i ordinaryMetadataTestInfo) Size() int64        { return i.size }
func (i ordinaryMetadataTestInfo) Mode() os.FileMode  { return i.mode }
func (i ordinaryMetadataTestInfo) ModTime() time.Time { return time.Unix(i.size, 0) }
func (i ordinaryMetadataTestInfo) IsDir() bool        { return i.mode.IsDir() }
func (i ordinaryMetadataTestInfo) Sys() any           { return nil }

type ordinaryMetadataTestDirEntry struct {
	name string
	mode os.FileMode
	info func() (os.FileInfo, error)
}

func (e ordinaryMetadataTestDirEntry) Name() string      { return e.name }
func (e ordinaryMetadataTestDirEntry) IsDir() bool       { return e.mode.IsDir() }
func (e ordinaryMetadataTestDirEntry) Type() os.FileMode { return e.mode.Type() }
func (e ordinaryMetadataTestDirEntry) Info() (os.FileInfo, error) {
	return e.info()
}

type recordingOrdinaryMountService struct {
	snapshot mountSnapshot
	calls    atomic.Int64
}

func (s *recordingOrdinaryMountService) Snapshot(context.Context) (mountSnapshot, error) {
	s.calls.Add(1)
	return s.snapshot, nil
}

type scriptedDirectoryBatch struct {
	entries []os.DirEntry
	err     error
}

type scriptedDirectoryBatchFile struct {
	batches        []scriptedDirectoryBatch
	readSizes      []int
	closeCount     int
	closeErr       error
	readAfterClose bool
}

func (f *scriptedDirectoryBatchFile) ReadDir(size int) ([]os.DirEntry, error) {
	if f.closeCount > 0 {
		f.readAfterClose = true
		return nil, os.ErrClosed
	}
	f.readSizes = append(f.readSizes, size)
	if len(f.batches) == 0 {
		return nil, io.EOF
	}
	batch := f.batches[0]
	f.batches = f.batches[1:]
	return batch.entries, batch.err
}

func (f *scriptedDirectoryBatchFile) Close() error {
	f.closeCount++
	return f.closeErr
}

func TestFilesystemDirectoryIteratorProcessesFinalBatchWithEOFAndClosesOnce(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, "beta.txt"), []byte("beta"))
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{
		{entries: entries[:1]},
		{entries: entries[1:], err: io.EOF},
	}}
	iterator := &filesystemDirectoryIterator{file: file}
	var names []string
	err = iterator.ForEachBatch(context.Background(), 1, func(batch []os.DirEntry) error {
		for _, entry := range batch {
			names = append(names, entry.Name())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("iterate directory: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"alpha.txt", "beta.txt"}) {
		t.Fatalf("final batch was not retained: %#v", names)
	}
	if !reflect.DeepEqual(file.readSizes, []int{1, 1}) {
		t.Fatalf("expected bounded reads, got %#v", file.readSizes)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("close iterator: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second close iterator: %v", err)
	}
	if file.closeCount != 1 || file.readAfterClose {
		t.Fatalf("iterator close lifecycle mismatch: closeCount=%d readAfterClose=%v", file.closeCount, file.readAfterClose)
	}
}

func TestCollectOrdinaryEntryMetadataPreservesOrderAndBoundsConcurrency(t *testing.T) {
	const (
		entryCount = 10
		workers    = ordinaryDirectorySMBMetadataWorkers
	)
	started := make(chan int, entryCount)
	release := make(chan struct{})
	entries := make([]os.DirEntry, entryCount)
	calls := make([]atomic.Int64, entryCount)
	var active atomic.Int64
	var maximum atomic.Int64
	for index := range entries {
		index := index
		entries[index] = ordinaryMetadataTestDirEntry{name: strconv.Itoa(index), info: func() (os.FileInfo, error) {
			calls[index].Add(1)
			inFlight := active.Add(1)
			for current := maximum.Load(); inFlight > current && !maximum.CompareAndSwap(current, inFlight); current = maximum.Load() {
			}
			started <- index
			<-release
			active.Add(-1)
			return ordinaryMetadataTestInfo{name: strconv.Itoa(index), size: int64(index)}, nil
		}}
	}

	type collectionResult struct {
		metadata []ordinaryEntryMetadata
		err      error
	}
	done := make(chan collectionResult, 1)
	go func() {
		metadata, err := collectOrdinaryEntryMetadata(context.Background(), entries, workers)
		done <- collectionResult{metadata: metadata, err: err}
	}()
	for index := 0; index < workers; index++ {
		<-started
	}
	select {
	case index := <-started:
		t.Fatalf("metadata call %d exceeded the four-worker bound", index)
	default:
	}
	for index := 0; index < entryCount; index++ {
		release <- struct{}{}
		if index < entryCount-workers {
			<-started
		}
	}
	result := <-done
	if result.err != nil {
		t.Fatalf("collect metadata: %v", result.err)
	}
	if maximum.Load() != workers || active.Load() != 0 {
		t.Fatalf("metadata concurrency: max=%d active=%d, want %d/0", maximum.Load(), active.Load(), workers)
	}
	for index, metadata := range result.metadata {
		if calls[index].Load() != 1 || metadata.err != nil || metadata.info == nil || metadata.info.Size() != int64(index) {
			t.Fatalf("metadata[%d]=%#v calls=%d", index, metadata, calls[index].Load())
		}
	}

	smallStarted := make(chan struct{}, workers)
	smallRelease := make(chan struct{})
	small := []os.DirEntry{
		ordinaryMetadataTestDirEntry{name: "one", info: func() (os.FileInfo, error) {
			smallStarted <- struct{}{}
			<-smallRelease
			return ordinaryMetadataTestInfo{name: "one"}, nil
		}},
		ordinaryMetadataTestDirEntry{name: "two", info: func() (os.FileInfo, error) {
			smallStarted <- struct{}{}
			<-smallRelease
			return ordinaryMetadataTestInfo{name: "two"}, nil
		}},
	}
	smallDone := make(chan error, 1)
	go func() {
		_, err := collectOrdinaryEntryMetadata(context.Background(), small, workers)
		smallDone <- err
	}()
	<-smallStarted
	<-smallStarted
	select {
	case <-smallStarted:
		t.Fatal("collector created more workers than entries")
	default:
	}
	close(smallRelease)
	if err := <-smallDone; err != nil {
		t.Fatalf("collect small batch: %v", err)
	}
}

func TestCollectOrdinaryEntryMetadataCancellationStopsSchedulingAndJoins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 9)
	release := make(chan struct{})
	var calls atomic.Int64
	entries := make([]os.DirEntry, 9)
	for index := range entries {
		entries[index] = ordinaryMetadataTestDirEntry{name: strconv.Itoa(index), info: func() (os.FileInfo, error) {
			calls.Add(1)
			started <- struct{}{}
			<-release
			return ordinaryMetadataTestInfo{}, nil
		}}
	}
	done := make(chan error, 1)
	go func() {
		_, err := collectOrdinaryEntryMetadata(ctx, entries, ordinaryDirectorySMBMetadataWorkers)
		done <- err
	}()
	for index := 0; index < ordinaryDirectorySMBMetadataWorkers; index++ {
		<-started
	}
	cancel()
	if calls.Load() != ordinaryDirectorySMBMetadataWorkers {
		t.Fatalf("calls after cancellation=%d, want %d", calls.Load(), ordinaryDirectorySMBMetadataWorkers)
	}
	select {
	case err := <-done:
		t.Fatalf("collector returned before joining in-flight calls: %v", err)
	default:
	}
	close(release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled collection returned %v", err)
	}
	if calls.Load() != ordinaryDirectorySMBMetadataWorkers {
		t.Fatalf("collector scheduled calls after cancellation: %d", calls.Load())
	}
}

func TestWalkOrdinaryDirectoryEntriesRetainsMetadataErrorsAndInputOrder(t *testing.T) {
	wantNames := []string{"first", "second", "third", "fourth", "fifth"}
	errorsByIndex := map[int]error{0: errors.New("first metadata failure"), 2: errors.New("middle metadata failure"), 4: errors.New("final metadata failure")}
	entries := make([]os.DirEntry, len(wantNames))
	calls := make([]atomic.Int64, len(wantNames))
	for index, name := range wantNames {
		index, name := index, name
		entries[index] = ordinaryMetadataTestDirEntry{name: name, info: func() (os.FileInfo, error) {
			calls[index].Add(1)
			if err := errorsByIndex[index]; err != nil {
				return nil, err
			}
			return ordinaryMetadataTestInfo{name: name, size: int64(index + 1)}, nil
		}}
	}
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{{entries: entries, err: io.EOF}}}
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	var decorated []FileEntry
	err := browser.walkOrdinaryDirectoryEntries(context.Background(), t.TempDir(), nil, ordinaryDirectoryWalkOptions{
		metadataWorkers: ordinaryDirectorySMBMetadataWorkers,
		openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
			return &filesystemDirectoryIterator{file: file}, nil
		},
		afterDecoratedBatch: func(entries []FileEntry) error {
			decorated = append(decorated, entries...)
			return nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("walk metadata errors: %v", err)
	}
	if names := namesOf(decorated); !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("decorated order=%v, want %v", names, wantNames)
	}
	for index, entry := range decorated {
		if calls[index].Load() != 1 {
			t.Fatalf("Info calls[%d]=%d, want 1", index, calls[index].Load())
		}
		wantErr := errorsByIndex[index]
		if wantErr != nil && entry.MetadataError != wantErr.Error() {
			t.Fatalf("entry[%d] metadata error=%q, want %q", index, entry.MetadataError, wantErr)
		}
		if wantErr == nil && entry.MetadataError != "" {
			t.Fatalf("entry[%d] unexpected metadata error=%q", index, entry.MetadataError)
		}
	}
}

func TestOrdinaryDirectoryMetadataWorkersFollowMountScope(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		name   string
		kind   mountKind
		record bool
		want   int
	}{
		{name: "confirmed-smb", kind: mountKindSMB, record: true, want: ordinaryDirectorySMBMetadataWorkers},
		{name: "local", kind: mountKindLocal, record: true, want: 1},
		{name: "unknown", want: 1},
		{name: "afp", kind: mountKindAFP, record: true, want: 1},
		{name: "nfs", kind: mountKindNFS, record: true, want: 1},
		{name: "webdav", kind: mountKindWebDAV, record: true, want: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var records []mountRecord
			if test.record {
				records = []mountRecord{{path: root, kind: test.kind}}
			}
			service := &recordingOrdinaryMountService{snapshot: newMountSnapshot(records)}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), mountService: service})
			defer browser.Close()
			if got := browser.ordinaryDirectoryMetadataWorkers(context.Background(), root); got != test.want {
				t.Fatalf("workers=%d, want %d", got, test.want)
			}
			if service.calls.Load() != 1 {
				t.Fatalf("mount snapshots=%d, want 1", service.calls.Load())
			}
		})
	}

	sandboxRoot := t.TempDir()
	outsideMount := t.TempDir()
	service := &recordingOrdinaryMountService{snapshot: newMountSnapshot([]mountRecord{{path: outsideMount, kind: mountKindSMB}})}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: mustSandboxFilesystemPolicy(t, sandboxRoot), mountService: service})
	defer browser.Close()
	if got := browser.ordinaryDirectoryMetadataWorkers(context.Background(), sandboxRoot); got != 1 {
		t.Fatalf("sandbox workers=%d, want serial", got)
	}
}

func TestDecorateOrdinaryDirectoryEntryUsesDirEntryInfoWithoutFallback(t *testing.T) {
	var calls atomic.Int64
	entry := ordinaryMetadataTestDirEntry{name: "from-info.txt", info: func() (os.FileInfo, error) {
		calls.Add(1)
		return ordinaryMetadataTestInfo{name: "from-info.txt", size: 37, mode: 0o640}, nil
	}}
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	decorated, err := browser.decorateOrdinaryDirectoryEntry(context.Background(), t.TempDir(), entry)
	if err != nil {
		t.Fatalf("decorate entry: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("Info calls=%d, want 1", calls.Load())
	}
	if decorated.MetadataError != "" || decorated.SizeBytes != 37 || decorated.Kind != string(FileKindRegular) {
		t.Fatalf("decorated entry=%+v", decorated)
	}
}

func TestWalkOrdinaryDirectoryEntriesCancelsBetweenBatchesAndCloses(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, "beta.txt"), []byte("beta"))
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{
		{entries: entries[:1]},
		{entries: entries[1:]},
	}}
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	ctx, cancel := context.WithCancel(context.Background())
	visited := 0
	err = browser.walkOrdinaryDirectoryEntries(ctx, root, nil, ordinaryDirectoryWalkOptions{
		batchSize:  1,
		afterBatch: cancel,
		openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
			return &filesystemDirectoryIterator{file: file}, nil
		},
	}, func(FileEntry) error {
		visited++
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if visited != 1 {
		t.Fatalf("expected one decorated batch before cancellation, got %d entries", visited)
	}
	if file.closeCount != 1 {
		t.Fatalf("expected canceled walk to close once, got %d", file.closeCount)
	}
	if len(file.readSizes) != 1 || file.readSizes[0] != 1 {
		t.Fatalf("expected cancellation before another bounded read, got %#v", file.readSizes)
	}
}

func TestWalkOrdinaryDirectoryEntriesClosesOnVisitorFailure(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	visitErr := errors.New("visit failed")
	closeErr := errors.New("close failed")
	file := &scriptedDirectoryBatchFile{
		batches:  []scriptedDirectoryBatch{{entries: entries}},
		closeErr: closeErr,
	}
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	err = browser.walkOrdinaryDirectoryEntries(context.Background(), root, nil, ordinaryDirectoryWalkOptions{
		openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
			return &filesystemDirectoryIterator{file: file}, nil
		},
	}, func(FileEntry) error {
		return visitErr
	})
	if !errors.Is(err, visitErr) || !errors.Is(err, closeErr) {
		t.Fatalf("expected visitor and cleanup errors, got %v", err)
	}
	if file.closeCount != 1 {
		t.Fatalf("expected failed visitor to close once, got %d", file.closeCount)
	}
}

func TestWalkOrdinaryDirectoryEntriesUsesBoundedBatches(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		mustWriteFile(t, filepath.Join(root, name), []byte(name))
	}
	expected, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	batches := 0
	visited := 0
	err = browser.walkOrdinaryDirectoryEntries(context.Background(), root, expected, ordinaryDirectoryWalkOptions{
		batchSize: 2,
		afterBatch: func() {
			batches++
		},
	}, func(FileEntry) error {
		visited++
		return nil
	})
	if err != nil {
		t.Fatalf("walk directory: %v", err)
	}
	if visited != 5 || batches != 3 {
		t.Fatalf("unexpected bounded walk: visited=%d batches=%d", visited, batches)
	}
}

func TestListDirectorySharedDecorationAndSortParity(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "small.txt"), []byte("1"))
	mustWriteFile(t, filepath.Join(root, "large.bin"), []byte("123456789"))
	mustWriteFile(t, filepath.Join(root, ".hidden"), []byte("hidden"))

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	expectedInfo, err := browser.fileOpsPolicy.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	expectedListing := DirectoryListing{Entries: []FileEntry{{
		Name:         "[..]",
		IconKey:      parentIconKey,
		Kind:         string(FileKindDirectory),
		LocationKind: string(LocationKindFilesystem),
		IsDir:        true,
		IsParent:     true,
		Path:         filepath.Dir(root),
	}}}
	err = browser.walkOrdinaryDirectoryEntries(
		context.Background(),
		root,
		expectedInfo,
		ordinaryDirectoryWalkOptions{batchSize: 2},
		func(entry FileEntry) error {
			addOrdinaryDirectoryEntry(&expectedListing, entry)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("build expected listing: %v", err)
	}
	sortEntries(expectedListing.Entries, SortSize, SortDescending)

	listing := browser.ListDirectory(root, string(SortSize), string(SortDescending))
	if listing.Error != "" {
		t.Fatalf("list directory: %s", listing.Error)
	}
	if !reflect.DeepEqual(listing.Entries, expectedListing.Entries) {
		t.Fatalf("shared decoration/sort mismatch:\n got: %#v\nwant: %#v", listing.Entries, expectedListing.Entries)
	}
	if listing.FileCount != expectedListing.FileCount || listing.DirCount != expectedListing.DirCount || listing.TotalFileBytes != expectedListing.TotalFileBytes {
		t.Fatalf("shared count mismatch: got files=%d dirs=%d bytes=%d want files=%d dirs=%d bytes=%d", listing.FileCount, listing.DirCount, listing.TotalFileBytes, expectedListing.FileCount, expectedListing.DirCount, expectedListing.TotalFileBytes)
	}
	if !entryByName(t, listing, ".hidden").IsHidden {
		t.Fatal("shared decorator lost hidden metadata")
	}
	if names := namesOf(listing.Entries); !reflect.DeepEqual(names, []string{"[..]", "docs", "large.bin", ".hidden", "small.txt"}) {
		t.Fatalf("unexpected eager sort order: %#v", names)
	}
}

func TestListDirectoryPreservesDirectorySymlinkRootBehavior(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	mustWriteFile(t, filepath.Join(target, "alpha.txt"), []byte("alpha"))
	link := filepath.Join(root, "target-link")
	mustSymlink(t, target, link)

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	listing := browser.ListDirectory(link, string(SortName), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("list directory symlink root: %s", listing.Error)
	}
	if listing.Path != link {
		t.Fatalf("expected display path to remain the symlink path %q, got %q", link, listing.Path)
	}
	if entry := entryByName(t, listing, "alpha.txt"); entry.Path != filepath.Join(link, "alpha.txt") {
		t.Fatalf("expected child path through the listed symlink root, got %#v", entry)
	}
}
