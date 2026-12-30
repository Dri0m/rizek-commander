package fsbrowser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOperationFileOpsSandboxSupportsRenameAndMetadata(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	oldPath := filepath.Join(root, "old.txt")
	if err := os.WriteFile(oldPath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	ops := operationFileOps{policy: policy}
	if info, err := ops.lstat(oldPath); err != nil || info.Size() != 5 {
		t.Fatalf("lstat sandbox file = %v, %v; want five-byte file", info, err)
	}

	newPath := filepath.Join(root, "new.txt")
	if err := ops.rename(oldPath, newPath); err != nil {
		t.Fatalf("rename in sandbox: %v", err)
	}
	assertPathMissing(t, oldPath)
	assertFileContents(t, newPath, "hello")
	if err := ops.chmod(newPath, 0o600); err != nil {
		t.Fatalf("chmod in sandbox: %v", err)
	}
	mtime := time.Unix(1700000000, 0)
	if err := ops.chtimes(newPath, mtime, mtime); err != nil {
		t.Fatalf("chtimes in sandbox: %v", err)
	}
	info, err := os.Lstat(newPath)
	if err != nil {
		t.Fatal(err)
	}
	if (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) || !info.ModTime().Equal(mtime) {
		t.Fatalf("metadata was not applied: mode=%v mtime=%v", info.Mode(), info.ModTime())
	}

	outsidePath := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(outsidePath, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.lstat(outsidePath); err == nil {
		t.Fatal("sandbox operation accessed an outside file")
	}
}
