//go:build darwin

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <CoreGraphics/CoreGraphics.h>
#include <os/lock.h>
#include <stdatomic.h>
#include <stdint.h>
#include <math.h>
#include <string.h>
#include <unistd.h>
#include "darwin_internal.h"

#define MEOW_MAX_SCREENS   16
#define MEOW_MAX_PARTICLES 32

static os_unfair_lock gScreenCacheLock = OS_UNFAIR_LOCK_INIT;
static MeowScreenCacheEntry gCachedScreens[MEOW_MAX_SCREENS];
static int gCachedScreenCount = 0;
static double gCachedPrimaryHeight = 900.0;
static _Atomic(pid_t) gFrontmostPID = 0;
static pid_t gSelfPID = 0;

static os_unfair_lock gAtlasLock = OS_UNFAIR_LOCK_INIT;
static NSMutableDictionary<NSNumber *, id> *gAtlasTable = nil;
static CGImageRef gShadowCGImage = NULL;
static CGImageRef gParticleCGImages[4] = {NULL, NULL, NULL, NULL};

static BOOL meowDetectSystemDarkAppearance(void) {
    NSAppearance *app = NSApp ? [NSApp effectiveAppearance] : nil;
    if (app) {
        NSAppearanceName match = [app bestMatchFromAppearancesWithNames:@[
            NSAppearanceNameAqua,
            NSAppearanceNameDarkAqua
        ]];
        if ([match isEqualToString:NSAppearanceNameDarkAqua]) {
            return YES;
        }
        if ([match isEqualToString:NSAppearanceNameAqua]) {
            return NO;
        }
    }
    NSString *style = [[NSUserDefaults standardUserDefaults] stringForKey:@"AppleInterfaceStyle"];
    return (style && [style caseInsensitiveCompare:@"Dark"] == NSOrderedSame);
}

int meowDarwinIsDarkMode(void) {
    return meowDetectSystemDarkAppearance() ? 1 : 0;
}

static CGFloat meowPrimaryScreenHeightMain(void) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) return 900.0;
    return screens[0].frame.size.height;
}

double meowDarwinPrimaryScreenHeight(void) {
    return (double)meowPrimaryScreenHeightMain();
}

static void meowRefreshFrontmostPIDOnMain(void) {
    NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
    pid_t pid = front ? front.processIdentifier : 0;
    atomic_store_explicit(&gFrontmostPID, pid, memory_order_relaxed);
}

static void meowRefreshScreenCacheOnMain(void) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    CGFloat ph = screens.count == 0 ? 900.0 : screens[0].frame.size.height;
    MeowScreenCacheEntry tmp[MEOW_MAX_SCREENS];
    int n = 0;
    for (NSScreen *s in screens) {
        if (n >= MEOW_MAX_SCREENS) break;
        NSRect f = s.frame;
        NSRect vf = s.visibleFrame;
        tmp[n].frameL = (double)f.origin.x;
        tmp[n].frameT = (double)(ph - (f.origin.y + f.size.height));
        tmp[n].frameR = (double)(f.origin.x + f.size.width);
        tmp[n].frameB = (double)(ph - f.origin.y);
        tmp[n].workL  = (double)vf.origin.x;
        tmp[n].workT  = (double)(ph - (vf.origin.y + vf.size.height));
        tmp[n].workR  = (double)(vf.origin.x + vf.size.width);
        tmp[n].workB  = (double)(ph - vf.origin.y);
        n++;
    }
    os_unfair_lock_lock(&gScreenCacheLock);
    gCachedPrimaryHeight = (double)ph;
    gCachedScreenCount = n;
    if (n > 0) memcpy(gCachedScreens, tmp, (size_t)n * sizeof(MeowScreenCacheEntry));
    os_unfair_lock_unlock(&gScreenCacheLock);
    meowRefreshFrontmostPIDOnMain();
}

static void meowCocoaPointToTopDown(NSPoint pt, double *outX, double *outY) {
    CGFloat ph = meowPrimaryScreenHeightMain();
    *outX = (double)pt.x;
    *outY = (double)(ph - pt.y);
}

static NSRect meowTopDownToCocoaRect(double x, double y, double w, double h) {
    CGFloat ph = meowPrimaryScreenHeightMain();
    return NSMakeRect((CGFloat)x, ph - (CGFloat)y - (CGFloat)h, (CGFloat)w, (CGFloat)h);
}

static CGImageRef meowCreatePremulCGImage(const uint8_t *rgba, int w, int h) {
    if (!rgba || w <= 0 || h <= 0) return NULL;
    CFDataRef data = CFDataCreate(kCFAllocatorDefault, rgba, (CFIndex)(w * h * 4));
    if (!data) return NULL;
    CGDataProviderRef provider = CGDataProviderCreateWithCFData(data);
    CFRelease(data);
    if (!provider) return NULL;
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGImageRef img = CGImageCreate((size_t)w, (size_t)h, 8, 32, (size_t)(w * 4), cs,
                                   (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big),
                                   provider, NULL, true, kCGRenderingIntentDefault);
    CGColorSpaceRelease(cs);
    CGDataProviderRelease(provider);
    return img;
}

static void meowEnsureSharedTextures(void) {
    if (gShadowCGImage != NULL) return;
    enum { sw = 128, sh = 128 };
    uint8_t sbuf[sw * sh * 4];
    memset(sbuf, 0, sizeof(sbuf));
    for (int y = 0; y < sh; y++) {
        double dy = ((double)y + 0.5 - 64.0) / 64.0;
        for (int x = 0; x < sw; x++) {
            double dx = ((double)x + 0.5 - 64.0) / 64.0;
            double d = hypot(dx, dy);
            if (d < 1.0) {
                double falloff = 0.0;
                if (d <= 0.62) {
                    double t = d / 0.62;
                    falloff = 1.0 - 0.22 * t * t;
                } else {
                    double u = (d - 0.62) / 0.38;
                    double h = 1.0 - u;
                    falloff = 0.78 * h * h * (3.0 - 2.0 * h);
                }
                uint32_t a = (uint32_t)llround(falloff * 255.0);
                int idx = (y * sw + x) * 4;
                sbuf[idx + 0] = (uint8_t)((10u * a + 127u) / 255u);
                sbuf[idx + 1] = (uint8_t)((12u * a + 127u) / 255u);
                sbuf[idx + 2] = (uint8_t)((18u * a + 127u) / 255u);
                sbuf[idx + 3] = (uint8_t)a;
            }
        }
    }
    gShadowCGImage = meowCreatePremulCGImage(sbuf, sw, sh);

    enum { pw = 48, ph = 48 };
    uint8_t pbuf[pw * ph * 4];

    memset(pbuf, 0, sizeof(pbuf));
    for (int y = 0; y < ph; y++) {
        double ny = -(((double)y + 0.5 - 25.0) / 17.5);
        for (int x = 0; x < pw; x++) {
            double nx = ((double)x + 0.5 - 24.0) / 17.5;
            double aTerm = nx * nx + ny * ny - 1.0;
            double f = aTerm * aTerm * aTerm - (nx * nx) * (ny * ny * ny);
            double cov = f <= -0.08 ? 1.0 : (f >= 0.06 ? 0.0 : (0.06 - f) / 0.14);
            if (cov > 0.0) {
                uint32_t a = (uint32_t)llround(cov * 255.0);
                int idx = (y * pw + x) * 4;
                pbuf[idx + 0] = (uint8_t)((244u * a + 127u) / 255u);
                pbuf[idx + 1] = (uint8_t)((102u * a + 127u) / 255u);
                pbuf[idx + 2] = (uint8_t)((134u * a + 127u) / 255u);
                pbuf[idx + 3] = (uint8_t)a;
            }
        }
    }
    gParticleCGImages[0] = meowCreatePremulCGImage(pbuf, pw, ph);

    memset(pbuf, 0, sizeof(pbuf));
    for (int y = 0; y < ph; y++) {
        double dy = ((double)y + 0.5 - 24.0) / 22.0;
        for (int x = 0; x < pw; x++) {
            double dx = ((double)x + 0.5 - 24.0) / 22.0;
            double d2 = dx * dx + dy * dy;
            if (d2 < 1.0) {
                double cov = pow(1.0 - d2, 1.35);
                uint32_t a = (uint32_t)llround(cov * 240.0);
                int idx = (y * pw + x) * 4;
                pbuf[idx + 0] = (uint8_t)((215u * a + 127u) / 255u);
                pbuf[idx + 1] = (uint8_t)((212u * a + 127u) / 255u);
                pbuf[idx + 2] = (uint8_t)((204u * a + 127u) / 255u);
                pbuf[idx + 3] = (uint8_t)a;
            }
        }
    }
    gParticleCGImages[1] = meowCreatePremulCGImage(pbuf, pw, ph);

    memset(pbuf, 0, sizeof(pbuf));
    for (int y = 0; y < ph; y++) {
        double py = (double)y + 0.5;
        for (int x = 0; x < pw; x++) {
            double px = (double)x + 0.5;
            double dTop = (px >= 11.0 && px <= 37.0) ? fabs(py - 12.0) : 99.0;
            double dBot = (px >= 11.0 && px <= 37.0) ? fabs(py - 36.0) : 99.0;
            double tDiag = ((36.0 - py) / 24.0);
            double diagX = 12.0 + tDiag * 24.0;
            double dDiag = (py >= 12.0 && py <= 36.0) ? fabs(px - diagX) * 0.74 : 99.0;
            double dist = fmin(dTop, fmin(dBot, dDiag));
            double cov = dist <= 2.4 ? 1.0 : (dist >= 3.8 ? 0.0 : (3.8 - dist) / 1.4);
            if (cov > 0.0) {
                uint32_t a = (uint32_t)llround(cov * 255.0);
                int idx = (y * pw + x) * 4;
                pbuf[idx + 0] = (uint8_t)((186u * a + 127u) / 255u);
                pbuf[idx + 1] = (uint8_t)((216u * a + 127u) / 255u);
                pbuf[idx + 2] = (uint8_t)((255u * a + 127u) / 255u);
                pbuf[idx + 3] = (uint8_t)a;
            }
        }
    }
    gParticleCGImages[2] = meowCreatePremulCGImage(pbuf, pw, ph);

    memset(pbuf, 0, sizeof(pbuf));
    for (int y = 0; y < ph; y++) {
        double dy = fabs(((double)y + 0.5 - 24.0) / 21.0);
        for (int x = 0; x < pw; x++) {
            double dx = fabs(((double)x + 0.5 - 24.0) / 21.0);
            double v = pow(dx, 0.58) + pow(dy, 0.58);
            double cov = v <= 0.92 ? 1.0 : (v >= 1.08 ? 0.0 : (1.08 - v) / 0.16);
            if (cov > 0.0) {
                uint32_t a = (uint32_t)llround(cov * 255.0);
                int idx = (y * pw + x) * 4;
                pbuf[idx + 0] = (uint8_t)((250u * a + 127u) / 255u);
                pbuf[idx + 1] = (uint8_t)((204u * a + 127u) / 255u);
                pbuf[idx + 2] = (uint8_t)((21u * a + 127u) / 255u);
                pbuf[idx + 3] = (uint8_t)a;
            }
        }
    }
    gParticleCGImages[3] = meowCreatePremulCGImage(pbuf, pw, ph);
}

static NSDictionary<NSString *, id> *meowNoAnimActions(void) {
    static NSDictionary<NSString *, id> *acts = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        NSNull *n = [NSNull null];
        acts = @{
            @"contents": n, @"bounds": n, @"position": n, @"frame": n,
            @"transform": n, @"opacity": n, @"hidden": n, @"contentsScale": n,
            @"sublayers": n, @"backgroundColor": n, @"borderColor": n, @"borderWidth": n,
            @"shadowOpacity": n, @"shadowRadius": n, @"shadowOffset": n, @"shadowPath": n,
            @"path": n, @"fillColor": n, @"strokeColor": n
        };
    });
    return acts;
}

@interface MeowGPUAtlas : NSObject {
@public
    uint64_t _atlasID;
    CGImageRef _sheet;
    int _cols, _rows, _cellW, _cellH;
    CGImageRef *_cells;
}
- (instancetype)initWithID:(uint64_t)aid sheet:(CGImageRef)sheet cols:(int)cols rows:(int)rows cellW:(int)cw cellH:(int)ch;
- (CGImageRef)cellImageAtRow:(int)row col:(int)col;
@end

@implementation MeowGPUAtlas
- (instancetype)initWithID:(uint64_t)aid sheet:(CGImageRef)sheet cols:(int)cols rows:(int)rows cellW:(int)cw cellH:(int)ch {
    self = [super init];
    if (self) {
        _atlasID = aid;
        _sheet = sheet ? CGImageRetain(sheet) : NULL;
        _cols = cols > 0 ? cols : 1;
        _rows = rows > 0 ? rows : 1;
        _cellW = cw > 0 ? cw : 1;
        _cellH = ch > 0 ? ch : 1;
        _cells = (CGImageRef *)calloc((size_t)(_cols * _rows), sizeof(CGImageRef));
    }
    return self;
}

- (CGImageRef)cellImageAtRow:(int)row col:(int)col {
    if (!_sheet || !_cells) return NULL;
    if (row < 0) row = 0; else if (row >= _rows) row = _rows - 1;
    if (col < 0) col = 0; else if (col >= _cols) col = _cols - 1;
    int idx = row * _cols + col;
    if (!_cells[idx]) {
        if (_cols == 1 && _rows == 1) {
            _cells[idx] = CGImageRetain(_sheet);
        } else {
            CGRect r = CGRectMake((CGFloat)(col * _cellW), (CGFloat)(row * _cellH), (CGFloat)_cellW, (CGFloat)_cellH);
            _cells[idx] = CGImageCreateWithImageInRect(_sheet, r);
        }
    }
    return _cells[idx];
}

- (void)dealloc {
    if (_cells) {
        int total = _cols * _rows;
        for (int i = 0; i < total; i++) {
            if (_cells[i]) CGImageRelease(_cells[i]);
        }
        free(_cells);
        _cells = NULL;
    }
    if (_sheet) {
        CGImageRelease(_sheet);
        _sheet = NULL;
    }
}
@end

static CGImageRef meowLookupCellImage(uint64_t atlasID, int row, int col) {
    os_unfair_lock_lock(&gAtlasLock);
    MeowGPUAtlas *atlas = gAtlasTable ? gAtlasTable[@(atlasID)] : nil;
    os_unfair_lock_unlock(&gAtlasLock);
    return atlas ? [atlas cellImageAtRow:row col:col] : NULL;
}

@interface MeowSceneHostView : NSView
@end
@implementation MeowSceneHostView
- (BOOL)isFlipped { return YES; }
- (NSView *)hitTest:(NSPoint)point { (void)point; return nil; }
@end

@interface MeowOverlayPanel : NSPanel
@end
@implementation MeowOverlayPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
- (NSRect)constrainFrameRect:(NSRect)frameRect toScreen:(NSScreen *)screen {
    (void)screen;
    return frameRect;
}
@end

@class MeowAppControllerObjC;
static MeowAppControllerObjC *gMeowHost = nil;

@interface MeowCanvasView : NSView
@property (nonatomic, strong) MeowSceneHostView *sceneHost;
@property (nonatomic, strong) CALayer *mainShadowLayer;
@property (nonatomic, strong) CALayer *mainSpriteLayer;
@property (nonatomic, strong) CALayer *particleLayerGroup;
@property (nonatomic, strong) NSMutableArray<CALayer *> *particleLayers;
@end

@interface MeowAppControllerObjC : NSObject <NSApplicationDelegate>
@property (nonatomic, strong) MeowOverlayPanel *panel;
@property (nonatomic, strong) MeowCanvasView *canvasView;
@property (nonatomic, strong) NSStatusItem *statusItem;
@property (nonatomic, strong) NSTimer *tickTimer;
@property (nonatomic, strong) id globalMoveMonitor;
@property (nonatomic, strong) id globalDragMonitor;
@property (nonatomic, assign) BOOL clickLocked;
@property (nonatomic, assign) BOOL isDragging;
@property (nonatomic, assign) uint64_t dragSessionID;
@property (nonatomic, assign) NSTimeInterval lastDragTimestamp;
@property (nonatomic, assign) BOOL hasPresentedOnce;
@property (nonatomic, assign) int pidRefreshCounter;
- (void)handleLeftMouseDown:(NSEvent *)event;
- (void)handleLeftMouseDragged:(NSEvent *)event fromGlobal:(BOOL)fromGlobal;
- (void)handleLeftMouseUp:(NSEvent *)event fromGlobal:(BOOL)fromGlobal;
- (void)cancelDragLockIfNeeded;
@end

@implementation MeowCanvasView

- (CALayer *)buildSpriteLayer {
    CALayer *ly = [CALayer layer];
    ly.anchorPoint = CGPointMake(0.5, 0.5);
    ly.magnificationFilter = kCAFilterLinear;
    ly.minificationFilter = kCAFilterTrilinear;
    ly.contentsGravity = kCAGravityResize;
    ly.actions = meowNoAnimActions();
    ly.hidden = YES;
    return ly;
}

- (CALayer *)buildShadowLayer {
    meowEnsureSharedTextures();
    CALayer *ly = [CALayer layer];
    ly.anchorPoint = CGPointMake(0.5, 0.5);
    ly.contents = (__bridge id)gShadowCGImage;
    ly.magnificationFilter = kCAFilterLinear;
    ly.minificationFilter = kCAFilterLinear;
    ly.contentsGravity = kCAGravityResize;
    ly.actions = meowNoAnimActions();
    ly.hidden = YES;
    return ly;
}

- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (self) {
        meowEnsureSharedTextures();
        self.wantsLayer = YES;
        self.layer.backgroundColor = [[NSColor clearColor] CGColor];

        _sceneHost = [[MeowSceneHostView alloc] initWithFrame:self.bounds];
        _sceneHost.wantsLayer = YES;
        _sceneHost.layer.backgroundColor = [[NSColor clearColor] CGColor];
        _sceneHost.layer.actions = meowNoAnimActions();
        _sceneHost.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        [self addSubview:_sceneHost];

        _mainShadowLayer = [self buildShadowLayer];
        _mainShadowLayer.zPosition = -10.0;
        [_sceneHost.layer addSublayer:_mainShadowLayer];

        _mainSpriteLayer = [self buildSpriteLayer];
        _mainSpriteLayer.zPosition = 0.0;
        [_sceneHost.layer addSublayer:_mainSpriteLayer];

        _particleLayerGroup = [CALayer layer];
        _particleLayerGroup.actions = meowNoAnimActions();
        [_sceneHost.layer addSublayer:_particleLayerGroup];

        _particleLayers = [NSMutableArray arrayWithCapacity:MEOW_MAX_PARTICLES];
        for (int i = 0; i < MEOW_MAX_PARTICLES; i++) {
            CALayer *pl = [CALayer layer];
            pl.anchorPoint = CGPointMake(0.5, 0.5);
            pl.magnificationFilter = kCAFilterLinear;
            pl.minificationFilter = kCAFilterTrilinear;
            pl.contentsGravity = kCAGravityResize;
            pl.actions = meowNoAnimActions();
            pl.hidden = YES;
            [_particleLayerGroup addSublayer:pl];
            [_particleLayers addObject:pl];
        }
    }
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { (void)event; return YES; }

- (void)layout {
    [super layout];
    _sceneHost.frame = self.bounds;
    _particleLayerGroup.frame = self.bounds;
}

- (void)applyActorDesc:(const MeowActorLayerDesc *)d shadowLayer:(CALayer *)sh spriteLayer:(CALayer *)sp backingScale:(CGFloat)scale {
    if (!d || d->drawW < 2.0f || d->drawH < 2.0f) {
        if (!sh.hidden) sh.hidden = YES;
        if (!sp.hidden) sp.hidden = YES;
        return;
    }
    if (d->shadowRX >= 1.4f && d->shadowRY >= 1.4f && d->shadowAlpha > 0.01f) {
        sh.contentsScale = scale;
        sh.bounds = CGRectMake(0, 0, (CGFloat)(d->shadowRX * 2.0f), (CGFloat)(d->shadowRY * 2.0f));
        sh.position = CGPointMake((CGFloat)d->shadowCX, (CGFloat)d->shadowCY);
        sh.opacity = MIN(1.0f, MAX(0.0f, d->shadowAlpha));
        if (sh.hidden) sh.hidden = NO;
    } else if (!sh.hidden) {
        sh.hidden = YES;
    }

    CGImageRef cellImg = meowLookupCellImage(d->atlasID, d->gpuRow, d->gpuCol);
    if (!cellImg) {
        if (!sp.hidden) sp.hidden = YES;
        return;
    }
    sp.contentsScale = scale;
    sp.contents = (__bridge id)cellImg;
    sp.bounds = CGRectMake(0, 0, (CGFloat)d->drawW, (CGFloat)d->drawH);
    sp.position = CGPointMake((CGFloat)(d->drawX + d->drawW * 0.5f), (CGFloat)(d->drawY + d->drawH * 0.5f));

    CATransform3D t = CATransform3DIdentity;
    if (fabsf(d->tiltRad) > 0.0005f) {
        t = CATransform3DRotate(t, (CGFloat)d->tiltRad, 0.0, 0.0, 1.0);
    }
    if (d->mirrored != 0) {
        t = CATransform3DScale(t, -1.0, 1.0, 1.0);
    }
    sp.transform = t;
    if (sp.hidden) sp.hidden = NO;
}

- (void)applyParticles:(const MeowParticleDesc *)ps count:(int)count backingScale:(CGFloat)scale {
    int n = count;
    if (n < 0) n = 0;
    if (n > MEOW_MAX_PARTICLES) n = MEOW_MAX_PARTICLES;
    for (int i = 0; i < n; i++) {
        CALayer *pl = _particleLayers[i];
        int kind = ps[i].kind & 3;
        CGFloat sz = MAX(3.0, (CGFloat)ps[i].size);
        pl.contentsScale = scale;
        pl.contents = (__bridge id)gParticleCGImages[kind];
        pl.bounds = CGRectMake(0, 0, sz, sz);
        pl.position = CGPointMake((CGFloat)ps[i].cx, (CGFloat)ps[i].cy);
        pl.opacity = MIN(1.0f, MAX(0.0f, ps[i].alpha));
        if (pl.hidden) pl.hidden = NO;
    }
    for (int i = n; i < MEOW_MAX_PARTICLES; i++) {
        CALayer *pl = _particleLayers[i];
        if (!pl.hidden) pl.hidden = YES;
    }
}

- (NSView *)hitTest:(NSPoint)point {
    (void)point;
    if (!self.window || !gMeowHost) return nil;
    if (gMeowHost.isDragging) return self;
    if (gMeowHost.clickLocked) return nil;
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    return (goDarwinHitOpaque(px, py) != 0) ? self : nil;
}

- (void)mouseDown:(NSEvent *)event    { [gMeowHost handleLeftMouseDown:event]; }
- (void)mouseDragged:(NSEvent *)event { [gMeowHost handleLeftMouseDragged:event fromGlobal:NO]; }
- (void)mouseUp:(NSEvent *)event      { [gMeowHost handleLeftMouseUp:event fromGlobal:NO]; }
- (void)rightMouseUp:(NSEvent *)event {
    (void)event;
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    goDarwinPointerEvent(4, px, py);
}

@end

@implementation MeowAppControllerObjC

- (void)setupWithIconData:(NSData *)iconData {
    (void)iconData;
    gSelfPID = getpid();
    meowRefreshScreenCacheOnMain();

    NSWindowStyleMask mask = NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel;
    _panel = [[MeowOverlayPanel alloc] initWithContentRect:NSMakeRect(100, 100, 520, 420)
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

    _canvasView = [[MeowCanvasView alloc] initWithFrame:NSMakeRect(0, 0, 520, 420)];
    _panel.contentView = _canvasView;

    _statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    if (_statusItem.button) {
        _statusItem.button.imagePosition = NSImageOnly;
        _statusItem.button.imageScaling = NSImageScaleProportionallyDown;
        _statusItem.button.toolTip = @"MeowPet";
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
    [[[NSWorkspace sharedWorkspace] notificationCenter] addObserver:self
                                                           selector:@selector(onFrontAppChanged:)
                                                               name:NSWorkspaceDidActivateApplicationNotification
                                                             object:nil];
    [[NSDistributedNotificationCenter defaultCenter] addObserver:self
                                                        selector:@selector(onSystemThemeChanged:)
                                                            name:@"AppleInterfaceThemeChangedNotification"
                                                          object:nil];
    [_panel orderFrontRegardless];
    goDarwinOnReady();
}

- (void)onSystemThemeChanged:(NSNotification *)note {
    (void)note;
    dispatch_async(dispatch_get_main_queue(), ^{
        meowDarwinRefreshHUDTheme(1);
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(60 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            meowDarwinRefreshHUDTheme(0);
        });
    });
}

- (void)onFrontAppChanged:(NSNotification *)note {
    NSRunningApplication *app = note.userInfo[NSWorkspaceApplicationKey];
    if (app) {
        atomic_store_explicit(&gFrontmostPID, app.processIdentifier, memory_order_relaxed);
    } else {
        meowRefreshFrontmostPIDOnMain();
    }
}

- (void)onScreenChanged:(NSNotification *)note {
    (void)note;
    meowRefreshScreenCacheOnMain();
    _hasPresentedOnce = NO;
    goDarwinOnSync();
}

- (void)onStatusBarClicked:(id)sender { (void)sender; goDarwinPointerEvent(5, 0, 0); }

- (void)removeGlobalDragMonitorOnly {
    if (_globalDragMonitor) {
        [NSEvent removeMonitor:_globalDragMonitor];
        _globalDragMonitor = nil;
    }
}

- (void)cancelDragLockIfNeeded {
    _isDragging = NO;
    _dragSessionID++;
    [self removeGlobalDragMonitorOnly];
}

- (void)handleLeftMouseDown:(NSEvent *)event {
    if (_clickLocked) return;
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    if (goDarwinHitOpaque(px, py) == 0) return;

    [self removeGlobalDragMonitorOnly];
    _dragSessionID++;
    uint64_t sid = _dragSessionID;
    _isDragging = YES;
    _lastDragTimestamp = event ? event.timestamp : 0;
    if (_panel.ignoresMouseEvents) {
        _panel.ignoresMouseEvents = NO;
    }

    __weak typeof(self) weakSelf = self;
    _globalDragMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:(NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp)
                                                                handler:^(NSEvent *ev) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || !strongSelf.isDragging || strongSelf.dragSessionID != sid) return;
        if (ev.type == NSEventTypeLeftMouseUp) {
            [strongSelf handleLeftMouseUp:ev fromGlobal:YES];
        } else if (ev.type == NSEventTypeLeftMouseDragged) {
            [strongSelf handleLeftMouseDragged:ev fromGlobal:YES];
        }
    }];
    goDarwinPointerEvent(1, px, py);
}

- (void)handleLeftMouseDragged:(NSEvent *)event fromGlobal:(BOOL)fromGlobal {
    (void)fromGlobal;
    if (!_isDragging) return;
    NSTimeInterval ts = event ? event.timestamp : 0;
    if (ts > 0 && fabs(ts - _lastDragTimestamp) < 0.00005) return;
    _lastDragTimestamp = ts;
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    goDarwinPointerEvent(2, px, py);
}

- (void)handleLeftMouseUp:(NSEvent *)event fromGlobal:(BOOL)fromGlobal {
    (void)event;
    (void)fromGlobal;
    if (!_isDragging) return;
    _isDragging = NO;
    _dragSessionID++;
    [self removeGlobalDragMonitorOnly];
    double px = 0, py = 0;
    meowCocoaPointToTopDown([NSEvent mouseLocation], &px, &py);
    goDarwinPointerEvent(3, px, py);
    [self updateDynamicClickThrough];
}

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
    if (_isDragging) {
        if (_panel.ignoresMouseEvents) _panel.ignoresMouseEvents = NO;
        return;
    }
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
    (void)t;
    if (++_pidRefreshCounter >= 18) {
        _pidRefreshCounter = 0;
        meowRefreshFrontmostPIDOnMain();
    }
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

- (void)presentScene:(const MeowSceneFrame *)sc {
    if (!sc) return;
    _clickLocked = (sc->locked != 0);
    if (sc->hidden != 0) {
        [self cancelDragLockIfNeeded];
        if (_panel.isVisible) [_panel orderOut:nil];
        MeowHUDState hid = {0};
        hid.hidden = 1;
        meowDarwinPresentHUD(&hid);
        return;
    }

    if (sc->moveWindow != 0 || !_hasPresentedOnce) {
        NSRect targetFrame = meowTopDownToCocoaRect(sc->winX, sc->winY, sc->winW, sc->winH);
        if (!NSEqualRects(_panel.frame, targetFrame)) {
            [_panel setFrame:targetFrame display:NO];
        }
        NSRect wantBounds = NSMakeRect(0, 0, sc->winW, sc->winH);
        if (!NSEqualRects(_canvasView.frame, wantBounds)) {
            _canvasView.frame = wantBounds;
        }
        _hasPresentedOnce = YES;
    }

    CGFloat scale = (_panel.backingScaleFactor > 0.5) ? _panel.backingScaleFactor : 2.0;

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [_canvasView applyActorDesc:&sc->mainActor
                    shadowLayer:_canvasView.mainShadowLayer
                    spriteLayer:_canvasView.mainSpriteLayer
                   backingScale:scale];
    [_canvasView applyParticles:sc->particles count:sc->particleCount backingScale:scale];
    [CATransaction commit];

    if (!_panel.isVisible) [_panel orderFrontRegardless];
    [self updateDynamicClickThrough];
}

@end

void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH) {
    if (atlasID == 0 || !premulRGBA || imgW <= 0 || imgH <= 0) return;
    CGImageRef sheet = meowCreatePremulCGImage((const uint8_t *)premulRGBA, imgW, imgH);
    if (!sheet) return;
    MeowGPUAtlas *atlas = [[MeowGPUAtlas alloc] initWithID:atlasID sheet:sheet cols:cols rows:rows cellW:cellW cellH:cellH];
    CGImageRelease(sheet);
    os_unfair_lock_lock(&gAtlasLock);
    if (!gAtlasTable) gAtlasTable = [NSMutableDictionary dictionaryWithCapacity:16];
    gAtlasTable[@(atlasID)] = atlas;
    os_unfair_lock_unlock(&gAtlasLock);
}

void meowDarwinReleaseAtlas(uint64_t atlasID) {
    if (atlasID == 0) return;
    id doomed = nil;
    os_unfair_lock_lock(&gAtlasLock);
    if (gAtlasTable) {
        NSNumber *key = @(atlasID);
        doomed = gAtlasTable[key];
        [gAtlasTable removeObjectForKey:key];
    }
    os_unfair_lock_unlock(&gAtlasLock);
    (void)doomed;
}

void meowDarwinPresentScene(const MeowSceneFrame *scene, const MeowParticleDesc *particles) {
    if (gMeowHost && scene) {
        MeowSceneFrame local = *scene;
        local.particles = particles;
        [gMeowHost presentScene:&local];
    }
}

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
        meowDarwinDestroyHUD();
        if (gMeowHost) {
            [gMeowHost cancelDragLockIfNeeded];
            [gMeowHost setTimerIntervalMs:0];
            if (gMeowHost.globalMoveMonitor) { [NSEvent removeMonitor:gMeowHost.globalMoveMonitor]; gMeowHost.globalMoveMonitor = nil; }
            [[NSDistributedNotificationCenter defaultCenter] removeObserver:gMeowHost];
            [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:gMeowHost];
            [[NSNotificationCenter defaultCenter] removeObserver:gMeowHost];
            if (gMeowHost.statusItem) { [[NSStatusBar systemStatusBar] removeStatusItem:gMeowHost.statusItem]; gMeowHost.statusItem = nil; }
            if (gMeowHost.panel) { [gMeowHost.panel close]; gMeowHost.panel = nil; }
        }
        os_unfair_lock_lock(&gAtlasLock);
        [gAtlasTable removeAllObjects];
        os_unfair_lock_unlock(&gAtlasLock);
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
    NSString *tip = tooltip ? [NSString stringWithUTF8String:tooltip] : @"MeowPet";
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

static void meowConvertVisibleFrame(NSScreen *scr, double *l, double *t, double *r, double *b) {
    CGFloat ph = meowPrimaryScreenHeightMain();
    NSRect vf = scr.visibleFrame;
    *l = (double)vf.origin.x;
    *t = (double)(ph - (vf.origin.y + vf.size.height));
    *r = (double)(vf.origin.x + vf.size.width);
    *b = (double)(ph - vf.origin.y);
}

void meowDarwinGetPrimaryWorkArea(double *l, double *t, double *r, double *b) {
    if ([NSThread isMainThread]) meowRefreshScreenCacheOnMain();
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) { *l = 0; *t = 25; *r = 1440; *b = 860; return; }
    meowConvertVisibleFrame(screens[0], l, t, r, b);
}

void meowDarwinGetVirtualBounds(double *l, double *t, double *r, double *b) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (screens.count == 0) { *l = 0; *t = 0; *r = 1440; *b = 900; return; }
    CGFloat ph = meowPrimaryScreenHeightMain();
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
    os_unfair_lock_lock(&gScreenCacheLock);
    int n = gCachedScreenCount;
    MeowScreenCacheEntry local[MEOW_MAX_SCREENS];
    if (n > 0) memcpy(local, gCachedScreens, (size_t)n * sizeof(MeowScreenCacheEntry));
    os_unfair_lock_unlock(&gScreenCacheLock);

    for (int i = 0; i < n; i++) {
        if (px >= local[i].frameL && px < local[i].frameR && py >= local[i].frameT && py < local[i].frameB) {
            *l = local[i].workL; *t = local[i].workT; *r = local[i].workR; *b = local[i].workB;
            return;
        }
    }
    if (n > 0) {
        *l = local[0].workL; *t = local[0].workT; *r = local[0].workR; *b = local[0].workB;
        return;
    }
    CGRect mainBounds = CGDisplayBounds(CGMainDisplayID());
    *l = (double)mainBounds.origin.x;
    *t = (double)mainBounds.origin.y + 25.0;
    *r = (double)(mainBounds.origin.x + mainBounds.size.width);
    *b = (double)(mainBounds.origin.y + mainBounds.size.height) - 40.0;
}

int meowDarwinGetCursorPos(double *px, double *py) {
    meowCocoaPointToTopDown([NSEvent mouseLocation], px, py);
    return 1;
}

int meowDarwinGetActiveWindowTopBar(double *l, double *r, double *topY) {
    @autoreleasepool {
        pid_t selfPID = gSelfPID ? gSelfPID : getpid();
        pid_t targetPID = atomic_load_explicit(&gFrontmostPID, memory_order_relaxed);
        if (targetPID <= 0 || targetPID == selfPID) return 0;

        CFArrayRef winList = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (!winList) return 0;

        int found = 0;
        CFIndex count = CFArrayGetCount(winList);
        for (CFIndex i = 0; i < count; i++) {
            CFDictionaryRef info = (CFDictionaryRef)CFArrayGetValueAtIndex(winList, i);
            if (!info) continue;

            CFNumberRef pidNum = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowOwnerPID);
            CFNumberRef layerNum = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowLayer);
            int ownerPID = 0, winLayer = -1;
            if (!pidNum || !CFNumberGetValue(pidNum, kCFNumberIntType, &ownerPID) || ownerPID != (int)targetPID) continue;
            if (!layerNum || !CFNumberGetValue(layerNum, kCFNumberIntType, &winLayer) || winLayer != 0) continue;

            CFDictionaryRef boundsDict = (CFDictionaryRef)CFDictionaryGetValue(info, kCGWindowBounds);
            CGRect rect = CGRectZero;
            if (!boundsDict || !CGRectMakeWithDictionaryRepresentation(boundsDict, &rect)) continue;
            if (rect.size.width < 240.0 || rect.size.height < 120.0) continue;

            double ml = 0, mt = 0, mr = 0, mb = 0;
            meowDarwinGetMonitorWorkArea(CGRectGetMidX(rect), rect.origin.y, &ml, &mt, &mr, &mb);
            if (rect.origin.y < mt + 48.0 || rect.origin.y > mb - 100.0) continue;

            double cl = fmax(ml, (double)rect.origin.x);
            double cr = fmin(mr, (double)(rect.origin.x + rect.size.width));
            if (cr - cl >= 200.0) {
                *l = cl;
                *r = cr;
                *topY = (double)rect.origin.y;
                found = 1;
                break;
            }
        }
        CFRelease(winList);
        return found;
    }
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
