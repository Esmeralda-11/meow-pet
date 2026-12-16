package main

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"
)

type HUDMode int

const (
	HUDModeNone HUDMode = iota
	HUDModeNormal
	HUDModeAttention
)

const (
	HUDNormalHeadroomPt    = 118.0
	HUDAttentionHeadroomPt = 144.0
	HUDMaxBodyRunes        = 28
	HUDLockCollapseAfter   = 20 * time.Second
	HUDFallbackTipDuration = 3 * time.Second
	HUDEntranceDuration    = 800 * time.Millisecond
	HUDFallbackNoticeText  = "请切回运行它的终端窗口确认（点 × 关闭）"
	HUDUnlockHintDarwin    = "⌥⇧W 解锁可点"
	HUDUnlockHintWindows   = "Alt+Shift+W 解锁"
)

type HUDColorRGB struct{ R, G, B uint8 }

func (c HUDColorRGB) Hex() string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }

type HUDAttentionPalette struct {
	IsDark                bool
	AlertLevel            string
	Bg, Border, Dot, Text HUDColorRGB
}

func MorandiAttentionPalette(alertLevel string, isDark bool) HUDAttentionPalette {
	if strings.EqualFold(strings.TrimSpace(alertLevel), "terracotta") {
		if isDark {
			return HUDAttentionPalette{
				IsDark:     true,
				AlertLevel: "terracotta",
				Bg:         HUDColorRGB{0x2D, 0x1E, 0x1D},
				Border:     HUDColorRGB{0xD4, 0x7A, 0x72},
				Dot:        HUDColorRGB{0xE0, 0x89, 0x80},
				Text:       HUDColorRGB{0xF5, 0xE8, 0xE7},
			}
		}
		return HUDAttentionPalette{
			IsDark:     false,
			AlertLevel: "terracotta",
			Bg:         HUDColorRGB{0xFC, 0xF3, 0xF2},
			Border:     HUDColorRGB{0xA6, 0x52, 0x52},
			Dot:        HUDColorRGB{0xC8, 0x5A, 0x4A},
			Text:       HUDColorRGB{0x33, 0x1B, 0x1A},
		}
	}
	if isDark {
		return HUDAttentionPalette{
			IsDark:     true,
			AlertLevel: "amber",
			Bg:         HUDColorRGB{0x2B, 0x22, 0x18},
			Border:     HUDColorRGB{0xD9, 0x9B, 0x52},
			Dot:        HUDColorRGB{0xE5, 0xA9, 0x5C},
			Text:       HUDColorRGB{0xF4, 0xEC, 0xE2},
		}
	}
	return HUDAttentionPalette{
		IsDark:     false,
		AlertLevel: "amber",
		Bg:         HUDColorRGB{0xFD, 0xF7, 0xEF},
		Border:     HUDColorRGB{0xB8, 0x73, 0x2E},
		Dot:        HUDColorRGB{0xD9, 0x8A, 0x36},
		Text:       HUDColorRGB{0x2E, 0x24, 0x19},
	}
}

type HUDBuildOptions struct {
	Now, FallbackUntil              time.Time
	Platform                        string
	IsDark, HasEntrance             bool
	LockedDuration, EntranceElapsed time.Duration
	FallbackRev                     uint64
}

type HUDViewModel struct {
	Mode                                                                         HUDMode
	Visible, ShowAttention, ShowPill, ShowBubble, ShowBubbleDot, ShowCloseButton bool
	CollapsedToPill, ClickThrough, Animating                                     bool
	EntranceProgress                                                             float64
	Revision                                                                     uint64
	AlertLevel, Title, Body, UnlockHint, PillText, BubbleText                    string
	Palette                                                                      HUDAttentionPalette
	PillDot                                                                      HUDColorRGB
}

func unlockHintForPlatform(platform string) string {
	p := firstNonEmpty(strings.ToLower(strings.TrimSpace(platform)), runtime.GOOS)
	if p == "windows" {
		return HUDUnlockHintWindows
	}
	return HUDUnlockHintDarwin
}

func collapseSpaces(s string) string { return strings.Join(strings.Fields(strings.TrimSpace(s)), " ") }

func formatAttentionTitle(att AttentionCardState) string {
	base := strings.TrimSpace(att.Title)
	if base == "" {
		base = companionClientTitle(normalizeCompanionClientID(att.ClientID)) + " · 待确认"
	} else if !strings.Contains(base, "待确认") {
		base += " · 待确认"
	}
	if att.QueueExtra > 0 && !strings.Contains(base, "(+") {
		base = fmt.Sprintf("%s (+%d)", base, att.QueueExtra)
	}
	return base
}

func BuildHUDViewModel(rs RenderSnapshot, opts HUDBuildOptions) HUDViewModel {
	st, normSt := rs.Settings, normalizeStatus(rs.Status)
	dr, dg, db := statusDotRGBForTheme(normSt, rs.Attention.AlertLevel, opts.IsDark)
	pillDot := HUDColorRGB{dr, dg, db}

	if !st.GeekCompanionEnabled {
		bubble := ""
		if st.ShowSpeechBubble && normSt == "IDLE" && !rs.Attention.Visible {
			bubble = clipCompanionRunes(collapseSpaces(rs.SpeechText), 64)
		}
		if bubble == "" {
			return HUDViewModel{Mode: HUDModeNone, ClickThrough: true, PillDot: pillDot}
		}
		return HUDViewModel{
			Mode:         HUDModeNormal,
			Visible:      true,
			ShowBubble:   true,
			ClickThrough: true,
			BubbleText:   bubble,
			PillDot:      pillDot,
		}
	}

	if rs.Attention.Visible || normSt == "ATTENTION" {
		pal := MorandiAttentionPalette(rs.Attention.AlertLevel, opts.IsDark)
		rawBody := firstNonEmpty(
			collapseSpaces(rs.Attention.Summary),
			collapseSpaces(rs.SpeechText),
			"等待你在终端或编辑器中确认操作",
		)
		body := clipCompanionRunes(rawBody, HUDMaxBodyRunes)
		if opts.FallbackRev > 0 && opts.FallbackRev == rs.Attention.Revision && !opts.Now.IsZero() && opts.Now.Before(opts.FallbackUntil) {
			body = HUDFallbackNoticeText
		}
		locked := st.ClickThroughLocked
		collapsed := locked && opts.LockedDuration >= HUDLockCollapseAfter
		if collapsed {
			body = ""
		}
		animating, prog := false, 1.0
		if opts.HasEntrance && opts.EntranceElapsed >= 0 && opts.EntranceElapsed < HUDEntranceDuration {
			animating = true
			prog = clampFloat(float64(opts.EntranceElapsed)/float64(HUDEntranceDuration), 0.0, 1.0)
		}
		unlockHint := ""
		if locked {
			unlockHint = unlockHintForPlatform(opts.Platform)
		}
		return HUDViewModel{
			Mode:             HUDModeAttention,
			Visible:          true,
			ShowAttention:    true,
			ShowCloseButton:  !locked && !collapsed,
			CollapsedToPill:  collapsed,
			ClickThrough:     locked,
			Animating:        animating,
			EntranceProgress: prog,
			Revision:         rs.Attention.Revision,
			AlertLevel:       pal.AlertLevel,
			Title:            formatAttentionTitle(rs.Attention),
			Body:             body,
			UnlockHint:       unlockHint,
			Palette:          pal,
			PillDot:          pal.Dot,
		}
	}

	hasWorkStatus := isActiveWork(normSt) || normSt == "DONE" || normSt == "ERROR"
	bubbleText := ""
	if st.ShowSpeechBubble {
		raw := collapseSpaces(rs.SpeechText)
		if raw == "" && strings.TrimSpace(rs.ThinkingText) != "" && isActiveWork(normSt) {
			raw = "思考：" + collapseSpaces(rs.ThinkingText)
		}
		bubbleText = clipCompanionRunes(raw, 64)
	}
	if bubbleText != "" {
		return HUDViewModel{
			Mode:          HUDModeNormal,
			Visible:       true,
			ShowBubble:    true,
			ShowBubbleDot: hasWorkStatus,
			ClickThrough:  true,
			BubbleText:    bubbleText,
			PillDot:       pillDot,
		}
	}
	showPill := st.ShowStatusPill || hasWorkStatus
	pillText := ""
	if showPill {
		pillText = clipCompanionRunes(firstNonEmpty(strings.TrimSpace(rs.Badge), defaultBadgeForStatus(normSt)), 18)
	}
	if pillText == "" {
		return HUDViewModel{Mode: HUDModeNone, ClickThrough: true, PillDot: pillDot}
	}
	return HUDViewModel{
		Mode:         HUDModeNormal,
		Visible:      true,
		ShowPill:     true,
		ClickThrough: true,
		PillText:     pillText,
		PillDot:      pillDot,
	}
}

type HUDChimeGate struct{ lastChimedRev uint64 }

func (g *HUDChimeGate) ShouldPlay(rs RenderSnapshot) bool {
	if !rs.Settings.GeekCompanionEnabled || !rs.Settings.SoundOn || !rs.ShouldChime || !rs.Attention.Visible {
		return false
	}
	if rs.Attention.Revision == 0 || rs.Attention.Revision == g.lastChimedRev {
		return false
	}
	g.lastChimedRev = rs.Attention.Revision
	return true
}

type HUDTracker struct {
	mu                                     sync.Mutex
	chimeGate                              HUDChimeGate
	locked, lockCollapsed, fallbackActive  bool
	lockedAt, fallbackUntil, attnEnteredAt time.Time
	fallbackRev, shownAttnRev              uint64
}

func (t *HUDTracker) NotifyActivateFailed(revision uint64, now time.Time) {
	if revision == 0 {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.Lock()
	t.fallbackRev, t.fallbackUntil, t.fallbackActive = revision, now.Add(HUDFallbackTipDuration), true
	t.mu.Unlock()
}

func (t *HUDTracker) IsAnimating(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := now.Sub(t.attnEnteredAt)
	return t.shownAttnRev != 0 && !t.attnEnteredAt.IsZero() && d >= 0 && d < (HUDEntranceDuration+50*time.Millisecond)
}

func (t *HUDTracker) PollDue(rs RenderSnapshot, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	due := false
	if t.fallbackActive && !now.Before(t.fallbackUntil) {
		t.fallbackActive, t.fallbackRev, t.fallbackUntil, due = false, 0, time.Time{}, true
	}
	if rs.Settings.ClickThroughLocked && t.locked && !t.lockedAt.IsZero() && !t.lockCollapsed && now.Sub(t.lockedAt) >= HUDLockCollapseAfter {
		due = true
	}
	return due
}

func (t *HUDTracker) Eval(rs RenderSnapshot, now time.Time, platform string, isDark bool) (HUDViewModel, bool, bool) {
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	var lockedDur time.Duration
	if rs.Settings.ClickThroughLocked {
		if !t.locked || t.lockedAt.IsZero() {
			t.locked, t.lockedAt, t.lockCollapsed = true, now, false
		}
		lockedDur = now.Sub(t.lockedAt)
	} else {
		t.locked, t.lockedAt, t.lockCollapsed = false, time.Time{}, false
	}
	if t.fallbackRev != 0 && !now.Before(t.fallbackUntil) {
		t.fallbackRev, t.fallbackUntil, t.fallbackActive = 0, time.Time{}, false
	}

	inAttn := rs.Settings.GeekCompanionEnabled && (rs.Attention.Visible || normalizeStatus(rs.Status) == "ATTENTION")
	triggerEntrance, hasEntrance := false, false
	var entranceElapsed time.Duration
	if inAttn && rs.Attention.Revision > 0 {
		if rs.Attention.Revision != t.shownAttnRev {
			t.shownAttnRev, t.attnEnteredAt, triggerEntrance = rs.Attention.Revision, now, true
		}
		hasEntrance, entranceElapsed = true, now.Sub(t.attnEnteredAt)
	} else if !inAttn {
		t.shownAttnRev, t.attnEnteredAt = 0, time.Time{}
	}

	vm := BuildHUDViewModel(rs, HUDBuildOptions{
		Now:             now,
		FallbackUntil:   t.fallbackUntil,
		Platform:        platform,
		IsDark:          isDark,
		HasEntrance:     hasEntrance,
		LockedDuration:  lockedDur,
		EntranceElapsed: entranceElapsed,
		FallbackRev:     t.fallbackRev,
	})
	t.lockCollapsed = vm.CollapsedToPill
	return vm, t.chimeGate.ShouldPlay(rs), triggerEntrance
}

type HUDPlacementSide string

const (
	HUDPlaceAbove HUDPlacementSide = "above"
	HUDPlaceLeft  HUDPlacementSide = "left"
	HUDPlaceRight HUDPlacementSide = "right"
)

type HUDPlacementInput struct {
	HeadX, HeadTopY                          float64
	CatLeft, CatTop, CatRight, CatBottom     float64
	WorkLeft, WorkTop, WorkRight, WorkBottom float64
	Width, Height                            float64
	IsAttention                              bool
}

type HUDPlacement struct {
	X, Y, Width, Height float64
	Side                HUDPlacementSide
	TailX               float64
	ShowTail            bool
	HeadroomBaselinePt  float64
}

func ComputeHUDPlacement(in HUDPlacementInput) HUDPlacement {
	baseline := HUDNormalHeadroomPt
	if in.IsAttention {
		baseline = HUDAttentionHeadroomPt
	}
	w := in.Width
	if w <= 0 {
		if in.IsAttention {
			w = 210.0
		} else {
			w = 160.0
		}
	}
	h := in.Height
	if h <= 0 {
		if in.IsAttention {
			h = 76.0
		} else {
			h = 38.0
		}
	}
	wl, wt := in.WorkLeft, in.WorkTop
	wr := wl + 1440.0
	if in.WorkRight > wl {
		wr = in.WorkRight
	}
	wb := wt + 860.0
	if in.WorkBottom > wt {
		wb = in.WorkBottom
	}
	catL, catR := in.CatLeft, in.CatRight
	if catR <= catL {
		catL, catR = in.HeadX-48.0, in.HeadX+48.0
	}
	catT, catB := in.CatTop, in.CatBottom
	if catB <= catT {
		catT, catB = in.HeadTopY, in.HeadTopY+120.0
	}
	anchorTop := math.Min(in.HeadTopY, catT)
	const edgePad, gapAbove, gapSide = 8.0, 8.0, 10.0
	minX, maxX := wl+edgePad, math.Max(wl+edgePad, wr-edgePad-w)
	minY, maxY := wt+edgePad, math.Max(wt+edgePad, wb-edgePad-h)

	if aboveY := anchorTop - gapAbove - h; aboveY >= minY {
		px := clampFloat(math.Round(in.HeadX-w*0.5), minX, maxX)
		py := clampFloat(math.Round(aboveY), minY, maxY)
		tailX := clampFloat(math.Round(in.HeadX-px), 16.0, math.Max(16.0, w-16.0))
		return HUDPlacement{px, py, w, h, HUDPlaceAbove, tailX, !in.IsAttention, baseline}
	}
	side, sx := HUDPlaceRight, clampFloat(math.Round(catR+gapSide), minX, maxX)
	if (catL - wl) > (wr - catR) {
		side, sx = HUDPlaceLeft, clampFloat(math.Round(catL-gapSide-w), minX, maxX)
	}
	return HUDPlacement{sx, clampFloat(math.Round(anchorTop+4.0), minY, maxY), w, h, side, w * 0.5, false, baseline}
}

type HostActivationTargets struct {
	TargetPID                    int
	DarwinBundleIDs, WindowsExes []string
}

var termHostRules = []struct {
	match           string
	macIDs, winExes []string
}{
	{"iterm", []string{"com.googlecode.iterm2"}, nil},
	{"apple_terminal", []string{"com.apple.Terminal"}, nil},
	{"terminal", []string{"com.apple.Terminal"}, nil},
	{"warp", []string{"dev.warp.Warp-Stable", "dev.warp.Warp"}, []string{"warp.exe"}},
	{"wezterm", []string{"com.github.wez.wezterm"}, []string{"wezterm-gui.exe"}},
	{"ghostty", []string{"com.mitchellh.ghostty"}, nil},
	{"alacritty", []string{"org.alacritty"}, []string{"alacritty.exe"}},
	{"kitty", []string{"net.kovidgoyal.kitty"}, nil},
	{"cursor", []string{"com.todesktop.230313mzl4w4u92", "com.cursor.Cursor"}, []string{"Cursor.exe"}},
	{"230313mzl4w4u92", []string{"com.todesktop.230313mzl4w4u92"}, []string{"Cursor.exe"}},
	{"vscode", []string{"com.microsoft.VSCode", "com.microsoft.VSCodeInsiders"}, []string{"Code.exe", "Code - Insiders.exe"}},
	{"antigravity", []string{"com.google.antigravity", "com.antigravity.app"}, []string{"Antigravity.exe"}},
	{"qoder", []string{"com.qoder.app", "com.qoder.ide", "com.alibaba.qoder"}, []string{"Qoder.exe"}},
	{"doubao", []string{"com.bot.pc.doubao", "com.bytedance.doubao"}, []string{"Doubao.exe"}},
	{"windowsterminal", nil, []string{"WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe"}},
	{"pwsh", nil, []string{"WindowsTerminal.exe", "pwsh.exe", "powershell.exe", "wt.exe"}},
	{"powershell", nil, []string{"WindowsTerminal.exe", "powershell.exe", "pwsh.exe", "wt.exe"}},
	{"cmd", nil, []string{"WindowsTerminal.exe", "cmd.exe", "wt.exe"}},
}

func ResolveHostActivationTargets(att AttentionCardState) HostActivationTargets {
	out := HostActivationTargets{TargetPID: att.TargetPID}
	seenMac, seenWin := map[string]bool{}, map[string]bool{}
	add := func(dst *[]string, seen map[string]bool, items ...string) {
		for _, raw := range items {
			if t := strings.TrimSpace(raw); t != "" && !seen[strings.ToLower(t)] {
				seen[strings.ToLower(t)] = true
				*dst = append(*dst, t)
			}
		}
	}
	if bid := strings.TrimSpace(att.TargetBundleID); bid != "" {
		add(&out.DarwinBundleIDs, seenMac, bid)
		for _, r := range termHostRules {
			if strings.Contains(strings.ToLower(bid), r.match) {
				add(&out.WindowsExes, seenWin, r.winExes...)
			}
		}
	}
	if tp := strings.ToLower(strings.TrimSpace(att.TermProgram)); tp != "" {
		if tp == "wt" || tp == "wt.exe" {
			add(&out.WindowsExes, seenWin, "WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe")
		} else if tp == "code" {
			add(&out.DarwinBundleIDs, seenMac, "com.microsoft.VSCode")
			add(&out.WindowsExes, seenWin, "Code.exe")
		}
		for _, r := range termHostRules {
			if strings.Contains(tp, r.match) {
				add(&out.DarwinBundleIDs, seenMac, r.macIDs...)
				add(&out.WindowsExes, seenWin, r.winExes...)
			}
		}
	}
	cid := strings.ToLower(strings.TrimSpace(att.ClientID))
	if cid != "" {
		cid = normalizeCompanionClientID(cid)
	}
	clientMap := map[string][2][]string{
		"cursor":      {{"com.todesktop.230313mzl4w4u92", "com.cursor.Cursor"}, {"Cursor.exe"}},
		"antigravity": {{"com.google.antigravity", "com.antigravity.app"}, {"Antigravity.exe"}},
		"qoder":       {{"com.qoder.app", "com.qoder.ide", "com.alibaba.qoder"}, {"Qoder.exe"}},
		"workbuddy":   {{"com.tencent.workbuddy", "com.workbuddy.app"}, {"WorkBuddy.exe"}},
		"doubao":      {{"com.bot.pc.doubao", "com.bytedance.doubao"}, {"Doubao.exe"}},
		"claude-code": {{"com.anthropic.claudefordesktop"}, {"Claude.exe"}},
		"codex":       {{"com.openai.codex"}, {"Codex.exe"}},
		"opencode":    {{"ai.opencode.app"}, {"OpenCode.exe"}},
	}
	if pair, ok := clientMap[cid]; ok {
		add(&out.DarwinBundleIDs, seenMac, pair[0]...)
		add(&out.WindowsExes, seenWin, pair[1]...)
		if cid == "claude-code" || cid == "codex" || cid == "opencode" {
			add(
				&out.DarwinBundleIDs,
				seenMac,
				"com.googlecode.iterm2",
				"dev.warp.Warp-Stable",
				"com.mitchellh.ghostty",
				"com.github.wez.wezterm",
				"com.apple.Terminal",
				"com.microsoft.VSCode",
				"com.todesktop.230313mzl4w4u92",
				"com.google.antigravity",
				"com.qoder.ide",
			)
			add(
				&out.WindowsExes,
				seenWin,
				"WindowsTerminal.exe",
				"wt.exe",
				"pwsh.exe",
				"powershell.exe",
				"cmd.exe",
				"Code.exe",
				"Cursor.exe",
				"Antigravity.exe",
				"Qoder.exe",
			)
		}
	}
	return out
}
