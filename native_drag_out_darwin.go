//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework WebKit
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>

@interface RizekNativeDragOutSource : NSObject <NSDraggingSource>
@end

static void rizekDispatchNativeDragOutEvent(NSString *eventName);
static void rizekCompleteNativeDrag(NSPoint screenPoint, NSDragOperation operation);
static void rizekUpdateNativeDragCancelAnimation(NSDraggingSession *session, NSPoint screenPoint);
static void rizekClearNativeDragWebView(void);

@implementation RizekNativeDragOutSource
- (NSDragOperation)draggingSession:(NSDraggingSession *)session sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
	return NSDragOperationCopy;
}

- (BOOL)ignoreModifierKeysForDraggingSession:(NSDraggingSession *)session {
	return YES;
}

- (void)draggingSession:(NSDraggingSession *)session movedToPoint:(NSPoint)screenPoint {
	rizekUpdateNativeDragCancelAnimation(session, screenPoint);
}

- (void)draggingSession:(NSDraggingSession *)session endedAtPoint:(NSPoint)screenPoint operation:(NSDragOperation)operation {
	rizekUpdateNativeDragCancelAnimation(session, screenPoint);
	rizekCompleteNativeDrag(screenPoint, operation);
}
@end

static NSArray<NSDictionary *> *rizekPendingNativeDragItems = nil;
static NSTimeInterval rizekPendingNativeDragDeadline = 0;
static NSEvent *rizekNativeDragMouseDownEvent = nil;
static uint64_t rizekNativeDragGestureGeneration = 0;
static id rizekNativeDragMonitor = nil;
static RizekNativeDragOutSource *rizekNativeDragSource = nil;
static WKWebView *rizekNativeDragWebView = nil;
static const CGFloat rizekNativeDragIntentThreshold = 8.0;

static void rizekSetError(char **errorOut, NSString *message) {
	if (errorOut == NULL || message == nil) {
		return;
	}
	const char *utf8 = [message UTF8String];
	if (utf8 == NULL) {
		return;
	}
	*errorOut = strdup(utf8);
}

static void rizekRunOnMainSync(void (^block)(void)) {
	if ([NSThread isMainThread]) {
		block();
		return;
	}
	dispatch_sync(dispatch_get_main_queue(), block);
}

static void rizekClearPendingNativeDrag(void) {
	[rizekPendingNativeDragItems release];
	rizekPendingNativeDragItems = nil;
	rizekPendingNativeDragDeadline = 0;
}

static void rizekClearNativeDragMouseDownEvent(void) {
	[rizekNativeDragMouseDownEvent release];
	rizekNativeDragMouseDownEvent = nil;
}

static void rizekClearNativeDragGesture(void) {
	rizekClearPendingNativeDrag();
	rizekClearNativeDragMouseDownEvent();
}

int rizekNativeDragMovementExceedsThreshold(double startX, double startY, double currentX, double currentY) {
	double deltaX = currentX - startX;
	double deltaY = currentY - startY;
	double thresholdSquared = rizekNativeDragIntentThreshold * rizekNativeDragIntentThreshold;
	return (deltaX * deltaX) + (deltaY * deltaY) >= thresholdSquared;
}

int rizekNativeDragShouldAnimateCancel(double pointX, double pointY, double frameX, double frameY, double frameWidth, double frameHeight) {
	return !NSPointInRect(NSMakePoint(pointX, pointY), NSMakeRect(frameX, frameY, frameWidth, frameHeight));
}

uint64_t rizekBeginNativeFileDragOutPreparation(void) {
	__block uint64_t generation = 0;
	rizekRunOnMainSync(^{
		generation = rizekNativeDragGestureGeneration;
		rizekClearPendingNativeDrag();
		rizekClearNativeDragWebView();
	});
	return generation;
}

void rizekClearNativeFileDragOutForGeneration(uint64_t expectedGestureGeneration) {
	rizekRunOnMainSync(^{
		if (expectedGestureGeneration != rizekNativeDragGestureGeneration) {
			return;
		}
		rizekClearPendingNativeDrag();
		rizekClearNativeDragWebView();
	});
}

static void rizekClearNativeDragWebView(void) {
	[rizekNativeDragWebView release];
	rizekNativeDragWebView = nil;
}

static void rizekSetNativeDragWebView(NSView *view) {
	rizekClearNativeDragWebView();
	if ([view isKindOfClass:[WKWebView class]]) {
		rizekNativeDragWebView = [(WKWebView *)view retain];
	}
}

static void rizekDispatchNativeDragOutEvent(NSString *eventName) {
	if (rizekNativeDragWebView == nil || eventName == nil) {
		return;
	}
	NSString *script = [NSString stringWithFormat:@"window.dispatchEvent(new CustomEvent('%@'))", eventName];
	[rizekNativeDragWebView evaluateJavaScript:script completionHandler:nil];
	if ([eventName isEqualToString:@"rizek:native-drag-out-ended"]) {
		rizekClearNativeDragWebView();
	}
}

static void rizekCompleteNativeDrag(NSPoint screenPoint, NSDragOperation operation) {
	WKWebView *webView = rizekNativeDragWebView;
	NSWindow *sourceWindow = [webView window];
	if (
		operation == NSDragOperationNone &&
		sourceWindow != nil &&
		[NSApp isActive] &&
		NSPointInRect(screenPoint, [sourceWindow frame]) &&
		![sourceWindow isKeyWindow]
	) {
		[sourceWindow makeKeyWindow];
	}
	rizekDispatchNativeDragOutEvent(@"rizek:native-drag-out-ended");
}

static void rizekUpdateNativeDragCancelAnimation(NSDraggingSession *session, NSPoint screenPoint) {
	NSWindow *sourceWindow = [rizekNativeDragWebView window];
	if (session == nil || sourceWindow == nil) {
		return;
	}
	NSRect frame = [sourceWindow frame];
	[session setAnimatesToStartingPositionsOnCancelOrFail:rizekNativeDragShouldAnimateCancel(
		screenPoint.x,
		screenPoint.y,
		frame.origin.x,
		frame.origin.y,
		frame.size.width,
		frame.size.height
	)];
}

static NSView *rizekFindWKWebView(NSView *view) {
	if (view == nil) {
		return nil;
	}
	if ([view isKindOfClass:[WKWebView class]]) {
		return view;
	}
	for (NSView *subview in [view subviews]) {
		NSView *match = rizekFindWKWebView(subview);
		if (match != nil) {
			return match;
		}
	}
	return nil;
}

static NSEvent *rizekStartNativeDragIfPending(NSEvent *event) {
	if (event == nil) {
		return event;
	}
	if ([event type] == NSEventTypeLeftMouseDown) {
		rizekClearNativeDragGesture();
		rizekNativeDragGestureGeneration++;
		NSWindow *window = [event window];
		if (window != nil && window == [NSApp mainWindow]) {
			rizekNativeDragMouseDownEvent = [event retain];
		}
		return event;
	}
	if ([event type] == NSEventTypeLeftMouseUp) {
		rizekClearNativeDragGesture();
		return event;
	}
	if ([event type] != NSEventTypeLeftMouseDragged) {
		return event;
	}
	if (rizekPendingNativeDragItems == nil || [rizekPendingNativeDragItems count] == 0 || rizekNativeDragMouseDownEvent == nil) {
		return event;
	}
	if ([NSDate timeIntervalSinceReferenceDate] > rizekPendingNativeDragDeadline) {
		rizekClearNativeDragGesture();
		return event;
	}

	NSWindow *window = [event window];
	if (window == nil || window != [NSApp mainWindow] || window != [rizekNativeDragMouseDownEvent window]) {
		rizekClearNativeDragGesture();
		return event;
	}
	NSPoint startLocation = [rizekNativeDragMouseDownEvent locationInWindow];
	NSPoint currentLocation = [event locationInWindow];
	if (!rizekNativeDragMovementExceedsThreshold(startLocation.x, startLocation.y, currentLocation.x, currentLocation.y)) {
		return event;
	}

	// Wails v2 currently hosts the frontend in a WKWebView inside the main
	// window content view. Keep this lookup isolated so Wails hierarchy changes
	// only affect this Darwin shim. Require the WKWebView so drag start/end
	// lifecycle events can be delivered reliably back to the frontend.
	NSView *dragView = rizekFindWKWebView([window contentView]);
	if (dragView == nil) {
		rizekClearNativeDragGesture();
		rizekClearNativeDragWebView();
		return event;
	}

	NSArray<NSDictionary *> *pendingItems = [rizekPendingNativeDragItems retain];
	NSEvent *mouseDownEvent = [rizekNativeDragMouseDownEvent retain];
	rizekClearNativeDragGesture();

	NSMutableArray<NSDraggingItem *> *draggingItems = [NSMutableArray arrayWithCapacity:[pendingItems count]];
	NSPoint location = [dragView convertPoint:[mouseDownEvent locationInWindow] fromView:nil];
	CGFloat iconSize = 32.0;
	NSUInteger index = 0;
	for (NSDictionary *item in pendingItems) {
		NSString *path = [item objectForKey:@"path"];
		NSNumber *isDir = [item objectForKey:@"isDir"];
		if (![path isKindOfClass:[NSString class]] || ![isDir isKindOfClass:[NSNumber class]]) {
			continue;
		}

		NSURL *url = [NSURL fileURLWithPath:path isDirectory:[isDir boolValue]];
		if (url == nil) {
			continue;
		}

		NSDraggingItem *draggingItem = [[NSDraggingItem alloc] initWithPasteboardWriter:url];
		NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:path];
		NSRect frame = NSMakeRect(
			location.x - (iconSize / 2.0) + (CGFloat)(index * 3),
			location.y - (iconSize / 2.0) - (CGFloat)(index * 3),
			iconSize,
			iconSize
		);
		[draggingItem setDraggingFrame:frame contents:icon];
		[draggingItems addObject:draggingItem];
		[draggingItem release];
		index++;
	}
	[pendingItems release];

	if ([draggingItems count] == 0) {
		[mouseDownEvent release];
		rizekClearNativeDragWebView();
		return event;
	}
	if (rizekNativeDragSource == nil) {
		rizekNativeDragSource = [RizekNativeDragOutSource new];
	}
	rizekSetNativeDragWebView(dragView);
	// AppKit requires the originating mouse-down event here. Passing the first
	// dragged event starts the tracking loop in the wrong phase and can leave
	// WKWebView consuming the next click after a cancelled in-app drop.
	NSDraggingSession *session = [dragView beginDraggingSessionWithItems:draggingItems event:mouseDownEvent source:rizekNativeDragSource];
	[mouseDownEvent release];
	if (session == nil) {
		rizekClearNativeDragWebView();
		return event;
	}
	// Cancel immediately while the pointer is over Rizek so AppKit's slide-back
	// tracking cannot consume the next file-table click. Movement callbacks turn
	// the standard animation back on for failed drops outside the source window.
	rizekUpdateNativeDragCancelAnimation(session, [window convertPointToScreen:[event locationInWindow]]);
	rizekDispatchNativeDragOutEvent(@"rizek:native-drag-out-started");
	return nil;
}

int rizekInstallNativeDragOutMonitor(char **errorOut) {
	__block int ok = 1;
	rizekRunOnMainSync(^{
		@autoreleasepool {
			if (rizekNativeDragMonitor != nil) {
				return;
			}
			rizekNativeDragSource = [RizekNativeDragOutSource new];
			rizekNativeDragMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:(NSEventMaskLeftMouseDown | NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp) handler:^NSEvent *(NSEvent *event) {
				@autoreleasepool {
					return rizekStartNativeDragIfPending(event);
				}
			}];
			if (rizekNativeDragMonitor == nil) {
				[rizekNativeDragSource release];
				rizekNativeDragSource = nil;
				ok = 0;
				rizekSetError(errorOut, @"native drag-out monitor could not be installed");
				return;
			}
			[rizekNativeDragMonitor retain];
		}
	});
	return ok;
}

void rizekUninstallNativeDragOutMonitor(void) {
	rizekRunOnMainSync(^{
		@autoreleasepool {
			rizekClearNativeDragGesture();
			rizekClearNativeDragWebView();
			if (rizekNativeDragMonitor != nil) {
				[NSEvent removeMonitor:rizekNativeDragMonitor];
				[rizekNativeDragMonitor release];
				rizekNativeDragMonitor = nil;
			}
			[rizekNativeDragSource release];
			rizekNativeDragSource = nil;
		}
	});
}

void rizekClearNativeFileDragOut(void) {
	rizekRunOnMainSync(^{
		@autoreleasepool {
			rizekClearPendingNativeDrag();
			rizekClearNativeDragWebView();
		}
	});
}

int rizekPrepareNativeFileDragOut(const char *json, uint64_t expectedGestureGeneration, char **errorOut) {
	if (json == NULL) {
		rizekClearNativeFileDragOut();
		rizekSetError(errorOut, @"native drag-out payload is empty");
		return 0;
	}

	__block int ok = 1;
	__block NSString *errorMessage = nil;
	rizekRunOnMainSync(^{
		@autoreleasepool {
			if (expectedGestureGeneration != rizekNativeDragGestureGeneration) {
				ok = 0;
				errorMessage = [@"native drag-out gesture was superseded" retain];
				return;
			}
			rizekClearPendingNativeDrag();
			rizekClearNativeDragWebView();
			if (([NSEvent pressedMouseButtons] & 1) == 0) {
				ok = 0;
				errorMessage = [@"native drag-out mouse button is no longer pressed" retain];
				return;
			}
			if (rizekNativeDragMouseDownEvent == nil || [rizekNativeDragMouseDownEvent window] != [NSApp mainWindow]) {
				ok = 0;
				errorMessage = [@"native drag-out mouse-down event is unavailable" retain];
				return;
			}

			NSData *data = [NSData dataWithBytes:json length:strlen(json)];
			NSError *error = nil;
			id parsed = [NSJSONSerialization JSONObjectWithData:data options:0 error:&error];
			if (![parsed isKindOfClass:[NSArray class]]) {
				ok = 0;
				errorMessage = [@"native drag-out payload is invalid" retain];
				return;
			}

			NSMutableArray<NSDictionary *> *items = [NSMutableArray arrayWithCapacity:[(NSArray *)parsed count]];
			for (id rawItem in (NSArray *)parsed) {
				if (![rawItem isKindOfClass:[NSDictionary class]]) {
					ok = 0;
					errorMessage = [@"native drag-out payload contains an invalid item" retain];
					return;
				}
				NSString *path = [(NSDictionary *)rawItem objectForKey:@"path"];
				NSNumber *isDir = [(NSDictionary *)rawItem objectForKey:@"isDir"];
				if (![path isKindOfClass:[NSString class]] || ![isDir isKindOfClass:[NSNumber class]] || [path length] == 0) {
					ok = 0;
					errorMessage = [@"native drag-out payload contains an invalid path" retain];
					return;
				}
				[items addObject:@{@"path": path, @"isDir": isDir}];
			}
			if ([items count] == 0) {
				ok = 0;
				errorMessage = [@"native drag-out payload is empty" retain];
				return;
			}

			rizekPendingNativeDragItems = [items copy];
			rizekPendingNativeDragDeadline = [NSDate timeIntervalSinceReferenceDate] + 2.0;
		}
	});

	if (!ok) {
		if (errorMessage != nil) {
			rizekSetError(errorOut, errorMessage);
			[errorMessage release];
		}
		return 0;
	}
	return 1;
}

void rizekFreeCString(char *value) {
	if (value != NULL) {
		free(value);
	}
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"unsafe"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func nativeDragOutPlatformSupported() bool {
	return true
}

func installNativeDragOutMonitor() error {
	var cErr *C.char
	if C.rizekInstallNativeDragOutMonitor(&cErr) != 0 {
		return nil
	}
	defer C.rizekFreeCString(cErr)
	if cErr == nil {
		return errors.New("native drag-out monitor could not be installed")
	}
	return errors.New(C.GoString(cErr))
}

func uninstallNativeDragOutMonitor() {
	C.rizekUninstallNativeDragOutMonitor()
}

func clearNativeFileDragOut() {
	C.rizekClearNativeFileDragOut()
}

func nativeDragMovementExceedsThreshold(startX, startY, currentX, currentY float64) bool {
	return C.rizekNativeDragMovementExceedsThreshold(
		C.double(startX),
		C.double(startY),
		C.double(currentX),
		C.double(currentY),
	) != 0
}

func nativeDragShouldAnimateCancel(pointX, pointY, frameX, frameY, frameWidth, frameHeight float64) bool {
	return C.rizekNativeDragShouldAnimateCancel(
		C.double(pointX),
		C.double(pointY),
		C.double(frameX),
		C.double(frameY),
		C.double(frameWidth),
		C.double(frameHeight),
	) != 0
}

func beginNativeFileDragOutPreparation() uint64 {
	return uint64(C.rizekBeginNativeFileDragOutPreparation())
}

func clearNativeFileDragOutForGeneration(gestureGeneration uint64) {
	C.rizekClearNativeFileDragOutForGeneration(C.uint64_t(gestureGeneration))
}

func prepareNativeFileDragOut(items []fsbrowser.NativeDragOutItem, gestureGeneration uint64) error {
	payload, err := json.Marshal(items)
	if err != nil {
		return err
	}
	cPayload := C.CString(string(payload))
	defer C.free(unsafe.Pointer(cPayload))

	var cErr *C.char
	if C.rizekPrepareNativeFileDragOut(cPayload, C.uint64_t(gestureGeneration), &cErr) != 0 {
		return nil
	}
	defer C.rizekFreeCString(cErr)
	if cErr == nil {
		return errors.New("native drag-out payload could not be prepared")
	}
	return errors.New(C.GoString(cErr))
}
