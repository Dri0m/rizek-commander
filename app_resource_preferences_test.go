package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestAppResourcePreferencesSelectedEffectiveAndAtomicSave(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	resources := fsbrowser.DefaultResourceLimitPreferences()
	archive := fsbrowser.DefaultArchiveTemporaryStoragePreferences()
	browser := fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
		StartupLimits: fsbrowser.BrowserStartupLimits{Resources: resources, ArchiveTemporary: archive},
	})
	defer browser.Close()
	app := &App{
		browser: browser, preferences: store,
		effectiveResourceLimits: resources, effectiveArchiveTemporary: archive,
	}

	value := defaultPreferencesSnapshot()
	value.ResourceLimits.VirtualPageCachePages = 48
	value.ResourceLimits.SearchEstimatedBudgetBytes = 64 * fsbrowser.MiB
	value.ResourceLimits.SearchRetainedWarnings = 3
	value.ResourceLimits.ImageViewerPreviewBytes = 64 * fsbrowser.MiB
	value.ResourceLimits.ImageViewerTextureBytes = 32 * fsbrowser.MiB
	value.ResourceLimits.ImageViewerPreloadNext = false
	value.ResourceLimits.ImageViewerPreloadCount = 4
	result := app.SavePreferencesSnapshot(value)
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	if result.Preferences.ResourceLimits.VirtualPageCachePages != 48 || result.EffectiveResourceLimits.VirtualPageCachePages != 32 {
		t.Fatalf("restart selected/effective = %#v", result)
	}
	if result.EffectiveResourceLimits.SearchEstimatedBudgetBytes != 64*fsbrowser.MiB || result.EffectiveResourceLimits.SearchRetainedWarnings != 3 {
		t.Fatalf("new-session values were not effective: %#v", result.EffectiveResourceLimits)
	}
	if result.EffectiveResourceLimits.ImageViewerPreviewBytes != 64*fsbrowser.MiB || result.EffectiveResourceLimits.ImageViewerTextureBytes != 32*fsbrowser.MiB || result.EffectiveResourceLimits.ImageViewerPreloadNext || result.EffectiveResourceLimits.ImageViewerPreloadCount != 4 {
		t.Fatalf("viewer cache settings were not immediately effective: %#v", result.EffectiveResourceLimits)
	}
	restartedResources, _, _, warning := loadStartupBrowserLimits(store)
	if warning != "" || restartedResources.VirtualPageCachePages != 48 {
		t.Fatalf("restart did not make selected values effective: resources=%#v warning=%q", restartedResources, warning)
	}

	invalid := result.Preferences
	invalid.ResourceLimits.GenericResultSessionQuotaBytes = invalid.ResourceLimits.GenericResultPoolBytes + 1
	rejected := app.SavePreferencesSnapshot(invalid)
	if rejected.Error == "" {
		t.Fatal("accepted invalid relational edit")
	}
	loaded := app.LoadPreferencesSnapshot()
	if loaded.Preferences.ResourceLimits != result.Preferences.ResourceLimits {
		t.Fatalf("invalid save mutated persisted family: %#v", loaded)
	}
}

func TestStartupTemporaryBaseFallbackPreservesSelection(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	selectedBase := filepath.Join(t.TempDir(), "removable")
	if err := os.Mkdir(selectedBase, 0o700); err != nil {
		t.Fatal(err)
	}
	value := defaultPreferencesSnapshot()
	value.ArchiveTemporaryStorage.TemporaryBase = selectedBase
	if saved := store.SavePreferencesSnapshot(value); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	if err := os.Remove(selectedBase); err != nil {
		t.Fatal(err)
	}
	_, effectiveArchive, root, warning := loadStartupBrowserLimits(store)
	if warning == "" || root != "" || effectiveArchive.TemporaryBase != "" {
		t.Fatalf("fallback = archive %#v root %q warning %q", effectiveArchive, root, warning)
	}
	if loaded := store.LoadPreferencesSnapshot(); loaded.Preferences.ArchiveTemporaryStorage.TemporaryBase != selectedBase {
		t.Fatalf("startup fallback erased selection: %#v", loaded)
	}
}

func TestAppResourcePreferencesRejectInvalidTemporaryBaseBeforePersistence(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	resources := fsbrowser.DefaultResourceLimitPreferences()
	archive := fsbrowser.DefaultArchiveTemporaryStoragePreferences()
	browser := fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()})
	defer browser.Close()
	app := &App{browser: browser, preferences: store, effectiveResourceLimits: resources, effectiveArchiveTemporary: archive}
	value := defaultPreferencesSnapshot()
	value.ArchiveTemporaryStorage.TemporaryBase = filepath.Join(t.TempDir(), "missing")
	if saved := app.SavePreferencesSnapshot(value); saved.Error == "" {
		t.Fatal("accepted missing temporary base")
	}
	if loaded := store.LoadPreferencesSnapshot(); loaded.Preferences.ArchiveTemporaryStorage.TemporaryBase != "" {
		t.Fatalf("invalid base persisted: %#v", loaded)
	}
}
