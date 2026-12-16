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
	mu                                sync.Mutex
	AtlasID                           uint64
	Variant                           PetVariant
	Cols, Rows, CellW, CellH          int
	Asymmetric                        bool
	HasHoldSwayLeft, HasHoldSwayRight bool
	HasBlink, HasWalk, HasWave        bool
	HasHopCell, HasFullJump           bool
	HasCustomHold, HasTilt, HasSleep  bool
	HasYarnRow, HasRead, HasGazeRows  bool
	HasDirectionalJump, HasFrontJump  bool
	IsSingleImage                     bool
	hasDedicatedHop, hasValidFallback bool
	sheet, trayCell                   *image.NRGBA
	hitMask                           []byte
	hitMaskW, hitMaskH                int
	topYRatios, bottomYRatios         []float64
	footYRatios                       []float64
	footLeftRatios, footRightRatios   []float64
	restBottomYRatio                  float64
	cellNonEmpty                      []bool
	rowValidCols                      [][]int
	fallbackRow, fallbackCol          int
	frameCache                        map[uint64]*image.NRGBA
	frameOrder                        []uint64
}

func buildSpriteAtlasInstance(atlasID uint64, v PetVariant, src *image.NRGBA) *SpriteAtlas {
	if v.Layout == "" {
		v.Layout = "codex-v2-8x11"
	}
	cols, rows := max(1, v.Cols), max(1, v.Rows)
	asym := v.Asymmetric || (v.Layout == "codex-v2-8x11" && v.WalkFrames == 0 && v.PoseSchema == 0 && len(v.ProvidedPoses) == 0 && !v.SingleImage)
	b, total := src.Bounds(), rows*cols
	a := &SpriteAtlas{
		AtlasID: atlasID, Variant: v, Cols: cols, Rows: rows,
		CellW: max(1, b.Dx()/cols), CellH: max(1, b.Dy()/rows), Asymmetric: asym, sheet: src,
		topYRatios: make([]float64, total), bottomYRatios: make([]float64, total),
		footYRatios: make([]float64, total), footLeftRatios: make([]float64, total), footRightRatios: make([]float64, total),
		restBottomYRatio: 0.94, cellNonEmpty: make([]bool, total), rowValidCols: make([][]int, rows),
		frameCache: make(map[uint64]*image.NRGBA, 48),
	}
	for i := 0; i < total; i++ {
		a.topYRatios[i], a.footYRatios[i], a.footLeftRatios[i], a.footRightRatios[i] = 0.14, 0.94, 0.28, 0.72
	}
	a.computeBounds()
	return a
}

func upgradeSingleVariantTo8x11(v PetVariant, idle *image.NRGBA) (PetVariant, *image.NRGBA) {
	if idle == nil {
		idle = makeFallbackCatImage()
	}
	v.Layout, v.Cols, v.Rows = "codex-v2-8x11", 8, 11
	v.FrameWidth, v.FrameHeight, v.WalkFrames, v.SingleImage = StandardCellW, StandardCellH, 1, true
	return v, BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": idle})
}

func NewSpriteAtlas(v PetVariant, raw []byte) *SpriteAtlas {
	var src *image.NRGBA
	if len(raw) > 0 {
		if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
			src = toNRGBA(img)
		}
	}
	if src == nil || v.Layout == "single-image" || (v.Cols == 1 && v.Rows == 1) {
		v, src = upgradeSingleVariantTo8x11(v, src)
	}
	atlasID := atomic.AddUint64(&nextSpriteAtlasID, 1)
	a := buildSpriteAtlasInstance(atlasID, v, src)
	if !a.hasValidFallback {
		fv := v
		fv.PoseSchema, fv.ProvidedPoses = 0, nil
		fv, fbSheet := upgradeSingleVariantTo8x11(fv, nil)
		a = buildSpriteAtlasInstance(atlasID, fv, fbSheet)
	}
	return a
}

func (a *SpriteAtlas) HasAnyNonEmptyCell() bool {
	if a == nil || !a.hasValidFallback {
		return false
	}
	a.mu.Lock()
	hasPixels := a.sheet != nil || len(a.hitMask) > 0
	a.mu.Unlock()
	return hasPixels && a.IsCellNonEmpty(a.fallbackRow, a.fallbackCol)
}

func makeFallbackCatImage() *image.NRGBA {
	const w, h = 192, 208
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	body, eye := color.NRGBA{32, 32, 38, 255}, color.NRGBA{242, 184, 75, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := (float64(x)-96.0)/52.0, (float64(y)-116.48)/56.0
			inEar := y >= 32 && y <= 84 && ((x >= 44 && x <= 78 && y-32 >= x-44) || (x >= 114 && x <= 148 && y-32 >= 148-x))
			if dx*dx+dy*dy <= 1.0 || inEar {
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

func (a *SpriteAtlas) cellIndex(row, col int) int {
	return clampInt(row, 0, a.Rows-1)*a.Cols + clampInt(col, 0, a.Cols-1)
}

func (a *SpriteAtlas) IsCellNonEmpty(row, col int) bool {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || row < 0 || row >= a.Rows || col < 0 || col >= a.Cols {
		return false
	}
	idx := row*a.Cols + col
	return idx >= 0 && idx < len(a.cellNonEmpty) && a.cellNonEmpty[idx]
}

func (a *SpriteAtlas) ResolveNonEmptyCell(row, col int) (int, int) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return max(0, row), max(0, col)
	}
	r, c := clampInt(row, 0, a.Rows-1), clampInt(col, 0, a.Cols-1)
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

func pickTimedIndex(durationsMs []int, tSec float64, clamped bool) int {
	total := 0
	for _, d := range durationsMs {
		total += d
	}
	if total <= 0 || len(durationsMs) == 0 {
		return 0
	}
	ms := int(math.Floor(math.Max(0, tSec) * 1000.0))
	if clamped && ms >= total {
		return len(durationsMs) - 1
	} else if !clamped {
		ms %= total
	}
	acc := 0
	for i, d := range durationsMs {
		if acc += d; ms < acc {
			return i
		}
	}
	return len(durationsMs) - 1
}

func (a *SpriteAtlas) validRowTimings(row int, durationsMs []int, cols, ms *[16]int) (n, total int) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0, 0
	}
	r := clampInt(row, 0, a.Rows-1)
	for i, d := range durationsMs {
		if i < a.Cols && n < len(cols) && a.IsCellNonEmpty(r, i) && d > 0 {
			cols[n], ms[n], total = i, d, total+d
			n++
		}
	}
	return n, total
}

func (a *SpriteAtlas) PickTimedCol(row int, durationsMs []int, tSec float64, clamped bool) int {
	var validCols, validMs [16]int
	n, _ := a.validRowTimings(row, durationsMs, &validCols, &validMs)
	if n == 0 {
		return pickTimedIndex(durationsMs, tSec, clamped)
	}
	if n == 1 {
		return validCols[0]
	}
	return validCols[clampInt(pickTimedIndex(validMs[:n], tSec, clamped), 0, n-1)]
}

func (a *SpriteAtlas) TimedRowTotalSec(row int, durationsMs []int) float64 {
	var cols, ms [16]int
	_, total := a.validRowTimings(row, durationsMs, &cols, &ms)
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
	cols := a.rowValidCols[clampInt(row, 0, a.Rows-1)]
	if len(cols) == 0 {
		return 0
	}
	if stepIdx < 0 {
		stepIdx = -stepIdx
	}
	return cols[stepIdx%len(cols)]
}

func (a *SpriteAtlas) TopYRatio(row, col int) float64 {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		if idx := a.cellIndex(row, col); idx >= 0 && idx < len(a.topYRatios) {
			return a.topYRatios[idx]
		}
	}
	return 0.14
}

func (a *SpriteAtlas) RawBottomRatio(row, col int) float64 {
	if a != nil && a.Rows > 0 && a.Cols > 0 {
		if idx := a.cellIndex(row, col); idx >= 0 && idx < len(a.bottomYRatios) && a.bottomYRatios[idx] > 0 {
			return a.bottomYRatios[idx]
		}
	}
	return 0.94
}

func (a *SpriteAtlas) FootContactMetrics(row, col int, mirrored bool) (footY, footL, footR float64) {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 {
		return 0.94, 0.28, 0.72
	}
	idx := a.cellIndex(row, col)
	if idx < 0 || idx >= len(a.footYRatios) {
		return 0.94, 0.28, 0.72
	}
	fy, fl, fr := a.footYRatios[idx], a.footLeftRatios[idx], a.footRightRatios[idx]
	if mirrored {
		fl, fr = 1.0-fr, 1.0-fl
	}
	return fy, fl, fr
}

func (a *SpriteAtlas) ScaledFrame(row, col int, mirrored bool, dstW, dstH int, tiltDeg float64) *image.NRGBA {
	if a == nil || dstW < 2 || dstH < 2 {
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
	sheet := a.sheet
	a.mu.Unlock()
	if sheet == nil {
		return nil
	}

	srcRect := image.Rect(col*a.CellW, row*a.CellH, (col+1)*a.CellW, (row+1)*a.CellH)
	base := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	ang := float64(qTilt-64) * 0.5
	if math.Abs(ang) < 0.4 && (dstW < srcRect.Dx() || dstH < srcRect.Dy()) {
		xdraw.CatmullRom.Scale(base, base.Bounds(), sheet, srcRect, xdraw.Over, nil)
	} else {
		xdraw.BiLinear.Scale(base, base.Bounds(), sheet, srcRect, xdraw.Over, nil)
	}
	if mirrored {
		flipHorizontalNRGBA(base)
	}
	out := base
	if math.Abs(ang) >= 0.4 {
		out = rotateNRGBAAroundAnchor(base, ang)
	}

	a.mu.Lock()
	if a.frameCache == nil {
		a.frameCache = make(map[uint64]*image.NRGBA, 48)
	} else if len(a.frameCache) > 128 {
		a.frameCache = make(map[uint64]*image.NRGBA, 64)
		a.frameOrder = a.frameOrder[:0]
	}
	if _, exists := a.frameCache[key]; !exists {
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
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*src.Stride + iu*4
			p10, p01, p11 := p00+4, p00+src.Stride, p00+src.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a00, a10, a01, a11 := float64(src.Pix[p00+3]), float64(src.Pix[p10+3]), float64(src.Pix[p01+3]), float64(src.Pix[p11+3])
			a := w00*a00 + w10*a10 + w01*a01 + w11*a11
			if a < 1.0 {
				continue
			}
			di := y*dst.Stride + x*4
			for k := 0; k < 3; k++ {
				num := w00*float64(src.Pix[p00+k])*a00 + w10*float64(src.Pix[p10+k])*a10 + w01*float64(src.Pix[p01+k])*a01 + w11*float64(src.Pix[p11+k])*a11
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
