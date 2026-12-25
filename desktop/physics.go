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
	Kind                                 PetParticleKind
	X, Y, VX, VY, Age, Life, Size, Phase float64
	R, G, B                              uint8
}

const (
	gravityAccel, holdAnchorTopRatio, gazeHysteresisDeg = 2080.0, 0.15, 17.5
	squashStiffness, squashDamping, dazeImpactThreshold = 245.0, 13.2, 920.0
	strollSpeed, sprintSpeed, maxPlayBurstSec           = 74.0, 176.0, 3.2
	dragPosRate, dragVelRate                            = 64.0, 28.0
)

var (
	blinkFrameMs    = []int{300, 95, 105, 125, 130, 310}
	pawWaveFrameMs  = []int{110, 150, 160, 140, 140, 130, 150, 140}
	dazedFrameMs    = []int{200, 160, 160, 165, 165, 165, 165, 340}
	napFrameMs      = []int{280, 240, 230, 230, 240, 440}
	yarnPlayFrameMs = []int{120, 120, 110, 110, 115, 115, 130, 130}
	focusFrameMs    = []int{420, 200, 205, 225, 205, 490}
	calmLookDirs    = [8]int{1, 2, 3, 4, 12, 13, 14, 15}
	zeroSpriteAtlas SpriteAtlas
)

type workKind int

const (
	workCalm workKind = iota
	workFocus
	workPlay
	workRest
	workGlance
	workGreet
)

type workWeight struct {
	k workKind
	w int
}

var workProfiles = map[string][]workWeight{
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

func splitMix64(seed, stream uint64) uint64 {
	z := seed + stream*0xd1b54a32d192ed03
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func unitSample64(seed, stream uint64) float64 {
	return float64(splitMix64(seed, stream)>>11) * (1.0 / 9007199254740992.0)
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
	CoilLaunchVy, CoilLaunchVx, Squash, SquashVel           float64
	SmoothedHeadY                                           float64
	PerchAllowed, OnWindowPerch, HasInitHeadY               bool
	ActiveTopBar                                            ActiveWindowTopBar
}

type DragState struct {
	Pressing                                       bool
	PressX, PressY                                 float64
	HoldX, HoldY, HoldTargetX, HoldTargetY         float64
	HoldVX, HoldVY, SwayAngle, SwayVel, lastHoldAt float64
	holdSamples                                    []holdSample
}

type IdlePlanner struct {
	State                                          CatMotionState
	StateElapsed, ElapsedT, StatusElapsed          float64
	Flight                                         FlightOrigin
	Gesture                                        MicroGesture
	GestureElapsed, GestureDuration                float64
	ExternalStatus                                 string
	RelaxElapsed, LastInteractAt                   float64
	IdlePlayStartAt, IdlePlayUntil, IdleTiltUntil  float64
	NextMicroEventAt, NextDecisionAt, NextSleepZAt float64
	NextDustAt, PendingClickAt, ClickCooldownUntil float64
	ClickCount                                     int
	PetStrokePx, LastPurrAt, PettingUntil          float64
	LastHoverX, LastHoverY                         float64
	HasLastHover                                   bool
}

type GazeBlink struct {
	CursorX, CursorY, CursorUpdatedAt, LastNearCursorAt float64
	BlinkNextAt, BlinkStartAt                           float64
	PrevGazeSector                                      int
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

func finiteOr(v, fb float64) float64 {
	if isFiniteFloat(v) {
		return v
	}
	return fb
}

func sanitizeSpanEnd(end *float64, start, def float64, strict bool) {
	if !isFiniteFloat(*end) || *end < start || (strict && *end == start) {
		*end = start + def
	}
}

func NewCatActor(actorID string, atlas *SpriteAtlas, wL, wT, wR, wB, scale, startX float64, _ bool) *CatActor {
	wL, wT = finiteOr(wL, 0), finiteOr(wT, 0)
	sanitizeSpanEnd(&wR, wL, 1440, true)
	sanitizeSpanEnd(&wB, wT, 860, true)
	if !isFiniteFloat(scale) || scale <= 0 {
		scale = 1.0
	}
	var seed uint64 = 14695981039346656037
	for i := 0; i < len(actorID); i++ {
		seed = (seed ^ uint64(actorID[i])) * 1099511628211
	}
	if seed == 0 {
		seed = 1
	}
	fy := wB - 2.0
	b := &CatActor{
		ActorID: actorID, ActorSeed: seed, Atlas: atlas,
		Kinematics: Kinematics{
			Scale: scale, WorkLeft: wL, WorkTop: wT, WorkRight: wR, WorkBottom: wB,
			FloorY: fy, X: finiteOr(startX, wR-120.0), Y: fy, Facing: -1, PerchAllowed: true,
		},
		IdlePlanner: IdlePlanner{
			State: StateResting, ExternalStatus: "IDLE",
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
	lo, hi := b.xBounds()
	b.X = clampFloat(b.X, lo, hi)
	return b
}

func (b *CatActor) isSingle() bool        { return b != nil && b.Atlas != nil && b.Atlas.IsSingleImage }
func (b *CatActor) canNap() bool          { c := b.caps(); return c.HasSleep || c.HasRead }
func (b *CatActor) canJump() bool         { c := b.caps(); return c.HasHopCell || c.HasFullJump }
func (b *CatActor) resetIdle()            { b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = 0, -1, -1 }
func (b *CatActor) MarkDirty()            { b.dirtyFlag, b.settledFrames = true, 0 }
func (b *CatActor) IsVisuallyDirty() bool { return b.dirtyFlag }

func (b *CatActor) caps() *SpriteAtlas {
	if b == nil || b.Atlas == nil || b.Atlas.IsSingleImage {
		return &zeroSpriteAtlas
	}
	return b.Atlas
}

func (b *CatActor) xBounds() (float64, float64) {
	w, _ := b.DisplaySize()
	lo := b.WorkLeft + w*0.5 + 14
	return lo, math.Max(lo, b.WorkRight-w*0.5-14)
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
	b.WorkLeft, b.WorkTop = finiteOr(b.WorkLeft, 0), finiteOr(b.WorkTop, 0)
	sanitizeSpanEnd(&b.WorkRight, b.WorkLeft, 1440, false)
	sanitizeSpanEnd(&b.WorkBottom, b.WorkTop, 860, false)
	b.FloorY = finiteOr(b.FloorY, b.WorkBottom-2.0)

	w, _ := b.DisplaySize()
	lo, hi := b.xBounds()
	if !isFiniteFloat(b.X) {
		b.X = clampFloat(b.WorkRight-w*0.5-64, lo, hi)
	} else if b.State != StateHeld {
		b.X = clampFloat(b.X, lo, hi)
	}
	fl := finiteOr(b.ActiveFloorY(), b.FloorY)
	if !isFiniteFloat(b.Y) || (b.State != StateHeld && b.State != StateAirborne) {
		b.Y = fl
	} else if b.State == StateAirborne {
		b.Y = clampFloat(b.Y, b.WorkTop-480, math.Max(b.WorkTop, b.FloorY+64))
	}
	b.VX, b.VY = finiteOr(b.VX, 0), finiteOr(b.VY, 0)
	b.HoldVX, b.HoldVY = finiteOr(b.HoldVX, 0), finiteOr(b.HoldVY, 0)
	b.Squash, b.SquashVel = finiteOr(b.Squash, 0), finiteOr(b.SquashVel, 0)
	b.SwayAngle, b.SwayVel = finiteOr(b.SwayAngle, 0), finiteOr(b.SwayVel, 0)
	b.HoldX, b.HoldY = finiteOr(b.HoldX, b.X), finiteOr(b.HoldY, b.Y)
	b.HoldTargetX, b.HoldTargetY = finiteOr(b.HoldTargetX, b.HoldX), finiteOr(b.HoldTargetY, b.HoldY)
	b.DestinationX = finiteOr(b.DestinationX, b.X)
	if !isFiniteFloat(b.SmoothedHeadY) {
		b.SmoothedHeadY, b.HasInitHeadY = b.Y, false
	}
	b.ElapsedT = math.Max(0, finiteOr(b.ElapsedT, 0))
	b.StateElapsed = math.Max(0, finiteOr(b.StateElapsed, 0))
	b.StatusElapsed = math.Max(0, finiteOr(b.StatusElapsed, 0))
}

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

func (b *CatActor) fitsTopBar(w, m float64) bool {
	return b.PerchAllowed && b.ActiveTopBar.Valid && b.X >= b.ActiveTopBar.Left+w*m && b.X <= b.ActiveTopBar.Right-w*m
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
		b.OnWindowPerch = false
		if b.State != StateHeld && b.State != StateAirborne {
			b.transition(StateAirborne)
			b.Flight = FlightDrop
		}
	} else if b.State != StateHeld && b.State != StateAirborne {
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
	lo, hi := b.xBounds()
	b.X = clampFloat(b.X, lo, hi)
	if b.State == StateStrolling || b.State == StateSprinting {
		b.DestinationX = clampFloat(b.DestinationX, lo, hi)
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

func (b *CatActor) seatMetrics(row, col int, mir bool) (seat, tuck, fy, fl, fr float64) {
	seat = 1.0
	fy, fl, fr = b.Atlas.FootContactMetrics(row, col, mir)
	if b.Atlas != nil && b.State != StateAirborne && b.State != StateHeld {
		if b.OnWindowPerch {
			tuck, seat = 2.5, clampFloat(fy, 0.72, 1.0)
		} else {
			seat = clampFloat(math.Max(fy, b.Atlas.RawBottomRatio(row, col)-0.012), 0.72, 1.0)
		}
	}
	return
}

func (b *CatActor) BoundsRect() (float64, float64, float64, float64) {
	w, h := b.DisplaySize()
	if b.State == StateHeld {
		top := b.HoldY - h*holdAnchorTopRatio
		return b.HoldX - w*0.5, top, b.HoldX + w*0.5, top + h
	}
	seat, tuck, _, _, _ := b.seatMetrics(0, 0, b.Facing < 0)
	dt := b.Y - h*seat + tuck
	return b.X - w*0.5, dt - 3.0, b.X + w*0.5, math.Max(b.Y+tuck+2.0, dt+h*seat)
}

func (b *CatActor) validPtr(px, py, now float64) bool {
	return b != nil && isFiniteFloat(px) && isFiniteFloat(py) && isFiniteFloat(now)
}

func (b *CatActor) HitTest(px, py float64) bool {
	if b == nil || !isFiniteFloat(px) || !isFiniteFloat(py) {
		return false
	}
	l, t, r, bot := b.BoundsRect()
	return px >= l && px <= r && py >= t && py <= bot
}

func (b *CatActor) snapSteadyAtFloor(x float64) {
	b.OnWindowPerch, b.HasInitHeadY = false, false
	b.X, b.Y, b.VX, b.VY, b.Facing, b.Pressing = x, b.FloorY, 0, 0, -1, false
	b.resetIdle()
	b.transition(StateResting)
	b.MarkDirty()
}

func (b *CatActor) ResetToBottomRight() {
	if b == nil {
		return
	}
	b.sanitizeCoordinates()
	w, _ := b.DisplaySize()
	lo := b.WorkLeft + w*0.5 + 20
	b.snapSteadyAtFloor(clampFloat(b.WorkRight-w*0.5-64, lo, math.Max(lo, b.WorkRight-w*0.5-20)))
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
			b.resetIdle()
		}
		b.MarkDirty()
	}
	gnd := b.State != StateHeld && b.State != StateAirborne
	switch {
	case norm == "WAITING" && gnd:
		if b.canNap() {
			b.transition(StateNapping)
		} else if b.State == StateNapping {
			b.transitionSteady()
		}
	case norm == "ATTENTION":
		if gnd && b.State != StateCoiling {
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
	ParticleHeart: {244, 102, 134}, ParticleDust: {215, 212, 204},
	ParticleZ: {186, 216, 255}, ParticleStar: {250, 204, 21},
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
			p.X, p.Y, p.VX, p.VY, p.Life, p.Size = cx+w*0.18+(u1-0.5)*10, b.Y-h*0.82, 10+u2*10, -(22 + u3*12), 1.65, 10+u4*3
		case ParticleStar:
			p.X, p.Y, p.VX, p.VY, p.Life, p.Size = cx+(u1-0.5)*w*0.6, b.Y-h*0.86, (u2-0.5)*40, -(24 + u3*18), 1.1, 8
		}
		b.Particles = append(b.Particles, p)
	}
	b.MarkDirty()
}

func (b *CatActor) startBlink() {
	if b.caps().HasBlink && b.BlinkStartAt < 0 {
		b.BlinkStartAt = b.ElapsedT
		b.MarkDirty()
	}
}

func (b *CatActor) idleTiltOrBlink() {
	if c := b.caps(); c.HasTilt && (!c.HasBlink || rand.Intn(2) == 0) {
		b.IdleTiltUntil = b.ElapsedT + 1.35
		b.MarkDirty()
	} else {
		b.startBlink()
	}
}

func (b *CatActor) UpdateCursor(px, py, now float64) {
	if !b.validPtr(px, py, now) {
		return
	}
	c := b.caps()
	moved := !isFiniteFloat(b.CursorX) || !isFiniteFloat(b.CursorY) || math.Hypot(px-b.CursorX, py-b.CursorY) > 2.0
	b.CursorX, b.CursorY = px, py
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
				if !b.canNap() && b.RelaxElapsed > 240.0 {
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
		if d := math.Hypot(px-b.LastHoverX, py-b.LastHoverY); d > 1.5 && d < 80 {
			if b.PetStrokePx += d; b.PetStrokePx >= 76 && (now-b.LastPurrAt) >= 0.75 {
				b.PetStrokePx, b.LastPurrAt, b.LastInteractAt = 0, now, now
				b.resetIdle()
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
						b.startBlink()
					}
				}
				b.SpawnParticles(ParticleHeart, 2)
			}
		}
	}
	b.LastHoverX, b.LastHoverY, b.HasLastHover = px, py, true
}

func (d *DragState) sampleVelocity(now, maxIdle float64) (float64, float64, bool) {
	if len(d.holdSamples) < 2 {
		return 0, 0, false
	}
	f, l := d.holdSamples[0], d.holdSamples[len(d.holdSamples)-1]
	if maxIdle > 0 && now > 0 && l.t > 0 && now-l.t > maxIdle {
		return 0, 0, true
	}
	dt := l.t - f.t
	if dt < 0.002 || !isFiniteFloat(dt) {
		return 0, 0, false
	}
	return clampFloat((l.x-f.x)/dt, -1400, 1400), clampFloat((l.y-f.y)/dt, -1400, 1400), true
}

func (b *CatActor) advanceHoldFilter(now, fbDt float64) {
	dt := fbDt
	if isFiniteFloat(now) && b.lastHoldAt > 0 && now >= b.lastHoldAt {
		dt = now - b.lastHoldAt
	}
	if isFiniteFloat(now) && now > b.lastHoldAt {
		b.lastHoldAt = now
	}
	if dt <= 1e-6 {
		b.X = b.HoldX
		return
	}
	dt = clampFloat(dt, 0.001, 0.05)
	px, py, ap := b.HoldX, b.HoldY, 1.0-math.Exp(-dt*dragPosRate)
	b.HoldX += (b.HoldTargetX - b.HoldX) * ap
	b.HoldY += (b.HoldTargetY - b.HoldY) * ap
	b.X = b.HoldX

	svx, svy, ok := b.DragState.sampleVelocity(now, 0.08)
	if !ok {
		svx, svy = (b.HoldX-px)/dt, (b.HoldY-py)/dt
	}
	av := 1.0 - math.Exp(-dt*dragVelRate)
	b.HoldVX += (svx - b.HoldVX) * av
	b.HoldVY += (svy - b.HoldVY) * av
	if math.Abs(b.HoldVX) < 1.0 && math.Abs(svx) < 1.0 {
		b.HoldVX = 0
	}
	if math.Abs(b.HoldVY) < 1.0 && math.Abs(svy) < 1.0 {
		b.HoldVY = 0
	}
}

func (b *CatActor) engageHold(px, py, now float64) {
	b.OnWindowPerch = false
	b.resetIdle()
	b.transition(StateHeld)
	b.HoldX, b.HoldY, b.HoldTargetX, b.HoldTargetY = px, py, px, py
	b.HoldVX, b.HoldVY, b.lastHoldAt, b.PendingClickAt, b.ClickCount = 0, 0, now, 0, 0
	b.MarkDirty()
}

func (b *CatActor) PointerDown(px, py, now float64) {
	if !b.validPtr(px, py, now) {
		return
	}
	b.Pressing, b.PressX, b.PressY, b.LastInteractAt = true, px, py, now
	b.resetIdle()
	b.holdSamples = append(b.holdSamples[:0], holdSample{t: now, x: px, y: py})
	if b.State == StateAirborne {
		b.engageHold(px, py, now)
	}
	b.MarkDirty()
}

func (b *CatActor) PointerMove(px, py, now float64) {
	if !b.validPtr(px, py, now) {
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
	hs := &b.holdSamples
	if n := len(*hs); n > 0 && now <= (*hs)[n-1].t+0.0005 {
		(*hs)[n-1].x, (*hs)[n-1].y = px, py
	} else if n == 0 || math.Hypot(px-(*hs)[n-1].x, py-(*hs)[n-1].y) >= 0.25 || now-(*hs)[n-1].t >= 0.008 {
		*hs = append(*hs, holdSample{t: now, x: px, y: py})
		for len(*hs) > 2 && (*hs)[0].t < now-0.12 {
			*hs = (*hs)[1:]
		}
	}
	b.advanceHoldFilter(now, 0.008)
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
	lo, hi := b.xBounds()
	b.X, b.Y = clampFloat(b.HoldX, lo, hi), b.HoldY+h*(1.0-holdAnchorTopRatio)

	if b.fitsTopBar(w, 0.35) && math.Abs(b.Y-b.ActiveTopBar.TopY) <= 44.0 {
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

func pickRoamX(cur, lo, hi, minD, span float64) float64 {
	dir := 1.0
	if rand.Intn(2) == 0 {
		dir = -1.0
	}
	t := clampFloat(cur+dir*(minD+rand.Float64()*span), lo+10, hi-10)
	if math.Abs(t-cur) < 28 {
		if cur > (lo+hi)*0.5 {
			return math.Max(lo+10, cur-90)
		}
		return math.Min(hi-10, cur+90)
	}
	return t
}

func stepSpring(pos, vel *float64, target, k, d, eP, eV, dt float64) bool {
	*vel += ((target-*pos)*k - *vel*d) * dt
	*pos += *vel * dt
	if math.Abs(*pos) < eP && math.Abs(*vel) < eV && target == 0 {
		*pos, *vel = 0, 0
		return false
	}
	return true
}

func (b *CatActor) computeGazeSector(now float64, temp string) int {
	if (b.State != StateResting && b.State != StatePerched) || b.Gesture != GestureNone ||
		!b.caps().HasGazeRows || b.HitTest(b.CursorX, b.CursorY) || (now-b.LastPurrAt) < 1.8 || (now-b.CursorUpdatedAt) > 2.2 {
		return -1
	}
	_, h := b.DisplaySize()
	dx, dyUp := b.CursorX-b.X, (b.Y-h*0.68)-b.CursorY
	dist, maxD := math.Hypot(dx, dyUp), 360.0
	if temp == "quiet" {
		maxD = 200.0
	}
	if dist < 38.0 || dist > maxD {
		return -1
	}
	deg := math.Mod(math.Atan2(dx, dyUp)*180.0/math.Pi+360.0, 360.0)
	sec := int(math.Round(deg/22.5)) % 16
	if b.PrevGazeSector >= 0 {
		diff := math.Mod(math.Abs(deg-float64(b.PrevGazeSector)*22.5), 360.0)
		if diff > 180.0 {
			diff = 360.0 - diff
		}
		if diff <= gazeHysteresisDeg {
			sec = b.PrevGazeSector
		}
	}
	return sec
}

func (b *CatActor) advanceGazeBlink(now float64, temp string) {
	crouch := b.isCrouchActive(now)
	if !crouch {
		if sec := b.computeGazeSector(now, temp); sec >= 0 {
			b.PrevGazeSector, b.BlinkStartAt = sec, -1
			return
		}
	}
	b.PrevGazeSector = -1
	if !b.canNap() && (b.ExternalStatus == "WAITING" || (!b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.RelaxElapsed > 240.0)) {
		b.BlinkStartAt = -1
		return
	}
	if b.caps().HasBlink && (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone && !crouch {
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

func (b *CatActor) Step(dt, now float64, roam, temp string) (sClick, dClick bool) {
	if b == nil {
		return false, false
	}
	b.sanitizeCoordinates()
	if !isFiniteFloat(dt) || !isFiniteFloat(now) || dt <= 0 {
		return false, false
	}
	dt = clampFloat(dt, 0.001, 0.05)
	b.ElapsedT, b.StateElapsed, b.StatusElapsed = b.ElapsedT+dt, b.StateElapsed+dt, b.StatusElapsed+dt
	single, c := b.isSingle(), b.caps()

	if ((b.State == StateStrolling || b.State == StateSprinting) && !c.HasWalk) ||
		(b.State == StateNapping && !b.canNap()) || (b.State == StateDazed && !c.HasTilt) {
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

	if b.PendingClickAt > 0 && now >= b.PendingClickAt {
		cnt := b.ClickCount
		b.PendingClickAt, b.ClickCount, b.LastInteractAt = 0, 0, now
		b.resetIdle()
		b.MarkDirty()
		if cnt >= 2 {
			dClick = true
			if !single && b.canJump() {
				b.beginSmallHop(495, (rand.Float64()-0.5)*65)
				b.SpawnParticles(ParticleHeart, 3)
			} else {
				if !single {
					if b.State == StateNapping {
						b.transition(StateResting)
					}
					b.SquashVel += 0.35
				}
				b.SpawnParticles(ParticleHeart, 2)
			}
		} else {
			sClick = true
			if b.State == StateNapping {
				b.transition(StateResting)
			}
			if now >= b.ClickCooldownUntil {
				b.ClickCooldownUntil = now + 1.5
				if single {
					b.SpawnParticles(ParticleHeart, 1)
				} else {
					b.SquashVel += 0.35
					b.startBlink()
				}
			}
		}
	}

	if b.Gesture != GestureNone {
		b.GestureElapsed += dt
		b.MarkDirty()
		if b.GestureElapsed >= b.GestureDuration {
			b.Gesture, b.GestureElapsed = GestureNone, 0
		}
	}

	w, _ := b.DisplaySize()
	lo, hi := b.xBounds()
	if b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid {
		if pLo, pHi := math.Max(lo, b.ActiveTopBar.Left+w*0.4), math.Min(hi, b.ActiveTopBar.Right-w*0.4); pHi >= pLo {
			lo, hi = pLo, pHi
		}
	}

	if !single && b.ExternalStatus == "IDLE" && !b.OnWindowPerch && !b.Pressing &&
		b.State != StateHeld && b.State != StateAirborne && now >= b.PettingUntil {
		if (now - b.LastNearCursorAt) >= 3.0 {
			prev := b.RelaxElapsed
			b.RelaxElapsed += dt
			if (prev < 90.0 && b.RelaxElapsed >= 90.0) || (prev <= 240.0 && b.RelaxElapsed > 240.0) {
				b.MarkDirty()
			}
		}
		if b.RelaxElapsed > 240.0 && b.State == StateResting && b.canNap() {
			b.transition(StateNapping)
		}
		if b.RelaxElapsed < 90.0 && b.State == StateResting && b.Gesture == GestureNone && b.ElapsedT >= b.NextMicroEventAt {
			b.NextMicroEventAt = b.ElapsedT + 45.0 + rand.Float64()*75.0
			if (now-b.LastInteractAt) >= 15.0 && temp != "quiet" {
				u := rand.Float64()
				switch {
				case c.HasYarnRow && u < 0.25:
					b.IdlePlayStartAt, b.IdlePlayUntil = b.ElapsedT, b.ElapsedT+6.0+rand.Float64()*3.0
					b.MarkDirty()
				case roam == "free" && c.HasWalk && ((c.HasYarnRow && u >= 0.25 && u < 0.40) || (!c.HasYarnRow && u < 0.15)):
					b.DestinationX = pickRoamX(b.X, lo, hi, 75.0, 115.0)
					b.transition(StateSprinting)
				case roam == "free" && b.canJump() && u >= 0.40 && u < 0.55:
					b.beginSmallHop(485+rand.Float64()*30, (rand.Float64()-0.5)*45)
				default:
					b.idleTiltOrBlink()
				}
			}
		}
	} else if isActiveWork(b.ExternalStatus) || b.State == StateHeld {
		b.RelaxElapsed = 0
	}

	floor, sqT, swT := b.ActiveFloorY(), 0.0, 0.0
	switch b.State {
	case StateHeld:
		b.MarkDirty()
		b.advanceHoldFilter(now, dt)
		sqT = -0.06
		if c.HasCustomHold {
			swT = clampFloat(-b.HoldVX*0.032, -16.0, 16.0)
		}
	case StateAirborne:
		b.MarkDirty()
		prevY := b.Y
		b.VY += gravityAccel * dt
		b.X, b.Y = b.X+b.VX*dt, b.Y+b.VY*dt
		if b.X < lo || b.X > hi {
			b.X, b.VX = clampFloat(b.X, lo, hi), -b.VX*0.55
		}
		if b.Flight == FlightHop {
			sqT, swT = -clampFloat(math.Abs(b.VY)/6800.0, 0.03, 0.08), clampFloat(b.VX*0.012, -4, 4)
		} else {
			sqT, swT = -math.Min(0.12, math.Abs(b.VY)/5600.0), clampFloat(b.VX*0.02, -8, 8)
		}
		if b.VY > 0 && prevY <= b.ActiveTopBar.TopY+12 && b.Y >= b.ActiveTopBar.TopY && b.fitsTopBar(w, 0.35) {
			b.OnWindowPerch, floor = true, b.ActiveTopBar.TopY
		}
		if b.Y >= floor {
			if math.Abs(b.VX) > 15.0 {
				b.Facing = math.Copysign(1.0, b.VX)
			}
			imp := math.Abs(b.VY)
			b.Y, b.VX, b.VY = floor, 0, 0
			if b.Flight == FlightHop {
				b.Squash, b.SquashVel = math.Max(b.Squash, 0.06), b.SquashVel+clampFloat(imp*0.0014, 0.55, 1.25)
				b.transitionSteady()
			} else {
				b.Squash, b.SquashVel = math.Max(b.Squash, 0.14), b.SquashVel+clampFloat(imp*0.0025, 1.10, 4.0)
				dc := 3
				if imp > 450 {
					dc = 5
				}
				b.SpawnParticles(ParticleDust, dc)
				switch {
				case b.Flight == FlightToss && imp > dazeImpactThreshold:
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
		sqT = 0.14
		if b.StateElapsed >= 0.06 {
			if math.Abs(b.CoilLaunchVx) > 15.0 {
				b.Facing = math.Copysign(1.0, b.CoilLaunchVx)
			}
			b.VY, b.VX = -b.CoilLaunchVy, b.CoilLaunchVx
			b.transition(StateAirborne)
			b.Flight = FlightLeap
		}
	case StateTouchdown:
		b.MarkDirty()
		sqT = 0.16
		if !c.HasFullJump || b.StateElapsed >= 0.16 {
			b.transitionSteady()
		}
	case StateDazed:
		b.MarkDirty()
		swT = math.Sin(b.StateElapsed*9.0) * 6.0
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
		spd, freq := strollSpeed, 9.5
		if b.State == StateSprinting {
			spd, freq = sprintSpeed, 14.5
		}
		if dx := b.DestinationX - b.X; math.Abs(dx) <= spd*dt+2 {
			b.X = clampFloat(b.DestinationX, lo, hi)
			b.transitionSteady()
		} else {
			dir := math.Copysign(1.0, dx)
			b.Facing, b.X, swT = dir, clampFloat(b.X+dir*spd*dt, lo, hi), math.Sin(b.ElapsedT*freq)*5.0
			if b.State == StateSprinting {
				if b.NextDustAt -= dt; b.NextDustAt <= 0 {
					b.NextDustAt = 0.16
					b.SpawnParticles(ParticleDust, 1)
				}
			}
		}
	case StateNapping:
		b.Y = floor
		if !b.canNap() {
			b.transitionSteady()
		} else if b.NextSleepZAt -= dt; b.NextSleepZAt <= 0 {
			b.NextSleepZAt = 1.60
			b.SpawnParticles(ParticleZ, 1)
		}
	case StateResting, StatePerched:
		b.Y = floor
		if b.State == StatePerched && !b.OnWindowPerch && b.StateElapsed >= 5.5 {
			b.transition(StateResting)
		}
		if !b.OnWindowPerch && b.RelaxElapsed < 90.0 && b.ElapsedT >= b.IdlePlayUntil &&
			roam == "free" && temp != "quiet" && b.ElapsedT >= b.NextDecisionAt {
			b.decideRoam(temp, lo, hi)
		}
	}

	if single {
		b.Squash, b.SquashVel, b.SwayAngle, b.SwayVel, b.BlinkStartAt = 0, 0, 0, 0, -1
		if b.State == StateTouchdown {
			b.transitionSteady()
		}
	} else {
		if stepSpring(&b.SwayAngle, &b.SwayVel, swT, 155.0, 14.5, 0.05, 0.1, dt) {
			b.MarkDirty()
		}
		if stepSpring(&b.Squash, &b.SquashVel, sqT, squashStiffness, squashDamping, 0.001, 0.005, dt) {
			b.MarkDirty()
		}
		b.advanceGazeBlink(now, temp)
	}

	if len(b.Particles) > 0 {
		b.MarkDirty()
		kept := b.Particles[:0]
		for _, p := range b.Particles {
			if p.Age += dt; p.Age < p.Life && isFiniteFloat(p.X) && isFiniteFloat(p.Y) {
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
		r, col, m := b.selectCell(now, temp)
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
	return sClick, dClick
}

func (b *CatActor) isCrouchActive(now float64) bool {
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
	if b == nil || !b.canJump() {
		return
	}
	b.OnWindowPerch = false
	if math.Abs(vx) > 15.0 {
		b.Facing = math.Copysign(1.0, vx)
	}
	b.VY, b.VX, b.Squash, b.SquashVel = -clampFloat(hopVy, 465.0, 525.0), vx, -0.05, -0.75
	b.transition(StateAirborne)
	b.Flight = FlightHop
	b.MarkDirty()
}

func (b *CatActor) beginCoilLeap(jumpVy, vx float64) {
	if b == nil || !b.canJump() {
		return
	}
	b.OnWindowPerch = false
	b.CoilLaunchVy, b.CoilLaunchVx = clampFloat(jumpVy, 825.0, 1320.0), vx
	b.Squash, b.SquashVel = math.Max(b.Squash, 0.10), math.Max(b.SquashVel, 1.4)
	b.transition(StateCoiling)
	b.MarkDirty()
}

func (b *CatActor) decideRoam(temp string, lo, hi float64) {
	if b == nil {
		return
	}
	working, c := isActiveWork(b.ExternalStatus), b.caps()
	if temp == "lively" {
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
			tx := clampFloat(b.X, b.ActiveTopBar.Left+w*0.5, b.ActiveTopBar.Right-w*0.5)
			vy := clampFloat(math.Sqrt(2.0*gravityAccel*clampFloat(dy+38.0, 158.0, 418.0)), 825.0, 1320.0)
			tp := (vy + math.Sqrt(math.Max(0, vy*vy-2.0*gravityAccel*dy))) / gravityAccel
			b.beginCoilLeap(vy, clampFloat((tx-b.X)/math.Max(0.35, tp), -360, 360))
			return
		}
	}
	roll := rand.Float64()
	if c.HasWalk && roll < 0.66 {
		md, sp := 60.0, 120.0
		if temp == "lively" {
			md, sp = 100.0, 180.0
		}
		b.DestinationX = pickRoamX(b.X, lo, hi, md, sp)
		if temp == "lively" && !working && roll < 0.25 {
			b.transition(StateSprinting)
		} else {
			b.transition(StateStrolling)
		}
		return
	}
	if !working && b.canJump() && ((c.HasWalk && roll >= 0.66 && roll < 0.84) || (!c.HasWalk && roll < 0.30)) {
		b.beginSmallHop(485+rand.Float64()*35, (rand.Float64()-0.5)*50)
		return
	}
	if c.HasFullJump && !working && temp == "lively" && roll >= 0.84 && roll < 0.90 && (hi-lo) >= 220 {
		dir := 1.0
		if b.X > (lo+hi)*0.5 {
			dir = -1.0
		}
		tx := clampFloat(b.X+dir*(180.0+rand.Float64()*110.0), lo+16, hi-16)
		vy := 890.0 + rand.Float64()*180.0
		b.beginCoilLeap(vy, clampFloat((tx-b.X)/math.Max(0.45, (2.0*vy)/gravityAccel), -320, 320))
		return
	}
	if !working {
		b.idleTiltOrBlink()
	} else {
		b.startBlink()
	}
}

func (b *CatActor) transition(next CatMotionState) {
	if b.State != next {
		b.State, b.StateElapsed = next, 0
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

func (b *CatActor) IsHighFreqActive(now float64) bool {
	if b.IsInteractiveMotion() || b.State == StateStrolling || b.State == StateDazed {
		return true
	}
	fastP := len(b.Particles) > 0 && b.State != StateNapping
	for i := 0; !fastP && i < len(b.Particles); i++ {
		fastP = b.Particles[i].Kind != ParticleZ
	}
	if b.Gesture != GestureNone || fastP || math.Abs(b.Squash) > 0.004 || math.Abs(b.SquashVel) > 0.01 || math.Abs(b.SwayAngle) > 0.2 {
		return true
	}
	if (b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil) || (b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil) {
		return true
	}
	return now < b.PettingUntil || b.PendingClickAt > 0 || b.BlinkStartAt >= 0 || isActiveWork(b.ExternalStatus)
}

func (b *CatActor) CurrentPoseMode(now float64, temp string, swFrame bool) PetPose {
	if b == nil {
		return PetPose{}
	}
	b.sanitizeCoordinates()
	now = finiteOr(now, b.ElapsedT)
	row, col, mir := b.selectCell(now, temp)
	var gRow, gCol int
	var pFlip bool
	if b.Atlas != nil {
		row, col = b.Atlas.ResolveNonEmptyCell(row, col)
		gRow, gCol, pFlip = b.Atlas.ResolvePhysicalCell(row, col)
	}
	effMir := mir != pFlip
	bw, bh := b.DisplaySize()

	single, c, br := b.isSingle(), b.caps(), 0.0
	if (b.State == StateResting || b.State == StatePerched || b.State == StateNapping) && b.Gesture == GestureNone {
		if single {
			br = math.Sin(b.ElapsedT*1.8) * 0.006
		} else {
			br = math.Sin(b.ElapsedT*2.3) * 0.012
		}
	}
	sx, sy, tilt := 1.0, 1.0+br, 0.0
	if !single {
		sx, sy = 1.0+b.Squash*0.22-br*0.45, 1.0-b.Squash*0.20+br
		switch {
		case b.State == StateHeld && c.HasCustomHold:
			tilt = clampFloat(b.SwayAngle*0.28, -5.0, 5.0)
		case b.State == StateSprinting && c.HasWalk:
			tilt = math.Copysign(3.5, b.Facing)
		case b.State == StateAirborne && b.canJump() && c.HasFrontJump && !c.HasDirectionalJump:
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

	dw, dh := max(16, int(math.Round(bw*sx))), max(16, int(math.Round(bh*sy)))
	seat, tuck, fy, fl, fr := b.seatMetrics(row, col, mir)
	floor, cx := b.ActiveFloorY(), b.X
	if b.State == StateHeld {
		cx = b.HoldX
	} else if b.Gesture == GestureTremble {
		cx += math.Sin(b.GestureElapsed*45.0) * 3.0
	}
	dl, dt := cx-float64(dw)*0.5, b.Y-float64(dh)*seat+tuck
	if b.State == StateHeld {
		dt = b.HoldY - float64(dh)*holdAnchorTopRatio
	}
	pawY, lift := dt+float64(dh)*fy, math.Max(0, floor-b.Y)
	if b.State == StateHeld {
		lift = math.Max(0, floor-pawY)
	}
	headY := dt + float64(dh)*b.Atlas.TopYRatio(row, col)
	if !b.HasInitHeadY || b.State == StateHeld || b.State == StateAirborne || math.Abs(headY-b.SmoothedHeadY) > bh*0.45 {
		b.SmoothedHeadY, b.HasInitHeadY = headY, true
	} else {
		alpha := 0.35
		if headY < b.SmoothedHeadY {
			alpha = 0.65
		}
		b.SmoothedHeadY += (headY - b.SmoothedHeadY) * alpha
		if math.Abs(headY-b.SmoothedHeadY) > math.Max(1.8, bh*0.015) {
			b.MarkDirty()
		} else {
			b.SmoothedHeadY = headY
		}
	}

	shX := dl + float64(dw)*(fl+fr)*0.5
	shRX := clampFloat((fr-fl)*float64(dw)*0.56, float64(dw)*0.19, float64(dw)*0.40)
	shRY := clampFloat(bh*0.036, 3.6, 5.4)
	shY, shA := math.Min(floor-1.5, pawY-shRY*0.55), 0.34
	if b.OnWindowPerch && b.State != StateHeld {
		shRY, shY, shA = clampFloat(bh*0.022, 2.2, 3.2), floor+1.0, shA*0.62
	}
	if lift > 0 {
		if !b.OnWindowPerch || b.State == StateHeld {
			shY = math.Min(floor-1.5, floor-shRY*0.55)
		}
		t := clampFloat(lift/(bh*0.85), 0, 1)
		shRX, shA = shRX*(1.0-0.42*t), shA*(1.0-0.72*t)
		if b.State == StateHeld && lift > bh*0.85 {
			hf := clampFloat(1.0-(lift-bh*0.85)/(bh*0.65), 0, 1)
			shA, shRX = shA*hf, shRX*(0.5+0.5*hf)
		}
	}

	var frame *image.NRGBA
	if swFrame && b.Atlas != nil {
		frame = b.Atlas.ScaledPhysicalFrame(gRow, gCol, effMir, dw, dh, tilt)
	}
	return PetPose{
		Frame: frame, Row: row, Col: col, GPURow: gRow, GPUCol: gCol, Mirrored: effMir, TiltDeg: tilt,
		DrawLeft: dl, DrawTop: dt, DrawW: dw, DrawH: dh, HeadX: cx, HeadTopY: b.SmoothedHeadY,
		ShadowX: shX, ShadowY: shY, ShadowRX: shRX, ShadowRY: shRY, ShadowAlpha: shA,
	}
}

func (b *CatActor) selectCell(now float64, temp string) (int, int, bool) {
	if b == nil || b.Atlas == nil || b.isSingle() {
		return 0, 0, false
	}
	c := b.caps()
	timed := func(r int, ms []int, t float64, cl bool) (int, int, bool) {
		return r, b.Atlas.PickTimedCol(r, ms, t, cl), false
	}
	sleepOrRead := func(t float64) (int, int, bool) {
		if c.HasSleep {
			return timed(6, napFrameMs, t, false)
		}
		if c.HasRead {
			return timed(8, focusFrameMs, t, false)
		}
		return 0, 0, false
	}
	jumpLeft := func() bool {
		vx := b.VX
		if b.State == StateCoiling {
			vx = b.CoilLaunchVx
		}
		return vx < -15.0 || (math.Abs(vx) <= 15.0 && b.Facing < 0)
	}
	jumpMir := func() bool { return !b.Atlas.HasDirectionalJump && !b.Atlas.HasFrontJump && jumpLeft() }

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
		if !c.HasFullJump && !c.HasHopCell {
			return 0, 0, false
		}
		mir := jumpMir()
		if b.Flight == FlightHop {
			if c.hasDedicatedHop {
				return 4, 1, mir
			}
			return 4, 0, mir
		}
		if c.HasDirectionalJump {
			if jumpLeft() {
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
	case StateTouchdown:
		if !b.canJump() {
			return 0, 0, false
		}
		return 4, 4, jumpMir()
	}

	if b.State == StateDazed || b.ExternalStatus == "ERROR" || b.Gesture == GestureTremble {
		if !c.HasTilt {
			return 0, 0, false
		}
		t := b.ElapsedT
		if b.State == StateDazed {
			t = b.StateElapsed
		}
		return timed(5, dazedFrameMs, t, false)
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
			return timed(3, pawWaveFrameMs, b.GestureElapsed, true)
		}
		return 0, 0, false
	}
	if b.State == StateNapping || b.ExternalStatus == "WAITING" {
		return sleepOrRead(b.StateElapsed)
	}

	if isActiveWork(b.ExternalStatus) && b.State == StateResting && b.Gesture == GestureNone {
		span := 6.0 + unitSample64(b.ActorSeed, 1)*1.6
		tl := math.Max(0, b.StatusElapsed) + unitSample64(b.ActorSeed, 2)*span
		seg := int(math.Floor(tl / span))
		locT := tl - float64(seg)*span
		tk := "*"
		if temp == "quiet" || temp == "lively" {
			tk = temp
		}
		tab, ok := workProfiles[tk+"/"+b.ExternalStatus]
		if !ok {
			tab = workProfiles[tk+"/*"]
		}
		tot, fw, cw := 0, 0, 0
		for _, it := range tab {
			tot += max(0, it.w)
			if it.k == workFocus {
				fw = it.w
			} else if it.k == workCalm {
				cw = it.w
			}
		}
		pick := func(s int) workKind {
			if tot <= 0 {
				return workCalm
			}
			t := clampFloat(unitSample64(b.ActorSeed^0xc6a4a7935bd1e995, uint64(max(0, s))+17), 0, 0.999999) * float64(tot)
			for _, it := range tab {
				if it.w > 0 {
					if t -= float64(it.w); t < 0 {
						return it.k
					}
				}
			}
			return workCalm
		}
		settle := func(u float64) workKind {
			if fw+cw > 0 && u*float64(fw+cw) < float64(fw) {
				return workFocus
			}
			return workCalm
		}
		kind := pick(seg)
		if kind == workPlay {
			st := 0
			for cur := seg - 1; cur >= 0 && st < 32 && pick(cur) == workPlay; cur-- {
				st++
			}
			if st%2 == 1 {
				kind = settle(unitSample64(b.ActorSeed^0x5851f42d4c957f2d, uint64(max(0, seg))+101))
			}
		}
		if kind == workPlay && locT >= maxPlayBurstSec {
			kind, locT = settle(unitSample64(b.ActorSeed^0x2545f4914f6cdd1d, uint64(max(0, seg))+257)), locT-maxPlayBurstSec
		}
		var half uint64
		if locT >= span*0.5 {
			half = 1
		}
		switch kind {
		case workPlay:
			if c.HasYarnRow {
				return timed(7, yarnPlayFrameMs, locT, false)
			}
			if c.HasRead {
				return timed(8, focusFrameMs, locT, false)
			}
		case workFocus:
			if c.HasRead {
				return timed(8, focusFrameMs, locT, false)
			}
		case workRest:
			return sleepOrRead(locT)
		case workGreet:
			if c.HasWave {
				return timed(3, pawWaveFrameMs, locT, false)
			}
		case workGlance:
			if c.HasGazeRows {
				sec := calmLookDirs[int(splitMix64(b.ActorSeed^0x9e6c63d0676a9a99, uint64(max(0, seg))*2+half+513)%8)]
				return 9 + sec/8, sec % 8, false
			}
		}
		return 0, 0, false
	}
	if now < b.PettingUntil && b.State != StateNapping && c.HasWave {
		return timed(3, pawWaveFrameMs, now-b.LastPurrAt, true)
	}
	if !b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.State == StateResting && b.Gesture == GestureNone {
		if b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil && c.HasYarnRow {
			tp := b.ElapsedT
			if b.IdlePlayStartAt > 0 && b.ElapsedT >= b.IdlePlayStartAt {
				tp = b.ElapsedT - b.IdlePlayStartAt
			}
			return timed(7, yarnPlayFrameMs, tp, false)
		}
		if b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil && c.HasTilt {
			return timed(5, dazedFrameMs, b.ElapsedT, false)
		}
	}
	if b.isCrouchActive(now) {
		tc := b.StateElapsed - 1.2
		if !b.OnWindowPerch {
			tc = b.RelaxElapsed - 90.0
		}
		return timed(8, focusFrameMs, math.Max(0, tc), false)
	}
	if sec := b.computeGazeSector(now, temp); sec >= 0 {
		return 9 + sec/8, sec % 8, false
	}
	if b.BlinkStartAt >= 0 && c.HasBlink {
		if be := b.ElapsedT - b.BlinkStartAt; be >= 0 && be < b.Atlas.TimedRowTotalSec(0, blinkFrameMs) {
			return timed(0, blinkFrameMs, be, false)
		}
	}
	return 0, 0, false
}

var statusAliases = map[string]string{
	"": "IDLE", "IDLE": "IDLE", "READY": "IDLE", "STOP": "IDLE",
	"DONE": "DONE", "COMPLETED": "DONE", "THINKING": "THINKING", "PLANNING": "THINKING",
	"READING": "READING", "SEARCHING": "READING", "CODING": "CODING", "EDITING": "CODING", "WRITING": "CODING",
	"WORKING": "WORKING", "RUNNING": "WORKING", "RUNNING_CMD": "WORKING", "BUSY": "WORKING",
	"WAITING": "WAITING", "SLEEP": "WAITING", "RESTING": "WAITING",
	"ATTENTION": "ATTENTION", "WAITING_USER": "ATTENTION", "APPROVAL_REQUIRED": "ATTENTION",
	"ERROR": "ERROR", "FAILED": "ERROR",
}

func normalizeStatus(raw string) string {
	s := strings.ToUpper(trimStr(raw))
	if norm, ok := statusAliases[s]; ok {
		return norm
	}
	return s
}

func isActiveWork(st string) bool {
	return st == "THINKING" || st == "READING" || st == "CODING" || st == "WORKING"
}

var statusBadgeLabels = map[string]string{
	"THINKING": "思考中", "READING": "阅读检索", "CODING": "编写修改", "WORKING": "执行任务",
	"DONE": "已完成", "ATTENTION": "待确认", "WAITING": "休眠小憩", "ERROR": "遇到异常",
}

func defaultBadgeForStatus(st string) string {
	if lbl, ok := statusBadgeLabels[normalizeStatus(st)]; ok {
		return lbl
	}
	return "待命"
}

func statusDotRGBForTheme(st, alert string, dark bool) (uint8, uint8, uint8) {
	norm := normalizeStatus(st)
	if norm == "ATTENTION" && lowerTrim(alert) == "terracotta" {
		norm = "ERROR"
	}
	pr := [2][3]uint8{{0x8A, 0x96, 0x88}, {0x9B, 0xA7, 0x99}}
	switch norm {
	case "THINKING", "READING":
		pr = [2][3]uint8{{0x6B, 0x8E, 0xAD}, {0x7F, 0xA2, 0xC2}}
	case "CODING", "WORKING":
		pr = [2][3]uint8{{0x6F, 0x9E, 0x84}, {0x82, 0xB2, 0x97}}
	case "DONE":
		pr = [2][3]uint8{{0x9C, 0xA8, 0x8E}, {0xAE, 0xB9, 0xA0}}
	case "ATTENTION":
		pr = [2][3]uint8{{0xD9, 0x8A, 0x36}, {0xE5, 0xA9, 0x5C}}
	case "ERROR":
		pr = [2][3]uint8{{0xC8, 0x5A, 0x4A}, {0xE0, 0x89, 0x80}}
	}
	if dark {
		return pr[1][0], pr[1][1], pr[1][2]
	}
	return pr[0][0], pr[0][1], pr[0][2]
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
