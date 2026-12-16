//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework CoreGraphics -framework Carbon

#include "darwin_internal.h"
*/
import "C"

import (
	"math"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type darwinRect struct {
	Left, Top, Right, Bottom float64
}

type actorHitEntry struct {
	atlas      *SpriteAtlas
	pose       PetPose
	hasBounds  bool
	boundsRect darwinRect
}

type darwinWinState struct {
	winX, winY, winW, winH int
	hasFrame, wasHidden    bool
	lastSig                uint64
}

var (
	darwinHostMu sync.Mutex
	darwinHost   *OverlayHost
)

func boolToCInt(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func externalStatusForMember(m, prim *FleetMember, geekEnabled bool, status string) string {
	if m == prim && geekEnabled {
		return status
	}
	return "IDLE"
}

type OverlayHost struct {
	ctrl                *AppController
	fleet               *CatFleet
	displays            []DisplayRect
	displayFrames       map[string]darwinRect
	nextWinID           uint32
	keyToWin            map[string]uint32
	winToKey            map[uint32]string
	winStates           map[uint32]*darwinWinState
	lastDispSig         string
	lastReconciledScale float64
	lastReconciledCats  []ActiveCatPlacement
	lastAtlasByKey      map[string]*SpriteAtlas
	uploadedAtlases     map[uint64]bool
	trayAtlas           *SpriteAtlas
	trayTooltip         string
	trayHidden          bool
	traySynced          bool
	draggingWinID       uint32
	menuTargetWinID     uint32
	menuTargetKey       string
	lastTick            time.Time
	timerMs             int
	isHidden            bool
	isLocked            bool
	hudTracker          HUDTracker
	hitMu               sync.RWMutex
	hitTable            map[uint32]actorHitEntry
	topBarMu            sync.RWMutex
	cachedTopBars       map[string]ActiveWindowTopBar
	perchAtomic         atomic.Bool
	hiddenAtomic        atomic.Bool
	lockedAtomic        atomic.Bool
	stopCh              chan struct{}
	stopOnce            sync.Once
	pollOnce            sync.Once
	cFrameBuf           []C.MeowWindowFrame
	cPartBuf            []C.MeowParticleDesc
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:            ctrl,
		fleet:           NewCatFleet(),
		displayFrames:   make(map[string]darwinRect, 4),
		keyToWin:        make(map[string]uint32, 8),
		winToKey:        make(map[uint32]string, 8),
		winStates:       make(map[uint32]*darwinWinState, 8),
		lastAtlasByKey:  make(map[string]*SpriteAtlas, 8),
		uploadedAtlases: make(map[uint64]bool, 8),
		hitTable:        make(map[uint32]actorHitEntry, 8),
		cachedTopBars:   make(map[string]ActiveWindowTopBar, 4),
		cFrameBuf:       make([]C.MeowWindowFrame, 0, 8),
		cPartBuf:        make([]C.MeowParticleDesc, 0, 64),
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

func (o *OverlayHost) RequestSync() {
	C.meowDarwinRequestSync()
}

func (o *OverlayHost) RequestResetPosition() {
	C.meowDarwinRequestResetPos()
}

func (o *OverlayHost) toggleClickThroughLock() {
	if o == nil || o.ctrl == nil {
		return
	}
	st := o.ctrl.RenderState().Settings
	next := !st.ClickThroughLocked
	_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
	o.RequestSync()
}

func (o *OverlayHost) Stop() {
	o.stopOnce.Do(func() {
		close(o.stopCh)
		C.meowDarwinStop()
	})
}

func (o *OverlayHost) Run() error {
	darwinHostMu.Lock()
	darwinHost = o
	darwinHostMu.Unlock()
	defer func() {
		o.stopOnce.Do(func() {
			close(o.stopCh)
		})
		C.meowDarwinReleaseAllAtlases()
		clear(o.uploadedAtlases)
		darwinHostMu.Lock()
		if darwinHost == o {
			darwinHost = nil
		}
		darwinHostMu.Unlock()
	}()
	o.startBackgroundTopBarPoller()
	C.meowDarwinInitAndRun()
	return nil
}

func (o *OverlayHost) ensureTimer(ms int) {
	if !o.isHidden && o.timerMs != ms {
		o.timerMs = ms
		C.meowDarwinSetTimerMs(C.int(ms))
	}
}

func (o *OverlayHost) reconcileFleet(st PetSettings, status string, forceMoveAll bool) {
	uploadedAny := false
	loadAndUpload := func(packID, variantID string) *SpriteAtlas {
		a := o.ctrl.LoadAtlas(packID, variantID)
		if o.ensureAtlasUploaded(a) {
			uploadedAny = true
		}
		return a
	}
	o.fleet.Reconcile(st.ActiveCats, o.displays, st.MainScale, loadAndUpload)
	o.lastDispSig = displaysSignatureDarwin(o.displays)
	o.lastReconciledScale = st.MainScale
	o.lastReconciledCats = append(o.lastReconciledCats[:0], st.ActiveCats...)
	clear(o.lastAtlasByKey)

	activeKeys := make(map[string]bool, len(o.fleet.Members))
	prim := o.fleet.PrimaryMember()
	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		activeKeys[m.Key] = true
		o.lastAtlasByKey[m.Key] = m.Actor.Atlas
		wid, ok := o.keyToWin[m.Key]
		if !ok {
			o.nextWinID++
			if o.nextWinID == 0 {
				o.nextWinID = 1
			}
			wid = o.nextWinID
			o.keyToWin[m.Key] = wid
			o.winToKey[wid] = m.Key
			o.winStates[wid] = &darwinWinState{}
		} else if forceMoveAll {
			if ws := o.winStates[wid]; ws != nil {
				ws.hasFrame = false
			}
		}
		if o.ensureAtlasUploaded(m.Actor.Atlas) {
			uploadedAny = true
		}
		m.Actor.SetExternalStatus(externalStatusForMember(m, prim, st.GeekCompanionEnabled, status))
	}
	for key, wid := range o.keyToWin {
		if activeKeys[key] {
			continue
		}
		if o.draggingWinID == wid {
			o.draggingWinID = 0
		}
		if o.menuTargetWinID == wid {
			o.menuTargetWinID = 0
			o.menuTargetKey = ""
		}
		delete(o.keyToWin, key)
		delete(o.winToKey, wid)
		delete(o.winStates, wid)
		o.hitMu.Lock()
		delete(o.hitTable, wid)
		o.hitMu.Unlock()
		C.meowDarwinDestroyWindow(C.uint32_t(wid))
	}
	o.pruneStaleAtlases()
	if uploadedAny {
		debug.FreeOSMemory()
	}
}

func (o *OverlayHost) syncFromController(forceMoveAll bool) {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	o.isHidden = st.PetHidden
	o.isLocked = st.ClickThroughLocked
	o.hiddenAtomic.Store(st.PetHidden)
	o.lockedAtomic.Store(st.ClickThroughLocked)
	o.perchAtomic.Store(st.PerchOnWindows)

	if o.fleetNeedsReconcile(st, displaysSignatureDarwin(o.displays), forceMoveAll) {
		o.reconcileFleet(st, snap.Status, forceMoveAll)
	} else {
		prim := o.fleet.PrimaryMember()
		for _, m := range o.fleet.Members {
			if m != nil && m.Actor != nil {
				m.Actor.Scale = st.MainScale
				m.Actor.SetExternalStatus(externalStatusForMember(m, prim, st.GeekCompanionEnabled, snap.Status))
			}
		}
	}

	var trayAtlas *SpriteAtlas
	if prim := o.fleet.PrimaryMember(); prim != nil && prim.Actor != nil {
		trayAtlas = prim.Actor.Atlas
	}
	if trayAtlas == nil {
		trayAtlas = o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	}
	o.refreshTrayIconIfNeeded(snap, trayAtlas)

	if o.isHidden {
		o.draggingWinID = 0
		o.timerMs = 0
		C.meowDarwinSetTimerMs(0)
		for _, ws := range o.winStates {
			ws.wasHidden = true
		}
		C.meowDarwinPresentFleet(nil, 0, nil, 0, 1, boolToCInt(o.isLocked))
		return
	}
	o.renderFleet(true)
	nowT := time.Now()
	interactive, highFreq, _ := o.fleetMotionFlags(float64(nowT.UnixNano()) / 1e9)
	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq || o.hudTracker.IsAnimating(nowT)))
}

func (o *OverlayHost) fleetMotionFlags(nowSec float64) (interactive, highFreq, dirty bool) {
	interactive = o.draggingWinID != 0
	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		interactive = interactive || m.Actor.IsInteractiveMotion()
		highFreq = highFreq || m.Actor.IsHighFreqActive(nowSec)
		dirty = dirty || m.Actor.IsVisuallyDirty()
	}
	return interactive, highFreq, dirty
}

func (o *OverlayHost) onTick() {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	dt := nowT.Sub(o.lastTick).Seconds()
	nowSec := float64(nowT.UnixNano()) / 1e9
	o.lastTick = nowT

	rs := o.ctrl.RenderState()
	st := rs.Settings
	o.perchAtomic.Store(st.PerchOnWindows)
	o.fleet.DistributeWindowPerch(o.snapshotTopBars(), st.PerchOnWindows)

	var cx, cy C.double
	hasCur := C.meowDarwinGetCursorPos(&cx, &cy) != 0
	prim := o.fleet.PrimaryMember()
	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		m.Actor.SetExternalStatus(externalStatusForMember(m, prim, st.GeekCompanionEnabled, rs.Status))
		if hasCur {
			m.Actor.UpdateCursor(float64(cx), float64(cy), nowSec)
		}
		m.Actor.Step(dt, nowSec, st.Roam, st.Temperament)
	}
	o.fleet.ApplySteadyAntiOverlap(nowSec)

	if placements, ok := o.fleet.FlushDuePlacements(nowT); ok {
		_ = o.ctrl.SavePlacementsSilently(placements)
		o.lastReconciledCats = append(o.lastReconciledCats[:0], placements...)
	}
	hudAnim := o.hudTracker.IsAnimating(nowT)
	hudDue := o.hudTracker.PollDue(rs, nowT)
	interactive, highFreq, dirty := o.fleetMotionFlags(nowSec)
	o.ensureTimer(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq || hudAnim))
	if dirty || interactive || hudAnim || hudDue {
		o.renderFleet(hudDue)
	}
}

func (o *OverlayHost) renderFleet(forceAll bool) {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	nowSec := float64(nowT.UnixNano()) / 1e9
	rs := o.ctrl.RenderState()
	st := rs.Settings

	o.cFrameBuf = o.cFrameBuf[:0]
	o.cPartBuf = o.cPartBuf[:0]
	nextHits := make(map[uint32]actorHitEntry, len(o.fleet.Members))
	prim := o.fleet.PrimaryMember()
	var primPose PetPose
	var primBL, primBT, primBR, primBB float64
	hasPrim := false

	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		wid := o.keyToWin[m.Key]
		if wid == 0 {
			continue
		}
		ws := o.winStates[wid]
		if ws == nil {
			ws = &darwinWinState{}
			o.winStates[wid] = ws
		}
		o.ensureAtlasUploaded(m.Actor.Atlas)
		actorDirty := m.Actor.IsVisuallyDirty()
		pose := m.Actor.CurrentPoseMode(nowSec, st.Temperament, false)
		bl, bt, br, bb := m.Actor.BoundsRect()
		nextHits[wid] = actorHitEntry{
			atlas:      m.Actor.Atlas,
			pose:       pose,
			hasBounds:  true,
			boundsRect: darwinRect{Left: bl, Top: bt, Right: br, Bottom: bb},
		}
		if m == prim {
			primPose = pose
			primBL, primBT, primBR, primBB = bl, bt, br, bb
			hasPrim = true
		}
		o.appendCatWindowFrame(wid, ws, m.Actor, pose, actorDirty, forceAll)
	}

	o.hitMu.Lock()
	o.hitTable = nextHits
	o.hitMu.Unlock()

	var fPtr *C.MeowWindowFrame
	if len(o.cFrameBuf) > 0 {
		fPtr = &o.cFrameBuf[0]
	}
	var pPtr *C.MeowParticleDesc
	if len(o.cPartBuf) > 0 {
		pPtr = &o.cPartBuf[0]
	}
	C.meowDarwinPresentFleet(fPtr, C.int(len(o.cFrameBuf)), pPtr, C.int(len(o.cPartBuf)), 0, boolToCInt(o.isLocked))
	if hasPrim {
		o.presentHUD(rs, prim, primPose, primBL, primBT, primBR, primBB, nowT)
	}
}

func (o *OverlayHost) appendCatWindowFrame(wid uint32, ws *darwinWinState, actor *CatActor, pose PetPose, actorDirty, forceAll bool) {
	sig := poseRenderSignature(actor.Atlas, pose, len(actor.Particles))
	if !forceAll && !actorDirty && len(actor.Particles) == 0 && ws.hasFrame && !ws.wasHidden && ws.lastSig == sig {
		o.cFrameBuf = append(o.cFrameBuf, C.MeowWindowFrame{
			winID: C.uint32_t(wid),
			winX:  C.int(ws.winX),
			winY:  C.int(ws.winY),
			winW:  C.int(ws.winW),
			winH:  C.int(ws.winH),
		})
		return
	}
	moveWin := updateDarwinWindowBounds(ws, pose, actor.Particles)
	ws.wasHidden = false
	ws.lastSig = sig

	wx, wy := float64(ws.winX), float64(ws.winY)
	pOff := len(o.cPartBuf)
	pCnt := 0
	for _, p := range actor.Particles {
		if pCnt >= C.MEOW_MAX_PARTICLES {
			break
		}
		alpha := clampFloat(1.0-p.Age/math.Max(0.01, p.Life), 0, 1) * 0.94
		o.cPartBuf = append(o.cPartBuf, C.MeowParticleDesc{
			kind:  C.int(p.Kind),
			cx:    C.float(p.X - wx),
			cy:    C.float(p.Y - wy),
			size:  C.float(math.Max(5.0, p.Size)),
			alpha: C.float(alpha),
		})
		pCnt++
	}
	o.cFrameBuf = append(o.cFrameBuf, C.MeowWindowFrame{
		winID:          C.uint32_t(wid),
		winX:           C.int(ws.winX),
		winY:           C.int(ws.winY),
		winW:           C.int(ws.winW),
		winH:           C.int(ws.winH),
		moveWindow:     C.int(moveWin),
		redraw:         1,
		actor:          buildCActorLayerDesc(actor.Atlas, pose, wx, wy),
		particleOffset: C.int(pOff),
		particleCount:  C.int(pCnt),
	})
}

//export goDarwinHitTestWindows
func goDarwinHitTestWindows(winIDs *C.MeowConstU32, count C.int, px, py C.double, outHitParts *C.int) {
	n := int(count)
	if n <= 0 || winIDs == nil || outHitParts == nil {
		return
	}
	cOut := unsafe.Slice(outHitParts, n)
	for i := 0; i < n; i++ {
		cOut[i] = 0
	}
	o := currentDarwinHost()
	if o == nil || o.hiddenAtomic.Load() || o.lockedAtomic.Load() {
		return
	}
	x, y := float64(px), float64(py)
	if !isFiniteFloat(x) || !isFiniteFloat(y) {
		return
	}
	cIDs := unsafe.Slice((*uint32)(unsafe.Pointer(winIDs)), n)
	o.hitMu.RLock()
	for i := 0; i < n; i++ {
		if ent, ok := o.hitTable[cIDs[i]]; ok {
			rc := ent.boundsRect
			if hitTestPoseOpaqueWithFallback(ent.atlas, ent.pose, ent.hasBounds, rc.Left, rc.Top, rc.Right, rc.Bottom, x, y) {
				cOut[i] = C.MEOW_HIT_BODY
			}
		}
	}
	o.hitMu.RUnlock()
}

//export goDarwinOnReady
func goDarwinOnReady() {
	if o := currentDarwinHost(); o != nil {
		o.startBackgroundTopBarPoller()
		o.refreshScreens()
		o.syncFromController(true)
	}
}

//export goDarwinOnSync
func goDarwinOnSync() {
	if o := currentDarwinHost(); o != nil {
		o.refreshScreens()
		o.syncFromController(false)
	}
}

//export goDarwinOnScreenChanged
func goDarwinOnScreenChanged() {
	if o := currentDarwinHost(); o != nil {
		o.refreshScreens()
		o.syncFromController(true)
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
	if o := currentDarwinHost(); o != nil {
		o.resetAllToCorners()
	}
}

//export goDarwinOnToggleClickThrough
func goDarwinOnToggleClickThrough() {
	if o := currentDarwinHost(); o != nil {
		o.toggleClickThroughLock()
	}
}

//export goDarwinPointerEvent
func goDarwinPointerEvent(winID C.uint32_t, kind C.int, px, py C.double) {
	if o := currentDarwinHost(); o != nil {
		o.handlePointerEvent(uint32(winID), int(kind), float64(px), float64(py), time.Now())
	}
}

//export goDarwinPlaceHUD
func goDarwinPlaceHUD(
	headX, headTopY, catL, catT, catR, catB, workL, workT, workR, workB, w, h C.double,
	isAttention C.int, outX, outY, outTailX *C.double, outShowTail *C.int,
) {
	p := ComputeHUDPlacement(HUDPlacementInput{
		HeadX:       float64(headX),
		HeadTopY:    float64(headTopY),
		CatLeft:     float64(catL),
		CatTop:      float64(catT),
		CatRight:    float64(catR),
		CatBottom:   float64(catB),
		WorkLeft:    float64(workL),
		WorkTop:     float64(workT),
		WorkRight:   float64(workR),
		WorkBottom:  float64(workB),
		Width:       float64(w),
		Height:      float64(h),
		IsAttention: isAttention != 0,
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
		*outShowTail = boolToCInt(p.ShowTail)
	}
}

//export goDarwinHUDAction
func goDarwinHUDAction(action C.int, revision C.uint64_t) {
	o := currentDarwinHost()
	if o == nil {
		return
	}
	act := int(action)
	rev := uint64(revision)
	if act == int(C.MEOW_HUD_ACTION_DISMISS) {
		go o.ctrl.DismissCompanionAttention(rev)
	} else if act == int(C.MEOW_HUD_ACTION_ACTIVATE) {
		go o.activateHostOrFallback(rev)
	}
}

//export goDarwinMenuAction
func goDarwinMenuAction(action *C.char) {
	if o := currentDarwinHost(); o != nil && action != nil {
		o.executeMenuAction(C.GoString(action))
	}
}
