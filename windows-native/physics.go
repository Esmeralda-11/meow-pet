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

type PetBodyMode int

const (
	ModeIdle PetBodyMode = iota
	ModeWalk
	ModeRun
	ModeSit
	ModeSleep
	ModeCrouch
	ModeAir
	ModeLand
	ModeDrag
	ModeDizzy
	ModeDance
)

type PetAirKind int

const (
	AirDrop PetAirKind = iota
	AirJump
	AirThrow
)

type PetPulseKind int

const (
	PulseNone PetPulseKind = iota
	PulseWave
	PulseNod
	PulseShiver
	PulseSpin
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
	mu              sync.Mutex
	Variant         PetVariant
	Cols            int
	Rows            int
	Asymmetric      bool
	CellW           int
	CellH           int
	HasHoldCell     bool
	HasHoldSwayLeft bool
	HasHoldSwayRight bool
	HasGazeRows     bool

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
// PetBody: 屏幕坐标系为 Windows 原生 Y 向下（X 向右、Y 向下，FloorY 靠近任务栏上方）
// ---------------------------------------------------------------------------

var (
	idleBlinkMs = []int{280, 110, 110, 140, 140, 320}
	waveMs      = []int{140, 140, 140, 280}
	failMs      = []int{220, 170, 170, 170, 170, 170, 170, 360}
	sleepMs     = []int{260, 220, 220, 220, 220, 420}
	yarnMs      = []int{190, 165, 160, 175, 165, 245}
	reviewMs    = []int{440, 210, 210, 240, 210, 520}
)

type dragSample struct {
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

type PetBody struct {
	ActorID     string
	IsSubagent  bool
	Atlas       *SpriteAtlas
	Scale       float64
	WorkLeft    float64
	WorkTop     float64
	WorkRight   float64
	WorkBottom  float64
	FloorY      float64

	// 核心位置（脚底中心点，屏幕像素坐标 Y 向下）
	X, Y   float64
	VX, VY float64 // VY 正值为向下坠落
	Facing float64 // +1 朝右, -1 朝左

	// 拖拽状态（6px 阈值后才进入抓拎姿态）
	Pressing        bool
	PressStartAt    float64
	PressX, PressY  float64
	DragX, DragY    float64
	DragTargetX     float64
	DragTargetY     float64
	DragVX, DragVY  float64
	dragHistory     []dragSample

	Mode            PetBodyMode
	ModeT           float64
	AirKind         PetAirKind
	Pulse           PetPulseKind
	PulseT          float64
	PulseDuration   float64
	ExternalStatus  string
	StatusElapsed   float64
	ElapsedT        float64

	// 弹性形变与头部平滑追踪
	SQ, SQV         float64
	SmoothedHeadY   float64
	HasInitHeadY    bool

	// 视线跟随（16 方向 19° 迟滞）与眨眼
	CursorX, CursorY float64
	CursorUpdatedAt  float64
	PrevGazeSector   int // -1 表示无
	BlinkNextAt      float64
	BlinkStartAt     float64

	// 抚摸撸猫判定
	LastHoverX      float64
	LastHoverY      float64
	HasLastHover    bool
	StrokeAcc       float64
	LastPurrAt      float64
	PettingUntil    float64

	// 自主漫步与跳跃
	WalkTargetX     float64
	NextDecisionAt  float64
	CrouchJumpV     float64
	CrouchJumpVX    float64
	NextSleepZAt    float64
	NextDustAt      float64

	Particles []PetParticle

	// 单双击消抖（210ms）
	PendingClickAt  float64
	ClickCount      int
}

func NewPetBody(actorID string, isSub bool, atlas *SpriteAtlas, workL, workT, workR, workB, scale, startX float64, skyDrop bool) *PetBody {
	floorY := workB - 10.0
	b := &PetBody{
		ActorID:        actorID,
		IsSubagent:     isSub,
		Atlas:          atlas,
		Scale:          scale,
		WorkLeft:       workL,
		WorkTop:        workT,
		WorkRight:      workR,
		WorkBottom:     workB,
		FloorY:         floorY,
		X:              startX,
		Facing:         -1,
		ExternalStatus: "IDLE",
		PrevGazeSector: -1,
		BlinkStartAt:   -1,
		BlinkNextAt:    3.6 + rand.Float64()*1.4,
		NextDecisionAt: 16.0 + rand.Float64()*18.0,
		NextSleepZAt:   0.8,
		NextDustAt:     0.12,
		CursorUpdatedAt: -999,
		LastPurrAt:     -99,
		PettingUntil:   -99,
	}
	if skyDrop {
		b.Y = math.Max(workT+90, floorY-320)
		b.VY = 120
		b.Mode = ModeAir
		b.AirKind = AirDrop
	} else {
		b.Y = floorY
		b.Mode = ModeIdle
	}
	return b
}

func (b *PetBody) SetWorkArea(l, t, r, bot float64) {
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom = l, t, r, bot
	b.FloorY = bot - 10.0
	if b.Mode != ModeAir && b.Mode != ModeDrag {
		b.Y = b.FloorY
	}
	w, _ := b.DisplaySize()
	b.X = clampFloat(b.X, l+w*0.5+8, r-w*0.5-8)
}

func (b *PetBody) DisplaySize() (float64, float64) {
	h := math.Max(44.0, 132.0*b.Scale)
	w := h * b.Atlas.AspectRatio()
	return w, h
}

func (b *PetBody) BoundsRect() (left, top, right, bottom float64) {
	w, h := b.DisplaySize()
	const scruffRatio = 36.0 / 256.0
	if b.Mode == ModeDrag {
		topY := b.DragY - h*scruffRatio
		return b.DragX - w*0.5, topY, b.DragX + w*0.5, topY + h
	}
	return b.X - w*0.5, b.Y - h, b.X + w*0.5, b.Y
}

func (b *PetBody) HitTest(px, py float64) bool {
	l, t, r, bot := b.BoundsRect()
	return px >= l && px <= r && py >= t && py <= bot
}

func (b *PetBody) ResetToBottomRight() {
	w, _ := b.DisplaySize()
	b.X = clampFloat(b.WorkRight-w*0.5-64, b.WorkLeft+w*0.5+20, b.WorkRight-w*0.5-20)
	b.Y = b.FloorY
	b.VX, b.VY = 0, 0
	b.Facing = -1
	b.Pressing = false
	b.setMode(ModeIdle)
	b.SQV += 1.5
	b.DoPulse(PulseWave)
}

func (b *PetBody) SetExternalStatus(raw string) {
	norm := normalizeStatus(raw)
	if norm != b.ExternalStatus {
		b.ExternalStatus = norm
		b.StatusElapsed = 0
	}
	if norm == "WAITING" || norm == "SLEEP" {
		if b.Mode != ModeDrag && b.Mode != ModeAir {
			b.setMode(ModeSleep)
		}
	} else if b.Mode == ModeSleep && isActiveWork(norm) {
		b.setMode(ModeIdle)
		b.SQV += 1.0
	}
	if norm == "ERROR" && b.Mode != ModeDrag {
		b.DoPulse(PulseShiver)
	}
}

func (b *PetBody) DoPulse(kind PetPulseKind) {
	b.Pulse = kind
	b.PulseT = 0
	switch kind {
	case PulseWave:
		b.PulseDuration = 0.72
	case PulseNod:
		b.PulseDuration = 0.45
	case PulseShiver:
		b.PulseDuration = 0.90
	case PulseSpin:
		b.PulseDuration = 0.55
	default:
		b.PulseDuration = 0
	}
}

func (b *PetBody) SpawnParticles(kind PetParticleKind, count int) {
	w, h := b.DisplaySize()
	cx := b.X
	cy := b.Y - h*0.72
	if b.Mode == ModeDrag {
		cx = b.DragX
		cy = b.DragY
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

func (b *PetBody) UpdateCursor(px, py, now float64) {
	b.CursorX, b.CursorY = px, py
	b.CursorUpdatedAt = now
	if b.Mode == ModeDrag || b.Mode == ModeAir {
		b.HasLastHover = false
		return
	}
	if b.HitTest(px, py) {
		if b.HasLastHover {
			dist := math.Hypot(px-b.LastHoverX, py-b.LastHoverY)
			if dist > 1.5 && dist < 80 {
				b.StrokeAcc += dist
				if b.StrokeAcc >= 76 && (now-b.LastPurrAt) >= 0.75 {
					b.StrokeAcc = 0
					b.LastPurrAt = now
					b.PettingUntil = now + 1.5
					b.SQV += 0.9
					b.SpawnParticles(ParticleHeart, 2)
				}
			}
		}
		b.LastHoverX, b.LastHoverY = px, py
		b.HasLastHover = true
	} else {
		b.HasLastHover = false
		b.StrokeAcc *= 0.85
	}
}

func (b *PetBody) PointerDown(px, py, now float64) {
	b.Pressing = true
	b.PressStartAt = now
	b.PressX, b.PressY = px, py
	b.dragHistory = b.dragHistory[:0]
	b.dragHistory = append(b.dragHistory, dragSample{t: now, x: px, y: py})
	if b.Mode == ModeAir {
		b.enterDrag(px, py)
	}
}

func (b *PetBody) PointerMove(px, py, now float64) {
	if !b.Pressing {
		b.UpdateCursor(px, py, now)
		return
	}
	if b.Mode != ModeDrag {
		if math.Hypot(px-b.PressX, py-b.PressY) >= 6.0 {
			b.enterDrag(px, py)
		} else {
			return
		}
	}
	b.DragTargetX, b.DragTargetY = px, py
	b.dragHistory = append(b.dragHistory, dragSample{t: now, x: px, y: py})
	cutoff := now - 0.14
	for len(b.dragHistory) > 2 && b.dragHistory[0].t < cutoff {
		b.dragHistory = b.dragHistory[1:]
	}
}

func (b *PetBody) enterDrag(px, py float64) {
	b.setMode(ModeDrag)
	b.DragX, b.DragY = px, py
	b.DragTargetX, b.DragTargetY = px, py
	b.DragVX, b.DragVY = 0, 0
	b.PendingClickAt = 0
	b.ClickCount = 0
}

// PointerUp 返回是否发生了短点击（不含拖拽释放）
func (b *PetBody) PointerUp(px, py, now float64) bool {
	wasDrag := b.Mode == ModeDrag
	b.Pressing = false
	if wasDrag {
		vx, vy := 0.0, 0.0
		if len(b.dragHistory) >= 2 {
			first := b.dragHistory[0]
			last := b.dragHistory[len(b.dragHistory)-1]
			dt := last.t - first.t
			if dt > 0.01 {
				vx = clampFloat((last.x-first.x)/dt, -900, 900)
				vy = clampFloat((last.y-first.y)/dt, -950, 950)
			}
		}
		_, h := b.DisplaySize()
		const scruffRatio = 36.0 / 256.0
		b.X = b.DragX
		b.Y = b.DragY + h*(1.0-scruffRatio)
		if b.Y >= b.FloorY {
			b.Y = b.FloorY
			b.VX, b.VY = 0, 0
			b.setMode(ModeLand)
			b.SQV += 1.4
		} else {
			b.VX = vx * 0.72
			b.VY = vy * 0.72
			b.setMode(ModeAir)
			if math.Hypot(vx, vy) > 260 {
				b.AirKind = AirThrow
			} else {
				b.AirKind = AirDrop
			}
		}
		return false
	}

	// 短点击：走 210ms 单/双击消抖
	b.ClickCount++
	b.PendingClickAt = now + 0.21
	return true
}

func (b *PetBody) Step(dt, now float64, roam, temperament string) (singleClicked, doubleClicked bool) {
	if dt <= 0 {
		return false, false
	}
	if dt > 0.06 {
		dt = 0.06
	}
	b.ElapsedT += dt
	b.ModeT += dt
	b.StatusElapsed += dt

	// 处理单双击消抖
	if b.PendingClickAt > 0 && now >= b.PendingClickAt {
		cnt := b.ClickCount
		b.PendingClickAt = 0
		b.ClickCount = 0
		if cnt >= 2 {
			doubleClicked = true
			b.startHop(480, (rand.Float64()-0.5)*70)
			b.SpawnParticles(ParticleHeart, 3)
		} else {
			singleClicked = true
			if b.Mode == ModeSleep {
				b.setMode(ModeIdle)
			}
			b.SQV += 1.3
			b.DoPulse(PulseWave)
			b.SpawnParticles(ParticleHeart, 1)
		}
	}

	if b.Pulse != PulseNone {
		b.PulseT += dt
		if b.PulseT >= b.PulseDuration {
			b.Pulse = PulseNone
			b.PulseT = 0
		}
	}

	w, _ := b.DisplaySize()
	minX := b.WorkLeft + w*0.5 + 14
	maxX := b.WorkRight - w*0.5 - 14
	if maxX < minX {
		maxX = minX
	}

	switch b.Mode {
	case ModeDrag:
		prevX, prevY := b.DragX, b.DragY
		alpha := 1.0 - math.Exp(-dt*24.0)
		b.DragX += (b.DragTargetX - b.DragX) * alpha
		b.DragY += (b.DragTargetY - b.DragY) * alpha
		b.DragVX = (b.DragX - prevX) / dt
		b.DragVY = (b.DragY - prevY) / dt
		b.X = clampFloat(b.DragX, minX, maxX)
	case ModeAir:
		const gravity = 2300.0
		b.VY += gravity * dt
		b.X += b.VX * dt
		b.Y += b.VY * dt
		if b.X < minX {
			b.X = minX
			b.VX = math.Abs(b.VX) * 0.55
		} else if b.X > maxX {
			b.X = maxX
			b.VX = -math.Abs(b.VX) * 0.55
		}
		if b.Y >= b.FloorY {
			impact := math.Abs(b.VY)
			b.Y = b.FloorY
			b.VX, b.VY = 0, 0
			b.SQV += clampFloat(impact*0.0022, 0.8, 3.8)
			if impact > 450 {
				b.SpawnParticles(ParticleDust, 5)
			} else {
				b.SpawnParticles(ParticleDust, 2)
			}
			if b.AirKind == AirThrow && impact > 980 {
				b.setMode(ModeDizzy)
				b.SpawnParticles(ParticleStar, 3)
			} else {
				b.setMode(ModeLand)
			}
		}
	case ModeCrouch:
		if b.ModeT >= 0.14 {
			b.VY = -b.CrouchJumpV
			b.VX = b.CrouchJumpVX
			b.setMode(ModeAir)
			b.AirKind = AirJump
		}
	case ModeLand:
		if b.ModeT >= 0.16 {
			b.setMode(ModeIdle)
		}
	case ModeDizzy:
		if b.ModeT >= 2.2 {
			b.setMode(ModeIdle)
		}
	case ModeWalk, ModeRun:
		speed := 66.0
		if b.Mode == ModeRun {
			speed = 148.0
		}
		dx := b.WalkTargetX - b.X
		if math.Abs(dx) <= speed*dt+2 {
			b.X = clampFloat(b.WalkTargetX, minX, maxX)
			b.setMode(ModeIdle)
		} else {
			if dx > 0 {
				b.Facing = 1
				b.X += speed * dt
			} else {
				b.Facing = -1
				b.X -= speed * dt
			}
			b.X = clampFloat(b.X, minX, maxX)
			if b.Mode == ModeRun {
				b.NextDustAt -= dt
				if b.NextDustAt <= 0 {
					b.NextDustAt = 0.16
					b.SpawnParticles(ParticleDust, 1)
				}
			}
		}
	case ModeSleep:
		b.NextSleepZAt -= dt
		if b.NextSleepZAt <= 0 {
			b.NextSleepZAt = 1.65
			b.SpawnParticles(ParticleZ, 1)
		}
	case ModeIdle, ModeSit:
		if b.Mode == ModeSit && b.ModeT >= 5.5 {
			b.setMode(ModeIdle)
		}
		if !b.IsSubagent && roam == "free" && temperament != "quiet" && b.ElapsedT >= b.NextDecisionAt {
			b.decideRoam(temperament, minX, maxX)
		}
	}

	// 弹性压扁弹簧
	sqAcc := -b.SQ*170.0 - b.SQV*14.0
	b.SQV += sqAcc * dt
	b.SQ += b.SQV * dt
	if math.Abs(b.SQ) < 0.001 && math.Abs(b.SQV) < 0.005 {
		b.SQ, b.SQV = 0, 0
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

func (b *PetBody) startHop(jumpV, vx float64) {
	b.CrouchJumpV = jumpV
	b.CrouchJumpVX = vx
	b.setMode(ModeCrouch)
}

func (b *PetBody) decideRoam(temperament string, minX, maxX float64) {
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
		b.WalkTargetX = target
		if temperament == "lively" && !working && roll < 0.25 {
			b.setMode(ModeRun)
		} else {
			b.setMode(ModeWalk)
		}
	} else if !working && roll < 0.88 {
		b.startHop(450, (rand.Float64()-0.5)*50)
	} else {
		b.DoPulse(PulseWave)
	}
}

func (b *PetBody) setMode(next PetBodyMode) {
	if b.Mode != next {
		b.Mode = next
		b.ModeT = 0
		if next != ModeIdle && next != ModeSit && next != ModeLand {
			b.PrevGazeSector = -1
			b.BlinkStartAt = -1
		}
	}
}

func (b *PetBody) IsHighFreqActive(now float64) bool {
	if b.Mode == ModeDrag || b.Mode == ModeAir || b.Mode == ModeWalk || b.Mode == ModeRun ||
		b.Mode == ModeCrouch || b.Mode == ModeLand || b.Mode == ModeDizzy || b.Mode == ModeDance {
		return true
	}
	if b.Pulse != PulseNone || len(b.Particles) > 0 || math.Abs(b.SQ) > 0.004 || math.Abs(b.SQV) > 0.01 {
		return true
	}
	if now < b.PettingUntil || b.PendingClickAt > 0 || b.BlinkStartAt >= 0 {
		return true
	}
	if isActiveWork(b.ExternalStatus) || b.Mode == ModeSleep {
		return true
	}
	return false
}

func (b *PetBody) CurrentPose(now float64, temperament string) PetPose {
	row, col, mirrored := b.selectCell(now, temperament)
	baseW, baseH := b.DisplaySize()

	calm := (b.Mode == ModeIdle || b.Mode == ModeSit || b.Mode == ModeSleep) && b.Pulse == PulseNone
	breath := 0.0
	if calm {
		breath = math.Sin(b.ElapsedT*2.4) * 0.012
	}
	sx := 1.0 + b.SQ*0.22 - breath*0.5
	sy := 1.0 - b.SQ*0.20 + breath

	drawW := maxInt(16, int(math.Round(baseW*sx)))
	drawH := maxInt(16, int(math.Round(baseH*sy)))

	const scruffRatio = 36.0 / 256.0
	var drawLeft, drawTop, spriteBottomY, centerX float64
	if b.Mode == ModeDrag {
		centerX = b.DragX
		drawLeft = b.DragX - float64(drawW)*0.5
		drawTop = b.DragY - float64(drawH)*scruffRatio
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

func (b *PetBody) selectCell(now float64, temperament string) (int, int, bool) {
	switch b.Atlas.Variant.Layout {
	case "single-image":
		return 0, 0, b.Facing < 0
	case "compact-4x3":
		return b.selectCompact4x3()
	default:
		return b.selectCodex8x11(now, temperament)
	}
}

func (b *PetBody) selectCompact4x3() (int, int, bool) {
	switch b.Mode {
	case ModeWalk, ModeRun:
		return 1, int(math.Floor(b.ElapsedT*8.0)) % 4, b.Facing < 0
	case ModeDrag:
		return 0, 3, b.DragVX < 0
	case ModeAir, ModeCrouch, ModeLand, ModeDance:
		return 0, 2, b.Facing < 0
	case ModeSleep:
		return 2, 2 + (int(math.Floor(b.ElapsedT*2.5)) % 2), false
	case ModeDizzy:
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

func (b *PetBody) selectCodex8x11(now float64, temperament string) (int, int, bool) {
	if b.Mode == ModeDrag {
		if b.Atlas.HasHoldCell {
			col := 5
			if math.Abs(b.DragVX) > 28 {
				if b.DragVX > 28 {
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
	if b.Mode == ModeCrouch {
		return 4, 0, false
	}
	if b.Mode == ModeAir {
		if b.VY < -130 {
			return 4, 1, false
		}
		if b.VY > 130 {
			return 4, 3, false
		}
		return 4, 2, false
	}
	if b.Mode == ModeLand {
		return 4, 4, false
	}
	if b.Mode == ModeDizzy || b.ExternalStatus == "ERROR" || b.Pulse == PulseShiver {
		t := b.ElapsedT
		if b.Mode == ModeDizzy {
			t = b.ModeT
		}
		return 5, pickTimedFrame(failMs, t), false
	}
	if b.Mode == ModeWalk || b.Mode == ModeRun {
		fps := 8.33
		if b.Mode == ModeRun {
			fps = 10.5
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
	if b.Mode == ModeDance || b.Pulse == PulseWave {
		t := b.ModeT
		if b.Pulse == PulseWave {
			t = b.PulseT
		}
		return 3, pickTimedFrame(waveMs, t), false
	}
	if b.Mode == ModeSleep || b.ExternalStatus == "WAITING" {
		return 6, pickTimedFrame(sleepMs, b.ModeT), false
	}
	if isActiveWork(b.ExternalStatus) && b.Mode == ModeIdle && b.Pulse == PulseNone {
		if b.ExternalStatus == "CODING" || b.ExternalStatus == "WORKING" {
			if int(b.StatusElapsed/4.0)%2 == 0 {
				return 7, pickTimedFrame(yarnMs, b.StatusElapsed), false
			}
			return 8, pickTimedFrame(reviewMs, b.StatusElapsed), false
		}
		return 8, pickTimedFrame(reviewMs, b.StatusElapsed), false
	}
	if now < b.PettingUntil && b.Mode != ModeSleep {
		return 3, pickTimedFrame(waveMs, now-b.LastPurrAt), false
	}

	// 16 方向平滑视线追踪（19° 迟滞，避免抖动）
	isCalm := (b.Mode == ModeIdle || b.Mode == ModeSit) && b.Pulse == PulseNone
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
				if diff <= 19.0 {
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
		for _, d := range idleBlinkMs {
			total += float64(d) / 1000.0
		}
		if be >= total {
			b.BlinkStartAt = -1
			b.BlinkNextAt = b.ElapsedT + 3.6 + rand.Float64()*1.4
			return 0, 0, false
		}
		return 0, pickTimedFrame(idleBlinkMs, be), false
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
	case "WORKING", "RUNNING", "BUSY":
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
