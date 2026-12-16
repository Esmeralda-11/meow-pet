#ifndef MEOW_DARWIN_INTERNAL_H
#define MEOW_DARWIN_INTERNAL_H

#include <stdlib.h>
#include <stdint.h>

enum {
    MEOW_HUD_MODE_NONE      = 0,
    MEOW_HUD_MODE_NORMAL    = 1,
    MEOW_HUD_MODE_ATTENTION = 2
};

enum {
    MEOW_HUD_ACTION_ACTIVATE = 1,
    MEOW_HUD_ACTION_DISMISS  = 2
};

typedef struct {
    double frameL, frameT, frameR, frameB;
    double workL, workT, workR, workB;
} MeowScreenCacheEntry;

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
    int winX, winY, winW, winH;
    int moveWindow;
    int hidden;
    int locked;
    MeowActorLayerDesc mainActor;
    int particleCount;
    const MeowParticleDesc *particles;
} MeowSceneFrame;

typedef struct {
    int hidden;
    int locked;
    int mode;
    int isAttention;
    int collapsedToPill;
    int showCloseBtn;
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
extern void goDarwinOnResetPos(void);
extern void goDarwinOnTick(void);
extern int  goDarwinHitOpaque(double px, double py);
extern void goDarwinPointerEvent(int kind, double px, double py);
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

void meowDarwinInitAndRun(const void *iconBytes, int iconLen);
void meowDarwinStop(void);
void meowDarwinRequestSync(void);
void meowDarwinRequestResetPos(void);
void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH);
void meowDarwinReleaseAtlas(uint64_t atlasID);
void meowDarwinPresentScene(const MeowSceneFrame *scene, const MeowParticleDesc *particles);
void meowDarwinPresentHUD(const MeowHUDState *hud);
void meowDarwinDestroyHUD(void);
void meowDarwinRefreshHUDTheme(int force);
void meowDarwinPlayChime(const void *wavBytes, int wavLen);
int  meowDarwinActivateHostWindow(int pid, const char *bundleIDsCSV);
void meowDarwinSetTrayIcon(const void *rgbaPixels, int width, int height, const char *tooltip, int trayHidden);
void meowDarwinSetTimerMs(int intervalMs);
void meowDarwinGetPrimaryWorkArea(double *l, double *t, double *r, double *b);
void meowDarwinGetVirtualBounds(double *l, double *t, double *r, double *b);
void meowDarwinGetMonitorWorkArea(double px, double py, double *l, double *t, double *r, double *b);
int  meowDarwinGetCursorPos(double *px, double *py);
int  meowDarwinGetActiveWindowTopBar(double *l, double *r, double *topY);
void meowDarwinShowContextMenu(const char *menuJSON, int fromStatusItem);
void meowDarwinOpenURL(const char *urlStr);

#endif
