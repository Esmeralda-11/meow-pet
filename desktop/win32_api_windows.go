//go:build windows

package main

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"strings"
	"sync"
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
)

var (
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procUpdateLayeredWindow           = user32.NewProc("UpdateLayeredWindow")
	procGetWindowLongPtrW             = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW             = user32.NewProc("SetWindowLongPtrW")
	procSystemParametersInfoW         = user32.NewProc("SystemParametersInfoW")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	procEnumDisplayDevicesW           = user32.NewProc("EnumDisplayDevicesW")
	procMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procSetTimer                      = user32.NewProc("SetTimer")
	procKillTimer                     = user32.NewProc("KillTimer")
	procSetCapture                    = user32.NewProc("SetCapture")
	procReleaseCapture                = user32.NewProc("ReleaseCapture")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procGetDoubleClickTime            = user32.NewProc("GetDoubleClickTime")
	procRegisterHotKey                = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey              = user32.NewProc("UnregisterHotKey")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procLoadIconW                     = user32.NewProc("LoadIconW")
	procCreateIconFromResourceEx      = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon                   = user32.NewProc("DestroyIcon")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procIsWindow                      = user32.NewProc("IsWindow")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procIsIconic                      = user32.NewProc("IsIconic")
	procIsZoomed                      = user32.NewProc("IsZoomed")
	procGetClassNameW                 = user32.NewProc("GetClassNameW")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procDrawTextW                     = user32.NewProc("DrawTextW")
)

var (
	procGetDeviceCaps      = gdi32.NewProc("GetDeviceCaps")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procCreateFontW        = gdi32.NewProc("CreateFontW")
	procGetTextFaceW       = gdi32.NewProc("GetTextFaceW")
	procSetBkMode          = gdi32.NewProc("SetBkMode")
	procSetTextColor       = gdi32.NewProc("SetTextColor")
)

var (
	procSetProcessDpiAwareness = shcore.NewProc("SetProcessDpiAwareness")
	procGetDpiForMonitor       = shcore.NewProc("GetDpiForMonitor")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW          = shell32.NewProc("ShellExecuteW")
	procRegGetValueW           = advapi32.NewProc("RegGetValueW")
	procDwmGetWindowAttribute  = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	wsPopup                                             = 0x80000000
	wsExTopmost, wsExTransparent, wsExToolWindow        = 0x00000008, 0x00000020, 0x00000080
	wsExLayered, wsExNoActivate                         = 0x00080000, 0x08000000
	swHide, swShowNormal, swShowNoActivate              = 0, 1, 4
	gwlExStyle                                          = ^uintptr(19)
	wmNull, wmDestroy, wmSettingChange, wmDisplayChange = 0x0000, 0x0002, 0x001A, 0x007E
	wmNcHitTest, wmTimer, wmMouseMove                   = 0x0084, 0x0113, 0x0200
	wmLButtonDown, wmLButtonUp, wmLButtonDblClk         = 0x0201, 0x0202, 0x0203
	wmRButtonUp, wmCaptureChanged, wmDpiChanged         = 0x0205, 0x0215, 0x02E0
	wmHotKey, wmAppSync, wmAppQuit, wmAppResetPos       = 0x0312, 0x8001, 0x8002, 0x8003
	wmTrayCallback, maxOverlayCanvasSide                = 0x8010, 2800
	htTransparent, htClient                             = ^uintptr(0), uintptr(1)
	spiGetWorkArea, smCxSmIcon                          = 0x0030, 49
	smXVirtualScreen, smYVirtualScreen                  = 76, 77
	smCXVirtualScreen, smCYVirtualScreen                = 78, 79
	monitorDefaultToNearest, monitorInfoFlagPrimary     = 2, 1
	mdtEffectiveDpi, ulwAlpha, dibRGBColors, biRGB      = 0, 0x00000002, 0, 0
	dwmwaExtendedFrameBounds, dwmwaCloaked              = 9, 14
	dtLeft, dtCenter, dtVCenter, dtWordBreak            = 0x00000000, 0x00000001, 0x00000004, 0x00000010
	dtSingleLine, dtCalcRect, dtNoPrefix                = 0x00000020, 0x00000400, 0x00000800
	dtEditControl, dtEndEllipsis                        = 0x00002000, 0x00008000
	hkeyCurrentUser, rrfRtRegDword                      = uintptr(0x80000001), uintptr(0x00000010)
	modAlt, modShift, modNoRepeat, vkW                  = 0x0001, 0x0004, 0x4000, 0x57
	hotKeyID, timerTickID, timerTrayClickID             = 1, 1, 2
)

type wndClassExW struct {
	cbSize, style                    uint32
	lpfnWndProc                      uintptr
	cbClsExtra, cbWndExtra           int32
	hInstance, hIcon, hCursor, hbrBg uintptr
	lpszMenuName, lpszClassName      *uint16
	hIconSm                          uintptr
}

type winPoint struct{ X, Y int32 }
type winSize struct{ CX, CY int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }
type monitorInfo struct {
	cbSize            uint32
	rcMonitor, rcWork winRect
	dwFlags           uint32
}
type monitorInfoExW struct {
	cbSize            uint32
	rcMonitor, rcWork winRect
	dwFlags           uint32
	szDevice          [32]uint16
}
type displayDeviceW struct {
	cb                  uint32
	DeviceName          [32]uint16
	DeviceString        [128]uint16
	StateFlags          uint32
	DeviceID, DeviceKey [128]uint16
}
type winMsg struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	pt             winPoint
}
type bitmapInfo struct {
	bmiHeader struct {
		biSize                           uint32
		biWidth, biHeight                int32
		biPlanes, biBitCount             uint16
		biCompression, biSizeImage       uint32
		biXPelsPerMeter, biYPelsPerMeter int32
		biClrUsed, biClrImportant        uint32
	}
	bmiColors [1]uint32
}
type blendFunction struct{ BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte }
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
	isDark                                                  bool
	fillR, fillG, fillB, fillA                              uint8
	borderR, borderG, borderB, borderA, textR, textG, textB uint8
	shadowOffY, shadowSpread                                int
	shadowAlpha                                             uint8
}

func createOverlayPopupWindow(
	once *sync.Once, cbOut *uintptr, wndProc func(uintptr, uintptr, uintptr, uintptr) uintptr,
	hInst, hIcon uintptr, withCursor bool, className, titleName string, exStyle uintptr, w, h int,
) (uintptr, error) {
	cls, _ := syscall.UTF16PtrFromString(className)
	title, _ := syscall.UTF16PtrFromString(titleName)
	once.Do(func() {
		*cbOut = syscall.NewCallback(wndProc)
		var cur uintptr
		if withCursor {
			cur, _, _ = procLoadCursorW.Call(0, 32512)
		}
		wc := wndClassExW{
			cbSize: uint32(unsafe.Sizeof(wndClassExW{})), lpfnWndProc: *cbOut,
			hInstance: hInst, hIcon: hIcon, hIconSm: hIcon, hCursor: cur, lpszClassName: cls,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(&wc)
		runtime.KeepAlive(cls)
	})
	hwnd, _, err := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), uintptr(wsPopup),
		0, 0, uintptr(w), uintptr(h), 0, 0, hInst, 0,
	)
	runtime.KeepAlive(cls)
	runtime.KeepAlive(title)
	return hwnd, err
}

func createScreenMemDC() uintptr {
	screenDC, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
	return memDC
}

func newDIBSurface(w, h int) *dibSurface {
	w, h = clampInt(w, 1, maxOverlayCanvasSide), clampInt(h, 1, maxOverlayCanvasSide)
	memDC := createScreenMemDC()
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
	return &dibSurface{dc: memDC, bmp: hbmp, oldBmp: old, w: w, h: h, pixels: unsafe.Slice((*byte)(bits), w*h*4)}
}

func (s *dibSurface) valid() bool {
	return s != nil && s.dc != 0 && s.bmp != 0 && s.w > 0 && s.h > 0 &&
		s.w <= maxOverlayCanvasSide && s.h <= maxOverlayCanvasSide && len(s.pixels) >= s.w*s.h*4
}

func (s *dibSurface) destroy() {
	if s != nil {
		if s.dc != 0 && s.oldBmp != 0 {
			procSelectObject.Call(s.dc, s.oldBmp)
		}
		if s.bmp != 0 {
			procDeleteObject.Call(s.bmp)
		}
		if s.dc != 0 {
			procDeleteDC.Call(s.dc)
		}
		*s = dibSurface{}
	}
}

func presentLayeredDC(hwnd uintptr, x, y, w, h int, srcDC uintptr) {
	screenDC, _, _ := procGetDC.Call(0)
	ptDst, sz, ptSrc := winPoint{X: int32(x), Y: int32(y)}, winSize{CX: int32(w), CY: int32(h)}, winPoint{}
	blend := blendFunction{SourceConstantAlpha: 255, AlphaFormat: 1}
	procUpdateLayeredWindow.Call(
		hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)),
		srcDC, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha,
	)
	runtime.KeepAlive(&ptDst)
	runtime.KeepAlive(&sz)
	runtime.KeepAlive(&ptSrc)
	runtime.KeepAlive(&blend)
	if screenDC != 0 {
		procReleaseDC.Call(0, screenDC)
	}
}

func openWinURL(target string) {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(target)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShowNormal)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(file)
	if r <= 32 {
		openSystemTarget(target)
	}
}

func createIconFromNRGBA(img *image.NRGBA) uintptr {
	if img == nil || img.Bounds().Empty() {
		return 0
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil || buf.Len() == 0 {
		return 0
	}
	b, sz := buf.Bytes(), uintptr(img.Bounds().Dx())
	hicon, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, sz, sz, 0)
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

func createUIFont(heightPx, weight int) uintptr {
	mkFont := func(name string) uintptr {
		face, _ := syscall.UTF16PtrFromString(name)
		f, _, _ := procCreateFontW.Call(uintptr(uint32(int32(-heightPx))), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
		runtime.KeepAlive(face)
		return f
	}
	if hFont := mkFont("Microsoft YaHei UI"); hFont != 0 {
		if procGetTextFaceW.Find() != nil {
			return hFont
		}
		memDC := createScreenMemDC()
		if memDC == 0 {
			return hFont
		}
		old, _, _ := procSelectObject.Call(memDC, hFont)
		var buf [64]uint16
		n, _, _ := procGetTextFaceW.Call(memDC, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
		runtime.KeepAlive(&buf)
		procSelectObject.Call(memDC, old)
		procDeleteDC.Call(memDC)
		resolved := strings.ToLower(syscall.UTF16ToString(buf[:n]))
		if n == 0 || strings.Contains(resolved, "yahei") || strings.Contains(resolved, "雅黑") {
			return hFont
		}
		procDeleteObject.Call(hFont)
	}
	return mkFont("Segoe UI")
}

func getPrimaryWorkArea() winRect {
	var rc winRect
	ret, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&rc)), 0)
	runtime.KeepAlive(&rc)
	if ret == 0 || rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return winRect{Right: 1440, Bottom: 860}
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

func getCursorScreenPos() (winPoint, bool) {
	var pt winPoint
	ret, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	runtime.KeepAlive(&pt)
	return pt, ret != 0
}

func defWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func getActiveOverlay() *OverlayHost {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	return o
}

func setWinClickThrough(hwnd uintptr, ct bool) {
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if ct {
		ex |= wsExTransparent
	} else {
		ex &^= wsExTransparent
	}
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, ex)
}

func isWinPerchExcluded(hwnd uintptr) bool {
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	return (exStyle&wsExToolWindow) != 0 || isExcludedPerchWindowClass(getWindowClassName(hwnd))
}

func getWindowPID(hwnd uintptr) uint32 {
	if hwnd == 0 || procGetWindowThreadProcessId.Find() != nil {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	runtime.KeepAlive(&pid)
	return pid
}

func nowSeconds() float64 { return float64(time.Now().UnixNano()) / 1e9 }
