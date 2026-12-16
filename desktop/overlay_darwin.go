//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework CoreGraphics

#include "darwin_internal.h"
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type darwinRect struct{ Left, Top, Right, Bottom float64 }

type actorHitEntry struct {
	atlas      *SpriteAtlas
	pose       PetPose
	hasBounds  bool
	boundsRect darwinRect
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
	uploadedAtlases map[uint64]bool
	activePack      string
	activeVar       string

	trayAtlas   *SpriteAtlas
	trayTooltip string
	trayHidden  bool
	traySynced  bool

	draggingBody *CatActor
	lastTick     time.Time
	timerMs      int
	isHidden     bool
	isLocked     bool
	hudTracker   HUDTracker

	hitMu       sync.RWMutex
	lastMainHit actorHitEntry

	topBarMu     sync.RWMutex
	cachedTopBar ActiveWindowTopBar
	perchAtomic  atomic.Bool
	hiddenAtomic atomic.Bool
	lockedAtomic atomic.Bool

	stopCh   chan struct{}
	stopOnce sync.Once
	pollOnce sync.Once

	cPartBuf []C.MeowParticleDesc
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:            ctrl,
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
	defer func() {
		o.stopOnce.Do(func() {
			close(o.stopCh)
		})
		for id := range o.uploadedAtlases {
			C.meowDarwinReleaseAtlas(C.uint64_t(id))
			delete(o.uploadedAtlases, id)
		}
		darwinHostMu.Lock()
		if darwinHost == o {
			darwinHost = nil
		}
		darwinHostMu.Unlock()
	}()

	o.startBackgroundTopBarPoller()
	iconBytes, _ := readEmbeddedFile("brand/app-icon.png")
	var ptr unsafe.Pointer
	if len(iconBytes) > 0 {
		ptr = unsafe.Pointer(&iconBytes[0])
	}
	C.meowDarwinInitAndRun(ptr, C.int(len(iconBytes)))
	return nil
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
	a.ReleaseSheetAfterGPUUpload()
}

func (o *OverlayHost) pruneStaleAtlases() {
	if len(o.uploadedAtlases) == 0 {
		return
	}
	keep := o.ctrl.CachedAtlasIDs()
	if o.mainBody != nil && o.mainBody.Atlas != nil {
		keep[o.mainBody.Atlas.AtlasID] = true
	}
	for id := range o.uploadedAtlases {
		if !keep[id] {
			C.meowDarwinReleaseAtlas(C.uint64_t(id))
			delete(o.uploadedAtlases, id)
		}
	}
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
	o.renderFrame()
}

//export goDarwinPlaceHUD
func goDarwinPlaceHUD(
	headX, headTopY C.double,
	catL, catT, catR, catB C.double,
	workL, workT, workR, workB C.double,
	w, h C.double, isAttention C.int,
	outX, outY, outTailX *C.double, outShowTail *C.int,
) {
	p := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: float64(headX), HeadTopY: float64(headTopY),
		CatLeft: float64(catL), CatTop: float64(catT), CatRight: float64(catR), CatBottom: float64(catB),
		WorkLeft: float64(workL), WorkTop: float64(workT), WorkRight: float64(workR), WorkBottom: float64(workB),
		Width: float64(w), Height: float64(h), IsAttention: isAttention != 0,
	})
	if outX != nil {
		*outX = C.double(p.X)
	}
	if outY != nil {
		*outY = C.double(p.Y)
	}
	if outTailX != nil {
		*outTailX = C.double(p.TailX)
	}
	if outShowTail != nil {
		*outShowTail = C.int(iff(p.ShowTail, 1, 0))
	}
}

//export goDarwinHUDAction
func goDarwinHUDAction(action C.int, revision C.uint64_t) {
	o := currentDarwinHost()
	if o == nil {
		return
	}
	act, rev := int(action), uint64(revision)
	if act == int(C.MEOW_HUD_ACTION_DISMISS) {
		go o.ctrl.DismissCompanionAttention(rev)
		return
	}
	if act == int(C.MEOW_HUD_ACTION_ACTIVATE) {
		go o.activateHostOrFallback(rev)
	}
}

func (o *OverlayHost) activateHostOrFallback(rev uint64) {
	rs := o.ctrl.RenderState()
	if !rs.Attention.Visible && normalizeStatus(rs.Status) != "ATTENTION" {
		return
	}
	if rev != 0 && rs.Attention.Revision != 0 && rs.Attention.Revision != rev {
		return
	}
	targets := ResolveHostActivationTargets(rs.Attention)
	cCSV := C.CString(strings.Join(targets.DarwinBundleIDs, ","))
	ok := C.meowDarwinActivateHostWindow(C.int(targets.TargetPID), cCSV)
	C.free(unsafe.Pointer(cCSV))
	if ok == 0 {
		targetRev := rs.Attention.Revision
		if targetRev == 0 {
			targetRev = rev
		}
		o.hudTracker.NotifyActivateFailed(targetRev, time.Now())
		o.RequestSync()
		time.AfterFunc(HUDFallbackTipDuration+40*time.Millisecond, func() {
			o.RequestSync()
		})
	}
}

func hitTestEntryFallbackBounds(entry actorHitEntry, x, y float64) bool {
	if !isFiniteFloat(x) || !isFiniteFloat(y) {
		return false
	}
	if entry.pose.DrawW > 0 && entry.pose.DrawH > 0 {
		l, t := entry.pose.DrawLeft, entry.pose.DrawTop
		r, b := l+float64(entry.pose.DrawW), t+float64(entry.pose.DrawH)
		if x >= l && x <= r && y >= t && y <= b {
			return true
		}
	}
	if entry.hasBounds {
		rc := entry.boundsRect
		return x >= rc.Left && x <= rc.Right && y >= rc.Top && y <= rc.Bottom
	}
	return false
}

//export goDarwinHitOpaque
func goDarwinHitOpaque(px, py C.double) C.int {
	o := currentDarwinHost()
	if o == nil || o.hiddenAtomic.Load() || o.lockedAtomic.Load() {
		return 0
	}
	x, y := float64(px), float64(py)
	if !isFiniteFloat(x) || !isFiniteFloat(y) {
		return 0
	}
	o.hitMu.RLock()
	mainHit := o.lastMainHit
	o.hitMu.RUnlock()

	if mainHit.atlas != nil && mainHit.atlas.HasAnyNonEmptyCell() && mainHit.atlas.IsCellNonEmpty(mainHit.pose.Row, mainHit.pose.Col) {
		if mainHit.atlas.HitTestPoseOpaque(mainHit.pose, x, y) {
			return 1
		}
		return 0
	}
	if hitTestEntryFallbackBounds(mainHit, x, y) {
		return 1
	}
	return 0
}

func (o *OverlayHost) pickActorAtPoint(x, y float64) *CatActor {
	o.hitMu.RLock()
	mainHit := o.lastMainHit
	o.hitMu.RUnlock()

	if o.mainBody != nil && mainHit.atlas != nil && mainHit.atlas.HitTestPoseOpaque(mainHit.pose, x, y) {
		return o.mainBody
	}
	if o.mainBody != nil && o.mainBody.HitTest(x, y) {
		return o.mainBody
	}
	return nil
}

//export goDarwinPointerEvent
func goDarwinPointerEvent(kind C.int, px, py C.double) {
	o := currentDarwinHost()
	if o == nil {
		return
	}
	if int(kind) == 5 {
		o.popupMenu(true)
		return
	}
	if o.hiddenAtomic.Load() || o.lockedAtomic.Load() {
		return
	}
	x, y, now := float64(px), float64(py), float64(time.Now().UnixNano())/1e9
	if !isFiniteFloat(x) || !isFiniteFloat(y) {
		return
	}
	switch int(kind) {
	case 1:
		o.draggingBody = o.pickActorAtPoint(x, y)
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
		o.popupMenu(false)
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
	case act == "toggle_hide":
		v := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &v})
	case act == "toggle_lock":
		v := !st.ClickThroughLocked
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &v})
	case act == "unlock_click_through":
		unlock := false
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &unlock})
	case act == "reset_pos":
		o.ctrl.ResetCornerPosition()
	case act == "toggle_perch":
		v := !st.PerchOnWindows
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &v})
	case act == "toggle_roam":
		next := iff(st.Roam == "free", "off", "free")
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
	case act == "open_workshop":
		u := C.CString(fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort()))
		C.meowDarwinOpenURL(u)
		C.free(unsafe.Pointer(u))
	case act == "open_update":
		uStr := o.ctrl.SafeUpdateDownloadURL()
		if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			u := C.CString(uStr)
			C.meowDarwinOpenURL(u)
			C.free(unsafe.Pointer(u))
		}
	case act == "quit":
		o.ctrl.QuitApplication()
	case strings.HasPrefix(act, "cat:"):
		if parts := strings.SplitN(strings.TrimPrefix(act, "cat:"), "/", 2); len(parts) == 2 {
			p, v, show := parts[0], parts[1], false
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PackID: &p, VariantID: &v, PetHidden: &show})
		}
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
	o.lockedAtomic.Store(st.ClickThroughLocked)
	o.perchAtomic.Store(st.PerchOnWindows)

	atlas := o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	o.refreshTrayIconIfNeeded(snap, atlas)

	if o.isHidden {
		o.draggingBody = nil
		o.timerMs = 0
		C.meowDarwinSetTimerMs(0)
		var hiddenScene C.MeowSceneFrame
		hiddenScene.hidden = 1
		C.meowDarwinPresentScene(&hiddenScene, nil)
		return
	}

	o.ensureAtlasUploaded(atlas)
	if o.mainBody == nil || o.mainBody.Atlas != atlas || o.activePack != st.PackID || o.activeVar != st.VariantID {
		o.activePack, o.activeVar = st.PackID, st.VariantID
		if o.mainBody == nil {
			o.mainBody = NewCatActor("main", atlas, o.primaryWork.Left, o.primaryWork.Top, o.primaryWork.Right, o.primaryWork.Bottom, st.MainScale, o.primaryWork.Right-120, true)
		} else {
			o.mainBody.Atlas = atlas
			o.mainBody.SquashVel += 1.2
			o.mainBody.TriggerGesture(GesturePawWave)
			o.mainBody.MarkDirty()
		}
	}
	o.mainBody.Scale = st.MainScale
	o.mainBody.SetExternalStatus(snap.Status)

	o.pruneStaleAtlases()
	o.renderFrame()
	nowT := time.Now()
	nowSec := float64(nowT.UnixNano()) / 1e9
	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	highFreq := o.mainBody.IsHighFreqActive(nowSec) || o.hudTracker.IsAnimating(nowT)
	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq))
}

func (o *OverlayHost) onTick() {
	if o.isHidden || o.mainBody == nil {
		return
	}
	nowT := time.Now()
	dt, nowSec := nowT.Sub(o.lastTick).Seconds(), float64(nowT.UnixNano())/1e9
	o.lastTick = nowT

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
	}

	o.mainBody.Step(dt, nowSec, st.Roam, st.Temperament)
	hudAnim := o.hudTracker.IsAnimating(nowT)
	hudDue := o.hudTracker.PollDue(rs, nowT)
	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	highFreq := o.mainBody.IsHighFreqActive(nowSec) || hudAnim
	dirty := o.mainBody.IsVisuallyDirty()

	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq))
	if dirty || interactive || hudAnim || hudDue {
		o.renderFrame()
	}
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
	nowT := time.Now()
	nowSec := float64(nowT.UnixNano()) / 1e9
	rs := o.ctrl.RenderState()
	st := rs.Settings

	o.ensureAtlasUploaded(o.mainBody.Atlas)
	mp := o.mainBody.CurrentPoseMode(nowSec, st.Temperament, false)
	bl, bt, br, bb := o.mainBody.BoundsRect()

	o.hitMu.Lock()
	o.lastMainHit = actorHitEntry{
		atlas:      o.mainBody.Atlas,
		pose:       mp,
		hasBounds:  true,
		boundsRect: darwinRect{Left: bl, Top: bt, Right: br, Bottom: bb},
	}
	o.hitMu.Unlock()

	cMinX := math.Min(mp.DrawLeft-18, mp.ShadowX-mp.ShadowRX-10)
	cMaxX := math.Max(mp.DrawLeft+float64(mp.DrawW)+18, mp.ShadowX+mp.ShadowRX+10)
	cMinY := math.Min(mp.DrawTop-16, mp.ShadowY-mp.ShadowRY-10)
	cMaxY := math.Max(mp.DrawTop+float64(mp.DrawH)+16, mp.ShadowY+mp.ShadowRY+12)
	for _, p := range o.mainBody.Particles {
		cMinX, cMaxX = math.Min(cMinX, p.X-p.Size-4), math.Max(cMaxX, p.X+p.Size+4)
		cMinY, cMaxY = math.Min(cMinY, p.Y-p.Size-4), math.Max(cMaxY, p.Y+p.Size+4)
	}

	const (
		bufferPad  = 160.0
		safeMargin = 40.0
		minWinW    = 440
		minWinH    = 360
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
	pCount := 0
	for _, p := range o.mainBody.Particles {
		if pCount >= len(o.cPartBuf) {
			break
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

	var scene C.MeowSceneFrame
	scene.winX, scene.winY = C.int(o.winX), C.int(o.winY)
	scene.winW, scene.winH = C.int(o.canvasW), C.int(o.canvasH)
	scene.moveWindow = C.int(moveWindow)
	scene.hidden = 0
	if o.isLocked {
		scene.locked = 1
	}
	scene.mainActor = buildCActorLayerDesc(o.mainBody.Atlas, mp, wx, wy)
	scene.particleCount = C.int(pCount)
	var partsPtr *C.MeowParticleDesc
	if pCount > 0 {
		partsPtr = &o.cPartBuf[0]
	}
	C.meowDarwinPresentScene(&scene, partsPtr)
	o.presentHUD(rs, mp, bl, bt, br, bb, nowT)
}

func (o *OverlayHost) presentHUD(rs RenderSnapshot, mp PetPose, bl, bt, br, bb float64, nowT time.Time) {
	isDark := C.meowDarwinIsDarkMode() != 0
	vm, shouldChime, triggerEntrance := o.hudTracker.Eval(rs, nowT, "darwin", isDark)
	if shouldChime {
		if wav := AttentionChimeWAV(); len(wav) > 44 {
			C.meowDarwinPlayChime(unsafe.Pointer(&wav[0]), C.int(len(wav)))
		}
	}
	if !vm.Visible || vm.Mode == HUDModeNone {
		var hid C.MeowHUDState
		hid.hidden = 1
		C.meowDarwinPresentHUD(&hid)
		return
	}

	mon := getDarwinMonitorWork(mp.HeadX, mp.HeadTopY)
	cTitle := C.CString(vm.Title)
	cBody := C.CString(vm.Body)
	cHint := C.CString(vm.UnlockHint)
	cPill := C.CString(vm.PillText)
	cBub := C.CString(vm.BubbleText)
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cBody))
		C.free(unsafe.Pointer(cHint))
		C.free(unsafe.Pointer(cPill))
		C.free(unsafe.Pointer(cBub))
	}()

	var hud C.MeowHUDState
	hud.locked = C.int(iff(o.isLocked, 1, 0))
	hud.mode = C.int(vm.Mode)
	hud.isAttention = C.int(iff(vm.ShowAttention, 1, 0))
	hud.collapsedToPill = C.int(iff(vm.CollapsedToPill, 1, 0))
	hud.showCloseBtn = C.int(iff(vm.ShowCloseButton, 1, 0))
	hud.triggerEntrance = C.int(iff(triggerEntrance, 1, 0))
	hud.revision = C.uint64_t(vm.Revision)
	hud.headX, hud.headTopY = C.double(mp.HeadX), C.double(mp.HeadTopY)
	hud.catL, hud.catT, hud.catR, hud.catB = C.double(bl), C.double(bt), C.double(br), C.double(bb)
	hud.workL, hud.workT, hud.workR, hud.workB = C.double(mon.Left), C.double(mon.Top), C.double(mon.Right), C.double(mon.Bottom)
	hud.bgR, hud.bgG, hud.bgB = C.int(vm.Palette.Bg.R), C.int(vm.Palette.Bg.G), C.int(vm.Palette.Bg.B)
	hud.borderR, hud.borderG, hud.borderB = C.int(vm.Palette.Border.R), C.int(vm.Palette.Border.G), C.int(vm.Palette.Border.B)
	hud.dotR, hud.dotG, hud.dotB = C.int(vm.PillDot.R), C.int(vm.PillDot.G), C.int(vm.PillDot.B)
	hud.textR, hud.textG, hud.textB = C.int(vm.Palette.Text.R), C.int(vm.Palette.Text.G), C.int(vm.Palette.Text.B)
	hud.title, hud.body, hud.unlockHint = cTitle, cBody, cHint
	hud.pillText, hud.bubbleText = cPill, cBub
	C.meowDarwinPresentHUD(&hud)
}

func (o *OverlayHost) popupMenu(fromStatusItem bool) {
	snap := o.ctrl.StateSnapshot()
	items := BuildTrayMenuItems(snap)
	jb, _ := json.Marshal(items)
	cs := C.CString(string(jb))
	fromInt := iff(fromStatusItem, 1, 0)
	C.meowDarwinShowContextMenu(cs, C.int(fromInt))
	C.free(unsafe.Pointer(cs))
}
