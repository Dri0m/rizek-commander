//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include <stdlib.h>
#include "dock_native_darwin.h"
*/
import "C"

import (
	_ "embed"
	"unsafe"
)

//go:embed build/appicon.png
var dockIcon []byte

func nativeDockSupported() bool { return true }
func installNativeDock() {
	C.rizekDockInstall(unsafe.Pointer(&dockIcon[0]), C.size_t(len(dockIcon)))
}
func updateNativeDock(data string) {
	s := C.CString(data)
	defer C.free(unsafe.Pointer(s))
	C.rizekDockUpdate(s)
}
func uninstallNativeDock() { C.rizekDockUninstall() }

// Used by the native drawing test; never touches NSApplication's live Dock.
func renderDockFixture(data, path string) bool {
	j, p := C.CString(data), C.CString(path)
	defer C.free(unsafe.Pointer(j))
	defer C.free(unsafe.Pointer(p))
	return C.rizekDockRenderFixture(unsafe.Pointer(&dockIcon[0]), C.size_t(len(dockIcon)), j, p) != 0
}
