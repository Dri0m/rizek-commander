package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func TestFileSearchAdaptiveResultStorageLifecycle(t *testing.T) {
	t.Run("empty remains memory only", func(t *testing.T) {
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		start := browser.StartFileSearch(defaultFileSearchRequest(t.TempDir()))
		completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
		store, err := browser.virtualResults.Session(start.SearchID)
		if err != nil {
			t.Fatal(err)
		}
		if diagnostics := store.backingDiagnostics(); completed.MatchCount != 0 || diagnostics.Kind != virtualResultBackingMemory || diagnostics.Path != "" || browser.virtualResults.tempRoot != "" {
			t.Fatalf("completed=%+v diagnostics=%+v root=%q", completed, diagnostics, browser.virtualResults.tempRoot)
		}
	})

	t.Run("local promotion preserves feed ownership", func(t *testing.T) {
		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "match.txt"), []byte("match"))
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		forceVirtualResultDisk(browser.virtualResults)
		start := browser.StartFileSearch(defaultFileSearchRequest(root))
		completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
		store, err := browser.virtualResults.Session(start.SearchID)
		if err != nil {
			t.Fatal(err)
		}
		diagnostics := store.backingDiagnostics()
		if completed.MatchCount != 1 || diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
			t.Fatalf("completed=%+v diagnostics=%+v", completed, diagnostics)
		}
		descriptor := store.Descriptor()
		selection, err := browser.virtualResults.CreateSelection(start.SearchID, descriptor.Generation)
		if err != nil {
			t.Fatal(err)
		}
		browser.CloseFileSearch(start.SearchID)
		if _, err := browser.virtualResults.Session(start.SearchID); err != nil {
			t.Fatalf("fed selection did not retain promoted session: %v", err)
		}
		browser.virtualResults.CloseSelection(selection.Token)
		if _, err := browser.virtualResults.Session(start.SearchID); !IsVirtualResultError(err, VirtualResultNotFound) {
			t.Fatalf("closing final owner retained session: %v", err)
		}
	})
}

func TestFileSearchLivePagePauseResumeAndStopDuringPromotion(t *testing.T) {
	root := t.TempDir()
	promotionEntered := make(chan struct{})
	releasePromotion := make(chan struct{})
	afterPromotion := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchWalkOverride: func(ctx context.Context, session *fileSearchSession) error {
			if err := session.addEntry(testFileSearchEntry(root, "first.txt")); err != nil {
				return err
			}
			if err := session.flushPendingEntries(); err != nil {
				return err
			}
			retained := session.resultStore.backingDiagnostics().RetainedBytes
			session.browser.virtualResults.memory.mutex.Lock()
			session.browser.virtualResults.memory.storeLimit = retained + 1
			session.browser.virtualResults.memory.mutex.Unlock()
			session.resultStore.hooks.beforePromotion = func(stage virtualResultPromotionStage) error {
				if stage == virtualResultPromotionImport {
					close(promotionEntered)
					<-releasePromotion
				}
				return nil
			}
			if err := session.addEntry(testFileSearchEntry(root, "second.txt")); err != nil {
				return err
			}
			if err := session.flushPendingEntries(); err != nil {
				return err
			}
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			close(afterPromotion)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	defer browser.Close()
	browser.virtualResults.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	<-promotionEntered
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if !slices.Equal(searchEntryNames(virtualResultPageEntries(page)), []string{"first.txt"}) {
		t.Fatalf("live memory page during promotion=%+v", page)
	}
	if pausing := browser.PauseFileSearch(start.SearchID); pausing.Message != "Pausing search..." {
		t.Fatalf("pause request=%+v", pausing)
	}
	close(releasePromotion)
	paused := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusPaused)
	store, err := browser.virtualResults.Session(start.SearchID)
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
		t.Fatalf("paused=%+v diagnostics=%+v", paused, diagnostics)
	}
	browser.ResumeFileSearch(start.SearchID)
	<-afterPromotion
	stopped := browser.StopFileSearch(start.SearchID)
	if stopped.Status != FileSearchStatusStopped || !stopped.Partial || stopped.MatchCount != 2 {
		t.Fatalf("stopped after promotion=%+v", stopped)
	}
	page = virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if !slices.Equal(searchEntryNames(virtualResultPageEntries(page)), []string{"first.txt", "second.txt"}) {
		t.Fatalf("promoted stopped page=%+v", page)
	}
}

func TestFileSearchAdaptiveStorageFailureMapping(t *testing.T) {
	for _, test := range []struct {
		name       string
		factoryErr error
		admission  bool
		quota      bool
		wantStatus FileSearchStatus
		wantText   string
		wantCount  int64
	}{
		{name: "quota truncates", quota: true, wantStatus: FileSearchStatusCompleted, wantText: "not all results are shown because the temporary result storage quota was exhausted"},
		{name: "admission truncates", admission: true, wantStatus: FileSearchStatusCompleted, wantText: "not all results are shown because the shared temporary result storage budget was exhausted", wantCount: 1},
		{name: "storage fault fails", factoryErr: errors.New("injected storage failure"), wantStatus: FileSearchStatusFailed, wantText: "injected storage failure", wantCount: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				fileSearchWalkOverride: func(_ context.Context, session *fileSearchSession) error {
					if test.quota {
						return session.addEntry(testFileSearchEntry(root, "rejected.txt"))
					}
					if err := session.addEntry(testFileSearchEntry(root, "accepted.txt")); err != nil {
						return err
					}
					if err := session.flushPendingEntries(); err != nil {
						return err
					}
					retained := session.resultStore.backingDiagnostics().RetainedBytes
					session.browser.virtualResults.memory.mutex.Lock()
					session.browser.virtualResults.memory.storeLimit = retained + 1
					session.browser.virtualResults.memory.mutex.Unlock()
					return session.addEntry(testFileSearchEntry(root, "rejected.txt"))
				},
			})
			defer browser.Close()
			browser.virtualResults.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
			if test.quota {
				forceVirtualResultDisk(browser.virtualResults)
				browser.virtualResults.sessionQuota = 1
				browser.virtualResults.processQuota = 2
			} else if test.admission {
				browser.virtualResults.processQuota = 0
			} else {
				browser.virtualResults.factory = failingVirtualResultFactory{err: test.factoryErr}
			}
			start := browser.StartFileSearch(defaultFileSearchRequest(root))
			snapshot := waitForFileSearchStatus(t, browser, start.SearchID, test.wantStatus)
			if snapshot.MatchCount != test.wantCount || !snapshot.Partial || !strings.Contains(snapshot.Message+" "+snapshot.Error, test.wantText) {
				t.Fatalf("mapped snapshot=%+v", snapshot)
			}
			if (test.admission || test.quota) && !snapshot.Truncated {
				t.Fatalf("storage limit snapshot was not truncated: %+v", snapshot)
			}
		})
	}
}

func TestFileSearchPostCompletionPromotionFailuresPreserveResult(t *testing.T) {
	for _, action := range []string{"sort", "freeze"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			mustWriteFile(t, filepath.Join(root, "b.txt"), []byte("b"))
			mustWriteFile(t, filepath.Join(root, "a.txt"), []byte("a"))
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			browser.virtualResults.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
			start := browser.StartFileSearch(defaultFileSearchRequest(root))
			before := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
			store, err := browser.virtualResults.Session(start.SearchID)
			if err != nil {
				t.Fatal(err)
			}
			retained := store.backingDiagnostics().RetainedBytes
			browser.virtualResults.memory.mutex.Lock()
			browser.virtualResults.memory.storeLimit = retained + 1
			browser.virtualResults.memory.mutex.Unlock()
			browser.virtualResults.factory = failingVirtualResultFactory{err: errors.New(action + " promotion failed")}
			if action == "sort" {
				descriptor := virtualResultDescriptorForTest(t, browser, start.SearchID)
				_, sortErr := browser.SortVirtualResult(start.SearchID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
				if !strings.Contains(fmt.Sprint(sortErr), "sort promotion failed") {
					t.Fatalf("sort error=%v", sortErr)
				}
			} else {
				selection, err := browser.virtualResults.CreateSelection(start.SearchID, store.Descriptor().Generation)
				if err != nil {
					t.Fatal(err)
				}
				selection, err = browser.virtualResults.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := browser.virtualResults.FreezeSelection(selection.Token, selection.Version, root, operationSelectionKindCopy); !strings.Contains(fmt.Sprint(err), "freeze promotion failed") {
					t.Fatalf("freeze error=%v", err)
				}
				browser.virtualResults.CloseSelection(selection.Token)
			}
			after := browser.GetFileSearchSnapshot(start.SearchID)
			page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
			if after.Status != FileSearchStatusCompleted || after.MatchCount != before.MatchCount || len(page.Rows) != 2 || store.backingDiagnostics().Kind != virtualResultBackingMemory || store.Descriptor().OrderVersion != 0 {
				t.Fatalf("before=%+v after=%+v page=%+v diagnostics=%+v descriptor=%+v", before, after, page, store.backingDiagnostics(), store.Descriptor())
			}
		})
	}
}

func TestFileSearchLocalTraversalFiltersAndDoesNotFollowSymlinks(t *testing.T) {
	root := t.TempDir()
	oldTime := time.Date(2025, 1, 2, 3, 4, 5, 0, time.Local)
	newTime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.Local)
	mustWriteFile(t, filepath.Join(root, "alpha.TXT"), []byte("12345"))
	mustChtimes(t, filepath.Join(root, "alpha.TXT"), newTime)
	mustWriteFile(t, filepath.Join(root, ".hidden.txt"), []byte("123456789"))
	mustChtimes(t, filepath.Join(root, ".hidden.txt"), oldTime)
	nested := filepath.Join(root, "Nested")
	mustMkdir(t, nested)
	mustWriteFile(t, filepath.Join(nested, "beta.txt"), []byte("123456"))
	mustChtimes(t, filepath.Join(nested, "beta.txt"), newTime)
	mustPolicySymlink(t, nested, filepath.Join(root, "nested-link.txt"))

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	start := browser.StartFileSearch(FileSearchRequest{
		Path:                   root,
		Pattern:                "*.txt",
		MatchMode:              FileSearchMatchWildcard,
		Recursive:              true,
		IncludeFiles:           true,
		IncludeDirectories:     true,
		MinimumSizeBytes:       int64Pointer(5),
		MaximumSizeBytes:       int64Pointer(6),
		ModifiedFromUnixMillis: newTime.UnixMilli(),
		ModifiedToUnixMillis:   newTime.UnixMilli(),
	})
	snapshot := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if snapshot.ScannedDirectories != 2 || snapshot.ScannedFiles != 4 || snapshot.MatchCount != 2 {
		t.Fatalf("unexpected search counters: %#v", snapshot)
	}
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 100)
	if page.TotalCount != 2 || len(page.Rows) != 2 {
		t.Fatalf("unexpected result page: %#v", page)
	}
	pageEntries := virtualResultPageEntries(page)
	if got := searchEntryNames(pageEntries); !slices.Equal(got, []string{"alpha.TXT", "beta.txt"}) {
		t.Fatalf("unexpected filtered results: %#v", got)
	}
	for _, entry := range pageEntries {
		if entry.Path == root || entry.DisplayPath != entry.Path || entry.ParentPath == "" {
			t.Fatalf("unexpected local result metadata: %#v", entry)
		}
	}

	folderStart := browser.StartFileSearch(FileSearchRequest{
		Path:               root,
		Pattern:            "nested",
		MatchMode:          FileSearchMatchRegexp,
		Recursive:          false,
		CaseSensitive:      false,
		IncludeDirectories: true,
		MinimumSizeBytes:   int64Pointer(1_000),
		MaximumSizeBytes:   int64Pointer(2_000),
	})
	folder := waitForFileSearchStatus(t, browser, folderStart.SearchID, FileSearchStatusCompleted)
	if folder.MatchCount != 1 || folder.ScannedDirectories != 1 {
		t.Fatalf("directory filtering or non-recursive traversal failed: %#v", folder)
	}
	entry := virtualResultPageForTest(t, browser, folderStart.SearchID, 0, 10).Rows[0].Entry
	if !entry.IsDir || entry.Kind != string(FileKindDirectory) || entry.Name != "Nested" {
		t.Fatalf("unexpected directory result: %#v", entry)
	}

	sizedStart := browser.StartFileSearch(FileSearchRequest{
		Path:             root,
		Pattern:          "nested-link.txt",
		MatchMode:        FileSearchMatchWildcard,
		Recursive:        false,
		IncludeFiles:     true,
		MinimumSizeBytes: int64Pointer(1),
	})
	sized := waitForFileSearchStatus(t, browser, sizedStart.SearchID, FileSearchStatusCompleted)
	if sized.MatchCount != 0 {
		t.Fatalf("active size bounds admitted a non-regular symlink: %#v", sized)
	}

	hiddenStart := browser.StartFileSearch(FileSearchRequest{
		Path:         root,
		Pattern:      ".hidden.txt",
		MatchMode:    FileSearchMatchWildcard,
		IncludeFiles: true,
	})
	hidden := waitForFileSearchStatus(t, browser, hiddenStart.SearchID, FileSearchStatusCompleted)
	if hidden.MatchCount != 1 || !virtualResultPageForTest(t, browser, hiddenStart.SearchID, 0, 1).Rows[0].Entry.IsHidden {
		t.Fatalf("hidden entries were not included: %#v", hidden)
	}
}

func TestCompileFileSearchMatcherValidationAndCaseBehavior(t *testing.T) {
	tests := []struct {
		name    string
		request FileSearchRequest
		match   string
		want    bool
		errPart string
	}{
		{name: "wildcard case insensitive", request: FileSearchRequest{Pattern: "A[0-9]?.TXT", MatchMode: FileSearchMatchWildcard, IncludeFiles: true}, match: "a7x.txt", want: true},
		{name: "wildcard case sensitive", request: FileSearchRequest{Pattern: "*.TXT", MatchMode: FileSearchMatchWildcard, CaseSensitive: true, IncludeFiles: true}, match: "a.txt", want: false},
		{name: "regexp RE2", request: FileSearchRequest{Pattern: `^report-[0-9]+\.go$`, MatchMode: FileSearchMatchRegexp, IncludeFiles: true}, match: "REPORT-12.GO", want: true},
		{name: "regexp whole basename", request: FileSearchRequest{Pattern: `report`, MatchMode: FileSearchMatchRegexp, IncludeFiles: true}, match: "my-report.txt", want: false},
		{name: "bad wildcard", request: FileSearchRequest{Pattern: "[", MatchMode: FileSearchMatchWildcard, IncludeFiles: true}, errPart: "invalid file search wildcard"},
		{name: "bad regexp", request: FileSearchRequest{Pattern: "(", MatchMode: FileSearchMatchRegexp, IncludeFiles: true}, errPart: "regular expression"},
		{name: "no kinds", request: FileSearchRequest{Pattern: "*", MatchMode: FileSearchMatchWildcard}, errPart: "must include"},
		{name: "bad size range", request: FileSearchRequest{Pattern: "*", MatchMode: FileSearchMatchWildcard, IncludeFiles: true, MinimumSizeBytes: int64Pointer(2), MaximumSizeBytes: int64Pointer(1)}, errPart: "minimum size"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			matcher, err := compileFileSearchMatcher(test.request)
			if test.errPart != "" {
				if err == nil || !strings.Contains(err.Error(), test.errPart) {
					t.Fatalf("expected %q error, got %v", test.errPart, err)
				}
				return
			}
			if err != nil || matcher(test.match) != test.want {
				t.Fatalf("matcher result = %t, %v; want %t", matcher != nil && matcher(test.match), err, test.want)
			}
		})
	}
}

func TestFileSearchMaximumZeroBytesMatchesOnlyEmptyRegularFiles(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "empty.txt"), nil)
	mustWriteFile(t, filepath.Join(root, "nonempty.txt"), []byte("x"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	request := defaultFileSearchRequest(root)
	request.MaximumSizeBytes = int64Pointer(0)
	start := browser.StartFileSearch(request)
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if got := searchEntryNames(virtualResultPageEntries(page)); !slices.Equal(got, []string{"empty.txt"}) {
		t.Fatalf("zero-byte maximum matched unexpected files: %#v", got)
	}
}

func TestFileSearchRejectsDirectoryIdentityReplacementBeforeReadDir(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	victim := filepath.Join(root, "victim")
	moved := filepath.Join(root, "victim-moved")
	replacement := filepath.Join(base, "replacement")
	mustMkdir(t, root)
	mustMkdir(t, victim)
	mustMkdir(t, replacement)
	mustWriteFile(t, filepath.Join(root, "safe.txt"), []byte("safe"))
	mustWriteFile(t, filepath.Join(replacement, "outside.txt"), []byte("outside"))
	replaced := false
	var replacementErr error
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchBeforeReadDir: func(directory string) {
			if directory != victim || replaced {
				return
			}
			replaced = true
			if err := os.Rename(victim, moved); err != nil {
				replacementErr = err
				return
			}
			replacementErr = os.Symlink(replacement, victim)
		},
	})
	defer browser.Close()
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if replacementErr != nil {
		t.Fatalf("replace directory during search: %v", replacementErr)
	}
	if !replaced || completed.WarningCount != 1 || completed.MatchCount != 1 {
		t.Fatalf("identity replacement was not skipped safely: %#v", completed)
	}
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if got := searchEntryNames(virtualResultPageEntries(page)); !slices.Equal(got, []string{"safe.txt"}) {
		t.Fatalf("search traversed the replacement symlink: %#v", got)
	}
}

func TestFileSearchPaginationListingAndConcurrentReaders(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"charlie.txt", "alpha.txt", "bravo.txt"} {
		mustWriteFile(t, filepath.Join(root, name), []byte(name))
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)

	first := virtualResultPageForTest(t, browser, start.SearchID, 0, 2)
	second := virtualResultPageForTest(t, browser, start.SearchID, 2, 2)
	if first.Offset != 0 || first.TotalCount != 3 || len(first.Rows) != 2 || second.Offset != 2 || second.TotalCount != 3 || len(second.Rows) != 1 {
		t.Fatalf("unexpected pagination: first=%#v second=%#v", first, second)
	}
	all := append(append([]FileEntry{}, virtualResultPageEntries(first)...), virtualResultPageEntries(second)...)
	if got := searchEntryNames(all); !slices.Equal(got, []string{"alpha.txt", "bravo.txt", "charlie.txt"}) {
		t.Fatalf("pagination produced gaps or duplicates: %#v", got)
	}

	var readers sync.WaitGroup
	for index := 0; index < 24; index++ {
		readers.Add(1)
		go func(index int) {
			defer readers.Done()
			descriptor := virtualResultDescriptorForTest(t, browser, start.SearchID)
			page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: start.SearchID, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Offset: 0, Limit: virtualResultMaximumPage, Sort: descriptor.Sort})
			if err == nil && len(page.Rows) > 0 {
				page.Rows[0].Entry.Name = "caller mutation"
			}
			direction := string(SortAscending)
			if index%2 == 0 {
				direction = string(SortDescending)
			}
			sorted, sortErr := browser.SortVirtualResult(start.SearchID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: string(SortParentFolder), Direction: direction})
			if sortErr == nil {
				sortedPage, pageErr := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: start.SearchID, ExpectedGeneration: sorted.Generation, ExpectedOrder: sorted.OrderVersion, Offset: 0, Limit: virtualResultMaximumPage, Sort: sorted.Sort})
				if pageErr == nil && len(sortedPage.Rows) > 1 {
					sortedPage.Rows[1].Entry.Name = "listing mutation"
				}
			}
		}(index)
	}
	readers.Wait()
	descriptor, entries := virtualResultEntriesForTest(t, browser, start.SearchID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if descriptor.Persistable || descriptor.ParentPath != root || descriptor.Path != root {
		t.Fatalf("unexpected fed descriptor metadata: %#v", descriptor)
	}
	if got := searchEntryNames(entries); !slices.Equal(got, []string{"alpha.txt", "bravo.txt", "charlie.txt"}) {
		t.Fatalf("caller mutated retained results: %#v", got)
	}
}

func TestFileSearchRejectsUnsupportedAndSandboxEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	file := filepath.Join(root, "file.txt")
	mustWriteFile(t, file, []byte("file"))
	policy := mustSandboxFilesystemPolicy(t, root)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})
	defer browser.Close()

	paths := []struct {
		path string
		want string
	}{
		{path: file, want: "non-symlink directory"},
		{path: outside, want: "sandbox"},
		{path: NetworkRootPath, want: "mounted location"},
		{path: encodeRemotePath("missing", "/"), want: "SFTP"},
		{path: archiveVirtualPath("missing", ""), want: "archives"},
		{path: "rizek://unknown/path", want: "denied"},
	}
	for _, test := range paths {
		start := browser.StartFileSearch(defaultFileSearchRequest(test.path))
		failed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
		if !strings.Contains(failed.Error, test.want) {
			t.Errorf("path %q: expected %q in %#v", test.path, test.want, failed)
		}
	}
}

func TestFileSearchStopPreservesPartialResultsAndCloseRemovesSession(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	cancelObserved := make(chan struct{})
	releaseCleanup := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchWalkOverride: func(ctx context.Context, session *fileSearchSession) error {
			if err := session.addEntry(testFileSearchEntry(root, "partial.txt")); err != nil {
				return err
			}
			if err := session.flushPendingEntries(); err != nil {
				return err
			}
			close(entered)
			<-ctx.Done()
			close(cancelObserved)
			<-releaseCleanup
			return ctx.Err()
		},
	})
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("search walker did not start")
	}
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if len(page.Rows) != 1 || page.Rows[0].Entry.Name != "partial.txt" {
		t.Fatalf("running results were not pageable: %#v", page)
	}
	descriptor := virtualResultDescriptorForTest(t, browser, start.SearchID)
	if _, err := browser.SortVirtualResult(start.SearchID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: "name", Direction: "asc"}); !IsVirtualResultError(err, VirtualResultStaleOrder) {
		t.Fatalf("running search allowed sorting: %v", err)
	}
	stopResult := make(chan FileSearchSnapshot, 1)
	go func() { stopResult <- browser.StopFileSearch(start.SearchID) }()
	select {
	case <-cancelObserved:
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel the search walker")
	}
	stopping := browser.GetFileSearchSnapshot(start.SearchID)
	if stopping.Status != FileSearchStatusStopping || !stopping.Partial {
		t.Fatalf("search did not expose stopping semantics during cleanup: %#v", stopping)
	}
	select {
	case stopped := <-stopResult:
		t.Fatalf("StopFileSearch returned before cleanup: %#v", stopped)
	case <-time.After(30 * time.Millisecond):
	}
	close(releaseCleanup)
	var stopped FileSearchSnapshot
	select {
	case stopped = <-stopResult:
	case <-time.After(time.Second):
		t.Fatal("StopFileSearch did not return after cleanup")
	}
	if stopped.Status != FileSearchStatusStopped || !stopped.Partial || stopped.MatchCount != 1 {
		t.Fatalf("unexpected stopped snapshot: %#v", stopped)
	}
	_, entries := virtualResultEntriesForTest(t, browser, start.SearchID, VirtualResultSort{Column: "name", Direction: "asc"})
	if got := searchEntryNames(entries); !slices.Equal(got, []string{"partial.txt"}) {
		t.Fatalf("stopped results were not feedable: %#v", entries)
	}
	browser.CloseFileSearch(start.SearchID)
	if missing := browser.GetFileSearchSnapshot(start.SearchID); missing.Error != "file search not found" {
		t.Fatalf("closed session remained registered: %#v", missing)
	}
	_ = browser.Close()
}

func TestFileSearchPauseResumeAndStopAtSafeCheckpoint(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	releaseCheckpoint := make(chan struct{})
	progressed := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchWalkOverride: func(ctx context.Context, session *fileSearchSession) error {
			close(entered)
			<-releaseCheckpoint
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			close(progressed)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	defer browser.Close()

	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	<-entered
	pausing := browser.PauseFileSearch(start.SearchID)
	if pausing.Status != FileSearchStatusRunning || pausing.Message != "Pausing search..." {
		t.Fatalf("unexpected pause request snapshot: %#v", pausing)
	}
	close(releaseCheckpoint)
	paused := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusPaused)
	if paused.Message != "Search paused" {
		t.Fatalf("unexpected paused snapshot: %#v", paused)
	}
	select {
	case <-progressed:
		t.Fatal("search progressed through an acknowledged pause")
	default:
	}

	resumed := browser.ResumeFileSearch(start.SearchID)
	if resumed.Status != FileSearchStatusRunning || resumed.Message != "Searching files..." {
		t.Fatalf("unexpected resume snapshot: %#v", resumed)
	}
	select {
	case <-progressed:
	case <-time.After(time.Second):
		t.Fatal("resume did not release the paused search")
	}
	stopped := browser.StopFileSearch(start.SearchID)
	if stopped.Status != FileSearchStatusStopped {
		t.Fatalf("unexpected stopped snapshot: %#v", stopped)
	}
}

func TestFileSearchPauseDoesNotReplacePromptOwnedState(t *testing.T) {
	session := newFileSearchSession("search-prompt", defaultFileSearchRequest(t.TempDir()), &Browser{})
	session.status = FileSearchStatusWaitingError
	session.prompt = &FileSearchErrorPrompt{PromptID: "prompt-1"}
	session.message = "Needs attention"

	session.pause()
	snapshot := session.snapshot()
	if snapshot.Status != FileSearchStatusWaitingError || snapshot.Message != "Needs attention" {
		t.Fatalf("pause replaced prompt-owned state: %#v", snapshot)
	}
}

func TestFileSearchPauseAtLocalReadBoundaryWakesForStopAndShutdown(t *testing.T) {
	for _, test := range []struct {
		name     string
		closeAll bool
	}{
		{name: "stop while paused"},
		{name: "shutdown while paused", closeAll: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			mustWriteFile(t, filepath.Join(root, "match.txt"), []byte("match"))
			readEntered := make(chan struct{})
			releaseRead := make(chan struct{})
			var once sync.Once
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				fileSearchBeforeReadDir: func(string) {
					once.Do(func() {
						close(readEntered)
						<-releaseRead
					})
				},
			})
			defer browser.Close()
			start := browser.StartFileSearch(defaultFileSearchRequest(root))
			<-readEntered
			pausing := browser.PauseFileSearch(start.SearchID)
			if pausing.Message != "Pausing search..." {
				t.Fatalf("pause request = %#v", pausing)
			}
			// Pause is acknowledged only after the blocked filesystem call returns.
			if snapshot := browser.GetFileSearchSnapshot(start.SearchID); snapshot.Status == FileSearchStatusPaused {
				t.Fatalf("search claimed an immediate pause during a blocked read: %#v", snapshot)
			}
			close(releaseRead)
			waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusPaused)
			if test.closeAll {
				done := make(chan struct{})
				go func() {
					browser.CloseAllFileSearches()
					close(done)
				}()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("search shutdown did not wake the paused worker")
				}
				if _, err := browser.virtualResults.Session(start.SearchID); !IsVirtualResultError(err, VirtualResultNotFound) {
					t.Fatalf("shutdown retained paused result session: %v", err)
				}
				return
			}
			stopped := browser.StopFileSearch(start.SearchID)
			if stopped.Status != FileSearchStatusStopped {
				t.Fatalf("stop did not wake paused search: %#v", stopped)
			}
		})
	}
}

func TestFileSearchSettlementFailureBecomesTerminalFailure(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchWalkOverride: func(context.Context, *fileSearchSession) error {
			close(entered)
			<-release
			return nil
		},
	})
	defer browser.Close()
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	<-entered
	session := browser.fileSearchSession(start.SearchID)
	if session == nil || session.resultStore == nil {
		t.Fatal("search result store is unavailable")
	}
	session.resultStore.hooks.beforeSettlement = func() error { return syscall.ENOSPC }
	close(release)
	failed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
	if !failed.Partial || !strings.Contains(failed.Error, "no space") {
		t.Fatalf("settlement failure snapshot = %#v", failed)
	}
}

func TestFileSearchTruncatesAtEntryAndMemoryLimits(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		name   string
		limits fileSearchLimits
	}{
		{name: "match count", limits: fileSearchLimits{MaxMatches: 2}},
		{name: "memory", limits: fileSearchLimits{MaxEstimatedBytes: 3_500}},
	} {
		t.Run(test.name, func(t *testing.T) {
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:    NewNormalFilesystemPolicy(),
				fileSearchLimits: test.limits,
				fileSearchWalkOverride: func(_ context.Context, session *fileSearchSession) error {
					for index := 0; index < 10; index++ {
						if err := session.addEntry(testFileSearchEntry(root, fmt.Sprintf("result-%d.txt", index))); err != nil {
							return err
						}
					}
					return nil
				},
			})
			defer browser.Close()
			start := browser.StartFileSearch(defaultFileSearchRequest(root))
			completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
			if !completed.Partial || !completed.Truncated || completed.MatchCount == 0 || completed.MatchCount >= 10 {
				t.Fatalf("limit did not produce usable truncated results: %#v", completed)
			}
			if test.name == "match count" && completed.MatchCount != 2 {
				t.Fatalf("match ceiling did not retain its inclusive bound: %#v", completed)
			}
			descriptor, entries := virtualResultEntriesForTest(t, browser, start.SearchID, VirtualResultSort{Column: "name", Direction: "asc"})
			if !descriptor.Partial || !descriptor.Truncated || uint64(len(entries)) != descriptor.TotalCount {
				t.Fatalf("truncated results were not pageable: descriptor=%#v entries=%#v", descriptor, entries)
			}
		})
	}
}

func TestFileSearchPublishesDiskBackedDescriptorAndBoundedPages(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchWalkOverride: func(_ context.Context, session *fileSearchSession) error {
			for index := 0; index < 600; index++ {
				if err := session.addEntry(testFileSearchEntry(root, fmt.Sprintf("result-%03d.txt", index))); err != nil {
					return err
				}
			}
			return nil
		},
	})
	defer browser.Close()

	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if completed.MatchCount != 600 {
		t.Fatalf("unexpected published match count: %#v", completed)
	}
	descriptor, err := browser.GetVirtualResultDescriptor(start.SearchID)
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.TotalCount != 600 || descriptor.Generation == "" || descriptor.Partial || descriptor.ParentPath != root || descriptor.Persistable {
		t.Fatalf("unexpected result descriptor: %#v", descriptor)
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: start.SearchID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Limit: 1_000, Sort: descriptor.Sort,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != virtualResultMaximumPage || page.Rows[0].RowID != 1 || page.Rows[0].Entry.Name != "result-000.txt" {
		t.Fatalf("unexpected bounded append-order page: first=%#v rows=%d", page.Rows[0], len(page.Rows))
	}
}

func TestFileSearchWarningsAreBoundedAndBrowserCloseWaitsForCleanup(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    NewNormalFilesystemPolicy(),
		fileSearchLimits: fileSearchLimits{MaxWarnings: 3},
		fileSearchWalkOverride: func(ctx context.Context, session *fileSearchSession) error {
			for index := 0; index < 7; index++ {
				session.addWarning(filepath.Join(root, fmt.Sprintf("blocked-%d", index)), os.ErrPermission)
			}
			close(entered)
			<-ctx.Done()
			<-release
			return ctx.Err()
		},
	})
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("search walker did not start")
	}
	snapshot := browser.GetFileSearchSnapshot(start.SearchID)
	if snapshot.WarningCount != 7 || len(snapshot.Warnings) != 3 {
		t.Fatalf("warnings were not independently bounded: %#v", snapshot)
	}
	closed := make(chan error, 1)
	go func() { closed <- browser.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("Browser.Close returned before search cleanup: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Browser.Close: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Browser.Close did not finish after search cleanup")
	}
	rejected := browser.StartFileSearch(defaultFileSearchRequest(root))
	if rejected.Status != FileSearchStatusFailed || rejected.Error != "browser is closing" {
		t.Fatalf("search start after browser close was not rejected: %#v", rejected)
	}
}

func TestFileSearchUnreadableDescendantsContinueAndUnreadableRootFails(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "safe.txt"), []byte("safe"))
	blocked := make([]string, 0, 5)
	for index := 0; index < 5; index++ {
		directory := filepath.Join(root, fmt.Sprintf("blocked-%d", index))
		mustMkdir(t, directory)
		mustWriteFile(t, filepath.Join(directory, "hidden.txt"), []byte("hidden"))
		if err := os.Chmod(directory, 0); err != nil {
			t.Fatalf("chmod unreadable descendant: %v", err)
		}
		blocked = append(blocked, directory)
	}
	defer func() {
		for _, directory := range blocked {
			_ = os.Chmod(directory, 0o755)
		}
	}()
	if _, err := os.ReadDir(blocked[0]); err == nil {
		t.Skip("host permissions do not make mode-000 directories unreadable")
	}

	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    NewNormalFilesystemPolicy(),
		fileSearchLimits: fileSearchLimits{MaxWarnings: 3},
	})
	defer browser.Close()
	start := browser.StartFileSearch(defaultFileSearchRequest(root))
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if completed.WarningCount != 5 || len(completed.Warnings) != 3 || completed.MatchCount != 1 {
		t.Fatalf("unreadable descendants did not continue with bounded warnings: %#v", completed)
	}

	unreadableRoot := filepath.Join(t.TempDir(), "root")
	mustMkdir(t, unreadableRoot)
	if err := os.Chmod(unreadableRoot, 0); err != nil {
		t.Fatalf("chmod unreadable root: %v", err)
	}
	defer os.Chmod(unreadableRoot, 0o755) //nolint:errcheck -- test cleanup best effort
	failedStart := browser.StartFileSearch(defaultFileSearchRequest(unreadableRoot))
	failed := waitForFileSearchStatus(t, browser, failedStart.SearchID, FileSearchStatusFailed)
	if failed.Error == "" || failed.WarningCount != 0 {
		t.Fatalf("unreadable root was not fatal: %#v", failed)
	}
}

func TestFileSearchCloseAndCloseAllWaitForCleanup(t *testing.T) {
	for _, test := range []struct {
		name     string
		closeAll bool
	}{
		{name: "close session"},
		{name: "close all", closeAll: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			entered := make(chan struct{})
			cancelObserved := make(chan struct{})
			release := make(chan struct{})
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				fileSearchWalkOverride: func(ctx context.Context, _ *fileSearchSession) error {
					close(entered)
					<-ctx.Done()
					close(cancelObserved)
					<-release
					return ctx.Err()
				},
			})
			defer browser.Close()
			start := browser.StartFileSearch(defaultFileSearchRequest(root))
			<-entered
			closed := make(chan struct{})
			go func() {
				if test.closeAll {
					browser.CloseAllFileSearches()
				} else {
					browser.CloseFileSearch(start.SearchID)
				}
				close(closed)
			}()
			select {
			case <-cancelObserved:
			case <-time.After(time.Second):
				t.Fatal("close did not cancel the worker")
			}
			select {
			case <-closed:
				t.Fatal("close returned before worker cleanup")
			case <-time.After(30 * time.Millisecond):
			}
			close(release)
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("close did not return after worker cleanup")
			}
			if snapshot := browser.GetFileSearchSnapshot(start.SearchID); snapshot.Error != "file search not found" {
				t.Fatalf("closed session remained registered: %#v", snapshot)
			}
			if test.closeAll {
				rejected := browser.StartFileSearch(defaultFileSearchRequest(root))
				if rejected.Status != FileSearchStatusFailed || rejected.Error != "browser is closing" {
					t.Fatalf("CloseAll did not reject new sessions: %#v", rejected)
				}
			}
		})
	}
}

func defaultFileSearchRequest(path string) FileSearchRequest {
	return FileSearchRequest{
		Path:               path,
		Pattern:            "*",
		MatchMode:          FileSearchMatchWildcard,
		Recursive:          true,
		IncludeFiles:       true,
		CaseSensitive:      false,
		IncludeDirectories: false,
	}
}

func TestFileSearchRemoteTraversalUsesCanonicalActionsAndFriendlyDisplayPaths(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "docs", "beta.txt"), []byte("beta"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	forceVirtualResultDisk(browser.virtualResults)
	session := browser.registerRemoteSession(SFTPProfile{ID: "profile", Name: "Test SFTP", Host: "host.invalid", Username: "user", Port: 22, AuthMethod: SFTPAuthPassword}, "/", localRemoteFS{root: root})

	start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(session.info.SessionID, "/")))
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if completed.LocationKind != string(LocationKindRemote) || completed.DisplayPath != "Test SFTP:/" || completed.SourceState != FileSearchSourceAvailable || completed.ScanEntriesPerSecond <= 0 {
		t.Fatalf("unexpected remote search metadata: %#v", completed)
	}
	if store, err := browser.virtualResults.Session(start.SearchID); err != nil {
		t.Fatal(err)
	} else if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
		t.Fatalf("remote search did not promote once: %+v", diagnostics)
	}
	descriptor, entries := virtualResultEntriesForTest(t, browser, start.SearchID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if got := searchEntryNames(entries); !slices.Equal(got, []string{"alpha.txt", "beta.txt"}) {
		t.Fatalf("unexpected remote results: %#v", got)
	}
	for _, entry := range entries {
		if !IsRemotePath(entry.Path) || entry.LocationKind != string(LocationKindRemote) || strings.Contains(entry.DisplayPath, "user@") || strings.Contains(entry.DisplayPath, "host.invalid") {
			t.Fatalf("remote result leaked or lost path metadata: %#v", entry)
		}
	}
	if descriptor.LocationKind != string(LocationKindRemote) || descriptor.Path != completed.Path || descriptor.DisplayPath != "Test SFTP:/" || descriptor.Persistable {
		t.Fatalf("unexpected remote fed descriptor: %#v", descriptor)
	}
	firstRate := completed.ScanEntriesPerSecond
	time.Sleep(20 * time.Millisecond)
	if laterRate := browser.GetFileSearchSnapshot(start.SearchID).ScanEntriesPerSecond; laterRate != firstRate {
		t.Fatalf("terminal remote scan rate decayed: first=%f later=%f", firstRate, laterRate)
	}
}

func TestFileSearchRollingEntryRateUsesBoundedRecentWindow(t *testing.T) {
	base := time.Unix(10_000, 0)
	session := &fileSearchSession{startedAt: base}
	session.recordScannedEntryLocked(base.Add(100 * time.Millisecond))
	session.recordScannedEntryLocked(base.Add(1500 * time.Millisecond))
	if rate := session.scanEntriesPerSecondLocked(base.Add(2 * time.Second)); rate != 1 {
		t.Fatalf("unexpected full-window rate: %f", rate)
	}
	if rate := session.scanEntriesPerSecondLocked(base.Add(3 * time.Second)); rate != .5 {
		t.Fatalf("unexpected aged-window rate: %f", rate)
	}
	if rate := session.scanEntriesPerSecondLocked(base.Add(4 * time.Second)); rate != 0 {
		t.Fatalf("expired samples remained in rolling rate: %f", rate)
	}
}

func TestFileSearchProviderFiltersMatchRemoteAndArchiveMetadata(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "Alpha.TXT"), []byte("12345"))
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "docs", "nested.txt"), []byte("12345"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	forceVirtualResultDisk(browser.virtualResults)
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root})
	archivePath := filepath.Join(root, "filters.zip")
	createZip(t, archivePath, map[string]string{"Alpha.TXT": "12345", "docs/nested.txt": "12345"})
	archive := browser.OpenArchiveBrowseSession(archivePath)
	minimum, maximum := int64(5), int64(5)
	for _, test := range []struct {
		name string
		path string
	}{
		{name: "remote", path: encodeRemotePath(remote.info.SessionID, "/")},
		{name: "archive", path: archive.Path},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := defaultFileSearchRequest(test.path)
			request.Pattern = `(?:alpha\.txt|docs)`
			request.MatchMode = FileSearchMatchRegexp
			request.Recursive = false
			request.IncludeDirectories = true
			request.MinimumSizeBytes = &minimum
			request.MaximumSizeBytes = &maximum
			completed := waitForFileSearchStatus(t, browser, browser.StartFileSearch(request).SearchID, FileSearchStatusCompleted)
			if store, err := browser.virtualResults.Session(completed.SearchID); err != nil {
				t.Fatal(err)
			} else if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 {
				t.Fatalf("%s search did not promote once: %+v", test.name, diagnostics)
			}
			page := virtualResultPageForTest(t, browser, completed.SearchID, 0, 10)
			if got := searchEntryNames(virtualResultPageEntries(page)); !slices.Equal(got, []string{"Alpha.TXT", "docs"}) {
				t.Fatalf("provider filters diverged: %#v", got)
			}
		})
	}
}

func TestFileSearchRemoteReconnectRetriesExactDirectoryAndRejectsStaleAnswer(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	dialer := &scriptedRemoteDialer{root: root, failReadDirErr: fmt.Errorf("read sftp://tester:secret@example.test/home: %w", sftp.ErrSSHFxConnectionLost)}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect: %#v", connect)
	}
	start := browser.StartFileSearch(defaultFileSearchRequest(connect.Path))
	waiting := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusWaitingError)
	if waiting.Prompt == nil || waiting.Prompt.Reconnect == nil || waiting.Prompt.Category != OperationFailureCategorySFTP || waiting.Prompt.Code != OperationFailureCodeSFTPConnectionLost || strings.Contains(waiting.Prompt.Message, "secret") || strings.Contains(waiting.Prompt.TechnicalDetail, "secret") {
		t.Fatalf("unexpected or unredacted reconnect prompt: %#v", waiting)
	}
	result := browser.ReconnectSFTPOperation(context.Background(), SFTPReconnectOperationRequest{OperationKind: "file-search", OperationID: start.SearchID, PromptID: waiting.Prompt.PromptID}, SFTPSecrets{Password: "secret"})
	if result.Error != "" || result.FileSearchSnapshot == nil {
		t.Fatalf("search reconnect failed: %#v", result)
	}
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if completed.MatchCount != 1 || dialer.dials != 2 {
		t.Fatalf("reconnected search did not resume exact directory: dials=%d snapshot=%#v", dialer.dials, completed)
	}
	stale := browser.AnswerFileSearchError(start.SearchID, waiting.Prompt.PromptID, string(OperationPromptActionSkip))
	if stale.Status != FileSearchStatusCompleted || stale.MatchCount != 1 {
		t.Fatalf("stale prompt answer mutated completed search: %#v", stale)
	}
}

type failingLstatFileSearchRemoteFS struct {
	localRemoteFS
	mutex      sync.Mutex
	lstatCalls int
	failPath   string
	failCount  int
}

func (fsys *failingLstatFileSearchRemoteFS) Lstat(ctx context.Context, remotePath string) (os.FileInfo, error) {
	fsys.mutex.Lock()
	fsys.lstatCalls++
	shouldFail := fsys.failPath == "" || fsys.failPath == remotePath
	if shouldFail && fsys.failCount != 0 {
		if fsys.failCount > 0 {
			fsys.failCount--
		}
		fsys.mutex.Unlock()
		return nil, fmt.Errorf("lstat sftp://tester:secret@example.test%s: %w", remotePath, sftp.ErrSSHFxConnectionLost)
	}
	fsys.mutex.Unlock()
	return fsys.localRemoteFS.Lstat(ctx, remotePath)
}

func (fsys *failingLstatFileSearchRemoteFS) calls() int {
	fsys.mutex.Lock()
	defer fsys.mutex.Unlock()
	return fsys.lstatCalls
}

func TestFileSearchRemoteRetryUsesFreshPromptAndCancelStops(t *testing.T) {
	remoteFS := &failingLstatFileSearchRemoteFS{localRemoteFS: localRemoteFS{root: t.TempDir()}, failCount: -1}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(remote.info.SessionID, "/")))
	first := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusWaitingError)
	browser.AnswerFileSearchError(start.SearchID, first.Prompt.PromptID, string(OperationPromptActionRetry))
	second := waitForFileSearchPromptID(t, browser, start.SearchID, first.Prompt.PromptID)
	if second.Prompt.PromptID == first.Prompt.PromptID || strings.Contains(second.Prompt.Message, "secret") {
		t.Fatalf("retry did not create a fresh redacted prompt: %#v", second)
	}
	browser.AnswerFileSearchError(start.SearchID, second.Prompt.PromptID, string(OperationPromptActionCancel))
	if stopped := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusStopped); !stopped.Partial {
		t.Fatalf("cancel did not stop with partial state: %#v", stopped)
	}
}

func TestFileSearchStopAfterReconnectPromptConsumptionDoesNotRetryRemoteCall(t *testing.T) {
	remoteFS := &failingLstatFileSearchRemoteFS{localRemoteFS: localRemoteFS{root: t.TempDir()}, failCount: -1}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(remote.info.SessionID, "/")))
	waiting := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusWaitingError)
	search := browser.fileSearchSession(start.SearchID)
	_, action, ok := search.consumeReconnectPrompt(waiting.Prompt.PromptID)
	if !ok {
		t.Fatal("failed to claim reconnect prompt")
	}
	search.stop()
	action <- OperationPromptActionReconnectRetry
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusStopped)
	if calls := remoteFS.calls(); calls != 1 {
		t.Fatalf("remote retry ran after cancellation: calls=%d", calls)
	}
}

func TestFileSearchRemoteDescendantSkipContinuesLaterLocations(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "docs", "hidden.txt"), []byte("hidden"))
	remoteFS := &failingLstatFileSearchRemoteFS{localRemoteFS: localRemoteFS{root: root}, failPath: "/docs", failCount: -1}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(remote.info.SessionID, "/")))
	waiting := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusWaitingError)
	browser.AnswerFileSearchError(start.SearchID, waiting.Prompt.PromptID, string(OperationPromptActionSkip))
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if got := searchEntryNames(virtualResultPageEntries(virtualResultPageForTest(t, browser, completed.SearchID, 0, 10))); !slices.Equal(got, []string{"alpha.txt"}) {
		t.Fatalf("descendant skip stopped or leaked skipped entries: %#v", got)
	}
}

type partialReadDirFileSearchRemoteFS struct {
	localRemoteFS
	mutex    sync.Mutex
	failPath string
	failed   bool
}

func (fsys *partialReadDirFileSearchRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]os.FileInfo, error) {
	entries, err := fsys.localRemoteFS.ReadDir(ctx, remotePath)
	if err != nil {
		return nil, err
	}
	fsys.mutex.Lock()
	defer fsys.mutex.Unlock()
	if remotePath == fsys.failPath && !fsys.failed {
		fsys.failed = true
		return entries, fmt.Errorf("read sftp://tester:secret@example.test%s: %w", remotePath, sftp.ErrSSHFxConnectionLost)
	}
	return entries, nil
}

func TestFileSearchRemoteNeverAdoptsPartialReadDirOutput(t *testing.T) {
	for _, action := range []OperationPromptActionID{OperationPromptActionRetry, OperationPromptActionSkip} {
		t.Run(string(action), func(t *testing.T) {
			root := t.TempDir()
			mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
			mustMkdir(t, filepath.Join(root, "docs"))
			mustWriteFile(t, filepath.Join(root, "docs", "beta.txt"), []byte("beta"))
			remoteFS := &partialReadDirFileSearchRemoteFS{localRemoteFS: localRemoteFS{root: root}, failPath: "/docs"}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
			start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(remote.info.SessionID, "/")))
			waiting := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusWaitingError)
			browser.AnswerFileSearchError(start.SearchID, waiting.Prompt.PromptID, string(action))
			completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
			got := searchEntryNames(virtualResultPageEntries(virtualResultPageForTest(t, browser, completed.SearchID, 0, 10)))
			want := []string{"alpha.txt"}
			if action == OperationPromptActionRetry {
				want = []string{"alpha.txt", "beta.txt"}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("partial provider rows leaked or duplicated: got=%#v want=%#v", got, want)
			}
		})
	}
}

type blockingFileSearchRemoteFS struct {
	localRemoteFS
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (fsys *blockingFileSearchRemoteFS) ReadDir(context.Context, string) ([]os.FileInfo, error) {
	fsys.once.Do(func() { close(fsys.started) })
	<-fsys.release
	return nil, errors.New("remote transport closed")
}

func (fsys *blockingFileSearchRemoteFS) Close() error {
	select {
	case <-fsys.release:
	default:
		close(fsys.release)
	}
	return nil
}

func TestDisconnectSFTPSessionInterruptsBlockedSearchAndMarksResultsUnavailable(t *testing.T) {
	root := t.TempDir()
	remoteFS := &blockingFileSearchRemoteFS{localRemoteFS: localRemoteFS{root: root}, started: make(chan struct{}), release: make(chan struct{})}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	session := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(session.info.SessionID, "/")))
	select {
	case <-remoteFS.started:
	case <-time.After(time.Second):
		t.Fatal("search did not enter blocked remote read")
	}
	disconnected := make(chan SFTPDisconnectResult, 1)
	go func() { disconnected <- browser.DisconnectSFTPSession(session.info.SessionID) }()
	select {
	case result := <-disconnected:
		if result.Error != "" {
			t.Fatalf("disconnect: %#v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect did not interrupt blocked remote search")
	}
	stopped := browser.GetFileSearchSnapshot(start.SearchID)
	if stopped.Status != FileSearchStatusStopped || stopped.SourceState != FileSearchSourceUnavailable || !stopped.Partial {
		t.Fatalf("unexpected disconnected search state: %#v", stopped)
	}
}

type closeErrorFileSearchRemoteFS struct{ localRemoteFS }

func (fsys closeErrorFileSearchRemoteFS) Close() error {
	return errors.New("close sftp://tester:secret@example.test/home: transport failed")
}

func TestDisconnectSFTPSessionCloseErrorIsRedactedCleanupWarningAfterLogicalDisconnect(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", closeErrorFileSearchRemoteFS{localRemoteFS{root: t.TempDir()}})
	result := browser.DisconnectSFTPSession(remote.info.SessionID)
	if result.Error != "" || result.Warning == "" || strings.Contains(result.Warning, "secret") || strings.Contains(result.Warning, "tester@") {
		t.Fatalf("disconnect cleanup warning was not successful and redacted: %#v", result)
	}
	if _, ok := browser.remoteSession(remote.info.SessionID); ok {
		t.Fatal("logically disconnected session remained registered after close warning")
	}
}

func TestPreparingFileSearchesParticipateInProviderDisconnectAndMountRemoval(t *testing.T) {
	t.Run("remote disconnect", func(t *testing.T) {
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: t.TempDir()})
		search := registerPreparingFileSearch(t, browser, defaultFileSearchRequest(encodeRemotePath(remote.info.SessionID, "/")))
		browser.DisconnectSFTPSession(remote.info.SessionID)
		snapshot := search.snapshot()
		if snapshot.Status != FileSearchStatusStopped || snapshot.SourceState != FileSearchSourceUnavailable {
			t.Fatalf("preparing remote search escaped disconnect: %#v", snapshot)
		}
	})

	for _, test := range []struct {
		name   string
		remove func(*Browser, string)
	}{
		{name: "eject", remove: func(browser *Browser, mount string) { browser.EjectVolume(mount) }},
		{name: "disappearance", remove: func(browser *Browser, mount string) {
			browser.volumeChangeEvent(VolumeChange{Reason: VolumeChangeReasonDisappeared, MountPath: mount})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			mount := t.TempDir()
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), mountService: &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: mount, kind: mountKindSMB}})}, VolumeEject: func(context.Context, string) error { return nil }})
			defer browser.Close()
			request := defaultFileSearchRequest(mount)
			request.ExpectedMountPath = mount
			search := registerPreparingFileSearch(t, browser, request)
			test.remove(browser, mount)
			select {
			case <-search.done:
			case <-time.After(time.Second):
				t.Fatal("provider removal did not stop preparing search")
			}
			snapshot := search.snapshot()
			if snapshot.Status != FileSearchStatusStopped || snapshot.SourceState != FileSearchSourceUnavailable {
				t.Fatalf("preparing mounted search escaped provider removal: %#v", snapshot)
			}
		})
	}
}

func TestFileSearchArchiveSubtreePinsSessionUntilSearchClose(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{"docs/alpha.txt": "alpha", "docs/nested/beta.txt": "beta", "outside.txt": "outside"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "docs")

	start := browser.StartFileSearch(defaultFileSearchRequest(docs.Path))
	browser.CloseArchiveBrowseSession(opened.SessionID)
	completed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if completed.LocationKind != string(LocationKindArchive) || !strings.Contains(completed.DisplayPath, "docs") {
		t.Fatalf("unexpected archive search metadata: %#v", completed)
	}
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if got := searchEntryNames(virtualResultPageEntries(page)); !slices.Equal(got, []string{"alpha.txt", "beta.txt"}) {
		t.Fatalf("archive subtree escaped or omitted entries: %#v", got)
	}
	if browser.archiveBrowseSessions[opened.SessionID] == nil || browser.archiveBrowseSessionPins[opened.SessionID] != 1 {
		t.Fatalf("archive session was not retained by completed search: sessions=%#v pins=%#v", browser.archiveBrowseSessions, browser.archiveBrowseSessionPins)
	}
	browser.CloseFileSearch(start.SearchID)
	if browser.archiveBrowseSessions[opened.SessionID] != nil || browser.archiveBrowseSessionPins[opened.SessionID] != 0 {
		t.Fatalf("archive pin/deferred close was not balanced")
	}
}

func TestFileSearchRawArchiveRequiresIndexedBrowseSession(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{"alpha.txt": "alpha"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	failed := waitForFileSearchStatus(t, browser, browser.StartFileSearch(defaultFileSearchRequest(archivePath)).SearchID, FileSearchStatusFailed)
	if !strings.Contains(failed.Error, "browsing the archive") || !strings.Contains(failed.Error, "indexing") {
		t.Fatalf("raw archive did not explain indexing requirement: %#v", failed)
	}
}

func TestCloseAllFileSearchesReleasesDeferredArchivePins(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{"alpha.txt": "alpha"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	start := browser.StartFileSearch(defaultFileSearchRequest(opened.Path))
	browser.CloseArchiveBrowseSession(opened.SessionID)
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	resultStore, err := browser.virtualResults.Session(start.SearchID)
	if err != nil {
		t.Fatal(err)
	}
	resultPath := resultStore.path
	browser.CloseAllFileSearches()
	if browser.archiveBrowseSessions[opened.SessionID] != nil || len(browser.archiveBrowseSessionPins) != 0 {
		t.Fatalf("search shutdown leaked deferred archive ownership: sessions=%#v pins=%#v", browser.archiveBrowseSessions, browser.archiveBrowseSessionPins)
	}
	if _, err := browser.virtualResults.Session(start.SearchID); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("search shutdown retained result session: %v", err)
	}
	if _, exists := browser.virtualResults.reservations[start.SearchID]; exists {
		t.Fatal("search shutdown retained result-store admission")
	}
	if _, err := os.Stat(resultPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("search shutdown retained result database: %v", err)
	}
}

func TestFileSearchArchiveCloseRejectsReclaimAndClosesAfterSearch(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{"docs/alpha.txt": "alpha"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	start := browser.StartFileSearch(defaultFileSearchRequest(opened.Path))
	browser.CloseArchiveBrowseSession(opened.SessionID)
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if browser.ReclaimArchiveBrowseSessionForPath(opened.Path) {
		t.Fatal("close-pending archive session was reclaimed")
	}
	browser.CloseFileSearch(start.SearchID)
	if browser.archiveBrowseSessions[opened.SessionID] != nil {
		t.Fatal("archive session remained after the final search owner released")
	}
}

func TestFileSearchNestedArchivePinsDirectAndAncestorSessions(t *testing.T) {
	root := t.TempDir()
	innerPath := filepath.Join(root, "inner.zip")
	createZip(t, innerPath, map[string]string{"inside.txt": "inside"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"nested/inner.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	nestedDir := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "nested")
	innerEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, nestedDir.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inner.zip")
	index := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: innerEntry.Path})
	inner := waitForArchiveBrowseIndexStatus(t, browser, index.OperationID, FileOperationStatusCompleted)
	stagedPath := browser.archiveBrowseSessions[inner.SessionID].Staged.path
	start := browser.StartFileSearch(defaultFileSearchRequest(inner.Path))
	browser.CloseArchiveBrowseSession(outer.SessionID)
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	if browser.archiveBrowseSessionPins[outer.SessionID] != 1 || browser.archiveBrowseSessionPins[inner.SessionID] != 1 {
		t.Fatalf("nested archive search did not pin full ancestor chain: %#v", browser.archiveBrowseSessionPins)
	}
	browser.CloseFileSearch(start.SearchID)
	if browser.archiveBrowseSessions[outer.SessionID] != nil || browser.archiveBrowseSessions[inner.SessionID] != nil || len(browser.archiveBrowseSessionPins) != 0 {
		t.Fatalf("nested archive pin release did not process deferred parent close")
	}
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nested archive search release retained staged file: %v", err)
	}
}

func TestFileSearchExpectedMountLossAfterReadNeverAdoptsReturnedEntries(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "underlying-sentinel.txt"), []byte("must not leak"))
	mounts := &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		mountService:  mounts,
		fileSearchAfterReadDir: func(string) {
			mounts.snapshot = mountSnapshot{}
		},
	})
	defer browser.Close()
	request := defaultFileSearchRequest(root)
	request.ExpectedMountPath = root
	start := browser.StartFileSearch(request)
	failed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
	if failed.SourceState != FileSearchSourceUnavailable || !failed.Partial || !strings.Contains(failed.Error, "no longer available") {
		t.Fatalf("unexpected unavailable mount result: %#v", failed)
	}
	page := virtualResultPageForTest(t, browser, start.SearchID, 0, 10)
	if len(page.Rows) != 0 {
		t.Fatalf("entries returned after mount loss: %#v", page.Rows)
	}
}

func TestFileSearchMissingExpectedMountFailsBeforeReadingUnderlyingDirectory(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "underlying-sentinel.txt"), []byte("must not leak"))
	read := false
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		mountService:  &staticMountService{},
		fileSearchBeforeReadDir: func(string) {
			read = true
		},
	})
	defer browser.Close()
	request := defaultFileSearchRequest(root)
	request.ExpectedMountPath = root
	start := browser.StartFileSearch(request)
	failed := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
	if failed.SourceState != FileSearchSourceUnavailable || read || failed.ScannedDirectories != 0 || failed.MatchCount != 0 {
		t.Fatalf("missing expected mount fell through to underlying directory: read=%v snapshot=%#v", read, failed)
	}
}

func TestFileSearchMissingExpectedMountFailsBeforeRootLstatWithTypedIssue(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing-mount")
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), mountService: &staticMountService{}})
	defer browser.Close()
	request := defaultFileSearchRequest(root)
	request.ExpectedMountPath = root
	failed := waitForFileSearchStatus(t, browser, browser.StartFileSearch(request).SearchID, FileSearchStatusFailed)
	if failed.SourceState != FileSearchSourceUnavailable || failed.Failure == nil ||
		failed.Failure.Category != OperationFailureCategoryNetworkMount ||
		failed.Failure.Code != OperationFailureCodeNetworkUnavailable ||
		failed.Failure.Stage != OperationFailureStageReadSource ||
		failed.Failure.MountPath != root || strings.Contains(failed.Error, "no such file") {
		t.Fatalf("missing mount touched the root or lost typed failure metadata: %#v", failed)
	}
}

func TestFileSearchLocalRootIdentityLossIsNotClassifiedAsNetworkMount(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	moved := filepath.Join(base, "moved-root")
	mustMkdir(t, root)
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	var replaceErr error
	var once sync.Once
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		fileSearchAfterReadDir: func(directory string) {
			if directory != root {
				return
			}
			once.Do(func() {
				if err := os.Rename(root, moved); err != nil {
					replaceErr = err
					return
				}
				replaceErr = os.Mkdir(root, 0o755)
			})
		},
	})
	defer browser.Close()
	failed := waitForFileSearchStatus(t, browser, browser.StartFileSearch(defaultFileSearchRequest(root)).SearchID, FileSearchStatusFailed)
	if replaceErr != nil {
		t.Fatalf("replace local root: %v", replaceErr)
	}
	if failed.Failure == nil || failed.Failure.Category != OperationFailureCategoryFilesystem ||
		failed.Failure.Code != OperationFailureCodeDeviceUnavailable || failed.Failure.MountPath != "" {
		t.Fatalf("local root identity loss was misclassified: %#v", failed)
	}
}

func TestEjectVolumeStopsMatchingSearchBeforeRunnerAndSetsAvailabilityFromOutcome(t *testing.T) {
	for _, test := range []struct {
		name      string
		runnerErr error
		wantState FileSearchSourceState
	}{
		{name: "successful eject", wantState: FileSearchSourceUnavailable},
		{name: "failed eject", runnerErr: errors.New("busy"), wantState: FileSearchSourceAvailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			mounts := &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})}
			entered := make(chan struct{})
			var once sync.Once
			var browser *Browser
			browser = NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				mountService:  mounts,
				fileSearchWalkOverride: func(ctx context.Context, _ *fileSearchSession) error {
					once.Do(func() { close(entered) })
					<-ctx.Done()
					return ctx.Err()
				},
				VolumeEject: func(_ context.Context, _ string) error {
					snapshot := browser.GetFileSearchSnapshot("file-search-1")
					if snapshot.Status != FileSearchStatusStopped {
						t.Errorf("eject runner invoked before search drained: %#v", snapshot)
					}
					return test.runnerErr
				},
			})
			defer browser.Close()
			request := defaultFileSearchRequest(root)
			request.ExpectedMountPath = root
			start := browser.StartFileSearch(request)
			<-entered
			result := browser.EjectVolume(root)
			if (result.Error != "") != (test.runnerErr != nil) {
				t.Fatalf("unexpected eject result: %#v", result)
			}
			snapshot := browser.GetFileSearchSnapshot(start.SearchID)
			if snapshot.Status != FileSearchStatusStopped || snapshot.SourceState != test.wantState {
				t.Fatalf("unexpected post-eject search state: %#v", snapshot)
			}
		})
	}
}

func TestVolumeDisappearanceMarksCompletedMountedSearchUnavailable(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), mountService: &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})}})
	defer browser.Close()
	request := defaultFileSearchRequest(root)
	request.ExpectedMountPath = root
	start := browser.StartFileSearch(request)
	waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
	browser.volumeChangeEvent(VolumeChange{Reason: VolumeChangeReasonDisappeared, MountPath: root})
	snapshot := browser.GetFileSearchSnapshot(start.SearchID)
	if snapshot.SourceState != FileSearchSourceUnavailable || !snapshot.Partial {
		t.Fatalf("completed search remained available after mount disappeared: %#v", snapshot)
	}
	descriptor := virtualResultDescriptorForTest(t, browser, start.SearchID)
	if descriptor.TotalCount != 1 || descriptor.Persistable {
		t.Fatalf("unavailable source lost its retained nonpersistable result descriptor: %#v", descriptor)
	}
}

func testFileSearchEntry(root string, name string) FileEntry {
	return FileEntry{
		Name:              name,
		Kind:              string(FileKindRegular),
		LocationKind:      string(LocationKindFilesystem),
		Path:              filepath.Join(root, name),
		ParentPath:        root,
		DisplayPath:       filepath.Join(root, name),
		DisplayParentPath: root,
	}
}

func searchEntryNames(entries []FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

func virtualResultPageEntries(page VirtualResultPage) []FileEntry {
	entries := make([]FileEntry, len(page.Rows))
	for index, row := range page.Rows {
		entries[index] = row.Entry
	}
	return entries
}

func waitForFileSearchStatus(t *testing.T, browser *Browser, searchID string, expected FileSearchStatus) FileSearchSnapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetFileSearchSnapshot(searchID)
		if snapshot.Status == expected {
			return snapshot
		}
		if snapshot.Status == FileSearchStatusCompleted || snapshot.Status == FileSearchStatusStopped || snapshot.Status == FileSearchStatusFailed {
			t.Fatalf("file search reached %s while waiting for %s: %#v", snapshot.Status, expected, snapshot)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file search status %s", expected)
	return FileSearchSnapshot{}
}

func waitForFileSearchPromptID(t *testing.T, browser *Browser, searchID string, previous string) FileSearchSnapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetFileSearchSnapshot(searchID)
		if snapshot.Status == FileSearchStatusWaitingError && snapshot.Prompt != nil && snapshot.Prompt.PromptID != previous {
			return snapshot
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for a fresh file search prompt after %q", previous)
	return FileSearchSnapshot{}
}

func registerPreparingFileSearch(t *testing.T, browser *Browser, request FileSearchRequest) *fileSearchSession {
	t.Helper()
	session := newFileSearchSession("file-search-preparing-test", request, browser)
	ctx, cancel := context.WithCancel(context.Background())
	session.cancelFunc = cancel
	browser.fileSearchMutex.Lock()
	browser.fileSearchSessions[session.id] = session
	browser.fileSearchMutex.Unlock()
	go func() {
		<-ctx.Done()
		session.finish(ctx, ctx.Err())
		close(session.done)
	}()
	return session
}

func int64Pointer(value int64) *int64 {
	return &value
}
