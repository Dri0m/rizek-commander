package fsbrowser

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageViewerResourcePreferencesMigrationAndBounds(t *testing.T) {
	defaults := DefaultResourceLimitPreferences()
	encoded, err := json.Marshal(defaults)
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &old); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"imageViewerPreviewBytes", "imageViewerTextureBytes", "imageViewerPreloadNext", "imageViewerPreloadCount"} {
		delete(old, key)
	}
	old["thumbnailCacheBytes"] = json.RawMessage("100663296")
	encoded, err = json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	var restored ResourceLimitPreferences
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.ImageViewerPreviewBytes != 256*MiB || restored.ImageViewerTextureBytes != 128*MiB || !restored.ImageViewerPreloadNext || restored.ImageViewerPreloadCount != 2 || restored.ThumbnailCacheBytes != 96*MiB {
		t.Fatalf("migration changed existing limits or missed defaults: %#v", restored)
	}
	for _, values := range []struct {
		memory, texture int64
		valid           bool
	}{
		{0, 32 * MiB, true}, {GiB, 512 * MiB, true},
		{-1, 32 * MiB, false}, {GiB + 1, 32 * MiB, false},
		{MiB, 32*MiB - 1, false}, {MiB, 512*MiB + 1, false},
	} {
		value := defaults
		value.ImageViewerPreviewBytes, value.ImageViewerTextureBytes = values.memory, values.texture
		if err := ValidateResourceLimitPreferences(value); (err == nil) != values.valid {
			t.Fatalf("validation %v: %v", values, err)
		}
		encoded, _ := json.Marshal(value)
		if err := json.Unmarshal(encoded, &restored); err != nil || restored != value {
			t.Fatalf("explicit values did not round trip: %#v, %v", restored, err)
		}
	}
	for count, valid := range map[int]bool{0: false, 1: true, 4: true, 5: false} {
		value := defaults
		value.ImageViewerPreloadCount = count
		if err := ValidateResourceLimitPreferences(value); (err == nil) != valid {
			t.Fatalf("preload count %d: %v", count, err)
		}
	}
	disabled := defaults
	disabled.ImageViewerPreloadNext = false
	encoded, _ = json.Marshal(disabled)
	if err := json.Unmarshal(encoded, &restored); err != nil || restored.ImageViewerPreloadNext {
		t.Fatalf("explicit disabled preload did not round trip: %#v, %v", restored, err)
	}
	if err := json.Unmarshal([]byte(`{"imageViewerPreviewBytes":"invalid"}`), &restored); err == nil {
		t.Fatal("accepted invalid JSON type")
	}
}

func TestResourcePreferenceDefaultsAndMinimums(t *testing.T) {
	resources := DefaultResourceLimitPreferences()
	archive := DefaultArchiveTemporaryStoragePreferences()
	if err := ValidateResourceLimitPreferences(resources); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArchiveTemporaryStoragePreferences(archive); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func(*ResourceLimitPreferences)
	}{
		{"memory threshold", func(v *ResourceLimitPreferences) { v.ResultMemoryThresholdBytes = MiB - 1 }},
		{"memory budget", func(v *ResourceLimitPreferences) { v.SharedResultMemoryBudgetBytes = 16*MiB - 1 }},
		{"directory threshold", func(v *ResourceLimitPreferences) { v.DirectoryVirtualizationThreshold = 999 }},
		{"generic session", func(v *ResourceLimitPreferences) { v.GenericResultSessionQuotaBytes = 64*MiB - 1 }},
		{"generic pool", func(v *ResourceLimitPreferences) { v.GenericResultPoolBytes = 256*MiB - 1 }},
		{"archive quota", func(v *ResourceLimitPreferences) { v.ArchiveIndexQuotaBytes = 64*MiB - 1 }},
		{"archive pool", func(v *ResourceLimitPreferences) { v.ArchiveIndexPoolBytes = 256*MiB - 1 }},
		{"search budget", func(v *ResourceLimitPreferences) { v.SearchEstimatedBudgetBytes = 64*MiB - 1 }},
		{"flat budget", func(v *ResourceLimitPreferences) { v.FlatViewEstimatedBudgetBytes = 64*MiB - 1 }},
		{"search warnings", func(v *ResourceLimitPreferences) { v.SearchRetainedWarnings = 0 }},
		{"flat warnings", func(v *ResourceLimitPreferences) { v.FlatViewRetainedWarnings = 0 }},
		{"page count", func(v *ResourceLimitPreferences) { v.VirtualPageCachePages = 3 }},
		{"page bytes", func(v *ResourceLimitPreferences) { v.VirtualPageCacheBytes = 4*MiB - 1 }},
		{"thumbnails", func(v *ResourceLimitPreferences) { v.ThumbnailCacheBytes = 64*MiB - 1 }},
		{"icon count", func(v *ResourceLimitPreferences) { v.NativeIconCacheEntries = 255 }},
		{"icon bytes", func(v *ResourceLimitPreferences) { v.NativeIconCacheBytes = 4*MiB - 1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := resources
			test.mutate(&value)
			if err := ValidateResourceLimitPreferences(value); err == nil {
				t.Fatal("accepted value below minimum")
			}
		})
	}

	archiveTests := []struct {
		name   string
		mutate func(*ArchiveTemporaryStoragePreferences)
	}{
		{"nested archive warning", func(v *ArchiveTemporaryStoragePreferences) { v.NestedArchiveWarningBytes = 256*MiB - 1 }},
		{"free reserve", func(v *ArchiveTemporaryStoragePreferences) { v.MinimumFreeReserveBytes = 256*MiB - 1 }},
		{"native open maximum", func(v *ArchiveTemporaryStoragePreferences) { v.NativeOpenMaxEntryBytes = 16*MiB - 1 }},
		{"viewer maximum", func(v *ArchiveTemporaryStoragePreferences) { v.ViewerMaxEntryBytes = MiB - 1 }},
		{"stale retention", func(v *ArchiveTemporaryStoragePreferences) { v.StaleOpenRetentionHours = 0 }},
	}
	for _, test := range archiveTests {
		t.Run(test.name, func(t *testing.T) {
			value := archive
			test.mutate(&value)
			if err := ValidateArchiveTemporaryStoragePreferences(value); err == nil {
				t.Fatal("accepted value below minimum")
			}
		})
	}
}

func TestResourcePreferenceRelationsRejectWholeFamily(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*ResourceLimitPreferences)
	}{
		{"memory", func(v *ResourceLimitPreferences) { v.ResultMemoryThresholdBytes = v.SharedResultMemoryBudgetBytes + 1 }},
		{"generic disk", func(v *ResourceLimitPreferences) { v.GenericResultSessionQuotaBytes = v.GenericResultPoolBytes + 1 }},
		{"archive disk", func(v *ResourceLimitPreferences) { v.ArchiveIndexQuotaBytes = v.ArchiveIndexPoolBytes + 1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := DefaultResourceLimitPreferences()
			test.mutate(&value)
			if err := ValidateResourceLimitPreferences(value); err == nil {
				t.Fatal("accepted invalid relation")
			}
		})
	}
}

func TestBrowserStartupLimitsReachExistingConstructors(t *testing.T) {
	resources := DefaultResourceLimitPreferences()
	resources.ResultMemoryThresholdBytes = 8 * MiB
	resources.SharedResultMemoryBudgetBytes = 32 * MiB
	resources.DirectoryVirtualizationThreshold = 2000
	resources.GenericResultSessionQuotaBytes = 96 * MiB
	resources.GenericResultPoolBytes = 300 * MiB
	resources.ArchiveIndexQuotaBytes = 80 * MiB
	resources.ArchiveIndexPoolBytes = 300 * MiB
	resources.VirtualPageCachePages = 8
	resources.VirtualPageCacheBytes = 8 * MiB
	resources.ThumbnailCacheBytes = 96 * MiB
	resources.NativeIconCacheEntries = 300
	resources.NativeIconCacheBytes = 5 * MiB
	archive := DefaultArchiveTemporaryStoragePreferences()
	privateRoot := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), StartupLimits: BrowserStartupLimits{
		Resources: resources, ArchiveTemporary: archive, PrivateTemporaryRoot: privateRoot,
	}})
	defer browser.Close()
	if browser.directoryOpenEntryThreshold != 2000 || browser.virtualResults.processQuota != 300*MiB || browser.virtualResults.sessionQuota != 96*MiB {
		t.Fatalf("result constructors = threshold %d process %d session %d", browser.directoryOpenEntryThreshold, browser.virtualResults.processQuota, browser.virtualResults.sessionQuota)
	}
	if browser.archiveBrowseMemory.storeLimit != 8*MiB || browser.archiveBrowseMemory.processLimit != 32*MiB || browser.archiveIndexQuota() != 80*MiB || browser.archiveIndexPoolQuota() != 300*MiB {
		t.Fatalf("archive constructors not configured: memory=%#v quota=%d pool=%d", browser.archiveBrowseMemory, browser.archiveIndexQuota(), browser.archiveIndexPoolQuota())
	}
	if browser.fileThumbnailCache.maxBytes != 96*MiB || browser.fileIconLRU.maxEntries != 300 || browser.fileIconLRU.maxBytes != 5*MiB {
		t.Fatalf("cache constructors not configured: thumbnail=%d icons=%#v", browser.fileThumbnailCache.maxBytes, browser.fileIconLRU)
	}
	if browser.virtualResults.baseTempRoot != privateRoot || browser.archiveBrowseTempStore.baseRoot != privateRoot || browser.archiveOpenManager.baseRoot != privateRoot {
		t.Fatalf("private temp root did not reach owners")
	}
}

func TestNewSessionResourceLimitsDoNotMutateExistingSessions(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	firstSearch := newFileSearchSession("first", FileSearchRequest{}, browser)
	firstFlat := newFlatViewOperation("first", FlatViewRequest{}, browser)
	store, err := browser.virtualResults.Open("active")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Append([]FileEntry{{Name: "kept", Path: "/kept", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	beforeReservation := browser.virtualResults.memory.Stats()
	resources := DefaultResourceLimitPreferences()
	resources.SearchEstimatedBudgetBytes = 64 * MiB
	resources.FlatViewEstimatedBudgetBytes = 65 * MiB
	resources.SearchRetainedWarnings = 3
	resources.FlatViewRetainedWarnings = 4
	archive := DefaultArchiveTemporaryStoragePreferences()
	archive.ViewerMaxEntryBytes = 2 * MiB
	if err := browser.UpdateNewSessionResourceLimits(resources, archive); err != nil {
		t.Fatal(err)
	}
	if afterReservation := browser.virtualResults.memory.Stats(); afterReservation != beforeReservation {
		t.Fatalf("active reservation changed: before=%#v after=%#v", beforeReservation, afterReservation)
	}
	secondSearch := newFileSearchSession("second", FileSearchRequest{}, browser)
	secondFlat := newFlatViewOperation("second", FlatViewRequest{}, browser)
	if firstSearch.limits.MaxEstimatedBytes == secondSearch.limits.MaxEstimatedBytes || firstFlat.limits.MaxEstimatedBytes == secondFlat.limits.MaxEstimatedBytes {
		t.Fatal("existing session limits changed")
	}
	if secondSearch.limits.MaxEstimatedBytes != 64*MiB || secondSearch.limits.MaxWarnings != 3 || secondFlat.limits.MaxEstimatedBytes != 65*MiB || secondFlat.limits.MaxWarnings != 4 {
		t.Fatalf("new limits not snapshotted: search=%#v flat=%#v", secondSearch.limits, secondFlat.limits)
	}
}

func TestResourceUsageSnapshotDoesNotInitializeDiskCaches(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), thumbnailCacheRoot: filepath.Join(t.TempDir(), "thumbnails")})
	defer browser.Close()
	usage := browser.ResourceUsageSnapshot()
	if usage.Thumbnails.Known || browser.fileThumbnailCache.initialized || browser.virtualResults.tempRoot != "" {
		t.Fatalf("usage poll initialized disk state: usage=%#v thumbnail=%v resultRoot=%q", usage, browser.fileThumbnailCache.initialized, browser.virtualResults.tempRoot)
	}
	if !usage.ResultMemory.Known || !usage.ResultDisk.Known || !usage.ArchiveIndex.Known || !usage.NativeIcons.Known {
		t.Fatalf("cheap coordinator usage was not reported: %#v", usage)
	}
}

func TestValidatePrivateTemporaryBase(t *testing.T) {
	base := t.TempDir()
	root, err := ValidatePrivateTemporaryBase(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(root) != base || filepath.Base(root) != privateTemporaryChildName {
		t.Fatalf("root = %q", root)
	}
	info, err := os.Lstat(root)
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("private root = %#v, %v", info, err)
	}
	probeMatches, err := filepath.Glob(filepath.Join(root, ".write-probe-*"))
	if err != nil || len(probeMatches) != 0 {
		t.Fatalf("probe retained: %v, %v", probeMatches, err)
	}

	missing := filepath.Join(base, "missing")
	if _, err := ValidatePrivateTemporaryBase(missing, 1); err == nil {
		t.Fatal("accepted missing base")
	}
	symlink := filepath.Join(base, "link")
	if err := os.Symlink(base, symlink); err == nil {
		if _, err := ValidatePrivateTemporaryBase(symlink, 1); err == nil || !strings.Contains(err.Error(), "real local directory") {
			t.Fatalf("symlink result: %v", err)
		}
	}
	if _, err := ValidatePrivateTemporaryBase(base, int64(^uint64(0)>>1)); err == nil {
		t.Fatal("accepted unavailable reserve")
	}
}

func TestValidatePrivateTemporaryBaseInjectedFailures(t *testing.T) {
	base := t.TempDir()
	if _, err := ValidatePrivateTemporaryBase(base, 1); err != nil {
		t.Fatal(err)
	}
	defaults := privateTemporaryValidationHooks{
		lstat: os.Lstat, mkdir: os.Mkdir, createTemp: os.CreateTemp,
		owned: privateTemporaryPathOwnedByCurrentUser, available: privateTemporaryAvailableBytes,
	}
	wrongOwner := defaults
	wrongOwner.owned = func(os.FileInfo) bool { return false }
	if _, err := validatePrivateTemporaryBase(base, 1, wrongOwner); err == nil || !strings.Contains(err.Error(), "owned") {
		t.Fatalf("wrong owner result: %v", err)
	}
	probeFailure := defaults
	probeFailure.createTemp = func(string, string) (*os.File, error) { return nil, errors.New("denied") }
	if _, err := validatePrivateTemporaryBase(base, 1, probeFailure); err == nil || !strings.Contains(err.Error(), "probe") {
		t.Fatalf("probe result: %v", err)
	}
	// A handle that cannot be written fails the probe even though it closes
	// and is removed normally.
	writeFailure := defaults
	writeFailure.createTemp = func(directory string, pattern string) (*os.File, error) {
		file, err := os.CreateTemp(directory, pattern)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return os.Open(file.Name())
	}
	if _, err := validatePrivateTemporaryBase(base, 1, writeFailure); err == nil || !strings.Contains(err.Error(), "probe") {
		t.Fatalf("probe write result: %v", err)
	}
	noSpace := defaults
	noSpace.available = func(string) (int64, error) { return 10, nil }
	if _, err := validatePrivateTemporaryBase(base, 11, noSpace); err == nil || !strings.Contains(err.Error(), "reserve") {
		t.Fatalf("space result: %v", err)
	}
}
