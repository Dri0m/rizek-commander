package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// countingRemoteFS counts requests and can fail chosen ones.
type countingRemoteFS struct {
	remoteFileSystem
	mu     sync.Mutex
	counts map[string]int
	fail   func(op string, call int, paths ...string) error
}

func newCountingRemoteFS(root string, posixRename bool) *countingRemoteFS {
	return &countingRemoteFS{
		remoteFileSystem: localRemoteFS{root: root, supportsPosixRename: posixRename},
		counts:           map[string]int{},
	}
}

func (fsys *countingRemoteFS) note(op string, paths ...string) error {
	fsys.mu.Lock()
	fsys.counts[op]++
	call, fail := fsys.counts[op], fsys.fail
	fsys.mu.Unlock()
	if fail != nil {
		return fail(op, call, paths...)
	}
	return nil
}

func (fsys *countingRemoteFS) count(op string) int {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()
	return fsys.counts[op]
}

func (fsys *countingRemoteFS) reset() {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()
	fsys.counts = map[string]int{}
}

func (fsys *countingRemoteFS) ReadDir(ctx context.Context, name string) ([]fs.FileInfo, error) {
	if err := fsys.note("readdir", name); err != nil {
		return nil, err
	}
	return fsys.remoteFileSystem.ReadDir(ctx, name)
}

func (fsys *countingRemoteFS) Lstat(ctx context.Context, name string) (fs.FileInfo, error) {
	if err := fsys.note("lstat", name); err != nil {
		return nil, err
	}
	return fsys.remoteFileSystem.Lstat(ctx, name)
}

func (fsys *countingRemoteFS) ReadLink(ctx context.Context, name string) (string, error) {
	if err := fsys.note("readlink", name); err != nil {
		return "", err
	}
	return fsys.remoteFileSystem.ReadLink(ctx, name)
}

func (fsys *countingRemoteFS) Remove(ctx context.Context, name string) error {
	if err := fsys.note("remove", name); err != nil {
		return err
	}
	return fsys.remoteFileSystem.Remove(ctx, name)
}

func (fsys *countingRemoteFS) RemoveDirectory(ctx context.Context, name string) error {
	if err := fsys.note("rmdir", name); err != nil {
		return err
	}
	return fsys.remoteFileSystem.RemoveDirectory(ctx, name)
}

func (fsys *countingRemoteFS) RenameNoReplace(ctx context.Context, from string, to string) error {
	if err := fsys.note("rename", from, to); err != nil {
		return err
	}
	return fsys.remoteFileSystem.RenameNoReplace(ctx, from, to)
}

func backupSiblings(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), operationBackupPrefix) || strings.HasPrefix(entry.Name(), operationTempPrefix) {
			names = append(names, entry.Name())
		}
	}
	return names
}

func backupSwapFixture(t *testing.T, profile SFTPProfile) (*Browser, *countingRemoteFS, CopyOperationRequest, string) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "file.txt")
	remoteRoot := filepath.Join(root, "remote")
	mustMkdir(t, remoteRoot)
	mustWriteFile(t, source, []byte("new"))
	mustWriteFile(t, filepath.Join(remoteRoot, "file.txt"), []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remoteFS := newCountingRemoteFS(remoteRoot, false)
	remote := browser.registerRemoteSession(profile, "/", remoteFS)
	return browser, remoteFS, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	}, remoteRoot
}

func backupSwapProfile() SFTPProfile {
	profile := testSFTPProfile()
	profile.OverwriteWithoutAtomicRename = SFTPOverwriteReplaceViaBackup
	return profile
}

func TestSFTPOverwriteWithoutPosixRenameIsRefusedByDefault(t *testing.T) {
	browser, _, request, remoteRoot := backupSwapFixture(t, testSFTPProfile())

	result := startAndWaitLocalCopy(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(result.Issues), "cannot safely replace") {
		t.Fatalf("default profile = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "old")
}

func TestSFTPOverwriteViaBackupWhenProfileOptsIn(t *testing.T) {
	browser, _, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())

	result := startAndWaitLocalCopy(t, browser, request)
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("backup swap = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "new")
	if left := backupSiblings(t, remoteRoot); len(left) != 0 {
		t.Fatalf("siblings left behind: %v", left)
	}
}

func TestSFTPOverwriteViaBackupFromPromptForOneOperation(t *testing.T) {
	browser, _, request, remoteRoot := backupSwapFixture(t, testSFTPProfile())
	request.ConflictPolicy = FileConflictAsk
	started, err := browser.StartCopyOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	if waiting.Conflicts == nil || waiting.Conflicts.OverwriteUnavailable != 1 {
		t.Fatalf("summary = %#v", waiting.Conflicts)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwriteNonAtomic); err != nil {
		t.Fatal(err)
	}
	result := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if len(result.Issues) != 0 {
		t.Fatalf("issues = %#v", result.Issues)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "new")
}

func TestSFTPOverwriteViaBackupFailureAtEachStep(t *testing.T) {
	isBackup := func(name string) bool { return strings.HasPrefix(filepath.Base(name), operationBackupPrefix) }
	t.Run("moving the old file aside fails", func(t *testing.T) {
		browser, remoteFS, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())
		remoteFS.fail = func(op string, _ int, paths ...string) error {
			if op == "rename" && isBackup(paths[1]) {
				return errors.New("denied")
			}
			return nil
		}
		result := startAndWaitLocalCopy(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 {
			t.Fatalf("result = %#v", result)
		}
		assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "old")
		if left := backupSiblings(t, remoteRoot); len(left) != 0 {
			t.Fatalf("siblings left behind: %v", left)
		}
	})
	t.Run("placing the new file fails and the old one is put back", func(t *testing.T) {
		browser, remoteFS, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())
		remoteFS.fail = func(op string, _ int, paths ...string) error {
			if op == "rename" && !isBackup(paths[0]) && !isBackup(paths[1]) {
				return errors.New("denied")
			}
			return nil
		}
		result := startAndWaitLocalCopy(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 {
			t.Fatalf("result = %#v", result)
		}
		assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "old")
		if left := backupSiblings(t, remoteRoot); len(left) != 0 {
			t.Fatalf("siblings left behind: %v", left)
		}
	})
	t.Run("neither rename works and the old version stays as the backup", func(t *testing.T) {
		browser, remoteFS, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())
		remoteFS.fail = func(op string, call int, _ ...string) error {
			if op == "rename" && call > 1 {
				return errors.New("denied")
			}
			return nil
		}
		result := startAndWaitLocalCopy(t, browser, request)
		left := backupSiblings(t, remoteRoot)
		if result.Status != FileOperationStatusCompletedWithErrors || len(left) != 1 || !isBackup(left[0]) ||
			!strings.Contains(joinIssueMessages(result.Issues), left[0]) {
			t.Fatalf("result = %#v, siblings = %v", result, left)
		}
		assertFileContents(t, filepath.Join(remoteRoot, left[0]), "old")
		assertPathMissing(t, filepath.Join(remoteRoot, "file.txt"))
	})
	t.Run("removing the backup fails with a warning", func(t *testing.T) {
		browser, remoteFS, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())
		remoteFS.fail = func(op string, _ int, paths ...string) error {
			if op == "remove" && isBackup(paths[0]) {
				return errors.New("denied")
			}
			return nil
		}
		result := startAndWaitLocalCopy(t, browser, request)
		left := backupSiblings(t, remoteRoot)
		if result.Progress.CompletedFiles != 1 || result.Progress.FailedFiles != 0 || len(left) != 1 ||
			len(result.Issues) != 1 || result.Issues[0].Severity != OperationFailureSeverityWarning ||
			!strings.Contains(result.Issues[0].Message, left[0]) {
			t.Fatalf("result = %#v, siblings = %v", result, left)
		}
		assertFileContents(t, filepath.Join(remoteRoot, "file.txt"), "new")
		assertFileContents(t, filepath.Join(remoteRoot, left[0]), "old")
	})
}

func TestSFTPDeleteUsesOneRequestPerEntryUnlessStrict(t *testing.T) {
	for _, strict := range []bool{false, true} {
		remoteRoot := t.TempDir()
		for _, dir := range []string{"tree", "tree/sub"} {
			mustMkdir(t, filepath.Join(remoteRoot, dir))
		}
		for _, name := range []string{"tree/a", "tree/b", "tree/sub/c", "tree/sub/d"} {
			mustWriteFile(t, filepath.Join(remoteRoot, name), []byte("x"))
		}
		if err := os.Symlink("a", filepath.Join(remoteRoot, "tree", "link")); err != nil {
			t.Fatal(err)
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remoteFS := newCountingRemoteFS(remoteRoot, true)
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
		started, err := browser.StartDeleteOperation(DeleteOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(remote.info.SessionID, "/tree")}}},
			Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
			Behavior: FileOperationBehavior{StrictSourceChecks: strict},
		})
		if err != nil {
			t.Fatal(err)
		}
		result := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
		if result.Progress.CompletedFiles != 5 || result.Progress.CompletedDirs != 2 {
			t.Fatalf("strict=%v delete = %#v", strict, result)
		}
		assertPathMissing(t, filepath.Join(remoteRoot, "tree"))
		// 5 leaves and 2 directories. Planning inspects the root and the one
		// listed directory; strict mode adds one check per entry.
		wantLstat, wantReadlink := 2, 0
		if strict {
			wantLstat, wantReadlink = 2+7, 2
		}
		if remoteFS.count("remove") != 5 || remoteFS.count("rmdir") != 2 || remoteFS.count("readdir") != 2 ||
			remoteFS.count("lstat") != wantLstat || remoteFS.count("readlink") != wantReadlink {
			t.Fatalf("strict=%v requests = %v", strict, remoteFS.counts)
		}
	}
}

func TestSFTPCopyPlanningListsTargetDirectoriesOnce(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "tree")
	remoteRoot := filepath.Join(root, "remote")
	for _, dir := range []string{source, filepath.Join(source, "new"), remoteRoot, filepath.Join(remoteRoot, "tree")} {
		mustMkdir(t, dir)
	}
	for _, name := range []string{"a", "b", "c", "new/d", "new/e"} {
		mustWriteFile(t, filepath.Join(source, name), []byte("incoming"))
	}
	mustWriteFile(t, filepath.Join(remoteRoot, "tree", "a"), []byte("existing"))
	// Differs only in case from an incoming name: inspected, not assumed absent.
	mustWriteFile(t, filepath.Join(remoteRoot, "tree", "B"), []byte("other case"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remoteFS := newCountingRemoteFS(remoteRoot, true)
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictAsk, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Planning is over when the one question is asked.
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	planned := map[string]int{"lstat": remoteFS.count("lstat"), "readdir": remoteFS.count("readdir")}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictSkip); err != nil {
		t.Fatal(err)
	}
	result := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	if result.Progress.SkippedFiles < 1 {
		t.Fatalf("copy = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "tree", "a"), "existing")
	assertFileContents(t, filepath.Join(remoteRoot, "tree", "c"), "incoming")
	assertFileContents(t, filepath.Join(remoteRoot, "tree", "new", "e"), "incoming")
	// One listing of the existing target directory; the absent "new" and its
	// children cost nothing. Lstat: the target root checks, "tree", and "b".
	if planned["readdir"] != 1 || planned["lstat"] > 5 {
		t.Fatalf("planning requests = %v", planned)
	}
}

func TestSFTPMoveToAnotherSpellingOfItselfKeepsTheFile(t *testing.T) {
	for _, posix := range []bool{true, false} {
		for _, allOrNothing := range []bool{true, false} {
			remoteRoot := t.TempDir()
			mustWriteFile(t, filepath.Join(remoteRoot, "report.txt"), []byte("payload"))
			if _, err := os.Stat(filepath.Join(remoteRoot, "REPORT.TXT")); err != nil {
				t.Skip("needs a case-insensitive filesystem")
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(backupSwapProfile(), "/", localRemoteFS{root: remoteRoot, supportsPosixRename: posix})
			request := moveRequest(encodeRemotePath(remote.info.SessionID, "/report.txt"), encodeRemotePath(remote.info.SessionID, "/Report.txt"))
			request.ConflictPolicy = FileConflictOverwrite
			request.Behavior = FileOperationBehavior{KeepPartiallyMovedRoots: allOrNothing}

			result := startAndWaitLocalMove(t, browser, request)
			assertFileContents(t, filepath.Join(remoteRoot, "report.txt"), "payload")
			if posix {
				names, err := os.ReadDir(remoteRoot)
				if err != nil || len(names) != 1 || names[0].Name() != "Report.txt" || result.Status != FileOperationStatusCompleted {
					t.Fatalf("posix=%v allOrNothing=%v: %v, %v, %#v", posix, allOrNothing, names, err, result)
				}
			}
		}
	}
}

func TestSFTPOverwriteViaBackupPutsBackWhatIsNotAFile(t *testing.T) {
	browser, remoteFS, request, remoteRoot := backupSwapFixture(t, backupSwapProfile())
	swapped := false
	remoteFS.fail = func(op string, _ int, paths ...string) error {
		if op == "rename" && !swapped {
			// The target turns into a folder between inspection and the move aside.
			swapped = true
			if err := os.Remove(filepath.Join(remoteRoot, "file.txt")); err != nil {
				t.Error(err)
			}
			mustMkdir(t, filepath.Join(remoteRoot, "file.txt"))
			mustWriteFile(t, filepath.Join(remoteRoot, "file.txt", "inner"), []byte("inner"))
		}
		return nil
	}

	result := startAndWaitLocalCopy(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "file.txt", "inner"), "inner")
	if left := backupSiblings(t, remoteRoot); len(left) != 0 {
		t.Fatalf("siblings left behind: %v", left)
	}
}
