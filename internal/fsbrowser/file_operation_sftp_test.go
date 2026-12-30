package fsbrowser

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func TestLocalRemoteFSFileOperationPrimitives(t *testing.T) {
	root := t.TempDir()
	remote := localRemoteFS{root: root, supportsPosixRename: true}
	ctx := context.Background()

	if err := remote.Mkdir(ctx, "/dir", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := remote.Symlink(ctx, "../target", "/dir/link"); err != nil {
		t.Fatal(err)
	}
	if target, err := remote.ReadLink(ctx, "/dir/link"); err != nil || target != "../target" {
		t.Fatalf("ReadLink = %q, %v", target, err)
	}
	if err := remote.Remove(ctx, "/dir/link"); err != nil {
		t.Fatal(err)
	}
	file, err := remote.OpenFile(ctx, "/dir/file", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("payload")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if file, err := remote.OpenFile(ctx, "/dir/file", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); !errors.Is(err, os.ErrExist) {
		if file != nil {
			_ = file.Close()
		}
		t.Fatalf("exclusive OpenFile collision = %v", err)
	}
	if err := remote.RemoveDirectory(ctx, "/dir"); err == nil {
		t.Fatal("RemoveDirectory removed a non-empty directory")
	}
	modified := time.Unix(1_700_000_000, 0)
	if err := remote.Chmod(ctx, "/dir/file", 0o640); err != nil {
		t.Fatal(err)
	}
	if err := remote.Chtimes(ctx, "/dir/file", modified, modified); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "replacement"), []byte("new"))
	if err := remote.RenameReplace(ctx, "/replacement", "/dir/file"); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, filepath.Join(root, "dir", "file"), "new")
	if err := remote.Remove(ctx, "/dir/file"); err != nil {
		t.Fatal(err)
	}
	if err := remote.RemoveDirectory(ctx, "/dir"); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if file, err := remote.OpenFile(ctx, "/escape/outside.txt", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		_ = file.Close()
		t.Fatal("fake SFTP followed an escaping parent symlink")
	}
	if _, err := os.Lstat(filepath.Join(outside, "outside.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fake SFTP escape created outside file: %v", err)
	}
}

func TestControlledSFTPServerRenameParentAndPrimitiveContracts(t *testing.T) {
	root := t.TempDir()
	serverPath := "/usr/libexec/sftp-server"
	if _, err := os.Stat(serverPath); err != nil {
		t.Skipf("controlled OpenSSH sftp-server is unavailable: %v", err)
	}
	command := exec.Command(serverPath)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	client, err := sftp.NewClientPipe(stdout, stdin)
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatal(err)
	}
	remote := &sftpRemoteFS{client: client}
	t.Cleanup(func() {
		_ = remote.Close()
		_ = command.Wait()
	})
	ctx := context.Background()
	missingFile := filepath.Join(root, "missing", "file")
	if file, err := remote.OpenFile(ctx, missingFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		_ = file.Close()
		t.Fatal("controlled SFTP OpenFile created a missing parent")
	}
	if err := remote.Mkdir(ctx, filepath.Join(root, "missing"), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := remote.OpenFile(ctx, missingFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(missingFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("controlled SFTP created file mode = %v, %v; want 0600 while open", info, err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if file, err := remote.OpenFile(ctx, missingFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		_ = file.Close()
		t.Fatal("controlled SFTP ignored exclusive-create collision")
	}

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	registered := browser.registerRemoteSession(testSFTPProfile(), "/", remote)
	remoteParent := encodeRemotePath(registered.info.SessionID, root)
	if created := browser.CreateDirectory(remoteParent, "made"); created.Error != "" {
		t.Fatalf("controlled CreateDirectory = %#v", created)
	}
	if existing := browser.CreateDirectory(remoteParent, "made"); !existing.AlreadyExists ||
		existing.Error != `A file or directory named "made" already exists.` {
		t.Fatalf("controlled CreateDirectory on an existing name = %#v", existing)
	}

	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, target, []byte("target"))
	if err := remote.RenameNoReplace(ctx, source, target); err == nil {
		t.Fatal("standard SFTP Rename replaced an existing destination")
	}
	assertFileContents(t, source, "source")
	assertFileContents(t, target, "target")
	if !remote.SupportsPosixRename() {
		t.Fatal("controlled server did not advertise POSIX rename")
	}
	if err := remote.RenameReplace(ctx, source, target); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, target, "source")

	link := filepath.Join(root, "link")
	if err := remote.Symlink(ctx, "target", link); err != nil {
		t.Fatal(err)
	}
	if got, err := remote.ReadLink(ctx, link); err != nil || got != "target" {
		t.Fatalf("controlled ReadLink = %q, %v", got, err)
	}
	if err := remote.Remove(ctx, link); err != nil {
		t.Fatal(err)
	}
	if err := remote.Chmod(ctx, target, 0o640); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(1_700_000_000, 0)
	if err := remote.Chtimes(ctx, target, modified, modified); err != nil {
		t.Fatal(err)
	}
	if err := remote.RemoveDirectory(ctx, filepath.Join(root, "missing")); err == nil {
		t.Fatal("controlled RemoveDirectory removed a non-empty directory")
	}
	if err := remote.Remove(ctx, missingFile); err != nil {
		t.Fatal(err)
	}
	if err := remote.RemoveDirectory(ctx, filepath.Join(root, "missing")); err != nil {
		t.Fatal(err)
	}
}

func TestSFTPCopyAllLocalRemoteDirectionsAndWorkerCap(t *testing.T) {
	localRoot := t.TempDir()
	firstRemoteRoot := t.TempDir()
	secondRemoteRoot := t.TempDir()
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	first := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: firstRemoteRoot})
	second := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: secondRemoteRoot})

	localSource := filepath.Join(localRoot, "upload.txt")
	mustWriteFile(t, localSource, []byte("upload"))
	upload := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: localSource}}},
		TargetPath:     encodeRemotePath(first.info.SessionID, "/upload.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 8, Queue: FileOperationQueueImmediate,
	})
	if upload.Status != FileOperationStatusCompleted || upload.RequestedWorkers != 8 || upload.EffectiveWorkers != 8 {
		t.Fatalf("upload snapshot = %#v", upload)
	}
	assertFileContents(t, filepath.Join(firstRemoteRoot, "upload.txt"), "upload")

	downloadPath := filepath.Join(localRoot, "download.txt")
	download := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(first.info.SessionID, "/upload.txt")}}},
		TargetPath: downloadPath, ConflictPolicy: FileConflictSkip,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if download.Status != FileOperationStatusCompleted {
		t.Fatalf("download snapshot = %#v", download)
	}
	assertFileContents(t, downloadPath, "upload")

	sameSession := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(first.info.SessionID, "/upload.txt")}}},
		TargetPath:     encodeRemotePath(first.info.SessionID, "/same-session.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if sameSession.Status != FileOperationStatusCompleted {
		t.Fatalf("same-session copy = %#v", sameSession)
	}
	assertFileContents(t, filepath.Join(firstRemoteRoot, "same-session.txt"), "upload")

	differentSession := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(first.info.SessionID, "/upload.txt")}}},
		TargetPath:     encodeRemotePath(second.info.SessionID, "/different-session.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if differentSession.Status != FileOperationStatusCompleted {
		t.Fatalf("different-session copy = %#v", differentSession)
	}
	assertFileContents(t, filepath.Join(secondRemoteRoot, "different-session.txt"), "upload")

	mustMkdir(t, filepath.Join(firstRemoteRoot, "remote-tree"))
	mustWriteFile(t, filepath.Join(firstRemoteRoot, "remote-tree", "nested.txt"), []byte("nested"))
	if err := os.Symlink("nested.txt", filepath.Join(firstRemoteRoot, "remote-tree", "link")); err != nil {
		t.Fatal(err)
	}
	treeTarget := filepath.Join(localRoot, "downloaded-tree")
	tree := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(first.info.SessionID, "/remote-tree")}}},
		TargetPath: treeTarget, ConflictPolicy: FileConflictSkip,
		Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if tree.Status != FileOperationStatusCompleted {
		t.Fatalf("remote tree download = %#v", tree)
	}
	assertFileContents(t, filepath.Join(treeTarget, "nested.txt"), "nested")
	if target, err := os.Readlink(filepath.Join(treeTarget, "link")); err != nil || target != "nested.txt" {
		t.Fatalf("downloaded remote symlink = %q, %v", target, err)
	}
}

func TestSFTPCopyExpectedExistingSkipCompletesWithoutIssues(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "source.txt")
	mustWriteFile(t, source, []byte("new"))
	mustWriteFile(t, filepath.Join(remoteRoot, "target.txt"), []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/target.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.Progress.SkippedFiles != 1 ||
		len(terminal.Issues) != 0 || terminal.HadIssueOrError {
		t.Fatalf("expected SFTP skip result = %#v", terminal)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "target.txt"), "old")
}

func TestSFTPCopyIgnoresDisplayNameForTargetAuthority(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "remote-source.txt"), []byte("download"))
	localSource := filepath.Join(localRoot, "local-source.txt")
	mustWriteFile(t, localSource, []byte("upload"))
	localTarget := filepath.Join(localRoot, "local-target")
	mustMkdir(t, localTarget)
	mustMkdir(t, filepath.Join(remoteRoot, "remote-target"))

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})

	download := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/remote-source.txt"),
			Name: "../renderer-escape",
		}}},
		TargetPath: localTarget, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if download.Status != FileOperationStatusCompleted {
		t.Fatalf("download with hostile display name = %#v", download)
	}
	assertFileContents(t, filepath.Join(localTarget, "remote-source.txt"), "download")
	assertPathMissing(t, filepath.Join(localRoot, "renderer-escape"))

	upload := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: localSource, Name: "stale-name.txt",
		}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/remote-target"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if upload.Status != FileOperationStatusCompleted {
		t.Fatalf("upload with stale display name = %#v", upload)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "remote-target", "local-source.txt"), "upload")
	assertPathMissing(t, filepath.Join(remoteRoot, "remote-target", "stale-name.txt"))

	mustWriteFile(t, filepath.Join(remoteRoot, "move-source.txt"), []byte("move"))
	moved := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/move-source.txt"),
			Name: "../move-escape",
		}}},
		TargetPath: localTarget, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if moved.Status != FileOperationStatusCompleted {
		t.Fatalf("move with hostile display name = %#v", moved)
	}
	assertFileContents(t, filepath.Join(localTarget, "move-source.txt"), "move")
	assertPathMissing(t, filepath.Join(remoteRoot, "move-source.txt"))
	assertPathMissing(t, filepath.Join(localRoot, "move-escape"))

	mustWriteFile(t, filepath.Join(remoteRoot, "native-source.txt"), []byte("native"))
	mustMkdir(t, filepath.Join(remoteRoot, "native-target"))
	native := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/native-source.txt"),
			Name: "../native-escape",
		}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/native-target"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if native.Status != FileOperationStatusCompleted {
		t.Fatalf("native move with hostile display name = %#v", native)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "native-target", "native-source.txt"), "native")
	assertPathMissing(t, filepath.Join(remoteRoot, "native-source.txt"))
}

func TestSFTPCopyRejectsRemoteRootIntoFolder(t *testing.T) {
	for _, operation := range []string{"copy", "move"} {
		t.Run(operation, func(t *testing.T) {
			localRoot := t.TempDir()
			remoteRoot := t.TempDir()
			mustWriteFile(t, filepath.Join(remoteRoot, "kept.txt"), []byte("kept"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
			target := filepath.Join(localRoot, "not-created")
			source := OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(remote.info.SessionID, "/"), Name: "renderer-root",
			}}}

			var terminal FileOperationSnapshot
			if operation == "copy" {
				terminal = startAndWaitLocalCopy(t, browser, CopyOperationRequest{
					Source: source, TargetPath: target, TargetIsDirectory: true,
					ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
				})
			} else {
				terminal = startAndWaitLocalMove(t, browser, MoveOperationRequest{
					Source: source, TargetPath: target, TargetIsDirectory: true,
					ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
				})
			}
			if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "no usable name") {
				t.Fatalf("%s remote root = %#v", operation, terminal)
			}
			assertPathMissing(t, target)
			assertFileContents(t, filepath.Join(remoteRoot, "kept.txt"), "kept")
		})
	}
}

func TestSFTPCopyLocalTargetsRemainWithinPerSourceRoot(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	firstRoot := filepath.Join(selected, "first")
	secondRoot := filepath.Join(selected, "second")
	plan := &fileOperationPlan{}
	if err := setLocalFinalRoot(plan, 0, plannedCopyEndpoint{}, selected, plannedCopyEndpoint{}, firstRoot, true); err != nil {
		t.Fatal(err)
	}
	if err := setLocalFinalRoot(plan, 1, plannedCopyEndpoint{}, selected, plannedCopyEndpoint{}, secondRoot, true); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []plannedLocalEntry{
		{RootID: 0, TargetPath: firstRoot},
		{RootID: 0, TargetPath: filepath.Join(firstRoot, "nested", "file.txt")},
		{RootID: 1, TargetPath: filepath.Join(secondRoot, "file.txt")},
	} {
		if err := validateLocalFinalPath(plan, entry); err != nil {
			t.Fatalf("valid entry %#v: %v", entry, err)
		}
	}
	for _, entry := range []plannedLocalEntry{
		{RootID: 0, TargetPath: filepath.Join(secondRoot, "crossed.txt")},
		{RootID: 1, TargetPath: filepath.Join(selected, "escaped.txt")},
		{RootID: 2, TargetPath: filepath.Join(selected, "missing-root.txt")},
	} {
		if !errors.Is(validateLocalFinalPath(plan, entry), errLocalCopyTargetOutsideRoot) {
			t.Fatalf("escaped entry %#v was accepted", entry)
		}
	}
	if err := setLocalFinalRoot(&fileOperationPlan{}, 0, plannedCopyEndpoint{}, selected, plannedCopyEndpoint{}, selected, true); !errors.Is(err, errLocalCopyTargetOutsideRoot) {
		t.Fatalf("Into-folder root equal to selected folder error = %v", err)
	}
	exact := &fileOperationPlan{}
	if err := setLocalFinalRoot(exact, 0, plannedCopyEndpoint{}, firstRoot, plannedCopyEndpoint{}, firstRoot, false); err != nil {
		t.Fatalf("Exact-target root = %v", err)
	}
	if err := setLocalFinalRoot(&fileOperationPlan{}, 0, plannedCopyEndpoint{}, firstRoot, plannedCopyEndpoint{}, secondRoot, false); !errors.Is(err, errLocalCopyTargetOutsideRoot) {
		t.Fatalf("mismatched Exact-target root error = %v", err)
	}
	for _, source := range []CopySource{
		{Path: "/"},
		{Path: encodeRemotePath("session", "/")},
		{Path: archiveVirtualPath("session", "")},
	} {
		if _, err := operationCopySourceLeaf(source); err == nil {
			t.Fatalf("no-leaf source %#v was accepted", source)
		}
	}
}

func TestSFTPCopyExactTargetAllowsValidatedTempSibling(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "file.txt"), []byte("file"))
	if err := os.Symlink("file.txt", filepath.Join(remoteRoot, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})

	for _, name := range []string{"file.txt", "link"} {
		target := filepath.Join(localRoot, "exact-"+name)
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(remote.info.SessionID, "/"+name),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("Exact-target %s = %#v", name, terminal)
		}
		if name == "link" {
			if got, err := os.Readlink(target); err != nil || got != "file.txt" {
				t.Fatalf("Exact-target symlink = %q, %v", got, err)
			}
		} else {
			assertFileContents(t, target, "file")
		}
	}
	assertNoCopyTemps(t, localRoot)
}

func TestSFTPMoveExecutionRejectsUnrelatedTempAndPreservesSourceDestination(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	sourcePath := filepath.Join(remoteRoot, "source.txt")
	mustWriteFile(t, sourcePath, []byte("source"))
	target := filepath.Join(localRoot, "target.txt")
	mustWriteFile(t, target, []byte("old"))
	unrelatedDirectory := filepath.Join(localRoot, "unrelated")
	mustMkdir(t, unrelatedDirectory)
	unrelatedTemp := filepath.Join(unrelatedDirectory, "staged.tmp")

	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	browser.localCopyHooks.createTempFile = func(string) (io.WriteCloser, string, error) {
		file, err := os.OpenFile(unrelatedTemp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		return file, unrelatedTemp, err
	}
	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(terminal.Issues), errLocalCopyTempNotSibling.Error()) {
		t.Fatalf("unrelated staged path = %#v", terminal)
	}
	assertFileContents(t, sourcePath, "source")
	assertFileContents(t, target, "old")
	assertPathMissing(t, unrelatedTemp)

	entry := plannedLocalEntry{TargetPath: target}
	if err := validateLocalTempSibling(entry, target, plannedCopyEndpoint{}, target); !errors.Is(err, errLocalCopyTempNotSibling) {
		t.Fatalf("temp equal to final error = %v", err)
	}
}

func TestSFTPCopyExecutionRejectsEscapedTargetAtMutationBoundaries(t *testing.T) {
	newSession := func() *fileOperationSession {
		return &fileOperationSession{
			pause: newOperationPauseGate(),
			now:   time.Now,
			snapshotValue: FileOperationSnapshot{
				Status: FileOperationStatusRunning,
			},
		}
	}

	t.Run("target-folder", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("source"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
		provider, err := newSliceOperationSourceProvider([]CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}})
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(localRoot, "not-created")
		plan, err := browser.buildSFTPCopyPlan(context.Background(), CopyOperationRequest{
			TargetPath: target, TargetIsDirectory: true,
			ConflictPolicy: FileConflictSkip, Workers: 1,
		}, provider)
		if err != nil {
			t.Fatal(err)
		}
		plan.localFinalRoots[0] = filepath.Join(localRoot, "wrong-parent", "source.txt")
		err = browser.executeSFTPCopyPlan(context.Background(), newSession(), CopyOperationRequest{
			TargetPath: target, TargetIsDirectory: true,
			ConflictPolicy: FileConflictSkip, Workers: 1,
		}, plan)
		if !errors.Is(err, errLocalCopyTargetOutsideRoot) {
			t.Fatalf("corrupt target-folder plan error = %v", err)
		}
		assertPathMissing(t, target)
	})

	t.Run("directory-and-metadata", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustMkdir(t, filepath.Join(remoteRoot, "tree"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
		target := filepath.Join(localRoot, "target")
		provider, err := newSliceOperationSourceProvider([]CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/tree"),
		}})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := browser.buildSFTPCopyPlan(context.Background(), CopyOperationRequest{
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1,
		}, provider)
		if err != nil {
			t.Fatal(err)
		}
		escaped := filepath.Join(localRoot, "escaped-directory")
		plan.Directories[0].TargetPath = escaped
		session := newSession()
		if err := browser.executeSFTPCopyPlan(context.Background(), session, CopyOperationRequest{
			TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1,
		}, plan); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(joinIssueMessages(session.snapshot().Issues), errLocalCopyTargetOutsideRoot.Error()) {
			t.Fatalf("directory boundary issues = %#v", session.snapshot().Issues)
		}
		assertPathMissing(t, escaped)

		plan.Directories[0].TargetPath = target
		plan.DirectoryMetadata[0].TargetPath = filepath.Join(localRoot, "escaped-metadata")
		if err := validateLocalFinalPath(plan, plan.DirectoryMetadata[0]); !errors.Is(err, errLocalCopyTargetOutsideRoot) {
			t.Fatalf("metadata boundary error = %v", err)
		}
		assertPathMissing(t, filepath.Join(localRoot, "escaped-metadata"))
	})

	t.Run("staging-and-commit", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("source"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
		target := filepath.Join(localRoot, "target.txt")
		mustWriteFile(t, target, []byte("old"))
		provider, err := newSliceOperationSourceProvider([]CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := browser.buildSFTPCopyPlan(context.Background(), CopyOperationRequest{
			TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1,
		}, provider)
		if err != nil {
			t.Fatal(err)
		}
		escaped := filepath.Join(localRoot, "escaped-file.txt")
		plan.Transfers[0].TargetPath = escaped
		session := newSession()
		if err := browser.executeSFTPCopyPlan(context.Background(), session, CopyOperationRequest{
			TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1,
		}, plan); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(joinIssueMessages(session.snapshot().Issues), errLocalCopyTargetOutsideRoot.Error()) {
			t.Fatalf("staging boundary issues = %#v", session.snapshot().Issues)
		}
		assertFileContents(t, target, "old")
		assertPathMissing(t, escaped)
		assertNoCopyTemps(t, localRoot)
	})
}

func TestSFTPConsumersRejectUnsafeProviderChildBeforeMutation(t *testing.T) {
	newFixture := func(t *testing.T) (*Browser, *remoteSession, *providerNameRemoteFS, string, string) {
		t.Helper()
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustMkdir(t, filepath.Join(remoteRoot, "source"))
		info := remoteProviderTestInfo(t, false)
		remoteFS := &providerNameRemoteFS{
			localRemoteFS: localRemoteFS{root: remoteRoot},
			entries:       []fs.FileInfo{namedRemoteProviderInfo{FileInfo: info, name: ".."}},
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		session := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
		return browser, session, remoteFS, localRoot, remoteRoot
	}

	t.Run("copy", func(t *testing.T) {
		browser, session, remoteFS, localRoot, remoteRoot := newFixture(t)
		target := filepath.Join(localRoot, "copied")
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP Copy = %#v", terminal)
		}
		assertPathMissing(t, target)
		if _, err := os.Stat(filepath.Join(remoteRoot, "source")); err != nil {
			t.Fatalf("source changed after rejected Copy: %v", err)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected Copy made %d remote mutations", remoteFS.mutationCount())
		}
	})

	t.Run("move", func(t *testing.T) {
		browser, session, remoteFS, localRoot, remoteRoot := newFixture(t)
		target := filepath.Join(localRoot, "moved")
		terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP Move = %#v", terminal)
		}
		assertPathMissing(t, target)
		if _, err := os.Stat(filepath.Join(remoteRoot, "source")); err != nil {
			t.Fatalf("source changed after rejected Move: %v", err)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected Move made %d remote mutations", remoteFS.mutationCount())
		}
	})

	t.Run("delete", func(t *testing.T) {
		browser, session, remoteFS, _, remoteRoot := newFixture(t)
		terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			Queue: FileOperationQueueImmediate,
			Mode:  DeleteModePermanent,
		})
		if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP Delete = %#v", terminal)
		}
		if _, err := os.Stat(filepath.Join(remoteRoot, "source")); err != nil {
			t.Fatalf("source changed after rejected Delete: %v", err)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected Delete made %d remote mutations", remoteFS.mutationCount())
		}
	})

	t.Run("search", func(t *testing.T) {
		browser, session, remoteFS, _, _ := newFixture(t)
		start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(session.info.SessionID, "/source")))
		terminal := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
		if terminal.MatchCount != 0 || terminal.ScannedFiles != 0 || !strings.Contains(terminal.Error, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP Search = %#v", terminal)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected Search made %d remote mutations", remoteFS.mutationCount())
		}
	})

	t.Run("flat-view", func(t *testing.T) {
		browser, session, remoteFS, _, _ := newFixture(t)
		start := browser.StartFlatView(FlatViewRequest{Path: encodeRemotePath(session.info.SessionID, "/source")})
		terminal := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusFailed)
		if terminal.CountedEntries != 0 || !strings.Contains(terminal.Error, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP Flat View = %#v", terminal)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected Flat View made %d remote mutations", remoteFS.mutationCount())
		}
	})

	t.Run("directory-size", func(t *testing.T) {
		browser, session, remoteFS, _, _ := newFixture(t)
		start := browser.StartDirectorySizeCount(encodeRemotePath(session.info.SessionID, "/source"))
		terminal := waitForDirectorySizeTerminal(t, browser, start.SessionID)
		if terminal.Bytes != 0 || terminal.Files != 0 || terminal.Dirs != 0 || !strings.Contains(terminal.Warning, errUnsafeRemoteProviderName.Error()) {
			t.Fatalf("unsafe SFTP directory size = %#v", terminal)
		}
		if remoteFS.mutationCount() != 0 {
			t.Fatalf("rejected directory size made %d remote mutations", remoteFS.mutationCount())
		}
	})
}

func TestSFTPCopyDirectorySymlinkAndOverwriteCapability(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "tree")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "empty"))
	mustWriteFile(t, filepath.Join(source, "file.txt"), []byte("new"))
	if err := os.Symlink("../outside", filepath.Join(source, "link")); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(remoteRoot, "target"))
	mustMkdir(t, filepath.Join(remoteRoot, "target", "tree"))
	mustWriteFile(t, filepath.Join(remoteRoot, "target", "tree", "file.txt"), []byte("old"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})

	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/target"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictAsk, Workers: 4, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Status == FileOperationStatusWaitingConflict || fileOperationStatusTerminal(snapshot.Status)
	})
	if waiting.Status != FileOperationStatusWaitingConflict {
		t.Fatalf("copy did not wait for conflicts: %#v", waiting)
	}
	if waiting.Conflicts == nil || waiting.Conflicts.OverwriteUnavailable != 1 {
		t.Fatalf("overwrite-unavailable summary = %#v", waiting.Conflicts)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwrite); err != nil {
		t.Fatal(err)
	}
	terminal := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompletedWithErrors)
	assertFileContents(t, filepath.Join(remoteRoot, "target", "tree", "file.txt"), "old")
	if info, err := os.Stat(filepath.Join(remoteRoot, "target", "tree", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("remote empty directory = %v, %v", info, err)
	}
	if got, err := os.Readlink(filepath.Join(remoteRoot, "target", "tree", "link")); err != nil || got != "../outside" {
		t.Fatalf("remote symlink = %q, %v", got, err)
	}
	if !strings.Contains(joinIssueMessages(terminal.Issues), "cannot safely replace") {
		t.Fatalf("missing safe-replacement issue: %#v", terminal.Issues)
	}

	posixRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(posixRoot, "target.txt"), []byte("old"))
	posix := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: posixRoot, supportsPosixRename: true})
	sourceFile := filepath.Join(localRoot, "source.txt")
	mustWriteFile(t, sourceFile, []byte("new"))
	overwritten := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: sourceFile}}},
		TargetPath:     encodeRemotePath(posix.info.SessionID, "/target.txt"),
		ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if overwritten.Status != FileOperationStatusCompleted {
		t.Fatalf("POSIX overwrite = %#v", overwritten)
	}
	assertFileContents(t, filepath.Join(posixRoot, "target.txt"), "new")
}

func TestSFTPCopyCreatesMissingRemoteAncestorAndRedactsPlanningErrors(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	localSource := filepath.Join(localRoot, "source.txt")
	mustWriteFile(t, localSource, []byte("payload"))
	dialer := &scriptedRemoteDialer{root: remoteRoot}
	browser, session := openScriptedRemoteBrowser(t, localRoot, dialer)
	defer browser.Close()

	missing := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: localSource}}},
		TargetPath:     encodeRemotePath(session.SessionID, "/missing/target.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if missing.Status != FileOperationStatusCompleted || missing.Message != "Created folder /missing." {
		t.Fatalf("missing remote ancestor = %#v", missing)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "missing", "target.txt"), "payload")

	mustMkdir(t, filepath.Join(remoteRoot, "tree"))
	dialer.failReadDirErr = errors.New("sftp://tester:hunter2@fixture.local/private")
	redacted := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(session.SessionID, "/tree")}}},
		TargetPath: filepath.Join(localRoot, "target"), ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
		Behavior: FileOperationBehavior{UnreadableSources: UnreadableSourcesAbort},
	})
	if redacted.Status != FileOperationStatusFailed {
		t.Fatalf("redacted planning failure = %#v", redacted)
	}
	if strings.Contains(redacted.Message, "hunter2") || strings.Contains(redacted.Message, "tester@") {
		t.Fatalf("planning error exposed credentials: %q", redacted.Message)
	}
}

func TestSFTPCopyRetriesOnlyExclusiveTempNameCollision(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "source.txt")
	mustWriteFile(t, source, []byte("payload"))
	dialer := &scriptedRemoteDialer{root: remoteRoot, failStageCollisionOnce: true}
	browser, session := openScriptedRemoteBrowser(t, localRoot, dialer)
	defer browser.Close()

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath:     encodeRemotePath(session.SessionID, "/target.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || dialer.openFileCalls != 2 {
		t.Fatalf("temp collision result = %#v, calls=%d", terminal, dialer.openFileCalls)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "target.txt"), "payload")
}

func TestSFTPCopyStopsSchedulingAfterConnectionLoss(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	first := filepath.Join(localRoot, "first.txt")
	second := filepath.Join(localRoot, "second.txt")
	mustWriteFile(t, first, []byte("first"))
	mustWriteFile(t, second, []byte("second"))
	dialer := &scriptedRemoteDialer{root: remoteRoot, failOpenFileCount: 1}
	browser, session := openScriptedRemoteBrowser(t, localRoot, dialer)
	defer browser.Close()

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: encodeRemotePath(session.SessionID, "/"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors || dialer.openFileCalls != 1 {
		t.Fatalf("connection-loss result = %#v, open calls=%d", terminal, dialer.openFileCalls)
	}
	if terminal.Progress.FailedFiles != 2 ||
		!strings.Contains(joinIssueMessages(terminal.Issues), "1 remaining SFTP copy items were not scheduled") {
		t.Fatalf("unscheduled copy items were not reported: %#v, %#v", terminal.Progress, terminal.Issues)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "first.txt"))
	assertPathMissing(t, filepath.Join(remoteRoot, "second.txt"))
}

func TestSFTPCopyCancelDuringStreamCleansRemoteTemp(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "source.bin")
	mustWriteFile(t, source, make([]byte, 2*localCopyBufferSize))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/target.bin"), ConflictPolicy: FileConflictSkip,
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
	if len(terminal.Issues) != 0 || terminal.Progress.FailedFiles != 0 || terminal.Progress.CompletedFiles != 0 {
		t.Fatalf("canceled SFTP copy = %#v, %#v", terminal.Issues, terminal.Progress)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "target.bin"))
	assertNoCopyTemps(t, remoteRoot)
}

type commitHookRemoteFS struct {
	localRemoteFS
	afterCommit func()
}

func (fsys commitHookRemoteFS) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	err := fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath)
	if err == nil && fsys.afterCommit != nil {
		fsys.afterCommit()
	}
	return err
}

func TestSFTPMoveLocalSourceChangedAfterCopyKeepsSource(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "source.txt")
	mustWriteFile(t, source, []byte("planned"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", commitHookRemoteFS{
		localRemoteFS: localRemoteFS{root: remoteRoot},
		afterCommit:   func() { mustWriteFile(t, source, []byte("edited after the copy was committed")) },
	})

	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source:         OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/target.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(terminal.Issues), "Changed after it was copied") {
		t.Fatalf("move of a source edited after its copy = %#v", terminal)
	}
	assertFileContents(t, source, "edited after the copy was committed")
	assertFileContents(t, filepath.Join(remoteRoot, "target.txt"), "planned")
}

func TestSFTPMoveSameSessionUsesRootOnlyRenameAndDoesNotFallback(t *testing.T) {
	remoteRoot := t.TempDir()
	mustMkdir(t, filepath.Join(remoteRoot, "tree"))
	mustWriteFile(t, filepath.Join(remoteRoot, "tree", "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remoteFS := &recordingMoveRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/tree"),
		}}},
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/renamed-tree"),
		ConflictPolicy: FileConflictSkip, Workers: 8, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted ||
		terminal.EffectiveWorkers != 1 ||
		remoteFS.renameCalls != 1 ||
		remoteFS.readDirCalls != 0 {
		t.Fatalf("native SFTP move = %#v, rename=%d readDir=%d", terminal, remoteFS.renameCalls, remoteFS.readDirCalls)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "tree"))
	assertFileContents(t, filepath.Join(remoteRoot, "renamed-tree", "child.txt"), "child")

	mustWriteFile(t, filepath.Join(remoteRoot, "ambiguous.txt"), []byte("source"))
	mustWriteFile(t, filepath.Join(remoteRoot, "unscheduled.txt"), []byte("second"))
	mustMkdir(t, filepath.Join(remoteRoot, "blocked-target"))
	remoteFS.renameErr = errors.New("connection lost after rename request")
	failed := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: encodeRemotePath(remote.info.SessionID, "/ambiguous.txt")},
			{Path: encodeRemotePath(remote.info.SessionID, "/unscheduled.txt")},
		}},
		TargetPath:        encodeRemotePath(remote.info.SessionID, "/blocked-target"),
		TargetIsDirectory: true,
		ConflictPolicy:    FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if failed.Status != FileOperationStatusCompletedWithErrors ||
		remoteFS.renameCalls != 2 ||
		remoteFS.openCalls != 0 ||
		remoteFS.removeCalls != 0 ||
		failed.Progress.FailedFiles != 2 ||
		!strings.Contains(joinIssueMessages(failed.Issues), "not scheduled") {
		t.Fatalf("ambiguous SFTP rename retried destructively: %#v, fs=%#v", failed, remoteFS)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "ambiguous.txt"), "source")
	assertFileContents(t, filepath.Join(remoteRoot, "unscheduled.txt"), "second")
	assertPathMissing(t, filepath.Join(remoteRoot, "blocked-target", "ambiguous.txt"))
	assertPathMissing(t, filepath.Join(remoteRoot, "blocked-target", "unscheduled.txt"))
}

func TestSFTPMoveCrossSessionCopyDeleteAndSourceRemovalFailure(t *testing.T) {
	localRoot := t.TempDir()
	firstRoot := t.TempDir()
	secondRoot := t.TempDir()
	mustMkdir(t, filepath.Join(firstRoot, "tree"))
	mustWriteFile(t, filepath.Join(firstRoot, "tree", "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	firstFS := &recordingMoveRemoteFS{localRemoteFS: localRemoteFS{root: firstRoot}}
	first := browser.registerRemoteSession(testSFTPProfile(), "/", firstFS)
	second := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: secondRoot})

	completed := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(first.info.SessionID, "/tree"),
		}}},
		TargetPath:     encodeRemotePath(second.info.SessionID, "/tree"),
		ConflictPolicy: FileConflictSkip, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if completed.Status != FileOperationStatusCompleted {
		t.Fatalf("cross-session move = %#v", completed)
	}
	assertPathMissing(t, filepath.Join(firstRoot, "tree"))
	assertFileContents(t, filepath.Join(secondRoot, "tree", "child.txt"), "child")
	if !reflect.DeepEqual(firstFS.removed, []string{"/tree/child.txt", "/tree"}) {
		t.Fatalf("source removal order = %#v", firstFS.removed)
	}

	mustWriteFile(t, filepath.Join(firstRoot, "kept.txt"), []byte("kept"))
	firstFS.failRemovePath = "/kept.txt"
	partial := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(first.info.SessionID, "/kept.txt"),
		}}},
		TargetPath:     filepath.Join(localRoot, "copied.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if partial.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(partial.Issues), "Both source and destination may remain") {
		t.Fatalf("source removal failure = %#v", partial)
	}
	assertFileContents(t, filepath.Join(firstRoot, "kept.txt"), "kept")
	assertFileContents(t, filepath.Join(localRoot, "copied.txt"), "kept")
}

func TestSFTPDeleteIsPostorderPermanentAndDoesNotFollowSymlinks(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustMkdir(t, filepath.Join(remoteRoot, "tree"))
	mustWriteFile(t, filepath.Join(remoteRoot, "tree", "child.txt"), []byte("child"))
	mustWriteFile(t, filepath.Join(remoteRoot, "referent.txt"), []byte("referent"))
	if err := os.Symlink("../referent.txt", filepath.Join(remoteRoot, "tree", "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remoteFS := &recordingMoveRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

	terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/tree"),
		}}},
		Queue: FileOperationQueueA,
		Mode:  DeleteModePermanent,
	})
	if terminal.Status != FileOperationStatusCompleted ||
		terminal.Progress.CompletedFiles != 2 ||
		terminal.Progress.CompletedDirs != 1 {
		t.Fatalf("SFTP delete = %#v", terminal)
	}
	if !reflect.DeepEqual(remoteFS.removed, []string{"/tree/child.txt", "/tree/link", "/tree"}) {
		t.Fatalf("SFTP delete order = %#v", remoteFS.removed)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "tree"))
	assertFileContents(t, filepath.Join(remoteRoot, "referent.txt"), "referent")

	if _, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/referent.txt"),
		}}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModeTrash,
	}); err == nil || !strings.Contains(err.Error(), "requires permanent mode") {
		t.Fatalf("SFTP Trash mode error = %v", err)
	}

	if _, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(localRoot, "local.txt")},
			{Path: encodeRemotePath(remote.info.SessionID, "/referent.txt")},
		}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModePermanent,
	}); err == nil || !strings.Contains(err.Error(), "cannot mix") {
		t.Fatalf("mixed Delete error = %v", err)
	}
}

func TestSFTPDeleteCancelBetweenEntriesAndStopsAfterDisconnect(t *testing.T) {
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "one.txt"), []byte("one"))
	mustWriteFile(t, filepath.Join(remoteRoot, "two.txt"), []byte("two"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	entered := make(chan struct{})
	release := make(chan struct{})
	blocking := &blockingDeleteRemoteFS{
		recordingMoveRemoteFS: recordingMoveRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}},
		entered:               entered,
		release:               release,
	}
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", blocking)
	started, err := browser.StartDeleteOperation(DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: encodeRemotePath(remote.info.SessionID, "/one.txt")},
			{Path: encodeRemotePath(remote.info.SessionID, "/two.txt")},
		}},
		Queue: FileOperationQueueA,
		Mode:  DeleteModePermanent,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	canceled := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCanceled)
	if canceled.Progress.CompletedFiles != 1 {
		t.Fatalf("canceled SFTP Delete = %#v", canceled)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "one.txt"))
	assertFileContents(t, filepath.Join(remoteRoot, "two.txt"), "two")

	mustWriteFile(t, filepath.Join(remoteRoot, "one.txt"), []byte("one"))
	disconnecting := &recordingMoveRemoteFS{
		localRemoteFS:  localRemoteFS{root: remoteRoot},
		failRemovePath: "/one.txt",
		failRemoveErr:  errors.New("connection lost"),
	}
	secondSession := browser.registerRemoteSession(testSFTPProfile(), "/", disconnecting)
	disconnected := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: encodeRemotePath(secondSession.info.SessionID, "/one.txt")},
			{Path: encodeRemotePath(secondSession.info.SessionID, "/two.txt")},
		}},
		Queue: FileOperationQueueImmediate,
		Mode:  DeleteModePermanent,
	})
	if disconnected.Status != FileOperationStatusCompletedWithErrors ||
		disconnecting.removeCalls != 1 ||
		disconnected.Progress.FailedFiles != 2 ||
		!strings.Contains(joinIssueMessages(disconnected.Issues), "not scheduled") {
		t.Fatalf("disconnected SFTP Delete = %#v, calls=%d", disconnected, disconnecting.removeCalls)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "one.txt"), "one")
	assertFileContents(t, filepath.Join(remoteRoot, "two.txt"), "two")
}

func TestSFTPCopyRejectsRemotePathChangesBeforeOpen(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(string, string) error
	}{
		{
			name: "type",
			mutate: func(root string, remotePath string) error {
				referent := filepath.Join(root, "referent.txt")
				if err := os.WriteFile(referent, []byte("referent"), 0o600); err != nil {
					return err
				}
				return replaceRemoteTestPath(root, remotePath, func(host string) error {
					return os.Symlink(referent, host)
				})
			},
		},
		{
			name: "size",
			mutate: func(root string, remotePath string) error {
				host := remoteTestHost(root, remotePath)
				file, err := os.OpenFile(host, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					return err
				}
				_, writeErr := file.WriteString("changed")
				return errors.Join(writeErr, file.Close())
			},
		},
		{
			name: "modtime",
			mutate: func(root string, remotePath string) error {
				host := remoteTestHost(root, remotePath)
				info, err := os.Lstat(host)
				if err != nil {
					return err
				}
				changed := info.ModTime().Add(2 * time.Second)
				return os.Chtimes(host, changed, changed)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			localRoot := t.TempDir()
			remoteRoot := t.TempDir()
			mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
			target := filepath.Join(localRoot, "target.txt")
			mustWriteFile(t, target, []byte("existing"))
			remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
			remoteFS.lstatHook = func(remotePath string, call int) error {
				if remotePath == "/source.txt" && call == 2 {
					return test.mutate(remoteRoot, remotePath)
				}
				return nil
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

			terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Behavior: FileOperationBehavior{StrictSourceChecks: true},
				Source: OperationSourceInput{Sources: []CopySource{{
					Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
				}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			assertRemoteSourceChangedResult(t, terminal)
			assertFileContents(t, target, "existing")
			if _, err := os.Lstat(filepath.Join(remoteRoot, "source.txt")); err != nil {
				t.Fatalf("remote replacement was not retained: %v", err)
			}
			assertNoCopyTemps(t, localRoot)
		})
	}
}

func TestSFTPCopyRejectsRemoteHandleAttributeChanges(t *testing.T) {
	tests := []struct {
		name      string
		changeAt  int
		transform func(fs.FileInfo) fs.FileInfo
	}{
		{
			name: "initial handle size mismatch", changeAt: 1,
			transform: func(info fs.FileInfo) fs.FileInfo {
				return remoteTestInfoWithSize(info, info.Size()+1)
			},
		},
		{
			name: "size changes during streaming", changeAt: 2,
			transform: func(info fs.FileInfo) fs.FileInfo {
				return remoteTestInfoWithSize(info, info.Size()+1)
			},
		},
		{
			name: "modtime changes during streaming", changeAt: 2,
			transform: func(info fs.FileInfo) fs.FileInfo {
				return remoteTestInfoWithModTime(info, info.ModTime().Add(time.Second))
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			localRoot := t.TempDir()
			remoteRoot := t.TempDir()
			mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned payload"))
			target := filepath.Join(localRoot, "target.txt")
			mustWriteFile(t, target, []byte("existing"))
			remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
			remoteFS.openReadHook = func(_ string, file remoteFile) (remoteFile, error) {
				return &scriptedStatRemoteFile{
					remoteFile: file,
					transform: func(call int, info fs.FileInfo) (fs.FileInfo, error) {
						if call == test.changeAt {
							return test.transform(info), nil
						}
						return info, nil
					},
				}, nil
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

			terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Behavior: FileOperationBehavior{StrictSourceChecks: true},
				Source: OperationSourceInput{Sources: []CopySource{{
					Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
				}}},
				TargetPath: target, ConflictPolicy: FileConflictOverwrite,
				Workers: 1, Queue: FileOperationQueueImmediate,
			})
			assertRemoteSourceChangedResult(t, terminal)
			assertFileContents(t, target, "existing")
			assertFileContents(t, filepath.Join(remoteRoot, "source.txt"), "planned payload")
			assertNoCopyTemps(t, localRoot)
		})
	}
}

func TestSFTPCopyUsesMatchedOpenHandleWhenPathIsReplaced(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
	remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remoteFS.openReadHook = func(remotePath string, file remoteFile) (remoteFile, error) {
		err := replaceRemoteTestPath(remoteRoot, remotePath, func(host string) error {
			return os.WriteFile(host, []byte("replacement"), 0o600)
		})
		return file, err
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	target := filepath.Join(localRoot, "target.txt")

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("matched-handle copy = %#v", terminal)
	}
	assertFileContents(t, target, "planned")
	assertFileContents(t, filepath.Join(remoteRoot, "source.txt"), "replacement")
}

func TestSFTPMoveLeavesPathReplacementAfterMatchedHandleCopy(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
	remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remoteFS.openReadHook = func(remotePath string, file remoteFile) (remoteFile, error) {
		err := replaceRemoteTestPath(remoteRoot, remotePath, func(host string) error {
			return os.WriteFile(host, []byte("replacement"), 0o600)
		})
		return file, err
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	target := filepath.Join(localRoot, "target.txt")

	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompletedWithErrors ||
		!strings.Contains(joinIssueMessages(terminal.Issues), "Changed after it was copied") {
		t.Fatalf("matched-handle move = %#v", terminal)
	}
	assertFileContents(t, target, "planned")
	assertFileContents(t, filepath.Join(remoteRoot, "source.txt"), "replacement")
}

func TestSFTPCopyRejectsRemoteSymlinkTargetChange(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "first.txt"), []byte("first"))
	mustWriteFile(t, filepath.Join(remoteRoot, "second.txt"), []byte("second"))
	if err := os.Symlink("first.txt", filepath.Join(remoteRoot, "source-link")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(localRoot, "target.txt")
	mustWriteFile(t, target, []byte("existing"))
	remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remoteFS.readLinkHook = func(remotePath string, call int) error {
		if remotePath == "/source-link" && call == 2 {
			return replaceRemoteTestPath(remoteRoot, remotePath, func(host string) error {
				return os.Symlink("second.txt", host)
			})
		}
		return nil
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Behavior: FileOperationBehavior{StrictSourceChecks: true},
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source-link"),
		}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertRemoteSourceChangedResult(t, terminal)
	assertFileContents(t, target, "existing")
	if got, err := os.Readlink(filepath.Join(remoteRoot, "source-link")); err != nil || got != "second.txt" {
		t.Fatalf("replacement symlink = %q, %v", got, err)
	}
}

func TestSFTPMoveRejectsRemoteChangeBeforeNativeRename(t *testing.T) {
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
	remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
	remoteFS.lstatHook = func(remotePath string, call int) error {
		if remotePath == "/source.txt" && call == 2 {
			return replaceRemoteTestPath(remoteRoot, remotePath, func(host string) error {
				return os.WriteFile(host, []byte("replacement"), 0o600)
			})
		}
		return nil
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

	terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
		Behavior: FileOperationBehavior{StrictSourceChecks: true},
		Source: OperationSourceInput{Sources: []CopySource{{
			Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
		}}},
		TargetPath:     encodeRemotePath(remote.info.SessionID, "/target.txt"),
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertRemoteSourceChangedResult(t, terminal)
	assertFileContents(t, filepath.Join(remoteRoot, "source.txt"), "replacement")
	assertPathMissing(t, filepath.Join(remoteRoot, "target.txt"))
}

func TestSFTPDeleteRejectsRemoteChangeBeforeRemoval(t *testing.T) {
	tests := []struct {
		name   string
		create func(*testing.T, string)
		mutate func(string, string) error
		assert func(*testing.T, string)
	}{
		{
			name: "file",
			create: func(t *testing.T, root string) {
				mustWriteFile(t, filepath.Join(root, "source"), []byte("planned"))
			},
			mutate: func(root string, remotePath string) error {
				return replaceRemoteTestPath(root, remotePath, func(host string) error {
					return os.WriteFile(host, []byte("replacement"), 0o600)
				})
			},
			assert: func(t *testing.T, root string) {
				assertFileContents(t, filepath.Join(root, "source"), "replacement")
			},
		},
		{
			name: "directory",
			create: func(t *testing.T, root string) {
				mustMkdir(t, filepath.Join(root, "source"))
			},
			mutate: func(root string, remotePath string) error {
				return replaceRemoteTestPath(root, remotePath, func(host string) error {
					return os.WriteFile(host, []byte("replacement"), 0o600)
				})
			},
			assert: func(t *testing.T, root string) {
				assertFileContents(t, filepath.Join(root, "source"), "replacement")
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			remoteRoot := t.TempDir()
			test.create(t, remoteRoot)
			remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
			remoteFS.lstatHook = func(remotePath string, call int) error {
				if remotePath == "/source" && call == 2 {
					return test.mutate(remoteRoot, remotePath)
				}
				return nil
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)

			terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
				Behavior: FileOperationBehavior{StrictSourceChecks: true},
				Source: OperationSourceInput{Sources: []CopySource{{
					Path: encodeRemotePath(remote.info.SessionID, "/source"),
				}}},
				Queue: FileOperationQueueImmediate,
				Mode:  DeleteModePermanent,
			})
			if terminal.Status != FileOperationStatusCompletedWithErrors ||
				!strings.Contains(joinIssueMessages(terminal.Issues), errRemoteSourceChanged.Error()) {
				t.Fatalf("changed SFTP Delete = %#v", terminal)
			}
			test.assert(t, remoteRoot)
		})
	}
}

func TestSFTPRevalidationAcceptsServerTimestampPrecisionAndRedactsErrors(t *testing.T) {
	t.Run("second precision", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
		remoteFS := &revalidatingRemoteFS{
			localRemoteFS: localRemoteFS{root: remoteRoot},
			infoTransform: func(info fs.FileInfo) fs.FileInfo {
				return remoteTestInfoWithModTime(info, info.ModTime().Truncate(time.Second))
			},
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
		target := filepath.Join(localRoot, "target.txt")
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Behavior: FileOperationBehavior{StrictSourceChecks: true},
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("second-precision copy = %#v", terminal)
		}
		assertFileContents(t, target, "planned")
	})

	t.Run("redacted revalidation error", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("planned"))
		target := filepath.Join(localRoot, "target.txt")
		mustWriteFile(t, target, []byte("existing"))
		remoteFS := &revalidatingRemoteFS{localRemoteFS: localRemoteFS{root: remoteRoot}}
		remoteFS.lstatHook = func(remotePath string, call int) error {
			if remotePath == "/source.txt" && call == 2 {
				return errors.New("sftp://tester:hunter2@fixture.local/private")
			}
			return nil
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Behavior: FileOperationBehavior{StrictSourceChecks: true},
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(remote.info.SessionID, "/source.txt"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictOverwrite,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		messages := joinIssueMessages(terminal.Issues)
		if terminal.Status != FileOperationStatusCompletedWithErrors ||
			strings.Contains(messages, "hunter2") || strings.Contains(messages, "tester@") {
			t.Fatalf("redacted revalidation result = %#v", terminal)
		}
		assertFileContents(t, target, "existing")
	})
}

type recordingMoveRemoteFS struct {
	localRemoteFS
	readDirCalls   int
	renameCalls    int
	openCalls      int
	removeCalls    int
	renameErr      error
	failRemovePath string
	failRemoveErr  error
	removed        []string
}

func (fsys *recordingMoveRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	fsys.readDirCalls++
	return fsys.localRemoteFS.ReadDir(ctx, remotePath)
}

func (fsys *recordingMoveRemoteFS) Open(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	fsys.openCalls++
	return fsys.localRemoteFS.Open(ctx, remotePath)
}

func (fsys *recordingMoveRemoteFS) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	fsys.renameCalls++
	if fsys.renameErr != nil {
		return fsys.renameErr
	}
	return fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath)
}

func (fsys *recordingMoveRemoteFS) Remove(ctx context.Context, remotePath string) error {
	fsys.removeCalls++
	if remotePath == fsys.failRemovePath {
		if fsys.failRemoveErr != nil {
			return fsys.failRemoveErr
		}
		return errors.New("injected source removal failure")
	}
	if err := fsys.localRemoteFS.Remove(ctx, remotePath); err != nil {
		return err
	}
	fsys.removed = append(fsys.removed, remotePath)
	return nil
}

func (fsys *recordingMoveRemoteFS) RemoveDirectory(ctx context.Context, remotePath string) error {
	if remotePath == fsys.failRemovePath {
		return errors.New("injected source removal failure")
	}
	if err := fsys.localRemoteFS.RemoveDirectory(ctx, remotePath); err != nil {
		return err
	}
	fsys.removed = append(fsys.removed, remotePath)
	return nil
}

type blockingDeleteRemoteFS struct {
	recordingMoveRemoteFS
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (fsys *blockingDeleteRemoteFS) Remove(ctx context.Context, remotePath string) error {
	fsys.once.Do(func() {
		close(fsys.entered)
	})
	host, hostErr := fsys.localRemoteFS.host(remotePath)
	err := hostErr
	if err == nil {
		err = os.Remove(host)
	}
	if err == nil {
		fsys.removeCalls++
		fsys.removed = append(fsys.removed, remotePath)
	}
	<-fsys.release
	return err
}

func joinIssueMessages(issues []OperationIssue) string {
	var builder strings.Builder
	for _, issue := range issues {
		builder.WriteString(issue.Message)
		builder.WriteByte('\n')
	}
	return builder.String()
}

type revalidatingRemoteFS struct {
	localRemoteFS
	mu            sync.Mutex
	lstatCalls    map[string]int
	readLinkCalls map[string]int
	lstatHook     func(string, int) error
	readLinkHook  func(string, int) error
	openReadHook  func(string, remoteFile) (remoteFile, error)
	infoTransform func(fs.FileInfo) fs.FileInfo
}

func (fsys *revalidatingRemoteFS) Lstat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	fsys.mu.Lock()
	if fsys.lstatCalls == nil {
		fsys.lstatCalls = make(map[string]int)
	}
	fsys.lstatCalls[remotePath]++
	call := fsys.lstatCalls[remotePath]
	fsys.mu.Unlock()
	if fsys.lstatHook != nil {
		if err := fsys.lstatHook(remotePath, call); err != nil {
			return nil, err
		}
	}
	info, err := fsys.localRemoteFS.Lstat(ctx, remotePath)
	if err == nil && fsys.infoTransform != nil {
		info = fsys.infoTransform(info)
	}
	return info, err
}

func (fsys *revalidatingRemoteFS) ReadLink(ctx context.Context, remotePath string) (string, error) {
	fsys.mu.Lock()
	if fsys.readLinkCalls == nil {
		fsys.readLinkCalls = make(map[string]int)
	}
	fsys.readLinkCalls[remotePath]++
	call := fsys.readLinkCalls[remotePath]
	fsys.mu.Unlock()
	if fsys.readLinkHook != nil {
		if err := fsys.readLinkHook(remotePath, call); err != nil {
			return "", err
		}
	}
	return fsys.localRemoteFS.ReadLink(ctx, remotePath)
}

func (fsys *revalidatingRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	file, err := fsys.localRemoteFS.OpenFile(ctx, remotePath, flag, perm)
	if err != nil || flag&(os.O_WRONLY|os.O_RDWR) != 0 {
		return file, err
	}
	if fsys.openReadHook != nil {
		file, err = fsys.openReadHook(remotePath, file)
		if err != nil {
			_ = file.Close()
			return nil, err
		}
	}
	if fsys.infoTransform != nil {
		file = &scriptedStatRemoteFile{
			remoteFile: file,
			transform: func(_ int, info fs.FileInfo) (fs.FileInfo, error) {
				return fsys.infoTransform(info), nil
			},
		}
	}
	return file, nil
}

type scriptedStatRemoteFile struct {
	remoteFile
	mu        sync.Mutex
	statCalls int
	transform func(int, fs.FileInfo) (fs.FileInfo, error)
}

func (file *scriptedStatRemoteFile) Stat() (fs.FileInfo, error) {
	info, err := file.remoteFile.Stat()
	if err != nil {
		return nil, err
	}
	file.mu.Lock()
	file.statCalls++
	call := file.statCalls
	file.mu.Unlock()
	return file.transform(call, info)
}

type remoteTestFileInfo struct {
	fs.FileInfo
	size    int64
	modTime time.Time
}

func (info remoteTestFileInfo) Size() int64        { return info.size }
func (info remoteTestFileInfo) ModTime() time.Time { return info.modTime }

func remoteTestInfoWithSize(info fs.FileInfo, size int64) fs.FileInfo {
	return remoteTestFileInfo{FileInfo: info, size: size, modTime: info.ModTime()}
}

func remoteTestInfoWithModTime(info fs.FileInfo, modTime time.Time) fs.FileInfo {
	return remoteTestFileInfo{FileInfo: info, size: info.Size(), modTime: modTime}
}

func remoteTestHost(root string, remotePath string) string {
	return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(remotePath, "/")))
}

func replaceRemoteTestPath(root string, remotePath string, create func(string) error) error {
	host := remoteTestHost(root, remotePath)
	if err := os.Rename(host, host+".planned"); err != nil {
		return err
	}
	return create(host)
}

func assertRemoteSourceChangedResult(t *testing.T, result FileOperationSnapshot) {
	t.Helper()
	if result.Status != FileOperationStatusCompletedWithErrors ||
		len(result.Issues) == 0 ||
		!strings.Contains(joinIssueMessages(result.Issues), errRemoteSourceChanged.Error()) {
		t.Fatalf("remote source-change result = %#v", result)
	}
}
