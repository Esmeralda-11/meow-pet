//go:build windows

package main

import "testing"

func TestWindowsMixedDPIMonitorNormalizationAndLookup(t *testing.T) {
	raw := []winMonitor{
		{
			ID: "ext-left", HMonitor: 2,
			Monitor: winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080},
			Work:    winRect{Left: -1920, Top: 0, Right: 0, Bottom: 1040},
			DPIScale: 1.0, Primary: false,
		},
		{
			ID: "main-4k", HMonitor: 1,
			Monitor: winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
			Work:    winRect{Left: 0, Top: 0, Right: 3840, Bottom: 2080},
			DPIScale: 2.0, Primary: true,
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
