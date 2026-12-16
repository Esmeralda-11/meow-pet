//go:build windows

package main

import (
	"fmt"
	"math"
	"sync"
	"syscall"
	"unsafe"
)

var (
	catWndClassOnce    sync.Once
	catWndProcCallback uintptr
)

const (
	minCatCanvasSide  = 192
	catCanvasQuantize = 64
	catIdleTrimTicks  = 12
)

type winCatWindow struct {
	pool                   *winCatPool
	key, dispID            string
	lastStateHash          string
	hwnd, hMonitor         uintptr
	member                 *FleetMember
	dpi                    float64
	canvas                 *dibSurface
	winX, winY, winW, winH int
	idleTicks              int
	visible, clickThrough  bool
	hasPose                bool
	lastLogicalPose        PetPose
	lastLogicalBounds      logicalBounds
}

type winCatPool struct {
	host        *OverlayHost
	byKey       map[string]*winCatWindow
	byHWND      map[uintptr]*winCatWindow
	sharedFonts map[int]*winDPIFontSet
	dragging    *winCatWindow
}

func newWinCatPool(host *OverlayHost) *winCatPool {
	return &winCatPool{
		host:        host,
		byKey:       make(map[string]*winCatWindow),
		byHWND:      make(map[uintptr]*winCatWindow),
		sharedFonts: make(map[int]*winDPIFontSet),
	}
}

func (p *winCatPool) fontForDPI(dpi float64) *winDPIFontSet {
	sc := sanitizeDPIScale(dpi)
	key := discreteDPIKey(sc)
	if fs, ok := p.sharedFonts[key]; ok && fs.fontMain != 0 && fs.fontSm != 0 {
		return fs
	}
	qDpi := float64(key) / 100.0
	fs := &winDPIFontSet{
		key:      key,
		dpi:      qDpi,
		fontMain: createUIFont(maxInt(12, int(math.Round(12.5*qDpi))), 500),
		fontSm:   createUIFont(maxInt(11, int(math.Round(11.5*qDpi))), 600),
	}
	p.sharedFonts[key] = fs
	return fs
}

func (p *winCatPool) ensureWindowClass() *uint16 {
	cls, _ := syscall.UTF16PtrFromString("MeowPetLayeredOverlayClass")
	if p.host == nil || p.host.hInst == 0 {
		return cls
	}
	catWndClassOnce.Do(func() {
		catWndProcCallback = syscall.NewCallback(catWndProc)
		cur, _, _ := procLoadCursorW.Call(0, 32512)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   catWndProcCallback,
			hInstance:     p.host.hInst,
			hIcon:         p.host.classIcon,
			hIconSm:       p.host.classIcon,
			hCursor:       cur,
			lpszClassName: cls,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	return cls
}

func (p *winCatPool) createCatWindow(m *FleetMember, mon winMonitor, locked bool) *winCatWindow {
	if p == nil || p.host == nil || p.host.hInst == 0 || m == nil {
		return nil
	}
	cls := p.ensureWindowClass()
	title, _ := syscall.UTF16PtrFromString("MeowPetCat")
	exStyle := uintptr(wsExLayered | wsExToolWindow | wsExTopmost | wsExNoActivate)
	if locked {
		exStyle |= wsExTransparent
	}
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		uintptr(wsPopup), 0, 0, minCatCanvasSide, minCatCanvasSide, 0, 0, p.host.hInst, 0,
	)
	if hwnd == 0 {
		return nil
	}
	w := &winCatWindow{
		pool: p, key: m.Key, hwnd: hwnd, member: m,
		dispID: mon.ID, hMonitor: mon.HMonitor,
		dpi: sanitizeDPIScale(mon.DPIScale), clickThrough: locked,
	}
	p.byKey[m.Key] = w
	p.byHWND[hwnd] = w
	return w
}

func (p *winCatPool) reconcile(members []*FleetMember, locked, hidden bool) {
	if p == nil || p.host == nil {
		return
	}
	keep := make(map[string]bool, len(members))
	for _, m := range members {
		if m == nil {
			continue
		}
		keep[m.Key] = true
		mon := p.host.monitorForDisplayID(m.EffectiveDisplayID)
		w := p.byKey[m.Key]
		if w == nil || w.hwnd == 0 {
			w = p.createCatWindow(m, mon, locked)
			if w == nil {
				continue
			}
		} else {
			if w != p.dragging && m.Actor != nil && math.Abs(w.dpi-mon.DPIScale) > 1e-4 && w.dispID == mon.ID {
				rescaleActorForDPIChange(m.Actor, w.dpi, mon.DPIScale)
			}
			w.member, w.dispID, w.hMonitor, w.dpi = m, mon.ID, mon.HMonitor, sanitizeDPIScale(mon.DPIScale)
		}
		w.setClickThrough(locked)
		if hidden {
			w.hideAndShrink()
		}
	}
	var toRemove []*winCatWindow
	for k, w := range p.byKey {
		if !keep[k] {
			toRemove = append(toRemove, w)
		}
	}
	for _, w := range toRemove {
		w.destroyWindow()
	}
}

func (p *winCatPool) setLockedAll(locked bool) {
	if p == nil {
		return
	}
	if locked && p.dragging != nil {
		procReleaseCapture.Call()
		p.dragging = nil
	}
	for _, w := range p.byKey {
		w.setClickThrough(locked)
	}
}

func (p *winCatPool) hideAll() {
	if p == nil {
		return
	}
	if p.dragging != nil {
		if p.dragging.member != nil && p.dragging.member.Actor != nil {
			p.dragging.member.Actor.Pressing = false
		}
		procReleaseCapture.Call()
		p.dragging = nil
	}
	for _, w := range p.byKey {
		w.hideAndShrink()
	}
}

func (p *winCatPool) keepFramesForAtlas(a *SpriteAtlas) int {
	if p == nil || a == nil {
		return 2
	}
	users := 0
	for _, w := range p.byKey {
		if w != nil && w.member != nil && w.member.Actor != nil && w.member.Actor.Atlas == a {
			users++
		}
	}
	return maxInt(2, users*2)
}

func (p *winCatPool) destroyAll() {
	if p == nil {
		return
	}
	if p.dragging != nil {
		procReleaseCapture.Call()
		p.dragging = nil
	}
	all := make([]*winCatWindow, 0, len(p.byKey))
	for _, w := range p.byKey {
		all = append(all, w)
	}
	for _, w := range all {
		w.destroyWindow()
	}
	clear(p.byKey)
	clear(p.byHWND)
	for _, fs := range p.sharedFonts {
		fs.destroy()
	}
	clear(p.sharedFonts)
}

func (w *winCatWindow) setClickThrough(ct bool) {
	if w == nil || w.hwnd == 0 || w.clickThrough == ct {
		return
	}
	w.clickThrough = ct
	ex, _, _ := procGetWindowLongPtrW.Call(w.hwnd, gwlExStyle)
	procSetWindowLongPtrW.Call(w.hwnd, gwlExStyle, iff(ct, ex|wsExTransparent, ex&^wsExTransparent))
}

func (w *winCatWindow) releaseResources() {
	if w == nil {
		return
	}
	if w.pool != nil {
		if w.pool.dragging == w {
			w.pool.dragging = nil
		}
		if w.hwnd != 0 {
			delete(w.pool.byHWND, w.hwnd)
		}
		if cur, ok := w.pool.byKey[w.key]; ok && cur == w {
			delete(w.pool.byKey, w.key)
		}
	}
	if w.canvas != nil {
		w.canvas.destroy()
		w.canvas = nil
	}
	w.hwnd, w.visible, w.lastStateHash = 0, false, ""
}

func (w *winCatWindow) destroyWindow() {
	if w == nil {
		return
	}
	hwnd := w.hwnd
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
	w.releaseResources()
}

func (w *winCatWindow) hideAndShrink() {
	if w == nil {
		return
	}
	if w.visible && w.hwnd != 0 {
		w.visible = false
		procShowWindow.Call(w.hwnd, swHide)
	}
	if w.canvas != nil {
		w.canvas.destroy()
		w.canvas = nil
	}
	if w.member != nil && w.member.Actor != nil && w.member.Actor.Atlas != nil && w.pool != nil {
		w.member.Actor.Atlas.TrimFrameCache(maxInt(1, w.pool.keepFramesForAtlas(w.member.Actor.Atlas)/2))
	}
	w.lastStateHash, w.idleTicks = "", 0
}

func (w *winCatWindow) physToLogical(px, py int32) (float64, float64) {
	return physToLogical(float64(px), w.dpi), physToLogical(float64(py), w.dpi)
}

func (w *winCatWindow) hitTestOpaque(lx, ly float64) bool {
	if w == nil || w.member == nil || w.member.Actor == nil || !w.hasPose {
		return false
	}
	lb := w.lastLogicalBounds
	return hitTestPoseOpaqueWithFallback(
		w.member.Actor.Atlas, w.lastLogicalPose,
		lb.valid, lb.left, lb.top, lb.right, lb.bottom, lx, ly,
	)
}

func (w *winCatWindow) refreshLogicalPose(nowSec float64, temperament string) (PetPose, logicalBounds) {
	actor := w.member.Actor
	lp := actor.CurrentPoseMode(nowSec, temperament, false)
	bl, bt, br, bb := actor.BoundsRect()
	lb := logicalBounds{left: bl, top: bt, right: br, bottom: bb, valid: true}
	w.lastLogicalPose, w.lastLogicalBounds, w.hasPose = lp, lb, true
	return lp, lb
}

func (w *winCatWindow) render(nowSec float64, temperament string, vr winRect, force bool) {
	if w == nil || w.hwnd == 0 || w.member == nil || w.member.Actor == nil || w.pool == nil {
		return
	}
	actor := w.member.Actor
	dpi := sanitizeDPIScale(w.dpi)
	logicalPose, _ := w.refreshLogicalPose(nowSec, temperament)

	physW, physH, drawL, drawT, winX, winY, needW, needH, ok := computeWinCatCanvasRect(logicalPose, actor.Particles, dpi, vr)
	if !ok {
		return
	}

	stateHash := fmt.Sprintf("%d:%d:%d:%d|%d:%d:%v:%.1f:%d:%d:%d:%d|%d|%.2f",
		winX, winY, needW, needH, logicalPose.Row, logicalPose.Col, logicalPose.Mirrored, logicalPose.TiltDeg,
		physW, physH, int(math.Round(drawL)), int(math.Round(drawT)), len(actor.Particles), dpi)
	if !force && w.visible && len(actor.Particles) == 0 && stateHash == w.lastStateHash {
		w.idleTicks++
		if w.idleTicks == catIdleTrimTicks {
			if actor.Atlas != nil {
				actor.Atlas.TrimFrameCache(w.pool.keepFramesForAtlas(actor.Atlas))
			}
			if w.canvas != nil && (w.canvas.w > needW+catCanvasQuantize || w.canvas.h > needH+catCanvasQuantize) {
				w.canvas.destroy()
				w.canvas = newDIBSurface(needW, needH)
			} else {
				return
			}
		} else {
			return
		}
	} else {
		w.idleTicks = 0
	}

	if w.canvas == nil || needW > w.canvas.w || needH > w.canvas.h ||
		(len(actor.Particles) == 0 && (w.canvas.w > needW+catCanvasQuantize || w.canvas.h > needH+catCanvasQuantize)) {
		if w.canvas != nil {
			w.canvas.destroy()
		}
		w.canvas = newDIBSurface(needW, needH)
	}
	if !w.canvas.valid() {
		return
	}
	physPose := scalePoseToPhysical(logicalPose, dpi, actor.Atlas)
	w.lastStateHash, w.winX, w.winY, w.winW, w.winH = stateHash, winX, winY, w.canvas.w, w.canvas.h
	clear(w.canvas.pixels[:w.canvas.w*w.canvas.h*4])

	drawSurfaceShadow(w.canvas, winX, winY, physPose)
	blitSurfaceNRGBA(w.canvas, physPose.Frame, int(math.Round(physPose.DrawLeft))-winX, int(math.Round(physPose.DrawTop))-winY)
	if len(actor.Particles) > 0 {
		drawSurfaceParticles(w.canvas, winX, winY, actor.Particles, dpi, w.pool.fontForDPI(dpi))
	}

	screenDC, _, _ := procGetDC.Call(0)
	ptDst, sz, ptSrc := winPoint{X: int32(winX), Y: int32(winY)}, winSize{CX: int32(w.canvas.w), CY: int32(w.canvas.h)}, winPoint{0, 0}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: 1}
	procUpdateLayeredWindow.Call(
		w.hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)),
		w.canvas.dc, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha,
	)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
	if !w.visible {
		w.visible = true
		procShowWindow.Call(w.hwnd, swShowNoActivate)
	}
}

func catWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o == nil || o.pool == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	w := o.pool.byHWND[hwnd]
	if w == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	switch msg {
	case wmNcHitTest:
		if o.isHidden || o.isLocked || w.clickThrough {
			return htTransparent
		}
		if o.pool.dragging == w {
			return htClient
		}
		sx, sy := unpackSignedLParamPoint(lParam)
		lx, ly := w.physToLogical(sx, sy)
		return iff(w.hitTestOpaque(lx, ly), htClient, htTransparent)
	case wmLButtonDown, wmLButtonDblClk:
		o.onCatPointerDown(w)
		return 0
	case wmMouseMove:
		o.onCatPointerMove(w)
		return 0
	case wmLButtonUp:
		o.onCatPointerUp(w, true)
		return 0
	case wmCaptureChanged:
		if o.pool.dragging == w && lParam != w.hwnd {
			o.onCatPointerUp(w, false)
		}
		return 0
	case wmRButtonUp:
		o.onCatRightClick(w)
		return 0
	case wmDpiChanged:
		o.onDisplayOrDpiChanged()
		return 0
	case wmDestroy:
		w.releaseResources()
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}
