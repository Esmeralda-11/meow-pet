//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	nimAdd    = 0x00000000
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

	cmdToggleHide      = 1001
	cmdToggleLock      = 1002
	cmdResetCorner     = 1003
	cmdToggleRoam      = 1004
	cmdOpenWorkshop    = 1005
	cmdQuit            = 1006
	cmdToyLaser        = 1007
	cmdToyYarn         = 1008
	cmdTogglePerch     = 1009
	cmdToggleSpeech    = 1010
	cmdToggleStatus    = 1011
	cmdToggleTelemetry = 1012
	cmdToggleSubHud    = 1013
	cmdToggleSubName   = 1014
	cmdToggleSubProg   = 1015
	cmdToggleSubBar    = 1016
	cmdShowAllHud      = 1017
	cmdHideAllHud      = 1018
	cmdToggleThisSub   = 1020
	cmdSelectCatBase   = 2000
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
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = o.hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = o.trayIcon
	copyUTF16(nid.szTip[:], "MeowPet 2.0 桌面猫宠")
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	o.trayAdded = true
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
	case wmRButtonUp:
		if pt, ok := getCursorScreenPos(); ok {
			o.showContextMenu(pt.X, pt.Y, nil)
		}
	case wmLButtonUp:
		snap := o.ctrl.StateSnapshot()
		if snap.Settings.PetHidden {
			show := false
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &show})
		} else if pt, ok := getCursorScreenPos(); ok {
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

	hideTitle := "隐藏桌宠"
	if st.PetHidden {
		hideTitle = "显示桌宠"
	}
	appendMenuItem(hMenu, mfString, cmdToggleHide, hideTitle)
	appendCheckedItem(hMenu, cmdToggleLock, "穿透锁定 (Alt+Shift+W)", st.ClickThroughLocked, true)
	appendMenuItem(hMenu, mfString, cmdResetCorner, "回到右下角")
	appendMenuSep(hMenu)

	// 逗猫互动
	appendCheckedItem(hMenu, cmdToyLaser, "逗猫：激光红点", snap.ActiveToy.Kind == "laser", true)
	appendCheckedItem(hMenu, cmdToyYarn, "逗猫：毛线球", snap.ActiveToy.Kind == "yarn", true)
	appendCheckedItem(hMenu, cmdTogglePerch, "跳上活跃窗口顶边", st.PerchOnWindows, true)
	appendMenuSep(hMenu)

	hCatMenu, _, _ := procCreatePopupMenu.Call()
	var choices []catChoice
	multiPack := len(snap.Packs) > 1
	for pi, p := range snap.Packs {
		if multiPack {
			if pi > 0 {
				appendMenuSep(hCatMenu)
			}
			appendMenuItem(hCatMenu, mfString|mfGrayed|mfDisabled, 0, p.Name)
		}
		for _, v := range p.Variants {
			cmdID := uintptr(cmdSelectCatBase + len(choices))
			choices = append(choices, catChoice{packID: p.ID, variantID: v.ID})
			appendCheckedItem(hCatMenu, cmdID, v.Name, p.ID == st.PackID && v.ID == st.VariantID, true)
		}
	}
	appendSubMenu(hMenu, hCatMenu, "切换猫咪")

	hHudMenu, _, _ := procCreatePopupMenu.Call()
	appendCheckedItem(hHudMenu, cmdToggleSpeech, "对话气泡", st.ShowSpeechBubble, true)
	appendCheckedItem(hHudMenu, cmdToggleStatus, "状态胶囊", st.ShowStatusPill, true)
	appendCheckedItem(hHudMenu, cmdToggleTelemetry, "速度 / 上下文", st.ShowTelemetryBar, true)
	appendMenuSep(hHudMenu)
	appendCheckedItem(hHudMenu, cmdToggleSubHud, "子代理头顶信息", st.ShowSubagentHud, true)
	appendCheckedItem(hHudMenu, cmdToggleSubName, "  子代理 · 名称", st.ShowSubagentName, st.ShowSubagentHud)
	appendCheckedItem(hHudMenu, cmdToggleSubProg, "  子代理 · 进度文字", st.ShowSubagentProgress, st.ShowSubagentHud)
	appendCheckedItem(hHudMenu, cmdToggleSubBar, "  子代理 · 进度条", st.ShowSubagentBar, st.ShowSubagentHud)
	appendMenuSep(hHudMenu)
	appendMenuItem(hHudMenu, mfString, cmdShowAllHud, "全部显示")
	appendMenuItem(hHudMenu, mfString, cmdHideAllHud, "全部隐藏")
	appendSubMenu(hMenu, hHudMenu, "头顶信息")

	appendCheckedItem(hMenu, cmdToggleRoam, "自由走动", st.Roam == "free", true)
	appendMenuSep(hMenu)
	appendMenuItem(hMenu, mfString, cmdOpenWorkshop, "变出一只猫 / 打开工坊…")
	appendMenuItem(hMenu, mfString, cmdQuit, "退出")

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
	case cmdToggleHide:
		next := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &next})
	case cmdToggleLock:
		next := !st.ClickThroughLocked
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &next})
	case cmdResetCorner:
		o.ctrl.ResetCornerPosition()
	case cmdToyLaser:
		if snap.ActiveToy.Kind == "laser" {
			o.ctrl.SetToy(ToyRequest{Toy: "none"})
		} else {
			o.ctrl.SetToy(ToyRequest{Toy: "laser", DurationSec: 25})
		}
	case cmdToyYarn:
		if snap.ActiveToy.Kind == "yarn" {
			o.ctrl.SetToy(ToyRequest{Toy: "none"})
		} else {
			o.ctrl.SetToy(ToyRequest{Toy: "yarn", DurationSec: 25})
		}
	case cmdTogglePerch:
		next := !st.PerchOnWindows
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &next})
	case cmdToggleRoam:
		next := "free"
		if st.Roam == "free" {
			next = "off"
		}
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
	case cmdToggleSpeech:
		next := !st.ShowSpeechBubble
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ShowSpeechBubble: &next})
	case cmdToggleStatus:
		next := !st.ShowStatusPill
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ShowStatusPill: &next})
	case cmdToggleTelemetry:
		next := !st.ShowTelemetryBar
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ShowTelemetryBar: &next})
	case cmdToggleSubHud:
		next := !st.ShowSubagentHud
		patch := PetSettingsPatch{ShowSubagentHud: &next}
		if next && !st.ShowSubagentName && !st.ShowSubagentProgress && !st.ShowSubagentBar {
			t := true
			patch.ShowSubagentName, patch.ShowSubagentProgress, patch.ShowSubagentBar = &t, &t, &t
		}
		_, _ = o.ctrl.ApplySettingsPatch(patch)
	case cmdToggleSubName:
		next := !st.ShowSubagentName
		patch := PetSettingsPatch{ShowSubagentName: &next}
		if !next && !st.ShowSubagentProgress && !st.ShowSubagentBar {
			f := false
			patch.ShowSubagentHud = &f
		}
		_, _ = o.ctrl.ApplySettingsPatch(patch)
	case cmdToggleSubProg:
		next := !st.ShowSubagentProgress
		patch := PetSettingsPatch{ShowSubagentProgress: &next}
		if !st.ShowSubagentName && !next && !st.ShowSubagentBar {
			f := false
			patch.ShowSubagentHud = &f
		}
		_, _ = o.ctrl.ApplySettingsPatch(patch)
	case cmdToggleSubBar:
		next := !st.ShowSubagentBar
		patch := PetSettingsPatch{ShowSubagentBar: &next}
		if !st.ShowSubagentName && !st.ShowSubagentProgress && !next {
			f := false
			patch.ShowSubagentHud = &f
		}
		_, _ = o.ctrl.ApplySettingsPatch(patch)
	case cmdShowAllHud:
		t := true
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{
			ShowSpeechBubble: &t, ShowStatusPill: &t, ShowTelemetryBar: &t,
			ShowSubagentHud: &t, ShowSubagentName: &t, ShowSubagentProgress: &t, ShowSubagentBar: &t,
		})
		o.ClearSubagentOverrides()
	case cmdHideAllHud:
		f := false
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{
			ShowSpeechBubble: &f, ShowStatusPill: &f, ShowTelemetryBar: &f, ShowSubagentHud: &f,
		})
		o.ClearSubagentOverrides()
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
