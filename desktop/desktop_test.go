package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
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
		Settings: DefaultSettings(),
		Packs: []PetPack{
			{ID: "my-cats", Name: "我的猫咪", SlotLabel: "我的猫咪", Variants: []PetVariant{{ID: "xueqiu", Name: "雪球"}}},
			{ID: "dahei", Name: "大黑", SlotLabel: "大黑", Variants: []PetVariant{{ID: "dahei", Name: "大黑"}}},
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
	if variant.Layout != "codex-v2-8x11" || variant.Cols != 8 || variant.Rows != 11 || variant.FrameWidth != StandardCellW || variant.FrameHeight != StandardCellH {
		t.Fatalf("expected unified codex-v2-8x11 8x11 variant, got %+v", variant)
	}
	_, _, storedBytes := ps.ResolveVariant(pack.ID, variant.ID)
	if len(storedBytes) == 0 {
		t.Fatal("expected stored PNG for imported cat")
	}
	dec, _, err := image.Decode(bytes.NewReader(storedBytes))
	if err != nil {
		t.Fatalf("decode stored sheet: %v", err)
	}
	if dec.Bounds().Dx() != 8*StandardCellW || dec.Bounds().Dy() != 11*StandardCellH {
		t.Fatalf("expected 1536x2288 codex-v2-8x11 sheet on disk, got %v", dec.Bounds())
	}
	if toNRGBA(dec).NRGBAAt(0, 0).A != 0 {
		t.Fatal("expected stored codex-v2-8x11 sheet to have transparent background")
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

func TestLegacySingleImageAutoUpgradeAndDirtyPowerSaver(t *testing.T) {
	catImg := image.NewNRGBA(image.Rect(0, 0, 192, 208))
	drawTestCatWithGreenEyes(catImg, 96, 118, 48, 62, color.NRGBA{230, 140, 65, 255})
	rawPNG, _ := encodePNGBytes(catImg)

	// 验证磁盘遗留旧版 single-image (1×1) 猫包在 NewSpriteAtlas 入口自动升格为统一 8×11 图集
	v := PetVariant{
		ID: "single-1", Name: "旧版单图猫", Layout: "single-image",
		FrameWidth: 192, FrameHeight: 208, Cols: 1, Rows: 1,
	}
	atlas := NewSpriteAtlas(v, rawPNG)
	if atlas.Variant.Layout != "codex-v2-8x11" || atlas.Cols != 8 || atlas.Rows != 11 || atlas.CellW != StandardCellW || atlas.CellH != StandardCellH || !atlas.HasHoldCell {
		t.Fatalf("expected legacy single-image cat to auto-upgrade to 8x11 codex-v2-8x11, got layout=%q %dx%d cell=%dx%d hold=%v",
			atlas.Variant.Layout, atlas.Cols, atlas.Rows, atlas.CellW, atlas.CellH, atlas.HasHoldCell)
	}
	actor := NewCatActor("single-test", atlas, 0, 0, 1440, 900, 1.0, 720, false)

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
	actor.PointerMove(700, 315, now+1.05)
	actor.Step(0.04, now+1.09, "free", "daily")
	if actor.State != StateHeld {
		t.Fatalf("expected StateHeld during drag, got %v", actor.State)
	}
	_, dispH := actor.DisplaySize()
	releaseHoldY := 420.0 - dispH*(1.0-holdAnchorTopRatio) + 6.0
	actor.HoldX, actor.HoldY = 700, releaseHoldY
	actor.PointerUp(700, releaseHoldY, now+1.15)
	if !actor.OnWindowPerch || math.Abs(actor.Y-420.0) > 1.0 {
		t.Fatalf("expected cat to snap & perch on active window top bar (Y=420), got OnWindowPerch=%v Y=%.1f", actor.OnWindowPerch, actor.Y)
	}

	// 4. 省电帧率映射验证（省电模式漫游 33ms/30FPS、交互无条件 16ms/60FPS、静止待命 100ms）
	if FrameIntervalMsForFps(24, true) != 33 || FrameIntervalMsForFps(60, true) != 16 || FrameIntervalMsForFps(24, false) != 100 {
		t.Fatal("unexpected frame interval mapping for PowerSaverFps")
	}
}

func TestWorkshopBatchSliceRefineCommitAndCatPosesHTTP(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")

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
	refinedPrev, _ := rCut["previewBase64"].(string)
	if !strings.HasPrefix(refinedPrev, "data:image/png;base64,") {
		t.Fatalf("expected data:image/png;base64, prefix from cutout, got %q", refinedPrev)
	}

	// 3. commit-batches：仅提交第 1 批（4 格）直接上桌，验证合成 1536×2288 codex-v2-8x11 全 11 行无空行且未提供张望帧时不强开假倾斜
	cCom4, rCom4 := doJSON(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":     "奶酪团",
		"packId":   "my-cats",
		"packName": "我的猫咪",
		"color":    "#ec984a",
		"activate": true,
		"frames":   batch1Frames,
	})
	if cCom4 != 200 || rCom4["ok"] != true || rCom4["layout"] != "codex-v2-8x11" {
		t.Fatalf("commit-batches (4 frames) failed: %d %+v", cCom4, rCom4)
	}
	catPackID, _ := rCom4["packId"].(string)
	catVarID, _ := rCom4["variantId"].(string)
	_, createdVar, sheetRaw := ctrl.Store().ResolveVariant(catPackID, catVarID)
	sheetDec, _, err := image.Decode(bytes.NewReader(sheetRaw))
	if err != nil || sheetDec.Bounds().Dx() != 1536 || sheetDec.Bounds().Dy() != 2288 {
		t.Fatalf("expected 1536x2288 codex-v2-8x11 sheet, got err=%v bounds=%v", err, sheetDec.Bounds())
	}
	atlas4 := NewSpriteAtlas(createdVar, sheetRaw)
	if !atlas4.HasHoldCell || !atlas4.HasHoldSwayLeft || !atlas4.HasHoldSwayRight || atlas4.HasGazeRows {
		t.Fatalf("expected 4-frame commit to synthesize hold cells without fake gaze tilt: %+v", atlas4)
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

func TestWorkshopAndBridgeHTTPAPI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")

	ctrl := NewAppController(17999, true)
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

	// 3. POST /api/workshop/import-cat：直接入库为标准 codex-v2-8x11 并热切换为当前激活猫
	codeImp, resImp := doJSON(http.MethodPost, "/api/workshop/import-cat", map[string]any{
		"name":        "煤球二号",
		"packName":    "桌面萌宠",
		"imageBase64": whiteB64,
		"activate":    true,
	})
	if codeImp != 200 || resImp["ok"] != true || resImp["layout"] != "codex-v2-8x11" {
		t.Fatalf("unexpected import-cat response: %d %+v", codeImp, resImp)
	}
	singlePackID, _ := resImp["packId"].(string)
	singleVarID, _ := resImp["variantId"].(string)
	codeSinglePoses, resSinglePoses := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId="+singlePackID+"&variantId="+singleVarID, nil)
	if codeSinglePoses != 200 || resSinglePoses["ok"] != true {
		t.Fatalf("expected cat-poses to work on imported cat: %d %+v", codeSinglePoses, resSinglePoses)
	}

	_, stateSnap := doJSON(http.MethodGet, "/api/state", nil)
	settingsMap, _ := stateSnap["settings"].(map[string]any)
	if settingsMap["packId"] == "dahei" {
		t.Fatalf("expected import-cat with activate=true to switch active pack, got %+v", settingsMap)
	}
	if settingsMap["powerSaverFps"] != float64(60) || settingsMap["perchOnWindows"] != true {
		t.Fatalf("expected 2.0 companion settings defaults (60fps + perchOnWindows) in /api/state, got %+v", settingsMap)
	}

	// 4. 验证已砍掉的 POST /api/toy 与 POST /api/workshop/ai-generate 均彻底移除（返回 404），同时喝水与催睡提醒保持正常
	codeRemovedToy, _ := doJSON(http.MethodPost, "/api/toy", map[string]any{"toy": "laser"})
	if codeRemovedToy != http.StatusNotFound {
		t.Fatalf("expected deleted POST /api/toy to return 404, got %d", codeRemovedToy)
	}
	codeRemovedAI, _ := doJSON(http.MethodPost, "/api/workshop/ai-generate", map[string]any{"provider": "openai", "prompt": "test"})
	if codeRemovedAI != http.StatusNotFound {
		t.Fatalf("expected deleted POST /api/workshop/ai-generate to return 404, got %d", codeRemovedAI)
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
}

func TestAgentConfigLosslessMergeBackupDriftAndMagpie409(t *testing.T) {
	tmpHome := t.TempDir()
	tmpMeow := filepath.Join(tmpHome, ".meow-pet")
	t.Setenv("MEOW_PET_HOME", tmpMeow)
	t.Setenv("MEOW_HEADLESS", "1")

	exeV1 := filepath.Join(tmpHome, "Downloads", "MeowPet")
	exeV2 := "/Applications/MeowPet.app/Contents/MacOS/MeowPet"

	// 预置用户已有配置文件（含注释与其他 MCP server，绝对不可在合并或断开时丢失）
	codexDir := filepath.Join(tmpHome, ".codex")
	qoderDir := filepath.Join(tmpHome, ".qoder")
	wbDir := filepath.Join(tmpHome, ".workbuddy")
	agyPluginsDir := filepath.Join(tmpHome, ".gemini", "config", "plugins")
	for _, d := range []string{codexDir, qoderDir, wbDir, agyPluginsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	origCodexTOML := strings.Join([]string{
		"# 用户顶层全局注释：请勿破坏",
		`model = "gpt-5-codex"`,
		"",
		"# 现有 GitHub MCP 服务",
		"[mcp_servers.github]",
		`command = "npx"`,
		`args = ["-y", "@modelcontextprotocol/server-github"]`,
		"",
	}, "\n")
	codexCfgPath := filepath.Join(codexDir, "config.toml")
	if err := os.WriteFile(codexCfgPath, []byte(origCodexTOML), 0o644); err != nil {
		t.Fatalf("write codex config: %v", err)
	}

	origQoderJSON := `{
  // 用户原有 Qoder 注释与配置
  "theme": "obsidian",
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "server-fs"]
    }
  }
}`
	qoderCfgPath := filepath.Join(qoderDir, "mcp.json")
	if err := os.WriteFile(qoderCfgPath, []byte(origQoderJSON), 0o644); err != nil {
		t.Fatalf("write qoder config: %v", err)
	}

	origWBJSON := `{"workspace":"default","mcpServers":{"git":{"command":"uvx","args":["mcp-server-git"]}}}`
	wbCfgPath := filepath.Join(wbDir, "mcp.json")
	if err := os.WriteFile(wbCfgPath, []byte(origWBJSON), 0o644); err != nil {
		t.Fatalf("write workbuddy config: %v", err)
	}

	ctrl := NewAppController(17996, true)
	defer ctrl.QuitApplication()
	ctrl.bridge.agentEnv = &AgentEnv{
		HomeDir:        tmpHome,
		MeowHomeDir:    tmpMeow,
		ExecutablePath: exeV1,
		Port:           17996,
		GOOS:           "darwin",
	}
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

	// 1. 初始探测状态：5 个客户端齐全，位于 Downloads 时 inApplications=false
	cSt, rSt := doJSON(http.MethodGet, "/api/agents/status", nil)
	if cSt != 200 || rSt["ok"] != true || rSt["inApplications"] != false {
		t.Fatalf("unexpected initial /api/agents/status: %d %+v", cSt, rSt)
	}
	clientsArr, _ := rSt["clients"].([]any)
	if len(clientsArr) != 8 {
		t.Fatalf("expected 8 agent clients, got %d", len(clientsArr))
	}

	// 2. Codex TOML 锚点无损合并 + 自动备份验证
	cConnCodex, rConnCodex := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex"})
	if cConnCodex != 200 || rConnCodex["ok"] != true {
		t.Fatalf("connect codex failed: %d %+v", cConnCodex, rConnCodex)
	}
	codexBak, _ := rConnCodex["backupPath"].(string)
	if !strings.HasPrefix(codexBak, filepath.Join(tmpMeow, "backups", "agents")) {
		t.Fatalf("expected backup inside backups/agents, got %q", codexBak)
	}
	bakBytes, err := os.ReadFile(codexBak)
	if err != nil || string(bakBytes) != origCodexTOML {
		t.Fatalf("expected codex backup to match original file verbatim: err=%v", err)
	}
	mergedCodexBytes, _ := os.ReadFile(codexCfgPath)
	mergedCodex := string(mergedCodexBytes)
	for _, mustKeep := range []string{
		"# 用户顶层全局注释：请勿破坏",
		`model = "gpt-5-codex"`,
		"# 现有 GitHub MCP 服务",
		"[mcp_servers.github]",
		"@modelcontextprotocol/server-github",
		codexAnchorBegin,
		"[mcp_servers.meowpet]",
		exeV1,
		codexAnchorEnd,
	} {
		if !strings.Contains(mergedCodex, mustKeep) {
			t.Fatalf("merged codex config missing %q:\n%s", mustKeep, mergedCodex)
		}
	}

	// 3. Qoder & WorkBuddy JSON 无损合并（保留其他 mcpServers 与顶层字段）+ Antigravity 插件写入
	for _, cid := range []string{"qoder", "workbuddy", "antigravity"} {
		code, res := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": cid})
		if code != 200 || res["ok"] != true {
			t.Fatalf("connect %s failed: %d %+v", cid, code, res)
		}
		bak, _ := res["backupPath"].(string)
		if _, err := os.Stat(bak); err != nil {
			t.Fatalf("expected backup file for %s at %q: %v", cid, bak, err)
		}
	}

	var qoderParsed map[string]any
	qoderRaw, _ := os.ReadFile(qoderCfgPath)
	if err := json.Unmarshal(qoderRaw, &qoderParsed); err != nil {
		t.Fatalf("merged qoder json invalid: %v", err)
	}
	if qoderParsed["theme"] != "obsidian" {
		t.Fatalf("expected top-level theme preserved in qoder json, got %+v", qoderParsed)
	}
	qSrvs, _ := qoderParsed["mcpServers"].(map[string]any)
	if qSrvs["filesystem"] == nil || qSrvs["meowpet"] == nil {
		t.Fatalf("expected both filesystem and meowpet in qoder mcpServers: %+v", qSrvs)
	}

	var wbParsed map[string]any
	wbRaw, _ := os.ReadFile(wbCfgPath)
	if err := json.Unmarshal(wbRaw, &wbParsed); err != nil {
		t.Fatalf("merged workbuddy json invalid: %v", err)
	}
	wbSrvs, _ := wbParsed["mcpServers"].(map[string]any)
	if wbSrvs["git"] == nil || wbSrvs["meowpet"] == nil {
		t.Fatalf("expected both git and meowpet in workbuddy mcpServers: %+v", wbSrvs)
	}

	// 4. 路径漂移 pathDrift 检测 + inApplications 检测 + 一键修复
	ctrl.bridge.agentEnv.ExecutablePath = exeV2
	var driftResp AgentStatusResponse
	stRR := httptest.NewRecorder()
	ctrl.bridge.ServeHTTP(stRR, httptest.NewRequest(http.MethodGet, "/api/agents/status", nil))
	_ = json.Unmarshal(stRR.Body.Bytes(), &driftResp)
	if !driftResp.InApplications {
		t.Fatal("expected inApplications=true when executable is under /Applications/")
	}
	for _, c := range driftResp.Clients {
		if c.ID == "doubao" {
			if c.Mode != "guide" || !strings.Contains(c.Snippet, "17996") {
				t.Fatalf("unexpected doubao guide status: %+v", c)
			}
		} else if c.ID != "claude-code" && c.ID != "cursor" && c.ID != "opencode" && (!c.Connected || !c.PathDrift) {
			t.Fatalf("expected client %s to be connected=true and pathDrift=true after exe move, got %+v", c.ID, c)
		}
	}

	// 重新 connect Codex 一键修复漂移路径，且不重复追加锚点块
	cFix, _ := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex"})
	if cFix != 200 {
		t.Fatalf("expected codex drift repair 200, got %d", cFix)
	}
	fixedCodexBytes, _ := os.ReadFile(codexCfgPath)
	fixedCodex := string(fixedCodexBytes)
	if strings.Count(fixedCodex, codexAnchorBegin) != 1 || !strings.Contains(fixedCodex, exeV2) {
		t.Fatalf("expected single updated anchor block after drift repair:\n%s", fixedCodex)
	}

	// 5. 断开后干净清理（保留用户原有配置与其他 server）+ Antigravity .git 仓库防误删保护
	for _, cid := range []string{"codex", "qoder", "workbuddy", "antigravity"} {
		code, res := doJSON(http.MethodPost, "/api/agents/disconnect", map[string]any{"client": cid})
		if code != 200 || res["ok"] != true {
			t.Fatalf("disconnect %s failed: %d %+v", cid, code, res)
		}
	}
	afterCodexBytes, _ := os.ReadFile(codexCfgPath)
	afterCodex := string(afterCodexBytes)
	if strings.Contains(afterCodex, "meowpet") || !strings.Contains(afterCodex, "# 用户顶层全局注释：请勿破坏") || !strings.Contains(afterCodex, "[mcp_servers.github]") {
		t.Fatalf("expected clean codex disconnect preserving comments & github server, got:\n%s", afterCodex)
	}
	afterQoderBytes, _ := os.ReadFile(qoderCfgPath)
	var afterQoder map[string]any
	_ = json.Unmarshal(afterQoderBytes, &afterQoder)
	afterQSrvs, _ := afterQoder["mcpServers"].(map[string]any)
	if afterQSrvs["meowpet"] != nil || afterQSrvs["filesystem"] == nil || afterQoder["theme"] != "obsidian" {
		t.Fatalf("expected clean qoder disconnect preserving filesystem & theme, got: %+v", afterQoder)
	}

	// 验证损坏 JSON 绝不覆写破坏原文件
	brokenJSON := []byte(`{"mcpServers": { broken_syntax`)
	_ = os.WriteFile(qoderCfgPath, brokenJSON, 0o644)
	cBroken, _ := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "qoder"})
	if cBroken == 200 {
		t.Fatal("expected malformed qoder JSON to be rejected without overwriting")
	}
	stillBroken, _ := os.ReadFile(qoderCfgPath)
	if !bytes.Equal(stillBroken, brokenJSON) {
		t.Fatal("malformed qoder JSON file must remain untouched on parse failure")
	}
	_ = os.WriteFile(qoderCfgPath, afterQoderBytes, 0o644)

	// 验证 Antigravity 目录存在 .git 开发仓库时拒绝误删
	agyRepoDir := filepath.Join(agyPluginsDir, "meow-pet", ".git")
	_ = os.MkdirAll(agyRepoDir, 0o755)
	cGitProtect, _ := doJSON(http.MethodPost, "/api/agents/disconnect", map[string]any{"client": "antigravity"})
	if cGitProtect == 200 {
		t.Fatal("expected disconnect to refuse deleting antigravity plugin dir containing .git")
	}
	_ = os.RemoveAll(filepath.Join(agyPluginsDir, "meow-pet"))

	// 6. Magpie 托管避让 409 Conflict 拦截（force=false 拦截且不改文件，force=true 允许写入）
	magpieCodex := "# magpie:begin\n" + afterCodex
	_ = os.WriteFile(codexCfgPath, []byte(magpieCodex), 0o644)

	c409, r409 := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex", "force": false})
	if c409 != http.StatusConflict || r409["ok"] != false || r409["code"] != "MAGPIE_MANAGED" || r409["client"] != "codex" {
		t.Fatalf("expected 409 MAGPIE_MANAGED conflict, got %d %+v", c409, r409)
	}
	if snip, _ := r409["snippet"].(string); !strings.Contains(snip, "[mcp_servers.meowpet]") {
		t.Fatalf("expected copyable snippet in 409 response, got %q", snip)
	}
	untouchedMagpie, _ := os.ReadFile(codexCfgPath)
	if string(untouchedMagpie) != magpieCodex {
		t.Fatal("file managed by Magpie must not be modified when force=false")
	}

	cForce, rForce := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex", "force": true})
	if cForce != 200 || rForce["ok"] != true {
		t.Fatalf("expected force=true to override Magpie block, got %d %+v", cForce, rForce)
	}
}

func TestMCPServerInitializeToolsListAndDualFraming(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmpHome)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_PET_NO_OPEN", "1")
	t.Setenv("MEOW_MCP_FRAMING", "")

	port := 17997
	var ctrl *AppController
	ln, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr == nil {
		port = ln.Addr().(*net.TCPAddr).Port
		ctrl = NewAppController(port, true)
		defer ctrl.QuitApplication()
		srv := &http.Server{Handler: ctrl.bridge}
		go func() { _ = srv.Serve(ln) }()
		defer srv.Close()
	} else if !strings.Contains(listenErr.Error(), "operation not permitted") {
		t.Fatalf("listen loopback: %v", listenErr)
	}

	// 1. NDJSON 换行帧协议验证：initialize + notifications/initialized（无响应）+ tools/list（7 个工具齐全）
	ndjsonInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"

	var ndjsonOut bytes.Buffer
	if err := ServeMCPStream(strings.NewReader(ndjsonInput), &ndjsonOut, port); err != nil {
		t.Fatalf("ServeMCPStream NDJSON error: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(ndjsonOut.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON responses (notification ignored), got %d:\n%s", len(lines), ndjsonOut.String())
	}

	var initResp map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("unmarshal initialize response: %v", err)
	}
	resInit, _ := initResp["result"].(map[string]any)
	srvInfo, _ := resInit["serverInfo"].(map[string]any)
	if resInit["protocolVersion"] != "2024-11-05" || srvInfo["name"] != "meow-pet" || srvInfo["version"] != AppVersion {
		t.Fatalf("unexpected initialize result: %+v", initResp)
	}

	var listResp map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("unmarshal tools/list response: %v", err)
	}
	resList, _ := listResp["result"].(map[string]any)
	toolsArr, _ := resList["tools"].([]any)
	wantTools := []string{
		"meow_pet_start",
		"meow_pet_notify",
		"meow_pet_state",
		"meow_pet_list_cats",
		"meow_pet_switch_cat",
		"meow_pet_import_sheet",
		"meow_pet_open_workshop",
	}
	if len(toolsArr) != len(wantTools) {
		t.Fatalf("expected %d MCP tools, got %d: %+v", len(wantTools), len(toolsArr), toolsArr)
	}
	gotToolSet := map[string]bool{}
	for _, item := range toolsArr {
		m, _ := item.(map[string]any)
		name, _ := m["name"].(string)
		gotToolSet[name] = true
	}
	for _, wt := range wantTools {
		if !gotToolSet[wt] {
			t.Fatalf("missing required MCP tool %q in tools/list: %+v", wt, gotToolSet)
		}
	}

	if listenErr != nil {
		if codeOffline := RunHookCLI([]string{"Stop", "--source", "codex"}, strings.NewReader(`{}`), 1); codeOffline != 0 {
			t.Fatalf("expected RunHookCLI offline to return 0 silently, got %d", codeOffline)
		}
		t.Skipf("sandbox blocks loopback bind for live HTTP bridge forwarding: %v", listenErr)
	}

	// 2. Content-Length 头部帧协议验证（含连续多帧无换行拼接：initialize + tools/call meow_pet_list_cats + meow_pet_notify）
	makeCLFrame := func(body string) string {
		return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	clStream := makeCLFrame(`{"jsonrpc":"2.0","id":"cl-1","method":"initialize","params":{"protocolVersion":"2024-11-05"}}`) +
		makeCLFrame(`{"jsonrpc":"2.0","id":"cl-2","method":"tools/call","params":{"name":"meow_pet_list_cats","arguments":{}}}`) +
		makeCLFrame(`{"jsonrpc":"2.0","id":"cl-3","method":"tools/call","params":{"name":"meow_pet_notify","arguments":{"text":"单测气泡通知","status":"WORKING"}}}`)

	var clOut bytes.Buffer
	if err := ServeMCPStream(strings.NewReader(clStream), &clOut, port); err != nil {
		t.Fatalf("ServeMCPStream Content-Length error: %v", err)
	}

	// 逐帧解析输出的 Content-Length 响应，核验头部字节长度与 JSON 载荷严格 1:1 匹配
	br := bufio.NewReader(&clOut)
	var clResponses []map[string]any
	for {
		hdr, herr := br.ReadString('\n')
		if herr == io.EOF && strings.TrimSpace(hdr) == "" {
			break
		}
		if !strings.HasPrefix(hdr, "Content-Length: ") {
			t.Fatalf("expected Content-Length header, got %q (err=%v)", hdr, herr)
		}
		n, nerr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(hdr, "Content-Length:")))
		if nerr != nil || n <= 0 {
			t.Fatalf("invalid Content-Length %q: %v", hdr, nerr)
		}
		sep, _ := br.ReadString('\n')
		if sep != "\r\n" {
			t.Fatalf("expected CRLF blank separator line, got %q", sep)
		}
		payload := make([]byte, n)
		if _, rerr := io.ReadFull(br, payload); rerr != nil {
			t.Fatalf("read Content-Length payload (%d bytes) failed: %v", n, rerr)
		}
		var parsed map[string]any
		if jerr := json.Unmarshal(payload, &parsed); jerr != nil {
			t.Fatalf("unmarshal Content-Length JSON payload: %v (%s)", jerr, string(payload))
		}
		clResponses = append(clResponses, parsed)
	}
	if len(clResponses) != 3 {
		t.Fatalf("expected 3 Content-Length responses, got %d", len(clResponses))
	}
	if clResponses[0]["id"] != "cl-1" || clResponses[1]["id"] != "cl-2" || clResponses[2]["id"] != "cl-3" {
		t.Fatalf("unexpected Content-Length response IDs: %+v", clResponses)
	}
	catsRes, _ := clResponses[1]["result"].(map[string]any)
	catsStruct, _ := catsRes["structuredContent"].(map[string]any)
	if catsStruct["ok"] != true {
		t.Fatalf("expected meow_pet_list_cats ok=true, got %+v", clResponses[1])
	}
	notifyRes, _ := clResponses[2]["result"].(map[string]any)
	notifyStruct, _ := notifyRes["structuredContent"].(map[string]any)
	if notifyStruct["delivered"] != true {
		t.Fatalf("expected meow_pet_notify delivered=true, got %+v", clResponses[2])
	}

	// 3. 验证极速钩子子命令 RunHookCLI（在线投递 + 离线静默返回 0）
	if code := RunHookCLI([]string{"PreInvocation", "--source", "codex"}, strings.NewReader(`{"tool_name":"go test","text":"正在跑测试"}`), port); code != 0 {
		t.Fatalf("expected RunHookCLI online exit 0, got %d", code)
	}
	snapHook := ctrl.StateSnapshot()
	if snapHook.Status != "WORKING" || (snapHook.SpeechText != "正在跑测试" && snapHook.ThinkingText != "正在跑测试") {
		t.Fatalf("expected RunHookCLI event delivered to controller, got status=%q speech=%q thinking=%q", snapHook.Status, snapHook.SpeechText, snapHook.ThinkingText)
	}
	if codeOffline := RunHookCLI([]string{"Stop", "--source", "codex"}, strings.NewReader(`{}`), 1); codeOffline != 0 {
		t.Fatalf("expected RunHookCLI offline to return 0 silently, got %d", codeOffline)
	}
}

func TestV3RetinaGPUMotionDragAndRenderState(t *testing.T) {
	// 1. DefaultPetSettings().PowerSaverFps == 60（默认真 60 FPS，省电模式显式勾选才为 24）
	def := DefaultPetSettings()
	if def.PowerSaverFps != 60 {
		t.Fatalf("expected DefaultPetSettings().PowerSaverFps == 60, got %d", def.PowerSaverFps)
	}
	if DefaultSettings().PowerSaverFps != 60 {
		t.Fatalf("expected DefaultSettings().PowerSaverFps == 60, got %d", DefaultSettings().PowerSaverFps)
	}
	invalidSt := def
	invalidSt.PowerSaverFps = 999
	invalidSt.Sanitize()
	if invalidSt.PowerSaverFps != 60 {
		t.Fatalf("expected invalid PowerSaverFps to sanitize to 60, got %d", invalidSt.PowerSaverFps)
	}
	saverSt := def
	saverSt.PowerSaverFps = 24
	saverSt.Sanitize()
	if saverSt.PowerSaverFps != 24 {
		t.Fatalf("expected explicit PowerSaverFps=24 to be preserved, got %d", saverSt.PowerSaverFps)
	}

	// 2. FrameIntervalMsForMotion 在 PowerSaverFps=24 时对拖拽/跳跃等交互状态无条件返回 16ms (60 FPS)
	if got := FrameIntervalMsForMotion(24, true, true); got != 16 {
		t.Fatalf("expected interactive motion with PowerSaverFps=24 to return 16ms, got %dms", got)
	}
	if got := FrameIntervalMsForMotion(24, true, false); got != 16 {
		t.Fatalf("expected interactive motion even with active=false to return 16ms, got %dms", got)
	}
	if got := FrameIntervalMsForMotion(24, false, true); got != 33 {
		t.Fatalf("expected non-interactive active roam with PowerSaverFps=24 to return 33ms, got %dms", got)
	}
	if got := FrameIntervalMsForMotion(60, false, true); got != 16 {
		t.Fatalf("expected active roam with PowerSaverFps=60 to return 16ms, got %dms", got)
	}
	if got := FrameIntervalMsForMotion(60, false, false); got != 100 {
		t.Fatalf("expected stationary idle to return 100ms, got %dms", got)
	}

	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17994, true)
	defer ctrl.QuitApplication()

	atlas := ctrl.LoadAtlas("dahei", "dahei")
	if atlas == nil || atlas.AtlasID == 0 {
		t.Fatalf("expected non-zero monotonic AtlasID on dahei SpriteAtlas, got %+v", atlas)
	}
	actor := NewCatActor("drag-test", atlas, 0, 0, 1440, 900, 1.0, 600, false)
	for _, st := range []CatMotionState{StateHeld, StateAirborne, StateCoiling, StateTouchdown, StateSprinting} {
		actor.State = st
		if !actor.IsInteractiveMotion() {
			t.Fatalf("expected state %v to be interactive motion", st)
		}
		if FrameIntervalMsForMotion(24, actor.IsInteractiveMotion(), true) != 16 {
			t.Fatalf("expected state %v under PowerSaverFps=24 to run at 16ms", st)
		}
	}
	actor.State = StateStrolling
	actor.Pressing = false
	if actor.IsInteractiveMotion() {
		t.Fatal("expected StateStrolling without Pressing not to be flagged as interactive")
	}

	// 3. StateHeld 拖拽 1 帧 (16ms) 后紧贴目标位置（滞后 < 40%）且释放正常落地/落窗口边
	actor = NewCatActor("drag-lag-test", atlas, 0, 0, 1440, 900, 1.0, 500, false)
	now := 200.0
	actor.PointerDown(500, 820, now)
	// 移动 4.5px（>= 4.0px 新阈值）立即进入 StateHeld
	actor.PointerMove(504.5, 820, now+0.004)
	if actor.State != StateHeld {
		t.Fatalf("expected 4.5px drag (>= 4.0px threshold) to enter StateHeld, got %v", actor.State)
	}

	// 3a. 验证纯 Step(16ms) 本身的指数平滑滞后 < 40%
	startX, startY := actor.HoldX, actor.HoldY
	targetX, targetY := startX+240.0, startY-180.0
	actor.HoldTargetX, actor.HoldTargetY = targetX, targetY
	actor.Step(0.016, now+0.020, "free", "daily")
	lagRatioStepX := math.Abs(targetX-actor.HoldX) / 240.0
	lagRatioStepY := math.Abs(targetY-actor.HoldY) / 180.0
	if lagRatioStepX >= 0.40 || lagRatioStepY >= 0.40 {
		t.Fatalf("expected 1-frame (16ms) StateHeld lag < 40%%, got lagX=%.3f lagY=%.3f", lagRatioStepX, lagRatioStepY)
	}

	// 3b. 验证真实交互链路 PointerMove + Step(16ms) 紧贴跟手（滞后远低于 40%）并驱动 R04H 晃荡帧
	prevX := actor.HoldX
	nextTargetX, nextTargetY := prevX+200.0, actor.HoldY-100.0
	actor.PointerMove(nextTargetX, nextTargetY, now+0.036)
	actor.Step(0.016, now+0.036, "free", "daily")
	combinedLag := math.Abs(nextTargetX-actor.HoldX) / 200.0
	if combinedLag >= 0.40 {
		t.Fatalf("expected PointerMove + 16ms Step lag < 40%%, got %.3f", combinedLag)
	}
	poseHeld := actor.CurrentPoseMode(now+0.036, "daily", false)
	if poseHeld.Row != 4 || (poseHeld.Col != 6 && poseHeld.Col != 7 && poseHeld.Col != 5) {
		t.Fatalf("expected codex-v2-8x11 StateHeld to use R04H cols 5/6/7, got row=%d col=%d", poseHeld.Row, poseHeld.Col)
	}

	// 3c. 验证高空释放进入抛落并正常落地，以及窗口顶边释放正常吸附落窗口边
	actor.PointerUp(nextTargetX, nextTargetY, now+0.052)
	if actor.State != StateAirborne {
		t.Fatalf("expected mid-air release to enter StateAirborne, got %v", actor.State)
	}
	for i := 0; i < 120 && actor.State == StateAirborne; i++ {
		actor.Step(0.016, now+0.068+float64(i)*0.016, "free", "daily")
	}
	if actor.Y != actor.FloorY || (actor.State != StateTouchdown && actor.State != StateResting && actor.State != StateDazed) {
		t.Fatalf("expected released cat to land cleanly on FloorY=%.1f, got Y=%.1f state=%v", actor.FloorY, actor.Y, actor.State)
	}

	bar := ActiveWindowTopBar{Valid: true, Left: 300, Right: 1100, TopY: 460}
	actor.SetActiveWindowTopBar(bar, true)
	_, dispH := actor.DisplaySize()
	perchHoldY := bar.TopY - dispH*(1.0-holdAnchorTopRatio) + 4.0
	actor.PointerDown(actor.X, actor.Y-40, now+3.0)
	actor.PointerMove(640, perchHoldY, now+3.016)
	actor.Step(0.016, now+3.016, "free", "daily")
	actor.HoldX, actor.HoldY = 640, perchHoldY
	actor.PointerUp(640, perchHoldY, now+3.032)
	if !actor.OnWindowPerch || actor.State != StatePerched || math.Abs(actor.Y-bar.TopY) > 0.5 {
		t.Fatalf("expected release near window top bar to perch cleanly at Y=%.1f, got OnWindowPerch=%v state=%v Y=%.1f",
			bar.TopY, actor.OnWindowPerch, actor.State, actor.Y)
	}

	// 验证休眠唤醒超大 dt 被安全钳制在 <= 0.05s，绝不飞出屏幕
	actor.OnWindowPerch = false
	actor.State = StateStrolling
	actor.DestinationX = 1300
	xBefore := actor.X
	actor.Step(8.5, now+12.0, "free", "daily")
	if math.Abs(actor.X-xBefore) > strollSpeed*0.05+3.0 {
		t.Fatalf("expected huge sleep-wake dt=8.5s to clamp to 0.05s, moved %.1fpx", math.Abs(actor.X-xBefore))
	}

	// 4. RenderState() 轻量状态与 StateSnapshot() 严格一致，且零 Packs 深拷贝
	ctrl.ReceiveEvent(PetEvent{
		Source:       "codex",
		Status:       "CODING",
		Badge:        "重构渲染管线",
		Text:         "正在启用 CoreAnimation 满分辨率 GPU 图层",
		ThinkingText: "核对 Retina 图集缓存",
	})

	fullSnap := ctrl.StateSnapshot()
	liteSnap := ctrl.RenderState()
	if !liteSnap.Settings.Equal(fullSnap.Settings) ||
		liteSnap.Status != fullSnap.Status ||
		liteSnap.Badge != fullSnap.Badge ||
		liteSnap.ThinkingText != fullSnap.ThinkingText ||
		liteSnap.SpeechText != fullSnap.SpeechText {
		t.Fatalf("RenderState() mismatch with StateSnapshot():\nlite=%+v\nfull=%+v", liteSnap, fullSnap)
	}

	// 5. 验证原画预乘 GPU 图集与 O(1) 像素透明命中测试（含镜像与旋转逆变换）
	rgba, gw, gh, gcols, grows, gcw, gch := atlas.GPUPremulSheet()
	if len(rgba) != gw*gh*4 || gcols != 8 || grows != 11 || gcw != atlas.CellW || gch != atlas.CellH {
		t.Fatalf("unexpected dahei GPUPremulSheet dimensions: len=%d %dx%d grid=%dx%d cell=%dx%d",
			len(rgba), gw, gh, gcols, grows, gcw, gch)
	}
	poseIdle := PetPose{Row: 0, Col: 0, DrawLeft: 400, DrawTop: 600, DrawW: 132, DrawH: 143}
	if atlas.HitTestPoseOpaque(poseIdle, 401, 601) {
		t.Fatal("expected top-left transparent corner of cell (0,0) not to hit opaque")
	}
	if !atlas.HitTestPoseOpaque(poseIdle, 466, 695) {
		t.Fatal("expected cat torso center to hit opaque in O(1) HitTestPoseOpaque")
	}

	// 验证旧版单图猫自动升格为统一 8×11 (1536×2288) 预乘 GPU 图集及镜像像素命中
	singleImg := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	// 只在左半侧 (x: 24..76, y: 60..150) 画不透明块，验证 Mirrored=true 时命中点精确镜像到右半侧
	for y := 60; y < 150; y++ {
		for x := 24; x < 76; x++ {
			singleImg.SetNRGBA(x, y, color.NRGBA{240, 120, 60, 200})
		}
	}
	singlePNG, _ := encodePNGBytes(singleImg)
	singleAtlas := NewSpriteAtlas(PetVariant{ID: "asym-single", Layout: "single-image", Cols: 1, Rows: 1}, singlePNG)
	sRGBA, sw, sh, scols, srows, _, _ := singleAtlas.GPUPremulSheet()
	if scols != 8 || srows != 11 || sw != 8*StandardCellW || sh != 11*StandardCellH || len(sRGBA) != sw*sh*4 {
		t.Fatalf("expected upgraded single-image GPUPremulSheet to upload unified 8x11 1536x2288 sheet, got %dx%d (%dx%d)", sw, sh, scols, srows)
	}
	pUnmirrored := PetPose{Row: 0, Col: 0, DrawLeft: 100, DrawTop: 100, DrawW: StandardCellW, DrawH: StandardCellH, Mirrored: false}
	if !singleAtlas.HitTestPoseOpaque(pUnmirrored, 150, 200) || singleAtlas.HitTestPoseOpaque(pUnmirrored, 242, 200) {
		t.Fatal("expected unmirrored hit on left half only")
	}
	pMirrored := pUnmirrored
	pMirrored.Mirrored = true
	if singleAtlas.HitTestPoseOpaque(pMirrored, 150, 200) || !singleAtlas.HitTestPoseOpaque(pMirrored, 242, 200) {
		t.Fatal("expected mirrored hit on right half only")
	}
}

func TestRefinementV2AgentNodeScriptSettingsMigrationAndFootPerch(t *testing.T) {
	// ── 精修 1：node + meow-mcp.mjs / 真实存在可执行文件零误报，仅目标确实丢失时才报位置已变动 + 零技术黑话 ──
	tmpHome := t.TempDir()
	tmpMeow := filepath.Join(tmpHome, ".meow-pet")
	t.Setenv("MEOW_PET_HOME", tmpMeow)

	realScript := filepath.Join(tmpHome, "cli", "meow-mcp.mjs")
	if err := os.MkdirAll(filepath.Dir(realScript), 0o755); err != nil {
		t.Fatalf("mkdir cli: %v", err)
	}
	if err := os.WriteFile(realScript, []byte("#!/usr/bin/env node\n"), 0o755); err != nil {
		t.Fatalf("write meow-mcp.mjs: %v", err)
	}
	oldInstalledExe := filepath.Join(tmpHome, "OldDir", "MeowPet")
	if err := os.MkdirAll(filepath.Dir(oldInstalledExe), 0o755); err != nil {
		t.Fatalf("mkdir OldDir: %v", err)
	}
	if err := os.WriteFile(oldInstalledExe, []byte("binary"), 0o755); err != nil {
		t.Fatalf("write oldInstalledExe: %v", err)
	}

	agyDir := filepath.Join(tmpHome, ".gemini", "config", "plugins", "meow-pet")
	codexDir := filepath.Join(tmpHome, ".codex")
	qoderDir := filepath.Join(tmpHome, ".qoder")
	for _, d := range []string{agyDir, codexDir, qoderDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	// Antigravity 使用 command: "node" + 真实存在的 meow-mcp.mjs
	_ = os.WriteFile(filepath.Join(agyDir, "mcp_config.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meow-pet":{"command":"node","args":[%q]}}}`, realScript)), 0o644)
	// Codex 使用 command = "node" + 真实存在的 meow-mcp.mjs
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(fmt.Sprintf("[mcp_servers.meow-pet]\ncommand = \"node\"\nargs = [%q]\n", realScript)), 0o644)
	// Qoder 指向另一处但磁盘上依然真实存在的 MeowPet 可执行文件
	_ = os.WriteFile(filepath.Join(qoderDir, "mcp.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meowpet":{"command":%q,"args":["mcp"]}}}`, oldInstalledExe)), 0o644)

	env := AgentEnv{
		HomeDir:        tmpHome,
		MeowHomeDir:    tmpMeow,
		ExecutablePath: "/Applications/MeowPet.app/Contents/MacOS/MeowPet",
		Port:           17920,
		GOOS:           "darwin",
	}
	stValid := env.Status()
	for _, c := range stValid.Clients {
		if strings.Contains(c.Detail, "二进制") {
			t.Fatalf("client %s detail must never contain developer jargon '二进制': %q", c.ID, c.Detail)
		}
		if c.ID == "antigravity" || c.ID == "codex" {
			if !c.Connected || c.PathDrift {
				t.Fatalf("expected %s with existing node script target to have connected=true and pathDrift=false, got %+v", c.ID, c)
			}
			if c.Detail != "已正常联动，无需额外配置" {
				t.Fatalf("expected %s friendly connected detail, got %q", c.ID, c.Detail)
			}
		} else if c.ID == "qoder" {
			// 旧可执行文件虽未删除但与当前 ExecutablePath 不同时，必须标记 PathDrift=true 提醒一键更新
			if !c.Connected || !c.PathDrift {
				t.Fatalf("expected qoder pointing to undeleted old executable != ExecutablePath to report connected=true and pathDrift=true, got %+v", c)
			}
			if c.Detail != "原程序位置已移动或删除，点右侧按钮更新即可恢复" {
				t.Fatalf("expected qoder friendly drift detail, got %q", c.Detail)
			}
		}
	}

	// 当脚本与旧程序被移动/删除（磁盘上确实不存在）时，才准确标记 pathDrift == true 并给出通俗提示
	_ = os.Remove(realScript)
	_ = os.Remove(oldInstalledExe)
	stMoved := env.Status()
	for _, c := range stMoved.Clients {
		if strings.Contains(c.Detail, "二进制") {
			t.Fatalf("client %s drift detail must never contain '二进制': %q", c.ID, c.Detail)
		}
		if c.ID == "antigravity" || c.ID == "codex" || c.ID == "qoder" {
			if !c.Connected || !c.PathDrift {
				t.Fatalf("expected %s with deleted target to report pathDrift=true, got %+v", c.ID, c)
			}
			if c.Detail != "原程序位置已移动或删除，点右侧按钮更新即可恢复" {
				t.Fatalf("expected %s friendly drift detail, got %q", c.ID, c.Detail)
			}
		}
	}

	// ── 精修 2：旧版无 settingsVersion 且 powerSaverFps=24 自动迁移为 60 并置 version=2，后续用户改回 24 永久尊重 ──
	storeHome := t.TempDir()
	t.Setenv("MEOW_PET_HOME", storeHome)
	legacySettingsPath := filepath.Join(storeHome, "settings.json")
	legacyJSON := `{"packId":"dahei","variantId":"dahei","roam":"free","temperament":"daily","mainScale":1,"subagentScale":0.75,"powerSaverFps":24,"perchOnWindows":true}`
	if err := os.WriteFile(legacySettingsPath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy settings.json: %v", err)
	}
	ps := NewPackStore()
	migrated := ps.LoadSettings()
	if migrated.PowerSaverFps != 60 || migrated.SettingsVersion != 3 {
		t.Fatalf("expected legacy settings (no settingsVersion, powerSaverFps=24) to migrate to 60 & version=2, got fps=%d ver=%d", migrated.PowerSaverFps, migrated.SettingsVersion)
	}
	diskAfterMigrate, err := os.ReadFile(legacySettingsPath)
	if err != nil {
		t.Fatalf("read migrated settings.json: %v", err)
	}
	var rawMigrated map[string]any
	_ = json.Unmarshal(diskAfterMigrate, &rawMigrated)
	if rawMigrated["settingsVersion"] != float64(3) || rawMigrated["powerSaverFps"] != float64(60) {
		t.Fatalf("expected migrated settings persisted on disk with settingsVersion=2 & powerSaverFps=60, got %+v", rawMigrated)
	}
	// 用户主动开启省电模式（24），再次加载必须尊重用户选择保持 24
	migrated.PowerSaverFps = 24
	if err := ps.SaveSettings(migrated); err != nil {
		t.Fatalf("SaveSettings user explicit 24: %v", err)
	}
	reloadedUserChoice := ps.LoadSettings()
	if reloadedUserChoice.PowerSaverFps != 24 || reloadedUserChoice.SettingsVersion != 3 {
		t.Fatalf("expected explicit user powerSaverFps=24 with settingsVersion=2 to stay 24 on reload, got fps=%d ver=%d", reloadedUserChoice.PowerSaverFps, reloadedUserChoice.SettingsVersion)
	}

	// ── 精修 3：底部 20% 透明留白 8×11 精灵图 FootBottomRatio == 0.80，停靠 TopY=300 窗口顶边时轻压窗檐 2.5pt ──
	const cellW, cellH = 200, 200
	paddedSheet := image.NewNRGBA(image.Rect(0, 0, cellW*8, cellH*11))
	// 每格仅在 y=[32..159] 绘制不透明猫身与脚掌，底部 y=[160..199] 共 40 行（严格 20%）全透明留白
	for r := 0; r < 11; r++ {
		for c := 0; c < 8; c++ {
			ox, oy := c*cellW, r*cellH
			for y := 32; y < 160; y++ {
				for x := 56; x < 144; x++ {
					paddedSheet.SetNRGBA(ox+x, oy+y, color.NRGBA{40, 42, 48, 255})
				}
			}
		}
	}
	paddedPNG, err := encodePNGBytes(paddedSheet)
	if err != nil {
		t.Fatalf("encode padded sheet: %v", err)
	}
	paddedAtlas := NewSpriteAtlas(PetVariant{
		ID: "padded-cat", Name: "长毛奶牛猫", Layout: "codex-v2-8x11",
		FrameWidth: cellW, FrameHeight: cellH, Cols: 8, Rows: 11,
	}, paddedPNG)
	gotFootRatio := paddedAtlas.FootBottomRatio(0, 0)
	if math.Abs(gotFootRatio-0.80) > 0.005 {
		t.Fatalf("expected FootBottomRatio(0,0) == 0.80 for 20%% bottom transparent margin, got %.4f", gotFootRatio)
	}

	actor := NewCatActor("perch-tight-test", paddedAtlas, 0, 0, 1440, 900, 1.0, 600, false)
	if math.Abs(actor.FloorY-(900.0-2.0)) > 0.01 {
		t.Fatalf("expected desktop FloorY == workB - 2.0 (898.0), got %.2f", actor.FloorY)
	}
	topBar := ActiveWindowTopBar{Valid: true, Left: 200, Right: 1000, TopY: 300}
	actor.SetActiveWindowTopBar(topBar, true)
	actor.OnWindowPerch = true
	actor.Y = 300
	actor.State = StatePerched
	actor.ElapsedT = 0 // breath = 0

	pose := actor.CurrentPose(10.0, "daily")
	if pose.Frame == nil {
		t.Fatal("expected non-nil rendered software frame in CurrentPose")
	}
	// 实测渲染帧中最低不透明脚底像素行，换算真实屏幕 Y 坐标
	maxOpaqueRow := -1
	fb := pose.Frame.Bounds()
	for y := 0; y < fb.Dy(); y++ {
		rowOff := y * pose.Frame.Stride
		for x := 0; x < fb.Dx(); x++ {
			if pose.Frame.Pix[rowOff+x*4+3] > 24 {
				maxOpaqueRow = y
			}
		}
	}
	if maxOpaqueRow < 0 {
		t.Fatal("expected opaque pixels in rendered pose.Frame")
	}
	actualFootScreenY := pose.DrawTop + float64(maxOpaqueRow+1)
	paddedFyCore, _, _ := paddedAtlas.FootContactMetrics(0, 0, false)
	actualPawCoreY := pose.DrawTop + float64(pose.DrawH)*paddedFyCore
	const expPerchTuck = 2.5
	expPerchRY := clampFloat(132.0*0.022, 2.2, 3.2)
	expPerchShadowY := 300.0 + 1.0
	if math.Abs(actualPawCoreY-(300.0+expPerchTuck)) > 0.05 || actualFootScreenY < 300.0+1.5 || actualFootScreenY > 300.0+3.5 {
		t.Fatalf("expected perched paw core Y=%.2f (300+2.5) and lowest opaque foot Y in [301.5, 303.5], got core=%.2f foot=%.2f (DrawTop=%.2f, DrawH=%d, maxOpaqueRow=%d)",
			300.0+expPerchTuck, actualPawCoreY, actualFootScreenY, pose.DrawTop, pose.DrawH, maxOpaqueRow)
	}
	if math.Abs(pose.ShadowY-expPerchShadowY) > 0.02 || math.Abs(pose.ShadowRY-expPerchRY) > 0.02 {
		t.Fatalf("expected perched ShadowY=%.2f and ShadowRY=%.3f, got Y=%.2f RY=%.3f", expPerchShadowY, expPerchRY, pose.ShadowY, pose.ShadowRY)
	}
	// 验证 HitTest 精确覆盖猫身与轻压窗檐的猫爪，且猫耳上方远端空白不再误命中
	if !actor.HitTest(actor.X, pose.DrawTop+8) || !actor.HitTest(actor.X, 300.0) {
		t.Fatalf("expected HitTest to cover adjusted cat body and perched paws (DrawTop=%.2f)", pose.DrawTop)
	}
	if actor.HitTest(actor.X, 300.0-float64(pose.DrawH)+2.0) {
		t.Fatalf("expected empty air 20pt above shifted cat ears not to falsely trigger HitTest")
	}

	// 验证腾空态（StateAirborne）与 codex-v2-8x11 拎起/跳跃帧返回 1.0，散步/呼吸帧脚底比例恒定不乱跳
	daheiAtlas := ps.LoadTestDaheiAtlasHelper(t)
	if daheiAtlas.FootBottomRatio(4, 2) != 1.0 || daheiAtlas.FootBottomRatio(4, 5) != 1.0 {
		t.Fatalf("expected airborne/held frames to return FootBottomRatio == 1.0, got %.2f / %.2f",
			daheiAtlas.FootBottomRatio(4, 2), daheiAtlas.FootBottomRatio(4, 5))
	}
	rRest := daheiAtlas.FootBottomRatio(0, 0)
	for col := 0; col < 8; col++ {
		if daheiAtlas.FootBottomRatio(0, col) != rRest || daheiAtlas.FootBottomRatio(1, col) != rRest || daheiAtlas.FootBottomRatio(2, col) != rRest {
			t.Fatalf("expected idle/blink/walk frames to keep rock-solid constant foot ratio %.4f, col=%d", rRest, col)
		}
	}

	// ── 精修 1/2/4 内存级 HTTP Handler 全链路核验（零回环端口依赖，沙盒内直接跑通）──
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_DEV_WORKSHOP", "1")
	_ = os.WriteFile(legacySettingsPath, []byte(legacyJSON), 0o644) // 再次写入旧版 v1 配置验证 AppController 启动自动迁移
	ctrl := NewAppController(17991, true)
	defer ctrl.QuitApplication()
	ctrl.bridge.agentEnv = &env

	recReq := func(method, path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		return rr
	}

	rrState := recReq(http.MethodGet, "/api/state", "")
	if rrState.Code != http.StatusOK || !strings.Contains(rrState.Body.String(), `"powerSaverFps":60`) || !strings.Contains(rrState.Body.String(), `"settingsVersion":3`) {
		t.Fatalf("expected /api/state to reflect migrated powerSaverFps=60 & settingsVersion=2, got %d %s", rrState.Code, rrState.Body.String())
	}

	rrAgents := recReq(http.MethodGet, "/api/agents/status", "")
	if rrAgents.Code != http.StatusOK || strings.Contains(rrAgents.Body.String(), "二进制") || !strings.Contains(rrAgents.Body.String(), "原程序位置已移动或删除，点右侧按钮更新即可恢复") {
		t.Fatalf("unexpected /api/agents/status response: %d %s", rrAgents.Code, rrAgents.Body.String())
	}
	// 点击「更新位置」（POST /api/agents/connect）一键修复 Antigravity 失效路径后，pathDrift 立即归零
	rrFixAgy := recReq(http.MethodPost, "/api/agents/connect", `{"client":"antigravity"}`)
	if rrFixAgy.Code != http.StatusOK {
		t.Fatalf("expected antigravity connect/repair 200, got %d %s", rrFixAgy.Code, rrFixAgy.Body.String())
	}
	var afterFix AgentStatusResponse
	_ = json.Unmarshal(recReq(http.MethodGet, "/api/agents/status", "").Body.Bytes(), &afterFix)
	for _, c := range afterFix.Clients {
		if c.ID == "antigravity" && (!c.Connected || c.PathDrift || c.Detail != "已正常联动，无需额外配置") {
			t.Fatalf("expected antigravity after repair to be connected with pathDrift=false, got %+v", c)
		}
	}

	// 验证工坊 HTML / JS 文案彻底更新为通俗表达，零旧黑话残留
	htmlBody := recReq(http.MethodGet, "/workshop", "").Body.String()
	if !strings.Contains(htmlBody, "当前正从临时目录运行，建议拖进「应用程序」后再接入") {
		t.Fatalf("expected updated temporary dir notice in workshop/index.html")
	}
	appJS := recReq(http.MethodGet, "/workshop/app.js", "").Body.String()
	kitJS := recReq(http.MethodGet, "/workshop/prompt-kit.js", "").Body.String()
	if !strings.Contains(appJS, "更新位置") || !strings.Contains(kitJS, "位置已变动") ||
		strings.Contains(appJS, "修复路径") || strings.Contains(kitJS, "路径需修复") {
		t.Fatalf("expected updated friendly labels (位置已变动 / 更新位置) and zero legacy labels in workshop JS")
	}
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

func TestMeowPetV2FirstPrinciplesNormalizeShadowStatesPosesAndTelemetry(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17992, true)
	defer ctrl.QuitApplication()

	doRec := func(method, path string, payload any) (int, map[string]any) {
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

	// ── 1. 跨动作猫咪大小自动统一算法（NormalizeAcrossPoses + POST /api/workshop/normalize-poses）──
	// 模拟实测问题：端坐 120×177 vs 高大侧面行走 172×166（走路原始等效体量比端坐大 ~17%，面积大 ~35%）
	rawPoses := map[string]*image.NRGBA{
		"idle_open":    makeSolidPoseFixture(84, 136, 0, color.NRGBA{40, 42, 48, 255}),
		"walk_right_0": makeSolidPoseFixture(172, 166, 0, color.NRGBA{44, 46, 52, 255}),
		"walk_right_1": makeSolidPoseFixture(170, 164, 0, color.NRGBA{44, 46, 52, 255}),
		"walk_right_2": makeSolidPoseFixture(172, 166, 0, color.NRGBA{44, 46, 52, 255}),
		"walk_right_3": makeSolidPoseFixture(168, 165, 0, color.NRGBA{44, 46, 52, 255}),
		"read":         makeSolidPoseFixture(156, 142, 0, color.NRGBA{48, 50, 56, 255}),
		"sleep":        makeSolidPoseFixture(152, 134, 0, color.NRGBA{52, 54, 60, 255}),
		"jump":         makeSolidPoseFixture(140, 150, 0, color.NRGBA{56, 58, 64, 255}),
	}
	// 使用真实 120×177 与 172×166 对比组做专项精度断言
	sit120 := makeSolidPoseFixture(120, 177, 0, color.NRGBA{40, 42, 48, 255})
	walk172_0 := makeSolidPoseFixture(172, 166, 0, color.NRGBA{44, 46, 52, 255})
	walk172_1 := makeSolidPoseFixture(170, 165, 0, color.NRGBA{44, 46, 52, 255})
	walk172_2 := makeSolidPoseFixture(172, 167, 0, color.NRGBA{44, 46, 52, 255})
	walk172_3 := makeSolidPoseFixture(169, 166, 0, color.NRGBA{44, 46, 52, 255})
	normBench, benchScales := NormalizeAcrossPoses(map[string]*image.NRGBA{
		"idle_open":    sit120,
		"walk_right_0": walk172_0,
		"walk_right_1": walk172_1,
		"walk_right_2": walk172_2,
		"walk_right_3": walk172_3,
	})
	s0 := benchScales["walk_right_0"]
	for i := 1; i < 4; i++ {
		sk := benchScales[fmt.Sprintf("walk_right_%d", i)]
		if math.Abs(sk-s0) > 1e-9 {
			t.Fatalf("expected all 4 walk_right gait frames to share identical scale %.6f, got walk_right_%d=%.6f", s0, i, sk)
		}
	}
	mSitAfter := measurePoseCore(normBench["idle_open"])
	for i := 0; i < 4; i++ {
		mWalkAfter := measurePoseCore(normBench[fmt.Sprintf("walk_right_%d", i)])
		relErr := math.Abs(mWalkAfter.coreSize-mSitAfter.coreSize) / mSitAfter.coreSize
		if relErr >= 0.10 {
			t.Fatalf("expected normalized 172x166 walk vs 120x177 sit coreSize error < 10%%, got %.2f%% (sit=%.2f walk=%.2f scale=%.3f)",
				relErr*100.0, mSitAfter.coreSize, mWalkAfter.coreSize, s0)
		}
	}
	normAll, _ := NormalizeAcrossPoses(rawPoses)
	mAnchor := measurePoseCore(normAll["idle_open"])
	mRead := measurePoseCore(normAll["read"])
	mSleep := measurePoseCore(normAll["sleep"])
	if mRead.coreH > 0.74*mAnchor.coreH+2.5 {
		t.Fatalf("expected crouch read coreH <= 0.74*anchorH, got read=%.1f anchor=%.1f", mRead.coreH, mAnchor.coreH)
	}
	if mSleep.coreH > 0.64*mAnchor.coreH+2.5 {
		t.Fatalf("expected curled sleep coreH <= 0.64*anchorH, got sleep=%.1f anchor=%.1f", mSleep.coreH, mAnchor.coreH)
	}

	codeNorm, respNorm := doRec(http.MethodPost, "/api/workshop/normalize-poses", map[string]any{
		"poses": []map[string]any{
			{"key": "idle_open", "imageBase64": encodeTestNRGBADataURL(t, sit120)},
			{"key": "walk_right_0", "imageBase64": encodeTestNRGBADataURL(t, walk172_0)},
		},
	})
	if codeNorm != 200 || respNorm["ok"] != true {
		t.Fatalf("POST /api/workshop/normalize-poses failed: %d %+v", codeNorm, respNorm)
	}
	normList, _ := respNorm["poses"].([]any)
	if len(normList) != 2 {
		t.Fatalf("expected 2 normalized poses in response, got %d", len(normList))
	}
	p1Map, _ := normList[1].(map[string]any)
	if scApp, _ := p1Map["scaleApplied"].(float64); scApp <= 0.64 || scApp >= 1.0 {
		t.Fatalf("expected oversized walk_right_0 scaleApplied < 1.0, got %.4f", scApp)
	}

	// ── 2. 贴地接触阴影：去尾巴横向区间 + 真实爪底扫描、底面防 Dock 裁切、窗檐紧贴 +1.0pt 与离地收缩淡出 ──
	tailCat := makeSolidPoseFixture(84, 120, 26, color.NRGBA{35, 37, 42, 255})
	tailPNG, _ := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": tailCat}))
	tailAtlas := NewSpriteAtlas(PetVariant{
		ID: "tail-cat", Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 1,
	}, tailPNG)
	fyCore, flCore, frCore := tailAtlas.FootContactMetrics(0, 0, false)
	// 身体底行在 y=182 (208-26=182, 182/208 = 0.8750)，右侧边缘细尾巴垂到 y=208 (1.0000)；[x05, x95] 排除侧尾后精准锚定 0.8750
	if math.Abs(fyCore-(182.0/208.0)) > 0.01 {
		t.Fatalf("expected de-tailed footYRatio to match exact paw bottom 182/208 (0.8750), got %.4f (fl=%.3f fr=%.3f)", fyCore, flCore, frCore)
	}

	shadowActor := NewCatActor("shadow-test", tailAtlas, 0, 0, 1440, 900, 1.0, 600, false)
	floorPose := shadowActor.CurrentPoseMode(10.0, "daily", false)
	floorActualPawY := floorPose.DrawTop + float64(floorPose.DrawH)*fyCore
	expFloorRY := clampFloat(132.0*0.036, 3.6, 5.4)
	expFloorShadowY := math.Min(shadowActor.FloorY-1.5, floorActualPawY-expFloorRY*0.55)
	if math.Abs(floorPose.ShadowRY-expFloorRY) > 0.02 || math.Abs(floorPose.ShadowY-expFloorShadowY) > 0.02 {
		t.Fatalf("expected desktop ShadowY == min(floor-1.5, actualPawY-0.55*RY) (%.2f, RY=%.2f), got Y=%.2f RY=%.2f",
			expFloorShadowY, expFloorRY, floorPose.ShadowY, floorPose.ShadowRY)
	}
	floorAlpha := floorPose.ShadowAlpha
	floorRX := floorPose.ShadowRX

	perchBar := ActiveWindowTopBar{Valid: true, Left: 200, Right: 1000, TopY: 340.0}
	shadowActor.SetActiveWindowTopBar(perchBar, true)
	shadowActor.OnWindowPerch = true
	shadowActor.Y = 340.0
	shadowActor.State = StatePerched
	perchPose := shadowActor.CurrentPoseMode(10.0, "daily", false)
	expPerchRY2 := clampFloat(132.0*0.022, 2.2, 3.2)
	expPerchShadowY2 := perchBar.TopY + 1.0
	perchActualPawY := perchPose.DrawTop + float64(perchPose.DrawH)*fyCore
	if math.Abs(perchPose.ShadowY-expPerchShadowY2) > 0.02 || math.Abs(perchPose.ShadowRY-expPerchRY2) > 0.02 {
		t.Fatalf("expected perched ShadowY=%.2f & ShadowRY=%.3f, got Y=%.2f RY=%.3f",
			expPerchShadowY2, expPerchRY2, perchPose.ShadowY, perchPose.ShadowRY)
	}
	if math.Abs(perchActualPawY-(perchBar.TopY+2.5)) > 0.05 {
		t.Fatalf("expected perched actualPawY=%.2f (TopY+2.5), got %.2f", perchBar.TopY+2.5, perchActualPawY)
	}

	// 起跳升空与高处拎起阴影收缩淡出
	shadowActor.OnWindowPerch = false
	shadowActor.State = StateAirborne
	shadowActor.Y = shadowActor.FloorY - 90.0
	airPose := shadowActor.CurrentPoseMode(10.5, "daily", false)
	if airPose.ShadowRX >= floorRX || airPose.ShadowAlpha >= floorAlpha {
		t.Fatalf("expected airborne shadow to shrink & fade (RX %.2f < %.2f, Alpha %.2f < %.2f)",
			airPose.ShadowRX, floorRX, airPose.ShadowAlpha, floorAlpha)
	}
	shadowActor.State = StateHeld
	shadowActor.HoldX, shadowActor.HoldY = 600, shadowActor.FloorY-340.0
	heldHighPose := shadowActor.CurrentPoseMode(11.0, "daily", false)
	if heldHighPose.ShadowAlpha > 0.02 {
		t.Fatalf("expected high StateHeld shadow alpha to fade smoothly to ~0, got %.4f", heldHighPose.ShadowAlpha)
	}

	// ── 3. 窗口顶边停稳 1.5s 纯 IDLE 自动趴卧 Row 8 (read) + 桌面底部三段渐进放松 + 奔跑前倾 ──
	daheiAtlas := ctrl.Store().LoadTestDaheiAtlasHelper(t)
	if !daheiAtlas.HasGazeRows {
		t.Fatal("expected built-in dahei template to auto-detect HasGazeRows == true")
	}
	liveCat := NewCatActor("state-machine-cat", daheiAtlas, 0, 0, 1440, 900, 1.0, 560, false)
	liveCat.SetActiveWindowTopBar(perchBar, true)
	liveCat.OnWindowPerch = true
	liveCat.Y = perchBar.TopY
	liveCat.State = StatePerched
	liveCat.StateElapsed = 0.4
	if pEarly := liveCat.CurrentPoseMode(20.0, "daily", false); pEarly.Row != 0 {
		t.Fatalf("expected perched cat at 0.4s (<1.2s) to stay upright Row 0, got Row %d", pEarly.Row)
	}
	for i := 0; i < 24; i++ {
		liveCat.Step(0.05, 20.05+float64(i)*0.05, "free", "daily")
	}
	// 此时 StateElapsed >= 1.5s，纯 IDLE 模式必须自动进入 Row 8 (read 趴卧陪伴)
	if pPerched15 := liveCat.CurrentPoseMode(21.5, "daily", false); pPerched15.Row != 8 {
		t.Fatalf("expected perched cat settled >=1.5s in IDLE mode to select Row 8 (read), got Row %d", pPerched15.Row)
	}
	// 鼠标移近猫附近时短暂抬头张望，移开 >3s 后自动重新趴回 Row 8
	liveCat.UpdateCursor(liveCat.X+70, liveCat.Y-60, 22.0)
	if pAlert := liveCat.CurrentPoseMode(22.1, "daily", false); pAlert.Row == 8 {
		t.Fatalf("expected perched cat to lift head when cursor approaches nearby, still got Row 8")
	}
	if pReturn := liveCat.CurrentPoseMode(25.5, "daily", false); pReturn.Row != 8 {
		t.Fatalf("expected perched cat to crouch back to Row 8 3s after cursor leaves, got Row %d", pReturn.Row)
	}

	// 桌面底部三段渐进放松：0..90s 端坐 -> 90..240s Row 8 (read) -> >240s Row 6 (sleep)
	floorCat := NewCatActor("floor-relax-cat", daheiAtlas, 0, 0, 1440, 900, 1.0, 700, false)
	floorCat.RelaxElapsed = 30.0
	if pStage1 := floorCat.CurrentPoseMode(40.0, "daily", false); pStage1.Row != 0 {
		t.Fatalf("expected desktop 30s IDLE to sit upright Row 0, got Row %d", pStage1.Row)
	}
	floorCat.RelaxElapsed = 120.0
	if pStage2 := floorCat.CurrentPoseMode(130.0, "daily", false); pStage2.Row != 8 {
		t.Fatalf("expected desktop 120s (90..240s) IDLE to enter Row 8 (read crouch), got Row %d", pStage2.Row)
	}
	floorCat.RelaxElapsed = 240.0
	floorCat.Step(0.05, 255.0, "off", "daily")
	if floorCat.State != StateNapping {
		t.Fatalf("expected desktop >240s IDLE to enter StateNapping, got %v", floorCat.State)
	}
	if pStage3 := floorCat.CurrentPoseMode(255.1, "daily", false); pStage3.Row != 6 {
		t.Fatalf("expected desktop >240s napping cat to render Row 6 (sleep), got Row %d", pStage3.Row)
	}
	floorCat.UpdateCursor(floorCat.X+50, floorCat.Y-40, 260.0)
	if floorCat.State == StateNapping {
		t.Fatal("expected napping cat to wake gently when user cursor approaches")
	}

	// 奔跑态 StateSprinting：12.5 fps + 3.5° 前倾
	floorCat.State = StateSprinting
	floorCat.Facing = 1
	floorCat.ElapsedT = 0.08 // floor(0.08 * 12.5) = 1
	pSprint := floorCat.CurrentPoseMode(262.0, "daily", false)
	if pSprint.Row != 1 || pSprint.Col != 1 || math.Abs(pSprint.TiltDeg-3.5) > 0.01 {
		t.Fatalf("expected StateSprinting at t=0.08 facing right to hit Row 1 Col 1 with TiltDeg=3.5, got r=%d c=%d tilt=%.2f",
			pSprint.Row, pSprint.Col, pSprint.TiltDeg)
	}

	// ── 4. 4 帧步态、4 帧毛线、4/8 向张望写入 codex-v2-8x11 与 ReadCatPoses 完整往返 + 旧猫兼容 ──
	makeMarkerPose := func(r, g, b uint8) string {
		im := makeSolidPoseFixture(96, 128, 0, color.NRGBA{r, g, b, 255})
		return encodeTestNRGBADataURL(t, im)
	}
	progFrames := map[string]string{
		"idle_open":    makeMarkerPose(30, 40, 50),
		"idle_blink":   makeMarkerPose(32, 42, 52),
		"read":         makeMarkerPose(34, 44, 54),
		"sleep":        makeMarkerPose(36, 46, 56),
		"wave":         makeMarkerPose(38, 48, 58),
		"jump":         makeMarkerPose(40, 50, 60),
		"hold":         makeMarkerPose(42, 52, 62),
		"tilt":         makeMarkerPose(44, 54, 64),
		"walk_right_0": makeMarkerPose(210, 20, 10),
		"walk_right_1": makeMarkerPose(20, 210, 10),
		"walk_right_2": makeMarkerPose(20, 30, 210),
		"walk_right_3": makeMarkerPose(210, 190, 10),
		"yarn_0":       makeMarkerPose(180, 40, 140),
		"yarn_1":       makeMarkerPose(140, 40, 180),
		"yarn_2":       makeMarkerPose(40, 180, 140),
		"yarn_3":       makeMarkerPose(190, 110, 40),
		"gaze_up":      makeMarkerPose(240, 100, 100),
		"gaze_right":   makeMarkerPose(100, 240, 100),
		"gaze_down":    makeMarkerPose(100, 100, 240),
		"gaze_left":    makeMarkerPose(240, 240, 100),
	}
	cP4, rP4 := doRec(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"name":              "渐进四向橘",
		"packId":            "prog-pack",
		"variantId":         "prog-cat",
		"skipAutoNormalize": true,
		"frames":            progFrames,
	})
	if cP4 != 200 || rP4["ok"] != true {
		t.Fatalf("progressive 4-dir commit failed: %d %+v", cP4, rP4)
	}
	_, var4, raw4 := ctrl.Store().ResolveVariant("prog-pack", "prog-cat")
	if var4.WalkFrames != 4 || var4.YarnFrames != 4 || var4.GazeDirs != 4 || var4.Asymmetric {
		t.Fatalf("expected WalkFrames=4 YarnFrames=4 GazeDirs=4 Asymmetric=false, got %+v", var4)
	}
	atlasProg4 := NewSpriteAtlas(var4, raw4)
	if !atlasProg4.HasGazeRows || !atlasProg4.HasYarnRow || atlasProg4.Asymmetric {
		t.Fatalf("expected atlasProg4 HasGazeRows=true HasYarnRow=true Asymmetric=false, got %+v", atlasProg4)
	}
	// 校验毛线均匀流畅 4 拍闭环节奏：240ms -> 220ms -> 230ms -> 260ms（每拍 220–260ms，消除急停急加速跳帧感）
	if yarnPlayFrameMs[0]+yarnPlayFrameMs[1] != 240 ||
		yarnPlayFrameMs[2]+yarnPlayFrameMs[3] != 220 ||
		yarnPlayFrameMs[4]+yarnPlayFrameMs[5] != 230 ||
		yarnPlayFrameMs[6]+yarnPlayFrameMs[7] != 260 {
		t.Fatalf("unexpected yarnPlayFrameMs rhythm: %v", yarnPlayFrameMs)
	}

	// 升级追加斜向 4 格（8 向张望）+ 不对称左走 4 格，验证无损增量合并与 ReadCatPoses 全量 28 格往返
	cP8, rP8 := doRec(http.MethodPost, "/api/workshop/commit-batches", map[string]any{
		"packId":            "prog-pack",
		"variantId":         "prog-cat",
		"skipAutoNormalize": true,
		"frames": map[string]string{
			"gaze_ur":     makeMarkerPose(250, 150, 80),
			"gaze_dr":     makeMarkerPose(80, 250, 150),
			"gaze_dl":     makeMarkerPose(150, 80, 250),
			"gaze_ul":     makeMarkerPose(220, 160, 220),
			"walk_left_0": makeMarkerPose(90, 190, 230),
			"walk_left_1": makeMarkerPose(95, 185, 225),
			"walk_left_2": makeMarkerPose(100, 180, 220),
			"walk_left_3": makeMarkerPose(105, 175, 215),
		},
	})
	if cP8 != 200 || rP8["ok"] != true {
		t.Fatalf("progressive 8-dir + asymmetric upgrade failed: %d %+v", cP8, rP8)
	}
	_, var8, raw8 := ctrl.Store().ResolveVariant("prog-pack", "prog-cat")
	if var8.WalkFrames != 4 || var8.YarnFrames != 4 || var8.GazeDirs != 8 || !var8.Asymmetric {
		t.Fatalf("expected upgraded WalkFrames=4 YarnFrames=4 GazeDirs=8 Asymmetric=true, got %+v", var8)
	}
	sheet8Img, _, err := image.Decode(bytes.NewReader(raw8))
	if err != nil {
		t.Fatalf("decode upgraded sheet8: %v", err)
	}
	sheet8 := toNRGBA(sheet8Img)
	// 验证 Row 1 步态 4 帧循环 [0,1,2,3,0,1,2,3] 与 Row 7 毛线 [0,0,1,1,2,2,3,3]
	centerColor := func(row, col int) color.NRGBA {
		return sheet8.NRGBAAt(col*StandardCellW+StandardCellW/2, row*StandardCellH+130)
	}
	if centerColor(1, 0).R < 190 || centerColor(1, 1).G < 190 || centerColor(1, 2).B < 190 || centerColor(1, 4).R < 190 {
		t.Fatalf("expected Row 1 4-frame cycle [0,1,2,3,0,1,2,3], got c0=%v c1=%v c2=%v c4=%v",
			centerColor(1, 0), centerColor(1, 1), centerColor(1, 2), centerColor(1, 4))
	}
	if centerColor(7, 0) != centerColor(7, 1) || centerColor(7, 2) != centerColor(7, 3) || centerColor(7, 0) == centerColor(7, 2) {
		t.Fatalf("expected Row 7 yarn [0,0,1,1,2,2,3,3] pairing, got c0=%v c1=%v c2=%v", centerColor(7, 0), centerColor(7, 1), centerColor(7, 2))
	}

	cRead8, rRead8 := doRec(http.MethodGet, "/api/workshop/cat-poses?packId=prog-pack&variantId=prog-cat", nil)
	if cRead8 != 200 || rRead8["ok"] != true {
		t.Fatalf("ReadCatPoses prog-cat failed: %d %+v", cRead8, rRead8)
	}
	frames28, _ := rRead8["frames"].(map[string]any)
	if len(frames28) != 28 {
		t.Fatalf("expected ReadCatPoses to round-trip all 28 core + optional poses, got %d", len(frames28))
	}

	// 模拟已存在的旧版「测试」猫（cat-117556，磁盘存旧键 walk_right/walk_left/yarn/gaze 且无 WalkFrames 元数据）100% 向后兼容
	legacyPackDir := filepath.Join(ctrl.Store().PacksDir, "my-cats")
	legacyPosesDir := filepath.Join(legacyPackDir, "poses", "cat-117556")
	_ = os.MkdirAll(filepath.Join(legacyPackDir, "cat-117556"), 0o755)
	_ = os.MkdirAll(legacyPosesDir, 0o755)
	legacyCellBytes, _ := encodePNGBytes(makeSolidPoseFixture(92, 128, 0, color.NRGBA{80, 90, 105, 255}))
	for _, lk := range []string{"idle_open", "idle_blink", "walk_right", "walk_left", "wave", "jump", "hold", "tilt", "sleep", "yarn", "read", "gaze"} {
		_ = os.WriteFile(filepath.Join(legacyPosesDir, lk+".png"), legacyCellBytes, 0o644)
	}
	_ = os.WriteFile(filepath.Join(legacyPackDir, "cat-117556", "spritesheet.png"), raw4, 0o644)
	_ = os.WriteFile(filepath.Join(legacyPackDir, "pack.json"), []byte(`{"id":"my-cats","name":"我的猫咪","type":"sprite","defaultVariant":"cat-117556","variants":[{"id":"cat-117556","name":"测试","color":"#505a69","asset":"cat-117556/spritesheet.png","layout":"codex-v2-8x11","frameWidth":192,"frameHeight":208,"cols":8,"rows":11}]}`), 0o644)
	ctrl.ReloadPacksFromDisk()
	legacyResp, err := ctrl.Store().ReadCatPoses("my-cats", "cat-117556")
	if err != nil || !legacyResp.OK || legacyResp.Name != "测试" || len(legacyResp.Poses) != 12 || legacyResp.Frames["walk_right_0"] == "" {
		t.Fatalf("expected legacy cat-117556 backward compatibility in ReadCatPoses, err=%v resp=%+v", err, legacyResp)
	}

}

func TestPawPadBottomNoDockClipAndGentlePerchTuck(t *testing.T) {
	// 构造真实形态猫咪帧（192×208）：
	// - 躯干宽 64px (x=64..127, y=44..183)
	// - 两只纤细前爪肉垫宽仅 10px (< 2*er+1=13px，旧版腐蚀核会将其抹掉导致脚底偏高 12px！)：x=70..79 与 x=112..121, y=184..195（真实爪底 pawBottomY=195 → 196/208=0.9423）
	// - 侧方低垂长尾巴宽 5px：x=150..154, y=168..205（垂至 206/208=0.9904，低于前爪肉垫 10px）
	catCell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	fur := color.NRGBA{42, 44, 52, 255}
	for y := 44; y < 184; y++ {
		for x := 64; x < 128; x++ {
			catCell.SetNRGBA(x, y, fur)
		}
	}
	for y := 184; y <= 195; y++ {
		for x := 70; x < 80; x++ {
			catCell.SetNRGBA(x, y, fur)
		}
		for x := 112; x < 122; x++ {
			catCell.SetNRGBA(x, y, fur)
		}
	}
	for y := 168; y <= 205; y++ {
		for x := 150; x < 155; x++ {
			catCell.SetNRGBA(x, y, fur)
		}
	}
	sheetPNG, err := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": catCell}))
	if err != nil {
		t.Fatalf("encode 8x11 fixture: %v", err)
	}
	tailPawAtlas := NewSpriteAtlas(PetVariant{
		ID: "tail-paw-cat", Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 1,
	}, sheetPNG)

	// 校验 computeBounds()：既不被侧方低垂尾巴 (206/208) 拉歪，又 0 像素误差对准未腐蚀前爪肉垫底边 (196/208)！
	fyCore, flCore, frCore := tailPawAtlas.FootContactMetrics(0, 0, false)
	wantPawRatio := 196.0 / float64(StandardCellH)
	if math.Abs(fyCore-wantPawRatio) > 0.003 {
		t.Fatalf("expected footYRatio to match exact uneroded paw pad bottom %.4f (196/208), got %.4f (fl=%.3f fr=%.3f)",
			wantPawRatio, fyCore, flCore, frCore)
	}
	if frCore >= 150.0/float64(StandardCellW) {
		t.Fatalf("expected [footL, footR] to exclude side-drooping tail at x>=150 (0.781), got fr=%.4f", frCore)
	}

	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	daheiAtlas := ps.LoadTestDaheiAtlasHelper(t)

	measureRenderedBottoms := func(pose PetPose, fl, fr float64) (pawScreenY, overallScreenY float64) {
		if pose.Frame == nil {
			t.Fatal("expected non-nil software frame")
		}
		fb := pose.Frame.Bounds()
		xLo := clampInt(int(math.Floor(fl*float64(fb.Dx()))), 0, fb.Dx()-1)
		xHi := clampInt(int(math.Ceil(fr*float64(fb.Dx()))), xLo, fb.Dx()-1)
		maxPawY, maxAllY := -1, -1
		for y := 0; y < fb.Dy(); y++ {
			rowOff := y * pose.Frame.Stride
			for x := 0; x < fb.Dx(); x++ {
				if pose.Frame.Pix[rowOff+x*4+3] > 32 {
					maxAllY = y
					if x >= xLo && x <= xHi {
						maxPawY = y
					}
				}
			}
		}
		if maxPawY < 0 || maxAllY < 0 {
			t.Fatalf("expected opaque paw & body pixels in rendered frame, got maxPawY=%d maxAllY=%d", maxPawY, maxAllY)
		}
		return pose.DrawTop + float64(maxPawY+1), pose.DrawTop + float64(maxAllY+1)
	}

	for _, tc := range []struct {
		name  string
		atlas *SpriteAtlas
	}{
		{name: "narrow-paw-drooping-tail", atlas: tailPawAtlas},
		{name: "built-in-dahei", atlas: daheiAtlas},
	} {
		actor := NewCatActor("dock-perch-"+tc.name, tc.atlas, 0, 0, 1440, 900, 1.0, 640, false)
		actor.ElapsedT = 0 // breath = 0
		_, baseH := actor.DisplaySize()

		// ① 停在屏幕底边 / Dock 上：真实爪底与整体底缘（含低垂尾巴）均绝不沉入 Dock（<= FloorY + 2.0pt）
		groundPose := actor.CurrentPose(10.0, "daily")
		fy, fl, fr := tc.atlas.FootContactMetrics(groundPose.Row, groundPose.Col, groundPose.Mirrored)
		rawBot := tc.atlas.RawBottomRatio(groundPose.Row, groundPose.Col)
		actualPawY := groundPose.DrawTop + float64(groundPose.DrawH)*fy
		actualBottomY := groundPose.DrawTop + float64(groundPose.DrawH)*rawBot
		renderPawY, renderAllY := measureRenderedBottoms(groundPose, fl, fr)

		if actualPawY > actor.FloorY+2.0 || actualBottomY > actor.FloorY+2.0 || renderPawY > actor.FloorY+2.0 || renderAllY > actor.FloorY+2.0 {
			t.Fatalf("%s on Dock/floor (FloorY=%.2f): expected real paw & overall bottom <= FloorY+2.0pt, got paw=%.2f bottom=%.2f renderPaw=%.2f renderAll=%.2f",
				tc.name, actor.FloorY, actualPawY, actualBottomY, renderPawY, renderAllY)
		}
		expGroundRY := clampFloat(baseH*0.036, 3.6, 5.4)
		expGroundShadowY := math.Min(actor.FloorY-1.5, actualPawY-expGroundRY*0.55)
		if math.Abs(groundPose.ShadowRY-expGroundRY) > 0.02 || math.Abs(groundPose.ShadowY-expGroundShadowY) > 0.02 || groundPose.ShadowY > actor.FloorY-1.5+0.01 {
			t.Fatalf("%s ground shadow mismatch: want Y=%.2f RY=%.2f, got Y=%.2f RY=%.2f",
				tc.name, expGroundShadowY, expGroundRY, groundPose.ShadowY, groundPose.ShadowRY)
		}

		// 离地腾空时地面阴影保持锚定且平滑收缩淡出
		actor.State = StateAirborne
		actor.Y = actor.FloorY - 75.0
		airPose := actor.CurrentPoseMode(10.2, "daily", false)
		expAirShadowY := math.Min(actor.FloorY-1.5, actor.FloorY-expGroundRY*0.55)
		if math.Abs(airPose.ShadowY-expAirShadowY) > 0.02 || airPose.ShadowRX >= groundPose.ShadowRX || airPose.ShadowAlpha >= groundPose.ShadowAlpha {
			t.Fatalf("%s airborne shadow mismatch: got Y=%.2f (want %.2f) RX=%.2f Alpha=%.3f",
				tc.name, airPose.ShadowY, expAirShadowY, airPose.ShadowRX, airPose.ShadowAlpha)
		}

		// ② 停在窗口顶边：真实爪底恰好轻压窗檐 1.5–3.5pt（perchTuck=2.5pt，绝不再下沉 15–20pt 盖住标题栏）
		bar := ActiveWindowTopBar{Valid: true, Left: 200, Right: 1100, TopY: 320.0}
		actor.SetActiveWindowTopBar(bar, true)
		actor.OnWindowPerch = true
		actor.State = StatePerched
		actor.Y = bar.TopY
		actor.ElapsedT = 0
		perchPose := actor.CurrentPose(11.0, "daily")
		pfy, pfl, pfr := tc.atlas.FootContactMetrics(perchPose.Row, perchPose.Col, perchPose.Mirrored)
		perchPawY := perchPose.DrawTop + float64(perchPose.DrawH)*pfy
		renderPerchPawY, _ := measureRenderedBottoms(perchPose, pfl, pfr)
		overlapCore := perchPawY - bar.TopY
		overlapRender := renderPerchPawY - bar.TopY
		if overlapCore < 1.5 || overlapCore > 3.5 || overlapRender < 1.5 || overlapRender > 3.5 {
			t.Fatalf("%s on window perch (TopY=%.2f): expected real paw overlap in [1.5, 3.5]pt, got coreOverlap=%.2fpt renderOverlap=%.2fpt",
				tc.name, bar.TopY, overlapCore, overlapRender)
		}
		expPerchRY := clampFloat(baseH*0.022, 2.2, 3.2)
		expPerchShadowY := bar.TopY + 1.0
		if math.Abs(perchPose.ShadowY-expPerchShadowY) > 0.02 || math.Abs(perchPose.ShadowRY-expPerchRY) > 0.02 {
			t.Fatalf("%s perched shadow mismatch: want Y=%.2f RY=%.3f, got Y=%.2f RY=%.3f",
				tc.name, expPerchShadowY, expPerchRY, perchPose.ShadowY, perchPose.ShadowRY)
		}
		if !actor.HitTest(actor.X, bar.TopY+1.5) {
			t.Fatalf("%s: expected HitTest to cover gently overlapping paws at window top edge", tc.name)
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

func TestStage1SlimmingLegacyEventCompatAndRemovedRoutes404(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17996, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17996, ctrl)

	call := func(method, path, rawBody string) (int, map[string]any) {
		var rdr *bytes.Reader
		if rawBody != "" {
			rdr = bytes.NewReader([]byte(rawBody))
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		if rawBody != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// 1) POST /api/event 携带外部旧钩子 telemetry / subagent / approval 等冗余字段必须静默忽略并返回 200
	legacyEventPayload := `{
		"source": "legacy-codex-hook",
		"event": "PreToolUse",
		"status": "CODING",
		"badge": "旧钩子兼容",
		"text": "正在修改源码",
		"thinkingText": "兼容外部旧字段",
		"telemetry": {"contextUsed": 48000, "contextLimit": 128000, "overallTokPerSec": 62.5},
		"subagent": {"id": "sub-1", "name": "explorer", "status": "WORKING", "progressText": "检索中"},
		"approval": {"id": "apr-1", "command": "rm -rf /tmp/foo", "risky": true}
	}`
	codeEv, resEv := call(http.MethodPost, "/api/event", legacyEventPayload)
	if codeEv != http.StatusOK || resEv["ok"] != true {
		t.Fatalf("expected legacy POST /api/event to return 200 ok, got code=%d res=%+v", codeEv, resEv)
	}
	snap := ctrl.StateSnapshot()
	if snap.Status != "CODING" || snap.Badge != "旧钩子兼容" || snap.SpeechText != "正在修改源码" || snap.ClientSource != "legacy-codex-hook" {
		t.Fatalf("unexpected state after legacy event: %+v", snap)
	}

	// 2) 已移除的审批弹窗与子代理多猫路由必须统一返回 404
	removedRoutes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/approval/pending", ""},
		{http.MethodPost, "/api/approval/pending", `{}`},
		{http.MethodPost, "/api/approval/request", `{"command":"git reset --hard"}`},
		{http.MethodPost, "/api/approval/respond", `{"id":"a1","decision":"allow"}`},
		{http.MethodPost, "/api/subagents/test", `{}`},
		{http.MethodPost, "/api/subagents/clear", `{}`},
	}
	for _, rt := range removedRoutes {
		c, _ := call(rt.method, rt.path, rt.body)
		if c != http.StatusNotFound {
			t.Fatalf("expected removed route %s %s to return 404, got %d", rt.method, rt.path, c)
		}
	}

	// 3) POST /api/settings 携带旧配置字段不报错，且 /api/state 不含已删除字段
	codeSet, resSet := call(http.MethodPost, "/api/settings", `{"temperament":"quiet","subagentScale":0.75,"showTelemetryBar":true,"showSubagentHud":true,"safetyGateEnabled":true}`)
	if codeSet != http.StatusOK || resSet["ok"] != true {
		t.Fatalf("expected POST /api/settings with legacy keys to return 200, got code=%d res=%+v", codeSet, resSet)
	}
	codeState, stateMap := call(http.MethodGet, "/api/state", "")
	if codeState != http.StatusOK {
		t.Fatalf("GET /api/state failed: %d", codeState)
	}
	for _, forbidden := range []string{"telemetry", "subagents", "pendingApprovals"} {
		if _, exists := stateMap[forbidden]; exists {
			t.Fatalf("expected /api/state to omit removed top-level key %q, got %+v", forbidden, stateMap)
		}
	}
	if settingsMap, ok := stateMap["settings"].(map[string]any); ok {
		for _, forbidden := range []string{"subagentScale", "showTelemetryBar", "showSubagentHud", "showSubagentName", "showSubagentProgress", "showSubagentBar", "safetyGateEnabled", "interceptRiskyOnly", "interceptAllCommands"} {
			if _, exists := settingsMap[forbidden]; exists {
				t.Fatalf("expected /api/state.settings to omit removed key %q, got %+v", forbidden, settingsMap)
			}
		}
	}
}

func TestDirectionalJumpMirroring(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	codexAtlas := ps.LoadTestDaheiAtlasHelper(t)
	cat := NewCatActor("jump-codex-v2-8x11", codexAtlas, 0, 0, 1440, 900, 1.0, 700, false)

	// 1) StateCoiling：极短 0.06s 原地端坐微压弹性起势（直接保持 (0,0) 不切怪异静态蓄力蹲图，mirrored=false）
	cat.State = StateCoiling
	cat.Facing = 1
	cat.CoilLaunchVx = -120
	if r, c, mir := cat.selectCell(1.0, "daily"); r != 0 || c != 0 || mir {
		t.Fatalf("StateCoiling CoilLaunchVx=-120: expected (0,0) mirrored=false, got (%d,%d) mir=%v", r, c, mir)
	}
	cat.Facing = -1
	cat.CoilLaunchVx = 120
	if r, c, mir := cat.selectCell(1.0, "daily"); r != 0 || c != 0 || mir {
		t.Fatalf("StateCoiling CoilLaunchVx=+120: expected (0,0) mirrored=false, got (%d,%d) mir=%v", r, c, mir)
	}

	// 2) StateAirborne（上升/顶点/下落）与 StateTouchdown：看 VX < -15 || (|VX|<=15 && Facing<0)
	for _, vy := range []float64{-220, 0, 220} {
		cat.State = StateAirborne
		cat.VY = vy
		cat.Facing = 1
		cat.VX = -135
		if _, _, mir := cat.selectCell(1.2, "daily"); !mir {
			t.Fatalf("StateAirborne(vy=%.0f, vx=-135): expected mirrored=true", vy)
		}
		cat.Facing = -1
		cat.VX = 135
		if _, _, mir := cat.selectCell(1.2, "daily"); mir {
			t.Fatalf("StateAirborne(vy=%.0f, vx=+135): expected mirrored=false", vy)
		}
	}
	cat.State = StateTouchdown
	cat.Facing = 1
	cat.VX = -90
	if _, _, mir := cat.selectCell(1.4, "daily"); !mir {
		t.Fatal("StateTouchdown vx=-90: expected mirrored=true")
	}
	cat.Facing = -1
	cat.VX = 90
	if _, _, mir := cat.selectCell(1.4, "daily"); mir {
		t.Fatal("StateTouchdown vx=+90: expected mirrored=false")
	}

	// 3) 真实 Step 落地过渡：向左腾空落地进入 StateTouchdown（VX 归零后 Facing 保留 -1，mirrored 仍为 true）
	cat.State = StateAirborne
	cat.Flight = FlightLeap
	cat.Facing = 1
	cat.VX = -160
	cat.VY = 180
	cat.Y = cat.FloorY - 2.0
	cat.Step(0.05, 2.0, "off", "daily")
	if cat.State != StateTouchdown {
		t.Fatalf("expected landing into StateTouchdown, got %v", cat.State)
	}
	if _, _, mir := cat.selectCell(2.05, "daily"); !mir {
		t.Fatalf("expected StateTouchdown after leftward landing to stay mirrored=true (Facing=%.0f)", cat.Facing)
	}
}

func TestCommitBatchesAcceptsFrontendObjectArrayAndStringArrayPoses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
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
		"packId":            "my-cats",
		"packName":          "我的猫咪",
		"variantId":         "",
		"name":              "大黑测",
		"variantName":       "大黑测",
		"color":             "#5A6B5C",
		"activate":          true,
		"skipAutoNormalize": true,
		"frames":            framesAll,
		"poses":             posesObjAll,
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
		"packId":            "my-cats",
		"name":              "对象数组猫",
		"color":             "#5A6B5C",
		"activate":          false,
		"skipAutoNormalize": true,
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
		"packId":            "my-cats",
		"name":              "字符串数组猫",
		"color":             "#5A6B5C",
		"activate":          false,
		"skipAutoNormalize": true,
		"poses":             []string{cellDataURL, cellDataURL},
	})
	if code3 != http.StatusOK || res3["ok"] != true {
		t.Fatalf("case 3 (legacy poses string array only) failed: code=%d res=%+v", code3, res3)
	}
}

func TestStage2SmallHopVsBigLeapPhysicsAndMirroring(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 1) 新版内置默认大黑（完整 8 帧步态 / 4 帧毛线 / 8 向张望 / 4 帧大跳）：全套能力位均为 true，小跳 40–70pt 绝不切 (4,2)，空中展示独立轻巧小跳 (4,1)
	daheiAtlas := ps.LoadTestDaheiAtlasHelper(t)
	if !daheiAtlas.HasFullJump || daheiAtlas.Variant.JumpFrames != 4 || !daheiAtlas.HasHopCell ||
		daheiAtlas.Variant.WalkFrames != 8 || daheiAtlas.Variant.YarnFrames != 4 || daheiAtlas.Variant.GazeDirs != 8 || !daheiAtlas.Asymmetric ||
		!daheiAtlas.HasBlink || !daheiAtlas.HasWalk || !daheiAtlas.HasWave || !daheiAtlas.HasCustomHold ||
		!daheiAtlas.HasTilt || !daheiAtlas.HasSleep || !daheiAtlas.HasYarnRow || !daheiAtlas.HasRead || !daheiAtlas.HasGazeRows {
		t.Fatalf("expected updated built-in dahei all capabilities true (walk=8 yarn=4 gaze=8 jump=4), got variant=%+v flags(fullJump=%v hop=%v walk=%v blink=%v wave=%v hold=%v tilt=%v sleep=%v yarn=%v read=%v gaze=%v)",
			daheiAtlas.Variant, daheiAtlas.HasFullJump, daheiAtlas.HasHopCell, daheiAtlas.HasWalk, daheiAtlas.HasBlink, daheiAtlas.HasWave,
			daheiAtlas.HasCustomHold, daheiAtlas.HasTilt, daheiAtlas.HasSleep, daheiAtlas.HasYarnRow, daheiAtlas.HasRead, daheiAtlas.HasGazeRows)
	}
	// 同时用合成老猫图集继续覆盖「老 8×11 猫仅带 Row 4 Col 1 独立小跳、JumpFrames=0」兼容路径
	legacyHopSheet := image.NewNRGBA(image.Rect(0, 0, StandardCellW*8, StandardCellH*11))
	for r := 0; r < 11; r++ {
		for c := 0; c < 8; c++ {
			col := color.NRGBA{40, 44, 52, 255}
			if r == 4 && c == 1 {
				col = color.NRGBA{230, 140, 60, 255}
			}
			for y := 48; y < 196; y++ {
				for x := 48; x < 144; x++ {
					legacyHopSheet.SetNRGBA(c*StandardCellW+x, r*StandardCellH+y, col)
				}
			}
		}
	}
	legacyHopRaw, err := encodePNGBytes(legacyHopSheet)
	if err != nil {
		t.Fatalf("encode legacyHopSheet: %v", err)
	}
	legacyHopAtlas := NewSpriteAtlas(PetVariant{
		ID: "legacy-hop-cat", Name: "老猫小跳", Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 0, JumpFrames: 0,
	}, legacyHopRaw)
	if legacyHopAtlas.HasFullJump || legacyHopAtlas.Variant.JumpFrames != 0 || !legacyHopAtlas.HasHopCell {
		t.Fatalf("expected legacy 8x11 hop cat HasFullJump=false JumpFrames=0 HasHopCell=true, got HasFullJump=%v JumpFrames=%d HasHopCell=%v",
			legacyHopAtlas.HasFullJump, legacyHopAtlas.Variant.JumpFrames, legacyHopAtlas.HasHopCell)
	}
	for _, atlasCase := range []*SpriteAtlas{daheiAtlas, legacyHopAtlas} {
		for _, reqHopVy := range []float64{100.0, 495.0, 999.0} {
			cat := NewCatActor("hop-legacy", atlasCase, 0, 0, 1440, 900, 1.0, 640, false)
			floorY := cat.FloorY
			cat.beginSmallHop(reqHopVy, -38.0)
			if cat.State != StateAirborne || cat.Flight != FlightHop {
				t.Fatalf("expected StateAirborne + FlightHop on beginSmallHop, got state=%v flight=%v", cat.State, cat.Flight)
			}
			maxHeight := 0.0
			for step := 0; step < 120 && cat.State == StateAirborne; step++ {
				r, c, _ := cat.selectCell(10.0+float64(step)*0.016, "daily")
				if r == 4 && c == 2 {
					t.Fatal("Small Hop must NEVER select big pounce frame (4,2)")
				}
				if r != 4 || c != 1 {
					t.Fatalf("cat with distinct hop cell expected Row 4 Col 1, got (%d,%d)", r, c)
				}
				cat.Step(0.016, 10.0+float64(step)*0.016, "off", "daily")
				if h := floorY - cat.Y; h > maxHeight {
					maxHeight = h
				}
			}
			if maxHeight < 40.0 || maxHeight > 70.0 {
				t.Fatalf("expected Small Hop peak height in [40, 70]pt (reqVy=%.0f), got %.2fpt", reqHopVy, maxHeight)
			}
			if cat.State != StateResting {
				t.Fatalf("expected Small Hop to land directly into StateResting with gentle rebound, got %v", cat.State)
			}
			if cat.Squash <= 0.02 || cat.Squash > 0.22 {
				t.Fatalf("expected gentle landing rebound squash on Small Hop, got %.4f", cat.Squash)
			}
		}
	}

	// 验证双击互动触发小跳（40–70pt，绝不切 (4,2)）
	clickCat := NewCatActor("double-click-hop", daheiAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	clickCat.PointerDown(640, 840, 1.00)
	clickCat.PointerUp(640, 840, 1.02)
	clickCat.PointerDown(640, 840, 1.08)
	clickCat.PointerUp(640, 840, 1.10)
	_, dbl := clickCat.Step(0.016, 1.35, "off", "daily")
	if !dbl || clickCat.State != StateAirborne || clickCat.Flight != FlightHop {
		t.Fatalf("expected double click to trigger FlightHop, got dbl=%v state=%v flight=%v", dbl, clickCat.State, clickCat.Flight)
	}

	// 2) 含第 8 批「完整跳跃」扩展帧的新猫（JumpFrames=4，HasFullJump=true）：小跳空中展示 (4,1) 且大跳走流畅四段弧线（起跳 (4,0) -> 滞空 (4,2) -> 扑落 (4,3) -> 落地 (4,4)），绝无生硬静态蓄力蹲图
	fullPoses := map[string]*image.NRGBA{
		"idle_open": makeSolidPoseFixture(92, 132, 0, color.NRGBA{40, 44, 52, 255}),
		"jump":      makeSolidPoseFixture(94, 126, 0, color.NRGBA{40, 195, 110, 255}),
		"jump_rise": makeSolidPoseFixture(108, 118, 0, color.NRGBA{210, 80, 40, 255}),
		"jump_apex": makeSolidPoseFixture(136, 118, 0, color.NRGBA{45, 125, 230, 255}),
		"jump_fall": makeSolidPoseFixture(124, 122, 0, color.NRGBA{80, 155, 220, 255}),
		"jump_land": makeSolidPoseFixture(112, 114, 0, color.NRGBA{195, 65, 175, 255}),
	}
	fullSheetBytes, err := encodePNGBytes(BuildProgressive8x11Sheet(fullPoses))
	if err != nil {
		t.Fatalf("encode full jump sheet: %v", err)
	}
	fullAtlas := NewSpriteAtlas(PetVariant{
		ID: "full-jump-cat", Name: "飞跃狸花", Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 1, JumpFrames: 4,
	}, fullSheetBytes)
	if !fullAtlas.HasFullJump {
		t.Fatal("expected HasFullJump == true when Variant.JumpFrames >= 2")
	}

	hopFullCat := NewCatActor("hop-full", fullAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	hopFullCat.beginSmallHop(500.0, -42.0)
	if r, c, mir := hopFullCat.selectCell(2.0, "daily"); r != 4 || c != 1 || !mir {
		t.Fatalf("expected full-jump cat leftward Small Hop to select (4,1) mirrored=true, got (%d,%d) mir=%v", r, c, mir)
	}
	hopFullCat.beginSmallHop(500.0, 42.0)
	if r, c, mir := hopFullCat.selectCell(2.1, "daily"); r != 4 || c != 1 || mir {
		t.Fatalf("expected full-jump cat rightward Small Hop to select (4,1) mirrored=false, got (%d,%d) mir=%v", r, c, mir)
	}

	// 3) 大跳（Big Leap）流畅四段弧线：极短 0.06s 端坐弹性起势 (0,0) -> 高弧飞跃 140–420pt 起跳 (4,0) / 滞空 (4,2) / 扑落 (4,3) + 左右镜像 -> 落地压扁缓冲 StateTouchdown (4,4) + ParticleDust 扬尘
	for _, tc := range []struct {
		name   string
		vy, vx float64
		wantM  bool
	}{
		{name: "min-leap-left", vy: 600.0, vx: -160.0, wantM: true},   // 钳制到 >=825 -> >=140pt
		{name: "mid-leap-right", vy: 1020.0, vx: 175.0, wantM: false}, // ~245pt
		{name: "max-leap-left", vy: 1800.0, vx: -210.0, wantM: true},  // 钳制到 <=1320 -> <=420pt
	} {
		leapCat := NewCatActor("big-leap-"+tc.name, fullAtlas, 0, 0, 1440, 900, 1.0, 720, false)
		floorY := leapCat.FloorY
		leapCat.beginCoilLeap(tc.vy, tc.vx)
		if leapCat.State != StateCoiling {
			t.Fatalf("%s: expected stage 1 StateCoiling, got %v", tc.name, leapCat.State)
		}
		if r, c, mir := leapCat.selectCell(5.0, "daily"); r != 0 || c != 0 || mir {
			t.Fatalf("%s: StateCoiling expected crisp elastic idle (0,0) mirrored=false, got (%d,%d) mir=%v", tc.name, r, c, mir)
		}

		// 推进极短 0.06s 弹性起势，快速自然进入 StateAirborne + FlightLeap
		for i := 0; i < 10 && leapCat.State == StateCoiling; i++ {
			leapCat.Step(0.016, 5.0+float64(i)*0.016, "off", "daily")
		}
		if leapCat.State != StateAirborne || leapCat.Flight != FlightLeap {
			t.Fatalf("%s: expected transition to StateAirborne + FlightLeap, got state=%v flight=%v", tc.name, leapCat.State, leapCat.Flight)
		}

		sawRise40, sawApex42, sawFall43 := false, false, false
		maxLeapH := 0.0
		for step := 0; step < 240 && leapCat.State == StateAirborne; step++ {
			r, c, mir := leapCat.selectCell(6.0+float64(step)*0.016, "daily")
			if mir != tc.wantM {
				t.Fatalf("%s: airborne step %d expected mirrored=%v, got %v (VX=%.1f Facing=%.0f)", tc.name, step, tc.wantM, mir, leapCat.VX, leapCat.Facing)
			}
			if leapCat.VY < -180 {
				if r != 4 || c != 0 {
					t.Fatalf("%s: rise (VY=%.1f) expected (4,0), got (%d,%d)", tc.name, leapCat.VY, r, c)
				}
				sawRise40 = true
			} else if leapCat.VY > 120 {
				if r != 4 || c != 3 {
					t.Fatalf("%s: fall (VY=%.1f) expected (4,3), got (%d,%d)", tc.name, leapCat.VY, r, c)
				}
				sawFall43 = true
			} else {
				if r != 4 || c != 2 {
					t.Fatalf("%s: apex (VY=%.1f) expected (4,2), got (%d,%d)", tc.name, leapCat.VY, r, c)
				}
				sawApex42 = true
			}
			leapCat.Step(0.016, 6.0+float64(step)*0.016, "off", "daily")
			if h := floorY - leapCat.Y; h > maxLeapH {
				maxLeapH = h
			}
		}
		if !sawRise40 || !sawApex42 || !sawFall43 {
			t.Fatalf("%s: expected full 3-phase airborne arc (4,0)->(4,2)->(4,3), got rise=%v apex=%v fall=%v", tc.name, sawRise40, sawApex42, sawFall43)
		}
		if maxLeapH < 140.0 || maxLeapH > 420.0 {
			t.Fatalf("%s: expected Big Leap peak height in [140, 420]pt, got %.2fpt", tc.name, maxLeapH)
		}
		if leapCat.State != StateTouchdown {
			t.Fatalf("%s: expected stage 3 landing into StateTouchdown, got %v", tc.name, leapCat.State)
		}
		if r, c, mir := leapCat.selectCell(10.0, "daily"); r != 4 || c != 4 || mir != tc.wantM {
			t.Fatalf("%s: StateTouchdown expected (4,4) mirrored=%v, got (%d,%d) mir=%v", tc.name, tc.wantM, r, c, mir)
		}
		if leapCat.Squash < 0.14 {
			t.Fatalf("%s: expected landing compression squash >= 0.14, got %.4f", tc.name, leapCat.Squash)
		}
		dustCount := 0
		for _, p := range leapCat.Particles {
			if p.Kind == ParticleDust {
				dustCount++
			}
		}
		if dustCount < 3 {
			t.Fatalf("%s: expected >=3 ParticleDust particles spawned on Big Leap touchdown, got %d", tc.name, dustCount)
		}
	}

	// 验证跳上活动窗口顶栏（高窗 dy=380pt）同样走完整三段大跳并在窗顶触发 StateTouchdown + 扬尘后转入 StatePerched
	perchCat := NewCatActor("window-leap", daheiAtlas, 0, 0, 1440, 900, 1.0, 600, false)
	bar := ActiveWindowTopBar{Valid: true, Left: 260, Right: 1080, TopY: perchCat.FloorY - 380.0}
	perchCat.SetActiveWindowTopBar(bar, true)
	needVy := math.Sqrt(2.0 * gravityAccel * (380.0 + 38.0))
	perchCat.beginCoilLeap(needVy, 65.0)
	for i := 0; i < 240 && (perchCat.State == StateCoiling || perchCat.State == StateAirborne); i++ {
		perchCat.Step(0.016, 20.0+float64(i)*0.016, "off", "daily")
	}
	if !perchCat.OnWindowPerch || perchCat.State != StateTouchdown {
		t.Fatalf("expected high window leap to land on window perch in StateTouchdown, got OnWindowPerch=%v state=%v Y=%.1f", perchCat.OnWindowPerch, perchCat.State, perchCat.Y)
	}
	for i := 0; i < 20 && perchCat.State == StateTouchdown; i++ {
		perchCat.Step(0.016, 25.0+float64(i)*0.016, "off", "daily")
	}
	if perchCat.State != StatePerched {
		t.Fatalf("expected window touchdown to settle into StatePerched, got %v", perchCat.State)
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
	px41Core := coreSheet.NRGBAAt(1*StandardCellW+StandardCellW/2, 4*StandardCellH+StandardCellH/2)
	px42Core := coreSheet.NRGBAAt(2*StandardCellW+StandardCellW/2, 4*StandardCellH+StandardCellH/2)
	if px41Core.R < 200 || px42Core.R < 200 {
		t.Fatalf("expected (4,1) and (4,2) to hold core pure-front jump (gold R>200), got (4,1)=%+v (4,2)=%+v", px41Core, px42Core)
	}

	// 4) 提交核心 12 格 + 第 8 批 4 格：精灵表严格保持 1536×2288 (8×11)，JumpFrames==4，DirectionalJump==false，FrontJump==false（支持流畅四段弧线镜像）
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
	if fullVar.JumpFrames != 4 || fullVar.DirectionalJump || fullVar.FrontJump || fullVar.Cols != 8 || fullVar.Rows != 11 || fullVar.FrameWidth != 192 || fullVar.FrameHeight != 208 {
		t.Fatalf("unexpected fulljump variant metadata: %+v", fullVar)
	}
	fullSheetDec, _, err := image.Decode(bytes.NewReader(fullRaw))
	if err != nil || fullSheetDec.Bounds().Dx() != 1536 || fullSheetDec.Bounds().Dy() != 2288 {
		t.Fatalf("expected strict 1536x2288 8x11 sheet, err=%v bounds=%v", err, fullSheetDec.Bounds())
	}
	fullSheet := toNRGBA(fullSheetDec)
	for col := 5; col <= 7; col++ {
		cell := extractNormalizedSheetCell(fullSheet, 8, 11, 4, col, false)
		if countCellOpaquePixels(cell) < 20 {
			t.Fatalf("expected Row 4 Col %d hold cell intact, got empty", col)
		}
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

func TestStage2PawWaveZeroPaperRotationAndSmoothFourBeatSequence(t *testing.T) {
	// 构造高对比直立对称矩形猫 + 颜色标记区分 idle_open / wave / idle_blink，精确检测是否存在纸片整身旋转或生硬上下跳动
	idleOpen := makeSolidPoseFixture(88, 134, 0, color.NRGBA{45, 50, 60, 255})
	idleBlink := makeSolidPoseFixture(88, 134, 0, color.NRGBA{45, 160, 95, 255})
	wavePose := makeSolidPoseFixture(88, 134, 0, color.NRGBA{215, 125, 45, 255})

	sheet := BuildProgressive8x11Sheet(map[string]*image.NRGBA{
		"idle_open":  idleOpen,
		"idle_blink": idleBlink,
		"wave":       wavePose,
	})

	// 1) 验证 Row 3 全部 8 列零整身摇摆旋转（上缘与整格横向重心恒定居中，脚底基线零生硬弹跳）且符合 4 拍帧序
	var topCX [8]float64
	var coreBottom0 float64
	for col := 0; col < 8; col++ {
		cell := extractNormalizedSheetCell(sheet, 8, 11, 3, col, false)
		m := measurePoseCore(cell)
		if !m.valid {
			t.Fatalf("Row 3 Col %d expected valid pose core", col)
		}
		if col == 0 {
			coreBottom0 = m.coreBottom
		}
		// 若存在整身旋转（如旧版 ±3.5°），顶部 y=70..95 横向重心会显著左右偏移 >3px；零旋转时严格锁定中轴
		sumX, cntX := 0.0, 0
		for y := 70; y <= 95; y++ {
			for x := 0; x < StandardCellW; x++ {
				if cell.NRGBAAt(x, y).A >= 128 {
					sumX += float64(x) + 0.5
					cntX++
				}
			}
		}
		if cntX == 0 {
			t.Fatalf("Row 3 Col %d missing upper body pixels", col)
		}
		topCX[col] = sumX / float64(cntX)
		if math.Abs(topCX[col]-topCX[0]) > 0.6 {
			t.Fatalf("Row 3 Col %d detected whole-body paper rotation tilt: topCX=%.2f vs col0=%.2f", col, topCX[col], topCX[0])
		}
		if math.Abs(float64(m.bbox.Max.Y)-float64(FootBaselineY)) > 1.0 || math.Abs(m.coreBottom-coreBottom0) > 1.0 {
			t.Fatalf("Row 3 Col %d detected rigid vertical bounce: bboxMaxY=%d (want %d) coreBottom=%.2f (col0=%.2f)",
				col, m.bbox.Max.Y, FootBaselineY, m.coreBottom, coreBottom0)
		}

		centerPx := cell.NRGBAAt(StandardCellW/2, 130)
		switch col {
		case 0, 7:
			if centerPx.R > 80 || centerPx.G > 80 {
				t.Fatalf("Row 3 Col %d expected idle_open bookend frame, got %+v", col, centerPx)
			}
		case 5:
			if centerPx.G < 130 || centerPx.R > 80 {
				t.Fatalf("Row 3 Col 5 expected gentle smile blink (idle_blink), got %+v", centerPx)
			}
		default:
			if centerPx.R < 180 {
				t.Fatalf("Row 3 Col %d expected wave pose frame, got %+v", col, centerPx)
			}
		}
	}

	// 2) 验证 physics.go 中 GesturePawWave 选帧严格按 0 -> 1 -> 2 -> 3 -> 4 -> 5 -> 6 -> 7 递增走完，绝不中途折返瞬移
	rawPNG, _ := encodePNGBytes(sheet)
	atlas := NewSpriteAtlas(PetVariant{
		ID: "wave-cat", Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 1,
	}, rawPNG)
	actor := NewCatActor("wave-actor", atlas, 0, 0, 1440, 900, 1.0, 640, false)
	actor.TriggerGesture(GesturePawWave)
	if math.Abs(actor.GestureDuration-pawWaveTotalSec()) > 1e-6 {
		t.Fatalf("expected GesturePawWave duration == pawWaveTotalSec (%.3fs), got %.3fs", pawWaveTotalSec(), actor.GestureDuration)
	}

	seenCols := make([]int, 0, 8)
	prevCol := -1
	for tStep := 0; actor.Gesture == GesturePawWave && tStep < 200; tStep++ {
		r, c, _ := actor.selectCell(10.0+float64(tStep)*0.015, "daily")
		if r != 3 {
			t.Fatalf("expected Row 3 during GesturePawWave, got Row %d", r)
		}
		if c < prevCol {
			t.Fatalf("GesturePawWave wrapped backward from col %d to col %d (hard cut!)", prevCol, c)
		}
		if c != prevCol {
			seenCols = append(seenCols, c)
			prevCol = c
		}
		actor.Step(0.015, 10.0+float64(tStep)*0.015, "off", "daily")
	}
	if len(seenCols) != 8 {
		t.Fatalf("expected GesturePawWave to traverse all 8 columns [0..7], got %v", seenCols)
	}
	for i := 0; i < 8; i++ {
		if seenCols[i] != i {
			t.Fatalf("expected monotonic column %d at index %d, got %v", i, i, seenCols)
		}
	}
	if rAfter, cAfter, _ := actor.selectCell(15.0, "daily"); rAfter != 0 || cAfter != 0 {
		t.Fatalf("expected smooth settle back to (0,0) idle_open after GesturePawWave completes, got (%d,%d)", rAfter, cAfter)
	}
}

func TestStage2YarnPlaySmoothFourBeatRhythm(t *testing.T) {
	if len(yarnPlayFrameMs) != 8 {
		t.Fatalf("expected 8-column yarnPlayFrameMs schedule, got len=%d", len(yarnPlayFrameMs))
	}
	var beats [4]int
	for i := 0; i < 4; i++ {
		c0, c1 := yarnPlayFrameMs[i*2], yarnPlayFrameMs[i*2+1]
		if c0 < 95 || c1 < 95 || absInt(c0-c1) > 20 {
			t.Fatalf("beat %d sub-frames must be balanced without micro-stutter, got [%d, %d]", i, c0, c1)
		}
		beats[i] = c0 + c1
		if beats[i] < 220 || beats[i] > 260 {
			t.Fatalf("expected yarn beat %d duration in smooth [220, 260]ms window, got %dms (all=%v)", i, beats[i], yarnPlayFrameMs)
		}
	}
	for i := 0; i < 4; i++ {
		next := beats[(i+1)%4]
		hi, lo := maxInt(beats[i], next), maxInt(1, minInt(beats[i], next))
		if float64(hi)/float64(lo) > 1.22 {
			t.Fatalf("adjacent closed-loop yarn beats %d (%dms) -> %d (%dms) ratio > 1.22 causes abrupt speed jump", i, beats[i], (i+1)%4, next)
		}
	}

	// 验证闲暇自玩毛线触发时以 IdlePlayStartAt 为起点从第 0 列平滑起播
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	atlas := ps.LoadTestDaheiAtlasHelper(t)
	actor := NewCatActor("yarn-smooth", atlas, 0, 0, 1440, 900, 1.0, 640, false)
	actor.ElapsedT = 53.47
	actor.IdlePlayStartAt = actor.ElapsedT
	actor.IdlePlayUntil = actor.ElapsedT + 4.0
	if r, c, _ := actor.selectCell(60.0, "daily"); r != 7 || c != 0 {
		t.Fatalf("expected idle yarn play start to begin cleanly at (7,0), got (%d,%d)", r, c)
	}
}

func TestStage2UnifiedCanonicalIdleSizeAcrossAllWorkshopPaths(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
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
		_, _, raw := ctrl.Store().ResolveVariant(packID, varID)
		dec, _, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			t.Fatalf("decode sheet %s/%s: %v", packID, varID, derr)
		}
		cell00 := extractNormalizedSheetCell(toNRGBA(dec), 8, 11, 0, 0, false)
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
			Name:              fmt.Sprintf("十二格精绘-%d", idx),
			PackID:            "size-align-pack",
			VariantID:         fmt.Sprintf("batch12-%d", idx),
			SkipAutoNormalize: true,
			Frames:            frames12,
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

func TestSparseLegacySpriteSheetSkipsBlankFramesAndFallsBack(t *testing.T) {
	const cols, rows = 8, 11
	sheet := image.NewNRGBA(image.Rect(0, 0, cols*StandardCellW, rows*StandardCellH))
	fillCell := func(r, c int, col color.NRGBA) {
		x0, y0 := c*StandardCellW, r*StandardCellH
		for y := y0 + 60; y < y0+196; y++ {
			for x := x0 + 50; x < x0+142; x++ {
				sheet.SetNRGBA(x, y, col)
			}
		}
	}

	// 复现现网老猫包稀疏排布：Row 3 仅 0..3，Row 7 仅 0..5，Row 5 中间留洞（缺 col 2），Row 10 全空
	for c := 0; c <= 5; c++ {
		fillCell(0, c, color.NRGBA{40, 80, 120, 255})
		fillCell(6, c, color.NRGBA{90, 90, 130, 255})
		fillCell(7, c, color.NRGBA{180, 130, 60, 255})
		fillCell(8, c, color.NRGBA{60, 130, 110, 255})
	}
	for c := 0; c < cols; c++ {
		fillCell(1, c, color.NRGBA{70, 140, 70, 255})
		fillCell(2, c, color.NRGBA{70, 120, 90, 255})
	}
	for c := 0; c <= 3; c++ {
		fillCell(3, c, color.NRGBA{210, 90, 90, 255})
		fillCell(9, c, color.NRGBA{120, 110, 150, 255})
	}
	for c := 0; c <= 4; c++ {
		fillCell(4, c, color.NRGBA{140, 100, 80, 255})
	}
	for _, c := range []int{0, 1, 3} {
		fillCell(5, c, color.NRGBA{170, 140, 80, 255})
	}

	rawPNG, err := encodePNGBytes(sheet)
	if err != nil {
		t.Fatalf("encode sparse sheet failed: %v", err)
	}
	atlas := NewSpriteAtlas(PetVariant{
		ID: "legacy-sparse", Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH,
		Cols: cols, Rows: rows, WalkFrames: 8, YarnFrames: 4, GazeDirs: 16,
	}, rawPNG)

	// 1) ResolveNonEmptyCell：中间空洞回退同行前一非空帧；末尾空白回退同行末非空帧；整行全空回退 (0,0)
	if r, c := atlas.ResolveNonEmptyCell(5, 2); r != 5 || c != 1 {
		t.Fatalf("expected middle blank (5,2) to fall back to prev non-empty (5,1), got (%d,%d)", r, c)
	}
	if r, c := atlas.ResolveNonEmptyCell(3, 6); r != 3 || c != 3 {
		t.Fatalf("expected trailing blank (3,6) to fall back to (3,3), got (%d,%d)", r, c)
	}
	if r, c := atlas.ResolveNonEmptyCell(10, 4); r != 0 || c != 0 {
		t.Fatalf("expected empty row (10,4) to fall back to (0,0), got (%d,%d)", r, c)
	}
	if sf := atlas.ScaledFrame(3, 7, false, 96, 104, 0); sf == nil || countOpaquePixels(sf) < 100 {
		t.Fatalf("expected ScaledFrame on blank cell (3,7) to render fallback non-empty pixels")
	}

	// 2) GesturePawWave 在仅 4 帧的 Row 3 上自动缩短时长并仅遍历 0..3，不出现透明闪烁
	actor := NewCatActor("legacy-actor", atlas, 0, 0, 1440, 900, 1.0, 640, false)
	actor.TriggerGesture(GesturePawWave)
	wantWaveSec := float64(pawWaveFrameMs[0]+pawWaveFrameMs[1]+pawWaveFrameMs[2]+pawWaveFrameMs[3]) / 1000.0
	if math.Abs(actor.GestureDuration-wantWaveSec) > 1e-6 {
		t.Fatalf("expected sparse Row 3 GesturePawWave duration %.3fs, got %.3fs", wantWaveSec, actor.GestureDuration)
	}
	seenWave := map[int]bool{}
	for step := 0; step < 80; step++ {
		now := 10.0 + float64(step)*0.015
		pose := actor.CurrentPoseMode(now, "daily", true)
		if !atlas.IsCellNonEmpty(pose.Row, pose.Col) || pose.Frame == nil || countOpaquePixels(pose.Frame) < 100 {
			t.Fatalf("GesturePawWave step %d rendered blank cell (%d,%d)", step, pose.Row, pose.Col)
		}
		if actor.Gesture == GesturePawWave {
			if pose.Row != 3 || pose.Col > 3 {
				t.Fatalf("sparse Row 3 emitted invalid cell (%d,%d)", pose.Row, pose.Col)
			}
			seenWave[pose.Col] = true
		}
		actor.Step(0.015, now, "off", "daily")
	}
	for c := 0; c <= 3; c++ {
		if !seenWave[c] {
			t.Fatalf("expected sparse Row 3 to visit col %d, seen=%v", c, seenWave)
		}
	}

	// 3) 扫过庆祝、摸头、玩毛线（6 帧）、晕眩/歪头（中间缺 col 2）、打盹、工作态与全空 Row 10 视线，严禁任何空白帧
	checkSweep := func(name string, setup func(), steps int, dt float64) {
		t.Helper()
		setup()
		for i := 0; i < steps; i++ {
			now := 30.0 + float64(i)*dt
			actor.ElapsedT = now
			actor.StateElapsed = float64(i) * dt
			actor.StatusElapsed = float64(i) * dt
			pose := actor.CurrentPoseMode(now, "daily", false)
			if !atlas.IsCellNonEmpty(pose.Row, pose.Col) {
				t.Fatalf("%s step %d selected blank cell (%d,%d)", name, i, pose.Row, pose.Col)
			}
			if name == "dazed" && pose.Row == 5 && pose.Col == 2 {
				t.Fatalf("dazed should skip blank middle col 2, got (5,2)")
			}
			if name == "yarn" && (pose.Row != 7 || pose.Col > 5) {
				t.Fatalf("sparse yarn row should only emit cols 0..5, got (%d,%d)", pose.Row, pose.Col)
			}
		}
	}
	checkSweep("celebrate", func() {
		actor.State = StateCelebrating
		actor.Gesture = GestureNone
		actor.ExternalStatus = "IDLE"
	}, 40, 0.05)
	checkSweep("yarn", func() {
		actor.State = StateResting
		actor.ExternalStatus = "IDLE"
		actor.OnWindowPerch = false
		actor.IdlePlayStartAt = 30.0
		actor.IdlePlayUntil = 40.0
	}, 40, 0.05)
	checkSweep("dazed", func() {
		actor.State = StateDazed
		actor.IdlePlayUntil = -1
	}, 50, 0.05)
	checkSweep("nap", func() {
		actor.State = StateNapping
	}, 40, 0.08)
	checkSweep("work-coding", func() {
		actor.State = StateResting
		actor.ExternalStatus = "CODING"
	}, 60, 0.25)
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

func TestStage3ClickDeescalationDirectionalJumpFrontJumpAndLegacyCompat(t *testing.T) {
	// ── 1) models.go 契约标签、旧键 jump_leap / jump_hop 兼容与 PackStore 字段持久化 ──
	wantCoreLabels := map[string]string{
		"idle_blink": "正面自然眨眼（平静轻闭）",
		"wave":       "正面眯眼呼噜（惬意轻眯）",
		"jump":       "欢快轻盈小跳跃起",
		"hold":       "正面悬空拎起垂挂",
	}
	for _, spec := range AllBatchPoseSpecs {
		if want, ok := wantCoreLabels[spec.Key]; ok && spec.Label != want {
			t.Fatalf("AllBatchPoseSpecs[%s] label=%q, want %q", spec.Key, spec.Label, want)
		}
	}
	if CanonicalPoseKey("jump_leap") != "jump_apex" || CanonicalPoseKey("jump_crouch") != "jump_rise" || CanonicalPoseKey("jump_right") != "jump_apex" || CanonicalPoseKey("jump_left") != "jump_fall" {
		t.Fatalf("unexpected jump CanonicalPoseKey aliases: leap=%q crouch=%q right=%q left=%q",
			CanonicalPoseKey("jump_leap"), CanonicalPoseKey("jump_crouch"), CanonicalPoseKey("jump_right"), CanonicalPoseKey("jump_left"))
	}
	for _, k := range []string{"jump_rise", "jump_apex", "jump_fall", "jump_land", "jump_crouch", "jump_right", "jump_left", "jump_leap", "jump_hop"} {
		if !IsKnownPoseKey(k) {
			t.Fatalf("expected IsKnownPoseKey(%q)==true", k)
		}
	}

	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17989, true)
	defer ctrl.QuitApplication()

	// 验证单图导入默认标记 FrontJump=true，且改名、分组移动、单帧编辑、不带新标记覆盖保存均保留 DirectionalJump/FrontJump
	singleImg := makeSolidPoseFixture(90, 130, 0, color.NRGBA{220, 140, 70, 255})
	sPack, sVar, err := ctrl.Store().ImportSingleCat(ImportSingleCatRequest{
		Name:        "单图正面跳猫",
		PackID:      "persist-pack",
		VariantID:   "single-front",
		ImageBase64: encodeTestNRGBADataURL(t, singleImg),
	})
	if err != nil {
		t.Fatalf("ImportSingleCat failed: %v", err)
	}
	if !sVar.FrontJump || sVar.DirectionalJump {
		t.Fatalf("expected single imported cat FrontJump=true DirectionalJump=false, got %+v", sVar)
	}
	_, sVarDisk, _ := ctrl.Store().ResolveVariant(sPack.ID, sVar.ID)
	if !sVarDisk.FrontJump || sVarDisk.DirectionalJump {
		t.Fatalf("expected disk-resolved single cat FrontJump=true DirectionalJump=false, got %+v", sVarDisk)
	}

	// 验证旧键 jump_leap + jump_hop 提交兼容（无 jump_left -> FrontJump=true, DirectionalJump=false, (4,1)=jump_hop, (4,2)=jump_right）
	hopCol := color.NRGBA{40, 210, 120, 255}
	leapCol := color.NRGBA{55, 115, 235, 255}
	_, legJumpVar, err := ctrl.Store().CommitBatchesCat(CommitBatchesRequest{
		Name:      "旧键跳跃猫",
		PackID:    "persist-pack",
		VariantID: "legacy-keys-cat",
		Frames: map[string]string{
			"idle_open":   encodeTestNRGBADataURL(t, makeSolidPoseFixture(90, 132, 0, color.NRGBA{70, 74, 82, 255})),
			"jump_crouch": encodeTestNRGBADataURL(t, makeSolidPoseFixture(104, 112, 0, color.NRGBA{200, 80, 60, 255})),
			"jump_hop":    encodeTestNRGBADataURL(t, makeSolidPoseFixture(92, 126, 0, hopCol)),
			"jump_leap":   encodeTestNRGBADataURL(t, makeSolidPoseFixture(118, 122, 0, leapCol)),
			"jump_land":   encodeTestNRGBADataURL(t, makeSolidPoseFixture(106, 114, 0, color.NRGBA{170, 80, 190, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat with legacy jump_hop/jump_leap failed: %v", err)
	}
	if legJumpVar.JumpFrames != 4 || legJumpVar.FrontJump || legJumpVar.DirectionalJump {
		t.Fatalf("unexpected legacy-keys-cat variant flags: %+v", legJumpVar)
	}
	_, _, legJumpRaw := ctrl.Store().ResolveVariant("persist-pack", "legacy-keys-cat")
	legJumpDec, _, err := image.Decode(bytes.NewReader(legJumpRaw))
	if err != nil {
		t.Fatalf("decode legacy-keys-cat sheet: %v", err)
	}
	legJumpSheet := toNRGBA(legJumpDec)
	px41Hop := legJumpSheet.NRGBAAt(1*StandardCellW+StandardCellW/2, 4*StandardCellH+StandardCellH/2)
	px42Leap := legJumpSheet.NRGBAAt(2*StandardCellW+StandardCellW/2, 4*StandardCellH+StandardCellH/2)
	if px41Hop.G < 170 || px42Leap.B < 190 {
		t.Fatalf("expected (4,1)=jump_hop (green) and (4,2)=jump_leap->jump_apex (blue), got (4,1)=%+v (4,2)=%+v", px41Hop, px42Leap)
	}
	legPosesResp, err := ctrl.Store().ReadCatPoses("persist-pack", "legacy-keys-cat")
	if err != nil || legPosesResp.Frames["jump_apex"] == "" || legPosesResp.Frames["jump_hop"] == "" {
		t.Fatalf("expected ReadCatPoses to expose jump_apex and jump_hop, err=%v keys=%v", err, len(legPosesResp.Frames))
	}

	// ── 2) 单击降频 + 1.5s 冷却、连续抚摸与庆祝保留 Row 3、双击保留 FlightHop、decideRoam 不再触发 GesturePawWave ──
	daheiAtlas := ctrl.Store().LoadTestDaheiAtlasHelper(t)
	clickActor := NewCatActor("click-deescalate", daheiAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	clickActor.State = StateNapping

	// 第 1 次单击（t=10.0）：唤醒回 StateResting，SquashVel += 0.35 + 自然眨眼，绝不触发 GesturePawWave 或 Row 3
	clickActor.PointerDown(640, 840, 10.00)
	clickActor.PointerUp(640, 840, 10.02)
	sng1, dbl1 := clickActor.Step(0.016, 10.25, "off", "daily")
	if !sng1 || dbl1 {
		t.Fatalf("expected single click at t=10.25, got single=%v double=%v", sng1, dbl1)
	}
	if clickActor.State != StateResting {
		t.Fatalf("expected single click to wake napping cat to StateResting, got %v", clickActor.State)
	}
	if clickActor.Gesture == GesturePawWave {
		t.Fatal("single click must NEVER trigger GesturePawWave (1.12s Row 3 action)")
	}
	if clickActor.BlinkStartAt < 0 || clickActor.Squash <= 0 {
		t.Fatalf("expected single click to trigger lightweight squash rebound (%.4f) + natural blink (BlinkStartAt=%.3f)", clickActor.Squash, clickActor.BlinkStartAt)
	}
	if pClick := clickActor.CurrentPoseMode(10.25, "daily", false); pClick.Row == 3 {
		t.Fatalf("single click must never select Row 3, got (%d,%d)", pClick.Row, pClick.Col)
	}
	// 推进眨眼周期验证真实走过 Row 0 Col 2..4 自然闭眼帧并自动复位
	sawBlinkCol := false
	for i := 0; i < 80; i++ {
		nowT := 10.27 + float64(i)*0.016
		r, c, _ := clickActor.selectCell(nowT, "daily")
		if r == 3 {
			t.Fatalf("unexpected Row 3 during single-click blink at step %d", i)
		}
		if r == 0 && (c == 2 || c == 3 || c == 4) {
			sawBlinkCol = true
		}
		clickActor.Step(0.016, nowT, "off", "daily")
	}
	if !sawBlinkCol {
		t.Fatal("expected single-click natural blink to traverse Row 0 blink frames (cols 2..4)")
	}

	// 1.5s 冷却期内（t=11.0 < 10.25+1.5=11.75）连点防刷屏：不叠加 SquashVel、不重触发眨眼、不播 Row 3
	clickActor.Squash, clickActor.SquashVel = 0, 0
	clickActor.BlinkStartAt = -1
	clickActor.BlinkNextAt = 9999
	clickActor.PointerDown(640, 840, 10.80)
	clickActor.PointerUp(640, 840, 10.82)
	sng2, _ := clickActor.Step(0.016, 11.05, "off", "daily")
	if !sng2 {
		t.Fatal("expected singleClicked=true event recognition during cooldown")
	}
	if clickActor.Gesture != GestureNone || clickActor.BlinkStartAt >= 0 || math.Abs(clickActor.Squash) > 1e-4 {
		t.Fatalf("expected 1.5s anti-spam cooldown to suppress repeated feedback, got gesture=%v blink=%.2f squash=%.4f",
			clickActor.Gesture, clickActor.BlinkStartAt, clickActor.Squash)
	}

	// 超过 1.5s 冷却期后（t=12.10 >= 11.75）再次单击：恢复轻量弹性反馈 + 自然眨眼
	clickActor.PointerDown(640, 840, 11.85)
	clickActor.PointerUp(640, 840, 11.87)
	clickActor.Step(0.016, 12.10, "off", "daily")
	if clickActor.Gesture == GesturePawWave || clickActor.BlinkStartAt < 0 || clickActor.Squash <= 0 {
		t.Fatalf("expected single click after 1.5s cooldown to trigger squash+blink without GesturePawWave, got gesture=%v blink=%.2f squash=%.4f",
			clickActor.Gesture, clickActor.BlinkStartAt, clickActor.Squash)
	}

	// 连续摸头抚摸（UpdateCursor）仍播放 Row 3（眯眼呼噜）+ 爱心
	petActor := NewCatActor("petting-row3", daheiAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	petActor.UpdateCursor(620, 840, 20.00)
	petActor.UpdateCursor(655, 840, 20.04)
	petActor.UpdateCursor(690, 840, 20.08)
	petActor.UpdateCursor(650, 840, 20.12)
	pPet := petActor.CurrentPoseMode(20.20, "daily", false)
	if pPet.Row != 3 {
		t.Fatalf("expected continuous petting to play Row 3 (purr/squint), got (%d,%d)", pPet.Row, pPet.Col)
	}
	heartCnt := 0
	for _, pt := range petActor.Particles {
		if pt.Kind == ParticleHeart {
			heartCnt++
		}
	}
	if heartCnt < 2 {
		t.Fatalf("expected petting to spawn >=2 heart particles, got %d", heartCnt)
	}

	// 庆祝状态（StateCelebrating）仍播放 Row 3 + 弹性弹跳
	celebActor := NewCatActor("celeb-row3", daheiAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	celebActor.transition(StateCelebrating)
	celebActor.Step(0.03, 30.03, "off", "daily")
	if pCeleb := celebActor.CurrentPoseMode(30.03, "daily", false); pCeleb.Row != 3 {
		t.Fatalf("expected StateCelebrating to play Row 3, got (%d,%d)", pCeleb.Row, pCeleb.Col)
	}

	// 闲暇随机漫步（decideRoam）：绝不再无故触发 GesturePawWave，仅移动/跳跃或触发自然眨眼/好奇歪头
	roamActor := NewCatActor("roam-no-wave", daheiAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	sawIdleBlinkOrTilt := false
	for i := 0; i < 500; i++ {
		roamActor.State = StateResting
		roamActor.OnWindowPerch = false
		roamActor.PerchAllowed = false
		roamActor.Gesture = GestureNone
		roamActor.BlinkStartAt = -1
		roamActor.IdleTiltUntil = -1
		roamActor.ElapsedT = 10.0 + float64(i)*0.1
		temp := "daily"
		if i%2 == 1 {
			temp = "lively"
		}
		if i%5 == 0 {
			roamActor.ExternalStatus = "CODING"
		} else {
			roamActor.ExternalStatus = "IDLE"
		}
		roamActor.decideRoam(temp, 100, 1340)
		if roamActor.Gesture == GesturePawWave {
			t.Fatalf("decideRoam iteration %d triggered GesturePawWave unexpectedly", i)
		}
		if roamActor.State == StateResting && (roamActor.BlinkStartAt >= 0 || roamActor.IdleTiltUntil > roamActor.ElapsedT) {
			sawIdleBlinkOrTilt = true
		}
	}
	if !sawIdleBlinkOrTilt {
		t.Fatal("expected decideRoam stationary fallback branch to trigger natural blink or curious head tilt")
	}

	// ── 3) 新 v2 核心 3 批猫（HasFrontJump=true, HasDirectionalJump=false）：全程禁止水平镜像 + ±4°~6° 运动方向微倾角 ──
	leftCyan := color.NRGBA{20, 205, 235, 255}
	rightOrange := color.NRGBA{235, 115, 35, 255}
	frontJumpImg := makeSplitColorPoseFixture(96, 128, leftCyan, rightOrange)
	_, coreFrontVar, err := ctrl.Store().CommitBatchesCat(CommitBatchesRequest{
		Name:              "核心正面跳猫",
		PackID:            "stage3-jump-pack",
		VariantID:         "core-front-cat",
		SkipAutoNormalize: true,
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(92, 132, 0, color.NRGBA{60, 65, 75, 255})),
			"jump":      encodeTestNRGBADataURL(t, frontJumpImg),
		},
	})
	if err != nil {
		t.Fatalf("commit core-front-cat failed: %v", err)
	}
	_, _, coreFrontRaw := ctrl.Store().ResolveVariant("stage3-jump-pack", "core-front-cat")
	frontAtlas := NewSpriteAtlas(coreFrontVar, coreFrontRaw)
	if !frontAtlas.HasFrontJump || frontAtlas.HasDirectionalJump {
		t.Fatalf("expected frontAtlas HasFrontJump=true HasDirectionalJump=false, got front=%v dir=%v", frontAtlas.HasFrontJump, frontAtlas.HasDirectionalJump)
	}

	assertLeftCyanRightOrange := func(label string, frame *image.NRGBA) {
		t.Helper()
		if frame == nil {
			t.Fatalf("%s: nil rendered frame", label)
		}
		m := measurePoseCore(frame)
		if !m.valid {
			t.Fatalf("%s: invalid core in rendered frame", label)
		}
		sy := int(math.Round(m.coreCY))
		lx := clampInt(int(math.Round(m.coreCX))-14, 0, frame.Bounds().Dx()-1)
		rx := clampInt(int(math.Round(m.coreCX))+14, 0, frame.Bounds().Dx()-1)
		cL, cR := frame.NRGBAAt(lx, sy), frame.NRGBAAt(rx, sy)
		if !(cL.B > 170 && cL.R < 90) || !(cR.R > 170 && cR.B < 90) {
			t.Fatalf("%s: detected unexpected horizontal mirroring! leftPx=%+v rightPx=%+v", label, cL, cR)
		}
	}

	frontActor := NewCatActor("front-jump-actor", frontAtlas, 0, 0, 1440, 900, 1.0, 720, false)
	// 向左与向右弹性起势 StateCoiling -> (0,0), mirrored=false（去掉生硬蓄力蹲图）
	for _, vx := range []float64{-180, 180} {
		frontActor.beginCoilLeap(980, vx)
		if r, c, mir := frontActor.selectCell(1.0, "daily"); r != 0 || c != 0 || mir {
			t.Fatalf("FrontJump StateCoiling(vx=%.0f) expected (0,0) mirrored=false, got (%d,%d) mir=%v", vx, r, c, mir)
		}
	}
	// 向左与向右小跳 FlightHop -> (4,1), mirrored=false
	for _, vx := range []float64{-40, 40} {
		frontActor.beginSmallHop(495, vx)
		if r, c, mir := frontActor.selectCell(1.2, "daily"); r != 4 || c != 1 || mir {
			t.Fatalf("FrontJump FlightHop(vx=%.0f) expected (4,1) mirrored=false, got (%d,%d) mir=%v", vx, r, c, mir)
		}
		poseHop := frontActor.CurrentPose(1.2, "daily")
		assertLeftCyanRightOrange(fmt.Sprintf("FrontJump FlightHop vx=%.0f", vx), poseHop.Frame)
	}
	// 向左与向右大跳 FlightLeap（含上升 VY=-300 与下落 VY=+260） -> 全程 (4,2), mirrored=false + ±4°~6° 运动微倾角
	for _, vy := range []float64{-300, 260} {
		frontActor.State = StateAirborne
		frontActor.Flight = FlightLeap
		frontActor.VY = vy

		frontActor.VX, frontActor.Facing = -165, -1
		pLeft := frontActor.CurrentPose(2.0, "daily")
		if pLeft.Row != 4 || pLeft.Col != 2 || pLeft.Mirrored {
			t.Fatalf("FrontJump leftward FlightLeap(vy=%.0f) expected (4,2) mirrored=false, got (%d,%d) mir=%v", vy, pLeft.Row, pLeft.Col, pLeft.Mirrored)
		}
		if pLeft.TiltDeg > -4.0 || pLeft.TiltDeg < -6.0 {
			t.Fatalf("FrontJump leftward FlightLeap expected tilt in [-6.0, -4.0], got %.2f", pLeft.TiltDeg)
		}
		assertLeftCyanRightOrange("FrontJump leftward FlightLeap", pLeft.Frame)

		frontActor.VX, frontActor.Facing = 165, 1
		pRight := frontActor.CurrentPose(2.1, "daily")
		if pRight.Row != 4 || pRight.Col != 2 || pRight.Mirrored {
			t.Fatalf("FrontJump rightward FlightLeap(vy=%.0f) expected (4,2) mirrored=false, got (%d,%d) mir=%v", vy, pRight.Row, pRight.Col, pRight.Mirrored)
		}
		if pRight.TiltDeg < 4.0 || pRight.TiltDeg > 6.0 {
			t.Fatalf("FrontJump rightward FlightLeap expected tilt in [4.0, 6.0], got %.2f", pRight.TiltDeg)
		}
		assertLeftCyanRightOrange("FrontJump rightward FlightLeap", pRight.Frame)
	}
	// 落地 StateTouchdown（向左/向右） -> (4,4), mirrored=false
	frontActor.State = StateTouchdown
	for _, fc := range []float64{-1, 1} {
		frontActor.Facing, frontActor.VX = fc, 0
		if r, c, mir := frontActor.selectCell(2.5, "daily"); r != 4 || c != 4 || mir {
			t.Fatalf("FrontJump StateTouchdown(Facing=%.0f) expected (4,4) mirrored=false, got (%d,%d) mir=%v", fc, r, c, mir)
		}
	}

	// ── 4) 新 v2 完整 8 批流畅四段大跳弧线猫（JumpFrames=4）：小跳始终触发 (4,1)，大跳依次走起跳 (4,0) -> 滞空 (4,2) -> 扑落 (4,3) -> 落地 (4,4) ──
	leftGreen := color.NRGBA{30, 195, 95, 255}
	rightGold := color.NRGBA{235, 185, 40, 255}
	jumpRiseImg := makeSplitColorPoseFixture(98, 126, leftGreen, rightGold)
	jumpApexImg := makeSolidPoseFixture(98, 126, 0, color.NRGBA{55, 125, 225, 255})
	jumpFallImg := makeSplitColorPoseFixture(98, 126, leftCyan, rightOrange)
	_, arcVar, err := ctrl.Store().CommitBatchesCat(CommitBatchesRequest{
		Name:              "四段弧线跳猫",
		PackID:            "stage3-jump-pack",
		VariantID:         "arc-jump-cat",
		SkipAutoNormalize: true,
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(92, 132, 0, color.NRGBA{60, 65, 75, 255})),
			"jump":      encodeTestNRGBADataURL(t, makeSolidPoseFixture(92, 128, 0, color.NRGBA{200, 140, 60, 255})),
			"jump_rise": encodeTestNRGBADataURL(t, jumpRiseImg),
			"jump_apex": encodeTestNRGBADataURL(t, jumpApexImg),
			"jump_fall": encodeTestNRGBADataURL(t, jumpFallImg),
			"jump_land": encodeTestNRGBADataURL(t, makeSolidPoseFixture(106, 114, 0, color.NRGBA{170, 75, 195, 255})),
		},
	})
	if err != nil {
		t.Fatalf("commit arc-jump-cat failed: %v", err)
	}
	if err := ctrl.Store().RenamePack(PackManageRequest{PackID: "stage3-jump-pack", VariantID: "arc-jump-cat", VariantName: "弧线跳猫改名"}); err != nil {
		t.Fatalf("RenamePack arc-jump-cat: %v", err)
	}
	movedArc, err := ctrl.Store().MoveVariant(PackManageRequest{PackID: "stage3-jump-pack", VariantID: "arc-jump-cat", TargetPackID: "persist-pack"})
	if err != nil {
		t.Fatalf("MoveVariant arc-jump-cat: %v", err)
	}
	_, arcVarAfterMove, arcRaw := ctrl.Store().ResolveVariant(movedArc.ToPackID, movedArc.ToVariantID)
	if arcVarAfterMove.JumpFrames != 4 || arcVarAfterMove.DirectionalJump || arcVarAfterMove.FrontJump {
		t.Fatalf("expected JumpFrames=4 arc jump flags after Rename+Move, got %+v", arcVarAfterMove)
	}
	_, reimpVar, err := ctrl.Store().ImportSpriteSheet(ImportSpriteRequest{
		PackID:            movedArc.ToPackID,
		VariantID:         movedArc.ToVariantID,
		Name:              arcVar.Name,
		Layout:            "codex-v2-8x11",
		Cols:              8,
		Rows:              11,
		JumpFrames:        4,
		SpritesheetBase64: base64.StdEncoding.EncodeToString(arcRaw),
	})
	if err != nil || reimpVar.JumpFrames != 4 {
		t.Fatalf("expected ImportSpriteSheet overwrite to preserve JumpFrames=4, err=%v var=%+v", err, reimpVar)
	}

	arcAtlas := NewSpriteAtlas(arcVarAfterMove, arcRaw)
	if !arcAtlas.HasFullJump {
		t.Fatalf("expected arcAtlas HasFullJump=true, got %+v", arcAtlas.Variant)
	}
	arcActor := NewCatActor("arc-jump-actor", arcAtlas, 0, 0, 1440, 900, 1.0, 720, false)
	// StateCoiling -> (0,0), mirrored=false（无多余蓄力蹲图）
	arcActor.beginCoilLeap(980, -180)
	if r, c, mir := arcActor.selectCell(3.0, "daily"); r != 0 || c != 0 || mir {
		t.Fatalf("ArcJump StateCoiling expected (0,0) mir=false, got (%d,%d) mir=%v", r, c, mir)
	}
	// FlightHop 小跳始终独立触发 (4,1)，绝不被大跳遮蔽
	arcActor.beginSmallHop(495, 38)
	if r, c, mir := arcActor.selectCell(3.2, "daily"); r != 4 || c != 1 || mir {
		t.Fatalf("ArcJump FlightHop rightward expected (4,1) mir=false, got (%d,%d) mir=%v", r, c, mir)
	}
	// FlightLeap 大跳三段空中帧：上升 (4,0) -> 滞空 (4,2) -> 扑落 (4,3)，向左自然镜像
	for _, tc := range []struct {
		vy    float64
		vx    float64
		wantC int
		wantM bool
	}{
		{-320, 160, 0, false},
		{0, 160, 2, false},
		{260, 160, 3, false},
		{-320, -160, 0, true},
		{0, -160, 2, true},
		{260, -160, 3, true},
	} {
		arcActor.State = StateAirborne
		arcActor.Flight = FlightLeap
		arcActor.VX, arcActor.VY = tc.vx, tc.vy
		if r, c, mir := arcActor.selectCell(3.5, "daily"); r != 4 || c != tc.wantC || mir != tc.wantM {
			t.Fatalf("ArcJump FlightLeap(vx=%.0f, vy=%.0f) expected (4,%d) mir=%v, got (%d,%d) mir=%v", tc.vx, tc.vy, tc.wantC, tc.wantM, r, c, mir)
		}
	}
	// StateTouchdown -> (4,4)
	arcActor.State = StateTouchdown
	arcActor.Facing, arcActor.VX = -1, -120
	if r, c, mir := arcActor.selectCell(3.8, "daily"); r != 4 || c != 4 || !mir {
		t.Fatalf("ArcJump StateTouchdown leftward expected (4,4) mir=true, got (%d,%d) mir=%v", r, c, mir)
	}

	// ── 5) 老猫包（!HasDirectionalJump && !HasFrontJump）与历史 DirectionalJump 猫包兼容保护校验 ──
	if daheiAtlas.HasDirectionalJump || daheiAtlas.HasFrontJump {
		t.Fatalf("expected built-in dahei legacy flags both false, got dir=%v front=%v", daheiAtlas.HasDirectionalJump, daheiAtlas.HasFrontJump)
	}
	legacyDirAtlas := NewSpriteAtlas(PetVariant{
		ID: "legacy-dir", Name: "旧方向跳猫", Layout: "codex-v2-8x11",
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11,
		WalkFrames: 4, JumpFrames: 4, DirectionalJump: true, FrontJump: true,
	}, arcRaw)
	legacyDirActor := NewCatActor("legacy-dir-actor", legacyDirAtlas, 0, 0, 1440, 900, 1.0, 720, false)
	legacyDirActor.State = StateAirborne
	legacyDirActor.Flight = FlightLeap
	legacyDirActor.VX, legacyDirActor.VY, legacyDirActor.Facing = -170, 140, -1
	if r, c, mir := legacyDirActor.selectCell(4.0, "daily"); r != 4 || c != 3 || mir {
		t.Fatalf("Legacy DirectionalJump leftward expected (4,3) mir=false, got (%d,%d) mir=%v", r, c, mir)
	}
}

func TestSingleImageCatZeroBlinkZeroSquashAndLegacyDiskDetect(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 构造带有明显眼部色块的单图猫，验证单图速成模式 0 伪眨眼篡改、0 压扁变形
	cat := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	bodyCol := color.NRGBA{110, 95, 85, 255}
	eyeCol := color.NRGBA{245, 210, 60, 255}
	for y := 44; y < 196; y++ {
		for x := 56; x < 136; x++ {
			cat.SetNRGBA(x, y, bodyCol)
		}
	}
	for y := 66; y < 86; y++ {
		for x := 72; x < 86; x++ {
			cat.SetNRGBA(x, y, eyeCol)
		}
		for x := 106; x < 120; x++ {
			cat.SetNRGBA(x, y, eyeCol)
		}
	}

	pack, v, err := ps.ImportSingleCat(ImportSingleCatRequest{
		Name:        "安静单图猫",
		PackID:      "my-cats",
		VariantID:   "quiet-single",
		ImageBase64: encodeTestNRGBADataURL(t, cat),
	})
	if err != nil {
		t.Fatalf("ImportSingleCat failed: %v", err)
	}
	if !v.SingleImage {
		t.Fatalf("expected SingleImage=true on ImportSingleCat, got %+v", v)
	}

	_, resolvedVar, raw := ps.ResolveVariant(pack.ID, v.ID)
	if !resolvedVar.SingleImage {
		t.Fatalf("expected disk-resolved single cat SingleImage=true, got %+v", resolvedVar)
	}
	dec, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode single cat spritesheet: %v", err)
	}
	sheet := toNRGBA(dec)
	// 核验 (0,2) blink、(6,0) sleep、(8,1) read、(4,5) hold 与 (0,0) idle_open 完全逐像素一致（零伪眨眼、零压扁）
	for _, rc := range [][2]int{{0, 2}, {6, 0}, {8, 1}, {4, 5}, {5, 1}} {
		for y := 0; y < StandardCellH; y += 3 {
			for x := 0; x < StandardCellW; x += 3 {
				p0 := sheet.NRGBAAt(x, y)
				p1 := sheet.NRGBAAt(rc[1]*StandardCellW+x, rc[0]*StandardCellH+y)
				if p0 != p1 {
					t.Fatalf("single-image cell (%d,%d) diverged from (0,0) at (%d,%d): %+v vs %+v", rc[0], rc[1], x, y, p1, p0)
				}
			}
		}
	}

	atlas := NewSpriteAtlas(resolvedVar, raw)
	if !atlas.IsSingleImage {
		t.Fatal("expected SpriteAtlas.IsSingleImage=true")
	}
	actor := NewCatActor("single-actor", atlas, 0, 0, 1440, 900, 1.0, 720, false)
	// 推进 300 秒并模拟单击与漫游：不触发眨眼、不触发压扁、不歪头、始终展示纯净 (0,0)
	actor.PointerDown(actor.X, actor.Y-40, 1.0)
	actor.PointerUp(actor.X, actor.Y-40, 1.05)
	for i := 0; i < 400; i++ {
		actor.Step(0.05, 1.1+float64(i)*0.05, "free", "lively")
		if actor.BlinkStartAt >= 0 {
			t.Fatalf("single-image cat must never trigger fake blink (BlinkStartAt=%.2f)", actor.BlinkStartAt)
		}
		if math.Abs(actor.Squash) > 0.0001 {
			t.Fatalf("single-image cat must never squash (Squash=%.4f)", actor.Squash)
		}
		if r, c, mir := actor.selectCell(1.1+float64(i)*0.05, "lively"); r != 0 || c != 0 || mir {
			t.Fatalf("single-image cat must stay on pristine (0,0), got (%d,%d) mir=%v", r, c, mir)
		}
	}
	pose := actor.CurrentPoseMode(25.0, "daily", false)
	if pose.TiltDeg != 0 {
		t.Fatalf("single-image cat must have 0 tilt, got %.2f", pose.TiltDeg)
	}
}

func TestAdaptiveWalkCadence4vs8Frames(t *testing.T) {
	sheet := image.NewNRGBA(image.Rect(0, 0, StandardCellW*8, StandardCellH*11))
	for r := 0; r < 11; r++ {
		for c := 0; c < 8; c++ {
			col := color.NRGBA{uint8(40 + c*24), uint8(80 + r*12), 110, 255}
			for y := 60; y < 196; y++ {
				for x := 48; x < 144; x++ {
					sheet.SetNRGBA(c*StandardCellW+x, r*StandardCellH+y, col)
				}
			}
		}
	}
	raw, err := encodePNGBytes(sheet)
	if err != nil {
		t.Fatalf("encode synthetic sheet: %v", err)
	}

	// 4 帧追蝴蝶轻跑新猫（WalkFrames=4）：漫步保持流畅 8.2 fps（不卡顿）、疾跑 11.5 fps
	v4 := PetVariant{ID: "chase4", Name: "追蝶4帧", Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 4}
	a4 := NewCatActor("a4", NewSpriteAtlas(v4, raw), 0, 0, 1440, 900, 1.0, 720, false)
	a4.State, a4.Facing, a4.ElapsedT = StateStrolling, 1, 0.50
	if r, c, _ := a4.selectCell(1.0, "daily"); r != 1 || c != 4 {
		t.Fatalf("4-frame stroll at t=0.50s expected (1,4) via 8.2fps, got (%d,%d)", r, c)
	}
	a4.State, a4.ElapsedT = StateSprinting, 0.50
	if r, c, _ := a4.selectCell(1.0, "daily"); r != 1 || c != 5 {
		t.Fatalf("4-frame sprint at t=0.50s expected (1,5) via 11.5fps, got (%d,%d)", r, c)
	}

	// 8 帧经典老猫（WalkFrames=0，如 22/黄/大黑）：严格维持原 8.2 fps（ElapsedT=0.5s -> step=4）
	v8 := PetVariant{ID: "legacy8", Name: "老猫8帧", Layout: "codex-v2-8x11", FrameWidth: StandardCellW, FrameHeight: StandardCellH, Cols: 8, Rows: 11, WalkFrames: 0}
	a8 := NewCatActor("a8", NewSpriteAtlas(v8, raw), 0, 0, 1440, 900, 1.0, 720, false)
	a8.State, a8.Facing, a8.ElapsedT = StateStrolling, 1, 0.50
	if r, c, _ := a8.selectCell(1.0, "daily"); r != 1 || c != 4 {
		t.Fatalf("8-frame legacy stroll at t=0.50s expected (1,4) via 8.2fps, got (%d,%d)", r, c)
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

func TestLayeredActionGatingABCAndZeroFakePoses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 仅上传核心批 1 中的 3 格（idle_open / idle_blink / read），缺 sleep / walk / wave / jump / hold / tilt / yarn / gaze
	pack, v, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "my-cats",
		Name:   "精简三格猫",
		Frames: map[string]string{
			"idle_open":  encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{52, 56, 66, 255})),
			"idle_blink": encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 138, 0, color.NRGBA{62, 66, 86, 255})),
			"read":       encodeTestNRGBADataURL(t, makeSolidPoseFixture(112, 110, 0, color.NRGBA{82, 76, 66, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat partial failed: %v", err)
	}
	if v.PoseSchema != 2 || len(v.ProvidedPoses) != 3 {
		t.Fatalf("expected PoseSchema=2 and 3 ProvidedPoses, got schema=%d poses=%v", v.PoseSchema, v.ProvidedPoses)
	}

	// P0-2 验证：poses/<varID>/ 下绝不落盘任何未上传的假图
	posesDir := filepath.Join(ps.PacksDir, pack.ID, "poses", v.ID)
	for _, forbidden := range []string{"sleep.png", "wave.png", "jump.png", "hold.png", "tilt.png", "walk_right_0.png", "walk_right_1.png", "yarn_0.png"} {
		if _, statErr := os.Stat(filepath.Join(posesDir, forbidden)); statErr == nil {
			t.Fatalf("unexpected fake fallback pose written to disk: %s", forbidden)
		}
	}

	// ReadCatPoses 对 Schema-2 猫只返回真实上传槽位，绝不回填假图
	readBack, err := ps.ReadCatPoses(pack.ID, v.ID)
	if err != nil {
		t.Fatalf("ReadCatPoses failed: %v", err)
	}
	if len(readBack.Frames) != 3 || readBack.Frames["walk_right_0"] != "" || readBack.Frames["sleep"] != "" {
		t.Fatalf("expected ReadCatPoses Schema-2 to return only 3 uploaded frames, got keys=%d", len(readBack.Frames))
	}

	_, resolvedV, raw := ps.ResolveVariant(pack.ID, v.ID)
	atlas := NewSpriteAtlas(resolvedV, raw)
	if !atlas.HasBlink || !atlas.HasRead {
		t.Fatalf("expected HasBlink=true HasRead=true, got blink=%v read=%v", atlas.HasBlink, atlas.HasRead)
	}
	if atlas.HasWalk || atlas.HasWave || atlas.HasHopCell || atlas.HasFullJump || atlas.HasCustomHold || atlas.HasTilt || atlas.HasSleep || atlas.HasYarnRow || atlas.HasGazeRows {
		t.Fatalf("expected all un-uploaded capabilities false, got walk=%v wave=%v hop=%v fullJump=%v hold=%v tilt=%v sleep=%v yarn=%v gaze=%v",
			atlas.HasWalk, atlas.HasWave, atlas.HasHopCell, atlas.HasFullJump, atlas.HasCustomHold, atlas.HasTilt, atlas.HasSleep, atlas.HasYarnRow, atlas.HasGazeRows)
	}

	cat := NewCatActor("partial-cat", atlas, 0, 0, 1440, 900, 1.0, 720, false)
	cat.SetActiveWindowTopBar(ActiveWindowTopBar{Valid: true, Left: 200, Right: 1200, TopY: 620}, true)

	// A 类严禁触发：长时间活泼自由漫步 + AI CODING/THINKING/ERROR + 光标移动
	for i := 0; i < 400; i++ {
		now := float64(i) * 0.05
		cat.UpdateCursor(300+float64(i%500), 400, now)
		cat.Step(0.05, now, "free", "lively")
		if cat.State == StateStrolling || cat.State == StateSprinting || cat.State == StateAirborne || cat.State == StateCoiling || cat.State == StateDazed {
			t.Fatalf("step %d entered forbidden un-uploaded state %v", i, cat.State)
		}
		pose := cat.CurrentPoseMode(now, "lively", true)
		if pose.Frame == nil || countCellOpaquePixels(pose.Frame) < 20 {
			t.Fatalf("step %d rendered empty frame (cat disappeared!)", i)
		}
		if pose.Row == 1 || pose.Row == 2 || pose.Row == 3 || pose.Row == 4 || pose.Row == 5 || pose.Row == 6 || pose.Row == 7 || pose.Row == 9 || pose.Row == 10 {
			t.Fatalf("step %d rendered un-uploaded row %d col %d", i, pose.Row, pose.Col)
		}
	}

	// P0-1 验证：CODING 活跃工作态绝不切 Row 7 玩毛线，也不切 Row 3/6/9/10
	cat.SetExternalStatus("CODING")
	for sec := 0.0; sec < 40.0; sec += 0.5 {
		cat.StatusElapsed = sec
		r, c, _ := cat.selectCell(100+sec, "lively")
		if r == 7 || r == 3 || r == 6 || r == 9 || r == 10 {
			t.Fatalf("CODING without yarn/wave/sleep/gaze selected forbidden (%d,%d)", r, c)
		}
	}

	// 3A 验证（有 read 无 sleep）：WAITING 进入趴卧陪伴（Row 8）且轻飘 ParticleZ，绝不切 Row 6
	cat.Particles = nil
	cat.SetExternalStatus("WAITING")
	if cat.State != StateNapping {
		t.Fatalf("3A with read expected StateNapping (rendered as Row 8 crouch), got %v", cat.State)
	}
	if r, _, _ := cat.selectCell(200, "daily"); r != 8 {
		t.Fatalf("3A with read expected Row 8 during WAITING, got Row %d", r)
	}
	cat.NextSleepZAt = 0.01
	cat.Step(0.05, 201, "off", "daily")
	hasZ := false
	for _, p := range cat.Particles {
		if p.Kind == ParticleZ {
			hasZ = true
			break
		}
	}
	if !hasZ {
		t.Fatal("3A with read expected gentle ParticleZ during WAITING")
	}

	// 3A 验证（无 sleep 且无 read）：绝不进 StateNapping、绝不飘 ParticleZ
	_, vIdleOnly, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "my-cats",
		Name:   "仅端坐双格猫",
		Frames: map[string]string{
			"idle_open":  encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{52, 56, 66, 255})),
			"idle_blink": encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 138, 0, color.NRGBA{62, 66, 86, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat idle+blink failed: %v", err)
	}
	_, rv2, raw2 := ps.ResolveVariant("my-cats", vIdleOnly.ID)
	catNoRead := NewCatActor("no-read-no-sleep", NewSpriteAtlas(rv2, raw2), 0, 0, 1440, 900, 1.0, 720, false)
	catNoRead.SetExternalStatus("WAITING")
	catNoRead.RelaxElapsed = 300
	catNoRead.Step(0.05, 300, "off", "daily")
	if catNoRead.State == StateNapping {
		t.Fatal("3A without sleep and without read must NEVER enter StateNapping")
	}
	for _, p := range catNoRead.Particles {
		if p.Kind == ParticleZ {
			t.Fatal("3A without sleep and without read must NEVER spawn ParticleZ")
		}
	}

	// B 类验证：无 hold 仍可自由拖拽且渲染 (0,0) 零倾斜；高处松手重力下落稳稳渲染 (0,0) 并直回 StateResting
	cat.SetExternalStatus("IDLE")
	cat.PointerDown(720, 820, 310.0)
	cat.PointerMove(500, 420, 310.05)
	if cat.State != StateHeld {
		t.Fatalf("B-class drag must still work without hold pose, got state=%v", cat.State)
	}
	heldPose := cat.CurrentPoseMode(310.05, "daily", false)
	if heldPose.Row != 0 || heldPose.Col != 0 || heldPose.TiltDeg != 0 {
		t.Fatalf("B-class drag without hold expected (0,0) tilt=0, got (%d,%d) tilt=%.2f", heldPose.Row, heldPose.Col, heldPose.TiltDeg)
	}
	cat.PointerUp(500, 420, 310.10)
	if cat.State != StateAirborne {
		t.Fatalf("B-class drop from air must still fall via gravity, got %v", cat.State)
	}
	if r, c, _ := cat.selectCell(310.12, "daily"); r != 0 || c != 0 {
		t.Fatalf("B-class fall without jump pose expected (0,0), got (%d,%d)", r, c)
	}
	for step := 0; step < 120 && cat.State == StateAirborne; step++ {
		cat.Step(0.016, 310.12+float64(step)*0.016, "off", "daily")
	}
	if cat.State != StateResting {
		t.Fatalf("B-class fall without jump pose expected direct StateResting (no fake Touchdown), got %v", cat.State)
	}

	// B 类验证：双击无 jump 帧不腾空、原地冒爱心
	cat.Particles = nil
	cat.PointerDown(cat.X, cat.Y-40, 320.00)
	cat.PointerUp(cat.X, cat.Y-40, 320.02)
	cat.PointerDown(cat.X, cat.Y-40, 320.08)
	cat.PointerUp(cat.X, cat.Y-40, 320.10)
	_, dbl := cat.Step(0.016, 320.35, "off", "daily")
	if !dbl || cat.State == StateAirborne {
		t.Fatalf("2A/B-class double click without jump expected dbl=true and stay grounded, got dbl=%v state=%v", dbl, cat.State)
	}
	if len(cat.Particles) == 0 {
		t.Fatal("double click without jump expected heart particle feedback")
	}
}

func TestLayeredRule1ASingleImageNeverStrollsAndRule2AHopOnlyNoAutoWindowLeap(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 1A: 单图速成猫永不平移滑冰
	_, singleVar, err := ps.ImportSingleCat(ImportSingleCatRequest{
		PackID:      "my-cats",
		Name:        "静谧单图猫",
		ImageBase64: encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{48, 52, 60, 255})),
	})
	if err != nil {
		t.Fatalf("ImportSingleCat failed: %v", err)
	}
	_, srv, sraw := ps.ResolveVariant("my-cats", singleVar.ID)
	sAtlas := NewSpriteAtlas(srv, sraw)
	if !sAtlas.IsSingleImage || sAtlas.HasWalk {
		t.Fatalf("1A expected IsSingleImage=true HasWalk=false, got single=%v walk=%v", sAtlas.IsSingleImage, sAtlas.HasWalk)
	}
	sCat := NewCatActor("single-1a", sAtlas, 0, 0, 1440, 900, 1.0, 720, false)
	startX := sCat.X
	for i := 0; i < 200; i++ {
		sCat.NextDecisionAt = 0
		sCat.Step(0.05, float64(i)*0.05, "free", "lively")
		if sCat.State == StateStrolling || sCat.State == StateSprinting {
			t.Fatalf("1A single-image cat must NEVER stroll or sprint, got state=%v", sCat.State)
		}
	}
	if math.Abs(sCat.X-startX) > 0.01 {
		t.Fatalf("1A single-image cat drifted horizontally from %.2f to %.2f", startX, sCat.X)
	}

	// 2A: 仅传核心 jump（未传 Batch 8 大跳）允许小跳，严禁自主跃上窗顶与大飞扑
	_, hopVar, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "my-cats",
		Name:   "仅小跳猫",
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 140, 0, color.NRGBA{50, 50, 58, 255})),
			"jump":      encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 126, 0, color.NRGBA{220, 140, 60, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat hop-only failed: %v", err)
	}
	_, hrv, hraw := ps.ResolveVariant("my-cats", hopVar.ID)
	hAtlas := NewSpriteAtlas(hrv, hraw)
	if !hAtlas.HasHopCell || hAtlas.HasFullJump {
		t.Fatalf("2A expected HasHopCell=true HasFullJump=false, got hop=%v full=%v", hAtlas.HasHopCell, hAtlas.HasFullJump)
	}
	hCat := NewCatActor("hop-only-2a", hAtlas, 0, 0, 1440, 900, 1.0, 640, false)
	hCat.SetActiveWindowTopBar(ActiveWindowTopBar{Valid: true, Left: 200, Right: 1200, TopY: 660}, true)
	for i := 0; i < 300; i++ {
		hCat.NextDecisionAt = 0
		hCat.Step(0.05, float64(i)*0.05, "free", "lively")
		if hCat.State == StateCoiling || (hCat.State == StateAirborne && hCat.Flight == FlightLeap) {
			t.Fatalf("2A hop-only cat must NEVER trigger big leap / auto window perch leap, got state=%v flight=%v", hCat.State, hCat.Flight)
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

	// P0-4: EditFrame 禁止清空 (0,0) 保底格
	if err := ps.EditFrame(EditFrameRequest{PackID: "dahei", VariantID: "dahei", Row: 0, Col: 0, Action: "clear"}); err == nil {
		t.Fatal("P0-4 expected EditFrame clear on (0,0) to be rejected")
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

	// 2) /api/workshop/open-app 拒绝 file:// 与非法 appId
	for _, body := range []string{`{"appId":"web","url":"file:///etc/passwd"}`, `{"appId":"calc","url":""}`} {
		reqOpen := httptest.NewRequest(http.MethodPost, "/api/workshop/open-app", strings.NewReader(body))
		reqOpen.Header.Set("Content-Type", "application/json")
		recOpen := httptest.NewRecorder()
		bridge.ServeHTTP(recOpen, reqOpen)
		if recOpen.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for open-app payload %s, got %d", body, recOpen.Code)
		}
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

func TestWindowsHiDPILogicalPhysicalCoordsNegativeMonitorsAndWindowLeap(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	_, daheiVar, daheiRaw := ps.ResolveVariant("dahei", "dahei")
	atlas := NewSpriteAtlas(daheiVar, daheiRaw)

	// 1) WM_DPICHANGED wParam 解析校验（96/144/192 及高低字打包）
	if sc, ok := parseWMDpiChangedScale(uintptr((144 << 16) | 144)); !ok || math.Abs(sc-1.5) > 1e-6 {
		t.Fatalf("expected 144 DPI wParam -> 1.5, got sc=%v ok=%v", sc, ok)
	}
	if sc, ok := parseWMDpiChangedScale(uintptr((192 << 16) | 192)); !ok || math.Abs(sc-2.0) > 1e-6 {
		t.Fatalf("expected 192 DPI wParam -> 2.0, got sc=%v ok=%v", sc, ok)
	}
	if _, ok := parseWMDpiChangedScale(0); ok {
		t.Fatal("expected zero wParam to return ok=false")
	}

	// 2) 100% / 150% / 200% 含负坐标多显示器逻辑↔物理像素一致性
	for _, tc := range []struct {
		dpi                 float64
		pL, pT, pR, pB      int32
		wantL, wantR, wantB float64
		wantHalfZ, wantBoxZ int
	}{
		{1.0, 0, 0, 1920, 1040, 0, 1920, 1040, 12, 24},
		{1.5, -2880, -180, 0, 1440, -1920, 0, 960, 18, 36},
		{2.0, 0, 0, 3840, 2080, 0, 1920, 1040, 24, 48},
	} {
		l, top, r, b := physRectToLogical(tc.pL, tc.pT, tc.pR, tc.pB, tc.dpi)
		if math.Abs(l-tc.wantL) > 1e-6 || math.Abs(r-tc.wantR) > 1e-6 || math.Abs(b-tc.wantB) > 1e-6 {
			t.Fatalf("dpi=%.2f physRectToLogical got (%.2f,%.2f,%.2f,%.2f)", tc.dpi, l, top, r, b)
		}
		if gotPx := logicalToPhysInt(l, tc.dpi); gotPx != int(tc.pL) {
			t.Fatalf("dpi=%.2f negative left roundtrip mismatch: got %d want %d", tc.dpi, gotPx, tc.pL)
		}
		halfZ, boxZ := particleZBoxMetrics(tc.dpi)
		if halfZ != tc.wantHalfZ || boxZ != tc.wantBoxZ {
			t.Fatalf("dpi=%.2f particleZBoxMetrics got (%d,%d) want (%d,%d)", tc.dpi, halfZ, boxZ, tc.wantHalfZ, tc.wantBoxZ)
		}
	}

	// 3) 跨屏切 DPI 重缩放（含负坐标副屏）
	negActor := NewCatActor("main", atlas, -1920, 0, 0, 960, 1.0, -600, false)
	rescaleActorForDPIChange(negActor, 1.5, 2.0)
	if math.Abs(negActor.WorkLeft-(-1440)) > 1e-4 || math.Abs(negActor.X-(-450)) > 1e-4 {
		t.Fatalf("unexpected negative-monitor rescale result: workLeft=%.2f x=%.2f", negActor.WorkLeft, negActor.X)
	}

	// 4) 200% 4K 屏幕下物理->逻辑姿态映射与窗顶跳跃高度可达性 + P0-3 系统类名过滤
	wL, wT, wR, wB := physRectToLogical(0, 0, 3840, 2080, 2.0)
	actor := NewCatActor("main", atlas, wL, wT, wR, wB, 1.0, 800, false)
	logPose := actor.CurrentPoseMode(1.0, "daily", true)
	physPose := scalePoseToPhysical(logPose, 2.0, atlas)
	if physPose.DrawW != logPose.DrawW*2 || physPose.DrawH != logPose.DrawH*2 || physPose.Frame == nil {
		t.Fatalf("expected 200%% physical pose 2x logical (%dx%d), got %dx%d frameNil=%v", logPose.DrawW*2, logPose.DrawH*2, physPose.DrawW, physPose.DrawH, physPose.Frame == nil)
	}

	// 物理窗口顶边 Y=1380（距物理任务栏顶 2080 共 700px = 350pt 逻辑高度，处于 40..420pt 可跃区间）
	bar := computeLogicalWindowTopBar(600, 1380, 2600, 2000, 0, 0, 3840, 2080, 2.0)
	if !bar.Valid || math.Abs(bar.TopY-690.0) > 1e-6 {
		t.Fatalf("expected valid logical window top bar at TopY=690, got %+v", bar)
	}
	actor.SetActiveWindowTopBar(bar, true)
	dy := actor.FloorY - bar.TopY
	if dy < 40 || dy > 420 {
		t.Fatalf("expected 4K 200%% window dy in 40..420pt leap range, got %.2f", dy)
	}
	leapH := clampFloat(dy+38.0, 158.0, 418.0)
	needVy := clampFloat(math.Sqrt(2.0*gravityAccel*leapH), 825.0, 1320.0)
	actor.beginCoilLeap(needVy, 0)
	now := 1.0
	for i := 0; i < 180; i++ {
		now += 0.016
		actor.Step(0.016, now, "free", "daily")
		if actor.OnWindowPerch {
			break
		}
	}
	if !actor.OnWindowPerch || math.Abs(actor.Y-bar.TopY) > 0.5 {
		t.Fatalf("expected cat on 200%% 4K monitor to reach and perch on window top bar (TopY=%.1f), got OnWindowPerch=%v Y=%.2f", bar.TopY, actor.OnWindowPerch, actor.Y)
	}

	for _, excluded := range []string{"Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland", "Windows.UI.Core.CoreWindow", "#32768", "MeowPetLayeredOverlayClass"} {
		if !isExcludedPerchWindowClass(excluded) {
			t.Fatalf("expected system/overlay class %q to be excluded from window perch", excluded)
		}
	}
	for _, normalApp := range []string{"Chrome_WidgetWin_1", "Notepad", "CabinetWClass"} {
		if isExcludedPerchWindowClass(normalApp) {
			t.Fatalf("expected normal app window class %q not to be excluded", normalApp)
		}
	}
}

func TestTrayClickDelayClampOpaqueHitTestFallbackAndTrayCatIcon(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	_, daheiVar, daheiRaw := ps.ResolveVariant("dahei", "dahei")
	atlas := NewSpriteAtlas(daheiVar, daheiRaw)

	// P0-2: 托盘单击延迟定时器时长夹紧 180..320ms
	if got := clampTraySingleClickDelayMs(0); got != 250 {
		t.Fatalf("expected 0ms fallback -> 250ms, got %d", got)
	}
	if got := clampTraySingleClickDelayMs(90); got != 180 {
		t.Fatalf("expected 90ms clamped -> 180ms, got %d", got)
	}
	if got := clampTraySingleClickDelayMs(245); got != 245 {
		t.Fatalf("expected 245ms kept -> 245ms, got %d", got)
	}
	if got := clampTraySingleClickDelayMs(500); got != 320 {
		t.Fatalf("expected 500ms clamped -> 320ms, got %d", got)
	}

	// P1-1: 负坐标屏幕 lParam 有符号解包 + 猫咪不透明像素命中穿透校验
	negX, negY := int16(-1240), int16(-320)
	packedNegLParam := uintptr(uint32(uint16(negX)) | (uint32(uint16(negY)) << 16))
	sx, sy := unpackSignedLParamPoint(packedNegLParam)
	if sx != -1240 || sy != -320 {
		t.Fatalf("unpackSignedLParamPoint failed for negative coords: got (%d,%d)", sx, sy)
	}
	actor := NewCatActor("main", atlas, 0, 0, 1440, 900, 1.0, 600, false)
	pose := actor.CurrentPoseMode(1.0, "daily", true)
	// 左上角透明区（气泡/胶囊所在上沿）必须返回 false 实现 100% 鼠标穿透
	if hitTestPoseOpaqueWithFallback(atlas, pose, true, pose.DrawLeft, pose.DrawTop, pose.DrawLeft+float64(pose.DrawW), pose.DrawTop+float64(pose.DrawH), pose.DrawLeft+1, pose.DrawTop+1) {
		t.Fatal("expected transparent top-left corner of pose box to pass through (false)")
	}
	// 猫身腹部实心像素必须命中 true
	bodyX := pose.DrawLeft + float64(pose.DrawW)*0.5
	bodyY := pose.DrawTop + float64(pose.DrawH)*0.72
	if !hitTestPoseOpaqueWithFallback(atlas, pose, true, pose.DrawLeft, pose.DrawTop, pose.DrawLeft+float64(pose.DrawW), pose.DrawTop+float64(pose.DrawH), bodyX, bodyY) {
		t.Fatal("expected opaque cat body center to hit (true)")
	}
	// 仅当图集无任何有效帧时才回退包围盒
	emptyAtlas := &SpriteAtlas{}
	if !hitTestPoseOpaqueWithFallback(emptyAtlas, pose, false, 0, 0, 0, 0, pose.DrawLeft+2, pose.DrawTop+2) {
		t.Fatal("expected empty atlas fallback to hit bounding box")
	}

	// P1-2: 跨平台共享托盘猫咪动态图标渲染（切猫后图标像素同步更新）
	whitePack, whiteVar, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "my-cats",
		Name:   "雪白测试猫",
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, makeSolidPoseFixture(100, 142, 0, color.NRGBA{245, 245, 250, 255})),
		},
	})
	if err != nil {
		t.Fatalf("CommitBatchesCat white cat failed: %v", err)
	}
	_, resWhiteVar, whiteRaw := ps.ResolveVariant(whitePack.ID, whiteVar.ID)
	whiteAtlas := NewSpriteAtlas(resWhiteVar, whiteRaw)
	pixDark, w1, h1 := renderTrayCatRGBASized(atlas, 20)
	pixWhite, w2, h2 := renderTrayCatRGBASized(whiteAtlas, 20)
	if w1 != 20 || h1 != 20 || w2 != 20 || h2 != 20 || len(pixDark) != 20*20*4 || bytes.Equal(pixDark, pixWhite) {
		t.Fatalf("expected distinct 20x20 tray cat RGBA icons across cat switch (w1=%d w2=%d equal=%v)", w1, w2, bytes.Equal(pixDark, pixWhite))
	}

	// P1-3: 常态严格 9 项菜单；仅 ClickThroughLocked=true 时在「回到桌角」后动态追加「解除鼠标穿透锁定」
	snapNormal := AppStateSnapshot{Settings: DefaultSettings()}
	menuNormal := BuildTrayMenuItems(snapNormal)
	if len(menuNormal) != 9 {
		t.Fatalf("expected 9 normal tray menu items, got %d", len(menuNormal))
	}
	snapLocked := snapNormal
	snapLocked.Settings.ClickThroughLocked = true
	menuLocked := BuildTrayMenuItems(snapLocked)
	if len(menuLocked) != 10 {
		t.Fatalf("expected 10 tray menu items when ClickThroughLocked=true, got %d", len(menuLocked))
	}
	resetIdx, unlockIdx := -1, -1
	for idx, it := range menuLocked {
		if it.Action == "reset_pos" {
			resetIdx = idx
		}
		if it.Action == "unlock_click_through" && it.Title == "解除鼠标穿透锁定" {
			unlockIdx = idx
		}
	}
	if resetIdx < 0 || unlockIdx != resetIdx+1 {
		t.Fatalf("expected unlock_click_through right after reset_pos, got resetIdx=%d unlockIdx=%d", resetIdx, unlockIdx)
	}
}

func TestHeldSwaySoftwareFrameAndNappingLowPowerSaver(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()
	_, daheiVar, daheiRaw := ps.ResolveVariant("dahei", "dahei")
	atlas := NewSpriteAtlas(daheiVar, daheiRaw)
	actor := NewCatActor("main", atlas, 0, 0, 1440, 900, 1.0, 640, false)

	// P1-5: Windows softwareFrame=true 与 macOS softwareFrame=false 在拎起摇摆时保持完全一致的倾角
	actor.State = StateHeld
	actor.SwayAngle = 11.5
	poseGPU := actor.CurrentPoseMode(1.0, "daily", false)
	poseSoft := actor.CurrentPoseMode(1.0, "daily", true)
	if math.Abs(poseSoft.TiltDeg) < 1.0 || math.Abs(poseSoft.TiltDeg-poseGPU.TiltDeg) > 1e-6 {
		t.Fatalf("expected identical non-zero StateHeld tilt across softwareFrame modes, got gpu=%.2f soft=%.2f", poseGPU.TiltDeg, poseSoft.TiltDeg)
	}

	// P1-6: StateNapping 不再强锁 60FPS 高频重绘，飘 Z 粒子走低功耗间隔，无粒子且无帧变化时 0Hz 停绘
	actor.State = StateNapping
	actor.SwayAngle, actor.SwayVel, actor.Squash, actor.SquashVel = 0, 0, 0, 0
	actor.Particles = nil
	actor.NextSleepZAt = 10.0
	if actor.IsHighFreqActive(10.0) {
		t.Fatal("expected StateNapping without active gestures not to force 60FPS IsHighFreqActive")
	}
	if iv := FrameIntervalMsForMotion(60, false, actor.IsHighFreqActive(10.0)); iv != 100 {
		t.Fatalf("expected StateNapping frame interval to drop to 100ms low-power cadence, got %dms", iv)
	}
	actor.SpawnParticles(ParticleZ, 1)
	if actor.IsHighFreqActive(10.0) {
		t.Fatal("expected napping ParticleZ alone not to force 60FPS IsHighFreqActive")
	}
	// 抚摸爱心粒子仍应激活高频 60FPS
	actor.SpawnParticles(ParticleHeart, 1)
	if !actor.IsHighFreqActive(10.0) {
		t.Fatal("expected interactive ParticleHeart to trigger IsHighFreqActive")
	}
	actor.Particles = nil
	now := 20.0
	for i := 0; i < 5; i++ {
		actor.NextSleepZAt = 10.0
		actor.Step(0.01, now, "free", "daily")
		now += 0.01
	}
	if actor.IsVisuallyDirty() {
		t.Fatal("expected settled StateNapping with unchanged pose cell and zero particles to reach 0Hz (IsVisuallyDirty=false)")
	}

	// P2: 非旋转缩小采样缓存验证
	smallFrame := atlas.ScaledFrame(0, 0, false, 72, 78, 0)
	if smallFrame == nil || smallFrame.Bounds().Dx() != 72 || smallFrame.Bounds().Dy() != 78 {
		t.Fatalf("expected crisp 72x78 ScaledFrame downscale, got %v", smallFrame)
	}
}

func TestBridgeHostSecFetchSiteWakeHealthAndWindowsAgentPathDrift(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17998, ctrl)

	// 1) DNS Rebinding / 非回环 Host 拦截 403，合法回环放行
	for _, badHost := range []string{"evil.rebind.invalid:17998", "192.168.1.20:17998", "attacker.localhost.evil:17998"} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = badHost
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-loopback Host %q, got %d", badHost, rec.Code)
		}
	}
	for _, okHost := range []string{"127.0.0.1:17998", "localhost:17998", "[::1]:17998", "127.0.0.1"} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = okHost
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for loopback Host %q, got %d", okHost, rec.Code)
		}
	}

	// 2) Sec-Fetch-Site: cross-site 跨站浏览器请求拦截 403，无头/同源请求放行
	reqCross := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	reqCross.Host = "127.0.0.1:17998"
	reqCross.RemoteAddr = "127.0.0.1:54321"
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	recCross := httptest.NewRecorder()
	bridge.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %d", recCross.Code)
	}
	reqSame := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	reqSame.Host = "127.0.0.1:17998"
	reqSame.RemoteAddr = "127.0.0.1:54321"
	reqSame.Header.Set("Sec-Fetch-Site", "same-origin")
	recSame := httptest.NewRecorder()
	bridge.ServeHTTP(recSame, reqSame)
	if recSame.Code != http.StatusOK {
		t.Fatalf("expected 200 for Sec-Fetch-Site: same-origin, got %d", recSame.Code)
	}

	// 3) WakeExistingInstance 校验 /health engine == "meow-go-native" 且 !headless（内存 RoundTripper 兼容无套接字沙盒）
	makeMockClient := func(fn func(*http.Request) *http.Response) *http.Client {
		return &http.Client{
			Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return fn(r), nil
			}),
		}
	}
	jsonResp := func(code int, body string) *http.Response {
		return &http.Response{
			StatusCode: code,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}
	}

	otherClient := makeMockClient(func(r *http.Request) *http.Response {
		return jsonResp(http.StatusOK, `{"ok":true,"engine":"other-service","headless":false}`)
	})
	if wakeExistingInstanceWithClient("http://127.0.0.1:17920", otherClient) {
		t.Fatal("expected wakeExistingInstanceWithClient to reject non-MeowPet engine")
	}

	headlessClient := makeMockClient(func(r *http.Request) *http.Response {
		return jsonResp(http.StatusOK, `{"ok":true,"engine":"meow-go-native","headless":true}`)
	})
	if wakeExistingInstanceWithClient("http://127.0.0.1:17920", headlessClient) {
		t.Fatal("expected wakeExistingInstanceWithClient to reject headless instance")
	}

	woke := false
	guiClient := makeMockClient(func(r *http.Request) *http.Response {
		if r.URL.Path == "/health" {
			return jsonResp(http.StatusOK, `{"ok":true,"engine":"meow-go-native","headless":false}`)
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/settings" {
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), `"petHidden":false`) {
				woke = true
			}
			return jsonResp(http.StatusOK, `{"ok":true}`)
		}
		return jsonResp(http.StatusNotFound, `{"ok":false}`)
	})
	if !wakeExistingInstanceWithClient("http://127.0.0.1:17920", guiClient) || !woke {
		t.Fatalf("expected wakeExistingInstanceWithClient to wake real GUI instance via POST /api/settings (woke=%v)", woke)
	}

	// 4) Windows 大小写不敏感路径比对、旧程序未删 PathDrift 检测与 agyConn 有效配置文件校验
	if !pathsEqualForOS(`D:\Apps\MeowPet\MeowPet.exe`, `d:\apps\meowpet\meowpet.exe`, "windows") {
		t.Fatal("expected case-insensitive Windows path match in pathsEqualForOS")
	}
	winHome := t.TempDir()
	winMeow := t.TempDir()
	agyDir := filepath.Join(winHome, ".gemini", "config", "plugins", "meow-pet")
	qoderDir := filepath.Join(winHome, ".qoder")
	_ = os.MkdirAll(agyDir, 0o755)
	_ = os.MkdirAll(qoderDir, 0o755)
	// 仅有空壳 plugin.json 但无 .mcp.json / mcp_config.json 时，agyConn 必须为 false
	_ = os.WriteFile(filepath.Join(agyDir, "plugin.json"), []byte(`{"name":"meow-pet"}`), 0o644)
	oldWinExe := filepath.Join(winHome, "OldPortable", "MeowPet.exe")
	_ = os.MkdirAll(filepath.Dir(oldWinExe), 0o755)
	_ = os.WriteFile(oldWinExe, []byte("MZ"), 0o755)
	_ = os.WriteFile(filepath.Join(qoderDir, "mcp.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meowpet":{"command":%q,"args":["mcp"]}}}`, oldWinExe)), 0o644)

	winEnv := AgentEnv{
		HomeDir:        winHome,
		MeowHomeDir:    winMeow,
		ExecutablePath: `D:\Apps\MeowPet\MeowPet.exe`,
		Port:           17920,
		GOOS:           "windows",
	}
	stWin1 := winEnv.Status()
	if !stWin1.InApplications {
		t.Fatalf("expected fixed Windows folder %q to report InApplications=true", winEnv.ExecutablePath)
	}
	winTempEnv := winEnv
	winTempEnv.ExecutablePath = `C:\Windows\Temp\MeowPet\MeowPet.exe`
	if winTempEnv.Status().InApplications {
		t.Fatal("expected Windows Temp directory to report InApplications=false")
	}
	winUNCEnv := winEnv
	winUNCEnv.ExecutablePath = `\\Mac\Home\Desktop\MeowPet.exe`
	if winUNCEnv.Status().InApplications {
		t.Fatal("expected Windows UNC network path to report InApplications=false")
	}
	for _, c := range stWin1.Clients {
		if c.ID == "antigravity" && c.Connected {
			t.Fatalf("expected antigravity without valid MCP config file to report Connected=false, got %+v", c)
		}
		if c.ID == "qoder" && (!c.Connected || !c.PathDrift) {
			t.Fatalf("expected Windows qoder with undeleted old exe != ExecutablePath to report Connected=true & PathDrift=true, got %+v", c)
		}
	}
	// 写入大小写不同但指向同一 Windows 可执行路径的 .mcp.json 后，agyConn=true 且 PathDrift=false
	_ = os.WriteFile(filepath.Join(agyDir, ".mcp.json"), []byte(`{"mcpServers":{"meowpet":{"command":"d:\\apps\\meowpet\\meowpet.exe","args":["mcp"]}}}`), 0o644)
	stWin2 := winEnv.Status()
	for _, c := range stWin2.Clients {
		if c.ID == "antigravity" && (!c.Connected || c.PathDrift) {
			t.Fatalf("expected case-insensitive Windows .mcp.json to report Connected=true & PathDrift=false, got %+v", c)
		}
	}
}

type testRoundTripFunc func(*http.Request) (*http.Response, error)

func (f testRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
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
	if cPrev != 200 || rPrev["ok"] != true || rPrev["bgStripped"] != true || rPrev["previewBase64"] == "" {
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

func TestUpdateCheckerSemverApiTrayAndPersistence(t *testing.T) {
	// 1) CompareSemver 全边界覆盖
	semverCases := []struct {
		a, b string
		want int
	}{
		{"v2.1.0", "2.0.0", 1},
		{"2.0.0", "v2.1.0", -1},
		{"v2.1.0", "2.1", 0},
		{"2.1", "v2.1.0", 0},
		{"v2.1.0", "v2.1.0-beta.1", 1},
		{"v2.1.0-beta.1", "v2.1.0", -1},
		{"v2.1.0-beta.2", "v2.1.0-beta.10", -1},
		{"v2.1.0-rc.1", "v2.1.0-beta.9", 1},
		{"v2.0.10", "v2.0.9", 1},
		{"v2.0.0+build.9", "2.0.0", 0},
	}
	for _, tc := range semverCases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	// 2) IsAllowedUpdateURL 白名单与非法域名/非安全协议拦截
	httpsPrefix := "https" + "://"
	httpPrefix := "http" + "://"
	ghHost := "github" + ".com"
	ghObjectsHost := "objects.githubusercontent" + ".com"
	ghReleaseAssetsHost := "release-assets.githubusercontent" + ".com"
	repoBase := httpsPrefix + ghHost + "/Esmeralda-11/meow-pet"
	archiveExt := "." + "zip"

	allowedURLs := []string{
		OfficialReleasesPageURL,
		repoBase + "/releases/tag/v2.1.0",
		repoBase + "/releases/download/v2.1.0/MeowPet-macOS" + archiveExt,
		httpsPrefix + ghObjectsHost + "/github-production-release-asset/123/asset",
		httpsPrefix + ghReleaseAssetsHost + "/github-production-release-asset/456/asset",
	}
	for _, u := range allowedURLs {
		if !IsAllowedUpdateURL(u) {
			t.Fatalf("expected allowed update URL %q", u)
		}
	}
	blockedURLs := []string{
		"",
		httpPrefix + ghHost + "/Esmeralda-11/meow-pet/releases/latest",
		httpsPrefix + "other-domain.test/Esmeralda-11/meow-pet/releases/latest",
		httpsPrefix + ghHost + "/other-owner/meow-pet/releases/latest",
		httpsPrefix + ghHost + "/Esmeralda-11/meow-pet-other/releases/latest",
		"localfile" + ":///tmp/item",
		"customscheme" + ":action",
	}
	for _, u := range blockedURLs {
		if IsAllowedUpdateURL(u) {
			t.Fatalf("expected blocked update URL %q", u)
		}
		if got := SanitizeUpdateURL(u); got != OfficialReleasesPageURL {
			t.Fatalf("expected SanitizeUpdateURL(%q) fallback to %q, got %q", u, OfficialReleasesPageURL, got)
		}
	}

	// 3) SelectPlatformDownloadURL 双端匹配（确保 darwin 不会被 windows 的 win 子串误匹配）与安全回退
	macPkg := repoBase + "/releases/download/v2.1.0/MeowPet-darwin-universal" + archiveExt
	winPkg := repoBase + "/releases/download/v2.1.0/MeowPet-windows-amd64" + archiveExt
	releasePage := repoBase + "/releases/tag/v2.1.0"
	sampleAssets := []githubReleaseAsset{
		{Name: "checksums.txt", BrowserDownloadURL: repoBase + "/releases/download/v2.1.0/checksums.txt"},
		{Name: "MeowPet-darwin-universal" + archiveExt, BrowserDownloadURL: macPkg},
		{Name: "MeowPet-windows-amd64" + archiveExt, BrowserDownloadURL: winPkg},
	}
	if got := SelectPlatformDownloadURL("darwin", sampleAssets, releasePage); got != macPkg {
		t.Fatalf("darwin asset selection = %q, want %q", got, macPkg)
	}
	if got := SelectPlatformDownloadURL("windows", sampleAssets, releasePage); got != winPkg {
		t.Fatalf("windows asset selection = %q, want %q", got, winPkg)
	}
	macOnlyAssets := []githubReleaseAsset{{Name: "MeowPet-darwin-arm64" + archiveExt, BrowserDownloadURL: macPkg}}
	if got := SelectPlatformDownloadURL("windows", macOnlyAssets, releasePage); got != releasePage {
		t.Fatalf("windows on darwin-only assets should fallback to %q, got %q", releasePage, got)
	}
	untrustedAssets := []githubReleaseAsset{{Name: "MeowPet-macos" + archiveExt, BrowserDownloadURL: httpsPrefix + "other-domain.test/pkg" + archiveExt}}
	if got := SelectPlatformDownloadURL("darwin", untrustedAssets, httpsPrefix+"other-domain.test/release"); got != OfficialReleasesPageURL {
		t.Fatalf("untrusted asset & html_url should fallback to official releases page, got %q", got)
	}

	// 4) SummarizeReleaseNotes Markdown 清洗、最多 2 行与 <= 160 字符截断
	rawNotes := "## v2.1.0 更新亮点\n\n- **新增** 纯 Go 原生静默版本检测与 [版本说明](" + OfficialReleasesPageURL + ")\n- 优化双端托盘菜单与 `update-state.json` 原子缓存，超长文本测试" +
		strings.Repeat("喵", 180) +
		"\n- 第三行应被省略"
	summary := SummarizeReleaseNotes(rawNotes)
	if strings.Contains(summary, "##") || strings.Contains(summary, "**") || strings.Contains(summary, httpsPrefix) || strings.Contains(summary, "第三行") {
		t.Fatalf("SummarizeReleaseNotes did not clean markdown or cap lines: %q", summary)
	}
	if len(strings.Split(summary, "\n")) > 2 || len([]rune(summary)) > 160 {
		t.Fatalf("SummarizeReleaseNotes exceeded 2 lines or 160 runes: lines=%d runes=%d text=%q", len(strings.Split(summary, "\n")), len([]rune(summary)), summary)
	}

	// 5) 离线模拟 GitHub Release API 全链路校验（httptest.Server，兼容零套接字沙箱回退）
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	t.Setenv("MEOW_PET_NO_OPEN", "1")

	prevAppVer := AppVersion
	AppVersion = "2.0.0"
	defer func() { AppVersion = prevAppVer }()

	var (
		hits       int32
		respStatus int32 = http.StatusOK
		respTag          = "v2.1.0"
		respDraft  bool
		respPre    bool
		gotAccept  string
		gotUA      string
	)
	releaseHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		code := int(atomic.LoadInt32(&respStatus))
		if code != http.StatusOK {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"mock status"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		macAssetName := "MeowPet-macos-universal" + archiveExt
		winAssetName := "MeowPet-windows-x64" + archiveExt
		payload := map[string]any{
			"tag_name":     respTag,
			"name":         "MeowPet " + respTag,
			"body":         "- 新增纯 Go 原生新版本检测\n- 保持零打扰陪伴体验",
			"html_url":     repoBase + "/releases/tag/" + respTag,
			"published_at": "2026-12-13T12:00:00Z",
			"draft":        respDraft,
			"prerelease":   respPre,
			"assets": []map[string]any{
				{
					"name":                 macAssetName,
					"browser_download_url": repoBase + "/releases/download/" + respTag + "/" + macAssetName,
				},
				{
					"name":                 winAssetName,
					"browser_download_url": repoBase + "/releases/download/" + respTag + "/" + winAssetName,
				},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	})

	var mockClient *http.Client
	if ln, listenErr := net.Listen("tcp", "127.0.0.1:0"); listenErr == nil {
		srv := httptest.NewUnstartedServer(releaseHandler)
		srv.Listener = ln
		srv.Start()
		defer srv.Close()
		t.Setenv("MEOW_UPDATE_API_URL", srv.URL)
		mockClient = srv.Client()
	} else {
		t.Setenv("MEOW_UPDATE_API_URL", httpPrefix+"127.0.0.1:17999/releases/latest")
		mockClient = &http.Client{
			Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				releaseHandler.ServeHTTP(rec, r)
				return rec.Result(), nil
			}),
		}
	}

	fakeNow := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	wireUpdater := func(u *UpdateManager) {
		u.httpClient = mockClient
		u.goos = "darwin"
		u.nowFn = func() time.Time { return fakeNow }
	}

	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	wireUpdater(ctrl.updater)
	bridge := NewBridgeServer(17998, ctrl)

	doBridgeJSON := func(method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Host = "127.0.0.1:17998"
		req.RemoteAddr = "127.0.0.1:54321"
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// 初始无更新时托盘严格维持 9 项
	if items := BuildTrayMenuItems(ctrl.StateSnapshot()); len(items) != 9 {
		t.Fatalf("expected initial tray menu strictly 9 items, got %d", len(items))
	}

	// 后台静默检查发现 v2.1.0：单次轻气泡 + 托盘变为 10 项 + GET /api/state 与 GET /api/update 同步
	updInfo := ctrl.CheckForUpdates(context.Background(), false)
	if !updInfo.HasUpdate || updInfo.LatestVersion != "2.1.0" || updInfo.Status != "available" {
		t.Fatalf("unexpected background update info: %+v", updInfo)
	}
	if gotAccept != "application/vnd.github+json" || !strings.HasPrefix(gotUA, "MeowPet/2.0.0") {
		t.Fatalf("unexpected request headers Accept=%q User-Agent=%q", gotAccept, gotUA)
	}
	wantBubble := "喵～发现 MeowPet v2.1.0 新版本啦，在工坊设置里可一键下载"
	if snap := ctrl.StateSnapshot(); snap.SpeechText != wantBubble || snap.Version != "2.0.0" || snap.Update == nil || !snap.Update.HasUpdate {
		t.Fatalf("expected speech bubble & state update, got speech=%q ver=%q upd=%+v", snap.SpeechText, snap.Version, snap.Update)
	}
	trayWithUpdate := BuildTrayMenuItems(ctrl.StateSnapshot())
	if len(trayWithUpdate) != 10 || trayWithUpdate[7].Action != "open_update" || trayWithUpdate[7].Title != "发现新版本 v2.1.0…" {
		t.Fatalf("expected 10 tray items with open_update at index 7, got %+v", trayWithUpdate)
	}

	recGetUpd, bodyGetUpd := doBridgeJSON(http.MethodGet, "/api/update", "")
	if recGetUpd.Code != http.StatusOK || bodyGetUpd["ok"] != true {
		t.Fatalf("GET /api/update failed: code=%d body=%v", recGetUpd.Code, bodyGetUpd)
	}
	recGetState, bodyGetState := doBridgeJSON(http.MethodGet, "/api/state", "")
	if recGetState.Code != http.StatusOK || bodyGetState["version"] != "2.0.0" {
		t.Fatalf("GET /api/state missing version: code=%d body=%v", recGetState.Code, bodyGetState)
	}

	// 24h 冷却期内后台检查直接命中本地缓存（不重复发请求、不重复弹气泡）
	ctrl.ClearCareSpeech()
	hitsBeforeCooldown := atomic.LoadInt32(&hits)
	fakeNow = fakeNow.Add(2 * time.Hour)
	ctrl.CheckForUpdates(context.Background(), false)
	if atomic.LoadInt32(&hits) != hitsBeforeCooldown {
		t.Fatalf("expected 24h cooldown cache hit without HTTP call, hits %d -> %d", hitsBeforeCooldown, atomic.LoadInt32(&hits))
	}
	if snap := ctrl.StateSnapshot(); snap.SpeechText != "" {
		t.Fatalf("expected speech bubble not to repeat for v2.1.0, got %q", snap.SpeechText)
	}

	// 手动 POST /api/update/check 强制穿透 24h 缓存刷新，但同一版本仍不重弹气泡
	recManualCheck, _ := doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if recManualCheck.Code != http.StatusOK || atomic.LoadInt32(&hits) != hitsBeforeCooldown+1 {
		t.Fatalf("expected manual check to bypass cooldown, code=%d hits=%d", recManualCheck.Code, atomic.LoadInt32(&hits))
	}

	// POST /api/update/open 返回经白名单校验的 macOS 压缩包下载链接
	recOpen, bodyOpen := doBridgeJSON(http.MethodPost, "/api/update/open", "{}")
	wantOpenURL := repoBase + "/releases/download/v2.1.0/MeowPet-macos-universal" + archiveExt
	if recOpen.Code != http.StatusOK || bodyOpen["url"] != wantOpenURL {
		t.Fatalf("POST /api/update/open got code=%d url=%v, want %q", recOpen.Code, bodyOpen["url"], wantOpenURL)
	}

	// POST /api/update/dismiss 忽略当前新版：落盘 update-state.json、托盘恢复 9 项、重启后保持忽略
	recDismiss, _ := doBridgeJSON(http.MethodPost, "/api/update/dismiss", `{"version":"2.1.0"}`)
	if recDismiss.Code != http.StatusOK {
		t.Fatalf("POST /api/update/dismiss failed: %d", recDismiss.Code)
	}
	if !ctrl.StateSnapshot().Update.Dismissed {
		t.Fatalf("expected update dismissed=true after dismiss call")
	}
	if items := BuildTrayMenuItems(ctrl.StateSnapshot()); len(items) != 9 {
		t.Fatalf("expected tray menu back to 9 items after dismiss, got %d", len(items))
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "update-state.json")); statErr != nil {
		t.Fatalf("expected update-state.json persisted on disk: %v", statErr)
	}

	ctrl2 := NewAppController(17997, true)
	defer ctrl2.QuitApplication()
	wireUpdater(ctrl2.updater)
	snap2 := ctrl2.StateSnapshot()
	if snap2.Update == nil || !snap2.Update.HasUpdate || !snap2.Update.Dismissed {
		t.Fatalf("expected restarted controller to preserve dismissed state for v2.1.0, got %+v", snap2.Update)
	}
	if items2 := BuildTrayMenuItems(snap2); len(items2) != 9 {
		t.Fatalf("expected restarted controller tray menu to remain 9 items, got %d", len(items2))
	}

	// 远端发布更高版本 v2.2.0 时自动解除旧版忽略状态
	respTag = "v2.2.0"
	recNewer, _ := doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if recNewer.Code != http.StatusOK {
		t.Fatalf("manual check for v2.2.0 failed: %d", recNewer.Code)
	}
	snapNewer := ctrl.StateSnapshot()
	if snapNewer.Update == nil || snapNewer.Update.LatestVersion != "2.2.0" || snapNewer.Update.Dismissed {
		t.Fatalf("expected newer v2.2.0 to clear dismissed state, got %+v", snapNewer.Update)
	}
	if itemsNewer := BuildTrayMenuItems(snapNewer); len(itemsNewer) != 10 || itemsNewer[7].Title != "发现新版本 v2.2.0…" {
		t.Fatalf("expected tray menu to prompt v2.2.0, got %+v", itemsNewer)
	}

	// 远端版本 <= 当前版本时返回 up_to_date
	respTag = "v2.0.0"
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snapUp := ctrl.StateSnapshot(); snapUp.Update.HasUpdate || snapUp.Update.Status != "up_to_date" {
		t.Fatalf("expected up_to_date when remote == current, got %+v", snapUp.Update)
	}

	// 草稿或预发布版本被忽略：手动检查返回 no_release，后台静默检查不报错
	respTag = "v2.3.0-beta.1"
	respPre = true
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snapPre := ctrl.StateSnapshot(); snapPre.Update.HasUpdate || snapPre.Update.Status != "no_release" || snapPre.Update.Error != "暂未发布公开版本" {
		t.Fatalf("expected prerelease manual check -> no_release, got %+v", snapPre.Update)
	}
	respPre = false

	// HTTP 404 -> 手动检查返回 no_release
	atomic.StoreInt32(&respStatus, http.StatusNotFound)
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snap404 := ctrl.StateSnapshot(); snap404.Update.Status != "no_release" || snap404.Update.Error != "暂未发布公开版本" {
		t.Fatalf("expected 404 manual check -> no_release, got %+v", snap404.Update)
	}

	// HTTP 500 -> 手动检查明确返回中文 error；随后推进 >24h 触发后台静默检查绝不弹红字错误
	atomic.StoreInt32(&respStatus, http.StatusInternalServerError)
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snap500 := ctrl.StateSnapshot(); snap500.Update.Status != "error" || !strings.Contains(snap500.Update.Error, "暂时无法连接更新服务") {
		t.Fatalf("expected 500 manual check -> Chinese error, got %+v", snap500.Update)
	}

	ctrlSilent := NewAppController(17996, true)
	defer ctrlSilent.QuitApplication()
	wireUpdater(ctrlSilent.updater)
	fakeNow = fakeNow.Add(48 * time.Hour)
	silentInfo := ctrlSilent.CheckForUpdates(context.Background(), false)
	if silentInfo.Status == "error" || silentInfo.Error != "" {
		t.Fatalf("expected background 500 check to remain silent without error, got %+v", silentInfo)
	}
}

func TestUpdateHardeningSecurityAndResilience(t *testing.T) {
	// 1. parseSemver 拒绝非法预发布后缀与超长字符串
	for _, bad := range []string{"2.1.0-", "2.1.0-beta..1", "2.1.0-beta&1", "2.1.0-rc 1", "2.1.0-" + strings.Repeat("a", 70)} {
		if parseSemver(bad).valid {
			t.Fatalf("expected parseSemver(%q) to be invalid", bad)
		}
	}
	if !parseSemver("v2.1.0-beta.1").valid {
		t.Fatal("expected v2.1.0-beta.1 to be valid semver")
	}

	// 2. MEOW_UPDATE_API_URL 仅允许本机回环地址，忽略任意外部地址
	tmp := t.TempDir()
	t.Setenv("MEOW_UPDATE_API_URL", "https://evil.example/releases/latest")
	um := NewUpdateManager(tmp)
	if got := um.effectiveEndpoint(); got != DefaultUpdateAPIEndpoint {
		t.Fatalf("expected external MEOW_UPDATE_API_URL to be ignored, got %q", got)
	}
	t.Setenv("MEOW_UPDATE_API_URL", "http://127.0.0.1:18799/latest")
	if got := um.effectiveEndpoint(); got != "http://127.0.0.1:18799/latest" {
		t.Fatalf("expected loopback MEOW_UPDATE_API_URL to be accepted, got %q", got)
	}
	t.Setenv("MEOW_UPDATE_API_URL", "")

	// 3. 默认 HTTP 客户端重定向钩子拦截跨域名与 HTTPS->HTTP 降级
	defClient := defaultUpdateHTTPClient()
	origReq, _ := http.NewRequest(http.MethodGet, DefaultUpdateAPIEndpoint, nil)
	for _, badTarget := range []string{
		"http://api.github.com/repos/Esmeralda-11/meow-pet/releases/latest",
		"https://evil.example/payload.json",
		"https://github.com.evil.example/releases/latest",
	} {
		nextReq, _ := http.NewRequest(http.MethodGet, badTarget, nil)
		if err := defClient.CheckRedirect(nextReq, []*http.Request{origReq}); err == nil {
			t.Fatalf("expected CheckRedirect to reject %q", badTarget)
		}
	}
	okReq, _ := http.NewRequest(http.MethodGet, "https://github.com/Esmeralda-11/meow-pet/releases/latest", nil)
	if err := defClient.CheckRedirect(okReq, []*http.Request{origReq}); err != nil {
		t.Fatalf("expected CheckRedirect to allow official GitHub HTTPS redirect, got %v", err)
	}

	// 4. 已有缓存新版时，手动检查遇 429 限流或 ctx 取消不得抹掉 HasUpdate、DownloadURL 与托盘项；且手动首检记录 NotifiedVersion 防次日重弹气泡；漏勾 prerelease 标志的测试版标签也需拦截
	repoBase := "https://github.com/Esmeralda-11/meow-pet"
	var mode int32 // 0=v2.1.0, 1=429, 2=untagged-prerelease
	fakeNow := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	mockClient := &http.Client{
		Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			m := atomic.LoadInt32(&mode)
			if m == 1 {
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"message":"rate limit"}`)),
					Request:    r,
				}, nil
			}
			tag := "v2.1.0"
			if m == 2 {
				tag = "v2.4.0-rc.1"
			}
			payload := map[string]any{
				"tag_name":   tag,
				"name":       "MeowPet " + tag,
				"body":       "## 新特性\n- 修复若干边界问题",
				"html_url":   repoBase + "/releases/tag/" + tag,
				"draft":      false,
				"prerelease": false,
				"assets": []map[string]any{
					{"name": "MeowPet-macOS-universal.zip", "browser_download_url": repoBase + "/releases/download/" + tag + "/MeowPet-macOS-universal.zip"},
				},
			}
			b, _ := json.Marshal(payload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(b)),
				Request:    r,
			}, nil
		}),
	}

	um2 := NewUpdateManager(t.TempDir())
	um2.httpClient = mockClient
	um2.goos = "darwin"
	um2.nowFn = func() time.Time { return fakeNow }
	um2.currentVersionFn = func() string { return "2.0.0" }

	// 手动首检发现 v2.1.0 -> 记录 NotifiedVersion，随后 25 小时后后台静默检查不再弹气泡
	infoManual, notifyManual := um2.Check(context.Background(), true)
	if !infoManual.HasUpdate || infoManual.LatestVersion != "2.1.0" || notifyManual != "" {
		t.Fatalf("expected manual discovery of v2.1.0 without bubble, got info=%+v notify=%q", infoManual, notifyManual)
	}
	fakeNow = fakeNow.Add(25 * time.Hour)
	_, notifyBg := um2.Check(context.Background(), false)
	if notifyBg != "" {
		t.Fatalf("expected background check after manual discovery NOT to pop duplicate bubble, got %q", notifyBg)
	}

	// 手动重检遇到 429 限流 -> 必须保留 HasUpdate=true 与 DownloadURL，仅附加错误提示
	atomic.StoreInt32(&mode, 1)
	info429, _ := um2.Check(context.Background(), true)
	wantDL := repoBase + "/releases/download/v2.1.0/MeowPet-macOS-universal.zip"
	if !info429.HasUpdate || info429.LatestVersion != "2.1.0" || info429.DownloadURL != wantDL || !strings.Contains(info429.Error, "检查过于频繁") {
		t.Fatalf("expected transient 429 manual error to preserve cached update & download URL, got %+v", info429)
	}
	if gotDL := um2.SafeDownloadURL(); gotDL != wantDL {
		t.Fatalf("expected SafeDownloadURL to preserve cached asset URL after 429, got %q", gotDL)
	}

	// 手动检查遇到 context.Canceled -> 保持既有快照不被篡改
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	infoCanceled, _ := um2.Check(cancelCtx, true)
	if !infoCanceled.HasUpdate || infoCanceled.LatestVersion != "2.1.0" {
		t.Fatalf("expected canceled manual check to keep cached update, got %+v", infoCanceled)
	}

	// 漏勾 prerelease 的 v2.4.0-rc.1 标签，对稳定版 2.0.0 返回 no_release
	atomic.StoreInt32(&mode, 2)
	um3 := NewUpdateManager(t.TempDir())
	um3.httpClient = mockClient
	um3.goos = "darwin"
	um3.currentVersionFn = func() string { return "2.0.0" }
	infoUntaggedPre, _ := um3.Check(context.Background(), true)
	if infoUntaggedPre.HasUpdate || infoUntaggedPre.Status != "no_release" {
		t.Fatalf("expected untagged prerelease v2.4.0-rc.1 to be ignored for stable client, got %+v", infoUntaggedPre)
	}
}
