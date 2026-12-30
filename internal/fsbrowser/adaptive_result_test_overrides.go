package fsbrowser

import (
	"fmt"
	"path/filepath"
)

// newBrowserWithAdaptiveResultTestOverrides is the private implementation
// behind the build-tagged E2E bridge. It is compiled normally so the sandbox
// gate and shared-coordinator wiring remain covered by ordinary Go tests.
func newBrowserWithAdaptiveResultTestOverrides(
	options BrowserOptions,
	storeMemoryBytes int64,
	processMemoryBytes int64,
	directoryEntryThreshold int,
) (*Browser, error) {
	if options.FileOpsPolicy == nil || options.FileOpsPolicy.Mode() != FilesystemModeSandbox {
		return nil, fmt.Errorf("adaptive-result test overrides require a sandbox filesystem policy")
	}
	if storeMemoryBytes <= 0 || storeMemoryBytes > adaptiveResultMemoryThreshold {
		return nil, fmt.Errorf("adaptive-result test store memory threshold must be between 1 and %d bytes", adaptiveResultMemoryThreshold)
	}
	if processMemoryBytes <= 0 || processMemoryBytes > adaptiveResultProcessMemoryBudget {
		return nil, fmt.Errorf("adaptive-result test process memory budget must be between 1 and %d bytes", adaptiveResultProcessMemoryBudget)
	}
	if directoryEntryThreshold <= 0 || directoryEntryThreshold > ordinaryDirectoryVirtualEntryThreshold {
		return nil, fmt.Errorf("adaptive-result test directory entry threshold must be between 1 and %d", ordinaryDirectoryVirtualEntryThreshold)
	}
	if options.virtualResults != nil || options.archiveBrowseMemory != nil || options.directoryOpenEntryThreshold != 0 {
		return nil, fmt.Errorf("adaptive-result test overrides conflict with preconfigured browser storage policy")
	}
	// The E2E cache-clear action must never inventory or clear the host app's cache.
	if options.thumbnailCacheRoot == "" {
		options.thumbnailCacheRoot = filepath.Join(options.FileOpsPolicy.SandboxRoot(), ".rizek-thumbnail-cache")
		if err := options.FileOpsPolicy.CheckCreate(options.thumbnailCacheRoot); err != nil {
			return nil, fmt.Errorf("sandbox thumbnail cache: %w", err)
		}
	}

	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(storeMemoryBytes, processMemoryBytes)
	manager := newVirtualResultManager("")
	manager.memory = coordinator
	options.virtualResults = manager
	options.archiveBrowseMemory = coordinator
	options.directoryOpenEntryThreshold = directoryEntryThreshold
	return NewBrowserWithOptions(options), nil
}
