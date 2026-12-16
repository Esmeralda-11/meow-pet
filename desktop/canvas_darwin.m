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
            @"contents": n,
            @"bounds": n,
            @"position": n,
            @"frame": n,
            @"transform": n,
            @"opacity": n,
            @"hidden": n,
            @"contentsScale": n,
            @"sublayers": n,
            @"backgroundColor": n
        };
    });
    return acts;
}

@interface MeowSceneHostView : NSView
@end

@implementation MeowSceneHostView
- (BOOL)isFlipped {
    return YES;
}

- (NSView *)hitTest:(NSPoint)point {
    (void)point;
    return nil;
}
@end

@interface MeowOverlayPanel : NSPanel
@end

@implementation MeowOverlayPanel
- (BOOL)canBecomeKeyWindow {
    return NO;
}

- (BOOL)canBecomeMainWindow {
    return NO;
}

- (NSRect)constrainFrameRect:(NSRect)r toScreen:(NSScreen *)s {
    (void)s;
    return r;
}
@end

@interface MeowCanvasView : NSView
@property (nonatomic, assign) uint32_t winID;
@property (nonatomic, strong) MeowSceneHostView *sceneHost;
@property (nonatomic, strong) CALayer *mainShadowLayer;
@property (nonatomic, strong) CALayer *mainSpriteLayer;
@property (nonatomic, strong) CALayer *particleLayerGroup;
@property (nonatomic, strong) NSMutableArray<CALayer *> *particleLayers;
- (instancetype)initWithFrame:(NSRect)f winID:(uint32_t)winID;
- (void)applyActorDesc:(const MeowActorLayerDesc *)d backingScale:(CGFloat)scale;
- (void)applyParticles:(const MeowParticleDesc *)ps count:(int)count backingScale:(CGFloat)scale;
- (void)clearAllLayerContents;
@end

@implementation MeowCanvasView

- (instancetype)initWithFrame:(NSRect)f winID:(uint32_t)winID {
    if ((self = [super initWithFrame:f])) {
        _winID = winID;
        self.wantsLayer = YES;
        self.layer.backgroundColor = [[NSColor clearColor] CGColor];
        _sceneHost = [[MeowSceneHostView alloc] initWithFrame:self.bounds];
        _sceneHost.wantsLayer = YES;
        _sceneHost.layer.backgroundColor = [[NSColor clearColor] CGColor];
        _sceneHost.layer.actions = meowNoAnimActions();
        _sceneHost.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        [self addSubview:_sceneHost];

        _mainShadowLayer = [CALayer layer];
        _mainShadowLayer.anchorPoint = CGPointMake(0.5, 0.5);
        _mainShadowLayer.contents = (__bridge id)(CGImageRef)meowDarwinSharedShadowImage();
        _mainShadowLayer.magnificationFilter = kCAFilterLinear;
        _mainShadowLayer.minificationFilter = kCAFilterLinear;
        _mainShadowLayer.contentsGravity = kCAGravityResize;
        _mainShadowLayer.actions = meowNoAnimActions();
        _mainShadowLayer.zPosition = -10.0;
        _mainShadowLayer.hidden = YES;
        [_sceneHost.layer addSublayer:_mainShadowLayer];

        _mainSpriteLayer = [CALayer layer];
        _mainSpriteLayer.anchorPoint = CGPointMake(0.5, 0.5);
        _mainSpriteLayer.magnificationFilter = kCAFilterLinear;
        _mainSpriteLayer.minificationFilter = kCAFilterTrilinear;
        _mainSpriteLayer.contentsGravity = kCAGravityResize;
        _mainSpriteLayer.actions = meowNoAnimActions();
        _mainSpriteLayer.zPosition = 0.0;
        _mainSpriteLayer.hidden = YES;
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

- (BOOL)isFlipped {
    return YES;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    (void)event;
    return YES;
}

- (void)layout {
    [super layout];
    _sceneHost.frame = self.bounds;
    _particleLayerGroup.frame = self.bounds;
}

- (void)applyActorDesc:(const MeowActorLayerDesc *)d backingScale:(CGFloat)scale {
    if (!d || d->drawW < 2.0f || d->drawH < 2.0f) {
        if (!_mainShadowLayer.hidden) {
            _mainShadowLayer.hidden = YES;
        }
        if (!_mainSpriteLayer.hidden) {
            _mainSpriteLayer.hidden = YES;
        }
        return;
    }
    if (d->shadowRX >= 1.4f && d->shadowRY >= 1.4f && d->shadowAlpha > 0.01f) {
        _mainShadowLayer.contentsScale = scale;
        _mainShadowLayer.bounds = CGRectMake(0, 0, (CGFloat)(d->shadowRX * 2.0f), (CGFloat)(d->shadowRY * 2.0f));
        _mainShadowLayer.position = CGPointMake((CGFloat)d->shadowCX, (CGFloat)d->shadowCY);
        _mainShadowLayer.opacity = MIN(1.0f, MAX(0.0f, d->shadowAlpha));
        if (_mainShadowLayer.hidden) {
            _mainShadowLayer.hidden = NO;
        }
    } else if (!_mainShadowLayer.hidden) {
        _mainShadowLayer.hidden = YES;
    }
    CGImageRef cellImg = (CGImageRef)meowDarwinLookupAtlasCell(d->atlasID, d->gpuRow, d->gpuCol);
    if (!cellImg) {
        if (!_mainSpriteLayer.hidden) {
            _mainSpriteLayer.hidden = YES;
        }
        return;
    }
    _mainSpriteLayer.contentsScale = scale;
    _mainSpriteLayer.contents = (__bridge id)cellImg;
    CGImageRelease(cellImg);
    _mainSpriteLayer.bounds = CGRectMake(0, 0, (CGFloat)d->drawW, (CGFloat)d->drawH);
    _mainSpriteLayer.position = CGPointMake((CGFloat)(d->drawX + d->drawW * 0.5f), (CGFloat)(d->drawY + d->drawH * 0.5f));
    CATransform3D t = CATransform3DIdentity;
    if (fabsf(d->tiltRad) > 0.0005f) {
        t = CATransform3DRotate(t, (CGFloat)d->tiltRad, 0.0, 0.0, 1.0);
    }
    if (d->mirrored != 0) {
        t = CATransform3DScale(t, -1.0, 1.0, 1.0);
    }
    _mainSpriteLayer.transform = t;
    if (_mainSpriteLayer.hidden) {
        _mainSpriteLayer.hidden = NO;
    }
}

- (void)applyParticles:(const MeowParticleDesc *)ps count:(int)count backingScale:(CGFloat)scale {
    int n = 0;
    if (ps && count > 0) {
        n = count > MEOW_MAX_PARTICLES ? MEOW_MAX_PARTICLES : count;
    }
    for (int i = 0; i < n; i++) {
        CALayer *pl = _particleLayers[i];
        CGFloat sz = MAX(3.0, (CGFloat)ps[i].size);
        pl.contentsScale = scale;
        pl.contents = (__bridge id)(CGImageRef)meowDarwinSharedParticleImage(ps[i].kind);
        pl.bounds = CGRectMake(0, 0, sz, sz);
        pl.position = CGPointMake((CGFloat)ps[i].cx, (CGFloat)ps[i].cy);
        pl.opacity = MIN(1.0f, MAX(0.0f, ps[i].alpha));
        if (pl.hidden) {
            pl.hidden = NO;
        }
    }
    for (int i = n; i < (int)_particleLayers.count; i++) {
        CALayer *pl = _particleLayers[i];
        if (!pl.hidden) {
            pl.hidden = YES;
        }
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
    if (!self.window || _winID == 0) {
        return nil;
    }
    return meowHostShouldAcceptViewHit(_winID) ? self : nil;
}

- (void)mouseDown:(NSEvent *)ev {
    meowHostLeftMouseDown(_winID, ev ? ev.timestamp : 0.0);
}

- (void)mouseDragged:(NSEvent *)ev {
    meowHostLeftMouseDragged(ev ? ev.timestamp : 0.0);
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

void *meowCreateOverlayPanel(uint32_t winID, double x, double y, double w, double h, void **outCanvasView) {
    NSRect rect = NSMakeRect((CGFloat)x, (CGFloat)y, (CGFloat)w, (CGFloat)h);
    NSWindowStyleMask mask = NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel;
    MeowOverlayPanel *panel = [[MeowOverlayPanel alloc] initWithContentRect:rect
                                                                  styleMask:mask
                                                                    backing:NSBackingStoreBuffered
                                                                      defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.hasShadow = NO;
    panel.level = NSFloatingWindowLevel;
    panel.hidesOnDeactivate = NO;
    panel.releasedWhenClosed = NO;
    panel.ignoresMouseEvents = YES;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                               NSWindowCollectionBehaviorStationary |
                               NSWindowCollectionBehaviorFullScreenAuxiliary |
                               NSWindowCollectionBehaviorIgnoresCycle;
    MeowCanvasView *cv = [[MeowCanvasView alloc] initWithFrame:NSMakeRect(0, 0, rect.size.width, rect.size.height)
                                                         winID:winID];
    panel.contentView = cv;
    if (outCanvasView) {
        *outCanvasView = (__bridge_retained void *)cv;
    }
    return (__bridge_retained void *)panel;
}

void meowUpdateCanvasView(void *canvasViewPtr, const MeowActorLayerDesc *actor, const MeowParticleDesc *particles, int particleCount, double backingScale) {
    if (!canvasViewPtr) {
        return;
    }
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
    if (panel) {
        [panel orderOut:nil];
    }
    if (cv) {
        [cv clearAllLayerContents];
        [cv.sceneHost removeFromSuperview];
        [cv removeFromSuperview];
    }
    if (panel) {
        panel.contentView = nil;
        [panel close];
    }
}
