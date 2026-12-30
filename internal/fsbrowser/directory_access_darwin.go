//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

typedef struct {
	int denied;
} rizekDirectoryAccessResult;

rizekDirectoryAccessResult rizekDirectoryAccessDenied(const char* cpath) {
	rizekDirectoryAccessResult result = {0};
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) {
			return result;
		}

		NSURL *url = [NSURL fileURLWithPath:path isDirectory:YES];
		NSError *error = nil;
		NSDictionary<NSURLResourceKey, id> *values = [url resourceValuesForKeys:@[
			NSURLIsReadableKey,
			NSURLIsExecutableKey
		] error:&error];
		if (values == nil) {
			return result;
		}

		id readable = [values objectForKey:NSURLIsReadableKey];
		if ([readable isKindOfClass:[NSNumber class]] && ![(NSNumber *)readable boolValue]) {
			result.denied = 1;
			return result;
		}

		id executable = [values objectForKey:NSURLIsExecutableKey];
		if ([executable isKindOfClass:[NSNumber class]] && ![(NSNumber *)executable boolValue]) {
			result.denied = 1;
			return result;
		}

		return result;
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

type darwinDirectoryAccessProber struct{}

func newDirectoryAccessProber() directoryAccessProber {
	return darwinDirectoryAccessProber{}
}

func (darwinDirectoryAccessProber) DirectoryAccessDenied(path string) (bool, error) {
	if path == "" {
		return false, errors.New("directory access path is empty")
	}

	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	result := C.rizekDirectoryAccessDenied(cpath)
	return result.denied != 0, nil
}
