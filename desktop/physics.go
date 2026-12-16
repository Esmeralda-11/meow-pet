package main

import (
	"image"
	"math"
	"math/rand"
	"strings"
)

type CatMotionState int

const (
	StateResting CatMotionState = iota
	StateStrolling
	StateSprinting
	StatePerched
	StateNapping
	StateCoiling
	StateAirborne
	StateTouchdown
	StateHeld
	StateDazed
)

type FlightOrigin int

const (
	FlightDrop FlightOrigin = iota
	FlightLeap
	FlightToss
	FlightHop
)

type MicroGesture int

const (
	GestureNone MicroGesture = iota
	GesturePawWave
	GestureHeadShake
	GestureTremble
)

type PetParticleKind int

const (
	ParticleHeart PetParticleKind = iota
	ParticleDust
	ParticleZ
	ParticleStar
)

type PetParticle struct {
	Kind                    PetParticleKind
	X, Y, VX, VY, Age, Life float64
	Size, Phase             float64
	R, G, B                 uint8
}

const (
	gravityAccel        = 2080.0
	holdAnchorTopRatio  = 0.15
	gazeHysteresisDeg   = 17.5
	squashStiffness     = 245.0
	squashDamping       = 13.2
	dazeImpactThreshold = 920.0
	strollSpeed         = 74.0
	sprintSpeed         = 176.0
	maxPlayBurstSec     = 3.2
	dragPosRate         = 64.0
	dragVelRate         = 28.0
)

var (
	blinkFrameMs    = []int{300, 95, 105, 125, 130, 310}
	pawWaveFrameMs  = []int{110, 150, 160, 140, 140, 130, 150, 140}
	dazedFrameMs    = []int{200, 160, 160, 165, 165, 165, 165, 340}
	napFrameMs      = []int{280, 240, 230, 230, 240, 440}
	yarnPlayFrameMs = []int{120, 120, 110, 110, 115, 115, 130, 130}
	focusFrameMs    = []int{420, 200, 205, 225, 205, 490}
	calmLookDirs    = []int{1, 2, 3, 4, 12, 13, 14, 15}
	zeroSpriteAtlas SpriteAtlas
)

type workActivityKind int

const (
	workCalm workActivityKind = iota
	workFocus
	workPlay
	workRest
	workGlance
	workGreet
)

type workWeightEntry struct {
	kind   workActivityKind
	weight int
}

type plannedWorkActivity struct {
	kind         workActivityKind
	localElapsed float64
	glanceSector int
}

var workActivityProfiles = map[string][]workWeightEntry{
	"quiet/READING":   {{workFocus, 62}, {workCalm, 27}, {workGlance, 11}},
	"quiet/CODING":    {{workFocus, 54}, {workCalm, 34}, {workGlance, 12}},
	"quiet/*":         {{workCalm, 45}, {workFocus, 41}, {workGlance, 14}},
	"lively/THINKING": {{workPlay, 30}, {workFocus, 25}, {workCalm, 23}, {workGlance, 15}, {workGreet, 7}},
	"lively/READING":  {{workFocus, 48}, {workCalm, 21}, {workGlance, 17}, {workPlay, 10}, {workGreet, 4}},
	"lively/CODING":   {{workPlay, 56}, {workFocus, 16}, {workCalm, 11}, {workGlance, 11}, {workGreet, 6}},
	"lively/*":        {{workPlay, 34}, {workFocus, 23}, {workCalm, 21}, {workGlance, 14}, {workGreet, 8}},
	"*/THINKING":      {{workCalm, 35}, {workFocus, 33}, {workPlay, 18}, {workGlance, 14}},
	"*/READING":       {{workFocus, 60}, {workCalm, 25}, {workGlance, 15}},
	"*/CODING":        {{workPlay, 50}, {workFocus, 22}, {workCalm, 16}, {workGlance, 9}, {workGreet, 3}},
	"*/*":             {{workFocus, 31}, {workCalm, 27}, {workPlay, 23}, {workGlance, 13}, {workRest, 6}},
}

func workActivityProfile(status, temperament string) []workWeightEntry {
	tk := "*"
	if temperament == "quiet" || temperament == "lively" {
		tk = temperament
	}
	if prof, ok := workActivityProfiles[tk+"/"+status]; ok {
		return prof
	}
	return workActivityProfiles[tk+"/*"]
}

func planWorkActivity(status, temperament string, elapsed float64, actorSeed uint64) plannedWorkActivity {
	segmentSpan := 6.0 + unitSample64(actorSeed, 1)*1.6
	timeline := math.Max(0.0, elapsed) + unitSample64(actorSeed, 2)*segmentSpan
	segIdx := int(math.Floor(timeline / segmentSpan))
	segOffset := timeline - float64(segIdx)*segmentSpan
	table := workActivityProfile(status, temperament)

	rawPick := func(seg int) workActivityKind {
		return chooseWorkWeighted(table, unitSample64(actorSeed^0xc6a4a7935bd1e995, uint64(max(0, seg))+17))
	}
	chosen := rawPick(segIdx)
	if chosen == workPlay {
		streak := 0
		for cur := segIdx - 1; cur >= 0 && streak < 32 && rawPick(cur) == workPlay; cur-- {
			streak++
		}
		if streak%2 == 1 {
			chosen = settleWorkFromPlay(table, unitSample64(actorSeed^0x5851f42d4c957f2d, uint64(max(0, segIdx))+101))
		}
	}
	localElapsed := segOffset
	if chosen == workPlay && segOffset >= maxPlayBurstSec {
		chosen = settleWorkFromPlay(table, unitSample64(actorSeed^0x2545f4914f6cdd1d, uint64(max(0, segIdx))+257))
		localElapsed = segOffset - maxPlayBurstSec
	}
	var halfIdx uint64
	if localElapsed >= segmentSpan*0.5 {
		halfIdx = 1
	}
	rawDir := splitMix64(actorSeed^0x9e6c63d0676a9a99, uint64(max(0, segIdx))*2+halfIdx+513)
	return plannedWorkActivity{kind: chosen, localElapsed: localElapsed, glanceSector: calmLookDirs[int(rawDir%uint64(len(calmLookDirs)))]}
}

func chooseWorkWeighted(table []workWeightEntry, u float64) workActivityKind {
	total := 0
	for _, item := range table {
		total += max(0, item.weight)
	}
	if total <= 0 {
		return workCalm
	}
	ticket := clampFloat(u, 0.0, 0.999999) * float64(total)
	for _, item := range table {
		if item.weight > 0 {
			if ticket -= float64(item.weight); ticket < 0 {
				return item.kind
			}
		}
	}
	return workCalm
}

func settleWorkFromPlay(table []workWeightEntry, u float64) workActivityKind {
	focusW, calmW := 0, 0
	for _, item := range table {
		switch item.kind {
		case workFocus:
			focusW = item.weight
		case workCalm:
			calmW = item.weight
		}
	}
	if focusW+calmW > 0 && u*float64(focusW+calmW) < float64(focusW) {
		return workFocus
	}
	return workCalm
}

func splitMix64(seed, stream uint64) uint64 {
	z := seed + stream*0xd1b54a32d192ed03
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func unitSample64(seed, stream uint64) float64 {
	return float64(splitMix64(seed, stream)>>11) * (1.0 / 9007199254740992.0)
}

func fnv1a64(s string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	if h == 0 {
		return 1
	}
	return h
}

type holdSample struct{ t, x, y float64 }

type PetPose struct {
	Frame                                             *image.NRGBA
	Row, Col, GPURow, GPUCol, DrawW, DrawH            int
	Mirrored                                          bool
	TiltDeg, DrawLeft, DrawTop, HeadX, HeadTopY       float64
	ShadowX, ShadowY, ShadowRX, ShadowRY, ShadowAlpha float64
}

type Kinematics struct {
	Scale, WorkLeft, WorkTop, WorkRight, WorkBottom, FloorY float64
	X, Y, VX, VY, Facing, DestinationX                      float64
	CoilLaunchVy, CoilLaunchVx                              float64
	Squash, SquashVel, SmoothedHeadY                        float64
	PerchAllowed, OnWindowPerch, HasInitHeadY               bool
	ActiveTopBar                                            ActiveWindowTopBar
}

type DragState struct {
	Pressing                               bool
	PressStartAt, PressX, PressY           float64
	GrabDX, GrabDY                         float64
	HoldX, HoldY, HoldTargetX, HoldTargetY float64
	HoldVX, HoldVY, SwayAngle, SwayVel     float64
	lastHoldAt                             float64
	holdSamples                            []holdSample
}

type IdlePlanner struct {
	State, PrevState                         CatMotionState
	StateElapsed, ElapsedT, StatusElapsed    float64
	Flight                                   FlightOrigin
	Gesture                                  MicroGesture
	GestureElapsed, GestureDuration          float64
	ExternalStatus                           string
	RelaxElapsed, LastInteractAt             float64
	IdlePlayStartAt, IdlePlayUntil           float64
	IdleTiltUntil, NextMicroEventAt          float64
	NextDecisionAt, NextSleepZAt, NextDustAt float64
	PendingClickAt, ClickCooldownUntil       float64
	ClickCount                               int
	PetStrokePx, LastPurrAt, PettingUntil    float64
	LastHoverX, LastHoverY                   float64
	HasLastHover                             bool
}

type GazeBlink struct {
	CursorX, CursorY, CursorUpdatedAt, LastNearCursorAt float64
	GazeTargetX, GazeTargetY                            float64
	PrevGazeSector                                      int
	BlinkNextAt, BlinkStartAt                           float64
}

type CatActor struct {
	ActorID   string
	ActorSeed uint64
	Atlas     *SpriteAtlas
	Kinematics
	DragState
	IdlePlanner
	GazeBlink
	Particles     []PetParticle
	dirtyFlag     bool
	lastPoseSig   uint64
	settledFrames int
}

func finiteOr(v, fallback float64) float64 {
	if isFiniteFloat(v) {
		return v
	}
	return fallback
}

func sanitizeFloat(p *float64, fallback float64) { *p = finiteOr(*p, fallback) }

func sanitizeNonNeg(p *float64) {
	if !isFiniteFloat(*p) || *p < 0 {
		*p = 0
	}
}

func sanitizeSpanEnd(end *float64, start, defSpan float64, strict bool) {
	if !isFiniteFloat(*end) || *end < start || (strict && *end == start) {
		*end = start + defSpan
	}
}

func NewCatActor(actorID string, atlas *SpriteAtlas, workL, workT, workR, workB, scale, startX float64, _ bool) *CatActor {
	workL, workT = finiteOr(workL, 0), finiteOr(workT, 0)
	sanitizeSpanEnd(&workR, workL, 1440, true)
	sanitizeSpanEnd(&workB, workT, 860, true)
	if !isFiniteFloat(scale) || scale <= 0 {
		scale = 1.0
	}
	floorY := workB - 2.0
	b := &CatActor{
		ActorID:   actorID,
		ActorSeed: fnv1a64(actorID),
		Atlas:     atlas,
		Kinematics: Kinematics{
			Scale: scale, WorkLeft: workL, WorkTop: workT, WorkRight: workR, WorkBottom: workB,
			FloorY: floorY, X: finiteOr(startX, workR-120.0), Y: floorY, Facing: -1, PerchAllowed: true,
		},
		IdlePlanner: IdlePlanner{
			State: StateResting, PrevState: StateResting, ExternalStatus: "IDLE",
			NextDecisionAt: 14.0 + rand.Float64()*16.0, NextSleepZAt: 0.8, NextDustAt: 0.12,
			NextMicroEventAt: 45.0 + rand.Float64()*75.0, IdlePlayUntil: -1, IdleTiltUntil: -1,
			LastInteractAt: -999, LastPurrAt: -99, PettingUntil: -99, ClickCooldownUntil: -99,
		},
		GazeBlink: GazeBlink{
			PrevGazeSector: -1, BlinkStartAt: -1, BlinkNextAt: 3.2 + rand.Float64()*1.8,
			CursorUpdatedAt: -999, LastNearCursorAt: -999,
		},
		dirtyFlag: true,
	}
	minX, maxX := b.horizontalBounds()
	b.X = clampFloat(b.X, minX, maxX)
	return b
}

func (b *CatActor) isSingle() bool { return b != nil && b.Atlas != nil && b.Atlas.IsSingleImage }

func (b *CatActor) caps() *SpriteAtlas {
	if b == nil || b.Atlas == nil || b.Atlas.IsSingleImage {
		return &zeroSpriteAtlas
	}
	return b.Atlas
}

func (b *CatActor) canEnterNapping() bool {
	c := b.caps()
	return c.HasSleep || c.HasRead
}

func (b *CatActor) canHopOrJump() bool {
	c := b.caps()
	return c.HasHopCell || c.HasFullJump
}

func (b *CatActor) horizontalBounds() (minX, maxX float64) {
	w, _ := b.DisplaySize()
	minX = b.WorkLeft + w*0.5 + 14
	return minX, math.Max(minX, b.WorkRight-w*0.5-14)
}

func (b *CatActor) sanitizeCoordinates() {
	if b == nil {
		return
	}
	if !isFiniteFloat(b.Scale) || b.Scale <= 0 {
		b.Scale = 1.0
	} else {
		b.Scale = clampFloat(b.Scale, 0.25, 4.50)
	}
	sanitizeFloat(&b.WorkLeft, 0)
	sanitizeFloat(&b.WorkTop, 0)
	sanitizeSpanEnd(&b.WorkRight, b.WorkLeft, 1440, false)
	sanitizeSpanEnd(&b.WorkBottom, b.WorkTop, 860, false)
	sanitizeFloat(&b.FloorY, b.WorkBottom-2.0)

	w, _ := b.DisplaySize()
	minX, maxX := b.horizontalBounds()
	if !isFiniteFloat(b.X) {
		b.X = clampFloat(b.WorkRight-w*0.5-64, minX, maxX)
	} else if b.State != StateHeld {
		b.X = clampFloat(b.X, minX, maxX)
	}
	floor := finiteOr(b.ActiveFloorY(), b.FloorY)
	if !isFiniteFloat(b.Y) || (b.State != StateHeld && b.State != StateAirborne) {
		b.Y = floor
	} else if b.State == StateAirborne {
		b.Y = clampFloat(b.Y, b.WorkTop-480, math.Max(b.WorkTop, b.FloorY+64))
	}

	for _, zp := range []*float64{&b.VX, &b.VY, &b.HoldVX, &b.HoldVY, &b.Squash, &b.SquashVel, &b.SwayAngle, &b.SwayVel, &b.GrabDX, &b.GrabDY} {
		sanitizeFloat(zp, 0)
	}
	for _, pair := range [][2]*float64{{&b.HoldX, &b.X}, {&b.HoldY, &b.Y}, {&b.HoldTargetX, &b.HoldX}, {&b.HoldTargetY, &b.HoldY}, {&b.DestinationX, &b.X}} {
		sanitizeFloat(pair[0], *pair[1])
	}
	if !isFiniteFloat(b.SmoothedHeadY) {
		b.SmoothedHeadY, b.HasInitHeadY = b.Y, false
	}
	for _, tp := range []*float64{&b.ElapsedT, &b.StateElapsed, &b.StatusElapsed} {
		sanitizeNonNeg(tp)
	}
}

func (b *CatActor) MarkDirty()            { b.dirtyFlag, b.settledFrames = true, 0 }
func (b *CatActor) IsVisuallyDirty() bool { return b.dirtyFlag }

func (b *CatActor) ActiveFloorY() float64 {
	if b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid && isFiniteFloat(b.ActiveTopBar.TopY) {
		return b.ActiveTopBar.TopY
	}
	return b.FloorY
}

func (b *CatActor) transitionSteady() {
	if b.OnWindowPerch {
		b.transition(StatePerched)
	} else {
		b.transition(StateResting)
	}
}

func (b *CatActor) dropFromPerch() {
	b.OnWindowPerch = false
	if b.State != StateHeld && b.State != StateAirborne {
		b.transition(StateAirborne)
		b.Flight = FlightDrop
	}
	b.MarkDirty()
}

func (b *CatActor) fitsActiveTopBar(w, margin float64) bool {
	return b.PerchAllowed && b.ActiveTopBar.Valid &&
		b.X >= b.ActiveTopBar.Left+w*margin && b.X <= b.ActiveTopBar.Right-w*margin
}

func (b *CatActor) SetActiveWindowTopBar(bar ActiveWindowTopBar, allowed bool) {
	if b == nil {
		return
	}
	if bar.Valid && (!isFiniteFloat(bar.Left) || !isFiniteFloat(bar.Right) || !isFiniteFloat(bar.TopY) || bar.Right <= bar.Left) {
		bar = ActiveWindowTopBar{}
	}
	b.PerchAllowed, b.ActiveTopBar = allowed, bar
	if !b.OnWindowPerch {
		return
	}
	w, _ := b.DisplaySize()
	if !allowed || !bar.Valid || bar.Right-bar.Left < w*0.70 || b.X < bar.Left-w*0.2 || b.X > bar.Right+w*0.2 {
		b.dropFromPerch()
		return
	}
	if b.State != StateHeld && b.State != StateAirborne {
		b.Y = bar.TopY
	}
	b.MarkDirty()
}

func (b *CatActor) applyWorkRect(l, t, r, bot float64) bool {
	if b == nil || !isFiniteFloat(l) || !isFiniteFloat(t) || !isFiniteFloat(r) || !isFiniteFloat(bot) {
		return false
	}
	r, bot = math.Max(l, r), math.Max(t, bot)
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom, b.FloorY = l, t, r, bot, bot-2.0
	return true
}

func (b *CatActor) SetWorkArea(l, t, r, bot float64) {
	if !b.applyWorkRect(l, t, r, bot) {
		return
	}
	if b.State != StateAirborne && b.State != StateHeld {
		b.Y = b.ActiveFloorY()
	} else if b.State == StateAirborne {
		b.Y = clampFloat(b.Y, b.WorkTop+24, b.FloorY)
	}
	minX, maxX := b.horizontalBounds()
	b.X = clampFloat(b.X, minX, maxX)
	if b.State == StateStrolling || b.State == StateSprinting {
		b.DestinationX = clampFloat(b.DestinationX, minX, maxX)
	}
	b.MarkDirty()
}

func (b *CatActor) UpdateDragWorkArea(l, t, r, bot float64) {
	if b.applyWorkRect(l, t, r, bot) {
		b.MarkDirty()
	}
}

func (b *CatActor) DisplaySize() (float64, float64) {
	sc := 1.0
	if b != nil && isFiniteFloat(b.Scale) && b.Scale > 0 {
		sc = b.Scale
	}
	h := math.Max(44.0, 132.0*sc)
	return h * b.Atlas.AspectRatio(), h
}

func (b *CatActor) seatMetrics(row, col int, mirrored bool) (seatRatio, perchTuck, footYCore, footL, footR float64) {
	seatRatio = 1.0
	footYCore, footL, footR = b.Atlas.FootContactMetrics(row, col, mirrored)
	if b.Atlas != nil && b.State != StateAirborne && b.State != StateHeld {
		if b.OnWindowPerch {
			perchTuck, seatRatio = 2.5, clampFloat(footYCore, 0.72, 1.0)
		} else {
			seatRatio = clampFloat(math.Max(footYCore, b.Atlas.RawBottomRatio(row, col)-0.012), 0.72, 1.0)
		}
	}
	return seatRatio, perchTuck, footYCore, footL, footR
}

func (b *CatActor) BoundsRect() (left, top, right, bottom float64) {
	w, h := b.DisplaySize()
	if b.State == StateHeld {
		topY := b.HoldY - h*holdAnchorTopRatio
		return b.HoldX - w*0.5, topY, b.HoldX + w*0.5, topY + h
	}
	seatRatio, perchTuck, _, _, _ := b.seatMetrics(0, 0, b.Facing < 0)
	drawTop := b.Y - h*seatRatio + perchTuck
	return b.X - w*0.5, drawTop - 3.0, b.X + w*0.5, math.Max(b.Y+perchTuck+2.0, drawTop+h*seatRatio)
}

func (b *CatActor) HitTest(px, py float64) bool {
	if b == nil || !isFiniteFloat(px) || !isFiniteFloat(py) {
		return false
	}
	l, t, r, bot := b.BoundsRect()
	return px >= l && px <= r && py >= t && py <= bot
}

func (b *CatActor) resetIdleTimers() {
	b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = 0, -1, -1
}

func (b *CatActor) snapSteadyAtFloor(x float64) {
	b.OnWindowPerch = false
	b.X, b.Y, b.VX, b.VY, b.Facing, b.Pressing = x, b.FloorY, 0, 0, -1, false
	b.resetIdleTimers()
	b.transition(StateResting)
	b.MarkDirty()
}

func (b *CatActor) ResetToBottomRight() {
	if b == nil {
		return
	}
	b.sanitizeCoordinates()
	w, _ := b.DisplaySize()
	minX := b.WorkLeft + w*0.5 + 20
	b.snapSteadyAtFloor(clampFloat(b.WorkRight-w*0.5-64, minX, math.Max(minX, b.WorkRight-w*0.5-20)))
	if !b.isSingle() {
		b.SquashVel += 0.55
	}
	b.TriggerGesture(GesturePawWave)
}

func (b *CatActor) SetExternalStatus(raw string) {
	if b == nil {
		return
	}
	norm := normalizeStatus(raw)
	entered := norm != b.ExternalStatus
	if entered {
		b.ExternalStatus, b.StatusElapsed = norm, 0
		if isActiveWork(norm) || norm == "ATTENTION" {
			b.resetIdleTimers()
		}
		b.MarkDirty()
	}
	notAirOrHeld := b.State != StateHeld && b.State != StateAirborne
	switch {
	case norm == "WAITING" && notAirOrHeld:
		if b.canEnterNapping() {
			b.transition(StateNapping)
		} else if b.State == StateNapping {
			b.transitionSteady()
		}
	case norm == "ATTENTION":
		if notAirOrHeld && b.State != StateCoiling {
			b.VX = 0
			b.transitionSteady()
		}
		if entered && b.State != StateHeld {
			if b.caps().HasWave {
				b.TriggerGesture(GesturePawWave)
			} else {
				b.Gesture, b.GestureElapsed, b.GestureDuration = GestureNone, 0, 0
			}
			b.SquashVel += 0.8
			b.MarkDirty()
		}
	case b.State == StateNapping && (isActiveWork(norm) || norm == "DONE"):
		b.transition(StateResting)
		if !b.isSingle() {
			b.SquashVel += 1.0
		}
	}
	if norm == "ERROR" && b.State != StateHeld {
		b.TriggerGesture(GestureTremble)
	}
}

func (b *CatActor) TriggerGesture(kind MicroGesture) {
	if b == nil || (kind == GesturePawWave && !b.caps().HasWave) {
		return
	}
	b.Gesture, b.GestureElapsed, b.GestureDuration = kind, 0, 0
	switch kind {
	case GesturePawWave:
		b.GestureDuration = b.Atlas.TimedRowTotalSec(3, pawWaveFrameMs)
	case GestureHeadShake:
		b.GestureDuration = 0.62
	case GestureTremble:
		b.GestureDuration = 0.88
	}
	b.MarkDirty()
}

var particleColors = [4][3]uint8{
	ParticleHeart: {244, 102, 134},
	ParticleDust:  {215, 212, 204},
	ParticleZ:     {186, 216, 255},
	ParticleStar:  {250, 204, 21},
}

func (b *CatActor) SpawnParticles(kind PetParticleKind, count int) {
	if b == nil || count <= 0 {
		return
	}
	w, h := b.DisplaySize()
	cx, cy, floor := b.X, b.Y-h*0.72, b.ActiveFloorY()
	if b.State == StateHeld {
		cx, cy = b.HoldX, b.HoldY
	}
	rgb := particleColors[int(kind)&3]
	for i := 0; i < count; i++ {
		if len(b.Particles) >= 28 {
			b.Particles = b.Particles[1:]
		}
		u1, u2, u3, u4 := rand.Float64(), rand.Float64(), rand.Float64(), rand.Float64()
		p := PetParticle{Kind: kind, Phase: rand.Float64() * 6.28, R: rgb[0], G: rgb[1], B: rgb[2]}
		switch kind {
		case ParticleHeart:
			p.X, p.Y, p.VX, p.VY = cx+(u1-0.5)*w*0.65, cy-u2*12, (u3-0.5)*28, -(38 + u4*26)
			p.Life, p.Size = 1.15+rand.Float64()*0.4, 9+rand.Float64()*4
		case ParticleDust:
			p.X, p.Y, p.VX, p.VY = b.X+(u1-0.5)*w*0.55, floor-4-u2*4, (u3-0.5)*65, -(14 + u4*24)
			p.Life, p.Size = 0.55+rand.Float64()*0.25, 5+rand.Float64()*4
		case ParticleZ:
			p.X, p.Y, p.VX, p.VY = cx+w*0.18+(u1-0.5)*10, b.Y-h*0.82, 10+u2*10, -(22 + u3*12)
			p.Life, p.Size = 1.65, 10+u4*3
		case ParticleStar:
			p.X, p.Y, p.VX, p.VY = cx+(u1-0.5)*w*0.6, b.Y-h*0.86, (u2-0.5)*40, -(24 + u3*18)
			p.Life, p.Size = 1.1, 8
		}
		b.Particles = append(b.Particles, p)
	}
	b.MarkDirty()
}

func (b *CatActor) startBlinkIfReady() {
	if b.caps().HasBlink && b.BlinkStartAt < 0 {
		b.BlinkStartAt = b.ElapsedT
		b.MarkDirty()
	}
}

func (b *CatActor) triggerIdleTiltOrBlink() {
	c := b.caps()
	if c.HasTilt && (!c.HasBlink || rand.Intn(2) == 0) {
		b.IdleTiltUntil = b.ElapsedT + 1.35
		b.MarkDirty()
	} else {
		b.startBlinkIfReady()
	}
}

func (b *CatActor) UpdateCursor(px, py, now float64) {
	if b == nil || !isFiniteFloat(px) || !isFiniteFloat(py) || !isFiniteFloat(now) {
		return
	}
	c := b.caps()
	moved := !isFiniteFloat(b.CursorX) || !isFiniteFloat(b.CursorY) || math.Hypot(px-b.CursorX, py-b.CursorY) > 2.0
	b.CursorX, b.CursorY, b.GazeTargetX, b.GazeTargetY = px, py, px, py
	if moved {
		b.CursorUpdatedAt = now
		if c.HasGazeRows {
			b.MarkDirty()
		}
		_, h := b.DisplaySize()
		if math.Hypot(px-b.X, py-(b.Y-h*0.5)) <= 185.0 {
			b.LastNearCursorAt, b.LastInteractAt = now, now
			if b.State == StateNapping && b.ExternalStatus == "IDLE" {
				b.transition(StateResting)
				b.RelaxElapsed = 0
				if c.HasRead {
					b.RelaxElapsed = 105.0
				}
				b.MarkDirty()
			} else if b.OnWindowPerch || b.RelaxElapsed >= 90.0 {
				if !b.canEnterNapping() && b.RelaxElapsed > 240.0 {
					b.RelaxElapsed = 0
				}
				b.MarkDirty()
			}
		}
	}
	if b.State == StateHeld || b.State == StateAirborne {
		b.HasLastHover = false
		return
	}
	if !b.HitTest(px, py) {
		b.HasLastHover, b.PetStrokePx = false, b.PetStrokePx*0.85
		return
	}
	if b.HasLastHover {
		if dist := math.Hypot(px-b.LastHoverX, py-b.LastHoverY); dist > 1.5 && dist < 80 {
			if b.PetStrokePx += dist; b.PetStrokePx >= 76 && (now-b.LastPurrAt) >= 0.75 {
				b.PetStrokePx, b.LastPurrAt, b.LastInteractAt = 0, now, now
				b.resetIdleTimers()
				if b.State == StateNapping && b.ExternalStatus == "IDLE" {
					b.transition(StateResting)
				}
				if c.HasWave {
					b.PettingUntil = now + b.Atlas.TimedRowTotalSec(3, pawWaveFrameMs)
					if !b.isSingle() {
						b.SquashVel += 0.45
					}
				} else {
					b.PettingUntil = -99
					if !b.isSingle() {
						b.SquashVel += 0.35
						b.startBlinkIfReady()
					}
				}
				b.SpawnParticles(ParticleHeart, 2)
			}
		}
	}
	b.LastHoverX, b.LastHoverY, b.HasLastHover = px, py, true
}

func (d *DragState) recordSample(px, py, now float64) {
	if n := len(d.holdSamples); n > 0 {
		last := &d.holdSamples[n-1]
		if now <= last.t+0.0005 {
			last.x, last.y = px, py
			return
		}
		if math.Hypot(px-last.x, py-last.y) < 0.25 && now-last.t < 0.008 {
			return
		}
	}
	d.holdSamples = append(d.holdSamples, holdSample{t: now, x: px, y: py})
	for len(d.holdSamples) > 2 && d.holdSamples[0].t < now-0.12 {
		d.holdSamples = d.holdSamples[1:]
	}
}

func (d *DragState) sampleVelocity(now, maxIdleSec float64) (vx, vy float64, ok bool) {
	if len(d.holdSamples) < 2 {
		return 0, 0, false
	}
	first, last := d.holdSamples[0], d.holdSamples[len(d.holdSamples)-1]
	if maxIdleSec > 0 && now > 0 && last.t > 0 && now-last.t > maxIdleSec {
		return 0, 0, true
	}
	dtS := last.t - first.t
	if dtS < 0.002 || !isFiniteFloat(dtS) {
		return 0, 0, false
	}
	return clampFloat((last.x-first.x)/dtS, -1400, 1400), clampFloat((last.y-first.y)/dtS, -1400, 1400), true
}

func (b *CatActor) advanceHoldFilter(now, fallbackDt float64) {
	effDt := fallbackDt
	if isFiniteFloat(now) && b.lastHoldAt > 0 && now >= b.lastHoldAt {
		effDt = now - b.lastHoldAt
	}
	if isFiniteFloat(now) && now > b.lastHoldAt {
		b.lastHoldAt = now
	}
	if effDt <= 1e-6 {
		b.X = b.HoldX
		return
	}
	effDt = clampFloat(effDt, 0.001, 0.05)
	prevX, prevY := b.HoldX, b.HoldY
	alphaPos := 1.0 - math.Exp(-effDt*dragPosRate)
	b.HoldX += (b.HoldTargetX - b.HoldX) * alphaPos
	b.HoldY += (b.HoldTargetY - b.HoldY) * alphaPos
	b.X = b.HoldX

	svx, svy, hasSample := b.DragState.sampleVelocity(now, 0.08)
	if !hasSample {
		svx, svy = (b.HoldX-prevX)/effDt, (b.HoldY-prevY)/effDt
	}
	alphaVel := 1.0 - math.Exp(-effDt*dragVelRate)
	b.HoldVX += (svx - b.HoldVX) * alphaVel
	b.HoldVY += (svy - b.HoldVY) * alphaVel
	if math.Abs(b.HoldVX) < 1.0 && math.Abs(svx) < 1.0 {
		b.HoldVX = 0
	}
	if math.Abs(b.HoldVY) < 1.0 && math.Abs(svy) < 1.0 {
		b.HoldVY = 0
	}
}

func (b *CatActor) PointerDown(px, py, now float64) {
	if b == nil || !isFiniteFloat(px) || !isFiniteFloat(py) || !isFiniteFloat(now) {
		return
	}
	b.Pressing, b.PressStartAt, b.PressX, b.PressY = true, now, px, py
	b.GrabDX, b.GrabDY, b.LastInteractAt = px-b.X, py-b.Y, now
	b.resetIdleTimers()
	b.holdSamples = append(b.holdSamples[:0], holdSample{t: now, x: px, y: py})
	if b.State == StateAirborne {
		b.engageHold(px, py, now)
	}
	b.MarkDirty()
}

func (b *CatActor) PointerMove(px, py, now float64) {
	if b == nil || !isFiniteFloat(px) || !isFiniteFloat(py) || !isFiniteFloat(now) {
		return
	}
	if !b.Pressing {
		b.UpdateCursor(px, py, now)
		return
	}
	b.LastInteractAt, b.RelaxElapsed = now, 0
	if b.State != StateHeld {
		if math.Hypot(px-b.PressX, py-b.PressY) < 4.0 {
			return
		}
		b.engageHold(px, py, now)
	}
	b.HoldTargetX, b.HoldTargetY = px, py
	b.DragState.recordSample(px, py, now)
	b.advanceHoldFilter(now, 0.008)
	b.MarkDirty()
}

func (b *CatActor) engageHold(px, py, now float64) {
	b.OnWindowPerch = false
	b.resetIdleTimers()
	b.transition(StateHeld)
	b.HoldX, b.HoldY, b.HoldTargetX, b.HoldTargetY = px, py, px, py
	b.HoldVX, b.HoldVY, b.lastHoldAt = 0, 0, now
	b.PendingClickAt, b.ClickCount = 0, 0
	b.MarkDirty()
}

func (b *CatActor) PointerUp(px, py, now float64) bool {
	if b == nil {
		return false
	}
	if !isFiniteFloat(px) || !isFiniteFloat(py) || !isFiniteFloat(now) {
		if b.Pressing || b.State == StateHeld {
			b.Pressing = false
			b.sanitizeCoordinates()
			b.Y, b.VX, b.VY = b.ActiveFloorY(), 0, 0
			b.transitionSteady()
			b.MarkDirty()
		}
		return false
	}
	wasHeld := b.State == StateHeld
	b.Pressing, b.LastInteractAt, b.RelaxElapsed = false, now, 0
	b.MarkDirty()
	if !wasHeld {
		b.ClickCount++
		b.PendingClickAt = now + 0.21
		return true
	}

	b.sanitizeCoordinates()
	vx, vy := clampFloat(b.HoldVX, -900, 900), clampFloat(b.HoldVY, -950, 950)
	if svx, svy, ok := b.DragState.sampleVelocity(now, 0.14); ok {
		vx, vy = clampFloat(svx, -900, 900), clampFloat(svy, -950, 950)
	}
	w, h := b.DisplaySize()
	minX, maxX := b.horizontalBounds()
	b.X, b.Y = clampFloat(b.HoldX, minX, maxX), b.HoldY+h*(1.0-holdAnchorTopRatio)

	if b.fitsActiveTopBar(w, 0.35) && math.Abs(b.Y-b.ActiveTopBar.TopY) <= 44.0 {
		b.OnWindowPerch, b.Y, b.VX, b.VY = true, b.ActiveTopBar.TopY, 0, 0
		b.transition(StatePerched)
		if !b.isSingle() {
			b.SquashVel += 1.3
		}
		return false
	}
	if b.Y >= b.FloorY {
		b.Y, b.VX, b.VY = b.FloorY, 0, 0
		if b.caps().HasFullJump {
			b.transition(StateTouchdown)
			b.SquashVel += 1.4
		} else {
			b.transition(StateResting)
			if !b.isSingle() {
				b.SquashVel += 1.1
			}
		}
		return false
	}
	b.VX, b.VY = vx*0.72, vy*0.72
	b.transition(StateAirborne)
	b.Flight = FlightDrop
	if math.Hypot(vx, vy) > 250 {
		b.Flight = FlightToss
	}
	return false
}

func pickRoamTargetX(curX, minX, maxX, minDist, distSpan float64) float64 {
	dir := 1.0
	if rand.Intn(2) == 0 {
		dir = -1.0
	}
	target := clampFloat(curX+dir*(minDist+rand.Float64()*distSpan), minX+10, maxX-10)
	if math.Abs(target-curX) < 28 {
		if curX > (minX+maxX)*0.5 {
			return math.Max(minX+10, curX-90)
		}
		return math.Min(maxX-10, curX+90)
	}
	return target
}

func stepSpring(pos, vel *float64, target, stiffness, damping, epsPos, epsVel, dt float64) bool {
	*vel += ((target-*pos)*stiffness - *vel*damping) * dt
	*pos += *vel * dt
	if math.Abs(*pos) < epsPos && math.Abs(*vel) < epsVel && target == 0 {
		*pos, *vel = 0, 0
		return false
	}
	return true
}

func (b *CatActor) computeGazeSector(now float64, temperament string) int {
	isCalm := (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone
	if !isCalm || !b.caps().HasGazeRows || b.HitTest(b.CursorX, b.CursorY) || (now-b.LastPurrAt) < 1.8 || (now-b.CursorUpdatedAt) > 2.2 {
		return -1
	}
	_, h := b.DisplaySize()
	dx, dyUp := b.CursorX-b.X, (b.Y-h*0.68)-b.CursorY
	dist, maxDist := math.Hypot(dx, dyUp), 360.0
	if temperament == "quiet" {
		maxDist = 200.0
	}
	if dist < 38.0 || dist > maxDist {
		return -1
	}
	deg := math.Mod(math.Atan2(dx, dyUp)*180.0/math.Pi+360.0, 360.0)
	sector := int(math.Round(deg/22.5)) % 16
	if b.PrevGazeSector >= 0 {
		diff := math.Mod(math.Abs(deg-float64(b.PrevGazeSector)*22.5), 360.0)
		if diff > 180.0 {
			diff = 360.0 - diff
		}
		if diff <= gazeHysteresisDeg {
			sector = b.PrevGazeSector
		}
	}
	return sector
}

func (b *CatActor) advanceGazeBlink(now float64, temperament string) {
	inCrouch := b.isCompanionCrouchActive(now)
	if !inCrouch {
		if sector := b.computeGazeSector(now, temperament); sector >= 0 {
			b.PrevGazeSector, b.BlinkStartAt = sector, -1
			return
		}
	}
	b.PrevGazeSector = -1
	if !b.canEnterNapping() && (b.ExternalStatus == "WAITING" || (!b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.RelaxElapsed > 240.0)) {
		b.BlinkStartAt = -1
		return
	}
	if b.caps().HasBlink && (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone && !inCrouch {
		if b.BlinkStartAt < 0 && b.ElapsedT >= b.BlinkNextAt {
			b.BlinkStartAt = b.ElapsedT
			b.MarkDirty()
		}
		if b.BlinkStartAt >= 0 {
			b.MarkDirty()
			if b.ElapsedT-b.BlinkStartAt >= b.Atlas.TimedRowTotalSec(0, blinkFrameMs) {
				b.BlinkStartAt, b.BlinkNextAt = -1, b.ElapsedT+3.0+rand.Float64()*2.0
			}
		}
	}
}

func (b *CatActor) resolvePendingClicks(now float64, isSingle bool) (singleClicked, doubleClicked bool) {
	if b.PendingClickAt <= 0 || now < b.PendingClickAt {
		return false, false
	}
	cnt := b.ClickCount
	b.PendingClickAt, b.ClickCount, b.LastInteractAt = 0, 0, now
	b.resetIdleTimers()
	b.MarkDirty()
	if cnt >= 2 {
		if !isSingle && b.canHopOrJump() {
			b.beginSmallHop(495, (rand.Float64()-0.5)*65)
			b.SpawnParticles(ParticleHeart, 3)
			return false, true
		}
		if !isSingle {
			if b.State == StateNapping {
				b.transition(StateResting)
			}
			b.SquashVel += 0.35
		}
		b.SpawnParticles(ParticleHeart, 2)
		return false, true
	}
	if b.State == StateNapping {
		b.transition(StateResting)
	}
	if now >= b.ClickCooldownUntil {
		b.ClickCooldownUntil = now + 1.5
		if isSingle {
			b.SpawnParticles(ParticleHeart, 1)
		} else {
			b.SquashVel += 0.35
			b.startBlinkIfReady()
		}
	}
	return true, false
}

func (b *CatActor) Step(dt, now float64, roam, temperament string) (singleClicked, doubleClicked bool) {
	if b == nil {
		return false, false
	}
	b.sanitizeCoordinates()
	if !isFiniteFloat(dt) || !isFiniteFloat(now) || dt <= 0 {
		return false, false
	}
	dt = clampFloat(dt, 0.001, 0.05)
	b.ElapsedT += dt
	b.StateElapsed += dt
	b.StatusElapsed += dt
	isSingle, c := b.isSingle(), b.caps()

	if ((b.State == StateStrolling || b.State == StateSprinting) && !c.HasWalk) ||
		(b.State == StateNapping && !b.canEnterNapping()) ||
		(b.State == StateDazed && !c.HasTilt) {
		b.transitionSteady()
	}
	if b.Gesture == GesturePawWave && !c.HasWave {
		b.Gesture, b.GestureElapsed = GestureNone, 0
	}
	if !c.HasBlink {
		b.BlinkStartAt = -1
	}
	if !c.HasYarnRow {
		b.IdlePlayUntil = -1
	}
	if !c.HasTilt {
		b.IdleTiltUntil = -1
	}

	singleClicked, doubleClicked = b.resolvePendingClicks(now, isSingle)
	if b.Gesture != GestureNone {
		b.GestureElapsed += dt
		b.MarkDirty()
		if b.GestureElapsed >= b.GestureDuration {
			b.Gesture, b.GestureElapsed = GestureNone, 0
		}
	}

	w, _ := b.DisplaySize()
	minX, maxX := b.horizontalBounds()
	if b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid {
		if pMin, pMax := math.Max(minX, b.ActiveTopBar.Left+w*0.4), math.Min(maxX, b.ActiveTopBar.Right-w*0.4); pMax >= pMin {
			minX, maxX = pMin, pMax
		}
	}

	if !isSingle && b.ExternalStatus == "IDLE" && !b.OnWindowPerch && !b.Pressing &&
		b.State != StateHeld && b.State != StateAirborne && now >= b.PettingUntil {
		if (now - b.LastNearCursorAt) >= 3.0 {
			prevRelax := b.RelaxElapsed
			b.RelaxElapsed += dt
			if (prevRelax < 90.0 && b.RelaxElapsed >= 90.0) || (prevRelax <= 240.0 && b.RelaxElapsed > 240.0) {
				b.MarkDirty()
			}
		}
		if b.RelaxElapsed > 240.0 && b.State == StateResting && b.canEnterNapping() {
			b.transition(StateNapping)
		}
		if b.RelaxElapsed < 90.0 && b.State == StateResting && b.Gesture == GestureNone && b.ElapsedT >= b.NextMicroEventAt {
			b.NextMicroEventAt = b.ElapsedT + 45.0 + rand.Float64()*75.0
			if (now-b.LastInteractAt) >= 15.0 && temperament != "quiet" {
				u := rand.Float64()
				switch {
				case c.HasYarnRow && u < 0.25:
					b.IdlePlayStartAt, b.IdlePlayUntil = b.ElapsedT, b.ElapsedT+6.0+rand.Float64()*3.0
					b.MarkDirty()
				case roam == "free" && c.HasWalk && ((c.HasYarnRow && u >= 0.25 && u < 0.40) || (!c.HasYarnRow && u < 0.15)):
					b.DestinationX = pickRoamTargetX(b.X, minX, maxX, 75.0, 115.0)
					b.transition(StateSprinting)
				case roam == "free" && b.canHopOrJump() && u >= 0.40 && u < 0.55:
					b.beginSmallHop(485+rand.Float64()*30, (rand.Float64()-0.5)*45)
				default:
					b.triggerIdleTiltOrBlink()
				}
			}
		}
	} else if isActiveWork(b.ExternalStatus) || b.State == StateHeld {
		b.RelaxElapsed = 0
	}

	floor := b.ActiveFloorY()
	squashTarget, swayTarget := 0.0, 0.0

	switch b.State {
	case StateHeld:
		b.MarkDirty()
		b.advanceHoldFilter(now, dt)
		squashTarget = -0.06
		if c.HasCustomHold {
			swayTarget = clampFloat(-b.HoldVX*0.032, -16.0, 16.0)
		}
	case StateAirborne:
		b.MarkDirty()
		prevY := b.Y
		b.VY += gravityAccel * dt
		b.X, b.Y = b.X+b.VX*dt, b.Y+b.VY*dt
		if b.X < minX || b.X > maxX {
			b.X = clampFloat(b.X, minX, maxX)
			b.VX = -b.VX * 0.55
		}
		if b.Flight == FlightHop {
			squashTarget, swayTarget = -clampFloat(math.Abs(b.VY)/6800.0, 0.03, 0.08), clampFloat(b.VX*0.012, -4, 4)
		} else {
			squashTarget, swayTarget = -math.Min(0.12, math.Abs(b.VY)/5600.0), clampFloat(b.VX*0.02, -8, 8)
		}
		if b.VY > 0 && prevY <= b.ActiveTopBar.TopY+12 && b.Y >= b.ActiveTopBar.TopY && b.fitsActiveTopBar(w, 0.35) {
			b.OnWindowPerch, floor = true, b.ActiveTopBar.TopY
		}
		if b.Y >= floor {
			b.updateFacingFromVx(b.VX)
			impact := math.Abs(b.VY)
			b.Y, b.VX, b.VY = floor, 0, 0
			if b.Flight == FlightHop {
				b.Squash, b.SquashVel = math.Max(b.Squash, 0.06), b.SquashVel+clampFloat(impact*0.0014, 0.55, 1.25)
				b.transitionSteady()
			} else {
				b.Squash, b.SquashVel = math.Max(b.Squash, 0.14), b.SquashVel+clampFloat(impact*0.0025, 1.10, 4.0)
				dustCnt := 3
				if impact > 450 {
					dustCnt = 5
				}
				b.SpawnParticles(ParticleDust, dustCnt)
				switch {
				case b.Flight == FlightToss && impact > dazeImpactThreshold:
					b.SpawnParticles(ParticleStar, 3)
					if c.HasTilt {
						b.transition(StateDazed)
					} else {
						b.transitionSteady()
					}
				case !c.HasFullJump || (b.OnWindowPerch && b.Flight != FlightLeap):
					b.transitionSteady()
				default:
					b.transition(StateTouchdown)
				}
			}
		}
	case StateCoiling:
		b.MarkDirty()
		squashTarget = 0.14
		if b.StateElapsed >= 0.06 {
			b.updateFacingFromVx(b.CoilLaunchVx)
			b.VY, b.VX = -b.CoilLaunchVy, b.CoilLaunchVx
			b.transition(StateAirborne)
			b.Flight = FlightLeap
		}
	case StateTouchdown:
		b.MarkDirty()
		squashTarget = 0.16
		if !c.HasFullJump || b.StateElapsed >= 0.16 {
			b.transitionSteady()
		}
	case StateDazed:
		b.MarkDirty()
		swayTarget = math.Sin(b.StateElapsed*9.0) * 6.0
		if b.StateElapsed >= 2.3 {
			b.transition(StateResting)
			b.TriggerGesture(GestureHeadShake)
		}
	case StateStrolling, StateSprinting:
		b.Y = floor
		if !c.HasWalk {
			b.transitionSteady()
			break
		}
		b.MarkDirty()
		speed, freq := strollSpeed, 9.5
		if b.State == StateSprinting {
			speed, freq = sprintSpeed, 14.5
		}
		if dx := b.DestinationX - b.X; math.Abs(dx) <= speed*dt+2 {
			b.X = clampFloat(b.DestinationX, minX, maxX)
			b.transitionSteady()
		} else {
			dir := math.Copysign(1.0, dx)
			b.Facing, b.X = dir, clampFloat(b.X+dir*speed*dt, minX, maxX)
			swayTarget = math.Sin(b.ElapsedT*freq) * 5.0
			if b.State == StateSprinting {
				if b.NextDustAt -= dt; b.NextDustAt <= 0 {
					b.NextDustAt = 0.16
					b.SpawnParticles(ParticleDust, 1)
				}
			}
		}
	case StateNapping:
		b.Y = floor
		if !b.canEnterNapping() {
			b.transitionSteady()
			break
		}
		if b.NextSleepZAt -= dt; b.NextSleepZAt <= 0 {
			b.NextSleepZAt = 1.60
			b.SpawnParticles(ParticleZ, 1)
		}
	case StateResting, StatePerched:
		b.Y = floor
		if b.State == StatePerched && !b.OnWindowPerch && b.StateElapsed >= 5.5 {
			b.transition(StateResting)
		}
		if !b.OnWindowPerch && b.RelaxElapsed < 90.0 && b.ElapsedT >= b.IdlePlayUntil &&
			roam == "free" && temperament != "quiet" && b.ElapsedT >= b.NextDecisionAt {
			b.decideRoam(temperament, minX, maxX)
		}
	}

	if isSingle {
		b.Squash, b.SquashVel, b.SwayAngle, b.SwayVel, b.BlinkStartAt = 0, 0, 0, 0, -1
		if b.State == StateTouchdown {
			b.transitionSteady()
		}
	} else {
		if stepSpring(&b.SwayAngle, &b.SwayVel, swayTarget, 155.0, 14.5, 0.05, 0.1, dt) {
			b.MarkDirty()
		}
		if stepSpring(&b.Squash, &b.SquashVel, squashTarget, squashStiffness, squashDamping, 0.001, 0.005, dt) {
			b.MarkDirty()
		}
		b.advanceGazeBlink(now, temperament)
	}

	if len(b.Particles) > 0 {
		b.MarkDirty()
		kept := b.Particles[:0]
		for _, p := range b.Particles {
			p.Age += dt
			if p.Age < p.Life && isFiniteFloat(p.X) && isFiniteFloat(p.Y) {
				p.X, p.Y = p.X+p.VX*dt, p.Y+p.VY*dt
				if p.Kind == ParticleHeart || p.Kind == ParticleZ {
					p.X += math.Sin(p.Age*4.0+p.Phase) * 14 * dt
				}
				if isFiniteFloat(p.X) && isFiniteFloat(p.Y) {
					kept = append(kept, p)
				}
			}
		}
		b.Particles = kept
	}

	b.sanitizeCoordinates()

	if b.Atlas != nil && (b.State == StateResting || b.State == StatePerched || b.State == StateNapping) {
		r, col, m := b.selectCell(now, temperament)
		r, col = b.Atlas.ResolveNonEmptyCell(r, col)
		sig := uint64(r)<<16 | uint64(col)<<8 | uint64(b.State)
		if m {
			sig |= 1 << 24
		}
		if sig != b.lastPoseSig {
			b.lastPoseSig, b.dirtyFlag, b.settledFrames = sig, true, 0
		}
	}
	if !b.IsHighFreqActive(now) && len(b.Particles) == 0 {
		if b.settledFrames++; b.settledFrames > 2 {
			b.dirtyFlag = false
		}
	} else {
		b.settledFrames, b.dirtyFlag = 0, true
	}
	return singleClicked, doubleClicked
}

func (b *CatActor) updateFacingFromVx(vx float64) {
	if math.Abs(vx) > 15.0 {
		b.Facing = math.Copysign(1.0, vx)
	}
}

func (b *CatActor) isCompanionCrouchActive(now float64) bool {
	if b == nil || !b.caps().HasRead || b.Pressing || b.Gesture != GestureNone ||
		now < b.PettingUntil || b.ExternalStatus == "ATTENTION" || (now-b.LastNearCursorAt) < 3.0 {
		return false
	}
	if b.OnWindowPerch {
		return (b.State == StatePerched || b.State == StateResting) && b.StateElapsed >= 1.2
	}
	return b.ExternalStatus == "IDLE" && b.State == StateResting && b.RelaxElapsed >= 90.0 && b.RelaxElapsed <= 240.0
}

func (b *CatActor) beginSmallHop(hopVy, vx float64) {
	if b == nil || !b.canHopOrJump() {
		return
	}
	b.OnWindowPerch = false
	b.updateFacingFromVx(vx)
	b.VY, b.VX, b.Squash, b.SquashVel = -clampFloat(hopVy, 465.0, 525.0), vx, -0.05, -0.75
	b.transition(StateAirborne)
	b.Flight = FlightHop
	b.MarkDirty()
}

func (b *CatActor) beginCoilLeap(jumpVy, vx float64) {
	if b == nil || !b.canHopOrJump() {
		return
	}
	b.OnWindowPerch = false
	b.CoilLaunchVy, b.CoilLaunchVx = clampFloat(jumpVy, 825.0, 1320.0), vx
	b.Squash, b.SquashVel = math.Max(b.Squash, 0.10), math.Max(b.SquashVel, 1.4)
	b.transition(StateCoiling)
	b.MarkDirty()
}

func (b *CatActor) decideRoam(temperament string, minX, maxX float64) {
	if b == nil {
		return
	}
	working, c := isActiveWork(b.ExternalStatus), b.caps()
	if temperament == "lively" {
		b.NextDecisionAt = b.ElapsedT + 8.0 + rand.Float64()*8.0
	} else {
		b.NextDecisionAt = b.ElapsedT + 24.0 + rand.Float64()*22.0
	}
	if b.isSingle() {
		return
	}
	w, _ := b.DisplaySize()
	if c.HasFullJump && !b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid && rand.Float64() < 0.22 {
		barW, dy := b.ActiveTopBar.Right-b.ActiveTopBar.Left, b.FloorY-b.ActiveTopBar.TopY
		if barW >= w*1.4 && dy >= 40 && dy <= 420 {
			targetX := clampFloat(b.X, b.ActiveTopBar.Left+w*0.5, b.ActiveTopBar.Right-w*0.5)
			needVy := clampFloat(math.Sqrt(2.0*gravityAccel*clampFloat(dy+38.0, 158.0, 418.0)), 825.0, 1320.0)
			tPerch := (needVy + math.Sqrt(math.Max(0, needVy*needVy-2.0*gravityAccel*dy))) / gravityAccel
			b.beginCoilLeap(needVy, clampFloat((targetX-b.X)/math.Max(0.35, tPerch), -360, 360))
			return
		}
	}
	roll := rand.Float64()
	if c.HasWalk && roll < 0.66 {
		minDist, span := 60.0, 120.0
		if temperament == "lively" {
			minDist, span = 100.0, 180.0
		}
		b.DestinationX = pickRoamTargetX(b.X, minX, maxX, minDist, span)
		if temperament == "lively" && !working && roll < 0.25 {
			b.transition(StateSprinting)
		} else {
			b.transition(StateStrolling)
		}
		return
	}
	if !working && b.canHopOrJump() && ((c.HasWalk && roll >= 0.66 && roll < 0.84) || (!c.HasWalk && roll < 0.30)) {
		b.beginSmallHop(485+rand.Float64()*35, (rand.Float64()-0.5)*50)
		return
	}
	if c.HasFullJump && !working && temperament == "lively" && roll >= 0.84 && roll < 0.90 && (maxX-minX) >= 220 {
		dir := 1.0
		if b.X > (minX+maxX)*0.5 {
			dir = -1.0
		}
		target := clampFloat(b.X+dir*(180.0+rand.Float64()*110.0), minX+16, maxX-16)
		leapVy := 890.0 + rand.Float64()*180.0
		b.beginCoilLeap(leapVy, clampFloat((target-b.X)/math.Max(0.45, (2.0*leapVy)/gravityAccel), -320, 320))
		return
	}
	if !working {
		b.triggerIdleTiltOrBlink()
	} else {
		b.startBlinkIfReady()
	}
}

func (b *CatActor) transition(next CatMotionState) {
	if b.State != next {
		b.PrevState, b.State, b.StateElapsed = b.State, next, 0
		b.MarkDirty()
		if next != StateResting && next != StatePerched && next != StateTouchdown {
			b.PrevGazeSector, b.BlinkStartAt = -1, -1
		}
	}
}

func (b *CatActor) IsInteractiveMotion() bool {
	if b == nil {
		return false
	}
	switch b.State {
	case StateHeld, StateAirborne, StateCoiling, StateTouchdown, StateSprinting:
		return true
	default:
		return b.Pressing
	}
}

func (b *CatActor) hasHighFreqParticles() bool {
	if b == nil || len(b.Particles) == 0 {
		return false
	}
	if b.State != StateNapping {
		return true
	}
	for _, p := range b.Particles {
		if p.Kind != ParticleZ {
			return true
		}
	}
	return false
}

func (b *CatActor) IsHighFreqActive(now float64) bool {
	if b.IsInteractiveMotion() || b.State == StateStrolling || b.State == StateDazed {
		return true
	}
	if b.Gesture != GestureNone || b.hasHighFreqParticles() || math.Abs(b.Squash) > 0.004 || math.Abs(b.SquashVel) > 0.01 || math.Abs(b.SwayAngle) > 0.2 {
		return true
	}
	if (b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil) || (b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil) {
		return true
	}
	return now < b.PettingUntil || b.PendingClickAt > 0 || b.BlinkStartAt >= 0 || isActiveWork(b.ExternalStatus)
}

func (b *CatActor) CurrentPose(now float64, temperament string) PetPose {
	return b.CurrentPoseMode(now, temperament, true)
}

func (b *CatActor) CurrentPoseMode(now float64, temperament string, softwareFrame bool) PetPose {
	if b == nil {
		return PetPose{}
	}
	b.sanitizeCoordinates()
	now = finiteOr(now, b.ElapsedT)
	row, col, mirrored := b.selectCell(now, temperament)
	if b.Atlas != nil {
		row, col = b.Atlas.ResolveNonEmptyCell(row, col)
	}
	baseW, baseH := b.DisplaySize()

	isSingle, c := b.isSingle(), b.caps()
	breath := 0.0
	if (b.State == StateResting || b.State == StatePerched || b.State == StateNapping) && b.Gesture == GestureNone {
		if isSingle {
			breath = math.Sin(b.ElapsedT*1.8) * 0.006
		} else {
			breath = math.Sin(b.ElapsedT*2.3) * 0.012
		}
	}
	sx, sy := 1.0, 1.0+breath
	if !isSingle {
		sx, sy = 1.0+b.Squash*0.22-breath*0.45, 1.0-b.Squash*0.20+breath
	}

	tilt := 0.0
	if !isSingle {
		switch {
		case b.State == StateHeld && c.HasCustomHold:
			tilt = clampFloat(b.SwayAngle*0.28, -5.0, 5.0)
		case b.State == StateSprinting && c.HasWalk:
			tilt = math.Copysign(3.5, b.Facing)
		case b.State == StateAirborne && b.canHopOrJump() && c.HasFrontJump && !c.HasDirectionalJump:
			if b.Flight == FlightLeap && math.Abs(b.VX) > 1.0 {
				avx := math.Abs(b.VX)
				mag := avx * (4.0 / 15.0)
				if avx > 15.0 {
					mag = clampFloat(4.0+(avx-15.0)/160.0*2.0, 4.0, 6.0)
				}
				tilt = math.Copysign(mag, b.VX)
			} else if b.Flight == FlightHop && math.Abs(b.VX) > 2.0 {
				tilt = clampFloat(b.VX*0.10, -4.0, 4.0)
			}
		}
	}

	drawW, drawH := max(16, int(math.Round(baseW*sx))), max(16, int(math.Round(baseH*sy)))
	seatRatio, perchTuck, footYCore, footL, footR := b.seatMetrics(row, col, mirrored)
	floor := b.ActiveFloorY()

	centerX := b.X
	if b.State == StateHeld {
		centerX = b.HoldX
	} else if b.Gesture == GestureTremble {
		centerX += math.Sin(b.GestureElapsed*45.0) * 3.0
	}
	drawLeft := centerX - float64(drawW)*0.5
	drawTop := b.Y - float64(drawH)*seatRatio + perchTuck
	if b.State == StateHeld {
		drawTop = b.HoldY - float64(drawH)*holdAnchorTopRatio
	}

	actualPawY := drawTop + float64(drawH)*footYCore
	liftH := math.Max(0.0, floor-b.Y)
	if b.State == StateHeld {
		liftH = math.Max(0.0, floor-actualPawY)
	}

	rawHeadY := drawTop + float64(drawH)*b.Atlas.TopYRatio(row, col)
	if !b.HasInitHeadY {
		b.SmoothedHeadY, b.HasInitHeadY = rawHeadY, true
	} else {
		b.SmoothedHeadY += (rawHeadY - b.SmoothedHeadY) * 0.28
	}

	shadowX := drawLeft + float64(drawW)*(footL+footR)*0.5
	shadowRX := clampFloat((footR-footL)*float64(drawW)*0.56, float64(drawW)*0.19, float64(drawW)*0.40)
	shadowRY := clampFloat(baseH*0.036, 3.6, 5.4)
	shadowY, shadowAlpha := math.Min(floor-1.5, actualPawY-shadowRY*0.55), 0.34
	if b.OnWindowPerch && b.State != StateHeld {
		shadowRY, shadowY, shadowAlpha = clampFloat(baseH*0.022, 2.2, 3.2), floor+1.0, shadowAlpha*0.62
	}
	if liftH > 0 {
		if !b.OnWindowPerch || b.State == StateHeld {
			shadowY = math.Min(floor-1.5, floor-shadowRY*0.55)
		}
		t := clampFloat(liftH/(baseH*0.85), 0.0, 1.0)
		shadowRX *= 1.0 - 0.42*t
		shadowAlpha *= 1.0 - 0.72*t
		if b.State == StateHeld && liftH > baseH*0.85 {
			highFade := clampFloat(1.0-(liftH-baseH*0.85)/(baseH*0.65), 0.0, 1.0)
			shadowAlpha *= highFade
			shadowRX *= 0.5 + 0.5*highFade
		}
	}

	var frame *image.NRGBA
	if softwareFrame && b.Atlas != nil {
		frame = b.Atlas.ScaledFrame(row, col, mirrored, drawW, drawH, tilt)
	}
	return PetPose{
		Frame: frame, Row: row, Col: col, GPURow: row, GPUCol: col, Mirrored: mirrored, TiltDeg: tilt,
		DrawLeft: drawLeft, DrawTop: drawTop, DrawW: drawW, DrawH: drawH,
		HeadX: centerX, HeadTopY: b.SmoothedHeadY,
		ShadowX: shadowX, ShadowY: shadowY, ShadowRX: shadowRX, ShadowRY: shadowRY, ShadowAlpha: shadowAlpha,
	}
}

func (b *CatActor) isJumpLeftward() bool {
	vx := b.VX
	if b.State == StateCoiling {
		vx = b.CoilLaunchVx
	}
	return vx < -15.0 || (math.Abs(vx) <= 15.0 && b.Facing < 0)
}

func (b *CatActor) jumpMirrored() bool {
	return (b.Atlas == nil || (!b.Atlas.HasDirectionalJump && !b.Atlas.HasFrontJump)) && b.isJumpLeftward()
}

func gazeSectorCell(sector int) (int, int, bool) {
	if sector < 8 {
		return 9, sector, false
	}
	return 10, sector - 8, false
}

func (b *CatActor) timedCell(row int, ms []int, t float64, clamped bool) (int, int, bool) {
	return row, b.Atlas.PickTimedCol(row, ms, t, clamped), false
}

func (b *CatActor) sleepOrReadCell(c *SpriteAtlas, t float64) (int, int, bool) {
	if c.HasSleep {
		return b.timedCell(6, napFrameMs, t, false)
	}
	if c.HasRead {
		return b.timedCell(8, focusFrameMs, t, false)
	}
	return 0, 0, false
}

func (b *CatActor) selectAirborneCell(c *SpriteAtlas) (int, int, bool) {
	if !c.HasFullJump && !c.HasHopCell {
		return 0, 0, false
	}
	mir := b.jumpMirrored()
	if b.Flight == FlightHop {
		if c.hasDedicatedHop {
			return 4, 1, mir
		}
		return 4, 0, mir
	}
	if c.HasDirectionalJump {
		if b.isJumpLeftward() {
			return 4, 3, false
		}
		return 4, 2, false
	}
	if c.HasFrontJump && !c.HasFullJump {
		return 4, 2, false
	}
	if b.VY < -180 {
		if c.HasFullJump {
			return 4, 0, mir
		}
		return 4, 1, mir
	}
	if b.VY > 120 {
		return 4, 3, mir
	}
	return 4, 2, mir
}

// selectCell 为零副作用纯函数：仅将当前 CatActor 只读状态映射为 (row, col, mirrored)，绝不修改任何字段。
func (b *CatActor) selectCell(now float64, temperament string) (int, int, bool) {
	if b == nil || b.Atlas == nil || b.isSingle() {
		return 0, 0, false
	}
	c := b.caps()
	switch b.State {
	case StateHeld:
		if !c.HasCustomHold {
			return 0, 0, false
		}
		col := 5
		if (b.HoldVX > 28 && c.HasHoldSwayLeft) || (b.HoldVX < -28 && !c.HasHoldSwayRight && c.HasHoldSwayLeft) {
			col = 6
		} else if (b.HoldVX < -28 && c.HasHoldSwayRight) || (b.HoldVX > 28 && !c.HasHoldSwayLeft && c.HasHoldSwayRight) {
			col = 7
		}
		return 4, col, false
	case StateCoiling:
		return 0, 0, false
	case StateAirborne:
		return b.selectAirborneCell(c)
	case StateTouchdown:
		if !b.canHopOrJump() {
			return 0, 0, false
		}
		return 4, 4, b.jumpMirrored()
	}

	if b.State == StateDazed || b.ExternalStatus == "ERROR" || b.Gesture == GestureTremble {
		if !c.HasTilt {
			return 0, 0, false
		}
		t := b.ElapsedT
		if b.State == StateDazed {
			t = b.StateElapsed
		}
		return b.timedCell(5, dazedFrameMs, t, false)
	}

	if b.State == StateStrolling || b.State == StateSprinting {
		if !c.HasWalk {
			return 0, 0, false
		}
		fps := 8.2
		if b.State == StateSprinting {
			fps = 12.5
			if wf := b.Atlas.Variant.WalkFrames; wf > 1 && wf <= 4 {
				fps = 11.5
			}
		}
		step := int(math.Floor(b.ElapsedT * fps))
		if b.Facing < 0 && b.Atlas.Asymmetric {
			return 2, b.Atlas.PickLoopCol(2, step), false
		}
		return 1, b.Atlas.PickLoopCol(1, step), b.Facing < 0
	}

	if b.Gesture == GesturePawWave {
		if c.HasWave {
			return b.timedCell(3, pawWaveFrameMs, b.GestureElapsed, true)
		}
		return 0, 0, false
	}

	if b.State == StateNapping || b.ExternalStatus == "WAITING" {
		return b.sleepOrReadCell(c, b.StateElapsed)
	}

	if isActiveWork(b.ExternalStatus) && b.State == StateResting && b.Gesture == GestureNone {
		planned := planWorkActivity(b.ExternalStatus, temperament, b.StatusElapsed, b.ActorSeed)
		switch planned.kind {
		case workPlay:
			if c.HasYarnRow {
				return b.timedCell(7, yarnPlayFrameMs, planned.localElapsed, false)
			}
			if c.HasRead {
				return b.timedCell(8, focusFrameMs, planned.localElapsed, false)
			}
		case workFocus:
			if c.HasRead {
				return b.timedCell(8, focusFrameMs, planned.localElapsed, false)
			}
		case workRest:
			return b.sleepOrReadCell(c, planned.localElapsed)
		case workGreet:
			if c.HasWave {
				return b.timedCell(3, pawWaveFrameMs, planned.localElapsed, false)
			}
		case workGlance:
			if c.HasGazeRows {
				return gazeSectorCell(planned.glanceSector)
			}
		}
		return 0, 0, false
	}

	if now < b.PettingUntil && b.State != StateNapping && c.HasWave {
		return b.timedCell(3, pawWaveFrameMs, now-b.LastPurrAt, true)
	}

	if !b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.State == StateResting && b.Gesture == GestureNone {
		if b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil && c.HasYarnRow {
			tPlay := b.ElapsedT
			if b.IdlePlayStartAt > 0 && b.ElapsedT >= b.IdlePlayStartAt {
				tPlay = b.ElapsedT - b.IdlePlayStartAt
			}
			return b.timedCell(7, yarnPlayFrameMs, tPlay, false)
		}
		if b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil && c.HasTilt {
			return b.timedCell(5, dazedFrameMs, b.ElapsedT, false)
		}
	}

	if b.isCompanionCrouchActive(now) {
		tCrouch := b.StateElapsed - 1.2
		if !b.OnWindowPerch {
			tCrouch = b.RelaxElapsed - 90.0
		}
		return b.timedCell(8, focusFrameMs, math.Max(0, tCrouch), false)
	}

	if sector := b.computeGazeSector(now, temperament); sector >= 0 {
		return gazeSectorCell(sector)
	}

	if b.BlinkStartAt >= 0 && c.HasBlink {
		if be := b.ElapsedT - b.BlinkStartAt; be >= 0 && be < b.Atlas.TimedRowTotalSec(0, blinkFrameMs) {
			return b.timedCell(0, blinkFrameMs, be, false)
		}
	}
	return 0, 0, false
}

var statusAliases = map[string]string{
	"": "IDLE", "IDLE": "IDLE", "READY": "IDLE", "STOP": "IDLE",
	"DONE": "DONE", "COMPLETED": "DONE",
	"THINKING": "THINKING", "PLANNING": "THINKING",
	"READING": "READING", "SEARCHING": "READING",
	"CODING": "CODING", "EDITING": "CODING", "WRITING": "CODING",
	"WORKING": "WORKING", "RUNNING": "WORKING", "RUNNING_CMD": "WORKING", "BUSY": "WORKING",
	"WAITING": "WAITING", "SLEEP": "WAITING", "RESTING": "WAITING",
	"ATTENTION": "ATTENTION", "WAITING_USER": "ATTENTION", "APPROVAL_REQUIRED": "ATTENTION",
	"ERROR": "ERROR", "FAILED": "ERROR",
}

func normalizeStatus(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if norm, ok := statusAliases[s]; ok {
		return norm
	}
	return s
}

func isActiveWork(st string) bool {
	return st == "THINKING" || st == "READING" || st == "CODING" || st == "WORKING"
}

var statusBadgeLabels = map[string]string{
	"THINKING":  "思考中",
	"READING":   "阅读检索",
	"CODING":    "编写修改",
	"WORKING":   "执行任务",
	"DONE":      "已完成",
	"ATTENTION": "待确认",
	"WAITING":   "休眠小憩",
	"ERROR":     "遇到异常",
}

func defaultBadgeForStatus(st string) string {
	if lbl, ok := statusBadgeLabels[normalizeStatus(st)]; ok {
		return lbl
	}
	return "待命"
}

var statusThemeRGB = map[string][2][3]uint8{
	"THINKING":  {{0x6B, 0x8E, 0xAD}, {0x7F, 0xA2, 0xC2}},
	"READING":   {{0x6B, 0x8E, 0xAD}, {0x7F, 0xA2, 0xC2}},
	"CODING":    {{0x6F, 0x9E, 0x84}, {0x82, 0xB2, 0x97}},
	"WORKING":   {{0x6F, 0x9E, 0x84}, {0x82, 0xB2, 0x97}},
	"DONE":      {{0x9C, 0xA8, 0x8E}, {0xAE, 0xB9, 0xA0}},
	"ATTENTION": {{0xD9, 0x8A, 0x36}, {0xE5, 0xA9, 0x5C}},
	"ERROR":     {{0xC8, 0x5A, 0x4A}, {0xE0, 0x89, 0x80}},
}

func statusDotRGBForTheme(st, alertLevel string, isDark bool) (uint8, uint8, uint8) {
	norm := normalizeStatus(st)
	if norm == "ATTENTION" && strings.EqualFold(strings.TrimSpace(alertLevel), "terracotta") {
		norm = "ERROR"
	}
	pair, ok := statusThemeRGB[norm]
	if !ok {
		pair = [2][3]uint8{{0x8A, 0x96, 0x88}, {0x9B, 0xA7, 0x99}}
	}
	idx := 0
	if isDark {
		idx = 1
	}
	return pair[idx][0], pair[idx][1], pair[idx][2]
}

func FrameIntervalMsForMotion(fps int, interactive, active bool) int {
	if interactive {
		return 16
	}
	if !active {
		return 100
	}
	if fps >= 60 {
		return 16
	}
	return 33
}

func isFiniteFloat(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func clampInt(v, lo, hi int) int   { return min(max(v, lo), max(lo, hi)) }
func minInt(a, b int) int          { return min(a, b) }
func maxInt(a, b int) int          { return max(a, b) }

func clampFloat(v, lo, hi float64) float64 {
	if hi < lo {
		hi = lo
	}
	if math.IsNaN(v) || math.IsInf(v, -1) || v < lo {
		return lo
	}
	if math.IsInf(v, 1) || v > hi {
		return hi
	}
	return v
}
