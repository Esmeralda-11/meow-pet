//go:build windows

package main

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	nimAdd, nimModify, nimDelete              = 0x00000000, 0x00000001, 0x00000002
	nifMessage, nifIcon, nifTip               = 0x00000001, 0x00000002, 0x00000004
	mfString, mfGrayed, mfDisabled            = 0x00000000, 0x00000001, 0x00000002
	mfChecked, mfPopup, mfSeparator           = 0x00000008, 0x00000010, 0x00000800
	tpmRightButton, tpmNoNotify, tpmReturnCmd = 0x0002, 0x0080, 0x0100
	cmdDynamicMenuBase                        = 2000
)

type notifyIconDataWExact struct {
	cbSize             uint32
	hWnd               uintptr
	uID, uFlags        uint32
	uCallbackMessage   uint32
	hIcon              uintptr
	szTip              [128]uint16
	dwState, stateMask uint32
	szInfo             [256]uint16
	uVersion           uint32
	szInfoTitle        [64]uint16
	dwInfoFlags        uint32
	guidItem           [16]byte
	hBalloonIcon       uintptr
}

func querySmallTrayIconSize() int {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if sz := int(int32(cx)); sz >= 16 && sz <= 128 {
		return sz
	}
	return 16
}

func (o *OverlayHost) replaceTrayIconHandle(newIcon uintptr, owned bool) {
	if o.trayIcon != 0 && o.trayIcon != newIcon && o.trayIconOwned {
		procDestroyIcon.Call(o.trayIcon)
	}
	o.trayIcon, o.trayIconOwned = newIcon, owned
}

func (o *OverlayHost) ensureTrayIconForAtlas(atlas *SpriteAtlas) bool {
	iconSize := querySmallTrayIconSize()
	if o.trayIcon != 0 && o.trayAtlas == atlas && o.trayIconSize == iconSize {
		return false
	}
	if hicon := createIconFromNRGBA(renderTrayCatNRGBASized(atlas, iconSize)); hicon != 0 {
		o.replaceTrayIconHandle(hicon, true)
		o.trayAtlas, o.trayIconSize = atlas, iconSize
		return true
	}
	if o.trayIcon == 0 {
		fbIcon, owned := o.loadAppIconWithOwnership(iconSize)
		o.replaceTrayIconHandle(fbIcon, owned)
		o.trayAtlas, o.trayIconSize = atlas, iconSize
		return true
	}
	return false
}

func (o *OverlayHost) notifyTrayShell(action, flags uint32, tip string) bool {
	var nid notifyIconDataWExact
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd, nid.uID, nid.uFlags, nid.uCallbackMessage = o.ctrlHwnd, 1, flags, wmTrayCallback
	if (flags & nifIcon) != 0 {
		nid.hIcon = o.trayIcon
	}
	if (flags & nifTip) != 0 {
		u, _ := syscall.UTF16FromString(tip)
		copy(nid.szTip[:], u[:min(len(u), len(nid.szTip))])
		nid.szTip[len(nid.szTip)-1] = 0
	}
	ret, _, _ := procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
	return ret != 0
}

func (o *OverlayHost) addTrayIcon() {
	if o.trayAdded || o.ctrlHwnd == 0 {
		return
	}
	snap := o.ctrl.StateSnapshot()
	if !snap.Settings.TrayHidden {
		o.ensureTrayIconForAtlas(o.ResolveTrayAtlas(snap, o.loadCatAtlas))
		o.trayAdded = o.notifyTrayShell(nimAdd, nifMessage|nifIcon|nifTip, "MeowPet · "+ResolveActiveCatName(snap))
	}
}

func (o *OverlayHost) recreateTrayIcon() {
	o.trayAdded, o.trayIconSize = false, 0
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
		atlas = o.ResolveTrayAtlas(snap, o.loadCatAtlas)
	}
	iconChanged := o.ensureTrayIconForAtlas(atlas)
	if !o.trayAdded {
		o.addTrayIcon()
		return
	}
	flags := uint32(nifMessage | nifTip)
	if iconChanged && o.trayIcon != 0 {
		flags |= nifIcon
	}
	if !o.notifyTrayShell(nimModify, flags, "MeowPet · "+ResolveActiveCatName(snap)) {
		o.trayAdded = false
		o.addTrayIcon()
	}
}

func (o *OverlayHost) removeTrayIcon() {
	o.killTrayClickTimer()
	if o.trayAdded && o.ctrlHwnd != 0 {
		o.notifyTrayShell(nimDelete, 0, "")
		o.trayAdded = false
	}
}

func (o *OverlayHost) killTrayClickTimer() {
	if o.trayClickTimerActive && o.ctrlHwnd != 0 {
		procKillTimer.Call(o.ctrlHwnd, timerTrayClickID)
	}
	o.trayClickTimerActive = false
}

func (o *OverlayHost) onTrayMessage(lParam uintptr) {
	switch uint32(lParam & 0xFFFF) {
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
		var rawDelay uint32
		if procGetDoubleClickTime.Find() == nil {
			r, _, _ := procGetDoubleClickTime.Call()
			rawDelay = uint32(r)
		}
		delay := uintptr(clampTraySingleClickDelayMs(rawDelay))
		if r, _, _ := procSetTimer.Call(o.ctrlHwnd, timerTrayClickID, delay, 0); r != 0 {
			o.trayClickTimerActive = true
		} else {
			o.showContextMenu(o.pendingTrayClickPt.X, o.pendingTrayClickPt.Y, "")
		}
	case wmLButtonDblClk:
		o.killTrayClickTimer()
		o.trayDblClickIgnoreUntil = nowSeconds() + 0.6
		DispatchCommonMenuAction(o.ctrl, "open_workshop", "", nil, openWinURL)
	}
}

func appendMenuItem(menu, flags, id uintptr, title string) bool {
	ptr, _ := syscall.UTF16PtrFromString(title)
	ret, _, _ := procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return ret != 0
}

func appendWinTrayMenuItems(hMenu uintptr, items []TrayMenuItem, actions *[]string) {
	for _, it := range items {
		if it.Sep {
			procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
			continue
		}
		if len(it.Submenu) > 0 {
			if hSub, _, _ := procCreatePopupMenu.Call(); hSub != 0 {
				appendWinTrayMenuItems(hSub, it.Submenu, actions)
				flags := uintptr(mfPopup)
				if it.Disabled {
					flags |= mfGrayed | mfDisabled
				}
				if !appendMenuItem(hMenu, flags, hSub, it.Title) {
					procDestroyMenu.Call(hSub)
				}
			}
			continue
		}
		flags, cmdID := uintptr(mfString), uintptr(0)
		if it.Checked {
			flags |= mfChecked
		}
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
	o.menuTargetKey = normalizeCatKey(targetCatKey)
	snap := o.ctrl.StateSnapshot()
	items := BuildTrayMenuItems(snap)
	if o.menuTargetKey != "" {
		items = BuildCatContextMenuItems(snap, o.menuTargetKey)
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
		DispatchCommonMenuAction(o.ctrl, actions[idx], o.menuTargetKey, o.resetSingleCatToCorner, openWinURL)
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
		o.pool.cancelDragging(true)
	}
	o.CancelPendingPlacementOverlay()
	o.lastDispSig = o.refreshMonitorsAndRescale()
	mon := o.monitorForDisplayID(m.EffectiveDisplayID)
	dpi := sanitizeDPIScale(mon.DPIScale)
	m.EffectiveDisplayID, m.SoftFallbackToPrimary, m.ManualWindowPerch = mon.ID, false, false
	if o.pool != nil {
		if w := o.pool.byKey[targetKey]; w != nil {
			w.dpi, w.dispID = dpi, mon.ID
		}
	}
	wl, wt, wr, wb := physRectToLogical(mon.Work.Left, mon.Work.Top, mon.Work.Right, mon.Work.Bottom, dpi)
	m.Actor.SetWorkArea(wl, wt, wr, wb)
	m.Actor.ResetToBottomRight()
	nowT := time.Now()
	o.fleet.MarkAnchorDirty(nowT)
	if !o.isHidden {
		o.ensureTimer(16)
		o.renderScene(o.ctrl.RenderState(), nowT, true)
	}
}
