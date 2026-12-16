package main

import (
	"image"
	"math"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
)

const (
	CanonicalIdleCoreH = 132.0
	normalizeSafeW     = 184.0
	normalizeSafeH     = 188.0
)

var normalizedPoseGroups = [3]string{"walk_right", "walk_left", "yarn"}

type poseCoreMetric struct {
	valid                                       bool
	bbox                                        image.Rectangle
	coreSize, coreH, coreBottom, coreCX, coreCY float64
}

func poseErodeRadius(w, h int) int              { return max(3, min(w, h)/28) }
func poseCoreSpan(coreH float64, r int) float64 { return coreH/0.90 + 2.0*float64(r) }

func poseMaxFit(bb image.Rectangle) float64 {
	return math.Min(normalizeSafeW/float64(max(1, bb.Dx())), normalizeSafeH/float64(max(1, bb.Dy())))
}

func poseGroupKey(ck string) string {
	for _, g := range normalizedPoseGroups {
		if strings.HasPrefix(ck, g) {
			return g
		}
	}
	return ""
}

func measurePoseCore(im *image.NRGBA) poseCoreMetric {
	if im == nil {
		return poseCoreMetric{}
	}
	bb, ok := findOpaqueBoundsInRect(im, im.Bounds(), 16)
	origW, origH := im.Bounds().Dx(), im.Bounds().Dy()
	if !ok || origW <= 0 || origH <= 0 {
		return poseCoreMetric{}
	}
	work, scaleBackX, scaleBackY := im, 1.0, 1.0
	if origW > 512 || origH > 512 {
		fit := math.Min(512.0/float64(origW), 512.0/float64(origH))
		sw, sh := max(16, int(math.Round(float64(origW)*fit))), max(16, int(math.Round(float64(origH)*fit)))
		down := image.NewNRGBA(image.Rect(0, 0, sw, sh))
		xdraw.BiLinear.Scale(down, down.Bounds(), im, im.Bounds(), xdraw.Src, nil)
		work, scaleBackX, scaleBackY = down, float64(origW)/float64(sw), float64(origH)/float64(sh)
	}
	w, h := work.Bounds().Dx(), work.Bounds().Dy()
	r := poseErodeRadius(w, h)
	hPass, mask, coreCnt := make([]bool, w*h), make([]bool, w*h), 0
	for y := 0; y < h; y++ {
		for x, run, row := 0, 0, y*work.Stride; x < w; x++ {
			if work.Pix[row+x*4+3] >= 128 {
				if run++; x >= r && run >= 2*r+1 {
					hPass[y*w+(x-r)] = true
				}
			} else {
				run = 0
			}
		}
	}
	for x := 0; x < w; x++ {
		for y, run := 0, 0; y < h; y++ {
			if hPass[y*w+x] {
				if run++; y >= r && run >= 2*r+1 {
					mask[(y-r)*w+x] = true
					coreCnt++
				}
			} else {
				run = 0
			}
		}
	}
	if coreCnt < 16 {
		coreCnt = 0
		for i := range mask {
			if work.Pix[(i/w)*work.Stride+(i%w)*4+3] >= 48 {
				mask[i] = true
				coreCnt++
			}
		}
	}
	if coreCnt == 0 {
		return poseCoreMetric{}
	}
	compID, queue := make([]int, w*h), make([]int, 0, 256)
	bestComp, bestCnt, nextComp := 0, 0, 0
	for i, on := range mask {
		if !on || compID[i] != 0 {
			continue
		}
		nextComp++
		compID[i], queue = nextComp, append(queue[:0], i)
		for hd := 0; hd < len(queue); hd++ {
			cx, cy := queue[hd]%w, queue[hd]/w
			for _, d := range dirs4 {
				if nx, ny := cx+d[0], cy+d[1]; nx >= 0 && nx < w && ny >= 0 && ny < h {
					if ni := ny*w + nx; mask[ni] && compID[ni] == 0 {
						compID[ni], queue = nextComp, append(queue, ni)
					}
				}
			}
		}
		if len(queue) > bestCnt {
			bestComp, bestCnt = nextComp, len(queue)
		}
	}
	if bestComp > 0 && bestCnt > 0 && bestCnt < coreCnt {
		for i := range mask {
			mask[i] = compID[i] == bestComp
		}
		coreCnt = bestCnt
	}
	rowHist := make([]int, h)
	var sumX, sumY float64
	for i, on := range mask {
		if on {
			rowHist[i/w]++
			sumX, sumY = sumX+float64(i%w)+0.5, sumY+float64(i/w)+0.5
		}
	}
	qRow := func(p float64) int {
		for y, acc, tgt := 0, 0, max(1, int(math.Ceil(float64(coreCnt)*p))); y < h; y++ {
			if acc += rowHist[y]; acc >= tgt {
				return y
			}
		}
		return h - 1
	}
	y05, y95, y98 := qRow(0.05), qRow(0.95), qRow(0.98)
	return poseCoreMetric{
		valid:      true,
		bbox:       bb,
		coreSize:   math.Max(1.0, math.Sqrt(float64(coreCnt))*math.Sqrt(scaleBackX*scaleBackY)),
		coreH:      math.Max(1.0, float64(y95-y05+1)*scaleBackY),
		coreBottom: float64(y98+1) * scaleBackY,
		coreCX:     (sumX / float64(coreCnt)) * scaleBackX,
		coreCY:     (sumY / float64(coreCnt)) * scaleBackY,
	}
}

func isAirborneCenteredPoseKey(ck string) bool {
	switch ck {
	case "jump", "hold", "jump_hop", "jump_rise", "jump_apex", "jump_fall", "jump_leap", "jump_right", "jump_left":
		return true
	default:
		return false
	}
}

func targetCanonicalCoreHForPose(ck string) float64 {
	switch {
	case ck == "read":
		return CanonicalIdleCoreH * 0.72
	case ck == "sleep":
		return CanonicalIdleCoreH * 0.62
	case ck == "jump_crouch":
		return CanonicalIdleCoreH * 0.86
	case ck == "jump_land":
		return CanonicalIdleCoreH * 0.90
	case poseGroupKey(ck) != "" || isAirborneCenteredPoseKey(ck):
		return CanonicalIdleCoreH * 0.88
	default:
		return CanonicalIdleCoreH
	}
}

func renderNormalizedPoseCell(src *image.NRGBA, m poseCoreMetric, sc float64, ck string, liftPx float64) *image.NRGBA {
	dw := clampInt(int(math.Round(float64(m.bbox.Dx())*sc)), 1, StandardCellW)
	dh := clampInt(int(math.Round(float64(m.bbox.Dy())*sc)), 1, StandardCellH)
	dx := clampInt(int(math.Round(float64(StandardCellW)*0.5-(m.coreCX-float64(m.bbox.Min.X))*sc)), 0, StandardCellW-dw)
	targetY := float64(FootBaselineY) - liftPx - (m.coreBottom-float64(m.bbox.Min.Y))*sc
	if isAirborneCenteredPoseKey(ck) {
		targetY = float64(StandardCellH)*0.5 - (m.coreCY-float64(m.bbox.Min.Y))*sc
	}
	dy := clampInt(int(math.Round(targetY)), 0, StandardCellH-dh)
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	xdraw.CatmullRom.Scale(dst, image.Rect(dx, dy, dx+dw, dy+dh), src, m.bbox, xdraw.Over, nil)
	return dst
}

func pickNormalizeAnchor(keys []string, metrics map[string]poseCoreMetric) (string, poseCoreMetric) {
	for _, pref := range [5]string{"idle_open", "idle_blink", "wave", "tilt", "gaze_up"} {
		for _, k := range keys {
			if CanonicalPoseKey(k) == pref && metrics[k].valid {
				return k, metrics[k]
			}
		}
	}
	for _, k := range keys {
		if metrics[k].valid {
			return k, metrics[k]
		}
	}
	return "", poseCoreMetric{}
}

func NormalizeAcrossPoses(poses map[string]*image.NRGBA) (map[string]*image.NRGBA, map[string]float64) {
	outImgs, scales := make(map[string]*image.NRGBA, len(poses)), make(map[string]float64, len(poses))
	keys := make([]string, 0, len(poses))
	for k := range poses {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	metrics := make(map[string]poseCoreMetric, len(poses))
	for _, k := range keys {
		metrics[k] = measurePoseCore(poses[k])
	}
	anchorKey, anchor := pickNormalizeAnchor(keys, metrics)
	if !anchor.valid {
		for _, k := range keys {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
		}
		return outImgs, scales
	}

	rawDesired := func(k string, m poseCoreMetric) float64 {
		if k == anchorKey {
			return 1.0
		}
		mSize, mH, ck := math.Max(1.0, m.coreSize), math.Max(1.0, m.coreH), CanonicalPoseKey(k)
		switch grp := poseGroupKey(ck); {
		case grp == "walk_right" || grp == "walk_left":
			return (1.08 * anchor.coreSize) / mSize
		case ck == "read":
			return math.Min((1.10*anchor.coreSize)/mSize, (0.74*anchor.coreH)/mH)
		case ck == "sleep":
			return math.Min((1.04*anchor.coreSize)/mSize, (0.64*anchor.coreH)/mH)
		case grp == "yarn":
			return anchor.coreSize / mSize
		case ck == "jump_crouch":
			return math.Min((1.02*anchor.coreSize)/mSize, (0.92*anchor.coreH)/mH)
		case ck == "jump_land":
			return math.Min((1.02*anchor.coreSize)/mSize, (0.95*anchor.coreH)/mH)
		case isAirborneCenteredPoseKey(ck):
			return (0.98 * anchor.coreSize) / mSize
		default:
			return clampFloat(anchor.coreH/mH, (0.90*anchor.coreSize)/mSize, (1.10*anchor.coreSize)/mSize)
		}
	}

	desired := make(map[string]float64, len(poses))
	for _, grp := range normalizedPoseGroups {
		var gk []string
		var gs []float64
		for _, k := range keys {
			if m := metrics[k]; m.valid && poseGroupKey(CanonicalPoseKey(k)) == grp {
				gk, gs = append(gk, k), append(gs, rawDesired(k, m))
			}
		}
		if len(gs) > 0 {
			med := clampFloat(medianChannelFloat(gs), 0.40, 2.40)
			for _, k := range gk {
				desired[k] = med
			}
		}
	}
	for _, k := range keys {
		if m := metrics[k]; m.valid {
			if _, ok := desired[k]; !ok {
				desired[k] = clampFloat(rawDesired(k, m), 0.40, 2.40)
			}
		}
	}

	anchorCK, anchorImg := CanonicalPoseKey(anchorKey), poses[anchorKey]
	targetAnchorH := targetCanonicalCoreHForPose(anchorCK)
	rIn, rOut := poseErodeRadius(anchorImg.Bounds().Dx(), anchorImg.Bounds().Dy()), poseErodeRadius(StandardCellW, StandardCellH)
	anchorDesired := math.Max(0.01, desired[anchorKey])
	maxAnchorK := poseMaxFit(anchor.bbox) / anchorDesired
	globalK := math.Min(maxAnchorK, clampFloat((poseCoreSpan(targetAnchorH, rOut)/math.Max(1.0, poseCoreSpan(anchor.coreH, rIn)))/anchorDesired, 0.35, 2.80))
	if probeSc := math.Min(anchorDesired*globalK, poseMaxFit(anchor.bbox)); probeSc > 0 {
		if pm := measurePoseCore(renderNormalizedPoseCell(anchorImg, anchor, probeSc, anchorCK, 0)); pm.valid && pm.coreH > 1.0 {
			corr := poseCoreSpan(targetAnchorH, rOut) / poseCoreSpan(pm.coreH, rOut)
			globalK = math.Min(maxAnchorK, clampFloat((probeSc*corr)/anchorDesired, 0.35, 2.80))
		}
	}

	groupCapSc, groupMaxBot := make(map[string]float64, 3), make(map[string]float64, 2)
	for _, grp := range normalizedPoseGroups {
		minSc, maxBot, hasGroup, allStd := math.MaxFloat64, 0.0, false, true
		for _, k := range keys {
			if m := metrics[k]; m.valid && poseGroupKey(CanonicalPoseKey(k)) == grp {
				minSc = math.Min(minSc, math.Min(desired[k]*globalK, poseMaxFit(m.bbox)))
				if im := poses[k]; im != nil && im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH {
					maxBot = math.Max(maxBot, float64(m.bbox.Max.Y))
				} else {
					allStd = false
				}
				hasGroup = true
			}
		}
		if hasGroup {
			groupCapSc[grp] = minSc
			if allStd && grp != "yarn" && maxBot >= float64(FootBaselineY-14) {
				groupMaxBot[grp] = maxBot
			}
		}
	}

	for _, k := range keys {
		m := metrics[k]
		if !m.valid {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
			continue
		}
		ck := CanonicalPoseKey(k)
		sc, liftPx := math.Min(desired[k]*globalK, poseMaxFit(m.bbox)), 0.0
		if grp := poseGroupKey(ck); grp != "" {
			if gsc, ok := groupCapSc[grp]; ok {
				sc = gsc
			}
			if maxBot, ok := groupMaxBot[grp]; ok {
				if rawLift := maxBot - float64(m.bbox.Max.Y); rawLift >= 3.0 {
					liftPx = clampFloat(rawLift*sc, 0, 26.0)
				}
			}
		}
		scales[k], outImgs[k] = sc, renderNormalizedPoseCell(poses[k], m, sc, ck, liftPx)
	}
	return outImgs, scales
}
