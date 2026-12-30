//go:build !darwin

package main

import (
	"errors"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func nativeDragOutPlatformSupported() bool {
	return false
}

func installNativeDragOutMonitor() error {
	return nil
}

func uninstallNativeDragOutMonitor() {
}

func clearNativeFileDragOut() {
}

func beginNativeFileDragOutPreparation() uint64 {
	return 0
}

func clearNativeFileDragOutForGeneration(_ uint64) {
}

func prepareNativeFileDragOut(_ []fsbrowser.NativeDragOutItem, _ uint64) error {
	return errors.New("native drag-out is only supported on macOS")
}
