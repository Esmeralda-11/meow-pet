package main

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"math/rand"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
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
	StateCelebrating
)

type FlightOrigin int

const (
	FlightDrop FlightOrigin = iota
	FlightLeap
	FlightToss
)

type MicroGesture int

const (
	GestureNone MicroGesture = iota
	GesturePawWave
	GestureNod
	GestureHeadShake
	GestureTremble
	GestureTwirl
)

type PetParticleKind int

const (
	ParticleHeart PetParticleKind = iota
	ParticleDust
	ParticleZ
	ParticleStar
)

type PetParticle struct {
	Kind  PetParticleKind
	X, Y  float64 // 屏幕坐标（Y 向下）
	VX    float64
	VY    float64
	Age   float64
	Life  float64
	Size  float64
	Phase float64
	R     uint8
	G     uint8
	B     uint8
}

type SpriteAtlas struct {
	mu               sync.Mutex
	Variant          PetVariant
	Cols             int
	Rows             int
	Asymmetric       bool
	CellW            int
	CellH            int
	HasHoldCell      bool
	HasHoldSwayLeft  bool
	HasHoldSwayRight bool
	HasGazeRows      bool

	sheet      *image.NRGBA
	topYRatios []float64
	frameCache map[uint64]*image.NRGBA
}

func NewSpriteAtlas(v PetVariant, raw []byte) *SpriteAtlas {
	cols := v.Cols
	if cols < 1 {
		cols = 1
	}
	rows := v.Rows
	if rows < 1 {
		rows = 1
	}
	a := &SpriteAtlas{
		Variant:    v,
		Cols:       cols,
		Rows:       rows,
		Asymmetric: v.Asymmetric || v.Layout == "codex-v2-8x11",
		frameCache: make(map[uint64]*image.NRGBA, 48),
	}

	var decoded image.Image
	if len(raw) > 0 {
		if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
			decoded = img
		}
	}
	if decoded == nil {
		decoded = makeFallbackCatImage()
		a.Cols = 1
		a.Rows = 1
		a.Variant.Layout = "single-image"
	}

	b := decoded.Bounds()
	nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(nrgba, nrgba.Bounds(), decoded, b.Min, xdraw.Src)
	a.sheet = nrgba

	if a.Variant.Layout == "single-image" {
		a.CellW = maxInt(1, b.Dx())
		a.CellH = maxInt(1, b.Dy())
	} else {
		a.CellW = maxInt(1, b.Dx()/a.Cols)
		a.CellH = maxInt(1, b.Dy()/a.Rows)
	}
	a.topYRatios = make([]float64, a.Rows*a.Cols)
	for i := range a.topYRatios {
		a.topYRatios[i] = 0.14
	}
	a.scanMetrics()
	return a
}

func makeFallbackCatImage() *image.NRGBA {
	w, h := 192, 208
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)*0.5, float64(h)*0.56
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := (float64(x) - cx) / 52.0
			dy := (float64(y) - cy) / 56.0
			if dx*dx+dy*dy <= 1.0 {
				img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
			}
			// 两只小猫耳
			if y >= 32 && y <= 84 {
				if x >= 44 && x <= 78 && (y-32) >= (x-44) {
					img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
				}
				if x >= 114 && x <= 148 && (y-32) >= (148-x) {
					img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
				}
			}
			// 一对琥珀色大眼睛
			ex1, ey := float64(x)-74.0, float64(y)-108.0
			ex2 := float64(x) - 118.0
			if ex1*ex1+ey*ey <= 70.0 || ex2*ex2+ey*ey <= 70.0 {
				img.SetNRGBA(x, y, color.NRGBA{242, 184, 75, 255})
			}
		}
	}
	return img
}

func (a *SpriteAtlas) scanMetrics() {
	if a.sheet == nil {
		return
	}
	w, h := a.sheet.Bounds().Dx(), a.sheet.Bounds().Dy()
	stepX := maxInt(1, a.CellW/24)
	stepY := maxInt(1, a.CellH/24)
	for r := 0; r < a.Rows; r++ {
		y0 := r * a.CellH
		y1 := minInt(h, (r+1)*a.CellH)
		for c := 0; c < a.Cols; c++ {
			x0 := c * a.CellW
			x1 := minInt(w, (c+1)*a.CellW)
			firstY := -1
			opaque := 0
			for y := y0; y < y1; y += stepY {
				rowOff := y * a.sheet.Stride
				for x := x0; x < x1; x += stepX {
					if a.sheet.Pix[rowOff+x*4+3] > 20 {
						opaque++
						if firstY < 0 {
							firstY = y
						}
					}
				}
			}
			if firstY >= 0 && y1 > y0 {
				a.topYRatios[r*a.Cols+c] = float64(firstY-y0) / float64(y1-y0)
			}
			if a.Variant.Layout == "codex-v2-8x11" && r == 4 && opaque >= 6 {
				switch c {
				case 5:
					a.HasHoldCell = true
				case 6:
					a.HasHoldSwayLeft = true
				case 7:
					a.HasHoldSwayRight = true
				}
			}
		}
	}
	a.HasGazeRows = a.Variant.Layout == "codex-v2-8x11" && a.Rows >= 11
}

func (a *SpriteAtlas) AspectRatio() float64 {
	if a.CellH <= 0 {
		return 192.0 / 208.0
	}
	return float64(a.CellW) / float64(a.CellH)
}

func (a *SpriteAtlas) TopYRatio(row, col int) float64 {
	r := clampInt(row, 0, a.Rows-1)
	c := clampInt(col, 0, a.Cols-1)
	idx := r*a.Cols + c
	if idx >= 0 && idx < len(a.topYRatios) {
		return a.topYRatios[idx]
	}
	return 0.14
}

func (a *SpriteAtlas) ScaledFrame(row, col int, mirrored bool, dstW, dstH int) *image.NRGBA {
	if a.sheet == nil || dstW < 2 || dstH < 2 {
		return nil
	}
	if a.Variant.Layout == "single-image" {
		row, col = 0, 0
	} else {
		row = clampInt(row, 0, a.Rows-1)
		col = clampInt(col, 0, a.Cols-1)
	}
	var mirBit uint64
	if mirrored {
		mirBit = 1
	}
	key := (uint64(row) << 40) | (uint64(col) << 32) | (mirBit << 31) | (uint64(dstW) << 15) | uint64(dstH)

	a.mu.Lock()
	if cached, ok := a.frameCache[key]; ok {
		a.mu.Unlock()
		return cached
	}
	a.mu.Unlock()

	srcRect := image.Rect(col*a.CellW, row*a.CellH, (col+1)*a.CellW, (row+1)*a.CellH)
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), a.sheet, srcRect, xdraw.Over, nil)
	if mirrored {
		flipHorizontalNRGBA(dst)
	}

	a.mu.Lock()
	if len(a.frameCache) > 96 {
		a.frameCache = make(map[uint64]*image.NRGBA, 48)
	}
	a.frameCache[key] = dst
	a.mu.Unlock()
	return dst
}

func flipHorizontalNRGBA(img *image.NRGBA) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for y := 0; y < h; y++ {
		row := y * img.Stride
		for x := 0; x < w/2; x++ {
			l := row + x*4
			r := row + (w-1-x)*4
			for k := 0; k < 4; k++ {
				img.Pix[l+k], img.Pix[r+k] = img.Pix[r+k], img.Pix[l+k]
			}
		}
	}
}

// ---------------------------------------------------------------------------
// MeowPet 统一物理常量、6 组独立动画帧节奏表与 64 位 SplitMix 工作节奏规划器
// ---------------------------------------------------------------------------

const (
	gravityAccel        = 2080.0
	holdAnchorTopRatio  = 0.15
	gazeHysteresisDeg   = 17.5
	squashStiffness     = 245.0
	squashDamping       = 13.2
	dazeImpactThreshold = 920.0
	strollSpeed         = 72.0
	sprintSpeed         = 160.0
	maxPlayBurstSec     = 3.2
)

var (
	blinkFrameMs   = []int{300, 95, 105, 125, 130, 310}
	pawWaveFrameMs = []int{135, 130, 145, 260}
	dazedFrameMs   = []int{200, 160, 160, 165, 165, 165, 165, 340}
	napFrameMs     = []int{280, 240, 230, 230, 240, 440}
	playFrameMs    = []int{180, 155, 155, 170, 160, 230}
	focusFrameMs   = []int{420, 200, 205, 225, 205, 490}
	calmLookDirs   = []int{1, 2, 3, 4, 12, 13, 14, 15}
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

func planWorkActivity(status, temperament string, elapsed float64, actorSeed uint64) plannedWorkActivity {
	jitter := unitSample64(actorSeed, 1)
	segmentSpan := 6.0 + jitter*1.6
	initialPhase := unitSample64(actorSeed, 2) * segmentSpan
	timeline := math.Max(0.0, elapsed) + initialPhase
	segIdx := int(math.Floor(timeline / segmentSpan))
	segOffset := timeline - float64(segIdx)*segmentSpan

	table := workActivityProfile(status, temperament)

	rawPick := func(seg int) workActivityKind {
		idx := uint64(0)
		if seg > 0 {
			idx = uint64(seg)
		}
		u := unitSample64(actorSeed^0xc6a4a7935bd1e995, idx+17)
		return chooseWorkWeighted(table, u)
	}

	chosen := rawPick(segIdx)
	if chosen == workPlay {
		priorStreak := 0
		for cur := segIdx - 1; cur >= 0 && priorStreak < 32; cur-- {
			if rawPick(cur) == workPlay {
				priorStreak++
			} else {
				break
			}
		}
		if priorStreak%2 == 1 {
			uDemote := unitSample64(actorSeed^0x5851f42d4c957f2d, uint64(maxInt(0, segIdx))+101)
			chosen = settleWorkFromPlay(table, uDemote)
		}
	}

	localElapsed := segOffset
	if chosen == workPlay && segOffset >= maxPlayBurstSec {
		uSettle := unitSample64(actorSeed^0x2545f4914f6cdd1d, uint64(maxInt(0, segIdx))+257)
		chosen = settleWorkFromPlay(table, uSettle)
		localElapsed = segOffset - maxPlayBurstSec
	}

	var halfIdx uint64
	if localElapsed >= segmentSpan*0.5 {
		halfIdx = 1
	}
	rawDir := splitMix64(actorSeed^0x9e6c63d0676a9a99, uint64(maxInt(0, segIdx))*2+halfIdx+513)
	sector := calmLookDirs[int(rawDir%uint64(len(calmLookDirs)))]
	return plannedWorkActivity{
		kind:         chosen,
		localElapsed: localElapsed,
		glanceSector: sector,
	}
}

func workActivityProfile(status, temperament string) []workWeightEntry {
	if temperament == "quiet" {
		switch status {
		case "READING":
			return []workWeightEntry{{workFocus, 62}, {workCalm, 27}, {workGlance, 11}}
		case "CODING":
			return []workWeightEntry{{workFocus, 54}, {workCalm, 34}, {workGlance, 12}}
		default:
			return []workWeightEntry{{workCalm, 45}, {workFocus, 41}, {workGlance, 14}}
		}
	}
	if temperament == "lively" {
		switch status {
		case "THINKING":
			return []workWeightEntry{{workPlay, 30}, {workFocus, 25}, {workCalm, 23}, {workGlance, 15}, {workGreet, 7}}
		case "READING":
			return []workWeightEntry{{workFocus, 48}, {workCalm, 21}, {workGlance, 17}, {workPlay, 10}, {workGreet, 4}}
		case "CODING":
			return []workWeightEntry{{workPlay, 56}, {workFocus, 16}, {workCalm, 11}, {workGlance, 11}, {workGreet, 6}}
		default:
			return []workWeightEntry{{workPlay, 34}, {workFocus, 23}, {workCalm, 21}, {workGlance, 14}, {workGreet, 8}}
		}
	}
	switch status {
	case "THINKING":
		return []workWeightEntry{{workCalm, 35}, {workFocus, 33}, {workPlay, 18}, {workGlance, 14}}
	case "READING":
		return []workWeightEntry{{workFocus, 60}, {workCalm, 25}, {workGlance, 15}}
	case "CODING":
		return []workWeightEntry{{workPlay, 50}, {workFocus, 22}, {workCalm, 16}, {workGlance, 9}, {workGreet, 3}}
	default:
		return []workWeightEntry{{workFocus, 31}, {workCalm, 27}, {workPlay, 23}, {workGlance, 13}, {workRest, 6}}
	}
}

func chooseWorkWeighted(table []workWeightEntry, u float64) workActivityKind {
	total := 0
	for _, item := range table {
		if item.weight > 0 {
			total += item.weight
		}
	}
	if total <= 0 {
		return workCalm
	}
	ticket := clampFloat(u, 0.0, 0.999999) * float64(total)
	for _, item := range table {
		if item.weight <= 0 {
			continue
		}
		ticket -= float64(item.weight)
		if ticket < 0 {
			return item.kind
		}
	}
	return workCalm
}

func settleWorkFromPlay(table []workWeightEntry, u float64) workActivityKind {
	focusW, calmW := 0, 0
	for _, item := range table {
		if item.kind == workFocus {
			focusW = item.weight
		} else if item.kind == workCalm {
			calmW = item.weight
		}
	}
	sum := focusW + calmW
	if sum <= 0 {
		return workCalm
	}
	if u*float64(sum) < float64(focusW) {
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
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	if h == 0 {
		return 1
	}
	return h
}

// ---------------------------------------------------------------------------
// CatActor: 屏幕坐标系为 Windows 原生 Y 向下（X 向右、Y 向下，FloorY 靠近任务栏上方）
// ---------------------------------------------------------------------------

type holdSample struct {
	t, x, y float64
}

type PetPose struct {
	Frame       *image.NRGBA
	Row, Col    int
	Mirrored    bool
	DrawLeft    float64
	DrawTop     float64
	DrawW       int
	DrawH       int
	HeadX       float64
	HeadTopY    float64
	ShadowX     float64
	ShadowY     float64
	ShadowRX    float64
	ShadowRY    float64
	ShadowAlpha float64
}

type CatActor struct {
	ActorID    string
	ActorSeed  uint64
	IsSubagent bool
	Atlas      *SpriteAtlas
	Scale      float64
	WorkLeft   float64
	WorkTop    float64
	WorkRight  float64
	WorkBottom float64
	FloorY     float64

	// 核心位置（脚底中心点，屏幕像素坐标 Y 向下）
	X, Y   float64
	VX, VY float64 // VY 正值为向下坠落
	Facing float64 // +1 朝右, -1 朝左

	// 抓拎拖拽状态（6px 阈值后才进入拎起姿态）
	Pressing       bool
	PressStartAt   float64
	PressX, PressY float64
	HoldX, HoldY   float64
	HoldTargetX    float64
	HoldTargetY    float64
	HoldVX, HoldVY float64
	holdSamples    []holdSample

	State           CatMotionState
	StateElapsed    float64
	Flight          FlightOrigin
	Gesture         MicroGesture
	GestureElapsed  float64
	GestureDuration float64
	ExternalStatus  string
	StatusElapsed   float64
	ElapsedT        float64

	// 弹性形变（245 / 13.2）与头部平滑追踪
	Squash        float64
	SquashVel     float64
	SmoothedHeadY float64
	HasInitHeadY  bool

	// 视线跟随（16 方向 17.5° 迟滞）与眨眼
	CursorX, CursorY float64
	CursorUpdatedAt  float64
	PrevGazeSector   int // -1 表示无
	BlinkNextAt      float64
	BlinkStartAt     float64

	// 抚摸撸猫判定
	LastHoverX   float64
	LastHoverY   float64
	HasLastHover bool
	PetStrokePx  float64
	LastPurrAt   float64
	PettingUntil float64

	// 自主漫步与跳跃
	DestinationX   float64
	NextDecisionAt float64
	CoilLaunchVy   float64
	CoilLaunchVx   float64
	NextSleepZAt   float64
	NextDustAt     float64

	Particles []PetParticle

	// 单双击消抖（210ms）
	PendingClickAt float64
	ClickCount     int
}

func NewCatActor(actorID string, isSub bool, atlas *SpriteAtlas, workL, workT, workR, workB, scale, startX float64, skyDrop bool) *CatActor {
	floorY := workB - 10.0
	b := &CatActor{
		ActorID:         actorID,
		ActorSeed:       fnv1a64(actorID),
		IsSubagent:      isSub,
		Atlas:           atlas,
		Scale:           scale,
		WorkLeft:        workL,
		WorkTop:         workT,
		WorkRight:       workR,
		WorkBottom:      workB,
		FloorY:          floorY,
		X:               startX,
		Facing:          -1,
		ExternalStatus:  "IDLE",
		PrevGazeSector:  -1,
		BlinkStartAt:    -1,
		BlinkNextAt:     3.6 + rand.Float64()*1.4,
		NextDecisionAt:  16.0 + rand.Float64()*18.0,
		NextSleepZAt:    0.8,
		NextDustAt:      0.12,
		CursorUpdatedAt: -999,
		LastPurrAt:      -99,
		PettingUntil:    -99,
	}
	if skyDrop {
		b.Y = math.Max(workT+90, floorY-320)
		b.VY = 120
		b.State = StateAirborne
		b.Flight = FlightDrop
	} else {
		b.Y = floorY
		b.State = StateResting
	}
	return b
}

func (b *CatActor) SetWorkArea(l, t, r, bot float64) {
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom = l, t, r, bot
	b.FloorY = bot - 10.0
	if b.State != StateAirborne && b.State != StateHeld {
		b.Y = b.FloorY
	} else if b.State == StateAirborne {
		b.Y = clampFloat(b.Y, t+24, b.FloorY)
	}
	w, _ := b.DisplaySize()
	minX := l + w*0.5 + 14
	maxX := r - w*0.5 - 14
	if maxX < minX {
		maxX = minX
	}
	b.X = clampFloat(b.X, minX, maxX)
	if b.State == StateStrolling || b.State == StateSprinting {
		b.DestinationX = clampFloat(b.DestinationX, minX, maxX)
	}
}

func (b *CatActor) UpdateDragWorkArea(l, t, r, bot float64) {
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom = l, t, r, bot
	b.FloorY = bot - 10.0
}

func (b *CatActor) DisplaySize() (float64, float64) {
	h := math.Max(44.0, 132.0*b.Scale)
	w := h * b.Atlas.AspectRatio()
	return w, h
}

func (b *CatActor) BoundsRect() (left, top, right, bottom float64) {
	w, h := b.DisplaySize()
	if b.State == StateHeld {
		topY := b.HoldY - h*holdAnchorTopRatio
		return b.HoldX - w*0.5, topY, b.HoldX + w*0.5, topY + h
	}
	return b.X - w*0.5, b.Y - h, b.X + w*0.5, b.Y
}

func (b *CatActor) HitTest(px, py float64) bool {
	l, t, r, bot := b.BoundsRect()
	return px >= l && px <= r && py >= t && py <= bot
}

func (b *CatActor) ResetToBottomRight() {
	w, _ := b.DisplaySize()
	b.X = clampFloat(b.WorkRight-w*0.5-64, b.WorkLeft+w*0.5+20, b.WorkRight-w*0.5-20)
	b.Y = b.FloorY
	b.VX, b.VY = 0, 0
	b.Facing = -1
	b.Pressing = false
	b.transition(StateResting)
	b.SquashVel += 1.5
	b.TriggerGesture(GesturePawWave)
}

func (b *CatActor) SetExternalStatus(raw string) {
	norm := normalizeStatus(raw)
	if norm != b.ExternalStatus {
		b.ExternalStatus = norm
		b.StatusElapsed = 0
	}
	if norm == "WAITING" || norm == "SLEEP" {
		if b.State != StateHeld && b.State != StateAirborne {
			b.transition(StateNapping)
		}
	} else if b.State == StateNapping && isActiveWork(norm) {
		b.transition(StateResting)
		b.SquashVel += 1.0
	}
	if norm == "ERROR" && b.State != StateHeld {
		b.TriggerGesture(GestureTremble)
	}
}

func (b *CatActor) TriggerGesture(kind MicroGesture) {
	b.Gesture = kind
	b.GestureElapsed = 0
	switch kind {
	case GesturePawWave:
		b.GestureDuration = 0.72
	case GestureNod:
		b.GestureDuration = 0.48
	case GestureHeadShake:
		b.GestureDuration = 0.62
	case GestureTremble:
		b.GestureDuration = 0.88
	case GestureTwirl:
		b.GestureDuration = 0.58
	default:
		b.GestureDuration = 0
	}
}

func (b *CatActor) SpawnParticles(kind PetParticleKind, count int) {
	w, h := b.DisplaySize()
	cx := b.X
	cy := b.Y - h*0.72
	if b.State == StateHeld {
		cx = b.HoldX
		cy = b.HoldY
	}
	for i := 0; i < count; i++ {
		if len(b.Particles) >= 28 {
			b.Particles = b.Particles[1:]
		}
		p := PetParticle{
			Kind:  kind,
			Phase: rand.Float64() * 6.28,
		}
		switch kind {
		case ParticleHeart:
			p.X = cx + (rand.Float64()-0.5)*w*0.65
			p.Y = cy - rand.Float64()*12
			p.VX = (rand.Float64() - 0.5) * 28
			p.VY = -(38 + rand.Float64()*26)
			p.Life = 1.15 + rand.Float64()*0.4
			p.Size = 9 + rand.Float64()*4
			p.R, p.G, p.B = 244, 102, 134
		case ParticleDust:
			p.X = b.X + (rand.Float64()-0.5)*w*0.55
			p.Y = b.FloorY - 4 - rand.Float64()*4
			p.VX = (rand.Float64() - 0.5) * 65
			p.VY = -(14 + rand.Float64()*24)
			p.Life = 0.55 + rand.Float64()*0.25
			p.Size = 5 + rand.Float64()*4
			p.R, p.G, p.B = 215, 212, 204
		case ParticleZ:
			p.X = cx + w*0.18 + (rand.Float64()-0.5)*10
			p.Y = b.Y - h*0.82
			p.VX = 10 + rand.Float64()*10
			p.VY = -(22 + rand.Float64()*12)
			p.Life = 1.65
			p.Size = 10 + rand.Float64()*3
			p.R, p.G, p.B = 186, 216, 255
		case ParticleStar:
			p.X = cx + (rand.Float64()-0.5)*w*0.6
			p.Y = b.Y - h*0.86
			p.VX = (rand.Float64() - 0.5) * 40
			p.VY = -(24 + rand.Float64()*18)
			p.Life = 1.1
			p.Size = 8
			p.R, p.G, p.B = 250, 204, 21
		}
		b.Particles = append(b.Particles, p)
	}
}

func (b *CatActor) UpdateCursor(px, py, now float64) {
	b.CursorX, b.CursorY = px, py
	b.CursorUpdatedAt = now
	if b.State == StateHeld || b.State == StateAirborne {
		b.HasLastHover = false
		return
	}
	if b.HitTest(px, py) {
		if b.HasLastHover {
			dist := math.Hypot(px-b.LastHoverX, py-b.LastHoverY)
			if dist > 1.5 && dist < 80 {
				b.PetStrokePx += dist
				if b.PetStrokePx >= 76 && (now-b.LastPurrAt) >= 0.75 {
					b.PetStrokePx = 0
					b.LastPurrAt = now
					b.PettingUntil = now + 1.5
					b.SquashVel += 0.9
					b.SpawnParticles(ParticleHeart, 2)
				}
			}
		}
		b.LastHoverX, b.LastHoverY = px, py
		b.HasLastHover = true
	} else {
		b.HasLastHover = false
		b.PetStrokePx *= 0.85
	}
}

func (b *CatActor) PointerDown(px, py, now float64) {
	b.Pressing = true
	b.PressStartAt = now
	b.PressX, b.PressY = px, py
	b.holdSamples = b.holdSamples[:0]
	b.holdSamples = append(b.holdSamples, holdSample{t: now, x: px, y: py})
	if b.State == StateAirborne {
		b.engageHold(px, py)
	}
}

func (b *CatActor) PointerMove(px, py, now float64) {
	if !b.Pressing {
		b.UpdateCursor(px, py, now)
		return
	}
	if b.State != StateHeld {
		if math.Hypot(px-b.PressX, py-b.PressY) >= 6.0 {
			b.engageHold(px, py)
		} else {
			return
		}
	}
	b.HoldTargetX, b.HoldTargetY = px, py
	b.holdSamples = append(b.holdSamples, holdSample{t: now, x: px, y: py})
	cutoff := now - 0.14
	for len(b.holdSamples) > 2 && b.holdSamples[0].t < cutoff {
		b.holdSamples = b.holdSamples[1:]
	}
}

func (b *CatActor) engageHold(px, py float64) {
	b.transition(StateHeld)
	b.HoldX, b.HoldY = px, py
	b.HoldTargetX, b.HoldTargetY = px, py
	b.HoldVX, b.HoldVY = 0, 0
	b.PendingClickAt = 0
	b.ClickCount = 0
}

// PointerUp 返回是否发生了短点击（不含拖拽释放）
func (b *CatActor) PointerUp(px, py, now float64) bool {
	wasHeld := b.State == StateHeld
	b.Pressing = false
	if wasHeld {
		vx, vy := 0.0, 0.0
		if len(b.holdSamples) >= 2 {
			first := b.holdSamples[0]
			last := b.holdSamples[len(b.holdSamples)-1]
			dt := last.t - first.t
			if dt > 0.01 {
				vx = clampFloat((last.x-first.x)/dt, -900, 900)
				vy = clampFloat((last.y-first.y)/dt, -950, 950)
			}
		}
		w, h := b.DisplaySize()
		minX := b.WorkLeft + w*0.5 + 14
		maxX := b.WorkRight - w*0.5 - 14
		if maxX < minX {
			maxX = minX
		}
		b.X = clampFloat(b.HoldX, minX, maxX)
		b.Y = b.HoldY + h*(1.0-holdAnchorTopRatio)
		if b.Y >= b.FloorY {
			b.Y = b.FloorY
			b.VX, b.VY = 0, 0
			b.transition(StateTouchdown)
			b.SquashVel += 1.4
		} else {
			b.VX = vx * 0.72
			b.VY = vy * 0.72
			b.transition(StateAirborne)
			if math.Hypot(vx, vy) > 250 {
				b.Flight = FlightToss
			} else {
				b.Flight = FlightDrop
			}
		}
		return false
	}

	// 短点击：走 210ms 单/双击消抖
	b.ClickCount++
	b.PendingClickAt = now + 0.21
	return true
}

func (b *CatActor) Step(dt, now float64, roam, temperament string) (singleClicked, doubleClicked bool) {
	if dt <= 0 {
		return false, false
	}
	if dt > 0.06 {
		dt = 0.06
	}
	b.ElapsedT += dt
	b.StateElapsed += dt
	b.StatusElapsed += dt

	// 处理单双击消抖
	if b.PendingClickAt > 0 && now >= b.PendingClickAt {
		cnt := b.ClickCount
		b.PendingClickAt = 0
		b.ClickCount = 0
		if cnt >= 2 {
			doubleClicked = true
			if b.IsSubagent {
				b.TriggerGesture(GestureTwirl)
			} else {
				b.beginCoilLeap(465, (rand.Float64()-0.5)*70)
			}
			b.SpawnParticles(ParticleHeart, 3)
		} else {
			singleClicked = true
			if b.State == StateNapping {
				b.transition(StateResting)
			}
			b.SquashVel += 1.3
			b.TriggerGesture(GesturePawWave)
			b.SpawnParticles(ParticleHeart, 1)
		}
	}

	if b.Gesture != GestureNone {
		b.GestureElapsed += dt
		if b.GestureElapsed >= b.GestureDuration {
			b.Gesture = GestureNone
			b.GestureElapsed = 0
		}
	}

	w, _ := b.DisplaySize()
	minX := b.WorkLeft + w*0.5 + 14
	maxX := b.WorkRight - w*0.5 - 14
	if maxX < minX {
		maxX = minX
	}

	squashTarget := 0.0

	switch b.State {
	case StateHeld:
		prevX, prevY := b.HoldX, b.HoldY
		alpha := 1.0 - math.Exp(-dt*24.0)
		b.HoldX += (b.HoldTargetX - b.HoldX) * alpha
		b.HoldY += (b.HoldTargetY - b.HoldY) * alpha
		b.HoldVX = (b.HoldX - prevX) / dt
		b.HoldVY = (b.HoldY - prevY) / dt
		b.X = b.HoldX
		squashTarget = -0.05
	case StateAirborne:
		b.VY += gravityAccel * dt
		b.X += b.VX * dt
		b.Y += b.VY * dt
		if b.X < minX {
			b.X = minX
			b.VX = math.Abs(b.VX) * 0.55
		} else if b.X > maxX {
			b.X = maxX
			b.VX = -math.Abs(b.VX) * 0.55
		}
		squashTarget = -math.Min(0.11, math.Abs(b.VY)/5800.0)
		if b.Y >= b.FloorY {
			impact := math.Abs(b.VY)
			b.Y = b.FloorY
			b.VX, b.VY = 0, 0
			b.SquashVel += clampFloat(impact*0.0023, 0.8, 4.0)
			if impact > 450 {
				b.SpawnParticles(ParticleDust, 5)
			} else {
				b.SpawnParticles(ParticleDust, 2)
			}
			if b.Flight == FlightToss && impact > dazeImpactThreshold {
				b.transition(StateDazed)
				b.SpawnParticles(ParticleStar, 3)
			} else {
				b.transition(StateTouchdown)
			}
		}
	case StateCoiling:
		squashTarget = 0.25
		if b.StateElapsed >= 0.15 {
			b.VY = -b.CoilLaunchVy
			b.VX = b.CoilLaunchVx
			b.transition(StateAirborne)
			b.Flight = FlightLeap
		}
	case StateTouchdown:
		squashTarget = 0.16
		if b.StateElapsed >= 0.20 {
			b.transition(StateResting)
		}
	case StateDazed:
		if b.StateElapsed >= 2.3 {
			b.transition(StateResting)
			b.TriggerGesture(GestureHeadShake)
		}
	case StateCelebrating:
		squashTarget = math.Sin(b.StateElapsed*13.6) * 0.11
		if b.StateElapsed >= 2.0 {
			b.transition(StateResting)
		}
	case StateStrolling, StateSprinting:
		speed := strollSpeed
		if b.State == StateSprinting {
			speed = sprintSpeed
		}
		dx := b.DestinationX - b.X
		if math.Abs(dx) <= speed*dt+2 {
			b.X = clampFloat(b.DestinationX, minX, maxX)
			b.transition(StateResting)
		} else {
			if dx > 0 {
				b.Facing = 1
				b.X += speed * dt
			} else {
				b.Facing = -1
				b.X -= speed * dt
			}
			b.X = clampFloat(b.X, minX, maxX)
			if b.State == StateSprinting {
				b.NextDustAt -= dt
				if b.NextDustAt <= 0 {
					b.NextDustAt = 0.16
					b.SpawnParticles(ParticleDust, 1)
				}
			}
		}
	case StateNapping:
		b.NextSleepZAt -= dt
		if b.NextSleepZAt <= 0 {
			b.NextSleepZAt = 1.60
			b.SpawnParticles(ParticleZ, 1)
		}
	case StateResting, StatePerched:
		if b.State == StatePerched && b.StateElapsed >= 5.5 {
			b.transition(StateResting)
		}
		if !b.IsSubagent && roam == "free" && temperament != "quiet" && b.ElapsedT >= b.NextDecisionAt {
			b.decideRoam(temperament, minX, maxX)
		}
	}

	// 弹性压扁弹簧（stiffness = 245.0, damping = 13.2）
	sqAcc := (squashTarget-b.Squash)*squashStiffness - b.SquashVel*squashDamping
	b.SquashVel += sqAcc * dt
	b.Squash += b.SquashVel * dt
	if math.Abs(b.Squash) < 0.001 && math.Abs(b.SquashVel) < 0.005 && squashTarget == 0 {
		b.Squash, b.SquashVel = 0, 0
	}
	if b.Gesture == GestureNod {
		b.Squash += math.Sin((b.GestureElapsed/math.Max(0.01, b.GestureDuration))*math.Pi*2.0) * 0.05
	}

	// 粒子更新
	kept := b.Particles[:0]
	for _, p := range b.Particles {
		p.Age += dt
		if p.Age < p.Life {
			p.X += p.VX * dt
			p.Y += p.VY * dt
			if p.Kind == ParticleHeart || p.Kind == ParticleZ {
				p.X += math.Sin(p.Age*4.0+p.Phase) * 14 * dt
			}
			kept = append(kept, p)
		}
	}
	b.Particles = kept
	return singleClicked, doubleClicked
}

func (b *CatActor) beginCoilLeap(jumpVy, vx float64) {
	b.CoilLaunchVy = jumpVy
	b.CoilLaunchVx = vx
	b.transition(StateCoiling)
}

func (b *CatActor) decideRoam(temperament string, minX, maxX float64) {
	working := isActiveWork(b.ExternalStatus)
	if temperament == "lively" {
		b.NextDecisionAt = b.ElapsedT + 8.0 + rand.Float64()*8.0
	} else {
		b.NextDecisionAt = b.ElapsedT + 26.0 + rand.Float64()*24.0
	}
	roll := rand.Float64()
	if roll < 0.72 {
		dir := 1.0
		if rand.Intn(2) == 0 {
			dir = -1.0
		}
		dist := 60.0 + rand.Float64()*120.0
		if temperament == "lively" {
			dist = 100.0 + rand.Float64()*180.0
		}
		target := clampFloat(b.X+dir*dist, minX+10, maxX-10)
		if math.Abs(target-b.X) < 28 {
			if b.X > (minX+maxX)*0.5 {
				target = math.Max(minX+10, b.X-90)
			} else {
				target = math.Min(maxX-10, b.X+90)
			}
		}
		b.DestinationX = target
		if temperament == "lively" && !working && roll < 0.25 {
			b.transition(StateSprinting)
		} else {
			b.transition(StateStrolling)
		}
	} else if !working && roll < 0.88 {
		b.beginCoilLeap(440, (rand.Float64()-0.5)*50)
	} else {
		b.TriggerGesture(GesturePawWave)
	}
}

func (b *CatActor) transition(next CatMotionState) {
	if b.State != next {
		b.State = next
		b.StateElapsed = 0
		if next != StateResting && next != StatePerched && next != StateTouchdown {
			b.PrevGazeSector = -1
			b.BlinkStartAt = -1
		}
	}
}

func (b *CatActor) IsHighFreqActive(now float64) bool {
	if b.State == StateHeld || b.State == StateAirborne || b.State == StateStrolling || b.State == StateSprinting ||
		b.State == StateCoiling || b.State == StateTouchdown || b.State == StateDazed || b.State == StateCelebrating {
		return true
	}
	if b.Gesture != GestureNone || len(b.Particles) > 0 || math.Abs(b.Squash) > 0.004 || math.Abs(b.SquashVel) > 0.01 {
		return true
	}
	if now < b.PettingUntil || b.PendingClickAt > 0 || b.BlinkStartAt >= 0 {
		return true
	}
	if isActiveWork(b.ExternalStatus) || b.State == StateNapping {
		return true
	}
	return false
}

func (b *CatActor) CurrentPose(now float64, temperament string) PetPose {
	row, col, mirrored := b.selectCell(now, temperament)
	baseW, baseH := b.DisplaySize()

	calm := (b.State == StateResting || b.State == StatePerched || b.State == StateNapping) && b.Gesture == GestureNone
	breath := 0.0
	if calm {
		breath = math.Sin(b.ElapsedT*2.4) * 0.012
	}
	sx := 1.0 + b.Squash*0.22 - breath*0.5
	sy := 1.0 - b.Squash*0.20 + breath
	if b.Gesture == GestureTwirl {
		sx *= math.Abs(math.Cos((b.GestureElapsed/math.Max(0.01, b.GestureDuration))*math.Pi*2.0))*0.85 + 0.15
	}

	drawW := maxInt(16, int(math.Round(baseW*sx)))
	drawH := maxInt(16, int(math.Round(baseH*sy)))

	var drawLeft, drawTop, spriteBottomY, centerX float64
	if b.State == StateHeld {
		centerX = b.HoldX
		drawLeft = b.HoldX - float64(drawW)*0.5
		drawTop = b.HoldY - float64(drawH)*holdAnchorTopRatio
		spriteBottomY = drawTop + float64(drawH)
	} else {
		centerX = b.X
		drawLeft = b.X - float64(drawW)*0.5
		drawTop = b.Y - float64(drawH)
		spriteBottomY = b.Y
	}

	topFrac := b.Atlas.TopYRatio(row, col)
	rawHeadY := drawTop + float64(drawH)*topFrac
	if !b.HasInitHeadY {
		b.SmoothedHeadY = rawHeadY
		b.HasInitHeadY = true
	} else {
		b.SmoothedHeadY += (rawHeadY - b.SmoothedHeadY) * 0.28
	}

	heightAboveFloor := math.Max(0, b.FloorY-spriteBottomY)
	shadowRatio := clampFloat(1.0-heightAboveFloor/400.0, 0.25, 1.0)

	return PetPose{
		Frame:       b.Atlas.ScaledFrame(row, col, mirrored, drawW, drawH),
		Row:         row,
		Col:         col,
		Mirrored:    mirrored,
		DrawLeft:    drawLeft,
		DrawTop:     drawTop,
		DrawW:       drawW,
		DrawH:       drawH,
		HeadX:       centerX,
		HeadTopY:    b.SmoothedHeadY,
		ShadowX:     centerX,
		ShadowY:     b.FloorY - 2.0,
		ShadowRX:    baseW * 0.30 * shadowRatio,
		ShadowRY:    math.Max(3.5, baseH*0.048*shadowRatio),
		ShadowAlpha: 0.24 * shadowRatio,
	}
}

func (b *CatActor) selectCell(now float64, temperament string) (int, int, bool) {
	switch b.Atlas.Variant.Layout {
	case "single-image":
		return 0, 0, b.Facing < 0
	case "compact-4x3":
		return b.selectCompact4x3()
	default:
		return b.selectCodex8x11(now, temperament)
	}
}

func (b *CatActor) selectCompact4x3() (int, int, bool) {
	switch b.State {
	case StateStrolling, StateSprinting:
		return 1, int(math.Floor(b.ElapsedT*8.0)) % 4, b.Facing < 0
	case StateHeld:
		return 0, 3, b.HoldVX < 0
	case StateAirborne, StateCoiling, StateTouchdown, StateCelebrating:
		return 0, 2, b.Facing < 0
	case StateNapping:
		return 2, 2 + (int(math.Floor(b.ElapsedT*2.5)) % 2), false
	case StateDazed:
		return 0, 3, false
	default:
		if isActiveWork(b.ExternalStatus) {
			return 2, int(math.Floor(b.ElapsedT*4.5)) % 2, false
		}
		if b.BlinkStartAt >= 0 {
			return 0, 1, false
		}
		return 0, 0, false
	}
}

func (b *CatActor) selectCodex8x11(now float64, temperament string) (int, int, bool) {
	if b.State == StateHeld {
		if b.Atlas.HasHoldCell {
			col := 5
			if math.Abs(b.HoldVX) > 28 {
				if b.HoldVX > 28 {
					if b.Atlas.HasHoldSwayLeft {
						col = 6
					} else if b.Atlas.HasHoldSwayRight {
						col = 7
					}
				} else {
					if b.Atlas.HasHoldSwayRight {
						col = 7
					} else if b.Atlas.HasHoldSwayLeft {
						col = 6
					}
				}
			}
			return 4, col, false
		}
		return 4, 2, false
	}
	if b.State == StateCoiling {
		return 4, 0, false
	}
	if b.State == StateAirborne {
		if b.VY < -130 {
			return 4, 1, false
		}
		if b.VY > 130 {
			return 4, 3, false
		}
		return 4, 2, false
	}
	if b.State == StateTouchdown {
		return 4, 4, false
	}
	if b.State == StateDazed || b.ExternalStatus == "ERROR" || b.Gesture == GestureTremble {
		t := b.ElapsedT
		if b.State == StateDazed {
			t = b.StateElapsed
		}
		return 5, pickTimedFrame(dazedFrameMs, t), false
	}
	if b.State == StateStrolling || b.State == StateSprinting {
		fps := 8.2
		if b.State == StateSprinting {
			fps = 10.4
		}
		col := int(math.Floor(b.ElapsedT*fps)) % 8
		if b.Facing < 0 {
			if b.Atlas.Asymmetric {
				return 2, col, false
			}
			return 1, col, true
		}
		return 1, col, false
	}
	if b.State == StateCelebrating || b.Gesture == GesturePawWave {
		t := b.StateElapsed
		if b.Gesture == GesturePawWave {
			t = b.GestureElapsed
		}
		return 3, pickTimedFrame(pawWaveFrameMs, t), false
	}
	if b.State == StateNapping || b.ExternalStatus == "WAITING" {
		return 6, pickTimedFrame(napFrameMs, b.StateElapsed), false
	}
	if isActiveWork(b.ExternalStatus) && b.State == StateResting && b.Gesture == GestureNone {
		planned := planWorkActivity(b.ExternalStatus, temperament, b.StatusElapsed, b.ActorSeed)
		switch planned.kind {
		case workPlay:
			return 7, pickTimedFrame(playFrameMs, planned.localElapsed), false
		case workFocus:
			return 8, pickTimedFrame(focusFrameMs, planned.localElapsed), false
		case workRest:
			return 6, pickTimedFrame(napFrameMs, planned.localElapsed), false
		case workGreet:
			return 3, pickTimedFrame(pawWaveFrameMs, planned.localElapsed), false
		case workGlance:
			if b.Atlas.HasGazeRows {
				if planned.glanceSector < 8 {
					return 9, planned.glanceSector, false
				}
				return 10, planned.glanceSector - 8, false
			}
			return 0, 0, false
		default:
			// workCalm -> fall through to calm gaze / blink
		}
	}
	if now < b.PettingUntil && b.State != StateNapping {
		return 3, pickTimedFrame(pawWaveFrameMs, now-b.LastPurrAt), false
	}

	// 16 方向平滑视线追踪（17.5° 迟滞，稳健防扇区边界抖动）
	isCalm := (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone
	onBody := b.HitTest(b.CursorX, b.CursorY)
	recentlyPetted := (now - b.LastPurrAt) < 1.8
	if isCalm && b.Atlas.HasGazeRows && !onBody && !recentlyPetted && (now-b.CursorUpdatedAt) <= 2.2 {
		_, h := b.DisplaySize()
		headX := b.X
		headY := b.Y - h*0.68
		dx := b.CursorX - headX
		dyUp := headY - b.CursorY // 转为 Y 向上与 8×11 顺时针 0°=正上方对齐
		dist := math.Hypot(dx, dyUp)
		maxDist := 360.0
		if temperament == "quiet" {
			maxDist = 200.0
		}
		if dist >= 38.0 && dist <= maxDist {
			deg := math.Mod(math.Atan2(dx, dyUp)*180.0/math.Pi+360.0, 360.0)
			sector := int(math.Round(deg/22.5)) % 16
			if b.PrevGazeSector >= 0 {
				prevCenter := float64(b.PrevGazeSector) * 22.5
				diff := math.Mod(math.Abs(deg-prevCenter), 360.0)
				if diff > 180.0 {
					diff = 360.0 - diff
				}
				if diff <= gazeHysteresisDeg {
					sector = b.PrevGazeSector
				}
			}
			b.PrevGazeSector = sector
			b.BlinkStartAt = -1
			if sector < 8 {
				return 9, sector, false
			}
			return 10, sector - 8, false
		}
		b.PrevGazeSector = -1
	} else {
		b.PrevGazeSector = -1
	}

	// 静止眨眼周期
	if b.BlinkStartAt >= 0 {
		be := b.ElapsedT - b.BlinkStartAt
		total := 0.0
		for _, d := range blinkFrameMs {
			total += float64(d) / 1000.0
		}
		if be >= total {
			b.BlinkStartAt = -1
			b.BlinkNextAt = b.ElapsedT + 3.6 + rand.Float64()*1.4
			return 0, 0, false
		}
		return 0, pickTimedFrame(blinkFrameMs, be), false
	}
	if b.ElapsedT >= b.BlinkNextAt {
		b.BlinkStartAt = b.ElapsedT
	}
	return 0, 0, false
}

func pickTimedFrame(durationsMs []int, tSec float64) int {
	if len(durationsMs) == 0 {
		return 0
	}
	total := 0
	for _, d := range durationsMs {
		total += d
	}
	if total <= 0 {
		return 0
	}
	ms := int(math.Floor(math.Max(0, tSec)*1000.0)) % total
	acc := 0
	for i, d := range durationsMs {
		acc += d
		if ms < acc {
			return i
		}
	}
	return len(durationsMs) - 1
}

func normalizeStatus(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	switch s {
	case "", "IDLE", "READY", "DONE":
		return "IDLE"
	case "THINKING", "PLANNING":
		return "THINKING"
	case "READING", "SEARCHING":
		return "READING"
	case "CODING", "EDITING", "WRITING":
		return "CODING"
	case "WORKING", "RUNNING", "RUNNING_CMD", "BUSY":
		return "WORKING"
	case "WAITING", "SLEEP", "RESTING":
		return "WAITING"
	case "WAITING_USER", "APPROVAL":
		return "WAITING_USER"
	case "ERROR", "FAILED":
		return "ERROR"
	default:
		return s
	}
}

func isActiveWork(st string) bool {
	switch st {
	case "THINKING", "READING", "CODING", "WORKING":
		return true
	default:
		return false
	}
}

func defaultBadgeForStatus(st string) string {
	switch normalizeStatus(st) {
	case "THINKING":
		return "思考中"
	case "READING":
		return "阅读检索"
	case "CODING":
		return "编写修改"
	case "WORKING":
		return "执行任务"
	case "WAITING":
		return "休眠小憩"
	case "WAITING_USER":
		return "待确认"
	case "ERROR":
		return "遇到异常"
	default:
		return "待命"
	}
}

func statusDotRGB(st string) (uint8, uint8, uint8) {
	switch normalizeStatus(st) {
	case "THINKING", "READING":
		return 56, 189, 248
	case "CODING", "WORKING":
		return 34, 197, 94
	case "WAITING_USER":
		return 245, 158, 11
	case "ERROR":
		return 239, 68, 68
	case "WAITING":
		return 148, 163, 184
	default:
		return 16, 185, 129
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
