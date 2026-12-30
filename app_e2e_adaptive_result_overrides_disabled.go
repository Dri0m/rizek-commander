//go:build !rizek_e2e

package main

import "github.com/Dri0m/rizek-commander/internal/fsbrowser"

func loadE2EAdaptiveResultOverrides(_ []string, _ fsbrowser.FilesystemMode) (e2eAdaptiveResultOverrides, error) {
	return e2eAdaptiveResultOverrides{}, nil
}

func newBrowserWithE2EAdaptiveResultOverrides(options fsbrowser.BrowserOptions, _ e2eAdaptiveResultOverrides) (*fsbrowser.Browser, error) {
	return fsbrowser.NewBrowserWithOptions(options), nil
}
