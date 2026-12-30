package fsbrowser

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func mergeMoveFixture(t *testing.T) (root string, source string, targetParent string) {
	t.Helper()
	root = t.TempDir()
	source = filepath.Join(root, "from", "tree")
	targetParent = filepath.Join(root, "to")
	for _, dir := range []string{
		filepath.Join(root, "from"), source, filepath.Join(source, "new-dir"), filepath.Join(source, "shared"),
		targetParent, filepath.Join(targetParent, "tree"), filepath.Join(targetParent, "tree", "shared"),
	} {
		mustMkdir(t, dir)
	}
	mustWriteFile(t, filepath.Join(source, "conflict.txt"), []byte("new"))
	mustWriteFile(t, filepath.Join(source, "added.txt"), []byte("added"))
	mustWriteFile(t, filepath.Join(source, "new-dir", "inner.txt"), []byte("inner"))
	mustWriteFile(t, filepath.Join(source, "shared", "deep.txt"), []byte("deep"))
	mustWriteFile(t, filepath.Join(targetParent, "tree", "conflict.txt"), []byte("old"))
	return root, source, targetParent
}

func TestLocalMergeMoveOnOneDeviceRenamesEveryEntryWithoutWritingData(t *testing.T) {
	_, source, targetParent := mergeMoveFixture(t)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.createTempFile = func(path string) (io.WriteCloser, string, error) {
		t.Errorf("merge Move on one device wrote data for %s", path)
		return nil, "", errors.New("unexpected data write")
	}
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true
	request.ConflictPolicy = FileConflictOverwrite

	result := startAndWaitLocalMove(t, browser, request)
	// tree and shared are merged; new-dir is renamed whole, so its file is
	// never planned on its own.
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 ||
		result.Totals.Dirs != 3 || result.Totals.Files != 3 ||
		result.Progress.CompletedDirs != 3 || result.Progress.CompletedFiles != 3 ||
		result.Progress.CompletedBytes != result.Totals.Bytes {
		t.Fatalf("merge Move by rename = %#v", result)
	}
	assertPathMissing(t, source)
	target := filepath.Join(targetParent, "tree")
	assertFileContents(t, filepath.Join(target, "conflict.txt"), "new")
	assertFileContents(t, filepath.Join(target, "added.txt"), "added")
	assertFileContents(t, filepath.Join(target, "new-dir", "inner.txt"), "inner")
	assertFileContents(t, filepath.Join(target, "shared", "deep.txt"), "deep")
}

func TestLocalCopyDeleteMoveRemovesMovedEntriesAndKeepsSkippedOnes(t *testing.T) {
	_, source, targetParent := mergeMoveFixture(t)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || result.Progress.SkippedFiles != 1 ||
		len(result.Issues) != 1 || !strings.HasPrefix(result.Issues[0].Message, "1 item was left in the source") {
		t.Fatalf("skip-existing Move = %#v", result)
	}
	assertFileContents(t, filepath.Join(source, "conflict.txt"), "new")
	assertPathMissing(t, filepath.Join(source, "added.txt"))
	assertPathMissing(t, filepath.Join(source, "new-dir"))
	assertPathMissing(t, filepath.Join(source, "shared"))
	target := filepath.Join(targetParent, "tree")
	assertFileContents(t, filepath.Join(target, "conflict.txt"), "old")
	assertFileContents(t, filepath.Join(target, "new-dir", "inner.txt"), "inner")
	assertFileContents(t, filepath.Join(target, "shared", "deep.txt"), "deep")
}

func TestLocalMoveKeepPartiallyMovedRootsKeepsWholeSource(t *testing.T) {
	_, source, targetParent := mergeMoveFixture(t)
	// On one device as well: nothing is renamed away entry by entry.
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true
	request.Behavior = FileOperationBehavior{KeepPartiallyMovedRoots: true}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || result.Progress.SkippedFiles != 1 || len(result.Issues) != 0 {
		t.Fatalf("all-or-nothing Move = %#v", result)
	}
	assertFileContents(t, filepath.Join(source, "added.txt"), "added")
	assertFileContents(t, filepath.Join(source, "new-dir", "inner.txt"), "inner")
	assertFileContents(t, filepath.Join(targetParent, "tree", "added.txt"), "added")
}

func TestLocalMoveDoesNotRemoveEmptySourceFolderThatWasNotCreated(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "from", "tree")
	targetParent := filepath.Join(root, "to")
	for _, dir := range []string{filepath.Join(root, "from"), source, filepath.Join(source, "empty"), targetParent, filepath.Join(targetParent, "tree")} {
		mustMkdir(t, dir)
	}
	// A file where the empty folder should go: the folder cannot be created.
	mustWriteFile(t, filepath.Join(targetParent, "tree", "empty"), []byte("in the way"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors {
		t.Fatalf("Move with a blocked folder = %#v", result)
	}
	if info, err := os.Lstat(filepath.Join(source, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty source folder was removed although it was not moved: %v", err)
	}
}

func TestSFTPSameSessionMergeMoveRenamesEntries(t *testing.T) {
	remoteRoot := t.TempDir()
	for _, dir := range []string{"from", "from/tree", "from/tree/new-dir", "to", "to/tree"} {
		mustMkdir(t, filepath.Join(remoteRoot, dir))
	}
	mustWriteFile(t, filepath.Join(remoteRoot, "from/tree/conflict.txt"), []byte("new"))
	mustWriteFile(t, filepath.Join(remoteRoot, "from/tree/added.txt"), []byte("added"))
	mustWriteFile(t, filepath.Join(remoteRoot, "from/tree/new-dir/inner.txt"), []byte("inner"))
	mustWriteFile(t, filepath.Join(remoteRoot, "to/tree/conflict.txt"), []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remoteFS.openReadHook = func(remotePath string, file remoteFile) (remoteFile, error) {
		t.Errorf("same-session merge Move read %s", remotePath)
		return file, nil
	}
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

	result := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(remote.info.SessionID, "/from/tree")}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/to"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || result.Progress.SkippedFiles != 1 ||
		result.Progress.CompletedFiles != 1 || result.Progress.CompletedDirs != 2 {
		t.Fatalf("same-session merge Move = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "from/tree/conflict.txt"), "new")
	assertPathMissing(t, filepath.Join(remoteRoot, "from/tree/added.txt"))
	assertPathMissing(t, filepath.Join(remoteRoot, "from/tree/new-dir"))
	assertFileContents(t, filepath.Join(remoteRoot, "to/tree/conflict.txt"), "old")
	assertFileContents(t, filepath.Join(remoteRoot, "to/tree/added.txt"), "added")
	assertFileContents(t, filepath.Join(remoteRoot, "to/tree/new-dir/inner.txt"), "inner")
}

func TestLocalMergeMoveDoesNotReplaceFileWithSpecialFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "from", "tree")
	targetParent := filepath.Join(root, "to")
	for _, dir := range []string{filepath.Join(root, "from"), source, targetParent, filepath.Join(targetParent, "tree")} {
		mustMkdir(t, dir)
	}
	if err := syscall.Mkfifo(filepath.Join(source, "x"), 0o600); err != nil {
		t.Skip(err)
	}
	mustWriteFile(t, filepath.Join(targetParent, "tree", "x"), []byte("regular"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := moveRequest(source, targetParent)
	request.TargetIsDirectory = true
	request.ConflictPolicy = FileConflictOverwrite

	startAndWaitLocalMove(t, browser, request)
	assertFileContents(t, filepath.Join(targetParent, "tree", "x"), "regular")
	if _, err := os.Lstat(filepath.Join(source, "x")); err != nil {
		t.Fatalf("special source should stay: %v", err)
	}
}
