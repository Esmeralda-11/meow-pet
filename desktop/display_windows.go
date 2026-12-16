//go:build windows

package main

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	monEnumOnce      sync.Once
	monEnumCallback  uintptr
	monEnumMu        sync.Mutex
	monEnumCollected []winMonitor
)

type winMonitor struct {
	ID            string
	HMonitor      uintptr
	Monitor, Work winRect
	DPIScale      float64
	Primary       bool
}

func (m winMonitor) toDisplayRect() DisplayRect {
	l, t, r, b := physRectToLogical(m.Work.Left, m.Work.Top, m.Work.Right, m.Work.Bottom, m.DPIScale)
	return DisplayRect{ID: m.ID, Left: l, Top: t, Right: r, Bottom: b, Primary: m.Primary}
}

func enableWindowsHiDPI() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		for _, ctx := range []uintptr{^uintptr(3), ^uintptr(2)} {
			if r, _, _ := procSetProcessDpiAwarenessContext.Call(ctx); r != 0 {
				return
			}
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

func querySystemDpiScale() float64 {
	var dpi uintptr
	if procGetDpiForSystem.Find() == nil {
		dpi, _, _ = procGetDpiForSystem.Call()
	}
	if dpi == 0 && procGetDeviceCaps.Find() == nil {
		if dc, _, _ := procGetDC.Call(0); dc != 0 {
			dpi, _, _ = procGetDeviceCaps.Call(dc, 88)
			procReleaseDC.Call(0, dc)
		}
	}
	if dpi >= 72 && dpi <= 480 {
		return sanitizeDPIScale(float64(dpi) / 96.0)
	}
	return 1.0
}

func queryMonitorDpiScale(hMon uintptr) float64 {
	if hMon != 0 && procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := procGetDpiForMonitor.Call(hMon, mdtEffectiveDpi, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
		runtime.KeepAlive(&dpiX)
		runtime.KeepAlive(&dpiY)
		if hr == 0 && dpiX >= 72 && dpiX <= 480 {
			return sanitizeDPIScale(float64(dpiX) / 96.0)
		}
	}
	return querySystemDpiScale()
}

func cleanWinDeviceID(raw string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), `\\.\`)), `\`, "/")
}

func enumMonitorCallback(hMon, _, _, _ uintptr) uintptr {
	if hMon == 0 {
		return 1
	}
	var mi monitorInfoExW
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	runtime.KeepAlive(&mi)
	if ret == 0 || mi.rcWork.Right <= mi.rcWork.Left || mi.rcWork.Bottom <= mi.rcWork.Top {
		return 1
	}
	devName := syscall.UTF16ToString(mi.szDevice[:])
	dispID := cleanWinDeviceID(devName)
	if devName != "" && procEnumDisplayDevicesW.Find() == nil {
		var dd displayDeviceW
		dd.cb = uint32(unsafe.Sizeof(dd))
		r, _, _ := procEnumDisplayDevicesW.Call(uintptr(unsafe.Pointer(&mi.szDevice[0])), 0, uintptr(unsafe.Pointer(&dd)), 0)
		runtime.KeepAlive(&mi)
		runtime.KeepAlive(&dd)
		if r != 0 {
			if hwID := cleanWinDeviceID(syscall.UTF16ToString(dd.DeviceID[:])); hwID != "" {
				dispID = hwID
			}
		}
	}
	mon := mi.rcMonitor
	if mon.Right <= mon.Left || mon.Bottom <= mon.Top {
		mon = mi.rcWork
	}
	monEnumCollected = append(monEnumCollected, winMonitor{
		ID: dispID, HMonitor: hMon, Monitor: mon, Work: mi.rcWork,
		DPIScale: queryMonitorDpiScale(hMon), Primary: (mi.dwFlags & monitorInfoFlagPrimary) != 0,
	})
	return 1
}

func normalizeWinMonitors(raw []winMonitor) []winMonitor {
	out, hasPrimary := make([]winMonitor, 0, max(1, len(raw))), false
	for _, m := range raw {
		if m.Work.Right <= m.Work.Left || m.Work.Bottom <= m.Work.Top {
			continue
		}
		if m.Monitor.Right <= m.Monitor.Left || m.Monitor.Bottom <= m.Monitor.Top {
			m.Monitor = m.Work
		}
		m.DPIScale, m.Primary = sanitizeDPIScale(m.DPIScale), m.Primary && !hasPrimary
		hasPrimary = hasPrimary || m.Primary
		out = append(out, m)
	}
	if len(out) == 0 {
		pw := getPrimaryWorkArea()
		return []winMonitor{{ID: "primary", Monitor: pw, Work: pw, DPIScale: querySystemDpiScale(), Primary: true}}
	}
	if !hasPrimary {
		out[0].Primary = true
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Primary != out[j].Primary {
			return out[i].Primary
		}
		if out[i].Monitor.Left != out[j].Monitor.Left {
			return out[i].Monitor.Left < out[j].Monitor.Left
		}
		return out[i].Monitor.Top < out[j].Monitor.Top
	})
	seen := make(map[string]int, len(out))
	for i := range out {
		base := strings.TrimSpace(out[i].ID)
		if base == "" {
			base = fmt.Sprintf("display-%d", i+1)
			if out[i].Primary {
				base = "primary"
			}
		}
		out[i].ID = base
		if seen[base]++; seen[base] > 1 {
			out[i].ID = fmt.Sprintf("%s#%d", base, seen[base])
		}
	}
	return out
}

func enumerateWinMonitors() []winMonitor {
	if procEnumDisplayMonitors.Find() != nil {
		return normalizeWinMonitors(nil)
	}
	monEnumOnce.Do(func() { monEnumCallback = syscall.NewCallback(enumMonitorCallback) })
	monEnumMu.Lock()
	monEnumCollected = monEnumCollected[:0]
	procEnumDisplayMonitors.Call(0, 0, monEnumCallback, 0)
	copied := append([]winMonitor(nil), monEnumCollected...)
	monEnumCollected = nil
	monEnumMu.Unlock()
	return normalizeWinMonitors(copied)
}

func findMonitorByID(mons []winMonitor, id string) (winMonitor, bool) {
	want := strings.TrimSpace(id)
	if want == "" {
		return primaryWinMonitor(mons), len(mons) > 0
	}
	for _, m := range mons {
		if m.ID == want {
			return m, true
		}
	}
	return winMonitor{}, false
}

func primaryWinMonitor(mons []winMonitor) winMonitor {
	for _, m := range mons {
		if m.Primary {
			return m
		}
	}
	if len(mons) > 0 {
		return mons[0]
	}
	pw := getPrimaryWorkArea()
	return winMonitor{ID: "primary", Monitor: pw, Work: pw, DPIScale: 1.0, Primary: true}
}

func findMonitorForPhysPoint(mons []winMonitor, px, py int32) winMonitor {
	if len(mons) == 0 {
		return primaryWinMonitor(nil)
	}
	best, bestDist := mons[0], int64(math.MaxInt64)
	for _, m := range mons {
		if px >= m.Monitor.Left && px < m.Monitor.Right && py >= m.Monitor.Top && py < m.Monitor.Bottom {
			return m
		}
		dx := int64(int(px) - clampInt(int(px), int(m.Monitor.Left), int(m.Monitor.Right-1)))
		dy := int64(int(py) - clampInt(int(py), int(m.Monitor.Top), int(m.Monitor.Bottom-1)))
		if dist := dx*dx + dy*dy; dist < bestDist || (dist == bestDist && m.Primary) {
			best, bestDist = m, dist
		}
	}
	return best
}

func monitorsSignature(mons []winMonitor) string {
	var sb strings.Builder
	for _, m := range mons {
		fmt.Fprintf(&sb, "%s:%d,%d,%d,%d:%.2f:%v|", m.ID, m.Work.Left, m.Work.Top, m.Work.Right, m.Work.Bottom, m.DPIScale, m.Primary)
	}
	return sb.String()
}

func monitorsToDisplayRects(mons []winMonitor) []DisplayRect {
	out := make([]DisplayRect, len(mons))
	for i, m := range mons {
		out[i] = m.toDisplayRect()
	}
	return out
}

func getMonitorWorkAreaForPoint(x, y int32) winRect {
	activeOverlayMu.Lock()
	o := activeOverlay
	activeOverlayMu.Unlock()
	if o != nil {
		if mons := o.getMonitorsSnapshot(); len(mons) > 0 {
			return findMonitorForPhysPoint(mons, x, y).Work
		}
	}
	var hMon uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		hMon, _, _ = procMonitorFromPoint.Call(uintptr(uint64(uint32(x))|(uint64(uint32(y))<<32)), monitorDefaultToNearest)
	} else {
		hMon, _, _ = procMonitorFromPoint.Call(uintptr(uint32(x)), uintptr(uint32(y)), monitorDefaultToNearest)
	}
	if hMon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		runtime.KeepAlive(&mi)
		if ret != 0 && mi.rcWork.Right > mi.rcWork.Left && mi.rcWork.Bottom > mi.rcWork.Top {
			return mi.rcWork
		}
	}
	return getPrimaryWorkArea()
}

func reconcileTopBarsByDisplay(
	mons []winMonitor,
	prevHwnds map[string]uintptr,
	fg uintptr,
	fgTransient bool,
	ownerMonitor func(hwnd uintptr, mons []winMonitor) (winMonitor, winRect, bool),
	inspect func(hwnd uintptr, rc winRect, mon winMonitor) (ActiveWindowTopBar, bool),
) (map[string]ActiveWindowTopBar, map[string]uintptr) {
	nextBars, nextHwnds, fgMonID := make(map[string]ActiveWindowTopBar, len(mons)), make(map[string]uintptr, len(mons)), ""
	if fg != 0 && !fgTransient {
		if mon, rc, ok := ownerMonitor(fg, mons); ok {
			fgMonID = mon.ID
			if bar, valid := inspect(fg, rc, mon); valid {
				nextBars[mon.ID], nextHwnds[mon.ID] = bar, fg
			}
		}
	}
	for _, m := range mons {
		if prev := prevHwnds[m.ID]; m.ID != fgMonID && prev != 0 {
			if owner, rc, ok := ownerMonitor(prev, mons); ok && owner.ID == m.ID {
				if bar, valid := inspect(prev, rc, m); valid {
					nextBars[m.ID], nextHwnds[m.ID] = bar, prev
				}
			}
		}
	}
	return nextBars, nextHwnds
}

func isOwnProcessWindow(hwnd uintptr, selfPID uint32) bool {
	if hwnd == 0 || procGetWindowThreadProcessId.Find() != nil {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	runtime.KeepAlive(&pid)
	return pid != 0 && pid == selfPID
}

func winBoolQuery(proc *windows.LazyProc, hwnd uintptr, fallback bool) bool {
	if proc.Find() != nil {
		return fallback
	}
	r, _, _ := proc.Call(hwnd)
	return r != 0
}

func inspectPerchWindowOnMonitor(hwnd uintptr, rc winRect, mon winMonitor) (ActiveWindowTopBar, bool) {
	if hwnd == 0 || !winBoolQuery(procIsWindow, hwnd, true) || !winBoolQuery(procIsWindowVisible, hwnd, false) ||
		winBoolQuery(procIsIconic, hwnd, false) || winBoolQuery(procIsZoomed, hwnd, false) || isWindowCloaked(hwnd) {
		return ActiveWindowTopBar{}, false
	}
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	if (exStyle&wsExToolWindow) != 0 || isExcludedPerchWindowClass(getWindowClassName(hwnd)) {
		return ActiveWindowTopBar{}, false
	}
	bar := computeLogicalWindowTopBar(rc.Left, rc.Top, rc.Right, rc.Bottom, mon.Work.Left, mon.Work.Top, mon.Work.Right, mon.Work.Bottom, mon.DPIScale)
	return bar, bar.Valid
}

func getWindowClassName(hwnd uintptr) string {
	if hwnd == 0 || procGetClassNameW.Find() != nil {
		return ""
	}
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	runtime.KeepAlive(&buf)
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
	hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), uintptr(unsafe.Sizeof(cloaked)))
	runtime.KeepAlive(&cloaked)
	return hr == 0 && cloaked != 0
}

func getVisibleWindowFrameRect(hwnd uintptr) (winRect, bool) {
	var rc winRect
	if hwnd == 0 {
		return rc, false
	}
	if procDwmGetWindowAttribute.Find() == nil {
		hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&rc)), uintptr(unsafe.Sizeof(rc)))
		runtime.KeepAlive(&rc)
		if hr == 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			return rc, true
		}
	}
	ret, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	runtime.KeepAlive(&rc)
	return rc, ret != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top
}
