package main

import (
	"fmt"
	"slices"
	"strings"
)

func splitCatKey(raw string) (string, string, bool) {
	pid, vid, ok := strings.Cut(trimStr(raw), "/")
	pid, vid = trimStr(pid), trimStr(vid)
	if !ok || pid == "" || vid == "" {
		return "", "", false
	}
	return pid, vid, true
}

func normalizeCatKey(raw string) string {
	if pid, vid, ok := splitCatKey(raw); ok {
		return CatKey(pid, vid)
	}
	return ""
}

func activeCatSlicesEqual(a, b []ActiveCatPlacement) bool { return slices.Equal(a, b) }

func effectiveActiveCatPlacements(st PetSettings) []ActiveCatPlacement {
	return dedupeActiveCatPlacements(st.ActiveCats)
}

func effectiveActiveCatPlacementsForSnapshot(snap AppStateSnapshot) []ActiveCatPlacement {
	if clean := dedupeActiveCatPlacements(snap.Settings.ActiveCats); len(clean) > 0 {
		return clean
	}
	return []ActiveCatPlacement{snap.Settings.PrimaryCat()}
}

func primaryKeyOf(list []ActiveCatPlacement) string {
	for _, ac := range list {
		if ac.Primary {
			return CatKey(ac.PackID, ac.VariantID)
		}
	}
	if len(list) > 0 {
		return CatKey(list[0].PackID, list[0].VariantID)
	}
	return ""
}

func ResolveCatNameByKey(snap AppStateSnapshot, catKey string) string {
	if pid, vid, ok := splitCatKey(catKey); ok {
		if name := findVariantName(snap.Packs, pid, vid); name != "" {
			return name
		}
	}
	return ResolveActiveCatName(snap)
}

func removeCatFromPlacements(base []ActiveCatPlacement, targetKey string) ([]ActiveCatPlacement, bool) {
	if len(base) <= 1 {
		return base, false
	}
	kept := make([]ActiveCatPlacement, 0, len(base)-1)
	for _, ac := range base {
		if CatKey(ac.PackID, ac.VariantID) != targetKey {
			kept = append(kept, ac)
		}
	}
	if len(kept) == len(base) || len(kept) == 0 {
		return base, false
	}
	return dedupeActiveCatPlacements(kept), true
}

func ToggleActiveCatPlacement(st PetSettings, packID, variantID string) ([]ActiveCatPlacement, bool, bool) {
	pid, vid := trimStr(packID), trimStr(variantID)
	base := effectiveActiveCatPlacements(st)
	if pid == "" || vid == "" {
		return base, false, false
	}
	targetKey := CatKey(pid, vid)
	for _, ac := range base {
		if CatKey(ac.PackID, ac.VariantID) == targetKey {
			next, ok := removeCatFromPlacements(base, targetKey)
			return next, false, ok
		}
	}
	out := append(append([]ActiveCatPlacement(nil), base...), ActiveCatPlacement{
		PackID: pid, VariantID: vid, Primary: len(base) == 0, AnchorX: 0.90, AnchorY: 1.0,
	})
	return dedupeActiveCatPlacements(out), st.PetHidden, true
}

func SetPrimaryCatPlacement(st PetSettings, catKey string) ([]ActiveCatPlacement, bool) {
	pid, vid, ok := splitCatKey(catKey)
	base := effectiveActiveCatPlacements(st)
	if !ok {
		return base, false
	}
	next := upsertPrimaryCatPlacement(base, pid, vid)
	if activeCatSlicesEqual(base, next) && activeCatSlicesEqual(st.ActiveCats, next) {
		return next, false
	}
	return next, true
}

func RemoveActiveCatPlacement(st PetSettings, catKey string) ([]ActiveCatPlacement, bool) {
	pid, vid, ok := splitCatKey(catKey)
	base := effectiveActiveCatPlacements(st)
	if !ok {
		return base, false
	}
	return removeCatFromPlacements(base, CatKey(pid, vid))
}

func hideMenuTitle(hidden bool) string {
	if hidden {
		return "显示桌面猫咪"
	}
	return "隐藏桌面猫咪"
}

func appendDynamicMenuTail(items []TrayMenuItem, snap AppStateSnapshot) []TrayMenuItem {
	if snap.Settings.ClickThroughLocked {
		items = append(items, TrayMenuItem{Title: "解除鼠标穿透锁定", Action: "unlock_click_through"})
	}
	if u := snap.Update; u != nil && u.HasUpdate && !u.Dismissed && trimStr(u.LatestVersion) != "" {
		items = append(items, TrayMenuItem{Title: "发现新版本 v" + trimStr(u.LatestVersion) + "…", Action: "open_update"})
	}
	return append(items, TrayMenuItem{Sep: true}, TrayMenuItem{Title: "退出 MeowPet", Action: "quit"})
}

func BuildTrayMenuItems(snap AppStateSnapshot) []TrayMenuItem {
	st := snap.Settings
	activeList := effectiveActiveCatPlacementsForSnapshot(snap)
	activeCount, primaryKey := len(activeList), primaryKeyOf(activeList)
	onDeskMap := make(map[string]bool, activeCount)
	for _, ac := range activeList {
		onDeskMap[CatKey(ac.PackID, ac.VariantID)] = true
	}

	var catSub []TrayMenuItem
	for pi, p := range snap.Packs {
		if pi > 0 {
			catSub = append(catSub, TrayMenuItem{Sep: true})
		}
		catSub = append(catSub, TrayMenuItem{Title: firstNonEmpty(p.Name, p.ID), Disabled: true})
		for _, v := range p.Variants {
			k := CatKey(p.ID, v.ID)
			onDesk := onDeskMap[k]
			title := v.Name
			if activeCount >= 2 && onDesk && k == primaryKey {
				title += " · 主猫"
			}
			catSub = append(catSub, TrayMenuItem{
				Title: title, Action: "toggle_cat:" + k, Checked: onDesk, Disabled: activeCount <= 1 && onDesk,
			})
		}
	}

	items := []TrayMenuItem{
		{Title: fmt.Sprintf("在场猫咪（%d 只）", activeCount), Submenu: catSub},
		{Title: "打开猫咪工坊…", Action: "open_workshop"},
		{Sep: true},
		{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		{Title: hideMenuTitle(st.PetHidden), Action: "toggle_hide"},
		{Title: "全部回到桌角", Action: "reset_pos"},
	}
	return appendDynamicMenuTail(items, snap)
}

func BuildCatContextMenuItems(snap AppStateSnapshot, targetKey string) []TrayMenuItem {
	st := snap.Settings
	activeList := effectiveActiveCatPlacementsForSnapshot(snap)
	activeCount, primaryKey := len(activeList), primaryKeyOf(activeList)
	tk := firstNonEmpty(normalizeCatKey(targetKey), primaryKey)

	items := []TrayMenuItem{{Title: ResolveCatNameByKey(snap, tk), Disabled: true}}
	if activeCount > 1 && tk != "" && tk != primaryKey {
		items = append(items, TrayMenuItem{Title: "设为伴读主猫", Action: "set_primary:" + tk})
	}
	resetAction := "reset_cat"
	if tk != "" {
		resetAction += ":" + tk
	}
	items = append(items, TrayMenuItem{Title: "回到桌角", Action: resetAction})
	if activeCount > 1 && tk != "" {
		items = append(items, TrayMenuItem{Title: "下桌休息", Action: "remove_cat:" + tk})
	}
	items = append(items,
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "打开猫咪工坊…", Action: "open_workshop"},
		TrayMenuItem{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		TrayMenuItem{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		TrayMenuItem{Title: hideMenuTitle(st.PetHidden), Action: "toggle_hide"},
	)
	if activeCount > 1 {
		items = append(items, TrayMenuItem{Title: "全部回到桌角", Action: "reset_pos"})
	}
	return appendDynamicMenuTail(items, snap)
}

func resolveMenuTargetKey(act, bareCmd, fallbackKey string) (string, bool) {
	if act == bareCmd {
		k := normalizeCatKey(fallbackKey)
		return k, k != ""
	}
	if rest, ok := strings.CutPrefix(act, bareCmd+":"); ok {
		k := firstNonEmpty(normalizeCatKey(rest), normalizeCatKey(fallbackKey))
		return k, k != ""
	}
	return "", false
}

func boolPtr(v bool) *bool { return &v }

func ApplyMenuSettingsAction(ctrl *AppController, act, fallbackTargetKey string) bool {
	if ctrl == nil {
		return false
	}
	st := ctrl.RenderState().Settings
	apply := func(p PetSettingsPatch) bool { _, _ = ctrl.ApplySettingsPatch(p); return true }
	switch {
	case act == "toggle_hide":
		return apply(PetSettingsPatch{PetHidden: boolPtr(!st.PetHidden)})
	case act == "toggle_lock":
		return apply(PetSettingsPatch{ClickThroughLocked: boolPtr(!st.ClickThroughLocked)})
	case act == "unlock_click_through":
		return apply(PetSettingsPatch{ClickThroughLocked: boolPtr(false)})
	case act == "toggle_perch":
		return apply(PetSettingsPatch{PerchOnWindows: boolPtr(!st.PerchOnWindows)})
	case act == "toggle_roam":
		next := "free"
		if st.Roam == "free" {
			next = "off"
		}
		return apply(PetSettingsPatch{Roam: &next})
	case strings.HasPrefix(act, "toggle_cat:"):
		if pid, vid, ok := splitCatKey(strings.TrimPrefix(act, "toggle_cat:")); ok {
			if next, wake, changed := ToggleActiveCatPlacement(st, pid, vid); changed {
				patch := PetSettingsPatch{ActiveCats: &next}
				if wake {
					patch.PetHidden = boolPtr(false)
				}
				_, _ = ctrl.ApplySettingsPatch(patch)
			}
		}
		return true
	}
	if tk, ok := resolveMenuTargetKey(act, "set_primary", fallbackTargetKey); ok {
		if next, changed := SetPrimaryCatPlacement(st, tk); changed {
			_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &next})
		}
		return true
	}
	if tk, ok := resolveMenuTargetKey(act, "remove_cat", fallbackTargetKey); ok {
		if next, changed := RemoveActiveCatPlacement(st, tk); changed {
			_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &next})
		}
		return true
	}
	return false
}
