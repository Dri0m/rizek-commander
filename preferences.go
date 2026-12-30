package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

const (
	appConfigDirectoryName = "rizek"
	preferencesFileName    = "preferences.json"
	preferencesVersion     = 5
	maxPathFavorites       = 100
	maxSFTPProfiles        = 200
	maxOpenWithAffinities  = 500
	maxFileTableColumns    = 32
	maxPanelPathHistory    = 20
	maxMultiRenamePresets  = 50
	mainWindowMinWidth     = 720
	mainWindowMinHeight    = 460
	mainWindowMaxWidth     = 10000
	mainWindowMaxHeight    = 10000
)

type preferencesStore struct {
	configDir     string
	userConfigDir func() (string, error)
	beforeCommit  func()
	mutex         sync.Mutex
	loaded        bool
	snapshot      appPreferences
	loadErr       error
}

type appPreferences struct {
	Version            int                                           `json:"version"`
	PathFavorites      []string                                      `json:"pathFavorites"`
	PanelSort          fsbrowser.PanelSortPreferences                `json:"panelSort"`
	FileTableColumns   fsbrowser.FileTableColumnPreferences          `json:"fileTableColumns,omitempty"`
	UIState            fsbrowser.UIStatePreferences                  `json:"uiState,omitempty"`
	SFTPProfiles       []fsbrowser.SFTPProfile                       `json:"sftpProfiles,omitempty"`
	SFTPHostKeys       []fsbrowser.SFTPHostKeyPin                    `json:"sftpHostKeys,omitempty"`
	OpenWithAffinities []fsbrowser.OpenWithAffinity                  `json:"openWithAffinities,omitempty"`
	MultiRename        fsbrowser.MultiRenamePreferences              `json:"multiRename,omitempty"`
	FileOperations     *fsbrowser.FileOperationPreferences           `json:"fileOperations,omitempty"`
	StartupWorkspace   *fsbrowser.StartupWorkspacePreferences        `json:"startupWorkspace,omitempty"`
	PanelsDisplay      *fsbrowser.PanelsDisplayPreferences           `json:"panelsDisplay,omitempty"`
	ResourceLimits     *fsbrowser.ResourceLimitPreferences           `json:"resourceLimits,omitempty"`
	ArchiveTemporary   *fsbrowser.ArchiveTemporaryStoragePreferences `json:"archiveTemporaryStorage,omitempty"`
}

func cloneAppPreferences(preferences appPreferences) appPreferences {
	cloned := preferences
	cloned.PathFavorites = append([]string(nil), preferences.PathFavorites...)
	cloned.FileTableColumns.Columns = append([]string(nil), preferences.FileTableColumns.Columns...)
	if preferences.FileTableColumns.Layout != nil {
		cloned.FileTableColumns.Layout = &fsbrowser.FileTableColumnLayout{
			ColumnIDs: append([]string(nil), preferences.FileTableColumns.Layout.ColumnIDs...),
			Weights:   append([]float64(nil), preferences.FileTableColumns.Layout.Weights...),
		}
	}
	cloned.UIState.PanelPathHistory.Left = append([]string(nil), preferences.UIState.PanelPathHistory.Left...)
	cloned.UIState.PanelPathHistory.Right = append([]string(nil), preferences.UIState.PanelPathHistory.Right...)
	cloned.SFTPProfiles = append([]fsbrowser.SFTPProfile(nil), preferences.SFTPProfiles...)
	cloned.SFTPHostKeys = append([]fsbrowser.SFTPHostKeyPin(nil), preferences.SFTPHostKeys...)
	for index := range cloned.SFTPHostKeys {
		cloned.SFTPHostKeys[index].ReplacementHistory = append(
			[]fsbrowser.SFTPHostKeyReplacement(nil),
			preferences.SFTPHostKeys[index].ReplacementHistory...,
		)
	}
	cloned.OpenWithAffinities = append([]fsbrowser.OpenWithAffinity(nil), preferences.OpenWithAffinities...)
	cloned.MultiRename.Presets = append([]fsbrowser.MultiRenamePreset(nil), preferences.MultiRename.Presets...)
	if preferences.FileOperations != nil {
		cloned.FileOperations = fileOperationPreferencesPointer(*preferences.FileOperations)
	}
	if preferences.StartupWorkspace != nil {
		cloned.StartupWorkspace = startupWorkspacePreferencesPointer(*preferences.StartupWorkspace)
	}
	if preferences.PanelsDisplay != nil {
		cloned.PanelsDisplay = panelsDisplayPreferencesPointer(*preferences.PanelsDisplay)
	}
	if preferences.ResourceLimits != nil {
		cloned.ResourceLimits = resourceLimitPreferencesPointer(*preferences.ResourceLimits)
	}
	if preferences.ArchiveTemporary != nil {
		cloned.ArchiveTemporary = archiveTemporaryStoragePreferencesPointer(*preferences.ArchiveTemporary)
	}
	return cloned
}

func newPreferencesStore(configDir string) *preferencesStore {
	return &preferencesStore{
		configDir:     strings.TrimSpace(configDir),
		userConfigDir: os.UserConfigDir,
	}
}

func (s *preferencesStore) ListPathFavorites() fsbrowser.PathFavoritesResult {
	if s == nil {
		return fsbrowser.PathFavoritesResult{Paths: []string{}}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	preferences, err := s.load()
	if err != nil {
		return fsbrowser.PathFavoritesResult{
			Paths: []string{},
			Error: err.Error(),
		}
	}

	return fsbrowser.PathFavoritesResult{
		Paths: normalizePathFavorites(preferences.PathFavorites),
	}
}

func (s *preferencesStore) SavePathFavorites(paths []string) fsbrowser.PathFavoritesResult {
	normalized := normalizePathFavorites(paths)
	if s == nil {
		return fsbrowser.PathFavoritesResult{Paths: normalized}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	preferences, err := s.load()
	if err != nil {
		return fsbrowser.PathFavoritesResult{
			Paths: normalized,
			Error: err.Error(),
		}
	}
	preferences.PathFavorites = normalized

	if err := s.save(preferences); err != nil {
		return fsbrowser.PathFavoritesResult{
			Paths: normalized,
			Error: err.Error(),
		}
	}

	return fsbrowser.PathFavoritesResult{
		Paths: normalized,
	}
}

func (s *preferencesStore) LoadFileTableColumnPreferences() fsbrowser.FileTableColumnPreferencesResult {
	if s == nil {
		return fsbrowser.FileTableColumnPreferencesResult{Preferences: defaultFileTableColumnPreferences()}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	preferences, err := s.load()
	if err != nil {
		return fsbrowser.FileTableColumnPreferencesResult{
			Preferences: defaultFileTableColumnPreferences(),
			Error:       err.Error(),
		}
	}

	return fsbrowser.FileTableColumnPreferencesResult{
		Preferences: normalizeFileTableColumnPreferences(preferences.FileTableColumns),
	}
}

func (s *preferencesStore) SaveFileTableColumnPreferences(columns fsbrowser.FileTableColumnPreferences) fsbrowser.FileTableColumnPreferencesResult {
	normalized := normalizeFileTableColumnPreferences(columns)
	if s == nil {
		return fsbrowser.FileTableColumnPreferencesResult{Preferences: normalized}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	preferences, err := s.load()
	if err != nil {
		return fsbrowser.FileTableColumnPreferencesResult{
			Preferences: normalized,
			Error:       err.Error(),
		}
	}
	preferences.FileTableColumns = normalized

	if err := s.save(preferences); err != nil {
		return fsbrowser.FileTableColumnPreferencesResult{
			Preferences: normalized,
			Error:       err.Error(),
		}
	}

	return fsbrowser.FileTableColumnPreferencesResult{
		Preferences: normalized,
	}
}

func (s *preferencesStore) LoadMultiRenamePreferences() fsbrowser.MultiRenamePreferencesResult {
	if s == nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: defaultMultiRenamePreferences()}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: defaultMultiRenamePreferences(), Error: err.Error()}
	}
	return fsbrowser.MultiRenamePreferencesResult{Preferences: normalizeMultiRenamePreferences(preferences.MultiRename)}
}

func (s *preferencesStore) SaveMultiRenamePreferences(value fsbrowser.MultiRenamePreferences) fsbrowser.MultiRenamePreferencesResult {
	normalized := normalizeMultiRenamePreferences(value)
	if s == nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: normalized}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	preferences.MultiRename = normalized
	if err := s.save(preferences); err != nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	return fsbrowser.MultiRenamePreferencesResult{Preferences: normalized}
}

func (s *preferencesStore) LoadFileOperationPreferences() fsbrowser.FileOperationPreferencesResult {
	defaults := fsbrowser.DefaultFileOperationPreferences()
	if s == nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: defaults}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: defaults, Error: err.Error()}
	}
	return fsbrowser.FileOperationPreferencesResult{Preferences: *preferences.FileOperations}
}

func (s *preferencesStore) SaveFileOperationPreferences(value fsbrowser.FileOperationPreferences) fsbrowser.FileOperationPreferencesResult {
	if err := fsbrowser.ValidateFileOperationPreferences(value); err != nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: value, Error: err.Error()}
	}
	if s == nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: value}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: value, Error: err.Error()}
	}
	preferences.FileOperations = &value
	if err := s.save(preferences); err != nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: value, Error: err.Error()}
	}
	return fsbrowser.FileOperationPreferencesResult{Preferences: value}
}

func (s *preferencesStore) LoadPreferencesSnapshot() fsbrowser.PreferencesSnapshotResult {
	defaults := defaultPreferencesSnapshot()
	if s == nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: defaults}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: defaults, Error: err.Error()}
	}
	return fsbrowser.PreferencesSnapshotResult{Preferences: preferencesSnapshot(preferences)}
}

func (s *preferencesStore) SavePreferencesSnapshot(value fsbrowser.PreferencesSnapshot) fsbrowser.PreferencesSnapshotResult {
	if err := validatePreferencesSnapshot(value); err != nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: value, Error: err.Error()}
	}
	value.StartupWorkspace.FixedLeftPath = fsbrowser.TrimPathStart(value.StartupWorkspace.FixedLeftPath)
	value.StartupWorkspace.FixedRightPath = fsbrowser.TrimPathStart(value.StartupWorkspace.FixedRightPath)
	value.ArchiveTemporaryStorage.TemporaryBase = strings.TrimSpace(value.ArchiveTemporaryStorage.TemporaryBase)
	if s == nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: value}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: value, Error: err.Error()}
	}
	preferences.FileOperations = fileOperationPreferencesPointer(value.FileOperations)
	preferences.StartupWorkspace = startupWorkspacePreferencesPointer(value.StartupWorkspace)
	preferences.PanelsDisplay = panelsDisplayPreferencesPointer(value.PanelsDisplay)
	preferences.ResourceLimits = resourceLimitPreferencesPointer(value.ResourceLimits)
	preferences.ArchiveTemporary = archiveTemporaryStoragePreferencesPointer(value.ArchiveTemporaryStorage)
	if err := s.save(preferences); err != nil {
		return fsbrowser.PreferencesSnapshotResult{Preferences: value, Error: err.Error()}
	}
	return fsbrowser.PreferencesSnapshotResult{Preferences: value}
}

func (s *preferencesStore) MigrateLegacyWorkspaceState(workspace *lastPanelPathsStore) error {
	if s == nil || workspace == nil {
		return nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil || preferences.Version >= preferencesVersion {
		return err
	}
	if result := workspace.SavePanelSort(preferences.PanelSort); result.Error != "" {
		return errors.New(result.Error)
	}
	if result := workspace.SaveUIState(preferences.UIState); result.Error != "" {
		return errors.New(result.Error)
	}
	return s.save(preferences)
}

func (s *preferencesStore) preferencesPath() (string, error) {
	dir, err := s.resolvedConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, preferencesFileName), nil
}

func (s *preferencesStore) resolvedConfigDir() (string, error) {
	return resolveAppConfigDir(s.configDir, s.userConfigDir)
}

func resolveAppConfigDir(configDir string, userConfigDir func() (string, error)) (string, error) {
	if strings.TrimSpace(configDir) != "" {
		return strings.TrimSpace(configDir), nil
	}
	if userConfigDir == nil {
		userConfigDir = os.UserConfigDir
	}
	root, err := userConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(root, appConfigDirectoryName), nil
}

func (s *preferencesStore) load() (appPreferences, error) {
	if s.loaded && !s.e2eConfigRemoved() {
		return cloneAppPreferences(s.snapshot), s.loadErr
	}

	preferences, err := s.loadInitial()
	if err != nil {
		preferences = defaultAppPreferences()
	}
	s.snapshot = cloneAppPreferences(preferences)
	s.loadErr = err
	s.loaded = true
	return cloneAppPreferences(s.snapshot), s.loadErr
}

func (s *preferencesStore) loadInitial() (appPreferences, error) {
	filePath, err := s.preferencesPath()
	if err != nil {
		return defaultAppPreferences(), err
	}

	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return defaultAppPreferences(), nil
	}
	if err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: %w", err)
	}

	var preferences appPreferences
	if err := json.Unmarshal(data, &preferences); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: %w", err)
	}
	if err := rejectFutureConfigVersion("preferences", preferences.Version, preferencesVersion); err != nil {
		return defaultAppPreferences(), err
	}
	if preferences.Version == 0 {
		preferences.Version = preferencesVersion
	}
	preferences.PathFavorites = normalizePathFavorites(preferences.PathFavorites)
	preferences.PanelSort = normalizePanelSortPreferences(preferences.PanelSort)
	preferences.FileTableColumns = normalizeFileTableColumnPreferences(preferences.FileTableColumns)
	preferences.UIState = normalizeUIStatePreferences(preferences.UIState)
	preferences.SFTPProfiles = normalizeSFTPProfiles(preferences.SFTPProfiles)
	preferences.SFTPHostKeys = normalizeSFTPHostKeys(preferences.SFTPHostKeys)
	preferences.OpenWithAffinities = normalizeOpenWithAffinities(preferences.OpenWithAffinities)
	preferences.MultiRename = normalizeMultiRenamePreferences(preferences.MultiRename)
	if preferences.FileOperations == nil {
		preferences.FileOperations = fileOperationPreferencesPointer(fsbrowser.DefaultFileOperationPreferences())
	} else if err := fsbrowser.ValidateFileOperationPreferences(*preferences.FileOperations); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: invalid File operations preferences: %w", err)
	}
	if preferences.StartupWorkspace == nil {
		preferences.StartupWorkspace = startupWorkspacePreferencesPointer(fsbrowser.DefaultStartupWorkspacePreferences())
	} else if err := fsbrowser.ValidateStartupWorkspacePreferences(*preferences.StartupWorkspace); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: invalid Startup & workspace preferences: %w", err)
	}
	if preferences.PanelsDisplay == nil {
		preferences.PanelsDisplay = panelsDisplayPreferencesPointer(fsbrowser.DefaultPanelsDisplayPreferences())
	} else if err := fsbrowser.ValidatePanelsDisplayPreferences(*preferences.PanelsDisplay); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: invalid Panels & display preferences: %w", err)
	}
	if preferences.ResourceLimits == nil {
		preferences.ResourceLimits = resourceLimitPreferencesPointer(fsbrowser.DefaultResourceLimitPreferences())
	} else if err := fsbrowser.ValidateResourceLimitPreferences(*preferences.ResourceLimits); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: invalid Results, indexing & caches preferences: %w", err)
	}
	if preferences.ArchiveTemporary == nil {
		preferences.ArchiveTemporary = archiveTemporaryStoragePreferencesPointer(fsbrowser.DefaultArchiveTemporaryStoragePreferences())
	} else if err := fsbrowser.ValidateArchiveTemporaryStoragePreferences(*preferences.ArchiveTemporary); err != nil {
		return defaultAppPreferences(), fmt.Errorf("read preferences: invalid Archives & temporary storage preferences: %w", err)
	}
	return preferences, nil
}

func defaultAppPreferences() appPreferences {
	return appPreferences{
		Version:            preferencesVersion,
		PathFavorites:      []string{},
		PanelSort:          defaultPanelSortPreferences(),
		FileTableColumns:   defaultFileTableColumnPreferences(),
		UIState:            defaultUIStatePreferences(),
		SFTPProfiles:       []fsbrowser.SFTPProfile{},
		SFTPHostKeys:       []fsbrowser.SFTPHostKeyPin{},
		OpenWithAffinities: []fsbrowser.OpenWithAffinity{},
		MultiRename:        defaultMultiRenamePreferences(),
		FileOperations:     fileOperationPreferencesPointer(fsbrowser.DefaultFileOperationPreferences()),
		StartupWorkspace:   startupWorkspacePreferencesPointer(fsbrowser.DefaultStartupWorkspacePreferences()),
		PanelsDisplay:      panelsDisplayPreferencesPointer(fsbrowser.DefaultPanelsDisplayPreferences()),
		ResourceLimits:     resourceLimitPreferencesPointer(fsbrowser.DefaultResourceLimitPreferences()),
		ArchiveTemporary:   archiveTemporaryStoragePreferencesPointer(fsbrowser.DefaultArchiveTemporaryStoragePreferences()),
	}
}

func (s *preferencesStore) save(preferences appPreferences) error {
	filePath, err := s.preferencesPath()
	if err != nil {
		return err
	}
	if err := rejectFutureConfigFile(filePath, "preferences", preferencesVersion); err != nil {
		return err
	}
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create preferences directory: %w", err)
	}

	preferences.Version = preferencesVersion
	preferences.PathFavorites = normalizePathFavorites(preferences.PathFavorites)
	preferences.PanelSort = normalizePanelSortPreferences(preferences.PanelSort)
	preferences.FileTableColumns = normalizeFileTableColumnPreferences(preferences.FileTableColumns)
	preferences.UIState = normalizeUIStatePreferences(preferences.UIState)
	preferences.SFTPProfiles = normalizeSFTPProfiles(preferences.SFTPProfiles)
	preferences.SFTPHostKeys = normalizeSFTPHostKeys(preferences.SFTPHostKeys)
	preferences.OpenWithAffinities = normalizeOpenWithAffinities(preferences.OpenWithAffinities)
	preferences.MultiRename = normalizeMultiRenamePreferences(preferences.MultiRename)
	if preferences.FileOperations == nil {
		preferences.FileOperations = fileOperationPreferencesPointer(fsbrowser.DefaultFileOperationPreferences())
	}
	if err := fsbrowser.ValidateFileOperationPreferences(*preferences.FileOperations); err != nil {
		return fmt.Errorf("save preferences: invalid File operations preferences: %w", err)
	}
	if preferences.StartupWorkspace == nil {
		preferences.StartupWorkspace = startupWorkspacePreferencesPointer(fsbrowser.DefaultStartupWorkspacePreferences())
	}
	preferences.StartupWorkspace.FixedLeftPath = fsbrowser.TrimPathStart(preferences.StartupWorkspace.FixedLeftPath)
	preferences.StartupWorkspace.FixedRightPath = fsbrowser.TrimPathStart(preferences.StartupWorkspace.FixedRightPath)
	if err := fsbrowser.ValidateStartupWorkspacePreferences(*preferences.StartupWorkspace); err != nil {
		return fmt.Errorf("save preferences: invalid Startup & workspace preferences: %w", err)
	}
	if preferences.PanelsDisplay == nil {
		preferences.PanelsDisplay = panelsDisplayPreferencesPointer(fsbrowser.DefaultPanelsDisplayPreferences())
	}
	if err := fsbrowser.ValidatePanelsDisplayPreferences(*preferences.PanelsDisplay); err != nil {
		return fmt.Errorf("save preferences: invalid Panels & display preferences: %w", err)
	}
	if preferences.ResourceLimits == nil {
		preferences.ResourceLimits = resourceLimitPreferencesPointer(fsbrowser.DefaultResourceLimitPreferences())
	}
	if err := fsbrowser.ValidateResourceLimitPreferences(*preferences.ResourceLimits); err != nil {
		return fmt.Errorf("save preferences: invalid Results, indexing & caches preferences: %w", err)
	}
	if preferences.ArchiveTemporary == nil {
		preferences.ArchiveTemporary = archiveTemporaryStoragePreferencesPointer(fsbrowser.DefaultArchiveTemporaryStoragePreferences())
	}
	preferences.ArchiveTemporary.TemporaryBase = strings.TrimSpace(preferences.ArchiveTemporary.TemporaryBase)
	if err := fsbrowser.ValidateArchiveTemporaryStoragePreferences(*preferences.ArchiveTemporary); err != nil {
		return fmt.Errorf("save preferences: invalid Archives & temporary storage preferences: %w", err)
	}
	data, err := json.MarshalIndent(preferences, "", "  ")
	if err != nil {
		return fmt.Errorf("encode preferences: %w", err)
	}
	data = append(data, '\n')

	tempFile, err := os.CreateTemp(dir, ".preferences-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary preferences file: %w", err)
	}
	tempName := tempFile.Name()
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.Remove(tempName)
		}
	}()

	if _, err := tempFile.Write(data); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("write temporary preferences file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary preferences file: %w", err)
	}
	if s.beforeCommit != nil {
		s.beforeCommit()
	}
	if err := rejectFutureConfigFile(filePath, "preferences", preferencesVersion); err != nil {
		return err
	}
	if err := os.Rename(tempName, filePath); err != nil {
		return fmt.Errorf("replace preferences file: %w", err)
	}
	cleanupTemp = false
	s.snapshot = cloneAppPreferences(preferences)
	s.loadErr = nil
	s.loaded = true
	return nil
}

func fileOperationPreferencesPointer(value fsbrowser.FileOperationPreferences) *fsbrowser.FileOperationPreferences {
	return &value
}

func startupWorkspacePreferencesPointer(value fsbrowser.StartupWorkspacePreferences) *fsbrowser.StartupWorkspacePreferences {
	return &value
}

func panelsDisplayPreferencesPointer(value fsbrowser.PanelsDisplayPreferences) *fsbrowser.PanelsDisplayPreferences {
	return &value
}

func resourceLimitPreferencesPointer(value fsbrowser.ResourceLimitPreferences) *fsbrowser.ResourceLimitPreferences {
	return &value
}

func archiveTemporaryStoragePreferencesPointer(value fsbrowser.ArchiveTemporaryStoragePreferences) *fsbrowser.ArchiveTemporaryStoragePreferences {
	return &value
}

func defaultPreferencesSnapshot() fsbrowser.PreferencesSnapshot {
	return fsbrowser.PreferencesSnapshot{
		FileOperations:          fsbrowser.DefaultFileOperationPreferences(),
		StartupWorkspace:        fsbrowser.DefaultStartupWorkspacePreferences(),
		PanelsDisplay:           fsbrowser.DefaultPanelsDisplayPreferences(),
		ResourceLimits:          fsbrowser.DefaultResourceLimitPreferences(),
		ArchiveTemporaryStorage: fsbrowser.DefaultArchiveTemporaryStoragePreferences(),
	}
}

func preferencesSnapshot(preferences appPreferences) fsbrowser.PreferencesSnapshot {
	return fsbrowser.PreferencesSnapshot{
		FileOperations:          *preferences.FileOperations,
		StartupWorkspace:        *preferences.StartupWorkspace,
		PanelsDisplay:           *preferences.PanelsDisplay,
		ResourceLimits:          *preferences.ResourceLimits,
		ArchiveTemporaryStorage: *preferences.ArchiveTemporary,
	}
}

func validatePreferencesSnapshot(value fsbrowser.PreferencesSnapshot) error {
	if err := fsbrowser.ValidateFileOperationPreferences(value.FileOperations); err != nil {
		return fmt.Errorf("invalid File operations preferences: %w", err)
	}
	if err := fsbrowser.ValidateStartupWorkspacePreferences(value.StartupWorkspace); err != nil {
		return fmt.Errorf("invalid Startup & workspace preferences: %w", err)
	}
	if err := fsbrowser.ValidatePanelsDisplayPreferences(value.PanelsDisplay); err != nil {
		return fmt.Errorf("invalid Panels & display preferences: %w", err)
	}
	if err := fsbrowser.ValidateResourceLimitPreferences(value.ResourceLimits); err != nil {
		return fmt.Errorf("invalid Results, indexing & caches preferences: %w", err)
	}
	if err := fsbrowser.ValidateArchiveTemporaryStoragePreferences(value.ArchiveTemporaryStorage); err != nil {
		return fmt.Errorf("invalid Archives & temporary storage preferences: %w", err)
	}
	return nil
}

func defaultPanelSortPreferences() fsbrowser.PanelSortPreferences {
	return fsbrowser.PanelSortPreferences{
		Left:  defaultPanelSortState(),
		Right: defaultPanelSortState(),
	}
}

func defaultMultiRenamePreferences() fsbrowser.MultiRenamePreferences {
	return fsbrowser.MultiRenamePreferences{Presets: []fsbrowser.MultiRenamePreset{}, LastUsed: fsbrowser.DefaultMultiRenameOptions()}
}

func normalizeMultiRenamePreferences(value fsbrowser.MultiRenamePreferences) fsbrowser.MultiRenamePreferences {
	result := fsbrowser.MultiRenamePreferences{
		Presets:          make([]fsbrowser.MultiRenamePreset, 0, min(len(value.Presets), maxMultiRenamePresets)),
		LastUsed:         normalizeMultiRenamePreferenceOptions(value.LastUsed),
		SelectedPresetID: strings.TrimSpace(value.SelectedPresetID),
	}
	if value.LastUsed.NameMask == "" && value.LastUsed.ExtensionMask == "" {
		result.LastUsed = fsbrowser.DefaultMultiRenameOptions()
	}
	seenIDs := make(map[string]struct{})
	seenNames := make(map[string]struct{})
	for _, preset := range value.Presets {
		if len(result.Presets) >= maxMultiRenamePresets || preset.Builtin {
			continue
		}
		id := strings.TrimSpace(preset.ID)
		name := truncateRunes(strings.TrimSpace(preset.Name), 80)
		if id == "" || name == "" {
			continue
		}
		id = truncateRunes(id, 80)
		nameKey := strings.ToLower(name)
		if _, exists := seenIDs[id]; exists {
			continue
		}
		if _, exists := seenNames[nameKey]; exists {
			continue
		}
		seenIDs[id] = struct{}{}
		seenNames[nameKey] = struct{}{}
		result.Presets = append(result.Presets, fsbrowser.MultiRenamePreset{ID: id, Name: name, Options: normalizeMultiRenamePreferenceOptions(preset.Options)})
	}
	if _, exists := seenIDs[result.SelectedPresetID]; !exists {
		result.SelectedPresetID = ""
	}
	return result
}

func normalizeMultiRenamePreferenceOptions(value fsbrowser.MultiRenameOptions) fsbrowser.MultiRenameOptions {
	defaults := fsbrowser.DefaultMultiRenameOptions()
	value.NameMask = truncateRunes(value.NameMask, 512)
	value.ExtensionMask = truncateRunes(value.ExtensionMask, 512)
	if value.NameMask == "" {
		value.NameMask = defaults.NameMask
	}
	if value.ExtensionMask == "" {
		value.ExtensionMask = defaults.ExtensionMask
	}
	value.Replacement.Find = truncateRunes(value.Replacement.Find, 512)
	value.Replacement.Replace = truncateRunes(value.Replacement.Replace, 512)
	switch value.Replacement.Scope {
	case "name", "extension", "both":
	default:
		value.Replacement.Scope = "name"
	}
	switch value.NameCase {
	case "none", "lower", "upper", "title", "sentence":
	default:
		value.NameCase = "none"
	}
	switch value.ExtensionCase {
	case "none", "lower", "upper", "title", "sentence":
	default:
		value.ExtensionCase = "none"
	}
	if value.Counter.Step == 0 {
		value.Counter.Step = 1
	}
	if value.Counter.Padding < 1 {
		value.Counter.Padding = 1
	}
	if value.Counter.Padding > 18 {
		value.Counter.Padding = 18
	}
	return value
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func defaultPanelSortState() fsbrowser.PanelSortState {
	return fsbrowser.PanelSortState{
		Column:    fsbrowser.SortName,
		Direction: fsbrowser.SortAscending,
	}
}

func normalizePanelSortPreferences(sort fsbrowser.PanelSortPreferences) fsbrowser.PanelSortPreferences {
	return fsbrowser.PanelSortPreferences{
		Left:  normalizePanelSortState(sort.Left),
		Right: normalizePanelSortState(sort.Right),
	}
}

func normalizePanelSortState(state fsbrowser.PanelSortState) fsbrowser.PanelSortState {
	return fsbrowser.PanelSortState{
		Column:    normalizePanelSortColumn(state.Column),
		Direction: normalizePanelSortDirection(state.Direction),
	}
}

func normalizePanelSortColumn(column fsbrowser.SortColumn) fsbrowser.SortColumn {
	switch fsbrowser.SortColumn(strings.ToLower(strings.TrimSpace(string(column)))) {
	case fsbrowser.SortBaseName:
		return fsbrowser.SortBaseName
	case fsbrowser.SortExtension:
		return fsbrowser.SortExtension
	case fsbrowser.SortSize:
		return fsbrowser.SortSize
	case fsbrowser.SortModified:
		return fsbrowser.SortModified
	case fsbrowser.SortKind:
		return fsbrowser.SortKind
	case fsbrowser.SortAttributes:
		return fsbrowser.SortAttributes
	case fsbrowser.SortSymlinkTarget:
		return fsbrowser.SortSymlinkTarget
	case fsbrowser.SortPath:
		return fsbrowser.SortPath
	case fsbrowser.SortParentFolder:
		return fsbrowser.SortParentFolder
	case fsbrowser.SortLocation:
		return fsbrowser.SortLocation
	case fsbrowser.SortCreated:
		return fsbrowser.SortCreated
	case fsbrowser.SortChanged:
		return fsbrowser.SortChanged
	case fsbrowser.SortAccessed:
		return fsbrowser.SortAccessed
	case fsbrowser.SortUID:
		return fsbrowser.SortUID
	case fsbrowser.SortGID:
		return fsbrowser.SortGID
	case fsbrowser.SortMode:
		return fsbrowser.SortMode
	case fsbrowser.SortPermissions:
		return fsbrowser.SortPermissions
	case fsbrowser.SortCompressedSize:
		return fsbrowser.SortCompressedSize
	case fsbrowser.SortCompressionRatio:
		return fsbrowser.SortCompressionRatio
	default:
		return fsbrowser.SortName
	}
}

func normalizePanelSortDirection(direction fsbrowser.SortDirection) fsbrowser.SortDirection {
	if fsbrowser.SortDirection(strings.ToLower(strings.TrimSpace(string(direction)))) == fsbrowser.SortDescending {
		return fsbrowser.SortDescending
	}
	return fsbrowser.SortAscending
}

func normalizePathFavorites(paths []string) []string {
	normalized := make([]string, 0, min(len(paths), maxPathFavorites))
	seen := make(map[string]struct{}, min(len(paths), maxPathFavorites))

	for _, path := range paths {
		trimmed := fsbrowser.TrimPathStart(path)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
		if len(normalized) >= maxPathFavorites {
			break
		}
	}

	return normalized
}

func defaultFileTableColumnPreferences() fsbrowser.FileTableColumnPreferences {
	return fsbrowser.FileTableColumnPreferences{
		Columns: []string{"name", "extension", "size", "modified"},
	}
}

func normalizeFileTableColumnPreferences(preferences fsbrowser.FileTableColumnPreferences) fsbrowser.FileTableColumnPreferences {
	allowed := map[string]string{
		"name":             "name",
		"basename":         "baseName",
		"baseName":         "baseName",
		"extension":        "extension",
		"size":             "size",
		"modified":         "modified",
		"kind":             "kind",
		"attributes":       "attributes",
		"symlinktarget":    "symlinkTarget",
		"symlinkTarget":    "symlinkTarget",
		"path":             "path",
		"parentfolder":     "parentFolder",
		"parentFolder":     "parentFolder",
		"location":         "location",
		"created":          "created",
		"changed":          "changed",
		"accessed":         "accessed",
		"uid":              "uid",
		"gid":              "gid",
		"mode":             "mode",
		"permissions":      "permissions",
		"compressedsize":   "compressedSize",
		"compressedSize":   "compressedSize",
		"compressionratio": "compressionRatio",
		"compressionRatio": "compressionRatio",
	}
	columns := make([]string, 0, min(len(preferences.Columns), maxFileTableColumns))
	seen := make(map[string]struct{}, min(len(preferences.Columns), maxFileTableColumns))
	for _, column := range preferences.Columns {
		trimmed := strings.TrimSpace(column)
		normalized, ok := allowed[trimmed]
		if !ok {
			normalized, ok = allowed[strings.ToLower(trimmed)]
		}
		if !ok {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		columns = append(columns, normalized)
		if len(columns) >= maxFileTableColumns {
			break
		}
	}
	if len(columns) == 0 {
		return defaultFileTableColumnPreferences()
	}
	normalized := fsbrowser.FileTableColumnPreferences{Columns: columns}
	if layout := normalizeFileTableColumnLayout(preferences.Layout, columns); layout != nil {
		normalized.Layout = layout
	}
	return normalized
}

func normalizeFileTableColumnLayout(layout *fsbrowser.FileTableColumnLayout, columns []string) *fsbrowser.FileTableColumnLayout {
	if layout == nil || len(columns) == 0 || len(layout.ColumnIDs) != len(columns) || len(layout.Weights) != len(columns) {
		return nil
	}
	for index, id := range layout.ColumnIDs {
		if strings.TrimSpace(id) != columns[index] {
			return nil
		}
	}
	weights := make([]float64, 0, len(layout.Weights))
	for _, weight := range layout.Weights {
		if math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 {
			return nil
		}
		weights = append(weights, math.Min(weight, 100000))
	}
	return &fsbrowser.FileTableColumnLayout{
		ColumnIDs: append([]string{}, columns...),
		Weights:   weights,
	}
}

func defaultUIStatePreferences() fsbrowser.UIStatePreferences {
	return fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{
			Left:  "details",
			Right: "details",
		},
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  []string{},
			Right: []string{},
		},
		ActivePanel: "left",
		MainWindow:  fsbrowser.MainWindowPreferences{},
	}
}

func normalizeUIStatePreferences(preferences fsbrowser.UIStatePreferences) fsbrowser.UIStatePreferences {
	defaults := defaultUIStatePreferences()
	return fsbrowser.UIStatePreferences{
		PanelViewMode: fsbrowser.PanelViewModePreferences{
			Left:  normalizePanelViewMode(preferences.PanelViewMode.Left),
			Right: normalizePanelViewMode(preferences.PanelViewMode.Right),
		},
		PanelPathHistory: fsbrowser.PanelPathHistoryPreferences{
			Left:  normalizePanelPathHistory(preferences.PanelPathHistory.Left),
			Right: normalizePanelPathHistory(preferences.PanelPathHistory.Right),
		},
		ActivePanel:      normalizePanelID(preferences.ActivePanel, defaults.ActivePanel),
		MainWindow:       normalizeMainWindowPreferences(preferences.MainWindow),
		HideMacOSClutter: preferences.HideMacOSClutter,
	}
}

func normalizePanelViewMode(mode string) string {
	if strings.ToLower(strings.TrimSpace(mode)) == "thumbnails" {
		return "thumbnails"
	}
	return "details"
}

func normalizePanelID(panelID string, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(panelID)) {
	case "right":
		return "right"
	case "left":
		return "left"
	default:
		return fallback
	}
}

func normalizePanelPathHistory(paths []string) []string {
	normalized := make([]string, 0, min(len(paths), maxPanelPathHistory))
	seen := make(map[string]struct{}, min(len(paths), maxPanelPathHistory))
	for _, path := range paths {
		trimmed := fsbrowser.TrimPathStart(path)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
		if len(normalized) >= maxPanelPathHistory {
			break
		}
	}
	return normalized
}

func normalizeMainWindowPreferences(window fsbrowser.MainWindowPreferences) fsbrowser.MainWindowPreferences {
	normalized := fsbrowser.MainWindowPreferences{Maximized: window.Maximized}
	if window.Width <= 0 && window.Height <= 0 {
		return normalized
	}
	if window.Width < mainWindowMinWidth || window.Height < mainWindowMinHeight {
		return normalized
	}
	normalized.Width = min(window.Width, mainWindowMaxWidth)
	normalized.Height = min(window.Height, mainWindowMaxHeight)
	normalized.X = clampInt(window.X, -mainWindowMaxWidth, mainWindowMaxWidth)
	normalized.Y = clampInt(window.Y, -mainWindowMaxHeight, mainWindowMaxHeight)
	return normalized
}

func clampInt(value int, minimum int, maximum int) int {
	return max(min(value, maximum), minimum)
}

func normalizeOpenWithAffinities(values []fsbrowser.OpenWithAffinity) []fsbrowser.OpenWithAffinity {
	normalized := make([]fsbrowser.OpenWithAffinity, 0, min(len(values), maxOpenWithAffinities))
	seen := make(map[string]struct{}, min(len(values), maxOpenWithAffinities))
	for _, value := range values {
		contentType := strings.TrimSpace(value.ContentTypeIdentifier)
		applicationID := strings.TrimSpace(value.ApplicationBundleIdentifier)
		if contentType == "" || applicationID == "" {
			continue
		}
		if _, exists := seen[contentType]; exists {
			continue
		}
		seen[contentType] = struct{}{}
		normalized = append(normalized, fsbrowser.OpenWithAffinity{
			ContentTypeIdentifier:       contentType,
			ApplicationBundleIdentifier: applicationID,
		})
		if len(normalized) == maxOpenWithAffinities {
			break
		}
	}
	return normalized
}

func (s *preferencesStore) OpenWithAffinity(contentType string) (string, error) {
	if s == nil {
		return "", nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return "", err
	}
	contentType = strings.TrimSpace(contentType)
	for _, affinity := range preferences.OpenWithAffinities {
		if affinity.ContentTypeIdentifier == contentType {
			return affinity.ApplicationBundleIdentifier, nil
		}
	}
	return "", nil
}

func (s *preferencesStore) ListOpenWithAffinities() ([]fsbrowser.OpenWithAffinity, error) {
	if s == nil {
		return []fsbrowser.OpenWithAffinity{}, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return []fsbrowser.OpenWithAffinity{}, err
	}
	return append([]fsbrowser.OpenWithAffinity{}, preferences.OpenWithAffinities...), nil
}

func (s *preferencesStore) SaveOpenWithAffinity(contentType string, applicationID string) error {
	if s == nil {
		return errors.New("Open With preferences are unavailable")
	}
	contentType = strings.TrimSpace(contentType)
	applicationID = strings.TrimSpace(applicationID)
	if contentType == "" || applicationID == "" {
		return errors.New("content type and application id are required")
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return err
	}
	next := []fsbrowser.OpenWithAffinity{{
		ContentTypeIdentifier:       contentType,
		ApplicationBundleIdentifier: applicationID,
	}}
	for _, affinity := range preferences.OpenWithAffinities {
		if affinity.ContentTypeIdentifier != contentType {
			next = append(next, affinity)
		}
	}
	preferences.OpenWithAffinities = normalizeOpenWithAffinities(next)
	return s.save(preferences)
}

func (s *preferencesStore) DeleteOpenWithAffinity(contentType string) (bool, error) {
	if s == nil {
		return false, errors.New("Open With preferences are unavailable")
	}
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		return false, errors.New("content type is required")
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return false, err
	}
	next := make([]fsbrowser.OpenWithAffinity, 0, len(preferences.OpenWithAffinities))
	deleted := false
	for _, affinity := range preferences.OpenWithAffinities {
		if affinity.ContentTypeIdentifier == contentType {
			deleted = true
			continue
		}
		next = append(next, affinity)
	}
	if !deleted {
		return false, nil
	}
	preferences.OpenWithAffinities = normalizeOpenWithAffinities(next)
	return true, s.save(preferences)
}
