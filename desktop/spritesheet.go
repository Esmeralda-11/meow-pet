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
	"slices"
	"sort"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var wsStripper = strings.NewReplacer("\r", "", "\n", "", " ", "", "\t", "")

func validateImageDimensionsFromBytes(b []byte) (image.Config, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return image.Config{}, fmt.Errorf("无法解析图片: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 32_000_000 {
		return cfg, newWorkshopErr(400, "image_too_large", fmt.Sprintf("图片尺寸过大（%d×%d），单边不超过 8192px 且总像素不超过 3200 万", cfg.Width, cfg.Height))
	}
	return cfg, nil
}

func decodeBase64Payload(raw string) ([]byte, string, error) {
	s, ext := trimStr(raw), ".png"
	if s == "" {
		return nil, "", errors.New("缺少图片数据")
	}
	if strings.HasPrefix(s, "data:") {
		meta, rest, ok := strings.Cut(s, ",")
		if !ok {
			return nil, "", errors.New("无效的 DataURL 图片数据")
		}
		low := strings.ToLower(meta)
		for _, pr := range [][2]string{{"webp", ".webp"}, {"jpeg", ".jpg"}, {"jpg", ".jpg"}, {"jfif", ".jpg"}, {"gif", ".gif"}} {
			if strings.Contains(low, pr[0]) {
				ext = pr[1]
				break
			}
		}
		s = rest
	}
	s = wsStripper.Replace(s)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		if b, err = base64.RawStdEncoding.DecodeString(s); err != nil {
			return nil, "", fmt.Errorf("图片 Base64 解码失败: %w", err)
		}
	}
	switch {
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		ext = ".webp"
	case len(b) >= 4 && string(b[:4]) == "\x89PNG":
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
		var wsErr *WorkshopHTTPStatusError
		if errors.As(err, &wsErr) {
			return nil, wsErr
		}
		return nil, newWorkshopErr(400, "invalid_image", fmt.Sprintf("动作槽位 %s 图片无效: %v", key, err))
	}
	return normalizePoseCell192x208(im)
}

func encodePNGBytes(im image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, im)
	return buf.Bytes(), err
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
		return max(1, total/2)
	}
	lo = clampInt(lo, 1, total-2)
	hi = clampInt(hi, lo, total-1)
	zS, zE, zL, rS, zD := -1, -1, 0, -1, math.MaxFloat64
	for i := lo; i <= hi+1; i++ {
		if i <= hi && proj[i] == 0 {
			if rS < 0 {
				rS = i
			}
		} else if rS >= 0 {
			rE := i - 1
			rL, d := rE-rS+1, math.Abs(float64(rS+rE)*0.5-target)
			if rL > zL || (rL == zL && d < zD) {
				zS, zE, zL, zD = rS, rE, rL, d
			}
			rS = -1
		}
	}
	if zL > 0 {
		return clampInt((zS+zE+1)/2, lo, hi)
	}
	rad, bestI, bestS, bestD := clampInt(total/64, 1, 6), clampInt(int(math.Round(target)), lo, hi), int(^uint(0)>>1), math.MaxFloat64
	for i := lo; i <= hi; i++ {
		s := 0
		for d := -rad; d <= rad; d++ {
			s += proj[clampInt(i+d, 0, total-1)]
		}
		if d := math.Abs(float64(i) - target); s < bestS || (s == bestS && d < bestD) {
			bestS, bestD, bestI = s, d, i
		}
	}
	return bestI
}

func findProjectionGridCuts(proj []int, total, count int) []int {
	if count <= 1 {
		return []int{0, total}
	}
	if count == 2 {
		lo := clampInt(int(math.Round(float64(total)*0.32)), 1, max(1, total-2))
		hi := clampInt(int(math.Round(float64(total)*0.68)), lo, max(lo, total-1))
		return []int{0, findProjectionValleyInRange(proj, total, lo, hi, float64(total)*0.5), total}
	}
	cuts, margin := []int{0}, max(2, int(math.Round(float64(total)*0.09)))
	for i := 1; i < count; i++ {
		t, prev := float64(total)*float64(i)/float64(count), cuts[len(cuts)-1]
		lo, hi := max(prev+1, int(math.Round(t))-margin), min(total-1, int(math.Round(t))+margin)
		if hi < lo {
			v := clampInt(int(math.Round(t)), prev+1, total-1)
			lo, hi = v, v
		}
		cuts = append(cuts, findProjectionValleyInRange(proj, total, lo, hi, t))
	}
	return append(cuts, total)
}

func measureMainBody(work *image.NRGBA, bb image.Rectangle) (float64, int) {
	bw, bh := bb.Dx(), bb.Dy()
	if bw <= 0 || bh <= 0 {
		return float64(bb.Min.X+bb.Max.X) * 0.5, bb.Max.Y
	}
	n := bw * bh
	mask, seen, q := make([]bool, n), make([]bool, n), make([]int, 0, 256)
	for y := 0; y < bh; y++ {
		off := (bb.Min.Y + y) * work.Stride
		for x := 0; x < bw; x++ {
			mask[y*bw+x] = work.Pix[off+(bb.Min.X+x)*4+3] > 24
		}
	}
	var best []int
	for i, on := range mask {
		if !on || seen[i] {
			continue
		}
		seen[i], q = true, append(q[:0], i)
		for hd := 0; hd < len(q); hd++ {
			cur := q[hd]
			cx, cy := cur%bw, cur/bw
			for _, nb := range [4]int{cur - 1, cur + 1, cur - bw, cur + bw} {
				if (nb == cur-1 && cx == 0) || (nb == cur+1 && cx+1 == bw) || (nb == cur-bw && cy == 0) || (nb == cur+bw && cy+1 == bh) {
					continue
				}
				if nb >= 0 && nb < n && mask[nb] && !seen[nb] {
					seen[nb], q = true, append(q, nb)
				}
			}
		}
		if len(q) > len(best) {
			best = slices.Clone(q)
		}
	}
	if len(best) == 0 {
		return float64(bb.Min.X+bb.Max.X) * 0.5, bb.Max.Y
	}
	var sx float64
	my := 0
	for _, idx := range best {
		sx += float64(bb.Min.X+idx%bw) + 0.5
		my = max(my, idx/bw)
	}
	return sx / float64(len(best)), bb.Min.Y + my + 1
}

func SliceBatchGrid(img *image.NRGBA, cols, rows int, preserveLift bool) ([]*image.NRGBA, bool, bool, bool, string) {
	if cols < 1 {
		cols = 2
	}
	if rows < 1 {
		rows = 2
	}
	cells := make([]*image.NRGBA, cols*rows)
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
	colP, rowP := make([]int, w), make([]int, h)
	for y := 0; y < h; y++ {
		off := y * work.Stride
		for x := 0; x < w; x++ {
			if a := work.Pix[off+x*4+3]; a > 18 {
				colP[x], rowP[y] = colP[x]+int(a), rowP[y]+int(a)
			}
		}
	}
	colC, rowC := findProjectionGridCuts(colP, w, cols), findProjectionGridCuts(rowP, h, rows)

	type meta struct {
		bb        image.Rectangle
		ok        bool
		cx        float64
		bot, lift int
	}
	ms, maxW, maxH := make([]meta, cols*rows), 1, 1
	for ry := 0; ry < rows; ry++ {
		gnd := 0
		for cx := 0; cx < cols; cx++ {
			if bb, ok := findOpaqueBoundsInRect(work, image.Rect(colC[cx], rowC[ry], colC[cx+1], rowC[ry+1]), 18); ok {
				mcx, mbot := float64(bb.Min.X+bb.Max.X)*0.5, bb.Max.Y
				if preserveLift {
					mcx, mbot = measureMainBody(work, bb)
				}
				ms[ry*cols+cx], gnd = meta{bb: bb, ok: true, cx: mcx, bot: mbot}, max(gnd, mbot)
			}
		}
		for cx := 0; cx < cols; cx++ {
			if m := &ms[ry*cols+cx]; m.ok {
				eh := m.bb.Dy()
				if preserveLift {
					m.lift = max(0, gnd-m.bot)
					eh += min(m.lift, int(math.Round(float64(eh)*0.28)))
				}
				maxW, maxH = max(maxW, m.bb.Dx()), max(maxH, eh)
			}
		}
	}

	sw, sh := 172.0, 188.0
	if preserveLift {
		sw, sh = 184.0, 186.0
	}
	sc := math.Min(sw/float64(maxW), sh/float64(maxH))
	for i, m := range ms {
		if !m.ok {
			continue
		}
		dw, dh := clampInt(int(math.Round(float64(m.bb.Dx())*sc)), 1, StandardCellW), clampInt(int(math.Round(float64(m.bb.Dy())*sc)), 1, FootBaselineY)
		dx, dy := (StandardCellW-dw)/2, FootBaselineY-dh
		if preserveLift {
			dx = clampInt(int(math.Round(float64(StandardCellW)*0.5-(m.cx-float64(m.bb.Min.X))*sc)), 2, max(2, StandardCellW-dw-2))
			dy = clampInt(int(math.Round(float64(FootBaselineY-min(26, int(math.Round(float64(m.lift)*sc))))-float64(m.bot-m.bb.Min.Y)*sc)), 2, max(2, StandardCellH-dh-2))
		}
		xdraw.CatmullRom.Scale(cells[i], image.Rect(dx, dy, dx+dw, dy+dh), work, m.bb, xdraw.Over, nil)
	}
	if ms[0].ok {
		domHex = dominantColorHex(cells[0])
	}
	return cells, hadAlpha, stripped, false, domHex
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
	fit := 1.0
	if work.Bounds().Dx() != StandardCellW || work.Bounds().Dy() != StandardCellH || bb.Dx() > 184 || bb.Dy() > 200 {
		fit = math.Min(172.0/float64(bb.Dx()), 188.0/float64(bb.Dy()))
	}
	dw, dh := clampInt(int(math.Round(float64(bb.Dx())*fit)), 1, StandardCellW), clampInt(int(math.Round(float64(bb.Dy())*fit)), 1, FootBaselineY)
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

func frameAnchorFromMetrics(m cellFootMetrics, cellH int) FrameAnchor {
	topY, botY := 0.14, 0.94
	if m.firstLy >= 0 && cellH > 0 {
		topY = roundAnchor4(float64(m.firstLy) / float64(cellH))
	}
	if m.maxLocY >= 0 && cellH > 0 {
		botY = roundAnchor4(float64(m.maxLocY+1) / float64(cellH))
	}
	fy, fl, fr := defaultFootAnchor.FootY, defaultFootAnchor.FootL, defaultFootAnchor.FootR
	if m.hasFoot {
		fy, fl, fr = roundAnchor4(m.footY), roundAnchor4(m.footL), roundAnchor4(m.footR)
	}
	return FrameAnchor{TopY: topY, BottomY: botY, FootY: fy, FootL: fl, FootR: fr}
}

func orderedSparsePoseKeys(keys []string) []string {
	hasIdle, rest := false, make([]string, 0, len(keys))
	for _, k := range keys {
		if k == "idle_open" {
			hasIdle = true
		} else if k != "" {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	if hasIdle {
		return append([]string{"idle_open"}, rest...)
	}
	return rest
}

func composeSparseV3Sheet(poses map[string]*image.NRGBA) (sheet *image.NRGBA, cols, rows int, frameIndex map[string]int, frameAnchors map[string]FrameAnchor) {
	canon := make(map[string]*image.NRGBA, max(1, len(poses)))
	for k, im := range poses {
		ck := CanonicalPoseKey(k)
		if ck == "" || im == nil || (canon[ck] != nil && k != ck) {
			continue
		}
		cell, err := normalizePoseCell192x208(im)
		if err != nil || cell == nil {
			cell = fitOpaqueToStandardCell(toNRGBA(im))
		}
		if countCellOpaquePixels(cell) > 0 {
			canon[ck] = cell
		}
	}
	if len(canon) == 0 {
		canon["idle_open"] = makeFallbackCatImage()
	}
	raw := make([]string, 0, len(canon))
	for k := range canon {
		raw = append(raw, k)
	}
	ord := orderedSparsePoseKeys(raw)
	cols = min(len(ord), 8)
	rows = (len(ord) + cols - 1) / cols
	sheet = image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	frameIndex, frameAnchors = make(map[string]int, len(ord)), make(map[string]FrameAnchor, len(ord))

	var sc cellFootScratch
	for slot, key := range ord {
		cell := canon[key]
		x0, y0 := (slot%cols)*StandardCellW, (slot/cols)*StandardCellH
		xdraw.Draw(sheet, image.Rect(x0, y0, x0+StandardCellW, y0+StandardCellH), cell, cell.Bounds().Min, xdraw.Src)
		frameIndex[key] = slot
		frameAnchors[key] = frameAnchorFromMetrics(measureCellFootMetrics(cell, 0, 0, StandardCellW, StandardCellH, StandardCellH, &sc), StandardCellH)
	}
	return sheet, cols, rows, frameIndex, frameAnchors
}

func summarizeSparsePosesMeta(set map[string]bool) (walkF, yarnF, gazeD, jumpF int, asym, frontJump, singleImg bool) {
	singleImg = len(set) == 1 && set["idle_open"]
	wr, wl := countProvidedIndexed(set, "walk_right", 8), countProvidedIndexed(set, "walk_left", 8)
	if wr >= 2 || wl >= 2 {
		walkF, asym = max(wr, wl), wr >= 2 && wl >= 2
	} else if singleImg {
		walkF = 1
	}
	yarnF = countProvidedIndexed(set, "yarn", 4)
	jumpF = min(4, countProvidedKeys(set, "jump_rise", "jump_apex", "jump_fall", "jump_land", "jump_hop"))
	frontJump = jumpF < 2
	card, diag := countProvidedKeys(set, allGazePoseKeys[:4]...), countProvidedKeys(set, allGazePoseKeys[4:]...)
	if diag > 0 && card+diag >= 2 {
		gazeD = 8
	} else if card+diag >= 2 || set["gaze_right"] || set["gaze_left"] {
		gazeD = 4
	}
	return
}

func scanAllDiskPoseFiles(fn func(diskKey, canonKey string)) {
	for _, sp := range allKnownPoseSpecs {
		fn(sp.Key, sp.Key)
	}
	for leg, canon := range legacyPoseAliases {
		fn(leg, canon)
	}
}

func (ps *PackStore) CommitBatchesCat(req CommitBatchesRequest) (PetPack, PetVariant, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	rawPID, rawVID := trimStr(req.PackID), trimStr(req.VariantID)
	pid, _ := resolvePackAndVarSlug(rawPID, req.PackName, "my-cats", "", "")
	dir := filepath.Join(ps.PacksDir, pid)
	exPack, hasEx := readPackJSON(filepath.Join(dir, "pack.json"))
	var exVar *PetVariant
	if hasEx && IsValidIdentifier(rawVID) {
		if i := slices.IndexFunc(exPack.Variants, func(v PetVariant) bool { return v.ID == rawVID }); i >= 0 {
			cp := exPack.Variants[i].Clone()
			exVar = &cp
		}
	}
	vName := firstNonEmpty(req.VariantName, req.Name)
	if vName == "" && exVar != nil {
		vName = exVar.Name
	}
	vName = firstNonEmpty(vName, "新猫咪")
	_, vid := resolvePackAndVarSlug(pid, req.PackName, "my-cats", rawVID, vName)

	merged := make(map[string]*image.NRGBA, 32)
	if !req.ReplaceAllPoses {
		disk := make(map[string]*image.NRGBA, 32)
		loadDisk := func(dk, dst string) {
			if disk[dst] == nil {
				if raw, ok := readSafeChildBytes(dir, path.Join("poses", vid, dk+".png")); ok {
					if im, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
						if norm, nerr := normalizePoseCell192x208(toNRGBA(im)); nerr == nil && countCellOpaquePixels(norm) >= 20 {
							disk[dst] = norm
						}
					}
				}
			}
		}
		scanAllDiskPoseFiles(loadDisk)
		loadDisk("jump_hop", "jump_hop")
		if len(disk) == 0 && exVar != nil {
			if raw, ok := readSafeChildBytes(dir, exVar.Asset); ok {
				if im, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
					disk = extractPosesFromSheet(toNRGBA(im), *exVar)
				}
			}
		}
		if exVar != nil && (exVar.PoseSchema >= 2 || len(exVar.ProvidedPoses) > 0) {
			for _, pk := range exVar.ProvidedPoses {
				if ck := CanonicalPoseKey(pk); disk[ck] != nil {
					merged[ck] = disk[ck]
				}
			}
		} else if exVar != nil && exVar.SingleImage {
			if disk["idle_open"] != nil {
				merged["idle_open"] = disk["idle_open"]
			}
		} else {
			merged = disk
		}
		for _, ck := range req.ClearedKeys {
			if k := CanonicalPoseKey(ck); k != "" {
				delete(merged, k)
				if k == "jump" {
					delete(merged, "jump_hop")
				}
			}
		}
	}

	inputs := make(map[string]string, 24)
	for k, b64 := range req.Frames {
		if ck := CanonicalPoseKey(k); trimStr(b64) != "" && (k == ck || inputs[ck] == "") {
			inputs[ck] = b64
		}
	}
	if len(inputs) == 0 {
		for i, e := range req.Poses {
			if b64 := trimStr(e.ImageBase64); b64 != "" {
				k := CanonicalPoseKey(e.Key)
				if k == "" && i < len(AllBatchPoseSpecs) {
					k = AllBatchPoseSpecs[i].Key
				}
				if k != "" && (e.Key == k || inputs[k] == "") {
					inputs[k] = b64
				}
			}
		}
	}

	hasJump, hasHop := false, false
	for k, b64 := range inputs {
		key := CanonicalPoseKey(k)
		if !IsKnownPoseKey(key) || trimStr(b64) == "" {
			continue
		}
		norm, err := decodeAndNormalizePoseSlot(key, b64)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if countCellOpaquePixels(norm) < 20 {
			delete(merged, key)
		} else {
			merged[key], hasJump, hasHop = norm, hasJump || key == "jump", hasHop || key == "jump_hop"
		}
	}
	if hasJump && !hasHop {
		delete(merged, "jump_hop")
	}
	for k, im := range merged {
		if im == nil || countCellOpaquePixels(im) < 20 {
			delete(merged, k)
		}
	}
	if len(merged) > 0 {
		merged, _ = NormalizeAcrossPoses(merged)
	}
	keep := make(map[string]bool, len(merged))
	for k, im := range merged {
		if im == nil || countCellOpaquePixels(im) < 20 {
			delete(merged, k)
		} else {
			keep[k+".png"] = true
		}
	}
	if len(merged) == 0 {
		return PetPack{}, PetVariant{}, newWorkshopErr(400, "missing_frames", "请至少保留 1 张有效动作帧")
	}
	for key, im := range merged {
		dst, ok := ResolveSafeChild(dir, path.Join("poses", vid, key+".png"))
		if !ok {
			return PetPack{}, PetVariant{}, errors.New("动作帧备份路径无效")
		}
		b, err := encodePNGBytes(im)
		if err != nil {
			return PetPack{}, PetVariant{}, err
		}
		if err := atomicWriteFile(dst, b); err != nil {
			return PetPack{}, PetVariant{}, err
		}
	}
	if pDir, ok := ResolveSafeChild(dir, path.Join("poses", vid)); ok {
		if ents, err := os.ReadDir(pDir); err == nil {
			for _, ent := range ents {
				if !ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".png") && !keep[ent.Name()] {
					_ = os.Remove(filepath.Join(pDir, ent.Name()))
				}
			}
		}
	}

	col := trimStr(req.Color)
	if col == "" && exVar != nil {
		col = exVar.Color
	}
	return ps.writeSparseVariantUnlocked(pid, rawPID, req.PackName, vid, vName, col, "", merged, false)
}

func countCellOpaquePixels(im *image.NRGBA) int {
	if im == nil {
		return 0
	}
	w, h, cnt := im.Bounds().Dx(), im.Bounds().Dy(), 0
	for y := 0; y < h; y += 2 {
		off := y * im.Stride
		for x := 0; x < w; x += 2 {
			if im.Pix[off+x*4+3] > 20 {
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
	cols, rows = max(1, cols), max(1, rows)
	row, col = clampInt(row, 0, rows-1), clampInt(col, 0, cols-1)
	b := sheet.Bounds()
	cw, ch := max(1, b.Dx()/cols), max(1, b.Dy()/rows)
	sr := image.Rect(b.Min.X+col*cw, b.Min.Y+row*ch, min(b.Max.X, b.Min.X+(col+1)*cw), min(b.Max.Y, b.Min.Y+(row+1)*ch))
	if sr.Dx() == StandardCellW && sr.Dy() == StandardCellH {
		xdraw.Draw(dst, dst.Bounds(), sheet, sr.Min, xdraw.Src)
	} else if bb, ok := findOpaqueBoundsInRect(sheet, sr, 16); ok {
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
	out, cols, rows, layout := make(map[string]*image.NRGBA, 32), max(1, v.Cols), max(1, v.Rows), trimStr(v.Layout)
	if layout == "sparse-v3" {
		if len(v.FrameIndex) > 0 {
			for rk, s := range v.FrameIndex {
				if s >= 0 && s < cols*rows {
					c := extractNormalizedSheetCell(sheet, cols, rows, s/cols, s%cols, false)
					out[rk] = c
					if ck := CanonicalPoseKey(rk); ck != "" && out[ck] == nil {
						out[ck] = c
					}
				}
			}
			return out
		}
		var keys []string
		seen := make(map[string]bool, len(v.ProvidedPoses))
		for _, pk := range v.ProvidedPoses {
			if ck := CanonicalPoseKey(pk); ck != "" && !seen[ck] {
				seen[ck], keys = true, append(keys, ck)
			}
		}
		if len(keys) == 0 {
			keys = []string{"idle_open"}
		}
		for s, ck := range orderedSparsePoseKeys(keys) {
			if s < cols*rows {
				out[ck] = extractNormalizedSheetCell(sheet, cols, rows, s/cols, s%cols, false)
			}
		}
		return out
	}
	if layout == "single-image" || (cols == 1 && rows == 1) {
		out["idle_open"] = extractNormalizedSheetCell(sheet, 1, 1, 0, 0, false)
		return out
	}

	idle := extractNormalizedSheetCell(sheet, cols, rows, 0, 0, false)
	pick := func(cands ...[2]int) *image.NRGBA {
		for _, rc := range cands {
			if rc[0] >= 0 && rc[0] < rows && rc[1] >= 0 && rc[1] < cols {
				if c := extractNormalizedSheetCell(sheet, cols, rows, rc[0], rc[1], false); countCellOpaquePixels(c) >= 6 {
					return c
				}
			}
		}
		return cloneNRGBACell(idle)
	}
	out["idle_open"] = idle
	for k, cands := range map[string][][2]int{
		"idle_blink": {{0, 2}, {0, 1}, {0, 0}}, "read": {{8, 1}, {8, 0}}, "sleep": {{6, 0}, {6, 1}},
		"wave": {{3, 1}, {3, 3}, {3, 6}, {3, 0}}, "hold": {{4, 5}, {4, 6}, {4, 2}}, "tilt": {{5, 1}, {5, 0}},
	} {
		out[k] = pick(cands...)
	}
	if v.DirectionalJump || v.FrontJump || v.JumpFrames >= 2 {
		out["jump"] = pick([2]int{4, 1}, [2]int{4, 2}, [2]int{4, 0})
	} else {
		out["jump"] = pick([2]int{4, 1}, [2]int{4, 2}, [2]int{4, 3}, [2]int{4, 0})
	}

	full := (layout == "codex-v2-8x11" || layout == "") && v.WalkFrames == 0 && v.YarnFrames == 0 && v.GazeDirs == 0 && v.JumpFrames == 0 && rows >= 11
	walkN := 4
	if (v.WalkFrames >= 5 || full) && cols >= 8 {
		walkN = 8
	}
	for i := 0; i < walkN; i++ {
		out[fmt.Sprintf("walk_right_%d", i)] = pick([2]int{1, i}, [2]int{1, 0})
		if v.Asymmetric && (v.WalkFrames >= 2 || full) && rows >= 3 {
			out[fmt.Sprintf("walk_left_%d", i)] = pick([2]int{2, i}, [2]int{2, 0})
		}
	}
	if (v.YarnFrames >= 2 || full) && rows >= 8 {
		for i := 0; i < 4; i++ {
			out[fmt.Sprintf("yarn_%d", i)] = pick([2]int{7, i * 2}, [2]int{7, 0})
		}
	}
	if (v.GazeDirs >= 4 || full) && rows >= 11 {
		for i, rc := range [8][2]int{{9, 0}, {9, 4}, {10, 0}, {10, 4}, {9, 2}, {9, 6}, {10, 2}, {10, 6}} {
			if i < 4 || v.GazeDirs >= 8 || full {
				out[allGazePoseKeys[i]] = pick(rc)
			}
		}
	}
	if (v.DirectionalJump || v.JumpFrames >= 2) && rows >= 5 {
		for i, k := range [4]string{"jump_rise", "jump_apex", "jump_fall", "jump_land"} {
			out[k] = pick([2]int{4, [4]int{0, 2, 3, 4}[i]})
		}
	}
	return out
}

func (ps *PackStore) ReadCatPoses(packID, variantID string) (CatPosesResponse, error) {
	reqPID, reqVID := trimStr(packID), trimStr(variantID)
	if reqPID == "" && reqVID == "" {
		prim := ps.LoadSettings().PrimaryCat()
		reqPID, reqVID = prim.PackID, prim.VariantID
	}
	packs := ps.Packs()
	var cp *PetPack
	for i := range packs {
		if (reqPID != "" && packs[i].ID == reqPID) || (reqPID == "" && containsVariant(packs[i].Variants, reqVID)) {
			cp = &packs[i]
			break
		}
	}
	if cp == nil && reqPID == "" && len(packs) > 0 {
		cp = &packs[0]
	}
	if cp == nil {
		return CatPosesResponse{}, newWorkshopErr(404, "pack_not_found", "未找到指定猫咪分组")
	}
	if len(cp.Variants) == 0 {
		return CatPosesResponse{}, newWorkshopErr(404, "cat_not_found", "未找到可用猫咪")
	}
	wantVID := firstNonEmpty(reqVID, cp.DefaultVariant, cp.Variants[0].ID)
	vIdx := slices.IndexFunc(cp.Variants, func(v PetVariant) bool { return v.ID == wantVID })
	if vIdx < 0 {
		return CatPosesResponse{}, newWorkshopErr(404, "variant_not_found", "未找到指定猫咪角色")
	}
	cv, dir := &cp.Variants[vIdx], filepath.Join(ps.PacksDir, cp.ID)
	vLayout := trimStr(cv.Layout)
	loadSheet := func() *image.NRGBA {
		raw, _ := readSafeChildBytes(dir, cv.Asset)
		if cp.IsTemplate {
			raw, _ = ps.ReadTemplateBytes(cp.ID, cv.Asset)
		}
		if len(raw) > 0 {
			if im, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
				return toNRGBA(im)
			}
		}
		return makeFallbackCatImage()
	}

	frames := make(map[string]string, 32)
	readDisk := func(dk, dstK string) {
		if !cp.IsTemplate && frames[dstK] == "" {
			if raw, ok := readSafeChildBytes(dir, path.Join("poses", cv.ID, dk+".png")); ok && len(raw) > 0 {
				frames[dstK] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
			}
		}
	}

	switch {
	case cv.SingleImage || vLayout == "single-image" || (vLayout != "sparse-v3" && cv.Cols == 1 && cv.Rows == 1):
		readDisk("idle_open", "idle_open")
		if frames["idle_open"] == "" {
			u, err := encodePNGDataURL(extractNormalizedSheetCell(loadSheet(), max(1, cv.Cols), max(1, cv.Rows), 0, 0, false))
			if err != nil {
				return CatPosesResponse{}, err
			}
			frames["idle_open"] = u
		}
	case vLayout == "sparse-v3" || cv.PoseSchema >= 2 || len(cv.ProvidedPoses) > 0:
		raw := cv.ProvidedPoses
		if len(raw) == 0 {
			for k := range cv.FrameIndex {
				raw = append(raw, k)
			}
			sort.Strings(raw)
		}
		seen, need := make(map[string]bool, len(raw)), false
		var allowed []string
		for _, pk := range raw {
			if ck := CanonicalPoseKey(pk); ck != "" && !seen[ck] {
				seen[ck], allowed = true, append(allowed, ck)
				readDisk(ck, ck)
				need = need || frames[ck] == ""
			}
		}
		if need {
			ext := extractPosesFromSheet(loadSheet(), *cv)
			for _, ck := range allowed {
				if frames[ck] != "" {
					continue
				}
				c := ext[ck]
				if c == nil && ck == "jump_hop" {
					c = ext["jump"]
				} else if c == nil && vLayout != "sparse-v3" && strings.HasPrefix(ck, "walk_left_") && !cv.Asymmetric {
					if wr := ext["walk_right_"+strings.TrimPrefix(ck, "walk_left_")]; wr != nil {
						c = mirrorNRGBACell(wr)
					}
				}
				if c != nil {
					if u, err := encodePNGDataURL(c); err == nil {
						frames[ck] = u
					}
				}
			}
		}
	default:
		scanAllDiskPoseFiles(readDisk)
		readDisk("jump_hop", "jump")
		need := false
		for _, sp := range allKnownPoseSpecs {
			extW := strings.HasPrefix(sp.Slot, "下排")
			if (sp.BatchIndex <= 2 || (sp.BatchIndex == 3 && (!extW || cv.WalkFrames >= 5)) ||
				(sp.BatchIndex == 4 && cv.YarnFrames >= 2) || (sp.BatchIndex == 5 && cv.GazeDirs >= 4) ||
				(sp.BatchIndex == 6 && cv.GazeDirs >= 8) || (sp.BatchIndex == 7 && cv.Asymmetric && (!extW || cv.WalkFrames >= 5)) ||
				(sp.BatchIndex == 8 && (cv.DirectionalJump || cv.JumpFrames >= 2))) && frames[sp.Key] == "" {
				need = true
				break
			}
		}
		if need {
			ext := extractPosesFromSheet(loadSheet(), *cv)
			for i, sp := range allKnownPoseSpecs {
				if _, ok := frames[sp.Key]; ok {
					continue
				}
				c := ext[sp.Key]
				if i < len(AllBatchPoseSpecs) && c == nil {
					c = image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
				}
				if c != nil {
					u, err := encodePNGDataURL(c)
					if err != nil && i < len(AllBatchPoseSpecs) {
						return CatPosesResponse{}, err
					}
					if err == nil {
						frames[sp.Key] = u
					}
				}
			}
		}
	}

	ord := make([]string, len(AllBatchPoseSpecs))
	for i, sp := range AllBatchPoseSpecs {
		ord[i] = frames[sp.Key]
	}
	return CatPosesResponse{
		OK: true, PackID: cp.ID, VariantID: cv.ID, Name: cv.Name, Color: cv.Color,
		Layout: cv.Layout, Frames: frames, Poses: ord,
	}, nil
}
