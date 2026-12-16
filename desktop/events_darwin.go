//go:build darwin

package main

/*
#include "darwin_internal.h"
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unsafe"
)

func (o *OverlayHost) presentHUD(rs RenderSnapshot, prim *FleetMember, mp PetPose, bl, bt, br, bb float64, nowT time.Time) {
	isDark := C.meowDarwinIsDarkMode() != 0
	vm, shouldChime, triggerEntrance := o.hudTracker.Eval(rs, nowT, "darwin", isDark)
	if shouldChime {
		if wav := AttentionChimeWAV(); len(wav) > 44 {
			C.meowDarwinPlayChime(unsafe.Pointer(&wav[0]), C.int(len(wav)))
		}
	}
	if !vm.Visible || vm.Mode == HUDModeNone {
		var hid C.MeowHUDState
		hid.hidden = 1
		C.meowDarwinPresentHUD(&hid)
		return
	}
	mon := o.displayAtPoint(mp.HeadX, mp.HeadTopY)
	if prim != nil {
		if found, ok := findDisplayByID(o.displays, prim.EffectiveDisplayID); ok {
			mon = found
		}
	}
	cTitle := C.CString(vm.Title)
	cBody := C.CString(vm.Body)
	cHint := C.CString(vm.UnlockHint)
	cPill := C.CString(vm.PillText)
	cBub := C.CString(vm.BubbleText)
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cBody))
		C.free(unsafe.Pointer(cHint))
		C.free(unsafe.Pointer(cPill))
		C.free(unsafe.Pointer(cBub))
	}()

	var hud C.MeowHUDState
	hud.locked = boolToCInt(o.isLocked)
	hud.mode = C.int(vm.Mode)
	hud.collapsedToPill = boolToCInt(vm.CollapsedToPill)
	hud.showCloseBtn = boolToCInt(vm.ShowCloseButton)
	hud.showBubbleDot = boolToCInt(vm.ShowBubbleDot)
	hud.triggerEntrance = boolToCInt(triggerEntrance)
	hud.revision = C.uint64_t(vm.Revision)
	hud.headX = C.double(mp.HeadX)
	hud.headTopY = C.double(mp.HeadTopY)
	hud.catL, hud.catT, hud.catR, hud.catB = C.double(bl), C.double(bt), C.double(br), C.double(bb)
	hud.workL, hud.workT, hud.workR, hud.workB = C.double(mon.Left), C.double(mon.Top), C.double(mon.Right), C.double(mon.Bottom)
	hud.bgR, hud.bgG, hud.bgB = C.int(vm.Palette.Bg.R), C.int(vm.Palette.Bg.G), C.int(vm.Palette.Bg.B)
	hud.borderR, hud.borderG, hud.borderB = C.int(vm.Palette.Border.R), C.int(vm.Palette.Border.G), C.int(vm.Palette.Border.B)
	hud.dotR, hud.dotG, hud.dotB = C.int(vm.PillDot.R), C.int(vm.PillDot.G), C.int(vm.PillDot.B)
	hud.textR, hud.textG, hud.textB = C.int(vm.Palette.Text.R), C.int(vm.Palette.Text.G), C.int(vm.Palette.Text.B)
	hud.title = cTitle
	hud.body = cBody
	hud.unlockHint = cHint
	hud.pillText = cPill
	hud.bubbleText = cBub
	C.meowDarwinPresentHUD(&hud)
}

func (o *OverlayHost) resetAllToCorners() {
	if o == nil || len(o.fleet.Members) == 0 {
		return
	}
	o.refreshScreens()
	o.draggingWinID = 0
	C.meowDarwinCancelDragLock()
	o.fleet.ResetAllToCorners(o.displays)
	o.fleet.MarkAnchorDirty(time.Now())
	o.ensureTimer(16)
	o.renderFleet(true)
}

func (o *OverlayHost) handlePointerEvent(wid uint32, kind int, x, y float64, nowT time.Time) {
	if kind == int(C.MEOW_PTR_TRAY) {
		o.menuTargetWinID = 0
		o.menuTargetKey = ""
		o.popupMenu(true)
		return
	}
	if o.hiddenAtomic.Load() || o.lockedAtomic.Load() || !isFiniteFloat(x) || !isFiniteFloat(y) {
		return
	}
	nowSec := float64(nowT.UnixNano()) / 1e9
	switch kind {
	case int(C.MEOW_PTR_DOWN):
		m := o.memberByWinID(wid)
		if m == nil || m.Actor == nil {
			return
		}
		o.draggingWinID = wid
		o.menuTargetWinID = wid
		o.menuTargetKey = m.Key
		m.Actor.PointerDown(x, y, nowSec)
		o.ensureTimer(16)
		o.renderFleet(false)
	case int(C.MEOW_PTR_DRAG):
		targetID := wid
		if o.draggingWinID != 0 {
			targetID = o.draggingWinID
		}
		m := o.memberByWinID(targetID)
		if m == nil || m.Actor == nil {
			return
		}
		disp := o.displayAtPoint(x, y)
		if m.EffectiveDisplayID != disp.ID {
			m.EffectiveDisplayID = disp.ID
			o.fleet.MarkAnchorDirty(nowT)
		}
		m.Actor.UpdateDragWorkArea(disp.Left, disp.Top, disp.Right, disp.Bottom)
		m.Actor.PointerMove(x, y, nowSec)
		o.ensureTimer(16)
		o.renderFleet(false)
	case int(C.MEOW_PTR_UP):
		targetID := wid
		if o.draggingWinID != 0 {
			targetID = o.draggingWinID
		}
		o.draggingWinID = 0
		m := o.memberByWinID(targetID)
		if m == nil || m.Actor == nil {
			return
		}
		wasHeld := m.Actor.State == StateHeld
		disp := o.displayAtPoint(x, y)
		prevDisp := m.EffectiveDisplayID
		m.EffectiveDisplayID = disp.ID
		m.Actor.UpdateDragWorkArea(disp.Left, disp.Top, disp.Right, disp.Bottom)
		if wasHeld {
			m.SoftFallbackToPrimary = false
			if o.perchAtomic.Load() {
				bar := o.snapshotTopBars()[disp.ID]
				m.Actor.SetActiveWindowTopBar(bar, bar.Valid)
			}
		}
		m.Actor.PointerUp(x, y, nowSec)
		if wasHeld {
			o.fleet.MarkManualPerch(m.Key, m.Actor.OnWindowPerch)
			for _, other := range o.fleet.Members {
				if other != nil && other != m && other.Actor != nil && other.EffectiveDisplayID == m.EffectiveDisplayID &&
					math.Abs(other.Actor.X-m.Actor.X) < 76.0 && math.Abs(other.Actor.Y-m.Actor.Y) <= 20.0 {
					o.fleet.RecordCuddle(m.Key, other.Key, nowSec)
				}
			}
			o.fleet.MarkAnchorDirty(nowT)
		} else if prevDisp != disp.ID {
			o.fleet.MarkAnchorDirty(nowT)
		}
		o.ensureTimer(16)
		o.renderFleet(false)
	case int(C.MEOW_PTR_RIGHT_UP):
		if m := o.memberByWinID(wid); m != nil {
			o.menuTargetWinID = wid
			o.menuTargetKey = m.Key
			if m.Actor != nil {
				m.Actor.LastInteractAt = nowSec
			}
		} else {
			o.menuTargetWinID = 0
			o.menuTargetKey = ""
		}
		o.popupMenu(false)
	}
}

func (o *OverlayHost) activateHostOrFallback(rev uint64) {
	rs := o.ctrl.RenderState()
	if (!rs.Attention.Visible && normalizeStatus(rs.Status) != "ATTENTION") ||
		(rev != 0 && rs.Attention.Revision != 0 && rs.Attention.Revision != rev) {
		return
	}
	targets := ResolveHostActivationTargets(rs.Attention)
	cCSV := C.CString(strings.Join(targets.DarwinBundleIDs, ","))
	ok := C.meowDarwinActivateHostWindow(C.int(targets.TargetPID), cCSV)
	C.free(unsafe.Pointer(cCSV))
	if ok == 0 {
		targetRev := rev
		if rs.Attention.Revision != 0 {
			targetRev = rs.Attention.Revision
		}
		o.hudTracker.NotifyActivateFailed(targetRev, time.Now())
		o.RequestSync()
		time.AfterFunc(HUDFallbackTipDuration+40*time.Millisecond, func() {
			o.RequestSync()
		})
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
	if o.draggingWinID != 0 && o.winToKey[o.draggingWinID] == targetKey {
		m.Actor.Pressing = false
		o.draggingWinID = 0
		C.meowDarwinCancelDragLock()
	}
	o.refreshScreens()
	disp, ok := findDisplayByID(o.displays, m.EffectiveDisplayID)
	if !ok {
		_, disp = normalizeFleetDisplays(o.displays)
	}
	m.EffectiveDisplayID = disp.ID
	m.SoftFallbackToPrimary = false
	m.Actor.SetWorkArea(disp.Left, disp.Top, disp.Right, disp.Bottom)
	m.ManualWindowPerch = false
	m.Actor.ResetToBottomRight()
	o.fleet.MarkAnchorDirty(time.Now())
	o.ensureTimer(16)
	o.renderFleet(true)
}

func (o *OverlayHost) executeMenuAction(act string) {
	if ApplyMenuSettingsAction(o.ctrl, act, o.menuTargetKey) {
		return
	}
	if tk, ok := resolveMenuTargetKey(act, "reset_cat", o.menuTargetKey); ok {
		o.resetSingleCatToCorner(tk)
		return
	}
	switch act {
	case "reset_pos":
		o.ctrl.ResetCornerPosition()
	case "open_workshop":
		u := C.CString(fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort()))
		C.meowDarwinOpenURL(u)
		C.free(unsafe.Pointer(u))
	case "open_update":
		if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			u := C.CString(o.ctrl.SafeUpdateDownloadURL())
			C.meowDarwinOpenURL(u)
			C.free(unsafe.Pointer(u))
		}
	case "quit":
		o.ctrl.QuitApplication()
	}
}

func (o *OverlayHost) popupMenu(fromStatusItem bool) {
	snap := o.ctrl.StateSnapshot()
	var items []TrayMenuItem
	if fromStatusItem || o.menuTargetKey == "" {
		items = BuildTrayMenuItems(snap)
	} else {
		items = BuildCatContextMenuItems(snap, o.menuTargetKey)
	}
	jb, _ := json.Marshal(items)
	cs := C.CString(string(jb))
	C.meowDarwinShowContextMenu(cs, boolToCInt(fromStatusItem))
	C.free(unsafe.Pointer(cs))
}
