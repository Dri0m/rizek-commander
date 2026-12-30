//go:build darwin

package fsbrowser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPreserveExtendedMetadataDarwinCopiesXattrs(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, target, []byte("target"))

	name := "com.rizek.metadata.test"
	value := []byte("metadata-value")
	if err := unix.Setxattr(source, name, value, 0); err != nil {
		t.Skipf("xattrs unavailable: %v", err)
	}

	if err := preserveExtendedMetadata(source, target); err != nil {
		t.Fatalf("preserve extended metadata: %v", err)
	}

	buffer := make([]byte, len(value))
	size, err := unix.Getxattr(target, name, buffer)
	if err != nil {
		t.Fatalf("read target xattr: %v", err)
	}
	if string(buffer[:size]) != string(value) {
		t.Fatalf("unexpected xattr value %q", buffer[:size])
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "target" {
		t.Fatalf("metadata copy should not replace file contents, data=%q err=%v", data, err)
	}
}

// A Finder lock copied onto the staged file would block its commit and its
// removal. The copy is unlocked; other flags are kept.
func TestLocalCopyOfLockedFileCommitsUnlocked(t *testing.T) {
	for _, lock := range []int{unix.UF_IMMUTABLE, unix.UF_APPEND} {
		root := t.TempDir()
		source, targetFolder := filepath.Join(root, "locked.txt"), filepath.Join(root, "target")
		mustWriteFile(t, source, []byte("locked"))
		if err := os.Mkdir(targetFolder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := unix.Chflags(source, lock|unix.UF_HIDDEN); err != nil {
			t.Skipf("file flags unavailable: %v", err)
		}
		t.Cleanup(func() {
			// A failed run can leave a locked staged file behind too.
			_ = filepath.WalkDir(root, func(path string, _ os.DirEntry, _ error) error {
				_ = unix.Chflags(path, 0)
				return nil
			})
		})

		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
			TargetPath: targetFolder, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
			t.Fatalf("copy of a locked file = %#v", result)
		}
		assertFileContents(t, filepath.Join(targetFolder, "locked.txt"), "locked")
		var stat unix.Stat_t
		if err := unix.Lstat(filepath.Join(targetFolder, "locked.txt"), &stat); err != nil {
			t.Fatal(err)
		}
		if stat.Flags&(unix.UF_IMMUTABLE|unix.UF_APPEND) != 0 || stat.Flags&unix.UF_HIDDEN == 0 {
			t.Fatalf("copied flags = %#x", stat.Flags)
		}
		if entries, err := os.ReadDir(targetFolder); err != nil || len(entries) != 1 {
			t.Fatalf("target folder = %v, %v", entries, err)
		}
	}
}

// The copy of a locked file commits, but the file itself cannot be removed:
// an all-or-nothing Move must find that out before it removes anything.
func TestAllOrNothingMoveWithLockedFileKeepsWholeSource(t *testing.T) {
	for _, remoteTarget := range []bool{false, true} {
		root := t.TempDir()
		source, target := filepath.Join(root, "tree"), filepath.Join(root, "target")
		mustMkdir(t, source)
		mustMkdir(t, target)
		for _, name := range []string{"a", "b", "c"} {
			mustWriteFile(t, filepath.Join(source, name), []byte(name))
		}
		locked := filepath.Join(source, "b")
		if err := unix.Chflags(locked, unix.UF_IMMUTABLE); err != nil {
			t.Skipf("file flags unavailable: %v", err)
		}
		t.Cleanup(func() { _ = unix.Chflags(locked, 0) })

		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
		request := moveRequest(source, target)
		if remoteTarget {
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: target})
			request.TargetPath = encodeRemotePath(remote.info.SessionID, "/")
		}
		request.TargetIsDirectory = true
		request.Behavior = FileOperationBehavior{KeepPartiallyMovedRoots: true}
		result := startAndWaitLocalMove(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors || len(result.Issues) != 1 ||
			!strings.Contains(result.Issues[0].Message, "is locked") {
			t.Fatalf("remote=%v: Move with a locked file = %#v", remoteTarget, result)
		}
		for _, name := range []string{"a", "b", "c"} {
			assertFileContents(t, filepath.Join(source, name), name)
			assertFileContents(t, filepath.Join(target, "tree", name), name)
		}
	}
}
