//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <errno.h>
#include <stdlib.h>

int rizekFileManagerMoveNoReplace(const char *cold, const char *cnew, int *exists) {
	@autoreleasepool {
		NSString *oldPath = [NSString stringWithUTF8String:cold];
		NSString *newPath = [NSString stringWithUTF8String:cnew];
		if (oldPath == nil || newPath == nil) {
			return EINVAL;
		}
		NSError *error = nil;
		BOOL moved = [[NSFileManager defaultManager] moveItemAtPath:oldPath toPath:newPath error:&error];
		if (moved) {
			return 0;
		}
		if ([[NSFileManager defaultManager] fileExistsAtPath:newPath]) {
			*exists = 1;
		}
		return error == nil ? EIO : (int)error.code;
	}
}
*/
import "C"

import (
	"errors"
	"os"
	"unsafe"
)

func fileManagerMoveNoReplace(oldPath string, newPath string) error {
	cold := C.CString(oldPath)
	defer C.free(unsafe.Pointer(cold))
	cnew := C.CString(newPath)
	defer C.free(unsafe.Pointer(cnew))
	var exists C.int
	code := C.rizekFileManagerMoveNoReplace(cold, cnew, &exists)
	if code == 0 {
		return nil
	}
	if exists != 0 {
		return os.ErrExist
	}
	if _, err := os.Lstat(newPath); err == nil {
		return os.ErrExist
	}
	return errors.New("FileManager could not safely commit the item")
}
