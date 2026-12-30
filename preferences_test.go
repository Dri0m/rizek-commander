package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestPreferencesStoreMissingFileReturnsEmptyFavorites(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	result := store.ListPathFavorites()

	if result.Error != "" {
		t.Fatalf("expected missing preferences to be non-fatal, got %q", result.Error)
	}
	if len(result.Paths) != 0 {
		t.Fatalf("expected no favorites, got %#v", result.Paths)
	}
}

func TestPreferencesStoreMultiRenamePresetsRoundTripAndPreserveOtherSettings(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	if result := store.SavePathFavorites([]string{"/kept"}); result.Error != "" {
		t.Fatalf("save favorites: %+v", result)
	}
	options := fsbrowser.DefaultMultiRenameOptions()
	options.NameMask = "[P]-[N]-[C]"
	options.Counter.Padding = 3
	saved := store.SaveMultiRenamePreferences(fsbrowser.MultiRenamePreferences{
		Presets: []fsbrowser.MultiRenamePreset{
			{ID: "work", Name: " Work files ", Options: options},
			{ID: "duplicate-name", Name: "work FILES", Options: fsbrowser.DefaultMultiRenameOptions()},
			{ID: "builtin", Name: "Builtin", Options: options, Builtin: true},
		},
		LastUsed: options, SelectedPresetID: "work",
	})
	if saved.Error != "" || len(saved.Preferences.Presets) != 1 || saved.Preferences.Presets[0].Name != "Work files" || saved.Preferences.SelectedPresetID != "work" {
		t.Fatalf("saved preferences = %+v", saved)
	}
	loaded := store.LoadMultiRenamePreferences()
	if loaded.Error != "" || len(loaded.Preferences.Presets) != 1 || loaded.Preferences.LastUsed.NameMask != options.NameMask || loaded.Preferences.LastUsed.Counter.Padding != 3 {
		t.Fatalf("loaded preferences = %+v", loaded)
	}
	if favorites := store.ListPathFavorites(); favorites.Error != "" || len(favorites.Paths) != 1 || favorites.Paths[0] != "/kept" {
		t.Fatalf("unrelated preferences changed: %+v", favorites)
	}
}

func TestPreferencesStoreReportsCorruptJSONWithoutCrashing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(`{"version":`), 0600); err != nil {
		t.Fatalf("write corrupt preferences: %v", err)
	}
	store := newPreferencesStore(dir)

	result := store.ListPathFavorites()

	if result.Error == "" {
		t.Fatal("expected corrupt JSON to return an error")
	}
	if len(result.Paths) != 0 {
		t.Fatalf("expected corrupt preferences to return no favorites, got %#v", result.Paths)
	}
}

func TestPreferencesStoreRejectsAndPreservesFutureVersion(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, preferencesFileName)
	futureVersion := preferencesVersion + 1
	future := []byte(fmt.Sprintf(`{"version":%d,"pathFavorites":["/future"],"futureSetting":{"enabled":true}}`, futureVersion))
	if err := os.WriteFile(filePath, future, 0600); err != nil {
		t.Fatalf("write future preferences: %v", err)
	}
	store := newPreferencesStore(dir)

	loaded := store.ListPathFavorites()
	if loaded.Error == "" || !strings.Contains(loaded.Error, fmt.Sprintf("unsupported preferences version %d", futureVersion)) {
		t.Fatalf("expected future-version load error, got %#v", loaded)
	}
	saved := store.SavePathFavorites([]string{"/older-build"})
	if saved.Error == "" || !strings.Contains(saved.Error, fmt.Sprintf("unsupported preferences version %d", futureVersion)) {
		t.Fatalf("expected future-version save error, got %#v", saved)
	}
	if err := store.save(appPreferences{Version: preferencesVersion}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("unsupported preferences version %d", futureVersion)) {
		t.Fatalf("expected pre-write future-version guard, got %v", err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read preserved preferences: %v", err)
	}
	if string(data) != string(future) {
		t.Fatalf("future preferences were rewritten:\n%s", data)
	}
}

func TestPreferencesStorePreservesFutureVersionWrittenBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, preferencesFileName)
	if err := os.WriteFile(filePath, []byte(`{"version":1,"pathFavorites":["/current"]}`), 0600); err != nil {
		t.Fatalf("write current preferences: %v", err)
	}
	futureVersion := preferencesVersion + 1
	future := []byte(fmt.Sprintf(`{"version":%d,"pathFavorites":["/future"],"futureSetting":true}`, futureVersion))
	store := newPreferencesStore(dir)
	store.beforeCommit = func() {
		if err := os.WriteFile(filePath, future, 0600); err != nil {
			t.Fatalf("install future preferences before commit: %v", err)
		}
	}

	saved := store.SavePathFavorites([]string{"/older-build"})
	if saved.Error == "" || !strings.Contains(saved.Error, fmt.Sprintf("unsupported preferences version %d", futureVersion)) {
		t.Fatalf("expected pre-commit future-version error, got %#v", saved)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read preserved preferences: %v", err)
	}
	if string(data) != string(future) {
		t.Fatalf("future preferences were rewritten:\n%s", data)
	}
	loaded := store.ListPathFavorites()
	if loaded.Error != "" || !sameStrings(loaded.Paths, []string{"/current"}) {
		t.Fatalf("failed save published proposed or external preferences: %#v", loaded)
	}
}

func TestPreferencesStoreSnapshotIgnoresExternalEditsUntilNewStore(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, preferencesFileName)
	initial := fmt.Sprintf(`{"version":%d,"pathFavorites":["/initial"],"sftpProfiles":[{"id":"initial","name":"Initial","host":"initial.test","port":22,"username":"user","authMethod":"agent"}],"sftpHostKeys":[{"host":"initial.test","port":22,"algorithm":"ssh-ed25519","fingerprintSha256":"SHA256:initial","authorizedKey":"ssh-ed25519 initial"}],"openWithAffinities":[{"contentTypeIdentifier":"public.text","applicationBundleIdentifier":"app.initial"}]}`, preferencesVersion)
	if err := os.WriteFile(filePath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	if loaded := store.ListPathFavorites(); loaded.Error != "" || !sameStrings(loaded.Paths, []string{"/initial"}) {
		t.Fatalf("initial favorites = %#v", loaded)
	}

	external := fmt.Sprintf(`{"version":%d,"pathFavorites":["/external"],"sftpProfiles":[{"id":"external","name":"External","host":"external.test","port":22,"username":"user","authMethod":"agent"}],"sftpHostKeys":[{"host":"external.test","port":22,"algorithm":"ssh-ed25519","fingerprintSha256":"SHA256:external","authorizedKey":"ssh-ed25519 external"}],"openWithAffinities":[{"contentTypeIdentifier":"public.text","applicationBundleIdentifier":"app.external"}]}`, preferencesVersion)
	if err := os.WriteFile(filePath, []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}

	if loaded := store.ListPathFavorites(); loaded.Error != "" || !sameStrings(loaded.Paths, []string{"/initial"}) {
		t.Fatalf("same store observed external favorites: %#v", loaded)
	}
	if profiles := store.ListSFTPProfiles(); profiles.Error != "" || len(profiles.Profiles) != 1 || profiles.Profiles[0].ID != "initial" {
		t.Fatalf("same store observed external profiles: %#v", profiles)
	}
	if pin, ok := store.LookupSFTPHostKey("initial.test", 22); !ok || pin.FingerprintSHA256 != "SHA256:initial" {
		t.Fatalf("same store lost initial host key: %#v, %v", pin, ok)
	}
	if applicationID, err := store.OpenWithAffinity("public.text"); err != nil || applicationID != "app.initial" {
		t.Fatalf("same store observed external affinity: %q, %v", applicationID, err)
	}

	restarted := newPreferencesStore(dir)
	if loaded := restarted.ListPathFavorites(); loaded.Error != "" || !sameStrings(loaded.Paths, []string{"/external"}) {
		t.Fatalf("new store did not observe external favorites: %#v", loaded)
	}
	if profiles := restarted.ListSFTPProfiles(); profiles.Error != "" || len(profiles.Profiles) != 1 || profiles.Profiles[0].ID != "external" {
		t.Fatalf("new store did not observe external profiles: %#v", profiles)
	}
	if applicationID, err := restarted.OpenWithAffinity("public.text"); err != nil || applicationID != "app.external" {
		t.Fatalf("new store did not observe external affinity: %q, %v", applicationID, err)
	}
}

func TestPreferencesStoreLoadReturnsIndependentMutableValues(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	preferences := defaultAppPreferences()
	preferences.PathFavorites = []string{"/kept"}
	preferences.FileTableColumns = fsbrowser.FileTableColumnPreferences{
		Columns: []string{"name", "size"},
		Layout:  &fsbrowser.FileTableColumnLayout{ColumnIDs: []string{"name", "size"}, Weights: []float64{2, 1}},
	}
	preferences.UIState.PanelPathHistory.Left = []string{"/left"}
	preferences.UIState.PanelPathHistory.Right = []string{"/right"}
	preferences.SFTPProfiles = []fsbrowser.SFTPProfile{{ID: "profile", Name: "Profile", Host: "host.test", Port: 22, Username: "user", AuthMethod: fsbrowser.SFTPAuthAgent}}
	preferences.SFTPHostKeys = []fsbrowser.SFTPHostKeyPin{{
		Host: "host.test", Port: 22, Algorithm: "ssh-ed25519", FingerprintSHA256: "SHA256:current", AuthorizedKey: "ssh-ed25519 current",
		ReplacementHistory: []fsbrowser.SFTPHostKeyReplacement{{FingerprintSHA256: "SHA256:old"}},
	}}
	preferences.OpenWithAffinities = []fsbrowser.OpenWithAffinity{{ContentTypeIdentifier: "public.text", ApplicationBundleIdentifier: "app.kept"}}
	preferences.MultiRename.Presets = []fsbrowser.MultiRenamePreset{{ID: "preset", Name: "Preset", Options: fsbrowser.DefaultMultiRenameOptions()}}
	if err := store.save(preferences); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	loaded.PathFavorites[0] = "/changed"
	loaded.FileTableColumns.Columns[0] = "changed"
	loaded.FileTableColumns.Layout.ColumnIDs[0] = "changed"
	loaded.FileTableColumns.Layout.Weights[0] = 99
	loaded.UIState.PanelPathHistory.Left[0] = "/changed"
	loaded.UIState.PanelPathHistory.Right[0] = "/changed"
	loaded.SFTPProfiles[0].Name = "Changed"
	loaded.SFTPHostKeys[0].Host = "changed.test"
	loaded.SFTPHostKeys[0].ReplacementHistory[0].FingerprintSHA256 = "SHA256:changed"
	loaded.OpenWithAffinities[0].ApplicationBundleIdentifier = "app.changed"
	loaded.MultiRename.Presets[0].Name = "Changed"
	loaded.FileOperations.Local.Workers = 8
	loaded.StartupWorkspace.FixedLeftPath = "/changed"
	loaded.PanelsDisplay.FileSizeStyle = fsbrowser.FileSizeIEC
	loaded.ResourceLimits.SearchRetainedWarnings++
	loaded.ArchiveTemporary.TemporaryBase = "/changed"

	again, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if again.PathFavorites[0] != "/kept" || again.FileTableColumns.Columns[0] != "name" || again.FileTableColumns.Layout.ColumnIDs[0] != "name" || again.FileTableColumns.Layout.Weights[0] != 2 {
		t.Fatalf("file-table snapshot was aliased: %#v", again)
	}
	if again.UIState.PanelPathHistory.Left[0] != "/left" || again.UIState.PanelPathHistory.Right[0] != "/right" || again.SFTPProfiles[0].Name != "Profile" {
		t.Fatalf("history/profile snapshot was aliased: %#v", again)
	}
	if again.SFTPHostKeys[0].Host != "host.test" || again.SFTPHostKeys[0].ReplacementHistory[0].FingerprintSHA256 != "SHA256:old" || again.OpenWithAffinities[0].ApplicationBundleIdentifier != "app.kept" || again.MultiRename.Presets[0].Name != "Preset" {
		t.Fatalf("nested slice snapshot was aliased: %#v", again)
	}
	if again.FileOperations.Local.Workers != fsbrowser.DefaultFileOperationPreferences().Local.Workers || again.StartupWorkspace.FixedLeftPath != "" || again.PanelsDisplay.FileSizeStyle != fsbrowser.DefaultPanelsDisplayPreferences().FileSizeStyle || again.ResourceLimits.SearchRetainedWarnings != fsbrowser.DefaultResourceLimitPreferences().SearchRetainedWarnings || again.ArchiveTemporary.TemporaryBase != "" {
		t.Fatalf("pointer-backed snapshot was aliased: %#v", again)
	}
}

func TestPreferencesStoreCachesInitialCorruptFileError(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, preferencesFileName)
	if err := os.WriteFile(filePath, []byte(`{"version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	initial := store.ListPathFavorites()
	if initial.Error == "" {
		t.Fatal("expected initial corrupt-file error")
	}
	if err := os.WriteFile(filePath, []byte(fmt.Sprintf(`{"version":%d,"pathFavorites":["/external"]}`, preferencesVersion)), 0o600); err != nil {
		t.Fatal(err)
	}
	if loaded := store.ListPathFavorites(); loaded.Error != initial.Error || len(loaded.Paths) != 0 {
		t.Fatalf("same store did not preserve initial error/defaults: %#v", loaded)
	}
	if saved := store.SavePathFavorites([]string{"/proposed"}); saved.Error != initial.Error {
		t.Fatalf("setter did not preserve initial error: %#v", saved)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "/proposed") {
		t.Fatalf("setter overwrote replacement file: %s", data)
	}
}

func TestFileOperationPreferencesDefaultsAndVersionOneMigration(t *testing.T) {
	defaults := fsbrowser.DefaultFileOperationPreferences()
	store := newPreferencesStore(t.TempDir())
	if loaded := store.LoadFileOperationPreferences(); loaded.Error != "" || loaded.Preferences != defaults {
		t.Fatalf("fresh defaults = %#v", loaded)
	}

	dir := t.TempDir()
	legacy := []byte(`{"version":1,"pathFavorites":["/kept"],"panelSort":{"left":{"column":"size","direction":"descending"}}}`)
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	migrated := newPreferencesStore(dir)
	loaded := migrated.LoadFileOperationPreferences()
	if loaded.Error != "" || loaded.Preferences != defaults {
		t.Fatalf("migrated defaults = %#v", loaded)
	}
	updated := defaults
	updated.Network.Workers = 8
	if saved := migrated.SaveFileOperationPreferences(updated); saved.Error != "" {
		t.Fatalf("save migrated preferences: %#v", saved)
	}
	preferences, err := migrated.load()
	if err != nil {
		t.Fatal(err)
	}
	if preferences.Version != preferencesVersion || len(preferences.PathFavorites) != 1 || preferences.PathFavorites[0] != "/kept" || preferences.PanelSort.Left.Column != fsbrowser.SortSize {
		t.Fatalf("migration lost unrelated preferences: %#v", preferences)
	}
}

func TestFileOperationCloseAfterAttentionDefaultsOffAndRoundTrips(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"version":2,"fileOperations":{"local":{"workers":1},"network":{"workers":8},"sftp":{"workers":8},"copyConflict":"ask","moveConflict":"ask","copyQueue":"-","moveQueue":"-","deleteQueue":"-","copySkipMacOSClutter":true}}`)
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	loaded := store.LoadPreferencesSnapshot()
	if loaded.Error != "" || loaded.Preferences.FileOperations.CloseAfterAttention != (fsbrowser.FileOperationCloseAfterAttention{}) {
		t.Fatalf("legacy close-after-attention = %#v", loaded)
	}
	if fsbrowser.DefaultFileOperationPreferences().CloseAfterAttention != (fsbrowser.FileOperationCloseAfterAttention{}) {
		t.Fatal("close-after-attention must default to keeping windows open")
	}

	want := fsbrowser.FileOperationCloseAfterAttention{Copy: true, Delete: true, Compress: true}
	loaded.Preferences.FileOperations.CloseAfterAttention = want
	if saved := store.SavePreferencesSnapshot(loaded.Preferences); saved.Error != "" {
		t.Fatalf("save snapshot: %s", saved.Error)
	}
	if reloaded := newPreferencesStore(dir).LoadFileOperationPreferences(); reloaded.Error != "" || reloaded.Preferences.CloseAfterAttention != want {
		t.Fatalf("reloaded close-after-attention = %#v", reloaded)
	}
}

func TestPreferencesSnapshotVersionTwoMigrationAndAtomicRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(`{"version":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	loaded := store.LoadPreferencesSnapshot()
	if loaded.Error != "" {
		t.Fatalf("load version two snapshot: %s", loaded.Error)
	}
	if loaded.Preferences.StartupWorkspace.StartupPanels != fsbrowser.StartupPanelsRestore || loaded.Preferences.PanelsDisplay.FileSizeStyle != fsbrowser.FileSizeRawBytes {
		t.Fatalf("migration defaults = %#v", loaded.Preferences)
	}
	if loaded.Preferences.ResourceLimits != fsbrowser.DefaultResourceLimitPreferences() || loaded.Preferences.ArchiveTemporaryStorage != fsbrowser.DefaultArchiveTemporaryStoragePreferences() {
		t.Fatalf("resource migration defaults = %#v", loaded.Preferences)
	}

	loaded.Preferences.StartupWorkspace.StartupPanels = fsbrowser.StartupPanelsFixed
	loaded.Preferences.StartupWorkspace.FixedLeftPath = " /left dir "
	loaded.Preferences.StartupWorkspace.FixedRightPath = "/right"
	loaded.Preferences.PanelsDisplay.FileSizeStyle = fsbrowser.FileSizeIEC
	saved := store.SavePreferencesSnapshot(loaded.Preferences)
	if saved.Error != "" {
		t.Fatalf("save snapshot: %s", saved.Error)
	}
	if saved.Preferences.StartupWorkspace.FixedLeftPath != "/left dir " {
		t.Fatalf("fixed left path = %q", saved.Preferences.StartupWorkspace.FixedLeftPath)
	}
	reloaded := store.LoadPreferencesSnapshot()
	if reloaded.Error != "" || reloaded.Preferences.PanelsDisplay.FileSizeStyle != fsbrowser.FileSizeIEC {
		t.Fatalf("reloaded snapshot = %#v", reloaded)
	}
}

func TestPreferencesSnapshotRejectsResourceRelationsAtomically(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	original := defaultPreferencesSnapshot()
	original.ResourceLimits.SearchRetainedWarnings = 7
	if saved := store.SavePreferencesSnapshot(original); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	for _, mutate := range []func(*fsbrowser.ResourceLimitPreferences){
		func(value *fsbrowser.ResourceLimitPreferences) {
			value.ResultMemoryThresholdBytes = value.SharedResultMemoryBudgetBytes + 1
		},
		func(value *fsbrowser.ResourceLimitPreferences) {
			value.GenericResultSessionQuotaBytes = value.GenericResultPoolBytes + 1
		},
		func(value *fsbrowser.ResourceLimitPreferences) {
			value.ArchiveIndexQuotaBytes = value.ArchiveIndexPoolBytes + 1
		},
	} {
		invalid := original
		mutate(&invalid.ResourceLimits)
		if saved := store.SavePreferencesSnapshot(invalid); saved.Error == "" {
			t.Fatal("accepted invalid resource family")
		}
		loaded := store.LoadPreferencesSnapshot()
		if loaded.Error != "" || loaded.Preferences.ResourceLimits != original.ResourceLimits {
			t.Fatalf("invalid edit mutated family: %#v", loaded)
		}
	}
}

func TestPreferencesSnapshotRejectsWholeInvalidEdit(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	value := defaultPreferencesSnapshot()
	value.PanelsDisplay.DateTimeStyle = "custom"
	result := store.SavePreferencesSnapshot(value)
	if result.Error == "" {
		t.Fatal("expected invalid display family to reject snapshot")
	}
	loaded := store.LoadPreferencesSnapshot()
	if loaded.Preferences.PanelsDisplay != fsbrowser.DefaultPanelsDisplayPreferences() {
		t.Fatalf("invalid edit mutated saved display preferences: %#v", loaded.Preferences.PanelsDisplay)
	}
}

func TestFileOperationPreferencesRejectInvalidFamilyAtomically(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	original := fsbrowser.DefaultFileOperationPreferences()
	original.CopyQueue = fsbrowser.FileOperationQueueA
	if saved := store.SaveFileOperationPreferences(original); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	tests := []struct {
		name   string
		mutate func(*fsbrowser.FileOperationPreferences)
	}{
		{name: "workers", mutate: func(value *fsbrowser.FileOperationPreferences) { value.Local.Workers = 3 }},
		{name: "speed", mutate: func(value *fsbrowser.FileOperationPreferences) { value.Network.SpeedLimitBytes = -1 }},
		{name: "conflict", mutate: func(value *fsbrowser.FileOperationPreferences) { value.CopyConflict = "replace-all" }},
		{name: "queue", mutate: func(value *fsbrowser.FileOperationPreferences) { value.DeleteQueue = "D" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			invalid := original
			tc.mutate(&invalid)
			if saved := store.SaveFileOperationPreferences(invalid); saved.Error == "" || saved.Preferences != invalid {
				t.Fatalf("invalid family was accepted: %#v", saved)
			}
			loaded := store.LoadFileOperationPreferences()
			if loaded.Error != "" || loaded.Preferences != original {
				t.Fatalf("invalid save mutated persisted family: %#v", loaded)
			}
		})
	}
}

func TestPreferencesStoreSaveNormalizesAndRoundTripsFavorites(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	saved := store.SavePathFavorites([]string{" /alpha", "", "/beta", "/alpha", "\t/gamma", "/gamma "})
	if saved.Error != "" {
		t.Fatalf("save favorites: %v", saved.Error)
	}
	if want := []string{"/alpha", "/beta", "/gamma", "/gamma "}; !sameStrings(saved.Paths, want) {
		t.Fatalf("expected saved favorites %#v, got %#v", want, saved.Paths)
	}

	loaded := store.ListPathFavorites()
	if loaded.Error != "" {
		t.Fatalf("load favorites: %v", loaded.Error)
	}
	if !sameStrings(loaded.Paths, saved.Paths) {
		t.Fatalf("expected loaded favorites %#v, got %#v", saved.Paths, loaded.Paths)
	}

	filePath, err := store.preferencesPath()
	if err != nil {
		t.Fatalf("preferences path: %v", err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read saved preferences: %v", err)
	}
	var stored appPreferences
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("decode saved preferences: %v", err)
	}
	if stored.Version != preferencesVersion {
		t.Fatalf("expected version %d, got %d", preferencesVersion, stored.Version)
	}
	if !sameStrings(stored.PathFavorites, saved.Paths) {
		t.Fatalf("expected stored favorites %#v, got %#v", saved.Paths, stored.PathFavorites)
	}
}

func TestOpenWithAffinitiesRoundTripExactTypesAndMoveUpdatedEntryToFront(t *testing.T) {
	dir := t.TempDir()
	store := newPreferencesStore(dir)
	if err := store.SaveOpenWithAffinity("public.text", "com.example.Text"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveOpenWithAffinity("public.image", "com.example.Image"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveOpenWithAffinity("public.text", "com.example.OtherText"); err != nil {
		t.Fatal(err)
	}

	reloaded := newPreferencesStore(dir)
	applicationID, err := reloaded.OpenWithAffinity("public.text")
	if err != nil || applicationID != "com.example.OtherText" {
		t.Fatalf("unexpected affinity %q, %v", applicationID, err)
	}
	if applicationID, err = reloaded.OpenWithAffinity("public.data"); err != nil || applicationID != "" {
		t.Fatalf("exact matching leaked to a different type: %q, %v", applicationID, err)
	}
	preferences, err := reloaded.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(preferences.OpenWithAffinities) != 2 || preferences.OpenWithAffinities[0].ContentTypeIdentifier != "public.text" {
		t.Fatalf("updated affinity was not moved to front: %#v", preferences.OpenWithAffinities)
	}
	affinities, err := reloaded.ListOpenWithAffinities()
	if err != nil || len(affinities) != 2 || affinities[0].ApplicationBundleIdentifier != "com.example.OtherText" {
		t.Fatalf("unexpected listed affinities: %#v, %v", affinities, err)
	}
	deleted, err := reloaded.DeleteOpenWithAffinity("public.text")
	if err != nil || !deleted {
		t.Fatalf("delete affinity: deleted=%v err=%v", deleted, err)
	}
	deleted, err = reloaded.DeleteOpenWithAffinity("public.missing")
	if err != nil || deleted {
		t.Fatalf("missing delete should be a no-op: deleted=%v err=%v", deleted, err)
	}
	if applicationID, err = reloaded.OpenWithAffinity("public.text"); err != nil || applicationID != "" {
		t.Fatalf("deleted affinity still resolves: %q, %v", applicationID, err)
	}
}

func TestOpenWithAffinitiesSerializeConcurrentUpdates(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	const count = 24
	errs := make(chan error, count)
	var wait sync.WaitGroup
	for index := 0; index < count; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			errs <- store.SaveOpenWithAffinity(fmt.Sprintf("type.%02d", index), fmt.Sprintf("app.%02d", index))
		}(index)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	preferences, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(preferences.OpenWithAffinities) != count {
		t.Fatalf("concurrent updates were lost: %#v", preferences.OpenWithAffinities)
	}
}

func TestOpenWithAffinitiesSerializeConcurrentDeletes(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	const count = 24
	for index := 0; index < count; index++ {
		if err := store.SaveOpenWithAffinity(fmt.Sprintf("type.%02d", index), fmt.Sprintf("app.%02d", index)); err != nil {
			t.Fatal(err)
		}
	}
	errs := make(chan error, count)
	var wait sync.WaitGroup
	for index := 0; index < count; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			_, err := store.DeleteOpenWithAffinity(fmt.Sprintf("type.%02d", index))
			errs <- err
		}(index)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	affinities, err := store.ListOpenWithAffinities()
	if err != nil {
		t.Fatal(err)
	}
	if len(affinities) != 0 {
		t.Fatalf("expected all affinities deleted, got %#v", affinities)
	}
}

func TestOpenWithAffinitiesNormalizeAndEvictOldestAtCap(t *testing.T) {
	values := []fsbrowser.OpenWithAffinity{
		{ContentTypeIdentifier: " ", ApplicationBundleIdentifier: "bad"},
		{ContentTypeIdentifier: " public.text ", ApplicationBundleIdentifier: " com.example.First "},
		{ContentTypeIdentifier: "public.text", ApplicationBundleIdentifier: "com.example.Duplicate"},
	}
	for index := 0; index < maxOpenWithAffinities+10; index++ {
		values = append(values, fsbrowser.OpenWithAffinity{ContentTypeIdentifier: fmt.Sprintf("type.%03d", index), ApplicationBundleIdentifier: fmt.Sprintf("app.%03d", index)})
	}
	normalized := normalizeOpenWithAffinities(values)
	if len(normalized) != maxOpenWithAffinities {
		t.Fatalf("expected cap %d, got %d", maxOpenWithAffinities, len(normalized))
	}
	if normalized[0].ContentTypeIdentifier != "public.text" || normalized[0].ApplicationBundleIdentifier != "com.example.First" {
		t.Fatalf("normalization/deduplication failed: %#v", normalized[0])
	}
	if normalized[len(normalized)-1].ContentTypeIdentifier != "type.498" {
		t.Fatalf("expected oldest overflow to be evicted, last=%#v", normalized[len(normalized)-1])
	}
}

func TestOpenWithAffinityPreservesUnrelatedLegacyPreferences(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"version":1,"pathFavorites":["/alpha"],"panelSort":{"left":{"column":"size","direction":"descending"},"right":{"column":"name","direction":"ascending"}}}`
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	if err := store.SaveOpenWithAffinity("public.text", "com.example.Text"); err != nil {
		t.Fatal(err)
	}
	preferences, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(preferences.PathFavorites) != 1 || preferences.PathFavorites[0] != "/alpha" || preferences.PanelSort.Left.Column != fsbrowser.SortSize {
		t.Fatalf("unrelated preferences changed: %#v", preferences)
	}
}

func TestOpenWithAffinityReportsCorruptAndUnwritablePreferences(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(`{"version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newPreferencesStore(dir)
	if _, err := store.OpenWithAffinity("public.text"); err == nil {
		t.Fatal("expected corrupt read error")
	}
	if _, err := store.ListOpenWithAffinities(); err == nil {
		t.Fatal("expected corrupt list error")
	}
	if _, err := store.DeleteOpenWithAffinity("public.text"); err == nil {
		t.Fatal("expected corrupt delete error")
	}
	if err := store.SaveOpenWithAffinity("public.text", "com.example.Text"); err == nil {
		t.Fatal("expected corrupt save error")
	}

	fileInsteadOfDir := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(fileInsteadOfDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := newPreferencesStore(fileInsteadOfDir).SaveOpenWithAffinity("public.text", "com.example.Text"); err == nil {
		t.Fatal("expected unwritable preferences error")
	}
	if _, err := newPreferencesStore(fileInsteadOfDir).DeleteOpenWithAffinity("public.text"); err == nil {
		t.Fatal("expected unwritable delete error")
	}
}

func TestNormalizePanelSortColumnAcceptsMetadataColumns(t *testing.T) {
	columns := []fsbrowser.SortColumn{
		fsbrowser.SortCreated,
		fsbrowser.SortChanged,
		fsbrowser.SortAccessed,
		fsbrowser.SortUID,
		fsbrowser.SortGID,
		fsbrowser.SortMode,
		fsbrowser.SortPermissions,
		fsbrowser.SortCompressedSize,
		fsbrowser.SortCompressionRatio,
	}
	for _, column := range columns {
		if got := normalizePanelSortColumn(column); got != column {
			t.Fatalf("normalize %q = %q", column, got)
		}
	}
}

func TestPreferencesStoreRejectsDuplicateSFTPProfileNames(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	saved := store.SaveSFTPProfile(testPreferencesSFTPProfile("sftp-1", "Production"))
	if saved.Error != "" {
		t.Fatalf("save first profile: %v", saved.Error)
	}

	duplicate := store.SaveSFTPProfile(testPreferencesSFTPProfile("sftp-2", " production "))
	if duplicate.Error != `A connection named "production" already exists.` {
		t.Fatalf("expected duplicate-name error, got %#v", duplicate)
	}

	edited := store.SaveSFTPProfile(testPreferencesSFTPProfile("sftp-1", " production "))
	if edited.Error != "" {
		t.Fatalf("editing same profile name should be allowed, got %#v", edited)
	}
}

func TestAppMigratedPanelSortNormalizesInvalidValues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(`{
  "version": 1,
  "panelSort": {
    "left": { "column": "bogus", "direction": "sideways" },
    "right": { "column": " SIZE ", "direction": " DESC " }
  }
}`), 0600); err != nil {
		t.Fatalf("write preferences: %v", err)
	}
	app := &App{preferences: newPreferencesStore(dir), lastPanelPaths: newLastPanelPathsStore(dir, true)}

	result := app.LoadPanelSortPreferences()

	if result.Error != "" {
		t.Fatalf("load panel sort: %v", result.Error)
	}
	want := fsbrowser.PanelSortPreferences{
		Left:  fsbrowser.PanelSortState{Column: fsbrowser.SortName, Direction: fsbrowser.SortAscending},
		Right: fsbrowser.PanelSortState{Column: fsbrowser.SortSize, Direction: fsbrowser.SortDescending},
	}
	if !samePanelSortPreferences(result.Preferences, want) {
		t.Fatalf("expected normalized sort %#v, got %#v", want, result.Preferences)
	}
}

func TestPreferencesStoreMissingFileTableColumnsDefaults(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	result := store.LoadFileTableColumnPreferences()
	if result.Error != "" {
		t.Fatalf("expected missing preferences to be non-fatal, got %q", result.Error)
	}
	if !sameFileTableColumnPreferences(result.Preferences, defaultFileTableColumnPreferences()) {
		t.Fatalf("expected default columns, got %#v", result.Preferences)
	}
}

func TestPreferencesStoreFileTableColumnsNormalizesAndRoundTrips(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	saved := store.SaveFileTableColumnPreferences(fsbrowser.FileTableColumnPreferences{
		Columns: []string{" kind ", "unknown", "baseName", "kind", "path", "created", "changed", "accessed", "uid", "gid", "mode", "permissions", "compressedSize", "compressionRatio", ""},
		Layout: &fsbrowser.FileTableColumnLayout{
			ColumnIDs: []string{"kind", "baseName", "path", "created", "changed", "accessed", "uid", "gid", "mode", "permissions", "compressedSize", "compressionRatio"},
			Weights:   []float64{220, 90, 180, 132, 132, 132, 68, 68, 68, 96, 108, 76},
		},
	})
	if saved.Error != "" {
		t.Fatalf("save file table columns: %v", saved.Error)
	}
	want := fsbrowser.FileTableColumnPreferences{
		Columns: []string{"kind", "baseName", "path", "created", "changed", "accessed", "uid", "gid", "mode", "permissions", "compressedSize", "compressionRatio"},
		Layout: &fsbrowser.FileTableColumnLayout{
			ColumnIDs: []string{"kind", "baseName", "path", "created", "changed", "accessed", "uid", "gid", "mode", "permissions", "compressedSize", "compressionRatio"},
			Weights:   []float64{220, 90, 180, 132, 132, 132, 68, 68, 68, 96, 108, 76},
		},
	}
	if !sameFileTableColumnPreferences(saved.Preferences, want) {
		t.Fatalf("expected normalized saved columns %#v, got %#v", want, saved.Preferences)
	}

	loaded := store.LoadFileTableColumnPreferences()
	if loaded.Error != "" {
		t.Fatalf("load file table columns: %v", loaded.Error)
	}
	if !sameFileTableColumnPreferences(loaded.Preferences, want) {
		t.Fatalf("expected loaded columns %#v, got %#v", want, loaded.Preferences)
	}
}

func TestPreferencesStoreFileTableColumnsDropsInvalidLayout(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	saved := store.SaveFileTableColumnPreferences(fsbrowser.FileTableColumnPreferences{
		Columns: []string{"name", "kind", "attributes"},
		Layout: &fsbrowser.FileTableColumnLayout{
			ColumnIDs: []string{"kind", "name", "attributes"},
			Weights:   []float64{220, 90, 180},
		},
	})
	if saved.Error != "" {
		t.Fatalf("save file table columns: %v", saved.Error)
	}
	if saved.Preferences.Layout != nil {
		t.Fatalf("expected mismatched layout to be dropped, got %#v", saved.Preferences.Layout)
	}
}

func TestPreferencesStoreFileTableColumnsFallbackWhenNoValidColumns(t *testing.T) {
	store := newPreferencesStore(t.TempDir())

	saved := store.SaveFileTableColumnPreferences(fsbrowser.FileTableColumnPreferences{
		Columns: []string{"", "bogus"},
	})
	if saved.Error != "" {
		t.Fatalf("save file table columns: %v", saved.Error)
	}
	if !sameFileTableColumnPreferences(saved.Preferences, defaultFileTableColumnPreferences()) {
		t.Fatalf("expected default columns, got %#v", saved.Preferences)
	}
}

func TestPreferencesStoreFileTableColumnsPreserveOtherPreferences(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	favorites := store.SavePathFavorites([]string{"/alpha", "/beta"})
	if favorites.Error != "" {
		t.Fatalf("save favorites: %v", favorites.Error)
	}

	columns := fsbrowser.FileTableColumnPreferences{Columns: []string{"name", "kind", "attributes"}}
	if result := store.SaveFileTableColumnPreferences(columns); result.Error != "" {
		t.Fatalf("save columns: %v", result.Error)
	}

	if loadedFavorites := store.ListPathFavorites(); !sameStrings(loadedFavorites.Paths, favorites.Paths) {
		t.Fatalf("expected favorites to survive columns save %#v, got %#v", favorites.Paths, loadedFavorites.Paths)
	}
}

func TestWorkspaceStateUIStateNormalizesAndRoundTrips(t *testing.T) {
	store := newLastPanelPathsStore(t.TempDir(), true)

	saved := store.SaveUIState(fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{
			Left:  "thumbnails",
			Right: "bogus",
		},
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{" /alpha", "", "/beta", "/alpha", "/beta "},
			Right: []string{"/right"},
		},
		ActivePanel: "right",
		MainWindow: fsbrowser.MainWindowPreferences{
			X:         20,
			Y:         30,
			Width:     1280,
			Height:    820,
			Maximized: true,
		},
	})
	if saved.Error != "" {
		t.Fatalf("save ui state: %v", saved.Error)
	}
	want := fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{
			Left:  "thumbnails",
			Right: "details",
		},
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{"/alpha", "/beta", "/beta "},
			Right: []string{"/right"},
		},
		ActivePanel: "right",
		MainWindow: fsbrowser.MainWindowPreferences{
			X:         20,
			Y:         30,
			Width:     1280,
			Height:    820,
			Maximized: true,
		},
	}
	if !sameUIStatePreferences(saved.Preferences, want) {
		t.Fatalf("expected normalized ui state %#v, got %#v", want, saved.Preferences)
	}

	loaded := store.LoadUIState()
	if loaded.Error != "" {
		t.Fatalf("load ui state: %v", loaded.Error)
	}
	if !sameUIStatePreferences(loaded.Preferences, want) {
		t.Fatalf("expected loaded ui state %#v, got %#v", want, loaded.Preferences)
	}
}

func TestWorkspaceStateUIStateDropsInvalidGeometry(t *testing.T) {
	store := newLastPanelPathsStore(t.TempDir(), true)

	saved := store.SaveUIState(fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{Left: "bad", Right: "thumbnails"},
		ActivePanel:   "unknown",
		MainWindow: fsbrowser.MainWindowPreferences{
			Width:  100,
			Height: 100,
		},
	})
	if saved.Error != "" {
		t.Fatalf("save ui state: %v", saved.Error)
	}
	if saved.Preferences.ActivePanel != "left" || saved.Preferences.PanelViewMode.Left != "details" || saved.Preferences.MainWindow.Width != 0 {
		t.Fatalf("expected invalid ui state fields to fall back, got %#v", saved.Preferences)
	}
}

func TestNormalizePathFavoritesCapsAtLimit(t *testing.T) {
	paths := make([]string, 0, maxPathFavorites+10)
	for index := 0; index < maxPathFavorites+10; index++ {
		paths = append(paths, filepath.Join("/favorite", string(rune('a'+index%26)), string(rune('A'+index%26)), string(rune('0'+index%10))))
	}

	normalized := normalizePathFavorites(paths)

	if len(normalized) != maxPathFavorites {
		t.Fatalf("expected cap %d, got %d", maxPathFavorites, len(normalized))
	}
}

func TestPreferencesStoreCreatesConfigDirectoryAndCleansTemporaryFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "config")
	store := newPreferencesStore(dir)

	result := store.SavePathFavorites([]string{"/alpha"})
	if result.Error != "" {
		t.Fatalf("save favorites: %v", result.Error)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read config directory: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !sameStrings(names, []string{preferencesFileName}) {
		t.Fatalf("expected only preferences file after atomic save, got %#v", names)
	}
}

func TestPreferencesStoreUsesUserConfigDirWhenNoOverrideIsSet(t *testing.T) {
	root := t.TempDir()
	store := newPreferencesStore("")
	store.userConfigDir = func() (string, error) {
		return root, nil
	}

	filePath, err := store.preferencesPath()
	if err != nil {
		t.Fatalf("preferences path: %v", err)
	}
	if want := filepath.Join(root, appConfigDirectoryName, preferencesFileName); filePath != want {
		t.Fatalf("expected default path %q, got %q", want, filePath)
	}
}

func TestPreferencesStoreReportsUserConfigDirError(t *testing.T) {
	store := newPreferencesStore("")
	store.userConfigDir = func() (string, error) {
		return "", errors.New("config unavailable")
	}

	result := store.ListPathFavorites()

	if result.Error == "" {
		t.Fatal("expected user config dir error")
	}
}

func TestAppPathFavoritesAPIsReturnStoreResults(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	if err := os.Mkdir(alpha, 0700); err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	if err := os.Mkdir(beta, 0700); err != nil {
		t.Fatalf("create beta: %v", err)
	}
	app := &App{
		browser:     fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences: newPreferencesStore(t.TempDir()),
	}
	defer app.browser.Close()

	saved := app.SavePathFavorites([]string{alpha, beta, alpha})
	if saved.Error != "" {
		t.Fatalf("save favorites: %v", saved.Error)
	}
	if want := []string{alpha, beta}; !sameStrings(saved.Paths, want) {
		t.Fatalf("expected saved favorites %#v, got %#v", want, saved.Paths)
	}

	loaded := app.ListPathFavorites()
	if loaded.Error != "" {
		t.Fatalf("list favorites: %v", loaded.Error)
	}
	if !sameStrings(loaded.Paths, saved.Paths) {
		t.Fatalf("expected listed favorites %#v, got %#v", saved.Paths, loaded.Paths)
	}
}

func TestAppPathFavoritesDropsInvalidRestoredPaths(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid: %v", err)
	}
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, preferencesFileName), []byte(`{
  "version": 1,
  "pathFavorites": [`+quoteJSON(valid)+`, `+quoteJSON(filepath.Join(root, "missing"))+`, "rizek://network"]
}`), 0600); err != nil {
		t.Fatalf("write preferences: %v", err)
	}
	app := &App{
		browser:     fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences: newPreferencesStore(configDir),
	}
	defer app.browser.Close()

	loaded := app.ListPathFavorites()

	if !strings.Contains(loaded.Error, "rizek://network") || strings.Contains(loaded.Error, "missing") {
		t.Fatalf("expected only the virtual favorite to report an error, got %q", loaded.Error)
	}
	if !sameStrings(loaded.Paths, []string{valid, filepath.Join(root, "missing")}) {
		t.Fatalf("expected valid and missing favorites, got %#v", loaded.Paths)
	}
}

func TestAppPathFavoritesKeepMissingPathsAcrossSave(t *testing.T) {
	root := t.TempDir()
	kept := filepath.Join(root, "kept")
	unmounted := filepath.Join(root, "unmounted")
	added := filepath.Join(root, "added")
	for _, path := range []string{kept, unmounted, added} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
	}
	app := &App{
		browser:     fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences: newPreferencesStore(t.TempDir()),
	}
	defer app.browser.Close()
	if saved := app.SavePathFavorites([]string{kept, unmounted}); saved.Error != "" {
		t.Fatalf("save favorites: %v", saved.Error)
	}
	if err := os.Remove(unmounted); err != nil {
		t.Fatalf("remove unmounted: %v", err)
	}

	listed := app.ListPathFavorites()
	if listed.Error != "" {
		t.Fatalf("list favorites: %v", listed.Error)
	}
	saved := app.SavePathFavorites(append(listed.Paths, added))

	want := []string{kept, unmounted, added}
	if saved.Error != "" || !sameStrings(saved.Paths, want) {
		t.Fatalf("expected saved favorites %#v, got %#v (error %q)", want, saved.Paths, saved.Error)
	}
	if reloaded := app.ListPathFavorites(); !sameStrings(reloaded.Paths, want) {
		t.Fatalf("expected reloaded favorites %#v, got %#v", want, reloaded.Paths)
	}
}

func TestAppPathFavoritesRejectsSandboxDeniedPaths(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid: %v", err)
	}
	outside := t.TempDir()
	policy, err := fsbrowser.NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	app := &App{
		browser:     fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: policy}),
		preferences: newPreferencesStore(t.TempDir()),
	}
	defer app.browser.Close()

	saved := app.SavePathFavorites([]string{valid, outside})

	if saved.Error == "" || !strings.Contains(saved.Error, "path favorite ignored") {
		t.Fatalf("expected sandbox-denied favorite error, got %#v", saved)
	}
	if !sameStrings(saved.Paths, []string{valid}) {
		t.Fatalf("expected only valid sandbox favorite, got %#v", saved.Paths)
	}
	loaded := app.ListPathFavorites()
	if loaded.Error != "" {
		t.Fatalf("load favorites: %v", loaded.Error)
	}
	if !sameStrings(loaded.Paths, []string{valid}) {
		t.Fatalf("expected persisted sandbox favorites %#v, got %#v", saved.Paths, loaded.Paths)
	}
}

func TestAppPathFavoritesAPIsReturnPersistenceErrors(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(configFile, []byte("x"), 0600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid: %v", err)
	}
	app := &App{
		browser:     fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences: newPreferencesStore(configFile),
	}
	defer app.browser.Close()

	result := app.SavePathFavorites([]string{valid})

	if result.Error == "" {
		t.Fatal("expected save error")
	}
	if !sameStrings(result.Paths, []string{valid}) {
		t.Fatalf("expected normalized paths to be returned with error, got %#v", result.Paths)
	}
}

func TestAppPanelSortPreferencesAPIsReturnStoreResults(t *testing.T) {
	app := &App{
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}
	sort := fsbrowser.PanelSortPreferences{
		Left:  fsbrowser.PanelSortState{Column: fsbrowser.SortModified, Direction: fsbrowser.SortDescending},
		Right: fsbrowser.PanelSortState{Column: fsbrowser.SortExtension, Direction: fsbrowser.SortAscending},
	}

	saved := app.SavePanelSortPreferences(sort)
	if saved.Error != "" {
		t.Fatalf("save panel sort: %v", saved.Error)
	}
	if !samePanelSortPreferences(saved.Preferences, sort) {
		t.Fatalf("expected saved panel sort %#v, got %#v", sort, saved.Preferences)
	}

	loaded := app.LoadPanelSortPreferences()
	if loaded.Error != "" {
		t.Fatalf("load panel sort: %v", loaded.Error)
	}
	if !samePanelSortPreferences(loaded.Preferences, sort) {
		t.Fatalf("expected loaded panel sort %#v, got %#v", sort, loaded.Preferences)
	}
}

func TestAppPanelSortPreferencesAPIsReturnPersistenceErrors(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(configFile, []byte("x"), 0600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	app := &App{
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(configFile, true),
	}

	result := app.SavePanelSortPreferences(fsbrowser.PanelSortPreferences{
		Left: fsbrowser.PanelSortState{Column: fsbrowser.SortModified, Direction: fsbrowser.SortDescending},
	})

	if result.Error == "" {
		t.Fatal("expected save error")
	}
	want := fsbrowser.PanelSortPreferences{
		Left:  fsbrowser.PanelSortState{Column: fsbrowser.SortModified, Direction: fsbrowser.SortDescending},
		Right: fsbrowser.PanelSortState{Column: fsbrowser.SortName, Direction: fsbrowser.SortAscending},
	}
	if !samePanelSortPreferences(result.Preferences, want) {
		t.Fatalf("expected normalized sort with error %#v, got %#v", want, result.Preferences)
	}
}

func TestAppFileTableColumnPreferencesAPIsReturnStoreResults(t *testing.T) {
	app := &App{
		preferences: newPreferencesStore(t.TempDir()),
	}
	columns := fsbrowser.FileTableColumnPreferences{
		Columns: []string{"path", "attributes", "name"},
	}

	saved := app.SaveFileTableColumnPreferences(columns)
	if saved.Error != "" {
		t.Fatalf("save file table columns: %v", saved.Error)
	}
	if !sameFileTableColumnPreferences(saved.Preferences, columns) {
		t.Fatalf("expected saved columns %#v, got %#v", columns, saved.Preferences)
	}

	loaded := app.LoadFileTableColumnPreferences()
	if loaded.Error != "" {
		t.Fatalf("load file table columns: %v", loaded.Error)
	}
	if !sameFileTableColumnPreferences(loaded.Preferences, columns) {
		t.Fatalf("expected loaded columns %#v, got %#v", columns, loaded.Preferences)
	}
}

func TestAppFileTableColumnPreferencesNilStoreDoesNotPanic(t *testing.T) {
	app := &App{}

	loaded := app.LoadFileTableColumnPreferences()
	if loaded.Error != "" {
		t.Fatalf("load nil columns: %v", loaded.Error)
	}
	if !sameFileTableColumnPreferences(loaded.Preferences, defaultFileTableColumnPreferences()) {
		t.Fatalf("expected default loaded columns, got %#v", loaded.Preferences)
	}

	saved := app.SaveFileTableColumnPreferences(fsbrowser.FileTableColumnPreferences{
		Columns: []string{"kind", "unknown", "name"},
	})
	want := fsbrowser.FileTableColumnPreferences{Columns: []string{"kind", "name"}}
	if saved.Error != "" {
		t.Fatalf("save nil columns: %v", saved.Error)
	}
	if !sameFileTableColumnPreferences(saved.Preferences, want) {
		t.Fatalf("expected normalized saved columns %#v, got %#v", want, saved.Preferences)
	}
}

func TestAppFileTableColumnPreferencesAPIsReturnPersistenceErrors(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(configFile, []byte("x"), 0600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	app := &App{
		preferences: newPreferencesStore(configFile),
	}

	result := app.SaveFileTableColumnPreferences(fsbrowser.FileTableColumnPreferences{
		Columns: []string{"modified", "path"},
	})

	if result.Error == "" {
		t.Fatal("expected save error")
	}
	want := fsbrowser.FileTableColumnPreferences{Columns: []string{"modified", "path"}}
	if !sameFileTableColumnPreferences(result.Preferences, want) {
		t.Fatalf("expected normalized columns with error %#v, got %#v", want, result.Preferences)
	}
}

func TestAppUIStatePreferencesAPIsPruneMissingPanelPathHistory(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "left")
	right := filepath.Join(root, "right")
	if err := os.Mkdir(left, 0700); err != nil {
		t.Fatalf("create left: %v", err)
	}
	if err := os.Mkdir(right, 0700); err != nil {
		t.Fatalf("create right: %v", err)
	}
	missing := filepath.Join(root, "missing")
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}
	defer app.browser.Close()

	saved := app.SaveUIStatePreferences(fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{Left: "thumbnails", Right: "details"},
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{left, missing},
			Right: []string{right},
		},
		ActivePanel: "right",
	})

	if saved.Error != "" {
		t.Fatalf("expected missing history entry to be pruned silently, got %#v", saved)
	}
	if !sameStrings(saved.Preferences.PanelPathHistory.Left, []string{left}) {
		t.Fatalf("expected missing left history to be dropped, got %#v", saved.Preferences.PanelPathHistory.Left)
	}
	if !sameStrings(saved.Preferences.PanelPathHistory.Right, []string{right}) {
		t.Fatalf("expected valid right history, got %#v", saved.Preferences.PanelPathHistory.Right)
	}

	loaded := app.LoadUIStatePreferences()
	if loaded.Error != "" {
		t.Fatalf("load ui state: %v", loaded.Error)
	}
	if !sameUIStatePreferences(loaded.Preferences, saved.Preferences) {
		t.Fatalf("expected loaded ui state %#v, got %#v", saved.Preferences, loaded.Preferences)
	}
}

func TestAppLoadUIStatePreferencesPrunesDeletedPanelPathHistory(t *testing.T) {
	root := t.TempDir()
	deleted := filepath.Join(root, "deleted")
	kept := filepath.Join(root, "kept")
	if err := os.Mkdir(deleted, 0700); err != nil {
		t.Fatalf("create deleted: %v", err)
	}
	if err := os.Mkdir(kept, 0700); err != nil {
		t.Fatalf("create kept: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}
	defer app.browser.Close()

	saved := app.SaveUIStatePreferences(fsbrowser.UIStatePreferences{
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{deleted, kept},
			Right: []string{kept},
		},
	})
	if saved.Error != "" {
		t.Fatalf("save ui state: %v", saved.Error)
	}
	if err := os.Remove(deleted); err != nil {
		t.Fatalf("delete history dir: %v", err)
	}

	loaded := app.LoadUIStatePreferences()

	if loaded.Error != "" {
		t.Fatalf("expected deleted history entry to be pruned silently, got %v", loaded.Error)
	}
	if !sameStrings(loaded.Preferences.PanelPathHistory.Left, []string{kept}) {
		t.Fatalf("expected deleted left history to be dropped, got %#v", loaded.Preferences.PanelPathHistory.Left)
	}
	if !sameStrings(loaded.Preferences.PanelPathHistory.Right, []string{kept}) {
		t.Fatalf("expected right history to remain, got %#v", loaded.Preferences.PanelPathHistory.Right)
	}
}

func TestAppUIStatePreferencesRejectsSandboxDeniedHistory(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid: %v", err)
	}
	outside := t.TempDir()
	policy, err := fsbrowser.NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: policy}),
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}
	defer app.browser.Close()

	saved := app.SaveUIStatePreferences(fsbrowser.UIStatePreferences{
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left: []string{valid, outside},
		},
	})

	if saved.Error == "" {
		t.Fatal("expected sandbox-denied history error")
	}
	if !sameStrings(saved.Preferences.PanelPathHistory.Left, []string{valid}) {
		t.Fatalf("expected only valid sandbox history, got %#v", saved.Preferences.PanelPathHistory.Left)
	}
}

func TestAppUIStatePreferencesReportsStrictHistoryValidationErrors(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	filePath := filepath.Join(root, "file.txt")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid: %v", err)
	}
	if err := os.WriteFile(filePath, []byte("not a directory"), 0600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences:    newPreferencesStore(t.TempDir()),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}
	defer app.browser.Close()

	saved := app.SaveUIStatePreferences(fsbrowser.UIStatePreferences{
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{valid, "bad\x00path", "rizek://network"},
			Right: []string{filePath},
		},
	})

	if saved.Error == "" {
		t.Fatal("expected strict history validation errors")
	}
	for _, want := range []string{"bad\x00path", "rizek://network", "path is not a directory"} {
		if !strings.Contains(saved.Error, want) {
			t.Fatalf("expected error %q to contain %q", saved.Error, want)
		}
	}
	if !sameStrings(saved.Preferences.PanelPathHistory.Left, []string{valid}) {
		t.Fatalf("expected only valid left history, got %#v", saved.Preferences.PanelPathHistory.Left)
	}
	if len(saved.Preferences.PanelPathHistory.Right) != 0 {
		t.Fatalf("expected invalid right history to be dropped, got %#v", saved.Preferences.PanelPathHistory.Right)
	}
}

func quoteJSON(value string) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func sameStrings(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func samePanelSortPreferences(left fsbrowser.PanelSortPreferences, right fsbrowser.PanelSortPreferences) bool {
	return left.Left == right.Left && left.Right == right.Right
}

func sameFileTableColumnPreferences(left fsbrowser.FileTableColumnPreferences, right fsbrowser.FileTableColumnPreferences) bool {
	if !sameStrings(left.Columns, right.Columns) {
		return false
	}
	if left.Layout == nil || right.Layout == nil {
		return left.Layout == right.Layout
	}
	if !sameStrings(left.Layout.ColumnIDs, right.Layout.ColumnIDs) || len(left.Layout.Weights) != len(right.Layout.Weights) {
		return false
	}
	for index := range left.Layout.Weights {
		if left.Layout.Weights[index] != right.Layout.Weights[index] {
			return false
		}
	}
	return true
}

func sameUIStatePreferences(left fsbrowser.UIStatePreferences, right fsbrowser.UIStatePreferences) bool {
	return left.PanelViewMode == right.PanelViewMode &&
		sameStrings(left.PanelPathHistory.Left, right.PanelPathHistory.Left) &&
		sameStrings(left.PanelPathHistory.Right, right.PanelPathHistory.Right) &&
		left.ActivePanel == right.ActivePanel &&
		left.MainWindow == right.MainWindow
}

func testPreferencesSFTPProfile(id string, name string) fsbrowser.SFTPProfile {
	return fsbrowser.SFTPProfile{
		ID:                id,
		Name:              name,
		Host:              "example.test",
		Port:              22,
		Username:          "tester",
		AuthMethod:        fsbrowser.SFTPAuthPassword,
		DefaultRemotePath: "/",
	}
}

func TestDockActivityPreferenceDefaultsForExistingFiles(t *testing.T) {
	for _, body := range []string{
		`{"version":5}`,
		`{"version":5,"panelsDisplay":{"dateTimeStyle":"commander","dateTimePrecision":"minutes","fileSizeStyle":"raw_bytes","tooltipDisclosure":"option"}}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		loaded := newPreferencesStore(dir).LoadPreferencesSnapshot()
		if loaded.Error != "" || !loaded.Preferences.PanelsDisplay.DockActivityEnabled {
			t.Fatalf("legacy preferences: %+v", loaded)
		}
	}
}
