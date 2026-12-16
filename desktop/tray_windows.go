//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008
	mfPopup     = 0x00000010
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	cmdDynamicMenuBase = 2000
)

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

func querySmallTrayIconSize() int {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	sz := int(int32(cx))
	if sz < 16 || sz > 128 {
		return 16
	}
	return sz
}

func (o *OverlayHost) replaceTrayIconHandle(newIcon uintptr, owned bool) {
	if o.trayIcon != 0 && o.trayIcon != newIcon && o.trayIconOwned {
		procDestroyIcon.Call(o.trayIcon)
	}
	o.trayIcon = newIcon
	o.trayIconOwned = owned
}

func (o *OverlayHost) ensureTrayIconForAtlas(atlas *SpriteAtlas) bool {
	iconSize := querySmallTrayIconSize()
	if o.trayIcon != 0 && o.trayAtlas == atlas && o.trayIconSize == iconSize {
		return false
	}
	img := renderTrayCatNRGBASized(atlas, iconSize)
	if hicon := createIconFromNRGBA(img); hicon != 0 {
		o.replaceTrayIconHandle(hicon, true)
		o.trayAtlas = atlas
		o.trayIconSize = iconSize
		return true
	}
	if o.trayIcon == 0 {
		fbIcon, owned := o.loadAppIconWithOwnership(iconSize)
		o.replaceTrayIconHandle(fbIcon, owned)
		o.trayAtlas = atlas
		o.trayIconSize = iconSize
		return true
	}
	return false
}

func (o *OverlayHost) resolvePrimaryTrayAtlas(snap AppStateSnapshot) *SpriteAtlas {
	if o.fleet != nil {
		if prim := o.fleet.PrimaryMember(); prim != nil && prim.Actor != nil && prim.Actor.Atlas != nil {
			return prim.Actor.Atlas
		}
	}
	if pls := effectiveActiveCatPlacementsForSnapshot(snap); len(pls) > 0 {
		for _, ac := range pls {
			if ac.Primary {
				return o.loadCatAtlas(ac.PackID, ac.VariantID)
			}
		}
		return o.loadCatAtlas(pls[0].PackID, pls[0].VariantID)
	}
	return o.loadCatAtlas(snap.Settings.PackID, snap.Settings.VariantID)
}

func (o *OverlayHost) addTrayIcon() {
	if o.trayAdded || o.ctrlHwnd == 0 {
		return
	}
	snap := o.ctrl.StateSnapshot()
	if snap.Settings.TrayHidden {
		return
	}
	atlas := o.resolvePrimaryTrayAtlas(snap)
	o.ensureTrayIconForAtlas(atlas)

	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.ctrlHwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = o.trayIcon
	copyUTF16(nid.szTip[:], "MeowPet · "+ResolveActiveCatName(snap))
	ret, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
	o.trayAdded = (ret != 0)
}

func (o *OverlayHost) recreateTrayIcon() {
	o.trayAdded = false
	o.trayIconSize = 0
	o.addTrayIcon()
}

func (o *OverlayHost) syncTrayTooltipAndVisibility(snap AppStateSnapshot, atlas *SpriteAtlas) {
	if o.ctrlHwnd == 0 {
		return
	}
	if snap.Settings.TrayHidden {
		o.removeTrayIcon()
		return
	}
	if atlas == nil {
		atlas = o.resolvePrimaryTrayAtlas(snap)
	}
	iconChanged := o.ensureTrayIconForAtlas(atlas)
	if !o.trayAdded {
		o.addTrayIcon()
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.ctrlHwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifTip
	nid.uCallbackMessage = wmTrayCallback
	if iconChanged && o.trayIcon != 0 {
		nid.uFlags |= nifIcon
		nid.hIcon = o.trayIcon
	}
	copyUTF16(nid.szTip[:], "MeowPet · "+ResolveActiveCatName(snap))
	ret, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
	if ret == 0 {
		o.trayAdded = false
		o.addTrayIcon()
	}
}

func (o *OverlayHost) removeTrayIcon() {
	o.killTrayClickTimer()
	if !o.trayAdded || o.ctrlHwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.ctrlHwnd
	nid.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
	o.trayAdded = false
}

func (o *OverlayHost) killTrayClickTimer() {
	if o.trayClickTimerActive && o.ctrlHwnd != 0 {
		procKillTimer.Call(o.ctrlHwnd, timerTrayClickID)
	}
	o.trayClickTimerActive = false
}

func (o *OverlayHost) queryTraySingleClickDelayMs() uint32 {
	var raw uint32
	if procGetDoubleClickTime.Find() == nil {
		r, _, _ := procGetDoubleClickTime.Call()
		raw = uint32(r)
	}
	return clampTraySingleClickDelayMs(raw)
}

func (o *OverlayHost) openWorkshopURL() {
	u := fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort())
	if !shellOpenURLWin32(u) {
		openSystemTarget(u)
	}
}

func (o *OverlayHost) onTrayMessage(lParam uintptr) {
	ev := uint32(lParam & 0xFFFF)
	switch ev {
	case wmRButtonUp:
		o.killTrayClickTimer()
		o.trayDblClickIgnoreUntil = 0
		if pt, ok := getCursorScreenPos(); ok {
			o.showContextMenu(pt.X, pt.Y, "")
		}
	case wmLButtonUp:
		if o.ctrlHwnd == 0 {
			return
		}
		if o.trayDblClickIgnoreUntil > 0 {
			ignore := nowSeconds() <= o.trayDblClickIgnoreUntil
			o.trayDblClickIgnoreUntil = 0
			if ignore {
				return
			}
		}
		if pt, ok := getCursorScreenPos(); ok {
			o.pendingTrayClickPt = pt
		}
		o.killTrayClickTimer()
		delay := o.queryTraySingleClickDelayMs()
		if r, _, _ := procSetTimer.Call(o.ctrlHwnd, timerTrayClickID, uintptr(delay), 0); r != 0 {
			o.trayClickTimerActive = true
		} else {
			o.showContextMenu(o.pendingTrayClickPt.X, o.pendingTrayClickPt.Y, "")
		}
	case wmLButtonDblClk:
		o.killTrayClickTimer()
		o.trayDblClickIgnoreUntil = nowSeconds() + 0.6
		o.openWorkshopURL()
	}
}

func appendWinTrayMenuItems(hMenu uintptr, items []TrayMenuItem, actions *[]string) {
	for _, it := range items {
		if it.Sep {
			appendMenuSep(hMenu)
			continue
		}
		if len(it.Submenu) > 0 {
			hSub, _, _ := procCreatePopupMenu.Call()
			if hSub == 0 {
				continue
			}
			appendWinTrayMenuItems(hSub, it.Submenu, actions)
			flags := uintptr(mfPopup)
			if it.Disabled {
				flags |= mfGrayed | mfDisabled
			}
			if !appendMenuItem(hMenu, flags, hSub, it.Title) {
				procDestroyMenu.Call(hSub)
			}
			continue
		}
		flags := uintptr(mfString)
		if it.Checked {
			flags |= mfChecked
		}
		cmdID := uintptr(0)
		if it.Disabled || trimStr(it.Action) == "" {
			flags |= mfGrayed | mfDisabled
		} else {
			cmdID = uintptr(cmdDynamicMenuBase + len(*actions))
			*actions = append(*actions, it.Action)
		}
		appendMenuItem(hMenu, flags, cmdID, it.Title)
	}
}

func (o *OverlayHost) showContextMenu(screenX, screenY int32, targetCatKey string) {
	if o.ctrlHwnd == 0 {
		return
	}
	target := normalizeCatKey(targetCatKey)
	o.menuTargetKey = target
	snap := o.ctrl.StateSnapshot()
	var items []TrayMenuItem
	if target == "" {
		items = BuildTrayMenuItems(snap)
	} else {
		items = BuildCatContextMenuItems(snap, target)
	}

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	actions := make([]string, 0, 16)
	appendWinTrayMenuItems(hMenu, items, &actions)

	procSetForegroundWindow.Call(o.ctrlHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmReturnCmd|tpmRightButton|tpmNoNotify, uintptr(screenX), uintptr(screenY), 0, o.ctrlHwnd, 0)
	procPostMessageW.Call(o.ctrlHwnd, wmNull, 0, 0)
	if idx := int(cmd) - cmdDynamicMenuBase; cmd != 0 && idx >= 0 && idx < len(actions) {
		o.executeMenuAction(actions[idx])
	}
}

func (o *OverlayHost) resetSingleCatToCorner(targetKey string) {
	if o == nil || o.fleet == nil || targetKey == "" {
		return
	}
	m := o.fleet.Member(targetKey)
	if m == nil || m.Actor == nil {
		return
	}
	if o.pool != nil && o.pool.dragging != nil && o.pool.dragging.key == targetKey {
		m.Actor.Pressing = false
		procReleaseCapture.Call()
		o.pool.dragging = nil
	}
	o.cancelPendingPlacementOverlay()
	o.lastMonSignature = o.refreshMonitorsAndRescale()
	mon := o.monitorForDisplayID(m.EffectiveDisplayID)
	dpi := sanitizeDPIScale(mon.DPIScale)
	m.EffectiveDisplayID = mon.ID
	m.SoftFallbackToPrimary = false
	if o.pool != nil {
		if w := o.pool.byKey[targetKey]; w != nil {
			w.dpi = dpi
			w.dispID = mon.ID
		}
	}
	wl, wt, wr, wb := physRectToLogical(mon.Work.Left, mon.Work.Top, mon.Work.Right, mon.Work.Bottom, dpi)
	m.Actor.SetWorkArea(wl, wt, wr, wb)
	m.ManualWindowPerch = false
	m.Actor.ResetToBottomRight()
	nowT := time.Now()
	o.fleet.MarkAnchorDirty(nowT)
	if !o.isHidden {
		o.ensureTimer(16)
		o.renderScene(o.ctrl.RenderState(), nowT, true)
	}
}

func (o *OverlayHost) executeMenuAction(action string) {
	if ApplyMenuSettingsAction(o.ctrl, action, o.menuTargetKey) {
		return
	}
	if tk, ok := resolveMenuTargetKey(action, "reset_cat", o.menuTargetKey); ok {
		o.resetSingleCatToCorner(tk)
		return
	}
	switch action {
	case "reset_pos":
		o.ctrl.ResetCornerPosition()
	case "open_workshop":
		o.openWorkshopURL()
	case "open_update":
		u := o.ctrl.SafeUpdateDownloadURL()
		if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			go func(target string) {
				if !shellOpenURLWin32(target) {
					openSystemTarget(target)
				}
			}(u)
		}
	case "quit":
		o.ctrl.QuitApplication()
	}
}

func appendMenuItem(menu, flags, id uintptr, title string) bool {
	ptr, _ := syscall.UTF16PtrFromString(title)
	ret, _, _ := procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return ret != 0
}

func appendMenuSep(menu uintptr) {
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
}

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := minInt(len(u), len(dst))
	copy(dst[:n], u[:n])
	if len(dst) > 0 {
		dst[len(dst)-1] = 0
	}
}
