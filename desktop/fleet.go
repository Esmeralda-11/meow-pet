package main

import (
	"math"
	"sort"
	"time"
)

const (
	SoftWarnActiveCats    = 8
	MaxAutoPerchCats      = 2
	AnchorPersistDebounce = 2 * time.Second
)

func CatKey(packID, variantID string) string { return trimStr(packID) + "/" + trimStr(variantID) }

type DisplayRect struct {
	ID                       string
	Left, Top, Right, Bottom float64
	Primary                  bool
}

func (d DisplayRect) Valid() bool {
	return isFiniteFloat(d.Left) && isFiniteFloat(d.Top) && isFiniteFloat(d.Right) &&
		isFiniteFloat(d.Bottom) && d.Right > d.Left && d.Bottom > d.Top
}
func (d DisplayRect) Width() float64  { return math.Max(1.0, d.Right-d.Left) }
func (d DisplayRect) Height() float64 { return math.Max(1.0, d.Bottom-d.Top) }

type FleetMember struct {
	Key, EffectiveDisplayID                  string
	Placement                                ActiveCatPlacement
	Actor                                    *CatActor
	SoftFallbackToPrimary, ManualWindowPerch bool
	LastCuddleAt                             float64
}

type CatFleet struct {
	Members       []*FleetMember
	byKey         map[string]*FleetMember
	displays      []DisplayRect
	anchorDirty   bool
	anchorFlushAt time.Time
}

func NewCatFleet() *CatFleet { return &CatFleet{byKey: make(map[string]*FleetMember)} }

func normalizeFleetDisplays(displays []DisplayRect) ([]DisplayRect, DisplayRect) {
	out, primaryIdx := make([]DisplayRect, 0, maxInt(1, len(displays))), -1
	for i, d := range displays {
		if !d.Valid() {
			continue
		}
		if d.ID = trimStr(d.ID); d.ID == "" {
			d.ID = iff(d.Primary || i == 0, "primary", "display-"+string(rune('a'+(i%26))))
		}
		if d.Primary && primaryIdx < 0 {
			primaryIdx = len(out)
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		def := DisplayRect{ID: "primary", Left: 0, Top: 0, Right: 1440, Bottom: 860, Primary: true}
		return []DisplayRect{def}, def
	}
	if primaryIdx < 0 {
		out[0].Primary, primaryIdx = true, 0
	}
	return out, out[primaryIdx]
}

func findDisplayByID(displays []DisplayRect, id string) (DisplayRect, bool) {
	for _, d := range displays {
		if want := trimStr(id); want != "" && d.ID == want {
			return d, true
		}
	}
	return DisplayRect{}, false
}

func displaySafeXRange(disp DisplayRect, scale float64, atlas *SpriteAtlas) (hw, minX, maxX float64) {
	ar := 192.0 / 208.0
	if atlas != nil {
		ar = atlas.AspectRatio()
	}
	hw = math.Max(44.0, 132.0*clampFloat(scale, 0.35, 1.40)) * ar * 0.5
	minX = disp.Left + hw + 14.0
	return hw, minX, math.Max(minX, disp.Right-hw-14.0)
}

func anchorToScreenX(disp DisplayRect, anchorX, scale float64, atlas *SpriteAtlas) float64 {
	ax := iff(isFiniteFloat(anchorX) && anchorX > 0, anchorX, 0.90)
	_, minX, maxX := displaySafeXRange(disp, scale, atlas)
	return clampFloat(disp.Left+clampFloat(ax, 0.04, 0.96)*disp.Width(), minX, maxX)
}

func fallbackCornerX(disp DisplayRect, scale float64, atlas *SpriteAtlas, slotIdx int) float64 {
	hw, minX, maxX := displaySafeXRange(disp, scale, atlas)
	golden := clampFloat(disp.Right-hw-64.0, minX, maxX)
	if span := golden - minX; span >= 1.0 && slotIdx > 0 {
		return clampFloat(golden-math.Mod(float64(slotIdx)*math.Max(48.0, hw*1.45), span), minX, maxX)
	}
	return golden
}

func (f *CatFleet) Reconcile(placements []ActiveCatPlacement, displays []DisplayRect, scale float64, loadAtlas func(packID, variantID string) *SpriteAtlas) {
	if f == nil {
		return
	}
	normDisplays, primaryDisp := normalizeFleetDisplays(displays)
	f.displays = normDisplays
	sc, clean := clampFloat(scale, 0.35, 1.40), sanitizeActiveCatPlacements(placements, "dahei", "dahei")
	nextMembers, nextByKey := make([]*FleetMember, 0, len(clean)), make(map[string]*FleetMember, len(clean))
	for idx, p := range clean {
		key, targetDisp, softFallback := CatKey(p.PackID, p.VariantID), primaryDisp, false
		if p.DisplayID != "" {
			if found, ok := findDisplayByID(normDisplays, p.DisplayID); ok {
				targetDisp = found
			} else {
				softFallback = true
			}
		}
		var atlas *SpriteAtlas
		if loadAtlas != nil {
			atlas = loadAtlas(p.PackID, p.VariantID)
		}
		if ex := f.Member(key); ex != nil && ex.Actor != nil {
			if atlas != nil {
				ex.Actor.Atlas = atlas
			}
			ex.Actor.Scale = sc
			ex.Actor.SetWorkArea(targetDisp.Left, targetDisp.Top, targetDisp.Right, targetDisp.Bottom)
			if ex.SoftFallbackToPrimary != softFallback {
				ex.ManualWindowPerch, ex.Actor.OnWindowPerch = false, false
				ex.Actor.X = iff(softFallback, fallbackCornerX(primaryDisp, sc, ex.Actor.Atlas, idx), anchorToScreenX(targetDisp, p.AnchorX, sc, ex.Actor.Atlas))
				ex.Actor.Y, ex.Actor.VX, ex.Actor.VY = ex.Actor.FloorY, 0, 0
				ex.Actor.MarkDirty()
			} else if !softFallback && ex.Actor.State != StateHeld && (ex.EffectiveDisplayID != targetDisp.ID || ex.Placement.DisplayID != p.DisplayID || math.Abs(ex.Placement.AnchorX-p.AnchorX) > 1e-4) {
				ex.Actor.X = anchorToScreenX(targetDisp, p.AnchorX, sc, ex.Actor.Atlas)
				ex.Actor.MarkDirty()
			}
			ex.Placement, ex.EffectiveDisplayID, ex.SoftFallbackToPrimary = p, targetDisp.ID, softFallback
			nextMembers, nextByKey[key] = append(nextMembers, ex), ex
			continue
		}
		startX := iff(softFallback, fallbackCornerX(primaryDisp, sc, atlas, idx), anchorToScreenX(targetDisp, p.AnchorX, sc, atlas))
		actor := NewCatActor(key, atlas, targetDisp.Left, targetDisp.Top, targetDisp.Right, targetDisp.Bottom, sc, startX, false)
		m := &FleetMember{Key: key, Placement: p, Actor: actor, EffectiveDisplayID: targetDisp.ID, SoftFallbackToPrimary: softFallback, LastCuddleAt: -999}
		nextMembers, nextByKey[key] = append(nextMembers, m), m
	}
	f.Members, f.byKey = nextMembers, nextByKey
}

func (f *CatFleet) PrimaryMember() *FleetMember {
	if f == nil || len(f.Members) == 0 {
		return nil
	}
	for _, m := range f.Members {
		if m != nil && m.Placement.Primary {
			return m
		}
	}
	return f.Members[0]
}
func (f *CatFleet) Member(key string) *FleetMember {
	if f != nil && f.byKey != nil {
		return f.byKey[key]
	}
	return nil
}
func (f *CatFleet) ShouldSoftWarn() bool { return f != nil && len(f.Members) > SoftWarnActiveCats }
func (f *CatFleet) RecordCuddle(keyA, keyB string, now float64) {
	for _, k := range []string{keyA, keyB} {
		if m := f.Member(k); m != nil {
			m.LastCuddleAt = now
		}
	}
}
func (f *CatFleet) MarkManualPerch(key string, manual bool) {
	if m := f.Member(key); m != nil {
		m.ManualWindowPerch = manual
	}
}

func resolveNonOverlappingX(x, minX, maxX float64, idx, n int, placed []float64) float64 {
	x = clampFloat(x, minX, maxX)
	for tries := 0; tries < n*2; tries++ {
		clash := false
		for _, px := range placed {
			if clash = math.Abs(x-px) < 0.85; clash {
				break
			}
		}
		if !clash {
			return x
		}
		if nudge := float64(tries+1) * 1.15; x-nudge >= minX {
			x -= nudge
		} else if x+nudge <= maxX {
			x += nudge
		} else {
			x = minX + math.Mod(float64(idx)*1.37+float64(tries)*0.93, math.Max(1.0, maxX-minX))
		}
	}
	return clampFloat(x, minX, maxX)
}

func (f *CatFleet) ResetAllToCorners(displays []DisplayRect) {
	if f == nil || len(f.Members) == 0 {
		return
	}
	normDisplays, primaryDisp := normalizeFleetDisplays(iff(len(displays) > 0, displays, f.displays))
	f.displays = normDisplays
	ordered, primary := make([]*FleetMember, 0, len(f.Members)), f.PrimaryMember()
	if primary != nil {
		ordered = append(ordered, primary)
	}
	for _, m := range f.Members {
		if m != nil && m != primary {
			ordered = append(ordered, m)
		}
	}
	n, placedX := len(ordered), make([]float64, 0, len(ordered))
	for i, m := range ordered {
		if m.Actor == nil {
			continue
		}
		m.EffectiveDisplayID, m.ManualWindowPerch, m.Actor.OnWindowPerch = primaryDisp.ID, false, false
		m.Actor.SetWorkArea(primaryDisp.Left, primaryDisp.Top, primaryDisp.Right, primaryDisp.Bottom)
		w, _ := m.Actor.DisplaySize()
		minX, maxX := primaryDisp.Left+w*0.5+14.0, math.Max(primaryDisp.Left+w*0.5+14.0, primaryDisp.Right-w*0.5-14.0)
		goldenX := clampFloat(primaryDisp.Right-w*0.5-64.0, minX, maxX)
		span, x := math.Max(0.0, goldenX-minX), goldenX
		if i > 0 && n > 1 && span >= 1.0 {
			idealStep, minRowStep := math.Max(72.0, w*0.82), math.Max(22.0, w*0.24)
			if idealStep*float64(n-1) <= span {
				x = goldenX - float64(i)*idealStep
			} else if span/float64(n-1) >= minRowStep {
				x = goldenX - float64(i)*(span/float64(n-1))
			} else {
				cols := maxInt(2, int(math.Floor(span/minRowStep))+1)
				pass, slot, base := i/cols, i%cols, span/float64(cols-1)
				x = iff(pass%2 == 0, goldenX-float64(slot)*base, minX+float64(slot)*base)
				phase := math.Mod(float64(pass)*0.61803398875, 1.0) * base * 0.42
				x = iff(x+phase <= maxX, x+phase, x-phase)
			}
		}
		x = resolveNonOverlappingX(x, minX, maxX, i, n, placedX)
		placedX = append(placedX, x)
		m.Actor.X, m.Actor.Y, m.Actor.VX, m.Actor.VY = x, m.Actor.FloorY, 0, 0
		m.Actor.Facing, m.Actor.Pressing = -1, false
		m.Actor.RelaxElapsed, m.Actor.IdlePlayUntil, m.Actor.IdleTiltUntil = 0, -1, -1
		m.Actor.transition(StateResting)
		m.Actor.MarkDirty()
		if !m.SoftFallbackToPrimary {
			m.Placement.AnchorX, m.Placement.AnchorY = clampFloat((m.Actor.X-primaryDisp.Left)/primaryDisp.Width(), 0.04, 0.96), 1.0
			if m.Placement.DisplayID != "" {
				m.Placement.DisplayID = primaryDisp.ID
			}
		}
	}
}

func (f *CatFleet) ApplySteadyAntiOverlap(now float64) {
	if f == nil || len(f.Members) < 2 || !isFiniteFloat(now) {
		return
	}
	byDisp := make(map[string][]*FleetMember)
	for _, m := range f.Members {
		if m == nil || m.Actor == nil || m.Actor.Pressing {
			continue
		}
		switch m.Actor.State {
		case StateHeld, StateAirborne, StateCoiling, StateStrolling, StateSprinting:
			continue
		}
		if (now-m.LastCuddleAt) >= 15.0 && (now-m.Actor.LastInteractAt) >= 15.0 {
			byDisp[m.EffectiveDisplayID] = append(byDisp[m.EffectiveDisplayID], m)
		}
	}
	for _, group := range byDisp {
		sort.SliceStable(group, func(i, j int) bool { return group[i].Actor.Y < group[j].Actor.Y })
		for start, i := 0, 1; len(group) >= 2 && i <= len(group); i++ {
			if i == len(group) || math.Abs(group[i].Actor.Y-group[i-1].Actor.Y) > 16.0 {
				if i-start >= 2 {
					applyClusterAntiOverlap(group[start:i])
				}
				start = i
			}
		}
	}
}

func actorAntiOverlapBounds(a *CatActor, halfSpan float64) (float64, float64) {
	lo, hi := a.WorkLeft+halfSpan+14.0, math.Max(a.WorkLeft+halfSpan+14.0, a.WorkRight-halfSpan-14.0)
	if a.OnWindowPerch && a.PerchAllowed && a.ActiveTopBar.Valid {
		if pLo, pHi := math.Max(lo, a.ActiveTopBar.Left+halfSpan*0.8), math.Min(hi, a.ActiveTopBar.Right-halfSpan*0.8); pHi >= pLo {
			return pLo, pHi
		}
	}
	return lo, hi
}

func applyClusterAntiOverlap(cluster []*FleetMember) {
	k, wSum, maxHalfW := len(cluster), 0.0, 0.0
	sort.SliceStable(cluster, func(i, j int) bool {
		return iff(math.Abs(cluster[i].Actor.X-cluster[j].Actor.X) > 1e-6, cluster[i].Actor.X < cluster[j].Actor.X, cluster[i].Key < cluster[j].Key)
	})
	for _, m := range cluster {
		w, _ := m.Actor.DisplaySize()
		wSum, maxHalfW = wSum+w, math.Max(maxHalfW, w*0.5)
	}
	wAvg := wSum / float64(k)
	boundMin, boundMax := actorAntiOverlapBounds(cluster[0].Actor, maxHalfW)
	targetDist, maxDeficit := math.Min(math.Max(56.0, wAvg*0.68), (math.Max(0.0, boundMax-boundMin)*0.88)/float64(k-1)), 0.0
	for j := 0; j < k-1 && targetDist > 1.5; j++ {
		maxDeficit = math.Max(maxDeficit, targetDist-(cluster[j+1].Actor.X-cluster[j].Actor.X))
	}
	if targetDist <= 1.5 || maxDeficit <= 1.5 {
		return
	}
	rel := make([]float64, k)
	invSum, weightedDiff := 0.0, 0.0
	for j := 0; j < k; j++ {
		if j > 0 {
			rel[j] = rel[j-1] + math.Max(cluster[j].Actor.X-cluster[j-1].Actor.X, targetDist)
		}
		invMob := iff(cluster[j].Actor.State == StateNapping, 1.0/0.15, 1.0)
		invSum += invMob
		weightedDiff += invMob * (cluster[j].Actor.X - rel[j])
	}
	base := weightedDiff / invSum
	if base+rel[0] < boundMin {
		base = boundMin - rel[0]
	}
	if base+rel[k-1] > boundMax {
		base = boundMax - rel[k-1]
	}
	for j, m := range cluster {
		goal := clampFloat(base+rel[j], boundMin, boundMax)
		delta := clampFloat((goal-m.Actor.X)*0.28, -18.0, 18.0)
		if math.Abs(delta) >= 0.04 {
			w, _ := m.Actor.DisplaySize()
			lo, hi := actorAntiOverlapBounds(m.Actor, w*0.5)
			if nextX := clampFloat(m.Actor.X+delta, lo, hi); math.Abs(nextX-m.Actor.X) >= 0.04 {
				m.Actor.X = nextX
				m.Actor.MarkDirty()
			}
		}
	}
}

func (f *CatFleet) DistributeWindowPerch(topBars map[string]ActiveWindowTopBar, allowed bool) {
	if f == nil || len(f.Members) == 0 {
		return
	}
	_, primaryDisp := normalizeFleetDisplays(f.displays)
	barFor := func(m *FleetMember) ActiveWindowTopBar {
		if !allowed || len(topBars) == 0 || m == nil {
			return ActiveWindowTopBar{}
		}
		if bar := topBars[m.EffectiveDisplayID]; bar.Valid {
			return bar
		}
		if m.EffectiveDisplayID == primaryDisp.ID {
			if bar := topBars[""]; bar.Valid {
				return bar
			}
			if bar := topBars["primary"]; bar.Valid {
				return bar
			}
		}
		return ActiveWindowTopBar{}
	}
	granted, autoSlots := make(map[*FleetMember]bool, len(f.Members)), 0
	for _, m := range f.Members {
		if m != nil && m.Actor != nil {
			if m.ManualWindowPerch = m.ManualWindowPerch && m.Actor.OnWindowPerch && barFor(m).Valid; m.ManualWindowPerch {
				granted[m] = true
			}
		}
	}
	tryAuto := func(m *FleetMember) {
		if m != nil && m.Actor != nil && !granted[m] && autoSlots < MaxAutoPerchCats && barFor(m).Valid {
			granted[m], autoSlots = true, autoSlots+1
		}
	}
	tryAuto(f.PrimaryMember())
	for _, perchOnly := range []bool{true, false} {
		for _, m := range f.Members {
			if m != nil && m.Actor != nil && (!perchOnly || m.Actor.OnWindowPerch) {
				tryAuto(m)
			}
		}
	}
	for _, m := range f.Members {
		if m != nil && m.Actor != nil {
			bar := barFor(m)
			m.ManualWindowPerch = m.ManualWindowPerch && granted[m] && bar.Valid
			m.Actor.SetActiveWindowTopBar(iff(granted[m] && bar.Valid, bar, ActiveWindowTopBar{}), granted[m] && bar.Valid)
		}
	}
}

func (f *CatFleet) MarkAnchorDirty(now time.Time) {
	if f != nil {
		f.anchorDirty, f.anchorFlushAt = true, now.Add(AnchorPersistDebounce)
	}
}

func (f *CatFleet) FlushDuePlacements(now time.Time) ([]ActiveCatPlacement, bool) {
	if f == nil || !f.anchorDirty || now.Before(f.anchorFlushAt) {
		return nil, false
	}
	f.anchorDirty, f.anchorFlushAt = false, time.Time{}
	normDisplays, primaryDisp := normalizeFleetDisplays(f.displays)
	out := make([]ActiveCatPlacement, 0, len(f.Members))
	for _, m := range f.Members {
		if m == nil {
			continue
		}
		p := m.Placement
		if !m.SoftFallbackToPrimary && m.Actor != nil {
			disp := primaryDisp
			if found, ok := findDisplayByID(normDisplays, m.EffectiveDisplayID); ok {
				disp = found
			}
			p.AnchorX = clampFloat((m.Actor.X-disp.Left)/disp.Width(), 0.04, 0.96)
			p.AnchorY = clampFloat((m.Actor.Y-disp.Top)/disp.Height(), 0.05, 1.00)
			if p.DisplayID != "" || !disp.Primary {
				p.DisplayID = disp.ID
			}
			m.Placement = p
		}
		out = append(out, p)
	}
	return out, true
}
