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
	"sync/atomic"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var nextSpriteAtlasID uint64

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
	FlightHop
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
	Kind                    PetParticleKind
	X, Y, VX, VY, Age, Life float64
	Size, Phase             float64
	R, G, B                 uint8
}

type SpriteAtlas struct {
	mu                                sync.Mutex
	AtlasID                           uint64
	Variant                           PetVariant
	Cols, Rows, CellW, CellH          int
	Asymmetric, HasHoldCell           bool
	HasHoldSwayLeft, HasHoldSwayRight bool
	HasGazeRows, HasYarnRow           bool
	HasFullJump                       bool
	sheet                             *image.NRGBA
	topYRatios                        []float64
	bottomYRatios                     []float64
	footYRatios                       []float64
	footLeftRatios                    []float64
	footRightRatios                   []float64
	restBottomYRatio                  float64
	cellNonEmpty                      []bool
	rowValidCols                      [][]int
	fallbackRow, fallbackCol          int
	frameCache                        map[uint64]*image.NRGBA
	gpuPremul                         []byte
	gpuW, gpuH, gpuCols, gpuRows      int
}

func NewSpriteAtlas(v PetVariant, raw []byte) *SpriteAtlas {
	var src *image.NRGBA
	if len(raw) > 0 {
		if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
			src = toNRGBA(img)
		}
	}
	if src == nil || v.Layout == "single-image" || (v.Cols == 1 && v.Rows == 1) {
		if src == nil {
			src = makeFallbackCatImage()
		}
		src = BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": src})
		v.Layout, v.Cols, v.Rows = "codex-v2-8x11", 8, 11
		v.FrameWidth, v.FrameHeight, v.WalkFrames = StandardCellW, StandardCellH, 1
	}
	if v.Layout == "" {
		v.Layout = "codex-v2-8x11"
	}
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	asym := v.Asymmetric || (v.Layout == "codex-v2-8x11" && v.WalkFrames == 0)
	a := &SpriteAtlas{
		AtlasID:    atomic.AddUint64(&nextSpriteAtlasID, 1),
		Variant:    v,
		Cols:       cols,
		Rows:       rows,
		Asymmetric: asym,
		sheet:      src,
		frameCache: make(map[uint64]*image.NRGBA, 48),
	}
	b := a.sheet.Bounds()
	a.CellW, a.CellH = maxInt(1, b.Dx()/a.Cols), maxInt(1, b.Dy()/a.Rows)
	totalCells := a.Rows * a.Cols
	a.topYRatios = make([]float64, totalCells)
	a.bottomYRatios = make([]float64, totalCells)
	a.footYRatios = make([]float64, totalCells)
	a.footLeftRatios = make([]float64, totalCells)
	a.footRightRatios = make([]float64, totalCells)
	a.cellNonEmpty = make([]bool, totalCells)
	a.rowValidCols = make([][]int, a.Rows)
	for i := 0; i < totalCells; i++ {
		a.topYRatios[i] = 0.14
		a.footYRatios[i] = 0.94
		a.footLeftRatios[i] = 0.28
		a.footRightRatios[i] = 0.72
	}
	a.restBottomYRatio = 0.94
	a.computeBounds()
	return a
}

func premultiplyNRGBAToRGBA(src *image.NRGBA) ([]byte, int, int) {
	if src == nil {
		return nil, 0, 0
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	dst := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		sRow, dRow := y*src.Stride, y*w*4
		for x := 0; x < w; x++ {
			si, di := sRow+x*4, dRow+x*4
			sa := uint32(src.Pix[si+3])
			if sa == 0 {
				continue
			}
			if sa == 255 {
				dst[di+0], dst[di+1], dst[di+2], dst[di+3] = src.Pix[si+0], src.Pix[si+1], src.Pix[si+2], 255
			} else {
				dst[di+0] = uint8((uint32(src.Pix[si+0])*sa + 127) / 255)
				dst[di+1] = uint8((uint32(src.Pix[si+1])*sa + 127) / 255)
				dst[di+2] = uint8((uint32(src.Pix[si+2])*sa + 127) / 255)
				dst[di+3] = uint8(sa)
			}
		}
	}
	return dst, w, h
}

func (a *SpriteAtlas) GPUPremulSheet() (rgba []byte, imgW, imgH, cols, rows, cellW, cellH int) {
	if a == nil || a.sheet == nil {
		return nil, 0, 0, 0, 0, 0, 0
	}
	a.mu.Lock()
	if len(a.gpuPremul) > 0 {
		rgba, imgW, imgH, cols, rows, cellW, cellH = a.gpuPremul, a.gpuW, a.gpuH, a.gpuCols, a.gpuRows, a.CellW, a.CellH
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	gCols, gRows := maxInt(1, a.Cols), maxInt(1, a.Rows)
	buf, w, h := premultiplyNRGBAToRGBA(a.sheet)

	a.mu.Lock()
	a.gpuPremul, a.gpuW, a.gpuH, a.gpuCols, a.gpuRows = buf, w, h, gCols, gRows
	a.mu.Unlock()
	return buf, w, h, gCols, gRows, a.CellW, a.CellH
}

func (a *SpriteAtlas) HitTestPoseOpaque(pose PetPose, px, py float64) bool {
	if a == nil || a.sheet == nil || pose.DrawW <= 0 || pose.DrawH <= 0 {
		return false
	}
	dw, dh := float64(pose.DrawW), float64(pose.DrawH)
	dx, dy := px-(pose.DrawLeft+dw*0.5), py-(pose.DrawTop+dh*0.5)
	if math.Abs(dx) > dw*0.75 || math.Abs(dy) > dh*0.75 {
		return false
	}
	if math.Abs(pose.TiltDeg) >= 0.1 {
		rad := -pose.TiltDeg * math.Pi / 180.0
		cosR, sinR := math.Cos(rad), math.Sin(rad)
		dx, dy = dx*cosR-dy*sinR, dx*sinR+dy*cosR
	}
	u, v := (dx+dw*0.5)/dw, (dy+dh*0.5)/dh
	if u < 0 || u >= 1.0 || v < 0 || v >= 1.0 {
		return false
	}
	if pose.Mirrored {
		u = 1.0 - u
	}
	row, col := clampInt(pose.Row, 0, a.Rows-1), clampInt(pose.Col, 0, a.Cols-1)
	b := a.sheet.Bounds()
	sx := b.Min.X + col*a.CellW + clampInt(int(u*float64(a.CellW)), 0, maxInt(0, a.CellW-1))
	sy := b.Min.Y + row*a.CellH + clampInt(int(v*float64(a.CellH)), 0, maxInt(0, a.CellH-1))
	if sx < b.Min.X || sx >= b.Max.X || sy < b.Min.Y || sy >= b.Max.Y {
		return false
	}
	off := (sy-b.Min.Y)*a.sheet.Stride + (sx-b.Min.X)*4
	return a.sheet.Pix[off+3] > 20
}

func makeFallbackCatImage() *image.NRGBA {
	w, h := 192, 208
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)*0.5, float64(h)*0.56
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := (float64(x)-cx)/52.0, (float64(y)-cy)/56.0
			if dx*dx+dy*dy <= 1.0 {
				img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
			}
			if y >= 32 && y <= 84 {
				if x >= 44 && x <= 78 && (y-32) >= (x-44) {
					img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
				}
				if x >= 114 && x <= 148 && (y-32) >= (148-x) {
					img.SetNRGBA(x, y, color.NRGBA{32, 32, 38, 255})
				}
			}
			ex1, ex2, ey := float64(x)-74.0, float64(x)-118.0, float64(y)-108.0
			if ex1*ex1+ey*ey <= 70.0 || ex2*ex2+ey*ey <= 70.0 {
				img.SetNRGBA(x, y, color.NRGBA{242, 184, 75, 255})
			}
		}
	}
	return img
}

func quantileIndexFromHist(hist []int, total int, p float64) int {
	if len(hist) == 0 || total <= 0 {
		return 0
	}
	target := clampInt(int(math.Ceil(float64(total)*p)), 1, total)
	acc := 0
	for i, c := range hist {
		acc += c
		if acc >= target {
			return i
		}
	}
	return len(hist) - 1
}

func (a *SpriteAtlas) cellsHaveVisualDiff(r1, c1, r2, c2 int) bool {
	if a.sheet == nil || r1 < 0 || r1 >= a.Rows || r2 < 0 || r2 >= a.Rows || c1 < 0 || c1 >= a.Cols || c2 < 0 || c2 >= a.Cols {
		return false
	}
	b := a.sheet.Bounds()
	cw, ch := minInt(a.CellW, b.Dx()-maxInt(c1, c2)*a.CellW), minInt(a.CellH, b.Dy()-maxInt(r1, r2)*a.CellH)
	if cw <= 2 || ch <= 2 {
		return false
	}
	diffCnt, samples := 0, 0
	for y := 0; y < ch; y += 2 {
		row1 := (b.Min.Y + r1*a.CellH + y) * a.sheet.Stride
		row2 := (b.Min.Y + r2*a.CellH + y) * a.sheet.Stride
		for x := 0; x < cw; x += 2 {
			p1 := row1 + (b.Min.X+c1*a.CellW+x)*4
			p2 := row2 + (b.Min.X+c2*a.CellW+x)*4
			a1, a2 := int(a.sheet.Pix[p1+3]), int(a.sheet.Pix[p2+3])
			if a1 < 16 && a2 < 16 {
				continue
			}
			samples++
			d := absInt(int(a.sheet.Pix[p1])-int(a.sheet.Pix[p2])) +
				absInt(int(a.sheet.Pix[p1+1])-int(a.sheet.Pix[p2+1])) +
				absInt(int(a.sheet.Pix[p1+2])-int(a.sheet.Pix[p2+2])) +
				absInt(a1-a2)
			if d > 32 {
				diffCnt++
			}
		}
	}
	return samples > 0 && diffCnt > maxInt(10, samples/45)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (a *SpriteAtlas) computeBounds() {
	if a.sheet == nil {
		return
	}
	b := a.sheet.Bounds()
	w, h := b.Dx(), b.Dy()
	rawBottom := make([]float64, a.Rows*a.Cols)
	for i := range rawBottom {
		rawBottom[i] = -1
	}

	maxCellPixels := maxInt(1, a.CellW*a.CellH)
	hPass := make([]bool, maxCellPixels)
	coreMask := make([]bool, maxCellPixels)
	rowHist := make([]int, maxInt(1, a.CellH))
	colHist := make([]int, maxInt(1, a.CellW))

	for r := 0; r < a.Rows; r++ {
		y0, y1 := r*a.CellH, minInt(h, (r+1)*a.CellH)
		cellH := y1 - y0
		if cellH <= 0 {
			continue
		}
		for c := 0; c < a.Cols; c++ {
			x0, x1 := c*a.CellW, minInt(w, (c+1)*a.CellW)
			cellW := x1 - x0
			if cellW <= 0 {
				continue
			}

			firstY, maxLocalY, opaque := -1, -1, 0
			er := maxInt(2, minInt(cellW, cellH)/32)
			winLen := 2*er + 1
			clear(hPass[:cellW*cellH])
			clear(coreMask[:cellW*cellH])

			for ly := 0; ly < cellH; ly++ {
				rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
				run := 0
				for lx := 0; lx < cellW; lx++ {
					alpha := a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3]
					if alpha > 20 {
						opaque++
						if firstY < 0 {
							firstY = y0 + ly
						}
					}
					if alpha > 24 {
						maxLocalY = ly
					}
					if alpha >= 128 {
						run++
					} else {
						run = 0
					}
					if lx >= er && run >= winLen {
						hPass[ly*cellW+(lx-er)] = true
					}
				}
			}

			coreCnt := 0
			for lx := 0; lx < cellW; lx++ {
				run := 0
				for ly := 0; ly < cellH; ly++ {
					if hPass[ly*cellW+lx] {
						run++
					} else {
						run = 0
					}
					if ly >= er && run >= winLen {
						coreMask[(ly-er)*cellW+lx] = true
						coreCnt++
					}
				}
			}

			idx := r*a.Cols + c
			if opaque >= 20 {
				a.cellNonEmpty[idx] = true
				a.rowValidCols[r] = append(a.rowValidCols[r], c)
			}
			if firstY >= 0 {
				a.topYRatios[idx] = float64(firstY-y0) / float64(cellH)
			}
			if maxLocalY >= 0 && a.CellH > 0 {
				rawBottom[idx] = float64(maxLocalY+1) / float64(a.CellH)
			}

			// 去尾巴核心掩码测量（若核心为空则回退整格非透明像素）
			useCore := coreCnt >= 8
			clear(rowHist[:cellH])
			activeTotal := 0
			if useCore {
				for ly := 0; ly < cellH; ly++ {
					base := ly * cellW
					for lx := 0; lx < cellW; lx++ {
						if coreMask[base+lx] {
							rowHist[ly]++
							activeTotal++
						}
					}
				}
			} else if opaque > 0 {
				for ly := 0; ly < cellH; ly++ {
					rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
					for lx := 0; lx < cellW; lx++ {
						if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 20 {
							rowHist[ly]++
							activeTotal++
						}
					}
				}
			}

			if activeTotal > 0 {
				yTop := quantileIndexFromHist(rowHist[:cellH], activeTotal, 0.02)
				y98 := quantileIndexFromHist(rowHist[:cellH], activeTotal, 0.98)
				coreSpan := maxInt(1, y98-yTop+1)
				bandH := maxInt(2, int(math.Ceil(float64(coreSpan)*0.15)))
				bandStart := maxInt(0, y98+1-bandH)

				clear(colHist[:cellW])
				bandTotal := 0
				accumulateBand := func(yLo, yHi int) {
					for ly := yLo; ly <= yHi && ly < cellH; ly++ {
						if useCore {
							base := ly * cellW
							for lx := 0; lx < cellW; lx++ {
								if coreMask[base+lx] {
									colHist[lx]++
									bandTotal++
								}
							}
						} else {
							rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
							for lx := 0; lx < cellW; lx++ {
								if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 20 {
									colHist[lx]++
									bandTotal++
								}
							}
						}
					}
				}
				accumulateBand(bandStart, y98)
				if bandTotal < 4 {
					clear(colHist[:cellW])
					bandTotal = 0
					accumulateBand(0, cellH-1)
				}
				pawBottomY := y98
				if bandTotal > 0 {
					x05 := quantileIndexFromHist(colHist[:cellW], bandTotal, 0.05)
					x95 := quantileIndexFromHist(colHist[:cellW], bandTotal, 0.95)
					fl := clampFloat(float64(x05)/float64(cellW), 0.02, 0.90)
					fr := clampFloat(float64(x95+1)/float64(cellW), fl+0.06, 0.98)
					a.footLeftRatios[idx] = fl
					a.footRightRatios[idx] = fr

					xLo, xHi := clampInt(x05, 0, cellW-1), clampInt(maxInt(x05, x95), 0, cellW-1)
					for ly := cellH - 1; ly >= 0; ly-- {
						rowOff := (b.Min.Y + y0 + ly) * a.sheet.Stride
						found := false
						for lx := xLo; lx <= xHi; lx++ {
							if a.sheet.Pix[rowOff+(b.Min.X+x0+lx)*4+3] > 32 {
								pawBottomY, found = ly, true
								break
							}
						}
						if found {
							break
						}
					}
				}
				if a.CellH > 0 {
					a.footYRatios[idx] = clampFloat(float64(pawBottomY+1)/float64(a.CellH), 0.50, 1.00)
				}
			}

			if r == 4 && opaque >= 24 {
				if c == 5 {
					a.HasHoldCell = true
				} else if c == 6 {
					a.HasHoldSwayLeft = true
				} else if c == 7 {
					a.HasHoldSwayRight = true
				}
			}
		}
	}
	rest := 0.94
	if len(rawBottom) > 0 && rawBottom[0] > 0 {
		rest = clampFloat(rawBottom[0], 0.72, 1.00)
	}
	a.restBottomYRatio = rest
	foundFallback := false
	if a.IsCellNonEmpty(0, 0) {
		a.fallbackRow, a.fallbackCol, foundFallback = 0, 0, true
	} else {
		for r := 0; r < a.Rows && !foundFallback; r++ {
			if len(a.rowValidCols[r]) > 0 {
				a.fallbackRow, a.fallbackCol, foundFallback = r, a.rowValidCols[r][0], true
			}
		}
	}
	for i, v := range rawBottom {
		if v > 0 {
			a.bottomYRatios[i] = clampFloat(v, 0.72, 1.00)
		} else {
			a.bottomYRatios[i] = rest
		}
	}

	if a.Rows >= 11 {
		if a.Variant.GazeDirs >= 4 {
			a.HasGazeRows = true
		} else if a.Variant.GazeDirs == 0 {
			a.HasGazeRows = a.cellsHaveVisualDiff(9, 0, 9, 4) ||
				a.cellsHaveVisualDiff(9, 0, 10, 0) ||
				a.cellsHaveVisualDiff(9, 4, 10, 4)
		}
	}
	if a.Rows >= 8 {
		if a.Variant.YarnFrames > 0 {
			a.HasYarnRow = true
		} else if a.Variant.WalkFrames == 0 {
			a.HasYarnRow = a.cellsHaveVisualDiff(7, 0, 0, 0)
		}
	}
	if a.Rows >= 5 && a.Variant.JumpFrames >= 2 {
		a.HasFullJump = true
	}
}

func (a *SpriteAtlas) AspectRatio() float64 {
	if a.CellH <= 0 {
		return 192.0 / 208.0
	}
	return clampFloat(float64(a.CellW)/float64(a.CellH), 0.45, 1.85)
}

func (a *SpriteAtlas) IsCellNonEmpty(row, col int) bool {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || row < 0 || row >= a.Rows || col < 0 || col >= a.Cols {
		return false
	}
	idx := row*a.Cols + col
	return idx >= 0 && idx < len(a.cellNonEmpty) && a.cellNonEmpty[idx]
}

// ResolveNonEmptyCell 保证任意渲染帧永不落到空白透明格：若目标格为空，优先回退到同行前一非空帧，其次同行后续非空帧，整行全空则回退全局首帧。
func (a *SpriteAtlas) ResolveNonEmptyCell(row, col int) (int, int) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return maxInt(0, row), maxInt(0, col)
	}
	r := clampInt(row, 0, a.Rows-1)
	c := clampInt(col, 0, a.Cols-1)
	if a.IsCellNonEmpty(r, c) {
		return r, c
	}
	for prev := c - 1; prev >= 0; prev-- {
		if a.IsCellNonEmpty(r, prev) {
			return r, prev
		}
	}
	for next := c + 1; next < a.Cols; next++ {
		if a.IsCellNonEmpty(r, next) {
			return r, next
		}
	}
	if a.IsCellNonEmpty(a.fallbackRow, a.fallbackCol) {
		return a.fallbackRow, a.fallbackCol
	}
	return r, c
}

// PickTimedCol 按当前行真实非空列过滤节奏表，自动跳过空白帧无缝循环，彻底消除稀疏老猫包闪烁。
func (a *SpriteAtlas) PickTimedCol(row int, durationsMs []int, tSec float64, clamped bool) int {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || len(durationsMs) == 0 {
		if clamped {
			return pickClampedTimedFrame(durationsMs, tSec)
		}
		return pickTimedFrame(durationsMs, tSec)
	}
	r := clampInt(row, 0, a.Rows-1)
	validCols := make([]int, 0, len(durationsMs))
	validMs := make([]int, 0, len(durationsMs))
	for i, d := range durationsMs {
		if i < a.Cols && a.IsCellNonEmpty(r, i) && d > 0 {
			validCols = append(validCols, i)
			validMs = append(validMs, d)
		}
	}
	if len(validCols) == 0 {
		if clamped {
			return pickClampedTimedFrame(durationsMs, tSec)
		}
		return pickTimedFrame(durationsMs, tSec)
	}
	if len(validCols) == 1 {
		return validCols[0]
	}
	idx := 0
	if clamped {
		idx = pickClampedTimedFrame(validMs, tSec)
	} else {
		idx = pickTimedFrame(validMs, tSec)
	}
	return validCols[clampInt(idx, 0, len(validCols)-1)]
}

func (a *SpriteAtlas) TimedRowTotalSec(row int, durationsMs []int) float64 {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || len(durationsMs) == 0 {
		total := 0
		for _, d := range durationsMs {
			total += d
		}
		return float64(total) / 1000.0
	}
	r := clampInt(row, 0, a.Rows-1)
	total := 0
	for i, d := range durationsMs {
		if i < a.Cols && a.IsCellNonEmpty(r, i) && d > 0 {
			total += d
		}
	}
	if total <= 0 {
		for _, d := range durationsMs {
			total += d
		}
	}
	return float64(total) / 1000.0
}

func (a *SpriteAtlas) PickLoopCol(row, stepIdx int) int {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0
	}
	r := clampInt(row, 0, a.Rows-1)
	cols := a.rowValidCols[r]
	if len(cols) == 0 {
		return 0
	}
	if stepIdx < 0 {
		stepIdx = -stepIdx
	}
	return cols[stepIdx%len(cols)]
}

func (a *SpriteAtlas) TopYRatio(row, col int) float64 {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0.14
	}
	if idx := clampInt(row, 0, a.Rows-1)*a.Cols + clampInt(col, 0, a.Cols-1); idx >= 0 && idx < len(a.topYRatios) {
		return a.topYRatios[idx]
	}
	return 0.14
}

func (a *SpriteAtlas) RawBottomRatio(row, col int) float64 {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0.94
	}
	if idx := clampInt(row, 0, a.Rows-1)*a.Cols + clampInt(col, 0, a.Cols-1); idx >= 0 && idx < len(a.bottomYRatios) && a.bottomYRatios[idx] > 0 {
		return a.bottomYRatios[idx]
	}
	return 0.94
}

func (a *SpriteAtlas) FootContactMetrics(row, col int, mirrored bool) (footY, footL, footR float64) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0.94, 0.28, 0.72
	}
	r, c := clampInt(row, 0, a.Rows-1), clampInt(col, 0, a.Cols-1)
	idx := r*a.Cols + c
	if idx < 0 || idx >= len(a.footYRatios) {
		return 0.94, 0.28, 0.72
	}
	fy, fl, fr := a.footYRatios[idx], a.footLeftRatios[idx], a.footRightRatios[idx]
	if mirrored {
		fl, fr = 1.0-fr, 1.0-fl
	}
	return fy, fl, fr
}

func (a *SpriteAtlas) FootBottomRatio(row, col int) float64 {
	if a == nil {
		return 1.0
	}
	if row == 4 && (col == 1 || col == 2 || col == 3 || col == 5 || col == 6 || col == 7) {
		return 1.0
	}
	base := a.restBottomYRatio
	if base <= 0 {
		base = 0.94
	}
	base = clampFloat(base, 0.72, 1.00)
	if a.Rows <= 0 || a.Cols <= 0 {
		return base
	}
	r := clampInt(row, 0, a.Rows-1)
	if r == 0 || r == 1 || r == 2 || r == 3 || r == 9 || r == 10 {
		return base
	}
	if rowIdx := r * a.Cols; rowIdx >= 0 && rowIdx < len(a.bottomYRatios) {
		if rowBase := a.bottomYRatios[rowIdx]; rowBase > base+0.025 {
			return clampFloat((base+rowBase)*0.5, 0.72, 1.00)
		}
	}
	return base
}

func (a *SpriteAtlas) ScaledFrame(row, col int, mirrored bool, dstW, dstH int, tiltDeg float64) *image.NRGBA {
	if a.sheet == nil || dstW < 2 || dstH < 2 {
		return nil
	}
	row, col = a.ResolveNonEmptyCell(row, col)
	qTilt := int(math.Round(clampFloat(tiltDeg, -24, 24)*2.0)) + 64
	var mirBit uint64
	if mirrored {
		mirBit = 1
	}
	key := (uint64(row) << 46) | (uint64(col) << 39) | (uint64(qTilt) << 32) | (mirBit << 30) | (uint64(dstW) << 15) | uint64(dstH)

	a.mu.Lock()
	if cached, ok := a.frameCache[key]; ok {
		a.mu.Unlock()
		return cached
	}
	a.mu.Unlock()

	srcRect := image.Rect(col*a.CellW, row*a.CellH, (col+1)*a.CellW, (row+1)*a.CellH)
	base := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.BiLinear.Scale(base, base.Bounds(), a.sheet, srcRect, xdraw.Over, nil)
	if mirrored {
		flipHorizontalNRGBA(base)
	}
	out := base
	if ang := float64(qTilt-64) * 0.5; math.Abs(ang) >= 0.4 {
		out = rotateNRGBAAroundAnchor(base, ang)
	}

	a.mu.Lock()
	if len(a.frameCache) > 128 {
		a.frameCache = make(map[uint64]*image.NRGBA, 64)
	}
	a.frameCache[key] = out
	a.mu.Unlock()
	return out
}

func applyProceduralBlinkHint(im *image.NRGBA) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	y0, y1 := int(float64(h)*0.30), int(float64(h)*0.44)
	if y1 <= y0+2 {
		return
	}
	src := image.NewNRGBA(im.Bounds())
	copy(src.Pix, im.Pix)
	mid := float64(y0+y1) * 0.5
	for y := y0; y < y1; y++ {
		sy := clampInt(int(math.Round(mid+(float64(y)-mid)*0.72)), 0, h-1)
		copy(im.Pix[y*im.Stride:y*im.Stride+w*4], src.Pix[sy*src.Stride:sy*src.Stride+w*4])
	}
}

func rotateNRGBAAroundAnchor(src *image.NRGBA, deg float64) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)*0.5, float64(h)*0.78
	rad := -deg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			u, v := dx*cosR-dy*sinR+cx, dx*sinR+dy*cosR+cy
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 {
				continue
			}
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*src.Stride + iu*4
			p10, p01, p11 := p00+4, p00+src.Stride, p00+src.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a := w00*float64(src.Pix[p00+3]) + w10*float64(src.Pix[p10+3]) + w01*float64(src.Pix[p01+3]) + w11*float64(src.Pix[p11+3])
			if a < 1.0 {
				continue
			}
			di := y*dst.Stride + x*4
			for k := 0; k < 3; k++ {
				num := w00*float64(src.Pix[p00+k])*float64(src.Pix[p00+3]) + w10*float64(src.Pix[p10+k])*float64(src.Pix[p10+3]) +
					w01*float64(src.Pix[p01+k])*float64(src.Pix[p01+3]) + w11*float64(src.Pix[p11+k])*float64(src.Pix[p11+3])
				dst.Pix[di+k] = uint8(clampFloat(math.Round(num/a), 0, 255))
			}
			dst.Pix[di+3] = uint8(clampFloat(math.Round(a), 0, 255))
		}
	}
	return dst
}

func flipHorizontalNRGBA(img *image.NRGBA) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for y := 0; y < h; y++ {
		row := y * img.Stride
		for x := 0; x < w/2; x++ {
			l, r := row+x*4, row+(w-1-x)*4
			for k := 0; k < 4; k++ {
				img.Pix[l+k], img.Pix[r+k] = img.Pix[r+k], img.Pix[l+k]
			}
		}
	}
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
)

var (
	blinkFrameMs = []int{300, 95, 105, 125, 130, 310}
	// 柔和连贯 4 拍招手节奏（8 列 1120ms）：端坐起手 (3,0) -> 轻抬停留微呼吸 (3,1..4) -> 笑眼轻眨 (3,5) -> 余韵轻招 (3,6) -> 柔和落回端坐 (3,7)
	pawWaveFrameMs = []int{110, 150, 160, 140, 140, 130, 150, 140}
	dazedFrameMs   = []int{200, 160, 160, 165, 165, 165, 165, 340}
	napFrameMs     = []int{280, 240, 230, 230, 240, 440}
	// 均匀流畅、略带弹性停顿的 4 拍闭环玩毛线节奏：240ms -> 220ms -> 230ms -> 260ms（每拍 220–260ms，适配 [0,0,1,1,2,2,3,3] 8 列平滑过渡）
	yarnPlayFrameMs = []int{120, 120, 110, 110, 115, 115, 130, 130}
	focusFrameMs    = []int{420, 200, 205, 225, 205, 490}
	calmLookDirs    = []int{1, 2, 3, 4, 12, 13, 14, 15}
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
	segmentSpan := 6.0 + unitSample64(actorSeed, 1)*1.6
	timeline := math.Max(0.0, elapsed) + unitSample64(actorSeed, 2)*segmentSpan
	segIdx := int(math.Floor(timeline / segmentSpan))
	segOffset := timeline - float64(segIdx)*segmentSpan
	table := workActivityProfile(status, temperament)

	rawPick := func(seg int) workActivityKind {
		idx := uint64(0)
		if seg > 0 {
			idx = uint64(seg)
		}
		return chooseWorkWeighted(table, unitSample64(actorSeed^0xc6a4a7935bd1e995, idx+17))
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
			chosen = settleWorkFromPlay(table, unitSample64(actorSeed^0x5851f42d4c957f2d, uint64(maxInt(0, segIdx))+101))
		}
	}
	localElapsed := segOffset
	if chosen == workPlay && segOffset >= maxPlayBurstSec {
		chosen = settleWorkFromPlay(table, unitSample64(actorSeed^0x2545f4914f6cdd1d, uint64(maxInt(0, segIdx))+257))
		localElapsed = segOffset - maxPlayBurstSec
	}
	var halfIdx uint64
	if localElapsed >= segmentSpan*0.5 {
		halfIdx = 1
	}
	rawDir := splitMix64(actorSeed^0x9e6c63d0676a9a99, uint64(maxInt(0, segIdx))*2+halfIdx+513)
	return plannedWorkActivity{kind: chosen, localElapsed: localElapsed, glanceSector: calmLookDirs[int(rawDir%uint64(len(calmLookDirs)))]}
}

func workActivityProfile(status, temperament string) []workWeightEntry {
	if temperament == "quiet" {
		if status == "READING" {
			return []workWeightEntry{{workFocus, 62}, {workCalm, 27}, {workGlance, 11}}
		}
		if status == "CODING" {
			return []workWeightEntry{{workFocus, 54}, {workCalm, 34}, {workGlance, 12}}
		}
		return []workWeightEntry{{workCalm, 45}, {workFocus, 41}, {workGlance, 14}}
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
	if focusW+calmW <= 0 || u*float64(focusW+calmW) >= float64(focusW) {
		return workCalm
	}
	return workFocus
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

type CatActor struct {
	ActorID                                  string
	ActorSeed                                uint64
	Atlas                                    *SpriteAtlas
	Scale, WorkLeft, WorkTop, WorkRight      float64
	WorkBottom, FloorY, X, Y, VX, VY, Facing float64

	PerchAllowed, OnWindowPerch bool
	ActiveTopBar                ActiveWindowTopBar

	Pressing                                   bool
	PressStartAt, PressX, PressY, HoldX, HoldY float64
	HoldTargetX, HoldTargetY, HoldVX, HoldVY   float64
	HoldSmoothVX                               float64
	SwayAngle, SwayVel                         float64
	holdSamples                                []holdSample

	State                           CatMotionState
	StateElapsed                    float64
	Flight                          FlightOrigin
	Gesture                         MicroGesture
	GestureElapsed, GestureDuration float64
	ExternalStatus                  string
	StatusElapsed, ElapsedT         float64

	RelaxElapsed                     float64
	LastInteractAt, LastNearCursorAt float64
	IdlePlayStartAt                  float64
	IdlePlayUntil, IdleTiltUntil     float64
	NextMicroEventAt                 float64

	Squash, SquashVel, SmoothedHeadY float64
	HasInitHeadY                     bool

	CursorX, CursorY, CursorUpdatedAt float64
	PrevGazeSector                    int
	BlinkNextAt, BlinkStartAt         float64

	LastHoverX, LastHoverY                float64
	HasLastHover                          bool
	PetStrokePx, LastPurrAt, PettingUntil float64

	DestinationX, NextDecisionAt float64
	CoilLaunchVy, CoilLaunchVx   float64
	NextSleepZAt, NextDustAt     float64

	Particles      []PetParticle
	PendingClickAt float64
	ClickCount     int

	dirtyFlag     bool
	lastPoseSig   uint64
	settledFrames int
}

func NewCatActor(actorID string, atlas *SpriteAtlas, workL, workT, workR, workB, scale, startX float64, skyDrop bool) *CatActor {
	floorY := workB - 2.0
	b := &CatActor{
		ActorID: actorID, ActorSeed: fnv1a64(actorID), Atlas: atlas, Scale: scale,
		WorkLeft: workL, WorkTop: workT, WorkRight: workR, WorkBottom: workB, FloorY: floorY,
		X: startX, Facing: -1, PerchAllowed: true, ExternalStatus: "IDLE",
		PrevGazeSector: -1, BlinkStartAt: -1, BlinkNextAt: 3.2 + rand.Float64()*1.8,
		NextDecisionAt: 14.0 + rand.Float64()*16.0, NextSleepZAt: 0.8, NextDustAt: 0.12,
		NextMicroEventAt: 45.0 + rand.Float64()*75.0,
		IdlePlayUntil:    -1, IdleTiltUntil: -1,
		LastInteractAt: -999, LastNearCursorAt: -999,
		CursorUpdatedAt: -999, LastPurrAt: -99, PettingUntil: -99, dirtyFlag: true,
	}
	if skyDrop {
		b.Y, b.VY, b.State, b.Flight = math.Max(workT+90, floorY-320), 120, StateAirborne, FlightDrop
	} else {
		b.Y, b.State = floorY, StateResting
	}
	return b
}

func (b *CatActor) MarkDirty()            { b.dirtyFlag, b.settledFrames = true, 0 }
func (b *CatActor) IsVisuallyDirty() bool { return b.dirtyFlag }
func (b *CatActor) ActiveFloorY() float64 {
	if b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid {
		return b.ActiveTopBar.TopY
	}
	return b.FloorY
}

func (b *CatActor) SetActiveWindowTopBar(bar ActiveWindowTopBar, allowed bool) {
	b.PerchAllowed, b.ActiveTopBar = allowed, bar
	if !allowed || !bar.Valid {
		if b.OnWindowPerch {
			b.OnWindowPerch = false
			if b.State != StateHeld && b.State != StateAirborne {
				b.transition(StateAirborne)
				b.Flight = FlightDrop
			}
			b.MarkDirty()
		}
		return
	}
	w, _ := b.DisplaySize()
	if b.OnWindowPerch {
		minX, maxX := bar.Left+w*0.35, bar.Right-w*0.35
		if maxX < minX || b.X < bar.Left-w*0.2 || b.X > bar.Right+w*0.2 {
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
}

func (b *CatActor) SetWorkArea(l, t, r, bot float64) {
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom, b.FloorY = l, t, r, bot, bot-2.0
	floor := b.ActiveFloorY()
	if b.State != StateAirborne && b.State != StateHeld {
		b.Y = floor
	} else if b.State == StateAirborne {
		b.Y = clampFloat(b.Y, t+24, b.FloorY)
	}
	w, _ := b.DisplaySize()
	minX := l + w*0.5 + 14
	maxX := math.Max(minX, r-w*0.5-14)
	b.X = clampFloat(b.X, minX, maxX)
	if b.State == StateStrolling || b.State == StateSprinting {
		b.DestinationX = clampFloat(b.DestinationX, minX, maxX)
	}
	b.MarkDirty()
}

func (b *CatActor) UpdateDragWorkArea(l, t, r, bot float64) {
	b.WorkLeft, b.WorkTop, b.WorkRight, b.WorkBottom, b.FloorY = l, t, r, bot, bot-2.0
	b.MarkDirty()
}

func (b *CatActor) DisplaySize() (float64, float64) {
	h := math.Max(44.0, 132.0*b.Scale)
	return h * b.Atlas.AspectRatio(), h
}

func (b *CatActor) BoundsRect() (left, top, right, bottom float64) {
	w, h := b.DisplaySize()
	if b.State == StateHeld {
		topY := b.HoldY - h*holdAnchorTopRatio
		return b.HoldX - w*0.5, topY, b.HoldX + w*0.5, topY + h
	}
	seatRatio := 1.0
	perchTuck, floorTuck := 0.0, 0.0
	if b.Atlas != nil && b.State != StateAirborne {
		footYCore, _, _ := b.Atlas.FootContactMetrics(0, 0, b.Facing < 0)
		if b.OnWindowPerch {
			perchTuck = 2.5
			seatRatio = clampFloat(footYCore, 0.72, 1.0)
		} else {
			floorTuck = 0.0
			rawBottom := b.Atlas.RawBottomRatio(0, 0)
			seatRatio = clampFloat(math.Max(footYCore, rawBottom-0.012), 0.72, 1.0)
		}
	}
	drawTop := b.Y - h*seatRatio + perchTuck + floorTuck
	return b.X - w*0.5, drawTop - 3.0, b.X + w*0.5, math.Max(b.Y+perchTuck+floorTuck+2.0, drawTop+h*seatRatio)
}

func (b *CatActor) HitTest(px, py float64) bool {
	l, t, r, bot := b.BoundsRect()
	return px >= l && px <= r && py >= t && py <= bot
}

func (b *CatActor) ResetToBottomRight() {
	w, _ := b.DisplaySize()
	b.OnWindowPerch = false
	b.X = clampFloat(b.WorkRight-w*0.5-64, b.WorkLeft+w*0.5+20, b.WorkRight-w*0.5-20)
	b.Y, b.VX, b.VY, b.Facing, b.Pressing = b.FloorY, 0, 0, -1, false
	b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = 0, -1, -1
	b.transition(StateResting)
	b.SquashVel += 0.55
	b.TriggerGesture(GesturePawWave)
	b.MarkDirty()
}

func (b *CatActor) SetExternalStatus(raw string) {
	norm := normalizeStatus(raw)
	if norm != b.ExternalStatus {
		b.ExternalStatus, b.StatusElapsed = norm, 0
		if isActiveWork(norm) {
			b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = 0, -1, -1
		}
		b.MarkDirty()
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
	b.Gesture, b.GestureElapsed = kind, 0
	switch kind {
	case GesturePawWave:
		b.GestureDuration = b.Atlas.TimedRowTotalSec(3, pawWaveFrameMs)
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
	b.MarkDirty()
}

func (b *CatActor) SpawnParticles(kind PetParticleKind, count int) {
	w, h := b.DisplaySize()
	cx, cy := b.X, b.Y-h*0.72
	if b.State == StateHeld {
		cx, cy = b.HoldX, b.HoldY
	}
	floor := b.ActiveFloorY()
	for i := 0; i < count; i++ {
		if len(b.Particles) >= 28 {
			b.Particles = b.Particles[1:]
		}
		p := PetParticle{Kind: kind, Phase: rand.Float64() * 6.28}
		switch kind {
		case ParticleHeart:
			p.X, p.Y, p.VX, p.VY = cx+(rand.Float64()-0.5)*w*0.65, cy-rand.Float64()*12, (rand.Float64()-0.5)*28, -(38 + rand.Float64()*26)
			p.Life, p.Size, p.R, p.G, p.B = 1.15+rand.Float64()*0.4, 9+rand.Float64()*4, 244, 102, 134
		case ParticleDust:
			p.X, p.Y, p.VX, p.VY = b.X+(rand.Float64()-0.5)*w*0.55, floor-4-rand.Float64()*4, (rand.Float64()-0.5)*65, -(14 + rand.Float64()*24)
			p.Life, p.Size, p.R, p.G, p.B = 0.55+rand.Float64()*0.25, 5+rand.Float64()*4, 215, 212, 204
		case ParticleZ:
			p.X, p.Y, p.VX, p.VY = cx+w*0.18+(rand.Float64()-0.5)*10, b.Y-h*0.82, 10+rand.Float64()*10, -(22 + rand.Float64()*12)
			p.Life, p.Size, p.R, p.G, p.B = 1.65, 10+rand.Float64()*3, 186, 216, 255
		case ParticleStar:
			p.X, p.Y, p.VX, p.VY = cx+(rand.Float64()-0.5)*w*0.6, b.Y-h*0.86, (rand.Float64()-0.5)*40, -(24 + rand.Float64()*18)
			p.Life, p.Size, p.R, p.G, p.B = 1.1, 8, 250, 204, 21
		}
		b.Particles = append(b.Particles, p)
	}
	b.MarkDirty()
}

func (b *CatActor) UpdateCursor(px, py, now float64) {
	moved := math.Hypot(px-b.CursorX, py-b.CursorY) > 2.0
	b.CursorX, b.CursorY = px, py
	if moved {
		b.CursorUpdatedAt = now
		if b.Atlas != nil && b.Atlas.HasGazeRows {
			b.MarkDirty()
		}
		_, h := b.DisplaySize()
		nearDist := math.Hypot(px-b.X, py-(b.Y-h*0.5))
		if nearDist <= 185.0 {
			b.LastNearCursorAt = now
			b.LastInteractAt = now
			if b.State == StateNapping && b.ExternalStatus == "IDLE" {
				// 从 >240s 日常熟睡中因鼠标靠近温和醒来进入趴卧陪伴态
				b.transition(StateResting)
				b.RelaxElapsed = 105.0
				b.MarkDirty()
			} else if b.OnWindowPerch || b.RelaxElapsed >= 90.0 {
				b.MarkDirty()
			}
		}
	}
	if b.State == StateHeld || b.State == StateAirborne {
		b.HasLastHover = false
		return
	}
	if b.HitTest(px, py) {
		if b.HasLastHover {
			if dist := math.Hypot(px-b.LastHoverX, py-b.LastHoverY); dist > 1.5 && dist < 80 {
				b.PetStrokePx += dist
				if b.PetStrokePx >= 76 && (now-b.LastPurrAt) >= 0.75 {
					b.PetStrokePx, b.LastPurrAt, b.PettingUntil = 0, now, now+b.Atlas.TimedRowTotalSec(3, pawWaveFrameMs)
					b.LastInteractAt, b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = now, 0, -1, -1
					if b.State == StateNapping && b.ExternalStatus == "IDLE" {
						b.transition(StateResting)
					}
					b.SquashVel += 0.45
					b.SpawnParticles(ParticleHeart, 2)
				}
			}
		}
		b.LastHoverX, b.LastHoverY, b.HasLastHover = px, py, true
	} else {
		b.HasLastHover = false
		b.PetStrokePx *= 0.85
	}
}

func (b *CatActor) PointerDown(px, py, now float64) {
	b.Pressing, b.PressStartAt, b.PressX, b.PressY = true, now, px, py
	b.LastInteractAt, b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = now, 0, -1, -1
	b.holdSamples = append(b.holdSamples[:0], holdSample{t: now, x: px, y: py})
	if b.State == StateAirborne {
		b.engageHold(px, py)
	}
	b.MarkDirty()
}

func (b *CatActor) PointerMove(px, py, now float64) {
	if !b.Pressing {
		b.UpdateCursor(px, py, now)
		return
	}
	b.LastInteractAt, b.RelaxElapsed = now, 0
	if b.State != StateHeld {
		if math.Hypot(px-b.PressX, py-b.PressY) < 4.0 {
			return
		}
		b.engageHold(px, py)
	}
	b.HoldTargetX, b.HoldTargetY = px, py
	b.holdSamples = append(b.holdSamples, holdSample{t: now, x: px, y: py})
	for len(b.holdSamples) > 2 && b.holdSamples[0].t < now-0.14 {
		b.holdSamples = b.holdSamples[1:]
	}
	const microAlpha = 0.62
	b.HoldX += (b.HoldTargetX - b.HoldX) * microAlpha
	b.HoldY += (b.HoldTargetY - b.HoldY) * microAlpha
	b.X = b.HoldX
	if len(b.holdSamples) >= 2 {
		first, last := b.holdSamples[0], b.holdSamples[len(b.holdSamples)-1]
		if dtS := last.t - first.t; dtS >= 0.002 {
			instVX := clampFloat((last.x-first.x)/dtS, -1400, 1400)
			b.HoldSmoothVX += (instVX - b.HoldSmoothVX) * 0.45
			b.HoldVX = b.HoldSmoothVX
		}
	}
	b.MarkDirty()
}

func (b *CatActor) engageHold(px, py float64) {
	b.OnWindowPerch = false
	b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = 0, -1, -1
	b.transition(StateHeld)
	b.HoldX, b.HoldY, b.HoldTargetX, b.HoldTargetY = px, py, px, py
	b.HoldVX, b.HoldVY, b.HoldSmoothVX, b.PendingClickAt, b.ClickCount = 0, 0, 0, 0, 0
	b.MarkDirty()
}

func (b *CatActor) PointerUp(px, py, now float64) bool {
	wasHeld := b.State == StateHeld
	b.Pressing = false
	b.LastInteractAt, b.RelaxElapsed = now, 0
	b.MarkDirty()
	if wasHeld {
		vx, vy := 0.0, 0.0
		if len(b.holdSamples) >= 2 {
			first, last := b.holdSamples[0], b.holdSamples[len(b.holdSamples)-1]
			if dt := last.t - first.t; dt > 0.01 {
				vx, vy = clampFloat((last.x-first.x)/dt, -900, 900), clampFloat((last.y-first.y)/dt, -950, 950)
			}
		}
		w, h := b.DisplaySize()
		minX := b.WorkLeft + w*0.5 + 14
		maxX := math.Max(minX, b.WorkRight-w*0.5-14)
		b.X, b.Y = clampFloat(b.HoldX, minX, maxX), b.HoldY+h*(1.0-holdAnchorTopRatio)

		if b.PerchAllowed && b.ActiveTopBar.Valid &&
			b.X >= b.ActiveTopBar.Left+w*0.35 && b.X <= b.ActiveTopBar.Right-w*0.35 &&
			math.Abs(b.Y-b.ActiveTopBar.TopY) <= 44.0 {
			b.OnWindowPerch, b.Y, b.VX, b.VY = true, b.ActiveTopBar.TopY, 0, 0
			b.transition(StatePerched)
			b.SquashVel += 1.3
			return false
		}
		if b.Y >= b.FloorY {
			b.Y, b.VX, b.VY = b.FloorY, 0, 0
			b.transition(StateTouchdown)
			b.SquashVel += 1.4
		} else {
			b.VX, b.VY = vx*0.72, vy*0.72
			b.transition(StateAirborne)
			if math.Hypot(vx, vy) > 250 {
				b.Flight = FlightToss
			} else {
				b.Flight = FlightDrop
			}
		}
		return false
	}
	b.ClickCount++
	b.PendingClickAt = now + 0.21
	return true
}

func (b *CatActor) Step(dt, now float64, roam, temperament string) (singleClicked, doubleClicked bool) {
	if dt <= 0 {
		return false, false
	}
	dt = clampFloat(dt, 0.001, 0.05)
	b.ElapsedT += dt
	b.StateElapsed += dt
	b.StatusElapsed += dt

	if b.PendingClickAt > 0 && now >= b.PendingClickAt {
		cnt := b.ClickCount
		b.PendingClickAt, b.ClickCount = 0, 0
		b.LastInteractAt, b.RelaxElapsed, b.IdlePlayUntil, b.IdleTiltUntil = now, 0, -1, -1
		b.MarkDirty()
		if cnt >= 2 {
			doubleClicked = true
			b.beginSmallHop(495, (rand.Float64()-0.5)*65)
			b.SpawnParticles(ParticleHeart, 3)
		} else {
			singleClicked = true
			if b.State == StateNapping {
				b.transition(StateResting)
			}
			b.SquashVel += 0.45
			b.TriggerGesture(GesturePawWave)
			b.SpawnParticles(ParticleHeart, 1)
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
	minX := b.WorkLeft + w*0.5 + 14
	maxX := math.Max(minX, b.WorkRight-w*0.5-14)
	if b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid {
		if pMin, pMax := math.Max(minX, b.ActiveTopBar.Left+w*0.4), math.Min(maxX, b.ActiveTopBar.Right-w*0.4); pMax >= pMin {
			minX, maxX = pMin, pMax
		}
	}

	// 桌面底部三段渐进放松计时（0..90s 端坐+微事件 -> 90..240s 趴卧陪伴 -> >240s 熟睡）
	if b.ExternalStatus == "IDLE" && !b.OnWindowPerch && !b.Pressing &&
		b.State != StateHeld && b.State != StateAirborne && now >= b.PettingUntil {
		if (now - b.LastNearCursorAt) >= 3.0 {
			prevRelax := b.RelaxElapsed
			b.RelaxElapsed += dt
			if (prevRelax < 90.0 && b.RelaxElapsed >= 90.0) || (prevRelax <= 240.0 && b.RelaxElapsed > 240.0) {
				b.MarkDirty()
			}
		}
		if b.RelaxElapsed > 240.0 && b.State == StateResting {
			b.transition(StateNapping)
		}
		if b.RelaxElapsed < 90.0 && b.State == StateResting && b.Gesture == GestureNone && b.ElapsedT >= b.NextMicroEventAt {
			b.NextMicroEventAt = b.ElapsedT + 45.0 + rand.Float64()*75.0
			if (now-b.LastInteractAt) >= 15.0 && temperament != "quiet" {
				u := rand.Float64()
				hasYarn := b.Atlas != nil && b.Atlas.HasYarnRow
				if hasYarn && u < 0.25 {
					b.IdlePlayStartAt = b.ElapsedT
					b.IdlePlayUntil = b.ElapsedT + 6.0 + rand.Float64()*3.0
					b.MarkDirty()
				} else if roam == "free" && ((hasYarn && u >= 0.25 && u < 0.40) || (!hasYarn && u < 0.15)) {
					dir := 1.0
					if rand.Intn(2) == 0 {
						dir = -1.0
					}
					dist := 75.0 + rand.Float64()*115.0
					target := clampFloat(b.X+dir*dist, minX+10, maxX-10)
					if math.Abs(target-b.X) < 28 {
						if b.X > (minX+maxX)*0.5 {
							target = math.Max(minX+10, b.X-90)
						} else {
							target = math.Min(maxX-10, b.X+90)
						}
					}
					b.DestinationX = target
					b.transition(StateSprinting)
				} else if roam == "free" && u >= 0.40 && u < 0.55 {
					b.beginSmallHop(485+rand.Float64()*30, (rand.Float64()-0.5)*45)
				} else {
					if rand.Intn(2) == 0 {
						b.IdleTiltUntil = b.ElapsedT + 1.35
					} else if b.BlinkStartAt < 0 {
						b.BlinkStartAt = b.ElapsedT
					}
					b.MarkDirty()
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
		prevX, prevY := b.HoldX, b.HoldY
		alpha := 1.0 - math.Exp(-dt*58.0)
		b.HoldX += (b.HoldTargetX - b.HoldX) * alpha
		b.HoldY += (b.HoldTargetY - b.HoldY) * alpha
		rawVX, rawVY := (b.HoldX-prevX)/dt, (b.HoldY-prevY)/dt
		sampleVX := rawVX
		if len(b.holdSamples) >= 2 {
			first, last := b.holdSamples[0], b.holdSamples[len(b.holdSamples)-1]
			if now > 0 && last.t > 0 && now-last.t > 0.08 {
				sampleVX = 0
			} else if dtS := last.t - first.t; dtS >= 0.002 {
				sampleVX = clampFloat((last.x-first.x)/dtS, -1400, 1400)
			}
		}
		lp := 1.0 - math.Exp(-dt*24.0)
		b.HoldSmoothVX += (sampleVX - b.HoldSmoothVX) * lp
		if math.Abs(b.HoldSmoothVX) < 1.0 && math.Abs(sampleVX) < 1.0 {
			b.HoldSmoothVX = 0
		}
		b.HoldVX, b.HoldVY, b.X = b.HoldSmoothVX, rawVY, b.HoldX
		squashTarget, swayTarget = -0.06, clampFloat(-b.HoldSmoothVX*0.032, -16.0, 16.0)
	case StateAirborne:
		b.MarkDirty()
		prevY := b.Y
		b.VY += gravityAccel * dt
		b.X += b.VX * dt
		b.Y += b.VY * dt
		if b.X < minX {
			b.X, b.VX = minX, math.Abs(b.VX)*0.55
		} else if b.X > maxX {
			b.X, b.VX = maxX, -math.Abs(b.VX)*0.55
		}
		if b.Flight == FlightHop {
			squashTarget = -clampFloat(math.Abs(b.VY)/6800.0, 0.03, 0.08)
			swayTarget = clampFloat(b.VX*0.012, -4, 4)
		} else {
			squashTarget, swayTarget = -math.Min(0.12, math.Abs(b.VY)/5600.0), clampFloat(b.VX*0.02, -8, 8)
		}
		if b.PerchAllowed && b.ActiveTopBar.Valid && b.VY > 0 &&
			prevY <= b.ActiveTopBar.TopY+12 && b.Y >= b.ActiveTopBar.TopY &&
			b.X >= b.ActiveTopBar.Left+w*0.35 && b.X <= b.ActiveTopBar.Right-w*0.35 {
			b.OnWindowPerch, floor = true, b.ActiveTopBar.TopY
		}
		if b.Y >= floor {
			if b.VX < -15.0 {
				b.Facing = -1
			} else if b.VX > 15.0 {
				b.Facing = 1
			}
			impact := math.Abs(b.VY)
			b.Y, b.VX, b.VY = floor, 0, 0
			if b.Flight == FlightHop {
				// 小跳轻盈落地微回弹，不切夸张缓冲或大飞扑
				b.Squash = math.Max(b.Squash, 0.06)
				b.SquashVel += clampFloat(impact*0.0014, 0.55, 1.25)
				if b.OnWindowPerch {
					b.transition(StatePerched)
				} else {
					b.transition(StateResting)
				}
			} else {
				b.Squash = math.Max(b.Squash, 0.14)
				b.SquashVel += clampFloat(impact*0.0025, 1.10, 4.0)
				if impact > 450 {
					b.SpawnParticles(ParticleDust, 5)
				} else {
					b.SpawnParticles(ParticleDust, 3)
				}
				if b.Flight == FlightToss && impact > dazeImpactThreshold {
					b.transition(StateDazed)
					b.SpawnParticles(ParticleStar, 3)
				} else if b.OnWindowPerch && b.Flight != FlightLeap {
					b.transition(StatePerched)
				} else {
					b.transition(StateTouchdown)
				}
			}
		}
	case StateCoiling:
		b.MarkDirty()
		squashTarget = 0.26
		if b.StateElapsed >= 0.18 {
			if b.CoilLaunchVx < -15.0 {
				b.Facing = -1
			} else if b.CoilLaunchVx > 15.0 {
				b.Facing = 1
			}
			b.VY, b.VX = -b.CoilLaunchVy, b.CoilLaunchVx
			b.transition(StateAirborne)
			b.Flight = FlightLeap
		}
	case StateTouchdown:
		b.MarkDirty()
		squashTarget = 0.18
		if b.StateElapsed >= 0.20 {
			if b.OnWindowPerch {
				b.transition(StatePerched)
			} else {
				b.transition(StateResting)
			}
		}
	case StateDazed:
		b.MarkDirty()
		swayTarget = math.Sin(b.StateElapsed*9.0) * 6.0
		if b.StateElapsed >= 2.3 {
			b.transition(StateResting)
			b.TriggerGesture(GestureHeadShake)
		}
	case StateCelebrating:
		b.MarkDirty()
		squashTarget = math.Sin(b.StateElapsed*13.6) * 0.11
		if b.StateElapsed >= 2.0 {
			b.transition(StateResting)
		}
	case StateStrolling, StateSprinting:
		b.MarkDirty()
		b.Y = floor
		speed := strollSpeed
		if b.State == StateSprinting {
			speed = sprintSpeed
		}
		dx := b.DestinationX - b.X
		if math.Abs(dx) <= speed*dt+2 {
			b.X = clampFloat(b.DestinationX, minX, maxX)
			if b.OnWindowPerch {
				b.transition(StatePerched)
			} else {
				b.transition(StateResting)
			}
		} else {
			if dx > 0 {
				b.Facing, b.X = 1, b.X+speed*dt
			} else {
				b.Facing, b.X = -1, b.X-speed*dt
			}
			b.X = clampFloat(b.X, minX, maxX)
			freq := 9.5
			if b.State == StateSprinting {
				freq = 14.5
			}
			swayTarget = math.Sin(b.ElapsedT*freq) * 5.0
			if b.State == StateSprinting {
				b.NextDustAt -= dt
				if b.NextDustAt <= 0 {
					b.NextDustAt = 0.16
					b.SpawnParticles(ParticleDust, 1)
				}
			}
		}
	case StateNapping:
		b.Y = floor
		b.NextSleepZAt -= dt
		if b.NextSleepZAt <= 0 {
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

	b.SwayVel += ((swayTarget-b.SwayAngle)*155.0 - b.SwayVel*14.5) * dt
	b.SwayAngle += b.SwayVel * dt
	if math.Abs(b.SwayAngle) < 0.05 && math.Abs(b.SwayVel) < 0.1 && swayTarget == 0 {
		b.SwayAngle, b.SwayVel = 0, 0
	} else {
		b.MarkDirty()
	}

	b.SquashVel += ((squashTarget-b.Squash)*squashStiffness - b.SquashVel*squashDamping) * dt
	b.Squash += b.SquashVel * dt
	if math.Abs(b.Squash) < 0.001 && math.Abs(b.SquashVel) < 0.005 && squashTarget == 0 {
		b.Squash, b.SquashVel = 0, 0
	} else {
		b.MarkDirty()
	}
	if b.Gesture == GestureNod {
		b.Squash += math.Sin((b.GestureElapsed/math.Max(0.01, b.GestureDuration))*math.Pi*2.0) * 0.05
		b.MarkDirty()
	}

	inCrouchCompanion := b.isCompanionCrouchActive(now)
	if (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone && !inCrouchCompanion {
		if b.BlinkStartAt < 0 && b.ElapsedT >= b.BlinkNextAt {
			b.BlinkStartAt = b.ElapsedT
			b.MarkDirty()
		}
		if b.BlinkStartAt >= 0 {
			b.MarkDirty()
			if b.ElapsedT-b.BlinkStartAt >= 0.36 {
				b.BlinkStartAt, b.BlinkNextAt = -1, b.ElapsedT+3.0+rand.Float64()*2.0
			}
		}
	}

	if len(b.Particles) > 0 {
		b.MarkDirty()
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
	}

	if b.Atlas != nil && (b.State == StateResting || b.State == StatePerched) {
		r, c, m := b.selectCell(now, temperament)
		r, c = b.Atlas.ResolveNonEmptyCell(r, c)
		sig := uint64(r)<<16 | uint64(c)<<8 | uint64(b.State)
		if m {
			sig |= 1 << 24
		}
		if sig != b.lastPoseSig {
			b.lastPoseSig, b.dirtyFlag = sig, true
		}
	}
	if !b.IsHighFreqActive(now) {
		b.settledFrames++
		if b.settledFrames > 2 {
			b.dirtyFlag = false
		}
	} else {
		b.settledFrames, b.dirtyFlag = 0, true
	}
	return singleClicked, doubleClicked
}

func (b *CatActor) isCompanionCrouchActive(now float64) bool {
	if b == nil || b.Pressing || b.Gesture != GestureNone || now < b.PettingUntil {
		return false
	}
	if (now - b.LastNearCursorAt) < 3.0 {
		return false
	}
	if b.OnWindowPerch && (b.State == StatePerched || b.State == StateResting) && b.StateElapsed >= 1.2 {
		return true
	}
	if !b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.State == StateResting &&
		b.RelaxElapsed >= 90.0 && b.RelaxElapsed <= 240.0 {
		return true
	}
	return false
}

func (b *CatActor) beginSmallHop(hopVy, vx float64) {
	// 小跳（Small Hop）：严格限制上升高度在 40–70pt，起跳干脆轻快、绝不走夸张大飞扑
	hopVy = clampFloat(hopVy, 465.0, 525.0)
	b.OnWindowPerch = false
	if vx < -15.0 {
		b.Facing = -1
	} else if vx > 15.0 {
		b.Facing = 1
	}
	b.VY, b.VX = -hopVy, vx
	b.Squash, b.SquashVel = -0.05, -0.75
	b.transition(StateAirborne)
	b.Flight = FlightHop
	b.MarkDirty()
}

func (b *CatActor) beginCoilLeap(jumpVy, vx float64) {
	// 大跳（Big Leap）：严格保持高弧飞跃上升高度在 140–420pt，先进入明显蓄力下蹲 StateCoiling
	jumpVy = clampFloat(jumpVy, 825.0, 1320.0)
	b.OnWindowPerch = false
	b.CoilLaunchVy, b.CoilLaunchVx = jumpVy, vx
	b.Squash = math.Max(b.Squash, 0.14)
	b.SquashVel = math.Max(b.SquashVel, 1.8)
	b.transition(StateCoiling)
	b.MarkDirty()
}

func (b *CatActor) decideRoam(temperament string, minX, maxX float64) {
	working := isActiveWork(b.ExternalStatus)
	if temperament == "lively" {
		b.NextDecisionAt = b.ElapsedT + 8.0 + rand.Float64()*8.0
	} else {
		b.NextDecisionAt = b.ElapsedT + 24.0 + rand.Float64()*22.0
	}
	w, _ := b.DisplaySize()
	if !b.OnWindowPerch && b.PerchAllowed && b.ActiveTopBar.Valid && rand.Float64() < 0.34 {
		barW, dy := b.ActiveTopBar.Right-b.ActiveTopBar.Left, b.FloorY-b.ActiveTopBar.TopY
		if barW >= w*1.4 && dy >= 40 && dy <= 420 {
			targetX := clampFloat(b.X, b.ActiveTopBar.Left+w*0.5, b.ActiveTopBar.Right-w*0.5)
			leapH := clampFloat(dy+38.0, 158.0, 418.0)
			needVy := clampFloat(math.Sqrt(2.0*gravityAccel*leapH), 825.0, 1320.0)
			tPerch := (needVy + math.Sqrt(math.Max(0, needVy*needVy-2.0*gravityAccel*dy))) / gravityAccel
			vx := clampFloat((targetX-b.X)/math.Max(0.35, tPerch), -360, 360)
			b.beginCoilLeap(needVy, vx)
			return
		}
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
	} else if !working && roll < 0.84 {
		b.beginSmallHop(485+rand.Float64()*35, (rand.Float64()-0.5)*50)
	} else if !working && temperament == "lively" && roll < 0.90 && (maxX-minX) >= 220 {
		dir := 1.0
		if b.X > (minX+maxX)*0.5 {
			dir = -1.0
		}
		target := clampFloat(b.X+dir*(180.0+rand.Float64()*110.0), minX+16, maxX-16)
		leapVy := 890.0 + rand.Float64()*180.0
		tFlight := (2.0 * leapVy) / gravityAccel
		vx := clampFloat((target-b.X)/math.Max(0.45, tFlight), -320, 320)
		b.beginCoilLeap(leapVy, vx)
	} else {
		b.TriggerGesture(GesturePawWave)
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
	if b.Pressing {
		return true
	}
	switch b.State {
	case StateHeld, StateAirborne, StateCoiling, StateTouchdown, StateSprinting:
		return true
	default:
		return false
	}
}

func (b *CatActor) IsHighFreqActive(now float64) bool {
	if b.IsInteractiveMotion() || b.State == StateStrolling ||
		b.State == StateDazed || b.State == StateCelebrating {
		return true
	}
	if b.Gesture != GestureNone || len(b.Particles) > 0 || math.Abs(b.Squash) > 0.004 || math.Abs(b.SquashVel) > 0.01 || math.Abs(b.SwayAngle) > 0.2 {
		return true
	}
	if (b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil) || (b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil) {
		return true
	}
	return now < b.PettingUntil || b.PendingClickAt > 0 || b.BlinkStartAt >= 0 || isActiveWork(b.ExternalStatus) || b.State == StateNapping
}

func (b *CatActor) CurrentPose(now float64, temperament string) PetPose {
	return b.CurrentPoseMode(now, temperament, true)
}

func (b *CatActor) CurrentPoseMode(now float64, temperament string, softwareFrame bool) PetPose {
	row, col, mirrored := b.selectCell(now, temperament)
	if b.Atlas != nil {
		row, col = b.Atlas.ResolveNonEmptyCell(row, col)
	}
	baseW, baseH := b.DisplaySize()

	calm := (b.State == StateResting || b.State == StatePerched || b.State == StateNapping) && b.Gesture == GestureNone
	breath := 0.0
	if calm {
		breath = math.Sin(b.ElapsedT*2.3) * 0.012
	}
	sx, sy := 1.0+b.Squash*0.22-breath*0.45, 1.0-b.Squash*0.20+breath
	if b.Gesture == GestureTwirl {
		sx *= math.Abs(math.Cos((b.GestureElapsed/math.Max(0.01, b.GestureDuration))*math.Pi*2.0))*0.85 + 0.15
	}

	tilt := 0.0
	if !softwareFrame && b.State == StateHeld {
		tilt = clampFloat(b.SwayAngle*0.28, -5.0, 5.0)
	}
	if b.State == StateSprinting {
		if b.Facing < 0 {
			tilt -= 3.5
		} else {
			tilt += 3.5
		}
	}

	drawW, drawH := maxInt(16, int(math.Round(baseW*sx))), maxInt(16, int(math.Round(baseH*sy)))

	footYCore, footL, footR := b.Atlas.FootContactMetrics(row, col, mirrored)
	rawBottom := b.Atlas.RawBottomRatio(row, col)
	floor := b.ActiveFloorY()
	perchTuck, floorTuck := 0.0, 0.0

	var drawLeft, drawTop, centerX float64
	if b.State == StateHeld {
		centerX, drawLeft = b.HoldX, b.HoldX-float64(drawW)*0.5
		drawTop = b.HoldY - float64(drawH)*holdAnchorTopRatio
	} else {
		centerX = b.X
		if b.Gesture == GestureTremble {
			centerX += math.Sin(b.GestureElapsed*45.0) * 3.0
		}
		seatRatio := 1.0
		if b.State != StateAirborne && b.State != StateHeld && b.Atlas != nil {
			if b.OnWindowPerch {
				perchTuck = 2.5
				seatRatio = clampFloat(footYCore, 0.72, 1.0)
			} else {
				floorTuck = 0.0
				seatRatio = clampFloat(math.Max(footYCore, rawBottom-0.012), 0.72, 1.0)
			}
		}
		drawLeft = centerX - float64(drawW)*0.5
		drawTop = b.Y - float64(drawH)*seatRatio + perchTuck + floorTuck
	}

	actualPawY := drawTop + float64(drawH)*footYCore
	liftH := 0.0
	if b.State == StateHeld {
		liftH = math.Max(0.0, floor-actualPawY)
	} else {
		liftH = math.Max(0.0, floor-b.Y)
	}

	rawHeadY := drawTop + float64(drawH)*b.Atlas.TopYRatio(row, col)
	if !b.HasInitHeadY {
		b.SmoothedHeadY, b.HasInitHeadY = rawHeadY, true
	} else {
		b.SmoothedHeadY += (rawHeadY - b.SmoothedHeadY) * 0.28
	}

	// 贴地接触阴影：保持主体压住阴影，屏幕底面防 Dock 裁切，窗口顶边紧贴爪底与窗檐
	shadowX := drawLeft + float64(drawW)*(footL+footR)*0.5
	shadowRX := clampFloat((footR-footL)*float64(drawW)*0.56, float64(drawW)*0.19, float64(drawW)*0.40)
	shadowRY := clampFloat(baseH*0.036, 3.6, 5.4)
	shadowY := math.Min(floor-1.5, actualPawY-shadowRY*0.55)
	if liftH > 0 {
		shadowY = math.Min(floor-1.5, floor-shadowRY*0.55)
	}
	shadowAlpha := 0.34
	if b.OnWindowPerch && b.State != StateHeld {
		shadowRY = clampFloat(baseH*0.022, 2.2, 3.2)
		shadowY = floor + 1.0
		shadowAlpha *= 0.62
	}
	if liftH > 0 {
		t := clampFloat(liftH/(baseH*0.85), 0.0, 1.0)
		shadowRX *= (1.0 - 0.42*t)
		shadowAlpha *= (1.0 - 0.72*t)
		if b.State == StateHeld && liftH > baseH*0.85 {
			highFade := clampFloat(1.0-(liftH-baseH*0.85)/(baseH*0.65), 0.0, 1.0)
			shadowAlpha *= highFade
			shadowRX *= (0.5 + 0.5*highFade)
		}
	}

	var frame *image.NRGBA
	if softwareFrame {
		frame = b.Atlas.ScaledFrame(row, col, mirrored, drawW, drawH, tilt)
	}
	return PetPose{
		Frame: frame,
		Row:   row, Col: col, GPURow: row, GPUCol: col, Mirrored: mirrored, TiltDeg: tilt,
		DrawLeft: drawLeft, DrawTop: drawTop, DrawW: drawW, DrawH: drawH,
		HeadX: centerX, HeadTopY: b.SmoothedHeadY,
		ShadowX: shadowX, ShadowY: shadowY,
		ShadowRX: shadowRX, ShadowRY: shadowRY, ShadowAlpha: shadowAlpha,
	}
}

func (b *CatActor) jumpMirrored() bool {
	if b.State == StateCoiling {
		return b.CoilLaunchVx < -15.0 || (math.Abs(b.CoilLaunchVx) <= 15.0 && b.Facing < 0)
	}
	return b.VX < -15.0 || (math.Abs(b.VX) <= 15.0 && b.Facing < 0)
}

func (b *CatActor) selectCell(now float64, temperament string) (int, int, bool) {
	if b.State == StateHeld {
		if b.Atlas.HasHoldCell {
			col := 5
			if b.HoldVX > 28 {
				if b.Atlas.HasHoldSwayLeft {
					col = 6
				} else if b.Atlas.HasHoldSwayRight {
					col = 7
				}
			} else if b.HoldVX < -28 {
				if b.Atlas.HasHoldSwayRight {
					col = 7
				} else if b.Atlas.HasHoldSwayLeft {
					col = 6
				}
			}
			return 4, col, false
		}
		return 4, 2, false
	}
	if b.State == StateCoiling {
		return 4, 0, b.jumpMirrored()
	}
	if b.State == StateAirborne {
		mir := b.jumpMirrored()
		if b.Flight == FlightHop {
			if b.Atlas != nil && b.Atlas.HasFullJump {
				return 4, 1, mir
			}
			return 0, 0, false
		}
		if b.VY > 80 {
			return 4, 3, mir
		}
		return 4, 2, mir
	}
	if b.State == StateTouchdown {
		return 4, 4, b.jumpMirrored()
	}
	if b.State == StateDazed || b.ExternalStatus == "ERROR" || b.Gesture == GestureTremble {
		t := b.ElapsedT
		if b.State == StateDazed {
			t = b.StateElapsed
		}
		return 5, b.Atlas.PickTimedCol(5, dazedFrameMs, t, false), false
	}
	if b.State == StateStrolling || b.State == StateSprinting {
		fps := 8.2
		if b.State == StateSprinting {
			fps = 12.5
		}
		step := int(math.Floor(b.ElapsedT * fps))
		if b.Facing < 0 {
			if b.Atlas.Asymmetric {
				return 2, b.Atlas.PickLoopCol(2, step), false
			}
			return 1, b.Atlas.PickLoopCol(1, step), true
		}
		return 1, b.Atlas.PickLoopCol(1, step), false
	}
	if b.State == StateCelebrating {
		return 3, b.Atlas.PickTimedCol(3, pawWaveFrameMs, b.StateElapsed, false), false
	}
	if b.Gesture == GesturePawWave {
		return 3, b.Atlas.PickTimedCol(3, pawWaveFrameMs, b.GestureElapsed, true), false
	}
	if b.State == StateNapping || b.ExternalStatus == "WAITING" {
		return 6, b.Atlas.PickTimedCol(6, napFrameMs, b.StateElapsed, false), false
	}
	if isActiveWork(b.ExternalStatus) && b.State == StateResting && b.Gesture == GestureNone {
		planned := planWorkActivity(b.ExternalStatus, temperament, b.StatusElapsed, b.ActorSeed)
		switch planned.kind {
		case workPlay:
			return 7, b.Atlas.PickTimedCol(7, yarnPlayFrameMs, planned.localElapsed, false), false
		case workFocus:
			return 8, b.Atlas.PickTimedCol(8, focusFrameMs, planned.localElapsed, false), false
		case workRest:
			return 6, b.Atlas.PickTimedCol(6, napFrameMs, planned.localElapsed, false), false
		case workGreet:
			return 3, b.Atlas.PickTimedCol(3, pawWaveFrameMs, planned.localElapsed, false), false
		case workGlance:
			if b.Atlas.HasGazeRows {
				if planned.glanceSector < 8 {
					return 9, planned.glanceSector, false
				}
				return 10, planned.glanceSector - 8, false
			}
			return 0, 0, false
		}
	}
	if now < b.PettingUntil && b.State != StateNapping {
		return 3, b.Atlas.PickTimedCol(3, pawWaveFrameMs, now-b.LastPurrAt, true), false
	}

	// 桌面底部 0..90s 自主微事件（自玩毛线 Row 7 / 轻歪头 Row 5）
	if !b.OnWindowPerch && b.ExternalStatus == "IDLE" && b.State == StateResting && b.Gesture == GestureNone {
		if b.IdlePlayUntil > 0 && b.ElapsedT < b.IdlePlayUntil && b.Atlas.HasYarnRow {
			tPlay := b.ElapsedT
			if b.IdlePlayStartAt > 0 && b.ElapsedT >= b.IdlePlayStartAt {
				tPlay = b.ElapsedT - b.IdlePlayStartAt
			}
			return 7, b.Atlas.PickTimedCol(7, yarnPlayFrameMs, tPlay, false), false
		}
		if b.IdleTiltUntil > 0 && b.ElapsedT < b.IdleTiltUntil {
			return 5, b.Atlas.PickTimedCol(5, dazedFrameMs, b.ElapsedT, false), false
		}
	}

	// 窗口顶边停稳 >= 1.2s 自动趴卧陪伴 Row 8 (read)，以及桌面底部 90..240s 自动趴卧陪伴 Row 8 (read)
	if b.isCompanionCrouchActive(now) {
		tCrouch := b.StateElapsed - 1.2
		if !b.OnWindowPerch {
			tCrouch = b.RelaxElapsed - 90.0
		}
		return 8, b.Atlas.PickTimedCol(8, focusFrameMs, math.Max(0, tCrouch), false), false
	}

	isCalm := (b.State == StateResting || b.State == StatePerched) && b.Gesture == GestureNone
	if isCalm && b.Atlas.HasGazeRows && !b.HitTest(b.CursorX, b.CursorY) && (now-b.LastPurrAt) >= 1.8 && (now-b.CursorUpdatedAt) <= 2.2 {
		_, h := b.DisplaySize()
		dx, dyUp := b.CursorX-b.X, (b.Y-h*0.68)-b.CursorY
		dist, maxDist := math.Hypot(dx, dyUp), 360.0
		if temperament == "quiet" {
			maxDist = 200.0
		}
		if dist >= 38.0 && dist <= maxDist {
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
			b.PrevGazeSector, b.BlinkStartAt = sector, -1
			if sector < 8 {
				return 9, sector, false
			}
			return 10, sector - 8, false
		}
		b.PrevGazeSector = -1
	} else {
		b.PrevGazeSector = -1
	}

	if b.BlinkStartAt >= 0 {
		be := b.ElapsedT - b.BlinkStartAt
		total := b.Atlas.TimedRowTotalSec(0, blinkFrameMs)
		if be >= total {
			b.BlinkStartAt, b.BlinkNextAt = -1, b.ElapsedT+3.4+rand.Float64()*1.6
			return 0, 0, false
		}
		return 0, b.Atlas.PickTimedCol(0, blinkFrameMs, be, false), false
	}
	return 0, 0, false
}

func pickTimedFrame(durationsMs []int, tSec float64) int {
	total := 0
	for _, d := range durationsMs {
		total += d
	}
	if total <= 0 {
		return 0
	}
	ms, acc := int(math.Floor(math.Max(0, tSec)*1000.0))%total, 0
	for i, d := range durationsMs {
		acc += d
		if ms < acc {
			return i
		}
	}
	return len(durationsMs) - 1
}

func pickClampedTimedFrame(durationsMs []int, tSec float64) int {
	total := 0
	for _, d := range durationsMs {
		total += d
	}
	if total <= 0 || len(durationsMs) == 0 {
		return 0
	}
	ms := int(math.Floor(math.Max(0, tSec) * 1000.0))
	if ms >= total {
		return len(durationsMs) - 1
	}
	acc := 0
	for i, d := range durationsMs {
		acc += d
		if ms < acc {
			return i
		}
	}
	return len(durationsMs) - 1
}

func pawWaveTotalSec() float64 {
	totalMs := 0
	for _, d := range pawWaveFrameMs {
		totalMs += d
	}
	if totalMs <= 0 {
		return 1.12
	}
	return float64(totalMs) / 1000.0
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
	case "WAITING_USER":
		return "WAITING_USER"
	case "ERROR", "FAILED":
		return "ERROR"
	default:
		return s
	}
}

func isActiveWork(st string) bool {
	return st == "THINKING" || st == "READING" || st == "CODING" || st == "WORKING"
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

func FrameIntervalMsForFps(fps int, active bool) int {
	return FrameIntervalMsForMotion(fps, false, active)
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
