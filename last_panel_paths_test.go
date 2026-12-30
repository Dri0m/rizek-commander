package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestLastPanelPathsStoreMissingFileReturnsEmptyPaths(t *testing.T) {
	store := newLastPanelPathsStore(t.TempDir(), true)

	result := store.Load()

	if result.Error != "" {
		t.Fatalf("expected missing last panel paths to be non-fatal, got %q", result.Error)
	}
	if result.Paths.LeftPath != "" || result.Paths.RightPath != "" {
		t.Fatalf("expected empty paths, got %#v", result.Paths)
	}
}

func TestLastPanelPathsStoreReportsCorruptJSONWithoutCrashing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, lastPanelPathsFileName), []byte(`{"version":`), 0600); err != nil {
		t.Fatalf("write corrupt last panel paths: %v", err)
	}
	store := newLastPanelPathsStore(dir, true)

	result := store.Load()

	if result.Error == "" {
		t.Fatal("expected corrupt JSON to return an error")
	}
	if result.Paths.LeftPath != "" || result.Paths.RightPath != "" {
		t.Fatalf("expected corrupt paths to return empty paths, got %#v", result.Paths)
	}
}

func TestLastPanelPathsStoreRejectsAndPreservesFutureVersion(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, lastPanelPathsFileName)
	future := []byte(`{"version":3,"leftPath":"/future-left","rightPath":"/future-right","futureField":true}`)
	if err := os.WriteFile(filePath, future, 0600); err != nil {
		t.Fatalf("write future last panel paths: %v", err)
	}
	store := newLastPanelPathsStore(dir, true)

	loaded := store.Load()
	if loaded.Error == "" || !strings.Contains(loaded.Error, "unsupported workspace state version 3") {
		t.Fatalf("expected future-version load error, got %#v", loaded)
	}
	saved := store.Save(fsbrowser.LastPanelPaths{LeftPath: "/older-left", RightPath: "/older-right"})
	if saved.Error == "" || !strings.Contains(saved.Error, "unsupported workspace state version 3") {
		t.Fatalf("expected future-version save error, got %#v", saved)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read preserved last panel paths: %v", err)
	}
	if string(data) != string(future) {
		t.Fatalf("future last panel paths were rewritten:\n%s", data)
	}
}

func TestLastPanelPathsStorePreservesFutureVersionWrittenBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, lastPanelPathsFileName)
	if err := os.WriteFile(filePath, []byte(`{"version":1,"leftPath":"/current-left","rightPath":"/current-right"}`), 0600); err != nil {
		t.Fatalf("write current last panel paths: %v", err)
	}
	future := []byte(`{"version":3,"leftPath":"/future-left","rightPath":"/future-right","futureField":true}`)
	store := newLastPanelPathsStore(dir, true)
	store.beforeCommit = func() {
		if err := os.WriteFile(filePath, future, 0600); err != nil {
			t.Fatalf("install future last panel paths before commit: %v", err)
		}
	}

	saved := store.Save(fsbrowser.LastPanelPaths{LeftPath: "/older-left", RightPath: "/older-right"})
	if saved.Error == "" || !strings.Contains(saved.Error, "unsupported workspace state version 3") {
		t.Fatalf("expected pre-commit future-version error, got %#v", saved)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read preserved last panel paths: %v", err)
	}
	if string(data) != string(future) {
		t.Fatalf("future last panel paths were rewritten:\n%s", data)
	}
}

func TestLastPanelPathsStoreSaveNormalizesAndRoundTrips(t *testing.T) {
	store := newLastPanelPathsStore(t.TempDir(), true)

	saved := store.Save(fsbrowser.LastPanelPaths{LeftPath: " /alpha", RightPath: "\t/beta "})
	if saved.Error != "" {
		t.Fatalf("save last panel paths: %v", saved.Error)
	}
	if saved.Paths.LeftPath != "/alpha" || saved.Paths.RightPath != "/beta " {
		t.Fatalf("expected normalized paths, got %#v", saved.Paths)
	}

	loaded := store.Load()
	if loaded.Error != "" {
		t.Fatalf("load last panel paths: %v", loaded.Error)
	}
	if loaded.Paths != saved.Paths {
		t.Fatalf("expected loaded paths %#v, got %#v", saved.Paths, loaded.Paths)
	}

	filePath, err := store.lastPanelPathsPath()
	if err != nil {
		t.Fatalf("last panel paths path: %v", err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read saved last panel paths: %v", err)
	}
	var stored storedLastPanelPaths
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("decode saved last panel paths: %v", err)
	}
	if stored.Version != lastPanelPathsVersion {
		t.Fatalf("expected version %d, got %d", lastPanelPathsVersion, stored.Version)
	}
	if stored.LeftPath != "/alpha" || stored.RightPath != "/beta " {
		t.Fatalf("expected stored normalized paths, got %#v", stored)
	}
}

func TestWorkspaceStateMigratesVersionOneAndRoundTripsRuntimeFamilies(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, lastPanelPathsFileName)
	if err := os.WriteFile(filePath, []byte(`{"version":1,"leftPath":"/left","rightPath":"/right"}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := newLastPanelPathsStore(dir, true)
	if paths := store.Load(); paths.Error != "" || paths.Paths.LeftPath != "/left" {
		t.Fatalf("migrated paths = %#v", paths)
	}
	sort := fsbrowser.PanelSortPreferences{
		Left:  fsbrowser.PanelSortState{Column: fsbrowser.SortSize, Direction: fsbrowser.SortDescending},
		Right: fsbrowser.PanelSortState{Column: fsbrowser.SortModified, Direction: fsbrowser.SortAscending},
	}
	if saved := store.SavePanelSort(sort); saved.Error != "" {
		t.Fatalf("save sort: %s", saved.Error)
	}
	state := defaultUIStatePreferences()
	state.ActivePanel = "right"
	state.PanelViewMode.Left = "thumbnails"
	state.PanelPathHistory.Left = []string{"/left"}
	state.MainWindow = fsbrowser.MainWindowPreferences{X: 10, Y: 20, Width: 900, Height: 600}
	if saved := store.SaveUIState(state); saved.Error != "" {
		t.Fatalf("save ui state: %s", saved.Error)
	}
	if got := store.LoadPanelSort(); got.Error != "" || !samePanelSortPreferences(got.Preferences, sort) {
		t.Fatalf("loaded sort = %#v", got)
	}
	if got := store.LoadUIState(); got.Error != "" || got.Preferences.ActivePanel != "right" || got.Preferences.PanelViewMode.Left != "thumbnails" || len(got.Preferences.PanelPathHistory.Left) != 1 || got.Preferences.MainWindow.Width != 900 {
		t.Fatalf("loaded ui state = %#v", got)
	}
}

func TestLastPanelPathsStoreCreatesConfigDirectoryAndCleansTemporaryFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "config")
	store := newLastPanelPathsStore(dir, true)

	result := store.Save(fsbrowser.LastPanelPaths{LeftPath: "/alpha", RightPath: "/beta"})
	if result.Error != "" {
		t.Fatalf("save last panel paths: %v", result.Error)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read config directory: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !sameStrings(names, []string{lastPanelPathsFileName}) {
		t.Fatalf("expected only last panel paths file after atomic save, got %#v", names)
	}
}

func TestLastPanelPathsStoreUsesUserConfigDirWhenNoOverrideIsSet(t *testing.T) {
	root := t.TempDir()
	store := newLastPanelPathsStore("", true)
	store.userConfigDir = func() (string, error) {
		return root, nil
	}

	filePath, err := store.lastPanelPathsPath()
	if err != nil {
		t.Fatalf("last panel paths path: %v", err)
	}
	if want := filepath.Join(root, appConfigDirectoryName, lastPanelPathsFileName); filePath != want {
		t.Fatalf("expected default path %q, got %q", want, filePath)
	}
}

func TestLastPanelPathsStoreReportsUserConfigDirError(t *testing.T) {
	store := newLastPanelPathsStore("", true)
	store.userConfigDir = func() (string, error) {
		return "", errors.New("config unavailable")
	}

	result := store.Load()

	if result.Error == "" {
		t.Fatal("expected user config dir error")
	}
}

func TestLastPanelPathsStoreDisabledDoesNotReadOrWrite(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, lastPanelPathsFileName), []byte(`{"version":1,"leftPath":"/stale","rightPath":"/stale"}`), 0600); err != nil {
		t.Fatalf("write disabled fixture: %v", err)
	}
	store := newLastPanelPathsStore(dir, false)

	loaded := store.Load()
	if loaded.Error != "" || loaded.Paths.LeftPath != "" || loaded.Paths.RightPath != "" {
		t.Fatalf("expected disabled load to return empty result, got %#v", loaded)
	}

	saveDir := filepath.Join(t.TempDir(), "config")
	disabledSave := newLastPanelPathsStore(saveDir, false)
	saved := disabledSave.Save(fsbrowser.LastPanelPaths{LeftPath: "/alpha", RightPath: "/beta"})
	if saved.Error != "" {
		t.Fatalf("expected disabled save to be non-fatal, got %q", saved.Error)
	}
	if _, err := os.Stat(filepath.Join(saveDir, lastPanelPathsFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected disabled save not to create file, stat err=%v", err)
	}
}

func TestAppLastPanelPathsAPIsSaveLoadAndValidatePaths(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "left")
	right := filepath.Join(root, "right")
	if err := os.Mkdir(left, 0700); err != nil {
		t.Fatalf("create left: %v", err)
	}
	if err := os.Mkdir(right, 0700); err != nil {
		t.Fatalf("create right: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}

	saved := app.SaveLastPanelPaths(fsbrowser.LastPanelPaths{LeftPath: left, RightPath: right})
	if saved.Error != "" {
		t.Fatalf("save last panel paths: %v", saved.Error)
	}
	if saved.Paths.LeftPath != left || saved.Paths.RightPath != right {
		t.Fatalf("expected saved absolute paths, got %#v", saved.Paths)
	}

	loaded := app.LoadLastPanelPaths()
	if loaded.Error != "" {
		t.Fatalf("load last panel paths: %v", loaded.Error)
	}
	if loaded.Paths != saved.Paths {
		t.Fatalf("expected loaded paths %#v, got %#v", saved.Paths, loaded.Paths)
	}

	stale := app.SaveLastPanelPaths(fsbrowser.LastPanelPaths{LeftPath: filepath.Join(root, "missing"), RightPath: right})
	if stale.Error != "" {
		t.Fatalf("expected missing path to be pruned silently, got %#v", stale)
	}
	if stale.Paths.LeftPath != "" || stale.Paths.RightPath != right {
		t.Fatalf("expected missing left path to be dropped, got %#v", stale.Paths)
	}
	loaded = app.LoadLastPanelPaths()
	if loaded.Error != "" {
		t.Fatalf("load pruned last panel paths: %v", loaded.Error)
	}
	if loaded.Paths.LeftPath != "" || loaded.Paths.RightPath != right {
		t.Fatalf("expected pruned paths to persist, got %#v", loaded.Paths)
	}
}

func TestAppLoadLastPanelPathsPrunesMissingRestoredPaths(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid dir: %v", err)
	}
	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, lastPanelPathsFileName), []byte(`{
  "version": 1,
  "leftPath": "`+valid+`",
  "rightPath": "`+filepath.Join(root, "missing")+`"
}`), 0600); err != nil {
		t.Fatalf("write last panel paths: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		lastPanelPaths: newLastPanelPathsStore(configDir, true),
	}

	loaded := app.LoadLastPanelPaths()

	if loaded.Error != "" {
		t.Fatalf("expected missing restored path to be pruned silently, got %v", loaded.Error)
	}
	if loaded.Paths.LeftPath != valid {
		t.Fatalf("expected valid left path to be preserved, got %#v", loaded.Paths)
	}
	if loaded.Paths.RightPath != "" {
		t.Fatalf("expected invalid right path to be dropped, got %#v", loaded.Paths)
	}
}

func TestAppLastPanelPathsReportsStrictValidationErrors(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	filePath := filepath.Join(root, "file.txt")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid dir: %v", err)
	}
	if err := os.WriteFile(filePath, []byte("not a directory"), 0600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}

	saved := app.SaveLastPanelPaths(fsbrowser.LastPanelPaths{LeftPath: valid, RightPath: filePath})
	if saved.Error == "" {
		t.Fatal("expected non-directory path to report an error")
	}
	if saved.Paths.LeftPath != valid || saved.Paths.RightPath != "" {
		t.Fatalf("expected only valid path to remain, got %#v", saved.Paths)
	}

	configDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, lastPanelPathsFileName), []byte(`{
  "version": 1,
  "leftPath": "`+valid+`",
  "rightPath": "`+filePath+`"
}`), 0600); err != nil {
		t.Fatalf("write last panel paths: %v", err)
	}
	app.lastPanelPaths = newLastPanelPathsStore(configDir, true)
	loaded := app.LoadLastPanelPaths()
	if loaded.Error == "" {
		t.Fatal("expected non-directory restored path to report an error")
	}
	if loaded.Paths.LeftPath != valid || loaded.Paths.RightPath != "" {
		t.Fatalf("expected loaded paths to preserve only valid side, got %#v", loaded.Paths)
	}
}

func TestAppLastPanelPathsRejectsSandboxDeniedPaths(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid")
	if err := os.Mkdir(valid, 0700); err != nil {
		t.Fatalf("create valid dir: %v", err)
	}
	outside := t.TempDir()
	policy, err := fsbrowser.NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: policy}),
		lastPanelPaths: newLastPanelPathsStore(t.TempDir(), true),
	}

	saved := app.SaveLastPanelPaths(fsbrowser.LastPanelPaths{LeftPath: valid, RightPath: outside})
	if saved.Error == "" {
		t.Fatal("expected sandbox-denied path to report an error")
	}
	if saved.Paths.LeftPath != valid || saved.Paths.RightPath != "" {
		t.Fatalf("expected only valid sandbox path to remain, got %#v", saved.Paths)
	}
}

func TestAppLastPanelPathsDisabledNoOps(t *testing.T) {
	dir := t.TempDir()
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		lastPanelPaths: newLastPanelPathsStore(dir, false),
	}

	saved := app.SaveLastPanelPaths(fsbrowser.LastPanelPaths{LeftPath: "/alpha", RightPath: "/beta"})
	if saved.Error != "" {
		t.Fatalf("expected disabled save to be non-fatal, got %q", saved.Error)
	}
	if _, err := os.Stat(filepath.Join(dir, lastPanelPathsFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected disabled app save not to create file, stat err=%v", err)
	}
	loaded := app.LoadLastPanelPaths()
	if loaded.Error != "" || loaded.Paths.LeftPath != "" || loaded.Paths.RightPath != "" {
		t.Fatalf("expected disabled app load to return empty result, got %#v", loaded)
	}
}
