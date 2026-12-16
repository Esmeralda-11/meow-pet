//go:build windows

package main

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"strings"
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
	procEnumDisplayMonitors      = user32.NewProc("EnumDisplayMonitors")
	procEnumDisplayDevicesW      = user32.NewProc("EnumDisplayDevicesW")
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
	monitorInfoFlagPrimary  = 1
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

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
	szDevice  [32]uint16
}

type displayDeviceW struct {
	cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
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

func newDIBSurface(w, h int) *dibSurface {
	w, h = clampInt(w, 1, maxOverlayCanvasSide), clampInt(h, 1, maxOverlayCanvasSide)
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
	bi.bmiHeader.biWidth, bi.bmiHeader.biHeight = int32(w), int32(-h)
	bi.bmiHeader.biPlanes, bi.bmiHeader.biBitCount, bi.bmiHeader.biCompression = 1, 32, biRGB

	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	runtime.KeepAlive(&bi)
	runtime.KeepAlive(&bits)
	if hbmp == 0 || bits == nil {
		if hbmp != 0 {
			procDeleteObject.Call(hbmp)
		}
		procDeleteDC.Call(memDC)
		return nil
	}
	old, _, _ := procSelectObject.Call(memDC, hbmp)
	return &dibSurface{
		dc:     memDC,
		bmp:    hbmp,
		oldBmp: old,
		w:      w,
		h:      h,
		pixels: unsafe.Slice((*byte)(bits), w*h*4),
	}
}

func (s *dibSurface) valid() bool {
	return s != nil && s.dc != 0 && s.bmp != 0 && s.w > 0 && s.h > 0 &&
		s.w <= maxOverlayCanvasSide && s.h <= maxOverlayCanvasSide && len(s.pixels) >= s.w*s.h*4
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

func shellOpenURLWin32(target string) bool {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(target)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShowNormal)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(file)
	return r > 32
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
	hicon, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&b[0])),
		uintptr(len(b)),
		1,
		0x00030000,
		uintptr(size),
		uintptr(size),
		0,
	)
	runtime.KeepAlive(b)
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
	hFont, _, _ := procCreateFontW.Call(
		uintptr(uint32(int32(-heightPx))),
		0,
		0,
		0,
		uintptr(weight),
		0,
		0,
		0,
		1,
		0,
		0,
		4,
		0,
		uintptr(unsafe.Pointer(face)),
	)
	runtime.KeepAlive(face)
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
	runtime.KeepAlive(&buf)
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
	runtime.KeepAlive(&rc)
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
	return winRect{
		Left:   int32(vx),
		Top:    int32(vy),
		Right:  int32(vx) + int32(vw),
		Bottom: int32(vy) + int32(vh),
	}
}

func getCursorScreenPos() (winPoint, bool) {
	var pt winPoint
	ret, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	runtime.KeepAlive(&pt)
	return pt, ret != 0
}

func nowSeconds() float64 {
	return float64(time.Now().UnixNano()) / 1e9
}

func minUint32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}
