package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

func TestArchiveBrowseIndexAdmissionAllowsFourCandidatesAndRejectsFifth(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	for index := 0; index < 4; index++ {
		if err := browser.reserveArchiveBrowseIndex(); err != nil {
			t.Fatalf("reservation %d failed: %v", index+1, err)
		}
	}
	if err := browser.reserveArchiveBrowseIndex(); !IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		t.Fatalf("fifth reservation error = %v", err)
	}
	for index := 0; index < 4; index++ {
		browser.releaseArchiveBrowseIndexCharge(archiveBrowseIndexQuota)
	}
}

func TestArchiveBrowseIndexStorageErrorsAreTyped(t *testing.T) {
	if err := archiveBrowseStorageError("write index", berrors.ErrMaxSizeReached); !IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		t.Fatalf("MaxSize error = %v", err)
	}
	if err := archiveBrowseStorageError("write index", syscall.ENOSPC); !IsVirtualResultError(err, VirtualResultDiskExhausted) {
		t.Fatalf("ENOSPC error = %v", err)
	}
	if err := archiveBrowseQuotaError("write index"); !IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		t.Fatalf("quota error = %v", err)
	}
}

func TestArchiveBrowseIndexStoresAndReadsChildren(t *testing.T) {
	store := newArchiveBrowseTempStore(t.TempDir(), nil)
	builder, err := newArchiveBrowseIndex(store)
	if err != nil {
		t.Fatalf("new: %v (cause %v)", err, errors.Unwrap(err))
	}
	if err := builder.add("docs/readme.txt", FileKindRegular, 4, 0o644, time.Unix(1, 0), ""); err != nil {
		t.Fatalf("add: %v (cause %v)", err, errors.Unwrap(err))
	}
	index, err := builder.finish(store)
	if err != nil {
		t.Fatal(err)
	}
	defer index.close(store)
	var names []string
	if err := index.childrenOf("", func(node *archiveBrowseNode) error { names = append(names, node.Name); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "docs" {
		t.Fatalf("root children = %#v", names)
	}
	if _, err := os.Stat(index.path); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveBrowsePermanentNameOrderMatchesDirectoryFirstComparator(t *testing.T) {
	store := newArchiveBrowseTempStore(t.TempDir(), nil)
	builder, err := newArchiveBrowseIndex(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		name string
		kind FileKind
	}{
		{"alpha.txt", FileKindRegular}, {"docs", FileKindDirectory}, {"Z.txt", FileKindRegular}, {"a.txt", FileKindRegular},
	} {
		if err := builder.add(item.name, item.kind, 1, 0o644, time.Time{}, ""); err != nil {
			t.Fatal(err)
		}
	}
	index, err := builder.finish(store)
	if err != nil {
		t.Fatal(err)
	}
	defer index.close(store)
	var names []string
	if err := index.childrenOf("", func(node *archiveBrowseNode) error { names = append(names, node.Name); return nil }); err != nil {
		t.Fatal(err)
	}
	want := []string{"docs", "a.txt", "alpha.txt", "Z.txt"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("name order = %v, want %v", names, want)
	}
}

func TestArchiveBrowseIndexMalformedSchemaFailsClosed(t *testing.T) {
	store := newArchiveBrowseTempStore(t.TempDir(), nil)
	builder, err := newArchiveBrowseIndex(store)
	if err != nil {
		t.Fatal(err)
	}
	index, err := builder.finish(store)
	if err != nil {
		t.Fatal(err)
	}
	defer index.close(store)
	disk := index.backend.(*boltArchiveBrowseIndex)
	if err := disk.db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(archiveIndexMetadataBucket) }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := index.lookup(""); err == nil {
		t.Fatal("lookup accepted an index without versioned metadata")
	}
	if err := index.childrenOf("", func(*archiveBrowseNode) error { return nil }); err == nil {
		t.Fatal("iterator accepted an index without versioned metadata")
	}
}

func TestArchiveBrowseTarReplayUsesStoredLogicalOrdinals(t *testing.T) {
	for _, format := range []tar.Format{tar.FormatPAX, tar.FormatGNU} {
		t.Run(fmt.Sprintf("format-%d", format), func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "headers.tar")
			file, err := os.Create(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			writer := tar.NewWriter(file)
			name := "directory/" + strings.Repeat("long-name-", 20) + "item.txt"
			body := []byte("logical tar entry")
			header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Format: format}
			if format == tar.FormatPAX {
				header.PAXRecords = map[string]string{"comment": "pax metadata"}
			}
			if err := writer.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if _, err := writer.Write(body); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			source, err := browser.archiveBrowseSourceForPath(context.Background(), archivePath, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			session, err := browser.createArchiveBrowseSession(context.Background(), source, nil)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := browser.openArchiveEntryReader(archiveVirtualPath(session.ID, name))
			if err != nil {
				t.Fatal(err)
			}
			contents, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if string(contents) != string(body) {
				t.Fatalf("contents = %q", contents)
			}
		})
	}
}

func TestOpenArchiveBrowseDirectoryPagesSortedRowsAndPinsSession(t *testing.T) {
	root := t.TempDir()
	archivePath := root + "/items.zip"
	createZip(t, archivePath, map[string]string{"small.txt": "1", "large.txt": "123456", "folder/item.txt": "x"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	focus := archiveVirtualPath(opened.SessionID, "small.txt")
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "size", Direction: "desc"}, FocusPath: focus})
	if view.Error != "" {
		t.Fatal(view.Error)
	}
	if _, err := browser.virtualResults.Session(view.Descriptor.SessionID); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("archive view unexpectedly opened a second result database: %v", err)
	}
	if view.FocusOffset == nil || *view.FocusOffset != 2 {
		t.Fatalf("focus offset = %#v", view.FocusOffset)
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: view.Descriptor.SessionID, ExpectedGeneration: view.Descriptor.Generation, ExpectedOrder: view.Descriptor.OrderVersion, Sort: view.Descriptor.Sort, Limit: 256})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{page.Rows[0].Entry.Name, page.Rows[1].Entry.Name, page.Rows[2].Entry.Name}; got[0] != "folder" || got[1] != "large.txt" || got[2] != "small.txt" {
		t.Fatalf("sorted names = %#v", got)
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if browser.archiveBrowseSessions[opened.SessionID] == nil {
		t.Fatal("live view did not pin archive session")
	}
	browser.CloseVirtualResultSelection(view.Selection.Token)
	_ = browser.CloseVirtualResultSession(view.Descriptor.SessionID)
	if browser.archiveBrowseSessions[opened.SessionID] != nil {
		t.Fatal("closing final view owner did not release deferred archive session")
	}
}

func TestOpenArchiveBrowseDirectoryFocusFailureReleasesBothOwners(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "items.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "x"})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		archiveBrowseIndexFactory: func(store *archiveBrowseTempStore) (*archiveBrowseIndexBuilder, error) {
			return newArchiveBrowseIndex(store)
		},
	})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	disk := session.Index.backend.(*boltArchiveBrowseIndex)
	if err := disk.db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(archiveIndexNameOrderBucket) }); err != nil {
		t.Fatal(err)
	}
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, FocusPath: archiveVirtualPath(opened.SessionID, "item.txt")})
	if result.Error == "" {
		t.Fatal("focus bootstrap unexpectedly succeeded")
	}
	if len(browser.archiveBrowseViews) != 0 || len(browser.archiveBrowseSelections) != 0 {
		t.Fatalf("leaked router state: views=%d selections=%d", len(browser.archiveBrowseViews), len(browser.archiveBrowseSelections))
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if browser.archiveBrowseSessions[opened.SessionID] != nil {
		t.Fatal("leaked focus owner pinned archive session")
	}
}

func TestArchiveBrowsePageSortAndCloseAreSerialized(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "many.zip")
	entries := make(map[string]string, 600)
	for index := 0; index < 600; index++ {
		entries[fmt.Sprintf("item-%03d.txt", index)] = strings.Repeat("x", index%9+1)
	}
	createZip(t, archivePath, entries)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 3; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := 0; index < 15; index++ {
				view := browser.archiveBrowseView(result.Descriptor.SessionID)
				if view == nil {
					return
				}
				view.mutex.Lock()
				descriptor := view.descriptor
				view.mutex.Unlock()
				_, _ = browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Offset: uint64(index), Limit: 32})
				_, _ = browser.SortVirtualResult(descriptor.SessionID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: []string{"asc", "desc"}[index%2]})
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(time.Millisecond)
		browser.CloseVirtualResultSelection(result.Selection.Token)
		_ = browser.CloseVirtualResultSession(result.Descriptor.SessionID)
	}()
	wg.Wait()
}

func TestArchiveBrowseSelectionRangeIsAtomicAgainstSortPublish(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "range-sort.zip")
	entries := make(map[string]string, 32)
	for index := 0; index < 32; index++ {
		entries[fmt.Sprintf("item-%02d.txt", index)] = strings.Repeat("x", index+1)
	}
	createZip(t, archivePath, entries)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	view := browser.archiveBrowseView(result.Descriptor.SessionID)
	pageStarted := make(chan struct{})
	pageContinue := make(chan struct{})
	sortLockArrived := make(chan struct{})
	sortLockContinue := make(chan struct{})
	sortBuildStarted := make(chan struct{})
	var pageOnce sync.Once
	var sortLockOnce sync.Once
	var sortBuildOnce sync.Once
	var continueOnce sync.Once
	var sortContinueOnce sync.Once
	releasePage := func() { continueOnce.Do(func() { close(pageContinue) }) }
	releaseSortLock := func() { sortContinueOnce.Do(func() { close(sortLockContinue) }) }
	t.Cleanup(releasePage)
	t.Cleanup(releaseSortLock)
	view.hooks.beforePage = func() error {
		pageOnce.Do(func() {
			close(pageStarted)
			<-pageContinue
		})
		return nil
	}
	view.hooks.beforeSortBuild = func() error {
		sortBuildOnce.Do(func() { close(sortBuildStarted) })
		return nil
	}
	view.beforeSortLock = func() error {
		sortLockOnce.Do(func() {
			close(sortLockArrived)
			<-sortLockContinue
		})
		return nil
	}

	mutationDone := make(chan VirtualResultSelectionResult, 1)
	go func() {
		mutationDone <- browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
			Token: result.Selection.Token, ExpectedVersion: result.Selection.Version,
			ExpectedOrder: result.Descriptor.OrderVersion, Sort: result.Descriptor.Sort,
			Kind: VirtualSelectionToggleRange, StartOffset: 0, EndOffset: 9,
		})
	}()
	select {
	case <-pageStarted:
	case <-time.After(time.Second):
		t.Fatal("range mutation did not begin paging")
	}

	sortDone := make(chan error, 1)
	go func() {
		_, err := browser.SortVirtualResult(result.Descriptor.SessionID, result.Descriptor.Generation, result.Descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"})
		sortDone <- err
	}()
	select {
	case <-sortLockArrived:
	case <-time.After(time.Second):
		releasePage()
		t.Fatal("sort did not arrive at the session sort gate")
	}
	releaseSortLock()
	select {
	case <-sortBuildStarted:
		releasePage()
		t.Fatal("sort began building while range held the session sort gate")
	case <-time.After(25 * time.Millisecond):
	}
	releasePage()
	mutation := <-mutationDone
	if mutation.Error != "" || mutation.Selection.SelectedCount != 10 {
		t.Fatalf("range mutation = %#v", mutation)
	}
	if err := <-sortDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-sortBuildStarted:
	case <-time.After(time.Second):
		t.Fatal("sort did not begin after range released the session sort gate")
	}
}

func TestArchiveBrowseQueuedSortRevalidatesExpectedOrderUnderSortGate(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "queued-sort.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "a", "b.txt": "bbbb"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	view := browser.archiveBrowseView(result.Descriptor.SessionID)
	secondSortArrived := make(chan struct{})
	buildStarted := make(chan struct{})
	buildContinue := make(chan struct{})
	var buildOnce sync.Once
	var continueOnce sync.Once
	var arrivalMutex sync.Mutex
	arrivals := 0
	releaseBuild := func() { continueOnce.Do(func() { close(buildContinue) }) }
	t.Cleanup(releaseBuild)
	view.beforeSortLock = func() error {
		arrivalMutex.Lock()
		defer arrivalMutex.Unlock()
		arrivals++
		if arrivals == 2 {
			close(secondSortArrived)
		}
		return nil
	}
	view.hooks.beforeSortBuild = func() error {
		buildOnce.Do(func() {
			close(buildStarted)
			<-buildContinue
		})
		return nil
	}

	firstDone := make(chan error, 1)
	go func() {
		_, err := browser.SortVirtualResult(result.Descriptor.SessionID, result.Descriptor.Generation, result.Descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"})
		firstDone <- err
	}()
	select {
	case <-buildStarted:
	case <-time.After(time.Second):
		t.Fatal("first sort did not reach its build gate")
	}
	secondDone := make(chan error, 1)
	go func() {
		_, err := browser.SortVirtualResult(result.Descriptor.SessionID, result.Descriptor.Generation, result.Descriptor.OrderVersion, VirtualResultSort{Column: "extension", Direction: "asc"})
		secondDone <- err
	}()
	select {
	case <-secondSortArrived:
	case <-time.After(time.Second):
		t.Fatal("second sort did not arrive at the session sort gate")
	}
	releaseBuild()
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; !IsVirtualResultError(err, VirtualResultStaleOrder) {
		t.Fatalf("queued stale sort error = %v", err)
	}
}

func TestArchiveBrowseDirectViewsKeepStableIDsAndBoundPages(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "many.zip")
	entries := make(map[string]string, 520)
	for index := 0; index < 520; index++ {
		entries[fmt.Sprintf("item-%03d.txt", index)] = strings.Repeat("x", index%7+1)
	}
	createZip(t, archivePath, entries)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	first := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	second := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	if first.Error != "" || second.Error != "" {
		t.Fatalf("views: first=%s second=%s", first.Error, second.Error)
	}
	page1, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: first.Descriptor.SessionID, ExpectedGeneration: first.Descriptor.Generation, ExpectedOrder: first.Descriptor.OrderVersion, Sort: first.Descriptor.Sort, Limit: 999})
	if err != nil {
		t.Fatal(err)
	}
	page2, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: second.Descriptor.SessionID, ExpectedGeneration: second.Descriptor.Generation, ExpectedOrder: second.Descriptor.OrderVersion, Sort: second.Descriptor.Sort, Limit: 512})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Rows) != 512 || len(page2.Rows) != 512 {
		t.Fatalf("page limits = %d/%d", len(page1.Rows), len(page2.Rows))
	}
	for index := range page1.Rows {
		if page1.Rows[index].RowID != page2.Rows[index].RowID {
			t.Fatalf("row %d IDs differ: %d/%d", index, page1.Rows[index].RowID, page2.Rows[index].RowID)
		}
	}
	tail, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: first.Descriptor.SessionID, ExpectedGeneration: first.Descriptor.Generation, ExpectedOrder: first.Descriptor.OrderVersion, Sort: first.Descriptor.Sort, Offset: 512, Limit: 512})
	if err != nil {
		t.Fatal(err)
	}
	if len(tail.Rows) != 8 {
		t.Fatalf("tail rows=%d", len(tail.Rows))
	}
	browser.CloseVirtualResultSelection(first.Selection.Token)
	browser.CloseVirtualResultSelection(second.Selection.Token)
	_ = browser.CloseVirtualResultSession(first.Descriptor.SessionID)
	_ = browser.CloseVirtualResultSession(second.Descriptor.SessionID)
}

func TestArchiveBrowseDirectSortsAreViewOwnedAndFailurePreservesOrder(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "sorts.zip")
	createZip(t, archivePath, map[string]string{"z.txt": "1", "a.bin": "12345", "folder/item": "x"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	left := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "size", Direction: "desc"}})
	right := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "extension", Direction: "asc"}})
	if left.Error != "" || right.Error != "" {
		t.Fatalf("views=%#v/%#v", left, right)
	}
	lv, rv := browser.archiveBrowseView(left.Descriptor.SessionID), browser.archiveBrowseView(right.Descriptor.SessionID)
	if lv.orderID == "" || rv.orderID == "" || lv.orderID == rv.orderID {
		t.Fatalf("order ownership=%q/%q", lv.orderID, rv.orderID)
	}
	previous := left.Descriptor
	lv.hooks.beforeSortPublish = func() error { return errors.New("injected publish failure") }
	if _, err := browser.SortVirtualResult(previous.SessionID, previous.Generation, previous.OrderVersion, VirtualResultSort{Column: "kind", Direction: "asc"}); err == nil {
		t.Fatal("sort unexpectedly published")
	}
	after, err := browser.GetVirtualResultDescriptor(previous.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if after.OrderVersion != previous.OrderVersion || after.Sort != previous.Sort {
		t.Fatalf("failed sort changed descriptor: before=%#v after=%#v", previous, after)
	}
	lv.hooks.beforeSortPublish = nil
	for _, sortValue := range []VirtualResultSort{{Column: "name", Direction: "desc"}, {Column: "modified", Direction: "asc"}, {Column: "kind", Direction: "desc"}} {
		current, _ := browser.GetVirtualResultDescriptor(previous.SessionID)
		if _, err := browser.SortVirtualResult(current.SessionID, current.Generation, current.OrderVersion, sortValue); err != nil {
			t.Fatalf("sort %#v: %v", sortValue, err)
		}
	}
	browser.CloseVirtualResultSelection(left.Selection.Token)
	_ = browser.CloseVirtualResultSession(left.Descriptor.SessionID)
	if _, found, err := lv.session.Index.lookup(""); err != nil || !found {
		t.Fatalf("closing one view closed shared index: %v", err)
	}
	browser.CloseVirtualResultSelection(right.Selection.Token)
	_ = browser.CloseVirtualResultSession(right.Descriptor.SessionID)
}

func TestArchiveBrowseSortReturnsPostPublicationCleanupWarning(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "sort-warning.zip")
	createZip(t, archivePath, map[string]string{"z.txt": "1", "a.bin": "12345", "folder/item": "x"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "size", Direction: "desc"}})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	view := browser.archiveBrowseView(result.Descriptor.SessionID)
	injected := syscall.ENOSPC
	view.beforePostPublishCleanup = func() error { return injected }
	descriptor, err := browser.SortVirtualResult(result.Descriptor.SessionID, result.Descriptor.Generation, result.Descriptor.OrderVersion, VirtualResultSort{Column: "kind", Direction: "asc"})
	if err != nil {
		t.Fatalf("authoritative archive sort rejected by cleanup: %v", err)
	}
	if descriptor.OrderVersion != result.Descriptor.OrderVersion+1 || descriptor.CleanupWarning == nil {
		t.Fatalf("archive cleanup warning descriptor = %+v", descriptor)
	}
	privateRoot := browser.archiveBrowseTempStore.root
	if descriptor.CleanupWarning.Code != VirtualResultDiskExhausted || (privateRoot != "" && strings.Contains(descriptor.CleanupWarning.Message, privateRoot)) {
		t.Fatalf("archive cleanup warning = %+v root=%q", *descriptor.CleanupWarning, browser.archiveBrowseTempStore.root)
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: 10, SelectionToken: result.Selection.Token})
	if err != nil || len(page.Rows) != int(descriptor.TotalCount) {
		t.Fatalf("authoritative archive page after cleanup warning = %+v err=%v", page, err)
	}
	view.beforePostPublishCleanup = nil
	if err := browser.CloseVirtualResultSelection(result.Selection.Token); err != nil {
		t.Fatal(err)
	}
	if err := browser.CloseVirtualResultSession(result.Descriptor.SessionID); err != nil {
		t.Fatal(err)
	}
	browser.archiveBrowseMutex.Lock()
	retainedCleanupErr := browser.archiveBrowseCleanupErr
	browser.archiveBrowseMutex.Unlock()
	if !errors.Is(retainedCleanupErr, injected) {
		t.Fatalf("archive cleanup warning not retained while active: %v", retainedCleanupErr)
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("successful shutdown cleanup retained stale warning: %v", err)
	}
}

func TestArchiveBrowseDirectSelectionFreezeRetainsViewUntilClaimRelease(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "selection.zip")
	createZip(t, archivePath, map[string]string{"a.txt": "a", "b.txt": "bb"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	if view.Error != "" {
		t.Fatal(view.Error)
	}
	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{Token: view.Selection.Token, ExpectedVersion: view.Selection.Version, Kind: VirtualSelectionSelectAll})
	if selected.Error != "" || selected.Selection.SelectedCount != 2 {
		t.Fatalf("select all = %#v", selected)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{Token: view.Selection.Token, ExpectedVersion: selected.Selection.Version, AffectedRootPath: opened.Path, OperationKind: operationSelectionKindCopy})
	if frozen.Error != "" || frozen.Reference == nil || frozen.Summary.SourceCount != 2 {
		t.Fatalf("freeze = %#v", frozen)
	}
	session := browser.archiveBrowseSessions[opened.SessionID]
	if session.Index.backingKind() != virtualResultBackingMemory || session.Index.path != "" || session.IndexCharge != 0 || browser.archiveBrowseIndexBytes != 0 || browser.archiveBrowseTempStore.root != "" {
		t.Fatalf("small freeze created disk state: backing=%s path=%q charge=%d pool=%d root=%q", session.Index.backingKind(), session.Index.path, session.IndexCharge, browser.archiveBrowseIndexBytes, browser.archiveBrowseTempStore.root)
	}
	browser.CloseVirtualResultSelection(view.Selection.Token)
	_ = browser.CloseVirtualResultSession(view.Descriptor.SessionID)
	if browser.archiveBrowseView(view.Descriptor.SessionID) == nil {
		t.Fatal("frozen reference did not retain archive view")
	}
	if err := browser.ReleaseOperationSelection(frozen.Reference.ID); err != nil {
		t.Fatal(err)
	}
	if browser.archiveBrowseView(view.Descriptor.SessionID) != nil {
		t.Fatal("frozen reference release retained archive view")
	}
}

func TestArchiveBrowseDirectViewSurvivesFlatViewReplacement(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "items.zip")
	createZip(t, archivePath, map[string]string{
		"docs/readme.txt": "readme",
		"docs/nested.zip": "nested",
		"docs/stream.gz":  "stream",
	})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "docs")
	flat := browser.StartFlatView(FlatViewRequest{Path: opened.Path})
	waitForFlatViewStatus(t, browser, flat.OperationID, FileOperationStatusCompleted)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: docs.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	if view.Error != "" {
		t.Fatal(view.Error)
	}
	browser.CloseFlatView(flat.OperationID)
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: view.Descriptor.SessionID, ExpectedGeneration: view.Descriptor.Generation,
		ExpectedOrder: view.Descriptor.OrderVersion, Sort: view.Descriptor.Sort,
		SelectionToken: view.Selection.Token, Limit: 256,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 3 {
		t.Fatalf("rows after flat replacement = %#v", page.Rows)
	}
}

func TestArchiveBrowseNestedDirectViewRetainsChildSessionForViewer(t *testing.T) {
	root := t.TempDir()
	innerPath := filepath.Join(root, "inner.zip")
	createZip(t, innerPath, map[string]string{"inner.txt": "nested zip"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"docs/nested.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "docs")
	docsView := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: docs.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	nested := entryByName(t, archiveDirectoryListingForTest(t, browser, docs.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested.zip")
	index := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: nested.Path})
	child := waitForArchiveBrowseIndexStatus(t, browser, index.OperationID, FileOperationStatusCompleted)
	childView := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: child.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	if childView.Error != "" {
		t.Fatal(childView.Error)
	}
	browser.CloseArchiveBrowseSession(outer.SessionID)
	browser.CloseVirtualResultSelection(docsView.Selection.Token)
	_ = browser.CloseVirtualResultSession(docsView.Descriptor.SessionID)
	if !browser.ReclaimArchiveBrowseSessionForPath(child.Path) {
		t.Fatal("child session could not be reclaimed")
	}
	browser.CloseArchiveBrowseIndexOperation(index.OperationID)
	viewer := browser.OpenViewer(archiveVirtualPath(child.SessionID, "inner.txt"))
	if viewer.Error != "" {
		t.Fatalf("nested viewer failed after direct-view replacement: %s; sessions=%v pending=%v", viewer.Error, browser.archiveBrowseSessions, browser.archiveBrowseClosePending)
	}
}

func TestArchiveBrowsePublishedViewCanCompleteOwnershipHandoffAgainstCloseRace(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "items.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "x"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	view := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	if view.Error != "" {
		t.Fatal(view.Error)
	}
	browser.CloseArchiveBrowseSession(opened.SessionID)
	if _, pending := browser.archiveBrowseClosePending[opened.SessionID]; !pending {
		t.Fatal("close race did not enter pending state")
	}
	if !browser.ReclaimArchiveBrowseSessionForPath(archiveVirtualPath(opened.SessionID, "item.txt")) {
		t.Fatal("published view could not complete its ownership handoff")
	}
	if _, pending := browser.archiveBrowseClosePending[opened.SessionID]; pending {
		t.Fatal("published view handoff left close pending")
	}
	browser.CloseVirtualResultSelection(view.Selection.Token)
	browser.CloseArchiveBrowseSession(opened.SessionID)
}

func TestArchiveBrowseZIPDirectReadersVerifyStoreAndDeflate(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "methods.zip")
	createZipWithMethods(t, archivePath, []zipMethodEntry{
		{name: "stored.txt", method: zip.Store, contents: "stored contents"},
		{name: "deflated.txt", method: zip.Deflate, contents: strings.Repeat("deflated contents ", 64)},
	})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	for name, expected := range map[string]string{
		"stored.txt":   "stored contents",
		"deflated.txt": strings.Repeat("deflated contents ", 64),
	} {
		reader, err := browser.openArchiveEntryReader(archiveVirtualPath(opened.SessionID, name))
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		contents, err := io.ReadAll(reader)
		closeErr := reader.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("read %s: read=%v close=%v", name, err, closeErr)
		}
		if string(contents) != expected {
			t.Fatalf("%s contents = %q", name, contents)
		}
		node, found, err := browser.archiveBrowseSessions[opened.SessionID].Index.lookup(name)
		if err != nil || !found || node.ZipDataOffset <= 0 || node.ZipUncompressedSize != uint64(len(expected)) {
			t.Fatalf("%s locator = %#v found=%v err=%v", name, node, found, err)
		}
		if node.ZipFlags&0x8 == 0 {
			t.Fatalf("%s did not preserve its ZIP data-descriptor flag: %#v", name, node)
		}
	}
}

func TestArchiveBrowseZIPReadersRejectChangedSource(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T, string)
		want   string
	}{
		{name: "same-size replacement", change: func(t *testing.T, target string) {
			replacement := filepath.Join(filepath.Dir(target), "replacement.zip")
			createZipWithMethods(t, replacement, []zipMethodEntry{{name: "item.txt", method: zip.Store, contents: "replacement"}})
			if original, err := os.Stat(target); err != nil {
				t.Fatal(err)
			} else if next, err := os.Stat(replacement); err != nil || next.Size() != original.Size() {
				t.Fatalf("replacement size mismatch: original=%d replacement=%v err=%v", original.Size(), next, err)
			}
			if err := os.Rename(replacement, target); err != nil {
				t.Fatal(err)
			}
		}, want: "identity changed"},
		{name: "append", change: func(t *testing.T, target string) {
			file, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write([]byte{0}); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}, want: "size changed"},
		{name: "truncate", change: func(t *testing.T, target string) {
			info, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(target, info.Size()-1); err != nil {
				t.Fatal(err)
			}
		}, want: "size changed"},
		{name: "modification state", change: func(t *testing.T, target string) {
			info, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			changed := info.ModTime().Add(2 * time.Second)
			if err := os.Chtimes(target, changed, changed); err != nil {
				t.Fatal(err)
			}
		}, want: "modification state changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "source.zip")
			createZipWithMethods(t, archivePath, []zipMethodEntry{{name: "item.txt", method: zip.Store, contents: "replacement"}})
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatal(opened.Error)
			}
			test.change(t, archivePath)
			_, err := browser.openArchiveEntryReader(archiveVirtualPath(opened.SessionID, "item.txt"))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("changed source error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestArchiveBrowseZIPReaderRejectsCRCFailureAndUnsupportedFlags(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "integrity.zip")
	createZipWithMethods(t, archivePath, []zipMethodEntry{{name: "item.txt", method: zip.Store, contents: "integrity payload"}})
	zipReader, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	offset, err := zipReader.File[0].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	if err := zipReader.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(archivePath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte{'X'}, offset); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	entryPath := archiveVirtualPath(opened.SessionID, "item.txt")
	reader, err := browser.openArchiveEntryReader(entryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(reader); err == nil || !strings.Contains(err.Error(), "CRC mismatch") {
		t.Fatalf("CRC failure = %v", err)
	}
	_ = reader.Close()

	session := browser.archiveBrowseSessions[opened.SessionID]
	node, found, err := session.Index.lookup("item.txt")
	if err != nil || !found {
		t.Fatalf("lookup: found=%v err=%v", found, err)
	}
	node.ZipFlags = 1
	if _, err := browser.openArchiveEntryReaderForNode(session, node); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Fatalf("encrypted error = %v", err)
	}
	node.ZipFlags = 0
	node.ZipMethod = 99
	if _, err := browser.openArchiveEntryReaderForNode(session, node); err == nil || !strings.Contains(err.Error(), "unsupported ZIP compression") {
		t.Fatalf("unsupported method error = %v", err)
	}
}

type zipMethodEntry struct {
	name     string
	method   uint16
	contents string
}

func createZipWithMethods(t *testing.T, target string, entries []zipMethodEntry) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, source := range entries {
		header := &zip.FileHeader{Name: source.name, Method: source.method}
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, source.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
