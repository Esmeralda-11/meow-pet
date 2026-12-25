//go:build darwin

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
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

func TestDarwinDragReleaseAndNativeContracts(t *testing.T) {
	// 1. 根因 1 契约：MeowCanvasView 必须完整转发 mouseDown/mouseDragged/mouseUp，
	//    且 window_pool_darwin.m 已删除无效的 globalDragMonitor 并在右键/切换应用/MouseMoved 做好原生收口。
	canvasSrcBytes, err := os.ReadFile("canvas_darwin.m")
	if err != nil {
		t.Fatalf("read canvas_darwin.m: %v", err)
	}
	canvasSrc := string(canvasSrcBytes)
	for _, want := range []struct {
		method string
		call   string
	}{
		{"mouseDown", "meowHostLeftMouseDown"},
		{"mouseDragged", "meowHostLeftMouseDragged"},
		{"mouseUp", "meowHostLeftMouseUp()"},
	} {
		re := regexp.MustCompile(`-\s*\(void\)` + want.method + `:\(NSEvent \*\)ev\s*\{([^}]*)\}`)
		m := re.FindStringSubmatch(canvasSrc)
		if len(m) < 2 || !strings.Contains(m[1], want.call) {
			t.Fatalf("canvas_darwin.m %s: must invoke %s, got %q", want.method, want.call, m)
		}
	}

	poolSrcBytes, err := os.ReadFile("window_pool_darwin.m")
	if err != nil {
		t.Fatalf("read window_pool_darwin.m: %v", err)
	}
	poolSrc := string(poolSrcBytes)
	if strings.Contains(poolSrc, "globalDragMonitor") {
		t.Fatalf("window_pool_darwin.m must not reintroduce dead globalDragMonitor")
	}
	if !strings.Contains(poolSrc, "NSEventMaskMouseMoved") || !strings.Contains(poolSrc, "pressedMouseButtons") {
		t.Fatalf("window_pool_darwin.m must keep zero-polling MouseMoved/FrontApp drag recovery")
	}
	rightRe := regexp.MustCompile(`-\s*\(void\)handleRightMouseUpWinID:\(uint32_t\)winID\s*\{([^}]*)\}`)
	if rm := rightRe.FindStringSubmatch(poolSrc); len(rm) < 2 || !strings.Contains(rm[1], "[self handleLeftMouseUp]") {
		t.Fatalf("handleRightMouseUpWinID: must release active left drag before context menu")
	}

	// 2. 根因 2 契约：screen_menu_darwin.m 必须先过滤 kCGWindowAlpha，并在校验 targetPID / workT+48 前先标记 seen[sIdx]=1 封锁屏幕首窗。
	screenSrcBytes, err := os.ReadFile("screen_menu_darwin.m")
	if err != nil {
		t.Fatalf("read screen_menu_darwin.m: %v", err)
	}
	screenSrc := string(screenSrcBytes)
	idxAlpha := strings.Index(screenSrc, "kCGWindowAlpha")
	idxSeen := strings.Index(screenSrc, "seen[sIdx] = 1;")
	idxTargetCheck := strings.Index(screenSrc, "ownerPID != (int)targetPID")
	if idxAlpha < 0 || idxSeen < 0 || idxTargetCheck < 0 || !(idxAlpha < idxSeen && idxSeen < idxTargetCheck) {
		t.Fatalf("screen_menu_darwin.m Z-order top-bar filtering order broken: alpha=%d seen=%d target=%d",
			idxAlpha, idxSeen, idxTargetCheck)
	}

	// 3. 端到端拖拽 -> 半空松手 -> 自由落体落地闭环（MEOW_PTR_DOWN=1, DRAG=2, UP=3）
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	ctrl := NewAppController(17994, true)
	defer ctrl.QuitApplication()

	o := NewOverlayHost(ctrl)
	primary := DisplayRect{ID: "disp-1", Left: 0, Top: 25, Right: 1440, Bottom: 900, Primary: true}
	o.displays = []DisplayRect{primary}
	o.displayFrames = map[string]darwinRect{"disp-1": {Left: 0, Top: 0, Right: 1440, Bottom: 900}}

	st := ctrl.RenderState().Settings
	st.ActiveCats = []ActiveCatPlacement{
		{PackID: "dahei", VariantID: "dahei", Primary: true, DisplayID: "disp-1", AnchorX: 0.70, AnchorY: 1.0},
	}
	o.reconcileFleet(st, "IDLE", true)
	cat := o.fleet.Member("dahei/dahei")
	if cat == nil || cat.Actor == nil {
		t.Fatalf("expected reconciled primary cat")
	}
	wid := o.keyToWin["dahei/dahei"]
	t0 := time.Now()
	startX, startY := cat.Actor.X, cat.Actor.Y-40

	o.handlePointerEvent(wid, 1, startX, startY, t0)
	o.handlePointerEvent(wid, 2, startX-120, 320, t0.Add(20*time.Millisecond))
	o.handlePointerEvent(wid, 2, startX-120, 320, t0.Add(60*time.Millisecond))
	if o.draggingWinID != wid || cat.Actor.State != StateHeld {
		t.Fatalf("expected cat held mid-drag, got draggingWinID=%d state=%v", o.draggingWinID, cat.Actor.State)
	}

	o.handlePointerEvent(wid, 3, startX-120, 320, t0.Add(100*time.Millisecond))
	if o.draggingWinID != 0 || cat.Actor.Pressing || cat.Actor.State != StateAirborne {
		t.Fatalf("expected mid-air release to enter StateAirborne, got wid=%d pressing=%v state=%v",
			o.draggingWinID, cat.Actor.Pressing, cat.Actor.State)
	}
	nowSec := float64(t0.Add(100*time.Millisecond).UnixNano()) / 1e9
	for i := 0; i < 180 && cat.Actor.State == StateAirborne; i++ {
		nowSec += 0.016
		cat.Actor.Step(0.016, nowSec, "free", "daily")
	}
	if cat.Actor.State == StateAirborne || cat.Actor.State == StateHeld || cat.Actor.Y != cat.Actor.FloorY {
		t.Fatalf("expected released cat landed at FloorY=%.1f, got state=%v y=%.1f",
			cat.Actor.FloorY, cat.Actor.State, cat.Actor.Y)
	}
}

func TestDarwinDragInterruptedByLockHiddenAndLateRelease(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	ctrl := NewAppController(17995, true)
	defer ctrl.QuitApplication()

	o := NewOverlayHost(ctrl)
	primary := DisplayRect{ID: "disp-1", Left: 0, Top: 25, Right: 1440, Bottom: 900, Primary: true}
	o.displays = []DisplayRect{primary}
	o.displayFrames = map[string]darwinRect{"disp-1": {Left: 0, Top: 0, Right: 1440, Bottom: 900}}
	o.syncFromController(true)

	cat := o.fleet.Member("dahei/dahei")
	if cat == nil || cat.Actor == nil {
		t.Fatalf("expected primary cat")
	}
	wid := o.keyToWin["dahei/dahei"]

	dragToMidAir := func(base time.Time) {
		o.handlePointerEvent(wid, 1, cat.Actor.X, cat.Actor.Y-40, base)
		o.handlePointerEvent(wid, 2, 520, 300, base.Add(20*time.Millisecond))
		o.handlePointerEvent(wid, 2, 520, 300, base.Add(50*time.Millisecond))
		if o.draggingWinID != wid || cat.Actor.State != StateHeld {
			t.Fatalf("failed to enter StateHeld, wid=%d state=%v", o.draggingWinID, cat.Actor.State)
		}
	}

	// 场景 A：拖拽中切换穿透锁定 -> syncFromController 自动释放，迟到 MEOW_PTR_UP 不误触发单击
	t0 := time.Now()
	dragToMidAir(t0)
	locked := true
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &locked})
	o.syncFromController(false)
	if o.draggingWinID != 0 || cat.Actor.Pressing || cat.Actor.State != StateAirborne {
		t.Fatalf("lock mid-drag must release to StateAirborne, got wid=%d pressing=%v state=%v",
			o.draggingWinID, cat.Actor.Pressing, cat.Actor.State)
	}
	o.handlePointerEvent(wid, 3, 520, 300, t0.Add(90*time.Millisecond))
	if cat.Actor.ClickCount != 0 {
		t.Fatalf("late MEOW_PTR_UP after lock abort must not trigger click, got ClickCount=%d", cat.Actor.ClickCount)
	}
	locked = false
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{ClickThroughLocked: &locked})
	o.syncFromController(false)
	cat.Actor.ResetToBottomRight()

	// 场景 B：拖拽中隐藏再恢复 -> 隐藏瞬间复位地面稳态，恢复显示后绝不悬空卡在 StateHeld
	t1 := t0.Add(time.Second)
	dragToMidAir(t1)
	hidden := true
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &hidden})
	o.syncFromController(false)
	if o.draggingWinID != 0 || cat.Actor.Pressing || cat.Actor.State == StateHeld {
		t.Fatalf("hide mid-drag must abort StateHeld, got wid=%d pressing=%v state=%v",
			o.draggingWinID, cat.Actor.Pressing, cat.Actor.State)
	}
	hidden = false
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: &hidden})
	o.syncFromController(false)
	if cat.Actor.State == StateHeld || cat.Actor.Y != cat.Actor.FloorY {
		t.Fatalf("restored cat after hidden mid-drag must sit on floor, got state=%v y=%.1f floor=%.1f",
			cat.Actor.State, cat.Actor.Y, cat.Actor.FloorY)
	}

	// 场景 C：lockedAtomic 先于 sync 置位时，活跃拖拽的 MEOW_PTR_UP 仍必须穿透拦截完成释放
	t2 := t1.Add(time.Second)
	dragToMidAir(t2)
	o.lockedAtomic.Store(true)
	o.handlePointerEvent(wid, 3, 520, 300, t2.Add(80*time.Millisecond))
	if o.draggingWinID != 0 || cat.Actor.Pressing || cat.Actor.State != StateAirborne {
		t.Fatalf("active drag MEOW_PTR_UP must bypass lockedAtomic guard, got wid=%d pressing=%v state=%v",
			o.draggingWinID, cat.Actor.Pressing, cat.Actor.State)
	}
}

func TestDarwinHUDCardViewFlippedGeometryAndDownwardShadow(t *testing.T) {
	hudSrcBytes, err := os.ReadFile("hud_darwin.m")
	if err != nil {
		t.Fatalf("read hud_darwin.m: %v", err)
	}
	hudSrc := string(hudSrcBytes)

	cardImplRe := regexp.MustCompile(`@implementation\s+MeowHUDCardView[\s\S]*?-\s*\(BOOL\)isFlipped\s*\{\s*return\s+YES;\s*\}[\s\S]*?@end`)
	if !cardImplRe.MatchString(hudSrc) {
		t.Fatalf("hud_darwin.m must define flipped MeowHUDCardView so bubble tail and attention card layout stay top-down")
	}
	if !strings.Contains(hudSrc, "_card = [[MeowHUDCardView alloc] initWithFrame:") {
		t.Fatalf("hud_darwin.m must instantiate _card as MeowHUDCardView instead of unflipped NSView")
	}
	if strings.Contains(hudSrc, "_card = [[NSView alloc] initWithFrame:") {
		t.Fatalf("hud_darwin.m must not regress _card to unflipped NSView")
	}
	if !strings.Contains(hudSrc, "shadowOffset = CGSizeMake(0.0, dark ? 3.0 : 2.0);") {
		t.Fatalf("hud_darwin.m shadowOffset must cast downward (+3/+2) inside flipped root view")
	}
	if !strings.Contains(hudSrc, "_shape.contentsScale = sc;") || !strings.Contains(hudSrc, "_closeX.contentsScale = sc;") {
		t.Fatalf("hud_darwin.m must set Retina contentsScale on _shape and _closeX layers")
	}
	if !strings.Contains(hudSrc, "- (void)resetHidden") || !strings.Contains(hudSrc, "_revision != prevRev") {
		t.Fatalf("hud_darwin.m must reset _downZone and bounce animation on hide or revision change")
	}
}
