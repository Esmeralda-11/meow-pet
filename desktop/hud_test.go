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

func TestBuildHUDViewModelSwitchMatrix(t *testing.T) {
	st := DefaultPetSettings()
	st.GeekCompanionEnabled, st.ShowStatusPill, st.ShowSpeechBubble = true, false, true

	idleVM := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "IDLE", Badge: "待命"}, HUDBuildOptions{})
	if idleVM.Visible || idleVM.Mode != HUDModeNone || idleVM.ShowPill || idleVM.ShowBubble {
		t.Fatalf("IDLE with ShowStatusPill=false must show zero pill/bubble, got %+v", idleVM)
	}

	workVM := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "CODING", Badge: "编码中", SpeechText: "在改代码…"}, HUDBuildOptions{})
	if !workVM.Visible || workVM.Mode != HUDModeNormal || workVM.ShowPill || !workVM.ShowBubble || !workVM.ShowBubbleDot || workVM.PillText != "" {
		t.Fatalf("CODING with speech must show single bubble with status dot and hide lower pill, got %+v", workVM)
	}

	thinkPillOnly := BuildHUDViewModel(RenderSnapshot{Settings: st, Status: "THINKING", Badge: "思考中"}, HUDBuildOptions{})
	if !thinkPillOnly.Visible || thinkPillOnly.Mode != HUDModeNormal || !thinkPillOnly.ShowPill || thinkPillOnly.ShowBubble || thinkPillOnly.ShowBubbleDot || thinkPillOnly.PillText != "思考中" {
		t.Fatalf("THINKING without speech must fall back to single status pill, got %+v", thinkPillOnly)
	}

	stOffBub := st
	stOffBub.ShowSpeechBubble = false
	workPillFallback := BuildHUDViewModel(RenderSnapshot{Settings: stOffBub, Status: "THINKING", Badge: "思考中", SpeechText: "正在整理思路..."}, HUDBuildOptions{})
	if !workPillFallback.Visible || !workPillFallback.ShowPill || workPillFallback.ShowBubble || workPillFallback.ShowBubbleDot {
		t.Fatalf("THINKING with ShowSpeechBubble=false must show only status pill, got %+v", workPillFallback)
	}

	stIdlePill := st
	stIdlePill.ShowStatusPill = true
	idleCareVM := BuildHUDViewModel(RenderSnapshot{Settings: stIdlePill, Status: "IDLE", Badge: "待命", SpeechText: "喝口水休息一下"}, HUDBuildOptions{})
	if !idleCareVM.Visible || idleCareVM.ShowPill || !idleCareVM.ShowBubble || idleCareVM.ShowBubbleDot {
		t.Fatalf("IDLE care speech must hide idle pill and omit work status dot, got %+v", idleCareVM)
	}
	idleOnlyPill := BuildHUDViewModel(RenderSnapshot{Settings: stIdlePill, Status: "IDLE", Badge: "待命"}, HUDBuildOptions{})
	if !idleOnlyPill.Visible || !idleOnlyPill.ShowPill || idleOnlyPill.ShowBubble || idleOnlyPill.PillText != "待命" {
		t.Fatalf("IDLE without speech when ShowStatusPill=true must show single idle pill, got %+v", idleOnlyPill)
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
	if !attnVM.Visible || attnVM.Mode != HUDModeAttention || attnVM.ShowPill || !attnVM.ShowCloseButton {
		t.Fatalf("ATTENTION must keep single card visible even with ShowSpeechBubble=false and hide lower pill, got %+v", attnVM)
	}
	if attnVM.Title != "Claude Code · 待确认 (+2)" {
		t.Fatalf("unexpected queue title: %q", attnVM.Title)
	}
	if strings.Contains(attnVM.Body, "批准") || strings.Contains(attnVM.Body, "拒绝") {
		t.Fatalf("attention card must never embed approve/reject buttons: %q", attnVM.Body)
	}

	stMuted := st
	stMuted.GeekCompanionEnabled = false
	mutedAttn := BuildHUDViewModel(attnSnap, HUDBuildOptions{})
	_ = mutedAttn
	attnSnap.Settings = stMuted
	if vm := BuildHUDViewModel(attnSnap, HUDBuildOptions{}); vm.Visible || vm.Mode != HUDModeNone {
		t.Fatalf("GeekCompanionEnabled=false must mute external attention/working HUD, got %+v", vm)
	}
	careSnap := RenderSnapshot{Settings: stMuted, Status: "IDLE", SpeechText: "喝口水休息一下"}
	if vm := BuildHUDViewModel(careSnap, HUDBuildOptions{}); !vm.Visible || vm.ShowPill || !vm.ShowBubble {
		t.Fatalf("GeekCompanionEnabled=false should still allow local care speech when ShowSpeechBubble=true, got %+v", vm)
	}
}

func TestHUDPlacementHeadAnchorAndTopEdgeShift(t *testing.T) {
	normal := ComputeHUDPlacement(HUDPlacementInput{
		HeadX: 800, HeadTopY: 600, CatLeft: 740, CatTop: 590, CatRight: 860, CatBottom: 740,
		WorkLeft: 0, WorkTop: 25, WorkRight: 1440, WorkBottom: 860, Width: 180, Height: 40, IsAttention: false,
	})
	if normal.Side != HUDPlaceAbove || normal.HeadroomBaselinePt != HUDNormalHeadroomPt || !normal.ShowTail {
		t.Fatalf("expected normal HUD above head with tail, got %+v", normal)
	}
	if normal.Y < 25 || normal.Y+normal.Height > 590 {
		t.Fatalf("unexpected above Y=%v", normal.Y)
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
	if !chime0 || !entr0 || !vm0.Animating || vm0.ShowCloseButton || !vm0.ClickThrough || vm0.CollapsedToPill {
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
	if !vm20.CollapsedToPill || vm20.ShowCloseButton || vm20.UnlockHint != HUDUnlockHintDarwin {
		t.Fatalf("after 20s lock must collapse to compact pill with darwin unlock hint, got %+v", vm20)
	}

	rs.Settings.ClickThroughLocked = false
	vmUnlocked, _, _ := tr.Eval(rs, t0.Add(22*time.Second), "darwin", true)
	if vmUnlocked.CollapsedToPill || !vmUnlocked.ShowCloseButton || vmUnlocked.ClickThrough {
		t.Fatalf("unlocking must immediately restore full card and close button, got %+v", vmUnlocked)
	}

	tr.NotifyActivateFailed(11, t0.Add(23*time.Second))
	vmFail, _, _ := tr.Eval(rs, t0.Add(24*time.Second), "darwin", false)
	if vmFail.Body != HUDFallbackNoticeText || !vmFail.Visible {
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
