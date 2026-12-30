//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework UniformTypeIdentifiers
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <dispatch/dispatch.h>
#include <stdlib.h>

#pragma clang diagnostic ignored "-Wunguarded-availability-new"

static void rizekIconOnMain(void (^block)(void)) {
	if ([NSThread isMainThread]) block();
	else dispatch_sync(dispatch_get_main_queue(), block);
}

static char* rizekIconPNGDataURLForImage(NSImage *icon) {
	if (icon == nil) {
		return NULL;
	}

	NSSize size = NSMakeSize(64.0, 64.0);
	NSImage *sizedIcon = [[NSImage alloc] initWithSize:size];
	[sizedIcon lockFocus];
	[icon drawInRect:NSMakeRect(0.0, 0.0, 64.0, 64.0)
		   fromRect:NSZeroRect
		  operation:NSCompositingOperationSourceOver
		   fraction:1.0];
	[sizedIcon unlockFocus];

	CGImageRef imageRef = [sizedIcon CGImageForProposedRect:NULL context:nil hints:nil];
	if (imageRef == NULL) {
		[sizedIcon release];
		return NULL;
	}

	NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithCGImage:imageRef];
	[bitmap setSize:size];
	NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
	if (png == nil) {
		[bitmap release];
		[sizedIcon release];
		return NULL;
	}

	NSString *base64 = [png base64EncodedStringWithOptions:0];
	NSString *dataURL = [@"data:image/png;base64," stringByAppendingString:base64];
	char *result = strdup([dataURL UTF8String]);
	[bitmap release];
	[sizedIcon release];
	return result;
}

char* rizekIconPNGDataURLForPath(const char* cpath) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) {
			return NULL;
		}

		__block char *result = NULL;
		rizekIconOnMain(^{
			NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:path];
			result = rizekIconPNGDataURLForImage(icon);
		});
		return result;
	}
}

char* rizekIconPNGDataURLForExtension(const char* cextension) {
	@autoreleasepool {
		NSString *extension = [NSString stringWithUTF8String:cextension];
		if (extension == nil || [extension length] == 0) {
			return NULL;
		}

		__block char *result = NULL;
		rizekIconOnMain(^{
			UTType *contentType = [UTType typeWithFilenameExtension:extension];
			NSImage *icon = contentType == nil ? nil : [[NSWorkspace sharedWorkspace] iconForContentType:contentType];
			result = rizekIconPNGDataURLForImage(icon);
		});
		return result;
	}
}
*/
import "C"

import (
	"errors"
	"strings"
	"unsafe"
)

type darwinFileIconProvider struct{}

func newFileIconProvider() fileIconProvider {
	return darwinFileIconProvider{}
}

func (darwinFileIconProvider) FileIconDataURL(request FileIconRequest) (string, error) {
	if request.Path == "" {
		return "", errors.New("icon request path is empty")
	}

	cpath := C.CString(request.Path)
	defer C.free(unsafe.Pointer(cpath))

	dataURL := C.rizekIconPNGDataURLForPath(cpath)
	if dataURL == nil {
		return "", errors.New("macOS did not return an icon")
	}
	defer C.free(unsafe.Pointer(dataURL))

	return C.GoString(dataURL), nil
}

func (darwinFileIconProvider) FileIconDataURLForExtension(extension string) (string, error) {
	extension = strings.TrimPrefix(strings.TrimSpace(extension), ".")
	if extension == "" {
		return "", errors.New("icon request extension is empty")
	}

	cextension := C.CString(extension)
	defer C.free(unsafe.Pointer(cextension))

	dataURL := C.rizekIconPNGDataURLForExtension(cextension)
	if dataURL == nil {
		return "", errors.New("macOS did not return an icon for the extension")
	}
	defer C.free(unsafe.Pointer(dataURL))

	return C.GoString(dataURL), nil
}
