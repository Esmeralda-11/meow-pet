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

type darwinRect struct{ Left, Top, Right, Bottom float64 }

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

type OverlayHost struct {
	ctrl *AppController
	StageDirector
	displays                       []DisplayRect
	displayFrames                  map[string]darwinRect
	nextWinID                      uint32
	keyToWin                       map[string]uint32
	winToKey                       map[uint32]string
	winStates                      map[uint32]*darwinWinState
	uploadedAtlases                map[uint64]bool
	trayAtlas                      *SpriteAtlas
	trayTooltip                    string
	trayHidden, traySynced         bool
	draggingWinID, menuTargetWinID uint32
	menuTargetKey                  string
	lastTick                       time.Time
	timerMs                        int
	isHidden, isLocked             bool
	hitMu, topBarMu                sync.RWMutex
	hitTable                       map[uint32]actorHitEntry
	cachedTopBars                  map[string]ActiveWindowTopBar
	perchAtomic, hiddenAtomic      atomic.Bool
	lockedAtomic                   atomic.Bool
	stopCh                         chan struct{}
	stopOnce, pollOnce             sync.Once
	cFrameBuf                      []C.MeowWindowFrame
	cPartBuf                       []C.MeowParticleDesc
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	var saveFn func([]ActiveCatPlacement) error
	if ctrl != nil {
		saveFn = ctrl.SavePlacementsSilently
	}
	o := &OverlayHost{
		ctrl:            ctrl,
		StageDirector:   newStageDirector(saveFn),
		displayFrames:   make(map[string]darwinRect, 4),
		keyToWin:        make(map[string]uint32, 8),
		winToKey:        make(map[uint32]string, 8),
		winStates:       make(map[uint32]*darwinWinState, 8),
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

func (o *OverlayHost) RequestSync()          { C.meowDarwinRequestSync() }
func (o *OverlayHost) RequestResetPosition() { C.meowDarwinRequestResetPos() }

func (o *OverlayHost) toggleClickThroughLock() {
	if o != nil && o.ctrl != nil {
		next := !o.ctrl.RenderState().Settings.ClickThroughLocked
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
		o.RequestSync()
	}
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
		o.stopOnce.Do(func() { close(o.stopCh) })
		o.FlushPendingPlacementsImmediate()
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

func (o *OverlayHost) fleetNeedsReconcile(st PetSettings, dispSig string, force bool) bool {
	return o.NeedsReconcile(st, dispSig, force, func(packID, variantID string, prev *SpriteAtlas) bool {
		return o.ctrl == nil || o.ctrl.LoadAtlas(packID, variantID) == prev
	})
}

func (o *OverlayHost) reconcileFleet(st PetSettings, status string, forceMoveAll bool) {
	uploadedAny := false
	loadAndUpload := func(packID, variantID string) *SpriteAtlas {
		if o.ctrl == nil {
			return nil
		}
		a := o.ctrl.LoadAtlas(packID, variantID)
		uploadedAny = o.ensureAtlasUploaded(a) || uploadedAny
		return a
	}
	o.ReconcileFleet(st, o.displays, displaysSignatureDarwin(o.displays), status, loadAndUpload)

	activeKeys := make(map[string]bool, len(o.fleet.Members))
	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		activeKeys[m.Key] = true
		if wid, ok := o.keyToWin[m.Key]; !ok {
			if o.nextWinID++; o.nextWinID == 0 {
				o.nextWinID = 1
			}
			o.keyToWin[m.Key], o.winToKey[o.nextWinID], o.winStates[o.nextWinID] = o.nextWinID, m.Key, &darwinWinState{}
		} else if forceMoveAll && o.winStates[wid] != nil {
			o.winStates[wid].hasFrame = false
		}
		uploadedAny = o.ensureAtlasUploaded(m.Actor.Atlas) || uploadedAny
	}
	for key, wid := range o.keyToWin {
		if !activeKeys[key] {
			if o.draggingWinID == wid {
				o.draggingWinID = 0
			}
			if o.menuTargetWinID == wid {
				o.menuTargetWinID, o.menuTargetKey = 0, ""
			}
			delete(o.keyToWin, key)
			delete(o.winToKey, wid)
			delete(o.winStates, wid)
			o.hitMu.Lock()
			delete(o.hitTable, wid)
			o.hitMu.Unlock()
			C.meowDarwinDestroyWindow(C.uint32_t(wid))
		}
	}
	o.pruneStaleAtlases()
	if uploadedAny {
		debug.FreeOSMemory()
	}
}

func (o *OverlayHost) syncFromController(forceMoveAll bool) {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	st.ActiveCats = o.ApplyPendingPlacementOverlay(st.ActiveCats)
	o.isHidden, o.isLocked = st.PetHidden, st.ClickThroughLocked
	o.hiddenAtomic.Store(st.PetHidden)
	o.lockedAtomic.Store(st.ClickThroughLocked)
	o.perchAtomic.Store(st.PerchOnWindows)
	if o.draggingWinID != 0 && (o.isHidden || o.isLocked) {
		o.abortActiveDrag(time.Now(), o.isHidden)
	}

	if o.fleetNeedsReconcile(st, displaysSignatureDarwin(o.displays), forceMoveAll) {
		o.reconcileFleet(st, snap.Status, forceMoveAll)
	} else {
		o.SyncMemberStatusAndScale(st, snap.Status)
	}
	o.refreshTrayIconIfNeeded(snap, o.ResolveTrayAtlas(snap, o.ctrl.LoadAtlas))
	if o.isHidden {
		o.draggingWinID, o.timerMs = 0, 0
		C.meowDarwinSetTimerMs(0)
		for _, ws := range o.winStates {
			ws.wasHidden = true
		}
		C.meowDarwinPresentFleet(nil, 0, nil, 0, 1, boolToCInt(o.isLocked))
		return
	}
	o.renderFleet(true)
	o.ensureTimer(o.FrameIntervalNow(st.PowerSaverFps, time.Now(), o.draggingWinID != 0))
}

func (o *OverlayHost) onTick() {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	dt, nowSec := nowT.Sub(o.lastTick).Seconds(), float64(nowT.UnixNano())/1e9
	o.lastTick = nowT

	rs := o.ctrl.RenderState()
	o.perchAtomic.Store(rs.Settings.PerchOnWindows)

	var cx, cy C.double
	hasCur := C.meowDarwinGetCursorPos(&cx, &cy) != 0
	o.StepFleet(dt, nowSec, o.snapshotTopBars(), rs, func(_ *FleetMember) (float64, float64, bool) {
		return float64(cx), float64(cy), hasCur
	})
	if placements, ok := o.fleet.FlushDuePlacements(nowT); ok {
		o.EnqueuePlacementSave(placements)
	}
	iv, shouldRender, hudDue := o.EvalTickCadence(rs, nowT, o.draggingWinID != 0)
	o.ensureTimer(iv)
	if shouldRender {
		o.renderFleet(hudDue)
	}
}

func (o *OverlayHost) renderFleet(forceAll bool) {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	nowSec, rs := float64(nowT.UnixNano())/1e9, o.ctrl.RenderState()
	o.cFrameBuf, o.cPartBuf = o.cFrameBuf[:0], o.cPartBuf[:0]
	nextHits := make(map[uint32]actorHitEntry, len(o.fleet.Members))
	prim, hasPrim := o.fleet.PrimaryMember(), false
	var primPose PetPose
	var primBL, primBT, primBR, primBB float64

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
		pose := m.Actor.CurrentPoseMode(nowSec, rs.Settings.Temperament, false)
		bl, bt, br, bb := m.Actor.BoundsRect()
		nextHits[wid] = actorHitEntry{
			atlas: m.Actor.Atlas, pose: pose, hasBounds: true,
			boundsRect: darwinRect{Left: bl, Top: bt, Right: br, Bottom: bb},
		}
		if m == prim {
			primPose, primBL, primBT, primBR, primBB, hasPrim = pose, bl, bt, br, bb, true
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
			winID: C.uint32_t(wid), winX: C.int(ws.winX), winY: C.int(ws.winY), winW: C.int(ws.winW), winH: C.int(ws.winH),
		})
		return
	}
	moveWin := updateDarwinWindowBounds(ws, pose, actor.Particles)
	ws.wasHidden, ws.lastSig = false, sig

	wx, wy := float64(ws.winX), float64(ws.winY)
	pOff, pCnt := len(o.cPartBuf), 0
	for _, p := range actor.Particles {
		if pCnt >= C.MEOW_MAX_PARTICLES {
			break
		}
		o.cPartBuf = append(o.cPartBuf, C.MeowParticleDesc{
			kind: C.int(p.Kind), cx: C.float(p.X - wx), cy: C.float(p.Y - wy),
			size:  C.float(math.Max(5.0, p.Size)),
			alpha: C.float(clampFloat(1.0-p.Age/math.Max(0.01, p.Life), 0, 1) * 0.94),
		})
		pCnt++
	}
	o.cFrameBuf = append(o.cFrameBuf, C.MeowWindowFrame{
		winID: C.uint32_t(wid), winX: C.int(ws.winX), winY: C.int(ws.winY), winW: C.int(ws.winW), winH: C.int(ws.winH),
		moveWindow: C.int(moveWin), redraw: 1, actor: buildCActorLayerDesc(actor.Atlas, pose, wx, wy),
		particleOffset: C.int(pOff), particleCount: C.int(pCnt),
	})
}

//export goDarwinHitTestWindows
func goDarwinHitTestWindows(winIDs *C.MeowConstU32, count C.int, px, py C.double, outHitParts *C.int) {
	n := int(count)
	if n <= 0 || winIDs == nil || outHitParts == nil {
		return
	}
	cOut, cIDs := unsafe.Slice(outHitParts, n), unsafe.Slice((*uint32)(unsafe.Pointer(winIDs)), n)
	var tmp [64]int
	out := tmp[:min(n, len(tmp))]
	if n > len(tmp) {
		out = make([]int, n)
	}
	if o := currentDarwinHost(); o != nil {
		o.hitTestWindowsBatch(cIDs, float64(px), float64(py), out)
	}
	for i := 0; i < n; i++ {
		cOut[i] = C.int(out[i])
	}
}

func withDarwinHost(fn func(*OverlayHost)) {
	if o := currentDarwinHost(); o != nil {
		fn(o)
	}
}

//export goDarwinOnReady
func goDarwinOnReady() {
	withDarwinHost(func(o *OverlayHost) { o.startBackgroundTopBarPoller(); o.refreshScreens(); o.syncFromController(true) })
}

//export goDarwinOnSync
func goDarwinOnSync() {
	withDarwinHost(func(o *OverlayHost) { o.refreshScreens(); o.syncFromController(false) })
}

//export goDarwinOnScreenChanged
func goDarwinOnScreenChanged() {
	withDarwinHost(func(o *OverlayHost) { o.refreshScreens(); o.syncFromController(true) })
}

//export goDarwinOnTick
func goDarwinOnTick() { withDarwinHost(func(o *OverlayHost) { o.onTick() }) }

//export goDarwinOnResetPos
func goDarwinOnResetPos() { withDarwinHost(func(o *OverlayHost) { o.resetAllToCorners() }) }

//export goDarwinOnToggleClickThrough
func goDarwinOnToggleClickThrough() {
	withDarwinHost(func(o *OverlayHost) { o.toggleClickThroughLock() })
}

//export goDarwinPointerEvent
func goDarwinPointerEvent(winID C.uint32_t, kind C.int, px, py C.double) {
	withDarwinHost(func(o *OverlayHost) {
		o.handlePointerEvent(uint32(winID), int(kind), float64(px), float64(py), time.Now())
	})
}

//export goDarwinPlaceHUD
func goDarwinPlaceHUD(
	headX, headTopY, catL, catT, catR, catB, workL, workT, workR, workB, w, h C.double,
	isAttention C.int, outX, outY, outTailX *C.double, outShowTail *C.int,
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
		*outShowTail = boolToCInt(p.ShowTail)
	}
}

//export goDarwinHUDAction
func goDarwinHUDAction(action C.int, revision C.uint64_t) {
	if o := currentDarwinHost(); o != nil {
		if int(action) == int(C.MEOW_HUD_ACTION_DISMISS) {
			go o.ctrl.DismissCompanionAttention(uint64(revision))
		} else if int(action) == int(C.MEOW_HUD_ACTION_ACTIVATE) {
			go o.activateHostOrFallback(uint64(revision))
		}
	}
}

//export goDarwinMenuAction
func goDarwinMenuAction(action *C.char) {
	if o := currentDarwinHost(); o != nil && action != nil {
		o.executeMenuAction(C.GoString(action))
	}
}
