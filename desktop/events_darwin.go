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
	cTitle, cBody, cHint := C.CString(vm.Title), C.CString(vm.Body), C.CString(vm.UnlockHint)
	cPill, cBub := C.CString(vm.PillText), C.CString(vm.BubbleText)
	defer func() {
		C.free(unsafe.Pointer(cTitle))
		C.free(unsafe.Pointer(cBody))
		C.free(unsafe.Pointer(cHint))
		C.free(unsafe.Pointer(cPill))
		C.free(unsafe.Pointer(cBub))
	}()

	var hud C.MeowHUDState
	hud.locked = C.int(iff(o.isLocked, 1, 0))
	hud.mode = C.int(vm.Mode)
	hud.isAttention = C.int(iff(vm.ShowAttention, 1, 0))
	hud.collapsedToPill = C.int(iff(vm.CollapsedToPill, 1, 0))
	hud.showCloseBtn = C.int(iff(vm.ShowCloseButton, 1, 0))
	hud.triggerEntrance = C.int(iff(triggerEntrance, 1, 0))
	hud.revision = C.uint64_t(vm.Revision)
	hud.headX, hud.headTopY = C.double(mp.HeadX), C.double(mp.HeadTopY)
	hud.catL, hud.catT, hud.catR, hud.catB = C.double(bl), C.double(bt), C.double(br), C.double(bb)
	hud.workL, hud.workT, hud.workR, hud.workB = C.double(mon.Left), C.double(mon.Top), C.double(mon.Right), C.double(mon.Bottom)
	hud.bgR, hud.bgG, hud.bgB = C.int(vm.Palette.Bg.R), C.int(vm.Palette.Bg.G), C.int(vm.Palette.Bg.B)
	hud.borderR, hud.borderG, hud.borderB = C.int(vm.Palette.Border.R), C.int(vm.Palette.Border.G), C.int(vm.Palette.Border.B)
	hud.dotR, hud.dotG, hud.dotB = C.int(vm.PillDot.R), C.int(vm.PillDot.G), C.int(vm.PillDot.B)
	hud.textR, hud.textG, hud.textB = C.int(vm.Palette.Text.R), C.int(vm.Palette.Text.G), C.int(vm.Palette.Text.B)
	hud.title, hud.body, hud.unlockHint, hud.pillText, hud.bubbleText = cTitle, cBody, cHint, cPill, cBub
	C.meowDarwinPresentHUD(&hud)
}

func (o *OverlayHost) resetAllToCorners() {
	if o == nil || len(o.fleet.Members) == 0 {
		return
	}
	o.refreshScreens()
	o.draggingWinID = 0
	o.fleet.ResetAllToCorners(o.displays)
	o.fleet.MarkAnchorDirty(time.Now())
	o.ensureTimer(16)
	o.renderFleet(true)
}

func (o *OverlayHost) handlePointerEvent(wid uint32, kind int, x, y float64, nowT time.Time) {
	if kind == int(C.MEOW_PTR_TRAY) {
		o.menuFromTray, o.menuTargetWinID, o.menuTargetKey = true, 0, ""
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
		o.draggingWinID, o.menuTargetWinID, o.menuTargetKey = wid, wid, m.Key
		m.Actor.PointerDown(x, y, nowSec)
		o.ensureTimer(16)
		o.renderFleet(false)
	case int(C.MEOW_PTR_DRAG):
		targetID := iff(o.draggingWinID != 0, o.draggingWinID, wid)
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
		targetID := iff(o.draggingWinID != 0, o.draggingWinID, wid)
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
		o.menuFromTray = false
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
		o.hudTracker.NotifyActivateFailed(iff(rs.Attention.Revision != 0, rs.Attention.Revision, rev), time.Now())
		o.RequestSync()
		time.AfterFunc(HUDFallbackTipDuration+40*time.Millisecond, func() { o.RequestSync() })
	}
}

func (o *OverlayHost) executeMenuAction(act string) {
	st := o.ctrl.RenderState().Settings
	switch {
	case act == "toggle_hide":
		v := !st.PetHidden
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &v})
	case act == "toggle_lock":
		v := !st.ClickThroughLocked
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &v})
	case act == "unlock_click_through":
		unlock := false
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &unlock})
	case act == "reset_pos" || act == "reset_all_pos":
		o.ctrl.ResetCornerPosition()
	case act == "reset_cat":
		if m := o.fleet.Member(o.menuTargetKey); m != nil && m.Actor != nil {
			m.ManualWindowPerch = false
			m.Actor.ResetToBottomRight()
			o.fleet.MarkAnchorDirty(time.Now())
			o.renderFleet(true)
		}
	case act == "set_primary":
		if parts := strings.SplitN(o.menuTargetKey, "/", 2); len(parts) == 2 {
			next := upsertPrimaryCatPlacement(st.ActiveCats, parts[0], parts[1])
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &next})
		}
	case act == "remove_cat":
		if len(st.ActiveCats) > 1 && o.menuTargetKey != "" {
			kept := make([]ActiveCatPlacement, 0, len(st.ActiveCats)-1)
			for _, ac := range st.ActiveCats {
				if CatKey(ac.PackID, ac.VariantID) != o.menuTargetKey {
					kept = append(kept, ac)
				}
			}
			if len(kept) > 0 {
				_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &kept})
			}
		}
	case act == "toggle_perch":
		v := !st.PerchOnWindows
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &v})
	case act == "toggle_roam":
		next := iff(st.Roam == "free", "off", "free")
		_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
	case act == "open_workshop":
		u := C.CString(fmt.Sprintf("http://127.0.0.1:%d/workshop", o.ctrl.ListenPort()))
		C.meowDarwinOpenURL(u)
		C.free(unsafe.Pointer(u))
	case act == "open_update":
		if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			u := C.CString(o.ctrl.SafeUpdateDownloadURL())
			C.meowDarwinOpenURL(u)
			C.free(unsafe.Pointer(u))
		}
	case act == "quit":
		o.ctrl.QuitApplication()
	case strings.HasPrefix(act, "cat:"):
		if parts := strings.SplitN(strings.TrimPrefix(act, "cat:"), "/", 2); len(parts) == 2 {
			p, v, show := parts[0], parts[1], false
			_, _ = o.ctrl.ApplySettingsPatch(PetSettingsPatch{PackID: &p, VariantID: &v, PetHidden: &show})
		}
	}
}

func (o *OverlayHost) popupMenu(fromStatusItem bool) {
	jb, _ := json.Marshal(BuildTrayMenuItems(o.ctrl.StateSnapshot()))
	cs := C.CString(string(jb))
	C.meowDarwinShowContextMenu(cs, C.int(iff(fromStatusItem, 1, 0)))
	C.free(unsafe.Pointer(cs))
}
