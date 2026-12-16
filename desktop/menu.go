package main

import (
	"fmt"
	"strings"
)

func splitCatKey(raw string) (string, string, bool) {
	parts := strings.SplitN(trimStr(raw), "/", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	pid, vid := trimStr(parts[0]), trimStr(parts[1])
	if pid == "" || vid == "" {
		return "", "", false
	}
	return pid, vid, true
}

func normalizeCatKey(raw string) string {
	pid, vid, ok := splitCatKey(raw)
	if !ok {
		return ""
	}
	return CatKey(pid, vid)
}

func activeCatSlicesEqual(a, b []ActiveCatPlacement) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dedupeActiveCatPlacements(list []ActiveCatPlacement) []ActiveCatPlacement {
	if len(list) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(list))
	out := make([]ActiveCatPlacement, 0, len(list))
	primaryIdx := -1
	for _, raw := range list {
		pid, vid := trimStr(raw.PackID), trimStr(raw.VariantID)
		if pid == "" || vid == "" {
			continue
		}
		k := CatKey(pid, vid)
		if seen[k] {
			continue
		}
		seen[k] = true
		ax, ay := raw.AnchorX, raw.AnchorY
		if !isFiniteFloat(ax) || ax == 0 {
			ax = 0.90
		} else {
			ax = clampFloat(ax, 0.04, 0.96)
		}
		if !isFiniteFloat(ay) || ay == 0 {
			ay = 1.0
		} else {
			ay = clampFloat(ay, 0.05, 1.00)
		}
		if raw.Primary && primaryIdx < 0 {
			primaryIdx = len(out)
		}
		out = append(out, ActiveCatPlacement{
			PackID:    pid,
			VariantID: vid,
			Primary:   false,
			DisplayID: trimStr(raw.DisplayID),
			AnchorX:   ax,
			AnchorY:   ay,
		})
	}
	if len(out) == 0 {
		return nil
	}
	if primaryIdx < 0 {
		primaryIdx = 0
	}
	out[primaryIdx].Primary = true
	return out
}

func effectiveActiveCatPlacements(st PetSettings) []ActiveCatPlacement {
	if clean := dedupeActiveCatPlacements(st.ActiveCats); len(clean) > 0 {
		return clean
	}
	pid := trimStr(st.PackID)
	if pid == "" {
		return nil
	}
	vid := firstNonEmpty(trimStr(st.VariantID), pid)
	return []ActiveCatPlacement{
		{PackID: pid, VariantID: vid, Primary: true, AnchorX: 0.90, AnchorY: 1.0},
	}
}

func effectiveActiveCatPlacementsForSnapshot(snap AppStateSnapshot) []ActiveCatPlacement {
	st := snap.Settings
	if clean := dedupeActiveCatPlacements(st.ActiveCats); len(clean) > 0 {
		return clean
	}
	pid := trimStr(st.PackID)
	if pid == "" {
		return nil
	}
	vid := trimStr(st.VariantID)
	if vid == "" {
		for _, p := range snap.Packs {
			if p.ID == pid {
				vid = trimStr(p.DefaultVariant)
				if vid == "" && len(p.Variants) > 0 {
					vid = trimStr(p.Variants[0].ID)
				}
				break
			}
		}
	}
	vid = firstNonEmpty(vid, pid)
	return []ActiveCatPlacement{
		{PackID: pid, VariantID: vid, Primary: true, AnchorX: 0.90, AnchorY: 1.0},
	}
}

func ResolveCatNameByKey(snap AppStateSnapshot, catKey string) string {
	if pid, vid, ok := splitCatKey(catKey); ok {
		for _, p := range snap.Packs {
			if p.ID == pid {
				for _, v := range p.Variants {
					if v.ID == vid && trimStr(v.Name) != "" {
						return trimStr(v.Name)
					}
				}
			}
		}
	}
	return ResolveActiveCatName(snap)
}

func ToggleActiveCatPlacement(st PetSettings, packID, variantID string) (next []ActiveCatPlacement, wakeFromHidden bool, changed bool) {
	pid, vid := trimStr(packID), trimStr(variantID)
	base := effectiveActiveCatPlacements(st)
	if pid == "" || vid == "" {
		return base, false, false
	}
	targetKey := CatKey(pid, vid)
	foundIdx := -1
	for i, ac := range base {
		if CatKey(ac.PackID, ac.VariantID) == targetKey {
			foundIdx = i
			break
		}
	}
	if foundIdx >= 0 {
		if len(base) <= 1 {
			return base, false, false
		}
		kept := make([]ActiveCatPlacement, 0, len(base)-1)
		for i, ac := range base {
			if i != foundIdx {
				kept = append(kept, ac)
			}
		}
		return dedupeActiveCatPlacements(kept), false, true
	}
	out := make([]ActiveCatPlacement, 0, len(base)+1)
	out = append(out, base...)
	out = append(out, ActiveCatPlacement{
		PackID:    pid,
		VariantID: vid,
		Primary:   len(base) == 0,
		AnchorX:   0.90,
		AnchorY:   1.0,
	})
	return dedupeActiveCatPlacements(out), st.PetHidden, true
}

func SetPrimaryCatPlacement(st PetSettings, catKey string) ([]ActiveCatPlacement, bool) {
	pid, vid, ok := splitCatKey(catKey)
	base := effectiveActiveCatPlacements(st)
	if !ok {
		return base, false
	}
	var next []ActiveCatPlacement
	if len(base) == 0 {
		next = []ActiveCatPlacement{
			{PackID: pid, VariantID: vid, Primary: true, AnchorX: 0.90, AnchorY: 1.0},
		}
	} else {
		next = upsertPrimaryCatPlacement(base, pid, vid)
	}
	if activeCatSlicesEqual(base, next) && activeCatSlicesEqual(st.ActiveCats, next) {
		return next, false
	}
	return next, true
}

func RemoveActiveCatPlacement(st PetSettings, catKey string) ([]ActiveCatPlacement, bool) {
	pid, vid, ok := splitCatKey(catKey)
	base := effectiveActiveCatPlacements(st)
	if !ok || len(base) <= 1 {
		return base, false
	}
	targetKey := CatKey(pid, vid)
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
	if snap.Update != nil && snap.Update.HasUpdate && !snap.Update.Dismissed && trimStr(snap.Update.LatestVersion) != "" {
		items = append(items, TrayMenuItem{
			Title:  "发现新版本 v" + trimStr(snap.Update.LatestVersion) + "…",
			Action: "open_update",
		})
	}
	return append(items,
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "退出 MeowPet", Action: "quit"},
	)
}

func BuildTrayMenuItems(snap AppStateSnapshot) []TrayMenuItem {
	st := snap.Settings
	activeList := effectiveActiveCatPlacementsForSnapshot(snap)
	activeCount := len(activeList)
	onDeskMap := make(map[string]bool, activeCount)
	primaryKey := ""
	for _, ac := range activeList {
		k := CatKey(ac.PackID, ac.VariantID)
		onDeskMap[k] = true
		if ac.Primary && primaryKey == "" {
			primaryKey = k
		}
	}
	if primaryKey == "" && activeCount > 0 {
		primaryKey = CatKey(activeList[0].PackID, activeList[0].VariantID)
	}

	var catSub []TrayMenuItem
	for pi, p := range snap.Packs {
		if pi > 0 {
			catSub = append(catSub, TrayMenuItem{Sep: true})
		}
		grpTitle := firstNonEmpty(trimStr(p.SlotLabel), trimStr(p.Name), p.ID)
		catSub = append(catSub, TrayMenuItem{Title: grpTitle, Disabled: true})
		for _, v := range p.Variants {
			k := CatKey(p.ID, v.ID)
			onDesk := onDeskMap[k]
			title := v.Name
			if activeCount >= 2 && onDesk && k == primaryKey {
				title = v.Name + " · 主猫"
			}
			catSub = append(catSub, TrayMenuItem{
				Title:    title,
				Action:   "toggle_cat:" + p.ID + "/" + v.ID,
				Checked:  onDesk,
				Disabled: activeCount <= 1 && onDesk,
			})
		}
	}

	items := make([]TrayMenuItem, 0, 11)
	items = append(items,
		TrayMenuItem{Title: fmt.Sprintf("在场猫咪（%d 只）", activeCount), Submenu: catSub},
		TrayMenuItem{Title: "打开猫咪工坊…", Action: "open_workshop"},
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		TrayMenuItem{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		TrayMenuItem{Title: hideMenuTitle(st.PetHidden), Action: "toggle_hide"},
		TrayMenuItem{Title: "全部回到桌角", Action: "reset_pos"},
	)
	return appendDynamicMenuTail(items, snap)
}

func BuildCatContextMenuItems(snap AppStateSnapshot, targetKey string) []TrayMenuItem {
	st := snap.Settings
	activeList := effectiveActiveCatPlacementsForSnapshot(snap)
	activeCount := len(activeList)
	primaryKey := ""
	for _, ac := range activeList {
		if ac.Primary {
			primaryKey = CatKey(ac.PackID, ac.VariantID)
			break
		}
	}
	if primaryKey == "" && activeCount > 0 {
		primaryKey = CatKey(activeList[0].PackID, activeList[0].VariantID)
	}
	tk := normalizeCatKey(targetKey)
	if tk == "" {
		tk = primaryKey
	}

	items := make([]TrayMenuItem, 0, 14)
	items = append(items, TrayMenuItem{
		Title:    ResolveCatNameByKey(snap, tk),
		Disabled: true,
	})
	if activeCount > 1 && tk != "" && tk != primaryKey {
		items = append(items, TrayMenuItem{
			Title:  "设为伴读主猫",
			Action: "set_primary:" + tk,
		})
	}
	resetAction := "reset_cat"
	if tk != "" {
		resetAction = "reset_cat:" + tk
	}
	items = append(items, TrayMenuItem{
		Title:  "回到桌角",
		Action: resetAction,
	})
	if activeCount > 1 && tk != "" {
		items = append(items, TrayMenuItem{
			Title:  "下桌休息",
			Action: "remove_cat:" + tk,
		})
	}
	items = append(items,
		TrayMenuItem{Sep: true},
		TrayMenuItem{Title: "打开猫咪工坊…", Action: "open_workshop"},
		TrayMenuItem{Title: "自由走动", Action: "toggle_roam", Checked: st.Roam == "free"},
		TrayMenuItem{Title: "跳上窗口顶边", Action: "toggle_perch", Checked: st.PerchOnWindows},
		TrayMenuItem{Title: hideMenuTitle(st.PetHidden), Action: "toggle_hide"},
	)
	if activeCount > 1 {
		items = append(items, TrayMenuItem{
			Title:  "全部回到桌角",
			Action: "reset_pos",
		})
	}
	return appendDynamicMenuTail(items, snap)
}

func resolveMenuTargetKey(act, bareCmd, fallbackKey string) (string, bool) {
	if act == bareCmd {
		k := normalizeCatKey(fallbackKey)
		return k, k != ""
	}
	prefix := bareCmd + ":"
	if strings.HasPrefix(act, prefix) {
		k := normalizeCatKey(strings.TrimPrefix(act, prefix))
		if k == "" {
			k = normalizeCatKey(fallbackKey)
		}
		return k, k != ""
	}
	return "", false
}

func ApplyMenuSettingsAction(ctrl *AppController, act, fallbackTargetKey string) bool {
	if ctrl == nil {
		return false
	}
	st := ctrl.RenderState().Settings
	switch {
	case act == "toggle_hide":
		v := !st.PetHidden
		_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &v})
		return true
	case act == "toggle_lock":
		v := !st.ClickThroughLocked
		_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &v})
		return true
	case act == "unlock_click_through":
		unlock := false
		_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &unlock})
		return true
	case act == "toggle_perch":
		v := !st.PerchOnWindows
		_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PerchOnWindows: &v})
		return true
	case act == "toggle_roam":
		next := iff(st.Roam == "free", "off", "free")
		_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{Roam: &next})
		return true
	case strings.HasPrefix(act, "toggle_cat:"):
		if pid, vid, ok := splitCatKey(strings.TrimPrefix(act, "toggle_cat:")); ok {
			if next, wake, changed := ToggleActiveCatPlacement(st, pid, vid); changed {
				patch := PetSettingsPatch{ActiveCats: &next}
				if wake {
					show := false
					patch.PetHidden = &show
				}
				_, _ = ctrl.ApplySettingsPatch(patch)
			}
		}
		return true
	case strings.HasPrefix(act, "cat:"):
		if pid, vid, ok := splitCatKey(strings.TrimPrefix(act, "cat:")); ok {
			if next, wake, changed := ToggleActiveCatPlacement(st, pid, vid); changed {
				patch := PetSettingsPatch{ActiveCats: &next}
				if wake {
					show := false
					patch.PetHidden = &show
				}
				_, _ = ctrl.ApplySettingsPatch(patch)
			} else if st.PetHidden {
				show := false
				_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &show})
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
