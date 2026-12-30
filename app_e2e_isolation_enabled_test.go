//go:build rizek_e2e

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestE2EIsolationKeepsStateUnderStateDir(t *testing.T) {
	stateRoot := filepath.Join(t.TempDir(), "state")
	var options fsbrowser.BrowserOptions
	if err := configureE2EIsolation(&options, stateRoot); err != nil {
		t.Fatalf("configure isolation: %v", err)
	}
	if !strings.HasPrefix(options.StartupLimits.PrivateTemporaryRoot, stateRoot+string(filepath.Separator)) {
		t.Fatalf("temporary root escaped harness state: %q", options.StartupLimits.PrivateTemporaryRoot)
	}
	if info, err := os.Stat(filepath.Join(stateRoot, "thumbnails")); err != nil || !info.IsDir() {
		t.Fatalf("thumbnail cache dir missing: %v", err)
	}
	if options.VolumeEject == nil || options.VolumeEject(context.Background(), "/Volumes/Real") == nil {
		t.Fatal("E2E builds must refuse real volume ejection")
	}
	if _, ok := newAppCredentialStore().(*memoryCredentialStore); !ok {
		t.Fatal("E2E builds must not use the login keychain")
	}
	for _, invalid := range []string{" ", "relative/state"} {
		if err := configureE2EIsolation(&fsbrowser.BrowserOptions{}, invalid); err == nil {
			t.Fatalf("E2E isolation must reject state dir %q", invalid)
		}
	}
}

func TestE2EPreferencesStoreReloadsAfterConfigRemoval(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	store := newPreferencesStore(dir)
	if saved := store.SavePathFavorites([]string{"/leaked"}); saved.Error != "" {
		t.Fatalf("save favorites: %s", saved.Error)
	}
	if loaded := store.ListPathFavorites(); len(loaded.Paths) != 1 {
		t.Fatalf("saved favorites = %#v", loaded)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if loaded := store.ListPathFavorites(); loaded.Error != "" || len(loaded.Paths) != 0 {
		t.Fatalf("favorites survived the per-test config reset: %#v", loaded)
	}
	if saved := store.SavePathFavorites([]string{"/next"}); saved.Error != "" {
		t.Fatalf("save after reset: %s", saved.Error)
	}
	if loaded := store.ListPathFavorites(); len(loaded.Paths) != 1 || loaded.Paths[0] != "/next" {
		t.Fatalf("favorites after reset = %#v", loaded)
	}
}
