package main

import (
	"fmt"
	"image"
	"math"
	"sort"

	xdraw "golang.org/x/image/draw"
)

var (
	dirs4 = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	dirs8 = [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}
)

type fgComp struct {
	start, end, area        int
	minX, maxX, minY, maxY  int
	cellIdx, cid, yellowCnt int
}

func toNRGBA(src image.Image) *image.NRGBA {
	if im, ok := src.(*image.NRGBA); ok && im.Rect.Min == (image.Point{}) {
		return im
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func pxRGB(im *image.NRGBA, p int) (float64, float64, float64) {
	return float64(im.Pix[p]), float64(im.Pix[p+1]), float64(im.Pix[p+2])
}

func rgbDistSq(r1, g1, b1, r2, g2, b2 float64) float64 {
	dr, dg, db := r1-r2, g1-g2, b1-b2
	return dr*dr + dg*dg + db*db
}

func setPixRGBA(pix []uint8, p int, r, g, b, a float64) {
	pix[p], pix[p+1], pix[p+2], pix[p+3] = uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b)), uint8(math.Round(a))
}

func unmixBgRGB(r, g, b, br, bg, bb, af float64) (float64, float64, float64) {
	return clampFloat((r-(1-af)*br)/af, 0, 255), clampFloat((g-(1-af)*bg)/af, 0, 255), clampFloat((b-(1-af)*bb)/af, 0, 255)
}

func despillChannel(mainCh, c1, c2 *float64, capAdd, cutRate, share float64) {
	if capV := math.Max(*c1, *c2) + capAdd; *mainCh > capV {
		sp := (*mainCh - capV) * cutRate
		*mainCh -= sp
		*c1, *c2 = clampFloat(*c1+sp*share, 0, 255), clampFloat(*c2+sp*share, 0, 255)
	}
}

func walkBorder(w, h int, fn func(x, y int)) {
	for x := 0; x < w; x++ {
		fn(x, 0)
		fn(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		fn(0, y)
		fn(w-1, y)
	}
}

func walkSampleGrid(im *image.NRGBA, div int, fn func(p int)) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	step := max(1, min(w, h)/div)
	for y := 0; y < h; y += step {
		for x := 0; x < w; x += step {
			fn(y*im.Stride + x*4)
		}
	}
}

func middleEdgeSpan(n, inset int) (int, int) {
	if n >= 40 {
		m := int(float64(n) * 0.15)
		return m, n - 1 - m
	}
	return inset, max(inset, n-1-inset)
}

func walkMiddleEdges(im *image.NRGBA, inset, div int, fn func(r, g, b float64, newSide bool)) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	x0, x1 := middleEdgeSpan(w, inset)
	y0, y1 := middleEdgeSpan(h, inset)
	sx, sy := max(1, max(1, x1-x0+1)/div), max(1, max(1, y1-y0+1)/div)
	emit := func(x, y int, first bool) {
		r, g, b := pxRGB(im, clampInt(y, 0, h-1)*im.Stride+clampInt(x, 0, w-1)*4)
		fn(r, g, b, first)
	}
	for _, y := range [2]int{inset, h - 1 - inset} {
		for x := x0; x <= x1; x += sx {
			emit(x, y, x == x0)
		}
	}
	for _, x := range [2]int{inset, w - 1 - inset} {
		for y := y0; y <= y1; y += sy {
			emit(x, y, y == y0)
		}
	}
}

func HasAlphaTransparency(img *image.NRGBA) bool {
	if img == nil || img.Bounds().Dx() < 2 || img.Bounds().Dy() < 2 {
		return false
	}
	w, h, totB, transB := img.Bounds().Dx(), img.Bounds().Dy(), 0, 0
	walkBorder(w, h, func(x, y int) {
		totB++
		if img.Pix[y*img.Stride+x*4+3] < 240 {
			transB++
		}
	})
	if totB > 0 && float64(transB)/float64(totB) >= 0.08 {
		return true
	}
	transAll, total := 0, 0
	walkSampleGrid(img, 48, func(p int) {
		total++
		if img.Pix[p+3] < 200 {
			transAll++
		}
	})
	return total > 0 && float64(transAll)/float64(total) >= 0.05
}

func IsMessyRealPhoto(img *image.NRGBA) bool {
	if img == nil || HasAlphaTransparency(img) || img.Bounds().Dx() < 12 || img.Bounds().Dy() < 12 {
		return false
	}
	var pts [][3]float64
	var prev, sum [3]float64
	jumps, edges := 0, 0
	walkMiddleEdges(img, 0, 64, func(r, g, b float64, newSide bool) {
		c := [3]float64{r, g, b}
		pts, sum = append(pts, c), [3]float64{sum[0] + r, sum[1] + g, sum[2] + b}
		if !newSide {
			edges++
			if math.Abs(r-prev[0])+math.Abs(g-prev[1])+math.Abs(b-prev[2]) > 36 {
				jumps++
			}
		}
		prev = c
	})
	inv := 1.0 / float64(max(1, len(pts)))
	mr, mg, mb := sum[0]*inv, sum[1]*inv, sum[2]*inv
	dists := make([]float64, len(pts))
	for i, c := range pts {
		dists[i] = math.Sqrt(rgbDistSq(c[0], c[1], c[2], mr, mg, mb))
	}
	sort.Float64s(dists)
	p85, jr := dists[(len(dists)*85)/100], float64(jumps)/float64(max(1, edges))
	return p85 > 44.0 || (p85 > 26.0 && jr > 0.14) || jr > 0.25
}

func rgbHueDeg(r, g, b float64) float64 {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := mx - mn
	if d < 1e-6 {
		return 0
	}
	var h float64
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6.0)
	case g:
		h = (b-r)/d + 2.0
	default:
		h = (r-g)/d + 4.0
	}
	deg := h * 60.0
	if deg < 0 {
		deg += 360.0
	}
	return deg
}

func circularHueDiffDeg(h1, h2 float64) float64 {
	diff := math.Mod(math.Abs(h1-h2), 360.0)
	return math.Min(diff, 360.0-diff)
}

func medianChannelFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sort.Float64s(vals)
	return 0.5 * (vals[(len(vals)-1)/2] + vals[len(vals)/2])
}

func sampleMiddleEdgeBgMedian(src *image.NRGBA) (float64, float64, float64) {
	w, h, inset := src.Bounds().Dx(), src.Bounds().Dy(), 0
	if min(w, h) >= 6 {
		inset = clampInt(min(w, h)/120, 1, 2)
	}
	rs, gs, bs := make([]float64, 0, 200), make([]float64, 0, 200), make([]float64, 0, 200)
	walkMiddleEdges(src, inset, 48, func(r, g, b float64, _ bool) {
		rs, gs, bs = append(rs, r), append(gs, g), append(bs, b)
	})
	return medianChannelFloat(rs), medianChannelFloat(gs), medianChannelFloat(bs)
}

func scanFgComponents(src *image.NRGBA, bgMask []bool, x0, y0, x1, y1 int, keepPixels, countYellow bool) ([]fgComp, []int, int) {
	w, cw, ch := src.Bounds().Dx(), x1-x0, y1-y0
	if cw <= 0 || ch <= 0 {
		return nil, nil, 0
	}
	visited := make([]bool, cw*ch)
	var flatPixels []int
	if keepPixels {
		flatPixels = make([]int, 0, max(64, (cw*ch)/8))
	}
	comps, q, maxArea := make([]fgComp, 0, 16), make([]int, 0, 256), 0
	for ly := 0; ly < ch; ly++ {
		gy := y0 + ly
		for lx := 0; lx < cw; lx++ {
			gx, lIdx, gIdx := x0+lx, ly*cw+lx, gy*w+x0+lx
			if visited[lIdx] || bgMask[gIdx] {
				continue
			}
			visited[lIdx], q = true, append(q[:0], gIdx)
			minX, maxX, minY, maxY, yellowCnt := gx, gx, gy, gy, 0
			for hd := 0; hd < len(q); hd++ {
				cx, cy := q[hd]%w, q[hd]/w
				minX, maxX, minY, maxY = min(minX, cx), max(maxX, cx), min(minY, cy), max(maxY, cy)
				if countYellow {
					r, g, b := pxRGB(src, cy*src.Stride+cx*4)
					if r >= 175 && g >= 140 && b <= 125 && (math.Min(r, g)-b) >= 50 {
						yellowCnt++
					}
				}
				for _, d := range dirs8 {
					if nx, ny := cx+d[0], cy+d[1]; nx >= x0 && nx < x1 && ny >= y0 && ny < y1 {
						if nl, ng := (ny-y0)*cw+(nx-x0), ny*w+nx; !visited[nl] && !bgMask[ng] {
							visited[nl], q = true, append(q, ng)
						}
					}
				}
			}
			area, start := len(q), len(flatPixels)
			maxArea = max(maxArea, area)
			if keepPixels {
				flatPixels = append(flatPixels, q...)
			}
			comps = append(comps, fgComp{
				start: start, end: len(flatPixels), area: area,
				minX: minX, maxX: maxX, minY: minY, maxY: maxY, yellowCnt: yellowCnt,
			})
		}
	}
	return comps, flatPixels, maxArea
}

func floodBgMask4(w, stride, x0, y0, x1, y1 int, bgMask []bool, q []int, accept func(cp, np int) bool) []int {
	for hd := 0; hd < len(q); hd++ {
		cx, cy := q[hd]%w, q[hd]/w
		cp := cy*stride + cx*4
		for _, d := range dirs4 {
			if nx, ny := cx+d[0], cy+d[1]; nx >= x0 && nx < x1 && ny >= y0 && ny < y1 {
				if nIdx := ny*w + nx; !bgMask[nIdx] && accept(cp, ny*stride+nx*4) {
					bgMask[nIdx], q = true, append(q, nIdx)
				}
			}
		}
	}
	return q
}

func stripCornerWatermarkComponents(src *image.NRGBA, bgMask []bool, cols, rows int, protectYellowProp bool) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w < 24 || h < 24 {
		return
	}
	effCols, effRows := max(1, cols), max(1, rows)
	maxSmallArea := max(1, int((float64(w*h)/float64(effCols*effRows))*0.08))
	hCW, hCH, vCW, vCH := int(float64(w)*0.22), int(float64(h)*0.12), int(float64(w)*0.10), int(float64(h)*0.24)
	if (hCW <= 0 || hCH <= 0) && (vCW <= 0 || vCH <= 0) {
		return
	}
	comps, flatPixels, _ := scanFgComponents(src, bgMask, 0, 0, w, h, true, protectYellowProp)
	maxCellArea := make([]int, effCols*effRows)
	for i := range comps {
		c := &comps[i]
		c.cellIdx = clampInt((((c.minY+c.maxY)/2)*effRows)/h, 0, effRows-1)*effCols + clampInt((((c.minX+c.maxX)/2)*effCols)/w, 0, effCols-1)
		maxCellArea[c.cellIdx] = max(maxCellArea[c.cellIdx], c.area)
	}
	var cands []fgComp
	for _, c := range comps {
		switch {
		case (c.maxX < hCW && c.maxY < hCH) || (c.maxX < vCW && c.maxY < vCH):
			c.cid = 0
		case (c.minX >= w-hCW && c.maxY < hCH) || (c.minX >= w-vCW && c.maxY < vCH):
			c.cid = 1
		case (c.maxX < hCW && c.minY >= h-hCH) || (c.maxX < vCW && c.minY >= h-vCH):
			c.cid = 2
		case (c.minX >= w-hCW && c.minY >= h-hCH) || (c.minX >= w-vCW && c.minY >= h-vCH):
			c.cid = 3
		default:
			continue
		}
		if c.area <= maxSmallArea &&
			!(maxCellArea[c.cellIdx] > maxSmallArea && c.area >= int(float64(maxCellArea[c.cellIdx])*0.20)) &&
			!(protectYellowProp && c.area > 0 && float64(c.yellowCnt)/float64(c.area) >= 0.35) {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		return
	}
	maxEdgeX, maxEdgeY := int(float64(w)*0.075), int(float64(h)*0.075)
	tinyEdgeX, tinyEdgeY := max(12, int(float64(w)*0.03)), max(12, int(float64(h)*0.03))
	chainGapX, chainGapY := max(18, int(float64(w)*0.04)), max(14, int(float64(h)*0.035))
	cornerDist := func(c fgComp) (int, int) {
		dx, dy := c.minX, c.minY
		if c.cid == 1 || c.cid == 3 {
			dx = (w - 1) - c.maxX
		}
		if c.cid == 2 || c.cid == 3 {
			dy = (h - 1) - c.maxY
		}
		return dx, dy
	}
	remove, queue := make([]bool, len(cands)), make([]int, 0, len(cands))
	for i, c := range cands {
		if dx, dy := cornerDist(c); dx <= maxEdgeX && dy <= maxEdgeY {
			remove[i], queue = true, append(queue, i)
		}
	}
	for head := 0; head < len(queue); head++ {
		a := cands[queue[head]]
		for j, b := range cands {
			if !remove[j] && a.cid == b.cid && max(0, max(b.minX-a.maxX, a.minX-b.maxX)) <= chainGapX && max(0, max(b.minY-a.maxY, a.minY-b.maxY)) <= chainGapY {
				remove[j], queue = true, append(queue, j)
			}
		}
	}
	for i, c := range cands {
		if !remove[i] && c.area <= 32 {
			if dx, dy := cornerDist(c); dx <= tinyEdgeX && dy <= tinyEdgeY {
				remove[i] = true
			}
		}
		if remove[i] {
			for k := c.start; k < c.end; k++ {
				bgMask[flatPixels[k]] = true
			}
		}
	}
}

func stripSolidBackgroundCanvas(img *image.NRGBA) (work *image.NRGBA, hadAlpha bool, stripped bool, dominantHex string, messy bool) {
	return stripSolidBackgroundCanvasOpts(img, 1, 1, false)
}

func stripSolidBackgroundCanvasOpts(img *image.NRGBA, cols, rows int, protectYellowProp bool) (work *image.NRGBA, hadAlpha bool, stripped bool, dominantHex string, messy bool) {
	if img == nil {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1)), false, false, "#3c6117", false
	}
	src := toNRGBA(img)
	if HasAlphaTransparency(src) {
		return src, true, false, dominantColorHex(src), false
	}
	if IsMessyRealPhoto(src) {
		return src, false, false, dominantColorHex(src), true
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	br, bg, bb := sampleMiddleEdgeBgMedian(src)

	isMagenta := br >= 165 && bb >= 105 && (math.Min(br, bb)-bg) >= 65 && (br-bg) >= 90
	isGreen := !isMagenta && bg >= 150 && (bg-math.Max(br, bb)) >= 65
	isBlue := !isMagenta && !isGreen && bb >= 155 && (bb-math.Max(br, bg)) >= 65
	isChromaKey := isMagenta || isGreen || isBlue

	tol := 40.0
	switch {
	case isMagenta:
		tol = 98.0
	case isGreen:
		tol = 92.0
	case isBlue:
		tol = 90.0
	}
	tolSq := tol * tol
	const (
		magentaShadowMaxDistSq = 155.0 * 155.0
		primaryPairBlockSq     = 34.0 * 34.0
		shadowPairMaxSq        = 32.0 * 32.0
	)

	bgChroma := math.Max(br, math.Max(bg, bb)) - math.Min(br, math.Min(bg, bb))
	bgGreenTinted := !isChromaKey && bg >= br+6.0 && bg >= bb+6.0
	bgBlueTinted := !isChromaKey && !bgGreenTinted && bb >= br+6.0 && bb >= bg+6.0
	bgRedTinted := !isChromaKey && !bgGreenTinted && !bgBlueTinted && br >= bg+6.0 && br >= bb+6.0

	matchesPrimaryTint := func(p int) bool {
		r, g, b := pxRGB(src, p)
		switch {
		case bgGreenTinted:
			return g >= r+1.0 && g >= b-2.0
		case bgBlueTinted:
			return b >= r+1.0 && b >= g-2.0
		case bgRedTinted:
			return r >= g+1.0 && r >= b-2.0
		default:
			return true
		}
	}
	distSq := func(p int) float64 {
		r, g, b := pxRGB(src, p)
		return rgbDistSq(r, g, b, br, bg, bb)
	}
	pairDistSq := func(p1, p2 int) float64 {
		r1, g1, b1 := pxRGB(src, p1)
		r2, g2, b2 := pxRGB(src, p2)
		return rgbDistSq(r1, g1, b1, r2, g2, b2)
	}
	isMagentaDarkCastShadow := func(p int, d2 float64) bool {
		if !isMagenta || d2 > magentaShadowMaxDistSq {
			return false
		}
		r, g, b := pxRGB(src, p)
		return r >= 120 && b >= 75 && (math.Min(r, b)-g) >= 55
	}

	bgMask, q := make([]bool, w*h), make([]int, 0, (w+h)*2)
	walkBorder(w, h, func(x, y int) {
		if idx := y*w + x; !bgMask[idx] {
			p := y*src.Stride + x*4
			if d2 := distSq(p); (d2 <= tolSq && matchesPrimaryTint(p)) || isMagentaDarkCastShadow(p, d2) {
				bgMask[idx], q = true, append(q, idx)
			}
		}
	})
	q = floodBgMask4(w, src.Stride, 0, 0, w, h, bgMask, q, func(cp, np int) bool {
		d2 := distSq(np)
		if isMagenta {
			return d2 <= tolSq || isMagentaDarkCastShadow(np, d2)
		}
		return d2 <= tolSq && matchesPrimaryTint(np) && (isChromaKey || pairDistSq(cp, np) <= primaryPairBlockSq)
	})

	if isMagenta {
		gCols, gRows, hq := max(1, cols), max(1, rows), make([]int, 0, 64)
		for gr := 0; gr < gRows; gr++ {
			cellY0, cellY1 := gr*h/gRows, (gr+1)*h/gRows
			for gc := 0; gc < gCols; gc++ {
				cellX0, cellX1 := gc*w/gCols, (gc+1)*w/gCols
				if cellX1-cellX0 <= 4 || cellY1-cellY0 <= 16 {
					continue
				}
				comps, _, maxArea := scanFgComponents(src, bgMask, cellX0, cellY0, cellX1, cellY1, false, false)
				if maxArea == 0 {
					continue
				}
				minCatY, maxCatY, areaFloor := cellY1, -1, max(32, int(float64(maxArea)*0.30))
				for _, comp := range comps {
					if comp.area >= areaFloor {
						minCatY, maxCatY = min(minCatY, comp.minY), max(maxCatY, comp.maxY)
					}
				}
				if maxCatY <= minCatY+16 {
					continue
				}
				xStart, xEnd := max(1, cellX0), min(w-1, cellX1)
				yStart, yEnd := max(1, max(cellY0, minCatY+int(float64(maxCatY-minCatY)*0.62))), min(h-1, cellY1)
				hq = hq[:0]
				for y := yStart; y < yEnd; y++ {
					for x := xStart; x < xEnd; x++ {
						if idx := y*w + x; !bgMask[idx] {
							r, g, b := pxRGB(src, y*src.Stride+x*4)
							if r >= 165 && b >= 105 && (math.Min(r, b)-g) >= 75 && (r-g) >= 95 {
								bgMask[idx], hq = true, append(hq, idx)
							}
						}
					}
				}
				hq = floodBgMask4(w, src.Stride, xStart, yStart, xEnd, yEnd, bgMask, hq, func(_, np int) bool {
					d2 := distSq(np)
					return d2 <= tolSq || isMagentaDarkCastShadow(np, d2)
				})
			}
		}
	}

	if !isChromaKey {
		bgLum, bgHue := 0.299*br+0.587*bg+0.114*bb, rgbHueDeg(br, bg, bb)
		lumMin, lumMax := bgLum*0.36, bgLum+10.0
		matchesShadowHue := func(r, g, b float64) bool {
			span := math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
			if bgChroma < 8.0 {
				return span <= 14.0
			}
			if span < 2.0 {
				return false
			}
			hd := circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue)
			switch {
			case bg >= br && bg >= bb:
				return g >= r+1.0 && g >= b+5.0 && hd <= 48.0
			case bb >= br && bb >= bg:
				return b >= r+1.0 && b >= g+1.0 && hd <= 32.0
			default:
				return r >= g+2.0 && r >= b+1.0 && hd <= 22.0
			}
		}
		sq := make([]int, 0, len(q)/2+16)
		for i, isBg := range bgMask {
			if isBg {
				for _, d := range dirs4 {
					if nx, ny := i%w+d[0], i/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h && !bgMask[ny*w+nx] {
						sq = append(sq, i)
						break
					}
				}
			}
		}
		floodBgMask4(w, src.Stride, 0, 0, w, h, bgMask, sq, func(cp, np int) bool {
			if pairDistSq(cp, np) > shadowPairMaxSq {
				return false
			}
			r, g, b := pxRGB(src, np)
			lum := 0.299*r + 0.587*g + 0.114*b
			return lum >= lumMin && lum <= lumMax && matchesShadowHue(r, g, b)
		})
	}

	stripCornerWatermarkComponents(src, bgMask, cols, rows, protectYellowProp)

	maxRing := uint8(2)
	if isMagenta {
		maxRing = 4
	}
	work, ring, opaque := image.NewNRGBA(image.Rect(0, 0, w, h)), make([]uint8, w*h), 0
	copy(work.Pix, src.Pix)
	for i, isBg := range bgMask {
		if isBg {
			p := (i/w)*work.Stride + (i%w)*4
			clear(work.Pix[p : p+4])
		} else {
			opaque++
		}
	}
	if opaque < max(1, (w*h)/50) {
		return src, false, false, dominantColorHex(src), false
	}
	for pass := uint8(1); pass <= maxRing; pass++ {
		for i, isBg := range bgMask {
			if !isBg && ring[i] == 0 {
				for _, d := range dirs4 {
					if nx, ny := i%w+d[0], i/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h {
						if ni := ny*w + nx; (pass == 1 && bgMask[ni]) || (pass > 1 && ring[ni] == pass-1) {
							ring[i] = pass
							break
						}
					}
				}
			}
		}
	}

	bgHue, dR, dB := rgbHueDeg(br, bg, bb), math.Max(1.0, br-bg), math.Max(1.0, bb-bg)
	isSoftGreenish := !isChromaKey && bg > br+6.0 && bg > bb+6.0
	magRingStrength := [5]float64{1, 1, 1, 0.92, 0.65}

	for i, isBg := range bgMask {
		if isBg {
			continue
		}
		p, rv := (i/w)*work.Stride+(i%w)*4, ring[i]
		if rv == 0 {
			work.Pix[p+3] = 255
			continue
		}
		r, g, b := pxRGB(work, p)
		dist := math.Sqrt(distSq(p))
		alpha1 := clampFloat((dist-tol*0.32)/math.Max(14.0, tol*0.85), 0.18, 1.0)
		if isMagenta {
			alpha := 1.0
			switch rv {
			case 1:
				alpha = alpha1
				if math.Max(r, math.Max(g, b))-math.Min(r, math.Min(g, b)) >= 40.0 && circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue) <= 38.0 {
					tLeak := math.Min(1.0, math.Max((r-g)/dR, (b-g)/dB))
					alpha = math.Min(alpha, clampFloat(1.0-tLeak*1.15, 0.08, 0.85))
				}
				if alpha < 0.14 {
					clear(work.Pix[p : p+4])
					continue
				}
			case 2:
				alpha = clampFloat((dist-tol*0.25)/math.Max(18.0, tol*0.85), 0.55, 1.0)
			}
			cr, cg, cb := r, g, b
			if rv <= 2 && alpha < 0.99 {
				cr, cg, cb = unmixBgRGB(r, g, b, br, bg, bb, math.Max(0.32, alpha))
			}
			strength := magRingStrength[rv]
			if circularHueDiffDeg(rgbHueDeg(cr, cg, cb), bgHue) <= 52.0 && cr > cg+4.0 && cb >= cg-14.0 {
				capVal := 0.0
				if rv >= 3 {
					capVal = 4.0
				}
				rmR, rmB := math.Max(0, (cr-cg)-capVal)*strength, math.Max(0, (cb-cg)-capVal)*strength
				cr, cb = clampFloat(cr-rmR, 0, 255), clampFloat(cb-rmB, 0, 255)
				if cg > 110.0 {
					cg = clampFloat(cg+(rmR*0.16+rmB*0.10)*clampFloat((cg-110.0)/70.0, 0, 1), 0, 255)
				}
			} else if math.Min(cr, cb) > cg+4.0 {
				sp := (math.Min(cr, cb) - (cg + 4.0)) * strength
				cr, cb, cg = clampFloat(cr-sp, 0, 255), clampFloat(cb-sp, 0, 255), clampFloat(cg+sp*0.25, 0, 255)
			}
			setPixRGBA(work.Pix, p, cr, cg, cb, alpha*255)
			continue
		}

		alpha := alpha1
		if rv == 2 {
			alpha = math.Max(0.72, alpha)
		}
		cr, cg, cb := unmixBgRGB(r, g, b, br, bg, bb, math.Max(0.30, alpha))
		switch {
		case isGreen:
			despillChannel(&cg, &cr, &cb, 6.0, 1.0, 0.35)
		case isBlue:
			despillChannel(&cb, &cr, &cg, 6.0, 1.0, 0.30)
		case isSoftGreenish:
			despillChannel(&cg, &cr, &cb, 8.0, 0.65, 0.25)
		}
		setPixRGBA(work.Pix, p, cr, cg, cb, alpha*255)
	}
	return work, false, true, dominantColorHex(work), false
}

func StripSolidBackground(img *image.NRGBA) (out *image.NRGBA, hadAlpha bool, stripped bool, dominantHex string, messy bool) {
	work, hadAlpha, stripped, domHex, messy := stripSolidBackgroundCanvas(img)
	if messy || (!hadAlpha && !stripped) {
		return work, hadAlpha, stripped, domHex, messy
	}
	c := cropTightFootAligned(work)
	return c, hadAlpha, stripped, dominantColorHex(c), false
}

func findOpaqueBoundsInRect(im *image.NRGBA, sub image.Rectangle, alphaMin uint8) (image.Rectangle, bool) {
	if im == nil {
		return image.Rectangle{}, false
	}
	r := sub.Intersect(im.Bounds())
	if r.Empty() {
		return image.Rectangle{}, false
	}
	x0, y0, x1, y1 := r.Max.X, r.Max.Y, r.Min.X-1, r.Min.Y-1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := y * im.Stride
		for x := r.Min.X; x < r.Max.X; x++ {
			if im.Pix[row+x*4+3] > alphaMin {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < x0 || y1 < y0 {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1+1, y1+1), true
}

func cropTightFootAligned(im *image.NRGBA) *image.NRGBA {
	bb, ok := findOpaqueBoundsInRect(im, im.Bounds(), 16)
	if !ok {
		return im
	}
	bw, bh := bb.Dx(), bb.Dy()
	sp, tp, bp := max(6, bw/16), max(8, bh/14), max(4, bh/36)
	dst := image.NewNRGBA(image.Rect(0, 0, bw+sp*2, bh+tp+bp))
	xdraw.Draw(dst, image.Rect(sp, tp, sp+bw, tp+bh), im, bb.Min, xdraw.Src)
	return dst
}

func dominantColorHex(im *image.NRGBA) string {
	var sr, sg, sb, cnt float64
	walkSampleGrid(im, 28, func(p int) {
		if im.Pix[p+3] > 180 {
			r, g, b := pxRGB(im, p)
			sr, sg, sb, cnt = sr+r, sg+g, sb+b, cnt+1
		}
	})
	if cnt < 1 {
		return "#3c6117"
	}
	cb := func(v float64) int { return clampInt(int(math.Round(v/cnt)), 18, 238) }
	return fmt.Sprintf("#%02x%02x%02x", cb(sr), cb(sg), cb(sb))
}
