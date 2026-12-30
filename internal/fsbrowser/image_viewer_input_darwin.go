//go:build darwin

package fsbrowser

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit -framework WebKit
#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

static id rizekImageInputMonitor;
static WKWebView *rizekImageWebView(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
    for (NSView *child in view.subviews) {
        WKWebView *found = rizekImageWebView(child);
        if (found) return found;
    }
    return nil;
}
static void rizekSetImageInput(int enabled) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (rizekImageInputMonitor) {
            [NSEvent removeMonitor:rizekImageInputMonitor];
            rizekImageInputMonitor = nil;
        }
        if (!enabled) return;
        rizekImageInputMonitor = [NSEvent addLocalMonitorForEventsMatchingMask:(NSEventMaskScrollWheel | NSEventMaskMagnify) handler:^NSEvent *(NSEvent *event) {
            WKWebView *web = rizekImageWebView(event.window.contentView);
            if (!web) return event;
            NSPoint point = [web convertPoint:event.locationInWindow fromView:nil];
            double x = point.x;
            double y = web.isFlipped ? point.y : web.bounds.size.height - point.y;
            BOOL magnify = event.type == NSEventTypeMagnify;
            NSString *kind = magnify ? @"zoom" : (event.hasPreciseScrollingDeltas ? @"pan" : @"wheel");
            double dx = magnify ? 0 : event.scrollingDeltaX;
            double dy = magnify ? 0 : event.scrollingDeltaY;
            double scale = magnify ? 1 + event.magnification : 1;
            NSString *script = [NSString stringWithFormat:
                @"(()=>{const x=%.9g,y=%.9g;const target=document.elementFromPoint(x,y);if(target?.closest('.image-viewer-controls'))return;const e=target?.closest('[data-image-viewer]');if(e)e.dispatchEvent(new CustomEvent('rizek:image-input',{detail:{x,y,dx:%.9g,dy:%.9g,scale:%.9g,kind:'%@'}}));})()", x,y,dx,dy,scale,kind];
            [web evaluateJavaScript:script completionHandler:nil];
            // The viewer's DOM handlers suppress default scrolling/zoom only
            // inside that surface. Other panels and floating dialogs retain it.
            return event;
        }];
    });
}
*/
import "C"

func SetImageViewerNativeInput(enabled bool) bool {
	value := 0
	if enabled {
		value = 1
	}
	C.rizekSetImageInput(C.int(value))
	return true
}
