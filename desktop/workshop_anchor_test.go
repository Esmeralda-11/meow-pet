package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func makeGaitTestCatCell(legOffsetL, legOffsetR int, fur color.NRGBA) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	// 上半身头与躯干固定（y=48..126, x=60..132）
	for y := 48; y < 126; y++ {
		for x := 60; x < 132; x++ {
			im.SetNRGBA(x, y, fur)
		}
	}
	// 下半身前后双腿（y=126..196，处于 54%..98% 采样带内）
	lX0 := clampInt(62+legOffsetL, 12, StandardCellW-36)
	rX0 := clampInt(108+legOffsetR, 12, StandardCellW-36)
	legR := color.NRGBA{
		R: uint8(clampInt(int(fur.R)+36, 0, 255)),
		G: fur.G,
		B: fur.B,
		A: 255,
	}
	for y := 126; y < 196; y++ {
		for x := lX0; x < lX0+20; x++ {
			im.SetNRGBA(x, y, fur)
		}
		for x := rX0; x < rX0+20; x++ {
			im.SetNRGBA(x, y, legR)
		}
	}
	return im
}

func TestFootAnchorParityWithSpriteAtlasBounds(t *testing.T) {
	// 1. 空图与无效图返回安全默认值
	wantDef := FootAnchor{FootY: 0.96, FootL: 0.24, FootR: 0.76}
	if got := ComputeImageFootAnchor(nil); got != wantDef {
		t.Fatalf("nil image anchor = %+v, want %+v", got, wantDef)
	}
	emptyCell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	if got := ComputeImageFootAnchor(emptyCell); got != wantDef {
		t.Fatalf("transparent empty cell anchor = %+v, want %+v", got, wantDef)
	}
	zeroImg := image.NewNRGBA(image.Rect(0, 0, 0, 0))
	if got := ComputeImageFootAnchor(zeroImg); got != wantDef {
		t.Fatalf("zero-rect image anchor = %+v, want %+v", got, wantDef)
	}

	// 2. 构造纤细猫爪 + 侧方低垂长尾巴场景（192×208）以及不同宽窄姿态，验证与 SpriteAtlas.computeBounds 差值 < 1e-4
	droopTailCell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	fur := color.NRGBA{44, 46, 54, 255}
	for y := 44; y < 184; y++ {
		for x := 64; x < 128; x++ {
			droopTailCell.SetNRGBA(x, y, fur)
		}
	}
	for y := 184; y <= 195; y++ {
		for x := 70; x < 80; x++ {
			droopTailCell.SetNRGBA(x, y, fur)
		}
		for x := 112; x < 122; x++ {
			droopTailCell.SetNRGBA(x, y, fur)
		}
	}
	for y := 168; y <= 205; y++ {
		for x := 150; x < 155; x++ {
			droopTailCell.SetNRGBA(x, y, fur)
		}
	}

	wideCrouchCell := makeSolidPoseFixture(142, 108, 14, color.NRGBA{72, 66, 58, 255})
	narrowSitCell := makeSolidPoseFixture(78, 144, 0, color.NRGBA{218, 138, 64, 255})

	cases := []struct {
		name string
		cell *image.NRGBA
	}{
		{name: "drooping-tail-narrow-paw", cell: droopTailCell},
		{name: "wide-crouch-tail", cell: wideCrouchCell},
		{name: "narrow-upright", cell: narrowSitCell},
	}

	for _, tc := range cases {
		anc := ComputeImageFootAnchor(tc.cell)
		sheet := image.NewNRGBA(image.Rect(0, 0, StandardCellW*8, StandardCellH*11))
		for y := 0; y < StandardCellH; y++ {
			for x := 0; x < StandardCellW; x++ {
				sheet.SetNRGBA(x, y, tc.cell.NRGBAAt(x, y))
			}
		}
		rawPNG, err := encodePNGBytes(sheet)
		if err != nil {
			t.Fatalf("%s encode sheet: %v", tc.name, err)
		}
		atlas := NewSpriteAtlas(PetVariant{
			ID: "parity-" + tc.name, Layout: "codex-v2-8x11",
			FrameWidth: StandardCellW, FrameHeight: StandardCellH,
			Cols: 8, Rows: 11, WalkFrames: 1,
		}, rawPNG)
		fy, fl, fr := atlas.FootContactMetrics(0, 0, false)
		if math.Abs(anc.FootY-fy) >= 1e-4 || math.Abs(anc.FootL-fl) >= 1e-4 || math.Abs(anc.FootR-fr) >= 1e-4 {
			t.Fatalf("%s parity mismatch (>=1e-4): anchor=%+v vs atlas=(%.6f, %.6f, %.6f)",
				tc.name, anc, fy, fl, fr)
		}
		for _, v := range []float64{anc.FootY, anc.FootL, anc.FootR} {
			if math.Abs(v*10000-math.Round(v*10000)) > 1e-9 {
				t.Fatalf("%s expected 4-decimal rounding, got %.8f", tc.name, v)
			}
		}
	}

	// 验证低垂尾巴未被计入爪底锚点（真实爪底 196/208 ≈ 0.9423，绝非尾尖 206/208 ≈ 0.9904）
	tailAnc := ComputeImageFootAnchor(droopTailCell)
	if math.Abs(tailAnc.FootY-(196.0/208.0)) > 0.001 || tailAnc.FootR >= 150.0/192.0 {
		t.Fatalf("drooping tail polluted foot anchor: %+v", tailAnc)
	}

	// 验证内置大黑多格提取与 SpriteAtlas.computeBounds 一致性
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	_, daheiVar, daheiRaw := ps.ResolveVariant("dahei", "dahei")
	daheiAtlas := NewSpriteAtlas(daheiVar, daheiRaw)
	daheiImg, _, err := image.Decode(bytes.NewReader(daheiRaw))
	if err != nil {
		t.Fatalf("decode dahei sheet: %v", err)
	}
	daheiNRGBA := toNRGBA(daheiImg)
	for _, rc := range [][2]int{{0, 0}, {1, 0}, {1, 3}, {6, 0}, {8, 1}} {
		if !daheiAtlas.IsCellNonEmpty(rc[0], rc[1]) {
			continue
		}
		cell := extractNormalizedSheetCell(daheiNRGBA, daheiAtlas.Cols, daheiAtlas.Rows, rc[0], rc[1], false)
		anc := ComputeImageFootAnchor(cell)
		fy, fl, fr := daheiAtlas.FootContactMetrics(rc[0], rc[1], false)
		if math.Abs(anc.FootY-fy) >= 1e-4 || math.Abs(anc.FootL-fl) >= 1e-4 || math.Abs(anc.FootR-fr) >= 1e-4 {
			t.Fatalf("dahei cell (%d,%d) parity mismatch: anchor=%+v vs atlas=(%.6f, %.6f, %.6f)",
				rc[0], rc[1], anc, fy, fl, fr)
		}
	}
}

func TestDetectWalkGaitWarning8And4Frames(t *testing.T) {
	fur := color.NRGBA{54, 58, 68, 255}
	fA := makeGaitTestCatCell(-24, 24, fur)
	fB := makeGaitTestCatCell(-10, 10, fur)
	fC := makeGaitTestCatCell(12, -12, fur)
	fD := makeGaitTestCatCell(26, -24, fur)

	// 1. 8 帧完全冻结 -> "frozen"
	frozen8 := []*image.NRGBA{fA, fA, fA, fA, fA, fA, fA, fA}
	if got := DetectWalkGaitWarning(frozen8); got != "frozen" {
		t.Fatalf("expected 8-frame frozen, got %q", got)
	}

	// 2. 8 帧半周期重复无换腿 [A, B, C, D, A, B, C, D] -> "no_swap"
	noSwap8 := []*image.NRGBA{fA, fB, fC, fD, fA, fB, fC, fD}
	if got := DetectWalkGaitWarning(noSwap8); got != "no_swap" {
		t.Fatalf("expected 8-frame half-period no_swap, got %q", got)
	}

	// 3. 4 帧无换腿 [A, C, A, C] -> "no_swap"
	noSwap4 := []*image.NRGBA{fA, fC, fA, fC}
	if got := DetectWalkGaitWarning(noSwap4); got != "no_swap" {
		t.Fatalf("expected 4-frame no_swap, got %q", got)
	}

	// 4. 正常交替 8 帧步态（前半周期与后半周期前后腿交叉互换）-> ""
	normal8 := []*image.NRGBA{
		makeGaitTestCatCell(-28, 26, fur),
		makeGaitTestCatCell(-18, 16, fur),
		makeGaitTestCatCell(-6, 6, fur),
		makeGaitTestCatCell(8, -8, fur),
		makeGaitTestCatCell(28, -26, fur),
		makeGaitTestCatCell(18, -16, fur),
		makeGaitTestCatCell(6, -6, fur),
		makeGaitTestCatCell(-8, 8, fur),
	}
	if got := DetectWalkGaitWarning(normal8); got != "" {
		t.Fatalf("expected normal alternating 8-frame gait to return empty warning, got %q", got)
	}

	// 5. 双方向汇总：frozen 优先于 no_swap
	mixedMap := map[string]*image.NRGBA{}
	for i := 0; i < 8; i++ {
		mixedMap[fmt.Sprintf("walk_right_%d", i)] = noSwap8[i]
		mixedMap[fmt.Sprintf("walk_left_%d", i)] = frozen8[i]
	}
	if got := DetectWalkWarningFromMap(mixedMap); got != "frozen" {
		t.Fatalf("expected dual-direction priority frozen > no_swap, got %q", got)
	}

	onlyNoSwapLeft := map[string]*image.NRGBA{}
	for i := 0; i < 8; i++ {
		onlyNoSwapLeft[fmt.Sprintf("walk_right_%d", i)] = normal8[i]
	}
	for i := 0; i < 4; i++ {
		onlyNoSwapLeft[fmt.Sprintf("walk_left_%d", i)] = noSwap4[i]
	}
	if got := DetectWalkWarningFromMap(onlyNoSwapLeft); got != "no_swap" {
		t.Fatalf("expected left no_swap with normal right to return no_swap, got %q", got)
	}
}

func TestWorkshopAnchorHTTPContracts(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17985, true)
	defer ctrl.QuitApplication()

	doJSON := func(method, p string, payload any) (int, map[string]any) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, p, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s invalid json (%d): %v body=%s", method, p, rr.Code, err, rr.Body.String())
		}
		return rr.Code, out
	}

	assertValidAnchorFields := func(label string, fy, fl, fr float64) {
		t.Helper()
		if fy < 0.50 || fy > 1.00 || fl < 0.02 || fl > 0.90 || fr < fl+0.05 || fr > 0.98 {
			t.Fatalf("%s out-of-range anchor: footY=%.4f footL=%.4f footR=%.4f", label, fy, fl, fr)
		}
	}

	// 1) POST /api/workshop/preview-cat
	singleWhite := image.NewNRGBA(image.Rect(0, 0, 220, 240))
	fillNRGBARect(singleWhite, 0, 0, 220, 240, color.NRGBA{255, 255, 255, 255})
	drawTestCatWithGreenEyes(singleWhite, 110, 134, 46, 58, color.NRGBA{58, 62, 72, 255})
	cPrev, rPrev := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{
		"imageBase64": encodeTestNRGBADataURL(t, singleWhite),
	})
	if cPrev != http.StatusOK || rPrev["ok"] != true {
		t.Fatalf("preview-cat failed: %d %+v", cPrev, rPrev)
	}
	prevFY, okFY := rPrev["footY"].(float64)
	prevFL, okFL := rPrev["footL"].(float64)
	prevFR, okFR := rPrev["footR"].(float64)
	prevWW, hasWW := rPrev["walkWarning"].(string)
	ancObj, okAnc := rPrev["anchor"].(map[string]any)
	if !okFY || !okFL || !okFR || !hasWW || prevWW != "" || !okAnc {
		t.Fatalf("preview-cat missing anchor contract fields: %+v", rPrev)
	}
	assertValidAnchorFields("preview-cat", prevFY, prevFL, prevFR)
	if ancObj["footY"] != prevFY || ancObj["footL"] != prevFL || ancObj["footR"] != prevFR {
		t.Fatalf("preview-cat anchor object mismatch: anchor=%+v top=(%.4f,%.4f,%.4f)", ancObj, prevFY, prevFL, prevFR)
	}
	prevDecoded, err := decodeNRGBAFromBase64(rPrev["previewUrl"].(string))
	if err != nil {
		t.Fatalf("decode previewUrl: %v", err)
	}
	if wantPrevAnc := ComputeImageFootAnchor(prevDecoded); wantPrevAnc.FootY != prevFY || wantPrevAnc.FootL != prevFL || wantPrevAnc.FootR != prevFR {
		t.Fatalf("preview-cat anchor != ComputeImageFootAnchor(aligned): got (%.4f,%.4f,%.4f) want %+v", prevFY, prevFL, prevFR, wantPrevAnc)
	}

	// 2) POST /api/workshop/batch-slice（4×2 八格冻结步态 -> cells 含 footY/L/R + 顶层 anchors + walkWarning="frozen"）
	sheet4x2 := image.NewNRGBA(image.Rect(0, 0, 800, 440))
	fillNRGBARect(sheet4x2, 0, 0, 800, 440, color.NRGBA{0, 255, 0, 255})
	for ry := 0; ry < 2; ry++ {
		for cx := 0; cx < 4; cx++ {
			drawTestCatWithGreenEyes(sheet4x2, cx*200+100, ry*220+128, 44, 54, color.NRGBA{228, 142, 68, 255})
		}
	}
	cSlice, rSlice := doJSON(http.MethodPost, "/api/workshop/batch-slice", map[string]any{
		"imageBase64": encodeTestNRGBADataURL(t, sheet4x2),
		"batchIndex":  3,
	})
	if cSlice != http.StatusOK || rSlice["ok"] != true {
		t.Fatalf("batch-slice failed: %d %+v", cSlice, rSlice)
	}
	if rSlice["walkWarning"] != "frozen" {
		t.Fatalf("expected 4x2 identical walk batch-slice walkWarning=frozen, got %v", rSlice["walkWarning"])
	}
	sliceAnchors, _ := rSlice["anchors"].(map[string]any)
	sliceCells, _ := rSlice["cells"].([]any)
	if len(sliceCells) != 8 || len(sliceAnchors) != 8 {
		t.Fatalf("expected 8 cells and 8 anchors, got cells=%d anchors=%d", len(sliceCells), len(sliceAnchors))
	}
	for i, item := range sliceCells {
		cm, _ := item.(map[string]any)
		key := cm["key"].(string)
		cfy, _ := cm["footY"].(float64)
		cfl, _ := cm["footL"].(float64)
		cfr, _ := cm["footR"].(float64)
		assertValidAnchorFields(fmt.Sprintf("batch-slice cell[%d]", i), cfy, cfl, cfr)
		am, ok := sliceAnchors[key].(map[string]any)
		if !ok || am["footY"] != cfy || am["footL"] != cfl || am["footR"] != cfr {
			t.Fatalf("batch-slice anchors[%s] mismatch with cell: anchor=%+v cell=%+v", key, am, cm)
		}
	}

	// 3) POST /api/workshop/normalize-poses（含旧别名 walk_right -> 同步输出 walk_right 与 walk_right_0 的 anchors，并检出 no_swap）
	fur := color.NRGBA{60, 64, 76, 255}
	poseL := encodeTestNRGBADataURL(t, makeGaitTestCatCell(-24, 24, fur))
	poseR := encodeTestNRGBADataURL(t, makeGaitTestCatCell(24, -24, fur))
	cNorm, rNorm := doJSON(http.MethodPost, "/api/workshop/normalize-poses", map[string]any{
		"frames": map[string]string{
			"idle_open":    poseL,
			"walk_right":   poseL,
			"walk_right_1": poseR,
			"walk_right_2": poseL,
			"walk_right_3": poseR,
		},
	})
	if cNorm != http.StatusOK || rNorm["ok"] != true {
		t.Fatalf("normalize-poses failed: %d %+v", cNorm, rNorm)
	}
	if rNorm["walkWarning"] != "no_swap" {
		t.Fatalf("expected normalize-poses walkWarning=no_swap, got %v", rNorm["walkWarning"])
	}
	normAnchors, _ := rNorm["anchors"].(map[string]any)
	for _, wantKey := range []string{"idle_open", "walk_right", "walk_right_0", "walk_right_1", "walk_right_2", "walk_right_3"} {
		am, ok := normAnchors[wantKey].(map[string]any)
		if !ok {
			t.Fatalf("normalize-poses missing anchors[%s]: %+v", wantKey, normAnchors)
		}
		assertValidAnchorFields("normalize-poses "+wantKey, am["footY"].(float64), am["footL"].(float64), am["footR"].(float64))
	}

	// 4) GET /api/workshop/cat-poses（验证入库猫与内置大黑均返回 anchors、idle_open 快捷字段与 walkWarning）
	cCommit, rCommit := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"packId":    "anchor-pack",
		"variantId": "frozen-cat",
		"name":      "锚点冻结测试猫",
		"frames": map[string]string{
			"idle_open":    poseL,
			"walk_right_0": poseL,
			"walk_right_1": poseL,
			"walk_right_2": poseL,
			"walk_right_3": poseL,
		},
	})
	if cCommit != http.StatusOK || rCommit["ok"] != true {
		t.Fatalf("commit-batches failed: %d %+v", cCommit, rCommit)
	}

	cPoses, rPoses := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId=anchor-pack&variantId=frozen-cat", nil)
	if cPoses != http.StatusOK || rPoses["ok"] != true {
		t.Fatalf("cat-poses failed: %d %+v", cPoses, rPoses)
	}
	if rPoses["walkWarning"] != "frozen" {
		t.Fatalf("expected cat-poses frozen-cat walkWarning=frozen, got %v", rPoses["walkWarning"])
	}
	posesAnchors, _ := rPoses["anchors"].(map[string]any)
	if len(posesAnchors) != 5 {
		t.Fatalf("expected 5 anchors in cat-poses, got %d", len(posesAnchors))
	}
	idleAnc, _ := posesAnchors["idle_open"].(map[string]any)
	if rPoses["footY"] != idleAnc["footY"] || rPoses["footL"] != idleAnc["footL"] || rPoses["footR"] != idleAnc["footR"] {
		t.Fatalf("cat-poses top-level footY/L/R mismatch with idle_open anchor: top=%+v idle=%+v", rPoses, idleAnc)
	}

	cDahei, rDahei := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId=dahei&variantId=dahei", nil)
	if cDahei != http.StatusOK || rDahei["ok"] != true {
		t.Fatalf("cat-poses dahei failed: %d %+v", cDahei, rDahei)
	}
	if _, hasWW := rDahei["walkWarning"].(string); !hasWW {
		t.Fatalf("cat-poses dahei missing string walkWarning: %+v", rDahei)
	}
	daheiAnchors, _ := rDahei["anchors"].(map[string]any)
	if len(daheiAnchors) < 12 {
		t.Fatalf("expected >=12 anchors for dahei, got %d", len(daheiAnchors))
	}
	assertValidAnchorFields("dahei top-level", rDahei["footY"].(float64), rDahei["footL"].(float64), rDahei["footR"].(float64))
}
