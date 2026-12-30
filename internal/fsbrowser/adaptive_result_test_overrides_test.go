package fsbrowser

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAdaptiveResultTestOverridesShareOneSandboxCoordinator(t *testing.T) {
	policy, err := NewSandboxFilesystemPolicy(t.TempDir())
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	browser, err := newBrowserWithAdaptiveResultTestOverrides(
		BrowserOptions{FileOpsPolicy: policy},
		32*1024,
		64*1024,
		64,
	)
	if err != nil {
		t.Fatalf("create browser with overrides: %v", err)
	}
	defer func() {
		if err := browser.Close(); err != nil {
			t.Fatalf("close browser: %v", err)
		}
	}()

	if browser.virtualResults == nil || browser.virtualResults.memory == nil {
		t.Fatal("generic virtual results did not receive the test coordinator")
	}
	if browser.virtualResults.memory != browser.archiveBrowseMemory {
		t.Fatal("generic and archive results do not share one test coordinator")
	}
	if got := browser.virtualResults.memory.StoreLimit(); got != 32*1024 {
		t.Fatalf("store memory threshold = %d", got)
	}
	if got := browser.virtualResults.memory.processLimit; got != 64*1024 {
		t.Fatalf("process memory budget = %d", got)
	}
	if got := browser.directoryOpenEntryThreshold; got != 64 {
		t.Fatalf("directory entry threshold = %d", got)
	}
	if got := browser.fileThumbnailCache.rootPath; got != filepath.Join(policy.SandboxRoot(), ".rizek-thumbnail-cache") {
		t.Fatalf("thumbnail cache escaped E2E fixture: %q", got)
	}
	if err := browser.ClearThumbnailCache(); err != nil {
		t.Fatalf("clear isolated thumbnail cache: %v", err)
	}
	if !browser.virtualResults.memory.TryReplace("generic", 8*1024) {
		t.Fatal("generic reservation was unexpectedly rejected")
	}
	if !browser.archiveBrowseMemory.TryReplace("archive", 8*1024) {
		t.Fatal("archive reservation was unexpectedly rejected")
	}
	if got := browser.virtualResults.memory.Stats(); got.ReservedBytes != 16*1024 || got.ReservationCount != 2 {
		t.Fatalf("shared coordinator stats = %+v", got)
	}
	browser.virtualResults.memory.Release("generic")
	browser.archiveBrowseMemory.Release("archive")
}

func TestAdaptiveResultTestOverridesRejectInvalidOrNonSandboxConfiguration(t *testing.T) {
	sandboxPolicy, err := NewSandboxFilesystemPolicy(t.TempDir())
	if err != nil {
		t.Fatalf("sandbox policy: %v", err)
	}
	defer sandboxPolicy.Close()

	tests := []struct {
		name      string
		options   BrowserOptions
		store     int64
		process   int64
		directory int
		want      string
	}{
		{name: "normal filesystem", options: BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()}, store: 1, process: 1, directory: 1, want: "sandbox"},
		{name: "missing policy", options: BrowserOptions{}, store: 1, process: 1, directory: 1, want: "sandbox"},
		{name: "zero store", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, process: 1, directory: 1, want: "store memory"},
		{name: "oversized store", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, store: adaptiveResultMemoryThreshold + 1, process: 1, directory: 1, want: "store memory"},
		{name: "zero process", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, store: 1, directory: 1, want: "process memory"},
		{name: "oversized process", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, store: 1, process: adaptiveResultProcessMemoryBudget + 1, directory: 1, want: "process memory"},
		{name: "zero directory", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, store: 1, process: 1, want: "directory entry"},
		{name: "oversized directory", options: BrowserOptions{FileOpsPolicy: sandboxPolicy}, store: 1, process: 1, directory: ordinaryDirectoryVirtualEntryThreshold + 1, want: "directory entry"},
		{name: "preconfigured manager", options: BrowserOptions{FileOpsPolicy: sandboxPolicy, virtualResults: newVirtualResultManager("")}, store: 1, process: 1, directory: 1, want: "conflict"},
		{name: "preconfigured archive", options: BrowserOptions{FileOpsPolicy: sandboxPolicy, archiveBrowseMemory: newAdaptiveResultMemoryCoordinator()}, store: 1, process: 1, directory: 1, want: "conflict"},
		{name: "preconfigured directory", options: BrowserOptions{FileOpsPolicy: sandboxPolicy, directoryOpenEntryThreshold: 2}, store: 1, process: 1, directory: 1, want: "conflict"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			browser, err := newBrowserWithAdaptiveResultTestOverrides(test.options, test.store, test.process, test.directory)
			if browser != nil {
				_ = browser.Close()
				t.Fatal("invalid overrides unexpectedly created a browser")
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}
