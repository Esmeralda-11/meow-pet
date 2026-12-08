package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestPNGDataURL(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{80, 160, 220, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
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

	// 非法 targetPackId 必须报错
	if _, err := ps.MoveVariant(PackManageRequest{
		PackID:       "group-a",
		VariantID:    strings.Repeat("x", 64),
		TargetPackID: "../evil",
	}); err == nil {
		t.Fatal("expected invalid targetPackId error")
	}

	// 64 字符冲突迁移必须合法派生 <= 64 字符的新标识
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

	// 删除至仅剩最后一只猫后，再次删除必须被拒绝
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
