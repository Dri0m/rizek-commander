package fsbrowser

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

const (
	MiB = int64(1024 * 1024)
	GiB = int64(1024 * 1024 * 1024)
)

type ResourceLimitPreferences struct {
	ResultMemoryThresholdBytes       int64 `json:"resultMemoryThresholdBytes"`
	SharedResultMemoryBudgetBytes    int64 `json:"sharedResultMemoryBudgetBytes"`
	DirectoryVirtualizationThreshold int   `json:"directoryVirtualizationThreshold"`
	GenericResultSessionQuotaBytes   int64 `json:"genericResultSessionQuotaBytes"`
	GenericResultPoolBytes           int64 `json:"genericResultPoolBytes"`
	ArchiveIndexQuotaBytes           int64 `json:"archiveIndexQuotaBytes"`
	ArchiveIndexPoolBytes            int64 `json:"archiveIndexPoolBytes"`
	SearchEstimatedBudgetBytes       int64 `json:"searchEstimatedBudgetBytes"`
	FlatViewEstimatedBudgetBytes     int64 `json:"flatViewEstimatedBudgetBytes"`
	SearchRetainedWarnings           int   `json:"searchRetainedWarnings"`
	FlatViewRetainedWarnings         int   `json:"flatViewRetainedWarnings"`
	VirtualPageCachePages            int   `json:"virtualPageCachePages"`
	VirtualPageCacheBytes            int64 `json:"virtualPageCacheBytes"`
	ThumbnailCacheBytes              int64 `json:"thumbnailCacheBytes"`
	ImageViewerPreviewBytes          int64 `json:"imageViewerPreviewBytes"`
	ImageViewerTextureBytes          int64 `json:"imageViewerTextureBytes"`
	ImageViewerPreloadNext           bool  `json:"imageViewerPreloadNext"`
	ImageViewerPreloadCount          int   `json:"imageViewerPreloadCount"`
	NativeIconCacheEntries           int   `json:"nativeIconCacheEntries"`
	NativeIconCacheBytes             int64 `json:"nativeIconCacheBytes"`
}

// Existing config files lack these viewer fields. Apply their defaults only
// when absent, preserving an explicit zero or false that disables a feature.
func (value *ResourceLimitPreferences) UnmarshalJSON(data []byte) error {
	type plain ResourceLimitPreferences
	defaults := DefaultResourceLimitPreferences()
	decoded := plain{
		ImageViewerPreviewBytes: defaults.ImageViewerPreviewBytes,
		ImageViewerTextureBytes: defaults.ImageViewerTextureBytes,
		ImageViewerPreloadNext:  defaults.ImageViewerPreloadNext,
		ImageViewerPreloadCount: defaults.ImageViewerPreloadCount,
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*value = ResourceLimitPreferences(decoded)
	return nil
}

type ArchiveTemporaryStoragePreferences struct {
	NestedArchiveWarningBytes int64  `json:"nestedArchiveWarningBytes"`
	MinimumFreeReserveBytes   int64  `json:"minimumFreeReserveBytes"`
	NativeOpenMaxEntryBytes   int64  `json:"nativeOpenMaxEntryBytes"`
	ViewerMaxEntryBytes       int64  `json:"viewerMaxEntryBytes"`
	StaleOpenRetentionHours   int    `json:"staleOpenRetentionHours"`
	TemporaryBase             string `json:"temporaryBase"`
	// IndexEntryPromptThreshold: reading an archive's file list pauses and
	// asks once when it passes this many entries. 0 never asks.
	IndexEntryPromptThreshold int64 `json:"indexEntryPromptThreshold"`
	// CompressedWorkRatio: reading a compressed archive pauses and asks once
	// when it has expanded to this many times its size. 0 never asks.
	CompressedWorkRatio int64 `json:"compressedWorkRatio"`
}

// Existing config files lack the two limit fields. Apply their defaults only
// when absent, preserving an explicit zero that turns a prompt off.
func (value *ArchiveTemporaryStoragePreferences) UnmarshalJSON(data []byte) error {
	type plain ArchiveTemporaryStoragePreferences
	defaults := DefaultArchiveTemporaryStoragePreferences()
	decoded := plain{
		IndexEntryPromptThreshold: defaults.IndexEntryPromptThreshold,
		CompressedWorkRatio:       defaults.CompressedWorkRatio,
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*value = ArchiveTemporaryStoragePreferences(decoded)
	return nil
}

type BrowserStartupLimits struct {
	Resources            ResourceLimitPreferences
	ArchiveTemporary     ArchiveTemporaryStoragePreferences
	PrivateTemporaryRoot string
}

type ResourceUsageValue struct {
	Known bool  `json:"known"`
	Used  int64 `json:"used"`
}

type ResourceUsageSnapshot struct {
	ResultMemory ResourceUsageValue `json:"resultMemory"`
	ResultDisk   ResourceUsageValue `json:"resultDisk"`
	ArchiveIndex ResourceUsageValue `json:"archiveIndex"`
	Thumbnails   ResourceUsageValue `json:"thumbnails"`
	NativeIcons  ResourceUsageValue `json:"nativeIcons"`
}

type CacheClearResult struct {
	ThumbnailCleared   bool   `json:"thumbnailCleared"`
	BackendIconCleared bool   `json:"backendIconCleared"`
	Error              string `json:"error,omitempty"`
}

func DefaultResourceLimitPreferences() ResourceLimitPreferences {
	return ResourceLimitPreferences{
		ResultMemoryThresholdBytes:       32 * MiB,
		SharedResultMemoryBudgetBytes:    128 * MiB,
		DirectoryVirtualizationThreshold: 10_000,
		GenericResultSessionQuotaBytes:   512 * MiB,
		GenericResultPoolBytes:           2 * GiB,
		ArchiveIndexQuotaBytes:           2 * GiB,
		ArchiveIndexPoolBytes:            8 * GiB,
		SearchEstimatedBudgetBytes:       512 * MiB,
		FlatViewEstimatedBudgetBytes:     512 * MiB,
		SearchRetainedWarnings:           20,
		FlatViewRetainedWarnings:         20,
		VirtualPageCachePages:            32,
		VirtualPageCacheBytes:            32 * MiB,
		ThumbnailCacheBytes:              512 * MiB,
		ImageViewerPreviewBytes:          256 * MiB,
		ImageViewerTextureBytes:          128 * MiB,
		ImageViewerPreloadNext:           true,
		ImageViewerPreloadCount:          2,
		NativeIconCacheEntries:           4096,
		NativeIconCacheBytes:             32 * MiB,
	}
}

func DefaultArchiveTemporaryStoragePreferences() ArchiveTemporaryStoragePreferences {
	return ArchiveTemporaryStoragePreferences{
		NestedArchiveWarningBytes: 10 * GiB,
		MinimumFreeReserveBytes:   GiB,
		NativeOpenMaxEntryBytes:   10 * GiB,
		ViewerMaxEntryBytes:       256 * MiB,
		StaleOpenRetentionHours:   72,
		IndexEntryPromptThreshold: 1_000_000,
		CompressedWorkRatio:       archiveBrowseCompressedTarWorkRatio,
	}
}

func ValidateResourceLimitPreferences(value ResourceLimitPreferences) error {
	if value.ImageViewerPreviewBytes < 0 || value.ImageViewerPreviewBytes > GiB {
		return fmt.Errorf("image viewer preview cache must be between 0 and 1024 MiB")
	}
	if value.ImageViewerTextureBytes < 32*MiB || value.ImageViewerTextureBytes > 512*MiB {
		return fmt.Errorf("image viewer texture cache must be between 32 and 512 MiB")
	}
	if value.ImageViewerPreloadCount < 1 || value.ImageViewerPreloadCount > imageViewerMaxStandby {
		return fmt.Errorf("image viewer preloaded images must be between 1 and %d", imageViewerMaxStandby)
	}
	checks := []struct {
		name string
		got  int64
		min  int64
	}{
		{"per-result memory threshold", value.ResultMemoryThresholdBytes, MiB},
		{"shared result-memory budget", value.SharedResultMemoryBudgetBytes, 16 * MiB},
		{"ordinary-directory virtualization threshold", int64(value.DirectoryVirtualizationThreshold), 1000},
		{"generic result disk quota", value.GenericResultSessionQuotaBytes, 64 * MiB},
		{"generic result disk pool", value.GenericResultPoolBytes, 256 * MiB},
		{"archive-index quota", value.ArchiveIndexQuotaBytes, 64 * MiB},
		{"archive-index pool", value.ArchiveIndexPoolBytes, 256 * MiB},
		{"search estimated-result budget", value.SearchEstimatedBudgetBytes, 64 * MiB},
		{"Flat View estimated-result budget", value.FlatViewEstimatedBudgetBytes, 64 * MiB},
		{"search retained warnings", int64(value.SearchRetainedWarnings), 1},
		{"Flat View retained warnings", int64(value.FlatViewRetainedWarnings), 1},
		{"virtual page-cache pages", int64(value.VirtualPageCachePages), 4},
		{"virtual page-cache bytes", value.VirtualPageCacheBytes, 4 * MiB},
		{"thumbnail cache", value.ThumbnailCacheBytes, 64 * MiB},
		{"native icon-cache entries", int64(value.NativeIconCacheEntries), 256},
		{"native icon-cache bytes", value.NativeIconCacheBytes, 4 * MiB},
	}
	for _, check := range checks {
		if check.got < check.min {
			return fmt.Errorf("%s must be at least %d", check.name, check.min)
		}
	}
	if value.ResultMemoryThresholdBytes > value.SharedResultMemoryBudgetBytes {
		return fmt.Errorf("per-result memory threshold must not exceed shared result-memory budget")
	}
	if value.GenericResultSessionQuotaBytes > value.GenericResultPoolBytes {
		return fmt.Errorf("generic result disk quota must not exceed generic result disk pool")
	}
	if value.ArchiveIndexQuotaBytes > value.ArchiveIndexPoolBytes {
		return fmt.Errorf("archive-index quota must not exceed archive-index pool")
	}
	return nil
}

func ValidateArchiveTemporaryStoragePreferences(value ArchiveTemporaryStoragePreferences) error {
	checks := []struct {
		name string
		got  int64
		min  int64
	}{
		{"nested-archive materialization warning", value.NestedArchiveWarningBytes, 256 * MiB},
		{"minimum free-space reserve", value.MinimumFreeReserveBytes, 256 * MiB},
		{"native Open-from-archive maximum", value.NativeOpenMaxEntryBytes, 16 * MiB},
		{"internal archive Viewer maximum", value.ViewerMaxEntryBytes, MiB},
		{"stale native-open retention", int64(value.StaleOpenRetentionHours), 1},
	}
	for _, check := range checks {
		if check.got < check.min {
			return fmt.Errorf("%s must be at least %d", check.name, check.min)
		}
	}
	if value.IndexEntryPromptThreshold < 0 {
		return fmt.Errorf("archive entry-count prompt must be 0 (never ask) or more")
	}
	if value.CompressedWorkRatio < 0 || value.CompressedWorkRatio > 1_000_000 {
		return fmt.Errorf("compressed-archive expansion prompt must be between 0 (never ask) and 1000000")
	}
	value.TemporaryBase = strings.TrimSpace(value.TemporaryBase)
	return nil
}

type newSessionResourceLimits struct {
	mutex   sync.RWMutex
	search  fileSearchLimits
	flat    flatViewLimits
	archive ArchiveTemporaryStoragePreferences
}

func newNewSessionResourceLimits(resources ResourceLimitPreferences, archive ArchiveTemporaryStoragePreferences) *newSessionResourceLimits {
	return &newSessionResourceLimits{
		search:  fileSearchLimits{MaxEstimatedBytes: resources.SearchEstimatedBudgetBytes, MaxWarnings: resources.SearchRetainedWarnings},
		flat:    flatViewLimits{MaxEstimatedBytes: resources.FlatViewEstimatedBudgetBytes, MaxWarnings: resources.FlatViewRetainedWarnings},
		archive: archive,
	}
}

func (l *newSessionResourceLimits) update(resources ResourceLimitPreferences, archive ArchiveTemporaryStoragePreferences) {
	if l == nil {
		return
	}
	l.mutex.Lock()
	l.search.MaxEstimatedBytes, l.search.MaxWarnings = resources.SearchEstimatedBudgetBytes, resources.SearchRetainedWarnings
	l.flat.MaxEstimatedBytes, l.flat.MaxWarnings = resources.FlatViewEstimatedBudgetBytes, resources.FlatViewRetainedWarnings
	l.archive.NestedArchiveWarningBytes = archive.NestedArchiveWarningBytes
	l.archive.MinimumFreeReserveBytes = archive.MinimumFreeReserveBytes
	l.archive.NativeOpenMaxEntryBytes = archive.NativeOpenMaxEntryBytes
	l.archive.ViewerMaxEntryBytes = archive.ViewerMaxEntryBytes
	l.archive.StaleOpenRetentionHours = archive.StaleOpenRetentionHours
	l.archive.IndexEntryPromptThreshold = archive.IndexEntryPromptThreshold
	l.archive.CompressedWorkRatio = archive.CompressedWorkRatio
	l.mutex.Unlock()
}

func (l *newSessionResourceLimits) snapshot() (fileSearchLimits, flatViewLimits, ArchiveTemporaryStoragePreferences) {
	l.mutex.RLock()
	defer l.mutex.RUnlock()
	return l.search, l.flat, l.archive
}

func (b *Browser) ResourceUsageSnapshot() ResourceUsageSnapshot {
	if b == nil {
		return ResourceUsageSnapshot{}
	}
	result := ResourceUsageSnapshot{}
	if b.archiveBrowseMemory != nil {
		result.ResultMemory = ResourceUsageValue{Known: true, Used: b.archiveBrowseMemory.Stats().ReservedBytes}
	}
	if b.virtualResults != nil {
		stats := b.virtualResults.Stats()
		result.ResultDisk = ResourceUsageValue{Known: true, Used: stats.DiskReservedBytes}
	}
	b.archiveBrowseMutex.Lock()
	result.ArchiveIndex = ResourceUsageValue{Known: true, Used: b.archiveBrowseIndexBytes}
	b.archiveBrowseMutex.Unlock()
	if b.fileThumbnailCache != nil {
		if used, known := b.fileThumbnailCache.usage(); known {
			result.Thumbnails = ResourceUsageValue{Known: true, Used: used}
		}
	}
	b.iconCacheMutex.Lock()
	if b.fileIconLRU != nil {
		result.NativeIcons = ResourceUsageValue{Known: true, Used: int64(b.fileIconLRU.bytes)}
	}
	b.iconCacheMutex.Unlock()
	return result
}
