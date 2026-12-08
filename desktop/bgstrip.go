package main

import (
	"errors"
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
	isGreen := bg >= 150 && (bg-math.Max(br, bb)) >= 65
	tol := 46.0
	if isGreen {
		tol = 92.0
	}
	tolSq := tol * tol
	distSq := func(p int) float64 {
		dr, dg, db := float64(src.Pix[p])-br, float64(src.Pix[p+1])-bg, float64(src.Pix[p+2])-bb
		return dr*dr + dg*dg + db*db
	}
	bgMask, q := make([]bool, w*h), make([]int, 0, (w+h)*2)
	tryPush := func(x, y int) {
		if idx := y*w + x; !bgMask[idx] && distSq(y*src.Stride+x*4) <= tolSq {
			bgMask[idx], q = true, append(q, idx)
		}
	}
	for x := 0; x < w; x++ {
		tryPush(x, 0)
		tryPush(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		tryPush(0, y)
		tryPush(w-1, y)
	}
	dirs := [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	for hd := 0; hd < len(q); hd++ {
		for _, d := range dirs {
			if nx, ny := q[hd]%w+d[0], q[hd]/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h {
				tryPush(nx, ny)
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
	for i, rv := range ring {
		if rv == 0 {
			continue
		}
		p := (i/w)*work.Stride + (i%w)*4
		r, g, b := float64(work.Pix[p]), float64(work.Pix[p+1]), float64(work.Pix[p+2])
		alpha := clampFloat((math.Sqrt(distSq(p))-tol*0.32)/math.Max(14.0, tol*0.85), 0.18, 1.0)
		if rv == 2 {
			alpha = math.Max(0.72, alpha)
		}
		af := math.Max(0.30, alpha)
		cr, cg, cb := clampFloat((r-(1-af)*br)/af, 0, 255), clampFloat((g-(1-af)*bg)/af, 0, 255), clampFloat((b-(1-af)*bb)/af, 0, 255)
		if isGreen {
			if capG := math.Max(cr, cb) + 6.0; cg > capG {
				sp := cg - capG
				cg, cr, cb = capG, clampFloat(cr+sp*0.35, 0, 255), clampFloat(cb+sp*0.35, 0, 255)
			}
		}
		work.Pix[p], work.Pix[p+1], work.Pix[p+2], work.Pix[p+3] = uint8(math.Round(cr)), uint8(math.Round(cg)), uint8(math.Round(cb)), uint8(math.Round(alpha*255))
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

func findProjectionValleySplit(proj []int, total int) int {
	if total <= 2 {
		return maxInt(1, total/2)
	}
	lo := clampInt(int(math.Round(float64(total)*0.32)), 1, total-2)
	hi := clampInt(int(math.Round(float64(total)*0.68)), lo, total-1)
	mid := float64(total) * 0.5

	// 优先寻找 [32%..68%] 内完全无像素的最宽缝隙区间，取区间中心作为防切耳安全切线
	bestZeroStart, bestZeroEnd, bestZeroLen := -1, -1, 0
	bestZeroDist := math.MaxFloat64
	runStart := -1
	for i := lo; i <= hi+1; i++ {
		isZero := i <= hi && proj[i] == 0
		if isZero {
			if runStart < 0 {
				runStart = i
			}
			continue
		}
		if runStart >= 0 {
			runEnd := i - 1
			runLen := runEnd - runStart + 1
			dist := math.Abs(float64(runStart+runEnd)*0.5 - mid)
			if runLen > bestZeroLen || (runLen == bestZeroLen && dist < bestZeroDist) {
				bestZeroStart, bestZeroEnd, bestZeroLen, bestZeroDist = runStart, runEnd, runLen, dist
			}
			runStart = -1
		}
	}
	if bestZeroLen > 0 {
		return clampInt((bestZeroStart+bestZeroEnd+1)/2, lo, hi)
	}

	// 若不存在绝对零缝隙，在滑动平滑窗口下取最小投影谷底
	rad := clampInt(total/64, 1, 6)
	bestIdx := clampInt(total/2, lo, hi)
	bestSum := int(^uint(0) >> 1)
	bestDist := math.MaxFloat64
	for i := lo; i <= hi; i++ {
		sum := 0
		for d := -rad; d <= rad; d++ {
			sum += proj[clampInt(i+d, 0, total-1)]
		}
		dist := math.Abs(float64(i) - mid)
		if sum < bestSum || (sum == bestSum && dist < bestDist) {
			bestSum, bestDist, bestIdx = sum, dist, i
		}
	}
	return bestIdx
}

// SliceBatch2x2 执行「纯色底边界泛洪去底 + [32%..68%] 最小投影谷底防切耳十字切分 + 统一视觉比例与脚底基线对齐」输出 4 张 192×208 透明帧。
func SliceBatch2x2(img *image.NRGBA) (cells [4]*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	for i := range cells {
		cells[i] = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
	if img == nil || img.Bounds().Dx() < 4 || img.Bounds().Dy() < 4 {
		return cells, false, false, false, "#3c6117"
	}
	work, hadAlpha, stripped, domHex, messy := stripSolidBackgroundCanvas(img)
	if messy {
		return cells, false, false, true, domHex
	}

	w, h := work.Bounds().Dx(), work.Bounds().Dy()
	colProj := make([]int, w)
	rowProj := make([]int, h)
	for y := 0; y < h; y++ {
		row := y * work.Stride
		for x := 0; x < w; x++ {
			if a := work.Pix[row+x*4+3]; a > 18 {
				v := int(a)
				colProj[x] += v
				rowProj[y] += v
			}
		}
	}

	splitX := findProjectionValleySplit(colProj, w)
	splitY := findProjectionValleySplit(rowProj, h)
	quads := [4]image.Rectangle{
		image.Rect(0, 0, splitX, splitY),
		image.Rect(splitX, 0, w, splitY),
		image.Rect(0, splitY, splitX, h),
		image.Rect(splitX, splitY, w, h),
	}

	var bboxes [4]image.Rectangle
	var hasBox [4]bool
	maxBW, maxBH := 1, 1
	for i, q := range quads {
		if bb, ok := findOpaqueBoundsInRect(work, q, 18); ok {
			bboxes[i], hasBox[i] = bb, true
			if bb.Dx() > maxBW {
				maxBW = bb.Dx()
			}
			if bb.Dy() > maxBH {
				maxBH = bb.Dy()
			}
		}
	}

	const maxFitW = 172.0
	const maxFitH = 188.0
	unifiedScale := math.Min(maxFitW/float64(maxBW), maxFitH/float64(maxBH))

	for i := 0; i < 4; i++ {
		if !hasBox[i] {
			continue
		}
		bb := bboxes[i]
		dw := clampInt(int(math.Round(float64(bb.Dx())*unifiedScale)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*unifiedScale)), 1, FootBaselineY)
		dstX := (StandardCellW - dw) / 2
		dstY := FootBaselineY - dh
		xdraw.CatmullRom.Scale(cells[i], image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
	}

	if hasBox[0] {
		domHex = dominantColorHex(cells[0])
	}
	return cells, hadAlpha, stripped, false, domHex
}

// TransformSingleCell 执行单格精修：可选静默去纯色底、比例缩放（0.60..1.50）、水平翻转、偏移（-64..64），以脚底为锚点居中输出 192×208 透明帧。
func TransformSingleCell(img *image.NRGBA, dx, dy int, scale float64, flipX, stripBg bool) (*image.NRGBA, bool, error) {
	if img == nil || img.Bounds().Dx() < 1 || img.Bounds().Dy() < 1 {
		return nil, false, errors.New("缺少有效单帧图片")
	}
	work := toNRGBA(img)
	if stripBg {
		var messy bool
		work, _, _, _, messy = stripSolidBackgroundCanvas(work)
		if messy {
			return work, true, nil
		}
	}
	if scale == 0 {
		scale = 1.0
	} else {
		scale = clampFloat(scale, 0.60, 1.50)
	}
	dx = clampInt(dx, -64, 64)
	dy = clampInt(dy, -64, 64)

	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	bb, ok := findOpaqueBoundsInRect(work, work.Bounds(), 18)
	if !ok {
		return dst, false, nil
	}

	crop := image.NewNRGBA(image.Rect(0, 0, bb.Dx(), bb.Dy()))
	xdraw.Draw(crop, crop.Bounds(), work, bb.Min, xdraw.Src)
	if flipX {
		flipHorizontalNRGBA(crop)
	}

	baseFit := 1.0
	if work.Bounds().Dx() != StandardCellW || work.Bounds().Dy() != StandardCellH || bb.Dx() > 184 || bb.Dy() > 200 {
		baseFit = math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
	}
	dw := maxInt(1, int(math.Round(float64(bb.Dx())*baseFit*scale)))
	dh := maxInt(1, int(math.Round(float64(bb.Dy())*baseFit*scale)))
	footY := FootBaselineY + dy
	dstX := (StandardCellW-dw)/2 + dx
	dstY := footY - dh
	xdraw.CatmullRom.Scale(dst, image.Rect(dstX, dstY, dstX+dw, dstY+dh), crop, crop.Bounds(), xdraw.Over, nil)
	return dst, false, nil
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
