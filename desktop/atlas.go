package main

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sync"
	"sync/atomic"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var nextSpriteAtlasID uint64

type SpriteAtlas struct {
	mu                                                           sync.Mutex
	AtlasID                                                      uint64
	Variant                                                      PetVariant
	Cols, Rows, PhysCols, PhysRows, CellW, CellH                 int
	hitMaskW, hitMaskH, fallbackRow, fallbackCol                 int
	Asymmetric, HasHoldSwayLeft, HasHoldSwayRight                bool
	HasBlink, HasWalk, HasWave, HasHopCell, HasFullJump          bool
	HasCustomHold, HasTilt, HasSleep, HasYarnRow, HasRead        bool
	HasGazeRows, HasDirectionalJump, HasFrontJump, IsSingleImage bool
	hasDedicatedHop, hasValidFallback                            bool
	sheet, trayCell                                              *image.NRGBA
	hitMask                                                      []byte
	topYRatios, bottomYRatios, footYRatios                       []float64
	footLeftRatios, footRightRatios                              []float64
	cellPhys                                                     []int
	cellFlip, cellNonEmpty                                       []bool
	rowValidCols                                                 [][]int
	frameCache                                                   map[uint64]*image.NRGBA
	frameOrder                                                   []uint64
}

func buildSpriteAtlasInstance(id uint64, v PetVariant, src *image.NRGBA) *SpriteAtlas {
	v.Layout = firstNonEmpty(v.Layout, "codex-v2-8x11")
	sparse := v.Layout == "sparse-v3"
	single := !sparse && (v.Layout == "single-image" || (v.Cols == 1 && v.Rows == 1))
	cols, rows := max(1, v.Cols), max(1, v.Rows)
	pCols, pRows := cols, rows
	if sparse || single {
		cols, rows = 8, 11
		if single {
			if v.Cols <= 1 && v.Rows <= 1 {
				pCols, pRows = 1, 1
			}
			v.SingleImage = true
		}
	}
	asym := v.Asymmetric || (v.Layout == "codex-v2-8x11" && v.WalkFrames == 0 && v.PoseSchema == 0 && len(v.ProvidedPoses) == 0 && !v.SingleImage)
	b, n := src.Bounds(), rows*cols
	a := &SpriteAtlas{
		AtlasID: id, Variant: v, Cols: cols, Rows: rows, PhysCols: pCols, PhysRows: pRows,
		CellW: max(1, b.Dx()/pCols), CellH: max(1, b.Dy()/pRows), Asymmetric: asym, sheet: src,
		topYRatios: make([]float64, n), bottomYRatios: make([]float64, n), footYRatios: make([]float64, n),
		footLeftRatios: make([]float64, n), footRightRatios: make([]float64, n),
		cellPhys: make([]int, n), cellFlip: make([]bool, n), cellNonEmpty: make([]bool, n),
		rowValidCols: make([][]int, rows), frameCache: make(map[uint64]*image.NRGBA, 48),
	}
	for i := 0; i < n; i++ {
		a.cellPhys[i], a.topYRatios[i], a.footYRatios[i], a.footLeftRatios[i], a.footRightRatios[i] = -1, 0.14, 0.94, 0.28, 0.72
	}
	a.computeBounds()
	return a
}

func makeFallbackSparseVariant(v PetVariant) (PetVariant, *image.NRGBA) {
	v.Layout, v.Cols, v.Rows, v.FrameWidth, v.FrameHeight, v.WalkFrames = "sparse-v3", 1, 1, StandardCellW, StandardCellH, 1
	v.Asymmetric, v.SingleImage, v.FrontJump, v.PoseSchema = false, true, true, 3
	v.ProvidedPoses, v.FrameIndex, v.FrameAnchors = []string{"idle_open"}, map[string]int{"idle_open": 0}, nil
	return v, makeFallbackCatImage()
}

func decodeNRGBABytes(raw []byte) *image.NRGBA {
	if len(raw) == 0 {
		return nil
	}
	if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
		return toNRGBA(img)
	}
	return nil
}

func NewSpriteAtlas(v PetVariant, raw []byte) *SpriteAtlas {
	src := decodeNRGBABytes(raw)
	if src == nil {
		v, src = makeFallbackSparseVariant(v)
	}
	id := atomic.AddUint64(&nextSpriteAtlasID, 1)
	a := buildSpriteAtlasInstance(id, v, src)
	if !a.hasValidFallback {
		fv, fb := makeFallbackSparseVariant(v)
		a = buildSpriteAtlasInstance(id, fv, fb)
	}
	return a
}

func (a *SpriteAtlas) HasAnyNonEmptyCell() bool {
	if a == nil || !a.hasValidFallback {
		return false
	}
	a.mu.Lock()
	ok := a.sheet != nil || len(a.hitMask) > 0
	a.mu.Unlock()
	return ok && a.IsCellNonEmpty(a.fallbackRow, a.fallbackCol)
}

func newStdCell() *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }

func makeFallbackCatImage() *image.NRGBA {
	img := newStdCell()
	body, eye := color.NRGBA{32, 32, 38, 255}, color.NRGBA{242, 184, 75, 255}
	for y := 0; y < StandardCellH; y++ {
		for x := 0; x < StandardCellW; x++ {
			dx, dy := (float64(x)-96.0)/52.0, (float64(y)-116.48)/56.0
			ear := y >= 32 && y <= 84 && ((x >= 44 && x <= 78 && y-32 >= x-44) || (x >= 114 && x <= 148 && y-32 >= 148-x))
			if dx*dx+dy*dy <= 1.0 || ear {
				img.SetNRGBA(x, y, body)
			}
			ex1, ex2, ey := float64(x)-74.0, float64(x)-118.0, float64(y)-108.0
			if ex1*ex1+ey*ey <= 70.0 || ex2*ex2+ey*ey <= 70.0 {
				img.SetNRGBA(x, y, eye)
			}
		}
	}
	return img
}

func (a *SpriteAtlas) AspectRatio() float64 {
	if a == nil || a.CellH <= 0 {
		return 192.0 / 208.0
	}
	return clampFloat(float64(a.CellW)/float64(a.CellH), 0.45, 1.85)
}

func (a *SpriteAtlas) cellIndex(r, c int) int {
	return clampInt(r, 0, a.Rows-1)*a.Cols + clampInt(c, 0, a.Cols-1)
}

func (a *SpriteAtlas) IsCellNonEmpty(r, c int) bool {
	return a != nil && r >= 0 && r < a.Rows && c >= 0 && c < a.Cols && a.cellNonEmpty[r*a.Cols+c]
}

func (a *SpriteAtlas) ResolveNonEmptyCell(row, col int) (int, int) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return max(0, row), max(0, col)
	}
	r, c := clampInt(row, 0, a.Rows-1), clampInt(col, 0, a.Cols-1)
	if a.IsCellNonEmpty(r, c) {
		return r, c
	}
	for p := c - 1; p >= 0; p-- {
		if a.IsCellNonEmpty(r, p) {
			return r, p
		}
	}
	for n := c + 1; n < a.Cols; n++ {
		if a.IsCellNonEmpty(r, n) {
			return r, n
		}
	}
	if a.IsCellNonEmpty(a.fallbackRow, a.fallbackCol) {
		return a.fallbackRow, a.fallbackCol
	}
	return r, c
}

func (a *SpriteAtlas) ResolvePhysicalCell(row, col int) (physRow, physCol int, flip bool) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || a.PhysCols <= 0 || a.PhysRows <= 0 {
		return 0, 0, false
	}
	r, c := a.ResolveNonEmptyCell(row, col)
	if idx := r*a.Cols + c; idx >= 0 && idx < len(a.cellPhys) && a.cellPhys[idx] >= 0 {
		s := a.cellPhys[idx]
		return clampInt(s/a.PhysCols, 0, a.PhysRows-1), clampInt(s%a.PhysCols, 0, a.PhysCols-1), a.cellFlip[idx]
	}
	return clampInt(r, 0, a.PhysRows-1), clampInt(c, 0, a.PhysCols-1), false
}

func pickTimedIndex(ms []int, tSec float64, clamped bool) int {
	tot := 0
	for _, d := range ms {
		tot += d
	}
	if tot <= 0 || len(ms) == 0 {
		return 0
	}
	t := int(math.Floor(math.Max(0, tSec) * 1000.0))
	if clamped && t >= tot {
		return len(ms) - 1
	} else if !clamped {
		t %= tot
	}
	acc := 0
	for i, d := range ms {
		if acc += d; t < acc {
			return i
		}
	}
	return len(ms) - 1
}

func (a *SpriteAtlas) validRowTimings(row int, durs []int, cols, ms *[16]int) (n, tot int) {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		r := clampInt(row, 0, a.Rows-1)
		for i, d := range durs {
			if i < a.Cols && n < len(cols) && a.IsCellNonEmpty(r, i) && d > 0 {
				cols[n], ms[n], tot, n = i, d, tot+d, n+1
			}
		}
	}
	return n, tot
}

func (a *SpriteAtlas) PickTimedCol(row int, durs []int, tSec float64, clamped bool) int {
	var cols, ms [16]int
	if n, _ := a.validRowTimings(row, durs, &cols, &ms); n > 0 {
		return cols[clampInt(pickTimedIndex(ms[:n], tSec, clamped), 0, n-1)]
	}
	return pickTimedIndex(durs, tSec, clamped)
}

func (a *SpriteAtlas) TimedRowTotalSec(row int, durs []int) float64 {
	var cols, ms [16]int
	_, tot := a.validRowTimings(row, durs, &cols, &ms)
	for i := 0; tot <= 0 && i < len(durs); i++ {
		tot += durs[i]
	}
	return float64(tot) / 1000.0
}

func (a *SpriteAtlas) PickLoopCol(row, step int) int {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		if cols := a.rowValidCols[clampInt(row, 0, a.Rows-1)]; len(cols) > 0 {
			return cols[absInt(step)%len(cols)]
		}
	}
	return 0
}

func (a *SpriteAtlas) TopYRatio(r, c int) float64 {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		return a.topYRatios[a.cellIndex(r, c)]
	}
	return 0.14
}

func (a *SpriteAtlas) RawBottomRatio(r, c int) float64 {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		if v := a.bottomYRatios[a.cellIndex(r, c)]; v > 0 {
			return v
		}
	}
	return 0.94
}

func (a *SpriteAtlas) FootContactMetrics(r, c int, mirrored bool) (fy, fl, fr float64) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0.94, 0.28, 0.72
	}
	idx := a.cellIndex(r, c)
	fy, fl, fr = a.footYRatios[idx], a.footLeftRatios[idx], a.footRightRatios[idx]
	if mirrored {
		fl, fr = 1.0-fr, 1.0-fl
	}
	return fy, fl, fr
}

func (a *SpriteAtlas) ScaledPhysicalFrame(pRow, pCol int, mirrored bool, dstW, dstH int, tiltDeg float64) *image.NRGBA {
	if a == nil || dstW < 2 || dstH < 2 || a.PhysRows <= 0 || a.PhysCols <= 0 {
		return nil
	}
	pRow, pCol = clampInt(pRow, 0, a.PhysRows-1), clampInt(pCol, 0, a.PhysCols-1)
	qTilt := int(math.Round(clampFloat(tiltDeg, -24, 24)*2.0)) + 64
	var mir uint64
	if mirrored {
		mir = 1
	}
	key := (uint64(pRow) << 46) | (uint64(pCol) << 39) | (uint64(qTilt) << 32) | (mir << 30) | (uint64(dstW) << 15) | uint64(dstH)

	a.mu.Lock()
	if cached, ok := a.frameCache[key]; ok {
		a.mu.Unlock()
		return cached
	}
	sheet := a.sheet
	a.mu.Unlock()
	if sheet == nil {
		return nil
	}

	b := sheet.Bounds()
	x0, y0 := b.Min.X+pCol*a.CellW, b.Min.Y+pRow*a.CellH
	sr := image.Rect(x0, y0, min(b.Max.X, x0+a.CellW), min(b.Max.Y, y0+a.CellH))
	if sr.Empty() {
		return nil
	}
	base := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	ang := float64(qTilt-64) * 0.5
	if math.Abs(ang) < 0.4 && (dstW < sr.Dx() || dstH < sr.Dy()) {
		xdraw.CatmullRom.Scale(base, base.Bounds(), sheet, sr, xdraw.Over, nil)
	} else {
		xdraw.BiLinear.Scale(base, base.Bounds(), sheet, sr, xdraw.Over, nil)
	}
	if mirrored {
		flipHorizontalNRGBA(base)
	}
	out := base
	if math.Abs(ang) >= 0.4 {
		out = rotateNRGBAAroundAnchor(base, ang)
	}

	a.mu.Lock()
	if a.frameCache == nil || len(a.frameCache) > 128 {
		a.frameCache, a.frameOrder = make(map[uint64]*image.NRGBA, 64), a.frameOrder[:0]
	}
	if _, ok := a.frameCache[key]; !ok {
		a.frameOrder = append(a.frameOrder, key)
	}
	a.frameCache[key] = out
	a.mu.Unlock()
	return out
}

func rotateNRGBAAroundAnchor(src *image.NRGBA, deg float64) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy, rad := float64(w)*0.5, float64(h)*0.78, -deg*math.Pi/180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			u, v := dx*cosR-dy*sinR+cx, dx*sinR+dy*cosR+cy
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 {
				continue
			}
			fu, fv, base := u-float64(iu), v-float64(iv), iv*src.Stride+iu*4
			p := [4]int{base, base + 4, base + src.Stride, base + src.Stride + 4}
			wt := [4]float64{(1 - fu) * (1 - fv), fu * (1 - fv), (1 - fu) * fv, fu * fv}
			var a, c0, c1, c2 float64
			for q, off := range p {
				wa := wt[q] * float64(src.Pix[off+3])
				a, c0, c1, c2 = a+wa, c0+wa*float64(src.Pix[off]), c1+wa*float64(src.Pix[off+1]), c2+wa*float64(src.Pix[off+2])
			}
			if a >= 1.0 {
				di := y*dst.Stride + x*4
				dst.Pix[di], dst.Pix[di+1] = uint8(clampFloat(math.Round(c0/a), 0, 255)), uint8(clampFloat(math.Round(c1/a), 0, 255))
				dst.Pix[di+2], dst.Pix[di+3] = uint8(clampFloat(math.Round(c2/a), 0, 255)), uint8(clampFloat(math.Round(a), 0, 255))
			}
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
