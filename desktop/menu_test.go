package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
)

func buildMenuTestPacks(totalExtra int) []PetPack {
	customVars := make([]PetVariant, 0, maxInt(2, totalExtra))
	baseNames := []string{"雪球", "橘团", "奶酪", "煤球", "芝麻", "汤圆", "布丁", "年糕", "麻薯", "栗子", "豆花", "可可", "摩卡", "拿铁"}
	for i := 0; i < totalExtra; i++ {
		name := fmt.Sprintf("猫咪%d号", i+1)
		if i < len(baseNames) {
			name = baseNames[i]
		}
		customVars = append(customVars, PetVariant{
			ID:   fmt.Sprintf("cat-%02d", i+1),
			Name: name,
		})
	}
	return []PetPack{
		{
			ID:             "dahei",
			Name:           "大黑模板",
			SlotLabel:      "内置同伴",
			DefaultVariant: "dahei",
			Variants:       []PetVariant{{ID: "dahei", Name: "大黑"}},
		},
		{
			ID:             "my-cats",
			Name:           "我的猫咪",
			SlotLabel:      "我的猫窝",
			DefaultVariant: "cat-01",
			Variants:       customVars,
		},
	}
}

func findMenuItemByAction(items []TrayMenuItem, action string) (TrayMenuItem, int) {
	for i, it := range items {
		if it.Action == action {
			return it, i
		}
	}
	return TrayMenuItem{}, -1
}

func countPrimaryPlacements(list []ActiveCatPlacement) (int, string) {
	cnt := 0
	key := ""
	for _, ac := range list {
		if ac.Primary {
			cnt++
			key = CatKey(ac.PackID, ac.VariantID)
		}
	}
	return cnt, key
}

func TestTrayMenuSingleCatAntiZeroAndDynamicItems(t *testing.T) {
	packs := buildMenuTestPacks(3)
	st := DefaultSettings()
	// Duplicate entry must deduplicate to 1 active cat.
	st.ActiveCats = []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, AnchorX: 0.90, AnchorY: 1.0},
		{PackID: "dahei", VariantID: "dahei", Primary: false, AnchorX: 0.50, AnchorY: 1.0},
	}
	snap := AppStateSnapshot{Settings: st, Packs: packs}
	items := BuildTrayMenuItems(snap)

	if len(items) != 9 {
		t.Fatalf("expected 9 normal tray items, got %d: %+v", len(items), items)
	}
	if items[0].Title != "在场猫咪（1 只）" {
		t.Fatalf("expected index 0 title 在场猫咪（1 只）, got %q", items[0].Title)
	}
	if items[1].Title != "打开猫咪工坊…" || items[1].Action != "open_workshop" ||
		!items[2].Sep ||
		items[3].Title != "自由走动" || items[3].Action != "toggle_roam" || !items[3].Checked ||
		items[4].Title != "跳上窗口顶边" || items[4].Action != "toggle_perch" || !items[4].Checked ||
		items[5].Title != "隐藏桌面猫咪" || items[5].Action != "toggle_hide" ||
		items[6].Title != "全部回到桌角" || items[6].Action != "reset_pos" ||
		!items[7].Sep ||
		items[8].Title != "退出 MeowPet" || items[8].Action != "quit" {
		t.Fatalf("unexpected top-level tray items: %+v", items)
	}

	sub := items[0].Submenu
	checkedDisabled := 0
	uncheckedEnabled := 0
	for _, si := range sub {
		if si.Sep || (si.Disabled && si.Action == "") {
			continue
		}
		if strings.Contains(si.Title, "主猫") {
			t.Fatalf("single active cat must not show · 主猫 suffix: %+v", si)
		}
		if si.Action == "toggle_cat:dahei/dahei" {
			if !si.Checked || !si.Disabled || si.Title != "大黑" {
				t.Fatalf("sole active cat must be Checked && Disabled with clean name, got %+v", si)
			}
			checkedDisabled++
		} else {
			if si.Checked || si.Disabled || !strings.HasPrefix(si.Action, "toggle_cat:") {
				t.Fatalf("inactive cat must be !Checked && !Disabled with toggle_cat action, got %+v", si)
			}
			uncheckedEnabled++
		}
	}
	if checkedDisabled != 1 || uncheckedEnabled != 3 {
		t.Fatalf("unexpected submenu cat counts: active=%d inactive=%d", checkedDisabled, uncheckedEnabled)
	}

	// Legacy fallback when ActiveCats is empty and PackID is set.
	legacySnap := AppStateSnapshot{
		Settings: PetSettings{PackID: "my-cats", VariantID: "cat-01", Roam: "off"},
		Packs:    packs,
	}
	legacyItems := BuildTrayMenuItems(legacySnap)
	if legacyItems[0].Title != "在场猫咪（1 只）" || legacyItems[3].Checked {
		t.Fatalf("expected legacy fallback 1 cat & roam unchecked, got %+v", legacyItems)
	}

	// Hidden label + ClickThroughLocked (10 items) + Update available (10 items).
	lockedSnap := snap
	lockedSnap.Settings = snap.Settings.Clone()
	lockedSnap.Settings.PetHidden = true
	lockedSnap.Settings.ClickThroughLocked = true
	lockedItems := BuildTrayMenuItems(lockedSnap)
	if len(lockedItems) != 10 || lockedItems[5].Title != "显示桌面猫咪" ||
		lockedItems[6].Action != "reset_pos" ||
		lockedItems[7].Action != "unlock_click_through" || lockedItems[7].Title != "解除鼠标穿透锁定" {
		t.Fatalf("unexpected locked tray items: %+v", lockedItems)
	}

	updSnap := snap
	updSnap.Update = &UpdateInfo{HasUpdate: true, LatestVersion: "3.1.0", Dismissed: false}
	updItems := BuildTrayMenuItems(updSnap)
	if len(updItems) != 10 || updItems[7].Action != "open_update" || updItems[7].Title != "发现新版本 v3.1.0…" {
		t.Fatalf("unexpected update tray items: %+v", updItems)
	}
}

func TestTrayMenuMultiCatAndBeyondEightNoHardCap(t *testing.T) {
	packs := buildMenuTestPacks(14)
	allKeys := []struct{ pid, vid, name string }{{"dahei", "dahei", "大黑"}}
	for _, v := range packs[1].Variants {
		allKeys = append(allKeys, struct{ pid, vid, name string }{"my-cats", v.ID, v.Name})
	}

	for _, activeN := range []int{3, 9, 12} {
		st := DefaultSettings()
		st.ActiveCats = make([]ActiveCatPlacement, 0, activeN)
		wantPrimaryKey := CatKey(allKeys[1].pid, allKeys[1].vid)
		wantPrimaryName := allKeys[1].name
		for i := 0; i < activeN; i++ {
			st.ActiveCats = append(st.ActiveCats, ActiveCatPlacement{
				PackID:    allKeys[i].pid,
				VariantID: allKeys[i].vid,
				Primary:   i == 1,
				AnchorX:   0.85,
				AnchorY:   1.0,
			})
		}
		snap := AppStateSnapshot{Settings: st, Packs: packs}
		items := BuildTrayMenuItems(snap)
		wantHeader := fmt.Sprintf("在场猫咪（%d 只）", activeN)
		if items[0].Title != wantHeader {
			t.Fatalf("N=%d: expected header %q, got %q", activeN, wantHeader, items[0].Title)
		}

		checkedCnt, uncheckedCnt, primaryTagCnt := 0, 0, 0
		for _, si := range items[0].Submenu {
			if si.Sep || (si.Disabled && si.Action == "") {
				continue
			}
			if si.Disabled {
				t.Fatalf("N=%d: no cat item may be disabled when activeCount >= 2, got %+v", activeN, si)
			}
			key := strings.TrimPrefix(si.Action, "toggle_cat:")
			if si.Checked {
				checkedCnt++
				if key == wantPrimaryKey {
					if si.Title != wantPrimaryName+" · 主猫" {
						t.Fatalf("N=%d: expected primary title %q, got %q", activeN, wantPrimaryName+" · 主猫", si.Title)
					}
					primaryTagCnt++
				} else if strings.Contains(si.Title, " · 主猫") {
					t.Fatalf("N=%d: non-primary cat must not carry primary suffix: %+v", activeN, si)
				}
			} else {
				uncheckedCnt++
				if strings.Contains(si.Title, " · 主猫") {
					t.Fatalf("N=%d: inactive cat must not carry primary suffix: %+v", activeN, si)
				}
			}
		}
		if checkedCnt != activeN || uncheckedCnt != len(allKeys)-activeN || primaryTagCnt != 1 {
			t.Fatalf("N=%d: counts mismatch checked=%d unchecked=%d primaryTag=%d", activeN, checkedCnt, uncheckedCnt, primaryTagCnt)
		}
	}
}

func TestPlacementHelpersUnlimitedTogglePrimaryTransferAndHiddenWake(t *testing.T) {
	// Starting from empty slice & empty PackID sets first toggled cat as Primary=true.
	emptySt := PetSettings{PetHidden: true}
	next0, wake0, ok0 := ToggleActiveCatPlacement(emptySt, "my-cats", "cat-01")
	if !ok0 || !wake0 || len(next0) != 1 || !next0[0].Primary {
		t.Fatalf("expected first cat on empty settings to set Primary=true and wake=true, got next=%+v wake=%v ok=%v", next0, wake0, ok0)
	}

	// Single cat on desk cannot be removed by toggle or RemoveActiveCatPlacement.
	st := DefaultSettings()
	if afterRefuse, wakeRefuse, changedRefuse := ToggleActiveCatPlacement(st, "dahei", "dahei"); changedRefuse || wakeRefuse || len(afterRefuse) != 1 {
		t.Fatalf("expected sole cat toggle-off to be blocked, got len=%d wake=%v changed=%v", len(afterRefuse), wakeRefuse, changedRefuse)
	}
	if afterRem, changedRem := RemoveActiveCatPlacement(st, "dahei/dahei"); changedRem || len(afterRem) != 1 {
		t.Fatalf("expected sole cat RemoveActiveCatPlacement to be blocked, got len=%d changed=%v", len(afterRem), changedRem)
	}

	// Incrementally toggle up to 12 active cats without truncation at 6 or 8.
	for i := 1; i <= 11; i++ {
		st.PetHidden = (i == 5)
		vid := fmt.Sprintf("cat-%02d", i)
		next, wake, changed := ToggleActiveCatPlacement(st, "my-cats", vid)
		if !changed || len(next) != i+1 {
			t.Fatalf("step %d: expected %d active cats without cap truncation, got len=%d changed=%v", i, i+1, len(next), changed)
		}
		if (i == 5 && !wake) || (i != 5 && wake) {
			t.Fatalf("step %d: unexpected wakeFromHidden=%v (PetHidden=%v)", i, wake, st.PetHidden)
		}
		pCnt, pKey := countPrimaryPlacements(next)
		if pCnt != 1 || pKey != "dahei/dahei" {
			t.Fatalf("step %d: expected unique primary dahei/dahei, got count=%d key=%q", i, pCnt, pKey)
		}
		st.ActiveCats = next
		st.PetHidden = false
	}
	if len(st.ActiveCats) != 12 {
		t.Fatalf("expected 12 active cats, got %d", len(st.ActiveCats))
	}

	// Switch primary to cat-07 and verify uniqueness invariant.
	swapped, changedPrim := SetPrimaryCatPlacement(st, "my-cats/cat-07")
	if !changedPrim || len(swapped) != 12 {
		t.Fatalf("expected SetPrimaryCatPlacement to succeed keeping 12 cats, got len=%d changed=%v", len(swapped), changedPrim)
	}
	if pCnt, pKey := countPrimaryPlacements(swapped); pCnt != 1 || pKey != "my-cats/cat-07" {
		t.Fatalf("expected unique primary my-cats/cat-07, got count=%d key=%q", pCnt, pKey)
	}
	st.ActiveCats = swapped
	if _, dupChange := SetPrimaryCatPlacement(st, "my-cats/cat-07"); dupChange {
		t.Fatal("setting already-primary cat should return changed=false")
	}

	// Removing current primary (via Toggle or Remove) automatically promotes remaining [0] to primary.
	st.PetHidden = true
	afterToggleRem, wakeOnRem, changedOnRem := ToggleActiveCatPlacement(st, "my-cats", "cat-07")
	if !changedOnRem || wakeOnRem || len(afterToggleRem) != 11 {
		t.Fatalf("expected removing primary cat-07 to return len=11 wake=false changed=true, got len=%d wake=%v changed=%v",
			len(afterToggleRem), wakeOnRem, changedOnRem)
	}
	if pCnt, pKey := countPrimaryPlacements(afterToggleRem); pCnt != 1 || pKey != "dahei/dahei" {
		t.Fatalf("expected remaining first cat dahei/dahei promoted to primary, got count=%d key=%q", pCnt, pKey)
	}
	st.ActiveCats = afterToggleRem

	afterExplicitRem, okRem := RemoveActiveCatPlacement(st, "dahei/dahei")
	if !okRem || len(afterExplicitRem) != 10 {
		t.Fatalf("expected RemoveActiveCatPlacement on primary dahei/dahei to succeed, got len=%d ok=%v", len(afterExplicitRem), okRem)
	}
	if pCnt, pKey := countPrimaryPlacements(afterExplicitRem); pCnt != 1 || pKey != "my-cats/cat-01" {
		t.Fatalf("expected my-cats/cat-01 promoted to primary, got count=%d key=%q", pCnt, pKey)
	}
}

func TestBuildCatContextMenuItemsDifferentiation(t *testing.T) {
	packs := buildMenuTestPacks(3)
	stSingle := DefaultSettings()
	snapSingle := AppStateSnapshot{Settings: stSingle, Packs: packs}

	// 1) Single-cat right-click menu: no set_primary, no remove_cat, no duplicate reset_pos.
	singleMenu := BuildCatContextMenuItems(snapSingle, "dahei/dahei")
	if singleMenu[0].Title != "大黑" || !singleMenu[0].Disabled {
		t.Fatalf("expected disabled cat name header 大黑, got %+v", singleMenu[0])
	}
	if singleMenu[1].Title != "回到桌角" || singleMenu[1].Action != "reset_cat:dahei/dahei" {
		t.Fatalf("expected clean single-cat reset item at index 1, got %+v", singleMenu[1])
	}
	if !singleMenu[2].Sep {
		t.Fatalf("expected separator after single-cat actions, got %+v", singleMenu[2])
	}
	for _, forbidden := range []string{"set_primary:dahei/dahei", "remove_cat:dahei/dahei", "reset_pos"} {
		if _, idx := findMenuItemByAction(singleMenu, forbidden); idx >= 0 {
			t.Fatalf("single-cat context menu must omit %q, got %+v", forbidden, singleMenu)
		}
	}

	// Unknown targetKey falls back cleanly to ResolveActiveCatName.
	if gotName := ResolveCatNameByKey(snapSingle, "missing/unknown"); gotName != "大黑" {
		t.Fatalf("expected ResolveCatNameByKey fallback to 大黑, got %q", gotName)
	}

	// 2) Multi-cat right-click on PRIMARY cat: no set_primary, has remove_cat & reset_pos.
	stMulti := DefaultSettings()
	stMulti.ActiveCats = []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, AnchorX: 0.90, AnchorY: 1.0},
		{PackID: "my-cats", VariantID: "cat-01", Primary: false, AnchorX: 0.72, AnchorY: 1.0},
		{PackID: "my-cats", VariantID: "cat-02", Primary: false, AnchorX: 0.54, AnchorY: 1.0},
	}
	snapMulti := AppStateSnapshot{
		Settings: stMulti,
		Packs:    packs,
		Update:   &UpdateInfo{HasUpdate: true, LatestVersion: "3.2.0"},
	}
	snapMulti.Settings.ClickThroughLocked = true

	primMenu := BuildCatContextMenuItems(snapMulti, "dahei/dahei")
	if primMenu[0].Title != "大黑" || !primMenu[0].Disabled {
		t.Fatalf("expected plain disabled cat name 大黑 on primary context menu, got %+v", primMenu[0])
	}
	if _, idx := findMenuItemByAction(primMenu, "set_primary:dahei/dahei"); idx >= 0 {
		t.Fatalf("primary cat context menu must omit 设为伴读主猫, got %+v", primMenu)
	}
	if it, idx := findMenuItemByAction(primMenu, "reset_cat:dahei/dahei"); idx < 0 || it.Title != "回到桌角" {
		t.Fatalf("missing 回到桌角 on primary context menu: %+v", primMenu)
	}
	if it, idx := findMenuItemByAction(primMenu, "remove_cat:dahei/dahei"); idx < 0 || it.Title != "下桌休息" {
		t.Fatalf("missing 下桌休息 on multi-cat primary context menu: %+v", primMenu)
	}
	if it, idx := findMenuItemByAction(primMenu, "reset_pos"); idx < 0 || it.Title != "全部回到桌角" {
		t.Fatalf("missing 全部回到桌角 on multi-cat primary context menu: %+v", primMenu)
	}
	if _, idx := findMenuItemByAction(primMenu, "unlock_click_through"); idx < 0 {
		t.Fatalf("missing unlock_click_through when locked: %+v", primMenu)
	}
	if _, idx := findMenuItemByAction(primMenu, "open_update"); idx < 0 {
		t.Fatalf("missing open_update when update available: %+v", primMenu)
	}

	// 3) Multi-cat right-click on NON-PRIMARY cat: includes 设为伴读主猫, 回到桌角, 下桌休息, 全部回到桌角.
	secMenu := BuildCatContextMenuItems(snapMulti, "my-cats/cat-02")
	if secMenu[0].Title != "橘团" || !secMenu[0].Disabled ||
		secMenu[1].Title != "设为伴读主猫" || secMenu[1].Action != "set_primary:my-cats/cat-02" ||
		secMenu[2].Title != "回到桌角" || secMenu[2].Action != "reset_cat:my-cats/cat-02" ||
		secMenu[3].Title != "下桌休息" || secMenu[3].Action != "remove_cat:my-cats/cat-02" ||
		!secMenu[4].Sep {
		t.Fatalf("unexpected non-primary context menu head: %+v", secMenu[:5])
	}
}

func TestAppControllerMenuActionsEndToEndInvariants(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")

	ctrl := NewAppController(17987, true)
	defer ctrl.QuitApplication()

	cellURL := encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 136, 0, color.NRGBA{220, 140, 70, 255}))
	var importedKeys []string
	for _, name := range []string{"雪球", "橘团"} {
		p, v, err := ctrl.Store().ImportSingleCat(ImportSingleCatRequest{
			PackID:      "my-cats",
			PackName:    "我的猫咪",
			Name:        name,
			ImageBase64: cellURL,
		})
		if err != nil {
			t.Fatalf("ImportSingleCat(%s) failed: %v", name, err)
		}
		importedKeys = append(importedKeys, CatKey(p.ID, v.ID))
	}
	ctrl.ReloadPacksFromDisk()

	// Hide desktop cats, then toggle on雪球 from tray action -> must wake all & reach 2 active cats.
	if !ApplyMenuSettingsAction(ctrl, "toggle_hide", "") || !ctrl.StateSnapshot().Settings.PetHidden {
		t.Fatal("expected toggle_hide to hide desktop cats")
	}
	if !ApplyMenuSettingsAction(ctrl, "toggle_cat:"+importedKeys[0], "") {
		t.Fatal("expected toggle_cat action to be handled")
	}
	snap1 := ctrl.StateSnapshot()
	if snap1.Settings.PetHidden || len(snap1.Settings.ActiveCats) != 2 {
		t.Fatalf("expected hidden toggle-on to wake fleet with 2 active cats, got hidden=%v cats=%+v",
			snap1.Settings.PetHidden, snap1.Settings.ActiveCats)
	}

	// Toggle on橘团 -> 3 active cats, then switch primary via single-cat right-click action.
	ApplyMenuSettingsAction(ctrl, "toggle_cat:"+importedKeys[1], "")
	ApplyMenuSettingsAction(ctrl, "set_primary:"+importedKeys[1], "")
	snap2 := ctrl.StateSnapshot()
	pCnt, pKey := countPrimaryPlacements(snap2.Settings.ActiveCats)
	if len(snap2.Settings.ActiveCats) != 3 || pCnt != 1 || pKey != importedKeys[1] ||
		CatKey(snap2.Settings.PackID, snap2.Settings.VariantID) != importedKeys[1] ||
		ResolveActiveCatName(snap2) != "橘团" {
		t.Fatalf("primary sync invariant broken after set_primary: pack=%s/%s active=%+v",
			snap2.Settings.PackID, snap2.Settings.VariantID, snap2.Settings.ActiveCats)
	}

	// Remove primary cat via bare remove_cat fallback -> remaining [0] (dahei/dahei) becomes primary.
	ApplyMenuSettingsAction(ctrl, "remove_cat", importedKeys[1])
	ApplyMenuSettingsAction(ctrl, "remove_cat:"+importedKeys[0], "")
	// Attempt to remove sole remaining cat -> blocked at 1 active cat.
	ApplyMenuSettingsAction(ctrl, "remove_cat:dahei/dahei", "")
	snapFinal := ctrl.StateSnapshot()
	if len(snapFinal.Settings.ActiveCats) != 1 ||
		CatKey(snapFinal.Settings.PackID, snapFinal.Settings.VariantID) != "dahei/dahei" ||
		!snapFinal.Settings.ActiveCats[0].Primary {
		t.Fatalf("anti-zero & primary fallback invariant broken: %+v", snapFinal.Settings)
	}
}
