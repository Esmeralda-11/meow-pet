package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func encodeTestNRGBADataURL(t *testing.T, img *image.NRGBA) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func drawTestCatWithGreenEyes(dst *image.NRGBA, cx, cy, rx, ry int, fur color.NRGBA) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	// 封闭外轮廓 + 猫身填充（物理包裹猫眼，验证外围连通泛洪绝不刺穿绿眼）
	for y := maxInt(0, cy-ry-18); y <= minInt(h-1, cy+ry); y++ {
		for x := maxInt(0, cx-rx); x <= minInt(w-1, cx+rx); x++ {
			dx := float64(x-cx) / float64(maxInt(1, rx))
			dy := float64(y-cy) / float64(maxInt(1, ry))
			if dx*dx+dy*dy <= 1.0 {
				dst.SetNRGBA(x, y, fur)
			}
		}
	}
	// 两只小尖耳
	for dy := 0; dy < 16; dy++ {
		for dx := -dy / 2; dx <= dy/2; dx++ {
			lx, ly := cx-rx/2+dx, cy-ry-14+dy
			rxp, ryp := cx+rx/2+dx, cy-ry-14+dy
			if lx >= 0 && lx < w && ly >= 0 && ly < h {
				dst.SetNRGBA(lx, ly, fur)
			}
			if rxp >= 0 && rxp < w && ryp >= 0 && ryp < h {
				dst.SetNRGBA(rxp, ryp, fur)
			}
		}
	}
	// 鲜绿色猫眼（#00FF00 同色系，但被猫脸封闭包裹，绝不能被穿洞）
	greenEye := color.NRGBA{0, 248, 12, 255}
	for ey := -5; ey <= 5; ey++ {
		for ex := -5; ex <= 5; ex++ {
			if ex*ex+ey*ey <= 25 {
				dst.SetNRGBA(cx-rx/3+ex, cy-ry/4+ey, greenEye)
				dst.SetNRGBA(cx+rx/3+ex, cy-ry/4+ey, greenEye)
			}
		}
	}
}

func makeMessyLivingRoomPhoto(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// 模拟高方差复杂家居杂乱背景：窗帘条纹、书架色块、木地板纹理跳变
			var r, g, b uint8
			switch (x/11 + y/13) % 5 {
			case 0:
				r, g, b = 215, 192, 160
			case 1:
				r, g, b = 58, 92, 134
			case 2:
				r, g, b = 168, 74, 52
			case 3:
				r, g, b = 82, 118, 76
			default:
				r, g, b = 238, 235, 224
			}
			img.SetNRGBA(x, y, color.NRGBA{r, g, b, 255})
		}
	}
	drawTestCatWithGreenEyes(img, w/2, int(float64(h)*0.56), w/4, h/3, color.NRGBA{42, 44, 50, 255})
	return img
}

func TestBgStripAlphaGreenWhiteAndMessyPhoto(t *testing.T) {
	// 1. 自带 Alpha 透明像素立绘直接放行（hadAlpha=true, stripped=false, messy=false）
	alphaCat := image.NewNRGBA(image.Rect(0, 0, 180, 200))
	drawTestCatWithGreenEyes(alphaCat, 90, 112, 46, 58, color.NRGBA{232, 146, 68, 255})
	if !HasAlphaTransparency(alphaCat) {
		t.Fatal("expected HasAlphaTransparency=true for pre-cut transparent cat")
	}
	outAlpha, hadAlpha, stripped, domHex, messy := StripSolidBackground(alphaCat)
	if !hadAlpha || stripped || messy {
		t.Fatalf("unexpected flags on transparent cat: hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	if len(domHex) != 7 || !strings.HasPrefix(domHex, "#") {
		t.Fatalf("unexpected dominantHex: %q", domHex)
	}
	if outAlpha.Bounds().Dx() >= 180 || outAlpha.Bounds().Dy() >= 200 {
		t.Fatalf("expected tight foot-aligned crop on transparent cat, got %dx%d", outAlpha.Bounds().Dx(), outAlpha.Bounds().Dy())
	}

	// 2. 荧光绿幕 #00FF00 去底 + 绿眼猫绝不穿洞
	greenScreen := image.NewNRGBA(image.Rect(0, 0, 200, 220))
	for y := 0; y < 220; y++ {
		for x := 0; x < 200; x++ {
			greenScreen.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	drawTestCatWithGreenEyes(greenScreen, 100, 124, 50, 64, color.NRGBA{46, 48, 56, 255})
	if IsMessyRealPhoto(greenScreen) {
		t.Fatal("green screen must not be flagged as messy photo")
	}
	// 直接在裁剪前验证：绿眼像素原本位于 (100-16, 124-16) = (84, 108)，裁剪后猫脸内部无任何透明空洞
	outGreen, hadAlpha, stripped, _, messy := StripSolidBackground(greenScreen)
	if hadAlpha || !stripped || messy {
		t.Fatalf("unexpected green strip flags: hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	if outGreen.NRGBAAt(0, 0).A != 0 || outGreen.NRGBAAt(outGreen.Bounds().Dx()-1, 0).A != 0 {
		t.Fatal("expected green screen outer corners to be 100% transparent")
	}
	// 验证绿眼像素依然保持 255 不透明与高绿通道（绝未穿洞）
	greenEyePixels := 0
	for y := 0; y < outGreen.Bounds().Dy(); y++ {
		for x := 0; x < outGreen.Bounds().Dx(); x++ {
			c := outGreen.NRGBAAt(x, y)
			if c.A == 255 && c.G > 200 && c.R < 50 && c.B < 50 {
				greenEyePixels++
			}
		}
	}
	if greenEyePixels < 80 {
		t.Fatalf("expected enclosed green cat eyes to stay intact without holes, got only %d green eye pixels", greenEyePixels)
	}

	// 3. 纯白底去底
	whiteBg := image.NewNRGBA(image.Rect(0, 0, 180, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 180; x++ {
			whiteBg.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(whiteBg, 90, 112, 46, 56, color.NRGBA{218, 132, 58, 255})
	outWhite, hadAlpha, stripped, _, messy := StripSolidBackground(whiteBg)
	if hadAlpha || !stripped || messy {
		t.Fatalf("unexpected white strip flags: hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	if outWhite.NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected white background corner to become transparent")
	}
	if outWhite.NRGBAAt(outWhite.Bounds().Dx()/2, outWhite.Bounds().Dy()/2).A < 240 {
		t.Fatal("expected cat body center to remain opaque after white bg strip")
	}

	// 4. 杂乱实拍客厅图触发 messy=true
	messyImg := makeMessyLivingRoomPhoto(220, 220)
	if !IsMessyRealPhoto(messyImg) {
		t.Fatal("expected complex living room photo to be detected by IsMessyRealPhoto")
	}
	_, _, stripped, _, messy = StripSolidBackground(messyImg)
	if !messy || stripped {
		t.Fatalf("expected StripSolidBackground to reject messy photo (messy=%v, stripped=%v)", messy, stripped)
	}
}

func TestPackStoreDaheiAndImportSingleCat(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 1. 兼容内置大黑 8×11 加载
	packs := ps.Packs()
	if len(packs) == 0 {
		t.Fatal("expected at least built-in dahei pack")
	}
	foundDahei := false
	for _, p := range packs {
		if p.ID == "dahei" && len(p.Variants) > 0 && p.Variants[0].Layout == "codex-v2-8x11" {
			foundDahei = true
			_, v, raw := ps.ResolveVariant("dahei", "dahei")
			atlas := NewSpriteAtlas(v, raw)
			if atlas.Cols != 8 || atlas.Rows != 11 {
				t.Fatalf("unexpected dahei atlas cols/rows: %dx%d", atlas.Cols, atlas.Rows)
			}
		}
	}
	if !foundDahei {
		t.Fatal("expected dahei codex-v2-8x11 pack to load properly")
	}

	// 2. ImportSingleCat 纯色绿幕单图入库
	greenCat := image.NewNRGBA(image.Rect(0, 0, 200, 220))
	for y := 0; y < 220; y++ {
		for x := 0; x < 200; x++ {
			greenCat.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	drawTestCatWithGreenEyes(greenCat, 100, 120, 48, 60, color.NRGBA{235, 148, 72, 255})
	pack, variant, err := ps.ImportSingleCat(ImportSingleCatRequest{
		Name:        "橘团子",
		PackName:    "二点零单图组",
		ImageBase64: encodeTestNRGBADataURL(t, greenCat),
		Activate:    true,
	})
	if err != nil {
		t.Fatalf("ImportSingleCat failed: %v", err)
	}
	if variant.Layout != "single-image" || variant.Cols != 1 || variant.Rows != 1 {
		t.Fatalf("expected single-image 1x1 variant, got %+v", variant)
	}
	_, _, storedBytes := ps.ResolveVariant(pack.ID, variant.ID)
	if len(storedBytes) == 0 {
		t.Fatal("expected stored PNG for single-image cat")
	}
	dec, _, err := image.Decode(bytes.NewReader(storedBytes))
	if err != nil {
		t.Fatalf("decode stored single cat: %v", err)
	}
	if toNRGBA(dec).NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected stored single-image cat to have transparent background")
	}

	// 3. 杂乱生活照在 ImportSingleCat 返回 422 messy_photo
	messyURL := encodeTestNRGBADataURL(t, makeMessyLivingRoomPhoto(200, 200))
	_, _, err = ps.ImportSingleCat(ImportSingleCatRequest{
		Name:        "杂乱原照",
		ImageBase64: messyURL,
	})
	if err == nil {
		t.Fatal("expected messy photo error from ImportSingleCat")
	}
	wsErr, ok := err.(*WorkshopHTTPStatusError)
	if !ok || wsErr.Status != 422 || wsErr.Code != "messy_photo" {
		t.Fatalf("expected 422 messy_photo error, got %T %v", err, err)
	}

	// 4. 移动、改名、保底 1 只猫拦截与恢复大黑
	if err := ps.RenamePack(PackManageRequest{PackID: pack.ID, VariantID: variant.ID, VariantName: "超级橘团"}); err != nil {
		t.Fatalf("RenamePack failed: %v", err)
	}
	moved, err := ps.MoveVariant(PackManageRequest{PackID: "dahei", VariantID: "dahei", TargetPackID: pack.ID})
	if err != nil || moved.ToPackID != pack.ID {
		t.Fatalf("MoveVariant failed: %v %+v", err, moved)
	}
	if err := ps.DeleteVariant(PackManageRequest{PackID: pack.ID, VariantID: moved.ToVariantID}); err != nil {
		t.Fatalf("DeleteVariant dahei failed: %v", err)
	}
	if err := ps.DeleteVariant(PackManageRequest{PackID: pack.ID, VariantID: variant.ID}); err == nil {
		t.Fatal("expected last remaining cat deletion to be blocked")
	}
	restored := ps.RestoreDahei()
	hasDaheiAgain := false
	for _, p := range restored {
		if p.ID == "dahei" {
			hasDaheiAgain = true
		}
	}
	if !hasDaheiAgain {
		t.Fatal("expected RestoreDahei to bring back dahei")
	}
	if _, err := os.Stat(filepath.Join(ps.PacksDir, "dahei", "pack.json")); err != nil {
		t.Fatalf("expected dahei pack.json on disk: %v", err)
	}
}

func TestSingleImagePhysicsPerchToyAndDirtyPowerSaver(t *testing.T) {
	catImg := image.NewNRGBA(image.Rect(0, 0, 192, 208))
	drawTestCatWithGreenEyes(catImg, 96, 118, 48, 62, color.NRGBA{230, 140, 65, 255})
	rawPNG, _ := encodePNGBytes(catImg)

	v := PetVariant{
		ID: "single-1", Name: "单图猫", Layout: "single-image",
		FrameWidth: 192, FrameHeight: 208, Cols: 1, Rows: 1,
	}
	atlas := NewSpriteAtlas(v, rawPNG)
	actor := NewCatActor("single-test", false, atlas, 0, 0, 1440, 900, 1.0, 720, false)

	// 1. 深度静止（quiet + roam=off）且同一呼吸阶梯内，dirty 脏标记应自动清零（0Hz 省电跳过重绘）
	now := 100.0
	for i := 0; i < 6; i++ {
		actor.Step(0.01, now+float64(i)*0.01, "off", "quiet")
	}
	if actor.IsVisuallyDirty() {
		t.Fatal("expected stationary idle single-image cat within same breath bucket to clear IsVisuallyDirty() for 0Hz idle power saving")
	}

	// 2. 呼吸缩放范围验证（0.975 ~ 1.025 驱动高度自然起伏）
	actor.ElapsedT = 0.0
	pose0 := actor.CurrentPose(now, "daily")
	actor.ElapsedT = (math.Pi / 2.0) / 2.3
	posePeak := actor.CurrentPose(now, "daily")
	if posePeak.DrawH <= pose0.DrawH {
		t.Fatalf("expected breathing peak DrawH (%d) > base DrawH (%d)", posePeak.DrawH, pose0.DrawH)
	}

	// 3. 活跃窗口顶边寄生吸附
	bar := ActiveWindowTopBar{Valid: true, Left: 300, Right: 1100, TopY: 420}
	actor.SetActiveWindowTopBar(bar, true)
	actor.PointerDown(720, 800, now+1.0)
	actor.PointerMove(700, 315, now+1.05) // 拖拽拎起，阻尼弹簧产生摇摆倾角
	actor.Step(0.04, now+1.09, "free", "daily")
	if actor.State != StateHeld {
		t.Fatalf("expected StateHeld during drag, got %v", actor.State)
	}
	// 松手靠近顶边 (TopY=420)
	_, dispH := actor.DisplaySize()
	releaseHoldY := 420.0 - dispH*(1.0-holdAnchorTopRatio) + 6.0
	actor.HoldX, actor.HoldY = 700, releaseHoldY
	actor.PointerUp(700, releaseHoldY, now+1.15)
	if !actor.OnWindowPerch || math.Abs(actor.Y-420.0) > 1.0 {
		t.Fatalf("expected cat to snap & perch on active window top bar (Y=420), got OnWindowPerch=%v Y=%.1f", actor.OnWindowPerch, actor.Y)
	}

	// 4. 互动逗猫（激光红点追逐）
	actor.ActivateToy("laser", 20, now+2.0)
	if !actor.IsVisuallyDirty() {
		t.Fatal("expected ActivateToy to mark actor visually dirty")
	}
	startX := actor.X
	for i := 0; i < 15; i++ {
		actor.Step(0.04, now+2.0+float64(i)*0.04, "free", "daily")
	}
	poseToy := actor.CurrentPose(now+2.6, "daily")
	if !poseToy.Toy.Active || poseToy.Toy.Kind != "laser" {
		t.Fatalf("expected active laser toy in pose, got %+v", poseToy.Toy)
	}
	if math.Abs(actor.X-startX) < 5.0 {
		t.Fatal("expected cat to sprint and chase the laser dot")
	}
	if FrameIntervalMsForFps(24, true) != 42 || FrameIntervalMsForFps(60, true) != 16 {
		t.Fatal("unexpected frame interval mapping for PowerSaverFps")
	}
}

func TestWorkshopAndBridgeHTTPAPI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")

	ctrl := NewAppController(17999, true)
	defer ctrl.QuitApplication()
	ts := httptest.NewServer(ctrl.bridge)
	defer ts.Close()

	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, body)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out
	}

	// 1. /api/health & /health 均返回 2.0.0 + meow-go-native
	stCode, health := doJSON(http.MethodGet, "/api/health", nil)
	if stCode != 200 || health["version"] != "2.0.0" || health["engine"] != "meow-go-native" {
		t.Fatalf("unexpected /api/health: %d %+v", stCode, health)
	}

	// 2. POST /api/workshop/preview-cat：杂乱照片 422 messy_photo，纯色图 200 返回去底预览
	messyB64 := encodeTestNRGBADataURL(t, makeMessyLivingRoomPhoto(180, 180))
	code422, res422 := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": messyB64})
	if code422 != 422 || res422["code"] != "messy_photo" {
		t.Fatalf("expected 422 messy_photo on preview-cat, got %d %+v", code422, res422)
	}

	whiteCat := image.NewNRGBA(image.Rect(0, 0, 180, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 180; x++ {
			whiteCat.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(whiteCat, 90, 112, 44, 56, color.NRGBA{64, 68, 76, 255})
	whiteB64 := encodeTestNRGBADataURL(t, whiteCat)

	codePrev, resPrev := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": whiteB64})
	if codePrev != 200 || resPrev["ok"] != true || resPrev["bgStripped"] != true || resPrev["previewBase64"] == "" {
		t.Fatalf("unexpected preview-cat response: %d %+v", codePrev, resPrev)
	}

	// 3. POST /api/workshop/import-cat：入库并热切换为当前激活猫
	codeImp, resImp := doJSON(http.MethodPost, "/api/workshop/import-cat", map[string]any{
		"name":        "煤球二号",
		"packName":    "桌面萌宠",
		"imageBase64": whiteB64,
		"activate":    true,
	})
	if codeImp != 200 || resImp["ok"] != true {
		t.Fatalf("unexpected import-cat response: %d %+v", codeImp, resImp)
	}
	_, stateSnap := doJSON(http.MethodGet, "/api/state", nil)
	settingsMap, _ := stateSnap["settings"].(map[string]any)
	if settingsMap["packId"] == "dahei" {
		t.Fatalf("expected import-cat with activate=true to switch active pack, got %+v", settingsMap)
	}
	if settingsMap["powerSaverFps"] != float64(24) || settingsMap["perchOnWindows"] != true {
		t.Fatalf("expected 2.0 companion settings defaults in /api/state, got %+v", settingsMap)
	}

	// 4. POST /api/toy 激光红点 & 喝水催睡提醒配置
	codeToy, resToy := doJSON(http.MethodPost, "/api/toy", map[string]any{"toy": "laser", "durationSec": 25})
	if codeToy != 200 || resToy["ok"] != true {
		t.Fatalf("POST /api/toy failed: %d %+v", codeToy, resToy)
	}
	toyObj, _ := resToy["toy"].(map[string]any)
	if toyObj["kind"] != "laser" {
		t.Fatalf("expected active toy=laser, got %+v", toyObj)
	}

	hyd := 60
	bed := time.Now().Hour()
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{HydrationMinutes: &hyd, BedtimeHour: &bed})
	msg := ctrl.CheckCareReminders(time.Now().Add(61 * time.Minute))
	if !strings.Contains(msg, "喝口温水") {
		t.Fatalf("expected hydration reminder speech bubble, got %q", msg)
	}
	msgBed := ctrl.CheckCareReminders(time.Now())
	if !strings.Contains(msgBed, "休息") {
		t.Fatalf("expected bedtime reminder speech bubble, got %q", msgBed)
	}

	// 5. POST /api/workshop/ai-generate：验证 OpenAI gpt-image-1 自动注入 background="transparent"
	var sawTransparentBg bool
	mockOpenAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		if strings.Contains(string(rawBody), `"background":"transparent"`) || strings.Contains(string(rawBody), "transparent") {
			sawTransparentBg = true
		}
		pngRaw, _ := encodePNGBytes(whiteCat)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngRaw) + `"}]}`))
	}))
	defer mockOpenAI.Close()

	codeAI, resAI := doJSON(http.MethodPost, "/api/workshop/ai-generate", map[string]any{
		"provider": "openai",
		"model":    "gpt-image-1",
		"apiKey":   "sk-test-123",
		"baseUrl":  mockOpenAI.URL,
		"prompt":   "画一只可爱橘猫",
	})
	if codeAI != 200 || resAI["ok"] != true || !sawTransparentBg {
		t.Fatalf("expected ai-generate gpt-image-1 transparent background proxy success: code=%d sawTransparent=%v res=%+v", codeAI, sawTransparentBg, resAI)
	}
}
