package main

import "github.com/Dri0m/rizek-commander/internal/fsbrowser"

var (
	prepareNativeFileDragOutHook            = prepareNativeFileDragOut
	beginNativeFileDragOutPreparationHook   = beginNativeFileDragOutPreparation
	clearNativeFileDragOutForGenerationHook = clearNativeFileDragOutForGeneration
)

func (a *App) NativeFileDragOutCapability() fsbrowser.NativeDragOutCapability {
	if !nativeDragOutPlatformSupported() {
		return fsbrowser.NativeDragOutCapability{
			Available:         false,
			PlatformSupported: false,
			MonitorInstalled:  false,
			ErrorCode:         fsbrowser.NativeDragOutErrorUnsupported,
			Error:             "native drag-out is only supported on macOS",
		}
	}
	if !a.nativeDragOutMonitorReady {
		message := a.nativeDragOutInstallError
		if message == "" {
			message = "native drag-out monitor is not installed"
		}
		return fsbrowser.NativeDragOutCapability{
			Available:         false,
			PlatformSupported: true,
			MonitorInstalled:  false,
			ErrorCode:         fsbrowser.NativeDragOutErrorUnavailable,
			Error:             message,
		}
	}
	if code, message := a.browser.NativeFileDragOutPolicyError(); message != "" {
		return fsbrowser.NativeDragOutCapability{
			Available:         false,
			PlatformSupported: true,
			MonitorInstalled:  true,
			ErrorCode:         code,
			Error:             message,
		}
	}
	return fsbrowser.NativeDragOutCapability{
		Available:         true,
		PlatformSupported: true,
		MonitorInstalled:  true,
	}
}

func (a *App) PrepareNativeFileDragOut(paths []string) fsbrowser.NativeDragOutResult {
	return a.prepareNativeFileDragOutResult(true, func() fsbrowser.NativeDragOutResult {
		return a.browser.PrepareNativeFileDragOut(paths)
	})
}

func (a *App) PrepareNativeVirtualResultDragOut(reference fsbrowser.OperationSelectionRef) fsbrowser.NativeDragOutResult {
	result := a.prepareNativeFileDragOutResult(false, func() fsbrowser.NativeDragOutResult {
		return a.browser.PrepareNativeVirtualResultDragOut(reference)
	})
	if result.Error != "" {
		// Capability rejection can happen before the browser claims the frozen
		// reference. Release is idempotent when preparation already consumed it.
		a.browser.ReleaseOperationSelection(reference.ID)
	}
	return result
}

func (a *App) prepareNativeFileDragOutResult(returnItems bool, prepare func() fsbrowser.NativeDragOutResult) fsbrowser.NativeDragOutResult {
	gestureGeneration := beginNativeFileDragOutPreparationHook()
	capability := a.NativeFileDragOutCapability()
	if !capability.Available {
		clearNativeFileDragOutForGenerationHook(gestureGeneration)
		return fsbrowser.NativeDragOutResult{
			ErrorCode: capability.ErrorCode,
			Error:     capability.Error,
		}
	}
	result := prepare()
	if result.Error != "" {
		clearNativeFileDragOutForGenerationHook(gestureGeneration)
		return result
	}
	if err := prepareNativeFileDragOutHook(result.Items, gestureGeneration); err != nil {
		clearNativeFileDragOutForGenerationHook(gestureGeneration)
		return fsbrowser.NativeDragOutResult{
			ErrorCode: fsbrowser.NativeDragOutErrorNativeFailed,
			Error:     err.Error(),
		}
	}
	if !returnItems {
		// Virtual selections are materialized only for the native hook. Returning
		// the complete item list would duplicate an arbitrarily large selection in
		// the WebView even though the frontend needs only success or failure.
		result.Items = nil
	}
	return result
}
