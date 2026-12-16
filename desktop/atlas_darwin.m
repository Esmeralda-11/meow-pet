//go:build darwin

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#include <os/lock.h>
#include <math.h>
#include <string.h>
#include "darwin_internal.h"

static os_unfair_lock gAtlasLock = OS_UNFAIR_LOCK_INIT;
static NSMutableDictionary<NSNumber *, id> *gAtlasTable = nil;
static CGImageRef gShadowCGImage = NULL;
static CGImageRef gParticleCGImages[4] = {NULL, NULL, NULL, NULL};

static CGImageRef meowCreatePremulCGImage(const uint8_t *rgba, int w, int h) {
    if (!rgba || w <= 0 || h <= 0) {
        return NULL;
    }
    CFDataRef data = CFDataCreate(kCFAllocatorDefault, rgba, (CFIndex)(w * h * 4));
    if (!data) {
        return NULL;
    }
    CGDataProviderRef provider = CGDataProviderCreateWithCFData(data);
    CFRelease(data);
    if (!provider) {
        return NULL;
    }
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGImageRef img = CGImageCreate(
        (size_t)w,
        (size_t)h,
        8,
        32,
        (size_t)(w * 4),
        cs,
        (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big),
        provider,
        NULL,
        true,
        kCGRenderingIntentDefault
    );
    CGColorSpaceRelease(cs);
    CGDataProviderRelease(provider);
    return img;
}

static void meowEnsureSharedTextures(void) {
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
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
                        double h = 1.0 - (d - 0.62) / 0.38;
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
                    uint32_t a = (uint32_t)llround(pow(1.0 - d2, 1.35) * 240.0);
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
                double diagX = 12.0 + ((36.0 - py) / 24.0) * 24.0;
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
    });
}

const void *meowDarwinSharedShadowImage(void) {
    meowEnsureSharedTextures();
    return (const void *)gShadowCGImage;
}

const void *meowDarwinSharedParticleImage(int kind) {
    meowEnsureSharedTextures();
    return (const void *)gParticleCGImages[kind & 3];
}

@interface MeowGPUAtlas : NSObject {
@public
    uint64_t _atlasID;
    CGImageRef _sheet;
    int _cols;
    int _rows;
    int _cellW;
    int _cellH;
    CGImageRef *_cells;
}
- (instancetype)initWithID:(uint64_t)aid sheet:(CGImageRef)sheet cols:(int)cols rows:(int)rows cellW:(int)cw cellH:(int)ch;
- (CGImageRef)cellImageLockedAtRow:(int)row col:(int)col;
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

- (CGImageRef)cellImageLockedAtRow:(int)row col:(int)col {
    if (!_sheet || !_cells) {
        return NULL;
    }
    if (row < 0) {
        row = 0;
    } else if (row >= _rows) {
        row = _rows - 1;
    }
    if (col < 0) {
        col = 0;
    } else if (col >= _cols) {
        col = _cols - 1;
    }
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
            if (_cells[i]) {
                CGImageRelease(_cells[i]);
            }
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

void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH) {
    if (atlasID == 0 || !premulRGBA || imgW <= 0 || imgH <= 0) {
        return;
    }
    CGImageRef sheet = meowCreatePremulCGImage((const uint8_t *)premulRGBA, imgW, imgH);
    if (!sheet) {
        return;
    }
    MeowGPUAtlas *atlas = [[MeowGPUAtlas alloc] initWithID:atlasID
                                                     sheet:sheet
                                                      cols:cols
                                                      rows:rows
                                                     cellW:cellW
                                                     cellH:cellH];
    CGImageRelease(sheet);
    id replaced = nil;
    os_unfair_lock_lock(&gAtlasLock);
    if (!gAtlasTable) {
        gAtlasTable = [NSMutableDictionary dictionaryWithCapacity:16];
    }
    NSNumber *key = @(atlasID);
    replaced = gAtlasTable[key];
    gAtlasTable[key] = atlas;
    os_unfair_lock_unlock(&gAtlasLock);
    (void)replaced;
}

void meowDarwinReleaseAtlas(uint64_t atlasID) {
    if (atlasID == 0) {
        return;
    }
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

void meowDarwinReleaseAllAtlases(void) {
    NSMutableArray *doomed = nil;
    os_unfair_lock_lock(&gAtlasLock);
    if (gAtlasTable && gAtlasTable.count > 0) {
        doomed = [NSMutableArray arrayWithArray:[gAtlasTable allValues]];
        [gAtlasTable removeAllObjects];
    }
    os_unfair_lock_unlock(&gAtlasLock);
    (void)doomed;
}

const void *meowDarwinLookupAtlasCell(uint64_t atlasID, int row, int col) {
    if (atlasID == 0) {
        return NULL;
    }
    os_unfair_lock_lock(&gAtlasLock);
    MeowGPUAtlas *atlas = gAtlasTable ? gAtlasTable[@(atlasID)] : nil;
    CGImageRef img = atlas ? [atlas cellImageLockedAtRow:row col:col] : NULL;
    if (img) {
        CGImageRetain(img);
    }
    os_unfair_lock_unlock(&gAtlasLock);
    return (const void *)img;
}

int meowDarwinGetAtlasGrid(uint64_t atlasID, int *outCols, int *outRows, int *outCellW, int *outCellH) {
    if (atlasID == 0) {
        return 0;
    }
    int ok = 0;
    int cols = 0;
    int rows = 0;
    int cw = 0;
    int ch = 0;
    os_unfair_lock_lock(&gAtlasLock);
    MeowGPUAtlas *atlas = gAtlasTable ? gAtlasTable[@(atlasID)] : nil;
    if (atlas) {
        ok = 1;
        cols = atlas->_cols;
        rows = atlas->_rows;
        cw = atlas->_cellW;
        ch = atlas->_cellH;
    }
    os_unfair_lock_unlock(&gAtlasLock);
    if (ok) {
        if (outCols) {
            *outCols = cols;
        }
        if (outRows) {
            *outRows = rows;
        }
        if (outCellW) {
            *outCellW = cw;
        }
        if (outCellH) {
            *outCellH = ch;
        }
    }
    return ok;
}
