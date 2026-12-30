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
)

func TestFlatViewAdaptiveResultStorageLifecycle(t *testing.T) {
	t.Run("empty remains memory only", func(t *testing.T) {
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		start := browser.StartFlatView(FlatViewRequest{Path: t.TempDir()})
		completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
		store, err := browser.virtualResults.Session(start.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		if diagnostics := store.backingDiagnostics(); completed.CountedEntries != 0 || diagnostics.Kind != virtualResultBackingMemory || diagnostics.Path != "" || browser.virtualResults.tempRoot != "" {
			t.Fatalf("completed=%+v diagnostics=%+v root=%q", completed, diagnostics, browser.virtualResults.tempRoot)
		}
	})

	t.Run("local threshold crossing promotes once", func(t *testing.T) {
		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "one.txt"), []byte("one"))
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		forceVirtualResultDisk(browser.virtualResults)
		start := browser.StartFlatView(FlatViewRequest{Path: root})
		completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
		store, err := browser.virtualResults.Session(start.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		if diagnostics := store.backingDiagnostics(); completed.CountedEntries != 1 || diagnostics.Kind != virtualResultBackingDisk || diagnostics.PromotionCount != 1 || diagnostics.AllocatedBytes == 0 {
			t.Fatalf("completed=%+v diagnostics=%+v", completed, diagnostics)
		}
	})

	t.Run("failed post completion sort preserves result", func(t *testing.T) {
		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "b.txt"), []byte("b"))
		mustWriteFile(t, filepath.Join(root, "a.txt"), []byte("a"))
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
		defer browser.Close()
		browser.virtualResults.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 4<<20)
		start := browser.StartFlatView(FlatViewRequest{Path: root})
		before := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
		store, err := browser.virtualResults.Session(start.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		retained := store.backingDiagnostics().RetainedBytes
		browser.virtualResults.memory.mutex.Lock()
		browser.virtualResults.memory.storeLimit = retained + 1
		browser.virtualResults.memory.mutex.Unlock()
		browser.virtualResults.factory = failingVirtualResultFactory{err: errors.New("sort promotion failed")}
		descriptor := virtualResultDescriptorForTest(t, browser, start.OperationID)
		_, err = browser.SortVirtualResult(start.OperationID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
		if !strings.Contains(fmt.Sprint(err), "sort promotion failed") {
			t.Fatalf("sort action error=%v", err)
		}
		after := browser.GetFlatViewSnapshot(start.OperationID)
		if after.Status != FileOperationStatusCompleted || after.CountedEntries != before.CountedEntries || store.backingDiagnostics().Kind != virtualResultBackingMemory || store.Descriptor().OrderVersion != 0 {
			t.Fatalf("before=%+v after=%+v diagnostics=%+v descriptor=%+v", before, after, store.backingDiagnostics(), store.Descriptor())
		}
	})
}

func TestFlatViewAdaptiveStorageFailureMapping(t *testing.T) {
	for _, test := range []struct {
		name        string
		factoryErr  error
		admission   bool
		quota       bool
		wantStatus  FileOperationStatus
		wantText    string
		wantCount   int64
		wantPartial bool
	}{
		{name: "quota truncates", quota: true, wantStatus: FileOperationStatusCompleted, wantText: "not all results are shown because the temporary result storage quota was exhausted", wantPartial: true},
		{name: "admission truncates", admission: true, wantStatus: FileOperationStatusCompleted, wantText: "not all results are shown because the shared temporary result storage budget was exhausted", wantCount: 1, wantPartial: true},
		{name: "storage fault fails", factoryErr: errors.New("injected flat storage failure"), wantStatus: FileOperationStatusFailed, wantText: "injected flat storage failure", wantCount: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				flatViewWalkOverride: func(_ context.Context, operation *flatViewOperation, _ flatViewRoot) error {
					if test.quota {
						return operation.addEntry(FileEntry{Name: "rejected.txt", Path: filepath.Join(root, "rejected.txt"), Kind: string(FileKindRegular)})
					}
					if err := operation.addEntry(FileEntry{Name: "accepted.txt", Path: filepath.Join(root, "accepted.txt"), Kind: string(FileKindRegular)}); err != nil {
						return err
					}
					if err := operation.flushPendingEntries(); err != nil {
						return err
					}
					retained := operation.resultStore.backingDiagnostics().RetainedBytes
					operation.browser.virtualResults.memory.mutex.Lock()
					operation.browser.virtualResults.memory.storeLimit = retained + 1
					operation.browser.virtualResults.memory.mutex.Unlock()
					return operation.addEntry(FileEntry{Name: "rejected.txt", Path: filepath.Join(root, "rejected.txt"), Kind: string(FileKindRegular)})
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
			start := browser.StartFlatView(FlatViewRequest{Path: root})
			snapshot := waitForFlatViewStatus(t, browser, start.OperationID, test.wantStatus)
			if snapshot.CountedEntries != test.wantCount || snapshot.Partial != test.wantPartial || !strings.Contains(snapshot.Message+" "+snapshot.Error, test.wantText) {
				t.Fatalf("mapped snapshot=%+v", snapshot)
			}
			if (test.admission || test.quota) && !snapshot.Truncated {
				t.Fatalf("storage limit snapshot was not truncated: %+v", snapshot)
			}
		})
	}
}

func TestFlatViewCancellationAtEveryPromotionStageKeepsMemoryAuthoritative(t *testing.T) {
	for _, stage := range []virtualResultPromotionStage{
		virtualResultPromotionCandidate,
		virtualResultPromotionImport,
		virtualResultPromotionPublish,
	} {
		t.Run(string(stage), func(t *testing.T) {
			root := t.TempDir()
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				flatViewWalkOverride: func(_ context.Context, operation *flatViewOperation, _ flatViewRoot) error {
					operation.resultStore.hooks.beforePromotion = func(current virtualResultPromotionStage) error {
						if current == stage {
							return context.Canceled
						}
						return nil
					}
					return operation.addEntry(FileEntry{
						Name: "entry.txt",
						Path: filepath.Join(root, "entry.txt"),
						Kind: string(FileKindRegular),
					})
				},
			})
			defer browser.Close()
			forceVirtualResultDisk(browser.virtualResults)

			start := browser.StartFlatView(FlatViewRequest{Path: root})
			snapshot := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCanceled)
			store, err := browser.virtualResults.Session(start.OperationID)
			if err != nil {
				t.Fatal(err)
			}
			if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingMemory || diagnostics.PromotionCount != 0 {
				t.Fatalf("canceled promotion changed authoritative backing: snapshot=%+v diagnostics=%+v", snapshot, diagnostics)
			}
			browser.virtualResults.mutex.Lock()
			reserved, reservations := browser.virtualResults.reserved, len(browser.virtualResults.reservations)
			tempRoot := browser.virtualResults.tempRoot
			browser.virtualResults.mutex.Unlock()
			if reserved != 0 || reservations != 0 {
				t.Fatalf("canceled promotion leaked admission: reserved=%d reservations=%d", reserved, reservations)
			}
			if tempRoot != "" {
				entries, err := os.ReadDir(tempRoot)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("canceled promotion left candidate artifacts: %v", entries)
				}
			}
		})
	}
}

func TestFlatViewLocalTraversalKeepsLeavesAndDoesNotFollowSymlinks(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	nested := filepath.Join(root, "nested")
	mustMkdir(t, nested)
	mustWriteFile(t, filepath.Join(nested, "beta.txt"), []byte("beta"))
	mustPolicySymlink(t, filepath.Join(root, "alpha.txt"), filepath.Join(root, "alpha-link"))
	mustPolicySymlink(t, nested, filepath.Join(root, "nested-link"))

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	start := browser.StartFlatView(FlatViewRequest{Path: root})
	snapshot := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if snapshot.CountedEntries != 4 || snapshot.ScannedDirectories != 2 {
		t.Fatalf("unexpected flat view counts: %#v", snapshot)
	}

	descriptor, entries := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if descriptor.Path != root || descriptor.ParentPath != filepath.Dir(root) || !descriptor.Persistable {
		t.Fatalf("unexpected flat descriptor metadata: %#v", descriptor)
	}
	if got := nonParentNames(entries); !slices.Equal(got, []string{"alpha-link", "alpha.txt", "beta.txt", "nested-link"}) {
		t.Fatalf("unexpected flat leaves: %#v", got)
	}
	alpha := virtualResultEntryByNameForTest(t, entries, "alpha.txt")
	if alpha.ParentPath != root || alpha.DisplayPath != alpha.Path || alpha.DisplayParentPath != root {
		t.Fatalf("missing local path metadata: %#v", alpha)
	}
	link := virtualResultEntryByNameForTest(t, entries, "nested-link")
	if !link.IsSymlink || link.IsDir || link.Kind != string(FileKindSymlink) {
		t.Fatalf("symlink should be a non-directory leaf: %#v", link)
	}

	entries[1].Name = "mutated"
	_, again := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if got := nonParentNames(again); !slices.Equal(got, []string{"alpha-link", "alpha.txt", "beta.txt", "nested-link"}) {
		t.Fatalf("caller mutated retained flat listing: %#v", got)
	}

	var readers sync.WaitGroup
	for index := 0; index < 16; index++ {
		readers.Add(1)
		go func(descending bool) {
			defer readers.Done()
			direction := string(SortAscending)
			if descending {
				direction = string(SortDescending)
			}
			descriptor, err := browser.GetVirtualResultDescriptor(start.OperationID)
			if err != nil {
				return
			}
			descriptor, err = browser.SortVirtualResult(start.OperationID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: string(SortPath), Direction: direction})
			if err != nil {
				return
			}
			page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Limit: virtualResultMaximumPage, Sort: descriptor.Sort})
			if err == nil && len(page.Rows) > 1 {
				page.Rows[1].Entry.Name = "concurrent mutation"
			}
		}(index%2 == 0)
	}
	readers.Wait()
	_, final := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if got := nonParentNames(final); !slices.Equal(got, []string{"alpha-link", "alpha.txt", "beta.txt", "nested-link"}) {
		t.Fatalf("concurrent listing access mutated retained entries: %#v", got)
	}
}

func TestFlatViewSettlementFailureBecomesTerminalFailure(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		flatViewWalkOverride: func(context.Context, *flatViewOperation, flatViewRoot) error {
			close(entered)
			<-release
			return nil
		},
	})
	defer browser.Close()
	start := browser.StartFlatView(FlatViewRequest{Path: root})
	<-entered
	operation := browser.flatViewOperation(start.OperationID)
	if operation == nil || operation.resultStore == nil {
		t.Fatal("flat-view result store is unavailable")
	}
	operation.resultStore.hooks.beforeSettlement = func() error { return syscall.ENOSPC }
	close(release)
	failed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusFailed)
	if !failed.Partial || !strings.Contains(failed.Error, "no space") {
		t.Fatalf("settlement failure snapshot = %#v", failed)
	}
}

func TestFlatViewRejectsNonDirectoryAndNetworkPseudoRoots(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	mustWriteFile(t, file, []byte("file"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()

	fileStart := browser.StartFlatView(FlatViewRequest{Path: file})
	fileFailed := waitForFlatViewStatus(t, browser, fileStart.OperationID, FileOperationStatusFailed)
	if !strings.Contains(fileFailed.Error, "requires a non-symlink directory") {
		t.Fatalf("expected non-directory rejection, got %#v", fileFailed)
	}

	networkStart := browser.StartFlatView(FlatViewRequest{Path: NetworkRootPath})
	networkFailed := waitForFlatViewStatus(t, browser, networkStart.OperationID, FileOperationStatusFailed)
	if !strings.Contains(networkFailed.Error, "mounted location") {
		t.Fatalf("expected Network pseudo-root rejection, got %#v", networkFailed)
	}
}

func TestFlatViewLocalTraversalHonorsSandboxPolicy(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "inside.txt"), []byte("inside"))
	outside := t.TempDir()
	mustWriteFile(t, filepath.Join(outside, "outside.txt"), []byte("outside"))
	policy := mustSandboxFilesystemPolicy(t, root)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})
	defer browser.Close()

	insideStart := browser.StartFlatView(FlatViewRequest{Path: root})
	inside := waitForFlatViewStatus(t, browser, insideStart.OperationID, FileOperationStatusCompleted)
	if inside.CountedEntries != 1 {
		t.Fatalf("sandbox root was not traversed: %#v", inside)
	}
	insideDescriptor := virtualResultDescriptorForTest(t, browser, insideStart.OperationID)
	if insideDescriptor.ParentPath != "" {
		t.Fatalf("sandbox root exposed a parent path: %#v", insideDescriptor)
	}

	outsideStart := browser.StartFlatView(FlatViewRequest{Path: outside})
	failed := waitForFlatViewStatus(t, browser, outsideStart.OperationID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "sandbox") {
		t.Fatalf("outside sandbox flat view was not rejected: %#v", failed)
	}
}

func TestFlatViewEntryLimitIsInclusiveWithInjectedCeiling(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "one.txt"), []byte("1"))
	mustWriteFile(t, filepath.Join(root, "two.txt"), []byte("2"))
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		flatViewLimits: flatViewLimits{MaxEntries: 2},
	})
	defer browser.Close()

	start := browser.StartFlatView(FlatViewRequest{Path: root})
	completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.CountedEntries != 2 {
		t.Fatalf("inclusive entry boundary rejected: %#v", completed)
	}

	mustWriteFile(t, filepath.Join(root, "three.txt"), []byte("3"))
	overStart := browser.StartFlatView(FlatViewRequest{Path: root})
	partial := waitForFlatViewStatus(t, browser, overStart.OperationID, FileOperationStatusCompleted)
	if !partial.Partial || !partial.Truncated || partial.CountedEntries != 2 || partial.Error != "" {
		t.Fatalf("expected third entry to complete with a feedable partial result: %#v", partial)
	}
}

func TestFlatViewHasNoDefaultEntryCountCeiling(t *testing.T) {
	root := t.TempDir()
	for _, count := range []int{100_001} {
		t.Run(fmt.Sprintf("entries-%d", count), func(t *testing.T) {
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				flatViewWalkOverride: func(_ context.Context, operation *flatViewOperation, root flatViewRoot) error {
					operation.addScannedDirectory()
					for index := 0; index < count; index++ {
						name := fmt.Sprintf("file-%06d.txt", index)
						if err := operation.addEntry(FileEntry{
							Name:              name,
							Kind:              string(FileKindRegular),
							LocationKind:      string(LocationKindFilesystem),
							Path:              filepath.Join(root.path, name),
							ParentPath:        root.path,
							DisplayPath:       filepath.Join(root.path, name),
							DisplayParentPath: root.path,
						}); err != nil {
							return err
						}
					}
					return nil
				},
			})
			defer browser.Close()

			start := browser.StartFlatView(FlatViewRequest{Path: root})
			completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
			if completed.CountedEntries != int64(count) || completed.Partial || completed.Truncated {
				t.Fatalf("count %d was unexpectedly capped: %#v", count, completed)
			}
		})
	}
}

func TestFlatViewMemoryLimitIsInclusiveWithLogicalEstimator(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "one.txt")
	mustWriteFile(t, file, []byte("one"))
	probe := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	info, err := probe.fileOpsPolicy.Lstat(file)
	if err != nil {
		t.Fatal(err)
	}
	resolvedRoot, err := probe.resolveFlatViewRoot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	estimated := flatViewRootLogicalBytes(resolvedRoot) +
		flatViewEntryLogicalBytes(probe.flatViewLocalEntry(file, info))*2
	_ = probe.Close()

	for _, test := range []struct {
		name   string
		limit  int64
		status FileOperationStatus
	}{
		{name: "exact", limit: estimated, status: FileOperationStatusCompleted},
		{name: "one byte short", limit: estimated - 1, status: FileOperationStatusCompleted},
	} {
		t.Run(test.name, func(t *testing.T) {
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy:  NewNormalFilesystemPolicy(),
				flatViewLimits: flatViewLimits{MaxEstimatedBytes: test.limit},
			})
			defer browser.Close()
			start := browser.StartFlatView(FlatViewRequest{Path: root})
			snapshot := waitForFlatViewStatus(t, browser, start.OperationID, test.status)
			if test.limit == estimated && (snapshot.EstimatedBytes != estimated || snapshot.Partial) {
				t.Fatalf("unexpected exact logical estimate: %#v", snapshot)
			}
			if test.limit < estimated && (!snapshot.Partial || !snapshot.Truncated || snapshot.CountedEntries != 0) {
				t.Fatalf("expected quota-bounded partial result: %#v", snapshot)
			}
		})
	}
}

func TestFlatViewPublishesDiskBackedDescriptorAndPages(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"b.txt", "a.txt"} {
		mustWriteFile(t, filepath.Join(root, name), []byte(name))
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()

	start := browser.StartFlatView(FlatViewRequest{Path: root})
	completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.CountedEntries != 2 {
		t.Fatalf("unexpected flat result count: %#v", completed)
	}
	descriptor, err := browser.GetVirtualResultDescriptor(start.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.ParentPath != filepath.Dir(root) || descriptor.ParentDisplayPath == "" || !descriptor.Persistable {
		t.Fatalf("flat descriptor did not retain navigation metadata: %#v", descriptor)
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: start.OperationID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Limit: virtualResultDefaultPage, Sort: descriptor.Sort,
	})
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.TotalCount != 2 || len(page.Rows) != 2 || page.Rows[0].Entry.Name != "a.txt" || page.Rows[0].RowID != 1 || page.Rows[1].RowID != 2 {
		t.Fatalf("flat results were not published in stable append order: descriptor=%#v page=%#v", descriptor, page)
	}
}

func TestFlatViewWarningsAreBoundedWithInjectedWalker(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		flatViewLimits: flatViewLimits{MaxWarnings: 3},
		flatViewWalkOverride: func(_ context.Context, operation *flatViewOperation, root flatViewRoot) error {
			operation.addScannedDirectory()
			for index := 0; index < 7; index++ {
				if err := operation.addWarning(filepath.Join(root.path, fmt.Sprintf("blocked-%d", index)), fmt.Errorf("denied %d", index)); err != nil {
					return err
				}
			}
			return operation.addEntry(FileEntry{Name: "kept.txt", Path: filepath.Join(root.path, "kept.txt")})
		},
	})
	defer browser.Close()

	start := browser.StartFlatView(FlatViewRequest{Path: root})
	snapshot := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if snapshot.WarningCount != 7 || len(snapshot.Warnings) != 3 || snapshot.CountedEntries != 1 {
		t.Fatalf("warnings were not bounded independently from total: %#v", snapshot)
	}
}

func TestFlatViewCancelCloseAndBrowserCloseWaitForInjectedWalker(t *testing.T) {
	root := t.TempDir()
	for _, closeBrowser := range []bool{false, true} {
		t.Run(fmt.Sprintf("browser-close-%t", closeBrowser), func(t *testing.T) {
			entered := make(chan struct{})
			var once sync.Once
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: NewNormalFilesystemPolicy(),
				flatViewWalkOverride: func(ctx context.Context, operation *flatViewOperation, root flatViewRoot) error {
					if err := operation.addEntry(FileEntry{Name: "partial.txt", Path: filepath.Join(root.path, "partial.txt")}); err != nil {
						return err
					}
					once.Do(func() { close(entered) })
					<-ctx.Done()
					return ctx.Err()
				},
			})
			start := browser.StartFlatView(FlatViewRequest{Path: root})
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("flat walker did not start")
			}
			running := browser.GetFlatViewSnapshot(start.OperationID)
			descriptor := virtualResultDescriptorForTest(t, browser, start.OperationID)
			page := virtualResultPageForTest(t, browser, start.OperationID, 0, virtualResultMaximumPage)
			if running.Status != FileOperationStatusRunning || descriptor.TotalCount != 0 || len(page.Rows) != 0 {
				t.Fatalf("running flat view exposed a partial result: snapshot=%#v descriptor=%#v page=%#v", running, descriptor, page)
			}
			if closeBrowser {
				if err := browser.Close(); err != nil {
					t.Fatalf("close browser: %v", err)
				}
				closed := browser.StartFlatView(FlatViewRequest{Path: root})
				if closed.Status != FileOperationStatusFailed || closed.Error != "browser is closing" {
					t.Fatalf("start after close was not rejected: %#v", closed)
				}
				return
			}
			browser.CancelFlatView(start.OperationID)
			if canceled := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCanceled); !canceled.Partial {
				t.Fatalf("canceled flat view was not marked partial: %#v", canceled)
			}
			browser.CloseFlatView(start.OperationID)
			if missing := browser.GetFlatViewSnapshot(start.OperationID); missing.Error != "flat view operation not found" {
				t.Fatalf("closed flat view remained registered: %#v", missing)
			}
			_ = browser.Close()
		})
	}
}

func TestFlatViewSFTPTraversalUsesRemotePathsAndRedactsErrors(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustMkdir(t, filepath.Join(remoteRoot, "docs"))
	mustWriteFile(t, filepath.Join(remoteRoot, "docs", "remote.txt"), []byte("remote"))
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()
	forceVirtualResultDisk(browser.virtualResults)
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect SFTP: %#v", connect)
	}

	start := browser.StartFlatView(FlatViewRequest{Path: connect.Path})
	completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.LocationKind != string(LocationKindRemote) || completed.CountedEntries != 1 {
		t.Fatalf("unexpected remote flat snapshot: %#v", completed)
	}
	if store, err := browser.virtualResults.Session(start.OperationID); err != nil {
		t.Fatal(err)
	} else if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk {
		t.Fatalf("remote flat did not promote: diagnostics=%+v", diagnostics)
	}
	_, entries := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	entry := virtualResultEntryByNameForTest(t, entries, "remote.txt")
	if !IsRemotePath(entry.Path) || !IsRemotePath(entry.ParentPath) || entry.DisplayParentPath != "Test SFTP:/docs" {
		t.Fatalf("unexpected remote path metadata: %#v", entry)
	}

	failingDialer := &scriptedRemoteDialer{
		root:           remoteRoot,
		failReadDirErr: fmt.Errorf("read sftp://tester:secret@example.test/home: %w", os.ErrPermission),
	}
	failingBrowser, session := openScriptedRemoteBrowser(t, localRoot, failingDialer)
	defer failingBrowser.Close()
	failingStart := failingBrowser.StartFlatView(FlatViewRequest{Path: encodeRemotePath(session.SessionID, "/")})
	failed := waitForFlatViewStatus(t, failingBrowser, failingStart.OperationID, FileOperationStatusFailed)
	if strings.Contains(failed.Error, "secret") || strings.Contains(failed.Error, "tester@") || !strings.Contains(failed.Error, "permission") {
		t.Fatalf("remote flat error was not redacted: %#v", failed)
	}
}

func TestFlatViewArchiveSubtreePinsSessionUntilClose(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{
		"docs/readme.txt": "readme",
		"outside.txt":     "outside",
	})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	forceVirtualResultDisk(browser.virtualResults)
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatalf("open archive: %#v", opened)
	}
	docs := entryByName(t, archiveDirectoryListingForTest(t, browser, opened.Path, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)}), "docs")

	start := browser.StartFlatView(FlatViewRequest{Path: docs.Path})
	completed := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	if completed.CountedEntries != 1 || completed.LocationKind != string(LocationKindArchive) {
		t.Fatalf("unexpected archive subtree snapshot: %#v", completed)
	}
	if store, err := browser.virtualResults.Session(start.OperationID); err != nil {
		t.Fatal(err)
	} else if diagnostics := store.backingDiagnostics(); diagnostics.Kind != virtualResultBackingDisk {
		t.Fatalf("archive flat did not promote: diagnostics=%+v", diagnostics)
	}
	_, entries := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	entry := virtualResultEntryByNameForTest(t, entries, "readme.txt")
	if !IsArchivePath(entry.Path) || !IsArchivePath(entry.ParentPath) || entry.DisplayParentPath != "bundle.zip/docs" {
		t.Fatalf("unexpected archive flat path metadata: %#v", entry)
	}

	browser.CloseArchiveBrowseSession(opened.SessionID)
	browser.archiveBrowseMutex.Lock()
	stillPinned := browser.archiveBrowseSessions[opened.SessionID] != nil && browser.archiveBrowseSessionPins[opened.SessionID] > 0
	_, closePending := browser.archiveBrowseClosePending[opened.SessionID]
	browser.archiveBrowseMutex.Unlock()
	if !stillPinned || !closePending {
		t.Fatalf("flat session did not retain the closing archive browse session: pinned=%t closePending=%t", stillPinned, closePending)
	}
	browser.CloseFlatView(start.OperationID)
	browser.archiveBrowseMutex.Lock()
	closed := browser.archiveBrowseSessions[opened.SessionID] == nil
	browser.archiveBrowseMutex.Unlock()
	if !closed {
		t.Fatal("archive session remained after flat view released its pin")
	}
}

func TestFlatViewStagedArchivePinsPayloadUntilClose(t *testing.T) {
	root := t.TempDir()
	innerPath := filepath.Join(root, "inner.zip")
	createZip(t, innerPath, map[string]string{"docs/readme.txt": "nested flat view"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"inner.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	innerEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{Column: "name", Direction: "asc"}), "inner.zip")
	index := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: innerEntry.Path})
	inner := waitForArchiveBrowseIndexStatus(t, browser, index.OperationID, FileOperationStatusCompleted)
	stagedPath := browser.archiveBrowseSessions[inner.SessionID].Staged.path
	start := browser.StartFlatView(FlatViewRequest{Path: inner.Path})
	waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	browser.CloseArchiveBrowseSession(outer.SessionID)
	if _, err := os.Stat(stagedPath); err != nil {
		t.Fatalf("flat view did not retain staged payload: %v", err)
	}
	_, entries := virtualResultEntriesForTest(t, browser, start.OperationID, VirtualResultSort{Column: string(SortName), Direction: string(SortAscending)})
	if virtualResultEntryByNameForTest(t, entries, "readme.txt").DisplayParentPath != "inner.zip/docs" {
		t.Fatalf("unexpected staged flat entries: %#v", entries)
	}
	browser.CloseFlatView(start.OperationID)
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("flat view release retained staged payload: %v", err)
	}
}

func waitForFlatViewStatus(t *testing.T, browser *Browser, operationID string, expected FileOperationStatus) FlatViewSnapshot {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetFlatViewSnapshot(operationID)
		if snapshot.Status == expected {
			return snapshot
		}
		if snapshot.Status == FileOperationStatusCompleted || snapshot.Status == FileOperationStatusCanceled || snapshot.Status == FileOperationStatusFailed {
			t.Fatalf("flat view reached %s while waiting for %s: %#v", snapshot.Status, expected, snapshot)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for flat view status %s", expected)
	return FlatViewSnapshot{}
}

func TestStartFlatViewResultStoreOpenFailureReleasesFlatViewLock(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	// Occupy the result session id the next flat view will ask for.
	if _, err := browser.virtualResults.Open("flat-view-1"); err != nil {
		t.Fatal(err)
	}
	start := browser.StartFlatView(FlatViewRequest{Path: t.TempDir()})
	if start.OperationID != "flat-view-1" || start.Status != FileOperationStatusFailed {
		t.Fatalf("start = %#v", start)
	}
	if !browser.flatViewMutex.TryLock() {
		t.Fatal("StartFlatView returned with the flat view lock held")
	}
	browser.flatViewMutex.Unlock()
}
