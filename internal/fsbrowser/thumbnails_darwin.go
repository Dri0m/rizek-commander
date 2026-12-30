//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework QuickLookThumbnailing -framework UniformTypeIdentifiers
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#import <QuickLookThumbnailing/QuickLookThumbnailing.h>
#import <dispatch/dispatch.h>
#include <stdlib.h>
#include <string.h>

static NSLock *rizekThumbnailRequestLock;
static NSMutableDictionary *rizekThumbnailRequests;
static NSMutableSet *rizekCancelledThumbnailRequests;

static void rizekEnsureThumbnailRequestRegistry(void) {
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		rizekThumbnailRequestLock = [[NSLock alloc] init];
		rizekThumbnailRequests = [[NSMutableDictionary alloc] init];
		rizekCancelledThumbnailRequests = [[NSMutableSet alloc] init];
	});
}

// Go threads have no autorelease pool, so every entry point needs its own.
void rizekCancelThumbnailRequest(unsigned long long token) {
	@autoreleasepool {
		if (@available(macOS 10.15, *)) {
			rizekEnsureThumbnailRequestRegistry();
			[rizekThumbnailRequestLock lock];
			QLThumbnailGenerationRequest *request = [rizekThumbnailRequests objectForKey:@(token)];
			if (request != nil) {
				[[QLThumbnailGenerator sharedGenerator] cancelRequest:request];
			} else {
				[rizekCancelledThumbnailRequests addObject:@(token)];
			}
			[rizekThumbnailRequestLock unlock];
		}
	}
}

// A cancel that arrives after its request returned leaves a marker behind.
void rizekForgetThumbnailRequest(unsigned long long token) {
	@autoreleasepool {
		rizekEnsureThumbnailRequestRegistry();
		[rizekThumbnailRequestLock lock];
		[rizekCancelledThumbnailRequests removeObject:@(token)];
		[rizekThumbnailRequestLock unlock];
	}
}

unsigned char* rizekThumbnailJPEGBytesForPath(const char* cpath, unsigned long long token, size_t* encodedLength, int* representation, int* actualWidth, int* actualHeight) {
	@autoreleasepool {
		NSString *path = [NSString stringWithUTF8String:cpath];
		if (path == nil) {
			return NULL;
		}

		NSURL *url = [NSURL fileURLWithPath:path];
		if (url == nil) {
			return NULL;
		}

		if (@available(macOS 10.15, *)) {
			__block unsigned char *result = NULL;
			__block size_t outputLength = 0;
			__block int outputRepresentation = -1;
			__block int outputWidth = 0;
			__block int outputHeight = 0;
			// Set once, by the completion handler or by a caller that gave up.
			__block int settled = 0;
			dispatch_semaphore_t semaphore = dispatch_semaphore_create(0);
			QLThumbnailGenerationRequest *request = [[QLThumbnailGenerationRequest alloc]
				initWithFileAtURL:url
				size:CGSizeMake(256.0, 256.0)
				scale:1.0
				representationTypes:(QLThumbnailGenerationRequestRepresentationTypeLowQualityThumbnail | QLThumbnailGenerationRequestRepresentationTypeThumbnail)];

			request.iconMode = NO;
			rizekEnsureThumbnailRequestRegistry();
			[rizekThumbnailRequestLock lock];
			BOOL cancelledBeforeStart = [rizekCancelledThumbnailRequests containsObject:@(token)];
			[rizekCancelledThumbnailRequests removeObject:@(token)];
			if (!cancelledBeforeStart) {
				[rizekThumbnailRequests setObject:request forKey:@(token)];
				[[QLThumbnailGenerator sharedGenerator] generateBestRepresentationForRequest:request completionHandler:^(QLThumbnailRepresentation * _Nullable thumbnail, NSError * _Nullable error) {
					@autoreleasepool {
						unsigned char *bytes = NULL;
						size_t length = 0;
						CGImageRef imageRef = thumbnail != nil ? thumbnail.CGImage : NULL;
						if (imageRef != NULL) {
							NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithCGImage:imageRef];
							NSData *jpeg = [bitmap representationUsingType:NSBitmapImageFileTypeJPEG properties:@{NSImageCompressionFactor: @0.88}];
							if (jpeg != nil && jpeg.length > 0) {
								bytes = malloc(jpeg.length);
								if (bytes != NULL) {
									memcpy(bytes, jpeg.bytes, jpeg.length);
									length = jpeg.length;
								}
							}
							[bitmap release];
						}
						if (!__sync_bool_compare_and_swap(&settled, 0, 1)) {
							free(bytes);
							return;
						}
						if (bytes != NULL) {
							result = bytes;
							outputLength = length;
							outputRepresentation = (int)thumbnail.type;
							outputWidth = (int)CGImageGetWidth(imageRef);
							outputHeight = (int)CGImageGetHeight(imageRef);
						}
						dispatch_semaphore_signal(semaphore);
					}
				}];
			}
			[rizekThumbnailRequestLock unlock];
			if (cancelledBeforeStart) {
				[request release];
				dispatch_release(semaphore);
				return NULL;
			}
			long timeoutNanoseconds = 5L * NSEC_PER_SEC;
			long cancelNanoseconds = 1L * NSEC_PER_SEC;
			long waitResult = dispatch_semaphore_wait(semaphore, dispatch_time(DISPATCH_TIME_NOW, timeoutNanoseconds));
			if (waitResult != 0) {
				[[QLThumbnailGenerator sharedGenerator] cancelRequest:request];
				waitResult = dispatch_semaphore_wait(semaphore, dispatch_time(DISPATCH_TIME_NOW, cancelNanoseconds));
			}
			if (waitResult != 0 && !__sync_bool_compare_and_swap(&settled, 0, 1)) {
				// The handler won the race and is about to signal.
				dispatch_semaphore_wait(semaphore, DISPATCH_TIME_FOREVER);
			}
			[rizekThumbnailRequestLock lock];
			[rizekThumbnailRequests removeObjectForKey:@(token)];
			[rizekCancelledThumbnailRequests removeObject:@(token)];
			[rizekThumbnailRequestLock unlock];
			[request release];
			// The handler block holds its own reference.
			dispatch_release(semaphore);

			if (representation != NULL) {
				*representation = outputRepresentation;
			}
			if (actualWidth != NULL) {
				*actualWidth = outputWidth;
			}
			if (actualHeight != NULL) {
				*actualHeight = outputHeight;
			}
			if (encodedLength != NULL) {
				*encodedLength = outputLength;
			}
			return result;
		}
		return NULL;
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"sync/atomic"
	"unsafe"
)

type darwinFileThumbnailProvider struct {
	quickLook fileThumbnailProvider
	external  fileThumbnailProvider
}

type darwinQuickLookThumbnailProvider struct{}

var nextDarwinThumbnailRequestToken atomic.Uint64

func newFileThumbnailProvider() fileThumbnailProvider {
	return darwinFileThumbnailProvider{
		quickLook: darwinQuickLookThumbnailProvider{},
		external:  newExternalFileThumbnailProvider(),
	}
}

func (p darwinFileThumbnailProvider) FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	if err := ctx.Err(); err != nil {
		return fileThumbnailData{}, err
	}
	native, nativeErr := p.quickLook.FileThumbnailData(ctx, request)
	if nativeErr == nil && len(native.JPEG) != 0 {
		return native, nil
	}

	if p.external != nil {
		if external, err := p.external.FileThumbnailData(ctx, request); err == nil && len(external.JPEG) != 0 {
			return external, nil
		}
	}

	if nativeErr != nil {
		return fileThumbnailData{}, nativeErr
	}
	return fileThumbnailData{}, errors.New("macOS did not return a thumbnail")
}

func (darwinQuickLookThumbnailProvider) FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	if err := ctx.Err(); err != nil {
		return fileThumbnailData{}, err
	}
	if request.Path == "" {
		return fileThumbnailData{}, errors.New("thumbnail request path is empty")
	}

	cpath := C.CString(request.Path)
	defer C.free(unsafe.Pointer(cpath))

	token := nextDarwinThumbnailRequestToken.Add(1)
	type nativeResult struct {
		data fileThumbnailData
		err  error
	}
	result := make(chan nativeResult, 1)
	go func() {
		var representation C.int
		var width C.int
		var height C.int
		var encodedLength C.size_t
		encoded := C.rizekThumbnailJPEGBytesForPath(cpath, C.ulonglong(token), &encodedLength, &representation, &width, &height)
		if encoded == nil {
			result <- nativeResult{err: errors.New("macOS did not return a thumbnail")}
			return
		}
		defer C.free(unsafe.Pointer(encoded))
		if encodedLength == 0 || uint64(encodedLength) > thumbnailEncodedMaxBytes {
			result <- nativeResult{err: errors.New("macOS returned an invalid thumbnail size")}
			return
		}
		jpegData := C.GoBytes(unsafe.Pointer(encoded), C.int(encodedLength))
		if err := validateThumbnailJPEG(jpegData); err != nil {
			result <- nativeResult{err: err}
			return
		}
		result <- nativeResult{data: fileThumbnailData{JPEG: jpegData, Representation: thumbnailRepresentationFromNative(int(representation)), Width: int(width), Height: int(height)}}
	}()

	select {
	case native := <-result:
		return native.data, native.err
	case <-ctx.Done():
		C.rizekCancelThumbnailRequest(C.ulonglong(token))
		<-result
		C.rizekForgetThumbnailRequest(C.ulonglong(token))
		return fileThumbnailData{}, ctx.Err()
	}
}

func thumbnailRepresentationFromNative(value int) string {
	switch value {
	case 1:
		return fileThumbnailRepresentationLowQuality
	case 2:
		return fileThumbnailRepresentationThumbnail
	default:
		return fileThumbnailRepresentationThumbnail
	}
}
