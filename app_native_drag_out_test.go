package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestPrepareNativeFileDragOutRequiresCapability(t *testing.T) {
	previousBegin := beginNativeFileDragOutPreparationHook
	previousClear := clearNativeFileDragOutForGenerationHook
	beginNativeFileDragOutPreparationHook = func() uint64 { return 1 }
	clearNativeFileDragOutForGenerationHook = func(uint64) {}
	t.Cleanup(func() {
		beginNativeFileDragOutPreparationHook = previousBegin
		clearNativeFileDragOutForGenerationHook = previousClear
	})

	app := NewApp()

	result := app.PrepareNativeFileDragOut([]string{"/tmp/example.txt"})

	if result.Error == "" {
		t.Fatalf("expected capability error, got %#v", result)
	}
	wantCode := fsbrowser.NativeDragOutErrorUnavailable
	if runtime.GOOS != "darwin" {
		wantCode = fsbrowser.NativeDragOutErrorUnsupported
	}
	if result.ErrorCode != wantCode {
		t.Fatalf("expected %q, got %#v", wantCode, result)
	}
}

func TestPrepareNativeVirtualResultDragOutReleasesReferenceWhenCapabilityUnavailable(t *testing.T) {
	previousBegin := beginNativeFileDragOutPreparationHook
	previousClear := clearNativeFileDragOutForGenerationHook
	beginNativeFileDragOutPreparationHook = func() uint64 { return 1 }
	clearNativeFileDragOutForGenerationHook = func(uint64) {}
	t.Cleanup(func() {
		beginNativeFileDragOutPreparationHook = previousBegin
		clearNativeFileDragOutForGenerationHook = previousClear
	})

	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	_ = app.browser.Close()
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
	})
	t.Cleanup(func() { _ = app.browser.Close() })
	start := app.browser.StartFileSearch(fsbrowser.FileSearchRequest{
		Path: root, Pattern: "*.txt", MatchMode: fsbrowser.FileSearchMatchWildcard, IncludeFiles: true,
	})
	deadline := time.Now().Add(3 * time.Second)
	snapshot := start
	for snapshot.Status != fsbrowser.FileSearchStatusCompleted && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		snapshot = app.browser.GetFileSearchSnapshot(start.SearchID)
	}
	if snapshot.Status != fsbrowser.FileSearchStatusCompleted {
		t.Fatalf("search did not complete: %#v", snapshot)
	}
	descriptor, err := app.browser.GetVirtualResultDescriptor(start.SearchID)
	if err != nil {
		t.Fatal(err)
	}
	selection := app.browser.CreateVirtualResultSelection(start.SearchID, descriptor.Generation)
	if selection.Error != "" {
		t.Fatalf("create selection: %#v", selection)
	}
	selected := app.browser.MutateVirtualResultSelection(fsbrowser.VirtualResultSelectionMutation{
		Token: selection.Selection.Token, ExpectedVersion: selection.Selection.Version, Kind: fsbrowser.VirtualSelectionSelectAll,
	})
	if selected.Error != "" {
		t.Fatalf("select all: %#v", selected)
	}
	frozen := app.browser.FreezeOperationSelection(fsbrowser.FreezeOperationSelectionRequest{
		Token: selected.Selection.Token, ExpectedVersion: selected.Selection.Version, AffectedRootPath: root, OperationKind: "native-drag",
	})
	if frozen.Error != "" || frozen.Reference == nil {
		t.Fatalf("freeze: %#v", frozen)
	}

	result := app.PrepareNativeVirtualResultDragOut(*frozen.Reference)
	if result.Error == "" {
		t.Fatalf("expected unavailable capability, got %#v", result)
	}
	reused := app.browser.PrepareNativeVirtualResultDragOut(*frozen.Reference)
	if reused.ErrorCode != fsbrowser.NativeDragOutErrorInvalidSource {
		t.Fatalf("capability rejection retained frozen reference: %#v", reused)
	}
}
