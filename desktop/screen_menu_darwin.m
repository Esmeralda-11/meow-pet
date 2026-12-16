//go:build darwin

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#include <os/lock.h>
#include <stdatomic.h>
#include <stdio.h>
#include <math.h>
#include <string.h>
#include <unistd.h>
#include "darwin_internal.h"

static os_unfair_lock gScreenCacheLock = OS_UNFAIR_LOCK_INIT;
static MeowDisplayDesc gCachedScreens[MEOW_MAX_SCREENS];
static int gCachedScreenCount = 0;
static double gCachedPrimaryHeight = 900.0;
static _Atomic(pid_t) gFrontmostPID = 0;
static pid_t gSelfPID = 0;

int meowDarwinIsDarkMode(void) {
    NSAppearance *app = NSApp ? [NSApp effectiveAppearance] : nil;
    if (app) {
        NSAppearanceName match = [app bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
        if ([match isEqualToString:NSAppearanceNameDarkAqua]) {
            return 1;
        }
        if ([match isEqualToString:NSAppearanceNameAqua]) {
            return 0;
        }
    }
    NSString *style = [[NSUserDefaults standardUserDefaults] stringForKey:@"AppleInterfaceStyle"];
    return (style && [style caseInsensitiveCompare:@"Dark"] == NSOrderedSame) ? 1 : 0;
}

static CGFloat meowPrimaryScreenHeightCached(void) {
    if ([NSThread isMainThread]) {
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (screens.count > 0) {
            return screens[0].frame.size.height;
        }
    }
    os_unfair_lock_lock(&gScreenCacheLock);
    double ph = gCachedPrimaryHeight;
    os_unfair_lock_unlock(&gScreenCacheLock);
    return (CGFloat)(ph > 1.0 ? ph : 900.0);
}

double meowDarwinPrimaryScreenHeight(void) {
    return (double)meowPrimaryScreenHeightCached();
}

void meowSetFrontmostPID(int pid) {
    atomic_store_explicit(&gFrontmostPID, (pid_t)pid, memory_order_relaxed);
}

void meowRefreshFrontmostPIDOnMain(void) {
    NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
    atomic_store_explicit(&gFrontmostPID, front ? front.processIdentifier : 0, memory_order_relaxed);
}

void meowRefreshScreenCacheOnMain(void) {
    if (gSelfPID == 0) {
        gSelfPID = getpid();
    }
    NSArray<NSScreen *> *screens = [NSScreen screens];
    CGFloat ph = screens.count == 0 ? 900.0 : screens[0].frame.size.height;
    MeowDisplayDesc tmp[MEOW_MAX_SCREENS];
    memset(tmp, 0, sizeof(tmp));
    int n = 0;
    for (NSScreen *s in screens) {
        if (n >= MEOW_MAX_SCREENS) {
            break;
        }
        NSNumber *num = s.deviceDescription[@"NSScreenNumber"];
        CGDirectDisplayID did = num ? (CGDirectDisplayID)[num unsignedIntValue] : (CGDirectDisplayID)(n + 1);
        snprintf(tmp[n].displayID, sizeof(tmp[n].displayID), "%u", (unsigned int)did);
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
        tmp[n].primary = (n == 0) ? 1 : 0;
        n++;
    }
    os_unfair_lock_lock(&gScreenCacheLock);
    gCachedPrimaryHeight = (double)ph;
    gCachedScreenCount = n;
    if (n > 0) {
        memcpy(gCachedScreens, tmp, (size_t)n * sizeof(MeowDisplayDesc));
    }
    os_unfair_lock_unlock(&gScreenCacheLock);
    meowRefreshFrontmostPIDOnMain();
}

void meowCocoaPointToTopDown(double cx, double cy, double *outX, double *outY) {
    CGFloat ph = meowPrimaryScreenHeightCached();
    if (outX) {
        *outX = cx;
    }
    if (outY) {
        *outY = (double)ph - cy;
    }
}

void meowTopDownToCocoaRect(double x, double y, double w, double h, double *ox, double *oy, double *ow, double *oh) {
    CGFloat ph = meowPrimaryScreenHeightCached();
    if (ox) {
        *ox = x;
    }
    if (oy) {
        *oy = (double)ph - y - h;
    }
    if (ow) {
        *ow = w;
    }
    if (oh) {
        *oh = h;
    }
}

static int meowBestScreenIndex(const MeowDisplayDesc *list, int n, double px, double py) {
    if (n <= 0) {
        return -1;
    }
    int best = 0;
    double bestD2 = 1e30;
    for (int i = 0; i < n; i++) {
        if (px >= list[i].frameL && px < list[i].frameR && py >= list[i].frameT && py < list[i].frameB) {
            return i;
        }
        double dx = (px < list[i].frameL) ? (list[i].frameL - px) : ((px > list[i].frameR) ? (px - list[i].frameR) : 0.0);
        double dy = (py < list[i].frameT) ? (list[i].frameT - py) : ((py > list[i].frameB) ? (py - list[i].frameB) : 0.0);
        double d2 = dx * dx + dy * dy;
        if (d2 < bestD2) {
            bestD2 = d2;
            best = i;
        }
    }
    return best;
}

int meowDarwinGetDisplays(MeowDisplayDesc *outDisplays, int maxDisplays) {
    if ([NSThread isMainThread]) {
        meowRefreshScreenCacheOnMain();
    }
    os_unfair_lock_lock(&gScreenCacheLock);
    int n = gCachedScreenCount;
    if (n > 0 && outDisplays && maxDisplays > 0) {
        int cp = n < maxDisplays ? n : maxDisplays;
        memcpy(outDisplays, gCachedScreens, (size_t)cp * sizeof(MeowDisplayDesc));
        os_unfair_lock_unlock(&gScreenCacheLock);
        return cp;
    }
    os_unfair_lock_unlock(&gScreenCacheLock);
    if (n > 0) {
        return n;
    }
    CGRect mb = CGDisplayBounds(CGMainDisplayID());
    if (outDisplays && maxDisplays > 0) {
        memset(&outDisplays[0], 0, sizeof(MeowDisplayDesc));
        snprintf(outDisplays[0].displayID, sizeof(outDisplays[0].displayID), "%u", (unsigned int)CGMainDisplayID());
        outDisplays[0].frameL = mb.origin.x;
        outDisplays[0].frameT = mb.origin.y;
        outDisplays[0].frameR = mb.origin.x + mb.size.width;
        outDisplays[0].frameB = mb.origin.y + mb.size.height;
        outDisplays[0].workL = mb.origin.x;
        outDisplays[0].workT = mb.origin.y + 25.0;
        outDisplays[0].workR = mb.origin.x + mb.size.width;
        outDisplays[0].workB = mb.origin.y + mb.size.height - 40.0;
        outDisplays[0].primary = 1;
    }
    return 1;
}

int meowDarwinGetCursorPos(double *px, double *py) {
    NSPoint pt = [NSEvent mouseLocation];
    meowCocoaPointToTopDown((double)pt.x, (double)pt.y, px, py);
    return 1;
}

int meowDarwinGetActiveWindowTopBars(MeowTopBarDesc *outBars, int maxBars) {
    if (!outBars || maxBars <= 0) {
        return 0;
    }
    @autoreleasepool {
        pid_t selfPID = gSelfPID ? gSelfPID : getpid();
        pid_t targetPID = atomic_load_explicit(&gFrontmostPID, memory_order_relaxed);
        if (targetPID <= 0 || targetPID == selfPID) {
            return 0;
        }
        MeowDisplayDesc screens[MEOW_MAX_SCREENS];
        os_unfair_lock_lock(&gScreenCacheLock);
        int scCount = gCachedScreenCount;
        if (scCount > 0) {
            memcpy(screens, gCachedScreens, (size_t)scCount * sizeof(MeowDisplayDesc));
        }
        os_unfair_lock_unlock(&gScreenCacheLock);
        if (scCount <= 0) {
            scCount = meowDarwinGetDisplays(screens, MEOW_MAX_SCREENS);
        }
        CFArrayRef winList = CGWindowListCopyWindowInfo(
            kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements,
            kCGNullWindowID
        );
        if (!winList) {
            return 0;
        }
        uint8_t seen[MEOW_MAX_SCREENS];
        memset(seen, 0, sizeof(seen));
        int found = 0;
        for (CFIndex i = 0, cnt = CFArrayGetCount(winList); i < cnt && found < maxBars; i++) {
            CFDictionaryRef info = (CFDictionaryRef)CFArrayGetValueAtIndex(winList, i);
            if (!info) {
                continue;
            }
            CFNumberRef pidNum = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowOwnerPID);
            CFNumberRef layerNum = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowLayer);
            int ownerPID = 0;
            int winLayer = -1;
            if (!pidNum || !CFNumberGetValue(pidNum, kCFNumberIntType, &ownerPID) || ownerPID != (int)targetPID) {
                continue;
            }
            if (!layerNum || !CFNumberGetValue(layerNum, kCFNumberIntType, &winLayer) || winLayer != 0) {
                continue;
            }
            CFDictionaryRef boundsDict = (CFDictionaryRef)CFDictionaryGetValue(info, kCGWindowBounds);
            CGRect rect = CGRectZero;
            if (!boundsDict || !CGRectMakeWithDictionaryRepresentation(boundsDict, &rect)) {
                continue;
            }
            if (rect.size.width < 240.0 || rect.size.height < 120.0) {
                continue;
            }
            int sIdx = meowBestScreenIndex(screens, scCount, CGRectGetMidX(rect), rect.origin.y);
            if (sIdx < 0 || sIdx >= MEOW_MAX_SCREENS || seen[sIdx] != 0) {
                continue;
            }
            double ml = screens[sIdx].workL;
            double mt = screens[sIdx].workT;
            double mr = screens[sIdx].workR;
            double mb = screens[sIdx].workB;
            if (rect.origin.y < mt + 48.0 || rect.origin.y > mb - 100.0) {
                continue;
            }
            double cl = fmax(ml, (double)rect.origin.x);
            double cr = fmin(mr, (double)(rect.origin.x + rect.size.width));
            if (cr - cl >= 200.0) {
                seen[sIdx] = 1;
                memset(&outBars[found], 0, sizeof(MeowTopBarDesc));
                strncpy(outBars[found].displayID, screens[sIdx].displayID, sizeof(outBars[found].displayID) - 1);
                outBars[found].left = cl;
                outBars[found].right = cr;
                outBars[found].topY = (double)rect.origin.y;
                found++;
            }
        }
        CFRelease(winList);
        return found;
    }
}

@interface MeowTrayMenuHelper : NSObject
@property (nonatomic, strong) NSStatusItem *statusItem;
- (void)setupStatusItem;
- (void)teardownStatusItem;
- (void)applyIconData:(NSData *)rgbaData width:(int)w height:(int)h tooltip:(NSString *)tip hidden:(BOOL)hidden;
- (void)showMenuFromJSON:(NSString *)jsonStr fromStatusItem:(BOOL)fromTray;
@end

static MeowTrayMenuHelper *gTrayHelper = nil;

@implementation MeowTrayMenuHelper

- (void)setupStatusItem {
    if (_statusItem) {
        return;
    }
    _statusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
    if (_statusItem.button) {
        _statusItem.button.imagePosition = NSImageOnly;
        _statusItem.button.imageScaling = NSImageScaleProportionallyDown;
        _statusItem.button.toolTip = @"MeowPet";
        _statusItem.button.target = self;
        _statusItem.button.action = @selector(onStatusBarClicked:);
        [_statusItem.button sendActionOn:(NSEventMaskLeftMouseDown | NSEventMaskRightMouseUp)];
    }
}

- (void)teardownStatusItem {
    if (_statusItem) {
        [[NSStatusBar systemStatusBar] removeStatusItem:_statusItem];
        _statusItem = nil;
    }
}

- (void)onStatusBarClicked:(id)sender {
    (void)sender;
    goDarwinPointerEvent(0, MEOW_PTR_TRAY, 0, 0);
}

- (void)applyIconData:(NSData *)rgbaData width:(int)w height:(int)h tooltip:(NSString *)tip hidden:(BOOL)hidden {
    if (!_statusItem) {
        return;
    }
    _statusItem.visible = !hidden;
    if (!_statusItem.button) {
        return;
    }
    if (tip.length > 0) {
        _statusItem.button.toolTip = tip;
    }
    if (!rgbaData || w <= 0 || h <= 0 || (int)rgbaData.length < w * h * 4) {
        return;
    }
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
    if (!dst || !src) {
        return;
    }
    for (int i = 0, n = w * h; i < n; i++) {
        uint32_t a = src[i * 4 + 3];
        dst[i * 4 + 0] = (unsigned char)((src[i * 4 + 0] * a + 127) / 255);
        dst[i * 4 + 1] = (unsigned char)((src[i * 4 + 1] * a + 127) / 255);
        dst[i * 4 + 2] = (unsigned char)((src[i * 4 + 2] * a + 127) / 255);
        dst[i * 4 + 3] = (unsigned char)a;
    }
    NSSize ptSize = NSMakeSize(22.0, 22.0);
    rep.size = ptSize;
    NSImage *img = [[NSImage alloc] initWithSize:ptSize];
    [img addRepresentation:rep];
    [img setTemplate:NO];
    _statusItem.button.title = @"";
    _statusItem.button.image = img;
}

- (void)onMenuItemClicked:(NSMenuItem *)item {
    const char *utf8 = [item.representedObject isKindOfClass:[NSString class]] ? [item.representedObject UTF8String] : NULL;
    if (utf8 && utf8[0]) {
        char *dup = strdup(utf8);
        goDarwinMenuAction(dup);
        free(dup);
    }
}

- (NSMenu *)buildMenuFromArray:(NSArray *)arr title:(NSString *)menuTitle {
    NSMenu *menu = [[NSMenu alloc] initWithTitle:(menuTitle ?: @"MeowPet")];
    menu.autoenablesItems = NO;
    for (NSDictionary *d in arr) {
        if (![d isKindOfClass:[NSDictionary class]]) {
            continue;
        }
        if ([d[@"sep"] boolValue]) {
            [menu addItem:[NSMenuItem separatorItem]];
            continue;
        }
        NSString *t = [d[@"title"] isKindOfClass:[NSString class]] ? d[@"title"] : @"";
        NSArray *sub = [d[@"submenu"] isKindOfClass:[NSArray class]] ? d[@"submenu"] : nil;
        BOOL dis = [d[@"disabled"] boolValue];
        NSString *act = [d[@"action"] isKindOfClass:[NSString class]] ? d[@"action"] : @"";
        SEL sel = (!dis && !sub && act.length > 0) ? @selector(onMenuItemClicked:) : NULL;
        NSMenuItem *mi = [[NSMenuItem alloc] initWithTitle:t action:sel keyEquivalent:@""];
        if (sel) {
            mi.target = self;
            mi.representedObject = act;
        }
        mi.enabled = !dis;
        if ([d[@"checked"] boolValue]) {
            mi.state = NSControlStateValueOn;
        }
        if (sub) {
            mi.submenu = [self buildMenuFromArray:sub title:t];
        }
        [menu addItem:mi];
    }
    return menu;
}

- (void)showMenuFromJSON:(NSString *)jsonStr fromStatusItem:(BOOL)fromTray {
    NSData *data = [jsonStr dataUsingEncoding:NSUTF8StringEncoding];
    NSArray *arr = data ? [NSJSONSerialization JSONObjectWithData:data options:0 error:nil] : nil;
    if (![arr isKindOfClass:[NSArray class]]) {
        return;
    }
    NSMenu *menu = [self buildMenuFromArray:arr title:@"MeowPet"];
    if (fromTray && _statusItem && _statusItem.visible) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        [_statusItem popUpStatusItemMenu:menu];
#pragma clang diagnostic pop
    } else {
        [menu popUpMenuPositioningItem:nil atLocation:[NSEvent mouseLocation] inView:nil];
    }
}

@end

void meowDarwinSetupStatusItem(void) {
    if (!gTrayHelper) {
        gTrayHelper = [[MeowTrayMenuHelper alloc] init];
    }
    [gTrayHelper setupStatusItem];
}

void meowDarwinTeardownStatusItem(void) {
    if (gTrayHelper) {
        [gTrayHelper teardownStatusItem];
        gTrayHelper = nil;
    }
}

void meowDarwinSetTrayIcon(const void *rgbaPixels, int width, int height, const char *tooltip, int trayHidden) {
    NSData *data = (rgbaPixels && width > 0 && height > 0) ? [NSData dataWithBytes:rgbaPixels length:(NSUInteger)(width * height * 4)] : nil;
    NSString *tip = tooltip ? [NSString stringWithUTF8String:tooltip] : @"MeowPet";
    BOOL hid = (trayHidden != 0);
    void (^apply)(void) = ^{
        if (gTrayHelper) {
            [gTrayHelper applyIconData:data width:width height:height tooltip:tip hidden:hid];
        }
    };
    if ([NSThread isMainThread]) {
        apply();
    } else {
        dispatch_async(dispatch_get_main_queue(), apply);
    }
}

void meowDarwinShowContextMenu(const char *menuJSON, int fromStatusItem) {
    if (!menuJSON) {
        return;
    }
    NSString *s = [NSString stringWithUTF8String:menuJSON];
    if (!s) {
        return;
    }
    BOOL fromTray = (fromStatusItem != 0);
    void (^show)(void) = ^{
        if (gTrayHelper) {
            [gTrayHelper showMenuFromJSON:s fromStatusItem:fromTray];
        }
    };
    if ([NSThread isMainThread]) {
        show();
    } else {
        dispatch_async(dispatch_get_main_queue(), show);
    }
}

void meowDarwinOpenURL(const char *urlStr) {
    NSString *s = urlStr ? [NSString stringWithUTF8String:urlStr] : nil;
    NSURL *u = s ? [NSURL URLWithString:s] : nil;
    if (u) {
        [[NSWorkspace sharedWorkspace] openURL:u];
    }
}
