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

// TransformSingleCell 执行单格精修：可选静默去纯色底、比例缩放（0.60..1.50）、水平翻转、偏移（-64..64），以脚底为锚点居中输出 192×208 透明帧。
func TransformSingleCell(img *image.NRGBA, dx, dy int, scale float64, flipX, stripBg bool) (*image.NRGBA, bool, error) {
	if img == nil || img.Bounds().Dx() < 1 || img.Bounds().Dy() < 1 {
		return nil, false, errors.New("缺少有效单帧图片")
	}
	work := toNRGBA(img)
	if stripBg {
		var messy bool
		work, _, _, _, messy = stripSolidBackgroundCanvas(work)
		if messy { return work, true, nil }
	}
	if scale == 0 { scale = 1.0 } else { scale = clampFloat(scale, 0.60, 1.50) }
	dx, dy = clampInt(dx, -64, 64), clampInt(dy, -64, 64)

	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	bb, ok := findOpaqueBoundsInRect(work, work.Bounds(), 18)
	if !ok { return dst, false, nil }

	crop := image.NewNRGBA(image.Rect(0, 0, bb.Dx(), bb.Dy()))
	xdraw.Draw(crop, crop.Bounds(), work, bb.Min, xdraw.Src)
	if flipX { flipHorizontalNRGBA(crop) }

	baseFit := 1.0
	if work.Bounds().Dx() != StandardCellW || work.Bounds().Dy() != StandardCellH || bb.Dx() > 184 || bb.Dy() > 200 {
		baseFit = math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
	}
	dw := maxInt(1, int(math.Round(float64(bb.Dx())*baseFit*scale)))
	dh := maxInt(1, int(math.Round(float64(bb.Dy())*baseFit*scale)))
	dstX, dstY := (StandardCellW-dw)/2+dx, (FootBaselineY+dy)-dh
	xdraw.CatmullRom.Scale(dst, image.Rect(dstX, dstY, dstX+dw, dstY+dh), crop, crop.Bounds(), xdraw.Over, nil)
	return dst, false, nil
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

func normalizePoseCell192x208(im *image.NRGBA) (*image.NRGBA, error) {
	if im == nil { return nil, errors.New("缺少动作帧图片") }
	if im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		return cloneNRGBACell(im), nil
	}
	out, messy, err := TransformSingleCell(im, 0, 0, 1.0, false, !HasAlphaTransparency(im))
	if err != nil { return nil, err }
	if messy { return nil, newWorkshopErr(422, "messy_photo", messyPhotoGuidance) }
	return out, nil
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

func resolveTwelvePoses(provided map[string]*image.NRGBA) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 12)
	baseIdle := provided["idle_open"]
	if baseIdle == nil {
		for _, spec := range AllBatchPoseSpecs {
			if im := provided[spec.Key]; im != nil { baseIdle = im; break }
		}
	}
	if baseIdle == nil { baseIdle = makeFallbackCatImage() }

	out["idle_open"] = cloneNRGBACell(baseIdle)
	if im := provided["idle_blink"]; im != nil {
		out["idle_blink"] = cloneNRGBACell(im)
	} else {
		bl := poseTransformCell(out["idle_open"], 0, 0, 1.01, 0.985, 0, 0.95)
		applyProceduralBlinkHint(bl)
		out["idle_blink"] = bl
	}
	if im := provided["walk_right"]; im != nil {
		out["walk_right"] = cloneNRGBACell(im)
	} else if imL := provided["walk_left"]; imL != nil {
		out["walk_right"] = mirrorNRGBACell(imL)
	} else {
		out["walk_right"] = poseTransformCell(out["idle_open"], 2, -2, 1.01, 0.99, -2.5, 0.92)
	}
	if im := provided["walk_left"]; im != nil {
		out["walk_left"] = cloneNRGBACell(im)
	} else {
		out["walk_left"] = mirrorNRGBACell(out["walk_right"])
	}
	pickOr := func(key string, fallback *image.NRGBA) {
		if im := provided[key]; im != nil { out[key] = cloneNRGBACell(im) } else { out[key] = fallback }
	}
	pickOr("wave", poseTransformCell(out["idle_open"], 0, -2, 1.0, 1.01, -3.5, 0.85))
	pickOr("jump", poseTransformCell(out["idle_open"], 0, -8, 0.96, 1.05, 0, 0.78))
	pickOr("hold", poseTransformCell(out["idle_open"], 0, -4, 0.91, 1.08, 0, 0.22))
	pickOr("tilt", poseTransformCell(out["idle_open"], 0, 0, 1.0, 1.0, 6.0, 0.82))
	pickOr("sleep", poseTransformCell(out["idle_blink"], 0, 0, 1.07, 0.89, 0, 0.96))
	if im := provided["yarn"]; im != nil {
		out["yarn"] = cloneNRGBACell(im)
	} else if imW := provided["wave"]; imW != nil {
		out["yarn"] = poseTransformCell(imW, 0, -1, 1.02, 0.98, 2.5, 0.88)
	} else {
		out["yarn"] = poseTransformCell(out["walk_right"], 0, -1, 1.02, 0.98, 2.0, 0.88)
	}
	pickOr("read", poseTransformCell(out["idle_open"], 0, 0, 1.01, 0.97, 0, 0.95))
	pickOr("gaze", poseTransformCell(out["idle_open"], 0, -1, 1.0, 1.01, 2.5, 0.82))
	return out
}

func composeCodex8x11Sheet(poses map[string]*image.NRGBA) *image.NRGBA {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	put := func(row, col int, cell *image.NRGBA) {
		if cell == nil || row < 0 || row >= rows || col < 0 || col >= cols { return }
		dstRect := image.Rect(col*StandardCellW, row*StandardCellH, (col+1)*StandardCellW, (row+1)*StandardCellH)
		xdraw.Draw(sheet, dstRect, cell, cell.Bounds().Min, xdraw.Src)
	}

	idleOpen, idleBlink := poses["idle_open"], poses["idle_blink"]
	walkR, walkL := poses["walk_right"], poses["walk_left"]
	wave, jump, hold, tilt := poses["wave"], poses["jump"], poses["hold"], poses["tilt"]
	sleep, yarn, read, gaze := poses["sleep"], poses["yarn"], poses["read"], poses["gaze"]

	put(0, 0, idleOpen)
	put(0, 1, poseTransformCell(idleOpen, 0, 0, 1.006, 0.992, 0, 0.96))
	put(0, 2, idleBlink)
	put(0, 3, poseTransformCell(idleBlink, 0, 0, 1.012, 0.984, 0, 0.96))
	put(0, 4, idleBlink)
	put(0, 5, poseTransformCell(idleOpen, 0, 0, 0.995, 1.008, 0, 0.96))
	put(0, 6, idleOpen)
	put(0, 7, poseTransformCell(idleOpen, 0, 0, 1.004, 0.995, 0, 0.96))

	runDX := [8]int{0, 1, 2, 1, 0, -1, -2, -1}
	runDY := [8]int{0, -3, -5, -2, 0, -3, -5, -2}
	runSX := [8]float64{1.0, 0.985, 0.975, 1.01, 1.02, 0.985, 0.975, 1.01}
	runSY := [8]float64{1.0, 1.02, 1.03, 0.99, 0.975, 1.02, 1.03, 0.99}
	runDeg := [8]float64{0, -2.2, -1.0, 1.8, 0, 2.0, 1.0, -1.6}
	for c := 0; c < 8; c++ {
		if c == 0 {
			put(1, 0, walkR); put(2, 0, walkL)
		} else {
			put(1, c, poseTransformCell(walkR, runDX[c], runDY[c], runSX[c], runSY[c], runDeg[c], 0.90))
			put(2, c, poseTransformCell(walkL, -runDX[c], runDY[c], runSX[c], runSY[c], -runDeg[c], 0.90))
		}
	}

	waveDY := [8]int{0, -2, -3, -2, 0, -2, -3, -1}
	waveDeg := [8]float64{0, -3.5, 0, 3.5, 0, -3.0, 0, 2.5}
	for c := 0; c < 8; c++ {
		if c == 1 { put(3, c, wave) } else { put(3, c, poseTransformCell(wave, 0, waveDY[c], 1.0, 1.0, waveDeg[c], 0.88)) }
	}

	put(4, 0, poseTransformCell(idleOpen, 0, 0, 1.08, 0.88, 0, 0.96))
	put(4, 1, poseTransformCell(jump, 0, -4, 0.96, 1.04, -3.5, 0.60))
	put(4, 2, jump)
	put(4, 3, poseTransformCell(jump, 0, -2, 0.98, 1.02, 3.5, 0.60))
	put(4, 4, poseTransformCell(idleOpen, 0, 0, 1.06, 0.92, 0, 0.96))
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

	yarnDY := [8]int{0, 0, -2, -3, -1, 0, -2, -1}
	yarnDeg := [8]float64{-1.5, 0, 2.5, 3.5, 1.0, -2.0, -3.0, -1.0}
	for c := 0; c < 8; c++ {
		if c == 1 { put(7, c, yarn) } else { put(7, c, poseTransformCell(yarn, 0, yarnDY[c], 1.0, 1.0, yarnDeg[c], 0.90)) }
	}

	readDX := [8]int{-1, 0, 1, 1, 0, -1, -1, 0}
	readSY := [8]float64{0.995, 1.0, 1.006, 1.010, 1.005, 0.998, 0.992, 0.995}
	for c := 0; c < 8; c++ {
		if c == 1 { put(8, c, read) } else { put(8, c, poseTransformCell(read, readDX[c], 0, 1.0, readSY[c], 0, 0.95)) }
	}

	gaze9DX := [8]int{0, 0, 2, 3, 3, 2, 1, 0}
	gaze9DY := [8]int{-2, 0, -1, 0, 1, 1, 1, 1}
	gaze9Deg := [8]float64{0, 0, -2.0, -3.0, -2.5, -1.5, -1.0, 0}
	gaze10DX := [8]int{0, -1, -2, -3, -3, -2, -1, 0}
	gaze10DY := [8]int{1, 1, 1, 0, -1, -1, -2, -2}
	gaze10Deg := [8]float64{0, 1.0, 1.8, 2.8, 3.0, 2.2, 1.2, 0.5}
	for c := 0; c < 8; c++ {
		if c == 1 { put(9, c, gaze) } else { put(9, c, poseTransformCell(gaze, gaze9DX[c], gaze9DY[c], 1.0, 1.0, gaze9Deg[c], 0.86)) }
		put(10, c, poseTransformCell(gaze, gaze10DX[c], gaze10DY[c], 1.0, 1.0, gaze10Deg[c], 0.86))
	}
	return sheet
}

// CommitBatchesCat 支持传入 1~3 批（4~12 格）标准动作槽位，同步无损备份 poses/<variantId>/<key>.png 并合成 codex-v2-8x11 (1536×2288) 精灵表。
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

	mergedPoses := make(map[string]*image.NRGBA, 12)
	for _, spec := range AllBatchPoseSpecs {
		if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", varID, spec.Key+".png")); ok {
			if raw, err := os.ReadFile(pPath); err == nil {
				if im, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
					if norm, nerr := normalizePoseCell192x208(toNRGBA(im)); nerr == nil { mergedPoses[spec.Key] = norm }
				}
			}
		}
	}

	frameInputs := make(map[string]string, 12)
	for i, rawB64 := range req.Poses {
		if i < len(AllBatchPoseSpecs) && strings.TrimSpace(rawB64) != "" { frameInputs[AllBatchPoseSpecs[i].Key] = rawB64 }
	}
	for k, rawB64 := range req.Frames {
		if strings.TrimSpace(rawB64) != "" { frameInputs[strings.TrimSpace(k)] = rawB64 }
	}

	incomingCount := 0
	for k, rawB64 := range frameInputs {
		key := strings.TrimSpace(k)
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

	resolved := resolveTwelvePoses(mergedPoses)
	for _, spec := range AllBatchPoseSpecs {
		poseDst, ok := ResolveSafeChild(packDir, path.Join("poses", varID, spec.Key+".png"))
		if !ok { return PetPack{}, PetVariant{}, errors.New("动作帧备份路径无效") }
		pngBytes, err := encodePNGBytes(resolved[spec.Key])
		if err != nil { return PetPack{}, PetVariant{}, err }
		if err := atomicWriteFile(poseDst, pngBytes); err != nil { return PetPack{}, PetVariant{}, err }
	}

	sheetBytes, err := encodePNGBytes(composeCodex8x11Sheet(resolved))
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
		Cols: 8, Rows: 11, Asymmetric: true,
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

func extractTwelvePosesFromSheet(sheet *image.NRGBA, v PetVariant) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 12)
	layout := strings.TrimSpace(v.Layout)
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	if layout == "single-image" || (cols == 1 && rows == 1) {
		base := extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)
		blink := cloneNRGBACell(base)
		applyProceduralBlinkHint(blink)
		out["idle_open"], out["idle_blink"] = base, blink
		out["walk_right"], out["walk_left"] = cloneNRGBACell(base), mirrorNRGBACell(base)
		for _, k := range []string{"wave", "jump", "hold", "tilt", "yarn", "read", "gaze"} {
			out[k] = cloneNRGBACell(base)
		}
		out["sleep"] = cloneNRGBACell(blink)
		return out
	}

	if layout == "compact-4x3" || (cols == 4 && rows == 3) {
		c, r := maxInt(4, cols), maxInt(3, rows)
		idle := extractNormalizedSheetCell(sheet, c, r, 0, 0, false)
		pickOrIdle := func(rr, cc int, flip bool) *image.NRGBA {
			cell := extractNormalizedSheetCell(sheet, c, r, rr, cc, flip)
			if countCellOpaquePixels(cell) >= 6 { return cell }
			if flip { return mirrorNRGBACell(idle) }
			return cloneNRGBACell(idle)
		}
		out["idle_open"], out["idle_blink"] = idle, pickOrIdle(0, 1, false)
		out["walk_right"], out["walk_left"] = pickOrIdle(1, 0, false), pickOrIdle(1, 0, true)
		out["wave"], out["jump"] = pickOrIdle(0, 2, false), pickOrIdle(0, 2, false)
		out["hold"], out["tilt"] = pickOrIdle(0, 3, false), pickOrIdle(0, 3, false)
		out["sleep"], out["yarn"], out["read"] = pickOrIdle(2, 2, false), pickOrIdle(2, 0, false), pickOrIdle(2, 1, false)
		out["gaze"] = cloneNRGBACell(idle)
		return out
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
	out["walk_right"] = pick([][2]int{{1, 0}, {1, 1}}, false)
	if (v.Asymmetric || layout == "codex-v2-8x11") && rows >= 3 {
		if wl := extractNormalizedSheetCell(sheet, cols, rows, 2, 0, false); countCellOpaquePixels(wl) >= 6 {
			out["walk_left"] = wl
		} else {
			out["walk_left"] = mirrorNRGBACell(out["walk_right"])
		}
	} else {
		out["walk_left"] = mirrorNRGBACell(out["walk_right"])
	}
	out["wave"] = pick([][2]int{{3, 1}, {3, 0}}, false)
	out["jump"] = pick([][2]int{{4, 2}, {4, 1}, {4, 0}}, false)
	out["hold"] = pick([][2]int{{4, 5}, {4, 6}, {4, 2}}, false)
	out["tilt"] = pick([][2]int{{5, 1}, {5, 0}}, false)
	out["sleep"] = pick([][2]int{{6, 0}, {6, 1}}, false)
	out["yarn"] = pick([][2]int{{7, 1}, {7, 0}}, false)
	out["read"] = pick([][2]int{{8, 1}, {8, 0}}, false)
	out["gaze"] = pick([][2]int{{9, 1}, {9, 0}, {10, 1}}, false)
	return out
}

// ReadCatPoses 读取任意猫咪（含大黑、8x11、4x3、单图老猫及 2.0 分批精修猫）的 12 个精修动作槽位 PNG Base64 DataURL。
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

	frames := make(map[string]string, 12)
	if !chosenPack.IsTemplate {
		packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
		for _, spec := range AllBatchPoseSpecs {
			if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", chosenVar.ID, spec.Key+".png")); ok {
				if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
					frames[spec.Key] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
				}
			}
		}
	}

	if len(frames) < len(AllBatchPoseSpecs) {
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
		extracted := extractTwelvePosesFromSheet(sheet, *chosenVar)
		for _, spec := range AllBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists { continue }
			cell := extracted[spec.Key]
			if cell == nil { cell = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH)) }
			durl, err := encodePNGDataURL(cell)
			if err != nil { return CatPosesResponse{}, err }
			frames[spec.Key] = durl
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
