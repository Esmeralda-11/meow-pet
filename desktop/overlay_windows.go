//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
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

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	procSetProcessDpiAwareness        = shcore.NewProc("SetProcessDpiAwareness")
	procGetDeviceCaps                 = gdi32.NewProc("GetDeviceCaps")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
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
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsZoomed                 = user32.NewProc("IsZoomed")
	procMessageBoxW              = user32.NewProc("MessageBoxW")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procDrawTextW                = user32.NewProc("DrawTextW")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procCreateFontW        = gdi32.NewProc("CreateFontW")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
	procRegGetValueW     = advapi32.NewProc("RegGetValueW")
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
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmLButtonDblClk  = 0x0203
	wmCaptureChanged = 0x0215
	wmDpiChanged     = 0x02E0
	wmHotKey         = 0x0312
	wmDisplayChange  = 0x007E
	wmAppSync        = 0x8001
	wmAppQuit        = 0x8002
	wmAppResetPos    = 0x8003
	wmTrayCallback   = 0x8010

	spiGetWorkArea          = 0x0030
	smXVirtualScreen        = 76
	smYVirtualScreen        = 77
	smCXVirtualScreen       = 78
	smCYVirtualScreen       = 79
	monitorDefaultToNearest = 2
	ulwAlpha                = 0x00000002
	dibRGBColors            = 0
	biRGB                   = 0

	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtVCenter     = 0x00000004
	dtWordBreak   = 0x00000010
	dtSingleLine  = 0x00000020
	dtCalcRect    = 0x00000400
	dtNoPrefix    = 0x00000800
	dtEndEllipsis = 0x00008000

	hkeyCurrentUser = uintptr(0x80000001)
	rrfRtRegDword   = uintptr(0x00000010)

	modAlt      = 0x0001
	modShift    = 0x0004
	modNoRepeat = 0x4000
	vkW         = 0x57
	hotKeyID    = 1
	timerTickID = 1

	mbYesNo         = 0x00000004
	mbIconWarning   = 0x00000030
	mbSystemModal   = 0x00001000
	mbSetForeground = 0x00010000
	idYes           = 6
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

type subagentActor struct {
	item          SubagentItem
	body          *CatActor
	localOverride *bool
}

type dibSurface struct {
	dc, bmp, oldBmp uintptr
	w, h            int
	pixels          []byte
}

func newDIBSurface(w, h int) *dibSurface {
	w, h = maxInt(1, w), maxInt(1, h)
	screenDC, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	procReleaseDC.Call(0, screenDC)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(w)
	bi.bmiHeader.biHeight = int32(-h)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	old, _, _ := procSelectObject.Call(memDC, hbmp)
	var pix []byte
	if bits != nil {
		pix = unsafe.Slice((*byte)(bits), w*h*4)
	}
	return &dibSurface{dc: memDC, bmp: hbmp, oldBmp: old, w: w, h: h, pixels: pix}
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
	s.dc, s.bmp, s.oldBmp, s.pixels = 0, 0, 0, nil
}

var (
	activeOverlayMu sync.Mutex
	activeOverlay   *OverlayHost
)

type OverlayHost struct {
	ctrl      *AppController
	hwnd      uintptr
	hInst     uintptr
	trayIcon  uintptr
	trayAdded bool
	dpiScale  float64

	primaryWork winRect
	virtualRect winRect
	canvas      *dibSurface
	textBuf     *dibSurface
	fontMain    uintptr
	fontSm      uintptr

	mainBody     *CatActor
	subActors    []*subagentActor
	activePack   string
	activeVar    string
	subOverrides map[string]bool

	lastMainPose PetPose
	lastSubPoses []PetPose

	draggingBody   *CatActor
	lastTick       time.Time
	timerMs        uint32
	isHidden       bool
	isLocked       bool
	stopped        bool
	speechText     string
	speechClearAt  float64
	lastStateHash  string
	themeCheckedAt float64
	isDarkTheme    bool

	topBarMu     sync.RWMutex
	cachedTopBar ActiveWindowTopBar
	perchAtomic  atomic.Bool
	hiddenAtomic atomic.Bool
	stopCh       chan struct{}
	stopOnce     sync.Once
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	o := &OverlayHost{
		ctrl:         ctrl,
		dpiScale:     1.0,
		subOverrides: make(map[string]bool),
		lastTick:     time.Now(),
		stopCh:       make(chan struct{}),
	}
	o.perchAtomic.Store(true)
	return o
}

func enableWindowsHiDPI() {
	// Per-Monitor V2 = DPI_AWARENESS_CONTEXT(-4) = ^uintptr(3), Per-Monitor V1 = ^uintptr(2)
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
	return clampFloat(float64(dpi)/96.0, 1.0, 3.0)
}

func (o *OverlayHost) rebuildDpiFonts() {
	o.dpiScale = queryWindowDpiScale(o.hwnd)
	if o.fontMain != 0 {
		procDeleteObject.Call(o.fontMain)
	}
	if o.fontSm != 0 {
		procDeleteObject.Call(o.fontSm)
	}
	if o.textBuf != nil {
		o.textBuf.destroy()
	}
	tbW := maxInt(460, int(math.Round(460.0*o.dpiScale)))
	tbH := maxInt(84, int(math.Round(88.0*o.dpiScale)))
	o.textBuf = newDIBSurface(tbW, tbH)
	o.fontMain = createUIFont(maxInt(12, int(math.Round(12.5*o.dpiScale))), 500)
	o.fontSm = createUIFont(maxInt(11, int(math.Round(11.5*o.dpiScale))), 600)
	procSetBkMode.Call(o.textBuf.dc, 1)
	procSetTextColor.Call(o.textBuf.dc, 0x00FFFFFF)
}

type winGlassPalette struct {
	isDark                         bool
	fillR, fillG, fillB, fillA     uint8
	borderR, borderG, borderB      uint8
	borderA                        uint8
	divR, divG, divB, divA         uint8
	textR, textG, textB            uint8
	subR, subG, subB, subA         uint8
	trackR, trackG, trackB, trackA uint8
	shadowOffY, shadowSpread       int
	shadowAlpha                    uint8
}

func (o *OverlayHost) currentGlassPalette(nowSec float64) winGlassPalette {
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
			divR: 255, divG: 255, divB: 255, divA: 41,
			textR: 245, textG: 246, textB: 243,
			subR: 245, subG: 246, subB: 243, subA: 173,
			trackR: 255, trackG: 255, trackB: 255, trackA: 41,
			shadowOffY:   maxInt(2, int(math.Round(3.0*o.dpiScale))),
			shadowSpread: maxInt(4, int(math.Round(5.0*o.dpiScale))),
			shadowAlpha:  68,
		}
	}
	return winGlassPalette{
		isDark: false,
		fillR:  252, fillG: 251, fillB: 248, fillA: 230,
		borderR: 28, borderG: 28, borderB: 30, borderA: 31,
		divR: 28, divG: 28, divB: 30, divA: 36,
		textR: 28, textG: 28, textB: 30,
		subR: 28, subG: 28, subB: 30, subA: 158,
		trackR: 28, trackG: 28, trackB: 30, trackA: 26,
		shadowOffY:   maxInt(2, int(math.Round(2.0*o.dpiScale))),
		shadowSpread: maxInt(3, int(math.Round(4.0*o.dpiScale))),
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
			if o.hiddenAtomic.Load() || !o.perchAtomic.Load() {
				o.topBarMu.Lock()
				o.cachedTopBar = ActiveWindowTopBar{}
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

	hInst, _, _ := procGetModuleHandleW.Call(0)
	o.hInst = hInst
	o.primaryWork = getPrimaryWorkArea()
	o.virtualRect = getVirtualScreenRect()

	className, _ := syscall.UTF16PtrFromString("MeowPetLayeredOverlayClass")
	winTitle, _ := syscall.UTF16PtrFromString("MeowPet")
	cursor, _, _ := procLoadCursorW.Call(0, 32512)
	o.trayIcon = o.loadAppIcon()

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(overlayWndProc),
		hInstance:     hInst,
		hIcon:         o.trayIcon,
		hIconSm:       o.trayIcon,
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
	o.rebuildDpiFonts()

	go o.pollActiveWindowLoop()

	procRegisterHotKey.Call(o.hwnd, hotKeyID, modAlt|modShift|modNoRepeat, vkW)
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
	o.closeStopCh()
	if o.hwnd != 0 {
		procKillTimer.Call(o.hwnd, timerTickID)
		procUnregisterHotKey.Call(o.hwnd, hotKeyID)
		o.removeTrayIcon()
		procDestroyWindow.Call(o.hwnd)
		o.hwnd = 0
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
	if o.trayIcon != 0 {
		procDestroyIcon.Call(o.trayIcon)
		o.trayIcon = 0
	}
}

func (o *OverlayHost) RequestSync() {
	if o.hwnd != 0 {
		procPostMessageW.Call(o.hwnd, wmAppSync, 0, 0)
	}
}

func (o *OverlayHost) RequestResetPosition() {
	if o.hwnd != 0 {
		procPostMessageW.Call(o.hwnd, wmAppResetPos, 0, 0)
	}
}

func (o *OverlayHost) ClearSubagentOverrides() {
	o.subOverrides = make(map[string]bool)
	for _, sa := range o.subActors {
		sa.localOverride = nil
	}
	o.RequestSync()
}

func (o *OverlayHost) Stop() {
	if o.stopped {
		return
	}
	o.stopped = true
	o.closeStopCh()
	if o.hwnd != 0 {
		procPostMessageW.Call(o.hwnd, wmAppQuit, 0, 0)
	}
}

func (o *OverlayHost) PresentApprovalDialog(req ApprovalRequest) {
	go func() {
		title := req.Title
		if strings.TrimSpace(title) == "" {
			title = "MeowPet 高危命令确认"
		}
		var sb strings.Builder
		sb.WriteString("AI 正在请求执行以下操作，是否允许？\n\n")
		if req.Command != "" {
			sb.WriteString("命令：" + req.Command + "\n")
		}
		if req.RiskReason != "" {
			sb.WriteString("风险提示：" + req.RiskReason + "\n")
		}
		sb.WriteString("\n点击「是(Y)」放行，点击「否(N)」拒绝。")

		tPtr, _ := syscall.UTF16PtrFromString(title)
		bPtr, _ := syscall.UTF16PtrFromString(sb.String())
		res, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), mbYesNo|mbIconWarning|mbSystemModal|mbSetForeground)
		decision := "deny"
		if res == idYes {
			decision = "allow"
		}
		o.ctrl.RespondApproval(req.ID, decision)
	}()
}

func overlayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	switch msg {
	case wmTimer:
		if wParam == timerTickID {
			o.onTick()
		}
		return 0
	case wmAppSync:
		o.syncFromController()
		return 0
	case wmAppResetPos:
		o.primaryWork = getPrimaryWorkArea()
		o.virtualRect = getVirtualScreenRect()
		if o.mainBody != nil {
			if o.draggingBody == o.mainBody {
				o.draggingBody = nil
				procReleaseCapture.Call()
			}
			o.mainBody.SetWorkArea(float64(o.primaryWork.Left), float64(o.primaryWork.Top), float64(o.primaryWork.Right), float64(o.primaryWork.Bottom))
			o.mainBody.ResetToBottomRight()
			for _, sa := range o.subActors {
				o.snapActorToNearestMonitor(sa.body)
			}
			o.renderFrame(true)
		}
		return 0
	case wmAppQuit:
		procPostQuitMessage.Call(0)
		return 0
	case wmDpiChanged, wmDisplayChange:
		o.primaryWork = getPrimaryWorkArea()
		o.virtualRect = getVirtualScreenRect()
		o.rebuildDpiFonts()
		st := o.ctrl.RenderState().Settings
		if o.mainBody != nil {
			o.mainBody.Scale = st.MainScale * o.dpiScale
			o.snapActorToNearestMonitor(o.mainBody)
		}
		for _, sa := range o.subActors {
			sa.body.Scale = st.SubagentScale * o.dpiScale
			o.snapActorToNearestMonitor(sa.body)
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
				o.draggingBody.PointerUp(float64(pt.X), float64(pt.Y), nowSeconds())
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

func (o *OverlayHost) queryActiveWindowTopBar() ActiveWindowTopBar {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 || fg == o.hwnd {
		return ActiveWindowTopBar{}
	}
	vis, _, _ := procIsWindowVisible.Call(fg)
	zoom, _, _ := procIsZoomed.Call(fg)
	if vis == 0 || zoom != 0 {
		return ActiveWindowTopBar{}
	}
	var rc winRect
	ret, _, _ := procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&rc)))
	minW := int32(math.Round(240.0 * o.dpiScale))
	minH := int32(math.Round(120.0 * o.dpiScale))
	if ret == 0 || rc.Right-rc.Left < minW || rc.Bottom-rc.Top < minH {
		return ActiveWindowTopBar{}
	}
	monWork := getMonitorWorkAreaForPoint((rc.Left+rc.Right)/2, rc.Top)
	topPad := int32(math.Round(56.0 * o.dpiScale))
	botPad := int32(math.Round(100.0 * o.dpiScale))
	if rc.Top < monWork.Top+topPad || rc.Top > monWork.Bottom-botPad {
		return ActiveWindowTopBar{}
	}
	return ActiveWindowTopBar{
		Valid: true,
		Left:  float64(maxInt(int(monWork.Left), int(rc.Left))),
		Right: float64(minInt(int(monWork.Right), int(rc.Right))),
		TopY:  float64(rc.Top),
	}
}

func (o *OverlayHost) syncFromController() {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings
	o.hiddenAtomic.Store(st.PetHidden)
	o.perchAtomic.Store(st.PerchOnWindows)
	o.syncTrayTooltipAndVisibility(snap)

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

	effMainScale := st.MainScale * o.dpiScale
	atlas := o.ctrl.LoadAtlas(st.PackID, st.VariantID)
	needReload := o.mainBody == nil || o.mainBody.Atlas != atlas || o.activePack != st.PackID || o.activeVar != st.VariantID
	if needReload {
		o.activePack, o.activeVar = st.PackID, st.VariantID
		if o.mainBody == nil {
			startX := float64(o.primaryWork.Right) - 120.0*o.dpiScale
			o.mainBody = NewCatActor("main", false, atlas,
				float64(o.primaryWork.Left), float64(o.primaryWork.Top),
				float64(o.primaryWork.Right), float64(o.primaryWork.Bottom),
				effMainScale, startX, true)
		} else {
			o.mainBody.Atlas = atlas
			o.mainBody.SquashVel += 1.2
			o.mainBody.TriggerGesture(GesturePawWave)
			o.mainBody.MarkDirty()
		}
	}
	o.mainBody.Scale = effMainScale
	o.mainBody.SetExternalStatus(snap.Status)

	if snap.SpeechText != "" && snap.SpeechText != o.speechText {
		o.speechText = snap.SpeechText
		dur := math.Max(4.8, float64(len([]rune(o.speechText)))*0.08+3.0)
		o.speechClearAt = nowSeconds() + dur
		o.mainBody.MarkDirty()
	}

	o.syncSubagents(snap.Subagents, st.SubagentScale*o.dpiScale)
	if !o.isHidden {
		o.renderFrame(true)
	}
}

func (o *OverlayHost) syncSubagents(items []SubagentItem, subScale float64) {
	existing := make(map[string]*subagentActor, len(o.subActors))
	for _, sa := range o.subActors {
		existing[sa.item.ID] = sa
	}
	next := make([]*subagentActor, 0, len(items))
	hostWork := o.primaryWork
	stepOff := 96.0 * o.dpiScale
	baseX := float64(hostWork.Right) - 210.0*o.dpiScale
	if o.mainBody != nil {
		hostWork = winRect{
			Left: int32(math.Round(o.mainBody.WorkLeft)), Top: int32(math.Round(o.mainBody.WorkTop)),
			Right: int32(math.Round(o.mainBody.WorkRight)), Bottom: int32(math.Round(o.mainBody.WorkBottom)),
		}
		baseX = o.mainBody.X - 110.0*o.dpiScale
	}
	for i, it := range items {
		if sa, ok := existing[it.ID]; ok {
			sa.item = it
			sa.body.Scale = subScale
			sa.body.SetExternalStatus(it.Status)
			next = append(next, sa)
			continue
		}
		atlas := o.ctrl.PickSubagentAtlas(i)
		pad := 70.0 * o.dpiScale
		sx := clampFloat(baseX-float64(i)*stepOff, float64(hostWork.Left)+pad, float64(hostWork.Right)-pad)
		body := NewCatActor(it.ID, true, atlas,
			float64(hostWork.Left), float64(hostWork.Top),
			float64(hostWork.Right), float64(hostWork.Bottom),
			subScale, sx, true)
		body.SetExternalStatus(it.Status)
		var ov *bool
		if v, ok := o.subOverrides[it.ID]; ok {
			val := v
			ov = &val
		}
		next = append(next, &subagentActor{item: it, body: body, localOverride: ov})
	}
	o.subActors = next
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
		px, py := float64(pt.X), float64(pt.Y)
		o.mainBody.UpdateCursor(px, py, nowSec)
		for _, sa := range o.subActors {
			sa.body.UpdateCursor(px, py, nowSec)
		}
	}

	o.mainBody.Step(dt, nowSec, st.Roam, st.Temperament)
	interactive := o.draggingBody != nil || o.mainBody.IsInteractiveMotion()
	highFreq := o.mainBody.IsHighFreqActive(nowSec) || o.speechText != ""
	anyDirty := o.mainBody.IsVisuallyDirty()
	for _, sa := range o.subActors {
		sa.body.Step(dt, nowSec, "off", st.Temperament)
		if sa.body.IsInteractiveMotion() {
			interactive = true
		}
		if sa.body.IsHighFreqActive(nowSec) {
			highFreq = true
		}
		if sa.body.IsVisuallyDirty() {
			anyDirty = true
		}
	}

	o.ensureTimer(uint32(FrameIntervalMsForMotion(st.PowerSaverFps, interactive, highFreq)))
	if anyDirty || interactive || o.speechText != "" {
		o.renderFrame(false)
	}
}

func (o *OverlayHost) hitTestActor(px, py float64) (*CatActor, *subagentActor) {
	for i := len(o.subActors) - 1; i >= 0; i-- {
		if i < len(o.lastSubPoses) && o.subActors[i].body.Atlas != nil && o.subActors[i].body.Atlas.HitTestPoseOpaque(o.lastSubPoses[i], px, py) {
			return o.subActors[i].body, o.subActors[i]
		}
	}
	if o.mainBody != nil && o.mainBody.Atlas != nil && o.mainBody.Atlas.HitTestPoseOpaque(o.lastMainPose, px, py) {
		return o.mainBody, nil
	}
	for i := len(o.subActors) - 1; i >= 0; i-- {
		if o.subActors[i].body.HitTest(px, py) {
			return o.subActors[i].body, o.subActors[i]
		}
	}
	if o.mainBody != nil && o.mainBody.HitTest(px, py) {
		return o.mainBody, nil
	}
	return nil, nil
}

func (o *OverlayHost) snapActorToNearestMonitor(body *CatActor) {
	if body == nil {
		return
	}
	cx, cy := body.X, body.Y
	if body.State == StateHeld {
		cx, cy = body.HoldX, body.HoldY
	}
	rc := getMonitorWorkAreaForPoint(int32(math.Round(cx)), int32(math.Round(cy)))
	if body == o.draggingBody && body.State == StateHeld {
		body.UpdateDragWorkArea(float64(rc.Left), float64(rc.Top), float64(rc.Right), float64(rc.Bottom))
	} else {
		body.SetWorkArea(float64(rc.Left), float64(rc.Top), float64(rc.Right), float64(rc.Bottom))
	}
}

func (o *OverlayHost) syncDraggingMonitor(pt winPoint) {
	if o.draggingBody == nil {
		return
	}
	rc := getMonitorWorkAreaForPoint(pt.X, pt.Y)
	o.draggingBody.UpdateDragWorkArea(float64(rc.Left), float64(rc.Top), float64(rc.Right), float64(rc.Bottom))
}

func (o *OverlayHost) onPointerDown() {
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	px, py := float64(pt.X), float64(pt.Y)
	body, _ := o.hitTestActor(px, py)
	if body == nil {
		return
	}
	o.draggingBody = body
	body.PointerDown(px, py, nowSeconds())
	if body.State == StateHeld {
		o.syncDraggingMonitor(pt)
	}
	procSetCapture.Call(o.hwnd)
	o.ensureTimer(16)
	o.renderFrame(true)
}

func (o *OverlayHost) onPointerMove() {
	pt, ok := getCursorScreenPos()
	if !ok || o.draggingBody == nil {
		return
	}
	o.syncDraggingMonitor(pt)
	o.draggingBody.PointerMove(float64(pt.X), float64(pt.Y), nowSeconds())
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
	o.draggingBody.PointerUp(float64(pt.X), float64(pt.Y), nowSeconds())
	o.draggingBody = nil
	procReleaseCapture.Call()
	o.ensureTimer(16)
	o.renderFrame(true)
}

func (o *OverlayHost) onRightClick() {
	pt, ok := getCursorScreenPos()
	if !ok {
		return
	}
	_, sub := o.hitTestActor(float64(pt.X), float64(pt.Y))
	o.showContextMenu(pt.X, pt.Y, sub)
}

func (o *OverlayHost) renderFrame(force bool) {
	if o.isHidden || o.mainBody == nil || o.hwnd == 0 {
		return
	}
	nowSec := nowSeconds()
	snap := o.ctrl.RenderState()
	st := snap.Settings

	mainPose := o.mainBody.CurrentPose(nowSec, st.Temperament)
	subPoses := make([]PetPose, len(o.subActors))
	for i, sa := range o.subActors {
		subPoses[i] = sa.body.CurrentPose(nowSec, st.Temperament)
	}
	o.lastMainPose = mainPose
	o.lastSubPoses = subPoses

	padX := 140.0 * o.dpiScale
	padY := 108.0 * o.dpiScale
	subPadX := 115.0 * o.dpiScale
	subPadY := 84.0 * o.dpiScale
	minX, maxX := mainPose.DrawLeft-padX, mainPose.DrawLeft+float64(mainPose.DrawW)+padX
	minY := math.Min(mainPose.HeadTopY-padY, mainPose.ShadowY-mainPose.ShadowRY-8)
	maxY := math.Max(mainPose.DrawTop+float64(mainPose.DrawH), mainPose.ShadowY+mainPose.ShadowRY) + 18*o.dpiScale
	for _, p := range o.mainBody.Particles {
		minX, maxX = math.Min(minX, p.X-18), math.Max(maxX, p.X+18)
		minY, maxY = math.Min(minY, p.Y-18), math.Max(maxY, p.Y+18)
	}
	for i, sp := range subPoses {
		minX, maxX = math.Min(minX, sp.DrawLeft-subPadX), math.Max(maxX, sp.DrawLeft+float64(sp.DrawW)+subPadX)
		minY = math.Min(minY, math.Min(sp.HeadTopY-subPadY, sp.ShadowY-sp.ShadowRY-8))
		maxY = math.Max(maxY, math.Max(sp.DrawTop+float64(sp.DrawH), sp.ShadowY+sp.ShadowRY)+16*o.dpiScale)
		for _, p := range o.subActors[i].body.Particles {
			minX, maxX = math.Min(minX, p.X-18), math.Max(maxX, p.X+18)
			minY, maxY = math.Min(minY, p.Y-18), math.Max(maxY, p.Y+18)
		}
	}

	vr := o.virtualRect
	if vr.Right <= vr.Left || vr.Bottom <= vr.Top {
		vr = getVirtualScreenRect()
		o.virtualRect = vr
	}
	vl, vt, vrRight, vb := float64(vr.Left), float64(vr.Top), float64(vr.Right), float64(vr.Bottom)+28*math.Max(1.0, o.dpiScale)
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
	winX, winY := int(minX), int(minY)
	if winX+needW > int(vrRight) {
		winX = maxInt(int(vl), int(vrRight)-needW)
	}
	if winY+needH > int(vb) {
		winY = maxInt(int(vt), int(vb)-needH)
	}

	pal := o.currentGlassPalette(nowSec)
	teleText := FormatCapsuleTelemetryForStatus(snap.Telemetry, snap.Status, st.ShowTelemetryBar)
	stateHash := fmt.Sprintf("%d:%d:%d:%d|%d:%d:%v:%.1f:%d:%d:%d:%d|%s|%s|%s|%s|%v|%d|%d",
		winX, winY, needW, needH,
		mainPose.Row, mainPose.Col, mainPose.Mirrored, mainPose.TiltDeg,
		mainPose.DrawW, mainPose.DrawH, int(math.Round(mainPose.DrawLeft)), int(math.Round(mainPose.DrawTop)),
		snap.Status, snap.Badge, teleText, o.speechText, pal.isDark, len(o.mainBody.Particles), len(o.subActors),
	)
	if !force && len(o.subActors) == 0 && len(o.mainBody.Particles) == 0 && stateHash == o.lastStateHash {
		return
	}
	o.lastStateHash = stateHash

	if o.canvas == nil || o.canvas.w != needW || o.canvas.h != needH {
		if o.canvas != nil {
			o.canvas.destroy()
		}
		o.canvas = newDIBSurface(needW, needH)
	}
	clear(o.canvas.pixels)

	for i, sa := range o.subActors {
		sp := subPoses[i]
		o.drawShadow(winX, winY, sp)
		o.blitNRGBA(sp.Frame, int(math.Round(sp.DrawLeft))-winX, int(math.Round(sp.DrawTop))-winY)
		o.drawParticles(winX, winY, sa.body.Particles)
		o.drawSubagentHUD(winX, winY, sa, sp, st, pal)
	}

	o.drawShadow(winX, winY, mainPose)
	o.blitNRGBA(mainPose.Frame, int(math.Round(mainPose.DrawLeft))-winX, int(math.Round(mainPose.DrawTop))-winY)
	o.drawParticles(winX, winY, o.mainBody.Particles)
	o.drawMainHUD(winX, winY, mainPose, snap, teleText, pal)

	screenDC, _, _ := procGetDC.Call(0)
	ptDst := winPoint{X: int32(winX), Y: int32(winY)}
	sz := winSize{CX: int32(needW), CY: int32(needH)}
	ptSrc := winPoint{X: 0, Y: 0}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: 1}
	procUpdateLayeredWindow.Call(
		o.hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)),
		o.canvas.dc, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha,
	)
	procReleaseDC.Call(0, screenDC)
}

func (o *OverlayHost) scPx(pt float64) int {
	return maxInt(1, int(math.Round(pt*o.dpiScale)))
}

func (o *OverlayHost) drawGlassCapsule(x, y, w, h, radius int, pal winGlassPalette, tailH, tailCX int) {
	if w <= 0 || h <= 0 {
		return
	}
	rad := float64(minInt(radius, minInt(w/2, h/2)))
	// 柔和外投影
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

	// 暖磨砂轻玻璃底色 + 1px 抗锯齿细描边（含底部可选 5pt 小指向尾尖）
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

func (o *OverlayHost) drawMainHUD(winX, winY int, pose PetPose, snap RenderSnapshot, teleText string, pal winGlassPalette) {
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
	tele := strings.TrimSpace(teleText)

	// 主猫状态 + 遥测合二为一轻玻璃胶囊（24pt 高、12pt 圆角、左右 10pt 内边距）
	if badge != "" || tele != "" {
		pillH := maxInt(22, o.scPx(24))
		padX := o.scPx(10)
		dotD := maxInt(6, o.scPx(6.5))
		gapDot := o.scPx(5.5)
		gapDiv := o.scPx(6)
		badgeW := 0
		if badge != "" {
			badgeW = minInt(o.scPx(136), o.measureText(o.fontSm, badge))
		}
		teleW := 0
		if tele != "" {
			maxTeleW := o.scPx(150)
			if badge == "" {
				maxTeleW = o.scPx(176)
			}
			teleW = minInt(maxTeleW, o.measureText(o.fontSm, tele))
		}
		totalW := padX * 2
		if badge != "" {
			totalW += dotD + gapDot + badgeW
		}
		if badge != "" && tele != "" {
			totalW += gapDiv*2 + 1
		}
		if tele != "" {
			totalW += teleW
		}
		minPillW := o.scPx(54)
		if badge == "" {
			minPillW = pillH
		}
		pw := clampInt(totalW, minPillW, o.scPx(284))
		px := clampInt(cx-pw/2, 6, o.canvas.w-pw-6)
		py := curBottom - pillH
		if py >= 4 {
			o.drawGlassCapsule(px, py, pw, pillH, o.scPx(12), pal, 0, 0)
			if badge == "" && tele != "" {
				o.renderTextBlitAlpha(o.fontSm, tele, px, py, pw, pillH, pal.subR, pal.subG, pal.subB, pal.subA, true, false)
			} else {
				curX := px + padX
				if badge != "" {
					dr, dg, db := statusDotRGB(snap.Status)
					o.fillCircle(curX+dotD/2, py+pillH/2, float64(dotD)*0.5, dr, dg, db, 255)
					curX += dotD + gapDot
					o.drawTextLeftAlpha(o.fontSm, badge, curX, py, badgeW+4, pillH, pal.textR, pal.textG, pal.textB, 255)
					curX += badgeW
				}
				if badge != "" && tele != "" {
					curX += gapDiv
					divH := maxInt(8, o.scPx(10))
					divY := py + (pillH-divH)/2
					for yy := divY; yy < divY+divH; yy++ {
						o.blendPixel(curX, yy, pal.divR, pal.divG, pal.divB, pal.divA)
					}
					curX += 1 + gapDiv
				}
				if tele != "" {
					o.drawTextLeftAlpha(o.fontSm, tele, curX, py, maxInt(8, px+pw-padX-curX+2), pillH, pal.subR, pal.subG, pal.subB, pal.subA)
				}
			}
			curBottom = py - o.scPx(6)
		}
	}

	// 头顶对话气泡（同款暖玻璃、11pt 圆角、11pt/6pt 内边距、最大宽 210pt、最多 2 行折行、底部 5pt 小指向尾尖）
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
			if py >= 4 {
				tailCX := clampInt(cx, px+o.scPx(16), px+bw-o.scPx(16))
				o.drawGlassCapsule(px, py, bw, bh, o.scPx(11), pal, tailH, tailCX)
				o.renderMultilineCenteredText(o.fontMain, msg, px+(bw-tw)/2, py+(bh-th)/2, tw+2, th+2, pal.textR, pal.textG, pal.textB, 255)
			}
		}
	}
}

func (o *OverlayHost) drawSubagentHUD(winX, winY int, sa *subagentActor, pose PetPose, st PetSettings, pal winGlassPalette) {
	visible := st.ShowSubagentHud
	if sa.localOverride != nil {
		visible = *sa.localOverride
	}
	if !visible {
		return
	}
	showName := st.ShowSubagentName
	prog := truncateRunes(strings.TrimSpace(sa.item.ProgressText), 18)
	showProg := st.ShowSubagentProgress && prog != ""
	showBar := st.ShowSubagentBar && sa.item.ProgressPercent != nil
	if !showName && !showProg && !showBar {
		return
	}
	cx := int(math.Round(pose.HeadX)) - winX
	name := truncateRunes(firstNonEmpty(sa.item.Name, sa.item.Role, sa.item.ID), 16)
	padX := o.scPx(9)
	dotD := maxInt(5, o.scPx(6))

	contentW := o.scPx(60)
	if showName {
		contentW = maxInt(contentW, padX*2+dotD+o.scPx(5)+o.measureText(o.fontSm, name))
	}
	if showProg {
		contentW = maxInt(contentW, padX*2+o.measureText(o.fontSm, prog))
	}
	if showBar {
		contentW = maxInt(contentW, o.scPx(88))
	}
	pw := clampInt(contentW, o.scPx(68), o.scPx(196))
	singleRow := (showName && !showProg && !showBar) || (!showName && showProg && !showBar)
	rowH := o.scPx(15)
	ph := o.scPx(22)
	if !singleRow {
		ph = o.scPx(10)
		if showName {
			ph += rowH
		}
		if showName && showProg {
			ph += o.scPx(2)
		}
		if showProg {
			ph += rowH
		}
		if showBar {
			ph += o.scPx(8)
		}
	}

	px := clampInt(cx-pw/2, 4, o.canvas.w-pw-4)
	py := maxInt(4, int(math.Round(pose.HeadTopY))-winY-ph-o.scPx(6))
	o.drawGlassCapsule(px, py, pw, ph, o.scPx(11), pal, 0, 0)

	if singleRow {
		if showName {
			dr, dg, db := statusDotRGB(sa.item.Status)
			o.fillCircle(px+padX+dotD/2, py+ph/2, float64(dotD)*0.5, dr, dg, db, 255)
			nx := px + padX + dotD + o.scPx(5)
			o.drawTextLeftAlpha(o.fontSm, name, nx, py, pw-(nx-px)-padX+2, ph, pal.textR, pal.textG, pal.textB, 255)
		} else {
			o.drawTextLeftAlpha(o.fontSm, prog, px+padX, py, pw-padX*2+2, ph, pal.subR, pal.subG, pal.subB, pal.subA)
		}
		return
	}

	cy := py + o.scPx(5)
	if showName {
		dr, dg, db := statusDotRGB(sa.item.Status)
		o.fillCircle(px+padX+dotD/2, cy+rowH/2, float64(dotD)*0.5, dr, dg, db, 255)
		nx := px + padX + dotD + o.scPx(5)
		o.drawTextLeftAlpha(o.fontSm, name, nx, cy, pw-(nx-px)-padX+2, rowH, pal.textR, pal.textG, pal.textB, 255)
		cy += rowH + o.scPx(2)
	}
	if showProg {
		o.drawTextLeftAlpha(o.fontSm, prog, px+padX, cy, pw-padX*2+2, rowH, pal.subR, pal.subG, pal.subB, pal.subA)
		cy += rowH
	}
	if showBar && sa.item.ProgressPercent != nil {
		pct := clampFloat(float64(*sa.item.ProgressPercent), 0, 100) / 100.0
		barW := pw - padX*2
		barH := maxInt(3, o.scPx(3.5))
		by := cy + o.scPx(3)
		o.fillRoundedRect(px+padX, by, barW, barH, 2, pal.trackR, pal.trackG, pal.trackB, pal.trackA)
		o.fillRoundedRect(px+padX, by, maxInt(4, int(math.Round(float64(barW)*pct))), barH, 2, 16, 185, 129, 240)
	}
}

func (o *OverlayHost) blendPixel(x, y int, r, g, b, a uint8) {
	if a == 0 || o.canvas == nil || x < 0 || y < 0 || x >= o.canvas.w || y >= o.canvas.h {
		return
	}
	idx := (y*o.canvas.w + x) * 4
	pix := o.canvas.pixels
	sa := uint32(a)
	inv := 255 - sa
	sb, sg, sr := (uint32(b)*sa)/255, (uint32(g)*sa)/255, (uint32(r)*sa)/255
	pix[idx+0] = uint8(minUint32(255, sb+(uint32(pix[idx+0])*inv)/255))
	pix[idx+1] = uint8(minUint32(255, sg+(uint32(pix[idx+1])*inv)/255))
	pix[idx+2] = uint8(minUint32(255, sr+(uint32(pix[idx+2])*inv)/255))
	pix[idx+3] = uint8(minUint32(255, sa+(uint32(pix[idx+3])*inv)/255))
}

func (o *OverlayHost) blitNRGBA(src *image.NRGBA, dstX, dstY int) {
	if src == nil || o.canvas == nil {
		return
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for sy := 0; sy < sh; sy++ {
		ty := dstY + sy
		if ty < 0 || ty >= o.canvas.h {
			continue
		}
		sRow, dRow := sy*src.Stride, ty*o.canvas.w*4
		for sx := 0; sx < sw; sx++ {
			tx := dstX + sx
			if tx < 0 || tx >= o.canvas.w {
				continue
			}
			si := sRow + sx*4
			sa := uint32(src.Pix[si+3])
			if sa == 0 {
				continue
			}
			di := dRow + tx*4
			sr, sg, sb := (uint32(src.Pix[si+0])*sa)/255, (uint32(src.Pix[si+1])*sa)/255, (uint32(src.Pix[si+2])*sa)/255
			if sa == 255 {
				o.canvas.pixels[di+0], o.canvas.pixels[di+1], o.canvas.pixels[di+2], o.canvas.pixels[di+3] = uint8(sb), uint8(sg), uint8(sr), 255
				continue
			}
			inv := 255 - sa
			o.canvas.pixels[di+0] = uint8(minUint32(255, sb+(uint32(o.canvas.pixels[di+0])*inv)/255))
			o.canvas.pixels[di+1] = uint8(minUint32(255, sg+(uint32(o.canvas.pixels[di+1])*inv)/255))
			o.canvas.pixels[di+2] = uint8(minUint32(255, sr+(uint32(o.canvas.pixels[di+2])*inv)/255))
			o.canvas.pixels[di+3] = uint8(minUint32(255, sa+(uint32(o.canvas.pixels[di+3])*inv)/255))
		}
	}
}

func (o *OverlayHost) drawShadow(winX, winY int, pose PetPose) {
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

func (o *OverlayHost) fillRoundedRect(x, y, w, h, radius int, r, g, b, a uint8) {
	if w <= 0 || h <= 0 {
		return
	}
	rad := float64(minInt(radius, minInt(w/2, h/2)))
	x0, y0, x1, y1 := maxInt(0, x), maxInt(0, y), minInt(o.canvas.w, x+w), minInt(o.canvas.h, y+h)
	for py := y0; py < y1; py++ {
		ly := float64(py-y) + 0.5
		for px := x0; px < x1; px++ {
			lx := float64(px-x) + 0.5
			dx := math.Max(0, math.Max(rad-lx, lx-(float64(w)-rad)))
			dy := math.Max(0, math.Max(rad-ly, ly-(float64(h)-rad)))
			if cov := clampFloat(rad+0.5-math.Hypot(dx, dy), 0, 1); cov > 0 {
				o.blendPixel(px, py, r, g, b, uint8(math.Round(cov*float64(a))))
			}
		}
	}
}

func (o *OverlayHost) drawParticles(winX, winY int, particles []PetParticle) {
	for _, p := range particles {
		alpha := uint8(math.Round(clampFloat(1.0-(p.Age/math.Max(0.01, p.Life)), 0, 1) * 235.0))
		px, py := int(math.Round(p.X))-winX, int(math.Round(p.Y))-winY
		switch p.Kind {
		case ParticleHeart:
			rad := p.Size * 0.34
			o.fillCircle(px-int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			o.fillCircle(px+int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			o.fillCircle(px, py+int(rad*0.5), rad*0.9, p.R, p.G, p.B, alpha)
		case ParticleZ:
			o.drawTextCentered(o.fontSm, "Z", px-8, py-8, 16, 16, p.R, p.G, p.B)
		default:
			o.fillCircle(px, py, p.Size*0.45, p.R, p.G, p.B, alpha)
		}
	}
}

func (o *OverlayHost) measureText(font uintptr, text string) int {
	if o.textBuf == nil || text == "" {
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
	if o.textBuf == nil || text == "" || maxTextW <= 8 {
		return 0, 0
	}
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0, 0
	}
	rc := winRect{Right: int32(minInt(maxTextW, o.textBuf.w)), Bottom: int32(o.textBuf.h)}
	procDrawTextW.Call(o.textBuf.dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), dtCalcRect|dtWordBreak|dtNoPrefix)
	maxH := o.scPx(38)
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
	if o.textBuf == nil || o.canvas == nil || text == "" || maxW <= 2 || maxH <= 2 || a == 0 {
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
		flags |= dtWordBreak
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

func (o *OverlayHost) loadAppIcon() uintptr {
	if pngBytes, ok := readEmbeddedFile("brand/app-icon.png"); ok {
		if hicon := createIconFromPNGBytes(pngBytes, 32); hicon != 0 {
			return hicon
		}
	}
	if hicon, _, _ := procLoadIconW.Call(o.hInst, 1); hicon != 0 {
		return hicon
	}
	hicon, _, _ := procLoadIconW.Call(0, 32512)
	return hicon
}

func createIconFromPNGBytes(raw []byte, size int) uintptr {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0
	}
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	if png.Encode(&buf, dst) != nil || buf.Len() == 0 {
		return 0
	}
	b := buf.Bytes()
	hicon, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return hicon
}

func createUIFont(heightPx, weight int) uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	hFont, _, _ := procCreateFontW.Call(uintptr(uint32(int32(-heightPx))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
	return hFont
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

func getMonitorWorkAreaForPoint(x, y int32) winRect {
	var hMon uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		packedPt := uintptr(uint64(uint32(x)) | (uint64(uint32(y)) << 32))
		hMon, _, _ = procMonitorFromPoint.Call(packedPt, monitorDefaultToNearest)
	} else {
		hMon, _, _ = procMonitorFromPoint.Call(uintptr(uint32(x)), uintptr(uint32(y)), monitorDefaultToNearest)
	}
	if hMon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if ret != 0 && mi.rcWork.Right > mi.rcWork.Left && mi.rcWork.Bottom > mi.rcWork.Top {
			return mi.rcWork
		}
	}
	return getPrimaryWorkArea()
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
