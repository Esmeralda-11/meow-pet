package main

import (
	"fmt"
	"image"
	"math"
	"os"

	xdraw "golang.org/x/image/draw"
)

func init() {
	if os.Getenv("MEOW_MCP_NO_AUTOSTART") == "" {
		_ = os.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	}
}

func minInt(a, b int) int { return min(a, b) }

func parseWMDpiChangedScale(wParam uintptr) (float64, bool) {
	if raw := uint32(wParam & 0xFFFF); raw >= 72 && raw <= 480 {
		return sanitizeDPIScale(float64(raw) / 96.0), true
	}
	return 1.0, false
}

func (b *CatActor) CurrentPose(now float64, temperament string) PetPose {
	return b.CurrentPoseMode(now, temperament, true)
}

func (a *SpriteAtlas) ScaledFrame(row, col int, mirrored bool, dstW, dstH int, tiltDeg float64) *image.NRGBA {
	if a == nil {
		return nil
	}
	pRow, pCol, pFlip := a.ResolvePhysicalCell(row, col)
	return a.ScaledPhysicalFrame(pRow, pCol, mirrored != pFlip, dstW, dstH, tiltDeg)
}

func SliceBatch2x2(img *image.NRGBA) (cells [4]*image.NRGBA, hadAlpha, stripped, messy bool, dominantHex string) {
	list, ha, st, ms, dom := SliceBatchGrid(img, 2, 2, false)
	copy(cells[:], list)
	return cells, ha, st, ms, dom
}

type legacyProgressiveMeta struct {
	walkFrames, yarnFrames, gazeDirs, jumpFrames int
	asymmetric, singleImage                      bool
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
	dw, dh := max(1, int(math.Round(float64(bb.Dx())*sx))), max(1, int(math.Round(float64(bb.Dy())*sy)))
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

func resolveLegacyProgressivePoses(provided map[string]*image.NRGBA) (map[string]*image.NRGBA, legacyProgressiveMeta) {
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
	meta := legacyProgressiveMeta{singleImage: isSingleOnly}
	if len(wr) >= 2 {
		meta.walkFrames, meta.singleImage = min(8, len(wr)), false
		fillWalk("walk_right_", "walk_right_", wr, wrExt, false)
		if len(wl) >= 2 {
			meta.asymmetric = true
			fillWalk("walk_left_", "walk_left_", wl, wlExt, false)
		}
	} else if len(wl) >= 2 {
		meta.walkFrames, meta.singleImage = min(8, len(wl)), false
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
	meta.jumpFrames = min(4, meta.jumpFrames)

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

func composeCodex8x11Sheet(poses map[string]*image.NRGBA, meta legacyProgressiveMeta) *image.NRGBA {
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
	norm := make(map[string]*image.NRGBA, max(1, len(provided)))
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
	resolved, meta := resolveLegacyProgressivePoses(norm)
	return composeCodex8x11Sheet(resolved, meta)
}
