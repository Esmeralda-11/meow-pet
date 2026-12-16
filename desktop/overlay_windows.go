//go:build windows

package main

import (
	"fmt"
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
	ctrl                    *AppController
	ctrlHwnd                uintptr
	ctrlHwndAtomic          atomic.Uintptr
	hInst                   uintptr
	fleet                   *CatFleet
	pool                    *winCatPool
	hudWin                  *winHUDWindow
	hudTracker              HUDTracker
	wmTaskbarCreated        uint32
	classIcon               uintptr
	classIconOwned          bool
	trayIcon                uintptr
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

	monMu               sync.RWMutex
	monitors            []winMonitor
	lastReconciledCats  []ActiveCatPlacement
	lastReconciledScale float64
	lastMonSignature    string
	lastAtlasByKey      map[string]*SpriteAtlas

	placementSaveMu     sync.Mutex
	placementSaveCond   *sync.Cond
	placementSaveSeq    uint64
	placementAckSeq     uint64
	pendingSaveCats     []ActiveCatPlacement
	placementQueuedCats []ActiveCatPlacement
	placementQueuedSeq  uint64
	placementWorkerRun  bool
	savePlacementsFn    func([]ActiveCatPlacement) error

	lastTick       time.Time
	timerMs        uint32
	isHidden       bool
	isLocked       bool
	temperament    string
	stopped        atomic.Bool
	themeCheckedAt float64
	isDarkTheme    bool

	topBarMu             sync.RWMutex
	topBarByDisplay      map[string]ActiveWindowTopBar
	lastPerchedByDisplay map[string]uintptr
	perchAtomic          atomic.Bool
	hiddenAtomic         atomic.Bool
	stopCh               chan struct{}
	stopOnce             sync.Once
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:                 ctrl,
		fleet:                NewCatFleet(),
		hudDPI:               1.0,
		temperament:          "daily",
		lastTick:             time.Now(),
		lastAtlasByKey:       make(map[string]*SpriteAtlas),
		topBarByDisplay:      make(map[string]ActiveWindowTopBar),
		lastPerchedByDisplay: make(map[string]uintptr),
		stopCh:               make(chan struct{}),
	}
	o.placementSaveCond = sync.NewCond(&o.placementSaveMu)
	o.pool = newWinCatPool(o)
	o.perchAtomic.Store(true)
	return o
}

func externalStatusForWinMember(m, prim *FleetMember, geekEnabled bool, status string) string {
	if m == prim && geekEnabled {
		return status
	}
	return "IDLE"
}

func (o *OverlayHost) ensurePlacementCondLocked() {
	if o.placementSaveCond == nil {
		o.placementSaveCond = sync.NewCond(&o.placementSaveMu)
	}
}

func (o *OverlayHost) persistPlacementsBatch(batch []ActiveCatPlacement) {
	if o.savePlacementsFn != nil {
		_ = o.savePlacementsFn(batch)
		return
	}
	if o.ctrl != nil {
		_ = o.ctrl.SavePlacementsSilently(batch)
	}
}

func (o *OverlayHost) enqueuePlacementSave(pls []ActiveCatPlacement) {
	if o == nil || len(pls) == 0 {
		return
	}
	cp := append([]ActiveCatPlacement(nil), pls...)
	o.lastReconciledCats = append(o.lastReconciledCats[:0], cp...)

	o.placementSaveMu.Lock()
	o.ensurePlacementCondLocked()
	o.placementSaveSeq++
	seq := o.placementSaveSeq
	o.pendingSaveCats = append(o.pendingSaveCats[:0], cp...)
	o.placementQueuedCats = cp
	o.placementQueuedSeq = seq
	shouldSpawn := !o.placementWorkerRun
	if shouldSpawn {
		o.placementWorkerRun = true
	}
	o.placementSaveMu.Unlock()

	if shouldSpawn {
		go o.runPlacementSaveWorker()
	}
}

func (o *OverlayHost) runPlacementSaveWorker() {
	for {
		o.placementSaveMu.Lock()
		o.ensurePlacementCondLocked()
		if len(o.placementQueuedCats) == 0 {
			o.placementWorkerRun = false
			o.placementSaveCond.Broadcast()
			o.placementSaveMu.Unlock()
			return
		}
		batch := o.placementQueuedCats
		seq := o.placementQueuedSeq
		o.placementQueuedCats = nil
		o.placementSaveMu.Unlock()

		o.persistPlacementsBatch(batch)

		o.placementSaveMu.Lock()
		o.ensurePlacementCondLocked()
		if seq > o.placementAckSeq {
			o.placementAckSeq = seq
		}
		if o.placementAckSeq >= o.placementSaveSeq {
			o.pendingSaveCats = nil
		}
		if len(o.placementQueuedCats) == 0 {
			o.placementWorkerRun = false
			o.placementSaveCond.Broadcast()
			o.placementSaveMu.Unlock()
			return
		}
		o.placementSaveMu.Unlock()
	}
}

func (o *OverlayHost) cancelPendingPlacementOverlay() {
	if o == nil {
		return
	}
	o.placementSaveMu.Lock()
	o.ensurePlacementCondLocked()
	o.placementSaveSeq++
	o.placementAckSeq = o.placementSaveSeq
	o.pendingSaveCats = nil
	o.placementQueuedCats = nil
	o.placementSaveMu.Unlock()
}

func (o *OverlayHost) applyPendingPlacementOverlay(cats []ActiveCatPlacement) []ActiveCatPlacement {
	if o == nil || len(cats) == 0 {
		return cats
	}
	o.placementSaveMu.Lock()
	if o.placementAckSeq >= o.placementSaveSeq || len(o.pendingSaveCats) == 0 {
		o.placementSaveMu.Unlock()
		return cats
	}
	pending := append([]ActiveCatPlacement(nil), o.pendingSaveCats...)
	o.placementSaveMu.Unlock()

	byKey := make(map[string]ActiveCatPlacement, len(pending))
	for _, p := range pending {
		byKey[CatKey(p.PackID, p.VariantID)] = p
	}
	merged := append([]ActiveCatPlacement(nil), cats...)
	for i := range merged {
		if upd, ok := byKey[CatKey(merged[i].PackID, merged[i].VariantID)]; ok {
			merged[i].DisplayID = upd.DisplayID
			merged[i].AnchorX = upd.AnchorX
			merged[i].AnchorY = upd.AnchorY
		}
	}
	return merged
}

func (o *OverlayHost) getMonitorsSnapshot() []winMonitor {
	o.monMu.RLock()
	defer o.monMu.RUnlock()
	if len(o.monitors) == 0 {
		return nil
	}
	cp := make([]winMonitor, len(o.monitors))
	copy(cp, o.monitors)
	return cp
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
			if w == nil || w == o.pool.dragging || w.member == nil || w.member.Actor == nil {
				continue
			}
			if nm, ok := findMonitorByID(mons, w.dispID); ok {
				if math.Abs(nm.DPIScale-w.dpi) > 1e-4 {
					rescaleActorForDPIChange(w.member.Actor, w.dpi, nm.DPIScale)
				}
				w.dpi = sanitizeDPIScale(nm.DPIScale)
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
				if (exStyle&wsExToolWindow) != 0 || isExcludedPerchWindowClass(getWindowClassName(fg)) {
					transient = true
				}
			}
			o.topBarMu.RLock()
			prevCopy := make(map[string]uintptr, len(o.lastPerchedByDisplay))
			for k, v := range o.lastPerchedByDisplay {
				prevCopy[k] = v
			}
			o.topBarMu.RUnlock()

			ownerFn := func(h uintptr, ms []winMonitor) (winMonitor, winRect, bool) {
				if h == 0 || isOwnProcessWindow(h, selfPID) {
					return winMonitor{}, winRect{}, false
				}
				rc, ok := getVisibleWindowFrameRect(h)
				if !ok {
					return winMonitor{}, winRect{}, false
				}
				return findMonitorForPhysPoint(ms, (rc.Left+rc.Right)/2, rc.Top), rc, true
			}
			nextBars, nextHwnds := reconcileTopBarsByDisplay(mons, prevCopy, fg, transient, ownerFn, inspectPerchWindowOnMonitor)
			o.topBarMu.Lock()
			o.topBarByDisplay = nextBars
			o.lastPerchedByDisplay = nextHwnds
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
	cp := make(map[string]ActiveWindowTopBar, len(o.topBarByDisplay))
	for k, v := range o.topBarByDisplay {
		cp[k] = v
	}
	return cp
}

func (o *OverlayHost) topBarForDisplay(dispID string) ActiveWindowTopBar {
	bars := o.snapshotTopBars()
	if len(bars) == 0 {
		return ActiveWindowTopBar{}
	}
	if bar := bars[dispID]; bar.Valid {
		return bar
	}
	primMon := primaryWinMonitor(o.getMonitorsSnapshot())
	if dispID == primMon.ID {
		if bar := bars[""]; bar.Valid {
			return bar
		}
		if bar := bars["primary"]; bar.Valid {
			return bar
		}
	}
	return ActiveWindowTopBar{}
}

func applyWinManualDropTopBar(actor *CatActor, perchAllowed bool, bar ActiveWindowTopBar) {
	if actor == nil || !perchAllowed {
		return
	}
	actor.SetActiveWindowTopBar(bar, bar.Valid)
}

func (o *OverlayHost) onHUDAction(action int, rev uint64) {
	if o == nil || o.ctrl == nil {
		return
	}
	if action == 2 {
		go o.ctrl.DismissCompanionAttention(rev)
		return
	}
	if action == 1 {
		go func(expectRev uint64) {
			rs := o.ctrl.RenderState()
			if !rs.Attention.Visible && normalizeStatus(rs.Status) != "ATTENTION" {
				return
			}
			if expectRev != 0 && rs.Attention.Revision != 0 && rs.Attention.Revision != expectRev {
				return
			}
			targets := ResolveHostActivationTargets(rs.Attention)
			if !activateWindowsHostWindow(targets.TargetPID, targets.WindowsExes) {
				targetRev := expectRev
				if rs.Attention.Revision != 0 {
					targetRev = rs.Attention.Revision
				}
				o.hudTracker.NotifyActivateFailed(targetRev, time.Now())
				o.RequestSync()
				time.AfterFunc(HUDFallbackTipDuration+40*time.Millisecond, func() {
					o.RequestSync()
				})
			}
		}(rev)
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

	hInst, _, _ := procGetModuleHandleW.Call(0)
	o.hInst = hInst
	o.classIcon, o.classIconOwned = o.loadAppIconWithOwnership(32)

	if procRegisterWindowMessageW.Find() == nil {
		tbMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		msgID, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsgName)))
		runtime.KeepAlive(tbMsgName)
		if msgID != 0 {
			o.wmTaskbarCreated = uint32(msgID)
		}
	}

	ctrlClass, _ := syscall.UTF16PtrFromString("MeowPetControlHostClass")
	ctrlTitle, _ := syscall.UTF16PtrFromString("MeowPetControlHost")
	ctrlWndClassOnce.Do(func() {
		ctrlWndProcCallback = syscall.NewCallback(ctrlWndProc)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   ctrlWndProcCallback,
			hInstance:     hInst,
			hIcon:         o.classIcon,
			hIconSm:       o.classIcon,
			lpszClassName: ctrlClass,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(&wc)
		runtime.KeepAlive(ctrlClass)
	})

	ctrlHwnd, _, err := procCreateWindowExW.Call(
		uintptr(wsExToolWindow|wsExNoActivate),
		uintptr(unsafe.Pointer(ctrlClass)),
		uintptr(unsafe.Pointer(ctrlTitle)),
		uintptr(wsPopup),
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	runtime.KeepAlive(ctrlClass)
	runtime.KeepAlive(ctrlTitle)
	if ctrlHwnd == 0 {
		return fmt.Errorf("创建常驻控制宿主窗口失败: %v", err)
	}
	o.ctrlHwnd = ctrlHwnd
	o.ctrlHwndAtomic.Store(ctrlHwnd)
	o.hudWin = newWinHUDWindow(o)
	o.lastMonSignature = o.refreshMonitorsAndRescale()

	go o.pollActiveWindowLoop()

	hkRet, _, hkErr := procRegisterHotKey.Call(o.ctrlHwnd, hotKeyID, modAlt|modShift|modNoRepeat, vkW)
	o.hotKeyRegistered = (hkRet != 0)
	if !o.hotKeyRegistered {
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

func (o *OverlayHost) closeStopCh() {
	o.stopOnce.Do(func() {
		close(o.stopCh)
	})
}

func (o *OverlayHost) teardownCtrlResources() {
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
}

func (o *OverlayHost) cleanup() {
	o.stopped.Store(true)
	o.closeStopCh()
	o.flushPendingPlacementsImmediate()
	if o.hudWin != nil {
		o.hudWin.destroy()
		o.hudWin = nil
	}
	if o.pool != nil {
		o.pool.destroyAll()
	}
	if o.ctrlHwnd != 0 {
		o.teardownCtrlResources()
		hwnd := o.ctrlHwnd
		o.ctrlHwnd = 0
		o.ctrlHwndAtomic.Store(0)
		procDestroyWindow.Call(hwnd)
	}
	if o.textBuf != nil {
		o.textBuf.destroy()
		o.textBuf = nil
	}
	o.replaceTrayIconHandle(0, false)
	if o.classIcon != 0 {
		if o.classIconOwned {
			procDestroyIcon.Call(o.classIcon)
		}
		o.classIcon = 0
		o.classIconOwned = false
	}
}

func (o *OverlayHost) RequestSync() {
	if !o.stopped.Load() {
		if hwnd := o.ctrlHwndAtomic.Load(); hwnd != 0 {
			procPostMessageW.Call(hwnd, wmAppSync, 0, 0)
		}
	}
}

func (o *OverlayHost) RequestResetPosition() {
	if !o.stopped.Load() {
		if hwnd := o.ctrlHwndAtomic.Load(); hwnd != 0 {
			procPostMessageW.Call(hwnd, wmAppResetPos, 0, 0)
		}
	}
}

func (o *OverlayHost) Stop() {
	if !o.stopped.CompareAndSwap(false, true) {
		return
	}
	o.closeStopCh()
	if hwnd := o.ctrlHwndAtomic.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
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
			o.teardownCtrlResources()
			h := o.ctrlHwnd
			o.ctrlHwnd = 0
			o.ctrlHwndAtomic.Store(0)
			procDestroyWindow.Call(h)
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
			st := o.ctrl.RenderState().Settings
			next := !st.ClickThroughLocked
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
		}
		return 0
	case wmTrayCallback:
		o.onTrayMessage(lParam)
		return 0
	case wmDestroy:
		o.teardownCtrlResources()
		o.ctrlHwnd = 0
		o.ctrlHwndAtomic.Store(0)
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (o *OverlayHost) flushPendingPlacementsImmediate() {
	if o == nil {
		return
	}
	if o.fleet != nil {
		if pls, ok := o.fleet.FlushDuePlacements(time.Now().Add(AnchorPersistDebounce + time.Second)); ok {
			o.enqueuePlacementSave(pls)
		}
	}
	o.placementSaveMu.Lock()
	o.ensurePlacementCondLocked()
	for o.placementWorkerRun {
		o.placementSaveCond.Wait()
	}
	o.placementSaveMu.Unlock()
}

func (o *OverlayHost) onDisplayOrDpiChanged() {
	o.flushPendingPlacementsImmediate()
	o.lastMonSignature = ""
	o.refreshMonitorsAndRescale()
	o.syncFromController()
}

func (o *OverlayHost) resetAllPositions() {
	if o.pool != nil && o.pool.dragging != nil {
		if o.pool.dragging.member != nil && o.pool.dragging.member.Actor != nil {
			o.pool.dragging.member.Actor.Pressing = false
		}
		procReleaseCapture.Call()
		o.pool.dragging = nil
	}
	o.cancelPendingPlacementOverlay()
	o.lastMonSignature = o.refreshMonitorsAndRescale()
	o.fleet.ResetAllToCorners(o.displayRects())
	o.pool.reconcile(o.fleet.Members, o.isLocked, o.isHidden)
	o.fleet.MarkAnchorDirty(time.Now())
	if !o.isHidden {
		o.renderScene(o.ctrl.RenderState(), time.Now(), true)
	}
}

func (o *OverlayHost) fleetNeedsReconcile(st PetSettings, monSig string) bool {
	if len(o.fleet.Members) == 0 || monSig != o.lastMonSignature || math.Abs(st.MainScale-o.lastReconciledScale) > 1e-4 {
		return true
	}
	if !activeCatSlicesEqual(st.ActiveCats, o.lastReconciledCats) {
		return true
	}
	if o.ctrl != nil {
		cachedIDs := o.ctrl.CachedAtlasIDs()
		for _, ac := range st.ActiveCats {
			prev := o.lastAtlasByKey[CatKey(ac.PackID, ac.VariantID)]
			if prev == nil || !cachedIDs[prev.AtlasID] {
				return true
			}
		}
	}
	return false
}

func (o *OverlayHost) syncFromController() {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	st.ActiveCats = o.applyPendingPlacementOverlay(st.ActiveCats)
	o.temperament = st.Temperament
	o.hiddenAtomic.Store(st.PetHidden)
	o.perchAtomic.Store(st.PerchOnWindows)

	if len(o.getMonitorsSnapshot()) == 0 {
		o.lastMonSignature = o.refreshMonitorsAndRescale()
	}
	monSig := monitorsSignature(o.getMonitorsSnapshot())
	if o.fleetNeedsReconcile(st, monSig) {
		o.fleet.Reconcile(st.ActiveCats, o.displayRects(), st.MainScale, o.loadCatAtlas)
		o.lastMonSignature = monSig
		o.lastReconciledScale = st.MainScale
		o.lastReconciledCats = append(o.lastReconciledCats[:0], st.ActiveCats...)
		clear(o.lastAtlasByKey)
		for _, m := range o.fleet.Members {
			if m != nil && m.Actor != nil {
				o.lastAtlasByKey[m.Key] = m.Actor.Atlas
			}
		}
		o.pool.reconcile(o.fleet.Members, st.ClickThroughLocked, st.PetHidden)
	}

	prim := o.fleet.PrimaryMember()
	var trayAtlas *SpriteAtlas
	if prim != nil && prim.Actor != nil && prim.Actor.Atlas != nil {
		trayAtlas = prim.Actor.Atlas
	} else {
		trayAtlas = o.loadCatAtlas(st.PackID, st.VariantID)
	}
	o.syncTrayTooltipAndVisibility(snap, trayAtlas)

	if st.ClickThroughLocked != o.isLocked {
		o.isLocked = st.ClickThroughLocked
		o.pool.setLockedAll(o.isLocked)
	}

	if st.PetHidden != o.isHidden {
		o.isHidden = st.PetHidden
		if o.isHidden {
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

	for _, m := range o.fleet.Members {
		if m != nil && m.Actor != nil {
			m.Actor.Scale = st.MainScale
			m.Actor.SetExternalStatus(externalStatusForWinMember(m, prim, st.GeekCompanionEnabled, snap.Status))
		}
	}

	if !o.isHidden {
		nowT := time.Now()
		o.renderScene(o.ctrl.RenderState(), nowT, true)
		o.updateTimerCadence(st.PowerSaverFps, nowT)
	}
}

func (o *OverlayHost) ensureTimer(intervalMs uint32) {
	if o.isHidden || o.ctrlHwnd == 0 || o.timerMs == intervalMs {
		return
	}
	procKillTimer.Call(o.ctrlHwnd, timerTickID)
	procSetTimer.Call(o.ctrlHwnd, timerTickID, uintptr(intervalMs), 0)
	o.timerMs = intervalMs
}

func (o *OverlayHost) fleetMotionFlags(nowT time.Time) (interactive, highFreq, dirty bool) {
	nowSec := float64(nowT.UnixNano()) / 1e9
	interactive = o.pool != nil && o.pool.dragging != nil
	highFreq = o.hudTracker.IsAnimating(nowT)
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

func (o *OverlayHost) updateTimerCadence(fps int, nowT time.Time) {
	interactive, highFreq, _ := o.fleetMotionFlags(nowT)
	o.ensureTimer(uint32(FrameIntervalMsForMotion(fps, interactive, highFreq)))
}

func (o *OverlayHost) onTick() {
	if o.isHidden || len(o.fleet.Members) == 0 {
		return
	}
	nowT := time.Now()
	dt := nowT.Sub(o.lastTick).Seconds()
	o.lastTick = nowT
	nowSec := float64(nowT.UnixNano()) / 1e9

	rs := o.ctrl.RenderState()
	st := rs.Settings
	o.temperament = st.Temperament
	o.perchAtomic.Store(st.PerchOnWindows)
	o.fleet.DistributeWindowPerch(o.snapshotTopBars(), st.PerchOnWindows)

	pt, hasCursor := getCursorScreenPos()
	if o.pool.dragging != nil && hasCursor {
		o.syncDraggingCatMonitor(o.pool.dragging, pt)
	}

	prim := o.fleet.PrimaryMember()
	for _, m := range o.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		m.Actor.SetExternalStatus(externalStatusForWinMember(m, prim, st.GeekCompanionEnabled, rs.Status))
		if w := o.pool.byKey[m.Key]; w != nil && hasCursor && o.pool.dragging == nil {
			lx, ly := w.physToLogical(pt.X, pt.Y)
			m.Actor.UpdateCursor(lx, ly, nowSec)
		}
		m.Actor.Step(dt, nowSec, st.Roam, st.Temperament)
	}

	o.fleet.ApplySteadyAntiOverlap(nowSec)

	if pls, ok := o.fleet.FlushDuePlacements(nowT); ok {
		o.enqueuePlacementSave(pls)
	}

	hudAnim := o.hudTracker.IsAnimating(nowT)
	hudDue := o.hudTracker.PollDue(rs, nowT)
	interactive, highFreq, anyDirty := o.fleetMotionFlags(nowT)
	o.ensureTimer(uint32(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq || hudAnim)))
	if anyDirty || interactive || hudAnim || hudDue {
		o.renderScene(rs, nowT, false)
	}
}

func (o *OverlayHost) renderScene(rs RenderSnapshot, nowT time.Time, forceCats bool) {
	if o.isHidden || o.pool == nil {
		return
	}
	nowSec := float64(nowT.UnixNano()) / 1e9
	vr := o.virtualRect
	if vr.Right <= vr.Left || vr.Bottom <= vr.Top {
		vr = getVirtualScreenRect()
		o.virtualRect = vr
	}
	for _, m := range o.fleet.Members {
		if m != nil {
			if w := o.pool.byKey[m.Key]; w != nil {
				w.render(nowSec, rs.Settings.Temperament, vr, forceCats)
			}
		}
	}

	prim := o.fleet.PrimaryMember()
	primDPI := 1.0
	var primPose PetPose
	var primBounds logicalBounds
	hasPrim := false
	if prim != nil && prim.Actor != nil {
		if pw := o.pool.byKey[prim.Key]; pw != nil {
			primDPI = sanitizeDPIScale(pw.dpi)
			if !pw.hasPose {
				pw.refreshLogicalPose(nowSec, rs.Settings.Temperament)
			}
			primPose = pw.lastLogicalPose
			primBounds = pw.lastLogicalBounds
			hasPrim = true
		}
	}
	pal := o.currentGlassPalette(nowSec, primDPI)
	vm, shouldChime, _ := o.hudTracker.Eval(rs, nowT, "windows", pal.isDark)
	if shouldChime {
		playWindowsAttentionChime()
	}
	if o.hudWin != nil {
		if !hasPrim || !vm.Visible || vm.Mode == HUDModeNone {
			o.hudWin.hide()
			_ = o.syncHUDTextResources(primDPI, false)
		} else {
			fonts := o.syncHUDTextResources(primDPI, true)
			o.hudWin.present(vm, prim, primPose, primBounds, primDPI, pal, fonts)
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
	w.dpi = sanitizeDPIScale(mon.DPIScale)
	w.dispID = mon.ID
	w.member.EffectiveDisplayID = mon.ID
	w.member.SoftFallbackToPrimary = false
	wl, wt, wr, wb := physRectToLogical(mon.Work.Left, mon.Work.Top, mon.Work.Right, mon.Work.Bottom, w.dpi)
	w.member.Actor.UpdateDragWorkArea(wl, wt, wr, wb)
}

func (o *OverlayHost) onCatPointerDown(w *winCatWindow) {
	if o.isHidden || o.isLocked || w == nil || w.member == nil || w.member.Actor == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	lx, ly := w.physToLogical(pt.X, pt.Y)
	if !w.hitTestOpaque(lx, ly) {
		return
	}
	o.pool.dragging = w
	w.member.Actor.PointerDown(lx, ly, nowSeconds())
	if w.member.Actor.State == StateHeld {
		o.syncDraggingCatMonitor(w, pt)
	}
	procSetCapture.Call(w.hwnd)
	o.ensureTimer(16)
	o.renderScene(o.ctrl.RenderState(), time.Now(), false)
}

func (o *OverlayHost) onCatPointerMove(w *winCatWindow) {
	if o.isHidden || o.isLocked || w == nil || w.member == nil || w.member.Actor == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	nowSec := nowSeconds()
	actor := w.member.Actor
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
	nowSec := float64(nowT.UnixNano()) / 1e9
	actor := w.member.Actor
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
		o.fleet.MarkManualPerch(w.key, actor.OnWindowPerch)
		cw, _ := actor.DisplaySize()
		for _, other := range o.fleet.Members {
			if other != nil && other != w.member && other.Actor != nil && other.EffectiveDisplayID == w.member.EffectiveDisplayID {
				if math.Abs(other.Actor.X-actor.X) <= cw*0.85 && math.Abs(other.Actor.Y-actor.Y) <= 24.0 {
					o.fleet.RecordCuddle(w.key, other.Key, nowSec)
				}
			}
		}
		o.fleet.MarkAnchorDirty(nowT)
	}
	o.ensureTimer(16)
	o.renderScene(o.ctrl.RenderState(), nowT, true)
}

func (o *OverlayHost) onCatRightClick(w *winCatWindow) {
	if o.isHidden || o.isLocked || w == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	lx, ly := w.physToLogical(pt.X, pt.Y)
	if !w.hitTestOpaque(lx, ly) {
		return
	}
	if w.member != nil && w.member.Actor != nil {
		w.member.Actor.LastInteractAt = nowSeconds()
	}
	o.showContextMenu(pt.X, pt.Y, w.key)
}
