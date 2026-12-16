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

func resetBools(s []bool, n int) []bool {
	if cap(s) < n {
		return make([]bool, n)
	}
	s = s[:n]
	clear(s)
	return s
}

func resetInts(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	s = s[:n]
	clear(s)
	return s
}

func quantileIndexFromHist(hist []int, total int, p float64) int {
	if len(hist) == 0 || total <= 0 {
		return 0
	}
	target := clampInt(int(math.Ceil(float64(total)*p)), 1, total)
	acc := 0
	for i, c := range hist {
		if acc += c; acc >= target {
			return i
		}
	}
	return len(hist) - 1
}

// measureCellFootMetrics 对单格图像执行统一的去尾巴形态学腐蚀、分位带宽估计与未腐蚀脚爪底边扫描。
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
	n := cellW * cellH
	sc.hPass = resetBools(sc.hPass, n)
	sc.coreMask = resetBools(sc.coreMask, n)
	sc.rowHist = resetInts(sc.rowHist, cellH)
	sc.colHist = resetInts(sc.colHist, cellW)

	er := maxInt(2, minInt(cellW, cellH)/32)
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
			} else {
				run = 0
			}
			if lx >= er && run >= winLen {
				sc.hPass[ly*cellW+(lx-er)] = true
			}
		}
	}

	coreCnt := 0
	for lx := 0; lx < cellW; lx++ {
		run := 0
		for ly := 0; ly < cellH; ly++ {
			if sc.hPass[ly*cellW+lx] {
				run++
			} else {
				run = 0
			}
			if ly >= er && run >= winLen {
				sc.coreMask[(ly-er)*cellW+lx] = true
				coreCnt++
			}
		}
	}

	useCore, activeTotal := coreCnt >= 8, 0
	for ly := 0; ly < cellH; ly++ {
		base, rowBase := ly*cellW, (y0+ly)*img.Stride+x0*4
		for lx := 0; lx < cellW; lx++ {
			if (useCore && sc.coreMask[base+lx]) || (!useCore && res.opaque > 0 && img.Pix[rowBase+lx*4+3] > 20) {
				sc.rowHist[ly]++
				activeTotal++
			}
		}
	}
	if activeTotal <= 0 {
		return res
	}

	yTop := quantileIndexFromHist(sc.rowHist, activeTotal, 0.02)
	y98 := quantileIndexFromHist(sc.rowHist, activeTotal, 0.98)
	bandH := maxInt(2, int(math.Ceil(float64(maxInt(1, y98-yTop+1))*0.15)))
	bandTotal := 0
	accumulateBand := func(yLo, yHi int) {
		for ly := yLo; ly <= yHi && ly < cellH; ly++ {
			base, rowBase := ly*cellW, (y0+ly)*img.Stride+x0*4
			for lx := 0; lx < cellW; lx++ {
				if (useCore && sc.coreMask[base+lx]) || (!useCore && img.Pix[rowBase+lx*4+3] > 20) {
					sc.colHist[lx]++
					bandTotal++
				}
			}
		}
	}
	accumulateBand(maxInt(0, y98+1-bandH), y98)
	if bandTotal < 4 {
		clear(sc.colHist)
		bandTotal = 0
		accumulateBand(0, cellH-1)
	}

	pawBottomY, fl, fr := y98, 0.28, 0.72
	if bandTotal > 0 {
		x05 := quantileIndexFromHist(sc.colHist, bandTotal, 0.05)
		x95 := quantileIndexFromHist(sc.colHist, bandTotal, 0.95)
		fl = clampFloat(float64(x05)/float64(cellW), 0.02, 0.90)
		fr = clampFloat(float64(x95+1)/float64(cellW), fl+0.06, 0.98)
		xLo, xHi := clampInt(x05, 0, cellW-1), clampInt(maxInt(x05, x95), 0, cellW-1)
		for ly := cellH - 1; ly >= 0; ly-- {
			rowBase, found := (y0+ly)*img.Stride+x0*4, false
			for lx := xLo; lx <= xHi; lx++ {
				if img.Pix[rowBase+lx*4+3] > 32 {
					pawBottomY, found = ly, true
					break
				}
			}
			if found {
				break
			}
		}
	}

	res.hasFoot, res.footL, res.footR = true, fl, fr
	res.footY = clampFloat(float64(pawBottomY+1)/float64(denomH), 0.50, 1.00)
	return res
}

func roundAnchor4(v float64) float64 { return math.Round(v*10000) / 10000 }

// ComputeImageFootAnchor 计算单帧图像的唯一权威脚底接触锚点，与 SpriteAtlas.computeBounds 共用同一算法。
func ComputeImageFootAnchor(im *image.NRGBA) FootAnchor {
	if im == nil || im.Bounds().Dx() <= 0 || im.Bounds().Dy() <= 0 {
		return defaultFootAnchor
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	m := measureCellFootMetrics(im, 0, 0, w, h, h, nil)
	if !m.hasFoot {
		return defaultFootAnchor
	}
	return FootAnchor{FootY: roundAnchor4(m.footY), FootL: roundAnchor4(m.footL), FootR: roundAnchor4(m.footR)}
}

// DetectWalkGaitWarning 对单方向步态帧序列（4~8 帧）采样下半身腿部区检测冻结 ("frozen") 或无换腿 ("no_swap")。
func DetectWalkGaitWarning(frames []*image.NRGBA) string {
	valid := make([]*image.NRGBA, 0, len(frames))
	for _, im := range frames {
		if im != nil && im.Bounds().Dx() >= 8 && im.Bounds().Dy() >= 8 && countCellOpaquePixels(im) >= 5 {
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
			aA, bA := int(a[o+3]), int(b[o+3])
			if aA > 30 || bA > 30 {
				unionCnt++
				d := absInt(int(a[o])-int(b[o])) + absInt(int(a[o+1])-int(b[o+1])) + absInt(int(a[o+2])-int(b[o+2])) + absInt(aA-bA)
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
			if d := legDiff(i, j); d > maxDiff {
				maxDiff = d
			}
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

// DetectWalkWarningFromMap 按索引顺序收集 walk_right_0..7 与 walk_left_0..7 并汇总步态告警（frozen 优先于 no_swap）。
func DetectWalkWarningFromMap(poseMap map[string]*image.NRGBA) string {
	if len(poseMap) == 0 {
		return ""
	}
	checkDir := func(prefix string) string {
		var dirFrames []*image.NRGBA
		for i := 0; i < 8; i++ {
			im := poseMap[fmt.Sprintf("%s_%d", prefix, i)]
			if im == nil && i == 0 {
				im = poseMap[prefix]
			}
			if im != nil && im.Bounds().Dx() >= 8 && im.Bounds().Dy() >= 8 && countCellOpaquePixels(im) >= 5 {
				dirFrames = append(dirFrames, im)
			}
		}
		if len(dirFrames) < 4 {
			return ""
		}
		return DetectWalkGaitWarning(dirFrames)
	}
	rw, lw := checkDir("walk_right"), checkDir("walk_left")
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
	a.HasHoldSwayLeft, a.HasHoldSwayRight = false, false
	a.HasBlink, a.HasWalk, a.HasWave = false, false, false
	a.HasHopCell, a.HasFullJump, a.HasCustomHold = false, false, false
	a.HasTilt, a.HasSleep, a.HasYarnRow = false, false, false
	a.HasRead, a.HasGazeRows = false, false
	a.HasDirectionalJump, a.HasFrontJump = false, false
	a.IsSingleImage, a.hasDedicatedHop, a.hasValidFallback = false, false, false

	b := a.sheet.Bounds()
	w, h := b.Dx(), b.Dy()
	rawBottom := make([]float64, a.Rows*a.Cols)
	for i := range rawBottom {
		rawBottom[i] = -1
	}

	maxCellPixels := maxInt(1, a.CellW*a.CellH)
	sc := &cellFootScratch{
		hPass:    make([]bool, maxCellPixels),
		coreMask: make([]bool, maxCellPixels),
		rowHist:  make([]int, maxInt(1, a.CellH)),
		colHist:  make([]int, maxInt(1, a.CellW)),
	}

	for r := 0; r < a.Rows; r++ {
		a.rowValidCols[r] = a.rowValidCols[r][:0]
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

			m := measureCellFootMetrics(a.sheet, x0, y0, cellW, cellH, a.CellH, sc)
			idx := r*a.Cols + c
			a.cellNonEmpty[idx] = false
			if m.opaque >= 20 {
				a.cellNonEmpty[idx] = true
				a.rowValidCols[r] = append(a.rowValidCols[r], c)
			}
			if m.firstLy >= 0 {
				a.topYRatios[idx] = float64(m.firstLy) / float64(cellH)
			}
			if m.maxLocY >= 0 && a.CellH > 0 {
				rawBottom[idx] = float64(m.maxLocY+1) / float64(a.CellH)
			}
			if m.hasFoot {
				a.footLeftRatios[idx] = m.footL
				a.footRightRatios[idx] = m.footR
				if a.CellH > 0 {
					a.footYRatios[idx] = m.footY
				}
			}

			if r == 4 && m.opaque >= 24 {
				if c == 6 {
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
	a.hasValidFallback = foundFallback
	for i, v := range rawBottom {
		if v > 0 {
			a.bottomYRatios[i] = clampFloat(v, 0.72, 1.00)
		} else {
			a.bottomYRatios[i] = rest
		}
	}

	if a.Rows >= 5 {
		a.HasDirectionalJump = a.Variant.DirectionalJump
		a.HasFrontJump = a.Variant.FrontJump
	}

	rowNonEmptyCount := func(r int) int {
		if r < 0 || r >= a.Rows {
			return 0
		}
		return len(a.rowValidCols[r])
	}
	rowHasNonEmpty := func(r int) bool {
		return rowNonEmptyCount(r) > 0
	}

	isSchema2 := a.Variant.PoseSchema >= 2 || len(a.Variant.ProvidedPoses) > 0
	if a.Variant.SingleImage {
		a.IsSingleImage = true
	} else if !isSchema2 && a.Variant.WalkFrames == 1 && a.Variant.JumpFrames == 0 && a.Variant.YarnFrames == 0 && a.Variant.GazeDirs == 0 {
		hasAnyDiff := false
		for _, rc := range [][2]int{{0, 2}, {1, 0}, {1, 1}, {3, 1}, {4, 1}, {4, 5}, {5, 1}, {6, 0}, {7, 0}, {8, 1}, {9, 0}, {9, 4}, {10, 0}, {10, 4}} {
			if rc[0] < a.Rows && rc[1] < a.Cols && a.IsCellNonEmpty(rc[0], rc[1]) && a.cellsHaveVisualDiff(rc[0], rc[1], 0, 0) {
				hasAnyDiff = true
				break
			}
		}
		a.IsSingleImage = !hasAnyDiff
	}

	if a.IsSingleImage {
		return
	}

	if isSchema2 {
		providedSet := make(map[string]bool, len(a.Variant.ProvidedPoses))
		for _, rawKey := range a.Variant.ProvidedPoses {
			trimmed := strings.TrimSpace(rawKey)
			if trimmed == "" {
				continue
			}
			providedSet[trimmed] = true
			if ck := CanonicalPoseKey(trimmed); ck != "" {
				providedSet[ck] = true
			}
		}

		a.HasBlink = providedSet["idle_blink"] && a.IsCellNonEmpty(0, 2)

		wrCnt, wlCnt := 0, 0
		for i := 0; i < 8; i++ {
			if providedSet[fmt.Sprintf("walk_right_%d", i)] {
				wrCnt++
			}
			if providedSet[fmt.Sprintf("walk_left_%d", i)] {
				wlCnt++
			}
		}
		a.HasWalk = (wrCnt >= 2 || wlCnt >= 2) && rowNonEmptyCount(1) >= 2
		a.HasWave = providedSet["wave"] && a.IsCellNonEmpty(3, 1)

		fullJumpCnt := 0
		for _, jk := range [4]string{"jump_rise", "jump_apex", "jump_fall", "jump_land"} {
			if providedSet[jk] {
				fullJumpCnt++
			}
		}
		a.HasFullJump = fullJumpCnt >= 2 && rowHasNonEmpty(4)
		a.hasDedicatedHop = (providedSet["jump"] || providedSet["jump_hop"]) && a.IsCellNonEmpty(4, 1)
		a.HasHopCell = a.hasDedicatedHop || a.HasFullJump

		a.HasCustomHold = providedSet["hold"] && a.IsCellNonEmpty(4, 5)
		a.HasTilt = providedSet["tilt"] && a.IsCellNonEmpty(5, 1)
		a.HasSleep = providedSet["sleep"] && a.IsCellNonEmpty(6, 0)

		yarnCnt := 0
		for i := 0; i < 4; i++ {
			if providedSet[fmt.Sprintf("yarn_%d", i)] {
				yarnCnt++
			}
		}
		a.HasYarnRow = yarnCnt >= 2 && rowHasNonEmpty(7)
		a.HasRead = providedSet["read"] && a.IsCellNonEmpty(8, 1)

		gazeCnt := 0
		for _, gk := range [8]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"} {
			if providedSet[gk] {
				gazeCnt++
			}
		}
		a.HasGazeRows = (gazeCnt >= 2 || providedSet["gaze_right"] || providedSet["gaze_left"]) && (rowHasNonEmpty(9) || rowHasNonEmpty(10))
		return
	}

	a.HasWalk = a.Rows >= 2 && (a.Variant.WalkFrames >= 2 ||
		(a.Variant.WalkFrames == 0 && rowNonEmptyCount(1) >= 2 &&
			(a.cellsHaveVisualDiff(1, 0, 0, 0) || a.cellsHaveVisualDiff(1, 1, 1, 0) ||
				a.cellsHaveVisualDiff(1, 2, 1, 0) || a.cellsHaveVisualDiff(1, 4, 1, 0))))
	a.HasBlink = a.IsCellNonEmpty(0, 2) && a.cellsHaveVisualDiff(0, 2, 0, 0)
	a.HasWave = a.IsCellNonEmpty(3, 1) && a.cellsHaveVisualDiff(3, 1, 0, 0)
	a.HasFullJump = a.Rows >= 5 && a.Variant.JumpFrames >= 2 && rowHasNonEmpty(4)
	a.hasDedicatedHop = a.Rows >= 5 && a.IsCellNonEmpty(4, 1) && a.cellsHaveVisualDiff(4, 1, 0, 0)
	a.HasHopCell = a.HasFullJump || a.hasDedicatedHop
	a.HasCustomHold = a.IsCellNonEmpty(4, 5) && a.cellsHaveVisualDiff(4, 5, 0, 0)
	a.HasTilt = a.IsCellNonEmpty(5, 1) && a.cellsHaveVisualDiff(5, 1, 0, 0)
	a.HasSleep = a.IsCellNonEmpty(6, 0) && a.cellsHaveVisualDiff(6, 0, 0, 0)
	a.HasYarnRow = a.Rows >= 8 && rowHasNonEmpty(7) && (a.Variant.YarnFrames >= 2 ||
		(a.Variant.WalkFrames == 0 && a.IsCellNonEmpty(7, 0) && a.cellsHaveVisualDiff(7, 0, 0, 0)))
	a.HasRead = a.IsCellNonEmpty(8, 1) && a.cellsHaveVisualDiff(8, 1, 0, 0)
	a.HasGazeRows = a.Rows >= 11 && (rowHasNonEmpty(9) || rowHasNonEmpty(10)) && (a.Variant.GazeDirs >= 4 ||
		(a.Variant.GazeDirs == 0 && (a.cellsHaveVisualDiff(9, 0, 9, 4) || a.cellsHaveVisualDiff(9, 0, 10, 0) || a.cellsHaveVisualDiff(9, 4, 10, 4))))
}
