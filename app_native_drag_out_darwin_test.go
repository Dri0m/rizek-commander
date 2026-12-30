//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestNativeFileDragOutCapabilityAvailableOnDarwinWithInstalledMonitor(t *testing.T) {
	app := NewApp()
	app.nativeDragOutMonitorReady = true
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
	})

	capability := app.NativeFileDragOutCapability()

	if !capability.Available {
		t.Fatalf("expected native drag-out available: %#v", capability)
	}
	if !capability.PlatformSupported || !capability.MonitorInstalled {
		t.Fatalf("expected supported installed monitor: %#v", capability)
	}
}

func TestNativeFileDragOutCapabilityDeniedInSandboxOnDarwin(t *testing.T) {
	root := t.TempDir()
	policy, err := fsbrowser.NewFilesystemPolicy(fsbrowser.FilesystemModeSandbox, root)
	if err != nil {
		t.Fatalf("create sandbox policy: %v", err)
	}
	app := NewApp()
	app.nativeDragOutMonitorReady = true
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: policy,
	})

	capability := app.NativeFileDragOutCapability()

	if capability.Available {
		t.Fatalf("expected native drag-out denied in sandbox: %#v", capability)
	}
	if capability.ErrorCode != fsbrowser.NativeDragOutErrorPolicyDenied {
		t.Fatalf("expected policy_denied, got %#v", capability)
	}
}

func TestNativeDragMovementRequiresDeliberateDistance(t *testing.T) {
	tests := []struct {
		name                 string
		startX, startY       float64
		currentX, currentY   float64
		wantExceedsThreshold bool
	}{
		{name: "small horizontal movement", currentX: 7, wantExceedsThreshold: false},
		{name: "small diagonal movement", currentX: 5, currentY: 5, wantExceedsThreshold: false},
		{name: "threshold horizontal movement", currentX: 8, wantExceedsThreshold: true},
		{name: "deliberate diagonal movement", currentX: 6, currentY: 6, wantExceedsThreshold: true},
		{name: "movement from nonzero origin", startX: 100, startY: 40, currentX: 92, currentY: 40, wantExceedsThreshold: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := nativeDragMovementExceedsThreshold(test.startX, test.startY, test.currentX, test.currentY)
			if got != test.wantExceedsThreshold {
				t.Fatalf("nativeDragMovementExceedsThreshold() = %t, want %t", got, test.wantExceedsThreshold)
			}
		})
	}
}

func TestNativeDragCancelAnimationIsScopedToSourceWindow(t *testing.T) {
	tests := []struct {
		name        string
		pointX      float64
		pointY      float64
		wantAnimate bool
	}{
		{name: "inside source window", pointX: 150, pointY: 100, wantAnimate: false},
		{name: "left of source window", pointX: 99, pointY: 100, wantAnimate: true},
		{name: "above source window", pointX: 150, pointY: 201, wantAnimate: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := nativeDragShouldAnimateCancel(test.pointX, test.pointY, 100, 50, 200, 150)
			if got != test.wantAnimate {
				t.Fatalf("nativeDragShouldAnimateCancel() = %t, want %t", got, test.wantAnimate)
			}
		})
	}
}

func TestNativeDragPreparationRejectsSupersededGesture(t *testing.T) {
	app := NewApp()
	app.nativeDragOutMonitorReady = true
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
	})

	currentGeneration := uint64(1)
	pendingGeneration := uint64(0)
	prepareStarted := make(chan struct{})
	allowPrepare := make(chan struct{})
	resultChannel := make(chan fsbrowser.NativeDragOutResult, 1)
	previousPrepare := prepareNativeFileDragOutHook
	previousBegin := beginNativeFileDragOutPreparationHook
	previousClear := clearNativeFileDragOutForGenerationHook
	prepareNativeFileDragOutHook = func(_ []fsbrowser.NativeDragOutItem, generation uint64) error {
		if generation != currentGeneration {
			return errors.New("native drag-out gesture was superseded")
		}
		pendingGeneration = generation
		return nil
	}
	beginNativeFileDragOutPreparationHook = func() uint64 {
		generation := currentGeneration
		pendingGeneration = 0
		return generation
	}
	clearNativeFileDragOutForGenerationHook = func(generation uint64) {
		if generation == currentGeneration {
			pendingGeneration = 0
		}
	}
	t.Cleanup(func() {
		prepareNativeFileDragOutHook = previousPrepare
		beginNativeFileDragOutPreparationHook = previousBegin
		clearNativeFileDragOutForGenerationHook = previousClear
	})

	go func() {
		resultChannel <- app.prepareNativeFileDragOutResult(true, func() fsbrowser.NativeDragOutResult {
			close(prepareStarted)
			<-allowPrepare
			return fsbrowser.NativeDragOutResult{
				Items: []fsbrowser.NativeDragOutItem{{Path: "/tmp/gesture-a.txt"}},
			}
		})
	}()

	<-prepareStarted
	currentGeneration = 2
	newerResult := app.prepareNativeFileDragOutResult(true, func() fsbrowser.NativeDragOutResult {
		return fsbrowser.NativeDragOutResult{
			Items: []fsbrowser.NativeDragOutItem{{Path: "/tmp/gesture-b.txt"}},
		}
	})
	if newerResult.Error != "" || pendingGeneration != 2 {
		t.Fatalf("newer gesture was not installed: result=%#v pending=%d", newerResult, pendingGeneration)
	}
	close(allowPrepare)
	result := <-resultChannel

	if result.ErrorCode != fsbrowser.NativeDragOutErrorNativeFailed {
		t.Fatalf("expected stale preparation to fail, got %#v", result)
	}
	if result.Error != "native drag-out gesture was superseded" {
		t.Fatalf("unexpected stale preparation error: %#v", result)
	}
	if pendingGeneration != 2 {
		t.Fatalf("stale preparation cleared generation 2, pending=%d", pendingGeneration)
	}
}

func TestPrepareNativeFileDragOutReportsNativeFailureOnDarwin(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(filePath, []byte("alpha\n"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	app := NewApp()
	app.nativeDragOutMonitorReady = true
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
	})
	prepareCalls := 0
	clearCalls := 0
	previousPrepare := prepareNativeFileDragOutHook
	previousBegin := beginNativeFileDragOutPreparationHook
	previousClear := clearNativeFileDragOutForGenerationHook
	prepareNativeFileDragOutHook = func(_ []fsbrowser.NativeDragOutItem, _ uint64) error {
		prepareCalls++
		return errors.New("shim failed")
	}
	beginNativeFileDragOutPreparationHook = func() uint64 {
		clearCalls++
		return 1
	}
	clearNativeFileDragOutForGenerationHook = func(uint64) {
		clearCalls++
	}
	t.Cleanup(func() {
		prepareNativeFileDragOutHook = previousPrepare
		beginNativeFileDragOutPreparationHook = previousBegin
		clearNativeFileDragOutForGenerationHook = previousClear
	})

	result := app.PrepareNativeFileDragOut([]string{filePath})

	if result.ErrorCode != fsbrowser.NativeDragOutErrorNativeFailed {
		t.Fatalf("expected native_failed, got %#v", result)
	}
	if result.Error != "shim failed" {
		t.Fatalf("expected shim error, got %#v", result)
	}
	if prepareCalls != 1 {
		t.Fatalf("expected one native prepare call, got %d", prepareCalls)
	}
	if clearCalls < 2 {
		t.Fatalf("expected stale native state cleared before and after failure, got %d", clearCalls)
	}
}

func TestVirtualNativeDragPreparationKeepsExpandedItemsOutOfResponse(t *testing.T) {
	app := NewApp()
	app.nativeDragOutMonitorReady = true
	app.browser = fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{
		FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy(),
	})
	items := make([]fsbrowser.NativeDragOutItem, 64)
	for index := range items {
		items[index] = fsbrowser.NativeDragOutItem{Path: filepath.Join("/tmp", fmt.Sprintf("item-%d", index))}
	}
	var prepared []fsbrowser.NativeDragOutItem
	previousPrepare := prepareNativeFileDragOutHook
	previousBegin := beginNativeFileDragOutPreparationHook
	previousClear := clearNativeFileDragOutForGenerationHook
	prepareNativeFileDragOutHook = func(value []fsbrowser.NativeDragOutItem, _ uint64) error {
		prepared = append([]fsbrowser.NativeDragOutItem(nil), value...)
		return nil
	}
	beginNativeFileDragOutPreparationHook = func() uint64 { return 1 }
	clearNativeFileDragOutForGenerationHook = func(uint64) {}
	t.Cleanup(func() {
		prepareNativeFileDragOutHook = previousPrepare
		beginNativeFileDragOutPreparationHook = previousBegin
		clearNativeFileDragOutForGenerationHook = previousClear
	})

	result := app.prepareNativeFileDragOutResult(false, func() fsbrowser.NativeDragOutResult {
		return fsbrowser.NativeDragOutResult{Items: items}
	})

	if len(prepared) != len(items) {
		t.Fatalf("native hook received %d items, want %d", len(prepared), len(items))
	}
	if len(result.Items) != 0 {
		t.Fatalf("virtual drag response leaked expanded items: %#v", result.Items)
	}
}
