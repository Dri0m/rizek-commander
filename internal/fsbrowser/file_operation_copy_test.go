package fsbrowser

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLocalCopyFileTreeSymlinkClutterAndMountedStylePaths(t *testing.T) {
	sourceRoot := t.TempDir()
	targetParent := t.TempDir()
	source := filepath.Join(sourceRoot, "tree")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "empty"))
	mustMkdir(t, filepath.Join(source, "nested"))
	mustWriteFile(t, filepath.Join(source, "nested", "file.txt"), []byte("payload"))
	mustWriteFile(t, filepath.Join(source, ".DS_Store"), []byte("clutter"))
	outside := filepath.Join(t.TempDir(), "outside.txt")
	mustWriteFile(t, outside, []byte("outside"))
	if err := os.Symlink(outside, filepath.Join(source, "link")); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(filepath.Join(source, "nested", "file.txt"), modified, modified); err != nil {
		t.Fatal(err)
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	targetFolder := filepath.Join(targetParent, "mounted-target")
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: targetFolder, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, SkipMacOSClutter: true,
		Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("copy status = %s, issues=%#v", terminal.Status, terminal.Issues)
	}
	copiedRoot := filepath.Join(targetFolder, filepath.Base(source))
	if data, err := os.ReadFile(filepath.Join(copiedRoot, "nested", "file.txt")); err != nil || string(data) != "payload" {
		t.Fatalf("copied file = %q, %v", data, err)
	}
	if info, err := os.Stat(filepath.Join(copiedRoot, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory missing: %v, %v", info, err)
	}
	if target, err := os.Readlink(filepath.Join(copiedRoot, "link")); err != nil || target != outside {
		t.Fatalf("symlink target = %q, %v; want %q", target, err, outside)
	}
	if _, err := os.Lstat(filepath.Join(copiedRoot, ".DS_Store")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("clutter was copied: %v", err)
	}
	if info, err := os.Stat(filepath.Join(copiedRoot, "nested", "file.txt")); err != nil || info.ModTime().Unix() != modified.Unix() {
		t.Fatalf("mtime was not preserved: %v, %v", info, err)
	}
	assertNoCopyTemps(t, targetFolder)
}

func TestLocalCopyMultipleRootsAndNestedSelectionCollapse(t *testing.T) {
	sourceParent := t.TempDir()
	first := filepath.Join(sourceParent, "first")
	second := filepath.Join(sourceParent, "second.txt")
	mustMkdir(t, first)
	mustWriteFile(t, filepath.Join(first, "child.txt"), []byte("child"))
	mustWriteFile(t, second, []byte("second"))
	target := t.TempDir()

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(first, "child.txt")},
			{Path: first},
			{Path: second},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 2 || terminal.Totals.Dirs != 1 {
		t.Fatalf("unexpected multi-root result: %#v", terminal)
	}
	if data, err := os.ReadFile(filepath.Join(target, "first", "child.txt")); err != nil || string(data) != "child" {
		t.Fatalf("nested root copy = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "second.txt")); err != nil || string(data) != "second" {
		t.Fatalf("second root copy = %q, %v", data, err)
	}
}

func TestLocalCopyMultipleRootsPublishesStableTotalsBeforeFirstWrite(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	target := filepath.Join(root, "target")
	mustMkdir(t, first)
	mustMkdir(t, second)
	mustMkdir(t, target)
	mustWriteFile(t, filepath.Join(first, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(second, "two.txt"), []byte("second"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	firstWrite := make(chan struct{})
	releaseWrites := make(chan struct{})
	unblockReleaseWrites := sync.OnceFunc(func() { close(releaseWrites) })
	defer unblockReleaseWrites()
	var firstWriteOnce sync.Once
	browser.localCopyHooks.createTempFile = func(targetPath string) (io.WriteCloser, string, error) {
		file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(targetPath)
		return &firstDataWriteGate{
			WriteCloser: file,
			afterWrite: func() {
				firstWriteOnce.Do(func() {
					close(firstWrite)
					<-releaseWrites
				})
			},
		}, tempPath, err
	}
	request := CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	}
	started, err := browser.StartCopyOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForOperationTestGate(t, firstWrite)
	atFirstWrite, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := FileOperationTotals{Files: 2, Dirs: 2, Bytes: 9}
	if atFirstWrite.Status != FileOperationStatusRunning || atFirstWrite.Totals != wantTotals {
		t.Fatalf("first-write snapshot = %#v", atFirstWrite)
	}
	unblockReleaseWrites()
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.Totals != atFirstWrite.Totals {
		t.Fatalf("totals changed after first write: first=%#v terminal=%#v", atFirstWrite.Totals, terminal.Totals)
	}
}

func TestSandboxCopyCreatesFinalIntoFolderBeforeMappedRoots(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	mustMkdir(t, source)
	mustWriteFile(t, filepath.Join(source, "child.txt"), []byte("child"))
	target := filepath.Join(root, "new-target")
	policy := mustSandboxFilesystemPolicy(t, root)
	t.Cleanup(func() { closeFilesystemPolicy(t, policy) })
	browser := newLocalCopyTestBrowser(t, policy)

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("sandbox Into-folder copy = %#v", terminal)
	}
	if data, err := os.ReadFile(filepath.Join(target, "source", "child.txt")); err != nil || string(data) != "child" {
		t.Fatalf("copied child = %q, %v", data, err)
	}
}

func TestLocalCopyAskWaitsBeforeMutationAndResolvesOnce(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("new"))
	mustWriteFile(t, target, []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictAsk,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	if waiting.Conflicts == nil || waiting.Conflicts.Overwriteable != 1 || !waiting.HadUserPrompt {
		t.Fatalf("unexpected conflict summary: %#v", waiting.Conflicts)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "old" {
		t.Fatalf("target mutated before resolution: %q, %v", data, err)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwrite); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if data, err := os.ReadFile(target); err != nil || string(data) != "new" {
		t.Fatalf("overwrite result = %q, %v", data, err)
	}
	if terminal.Conflicts != nil {
		t.Fatalf("terminal conflict summary was retained: %#v", terminal.Conflicts)
	}
}

func TestLocalCopySkipAndIncompatibleConflictsCompleteWithErrors(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	mustMkdir(t, sourceDir)
	mustMkdir(t, targetDir)
	mustWriteFile(t, filepath.Join(sourceDir, "existing.txt"), []byte("new"))
	mustWriteFile(t, filepath.Join(targetDir, "existing.txt"), []byte("old"))
	mustMkdir(t, filepath.Join(sourceDir, "dir"))
	mustWriteFile(t, filepath.Join(sourceDir, "dir", "child.txt"), []byte("child"))
	mustWriteFile(t, filepath.Join(targetDir, "dir"), []byte("incompatible"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(sourceDir, "existing.txt")}, {Path: filepath.Join(sourceDir, "dir")}}},
		TargetPath: targetDir, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.SkippedFiles == 0 || terminal.Progress.SkippedDirs == 0 {
		t.Fatalf("unexpected conflict result: %#v", terminal)
	}
	if strings.Contains(joinIssueMessages(terminal.Issues), "Destination already exists.") {
		t.Fatalf("expected existing-file skip was recorded as an issue: %#v", terminal.Issues)
	}
	if data, _ := os.ReadFile(filepath.Join(targetDir, "existing.txt")); string(data) != "old" {
		t.Fatalf("skipped target changed: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(targetDir, "dir")); string(data) != "incompatible" {
		t.Fatalf("incompatible target changed: %q", data)
	}
}

func TestLocalCopyDirectoryMergeKeepsExistingMetadata(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, target)
	mustMkdir(t, filepath.Join(source, "merge"))
	mustMkdir(t, filepath.Join(target, "merge"))
	mustWriteFile(t, filepath.Join(source, "merge", "new.txt"), []byte("new"))
	oldTime := time.Unix(1_600_000_000, 0)
	if err := os.Chmod(filepath.Join(target, "merge"), 0o711); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(target, "merge"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(source, "merge")}}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("merge status = %s, issues=%#v", terminal.Status, terminal.Issues)
	}
	info, err := os.Stat(filepath.Join(target, "merge"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o711 {
		t.Fatalf("merged directory mode changed: mode=%o", info.Mode().Perm())
	}
}

func TestLocalCopyWarningOnlyMetadataCommitsAndAuditsCompleted(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("data"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.preserveExtendedMetadata = func(string, string, os.FileInfo) error {
		return errors.New("extended metadata unavailable")
	}
	browser.localCopyHooks.applyBasicMetadata = func(string, os.FileInfo, metadataFileOps) error {
		return errors.New("basic metadata unavailable")
	}
	browser.localCopyHooks.finalChtimes = func(string, time.Time, time.Time) error {
		return errors.New("final mtime unavailable")
	}

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || len(terminal.Issues) != 3 {
		t.Fatalf("warning-only result = %#v", terminal)
	}
	for _, issue := range terminal.Issues {
		if issue.Severity != OperationFailureSeverityWarning {
			t.Fatalf("metadata issue is not warning: %#v", issue)
		}
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "data" {
		t.Fatalf("warning copy was not committed: %q, %v", data, err)
	}
	waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool {
		return entry.Status == FileOperationStatusCompleted && entry.Totals.Files == 1 &&
			entry.Progress.CompletedFiles == 1 && len(entry.Issues) == 3
	})
}

func TestLocalCopyPrecommitFailuresPreserveExistingDestinationAndCleanTemp(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*Browser, string, string)
	}{
		{
			name: "source read",
			setup: func(browser *Browser, _, _ string) {
				browser.localCopyHooks.openSource = func(string) (io.ReadCloser, error) {
					return io.NopCloser(errorReader{err: errors.New("read failed")}), nil
				}
			},
		},
		{
			name: "destination close",
			setup: func(browser *Browser, _, target string) {
				browser.localCopyHooks.createTempFile = func(string) (io.WriteCloser, string, error) {
					file, tempPath, err := (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(target)
					return closeErrorWriteCloser{WriteCloser: file}, tempPath, err
				}
			},
		},
		{
			name: "expected size",
			setup: func(browser *Browser, _, _ string) {
				browser.localCopyHooks.openSource = func(string) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader("x")), nil
				}
			},
		},
		{
			name: "commit",
			setup: func(browser *Browser, _, _ string) {
				browser.localCopyHooks.commitReplace = func(string, string) error {
					return errors.New("commit failed")
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			target := filepath.Join(root, "target.txt")
			mustWriteFile(t, source, []byte("source payload"))
			mustWriteFile(t, target, []byte("original target"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			test.setup(browser, source, target)
			terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.FailedFiles != 1 {
				t.Fatalf("failure result = %#v", terminal)
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != "original target" {
				t.Fatalf("destination changed: %q, %v", data, err)
			}
			assertNoCopyTemps(t, root)
		})
	}
}

func TestLocalCopyCancelDuringStreamPreservesDestinationAndCleansTemp(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.bin")
	target := filepath.Join(root, "target.bin")
	mustWriteFile(t, source, make([]byte, 2*localCopyBufferSize))
	mustWriteFile(t, target, []byte("original"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		SpeedLimitBytes: 1024, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Progress.CompletedBytes > 0
	})
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if terminal.Progress.CompletedFiles != 0 {
		t.Fatalf("canceled copy committed a file: %#v", terminal.Progress)
	}
	if len(terminal.Issues) != 0 || terminal.Progress.FailedFiles != 0 {
		t.Fatalf("cancel was recorded as a failure: %#v, %#v", terminal.Issues, terminal.Progress)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "original" {
		t.Fatalf("canceled target changed: %q, %v", data, err)
	}
	assertNoCopyTemps(t, root)
}

func TestLocalCopyNoReplaceRaceLeavesAppearingTarget(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.renameNoReplace = func(_, targetPath string) error {
		mustWriteFile(t, targetPath, []byte("racer"))
		return os.ErrExist
	}
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors {
		t.Fatalf("race status = %s", terminal.Status)
	}
	if data, _ := os.ReadFile(target); string(data) != "racer" {
		t.Fatalf("appearing target was replaced: %q", data)
	}
	assertNoCopyTemps(t, root)
}

func TestLocalCopyRejectsSourceReplacementBeforeOpen(t *testing.T) {
	tests := []struct {
		name    string
		replace func(*testing.T, string)
	}{
		{
			name: "symlink",
			replace: func(t *testing.T, source string) {
				referent := filepath.Join(filepath.Dir(source), "referent.txt")
				mustWriteFile(t, referent, []byte("replacement"))
				replaceLocalTestPath(t, source, func() error {
					return os.Symlink(referent, source)
				})
			},
		},
		{
			name: "same-size regular file",
			replace: func(t *testing.T, source string) {
				replaceLocalTestPath(t, source, func() error {
					return os.WriteFile(source, []byte("second"), 0o600)
				})
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			target := filepath.Join(root, "target.txt")
			mustWriteFile(t, source, []byte("first!"))
			mustWriteFile(t, target, []byte("existing"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			browser.localCopyHooks.beforeSourceOpen = func(path string) {
				test.replace(t, path)
			}

			result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			assertLocalSourceChangedResult(t, result)
			assertFileContents(t, target, "existing")
			assertNoCopyTemps(t, root)
		})
	}
}

func TestLocalCopyRejectsOpenSourceSizeOrModtimeChange(t *testing.T) {
	tests := []struct {
		name   string
		change func(*testing.T, string)
	}{
		{
			name: "size",
			change: func(t *testing.T, source string) {
				file, err := os.OpenFile(source, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := file.WriteString("changed"); err != nil {
					t.Fatal(err)
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "modtime",
			change: func(t *testing.T, source string) {
				info, err := os.Lstat(source)
				if err != nil {
					t.Fatal(err)
				}
				changed := info.ModTime().Add(time.Hour)
				if err := os.Chtimes(source, changed, changed); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source.txt")
			target := filepath.Join(root, "target.txt")
			mustWriteFile(t, source, []byte("source payload"))
			mustWriteFile(t, target, []byte("existing"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			browser.localCopyHooks.beforeSourcePostValidate = func(path string) {
				test.change(t, path)
			}

			result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Behavior:   FileOperationBehavior{StrictSourceChecks: true},
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			assertLocalSourceChangedResult(t, result)
			assertFileContents(t, target, "existing")
			assertNoCopyTemps(t, root)
		})
	}
}

func TestLocalCopyRejectsSymlinkTargetChangeBeforeStaging(t *testing.T) {
	root := t.TempDir()
	firstTarget := filepath.Join(root, "first.txt")
	secondTarget := filepath.Join(root, "second.txt")
	source := filepath.Join(root, "source-link")
	target := filepath.Join(root, "target-link")
	mustWriteFile(t, firstTarget, []byte("first"))
	mustWriteFile(t, secondTarget, []byte("second"))
	mustWriteFile(t, target, []byte("existing"))
	if err := os.Symlink(firstTarget, source); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeSymlinkRead = func(path string) {
		replaceLocalTestPath(t, path, func() error {
			return os.Symlink(secondTarget, path)
		})
	}

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Behavior:   FileOperationBehavior{StrictSourceChecks: true},
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertLocalSourceChangedResult(t, result)
	assertFileContents(t, target, "existing")
	assertFileContents(t, secondTarget, "second")
	assertNoCopyTemps(t, root)
}

func TestLocalCopyRevalidatesSourceAroundPathMetadata(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, target, []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.preserveExtendedMetadata = func(path string, _ string, _ os.FileInfo) error {
		replaceLocalTestPath(t, path, func() error {
			return os.WriteFile(path, []byte("racer!"), 0o600)
		})
		return nil
	}

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Behavior:   FileOperationBehavior{StrictSourceChecks: true},
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertLocalSourceChangedResult(t, result)
	assertFileContents(t, target, "existing")
	assertNoCopyTemps(t, root)
}

func TestOperationFileOpsExclusiveRenameUnsupportedUsesSafeFallback(t *testing.T) {
	root := t.TempDir()
	tempPath := filepath.Join(root, ".target.rizek-tmp-test")
	targetPath := filepath.Join(root, "target")
	mustWriteFile(t, tempPath, []byte("new"))
	var fallbackCalls atomic.Int64
	ops := operationFileOps{
		policy: NewNormalFilesystemPolicy(),
		renameNoReplace: func(string, string) error {
			return unix.ENOTSUP
		},
		fileManagerNoReplace: func(oldPath string, newPath string) error {
			fallbackCalls.Add(1)
			return atomicRenameNoReplace(oldPath, newPath)
		},
	}
	if err := ops.commitNoReplace(tempPath, targetPath); err != nil {
		t.Fatal(err)
	}
	if fallbackCalls.Load() != 1 {
		t.Fatalf("fallback calls = %d, want 1", fallbackCalls.Load())
	}

	mustWriteFile(t, tempPath, []byte("newer"))
	err := ops.commitNoReplace(tempPath, targetPath)
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("collision error = %v, want exists", err)
	}
	if data, _ := os.ReadFile(targetPath); string(data) != "new" {
		t.Fatalf("fallback collision replaced target: %q", data)
	}
}

func TestLocalCopyFrozenSelectionAndSandboxPolicy(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("frozen"))
	manager := newVirtualResultManager(t.TempDir())
	policy := mustSandboxFilesystemPolicy(t, root)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, virtualResults: manager})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("copy-frozen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "source.txt", Path: source, Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: operationSelectionKindCopy,
	})
	if frozen.Reference == nil || frozen.Error != "" {
		t.Fatalf("freeze result = %#v", frozen)
	}
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{SelectionRef: frozen.Reference},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("sandbox frozen copy = %#v", terminal)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "frozen" {
		t.Fatalf("sandbox result = %q, %v", data, err)
	}

	outside := filepath.Join(t.TempDir(), "outside.txt")
	mustWriteFile(t, outside, []byte("outside"))
	linkSource := filepath.Join(root, "outside-link")
	linkTarget := filepath.Join(root, "copied-link")
	if err := os.Symlink(outside, linkSource); err != nil {
		t.Fatal(err)
	}
	linkTerminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: linkSource}}},
		TargetPath: linkTarget, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if linkTerminal.Status != FileOperationStatusCompleted {
		t.Fatalf("sandbox symlink copy = %#v", linkTerminal)
	}
	if copiedTarget, err := os.Readlink(linkTarget); err != nil || copiedTarget != outside {
		t.Fatalf("sandbox symlink target = %q, %v", copiedTarget, err)
	}
}

func TestLocalCopyValidationAndUnsupportedSources(t *testing.T) {
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	second := filepath.Join(root, "second.txt")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, second, []byte("second"))
	tests := []CopyOperationRequest{
		{Source: OperationSourceInput{Sources: []CopySource{{Path: source}, {Path: second}}}, TargetPath: filepath.Join(root, "exact"), ConflictPolicy: FileConflictSkip, Workers: 1, Queue: "-"},
		{Source: OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath("session", "/source")}}}, TargetPath: filepath.Join(root, "target"), ConflictPolicy: FileConflictSkip, Workers: 1, Queue: "-"},
		{Source: OperationSourceInput{Sources: []CopySource{{Path: source}}}, TargetPath: encodeRemotePath("session", "/target"), ConflictPolicy: FileConflictSkip, Workers: 1, Queue: "-"},
		{Source: OperationSourceInput{Sources: []CopySource{{Path: source}}}, TargetPath: filepath.Join(source, "below-a-file", "target"), ConflictPolicy: FileConflictSkip, Workers: 1, Queue: "-"},
		{Source: OperationSourceInput{Sources: []CopySource{{Path: source}}}, TargetPath: source, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: "-"},
	}
	for index, request := range tests {
		started, err := browser.StartCopyOperation(request)
		if err != nil {
			continue
		}
		terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusFailed)
		if terminal.Message == "" {
			t.Fatalf("case %d failed without a useful message", index)
		}
	}
}

func TestLocalCopyConflictExamplesAreBounded(t *testing.T) {
	sourceParent := t.TempDir()
	targetParent := t.TempDir()
	source := filepath.Join(sourceParent, "source")
	target := filepath.Join(targetParent, "source")
	mustMkdir(t, source)
	mustMkdir(t, target)
	for index := 0; index < fileOperationConflictExampleLimit+2; index++ {
		name := "file-" + string(rune('a'+index))
		mustWriteFile(t, filepath.Join(source, name), []byte("new"))
		mustWriteFile(t, filepath.Join(target, name), []byte("old"))
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: targetParent, TargetIsDirectory: true, ConflictPolicy: FileConflictAsk,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	if waiting.Conflicts == nil || len(waiting.Conflicts.Examples) != fileOperationConflictExampleLimit ||
		waiting.Conflicts.Omitted != 2 {
		t.Fatalf("conflict bounds = %#v", waiting.Conflicts)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictSkip); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if terminal.Progress.SkippedFiles != fileOperationConflictExampleLimit+2 ||
		len(terminal.Issues) != 0 || terminal.HadIssueOrError {
		t.Fatalf("expected skip result = %#v", terminal)
	}
}

func TestLocalCopyIssueCapAndShutdownMidCopy(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, target)
	for index := 0; index < fileOperationIssueLimit+3; index++ {
		name := "fifo-" + string(rune('a'+index))
		if err := unix.Mkfifo(filepath.Join(source, name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
		Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		len(terminal.Issues) != fileOperationIssueLimit || terminal.OmittedIssues != 3 {
		t.Fatalf("issue bounds = status %s issues %d omitted %d", terminal.Status, len(terminal.Issues), terminal.OmittedIssues)
	}
	waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool {
		return len(entry.Issues) == fileOperationIssueLimit && entry.OmittedIssues == 3
	})

	largeSource := filepath.Join(root, "large.bin")
	mustWriteFile(t, largeSource, make([]byte, 2*localCopyBufferSize))
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: largeSource}}},
		TargetPath: filepath.Join(root, "large-copy.bin"), ConflictPolicy: FileConflictSkip,
		SpeedLimitBytes: 1024, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Status == FileOperationStatusRunning
	})
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	if browser.fileOperation(started.OperationID) == nil {
		t.Fatal("shutdown unexpectedly removed attached terminal operation")
	}
	snapshot, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil || snapshot.Status != FileOperationStatusCanceled {
		t.Fatalf("shutdown result = %#v, %v", snapshot, err)
	}
}

func TestLocalCopyRealExecutorUsesLaneFIFOAndPauseResume(t *testing.T) {
	root := t.TempDir()
	firstSource := filepath.Join(root, "first.bin")
	secondSource := filepath.Join(root, "second.txt")
	mustWriteFile(t, firstSource, make([]byte, 2*localCopyBufferSize))
	mustWriteFile(t, secondSource, []byte("second"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	first, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: firstSource}}},
		TargetPath: filepath.Join(root, "first-copy.bin"), ConflictPolicy: FileConflictSkip,
		SpeedLimitBytes: 1024, Workers: 1, Queue: FileOperationQueueA,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, first.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Progress.CompletedBytes > 0
	})
	if _, err := browser.PauseFileOperation(first.OperationID); err != nil {
		t.Fatal(err)
	}
	paused := waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusPaused)

	second, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: secondSource}}},
		TargetPath: filepath.Join(root, "second-copy.txt"), ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueA,
	})
	if err != nil {
		t.Fatal(err)
	}
	queued := waitForCopySnapshot(t, browser, second.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Status == FileOperationStatusQueued && snapshot.QueuePosition > 0
	})
	if queued.QueuePosition != 1 || paused.Status != FileOperationStatusPaused {
		t.Fatalf("lane states: paused=%#v queued=%#v", paused, queued)
	}
	if _, err := browser.ResumeFileOperation(first.OperationID); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.CancelFileOperation(first.OperationID); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, first.OperationID, FileOperationStatusCanceled)
	secondTerminal := waitForFileOperationStatus(t, browser, second.OperationID, FileOperationStatusCompleted)
	if secondTerminal.Progress.CompletedFiles != 1 {
		t.Fatalf("second lane copy did not run: %#v", secondTerminal)
	}
}

type errorReader struct{ err error }

func (reader errorReader) Read([]byte) (int, error) { return 0, reader.err }

type firstDataWriteGate struct {
	io.WriteCloser
	afterWrite func()
}

func (writer *firstDataWriteGate) Write(payload []byte) (int, error) {
	written, err := writer.WriteCloser.Write(payload)
	if written > 0 && writer.afterWrite != nil {
		writer.afterWrite()
	}
	return written, err
}

type closeErrorWriteCloser struct{ io.WriteCloser }

func (closer closeErrorWriteCloser) Close() error {
	return errors.Join(closer.WriteCloser.Close(), errors.New("close failed"))
}

func newLocalCopyTestBrowser(t *testing.T, policy *FilesystemPolicy) *Browser {
	t.Helper()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})
	t.Cleanup(func() { _ = browser.Close() })
	return browser
}

func startAndWaitLocalCopy(t *testing.T, browser *Browser, request CopyOperationRequest) FileOperationSnapshot {
	t.Helper()
	started, err := browser.StartCopyOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	return waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return fileOperationStatusTerminal(snapshot.Status)
	})
}

func waitForCopySnapshot(t *testing.T, browser *Browser, operationID string, accept func(FileOperationSnapshot) bool) FileOperationSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err := browser.GetFileOperationSnapshot(operationID)
		if err == nil && accept(snapshot) {
			return snapshot
		}
		time.Sleep(time.Millisecond)
	}
	snapshot, err := browser.GetFileOperationSnapshot(operationID)
	t.Fatalf("copy snapshot did not reach expected state: %#v, %v", snapshot, err)
	return FileOperationSnapshot{}
}

func waitForCopyAudit(t *testing.T, browser *Browser, operationID string, accept func(OperationAuditEntry) bool) OperationAuditEntry {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range browser.ListOperationAudits() {
			if entry.OperationID == operationID && accept(entry) {
				return entry
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("copy audit %q did not reach expected state", operationID)
	return OperationAuditEntry{}
}

func assertNoCopyTemps(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(entry.Name(), ".rizek-tmp-") {
			t.Errorf("temporary copy sibling remains: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func replaceLocalTestPath(t *testing.T, path string, createReplacement func() error) {
	t.Helper()
	if err := os.Rename(path, path+".planned"); err != nil {
		t.Fatal(err)
	}
	if err := createReplacement(); err != nil {
		t.Fatal(err)
	}
}

func assertLocalSourceChangedResult(t *testing.T, result FileOperationSnapshot) {
	t.Helper()
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.FailedFiles != 1 ||
		len(result.Issues) == 0 ||
		result.Issues[len(result.Issues)-1].Message != errLocalSourceChanged.Error() {
		t.Fatalf("source-change result = %#v", result)
	}
}

// Bound a missing checkpoint so a broken worker reports a failure instead of
// hanging the suite. Tests must also defer release of their worker gate.
func waitForOperationTestGate(t *testing.T, reached <-chan struct{}) {
	t.Helper()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("operation did not reach the expected test checkpoint")
	}
}

func TestCopyMergesIntoADirectoryThatAppearsBetweenCheckAndMkdir(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "tree")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "sub"))
	mustWriteFile(t, filepath.Join(source, "sub", "a.txt"), []byte("payload"))
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	}

	// A network filesystem can report the directory missing and then refuse
	// to create it because it exists.
	browser.localCopyHooks.beforeDirectoryCreate = func(path string) {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	merged := startAndWaitLocalCopy(t, browser, request)
	if merged.Status != FileOperationStatusCompleted || len(merged.Issues) != 0 {
		t.Fatalf("merge into raced directory = %#v", merged)
	}
	assertFileContents(t, filepath.Join(target, "tree", "sub", "a.txt"), "payload")

	// A link that takes the name is never merged through.
	if err := os.RemoveAll(filepath.Join(target, "tree")); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(root, "elsewhere")
	mustMkdir(t, elsewhere)
	browser.localCopyHooks.beforeDirectoryCreate = func(path string) {
		if filepath.Base(path) == "tree" {
			if err := os.Symlink(elsewhere, path); err != nil {
				t.Fatal(err)
			}
		}
	}
	linked := startAndWaitLocalCopy(t, browser, request)
	if len(linked.Issues) == 0 {
		t.Fatalf("raced link was accepted = %#v", linked)
	}
	if entries, err := os.ReadDir(elsewhere); err != nil || len(entries) != 0 {
		t.Fatalf("copied through the link: %v, %v", entries, err)
	}
}
