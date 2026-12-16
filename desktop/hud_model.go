package main

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"
)

type HUDRenderVariant int

const (
	HUDVariantHidden HUDRenderVariant = iota
	HUDVariantPill
	HUDVariantBubble
	HUDVariantAttention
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
	terra := strings.EqualFold(strings.TrimSpace(alertLevel), "terracotta")
	switch {
	case terra && isDark:
		return HUDAttentionPalette{true, "terracotta", HUDColorRGB{0x2D, 0x1E, 0x1D}, HUDColorRGB{0xD4, 0x7A, 0x72}, HUDColorRGB{0xE0, 0x89, 0x80}, HUDColorRGB{0xF5, 0xE8, 0xE7}}
	case terra:
		return HUDAttentionPalette{false, "terracotta", HUDColorRGB{0xFC, 0xF3, 0xF2}, HUDColorRGB{0xA6, 0x52, 0x52}, HUDColorRGB{0xC8, 0x5A, 0x4A}, HUDColorRGB{0x33, 0x1B, 0x1A}}
	case isDark:
		return HUDAttentionPalette{true, "amber", HUDColorRGB{0x2B, 0x22, 0x18}, HUDColorRGB{0xD9, 0x9B, 0x52}, HUDColorRGB{0xE5, 0xA9, 0x5C}, HUDColorRGB{0xF4, 0xEC, 0xE2}}
	default:
		return HUDAttentionPalette{false, "amber", HUDColorRGB{0xFD, 0xF7, 0xEF}, HUDColorRGB{0xB8, 0x73, 0x2E}, HUDColorRGB{0xD9, 0x8A, 0x36}, HUDColorRGB{0x2E, 0x24, 0x19}}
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
	Variant                                                 HUDRenderVariant
	ShowBubbleDot, CollapsedToPill, ClickThrough, Animating bool
	EntranceProgress                                        float64
	Revision                                                uint64
	AlertLevel, Title, Body, UnlockHint                     string
	PillText, BubbleText                                    string
	Palette                                                 HUDAttentionPalette
	PillDot                                                 HUDColorRGB
}

func (vm HUDViewModel) IsVisible() bool   { return vm.Variant != HUDVariantHidden }
func (vm HUDViewModel) IsAttention() bool { return vm.Variant == HUDVariantAttention }
func (vm HUDViewModel) ShowsCloseButton() bool {
	return vm.Variant == HUDVariantAttention && !vm.ClickThrough && !vm.CollapsedToPill
}

func unlockHintForPlatform(platform string) string {
	if firstNonEmpty(strings.ToLower(strings.TrimSpace(platform)), runtime.GOOS) == "windows" {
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
		return fmt.Sprintf("%s (+%d)", base, att.QueueExtra)
	}
	return base
}

func BuildHUDViewModel(rs RenderSnapshot, opts HUDBuildOptions) HUDViewModel {
	st, normSt := rs.Settings, normalizeStatus(rs.Status)
	dr, dg, db := statusDotRGBForTheme(normSt, rs.Attention.AlertLevel, opts.IsDark)
	pillDot := HUDColorRGB{dr, dg, db}
	hiddenVM := HUDViewModel{Variant: HUDVariantHidden, ClickThrough: true, PillDot: pillDot}

	if !st.GeekCompanionEnabled {
		if st.ShowSpeechBubble && normSt == "IDLE" && !rs.Attention.Visible {
			if bubble := clipCompanionRunes(collapseSpaces(rs.SpeechText), 64); bubble != "" {
				return HUDViewModel{Variant: HUDVariantBubble, ClickThrough: true, BubbleText: bubble, PillDot: pillDot}
			}
		}
		return hiddenVM
	}

	if rs.Attention.Visible || normSt == "ATTENTION" {
		pal := MorandiAttentionPalette(rs.Attention.AlertLevel, opts.IsDark)
		rawBody := firstNonEmpty(collapseSpaces(rs.Attention.Summary), collapseSpaces(rs.SpeechText), "等待你在终端或编辑器中确认操作")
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
			Variant: HUDVariantAttention, CollapsedToPill: collapsed, ClickThrough: locked,
			Animating: animating, EntranceProgress: prog, Revision: rs.Attention.Revision,
			AlertLevel: pal.AlertLevel, Title: formatAttentionTitle(rs.Attention),
			Body: body, UnlockHint: unlockHint, Palette: pal, PillDot: pal.Dot,
		}
	}

	hasWorkStatus := isActiveWork(normSt) || normSt == "DONE" || normSt == "ERROR"
	if st.ShowSpeechBubble {
		raw := collapseSpaces(rs.SpeechText)
		if raw == "" && strings.TrimSpace(rs.ThinkingText) != "" && isActiveWork(normSt) {
			raw = "思考：" + collapseSpaces(rs.ThinkingText)
		}
		if bubbleText := clipCompanionRunes(raw, 64); bubbleText != "" {
			return HUDViewModel{
				Variant: HUDVariantBubble, ShowBubbleDot: hasWorkStatus,
				ClickThrough: true, BubbleText: bubbleText, PillDot: pillDot,
			}
		}
	}
	if st.ShowStatusPill || hasWorkStatus {
		if pillText := clipCompanionRunes(firstNonEmpty(strings.TrimSpace(rs.Badge), defaultBadgeForStatus(normSt)), 18); pillText != "" {
			return HUDViewModel{Variant: HUDVariantPill, ClickThrough: true, PillText: pillText, PillDot: pillDot}
		}
	}
	return hiddenVM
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
		Now: now, FallbackUntil: t.fallbackUntil, Platform: platform, IsDark: isDark,
		HasEntrance: hasEntrance, LockedDuration: lockedDur, EntranceElapsed: entranceElapsed, FallbackRev: t.fallbackRev,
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
	baseline, defW, defH := HUDNormalHeadroomPt, 160.0, 38.0
	if in.IsAttention {
		baseline, defW, defH = HUDAttentionHeadroomPt, 210.0, 76.0
	}
	w, h := in.Width, in.Height
	if w <= 0 {
		w = defW
	}
	if h <= 0 {
		h = defH
	}
	wl, wt := in.WorkLeft, in.WorkTop
	wr, wb := wl+1440.0, wt+860.0
	if in.WorkRight > wl {
		wr = in.WorkRight
	}
	if in.WorkBottom > wt {
		wb = in.WorkBottom
	}
	catL, catR, catT, catB := in.CatLeft, in.CatRight, in.CatTop, in.CatBottom
	if catR <= catL {
		catL, catR = in.HeadX-48.0, in.HeadX+48.0
	}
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

func isHUDViewVisible(vm HUDViewModel) bool {
	return vm.Variant != HUDVariantHidden
}
