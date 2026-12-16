//go:build windows

package main

import (
	"math"
	"sync"
	"testing"
)

func TestWindowsMixedDPIMonitorNormalizationAndLookup(t *testing.T) {
	raw := []winMonitor{
		{
			ID:       "ext-left",
			HMonitor: 2,
			Monitor:  winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080},
			Work:     winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1040},
			DPIScale: 1.0,
			Primary:  false,
		},
		{
			ID:       "main-4k",
			HMonitor: 1,
			Monitor:  winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
			Work:     winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2080},
			DPIScale: 2.0,
			Primary:  true,
		},
	}
	mons := normalizeWinMonitors(raw)
	if len(mons) != 2 || !mons[0].Primary || mons[0].ID != "main-4k" {
		t.Fatalf("expected primary monitor sorted first, got %+v", mons)
	}
	dMain := mons[0].toDisplayRect()
	if dMain.Right != 1920 || dMain.Bottom != 1040 {
		t.Fatalf("200%% primary monitor must scale into logical domain [0,1920]x[0,1040], got %+v", dMain)
	}
	dExt := mons[1].toDisplayRect()
	if dExt.Left != -1920 || dExt.Right != 0 || dExt.Bottom != 1040 {
		t.Fatalf("100%% negative-coord secondary monitor must preserve domain [-1920,0], got %+v", dExt)
	}
	if hit := findMonitorForPhysPoint(mons, -500, 400); hit.ID != "ext-left" {
		t.Fatalf("expected negative point on ext-left, got %q", hit.ID)
	}
	if hit := findMonitorForPhysPoint(mons, 2500, 1200); hit.ID != "main-4k" {
		t.Fatalf("expected positive point on main-4k, got %q", hit.ID)
	}
}

func TestWindowsReconcileTopBarsByDisplayPreservesOtherMonitor(t *testing.T) {
	monA := winMonitor{ID: "mon-a", Work: winRect{0, 0, 1920, 1040}, DPIScale: 1.0, Primary: true}
	monB := winMonitor{ID: "mon-b", Work: winRect{1920, 0, 3840, 1040}, DPIScale: 1.0, Primary: false}
	mons := []winMonitor{monA, monB}

	const hwndA, hwndB uintptr = 101, 202
	prev := map[string]uintptr{"mon-b": hwndB}
	ownerFn := func(h uintptr, _ []winMonitor) (winMonitor, winRect, bool) {
		if h == hwndA {
			return monA, winRect{100, 120, 1000, 700}, true
		}
		if h == hwndB {
			return monB, winRect{2100, 160, 3100, 720}, true
		}
		return winMonitor{}, winRect{}, false
	}
	inspectFn := func(_ uintptr, rc winRect, m winMonitor) (ActiveWindowTopBar, bool) {
		bar := computeLogicalWindowTopBar(rc.Left, rc.Top, rc.Right, rc.Bottom, m.Work.Left, m.Work.Top, m.Work.Right, m.Work.Bottom, m.DPIScale)
		return bar, bar.Valid
	}

	bars, hwnds := reconcileTopBarsByDisplay(mons, prev, hwndA, false, ownerFn, inspectFn)
	if !bars["mon-a"].Valid || hwnds["mon-a"] != hwndA {
		t.Fatalf("expected active foreground window recorded on mon-a, got %+v", bars["mon-a"])
	}
	if !bars["mon-b"].Valid || hwnds["mon-b"] != hwndB {
		t.Fatalf("switching foreground to mon-a must preserve perched window on mon-b, got %+v", bars["mon-b"])
	}
}

func TestWindowsDPIFontKeyAndCatWindowCleanup(t *testing.T) {
	if k := discreteDPIKey(1.504); k != 150 {
		t.Fatalf("expected discrete DPI key 150, got %d", k)
	}
	pool := newWinCatPool(nil)
	w := &winCatWindow{pool: pool, key: "dahei/dahei", hwnd: 0x1234, dpi: 1.5}
	pool.byKey[w.key] = w
	pool.byHWND[w.hwnd] = w
	pool.dragging = w

	w.releaseResources()
	if len(pool.byKey) != 0 || len(pool.byHWND) != 0 || pool.dragging != nil {
		t.Fatalf("expected single cat releaseResources to clean maps and dragging without quitting process")
	}
}

func TestWindowsAsyncPlacementSaveNoSnapBackAndSerializes(t *testing.T) {
	o := NewOverlayHost(nil)
	mon := winMonitor{
		ID:       "main-4k",
		Monitor:  winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
		Work:     winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2080},
		DPIScale: 2.0,
		Primary:  true,
	}
	o.monitors = []winMonitor{mon}
	monSig := monitorsSignature(o.monitors)

	initial := []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "main-4k", AnchorX: 0.90, AnchorY: 1.0},
	}
	o.fleet.Reconcile(initial, o.displayRects(), 1.0, func(_, _ string) *SpriteAtlas {
		return makeTestFleetAtlas("win-race", 52, 140)
	})
	o.lastMonSignature = monSig
	o.lastReconciledScale = 1.0
	o.lastReconciledCats = append([]ActiveCatPlacement(nil), initial...)

	blockCh := make(chan struct{})
	startedCh := make(chan struct{}, 1)
	var savedMu sync.Mutex
	var savedHistory []float64
	o.savePlacementsFn = func(batch []ActiveCatPlacement) error {
		select {
		case startedCh <- struct{}{}:
		default:
		}
		<-blockCh
		savedMu.Lock()
		if len(batch) > 0 {
			savedHistory = append(savedHistory, batch[0].AnchorX)
		}
		savedMu.Unlock()
		return nil
	}

	dragged1 := []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "main-4k", AnchorX: 0.35, AnchorY: 1.0},
	}
	dragged2 := []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "main-4k", AnchorX: 0.22, AnchorY: 1.0},
	}
	o.enqueuePlacementSave(dragged1)
	<-startedCh
	// Queue a newer placement while first save is still blocked on disk I/O.
	o.enqueuePlacementSave(dragged2)

	// Simulate wmAppSync reading stale controller snapshot (still at AnchorX=0.90) while disk save is in-flight.
	staleSettings := DefaultPetSettings()
	staleSettings.MainScale = 1.0
	staleSettings.ActiveCats = append([]ActiveCatPlacement(nil), initial...)
	staleSettings.ActiveCats = o.applyPendingPlacementOverlay(staleSettings.ActiveCats)

	if math.Abs(staleSettings.ActiveCats[0].AnchorX-0.22) > 1e-6 {
		t.Fatalf("pending placement overlay must preserve latest local anchor 0.22, got %.3f", staleSettings.ActiveCats[0].AnchorX)
	}
	if o.fleetNeedsReconcile(staleSettings, monSig) {
		t.Fatalf("in-flight async placement save must not trigger reconcile snap-back against stale snapshot")
	}

	close(blockCh)
	o.flushPendingPlacementsImmediate()

	savedMu.Lock()
	defer savedMu.Unlock()
	if len(savedHistory) != 2 || math.Abs(savedHistory[0]-0.35) > 1e-6 || math.Abs(savedHistory[1]-0.22) > 1e-6 {
		t.Fatalf("expected serialized monotonic saves [0.35, 0.22], got %v", savedHistory)
	}
	afterAck := o.applyPendingPlacementOverlay(initial)
	if math.Abs(afterAck[0].AnchorX-0.90) > 1e-6 {
		t.Fatalf("after save worker acks, overlay must stop overriding controller snapshot, got %.3f", afterAck[0].AnchorX)
	}
}

func TestWindowsMixedDPIHUDWorkAreaUsesPrimaryCatDisplay(t *testing.T) {
	mons := normalizeWinMonitors([]winMonitor{
		{
			ID:       "ext-left",
			HMonitor: 2,
			Monitor:  winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080},
			Work:     winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1040},
			DPIScale: 1.0,
			Primary:  false,
		},
		{
			ID:       "main-4k",
			HMonitor: 1,
			Monitor:  winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
			Work:     winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2080},
			DPIScale: 2.0,
			Primary:  true,
		},
	})

	// Primary cat on 200% main-4k leaning slightly across x=0 (-5pt): must clamp to main-4k [0,1920], never [-960,0].
	wl, wt, wr, wb := resolveHUDWorkAreaLogical(mons, "main-4k", -5.0, 420.0, 2.0)
	if wl != 0 || wt != 0 || wr != 1920 || wb != 1040 {
		t.Fatalf("expected main-4k logical work area [0,0,1920,1040], got [%.1f,%.1f,%.1f,%.1f]", wl, wt, wr, wb)
	}

	// Primary cat on 100% ext-left leaning slightly across x=0 (+4pt): must clamp to ext-left [-1920,0].
	wl2, wt2, wr2, wb2 := resolveHUDWorkAreaLogical(mons, "ext-left", 4.0, 420.0, 1.0)
	if wl2 != -1920 || wt2 != 0 || wr2 != 0 || wb2 != 1040 {
		t.Fatalf("expected ext-left logical work area [-1920,0,0,1040], got [%.1f,%.1f,%.1f,%.1f]", wl2, wt2, wr2, wb2)
	}
}

func TestWindowsHUDCanvas64PxQuantizeAndShadowRenderSig(t *testing.T) {
	if got := quantizeHUDCanvasSide(91); got != 128 {
		t.Fatalf("expected 91 quantized to 128, got %d", got)
	}
	if shouldReallocHUDCanvas(192, 128, 140, 82) {
		t.Fatalf("streaming growth within [129..192]x[65..128] must reuse existing 192x128 DIBSection")
	}
	if !shouldReallocHUDCanvas(192, 128, 193, 82) {
		t.Fatalf("crossing 192px boundary must grow HUD canvas to next 64px bucket")
	}

	atlas := makeTestFleetAtlas("sig-cat", 52, 140)
	poseA := PetPose{
		Row: 0, Col: 0, DrawW: 120, DrawH: 132,
		ShadowX: 300, ShadowY: 820, ShadowRX: 32, ShadowRY: 4, ShadowAlpha: 0.34,
	}
	poseB := poseA
	poseB.ShadowAlpha = 0.12
	sigA := buildWinCatRenderSig(atlas, 200, 680, 256, 256, 120, 132, 240, 690, poseA, 0, 1.0)
	sigB := buildWinCatRenderSig(atlas, 200, 680, 256, 256, 120, 132, 240, 690, poseB, 0, 1.0)
	if sigA == sigB {
		t.Fatalf("winCatRenderSig must distinguish shadow alpha changes without heap string formatting")
	}
}

func TestWindowsThirdCatManualPerchAndCrossScreenDrop(t *testing.T) {
	o := NewOverlayHost(nil)
	o.monitors = []winMonitor{
		{ID: "mon-1", Monitor: winRect{0, 0, 1920, 1080}, Work: winRect{0, 0, 1920, 1040}, DPIScale: 1.0, Primary: true},
		{ID: "mon-2", Monitor: winRect{1920, 0, 3840, 1080}, Work: winRect{1920, 0, 3840, 1040}, DPIScale: 1.0, Primary: false},
	}
	bar1 := ActiveWindowTopBar{Valid: true, Left: 200, Right: 1200, TopY: 420}
	bar2 := ActiveWindowTopBar{Valid: true, Left: 2100, Right: 3200, TopY: 380}
	o.topBarByDisplay["mon-1"] = bar1
	o.topBarByDisplay["mon-2"] = bar2

	cats := []ActiveCatPlacement{
		{PackID: "p", VariantID: "c1", Primary: true, DisplayID: "mon-1", AnchorX: 0.30, AnchorY: 1.0},
		{PackID: "p", VariantID: "c2", Primary: false, DisplayID: "mon-1", AnchorX: 0.50, AnchorY: 1.0},
		{PackID: "p", VariantID: "c3", Primary: false, DisplayID: "mon-1", AnchorX: 0.70, AnchorY: 1.0},
	}
	o.fleet.Reconcile(cats, o.displayRects(), 1.0, func(pid, vid string) *SpriteAtlas {
		return makeTestFleetAtlas(pid+"-"+vid, 52, 140)
	})

	// DistributeWindowPerch grants auto perch only to first 2 cats; cat #3 has PerchAllowed=false initially.
	o.fleet.DistributeWindowPerch(o.snapshotTopBars(), true)
	m3 := o.fleet.Member("p/c3")
	if m3 == nil || m3.Actor.PerchAllowed {
		t.Fatalf("expected cat #3 auto PerchAllowed=false before manual drag")
	}

	// Manually drag cat #3 across onto mon-2's active window top bar and drop.
	now := 10.0
	m3.Actor.PointerDown(m3.Actor.X, m3.Actor.Y-40, now)
	m3.EffectiveDisplayID = "mon-2"
	m3.Actor.UpdateDragWorkArea(1920, 0, 3840, 1040)
	_, h := m3.Actor.DisplaySize()
	dropHoldY := bar2.TopY - h*(1.0-holdAnchorTopRatio)
	m3.Actor.PointerMove(2500, dropHoldY, now+0.05)

	applyWinManualDropTopBar(m3.Actor, o.perchAtomic.Load(), o.topBarForDisplay(m3.EffectiveDisplayID))
	m3.Actor.PointerUp(2500, dropHoldY, now+0.10)
	o.fleet.MarkManualPerch(m3.Key, m3.Actor.OnWindowPerch)

	if !m3.Actor.OnWindowPerch || !m3.ManualWindowPerch {
		t.Fatalf("expected cat #3 manual cross-screen drop to snap onto mon-2 window top bar")
	}
	// Subsequent DistributeWindowPerch must preserve manual perch on cat #3 beyond the 2-cat auto quota.
	o.fleet.DistributeWindowPerch(o.snapshotTopBars(), true)
	if !m3.Actor.OnWindowPerch || !m3.Actor.PerchAllowed {
		t.Fatalf("expected cat #3 manual perch preserved across DistributeWindowPerch")
	}
}
