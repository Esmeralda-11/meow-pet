//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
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

	cmdToggleHide         = 1001
	cmdResetCorner        = 1003
	cmdToggleRoam         = 1004
	cmdOpenWorkshop       = 1005
	cmdQuit               = 1006
	cmdTogglePerch        = 1009
	cmdUnlockClickThrough = 1010
	cmdOpenUpdate         = 1011
	cmdSelectCatBase      = 2000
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

func (o *OverlayHost) addTrayIcon() {
	if o.trayAdded || o.ctrlHwnd == 0 {
		return
	}
	snap := o.ctrl.StateSnapshot()
	if snap.Settings.TrayHidden {
		return
	}
	atlas := o.loadCatAtlas(snap.Settings.PackID, snap.Settings.VariantID)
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
			o.showContextMenu(pt.X, pt.Y)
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
			o.showContextMenu(o.pendingTrayClickPt.X, o.pendingTrayClickPt.Y)
		}
	case wmLButtonDblClk:
		o.killTrayClickTimer()
		o.trayDblClickIgnoreUntil = nowSeconds() + 0.6
		o.openWorkshopURL()
	}
}

type catChoice struct {
	packID    string
	variantID string
}

func (o *OverlayHost) showContextMenu(screenX, screenY int32) {
	if o.ctrlHwnd == 0 {
		return
	}
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	hCatMenu, _, _ := procCreatePopupMenu.Call()
	var choices []catChoice
	for pi, p := range snap.Packs {
		if pi > 0 {
			appendMenuSep(hCatMenu)
		}
		appendMenuItem(hCatMenu, mfString|mfGrayed|mfDisabled, 0, firstNonEmpty(p.SlotLabel, p.Name, p.ID))
		for _, v := range p.Variants {
			cmdID := uintptr(cmdSelectCatBase + len(choices))
			choices = append(choices, catChoice{packID: p.ID, variantID: v.ID})
			appendCheckedItem(hCatMenu, cmdID, v.Name, p.ID == st.PackID && v.ID == st.VariantID, true)
		}
	}
	appendSubMenu(hMenu, hCatMenu, "切换猫咪")

	appendMenuItem(hMenu, mfString, cmdOpenWorkshop, "打开猫咪工坊…")
	appendMenuSep(hMenu)
	appendCheckedItem(hMenu, cmdToggleRoam, "自由走动", st.Roam == "free", true)
	appendCheckedItem(hMenu, cmdTogglePerch, "跳上窗口顶边", st.PerchOnWindows, true)
	hideTitle := "隐藏桌面猫咪"
	if st.PetHidden {
		hideTitle = "显示桌面猫咪"
	}
	appendMenuItem(hMenu, mfString, cmdToggleHide, hideTitle)
	appendMenuItem(hMenu, mfString, cmdResetCorner, "回到桌角")
	if st.ClickThroughLocked {
		appendMenuItem(hMenu, mfString, cmdUnlockClickThrough, "解除鼠标穿透锁定")
	}
	if snap.Update != nil && snap.Update.HasUpdate && !snap.Update.Dismissed && trimStr(snap.Update.LatestVersion) != "" {
		appendMenuItem(hMenu, mfString, cmdOpenUpdate, "发现新版本 v"+trimStr(snap.Update.LatestVersion)+"…")
	}
	appendMenuSep(hMenu)
	appendMenuItem(hMenu, mfString, cmdQuit, "退出 MeowPet")

	procSetForegroundWindow.Call(o.ctrlHwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmReturnCmd|tpmRightButton|tpmNoNotify, uintptr(screenX), uintptr(screenY), 0, o.ctrlHwnd, 0)
	procPostMessageW.Call(o.ctrlHwnd, wmNull, 0, 0)
	if cmd != 0 {
		o.handleMenuCommand(cmd, snap, choices)
	}
}

func (o *OverlayHost) handleMenuCommand(cmd uintptr, snap AppStateSnapshot, choices []catChoice) {
	st := snap.Settings
	switch cmd {
	case cmdToggleHide:
		next := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &next})
	case cmdResetCorner:
		o.ctrl.ResetCornerPosition()
	case cmdUnlockClickThrough:
		unlock := false
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &unlock})
	case cmdTogglePerch:
		next := !st.PerchOnWindows
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &next})
	case cmdToggleRoam:
		next := "free"
		if st.Roam == "free" {
			next = "off"
		}
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
	case cmdOpenWorkshop:
		o.openWorkshopURL()
	case cmdOpenUpdate:
		u := o.ctrl.SafeUpdateDownloadURL()
		if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			go func(target string) {
				if !shellOpenURLWin32(target) {
					openSystemTarget(target)
				}
			}(u)
		}
	case cmdQuit:
		o.ctrl.QuitApplication()
	default:
		if int(cmd) >= cmdSelectCatBase {
			idx := int(cmd) - cmdSelectCatBase
			if idx >= 0 && idx < len(choices) {
				ch := choices[idx]
				show := false
				_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{
					PackID: &ch.packID, VariantID: &ch.variantID, PetHidden: &show,
				})
			}
		}
	}
}

func appendMenuItem(menu, flags, id uintptr, title string) {
	ptr, _ := syscall.UTF16PtrFromString(title)
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(ptr)))
}

func appendMenuSep(menu uintptr) { procAppendMenuW.Call(menu, mfSeparator, 0, 0) }

func appendSubMenu(parent, child uintptr, title string) {
	ptr, _ := syscall.UTF16PtrFromString(title)
	procAppendMenuW.Call(parent, mfPopup, child, uintptr(unsafe.Pointer(ptr)))
}

func appendCheckedItem(menu, id uintptr, title string, checked, enabled bool) {
	flags := uintptr(mfString)
	if checked {
		flags |= mfChecked
	}
	if !enabled {
		flags |= mfGrayed | mfDisabled
	}
	appendMenuItem(menu, flags, id, title)
}

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := minInt(len(u), len(dst))
	copy(dst[:n], u[:n])
	if len(dst) > 0 {
		dst[len(dst)-1] = 0
	}
}
