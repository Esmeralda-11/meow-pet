package main

import (
	"fmt"
	"image"
	"math"
	"sort"

	xdraw "golang.org/x/image/draw"
)

func toNRGBA(src image.Image) *image.NRGBA {
	if im, ok := src.(*image.NRGBA); ok && im.Rect.Min == (image.Point{}) {
		return im
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func HasAlphaTransparency(img *image.NRGBA) bool {
	if img == nil || img.Bounds().Dx() < 2 || img.Bounds().Dy() < 2 {
		return false
	}
	w, h, totB, transB := img.Bounds().Dx(), img.Bounds().Dy(), 0, 0
	for x := 0; x < w; x++ {
		totB += 2
		if img.Pix[x*4+3] < 240 {
			transB++
		}
		if img.Pix[(h-1)*img.Stride+x*4+3] < 240 {
			transB++
		}
	}
	for y := 1; y < h-1; y++ {
		totB += 2
		if img.Pix[y*img.Stride+3] < 240 {
			transB++
		}
		if img.Pix[y*img.Stride+(w-1)*4+3] < 240 {
			transB++
		}
	}
	if totB > 0 && float64(transB)/float64(totB) >= 0.08 {
		return true
	}
	transAll, total, step := 0, 0, maxInt(1, minInt(w, h)/48)
	for y := 0; y < h; y += step {
		for x := 0; x < w; x += step {
			total++
			if img.Pix[y*img.Stride+x*4+3] < 200 {
				transAll++
			}
		}
	}
	return total > 0 && float64(transAll)/float64(total) >= 0.05
}

func IsMessyRealPhoto(img *image.NRGBA) bool {
	if img == nil || HasAlphaTransparency(img) || img.Bounds().Dx() < 12 || img.Bounds().Dy() < 12 {
		return false
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	x0, x1 := 0, w-1
	if w >= 40 {
		mx := int(float64(w) * 0.15)
		x0, x1 = mx, w-1-mx
	}
	y0, y1 := 0, h-1
	if h >= 40 {
		my := int(float64(h) * 0.15)
		y0, y1 = my, h-1-my
	}
	spanX := maxInt(1, x1-x0+1)
	spanY := maxInt(1, y1-y0+1)
	sx, sy := maxInt(1, spanX/64), maxInt(1, spanY/64)

	var pts [][3]float64
	jumps, edges := 0, 0
	scanHoriz := func(y int) {
		var prev [3]float64
		first := true
		for x := x0; x <= x1; x += sx {
			p := y*img.Stride + x*4
			c := [3]float64{float64(img.Pix[p]), float64(img.Pix[p+1]), float64(img.Pix[p+2])}
			pts = append(pts, c)
			if !first {
				edges++
				if math.Abs(c[0]-prev[0])+math.Abs(c[1]-prev[1])+math.Abs(c[2]-prev[2]) > 36 {
					jumps++
				}
			}
			prev, first = c, false
		}
	}
	scanVert := func(x int) {
		var prev [3]float64
		first := true
		for y := y0; y <= y1; y += sy {
			p := y*img.Stride + x*4
			c := [3]float64{float64(img.Pix[p]), float64(img.Pix[p+1]), float64(img.Pix[p+2])}
			pts = append(pts, c)
			if !first {
				edges++
				if math.Abs(c[0]-prev[0])+math.Abs(c[1]-prev[1])+math.Abs(c[2]-prev[2]) > 36 {
					jumps++
				}
			}
			prev, first = c, false
		}
	}
	scanHoriz(0)
	scanHoriz(h - 1)
	scanVert(0)
	scanVert(w - 1)

	var mr, mg, mb float64
	for _, c := range pts {
		mr, mg, mb = mr+c[0], mg+c[1], mb+c[2]
	}
	inv := 1.0 / float64(maxInt(1, len(pts)))
	mr, mg, mb = mr*inv, mg*inv, mb*inv
	dists := make([]float64, len(pts))
	for i, c := range pts {
		dists[i] = math.Sqrt((c[0]-mr)*(c[0]-mr) + (c[1]-mg)*(c[1]-mg) + (c[2]-mb)*(c[2]-mb))
	}
	sort.Float64s(dists)
	p85, jr := dists[(len(dists)*85)/100], float64(jumps)/float64(maxInt(1, edges))
	return p85 > 44.0 || (p85 > 26.0 && jr > 0.14) || jr > 0.25
}

func rgbHueDeg(r, g, b float64) float64 {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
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
	if diff > 180.0 {
		diff = 360.0 - diff
	}
	return diff
}

func medianChannelFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sort.Float64s(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return vals[mid]
	}
	return 0.5 * (vals[mid-1] + vals[mid])
}

func sampleMiddleEdgeBgMedian(src *image.NRGBA) (float64, float64, float64) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	inset := 0
	if minInt(w, h) >= 6 {
		inset = clampInt(minInt(w, h)/120, 1, 2)
	}
	x0, x1 := inset, maxInt(inset, w-1-inset)
	if w >= 40 {
		mx := int(float64(w) * 0.15)
		x0, x1 = mx, w-1-mx
	}
	y0, y1 := inset, maxInt(inset, h-1-inset)
	if h >= 40 {
		my := int(float64(h) * 0.15)
		y0, y1 = my, h-1-my
	}
	stepX := maxInt(1, (x1-x0+1)/48)
	stepY := maxInt(1, (y1-y0+1)/48)

	capHint := ((x1-x0)/stepX + (y1-y0)/stepY + 4) * 2
	rs := make([]float64, 0, capHint)
	gs := make([]float64, 0, capHint)
	bs := make([]float64, 0, capHint)
	pushPx := func(x, y int) {
		p := clampInt(y, 0, h-1)*src.Stride + clampInt(x, 0, w-1)*4
		rs = append(rs, float64(src.Pix[p]))
		gs = append(gs, float64(src.Pix[p+1]))
		bs = append(bs, float64(src.Pix[p+2]))
	}
	for x := x0; x <= x1; x += stepX {
		pushPx(x, inset)
		pushPx(x, h-1-inset)
	}
	for y := y0; y <= y1; y += stepY {
		pushPx(inset, y)
		pushPx(w-1-inset, y)
	}
	return medianChannelFloat(rs), medianChannelFloat(gs), medianChannelFloat(bs)
}

func stripCornerWatermarkComponents(src *image.NRGBA, bgMask []bool, cols, rows int, protectYellowProp bool) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w < 24 || h < 24 {
		return
	}
	effCols, effRows := maxInt(1, cols), maxInt(1, rows)
	cellArea := float64(w*h) / float64(effCols*effRows)
	maxSmallArea := maxInt(1, int(cellArea*0.08))

	hCornerRatio := 0.22
	hCornerW := int(float64(w) * hCornerRatio)
	hCornerH := int(float64(h) * 0.12)
	vCornerW := int(float64(w) * 0.10)
	vCornerH := int(float64(h) * 0.24)
	if (hCornerW <= 0 || hCornerH <= 0) && (vCornerW <= 0 || vCornerH <= 0) {
		return
	}

	type fgComponent struct {
		start, end             int
		area                   int
		minX, maxX, minY, maxY int
		cellIdx                int
		yellowCnt              int
	}

	visited := make([]bool, w*h)
	flatPixels := make([]int, 0, maxInt(64, (w*h)/8))
	comps := make([]fgComponent, 0, 32)
	maxCellCompArea := make([]int, effCols*effRows)
	dirs8 := [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}

	for idx, isBg := range bgMask {
		if isBg || visited[idx] {
			continue
		}
		start := len(flatPixels)
		visited[idx] = true
		flatPixels = append(flatPixels, idx)
		x0, y0 := idx%w, idx/w
		minX, maxX, minY, maxY := x0, x0, y0, y0
		yellowCnt := 0

		for hd := start; hd < len(flatPixels); hd++ {
			cur := flatPixels[hd]
			cx, cy := cur%w, cur/w
			if cx < minX {
				minX = cx
			}
			if cx > maxX {
				maxX = cx
			}
			if cy < minY {
				minY = cy
			}
			if cy > maxY {
				maxY = cy
			}
			if protectYellowProp {
				p := cy*src.Stride + cx*4
				r, g, b := float64(src.Pix[p]), float64(src.Pix[p+1]), float64(src.Pix[p+2])
				if r >= 175 && g >= 140 && b <= 125 && (math.Min(r, g)-b) >= 50 {
					yellowCnt++
				}
			}
			for _, d := range dirs8 {
				nx, ny := cx+d[0], cy+d[1]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				ni := ny*w + nx
				if !bgMask[ni] && !visited[ni] {
					visited[ni] = true
					flatPixels = append(flatPixels, ni)
				}
			}
		}

		end := len(flatPixels)
		area := end - start
		midX, midY := (minX+maxX)/2, (minY+maxY)/2
		gx := clampInt((midX*effCols)/w, 0, effCols-1)
		gy := clampInt((midY*effRows)/h, 0, effRows-1)
		cellIdx := gy*effCols + gx
		if area > maxCellCompArea[cellIdx] {
			maxCellCompArea[cellIdx] = area
		}
		comps = append(comps, fgComponent{
			start:     start,
			end:       end,
			area:      area,
			minX:      minX,
			maxX:      maxX,
			minY:      minY,
			maxY:      maxY,
			cellIdx:   cellIdx,
			yellowCnt: yellowCnt,
		})
	}

	matchOuterCorner := func(c fgComponent) int {
		if (c.maxX < hCornerW && c.maxY < hCornerH) || (c.maxX < vCornerW && c.maxY < vCornerH) {
			return 0 // TL
		}
		if (c.minX >= w-hCornerW && c.maxY < hCornerH) || (c.minX >= w-vCornerW && c.maxY < vCornerH) {
			return 1 // TR
		}
		if (c.maxX < hCornerW && c.minY >= h-hCornerH) || (c.maxX < vCornerW && c.minY >= h-vCornerH) {
			return 2 // BL
		}
		if (c.minX >= w-hCornerW && c.minY >= h-hCornerH) || (c.minX >= w-vCornerW && c.minY >= h-vCornerH) {
			return 3 // BR
		}
		return -1
	}

	var cornerCands [4][]fgComponent
	for _, c := range comps {
		cid := matchOuterCorner(c)
		if cid < 0 {
			continue
		}
		if c.area > maxSmallArea {
			continue
		}
		if mainArea := maxCellCompArea[c.cellIdx]; mainArea > maxSmallArea && c.area >= int(float64(mainArea)*0.20) {
			continue
		}
		if protectYellowProp && c.area > 0 && float64(c.yellowCnt)/float64(c.area) >= 0.35 {
			continue
		}
		cornerCands[cid] = append(cornerCands[cid], c)
	}

	maxEdgeDistX := int(float64(w) * 0.075)
	maxEdgeDistY := int(float64(h) * 0.075)
	tinyEdgeDistX := maxInt(12, int(float64(w)*0.03))
	tinyEdgeDistY := maxInt(12, int(float64(h)*0.03))
	chainGapX := maxInt(18, int(float64(w)*0.04))
	chainGapY := maxInt(14, int(float64(h)*0.035))

	compCornerDist := func(c fgComponent, cid int) (int, int) {
		switch cid {
		case 0: // TL
			return c.minX, c.minY
		case 1: // TR
			return (w - 1) - c.maxX, c.minY
		case 2: // BL
			return c.minX, (h - 1) - c.maxY
		default: // BR
			return (w - 1) - c.maxX, (h - 1) - c.maxY
		}
	}

	boxesNear := func(a, b fgComponent) bool {
		gapX := 0
		if a.maxX < b.minX {
			gapX = b.minX - a.maxX
		} else if b.maxX < a.minX {
			gapX = a.minX - b.maxX
		}
		gapY := 0
		if a.maxY < b.minY {
			gapY = b.minY - a.maxY
		} else if b.maxY < a.minY {
			gapY = a.minY - b.maxY
		}
		return gapX <= chainGapX && gapY <= chainGapY
	}

	for cid, cands := range cornerCands {
		if len(cands) == 0 {
			continue
		}
		remove := make([]bool, len(cands))
		queue := make([]int, 0, len(cands))
		for i, c := range cands {
			dx, dy := compCornerDist(c, cid)
			if dx <= maxEdgeDistX && dy <= maxEdgeDistY {
				remove[i] = true
				queue = append(queue, i)
			}
		}
		for head := 0; head < len(queue); head++ {
			cur := cands[queue[head]]
			for j, cand := range cands {
				if remove[j] {
					continue
				}
				if boxesNear(cur, cand) {
					remove[j] = true
					queue = append(queue, j)
				}
			}
		}
		for i, c := range cands {
			if !remove[i] && c.area <= 32 {
				dx, dy := compCornerDist(c, cid)
				if dx <= tinyEdgeDistX && dy <= tinyEdgeDistY {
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
	const magentaShadowMaxDistSq = 155.0 * 155.0
	const primaryPairBlockSq = 34.0 * 34.0
	const shadowPairMaxSq = 32.0 * 32.0

	bgMax := math.Max(br, math.Max(bg, bb))
	bgMin := math.Min(br, math.Min(bg, bb))
	bgChroma := bgMax - bgMin
	bgGreenTinted := !isChromaKey && bg >= br+6.0 && bg >= bb+6.0
	bgBlueTinted := !isChromaKey && !bgGreenTinted && bb >= br+6.0 && bb >= bg+6.0
	bgRedTinted := !isChromaKey && !bgGreenTinted && !bgBlueTinted && br >= bg+6.0 && br >= bb+6.0

	matchesPrimaryTint := func(p int) bool {
		r, g, b := float64(src.Pix[p]), float64(src.Pix[p+1]), float64(src.Pix[p+2])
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
		dr, dg, db := float64(src.Pix[p])-br, float64(src.Pix[p+1])-bg, float64(src.Pix[p+2])-bb
		return dr*dr + dg*dg + db*db
	}
	pairDistSq := func(p1, p2 int) float64 {
		dr := float64(src.Pix[p1]) - float64(src.Pix[p2])
		dg := float64(src.Pix[p1+1]) - float64(src.Pix[p2+1])
		db := float64(src.Pix[p1+2]) - float64(src.Pix[p2+2])
		return dr*dr + dg*dg + db*db
	}
	isMagentaDarkCastShadow := func(p int, d2 float64) bool {
		if !isMagenta || d2 > magentaShadowMaxDistSq {
			return false
		}
		r, g, b := float64(src.Pix[p]), float64(src.Pix[p+1]), float64(src.Pix[p+2])
		return r >= 120 && b >= 75 && (math.Min(r, b)-g) >= 55
	}

	bgMask, q := make([]bool, w*h), make([]int, 0, (w+h)*2)
	tryPushSeed := func(x, y int) {
		idx := y*w + x
		if bgMask[idx] {
			return
		}
		p := y*src.Stride + x*4
		d2 := distSq(p)
		if (d2 <= tolSq && matchesPrimaryTint(p)) || isMagentaDarkCastShadow(p, d2) {
			bgMask[idx], q = true, append(q, idx)
		}
	}
	for x := 0; x < w; x++ {
		tryPushSeed(x, 0)
		tryPushSeed(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		tryPushSeed(0, y)
		tryPushSeed(w-1, y)
	}
	dirs := [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	for hd := 0; hd < len(q); hd++ {
		cx, cy := q[hd]%w, q[hd]/w
		cp := cy*src.Stride + cx*4
		for _, d := range dirs {
			nx, ny := cx+d[0], cy+d[1]
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				continue
			}
			nIdx := ny*w + nx
			if bgMask[nIdx] {
				continue
			}
			np := ny*src.Stride + nx*4
			d2 := distSq(np)
			if isMagenta {
				if d2 > tolSq && !isMagentaDarkCastShadow(np, d2) {
					continue
				}
			} else {
				if d2 > tolSq || !matchesPrimaryTint(np) {
					continue
				}
				if !isChromaKey && pairDistSq(cp, np) > primaryPairBlockSq {
					continue
				}
			}
			bgMask[nIdx], q = true, append(q, nIdx)
		}
	}

	// 广域品红/玫红下肢封闭镂空兜底：按网格单格独立定位猫咪主体下半段腿爪间隙（>= 62% 高度），既清理各行双爪合拢围出的品红/玫红三角，又严守各行上半身猫眼/粉耳/粉鼻防镂空硬底线
	if isMagenta {
		gCols, gRows := maxInt(1, cols), maxInt(1, rows)
		hq := make([]int, 0, 64)
		for gr := 0; gr < gRows; gr++ {
			cellY0 := gr * h / gRows
			cellY1 := (gr + 1) * h / gRows
			for gc := 0; gc < gCols; gc++ {
				cellX0 := gc * w / gCols
				cellX1 := (gc + 1) * w / gCols
				cw, ch := cellX1-cellX0, cellY1-cellY0
				if cw <= 4 || ch <= 16 {
					continue
				}
				// 在当前格内通过 8-邻域连通域排除细小孤立角标干扰，提取主体真实上下边界
				visited := make([]bool, cw*ch)
				type cellComp struct {
					area       int
					minY, maxY int
				}
				comps := make([]cellComp, 0, 8)
				cq := make([]int, 0, 256)
				maxArea := 0
				for ly := 0; ly < ch; ly++ {
					gy := cellY0 + ly
					for lx := 0; lx < cw; lx++ {
						gx := cellX0 + lx
						lIdx := ly*cw + lx
						if visited[lIdx] || bgMask[gy*w+gx] {
							continue
						}
						visited[lIdx] = true
						cq = append(cq[:0], lIdx)
						cMinY, cMaxY := gy, gy
						for hd := 0; hd < len(cq); hd++ {
							cur := cq[hd]
							cx, cy := cur%cw, cur/cw
							gcy := cellY0 + cy
							if gcy < cMinY {
								cMinY = gcy
							}
							if gcy > cMaxY {
								cMaxY = gcy
							}
							for dy := -1; dy <= 1; dy++ {
								ny := cy + dy
								if ny < 0 || ny >= ch {
									continue
								}
								for dx := -1; dx <= 1; dx++ {
									if dx == 0 && dy == 0 {
										continue
									}
									nx := cx + dx
									if nx < 0 || nx >= cw {
										continue
									}
									nLocal := ny*cw + nx
									if visited[nLocal] || bgMask[(cellY0+ny)*w+(cellX0+nx)] {
										continue
									}
									visited[nLocal] = true
									cq = append(cq, nLocal)
								}
							}
						}
						area := len(cq)
						if area > maxArea {
							maxArea = area
						}
						comps = append(comps, cellComp{area: area, minY: cMinY, maxY: cMaxY})
					}
				}
				if maxArea == 0 {
					continue
				}
				minCatY, maxCatY := cellY1, -1
				areaFloor := maxInt(32, int(float64(maxArea)*0.30))
				for _, comp := range comps {
					if comp.area < areaFloor {
						continue
					}
					if comp.minY < minCatY {
						minCatY = comp.minY
					}
					if comp.maxY > maxCatY {
						maxCatY = comp.maxY
					}
				}
				if maxCatY <= minCatY+16 {
					continue
				}
				legZoneTop := minCatY + int(float64(maxCatY-minCatY)*0.62)
				yStart := maxInt(1, maxInt(cellY0, legZoneTop))
				yEnd := minInt(h-1, cellY1)
				xStart := maxInt(1, cellX0)
				xEnd := minInt(w-1, cellX1)
				hq = hq[:0]
				for y := yStart; y < yEnd; y++ {
					row := y * src.Stride
					for x := xStart; x < xEnd; x++ {
						idx := y*w + x
						if bgMask[idx] {
							continue
						}
						p := row + x*4
						r, g, b := float64(src.Pix[p]), float64(src.Pix[p+1]), float64(src.Pix[p+2])
						if r >= 165 && b >= 105 && (math.Min(r, b)-g) >= 75 && (r-g) >= 95 {
							bgMask[idx] = true
							hq = append(hq, idx)
						}
					}
				}
				for hd := 0; hd < len(hq); hd++ {
					cx, cy := hq[hd]%w, hq[hd]/w
					for _, d := range dirs {
						nx, ny := cx+d[0], cy+d[1]
						if nx < xStart || nx >= xEnd || ny < yStart || ny >= yEnd {
							continue
						}
						nIdx := ny*w + nx
						if bgMask[nIdx] {
							continue
						}
						np := ny*src.Stride + nx*4
						d2 := distSq(np)
						if d2 <= tolSq || isMagentaDarkCastShadow(np, d2) {
							bgMask[nIdx] = true
							hq = append(hq, nIdx)
						}
					}
				}
			}
		}
	}

	// 受控二次阴影 BFS：针对非纯色键柔色底（如浅灰绿摄影棚 #B8CCB8 或中性灰白底）底部连通地面投影
	if !isChromaKey {
		bgLum := 0.299*br + 0.587*bg + 0.114*bb
		bgHue := rgbHueDeg(br, bg, bb)
		lumMin, lumMax := bgLum*0.36, bgLum+10.0

		matchesShadowHue := func(r, g, b float64) bool {
			pMax := math.Max(r, math.Max(g, b))
			pMin := math.Min(r, math.Min(g, b))
			if bgChroma < 8.0 {
				return (pMax - pMin) <= 14.0
			}
			if (pMax - pMin) < 2.0 {
				return false
			}
			switch {
			case bg >= br && bg >= bb:
				// 绿底上的暖调橄榄色地面阴影依然保持 G>R 且显著高于 B，而棕/黑/米白猫毛 R>=G 自动豁免
				if !(g >= r+1.0 && g >= b+5.0) {
					return false
				}
				return circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue) <= 48.0
			case bb >= br && bb >= bg:
				if !(b >= r+1.0 && b >= g+1.0) {
					return false
				}
				return circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue) <= 32.0
			default:
				if !(r >= g+2.0 && r >= b+1.0) {
					return false
				}
				return circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue) <= 22.0
			}
		}

		sq := make([]int, 0, len(q)/2+16)
		for i, isBg := range bgMask {
			if !isBg {
				continue
			}
			ix, iy := i%w, i/w
			for _, d := range dirs {
				nx, ny := ix+d[0], iy+d[1]
				if nx >= 0 && nx < w && ny >= 0 && ny < h && !bgMask[ny*w+nx] {
					sq = append(sq, i)
					break
				}
			}
		}
		for hd := 0; hd < len(sq); hd++ {
			cx, cy := sq[hd]%w, sq[hd]/w
			cp := cy*src.Stride + cx*4
			for _, d := range dirs {
				nx, ny := cx+d[0], cy+d[1]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if bgMask[nIdx] {
					continue
				}
				np := ny*src.Stride + nx*4
				if pairDistSq(cp, np) > shadowPairMaxSq {
					continue
				}
				r, g, b := float64(src.Pix[np]), float64(src.Pix[np+1]), float64(src.Pix[np+2])
				lum := 0.299*r + 0.587*g + 0.114*b
				if lum < lumMin || lum > lumMax {
					continue
				}
				if !matchesShadowHue(r, g, b) {
					continue
				}
				bgMask[nIdx] = true
				sq = append(sq, nIdx)
			}
		}
	}

	// 整图四角孤立水印连通域智能清除（不盲裁，豁免与猫身相连的耳朵/尾巴及追蝴蝶模式下的明黄小蝴蝶）
	stripCornerWatermarkComponents(src, bgMask, cols, rows, protectYellowProp)

	maxRing := uint8(2)
	if isMagenta {
		maxRing = 4
	}
	work, ring, opaque := image.NewNRGBA(image.Rect(0, 0, w, h)), make([]uint8, w*h), 0
	copy(work.Pix, src.Pix)
	for pass := uint8(1); pass <= maxRing; pass++ {
		for i, isBg := range bgMask {
			if isBg {
				if pass == 1 {
					p := (i/w)*work.Stride + (i%w)*4
					clear(work.Pix[p : p+4])
				}
				continue
			}
			if pass == 1 {
				opaque++
			}
			if ring[i] != 0 {
				continue
			}
			for _, d := range dirs {
				if nx, ny := i%w+d[0], i/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h {
					if ni := ny*w + nx; (pass == 1 && bgMask[ni]) || (pass > 1 && ring[ni] == pass-1) {
						ring[i] = pass
						break
					}
				}
			}
		}
	}
	if opaque < maxInt(1, (w*h)/50) {
		return src, false, false, dominantColorHex(src), false
	}

	bgHue := rgbHueDeg(br, bg, bb)
	dR := math.Max(1.0, br-bg)
	dB := math.Max(1.0, bb-bg)
	isSoftGreenish := !isChromaKey && bg > br+6.0 && bg > bb+6.0

	for i, isBg := range bgMask {
		if isBg {
			continue
		}
		p := (i/w)*work.Stride + (i%w)*4
		rv := ring[i]
		// 防镂空硬底线：猫身内部非连通区域严禁被透明化，严格保持 A=255
		if rv == 0 {
			work.Pix[p+3] = 255
			continue
		}
		r, g, b := float64(work.Pix[p]), float64(work.Pix[p+1]), float64(work.Pix[p+2])
		if isMagenta {
			dist := math.Sqrt(distSq(p))
			var alpha float64
			switch rv {
			case 1:
				alpha = clampFloat((dist-tol*0.32)/math.Max(14.0, tol*0.85), 0.18, 1.0)
				pxMax := math.Max(r, math.Max(g, b))
				pxMin := math.Min(r, math.Min(g, b))
				if pxSat := pxMax - pxMin; pxSat >= 40.0 && circularHueDiffDeg(rgbHueDeg(r, g, b), bgHue) <= 38.0 {
					tLeak := math.Min(1.0, math.Max((r-g)/dR, (b-g)/dB))
					alpha = math.Min(alpha, clampFloat(1.0-tLeak*1.15, 0.08, 0.85))
				}
				if alpha < 0.14 {
					clear(work.Pix[p : p+4])
					continue
				}
			case 2:
				alpha = clampFloat((dist-tol*0.25)/math.Max(18.0, tol*0.85), 0.55, 1.0)
			default:
				alpha = 1.0
			}

			cr, cg, cb := r, g, b
			if rv <= 2 && alpha < 0.99 {
				af := math.Max(0.32, alpha)
				cr = clampFloat((r-(1-af)*br)/af, 0, 255)
				cg = clampFloat((g-(1-af)*bg)/af, 0, 255)
				cb = clampFloat((b-(1-af)*bb)/af, 0, 255)
			}

			inRoseSector := circularHueDiffDeg(rgbHueDeg(cr, cg, cb), bgHue) <= 52.0 && cr > cg+4.0 && cb >= cg-14.0
			inMagSector := math.Min(cr, cb) > cg+4.0
			strength := 1.0
			if rv == 3 {
				strength = 0.92
			} else if rv == 4 {
				strength = 0.65
			}
			if inRoseSector {
				capVal := 0.0
				if rv >= 3 {
					capVal = 4.0
				}
				rmR := math.Max(0, (cr-cg)-capVal) * strength
				rmB := math.Max(0, (cb-cg)-capVal) * strength
				cr = clampFloat(cr-rmR, 0, 255)
				cb = clampFloat(cb-rmB, 0, 255)
				if cg > 110.0 {
					cg = clampFloat(cg+(rmR*0.16+rmB*0.10)*clampFloat((cg-110.0)/70.0, 0, 1), 0, 255)
				}
			} else if inMagSector {
				sp := (math.Min(cr, cb) - (cg + 4.0)) * strength
				cr = clampFloat(cr-sp, 0, 255)
				cb = clampFloat(cb-sp, 0, 255)
				cg = clampFloat(cg+sp*0.25, 0, 255)
			}

			work.Pix[p] = uint8(math.Round(cr))
			work.Pix[p+1] = uint8(math.Round(cg))
			work.Pix[p+2] = uint8(math.Round(cb))
			work.Pix[p+3] = uint8(math.Round(alpha * 255))
			continue
		}

		alpha := clampFloat((math.Sqrt(distSq(p))-tol*0.32)/math.Max(14.0, tol*0.85), 0.18, 1.0)
		if rv == 2 {
			alpha = math.Max(0.72, alpha)
		}
		af := math.Max(0.30, alpha)
		cr := clampFloat((r-(1-af)*br)/af, 0, 255)
		cg := clampFloat((g-(1-af)*bg)/af, 0, 255)
		cb := clampFloat((b-(1-af)*bb)/af, 0, 255)
		switch {
		case isGreen:
			if capG := math.Max(cr, cb) + 6.0; cg > capG {
				sp := cg - capG
				cg, cr, cb = capG, clampFloat(cr+sp*0.35, 0, 255), clampFloat(cb+sp*0.35, 0, 255)
			}
		case isBlue:
			if capB := math.Max(cr, cg) + 6.0; cb > capB {
				sp := cb - capB
				cb, cr, cg = capB, clampFloat(cr+sp*0.30, 0, 255), clampFloat(cg+sp*0.30, 0, 255)
			}
		case isSoftGreenish:
			if capG := math.Max(cr, cb) + 8.0; cg > capG {
				sp := (cg - capG) * 0.65
				cg = cg - sp
				cr = clampFloat(cr+sp*0.25, 0, 255)
				cb = clampFloat(cb+sp*0.25, 0, 255)
			}
		}
		work.Pix[p] = uint8(math.Round(cr))
		work.Pix[p+1] = uint8(math.Round(cg))
		work.Pix[p+2] = uint8(math.Round(cb))
		work.Pix[p+3] = uint8(math.Round(alpha * 255))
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
				if x < x0 {
					x0 = x
				}
				if y < y0 {
					y0 = y
				}
				if x > x1 {
					x1 = x
				}
				if y > y1 {
					y1 = y
				}
			}
		}
	}
	if x1 < x0 || y1 < y0 {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1+1, y1+1), true
}

func cropTightFootAligned(im *image.NRGBA) *image.NRGBA {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	x0, y0, x1, y1 := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if im.Pix[y*im.Stride+x*4+3] > 16 {
				x0, y0, x1, y1 = minInt(x0, x), minInt(y0, y), maxInt(x1, x), maxInt(y1, y)
			}
		}
	}
	if x1 < x0 || y1 < y0 {
		return im
	}
	bw, bh := x1-x0+1, y1-y0+1
	sp, tp, bp := maxInt(6, bw/16), maxInt(8, bh/14), maxInt(4, bh/36)
	dst := image.NewNRGBA(image.Rect(0, 0, bw+sp*2, bh+tp+bp))
	xdraw.Draw(dst, image.Rect(sp, tp, sp+bw, tp+bh), im, image.Pt(x0, y0), xdraw.Src)
	return dst
}

func dominantColorHex(im *image.NRGBA) string {
	w, h, step := im.Bounds().Dx(), im.Bounds().Dy(), maxInt(1, minInt(im.Bounds().Dx(), im.Bounds().Dy())/28)
	var sr, sg, sb, cnt float64
	for y := 0; y < h; y += step {
		for x := 0; x < w; x += step {
			if p := y*im.Stride + x*4; im.Pix[p+3] > 180 {
				sr, sg, sb, cnt = sr+float64(im.Pix[p]), sg+float64(im.Pix[p+1]), sb+float64(im.Pix[p+2]), cnt+1
			}
		}
	}
	if cnt < 1 {
		return "#3c6117"
	}
	return fmt.Sprintf("#%02x%02x%02x", clampInt(int(math.Round(sr/cnt)), 18, 238), clampInt(int(math.Round(sg/cnt)), 18, 238), clampInt(int(math.Round(sb/cnt)), 18, 238))
}
