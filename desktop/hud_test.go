package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

func TestAttentionChimeWAVAsset(t *testing.T) {
	wav := AttentionChimeWAV()
	if len(wav) <= 44 || len(wav) > 20*1024 {
		t.Fatalf("unexpected chime WAV length: %d (want 45..20480)", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[12:16]) != "fmt " || string(wav[36:40]) != "data" {
		t.Fatalf("invalid RIFF/WAVE header")
	}
	if audioFmt := binary.LittleEndian.Uint16(wav[20:22]); audioFmt != 1 {
		t.Fatalf("want PCM format 1, got %d", audioFmt)
	}
	channels := binary.LittleEndian.Uint16(wav[22:24])
	sampleRate := binary.LittleEndian.Uint32(wav[24:28])
	bitsPerSample := binary.LittleEndian.Uint16(wav[34:36])
	dataSize := binary.LittleEndian.Uint32(wav[40:44])
	if channels != 1 || sampleRate != 22050 || bitsPerSample != 16 {
		t.Fatalf("unexpected format: ch=%d rate=%d bits=%d", channels, sampleRate, bitsPerSample)
	}
	if int(dataSize)+44 != len(wav) {
		t.Fatalf("dataSize mismatch: header=%d actual=%d", dataSize, len(wav)-44)
	}
	durSec := float64(dataSize/2) / float64(sampleRate)
	if durSec < 0.30 || durSec > 0.40 {
		t.Fatalf("unexpected duration %.3fs (want 0.30..0.40)", durSec)
	}
	var maxPeak int
	for off := 44; off+1 < len(wav); off += 2 {
		v := int(int16(binary.LittleEndian.Uint16(wav[off : off+2])))
		if v < 0 {
			v = -v
		}
		if v > maxPeak {
			maxPeak = v
		}
	}
	if maxPeak < 4000 || maxPeak > 11000 {
		t.Fatalf("unexpected peak amplitude %d (want ~-12dBFS, soft and unclipped)", maxPeak)
	}
	wav2 := AttentionChimeWAV()
	if &wav[0] != &wav2[0] {
		t.Fatalf("AttentionChimeWAV must return singleton slice without reallocating")
	}
}

func TestMorandiAttentionPalettesAndZeroPurple(t *testing.T) {
	cases := []struct {
		level            string
		isDark           bool
		bg, bd, dot, txt string
	}{
		{"amber", false, "#FDF7EF", "#B8732E", "#D98A36", "#2E2419"},
		{"amber", true, "#2B2218", "#D99B52", "#E5A95C", "#F4ECE2"},
		{"terracotta", false, "#FCF3F2", "#A65252", "#C85A4A", "#331B1A"},
		{"terracotta", true, "#2D1E1D", "#D47A72", "#E08980", "#F5E8E7"},
	}
	for _, tc := range cases {
		p := MorandiAttentionPalette(tc.level, tc.isDark)
		if p.Bg.Hex() != tc.bg || p.Border.Hex() != tc.bd || p.Dot.Hex() != tc.dot || p.Text.Hex() != tc.txt {
			t.Fatalf("%s dark=%v got (%s,%s,%s,%s), want (%s,%s,%s,%s)",
				tc.level, tc.isDark, p.Bg.Hex(), p.Border.Hex(), p.Dot.Hex(), p.Text.Hex(), tc.bg, tc.bd, tc.dot, tc.txt)
		}
		for _, c := range []HUDColorRGB{p.Bg, p.Border, p.Dot, p.Text} {
			if c.B > c.R && c.B > c.G+12 {
				t.Fatalf("palette color %s looks cool/purple-ish", c.Hex())
			}
		}
	}
}

func TestHUDRenderVariantSwitchMatrix(t *testing.T) {
	if isHUDViewVisible(HUDViewModel{Variant: HUDVariantHidden}) {
		t.Fatal("isHUDViewVisible must reject HUDVariantHidden")
	}
	for _, v := range []HUDRenderVariant{HUDVariantPill, HUDVariantBubble, HUDVariantAttention} {
		vm := HUDViewModel{Variant: v}
		if !vm.IsVisible() || !isHUDViewVisible(vm) {
			t.Fatalf("variant %d must be visible", v)
		}
		if vm.IsAttention() != (v == HUDVariantAttention) {
			t.Fatalf("IsAttention mismatch for variant %d", v)
		}
		if v != HUDVariantAttention && vm.ShowsCloseButton() {
			t.Fatalf("non-attention variant %d must never show close button", v)
		}
	}

	st := DefaultPetSettings()
	st.GeekCompanionEnabled, st.ShowStatusPill, st.ShowSpeechBubble = true, false, true

	idleVM := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "IDLE", Badge: "待命"}, HUDBuildOptions{})
	if idleVM.IsVisible() || idleVM.Variant != HUDVariantHidden || idleVM.ShowsCloseButton() {
		t.Fatalf("IDLE with ShowStatusPill=false must yield HUDVariantHidden, got %+v", idleVM)
	}

	workVM := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "CODING", Badge: "编码中", SpeechText: "在改代码…"}, HUDBuildOptions{})
	if !workVM.IsVisible() || workVM.Variant != HUDVariantBubble || !workVM.ShowBubbleDot || workVM.PillText != "" {
		t.Fatalf("CODING with speech must show HUDVariantBubble with status dot and omit pill, got %+v", workVM)
	}

	thinkBub := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "THINKING", Badge: "思考中", ThinkingText: "梳理状态机"}, HUDBuildOptions{})
	if thinkBub.Variant != HUDVariantBubble || !thinkBub.ShowBubbleDot || !strings.HasPrefix(thinkBub.BubbleText, "思考：") {
		t.Fatalf("THINKING with ThinkingText must render dotted bubble fallback, got %+v", thinkBub)
	}

	thinkPillOnly := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "THINKING", Badge: "思考中"}, HUDBuildOptions{})
	if !thinkPillOnly.IsVisible() || thinkPillOnly.Variant != HUDVariantPill || thinkPillOnly.ShowBubbleDot || thinkPillOnly.PillText != "思考中" {
		t.Fatalf("THINKING without speech must fall back to HUDVariantPill, got %+v", thinkPillOnly)
	}

	stOffBub := st
	stOffBub.ShowSpeechBubble = false
	workPillFallback := BuildHUDViewModel(RenderSnapshot{Settings: stOffBub, Status: "THINKING", Badge: "思考中", SpeechText: "正在整理思路..."}, HUDBuildOptions{})
	if workPillFallback.Variant != HUDVariantPill || workPillFallback.ShowBubbleDot {
		t.Fatalf("THINKING with ShowSpeechBubble=false must yield HUDVariantPill, got %+v", workPillFallback)
	}

	stIdlePill := st
	stIdlePill.ShowStatusPill = true
	idleCareVM := BuildHUDViewModel(RenderSnapshot{Settings: stIdlePill, Status: "IDLE", Badge: "待命", SpeechText: "喝口水休息一下"}, HUDBuildOptions{})
	if idleCareVM.Variant != HUDVariantBubble || idleCareVM.ShowBubbleDot {
		t.Fatalf("IDLE care speech must yield HUDVariantBubble without work status dot, got %+v", idleCareVM)
	}
	idleOnlyPill := BuildHUDViewModel(RenderSnapshot{Settings: stIdlePill, Status: "IDLE", Badge: "待命"}, HUDBuildOptions{})
	if idleOnlyPill.Variant != HUDVariantPill || idleOnlyPill.PillText != "待命" {
		t.Fatalf("IDLE without speech when ShowStatusPill=true must yield HUDVariantPill, got %+v", idleOnlyPill)
	}

	attnSnap := RenderSnapshot{
		Settings: stOffBub,
		Status:   "ATTENTION",
		Badge:    "待确认",
		Attention: AttentionCardState{
			Visible: true, Revision: 7, ClientID: "claude-code", AlertLevel: "terracotta",
			Title: "Claude Code · 待确认", Summary: "请求执行：rm -rf dist/build", QueueExtra: 2,
		},
	}
	attnVM := BuildHUDViewModel(attnSnap, HUDBuildOptions{Platform: "darwin"})
	if !attnVM.IsVisible() || !attnVM.IsAttention() || attnVM.Variant != HUDVariantAttention || !attnVM.ShowsCloseButton() {
		t.Fatalf("ATTENTION unlocked must yield HUDVariantAttention with ShowsCloseButton()=true, got %+v", attnVM)
	}
	if attnVM.Title != "Claude Code · 待确认 (+2)" {
		t.Fatalf("unexpected queue title: %q", attnVM.Title)
	}
	if strings.Contains(attnVM.Body, "批准") || strings.Contains(attnVM.Body, "拒绝") {
		t.Fatalf("attention card must never embed approve/reject buttons: %q", attnVM.Body)
	}

	stMuted := st
	stMuted.GeekCompanionEnabled = false
	attnSnap.Settings = stMuted
	if vm := BuildHUDViewModel(attnSnap, HUDBuildOptions{}); vm.IsVisible() || vm.Variant != HUDVariantHidden {
		t.Fatalf("GeekCompanionEnabled=false must mute external attention/working HUD, got %+v", vm)
	}
	careSnap := RenderSnapshot{Settings: stMuted, Status: "IDLE", SpeechText: "喝口水休息一下"}
	if vm := BuildHUDViewModel(careSnap, HUDBuildOptions{}); vm.Variant != HUDVariantBubble || vm.ShowBubbleDot {
		t.Fatalf("GeekCompanionEnabled=false should still allow local care speech as HUDVariantBubble, got %+v", vm)
	}
}

func TestHUDPlacementHeadAnchorAndTopEdgeShift(t *testing.T) {
	// 模拟精灵图顶部存在大量透明留白（CatTop=540 远高于真实猫耳顶 HeadTopY=600）：
	// 气泡必须紧贴真实猫耳顶 HeadTopY - 6，而不是悬在透明画布顶边上方。
	normal := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: 800, HeadTopY: 600, CatLeft: 740, CatTop: 540, CatRight: 860, CatBottom: 740,
		WorkLeft: 0, WorkTop: 25, WorkRight: 1440, WorkBottom: 860, Width: 180, Height: 40, IsAttention: false,
	})
	if normal.Side != HUDPlaceAbove || normal.HeadroomBaselinePt != HUDNormalHeadroomPt || !normal.ShowTail {
		t.Fatalf("expected normal HUD above head with tail, got %+v", normal)
	}
	if normal.Y != 554 || normal.Y+normal.Height != 594 {
		t.Fatalf("expected normal bubble anchored 6pt above real HeadTopY(600) -> Y=554, got %+v", normal)
	}

	attn := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: 800, HeadTopY: 600, CatLeft: 740, CatTop: 540, CatRight: 860, CatBottom: 740,
		WorkLeft: 0, WorkTop: 25, WorkRight: 1440, WorkBottom: 860, Width: 210, Height: 76, IsAttention: true,
	})
	if attn.Side != HUDPlaceAbove || attn.ShowTail || attn.Y != 516 {
		t.Fatalf("expected attention card anchored 8pt above real HeadTopY(600) -> Y=516, got %+v", attn)
	}

	// HeadTopY 异常越界（如未初始化的 0）时自动回退到 CatTop
	fallback := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: 800, HeadTopY: 0, CatLeft: 740, CatTop: 590, CatRight: 860, CatBottom: 740,
		WorkLeft: 0, WorkTop: 25, WorkRight: 1440, WorkBottom: 860, Width: 180, Height: 40, IsAttention: false,
	})
	if fallback.Side != HUDPlaceAbove || fallback.Y != 544 {
		t.Fatalf("out-of-range HeadTopY must fall back to CatTop(590) -> Y=544, got %+v", fallback)
	}

	topClamped := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: 1200, HeadTopY: 42, CatLeft: 1140, CatTop: 38, CatRight: 1260, CatBottom: 180,
		WorkLeft: 0, WorkTop: 25, WorkRight: 1440, WorkBottom: 860, Width: 232, Height: 82, IsAttention: true,
	})
	if topClamped.Side != HUDPlaceLeft || topClamped.HeadroomBaselinePt != HUDAttentionHeadroomPt || topClamped.ShowTail {
		t.Fatalf("near top edge with wider left space must shift left without tail, got %+v", topClamped)
	}
	if topClamped.X+topClamped.Width > 1140 || topClamped.Y < 25 {
		t.Fatalf("shifted card overlaps cat or clips top work area: %+v", topClamped)
	}
}

func TestHUDTrackerLockCollapseFallbackAndChimeGate(t *testing.T) {
	tr := &HUDTracker{}
	t0 := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	st := DefaultPetSettings()
	st.GeekCompanionEnabled, st.SoundOn, st.ClickThroughLocked = true, true, true
	rs := RenderSnapshot{
		Settings: st, Status: "ATTENTION", ShouldChime: true,
		Attention: AttentionCardState{Visible: true, Revision: 11, ClientID: "cursor", AlertLevel: "amber", Summary: "等待确认终端操作"},
	}

	vm0, chime0, entr0 := tr.Eval(rs, t0, "windows", false)
	if vm0.Variant != HUDVariantAttention || !chime0 || !entr0 || !vm0.Animating || vm0.ShowsCloseButton() || !vm0.ClickThrough || vm0.CollapsedToPill {
		t.Fatalf("initial locked attention mismatch: vm=%+v chime=%v entr=%v", vm0, chime0, entr0)
	}
	if vm0.UnlockHint != HUDUnlockHintWindows {
		t.Fatalf("want windows unlock hint, got %q", vm0.UnlockHint)
	}
	if _, chimeAgain, entrAgain := tr.Eval(rs, t0.Add(100*time.Millisecond), "windows", false); chimeAgain || entrAgain {
		t.Fatalf("same revision must not replay chime or re-trigger entrance")
	}

	if !tr.PollDue(rs, t0.Add(21*time.Second)) {
		t.Fatalf("PollDue should signal after 20s click-through lock")
	}
	vm20, _, _ := tr.Eval(rs, t0.Add(21*time.Second), "darwin", true)
	if vm20.Variant != HUDVariantAttention || !vm20.CollapsedToPill || vm20.ShowsCloseButton() || vm20.Body != "" || vm20.UnlockHint != HUDUnlockHintDarwin {
		t.Fatalf("after 20s lock must collapse to compact pill with darwin unlock hint, got %+v", vm20)
	}

	rs.Settings.ClickThroughLocked = false
	vmUnlocked, _, _ := tr.Eval(rs, t0.Add(22*time.Second), "darwin", true)
	if vmUnlocked.Variant != HUDVariantAttention || vmUnlocked.CollapsedToPill || !vmUnlocked.ShowsCloseButton() || vmUnlocked.ClickThrough {
		t.Fatalf("unlocking must immediately restore full card and close button, got %+v", vmUnlocked)
	}

	tr.NotifyActivateFailed(11, t0.Add(23*time.Second))
	vmFail, _, _ := tr.Eval(rs, t0.Add(24*time.Second), "darwin", false)
	if vmFail.Body != HUDFallbackNoticeText || !vmFail.IsVisible() || vmFail.Variant != HUDVariantAttention {
		t.Fatalf("failed activation must show 3s fallback tip without swallowing reminder, got %+v", vmFail)
	}
	if !tr.PollDue(rs, t0.Add(26*time.Second)) {
		t.Fatalf("PollDue should trigger when 3s fallback expires")
	}
	vmRestored, _, _ := tr.Eval(rs, t0.Add(26*time.Second+time.Millisecond), "darwin", false)
	if vmRestored.Body == HUDFallbackNoticeText || !strings.Contains(vmRestored.Body, "等待确认") {
		t.Fatalf("after 3s fallback tip must restore original summary, got %+v", vmRestored)
	}
}

func TestResolveHostActivationTargets(t *testing.T) {
	tMac := ResolveHostActivationTargets(AttentionCardState{
		TargetPID: 4321, TargetBundleID: "com.googlecode.iterm2", TermProgram: "iTerm.app", ClientID: "claude-code",
	})
	if tMac.TargetPID != 4321 || len(tMac.DarwinBundleIDs) == 0 || tMac.DarwinBundleIDs[0] != "com.googlecode.iterm2" {
		t.Fatalf("unexpected macOS host targets: %+v", tMac)
	}
	tWin := ResolveHostActivationTargets(AttentionCardState{
		TermProgram: "wt", ClientID: "codex",
	})
	if len(tWin.WindowsExes) == 0 || !strings.EqualFold(tWin.WindowsExes[0], "WindowsTerminal.exe") {
		t.Fatalf("unexpected windows host targets: %+v", tWin)
	}
	tQoder := ResolveHostActivationTargets(AttentionCardState{ClientID: "qoder"})
	if !containsString(tQoder.DarwinBundleIDs, "com.qoder.app") || !containsString(tQoder.WindowsExes, "Qoder.exe") {
		t.Fatalf("qoder host mapping mismatch: %+v", tQoder)
	}
}

func containsString(items []string, want string) bool {
	for _, it := range items {
		if it == want {
			return true
		}
	}
	return false
}

func TestSmoothedHeadYPhysicalSnapAndLieDownConvergence(t *testing.T) {
	at := &SpriteAtlas{
		Cols: 8, Rows: 11, PhysCols: 8, PhysRows: 11, CellW: 192, CellH: 208,
		HasRead: true, HasSleep: true, HasHopCell: true, HasCustomHold: true,
		topYRatios: make([]float64, 88), bottomYRatios: make([]float64, 88),
		footYRatios: make([]float64, 88), footLeftRatios: make([]float64, 88),
		footRightRatios: make([]float64, 88), cellPhys: make([]int, 88),
		cellFlip: make([]bool, 88), cellNonEmpty: make([]bool, 88),
		rowValidCols: make([][]int, 11),
	}
	for i := range 88 {
		at.topYRatios[i], at.bottomYRatios[i], at.footYRatios[i] = 0.14, 0.94, 0.94
		at.footLeftRatios[i], at.footRightRatios[i], at.cellPhys[i], at.cellNonEmpty[i] = 0.25, 0.75, i, true
	}
	// Row 6 (sleep) & Row 8 (read) lie much lower in the cell (topYRatio = 0.45)
	for c := range 8 {
		at.topYRatios[6*8+c] = 0.45
		at.topYRatios[8*8+c] = 0.45
	}
	act := NewCatActor("test", at, 0, 0, 1440, 860, 1.0, 900, false)
	p0 := act.CurrentPoseMode(1.0, "daily", false)
	raw0 := p0.DrawTop + float64(p0.DrawH)*0.14
	if p0.HeadTopY != raw0 {
		t.Fatalf("initial pose must snap to raw headY %.2f, got %.2f", raw0, p0.HeadTopY)
	}

	// 1. Physical motion (StateHeld / StateAirborne) must track immediately with zero lag
	act.State = StateHeld
	act.HoldX, act.HoldY = 900, 320
	pHeld := act.CurrentPoseMode(1.1, "daily", false)
	wantHeld := pHeld.DrawTop + float64(pHeld.DrawH)*0.14
	if pHeld.HeadTopY != wantHeld {
		t.Fatalf("StateHeld must snap immediately without lag: want %.2f, got %.2f", wantHeld, pHeld.HeadTopY)
	}
	act.State = StateAirborne
	act.Y = 580
	pAir := act.CurrentPoseMode(1.2, "daily", false)
	wantAir := pAir.DrawTop + float64(pAir.DrawH)*0.14
	if pAir.HeadTopY != wantAir {
		t.Fatalf("StateAirborne must snap immediately without lag: want %.2f, got %.2f", wantAir, pAir.HeadTopY)
	}

	// 2. snapSteadyAtFloor resets HasInitHeadY so teleport back to floor never rebounds
	act.snapSteadyAtFloor(900)
	if act.HasInitHeadY {
		t.Fatalf("snapSteadyAtFloor must clear HasInitHeadY")
	}
	pFloor := act.CurrentPoseMode(1.3, "daily", false)
	wantFloor := pFloor.DrawTop + float64(pFloor.DrawH)*0.14
	if pFloor.HeadTopY != wantFloor {
		t.Fatalf("after snapSteadyAtFloor must snap cleanly: want %.2f, got %.2f", wantFloor, pFloor.HeadTopY)
	}

	// 3. Sitting -> Napping (41pt drop) must stay dirty until converged instead of freezing after 3 frames
	act.State = StateNapping
	act.MarkDirty()
	var lastPose PetPose
	for i := 0; i < 15; i++ {
		act.Step(1.0/60.0, 2.0+float64(i)/60.0, "off", "quiet")
		if act.IsVisuallyDirty() {
			lastPose = act.CurrentPoseMode(2.0+float64(i)/60.0, "quiet", false)
		}
	}
	wantNap := lastPose.DrawTop + float64(lastPose.DrawH)*0.45
	if diff := lastPose.HeadTopY - wantNap; diff < -2.0 || diff > 2.0 {
		t.Fatalf("sitting->napping must converge smoothly to %.2f, stuck at %.2f (diff %.2f)", wantNap, lastPose.HeadTopY, diff)
	}

	// 4. Once converged on floor, idle breathing must allow settledFrames to clear dirtyFlag
	settled := false
	for i := 0; i < 12; i++ {
		now := 5.0 + float64(i)/60.0
		act.Step(1.0/60.0, now, "off", "quiet")
		if act.IsVisuallyDirty() {
			_ = act.CurrentPoseMode(now, "quiet", false)
		} else {
			settled = true
			break
		}
	}
	if !settled {
		t.Fatalf("idle breathing after headY convergence must settle cleanly (not stay permanently dirty)")
	}
}
