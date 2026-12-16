//go:build windows

package main

import (
	"math"
	"sync"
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

type winCatRenderSig struct {
	atlasID                      uint64
	winX, winY, needW, needH     int
	row, col                     int
	mirrored                     bool
	tiltQ                        int32
	physW, physH, drawLQ, drawTQ int
	shXQ, shYQ, shRXQ, shRYQ     int32
	shAlphaQ                     uint8
	particleCount, dpiKey        int
}

func buildWinCatRenderSig(
	atlas *SpriteAtlas,
	winX, winY, needW, needH, physW, physH int,
	drawL, drawT float64,
	pose PetPose,
	particleCount int,
	dpi float64,
) winCatRenderSig {
	var atlasID uint64
	if atlas != nil {
		atlasID = atlas.AtlasID
	}
	sc := sanitizeDPIScale(dpi)
	return winCatRenderSig{
		atlasID: atlasID, winX: winX, winY: winY, needW: needW, needH: needH,
		row: pose.Row, col: pose.Col, mirrored: pose.Mirrored, tiltQ: int32(math.Round(pose.TiltDeg * 20.0)),
		physW: physW, physH: physH, drawLQ: int(math.Round(drawL * 2.0)), drawTQ: int(math.Round(drawT * 2.0)),
		shXQ: int32(math.Round(pose.ShadowX * sc * 2.0)), shYQ: int32(math.Round(pose.ShadowY * sc * 2.0)),
		shRXQ: int32(math.Round(pose.ShadowRX * sc * 2.0)), shRYQ: int32(math.Round(pose.ShadowRY * sc * 2.0)),
		shAlphaQ:      uint8(clampInt(int(math.Round(pose.ShadowAlpha*255.0)), 0, 255)),
		particleCount: particleCount, dpiKey: discreteDPIKey(sc),
	}
}

type winCatWindow struct {
	pool                   *winCatPool
	key, dispID            string
	lastRenderSig          winCatRenderSig
	hasRenderSig, hasPose  bool
	hwnd                   uintptr
	member                 *FleetMember
	dpi                    float64
	canvas                 *dibSurface
	winX, winY, winW, winH int
	idleTicks              int
	visible, clickThrough  bool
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
	if p == nil {
		return nil
	}
	key := discreteDPIKey(sanitizeDPIScale(dpi))
	if fs := p.sharedFonts[key]; fs != nil && fs.fontMain != 0 && fs.fontSm != 0 {
		return fs
	}
	if old := p.sharedFonts[key]; old != nil {
		old.destroy()
		delete(p.sharedFonts, key)
	}
	qDpi := float64(key) / 100.0
	fontMain := createUIFont(max(12, int(math.Round(12.5*qDpi))), 500)
	fontSm := createUIFont(max(11, int(math.Round(11.5*qDpi))), 600)
	fs := &winDPIFontSet{key: key, dpi: qDpi, fontMain: fontMain, fontSm: fontSm}
	if fontMain == 0 || fontSm == 0 {
		fs.destroy()
		return &winDPIFontSet{key: key, dpi: qDpi}
	}
	p.sharedFonts[key] = fs
	return fs
}

func (p *winCatPool) createCatWindow(m *FleetMember, mon winMonitor, locked bool) *winCatWindow {
	if p == nil || p.host == nil || p.host.hInst == 0 || m == nil {
		return nil
	}
	exStyle := uintptr(wsExLayered | wsExToolWindow | wsExTopmost | wsExNoActivate)
	if locked {
		exStyle |= wsExTransparent
	}
	hwnd, _ := createOverlayPopupWindow(
		&catWndClassOnce, &catWndProcCallback, catWndProc, p.host.hInst, p.host.classIcon,
		true, "MeowPetLayeredOverlayClass", "MeowPetCat", exStyle, minCatCanvasSide, minCatCanvasSide,
	)
	if hwnd == 0 {
		return nil
	}
	w := &winCatWindow{
		pool: p, key: m.Key, hwnd: hwnd, member: m,
		dispID: mon.ID, dpi: sanitizeDPIScale(mon.DPIScale), clickThrough: locked,
	}
	p.byKey[m.Key], p.byHWND[hwnd] = w, w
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
			if w = p.createCatWindow(m, mon, locked); w == nil {
				continue
			}
		} else {
			if w != p.dragging && m.Actor != nil && math.Abs(w.dpi-mon.DPIScale) > 1e-4 && w.dispID == mon.ID {
				rescaleActorForDPIChange(m.Actor, w.dpi, mon.DPIScale)
			}
			w.member, w.dispID, w.dpi = m, mon.ID, sanitizeDPIScale(mon.DPIScale)
		}
		w.setClickThrough(locked)
		if hidden {
			w.hideAndShrink()
		}
	}
	for k, w := range p.byKey {
		if !keep[k] {
			w.destroyWindow()
		}
	}
}

func (p *winCatPool) cancelDragging(clearPressing bool) {
	if p != nil && p.dragging != nil {
		if clearPressing && p.dragging.member != nil && p.dragging.member.Actor != nil {
			p.dragging.member.Actor.Pressing = false
		}
		procReleaseCapture.Call()
		p.dragging = nil
	}
}

func (p *winCatPool) setLockedAll(locked bool) {
	if p == nil {
		return
	}
	if locked {
		p.cancelDragging(false)
	}
	for _, w := range p.byKey {
		w.setClickThrough(locked)
	}
}

func (p *winCatPool) hideAll() {
	if p == nil {
		return
	}
	p.cancelDragging(true)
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
	return max(2, users*2)
}

func (p *winCatPool) destroyAll() {
	if p == nil {
		return
	}
	p.cancelDragging(false)
	for _, w := range p.byKey {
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
	if ct {
		ex |= wsExTransparent
	} else {
		ex &^= wsExTransparent
	}
	procSetWindowLongPtrW.Call(w.hwnd, gwlExStyle, ex)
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
		if w.pool.byKey[w.key] == w {
			delete(w.pool.byKey, w.key)
		}
	}
	if w.canvas != nil {
		w.canvas.destroy()
		w.canvas = nil
	}
	w.hwnd, w.visible, w.hasRenderSig = 0, false, false
}

func (w *winCatWindow) destroyWindow() {
	if w != nil {
		if w.hwnd != 0 {
			procDestroyWindow.Call(w.hwnd)
		}
		w.releaseResources()
	}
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
		w.member.Actor.Atlas.TrimFrameCache(max(1, w.pool.keepFramesForAtlas(w.member.Actor.Atlas)/2))
	}
	w.hasRenderSig, w.idleTicks = false, 0
}

func (w *winCatWindow) physToLogical(px, py int32) (float64, float64) {
	return physToLogical(float64(px), w.dpi), physToLogical(float64(py), w.dpi)
}

func (w *winCatWindow) hitTestOpaque(lx, ly float64) bool {
	if w == nil || w.member == nil || w.member.Actor == nil || !w.hasPose {
		return false
	}
	lb := w.lastLogicalBounds
	return hitTestPoseOpaqueWithFallback(w.member.Actor.Atlas, w.lastLogicalPose, lb.valid, lb.left, lb.top, lb.right, lb.bottom, lx, ly)
}

func (w *winCatWindow) refreshLogicalPose(nowSec float64, temperament string) (PetPose, logicalBounds) {
	actor := w.member.Actor
	lp := actor.CurrentPoseMode(nowSec, temperament, false)
	bl, bt, br, bb := actor.BoundsRect()
	lb := logicalBounds{left: bl, top: bt, right: br, bottom: bb, valid: true}
	w.lastLogicalPose, w.lastLogicalBounds, w.hasPose = lp, lb, true
	return lp, lb
}

func (w *winCatWindow) ensureCanvas(needW, needH int, shrink bool) bool {
	if w.canvas == nil || needW > w.canvas.w || needH > w.canvas.h ||
		(shrink && (w.canvas.w > needW+catCanvasQuantize || w.canvas.h > needH+catCanvasQuantize)) {
		if w.canvas != nil {
			w.canvas.destroy()
		}
		w.canvas = newDIBSurface(needW, needH)
	}
	return w.canvas.valid()
}

func (w *winCatWindow) render(nowSec float64, temperament string, vr winRect, force bool) {
	if w == nil || w.hwnd == 0 || w.member == nil || w.member.Actor == nil || w.pool == nil {
		return
	}
	actor, dpi := w.member.Actor, sanitizeDPIScale(w.dpi)
	logicalPose, _ := w.refreshLogicalPose(nowSec, temperament)
	physW, physH, drawL, drawT, winX, winY, needW, needH, ok := computeWinCatCanvasRect(logicalPose, actor.Particles, dpi, vr)
	if !ok {
		return
	}

	sig := buildWinCatRenderSig(actor.Atlas, winX, winY, needW, needH, physW, physH, drawL, drawT, logicalPose, len(actor.Particles), dpi)
	if !force && w.visible && len(actor.Particles) == 0 && w.hasRenderSig && sig == w.lastRenderSig {
		if w.idleTicks++; w.idleTicks != catIdleTrimTicks {
			return
		}
		if actor.Atlas != nil {
			actor.Atlas.TrimFrameCache(w.pool.keepFramesForAtlas(actor.Atlas))
		}
		if w.canvas == nil || (w.canvas.w <= needW+catCanvasQuantize && w.canvas.h <= needH+catCanvasQuantize) {
			return
		}
	} else {
		w.idleTicks = 0
	}

	if !w.ensureCanvas(needW, needH, len(actor.Particles) == 0) {
		return
	}
	physPose := scalePoseToPhysical(logicalPose, dpi, actor.Atlas)
	w.lastRenderSig, w.hasRenderSig = sig, true
	w.winX, w.winY, w.winW, w.winH = winX, winY, w.canvas.w, w.canvas.h
	clear(w.canvas.pixels[:w.canvas.w*w.canvas.h*4])

	drawSurfaceShadow(w.canvas, winX, winY, physPose)
	blitSurfaceNRGBA(w.canvas, physPose.Frame, int(math.Round(physPose.DrawLeft))-winX, int(math.Round(physPose.DrawTop))-winY)
	if len(actor.Particles) > 0 {
		drawSurfaceParticles(w.canvas, winX, winY, actor.Particles, dpi, w.pool.fontForDPI(dpi))
	}
	presentLayeredDC(w.hwnd, winX, winY, w.canvas.w, w.canvas.h, w.canvas.dc)
	if !w.visible {
		w.visible = true
		procShowWindow.Call(w.hwnd, swShowNoActivate)
	}
}

func catWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	var w *winCatWindow
	if o != nil && o.pool != nil {
		w = o.pool.byHWND[hwnd]
	}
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
		if w.hitTestOpaque(lx, ly) {
			return htClient
		}
		return htTransparent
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
