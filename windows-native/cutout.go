package main

import (
	"image"
	"math"
	"sort"
)

var (
	srgbLinLUT [256]float64
	dirs4      = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	dirs8      = [8][3]int{{-1, 0, 100}, {1, 0, 100}, {0, -1, 100}, {0, 1, 100}, {-1, -1, 71}, {1, -1, 71}, {-1, 1, 71}, {1, 1, 71}}
)

func init() {
	for i := 0; i < 256; i++ {
		if v := float64(i) / 255.0; v <= 0.04045 { srgbLinLUT[i] = v / 12.92 } else { srgbLinLUT[i] = math.Pow((v+0.055)/1.055, 2.4) }
	}
}

type labCol struct{ l, a, b float64 }
type labCluster struct{ lab labCol; r, g, b, varSq, pi float64 }

func cutoutBase64PNG(rawB64 string) ([]byte, error) {
	src, _, err := weDecodeImageFromBase64(rawB64)
	if err != nil { return nil, err }
	return weEncodePNG(smartCutoutImage(src))
}

func labRoot(t float64) float64 {
	if t > 0.00885645 { return math.Cbrt(t) }
	return 7.787037*t + 16.0/116.0
}

func rgbToLab(r, g, b uint8) labCol {
	lr, lg, lb := srgbLinLUT[r], srgbLinLUT[g], srgbLinLUT[b]
	fx := labRoot((0.4124564*lr + 0.3575761*lg + 0.1804375*lb) / 0.95047)
	fy := labRoot(0.2126729*lr + 0.7151522*lg + 0.0721750*lb)
	fz := labRoot((0.0193339*lr + 0.1191920*lg + 0.9503041*lb) / 1.08883)
	return labCol{116.0*fy - 16.0, 500.0 * (fx - fy), 200.0 * (fy - fz)}
}

func labDistSq(a, b labCol) float64 { dl, da, db := a.l-b.l, a.a-b.a, a.b-b.b; return dl*dl + da*da + db*db }

func nearestLabCluster(c labCol, pal []labCluster) (float64, labCluster) {
	bestD, best := 1e18, pal[0]
	for _, cl := range pal { if d := labDistSq(c, cl.lab); d < bestD { bestD, best = d, cl } }
	return math.Sqrt(bestD), best
}

func bfsFromBorder(w, h int, accept func(idx, prev int) bool) []bool {
	mask, q := make([]bool, w*h), make([]int, 0, (w+h)*2)
	push := func(x, y, prev int) { if idx := y*w + x; !mask[idx] && accept(idx, prev) { mask[idx], q = true, append(q, idx) } }
	for x := 0; x < w; x++ { push(x, 0, -1); push(x, h-1, -1) }
	for y := 0; y < h; y++ { push(0, y, -1); push(w-1, y, -1) }
	for hd := 0; hd < len(q); hd++ {
		for _, d := range dirs4 { if nx, ny := q[hd]%w+d[0], q[hd]/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h { push(nx, ny, q[hd]) } }
	}
	return mask
}

func collectComp4(start, w, h int, vis []bool, step func(ni, ci int) bool) []int {
	comp := []int{start}; vis[start] = true
	for hd := 0; hd < len(comp); hd++ {
		for _, d := range dirs4 {
			if nx, ny := comp[hd]%w+d[0], comp[hd]/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h {
				if ni := ny*w + nx; !vis[ni] && step(ni, comp[hd]) { vis[ni], comp = true, append(comp, ni) }
			}
		}
	}
	return comp
}

func fitLabClusters(labs []labCol, pix []uint8, stride, w int, idxs []int, wgts []float64, k int, minSepSq float64) []labCluster {
	if len(idxs) == 0 { return []labCluster{{labCol{95, 0, 0}, 245, 245, 245, 144, 1}} }
	seed0, bestW := idxs[0], -1.0
	for pos, i := range idxs { if wgts[pos] > bestW { bestW, seed0 = wgts[pos], i } }
	cls := []labCluster{{lab: labs[seed0], varSq: 144, pi: 1}}
	for len(cls) < k {
		farIdx, farScore := -1, 0.0
		for pos, i := range idxs {
			minD := 1e18
			for _, ex := range cls { if d := labDistSq(labs[i], ex.lab); d < minD { minD = d } }
			if minD >= minSepSq && minD*wgts[pos] > farScore { farScore, farIdx = minD*wgts[pos], i }
		}
		if farIdx < 0 { break }
		cls = append(cls, labCluster{lab: labs[farIdx], varSq: 144, pi: 1})
	}
	for it := 0; it < 3; it++ {
		sums, totW := make([]labCluster, len(cls)), 0.0
		for pos, i := range idxs {
			wt, c, bi, bd := wgts[pos], labs[i], 0, 1e18
			for ci := range cls { if d := labDistSq(c, cls[ci].lab); d < bd { bd, bi = d, ci } }
			s := &sums[bi]
			s.pi, s.varSq, s.lab.l, s.lab.a, s.lab.b = s.pi+wt, s.varSq+bd*wt, s.lab.l+c.l*wt, s.lab.a+c.a*wt, s.lab.b+c.b*wt
			if pix != nil { p := (i/w)*stride + (i%w)*4; s.r, s.g, s.b = s.r+float64(pix[p])*wt, s.g+float64(pix[p+1])*wt, s.b+float64(pix[p+2])*wt }
			totW += wt
		}
		next := cls[:0]
		for _, s := range sums {
			if s.pi > 1e-4 { next = append(next, labCluster{labCol{s.lab.l / s.pi, s.lab.a / s.pi, s.lab.b / s.pi}, s.r / s.pi, s.g / s.pi, s.b / s.pi, clampFloat(s.varSq/s.pi+36, 42, 520), math.Max(0.03, s.pi/math.Max(1e-4, totW))}) }
		}
		if len(next) > 0 { cls = next }
	}
	return cls
}

// runModeAFloodCutout 模式 A：多簇背景建模 + 梯度门控 BFS + 闭合背景洞清理 + 2px 去溢色羽化
func runModeAFloodCutout(orig *image.NRGBA, labs []labCol, pal []labCluster, tol, edgeGate float64, isGreen bool) *image.NRGBA {
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	n := w * h
	bgMask := bfsFromBorder(w, h, func(idx, prev int) bool {
		off := (idx/w)*orig.Stride + (idx%w)*4
		r, g, b, a := float64(orig.Pix[off]), float64(orig.Pix[off+1]), float64(orig.Pix[off+2]), orig.Pix[off+3]
		if a < 28 { return true }
		dist, _ := nearestLabCluster(labs[idx], pal)
		if isGreen {
			prot := (r >= 72 && (g-r) <= 82 && dist >= 26) || (r >= 170 && g >= 145 && b <= 140 && (r-b) >= 60)
			return !prot && (dist <= tol || (g >= 145 && (g-math.Max(r, b)) >= 58 && r <= 135 && b <= 135))
		}
		if prev < 0 { return dist <= tol*1.12 }
		step := math.Sqrt(labDistSq(labs[idx], labs[prev]))
		return (len(pal) >= 2 && dist <= 4.2) || (step <= edgeGate && (dist <= tol || (step <= 3.2 && dist <= tol*1.32)))
	})
	x0, y0, x1, y1 := w, h, 0, 0
	for i, bg := range bgMask { if !bg { x0, y0, x1, y1 = minInt(x0, i%w), minInt(y0, i/w), maxInt(x1, i%w), maxInt(y1, i/w) } }
	if x1 > x0 && y1 > y0 {
		fw, fh, vis, holeTol := x1-x0, y1-y0, make([]bool, n), tol*0.68
		for i := 0; i < n; i++ {
			x, y := i%w, i/w
			if bgMask[i] || vis[i] || x <= x0 || x >= x1 || y <= y0 || y >= y1 { continue }
			if isGreen {
				p := y*orig.Stride + x*4; r, g, b := float64(orig.Pix[p]), float64(orig.Pix[p+1]), float64(orig.Pix[p+2])
				if g >= 178 && (g-math.Max(r, b)) >= 84 && r <= 112 && b <= 112 { bgMask[i] = true }
				continue
			}
			if d, _ := nearestLabCluster(labs[i], pal); d > holeTol { continue }
			edgeSum, edgeCnt := 0.0, 0
			comp := collectComp4(i, w, h, vis, func(ni, ci int) bool {
				if bgMask[ni] { return false }
				if nd, _ := nearestLabCluster(labs[ni], pal); nd <= holeTol { return true }
				edgeSum, edgeCnt = edgeSum+math.Sqrt(labDistSq(labs[ci], labs[ni])), edgeCnt+1; return false
			})
			rx, ry := float64(comp[0]%w-x0)/float64(fw), float64(comp[0]/w-y0)/float64(fh)
			if len(comp) >= maxInt(14, n/1100) && len(comp) <= n/7 && !(rx >= 0.22 && rx <= 0.78 && ry >= 0.10 && ry <= 0.54) && edgeCnt > 0 && edgeSum/float64(edgeCnt) >= 11.5 {
				for _, idx := range comp { bgMask[idx] = true }
			}
		}
	}
	out, ring := weCloneNRGBA(orig), make([]uint8, n)
	for pass := uint8(1); pass <= 2; pass++ {
		for i, bg := range bgMask {
			if bg { if pass == 1 { p := (i/w)*out.Stride + (i%w)*4; clear(out.Pix[p : p+4]) }; continue }
			if ring[i] != 0 { continue }
			for _, d := range dirs4 { if nx, ny := i%w+d[0], i/w+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h && ((pass == 1 && bgMask[ny*w+nx]) || (pass == 2 && ring[ny*w+nx] == 1)) { ring[i] = pass; break } }
		}
	}
	for i, rv := range ring {
		if rv == 0 { continue }
		x, y, p := i%w, i/w, (i/w)*out.Stride+(i%w)*4
		r, g, b, a := float64(out.Pix[p]), float64(out.Pix[p+1]), float64(out.Pix[p+2]), float64(out.Pix[p+3])
		distBg, bgCl := nearestLabCluster(labs[i], pal)
		fgR, fgG, fgB, fgOK, bestD := r, g, b, false, 99
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				if nx, ny := x+dx, y+dy; nx >= 0 && nx < w && ny >= 0 && ny < h && !bgMask[ny*w+nx] && ring[ny*w+nx] == 0 && dx*dx+dy*dy < bestD {
					np := ny*orig.Stride + nx*4; bestD, fgOK, fgR, fgG, fgB = dx*dx+dy*dy, true, float64(orig.Pix[np]), float64(orig.Pix[np+1]), float64(orig.Pix[np+2])
				}
			}
		}
		alpha := clampFloat((distBg-tol*0.45)/math.Max(8.0, tol), 0, 1)
		if fgOK { if vr, vg, vb := fgR-bgCl.r, fgG-bgCl.g, fgB-bgCl.b; vr*vr+vg*vg+vb*vb > 140.0 { alpha = clampFloat(((r-bgCl.r)*vr+(g-bgCl.g)*vg+(b-bgCl.b)*vb)/(vr*vr+vg*vg+vb*vb), 0, 1) } }
		if rv == 2 { alpha = math.Max(0.62, alpha) }
		na := uint8(clampFloat(math.Round(a*alpha), 0, 255))
		if na <= 12 { clear(out.Pix[p : p+4]); continue }
		af := math.Max(0.24, float64(na)/255.0)
		cr, cg, cb := clampFloat((r-(1-af)*bgCl.r)/af, 0, 255), clampFloat((g-(1-af)*bgCl.g)/af, 0, 255), clampFloat((b-(1-af)*bgCl.b)/af, 0, 255)
		if fgOK { cr, cg, cb = cr*0.65+fgR*0.35, cg*0.65+fgG*0.35, cb*0.65+fgB*0.35 }
		if isGreen { capG := math.Max(cr, cb) + 4.0; if fgOK && fgG > capG { capG = fgG }; cg = math.Min(cg, capG) }
		out.Pix[p], out.Pix[p+1], out.Pix[p+2], out.Pix[p+3] = uint8(math.Round(cr)), uint8(math.Round(cg)), uint8(math.Round(cb)), na
	}
	weStripThinGridLines(out)
	return out
}

// runModeBGrabCutLite 模式 B：快速网格 4 轮 CIE-Lab GrabCut-Lite 分割 + 中心主连通域保留 + JBU 联合双边上采样
func runModeBGrabCutLite(orig *image.NRGBA, fullLabs []labCol) *image.NRGBA {
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	gw, gh := w, h
	if maxInt(w, h) > 196 { sc := 196.0 / float64(maxInt(w, h)); gw, gh = maxInt(16, int(math.Round(float64(w)*sc))), maxInt(16, int(math.Round(float64(h)*sc))) }
	gn, gLabs, prob, unary := gw*gh, make([]labCol, gw*gh), make([]float64, gw*gh), make([]float64, gw*gh)
	bx, by, rim := maxInt(2, int(math.Round(float64(gw)*0.12))), maxInt(2, int(math.Round(float64(gh)*0.12))), maxInt(2, minInt(gw, gh)/28)
	var bIdx []int; var bW []float64
	for i := 0; i < gn; i++ {
		gx, gy := i%gw, i/gw
		sy, sx := clampInt(int((float64(gy)+0.5)*float64(h)/float64(gh)), 0, h-1), clampInt(int((float64(gx)+0.5)*float64(w)/float64(gw)), 0, w-1)
		gLabs[i] = fullLabs[sy*w+sx]
		if gx < bx || gx >= gw-bx || gy < by || gy >= gh-by { bIdx, bW = append(bIdx, i), append(bW, 1.0) }
		if gx >= int(float64(gw)*0.24) && gx < int(float64(gw)*0.76) && gy >= int(float64(gh)*0.24) && gy < int(float64(gh)*0.76) { prob[i] = 0.85 } else if gx >= rim && gx < gw-rim && gy >= rim && gy < gh-rim { prob[i] = 0.12 }
	}
	edgeSum, edgeCnt := 0.0, 0
	for i := 0; i < gn; i++ {
		if i%gw+1 < gw { edgeSum, edgeCnt = edgeSum+labDistSq(gLabs[i], gLabs[i+1]), edgeCnt+1 }
		if i/gw+1 < gh { edgeSum, edgeCnt = edgeSum+labDistSq(gLabs[i], gLabs[i+gw]), edgeCnt+1 }
	}
	borderPrior, inv2Beta := fitLabClusters(gLabs, nil, 0, gw, bIdx, bW, 6, 72.0), 1.0/math.Max(24.0, 2.0*(edgeSum/float64(maxInt(1, edgeCnt))))
	nll := func(c labCol, gmm []labCluster) float64 {
		best := 1e18
		for _, cl := range gmm { if v := labDistSq(c, cl.lab)/(2.0*cl.varSq) + 0.5*math.Log(cl.varSq) - math.Log(cl.pi); v < best { best = v } }
		return best
	}
	for rnd := 0; rnd < 4; rnd++ {
		var fIdx, bgIdx []int; var fW, bgW []float64
		for i, p := range prob {
			gx, gy := i%gw, i/gw
			if p >= 0.5 && gx >= rim && gx < gw-rim && gy >= rim && gy < gh-rim {
				wt := 1.0; if rnd < 3 { bd, _ := nearestLabCluster(gLabs[i], borderPrior); wt = clampFloat((bd-6.0)/16.0, 0.06, 1.0) }
				fIdx, fW = append(fIdx, i), append(fW, wt)
			} else {
				wt := 1.0; if gx < bx || gx >= gw-bx || gy < by || gy >= gh-by { wt = 2.0 }
				bgIdx, bgW = append(bgIdx, i), append(bgW, wt)
			}
		}
		if len(fIdx) < 12 || len(bgIdx) < 12 { return orig }
		fgGMM, bgGMM := fitLabClusters(gLabs, nil, 0, gw, fIdx, fW, 5, 64.0), fitLabClusters(gLabs, nil, 0, gw, bgIdx, bgW, 6, 72.0)
		for i := 0; i < gn; i++ {
			du, dv := ((float64(i%gw)+0.5)/float64(gw)-0.5)/0.38, ((float64(i/gw)+0.5)/float64(gh)-0.54)/0.40
			unary[i] = (nll(gLabs[i], bgGMM) - nll(gLabs[i], fgGMM)) + 0.45*(1.0-du*du-dv*dv)
		}
		for sw := 0; sw < 8; sw++ {
			for gy := rim; gy < gh-rim; gy++ {
				for gx := rim; gx < gw-rim; gx++ {
					if (gx+gy)&1 != (sw & 1) { continue }
					i, sm := gy*gw+gx, 0.0
					for _, nb := range dirs8 { j := (gy+nb[1])*gw + (gx + nb[0]); sm += 2.65 * (float64(nb[2]) * 0.01) * math.Exp(-labDistSq(gLabs[i], gLabs[j])*inv2Beta) * (2.0*prob[j] - 1.0) }
					prob[i] = 1.0 / (1.0 + math.Exp(-clampFloat(unary[i]+sm, -12.0, 12.0)))
				}
			}
		}
	}
	fgMask, vis, bestScore := make([]bool, gn), make([]bool, gn), -1.0
	var bestComp []int
	for i, p := range prob {
		if p < 0.5 || vis[i] { continue }
		sx, sy := float64(i%gw), float64(i/gw)
		comp := collectComp4(i, gw, gh, vis, func(ni, _ int) bool { if prob[ni] < 0.5 { return false }; sx, sy = sx+float64(ni%gw), sy+float64(ni/gw); return true })
		if sc := float64(len(comp)) / (0.25 + math.Hypot(sx/float64(len(comp)*gw)-0.5, sy/float64(len(comp)*gh)-0.54)); sc > bestScore { bestScore, bestComp = sc, comp }
	}
	for _, idx := range bestComp { fgMask[idx] = true }
	extBg, fgCnt := bfsFromBorder(gw, gh, func(idx, _ int) bool { return !fgMask[idx] }), 0
	for i := range fgMask { if !extBg[i] { fgMask[i], fgCnt = true, fgCnt+1 } }
	if ratio := float64(fgCnt) / float64(maxInt(1, gn)); ratio < 0.05 || ratio > 0.96 { return orig }
	out := weCloneNRGBA(orig)
	for y := 0; y < h; y++ {
		gyf, off := (float64(y)+0.5)*float64(gh)/float64(h)-0.5, y*out.Stride
		gy0 := clampInt(int(math.Floor(gyf)), 0, gh-1)
		for x := 0; x < w; x++ {
			gxf := (float64(x)+0.5)*float64(gw)/float64(w) - 0.5
			gx0, allOne, allZero := clampInt(int(math.Floor(gxf)), 0, gw-1), true, true
			for ky := maxInt(0, gy0-1); ky <= minInt(gh-1, gy0+2); ky++ {
				for kx := maxInt(0, gx0-1); kx <= minInt(gw-1, gx0+2); kx++ { if fgMask[ky*gw+kx] { allZero = false } else { allOne = false } }
			}
			p := off + x*4
			if allZero { clear(out.Pix[p : p+4]) } else if !allOne {
				pixLab, wSum, fgSum := fullLabs[y*w+x], 0.0, 0.0
				for ky := maxInt(0, gy0-1); ky <= minInt(gh-1, gy0+2); ky++ {
					for kx := maxInt(0, gx0-1); kx <= minInt(gw-1, gx0+2); kx++ {
						dx, dy := gxf-float64(kx), gyf-float64(ky)
						wgt := math.Exp(-(dx*dx+dy*dy)*0.55 - labDistSq(pixLab, gLabs[ky*gw+kx])*(1.0/260.0))
						wSum += wgt; if fgMask[ky*gw+kx] { fgSum += wgt }
					}
				}
				if na := uint8(clampFloat(math.Round(float64(out.Pix[p+3])*clampFloat((fgSum/math.Max(1e-9, wSum)-0.18)/0.68, 0, 1)), 0, 255)); na <= 10 { clear(out.Pix[p : p+4]) } else { out.Pix[p+3] = na }
			}
		}
	}
	return out
}

func smartCutoutImage(src image.Image) *image.NRGBA {
	orig := weToNRGBA(src)
	w, h := orig.Bounds().Dx(), orig.Bounds().Dy()
	if w < 4 || h < 4 { return orig }
	bw, stepX, stepY := clampInt(minInt(w, h)/26, 1, 7), maxInt(1, w/36), maxInt(1, h/36)
	var bIdx []int
	totB, transB, greenHits, seen := 0, 0, 0, make(map[int]bool, 320)
	sample := func(x, y int) {
		if idx := y*w + x; x >= 0 && x < w && y >= 0 && y < h && !seen[idx] {
			seen[idx], totB = true, totB+1
			if p := y*orig.Stride + x*4; orig.Pix[p+3] < 32 { transB++ } else {
				r, g, b := float64(orig.Pix[p]), float64(orig.Pix[p+1]), float64(orig.Pix[p+2])
				if g >= 140 && (g-math.Max(r, b)) >= 50 { greenHits++ }
				bIdx = append(bIdx, idx)
			}
		}
	}
	for d := 0; d < bw; d++ {
		for x := 0; x < w; x += stepX { sample(x, d); sample(x, h-1-d) }
		for y := 0; y < h; y += stepY { sample(d, y); sample(w-1-d, y) }
		for dx := 0; dx < bw; dx++ { sample(dx, d); sample(w-1-dx, d); sample(dx, h-1-d); sample(w-1-dx, h-1-d) }
	}
	if totB > 0 && float64(transB)/float64(totB) >= 0.42 {
		clean := weCloneNRGBA(orig); weStripThinGridLines(clean)
		if weCountOpaquePixels(clean) > 0 { return clean }
		return orig
	}
	if len(bIdx) == 0 { return orig }
	labs := make([]labCol, w*h)
	for y := 0; y < h; y++ {
		off, base := y*orig.Stride, y*w
		for x := 0; x < w; x++ { p := off + x*4; labs[base+x] = rgbToLab(orig.Pix[p], orig.Pix[p+1], orig.Pix[p+2]) }
	}
	var mL, mA, mB float64
	bW := make([]float64, len(bIdx))
	for i, idx := range bIdx { mL, mA, mB, bW[i] = mL+labs[idx].l, mA+labs[idx].a, mB+labs[idx].b, 1.0 }
	ctr, dists := labCol{mL / float64(len(bIdx)), mA / float64(len(bIdx)), mB / float64(len(bIdx))}, make([]float64, len(bIdx))
	for i, idx := range bIdx { dists[i] = math.Sqrt(labDistSq(labs[idx], ctr)) }
	sort.Float64s(dists)
	borderP90, isGreen, minSafe, maxSafe := dists[clampInt((len(dists)*9)/10, 0, len(dists)-1)], greenHits*2 >= len(bIdx), maxInt(1, (w*h*5)/100), (w*h*96)/100
	if borderP90 < 22.0 || isGreen {
		pal, res := fitLabClusters(labs, orig.Pix, orig.Stride, w, bIdx, bW, 4, 49.0), make([]float64, len(bIdx))
		for i, idx := range bIdx { res[i], _ = nearestLabCluster(labs[idx], pal) }
		sort.Float64s(res)
		resP90 := res[clampInt((len(res)*9)/10, 0, len(res)-1)]
		if isGreen {
			for _, tr := range [][2]float64{{clampFloat(resP90*1.4+32.0, 34.0, 62.0), 28.0}, {22.0, 18.0}} {
				if cand := runModeAFloodCutout(orig, labs, pal, tr[0], tr[1], true); weCountOpaquePixels(cand) >= minSafe { return cand }
			}
			return orig
		}
		baseTol := clampFloat(resP90*1.35+11.0, 12.5, 28.0)
		for _, tr := range [][2]float64{{baseTol, 10.5}, {math.Max(7.5, baseTol*0.55), 6.5}, {5.0, 4.2}} {
			if cand := runModeAFloodCutout(orig, labs, pal, tr[0], tr[1], false); weCountOpaquePixels(cand) >= minSafe && weCountOpaquePixels(cand) <= maxSafe { return cand }
		}
		return orig
	}
	return runModeBGrabCutLite(orig, labs)
}
