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
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxUploadImageSide || cfg.Height > MaxUploadImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > MaxUploadImagePixels {
		return cfg, newWorkshopErr(400, "image_too_large", fmt.Sprintf("图片尺寸过大（%d×%d），单边不超过 %dpx 且总像素不超过 3200 万", cfg.Width, cfg.Height, MaxUploadImageSide))
	}
	return cfg, nil
}

func decodeBase64Payload(raw string) ([]byte, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "", errors.New("缺少图片数据")
	}
	ext := ".png"
	if strings.HasPrefix(s, "data:") {
		idx := strings.Index(s, ",")
		if idx < 0 {
			return nil, "", errors.New("无效的 DataURL 图片数据")
		}
		meta := strings.ToLower(s[:idx])
		switch {
		case strings.Contains(meta, "webp"):
			ext = ".webp"
		case strings.Contains(meta, "jpeg"), strings.Contains(meta, "jpg"), strings.Contains(meta, "jfif"):
			ext = ".jpg"
		case strings.Contains(meta, "gif"):
			ext = ".gif"
		}
		s = s[idx+1:]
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

	bestZeroStart, bestZeroEnd, bestZeroLen := -1, -1, 0
	bestZeroDist := math.MaxFloat64
	runStart := -1
	for i := lo; i <= hi+1; i++ {
		if i <= hi && proj[i] == 0 {
			if runStart < 0 {
				runStart = i
			}
			continue
		}
		if runStart >= 0 {
			runEnd := i - 1
			runLen := runEnd - runStart + 1
			dist := math.Abs(float64(runStart+runEnd)*0.5 - target)
			if runLen > bestZeroLen || (runLen == bestZeroLen && dist < bestZeroDist) {
				bestZeroStart, bestZeroEnd, bestZeroLen, bestZeroDist = runStart, runEnd, runLen, dist
			}
			runStart = -1
		}
	}
	if bestZeroLen > 0 {
		return clampInt((bestZeroStart+bestZeroEnd+1)/2, lo, hi)
	}

	rad := clampInt(total/64, 1, 6)
	bestIdx, bestSum, bestDist := clampInt(int(math.Round(target)), lo, hi), int(^uint(0)>>1), math.MaxFloat64
	for i := lo; i <= hi; i++ {
		sum := 0
		for d := -rad; d <= rad; d++ {
			sum += proj[clampInt(i+d, 0, total-1)]
		}
		dist := math.Abs(float64(i) - target)
		if sum < bestSum || (sum == bestSum && dist < bestDist) {
			bestSum, bestDist, bestIdx = sum, dist, i
		}
	}
	return bestIdx
}

func findProjectionValleySplit(proj []int, total int) int {
	lo := clampInt(int(math.Round(float64(total)*0.32)), 1, maxInt(1, total-2))
	hi := clampInt(int(math.Round(float64(total)*0.68)), lo, maxInt(lo, total-1))
	return findProjectionValleyInRange(proj, total, lo, hi, float64(total)*0.5)
}

func findProjectionGridCuts(proj []int, total, count int) []int {
	if count <= 1 {
		return []int{0, total}
	}
	if count == 2 {
		return []int{0, findProjectionValleySplit(proj, total), total}
	}
	cuts := make([]int, 0, count+1)
	cuts = append(cuts, 0)
	margin := maxInt(2, int(math.Round(float64(total)*0.09)))
	for i := 1; i < count; i++ {
		target := float64(total) * float64(i) / float64(count)
		prev := cuts[len(cuts)-1]
		lo := maxInt(prev+1, int(math.Round(target))-margin)
		hi := minInt(total-1, int(math.Round(target))+margin)
		if hi < lo {
			lo, hi = clampInt(int(math.Round(target)), prev+1, total-1), clampInt(int(math.Round(target)), prev+1, total-1)
		}
		cuts = append(cuts, findProjectionValleyInRange(proj, total, lo, hi, target))
	}
	cuts = append(cuts, total)
	return cuts
}

// measureMainBodyInRect 在单个格子内通过最大连通域找到猫咪主体的水平重心与脚底位置，避免游离小蝴蝶拉偏重心或抬高基线。
func measureMainBodyInRect(work *image.NRGBA, bb image.Rectangle) (catCX float64, catBot int) {
	bw, bh := bb.Dx(), bb.Dy()
	if bw <= 0 || bh <= 0 {
		return float64(bb.Min.X+bb.Max.X) * 0.5, bb.Max.Y
	}
	mask := make([]bool, bw*bh)
	for y := 0; y < bh; y++ {
		row := (bb.Min.Y + y) * work.Stride
		for x := 0; x < bw; x++ {
			if work.Pix[row+(bb.Min.X+x)*4+3] > 24 {
				mask[y*bw+x] = true
			}
		}
	}
	compID := make([]int, bw*bh)
	q := make([]int, 0, 256)
	bestComp, bestCnt, nextComp := 0, 0, 0
	for i, on := range mask {
		if !on || compID[i] != 0 {
			continue
		}
		nextComp++
		compID[i] = nextComp
		q = append(q[:0], i)
		for hd := 0; hd < len(q); hd++ {
			cur := q[hd]
			cx, cy := cur%bw, cur/bw
			if cx > 0 && mask[cur-1] && compID[cur-1] == 0 {
				compID[cur-1] = nextComp
				q = append(q, cur-1)
			}
			if cx+1 < bw && mask[cur+1] && compID[cur+1] == 0 {
				compID[cur+1] = nextComp
				q = append(q, cur+1)
			}
			if cy > 0 && mask[cur-bw] && compID[cur-bw] == 0 {
				compID[cur-bw] = nextComp
				q = append(q, cur-bw)
			}
			if cy+1 < bh && mask[cur+bw] && compID[cur+bw] == 0 {
				compID[cur+bw] = nextComp
				q = append(q, cur+bw)
			}
		}
		if len(q) > bestCnt {
			bestCnt = len(q)
			bestComp = nextComp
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
			if y := i / bw; y > maxY {
				maxY = y
			}
		}
	}
	return sumX / float64(bestCnt), bb.Min.Y + maxY + 1
}

// SliceBatchGrid 支持 2×2 四格与 4×2 八格（16:9 追蝴蝶轻跑）纯色底去底、投影谷底防切耳切分与统一比例对齐。
// 当 preserveLift 为 true（如 4×2 步态序列）时，按行保留腾空帧相对地面的真实抬升高度，并按猫咪主体（剔除小蝴蝶）水平居中。
func SliceBatchGrid(img *image.NRGBA, cols, rows int, preserveLift bool) (cells []*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	if cols < 1 {
		cols = 2
	}
	if rows < 1 {
		rows = 2
	}
	total := cols * rows
	cells = make([]*image.NRGBA, total)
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

	colCuts := findProjectionGridCuts(colProj, w, cols)
	rowCuts := findProjectionGridCuts(rowProj, h, rows)

	type gridCellMeta struct {
		bbox    image.Rectangle
		hasBox  bool
		catCX   float64
		catBot  int
		rawLift int
	}
	metas := make([]gridCellMeta, total)
	maxBW, maxBHWithLift := 1, 1
	for ry := 0; ry < rows; ry++ {
		rowGround := 0
		for cx := 0; cx < cols; cx++ {
			idx := ry*cols + cx
			q := image.Rect(colCuts[cx], rowCuts[ry], colCuts[cx+1], rowCuts[ry+1])
			if bb, ok := findOpaqueBoundsInRect(work, q, 18); ok {
				catCX, catBot := float64(bb.Min.X+bb.Max.X)*0.5, bb.Max.Y
				if preserveLift {
					catCX, catBot = measureMainBodyInRect(work, bb)
				}
				metas[idx] = gridCellMeta{bbox: bb, hasBox: true, catCX: catCX, catBot: catBot}
				if catBot > rowGround {
					rowGround = catBot
				}
			}
		}
		for cx := 0; cx < cols; cx++ {
			idx := ry*cols + cx
			if !metas[idx].hasBox {
				continue
			}
			if preserveLift && rowGround > metas[idx].catBot {
				metas[idx].rawLift = rowGround - metas[idx].catBot
			}
			bb := metas[idx].bbox
			if bb.Dx() > maxBW {
				maxBW = bb.Dx()
			}
			effH := bb.Dy()
			if preserveLift {
				effH += minInt(metas[idx].rawLift, int(math.Round(float64(bb.Dy())*0.28)))
			}
			if effH > maxBHWithLift {
				maxBHWithLift = effH
			}
		}
	}

	safeW, safeH := 172.0, 188.0
	if preserveLift {
		safeW, safeH = 184.0, 186.0
	}
	unifiedScale := math.Min(safeW/float64(maxBW), safeH/float64(maxBHWithLift))
	for i := 0; i < total; i++ {
		m := metas[i]
		if !m.hasBox {
			continue
		}
		bb := m.bbox
		dw := clampInt(int(math.Round(float64(bb.Dx())*unifiedScale)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*unifiedScale)), 1, FootBaselineY)
		dstX, dstY := (StandardCellW-dw)/2, FootBaselineY-dh
		if preserveLift {
			catCXInCrop := (m.catCX - float64(bb.Min.X)) * unifiedScale
			dstX = clampInt(int(math.Round(float64(StandardCellW)*0.5-catCXInCrop)), 2, maxInt(2, StandardCellW-dw-2))
			liftPx := minInt(26, int(math.Round(float64(m.rawLift)*unifiedScale)))
			catBotInCrop := float64(m.catBot-bb.Min.Y) * unifiedScale
			dstY = clampInt(int(math.Round(float64(FootBaselineY-liftPx)-catBotInCrop)), 2, maxInt(2, StandardCellH-dh-2))
		}
		xdraw.CatmullRom.Scale(cells[i], image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
	}
	if metas[0].hasBox {
		domHex = dominantColorHex(cells[0])
	}
	return cells, hadAlpha, stripped, false, domHex
}

// SliceBatch2x2 执行纯色底去底、[32%..68%] 最小投影谷底防切耳十字切分与统一脚底基线对齐，输出 4 张 192×208 透明帧。
func SliceBatch2x2(img *image.NRGBA) (cells [4]*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	list, ha, st, ms, dom := SliceBatchGrid(img, 2, 2, false)
	for i := 0; i < 4 && i < len(list); i++ {
		cells[i] = list[i]
	}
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
	dstX, dstY := (StandardCellW-dw)/2, FootBaselineY-dh
	xdraw.CatmullRom.Scale(dst, image.Rect(dstX, dstY, dstX+dw, dstY+dh), work, bb, xdraw.Over, nil)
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
		work, _, _, _, messy = stripSolidBackgroundCanvas(work)
		if messy {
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
	rad := -deg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rx, ry := float64(x)-px, float64(y)-py
			u, v := rx*cosR-ry*sinR+px, rx*sinR+ry*cosR+py
			iu, iv := int(math.Floor(u)), int(math.Floor(v))
			if iu < 0 || iv < 0 || iu >= w-1 || iv >= h-1 {
				continue
			}
			fu, fv := u-float64(iu), v-float64(iv)
			p00 := iv*stage.Stride + iu*4
			p10, p01, p11 := p00+4, p00+stage.Stride, p00+stage.Stride+4
			w00, w10, w01, w11 := (1-fu)*(1-fv), fu*(1-fv), (1-fu)*fv, fu*fv
			a := w00*float64(stage.Pix[p00+3]) + w10*float64(stage.Pix[p10+3]) + w01*float64(stage.Pix[p01+3]) + w11*float64(stage.Pix[p11+3])
			if a < 1.0 {
				continue
			}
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
	walkFrames      int
	yarnFrames      int
	gazeDirs        int
	jumpFrames      int
	asymmetric      bool
	directionalJump bool
	frontJump       bool
	singleImage     bool
}

func canonicalizePoseMap(in map[string]*image.NRGBA) map[string]*image.NRGBA {
	out := make(map[string]*image.NRGBA, len(in))
	for k, im := range in {
		if im == nil || countCellOpaquePixels(im) == 0 {
			continue
		}
		ck := CanonicalPoseKey(k)
		if k == ck {
			out[ck] = im
		} else if _, exists := out[ck]; !exists {
			out[ck] = im
		}
	}
	return out
}

// resolveProgressivePoses 仅保留用户真实提供的动作帧（外加基础端坐 idle_open 兜底与单侧左走对称镜像），绝不合成伪眨眼、伪歪头、伪小跳或伪熟睡帧。
func resolveProgressivePoses(provided map[string]*image.NRGBA) (map[string]*image.NRGBA, progressiveSheetMeta) {
	canon := canonicalizePoseMap(provided)
	out := make(map[string]*image.NRGBA, len(canon)+8)
	baseIdle := canon["idle_open"]
	if baseIdle == nil {
		for _, spec := range AllBatchPoseSpecs {
			if im := canon[spec.Key]; im != nil {
				baseIdle = im
				break
			}
		}
	}
	if baseIdle == nil {
		for _, spec := range OptionalBatchPoseSpecs {
			if im := canon[spec.Key]; im != nil {
				baseIdle = im
				break
			}
		}
	}
	if baseIdle == nil {
		for _, spec := range ExtendedWalkPoseSpecs {
			if im := canon[spec.Key]; im != nil {
				baseIdle = im
				break
			}
		}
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

	walkRightKeys := [8]string{"walk_right_0", "walk_right_1", "walk_right_2", "walk_right_3", "walk_right_4", "walk_right_5", "walk_right_6", "walk_right_7"}
	walkLeftKeys := [8]string{"walk_left_0", "walk_left_1", "walk_left_2", "walk_left_3", "walk_left_4", "walk_left_5", "walk_left_6", "walk_left_7"}
	var wrProvided, wlProvided []*image.NRGBA
	wrHasExt, wlHasExt := false, false
	for i, k := range walkRightKeys {
		if canon[k] != nil {
			wrProvided = append(wrProvided, canon[k])
			if i >= 4 {
				wrHasExt = true
			}
		}
	}
	for i, k := range walkLeftKeys {
		if canon[k] != nil {
			wlProvided = append(wlProvided, canon[k])
			if i >= 4 {
				wlHasExt = true
			}
		}
	}

	meta := progressiveSheetMeta{frontJump: true, singleImage: isSingleOnly}
	if len(wrProvided) >= 2 {
		targetN := 4
		if len(wrProvided) >= 5 || wrHasExt {
			targetN = 8
		}
		meta.walkFrames = minInt(8, len(wrProvided))
		meta.singleImage = false
		for i := 0; i < targetN; i++ {
			k := walkRightKeys[i]
			if im := canon[k]; im != nil {
				out[k] = cloneNRGBACell(im)
			} else {
				out[k] = cloneNRGBACell(wrProvided[i%len(wrProvided)])
			}
		}
		if len(wlProvided) >= 2 {
			meta.asymmetric = true
			targetLeftN := 4
			if len(wlProvided) >= 5 || wlHasExt {
				targetLeftN = 8
			}
			for i := 0; i < targetLeftN; i++ {
				k := walkLeftKeys[i]
				if im := canon[k]; im != nil {
					out[k] = cloneNRGBACell(im)
				} else {
					out[k] = cloneNRGBACell(wlProvided[i%len(wlProvided)])
				}
			}
		}
	} else if len(wlProvided) >= 2 {
		// P1-2: 单侧仅上传向左走 ≥ 2 帧时，自动完整镜像填充向右走序列，实现对称双向丝滑走
		targetN := 4
		if len(wlProvided) >= 5 || wlHasExt {
			targetN = 8
		}
		meta.walkFrames = minInt(8, len(wlProvided))
		meta.asymmetric = false
		meta.singleImage = false
		for i := 0; i < targetN; i++ {
			if im := canon[walkLeftKeys[i]]; im != nil {
				out[walkRightKeys[i]] = mirrorNRGBACell(im)
			} else {
				out[walkRightKeys[i]] = mirrorNRGBACell(wlProvided[i%len(wlProvided)])
			}
		}
	} else {
		if isSingleOnly {
			meta.walkFrames = 1
		} else {
			meta.walkFrames = 0
		}
		meta.asymmetric = false
	}

	for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			meta.yarnFrames++
			meta.singleImage = false
		}
	}

	for _, k := range [5]string{"jump_rise", "jump_apex", "jump_fall", "jump_land", "jump_hop"} {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			meta.jumpFrames++
			meta.singleImage = false
		}
	}
	if meta.jumpFrames > 4 {
		meta.jumpFrames = 4
	}
	meta.directionalJump = false
	meta.frontJump = meta.jumpFrames < 2

	cardKeys := [4]string{"gaze_up", "gaze_right", "gaze_down", "gaze_left"}
	diagKeys := [4]string{"gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul"}
	cardCnt, diagCnt := 0, 0
	for _, k := range cardKeys {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			cardCnt++
			meta.singleImage = false
		}
	}
	for _, k := range diagKeys {
		if im := canon[k]; im != nil {
			out[k] = cloneNRGBACell(im)
			diagCnt++
			meta.singleImage = false
		}
	}
	if diagCnt > 0 && (cardCnt+diagCnt) >= 2 {
		meta.gazeDirs = 8
	} else if (cardCnt+diagCnt) >= 2 || canon["gaze_right"] != nil || canon["gaze_left"] != nil {
		meta.gazeDirs = 4
	} else {
		meta.gazeDirs = 0
	}
	return out, meta
}

// composeCodex8x11Sheet 对所有未上传动作对应的格子一律平铺原样纯净端坐图 idle_open 兜底（零空白防消失、零人工旋转压扁假变形）。
func composeCodex8x11Sheet(poses map[string]*image.NRGBA, meta progressiveSheetMeta) *image.NRGBA {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	put := func(row, col int, cell *image.NRGBA) {
		if cell == nil || row < 0 || row >= rows || col < 0 || col >= cols {
			return
		}
		dstRect := image.Rect(col*StandardCellW, row*StandardCellH, (col+1)*StandardCellW, (row+1)*StandardCellH)
		xdraw.Draw(sheet, dstRect, cell, cell.Bounds().Min, xdraw.Src)
	}

	idleOpen := poses["idle_open"]
	if idleOpen == nil {
		idleOpen = makeFallbackCatImage()
	}
	// 全表底层安全垫：先以原样纯净 idle_open 铺满 88 格，既杜绝透明空洞，又确保未上传动作与 (0,0) 零差异
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			put(r, c, idleOpen)
		}
	}
	if meta.singleImage {
		return sheet
	}

	idleBlink := poses["idle_blink"]
	wave, jump, hold, tilt := poses["wave"], poses["jump"], poses["hold"], poses["tilt"]
	sleep, read := poses["sleep"], poses["read"]

	// Row 0: 仅在真实上传 idle_blink 时生成眨眼过渡序列
	if idleBlink != nil {
		put(0, 0, idleOpen)
		put(0, 1, poseTransformCell(idleOpen, 0, 0, 1.006, 0.992, 0, 0.96))
		put(0, 2, idleBlink)
		put(0, 3, poseTransformCell(idleBlink, 0, 0, 1.012, 0.984, 0, 0.96))
		put(0, 4, idleBlink)
		put(0, 5, poseTransformCell(idleOpen, 0, 0, 0.995, 1.008, 0, 0.96))
		put(0, 6, idleOpen)
		put(0, 7, poseTransformCell(idleOpen, 0, 0, 1.004, 0.995, 0, 0.96))
	}

	// Row 1 & Row 2: 仅在真实具备 ≥ 2 帧步态时生成行走序列（否则保持纯净 idle_open）
	if meta.walkFrames >= 2 && poses["walk_right_0"] != nil {
		var row1Cells [8]*image.NRGBA
		gaitBounceDY := [8]int{0, -1, 0, -1, 0, -1, 0, -1}
		if meta.walkFrames >= 5 || poses["walk_right_4"] != nil {
			for c := 0; c < 8; c++ {
				cell := poses[fmt.Sprintf("walk_right_%d", c)]
				if cell == nil {
					cell = poses[fmt.Sprintf("walk_right_%d", c%4)]
				}
				if cell == nil {
					cell = poses["walk_right_0"]
				}
				row1Cells[c] = cell
				put(1, c, cell)
			}
		} else {
			wr := [4]*image.NRGBA{poses["walk_right_0"], poses["walk_right_1"], poses["walk_right_2"], poses["walk_right_3"]}
			for c := 0; c < 8; c++ {
				base := wr[c%4]
				if base == nil {
					base = wr[0]
				}
				cell := base
				if gaitBounceDY[c] != 0 {
					cell = poseTransformCell(base, 0, gaitBounceDY[c], 1.0, 1.0, 0, 0.92)
				}
				row1Cells[c] = cell
				put(1, c, cell)
			}
		}

		if meta.asymmetric && poses["walk_left_0"] != nil {
			if poses["walk_left_4"] != nil {
				for c := 0; c < 8; c++ {
					cell := poses[fmt.Sprintf("walk_left_%d", c)]
					if cell == nil {
						cell = poses[fmt.Sprintf("walk_left_%d", c%4)]
					}
					if cell == nil {
						cell = poses["walk_left_0"]
					}
					put(2, c, cell)
				}
			} else {
				wl := [4]*image.NRGBA{poses["walk_left_0"], poses["walk_left_1"], poses["walk_left_2"], poses["walk_left_3"]}
				for c := 0; c < 8; c++ {
					base := wl[c%4]
					if base == nil {
						base = wl[0]
					}
					cell := base
					if gaitBounceDY[c] != 0 {
						cell = poseTransformCell(base, 0, gaitBounceDY[c], 1.0, 1.0, 0, 0.92)
					}
					put(2, c, cell)
				}
			}
		} else {
			for c := 0; c < 8; c++ {
				put(2, c, mirrorNRGBACell(row1Cells[c]))
			}
		}
	}

	// Row 3: 仅在真实上传 wave 时生成 4 拍呼噜/招手序列
	if wave != nil {
		blinkOrWave := wave
		if idleBlink != nil {
			blinkOrWave = idleBlink
		}
		put(3, 0, idleOpen)
		put(3, 1, wave)
		put(3, 2, poseTransformCell(wave, 0, 0, 0.996, 1.006, 0, 0.96))
		put(3, 3, wave)
		put(3, 4, poseTransformCell(wave, 0, 0, 1.004, 0.994, 0, 0.96))
		put(3, 5, blinkOrWave)
		put(3, 6, wave)
		put(3, 7, idleOpen)
	}

	// Row 4: Col 0..4 跳跃（仅放入真实上传的跳跃帧，绝不人工拉伸或压饼），Col 5..7 拎起（仅在真实上传 hold 时生成轻摆）
	if poses["jump_rise"] != nil {
		put(4, 0, poses["jump_rise"])
	} else if jump != nil {
		put(4, 0, jump)
	}
	if poses["jump_hop"] != nil {
		put(4, 1, poses["jump_hop"])
	} else if jump != nil {
		put(4, 1, jump)
	} else if poses["jump_rise"] != nil {
		put(4, 1, poses["jump_rise"])
	}
	if poses["jump_apex"] != nil {
		put(4, 2, poses["jump_apex"])
	} else if jump != nil {
		put(4, 2, jump)
	} else if poses["jump_rise"] != nil {
		put(4, 2, poses["jump_rise"])
	}
	if poses["jump_fall"] != nil {
		put(4, 3, poses["jump_fall"])
	} else if poses["jump_apex"] != nil {
		put(4, 3, poses["jump_apex"])
	} else if jump != nil {
		put(4, 3, jump)
	}
	if poses["jump_land"] != nil {
		put(4, 4, poses["jump_land"])
	}
	if hold != nil {
		put(4, 5, hold)
		put(4, 6, poseTransformCell(hold, -2, 0, 1.0, 1.0, 7.0, 0.18))
		put(4, 7, poseTransformCell(hold, 2, 0, 1.0, 1.0, -7.0, 0.18))
	}

	// Row 5: 仅在真实上传 tilt 时生成歪头序列
	if tilt != nil {
		tiltDeg := [8]float64{0, 0, 3.5, 5.5, 3.0, 0, -3.5, -2.5}
		for c := 0; c < 8; c++ {
			if c == 1 {
				put(5, c, tilt)
			} else {
				put(5, c, poseTransformCell(tilt, 0, 0, 1.0, 1.0, tiltDeg[c], 0.84))
			}
		}
	}

	// Row 6: 仅在真实上传 sleep 时生成熟睡呼吸序列
	if sleep != nil {
		sleepSY := [8]float64{1.0, 1.012, 1.026, 1.032, 1.024, 1.010, 0.994, 0.990}
		sleepSX := [8]float64{1.0, 0.995, 0.988, 0.985, 0.989, 0.996, 1.004, 1.006}
		for c := 0; c < 8; c++ {
			if c == 0 {
				put(6, 0, sleep)
			} else {
				put(6, c, poseTransformCell(sleep, 0, 0, sleepSX[c], sleepSY[c], 0, 0.96))
			}
		}
	}

	// Row 7: 仅在真实上传 ≥ 2 帧毛线时生成玩毛线序列（彻底废除假毛线抖动）
	if meta.yarnFrames >= 2 {
		var avail []*image.NRGBA
		for _, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
			if poses[k] != nil {
				avail = append(avail, poses[k])
			}
		}
		if len(avail) >= 2 {
			var yn [4]*image.NRGBA
			for i, k := range [4]string{"yarn_0", "yarn_1", "yarn_2", "yarn_3"} {
				if poses[k] != nil {
					yn[i] = poses[k]
				} else {
					yn[i] = avail[i%len(avail)]
				}
			}
			yarnMap := [8]int{0, 0, 1, 1, 2, 2, 3, 3}
			for c := 0; c < 8; c++ {
				put(7, c, yn[yarnMap[c]])
			}
		}
	}

	// Row 8: 仅在真实上传 read 时生成专注趴卧序列
	if read != nil {
		readDX := [8]int{-1, 0, 1, 1, 0, -1, -1, 0}
		readSY := [8]float64{0.995, 1.0, 1.006, 1.010, 1.005, 0.998, 0.992, 0.995}
		for c := 0; c < 8; c++ {
			if c == 1 {
				put(8, c, read)
			} else {
				put(8, c, poseTransformCell(read, readDX[c], 0, 1.0, readSY[c], 0, 0.95))
			}
		}
	}

	// Rows 9 & 10: 仅在具备张望能力（≥ 2 向或单侧左右互镜像）时填充对应扇区，缺失方向以纯净 idle_open 兜底
	putSector := func(sec int, cell *image.NRGBA) {
		sec = ((sec % 16) + 16) % 16
		if sec < 8 {
			put(9, sec, cell)
		} else {
			put(10, sec-8, cell)
		}
	}
	firstCell := func(cands ...*image.NRGBA) *image.NRGBA {
		for _, c := range cands {
			if c != nil {
				return c
			}
		}
		return idleOpen
	}

	if meta.gazeDirs >= 8 {
		gUp := firstCell(poses["gaze_up"], idleOpen)
		gRight := poses["gaze_right"]
		gLeft := poses["gaze_left"]
		if gLeft == nil && gRight != nil {
			gLeft = mirrorNRGBACell(gRight)
		}
		if gRight == nil && gLeft != nil {
			gRight = mirrorNRGBACell(gLeft)
		}
		gRight = firstCell(gRight, idleOpen)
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
		if gLeft == nil && gRight != nil {
			gLeft = mirrorNRGBACell(gRight)
		}
		if gRight == nil && gLeft != nil {
			gRight = mirrorNRGBACell(gLeft)
		}
		gRight = firstCell(gRight, idleOpen)
		gLeft = firstCell(gLeft, idleOpen)
		gDown := firstCell(poses["gaze_down"], idleOpen)
		for _, s := range []int{0, 15, 1} {
			putSector(s, gUp)
		}
		for _, s := range []int{2, 3, 4, 5} {
			putSector(s, gRight)
		}
		for _, s := range []int{6, 7, 8, 9} {
			putSector(s, gDown)
		}
		for _, s := range []int{10, 11, 12, 13, 14} {
			putSector(s, gLeft)
		}
	}
	return sheet
}

// BuildProgressive8x11Sheet 将任意提供的动作帧（含单张 idle_open）标准化并合成为统一 codex-v2-8x11 (1536×2288) 精灵表。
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
	for _, spec := range AllBatchPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for _, spec := range OptionalBatchPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for _, spec := range ExtendedWalkPoseSpecs {
		tryLoad(spec.Key, spec.Key)
	}
	for legacyKey, canonKey := range LegacyPoseKeyAliases {
		tryLoad(legacyKey, canonKey)
	}
	tryLoad("jump_hop", "jump_hop")
	return out
}

// CommitBatchesCat 支持渐进式核心格与可选进阶格，严格只把用户真实上传的非空帧落盘至 poses/<varID>/ 并写入 PoseSchema=2 与 ProvidedPoses。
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
	varID := rawVarID
	if !IsValidIdentifier(varID) {
		varID = MakeSafeSlug(varName, "cat")
	}

	mergedPoses := make(map[string]*image.NRGBA, 32)
	if !req.ReplaceAllPoses {
		diskPoses := loadSavedVariantPosesFromDisk(packDir, varID)
		if existingVar != nil && (existingVar.PoseSchema >= 2 || len(existingVar.ProvidedPoses) > 0) {
			allowed := make(map[string]bool, len(existingVar.ProvidedPoses))
			for _, pk := range existingVar.ProvidedPoses {
				allowed[CanonicalPoseKey(pk)] = true
			}
			for k, im := range diskPoses {
				if allowed[k] {
					mergedPoses[k] = im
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
			canonK := CanonicalPoseKey(ck)
			if canonK == "" {
				continue
			}
			delete(mergedPoses, canonK)
			if canonK == "jump" {
				delete(mergedPoses, "jump_hop")
			}
		}
	}

	frameInputs := make(map[string]string, 24)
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

	hasIncomingJump := false
	hasIncomingJumpHop := false
	for k, rawB64 := range frameInputs {
		key := CanonicalPoseKey(k)
		if !IsKnownPoseKey(key) || strings.TrimSpace(rawB64) == "" {
			continue
		}
		im, err := decodeNRGBAFromBase64(rawB64)
		if err != nil {
			if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
				return PetPack{}, PetVariant{}, wsErr
			}
			return PetPack{}, PetVariant{}, newWorkshopErr(400, "invalid_image", fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
		}
		norm, err := normalizePoseCell192x208(im)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		// P0-2: 严格以 countCellOpaquePixels >= 20 判定有效非空帧（全透明图视为未上传）
		if countCellOpaquePixels(norm) < 20 {
			delete(mergedPoses, key)
			continue
		}
		mergedPoses[key] = norm
		if key == "jump" {
			hasIncomingJump = true
		} else if key == "jump_hop" {
			hasIncomingJumpHop = true
		}
	}
	// P1-4: 收到新 jump 且未显式携带 jump_hop 时，清除内存与磁盘遗留的 jump_hop
	if hasIncomingJump && !hasIncomingJumpHop {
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

	// 始终走 NormalizeAcrossPoses 对齐至统一的 CanonicalIdleCoreH 端坐高度基准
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

	// P0-2: poses/<varID>/<key>.png 仅落盘用户真实上传帧（mergedPoses），绝不写入自动兜底假图！
	for _, key := range providedKeys {
		cell := mergedPoses[key]
		poseDst, ok := ResolveSafeChild(packDir, path.Join("poses", varID, key+".png"))
		if !ok {
			return PetPack{}, PetVariant{}, errors.New("动作帧备份路径无效")
		}
		pngBytes, err := encodePNGBytes(cell)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if err := atomicWriteFile(poseDst, pngBytes); err != nil {
			return PetPack{}, PetVariant{}, err
		}
	}

	// P0-3 & P1-4: 清理磁盘 poses/<varID>/ 中已移除或遗留的旧帧文件
	if posesDir, ok := ResolveSafeChild(packDir, path.Join("poses", varID)); ok {
		if req.ReplaceAllPoses {
			keepFile := make(map[string]bool, len(providedKeys))
			for _, k := range providedKeys {
				keepFile[k+".png"] = true
			}
			if ents, err := os.ReadDir(posesDir); err == nil {
				for _, ent := range ents {
					if ent.IsDir() {
						continue
					}
					name := ent.Name()
					if strings.HasSuffix(strings.ToLower(name), ".png") && !keepFile[name] {
						_ = os.Remove(filepath.Join(posesDir, name))
					}
				}
			}
		} else {
			removePoseKey := func(canonK string) {
				if canonK == "" {
					return
				}
				if _, stillPresent := mergedPoses[canonK]; stillPresent {
					return
				}
				_ = os.Remove(filepath.Join(posesDir, canonK+".png"))
				for legacyK, mapped := range LegacyPoseKeyAliases {
					if mapped == canonK {
						_ = os.Remove(filepath.Join(posesDir, legacyK+".png"))
					}
				}
			}
			for _, ck := range req.ClearedKeys {
				canonK := CanonicalPoseKey(ck)
				removePoseKey(canonK)
				if canonK == "jump" {
					removePoseKey("jump_hop")
				}
			}
			if hasIncomingJump && !hasIncomingJumpHop {
				removePoseKey("jump_hop")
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
	if existingVar != nil && existingVar.Asset != "" && existingVar.Asset != assetRel {
		if oldPath, ok := ResolveSafeChild(packDir, existingVar.Asset); ok && oldPath != assetDst {
			_ = os.Remove(oldPath)
		}
	}

	var thumbRel string
	if tb, terr := generateSquareThumbPNG(sheetBytes, 8, 11); terr == nil {
		thumbRel = "thumbs/" + varID + ".png"
		if td, ok := ResolveSafeChild(packDir, thumbRel); ok {
			_ = atomicWriteFile(td, tb)
		}
	}

	colHex := strings.TrimSpace(req.Color)
	if colHex == "" && existingVar != nil {
		colHex = existingVar.Color
	}
	colHex = firstNonEmpty(colHex, dominantColorHex(resolved["idle_open"]))

	newVar := PetVariant{
		ID: varID, Name: varName, Color: colHex, Thumb: thumbRel, Asset: assetRel,
		Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: 8, Rows: 11, Asymmetric: meta.asymmetric,
		WalkFrames: meta.walkFrames, YarnFrames: meta.yarnFrames, GazeDirs: meta.gazeDirs, JumpFrames: meta.jumpFrames,
		DirectionalJump: meta.directionalJump, FrontJump: meta.frontJump,
		SingleImage:   false,
		PoseSchema:    2,
		ProvidedPoses: providedKeys,
	}

	var pack PetPack
	if hasExistingPack {
		pack = existingPack
		replaced := false
		for i := range pack.Variants {
			if pack.Variants[i].ID == varID {
				pack.Variants[i], replaced = newVar, true
				break
			}
		}
		if !replaced {
			pack.Variants = append(pack.Variants, newVar)
		}
		if pTitle := strings.TrimSpace(req.PackName); pTitle != "" && (rawPackID == "" || rawPackID == "__new__") {
			pack.Name, pack.SlotLabel = pTitle, pTitle
		}
		pack.DefaultVariant = firstNonEmpty(pack.DefaultVariant, varID)
	} else {
		pTitle := firstNonEmpty(req.PackName, "我的猫咪")
		pack = PetPack{ID: packID, Name: pTitle, SlotLabel: pTitle, Type: "sprite", DefaultVariant: varID, Variants: []PetVariant{newVar}}
	}
	if err := atomicWriteJSON(pjson, pack.StrippedForDisk()); err != nil {
		return PetPack{}, PetVariant{}, err
	}
	ps.reloadPacksUnlocked()
	enriched := pack.EnrichedForAPI()
	outVar := newVar
	for _, v := range enriched.Variants {
		if v.ID == varID {
			outVar = v
			break
		}
	}
	return enriched, outVar, nil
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
		dw := clampInt(int(math.Round(float64(bb.Dx())*sc)), 1, StandardCellW)
		dh := clampInt(int(math.Round(float64(bb.Dy())*sc)), 1, FootBaselineY)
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
	layout := strings.TrimSpace(v.Layout)
	cols, rows := maxInt(1, v.Cols), maxInt(1, v.Rows)
	if layout == "single-image" || (cols == 1 && rows == 1) {
		base := extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)
		sheet = BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": base})
		cols, rows = 8, 11
		v.Layout, v.WalkFrames, v.FrontJump = "codex-v2-8x11", 1, true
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
		if flip {
			return mirrorNRGBACell(idle)
		}
		return cloneNRGBACell(idle)
	}

	out["idle_open"] = idle
	out["idle_blink"] = pick([][2]int{{0, 2}, {0, 1}, {0, 0}}, false)
	out["read"] = pick([][2]int{{8, 1}, {8, 0}}, false)
	out["sleep"] = pick([][2]int{{6, 0}, {6, 1}}, false)
	out["wave"] = pick([][2]int{{3, 1}, {3, 3}, {3, 6}, {3, 0}}, false)
	if v.DirectionalJump || v.FrontJump || v.JumpFrames >= 2 {
		out["jump"] = pick([][2]int{{4, 1}, {4, 2}, {4, 0}}, false)
	} else {
		out["jump"] = pick([][2]int{{4, 1}, {4, 2}, {4, 3}, {4, 0}}, false)
	}
	out["hold"] = pick([][2]int{{4, 5}, {4, 6}, {4, 2}}, false)
	out["tilt"] = pick([][2]int{{5, 1}, {5, 0}}, false)

	legacyFull8x11 := (v.Layout == "codex-v2-8x11" || v.Layout == "") && v.WalkFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 && v.JumpFrames == 0 && rows >= 11
	walkExtractN := 4
	if (v.WalkFrames >= 5 || legacyFull8x11) && cols >= 8 {
		walkExtractN = 8
	}
	for i := 0; i < walkExtractN; i++ {
		out[fmt.Sprintf("walk_right_%d", i)] = pick([][2]int{{1, i}, {1, 0}}, false)
	}
	if v.Asymmetric && (v.WalkFrames >= 2 || legacyFull8x11) && rows >= 3 {
		for i := 0; i < walkExtractN; i++ {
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
	if (v.DirectionalJump || v.JumpFrames >= 2) && rows >= 5 {
		out["jump_rise"] = pick([][2]int{{4, 0}}, false)
		out["jump_apex"] = pick([][2]int{{4, 2}}, false)
		out["jump_fall"] = pick([][2]int{{4, 3}}, false)
		out["jump_land"] = pick([][2]int{{4, 4}}, false)
	}
	return out
}

// ReadCatPoses 读取任意猫咪的动作帧：对新版 Schema-2 猫仅返回真实上传帧（未上传槽位留空）；对单图猫仅返回 idle_open；对历史老猫包与大黑完整提取核心与扩展帧且绝不导出冗余 jump_hop。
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
			for _, v := range packs[i].Variants {
				if v.ID == reqVarID {
					chosenPack = &packs[i]
					break
				}
			}
			if chosenPack != nil {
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

	loadVariantSheet := func() *image.NRGBA {
		var rawAsset []byte
		if chosenPack.IsTemplate {
			rawAsset, _ = ps.ReadTemplateBytes(chosenPack.ID, chosenVar.Asset)
		} else if p, ok := ResolveSafeChild(filepath.Join(ps.PacksDir, chosenPack.ID), chosenVar.Asset); ok {
			rawAsset, _ = os.ReadFile(p)
		}
		var sheet *image.NRGBA
		if len(rawAsset) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(rawAsset)); err == nil {
				sheet = toNRGBA(im)
			}
		}
		if sheet == nil {
			sheet = makeFallbackCatImage()
		}
		return sheet
	}

	// ① 单图速成猫：仅回显真实上传的 idle_open，不回填其余伪造槽位
	if chosenVar.SingleImage || strings.TrimSpace(chosenVar.Layout) == "single-image" || (chosenVar.Cols == 1 && chosenVar.Rows == 1) {
		frames := make(map[string]string, 1)
		if !chosenPack.IsTemplate {
			packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
			if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", chosenVar.ID, "idle_open.png")); ok {
				if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
					frames["idle_open"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
				}
			}
		}
		if frames["idle_open"] == "" {
			sheet := loadVariantSheet()
			cols, rows := maxInt(1, chosenVar.Cols), maxInt(1, chosenVar.Rows)
			idleCell := extractNormalizedSheetCell(sheet, cols, rows, 0, 0, false)
			durl, err := encodePNGDataURL(idleCell)
			if err != nil {
				return CatPosesResponse{}, err
			}
			frames["idle_open"] = durl
		}
		posesOrdered := make([]string, len(AllBatchPoseSpecs))
		posesOrdered[0] = frames["idle_open"]
		return CatPosesResponse{
			OK: true, PackID: chosenPack.ID, VariantID: chosenVar.ID,
			Name: chosenVar.Name, Color: chosenVar.Color, Layout: chosenVar.Layout,
			Frames: frames, Poses: posesOrdered,
		}, nil
	}

	// ② 新版 Schema-2 工坊猫（PoseSchema >= 2 || len(ProvidedPoses) > 0）：仅返回真实已上传帧，未上传槽位严格留空
	if chosenVar.PoseSchema >= 2 || len(chosenVar.ProvidedPoses) > 0 {
		allowedKeys := make([]string, 0, len(chosenVar.ProvidedPoses))
		seenAllowed := make(map[string]bool, len(chosenVar.ProvidedPoses))
		for _, pk := range chosenVar.ProvidedPoses {
			ck := CanonicalPoseKey(pk)
			if ck != "" && !seenAllowed[ck] {
				seenAllowed[ck] = true
				allowedKeys = append(allowedKeys, ck)
			}
		}
		frames := make(map[string]string, len(allowedKeys))
		if !chosenPack.IsTemplate {
			packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
			for _, ck := range allowedKeys {
				if pPath, ok := ResolveSafeChild(packDir, path.Join("poses", chosenVar.ID, ck+".png")); ok {
					if raw, err := os.ReadFile(pPath); err == nil && len(raw) > 0 {
						frames[ck] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
					}
				}
			}
		}
		needFallbackExtract := false
		for _, ck := range allowedKeys {
			if frames[ck] == "" {
				needFallbackExtract = true
				break
			}
		}
		if needFallbackExtract {
			sheet := loadVariantSheet()
			extracted := extractPosesFromSheet(sheet, *chosenVar)
			for _, ck := range allowedKeys {
				if frames[ck] != "" {
					continue
				}
				cell := extracted[ck]
				if cell == nil && ck == "jump_hop" {
					cell = extracted["jump"]
				}
				if cell == nil && strings.HasPrefix(ck, "walk_left_") && !chosenVar.Asymmetric {
					idxSuffix := strings.TrimPrefix(ck, "walk_left_")
					if wr := extracted["walk_right_"+idxSuffix]; wr != nil {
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
		posesOrdered := make([]string, len(AllBatchPoseSpecs))
		for i, spec := range AllBatchPoseSpecs {
			posesOrdered[i] = frames[spec.Key]
		}
		return CatPosesResponse{
			OK: true, PackID: chosenPack.ID, VariantID: chosenVar.ID,
			Name: chosenVar.Name, Color: chosenVar.Color, Layout: chosenVar.Layout,
			Frames: frames, Poses: posesOrdered,
		}, nil
	}

	// ③ 历史 8×11 老猫包 & 内置大黑：兼容旧键并补全全部扩展帧 needExtract 检查，绝不导出幽灵 jump_hop
	frames := make(map[string]string, 32)
	if !chosenPack.IsTemplate {
		packDir := filepath.Join(ps.PacksDir, chosenPack.ID)
		tryReadFile := func(diskKey, dstKey string) {
			if _, exists := frames[dstKey]; exists {
				return
			}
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
		for _, spec := range ExtendedWalkPoseSpecs {
			tryReadFile(spec.Key, spec.Key)
		}
		for legacyKey, canonKey := range LegacyPoseKeyAliases {
			tryReadFile(legacyKey, canonKey)
		}
		if _, hasJump := frames["jump"]; !hasJump {
			tryReadFile("jump_hop", "jump")
		}
	}

	hasAllKeys := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := frames[k]; !ok {
				return false
			}
		}
		return true
	}

	needExtract := false
	for _, spec := range AllBatchPoseSpecs {
		if _, ok := frames[spec.Key]; !ok {
			needExtract = true
			break
		}
	}
	if !needExtract && chosenVar.WalkFrames >= 5 {
		if !hasAllKeys("walk_right_4", "walk_right_5", "walk_right_6", "walk_right_7") {
			needExtract = true
		}
	}
	if !needExtract && chosenVar.Asymmetric {
		if !hasAllKeys("walk_left_0", "walk_left_1", "walk_left_2", "walk_left_3") {
			needExtract = true
		} else if chosenVar.WalkFrames >= 5 && !hasAllKeys("walk_left_4", "walk_left_5", "walk_left_6", "walk_left_7") {
			needExtract = true
		}
	}
	if !needExtract && chosenVar.YarnFrames >= 2 {
		if !hasAllKeys("yarn_0", "yarn_1", "yarn_2", "yarn_3") {
			needExtract = true
		}
	}
	if !needExtract && chosenVar.GazeDirs >= 4 {
		if !hasAllKeys("gaze_up", "gaze_right", "gaze_down", "gaze_left") {
			needExtract = true
		} else if chosenVar.GazeDirs >= 8 && !hasAllKeys("gaze_ur", "gaze_dr", "gaze_dl", "gaze_ul") {
			needExtract = true
		}
	}
	if !needExtract && (chosenVar.DirectionalJump || chosenVar.JumpFrames >= 2) {
		if !hasAllKeys("jump_rise", "jump_apex", "jump_fall", "jump_land") {
			needExtract = true
		}
	}

	if needExtract {
		sheet := loadVariantSheet()
		extracted := extractPosesFromSheet(sheet, *chosenVar)
		for _, spec := range AllBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists {
				continue
			}
			cell := extracted[spec.Key]
			if cell == nil {
				cell = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
			}
			durl, err := encodePNGDataURL(cell)
			if err != nil {
				return CatPosesResponse{}, err
			}
			frames[spec.Key] = durl
		}
		for _, spec := range OptionalBatchPoseSpecs {
			if _, exists := frames[spec.Key]; exists {
				continue
			}
			if cell := extracted[spec.Key]; cell != nil {
				if durl, err := encodePNGDataURL(cell); err == nil {
					frames[spec.Key] = durl
				}
			}
		}
		for _, spec := range ExtendedWalkPoseSpecs {
			if _, exists := frames[spec.Key]; exists {
				continue
			}
			if cell := extracted[spec.Key]; cell != nil {
				if durl, err := encodePNGDataURL(cell); err == nil {
					frames[spec.Key] = durl
				}
			}
		}
	}

	posesOrdered := make([]string, len(AllBatchPoseSpecs))
	for i, spec := range AllBatchPoseSpecs {
		posesOrdered[i] = frames[spec.Key]
	}
	return CatPosesResponse{
		OK: true, PackID: chosenPack.ID, VariantID: chosenVar.ID,
		Name: chosenVar.Name, Color: chosenVar.Color, Layout: chosenVar.Layout,
		Frames: frames, Poses: posesOrdered,
	}, nil
}
