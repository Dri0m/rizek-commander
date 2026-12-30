//go:build !rizek_e2e

package main

import "github.com/Dri0m/rizek-commander/internal/fsbrowser"

// fakeProvidersAllowed enables RIZEK_FAKE_* and --rizek-fake-*.
const fakeProvidersAllowed = false

func configureE2EIsolation(*fsbrowser.BrowserOptions, string) error { return nil }

func newAppCredentialStore() credentialStore {
	return newDefaultCredentialStore()
}

func (s *preferencesStore) e2eConfigRemoved() bool { return false }
