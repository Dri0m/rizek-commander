//go:build darwin

package fsbrowser

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestListDirectoryMarksDarwinHiddenFlag(t *testing.T) {
	root := t.TempDir()
	hiddenPath := filepath.Join(root, "finder-hidden.txt")
	mustWriteFile(t, hiddenPath, []byte("hidden"))

	if err := syscall.Chflags(hiddenPath, darwinUserHiddenFlag); err != nil {
		t.Fatalf("set hidden flag: %v", err)
	}
	t.Cleanup(func() {
		_ = syscall.Chflags(hiddenPath, 0)
	})

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "name", "asc")
	entry := entryByName(t, listing, "finder-hidden.txt")

	if !entry.IsHidden {
		t.Fatal("expected Darwin UF_HIDDEN entry to be marked hidden")
	}
}
