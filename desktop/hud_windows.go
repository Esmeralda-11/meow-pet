//go:build windows

package main

import (
	"fmt"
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

	hudWndClassOnce     sync.Once
	hudWndProcCallback  uintptr
	hostEnumOnce        sync.Once
	enumHostWndCallback uintptr
	hostEnumMu          sync.Mutex
	activeHostEnum      *hostEnumQuery
)

const (
	sndAsync          = 0x0001
	sndNodefault      = 0x0002
	sndMemory         = 0x0004
	swRestore         = 9
	processQueryLim   = 0x1000
	hudCanvasQuantize = 64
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

func enumHostWindowProc(hwnd, _ uintptr) uintptr {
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
	var wndPID uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wndPID)))
	runtime.KeepAlive(&wndPID)
	if int(wndPID) <= 0 || int(wndPID) == q.selfPID {
		return 1
	}
	if q.targetPID > 0 && int(wndPID) == q.targetPID {
		q.bestHwnd = hwnd
		q.bestRank = -1
		return 0
	}
	if len(q.lowerExes) > 0 && q.bestRank > 0 {
		if exe := queryProcessExeBase(wndPID); exe != "" {
			for i, cand := range q.lowerExes {
				if i < q.bestRank && exe == cand {
					q.bestHwnd = hwnd
					q.bestRank = i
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
	hostEnumOnce.Do(func() {
		enumHostWndCallback = syscall.NewCallback(enumHostWindowProc)
	})
	lowers := make([]string, 0, len(processNames))
	for _, n := range processNames {
		if s := strings.ToLower(strings.TrimSpace(n)); s != "" {
			lowers = append(lowers, s)
		}
	}
	if targetPID <= 1 && len(lowers) == 0 {
		return false
	}
	hostEnumMu.Lock()
	q := &hostEnumQuery{
		selfPID:   os.Getpid(),
		targetPID: targetPID,
		bestRank:  len(lowers) + 1,
		lowerExes: lowers,
	}
	activeHostEnum = q
	procEnumWindows.Call(enumHostWndCallback, 0)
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
	quantized := ((need + hudCanvasQuantize - 1) / hudCanvasQuantize) * hudCanvasQuantize
	return clampInt(quantized, hudCanvasQuantize, maxOverlayCanvasSide)
}

func shouldReallocHUDCanvas(curW, curH, needW, needH int) bool {
	if curW <= 0 || curH <= 0 || needW > curW || needH > curH {
		return true
	}
	qW := quantizeHUDCanvasSide(needW)
	qH := quantizeHUDCanvasSide(needH)
	return curW > qW+hudCanvasQuantize || curH > qH+hudCanvasQuantize
}

func resolveHUDWorkAreaLogical(mons []winMonitor, effectiveDisplayID string, headX, headTopY, dpi float64) (wl, wt, wr, wb float64) {
	if want := strings.TrimSpace(effectiveDisplayID); want != "" {
		if mon, ok := findMonitorByID(mons, want); ok {
			d := mon.toDisplayRect()
			return d.Left, d.Top, d.Right, d.Bottom
		}
	}
	if len(mons) > 0 {
		mon := findMonitorForPhysPoint(mons, int32(logicalToPhysInt(headX, dpi)), int32(logicalToPhysInt(headTopY, dpi)))
		d := mon.toDisplayRect()
		return d.Left, d.Top, d.Right, d.Bottom
	}
	rc := getMonitorWorkAreaForPoint(int32(logicalToPhysInt(headX, dpi)), int32(logicalToPhysInt(headTopY, dpi)))
	return physRectToLogical(rc.Left, rc.Top, rc.Right, rc.Bottom, dpi)
}

type winHUDWindow struct {
	host                                    *OverlayHost
	hwnd                                    uintptr
	canvas                                  *dibSurface
	winX, winY, winW, winH, pressZone       int
	visible, locked, isAttention, showClose bool
	clickThrough, pressingBubble            bool
	revision                                uint64
	cardRect, closeRect                     winRect
	lastHash                                string
}

func newWinHUDWindow(host *OverlayHost) *winHUDWindow {
	if host == nil || host.hInst == 0 {
		return nil
	}
	cls, _ := syscall.UTF16PtrFromString("MeowPetHUDOverlayClass")
	hudWndClassOnce.Do(func() {
		hudWndProcCallback = syscall.NewCallback(hudWndProc)
		cur, _, _ := procLoadCursorW.Call(0, 32512)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   hudWndProcCallback,
			hInstance:     host.hInst,
			hCursor:       cur,
			lpszClassName: cls,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(&wc)
		runtime.KeepAlive(cls)
	})
	title, _ := syscall.UTF16PtrFromString("MeowPetHUD")
	ex := uintptr(wsExLayered | wsExTopmost | wsExToolWindow | wsExNoActivate | wsExTransparent)
	hwnd, _, _ := procCreateWindowExW.Call(
		ex,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		uintptr(wsPopup),
		0, 0, 64, 64,
		0, 0, host.hInst, 0,
	)
	runtime.KeepAlive(cls)
	runtime.KeepAlive(title)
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
	h.pressingBubble = false
	h.pressZone = 0
	h.lastHash = ""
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
	nextEx := ex &^ wsExTransparent
	if ct {
		nextEx = ex | wsExTransparent
	}
	procSetWindowLongPtrW.Call(h.hwnd, gwlExStyle, nextEx)
}

func ptInWinRect(x, y int, rc winRect) bool {
	return int32(x) >= rc.Left && int32(x) < rc.Right && int32(y) >= rc.Top && int32(y) < rc.Bottom
}

func (h *winHUDWindow) hitZone(cx, cy int) int {
	if !h.visible || h.locked || !h.isAttention || !ptInWinRect(cx, cy, h.cardRect) {
		return 0
	}
	if h.showClose && ptInWinRect(cx, cy, h.closeRect) {
		return 1
	}
	return 2
}

func (h *winHUDWindow) cursorClientPos() (int, int, bool) {
	pt, ok := getCursorScreenPos()
	return int(pt.X) - h.winX, int(pt.Y) - h.winY, ok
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
		if cx, cy, ok := h.cursorClientPos(); ok {
			if z := h.hitZone(cx, cy); z != 0 {
				h.pressingBubble = true
				h.pressZone = z
				procSetCapture.Call(h.hwnd)
			}
		}
		return 0
	case wmLButtonUp:
		wasPress, dz := h.pressingBubble, h.pressZone
		h.pressingBubble = false
		h.pressZone = 0
		procReleaseCapture.Call()
		if wasPress && dz != 0 {
			if cx, cy, ok := h.cursorClientPos(); ok && h.hitZone(cx, cy) == dz {
				action := 1
				if dz == 1 {
					action = 2
				}
				o.onHUDAction(action, h.revision)
			}
		}
		return 0
	case wmCaptureChanged:
		h.pressingBubble = false
		h.pressZone = 0
		return 0
	case wmRButtonUp:
		if cx, cy, ok := h.cursorClientPos(); ok && h.hitZone(cx, cy) != 0 {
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
	vm HUDViewModel,
	prim *FleetMember,
	pose PetPose,
	bounds logicalBounds,
	dpi float64,
	glass winGlassPalette,
	fonts *winDPIFontSet,
) {
	if h == nil || h.hwnd == 0 || h.host == nil {
		return
	}
	if !vm.Visible || vm.Mode == HUDModeNone {
		h.hide()
		return
	}
	var fontMain, fontSm uintptr
	if fonts != nil {
		fontMain = fonts.fontMain
		fontSm = fonts.fontSm
	}
	o := h.host
	sc := func(pt float64) int {
		return maxInt(1, int(math.Round(pt*dpi)))
	}
	pad := sc(14)
	bouncePx := 0
	if vm.Animating {
		u := clampFloat(vm.EntranceProgress, 0, 1) - 1.0
		bouncePx = int(math.Round((1.0 - (1.0 + 2.1*u*u*u + 1.1*u*u)) * 6.0 * dpi))
	}
	catL, catT, catR, catB := bounds.left, bounds.top, bounds.right, bounds.bottom
	if !bounds.valid {
		catL = pose.DrawLeft
		catT = pose.DrawTop
		catR = pose.DrawLeft + float64(pose.DrawW)
		catB = pose.DrawTop + float64(pose.DrawH)
	}
	primDispID := ""
	if prim != nil {
		primDispID = prim.EffectiveDisplayID
	}
	wl, wt, wr, wb := resolveHUDWorkAreaLogical(o.getMonitorsSnapshot(), primDispID, pose.HeadX, pose.HeadTopY, dpi)

	var contentW, contentH, titleW, bodyW, bodyH, hintW, pillW, pillH, bubW, bubH, bubTextH int
	if vm.Mode == HUDModeAttention {
		if vm.CollapsedToPill {
			txt := vm.Title
			if vm.UnlockHint != "" {
				txt = vm.Title + " · " + vm.UnlockHint
			}
			titleW = minInt(sc(206), o.measureText(fontSm, txt))
			contentW = maxInt(sc(96), sc(10)*2+sc(11)+titleW)
			contentH = maxInt(24, sc(26))
		} else {
			maxBody := sc(210)
			reserveR := 0
			if vm.ShowCloseButton {
				reserveR = sc(28)
			}
			titleW = minInt(maxBody-sc(11)-reserveR, o.measureText(fontSm, vm.Title))
			if vm.Body != "" {
				bodyW, bodyH = o.measureMultilineText(fontMain, vm.Body, maxBody)
			}
			if vm.UnlockHint != "" {
				hintW = minInt(maxBody, o.measureText(fontSm, vm.UnlockHint))
			}
			innerW := clampInt(maxInt(sc(132), maxInt(sc(11)+titleW+reserveR, maxInt(bodyW, hintW))), sc(132), maxBody)
			hintExtraH := 0
			if hintW > 0 {
				hintExtraH = sc(22)
			}
			contentW = innerW + sc(11)*2
			contentH = sc(7) + sc(22) + sc(3) + bodyH + hintExtraH + sc(10)
		}
	} else if vm.ShowBubble {
		dotLead := 0
		if vm.ShowBubbleDot {
			dotLead = sc(11)
		}
		tw, th := o.measureMultilineText(fontMain, vm.BubbleText, sc(210)-sc(22)-dotLead)
		bubTextH = th
		bubW = clampInt(tw+sc(22)+dotLead, sc(54), sc(210))
		bubH = maxInt(sc(28), th+sc(14))
		contentW = bubW
		contentH = bubH + sc(5)
	} else if vm.ShowPill {
		pillH = maxInt(22, sc(24))
		pillW = clampInt(sc(20)+sc(12)+minInt(sc(136), o.measureText(fontSm, vm.PillText)), sc(54), sc(220))
		contentW = pillW
		contentH = pillH
	}

	pl := ComputeHUDPlacement(HUDPlacementInput{
		HeadX:       pose.HeadX,
		HeadTopY:    pose.HeadTopY,
		CatLeft:     catL,
		CatTop:      catT,
		CatRight:    catR,
		CatBottom:   catB,
		WorkLeft:    wl,
		WorkTop:     wt,
		WorkRight:   wr,
		WorkBottom:  wb,
		Width:       physToLogical(float64(contentW), dpi),
		Height:      physToLogical(float64(contentH), dpi),
		IsAttention: vm.Mode == HUDModeAttention,
	})
	tailH := 0
	if vm.Mode == HUDModeNormal && vm.ShowBubble {
		if pl.ShowTail {
			tailH = sc(5)
		} else {
			contentH -= sc(5)
		}
	}
	wx := logicalToPhysInt(pl.X, dpi) - pad
	wy := logicalToPhysInt(pl.Y, dpi) - pad
	ww := contentW + pad*2
	wh := contentH + pad*2 + sc(8)
	hash := fmt.Sprintf(
		"%d:%d:%d:%d|%d:%v:%v:%v:%v:%d|%s|%s|%s|%s|%s|%v|%d|%d:%d:%d|%.2f",
		wx, wy, ww, wh, vm.Mode, vm.CollapsedToPill, vm.ShowCloseButton, vm.ClickThrough, vm.ShowBubbleDot, bouncePx,
		vm.AlertLevel, vm.Title, vm.Body, vm.UnlockHint, vm.PillText+vm.BubbleText, glass.isDark, vm.Revision,
		vm.PillDot.R, vm.PillDot.G, vm.PillDot.B, dpi,
	)
	h.locked = vm.ClickThrough && vm.Mode == HUDModeAttention
	h.isAttention = vm.Mode == HUDModeAttention
	h.showClose = vm.ShowCloseButton
	h.revision = vm.Revision
	h.setClickThrough(vm.ClickThrough)
	if h.visible && hash == h.lastHash {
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
	h.lastHash = hash
	h.winX = wx
	h.winY = wy
	h.winW = ww
	h.winH = wh
	clearRows := minInt(wh, h.canvas.h)
	clear(h.canvas.pixels[:clearRows*h.canvas.w*4])

	ox := pad
	oy := clampInt(pad+bouncePx, 2, maxInt(2, pad+sc(8)))
	dotD := maxInt(6, sc(6.5))
	if vm.Mode == HUDModeAttention {
		p := vm.Palette
		cPal := winGlassPalette{
			isDark:       p.IsDark,
			fillR:        p.Bg.R,
			fillG:        p.Bg.G,
			fillB:        p.Bg.B,
			fillA:        246,
			borderR:      p.Border.R,
			borderG:      p.Border.G,
			borderB:      p.Border.B,
			borderA:      255,
			textR:        p.Text.R,
			textG:        p.Text.G,
			textB:        p.Text.B,
			shadowOffY:   glass.shadowOffY,
			shadowSpread: glass.shadowSpread,
			shadowAlpha:  glass.shadowAlpha,
		}
		cornerRad := sc(12.0)
		if vm.CollapsedToPill {
			cornerRad = sc(13.0)
		}
		drawHUDCapsule(h.canvas, ox, oy, contentW, contentH, cornerRad, cPal, 0, 0, sc(5))
		h.cardRect = winRect{Left: int32(ox), Top: int32(oy), Right: int32(ox + contentW), Bottom: int32(oy + contentH)}
		h.closeRect = winRect{}
		if vm.CollapsedToPill {
			txt := vm.Title
			if vm.UnlockHint != "" {
				txt = vm.Title + " · " + vm.UnlockHint
			}
			drawSurfaceCircle(h.canvas, ox+sc(10)+dotD/2, oy+contentH/2, float64(dotD)*0.5, p.Dot.R, p.Dot.G, p.Dot.B, 255)
			o.renderTextToSurface(h.canvas, fontSm, txt, ox+sc(21), oy, contentW-sc(31), contentH, p.Text.R, p.Text.G, p.Text.B, 255, false, false)
		} else {
			topH, padX, padTop := sc(22), sc(11), sc(7)
			drawSurfaceCircle(h.canvas, ox+padX+dotD/2, oy+padTop+topH/2, float64(dotD)*0.5, p.Dot.R, p.Dot.G, p.Dot.B, 255)
			o.renderTextToSurface(h.canvas, fontSm, vm.Title, ox+padX+sc(11), oy+padTop, titleW+sc(6), topH, p.Text.R, p.Text.G, p.Text.B, 255, false, false)
			if vm.ShowCloseButton {
				btnSz := sc(22)
				bx := ox + contentW - padX - sc(20)
				by := oy + padTop
				h.closeRect = winRect{Left: int32(bx), Top: int32(by), Right: int32(bx + btnSz), Bottom: int32(by + btnSz)}
				drawHUDCloseX(h.canvas, bx+btnSz/2, by+btnSz/2, maxInt(3, sc(4)), p.Text.R, p.Text.G, p.Text.B, 200)
			}
			curY := oy + padTop + topH + sc(3)
			innerW := contentW - padX*2
			if vm.Body != "" && bodyH > 0 {
				o.renderTextToSurface(h.canvas, fontMain, vm.Body, ox+padX, curY, innerW, bodyH+sc(6), p.Text.R, p.Text.G, p.Text.B, 255, false, true)
				curY += bodyH
			}
			if vm.UnlockHint != "" {
				o.renderTextToSurface(h.canvas, fontSm, vm.UnlockHint, ox+padX, curY+sc(3), innerW, sc(22), p.Text.R, p.Text.G, p.Text.B, 196, false, false)
			}
		}
	} else if vm.ShowBubble {
		h.cardRect = winRect{}
		h.closeRect = winRect{}
		dotLead := 0
		if vm.ShowBubbleDot {
			dotLead = sc(11)
		}
		tcx := clampInt(ox+logicalToPhysInt(pl.TailX, dpi), ox+sc(16), ox+bubW-sc(16))
		drawHUDCapsule(h.canvas, ox, oy, bubW, bubH, sc(11), glass, tailH, tcx, sc(5))
		if vm.ShowBubbleDot {
			dotCY := oy + bubH/2
			if bubH > sc(36) {
				dotCY = oy + sc(14)
			}
			drawSurfaceCircle(h.canvas, ox+sc(11)+dotD/2, dotCY, float64(dotD)*0.5, vm.PillDot.R, vm.PillDot.G, vm.PillDot.B, 255)
		}
		textTop := oy + maxInt(sc(5), (bubH-bubTextH)/2)
		textDrawH := maxInt(bubTextH+sc(6), bubH-sc(6))
		o.renderTextToSurface(
			h.canvas,
			fontMain,
			vm.BubbleText,
			ox+sc(11)+dotLead,
			textTop,
			bubW-sc(22)-dotLead,
			textDrawH,
			glass.textR,
			glass.textG,
			glass.textB,
			255,
			!vm.ShowBubbleDot,
			true,
		)
	} else if vm.ShowPill {
		h.cardRect = winRect{}
		h.closeRect = winRect{}
		drawHUDCapsule(h.canvas, ox, oy, pillW, pillH, sc(12), glass, 0, 0, sc(5))
		drawSurfaceCircle(h.canvas, ox+sc(10)+dotD/2, oy+pillH/2, float64(dotD)*0.5, vm.PillDot.R, vm.PillDot.G, vm.PillDot.B, 255)
		o.renderTextToSurface(h.canvas, fontSm, vm.PillText, ox+sc(22), oy, pillW-sc(30), pillH, glass.textR, glass.textG, glass.textB, 255, false, false)
	}

	screenDC, _, _ := procGetDC.Call(0)
	ptDst := winPoint{X: int32(wx), Y: int32(wy)}
	sz := winSize{CX: int32(ww), CY: int32(wh)}
	ptSrc := winPoint{X: 0, Y: 0}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: 1}
	procUpdateLayeredWindow.Call(
		h.hwnd,
		screenDC,
		uintptr(unsafe.Pointer(&ptDst)),
		uintptr(unsafe.Pointer(&sz)),
		h.canvas.dc,
		uintptr(unsafe.Pointer(&ptSrc)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
	runtime.KeepAlive(&ptDst)
	runtime.KeepAlive(&sz)
	runtime.KeepAlive(&ptSrc)
	runtime.KeepAlive(&blend)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
	if !h.visible {
		h.visible = true
		procShowWindow.Call(h.hwnd, swShowNoActivate)
	}
}

func drawHUDCloseX(s *dibSurface, cx, cy, half int, r, g, b, a uint8) {
	rad := float64(half)
	for dy := -half - 2; dy <= half+2; dy++ {
		for dx := -half - 2; dx <= half+2; dx++ {
			fx, fy := float64(dx), float64(dy)
			if math.Abs(fx) <= rad+1.0 && math.Abs(fy) <= rad+1.0 {
				if cov := clampFloat(1.15-math.Min(math.Abs(fx-fy), math.Abs(fx+fy))*0.7071, 0, 1); cov > 0 {
					blendSurfacePixel(s, cx+dx, cy+dy, r, g, b, uint8(math.Round(cov*float64(a))))
				}
			}
		}
	}
}

func drawHUDCapsule(s *dibSurface, x, y, w, h, radius int, pal winGlassPalette, tailH, tailCX, halfBasePx int) {
	if w <= 0 || h <= 0 || !s.valid() {
		return
	}
	rad := float64(minInt(radius, minInt(w/2, h/2)))
	sp := pal.shadowSpread
	sdfRect := func(lx, ly float64) float64 {
		return math.Hypot(math.Max(0, math.Max(rad-lx, lx-(float64(w)-rad))), math.Max(0, math.Max(rad-ly, ly-(float64(h)-rad)))) - rad
	}
	if sp > 0 && pal.shadowAlpha > 0 {
		for py := maxInt(0, y+pal.shadowOffY-sp); py < minInt(s.h, y+pal.shadowOffY+h+tailH+sp); py++ {
			ly := float64(py-(y+pal.shadowOffY)) + 0.5
			for px := maxInt(0, x-sp); px < minInt(s.w, x+w+sp); px++ {
				if dist := sdfRect(float64(px-x)+0.5, ly); dist > 0 && dist < float64(sp) {
					t := 1.0 - dist/float64(sp)
					blendSurfacePixel(s, px, py, 10, 12, 16, uint8(math.Round(t*t*float64(pal.shadowAlpha))))
				}
			}
		}
	}
	halfBase := float64(maxInt(4, halfBasePx))
	for py := maxInt(0, y); py < minInt(s.h, y+h+tailH); py++ {
		ly := float64(py-y) + 0.5
		for px := maxInt(0, x); px < minInt(s.w, x+w); px++ {
			sdf := sdfRect(float64(px-x)+0.5, ly)
			if tailH > 0 && ly >= float64(h)-1.0 {
				tProg := clampFloat((ly-float64(h))/float64(maxInt(1, tailH)), 0, 1)
				sdf = math.Min(sdf, math.Max(math.Abs(float64(px)-float64(tailCX))-halfBase*(1.0-tProg), ly-float64(h+tailH)))
			}
			if fillCov := clampFloat(0.5-sdf, 0, 1); fillCov > 0 {
				blendSurfacePixel(s, px, py, pal.fillR, pal.fillG, pal.fillB, uint8(math.Round(fillCov*float64(pal.fillA))))
				if bCov := clampFloat(1.0-math.Abs(sdf+0.5), 0, 1); bCov > 0 {
					blendSurfacePixel(s, px, py, pal.borderR, pal.borderG, pal.borderB, uint8(math.Round(bCov*float64(pal.borderA))))
				}
			}
		}
	}
}
