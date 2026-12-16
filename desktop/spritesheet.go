package main

import (
	"bytes"
	"encoding/base64"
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
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxUploadImageSide   = 8192
	MaxUploadImagePixels = 32_000_000
)

func validateImageDimensionsFromBytes(b []byte) (image.Config, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return image.Config{}, fmt.Errorf("无法解析图片: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxUploadImageSide || cfg.Height > MaxUploadImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxUploadImagePixels {
		return cfg, newWorkshopErr(400, "image_too_large", fmt.Sprintf("图片尺寸过大（%d×%d），单边不超过 %dpx 且总像素不超过 3200 万", cfg.Width, cfg.Height, MaxUploadImageSide))
	}
	return cfg, nil
}

func decodeBase64Payload(raw string) ([]byte, string, error) {
	s := trimStr(raw)
	if s == "" {
		return nil, "", errors.New("缺少图片数据")
	}
	ext := ".png"
	if strings.HasPrefix(s, "data:") {
		meta, rest, ok := strings.Cut(s, ",")
		if !ok {
			return nil, "", errors.New("无效的 DataURL 图片数据")
		}
		meta = strings.ToLower(meta)
		switch {
		case strings.Contains(meta, "webp"):
			ext = ".webp"
		case strings.Contains(meta, "jpeg"), strings.Contains(meta, "jpg"), strings.Contains(meta, "jfif"):
			ext = ".jpg"
		case strings.Contains(meta, "gif"):
			ext = ".gif"
		}
		s = rest
	}
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		if b, err = base64.RawStdEncoding.DecodeString(s); err != nil {
			return nil, "", fmt.Errorf("图片 Base64 解码失败: %w", err)
		}
	}
	switch {
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		ext = ".webp"
	case len(b) >= 4 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		ext = ".png"
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		ext = ".jpg"
	}
	return b, ext, nil
}

func decodeNRGBAFromBase64(raw string) (*image.NRGBA, error) {
	b, _, err := decodeBase64Payload(raw)
	if err != nil {
		return nil, err
	}
	if _, err := validateImageDimensionsFromBytes(b); err != nil {
		return nil, err
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("无法解析图片: %w", err)
	}
	return toNRGBA(im), nil
}

func decodeAndNormalizePoseSlot(key, rawImg string) (*image.NRGBA, error) {
	im, err := decodeNRGBAFromBase64(rawImg)
	if err != nil {
		if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
			return nil, wsErr
		}
		return nil, newWorkshopErr(400, "invalid_image", fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
	}
	return normalizePoseCell192x208(im)
}

func encodePNGBytes(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodePNGDataURL(im image.Image) (string, error) {
	b, err := encodePNGBytes(im)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

func findProjectionValleyInRange(proj []int, total, lo, hi int, target float64) int {
	if total <= 2 {
		return maxInt(1, total/2)
	}
	lo = clampInt(lo, 1, total-2)
	hi = clampInt(hi, lo, total-1)

	zStart, zEnd, zLen, rStart := -1, -1, 0, -1
	zDist := math.MaxFloat64
	for i := lo; i <= hi+1; i++ {
		if i <= hi && proj[i] == 0 {
			if rStart < 0 {
				rStart = i
			}
			continue
		}
		if rStart >= 0 {
			rEnd := i - 1
			rLen, dist := rEnd-rStart+1, math.Abs(float64(rStart+rEnd)*0.5-target)
			if rLen > zLen || (rLen == zLen && dist < zDist) {
				zStart, zEnd, zLen, zDist = rStart, rEnd, rLen, dist
			}
			rStart = -1
		}
	}
	if zLen > 0 {
		return clampInt((zStart+zEnd+1)/2, lo, hi)
	}

	rad := clampInt(total/64, 1, 6)
	bestIdx, bestSum, bestDist := clampInt(int(math.Round(target)), lo, hi), int(^uint(0)>>1), math.MaxFloat64
	for i := lo; i <= hi; i++ {
		sum := 0
		for d := -rad; d <= rad; d++ {
			sum += proj[clampInt(i+d, 0, total-1)]
		}
		if dist := math.Abs(float64(i) - target); sum < bestSum || (sum == bestSum && dist < bestDist) {
			bestSum, bestDist, bestIdx = sum, dist, i
		}
	}
	return bestIdx
}

func findProjectionGridCuts(proj []int, total, count int) []int {
	if count <= 1 {
		return []int{0, total}
	}
	if count == 2 {
		lo := clampInt(int(math.Round(float64(total)*0.32)), 1, maxInt(1, total-2))
		hi := clampInt(int(math.Round(float64(total)*0.68)), lo, maxInt(lo, total-1))
		return []int{0, findProjectionValleyInRange(proj, total, lo, hi, float64(total)*0.5), total}
	}
	cuts := []int{0}
	margin := maxInt(2, int(math.Round(float64(total)*0.09)))
	for i := 1; i < count; i++ {
		target, prev := float64(total)*float64(i)/float64(count), cuts[len(cuts)-1]
		lo, hi := maxInt(prev+1, int(math.Round(target))-margin), minInt(total-1, int(math.Round(target))+margin)
		if hi < lo {
			v := clampInt(int(math.Round(target)), prev+1, total-1)
			lo, hi = v, v
		}
		cuts = append(cuts, findProjectionValleyInRange(proj, total, lo, hi, target))
	}
	return append(cuts, total)
}

func measureMainBodyInRect(work *image.NRGBA, bb image.Rectangle) (float64, int) {
	bw, bh := bb.Dx(), bb.Dy()
	if bw <= 0 || bh <= 0 {
		return float64(bb.Min.X+bb.Max.X) * 0.5, bb.Max.Y
	}
	mask := make([]bool, bw*bh)
	for y := 0; y < bh; y++ {
		row := (bb.Min.Y + y) * work.Stride
		for x := 0; x < bw; x++ {
			mask[y*bw+x] = work.Pix[row+(bb.Min.X+x)*4+3] > 24
		}
	}
	compID, q := make([]int, bw*bh), make([]int, 0, 256)
	bestComp, bestCnt, nextComp := 0, 0, 0
	push := func(ni int) {
		if mask[ni] && compID[ni] == 0 {
			compID[ni], q = nextComp, append(q, ni)
		}
	}
	for i, on := range mask {
		if !on || compID[i] != 0 {
			continue
		}
		nextComp++
		compID[i], q = nextComp, append(q[:0], i)
		for hd := 0; hd < len(q); hd++ {
			cur := q[hd]
			cx, cy := cur%bw, cur/bw
			if cx > 0 {
				push(cur - 1)
			}
			if cx+1 < bw {
				push(cur + 1)
			}
			if cy > 0 {
				push(cur - bw)
			}
			if cy+1 < bh {
				push(cur + bw)
			}
		}
		if len(q) > bestCnt {
			bestCnt, bestComp = len(q), nextComp
		}
	}
	if bestComp == 0 || bestCnt == 0 {
		return float64(bb.Min.X+bb.Max.X) * 0.5, bb.Max.Y
	}
	var sumX float64
	maxY := 0
	for i, cid := range compID {
		if cid == bestComp {
			sumX += float64(bb.Min.X+i%bw) + 0.5
			maxY = maxInt(maxY, i/bw)
		}
	}
	return sumX / float64(bestCnt), bb.Min.Y + maxY + 1
}

func SliceBatchGrid(img *image.NRGBA, cols, rows int, preserveLift bool) ([]*image.NRGBA, bool, bool, bool, string) {
	if cols < 1 {
		cols = 2
	}
	if rows < 1 {
		rows = 2
	}
	total := cols * rows
	cells := make([]*image.NRGBA, total)
	for i := range cells {
		cells[i] = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
	if img == nil || img.Bounds().Dx() < cols*2 || img.Bounds().Dy() < rows*2 {
		return cells, false, false, false, "#3c6117"
	}
	work, hadAlpha, stripped, domHex, messy := stripSolidBackgroundCanvasOpts(img, cols, rows, preserveLift)
	if messy {
		return cells, false, false, true, domHex
	}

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
	colCuts, rowCuts := findProjectionGridCuts(colProj, w, cols), findProjectionGridCuts(rowProj, h, rows)

	type cellMeta struct {
		bbox            image.Rectangle
		hasBox          bool
		catCX           float64
		catBot, rawLift int
	}
	metas := make([]cellMeta, total)
	maxBW, maxBHWithLift := 1, 1
	for ry := 0; ry < rows; ry++ {
		rowGround := 0
		for cx := 0; cx < cols; cx++ {
			idx := ry*cols + cx
			if bb, ok := findOpaqueBoundsInRect(work, image.Rect(colCuts[cx], rowCuts[ry], colCuts[cx+1], rowCuts[ry+1]), 18); ok {
				catCX, catBot := float64(bb.Min.X+bb.Max.X)*0.5, bb.Max.Y
				if preserveLift {
					catCX, catBot = measureMainBodyInRect(work, bb)
				}
				metas[idx] = cellMeta{bbox: bb, hasBox: true, catCX: catCX, catBot: catBot}
				rowGround = maxInt(rowGround, catBot)
			}
		}
		for cx := 0; cx < cols; cx++ {
			m := &metas[ry*cols+cx]
			if !m.hasBox {
				continue
			}
			if preserveLift && rowGround > m.catBot {
				m.rawLift = rowGround - m.catBot
			}
			maxBW = maxInt(maxBW, m.bbox.Dx())
			effH := m.bbox.Dy()
			if preserveLift {
				effH += minInt(m.rawLift, int(math.Round(float64(m.bbox.Dy())*0.28)))
			}
			maxBHWithLift = maxInt(maxBHWithLift, effH)
		}
	}

	safeW, safeH := 172.0, 188.0
	if preserveLift {
		safeW, safeH = 184.0, 186.0
	}
	sc := math.Min(safeW/float64(maxBW), safeH/float64(maxBHWithLift))
	for i, m := range metas {
		if !m.hasBox {
			continue
		}
		bb := m.bbox
		dw := clampInt(int(math.Round(float64(bb.Dx())*sc)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*sc)), 1, FootBaselineY)
		dstX, dstY := (StandardCellW-dw)/2, FootBaselineY-dh
		if preserveLift {
			dstX = clampInt(int(math.Round(float64(StandardCellW)*0.5-(m.catCX-float64(bb.Min.X))*sc)), 2, maxInt(2, StandardCellW-dw-2))
			liftPx := minInt(26, int(math.Round(float64(m.rawLift)*sc)))
			dstY = clampInt(int(math.Round(float64(FootBaselineY-liftPx)-float64(m.catBot-bb.Min.Y)*sc)), 2, maxInt(2, StandardCellH-dh-2))
		}
		xdraw.CatmullRom.Scale(cells[i], image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
	}
	if metas[0].hasBox {
		domHex = dominantColorHex(cells[0])
	}
	return cells, hadAlpha, stripped, false, domHex
}

func SliceBatch2x2(img *image.NRGBA) (cells [4]*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	list, ha, st, ms, dom := SliceBatchGrid(img, 2, 2, false)
	copy(cells[:], list)
	return cells, ha, st, ms, dom
}

func cloneNRGBACell(src *image.NRGBA) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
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
	if work == nil {
		return dst
	}
	bb, ok := findOpaqueBoundsInRect(work, work.Bounds(), 18)
	if !ok {
		return dst
	}
	baseFit := 1.0
	if work.Bounds().Dx() != StandardCellW || work.Bounds().Dy() != StandardCellH || bb.Dx() > 184 || bb.Dy() > 200 {
		baseFit = math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
	}
	dw := clampInt(int(math.Round(float64(bb.Dx())*baseFit)), 1, StandardCellW)
	dh := clampInt(int(math.Round(float64(bb.Dy())*baseFit)), 1, FootBaselineY)
	ox, oy := (StandardCellW-dw)/2, FootBaselineY-dh
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), work, bb, xdraw.Over, nil)
	return dst
}

func normalizePoseCell192x208(im *image.NRGBA) (*image.NRGBA, error) {
	if im == nil || im.Bounds().Dx() < 1 || im.Bounds().Dy() < 1 {
		return nil, errors.New("缺少动作帧图片")
	}
	if im.Bounds().Dx() == StandardCellW && im.Bounds().Dy() == StandardCellH && HasAlphaTransparency(im) {
		return cloneNRGBACell(im), nil
	}
	work := toNRGBA(im)
	if !HasAlphaTransparency(work) {
		var messy bool
		if work, _, _, _, messy = stripSolidBackgroundCanvas(work); messy {
			return nil, newWorkshopErr(422, "messy_photo", messyPhotoGuidance)
		}
	}
	return fitOpaqueToStandardCell(work), nil
}

func poseTransformCell(src *image.NRGBA, dx, dy int, sx, sy, deg, pivotYRatio float64) *image.NRGBA {
	if src == nil {
		return image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	}
	if dx == 0 && dy == 0 && math.Abs(sx-1.0) < 0.001 && math.Abs(sy-1.0) < 0.001 && math.Abs(deg) < 0.1 {
		return cloneNRGBACell(src)
	}
	w, h := StandardCellW, StandardCellH
	stage := image.NewNRGBA(image.Rect(0, 0, w, h))
	bb, ok := findOpaqueBoundsInRect(src, src.Bounds(), 12)
	if !ok {
		return stage
	}
	dw, dh := maxInt(1, int(math.Round(float64(bb.Dx())*sx))), maxInt(1, int(math.Round(float64(bb.Dy())*sy)))
	dstX, dstY := int(math.Round(float64(bb.Min.X+bb.Max.X)*0.5-float64(dw)*0.5))+dx, bb.Max.Y-dh+dy
	xdraw.CatmullRom.Scale(stage, image.Rect(dstX, dstY, dstX+dw, dstY+dh), src, bb, xdraw.Over, nil)
	if math.Abs(deg) < 0.1 {
		return stage
	}

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	px, py := float64(w)*0.5, float64(h)*clampFloat(pivotYRatio, 0.10, 0.98)
	cosR, sinR := math.Cos(-deg*math.Pi/180.0), math.Sin(-deg*math.Pi/180.0)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rx, ry := float64(x)-px, float64(y)-py
			u, v := rx*cosR-ry*sinR+px, rx*sinR+ry*cosR+py
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 {
				continue
			}
			fu, fv := u-float64(iu), v-float64(iv)
			ps := [4]int{iv*stage.Stride + iu*4, iv*stage.Stride + iu*4 + 4, (iv+1)*stage.Stride + iu*4, (iv+1)*stage.Stride + iu*4 + 4}
			ws := [4]float64{(1 - fu) * (1 - fv), fu * (1 - fv), (1 - fu) * fv, fu * fv}
			var a, c0, c1, c2 float64
			for q := 0; q < 4; q++ {
				wa := ws[q] * float64(stage.Pix[ps[q]+3])
				a += wa
				c0 += wa * float64(stage.Pix[ps[q]])
				c1 += wa * float64(stage.Pix[ps[q]+1])
				c2 += wa * float64(stage.Pix[ps[q]+2])
			}
			if a >= 1.0 {
				di := y*out.Stride + x*4
				out.Pix[di] = uint8(clampFloat(math.Round(c0/a), 0, 255))
				out.Pix[di+1] = uint8(clampFloat(math.Round(c1/a), 0, 255))
				out.Pix[di+2] = uint8(clampFloat(math.Round(c2/a), 0, 255))
				out.Pix[di+3] = uint8(clampFloat(math.Round(a), 0, 255))
			}
		}
	}
	return out
}

type progressiveSheetMeta struct {
	walkFrames, yarnFrames, gazeDirs, jumpFrames        int
	asymmetric, directionalJump, frontJump, singleImage bool
}

func resolveProgressivePoses(provided map[string]*image.NRGBA) (map[string]*image.NRGBA, progressiveSheetMeta) {
	canon := make(map[string]*image.NRGBA, len(provided))
	for k, im := range provided {
		if im != nil && countCellOpaquePixels(im) > 0 {
			ck := CanonicalPoseKey(k)
			if _, exists := canon[ck]; k == ck || !exists {
				canon[ck] = im
			}
		}
	}
	out := make(map[string]*image.NRGBA, len(canon)+8)
	baseIdle := canon["idle_open"]
	for _, spec := range allKnownPoseSpecs {
		if baseIdle != nil {
			break
		}
		baseIdle = canon[spec.Key]
	}
	if baseIdle == nil {
		baseIdle = makeFallbackCatImage()
	}

	out["idle_open"] = cloneNRGBACell(baseIdle)
	for _, key := range []string{"idle_blink", "read", "sleep", "wave", "jump", "hold", "tilt"} {
		if im := canon[key]; im != nil {
			out[key] = cloneNRGBACell(im)
		}
	}

	isSingleOnly := len(canon) == 0 || (len(canon) == 1 && canon["idle_open"] != nil)
	collectWalk := func(prefix string) ([]*image.NRGBA, bool) {
		var list []*image.NRGBA
		hasExt := false
		for i := 0; i < 8; i++ {
			if im := canon[fmt.Sprintf("%s%d", prefix, i)]; im != nil {
				list, hasExt = append(list, im), hasExt || i >= 4
			}
		}
		return list, hasExt
	}
	fillWalk := func(dstPfx, srcPfx string, src []*image.NRGBA, hasExt, mirror bool) {
		targetN := 4
		if len(src) >= 5 || hasExt {
			targetN = 8
		}
		for i := 0; i < targetN; i++ {
			im := canon[fmt.Sprintf("%s%d", srcPfx, i)]
			if im == nil {
				im = src[i%len(src)]
			}
			if mirror {
				out[fmt.Sprintf("%s%d", dstPfx, i)] = mirrorNRGBACell(im)
			} else {
				out[fmt.Sprintf("%s%d", dstPfx, i)] = cloneNRGBACell(im)
			}
		}
	}

	wr, wrExt := collectWalk("walk_right_")
	wl, wlExt := collectWalk("walk_left_")
	meta := progressiveSheetMeta{frontJump: true, singleImage: isSingleOnly}
	if len(wr) >= 2 {
		meta.walkFrames, meta.singleImage = minInt(8, len(wr)), false
		fillWalk("walk_right_", "walk_right_", wr, wrExt, false)
		if len(wl) >= 2 {
			meta.asymmetric = true
			fillWalk("walk_left_", "walk_left_", wl, wlExt, false)
		}
	} else if len(wl) >= 2 {
		meta.walkFrames, meta.singleImage = minInt(8, len(wl)), false
		fillWalk("walk_right_", "walk_left_", wl, wlExt, true)
	} else if isSingleOnly {
		meta.walkFrames = 1
	}

	for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
		if im := canon[k]; im != nil {
			out[k], meta.singleImage = cloneNRGBACell(im), false
			meta.yarnFrames++
		}
	}
	for _, k := range [5]string{"jump_rise", "jump_apex", "jump_fall", "jump_land", "jump_hop"} {
		if im := canon[k]; im != nil {
			out[k], meta.singleImage = cloneNRGBACell(im), false
			meta.jumpFrames++
		}
	}
	meta.jumpFrames = minInt(4, meta.jumpFrames)
	meta.frontJump = meta.jumpFrames < 2

	cardCnt, diagCnt := 0, 0
	for i, k := range [8]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left", "gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"} {
		if im := canon[k]; im != nil {
			out[k], meta.singleImage = cloneNRGBACell(im), false
			if i < 4 {
				cardCnt++
			} else {
				diagCnt++
			}
		}
	}
	if diagCnt > 0 && cardCnt+diagCnt >= 2 {
		meta.gazeDirs = 8
	} else if cardCnt+diagCnt >= 2 || canon["gaze_right"] != nil || canon["gaze_left"] != nil {
		meta.gazeDirs = 4
	}
	return out, meta
}

func composeCodex8x11Sheet(poses map[string]*image.NRGBA, meta progressiveSheetMeta) *image.NRGBA {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	put := func(r, c int, cell *image.NRGBA) {
		if cell != nil && r >= 0 && r < rows && c >= 0 && c < cols {
			xdraw.Draw(sheet, image.Rect(c*StandardCellW, r*StandardCellH, (c+1)*StandardCellW, (r+1)*StandardCellH), cell, cell.Bounds().Min, xdraw.Src)
		}
	}
	idleOpen := poses["idle_open"]
	if idleOpen == nil {
		idleOpen = makeFallbackCatImage()
	}
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			put(r, c, idleOpen)
		}
	}
	if meta.singleImage {
		return sheet
	}
	firstCell := func(cands ...*image.NRGBA) *image.NRGBA {
		for _, c := range cands {
			if c != nil {
				return c
			}
		}
		return idleOpen
	}

	idleBlink, wave, jump, hold, tilt := poses["idle_blink"], poses["wave"], poses["jump"], poses["hold"], poses["tilt"]
	sleep, read := poses["sleep"], poses["read"]

	if idleBlink != nil {
		for c, cell := range [8]*image.NRGBA{
			idleOpen, poseTransformCell(idleOpen, 0, 0, 1.006, 0.992, 0, 0.96),
			idleBlink, poseTransformCell(idleBlink, 0, 0, 1.012, 0.984, 0, 0.96),
			idleBlink, poseTransformCell(idleOpen, 0, 0, 0.995, 1.008, 0, 0.96),
			idleOpen, poseTransformCell(idleOpen, 0, 0, 1.004, 0.995, 0, 0.96),
		} {
			put(0, c, cell)
		}
	}

	if meta.walkFrames >= 2 && poses["walk_right_0"] != nil {
		fillWalkRow := func(row int, pfx string, has8 bool) [8]*image.NRGBA {
			var cells [8]*image.NRGBA
			base0 := poses[pfx+"0"]
			for c := 0; c < 8; c++ {
				cell := firstCell(poses[fmt.Sprintf("%s%d", pfx, c%4)], base0)
				if has8 {
					cell = firstCell(poses[fmt.Sprintf("%s%d", pfx, c)], cell)
				} else if c%2 == 1 {
					cell = poseTransformCell(cell, 0, -1, 1.0, 1.0, 0, 0.92)
				}
				cells[c] = cell
				put(row, c, cell)
			}
			return cells
		}
		row1 := fillWalkRow(1, "walk_right_", meta.walkFrames >= 5 || poses["walk_right_4"] != nil)
		if meta.asymmetric && poses["walk_left_0"] != nil {
			fillWalkRow(2, "walk_left_", poses["walk_left_4"] != nil)
		} else {
			for c := 0; c < 8; c++ {
				put(2, c, mirrorNRGBACell(row1[c]))
			}
		}
	}

	if wave != nil {
		for c, cell := range [8]*image.NRGBA{
			idleOpen, wave, poseTransformCell(wave, 0, 0, 0.996, 1.006, 0, 0.96), wave,
			poseTransformCell(wave, 0, 0, 1.004, 0.994, 0, 0.96), firstCell(idleBlink, wave), wave, idleOpen,
		} {
			put(3, c, cell)
		}
	}

	for c, cell := range [5]*image.NRGBA{
		firstCell(poses["jump_rise"], jump),
		firstCell(poses["jump_hop"], jump, poses["jump_rise"]),
		firstCell(poses["jump_apex"], jump, poses["jump_rise"]),
		firstCell(poses["jump_fall"], poses["jump_apex"], jump),
		firstCell(poses["jump_land"]),
	} {
		put(4, c, cell)
	}
	if hold != nil {
		put(4, 5, hold)
		put(4, 6, poseTransformCell(hold, -2, 0, 1.0, 1.0, 7.0, 0.18))
		put(4, 7, poseTransformCell(hold, 2, 0, 1.0, 1.0, -7.0, 0.18))
	}

	if tilt != nil {
		for c, deg := range [8]float64{0, 0, 3.5, 5.5, 3.0, 0, -3.5, -2.5} {
			if c == 1 {
				put(5, 1, tilt)
			} else {
				put(5, c, poseTransformCell(tilt, 0, 0, 1.0, 1.0, deg, 0.84))
			}
		}
	}

	if sleep != nil {
		sy := [8]float64{1.0, 1.012, 1.026, 1.032, 1.024, 1.010, 0.994, 0.990}
		sx := [8]float64{1.0, 0.995, 0.988, 0.985, 0.989, 0.996, 1.004, 1.006}
		put(6, 0, sleep)
		for c := 1; c < 8; c++ {
			put(6, c, poseTransformCell(sleep, 0, 0, sx[c], sy[c], 0, 0.96))
		}
	}

	if meta.yarnFrames >= 2 {
		var avail []*image.NRGBA
		for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
			if poses[k] != nil {
				avail = append(avail, poses[k])
			}
		}
		if len(avail) >= 2 {
			for c := 0; c < 8; c++ {
				cell := poses[fmt.Sprintf("yarn_%d", c/2)]
				if cell == nil {
					cell = avail[(c/2)%len(avail)]
				}
				put(7, c, cell)
			}
		}
	}

	if read != nil {
		dx := [8]int{-1, 0, 1, 1, 0, -1, -1, 0}
		sy := [8]float64{0.995, 1.0, 1.006, 1.010, 1.005, 0.998, 0.992, 0.995}
		for c := 0; c < 8; c++ {
			if c == 1 {
				put(8, 1, read)
			} else {
				put(8, c, poseTransformCell(read, dx[c], 0, 1.0, sy[c], 0, 0.95))
			}
		}
	}

	if meta.gazeDirs >= 4 {
		putSec := func(sec int, cell *image.NRGBA) {
			sec = ((sec % 16) + 16) % 16
			put(9+sec/8, sec%8, cell)
		}
		gUp, gDown := firstCell(poses["gaze_up"]), firstCell(poses["gaze_down"])
		gRight, gLeft := poses["gaze_right"], poses["gaze_left"]
		if gLeft == nil && gRight != nil {
			gLeft = mirrorNRGBACell(gRight)
		} else if gRight == nil && gLeft != nil {
			gRight = mirrorNRGBACell(gLeft)
		}
		gRight, gLeft = firstCell(gRight), firstCell(gLeft)
		if meta.gazeDirs >= 8 {
			dirs8 := [8]*image.NRGBA{
				gUp, firstCell(poses["gaze_ur"], gRight, gUp), gRight, firstCell(poses["gaze_dr"], gRight, gDown),
				gDown, firstCell(poses["gaze_dl"], gLeft, gDown), gLeft, firstCell(poses["gaze_ul"], gLeft, gUp),
			}
			for sec := 0; sec < 16; sec++ {
				putSec(sec, dirs8[((sec+1)/2)%8])
			}
		} else {
			for _, grp := range []struct {
				c    *image.NRGBA
				secs []int
			}{{gUp, []int{0, 15, 1}}, {gRight, []int{2, 3, 4, 5}}, {gDown, []int{6, 7, 8, 9}}, {gLeft, []int{10, 11, 12, 13, 14}}} {
				for _, s := range grp.secs {
					putSec(s, grp.c)
				}
			}
		}
	}
	return sheet
}

func BuildProgressive8x11Sheet(provided map[string]*image.NRGBA) *image.NRGBA {
	norm := make(map[string]*image.NRGBA, maxInt(1, len(provided)))
	for k, im := range provided {
		if im == nil {
			continue
		}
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
		if _, exists := out[dstKey]; exists {
			return
		}
		if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", varID, diskKey+".png")); ok {
			if raw, err := os.ReadFile(pPath); err == nil {
				if im, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
					if norm, nerr := normalizePoseCell192x208(toNRGBA(im)); nerr == nil && countCellOpaquePixels(norm) >= 20 {
						out[dstKey] = norm
					}
				}
			}
		}
	}
	for _, spec := range allKnownPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for legacyKey, canonKey := range LegacyPoseKeyAliases {
		tryLoad(legacyKey, canonKey)
	}
	tryLoad("jump_hop", "jump_hop")
	return out
}

func (ps *PackStore) CommitBatchesCat(req CommitBatchesRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	rawPackID, rawVarID := trimStr(req.PackID), trimStr(req.VariantID)
	packID, _ := resolvePackAndVarSlug(rawPackID, req.PackName, "my-cats", "", "")
	packDir := filepath.Join(ps.PacksDir, packID)
	existingPack, hasExisting := readPackJSON(filepath.Join(packDir, "pack.json"))
	var existingVar *PetVariant
	if hasExisting && IsValidIdentifier(rawVarID) {
		for i := range existingPack.Variants {
			if existingPack.Variants[i].ID == rawVarID {
				cp := existingPack.Variants[i].Clone()
				existingVar = &cp
				break
			}
		}
	}
	varName := firstNonEmpty(req.VariantName, req.Name)
	if varName == "" && existingVar != nil {
		varName = existingVar.Name
	}
	varName = firstNonEmpty(varName, "新猫咪")
	_, varID := resolvePackAndVarSlug(packID, req.PackName, "my-cats", rawVarID, varName)

	mergedPoses := make(map[string]*image.NRGBA, 32)
	if !req.ReplaceAllPoses {
		diskPoses := loadSavedVariantPosesFromDisk(packDir, varID)
		if existingVar != nil && (existingVar.PoseSchema >= 2 || len(existingVar.ProvidedPoses) > 0) {
			for _, pk := range existingVar.ProvidedPoses {
				if ck := CanonicalPoseKey(pk); diskPoses[ck] != nil {
					mergedPoses[ck] = diskPoses[ck]
				}
			}
		} else if existingVar != nil && existingVar.SingleImage {
			if im := diskPoses["idle_open"]; im != nil {
				mergedPoses["idle_open"] = im
			}
		} else {
			mergedPoses = diskPoses
		}
		for _, ck := range req.ClearedKeys {
			if canonK := CanonicalPoseKey(ck); canonK != "" {
				delete(mergedPoses, canonK)
				if canonK == "jump" {
					delete(mergedPoses, "jump_hop")
				}
			}
		}
	}

	frameInputs := make(map[string]string, 24)
	for k, rawB64 := range req.Frames {
		if trimStr(rawB64) != "" {
			if ck := CanonicalPoseKey(k); k == ck || frameInputs[ck] == "" {
				frameInputs[ck] = rawB64
			}
		}
	}
	if len(frameInputs) == 0 {
		for i, entry := range req.Poses {
			if rawB64 := trimStr(entry.ImageBase64); rawB64 != "" {
				key := CanonicalPoseKey(entry.Key)
				if key == "" && i < len(AllBatchPoseSpecs) {
					key = AllBatchPoseSpecs[i].Key
				}
				if key != "" && (entry.Key == key || frameInputs[key] == "") {
					frameInputs[key] = rawB64
				}
			}
		}
	}

	hasJump, hasJumpHop := false, false
	for k, rawB64 := range frameInputs {
		key := CanonicalPoseKey(k)
		if !IsKnownPoseKey(key) || trimStr(rawB64) == "" {
			continue
		}
		norm, err := decodeAndNormalizePoseSlot(key, rawB64)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if countCellOpaquePixels(norm) < 20 {
			delete(mergedPoses, key)
			continue
		}
		mergedPoses[key] = norm
		hasJump, hasJumpHop = hasJump || key == "jump", hasJumpHop || key == "jump_hop"
	}
	if hasJump && !hasJumpHop {
		delete(mergedPoses, "jump_hop")
	}
	for k, im := range mergedPoses {
		if im == nil || countCellOpaquePixels(im) < 20 {
			delete(mergedPoses, k)
		}
	}
	if len(mergedPoses) == 0 {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "missing_frames", "请至少保留 1 张有效动作帧")
	}
	mergedPoses, _ = NormalizeAcrossPoses(mergedPoses)

	providedKeys := make([]string, 0, len(mergedPoses))
	for k, im := range mergedPoses {
		if im != nil && countCellOpaquePixels(im) >= 20 {
			providedKeys = append(providedKeys, k)
		} else {
			delete(mergedPoses, k)
		}
	}
	if len(providedKeys) == 0 {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "missing_frames", "请至少保留 1 张有效动作帧")
	}
	sort.Strings(providedKeys)

	for _, key := range providedKeys {
		poseDst, ok := ResolveSafeChild(packDir, path.Join("poses", varID, key+".png"))
		if !ok {
			return PetPack{}, PetVariant{}, errors.New("动作帧备份路径无效")
		}
		pngBytes, err := encodePNGBytes(mergedPoses[key])
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if err := atomicWriteFile(poseDst, pngBytes); err != nil {
			return PetPack{}, PetVariant{}, err
		}
	}

	if posesDir, ok := ResolveSafeChild(packDir, path.Join("poses", varID)); ok {
		if req.ReplaceAllPoses {
			keep := make(map[string]bool, len(providedKeys))
			for _, k := range providedKeys {
				keep[k+".png"] = true
			}
			if ents, err := os.ReadDir(posesDir); err == nil {
				for _, ent := range ents {
					if !ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".png") && !keep[ent.Name()] {
						_ = os.Remove(filepath.Join(posesDir, ent.Name()))
					}
				}
			}
		} else {
			rmKey := func(canonK string) {
				if canonK != "" && mergedPoses[canonK] == nil {
					_ = os.Remove(filepath.Join(posesDir, canonK+".png"))
					for leg, mapped := range LegacyPoseKeyAliases {
						if mapped == canonK {
							_ = os.Remove(filepath.Join(posesDir, leg+".png"))
						}
					}
				}
			}
			for _, ck := range req.ClearedKeys {
				canonK := CanonicalPoseKey(ck)
				rmKey(canonK)
				if canonK == "jump" {
					rmKey("jump_hop")
				}
			}
			if hasJump && !hasJumpHop {
				rmKey("jump_hop")
			}
		}
	}

	resolved, meta := resolveProgressivePoses(mergedPoses)
	sheetBytes, err := encodePNGBytes(composeCodex8x11Sheet(resolved, meta))
	if err != nil {
		return PetPack{}, PetVariant{}, err
	}
	assetRel := varID + "/spritesheet.png"
	assetDst, ok := ResolveSafeChild(packDir, assetRel)
	if !ok {
		return PetPack{}, PetVariant{}, errors.New("目标精灵表路径无效")
	}
	if err := atomicWriteFile(assetDst, sheetBytes); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	colHex := trimStr(req.Color)
	if colHex == "" && existingVar != nil {
		colHex = existingVar.Color
	}
	newVar := PetVariant{
		ID: varID, Name: varName, Color: firstNonEmpty(colHex, dominantColorHex(resolved["idle_open"])),
		Thumb: writeVariantThumb(packDir, varID, "", sheetBytes, 8, 11), Asset: assetRel,
		Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: 8, Rows: 11, Asymmetric: meta.asymmetric,
		WalkFrames: meta.walkFrames, YarnFrames: meta.yarnFrames, GazeDirs: meta.gazeDirs, JumpFrames: meta.jumpFrames,
		DirectionalJump: meta.directionalJump, FrontJump: meta.frontJump, PoseSchema: 2, ProvidedPoses: providedKeys,
	}
	return ps.saveUpsertedVariantUnlocked(packID, rawPackID, req.PackName, newVar, false)
}

func countCellOpaquePixels(im *image.NRGBA) int {
	if im == nil {
		return 0
	}
	w, h, cnt := im.Bounds().Dx(), im.Bounds().Dy(), 0
	for y := 0; y < h; y += 2 {
		row := y * im.Stride
		for x := 0; x < w; x += 2 {
			if im.Pix[row+x*4+3] > 20 {
				cnt++
			}
		}
	}
	return cnt
}

func extractNormalizedSheetCell(sheet *image.NRGBA, cols, rows, row, col int, flipX bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	if sheet == nil {
		return dst
	}
	cols, rows = maxInt(1, cols), maxInt(1, rows)
	row, col = clampInt(row, 0, rows-1), clampInt(col, 0, cols-1)
	b := sheet.Bounds()
	cw, ch := maxInt(1, b.Dx()/cols), maxInt(1, b.Dy()/rows)
	srcRect := image.Rect(b.Min.X+col*cw, b.Min.Y+row*ch, minInt(b.Max.X, b.Min.X+(col+1)*cw), minInt(b.Max.Y, b.Min.Y+(row+1)*ch))
	if srcRect.Dx() == StandardCellW && srcRect.Dy() == StandardCellH {
		xdraw.Draw(dst, dst.Bounds(), sheet, srcRect.Min, xdraw.Src)
	} else if bb, ok := findOpaqueBoundsInRect(sheet, srcRect, 16); ok {
		sc := math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
		dw, dh := clampInt(int(math.Round(float64(bb.Dx())*sc)), 1, StandardCellW), clampInt(int(math.Round(float64(bb.Dy())*sc)), 1, FootBaselineY)
		ox, oy := (StandardCellW-dw)/2, FootBaselineY-dh
		xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), sheet, bb, xdraw.Over, nil)
	}
	if flipX {
		flipHorizontalNRGBA(dst)
	}
	return dst
}

func extractPosesFromSheet(sheet *image.NRGBA, v PetVariant) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, 32)
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	if trimStr(v.Layout) == "single-image" || (cols == 1 && rows == 1) {
		sheet = BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)})
		cols, rows, v.Layout, v.WalkFrames, v.FrontJump = 8, 11, "codex-v2-8x11", 1, true
	}

	idle := extractNormalizedSheetCell(sheet, cols, rows, 0, 0, false)
	pick := func(cands ...[2]int) *image.NRGBA {
		for _, rc := range cands {
			if rc[0] >= 0 && rc[0] < rows && rc[1] >= 0 && rc[1] < cols {
				if cell := extractNormalizedSheetCell(sheet, cols, rows, rc[0], rc[1], false); countCellOpaquePixels(cell) >= 6 {
					return cell
				}
			}
		}
		return cloneNRGBACell(idle)
	}

	out["idle_open"] = idle
	out["idle_blink"] = pick([2]int{0, 2}, [2]int{0, 1}, [2]int{0, 0})
	out["read"] = pick([2]int{8, 1}, [2]int{8, 0})
	out["sleep"] = pick([2]int{6, 0}, [2]int{6, 1})
	out["wave"] = pick([2]int{3, 1}, [2]int{3, 3}, [2]int{3, 6}, [2]int{3, 0})
	if v.DirectionalJump || v.FrontJump || v.JumpFrames >= 2 {
		out["jump"] = pick([2]int{4, 1}, [2]int{4, 2}, [2]int{4, 0})
	} else {
		out["jump"] = pick([2]int{4, 1}, [2]int{4, 2}, [2]int{4, 3}, [2]int{4, 0})
	}
	out["hold"] = pick([2]int{4, 5}, [2]int{4, 6}, [2]int{4, 2})
	out["tilt"] = pick([2]int{5, 1}, [2]int{5, 0})

	legacyFull := (v.Layout == "codex-v2-8x11" || v.Layout == "") &&
		v.WalkFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 && v.JumpFrames == 0 && rows >= 11
	walkN := 4
	if (v.WalkFrames >= 5 || legacyFull) && cols >= 8 {
		walkN = 8
	}
	for i := 0; i < walkN; i++ {
		out[fmt.Sprintf("walk_right_%d", i)] = pick([2]int{1, i}, [2]int{1, 0})
		if v.Asymmetric && (v.WalkFrames >= 2 || legacyFull) && rows >= 3 {
			out[fmt.Sprintf("walk_left_%d", i)] = pick([2]int{2, i}, [2]int{2, 0})
		}
	}
	if (v.YarnFrames >= 2 || legacyFull) && rows >= 8 {
		for i := 0; i < 4; i++ {
			out[fmt.Sprintf("yarn_%d", i)] = pick([2]int{7, i * 2}, [2]int{7, 0})
		}
	}
	if (v.GazeDirs >= 4 || legacyFull) && rows >= 11 {
		for i, g := range []struct {
			k    string
			r, c int
		}{
			{"gaze_up", 9, 0}, {"gaze_right", 9, 4}, {"gaze_down", 10, 0}, {"gaze_left", 10, 4},
			{"gaze_ur", 9, 2}, {"gaze_dr", 9, 6}, {"gaze_dl", 10, 2}, {"gaze_ul", 10, 6},
		} {
			if i < 4 || v.GazeDirs >= 8 || legacyFull {
				out[g.k] = pick([2]int{g.r, g.c})
			}
		}
	}
	if (v.DirectionalJump || v.JumpFrames >= 2) && rows >= 5 {
		for _, j := range []struct {
			k string
			c int
		}{{"jump_rise", 0}, {"jump_apex", 2}, {"jump_fall", 3}, {"jump_land", 4}} {
			out[j.k] = pick([2]int{4, j.c})
		}
	}
	return out
}

func readPoseDataURL(packDir, varID, key string) string {
	if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", varID, key+".png")); ok {
		if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
			return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
		}
	}
	return ""
}

func (ps *PackStore) ReadCatPoses(packID, variantID string) (CatPosesResponse, error) {
	reqPackID, reqVarID := trimStr(packID), trimStr(variantID)
	if reqPackID == "" && reqVarID == "" {
		prim := ps.LoadSettings().PrimaryCat()
		reqPackID, reqVarID = prim.PackID, prim.VariantID
	}

	packs := ps.Packs()
	var chosenPack *PetPack
	if reqPackID != "" {
		for i := range packs {
			if packs[i].ID == reqPackID {
				chosenPack = &packs[i]
				break
			}
		}
		if chosenPack == nil {
			return CatPosesResponse{}, newWorkshopErr(404, "pack_not_found", "未找到指定猫咪分组")
		}
	} else {
		for i := range packs {
			if containsVariant(packs[i].Variants, reqVarID) {
				chosenPack = &packs[i]
				break
			}
		}
		if chosenPack == nil && len(packs) > 0 {
			chosenPack = &packs[0]
		}
	}
	if chosenPack == nil || len(chosenPack.Variants) == 0 {
		return CatPosesResponse{}, newWorkshopErr(404, "cat_not_found", "未找到可用猫咪")
	}

	var chosenVar *PetVariant
	targetVarID := firstNonEmpty(reqVarID, chosenPack.DefaultVariant, chosenPack.Variants[0].ID)
	for i := range chosenPack.Variants {
		if chosenPack.Variants[i].ID == targetVarID {
			chosenVar = &chosenPack.Variants[i]
			break
		}
	}
	if chosenVar == nil {
		return CatPosesResponse{}, newWorkshopErr(404, "variant_not_found", "未找到指定猫咪角色")
	}

	packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
	loadSheet := func() *image.NRGBA {
		var rawAsset []byte
		if chosenPack.IsTemplate {
			rawAsset, _ = ps.ReadTemplateBytes(chosenPack.ID, chosenVar.Asset)
		} else if p, ok := ResolveSafeChild(packDir, chosenVar.Asset); ok {
			rawAsset, _ = os.ReadFile(p)
		}
		if len(rawAsset) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(rawAsset)); err == nil {
				return toNRGBA(im)
			}
		}
		return makeFallbackCatImage()
	}
	buildReply := func(frames map[string]string) CatPosesResponse {
		posesOrdered := make([]string, len(AllBatchPoseSpecs))
		for i, spec := range AllBatchPoseSpecs {
			posesOrdered[i] = frames[spec.Key]
		}
		return CatPosesResponse{
			OK: true, PackID: chosenPack.ID, VariantID: chosenVar.ID,
			Name: chosenVar.Name, Color: chosenVar.Color, Layout: chosenVar.Layout,
			Frames: frames, Poses: posesOrdered,
		}
	}

	if chosenVar.SingleImage || trimStr(chosenVar.Layout) == "single-image" || (chosenVar.Cols == 1 && chosenVar.Rows == 1) {
		frames := make(map[string]string, 1)
		if !chosenPack.IsTemplate {
			if u := readPoseDataURL(packDir, chosenVar.ID, "idle_open"); u != "" {
				frames["idle_open"] = u
			}
		}
		if frames["idle_open"] == "" {
			durl, err := encodePNGDataURL(extractNormalizedSheetCell(loadSheet(), maxInt(1, chosenVar.Cols), maxInt(1, chosenVar.Rows), 0, 0, false))
			if err != nil {
				return CatPosesResponse{}, err
			}
			frames["idle_open"] = durl
		}
		return buildReply(frames), nil
	}

	if chosenVar.PoseSchema >= 2 || len(chosenVar.ProvidedPoses) > 0 {
		frames := make(map[string]string, len(chosenVar.ProvidedPoses))
		seen := make(map[string]bool, len(chosenVar.ProvidedPoses))
		var allowed []string
		needFallback := false
		for _, pk := range chosenVar.ProvidedPoses {
			ck := CanonicalPoseKey(pk)
			if ck == "" || seen[ck] {
				continue
			}
			seen[ck], allowed = true, append(allowed, ck)
			if !chosenPack.IsTemplate {
				if u := readPoseDataURL(packDir, chosenVar.ID, ck); u != "" {
					frames[ck] = u
				}
			}
			needFallback = needFallback || frames[ck] == ""
		}
		if needFallback {
			extracted := extractPosesFromSheet(loadSheet(), *chosenVar)
			for _, ck := range allowed {
				if frames[ck] != "" {
					continue
				}
				cell := extracted[ck]
				if cell == nil && ck == "jump_hop" {
					cell = extracted["jump"]
				} else if cell == nil && strings.HasPrefix(ck, "walk_left_") && !chosenVar.Asymmetric {
					if wr := extracted["walk_right_"+strings.TrimPrefix(ck, "walk_left_")]; wr != nil {
						cell = mirrorNRGBACell(wr)
					}
				}
				if cell != nil {
					if durl, err := encodePNGDataURL(cell); err == nil {
						frames[ck] = durl
					}
				}
			}
		}
		return buildReply(frames), nil
	}

	frames := make(map[string]string, 32)
	if !chosenPack.IsTemplate {
		tryRead := func(diskK, dstK string) {
			if _, ok := frames[dstK]; !ok {
				if u := readPoseDataURL(packDir, chosenVar.ID, diskK); u != "" {
					frames[dstK] = u
				}
			}
		}
		for _, spec := range allKnownPoseSpecs {
			tryRead(spec.Key, spec.Key)
		}
		for leg, canon := range LegacyPoseKeyAliases {
			tryRead(leg, canon)
		}
		tryRead("jump_hop", "jump")
	}

	reqSpec := func(sp BatchPoseSpec) bool {
		switch sp.BatchIndex {
		case 1, 2:
			return true
		case 3:
			return !strings.HasPrefix(sp.Key, "walk_right_4") && !strings.HasPrefix(sp.Key, "walk_right_5") &&
				!strings.HasPrefix(sp.Key, "walk_right_6") && !strings.HasPrefix(sp.Key, "walk_right_7") || chosenVar.WalkFrames >= 5
		case 4:
			return chosenVar.YarnFrames >= 2
		case 5:
			return chosenVar.GazeDirs >= 4
		case 6:
			return chosenVar.GazeDirs >= 8
		case 7:
			return chosenVar.Asymmetric && (sp.Slot[0] != "下"[0] || chosenVar.WalkFrames >= 5)
		case 8:
			return chosenVar.DirectionalJump || chosenVar.JumpFrames >= 2
		}
		return false
	}
	needExtract := false
	for _, sp := range allKnownPoseSpecs {
		if reqSpec(sp) {
			if _, ok := frames[sp.Key]; !ok {
				needExtract = true
				break
			}
		}
	}
	if needExtract {
		extracted := extractPosesFromSheet(loadSheet(), *chosenVar)
		for i, sp := range allKnownPoseSpecs {
			if _, exists := frames[sp.Key]; exists {
				continue
			}
			cell := extracted[sp.Key]
			if i < len(AllBatchPoseSpecs) && cell == nil {
				cell = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
			}
			if cell != nil {
				durl, err := encodePNGDataURL(cell)
				if err != nil && i < len(AllBatchPoseSpecs) {
					return CatPosesResponse{}, err
				}
				if err == nil {
					frames[sp.Key] = durl
				}
			}
		}
	}
	return buildReply(frames), nil
}
