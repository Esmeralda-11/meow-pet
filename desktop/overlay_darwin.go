//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework CoreGraphics

#include <stdlib.h>
#include <stdint.h>

void meowDarwinInitAndRun(const void *iconBytes, int iconLen);
void meowDarwinStop(void);
void meowDarwinRequestSync(void);
void meowDarwinRequestResetPos(void);
void meowDarwinPresentFrame(int winX, int winY, int winW, int winH, const void *rgbaPixels, int hidden, int locked);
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
void meowDarwinSetHUDText(const char *speech, const char *badge, int dotR, int dotG, int dotB, const char *telemetry, int headX, int headY);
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

var (
	darwinHostMu sync.Mutex
	darwinHost   *OverlayHost
)

type OverlayHost struct {
	ctrl                     *AppController
	primaryWork, virtualRect darwinRect
	pixels                   []byte
	canvasW, canvasH         int
	winX, winY               int
	mainBody                 *CatActor
	subActors                []*subagentActor
	subOverrides             map[string]bool
	activePack, activeVar    string
	trayAtlas                *SpriteAtlas
	trayTooltip              string
	trayHidden               bool
	traySynced               bool
	draggingBody             *CatActor
	lastTick, lastTopPoll    time.Time
	timerMs                  int
	isHidden, isLocked       bool
	stopped                  bool
	speechText               string
	speechClearAt            float64
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	return &OverlayHost{ctrl: ctrl, subOverrides: make(map[string]bool), lastTick: time.Now()}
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
	if !o.stopped {
		o.stopped = true
		C.meowDarwinStop()
	}
}

func (o *OverlayHost) Run() error {
	darwinHostMu.Lock()
	darwinHost = o
	darwinHostMu.Unlock()
	iconBytes, _ := readEmbeddedFile("brand/app-icon.png")
	var ptr unsafe.Pointer
	if len(iconBytes) > 0 {
		ptr = unsafe.Pointer(&iconBytes[0])
	}
	C.meowDarwinInitAndRun(ptr, C.int(len(iconBytes)))
	return nil
}

// renderTrayCatRGBA 从当前启用猫咪第 1 帧紧裁非透明边界并留 4px 呼吸留白，高质量缩放到 44×44px (22×22pt Retina) 透明底头像。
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
		o.refreshScreens()
		o.syncFromController()
	}
}

//export goDarwinOnSync
func goDarwinOnSync() {
	if o := currentDarwinHost(); o != nil {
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
	if o == nil || o.isHidden || o.isLocked || len(o.pixels) == 0 {
		return 0
	}
	lx, ly := int(math.Round(float64(px)))-o.winX, int(math.Round(float64(py)))-o.winY
	if lx >= 0 && ly >= 0 && lx < o.canvasW && ly < o.canvasH && o.pixels[(ly*o.canvasW+lx)*4+3] > 24 {
		return 1
	}
	return 0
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
		for i := len(o.subActors) - 1; i >= 0; i-- {
			if o.subActors[i].body.HitTest(x, y) {
				o.draggingBody = o.subActors[i].body
				break
			}
		}
		if o.draggingBody == nil && o.mainBody != nil && o.mainBody.HitTest(x, y) {
			o.draggingBody = o.mainBody
		}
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
			o.renderFrame()
		}
	case 3:
		if o.draggingBody != nil {
			rc := getDarwinMonitorWork(x, y)
			o.draggingBody.UpdateDragWorkArea(rc.Left, rc.Top, rc.Right, rc.Bottom)
			o.draggingBody.PointerUp(x, y, now)
			o.draggingBody = nil
			o.renderFrame()
		}
	case 4:
		var targetSub *subagentActor
		for i := len(o.subActors) - 1; i >= 0; i-- {
			if o.subActors[i].body.HitTest(x, y) {
				targetSub = o.subActors[i]
				break
			}
		}
		o.popupMenu(false, targetSub)
	}
}

//export goDarwinMenuAction
func goDarwinMenuAction(action *C.char) {
	o := currentDarwinHost()
	if o == nil || action == nil {
		return
	}
	act, snap := C.GoString(action), o.ctrl.StateSnapshot()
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
	atlas := o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	o.refreshTrayIconIfNeeded(snap, atlas)

	if o.isHidden {
		o.timerMs = 0
		C.meowDarwinSetTimerMs(0)
		C.meowDarwinPresentFrame(0, 0, 1, 1, nil, 1, 0)
		return
	}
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
			next = append(next, sa)
			continue
		}
		sx := clampFloat(o.mainBody.X-110-float64(i)*96, o.mainBody.WorkLeft+70, o.mainBody.WorkRight-70)
		b := NewCatActor(it.ID, true, o.ctrl.PickSubagentAtlas(i), o.mainBody.WorkLeft, o.mainBody.WorkTop, o.mainBody.WorkRight, o.mainBody.WorkBottom, st.SubagentScale, sx, true)
		b.SetExternalStatus(it.Status)
		var ov *bool
		if v, ok := o.subOverrides[it.ID]; ok {
			val := v
			ov = &val
		}
		next = append(next, &subagentActor{item: it, body: b, localOverride: ov})
	}
	o.subActors = next
	o.ensureTimer(FrameIntervalMsForFps(st.PowerSaverFps, true))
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
	st := o.ctrl.StateSnapshot().Settings
	if nowT.Sub(o.lastTopPoll) >= 850*time.Millisecond {
		o.lastTopPoll = nowT
		var l, r, ty C.double
		if st.PerchOnWindows && C.meowDarwinGetActiveWindowTopBar(&l, &r, &ty) != 0 {
			o.mainBody.SetActiveWindowTopBar(ActiveWindowTopBar{Valid: true, Left: float64(l), Right: float64(r), TopY: float64(ty)}, true)
		} else {
			o.mainBody.SetActiveWindowTopBar(ActiveWindowTopBar{}, false)
		}
	}
	var cx, cy C.double
	if C.meowDarwinGetCursorPos(&cx, &cy) != 0 {
		o.mainBody.UpdateCursor(float64(cx), float64(cy), nowSec)
		for _, sa := range o.subActors {
			sa.body.UpdateCursor(float64(cx), float64(cy), nowSec)
		}
	}
	o.mainBody.Step(dt, nowSec, st.Roam, st.Temperament)
	highFreq, dirty := o.mainBody.IsHighFreqActive(nowSec) || o.speechText != "", o.mainBody.IsVisuallyDirty()
	for _, sa := range o.subActors {
		sa.body.Step(dt, nowSec, "off", st.Temperament)
		if sa.body.IsHighFreqActive(nowSec) {
			highFreq = true
		}
		if sa.body.IsVisuallyDirty() {
			dirty = true
		}
	}
	o.ensureTimer(FrameIntervalMsForFps(st.PowerSaverFps, highFreq))
	if dirty || o.speechText != "" {
		o.renderFrame()
	}
}

func (o *OverlayHost) renderFrame() {
	if o.isHidden || o.mainBody == nil {
		return
	}
	nowSec := float64(time.Now().UnixNano()) / 1e9
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	mp := o.mainBody.CurrentPose(nowSec, st.Temperament)
	sps := make([]PetPose, len(o.subActors))
	for i, sa := range o.subActors {
		sps[i] = sa.body.CurrentPose(nowSec, st.Temperament)
	}
	minX, maxX, minY, maxY := mp.DrawLeft-140, mp.DrawLeft+float64(mp.DrawW)+140, math.Min(mp.HeadTopY-108, mp.ShadowY-mp.ShadowRY-8), math.Max(mp.DrawTop+float64(mp.DrawH), mp.ShadowY+mp.ShadowRY)+18
	for _, p := range o.mainBody.Particles {
		minX, maxX, minY, maxY = math.Min(minX, p.X-18), math.Max(maxX, p.X+18), math.Min(minY, p.Y-18), math.Max(maxY, p.Y+18)
	}
	for _, sp := range sps {
		minX, maxX, minY, maxY = math.Min(minX, sp.DrawLeft-115), math.Max(maxX, sp.DrawLeft+float64(sp.DrawW)+115), math.Min(minY, sp.HeadTopY-84), math.Max(maxY, sp.DrawTop+float64(sp.DrawH)+16)
	}
	vr := o.virtualRect
	minX, minY, maxX, maxY = math.Max(vr.Left, math.Floor(minX)), math.Max(vr.Top, math.Floor(minY)), math.Min(vr.Right, math.Ceil(maxX)), math.Min(vr.Bottom+8, math.Ceil(maxY))
	needW, needH := maxInt(256, ((int(maxX-minX)+63)/64)*64), maxInt(256, ((int(maxY-minY)+63)/64)*64)
	o.winX, o.winY, o.canvasW, o.canvasH = int(minX), int(minY), needW, needH
	if len(o.pixels) != needW*needH*4 {
		o.pixels = make([]byte, needW*needH*4)
	} else {
		clear(o.pixels)
	}

	for i, sa := range o.subActors {
		o.drawEllipse(sps[i].ShadowX-float64(o.winX), sps[i].ShadowY-float64(o.winY), sps[i].ShadowRX, sps[i].ShadowRY, 10, 12, 18, sps[i].ShadowAlpha)
		o.blitRGBA(sps[i].Frame, int(math.Round(sps[i].DrawLeft))-o.winX, int(math.Round(sps[i].DrawTop))-o.winY)
		o.drawParticles(sa.body.Particles)
	}
	o.drawEllipse(mp.ShadowX-float64(o.winX), mp.ShadowY-float64(o.winY), mp.ShadowRX, mp.ShadowRY, 10, 12, 18, mp.ShadowAlpha)
	o.blitRGBA(mp.Frame, int(math.Round(mp.DrawLeft))-o.winX, int(math.Round(mp.DrawTop))-o.winY)
	o.drawParticles(o.mainBody.Particles)

	speech, badge, tele := "", "", ""
	if st.ShowSpeechBubble {
		speech = strings.TrimSpace(o.speechText)
		if speech == "" && snap.ThinkingText != "" && isActiveWork(snap.Status) {
			speech = "思考：" + strings.TrimSpace(snap.ThinkingText)
		}
	}
	if st.ShowStatusPill {
		badge = firstNonEmpty(snap.Badge, defaultBadgeForStatus(snap.Status))
	}
	if st.ShowTelemetryBar && snap.Telemetry.ContextLimit > 0 && snap.Telemetry.ContextUsed > 0 {
		tele = fmt.Sprintf("CTX %.0f%%", snap.Telemetry.ContextPercent)
	}
	dr, dg, db := statusDotRGB(snap.Status)
	cs, cb, ct := C.CString(speech), C.CString(badge), C.CString(tele)
	C.meowDarwinSetHUDText(cs, cb, C.int(dr), C.int(dg), C.int(db), ct, C.int(math.Round(mp.HeadX))-C.int(o.winX), C.int(math.Round(mp.HeadTopY))-C.int(o.winY))
	C.free(unsafe.Pointer(cs))
	C.free(unsafe.Pointer(cb))
	C.free(unsafe.Pointer(ct))
	lockInt := 0
	if o.isLocked {
		lockInt = 1
	}
	C.meowDarwinPresentFrame(C.int(o.winX), C.int(o.winY), C.int(needW), C.int(needH), unsafe.Pointer(&o.pixels[0]), 0, C.int(lockInt))
}

func (o *OverlayHost) blendRGBA(x, y int, r, g, b, a uint8) {
	if a == 0 || x < 0 || y < 0 || x >= o.canvasW || y >= o.canvasH {
		return
	}
	i, sa := (y*o.canvasW+x)*4, uint32(a)
	inv := 255 - sa
	o.pixels[i+0] = uint8(minInt(255, int((uint32(r)*sa+(uint32(o.pixels[i+0])*inv))/255)))
	o.pixels[i+1] = uint8(minInt(255, int((uint32(g)*sa+(uint32(o.pixels[i+1])*inv))/255)))
	o.pixels[i+2] = uint8(minInt(255, int((uint32(b)*sa+(uint32(o.pixels[i+2])*inv))/255)))
	o.pixels[i+3] = uint8(minInt(255, int(sa+(uint32(o.pixels[i+3])*inv)/255)))
}

func (o *OverlayHost) blitRGBA(src *image.NRGBA, dstX, dstY int) {
	if src == nil {
		return
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for sy := 0; sy < sh; sy++ {
		if ty := dstY + sy; ty >= 0 && ty < o.canvasH {
			sRow := sy * src.Stride
			for sx := 0; sx < sw; sx++ {
				if tx := dstX + sx; tx >= 0 && tx < o.canvasW {
					if si := sRow + sx*4; src.Pix[si+3] > 0 {
						o.blendRGBA(tx, ty, src.Pix[si], src.Pix[si+1], src.Pix[si+2], src.Pix[si+3])
					}
				}
			}
		}
	}
}

func (o *OverlayHost) drawEllipse(cx, cy, rx, ry float64, r, g, b uint8, alpha float64) {
	if rx < 1.5 || ry < 1.5 {
		return
	}
	for y := maxInt(0, int(math.Floor(cy-ry))); y <= minInt(o.canvasH-1, int(math.Ceil(cy+ry))); y++ {
		dy := (float64(y) - cy) / ry
		for x := maxInt(0, int(math.Floor(cx-rx))); x <= minInt(o.canvasW-1, int(math.Ceil(cx+rx))); x++ {
			dx := (float64(x) - cx) / rx
			if d2 := dx*dx + dy*dy; d2 < 1.0 {
				o.blendRGBA(x, y, r, g, b, uint8(math.Round((1.0-d2)*alpha*255.0)))
			}
		}
	}
}

func (o *OverlayHost) drawParticles(ps []PetParticle) {
	for _, p := range ps {
		o.drawEllipse(p.X-float64(o.winX), p.Y-float64(o.winY), p.Size*0.48, p.Size*0.48, p.R, p.G, p.B, clampFloat(1.0-p.Age/math.Max(0.01, p.Life), 0, 1)*0.92)
	}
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
