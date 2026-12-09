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

type poseCoreMetric struct {
	valid                                       bool
	bbox                                        image.Rectangle
	coreSize, coreH, coreBottom, coreCX, coreCY float64
}

func measurePoseCore(im *image.NRGBA) poseCoreMetric {
	if im == nil {
		return poseCoreMetric{}
	}
	bb, ok := findOpaqueBoundsInRect(im, im.Bounds(), 16)
	if !ok {
		return poseCoreMetric{}
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	r := maxInt(3, minInt(w, h)/28)
	hPass, mask, coreCnt := make([]bool, w*h), make([]bool, w*h), 0
	for y := 0; y < h; y++ {
		for x, run, row := 0, 0, y*im.Stride; x < w; x++ {
			if im.Pix[row+x*4+3] >= 128 {
				run++
			} else {
				run = 0
			}
			if x >= r && run >= 2*r+1 {
				hPass[y*w+(x-r)] = true
			}
		}
	}
	for x := 0; x < w; x++ {
		for y, run := 0, 0; y < h; y++ {
			if hPass[y*w+x] {
				run++
			} else {
				run = 0
			}
			if y >= r && run >= 2*r+1 {
				mask[(y-r)*w+x] = true
				coreCnt++
			}
		}
	}
	if coreCnt < 16 {
		coreCnt = 0
		for y := 0; y < h; y++ {
			for x, row := 0, y*im.Stride; x < w; x++ {
				if im.Pix[row+x*4+3] >= 48 {
					mask[y*w+x] = true
					coreCnt++
				}
			}
		}
	}
	if coreCnt == 0 {
		return poseCoreMetric{}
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
		for y, acc, tgt := 0, 0, maxInt(1, int(math.Ceil(float64(coreCnt)*p))); y < h; y++ {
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
		coreSize:   math.Sqrt(float64(coreCnt)),
		coreH:      math.Max(1.0, float64(y95-y05+1)),
		coreBottom: float64(y98 + 1),
		coreCX:     sumX / float64(coreCnt),
		coreCY:     sumY / float64(coreCnt),
	}
}

func isAirborneCenteredPoseKey(ck string) bool {
	return ck == "jump" || ck == "hold" || ck == "jump_hop" || ck == "jump_leap"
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
	case strings.HasPrefix(ck, "walk_right"), strings.HasPrefix(ck, "walk_left"),
		strings.HasPrefix(ck, "yarn"), isAirborneCenteredPoseKey(ck):
		return CanonicalIdleCoreH * 0.88
	default:
		return CanonicalIdleCoreH
	}
}

func renderNormalizedPoseCell(src *image.NRGBA, m poseCoreMetric, sc float64, ck string) *image.NRGBA {
	dw := clampInt(int(math.Round(float64(m.bbox.Dx())*sc)), 1, StandardCellW)
	dh := clampInt(int(math.Round(float64(m.bbox.Dy())*sc)), 1, StandardCellH)
	dx := clampInt(int(math.Round(float64(StandardCellW)*0.5-(m.coreCX-float64(m.bbox.Min.X))*sc)), 0, StandardCellW-dw)
	dy := clampInt(int(math.Round(float64(FootBaselineY)-(m.coreBottom-float64(m.bbox.Min.Y))*sc)), 0, StandardCellH-dh)
	if isAirborneCenteredPoseKey(ck) {
		dy = clampInt(int(math.Round(float64(StandardCellH)*0.5-(m.coreCY-float64(m.bbox.Min.Y))*sc)), 0, StandardCellH-dh)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	xdraw.CatmullRom.Scale(dst, image.Rect(dx, dy, dx+dw, dy+dh), src, m.bbox, xdraw.Over, nil)
	return dst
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

	var anchorKey string
	var anchor poseCoreMetric
	for _, pref := range []string{"idle_open", "idle_blink", "wave", "tilt", "gaze_up"} {
		for _, k := range keys {
			if CanonicalPoseKey(k) == pref && metrics[k].valid {
				anchorKey, anchor = k, metrics[k]
				break
			}
		}
		if anchor.valid {
			break
		}
	}
	for _, k := range keys {
		if !anchor.valid && metrics[k].valid {
			anchorKey, anchor = k, metrics[k]
		}
	}
	if !anchor.valid {
		for _, k := range keys {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
		}
		return outImgs, scales
	}

	maxFit := func(bb image.Rectangle) float64 {
		return math.Min(normalizeSafeW/float64(maxInt(1, bb.Dx())), normalizeSafeH/float64(maxInt(1, bb.Dy())))
	}
	rawDesired := func(k string, m poseCoreMetric) float64 {
		if k == anchorKey {
			return 1.0
		}
		ck := CanonicalPoseKey(k)
		switch {
		case strings.HasPrefix(ck, "walk_right"), strings.HasPrefix(ck, "walk_left"):
			// 侧身行走腐蚀核仅含头与躯干（四腿偏细被腐蚀），直接按二维核心质量对齐，避免用高度强拉把坐姿压小
			return (1.05 * anchor.coreSize) / m.coreSize
		case ck == "read":
			// 趴卧四肢收拢使腐蚀核心更致密，略提质量系数同时严格守住 <=0.74*anchorH 趴卧高度上限
			return math.Min((1.10*anchor.coreSize)/m.coreSize, (0.74*anchor.coreH)/m.coreH)
		case ck == "sleep":
			// 蜷睡圆团实体紧凑，略提质量系数同时严格守住 <=0.64*anchorH 蜷睡高度上限
			return math.Min((1.04*anchor.coreSize)/m.coreSize, (0.64*anchor.coreH)/m.coreH)
		case strings.HasPrefix(ck, "yarn"):
			return (1.00 * anchor.coreSize) / m.coreSize
		case ck == "jump_crouch":
			return math.Min((1.02*anchor.coreSize)/m.coreSize, (0.92*anchor.coreH)/m.coreH)
		case ck == "jump_land":
			return math.Min((1.02*anchor.coreSize)/m.coreSize, (0.95*anchor.coreH)/m.coreH)
		case isAirborneCenteredPoseKey(ck):
			return (0.98 * anchor.coreSize) / m.coreSize
		default:
			sc := anchor.coreH / m.coreH
			if ps := m.coreSize * sc; ps < 0.90*anchor.coreSize {
				sc = (0.90 * anchor.coreSize) / m.coreSize
			} else if ps > 1.10*anchor.coreSize {
				sc = (1.10 * anchor.coreSize) / m.coreSize
			}
			return sc
		}
	}

	desired := make(map[string]float64, len(poses))
	for _, prefix := range []string{"walk_right", "walk_left", "yarn"} {
		var gk []string
		var gs []float64
		for _, k := range keys {
			if m := metrics[k]; m.valid && strings.HasPrefix(CanonicalPoseKey(k), prefix) {
				gk = append(gk, k)
				gs = append(gs, rawDesired(k, m))
			}
		}
		if len(gs) > 0 {
			sort.Float64s(gs)
			med := clampFloat((gs[(len(gs)-1)/2]+gs[len(gs)/2])*0.5, 0.40, 2.40)
			for _, k := range gk {
				desired[k] = med
			}
		}
	}
	for _, k := range keys {
		m := metrics[k]
		if !m.valid {
			continue
		}
		if _, ok := desired[k]; !ok {
			desired[k] = clampFloat(rawDesired(k, m), 0.40, 2.40)
		}
	}

	// 将端坐锚点（含单张动作帧输入）双向对齐到统一端坐核心高度基准 CanonicalIdleCoreH
	anchorCK := CanonicalPoseKey(anchorKey)
	targetAnchorH := targetCanonicalCoreHForPose(anchorCK)
	anchorImg := poses[anchorKey]
	rIn := float64(maxInt(3, minInt(anchorImg.Bounds().Dx(), anchorImg.Bounds().Dy())/28))
	rOut := float64(maxInt(3, minInt(StandardCellW, StandardCellH)/28))
	spanIn := anchor.coreH/0.90 + 2.0*rIn
	spanOut := targetAnchorH/0.90 + 2.0*rOut
	anchorDesired := math.Max(0.01, desired[anchorKey])
	maxAnchorK := maxFit(anchor.bbox) / anchorDesired
	targetK := clampFloat((spanOut/math.Max(1.0, spanIn))/anchorDesired, 0.35, 2.80)
	targetK = math.Min(targetK, maxAnchorK)
	if probeSc := math.Min(anchorDesired*targetK, maxFit(anchor.bbox)); probeSc > 0 {
		probeCell := renderNormalizedPoseCell(anchorImg, anchor, probeSc, anchorCK)
		if pm := measurePoseCore(probeCell); pm.valid && pm.coreH > 1.0 {
			corr := (targetAnchorH/0.90 + 2.0*rOut) / (pm.coreH/0.90 + 2.0*rOut)
			targetK = math.Min(maxAnchorK, clampFloat((probeSc*corr)/anchorDesired, 0.35, 2.80))
		}
	}

	globalK := targetK
	groupCapSc := make(map[string]float64, 3)
	for _, prefix := range []string{"walk_right", "walk_left", "yarn"} {
		minGroupSc := math.MaxFloat64
		hasGroup := false
		for _, k := range keys {
			if m := metrics[k]; m.valid && strings.HasPrefix(CanonicalPoseKey(k), prefix) {
				scCand := math.Min(desired[k]*globalK, maxFit(m.bbox))
				if scCand < minGroupSc {
					minGroupSc = scCand
				}
				hasGroup = true
			}
		}
		if hasGroup {
			groupCapSc[prefix] = minGroupSc
		}
	}

	for _, k := range keys {
		m := metrics[k]
		if !m.valid {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
			continue
		}
		ck := CanonicalPoseKey(k)
		sc := math.Min(desired[k]*globalK, maxFit(m.bbox))
		for _, prefix := range []string{"walk_right", "walk_left", "yarn"} {
			if strings.HasPrefix(ck, prefix) {
				if gsc, ok := groupCapSc[prefix]; ok {
					sc = gsc
				}
				break
			}
		}
		scales[k] = sc
		outImgs[k] = renderNormalizedPoseCell(poses[k], m, sc, ck)
	}
	return outImgs, scales
}
