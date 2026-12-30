package fsbrowser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mountTestTree has a folder that stands for a mounted disk.
func mountTestTree(t *testing.T) (root, folder, mount string) {
	t.Helper()
	root = t.TempDir()
	folder = filepath.Join(root, "folder")
	mount = filepath.Join(folder, "sub", "disk")
	mustMkdir(t, folder)
	mustMkdir(t, filepath.Join(folder, "sub"))
	mustMkdir(t, mount)
	mustWriteFile(t, filepath.Join(mount, "precious.txt"), []byte("precious"))
	mustWriteFile(t, filepath.Join(folder, "sub", "sibling.txt"), []byte("sibling"))
	mustWriteFile(t, filepath.Join(folder, "top.txt"), []byte("top"))
	return root, folder, mount
}

func deviceBelow(mount string) func(string, os.FileInfo) (uint64, bool) {
	return func(path string, _ os.FileInfo) (uint64, bool) {
		if path == mount || localPathInside(path, mount) {
			return 2, true
		}
		return 1, true
	}
}

func mountTable(paths ...string) func() (map[string]struct{}, error) {
	return func() (map[string]struct{}, error) {
		set := make(map[string]struct{})
		for _, path := range paths {
			set[path] = struct{}{}
		}
		return set, nil
	}
}

func deleteRequest(path string, mode DeleteMode) DeleteOperationRequest {
	return DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: path, Kind: string(FileKindDirectory)}}},
		Queue:  FileOperationQueueImmediate, Mode: mode,
	}
}

func deleteReports(result FileOperationSnapshot, message string) bool {
	for _, issue := range result.Issues {
		if issue.Message == message {
			return true
		}
	}
	return false
}

func TestPermanentDeleteLeavesMountedDisksAlone(t *testing.T) {
	for _, known := range []string{"by device", "by mount table"} {
		t.Run(known, func(t *testing.T) {
			root, folder, mount := mountTestTree(t)
			browser := newLocalDeleteTestBrowser(t, root, nil)
			if known == "by device" {
				browser.localDeleteHooks.device = deviceBelow(mount)
				browser.localDeleteHooks.mountedPaths = mountTable()
			} else {
				browser.localDeleteHooks.mountedPaths = mountTable(mount)
			}
			result := startAndWaitLocalDelete(t, browser, deleteRequest(folder, DeleteModePermanent))
			if result.Status != FileOperationStatusCompletedWithErrors || !deleteReports(result, nestedMountMessage) {
				t.Fatalf("delete = %#v", result)
			}
			assertFileContents(t, filepath.Join(mount, "precious.txt"), "precious")
			assertPathMissing(t, filepath.Join(folder, "sub", "sibling.txt"))
			assertPathMissing(t, filepath.Join(folder, "top.txt"))
		})
	}
}

func TestPermanentDeleteOfFolderWithMountCanAbort(t *testing.T) {
	root, folder, mount := mountTestTree(t)
	browser := newLocalDeleteTestBrowser(t, root, nil)
	browser.localDeleteHooks.device = deviceBelow(mount)
	request := deleteRequest(folder, DeleteModePermanent)
	request.Behavior = FileOperationBehavior{UnreadableSources: UnreadableSourcesAbort}
	result := startAndWaitLocalDelete(t, browser, request)
	if result.Status != FileOperationStatusFailed || !strings.Contains(result.Message, "another disk is mounted") {
		t.Fatalf("delete = %#v", result)
	}
	assertFileContents(t, filepath.Join(folder, "top.txt"), "top")
}

func TestDeleteRefusesMountRoots(t *testing.T) {
	for _, mode := range []DeleteMode{DeleteModeTrash, DeleteModePermanent} {
		root, _, mount := mountTestTree(t)
		browser := newLocalDeleteTestBrowser(t, root, func(context.Context, string) (string, error) {
			t.Error("a mounted disk reached the Trash")
			return "", nil
		})
		browser.localDeleteHooks.device = deviceBelow(mount)
		browser.localDeleteHooks.mountedPaths = mountTable()
		result := startAndWaitLocalDelete(t, browser, deleteRequest(mount, mode))
		if result.Status != FileOperationStatusFailed || !strings.Contains(result.Message, "protected root") {
			t.Fatalf("%s = %#v", mode, result)
		}
		assertFileContents(t, filepath.Join(mount, "precious.txt"), "precious")
	}
}

func TestTrashRefusesFolderWithMountInside(t *testing.T) {
	root, folder, mount := mountTestTree(t)
	other := filepath.Join(root, "other")
	mustMkdir(t, other)
	var trashed []string
	browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, path string) (string, error) {
		trashed = append(trashed, path)
		return "", nil
	})
	browser.localDeleteHooks.mountedPaths = mountTable(mount)
	request := deleteRequest(folder, DeleteModeTrash)
	request.Source.Sources = append(request.Source.Sources, CopySource{Path: other, Kind: string(FileKindDirectory)})
	result := startAndWaitLocalDelete(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors || len(trashed) != 1 || trashed[0] != other {
		t.Fatalf("trashed %q, result = %#v", trashed, result)
	}
	assertFileContents(t, filepath.Join(mount, "precious.txt"), "precious")
}

func TestDeleteSkipsMountAmongOtherItems(t *testing.T) {
	for _, mode := range []DeleteMode{DeleteModeTrash, DeleteModePermanent} {
		root, folder, mount := mountTestTree(t)
		sibling := filepath.Join(folder, "sub", "sibling.txt")
		browser := newLocalDeleteTestBrowser(t, root, func(_ context.Context, path string) (string, error) {
			return "", os.Remove(path)
		})
		browser.localDeleteHooks.mountedPaths = mountTable(mount)
		request := deleteRequest(mount, mode)
		request.Source.Sources = append(request.Source.Sources, CopySource{Path: sibling, Kind: string(FileKindRegular)})
		result := startAndWaitLocalDelete(t, browser, request)
		if result.Status != FileOperationStatusCompletedWithErrors || !deleteReports(result, "This is a mounted disk; it was not deleted.") {
			t.Fatalf("%s = %#v", mode, result)
		}
		assertPathMissing(t, sibling)
		assertFileContents(t, filepath.Join(mount, "precious.txt"), "precious")
	}
}
