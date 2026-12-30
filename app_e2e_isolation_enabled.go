//go:build rizek_e2e

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

// fakeProvidersAllowed enables RIZEK_FAKE_* and --rizek-fake-*.
const fakeProvidersAllowed = true

// configureE2EIsolation keeps the tagged Playwright build away from per-user
// state the installed app also uses: the thumbnail cache, the system temporary
// directory, and real volume ejection. Everything lands under
// RIZEK_E2E_STATE_DIR, which the fixture script recreates for each run. It is
// separate from RIZEK_CONFIG_DIR because every test deletes the config
// directory while the app runs (see e2eConfigRemoved).
func configureE2EIsolation(options *fsbrowser.BrowserOptions, stateDir string) error {
	if options == nil {
		return nil
	}
	options.VolumeEject = func(context.Context, string) error {
		return errors.New("volume eject is disabled in E2E builds")
	}
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" || !filepath.IsAbs(stateDir) {
		return errors.New("E2E builds require an absolute RIZEK_E2E_STATE_DIR for isolated state")
	}
	stateRoot := filepath.Clean(stateDir)
	thumbnails := filepath.Join(stateRoot, "thumbnails")
	temporary := filepath.Join(stateRoot, "tmp")
	for _, dir := range []string{thumbnails, temporary} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	fsbrowser.SetE2EThumbnailCacheRoot(options, thumbnails)
	if options.StartupLimits.PrivateTemporaryRoot == "" {
		root, err := fsbrowser.ValidatePrivateTemporaryBase(temporary, 0)
		if err != nil {
			return err
		}
		options.StartupLimits.PrivateTemporaryRoot = root
	}
	return nil
}

// newAppCredentialStore keeps E2E-saved SFTP secrets in memory instead of the
// user's login keychain.
func newAppCredentialStore() credentialStore {
	return newMemoryCredentialStore()
}

// e2eConfigRemoved reports whether the Playwright per-test reset deleted the
// preferences file after this store cached it. The store otherwise never
// re-reads disk, so favourites, columns, SFTP profiles, host keys and every
// other cached preference would leak from one test into the next and be
// written back by the next save.
func (s *preferencesStore) e2eConfigRemoved() bool {
	filePath, err := s.preferencesPath()
	if err != nil {
		return false
	}
	_, err = os.Lstat(filePath)
	return errors.Is(err, os.ErrNotExist)
}
