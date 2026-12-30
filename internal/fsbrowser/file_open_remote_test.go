package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRemoteOpenBrowser(t *testing.T) (*Browser, string, func(string) string) {
	t.Helper()
	base, remoteRoot := t.TempDir(), t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveOpenTempBaseRoot: base})
	t.Cleanup(func() { _ = browser.Close() })
	session := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	return browser, remoteRoot, func(name string) string { return encodeRemotePath(session.info.SessionID, "/"+name) }
}

func TestOpenRemoteFileWarnsAndKeepsReadOnlyCopy(t *testing.T) {
	for _, launchErr := range []error{nil, errors.New("launch failed")} {
		browser, remoteRoot, remote := newRemoteOpenBrowser(t)
		mustWriteFile(t, filepath.Join(remoteRoot, "my report.txt"), []byte("report"))
		var opened string
		browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
			opened = path
			if launchErr != nil {
				return "test", errors.New("cannot open " + path)
			}
			return "test", nil
		}
		result := browser.OpenFile(remote("my report.txt"))
		if !strings.Contains(result.Error+result.Warning, "changes are not saved back to the server") {
			t.Fatalf("no notice: %#v", result)
		}
		if (launchErr != nil) != (result.Error != "") || strings.Contains(result.Error, opened) {
			t.Fatalf("result = %#v", result)
		}
		if filepath.Base(opened) != "my report.txt" {
			t.Fatalf("opened %q", opened)
		}
		if err := browser.Close(); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(opened)
		if err != nil || info.Mode().Perm() != 0o400 {
			t.Fatalf("copy after quitting: %v, %v", info, err)
		}
		assertFileContents(t, opened, "report")
	}
}

func TestStageRemoteFileRemovesOversizedCopy(t *testing.T) {
	browser, remoteRoot, remote := newRemoteOpenBrowser(t)
	mustWriteFile(t, filepath.Join(remoteRoot, "big.bin"), []byte("123456"))
	if _, err := browser.stageRemoteFile(context.Background(), remote("big.bin"), 5); err == nil || !strings.Contains(err.Error(), "larger than 5 bytes") {
		t.Fatalf("oversized file error = %v", err)
	}
	root := browser.archiveOpenManager.root
	left, err := filepath.Glob(filepath.Join(root, "open-*"))
	if err != nil || root == "" || len(left) != 0 {
		t.Fatalf("left behind in %q: %v, %v", root, left, err)
	}
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	assertPathMissing(t, root)
}

func TestOpenRemoteFileRefusedInSandboxAndAfterClose(t *testing.T) {
	root := t.TempDir()
	sandboxed := newLocalCopyTestBrowser(t, mustSandboxFilesystemPolicy(t, root))
	closed, _, remote := newRemoteOpenBrowser(t)
	_ = closed.Close()
	for _, browser := range []*Browser{sandboxed, closed} {
		browser.fileOpenRunner = func(context.Context, string) (string, error) {
			t.Error("launched")
			return "", nil
		}
		if result := browser.OpenFile(remote("a.txt")); result.Error == "" {
			t.Fatalf("result = %#v", result)
		}
	}
}
