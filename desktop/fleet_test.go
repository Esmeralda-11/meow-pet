package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestCatCellPNG(x0, x1 int) (*image.NRGBA, []byte) {
	cell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	for y := 44; y < 192; y++ {
		for x := x0; x < x1; x++ {
			cell.SetNRGBA(x, y, color.NRGBA{58, 72, 62, 255})
		}
	}
	raw, _ := encodePNGBytes(cell)
	return cell, raw
}

func makeTestFleetAtlas(id string, x0, x1 int) *SpriteAtlas {
	cell, _ := makeTestCatCellPNG(x0, x1)
	raw, _ := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": cell}))
	return NewSpriteAtlas(PetVariant{
		ID: id, Name: id, Layout: "codex-v2-8x11",
		Cols: 8, Rows: 11, FrameWidth: StandardCellW, FrameHeight: StandardCellH,
	}, raw)
}

func makeFleetPlacements(n, primaryIdx int) []ActiveCatPlacement {
	out := make([]ActiveCatPlacement, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, ActiveCatPlacement{
			PackID: "fleet-pack", VariantID: fmt.Sprintf("cat-%02d", i),
			Primary: i == primaryIdx, AnchorX: 0.90, AnchorY: 1.0,
		})
	}
	return out
}

func TestCatFleetScalingCornersAndZeroHzConvergence(t *testing.T) {
	atlas := makeTestFleetAtlas("shared", 52, 140)
	disp := []DisplayRect{{ID: "main", Left: 0, Top: 0, Right: 1080, Bottom: 820, Primary: true}}

	for _, n := range []int{1, 6, 9, 15, 35} {
		fleet := NewCatFleet()
		pls := makeFleetPlacements(n, n/2)
		if n > 1 {
			pls = append(pls, pls[0])
		}
		fleet.Reconcile(pls, disp, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
		if len(fleet.Members) != n || fleet.ShouldSoftWarn() != (n > SoftWarnActiveCats) {
			t.Fatalf("N=%d members=%d softWarn=%v", n, len(fleet.Members), fleet.ShouldSoftWarn())
		}
		if pm, want := fleet.PrimaryMember(), fmt.Sprintf("fleet-pack/cat-%02d", n/2); pm == nil || pm.Key != want {
			t.Fatalf("N=%d primary key mismatch: got %+v want %s", n, pm, want)
		}

		keptActor := fleet.Members[0].Actor
		keptActor.State = StateNapping
		fleet.Reconcile(makeFleetPlacements(n, 0), disp, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
		if fleet.Members[0].Actor != keptActor || fleet.Members[0].Actor.State != StateNapping || fleet.PrimaryMember().Key != "fleet-pack/cat-00" {
			t.Fatalf("N=%d reconcile must preserve actor instance/state and transfer unique Primary", n)
		}

		fleet.ResetAllToCorners(disp)
		prim := fleet.PrimaryMember()
		for i, m := range fleet.Members {
			w, _ := m.Actor.DisplaySize()
			lo, hi := disp[0].Left+w*0.5+14.0, disp[0].Right-w*0.5-14.0
			if m.Actor.X < lo-1e-6 || m.Actor.X > hi+1e-6 || (m != prim && m.Actor.X > prim.Actor.X+1e-6) {
				t.Fatalf("N=%d cat %d invalid corner X=%.2f bounds=[%.2f, %.2f] prim=%.2f", n, i, m.Actor.X, lo, hi, prim.Actor.X)
			}
			for j := i + 1; j < len(fleet.Members); j++ {
				if math.Abs(m.Actor.X-fleet.Members[j].Actor.X) < 0.5 {
					t.Fatalf("N=%d cats %d and %d overlapped at X=%.2f", n, i, j, m.Actor.X)
				}
			}
		}

		for _, m := range fleet.Members {
			m.Actor.X, m.Actor.Y, m.Actor.State, m.Actor.LastInteractAt, m.LastCuddleAt = 540.0, m.Actor.FloorY, StateResting, -100, -100
		}
		if n >= 2 {
			fleet.Members[0].Actor.State = StateNapping
		}
		converged := false
		for step := 0; step < 260; step++ {
			for _, m := range fleet.Members {
				m.Actor.dirtyFlag = false
			}
			fleet.ApplySteadyAntiOverlap(100.0 + float64(step)*0.05)
			anyDirty := false
			for _, m := range fleet.Members {
				anyDirty = anyDirty || m.Actor.IsVisuallyDirty()
			}
			if !anyDirty {
				converged = true
				break
			}
		}
		if !converged {
			t.Fatalf("N=%d ApplySteadyAntiOverlap failed to converge into 1.5pt deadzone (0Hz sleep)", n)
		}
	}

	cuddleFleet := NewCatFleet()
	cuddleFleet.Reconcile(makeFleetPlacements(2, 0), disp, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
	a0, a1 := cuddleFleet.Members[0], cuddleFleet.Members[1]
	a0.Actor.X, a1.Actor.X, a0.Actor.State, a1.Actor.State = 500, 504, StateNapping, StateResting
	cuddleFleet.RecordCuddle(a0.Key, a1.Key, 50.0)
	cuddleFleet.ApplySteadyAntiOverlap(60.0)
	if a0.Actor.X != 500 || a1.Actor.X != 504 {
		t.Fatalf("15s cuddle cooldown must suppress anti-overlap push, got %.2f / %.2f", a0.Actor.X, a1.Actor.X)
	}
	cuddleFleet.ApplySteadyAntiOverlap(70.0)
	if dSleep, dAwake := math.Abs(a0.Actor.X-500), math.Abs(a1.Actor.X-504); dSleep <= 0 || dAwake <= dSleep*3.0 {
		t.Fatalf("expected sleeping cat weight 0.15 << awake cat 1.0, got dSleep=%.3f dAwake=%.3f", dSleep, dAwake)
	}
}

func TestNegativeSecondaryDisplayUnplugPerchAndDebouncedSave(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	atlas := makeTestFleetAtlas("multi-disp", 52, 140)

	primary := DisplayRect{ID: "disp-main", Left: 0, Top: 0, Right: 1440, Bottom: 900, Primary: true}
	negLeft := DisplayRect{ID: "disp-neg", Left: -1920, Top: -120, Right: 0, Bottom: 960, Primary: false}
	pls := []ActiveCatPlacement{
		{PackID: "p", VariantID: "c1", Primary: false, DisplayID: "disp-neg", AnchorX: 0.25, AnchorY: 1.0},
		{PackID: "p", VariantID: "c2", Primary: true, DisplayID: "disp-main", AnchorX: 0.85, AnchorY: 1.0},
		{PackID: "p", VariantID: "c3", Primary: false, DisplayID: "disp-main", AnchorX: 0.60, AnchorY: 1.0},
		{PackID: "p", VariantID: "c4", Primary: false, DisplayID: "disp-main", AnchorX: 0.40, AnchorY: 1.0},
	}

	fleet := NewCatFleet()
	fleet.Reconcile(pls, []DisplayRect{primary, negLeft}, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
	mNeg := fleet.Member("p/c1")
	if mNeg == nil || mNeg.SoftFallbackToPrimary || mNeg.Actor.X >= 0 || mNeg.Actor.X < -1920 {
		t.Fatalf("expected p/c1 positioned on negative-coordinate secondary display, got %+v X=%.2f", mNeg, mNeg.Actor.X)
	}
	savedNegX := mNeg.Actor.X

	fleet.Reconcile(pls, []DisplayRect{primary}, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
	if !mNeg.SoftFallbackToPrimary || mNeg.EffectiveDisplayID != "disp-main" || mNeg.Actor.X < 0 || mNeg.Actor.X > 1440 {
		t.Fatalf("unplugged secondary monitor must soft-fallback to primary screen: %+v X=%.2f", mNeg, mNeg.Actor.X)
	}
	if mNeg.Placement.DisplayID != "disp-neg" || math.Abs(mNeg.Placement.AnchorX-0.25) > 1e-6 {
		t.Fatalf("soft fallback must never overwrite persisted DisplayID/AnchorX: %+v", mNeg.Placement)
	}

	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if _, ok := fleet.FlushDuePlacements(t0.Add(10 * time.Second)); ok {
		t.Fatal("daily roaming without MarkAnchorDirty must never flush placements")
	}
	fleet.MarkAnchorDirty(t0)
	if _, ok := fleet.FlushDuePlacements(t0.Add(1500 * time.Millisecond)); ok {
		t.Fatal("FlushDuePlacements must wait full 2s debounce")
	}
	flushed, ok := fleet.FlushDuePlacements(t0.Add(2100 * time.Millisecond))
	if !ok || len(flushed) != 4 || flushed[0].DisplayID != "disp-neg" || math.Abs(flushed[0].AnchorX-0.25) > 1e-6 {
		t.Fatalf("flushed placements during unplug must preserve original secondary display anchor: %+v", flushed)
	}

	fleet.Reconcile(flushed, []DisplayRect{primary, negLeft}, 1.0, func(_, _ string) *SpriteAtlas { return atlas })
	if mNeg.SoftFallbackToPrimary || mNeg.EffectiveDisplayID != "disp-neg" || math.Abs(mNeg.Actor.X-savedNegX) > 1.0 {
		t.Fatalf("replugging secondary monitor must auto-restore original display & X=%.2f, got %.2f", savedNegX, mNeg.Actor.X)
	}

	mManual := fleet.Member("p/c4")
	mManual.Actor.OnWindowPerch = true
	fleet.MarkManualPerch("p/c4", true)
	fleet.DistributeWindowPerch(map[string]ActiveWindowTopBar{"disp-main": {Valid: true, Left: 160, Right: 1200, TopY: 260}}, true)
	if !mManual.Actor.PerchAllowed || !fleet.Member("p/c2").Actor.PerchAllowed {
		t.Fatal("manual perch cat must not be evicted and Primary cat must get priority auto-perch")
	}
	if !fleet.Member("p/c3").Actor.PerchAllowed {
		t.Fatal("expected second auto-perch slot granted up to MaxAutoPerchCats=2")
	}

	ctrl := NewAppController(17992, true)
	defer ctrl.QuitApplication()
	sseCh := make(chan string, 8)
	ctrl.bridge.sseMu.Lock()
	ctrl.bridge.sseClients[sseCh] = struct{}{}
	ctrl.bridge.sseMu.Unlock()
	if err := ctrl.SavePlacementsSilently([]ActiveCatPlacement{{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "disp-neg", AnchorX: 0.33, AnchorY: 0.88}}); err != nil {
		t.Fatalf("SavePlacementsSilently failed: %v", err)
	}
	if len(sseCh) != 0 {
		t.Fatalf("SavePlacementsSilently must not emit workshop SSE, got %d messages", len(sseCh))
	}
	if reloaded := ctrl.Store().LoadSettings(); len(reloaded.ActiveCats) != 1 || reloaded.ActiveCats[0].DisplayID != "disp-neg" || math.Abs(reloaded.ActiveCats[0].AnchorX-0.33) > 1e-6 {
		t.Fatalf("SavePlacementsSilently did not persist updated anchor to disk: %+v", reloaded.ActiveCats)
	}
}

func TestAtlasCacheSingleflightPinnedStandbyAnd1BitHitMask(t *testing.T) {
	cache := NewAtlasCache()
	var decodeCount int32
	gate := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*SpriteAtlas, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = cache.Load("pack-sf", "cat-sf", func() *SpriteAtlas {
				atomic.AddInt32(&decodeCount, 1)
				<-gate
				return makeTestFleetAtlas("sf", 52, 140)
			})
		}(i)
	}
	time.Sleep(15 * time.Millisecond)
	close(gate)
	wg.Wait()
	if got := atomic.LoadInt32(&decodeCount); got != 1 {
		t.Fatalf("singleflight Load decoded %d times, want strictly 1", got)
	}
	for i := 1; i < len(results); i++ {
		if results[i] == nil || results[i] != results[0] {
			t.Fatal("concurrent callers did not receive identical *SpriteAtlas")
		}
	}

	_, quickCellPNG := makeTestCatCellPNG(52, 140)
	makeQuickAtlas := func(id string) *SpriteAtlas {
		return NewSpriteAtlas(PetVariant{ID: id, Name: id, Layout: "single-image", Cols: 1, Rows: 1, FrameWidth: StandardCellW, FrameHeight: StandardCellH}, quickCellPNG)
	}
	pinnedKeys, pinnedIDs, standbyIDs := make([]string, 0, 22), make([]uint64, 0, 22), make([]uint64, 0, 5)
	for i := 0; i < 22; i++ {
		pinnedKeys = append(pinnedKeys, fmt.Sprintf("pack-pin/pin-%02d", i))
	}
	cache.SetPinned(pinnedKeys)
	for i := 0; i < 22; i++ {
		vid := fmt.Sprintf("pin-%02d", i)
		pinnedIDs = append(pinnedIDs, cache.Load("pack-pin", vid, func() *SpriteAtlas { return makeQuickAtlas(vid) }).AtlasID)
	}
	for i := 0; i < 5; i++ {
		vid := fmt.Sprintf("sb-%02d", i)
		standbyIDs = append(standbyIDs, cache.Load("pack-sb", vid, func() *SpriteAtlas { return makeQuickAtlas(vid) }).AtlasID)
	}
	ids := cache.CachedIDs()
	for _, id := range pinnedIDs {
		if !ids[id] {
			t.Fatalf("pinned active cat atlas %d was erroneously evicted", id)
		}
	}
	keptStandby := 0
	for _, id := range standbyIDs {
		if ids[id] {
			keptStandby++
		}
	}
	if keptStandby != MaxStandbyAtlases || !ids[standbyIDs[3]] || !ids[standbyIDs[4]] {
		t.Fatalf("expected strictly %d most-recent standby atlases kept, got %d", MaxStandbyAtlases, keptStandby)
	}

	cache.InvalidateKey("pack-pin", "pin-00")
	cache.InvalidatePack("pack-sb")
	if after := cache.CachedIDs(); after[pinnedIDs[0]] || after[standbyIDs[3]] || after[standbyIDs[4]] {
		t.Fatal("InvalidateKey / InvalidatePack failed to drop target cache entries")
	}

	hitAtlas := makeTestFleetAtlas("asym", 24, 72)
	for sz := 90; sz < 96; sz++ {
		_ = hitAtlas.ScaledFrame(0, 0, false, sz, sz, 0)
	}
	hitAtlas.TrimFrameCache(2)
	if len(hitAtlas.frameCache) != 2 {
		t.Fatalf("TrimFrameCache(2) expected 2 cached frames, got %d", len(hitAtlas.frameCache))
	}

	pose := PetPose{Row: 0, Col: 0, DrawLeft: 100, DrawTop: 200, DrawW: 192, DrawH: 208}
	if !hitAtlas.HitTestPoseOpaque(pose, 148, 300) || hitAtlas.HitTestPoseOpaque(pose, 252, 300) {
		t.Fatal("pre-release sheet hit test mismatch")
	}
	hitAtlas.ReleaseSheetAfterGPUUpload()
	if hitAtlas.sheet != nil || hitAtlas.frameCache != nil || len(hitAtlas.hitMask) != (1536*2288+7)/8 {
		t.Fatalf("ReleaseSheetAfterGPUUpload failed: sheet=%v maskLen=%d", hitAtlas.sheet != nil, len(hitAtlas.hitMask))
	}
	poseMirror := PetPose{Row: 0, Col: 0, DrawLeft: 100, DrawTop: 200, DrawW: 192, DrawH: 208, Mirrored: true}
	if !hitAtlas.HitTestPoseOpaque(pose, 148, 300) || hitAtlas.HitTestPoseOpaque(pose, 252, 300) ||
		hitAtlas.HitTestPoseOpaque(poseMirror, 148, 300) || !hitAtlas.HitTestPoseOpaque(poseMirror, 252, 300) {
		t.Fatal("1-bit hitMask normal/mirrored hit test mismatch after sheet release")
	}
	trayPix, tw, th := renderTrayCatRGBASized(hitAtlas, 44)
	hasTrayOpaque := false
	for i := 3; i < len(trayPix) && !hasTrayOpaque; i += 4 {
		hasTrayOpaque = trayPix[i] > 0
	}
	if tw != 44 || th != 44 || !hasTrayOpaque {
		t.Fatal("tray icon must still render cleanly from cached trayCell after ReleaseSheetAfterGPUUpload")
	}
}

func TestV2ToV3MigrationMutePreservationWorkshopAndMCPModes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MEOW_PET_HOME", home)
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")

	v2JSON := `{"settingsVersion":2,"packId":"dahei","variantId":"dahei","geekCompanionEnabled":false,"showStatusPill":true,"showSpeechBubble":false,"powerSaverFps":24}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(v2JSON), 0o644); err != nil {
		t.Fatal(err)
	}
	ps := NewPackStore()
	mig := ps.LoadSettings()
	if mig.SettingsVersion != 3 || !mig.GeekCompanionEnabled || mig.ShowStatusPill || !mig.ShowSpeechBubble || mig.PowerSaverFps != 24 || len(mig.ActiveCats) != 1 {
		t.Fatalf("v2->v3 migration unexpected settings: %+v", mig)
	}
	mig.GeekCompanionEnabled = false
	_ = ps.SaveSettings(mig)
	if again := ps.LoadSettings(); again.SettingsVersion != 3 || again.GeekCompanionEnabled {
		t.Fatalf("v3 user manual mute GeekCompanionEnabled=false must be preserved on reload: %+v", again)
	}

	ctrl := NewAppController(17993, true)
	defer ctrl.QuitApplication()
	origTr := http.DefaultTransport
	http.DefaultTransport = inMemBridgeTransport{h: ctrl.bridge}
	defer func() { http.DefaultTransport = origTr }()

	_, cellPNG := makeTestCatCellPNG(52, 140)
	catB64 := base64.StdEncoding.EncodeToString(cellPNG)
	postWorkshop := func(name, vid string, activate bool) {
		body, _ := json.Marshal(map[string]any{"name": name, "variantId": vid, "packId": "home-cats", "packName": "家猫", "imageBase64": catB64, "activate": activate})
		req := httptest.NewRequest(http.MethodPost, "/api/workshop/import-cat", bytes.NewReader(body))
		req.Host = "127.0.0.1:17993"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("import-cat %s failed: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	postWorkshop("糯米", "nuomi", true)
	if st1 := ctrl.StateSnapshot().Settings; len(st1.ActiveCats) != 2 || st1.PackID != "home-cats" || st1.VariantID != "nuomi" {
		t.Fatalf("finishPackMutation activate=true must incrementally add cat without kicking dahei: %+v", st1.ActiveCats)
	}
	postWorkshop("芝麻", "zhima", false)

	hide := true
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &hide})
	addPatch := append(append([]ActiveCatPlacement(nil), ctrl.StateSnapshot().Settings.ActiveCats...), ActiveCatPlacement{
		PackID: "home-cats", VariantID: "zhima", Primary: false, AnchorX: 0.5, AnchorY: 1.0,
	})
	if wokeSt, _ := ctrl.ApplySettingsPatch(PetSettingsPatch{ActiveCats: &addPatch}); wokeSt.PetHidden || len(wokeSt.ActiveCats) != 3 {
		t.Fatalf("adding new cat via ActiveCats patch while hidden must auto-wake PetHidden=false: %+v", wokeSt)
	}

	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &hide})
	mustMCP := func(tool string, args map[string]any) map[string]any {
		res, err := executeMCPTool(17993, tool, args)
		if err != nil {
			t.Fatalf("%s(%v) failed: %v", tool, args, err)
		}
		return res
	}
	mustMCP("meow_pet_switch_cat", map[string]any{"name": "芝麻", "mode": "remove"})
	mustMCP("meow_pet_switch_cat", map[string]any{"name": "芝麻", "mode": "add"})
	if stAfterAdd := ctrl.StateSnapshot().Settings; !stAfterAdd.PetHidden || len(stAfterAdd.ActiveCats) != 3 || stAfterAdd.VariantID != "nuomi" {
		t.Fatalf("MCP mode=add without petHidden must preserve PetHidden=true and keep primary=nuomi: %+v", stAfterAdd)
	}

	catsList, _ := mustMCP("meow_pet_list_cats", map[string]any{})["cats"].([]map[string]any)
	foundPrimaryNuomi := false
	for _, item := range catsList {
		foundPrimaryNuomi = foundPrimaryNuomi || (item["variantId"] == "nuomi" && item["onDesk"] == true && item["isPrimary"] == true)
	}
	if !foundPrimaryNuomi {
		t.Fatalf("meow_pet_list_cats missing onDesk/isPrimary for nuomi: %+v", catsList)
	}

	mustMCP("meow_pet_switch_cat", map[string]any{"name": "大黑", "mode": "replace"})
	if len(ctrl.StateSnapshot().Settings.ActiveCats) != 1 || ctrl.StateSnapshot().Settings.PackID != "dahei" {
		t.Fatalf("MCP mode=replace must leave sole primary cat dahei: %+v", ctrl.StateSnapshot().Settings.ActiveCats)
	}
	if _, err := executeMCPTool(17993, "meow_pet_switch_cat", map[string]any{"name": "大黑", "mode": "remove"}); err == nil {
		t.Fatal("MCP mode=remove on the last remaining cat on desk must return error")
	}
}
