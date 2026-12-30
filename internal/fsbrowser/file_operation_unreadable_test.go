package fsbrowser

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unreadableTree builds
//
//	tree/ok.txt
//	tree/sub/deep.txt
//	tree/locked/secret.txt   (locked cannot be listed)
//	tree/noexec/child.txt    (noexec can be listed, its children cannot be inspected)
func unreadableTree(t *testing.T, root string) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission-based fixtures do not work as root")
	}
	tree := filepath.Join(root, "tree")
	for _, name := range []string{"sub", "locked", "noexec"} {
		if err := os.MkdirAll(filepath.Join(tree, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(tree, "ok.txt"), []byte("ok"))
	mustWriteFile(t, filepath.Join(tree, "sub", "deep.txt"), []byte("deep"))
	mustWriteFile(t, filepath.Join(tree, "locked", "secret.txt"), []byte("secret"))
	mustWriteFile(t, filepath.Join(tree, "noexec", "child.txt"), []byte("child"))
	locked, noexec := filepath.Join(tree, "locked"), filepath.Join(tree, "noexec")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(noexec, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(locked, 0o755)
		_ = os.Chmod(noexec, 0o755)
	})
	return tree
}

func unreadableIssuePaths(snapshot FileOperationSnapshot) []string {
	var paths []string
	for _, issue := range snapshot.Issues {
		if issue.Stage == OperationFailureStageReadSource && strings.HasPrefix(issue.Message, "Could not be read") {
			paths = append(paths, issue.Path)
		}
	}
	return paths
}

func assertPathState(t *testing.T, path string, wantExists bool) {
	t.Helper()
	_, err := os.Lstat(path)
	if wantExists && err != nil {
		t.Fatalf("%s should exist: %v", path, err)
	}
	if !wantExists && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s should not exist: %v", path, err)
	}
}

func TestLocalCopySkipsUnreadableEntriesAndContinues(t *testing.T) {
	root := t.TempDir()
	tree := unreadableTree(t, root)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	target := filepath.Join(root, "copied")

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: tree, Kind: string(FileKindDirectory)}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors {
		t.Fatalf("copy with unreadable entries = %#v", terminal)
	}
	if terminal.Progress.FailedDirs != 1 || terminal.Progress.FailedFiles != 1 ||
		terminal.Progress.CompletedFiles != 2 || terminal.Progress.CompletedDirs != 3 {
		t.Fatalf("progress = %#v, totals = %#v", terminal.Progress, terminal.Totals)
	}
	paths := unreadableIssuePaths(terminal)
	if len(paths) != 2 || len(terminal.Issues) != 2 {
		t.Fatalf("issues = %#v", terminal.Issues)
	}
	for _, issue := range terminal.Issues {
		if strings.Contains(issue.Message, tree) {
			t.Fatalf("issue message repeats the path: %q", issue.Message)
		}
	}
	assertPathState(t, filepath.Join(target, "ok.txt"), true)
	assertPathState(t, filepath.Join(target, "sub", "deep.txt"), true)
	// The copied directory carries the source mode; open it up to look inside.
	if err := os.Chmod(filepath.Join(target, "noexec"), 0o755); err != nil {
		t.Fatal(err)
	}
	assertPathState(t, filepath.Join(target, "noexec", "child.txt"), false)
	// An unlistable directory must not appear as an empty, finished-looking folder.
	assertPathState(t, filepath.Join(target, "locked"), false)

	abortTarget := filepath.Join(root, "aborted")
	aborted := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: tree, Kind: string(FileKindDirectory)}}},
		TargetPath: abortTarget, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		Behavior: FileOperationBehavior{UnreadableSources: UnreadableSourcesAbort},
	})
	if aborted.Status != FileOperationStatusFailed {
		t.Fatalf("abort setting = %#v", aborted)
	}
	assertPathState(t, abortTarget, false)
}

func TestLocalCopyUninspectableRootFailsAloneOnlyAmongSeveral(t *testing.T) {
	root := t.TempDir()
	present := filepath.Join(root, "present.txt")
	missing := filepath.Join(root, "missing.txt")
	mustWriteFile(t, present, []byte("present"))
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: present, Kind: string(FileKindRegular)}, {Path: missing, Kind: string(FileKindRegular)},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || terminal.Progress.CompletedFiles != 1 ||
		terminal.Progress.FailedFiles != 1 || len(unreadableIssuePaths(terminal)) != 1 {
		t.Fatalf("several roots, one missing = %#v", terminal)
	}
	assertPathState(t, filepath.Join(target, "present.txt"), true)

	only := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: missing, Kind: string(FileKindRegular)}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if only.Status != FileOperationStatusFailed {
		t.Fatalf("only root missing = %#v", only)
	}
}

func TestLocalMoveKeepsOnlyUnreadableEntriesInSource(t *testing.T) {
	root := t.TempDir()
	tree := unreadableTree(t, root)
	other := filepath.Join(root, "other.txt")
	mustWriteFile(t, other, []byte("other"))
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }

	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: tree, Kind: string(FileKindDirectory)}, {Path: other, Kind: string(FileKindRegular)},
			{Path: filepath.Join(root, "missing.txt"), Kind: string(FileKindRegular)},
		}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || len(unreadableIssuePaths(terminal)) != 3 {
		t.Fatalf("move with unreadable entries = %#v", terminal)
	}
	// Everything that was moved is gone from the source; only the unreadable
	// entries and the folders above them stay.
	assertPathState(t, other, false)
	assertPathState(t, filepath.Join(target, "other.txt"), true)
	assertPathState(t, filepath.Join(tree, "ok.txt"), false)
	assertPathState(t, filepath.Join(tree, "sub"), false)
	assertPathState(t, filepath.Join(tree, "locked"), true)
	assertPathState(t, filepath.Join(target, "tree", "ok.txt"), true)
	assertPathState(t, filepath.Join(target, "tree", "sub", "deep.txt"), true)
}

func TestLocalPermanentDeleteKeepsUnreadableEntryAndItsAncestors(t *testing.T) {
	root := t.TempDir()
	tree := unreadableTree(t, root)
	browser := newLocalDeleteTestBrowser(t, root, nil)

	aborted := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: tree, Kind: string(FileKindDirectory)}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
		Behavior: FileOperationBehavior{UnreadableSources: UnreadableSourcesAbort},
	})
	if aborted.Status != FileOperationStatusFailed {
		t.Fatalf("abort setting = %#v", aborted)
	}
	assertPathState(t, filepath.Join(tree, "ok.txt"), true)

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: tree, Kind: string(FileKindDirectory)}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors {
		t.Fatalf("delete with unreadable entries = %#v", terminal)
	}
	// Only the two unreadable entries are reported; tree stays without its own issue.
	if len(terminal.Issues) != 2 || len(unreadableIssuePaths(terminal)) != 2 {
		t.Fatalf("issues = %#v", terminal.Issues)
	}
	if terminal.Progress.CompletedFiles != 2 || terminal.Progress.CompletedDirs != 1 ||
		terminal.Progress.FailedDirs != 3 {
		t.Fatalf("progress = %#v, totals = %#v", terminal.Progress, terminal.Totals)
	}
	assertPathState(t, filepath.Join(tree, "ok.txt"), false)
	assertPathState(t, filepath.Join(tree, "sub"), false)
	assertPathState(t, filepath.Join(tree, "locked"), true)
	assertPathState(t, filepath.Join(tree, "noexec"), true)
	assertPathState(t, tree, true)
}

func TestSFTPCopyAndDeleteSkipUnreadableRemoteDirectory(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	tree := unreadableTree(t, remoteRoot)
	dialer := &scriptedRemoteDialer{root: remoteRoot}
	browser, session := openScriptedRemoteBrowser(t, localRoot, dialer)
	defer browser.Close()
	remoteTree := encodeRemotePath(session.SessionID, "/tree")
	target := filepath.Join(localRoot, "downloaded")

	copied := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: remoteTree, Kind: string(FileKindDirectory)}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if copied.Status != FileOperationStatusCompletedWithErrors || len(unreadableIssuePaths(copied)) == 0 {
		t.Fatalf("SFTP copy with unreadable directory = %#v", copied)
	}
	for _, issue := range copied.Issues {
		if strings.Contains(issue.Message, remoteRoot) {
			t.Fatalf("issue exposes the server-side path: %q", issue.Message)
		}
	}
	assertPathState(t, filepath.Join(target, "ok.txt"), true)
	assertPathState(t, filepath.Join(target, "sub", "deep.txt"), true)
	assertPathState(t, filepath.Join(target, "locked"), false)

	deleted := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: remoteTree, Kind: string(FileKindDirectory)}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
	})
	if deleted.Status != FileOperationStatusCompletedWithErrors || len(unreadableIssuePaths(deleted)) == 0 ||
		len(unreadableIssuePaths(deleted)) != len(deleted.Issues) {
		t.Fatalf("SFTP delete with unreadable directory = %#v", deleted)
	}
	assertPathState(t, filepath.Join(tree, "ok.txt"), false)
	assertPathState(t, filepath.Join(tree, "sub"), false)
	assertPathState(t, filepath.Join(tree, "locked"), true)
	assertPathState(t, tree, true)
}

func TestArchiveCreationAbortsOnUnreadableInputUnlessSkipIsSelected(t *testing.T) {
	root := t.TempDir()
	tree := unreadableTree(t, root)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: tree, Name: "tree", Kind: string(FileKindDirectory)}}},
		TargetPath: filepath.Join(root, "default.zip"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	}

	aborted := startAndWaitArchiveCreation(t, browser, request)
	if aborted.Status != FileOperationStatusFailed {
		t.Fatalf("default Compress with unreadable input = %#v", aborted)
	}
	assertPathState(t, request.TargetPath, false)

	request.TargetPath = filepath.Join(root, "skip.zip")
	request.Behavior = FileOperationBehavior{UnreadableSources: UnreadableSourcesSkip}
	skipped := startAndWaitArchiveCreation(t, browser, request)
	if skipped.Status != FileOperationStatusCompletedWithErrors ||
		skipped.Message != "2 items could not be read and are not in the archive." ||
		len(unreadableIssuePaths(skipped)) != 2 || skipped.Progress.FailedFiles != 2 {
		t.Fatalf("skip Compress with unreadable input = %#v", skipped)
	}
	reader, err := zip.OpenReader(request.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	names := map[string]bool{}
	for _, file := range reader.File {
		names[strings.TrimSuffix(file.Name, "/")] = true
	}
	if !names["tree/ok.txt"] || !names["tree/sub/deep.txt"] || !names["tree/noexec"] || names["tree/locked"] || names["tree/noexec/child.txt"] {
		t.Fatalf("archive entries = %v", names)
	}
}
