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
    if (!rgba || w <= 0 || h <= 0) return NULL;
    CFDataRef data = CFDataCreate(kCFAllocatorDefault, rgba, (CFIndex)(w * h * 4));
    if (!data) return NULL;
    CGDataProviderRef provider = CGDataProviderCreateWithCFData(data);
    CFRelease(data);
    if (!provider) return NULL;
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGBitmapInfo info = (CGBitmapInfo)(kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    CGImageRef img = CGImageCreate((size_t)w, (size_t)h, 8, 32, (size_t)(w * 4), cs, info, provider, NULL, true, kCGRenderingIntentDefault);
    CGColorSpaceRelease(cs);
    CGDataProviderRelease(provider);
    return img;
}

static void meowStorePremulPixel(uint8_t *buf, int strideW, int x, int y, uint32_t r, uint32_t g, uint32_t b, double alpha255) {
    if (alpha255 <= 0.0) return;
    uint32_t a = (uint32_t)llround(alpha255);
    int idx = (y * strideW + x) * 4;
    buf[idx + 0] = (uint8_t)((r * a + 127u) / 255u);
    buf[idx + 1] = (uint8_t)((g * a + 127u) / 255u);
    buf[idx + 2] = (uint8_t)((b * a + 127u) / 255u);
    buf[idx + 3] = (uint8_t)a;
}

static void meowEnsureSharedTextures(void) {
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        enum { sw = 128, sh = 128, pw = 48, ph = 48 };
        uint8_t sbuf[sw * sh * 4] = {0}, pbuf[4][pw * ph * 4] = {{0}};
        for (int y = 0; y < sh; y++) {
            double dy = ((double)y + 0.5 - 64.0) / 64.0;
            for (int x = 0; x < sw; x++) {
                double d = hypot(((double)x + 0.5 - 64.0) / 64.0, dy);
                if (d < 1.0) {
                    double h = 1.0 - (d - 0.62) / 0.38, t = d / 0.62;
                    double falloff = (d <= 0.62) ? (1.0 - 0.22 * t * t) : (0.78 * h * h * (3.0 - 2.0 * h));
                    meowStorePremulPixel(sbuf, sw, x, y, 10u, 12u, 18u, falloff * 255.0);
                }
            }
        }
        gShadowCGImage = meowCreatePremulCGImage(sbuf, sw, sh);

        for (int y = 0; y < ph; y++) {
            double py = (double)y + 0.5, ny = -((py - 25.0) / 17.5);
            double dyDust = (py - 24.0) / 22.0, dyStar = fabs((py - 24.0) / 21.0);
            for (int x = 0; x < pw; x++) {
                double px = (double)x + 0.5, nx = (px - 24.0) / 17.5, aTerm = nx * nx + ny * ny - 1.0;
                double f = aTerm * aTerm * aTerm - (nx * nx) * (ny * ny * ny);
                meowStorePremulPixel(pbuf[0], pw, x, y, 244u, 102u, 134u, (f <= -0.08 ? 1.0 : (f >= 0.06 ? 0.0 : (0.06 - f) / 0.14)) * 255.0);

                double dxDust = (px - 24.0) / 22.0, d2 = dxDust * dxDust + dyDust * dyDust;
                if (d2 < 1.0) meowStorePremulPixel(pbuf[1], pw, x, y, 215u, 212u, 204u, pow(1.0 - d2, 1.35) * 240.0);

                double dTop = (px >= 11.0 && px <= 37.0) ? fabs(py - 12.0) : 99.0;
                double dBot = (px >= 11.0 && px <= 37.0) ? fabs(py - 36.0) : 99.0;
                double dDiag = (py >= 12.0 && py <= 36.0) ? fabs(px - (12.0 + ((36.0 - py) / 24.0) * 24.0)) * 0.74 : 99.0;
                double dist = fmin(dTop, fmin(dBot, dDiag));
                meowStorePremulPixel(pbuf[2], pw, x, y, 186u, 216u, 255u, (dist <= 2.4 ? 1.0 : (dist >= 3.8 ? 0.0 : (3.8 - dist) / 1.4)) * 255.0);

                double v = pow(fabs((px - 24.0) / 21.0), 0.58) + pow(dyStar, 0.58);
                meowStorePremulPixel(pbuf[3], pw, x, y, 250u, 204u, 21u, (v <= 0.92 ? 1.0 : (v >= 1.08 ? 0.0 : (1.08 - v) / 0.16)) * 255.0);
            }
        }
        for (int k = 0; k < 4; k++) gParticleCGImages[k] = meowCreatePremulCGImage(pbuf[k], pw, ph);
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
    CGImageRef _sheet, *_cells;
    int _cols, _rows, _cellW, _cellH;
}
@end

@implementation MeowGPUAtlas

- (instancetype)initWithSheet:(CGImageRef)sheet cols:(int)cols rows:(int)rows cellW:(int)cw cellH:(int)ch {
    if ((self = [super init])) {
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
    if (!_sheet || !_cells) return NULL;
    row = row < 0 ? 0 : (row >= _rows ? _rows - 1 : row);
    col = col < 0 ? 0 : (col >= _cols ? _cols - 1 : col);
    int idx = row * _cols + col;
    if (!_cells[idx]) {
        CGRect r = CGRectMake((CGFloat)(col * _cellW), (CGFloat)(row * _cellH), (CGFloat)_cellW, (CGFloat)_cellH);
        _cells[idx] = (_cols == 1 && _rows == 1) ? CGImageRetain(_sheet) : CGImageCreateWithImageInRect(_sheet, r);
    }
    return _cells[idx];
}

- (void)dealloc {
    if (_cells) {
        for (int i = 0; i < _cols * _rows; i++) {
            if (_cells[i]) CGImageRelease(_cells[i]);
        }
        free(_cells);
    }
    if (_sheet) CGImageRelease(_sheet);
}

@end

void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH) {
    if (atlasID == 0 || !premulRGBA || imgW <= 0 || imgH <= 0) return;
    CGImageRef sheet = meowCreatePremulCGImage((const uint8_t *)premulRGBA, imgW, imgH);
    if (!sheet) return;
    MeowGPUAtlas *atlas = [[MeowGPUAtlas alloc] initWithSheet:sheet cols:cols rows:rows cellW:cellW cellH:cellH];
    CGImageRelease(sheet);
    id replaced = nil;
    os_unfair_lock_lock(&gAtlasLock);
    if (!gAtlasTable) gAtlasTable = [NSMutableDictionary dictionaryWithCapacity:16];
    replaced = gAtlasTable[@(atlasID)];
    gAtlasTable[@(atlasID)] = atlas;
    os_unfair_lock_unlock(&gAtlasLock);
    (void)replaced;
}

void meowDarwinReleaseAtlas(uint64_t atlasID) {
    if (atlasID == 0) return;
    id doomed = nil;
    os_unfair_lock_lock(&gAtlasLock);
    doomed = gAtlasTable[@(atlasID)];
    [gAtlasTable removeObjectForKey:@(atlasID)];
    os_unfair_lock_unlock(&gAtlasLock);
    (void)doomed;
}

void meowDarwinReleaseAllAtlases(void) {
    NSArray *doomed = nil;
    os_unfair_lock_lock(&gAtlasLock);
    doomed = [gAtlasTable allValues];
    [gAtlasTable removeAllObjects];
    os_unfair_lock_unlock(&gAtlasLock);
    (void)doomed;
}

const void *meowDarwinLookupAtlasCell(uint64_t atlasID, int row, int col) {
    if (atlasID == 0) return NULL;
    os_unfair_lock_lock(&gAtlasLock);
    CGImageRef img = [(MeowGPUAtlas *)gAtlasTable[@(atlasID)] cellImageLockedAtRow:row col:col];
    if (img) CGImageRetain(img);
    os_unfair_lock_unlock(&gAtlasLock);
    return (const void *)img;
}

int meowDarwinGetAtlasGrid(uint64_t atlasID, int *outCols, int *outRows, int *outCellW, int *outCellH) {
    if (atlasID == 0) return 0;
    os_unfair_lock_lock(&gAtlasLock);
    MeowGPUAtlas *atlas = gAtlasTable[@(atlasID)];
    if (atlas) {
        if (outCols) *outCols = atlas->_cols;
        if (outRows) *outRows = atlas->_rows;
        if (outCellW) *outCellW = atlas->_cellW;
        if (outCellH) *outCellH = atlas->_cellH;
    }
    os_unfair_lock_unlock(&gAtlasLock);
    return atlas ? 1 : 0;
}
