package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

func decodeBase64Payload(raw string) ([]byte, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" { return nil, "", errors.New("缺少图片数据") }
	ext := ".png"
	if strings.HasPrefix(s, "data:") {
		idx := strings.Index(s, ",")
		if idx < 0 { return nil, "", errors.New("无效的 DataURL 图片数据") }
		meta := strings.ToLower(s[:idx])
		switch {
		case strings.Contains(meta, "webp"): ext = ".webp"
		case strings.Contains(meta, "jpeg"), strings.Contains(meta, "jpg"): ext = ".jpg"
		case strings.Contains(meta, "gif"): ext = ".gif"
		}
		s = s[idx+1:]
	}
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' { return -1 }
		return r
	}, s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		if b, err = base64.RawStdEncoding.DecodeString(s); err != nil {
			return nil, "", fmt.Errorf("图片 Base64 解码失败: %w", err)
		}
	}
	if len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		ext = ".webp"
	} else if len(b) >= 4 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G' {
		ext = ".png"
	} else if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		ext = ".jpg"
	}
	return b, ext, nil
}

func decodeNRGBAFromBase64(raw string) (*image.NRGBA, error) {
	b, _, err := decodeBase64Payload(raw)
	if err != nil { return nil, err }
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil { return nil, fmt.Errorf("无法解析图片: %w", err) }
	return toNRGBA(im), nil
}

func encodePNGBytes(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil { return nil, err }
	return buf.Bytes(), nil
}

func encodePNGDataURL(im image.Image) (string, error) {
	b, err := encodePNGBytes(im)
	if err != nil { return "", err }
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

func findProjectionValleySplit(proj []int, total int) int {
	if total <= 2 { return maxInt(1, total/2) }
	lo := clampInt(int(math.Round(float64(total)*0.32)), 1, total-2)
	hi := clampInt(int(math.Round(float64(total)*0.68)), lo, total-1)
	mid := float64(total) * 0.5

	bestZeroStart, bestZeroEnd, bestZeroLen := -1, -1, 0
	bestZeroDist := math.MaxFloat64
	runStart := -1
	for i := lo; i <= hi+1; i++ {
		if i <= hi && proj[i] == 0 {
			if runStart < 0 { runStart = i }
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
	if bestZeroLen > 0 { return clampInt((bestZeroStart+bestZeroEnd+1)/2, lo, hi) }

	rad := clampInt(total/64, 1, 6)
	bestIdx, bestSum, bestDist := clampInt(total/2, lo, hi), int(^uint(0)>>1), math.MaxFloat64
	for i := lo; i <= hi; i++ {
		sum := 0
		for d := -rad; d <= rad; d++ { sum += proj[clampInt(i+d, 0, total-1)] }
		dist := math.Abs(float64(i) - mid)
		if sum < bestSum || (sum == bestSum && dist < bestDist) {
			bestSum, bestDist, bestIdx = sum, dist, i
		}
	}
	return bestIdx
}

// SliceBatch2x2 执行纯色底去底、[32%..68%] 最小投影谷底防切耳十字切分与统一脚底基线对齐，输出 4 张 192×208 透明帧。
func SliceBatch2x2(img *image.NRGBA) (cells [4]*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	for i := range cells { cells[i] = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }
	if img == nil || img.Bounds().Dx() < 4 || img.Bounds().Dy() < 4 {
		return cells, false, false, false, "#3c6117"
	}
	work, hadAlpha, stripped, domHex, messy := stripSolidBackgroundCanvas(img)
	if messy { return cells, false, false, true, domHex }

	w, h := work.Bounds().Dx(), work.Bounds().Dy()
	colProj, rowProj := make([]int, w), make([]int, h)
	for y := 0; y < h; y++ {
		row := y * work.Stride
		for x := 0; x < w; x++ {
			if a := work.Pix[row+x*4+3]; a > 18 {
				colProj[x] += int(a)
				rowProj[y] += int(a)
			}
		}
	}

	splitX, splitY := findProjectionValleySplit(colProj, w), findProjectionValleySplit(rowProj, h)
	quads := [4]image.Rectangle{
		image.Rect(0, 0, splitX, splitY), image.Rect(splitX, 0, w, splitY),
		image.Rect(0, splitY, splitX, h), image.Rect(splitX, splitY, w, h),
	}

	var bboxes [4]image.Rectangle
	var hasBox [4]bool
	maxBW, maxBH := 1, 1
	for i, q := range quads {
		if bb, ok := findOpaqueBoundsInRect(work, q, 18); ok {
			bboxes[i], hasBox[i] = bb, true
			if bb.Dx() > maxBW { maxBW = bb.Dx() }
			if bb.Dy() > maxBH { maxBH = bb.Dy() }
		}
	}

	unifiedScale := math.Min(172.0/float64(maxBW), 188.0/float64(maxBH))
	for i := 0; i < 4; i++ {
		if !hasBox[i] { continue }
		bb := bboxes[i]
		dw := clampInt(int(math.Round(float64(bb.Dx())*unifiedScale)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*unifiedScale)), 1, FootBaselineY)
		dstX, dstY := (StandardCellW-dw)/2, FootBaselineY-dh
		xdraw.CatmullRom.Scale(cells[i], image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
	}
	if hasBox[0] { domHex = dominantColorHex(cells[0]) }
	return cells, hadAlpha, stripped, false, domHex
}

func cloneNRGBACell(src *image.NRGBA) *image.NRGBA {
	if src == nil { return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func mirrorNRGBACell(src *image.NRGBA) *image.NRGBA {
	cp := cloneNRGBACell(src)
	flipHorizontalNRGBA(cp)
	return cp
}

func fitOpaqueToStandardCell(work *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	if work == nil { return dst }
	bb, ok := findOpaqueBoundsInRect(work, work.Bounds(), 18)
	if !ok { return dst }
	baseFit := 1.0
	if work.Bounds().Dx() != StandardCellW || work.Bounds().Dy() != StandardCellH || bb.Dx() > 184 || bb.Dy() > 200 {
		baseFit = math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
	}
	dw := clampInt(int(math.Round(float64(bb.Dx())*baseFit)), 1, StandardCellW)
	dh := clampInt(int(math.Round(float64(bb.Dy())*baseFit)), 1, FootBaselineY)
	dstX, dstY := (StandardCellW-dw)/2, FootBaselineY-dh
	xdraw.CatmullRom.Scale(dst, image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
	return dst
}

func normalizePoseCell192x208(im *image.NRGBA) (*image.NRGBA, error) {
	if im == nil || im.Bounds().Dx() < 1 || im.Bounds().Dy() < 1 { return nil, errors.New("缺少动作帧图片") }
	if im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		return cloneNRGBACell(im), nil
	}
	work := toNRGBA(im)
	if !HasAlphaTransparency(work) {
		var messy bool
		work, _, _, _, messy = stripSolidBackgroundCanvas(work)
		if messy { return nil, newWorkshopErr(422, "messy_photo", messyPhotoGuidance) }
	}
	return fitOpaqueToStandardCell(work), nil
}

func poseTransformCell(src *image.NRGBA, dx, dy int, sx, sy, deg, pivotYRatio float64) *image.NRGBA {
	if src == nil { return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }
	if dx == 0 && dy == 0 && math.Abs(sx-1.0) < 0.001 && math.Abs(sy-1.0) < 0.001 && math.Abs(deg) < 0.1 {
		return cloneNRGBACell(src)
	}
	w, h := StandardCellW, StandardCellH
	stage := image.NewNRGBA(image.Rect(0, 0, w, h))
	bb, ok := findOpaqueBoundsInRect(src, src.Bounds(), 12)
	if !ok { return stage }
	dw, dh := maxInt(1, int(math.Round(float64(bb.Dx())*sx))), maxInt(1, int(math.Round(float64(bb.Dy())*sy)))
	dstX, dstY := int(math.Round(float64(bb.Min.X+bb.Max.X)*0.5-float64(dw)*0.5))+dx, bb.Max.Y-dh+dy
	xdraw.CatmullRom.Scale(stage, image.Rect(dstX, dstY, dstX+dw, dstY+dh), src, bb, xdraw.Over, nil)
	if math.Abs(deg) < 0.1 { return stage }

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	px, py := float64(w)*0.5, float64(h)*clampFloat(pivotYRatio, 0.10, 0.98)
	rad := -deg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rx, ry := float64(x)-px, float64(y)-py
			u, v := rx*cosR-ry*sinR+px, rx*sinR+ry*cosR+py
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 { continue }
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*stage.Stride + iu*4
			p10, p01, p11 := p00+4, p00+stage.Stride, p00+stage.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a := w00*float64(stage.Pix[p00+3]) + w10*float64(stage.Pix[p10+3]) + w01*float64(stage.Pix[p01+3]) + w11*float64(stage.Pix[p11+3])
			if a < 1.0 { continue }
			di := y*out.Stride + x*4
			for k := 0; k < 3; k++ {
				num := w00*float64(stage.Pix[p00+k])*float64(stage.Pix[p00+3]) + w10*float64(stage.Pix[p10+k])*float64(stage.Pix[p10+3]) +
					w01*float64(stage.Pix[p01+k])*float64(stage.Pix[p01+3]) + w11*float64(stage.Pix[p11+k])*float64(stage.Pix[p11+3])
				out.Pix[di+k] = uint8(clampFloat(math.Round(num/a), 0, 255))
			}
			out.Pix[di+3] = uint8(clampFloat(math.Round(a), 0, 255))
		}
	}
	return out
}

type progressiveSheetMeta struct {
	walkFrames int
	yarnFrames int
	gazeDirs   int
	jumpFrames int
	asymmetric bool
}

func canonicalizePoseMap(in map[string]*image.NRGBA) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, len(in))
	for k, im := range in {
		if im == nil { continue }
		ck := CanonicalPoseKey(k)
		if k == ck {
			out[ck] = im
		} else if _, exists := out[ck]; !exists {
			out[ck] = im
		}
	}
	return out
}

func resolveProgressivePoses(provided map[string]*image.NRGBA) (map[string]*image.NRGBA, progressiveSheetMeta) {
	canon := canonicalizePoseMap(provided)
	out := make(map[string]*image.NRGBA, len(canon)+12)
	baseIdle := canon["idle_open"]
	if baseIdle == nil {
		for _, spec := range AllBatchPoseSpecs {
			if im := canon[spec.Key]; im != nil { baseIdle = im; break }
		}
	}
	if baseIdle == nil {
		for _, spec := range OptionalBatchPoseSpecs {
			if im := canon[spec.Key]; im != nil { baseIdle = im; break }
		}
	}
	if baseIdle == nil { baseIdle = makeFallbackCatImage() }

	out["idle_open"] = cloneNRGBACell(baseIdle)
	if im := canon["idle_blink"]; im != nil {
		out["idle_blink"] = cloneNRGBACell(im)
	} else {
		bl := poseTransformCell(out["idle_open"], 0, 0, 1.01, 0.985, 0, 0.95)
		applyProceduralBlinkHint(bl)
		out["idle_blink"] = bl
	}

	pickOr := func(key string, fallback *image.NRGBA) {
		if im := canon[key]; im != nil { out[key] = cloneNRGBACell(im) } else { out[key] = fallback }
	}
	pickOr("read", poseTransformCell(out["idle_open"], 0, 0, 1.03, 0.86, 0, 0.96))
	pickOr("sleep", poseTransformCell(out["idle_blink"], 0, 0, 1.07, 0.80, 0, 0.96))
	pickOr("wave", poseTransformCell(out["idle_open"], 0, 0, 0.996, 1.008, 0, 0.96))
	pickOr("jump", poseTransformCell(out["idle_open"], 0, -8, 0.96, 1.05, 0, 0.78))
	pickOr("hold", poseTransformCell(out["idle_open"], 0, -4, 0.91, 1.08, 0, 0.22))
	pickOr("tilt", poseTransformCell(out["idle_open"], 0, 0, 1.0, 1.0, 6.0, 0.82))

	walkRightKeys := [4]string{"walk_right_0", "walk_right_1", "walk_right_2", "walk_right_3"}
	walkLeftKeys := [4]string{"walk_left_0", "walk_left_1", "walk_left_2", "walk_left_3"}
	var wrProvided, wlProvided []*image.NRGBA
	for _, k := range walkRightKeys {
		if canon[k] != nil { wrProvided = append(wrProvided, canon[k]) }
	}
	for _, k := range walkLeftKeys {
		if canon[k] != nil { wlProvided = append(wlProvided, canon[k]) }
	}

	var meta progressiveSheetMeta
	if len(wrProvided) >= 2 {
		meta.walkFrames = len(wrProvided)
		for i, k := range walkRightKeys {
			if im := canon[k]; im != nil {
				out[k] = cloneNRGBACell(im)
			} else {
				out[k] = cloneNRGBACell(wrProvided[i%len(wrProvided)])
			}
		}
	} else {
		meta.walkFrames = 1
		var baseWR *image.NRGBA
		if len(wrProvided) == 1 {
			baseWR = cloneNRGBACell(wrProvided[0])
		} else if len(wlProvided) >= 1 {
			baseWR = mirrorNRGBACell(wlProvided[0])
		} else {
			baseWR = poseTransformCell(out["idle_open"], 2, -2, 1.01, 0.99, -2.5, 0.92)
		}
		out["walk_right_0"] = baseWR
		out["walk_right_1"] = poseTransformCell(baseWR, 1, -3, 0.99, 1.02, -1.8, 0.90)
		out["walk_right_2"] = poseTransformCell(baseWR, 0, -1, 1.01, 0.99, 0.8, 0.90)
		out["walk_right_3"] = poseTransformCell(baseWR, -1, -3, 0.99, 1.02, 1.6, 0.90)
	}

	if len(wlProvided) >= 2 {
		meta.asymmetric = true
		for i, k := range walkLeftKeys {
			if im := canon[k]; im != nil {
				out[k] = cloneNRGBACell(im)
			} else {
				out[k] = cloneNRGBACell(wlProvided[i%len(wlProvided)])
			}
		}
	} else {
		meta.asymmetric = false
		if im := canon["walk_left_0"]; im != nil {
			out["walk_left_0"] = cloneNRGBACell(im)
		}
	}

	for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			meta.yarnFrames++
		}
	}

	for _, k := range [4]string{"jump_crouch", "jump_hop", "jump_leap", "jump_land"} {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			meta.jumpFrames++
		}
	}

	cardKeys := [4]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left"}
	diagKeys := [4]string{"gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"}
	cardCnt, diagCnt := 0, 0
	for _, k := range cardKeys {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			cardCnt++
		}
	}
	for _, k := range diagKeys {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			diagCnt++
		}
	}
	if diagCnt > 0 && (cardCnt+diagCnt) >= 2 {
		meta.gazeDirs = 8
	} else if cardCnt >= 2 {
		meta.gazeDirs = 4
	} else {
		meta.gazeDirs = 0
	}
	return out, meta
}

func composeCodex8x11Sheet(poses map[string]*image.NRGBA, meta progressiveSheetMeta) *image.NRGBA {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	put := func(row, col int, cell *image.NRGBA) {
		if cell == nil || row < 0 || row >= rows || col < 0 || col >= cols { return }
		dstRect := image.Rect(col*StandardCellW, row*StandardCellH, (col+1)*StandardCellW, (row+1)*StandardCellH)
		xdraw.Draw(sheet, dstRect, cell, cell.Bounds().Min, xdraw.Src)
	}

	idleOpen, idleBlink := poses["idle_open"], poses["idle_blink"]
	wave, jump, hold, tilt := poses["wave"], poses["jump"], poses["hold"], poses["tilt"]
	sleep, read := poses["sleep"], poses["read"]

	put(0, 0, idleOpen)
	put(0, 1, poseTransformCell(idleOpen, 0, 0, 1.006, 0.992, 0, 0.96))
	put(0, 2, idleBlink)
	put(0, 3, poseTransformCell(idleBlink, 0, 0, 1.012, 0.984, 0, 0.96))
	put(0, 4, idleBlink)
	put(0, 5, poseTransformCell(idleOpen, 0, 0, 0.995, 1.008, 0, 0.96))
	put(0, 6, idleOpen)
	put(0, 7, poseTransformCell(idleOpen, 0, 0, 1.004, 0.995, 0, 0.96))

	var row1Cells [8]*image.NRGBA
	gaitBounceDY := [8]int{0, -2, 0, -2, 0, -2, 0, -2}
	if meta.walkFrames >= 2 {
		wr := [4]*image.NRGBA{poses["walk_right_0"], poses["walk_right_1"], poses["walk_right_2"], poses["walk_right_3"]}
		for c := 0; c < 8; c++ {
			base := wr[c%4]
			if base == nil { base = wr[0] }
			cell := base
			if gaitBounceDY[c] != 0 {
				cell = poseTransformCell(base, 0, gaitBounceDY[c], 1.0, 1.0, 0, 0.92)
			}
			row1Cells[c] = cell
			put(1, c, cell)
		}
	} else {
		walkR := poses["walk_right_0"]
		runDX := [8]int{0, 1, 2, 1, 0, -1, -2, -1}
		runDY := [8]int{0, -3, -5, -2, 0, -3, -5, -2}
		runSX := [8]float64{1.0, 0.985, 0.975, 1.01, 1.02, 0.985, 0.975, 1.01}
		runSY := [8]float64{1.0, 1.02, 1.03, 0.99, 0.975, 1.02, 1.03, 0.99}
		runDeg := [8]float64{0, -2.2, -1.0, 1.8, 0, 2.0, 1.0, -1.6}
		for c := 0; c < 8; c++ {
			var cell *image.NRGBA
			if c == 0 {
				cell = walkR
			} else {
				cell = poseTransformCell(walkR, runDX[c], runDY[c], runSX[c], runSY[c], runDeg[c], 0.90)
			}
			row1Cells[c] = cell
			put(1, c, cell)
		}
	}

	if meta.asymmetric {
		wl := [4]*image.NRGBA{poses["walk_left_0"], poses["walk_left_1"], poses["walk_left_2"], poses["walk_left_3"]}
		for c := 0; c < 8; c++ {
			base := wl[c%4]
			if base == nil { base = wl[0] }
			cell := base
			if gaitBounceDY[c] != 0 {
				cell = poseTransformCell(base, 0, gaitBounceDY[c], 1.0, 1.0, 0, 0.92)
			}
			put(2, c, cell)
		}
	} else {
		for c := 0; c < 8; c++ {
			put(2, c, mirrorNRGBACell(row1Cells[c]))
		}
	}

	// Row 3: 柔和连贯 4 拍招手（端坐起手 -> 轻抬停留微呼吸 -> 笑眼轻眨 -> 余韵轻招 -> 柔和落回端坐），全程零整身摇摆旋转
	put(3, 0, idleOpen)
	put(3, 1, wave)
	put(3, 2, poseTransformCell(wave, 0, 0, 0.996, 1.006, 0, 0.96))
	put(3, 3, wave)
	put(3, 4, poseTransformCell(wave, 0, 0, 1.004, 0.994, 0, 0.96))
	put(3, 5, idleBlink)
	put(3, 6, wave)
	put(3, 7, idleOpen)

	// Row 4: (4,0)=jump_crouch, (4,1)=jump_hop（缺省用 idle_open 轻盈微弹不塞大飞扑图）, (4,2)=jump_leap/jump, (4,3)=下落收姿, (4,4)=jump_land, (4,5..7)=hold
	if poses["jump_crouch"] != nil {
		put(4, 0, poses["jump_crouch"])
	} else {
		put(4, 0, poseTransformCell(idleOpen, 0, 0, 1.07, 0.89, 0, 0.96))
	}
	if poses["jump_hop"] != nil {
		put(4, 1, poses["jump_hop"])
	} else {
		put(4, 1, poseTransformCell(idleOpen, 0, -6, 0.98, 1.03, 0, 0.90))
	}
	leapBase := jump
	if poses["jump_leap"] != nil {
		leapBase = poses["jump_leap"]
	}
	put(4, 2, leapBase)
	put(4, 3, poseTransformCell(leapBase, 0, -1, 0.99, 1.01, 2.0, 0.62))
	if poses["jump_land"] != nil {
		put(4, 4, poses["jump_land"])
	} else {
		put(4, 4, poseTransformCell(idleOpen, 0, 0, 1.05, 0.93, 0, 0.96))
	}
	put(4, 5, hold)
	put(4, 6, poseTransformCell(hold, -2, 0, 1.0, 1.0, 7.0, 0.18))
	put(4, 7, poseTransformCell(hold, 2, 0, 1.0, 1.0, -7.0, 0.18))

	tiltDeg := [8]float64{0, 0, 3.5, 5.5, 3.0, 0, -3.5, -2.5}
	for c := 0; c < 8; c++ {
		if c == 1 { put(5, c, tilt) } else { put(5, c, poseTransformCell(tilt, 0, 0, 1.0, 1.0, tiltDeg[c], 0.84)) }
	}

	sleepSY := [8]float64{1.0, 1.012, 1.026, 1.032, 1.024, 1.010, 0.994, 0.990}
	sleepSX := [8]float64{1.0, 0.995, 0.988, 0.985, 0.989, 0.996, 1.004, 1.006}
	for c := 0; c < 8; c++ {
		if c == 0 { put(6, 0, sleep) } else { put(6, c, poseTransformCell(sleep, 0, 0, sleepSX[c], sleepSY[c], 0, 0.96)) }
	}

	if meta.yarnFrames >= 2 {
		var avail []*image.NRGBA
		for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
			if poses[k] != nil { avail = append(avail, poses[k]) }
		}
		var yn [4]*image.NRGBA
		for i, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
			if poses[k] != nil { yn[i] = poses[k] } else { yn[i] = avail[i%len(avail)] }
		}
		yarnMap := [8]int{0, 0, 1, 1, 2, 2, 3, 3}
		for c := 0; c < 8; c++ {
			put(7, c, yn[yarnMap[c]])
		}
	} else {
		yarnBase := poses["yarn_0"]
		if yarnBase == nil {
			if wave != nil {
				yarnBase = poseTransformCell(wave, 0, -1, 1.02, 0.98, 2.5, 0.88)
			} else {
				yarnBase = poseTransformCell(idleOpen, 0, -1, 1.02, 0.98, 2.0, 0.88)
			}
		}
		yarnDY := [8]int{0, 0, -2, -3, -1, 0, -2, -1}
		yarnDeg := [8]float64{-1.5, 0, 2.5, 3.5, 1.0, -2.0, -3.0, -1.0}
		for c := 0; c < 8; c++ {
			if c == 1 { put(7, c, yarnBase) } else { put(7, c, poseTransformCell(yarnBase, 0, yarnDY[c], 1.0, 1.0, yarnDeg[c], 0.90)) }
		}
	}

	readDX := [8]int{-1, 0, 1, 1, 0, -1, -1, 0}
	readSY := [8]float64{0.995, 1.0, 1.006, 1.010, 1.005, 0.998, 0.992, 0.995}
	for c := 0; c < 8; c++ {
		if c == 1 { put(8, c, read) } else { put(8, c, poseTransformCell(read, readDX[c], 0, 1.0, readSY[c], 0, 0.95)) }
	}

	putSector := func(sec int, cell *image.NRGBA) {
		sec = ((sec % 16) + 16) % 16
		if sec < 8 { put(9, sec, cell) } else { put(10, sec-8, cell) }
	}
	firstCell := func(cands ...*image.NRGBA) *image.NRGBA {
		for _, c := range cands {
			if c != nil { return c }
		}
		return idleOpen
	}

	if meta.gazeDirs >= 8 {
		gUp := firstCell(poses["gaze_up"], idleOpen)
		gRight := firstCell(poses["gaze_right"])
		gLeft := poses["gaze_left"]
		if gLeft == nil && poses["gaze_right"] != nil { gLeft = mirrorNRGBACell(poses["gaze_right"]) }
		if poses["gaze_right"] == nil && gLeft != nil { gRight = mirrorNRGBACell(gLeft) }
		gLeft = firstCell(gLeft, idleOpen)
		gDown := firstCell(poses["gaze_down"], idleOpen)
		gUR := firstCell(poses["gaze_ur"], gRight, gUp)
		gDR := firstCell(poses["gaze_dr"], gRight, gDown)
		gDL := firstCell(poses["gaze_dl"], gLeft, gDown)
		gUL := firstCell(poses["gaze_ul"], gLeft, gUp)
		dirs8 := [8]*image.NRGBA{gUp, gUR, gRight, gDR, gDown, gDL, gLeft, gUL}
		for sec := 0; sec < 16; sec++ {
			dirIdx := ((sec + 1) / 2) % 8
			putSector(sec, dirs8[dirIdx])
		}
	} else if meta.gazeDirs >= 4 {
		gUp := firstCell(poses["gaze_up"], idleOpen)
		gRight := poses["gaze_right"]
		gLeft := poses["gaze_left"]
		if gLeft == nil && gRight != nil { gLeft = mirrorNRGBACell(gRight) }
		if gRight == nil && gLeft != nil { gRight = mirrorNRGBACell(gLeft) }
		gRight = firstCell(gRight, idleOpen)
		gLeft = firstCell(gLeft, idleOpen)
		gDown := firstCell(poses["gaze_down"], idleOpen)
		for _, s := range []int{0, 15, 1} { putSector(s, gUp) }
		for _, s := range []int{2, 3, 4, 5} { putSector(s, gRight) }
		for _, s := range []int{6, 7, 8, 9} { putSector(s, gDown) }
		for _, s := range []int{10, 11, 12, 13, 14} { putSector(s, gLeft) }
	} else {
		gBase := firstCell(poses["gaze_up"], idleOpen)
		for sec := 0; sec < 16; sec++ {
			putSector(sec, gBase)
		}
	}
	return sheet
}

// BuildProgressive8x11Sheet 将任意提供的动作帧（含单张 idle_open）标准化并合成为统一 codex-v2-8x11 (1536×2288) 精灵表。
func BuildProgressive8x11Sheet(provided map[string]*image.NRGBA) *image.NRGBA {
	norm := make(map[string]*image.NRGBA, maxInt(1, len(provided)))
	for k, im := range provided {
		if im == nil { continue }
		if cell, err := normalizePoseCell192x208(im); err == nil && cell != nil {
			norm[k] = cell
		} else {
			norm[k] = fitOpaqueToStandardCell(toNRGBA(im))
		}
	}
	resolved, meta := resolveProgressivePoses(norm)
	return composeCodex8x11Sheet(resolved, meta)
}

func loadSavedVariantPosesFromDisk(packDir, varID string) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 32)
	tryLoad := func(diskKey, dstKey string) {
		if _, exists := out[dstKey]; exists { return }
		if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", varID, diskKey+".png")); ok {
			if raw, err := os.ReadFile(pPath); err == nil {
				if im, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
					if norm, nerr := normalizePoseCell192x208(toNRGBA(im)); nerr == nil {
						out[dstKey] = norm
					}
				}
			}
		}
	}
	for _, spec := range AllBatchPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for _, spec := range OptionalBatchPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for legacyKey, canonKey := range LegacyPoseKeyAliases {
		tryLoad(legacyKey, canonKey)
	}
	return out
}

// CommitBatchesCat 支持渐进式核心 12 格 + 可选进阶格（毛线 4 格、张望 4/8 向、不对称左走 4 格、完整跳跃 4 格），始终走 NormalizeAcrossPoses 对齐至同一端坐高度基准并合成 codex-v2-8x11 (1536×2288) 精灵表。
func (ps *PackStore) CommitBatchesCat(req CommitBatchesRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	rawPackID := strings.TrimSpace(req.PackID)
	packID := rawPackID
	if packID == "" && strings.TrimSpace(req.PackName) == "" {
		packID = "my-cats"
	} else if packID == "__new__" || !IsValidIdentifier(packID) {
		packID = MakeSafeSlug(req.PackName, "custom-pack")
	}

	packDir := filepath.Join(ps.PacksDir, packID)
	pjson := filepath.Join(packDir, "pack.json")
	var existingPack PetPack
	hasExistingPack := false
	if b, err := os.ReadFile(pjson); err == nil && json.Unmarshal(b, &existingPack) == nil {
		existingPack.ID, hasExistingPack = packID, true
	}

	rawVarID := strings.TrimSpace(req.VariantID)
	var existingVar *PetVariant
	if hasExistingPack && IsValidIdentifier(rawVarID) {
		for i := range existingPack.Variants {
			if existingPack.Variants[i].ID == rawVarID { cp := existingPack.Variants[i]; existingVar = &cp; break }
		}
	}

	varName := firstNonEmpty(req.VariantName, req.Name)
	if varName == "" && existingVar != nil { varName = existingVar.Name }
	varName = firstNonEmpty(varName, "新猫咪")
	varID := rawVarID
	if !IsValidIdentifier(varID) { varID = MakeSafeSlug(varName, "cat") }

	mergedPoses := loadSavedVariantPosesFromDisk(packDir, varID)

	frameInputs := make(map[string]string, 20)
	hasExplicitFrames := false
	for k, rawB64 := range req.Frames {
		if strings.TrimSpace(rawB64) != "" {
			hasExplicitFrames = true
			ck := CanonicalPoseKey(k)
			if k == ck || frameInputs[ck] == "" {
				frameInputs[ck] = rawB64
			}
		}
	}
	if !hasExplicitFrames {
		for i, entry := range req.Poses {
			rawB64 := strings.TrimSpace(entry.ImageBase64)
			if rawB64 == "" {
				continue
			}
			key := CanonicalPoseKey(entry.Key)
			if key == "" && i < len(AllBatchPoseSpecs) {
				key = AllBatchPoseSpecs[i].Key
			}
			if key != "" && (entry.Key == key || frameInputs[key] == "") {
				frameInputs[key] = rawB64
			}
		}
	}

	incomingCount := 0
	for k, rawB64 := range frameInputs {
		key := CanonicalPoseKey(k)
		if !IsKnownPoseKey(key) || strings.TrimSpace(rawB64) == "" { continue }
		im, err := decodeNRGBAFromBase64(rawB64)
		if err != nil {
			return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
		}
		norm, err := normalizePoseCell192x208(im)
		if err != nil { return PetPack{}, PetVariant{}, err }
		mergedPoses[key] = norm
		incomingCount++
	}
	if incomingCount == 0 && len(mergedPoses) == 0 {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "missing_frames", "请至少传入 1 张有效动作帧")
	}

	// 始终走 NormalizeAcrossPoses 对齐至统一的 CanonicalIdleCoreH 端坐高度基准
	mergedPoses, _ = NormalizeAcrossPoses(mergedPoses)

	resolved, meta := resolveProgressivePoses(mergedPoses)
	savePosePNG := func(key string, cell *image.NRGBA) error {
		if cell == nil { return nil }
		poseDst, ok := ResolveSafeChild(packDir, path.Join("poses", varID, key+".png"))
		if !ok { return errors.New("动作帧备份路径无效") }
		pngBytes, err := encodePNGBytes(cell)
		if err != nil { return err }
		return atomicWriteFile(poseDst, pngBytes)
	}
	for _, spec := range AllBatchPoseSpecs {
		if err := savePosePNG(spec.Key, resolved[spec.Key]); err != nil {
			return PetPack{}, PetVariant{}, err
		}
	}
	for _, spec := range OptionalBatchPoseSpecs {
		if im := resolved[spec.Key]; im != nil {
			if err := savePosePNG(spec.Key, im); err != nil {
				return PetPack{}, PetVariant{}, err
			}
		}
	}

	sheetBytes, err := encodePNGBytes(composeCodex8x11Sheet(resolved, meta))
	if err != nil { return PetPack{}, PetVariant{}, err }
	assetRel := varID + "/spritesheet.png"
	assetDst, ok := ResolveSafeChild(packDir, assetRel)
	if !ok { return PetPack{}, PetVariant{}, errors.New("目标精灵表路径无效") }
	if err := atomicWriteFile(assetDst, sheetBytes); err != nil { return PetPack{}, PetVariant{}, err }

	var thumbRel string
	if tb, terr := generateSquareThumbPNG(sheetBytes, 8, 11); terr == nil {
		thumbRel = "thumbs/" + varID + ".png"
		if td, ok := ResolveSafeChild(packDir, thumbRel); ok { _ = atomicWriteFile(td, tb) }
	}

	colHex := strings.TrimSpace(req.Color)
	if colHex == "" && existingVar != nil { colHex = existingVar.Color }
	colHex = firstNonEmpty(colHex, dominantColorHex(resolved["idle_open"]))

	newVar := PetVariant{
		ID: varID, Name: varName, Color: colHex, Thumb: thumbRel, Asset: assetRel,
		Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: 8, Rows: 11, Asymmetric: meta.asymmetric,
		WalkFrames: meta.walkFrames, YarnFrames: meta.yarnFrames, GazeDirs: meta.gazeDirs, JumpFrames: meta.jumpFrames,
	}

	var pack PetPack
	if hasExistingPack {
		pack = existingPack
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == varID { pack.Variants[i], replaced = newVar, true; break }
		}
		if !replaced { pack.Variants = append(pack.Variants, newVar) }
		if pTitle := strings.TrimSpace(req.PackName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name, pack.SlotLabel = pTitle, pTitle
		}
		pack.DefaultVariant = firstNonEmpty(pack.DefaultVariant, varID)
	} else {
		pTitle := firstNonEmpty(req.PackName, "我的猫咪")
		pack = PetPack{ID: packID, Name: pTitle, SlotLabel: pTitle, Type: "sprite", DefaultVariant: varID, Variants: []PetVariant{newVar}}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil { return PetPack{}, PetVariant{}, err }
	ps.reloadPacksUnlocked()
	enriched := pack.EnrichedForAPI()
	outVar := newVar
	for _, v := range enriched.Variants {
		if v.ID == varID { outVar = v; break }
	}
	return enriched, outVar, nil
}

func countCellOpaquePixels(im *image.NRGBA) int {
	if im == nil { return 0 }
	w, h, cnt := im.Bounds().Dx(), im.Bounds().Dy(), 0
	for y := 0; y < h; y += 2 {
		row := y * im.Stride
		for x := 0; x < w; x += 2 {
			if im.Pix[row+x*4+3] > 20 { cnt++ }
		}
	}
	return cnt
}

func extractNormalizedSheetCell(sheet *image.NRGBA, cols, rows, row, col int, flipX bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	if sheet == nil { return dst }
	cols, rows = maxInt(1, cols), maxInt(1, rows)
	row, col = clampInt(row, 0, rows-1), clampInt(col, 0, cols-1)
	b := sheet.Bounds()
	cw, ch := maxInt(1, b.Dx()/cols), maxInt(1, b.Dy()/rows)
	srcRect := image.Rect(b.Min.X+col*cw, b.Min.Y+row*ch, minInt(b.Max.X, b.Min.X+(col+1)*cw), minInt(b.Max.Y, b.Min.Y+(row+1)*ch))
	if srcRect.Dx() == StandardCellW && srcRect.Dy() == StandardCellH {
		xdraw.Draw(dst, dst.Bounds(), sheet, srcRect.Min, xdraw.Src)
	} else if bb, ok := findOpaqueBoundsInRect(sheet, srcRect, 16); ok {
		sc := math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
		dw := clampInt(int(math.Round(float64(bb.Dx())*sc)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*sc)), 1, FootBaselineY)
		ox, oy := (StandardCellW-dw)/2, FootBaselineY-dh
		xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), sheet, bb, xdraw.Over, nil)
	}
	if flipX { flipHorizontalNRGBA(dst) }
	return dst
}

func extractPosesFromSheet(sheet *image.NRGBA, v PetVariant) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 32)
	layout := strings.TrimSpace(v.Layout)
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	if layout == "single-image" || (cols == 1 && rows == 1) {
		base := extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)
		sheet = BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": base})
		cols, rows = 8, 11
		v.Layout, v.WalkFrames = "codex-v2-8x11", 1
	}

	idle := extractNormalizedSheetCell(sheet, cols, rows, 0, 0, false)
	pick := func(cands [][2]int, flip bool) *image.NRGBA {
		for _, rc := range cands {
			if rc[0] >= 0 && rc[0] < rows && rc[1] >= 0 && rc[1] < cols {
				if cell := extractNormalizedSheetCell(sheet, cols, rows, rc[0], rc[1], flip); countCellOpaquePixels(cell) >= 6 {
					return cell
				}
			}
		}
		if flip { return mirrorNRGBACell(idle) }
		return cloneNRGBACell(idle)
	}

	out["idle_open"] = idle
	out["idle_blink"] = pick([][2]int{{0, 2}, {0, 1}, {0, 0}}, false)
	out["read"] = pick([][2]int{{8, 1}, {8, 0}}, false)
	out["sleep"] = pick([][2]int{{6, 0}, {6, 1}}, false)
	out["wave"] = pick([][2]int{{3, 1}, {3, 3}, {3, 6}, {3, 0}}, false)
	out["jump"] = pick([][2]int{{4, 2}, {4, 3}, {4, 0}}, false)
	out["hold"] = pick([][2]int{{4, 5}, {4, 6}, {4, 2}}, false)
	out["tilt"] = pick([][2]int{{5, 1}, {5, 0}}, false)
	for i := 0; i < 4; i++ {
		out[fmt.Sprintf("walk_right_%d", i)] = pick([][2]int{{1, i}, {1, 0}}, false)
	}
	legacyFull8x11 := (v.Layout == "codex-v2-8x11" || v.Layout == "") && v.WalkFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 && v.JumpFrames == 0 && rows >= 11
	if v.Asymmetric && (v.WalkFrames >= 2 || legacyFull8x11) && rows >= 3 {
		for i := 0; i < 4; i++ {
			out[fmt.Sprintf("walk_left_%d", i)] = pick([][2]int{{2, i}, {2, 0}}, false)
		}
	}
	if (v.YarnFrames >= 2 || legacyFull8x11) && rows >= 8 {
		for i := 0; i < 4; i++ {
			out[fmt.Sprintf("yarn_%d", i)] = pick([][2]int{{7, i * 2}, {7, 0}}, false)
		}
	}
	if (v.GazeDirs >= 4 || legacyFull8x11) && rows >= 11 {
		out["gaze_up"] = pick([][2]int{{9, 0}}, false)
		out["gaze_right"] = pick([][2]int{{9, 4}}, false)
		out["gaze_down"] = pick([][2]int{{10, 0}}, false)
		out["gaze_left"] = pick([][2]int{{10, 4}}, false)
		if v.GazeDirs >= 8 || legacyFull8x11 {
			out["gaze_ur"] = pick([][2]int{{9, 2}}, false)
			out["gaze_dr"] = pick([][2]int{{9, 6}}, false)
			out["gaze_dl"] = pick([][2]int{{10, 2}}, false)
			out["gaze_ul"] = pick([][2]int{{10, 6}}, false)
		}
	}
	if v.JumpFrames >= 2 && rows >= 5 {
		out["jump_crouch"] = pick([][2]int{{4, 0}}, false)
		out["jump_hop"] = pick([][2]int{{4, 1}}, false)
		out["jump_leap"] = pick([][2]int{{4, 2}}, false)
		out["jump_land"] = pick([][2]int{{4, 4}}, false)
	}
	return out
}

// ReadCatPoses 读取任意猫咪（含大黑、8x11、4x3、单图老猫、旧 12 格猫及 2.0 渐进多帧猫）的所有核心 12 格与已存进阶格 PNG Base64 DataURL。
func (ps *PackStore) ReadCatPoses(packID, variantID string) (CatPosesResponse, error) {
	reqPackID, reqVarID := strings.TrimSpace(packID), strings.TrimSpace(variantID)
	if reqPackID == "" && reqVarID == "" {
		st := ps.LoadSettings()
		reqPackID, reqVarID = st.PackID, st.VariantID
	}

	packs := ps.Packs()
	var chosenPack *PetPack
	if reqPackID != "" {
		for i := range packs {
			if packs[i].ID == reqPackID { chosenPack = &packs[i]; break }
		}
		if chosenPack == nil { return CatPosesResponse{}, newWorkshopErr(404, "pack_not_found", "未找到指定猫咪分组") }
	} else {
		for i := range packs {
			for _, v := range packs[i].Variants {
				if v.ID == reqVarID { chosenPack = &packs[i]; break }
			}
			if chosenPack != nil { break }
		}
		if chosenPack == nil && len(packs) > 0 { chosenPack = &packs[0] }
	}
	if chosenPack == nil || len(chosenPack.Variants) == 0 {
		return CatPosesResponse{}, newWorkshopErr(404, "cat_not_found", "未找到可用猫咪")
	}

	var chosenVar *PetVariant
	targetVarID := firstNonEmpty(reqVarID, chosenPack.DefaultVariant, chosenPack.Variants[0].ID)
	for i := range chosenPack.Variants {
		if chosenPack.Variants[i].ID == targetVarID { chosenVar = &chosenPack.Variants[i]; break }
	}
	if chosenVar == nil { return CatPosesResponse{}, newWorkshopErr(404, "variant_not_found", "未找到指定猫咪角色") }

	frames := make(map[string]string, 32)
	if !chosenPack.IsTemplate {
		packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
		tryReadFile := func(diskKey, dstKey string) {
			if _, exists := frames[dstKey]; exists { return }
			if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", chosenVar.ID, diskKey+".png")); ok {
				if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
					frames[dstKey] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
				}
			}
		}
		for _, spec := range AllBatchPoseSpecs {
			tryReadFile(spec.Key, spec.Key)
		}
		for _, spec := range OptionalBatchPoseSpecs {
			tryReadFile(spec.Key, spec.Key)
		}
		for legacyKey, canonKey := range LegacyPoseKeyAliases {
			tryReadFile(legacyKey, canonKey)
		}
	}

	needExtract := false
	for _, spec := range AllBatchPoseSpecs {
		if _, ok := frames[spec.Key]; !ok { needExtract = true; break }
	}
	if !needExtract && chosenVar.JumpFrames >= 2 {
		for _, jk := range [4]string{"jump_crouch", "jump_hop", "jump_leap", "jump_land"} {
			if _, ok := frames[jk]; !ok { needExtract = true; break }
		}
	}
	if needExtract {
		var rawAsset []byte
		if chosenPack.IsTemplate {
			rawAsset, _ = ps.ReadTemplateBytes(chosenPack.ID, chosenVar.Asset)
		} else if p, ok := ResolveSafeChild(filepath.Join(ps.PacksDir, chosenPack.ID), chosenVar.Asset); ok {
			rawAsset, _ = os.ReadFile(p)
		}
		var sheet *image.NRGBA
		if len(rawAsset) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(rawAsset)); err == nil { sheet = toNRGBA(im) }
		}
		if sheet == nil { sheet = makeFallbackCatImage() }
		extracted := extractPosesFromSheet(sheet, *chosenVar)
		for _, spec := range AllBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists { continue }
			cell := extracted[spec.Key]
			if cell == nil { cell = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }
			durl, err := encodePNGDataURL(cell)
			if err != nil { return CatPosesResponse{}, err }
			frames[spec.Key] = durl
		}
		for _, spec := range OptionalBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists { continue }
			if cell := extracted[spec.Key]; cell != nil {
				if durl, err := encodePNGDataURL(cell); err == nil {
					frames[spec.Key] = durl
				}
			}
		}
	}

	posesOrdered := make([]string, len(AllBatchPoseSpecs))
	for i, spec := range AllBatchPoseSpecs { posesOrdered[i] = frames[spec.Key] }
	return CatPosesResponse{
		OK: true, PackID: chosenPack.ID, VariantID: chosenVar.ID,
		Name: chosenVar.Name, Color: chosenVar.Color, Layout: chosenVar.Layout,
		Frames: frames, Poses: posesOrdered,
	}, nil
}
