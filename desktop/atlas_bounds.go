package main

import (
	"fmt"
	"image"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"
)

var defaultFootAnchor = FootAnchor{FootY: 0.96, FootL: 0.24, FootR: 0.76}

type cellFootScratch struct {
	hPass, coreMask  []bool
	rowHist, colHist []int
}

type cellFootMetrics struct {
	hasFoot                  bool
	opaque, firstLy, maxLocY int
	footY, footL, footR      float64
}

func resetSlice[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}

func quantileIndexFromHist(hist []int, total int, p float64) int {
	if len(hist) == 0 || total <= 0 {
		return 0
	}
	target, acc := clampInt(int(math.Ceil(float64(total)*p)), 1, total), 0
	for i, c := range hist {
		if acc += c; acc >= target {
			return i
		}
	}
	return len(hist) - 1
}

func measureCellFootMetrics(img *image.NRGBA, x0, y0, cellW, cellH, denomH int, sc *cellFootScratch) cellFootMetrics {
	res := cellFootMetrics{firstLy: -1, maxLocY: -1}
	if img == nil || cellW <= 0 || cellH <= 0 {
		return res
	}
	if denomH <= 0 {
		denomH = cellH
	}
	var local cellFootScratch
	if sc == nil {
		sc = &local
	}
	sc.hPass, sc.coreMask = resetSlice(sc.hPass, cellW*cellH), resetSlice(sc.coreMask, cellW*cellH)
	sc.rowHist, sc.colHist = resetSlice(sc.rowHist, cellH), resetSlice(sc.colHist, cellW)

	er := max(2, min(cellW, cellH)/32)
	winLen := 2*er + 1
	for ly := 0; ly < cellH; ly++ {
		rowBase, run := (y0+ly)*img.Stride+x0*4, 0
		for lx := 0; lx < cellW; lx++ {
			alpha := img.Pix[rowBase+lx*4+3]
			if alpha > 20 {
				res.opaque++
				if res.firstLy < 0 {
					res.firstLy = ly
				}
			}
			if alpha > 24 {
				res.maxLocY = ly
			}
			if alpha >= 128 {
				run++
				if lx >= er && run >= winLen {
					sc.hPass[ly*cellW+(lx-er)] = true
				}
			} else {
				run = 0
			}
		}
	}

	coreCnt := 0
	for lx := 0; lx < cellW; lx++ {
		run := 0
		for ly := 0; ly < cellH; ly++ {
			if sc.hPass[ly*cellW+lx] {
				run++
				if ly >= er && run >= winLen {
					sc.coreMask[(ly-er)*cellW+lx] = true
					coreCnt++
				}
			} else {
				run = 0
			}
		}
	}

	useCore, activeTotal := coreCnt >= 8, 0
	isActivePx := func(ly, lx int) bool {
		if useCore {
			return sc.coreMask[ly*cellW+lx]
		}
		return res.opaque > 0 && img.Pix[(y0+ly)*img.Stride+(x0+lx)*4+3] > 20
	}
	for ly := 0; ly < cellH; ly++ {
		for lx := 0; lx < cellW; lx++ {
			if isActivePx(ly, lx) {
				sc.rowHist[ly]++
				activeTotal++
			}
		}
	}
	if activeTotal <= 0 {
		return res
	}

	yTop, y98 := quantileIndexFromHist(sc.rowHist, activeTotal, 0.02), quantileIndexFromHist(sc.rowHist, activeTotal, 0.98)
	bandH := max(2, int(math.Ceil(float64(max(1, y98-yTop+1))*0.15)))
	bandTotal := 0
	accumulateBand := func(yLo, yHi int) {
		for ly := yLo; ly <= yHi && ly < cellH; ly++ {
			for lx := 0; lx < cellW; lx++ {
				if isActivePx(ly, lx) {
					sc.colHist[lx]++
					bandTotal++
				}
			}
		}
	}
	if accumulateBand(max(0, y98+1-bandH), y98); bandTotal < 4 {
		clear(sc.colHist)
		bandTotal = 0
		accumulateBand(0, cellH-1)
	}

	pawBottomY, fl, fr := y98, 0.28, 0.72
	if bandTotal > 0 {
		x05, x95 := quantileIndexFromHist(sc.colHist, bandTotal, 0.05), quantileIndexFromHist(sc.colHist, bandTotal, 0.95)
		fl = clampFloat(float64(x05)/float64(cellW), 0.02, 0.90)
		fr = clampFloat(float64(x95+1)/float64(cellW), fl+0.06, 0.98)
		xLo, xHi := clampInt(x05, 0, cellW-1), clampInt(max(x05, x95), 0, cellW-1)
	scanPaw:
		for ly := cellH - 1; ly >= 0; ly-- {
			rowBase := (y0+ly)*img.Stride + x0*4
			for lx := xLo; lx <= xHi; lx++ {
				if img.Pix[rowBase+lx*4+3] > 32 {
					pawBottomY = ly
					break scanPaw
				}
			}
		}
	}
	res.hasFoot, res.footL, res.footR = true, fl, fr
	res.footY = clampFloat(float64(pawBottomY+1)/float64(denomH), 0.50, 1.00)
	return res
}

func roundAnchor4(v float64) float64 { return math.Round(v*10000) / 10000 }

func ComputeImageFootAnchor(im *image.NRGBA) FootAnchor {
	if im == nil || im.Bounds().Dx() <= 0 || im.Bounds().Dy() <= 0 {
		return defaultFootAnchor
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	if m := measureCellFootMetrics(im, 0, 0, w, h, h, nil); m.hasFoot {
		return FootAnchor{FootY: roundAnchor4(m.footY), FootL: roundAnchor4(m.footL), FootR: roundAnchor4(m.footR)}
	}
	return defaultFootAnchor
}

func isValidWalkFrame(im *image.NRGBA) bool {
	return im != nil && im.Bounds().Dx() >= 8 && im.Bounds().Dy() >= 8 && countCellOpaquePixels(im) >= 5
}

func DetectWalkGaitWarning(frames []*image.NRGBA) string {
	valid := make([]*image.NRGBA, 0, len(frames))
	for _, im := range frames {
		if isValidWalkFrame(im) {
			valid = append(valid, im)
		}
	}
	if len(valid) < 4 {
		return ""
	}
	const sw, sh = 48, 24
	samples := make([][]uint8, 0, len(valid))
	for _, im := range valid {
		b := im.Bounds()
		y0 := b.Min.Y + int(math.Floor(float64(b.Dy())*0.54))
		y1 := clampInt(b.Min.Y+int(math.Floor(float64(b.Dy())*0.98)), y0+1, b.Max.Y)
		grid := image.NewNRGBA(image.Rect(0, 0, sw, sh))
		xdraw.BiLinear.Scale(grid, grid.Bounds(), im, image.Rect(b.Min.X, y0, b.Max.X, y1), xdraw.Src, nil)
		active := 0
		for k := 0; k < sw*sh; k++ {
			if grid.Pix[k*4+3] > 30 {
				active++
			}
		}
		if active < 18 {
			return ""
		}
		samples = append(samples, grid.Pix)
	}

	legDiff := func(i, j int) float64 {
		a, b, tot, unionCnt := samples[i], samples[j], 0.0, 0
		for k := 0; k < sw*sh; k++ {
			o := k * 4
			if a[o+3] > 30 || b[o+3] > 30 {
				unionCnt++
				d := absInt(int(a[o])-int(b[o])) + absInt(int(a[o+1])-int(b[o+1])) + absInt(int(a[o+2])-int(b[o+2])) + absInt(int(a[o+3])-int(b[o+3]))
				tot += float64(d) / (4.0 * 255.0)
			}
		}
		if unionCnt == 0 {
			return 0
		}
		return tot / float64(unionCnt)
	}

	maxDiff := 0.0
	for i := 0; i < len(samples); i++ {
		for j := i + 1; j < len(samples); j++ {
			maxDiff = math.Max(maxDiff, legDiff(i, j))
		}
	}
	if maxDiff < 0.04 {
		return "frozen"
	}
	half := len(samples) / 2
	if legDiff(0, half) < 0.042 && legDiff(1, (1+half)%len(samples)) < 0.042 {
		return "no_swap"
	}
	return ""
}

func DetectWalkWarningFromMap(poseMap map[string]*image.NRGBA) string {
	if len(poseMap) == 0 {
		return ""
	}
	var rw, lw string
	for idx, prefix := range [2]string{"walk_right", "walk_left"} {
		var dirFrames []*image.NRGBA
		for i := 0; i < 8; i++ {
			im := poseMap[fmt.Sprintf("%s_%d", prefix, i)]
			if im == nil && i == 0 {
				im = poseMap[prefix]
			}
			if isValidWalkFrame(im) {
				dirFrames = append(dirFrames, im)
			}
		}
		if idx == 0 {
			rw = DetectWalkGaitWarning(dirFrames)
		} else {
			lw = DetectWalkGaitWarning(dirFrames)
		}
	}
	if rw == "frozen" || lw == "frozen" {
		return "frozen"
	}
	if rw == "no_swap" || lw == "no_swap" {
		return "no_swap"
	}
	return ""
}

func (a *SpriteAtlas) cellsHaveVisualDiff(r1, c1, r2, c2 int) bool {
	if a.sheet == nil || r1 < 0 || r1 >= a.Rows || r2 < 0 || r2 >= a.Rows || c1 < 0 || c1 >= a.Cols || c2 < 0 || c2 >= a.Cols {
		return false
	}
	b := a.sheet.Bounds()
	cw, ch := min(a.CellW, b.Dx()-max(c1, c2)*a.CellW), min(a.CellH, b.Dy()-max(r1, r2)*a.CellH)
	if cw <= 2 || ch <= 2 {
		return false
	}
	diffCnt, samples := 0, 0
	for y := 0; y < ch; y += 2 {
		row1, row2 := (b.Min.Y+r1*a.CellH+y)*a.sheet.Stride, (b.Min.Y+r2*a.CellH+y)*a.sheet.Stride
		for x := 0; x < cw; x += 2 {
			p1, p2 := row1+(b.Min.X+c1*a.CellW+x)*4, row2+(b.Min.X+c2*a.CellW+x)*4
			a1, a2 := int(a.sheet.Pix[p1+3]), int(a.sheet.Pix[p2+3])
			if a1 < 16 && a2 < 16 {
				continue
			}
			samples++
			d := absInt(int(a.sheet.Pix[p1])-int(a.sheet.Pix[p2])) + absInt(int(a.sheet.Pix[p1+1])-int(a.sheet.Pix[p2+1])) +
				absInt(int(a.sheet.Pix[p1+2])-int(a.sheet.Pix[p2+2])) + absInt(a1-a2)
			if d > 32 {
				diffCnt++
			}
		}
	}
	return samples > 0 && diffCnt > max(10, samples/45)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func countProvidedKeys(set map[string]bool, keys ...string) (n int) {
	for _, k := range keys {
		if set[k] {
			n++
		}
	}
	return n
}

func countProvidedIndexed(set map[string]bool, prefix string, limit int) (n int) {
	for i := 0; i < limit; i++ {
		if set[fmt.Sprintf("%s_%d", prefix, i)] {
			n++
		}
	}
	return n
}

func (a *SpriteAtlas) computeBounds() {
	if a.sheet == nil {
		return
	}
	a.HasHoldSwayLeft, a.HasHoldSwayRight, a.HasBlink, a.HasWalk, a.HasWave = false, false, false, false, false
	a.HasHopCell, a.HasFullJump, a.HasCustomHold, a.HasTilt, a.HasSleep = false, false, false, false, false
	a.HasYarnRow, a.HasRead, a.HasGazeRows, a.HasDirectionalJump, a.HasFrontJump = false, false, false, false, false
	a.IsSingleImage, a.hasDedicatedHop, a.hasValidFallback = false, false, false

	b := a.sheet.Bounds()
	w, h := b.Dx(), b.Dy()
	rawBottom := make([]float64, a.Rows*a.Cols)
	sc := &cellFootScratch{}

	for r := 0; r < a.Rows; r++ {
		a.rowValidCols[r] = a.rowValidCols[r][:0]
		y0, cellH := r*a.CellH, min(h, (r+1)*a.CellH)-r*a.CellH
		for c := 0; cellH > 0 && c < a.Cols; c++ {
			x0, cellW := c*a.CellW, min(w, (c+1)*a.CellW)-c*a.CellW
			if cellW <= 0 {
				continue
			}
			m := measureCellFootMetrics(a.sheet, x0, y0, cellW, cellH, a.CellH, sc)
			idx := r*a.Cols + c
			if a.cellNonEmpty[idx] = m.opaque >= 20; a.cellNonEmpty[idx] {
				a.rowValidCols[r] = append(a.rowValidCols[r], c)
			}
			if m.firstLy >= 0 {
				a.topYRatios[idx] = float64(m.firstLy) / float64(cellH)
			}
			if m.maxLocY >= 0 && a.CellH > 0 {
				rawBottom[idx] = float64(m.maxLocY+1) / float64(a.CellH)
			}
			if m.hasFoot {
				a.footLeftRatios[idx], a.footRightRatios[idx] = m.footL, m.footR
				if a.CellH > 0 {
					a.footYRatios[idx] = m.footY
				}
			}
			if r == 4 && m.opaque >= 24 {
				a.HasHoldSwayLeft = a.HasHoldSwayLeft || c == 6
				a.HasHoldSwayRight = a.HasHoldSwayRight || c == 7
			}
		}
	}

	rest := 0.94
	if len(rawBottom) > 0 && rawBottom[0] > 0 {
		rest = clampFloat(rawBottom[0], 0.72, 1.00)
	}
	a.restBottomYRatio = rest
	if a.IsCellNonEmpty(0, 0) {
		a.fallbackRow, a.fallbackCol, a.hasValidFallback = 0, 0, true
	} else {
		for r := 0; r < a.Rows && !a.hasValidFallback; r++ {
			if len(a.rowValidCols[r]) > 0 {
				a.fallbackRow, a.fallbackCol, a.hasValidFallback = r, a.rowValidCols[r][0], true
			}
		}
	}
	for i, v := range rawBottom {
		a.bottomYRatios[i] = rest
		if v > 0 {
			a.bottomYRatios[i] = clampFloat(v, 0.72, 1.00)
		}
	}
	if a.Rows >= 5 {
		a.HasDirectionalJump, a.HasFrontJump = a.Variant.DirectionalJump, a.Variant.FrontJump
	}
	rowCnt := func(r int) int {
		if r >= 0 && r < a.Rows {
			return len(a.rowValidCols[r])
		}
		return 0
	}
	diffIdle := func(r, c int) bool { return a.IsCellNonEmpty(r, c) && a.cellsHaveVisualDiff(r, c, 0, 0) }

	isSchema2 := a.Variant.PoseSchema >= 2 || len(a.Variant.ProvidedPoses) > 0
	if a.Variant.SingleImage {
		a.IsSingleImage = true
	} else if !isSchema2 && a.Variant.WalkFrames == 1 && a.Variant.JumpFrames == 0 && a.Variant.YarnFrames == 0 && a.Variant.GazeDirs == 0 {
		a.IsSingleImage = true
		for _, rc := range [][2]int{{0, 2}, {1, 0}, {1, 1}, {3, 1}, {4, 1}, {4, 5}, {5, 1}, {6, 0}, {7, 0}, {8, 1}, {9, 0}, {9, 4}, {10, 0}, {10, 4}} {
			if diffIdle(rc[0], rc[1]) {
				a.IsSingleImage = false
				break
			}
		}
	}
	if a.IsSingleImage {
		return
	}

	if isSchema2 {
		set := make(map[string]bool, len(a.Variant.ProvidedPoses)*2)
		for _, rawKey := range a.Variant.ProvidedPoses {
			if t := strings.TrimSpace(rawKey); t != "" {
				set[t] = true
				if ck := CanonicalPoseKey(t); ck != "" {
					set[ck] = true
				}
			}
		}
		a.HasBlink = set["idle_blink"] && a.IsCellNonEmpty(0, 2)
		a.HasWalk = (countProvidedIndexed(set, "walk_right", 8) >= 2 || countProvidedIndexed(set, "walk_left", 8) >= 2) && rowCnt(1) >= 2
		a.HasWave = set["wave"] && a.IsCellNonEmpty(3, 1)
		a.HasFullJump = countProvidedKeys(set, "jump_rise", "jump_apex", "jump_fall", "jump_land") >= 2 && rowCnt(4) > 0
		a.hasDedicatedHop = (set["jump"] || set["jump_hop"]) && a.IsCellNonEmpty(4, 1)
		a.HasHopCell = a.hasDedicatedHop || a.HasFullJump
		a.HasCustomHold = set["hold"] && a.IsCellNonEmpty(4, 5)
		a.HasTilt, a.HasSleep, a.HasRead = set["tilt"] && a.IsCellNonEmpty(5, 1), set["sleep"] && a.IsCellNonEmpty(6, 0), set["read"] && a.IsCellNonEmpty(8, 1)
		a.HasYarnRow = countProvidedIndexed(set, "yarn", 4) >= 2 && rowCnt(7) > 0
		gazeCnt := countProvidedKeys(set, "gaze_up", "gaze_right", "gaze_down", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul")
		a.HasGazeRows = (gazeCnt >= 2 || set["gaze_right"] || set["gaze_left"]) && (rowCnt(9) > 0 || rowCnt(10) > 0)
		return
	}

	a.HasWalk = a.Rows >= 2 && (a.Variant.WalkFrames >= 2 || (a.Variant.WalkFrames == 0 && rowCnt(1) >= 2 &&
		(a.cellsHaveVisualDiff(1, 0, 0, 0) || a.cellsHaveVisualDiff(1, 1, 1, 0) || a.cellsHaveVisualDiff(1, 2, 1, 0) || a.cellsHaveVisualDiff(1, 4, 1, 0))))
	a.HasBlink, a.HasWave = diffIdle(0, 2), diffIdle(3, 1)
	a.HasFullJump, a.hasDedicatedHop = a.Rows >= 5 && a.Variant.JumpFrames >= 2 && rowCnt(4) > 0, a.Rows >= 5 && diffIdle(4, 1)
	a.HasHopCell = a.HasFullJump || a.hasDedicatedHop
	a.HasCustomHold, a.HasTilt, a.HasSleep, a.HasRead = diffIdle(4, 5), diffIdle(5, 1), diffIdle(6, 0), diffIdle(8, 1)
	a.HasYarnRow = a.Rows >= 8 && rowCnt(7) > 0 && (a.Variant.YarnFrames >= 2 || (a.Variant.WalkFrames == 0 && diffIdle(7, 0)))
	a.HasGazeRows = a.Rows >= 11 && (rowCnt(9) > 0 || rowCnt(10) > 0) && (a.Variant.GazeDirs >= 4 ||
		(a.Variant.GazeDirs == 0 && (a.cellsHaveVisualDiff(9, 0, 9, 4) || a.cellsHaveVisualDiff(9, 0, 10, 0) || a.cellsHaveVisualDiff(9, 4, 10, 4))))
}
