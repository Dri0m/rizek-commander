//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

char* rizekDisplayNameForPath(const char* cpath) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) {
			return NULL;
		}

		NSString *displayName = [[NSFileManager defaultManager] displayNameAtPath:path];
		if (displayName == nil || [displayName length] == 0) {
			return NULL;
		}

		return strdup([displayName UTF8String]);
	}
}
*/
import "C"

import "unsafe"

func volumeDisplayName(path string, fallback string) string {
	if path == "" {
		return fallback
	}

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	displayName := C.rizekDisplayNameForPath(cpath)
	if displayName == nil {
		return fallback
	}
	defer C.free(unsafe.Pointer(displayName))

	name := C.GoString(displayName)
	if name == "" {
		return fallback
	}
	return name
}
