package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiRenameSessionRejectsArchiveAndNetworkPseudoEntries(t *testing.T) {
	tests := []struct {
		name  string
		entry FileEntry
	}{
		{
			name: "archive entry",
			entry: FileEntry{
				Name:         "inside.txt",
				Path:         "rizek://archive/session/inside.txt",
				ParentPath:   "rizek://archive/session",
				Kind:         string(FileKindRegular),
				LocationKind: string(LocationKindArchive),
			},
		},
		{
			name: "network shortcut",
			entry: FileEntry{
				Name: "Server",
				Path: "rizek://network/server",
				Kind: string(FileKindNetworkLocation),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
				Entries: []FileEntry{test.entry},
				Options: DefaultMultiRenameOptions(),
			})
			if created.Status != FileOperationStatusFailed || !strings.Contains(created.Error, "cannot be renamed") {
				t.Fatalf("created = %+v", created)
			}
		})
	}
}

func TestMultiRenameOperationAppliesBatchAndAudits(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "alpha.txt")
	second := filepath.Join(root, "beta.txt")
	mustWriteFile(t, first, []byte("alpha"))
	mustWriteFile(t, second, []byte("beta"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{
		{Name: "alpha.txt", Extension: "txt", Path: first, ParentPath: root, Kind: string(FileKindRegular)},
		{Name: "beta.txt", Extension: "txt", Path: second, ParentPath: root, Kind: string(FileKindRegular)},
	}, Options: MultiRenameOptions{NameMask: "[N]-[C]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 2}}})
	if !created.Preview.CanApply || created.Preview.ChangedCount != 2 {
		t.Fatalf("created = %+v", created)
	}
	started := browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	if started.Status != FileOperationStatusPreparing && started.Status != FileOperationStatusRunning {
		t.Fatalf("started = %+v", started)
	}
	completed := waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	if completed.ProcessedCount != 2 {
		t.Fatalf("completed = %+v", completed)
	}
	assertFileContents(t, filepath.Join(root, "alpha-01.txt"), "alpha")
	assertFileContents(t, filepath.Join(root, "beta-02.txt"), "beta")
	assertPathMissing(t, first)
	assertPathMissing(t, second)
	audits := browser.ListOperationAudits()
	if len(audits) == 0 || audits[0].Kind != "multi-rename" || audits[0].MovedFiles != 2 || audits[0].Status != FileOperationStatusCompleted {
		t.Fatalf("audits = %+v", audits)
	}
}

func TestMultiRenameAuditIsAppendedOnceAtTerminal(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{
			Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root,
			Kind: string(FileKindRegular),
		}},
		Options: MultiRenameOptions{
			NameMask: "renamed", ExtensionMask: "[E]",
			Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 1},
		},
	})
	reachedTerminalBoundary := make(chan struct{})
	releaseTerminal := make(chan struct{})
	session := browser.multiRenameSession(created.SessionID)
	session.mutex.Lock()
	session.finishTestHook = func() {
		close(reachedTerminalBoundary)
		<-releaseTerminal
	}
	session.mutex.Unlock()
	browser.StartMultiRenameOperation(MultiRenameStartRequest{
		SessionID: created.SessionID, ExpectedRevision: created.Revision,
	})
	<-reachedTerminalBoundary
	auditBeforeTerminal := false
	for _, entry := range browser.ListOperationAudits() {
		if entry.OperationID == created.SessionID {
			auditBeforeTerminal = true
		}
	}
	close(releaseTerminal)
	if auditBeforeTerminal {
		t.Fatal("multi-rename audit was appended before terminal")
	}
	completed := waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	matches := 0
	for _, entry := range browser.ListOperationAudits() {
		if entry.OperationID != created.SessionID {
			continue
		}
		matches++
		if entry.Status != FileOperationStatusCompleted || entry.MovedFiles != 1 ||
			entry.StartedUnixMillis != completed.StartedUnixMillis ||
			entry.FinishedUnixMillis != completed.FinishedUnixMillis {
			t.Fatalf("terminal audit = %+v; snapshot = %+v", entry, completed)
		}
	}
	if matches != 1 {
		t.Fatalf("terminal audit count = %d, want 1", matches)
	}
}

func TestMultiRenameOperationStagesSwapWithoutReplacingContents(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "1.txt")
	second := filepath.Join(root, "2.txt")
	mustWriteFile(t, first, []byte("one"))
	mustWriteFile(t, second, []byte("two"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{
		{Name: "1.txt", Extension: "txt", Path: first, ParentPath: root, Kind: string(FileKindRegular)},
		{Name: "2.txt", Extension: "txt", Path: second, ParentPath: root, Kind: string(FileKindRegular)},
	}, Options: MultiRenameOptions{NameMask: "[C]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Start: 2, Step: -1, Padding: 1}}})
	if !created.Preview.CanApply {
		t.Fatalf("swap preview = %+v", created.Preview)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	assertFileContents(t, first, "two")
	assertFileContents(t, second, "one")
	assertNoMultiRenameStages(t, root)
}

func TestMultiRenameOperationAppliesCaseOnlyRename(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	target := filepath.Join(root, "ALPHA.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{
			Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root,
			Kind: string(FileKindRegular),
		}},
		Options: MultiRenameOptions{
			NameMask: "[N]", ExtensionMask: "[E]", NameCase: "upper",
			Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 1},
		},
	})
	if !created.Preview.CanApply {
		t.Fatalf("case-only preview = %+v", created.Preview)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{
		SessionID: created.SessionID, ExpectedRevision: created.Revision,
	})
	waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	assertFileContents(t, target, "alpha")
	assertNoMultiRenameStages(t, root)
}

func TestMultiRenameStartAfterSetupCloseIsRejected(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root, Kind: string(FileKindRegular)}},
		Options: MultiRenameOptions{NameMask: "renamed", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	browser.CloseMultiRenameSession(created.SessionID)
	rejected := browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	if rejected.Status != FileOperationStatusFailed {
		t.Fatalf("start after close = %+v", rejected)
	}
	assertFileContents(t, source, "alpha")
	assertPathMissing(t, filepath.Join(root, "renamed.txt"))
}

func TestMultiRenameStartRejectsPathOverlapWithActiveOperation(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "folder")
	mustMkdir(t, folder)
	child := filepath.Join(folder, "child.txt")
	mustWriteFile(t, child, []byte("child"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()

	parent := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "folder", Path: folder, ParentPath: root, Kind: string(FileKindDirectory), IsDir: true}},
		Options: MultiRenameOptions{NameMask: "renamed-folder", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	childSession := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "child.txt", Extension: "txt", Path: child, ParentPath: folder, Kind: string(FileKindRegular)}},
		Options: MultiRenameOptions{NameMask: "renamed-child", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	active := browser.multiRenameSession(parent.SessionID)
	active.mutex.Lock()
	active.status = FileOperationStatusPreparing
	active.executionPreview = cloneMultiRenamePreview(active.preview)
	active.mutex.Unlock()

	rejected := browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: childSession.SessionID, ExpectedRevision: childSession.Revision})
	if rejected.Status != FileOperationStatusFailed || !strings.Contains(rejected.Error, "overlapping path") {
		t.Fatalf("overlapping start = %+v", rejected)
	}
	assertFileContents(t, child, "child")
	assertPathMissing(t, filepath.Join(folder, "renamed-child.txt"))

	active.mutex.Lock()
	active.status = FileOperationStatusFailed
	active.finishedAt = time.Now()
	active.mutex.Unlock()
}

func TestMultiRenameOperationRewritesSelectedDescendantThroughRenamedParent(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "folder")
	mustMkdir(t, folder)
	child := filepath.Join(folder, "a.txt")
	mustWriteFile(t, child, []byte("child"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{
		{Name: "folder", Path: folder, ParentPath: root, Kind: string(FileKindDirectory), IsDir: true},
		{Name: "a.txt", Extension: "txt", Path: child, ParentPath: folder, Kind: string(FileKindRegular)},
	}, Options: MultiRenameOptions{NameMask: "[N]-new", ExtensionMask: "[E]", Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 1}}})
	if !created.Preview.CanApply || created.Preview.Rows[1].NewPath != filepath.Join(root, "folder-new", "a-new.txt") {
		t.Fatalf("nested preview = %+v", created.Preview)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	assertFileContents(t, filepath.Join(root, "folder-new", "a-new.txt"), "child")
	assertPathMissing(t, folder)
	assertNoMultiRenameStages(t, root)
}

func TestMultiRenamePreviewBlocksExistingDestinationAndStaleStart(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, "existing.txt"), []byte("existing"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{{Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root, Kind: string(FileKindRegular)}}, Options: MultiRenameOptions{NameMask: "existing", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if created.Preview.CanApply || created.Preview.Rows[0].Status != MultiRenamePreviewCollision {
		t.Fatalf("existing target preview = %+v", created.Preview)
	}
	rejected := browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	if rejected.Status != FileOperationStatusFailed || rejected.Error == "" {
		t.Fatalf("rejected start = %+v", rejected)
	}
	assertFileContents(t, source, "alpha")
	assertFileContents(t, filepath.Join(root, "existing.txt"), "existing")
}

func TestMultiRenamePreviewPublishesOnlyNewestConcurrentRequest(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root, Kind: string(FileKindRegular)}},
		Options: MultiRenameOptions{NameMask: "initial", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	session := browser.multiRenameSession(created.SessionID)
	blocked := make(chan struct{})
	release := make(chan struct{})
	session.mutex.Lock()
	session.previewTestHook = func(epoch uint64) {
		if epoch == 2 {
			close(blocked)
			<-release
		}
	}
	session.mutex.Unlock()
	olderDone := make(chan MultiRenameSnapshot, 1)
	go func() {
		olderDone <- browser.UpdateMultiRenamePreview(MultiRenameUpdatePreviewRequest{
			SessionID: created.SessionID,
			Options:   MultiRenameOptions{NameMask: "older", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
		})
	}()
	<-blocked
	if started := browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision}); started.Status != FileOperationStatusFailed {
		t.Fatalf("start while preview pending = %+v", started)
	}
	newer := browser.UpdateMultiRenamePreview(MultiRenameUpdatePreviewRequest{
		SessionID: created.SessionID,
		Options:   MultiRenameOptions{NameMask: "newer", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	close(release)
	<-olderDone
	current := browser.GetMultiRenameSnapshot(created.SessionID)
	if current.Revision != newer.Revision || current.Preview.Rows[0].NewName != "newer.txt" {
		t.Fatalf("current preview = %+v; newer = %+v", current, newer)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: current.SessionID, ExpectedRevision: current.Revision})
	waitForMultiRenameStatus(t, browser, current.SessionID, FileOperationStatusCompleted)
	assertFileContents(t, filepath.Join(root, "newer.txt"), "alpha")
}

func TestMultiRenameApplyRejectsSourceIdentityReplacementAfterPreview(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	target := filepath.Join(root, "renamed.txt")
	mustWriteFile(t, source, []byte("original"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root, Kind: string(FileKindRegular)}},
		Options: MultiRenameOptions{NameMask: "renamed", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, source, []byte("replacement"))
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	failed := waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "identity changed") {
		t.Fatalf("failed snapshot = %+v", failed)
	}
	assertFileContents(t, source, "replacement")
	assertPathMissing(t, target)
}

func TestMultiRenamePollSnapshotOmitsRowsOnlyWhileActive(t *testing.T) {
	session := &multiRenameSession{
		id:     "multi-rename-progress",
		status: FileOperationStatusRunning,
		preview: MultiRenamePreviewResult{
			Rows:          []MultiRenamePreviewRow{{Index: 0, OldPath: "/work/a.txt"}},
			IncludedCount: 1,
			ChangedCount:  1,
		},
	}
	running := session.pollSnapshot()
	if len(running.Preview.Rows) != 0 || running.Preview.ChangedCount != 1 {
		t.Fatalf("running progress was not compact: %+v", running.Preview)
	}
	session.mutex.Lock()
	session.status = FileOperationStatusCompleted
	session.mutex.Unlock()
	completed := session.pollSnapshot()
	if len(completed.Preview.Rows) != 1 || completed.Preview.Rows[0].OldPath != "/work/a.txt" {
		t.Fatalf("terminal preview rows missing: %+v", completed.Preview)
	}
}

func TestOverlappingMultiRenameSessionsFailClosedAfterFirstApplies(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("original"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	entry := FileEntry{Name: "alpha.txt", Extension: "txt", Path: source, ParentPath: root, Kind: string(FileKindRegular)}
	first := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{entry}, Options: MultiRenameOptions{NameMask: "from-a", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	second := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{entry}, Options: MultiRenameOptions{NameMask: "from-b", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}},
	})
	if first.SessionID == "" || second.SessionID == "" || first.SessionID == second.SessionID {
		t.Fatalf("sessions were not independent: first=%+v second=%+v", first, second)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: first.SessionID, ExpectedRevision: first.Revision})
	waitForMultiRenameStatus(t, browser, first.SessionID, FileOperationStatusCompleted)
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: second.SessionID, ExpectedRevision: second.Revision})
	failed := waitForMultiRenameStatus(t, browser, second.SessionID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "source") {
		t.Fatalf("second session did not fail on its stale source: %+v", failed)
	}
	assertFileContents(t, filepath.Join(root, "from-a.txt"), "original")
	assertPathMissing(t, filepath.Join(root, "from-b.txt"))
}

func TestMultiRenameSelectionLimitAcceptsBoundaryAndRejectsNext(t *testing.T) {
	root := t.TempDir()
	entries := make([]FileEntry, multiRenameSelectionLimit+1)
	for index := range entries {
		entries[index] = FileEntry{Name: fmt.Sprintf("%d.txt", index), Path: filepath.Join(root, fmt.Sprintf("%d.txt", index)), Kind: string(FileKindRegular)}
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	accepted := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: entries[:multiRenameSelectionLimit], Options: DefaultMultiRenameOptions()})
	if accepted.SessionID == "" || len(accepted.Preview.Rows) != multiRenameSelectionLimit {
		t.Fatalf("boundary selection was not accepted: session=%q rows=%d error=%q", accepted.SessionID, len(accepted.Preview.Rows), accepted.Error)
	}
	rejected := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: entries, Options: DefaultMultiRenameOptions()})
	if rejected.Status != FileOperationStatusFailed || !strings.Contains(rejected.Error, "10000") {
		t.Fatalf("oversized selection = %+v", rejected)
	}
}

func TestMultiRenameExecutionCleansStagesBeforeCommitAndRetainsCommittedFinals(t *testing.T) {
	for _, test := range []struct {
		name   string
		failAt int
	}{
		{name: "second stage", failAt: 2},
		{name: "second commit", failAt: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			first := filepath.Join(root, "a.txt")
			second := filepath.Join(root, "b.txt")
			mustWriteFile(t, first, []byte("a"))
			mustWriteFile(t, second, []byte("b"))
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			items := multiRenameExecutionItems(t, first, second)
			filesystem := &failingMultiRenameFilesystem{
				inner:  localMultiRenameFilesystem{browser: browser},
				failAt: test.failAt,
			}
			session := &multiRenameSession{}
			err := browser.executeMultiRenamePlan(context.Background(), filesystem, items, session)
			if err == nil || !strings.Contains(err.Error(), "injected rename failure") {
				t.Fatalf("execution error = %v", err)
			}
			if cleanupErr := cleanupUncommittedMultiRenameStages(context.Background(), filesystem, items); cleanupErr != nil {
				t.Fatalf("staging cleanup = %v", cleanupErr)
			}
			wantProcessed := 0
			if test.failAt == 4 {
				wantProcessed = 1
				assertPathMissing(t, first)
				assertFileContents(t, filepath.Join(root, "renamed-a.txt"), "a")
			} else {
				assertFileContents(t, first, "a")
				assertPathMissing(t, filepath.Join(root, "renamed-a.txt"))
			}
			if session.processed != wantProcessed {
				t.Fatalf("processed = %d, want %d", session.processed, wantProcessed)
			}
			assertFileContents(t, second, "b")
			assertPathMissing(t, filepath.Join(root, "renamed-b.txt"))
			assertNoMultiRenameStages(t, root)
		})
	}
}

func TestMultiRenameExecutionCancellationRetainsCommittedResults(t *testing.T) {
	for _, test := range []struct {
		name        string
		cancelAfter int
		committed   bool
	}{
		{name: "before commit", cancelAfter: 2},
		{name: "after first commit", cancelAfter: 3, committed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			first := filepath.Join(root, "a.txt")
			second := filepath.Join(root, "b.txt")
			mustWriteFile(t, first, []byte("a"))
			mustWriteFile(t, second, []byte("b"))
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			ctx, cancel := context.WithCancel(context.Background())
			items := multiRenameExecutionItems(t, first, second)
			filesystem := &failingMultiRenameFilesystem{
				inner:       localMultiRenameFilesystem{browser: browser},
				cancel:      cancel,
				cancelAfter: test.cancelAfter,
			}
			err := browser.executeMultiRenamePlan(ctx, filesystem, items, &multiRenameSession{})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation error = %v", err)
			}
			if cleanupErr := cleanupUncommittedMultiRenameStages(context.Background(), filesystem, items); cleanupErr != nil {
				t.Fatalf("staging cleanup = %v", cleanupErr)
			}
			if test.committed {
				assertPathMissing(t, first)
				assertFileContents(t, filepath.Join(root, "renamed-a.txt"), "a")
			} else {
				assertFileContents(t, first, "a")
				assertPathMissing(t, filepath.Join(root, "renamed-a.txt"))
			}
			assertFileContents(t, second, "b")
			assertPathMissing(t, filepath.Join(root, "renamed-b.txt"))
			assertNoMultiRenameStages(t, root)

			session := &multiRenameSession{processed: multiRenameCommittedCount(items)}
			session.finishMultiRename(FileOperationStatusCanceled, err)
			want := "Canceled."
			if test.committed {
				want = "Renamed 1 item(s); committed names were retained. Canceled."
			}
			if session.message != want || session.err != "" || len(session.issues) != 0 {
				t.Fatalf("canceled multi-rename message=%q err=%q issues=%#v", session.message, session.err, session.issues)
			}
		})
	}
}

func multiRenameExecutionItems(t *testing.T, first, second string) []*multiRenamePlanItem {
	t.Helper()
	firstInfo, err := os.Lstat(first)
	if err != nil {
		t.Fatal(err)
	}
	secondInfo, err := os.Lstat(second)
	if err != nil {
		t.Fatal(err)
	}
	return []*multiRenamePlanItem{
		{row: MultiRenamePreviewRow{OldPath: first, NewPath: filepath.Join(filepath.Dir(first), "renamed-a.txt"), NewName: "renamed-a.txt", Status: MultiRenamePreviewReady}, current: first, info: firstInfo},
		{row: MultiRenamePreviewRow{OldPath: second, NewPath: filepath.Join(filepath.Dir(second), "renamed-b.txt"), NewName: "renamed-b.txt", Status: MultiRenamePreviewReady}, current: second, info: secondInfo},
	}
}

type failingMultiRenameFilesystem struct {
	inner       multiRenameFilesystem
	renameCount int
	failAt      int
	cancelAfter int
	cancel      context.CancelFunc
}

func (f *failingMultiRenameFilesystem) lstat(ctx context.Context, value string) (os.FileInfo, error) {
	return f.inner.lstat(ctx, value)
}

func (f *failingMultiRenameFilesystem) renameNoReplace(ctx context.Context, oldPath, newPath string) error {
	f.renameCount++
	if f.renameCount == f.failAt {
		return errors.New("injected rename failure")
	}
	err := f.inner.renameNoReplace(ctx, oldPath, newPath)
	if err == nil && f.renameCount == f.cancelAfter && f.cancel != nil {
		f.cancel()
	}
	return err
}

func (f *failingMultiRenameFilesystem) checkRename(oldPath, newPath string) error {
	return f.inner.checkRename(oldPath, newPath)
}

func (f *failingMultiRenameFilesystem) redact(err error) error {
	return f.inner.redact(err)
}

func waitForMultiRenameStatus(t *testing.T, browser *Browser, sessionID string, status FileOperationStatus) MultiRenameSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetMultiRenameSnapshot(sessionID)
		if snapshot.Status == status {
			return snapshot
		}
		if snapshot.Status == FileOperationStatusFailed || snapshot.Status == FileOperationStatusCanceled {
			t.Fatalf("multi-rename ended as %s: %+v", snapshot.Status, snapshot)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; last=%+v", status, browser.GetMultiRenameSnapshot(sessionID))
	return MultiRenameSnapshot{}
}

func waitForMultiRenameTerminal(t *testing.T, browser *Browser, sessionID string) MultiRenameSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snapshot := browser.GetMultiRenameSnapshot(sessionID)
		if snapshot.Status == FileOperationStatusCompleted || snapshot.Status == FileOperationStatusFailed || snapshot.Status == FileOperationStatusCanceled {
			return snapshot
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for terminal multi-rename; last=%+v", browser.GetMultiRenameSnapshot(sessionID))
	return MultiRenameSnapshot{}
}

func assertNoMultiRenameStages(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".rizek-multi-rename-") {
			t.Fatalf("private stage leaked: %s", entry.Name())
		}
	}
}
