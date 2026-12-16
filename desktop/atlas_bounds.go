package main

import (
	"fmt"
	"image"
	"math"

	xdraw "golang.org/x/image/draw"
)

var (
	defaultFootAnchor = FootAnchor{FootY: 0.96, FootL: 0.24, FootR: 0.76}
	allGazePoseKeys   = [8]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"}
)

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

func quantileIdx(hist []int, total int, p float64) int {
	if len(hist) == 0 || total <= 0 {
		return 0
	}
	t, acc := clampInt(int(math.Ceil(float64(total)*p)), 1, total), 0
	for i, c := range hist {
		if acc += c; acc >= t {
			return i
		}
	}
	return len(hist) - 1
}

func measureCellFootMetrics(img *image.NRGBA, x0, y0, cw, ch, denomH int, sc *cellFootScratch) cellFootMetrics {
	res := cellFootMetrics{firstLy: -1, maxLocY: -1}
	if img == nil || cw <= 0 || ch <= 0 {
		return res
	}
	if denomH <= 0 {
		denomH = ch
	}
	var loc cellFootScratch
	if sc == nil {
		sc = &loc
	}
	sc.hPass, sc.coreMask = resetSlice(sc.hPass, cw*ch), resetSlice(sc.coreMask, cw*ch)
	sc.rowHist, sc.colHist = resetSlice(sc.rowHist, ch), resetSlice(sc.colHist, cw)

	er := max(2, min(cw, ch)/32)
	win := 2*er + 1
	for ly := 0; ly < ch; ly++ {
		off, run := (y0+ly)*img.Stride+x0*4, 0
		for lx := 0; lx < cw; lx++ {
			al := img.Pix[off+lx*4+3]
			if al > 20 {
				res.opaque++
				if res.firstLy < 0 {
					res.firstLy = ly
				}
			}
			if al > 24 {
				res.maxLocY = ly
			}
			if al >= 128 {
				if run++; lx >= er && run >= win {
					sc.hPass[ly*cw+lx-er] = true
				}
			} else {
				run = 0
			}
		}
	}

	core := 0
	for lx := 0; lx < cw; lx++ {
		run := 0
		for ly := 0; ly < ch; ly++ {
			if sc.hPass[ly*cw+lx] {
				if run++; ly >= er && run >= win {
					sc.coreMask[(ly-er)*cw+lx] = true
					core++
				}
			} else {
				run = 0
			}
		}
	}

	useCore, act := core >= 8, 0
	on := func(ly, lx int) bool {
		if useCore {
			return sc.coreMask[ly*cw+lx]
		}
		return res.opaque > 0 && img.Pix[(y0+ly)*img.Stride+(x0+lx)*4+3] > 20
	}
	for ly := 0; ly < ch; ly++ {
		for lx := 0; lx < cw; lx++ {
			if on(ly, lx) {
				sc.rowHist[ly]++
				act++
			}
		}
	}
	if act <= 0 {
		return res
	}

	yTop, y98 := quantileIdx(sc.rowHist, act, 0.02), quantileIdx(sc.rowHist, act, 0.98)
	bH, bTot := max(2, int(math.Ceil(float64(max(1, y98-yTop+1))*0.15))), 0
	acc := func(yLo, yHi int) {
		for ly := yLo; ly <= yHi && ly < ch; ly++ {
			for lx := 0; lx < cw; lx++ {
				if on(ly, lx) {
					sc.colHist[lx]++
					bTot++
				}
			}
		}
	}
	if acc(max(0, y98+1-bH), y98); bTot < 4 {
		clear(sc.colHist)
		bTot = 0
		acc(0, ch-1)
	}

	pawY, fl, fr := y98, 0.28, 0.72
	if bTot > 0 {
		x05, x95 := quantileIdx(sc.colHist, bTot, 0.05), quantileIdx(sc.colHist, bTot, 0.95)
		fl = clampFloat(float64(x05)/float64(cw), 0.02, 0.90)
		fr = clampFloat(float64(x95+1)/float64(cw), fl+0.06, 0.98)
		xLo, xHi := clampInt(x05, 0, cw-1), clampInt(max(x05, x95), 0, cw-1)
		for ly := ch - 1; ly >= 0; ly-- {
			off, hit := (y0+ly)*img.Stride+x0*4, false
			for lx := xLo; lx <= xHi && !hit; lx++ {
				hit = img.Pix[off+lx*4+3] > 32
			}
			if hit {
				pawY = ly
				break
			}
		}
	}
	res.hasFoot, res.footL, res.footR = true, fl, fr
	res.footY = clampFloat(float64(pawY+1)/float64(denomH), 0.50, 1.00)
	return res
}

func roundAnchor4(v float64) float64 { return math.Round(v*10000) / 10000 }

func ComputeImageFootAnchor(im *image.NRGBA) FootAnchor {
	if im != nil && im.Bounds().Dx() > 0 && im.Bounds().Dy() > 0 {
		if m := measureCellFootMetrics(im, 0, 0, im.Bounds().Dx(), im.Bounds().Dy(), im.Bounds().Dy(), nil); m.hasFoot {
			return FootAnchor{FootY: roundAnchor4(m.footY), FootL: roundAnchor4(m.footL), FootR: roundAnchor4(m.footR)}
		}
	}
	return defaultFootAnchor
}

func isValidWalkFrame(im *image.NRGBA) bool {
	return im != nil && im.Bounds().Dx() >= 8 && im.Bounds().Dy() >= 8 && countCellOpaquePixels(im) >= 5
}

func DetectWalkGaitWarning(frames []*image.NRGBA) string {
	const sw, sh = 48, 24
	var samples [][]uint8
	for _, im := range frames {
		if !isValidWalkFrame(im) {
			continue
		}
		b := im.Bounds()
		y0 := b.Min.Y + int(math.Floor(float64(b.Dy())*0.54))
		y1 := clampInt(b.Min.Y+int(math.Floor(float64(b.Dy())*0.98)), y0+1, b.Max.Y)
		g := image.NewNRGBA(image.Rect(0, 0, sw, sh))
		xdraw.BiLinear.Scale(g, g.Bounds(), im, image.Rect(b.Min.X, y0, b.Max.X, y1), xdraw.Src, nil)
		act := 0
		for o := 3; o < sw*sh*4; o += 4 {
			if g.Pix[o] > 30 {
				act++
			}
		}
		if act < 18 {
			return ""
		}
		samples = append(samples, g.Pix)
	}
	if len(samples) < 4 {
		return ""
	}
	diff := func(i, j int) float64 {
		a, b, tot, cnt := samples[i], samples[j], 0, 0
		for o := 0; o < sw*sh*4; o += 4 {
			if a[o+3] > 30 || b[o+3] > 30 {
				cnt++
				tot += absInt(int(a[o])-int(b[o])) + absInt(int(a[o+1])-int(b[o+1])) + absInt(int(a[o+2])-int(b[o+2])) + absInt(int(a[o+3])-int(b[o+3]))
			}
		}
		if cnt == 0 {
			return 0
		}
		return float64(tot) / float64(cnt*1020)
	}
	maxD := 0.0
	for i := range samples {
		for j := i + 1; j < len(samples); j++ {
			maxD = math.Max(maxD, diff(i, j))
		}
	}
	if maxD < 0.04 {
		return "frozen"
	}
	if h := len(samples) / 2; diff(0, h) < 0.042 && diff(1, (1+h)%len(samples)) < 0.042 {
		return "no_swap"
	}
	return ""
}

func DetectWalkWarningFromMap(poseMap map[string]*image.NRGBA) string {
	var w [2]string
	for idx, pfx := range [2]string{"walk_right", "walk_left"} {
		var dir []*image.NRGBA
		for i := 0; i < 8; i++ {
			im := poseMap[fmt.Sprintf("%s_%d", pfx, i)]
			if im == nil && i == 0 {
				im = poseMap[pfx]
			}
			dir = append(dir, im)
		}
		w[idx] = DetectWalkGaitWarning(dir)
	}
	for _, code := range [2]string{"frozen", "no_swap"} {
		if w[0] == code || w[1] == code {
			return code
		}
	}
	return ""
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

func countProvidedIndexed(set map[string]bool, pfx string, limit int) (n int) {
	for i := 0; i < limit; i++ {
		if set[fmt.Sprintf("%s_%d", pfx, i)] {
			n++
		}
	}
	return n
}

func (a *SpriteAtlas) rowCnt(r int) int {
	if r >= 0 && r < a.Rows {
		return len(a.rowValidCols[r])
	}
	return 0
}

func (a *SpriteAtlas) finalizeLogicalBounds(rawBot []float64) {
	for r := 0; r < a.Rows; r++ {
		a.rowValidCols[r] = a.rowValidCols[r][:0]
		for c := 0; c < a.Cols; c++ {
			if a.cellNonEmpty[r*a.Cols+c] {
				a.rowValidCols[r] = append(a.rowValidCols[r], c)
			}
		}
	}
	rest := 0.94
	if len(rawBot) > 0 && rawBot[0] > 0 {
		rest = clampFloat(rawBot[0], 0.72, 1.00)
	}
	if a.IsCellNonEmpty(0, 0) {
		a.fallbackRow, a.fallbackCol, a.hasValidFallback = 0, 0, true
	} else {
		for r := 0; r < a.Rows && !a.hasValidFallback; r++ {
			if len(a.rowValidCols[r]) > 0 {
				a.fallbackRow, a.fallbackCol, a.hasValidFallback = r, a.rowValidCols[r][0], true
			}
		}
	}
	for i, v := range rawBot {
		a.bottomYRatios[i] = rest
		if v > 0 {
			a.bottomYRatios[i] = clampFloat(v, 0.72, 1.00)
		}
	}
}

func (a *SpriteAtlas) applyDeclarativeCaps(set map[string]bool) {
	a.HasBlink = set["idle_blink"] && a.IsCellNonEmpty(0, 2)
	a.HasWalk = (countProvidedIndexed(set, "walk_right", 8) >= 2 || countProvidedIndexed(set, "walk_left", 8) >= 2) && a.rowCnt(1) >= 2
	a.HasWave = set["wave"] && a.IsCellNonEmpty(3, 1)
	a.HasFullJump = countProvidedKeys(set, "jump_rise", "jump_apex", "jump_fall", "jump_land") >= 2 && a.rowCnt(4) > 0
	a.hasDedicatedHop = (set["jump"] || set["jump_hop"]) && a.IsCellNonEmpty(4, 1)
	a.HasHopCell = a.hasDedicatedHop || a.HasFullJump
	a.HasCustomHold = set["hold"] && a.IsCellNonEmpty(4, 5)
	a.HasTilt, a.HasSleep, a.HasRead = set["tilt"] && a.IsCellNonEmpty(5, 1), set["sleep"] && a.IsCellNonEmpty(6, 0), set["read"] && a.IsCellNonEmpty(8, 1)
	a.HasYarnRow = countProvidedIndexed(set, "yarn", 4) >= 2 && a.rowCnt(7) > 0
	gCnt := countProvidedKeys(set, allGazePoseKeys[:]...)
	hGaze := countProvidedKeys(set, "gaze_right", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul") > 0
	a.HasGazeRows = (gCnt >= 2 || hGaze) && (a.rowCnt(9) > 0 || a.rowCnt(10) > 0)
}

func (a *SpriteAtlas) computeSparseBounds() {
	nPhys := a.PhysRows * a.PhysCols
	if nPhys <= 0 {
		return
	}
	slots, set := make(map[string]int, max(1, len(a.Variant.FrameIndex))), make(map[string]bool, max(1, len(a.Variant.ProvidedPoses)+len(a.Variant.FrameIndex)))
	for _, pk := range a.Variant.ProvidedPoses {
		if ck := CanonicalPoseKey(pk); ck != "" {
			set[ck] = true
		}
	}
	if a.Variant.Layout == "sparse-v3" && len(a.Variant.FrameIndex) > 0 {
		for rk, s := range a.Variant.FrameIndex {
			if ck := CanonicalPoseKey(rk); ck != "" && s >= 0 && s < nPhys {
				if _, ok := slots[ck]; !ok || rk == ck {
					slots[ck] = s
				}
				if len(a.Variant.ProvidedPoses) == 0 {
					set[ck] = true
				}
			}
		}
	} else if a.Variant.Layout == "sparse-v3" && len(set) > 0 {
		keys := make([]string, 0, len(set))
		for ck := range set {
			keys = append(keys, ck)
		}
		for s, ck := range orderedSparsePoseKeys(keys) {
			if s < nPhys {
				slots[ck] = s
			}
		}
	} else {
		slots["idle_open"], set["idle_open"] = 0, true
	}

	okSlot, faSlot, b := make([]bool, nPhys), make([]FrameAnchor, nPhys), a.sheet.Bounds()
	var sc cellFootScratch
	for ck, s := range slots {
		fa := a.Variant.FrameAnchors[ck]
		if fa.FootY <= 0 {
			for rk, rfa := range a.Variant.FrameAnchors {
				if CanonicalPoseKey(rk) == ck && rfa.FootY > 0 {
					fa = rfa
					break
				}
			}
		}
		if fa.FootY > 0 {
			okSlot[s], faSlot[s] = true, fa
			continue
		}
		x0, y0 := b.Min.X+(s%a.PhysCols)*a.CellW, b.Min.Y+(s/a.PhysCols)*a.CellH
		if cw, ch := min(a.CellW, b.Max.X-x0), min(a.CellH, b.Max.Y-y0); cw > 0 && ch > 0 {
			if m := measureCellFootMetrics(a.sheet, x0, y0, cw, ch, a.CellH, &sc); m.opaque >= 20 {
				okSlot[s], faSlot[s] = true, frameAnchorFromMetrics(m, a.CellH)
			}
		}
	}

	rawBot := make([]float64, a.Rows*a.Cols)
	bind := func(r, c, s int, flip bool) {
		if r >= 0 && r < a.Rows && c >= 0 && c < a.Cols && s >= 0 && s < nPhys && okSlot[s] {
			idx, fa := r*a.Cols+c, faSlot[s]
			a.cellPhys[idx], a.cellFlip[idx], a.cellNonEmpty[idx] = s, flip, true
			a.topYRatios[idx], rawBot[idx], a.footYRatios[idx] = fa.TopY, fa.BottomY, fa.FootY
			if flip {
				a.footLeftRatios[idx], a.footRightRatios[idx] = 1.0-fa.FootR, 1.0-fa.FootL
			} else {
				a.footLeftRatios[idx], a.footRightRatios[idx] = fa.FootL, fa.FootR
			}
		}
	}
	bindRow := func(r, s int) {
		for c := 0; c < 8; c++ {
			bind(r, c, s, false)
		}
	}
	first := func(keys ...string) (int, bool) {
		for _, k := range keys {
			if s, ok := slots[k]; set[k] && ok && s >= 0 && s < nPhys && okSlot[s] {
				return s, true
			}
		}
		return -1, false
	}

	idle, ok := first("idle_open")
	for s := 0; !ok && s < nPhys; s++ {
		if okSlot[s] {
			idle, ok = s, true
		}
	}
	if !ok {
		return
	}
	bind(0, 0, idle, false)
	if a.Variant.SingleImage || (len(set) == 1 && set["idle_open"]) {
		a.IsSingleImage, a.Asymmetric = true, false
		a.finalizeLogicalBounds(rawBot)
		return
	}
	if bs, ok := first("idle_blink"); ok {
		for c, s := range [8]int{idle, idle, bs, bs, bs, idle, idle, idle} {
			bind(0, c, s, false)
		}
	}

	var wr, wl [8]int
	wrN, wlN, wrExt, wlExt := 0, 0, false, false
	for i := 0; i < 8; i++ {
		wr[i], wl[i] = -1, -1
		if s, ok := first(fmt.Sprintf("walk_right_%d", i)); ok {
			wr[i], wrN, wrExt = s, wrN+1, wrExt || i >= 4
		}
		if s, ok := first(fmt.Sprintf("walk_left_%d", i)); ok {
			wl[i], wlN, wlExt = s, wlN+1, wlExt || i >= 4
		}
	}
	a.Asymmetric = wrN >= 2 && wlN >= 2
	pickW := func(arr [8]int, ext bool, i int) int {
		if arr[i] >= 0 {
			return arr[i]
		}
		if !ext && i >= 4 {
			return arr[i%4]
		}
		return -1
	}
	for i := 0; i < 8; i++ {
		if wrN >= 2 {
			rs := pickW(wr, wrExt, i)
			bind(1, i, rs, false)
			if a.Asymmetric {
				bind(2, i, pickW(wl, wlExt, i), false)
			} else {
				bind(2, i, rs, true)
			}
		} else if wlN >= 2 {
			ls := pickW(wl, wlExt, i)
			bind(1, i, ls, true)
			bind(2, i, ls, false)
		}
	}

	if ws, ok := first("wave"); ok {
		b5 := ws
		if bs, okB := first("idle_blink"); okB {
			b5 = bs
		}
		for c, s := range [8]int{idle, ws, ws, ws, ws, b5, ws, idle} {
			bind(3, c, s, false)
		}
	}
	if _, ok := first("jump", "jump_hop", "jump_rise", "jump_apex", "jump_fall", "jump_land"); ok {
		for c, ks := range [5][]string{
			{"jump_rise", "jump", "jump_hop", "jump_apex"}, {"jump_hop", "jump", "jump_rise", "jump_apex"},
			{"jump_apex", "jump", "jump_hop", "jump_rise"}, {"jump_fall", "jump_apex", "jump", "jump_hop"},
			{"jump_land", "jump_fall", "jump", "jump_hop"},
		} {
			if s, okS := first(ks...); okS {
				bind(4, c, s, false)
			}
		}
		a.HasDirectionalJump, a.HasFrontJump = a.Variant.DirectionalJump, a.Variant.FrontJump
	}
	if s, ok := first("hold"); ok {
		bind(4, 5, s, false)
	}
	for _, pr := range [3]struct {
		r int
		k string
	}{{5, "tilt"}, {6, "sleep"}, {8, "read"}} {
		if s, ok := first(pr.k); ok {
			bindRow(pr.r, s)
		}
	}
	var yarn []int
	for i := 0; i < 4; i++ {
		if s, ok := first(fmt.Sprintf("yarn_%d", i)); ok {
			yarn = append(yarn, s)
		}
	}
	if len(yarn) >= 2 {
		for c := 0; c < 8; c++ {
			s, ok := first(fmt.Sprintf("yarn_%d", c/2))
			if !ok {
				s = yarn[(c/2)%len(yarn)]
			}
			bind(7, c, s, false)
		}
	}

	type ref struct {
		s    int
		flip bool
	}
	cardN, diagN := 0, 0
	for i, gk := range allGazePoseKeys {
		if _, ok := first(gk); ok {
			if i < 4 {
				cardN++
			} else {
				diagN++
			}
		}
	}
	_, hasGR := first("gaze_right")
	_, hasGL := first("gaze_left")
	if cardN+diagN >= 2 || hasGR || hasGL || diagN > 0 {
		iRef := ref{idle, false}
		pair := func(pri, mir string, fb ref) ref {
			if s, ok := first(pri); ok {
				return ref{s, false}
			}
			if s, ok := first(mir); mir != "" && ok {
				return ref{s, true}
			}
			return fb
		}
		gU, gD, gR, gL := pair("gaze_up", "", iRef), pair("gaze_down", "", iRef), pair("gaze_right", "gaze_left", iRef), pair("gaze_left", "gaze_right", iRef)
		if diagN > 0 {
			fbR, fbL, fbDR, fbDL := gU, gU, gD, gD
			if hasGR || hasGL {
				fbR, fbL, fbDR, fbDL = gR, gL, gR, gL
			}
			dirs := [8]ref{gU, pair("gaze_ur", "gaze_ul", fbR), gR, pair("gaze_dr", "gaze_dl", fbDR), gD, pair("gaze_dl", "gaze_dr", fbDL), gL, pair("gaze_ul", "gaze_ur", fbL)}
			for sec := 0; sec < 16; sec++ {
				d := dirs[((sec+1)/2)%8]
				bind(9+sec/8, sec%8, d.s, d.flip)
			}
		} else {
			for sec, d := range [16]ref{gU, gU, gR, gR, gR, gR, gD, gD, gD, gD, gL, gL, gL, gL, gL, gU} {
				bind(9+sec/8, sec%8, d.s, d.flip)
			}
		}
	}

	a.finalizeLogicalBounds(rawBot)
	valid := make(map[string]bool, len(set))
	for k := range set {
		if s, ok := slots[k]; ok && s >= 0 && s < nPhys && okSlot[s] {
			valid[k] = true
		}
	}
	a.applyDeclarativeCaps(valid)
}

func (a *SpriteAtlas) computeBounds() {
	if a.sheet == nil {
		return
	}
	a.HasHoldSwayLeft, a.HasHoldSwayRight, a.HasBlink, a.HasWalk, a.HasWave = false, false, false, false, false
	a.HasHopCell, a.HasFullJump, a.HasCustomHold, a.HasTilt, a.HasSleep = false, false, false, false, false
	a.HasYarnRow, a.HasRead, a.HasGazeRows, a.HasDirectionalJump, a.HasFrontJump = false, false, false, false, false
	a.IsSingleImage, a.hasDedicatedHop, a.hasValidFallback = false, false, false

	if a.Variant.Layout == "sparse-v3" || a.Variant.Layout == "single-image" || (a.PhysCols == 1 && a.PhysRows == 1 && a.Rows == 11) {
		a.computeSparseBounds()
		return
	}

	b := a.sheet.Bounds()
	w, h, rawBot := b.Dx(), b.Dy(), make([]float64, a.Rows*a.Cols)
	var sc cellFootScratch
	for r := 0; r < a.Rows; r++ {
		y0, ch := r*a.CellH, min(h, (r+1)*a.CellH)-r*a.CellH
		for c := 0; ch > 0 && c < a.Cols; c++ {
			x0, cw := c*a.CellW, min(w, (c+1)*a.CellW)-c*a.CellW
			if cw <= 0 {
				continue
			}
			m, idx := measureCellFootMetrics(a.sheet, x0, y0, cw, ch, a.CellH, &sc), r*a.Cols+c
			if a.cellNonEmpty[idx] = m.opaque >= 20; a.cellNonEmpty[idx] {
				a.cellPhys[idx] = idx
			}
			if m.firstLy >= 0 {
				a.topYRatios[idx] = float64(m.firstLy) / float64(ch)
			}
			if m.maxLocY >= 0 && a.CellH > 0 {
				rawBot[idx] = float64(m.maxLocY+1) / float64(a.CellH)
			}
			if m.hasFoot {
				a.footLeftRatios[idx], a.footRightRatios[idx] = m.footL, m.footR
				if a.CellH > 0 {
					a.footYRatios[idx] = m.footY
				}
			}
			if r == 4 && m.opaque >= 24 {
				a.HasHoldSwayLeft, a.HasHoldSwayRight = a.HasHoldSwayLeft || c == 6, a.HasHoldSwayRight || c == 7
			}
		}
	}

	a.finalizeLogicalBounds(rawBot)
	if a.Rows >= 5 {
		a.HasDirectionalJump, a.HasFrontJump = a.Variant.DirectionalJump, a.Variant.FrontJump
	}
	if a.Variant.SingleImage {
		a.IsSingleImage = true
		return
	}
	if a.Variant.PoseSchema >= 2 || len(a.Variant.ProvidedPoses) > 0 {
		set := make(map[string]bool, len(a.Variant.ProvidedPoses)*2)
		for _, rk := range a.Variant.ProvidedPoses {
			if t := trimStr(rk); t != "" {
				set[t], set[CanonicalPoseKey(t)] = true, true
			}
		}
		a.applyDeclarativeCaps(set)
		return
	}

	type digest [16][4]uint8
	digs := make(map[int]digest, 20)
	getDig := func(r, c int) (d digest, ok bool) {
		if !a.IsCellNonEmpty(r, c) || r >= a.PhysRows || c >= a.PhysCols {
			return d, false
		}
		idx := r*a.Cols + c
		if d, ok = digs[idx]; ok {
			return d, true
		}
		x0, y0 := b.Min.X+c*a.CellW, b.Min.Y+r*a.CellH
		cw, ch := min(a.CellW, b.Max.X-x0), min(a.CellH, b.Max.Y-y0)
		if cw < 4 || ch < 4 {
			return d, false
		}
		for bi := 0; bi < 16; bi++ {
			bx, by := bi&3, bi>>2
			var sr, sg, sb, sa, cnt int
			for y := y0 + (by*ch)/4; y < y0+((by+1)*ch)/4; y += 3 {
				off := (y - b.Min.Y) * a.sheet.Stride
				for x := x0 + (bx*cw)/4; x < x0+((bx+1)*cw)/4; x += 3 {
					p := off + (x-b.Min.X)*4
					al := int(a.sheet.Pix[p+3])
					sr, sg, sb = sr+int(a.sheet.Pix[p])*al/255, sg+int(a.sheet.Pix[p+1])*al/255, sb+int(a.sheet.Pix[p+2])*al/255
					sa, cnt = sa+al, cnt+1
				}
			}
			if cnt > 0 {
				d[bi] = [4]uint8{uint8(sr / cnt), uint8(sg / cnt), uint8(sb / cnt), uint8(sa / cnt)}
			}
		}
		digs[idx] = d
		return d, true
	}
	diff := func(r1, c1, r2, c2 int) bool {
		d1, ok1 := getDig(r1, c1)
		d2, ok2 := getDig(r2, c2)
		if !ok1 || !ok2 {
			return false
		}
		tot := 0
		for i := 0; i < 16; i++ {
			bd := absInt(int(d1[i][0])-int(d2[i][0])) + absInt(int(d1[i][1])-int(d2[i][1])) + absInt(int(d1[i][2])-int(d2[i][2])) + absInt(int(d1[i][3])-int(d2[i][3]))
			if bd > 12 {
				return true
			}
			tot += bd
		}
		return tot > 24
	}
	diffIdle := func(r, c int) bool { return diff(r, c, 0, 0) }

	if a.Variant.WalkFrames == 1 && a.Variant.JumpFrames == 0 && a.Variant.YarnFrames == 0 && a.Variant.GazeDirs == 0 {
		a.IsSingleImage = true
		for _, rc := range [][2]int{{0, 2}, {1, 0}, {1, 1}, {3, 1}, {4, 1}, {4, 5}, {5, 1}, {6, 0}, {7, 0}, {8, 1}, {9, 0}, {9, 4}, {10, 0}, {10, 4}} {
			if diffIdle(rc[0], rc[1]) {
				a.IsSingleImage = false
				break
			}
		}
		if a.IsSingleImage {
			return
		}
	}

	a.HasWalk = a.Rows >= 2 && (a.Variant.WalkFrames >= 2 || (a.Variant.WalkFrames == 0 && a.rowCnt(1) >= 2 &&
		(diff(1, 0, 0, 0) || diff(1, 1, 1, 0) || diff(1, 2, 1, 0) || diff(1, 4, 1, 0))))
	a.HasBlink, a.HasWave = diffIdle(0, 2), diffIdle(3, 1)
	a.HasFullJump, a.hasDedicatedHop = a.Rows >= 5 && a.Variant.JumpFrames >= 2 && a.rowCnt(4) > 0, a.Rows >= 5 && diffIdle(4, 1)
	a.HasHopCell = a.HasFullJump || a.hasDedicatedHop
	a.HasCustomHold, a.HasTilt, a.HasSleep, a.HasRead = diffIdle(4, 5), diffIdle(5, 1), diffIdle(6, 0), diffIdle(8, 1)
	a.HasYarnRow = a.Rows >= 8 && a.rowCnt(7) > 0 && (a.Variant.YarnFrames >= 2 || (a.Variant.WalkFrames == 0 && diffIdle(7, 0)))
	a.HasGazeRows = a.Rows >= 11 && (a.rowCnt(9) > 0 || a.rowCnt(10) > 0) && (a.Variant.GazeDirs >= 4 ||
		(a.Variant.GazeDirs == 0 && (diff(9, 0, 9, 4) || diff(9, 0, 10, 0) || diff(9, 4, 10, 4))))
}
