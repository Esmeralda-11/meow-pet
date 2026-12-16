//go:build windows

package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm                          = windows.NewLazySystemDLL("winmm.dll")
	procPlaySoundW                 = winmm.NewProc("PlaySoundW")
	procEnumWindows                = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")

	hudWndClassOnce, hostEnumOnce       sync.Once
	hudWndProcCallback, enumHostWndProc uintptr
	hostEnumMu                          sync.Mutex
	activeHostEnum                      *hostEnumQuery
)

const (
	sndAsync, sndNodefault, sndMemory = 0x0001, 0x0002, 0x0004
	swRestore, processQueryLim        = 9, 0x1000
	hudCanvasQuantize                 = 64
)

type hostEnumQuery struct {
	selfPID, targetPID, bestRank int
	lowerExes                    []string
	bestHwnd                     uintptr
}

func playWindowsAttentionChime() {
	if wav := AttentionChimeWAV(); len(wav) > 44 && procPlaySoundW.Find() == nil {
		procPlaySoundW.Call(uintptr(unsafe.Pointer(&wav[0])), 0, sndMemory|sndAsync|sndNodefault)
		runtime.KeepAlive(wav)
	}
}

func queryProcessExeBase(pid uint32) string {
	if pid == 0 || procOpenProcess.Find() != nil || procQueryFullProcessImageNameW.Find() != nil {
		return ""
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLim, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)
	var buf [520]uint16
	sz := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	runtime.KeepAlive(&buf)
	runtime.KeepAlive(&sz)
	if r == 0 || sz == 0 {
		return ""
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:sz])))
}

func onEnumHostWindow(hwnd, _ uintptr) uintptr {
	q := activeHostEnum
	if q == nil || hwnd == 0 {
		return 1
	}
	if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 || isWindowCloaked(hwnd) {
		return 1
	}
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if (exStyle&wsExToolWindow) != 0 || isExcludedPerchWindowClass(getWindowClassName(hwnd)) {
		return 1
	}
	if _, ok := getVisibleWindowFrameRect(hwnd); !ok {
		return 1
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	runtime.KeepAlive(&pid)
	if int(pid) <= 0 || int(pid) == q.selfPID {
		return 1
	}
	if q.targetPID > 0 && int(pid) == q.targetPID {
		q.bestHwnd, q.bestRank = hwnd, -1
		return 0
	}
	if len(q.lowerExes) > 0 && q.bestRank > 0 {
		if exe := queryProcessExeBase(pid); exe != "" {
			for i, cand := range q.lowerExes {
				if i < q.bestRank && exe == cand {
					q.bestHwnd, q.bestRank = hwnd, i
					break
				}
			}
		}
	}
	return 1
}

func activateWindowsHostWindow(targetPID int, processNames []string) bool {
	if procEnumWindows.Find() != nil {
		return false
	}
	hostEnumOnce.Do(func() { enumHostWndProc = syscall.NewCallback(onEnumHostWindow) })
	var lowers []string
	for _, n := range processNames {
		if s := strings.ToLower(strings.TrimSpace(n)); s != "" {
			lowers = append(lowers, s)
		}
	}
	if targetPID <= 1 && len(lowers) == 0 {
		return false
	}
	hostEnumMu.Lock()
	q := &hostEnumQuery{selfPID: os.Getpid(), targetPID: targetPID, bestRank: len(lowers) + 1, lowerExes: lowers}
	activeHostEnum = q
	procEnumWindows.Call(enumHostWndProc, 0)
	activeHostEnum = nil
	best := q.bestHwnd
	hostEnumMu.Unlock()
	if best == 0 {
		return false
	}
	if procIsIconic.Find() == nil {
		if ic, _, _ := procIsIconic.Call(best); ic != 0 {
			procShowWindow.Call(best, swRestore)
		}
	}
	r, _, _ := procSetForegroundWindow.Call(best)
	return r != 0
}

func quantizeHUDCanvasSide(need int) int {
	if need <= hudCanvasQuantize {
		return hudCanvasQuantize
	}
	return clampInt(((need+hudCanvasQuantize-1)/hudCanvasQuantize)*hudCanvasQuantize, hudCanvasQuantize, maxOverlayCanvasSide)
}

func shouldReallocHUDCanvas(curW, curH, needW, needH int) bool {
	return curW <= 0 || curH <= 0 || needW > curW || needH > curH ||
		curW > quantizeHUDCanvasSide(needW)+hudCanvasQuantize || curH > quantizeHUDCanvasSide(needH)+hudCanvasQuantize
}

func resolveHUDWorkAreaLogical(mons []winMonitor, effectiveDisplayID string, headX, headTopY, dpi float64) (wl, wt, wr, wb float64) {
	if want := strings.TrimSpace(effectiveDisplayID); want != "" {
		if mon, ok := findMonitorByID(mons, want); ok {
			d := mon.toDisplayRect()
			return d.Left, d.Top, d.Right, d.Bottom
		}
	}
	px, py := int32(logicalToPhysInt(headX, dpi)), int32(logicalToPhysInt(headTopY, dpi))
	if len(mons) > 0 {
		d := findMonitorForPhysPoint(mons, px, py).toDisplayRect()
		return d.Left, d.Top, d.Right, d.Bottom
	}
	rc := getMonitorWorkAreaForPoint(px, py)
	return physRectToLogical(rc.Left, rc.Top, rc.Right, rc.Bottom, dpi)
}

type winHUDRenderKey struct {
	wx, wy, ww, wh, bouncePx, dpiKey int
	isDark                           bool
	vm                               HUDViewModel
}

type winHUDWindow struct {
	host                                                           *OverlayHost
	hwnd                                                           uintptr
	canvas                                                         *dibSurface
	winX, winY, winW, winH, pressZone                              int
	variant                                                        HUDRenderVariant
	visible, locked, showClose, clickThrough, pressing, hasLastKey bool
	revision                                                       uint64
	cardRect, closeRect                                            winRect
	lastKey                                                        winHUDRenderKey
}

func newWinHUDWindow(host *OverlayHost) *winHUDWindow {
	if host == nil || host.hInst == 0 {
		return nil
	}
	ex := uintptr(wsExLayered | wsExTopmost | wsExToolWindow | wsExNoActivate | wsExTransparent)
	hwnd, _ := createOverlayPopupWindow(
		&hudWndClassOnce, &hudWndProcCallback, hudWndProc, host.hInst, 0,
		true, "MeowPetHUDOverlayClass", "MeowPetHUD", ex, 64, 64,
	)
	if hwnd == 0 {
		return nil
	}
	return &winHUDWindow{host: host, hwnd: hwnd, clickThrough: true}
}

func (h *winHUDWindow) destroy() {
	if h == nil {
		return
	}
	if h.hwnd != 0 {
		procDestroyWindow.Call(h.hwnd)
		h.hwnd = 0
	}
	if h.canvas != nil {
		h.canvas.destroy()
		h.canvas = nil
	}
}

func (h *winHUDWindow) hide() {
	if h == nil || h.hwnd == 0 {
		return
	}
	h.pressing, h.pressZone, h.hasLastKey, h.variant = false, 0, false, HUDVariantHidden
	if h.visible {
		h.visible = false
		procShowWindow.Call(h.hwnd, swHide)
	}
	h.setClickThrough(true)
}

func (h *winHUDWindow) setClickThrough(ct bool) {
	if h == nil || h.hwnd == 0 || h.clickThrough == ct {
		return
	}
	h.clickThrough = ct
	ex, _, _ := procGetWindowLongPtrW.Call(h.hwnd, gwlExStyle)
	if ct {
		ex |= wsExTransparent
	} else {
		ex &^= wsExTransparent
	}
	procSetWindowLongPtrW.Call(h.hwnd, gwlExStyle, ex)
}

func ptInWinRect(x, y int, rc winRect) bool {
	return int32(x) >= rc.Left && int32(x) < rc.Right && int32(y) >= rc.Top && int32(y) < rc.Bottom
}

func (h *winHUDWindow) hitZone(cx, cy int) int {
	if !h.visible || h.locked || h.variant != HUDVariantAttention || !ptInWinRect(cx, cy, h.cardRect) {
		return 0
	}
	if h.showClose && ptInWinRect(cx, cy, h.closeRect) {
		return 1
	}
	return 2
}

func (h *winHUDWindow) cursorZone() int {
	if pt, ok := getCursorScreenPos(); ok {
		return h.hitZone(int(pt.X)-h.winX, int(pt.Y)-h.winY)
	}
	return 0
}

func hudWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o == nil || o.hudWin == nil || o.hudWin.hwnd != hwnd {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	h := o.hudWin
	switch msg {
	case wmNcHitTest:
		sx, sy := unpackSignedLParamPoint(lParam)
		if h.hitZone(int(sx)-h.winX, int(sy)-h.winY) != 0 {
			return htClient
		}
		return htTransparent
	case wmLButtonDown:
		if z := h.cursorZone(); z != 0 {
			h.pressing, h.pressZone = true, z
			procSetCapture.Call(h.hwnd)
		}
		return 0
	case wmLButtonUp:
		wasPress, dz := h.pressing, h.pressZone
		h.pressing, h.pressZone = false, 0
		procReleaseCapture.Call()
		if wasPress && dz != 0 && h.cursorZone() == dz {
			act := 1
			if dz == 1 {
				act = 2
			}
			o.onHUDAction(act, h.revision)
		}
		return 0
	case wmCaptureChanged:
		h.pressing, h.pressZone = false, 0
		return 0
	case wmRButtonUp:
		if h.cursorZone() != 0 {
			o.onHUDAction(2, h.revision)
		}
		return 0
	case wmDestroy:
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (h *winHUDWindow) present(
	vm HUDViewModel, prim *FleetMember, pose PetPose, bounds logicalBounds,
	dpi float64, glass winGlassPalette, fonts *winDPIFontSet,
) {
	if h == nil || h.hwnd == 0 || h.host == nil {
		return
	}
	if !vm.IsVisible() {
		h.hide()
		return
	}
	var fontMain, fontSm uintptr
	if fonts != nil {
		fontMain, fontSm = fonts.fontMain, fonts.fontSm
	}
	o := h.host
	sc := func(pt float64) int { return max(1, int(math.Round(pt*dpi))) }
	pad, bouncePx := sc(14), 0
	if vm.Animating {
		u := clampFloat(vm.EntranceProgress, 0, 1) - 1.0
		bouncePx = int(math.Round((1.0 - (1.0 + 2.1*u*u*u + 1.1*u*u)) * 6.0 * dpi))
	}
	catL, catT, catR, catB := bounds.left, bounds.top, bounds.right, bounds.bottom
	if !bounds.valid {
		catL, catT, catR, catB = pose.DrawLeft, pose.DrawTop, pose.DrawLeft+float64(pose.DrawW), pose.DrawTop+float64(pose.DrawH)
	}
	primDispID := ""
	if prim != nil {
		primDispID = prim.EffectiveDisplayID
	}
	wl, wt, wr, wb := resolveHUDWorkAreaLogical(o.getMonitorsSnapshot(), primDispID, pose.HeadX, pose.HeadTopY, dpi)

	showClose, pal := vm.ShowsCloseButton(), glass
	var boxW, boxH, cornerRad, titleW, bodyW, bodyH, hintW, bubTextH, dotLead int
	var pillLabel string

	switch vm.Variant {
	case HUDVariantPill:
		pillLabel, boxH, cornerRad = vm.PillText, max(22, sc(24)), sc(12)
		boxW = clampInt(sc(32)+min(sc(136), o.measureText(fontSm, pillLabel)), sc(54), sc(220))
	case HUDVariantBubble:
		if vm.ShowBubbleDot {
			dotLead = sc(11)
		}
		var tw int
		tw, bubTextH = o.measureMultilineText(fontMain, vm.BubbleText, sc(188)-dotLead)
		boxW, boxH, cornerRad = clampInt(tw+sc(22)+dotLead, sc(54), sc(210)), max(sc(28), bubTextH+sc(14)), sc(11)
	case HUDVariantAttention:
		p := vm.Palette
		pal = winGlassPalette{
			isDark: p.IsDark, fillR: p.Bg.R, fillG: p.Bg.G, fillB: p.Bg.B, fillA: 246,
			borderR: p.Border.R, borderG: p.Border.G, borderB: p.Border.B, borderA: 255,
			textR: p.Text.R, textG: p.Text.G, textB: p.Text.B,
			shadowOffY: glass.shadowOffY, shadowSpread: glass.shadowSpread, shadowAlpha: glass.shadowAlpha,
		}
		if vm.CollapsedToPill {
			pillLabel = vm.Title
			if vm.UnlockHint != "" {
				pillLabel += " · " + vm.UnlockHint
			}
			titleW = min(sc(206), o.measureText(fontSm, pillLabel))
			boxW, boxH, cornerRad = max(sc(96), sc(31)+titleW), max(24, sc(26)), sc(13)
		} else {
			maxBody, reserveR := sc(210), 0
			if showClose {
				reserveR = sc(28)
			}
			titleW = min(maxBody-sc(11)-reserveR, o.measureText(fontSm, vm.Title))
			if vm.Body != "" {
				bodyW, bodyH = o.measureMultilineText(fontMain, vm.Body, maxBody)
			}
			hintExtraH := 0
			if vm.UnlockHint != "" {
				hintW, hintExtraH = min(maxBody, o.measureText(fontSm, vm.UnlockHint)), sc(22)
			}
			innerW := clampInt(max(sc(132), sc(11)+titleW+reserveR, bodyW, hintW), sc(132), maxBody)
			boxW, boxH, cornerRad = innerW+sc(22), sc(42)+bodyH+hintExtraH, sc(12)
		}
	default:
		h.hide()
		return
	}

	probeH := boxH
	if vm.Variant == HUDVariantBubble {
		probeH += sc(5)
	}
	pl := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: pose.HeadX, HeadTopY: pose.HeadTopY, CatLeft: catL, CatTop: catT, CatRight: catR, CatBottom: catB,
		WorkLeft: wl, WorkTop: wt, WorkRight: wr, WorkBottom: wb,
		Width: physToLogical(float64(boxW), dpi), Height: physToLogical(float64(probeH), dpi), IsAttention: vm.IsAttention(),
	})
	tailH := 0
	if vm.Variant == HUDVariantBubble && pl.ShowTail {
		tailH = sc(5)
	}
	wx, wy := logicalToPhysInt(pl.X, dpi)-pad, logicalToPhysInt(pl.Y, dpi)-pad
	ww, wh := boxW+pad*2, boxH+tailH+pad*2+sc(8)

	vmCmp := vm
	vmCmp.EntranceProgress = 0
	key := winHUDRenderKey{wx: wx, wy: wy, ww: ww, wh: wh, bouncePx: bouncePx, dpiKey: discreteDPIKey(dpi), isDark: glass.isDark, vm: vmCmp}
	h.variant, h.locked, h.showClose, h.revision = vm.Variant, vm.ClickThrough && vm.IsAttention(), showClose, vm.Revision
	h.setClickThrough(vm.ClickThrough)
	if h.visible && h.hasLastKey && key == h.lastKey {
		return
	}
	curW, curH := 0, 0
	if h.canvas != nil {
		curW, curH = h.canvas.w, h.canvas.h
	}
	if h.canvas == nil || shouldReallocHUDCanvas(curW, curH, ww, wh) {
		if h.canvas != nil {
			h.canvas.destroy()
		}
		h.canvas = newDIBSurface(quantizeHUDCanvasSide(ww), quantizeHUDCanvasSide(wh))
	}
	if !h.canvas.valid() {
		return
	}
	h.lastKey, h.hasLastKey = key, true
	h.winX, h.winY, h.winW, h.winH = wx, wy, ww, wh
	clear(h.canvas.pixels[:min(wh, h.canvas.h)*h.canvas.w*4])

	ox, oy, dotD := pad, clampInt(pad+bouncePx, 2, max(2, pad+sc(8))), max(6, sc(6.5))
	tailCX := clampInt(ox+logicalToPhysInt(pl.TailX, dpi), ox+sc(16), ox+boxW-sc(16))
	drawHUDCapsule(h.canvas, ox, oy, boxW, boxH, cornerRad, pal, tailH, tailCX, sc(5))
	h.cardRect, h.closeRect = winRect{}, winRect{}
	drawPillRow := func(dot HUDColorRGB, tr, tg, tb uint8, txOff, padR int) {
		drawSurfaceCircle(h.canvas, ox+sc(10)+dotD/2, oy+boxH/2, float64(dotD)*0.5, dot.R, dot.G, dot.B, 255)
		o.renderTextToSurface(h.canvas, fontSm, pillLabel, ox+txOff, oy, boxW-padR, boxH, tr, tg, tb, 255, false, false)
	}

	switch vm.Variant {
	case HUDVariantPill:
		drawPillRow(vm.PillDot, pal.textR, pal.textG, pal.textB, sc(22), sc(30))
	case HUDVariantBubble:
		if vm.ShowBubbleDot {
			dotCY := oy + boxH/2
			if boxH > sc(36) {
				dotCY = oy + sc(14)
			}
			drawSurfaceCircle(h.canvas, ox+sc(11)+dotD/2, dotCY, float64(dotD)*0.5, vm.PillDot.R, vm.PillDot.G, vm.PillDot.B, 255)
		}
		o.renderTextToSurface(
			h.canvas, fontMain, vm.BubbleText, ox+sc(11)+dotLead, oy+max(sc(5), (boxH-bubTextH)/2),
			boxW-sc(22)-dotLead, max(bubTextH+sc(6), boxH-sc(6)), pal.textR, pal.textG, pal.textB, 255, !vm.ShowBubbleDot, true,
		)
	case HUDVariantAttention:
		p := vm.Palette
		h.cardRect = winRect{Left: int32(ox), Top: int32(oy), Right: int32(ox + boxW), Bottom: int32(oy + boxH)}
		if vm.CollapsedToPill {
			drawPillRow(p.Dot, p.Text.R, p.Text.G, p.Text.B, sc(21), sc(31))
		} else {
			topH, padX, padTop := sc(22), sc(11), sc(7)
			drawSurfaceCircle(h.canvas, ox+padX+dotD/2, oy+padTop+topH/2, float64(dotD)*0.5, p.Dot.R, p.Dot.G, p.Dot.B, 255)
			o.renderTextToSurface(h.canvas, fontSm, vm.Title, ox+padX+sc(11), oy+padTop, titleW+sc(6), topH, p.Text.R, p.Text.G, p.Text.B, 255, false, false)
			if showClose {
				btnSz, bx, by := sc(22), ox+boxW-padX-sc(20), oy+padTop
				h.closeRect = winRect{Left: int32(bx), Top: int32(by), Right: int32(bx + btnSz), Bottom: int32(by + btnSz)}
				drawHUDCloseX(h.canvas, bx+btnSz/2, by+btnSz/2, max(3, sc(4)), p.Text, 200)
			}
			curY, innerW := oy+padTop+topH+sc(3), boxW-padX*2
			if vm.Body != "" && bodyH > 0 {
				o.renderTextToSurface(h.canvas, fontMain, vm.Body, ox+padX, curY, innerW, bodyH+sc(6), p.Text.R, p.Text.G, p.Text.B, 255, false, true)
				curY += bodyH
			}
			if vm.UnlockHint != "" {
				o.renderTextToSurface(h.canvas, fontSm, vm.UnlockHint, ox+padX, curY+sc(3), innerW, sc(22), p.Text.R, p.Text.G, p.Text.B, 196, false, false)
			}
		}
	}

	presentLayeredDC(h.hwnd, wx, wy, ww, wh, h.canvas.dc)
	if !h.visible {
		h.visible = true
		procShowWindow.Call(h.hwnd, swShowNoActivate)
	}
}

func drawHUDCloseX(s *dibSurface, cx, cy, half int, c HUDColorRGB, a uint8) {
	lim := float64(half) + 1.0
	for dy := -half - 2; dy <= half+2; dy++ {
		for dx := -half - 2; dx <= half+2; dx++ {
			fx, fy := float64(dx), float64(dy)
			if math.Abs(fx) <= lim && math.Abs(fy) <= lim {
				if cov := clampFloat(1.15-math.Min(math.Abs(fx-fy), math.Abs(fx+fy))*0.7071, 0, 1); cov > 0 {
					blendSurfacePixel(s, cx+dx, cy+dy, c.R, c.G, c.B, uint8(math.Round(cov*float64(a))))
				}
			}
		}
	}
}

func drawHUDCapsule(s *dibSurface, x, y, w, h, radius int, pal winGlassPalette, tailH, tailCX, halfBasePx int) {
	if w <= 0 || h <= 0 || !s.valid() {
		return
	}
	rad, sp, halfBase := float64(min(radius, w/2, h/2)), pal.shadowSpread, float64(max(4, halfBasePx))
	sdfRect := func(lx, ly float64) float64 {
		return math.Hypot(math.Max(0, math.Max(rad-lx, lx-(float64(w)-rad))), math.Max(0, math.Max(rad-ly, ly-(float64(h)-rad)))) - rad
	}
	y0, y1 := max(0, min(y, y+pal.shadowOffY-sp)), min(s.h, max(y+h+tailH, y+pal.shadowOffY+h+tailH+sp))
	for py := y0; py < y1; py++ {
		ly, sly, inY := float64(py-y)+0.5, float64(py-(y+pal.shadowOffY))+0.5, py >= y && py < y+h+tailH
		for px := max(0, x-sp); px < min(s.w, x+w+sp); px++ {
			lx := float64(px-x) + 0.5
			if sp > 0 && pal.shadowAlpha > 0 {
				if dist := sdfRect(lx, sly); dist > 0 && dist < float64(sp) {
					t := 1.0 - dist/float64(sp)
					blendSurfacePixel(s, px, py, 10, 12, 16, uint8(math.Round(t*t*float64(pal.shadowAlpha))))
				}
			}
			if inY && px >= x && px < x+w {
				sdf := sdfRect(lx, ly)
				if tailH > 0 && ly >= float64(h)-1.0 {
					tProg := clampFloat((ly-float64(h))/float64(max(1, tailH)), 0, 1)
					sdf = math.Min(sdf, math.Max(math.Abs(float64(px)-float64(tailCX))-halfBase*(1.0-tProg), ly-float64(h+tailH)))
				}
				if fc := clampFloat(0.5-sdf, 0, 1); fc > 0 {
					blendSurfacePixel(s, px, py, pal.fillR, pal.fillG, pal.fillB, uint8(math.Round(fc*float64(pal.fillA))))
					if bc := clampFloat(1.0-math.Abs(sdf+0.5), 0, 1); bc > 0 {
						blendSurfacePixel(s, px, py, pal.borderR, pal.borderG, pal.borderB, uint8(math.Round(bc*float64(pal.borderA))))
					}
				}
			}
		}
	}
}
