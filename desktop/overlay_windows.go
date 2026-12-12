//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	procSetProcessDpiAwareness        = shcore.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor              = shcore.NewProc("GetDpiForMonitor")
	procGetDeviceCaps                 = gdi32.NewProc("GetDeviceCaps")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procShowWindow               = user32.NewProc("ShowWindow")
	procUpdateLayeredWindow      = user32.NewProc("UpdateLayeredWindow")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procSystemParametersInfoW    = user32.NewProc("SystemParametersInfoW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procSetTimer                 = user32.NewProc("SetTimer")
	procKillTimer                = user32.NewProc("KillTimer")
	procSetCapture               = user32.NewProc("SetCapture")
	procReleaseCapture           = user32.NewProc("ReleaseCapture")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procGetDoubleClickTime       = user32.NewProc("GetDoubleClickTime")
	procRegisterHotKey           = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey         = user32.NewProc("UnregisterHotKey")
	procLoadCursorW              = user32.NewProc("LoadCursorW")
	procLoadIconW                = user32.NewProc("LoadIconW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsZoomed                 = user32.NewProc("IsZoomed")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procDrawTextW                = user32.NewProc("DrawTextW")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procCreateFontW        = gdi32.NewProc("CreateFontW")
	procGetTextFaceW       = gdi32.NewProc("GetTextFaceW")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")

	procGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW         = shell32.NewProc("ShellExecuteW")
	procRegGetValueW          = advapi32.NewProc("RegGetValueW")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	swHide           = 0
	swShowNormal     = 1
	swShowNoActivate = 4

	gwlExStyle = ^uintptr(19)

	wmNull           = 0x0000
	wmDestroy        = 0x0002
	wmSettingChange  = 0x001A
	wmDisplayChange  = 0x007E
	wmNcHitTest      = 0x0084
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmCaptureChanged = 0x0215
	wmDpiChanged     = 0x02E0
	wmHotKey         = 0x0312
	wmAppSync        = 0x8001
	wmAppQuit        = 0x8002
	wmAppResetPos    = 0x8003
	wmTrayCallback   = 0x8010

	htTransparent = ^uintptr(0)
	htClient      = uintptr(1)

	spiGetWorkArea          = 0x0030
	smCxSmIcon              = 49
	smXVirtualScreen        = 76
	smYVirtualScreen        = 77
	smCXVirtualScreen       = 78
	smCYVirtualScreen       = 79
	monitorDefaultToNearest = 2
	mdtEffectiveDpi         = 0
	ulwAlpha                = 0x00000002
	dibRGBColors            = 0
	biRGB                   = 0

	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14

	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtVCenter     = 0x00000004
	dtWordBreak   = 0x00000010
	dtSingleLine  = 0x00000020
	dtCalcRect    = 0x00000400
	dtNoPrefix    = 0x00000800
	dtEditControl = 0x00002000
	dtEndEllipsis = 0x00008000

	hkeyCurrentUser = uintptr(0x80000001)
	rrfRtRegDword   = uintptr(0x00000010)

	modAlt           = 0x0001
	modShift         = 0x0004
	modNoRepeat      = 0x4000
	vkW              = 0x57
	hotKeyID         = 1
	timerTickID      = 1
	timerTrayClickID = 2

	maxOverlayCanvasSide = 2800
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winPoint struct{ X, Y int32 }
type winSize struct{ CX, CY int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type blendFunction struct {
	BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte
}

type dibSurface struct {
	dc, bmp, oldBmp uintptr
	w, h            int
	pixels          []byte
}

type logicalBounds struct {
	left, top, right, bottom float64
	valid                    bool
}

func newDIBSurface(w, h int) *dibSurface {
	w = clampInt(w, 1, maxOverlayCanvasSide)
	h = clampInt(h, 1, maxOverlayCanvasSide)
	screenDC, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
	if memDC == 0 {
		return nil
	}

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(w)
	bi.bmiHeader.biHeight = int32(-h)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		if hbmp != 0 {
			procDeleteObject.Call(hbmp)
		}
		procDeleteDC.Call(memDC)
		return nil
	}
	old, _, _ := procSelectObject.Call(memDC, hbmp)
	pix := unsafe.Slice((*byte)(bits), w*h*4)
	return &dibSurface{dc: memDC, bmp: hbmp, oldBmp: old, w: w, h: h, pixels: pix}
}

func (s *dibSurface) valid() bool {
	return s != nil && s.dc != 0 && s.bmp != 0 && s.w > 0 && s.h > 0 &&
		s.w <= maxOverlayCanvasSide && s.h <= maxOverlayCanvasSide &&
		len(s.pixels) >= s.w*s.h*4
}

func (s *dibSurface) destroy() {
	if s == nil {
		return
	}
	if s.dc != 0 && s.oldBmp != 0 {
		procSelectObject.Call(s.dc, s.oldBmp)
	}
	if s.bmp != 0 {
		procDeleteObject.Call(s.bmp)
	}
	if s.dc != 0 {
		procDeleteDC.Call(s.dc)
	}
	s.dc, s.bmp, s.oldBmp, s.w, s.h, s.pixels = 0, 0, 0, 0, 0, nil
}

var (
	activeOverlayMu sync.Mutex
	activeOverlay   *OverlayHost
)

type OverlayHost struct {
	ctrl                 *AppController
	hwnd                 uintptr
	hwndAtomic           atomic.Uintptr
	hInst                uintptr
	wmTaskbarCreated     uint32
	classIcon            uintptr
	classIconOwned       bool
	trayIcon             uintptr
	trayIconOwned        bool
	trayAtlas            *SpriteAtlas
	trayIconSize         int
	trayAdded            bool
	trayClickTimerActive    bool
	pendingTrayClickPt      winPoint
	trayDblClickIgnoreUntil float64
	hotKeyRegistered     bool
	hotKeyErr            string
	dpiScaleBits         atomic.Uint64

	primaryWork winRect
	virtualRect winRect
	canvas      *dibSurface
	textBuf     *dibSurface
	fontMain    uintptr
	fontSm      uintptr

	mainBody   *CatActor
	activePack string
	activeVar  string

	lastLogicalPose   PetPose
	lastLogicalBounds logicalBounds

	draggingBody   *CatActor
	lastTick       time.Time
	timerMs        uint32
	isHidden       bool
	isLocked       bool
	stopped        atomic.Bool
	speechText     string
	speechClearAt  float64
	lastStateHash  string
	themeCheckedAt float64
	isDarkTheme    bool

	topBarMu        sync.RWMutex
	cachedTopBar    ActiveWindowTopBar
	lastPerchedHwnd uintptr
	perchAtomic     atomic.Bool
	hiddenAtomic    atomic.Bool
	stopCh          chan struct{}
	stopOnce        sync.Once
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:     ctrl,
		lastTick: time.Now(),
		stopCh:   make(chan struct{}),
	}
	o.setDPIScale(1.0)
	o.perchAtomic.Store(true)
	return o
}

func (o *OverlayHost) getDPIScale() float64 {
	if o == nil {
		return 1.0
	}
	bits := o.dpiScaleBits.Load()
	if bits == 0 {
		return 1.0
	}
	return sanitizeDPIScale(math.Float64frombits(bits))
}

func (o *OverlayHost) setDPIScale(v float64) {
	if o == nil {
		return
	}
	o.dpiScaleBits.Store(math.Float64bits(sanitizeDPIScale(v)))
}

func (o *OverlayHost) physPointToLogical(px, py int32) (float64, float64) {
	dpi := o.getDPIScale()
	return physToLogical(float64(px), dpi), physToLogical(float64(py), dpi)
}

func enableWindowsHiDPI() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		if r, _, _ := procSetProcessDpiAwarenessContext.Call(^uintptr(3)); r != 0 {
			return
		}
		if r, _, _ := procSetProcessDpiAwarenessContext.Call(^uintptr(2)); r != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		if hr, _, _ := procSetProcessDpiAwareness.Call(2); hr == 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

func queryWindowDpiScale(hwnd uintptr) float64 {
	var dpi uintptr
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		dpi, _, _ = procGetDpiForWindow.Call(hwnd)
	}
	if dpi == 0 && procGetDpiForSystem.Find() == nil {
		dpi, _, _ = procGetDpiForSystem.Call()
	}
	if dpi == 0 && procGetDeviceCaps.Find() == nil {
		dc, _, _ := procGetDC.Call(0)
		if dc != 0 {
			dpi, _, _ = procGetDeviceCaps.Call(dc, 88)
			procReleaseDC.Call(0, dc)
		}
	}
	if dpi < 72 || dpi > 480 {
		return 1.0
	}
	return sanitizeDPIScale(float64(dpi) / 96.0)
}

func (o *OverlayHost) rebuildDpiFontsWithScale(dpi float64) {
	dpi = sanitizeDPIScale(dpi)
	o.setDPIScale(dpi)
	if o.fontMain != 0 {
		procDeleteObject.Call(o.fontMain)
		o.fontMain = 0
	}
	if o.fontSm != 0 {
		procDeleteObject.Call(o.fontSm)
		o.fontSm = 0
	}
	if o.textBuf != nil {
		o.textBuf.destroy()
		o.textBuf = nil
	}
	tbW := clampInt(maxInt(460, int(math.Round(460.0*dpi))), 64, maxOverlayCanvasSide)
	tbH := clampInt(maxInt(96, int(math.Round(96.0*dpi))), 32, maxOverlayCanvasSide)
	o.textBuf = newDIBSurface(tbW, tbH)
	o.fontMain = createUIFont(maxInt(12, int(math.Round(12.5*dpi))), 500)
	o.fontSm = createUIFont(maxInt(11, int(math.Round(11.5*dpi))), 600)
	if o.textBuf.valid() {
		procSetBkMode.Call(o.textBuf.dc, 1)
		procSetTextColor.Call(o.textBuf.dc, 0x00FFFFFF)
	}
}

func (o *OverlayHost) applyDPIScale(newDPI float64) {
	newDPI = sanitizeDPIScale(newDPI)
	oldDPI := o.getDPIScale()
	needFonts := o.fontMain == 0 || o.fontSm == 0 || !o.textBuf.valid()
	if math.Abs(newDPI-oldDPI) <= 1e-4 && !needFonts {
		return
	}
	if o.mainBody != nil && math.Abs(newDPI-oldDPI) > 1e-4 {
		rescaleActorForDPIChange(o.mainBody, oldDPI, newDPI)
	}
	o.rebuildDpiFontsWithScale(newDPI)
	if o.trayAdded {
		snap := o.ctrl.StateSnapshot()
		atlas := o.ctrl.LoadAtlas(snap.Settings.PackID, snap.Settings.VariantID)
		o.syncTrayTooltipAndVisibility(snap, atlas)
	}
}

type winGlassPalette struct {
	isDark                    bool
	fillR, fillG, fillB       uint8
	fillA                     uint8
	borderR, borderG, borderB uint8
	borderA                   uint8
	textR, textG, textB       uint8
	shadowOffY, shadowSpread  int
	shadowAlpha               uint8
}

func (o *OverlayHost) currentGlassPalette(nowSec float64) winGlassPalette {
	dpi := o.getDPIScale()
	if o.themeCheckedAt == 0 || nowSec-o.themeCheckedAt >= 2.0 {
		o.themeCheckedAt = nowSec
		if procRegGetValueW.Find() == nil {
			subKey, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
			valName, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
			var lightVal uint32 = 1
			var cbData uint32 = 4
			ret, _, _ := procRegGetValueW.Call(
				hkeyCurrentUser,
				uintptr(unsafe.Pointer(subKey)),
				uintptr(unsafe.Pointer(valName)),
				rrfRtRegDword,
				0,
				uintptr(unsafe.Pointer(&lightVal)),
				uintptr(unsafe.Pointer(&cbData)),
			)
			if ret == 0 {
				o.isDarkTheme = (lightVal == 0)
			}
		}
	}
	if o.isDarkTheme {
		return winGlassPalette{
			isDark: true,
			fillR:  28, fillG: 29, fillB: 27, fillA: 224,
			borderR: 255, borderG: 255, borderB: 255, borderA: 36,
			textR: 245, textG: 246, textB: 243,
			shadowOffY:   maxInt(2, int(math.Round(3.0*dpi))),
			shadowSpread: maxInt(4, int(math.Round(5.0*dpi))),
			shadowAlpha:  68,
		}
	}
	return winGlassPalette{
		isDark: false,
		fillR:  252, fillG: 251, fillB: 248, fillA: 230,
		borderR: 28, borderG: 28, borderB: 30, borderA: 31,
		textR: 28, textG: 28, textB: 30,
		shadowOffY:   maxInt(2, int(math.Round(2.0*dpi))),
		shadowSpread: maxInt(3, int(math.Round(4.0*dpi))),
		shadowAlpha:  26,
	}
}

func (o *OverlayHost) pollActiveWindowLoop() {
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-o.stopCh:
			return
		case <-tk.C:
			if o.stopped.Load() || o.hiddenAtomic.Load() || !o.perchAtomic.Load() {
				o.topBarMu.Lock()
				o.cachedTopBar = ActiveWindowTopBar{}
				o.lastPerchedHwnd = 0
				o.topBarMu.Unlock()
				continue
			}
			bar := o.queryActiveWindowTopBar()
			o.topBarMu.Lock()
			o.cachedTopBar = bar
			o.topBarMu.Unlock()
		}
	}
}

func shellOpenURLWin32(target string) bool {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(target)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShowNormal)
	return r > 32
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
	o.primaryWork = getPrimaryWorkArea()
	o.virtualRect = getVirtualScreenRect()

	if procRegisterWindowMessageW.Find() == nil {
		tbMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		if msgID, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsgName))); msgID != 0 {
			o.wmTaskbarCreated = uint32(msgID)
		}
	}

	className, _ := syscall.UTF16PtrFromString("MeowPetLayeredOverlayClass")
	winTitle, _ := syscall.UTF16PtrFromString("MeowPet")
	cursor, _, _ := procLoadCursorW.Call(0, 32512)
	o.classIcon, o.classIconOwned = o.loadAppIconWithOwnership(32)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(overlayWndProc),
		hInstance:     hInst,
		hIcon:         o.classIcon,
		hIconSm:       o.classIcon,
		hCursor:       cursor,
		lpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	exStyle := uintptr(wsExLayered | wsExTopmost | wsExToolWindow | wsExNoActivate)
	hwnd, _, err := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(winTitle)),
		uintptr(wsPopup), 0, 0, 256, 256, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("创建桌面悬浮窗失败: %v", err)
	}
	o.hwnd = hwnd
	o.hwndAtomic.Store(hwnd)

	initDPI := queryWindowDpiScale(o.hwnd)
	if _, monDPI, ok := queryMonitorWorkAreaAndDpiForPoint((o.primaryWork.Left+o.primaryWork.Right)/2, (o.primaryWork.Top+o.primaryWork.Bottom)/2); ok {
		initDPI = monDPI
	}
	o.rebuildDpiFontsWithScale(initDPI)

	go o.pollActiveWindowLoop()

	hkRet, _, hkErr := procRegisterHotKey.Call(o.hwnd, hotKeyID, modAlt|modShift|modNoRepeat, vkW)
	o.hotKeyRegistered = (hkRet != 0)
	if !o.hotKeyRegistered {
		o.hotKeyErr = fmt.Sprintf("注册全局穿透锁定热键 Alt+Shift+W 失败: %v", hkErr)
		fmt.Fprintln(os.Stderr, "MeowPet:", o.hotKeyErr)
	}

	o.addTrayIcon()
	o.syncFromController()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	o.cleanup()
	return nil
}

func (o *OverlayHost) closeStopCh() {
	o.stopOnce.Do(func() {
		close(o.stopCh)
	})
}

func (o *OverlayHost) cleanup() {
	o.stopped.Store(true)
	o.closeStopCh()
	if o.hwnd != 0 {
		procKillTimer.Call(o.hwnd, timerTickID)
		o.killTrayClickTimer()
		if o.hotKeyRegistered {
			procUnregisterHotKey.Call(o.hwnd, hotKeyID)
			o.hotKeyRegistered = false
		}
		o.removeTrayIcon()
		procDestroyWindow.Call(o.hwnd)
		o.hwnd = 0
		o.hwndAtomic.Store(0)
	}
	if o.canvas != nil {
		o.canvas.destroy()
		o.canvas = nil
	}
	if o.textBuf != nil {
		o.textBuf.destroy()
		o.textBuf = nil
	}
	if o.fontMain != 0 {
		procDeleteObject.Call(o.fontMain)
		o.fontMain = 0
	}
	if o.fontSm != 0 {
		procDeleteObject.Call(o.fontSm)
		o.fontSm = 0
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
	if o.stopped.Load() {
		return
	}
	if hwnd := o.hwndAtomic.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppSync, 0, 0)
	}
}

func (o *OverlayHost) RequestResetPosition() {
	if o.stopped.Load() {
		return
	}
	if hwnd := o.hwndAtomic.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppResetPos, 0, 0)
	}
}

func (o *OverlayHost) Stop() {
	if !o.stopped.CompareAndSwap(false, true) {
		return
	}
	o.closeStopCh()
	if hwnd := o.hwndAtomic.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
	}
}

func overlayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	if o.wmTaskbarCreated != 0 && uint32(msg) == o.wmTaskbarCreated {
		o.trayAdded = false
		o.addTrayIcon()
		return 0
	}
	switch msg {
	case wmNcHitTest:
		if o.isHidden || o.isLocked {
			return htTransparent
		}
		if o.draggingBody != nil {
			return htClient
		}
		sx, sy := unpackSignedLParamPoint(lParam)
		lx, ly := o.physPointToLogical(sx, sy)
		if !o.hitTestActorOpaque(lx, ly) {
			return htTransparent
		}
		return htClient
	case wmTimer:
		if wParam == timerTickID {
			o.onTick()
		} else if wParam == timerTrayClickID {
			pt := o.pendingTrayClickPt
			o.killTrayClickTimer()
			o.showContextMenu(pt.X, pt.Y)
		}
		return 0
	case wmAppSync:
		o.syncFromController()
		return 0
	case wmAppResetPos:
		o.primaryWork = getPrimaryWorkArea()
		o.virtualRect = getVirtualScreenRect()
		if _, monDPI, ok := queryMonitorWorkAreaAndDpiForPoint((o.primaryWork.Left+o.primaryWork.Right)/2, (o.primaryWork.Top+o.primaryWork.Bottom)/2); ok {
			o.applyDPIScale(monDPI)
		} else {
			o.applyDPIScale(queryWindowDpiScale(o.hwnd))
		}
		if o.mainBody != nil {
			if o.draggingBody == o.mainBody {
				o.draggingBody = nil
				procReleaseCapture.Call()
			}
			dpi := o.getDPIScale()
			wl, wt, wr, wb := physRectToLogical(o.primaryWork.Left, o.primaryWork.Top, o.primaryWork.Right, o.primaryWork.Bottom, dpi)
			o.mainBody.Scale = o.ctrl.RenderState().Settings.MainScale
			o.mainBody.SetWorkArea(wl, wt, wr, wb)
			o.mainBody.ResetToBottomRight()
			o.renderFrame(true)
		}
		return 0
	case wmAppQuit:
		procPostQuitMessage.Call(0)
		return 0
	case wmDpiChanged:
		o.primaryWork = getPrimaryWorkArea()
		o.virtualRect = getVirtualScreenRect()
		if parsedDPI, ok := parseWMDpiChangedScale(wParam); ok {
			o.applyDPIScale(parsedDPI)
		} else {
			o.applyDPIScale(queryWindowDpiScale(o.hwnd))
		}
		st := o.ctrl.RenderState().Settings
		if o.mainBody != nil {
			o.mainBody.Scale = st.MainScale
			o.snapActorToNearestMonitor(o.mainBody)
		}
		o.renderFrame(true)
		return 0
	case wmDisplayChange, wmSettingChange:
		o.primaryWork = getPrimaryWorkArea()
		o.virtualRect = getVirtualScreenRect()
		st := o.ctrl.RenderState().Settings
		if o.mainBody != nil {
			o.mainBody.Scale = st.MainScale
			o.snapActorToNearestMonitor(o.mainBody)
		} else {
			o.applyDPIScale(queryWindowDpiScale(o.hwnd))
		}
		o.renderFrame(true)
		return 0
	case wmHotKey:
		if wParam == hotKeyID {
			st := o.ctrl.RenderState().Settings
			next := !st.ClickThroughLocked
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
		}
		return 0
	case wmLButtonDown:
		o.onPointerDown()
		return 0
	case wmMouseMove:
		o.onPointerMove()
		return 0
	case wmLButtonUp:
		o.onPointerUp()
		return 0
	case wmCaptureChanged:
		if o.draggingBody != nil && lParam != o.hwnd {
			if pt, ok := getCursorScreenPos(); ok {
				o.syncDraggingMonitor(pt)
				lx, ly := o.physPointToLogical(pt.X, pt.Y)
				o.draggingBody.PointerUp(lx, ly, nowSeconds())
			}
			o.draggingBody = nil
			o.renderFrame(true)
		}
		return 0
	case wmRButtonUp:
		o.onRightClick()
		return 0
	case wmTrayCallback:
		o.onTrayMessage(lParam)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func getWindowClassName(hwnd uintptr) string {
	if hwnd == 0 || procGetClassNameW.Find() != nil {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func isWindowCloaked(hwnd uintptr) bool {
	if hwnd == 0 || procDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)),
		uintptr(unsafe.Sizeof(cloaked)),
	)
	return hr == 0 && cloaked != 0
}

func getVisibleWindowFrameRect(hwnd uintptr) (winRect, bool) {
	var rc winRect
	if hwnd == 0 {
		return rc, false
	}
	if procDwmGetWindowAttribute.Find() == nil {
		hr, _, _ := procDwmGetWindowAttribute.Call(
			hwnd,
			dwmwaExtendedFrameBounds,
			uintptr(unsafe.Pointer(&rc)),
			uintptr(unsafe.Sizeof(rc)),
		)
		if hr == 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			return rc, true
		}
	}
	ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if ret == 0 || rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return winRect{}, false
	}
	return rc, true
}

func inspectPerchCandidateWindow(hwnd, selfHwnd uintptr, dpi float64) (ActiveWindowTopBar, bool) {
	if hwnd == 0 || hwnd == selfHwnd {
		return ActiveWindowTopBar{}, false
	}
	if procIsWindow.Find() == nil {
		if ok, _, _ := procIsWindow.Call(hwnd); ok == 0 {
			return ActiveWindowTopBar{}, false
		}
	}
	if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
		return ActiveWindowTopBar{}, false
	}
	if procIsIconic.Find() == nil {
		if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
			return ActiveWindowTopBar{}, false
		}
	}
	if zoom, _, _ := procIsZoomed.Call(hwnd); zoom != 0 {
		return ActiveWindowTopBar{}, false
	}
	if isWindowCloaked(hwnd) {
		return ActiveWindowTopBar{}, false
	}
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if (exStyle & wsExToolWindow) != 0 {
		return ActiveWindowTopBar{}, false
	}
	if isExcludedPerchWindowClass(getWindowClassName(hwnd)) {
		return ActiveWindowTopBar{}, false
	}
	rc, ok := getVisibleWindowFrameRect(hwnd)
	if !ok {
		return ActiveWindowTopBar{}, false
	}
	monWork := getMonitorWorkAreaForPoint((rc.Left+rc.Right)/2, rc.Top)
	bar := computeLogicalWindowTopBar(
		rc.Left, rc.Top, rc.Right, rc.Bottom,
		monWork.Left, monWork.Top, monWork.Right, monWork.Bottom,
		dpi,
	)
	return bar, bar.Valid
}

func (o *OverlayHost) getLastPerchedHwnd() uintptr {
	o.topBarMu.RLock()
	defer o.topBarMu.RUnlock()
	return o.lastPerchedHwnd
}

func (o *OverlayHost) setLastPerchedHwnd(h uintptr) {
	o.topBarMu.Lock()
	o.lastPerchedHwnd = h
	o.topBarMu.Unlock()
}

func (o *OverlayHost) queryActiveWindowTopBar() ActiveWindowTopBar {
	selfHwnd := o.hwndAtomic.Load()
	dpi := o.getDPIScale()
	fg, _, _ := procGetForegroundWindow.Call()

	isTransient := fg == 0 || fg == selfHwnd
	if !isTransient {
		fgClass := getWindowClassName(fg)
		exStyle, _, _ := procGetWindowLongPtrW.Call(fg, gwlExStyle)
		if isExcludedPerchWindowClass(fgClass) || (exStyle&wsExToolWindow) != 0 {
			isTransient = true
		}
	}

	if !isTransient {
		if bar, ok := inspectPerchCandidateWindow(fg, selfHwnd, dpi); ok {
			o.setLastPerchedHwnd(fg)
			return bar
		}
		o.setLastPerchedHwnd(0)
		return ActiveWindowTopBar{}
	}

	if prev := o.getLastPerchedHwnd(); prev != 0 {
		if bar, ok := inspectPerchCandidateWindow(prev, selfHwnd, dpi); ok {
			return bar
		}
		o.setLastPerchedHwnd(0)
	}
	return ActiveWindowTopBar{}
}

func (o *OverlayHost) syncFromController() {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	o.hiddenAtomic.Store(st.PetHidden)
	o.perchAtomic.Store(st.PerchOnWindows)

	atlas := o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	o.syncTrayTooltipAndVisibility(snap, atlas)

	if st.PetHidden != o.isHidden || o.mainBody == nil {
		o.isHidden = st.PetHidden
		if o.isHidden {
			if o.draggingBody != nil {
				o.draggingBody = nil
				procReleaseCapture.Call()
			}
			procKillTimer.Call(o.hwnd, timerTickID)
			o.timerMs = 0
			procShowWindow.Call(o.hwnd, swHide)
		} else {
			procShowWindow.Call(o.hwnd, swShowNoActivate)
			o.ensureTimer(uint32(FrameIntervalMsForMotion(st.PowerSaverFps, true, true)))
		}
	}

	if st.ClickThroughLocked != o.isLocked {
		o.isLocked = st.ClickThroughLocked
		ex, _, _ := procGetWindowLongPtrW.Call(o.hwnd, gwlExStyle)
		if o.isLocked {
			ex |= wsExTransparent
		} else {
			ex &^= wsExTransparent
		}
		procSetWindowLongPtrW.Call(o.hwnd, gwlExStyle, ex)
	}

	dpi := o.getDPIScale()
	needReload := o.mainBody == nil || o.mainBody.Atlas != atlas || o.activePack != st.PackID || o.activeVar != st.VariantID
	if needReload {
		o.activePack, o.activeVar = st.PackID, st.VariantID
		if o.mainBody == nil {
			wl, wt, wr, wb := physRectToLogical(o.primaryWork.Left, o.primaryWork.Top, o.primaryWork.Right, o.primaryWork.Bottom, dpi)
			startX := wr - 120.0
			o.mainBody = NewCatActor("main", atlas, wl, wt, wr, wb, st.MainScale, startX, true)
		} else {
			o.mainBody.Atlas = atlas
			o.mainBody.SquashVel += 1.2
			o.mainBody.TriggerGesture(GesturePawWave)
			o.mainBody.MarkDirty()
		}
	}
	o.mainBody.Scale = st.MainScale
	o.mainBody.SetExternalStatus(snap.Status)

	if snap.SpeechText != "" && snap.SpeechText != o.speechText {
		o.speechText = snap.SpeechText
		dur := math.Max(4.8, float64(len([]rune(o.speechText)))*0.08+3.0)
		o.speechClearAt = nowSeconds() + dur
		o.mainBody.MarkDirty()
	}

	if !o.isHidden {
		o.renderFrame(true)
	}
}

func (o *OverlayHost) ensureTimer(intervalMs uint32) {
	if o.isHidden || o.hwnd == 0 || o.timerMs == intervalMs {
		return
	}
	procKillTimer.Call(o.hwnd, timerTickID)
	procSetTimer.Call(o.hwnd, timerTickID, uintptr(intervalMs), 0)
	o.timerMs = intervalMs
}

func (o *OverlayHost) onTick() {
	if o.isHidden || o.mainBody == nil {
		return
	}
	nowTime := time.Now()
	dt := nowTime.Sub(o.lastTick).Seconds()
	o.lastTick = nowTime
	nowSec := nowSeconds()

	if o.speechText != "" && o.speechClearAt > 0 && nowSec >= o.speechClearAt {
		o.speechText, o.speechClearAt = "", 0
		o.mainBody.MarkDirty()
	}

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

	if pt, ok := getCursorScreenPos(); ok {
		if o.draggingBody != nil {
			o.syncDraggingMonitor(pt)
		}
		lx, ly := o.physPointToLogical(pt.X, pt.Y)
		o.mainBody.UpdateCursor(lx, ly, nowSec)
	}

	o.mainBody.Step(dt, nowSec, st.Roam, st.Temperament)
	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	highFreq := o.mainBody.IsHighFreqActive(nowSec) || o.speechText != ""
	anyDirty := o.mainBody.IsVisuallyDirty()

	o.ensureTimer(uint32(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq)))
	if anyDirty || interactive || o.speechText != "" {
		o.renderFrame(false)
	}
}

func (o *OverlayHost) hitTestActorOpaque(lx, ly float64) bool {
	if o.mainBody == nil {
		return false
	}
	lb := o.lastLogicalBounds
	return hitTestPoseOpaqueWithFallback(
		o.mainBody.Atlas,
		o.lastLogicalPose,
		lb.valid,
		lb.left, lb.top, lb.right, lb.bottom,
		lx, ly,
	)
}

func (o *OverlayHost) snapActorToNearestMonitor(body *CatActor) {
	if body == nil {
		return
	}
	cx, cy := body.X, body.Y
	if body.State == StateHeld {
		cx, cy = body.HoldX, body.HoldY
	}
	dpi := o.getDPIScale()
	px := int32(logicalToPhysInt(cx, dpi))
	py := int32(logicalToPhysInt(cy, dpi))
	rc, monDPI, hasMonDPI := queryMonitorWorkAreaAndDpiForPoint(px, py)
	if hasMonDPI && math.Abs(monDPI-dpi) > 1e-4 {
		o.applyDPIScale(monDPI)
		dpi = o.getDPIScale()
	}
	wl, wt, wr, wb := physRectToLogical(rc.Left, rc.Top, rc.Right, rc.Bottom, dpi)
	if body == o.draggingBody && body.State == StateHeld {
		body.UpdateDragWorkArea(wl, wt, wr, wb)
	} else {
		body.SetWorkArea(wl, wt, wr, wb)
	}
}

func (o *OverlayHost) syncDraggingMonitor(pt winPoint) {
	if o.draggingBody == nil {
		return
	}
	rc, monDPI, hasMonDPI := queryMonitorWorkAreaAndDpiForPoint(pt.X, pt.Y)
	if hasMonDPI && math.Abs(monDPI-o.getDPIScale()) > 1e-4 {
		o.applyDPIScale(monDPI)
	}
	dpi := o.getDPIScale()
	wl, wt, wr, wb := physRectToLogical(rc.Left, rc.Top, rc.Right, rc.Bottom, dpi)
	o.draggingBody.UpdateDragWorkArea(wl, wt, wr, wb)
}

func (o *OverlayHost) onPointerDown() {
	if o.isHidden || o.isLocked || o.mainBody == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	lx, ly := o.physPointToLogical(pt.X, pt.Y)
	if !o.hitTestActorOpaque(lx, ly) {
		return
	}
	o.draggingBody = o.mainBody
	o.mainBody.PointerDown(lx, ly, nowSeconds())
	if o.mainBody.State == StateHeld {
		o.syncDraggingMonitor(pt)
	}
	procSetCapture.Call(o.hwnd)
	o.ensureTimer(16)
	o.renderFrame(true)
}

func (o *OverlayHost) onPointerMove() {
	if o.isHidden || o.isLocked || o.mainBody == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	nowSec := nowSeconds()
	if o.draggingBody == nil {
		lx, ly := o.physPointToLogical(pt.X, pt.Y)
		prevParticles := len(o.mainBody.Particles)
		o.mainBody.UpdateCursor(lx, ly, nowSec)
		if o.mainBody.IsVisuallyDirty() || len(o.mainBody.Particles) > prevParticles {
			o.ensureTimer(16)
			o.renderFrame(false)
		}
		return
	}
	o.syncDraggingMonitor(pt)
	lx, ly := o.physPointToLogical(pt.X, pt.Y)
	o.draggingBody.PointerMove(lx, ly, nowSec)
	o.ensureTimer(16)
	o.renderFrame(true)
}

func (o *OverlayHost) onPointerUp() {
	if o.draggingBody == nil {
		return
	}
	pt, ok := getCursorScreenPos()
	if ok {
		o.syncDraggingMonitor(pt)
	}
	lx, ly := o.physPointToLogical(pt.X, pt.Y)
	o.draggingBody.PointerUp(lx, ly, nowSeconds())
	o.draggingBody = nil
	procReleaseCapture.Call()
	o.ensureTimer(16)
	o.renderFrame(true)
}

func (o *OverlayHost) onRightClick() {
	if o.isHidden || o.isLocked {
		return
	}
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	lx, ly := o.physPointToLogical(pt.X, pt.Y)
	if !o.hitTestActorOpaque(lx, ly) {
		return
	}
	o.showContextMenu(pt.X, pt.Y)
}

func (o *OverlayHost) renderFrame(force bool) {
	if o.isHidden || o.mainBody == nil || o.hwnd == 0 {
		return
	}
	nowSec := nowSeconds()
	snap := o.ctrl.RenderState()
	st := snap.Settings
	dpi := o.getDPIScale()

	logicalPose := o.mainBody.CurrentPoseMode(nowSec, st.Temperament, false)
	bl, bt, br, bb := o.mainBody.BoundsRect()
	o.lastLogicalPose = logicalPose
	o.lastLogicalBounds = logicalBounds{left: bl, top: bt, right: br, bottom: bb, valid: true}

	mainPose := scalePoseToPhysical(logicalPose, dpi, o.mainBody.Atlas)

	padX := 148.0 * dpi
	padY := 116.0 * dpi
	minX, maxX := mainPose.DrawLeft-padX, mainPose.DrawLeft+float64(mainPose.DrawW)+padX
	minY := math.Min(mainPose.HeadTopY-padY, mainPose.ShadowY-mainPose.ShadowRY-8.0*dpi)
	maxY := math.Max(mainPose.DrawTop+float64(mainPose.DrawH), mainPose.ShadowY+mainPose.ShadowRY) + 18.0*dpi
	for _, p := range o.mainBody.Particles {
		ppx, ppy := logicalToPhys(p.X, dpi), logicalToPhys(p.Y, dpi)
		pPad := math.Max(18.0, p.Size+8.0) * dpi
		minX, maxX = math.Min(minX, ppx-pPad), math.Max(maxX, ppx+pPad)
		minY, maxY = math.Min(minY, ppy-pPad), math.Max(maxY, ppy+pPad)
	}

	vr := o.virtualRect
	if vr.Right <= vr.Left || vr.Bottom <= vr.Top {
		vr = getVirtualScreenRect()
		o.virtualRect = vr
	}
	vl, vt, vrRight, vb := float64(vr.Left), float64(vr.Top), float64(vr.Right), float64(vr.Bottom)+28.0*math.Max(1.0, dpi)
	if !isFiniteFloat(minX) || !isFiniteFloat(maxX) || !isFiniteFloat(minY) || !isFiniteFloat(maxY) {
		return
	}
	minX, minY = math.Max(vl, math.Floor(minX)), math.Max(vt, math.Floor(minY))
	maxX, maxY = math.Min(vrRight, math.Ceil(maxX)), math.Min(vb, math.Ceil(maxY))
	if maxX <= minX {
		maxX = minX + 256
	}
	if maxY <= minY {
		maxY = minY + 256
	}

	needW := minInt(maxInt(256, int(vrRight-vl)), maxInt(256, ((int(maxX-minX)+63)/64)*64))
	needH := minInt(maxInt(256, int(vb-vt)), maxInt(256, ((int(maxY-minY)+63)/64)*64))
	needW = clampInt(needW, 256, maxOverlayCanvasSide)
	needH = clampInt(needH, 256, maxOverlayCanvasSide)

	winX, winY := int(minX), int(minY)
	if winX+needW > int(vrRight) {
		winX = maxInt(int(vl), int(vrRight)-needW)
	}
	if winY+needH > int(vb) {
		winY = maxInt(int(vt), int(vb)-needH)
	}

	pal := o.currentGlassPalette(nowSec)
	stateHash := fmt.Sprintf("%d:%d:%d:%d|%d:%d:%v:%.1f:%d:%d:%d:%d|%s|%s|%s|%v|%d|%.2f",
		winX, winY, needW, needH,
		mainPose.Row, mainPose.Col, mainPose.Mirrored, mainPose.TiltDeg,
		mainPose.DrawW, mainPose.DrawH, int(math.Round(mainPose.DrawLeft)), int(math.Round(mainPose.DrawTop)),
		snap.Status, snap.Badge, o.speechText, pal.isDark, len(o.mainBody.Particles), dpi,
	)
	if !force && len(o.mainBody.Particles) == 0 && stateHash == o.lastStateHash {
		return
	}

	if o.canvas == nil || o.canvas.w != needW || o.canvas.h != needH {
		if o.canvas != nil {
			o.canvas.destroy()
		}
		o.canvas = newDIBSurface(needW, needH)
	}
	if o.canvas == nil || o.canvas.w <= 0 || o.canvas.h <= 0 || len(o.canvas.pixels) < o.canvas.w*o.canvas.h*4 {
		return
	}
	o.lastStateHash = stateHash
	clear(o.canvas.pixels[:o.canvas.w*o.canvas.h*4])

	o.drawShadow(winX, winY, mainPose)
	o.blitNRGBA(mainPose.Frame, int(math.Round(mainPose.DrawLeft))-winX, int(math.Round(mainPose.DrawTop))-winY)
	o.drawParticles(winX, winY, o.mainBody.Particles, dpi)
	o.drawMainHUD(winX, winY, mainPose, snap, pal)

	screenDC, _, _ := procGetDC.Call(0)
	ptDst := winPoint{X: int32(winX), Y: int32(winY)}
	sz := winSize{CX: int32(o.canvas.w), CY: int32(o.canvas.h)}
	ptSrc := winPoint{X: 0, Y: 0}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: 1}
	procUpdateLayeredWindow.Call(
		o.hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)),
		o.canvas.dc, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha,
	)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
}

func (o *OverlayHost) scPx(pt float64) int {
	return maxInt(1, int(math.Round(pt*o.getDPIScale())))
}

func (o *OverlayHost) drawGlassCapsule(x, y, w, h, radius int, pal winGlassPalette, tailH, tailCX int) {
	if w <= 0 || h <= 0 || !o.canvas.valid() {
		return
	}
	rad := float64(minInt(radius, minInt(w/2, h/2)))
	sp := pal.shadowSpread
	if sp > 0 && pal.shadowAlpha > 0 {
		sx0, sy0 := maxInt(0, x-sp), maxInt(0, y+pal.shadowOffY-sp)
		sx1, sy1 := minInt(o.canvas.w, x+w+sp), minInt(o.canvas.h, y+pal.shadowOffY+h+tailH+sp)
		for py := sy0; py < sy1; py++ {
			ly := float64(py-(y+pal.shadowOffY)) + 0.5
			for px := sx0; px < sx1; px++ {
				lx := float64(px-x) + 0.5
				dx := math.Max(0, math.Max(rad-lx, lx-(float64(w)-rad)))
				dy := math.Max(0, math.Max(rad-ly, ly-(float64(h)-rad)))
				dist := math.Hypot(dx, dy) - rad
				if dist > 0 && dist < float64(sp) {
					t := 1.0 - dist/float64(sp)
					o.blendPixel(px, py, 10, 12, 16, uint8(math.Round(t*t*float64(pal.shadowAlpha))))
				}
			}
		}
	}

	halfBase := float64(maxInt(4, o.scPx(5.0)))
	x0, y0 := maxInt(0, x), maxInt(0, y)
	x1, y1 := minInt(o.canvas.w, x+w), minInt(o.canvas.h, y+h+tailH)
	for py := y0; py < y1; py++ {
		ly := float64(py-y) + 0.5
		for px := x0; px < x1; px++ {
			lx := float64(px-x) + 0.5
			dx := math.Max(0, math.Max(rad-lx, lx-(float64(w)-rad)))
			dy := math.Max(0, math.Max(rad-ly, ly-(float64(h)-rad)))
			sdf := math.Hypot(dx, dy) - rad
			if tailH > 0 && ly >= float64(h)-1.0 {
				tProg := clampFloat((ly-float64(h))/float64(maxInt(1, tailH)), 0, 1)
				halfW := halfBase * (1.0 - tProg)
				tailSDF := math.Max(math.Abs(float64(px)-float64(tailCX))-halfW, ly-float64(h+tailH))
				sdf = math.Min(sdf, tailSDF)
			}
			if fillCov := clampFloat(0.5-sdf, 0, 1); fillCov > 0 {
				o.blendPixel(px, py, pal.fillR, pal.fillG, pal.fillB, uint8(math.Round(fillCov*float64(pal.fillA))))
				bCov := clampFloat(1.0-math.Abs(sdf+0.5), 0, 1)
				if bCov > 0 {
					o.blendPixel(px, py, pal.borderR, pal.borderG, pal.borderB, uint8(math.Round(bCov*float64(pal.borderA))))
				}
			}
		}
	}
}

func (o *OverlayHost) drawMainHUD(winX, winY int, pose PetPose, snap RenderSnapshot, pal winGlassPalette) {
	if !o.canvas.valid() {
		return
	}
	st := snap.Settings
	cx := int(math.Round(pose.HeadX)) - winX
	curBottom := int(math.Round(pose.HeadTopY)) - winY - o.scPx(6)

	badge := ""
	if st.ShowStatusPill {
		badge = strings.TrimSpace(snap.Badge)
		if badge == "" {
			badge = defaultBadgeForStatus(snap.Status)
		}
		badge = truncateRunes(badge, 18)
	}

	// 主猫极简状态轻玻璃胶囊（24pt 高、12pt 圆角、左右 10pt 内边距；近屏顶夹紧至 4px 不丢字）
	if badge != "" {
		pillH := maxInt(22, o.scPx(24))
		padX := o.scPx(10)
		dotD := maxInt(6, o.scPx(6.5))
		gapDot := o.scPx(5.5)
		badgeW := minInt(o.scPx(136), o.measureText(o.fontSm, badge))
		totalW := padX*2 + dotD + gapDot + badgeW
		pw := clampInt(totalW, o.scPx(54), o.scPx(220))
		px := clampInt(cx-pw/2, 6, o.canvas.w-pw-6)
		py := curBottom - pillH
		if py < 4 {
			py = 4
		}
		o.drawGlassCapsule(px, py, pw, pillH, o.scPx(12), pal, 0, 0)
		curX := px + padX
		dr, dg, db := statusDotRGB(snap.Status)
		o.fillCircle(curX+dotD/2, py+pillH/2, float64(dotD)*0.5, dr, dg, db, 255)
		curX += dotD + gapDot
		o.drawTextLeftAlpha(o.fontSm, badge, curX, py, badgeW+4, pillH, pal.textR, pal.textG, pal.textB, 255)
		curBottom = py - o.scPx(6)
	}

	// 头顶对话气泡（同款暖玻璃、11pt 圆角、11pt/6pt 内边距、最大宽 210pt、最多 2 行折行、底部 5pt 小指向尾尖；近屏顶夹紧至 4px）
	if st.ShowSpeechBubble {
		msg := strings.TrimSpace(o.speechText)
		if msg == "" && snap.ThinkingText != "" && isActiveWork(snap.Status) {
			msg = "思考：" + strings.TrimSpace(snap.ThinkingText)
		}
		if msg != "" {
			msg = truncateRunes(msg, 64)
			maxW := o.scPx(210)
			padX, padY, tailH := o.scPx(11), o.scPx(6), o.scPx(5)
			tw, th := o.measureMultilineText(o.fontMain, msg, maxW-padX*2)
			bw := clampInt(tw+padX*2, o.scPx(54), maxW)
			bh := maxInt(o.scPx(26), th+padY*2)
			px := clampInt(cx-bw/2, 6, o.canvas.w-bw-6)
			py := curBottom - (bh + tailH)
			if py < 4 {
				py = 4
			}
			tailCX := clampInt(cx, px+o.scPx(16), px+bw-o.scPx(16))
			o.drawGlassCapsule(px, py, bw, bh, o.scPx(11), pal, tailH, tailCX)
			o.renderMultilineCenteredText(o.fontMain, msg, px+(bw-tw)/2, py+(bh-th)/2, tw+2, th+2, pal.textR, pal.textG, pal.textB, 255)
		}
	}
}

func (o *OverlayHost) blendPixel(x, y int, r, g, b, a uint8) {
	if a == 0 || o.canvas == nil || o.canvas.w <= 0 || o.canvas.h <= 0 || len(o.canvas.pixels) < o.canvas.w*o.canvas.h*4 || x < 0 || y < 0 || x >= o.canvas.w || y >= o.canvas.h {
		return
	}
	idx := (y*o.canvas.w + x) * 4
	pix := o.canvas.pixels
	sa := uint32(a)
	inv := 255 - sa
	sb, sg, sr := (uint32(b)*sa+127)/255, (uint32(g)*sa+127)/255, (uint32(r)*sa+127)/255
	pix[idx+0] = uint8(minUint32(255, sb+(uint32(pix[idx+0])*inv+127)/255))
	pix[idx+1] = uint8(minUint32(255, sg+(uint32(pix[idx+1])*inv+127)/255))
	pix[idx+2] = uint8(minUint32(255, sr+(uint32(pix[idx+2])*inv+127)/255))
	pix[idx+3] = uint8(minUint32(255, sa+(uint32(pix[idx+3])*inv+127)/255))
}

func (o *OverlayHost) blitNRGBA(src *image.NRGBA, dstX, dstY int) {
	if src == nil || o.canvas == nil || o.canvas.w <= 0 || o.canvas.h <= 0 || len(o.canvas.pixels) < o.canvas.w*o.canvas.h*4 {
		return
	}
	sbRect := src.Bounds()
	sw, sh := sbRect.Dx(), sbRect.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	for sy := 0; sy < sh; sy++ {
		ty := dstY + sy
		if ty < 0 || ty >= o.canvas.h {
			continue
		}
		dRow := ty * o.canvas.w * 4
		for sx := 0; sx < sw; sx++ {
			tx := dstX + sx
			if tx < 0 || tx >= o.canvas.w {
				continue
			}
			si := src.PixOffset(sbRect.Min.X+sx, sbRect.Min.Y+sy)
			if si < 0 || si+3 >= len(src.Pix) {
				continue
			}
			sa := uint32(src.Pix[si+3])
			if sa == 0 {
				continue
			}
			di := dRow + tx*4
			if sa == 255 {
				o.canvas.pixels[di+0], o.canvas.pixels[di+1], o.canvas.pixels[di+2], o.canvas.pixels[di+3] = src.Pix[si+2], src.Pix[si+1], src.Pix[si+0], 255
				continue
			}
			sr, sg, sb := (uint32(src.Pix[si+0])*sa+127)/255, (uint32(src.Pix[si+1])*sa+127)/255, (uint32(src.Pix[si+2])*sa+127)/255
			inv := 255 - sa
			o.canvas.pixels[di+0] = uint8(minUint32(255, sb+(uint32(o.canvas.pixels[di+0])*inv+127)/255))
			o.canvas.pixels[di+1] = uint8(minUint32(255, sg+(uint32(o.canvas.pixels[di+1])*inv+127)/255))
			o.canvas.pixels[di+2] = uint8(minUint32(255, sr+(uint32(o.canvas.pixels[di+2])*inv+127)/255))
			o.canvas.pixels[di+3] = uint8(minUint32(255, sa+(uint32(o.canvas.pixels[di+3])*inv+127)/255))
		}
	}
}

func (o *OverlayHost) drawShadow(winX, winY int, pose PetPose) {
	if !o.canvas.valid() {
		return
	}
	cx, cy, rx, ry := pose.ShadowX-float64(winX), pose.ShadowY-float64(winY), pose.ShadowRX, pose.ShadowRY
	if rx < 1.4 || ry < 1.4 || pose.ShadowAlpha <= 0.01 {
		return
	}
	x0, x1 := maxInt(0, int(math.Floor(cx-rx))), minInt(o.canvas.w-1, int(math.Ceil(cx+rx)))
	y0, y1 := maxInt(0, int(math.Floor(cy-ry))), minInt(o.canvas.h-1, int(math.Ceil(cy+ry)))
	for y := y0; y <= y1; y++ {
		dy := (float64(y) + 0.5 - cy) / ry
		for x := x0; x <= x1; x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			if d := math.Hypot(dx, dy); d < 1.0 {
				var falloff float64
				if d <= 0.62 {
					t := d / 0.62
					falloff = 1.0 - 0.22*t*t
				} else {
					u := (d - 0.62) / 0.38
					h := 1.0 - u
					falloff = 0.78 * h * h * (3.0 - 2.0*h)
				}
				o.blendPixel(x, y, 10, 12, 18, uint8(math.Round(falloff*pose.ShadowAlpha*255.0)))
			}
		}
	}
}

func (o *OverlayHost) fillCircle(cx, cy int, radius float64, r, g, b, a uint8) {
	if !o.canvas.valid() {
		return
	}
	x0, x1 := maxInt(0, int(math.Floor(float64(cx)-radius-1))), minInt(o.canvas.w-1, int(math.Ceil(float64(cx)+radius+1)))
	y0, y1 := maxInt(0, int(math.Floor(float64(cy)-radius-1))), minInt(o.canvas.h-1, int(math.Ceil(float64(cy)+radius+1)))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if cov := clampFloat(radius+0.5-math.Hypot(float64(x-cx), float64(y-cy)), 0, 1); cov > 0 {
				o.blendPixel(x, y, r, g, b, uint8(math.Round(cov*float64(a))))
			}
		}
	}
}

func (o *OverlayHost) drawParticles(winX, winY int, particles []PetParticle, dpi float64) {
	if !o.canvas.valid() {
		return
	}
	zHalf, zBox := particleZBoxMetrics(dpi)
	for _, p := range particles {
		alpha := uint8(math.Round(clampFloat(1.0-(p.Age/math.Max(0.01, p.Life)), 0, 1) * 235.0))
		px := logicalToPhysInt(p.X, dpi) - winX
		py := logicalToPhysInt(p.Y, dpi) - winY
		physSize := p.Size * sanitizeDPIScale(dpi)
		switch p.Kind {
		case ParticleHeart:
			rad := physSize * 0.34
			o.fillCircle(px-int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			o.fillCircle(px+int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			o.fillCircle(px, py+int(rad*0.5), rad*0.9, p.R, p.G, p.B, alpha)
		case ParticleZ:
			o.drawTextCentered(o.fontSm, "Z", px-zHalf, py-zHalf, zBox, zBox, p.R, p.G, p.B)
		default:
			o.fillCircle(px, py, physSize*0.45, p.R, p.G, p.B, alpha)
		}
	}
}

func (o *OverlayHost) measureText(font uintptr, text string) int {
	if !o.textBuf.valid() || font == 0 || text == "" {
		return 0
	}
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0
	}
	rc := winRect{Right: int32(o.textBuf.w), Bottom: int32(o.textBuf.h)}
	procDrawTextW.Call(o.textBuf.dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), dtCalcRect|dtSingleLine|dtNoPrefix)
	return int(rc.Right - rc.Left)
}

func (o *OverlayHost) measureMultilineText(font uintptr, text string, maxTextW int) (int, int) {
	if !o.textBuf.valid() || font == 0 || text == "" || maxTextW <= 8 {
		return 0, 0
	}
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0, 0
	}
	rc := winRect{Right: int32(minInt(maxTextW, o.textBuf.w)), Bottom: int32(o.textBuf.h)}
	procDrawTextW.Call(o.textBuf.dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), dtCalcRect|dtWordBreak|dtEditControl|dtNoPrefix)
	maxH := o.scPx(44)
	return clampInt(int(rc.Right-rc.Left), 8, maxTextW), clampInt(int(rc.Bottom-rc.Top), o.scPx(16), maxH)
}

func (o *OverlayHost) drawTextLeftAlpha(font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b, a uint8) {
	o.renderTextBlitAlpha(font, text, dstX, dstY, maxW, maxH, r, g, b, a, false, false)
}

func (o *OverlayHost) drawTextCentered(font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b uint8) {
	o.renderTextBlitAlpha(font, text, dstX, dstY, maxW, maxH, r, g, b, 255, true, false)
}

func (o *OverlayHost) renderMultilineCenteredText(font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b, a uint8) {
	o.renderTextBlitAlpha(font, text, dstX, dstY, maxW, maxH, r, g, b, a, true, true)
}

func (o *OverlayHost) renderTextBlitAlpha(font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b, a uint8, centered, multiline bool) {
	if o.textBuf == nil || o.textBuf.w <= 0 || o.textBuf.h <= 0 || len(o.textBuf.pixels) < o.textBuf.w*o.textBuf.h*4 ||
		o.canvas == nil || o.canvas.w <= 0 || o.canvas.h <= 0 || len(o.canvas.pixels) < o.canvas.w*o.canvas.h*4 ||
		font == 0 || text == "" || maxW <= 2 || maxH <= 2 || a == 0 {
		return
	}
	bw, bh := minInt(maxW, o.textBuf.w), minInt(maxH, o.textBuf.h)
	clear(o.textBuf.pixels[:bh*o.textBuf.w*4])
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	var flags uintptr = dtNoPrefix | dtEndEllipsis
	if multiline {
		flags |= dtWordBreak | dtEditControl
	} else {
		flags |= dtSingleLine | dtVCenter
	}
	if centered {
		flags |= dtCenter
	} else {
		flags |= dtLeft
	}
	rc := winRect{Left: 0, Top: 0, Right: int32(bw), Bottom: int32(bh)}
	procDrawTextW.Call(o.textBuf.dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), flags)

	for sy := 0; sy < bh; sy++ {
		ty := dstY + sy
		if ty < 0 || ty >= o.canvas.h {
			continue
		}
		sRow := sy * o.textBuf.w * 4
		for sx := 0; sx < bw; sx++ {
			tx := dstX + sx
			if tx < 0 || tx >= o.canvas.w {
				continue
			}
			si := sRow + sx*4
			cov := o.textBuf.pixels[si+1]
			if o.textBuf.pixels[si+2] > cov {
				cov = o.textBuf.pixels[si+2]
			}
			if cov > 0 {
				effA := uint8((uint32(cov)*uint32(a) + 127) / 255)
				o.blendPixel(tx, ty, r, g, b, effA)
			}
		}
	}
}

func (o *OverlayHost) loadAppIconWithOwnership(size int) (hicon uintptr, owned bool) {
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

func createIconFromNRGBA(img *image.NRGBA) uintptr {
	if img == nil || img.Bounds().Empty() {
		return 0
	}
	size := img.Bounds().Dx()
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil || buf.Len() == 0 {
		return 0
	}
	b := buf.Bytes()
	hicon, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return hicon
}

func createIconFromPNGBytes(raw []byte, size int) uintptr {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0
	}
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Over, nil)
	return createIconFromNRGBA(dst)
}

func createFontByName(faceName string, heightPx, weight int) uintptr {
	face, _ := syscall.UTF16PtrFromString(faceName)
	hFont, _, _ := procCreateFontW.Call(uintptr(uint32(int32(-heightPx))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
	return hFont
}

func fontFaceMatchesYaHei(hFont uintptr) bool {
	if hFont == 0 || procGetTextFaceW.Find() != nil {
		return hFont != 0
	}
	screenDC, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
	if memDC == 0 {
		return true
	}
	defer procDeleteDC.Call(memDC)
	old, _, _ := procSelectObject.Call(memDC, hFont)
	defer procSelectObject.Call(memDC, old)
	var buf [64]uint16
	n, _, _ := procGetTextFaceW.Call(memDC, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return true
	}
	resolved := strings.ToLower(syscall.UTF16ToString(buf[:n]))
	return strings.Contains(resolved, "yahei") || strings.Contains(resolved, "雅黑")
}

func createUIFont(heightPx, weight int) uintptr {
	hFont := createFontByName("Microsoft YaHei UI", heightPx, weight)
	if hFont != 0 && fontFaceMatchesYaHei(hFont) {
		return hFont
	}
	if hFont != 0 {
		procDeleteObject.Call(hFont)
	}
	return createFontByName("Segoe UI", heightPx, weight)
}

func getPrimaryWorkArea() winRect {
	var rc winRect
	ret, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&rc)), 0)
	if ret == 0 || rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return winRect{Left: 0, Top: 0, Right: 1440, Bottom: 860}
	}
	return rc
}

func getVirtualScreenRect() winRect {
	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	if int32(vw) <= 0 || int32(vh) <= 0 {
		return getPrimaryWorkArea()
	}
	return winRect{Left: int32(vx), Top: int32(vy), Right: int32(vx) + int32(vw), Bottom: int32(vy) + int32(vh)}
}

func queryMonitorWorkAreaAndDpiForPoint(x, y int32) (winRect, float64, bool) {
	var hMon uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		packedPt := uintptr(uint64(uint32(x)) | (uint64(uint32(y)) << 32))
		hMon, _, _ = procMonitorFromPoint.Call(packedPt, monitorDefaultToNearest)
	} else {
		hMon, _, _ = procMonitorFromPoint.Call(uintptr(uint32(x)), uintptr(uint32(y)), monitorDefaultToNearest)
	}
	var rc winRect
	hasRect := false
	if hMon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if ret != 0 && mi.rcWork.Right > mi.rcWork.Left && mi.rcWork.Bottom > mi.rcWork.Top {
			rc = mi.rcWork
			hasRect = true
		}
		if procGetDpiForMonitor.Find() == nil {
			var dpiX, dpiY uint32
			hr, _, _ := procGetDpiForMonitor.Call(hMon, mdtEffectiveDpi, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
			if hr == 0 && dpiX >= 72 && dpiX <= 480 {
				if !hasRect {
					rc = getPrimaryWorkArea()
				}
				return rc, sanitizeDPIScale(float64(dpiX) / 96.0), true
			}
		}
	}
	if !hasRect {
		rc = getPrimaryWorkArea()
	}
	return rc, 1.0, false
}

func getMonitorWorkAreaForPoint(x, y int32) winRect {
	rc, _, _ := queryMonitorWorkAreaAndDpiForPoint(x, y)
	return rc
}

func getCursorScreenPos() (winPoint, bool) {
	var pt winPoint
	ret, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt, ret != 0
}

func nowSeconds() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

func minUint32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}
