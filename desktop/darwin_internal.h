#ifndef MEOW_DARWIN_INTERNAL_H
#define MEOW_DARWIN_INTERNAL_H

#include <stdlib.h>
#include <stdint.h>

#define MEOW_MAX_SCREENS   16
#define MEOW_MAX_PARTICLES 32

typedef const uint32_t MeowConstU32;

enum {
    MEOW_HUD_MODE_NONE      = 0,
    MEOW_HUD_MODE_NORMAL    = 1,
    MEOW_HUD_MODE_ATTENTION = 2
};

enum {
    MEOW_HUD_ACTION_ACTIVATE = 1,
    MEOW_HUD_ACTION_DISMISS  = 2
};

enum {
    MEOW_PTR_DOWN     = 1,
    MEOW_PTR_DRAG     = 2,
    MEOW_PTR_UP       = 3,
    MEOW_PTR_RIGHT_UP = 4,
    MEOW_PTR_TRAY     = 5
};

enum {
    MEOW_HIT_NONE = 0,
    MEOW_HIT_BODY = 1
};

typedef struct {
    char displayID[32];
    double frameL, frameT, frameR, frameB;
    double workL, workT, workR, workB;
    int primary;
} MeowDisplayDesc;

typedef struct {
    char displayID[32];
    double left, right, topY;
} MeowTopBarDesc;

typedef struct {
    uint64_t atlasID;
    int gpuRow;
    int gpuCol;
    int mirrored;
    float tiltRad;
    float drawX;
    float drawY;
    float drawW;
    float drawH;
    float shadowCX;
    float shadowCY;
    float shadowRX;
    float shadowRY;
    float shadowAlpha;
} MeowActorLayerDesc;

typedef struct {
    int kind;
    float cx;
    float cy;
    float size;
    float alpha;
} MeowParticleDesc;

typedef struct {
    uint32_t winID;
    int winX, winY, winW, winH;
    int moveWindow;
    int redraw;
    int hidden;
    int locked;
    MeowActorLayerDesc actor;
    int particleOffset;
    int particleCount;
} MeowWindowFrame;

typedef struct {
    int hidden;
    int locked;
    int mode;
    int isAttention;
    int collapsedToPill;
    int showCloseBtn;
    int showBubbleDot;
    int triggerEntrance;
    uint64_t revision;
    double headX, headTopY;
    double catL, catT, catR, catB;
    double workL, workT, workR, workB;
    int bgR, bgG, bgB;
    int borderR, borderG, borderB;
    int dotR, dotG, dotB;
    int textR, textG, textB;
    const char *title;
    const char *body;
    const char *unlockHint;
    const char *pillText;
    const char *bubbleText;
} MeowHUDState;

extern void goDarwinOnReady(void);
extern void goDarwinOnSync(void);
extern void goDarwinOnScreenChanged(void);
extern void goDarwinOnResetPos(void);
extern void goDarwinOnTick(void);
extern void goDarwinHitTestWindows(const uint32_t *winIDs, int count, double px, double py, int *outHitParts);
extern void goDarwinPointerEvent(uint32_t winID, int kind, double px, double py);
extern void goDarwinMenuAction(char *action);
extern void goDarwinHUDAction(int action, uint64_t revision);
extern void goDarwinPlaceHUD(
    double headX, double headTopY,
    double catL, double catT, double catR, double catB,
    double workL, double workT, double workR, double workB,
    double w, double h, int isAttention,
    double *outX, double *outY, double *outTailX, int *outShowTail
);

int    meowDarwinIsDarkMode(void);
double meowDarwinPrimaryScreenHeight(void);
void   meowRefreshFrontmostPIDOnMain(void);
void   meowSetFrontmostPID(int pid);
void   meowRefreshScreenCacheOnMain(void);
void   meowCocoaPointToTopDown(double cx, double cy, double *outX, double *outY);
void   meowTopDownToCocoaRect(double x, double y, double w, double h, double *ox, double *oy, double *ow, double *oh);
void   meowDarwinSetupStatusItem(void);
void   meowDarwinTeardownStatusItem(void);

int  meowHostShouldAcceptViewHit(uint32_t winID);
void meowHostLeftMouseDown(uint32_t winID, double eventTs);
void meowHostLeftMouseDragged(double eventTs);
void meowHostLeftMouseUp(void);
void meowHostRightMouseUp(uint32_t winID);

void *meowCreateOverlayPanel(uint32_t winID, double x, double y, double w, double h, void **outCanvasView);
void  meowUpdateCanvasView(void *canvasViewPtr, const MeowActorLayerDesc *actor, const MeowParticleDesc *particles, int particleCount, double backingScale);
void  meowTeardownOverlayPanel(void *panelPtr, void *canvasViewPtr);

void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH);
void meowDarwinReleaseAtlas(uint64_t atlasID);
void meowDarwinReleaseAllAtlases(void);
const void *meowDarwinLookupAtlasCell(uint64_t atlasID, int row, int col);
int  meowDarwinGetAtlasGrid(uint64_t atlasID, int *outCols, int *outRows, int *outCellW, int *outCellH);
const void *meowDarwinSharedShadowImage(void);
const void *meowDarwinSharedParticleImage(int kind);

void meowDarwinInitAndRun(const void *iconBytes, int iconLen);
void meowDarwinStop(void);
void meowDarwinRequestSync(void);
void meowDarwinRequestResetPos(void);
void meowDarwinPresentFleet(const MeowWindowFrame *frames, int frameCount, const MeowParticleDesc *particles, int particleCount, int globalHidden, int globalLocked);
void meowDarwinDestroyWindow(uint32_t winID);
int  meowDarwinActiveWindowCount(void);
void meowDarwinPresentHUD(const MeowHUDState *hud);
void meowDarwinDestroyHUD(void);
void meowDarwinRefreshHUDTheme(int force);
void meowDarwinPlayChime(const void *wavBytes, int wavLen);
int  meowDarwinActivateHostWindow(int pid, const char *bundleIDsCSV);
void meowDarwinSetTrayIcon(const void *rgbaPixels, int width, int height, const char *tooltip, int trayHidden);
void meowDarwinSetTimerMs(int intervalMs);
int  meowDarwinGetDisplays(MeowDisplayDesc *outDisplays, int maxDisplays);
void meowDarwinGetPrimaryWorkArea(double *l, double *t, double *r, double *b);
void meowDarwinGetMonitorWorkArea(double px, double py, double *l, double *t, double *r, double *b);
int  meowDarwinGetCursorPos(double *px, double *py);
int  meowDarwinGetActiveWindowTopBars(MeowTopBarDesc *outBars, int maxBars);
void meowDarwinShowContextMenu(const char *menuJSON, int fromStatusItem);
void meowDarwinOpenURL(const char *urlStr);

#endif
