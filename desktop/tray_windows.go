//go:build windows

package main

import (
	"fmt"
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

	cmdToggleHide    = 1001
	cmdResetCorner   = 1003
	cmdToggleRoam    = 1004
	cmdOpenWorkshop  = 1005
	cmdQuit          = 1006
	cmdTogglePerch   = 1009
	cmdScale75       = 1011
	cmdScale100      = 1012
	cmdScale125      = 1013
	cmdToggleThisSub = 1020
	cmdSelectCatBase = 2000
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

func (o *OverlayHost) addTrayIcon() {
	if o.trayAdded || o.hwnd == 0 {
		return
	}
	snap := o.ctrl.StateSnapshot()
	if snap.Settings.TrayHidden {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = o.trayIcon
	copyUTF16(nid.szTip[:], "MeowPet · "+ResolveActiveCatName(snap))
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	o.trayAdded = true
}

func (o *OverlayHost) syncTrayTooltipAndVisibility(snap AppStateSnapshot) {
	if o.hwnd == 0 {
		return
	}
	if snap.Settings.TrayHidden {
		o.removeTrayIcon()
		return
	}
	if !o.trayAdded {
		o.addTrayIcon()
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.hwnd
	nid.uID = 1
	nid.uFlags = nifTip
	copyUTF16(nid.szTip[:], "MeowPet · "+ResolveActiveCatName(snap))
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (o *OverlayHost) removeTrayIcon() {
	if !o.trayAdded || o.hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.hwnd
	nid.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	o.trayAdded = false
}

func (o *OverlayHost) onTrayMessage(lParam uintptr) {
	ev := uint32(lParam & 0xFFFF)
	switch ev {
	case wmRButtonUp, wmLButtonUp:
		if pt, ok := getCursorScreenPos(); ok {
			o.showContextMenu(pt.X, pt.Y, nil)
		}
	case wmLButtonDblClk:
		u := fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort())
		if !shellOpenURLWin32(u) {
			openSystemTarget(u)
		}
	}
}

type catChoice struct {
	packID    string
	variantID string
}

func (o *OverlayHost) showContextMenu(screenX, screenY int32, targetSub *subagentActor) {
	snap := o.ctrl.StateSnapshot()
	st := snap.Settings

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	if targetSub != nil {
		subVisible := st.ShowSubagentHud
		if targetSub.localOverride != nil {
			subVisible = *targetSub.localOverride
		}
		label := "显示此子代理头顶信息"
		if subVisible {
			label = "隐藏此子代理头顶信息"
		}
		appendMenuItem(hMenu, mfString, cmdToggleThisSub, label)
		appendMenuSep(hMenu)
	}

	// 1. 切换猫咪 ▶（按分组列出全部猫咪，当前猫带勾选）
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

	// 2. 猫咪体型 ▶（小 75% / 标准 100% / 大 125%）
	hScaleMenu, _, _ := procCreatePopupMenu.Call()
	scaleTier := NearestMainScaleTier(st.MainScale)
	appendCheckedItem(hScaleMenu, cmdScale75, "小 (75%)", scaleTier == 0, true)
	appendCheckedItem(hScaleMenu, cmdScale100, "标准 (100%)", scaleTier == 1, true)
	appendCheckedItem(hScaleMenu, cmdScale125, "大 (125%)", scaleTier == 2, true)
	appendSubMenu(hMenu, hScaleMenu, "猫咪体型")

	// 3. 打开猫咪工坊…
	appendMenuItem(hMenu, mfString, cmdOpenWorkshop, "打开猫咪工坊…")
	// 4. 分割线
	appendMenuSep(hMenu)
	// 5. 自由走动
	appendCheckedItem(hMenu, cmdToggleRoam, "自由走动", st.Roam == "free", true)
	// 6. 跳上窗口顶边
	appendCheckedItem(hMenu, cmdTogglePerch, "跳上窗口顶边", st.PerchOnWindows, true)
	// 7. 隐藏桌面猫咪 / 显示桌面猫咪
	hideTitle := "隐藏桌面猫咪"
	if st.PetHidden {
		hideTitle = "显示桌面猫咪"
	}
	appendMenuItem(hMenu, mfString, cmdToggleHide, hideTitle)
	// 8. 回到桌角
	appendMenuItem(hMenu, mfString, cmdResetCorner, "回到桌角")
	// 9. 分割线
	appendMenuSep(hMenu)
	// 10. 退出 MeowPet
	appendMenuItem(hMenu, mfString, cmdQuit, "退出 MeowPet")

	procSetForegroundWindow.Call(o.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmReturnCmd|tpmRightButton|tpmNoNotify, uintptr(screenX), uintptr(screenY), 0, o.hwnd, 0)
	procPostMessageW.Call(o.hwnd, wmNull, 0, 0)
	if cmd != 0 {
		o.handleMenuCommand(cmd, snap, choices, targetSub)
	}
}

func (o *OverlayHost) handleMenuCommand(cmd uintptr, snap AppStateSnapshot, choices []catChoice, targetSub *subagentActor) {
	st := snap.Settings
	switch cmd {
	case cmdToggleThisSub:
		if targetSub != nil {
			cur := st.ShowSubagentHud
			if targetSub.localOverride != nil {
				cur = *targetSub.localOverride
			}
			next := !cur
			targetSub.localOverride = &next
			o.subOverrides[targetSub.item.ID] = next
			o.renderFrame(true)
		}
	case cmdScale75:
		sc := 0.75
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{MainScale: &sc})
	case cmdScale100:
		sc := 1.00
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{MainScale: &sc})
	case cmdScale125:
		sc := 1.25
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{MainScale: &sc})
	case cmdToggleHide:
		next := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &next})
	case cmdResetCorner:
		o.ctrl.ResetCornerPosition()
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
		u := fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort())
		if !shellOpenURLWin32(u) {
			openSystemTarget(u)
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
