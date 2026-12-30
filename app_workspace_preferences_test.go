package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestAppAppliesStartupActiveViewSortAndFramePolicies(t *testing.T) {
	for _, active := range []fsbrowser.ActivePanelPolicy{fsbrowser.ActivePanelRestore, fsbrowser.ActivePanelLeft, fsbrowser.ActivePanelRight} {
		t.Run(string(active), func(t *testing.T) {
			dir := t.TempDir()
			app := &App{
				preferences:    newPreferencesStore(dir),
				lastPanelPaths: newLastPanelPathsStore(dir, true),
			}
			state := defaultUIStatePreferences()
			state.ActivePanel = "right"
			state.PanelViewMode = fsbrowser.PanelViewModePreferences{Left: "details", Right: "thumbnails"}
			state.MainWindow = fsbrowser.MainWindowPreferences{X: 10, Y: 20, Width: 900, Height: 600}
			if saved := app.lastPanelPaths.SaveUIState(state); saved.Error != "" {
				t.Fatal(saved.Error)
			}
			sort := fsbrowser.PanelSortPreferences{
				Left:  fsbrowser.PanelSortState{Column: fsbrowser.SortSize, Direction: fsbrowser.SortDescending},
				Right: fsbrowser.PanelSortState{Column: fsbrowser.SortModified, Direction: fsbrowser.SortAscending},
			}
			if saved := app.lastPanelPaths.SavePanelSort(sort); saved.Error != "" {
				t.Fatal(saved.Error)
			}
			preferences := defaultPreferencesSnapshot()
			preferences.StartupWorkspace.ActivePanel = active
			preferences.StartupWorkspace.ViewSort = fsbrowser.ViewSortFixed
			preferences.StartupWorkspace.FixedLeftView = "thumbnails"
			preferences.StartupWorkspace.FixedRightView = "details"
			preferences.StartupWorkspace.FixedLeftSort = fsbrowser.PanelSortState{Column: fsbrowser.SortExtension, Direction: fsbrowser.SortAscending}
			preferences.StartupWorkspace.FixedRightSort = fsbrowser.PanelSortState{Column: fsbrowser.SortSize, Direction: fsbrowser.SortDescending}
			preferences.StartupWorkspace.FramePolicy = fsbrowser.MainFrameFixed
			preferences.StartupWorkspace.FixedFrame = fsbrowser.MainWindowPreferences{X: 30, Y: 40, Width: 1000, Height: 700}
			if saved := app.SavePreferencesSnapshot(preferences); saved.Error != "" {
				t.Fatal(saved.Error)
			}
			loadedState := app.LoadUIStatePreferences()
			wantActive := "right"
			if active == fsbrowser.ActivePanelLeft {
				wantActive = "left"
			}
			if loadedState.Error != "" || loadedState.Preferences.ActivePanel != wantActive || loadedState.Preferences.PanelViewMode.Left != "thumbnails" || loadedState.Preferences.PanelViewMode.Right != "details" || loadedState.Preferences.MainWindow.Width != 1000 {
				t.Fatalf("loaded state = %#v", loadedState)
			}
			loadedSort := app.LoadPanelSortPreferences()
			if loadedSort.Error != "" || loadedSort.Preferences.Left.Column != fsbrowser.SortExtension || loadedSort.Preferences.Right.Column != fsbrowser.SortSize {
				t.Fatalf("loaded sort = %#v", loadedSort)
			}
		})
	}
}

func TestAppHistoryDisabledDoesNotWriteAndClearRemovesPersistedHistory(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "left")
	if err := os.Mkdir(left, 0700); err != nil {
		t.Fatal(err)
	}
	configDir := t.TempDir()
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences:    newPreferencesStore(configDir),
		lastPanelPaths: newLastPanelPathsStore(configDir, true),
	}
	defer app.browser.Close()
	initial := defaultUIStatePreferences()
	initial.PanelPathHistory.Left = []string{left}
	if saved := app.SaveUIStatePreferences(initial); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	preferences := defaultPreferencesSnapshot()
	preferences.StartupWorkspace.RememberHistory = false
	if saved := app.SavePreferencesSnapshot(preferences); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	next := initial
	next.PanelPathHistory.Left = []string{root}
	if saved := app.SaveUIStatePreferences(next); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	raw := app.lastPanelPaths.LoadUIState()
	if len(raw.Preferences.PanelPathHistory.Left) != 1 || raw.Preferences.PanelPathHistory.Left[0] != left {
		t.Fatalf("disabled history was overwritten: %#v", raw.Preferences.PanelPathHistory.Left)
	}
	if cleared := app.ClearPanelHistory(); cleared.Error != "" || len(cleared.Preferences.PanelPathHistory.Left) != 0 {
		t.Fatalf("clear history = %#v", cleared)
	}
}

func TestAppFixedStartupPathsFallBackPerMissingPanel(t *testing.T) {
	root := t.TempDir()
	left := filepath.Join(root, "left")
	if err := os.Mkdir(left, 0700); err != nil {
		t.Fatal(err)
	}
	configDir := t.TempDir()
	app := &App{
		browser:        fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()}),
		preferences:    newPreferencesStore(configDir),
		lastPanelPaths: newLastPanelPathsStore(configDir, true),
	}
	defer app.browser.Close()
	preferences := defaultPreferencesSnapshot()
	preferences.StartupWorkspace.StartupPanels = fsbrowser.StartupPanelsFixed
	preferences.StartupWorkspace.FixedLeftPath = left
	preferences.StartupWorkspace.FixedRightPath = filepath.Join(root, "missing")
	if saved := app.SavePreferencesSnapshot(preferences); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	loaded := app.LoadLastPanelPaths()
	if loaded.Paths.LeftPath != left || loaded.Paths.RightPath != "" || loaded.Error == "" {
		t.Fatalf("fixed startup paths = %#v", loaded)
	}
	reloaded := app.LoadPreferencesSnapshot()
	if reloaded.Preferences.StartupWorkspace.FixedRightPath != filepath.Join(root, "missing") {
		t.Fatalf("missing fixed path was rewritten: %#v", reloaded.Preferences.StartupWorkspace)
	}
}

func TestAppMigratesLegacyPreferenceRuntimeStateOnce(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"version":2,"panelSort":{"left":{"column":"size","direction":"desc"},"right":{"column":"name","direction":"asc"}},"uiState":{"panelViewMode":{"left":"thumbnails","right":"details"},"panelPathHistory":{"left":[],"right":[]},"activePanel":"right","mainWindow":{"width":900,"height":600}}}`
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	app := &App{preferences: newPreferencesStore(dir), lastPanelPaths: newLastPanelPathsStore(dir, true)}
	state := app.LoadUIStatePreferences()
	if state.Error != "" || state.Preferences.ActivePanel != "right" || state.Preferences.PanelViewMode.Left != "thumbnails" || state.Preferences.MainWindow.Width != 900 {
		t.Fatalf("migrated ui state = %#v", state)
	}
	sort := app.LoadPanelSortPreferences()
	if sort.Error != "" || sort.Preferences.Left.Column != fsbrowser.SortSize {
		t.Fatalf("migrated sort = %#v", sort)
	}
	data, err := os.ReadFile(filepath.Join(dir, preferencesFileName))
	if err != nil {
		t.Fatal(err)
	}
	var stored appPreferences
	if err := json.Unmarshal(data, &stored); err != nil || stored.Version != preferencesVersion {
		t.Fatalf("migrated preference version = %d, err = %v", stored.Version, err)
	}
}
