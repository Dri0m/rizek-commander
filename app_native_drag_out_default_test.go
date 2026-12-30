//go:build !darwin

package main

import (
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestNativeFileDragOutCapabilityUnsupportedOnNonDarwin(t *testing.T) {
	app := NewApp()

	capability := app.NativeFileDragOutCapability()

	if capability.Available {
		t.Fatalf("expected native drag-out unavailable on non-Darwin: %#v", capability)
	}
	if capability.PlatformSupported {
		t.Fatalf("expected unsupported platform: %#v", capability)
	}
	if capability.ErrorCode != fsbrowser.NativeDragOutErrorUnsupported {
		t.Fatalf("expected unsupported error code: %#v", capability)
	}
}
