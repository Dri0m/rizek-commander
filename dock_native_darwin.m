#import <AppKit/AppKit.h>
#import "dock_native_darwin.h"

static NSColor *dockColor(unsigned rgb) {
    return [NSColor colorWithSRGBRed:((rgb>>16)&255)/255.0 green:((rgb>>8)&255)/255.0 blue:(rgb&255)/255.0 alpha:1];
}
static void dockRounded(NSRect rect, CGFloat radius, NSColor *fill, NSColor *stroke, CGFloat width) {
    NSBezierPath *p=[NSBezierPath bezierPathWithRoundedRect:rect xRadius:radius yRadius:radius];
    [fill setFill]; [p fill]; if(stroke){[stroke setStroke];[p setLineWidth:width];[p stroke];}
}
static NSBezierPath *dockOctagon(CGFloat inset) {
    NSPoint points[]={{48,0},{56,0},{63,7},{63,15},{56,22},{48,22},{41,15},{41,7}};
    NSBezierPath *p=[NSBezierPath bezierPath];
    for(int i=0;i<8;i++) { NSPoint v=points[i]; v.x=52+(v.x-52)*(1-inset/11);v.y=11+(v.y-11)*(1-inset/11); if(i==0)[p moveToPoint:v];else[p lineToPoint:v]; }
    [p closePath];return p;
}

@interface RizekDockView : NSView {
@public NSImage *art; NSDictionary *model; NSTimer *timer; NSTimeInterval animationStart;
}
- (void)setModel:(NSDictionary *)value;
- (void)stop;
@end
@implementation RizekDockView
- (BOOL)isFlipped {return YES;}
- (void)dealloc { [self stop];[art release];[model release];[super dealloc]; }
- (void)stop { [timer invalidate];[timer release];timer=nil; }
- (void)tick:(NSTimer *)sender { [[NSApp dockTile] display]; }
- (void)setModel:(NSDictionary *)value {
    [model release];model=[value copy];
    BOOL busy=[model[@"bar"] isEqual:@"busy"];
    BOOL motion=![[NSWorkspace sharedWorkspace] accessibilityDisplayShouldReduceMotion];
    if(busy && motion && !timer){animationStart=[NSDate timeIntervalSinceReferenceDate]; timer=[[NSTimer timerWithTimeInterval:.1 target:self selector:@selector(tick:) userInfo:nil repeats:YES] retain]; [[NSRunLoop mainRunLoop] addTimer:timer forMode:NSRunLoopCommonModes];}
    if(!busy || !motion)[self stop];
    [[NSApp dockTile] display];
}
- (void)drawRect:(NSRect)dirty {
    [NSGraphicsContext saveGraphicsState];
    [[NSColor clearColor] setFill];NSRectFillUsingOperation(self.bounds,NSCompositingOperationCopy);
    NSAffineTransform *t=[NSAffineTransform transform];[t scaleXBy:self.bounds.size.width/64 yBy:self.bounds.size.height/64];[t concat];
    [art drawInRect:NSMakeRect(0,0,64,64) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1 respectFlipped:YES hints:nil];
    NSString *bar=model[@"bar"], *marker=model[@"marker"];
    if([bar isEqual:@"busy"] || [bar isEqual:@"progress"]){
        dockRounded(NSMakeRect(7,50,50,9),4.5,[NSColor whiteColor],dockColor(0x8a8a8a),1.2);
        double x=9,width=46*fmax(0,fmin(.99,[model[@"fraction"] doubleValue]));
        if([bar isEqual:@"busy"]){ width=17;x=23;if(timer && ![[NSWorkspace sharedWorkspace] accessibilityDisplayShouldReduceMotion])x+=12*sin(([NSDate timeIntervalSinceReferenceDate]-animationStart)*M_PI/1.8); }
        if(width>0)dockRounded(NSMakeRect(x,52,width,5),2.5,dockColor([model[@"neutral"] boolValue]?0x8a8a8a:0x1d63a8),nil,0);
    }
    if(marker.length){
        unsigned ink=0x555555,face=0xe8e8e8;
        NSString *glyph=@"";
        if([marker isEqual:@"count"]){ink=0x174f85;face=0xb8d9f0;glyph=model[@"badge"]?:@"";}
        if([marker isEqual:@"decision"] || [marker isEqual:@"warning"]){ink=0x9a6b16;face=0xf7e4b0;glyph=[marker isEqual:@"decision"]?@"?":@"!";}
        if([marker isEqual:@"failure"]){ink=0x9b2020;face=0xf3caca;glyph=@"!";}
        if([marker isEqual:@"success"]){ink=0x2d7d44;face=0xcfe8d4;}
        if([marker isEqual:@"failure"]){NSBezierPath *p=dockOctagon(0);[[NSColor whiteColor]setFill];[p fill];p=dockOctagon(1.5);[dockColor(face)setFill];[p fill];[dockColor(ink)setStroke];[p setLineWidth:1.2];[p stroke];}
        else {dockRounded(NSMakeRect(41.3,.3,21.4,21.4),10.7,[NSColor whiteColor],nil,0);dockRounded(NSMakeRect(42.5,1.5,19,19),9.5,dockColor(face),dockColor(ink),1.2);}
        [dockColor(ink)setStroke]; NSBezierPath *p=[NSBezierPath bezierPath];[p setLineWidth:2.7];[p setLineCapStyle:NSLineCapStyleRound];[p setLineJoinStyle:NSLineJoinStyleRound];
        if([marker isEqual:@"pause"]){[p moveToPoint:NSMakePoint(49,7)];[p lineToPoint:NSMakePoint(49,15)];[p moveToPoint:NSMakePoint(55,7)];[p lineToPoint:NSMakePoint(55,15)];[p stroke];}
        if([marker isEqual:@"stop"])dockRounded(NSMakeRect(48,7,8,8),.7,dockColor(ink),nil,0);
        if([marker isEqual:@"success"]){[p moveToPoint:NSMakePoint(47,11)];[p lineToPoint:NSMakePoint(50.5,14.5)];[p lineToPoint:NSMakePoint(57,7.5)];[p stroke];}
        if(glyph.length){NSMutableParagraphStyle *style=[[[NSMutableParagraphStyle alloc]init]autorelease];style.alignment=NSTextAlignmentCenter;[glyph drawInRect:NSMakeRect(42,1,20,21) withAttributes:@{NSFontAttributeName:[NSFont boldSystemFontOfSize:glyph.length>1?11:15],NSForegroundColorAttributeName:dockColor(ink),NSParagraphStyleAttributeName:style}];}
    }
    [NSGraphicsContext restoreGraphicsState];
}
@end

static RizekDockView *dockView=nil;
static NSView *previousDockView=nil;
static id activeObserver=nil,motionObserver=nil;
static NSInteger attentionRequest=0;
static BOOL hasAttention=NO;
static void cancelAttention(void){if(hasAttention)[NSApp cancelUserAttentionRequest:attentionRequest];hasAttention=NO;}
void rizekDockInstall(const void *bytes,size_t length){
    NSData *data=[[NSData alloc]initWithBytes:bytes length:length];
    dispatch_async(dispatch_get_main_queue(), ^{
        if(dockView){[data release];return;}
        dockView=[[RizekDockView alloc]initWithFrame:NSMakeRect(0,0,128,128)];
        dockView->art=[[NSImage alloc]initWithData:data];[data release];
        dockView.autoresizingMask=NSViewWidthSizable|NSViewHeightSizable;
        previousDockView=[NSApp.dockTile.contentView retain];NSApp.dockTile.contentView=dockView;
        activeObserver=[[[NSNotificationCenter defaultCenter]addObserverForName:NSApplicationDidBecomeActiveNotification object:nil queue:[NSOperationQueue mainQueue] usingBlock:^(NSNotification *n){cancelAttention();}]retain];
        motionObserver=[[[[NSWorkspace sharedWorkspace]notificationCenter]addObserverForName:NSWorkspaceAccessibilityDisplayOptionsDidChangeNotification object:nil queue:[NSOperationQueue mainQueue] usingBlock:^(NSNotification *n){if(dockView){NSDictionary *m=[[dockView->model copy]autorelease];[dockView setModel:m];}}]retain];
        [NSApp.dockTile display];
    });
}
void rizekDockUpdate(const char *json){
    NSString *text=[[NSString alloc]initWithUTF8String:json];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSDictionary *m=[NSJSONSerialization JSONObjectWithData:[text dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];[text release];
        if(!dockView || ![m isKindOfClass:[NSDictionary class]])return;
        [dockView setModel:m];
        NSString *label=[NSString stringWithFormat:@"Řízek Commander. %@. %@",m[@"summary"]?:@"",m[@"detail"]?:@""];
        [dockView setAccessibilityLabel:label];
        if(![m[@"marker"] isEqual:@"decision"])cancelAttention();
        if([m[@"attention"] boolValue] && !NSApp.active){cancelAttention();attentionRequest=[NSApp requestUserAttention:NSInformationalRequest];hasAttention=YES;}
    });
}
void rizekDockUninstall(void){dispatch_async(dispatch_get_main_queue(), ^{
    cancelAttention();
    if(activeObserver){[[NSNotificationCenter defaultCenter]removeObserver:activeObserver];[activeObserver release];activeObserver=nil;}
    if(motionObserver){[[[NSWorkspace sharedWorkspace]notificationCenter]removeObserver:motionObserver];[motionObserver release];motionObserver=nil;}
    [dockView stop];NSApp.dockTile.contentView=previousDockView;[previousDockView release];previousDockView=nil;
    [dockView release];dockView=nil;[NSApp.dockTile display];
});}

int rizekDockRenderFixture(const void *bytes,size_t length,const char *json,const char *path){
    @autoreleasepool {
        [NSApplication sharedApplication];
        RizekDockView *v=[[RizekDockView alloc]initWithFrame:NSMakeRect(0,0,128,128)];
        v->art=[[NSImage alloc]initWithData:[NSData dataWithBytes:bytes length:length]];
        v->model=[[NSJSONSerialization JSONObjectWithData:[[NSString stringWithUTF8String:json]dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil]retain];
        NSBitmapImageRep *rep=[v bitmapImageRepForCachingDisplayInRect:v.bounds];[v cacheDisplayInRect:v.bounds toBitmapImageRep:rep];
        NSData *png=[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        BOOL ok=[png writeToFile:[NSString stringWithUTF8String:path] atomically:YES];[v release];return ok;
    }
}
