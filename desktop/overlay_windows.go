//go:build windows

package main

import (
	"fmt"
	"maps"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	activeOverlayMu     sync.Mutex
	activeOverlay       *OverlayHost
	ctrlWndClassOnce    sync.Once
	ctrlWndProcCallback uintptr
)

type OverlayHost struct {
	ctrl           *AppController
	ctrlHwnd       uintptr
	ctrlHwndAtomic atomic.Uintptr
	hInst          uintptr
	StageDirector
	pool                    *winCatPool
	hudWin                  *winHUDWindow
	wmTaskbarCreated        uint32
	classIcon, trayIcon     uintptr
	classIconOwned          bool
	trayIconOwned           bool
	trayAtlas               *SpriteAtlas
	trayIconSize            int
	trayAdded               bool
	trayClickTimerActive    bool
	pendingTrayClickPt      winPoint
	trayDblClickIgnoreUntil float64
	menuTargetKey           string
	hotKeyRegistered        bool

	virtualRect winRect
	textBuf     *dibSurface
	hudDPI      float64

	monMu    sync.RWMutex
	monitors []winMonitor

	lastTick             time.Time
	timerMs              uint32
	isHidden, isLocked   bool
	temperament          string
	stopped              atomic.Bool
	themeCheckedAt       float64
	isDarkTheme          bool
	topBarMu             sync.RWMutex
	topBarByDisplay      map[string]ActiveWindowTopBar
	lastPerchedByDisplay map[string]uintptr
	perchAtomic          atomic.Bool
	hiddenAtomic         atomic.Bool
	stopCh               chan struct{}
	stopOnce             sync.Once
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	var saveFn func([]ActiveCatPlacement) error
	if ctrl != nil {
		saveFn = ctrl.SavePlacementsSilently
	}
	o := &OverlayHost{
		ctrl:                 ctrl,
		StageDirector:        newStageDirector(saveFn),
		hudDPI:               1.0,
		temperament:          "daily",
		lastTick:             time.Now(),
		topBarByDisplay:      make(map[string]ActiveWindowTopBar),
		lastPerchedByDisplay: make(map[string]uintptr),
		stopCh:               make(chan struct{}),
	}
	o.pool = newWinCatPool(o)
	o.perchAtomic.Store(true)
	return o
}

func (o *OverlayHost) getMonitorsSnapshot() []winMonitor {
	o.monMu.RLock()
	defer o.monMu.RUnlock()
	return append([]winMonitor(nil), o.monitors...)
}

func (o *OverlayHost) monitorForDisplayID(id string) winMonitor {
	mons := o.getMonitorsSnapshot()
	if m, ok := findMonitorByID(mons, id); ok {
		return m
	}
	return primaryWinMonitor(mons)
}

func (o *OverlayHost) displayRects() []DisplayRect {
	return monitorsToDisplayRects(o.getMonitorsSnapshot())
}

func (o *OverlayHost) refreshMonitorsAndRescale() string {
	mons := enumerateWinMonitors()
	o.virtualRect = getVirtualScreenRect()
	o.monMu.Lock()
	o.monitors = mons
	o.monMu.Unlock()
	if o.pool != nil {
		for _, w := range o.pool.byKey {
			if w != nil && w != o.pool.dragging && w.member != nil && w.member.Actor != nil {
				if nm, ok := findMonitorByID(mons, w.dispID); ok {
					if math.Abs(nm.DPIScale-w.dpi) > 1e-4 {
						rescaleActorForDPIChange(w.member.Actor, w.dpi, nm.DPIScale)
					}
					w.dpi = sanitizeDPIScale(nm.DPIScale)
				}
			}
		}
	}
	return monitorsSignature(mons)
}

func (o *OverlayHost) loadCatAtlas(packID, variantID string) *SpriteAtlas {
	if o == nil || o.ctrl == nil {
		return nil
	}
	atlas := o.ctrl.LoadAtlas(packID, variantID)
	if atlas != nil {
		atlas.BuildHitMask()
	}
	return atlas
}

func (o *OverlayHost) loadAppIconWithOwnership(size int) (uintptr, bool) {
	if size <= 0 {
		size = 32
	}
	if pngBytes, ok := readEmbeddedFile("brand/app-icon.png"); ok {
		if ic := createIconFromPNGBytes(pngBytes, size); ic != 0 {
			return ic, true
		}
	}
	if ic, _, _ := procLoadIconW.Call(o.hInst, 1); ic != 0 {
		return ic, false
	}
	ic, _, _ := procLoadIconW.Call(0, 32512)
	return ic, false
}

func (o *OverlayHost) pollActiveWindowLoop() {
	selfPID := uint32(os.Getpid())
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-o.stopCh:
			return
		case <-tk.C:
			if o.stopped.Load() || o.hiddenAtomic.Load() || !o.perchAtomic.Load() {
				o.topBarMu.Lock()
				clear(o.topBarByDisplay)
				clear(o.lastPerchedByDisplay)
				o.topBarMu.Unlock()
				continue
			}
			mons := o.getMonitorsSnapshot()
			if len(mons) == 0 {
				continue
			}
			fg, _, _ := procGetForegroundWindow.Call()
			transient := fg == 0 || fg == o.ctrlHwndAtomic.Load() || isOwnProcessWindow(fg, selfPID)
			if !transient {
				exStyle, _, _ := procGetWindowLongPtrW.Call(fg, gwlExStyle)
				transient = (exStyle&wsExToolWindow) != 0 || isExcludedPerchWindowClass(getWindowClassName(fg))
			}
			o.topBarMu.RLock()
			prevCopy := maps.Clone(o.lastPerchedByDisplay)
			o.topBarMu.RUnlock()

			ownerFn := func(h uintptr, ms []winMonitor) (winMonitor, winRect, bool) {
				if h != 0 && !isOwnProcessWindow(h, selfPID) {
					if rc, ok := getVisibleWindowFrameRect(h); ok {
						return findMonitorForPhysPoint(ms, (rc.Left+rc.Right)/2, rc.Top), rc, true
					}
				}
				return winMonitor{}, winRect{}, false
			}
			nextBars, nextHwnds := reconcileTopBarsByDisplay(mons, prevCopy, fg, transient, ownerFn, inspectPerchWindowOnMonitor)
			o.topBarMu.Lock()
			o.topBarByDisplay, o.lastPerchedByDisplay = nextBars, nextHwnds
			o.topBarMu.Unlock()
		}
	}
}

func (o *OverlayHost) snapshotTopBars() map[string]ActiveWindowTopBar {
	o.topBarMu.RLock()
	defer o.topBarMu.RUnlock()
	if len(o.topBarByDisplay) == 0 {
		return nil
	}
	return maps.Clone(o.topBarByDisplay)
}

func (o *OverlayHost) topBarForDisplay(dispID string) ActiveWindowTopBar {
	return resolveDisplayTopBar(o.snapshotTopBars(), dispID, primaryWinMonitor(o.getMonitorsSnapshot()).ID)
}

func applyWinManualDropTopBar(actor *CatActor, perchAllowed bool, bar ActiveWindowTopBar) {
	if actor != nil && perchAllowed {
		actor.SetActiveWindowTopBar(bar, bar.Valid)
	}
}

func (o *OverlayHost) onHUDAction(action int, rev uint64) {
	if o != nil {
		o.HandleHUDAction(o.ctrl, action, rev, func(t HostActivationTargets) bool {
			return activateWindowsHostWindow(t.TargetPID, t.WindowsExes)
		}, o.RequestSync)
	}
}

func (o *OverlayHost) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	enableWindowsHiDPI()

	activeOverlayMu.Lock()
	activeOverlay = o
	activeOverlayMu.Unlock()
	defer func() {
		activeOverlayMu.Lock()
		if activeOverlay == o {
			activeOverlay = nil
		}
		activeOverlayMu.Unlock()
	}()

	o.hInst, _, _ = procGetModuleHandleW.Call(0)
	o.classIcon, o.classIconOwned = o.loadAppIconWithOwnership(32)
	if procRegisterWindowMessageW.Find() == nil {
		tbMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		msgID, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsgName)))
		runtime.KeepAlive(tbMsgName)
		o.wmTaskbarCreated = uint32(msgID)
	}

	ctrlHwnd, err := createOverlayPopupWindow(
		&ctrlWndClassOnce, &ctrlWndProcCallback, ctrlWndProc, o.hInst, o.classIcon,
		false, "MeowPetControlHostClass", "MeowPetControlHost", uintptr(wsExToolWindow|wsExNoActivate), 0, 0,
	)
	if ctrlHwnd == 0 {
		return fmt.Errorf("创建常驻控制宿主窗口失败: %v", err)
	}
	o.ctrlHwnd = ctrlHwnd
	o.ctrlHwndAtomic.Store(ctrlHwnd)
	o.hudWin = newWinHUDWindow(o)
	o.lastDispSig = o.refreshMonitorsAndRescale()
	go o.pollActiveWindowLoop()

	hkRet, _, hkErr := procRegisterHotKey.Call(o.ctrlHwnd, hotKeyID, modAlt|modShift|modNoRepeat, vkW)
	if o.hotKeyRegistered = hkRet != 0; !o.hotKeyRegistered {
		fmt.Fprintf(os.Stderr, "MeowPet: 注册全局穿透锁定热键 Alt+Shift+W 失败: %v\n", hkErr)
	}
	o.syncFromController()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		runtime.KeepAlive(&msg)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		runtime.KeepAlive(&msg)
	}
	o.cleanup()
	return nil
}

func (o *OverlayHost) closeStopCh() { o.stopOnce.Do(func() { close(o.stopCh) }) }

func (o *OverlayHost) releaseCtrlWindow(destroyHwnd bool) {
	if o.ctrlHwnd == 0 {
		return
	}
	procKillTimer.Call(o.ctrlHwnd, timerTickID)
	o.timerMs = 0
	o.killTrayClickTimer()
	if o.hotKeyRegistered {
		procUnregisterHotKey.Call(o.ctrlHwnd, hotKeyID)
		o.hotKeyRegistered = false
	}
	o.removeTrayIcon()
	hwnd := o.ctrlHwnd
	o.ctrlHwnd = 0
	o.ctrlHwndAtomic.Store(0)
	if destroyHwnd {
		procDestroyWindow.Call(hwnd)
	}
}

func (o *OverlayHost) cleanup() {
	o.stopped.Store(true)
	o.closeStopCh()
	o.FlushPendingPlacementsImmediate()
	if o.hudWin != nil {
		o.hudWin.destroy()
		o.hudWin = nil
	}
	if o.pool != nil {
		o.pool.destroyAll()
	}
	o.releaseCtrlWindow(true)
	if o.textBuf != nil {
		o.textBuf.destroy()
		o.textBuf = nil
	}
	o.replaceTrayIconHandle(0, false)
	if o.classIcon != 0 {
		if o.classIconOwned {
			procDestroyIcon.Call(o.classIcon)
		}
		o.classIcon, o.classIconOwned = 0, false
	}
}

func (o *OverlayHost) postCtrlMsg(msg uintptr) {
	if hwnd := o.ctrlHwndAtomic.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, msg, 0, 0)
	}
}

func (o *OverlayHost) RequestSync() {
	if !o.stopped.Load() {
		o.postCtrlMsg(wmAppSync)
	}
}

func (o *OverlayHost) RequestResetPosition() {
	if !o.stopped.Load() {
		o.postCtrlMsg(wmAppResetPos)
	}
}

func (o *OverlayHost) Stop() {
	if o.stopped.CompareAndSwap(false, true) {
		o.closeStopCh()
		o.postCtrlMsg(wmAppQuit)
	}
}

func ctrlWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	if o.wmTaskbarCreated != 0 && uint32(msg) == o.wmTaskbarCreated {
		o.recreateTrayIcon()
		return 0
	}
	switch msg {
	case wmTimer:
		if wParam == timerTickID {
			o.onTick()
		} else if wParam == timerTrayClickID {
			pt := o.pendingTrayClickPt
			o.killTrayClickTimer()
			o.showContextMenu(pt.X, pt.Y, "")
		}
		return 0
	case wmAppSync:
		o.syncFromController()
		return 0
	case wmAppResetPos:
		o.resetAllPositions()
		return 0
	case wmAppQuit:
		if o.ctrlHwnd != 0 {
			o.releaseCtrlWindow(true)
		} else {
			procPostQuitMessage.Call(0)
		}
		return 0
	case wmDisplayChange, wmSettingChange, wmDpiChanged:
		if msg == wmSettingChange {
			o.themeCheckedAt = 0
		}
		o.onDisplayOrDpiChanged()
		return 0
	case wmHotKey:
		if wParam == hotKeyID {
			next := !o.ctrl.RenderState().Settings.ClickThroughLocked
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
		}
		return 0
	case wmTrayCallback:
		o.onTrayMessage(lParam)
		return 0
	case wmDestroy:
		o.releaseCtrlWindow(false)
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (o *OverlayHost) onDisplayOrDpiChanged() {
	o.FlushPendingPlacementsImmediate()
	o.lastDispSig = ""
	o.refreshMonitorsAndRescale()
	o.syncFromController()
}

func (o *OverlayHost) resetAllPositions() {
	if o.pool != nil {
		o.pool.cancelDragging(true)
	}
	o.CancelPendingPlacementOverlay()
	o.lastDispSig = o.refreshMonitorsAndRescale()
	o.fleet.ResetAllToCorners(o.displayRects())
	o.pool.reconcile(o.fleet.Members, o.isLocked, o.isHidden)
	o.fleet.MarkAnchorDirty(time.Now())
	if !o.isHidden {
		o.renderScene(o.ctrl.RenderState(), time.Now(), true)
	}
}

func (o *OverlayHost) fleetNeedsReconcile(st PetSettings, monSig string) bool {
	var cachedIDs map[uint64]bool
	if o.ctrl != nil {
		cachedIDs = o.ctrl.CachedAtlasIDs()
	}
	return o.NeedsReconcile(st, monSig, false, func(_, _ string, prev *SpriteAtlas) bool {
		return o.ctrl == nil || (prev != nil && cachedIDs[prev.AtlasID])
	})
}

func (o *OverlayHost) syncFromController() {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	st.ActiveCats = o.ApplyPendingPlacementOverlay(st.ActiveCats)
	o.temperament = st.Temperament
	o.hiddenAtomic.Store(st.PetHidden)
	o.perchAtomic.Store(st.PerchOnWindows)

	if len(o.getMonitorsSnapshot()) == 0 {
		o.lastDispSig = o.refreshMonitorsAndRescale()
	}
	monSig := monitorsSignature(o.getMonitorsSnapshot())
	if o.fleetNeedsReconcile(st, monSig) {
		o.ReconcileFleet(st, o.displayRects(), monSig, snap.Status, o.loadCatAtlas)
		o.pool.reconcile(o.fleet.Members, st.ClickThroughLocked, st.PetHidden)
	} else {
		o.SyncMemberStatusAndScale(st, snap.Status)
	}
	o.syncTrayTooltipAndVisibility(snap, o.ResolveTrayAtlas(snap, o.loadCatAtlas))

	if st.ClickThroughLocked != o.isLocked {
		o.isLocked = st.ClickThroughLocked
		o.pool.setLockedAll(o.isLocked)
	}
	if st.PetHidden != o.isHidden {
		if o.isHidden = st.PetHidden; o.isHidden {
			if o.ctrlHwnd != 0 {
				procKillTimer.Call(o.ctrlHwnd, timerTickID)
			}
			o.timerMs = 0
			o.pool.hideAll()
			if o.hudWin != nil {
				o.hudWin.hide()
			}
			_ = o.syncHUDTextResources(o.hudDPI, false)
			return
		}
	}
	if !o.isHidden {
		nowT := time.Now()
		o.renderScene(o.ctrl.RenderState(), nowT, true)
		o.ensureTimer(uint32(o.FrameIntervalNow(st.PowerSaverFps, nowT, o.pool != nil && o.pool.dragging != nil)))
	}
}

func (o *OverlayHost) ensureTimer(intervalMs uint32) {
	if !o.isHidden && o.ctrlHwnd != 0 && o.timerMs != intervalMs {
		procKillTimer.Call(o.ctrlHwnd, timerTickID)
		procSetTimer.Call(o.ctrlHwnd, timerTickID, uintptr(intervalMs), 0)
		o.timerMs = intervalMs
	}
}

func (o *OverlayHost) onTick() {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	dt, nowSec := nowT.Sub(o.lastTick).Seconds(), float64(nowT.UnixNano())/1e9
	o.lastTick = nowT

	rs := o.ctrl.RenderState()
	o.temperament = rs.Settings.Temperament
	o.perchAtomic.Store(rs.Settings.PerchOnWindows)

	pt, hasCursor := getCursorScreenPos()
	if o.pool.dragging != nil && hasCursor {
		o.syncDraggingCatMonitor(o.pool.dragging, pt)
	}
	o.StepFleet(dt, nowSec, o.snapshotTopBars(), rs, func(m *FleetMember) (float64, float64, bool) {
		if hasCursor && o.pool.dragging == nil {
			if w := o.pool.byKey[m.Key]; w != nil {
				lx, ly := w.physToLogical(pt.X, pt.Y)
				return lx, ly, true
			}
		}
		return 0, 0, false
	})
	if pls, ok := o.fleet.FlushDuePlacements(nowT); ok {
		o.EnqueuePlacementSave(pls)
	}
	iv, shouldRender, _ := o.EvalTickCadence(rs, nowT, o.pool != nil && o.pool.dragging != nil)
	o.ensureTimer(uint32(iv))
	if shouldRender {
		o.renderScene(rs, nowT, false)
	}
}

func (o *OverlayHost) renderScene(rs RenderSnapshot, nowT time.Time, forceCats bool) {
	if o.isHidden || o.pool == nil {
		return
	}
	nowSec := float64(nowT.UnixNano()) / 1e9
	if o.virtualRect.Right <= o.virtualRect.Left || o.virtualRect.Bottom <= o.virtualRect.Top {
		o.virtualRect = getVirtualScreenRect()
	}
	for _, m := range o.fleet.Members {
		if m != nil {
			if w := o.pool.byKey[m.Key]; w != nil {
				w.render(nowSec, rs.Settings.Temperament, o.virtualRect, forceCats)
			}
		}
	}

	prim := o.fleet.PrimaryMember()
	primDPI, hasPrim := 1.0, false
	var primPose PetPose
	var primBounds logicalBounds
	if prim != nil && prim.Actor != nil {
		if pw := o.pool.byKey[prim.Key]; pw != nil {
			primDPI = sanitizeDPIScale(pw.dpi)
			if !pw.hasPose {
				pw.refreshLogicalPose(nowSec, rs.Settings.Temperament)
			}
			primPose, primBounds, hasPrim = pw.lastLogicalPose, pw.lastLogicalBounds, true
		}
	}
	pal := o.currentGlassPalette(nowSec, primDPI)
	vm, shouldChime, _ := o.hudTracker.Eval(rs, nowT, "windows", pal.isDark)
	if shouldChime {
		playWindowsAttentionChime()
	}
	if o.hudWin != nil {
		if !hasPrim || !isHUDViewVisible(vm) {
			o.hudWin.hide()
			_ = o.syncHUDTextResources(primDPI, false)
		} else {
			o.hudWin.present(vm, prim, primPose, primBounds, primDPI, pal, o.syncHUDTextResources(primDPI, true))
		}
	}
}

func (o *OverlayHost) syncDraggingCatMonitor(w *winCatWindow, pt winPoint) {
	if w == nil || w.member == nil || w.member.Actor == nil {
		return
	}
	mon := findMonitorForPhysPoint(o.getMonitorsSnapshot(), pt.X, pt.Y)
	if math.Abs(mon.DPIScale-w.dpi) > 1e-4 {
		rescaleActorForDPIChange(w.member.Actor, w.dpi, mon.DPIScale)
	}
	w.dpi, w.dispID = sanitizeDPIScale(mon.DPIScale), mon.ID
	w.member.EffectiveDisplayID, w.member.SoftFallbackToPrimary = mon.ID, false
	wl, wt, wr, wb := physRectToLogical(mon.Work.Left, mon.Work.Top, mon.Work.Right, mon.Work.Bottom, w.dpi)
	w.member.Actor.UpdateDragWorkArea(wl, wt, wr, wb)
}

func (o *OverlayHost) hitOpaqueCatCursor(w *winCatWindow) (winPoint, float64, float64, bool) {
	if o.isHidden || o.isLocked || w == nil || w.member == nil || w.member.Actor == nil {
		return winPoint{}, 0, 0, false
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return winPoint{}, 0, 0, false
	}
	lx, ly := w.physToLogical(pt.X, pt.Y)
	return pt, lx, ly, w.hitTestOpaque(lx, ly)
}

func (o *OverlayHost) onCatPointerDown(w *winCatWindow) {
	if pt, lx, ly, ok := o.hitOpaqueCatCursor(w); ok {
		o.pool.dragging = w
		w.member.Actor.PointerDown(lx, ly, nowSeconds())
		if w.member.Actor.State == StateHeld {
			o.syncDraggingCatMonitor(w, pt)
		}
		procSetCapture.Call(w.hwnd)
		o.ensureTimer(16)
		o.renderScene(o.ctrl.RenderState(), time.Now(), false)
	}
}

func (o *OverlayHost) onCatPointerMove(w *winCatWindow) {
	if o.isHidden || o.isLocked || w == nil || w.member == nil || w.member.Actor == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	nowSec, actor := nowSeconds(), w.member.Actor
	if o.pool.dragging != w {
		if o.pool.dragging == nil {
			lx, ly := w.physToLogical(pt.X, pt.Y)
			prevP := len(actor.Particles)
			actor.UpdateCursor(lx, ly, nowSec)
			if actor.IsVisuallyDirty() || len(actor.Particles) > prevP {
				o.ensureTimer(16)
				w.render(nowSec, o.temperament, o.virtualRect, false)
			}
		}
		return
	}
	o.syncDraggingCatMonitor(w, pt)
	lx, ly := w.physToLogical(pt.X, pt.Y)
	actor.PointerMove(lx, ly, nowSec)
	o.ensureTimer(16)
	if w.member == o.fleet.PrimaryMember() {
		o.renderScene(o.ctrl.RenderState(), time.Now(), false)
	} else {
		w.render(nowSec, o.temperament, o.virtualRect, true)
	}
}

func (o *OverlayHost) onCatPointerUp(w *winCatWindow, releaseCap bool) {
	if w == nil || o.pool == nil || o.pool.dragging != w {
		return
	}
	nowT := time.Now()
	nowSec, actor := float64(nowT.UnixNano())/1e9, w.member.Actor
	wasHeld := actor != nil && actor.State == StateHeld
	if pt, ok := getCursorScreenPos(); ok && actor != nil {
		if wasHeld {
			o.syncDraggingCatMonitor(w, pt)
			applyWinManualDropTopBar(actor, o.perchAtomic.Load(), o.topBarForDisplay(w.member.EffectiveDisplayID))
		}
		lx, ly := w.physToLogical(pt.X, pt.Y)
		actor.PointerUp(lx, ly, nowSec)
	} else if actor != nil {
		actor.PointerUp(math.NaN(), math.NaN(), nowSec)
	}
	o.pool.dragging = nil
	if releaseCap {
		procReleaseCapture.Call()
	}
	if wasHeld && actor != nil {
		cw, _ := actor.DisplaySize()
		o.RecordManualDrop(w.member, cw*0.85, 24.0, nowSec, nowT)
	}
	o.ensureTimer(16)
	o.renderScene(o.ctrl.RenderState(), nowT, true)
}

func (o *OverlayHost) onCatRightClick(w *winCatWindow) {
	if pt, _, _, ok := o.hitOpaqueCatCursor(w); ok {
		w.member.Actor.LastInteractAt = nowSeconds()
		o.showContextMenu(pt.X, pt.Y, w.key)
	}
}
