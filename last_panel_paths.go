package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

const (
	lastPanelPathsFileName = "last-panel-paths.json"
	lastPanelPathsVersion  = 2
)

type lastPanelPathsStore struct {
	configDir     string
	enabled       bool
	userConfigDir func() (string, error)
	beforeCommit  func()
	mutex         sync.Mutex
}

type storedLastPanelPaths struct {
	Version   int                            `json:"version"`
	LeftPath  string                         `json:"leftPath"`
	RightPath string                         `json:"rightPath"`
	PanelSort fsbrowser.PanelSortPreferences `json:"panelSort"`
	UIState   fsbrowser.UIStatePreferences   `json:"uiState"`
}

func newLastPanelPathsStore(configDir string, enabled bool) *lastPanelPathsStore {
	return &lastPanelPathsStore{
		configDir:     strings.TrimSpace(configDir),
		enabled:       enabled,
		userConfigDir: os.UserConfigDir,
	}
}

func (s *lastPanelPathsStore) Load() fsbrowser.LastPanelPathsResult {
	if s == nil || !s.enabled {
		return fsbrowser.LastPanelPathsResult{}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	paths, err := s.load()
	if err != nil {
		return fsbrowser.LastPanelPathsResult{Error: err.Error()}
	}
	return fsbrowser.LastPanelPathsResult{Paths: paths}
}

func (s *lastPanelPathsStore) Save(paths fsbrowser.LastPanelPaths) fsbrowser.LastPanelPathsResult {
	normalized := normalizeLastPanelPaths(paths)
	if s == nil || !s.enabled {
		return fsbrowser.LastPanelPathsResult{Paths: normalized}
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.LastPanelPathsResult{Paths: normalized, Error: err.Error()}
	}
	stored.LeftPath = normalized.LeftPath
	stored.RightPath = normalized.RightPath
	if err := s.saveStored(stored); err != nil {
		return fsbrowser.LastPanelPathsResult{
			Paths: normalized,
			Error: err.Error(),
		}
	}
	return fsbrowser.LastPanelPathsResult{Paths: normalized}
}

func (s *lastPanelPathsStore) LoadPanelSort() fsbrowser.PanelSortPreferencesResult {
	if s == nil {
		return fsbrowser.PanelSortPreferencesResult{Preferences: defaultPanelSortPreferences()}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.PanelSortPreferencesResult{Preferences: defaultPanelSortPreferences(), Error: err.Error()}
	}
	return fsbrowser.PanelSortPreferencesResult{Preferences: normalizePanelSortPreferences(stored.PanelSort)}
}

func (s *lastPanelPathsStore) SavePanelSort(value fsbrowser.PanelSortPreferences) fsbrowser.PanelSortPreferencesResult {
	normalized := normalizePanelSortPreferences(value)
	if s == nil {
		return fsbrowser.PanelSortPreferencesResult{Preferences: normalized}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.PanelSortPreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	stored.PanelSort = normalized
	if err := s.saveStored(stored); err != nil {
		return fsbrowser.PanelSortPreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	return fsbrowser.PanelSortPreferencesResult{Preferences: normalized}
}

func (s *lastPanelPathsStore) LoadUIState() fsbrowser.UIStatePreferencesResult {
	if s == nil {
		return fsbrowser.UIStatePreferencesResult{Preferences: defaultUIStatePreferences()}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.UIStatePreferencesResult{Preferences: defaultUIStatePreferences(), Error: err.Error()}
	}
	return fsbrowser.UIStatePreferencesResult{Preferences: normalizeUIStatePreferences(stored.UIState)}
}

func (s *lastPanelPathsStore) SaveUIState(value fsbrowser.UIStatePreferences) fsbrowser.UIStatePreferencesResult {
	normalized := normalizeUIStatePreferences(value)
	if s == nil {
		return fsbrowser.UIStatePreferencesResult{Preferences: normalized}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.UIStatePreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	stored.UIState = normalized
	if err := s.saveStored(stored); err != nil {
		return fsbrowser.UIStatePreferencesResult{Preferences: normalized, Error: err.Error()}
	}
	return fsbrowser.UIStatePreferencesResult{Preferences: normalized}
}

func (s *lastPanelPathsStore) lastPanelPathsPath() (string, error) {
	dir, err := resolveAppConfigDir(s.configDir, s.userConfigDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, lastPanelPathsFileName), nil
}

func (s *lastPanelPathsStore) load() (fsbrowser.LastPanelPaths, error) {
	stored, err := s.loadStored()
	if err != nil {
		return fsbrowser.LastPanelPaths{}, err
	}
	return normalizeLastPanelPaths(fsbrowser.LastPanelPaths{
		LeftPath:  stored.LeftPath,
		RightPath: stored.RightPath,
	}), nil
}

func (s *lastPanelPathsStore) loadStored() (storedLastPanelPaths, error) {
	filePath, err := s.lastPanelPathsPath()
	if err != nil {
		return defaultStoredWorkspaceState(), err
	}
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return defaultStoredWorkspaceState(), nil
	}
	if err != nil {
		return defaultStoredWorkspaceState(), fmt.Errorf("read workspace state: %w", err)
	}
	var stored storedLastPanelPaths
	if err := json.Unmarshal(data, &stored); err != nil {
		return defaultStoredWorkspaceState(), fmt.Errorf("read workspace state: %w", err)
	}
	if err := rejectFutureConfigVersion("workspace state", stored.Version, lastPanelPathsVersion); err != nil {
		return defaultStoredWorkspaceState(), err
	}
	stored.PanelSort = normalizePanelSortPreferences(stored.PanelSort)
	stored.UIState = normalizeUIStatePreferences(stored.UIState)
	return stored, nil
}

func (s *lastPanelPathsStore) saveStored(stored storedLastPanelPaths) error {
	filePath, err := s.lastPanelPathsPath()
	if err != nil {
		return err
	}
	if err := rejectFutureConfigFile(filePath, "workspace state", lastPanelPathsVersion); err != nil {
		return err
	}
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create workspace state directory: %w", err)
	}

	stored.Version = lastPanelPathsVersion
	stored.LeftPath = fsbrowser.TrimPathStart(stored.LeftPath)
	stored.RightPath = fsbrowser.TrimPathStart(stored.RightPath)
	stored.PanelSort = normalizePanelSortPreferences(stored.PanelSort)
	stored.UIState = normalizeUIStatePreferences(stored.UIState)
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return fmt.Errorf("encode workspace state: %w", err)
	}
	data = append(data, '\n')

	tempFile, err := os.CreateTemp(dir, ".last-panel-paths-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary workspace state file: %w", err)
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
		return fmt.Errorf("write temporary workspace state file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary workspace state file: %w", err)
	}
	if s.beforeCommit != nil {
		s.beforeCommit()
	}
	if err := rejectFutureConfigFile(filePath, "workspace state", lastPanelPathsVersion); err != nil {
		return err
	}
	if err := os.Rename(tempName, filePath); err != nil {
		return fmt.Errorf("replace workspace state file: %w", err)
	}
	cleanupTemp = false
	return nil
}

func defaultStoredWorkspaceState() storedLastPanelPaths {
	return storedLastPanelPaths{
		Version:   lastPanelPathsVersion,
		PanelSort: defaultPanelSortPreferences(),
		UIState:   defaultUIStatePreferences(),
	}
}

func normalizeLastPanelPaths(paths fsbrowser.LastPanelPaths) fsbrowser.LastPanelPaths {
	return fsbrowser.LastPanelPaths{
		LeftPath:  fsbrowser.TrimPathStart(paths.LeftPath),
		RightPath: fsbrowser.TrimPathStart(paths.RightPath),
	}
}
