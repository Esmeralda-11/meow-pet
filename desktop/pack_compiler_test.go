package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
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

func (ps *PackStore) LoadTestDaheiAtlasHelper(t *testing.T) *SpriteAtlas {
	t.Helper()
	_, v, raw := ps.ResolveVariant("dahei", "dahei")
	if len(raw) == 0 {
		t.Fatal("expected non-empty dahei template sprite bytes")
	}
	return NewSpriteAtlas(v, raw)
}

func makeSolidPoseFixture(bodyW, bodyH, tailLen int, col color.NRGBA) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	x0 := (StandardCellW - bodyW) / 2
	y1 := FootBaselineY
	if y1+tailLen > StandardCellH {
		y1 = StandardCellH - tailLen
	}
	y0 := maxInt(2, y1-bodyH)
	for y := y0; y < y1; y++ {
		for x := x0; x < x0+bodyW; x++ {
			im.SetNRGBA(x, y, col)
		}
	}
	// 细尾巴（宽 3px）低于脚掌垂下，用于验证去尾巴核心掩码不被尾尖拉偏
	for y := y1; y < minInt(StandardCellH, y1+tailLen); y++ {
		for x := x0 + bodyW - 6; x < x0+bodyW-3; x++ {
			if x >= 0 && x < StandardCellW {
				im.SetNRGBA(x, y, col)
			}
		}
	}
	return im
}

func countOpaquePixels(im *image.NRGBA) int {
	if im == nil {
		return 0
	}
	cnt := 0
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] > 20 {
			cnt++
		}
	}
	return cnt
}

func makeSplitColorPoseFixture(bodyW, bodyH int, leftCol, rightCol color.NRGBA) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	x0 := (StandardCellW - bodyW) / 2
	y1 := FootBaselineY
	y0 := maxInt(2, y1-bodyH)
	midX := x0 + bodyW/2
	for y := y0; y < y1; y++ {
		for x := x0; x < x0+bodyW; x++ {
			if x < midX {
				im.SetNRGBA(x, y, leftCol)
			} else {
				im.SetNRGBA(x, y, rightCol)
			}
		}
	}
	return im
}

func fillNRGBARect(img *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// drawSyntheticDoubaoCat 绘制带深炭黑描边、白胸毛、闭合粉鼻头、双腿间封闭玫红镂空、爪底暗玫红投射影及外圈 3px JPEG 玫红染边的测试猫。
func drawSyntheticDoubaoCat(img *image.NRGBA, cx, cy int, bodyCol, bgCol color.NRGBA, addBleedAndShadow bool) {
	outline := color.NRGBA{44, 46, 50, 255}
	whiteFur := color.NRGBA{246, 246, 248, 255}
	pinkNose := color.NRGBA{238, 146, 160, 255}
	darkRoseShadow := color.NRGBA{148, 24, 94, 255}

	if addBleedAndShadow {
		// 爪底与背景直接连通的暗玫红投射影
		fillNRGBARect(img, cx-30, cy+50, cx+30, cy+58, darkRoseShadow)
		// 模拟 4:2:0 JPEG 在外轮廓外侧与描边过渡的 3px 玫红染边
		bleedOuter := color.NRGBA{138, 42, 98, 255}
		bleedMid := color.NRGBA{106, 44, 82, 255}
		bleedWhite := color.NRGBA{242, 186, 218, 255}
		fillNRGBARect(img, cx-39, cy-49, cx+39, cy+51, bleedOuter)
		fillNRGBARect(img, cx-38, cy-48, cx+38, cy+50, bleedMid)
		// 右侧亮白颊毛贴边 3px 染粉
		fillNRGBARect(img, cx+33, cy-18, cx+37, cy+16, bleedWhite)
	}

	// 闭合深炭灰描边主体与双耳
	fillNRGBARect(img, cx-36, cy-46, cx+36, cy+48, outline)
	fillNRGBARect(img, cx-32, cy-60, cx-14, cy-44, outline)
	fillNRGBARect(img, cx+14, cy-60, cx+32, cy-44, outline)
	// 主体毛色填充
	fillNRGBARect(img, cx-32, cy-42, cx+32, cy+44, bodyCol)
	fillNRGBARect(img, cx-29, cy-56, cx-17, cy-44, bodyCol)
	fillNRGBARect(img, cx+17, cy-56, cx+29, cy-44, bodyCol)
	// 胸口与右侧脸颊白毛
	fillNRGBARect(img, cx-18, cy-12, cx+32, cy+22, whiteFur)
	// 闭合轮廓内部的粉鼻头与耳内粉肉（不得被泛洪误伤）
	fillNRGBARect(img, cx-5, cy-24, cx+5, cy-17, pinkNose)
	fillNRGBARect(img, cx-26, cy-53, cx-20, cy-47, pinkNose)
	// 下半身（>= 62% 高度）双腿之间被描边完全包围的封闭玫红底色空洞
	fillNRGBARect(img, cx-8, cy+26, cx+8, cy+44, bgCol)
}

func encodeTestJPEGDataURL(t *testing.T, img image.Image, mimeSubtype string, quality int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return "data:image/" + mimeSubtype + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestReadWorkshopBytesNotHijackedByHomeWorkshop(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmpHome)
	t.Setenv("MEOW_DEV_WORKSHOP", "")

	// 在 ~/.meow-pet/workshop/ 写入旧版 1.0 劫持网页与旧脚本
	legacyDir := filepath.Join(tmpHome, "workshop")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("mkdir legacy workshop: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "index.html"), []byte("<html>LEGACY_1_0_HIJACK_404</html>"), 0o644); err != nil {
		t.Fatalf("write legacy index: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "legacy-v1-only.js"), []byte("window.LEGACY=1;"), 0o644); err != nil {
		t.Fatalf("write legacy script: %v", err)
	}

	ps := NewPackStore()
	data, ok := ps.ReadWorkshopBytes("index.html")
	if !ok || len(data) == 0 {
		t.Fatal("expected ReadWorkshopBytes(index.html) to succeed from embedded or 2.0 repo workshop")
	}
	if strings.Contains(string(data), "LEGACY_1_0_HIJACK_404") {
		t.Fatal("ReadWorkshopBytes was hijacked by ~/.meow-pet/workshop/index.html!")
	}
	if _, okLegacy := ps.ReadWorkshopBytes("legacy-v1-only.js"); okLegacy {
		t.Fatal("ReadWorkshopBytes must never read files from ~/.meow-pet/workshop/")
	}

	// 验证显式开启 MEOW_DEV_WORKSHOP=1 时才读取 RepoRoot/workshop/，关闭时若存在内嵌资源则优先走内嵌资源
	fakeRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeRepo, "workshop"), 0o755); err != nil {
		t.Fatalf("mkdir fakeRepo workshop: %v", err)
	}
	devHTML := "<!doctype html><title>MEOW_DEV_WORKSHOP_ACTIVE</title>"
	if err := os.WriteFile(filepath.Join(fakeRepo, "workshop", "index.html"), []byte(devHTML), 0o644); err != nil {
		t.Fatalf("write dev index: %v", err)
	}
	ps.RepoRoot = fakeRepo

	if hasEmbeddedFile("workshop/index.html") {
		defBytes, defOK := ps.ReadWorkshopBytes("index.html")
		if !defOK || strings.Contains(string(defBytes), "MEOW_DEV_WORKSHOP_ACTIVE") {
			t.Fatal("expected default ReadWorkshopBytes to prioritize embedded workshop over RepoRoot when MEOW_DEV_WORKSHOP!=1")
		}
	}

	t.Setenv("MEOW_DEV_WORKSHOP", "1")
	devBytes, devOK := ps.ReadWorkshopBytes("index.html")
	if !devOK || string(devBytes) != devHTML {
		t.Fatalf("expected MEOW_DEV_WORKSHOP=1 to read RepoRoot/workshop/index.html, got ok=%v body=%q", devOK, string(devBytes))
	}
}

func TestSliceBatch2x2GreenEyesWhiteCatAntiEarClipAndMessy(t *testing.T) {
	// 构造 400×440 荧光绿幕 2×2 四格图：纯白猫 + 鲜绿猫眼（封闭于猫头内），且左上格白猫故意向右画偏越过 50% 中线 (x=200)
	const w, h = 400, 440
	sheet := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sheet.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	whiteFur := color.NRGBA{246, 246, 250, 255}
	// 左上格猫故意偏右：cx=164, rx=46 → 右缘到达 x=210 (> 50% 中线 200)，若按 50% 死切会切掉右耳与右脸！
	// 右侧两只猫位于 cx=306, rx=46 → 左缘 x=260，真实最小投影谷底在 [211..259]（均在 32%..68% 区间内）
	drawTestCatWithGreenEyes(sheet, 164, 126, 46, 56, whiteFur)
	drawTestCatWithGreenEyes(sheet, 306, 126, 46, 56, whiteFur)
	drawTestCatWithGreenEyes(sheet, 110, 344, 46, 56, whiteFur)
	drawTestCatWithGreenEyes(sheet, 306, 344, 46, 56, whiteFur)

	cells, hadAlpha, stripped, messy, domHex := SliceBatch2x2(sheet)
	if hadAlpha || !stripped || messy {
		t.Fatalf("unexpected SliceBatch2x2 flags: hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	if len(domHex) != 7 || !strings.HasPrefix(domHex, "#") {
		t.Fatalf("invalid dominantHex: %q", domHex)
	}

	var widths [4]int
	for i, cell := range cells {
		if cell == nil || cell.Bounds().Dx() != StandardCellW || cell.Bounds().Dy() != StandardCellH {
			t.Fatalf("cell %d expected %dx%d, got %v", i, StandardCellW, StandardCellH, cell.Bounds())
		}
		if cell.NRGBAAt(0, 0).A != 0 || cell.NRGBAAt(StandardCellW-1, 0).A != 0 {
			t.Fatalf("cell %d background corners must be transparent", i)
		}
		bb, ok := findOpaqueBoundsInRect(cell, cell.Bounds(), 20)
		if !ok {
			t.Fatalf("cell %d should contain opaque cat pixels", i)
		}
		widths[i] = bb.Dx()
		// 验证全部脚底基线对齐到 FootBaselineY (200)
		if math.Abs(float64(bb.Max.Y-FootBaselineY)) > 1.0 {
			t.Fatalf("cell %d expected foot baseline aligned at %d, got %d", i, FootBaselineY, bb.Max.Y)
		}
		// 验证每只白猫内部的绿眼睛均未穿洞
		greenEyes := 0
		for y := bb.Min.Y; y < bb.Max.Y; y++ {
			for x := bb.Min.X; x < bb.Max.X; x++ {
				c := cell.NRGBAAt(x, y)
				if c.A == 255 && c.G > 200 && c.R < 50 && c.B < 50 {
					greenEyes++
				}
			}
		}
		if greenEyes < 40 {
			t.Fatalf("cell %d expected enclosed green eyes to remain intact without holes, got %d pixels", i, greenEyes)
		}
	}
	// 防切耳校验：偏右的左上猫 (cell 0) 与正常的右上猫 (cell 1) 紧裁宽度必须完全一致（未被 50% 中线切残）
	if math.Abs(float64(widths[0]-widths[1])) > 2.0 {
		t.Fatalf("expected off-center top-left cat not to be ear-clipped: cell0 width=%d vs cell1 width=%d", widths[0], widths[1])
	}

	// 杂乱实拍生活照必须返回 messy=true
	_, _, _, messyPhoto, _ := SliceBatch2x2(makeMessyLivingRoomPhoto(360, 360))
	if !messyPhoto {
		t.Fatal("expected SliceBatch2x2 to flag messy real photo with messy=true")
	}
}

func TestNormalizePoseCellAndTrayMenu(t *testing.T) {
	// 1. 纯色底任意尺寸单格自动去底并归一化为 192×208 脚底居中透明帧
	greenCell := image.NewNRGBA(image.Rect(0, 0, 240, 260))
	for y := 0; y < 260; y++ {
		for x := 0; x < 240; x++ {
			greenCell.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	drawTestCatWithGreenEyes(greenCell, 120, 150, 52, 66, color.NRGBA{240, 240, 245, 255})
	normCell, err := normalizePoseCell192x208(greenCell)
	if err != nil {
		t.Fatalf("normalizePoseCell192x208 failed: %v", err)
	}
	if normCell.Bounds().Dx() != StandardCellW || normCell.Bounds().Dy() != StandardCellH {
		t.Fatalf("expected 192x208 normalized cell, got %v", normCell.Bounds())
	}
	if normCell.NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected transparent corner after solid background strip")
	}
	normBB, ok := findOpaqueBoundsInRect(normCell, normCell.Bounds(), 20)
	if !ok || math.Abs(float64(normBB.Max.Y-FootBaselineY)) > 1.5 {
		t.Fatalf("expected normalized cell foot aligned to FootBaselineY=%d, got ok=%v maxY=%d", FootBaselineY, ok, normBB.Max.Y)
	}

	// 2. 杂乱生活照返回 422 messy_photo
	if _, err := normalizePoseCell192x208(makeMessyLivingRoomPhoto(220, 220)); err == nil {
		t.Fatal("expected messy photo error from normalizePoseCell192x208")
	}

	// 4. 验证双端统一的 9 项极简纯净状态栏/右键嵌套菜单结构（无猫咪体型、无顶部标题行、无激光玩具项，首项切换猫咪、次项打开猫咪工坊…）
	snap := AppStateSnapshot{
		Settings: DefaultPetSettings(),
		Packs: []PetPack{
			{ID: "my-cats", Name: "我的猫咪", Variants: []PetVariant{{ID: "xueqiu", Name: "雪球"}}},
			{ID: "dahei", Name: "大黑", Variants: []PetVariant{{ID: "dahei", Name: "大黑"}}},
		},
	}
	items := BuildTrayMenuItems(snap)
	var assertNoLegacyMenuText func(list []TrayMenuItem)
	assertNoLegacyMenuText = func(list []TrayMenuItem) {
		for _, it := range list {
			if strings.Contains(it.Title, "猫咪体型") || strings.Contains(it.Title, "喵宠 ·") || strings.Contains(it.Title, "激光") || strings.Contains(it.Title, "毛线球") || strings.Contains(it.Action, "toy") || strings.HasPrefix(it.Action, "scale:") {
				t.Fatalf("menu item must never contain 猫咪体型, legacy header, or toy items: %+v", it)
			}
			if len(it.Submenu) > 0 {
				assertNoLegacyMenuText(it.Submenu)
			}
		}
	}
	assertNoLegacyMenuText(items)

	if len(items) != 9 {
		t.Fatalf("expected 9 refined menu items, got %d: %+v", len(items), items)
	}
	if items[0].Title != "在场猫咪（1 只）" || len(items[0].Submenu) == 0 {
		t.Fatalf("expected item 1 to be 在场猫咪（1 只） with nested submenu, got %+v", items[0])
	}
	if items[1].Title != "打开猫咪工坊…" || items[1].Action != "open_workshop" {
		t.Fatalf("expected item 2 to be 打开猫咪工坊…, got %+v", items[1])
	}
	if !items[2].Sep ||
		items[3].Title != "自由走动" || !items[3].Checked ||
		items[4].Title != "跳上窗口顶边" || !items[4].Checked ||
		items[5].Title != "隐藏桌面猫咪" ||
		items[6].Title != "全部回到桌角" ||
		!items[7].Sep ||
		items[8].Title != "退出 MeowPet" {
		t.Fatalf("unexpected items 3..9: %+v", items[2:])
	}

	// 验证隐藏状态切换文案
	snapHidden := snap
	snapHidden.Settings.PetHidden = true
	itemsHidden := BuildTrayMenuItems(snapHidden)
	if itemsHidden[5].Title != "显示桌面猫咪" {
		t.Fatalf("expected hidden menu state to show 显示桌面猫咪, got %+v", itemsHidden[5])
	}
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
	outGreen, hadAlpha, stripped, _, messy := StripSolidBackground(greenScreen)
	if hadAlpha || !stripped || messy {
		t.Fatalf("unexpected green strip flags: hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	if outGreen.NRGBAAt(0, 0).A != 0 || outGreen.NRGBAAt(outGreen.Bounds().Dx()-1, 0).A != 0 {
		t.Fatal("expected green screen outer corners to be 100% transparent")
	}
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

	// 2. ImportSingleCat 纯色绿幕单图入库：直接合成并落盘为统一 codex-v2-8x11 (1536×2288) 精灵表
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
	if variant.Layout != "sparse-v3" || variant.Cols != 1 || variant.Rows != 1 || variant.FrameWidth != StandardCellW || variant.FrameHeight != StandardCellH ||
		variant.PoseSchema != 3 || !variant.SingleImage || variant.FrameIndex["idle_open"] != 0 || variant.FrameAnchors["idle_open"].FootY <= 0.5 {
		t.Fatalf("expected compact sparse-v3 1x1 variant, got %+v", variant)
	}
	_, _, storedBytes := ps.ResolveVariant(pack.ID, variant.ID)
	if len(storedBytes) == 0 {
		t.Fatal("expected stored PNG for imported cat")
	}
	dec, _, err := image.Decode(bytes.NewReader(storedBytes))
	if err != nil {
		t.Fatalf("decode stored sheet: %v", err)
	}
	if dec.Bounds().Dx() != StandardCellW || dec.Bounds().Dy() != StandardCellH {
		t.Fatalf("expected compact 192x208 sparse-v3 sheet on disk, got %v", dec.Bounds())
	}
	if toNRGBA(dec).NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected stored sparse-v3 sheet to have transparent background")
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

func TestWorkshopBatchSliceRefineCommitAndCatPosesHTTP(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")

	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// 1. batch-slice：杂乱生活照返回 422 messy_photo
	messyB64 := encodeTestNRGBADataURL(t, makeMessyLivingRoomPhoto(260, 260))
	c422, r422 := doJSON(http.MethodPost, "/api/workshop/batch-slice", map[string]any{
		"imageBase64": messyB64,
		"batchIndex":  1,
	})
	if c422 != 422 || r422["code"] != "messy_photo" {
		t.Fatalf("expected 422 messy_photo from batch-slice, got %d %+v", c422, r422)
	}

	// 构造纯白底 2×2 批次图
	batchImg := image.NewNRGBA(image.Rect(0, 0, 400, 440))
	for y := 0; y < 440; y++ {
		for x := 0; x < 400; x++ {
			batchImg.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(batchImg, 100, 124, 44, 54, color.NRGBA{236, 152, 74, 255})
	drawTestCatWithGreenEyes(batchImg, 300, 124, 44, 54, color.NRGBA{236, 152, 74, 255})
	drawTestCatWithGreenEyes(batchImg, 100, 344, 44, 54, color.NRGBA{236, 152, 74, 255})
	drawTestCatWithGreenEyes(batchImg, 300, 344, 44, 54, color.NRGBA{236, 152, 74, 255})
	batchB64 := encodeTestNRGBADataURL(t, batchImg)

	cSlice, rSlice := doJSON(http.MethodPost, "/api/workshop/batch-slice", map[string]any{
		"imageBase64": batchB64,
		"batchIndex":  1,
	})
	if cSlice != 200 || rSlice["ok"] != true || rSlice["bgStripped"] != true {
		t.Fatalf("batch-slice failed: %d %+v", cSlice, rSlice)
	}
	rawCells, _ := rSlice["cells"].([]any)
	if len(rawCells) != 4 {
		t.Fatalf("expected 4 sliced cells, got %d", len(rawCells))
	}
	batch1Frames := make(map[string]string, 4)
	for i, item := range rawCells {
		m, _ := item.(map[string]any)
		key, _ := m["key"].(string)
		prev, _ := m["previewBase64"].(string)
		if !strings.HasPrefix(prev, "data:image/png;base64,") {
			t.Fatalf("cell %d (%s) missing data:image/png;base64, prefix", i, key)
		}
		im, err := decodeNRGBAFromBase64(prev)
		if err != nil || im.Bounds().Dx() != 192 || im.Bounds().Dy() != 208 {
			t.Fatalf("cell %d (%s) expected valid 192x208 PNG: err=%v", i, key, err)
		}
		batch1Frames[key] = prev
	}

	// 2. 已移除的 refine-cell 返回 404；cutout 支持 normalizeCell=true 返回标准 192×208 脚底居中透明帧
	cRemovedRefine, _ := doJSON(http.MethodPost, "/api/workshop/refine-cell", map[string]any{
		"imageBase64": batch1Frames["read"],
	})
	if cRemovedRefine != http.StatusNotFound {
		t.Fatalf("expected removed POST /api/workshop/refine-cell to return 404, got %d", cRemovedRefine)
	}
	greenPaste := image.NewNRGBA(image.Rect(0, 0, 220, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 220; x++ {
			greenPaste.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 255})
		}
	}
	drawTestCatWithGreenEyes(greenPaste, 110, 138, 46, 58, color.NRGBA{236, 152, 74, 255})
	cCut, rCut := doJSON(http.MethodPost, "/api/workshop/cutout", map[string]any{
		"imageBase64":   encodeTestNRGBADataURL(t, greenPaste),
		"normalizeCell": true,
	})
	if cCut != 200 || rCut["ok"] != true || rCut["width"] != float64(StandardCellW) || rCut["height"] != float64(StandardCellH) {
		t.Fatalf("cutout(normalizeCell=true) failed: %d %+v", cCut, rCut)
	}
	refinedPrev, _ := rCut["dataUrl"].(string)
	if !strings.HasPrefix(refinedPrev, "data:image/png;base64,") {
		t.Fatalf("expected data:image/png;base64, prefix from cutout, got %q", refinedPrev)
	}

	// 3. commit-batches：仅提交第 1 批（4 格）直接上桌，验证紧打包 4×1 (768×208) sparse-v3 且未提供张望/拎起帧时不强开假能力
	cCom4, rCom4 := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":     "奶酪团",
		"packId":   "my-cats",
		"packName": "我的猫咪",
		"color":    "#ec984a",
		"activate": true,
		"frames":   batch1Frames,
	})
	if cCom4 != 200 || rCom4["ok"] != true || rCom4["layout"] != "sparse-v3" {
		t.Fatalf("commit-batches (4 frames) failed: %d %+v", cCom4, rCom4)
	}
	catPackID, _ := rCom4["packId"].(string)
	catVarID, _ := rCom4["variantId"].(string)
	_, createdVar, sheetRaw := ctrl.Store().ResolveVariant(catPackID, catVarID)
	sheetDec, _, err := image.Decode(bytes.NewReader(sheetRaw))
	if err != nil || sheetDec.Bounds().Dx() != 4*StandardCellW || sheetDec.Bounds().Dy() != StandardCellH || createdVar.PoseSchema != 3 || len(createdVar.FrameIndex) != 4 || len(createdVar.FrameAnchors) != 4 {
		t.Fatalf("expected 768x208 4-frame sparse-v3 sheet, got err=%v bounds=%v var=%+v", err, sheetDec.Bounds(), createdVar)
	}
	atlas4 := NewSpriteAtlas(createdVar, sheetRaw)
	if !atlas4.HasBlink || !atlas4.HasRead || !atlas4.HasSleep || atlas4.HasCustomHold || atlas4.HasGazeRows || atlas4.HasWalk {
		t.Fatalf("expected 4-frame sparse-v3 commit to declare only blink/read/sleep without fake hold/gaze/walk: %+v", atlas4)
	}

	// 4. commit-batches：补齐全部 12 格原地更新同一只猫，不产生重复角色
	full12Frames := make(map[string]string, 12)
	for _, spec := range AllBatchPoseSpecs {
		full12Frames[spec.Key] = batch1Frames["idle_open"]
	}
	full12Frames["walk_right_0"] = refinedPrev
	cCom12, rCom12 := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":      "奶酪团完全体",
		"packId":    catPackID,
		"variantId": catVarID,
		"activate":  true,
		"frames":    full12Frames,
	})
	if cCom12 != 200 || rCom12["ok"] != true || rCom12["variantId"] != catVarID {
		t.Fatalf("commit-batches (12 frames in-place) failed: %d %+v", cCom12, rCom12)
	}
	poseBackupPath := filepath.Join(ctrl.Store().PacksDir, catPackID, "poses", catVarID, "hold.png")
	if _, err := os.Stat(poseBackupPath); err != nil {
		t.Fatalf("expected lossless pose backup at %s: %v", poseBackupPath, err)
	}

	// 5. GET /api/workshop/cat-poses：验证大黑与新建 12 格猫均可完整提取 12 槽位
	for _, tc := range []struct {
		pid, vid, wantName string
	}{
		{"dahei", "dahei", "大黑"},
		{catPackID, catVarID, "奶酪团完全体"},
	} {
		cPoses, rPoses := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId="+tc.pid+"&variantId="+tc.vid, nil)
		if cPoses != 200 || rPoses["ok"] != true || rPoses["name"] != tc.wantName {
			t.Fatalf("cat-poses(%s/%s) failed: %d %+v", tc.pid, tc.vid, cPoses, rPoses)
		}
		framesMap, _ := rPoses["frames"].(map[string]any)
		if tc.pid == "dahei" {
			if len(framesMap) < 24 {
				t.Fatalf("cat-poses(%s/%s) expected >=24 frames (12 core + expansion), got %d", tc.pid, tc.vid, len(framesMap))
			}
			for _, expKey := range []string{"yarn_0", "gaze_up", "gaze_ur"} {
				if val, _ := framesMap[expKey].(string); !strings.HasPrefix(val, "data:image/png;base64,") {
					t.Fatalf("cat-poses(%s/%s) missing expansion frame %s", tc.pid, tc.vid, expKey)
				}
			}
		} else if len(framesMap) != 12 {
			t.Fatalf("cat-poses(%s/%s) expected 12 frames, got %d", tc.pid, tc.vid, len(framesMap))
		}
		for _, spec := range AllBatchPoseSpecs {
			val, _ := framesMap[spec.Key].(string)
			if !strings.HasPrefix(val, "data:image/png;base64,") {
				t.Fatalf("cat-poses(%s/%s) frame %s missing data URL prefix", tc.pid, tc.vid, spec.Key)
			}
			im, err := decodeNRGBAFromBase64(val)
			if err != nil || im.Bounds().Dx() != 192 || im.Bounds().Dy() != 208 {
				t.Fatalf("cat-poses(%s/%s) frame %s invalid 192x208 PNG: %v", tc.pid, tc.vid, spec.Key, err)
			}
			if countCellOpaquePixels(im) < 6 {
				t.Fatalf("cat-poses(%s/%s) frame %s should not be blank", tc.pid, tc.vid, spec.Key)
			}
		}
	}
}

func TestNormalizeGlobalFeasibleScaleWalkMatchesIdle(t *testing.T) {
	// 复现实测问题：idle_open 占满 185px 高（120×185），横长 walk_right 宽达 180×100
	// 旧算法会把 walk_right 卡死在 172px 宽上限导致身高只有坐姿一半；全局可行因子 globalK 应同步协调两者
	raw := map[string]*image.NRGBA{
		"idle_open":    makeSolidPoseFixture(120, 185, 0, color.NRGBA{40, 42, 48, 255}),
		"idle_blink":   makeSolidPoseFixture(120, 184, 0, color.NRGBA{40, 42, 48, 255}),
		"walk_right_0": makeSolidPoseFixture(180, 100, 0, color.NRGBA{45, 48, 55, 255}),
		"walk_right_1": makeSolidPoseFixture(178, 102, 0, color.NRGBA{45, 48, 55, 255}),
		"walk_right_2": makeSolidPoseFixture(180, 100, 0, color.NRGBA{45, 48, 55, 255}),
		"walk_right_3": makeSolidPoseFixture(176, 101, 0, color.NRGBA{45, 48, 55, 255}),
		"walk_left_0":  makeSolidPoseFixture(179, 101, 0, color.NRGBA{45, 48, 55, 255}),
		"walk_left_1":  makeSolidPoseFixture(177, 100, 0, color.NRGBA{45, 48, 55, 255}),
		"read":         makeSolidPoseFixture(156, 118, 0, color.NRGBA{48, 50, 58, 255}),
		"sleep":        makeSolidPoseFixture(150, 104, 0, color.NRGBA{50, 52, 60, 255}),
		"yarn_0":       makeSolidPoseFixture(142, 134, 0, color.NRGBA{52, 54, 62, 255}),
		"yarn_1":       makeSolidPoseFixture(146, 132, 0, color.NRGBA{52, 54, 62, 255}),
		"jump":         makeSolidPoseFixture(138, 142, 0, color.NRGBA{54, 56, 64, 255}),
		"hold":         makeSolidPoseFixture(102, 168, 0, color.NRGBA{56, 58, 66, 255}),
	}
	normImgs, scales := NormalizeAcrossPoses(raw)

	mIdle := measurePoseCore(normImgs["idle_open"])
	if !mIdle.valid || mIdle.coreH > 140.0 || mIdle.coreH < 105.0 {
		t.Fatalf("expected normalized idle_open coreH balanced in [105, 140] (neither bloated nor crushed), got %.2f (scale=%.4f)",
			mIdle.coreH, scales["idle_open"])
	}

	sWalk0 := scales["walk_right_0"]
	for i := 0; i < 4; i++ {
		k := fmt.Sprintf("walk_right_%d", i)
		if math.Abs(scales[k]-sWalk0) > 1e-9 {
			t.Fatalf("expected uniform intra-group walk_right scale %.6f, got %s=%.6f", sWalk0, k, scales[k])
		}
		mW := measurePoseCore(normImgs[k])
		ratioH := mW.coreH / mIdle.coreH
		ratioSize := mW.coreSize / mIdle.coreSize
		if ratioH < 0.60 || ratioSize < 0.95 || ratioSize > 1.15 {
			t.Fatalf("expected %s balanced with idle (ratioH>=0.60 & coreSize in [0.95,1.15]), got ratioH=%.3f ratioSize=%.3f (walk=%.1f idle=%.1f)",
				k, ratioH, ratioSize, mW.coreH, mIdle.coreH)
		}
		if mW.bbox.Dx() > 186 || mW.bbox.Dy() > 190 {
			t.Fatalf("expected %s bbox within safe frame 184x188, got %dx%d", k, mW.bbox.Dx(), mW.bbox.Dy())
		}
		if math.Abs(mW.coreBottom-float64(FootBaselineY)) > 3.0 {
			t.Fatalf("expected %s coreBottom aligned near FootBaselineY=%d, got %.2f", k, FootBaselineY, mW.coreBottom)
		}
	}
	if math.Abs(scales["yarn_0"]-scales["yarn_1"]) > 1e-9 {
		t.Fatalf("expected yarn_* group median scale consistency, got %.6f vs %.6f", scales["yarn_0"], scales["yarn_1"])
	}
	mJump := measurePoseCore(normImgs["jump"])
	if math.Abs(mJump.coreCY-float64(StandardCellH)*0.5) > 3.0 {
		t.Fatalf("expected jump vertically centered around %.1f, got %.2f", float64(StandardCellH)*0.5, mJump.coreCY)
	}
}

func TestStripSolidBackgroundMagentaAndSageFloorShadow(t *testing.T) {
	// (A) 纯色键 #FF00FF 品红、#00FF00 纯绿、#0066FF 纯蓝抠图 + 边缘去溢色 + 猫身内部绿眼/白肚防镂空
	chromaCases := []struct {
		name string
		bg   color.NRGBA
	}{
		{name: "magenta", bg: color.NRGBA{255, 0, 255, 255}},
		{name: "green", bg: color.NRGBA{0, 255, 0, 255}},
		{name: "blue", bg: color.NRGBA{0, 102, 255, 255}},
	}
	for _, tc := range chromaCases {
		w, h := 140, 140
		src := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				src.SetNRGBA(x, y, tc.bg)
			}
		}
		// 猫身主体（40..100, 32..112）
		for y := 32; y < 112; y++ {
			for x := 40; x < 100; x++ {
				src.SetNRGBA(x, y, color.NRGBA{56, 54, 52, 255})
			}
		}
		// 边缘 1px 模拟抗锯齿混色溢色
		for x := 40; x < 100; x++ {
			mix := color.NRGBA{
				R: uint8((int(tc.bg.R) + 56*2) / 3),
				G: uint8((int(tc.bg.G) + 54*2) / 3),
				B: uint8((int(tc.bg.B) + 52*2) / 3),
				A: 255,
			}
			src.SetNRGBA(x, 32, mix)
		}
		// 内部封闭浅绿猫眼与浅白胸毛（即使接近色键或背景亮度，也严禁被镂空）
		for y := 50; y < 58; y++ {
			for x := 52; x < 60; x++ {
				src.SetNRGBA(x, y, color.NRGBA{80, 215, 95, 255})
			}
			for x := 80; x < 88; x++ {
				src.SetNRGBA(x, y, tc.bg) // 极端情况：内部完全不连通同色块也必须保持 A=255
			}
		}
		work, _, stripped, _, messy := stripSolidBackgroundCanvas(src)
		if !stripped || messy {
			t.Fatalf("%s: expected stripped=true messy=false, got stripped=%v messy=%v", tc.name, stripped, messy)
		}
		if work.NRGBAAt(4, 4).A != 0 {
			t.Fatalf("%s: expected corner background alpha=0, got %d", tc.name, work.NRGBAAt(4, 4).A)
		}
		if work.NRGBAAt(55, 54).A != 255 || work.NRGBAAt(84, 54).A != 255 || work.NRGBAAt(70, 80).A != 255 {
			t.Fatalf("%s: anti-hollowing violated inside cat body: eyeL=%d eyeR=%d belly=%d",
				tc.name, work.NRGBAAt(55, 54).A, work.NRGBAAt(84, 54).A, work.NRGBAAt(70, 80).A)
		}
		edgePx := work.NRGBAAt(70, 32)
		if tc.name == "magenta" && (int(edgePx.R)-int(edgePx.G) > 16 || int(edgePx.B)-int(edgePx.G) > 16) {
			t.Fatalf("magenta edge despill failed, got %+v", edgePx)
		}
	}

	// (B) 浅灰绿摄影棚底 #B8CCB8 + 底部平滑暗绿地面投影清理 + 棕褐/深灰/雪白猫爪零误伤 + 绿猫眼防镂空
	w, h := 160, 160
	sageBg := color.NRGBA{0xB8, 0xCC, 0xB8, 255} // (184, 204, 184)
	sageImg := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sageImg.SetNRGBA(x, y, sageBg)
		}
	}
	// 底部平滑渐变暗绿摄影棚投影（y=114..136, x=34..126）：从外围 (168,188,168) 渐变至核心 (112,130,113)
	// 保持同通道优势 g >= r+2 && g >= b+1、色相一致、亮度 >= 0.42*bgLum、相邻像素差 <= 28
	for y := 112; y <= 138; y++ {
		for x := 30; x <= 130; x++ {
			dx := (float64(x) - 80.0) / 50.0
			dy := (float64(y) - 125.0) / 13.0
			r2 := dx*dx + dy*dy
			if r2 <= 1.0 {
				k := 1.0 - r2                          // 0 (外缘) -> 1 (阴影中心)
				r := uint8(math.Round(184.0 - 70.0*k)) // 184 -> 114
				g := uint8(math.Round(204.0 - 72.0*k)) // 204 -> 132 (g >= r+18)
				b := uint8(math.Round(184.0 - 70.0*k)) // 184 -> 114
				sageImg.SetNRGBA(x, y, color.NRGBA{r, g, b, 255})
			}
		}
	}
	// 猫身（x=48..112, y=36..118）：上半深炭黑毛、两侧棕褐毛（r>=g）、底部白猫爪（x=56..72, 88..104, y=108..122）
	for y := 36; y < 118; y++ {
		for x := 48; x < 112; x++ {
			if x < 60 || x >= 100 {
				sageImg.SetNRGBA(x, y, color.NRGBA{136, 98, 72, 255}) // 棕褐毛 r > g
			} else {
				sageImg.SetNRGBA(x, y, color.NRGBA{44, 45, 50, 255}) // 深炭黑毛
			}
		}
	}
	for y := 108; y <= 122; y++ {
		for x := 56; x <= 72; x++ {
			sageImg.SetNRGBA(x, y, color.NRGBA{242, 240, 236, 255}) // 左白爪 r >= g
		}
		for x := 88; x <= 104; x++ {
			sageImg.SetNRGBA(x, y, color.NRGBA{142, 104, 78, 255}) // 右棕褐爪 r > g
		}
	}
	// 猫头内部浅绿猫眼（x=64..70, y=56..62）
	for y := 56; y <= 62; y++ {
		for x := 64; x <= 70; x++ {
			sageImg.SetNRGBA(x, y, color.NRGBA{156, 192, 158, 255})
		}
	}

	sageWork, _, sageStripped, _, sageMessy := stripSolidBackgroundCanvas(sageImg)
	if !sageStripped || sageMessy {
		t.Fatalf("expected sage background stripped=true messy=false, got stripped=%v messy=%v", sageStripped, sageMessy)
	}
	// 底部暗绿摄影棚地面投影（如 (80, 128) 与 (42, 125)）必须被二次阴影 BFS 干净吸收（A == 0）
	if aCenter, aSide := sageWork.NRGBAAt(80, 128).A, sageWork.NRGBAAt(42, 125).A; aCenter != 0 || aSide != 0 {
		t.Fatalf("expected sage floor cast shadow to be stripped to alpha=0, got center=%d side=%d", aCenter, aSide)
	}
	// 白猫爪、棕褐猫爪、棕褐侧毛与内部浅绿猫眼严禁被误删或镂空（内部像素严格 A == 255）
	if sageWork.NRGBAAt(64, 115).A != 255 || sageWork.NRGBAAt(96, 115).A != 255 {
		t.Fatalf("expected white & brown cat paws intact (A=255), got white=%d brown=%d",
			sageWork.NRGBAAt(64, 115).A, sageWork.NRGBAAt(96, 115).A)
	}
	if sageWork.NRGBAAt(54, 80).A != 255 || sageWork.NRGBAAt(67, 59).A != 255 {
		t.Fatalf("expected brown fur & internal green eye strictly A=255, got fur=%d eye=%d",
			sageWork.NRGBAAt(54, 80).A, sageWork.NRGBAAt(67, 59).A)
	}
}

func TestCommitBatchesAcceptsFrontendObjectArrayAndStringArrayPoses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17994, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17994, ctrl)

	postCommit := func(payload map[string]any) (int, map[string]any) {
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/workshop/commit-batches", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	cellDataURL := encodeTestNRGBADataURL(t, makeSolidPoseFixture(110, 145, 0, color.NRGBA{52, 56, 62, 255}))

	// 1) 全量 32 格（12 核心 + 20 扩展，含第 8 批完整跳跃 4 格）同时携带 frames 字典 + poses 对象数组
	wantTotal := len(AllBatchPoseSpecs) + len(OptionalBatchPoseSpecs)
	framesAll := make(map[string]string, wantTotal)
	posesObjAll := make([]map[string]string, 0, wantTotal)
	for _, spec := range AllBatchPoseSpecs {
		framesAll[spec.Key] = cellDataURL
		posesObjAll = append(posesObjAll, map[string]string{"key": spec.Key, "imageBase64": cellDataURL})
	}
	for _, spec := range OptionalBatchPoseSpecs {
		framesAll[spec.Key] = cellDataURL
		posesObjAll = append(posesObjAll, map[string]string{"key": spec.Key, "imageBase64": cellDataURL})
	}
	code1, res1 := postCommit(map[string]any{
		"packId":      "my-cats",
		"packName":    "我的猫咪",
		"variantId":   "",
		"name":        "测试小猫",
		"variantName": "测试小猫",
		"color":       "#5A6B5C",
		"activate":    true,
		"frames":      framesAll,
		"poses":       posesObjAll,
	})
	if code1 != http.StatusOK || res1["ok"] != true {
		t.Fatalf("case 1 (%d frames + poses object array) failed: code=%d res=%+v", wantTotal, code1, res1)
	}
	v1, _ := res1["variant"].(map[string]any)
	v1ID, _ := v1["id"].(string)
	read1, err := ctrl.Store().ReadCatPoses("my-cats", v1ID)
	if err != nil || !read1.OK || len(read1.Frames) != wantTotal {
		t.Fatalf("case 1 expected %d saved poses, err=%v count=%d", wantTotal, err, len(read1.Frames))
	}

	// 2) 仅传 poses 对象数组（不传 frames）
	code2, res2 := postCommit(map[string]any{
		"packId":   "my-cats",
		"name":     "对象数组猫",
		"color":    "#5A6B5C",
		"activate": false,
		"poses": []map[string]string{
			{"key": "idle_open", "imageBase64": cellDataURL},
			{"key": "yarn_0", "imageBase64": cellDataURL},
		},
	})
	if code2 != http.StatusOK || res2["ok"] != true {
		t.Fatalf("case 2 (poses object array only) failed: code=%d res=%+v", code2, res2)
	}

	// 3) 兼容旧字符串数组 poses（不传 frames）
	code3, res3 := postCommit(map[string]any{
		"packId":   "my-cats",
		"name":     "字符串数组猫",
		"color":    "#5A6B5C",
		"activate": false,
		"poses":    []string{cellDataURL, cellDataURL},
	})
	if code3 != http.StatusOK || res3["ok"] != true {
		t.Fatalf("case 3 (legacy poses string array only) failed: code=%d res=%+v", code3, res3)
	}
}

func TestStage2Batch8FullJumpEncodeExtractAndRoundTrip(t *testing.T) {
	// 1) 核对第 8 批共享契约：BatchIndex=8，NormalizeBatchIndex 扩为 1..8，4 格 key/slot/label 100% 对齐新 v2 规格
	if NormalizeBatchIndex(0) != 1 || NormalizeBatchIndex(8) != 8 || NormalizeBatchIndex(99) != 8 {
		t.Fatalf("unexpected NormalizeBatchIndex range: 0->%d 8->%d 99->%d", NormalizeBatchIndex(0), NormalizeBatchIndex(8), NormalizeBatchIndex(99))
	}
	specs8, norm8 := BatchPoseSpecsForIndex(8)
	if norm8 != 8 {
		t.Fatalf("expected BatchPoseSpecsForIndex(8) norm=8, got %d", norm8)
	}
	wantSpecs8 := [4]BatchPoseSpec{
		{BatchIndex: 8, Slot: "左上", Key: "jump_rise", Label: "起跳上升"},
		{BatchIndex: 8, Slot: "右上", Key: "jump_apex", Label: "空中滞空"},
		{BatchIndex: 8, Slot: "左下", Key: "jump_fall", Label: "优雅扑落"},
		{BatchIndex: 8, Slot: "右下", Key: "jump_land", Label: "稳健落地"},
	}
	if specs8 != wantSpecs8 {
		t.Fatalf("Batch 8 contract mismatch:\ngot:  %+v\nwant: %+v", specs8, wantSpecs8)
	}

	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17993, true)
	defer ctrl.QuitApplication()

	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// 2) POST /api/workshop/batch-slice 切分第 8 批 2×2 四格图（左上红 jump_crouch、右上绿 jump_right、左下蓝 jump_left、右下紫 jump_land）
	batch8Sheet := image.NewNRGBA(image.Rect(0, 0, 400, 440))
	for y := 0; y < 440; y++ {
		for x := 0; x < 400; x++ {
			batch8Sheet.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(batch8Sheet, 100, 130, 46, 52, color.NRGBA{220, 68, 55, 255})  // jump_crouch
	drawTestCatWithGreenEyes(batch8Sheet, 300, 122, 44, 54, color.NRGBA{46, 182, 108, 255}) // jump_right
	drawTestCatWithGreenEyes(batch8Sheet, 100, 340, 50, 52, color.NRGBA{52, 118, 224, 255}) // jump_left
	drawTestCatWithGreenEyes(batch8Sheet, 300, 344, 48, 50, color.NRGBA{178, 72, 198, 255}) // jump_land

	cSlice8, rSlice8 := doJSON(http.MethodPost, "/api/workshop/batch-slice", map[string]any{
		"imageBase64": encodeTestNRGBADataURL(t, batch8Sheet),
		"batchIndex":  8,
	})
	if cSlice8 != 200 || rSlice8["ok"] != true || rSlice8["batchIndex"] != float64(8) {
		t.Fatalf("batch-slice batchIndex=8 failed: %d %+v", cSlice8, rSlice8)
	}
	slicedCells, _ := rSlice8["cells"].([]any)
	if len(slicedCells) != 4 {
		t.Fatalf("expected 4 cells from batchIndex=8, got %d", len(slicedCells))
	}
	framesCommit := make(map[string]string, 16)
	coreCellURL := encodeTestNRGBADataURL(t, makeSolidPoseFixture(92, 134, 0, color.NRGBA{72, 76, 84, 255}))
	for _, spec := range AllBatchPoseSpecs {
		framesCommit[spec.Key] = coreCellURL
	}
	framesCommit["jump"] = encodeTestNRGBADataURL(t, makeSolidPoseFixture(132, 116, 0, color.NRGBA{240, 180, 40, 255}))
	framesCommit["hold"] = encodeTestNRGBADataURL(t, makeSolidPoseFixture(86, 152, 0, color.NRGBA{90, 140, 160, 255}))
	for i, rawCell := range slicedCells {
		m, _ := rawCell.(map[string]any)
		if m["key"] != wantSpecs8[i].Key || m["slot"] != wantSpecs8[i].Slot || m["label"] != wantSpecs8[i].Label {
			t.Fatalf("batch 8 cell %d metadata mismatch: got %+v want %+v", i, m, wantSpecs8[i])
		}
		durl, _ := m["previewBase64"].(string)
		framesCommit[wantSpecs8[i].Key] = durl
	}

	// 3) 先验证未传第 8 批时：JumpFrames==0，FrontJump==true，DirectionalJump==false，且 Row 4 (4,1) 与 (4,2) 均放入核心纯正面 jump
	coreOnly := make(map[string]string, 12)
	for _, spec := range AllBatchPoseSpecs {
		coreOnly[spec.Key] = framesCommit[spec.Key]
	}
	cCore, rCore := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":      "核心十二格猫",
		"packId":    "jump-test-pack",
		"variantId": "core12-cat",
		"frames":    coreOnly,
	})
	if cCore != 200 || rCore["ok"] != true {
		t.Fatalf("commit core12 failed: %d %+v", cCore, rCore)
	}
	_, coreVar, coreRaw := ctrl.Store().ResolveVariant("jump-test-pack", "core12-cat")
	if coreVar.JumpFrames != 0 || !coreVar.FrontJump || coreVar.DirectionalJump {
		t.Fatalf("expected core12 cat JumpFrames==0 FrontJump==true DirectionalJump==false, got %+v", coreVar)
	}
	coreSheetDec, _, err := image.Decode(bytes.NewReader(coreRaw))
	if err != nil {
		t.Fatalf("decode core12 sheet: %v", err)
	}
	coreSheet := toNRGBA(coreSheetDec)
	coreAtlas := NewSpriteAtlas(coreVar, coreRaw)
	pr41, pc41, _ := coreAtlas.ResolvePhysicalCell(4, 1)
	pr42, pc42, _ := coreAtlas.ResolvePhysicalCell(4, 2)
	px41Core := coreSheet.NRGBAAt(pc41*StandardCellW+StandardCellW/2, pr41*StandardCellH+StandardCellH/2)
	px42Core := coreSheet.NRGBAAt(pc42*StandardCellW+StandardCellW/2, pr42*StandardCellH+StandardCellH/2)
	if px41Core.R < 200 || px42Core.R < 200 {
		t.Fatalf("expected (4,1) and (4,2) to hold core pure-front jump (gold R>200), got (4,1)=%+v (4,2)=%+v", px41Core, px42Core)
	}

	// 4) 提交核心 12 格 + 第 8 批 4 格：紧打包为 8×2 (1536×416) sparse-v3，JumpFrames==4，DirectionalJump==false，FrontJump==false（支持流畅四段弧线镜像）
	cFull, rFull := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":      "完整跳跃猫",
		"packId":    "jump-test-pack",
		"variantId": "fulljump-cat",
		"frames":    framesCommit,
	})
	if cFull != 200 || rFull["ok"] != true {
		t.Fatalf("commit fulljump failed: %d %+v", cFull, rFull)
	}
	_, fullVar, fullRaw := ctrl.Store().ResolveVariant("jump-test-pack", "fulljump-cat")
	if fullVar.Layout != "sparse-v3" || fullVar.PoseSchema != 3 || fullVar.JumpFrames != 4 || fullVar.DirectionalJump || fullVar.FrontJump ||
		fullVar.Cols != 8 || fullVar.Rows != 2 || fullVar.FrameWidth != 192 || fullVar.FrameHeight != 208 || len(fullVar.FrameIndex) != 16 {
		t.Fatalf("unexpected fulljump variant metadata: %+v", fullVar)
	}
	fullSheetDec, _, err := image.Decode(bytes.NewReader(fullRaw))
	if err != nil || fullSheetDec.Bounds().Dx() != 1536 || fullSheetDec.Bounds().Dy() != 416 {
		t.Fatalf("expected strict 1536x416 8x2 sparse-v3 sheet, err=%v bounds=%v", err, fullSheetDec.Bounds())
	}
	fullSheet := toNRGBA(fullSheetDec)
	fullAtlas := NewSpriteAtlas(fullVar, fullRaw)
	if !fullAtlas.HasCustomHold || !fullAtlas.HasFullJump {
		t.Fatalf("expected fulljump sparse-v3 atlas HasCustomHold && HasFullJump: %+v", fullAtlas)
	}
	hpr, hpc, _ := fullAtlas.ResolvePhysicalCell(4, 5)
	holdCell := extractNormalizedSheetCell(fullSheet, fullVar.Cols, fullVar.Rows, hpr, hpc, false)
	if countCellOpaquePixels(holdCell) < 20 {
		t.Fatalf("expected Row 4 Col 5 hold cell intact via physical (%d,%d), got empty", hpr, hpc)
	}

	// 5) GET /api/workshop/cat-poses 回显校验（含磁盘 poses/ 备份读取 + 删除 poses/ 后从精灵表 Row 4 无损反解）
	cPoses1, rPoses1 := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId=jump-test-pack&variantId=fulljump-cat", nil)
	if cPoses1 != 200 || rPoses1["ok"] != true {
		t.Fatalf("cat-poses (with poses backup) failed: %d %+v", cPoses1, rPoses1)
	}
	framesMap1, _ := rPoses1["frames"].(map[string]any)
	for _, jk := range []string{"jump_rise", "jump_apex", "jump_fall", "jump_land"} {
		if v, _ := framesMap1[jk].(string); !strings.HasPrefix(v, "data:image/png;base64,") {
			t.Fatalf("expected %s in cat-poses response", jk)
		}
	}

	// 删除磁盘 poses/fulljump-cat 目录，强制走 extractPosesFromSheet 从 (4,0)/(4,1)/(4,2)/(4,3)/(4,4) 无损反解
	posesBackupDir := filepath.Join(ctrl.Store().PacksDir, "jump-test-pack", "poses", "fulljump-cat")
	if err := os.RemoveAll(posesBackupDir); err != nil {
		t.Fatalf("remove poses backup dir: %v", err)
	}
	cPoses2, rPoses2 := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId=jump-test-pack&variantId=fulljump-cat", nil)
	if cPoses2 != 200 || rPoses2["ok"] != true {
		t.Fatalf("cat-poses (sheet extraction fallback) failed: %d %+v", cPoses2, rPoses2)
	}
	framesMap2, _ := rPoses2["frames"].(map[string]any)
	dominantSample := func(key string) color.NRGBA {
		rawStr, _ := framesMap2[key].(string)
		im, err := decodeNRGBAFromBase64(rawStr)
		if err != nil {
			t.Fatalf("decode extracted %s: %v", key, err)
		}
		m := measurePoseCore(im)
		if !m.valid {
			t.Fatalf("expected valid core in extracted %s", key)
		}
		return im.NRGBAAt(int(math.Round(m.coreCX)), int(math.Round(m.coreCY))+10)
	}
	cCoreJump := dominantSample("jump")
	cRise := dominantSample("jump_rise")
	cApex := dominantSample("jump_apex")
	cFall := dominantSample("jump_fall")
	cLand := dominantSample("jump_land")
	if !(cCoreJump.R > 200 && cCoreJump.G > 140) || !(cRise.R > 180 && cRise.G < 110) || !(cApex.G > 140 && cApex.R < 100) || !(cFall.B > 180 && cFall.R < 100) || !(cLand.R > 140 && cLand.B > 150) {
		t.Fatalf("sheet-extracted Batch 8 colors mismatch: jump=%+v rise=%+v apex=%+v fall=%+v land=%+v", cCoreJump, cRise, cApex, cFall, cLand)
	}
}

func TestStage2UnifiedCanonicalIdleSizeAcrossAllWorkshopPaths(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17990, true)
	defer ctrl.QuitApplication()

	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// 构造三组对比输入：偏小透明立绘（正常比例）、520×560 纯白底大立绘（正常比例）、高尖耳立绘（验证 safeH=188 防裁切上限）
	smallNormal := makeSolidPoseFixture(54, 86, 0, color.NRGBA{232, 146, 68, 255})

	bigWhiteBg := image.NewNRGBA(image.Rect(0, 0, 520, 560))
	for y := 0; y < 560; y++ {
		for x := 0; x < 520; x++ {
			bigWhiteBg.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(bigWhiteBg, 260, 330, 136, 168, color.NRGBA{64, 70, 82, 255})

	tallEarSmall := image.NewNRGBA(image.Rect(0, 0, 192, 208))
	drawTestCatWithGreenEyes(tallEarSmall, 96, 148, 30, 38, color.NRGBA{198, 128, 72, 255})

	smallURL := encodeTestNRGBADataURL(t, smallNormal)
	bigURL := encodeTestNRGBADataURL(t, bigWhiteBg)
	tallEarURL := encodeTestNRGBADataURL(t, tallEarSmall)

	// 1) /api/workshop/normalize-poses 兼容单张 frames 字典、单张 poses 数组、多张含第 8 批完整跳跃帧
	cNorm1Dict, rNorm1Dict := doJSON(http.MethodPost, "/api/workshop/normalize-poses", map[string]any{
		"frames": map[string]string{"idle_open": smallURL},
	})
	if cNorm1Dict != 200 || rNorm1Dict["ok"] != true {
		t.Fatalf("normalize-poses 1-frame dict failed: %d %+v", cNorm1Dict, rNorm1Dict)
	}
	normFrames1, _ := rNorm1Dict["frames"].(map[string]any)
	normScales1, _ := rNorm1Dict["scales"].(map[string]any)
	if sc1, _ := normScales1["idle_open"].(float64); sc1 <= 1.25 {
		t.Fatalf("expected undersized single idle_open to scale up (>1.25), got %.4f", sc1)
	}
	imNorm1, err := decodeNRGBAFromBase64(normFrames1["idle_open"].(string))
	if err != nil {
		t.Fatalf("decode normalized single idle_open: %v", err)
	}
	mNorm1 := measurePoseCore(imNorm1)
	if math.Abs(mNorm1.coreH-CanonicalIdleCoreH) > 2.5 {
		t.Fatalf("expected 1-frame normalize-poses coreH near CanonicalIdleCoreH=%.1f, got %.2f", CanonicalIdleCoreH, mNorm1.coreH)
	}

	// 验证 jump_land 脚底对齐 FootBaselineY，jump / jump_rise / jump_apex / jump_fall（及旧键 jump_hop / jump_leap）腾空垂直居中
	cNormJump, rNormJump := doJSON(http.MethodPost, "/api/workshop/normalize-poses", map[string]any{
		"poses": []map[string]string{
			{"key": "idle_open", "imageBase64": bigURL},
			{"key": "jump", "imageBase64": smallURL},
			{"key": "jump_rise", "imageBase64": smallURL},
			{"key": "jump_apex", "imageBase64": smallURL},
			{"key": "jump_fall", "imageBase64": smallURL},
			{"key": "jump_hop", "imageBase64": smallURL},
			{"key": "jump_leap", "imageBase64": smallURL},
			{"key": "jump_land", "imageBase64": smallURL},
		},
	})
	if cNormJump != 200 || rNormJump["ok"] != true {
		t.Fatalf("normalize-poses jump poses failed: %d %+v", cNormJump, rNormJump)
	}
	jumpFramesOut, _ := rNormJump["frames"].(map[string]any)
	for _, groundedKey := range []string{"jump_land"} {
		imG, _ := decodeNRGBAFromBase64(jumpFramesOut[groundedKey].(string))
		mG := measurePoseCore(imG)
		if !mG.valid || math.Abs(mG.coreBottom-float64(FootBaselineY)) > 3.0 {
			t.Fatalf("expected %s foot-aligned to FootBaselineY=%d, got coreBottom=%.2f", groundedKey, FootBaselineY, mG.coreBottom)
		}
	}
	for _, airKey := range []string{"jump", "jump_rise", "jump_apex", "jump_fall", "jump_hop", "jump_leap"} {
		imA, _ := decodeNRGBAFromBase64(jumpFramesOut[airKey].(string))
		mA := measurePoseCore(imA)
		if !mA.valid || math.Abs(mA.coreCY-float64(StandardCellH)*0.5) > 3.5 {
			t.Fatalf("expected %s airborne-centered around %.1f, got coreCY=%.2f", airKey, float64(StandardCellH)*0.5, mA.coreCY)
		}
	}

	// 2) 验证单图预览 /api/workshop/preview-cat、30 秒单图速成 ImportSingleCat 与 12 格精绘 CommitBatchesCat 导出的端坐核心高度完全一致！
	measureStoredIdleCore := func(packID, varID string) poseCoreMetric {
		_, storedVar, raw := ctrl.Store().ResolveVariant(packID, varID)
		dec, _, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			t.Fatalf("decode sheet %s/%s: %v", packID, varID, derr)
		}
		cell00 := extractNormalizedSheetCell(toNRGBA(dec), max(1, storedVar.Cols), max(1, storedVar.Rows), 0, 0, false)
		m := measurePoseCore(cell00)
		if !m.valid {
			t.Fatalf("invalid cell(0,0) core on %s/%s", packID, varID)
		}
		return m
	}

	for idx, tc := range []struct {
		srcURL       string
		expectCanonH bool
	}{
		{srcURL: smallURL, expectCanonH: true},
		{srcURL: bigURL, expectCanonH: true},
		{srcURL: tallEarURL, expectCanonH: false}, // 尖耳触及 safeH=188 防裁切顶盖，仍须 4 路所见即所得完全一致
	} {
		cPrev, rPrev := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": tc.srcURL})
		if cPrev != 200 || rPrev["ok"] != true {
			t.Fatalf("case %d preview-cat failed: %d %+v", idx, cPrev, rPrev)
		}
		prevURL, _ := rPrev["previewUrl"].(string)
		prevIm, err := decodeNRGBAFromBase64(prevURL)
		if err != nil {
			t.Fatalf("case %d decode previewUrl: %v", idx, err)
		}
		mPrev := measurePoseCore(prevIm)
		hPreview := mPrev.coreH

		singlePack, singleVar, err := ctrl.Store().ImportSingleCat(ImportSingleCatRequest{
			Name:        fmt.Sprintf("单图速成-%d", idx),
			PackID:      "size-align-pack",
			VariantID:   fmt.Sprintf("single-%d", idx),
			ImageBase64: tc.srcURL,
		})
		if err != nil {
			t.Fatalf("case %d ImportSingleCat(raw) failed: %v", idx, err)
		}
		mSingleRaw := measureStoredIdleCore(singlePack.ID, singleVar.ID)
		hSingleRaw := mSingleRaw.coreH

		prevPack, prevVar, err := ctrl.Store().ImportSingleCat(ImportSingleCatRequest{
			Name:        fmt.Sprintf("预览入库-%d", idx),
			PackID:      "size-align-pack",
			VariantID:   fmt.Sprintf("single-prev-%d", idx),
			ImageBase64: prevURL,
		})
		if err != nil {
			t.Fatalf("case %d ImportSingleCat(previewUrl) failed: %v", idx, err)
		}
		mSinglePrev := measureStoredIdleCore(prevPack.ID, prevVar.ID)
		hSinglePrev := mSinglePrev.coreH

		frames12 := make(map[string]string, 12)
		for _, spec := range AllBatchPoseSpecs {
			frames12[spec.Key] = tc.srcURL
		}
		batchPack, batchVar, err := ctrl.Store().CommitBatchesCat(CommitBatchesRequest{
			Name:      fmt.Sprintf("十二格精绘-%d", idx),
			PackID:    "size-align-pack",
			VariantID: fmt.Sprintf("batch12-%d", idx),
			Frames:    frames12,
		})
		if err != nil {
			t.Fatalf("case %d CommitBatchesCat failed: %v", idx, err)
		}
		mBatch12 := measureStoredIdleCore(batchPack.ID, batchVar.ID)
		hBatch12 := mBatch12.coreH

		for label, mGot := range map[string]poseCoreMetric{
			"preview-cat":          mPrev,
			"ImportSingleCat(raw)": mSingleRaw,
			"ImportSingleCat(prv)": mSinglePrev,
			"CommitBatchesCat":     mBatch12,
		} {
			if mGot.bbox.Dx() > 186 || mGot.bbox.Dy() > 190 {
				t.Fatalf("case %d %s exceeded safeW=184/safeH=188 anti-clipping bounds: %dx%d", idx, label, mGot.bbox.Dx(), mGot.bbox.Dy())
			}
			if tc.expectCanonH && math.Abs(mGot.coreH-CanonicalIdleCoreH) > 2.5 {
				t.Fatalf("case %d %s expected idle_open coreH near CanonicalIdleCoreH=%.1f (±2.5px), got %.2f", idx, label, CanonicalIdleCoreH, mGot.coreH)
			}
		}
		if math.Abs(hSingleRaw-hBatch12) > 2.0 || math.Abs(hSinglePrev-hBatch12) > 2.0 || math.Abs(hPreview-hSinglePrev) > 2.0 {
			t.Fatalf("case %d expected WYSIWYG size parity across preview(%.2f), singleRaw(%.2f), singlePrev(%.2f), batch12(%.2f)",
				idx, hPreview, hSingleRaw, hSinglePrev, hBatch12)
		}
	}
}

func TestMagentaInteriorHoleStrippedAndPinkNosePreserved(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 120))
	mag := color.NRGBA{255, 0, 255, 255}
	fur := color.NRGBA{46, 38, 34, 255}
	nose := color.NRGBA{236, 146, 158, 255}
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			img.SetNRGBA(x, y, mag)
		}
	}
	// 闭合猫身 + 腿环（x=25..95, y=20..100）
	for y := 20; y <= 100; y++ {
		for x := 25; x <= 95; x++ {
			img.SetNRGBA(x, y, fur)
		}
	}
	// 腿间封闭品红空洞（x=50..66, y=76..90，完全被猫毛包围）
	for y := 76; y <= 90; y++ {
		for x := 50; x <= 66; x++ {
			img.SetNRGBA(x, y, mag)
		}
	}
	// 粉色鼻头（x=54..62, y=42..48）
	for y := 42; y <= 48; y++ {
		for x := 54; x <= 62; x++ {
			img.SetNRGBA(x, y, nose)
		}
	}

	work, _, stripped, _, messy := stripSolidBackgroundCanvas(img)
	if !stripped || messy {
		t.Fatalf("expected stripped=true messy=false, got stripped=%v messy=%v", stripped, messy)
	}
	if a := work.NRGBAAt(58, 83).A; a != 0 {
		t.Fatalf("expected enclosed magenta leg-gap hole stripped to A=0, got A=%d", a)
	}
	if a := work.NRGBAAt(58, 45).A; a != 255 {
		t.Fatalf("expected pink nose preserved intact (A=255), got A=%d", a)
	}
}

func TestSliceBatchGrid4x2AirborneLiftAnd8FrameRoundtrip(t *testing.T) {
	// 构造 16:9 4×2 纯品红底八格追蝶精灵图，其中第 3/4 格相对同排基线抬起模拟腾空，并带游离明黄小蝴蝶
	const sheetW, sheetH = 800, 450
	sheet := image.NewNRGBA(image.Rect(0, 0, sheetW, sheetH))
	mag := color.NRGBA{255, 0, 255, 255}
	fur := color.NRGBA{48, 42, 38, 255}
	bf := color.NRGBA{255, 224, 52, 255}
	for y := 0; y < sheetH; y++ {
		for x := 0; x < sheetW; x++ {
			sheet.SetNRGBA(x, y, mag)
		}
	}
	lifts := [8]int{0, 0, 10, 28, 24, 0, 8, 0}
	for ry := 0; ry < 2; ry++ {
		for cx := 0; cx < 4; cx++ {
			idx := ry*4 + cx
			ox, oy := cx*200, ry*225
			bot := oy + 188 - lifts[idx]
			for y := bot - 90; y < bot; y++ {
				for x := ox + 36; x < ox+136; x++ {
					sheet.SetNRGBA(x, y, fur)
				}
			}
			// 右侧游离明黄小蝴蝶（不与猫身连通）
			for y := bot - 66; y < bot-50; y++ {
				for x := ox + 154; x < ox+174; x++ {
					sheet.SetNRGBA(x, y, bf)
				}
			}
		}
	}

	cells, _, stripped, messy, _ := SliceBatchGrid(sheet, 4, 2, true)
	if !stripped || messy || len(cells) != 8 {
		t.Fatalf("SliceBatchGrid(4,2) failed: stripped=%v messy=%v len=%d", stripped, messy, len(cells))
	}
	bb0, ok0 := findOpaqueBoundsInRect(cells[0], cells[0].Bounds(), 20)
	bb3, ok3 := findOpaqueBoundsInRect(cells[3], cells[3].Bounds(), 20)
	if !ok0 || !ok3 {
		t.Fatalf("expected valid opaque bounds in cells 0 and 3")
	}
	if bb0.Max.Y-bb3.Max.Y < 10 {
		t.Fatalf("expected airborne cell 3 raised above grounded cell 0 (>=10px), got bot0=%d bot3=%d", bb0.Max.Y, bb3.Max.Y)
	}

	// 验证 NormalizeAcrossPoses 保留腾空帧相对抬升（不再强按回地板）
	poseMap := map[string]*image.NRGBA{
		"idle_open": makeSolidPoseFixture(110, 145, 0, fur),
	}
	for i := 0; i < 8; i++ {
		poseMap[fmt.Sprintf("walk_right_%d", i)] = cells[i]
	}
	norm, _ := NormalizeAcrossPoses(poseMap)
	nb0, _ := findOpaqueBoundsInRect(norm["walk_right_0"], norm["walk_right_0"].Bounds(), 20)
	nb3, _ := findOpaqueBoundsInRect(norm["walk_right_3"], norm["walk_right_3"].Bounds(), 20)
	if nb0.Max.Y-nb3.Max.Y < 8 {
		t.Fatalf("expected NormalizeAcrossPoses to preserve airborne lift on walk_right_3, got bot0=%d bot3=%d", nb0.Max.Y, nb3.Max.Y)
	}

	// 端到端 HTTP 接口：/api/workshop/batch-slice 自动 4×2 切分 + /api/workshop/commit-batches 8 帧入库 + ReadCatPoses 回读
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17998, ctrl)

	doJSON := func(p string, payload any) (int, map[string]any) {
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, p, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	cSlice, rSlice := doJSON("/api/workshop/batch-slice", map[string]any{
		"imageBase64": encodeTestNRGBADataURL(t, sheet),
		"batchIndex":  3,
	})
	if cSlice != http.StatusOK || rSlice["ok"] != true {
		t.Fatalf("batch-slice 4x2 failed: code=%d res=%+v", cSlice, rSlice)
	}
	rawCells, _ := rSlice["cells"].([]any)
	if len(rawCells) != 8 {
		t.Fatalf("expected 8 cells from 16:9 batchIndex=3 slice, got %d", len(rawCells))
	}
	frames := map[string]string{
		"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(110, 145, 0, fur)),
	}
	for i, it := range rawCells {
		m, _ := it.(map[string]any)
		k, _ := m["key"].(string)
		prev, _ := m["previewBase64"].(string)
		if k != fmt.Sprintf("walk_right_%d", i) || prev == "" {
			t.Fatalf("cell %d unexpected key=%q prevLen=%d", i, k, len(prev))
		}
		frames[k] = prev
	}

	cCommit, rCommit := doJSON("/api/workshop/commit-batches", map[string]any{
		"packId":   "my-cats",
		"name":     "八格追蝶测",
		"activate": true,
		"frames":   frames,
	})
	if cCommit != http.StatusOK || rCommit["ok"] != true {
		t.Fatalf("commit-batches 8-frame failed: code=%d res=%+v", cCommit, rCommit)
	}
	vMap, _ := rCommit["variant"].(map[string]any)
	if wf, _ := vMap["walkFrames"].(float64); int(wf) != 8 {
		t.Fatalf("expected walkFrames=8 on committed 8-frame cat, got %v", vMap["walkFrames"])
	}
	vid, _ := vMap["id"].(string)
	readBack, err := ctrl.Store().ReadCatPoses("my-cats", vid)
	if err != nil {
		t.Fatalf("ReadCatPoses failed: %v", err)
	}
	for i := 0; i < 8; i++ {
		if readBack.Frames[fmt.Sprintf("walk_right_%d", i)] == "" {
			t.Fatalf("expected ReadCatPoses to return walk_right_%d", i)
		}
	}
}

func TestWalkLeftOnlySymmetryAndReplaceAllPosesPhysicalDelete(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// P1-2: 仅传左走 4 帧（未传右走）自动完整镜像右走，双向流畅走
	_, v, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "my-cats",
		Name:   "单侧左走猫",
		Frames: map[string]string{
			"idle_open":   encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{40, 44, 52, 255})),
			"walk_left_0": encodeTestNRGBADataURL(t, makeSolidPoseFixture(110, 128, 0, color.NRGBA{190, 90, 50, 255})),
			"walk_left_1": encodeTestNRGBADataURL(t, makeSolidPoseFixture(114, 126, 0, color.NRGBA{200, 110, 60, 255})),
			"walk_left_2": encodeTestNRGBADataURL(t, makeSolidPoseFixture(110, 128, 0, color.NRGBA{210, 130, 70, 255})),
			"walk_left_3": encodeTestNRGBADataURL(t, makeSolidPoseFixture(114, 126, 0, color.NRGBA{220, 150, 80, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat walk_left-only failed: %v", err)
	}
	if v.WalkFrames != 4 || v.Asymmetric {
		t.Fatalf("P1-2 expected WalkFrames=4 Asymmetric=false for left-only mirrored walk, got wf=%d asym=%v", v.WalkFrames, v.Asymmetric)
	}
	_, rv, raw := ps.ResolveVariant("my-cats", v.ID)
	atlas := NewSpriteAtlas(rv, raw)
	if !atlas.HasWalk {
		t.Fatal("P1-2 expected HasWalk=true when 4 left walk frames provided")
	}

	// P0-3: ReplaceAllPoses=true 物理删除被清空的左走文件并关闭 HasWalk
	_, vCleared, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID:          "my-cats",
		VariantID:       v.ID,
		Name:            "单侧左走猫",
		ReplaceAllPoses: true,
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{40, 44, 52, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat ReplaceAllPoses failed: %v", err)
	}
	if len(vCleared.ProvidedPoses) != 1 || vCleared.ProvidedPoses[0] != "idle_open" {
		t.Fatalf("P0-3 expected only idle_open left after ReplaceAllPoses, got %v", vCleared.ProvidedPoses)
	}
	if _, statErr := os.Stat(filepath.Join(ps.PacksDir, "my-cats", "poses", v.ID, "walk_left_0.png")); !os.IsNotExist(statErr) {
		t.Fatalf("P0-3 expected cleared walk_left_0.png removed from disk, statErr=%v", statErr)
	}
	_, rvCleared, rawCleared := ps.ResolveVariant("my-cats", v.ID)
	if NewSpriteAtlas(rvCleared, rawCleared).HasWalk {
		t.Fatal("P0-3 expected HasWalk=false after clearing all walk frames")
	}
}

func TestEditFrameClearGuardAntiDisappearAndDaheiFingerprintUpgrade(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)

	// 模拟老环境：.dahei-seeded="1" 且 packs/dahei/pack.json 为旧版（无 walkFrames:8）
	daheiDir := filepath.Join(tmp, "packs", "dahei")
	if err := os.MkdirAll(daheiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(tmp, ".dahei-seeded"), []byte("1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(daheiDir, "pack.json"), []byte(`{"id":"dahei","name":"大黑","type":"sprite","defaultVariant":"dahei","variants":[{"id":"dahei","name":"大黑","color":"#443736","asset":"spritesheet.webp","layout":"codex-v2-8x11","frameWidth":192,"frameHeight":208,"cols":8,"rows":11}]}`), 0o644)

	ps := NewPackStore()
	_, dv, _ := ps.ResolveVariant("dahei", "dahei")
	if dv.Color != "#6e584b" || dv.WalkFrames != 8 || dv.JumpFrames != 4 {
		t.Fatalf("P1-1 expected old dahei auto-overwritten to new 8-frame dahei, got %+v", dv)
	}

	// 删掉已升级的大黑（保留另一只猫），重载不应凭空复活已删大黑；RestoreDahei 可一键还原
	_, _, err := ps.ImportSingleCat(ImportSingleCatRequest{
		PackID:      "my-cats",
		Name:        "保留猫",
		ImageBase64: encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{70, 80, 90, 255})),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.DeleteVariant(PackManageRequest{PackID: "dahei", VariantID: "dahei"}); err != nil {
		t.Fatalf("DeleteVariant dahei failed: %v", err)
	}
	for _, p := range ps.ReloadPacks() {
		if p.ID == "dahei" {
			t.Fatal("deleted dahei must NOT respawn automatically on reload")
		}
	}
	ps.RestoreDahei()
	foundDahei := false
	for _, p := range ps.Packs() {
		if p.ID == "dahei" {
			foundDahei = true
		}
	}
	if !foundDahei {
		t.Fatal("RestoreDahei expected to restore built-in dahei")
	}

	// P0-5: 全透明图集永不消失（自动兜底 fallback 猫），NaN/Inf 坐标不飞屏
	emptyPNG, _ := encodePNGBytes(image.NewNRGBA(image.Rect(0, 0, StandardCellW*8, StandardCellH*11)))
	safeAtlas := NewSpriteAtlas(PetVariant{ID: "empty", Layout: "codex-v2-8x11", Cols: 8, Rows: 11}, emptyPNG)
	if !safeAtlas.IsCellNonEmpty(0, 0) {
		t.Fatal("all-transparent spritesheet must fall back to visible fallback cat")
	}
	if clampFloat(math.NaN(), 10, 20) != 10 || clampFloat(math.Inf(-1), 10, 20) != 10 || clampFloat(math.Inf(1), 10, 20) != 20 {
		t.Fatal("clampFloat must guard NaN and ±Inf")
	}
	safeCat := NewCatActor("nan-guard", safeAtlas, 0, 0, 1440, 900, 1.0, math.NaN(), false)
	safeCat.PointerMove(math.NaN(), math.Inf(1), 1.0)
	safeCat.Step(math.NaN(), 1.1, "free", "daily")
	pose := safeCat.CurrentPoseMode(1.1, "daily", true)
	if math.IsNaN(pose.DrawLeft) || math.IsNaN(pose.DrawTop) || pose.DrawW < 16 || pose.DrawH < 16 || pose.Frame == nil {
		t.Fatalf("NaN/Inf inputs corrupted pose: %+v", pose)
	}
}

func TestSecurityGuardsImageBombOriginAndOpenApp(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17997, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17997, ctrl)

	// 1) 跨站 Origin 写请求拦截 403
	reqEvil := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"roam":"off"}`))
	reqEvil.Header.Set("Content-Type", "application/json")
	reqEvil.Header.Set("Origin", "https://evil.example.com")
	recEvil := httptest.NewRecorder()
	bridge.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", recEvil.Code)
	}

	// 本地 Origin 放行 200
	reqLocal := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"roam":"off"}`))
	reqLocal.Header.Set("Content-Type", "application/json")
	reqLocal.Header.Set("Origin", "http://127.0.0.1:17997")
	recLocal := httptest.NewRecorder()
	bridge.ServeHTTP(recLocal, reqLocal)
	if recLocal.Code != http.StatusOK {
		t.Fatalf("expected 200 for localhost POST, got %d", recLocal.Code)
	}

	// 3) 图片尺寸炸弹拦截（构造 9000×9000 PNG 头部，体积仅 ~60 字节）
	var pngHdr bytes.Buffer
	pngHdr.Write([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	// IHDR chunk: length=13, "IHDR", width=9000, height=9000, bitDepth=8, colorType=6, comp=0, filter=0, interlace=0, crc=0
	ihdr := []byte{
		0, 0, 0, 13, 'I', 'H', 'D', 'R',
		0, 0, 0x23, 0x28, // 9000
		0, 0, 0x23, 0x28, // 9000
		8, 6, 0, 0, 0,
		0, 0, 0, 0,
	}
	pngHdr.Write(ihdr)
	if _, err := decodeNRGBAFromBase64(base64.StdEncoding.EncodeToString(pngHdr.Bytes())); err == nil {
		t.Fatal("expected 9000x9000 image bomb to be rejected before full decode")
	}
}

func TestDoubaoRoseBgCornerWatermarksJpegAndJfifCompat(t *testing.T) {
	roseBg := color.NRGBA{252, 37, 152, 255}

	// 1. 四角紧贴边缘高对比水印不触发 IsMessyRealPhoto 误报，且四边中段中位数采底精准还原 (252,37,152)
	sheet := image.NewNRGBA(image.Rect(0, 0, 480, 480))
	fillNRGBARect(sheet, 0, 0, 480, 480, roseBg)
	centers := [][2]int{{125, 128}, {355, 128}, {125, 358}, {355, 358}}
	for _, c := range centers {
		drawSyntheticDoubaoCat(sheet, c[0], c[1], color.NRGBA{72, 76, 84, 255}, roseBg, true)
	}
	// 四个外角（左上/右上/左下/右下）分别放置紧贴边缘的不透明白字水印与半透明融合粉灰水印
	// 左上 TL：紧贴左上边角的高对比条块 + 半透明玫红混色字块
	fillNRGBARect(sheet, 0, 0, 54, 18, color.NRGBA{250, 250, 252, 255})
	fillNRGBARect(sheet, 10, 22, 66, 34, color.NRGBA{246, 150, 202, 255})
	// 右上 TR：贴右上的双块角标
	fillNRGBARect(sheet, 422, 4, 478, 22, color.NRGBA{242, 244, 248, 255})
	fillNRGBARect(sheet, 436, 26, 474, 38, color.NRGBA{245, 138, 196, 255})
	// 左下 BL：纵向贴左下的小角标
	fillNRGBARect(sheet, 3, 432, 26, 477, color.NRGBA{236, 238, 242, 255})
	fillNRGBARect(sheet, 30, 456, 72, 474, color.NRGBA{248, 144, 200, 255})
	// 右下 BR：模拟「豆包 AI 生成」多字离散笔划聚簇
	for i := 0; i < 5; i++ {
		x0 := 396 + i*15
		fillNRGBARect(sheet, x0, 452, x0+10, 468, color.NRGBA{252, 226, 240, 255})
	}

	if IsMessyRealPhoto(sheet) {
		t.Fatal("expected 4-corner border-hugging watermarks on solid Doubao rose sheet NOT to trigger IsMessyRealPhoto")
	}
	br, bg, bb := sampleMiddleEdgeBgMedian(sheet)
	if br != 252 || bg != 37 || bb != 152 {
		t.Fatalf("expected middle-edge median background (252,37,152), got (%.0f,%.0f,%.0f)", br, bg, bb)
	}

	// 2. 执行 2×2 去底：断言四角水印、爪底深玫红影、双腿封闭镂空全部清零，粉鼻保留，外圈炭黑描边与白毛无玫红残边
	work, hadAlpha, stripped, _, messy := stripSolidBackgroundCanvasOpts(sheet, 2, 2, false)
	if hadAlpha || !stripped || messy {
		t.Fatalf("expected hadAlpha=false stripped=true messy=false on Doubao rose sheet, got hadAlpha=%v stripped=%v messy=%v", hadAlpha, stripped, messy)
	}
	cornerRects := []image.Rectangle{
		image.Rect(0, 0, 74, 42),
		image.Rect(416, 0, 480, 44),
		image.Rect(0, 426, 80, 480),
		image.Rect(390, 446, 480, 480),
	}
	for idx, cr := range cornerRects {
		for y := cr.Min.Y; y < cr.Max.Y; y++ {
			for x := cr.Min.X; x < cr.Max.X; x++ {
				if a := work.NRGBAAt(x, y).A; a != 0 {
					t.Fatalf("corner %d watermark pixel (%d,%d) not cleared: alpha=%d rgba=%+v", idx, x, y, a, work.NRGBAAt(x, y))
				}
			}
		}
	}
	for idx, c := range centers {
		// 猫胸心、闭合粉鼻头必须 100% 不透明保留
		if nose := work.NRGBAAt(c[0], c[1]-20); nose.A != 255 || int(nose.R)-int(nose.G) < 60 {
			t.Fatalf("cat %d enclosed pink nose damaged: %+v", idx, nose)
		}
		// 爪底暗玫红影必须清零透明
		if pawShadow := work.NRGBAAt(c[0], c[1]+54); pawShadow.A != 0 {
			t.Fatalf("cat %d dark rose paw shadow should be stripped, got %+v", idx, pawShadow)
		}
		// 双腿间封闭玫红镂空必须被打穿透明
		if legHole := work.NRGBAAt(c[0], c[1]+34); legHole.A != 0 {
			t.Fatalf("cat %d lower-body enclosed rose hole should be stripped, got %+v", idx, legHole)
		}
		// 检查外圈染边区与白毛边缘：所有可见像素 (A >= 36) 不得残留玫红溢色 (R-G <= 12)
		for y := c[1] - 50; y <= c[1]+52; y++ {
			for x := c[0] - 40; x <= c[0]+40; x++ {
				// 排除内部闭合粉鼻与耳粉区
				if y >= c[1]-55 && y <= c[1]-16 && x >= c[0]-28 && x <= c[0]+6 {
					continue
				}
				p := work.NRGBAAt(x, y)
				if p.A >= 36 && int(p.R)-int(p.G) > 12 {
					t.Fatalf("cat %d pixel (%d,%d) still has rose/magenta fringe: %+v (R-G=%d)", idx, x, y, p, int(p.R)-int(p.G))
				}
			}
		}
	}

	// 验证 SliceBatch2x2 单格 bbox 未被四角水印拉大（水印未清除时猫会被缩得很小并偏移到一侧）
	cleanSheet := image.NewNRGBA(image.Rect(0, 0, 480, 480))
	fillNRGBARect(cleanSheet, 0, 0, 480, 480, roseBg)
	for _, c := range centers {
		drawSyntheticDoubaoCat(cleanSheet, c[0], c[1], color.NRGBA{72, 76, 84, 255}, roseBg, true)
	}
	cellsWithWM, _, strippedWM, messyWM, _ := SliceBatch2x2(sheet)
	cellsNoWM, _, _, _, _ := SliceBatch2x2(cleanSheet)
	if !strippedWM || messyWM {
		t.Fatalf("expected SliceBatch2x2 stripped=true messy=false, got stripped=%v messy=%v", strippedWM, messyWM)
	}
	for i := 0; i < 4; i++ {
		bbWM, ok1 := findOpaqueBoundsInRect(cellsWithWM[i], cellsWithWM[i].Bounds(), 16)
		bbClean, ok2 := findOpaqueBoundsInRect(cellsNoWM[i], cellsNoWM[i].Bounds(), 16)
		if !ok1 || !ok2 {
			t.Fatalf("cell %d expected non-empty findOpaqueBoundsInRect, got ok1=%v ok2=%v", i, ok1, ok2)
		}
		if absDiff := bbWM.Dx() - bbClean.Dx(); absDiff > 4 || absDiff < -4 {
			t.Fatalf("cell %d width distorted by corner watermark: withWM=%v clean=%v", i, bbWM, bbClean)
		}
		if absDiffY := bbWM.Dy() - bbClean.Dy(); absDiffY > 4 || absDiffY < -4 {
			t.Fatalf("cell %d height distorted by corner watermark: withWM=%v clean=%v", i, bbWM, bbClean)
		}
	}

	// 3. 伸进外角区域但与猫身相连的尾巴/耳朵绝不被误删，且未贴外边的独立小笔触（如耳侧胡须/墨点）绝不被连坐误删
	tailSheet := image.NewNRGBA(image.Rect(0, 0, 480, 480))
	fillNRGBARect(tailSheet, 0, 0, 480, 480, roseBg)
	for _, c := range centers {
		drawSyntheticDoubaoCat(tailSheet, c[0], c[1], color.NRGBA{68, 72, 80, 255}, roseBg, false)
	}
	// 左上猫一条长尾巴一路延伸进左上外角 (12,10)，但与猫身 (89..125) 连续相连
	for step := 0; step <= 80; step++ {
		tx := 12 + step
		ty := 10 + step
		fillNRGBARect(tailSheet, tx, ty, tx+10, ty+10, color.NRGBA{52, 56, 64, 255})
	}
	// 右上角放 1 个角落外缘微小噪点 (477,2) + 远离边角 80px 的独立小笔触 (392,38, 4x4=16px <= 32px)，验证小笔触绝不被误删或连坐清除
	fillNRGBARect(tailSheet, 476, 1, 478, 3, color.NRGBA{250, 250, 252, 255})
	fillNRGBARect(tailSheet, 392, 38, 396, 42, color.NRGBA{52, 56, 64, 255})
	// 右下角同时放独立水印，验证独立水印被清而左上相连尾巴与右上远离边角的独立小笔触完整保留
	fillNRGBARect(tailSheet, 420, 454, 474, 472, color.NRGBA{250, 232, 244, 255})
	tailWork, _, _, _, _ := stripSolidBackgroundCanvasOpts(tailSheet, 2, 2, false)
	if tailTip := tailWork.NRGBAAt(16, 14); tailTip.A != 255 {
		t.Fatalf("cat tail extending into top-left corner while connected to body must be 100%% preserved, got %+v", tailTip)
	}
	if strayStroke := tailWork.NRGBAAt(394, 40); strayStroke.A != 255 {
		t.Fatalf("non-edge small ink stroke inside top-right corner band must be preserved, got %+v", strayStroke)
	}
	if brWM := tailWork.NRGBAAt(440, 462); brWM.A != 0 {
		t.Fatalf("isolated bottom-right watermark on tailSheet should be cleared, got %+v", brWM)
	}

	// 4. 4×2 追蝴蝶模式（protectYellowProp=true）：外角白字水印被清除，右上外角高饱和明黄小蝴蝶完整保留
	butterflySheet := image.NewNRGBA(image.Rect(0, 0, 800, 420))
	fillNRGBARect(butterflySheet, 0, 0, 800, 420, roseBg)
	for row := 0; row < 2; row++ {
		for col := 0; col < 4; col++ {
			drawSyntheticDoubaoCat(butterflySheet, 100+col*200, 115+row*210, color.NRGBA{82, 86, 94, 255}, roseBg, false)
		}
	}
	// 左下外角与右下外角贴边白字水印
	fillNRGBARect(butterflySheet, 8, 392, 74, 412, color.NRGBA{248, 248, 250, 255})
	fillNRGBARect(butterflySheet, 724, 394, 792, 412, color.NRGBA{250, 230, 242, 255})
	// 右上外角区域内的游离高饱和明黄小蝴蝶（完全落在右上角带内且紧贴右上角）
	yellowWing := color.NRGBA{255, 222, 46, 255}
	fillNRGBARect(butterflySheet, 760, 14, 778, 30, yellowWing)
	bfWork, _, _, _, _ := stripSolidBackgroundCanvasOpts(butterflySheet, 4, 2, true)
	if bfPx := bfWork.NRGBAAt(768, 22); bfPx.A != 255 || bfPx.R < 220 || bfPx.G < 190 {
		t.Fatalf("expected top-right yellow butterfly prop to be protected in 4x2 mode, got %+v", bfPx)
	}
	if blWM := bfWork.NRGBAAt(30, 402); blWM.A != 0 {
		t.Fatalf("expected bottom-left white watermark to be cleared in 4x2 mode, got %+v", blWM)
	}
	if brWM2 := bfWork.NRGBAAt(756, 402); brWM2.A != 0 {
		t.Fatalf("expected bottom-right watermark to be cleared in 4x2 mode, got %+v", brWM2)
	}
	bfCells, _, bfStripped, bfMessy, _ := SliceBatchGrid(butterflySheet, 4, 2, true)
	if !bfStripped || bfMessy || len(bfCells) != 8 {
		t.Fatalf("expected 8 clean cells from 4x2 butterfly SliceBatchGrid, got len=%d stripped=%v messy=%v", len(bfCells), bfStripped, bfMessy)
	}

	// 5. 橘猫在豆包玫红底上去底：色相隔离去溢色绝不把橘毛误当红边洗灰
	orangeSheet := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	fillNRGBARect(orangeSheet, 0, 0, 240, 240, roseBg)
	orangeFur := color.NRGBA{236, 148, 62, 255}
	// 直接让橘毛无深色描边贴合玫红背景，检验 1..4 环不会洗掉橘毛色度
	fillNRGBARect(orangeSheet, 70, 60, 170, 180, orangeFur)
	orangeWork, _, _, _, _ := stripSolidBackgroundCanvasOpts(orangeSheet, 1, 1, false)
	// 检查距离背景仅 2px~3px 的橘毛边缘环 (rv=2,3) 依然保持浓郁暖橘色 (R-G >= 65 && G-B >= 55)
	for _, pt := range [][2]int{{72, 120}, {73, 120}, {120, 120}} {
		p := orangeWork.NRGBAAt(pt[0], pt[1])
		if p.A < 200 || int(p.R)-int(p.G) < 65 || int(p.G)-int(p.B) < 55 {
			t.Fatalf("orange cat fur at (%d,%d) lost warm orange chroma on Doubao rose bg: %+v", pt[0], pt[1], p)
		}
	}

	// 6. 真实 JPEG / JFIF 编码经过 /api/workshop/batch-slice、/api/workshop/preview-cat 与 MCP .jfif 校验全链路打通
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	jpegBatchURL := encodeTestJPEGDataURL(t, sheet, "jpeg", 92)
	cBatch, rBatch := doJSON(http.MethodPost, "/api/workshop/batch-slice", map[string]any{
		"imageBase64": jpegBatchURL,
		"batchIndex":  1,
	})
	if cBatch != 200 || rBatch["ok"] != true || rBatch["bgStripped"] != true {
		t.Fatalf("expected real JPEG batch-slice 200 ok bgStripped=true, got %d %+v", cBatch, rBatch)
	}
	batchCells, _ := rBatch["cells"].([]any)
	if len(batchCells) != 4 {
		t.Fatalf("expected 4 cells from JPEG batch-slice, got %d", len(batchCells))
	}

	singleRose := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	fillNRGBARect(singleRose, 0, 0, 240, 240, roseBg)
	drawSyntheticDoubaoCat(singleRose, 120, 124, color.NRGBA{76, 80, 88, 255}, roseBg, true)
	fillNRGBARect(singleRose, 182, 214, 234, 232, color.NRGBA{250, 224, 238, 255})
	jfifSingleURL := encodeTestJPEGDataURL(t, singleRose, "jfif", 92)
	cPrev, rPrev := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{
		"imageBase64": jfifSingleURL,
	})
	if cPrev != 200 || rPrev["ok"] != true || rPrev["bgStripped"] != true || rPrev["previewUrl"] == "" {
		t.Fatalf("expected real JFIF preview-cat 200 ok bgStripped=true, got %d %+v", cPrev, rPrev)
	}

	// 验证 MCP meow_pet_import_sheet 拒绝非图片后缀时的提示文案包含 JPG/JFIF，且接受 .jfif 后缀进入文件读取阶段
	_, errTxt := executeMCPTool(17998, "meow_pet_import_sheet", map[string]any{
		"imagePath": filepath.Join(tmp, "not-image.txt"),
		"name":      "测试猫",
	})
	if errTxt == nil || !strings.Contains(errTxt.Error(), "JPG/JFIF") {
		t.Fatalf("expected meow_pet_import_sheet .txt error to mention JPG/JFIF, got %v", errTxt)
	}
	_, errMissingJfif := executeMCPTool(17998, "meow_pet_import_sheet", map[string]any{
		"imagePath": filepath.Join(tmp, "missing.jfif"),
		"name":      "测试猫",
	})
	if errMissingJfif == nil || strings.Contains(errMissingJfif.Error(), "仅支持") {
		t.Fatalf("expected .jfif extension to pass suffix gate and fail at file read, got %v", errMissingJfif)
	}
}
