//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework CoreGraphics

#include <stdlib.h>
#include <stdint.h>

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
    MeowActorLayerDesc actor;
    float headX;
    float headTopY;
    int hudVisible;
    int showName;
    int showProg;
    int showBar;
    float barPct;
    int dotR, dotG, dotB;
    char name[64];
    char progress[96];
} MeowSubagentDesc;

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
    float mainHeadX;
    float mainHeadY;
    int mainDotR, mainDotG, mainDotB;
    const char *speech;
    const char *badge;
    const char *telemetry;
    int subCount;
    const MeowSubagentDesc *subs;
    int particleCount;
    const MeowParticleDesc *particles;
} MeowSceneFrame;

void meowDarwinInitAndRun(const void *iconBytes, int iconLen);
void meowDarwinStop(void);
void meowDarwinRequestSync(void);
void meowDarwinRequestResetPos(void);
void meowDarwinUploadAtlas(uint64_t atlasID, const void *premulRGBA, int imgW, int imgH, int cols, int rows, int cellW, int cellH);
void meowDarwinReleaseAtlas(uint64_t atlasID);
void meowDarwinPresentScene(const MeowSceneFrame *scene, const MeowSubagentDesc *subs, const MeowParticleDesc *particles);
void meowDarwinSetTrayIcon(const void *rgbaPixels, int width, int height, const char *tooltip, int trayHidden);
void meowDarwinSetTimerMs(int intervalMs);
void meowDarwinGetPrimaryWorkArea(double *l, double *t, double *r, double *b);
void meowDarwinGetVirtualBounds(double *l, double *t, double *r, double *b);
void meowDarwinGetMonitorWorkArea(double px, double py, double *l, double *t, double *r, double *b);
int  meowDarwinGetCursorPos(double *px, double *py);
int  meowDarwinGetActiveWindowTopBar(double *l, double *r, double *topY);
void meowDarwinShowContextMenu(const char *menuJSON, int fromStatusItem);
void meowDarwinOpenURL(const char *urlStr);
void meowDarwinPresentApproval(const char *reqID, const char *title, const char *body);
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"
)

type subagentActor struct {
	item          SubagentItem
	body          *CatActor
	localOverride *bool
}

type darwinRect struct{ Left, Top, Right, Bottom float64 }

type actorHitEntry struct {
	atlas *SpriteAtlas
	pose  PetPose
}

var (
	darwinHostMu sync.Mutex
	darwinHost   *OverlayHost
)

type OverlayHost struct {
	ctrl                     *AppController
	primaryWork, virtualRect darwinRect
	winX, winY               int
	canvasW, canvasH         int
	hasWinFrame              bool

	mainBody        *CatActor
	subActors       []*subagentActor
	subOverrides    map[string]bool
	uploadedAtlases map[uint64]bool
	activePack      string
	activeVar       string

	trayAtlas   *SpriteAtlas
	trayTooltip string
	trayHidden  bool
	traySynced  bool

	draggingBody  *CatActor
	lastTick      time.Time
	timerMs       int
	isHidden      bool
	isLocked      bool
	speechText    string
	speechClearAt float64

	hitMu       sync.RWMutex
	lastMainHit actorHitEntry
	lastSubHits []actorHitEntry

	topBarMu     sync.RWMutex
	cachedTopBar ActiveWindowTopBar
	perchAtomic  atomic.Bool
	hiddenAtomic atomic.Bool

	stopCh   chan struct{}
	stopOnce sync.Once
	pollOnce sync.Once

	cSubBuf  []C.MeowSubagentDesc
	cPartBuf []C.MeowParticleDesc
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:            ctrl,
		subOverrides:    make(map[string]bool),
		uploadedAtlases: make(map[uint64]bool),
		cPartBuf:        make([]C.MeowParticleDesc, 32),
		lastTick:        time.Now(),
		stopCh:          make(chan struct{}),
	}
	o.perchAtomic.Store(true)
	return o
}

func currentDarwinHost() *OverlayHost {
	darwinHostMu.Lock()
	defer darwinHostMu.Unlock()
	return darwinHost
}

func (o *OverlayHost) RequestSync()          { C.meowDarwinRequestSync() }
func (o *OverlayHost) RequestResetPosition() { C.meowDarwinRequestResetPos() }
func (o *OverlayHost) ClearSubagentOverrides() {
	o.subOverrides = make(map[string]bool)
	for _, sa := range o.subActors {
		sa.localOverride = nil
	}
	o.RequestSync()
}

func (o *OverlayHost) Stop() {
	o.stopOnce.Do(func() {
		close(o.stopCh)
		C.meowDarwinStop()
	})
}

func (o *OverlayHost) startBackgroundTopBarPoller() {
	o.pollOnce.Do(func() {
		go o.pollActiveWindowLoop()
	})
}

func (o *OverlayHost) pollActiveWindowLoop() {
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-o.stopCh:
			return
		case <-tk.C:
			if o.hiddenAtomic.Load() || !o.perchAtomic.Load() {
				o.topBarMu.Lock()
				o.cachedTopBar = ActiveWindowTopBar{}
				o.topBarMu.Unlock()
				continue
			}
			var l, r, ty C.double
			var next ActiveWindowTopBar
			if C.meowDarwinGetActiveWindowTopBar(&l, &r, &ty) != 0 {
				next = ActiveWindowTopBar{Valid: true, Left: float64(l), Right: float64(r), TopY: float64(ty)}
			}
			o.topBarMu.Lock()
			o.cachedTopBar = next
			o.topBarMu.Unlock()
		}
	}
}

func (o *OverlayHost) Run() error {
	darwinHostMu.Lock()
	darwinHost = o
	darwinHostMu.Unlock()
	o.startBackgroundTopBarPoller()
	iconBytes, _ := readEmbeddedFile("brand/app-icon.png")
	var ptr unsafe.Pointer
	if len(iconBytes) > 0 {
		ptr = unsafe.Pointer(&iconBytes[0])
	}
	C.meowDarwinInitAndRun(ptr, C.int(len(iconBytes)))
	return nil
}

func renderTrayCatRGBA(atlas *SpriteAtlas) ([]byte, int, int) {
	const traySize = 44
	const pad = 4
	const inner = traySize - pad*2

	var src *image.NRGBA
	var cellRect image.Rectangle
	if atlas != nil && atlas.sheet != nil {
		src = atlas.sheet
		b := src.Bounds()
		cw, ch := maxInt(1, atlas.CellW), maxInt(1, atlas.CellH)
		cellRect = image.Rect(b.Min.X, b.Min.Y, minInt(b.Max.X, b.Min.X+cw), minInt(b.Max.Y, b.Min.Y+ch))
	}
	if src == nil || cellRect.Empty() {
		src = makeFallbackCatImage()
		cellRect = src.Bounds()
	}

	cropRect, ok := findOpaqueBoundsInRect(src, cellRect, 12)
	if !ok || cropRect.Empty() {
		cropRect = cellRect
	}

	dst := image.NewNRGBA(image.Rect(0, 0, traySize, traySize))
	sc := math.Min(float64(inner)/float64(maxInt(1, cropRect.Dx())), float64(inner)/float64(maxInt(1, cropRect.Dy())))
	dw := clampInt(int(math.Round(float64(cropRect.Dx())*sc)), 1, inner)
	dh := clampInt(int(math.Round(float64(cropRect.Dy())*sc)), 1, inner)
	ox := (traySize - dw) / 2
	oy := (traySize - dh) / 2
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), src, cropRect, xdraw.Over, nil)
	return dst.Pix, traySize, traySize
}

func (o *OverlayHost) refreshTrayIconIfNeeded(snap AppStateSnapshot, atlas *SpriteAtlas) {
	st := snap.Settings
	tooltip := "MeowPet · " + ResolveActiveCatName(snap)
	if o.traySynced && o.trayAtlas == atlas && o.trayTooltip == tooltip && o.trayHidden == st.TrayHidden {
		return
	}
	rgba, w, h := renderTrayCatRGBA(atlas)
	var ptr unsafe.Pointer
	if len(rgba) > 0 {
		ptr = unsafe.Pointer(&rgba[0])
	}
	ctip := C.CString(tooltip)
	hiddenInt := 0
	if st.TrayHidden {
		hiddenInt = 1
	}
	C.meowDarwinSetTrayIcon(ptr, C.int(w), C.int(h), ctip, C.int(hiddenInt))
	C.free(unsafe.Pointer(ctip))
	o.trayAtlas, o.trayTooltip, o.trayHidden, o.traySynced = atlas, tooltip, st.TrayHidden, true
}

func (o *OverlayHost) ensureAtlasUploaded(a *SpriteAtlas) {
	if a == nil || a.AtlasID == 0 {
		return
	}
	if o.uploadedAtlases == nil {
		o.uploadedAtlases = make(map[uint64]bool)
	}
	if o.uploadedAtlases[a.AtlasID] {
		return
	}
	rgba, imgW, imgH, cols, rows, cellW, cellH := a.GPUPremulSheet()
	if len(rgba) == 0 || imgW <= 0 || imgH <= 0 {
		return
	}
	C.meowDarwinUploadAtlas(
		C.uint64_t(a.AtlasID),
		unsafe.Pointer(&rgba[0]),
		C.int(imgW), C.int(imgH),
		C.int(cols), C.int(rows),
		C.int(cellW), C.int(cellH),
	)
	o.uploadedAtlases[a.AtlasID] = true
}

func (o *OverlayHost) pruneStaleAtlases() {
	if len(o.uploadedAtlases) == 0 {
		return
	}
	keep := o.ctrl.CachedAtlasIDs()
	if o.mainBody != nil && o.mainBody.Atlas != nil {
		keep[o.mainBody.Atlas.AtlasID] = true
	}
	for _, sa := range o.subActors {
		if sa.body != nil && sa.body.Atlas != nil {
			keep[sa.body.Atlas.AtlasID] = true
		}
	}
	for id := range o.uploadedAtlases {
		if !keep[id] {
			C.meowDarwinReleaseAtlas(C.uint64_t(id))
			delete(o.uploadedAtlases, id)
		}
	}
}

func (o *OverlayHost) PresentApprovalDialog(req ApprovalRequest) {
	title := firstNonEmpty(req.Title, "MeowPet 高危命令确认")
	body := "AI 正在请求执行以下操作，是否允许？"
	if req.Command != "" {
		body += "\n\n命令：" + req.Command
	}
	if req.RiskReason != "" {
		body += "\n风险提示：" + req.RiskReason
	}
	cid, ct, cb := C.CString(req.ID), C.CString(title), C.CString(body)
	C.meowDarwinPresentApproval(cid, ct, cb)
	C.free(unsafe.Pointer(cid))
	C.free(unsafe.Pointer(ct))
	C.free(unsafe.Pointer(cb))
}

//export goDarwinOnReady
func goDarwinOnReady() {
	if o := currentDarwinHost(); o != nil {
		o.startBackgroundTopBarPoller()
		o.refreshScreens()
		o.syncFromController()
	}
}

//export goDarwinOnSync
func goDarwinOnSync() {
	if o := currentDarwinHost(); o != nil {
		o.refreshScreens()
		o.syncFromController()
	}
}

//export goDarwinOnTick
func goDarwinOnTick() {
	if o := currentDarwinHost(); o != nil {
		o.onTick()
	}
}

//export goDarwinOnResetPos
func goDarwinOnResetPos() {
	o := currentDarwinHost()
	if o == nil || o.mainBody == nil {
		return
	}
	o.refreshScreens()
	o.draggingBody = nil
	o.hasWinFrame = false
	o.mainBody.SetWorkArea(o.primaryWork.Left, o.primaryWork.Top, o.primaryWork.Right, o.primaryWork.Bottom)
	o.mainBody.ResetToBottomRight()
	for _, sa := range o.subActors {
		rc := getDarwinMonitorWork(sa.body.X, sa.body.Y)
		sa.body.SetWorkArea(rc.Left, rc.Top, rc.Right, rc.Bottom)
	}
	o.renderFrame()
}

//export goDarwinHitOpaque
func goDarwinHitOpaque(px, py C.double) C.int {
	o := currentDarwinHost()
	if o == nil || o.isHidden || o.isLocked {
		return 0
	}
	x, y := float64(px), float64(py)
	o.hitMu.RLock()
	mainHit := o.lastMainHit
	if mainHit.atlas != nil && mainHit.atlas.HitTestPoseOpaque(mainHit.pose, x, y) {
		o.hitMu.RUnlock()
		return 1
	}
	for i := len(o.lastSubHits) - 1; i >= 0; i-- {
		sh := o.lastSubHits[i]
		if sh.atlas != nil && sh.atlas.HitTestPoseOpaque(sh.pose, x, y) {
			o.hitMu.RUnlock()
			return 1
		}
	}
	o.hitMu.RUnlock()
	return 0
}

func (o *OverlayHost) pickActorAtPoint(x, y float64) (*CatActor, *subagentActor) {
	o.hitMu.RLock()
	subHits := make([]actorHitEntry, len(o.lastSubHits))
	copy(subHits, o.lastSubHits)
	mainHit := o.lastMainHit
	o.hitMu.RUnlock()

	for i := len(o.subActors) - 1; i >= 0; i-- {
		if i < len(subHits) && subHits[i].atlas != nil && subHits[i].atlas.HitTestPoseOpaque(subHits[i].pose, x, y) {
			return o.subActors[i].body, o.subActors[i]
		}
	}
	if o.mainBody != nil && mainHit.atlas != nil && mainHit.atlas.HitTestPoseOpaque(mainHit.pose, x, y) {
		return o.mainBody, nil
	}
	for i := len(o.subActors) - 1; i >= 0; i-- {
		if o.subActors[i].body.HitTest(x, y) {
			return o.subActors[i].body, o.subActors[i]
		}
	}
	if o.mainBody != nil && o.mainBody.HitTest(x, y) {
		return o.mainBody, nil
	}
	return nil, nil
}

//export goDarwinPointerEvent
func goDarwinPointerEvent(kind C.int, px, py C.double) {
	o := currentDarwinHost()
	if o == nil {
		return
	}
	if int(kind) == 5 {
		o.popupMenu(true, nil)
		return
	}
	if o.isHidden {
		return
	}
	x, y, now := float64(px), float64(py), float64(time.Now().UnixNano())/1e9
	switch int(kind) {
	case 1:
		body, _ := o.pickActorAtPoint(x, y)
		o.draggingBody = body
		if o.draggingBody != nil {
			o.draggingBody.PointerDown(x, y, now)
			o.ensureTimer(16)
			o.renderFrame()
		}
	case 2:
		if o.draggingBody != nil {
			rc := getDarwinMonitorWork(x, y)
			o.draggingBody.UpdateDragWorkArea(rc.Left, rc.Top, rc.Right, rc.Bottom)
			o.draggingBody.PointerMove(x, y, now)
			o.ensureTimer(16)
			o.renderFrame()
		}
	case 3:
		if o.draggingBody != nil {
			rc := getDarwinMonitorWork(x, y)
			o.draggingBody.UpdateDragWorkArea(rc.Left, rc.Top, rc.Right, rc.Bottom)
			o.draggingBody.PointerUp(x, y, now)
			o.draggingBody = nil
			o.ensureTimer(16)
			o.renderFrame()
		}
	case 4:
		_, targetSub := o.pickActorAtPoint(x, y)
		o.popupMenu(false, targetSub)
	}
}

//export goDarwinMenuAction
func goDarwinMenuAction(action *C.char) {
	o := currentDarwinHost()
	if o == nil || action == nil {
		return
	}
	act, snap := C.GoString(action), o.ctrl.RenderState()
	st := snap.Settings
	switch {
	case strings.HasPrefix(act, "toggle_sub_hud:"):
		subID := strings.TrimPrefix(act, "toggle_sub_hud:")
		if subID != "" {
			if o.subOverrides == nil {
				o.subOverrides = make(map[string]bool)
			}
			cur := st.ShowSubagentHud
			if v, ok := o.subOverrides[subID]; ok {
				cur = v
			}
			for _, sa := range o.subActors {
				if sa.item.ID == subID && sa.localOverride != nil {
					cur = *sa.localOverride
					break
				}
			}
			next := !cur
			o.subOverrides[subID] = next
			for _, sa := range o.subActors {
				if sa.item.ID == subID {
					v := next
					sa.localOverride = &v
				}
			}
			o.renderFrame()
		}
	case act == "toggle_hide":
		v := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &v})
	case act == "toggle_lock":
		v := !st.ClickThroughLocked
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &v})
	case act == "reset_pos":
		o.ctrl.ResetCornerPosition()
	case act == "toggle_perch":
		v := !st.PerchOnWindows
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &v})
	case act == "toggle_roam":
		next := "free"
		if st.Roam == "free" {
			next = "off"
		}
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
	case act == "open_workshop":
		u := C.CString(fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort()))
		C.meowDarwinOpenURL(u)
		C.free(unsafe.Pointer(u))
	case act == "quit":
		o.ctrl.QuitApplication()
	case strings.HasPrefix(act, "scale:"):
		if sc, err := strconv.ParseFloat(strings.TrimPrefix(act, "scale:"), 64); err == nil && sc > 0 {
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{MainScale: &sc})
		}
	case strings.HasPrefix(act, "cat:"):
		if parts := strings.SplitN(strings.TrimPrefix(act, "cat:"), "/", 2); len(parts) == 2 {
			p, v, show := parts[0], parts[1], false
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PackID: &p, VariantID: &v, PetHidden: &show})
		}
	}
}

//export goDarwinApprovalResult
func goDarwinApprovalResult(reqID *C.char, allow C.int) {
	if o := currentDarwinHost(); o != nil && reqID != nil {
		dec := "deny"
		if allow != 0 {
			dec = "allow"
		}
		o.ctrl.RespondApproval(C.GoString(reqID), dec)
	}
}

func (o *OverlayHost) refreshScreens() {
	var l, t, r, b C.double
	C.meowDarwinGetPrimaryWorkArea(&l, &t, &r, &b)
	o.primaryWork = darwinRect{float64(l), float64(t), float64(r), float64(b)}
	C.meowDarwinGetVirtualBounds(&l, &t, &r, &b)
	o.virtualRect = darwinRect{float64(l), float64(t), float64(r), float64(b)}
}

func getDarwinMonitorWork(x, y float64) darwinRect {
	var l, t, r, b C.double
	C.meowDarwinGetMonitorWorkArea(C.double(x), C.double(y), &l, &t, &r, &b)
	return darwinRect{float64(l), float64(t), float64(r), float64(b)}
}

func (o *OverlayHost) ensureTimer(ms int) {
	if !o.isHidden && o.timerMs != ms {
		o.timerMs = ms
		C.meowDarwinSetTimerMs(C.int(ms))
	}
}

func (o *OverlayHost) syncFromController() {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	o.isHidden, o.isLocked = st.PetHidden, st.ClickThroughLocked
	o.hiddenAtomic.Store(st.PetHidden)
	o.perchAtomic.Store(st.PerchOnWindows)

	atlas := o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	o.refreshTrayIconIfNeeded(snap, atlas)

	if o.isHidden {
		o.draggingBody = nil
		o.timerMs = 0
		C.meowDarwinSetTimerMs(0)
		var hiddenScene C.MeowSceneFrame
		hiddenScene.hidden = 1
		C.meowDarwinPresentScene(&hiddenScene, nil, nil)
		return
	}

	o.ensureAtlasUploaded(atlas)
	if o.mainBody == nil || o.mainBody.Atlas != atlas || o.activePack != st.PackID || o.activeVar != st.VariantID {
		o.activePack, o.activeVar = st.PackID, st.VariantID
		if o.mainBody == nil {
			o.mainBody = NewCatActor("main", false, atlas, o.primaryWork.Left, o.primaryWork.Top, o.primaryWork.Right, o.primaryWork.Bottom, st.MainScale, o.primaryWork.Right-120, true)
		} else {
			o.mainBody.Atlas = atlas
			o.mainBody.SquashVel += 1.2
			o.mainBody.TriggerGesture(GesturePawWave)
			o.mainBody.MarkDirty()
		}
	}
	o.mainBody.Scale = st.MainScale
	o.mainBody.SetExternalStatus(snap.Status)

	now := float64(time.Now().UnixNano()) / 1e9
	if snap.SpeechText != "" && snap.SpeechText != o.speechText {
		o.speechText = snap.SpeechText
		o.speechClearAt = now + math.Max(4.8, float64(len([]rune(o.speechText)))*0.08+3.0)
		o.mainBody.MarkDirty()
	}

	existing := make(map[string]*subagentActor, len(o.subActors))
	for _, sa := range o.subActors {
		existing[sa.item.ID] = sa
	}
	next := make([]*subagentActor, 0, len(snap.Subagents))
	for i, it := range snap.Subagents {
		if sa, ok := existing[it.ID]; ok {
			sa.item, sa.body.Scale = it, st.SubagentScale
			sa.body.SetExternalStatus(it.Status)
			o.ensureAtlasUploaded(sa.body.Atlas)
			next = append(next, sa)
			continue
		}
		subAtlas := o.ctrl.PickSubagentAtlas(i)
		o.ensureAtlasUploaded(subAtlas)
		sx := clampFloat(o.mainBody.X-110-float64(i)*96, o.mainBody.WorkLeft+70, o.mainBody.WorkRight-70)
		b := NewCatActor(it.ID, true, subAtlas, o.mainBody.WorkLeft, o.mainBody.WorkTop, o.mainBody.WorkRight, o.mainBody.WorkBottom, st.SubagentScale, sx, true)
		b.SetExternalStatus(it.Status)
		var ov *bool
		if v, ok := o.subOverrides[it.ID]; ok {
			val := v
			ov = &val
		}
		next = append(next, &subagentActor{item: it, body: b, localOverride: ov})
	}
	o.subActors = next
	o.pruneStaleAtlases()

	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	for _, sa := range o.subActors {
		if sa.body.IsInteractiveMotion() {
			interactive = true
			break
		}
	}
	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, true))
	o.renderFrame()
}

func (o *OverlayHost) onTick() {
	if o.isHidden || o.mainBody == nil {
		return
	}
	nowT := time.Now()
	dt, nowSec := nowT.Sub(o.lastTick).Seconds(), float64(nowT.UnixNano())/1e9
	o.lastTick = nowT
	if o.speechText != "" && o.speechClearAt > 0 && nowSec >= o.speechClearAt {
		o.speechText, o.speechClearAt = "", 0
		o.mainBody.MarkDirty()
	}

	rs := o.ctrl.RenderState()
	st := rs.Settings
	o.perchAtomic.Store(st.PerchOnWindows)

	if st.PerchOnWindows {
		o.topBarMu.RLock()
		bar := o.cachedTopBar
		o.topBarMu.RUnlock()
		o.mainBody.SetActiveWindowTopBar(bar, true)
	} else {
		o.mainBody.SetActiveWindowTopBar(ActiveWindowTopBar{}, false)
	}

	var cx, cy C.double
	if C.meowDarwinGetCursorPos(&cx, &cy) != 0 {
		o.mainBody.UpdateCursor(float64(cx), float64(cy), nowSec)
		for _, sa := range o.subActors {
			sa.body.UpdateCursor(float64(cx), float64(cy), nowSec)
		}
	}

	o.mainBody.Step(dt, nowSec, st.Roam, st.Temperament)
	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	highFreq := o.mainBody.IsHighFreqActive(nowSec) || o.speechText != ""
	dirty := o.mainBody.IsVisuallyDirty()

	for _, sa := range o.subActors {
		sa.body.Step(dt, nowSec, "off", st.Temperament)
		if sa.body.IsInteractiveMotion() {
			interactive = true
		}
		if sa.body.IsHighFreqActive(nowSec) {
			highFreq = true
		}
		if sa.body.IsVisuallyDirty() {
			dirty = true
		}
	}

	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq))
	if dirty || interactive || o.speechText != "" {
		o.renderFrame()
	}
}

func copyGoStrToCArray(dst []C.char, s string) {
	if len(dst) == 0 {
		return
	}
	n := minInt(len(s), len(dst)-1)
	for i := 0; i < n; i++ {
		dst[i] = C.char(s[i])
	}
	dst[n] = 0
}

func truncateDarwinRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

func buildCActorLayerDesc(atlas *SpriteAtlas, p PetPose, winX, winY float64) C.MeowActorLayerDesc {
	var d C.MeowActorLayerDesc
	if atlas != nil {
		d.atlasID = C.uint64_t(atlas.AtlasID)
	}
	d.gpuRow = C.int(p.GPURow)
	d.gpuCol = C.int(p.GPUCol)
	if p.Mirrored {
		d.mirrored = 1
	}
	d.tiltRad = C.float(p.TiltDeg * math.Pi / 180.0)
	d.drawX = C.float(p.DrawLeft - winX)
	d.drawY = C.float(p.DrawTop - winY)
	d.drawW = C.float(p.DrawW)
	d.drawH = C.float(p.DrawH)
	d.shadowCX = C.float(p.ShadowX - winX)
	d.shadowCY = C.float(p.ShadowY - winY)
	d.shadowRX = C.float(p.ShadowRX)
	d.shadowRY = C.float(p.ShadowRY)
	d.shadowAlpha = C.float(p.ShadowAlpha)
	return d
}

func (o *OverlayHost) renderFrame() {
	if o.isHidden || o.mainBody == nil {
		return
	}
	nowSec := float64(time.Now().UnixNano()) / 1e9
	rs := o.ctrl.RenderState()
	st := rs.Settings

	o.ensureAtlasUploaded(o.mainBody.Atlas)
	mp := o.mainBody.CurrentPoseMode(nowSec, st.Temperament, false)
	sps := make([]PetPose, len(o.subActors))
	for i, sa := range o.subActors {
		o.ensureAtlasUploaded(sa.body.Atlas)
		sps[i] = sa.body.CurrentPoseMode(nowSec, st.Temperament, false)
	}

	// 更新 O(1) 像素透明命中测试快照
	o.hitMu.Lock()
	o.lastMainHit = actorHitEntry{atlas: o.mainBody.Atlas, pose: mp}
	if cap(o.lastSubHits) < len(o.subActors) {
		o.lastSubHits = make([]actorHitEntry, len(o.subActors))
	} else {
		o.lastSubHits = o.lastSubHits[:len(o.subActors)]
	}
	for i, sa := range o.subActors {
		o.lastSubHits[i] = actorHitEntry{atlas: sa.body.Atlas, pose: sps[i]}
	}
	o.hitMu.Unlock()

	speech, badge, tele := "", "", ""
	if st.ShowSpeechBubble {
		speech = strings.TrimSpace(o.speechText)
		if speech == "" && rs.ThinkingText != "" && isActiveWork(rs.Status) {
			speech = "思考：" + strings.TrimSpace(rs.ThinkingText)
		}
	}
	if st.ShowStatusPill {
		badge = firstNonEmpty(rs.Badge, defaultBadgeForStatus(rs.Status))
	}
	hasCtx := rs.Telemetry.ContextLimit > 0 && (rs.Telemetry.ContextUsed > 0 || rs.Telemetry.Compacted)
	hasTok := rs.Telemetry.OverallTokPerSec > 0 || rs.Telemetry.StreamTokPerSec > 0
	if st.ShowTelemetryBar && (hasCtx || hasTok) {
		var parts []string
		if hasCtx {
			parts = append(parts, fmt.Sprintf("CTX %.0f%%", clampFloat(rs.Telemetry.ContextPercent, 0, 100)))
		}
		if hasTok {
			spd := rs.Telemetry.OverallTokPerSec
			if spd <= 0 {
				spd = rs.Telemetry.StreamTokPerSec
			}
			if spd > 0 {
				parts = append(parts, fmt.Sprintf("%.1f tok/s", spd))
			}
		}
		tele = strings.Join(parts, " · ")
	}

	// 计算紧凑内容包围盒（用于 NSPanel 窗口滞回稳定）
	cMinX := math.Min(mp.DrawLeft-16, mp.ShadowX-mp.ShadowRX-8)
	cMaxX := math.Max(mp.DrawLeft+float64(mp.DrawW)+16, mp.ShadowX+mp.ShadowRX+8)
	cMinY := math.Min(mp.DrawTop-14, mp.ShadowY-mp.ShadowRY-8)
	cMaxY := math.Max(mp.DrawTop+float64(mp.DrawH)+14, mp.ShadowY+mp.ShadowRY+10)
	if speech != "" || badge != "" || tele != "" {
		cMinX = math.Min(cMinX, mp.HeadX-136)
		cMaxX = math.Max(cMaxX, mp.HeadX+136)
		cMinY = math.Min(cMinY, mp.HeadTopY-92)
	}
	for _, p := range o.mainBody.Particles {
		cMinX, cMaxX = math.Min(cMinX, p.X-p.Size-4), math.Max(cMaxX, p.X+p.Size+4)
		cMinY, cMaxY = math.Min(cMinY, p.Y-p.Size-4), math.Max(cMaxY, p.Y+p.Size+4)
	}
	for i, sp := range sps {
		cMinX = math.Min(cMinX, math.Min(sp.DrawLeft-14, sp.ShadowX-sp.ShadowRX-6))
		cMaxX = math.Max(cMaxX, math.Max(sp.DrawLeft+float64(sp.DrawW)+14, sp.ShadowX+sp.ShadowRX+6))
		cMinY = math.Min(cMinY, math.Min(sp.DrawTop-12, sp.ShadowY-sp.ShadowRY-6))
		cMaxY = math.Max(cMaxY, math.Max(sp.DrawTop+float64(sp.DrawH)+12, sp.ShadowY+sp.ShadowRY+8))
		sa := o.subActors[i]
		subVis := st.ShowSubagentHud
		if sa.localOverride != nil {
			subVis = *sa.localOverride
		} else if v, ok := o.subOverrides[sa.item.ID]; ok {
			subVis = v
		}
		if subVis {
			cMinX, cMaxX = math.Min(cMinX, sp.HeadX-104), math.Max(cMaxX, sp.HeadX+104)
			cMinY = math.Min(cMinY, sp.HeadTopY-68)
		}
		for _, p := range sa.body.Particles {
			cMinX, cMaxX = math.Min(cMinX, p.X-p.Size-4), math.Max(cMaxX, p.X+p.Size+4)
			cMinY, cMaxY = math.Min(cMinY, p.Y-p.Size-4), math.Max(cMaxY, p.Y+p.Size+4)
		}
	}

	const (
		bufferPad  = 192.0
		safeMargin = 48.0
		minWinW    = 520
		minWinH    = 420
	)
	idealW := maxInt(minWinW, ((int(math.Ceil(cMaxX-cMinX+bufferPad*2.0))+31)/32)*32)
	idealH := maxInt(minWinH, ((int(math.Ceil(cMaxY-cMinY+bufferPad*2.0))+31)/32)*32)

	winL, winT := float64(o.winX), float64(o.winY)
	winR, winB := float64(o.winX+o.canvasW), float64(o.winY+o.canvasH)
	inSafeZone := o.hasWinFrame &&
		o.canvasW >= minWinW && o.canvasH >= minWinH &&
		(cMinX-winL) >= safeMargin &&
		(winR-cMaxX) >= safeMargin &&
		(cMinY-winT) >= safeMargin &&
		(winB-cMaxY) >= safeMargin &&
		o.canvasW <= idealW+320 &&
		o.canvasH <= idealH+320

	moveWindow := 0
	if !inSafeZone {
		cx, cy := (cMinX+cMaxX)*0.5, (cMinY+cMaxY)*0.5
		o.canvasW, o.canvasH = idealW, idealH
		o.winX = int(math.Round(cx - float64(idealW)*0.5))
		o.winY = int(math.Round(cy - float64(idealH)*0.5))
		o.hasWinFrame = true
		moveWindow = 1
	}

	wx, wy := float64(o.winX), float64(o.winY)

	if cap(o.cSubBuf) < len(o.subActors) {
		o.cSubBuf = make([]C.MeowSubagentDesc, len(o.subActors))
	} else {
		o.cSubBuf = o.cSubBuf[:len(o.subActors)]
	}
	for i, sa := range o.subActors {
		sp := sps[i]
		var sd C.MeowSubagentDesc
		sd.actor = buildCActorLayerDesc(sa.body.Atlas, sp, wx, wy)
		sd.headX = C.float(sp.HeadX - wx)
		sd.headTopY = C.float(sp.HeadTopY - wy)

		subVis := st.ShowSubagentHud
		if sa.localOverride != nil {
			subVis = *sa.localOverride
		} else if v, ok := o.subOverrides[sa.item.ID]; ok {
			subVis = v
		}
		showName := st.ShowSubagentName
		progStr := truncateDarwinRunes(strings.TrimSpace(sa.item.ProgressText), 18)
		showProg := st.ShowSubagentProgress && progStr != ""
		showBar := st.ShowSubagentBar && sa.item.ProgressPercent != nil
		if subVis && (showName || showProg || showBar) {
			sd.hudVisible = 1
			if showName {
				sd.showName = 1
				nm := truncateDarwinRunes(firstNonEmpty(sa.item.Name, sa.item.Role, sa.item.ID), 16)
				copyGoStrToCArray(sd.name[:], nm)
			}
			if showProg {
				sd.showProg = 1
				copyGoStrToCArray(sd.progress[:], progStr)
			}
			if showBar && sa.item.ProgressPercent != nil {
				sd.showBar = 1
				sd.barPct = C.float(clampFloat(float64(*sa.item.ProgressPercent)/100.0, 0, 1))
			}
			dr, dg, db := statusDotRGB(sa.item.Status)
			sd.dotR, sd.dotG, sd.dotB = C.int(dr), C.int(dg), C.int(db)
		}
		o.cSubBuf[i] = sd
	}

	pCount := 0
	appendParticles := func(list []PetParticle) {
		for _, p := range list {
			if pCount >= len(o.cPartBuf) {
				return
			}
			alpha := clampFloat(1.0-p.Age/math.Max(0.01, p.Life), 0, 1) * 0.94
			o.cPartBuf[pCount] = C.MeowParticleDesc{
				kind:  C.int(p.Kind),
				cx:    C.float(p.X - wx),
				cy:    C.float(p.Y - wy),
				size:  C.float(math.Max(5.0, p.Size)),
				alpha: C.float(alpha),
			}
			pCount++
		}
	}
	for _, sa := range o.subActors {
		appendParticles(sa.body.Particles)
	}
	appendParticles(o.mainBody.Particles)

	dr, dg, db := statusDotRGB(rs.Status)
	cs, cb, ct := C.CString(speech), C.CString(badge), C.CString(tele)
	defer func() {
		C.free(unsafe.Pointer(cs))
		C.free(unsafe.Pointer(cb))
		C.free(unsafe.Pointer(ct))
	}()

	var scene C.MeowSceneFrame
	scene.winX = C.int(o.winX)
	scene.winY = C.int(o.winY)
	scene.winW = C.int(o.canvasW)
	scene.winH = C.int(o.canvasH)
	scene.moveWindow = C.int(moveWindow)
	scene.hidden = 0
	if o.isLocked {
		scene.locked = 1
	}
	scene.mainActor = buildCActorLayerDesc(o.mainBody.Atlas, mp, wx, wy)
	scene.mainHeadX = C.float(mp.HeadX - wx)
	scene.mainHeadY = C.float(mp.HeadTopY - wy)
	scene.mainDotR, scene.mainDotG, scene.mainDotB = C.int(dr), C.int(dg), C.int(db)
	scene.speech = cs
	scene.badge = cb
	scene.telemetry = ct
	scene.subCount = C.int(len(o.cSubBuf))
	var subsPtr *C.MeowSubagentDesc
	if len(o.cSubBuf) > 0 {
		subsPtr = &o.cSubBuf[0]
	}
	scene.particleCount = C.int(pCount)
	var partsPtr *C.MeowParticleDesc
	if pCount > 0 {
		partsPtr = &o.cPartBuf[0]
	}
	C.meowDarwinPresentScene(&scene, subsPtr, partsPtr)
}

func (o *OverlayHost) popupMenu(fromStatusItem bool, targetSub *subagentActor) {
	snap := o.ctrl.StateSnapshot()
	items := BuildTrayMenuItems(snap)
	if targetSub != nil {
		subVisible := snap.Settings.ShowSubagentHud
		if targetSub.localOverride != nil {
			subVisible = *targetSub.localOverride
		} else if v, ok := o.subOverrides[targetSub.item.ID]; ok {
			subVisible = v
		}
		label := "显示此子代理头顶信息"
		if subVisible {
			label = "隐藏此子代理头顶信息"
		}
		head := []TrayMenuItem{
			{Title: label, Action: "toggle_sub_hud:" + targetSub.item.ID},
			{Sep: true},
		}
		items = append(head, items...)
	}
	jb, _ := json.Marshal(items)
	cs := C.CString(string(jb))
	fromInt := 0
	if fromStatusItem {
		fromInt = 1
	}
	C.meowDarwinShowContextMenu(cs, C.int(fromInt))
	C.free(unsafe.Pointer(cs))
}
