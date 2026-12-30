package fsbrowser

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
)

// lostRemoteFS drops the connection on the first read. pkg/sftp wraps the
// transport's io.EOF into that error.
type lostRemoteFS struct{ localRemoteFS }

type lostRemoteFile struct{ remoteFile }

func (remote lostRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	file, err := remote.localRemoteFS.OpenFile(ctx, remotePath, flag, perm)
	return lostRemoteFile{file}, err
}

func (lostRemoteFile) ReadAt([]byte, int64) (int, error) {
	return 0, fmt.Errorf("%w: %w", sftp.ErrSSHFxConnectionLost, io.EOF)
}

func TestReadRemotePathRangeReportsLostConnection(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "file"), []byte("contents"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root})
	if data, err := browser.readRemotePathRange(remote, "/file", 0, 100); err != nil || string(data) != "contents" {
		t.Fatalf("short read = %q, %v", data, err)
	}
	lost := browser.registerRemoteSession(testSFTPProfile(), "/", lostRemoteFS{localRemoteFS{root: root}})
	if data, err := browser.readRemotePathRange(lost, "/file", 0, 100); err == nil {
		t.Fatalf("lost connection read as %q without an error", data)
	}
}
