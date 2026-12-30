//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

int rizekTrashPath(const char *cpath, char **resultPath, char **errorText) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) {
			*errorText = strdup("the path is not valid UTF-8");
			return 1;
		}
		NSURL *url = [NSURL fileURLWithPath:path];
		NSURL *resultURL = nil;
		NSError *error = nil;
		BOOL trashed = [[NSFileManager defaultManager]
			trashItemAtURL:url
			resultingItemURL:&resultURL
			error:&error];
		if (!trashed) {
			NSString *message = error == nil
				? @"FileManager did not provide an error"
				: error.localizedDescription;
			*errorText = strdup(message.UTF8String);
			return 1;
		}
		if (resultURL != nil && resultURL.path != nil) {
			*resultPath = strdup(resultURL.path.UTF8String);
		}
		return 0;
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"unsafe"
)

func nativeTrashPath(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var resultPath *C.char
	var errorText *C.char
	code := C.rizekTrashPath(cpath, &resultPath, &errorText)
	if resultPath != nil {
		defer C.free(unsafe.Pointer(resultPath))
	}
	if errorText != nil {
		defer C.free(unsafe.Pointer(errorText))
	}
	if code != 0 {
		message := "FileManager could not move the item to Trash"
		if errorText != nil {
			message = C.GoString(errorText)
		}
		return "", fmt.Errorf("move %s to Trash: %w", path, errors.New(message))
	}
	if resultPath == nil {
		return "", nil
	}
	return C.GoString(resultPath), nil
}
