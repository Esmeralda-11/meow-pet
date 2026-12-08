//go:build darwin

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <CoreGraphics/CoreGraphics.h>
#include <stdint.h>

extern void goDarwinOnReady(void);
extern void goDarwinOnSync(void);
extern void goDarwinOnResetPos(void);
extern void goDarwinOnTick(void);
extern int  goDarwinHitOpaque(double px, double py);
extern void goDarwinPointerEvent(int kind, double px, double py);
extern void goDarwinMenuAction(char *action);
extern void goDarwinApprovalResult(char *reqID, int allow);

static CGFloat meowPrimaryScreenHeight(void) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    return screens.count == 0 ? 900.0 : screens[0].frame.size.height;
}

static void meowCocoaPointToTopDown(NSPoint pt, double *outX, double *outY) {
    CGFloat ph = meowPrimaryScreenHeight();
    *outX = (double)pt.x;
    *outY = (double)(ph - pt.y);
}

static NSRect meowTopDownToCocoaRect(double x, double y, double w, double h) {
    CGFloat ph = meowPrimaryScreenHeight();
    return NSMakeRect((CGFloat)x, ph - (CGFloat)y - (CGFloat)h, (CGFloat)w, (CGFloat)h);
}

@interface MeowOverlayPanel : NSPanel
@end
@implementation MeowOverlayPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface MeowCanvasView : NSView
@property (nonatomic, strong) CALayer *spriteLayer;
@property (nonatomic, strong) NSTextField *speechField;
@property (nonatomic, strong) NSTextField *badgeField;
@property (nonatomic, strong) NSTextField *telemetryField;
@end

@implementation MeowCanvasView

- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (self) {
        self.wantsLayer = YES;
        self.layer.backgroundColor = [[NSColor clearColor] CGColor];
        _spriteLayer = [CALayer layer];
        _spriteLayer.magnificationFilter = kCAFilterTrilinear;
        _spriteLayer.minificationFilter = kCAFilterTrilinear;
        _spriteLayer.actions = @{@"contents": [NSNull null], @"bounds": [NSNull null], @"position": [NSNull null], @"frame": [NSNull null]};
        [self.layer addSublayer:_spriteLayer];

        _speechField = [self buildPillLabelWithFontSize:12.5 dark:NO];
        _badgeField = [self buildPillLabelWithFontSize:11.0 dark:YES];
        _telemetryField = [self buildPillLabelWithFontSize:10.5 dark:YES];
        [self addSubview:_speechField];
        [self addSubview:_badgeField];
        [self addSubview:_telemetryField];
    }
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (NSTextField *)buildPillLabelWithFontSize:(CGFloat)sz dark:(BOOL)dark {
    NSTextField *tf = [NSTextField labelWithString:@""];
    tf.font = [NSFont systemFontOfSize:sz weight:NSFontWeightSemibold];
    tf.alignment = NSTextAlignmentCenter;
    tf.wantsLayer = YES;
    tf.layer.cornerRadius = 10.0;
    tf.layer.masksToBounds = YES;
    if (dark) {
        tf.textColor = [NSColor colorWithCalibratedRed:0.96 green:0.97 blue:0.99 alpha:1.0];
        tf.layer.backgroundColor = [[NSColor colorWithCalibratedRed:0.08 green:0.10 blue:0.13 alpha:0.86] CGColor];
    } else {
        tf.textColor = [NSColor colorWithCalibratedRed:0.10 green:0.11 blue:0.14 alpha:1.0];
        tf.layer.backgroundColor = [[NSColor colorWithCalibratedRed:0.97 green:0.98 blue:0.99 alpha:0.94] CGColor];
    }
    tf.hidden = YES;
    return tf;
}

- (void)layout {
    [super layout];
    _spriteLayer.frame = self.bounds;
}

- (NSView *)hitTest:(NSPoint)point {
    if (!self.window) return nil;
    NSPoint winPt = [self convertPoint:point toView:nil];
    NSRect scrRect = [self.window convertRectToScreen:NSMakeRect(winPt.x, winPt.y, 0, 0)];
    double px = 0, py = 0;
    meowCocoaPointToTopDown(scrRect.origin, &px, &py);
    return (goDarwinHitOpaque(px, py) != 0) ? self : nil;
}

- (void)forwardMouse:(NSEvent *)event kind:(int)kind {
    double px = 0, py = 0;
    NSRect r = [self.window convertRectToScreen:NSMakeRect(event.locationInWindow.x, event.locationInWindow.y, 0, 0)];
    meowCocoaPointToTopDown(r.origin, &px, &py);
    goDarwinPointerEvent(kind, px, py);
}

- (void)mouseDown:(NSEvent *)event    { [self forwardMouse:event kind:1]; }
- (void)mouseDragged:(NSEvent *)event { [self forwardMouse:event kind:2]; }
- (void)mouseUp:(NSEvent *)event      { [self forwardMouse:event kind:3]; }
- (void)rightMouseUp:(NSEvent *)event { [self forwardMouse:event kind:4]; }

@end

@interface MeowAppControllerObjC : NSObject <NSApplicationDelegate>
@property (nonatomic, strong) MeowOverlayPanel *panel;
@property (nonatomic, strong) MeowCanvasView *canvasView;
@property (nonatomic, strong) NSStatusItem *statusItem;
@property (nonatomic, strong) NSTimer *tickTimer;
@property (nonatomic, strong) id globalMoveMonitor;
@property (nonatomic, assign) BOOL clickLocked;
@end

static MeowAppControllerObjC *gMeowHost = nil;

@implementation MeowAppControllerObjC

- (void)setupWithIconData:(NSData *)iconData {
    (void)iconData;
    NSWindowStyleMask mask = NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel;
    _panel = [[MeowOverlayPanel alloc] initWithContentRect:NSMakeRect(100, 100, 256, 256)
                                                 styleMask:mask
                                                   backing:NSBackingStoreBuffered
                                                     defer:NO];
    _panel.opaque = NO;
    _panel.backgroundColor = [NSColor clearColor];
    _panel.hasShadow = NO;
    _panel.level = NSFloatingWindowLevel;
    _panel.hidesOnDeactivate = NO;
    _panel.releasedWhenClosed = NO;
    _panel.acceptsMouseMovedEvents = YES;
    _panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                NSWindowCollectionBehaviorStationary |
                                NSWindowCollectionBehaviorFullScreenAuxiliary |
                                NSWindowCollectionBehaviorIgnoresCycle;

    _canvasView = [[MeowCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 256, 256)];
    _panel.contentView = _canvasView;

    _statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    if (_statusItem.button) {
        _statusItem.button.imagePosition = NSImageOnly;
        _statusItem.button.imageScaling = NSImageScaleProportionallyDown;
        _statusItem.button.toolTip = @"喵宠 MeowPet";
        _statusItem.button.target = self;
        _statusItem.button.action = @selector(onStatusBarClicked:);
        [_statusItem.button sendActionOn:(NSEventMaskLeftMouseDown | NSEventMaskRightMouseUp)];
    }

    __weak typeof(self) weakSelf = self;
    _globalMoveMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskMouseMoved
                                                                handler:^(NSEvent *ev) { (void)ev; [weakSelf updateDynamicClickThrough]; }];
    [[NSNotificationCenter defaultCenter] addObserver:self
                                             selector:@selector(onScreenChanged:)
                                                 name:NSApplicationDidChangeScreenParametersNotification
                                               object:nil];
    [_panel orderFrontRegardless];
    goDarwinOnReady();
}

- (void)onScreenChanged:(NSNotification *)note { (void)note; goDarwinOnSync(); }
- (void)onStatusBarClicked:(id)sender          { (void)sender; goDarwinPointerEvent(5, 0, 0); }

- (void)applyTrayIconData:(NSData *)rgbaData width:(int)w height:(int)h tooltip:(NSString *)tip hidden:(BOOL)hidden {
    if (!_statusItem) return;
    _statusItem.visible = !hidden;
    if (!_statusItem.button) return;
    if (tip && tip.length > 0) {
        _statusItem.button.toolTip = tip;
    }
    if (rgbaData && w > 0 && h > 0 && (int)rgbaData.length >= w * h * 4) {
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                                                                        pixelsWide:w
                                                                        pixelsHigh:h
                                                                     bitsPerSample:8
                                                                   samplesPerPixel:4
                                                                          hasAlpha:YES
                                                                          isPlanar:NO
                                                                    colorSpaceName:NSCalibratedRGBColorSpace
                                                                      bitmapFormat:0
                                                                       bytesPerRow:(w * 4)
                                                                      bitsPerPixel:32];
        unsigned char *dst = [rep bitmapData];
        const uint8_t *src = (const uint8_t *)rgbaData.bytes;
        if (dst && src) {
            int count = w * h;
            for (int i = 0; i < count; i++) {
                uint32_t r = src[i * 4 + 0];
                uint32_t g = src[i * 4 + 1];
                uint32_t b = src[i * 4 + 2];
                uint32_t a = src[i * 4 + 3];
                dst[i * 4 + 0] = (unsigned char)((r * a + 127) / 255);
                dst[i * 4 + 1] = (unsigned char)((g * a + 127) / 255);
                dst[i * 4 + 2] = (unsigned char)((b * a + 127) / 255);
                dst[i * 4 + 3] = (unsigned char)a;
            }
            NSSize ptSize = NSMakeSize(22.0, 22.0);
            rep.size = ptSize;
            NSImage *img = [[NSImage alloc] initWithSize:ptSize];
            [img addRepresentation:rep];
            [img setTemplate:NO];
            _statusItem.button.title = @"";
            _statusItem.button.image = img;
            _statusItem.button.imagePosition = NSImageOnly;
            _statusItem.button.imageScaling = NSImageScaleProportionallyDown;
        }
    }
}

- (void)updateDynamicClickThrough {
    if (!_panel || !_panel.isVisible) return;
    if (_clickLocked) {
        if (!_panel.ignoresMouseEvents) _panel.ignoresMouseEvents = YES;
        return;
    }
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    BOOL shouldIgnore = (goDarwinHitOpaque(px, py) == 0);
    if (_panel.ignoresMouseEvents != shouldIgnore) {
        _panel.ignoresMouseEvents = shouldIgnore;
    }
}

- (void)setTimerIntervalMs:(int)ms {
    if (_tickTimer) {
        [_tickTimer invalidate];
        _tickTimer = nil;
    }
    if (ms <= 0) return;
    _tickTimer = [NSTimer timerWithTimeInterval:((double)ms / 1000.0)
                                         target:self
                                       selector:@selector(onTimerTick:)
                                       userInfo:nil
                                        repeats:YES];
    [[NSRunLoop mainRunLoop] addTimer:_tickTimer forMode:NSRunLoopCommonModes];
}

- (void)onTimerTick:(NSTimer *)t {
    [self updateDynamicClickThrough];
    goDarwinOnTick();
}

- (void)onMenuItemClicked:(NSMenuItem *)item {
    NSString *act = item.representedObject;
    if (!act || act.length == 0) return;
    const char *utf8 = [act UTF8String];
    if (utf8) {
        char *dup = strdup(utf8);
        goDarwinMenuAction(dup);
        free(dup);
    }
}

- (NSMenu *)buildMenuFromArray:(NSArray *)arr title:(NSString *)menuTitle {
    NSMenu *menu = [[NSMenu alloc] initWithTitle:(menuTitle ?: @"MeowPet")];
    menu.autoenablesItems = NO;
    for (NSDictionary *d in arr) {
        if (![d isKindOfClass:[NSDictionary class]]) continue;
        if ([d[@"sep"] boolValue]) {
            [menu addItem:[NSMenuItem separatorItem]];
            continue;
        }
        NSString *itemTitle = [d[@"title"] isKindOfClass:[NSString class]] ? d[@"title"] : @"";
        NSArray *subArr = [d[@"submenu"] isKindOfClass:[NSArray class]] ? d[@"submenu"] : nil;
        BOOL disabled = [d[@"disabled"] boolValue];
        NSString *actionStr = [d[@"action"] isKindOfClass:[NSString class]] ? d[@"action"] : @"";

        SEL sel = (!disabled && subArr == nil && actionStr.length > 0) ? @selector(onMenuItemClicked:) : NULL;
        NSMenuItem *mi = [[NSMenuItem alloc] initWithTitle:itemTitle action:sel keyEquivalent:@""];
        if (sel != NULL) {
            mi.target = self;
            mi.representedObject = actionStr;
        }
        mi.enabled = !disabled;
        if ([d[@"checked"] boolValue]) {
            mi.state = NSControlStateValueOn;
        }
        if (subArr != nil) {
            mi.submenu = [self buildMenuFromArray:subArr title:itemTitle];
        }
        [menu addItem:mi];
    }
    return menu;
}

- (void)showMenuFromJSON:(NSString *)jsonStr {
    [self showMenuFromJSON:jsonStr fromStatusItem:NO];
}

- (void)showMenuFromJSON:(NSString *)jsonStr fromStatusItem:(BOOL)fromStatusItem {
    NSData *data = [jsonStr dataUsingEncoding:NSUTF8StringEncoding];
    if (!data) return;
    NSArray *arr = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (![arr isKindOfClass:[NSArray class]]) return;

    NSMenu *menu = [self buildMenuFromArray:arr title:@"MeowPet"];
    if (fromStatusItem && _statusItem != nil && _statusItem.visible) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        [_statusItem popUpStatusItemMenu:menu];
#pragma clang diagnostic pop
    } else {
        [menu popUpMenuPositioningItem:nil atLocation:[NSEvent mouseLocation] inView:nil];
    }
}

- (CGFloat)placePill:(NSTextField *)tf text:(NSString *)txt headX:(CGFloat)hx curBottom:(CGFloat)curBottom minW:(CGFloat)minW maxW:(CGFloat)maxW h:(CGFloat)ph {
    if (txt.length == 0) {
        tf.hidden = YES;
        return curBottom;
    }
    tf.stringValue = txt;
    [tf sizeToFit];
    CGFloat cw = _canvasView.bounds.size.width;
    CGFloat pw = MIN(maxW, MAX(minW, tf.frame.size.width + 10.0));
    CGFloat px = MIN(MAX(6.0, hx - pw * 0.5), MAX(6.0, cw - pw - 6.0));
    CGFloat py = MAX(4.0, curBottom - ph);
    tf.frame = NSMakeRect(px, py, pw, ph);
    tf.hidden = NO;
    return py - 4.0;
}

- (void)updateHUDWithSpeech:(NSString *)speech badge:(NSString *)badge telemetry:(NSString *)tele headX:(int)hx headY:(int)hy {
    if (!_canvasView) return;
    CGFloat cur = (CGFloat)hy - 6.0;
    cur = [self placePill:_canvasView.telemetryField text:(tele.length ? [NSString stringWithFormat:@"  %@  ", tele] : @"") headX:hx curBottom:cur minW:56 maxW:220 h:20];
    cur = [self placePill:_canvasView.badgeField text:(badge.length ? [NSString stringWithFormat:@" ● %@  ", badge] : @"") headX:hx curBottom:cur minW:56 maxW:210 h:21];
    NSString *sp = speech.length > 28 ? [[speech substringToIndex:27] stringByAppendingString:@"…"] : speech;
    [self placePill:_canvasView.speechField text:(sp.length ? [NSString stringWithFormat:@"  %@  ", sp] : @"") headX:hx curBottom:cur minW:64 maxW:252 h:25];
}

- (void)presentFrameX:(int)winX Y:(int)winY W:(int)winW H:(int)winH rgba:(const void *)rgbaPixels hidden:(int)hidden locked:(int)locked {
    _clickLocked = (locked != 0);
    if (hidden != 0 || rgbaPixels == NULL) {
        if (_panel.isVisible) [_panel orderOut:nil];
        return;
    }
    NSRect targetFrame = meowTopDownToCocoaRect(winX, winY, winW, winH);
    if (!NSEqualRects(_panel.frame, targetFrame)) {
        [_panel setFrame:targetFrame display:NO];
        _canvasView.frame = NSMakeRect(0, 0, winW, winH);
        _canvasView.spriteLayer.frame = _canvasView.bounds;
    }

    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGDataProviderRef provider = CGDataProviderCreateWithData(NULL, rgbaPixels, (size_t)(winW * winH * 4), NULL);
    CGImageRef cgImg = CGImageCreate((size_t)winW, (size_t)winH, 8, 32, (size_t)(winW * 4), cs,
                                     (CGBitmapInfo)(kCGImageAlphaLast | kCGBitmapByteOrder32Big),
                                     provider, NULL, false, kCGRenderingIntentDefault);
    if (cgImg) {
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        _canvasView.spriteLayer.contentsScale = _panel.backingScaleFactor > 0 ? _panel.backingScaleFactor : 2.0;
        _canvasView.spriteLayer.contents = (__bridge id)cgImg;
        [CATransaction commit];
        CGImageRelease(cgImg);
    }
    CGDataProviderRelease(provider);
    CGColorSpaceRelease(cs);
    if (!_panel.isVisible) [_panel orderFrontRegardless];
    [self updateDynamicClickThrough];
}

@end

void meowDarwinInitAndRun(const void *iconBytes, int iconLen) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        NSData *iconData = (iconBytes != NULL && iconLen > 0) ? [NSData dataWithBytes:iconBytes length:(NSUInteger)iconLen] : nil;
        gMeowHost = [[MeowAppControllerObjC alloc] init];
        app.delegate = gMeowHost;
        [gMeowHost setupWithIconData:iconData];
        [app run];
    }
}

void meowDarwinStop(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gMeowHost) {
            [gMeowHost setTimerIntervalMs:0];
            if (gMeowHost.globalMoveMonitor) { [NSEvent removeMonitor:gMeowHost.globalMoveMonitor]; gMeowHost.globalMoveMonitor = nil; }
            if (gMeowHost.statusItem) { [[NSStatusBar systemStatusBar] removeStatusItem:gMeowHost.statusItem]; gMeowHost.statusItem = nil; }
            if (gMeowHost.panel) { [gMeowHost.panel close]; gMeowHost.panel = nil; }
        }
        [NSApp stop:nil];
        NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSMakePoint(0, 0) modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
        [NSApp postEvent:wake atStart:YES];
    });
}

void meowDarwinRequestSync(void)     { dispatch_async(dispatch_get_main_queue(), ^{ goDarwinOnSync(); }); }
void meowDarwinRequestResetPos(void) { dispatch_async(dispatch_get_main_queue(), ^{ goDarwinOnResetPos(); }); }

void meowDarwinSetTrayIcon(const void *rgbaPixels, int width, int height, const char *tooltip, int trayHidden) {
    NSData *data = (rgbaPixels != NULL && width > 0 && height > 0)
        ? [NSData dataWithBytes:rgbaPixels length:(NSUInteger)(width * height * 4)]
        : nil;
    NSString *tip = tooltip ? [NSString stringWithUTF8String:tooltip] : @"喵宠 MeowPet";
    BOOL hid = (trayHidden != 0);
    if ([NSThread isMainThread]) {
        if (gMeowHost) [gMeowHost applyTrayIconData:data width:width height:height tooltip:tip hidden:hid];
    } else {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (gMeowHost) [gMeowHost applyTrayIconData:data width:width height:height tooltip:tip hidden:hid];
        });
    }
}

void meowDarwinSetTimerMs(int intervalMs) {
    if ([NSThread isMainThread]) [gMeowHost setTimerIntervalMs:intervalMs];
    else dispatch_async(dispatch_get_main_queue(), ^{ [gMeowHost setTimerIntervalMs:intervalMs]; });
}

void meowDarwinPresentFrame(int winX, int winY, int winW, int winH, const void *rgbaPixels, int hidden, int locked) {
    if (gMeowHost) [gMeowHost presentFrameX:winX Y:winY W:winW H:winH rgba:rgbaPixels hidden:hidden locked:locked];
}

void meowDarwinSetHUDText(const char *speech, const char *badge, int dotR, int dotG, int dotB, const char *telemetry, int headX, int headY) {
    if (!gMeowHost) return;
    (void)dotR; (void)dotG; (void)dotB;
    [gMeowHost updateHUDWithSpeech:(speech ? [NSString stringWithUTF8String:speech] : @"")
                             badge:(badge ? [NSString stringWithUTF8String:badge] : @"")
                         telemetry:(telemetry ? [NSString stringWithUTF8String:telemetry] : @"")
                             headX:headX headY:headY];
}

static void meowConvertVisibleFrame(NSScreen *scr, double *l, double *t, double *r, double *b) {
    CGFloat ph = meowPrimaryScreenHeight();
    NSRect vf = scr.visibleFrame;
    *l = (double)vf.origin.x;
    *t = (double)(ph - (vf.origin.y + vf.size.height));
    *r = (double)(vf.origin.x + vf.size.width);
    *b = (double)(ph - vf.origin.y);
}

void meowDarwinGetPrimaryWorkArea(double *l, double *t, double *r, double *b) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) { *l = 0; *t = 25; *r = 1440; *b = 860; return; }
    meowConvertVisibleFrame(screens[0], l, t, r, b);
}

void meowDarwinGetVirtualBounds(double *l, double *t, double *r, double *b) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) { *l = 0; *t = 0; *r = 1440; *b = 900; return; }
    CGFloat ph = meowPrimaryScreenHeight();
    double minX = 1e9, minY = 1e9, maxX = -1e9, maxY = -1e9;
    for (NSScreen *s in screens) {
        NSRect f = s.frame;
        double sl = (double)f.origin.x, st = (double)(ph - (f.origin.y + f.size.height));
        double sr = (double)(f.origin.x + f.size.width), sb = (double)(ph - f.origin.y);
        if (sl < minX) minX = sl;
        if (st < minY) minY = st;
        if (sr > maxX) maxX = sr;
        if (sb > maxY) maxY = sb;
    }
    *l = minX; *t = minY; *r = maxX; *b = maxY;
}

void meowDarwinGetMonitorWorkArea(double px, double py, double *l, double *t, double *r, double *b) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) { meowDarwinGetPrimaryWorkArea(l, t, r, b); return; }
    NSPoint cocoaPt = NSMakePoint((CGFloat)px, meowPrimaryScreenHeight() - (CGFloat)py);
    for (NSScreen *s in screens) {
        if (NSPointInRect(cocoaPt, s.frame)) { meowConvertVisibleFrame(s, l, t, r, b); return; }
    }
    meowConvertVisibleFrame(screens[0], l, t, r, b);
}

int meowDarwinGetCursorPos(double *px, double *py) {
    meowCocoaPointToTopDown([NSEvent mouseLocation], px, py);
    return 1;
}

int meowDarwinGetActiveWindowTopBar(double *l, double *r, double *topY) {
    pid_t selfPID = [[NSProcessInfo processInfo] processIdentifier];
    NSRunningApplication *frontApp = [[NSWorkspace sharedWorkspace] frontmostApplication];
    if (!frontApp || frontApp.processIdentifier == selfPID) return 0;
    pid_t targetPID = frontApp.processIdentifier;
    CFArrayRef winList = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
    if (!winList) return 0;

    int found = 0;
    CFIndex count = CFArrayGetCount(winList);
    for (CFIndex i = 0; i < count; i++) {
        NSDictionary *info = (__bridge NSDictionary *)CFArrayGetValueAtIndex(winList, i);
        if ([info[(__bridge NSString *)kCGWindowOwnerPID] intValue] != targetPID ||
            [info[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;

        CGRect rect = CGRectZero;
        NSDictionary *boundsDict = info[(__bridge NSString *)kCGWindowBounds];
        if (!boundsDict || !CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)boundsDict, &rect)) continue;
        if (rect.size.width < 240 || rect.size.height < 120) continue;

        double ml = 0, mt = 0, mr = 0, mb = 0;
        meowDarwinGetMonitorWorkArea(CGRectGetMidX(rect), rect.origin.y, &ml, &mt, &mr, &mb);
        if (rect.origin.y < mt + 48.0 || rect.origin.y > mb - 100.0) continue;

        *l = MAX(ml, (double)rect.origin.x);
        *r = MIN(mr, (double)(rect.origin.x + rect.size.width));
        *topY = (double)rect.origin.y;
        if (*r - *l >= 200.0) { found = 1; break; }
    }
    CFRelease(winList);
    return found;
}

void meowDarwinShowContextMenu(const char *menuJSON, int fromStatusItem) {
    if (!gMeowHost || !menuJSON) return;
    NSString *s = [NSString stringWithUTF8String:menuJSON];
    if (!s) return;
    BOOL fromTray = (fromStatusItem != 0);
    if ([NSThread isMainThread]) [gMeowHost showMenuFromJSON:s fromStatusItem:fromTray];
    else dispatch_async(dispatch_get_main_queue(), ^{ [gMeowHost showMenuFromJSON:s fromStatusItem:fromTray]; });
}

void meowDarwinOpenURL(const char *urlStr) {
    if (!urlStr) return;
    NSString *s = [NSString stringWithUTF8String:urlStr];
    NSURL *u = s ? [NSURL URLWithString:s] : nil;
    if (u) [[NSWorkspace sharedWorkspace] openURL:u];
}

void meowDarwinPresentApproval(const char *reqID, const char *title, const char *body) {
    NSString *rid = reqID ? [NSString stringWithUTF8String:reqID] : @"";
    NSString *ttl = title ? [NSString stringWithUTF8String:title] : @"MeowPet 确认";
    NSString *msg = body ? [NSString stringWithUTF8String:body] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{
        NSAlert *alert = [[NSAlert alloc] init];
        alert.alertStyle = NSAlertStyleWarning;
        alert.messageText = ttl;
        alert.informativeText = msg;
        [alert addButtonWithTitle:@"放行 (Allow)"];
        [alert addButtonWithTitle:@"拒绝 (Deny)"];
        int allow = ([alert runModal] == NSAlertFirstButtonReturn) ? 1 : 0;
        const char *u = [rid UTF8String];
        if (u) { char *dup = strdup(u); goDarwinApprovalResult(dup, allow); free(dup); }
    });
}
