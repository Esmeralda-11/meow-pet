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
	var pts [][3]float64
	jumps, edges, sx, sy := 0, 0, maxInt(1, w/64), maxInt(1, h/64)
	scan := func(x0, y0, dx, dy, n int) {
		var prev [3]float64
		for i := 0; i < n; i++ {
			p := (y0+i*dy)*img.Stride + (x0+i*dx)*4
			c := [3]float64{float64(img.Pix[p]), float64(img.Pix[p+1]), float64(img.Pix[p+2])}
			pts = append(pts, c)
			if i > 0 {
				edges++
				if math.Abs(c[0]-prev[0])+math.Abs(c[1]-prev[1])+math.Abs(c[2]-prev[2]) > 36 {
					jumps++
				}
			}
			prev = c
		}
	}
	scan(0, 0, sx, 0, (w+sx-1)/sx)
	scan(0, h-1, sx, 0, (w+sx-1)/sx)
	scan(0, 0, 0, sy, (h+sy-1)/sy)
	scan(w-1, 0, 0, sy, (h+sy-1)/sy)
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

func stripSolidBackgroundCanvas(img *image.NRGBA) (work *image.NRGBA, hadAlpha bool, stripped bool, dominantHex string, messy bool) {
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
	var br, bg, bb, cnt float64
	pad := clampInt(minInt(w, h)/20, 1, 8)
	for _, c := range [][2]int{{0, 0}, {w - pad, 0}, {0, h - pad}, {w - pad, h - pad}} {
		for dy := 0; dy < pad; dy++ {
			for dx := 0; dx < pad; dx++ {
				p := clampInt(c[1]+dy, 0, h-1)*src.Stride + clampInt(c[0]+dx, 0, w-1)*4
				br, bg, bb, cnt = br+float64(src.Pix[p]), bg+float64(src.Pix[p+1]), bb+float64(src.Pix[p+2]), cnt+1
			}
		}
	}
	br, bg, bb = br/cnt, bg/cnt, bb/cnt

	isMagenta := br >= 165 && bb >= 165 && (math.Min(br, bb)-bg) >= 75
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

	bgMask, q := make([]bool, w*h), make([]int, 0, (w+h)*2)
	tryPushSeed := func(x, y int) {
		p := y*src.Stride + x*4
		if idx := y*w + x; !bgMask[idx] && distSq(p) <= tolSq && matchesPrimaryTint(p) {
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
			if distSq(np) > tolSq {
				continue
			}
			if !matchesPrimaryTint(np) {
				continue
			}
			if !isChromaKey && pairDistSq(cp, np) > primaryPairBlockSq {
				continue
			}
			bgMask[nIdx], q = true, append(q, nIdx)
		}
	}

	// 纯品红（#FF00FF）下肢封闭镂空兜底：仅作用于主体下半段腿爪间隙（>= 62% 高度），既清理双爪合拢围出的品红三角，又严守上半身猫眼/配饰防镂空硬底线
	if isMagenta {
		minCatY, maxCatY := h, -1
		for y := 0; y < h; y++ {
			rowOff := y * w
			for x := 0; x < w; x++ {
				if !bgMask[rowOff+x] {
					if y < minCatY {
						minCatY = y
					}
					if y > maxCatY {
						maxCatY = y
					}
				}
			}
		}
		if maxCatY > minCatY+16 {
			legZoneTop := minCatY + int(float64(maxCatY-minCatY)*0.62)
			hq := make([]int, 0, 64)
			for y := maxInt(1, legZoneTop); y < h-1; y++ {
				row := y * src.Stride
				for x := 1; x < w-1; x++ {
					idx := y*w + x
					if bgMask[idx] {
						continue
					}
					p := row + x*4
					r, g, b := float64(src.Pix[p]), float64(src.Pix[p+1]), float64(src.Pix[p+2])
					if r >= 175 && b >= 175 && (math.Min(r, b)-g) >= 95 && math.Abs(r-b) <= 45 {
						bgMask[idx] = true
						hq = append(hq, idx)
					}
				}
			}
			for hd := 0; hd < len(hq); hd++ {
				cx, cy := hq[hd]%w, hq[hd]/w
				for _, d := range dirs {
					nx, ny := cx+d[0], cy+d[1]
					if nx <= 0 || nx >= w-1 || ny < legZoneTop || ny >= h-1 {
						continue
					}
					nIdx := ny*w + nx
					if bgMask[nIdx] {
						continue
					}
					np := ny*src.Stride + nx*4
					if distSq(np) <= tolSq {
						bgMask[nIdx] = true
						hq = append(hq, nIdx)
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

	work, ring, opaque := image.NewNRGBA(image.Rect(0, 0, w, h)), make([]uint8, w*h), 0
	copy(work.Pix, src.Pix)
	for pass := uint8(1); pass <= 2; pass++ {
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
					if ni := ny*w + nx; (pass == 1 && bgMask[ni]) || (pass == 2 && ring[ni] == 1) {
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
		alpha := clampFloat((math.Sqrt(distSq(p))-tol*0.32)/math.Max(14.0, tol*0.85), 0.18, 1.0)
		if rv == 2 {
			alpha = math.Max(0.72, alpha)
		}
		af := math.Max(0.30, alpha)
		cr := clampFloat((r-(1-af)*br)/af, 0, 255)
		cg := clampFloat((g-(1-af)*bg)/af, 0, 255)
		cb := clampFloat((b-(1-af)*bb)/af, 0, 255)
		switch {
		case isMagenta:
			if minRB := math.Min(cr, cb); minRB > cg+6.0 {
				sp := minRB - (cg + 6.0)
				cr = clampFloat(cr-sp, 0, 255)
				cb = clampFloat(cb-sp, 0, 255)
				cg = clampFloat(cg+sp*0.30, 0, 255)
			}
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
