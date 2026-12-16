//go:build darwin

#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#include <math.h>
#include <stdatomic.h>
#include <stdlib.h>
#include "darwin_internal.h"

static const OSType kMeowHotKeySignature = 'MWPT';
static const UInt32 kMeowUnlockHotKeyID  = 1;
static _Atomic(int) gMeowAppRunning      = 0;

int meowDarwinIsAppRunning(void) {
    return atomic_load_explicit(&gMeowAppRunning, memory_order_acquire);
}

static OSStatus meowCarbonHotKeyHandler(EventHandlerCallRef nextHandler, EventRef theEvent, void *userData) {
    (void)nextHandler;
    (void)userData;
    if (!theEvent) {
        return eventNotHandledErr;
    }
    EventHotKeyID hkID = {0, 0};
    OSStatus st = GetEventParameter(
        theEvent,
        kEventParamDirectObject,
        typeEventHotKeyID,
        NULL,
        sizeof(EventHotKeyID),
        NULL,
        &hkID
    );
    if (st == noErr && hkID.signature == kMeowHotKeySignature && hkID.id == kMeowUnlockHotKeyID) {
        goDarwinOnToggleClickThrough();
        return noErr;
    }
    return eventNotHandledErr;
}

static NSRect meowToCocoaRect(double x, double y, double w, double h) {
    double ox = 0.0;
    double oy = 0.0;
    double ow = 0.0;
    double oh = 0.0;
    meowTopDownToCocoaRect(x, y, w, h, &ox, &oy, &ow, &oh);
    return NSMakeRect((CGFloat)ox, (CGFloat)oy, (CGFloat)ow, (CGFloat)oh);
}

@interface MeowWindowSlot : NSObject
@property (nonatomic, assign) uint32_t winID;
@property (nonatomic, assign) void *panelPtr;
@property (nonatomic, assign) void *canvasPtr;
@property (nonatomic, assign) BOOL hasPresentedOnce;
- (NSPanel *)panel;
- (NSView *)canvasView;
@end

@implementation MeowWindowSlot
- (NSPanel *)panel {
    return _panelPtr ? (__bridge NSPanel *)_panelPtr : nil;
}

- (NSView *)canvasView {
    return _canvasPtr ? (__bridge NSView *)_canvasPtr : nil;
}
@end

@interface MeowAppController : NSObject <NSApplicationDelegate> {
    EventHandlerUPP _hotKeyUPP;
    EventHandlerRef _hotKeyHandlerRef;
    EventHotKeyRef _unlockHotKeyRef;
}
@property (nonatomic, strong) NSMutableDictionary<NSNumber *, MeowWindowSlot *> *windowSlots;
@property (nonatomic, strong) NSMutableArray<MeowWindowSlot *> *orderedSlots;
@property (nonatomic, strong) NSTimer *tickTimer;
@property (nonatomic, strong) id globalMoveMonitor;
@property (nonatomic, strong) id globalDragMonitor;
@property (nonatomic, assign) BOOL clickLocked;
@property (nonatomic, assign) BOOL isDragging;
@property (nonatomic, assign) uint32_t draggingWinID;
@property (nonatomic, assign) uint64_t dragSessionID;
@property (nonatomic, assign) NSTimeInterval lastDragTimestamp;
@property (nonatomic, assign) NSPoint lastHoverPoint;
@property (nonatomic, assign) BOOL hasLastHoverPoint;
@property (nonatomic, assign) int pidRefreshCounter;
- (void)setup;
- (void)setupGlobalUnlockHotKey;
- (void)teardownGlobalUnlockHotKey;
- (void)destroySlotForWinID:(uint32_t)winID;
- (void)destroyAllSlots;
- (void)cancelDragLockIfNeeded;
- (void)updateDynamicClickThrough;
- (void)setTimerIntervalMs:(int)ms;
@end

static MeowAppController *gMeowHost = nil;

@implementation MeowAppController

- (void)setup {
    _windowSlots = [NSMutableDictionary dictionaryWithCapacity:8];
    _orderedSlots = [NSMutableArray arrayWithCapacity:8];
    meowRefreshScreenCacheOnMain();
    meowDarwinSetupStatusItem();
    [self setupGlobalUnlockHotKey];

    __weak typeof(self) weakSelf = self;
    _globalMoveMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskMouseMoved
                                                                handler:^(NSEvent *ev) {
        (void)ev;
        [weakSelf handleMouseMovedToPoint:[NSEvent mouseLocation]];
    }];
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
    goDarwinOnReady();
}

- (void)setupGlobalUnlockHotKey {
    if (_unlockHotKeyRef != NULL) {
        return;
    }
    _hotKeyUPP = NewEventHandlerUPP(meowCarbonHotKeyHandler);
    if (_hotKeyUPP == NULL) {
        NSLog(@"MeowPet: 创建全局热键回调句柄失败");
        return;
    }
    EventTypeSpec eventSpec = { kEventClassKeyboard, kEventHotKeyPressed };
    OSStatus handlerErr = InstallApplicationEventHandler(
        _hotKeyUPP,
        1,
        &eventSpec,
        NULL,
        &_hotKeyHandlerRef
    );
    if (handlerErr != noErr) {
        NSLog(@"MeowPet: 安装全局热键事件监听失败 (OSStatus=%d)", (int)handlerErr);
        _hotKeyHandlerRef = NULL;
        DisposeEventHandlerUPP(_hotKeyUPP);
        _hotKeyUPP = NULL;
        return;
    }
    EventHotKeyID hotKeyID;
    hotKeyID.signature = kMeowHotKeySignature;
    hotKeyID.id = kMeowUnlockHotKeyID;
    OSStatus regErr = RegisterEventHotKey(
        (UInt32)kVK_ANSI_W,
        (UInt32)(optionKey | shiftKey),
        hotKeyID,
        GetApplicationEventTarget(),
        0,
        &_unlockHotKeyRef
    );
    if (regErr != noErr || _unlockHotKeyRef == NULL) {
        NSLog(@"MeowPet: 注册全局穿透锁定热键 ⌥⇧W 失败 (OSStatus=%d)", (int)regErr);
        _unlockHotKeyRef = NULL;
        if (_hotKeyHandlerRef != NULL) {
            RemoveEventHandler(_hotKeyHandlerRef);
            _hotKeyHandlerRef = NULL;
        }
        if (_hotKeyUPP != NULL) {
            DisposeEventHandlerUPP(_hotKeyUPP);
            _hotKeyUPP = NULL;
        }
    }
}

- (void)teardownGlobalUnlockHotKey {
    if (_unlockHotKeyRef != NULL) {
        UnregisterEventHotKey(_unlockHotKeyRef);
        _unlockHotKeyRef = NULL;
    }
    if (_hotKeyHandlerRef != NULL) {
        RemoveEventHandler(_hotKeyHandlerRef);
        _hotKeyHandlerRef = NULL;
    }
    if (_hotKeyUPP != NULL) {
        DisposeEventHandlerUPP(_hotKeyUPP);
        _hotKeyUPP = NULL;
    }
}

- (void)handleMouseMovedToPoint:(NSPoint)curPt {
    if (_hasLastHoverPoint &&
        fabs(curPt.x - _lastHoverPoint.x) <= 0.5 &&
        fabs(curPt.y - _lastHoverPoint.y) <= 0.5) {
        return;
    }
    _lastHoverPoint = curPt;
    _hasLastHoverPoint = YES;
    [self updateDynamicClickThrough];
}

- (MeowWindowSlot *)createSlotWithWinID:(uint32_t)winID rect:(NSRect)rect {
    void *canvasPtr = NULL;
    void *panelPtr = meowCreateOverlayPanel(winID, rect.origin.x, rect.origin.y, rect.size.width, rect.size.height, &canvasPtr);
    MeowWindowSlot *slot = [[MeowWindowSlot alloc] init];
    slot.winID = winID;
    slot.panelPtr = panelPtr;
    slot.canvasPtr = canvasPtr;
    _windowSlots[@(winID)] = slot;
    [_orderedSlots insertObject:slot atIndex:0];
    return slot;
}

- (void)bringSlotToFront:(MeowWindowSlot *)slot {
    if (!slot) {
        return;
    }
    NSUInteger idx = [_orderedSlots indexOfObjectIdenticalTo:slot];
    if (idx != NSNotFound && idx > 0) {
        [_orderedSlots removeObjectAtIndex:idx];
        [_orderedSlots insertObject:slot atIndex:0];
    }
}

- (void)destroySlotForWinID:(uint32_t)winID {
    NSNumber *key = @(winID);
    MeowWindowSlot *slot = _windowSlots[key];
    if (!slot) {
        return;
    }
    if (_isDragging && _draggingWinID == winID) {
        [self cancelDragLockIfNeeded];
    }
    void *p = slot.panelPtr;
    void *c = slot.canvasPtr;
    slot.panelPtr = NULL;
    slot.canvasPtr = NULL;
    meowTeardownOverlayPanel(p, c);
    [_orderedSlots removeObjectIdenticalTo:slot];
    [_windowSlots removeObjectForKey:key];
}

- (void)destroyAllSlots {
    NSArray<NSNumber *> *keys = [_windowSlots allKeys];
    for (NSNumber *k in keys) {
        [self destroySlotForWinID:[k unsignedIntValue]];
    }
}

- (uint32_t)topHitWinIDAtCocoaPoint:(NSPoint)cocoaPt outPX:(double *)outPX outPY:(double *)outPY {
    double px = 0.0;
    double py = 0.0;
    meowCocoaPointToTopDown((double)cocoaPt.x, (double)cocoaPt.y, &px, &py);
    if (outPX) {
        *outPX = px;
    }
    if (outPY) {
        *outPY = py;
    }
    NSUInteger total = _orderedSlots.count;
    if (total == 0) {
        return 0;
    }

    uint32_t stackIDs[64];
    int stackHits[64];
    uint32_t *candIDs = (total <= 64) ? stackIDs : (uint32_t *)malloc(total * sizeof(uint32_t));
    int *hitParts = (total <= 64) ? stackHits : (int *)calloc(total, sizeof(int));
    if (!candIDs || !hitParts) {
        if (candIDs && candIDs != stackIDs) {
            free(candIDs);
        }
        if (hitParts && hitParts != stackHits) {
            free(hitParts);
        }
        return 0;
    }
    int count = 0;
    for (MeowWindowSlot *slot in _orderedSlots) {
        NSPanel *panel = [slot panel];
        if (panel && panel.isVisible && NSPointInRect(cocoaPt, panel.frame)) {
            hitParts[count] = 0;
            candIDs[count++] = slot.winID;
        }
    }
    uint32_t winner = 0;
    if (count > 0) {
        goDarwinHitTestWindows(candIDs, count, px, py, hitParts);
        for (int i = 0; i < count; i++) {
            if (hitParts[i] != 0) {
                winner = candIDs[i];
                break;
            }
        }
    }
    if (candIDs != stackIDs) {
        free(candIDs);
    }
    if (hitParts != stackHits) {
        free(hitParts);
    }
    return winner;
}

- (void)updateDynamicClickThrough {
    if (_orderedSlots.count == 0) {
        return;
    }
    if (_isDragging && _draggingWinID != 0) {
        for (MeowWindowSlot *s in _orderedSlots) {
            NSPanel *p = [s panel];
            BOOL ignore = (s.winID != _draggingWinID);
            if (p && p.ignoresMouseEvents != ignore) {
                p.ignoresMouseEvents = ignore;
            }
        }
        return;
    }
    if (_clickLocked) {
        for (MeowWindowSlot *s in _orderedSlots) {
            NSPanel *p = [s panel];
            if (p && !p.ignoresMouseEvents) {
                p.ignoresMouseEvents = YES;
            }
        }
        return;
    }
    uint32_t winner = [self topHitWinIDAtCocoaPoint:[NSEvent mouseLocation] outPX:NULL outPY:NULL];
    for (MeowWindowSlot *s in _orderedSlots) {
        NSPanel *p = [s panel];
        if (!p || !p.isVisible) {
            continue;
        }
        BOOL ignore = (winner == 0 || s.winID != winner);
        if (p.ignoresMouseEvents != ignore) {
            p.ignoresMouseEvents = ignore;
        }
    }
}

- (void)onSystemThemeChanged:(NSNotification *)note {
    (void)note;
    dispatch_async(dispatch_get_main_queue(), ^{
        meowDarwinRefreshHUDTheme();
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(60 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
            meowDarwinRefreshHUDTheme();
        });
    });
}

- (void)onFrontAppChanged:(NSNotification *)note {
    NSRunningApplication *app = note.userInfo[NSWorkspaceApplicationKey];
    if (app) {
        meowSetFrontmostPID((int)app.processIdentifier);
    } else {
        meowRefreshFrontmostPIDOnMain();
    }
}

- (void)onScreenChanged:(NSNotification *)note {
    (void)note;
    meowRefreshScreenCacheOnMain();
    for (MeowWindowSlot *s in _orderedSlots) {
        s.hasPresentedOnce = NO;
    }
    goDarwinOnScreenChanged();
}

- (void)removeGlobalDragMonitorOnly {
    if (_globalDragMonitor) {
        [NSEvent removeMonitor:_globalDragMonitor];
        _globalDragMonitor = nil;
    }
}

- (void)cancelDragLockIfNeeded {
    _isDragging = NO;
    _draggingWinID = 0;
    _dragSessionID++;
    [self removeGlobalDragMonitorOnly];
}

- (void)handleLeftMouseDownWinID:(uint32_t)winID timestamp:(NSTimeInterval)ts {
    (void)winID;
    if (_clickLocked) {
        return;
    }
    double px = 0.0;
    double py = 0.0;
    uint32_t hitWin = [self topHitWinIDAtCocoaPoint:[NSEvent mouseLocation] outPX:&px outPY:&py];
    if (hitWin == 0) {
        return;
    }
    MeowWindowSlot *slot = _windowSlots[@(hitWin)];
    NSPanel *panel = [slot panel];
    if (!slot || !panel) {
        return;
    }
    [panel orderFrontRegardless];
    [self bringSlotToFront:slot];
    [self removeGlobalDragMonitorOnly];

    uint64_t sid = ++_dragSessionID;
    _isDragging = YES;
    _draggingWinID = hitWin;
    _lastDragTimestamp = ts;
    [self updateDynamicClickThrough];

    __weak typeof(self) weakSelf = self;
    _globalDragMonitor = [NSEvent addGlobalMonitorForEventsMatchingMask:(NSEventMaskLeftMouseDragged | NSEventMaskLeftMouseUp)
                                                                handler:^(NSEvent *ev) {
        __strong typeof(weakSelf) s = weakSelf;
        if (!s || !s.isDragging || s.dragSessionID != sid) {
            return;
        }
        if (ev.type == NSEventTypeLeftMouseUp) {
            [s handleLeftMouseUp];
        } else if (ev.type == NSEventTypeLeftMouseDragged) {
            [s handleLeftMouseDraggedTimestamp:ev.timestamp];
        }
    }];
    goDarwinPointerEvent(hitWin, MEOW_PTR_DOWN, px, py);
}

- (void)handleLeftMouseDraggedTimestamp:(NSTimeInterval)ts {
    if (!_isDragging || _draggingWinID == 0) {
        return;
    }
    if (ts > 0 && fabs(ts - _lastDragTimestamp) < 0.00005) {
        return;
    }
    _lastDragTimestamp = ts;
    NSPoint loc = [NSEvent mouseLocation];
    double px = 0.0;
    double py = 0.0;
    meowCocoaPointToTopDown((double)loc.x, (double)loc.y, &px, &py);
    goDarwinPointerEvent(_draggingWinID, MEOW_PTR_DRAG, px, py);
}

- (void)handleLeftMouseUp {
    if (!_isDragging) {
        return;
    }
    uint32_t wid = _draggingWinID;
    [self cancelDragLockIfNeeded];
    NSPoint loc = [NSEvent mouseLocation];
    double px = 0.0;
    double py = 0.0;
    meowCocoaPointToTopDown((double)loc.x, (double)loc.y, &px, &py);
    if (wid != 0) {
        goDarwinPointerEvent(wid, MEOW_PTR_UP, px, py);
    }
    [self updateDynamicClickThrough];
}

- (void)handleRightMouseUpWinID:(uint32_t)winID {
    if (_clickLocked) {
        return;
    }
    double px = 0.0;
    double py = 0.0;
    uint32_t hitWin = [self topHitWinIDAtCocoaPoint:[NSEvent mouseLocation] outPX:&px outPY:&py];
    uint32_t target = (hitWin != 0) ? hitWin : winID;
    if (target != 0) {
        goDarwinPointerEvent(target, MEOW_PTR_RIGHT_UP, px, py);
    }
}

- (void)presentFleet:(const MeowWindowFrame *)frames
               count:(int)count
           particles:(const MeowParticleDesc *)particles
       particleCount:(int)pTotal
              hidden:(BOOL)hidden
              locked:(BOOL)locked {
    _clickLocked = locked;
    if (hidden) {
        [self cancelDragLockIfNeeded];
        for (MeowWindowSlot *s in _orderedSlots) {
            NSPanel *p = [s panel];
            if (p && p.isVisible) {
                [p orderOut:nil];
            }
        }
        MeowHUDState hid = {0};
        hid.hidden = 1;
        meowDarwinPresentHUD(&hid);
        return;
    }

    NSMutableSet<NSNumber *> *keep = [NSMutableSet setWithCapacity:(NSUInteger)MAX(1, count)];
    for (int i = 0; i < count; i++) {
        if (frames[i].winID != 0) {
            [keep addObject:@(frames[i].winID)];
        }
    }
    BOOL anyGeometryChanged = NO;
    for (NSNumber *k in [_windowSlots allKeys]) {
        if (![keep containsObject:k]) {
            [self destroySlotForWinID:[k unsignedIntValue]];
            anyGeometryChanged = YES;
        }
    }
    for (int i = 0; i < count; i++) {
        const MeowWindowFrame *wf = &frames[i];
        if (wf->winID == 0) {
            continue;
        }
        MeowWindowSlot *slot = _windowSlots[@(wf->winID)];
        if (!slot) {
            slot = [self createSlotWithWinID:wf->winID rect:meowToCocoaRect(wf->winX, wf->winY, wf->winW, wf->winH)];
            anyGeometryChanged = YES;
        }
        NSPanel *panel = [slot panel];
        NSView *cv = [slot canvasView];
        if (!panel || !cv) {
            continue;
        }
        if (wf->moveWindow != 0 || !slot.hasPresentedOnce) {
            NSRect tf = meowToCocoaRect(wf->winX, wf->winY, wf->winW, wf->winH);
            if (!NSEqualRects(panel.frame, tf)) {
                [panel setFrame:tf display:NO];
                anyGeometryChanged = YES;
            }
            NSRect wb = NSMakeRect(0, 0, wf->winW, wf->winH);
            if (!NSEqualRects(cv.frame, wb)) {
                cv.frame = wb;
            }
        }
        if (wf->redraw != 0 || !slot.hasPresentedOnce) {
            int pOff = (wf->particleOffset >= 0 && wf->particleOffset < pTotal) ? wf->particleOffset : 0;
            int pCnt = (particles && wf->particleCount > 0 && pOff + wf->particleCount <= pTotal) ? wf->particleCount : 0;
            meowUpdateCanvasView(slot.canvasPtr, &wf->actor, (pCnt > 0 ? (particles + pOff) : NULL), pCnt, (double)panel.backingScaleFactor);
            anyGeometryChanged = YES;
        }
        slot.hasPresentedOnce = YES;
        if (!panel.isVisible) {
            [panel orderFrontRegardless];
            [self bringSlotToFront:slot];
            anyGeometryChanged = YES;
        }
    }
    if (anyGeometryChanged) {
        [self updateDynamicClickThrough];
    }
}

- (void)setTimerIntervalMs:(int)ms {
    if (_tickTimer) {
        [_tickTimer invalidate];
        _tickTimer = nil;
    }
    if (ms <= 0) {
        return;
    }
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
    [self handleMouseMovedToPoint:[NSEvent mouseLocation]];
    goDarwinOnTick();
}

@end

int meowHostShouldAcceptViewHit(uint32_t winID) {
    if (!gMeowHost || winID == 0) {
        return 0;
    }
    if (gMeowHost.isDragging) {
        return (gMeowHost.draggingWinID == winID) ? 1 : 0;
    }
    if (gMeowHost.clickLocked) {
        return 0;
    }
    NSPoint loc = [NSEvent mouseLocation];
    double px = 0.0;
    double py = 0.0;
    meowCocoaPointToTopDown((double)loc.x, (double)loc.y, &px, &py);
    int hitPart = 0;
    goDarwinHitTestWindows(&winID, 1, px, py, &hitPart);
    return (hitPart != 0) ? 1 : 0;
}

void meowHostLeftMouseDown(uint32_t winID, double eventTs) {
    [gMeowHost handleLeftMouseDownWinID:winID timestamp:eventTs];
}

void meowHostLeftMouseDragged(double eventTs) {
    [gMeowHost handleLeftMouseDraggedTimestamp:eventTs];
}

void meowHostLeftMouseUp(void) {
    [gMeowHost handleLeftMouseUp];
}

void meowHostRightMouseUp(uint32_t winID) {
    [gMeowHost handleRightMouseUpWinID:winID];
}

void meowDarwinInitAndRun(void) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        gMeowHost = [[MeowAppController alloc] init];
        app.delegate = gMeowHost;
        atomic_store_explicit(&gMeowAppRunning, 1, memory_order_release);
        [gMeowHost setup];
        [app run];
        atomic_store_explicit(&gMeowAppRunning, 0, memory_order_release);
    }
}

void meowDarwinStop(void) {
    atomic_store_explicit(&gMeowAppRunning, 0, memory_order_release);
    dispatch_async(dispatch_get_main_queue(), ^{
        meowDarwinDestroyHUD();
        if (gMeowHost) {
            [gMeowHost teardownGlobalUnlockHotKey];
            [gMeowHost cancelDragLockIfNeeded];
            [gMeowHost setTimerIntervalMs:0];
            if (gMeowHost.globalMoveMonitor) {
                [NSEvent removeMonitor:gMeowHost.globalMoveMonitor];
                gMeowHost.globalMoveMonitor = nil;
            }
            [[NSDistributedNotificationCenter defaultCenter] removeObserver:gMeowHost];
            [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:gMeowHost];
            [[NSNotificationCenter defaultCenter] removeObserver:gMeowHost];
            meowDarwinTeardownStatusItem();
            [gMeowHost destroyAllSlots];
        }
        meowDarwinReleaseAllAtlases();
        [NSApp stop:nil];
        NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                           location:NSZeroPoint
                                      modifierFlags:0
                                          timestamp:0
                                       windowNumber:0
                                            context:nil
                                            subtype:0
                                              data1:0
                                              data2:0];
        [NSApp postEvent:wake atStart:YES];
    });
}

void meowDarwinRequestSync(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        goDarwinOnSync();
    });
}

void meowDarwinRequestResetPos(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        goDarwinOnResetPos();
    });
}

void meowDarwinCancelDragLock(void) {
    if (!gMeowHost) {
        return;
    }
    if ([NSThread isMainThread]) {
        [gMeowHost cancelDragLockIfNeeded];
        [gMeowHost updateDynamicClickThrough];
    } else {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (gMeowHost) {
                [gMeowHost cancelDragLockIfNeeded];
                [gMeowHost updateDynamicClickThrough];
            }
        });
    }
}

void meowDarwinPresentFleet(const MeowWindowFrame *frames, int frameCount, const MeowParticleDesc *particles, int particleCount, int globalHidden, int globalLocked) {
    if (gMeowHost) {
        [gMeowHost presentFleet:frames
                          count:frameCount
                      particles:particles
                  particleCount:particleCount
                         hidden:(globalHidden != 0)
                         locked:(globalLocked != 0)];
    }
}

void meowDarwinDestroyWindow(uint32_t winID) {
    if (gMeowHost && winID != 0) {
        [gMeowHost destroySlotForWinID:winID];
    }
}

void meowDarwinSetTimerMs(int intervalMs) {
    if (!gMeowHost) {
        return;
    }
    if ([NSThread isMainThread]) {
        [gMeowHost setTimerIntervalMs:intervalMs];
    } else {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (gMeowHost) {
                [gMeowHost setTimerIntervalMs:intervalMs];
            }
        });
    }
}
