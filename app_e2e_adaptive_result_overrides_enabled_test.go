//go:build rizek_e2e

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestTaggedNewAppAppliesDirectoryPresentationOverride(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "one.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	setTaggedAdaptiveResultTestEnv(t, root, "32768", "65536", "1")

	app := NewApp()
	defer app.browser.Close()
	result := app.OpenDirectory(fsbrowser.DirectoryOpenRequest{
		RequestID: "tagged-directory-open",
		Path:      root,
		Sort:      fsbrowser.VirtualResultSort{Column: string(fsbrowser.SortName), Direction: string(fsbrowser.SortAscending)},
	})
	if result.Error != "" || result.Listing != nil || result.Descriptor == nil || result.Selection == nil {
		t.Fatalf("directory override result = %+v", result)
	}
	if result.Descriptor.Path != root || !result.Descriptor.Persistable || result.Descriptor.TotalCount != 1 {
		t.Fatalf("directory descriptor = %+v", result.Descriptor)
	}
	app.CloseVirtualResultSelection(result.Selection.Token)
}

func TestTaggedNewAppFailsClosedForOutOfRangeOverride(t *testing.T) {
	root := t.TempDir()
	setTaggedAdaptiveResultTestEnv(t, root, "33554433", "65536", "1")

	app := NewApp()
	defer app.browser.Close()
	result := app.CreateDirectory(root, "blocked")
	if result.Error == "" || !strings.Contains(result.Error, "store memory threshold") {
		t.Fatalf("expected fail-closed override error, got %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "blocked")); !os.IsNotExist(err) {
		t.Fatalf("invalid override unexpectedly allowed a mutation: %v", err)
	}
}

func setTaggedAdaptiveResultTestEnv(t *testing.T, root, store, process, directory string) {
	t.Helper()
	t.Setenv("RIZEK_FS_MODE", "sandbox")
	t.Setenv("RIZEK_FS_SANDBOX_ROOT", root)
	t.Setenv("RIZEK_START_PATH", root)
	// Keep config outside the listed root, as the Playwright harness does.
	t.Setenv("RIZEK_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	t.Setenv("RIZEK_E2E_STATE_DIR", filepath.Join(t.TempDir(), "state"))
	t.Setenv(e2eAdaptiveStoreMemoryBytesEnv, store)
	t.Setenv(e2eAdaptiveProcessMemoryBytesEnv, process)
	t.Setenv(e2eDirectoryEntryThresholdEnv, directory)
}
