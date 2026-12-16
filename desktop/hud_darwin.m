//go:build darwin

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include <unistd.h>
#include "darwin_internal.h"

static const CGFloat kPad = 16.0;

static NSDictionary<NSString *, id> *meowNoAnim(void) {
    static NSDictionary<NSString *, id> *acts = nil;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        NSMutableDictionary *d = [NSMutableDictionary dictionaryWithCapacity:20];
        NSString *ks = @"contents bounds position frame transform opacity hidden sublayers "
                       @"backgroundColor borderColor borderWidth shadowOpacity shadowRadius "
                       @"shadowOffset shadowPath path fillColor strokeColor";
        for (NSString *k in [ks componentsSeparatedByString:@" "]) {
            d[k] = [NSNull null];
        }
        acts = [d copy];
    });
    return acts;
}

static NSColor *meowCol(int r, int g, int b, CGFloat a) {
    return [NSColor colorWithSRGBRed:(r / 255.0) green:(g / 255.0) blue:(b / 255.0) alpha:a];
}

static NSTextField *meowLabel(CGFloat sz, NSFontWeight wt, BOOL wrap2) {
    NSTextField *tf = wrap2 ? [NSTextField wrappingLabelWithString:@""] : [NSTextField labelWithString:@""];
    tf.font = [NSFont systemFontOfSize:sz weight:wt];
    tf.alignment = NSTextAlignmentLeft;
    tf.lineBreakMode = wrap2 ? NSLineBreakByWordWrapping : NSLineBreakByTruncatingTail;
    if (wrap2) {
        tf.maximumNumberOfLines = 2;
        if (tf.cell) {
            tf.cell.truncatesLastVisibleLine = YES;
        }
    }
    return tf;
}

static NSSize meowFitLine(NSTextField *tf, NSString *s, NSColor *col, CGFloat maxW) {
    tf.hidden = (s.length == 0);
    if (s.length == 0) {
        return NSZeroSize;
    }
    tf.textColor = col;
    tf.stringValue = s;
    [tf sizeToFit];
    return NSMakeSize(fmin(maxW, ceil(tf.frame.size.width)), ceil(tf.frame.size.height));
}

static NSSize meowFitWrap(NSTextField *tf, NSString *s, NSColor *col, NSTextAlignment al, CGFloat maxW, CGFloat padW) {
    tf.hidden = (s.length == 0);
    if (s.length == 0) {
        return NSZeroSize;
    }
    tf.alignment = al;
    tf.textColor = col;
    tf.stringValue = s;
    NSSize fit = [tf.cell cellSizeForBounds:NSMakeRect(0, 0, maxW, 68.0)];
    return NSMakeSize(fmin(maxW, ceil(fit.width) + padW), ceil(fit.height));
}

static CGPathRef meowCapsulePath(CGFloat bw, CGFloat bh, CGFloat rad, CGFloat tailX, CGFloat tailH) {
    CGFloat x0 = 0.5, y0 = 0.5, x1 = bw - 0.5, y1 = bh - 0.5;
    CGFloat r = fmin(rad, fmin((x1 - x0) * 0.5, (y1 - y0) * 0.5));
    if (tailH <= 0.0) {
        return CGPathCreateWithRoundedRect(CGRectMake(x0, y0, x1 - x0, y1 - y0), r, r, NULL);
    }
    CGMutablePathRef p = CGPathCreateMutable();
    CGPathMoveToPoint(p, NULL, x0 + r, y0);
    CGPathAddLineToPoint(p, NULL, x1 - r, y0);
    CGPathAddArcToPoint(p, NULL, x1, y0, x1, y0 + r, r);
    CGPathAddLineToPoint(p, NULL, x1, y1 - r);
    CGPathAddArcToPoint(p, NULL, x1, y1, x1 - r, y1, r);
    CGFloat tcx = fmin(x1 - r - 6.0, fmax(x0 + r + 6.0, tailX));
    CGPathAddLineToPoint(p, NULL, tcx + 5.2, y1);
    CGPathAddArcToPoint(p, NULL, tcx, y1 + tailH - 0.4, tcx - 5.2, y1, 1.5);
    CGPathAddLineToPoint(p, NULL, tcx - 5.2, y1);
    CGPathAddLineToPoint(p, NULL, x0 + r, y1);
    CGPathAddArcToPoint(p, NULL, x0, y1, x0, y1 - r, r);
    CGPathAddLineToPoint(p, NULL, x0, y0 + r);
    CGPathAddArcToPoint(p, NULL, x0, y0, x0 + r, y0, r);
    CGPathCloseSubpath(p);
    return p;
}

@interface MeowHUDPanel : NSPanel
@end

@implementation MeowHUDPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
- (NSRect)constrainFrameRect:(NSRect)r toScreen:(NSScreen *)s {
    (void)s;
    return r;
}
@end

@interface MeowHUDView : NSView {
    NSView *_card;
    CAShapeLayer *_shape, *_closeX;
    CALayer *_dot;
    NSTextField *_title, *_body, *_hint;
    NSRect _closeRect;
    BOOL _interactive, _showClose;
    uint64_t _revision;
    int _downZone;
}
- (void)present:(const MeowHUDState *)hud onPanel:(NSPanel *)panel;
@end

@implementation MeowHUDView

- (instancetype)initWithFrame:(NSRect)f {
    if ((self = [super initWithFrame:f])) {
        self.wantsLayer = YES;
        _card = [[NSView alloc] initWithFrame:NSMakeRect(kPad, kPad, 180, 48)];
        _card.wantsLayer = YES;
        _card.layer.masksToBounds = NO;
        _card.layer.actions = meowNoAnim();
        [self addSubview:_card];

        _shape = [CAShapeLayer layer];
        _shape.lineWidth = 1.0;
        _shape.lineJoin = kCALineJoinRound;
        _shape.actions = meowNoAnim();
        [_card.layer addSublayer:_shape];

        _dot = [CALayer layer];
        _dot.cornerRadius = 3.25;
        _dot.actions = meowNoAnim();
        [_card.layer addSublayer:_dot];

        _closeX = [CAShapeLayer layer];
        _closeX.lineWidth = 1.5;
        _closeX.lineCap = kCALineCapRound;
        _closeX.fillColor = NULL;
        _closeX.actions = meowNoAnim();
        [_card.layer addSublayer:_closeX];

        _title = meowLabel(11.5, NSFontWeightSemibold, NO);
        _body = meowLabel(12.0, NSFontWeightMedium, YES);
        _hint = meowLabel(10.5, NSFontWeightMedium, NO);
        [_card addSubview:_title];
        [_card addSubview:_body];
        [_card addSubview:_hint];
    }
    return self;
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)ev {
    (void)ev;
    return YES;
}

- (NSView *)hitTest:(NSPoint)pt {
    if (!_interactive || self.hidden) {
        return nil;
    }
    return NSPointInRect([self convertPoint:pt fromView:self.superview], _card.frame) ? self : nil;
}

- (int)zoneAt:(NSEvent *)ev {
    if (!_interactive || !ev) {
        return 0;
    }
    NSPoint pt = [_card convertPoint:ev.locationInWindow fromView:nil];
    if (!NSPointInRect(pt, _card.bounds)) {
        return 0;
    }
    return (_showClose && NSPointInRect(pt, _closeRect)) ? 1 : 2;
}

- (void)mouseDown:(NSEvent *)ev { _downZone = [self zoneAt:ev]; }
- (void)rightMouseDown:(NSEvent *)ev { (void)ev; }

- (void)mouseUp:(NSEvent *)ev {
    int up = [self zoneAt:ev], dz = _downZone;
    _downZone = 0;
    if (dz != 0 && dz == up) {
        goDarwinHUDAction((dz == 1) ? MEOW_HUD_ACTION_DISMISS : MEOW_HUD_ACTION_ACTIVATE, _revision);
    }
}

- (void)rightMouseUp:(NSEvent *)ev {
    if ([self zoneAt:ev] != 0) {
        goDarwinHUDAction(MEOW_HUD_ACTION_DISMISS, _revision);
    }
}

- (void)styleBox:(NSSize)box rad:(CGFloat)rad tailX:(CGFloat)tx tailH:(CGFloat)th
            fill:(NSColor *)fill stroke:(NSColor *)stroke dark:(BOOL)dark {
    CGPathRef path = meowCapsulePath(box.width, box.height, rad, tx, th);
    _shape.fillColor = [fill CGColor];
    _shape.strokeColor = [stroke CGColor];
    _shape.frame = CGRectMake(0, 0, box.width, box.height + th);
    _shape.path = path;
    _card.layer.shadowColor = [[NSColor blackColor] CGColor];
    _card.layer.shadowOpacity = dark ? 0.36f : 0.13f;
    _card.layer.shadowRadius = dark ? 9.0 : 7.0;
    _card.layer.shadowOffset = CGSizeMake(0.0, dark ? 3.0 : 2.0);
    _card.layer.shadowPath = path;
    CGPathRelease(path);
}

- (NSSize)applyPill:(NSString *)lbl h:(CGFloat)ph minW:(CGFloat)minW maxW:(CGFloat)maxW
              maxTW:(CGFloat)maxTW extra:(CGFloat)extra rad:(CGFloat)rad
               fill:(NSColor *)fill stroke:(NSColor *)stroke txt:(NSColor *)txt
                dot:(NSColor *)dot dark:(BOOL)dark {
    NSSize ts = meowFitLine(_title, lbl, txt, maxTW);
    NSSize sz = NSMakeSize(fmin(maxW, fmax(minW, ceil(extra + ts.width))), ph);
    _dot.hidden = NO;
    _dot.backgroundColor = [dot CGColor];
    _dot.frame = CGRectMake(10.0, round((ph - 6.5) * 0.5), 6.5, 6.5);
    _title.frame = NSMakeRect(21.0, round((ph - ts.height) * 0.5), ts.width, ts.height);
    _body.hidden = YES;
    _hint.hidden = YES;
    _closeX.hidden = YES;
    _closeRect = NSZeroRect;
    [self styleBox:sz rad:rad tailX:0.0 tailH:0.0 fill:fill stroke:stroke dark:dark];
    return sz;
}

- (void)present:(const MeowHUDState *)hud onPanel:(NSPanel *)panel {
    BOOL dark = (meowDarwinIsDarkMode() != 0), showDot = (hud->showBubbleDot != 0);
    BOOL ignoreMouse = YES, wantTail = NO;
    NSString *primary = hud->text ? [NSString stringWithUTF8String:hud->text] : @"";
    NSColor *dotCol = meowCol(hud->dotR, hud->dotG, hud->dotB, 1.0);
    NSColor *gFill = dark ? meowCol(28, 29, 27, 0.90) : meowCol(252, 251, 248, 0.92);
    NSColor *gStroke = dark ? meowCol(255, 255, 255, 0.15) : meowCol(28, 28, 30, 0.12);
    NSColor *gTxt = dark ? meowCol(245, 246, 243, 1.0) : meowCol(28, 28, 30, 1.0);
    NSSize boxSz = NSZeroSize, bubTextSz = NSZeroSize;
    int isAttn = 0;

    _interactive = NO;
    _showClose = NO;

    switch (hud->variant) {
    case MEOW_HUD_VARIANT_PILL:
        boxSz = [self applyPill:primary h:24.0 minW:54.0 maxW:220.0 maxTW:136.0 extra:29.0
                            rad:12.0 fill:gFill stroke:gStroke txt:gTxt dot:dotCol dark:dark];
        break;
    case MEOW_HUD_VARIANT_BUBBLE: {
        CGFloat lead = showDot ? 11.5 : 0.0;
        NSTextAlignment al = showDot ? NSTextAlignmentLeft : NSTextAlignmentCenter;
        bubTextSz = meowFitWrap(_body, primary, gTxt, al, 188.0 - lead, 6.0);
        boxSz = NSMakeSize(fmin(210.0, fmax(54.0, bubTextSz.width + 22.0 + lead)), fmax(26.0, bubTextSz.height + 12.0));
        wantTail = YES;
        break;
    }
    case MEOW_HUD_VARIANT_ATTENTION: {
        BOOL locked = (hud->locked != 0), collapsed = (hud->collapsedToPill != 0);
        isAttn = 1;
        ignoreMouse = locked;
        _interactive = !locked;
        _showClose = (!locked && !collapsed);
        _revision = hud->revision;

        NSString *body = hud->body ? [NSString stringWithUTF8String:hud->body] : @"";
        NSString *hint = hud->unlockHint ? [NSString stringWithUTF8String:hud->unlockHint] : @"";
        NSColor *bgCol = meowCol(hud->bgR, hud->bgG, hud->bgB, 0.97);
        NSColor *bdCol = meowCol(hud->borderR, hud->borderG, hud->borderB, 1.0);
        NSColor *txtCol = meowCol(hud->textR, hud->textG, hud->textB, 1.0);
        NSColor *subCol = meowCol(hud->textR, hud->textG, hud->textB, 0.76);

        if (collapsed) {
            NSString *lbl = (hint.length > 0) ? [NSString stringWithFormat:@"%@ · %@", primary, hint] : primary;
            boxSz = [self applyPill:lbl h:26.0 minW:96.0 maxW:320.0 maxTW:206.0 extra:31.0
                                rad:13.0 fill:bgCol stroke:bdCol txt:txtCol dot:dotCol dark:dark];
            break;
        }
        NSSize ts = meowFitLine(_title, primary, txtCol, 210.0 - (_showClose ? 39.0 : 12.0));
        NSSize bs = meowFitWrap(_body, body, txtCol, NSTextAlignmentLeft, 210.0, 2.0);
        NSSize hs = meowFitLine(_hint, hint, subCol, 210.0);
        CGFloat innerW = fmin(210.0, fmax(132.0, fmax(11.0 + ts.width + (_showClose ? 28.0 : 0.0), fmax(bs.width, hs.width))));
        CGFloat cardW = innerW + 22.0;

        _dot.hidden = NO;
        _dot.backgroundColor = [dotCol CGColor];
        _dot.frame = CGRectMake(11.0, 7.0 + round((22.0 - 6.5) * 0.5), 6.5, 6.5);
        _title.frame = NSMakeRect(22.0, 7.0 + round((22.0 - ts.height) * 0.5), ts.width, ts.height);
        _closeX.hidden = !_showClose;
        _closeRect = _showClose ? NSMakeRect(cardW - 31.0, 7.0, 22.0, 22.0) : NSZeroRect;
        if (_showClose) {
            CGFloat cx = NSMidX(_closeRect), cy = NSMidY(_closeRect);
            CGMutablePathRef xp = CGPathCreateMutable();
            CGPathMoveToPoint(xp, NULL, cx - 4.0, cy - 4.0);
            CGPathAddLineToPoint(xp, NULL, cx + 4.0, cy + 4.0);
            CGPathMoveToPoint(xp, NULL, cx + 4.0, cy - 4.0);
            CGPathAddLineToPoint(xp, NULL, cx - 4.0, cy + 4.0);
            _closeX.strokeColor = [subCol CGColor];
            _closeX.frame = CGRectMake(0, 0, cardW, 36.0);
            _closeX.path = xp;
            CGPathRelease(xp);
        }

        CGFloat curY = 32.0;
        if (bs.height > 0.0) {
            _body.frame = NSMakeRect(11.0, curY, innerW, bs.height);
            curY += bs.height;
        }
        if (hs.height > 0.0) {
            curY += 3.0;
            _hint.frame = NSMakeRect(11.0, curY, innerW, hs.height);
            curY += hs.height;
        }
        boxSz = NSMakeSize(cardW, curY + 8.0);
        [self styleBox:boxSz rad:12.0 tailX:0.0 tailH:0.0 fill:bgCol stroke:bdCol dark:dark];
        break;
    }
    default:
        if (panel.isVisible) {
            [panel orderOut:nil];
        }
        return;
    }

    double outX = 0.0, outY = 0.0, outTailX = 0.0;
    int outShowTail = 0;
    goDarwinPlaceHUD(
        hud->headX, hud->headTopY, hud->catL, hud->catT, hud->catR, hud->catB,
        hud->workL, hud->workT, hud->workR, hud->workB,
        boxSz.width, boxSz.height + (wantTail ? 5.0 : 0.0), isAttn,
        &outX, &outY, &outTailX, &outShowTail
    );

    NSSize totalSz = boxSz;
    if (wantTail) {
        BOOL showTail = (outShowTail != 0);
        CGFloat ly = round((boxSz.height - bubTextSz.height) * 0.5);
        _closeX.hidden = YES;
        _closeRect = NSZeroRect;
        _title.hidden = YES;
        _hint.hidden = YES;
        _body.frame = NSMakeRect(showDot ? 22.5 : round((boxSz.width - bubTextSz.width) * 0.5), ly, bubTextSz.width, bubTextSz.height);
        _dot.hidden = !showDot;
        if (showDot) {
            _dot.backgroundColor = [dotCol CGColor];
            _dot.frame = CGRectMake(11.0, (bubTextSz.height > 20.0) ? (ly + 4.5) : round((boxSz.height - 6.5) * 0.5), 6.5, 6.5);
        }
        [self styleBox:boxSz rad:11.0 tailX:(CGFloat)outTailX tailH:(showTail ? 5.0 : 0.0) fill:gFill stroke:gStroke dark:dark];
        if (showTail) {
            totalSz.height += 5.0;
        }
    }

    CGFloat winW = totalSz.width + kPad * 2.0, winH = totalSz.height + kPad * 2.0;
    NSRect wr = NSMakeRect((CGFloat)outX - kPad, (CGFloat)meowDarwinPrimaryScreenHeight() - ((CGFloat)outY - kPad) - winH, winW, winH);
    if (!NSEqualRects(panel.frame, wr)) {
        [panel setFrame:wr display:NO];
    }
    self.frame = NSMakeRect(0, 0, winW, winH);
    _card.frame = NSMakeRect(kPad, kPad, totalSz.width, totalSz.height);
    if (panel.ignoresMouseEvents != ignoreMouse) {
        panel.ignoresMouseEvents = ignoreMouse;
    }
    if (!panel.isVisible) {
        [panel orderFrontRegardless];
    }
    if (isAttn && hud->triggerEntrance != 0) {
        [_card.layer removeAnimationForKey:@"meowOnceBounce"];
        CASpringAnimation *sp = [CASpringAnimation animationWithKeyPath:@"transform.translation.y"];
        sp.fromValue = @(6.0);
        sp.toValue = @(0.0);
        sp.mass = 1.0;
        sp.stiffness = 185.0;
        sp.damping = 17.0;
        sp.duration = 0.8;
        sp.removedOnCompletion = YES;
        [_card.layer addAnimation:sp forKey:@"meowOnceBounce"];
    }
}

@end

static MeowHUDPanel *gHUDPanel = nil;
static MeowHUDView *gHUDView = nil;

void meowDarwinDestroyHUD(void) {
    if (gHUDPanel) {
        [gHUDPanel close];
        gHUDPanel = nil;
        gHUDView = nil;
    }
}

void meowDarwinRefreshHUDTheme(void) { goDarwinOnSync(); }

void meowDarwinPresentHUD(const MeowHUDState *hud) {
    if (!hud || hud->hidden != 0 || hud->variant == MEOW_HUD_VARIANT_HIDDEN ||
        (hud->variant != MEOW_HUD_VARIANT_ATTENTION && (!hud->text || hud->text[0] == '\0'))) {
        if (gHUDPanel && gHUDPanel.isVisible) {
            [gHUDPanel orderOut:nil];
        }
        return;
    }
    if (!gHUDPanel) {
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
        gHUDView = [[MeowHUDView alloc] initWithFrame:NSMakeRect(0, 0, 260, 140)];
        gHUDPanel.contentView = gHUDView;
    }
    [gHUDView present:hud onPanel:gHUDPanel];
}

static BOOL meowTryActivateApp(NSRunningApplication *app, pid_t selfPID) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    return app && !app.terminated && app.processIdentifier != selfPID &&
           app.activationPolicy == NSApplicationActivationPolicyRegular &&
           [app activateWithOptions:NSApplicationActivateIgnoringOtherApps];
#pragma clang diagnostic pop
}

static int meowActivateHostOnMain(int pid, NSString *csv) {
    pid_t selfPID = getpid();
    if (pid > 1 && meowTryActivateApp([NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid], selfPID)) {
        return 1;
    }
    for (NSString *raw in [csv componentsSeparatedByString:@","]) {
        NSString *bid = [raw stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
        if (bid.length == 0) {
            continue;
        }
        for (NSRunningApplication *cand in [NSRunningApplication runningApplicationsWithBundleIdentifier:bid]) {
            if (meowTryActivateApp(cand, selfPID)) {
                return 1;
            }
        }
    }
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
    return (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 350 * NSEC_PER_MSEC)) == 0) ? ok : 0;
}
