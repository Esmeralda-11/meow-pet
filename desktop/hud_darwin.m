//go:build darwin

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include <unistd.h>
#include "darwin_internal.h"

static NSDictionary<NSString *, id> *meowHUDNoAnim(void) {
    static NSDictionary<NSString *, id> *acts = nil;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        NSNull *n = [NSNull null];
        acts = @{
            @"contents": n,
            @"bounds": n,
            @"position": n,
            @"frame": n,
            @"transform": n,
            @"opacity": n,
            @"hidden": n,
            @"sublayers": n,
            @"backgroundColor": n,
            @"borderColor": n,
            @"borderWidth": n,
            @"shadowOpacity": n,
            @"shadowRadius": n,
            @"shadowOffset": n,
            @"shadowPath": n,
            @"path": n,
            @"fillColor": n,
            @"strokeColor": n
        };
    });
    return acts;
}

static NSColor *meowCol(int r, int g, int b, CGFloat a) {
    return [NSColor colorWithSRGBRed:(r / 255.0)
                               green:(g / 255.0)
                                blue:(b / 255.0)
                               alpha:a];
}

static NSTextField *meowMakeLabel(CGFloat size, NSFontWeight weight, BOOL wrap2, NSTextAlignment align) {
    NSTextField *tf = wrap2 ? [NSTextField wrappingLabelWithString:@""] : [NSTextField labelWithString:@""];
    tf.font = [NSFont systemFontOfSize:size weight:weight];
    tf.alignment = align;
    tf.lineBreakMode = wrap2 ? NSLineBreakByWordWrapping : NSLineBreakByTruncatingTail;
    if (wrap2) {
        tf.maximumNumberOfLines = 2;
        if (tf.cell) {
            tf.cell.truncatesLastVisibleLine = YES;
        }
    }
    return tf;
}

static void meowStyleCardLayer(CALayer *ly, CGFloat rad, NSSize sz, NSColor *bg, NSColor *bd, BOOL dark) {
    ly.cornerRadius = rad;
    ly.masksToBounds = NO;
    ly.backgroundColor = [bg CGColor];
    ly.borderWidth = 1.0;
    ly.borderColor = [bd CGColor];
    ly.shadowColor = [[NSColor blackColor] CGColor];
    ly.shadowOpacity = dark ? 0.36f : 0.13f;
    ly.shadowRadius = dark ? 9.0 : 7.0;
    ly.shadowOffset = CGSizeMake(0.0, dark ? -3.0 : -2.0);
    if (sz.width > 1.0 && sz.height > 1.0) {
        CGFloat cr = fmin(rad, fmin(sz.width * 0.5, sz.height * 0.5));
        CGPathRef sp = CGPathCreateWithRoundedRect(CGRectMake(0, 0, sz.width, sz.height), cr, cr, NULL);
        ly.shadowPath = sp;
        CGPathRelease(sp);
    }
}

@interface MeowHUDRootView : NSView
@end

@implementation MeowHUDRootView
- (BOOL)isFlipped {
    return YES;
}

- (NSView *)hitTest:(NSPoint)point {
    NSView *hit = [super hitTest:point];
    return (hit == self) ? nil : hit;
}
@end

@interface MeowStatusPillView : NSView {
    CALayer *_dot;
    NSTextField *_label;
    NSString *_lastText;
    CGFloat _cw;
    CGFloat _ch;
}
- (NSSize)configure:(NSString *)badge dotR:(int)dr dotG:(int)dg dotB:(int)db dark:(BOOL)dark;
@end

@implementation MeowStatusPillView

- (instancetype)initWithFrame:(NSRect)f {
    if ((self = [super initWithFrame:f])) {
        self.wantsLayer = YES;
        self.layer.actions = meowHUDNoAnim();

        _dot = [CALayer layer];
        _dot.cornerRadius = 3.25;
        _dot.actions = meowHUDNoAnim();
        [self.layer addSublayer:_dot];

        _label = meowMakeLabel(11.5, NSFontWeightSemibold, NO, NSTextAlignmentLeft);
        [self addSubview:_label];
    }
    return self;
}

- (NSView *)hitTest:(NSPoint)p {
    (void)p;
    return nil;
}

- (NSSize)configure:(NSString *)badge dotR:(int)dr dotG:(int)dg dotB:(int)db dark:(BOOL)dark {
    if (![_lastText isEqualToString:badge]) {
        _lastText = [badge copy];
        _label.stringValue = _lastText;
        [_label sizeToFit];
        _cw = ceil(_label.frame.size.width);
        _ch = ceil(_label.frame.size.height);
    }
    const CGFloat h = 24.0;
    const CGFloat padX = 10.0;
    CGFloat sw = fmin(_cw, 136.0);
    CGFloat pw = fmin(220.0, fmax(54.0, ceil(padX + 11.0 + sw + padX - 2.0)));
    _dot.backgroundColor = [meowCol(dr, dg, db, 1.0) CGColor];
    _dot.frame = CGRectMake(padX, round((h - 6.5) * 0.5), 6.5, 6.5);
    _label.textColor = dark ? meowCol(245, 246, 243, 1.0) : meowCol(28, 28, 30, 1.0);
    _label.frame = NSMakeRect(padX + 11.0, round((h - _ch) * 0.5), sw, _ch);

    NSSize sz = NSMakeSize(pw, h);
    NSColor *bg = dark ? meowCol(28, 29, 27, 0.90) : meowCol(252, 251, 248, 0.92);
    NSColor *bd = dark ? [NSColor colorWithSRGBRed:1 green:1 blue:1 alpha:0.15] : meowCol(28, 28, 30, 0.12);
    meowStyleCardLayer(self.layer, 12.0, sz, bg, bd, dark);
    return sz;
}

@end

@interface MeowSpeechBubbleView : NSView {
    CAShapeLayer *_shape;
    CALayer *_dot;
    NSTextField *_label;
    NSString *_lastSpeech;
    BOOL _lastDot;
    CGFloat _cw;
    CGFloat _ch;
}
- (NSSize)measure:(NSString *)speech showTail:(BOOL)showTail showDot:(BOOL)showDot;
- (void)applySize:(NSSize)sz tailX:(CGFloat)tailX showTail:(BOOL)showTail showDot:(BOOL)showDot dotR:(int)dr dotG:(int)dg dotB:(int)db dark:(BOOL)dark;
@end

@implementation MeowSpeechBubbleView

- (instancetype)initWithFrame:(NSRect)f {
    if ((self = [super initWithFrame:f])) {
        self.wantsLayer = YES;
        self.layer.masksToBounds = NO;
        self.layer.actions = meowHUDNoAnim();

        _shape = [CAShapeLayer layer];
        _shape.lineWidth = 1.0;
        _shape.lineJoin = kCALineJoinRound;
        _shape.actions = meowHUDNoAnim();
        [self.layer addSublayer:_shape];

        _dot = [CALayer layer];
        _dot.cornerRadius = 3.25;
        _dot.actions = meowHUDNoAnim();
        _dot.hidden = YES;
        [self.layer addSublayer:_dot];

        _label = meowMakeLabel(12.0, NSFontWeightMedium, YES, NSTextAlignmentCenter);
        [self addSubview:_label];
    }
    return self;
}

- (NSView *)hitTest:(NSPoint)p {
    (void)p;
    return nil;
}

- (NSSize)measure:(NSString *)speech showTail:(BOOL)showTail showDot:(BOOL)showDot {
    const CGFloat maxW = 210.0;
    const CGFloat padX = 11.0;
    const CGFloat padY = 6.0;
    const CGFloat dotLead = showDot ? 11.5 : 0.0;
    if (![_lastSpeech isEqualToString:speech] || _lastDot != showDot) {
        _lastSpeech = [speech copy];
        _lastDot = showDot;
        _label.alignment = showDot ? NSTextAlignmentLeft : NSTextAlignmentCenter;
        _label.stringValue = _lastSpeech;
        CGFloat availW = maxW - padX * 2.0 - dotLead;
        NSSize fit = [_label.cell cellSizeForBounds:NSMakeRect(0, 0, availW, 68.0)];
        _cw = fmin(availW, ceil(fit.width) + 6.0);
        _ch = ceil(fit.height);
    }
    CGFloat width = fmin(maxW, fmax(54.0, _cw + padX * 2.0 + dotLead));
    CGFloat height = fmax(26.0, _ch + padY * 2.0) + (showTail ? 5.0 : 0.0);
    return NSMakeSize(width, height);
}

- (void)applySize:(NSSize)sz tailX:(CGFloat)tailX showTail:(BOOL)showTail showDot:(BOOL)showDot dotR:(int)dr dotG:(int)dg dotB:(int)db dark:(BOOL)dark {
    CGFloat tailH = showTail ? 5.0 : 0.0;
    CGFloat bw = sz.width;
    CGFloat bh = sz.height - tailH;
    CGFloat padX = 11.0;
    CGFloat dotLead = showDot ? 11.5 : 0.0;
    CGFloat labelY = tailH + round((bh - _ch) * 0.5);

    _label.textColor = dark ? meowCol(245, 246, 243, 1.0) : meowCol(28, 28, 30, 1.0);
    _label.alignment = showDot ? NSTextAlignmentLeft : NSTextAlignmentCenter;
    CGFloat labelX = showDot ? (padX + dotLead) : round((bw - _cw) * 0.5);
    _label.frame = NSMakeRect(labelX, labelY, _cw, _ch);

    _dot.hidden = !showDot;
    if (showDot) {
        CGFloat dotY = (_ch > 20.0) ? (labelY + _ch - 11.0) : (tailH + round((bh - 6.5) * 0.5));
        _dot.backgroundColor = [meowCol(dr, dg, db, 1.0) CGColor];
        _dot.frame = CGRectMake(padX, dotY, 6.5, 6.5);
    }

    CGFloat x0 = 0.5;
    CGFloat y0 = tailH;
    CGFloat x1 = bw - 0.5;
    CGFloat y1 = tailH + bh - 0.5;
    CGFloat r = fmin(11.0, fmin((x1 - x0) * 0.5, (y1 - y0) * 0.5));

    CGMutablePathRef path = CGPathCreateMutable();
    CGPathMoveToPoint(path, NULL, x0 + r, y1);
    CGPathAddLineToPoint(path, NULL, x1 - r, y1);
    CGPathAddArcToPoint(path, NULL, x1, y1, x1, y1 - r, r);
    CGPathAddLineToPoint(path, NULL, x1, y0 + r);
    CGPathAddArcToPoint(path, NULL, x1, y0, x1 - r, y0, r);
    if (showTail) {
        CGFloat tcx = fmin(x1 - r - 6.0, fmax(x0 + r + 6.0, tailX));
        CGPathAddLineToPoint(path, NULL, tcx + 5.2, y0);
        CGPathAddArcToPoint(path, NULL, tcx, 0.4, tcx - 5.2, y0, 1.5);
        CGPathAddLineToPoint(path, NULL, tcx - 5.2, y0);
    }
    CGPathAddLineToPoint(path, NULL, x0 + r, y0);
    CGPathAddArcToPoint(path, NULL, x0, y0, x0, y0 + r, r);
    CGPathAddLineToPoint(path, NULL, x0, y1 - r);
    CGPathAddArcToPoint(path, NULL, x0, y1, x0 + r, y1, r);
    CGPathCloseSubpath(path);

    NSColor *fillCol = dark ? meowCol(28, 29, 27, 0.90) : meowCol(252, 251, 248, 0.92);
    NSColor *strokeCol = dark ? [NSColor colorWithSRGBRed:1 green:1 blue:1 alpha:0.15] : meowCol(28, 28, 30, 0.12);
    _shape.fillColor = [fillCol CGColor];
    _shape.strokeColor = [strokeCol CGColor];
    _shape.frame = CGRectMake(0, 0, bw, sz.height);
    _shape.path = path;

    self.layer.shadowColor = [[NSColor blackColor] CGColor];
    self.layer.shadowOpacity = dark ? 0.36f : 0.13f;
    self.layer.shadowRadius = dark ? 9.0 : 7.0;
    self.layer.shadowOffset = CGSizeMake(0.0, dark ? -3.0 : -2.0);
    self.layer.shadowPath = path;
    CGPathRelease(path);
}

@end

@interface MeowAttentionCardView : NSView {
    CALayer *_dot;
    CAShapeLayer *_closeX;
    NSTextField *_title;
    NSTextField *_body;
    NSTextField *_hint;
    NSRect _closeHitRect;
    BOOL _showClose;
    BOOL _locked;
    uint64_t _revision;
    int _downZone;
}
- (NSSize)configure:(const MeowHUDState *)hud dark:(BOOL)dark;
- (void)playEntranceBounce;
@end

@implementation MeowAttentionCardView

- (instancetype)initWithFrame:(NSRect)f {
    if ((self = [super initWithFrame:f])) {
        self.wantsLayer = YES;
        self.layer.actions = meowHUDNoAnim();

        _dot = [CALayer layer];
        _dot.cornerRadius = 3.25;
        _dot.actions = meowHUDNoAnim();
        [self.layer addSublayer:_dot];

        _closeX = [CAShapeLayer layer];
        _closeX.lineWidth = 1.5;
        _closeX.lineCap = kCALineCapRound;
        _closeX.fillColor = NULL;
        _closeX.actions = meowHUDNoAnim();
        [self.layer addSublayer:_closeX];

        _title = meowMakeLabel(11.5, NSFontWeightSemibold, NO, NSTextAlignmentLeft);
        _body = meowMakeLabel(12.0, NSFontWeightMedium, YES, NSTextAlignmentLeft);
        _hint = meowMakeLabel(10.5, NSFontWeightMedium, NO, NSTextAlignmentLeft);
        [self addSubview:_title];
        [self addSubview:_body];
        [self addSubview:_hint];
    }
    return self;
}

- (BOOL)isFlipped {
    return YES;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)ev {
    (void)ev;
    return YES;
}

- (NSView *)hitTest:(NSPoint)point {
    if (_locked || self.hidden) {
        return nil;
    }
    NSPoint localPt = [self convertPoint:point fromView:self.superview];
    return NSPointInRect(localPt, self.bounds) ? self : nil;
}

- (int)zoneAt:(NSEvent *)ev {
    if (_locked || !ev) {
        return 0;
    }
    NSPoint pt = [self convertPoint:ev.locationInWindow fromView:nil];
    if (!NSPointInRect(pt, self.bounds)) {
        return 0;
    }
    if (_showClose && NSPointInRect(pt, _closeHitRect)) {
        return 1;
    }
    return 2;
}

- (void)mouseDown:(NSEvent *)ev {
    _downZone = [self zoneAt:ev];
}

- (void)mouseUp:(NSEvent *)ev {
    int up = [self zoneAt:ev];
    int dz = _downZone;
    _downZone = 0;
    if (dz != 0 && dz == up) {
        int act = (dz == 1) ? MEOW_HUD_ACTION_DISMISS : MEOW_HUD_ACTION_ACTIVATE;
        goDarwinHUDAction(act, _revision);
    }
}

- (void)rightMouseDown:(NSEvent *)ev {
    (void)ev;
}

- (void)rightMouseUp:(NSEvent *)ev {
    if ([self zoneAt:ev] != 0) {
        goDarwinHUDAction(MEOW_HUD_ACTION_DISMISS, _revision);
    }
}

- (void)playEntranceBounce {
    [self.layer removeAnimationForKey:@"meowOnceBounce"];
    CASpringAnimation *sp = [CASpringAnimation animationWithKeyPath:@"transform.translation.y"];
    sp.fromValue = @(6.0);
    sp.toValue = @(0.0);
    sp.mass = 1.0;
    sp.stiffness = 185.0;
    sp.damping = 17.0;
    sp.duration = 0.8;
    sp.repeatCount = 0;
    sp.removedOnCompletion = YES;
    [self.layer addAnimation:sp forKey:@"meowOnceBounce"];
}

- (NSSize)configure:(const MeowHUDState *)hud dark:(BOOL)dark {
    _locked = (hud->locked != 0);
    _showClose = (hud->showCloseBtn != 0 && !_locked);
    _revision = hud->revision;

    NSString *title = hud->title ? [NSString stringWithUTF8String:hud->title] : @"";
    NSString *body = hud->body ? [NSString stringWithUTF8String:hud->body] : @"";
    NSString *hint = hud->unlockHint ? [NSString stringWithUTF8String:hud->unlockHint] : @"";

    NSColor *bgCol = meowCol(hud->bgR, hud->bgG, hud->bgB, 0.97);
    NSColor *bdCol = meowCol(hud->borderR, hud->borderG, hud->borderB, 1.0);
    NSColor *txtCol = meowCol(hud->textR, hud->textG, hud->textB, 1.0);
    NSColor *subCol = meowCol(hud->textR, hud->textG, hud->textB, 0.76);

    _dot.backgroundColor = [meowCol(hud->dotR, hud->dotG, hud->dotB, 1.0) CGColor];
    _title.textColor = txtCol;
    _body.textColor = txtCol;
    _hint.textColor = subCol;

    if (hud->collapsedToPill != 0) {
        if (hint.length > 0) {
            _title.stringValue = [NSString stringWithFormat:@"%@ · %@", title, hint];
        } else {
            _title.stringValue = title;
        }
        [_title sizeToFit];
        CGFloat tw = fmin(206.0, ceil(_title.frame.size.width));
        CGFloat th = ceil(_title.frame.size.height);
        const CGFloat pillH = 26.0;
        const CGFloat padX = 10.0;
        CGFloat pw = fmax(96.0, padX + 11.0 + tw + padX);

        _dot.frame = CGRectMake(padX, round((pillH - 6.5) * 0.5), 6.5, 6.5);
        _title.frame = NSMakeRect(padX + 11.0, round((pillH - th) * 0.5), tw, th);
        _body.hidden = YES;
        _hint.hidden = YES;
        _closeX.hidden = YES;
        _closeHitRect = NSZeroRect;

        NSSize sz = NSMakeSize(pw, pillH);
        meowStyleCardLayer(self.layer, 13.0, sz, bgCol, bdCol, dark);
        return sz;
    }

    const CGFloat padX = 11.0;
    const CGFloat padTop = 7.0;
    const CGFloat padBot = 8.0;
    const CGFloat topRowH = 22.0;
    const CGFloat maxBodyW = 210.0;

    _title.stringValue = title;
    [_title sizeToFit];
    CGFloat titleW = fmin(maxBodyW - (_showClose ? 39.0 : 12.0), ceil(_title.frame.size.width));
    CGFloat titleH = ceil(_title.frame.size.height);

    _body.stringValue = body;
    _body.hidden = (body.length == 0);
    NSSize bf = (body.length > 0) ? [_body.cell cellSizeForBounds:NSMakeRect(0, 0, maxBodyW, 64.0)] : NSZeroSize;
    CGFloat bodyW = fmin(maxBodyW, ceil(bf.width) + 2.0);
    CGFloat bodyH = ceil(bf.height);

    CGFloat hintW = 0.0;
    CGFloat hintH = 0.0;
    if (hint.length > 0) {
        _hint.stringValue = hint;
        [_hint sizeToFit];
        hintW = fmin(maxBodyW, ceil(_hint.frame.size.width));
        hintH = ceil(_hint.frame.size.height);
        _hint.hidden = NO;
    } else {
        _hint.hidden = YES;
    }

    CGFloat titleSpan = 11.0 + titleW + (_showClose ? 28.0 : 0.0);
    CGFloat innerW = fmin(maxBodyW, fmax(132.0, fmax(titleSpan, fmax(bodyW, hintW))));
    CGFloat cardW = innerW + padX * 2.0;

    _dot.frame = CGRectMake(padX, padTop + round((topRowH - 6.5) * 0.5), 6.5, 6.5);
    _title.frame = NSMakeRect(padX + 11.0, padTop + round((topRowH - titleH) * 0.5), titleW, titleH);

    if (_showClose) {
        _closeHitRect = NSMakeRect(cardW - padX - 20.0, padTop, 22.0, 22.0);
        CGFloat cx = NSMidX(_closeHitRect);
        CGFloat cy = NSMidY(_closeHitRect);
        CGMutablePathRef xp = CGPathCreateMutable();
        CGPathMoveToPoint(xp, NULL, cx - 4.0, cy - 4.0);
        CGPathAddLineToPoint(xp, NULL, cx + 4.0, cy + 4.0);
        CGPathMoveToPoint(xp, NULL, cx + 4.0, cy - 4.0);
        CGPathAddLineToPoint(xp, NULL, cx - 4.0, cy + 4.0);
        _closeX.strokeColor = [subCol CGColor];
        _closeX.frame = CGRectMake(0, 0, cardW, topRowH + padTop * 2.0);
        _closeX.path = xp;
        _closeX.hidden = NO;
        CGPathRelease(xp);
    } else {
        _closeX.hidden = YES;
        _closeHitRect = NSZeroRect;
    }

    CGFloat curY = padTop + topRowH + 3.0;
    if (bodyH > 0.0) {
        _body.frame = NSMakeRect(padX, curY, innerW, bodyH);
        curY += bodyH;
    }
    if (hintH > 0.0) {
        curY += 3.0;
        _hint.frame = NSMakeRect(padX, curY, innerW, hintH);
        curY += hintH;
    }

    NSSize sz = NSMakeSize(cardW, curY + padBot);
    meowStyleCardLayer(self.layer, 12.0, sz, bgCol, bdCol, dark);
    return sz;
}

@end

@interface MeowHUDPanel : NSPanel
@property (nonatomic, strong) MeowHUDRootView *rootView;
@property (nonatomic, strong) MeowStatusPillView *pillView;
@property (nonatomic, strong) MeowSpeechBubbleView *bubbleView;
@property (nonatomic, strong) MeowAttentionCardView *cardView;
@end

@implementation MeowHUDPanel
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

static MeowHUDPanel *gHUDPanel = nil;

static MeowHUDPanel *meowEnsureHUDPanel(void) {
    if (gHUDPanel) {
        return gHUDPanel;
    }
    NSWindowStyleMask mask = NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel;
    gHUDPanel = [[MeowHUDPanel alloc] initWithContentRect:NSMakeRect(0, 0, 260, 140)
                                                styleMask:mask
                                                  backing:NSBackingStoreBuffered
                                                    defer:NO];
    gHUDPanel.opaque = NO;
    gHUDPanel.backgroundColor = [NSColor clearColor];
    gHUDPanel.hasShadow = NO;
    gHUDPanel.level = NSFloatingWindowLevel + 1;
    gHUDPanel.hidesOnDeactivate = NO;
    gHUDPanel.releasedWhenClosed = NO;
    gHUDPanel.ignoresMouseEvents = YES;
    gHUDPanel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                   NSWindowCollectionBehaviorFullScreenAuxiliary |
                                   NSWindowCollectionBehaviorIgnoresCycle;

    MeowHUDRootView *root = [[MeowHUDRootView alloc] initWithFrame:NSMakeRect(0, 0, 260, 140)];
    root.wantsLayer = YES;
    root.layer.backgroundColor = [[NSColor clearColor] CGColor];
    gHUDPanel.rootView = root;
    gHUDPanel.contentView = root;

    gHUDPanel.pillView = [[MeowStatusPillView alloc] initWithFrame:NSMakeRect(0, 0, 96, 24)];
    gHUDPanel.bubbleView = [[MeowSpeechBubbleView alloc] initWithFrame:NSMakeRect(0, 0, 140, 34)];
    gHUDPanel.cardView = [[MeowAttentionCardView alloc] initWithFrame:NSMakeRect(0, 0, 210, 72)];
    [root addSubview:gHUDPanel.pillView];
    [root addSubview:gHUDPanel.bubbleView];
    [root addSubview:gHUDPanel.cardView];
    return gHUDPanel;
}

void meowDarwinDestroyHUD(void) {
    if (gHUDPanel) {
        [gHUDPanel close];
        gHUDPanel = nil;
    }
}

void meowDarwinRefreshHUDTheme(void) {
    goDarwinOnSync();
}

static void meowPlaceHUDWindow(MeowHUDPanel *panel, double outX, double outY, CGFloat contentW, CGFloat contentH, CGFloat pad) {
    CGFloat winW = contentW + pad * 2.0;
    CGFloat winH = contentH + pad * 2.0;
    CGFloat ph = (CGFloat)meowDarwinPrimaryScreenHeight();
    NSRect wr = NSMakeRect((CGFloat)outX - pad, ph - ((CGFloat)outY - pad) - winH, winW, winH);
    if (!NSEqualRects(panel.frame, wr)) {
        [panel setFrame:wr display:NO];
    }
    panel.rootView.frame = NSMakeRect(0, 0, winW, winH);
}

void meowDarwinPresentHUD(const MeowHUDState *hud) {
    if (!hud || hud->hidden != 0 || hud->mode == MEOW_HUD_MODE_NONE) {
        if (gHUDPanel && gHUDPanel.isVisible) {
            [gHUDPanel orderOut:nil];
        }
        return;
    }

    MeowHUDPanel *panel = meowEnsureHUDPanel();
    BOOL dark = (meowDarwinIsDarkMode() != 0);
    const CGFloat pad = 16.0;
    double outX = 0.0;
    double outY = 0.0;
    double outTailX = 0.0;
    int outShowTail = 0;

    if (hud->mode == MEOW_HUD_MODE_ATTENTION) {
        panel.pillView.hidden = YES;
        panel.bubbleView.hidden = YES;
        NSSize csz = [panel.cardView configure:hud dark:dark];
        goDarwinPlaceHUD(
            hud->headX, hud->headTopY,
            hud->catL, hud->catT, hud->catR, hud->catB,
            hud->workL, hud->workT, hud->workR, hud->workB,
            csz.width, csz.height, 1,
            &outX, &outY, &outTailX, &outShowTail
        );
        meowPlaceHUDWindow(panel, outX, outY, csz.width, csz.height, pad);
        panel.cardView.frame = NSMakeRect(pad, pad, csz.width, csz.height);
        panel.cardView.hidden = NO;
        if (hud->triggerEntrance != 0) {
            [panel.cardView playEntranceBounce];
        }
        BOOL ignore = (hud->locked != 0);
        if (panel.ignoresMouseEvents != ignore) {
            panel.ignoresMouseEvents = ignore;
        }
        if (!panel.isVisible) {
            [panel orderFrontRegardless];
        }
        return;
    }

    panel.cardView.hidden = YES;
    NSString *bubStr = hud->bubbleText ? [NSString stringWithUTF8String:hud->bubbleText] : @"";
    NSString *pillStr = hud->pillText ? [NSString stringWithUTF8String:hud->pillText] : @"";
    BOOL showBubDot = (hud->showBubbleDot != 0);

    if (bubStr.length > 0) {
        panel.pillView.hidden = YES;
        NSSize bubProbe = [panel.bubbleView measure:bubStr showTail:YES showDot:showBubDot];
        goDarwinPlaceHUD(
            hud->headX, hud->headTopY,
            hud->catL, hud->catT, hud->catR, hud->catB,
            hud->workL, hud->workT, hud->workR, hud->workB,
            bubProbe.width, bubProbe.height, 0,
            &outX, &outY, &outTailX, &outShowTail
        );
        BOOL showTail = (outShowTail != 0);
        NSSize bubSz = showTail ? bubProbe : [panel.bubbleView measure:bubStr showTail:NO showDot:showBubDot];
        meowPlaceHUDWindow(panel, outX, outY, bubSz.width, bubSz.height, pad);
        panel.bubbleView.frame = NSMakeRect(pad, pad, bubSz.width, bubSz.height);
        [panel.bubbleView applySize:bubSz
                              tailX:(CGFloat)outTailX
                           showTail:showTail
                            showDot:showBubDot
                               dotR:hud->dotR
                               dotG:hud->dotG
                               dotB:hud->dotB
                               dark:dark];
        panel.bubbleView.hidden = NO;
    } else if (pillStr.length > 0) {
        panel.bubbleView.hidden = YES;
        NSSize pillSz = [panel.pillView configure:pillStr
                                             dotR:hud->dotR
                                             dotG:hud->dotG
                                             dotB:hud->dotB
                                             dark:dark];
        goDarwinPlaceHUD(
            hud->headX, hud->headTopY,
            hud->catL, hud->catT, hud->catR, hud->catB,
            hud->workL, hud->workT, hud->workR, hud->workB,
            pillSz.width, pillSz.height, 0,
            &outX, &outY, &outTailX, &outShowTail
        );
        meowPlaceHUDWindow(panel, outX, outY, pillSz.width, pillSz.height, pad);
        panel.pillView.frame = NSMakeRect(pad, pad, pillSz.width, pillSz.height);
        panel.pillView.hidden = NO;
    } else {
        if (panel.isVisible) {
            [panel orderOut:nil];
        }
        return;
    }

    if (!panel.ignoresMouseEvents) {
        panel.ignoresMouseEvents = YES;
    }
    if (!panel.isVisible) {
        [panel orderFrontRegardless];
    }
}

static int meowActivateHostOnMain(int pid, NSString *csv) {
    pid_t selfPID = getpid();
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    if (pid > 1 && (pid_t)pid != selfPID) {
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid];
        if (app && !app.terminated &&
            app.activationPolicy == NSApplicationActivationPolicyRegular &&
            [app activateWithOptions:NSApplicationActivateIgnoringOtherApps]) {
            return 1;
        }
    }
    for (NSString *raw in [csv componentsSeparatedByString:@","]) {
        NSString *bid = [raw stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
        if (bid.length == 0) {
            continue;
        }
        for (NSRunningApplication *cand in [NSRunningApplication runningApplicationsWithBundleIdentifier:bid]) {
            if (cand && !cand.terminated &&
                cand.processIdentifier != selfPID &&
                cand.activationPolicy == NSApplicationActivationPolicyRegular &&
                [cand activateWithOptions:NSApplicationActivateIgnoringOtherApps]) {
                return 1;
            }
        }
    }
#pragma clang diagnostic pop
    return 0;
}

int meowDarwinActivateHostWindow(int pid, const char *bundleIDsCSV) {
    if (!meowDarwinIsAppRunning()) {
        return 0;
    }
    NSString *csv = bundleIDsCSV ? [NSString stringWithUTF8String:bundleIDsCSV] : @"";
    if ([NSThread isMainThread]) {
        return meowActivateHostOnMain(pid, csv);
    }
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block int ok = 0;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (meowDarwinIsAppRunning()) {
            ok = meowActivateHostOnMain(pid, csv);
        }
        dispatch_semaphore_signal(sem);
    });
    dispatch_time_t timeout = dispatch_time(DISPATCH_TIME_NOW, (int64_t)(350 * NSEC_PER_MSEC));
    if (dispatch_semaphore_wait(sem, timeout) != 0) {
        return 0;
    }
    return ok;
}
