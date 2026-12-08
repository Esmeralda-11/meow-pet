package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func encodeTestNRGBADataURL(t *testing.T, img *image.NRGBA) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func makeTestPNGDataURL(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{80, 160, 220, 255})
		}
	}
	return encodeTestNRGBADataURL(t, img)
}

func drawSyntheticCatFigure(dst *image.NRGBA, cx, cy, rx, ry int, bodyCol color.NRGBA) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := maxInt(0, cy-ry-16); y <= minInt(h-1, cy+ry); y++ {
		for x := maxInt(0, cx-rx); x <= minInt(w-1, cx+rx); x++ {
			dx := float64(x-cx) / float64(maxInt(1, rx))
			dy := float64(y-cy) / float64(maxInt(1, ry))
			if dx*dx+dy*dy <= 1.0 {
				dst.SetNRGBA(x, y, bodyCol)
			}
		}
	}
	// 两只小耳朵与橄榄色眼睛
	for dy := 0; dy < 14; dy++ {
		for dx := -dy / 2; dx <= dy/2; dx++ {
			lx, ly := cx-rx/2+dx, cy-ry-12+dy
			rxp, ryp := cx+rx/2+dx, cy-ry-12+dy
			if lx >= 0 && lx < w && ly >= 0 && ly < h {
				dst.SetNRGBA(lx, ly, bodyCol)
			}
			if rxp >= 0 && rxp < w && ryp >= 0 && ryp < h {
				dst.SetNRGBA(rxp, ryp, bodyCol)
			}
		}
	}
	eyeCol := color.NRGBA{132, 164, 84, 255}
	for ey := -3; ey <= 3; ey++ {
		for ex := -3; ex <= 3; ex++ {
			if ex*ex+ey*ey <= 9 {
				p1x, p1y := cx-rx/3+ex, cy-ry/3+ey
				p2x, p2y := cx+rx/3+ex, cy-ry/3+ey
				if p1x >= 0 && p1x < w && p1y >= 0 && p1y < h {
					dst.SetNRGBA(p1x, p1y, eyeCol)
				}
				if p2x >= 0 && p2x < w && p2y >= 0 && p2y < h {
					dst.SetNRGBA(p2x, p2y, eyeCol)
				}
			}
		}
	}
}

func makeCatOnSolidBgDataURL(t *testing.T, w, h int, bg, catCol color.NRGBA) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	drawSyntheticCatFigure(img, w/2, int(float64(h)*0.56), w/4, h/3, catCol)
	return encodeTestNRGBADataURL(t, img)
}

func makeQuad2x2CartoonDataURL(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	fur := color.NRGBA{218, 134, 62, 255}
	// 左上：正面端坐
	drawSyntheticCatFigure(img, 128, 138, 48, 62, fur)
	// 右上：侧面奔跑
	drawSyntheticCatFigure(img, 384, 142, 66, 46, fur)
	// 左下：蜷缩趴睡（扁宽椭圆）
	drawSyntheticCatFigure(img, 128, 396, 68, 38, fur)
	// 右下：竖直拎起垂挂（细长竖条）
	drawSyntheticCatFigure(img, 384, 386, 30, 74, fur)
	return encodeTestNRGBADataURL(t, img)
}

func TestResolveSafeChildBlocksTraversal(t *testing.T) {
	base := t.TempDir()
	if _, ok := ResolveSafeChild(base, "../secret.txt"); ok {
		t.Fatal("expected traversal to be blocked")
	}
	if _, ok := ResolveSafeChild(base, `sub\..\..\secret.txt`); ok {
		t.Fatal("expected backslash traversal to be blocked")
	}
	if _, ok := ResolveSafeChild(base, "/etc/passwd"); ok {
		t.Fatal("expected absolute path to be blocked")
	}
	got, ok := ResolveSafeChild(base, "cat-1/spritesheet.png")
	if !ok {
		t.Fatal("expected valid relative path to succeed")
	}
	if !strings.HasPrefix(strings.ToLower(got), strings.ToLower(base)) {
		t.Fatalf("resolved path outside base: %s", got)
	}
}

func TestPackStoreMoveConflictAndLastCatGuard(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	b64 := makeTestPNGDataURL(t, 64, 64)
	_, _, err := ps.ImportSprite(ImportSpriteRequest{
		PackID:            "group-a",
		PackName:          "测试组A",
		VariantID:         strings.Repeat("x", 64),
		VariantName:       "超长猫A",
		Layout:            "single-image",
		Cols:              1,
		Rows:              1,
		SpritesheetBase64: b64,
	})
	if err != nil {
		t.Fatalf("import group-a failed: %v", err)
	}
	_, _, err = ps.ImportSprite(ImportSpriteRequest{
		PackID:            "group-b",
		PackName:          "测试组B",
		VariantID:         strings.Repeat("x", 64),
		VariantName:       "超长猫B",
		Layout:            "single-image",
		Cols:              1,
		Rows:              1,
		SpritesheetBase64: b64,
	})
	if err != nil {
		t.Fatalf("import group-b failed: %v", err)
	}

	if _, err := ps.MoveVariant(PackManageRequest{
		PackID:       "group-a",
		VariantID:    strings.Repeat("x", 64),
		TargetPackID: "../evil",
	}); err == nil {
		t.Fatal("expected invalid targetPackId error")
	}

	moved, err := ps.MoveVariant(PackManageRequest{
		PackID:       "group-a",
		VariantID:    strings.Repeat("x", 64),
		TargetPackID: "group-b",
	})
	if err != nil {
		t.Fatalf("move variant failed: %v", err)
	}
	if len(moved.ToVariantID) > 64 || !IsValidIdentifier(moved.ToVariantID) || moved.ToVariantID == strings.Repeat("x", 64) {
		t.Fatalf("unexpected derived variant id: %q", moved.ToVariantID)
	}
	if _, err := os.Stat(filepath.Join(ps.PacksDir, "group-a")); !os.IsNotExist(err) {
		t.Fatal("expected emptied source pack directory to be removed")
	}

	for _, p := range ps.Packs() {
		for _, v := range p.Variants {
			total := 0
			for _, cur := range ps.Packs() {
				total += len(cur.Variants)
			}
			if total <= 1 {
				if err := ps.DeletePack(PackManageRequest{PackID: p.ID, VariantID: v.ID}); err == nil {
					t.Fatal("expected deleting last remaining cat to be rejected")
				}
				return
			}
			if err := ps.DeletePack(PackManageRequest{PackID: p.ID, VariantID: v.ID}); err != nil {
				t.Fatalf("unexpected delete failure (%s/%s): %v", p.ID, v.ID, err)
			}
		}
	}
}

func TestWindowsStoreStubDetection(t *testing.T) {
	stubs := []string{
		`C:\Users\alice\AppData\Local\Microsoft\WindowsApps\python.exe`,
		`c:/users/alice/appdata/local/microsoft/windowsapps/python3.exe`,
	}
	for _, p := range stubs {
		if !isWindowsStoreStubPath(p) {
			t.Fatalf("expected WindowsApps stub to be detected: %s", p)
		}
	}
	realPaths := []string{
		`C:\Users\alice\AppData\Local\Programs\Python\Python312\python.exe`,
		`/usr/bin/python3`,
	}
	for _, p := range realPaths {
		if isWindowsStoreStubPath(p) {
			t.Fatalf("unexpected stub flag on real binary path: %s", p)
		}
	}
}

func TestDetectWorkshopCapabilitiesNoDuplicates(t *testing.T) {
	capMap := detectWorkshopCapabilities()
	if ok, _ := capMap["ok"].(bool); !ok {
		t.Fatal("expected capabilities ok=true")
	}
	if pyReady, _ := capMap["pythonReady"].(bool); !pyReady {
		t.Fatal("expected pure-Go workshop pythonReady=true")
	}
	clients, ok := capMap["clients"].([]map[string]any)
	if !ok || len(clients) != 7 {
		t.Fatalf("expected 7 canonical clients, got %d", len(clients))
	}

	expectedIDs := []string{"antigravity", "workbuddy", "qoder", "codex", "doubao", "web", "api"}
	seenIDs := make(map[string]bool)
	seenNames := make(map[string]bool)

	for i, c := range clients {
		id, _ := c["id"].(string)
		name, _ := c["name"].(string)
		mode, _ := c["mode"].(string)
		if id != expectedIDs[i] {
			t.Fatalf("client[%d] expected id %q, got %q", i, expectedIDs[i], id)
		}
		if id == "other" || id == "custom-api" {
			t.Fatalf("legacy duplicate client id must not be emitted: %q", id)
		}
		if seenIDs[id] {
			t.Fatalf("duplicate client id: %q", id)
		}
		if seenNames[name] {
			t.Fatalf("duplicate client name: %q", name)
		}
		seenIDs[id] = true
		seenNames[name] = true
		if mode != "direct" && mode != "guided" {
			t.Fatalf("invalid mode on %q: %q", id, mode)
		}
		if _, hasInst := c["installed"].(bool); !hasInst {
			t.Fatalf("missing boolean installed on %q", id)
		}
		if _, hasReady := c["ready"].(bool); !hasReady {
			t.Fatalf("missing boolean ready on %q", id)
		}
		if _, hasOpen := c["canOpenApp"].(bool); !hasOpen {
			t.Fatalf("missing boolean canOpenApp on %q", id)
		}
	}
}

func TestSmartCornerCutoutMultiBackgroundAndSafetyGuard(t *testing.T) {
	// 1. 纯白底 + 橘猫主体
	whiteCatURL := makeCatOnSolidBgDataURL(t, 160, 160, color.NRGBA{255, 255, 255, 255}, color.NRGBA{220, 128, 52, 255})
	outBytes, err := SmartCornerCutout(whiteCatURL)
	if err != nil {
		t.Fatalf("white bg cutout failed: %v", err)
	}
	decoded, _, err := image.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("decode cutout png: %v", err)
	}
	nrgba := weToNRGBA(decoded)
	if nrgba.NRGBAAt(0, 0).A != 0 || nrgba.NRGBAAt(159, 159).A != 0 {
		t.Fatal("expected white corners to become transparent")
	}
	if nrgba.NRGBAAt(80, 90).A < 220 {
		t.Fatal("expected cat center to stay opaque")
	}

	// 2. 双色棋盘格底 + 黑猫主体
	checker := image.NewNRGBA(image.Rect(0, 0, 160, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 160; x++ {
			if ((x/8)+(y/8))%2 == 0 {
				checker.SetNRGBA(x, y, color.NRGBA{238, 238, 238, 255})
			} else {
				checker.SetNRGBA(x, y, color.NRGBA{204, 204, 204, 255})
			}
		}
	}
	drawSyntheticCatFigure(checker, 80, 90, 42, 50, color.NRGBA{38, 40, 44, 255})
	chkOut, err := SmartCornerCutout(encodeTestNRGBADataURL(t, checker))
	if err != nil {
		t.Fatalf("checkerboard cutout failed: %v", err)
	}
	chkImg, _, _ := image.Decode(bytes.NewReader(chkOut))
	chkNRGBA := weToNRGBA(chkImg)
	if chkNRGBA.NRGBAAt(2, 2).A != 0 || chkNRGBA.NRGBAAt(10, 2).A != 0 {
		t.Fatal("expected both checkerboard background tiles to become transparent")
	}
	if chkNRGBA.NRGBAAt(80, 90).A < 220 {
		t.Fatal("expected cat subject on checkerboard to stay opaque")
	}

	// 3. #00FF00 绿幕底 + 橄榄绿眼保护
	greenCatURL := makeCatOnSolidBgDataURL(t, 160, 160, color.NRGBA{0, 255, 0, 255}, color.NRGBA{60, 62, 66, 255})
	grnOut, err := SmartCornerCutout(greenCatURL)
	if err != nil {
		t.Fatalf("green screen cutout failed: %v", err)
	}
	grnImg, _, _ := image.Decode(bytes.NewReader(grnOut))
	grnNRGBA := weToNRGBA(grnImg)
	if grnNRGBA.NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected green screen corner to become transparent")
	}
	if weCountOpaquePixels(grnNRGBA) < (160*160*8)/100 {
		t.Fatal("expected cat on green screen to remain >= 8% opaque")
	}

	// 4. 全白背景同色白猫极限场景（触发 <8% 主体面积安全保护，绝不把猫咪抠没）
	allWhite := makeTestPNGDataURL(t, 120, 120)
	safeOut, err := SmartCornerCutout(allWhite)
	if err != nil {
		t.Fatalf("safety guard cutout failed: %v", err)
	}
	safeImg, _, _ := image.Decode(bytes.NewReader(safeOut))
	safeNRGBA := weToNRGBA(safeImg)
	if weCountOpaquePixels(safeNRGBA) < (120*120*35)/100 {
		t.Fatalf("expected <8%% safety guard to preserve central subject, got %d opaque pixels", weCountOpaquePixels(safeNRGBA))
	}
}

func TestWorkshopEngineAnalyzeAndZeroAISynthesize(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_NO_EXPLORER", "1")
	ps := NewPackStore()

	frontPhoto := makeCatOnSolidBgDataURL(t, 220, 240, color.NRGBA{250, 250, 250, 255}, color.NRGBA{216, 130, 56, 255})
	sleepImg := image.NewNRGBA(image.Rect(0, 0, 260, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 260; x++ {
			sleepImg.SetNRGBA(x, y, color.NRGBA{246, 246, 246, 255})
		}
	}
	drawSyntheticCatFigure(sleepImg, 130, 110, 82, 42, color.NRGBA{216, 130, 56, 255})
	sleepPhoto := encodeTestNRGBADataURL(t, sleepImg)

	analyzePayload, _ := json.Marshal(map[string]any{
		"layout":   "auto",
		"flipSide": false,
		"files": []map[string]any{
			{"name": "front.png", "dataUrl": frontPhoto, "roleHint": "front"},
			{"name": "sleep.png", "dataUrl": sleepPhoto, "manualRole": "sleep"},
		},
	})
	analyzeRes, err := ps.Workshop().AnalyzePhotos(analyzePayload)
	if err != nil {
		t.Fatalf("AnalyzePhotos failed: %v", err)
	}
	if ok, _ := analyzeRes["ok"].(bool); !ok {
		t.Fatal("expected analyze ok=true")
	}
	items, _ := analyzeRes["items"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 analyzed items, got %d", len(items))
	}
	colStr, _ := analyzeRes["suggestedColor"].(string)
	if len(colStr) != 7 || !strings.HasPrefix(colStr, "#") {
		t.Fatalf("unexpected suggestedColor: %q", colStr)
	}

	// 零 AI「保留原照」合成：验证 packId="__new__" 自动派生合法分组目录并产出 768x624 (4x3) 全动作表
	synthPayload, _ := json.Marshal(map[string]any{
		"packId":      "__new__",
		"packName":    "橘猫测试组",
		"variantName": "小橘",
		"color":       colStr,
		"asymmetric":  true,
		"activate":    true,
		"files": []map[string]any{
			{"name": "front.png", "dataUrl": frontPhoto, "roleHint": "front"},
			{"name": "sleep.png", "dataUrl": sleepPhoto, "roleHint": "sleep"},
		},
	})
	pack, variant, synthRes, err := ps.Workshop().SynthesizePhotos(synthPayload)
	if err != nil {
		t.Fatalf("SynthesizePhotos failed: %v", err)
	}
	if ok, _ := synthRes["ok"].(bool); !ok {
		t.Fatal("expected synthesize ok=true")
	}
	if pack.ID == "__new__" || !IsValidIdentifier(pack.ID) {
		t.Fatalf("expected __new__ to be converted to safe slug, got %q", pack.ID)
	}
	if variant.Layout != "compact-4x3" || variant.Cols != 4 || variant.Rows != 3 {
		t.Fatalf("unexpected variant layout metadata: %+v", variant)
	}

	_, resolvedVar, rawSheet := ps.ResolveVariant(pack.ID, variant.ID)
	if len(rawSheet) == 0 {
		t.Fatal("expected synthesized spritesheet on disk")
	}
	sheetImg, _, err := image.Decode(bytes.NewReader(rawSheet))
	if err != nil {
		t.Fatalf("decode synthesized spritesheet: %v", err)
	}
	if sheetImg.Bounds().Dx() != 768 || sheetImg.Bounds().Dy() != 624 {
		t.Fatalf("expected 768x624 compact-4x3 spritesheet, got %dx%d", sheetImg.Bounds().Dx(), sheetImg.Bounds().Dy())
	}
	sheetNRGBA := weToNRGBA(sheetImg)
	for r := 0; r < 3; r++ {
		for c := 0; c < 4; c++ {
			cell := weCropSubNRGBA(sheetNRGBA, image.Rect(c*192, r*208, (c+1)*192, (r+1)*208))
			if weCountOpaquePixels(cell) < 60 {
				t.Fatalf("expected non-empty animated frame at compact-4x3 (%d,%d)", r, c)
			}
		}
	}
	if resolvedVar.Thumb == "" {
		t.Fatal("expected synthesized variant thumbnail path")
	}
}

func TestWorkshopEnginePrepareBundleImport2x2CommitAndRowRedraw(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_NO_EXPLORER", "1")
	ps := NewPackStore()

	photo1 := makeCatOnSolidBgDataURL(t, 200, 220, color.NRGBA{255, 255, 255, 255}, color.NRGBA{195, 118, 52, 255})
	photo2 := makeCatOnSolidBgDataURL(t, 220, 200, color.NRGBA{245, 245, 245, 255}, color.NRGBA{195, 118, 52, 255})

	// 1. 打包双图（大黑画风参考 01-style-ref.png + 多图拼合 02-cat-photos.png）
	prepPayload, _ := json.Marshal(map[string]any{
		"clientId":       "workbuddy",
		"catName":        "奶茶",
		"trait":          "左耳尖有一撮白毛",
		"styleRef":       map[string]any{"type": "template", "packId": "dahei", "variantId": "dahei"},
		"revealInFinder": false,
		"files": []map[string]any{
			{"name": "p1.png", "dataUrl": photo1, "roleHint": "front"},
			{"name": "p2.png", "dataUrl": photo2, "roleHint": "right_side"},
		},
	})
	prepRes, err := ps.Workshop().PrepareCartoonBundle(prepPayload)
	if err != nil {
		t.Fatalf("PrepareCartoonBundle failed: %v", err)
	}
	bundleDir, _ := prepRes["bundleDir"].(string)
	if _, err := os.Stat(filepath.Join(bundleDir, "01-style-ref.png")); err != nil {
		t.Fatalf("expected 01-style-ref.png in bundleDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bundleDir, "02-cat-photos.png")); err != nil {
		t.Fatalf("expected 02-cat-photos.png in bundleDir: %v", err)
	}

	// 2. 纯文字画风仅打包 1 张 01-cat-photos.png
	prepTextPayload, _ := json.Marshal(map[string]any{
		"clientId":       "web",
		"catName":        "奶茶",
		"styleRef":       map[string]any{"type": "text-only", "styleText": "吉卜力水彩风"},
		"revealInFinder": false,
		"files": []map[string]any{
			{"name": "p1.png", "dataUrl": photo1},
		},
	})
	prepTextRes, err := ps.Workshop().PrepareCartoonBundle(prepTextPayload)
	if err != nil {
		t.Fatalf("PrepareCartoonBundle text-only failed: %v", err)
	}
	textBundleDir, _ := prepTextRes["bundleDir"].(string)
	if _, err := os.Stat(filepath.Join(textBundleDir, "01-cat-photos.png")); err != nil {
		t.Fatalf("expected 01-cat-photos.png in text-only bundleDir: %v", err)
	}

	// 3. 拖回 2x2 四宫格卡通图 -> 自动切分并合成完整 codex-v2-8x11 (1536x2288)
	quadURL := makeQuad2x2CartoonDataURL(t)
	impPayload, _ := json.Marshal(map[string]any{
		"imageDataUrl": quadURL,
		"catName":      "奶茶",
	})
	impRes, err := ps.Workshop().ImportCartoonResult(impPayload)
	if err != nil {
		t.Fatalf("ImportCartoonResult failed: %v", err)
	}
	if impRes["detectedKind"] != "quad-2x2" {
		t.Fatalf("expected detectedKind=quad-2x2, got %v", impRes["detectedKind"])
	}
	if impRes["layout"] != "codex-v2-8x11" || impRes["cols"] != 8 || impRes["rows"] != 11 {
		t.Fatalf("unexpected import layout metadata: %+v", impRes)
	}
	sessionID, _ := impRes["sessionId"].(string)
	if sessionID == "" {
		t.Fatal("expected non-empty sessionId")
	}

	// 4. Commit 正式入库并验证 SpriteAtlas 识别出拎起三态与 16 方向视线跟随
	commitPayload, _ := json.Marshal(map[string]any{
		"sessionId":   sessionID,
		"packId":      "__new__",
		"packName":    "卡通猫咪组",
		"variantName": "奶茶卡通",
		"asymmetric":  true,
		"activate":    true,
	})
	cPack, cVar, activate, err := ps.Workshop().CommitCartoonSession(commitPayload)
	if err != nil {
		t.Fatalf("CommitCartoonSession failed: %v", err)
	}
	if !activate {
		t.Fatal("expected activate=true")
	}
	_, resolvedVar, committedBytes := ps.ResolveVariant(cPack.ID, cVar.ID)
	atlas := NewSpriteAtlas(resolvedVar, committedBytes)
	if atlas.Cols != 8 || atlas.Rows != 11 || atlas.CellW != 192 || atlas.CellH != 208 {
		t.Fatalf("unexpected committed atlas geometry: %dx%d (%dx%d)", atlas.Cols, atlas.Rows, atlas.CellW, atlas.CellH)
	}
	if !atlas.HasHoldCell || !atlas.HasHoldSwayLeft || !atlas.HasHoldSwayRight || !atlas.HasGazeRows {
		t.Fatalf("expected full hold sway & gaze rows on synthesized 8x11 atlas: hold=%v left=%v right=%v gaze=%v",
			atlas.HasHoldCell, atlas.HasHoldSwayLeft, atlas.HasHoldSwayRight, atlas.HasGazeRows)
	}

	// 5. 单行重绘应用（替换 R04H 拎起 3 帧，同时无损保留 R04 前 5 帧跳跃动作）
	strip3x1 := image.NewNRGBA(image.Rect(0, 0, 576, 208))
	for y := 0; y < 208; y++ {
		for x := 0; x < 576; x++ {
			strip3x1.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	for i := 0; i < 3; i++ {
		drawSyntheticCatFigure(strip3x1, i*192+96, 108, 28, 70, color.NRGBA{200, 110, 48, 255})
	}
	applyRowPayload, _ := json.Marshal(map[string]any{
		"packId":       cPack.ID,
		"variantId":    cVar.ID,
		"row":          4,
		"rowCode":      "R04H",
		"imageDataUrl": encodeTestNRGBADataURL(t, strip3x1),
	})
	rowRes, err := ps.Workshop().ApplyRowRedraw(applyRowPayload)
	if err != nil {
		t.Fatalf("ApplyRowRedraw failed: %v", err)
	}
	if rowRes["updatedFrames"] != 3 {
		t.Fatalf("expected updatedFrames=3 for R04H, got %v", rowRes["updatedFrames"])
	}

	// 6. 单帧微调（nudge）验证
	nudgePayload, _ := json.Marshal(map[string]any{
		"packId":    cPack.ID,
		"variantId": cVar.ID,
		"row":       0,
		"col":       0,
		"action":    "nudge",
		"dx":        4,
		"dy":        -4,
	})
	if err := ps.Workshop().EditFrameCellOrSheet(nudgePayload); err != nil {
		t.Fatalf("EditFrameCellOrSheet nudge failed: %v", err)
	}
}

func TestWorkshopEngineDirectGenerateAuthAndMockSuccess(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_ALLOW_LOCAL_AI_TEST", "1")
	ps := NewPackStore()

	quadURL := makeQuad2x2CartoonDataURL(t)
	quadRawBytes, _, _ := decodeBase64Payload(quadURL)
	quadB64 := base64.StdEncoding.EncodeToString(quadRawBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "valid-test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"` + quadB64 + `"}}]}}]}`))
	}))
	defer srv.Close()

	photo := makeCatOnSolidBgDataURL(t, 160, 160, color.NRGBA{255, 255, 255, 255}, color.NRGBA{210, 125, 55, 255})

	// 错误密钥必须精准返回 401 状态码与 API_AUTH
	badPayload, _ := json.Marshal(map[string]any{
		"provider": "gemini",
		"apiKey":   "wrong-key",
		"baseUrl":  srv.URL + "/v1beta",
		"catName":  "测试猫",
		"files":    []map[string]any{{"name": "c.png", "dataUrl": photo}},
	})
	_, err := ps.Workshop().GenerateCartoon(badPayload)
	if err == nil {
		t.Fatal("expected 401 auth error")
	}
	wsErr, ok := err.(*WorkshopHTTPStatusError)
	if !ok || wsErr.Status != http.StatusUnauthorized || wsErr.Code != "API_AUTH" {
		t.Fatalf("expected 401 API_AUTH WorkshopHTTPStatusError, got %T %v", err, err)
	}

	// 正确密钥直出成功并自动切分四宫格
	goodPayload, _ := json.Marshal(map[string]any{
		"provider": "gemini",
		"apiKey":   "valid-test-key",
		"baseUrl":  srv.URL + "/v1beta",
		"catName":  "测试猫",
		"files":    []map[string]any{{"name": "c.png", "dataUrl": photo}},
	})
	genRes, err := ps.Workshop().GenerateCartoon(goodPayload)
	if err != nil {
		t.Fatalf("GenerateCartoon mock success failed: %v", err)
	}
	if genRes["detectedKind"] != "quad-2x2" || genRes["layout"] != "codex-v2-8x11" {
		t.Fatalf("unexpected generated session metadata: %+v", genRes)
	}
}

func TestCutoutModeBComplexRoomBackground(t *testing.T) {
	// 构造高离散度复杂房景背景（上蓝灰墙面 + 下暖木纹地板，borderP90 >= 22）+ 居中黑猫主体
	room := image.NewNRGBA(image.Rect(0, 0, 180, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 180; x++ {
			if y < 92 {
				room.SetNRGBA(x, y, color.NRGBA{188, 206, 224, 255})
			} else {
				stripe := uint8((x/12)%2) * 18
				room.SetNRGBA(x, y, color.NRGBA{196 - stripe, 148 - stripe, 98 - stripe, 255})
			}
		}
	}
	drawSyntheticCatFigure(room, 90, 98, 38, 46, color.NRGBA{32, 34, 40, 255})
	outBytes, err := SmartCornerCutout(encodeTestNRGBADataURL(t, room))
	if err != nil {
		t.Fatalf("complex room cutout failed: %v", err)
	}
	dec, _, err := image.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("decode room cutout: %v", err)
	}
	cut := weToNRGBA(dec)
	if cut.NRGBAAt(4, 4).A > 20 || cut.NRGBAAt(175, 175).A > 20 {
		t.Fatalf("expected complex room corners to be removed, got tl=%d br=%d", cut.NRGBAAt(4, 4).A, cut.NRGBAAt(175, 175).A)
	}
	if cut.NRGBAAt(90, 98).A < 200 {
		t.Fatalf("expected central cat body to remain opaque, got alpha=%d", cut.NRGBAAt(90, 98).A)
	}
}

func TestWorkshopEngine3BatchStagedFineWorkflow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ps := NewPackStore()

	photo := makeCatOnSolidBgDataURL(t, 160, 160, color.NRGBA{255, 255, 255, 255}, color.NRGBA{210, 128, 52, 255})
	// 第 1 组打包
	b1PrepRaw, _ := json.Marshal(map[string]any{
		"mode": "full", "batchIndex": 1, "batchTotal": 3, "catName": "三批精绘猫",
		"styleRef": map[string]any{"type": "template", "packId": "dahei", "variantId": "dahei"},
		"revealInFinder": false, "files": []map[string]any{{"name": "c.png", "dataUrl": photo}},
	})
	b1Prep, err := ps.Workshop().PrepareCartoonBundle(b1PrepRaw)
	if err != nil {
		t.Fatalf("batch1 prepare failed: %v", err)
	}
	sid, _ := b1Prep["sessionId"].(string)
	if sid == "" || b1Prep["anchorFromBatch1"] != false {
		t.Fatalf("unexpected batch1 prepare result: %+v", b1Prep)
	}

	// 第 1 组导入：左下(向右走)画红褐色，右下(向左走)画深蓝色，验证非对称独立不镜像！
	b1Img := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for i := 0; i < len(b1Img.Pix); i += 4 {
		b1Img.Pix[i], b1Img.Pix[i+1], b1Img.Pix[i+2], b1Img.Pix[i+3] = 255, 255, 255, 255
	}
	drawSyntheticCatFigure(b1Img, 128, 138, 46, 58, color.NRGBA{200, 120, 60, 255}) // front
	drawSyntheticCatFigure(b1Img, 384, 138, 46, 58, color.NRGBA{200, 120, 60, 255}) // blink
	drawSyntheticCatFigure(b1Img, 128, 384, 56, 44, color.NRGBA{210, 60, 50, 255})  // walk right (red)
	drawSyntheticCatFigure(b1Img, 384, 384, 56, 44, color.NRGBA{45, 95, 215, 255})  // walk left (blue)
	b1ImpRaw, _ := json.Marshal(map[string]any{
		"mode": "full", "batchIndex": 1, "batchTotal": 3, "sessionId": sid, "catName": "三批精绘猫",
		"imageDataUrl": encodeTestNRGBADataURL(t, b1Img),
	})
	if _, err := ps.Workshop().ImportCartoonResult(b1ImpRaw); err != nil {
		t.Fatalf("batch1 import failed: %v", err)
	}

	// 第 2 组打包必须自动锁定第 1 组角色基准图！
	b2PrepRaw, _ := json.Marshal(map[string]any{
		"mode": "full", "batchIndex": 2, "batchTotal": 3, "sessionId": sid, "catName": "三批精绘猫",
		"revealInFinder": false,
	})
	b2Prep, err := ps.Workshop().PrepareCartoonBundle(b2PrepRaw)
	if err != nil {
		t.Fatalf("batch2 prepare failed: %v", err)
	}
	if b2Prep["anchorFromBatch1"] != true {
		t.Fatalf("expected anchorFromBatch1=true on batch2, got %+v", b2Prep)
	}
	b2Dir, _ := b2Prep["bundleDir"].(string)
	if _, err := os.Stat(filepath.Join(b2Dir, "01-character-lock.png")); err != nil {
		t.Fatalf("expected 01-character-lock.png in batch2 bundle: %v", err)
	}

	// 导入第 2 组 & 第 3 组
	quadURL := makeQuad2x2CartoonDataURL(t)
	var lastRes map[string]any
	for _, bi := range []int{2, 3} {
		rawImp, _ := json.Marshal(map[string]any{
			"mode": "full", "batchIndex": bi, "batchTotal": 3, "sessionId": sid, "catName": "三批精绘猫",
			"imageDataUrl": quadURL,
		})
		lastRes, err = ps.Workshop().ImportCartoonResult(rawImp)
		if err != nil {
			t.Fatalf("batch %d import failed: %v", bi, err)
		}
	}
	done, _ := lastRes["completedBatches"].([]int)
	if len(done) != 3 || done[0] != 1 || done[1] != 2 || done[2] != 3 {
		t.Fatalf("expected completedBatches=[1 2 3], got %+v", lastRes["completedBatches"])
	}

	// 提交入库并校验 Row 1（红）与 Row 2（蓝）非对称独立像素
	commitRaw, _ := json.Marshal(map[string]any{
		"sessionId": sid, "packId": "__new__", "packName": "精绘组", "variantName": "三批猫", "asymmetric": true, "activate": true,
	})
	p, v, _, err := ps.Workshop().CommitCartoonSession(commitRaw)
	if err != nil {
		t.Fatalf("commit 3-batch session failed: %v", err)
	}
	_, _, sheetRaw := ps.ResolveVariant(p.ID, v.ID)
	im, _, _ := image.Decode(bytes.NewReader(sheetRaw))
	nr := weToNRGBA(im)
	if nr.Bounds().Dx() != 1536 || nr.Bounds().Dy() != 2288 {
		t.Fatalf("expected 1536x2288 8x11 spritesheet, got %dx%d", nr.Bounds().Dx(), nr.Bounds().Dy())
	}
	r1c := nr.NRGBAAt(96, 1*208+120)
	r2c := nr.NRGBAAt(96, 2*208+120)
	if r1c.R <= r1c.B || r2c.B <= r2c.R {
		t.Fatalf("expected asymmetric non-mirrored walk rows (row1 red, row2 blue), got r1=%+v r2=%+v", r1c, r2c)
	}
}
