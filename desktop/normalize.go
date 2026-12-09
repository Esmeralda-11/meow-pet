package main

import (
	"image"
	"math"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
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
	anchor := metrics["idle_open"]
	for _, k := range keys {
		if !anchor.valid && metrics[k].valid {
			anchor = metrics[k]
		}
	}
	if !anchor.valid {
		for _, k := range keys {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
		}
		return outImgs, scales
	}

	const (
		safeW        = 184.0
		safeH        = 188.0
		maxIdleCoreH = 134.0
	)
	maxFit := func(bb image.Rectangle) float64 {
		return math.Min(safeW/float64(maxInt(1, bb.Dx())), safeH/float64(maxInt(1, bb.Dy())))
	}
	rawDesired := func(k string, m poseCoreMetric) float64 {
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
		case ck == "jump", ck == "hold":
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
			med := clampFloat((gs[(len(gs)-1)/2]+gs[len(gs)/2])*0.5, 0.55, 1.85)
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
			desired[k] = clampFloat(rawDesired(k, m), 0.55, 1.85)
		}
	}

	globalK := 1.0
	if anchor.coreH > maxIdleCoreH {
		globalK = math.Min(globalK, maxIdleCoreH/anchor.coreH)
	}
	for _, k := range keys {
		m := metrics[k]
		if !m.valid || desired[k] <= 0 {
			continue
		}
		fitK := maxFit(m.bbox) / desired[k]
		globalK = math.Min(globalK, fitK)
	}
	globalK = math.Max(0.75, globalK)

	for _, k := range keys {
		m := metrics[k]
		if !m.valid {
			outImgs[k], scales[k] = cloneNRGBACell(poses[k]), 1.0
			continue
		}
		sc := math.Min(desired[k]*globalK, maxFit(m.bbox))
		scales[k] = sc
		dw := clampInt(int(math.Round(float64(m.bbox.Dx())*sc)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(m.bbox.Dy())*sc)), 1, StandardCellH)
		dx := clampInt(int(math.Round(float64(StandardCellW)*0.5-(m.coreCX-float64(m.bbox.Min.X))*sc)), 0, StandardCellW-dw)
		ck := CanonicalPoseKey(k)
		dy := clampInt(int(math.Round(float64(FootBaselineY)-(m.coreBottom-float64(m.bbox.Min.Y))*sc)), 0, StandardCellH-dh)
		if ck == "jump" || ck == "hold" {
			dy = clampInt(int(math.Round(float64(StandardCellH)*0.5-(m.coreCY-float64(m.bbox.Min.Y))*sc)), 0, StandardCellH-dh)
		}
		dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
		xdraw.CatmullRom.Scale(dst, image.Rect(dx, dy, dx+dw, dy+dh), poses[k], m.bbox, xdraw.Over, nil)
		outImgs[k] = dst
	}
	return outImgs, scales
}
