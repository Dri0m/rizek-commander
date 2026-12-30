//go:build rizek_e2e

package main

import "github.com/Dri0m/rizek-commander/internal/fsbrowser"

func loadE2EAdaptiveResultOverrides(env []string, mode fsbrowser.FilesystemMode) (e2eAdaptiveResultOverrides, error) {
	return parseE2EAdaptiveResultOverrides(env, mode)
}

func newBrowserWithE2EAdaptiveResultOverrides(options fsbrowser.BrowserOptions, overrides e2eAdaptiveResultOverrides) (*fsbrowser.Browser, error) {
	if !overrides.enabled {
		return fsbrowser.NewBrowserWithOptions(options), nil
	}
	return fsbrowser.NewBrowserWithE2EAdaptiveResultOverrides(
		options,
		overrides.storeMemoryBytes,
		overrides.processMemoryBytes,
		overrides.directoryEntryThreshold,
	)
}
