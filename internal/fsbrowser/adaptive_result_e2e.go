//go:build rizek_e2e

package fsbrowser

// NewBrowserWithE2EAdaptiveResultOverrides is available only to the tagged
// Playwright harness. Production builds do not expose an override constructor.
func NewBrowserWithE2EAdaptiveResultOverrides(
	options BrowserOptions,
	storeMemoryBytes int64,
	processMemoryBytes int64,
	directoryEntryThreshold int,
) (*Browser, error) {
	return newBrowserWithAdaptiveResultTestOverrides(
		options,
		storeMemoryBytes,
		processMemoryBytes,
		directoryEntryThreshold,
	)
}
