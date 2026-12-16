//go:build darwin

package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestDarwinHitTestWindowsUnlimitedAndOverlapNoHijack(t *testing.T) {
	o := NewOverlayHost(nil)

	// Cat 1 (topmost) is opaque ONLY on left half [12..82]; right half [110..180] is transparent.
	// Cat 2 (underneath) is opaque ONLY on right half [110..180].
	aTop := makeTestFleetAtlas("top", 12, 82)
	aUnder := makeTestFleetAtlas("under", 110, 180)
	aExtra := makeTestFleetAtlas("extra", 52, 140)

	const totalCats = 40
	winIDs := make([]uint32, totalCats)
	o.hitMu.Lock()
	o.hitTable[1] = actorHitEntry{
		atlas: aTop,
		pose:  PetPose{Row: 0, Col: 0, DrawLeft: 100, DrawTop: 200, DrawW: StandardCellW, DrawH: StandardCellH},
	}
	o.hitTable[2] = actorHitEntry{
		atlas: aUnder,
		pose:  PetPose{Row: 0, Col: 0, DrawLeft: 100, DrawTop: 200, DrawW: StandardCellW, DrawH: StandardCellH},
	}
	winIDs[0], winIDs[1] = 1, 2
	for i := 3; i <= totalCats; i++ {
		wid := uint32(i)
		winIDs[i-1] = wid
		o.hitTable[wid] = actorHitEntry{
			atlas: aExtra,
			pose:  PetPose{Row: 0, Col: 0, DrawLeft: float64(400 + i*20), DrawTop: 200, DrawW: StandardCellW, DrawH: StandardCellH},
		}
	}
	o.hitMu.Unlock()

	// Point in overlapping zone: (100+145, 200+120) -> transparent on Cat 1, opaque on Cat 2.
	out := make([]int, totalCats)
	o.hitTestWindowsBatch(winIDs, 245, 320, out)
	if out[0] != 0 {
		t.Fatalf("top cat transparent region must not hijack click, got out[0]=%d", out[0])
	}
	if out[1] == 0 {
		t.Fatalf("underlying cat opaque region must receive hit, got out[1]=%d", out[1])
	}

	// Verify Cat #40 (beyond old 32-bit mask limit) is accurately hit.
	o.hitTestWindowsBatch(winIDs, float64(400+totalCats*20)+96, 320, out)
	if out[totalCats-1] == 0 {
		t.Fatalf("cat #%d (>32) must be hit accurately without 32-cat cap", totalCats)
	}

	// Verify click-through lock blocks all hits.
	o.lockedAtomic.Store(true)
	o.hitTestWindowsBatch(winIDs, 245, 320, out)
	for i, h := range out {
		if h != 0 {
			t.Fatalf("locked click-through must return 0 for all windows, got out[%d]=%d", i, h)
		}
	}
}

func TestDarwinAtlasUploadCompactsToHitMaskAndPrunes(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	ctrl := NewAppController(17991, true)
	defer ctrl.QuitApplication()

	o := NewOverlayHost(ctrl)
	a := makeTestFleetAtlas("compact-test", 52, 140)
	o.ensureAtlasUploaded(a)
	defer o.pruneStaleAtlases()

	cols, rows, cw, ch, hasImg := darwinAtlasCellExists(a.AtlasID, 0, 0)
	if !hasImg || cols != 8 || rows != 11 || cw != StandardCellW || ch != StandardCellH {
		t.Fatalf("expected 8x11 GPU atlas uploaded, got cols=%d rows=%d cw=%d ch=%d hasImg=%v", cols, rows, cw, ch, hasImg)
	}

	// Verify off-main-thread lookups with Copy/Release semantics do not leak or crash.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(col int) {
			defer wg.Done()
			for i := 0; i < 32; i++ {
				_, _, _, _, ok := darwinAtlasCellExists(a.AtlasID, 0, col%8)
				if !ok {
					t.Errorf("expected off-main-thread lookup to succeed")
					return
				}
			}
		}(g)
	}
	wg.Wait()

	a.mu.Lock()
	sheetDropped := a.sheet == nil
	maskLen := len(a.hitMask)
	a.mu.Unlock()
	if !sheetDropped || maskLen == 0 {
		t.Fatalf("expected sheet released and 1-bit hitMask built after GPU upload (sheetDropped=%v maskLen=%d)", sheetDropped, maskLen)
	}
	if trayImg, rc := a.TraySourceCell(); trayImg == nil || rc.Empty() {
		t.Fatalf("expected trayCell preserved after sheet release")
	}

	pose := PetPose{Row: 0, Col: 0, DrawLeft: 0, DrawTop: 0, DrawW: StandardCellW, DrawH: StandardCellH}
	if !a.HitTestPoseOpaque(pose, 96, 120) {
		t.Fatalf("expected 1-bit hitMask to hit opaque center")
	}
	if a.HitTestPoseOpaque(pose, 4, 4) {
		t.Fatalf("expected 1-bit hitMask to miss transparent corner")
	}

	o.pruneStaleAtlases()
	if _, _, _, _, stillExists := darwinAtlasCellExists(a.AtlasID, 0, 0); stillExists {
		t.Fatalf("expected stale GPU atlas to be released on prune")
	}
}

func TestDarwinScreenUnplugFallbackAndCompanionPreservesDrag(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	ctrl := NewAppController(17992, true)
	defer ctrl.QuitApplication()

	o := NewOverlayHost(ctrl)
	primary := DisplayRect{ID: "disp-1", Left: 0, Top: 25, Right: 1440, Bottom: 900, Primary: true}
	secondary := DisplayRect{ID: "disp-2", Left: -1440, Top: 0, Right: 0, Bottom: 900, Primary: false}
	o.displays = []DisplayRect{primary, secondary}

	st := ctrl.RenderState().Settings
	st.ActiveCats = []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "disp-1", AnchorX: 0.90, AnchorY: 1.0},
		{PackID: "dahei", VariantID: "alt-2", Primary: false, DisplayID: "disp-2", AnchorX: 0.50, AnchorY: 1.0},
	}
	o.reconcileFleet(st, "IDLE", true)

	m1 := o.fleet.Member("dahei/dahei")
	m2 := o.fleet.Member("dahei/alt-2")
	if m1 == nil || m2 == nil {
		t.Fatalf("expected both fleet members reconciled")
	}
	m1.EffectiveDisplayID = "disp-2"
	m1.Actor.X = -700
	o.fleet.MarkAnchorDirty(time.Now())

	if o.fleetNeedsReconcile(st, displaysSignatureDarwin(o.displays), false) {
		t.Fatalf("companion sync with unchanged settings/displays must not re-reconcile dragged cat")
	}

	o.displays = []DisplayRect{primary}
	o.reconcileFleet(st, "IDLE", true)
	if !m2.SoftFallbackToPrimary || m2.EffectiveDisplayID != "disp-1" {
		t.Fatalf("expected cat 2 soft fallback to primary, got soft=%v disp=%q", m2.SoftFallbackToPrimary, m2.EffectiveDisplayID)
	}
	if m2.Placement.DisplayID != "disp-2" {
		t.Fatalf("unplug soft-fallback must preserve disk DisplayID disp-2, got %q", m2.Placement.DisplayID)
	}
	if m2.Actor.X < primary.Left || m2.Actor.X > primary.Right {
		t.Fatalf("soft-fallback cat X=%.1f out of primary bounds [%.1f, %.1f]", m2.Actor.X, primary.Left, primary.Right)
	}

	o.displays = []DisplayRect{primary, secondary}
	o.reconcileFleet(st, "IDLE", true)
	if m2.SoftFallbackToPrimary || m2.EffectiveDisplayID != "disp-2" || m2.Actor.X >= 0 {
		t.Fatalf("expected cat 2 restored to secondary disp-2 (X<0), got soft=%v disp=%q X=%.1f", m2.SoftFallbackToPrimary, m2.EffectiveDisplayID, m2.Actor.X)
	}
}

func TestDarwinSingleCatSleepSkipsRedraw(t *testing.T) {
	o := NewOverlayHost(nil)
	a := makeTestFleetAtlas("sleep-cat", 52, 140)
	actor := NewCatActor("sleep/cat", a, 0, 25, 1440, 900, 1.0, 900, false)
	actor.dirtyFlag = false
	ws := &darwinWinState{}
	pose := actor.CurrentPoseMode(10.0, "daily", false)

	o.cFrameBuf = o.cFrameBuf[:0]
	o.appendCatWindowFrame(7, ws, actor, pose, false, false)
	if len(o.cFrameBuf) != 1 || o.cFrameBuf[0].redraw != 1 || o.cFrameBuf[0].moveWindow != 1 {
		t.Fatalf("first frame must set redraw=1 moveWindow=1, got %+v", o.cFrameBuf)
	}

	o.cFrameBuf = o.cFrameBuf[:0]
	o.appendCatWindowFrame(7, ws, actor, pose, false, false)
	if len(o.cFrameBuf) != 1 || o.cFrameBuf[0].redraw != 0 || o.cFrameBuf[0].moveWindow != 0 {
		t.Fatalf("unchanged sleeping cat must skip redraw/move, got redraw=%d move=%d", o.cFrameBuf[0].redraw, o.cFrameBuf[0].moveWindow)
	}
	if got := fmt.Sprintf("%d", o.cFrameBuf[0].winID); got != "7" {
		t.Fatalf("unexpected winID %s", got)
	}
}

func TestDarwinHotKeyToggleClickThroughAndResetClearsDragAndFallback(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	ctrl := NewAppController(17993, true)
	defer ctrl.QuitApplication()

	o := NewOverlayHost(ctrl)
	primary := DisplayRect{ID: "disp-1", Left: 0, Top: 25, Right: 1440, Bottom: 900, Primary: true}
	o.displays = []DisplayRect{primary}

	st := ctrl.RenderState().Settings
	st.ActiveCats = []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "disp-1", AnchorX: 0.90, AnchorY: 1.0},
		{PackID: "dahei", VariantID: "alt-2", Primary: false, DisplayID: "disp-missing", AnchorX: 0.40, AnchorY: 1.0},
	}
	o.reconcileFleet(st, "IDLE", true)

	// 1. Global hotkey ⌥⇧W callback must flip ClickThroughLocked symmetrically with Windows.
	if ctrl.RenderState().Settings.ClickThroughLocked {
		t.Fatalf("expected initial ClickThroughLocked=false")
	}
	o.toggleClickThroughLock()
	if !ctrl.RenderState().Settings.ClickThroughLocked {
		t.Fatalf("expected ClickThroughLocked=true after first toggle")
	}
	o.toggleClickThroughLock()
	if ctrl.RenderState().Settings.ClickThroughLocked {
		t.Fatalf("expected ClickThroughLocked=false after second toggle")
	}

	// 2. Single-cat reset mid-drag must clear dragging state and SoftFallbackToPrimary.
	m2 := o.fleet.Member("dahei/alt-2")
	if m2 == nil || !m2.SoftFallbackToPrimary {
		t.Fatalf("expected cat 2 in soft fallback state initially")
	}
	wid2 := o.keyToWin["dahei/alt-2"]
	o.draggingWinID = wid2
	m2.Actor.Pressing = true

	o.resetSingleCatToCorner("dahei/alt-2")
	if o.draggingWinID != 0 || m2.Actor.Pressing {
		t.Fatalf("expected single-cat reset to clear draggingWinID and Pressing, got wid=%d pressing=%v", o.draggingWinID, m2.Actor.Pressing)
	}
	if m2.SoftFallbackToPrimary {
		t.Fatalf("expected single-cat reset to clear SoftFallbackToPrimary")
	}

	// 3. Reset all mid-drag must also clear draggingWinID.
	o.draggingWinID = o.keyToWin["dahei/dahei"]
	o.resetAllToCorners()
	if o.draggingWinID != 0 {
		t.Fatalf("expected resetAllToCorners to clear draggingWinID, got %d", o.draggingWinID)
	}
}

func TestDarwinActivateHostDoesNotHangWhenAppLoopStopped(t *testing.T) {
	done := make(chan int, 1)
	go func() {
		done <- darwinActivateHostWhenStopped(999999, "com.apple.Terminal")
	}()
	select {
	case got := <-done:
		if got != 0 {
			t.Fatalf("expected 0 when NSApp runloop is not running, got %d", got)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatalf("meowDarwinActivateHostWindow hung waiting on inactive main queue")
	}
}
