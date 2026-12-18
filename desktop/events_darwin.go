//go:build darwin

package main

/*
#include "darwin_internal.h"
*/
import "C"

import (
	"encoding/json"
	"math"
	"strings"
	"time"
	"unsafe"
)

func (o *OverlayHost) presentHUD(rs RenderSnapshot, prim *FleetMember, mp PetPose, bl, bt, br, bb float64, nowT time.Time) {
	vm, shouldChime, triggerEntrance := o.hudTracker.Eval(rs, nowT, "darwin", C.meowDarwinIsDarkMode() != 0)
	if shouldChime {
		if wav := AttentionChimeWAV(); len(wav) > 44 {
			C.meowDarwinPlayChime(unsafe.Pointer(&wav[0]), C.int(len(wav)))
		}
	}
	if !vm.IsVisible() {
		hid := C.MeowHUDState{hidden: 1}
		C.meowDarwinPresentHUD(&hid)
		return
	}
	mon := o.displayAtPoint(mp.HeadX, mp.HeadTopY)
	if prim != nil {
		if found, ok := findDisplayByID(o.displays, prim.EffectiveDisplayID); ok {
			mon = found
		}
	}
	mainText := vm.Title
	switch vm.Variant {
	case HUDVariantPill:
		mainText = vm.PillText
	case HUDVariantBubble:
		mainText = vm.BubbleText
	}
	cText, cBody, cHint := C.CString(mainText), C.CString(vm.Body), C.CString(vm.UnlockHint)
	defer func() {
		C.free(unsafe.Pointer(cText))
		C.free(unsafe.Pointer(cBody))
		C.free(unsafe.Pointer(cHint))
	}()

	hud := C.MeowHUDState{
		variant: C.int(vm.Variant), locked: boolToCInt(vm.ClickThrough),
		collapsedToPill: boolToCInt(vm.CollapsedToPill), showBubbleDot: boolToCInt(vm.ShowBubbleDot),
		triggerEntrance: boolToCInt(triggerEntrance), revision: C.uint64_t(vm.Revision),
		headX: C.double(mp.HeadX), headTopY: C.double(mp.HeadTopY),
		catL: C.double(bl), catT: C.double(bt), catR: C.double(br), catB: C.double(bb),
		workL: C.double(mon.Left), workT: C.double(mon.Top), workR: C.double(mon.Right), workB: C.double(mon.Bottom),
		bgR: C.int(vm.Palette.Bg.R), bgG: C.int(vm.Palette.Bg.G), bgB: C.int(vm.Palette.Bg.B),
		borderR: C.int(vm.Palette.Border.R), borderG: C.int(vm.Palette.Border.G), borderB: C.int(vm.Palette.Border.B),
		dotR: C.int(vm.PillDot.R), dotG: C.int(vm.PillDot.G), dotB: C.int(vm.PillDot.B),
		textR: C.int(vm.Palette.Text.R), textG: C.int(vm.Palette.Text.G), textB: C.int(vm.Palette.Text.B),
		text: cText, body: cBody, unlockHint: cHint,
	}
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

func (o *OverlayHost) activeDragMember(wid uint32) *FleetMember {
	if o.draggingWinID != 0 {
		wid = o.draggingWinID
	}
	return o.memberByWinID(wid)
}

func (o *OverlayHost) abortActiveDrag(nowT time.Time, snapFloor bool) {
	if o == nil || o.draggingWinID == 0 {
		return
	}
	m := o.activeDragMember(o.draggingWinID)
	o.draggingWinID = 0
	C.meowDarwinCancelDragLock()
	if m == nil || m.Actor == nil {
		return
	}
	if m.Actor.State != StateHeld {
		m.Actor.Pressing = false
		return
	}
	nowSec := float64(nowT.UnixNano()) / 1e9
	if snapFloor {
		m.Actor.PointerUp(math.NaN(), math.NaN(), nowSec)
		return
	}
	m.Actor.PointerUp(m.Actor.HoldX, m.Actor.HoldY, nowSec)
	o.RecordManualDrop(m, 76.0, 20.0, nowSec, nowT)
}

func (o *OverlayHost) handlePointerEvent(wid uint32, kind int, x, y float64, nowT time.Time) {
	if kind == int(C.MEOW_PTR_TRAY) {
		o.menuTargetWinID, o.menuTargetKey = 0, ""
		o.popupMenu(true)
		return
	}
	blocked := o.hiddenAtomic.Load() || o.lockedAtomic.Load()
	if !isFiniteFloat(x) || !isFiniteFloat(y) || (blocked && (kind != int(C.MEOW_PTR_UP) || o.draggingWinID == 0)) {
		return
	}
	nowSec := float64(nowT.UnixNano()) / 1e9
	switch kind {
	case int(C.MEOW_PTR_DOWN):
		if m := o.memberByWinID(wid); m != nil && m.Actor != nil {
			o.draggingWinID, o.menuTargetWinID, o.menuTargetKey = wid, wid, m.Key
			m.Actor.PointerDown(x, y, nowSec)
			o.ensureTimer(16)
			o.renderFleet(false)
		}
	case int(C.MEOW_PTR_DRAG):
		if m := o.activeDragMember(wid); m != nil && m.Actor != nil {
			disp := o.displayAtPoint(x, y)
			if m.EffectiveDisplayID != disp.ID {
				m.EffectiveDisplayID = disp.ID
				o.fleet.MarkAnchorDirty(nowT)
			}
			m.Actor.UpdateDragWorkArea(disp.Left, disp.Top, disp.Right, disp.Bottom)
			m.Actor.PointerMove(x, y, nowSec)
			o.ensureTimer(16)
			o.renderFleet(false)
		}
	case int(C.MEOW_PTR_UP):
		m := o.activeDragMember(wid)
		o.draggingWinID = 0
		if m == nil || m.Actor == nil {
			return
		}
		wasHeld, prevDisp, disp := m.Actor.State == StateHeld, m.EffectiveDisplayID, o.displayAtPoint(x, y)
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
			o.RecordManualDrop(m, 76.0, 20.0, nowSec, nowT)
		} else if prevDisp != disp.ID {
			o.fleet.MarkAnchorDirty(nowT)
		}
		o.ensureTimer(16)
		o.renderFleet(false)
	case int(C.MEOW_PTR_RIGHT_UP):
		o.menuTargetWinID, o.menuTargetKey = 0, ""
		if m := o.memberByWinID(wid); m != nil {
			o.menuTargetWinID, o.menuTargetKey = wid, m.Key
			if m.Actor != nil {
				m.Actor.LastInteractAt = nowSec
			}
		}
		o.popupMenu(false)
	}
}

func (o *OverlayHost) activateHostOrFallback(rev uint64) {
	o.HandleHUDAction(o.ctrl, 1, rev, func(t HostActivationTargets) bool {
		cCSV := C.CString(strings.Join(t.DarwinBundleIDs, ","))
		defer C.free(unsafe.Pointer(cCSV))
		return C.meowDarwinActivateHostWindow(C.int(t.TargetPID), cCSV) != 0
	}, o.RequestSync)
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
		m.Actor.Pressing, o.draggingWinID = false, 0
		C.meowDarwinCancelDragLock()
	}
	o.refreshScreens()
	disp, ok := findDisplayByID(o.displays, m.EffectiveDisplayID)
	if !ok {
		_, disp = normalizeFleetDisplays(o.displays)
	}
	m.EffectiveDisplayID, m.SoftFallbackToPrimary, m.ManualWindowPerch = disp.ID, false, false
	m.Actor.SetWorkArea(disp.Left, disp.Top, disp.Right, disp.Bottom)
	m.Actor.ResetToBottomRight()
	o.fleet.MarkAnchorDirty(time.Now())
	o.ensureTimer(16)
	o.renderFleet(true)
}

func (o *OverlayHost) executeMenuAction(act string) {
	DispatchCommonMenuAction(o.ctrl, act, o.menuTargetKey, o.resetSingleCatToCorner, func(rawURL string) {
		u := C.CString(rawURL)
		C.meowDarwinOpenURL(u)
		C.free(unsafe.Pointer(u))
	})
}

func (o *OverlayHost) popupMenu(fromStatusItem bool) {
	snap := o.ctrl.StateSnapshot()
	items := BuildTrayMenuItems(snap)
	if !fromStatusItem && o.menuTargetKey != "" {
		items = BuildCatContextMenuItems(snap, o.menuTargetKey)
	}
	jb, _ := json.Marshal(items)
	cs := C.CString(string(jb))
	C.meowDarwinShowContextMenu(cs, boolToCInt(fromStatusItem))
	C.free(unsafe.Pointer(cs))
}
