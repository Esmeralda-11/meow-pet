//go:build darwin

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <CoreGraphics/CoreGraphics.h>
#include <math.h>
#include "darwin_internal.h"

static NSDictionary<NSString *, id> *meowNoAnimActions(void) {
    static NSDictionary<NSString *, id> *acts = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        NSNull *n = [NSNull null];
        acts = @{
            @"contents": n, @"bounds": n, @"position": n, @"frame": n, @"transform": n,
            @"opacity": n, @"hidden": n, @"contentsScale": n, @"sublayers": n, @"backgroundColor": n
        };
    });
    return acts;
}

static CALayer *meowMakeSublayer(CALayer *parent, BOOL trilinear) {
    CALayer *layer = [CALayer layer];
    layer.anchorPoint = CGPointMake(0.5, 0.5);
    layer.magnificationFilter = kCAFilterLinear;
    layer.minificationFilter = trilinear ? kCAFilterTrilinear : kCAFilterLinear;
    layer.contentsGravity = kCAGravityResize;
    layer.actions = meowNoAnimActions();
    layer.hidden = YES;
    [parent addSublayer:layer];
    return layer;
}

@interface MeowOverlayPanel : NSPanel
@end

@implementation MeowOverlayPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
- (NSRect)constrainFrameRect:(NSRect)r toScreen:(NSScreen *)s {
    (void)s;
    return r;
}
@end

@interface MeowCanvasView : NSView
@property (nonatomic, assign) uint32_t winID;
@property (nonatomic, strong) CALayer *mainShadowLayer, *mainSpriteLayer, *particleLayerGroup;
@property (nonatomic, strong) NSMutableArray<CALayer *> *particleLayers;
@end

@implementation MeowCanvasView

- (instancetype)initWithFrame:(NSRect)f winID:(uint32_t)winID {
    if ((self = [super initWithFrame:f])) {
        _winID = winID;
        self.wantsLayer = YES;
        self.layer.geometryFlipped = YES;
        self.layer.backgroundColor = [[NSColor clearColor] CGColor];
        self.layer.actions = meowNoAnimActions();

        _mainShadowLayer = meowMakeSublayer(self.layer, NO);
        _mainShadowLayer.contents = (__bridge id)(CGImageRef)meowDarwinSharedShadowImage();
        _mainShadowLayer.zPosition = -10.0;
        _mainSpriteLayer = meowMakeSublayer(self.layer, YES);
        _mainSpriteLayer.zPosition = 0.0;

        _particleLayerGroup = [CALayer layer];
        _particleLayerGroup.actions = meowNoAnimActions();
        [self.layer addSublayer:_particleLayerGroup];
        _particleLayers = [NSMutableArray arrayWithCapacity:MEOW_MAX_PARTICLES];
        for (int i = 0; i < MEOW_MAX_PARTICLES; i++) {
            [_particleLayers addObject:meowMakeSublayer(_particleLayerGroup, YES)];
        }
    }
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    (void)event;
    return YES;
}

- (void)layout {
    [super layout];
    _particleLayerGroup.frame = self.bounds;
}

- (void)applyActorDesc:(const MeowActorLayerDesc *)d backingScale:(CGFloat)scale {
    if (!d || d->drawW < 2.0f || d->drawH < 2.0f) {
        _mainShadowLayer.hidden = YES;
        _mainSpriteLayer.hidden = YES;
        return;
    }
    if (d->shadowRX >= 1.4f && d->shadowRY >= 1.4f && d->shadowAlpha > 0.01f) {
        _mainShadowLayer.contentsScale = scale;
        _mainShadowLayer.bounds = CGRectMake(0, 0, (CGFloat)(d->shadowRX * 2.0f), (CGFloat)(d->shadowRY * 2.0f));
        _mainShadowLayer.position = CGPointMake((CGFloat)d->shadowCX, (CGFloat)d->shadowCY);
        _mainShadowLayer.opacity = MIN(1.0f, MAX(0.0f, d->shadowAlpha));
        _mainShadowLayer.hidden = NO;
    } else {
        _mainShadowLayer.hidden = YES;
    }
    CGImageRef cellImg = (CGImageRef)meowDarwinLookupAtlasCell(d->atlasID, d->gpuRow, d->gpuCol);
    if (!cellImg) {
        _mainSpriteLayer.hidden = YES;
        return;
    }
    _mainSpriteLayer.contentsScale = scale;
    _mainSpriteLayer.contents = (__bridge id)cellImg;
    CGImageRelease(cellImg);
    _mainSpriteLayer.bounds = CGRectMake(0, 0, (CGFloat)d->drawW, (CGFloat)d->drawH);
    _mainSpriteLayer.position = CGPointMake((CGFloat)(d->drawX + d->drawW * 0.5f), (CGFloat)(d->drawY + d->drawH * 0.5f));
    CATransform3D t = CATransform3DIdentity;
    if (fabsf(d->tiltRad) > 0.0005f) t = CATransform3DRotate(t, (CGFloat)d->tiltRad, 0.0, 0.0, 1.0);
    if (d->mirrored != 0) t = CATransform3DScale(t, -1.0, 1.0, 1.0);
    _mainSpriteLayer.transform = t;
    _mainSpriteLayer.hidden = NO;
}

- (void)applyParticles:(const MeowParticleDesc *)ps count:(int)count backingScale:(CGFloat)scale {
    int n = (ps && count > 0) ? (count > MEOW_MAX_PARTICLES ? MEOW_MAX_PARTICLES : count) : 0;
    for (int i = 0; i < n; i++) {
        CALayer *pl = _particleLayers[i];
        CGFloat sz = MAX(3.0, (CGFloat)ps[i].size);
        pl.contentsScale = scale;
        pl.contents = (__bridge id)(CGImageRef)meowDarwinSharedParticleImage(ps[i].kind);
        pl.bounds = CGRectMake(0, 0, sz, sz);
        pl.position = CGPointMake((CGFloat)ps[i].cx, (CGFloat)ps[i].cy);
        pl.opacity = MIN(1.0f, MAX(0.0f, ps[i].alpha));
        pl.hidden = NO;
    }
    for (int i = n; i < (int)_particleLayers.count; i++) {
        _particleLayers[i].hidden = YES;
    }
}

- (void)clearAllLayerContents {
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    _mainShadowLayer.contents = nil;
    [_mainShadowLayer removeFromSuperlayer];
    _mainSpriteLayer.contents = nil;
    [_mainSpriteLayer removeFromSuperlayer];
    for (CALayer *pl in _particleLayers) {
        pl.contents = nil;
        [pl removeFromSuperlayer];
    }
    [_particleLayers removeAllObjects];
    [_particleLayerGroup removeFromSuperlayer];
    [CATransaction commit];
}

- (NSView *)hitTest:(NSPoint)point {
    (void)point;
    return (self.window && _winID != 0 && meowHostShouldAcceptViewHit(_winID)) ? self : nil;
}

- (void)mouseDown:(NSEvent *)ev {
    (void)ev;
    meowHostLeftMouseDown(_winID);
}
- (void)mouseDragged:(NSEvent *)ev {
    (void)ev;
    meowHostLeftMouseDragged();
}
- (void)mouseUp:(NSEvent *)ev {
    (void)ev;
    meowHostLeftMouseUp();
}
- (void)rightMouseUp:(NSEvent *)ev {
    (void)ev;
    meowHostRightMouseUp(_winID);
}

@end

void *meowAllocTransparentPanel(double x, double y, double w, double h, int isHUD) {
    NSRect rect = NSMakeRect((CGFloat)x, (CGFloat)y, (CGFloat)w, (CGFloat)h);
    NSWindowStyleMask mask = NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel;
    MeowOverlayPanel *panel = [[MeowOverlayPanel alloc] initWithContentRect:rect styleMask:mask backing:NSBackingStoreBuffered defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.hasShadow = NO;
    panel.level = isHUD ? (NSFloatingWindowLevel + 1) : NSFloatingWindowLevel;
    panel.hidesOnDeactivate = NO;
    panel.releasedWhenClosed = NO;
    panel.ignoresMouseEvents = YES;
    NSWindowCollectionBehavior beh = NSWindowCollectionBehaviorCanJoinAllSpaces |
        NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;
    panel.collectionBehavior = isHUD ? beh : (beh | NSWindowCollectionBehaviorStationary);
    return (__bridge_retained void *)panel;
}

void *meowCreateOverlayPanel(uint32_t winID, double x, double y, double w, double h, void **outCanvasView) {
    void *raw = meowAllocTransparentPanel(x, y, w, h, 0);
    NSPanel *panel = (__bridge NSPanel *)raw;
    MeowCanvasView *cv = [[MeowCanvasView alloc] initWithFrame:NSMakeRect(0, 0, (CGFloat)w, (CGFloat)h) winID:winID];
    panel.contentView = cv;
    if (outCanvasView) *outCanvasView = (__bridge_retained void *)cv;
    return raw;
}

void meowUpdateCanvasView(void *canvasViewPtr, const MeowActorLayerDesc *actor, const MeowParticleDesc *particles, int particleCount, double backingScale) {
    if (!canvasViewPtr) return;
    MeowCanvasView *cv = (__bridge MeowCanvasView *)canvasViewPtr;
    CGFloat sc = (backingScale > 0.5) ? (CGFloat)backingScale : 2.0;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    [cv applyActorDesc:actor backingScale:sc];
    [cv applyParticles:particles count:particleCount backingScale:sc];
    [CATransaction commit];
}

void meowTeardownOverlayPanel(void *panelPtr, void *canvasViewPtr) {
    MeowOverlayPanel *panel = panelPtr ? (__bridge_transfer MeowOverlayPanel *)panelPtr : nil;
    MeowCanvasView *cv = canvasViewPtr ? (__bridge_transfer MeowCanvasView *)canvasViewPtr : nil;
    if (panel) [panel orderOut:nil];
    if (cv) {
        [cv clearAllLayerContents];
        [cv removeFromSuperview];
    }
    if (panel) {
        panel.contentView = nil;
        [panel close];
    }
}
