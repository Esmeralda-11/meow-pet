package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestSparseV3CompactGridUtilizationAndGPUPremul(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	// 1) 单图猫：严格 1×1 = 192×208，100% 像素利用率，GPU 纹理与碰撞位图均为 192×208
	// 构造左高右低的 L 形轮廓：归一化居中后，上半部仅左侧不透明、右侧透明，便于验证镜像命中翻转
	singleSrc := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	for y := 44; y < 188; y++ {
		for x := 40; x < 92; x++ {
			singleSrc.SetNRGBA(x, y, color.NRGBA{210, 118, 66, 255})
		}
	}
	for y := 152; y < 188; y++ {
		for x := 92; x < 152; x++ {
			singleSrc.SetNRGBA(x, y, color.NRGBA{210, 118, 66, 255})
		}
	}
	pack1, var1, err := ps.ImportSingleCat(ImportSingleCatRequest{
		Name: "单图紧包猫", PackID: "sparse-suite", VariantID: "cat-1f",
		ImageBase64: encodeTestNRGBADataURL(t, singleSrc),
	})
	if err != nil {
		t.Fatalf("ImportSingleCat failed: %v", err)
	}
	if var1.Layout != "sparse-v3" || var1.PoseSchema != 3 || var1.Cols != 1 || var1.Rows != 1 || !var1.SingleImage {
		t.Fatalf("unexpected 1-frame sparse-v3 metadata: %+v", var1)
	}
	if var1.FrameIndex["idle_open"] != 0 || len(var1.FrameIndex) != 1 || len(var1.FrameAnchors) != 1 {
		t.Fatalf("expected single idle_open frameIndex/frameAnchors, got idx=%v anc=%v", var1.FrameIndex, var1.FrameAnchors)
	}
	_, resolved1, raw1 := ps.ResolveVariant(pack1.ID, var1.ID)
	dec1, _, err := image.Decode(bytes.NewReader(raw1))
	if err != nil || dec1.Bounds().Dx() != StandardCellW || dec1.Bounds().Dy() != StandardCellH {
		t.Fatalf("expected 192x208 1x1 PNG on disk, err=%v bounds=%v", err, dec1.Bounds())
	}
	atlas1 := NewSpriteAtlas(resolved1, raw1)
	rgba1, gw, gh, gcols, grows, cw, ch := atlas1.GPUPremulSheet()
	if gw != StandardCellW || gh != StandardCellH || gcols != 1 || grows != 1 || cw != StandardCellW || ch != StandardCellH || len(rgba1) != gw*gh*4 {
		t.Fatalf("expected compact 1x1 GPUPremulSheet, got %dx%d grid=%dx%d cell=%dx%d", gw, gh, gcols, grows, cw, ch)
	}
	atlas1.ReleaseSheetAfterGPUUpload()
	pHit := PetPose{Row: 0, Col: 0, GPURow: 0, GPUCol: 0, DrawLeft: 100, DrawTop: 100, DrawW: StandardCellW, DrawH: StandardCellH}
	if !atlas1.HitTestPoseOpaque(pHit, 165, 190) || atlas1.HitTestPoseOpaque(pHit, 227, 190) {
		t.Fatal("expected unmirrored hit on upper-left L-body only after GPU sheet release")
	}
	pHit.Mirrored = true
	if atlas1.HitTestPoseOpaque(pHit, 165, 190) || !atlas1.HitTestPoseOpaque(pHit, 227, 190) {
		t.Fatal("expected mirrored hit on upper-right L-body only after GPU sheet release")
	}

	// 2) K=4 / K=12 / K=16 / K=40 紧打包网格与磁盘尺寸验证
	cases := []struct {
		id       string
		keys     []string
		wantCols int
		wantRows int
	}{
		{"cat-4f", []string{"idle_open", "idle_blink", "read", "sleep"}, 4, 1},
		{"cat-12f", func() []string {
			out := make([]string, 0, 12)
			for _, sp := range AllBatchPoseSpecs {
				out = append(out, sp.Key)
			}
			return out
		}(), 8, 2},
		{"cat-16f", func() []string {
			out := make([]string, 0, 16)
			for _, sp := range AllBatchPoseSpecs {
				out = append(out, sp.Key)
			}
			return append(out, "jump_rise", "jump_apex", "jump_fall", "jump_land")
		}(), 8, 2},
		{"cat-40f", func() []string {
			out := make([]string, 0, 40)
			for _, sp := range allKnownPoseSpecs {
				out = append(out, sp.Key)
			}
			return out
		}(), 8, 5},
	}
	for _, tc := range cases {
		frames := make(map[string]string, len(tc.keys))
		for i, k := range tc.keys {
			col := color.NRGBA{uint8(60 + (i*17)%160), uint8(80 + (i*23)%150), uint8(90 + (i*31)%140), 255}
			frames[k] = encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 136, 0, col))
		}
		_, v, err := ps.CommitBatchesCat(CommitBatchesRequest{
			PackID: "sparse-suite", VariantID: tc.id, Name: tc.id, Frames: frames, ReplaceAllPoses: true,
		})
		if err != nil {
			t.Fatalf("%s commit failed: %v", tc.id, err)
		}
		if v.Layout != "sparse-v3" || v.PoseSchema != 3 || v.Cols != tc.wantCols || v.Rows != tc.wantRows ||
			len(v.FrameIndex) != len(tc.keys) || len(v.FrameAnchors) != len(tc.keys) || v.FrameIndex["idle_open"] != 0 {
			t.Fatalf("%s unexpected sparse-v3 metadata: cols=%d/%d rows=%d/%d idx=%d anc=%d idleSlot=%d",
				tc.id, v.Cols, tc.wantCols, v.Rows, tc.wantRows, len(v.FrameIndex), len(v.FrameAnchors), v.FrameIndex["idle_open"])
		}
		_, _, raw := ps.ResolveVariant("sparse-suite", tc.id)
		dec, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil || dec.Bounds().Dx() != tc.wantCols*StandardCellW || dec.Bounds().Dy() != tc.wantRows*StandardCellH {
			t.Fatalf("%s unexpected PNG dimensions: err=%v got=%v want=%dx%d",
				tc.id, err, dec.Bounds(), tc.wantCols*StandardCellW, tc.wantRows*StandardCellH)
		}
	}
}

func TestSparseV3WalkLeftOnlyAndGazeRightOnlyZeroCopyMirror(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	leftWalk := makeSplitColorPoseFixture(110, 128, color.NRGBA{220, 40, 40, 255}, color.NRGBA{40, 90, 230, 255})
	gazeRight := makeSplitColorPoseFixture(104, 134, color.NRGBA{40, 190, 80, 255}, color.NRGBA{230, 190, 40, 255})
	frames := map[string]string{
		"idle_open":   encodeTestNRGBADataURL(t, makeSolidPoseFixture(96, 136, 0, color.NRGBA{70, 75, 85, 255})),
		"walk_left_0": encodeTestNRGBADataURL(t, leftWalk),
		"walk_left_1": encodeTestNRGBADataURL(t, leftWalk),
		"walk_left_2": encodeTestNRGBADataURL(t, leftWalk),
		"walk_left_3": encodeTestNRGBADataURL(t, leftWalk),
		"gaze_right":  encodeTestNRGBADataURL(t, gazeRight),
	}
	_, v, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "mirror-pack", VariantID: "mirror-cat", Name: "零复制镜像猫", Frames: frames, ReplaceAllPoses: true,
	})
	if err != nil {
		t.Fatalf("commit mirror-cat failed: %v", err)
	}
	// 仅存 6 帧真实图像，绝不翻倍复制到 8×11
	if v.Cols != 6 || v.Rows != 1 || len(v.FrameIndex) != 6 || v.Asymmetric {
		t.Fatalf("expected 6x1 symmetric sparse-v3 cat, got cols=%d rows=%d idx=%d asym=%v", v.Cols, v.Rows, len(v.FrameIndex), v.Asymmetric)
	}

	_, rv, raw := ps.ResolveVariant("mirror-pack", "mirror-cat")
	atlas := NewSpriteAtlas(rv, raw)
	if !atlas.HasWalk || !atlas.HasGazeRows || atlas.Asymmetric {
		t.Fatalf("expected HasWalk && HasGazeRows && !Asymmetric, got %+v", atlas)
	}

	// Row 1（walk_right 逻辑行）应零拷贝映射到 walk_left 物理槽且 flip=true
	prR, pcR, flipR := atlas.ResolvePhysicalCell(1, 0)
	prL, pcL, flipL := atlas.ResolvePhysicalCell(2, 0)
	if prR != prL || pcR != pcL || !flipR || flipL {
		t.Fatalf("expected walk_left-only row1=(%d,%d,flip=%v) to reuse row2=(%d,%d,flip=%v) with flip=true",
			prR, pcR, flipR, prL, pcL, flipL)
	}
	// 验证物理构建 PetPose 时：向右走 effMirrored=true（翻转成朝右），向左走 effMirrored=false（保持原图朝左）
	actor := NewCatActor("mirror-actor", atlas, 0, 0, 1440, 900, 1.0, 600, false)
	actor.State = StateStrolling
	actor.Facing = 1
	poseRight := actor.CurrentPoseMode(10.0, "daily", false)
	if !poseRight.Mirrored || poseRight.GPURow != prR || poseRight.GPUCol != pcR {
		t.Fatalf("expected strolling right on walk_left-only cat to set Mirrored=true at (%d,%d), got %+v", prR, pcR, poseRight)
	}
	actor.Facing = -1
	poseLeft := actor.CurrentPoseMode(10.0, "daily", false)
	if poseLeft.Mirrored || poseLeft.GPURow != prR || poseLeft.GPUCol != pcR {
		t.Fatalf("expected strolling left on walk_left-only cat to keep Mirrored=false at (%d,%d), got %+v", prR, pcR, poseLeft)
	}

	// gaze_left（Row 10 Col 4）应零拷贝镜像复用 gaze_right（Row 9 Col 4）
	gRRow, gRCol, gRFlip := atlas.ResolvePhysicalCell(9, 4)
	gLRow, gLCol, gLFlip := atlas.ResolvePhysicalCell(10, 4)
	if gRRow != gLRow || gRCol != gLCol || gRFlip || !gLFlip {
		t.Fatalf("expected gaze_left to mirror gaze_right slot (%d,%d,flip=%v) vs (%d,%d,flip=%v)",
			gRRow, gRCol, gRFlip, gLRow, gLCol, gLFlip)
	}
}

func TestSparseV3PrecomputedAnchorsZeroScanParityAndRoundTripWithoutPosesDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	ps := NewPackStore()

	idleCell := makeSolidPoseFixture(92, 144, 10, color.NRGBA{68, 72, 82, 255})
	sleepCell := makeSolidPoseFixture(136, 92, 0, color.NRGBA{96, 86, 74, 255})
	_, v, err := ps.CommitBatchesCat(CommitBatchesRequest{
		PackID: "anchor-v3", VariantID: "precomp", Name: "预计算锚点猫", ReplaceAllPoses: true,
		Frames: map[string]string{
			"idle_open": encodeTestNRGBADataURL(t, idleCell),
			"sleep":     encodeTestNRGBADataURL(t, sleepCell),
		},
	})
	if err != nil {
		t.Fatalf("commit precomp failed: %v", err)
	}

	// 1) 校验编译期 FrameAnchors 与 ComputeImageFootAnchor 零漂移（< 1e-4），且运行时消费预计算锚点
	_, rv, raw := ps.ResolveVariant("anchor-v3", "precomp")
	dec, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode precomp sheet: %v", err)
	}
	sheet := toNRGBA(dec)
	for key, slot := range rv.FrameIndex {
		cell := extractNormalizedSheetCell(sheet, rv.Cols, rv.Rows, slot/rv.Cols, slot%rv.Cols, false)
		want := ComputeImageFootAnchor(cell)
		got := rv.FrameAnchors[key]
		if math.Abs(got.FootY-want.FootY) >= 1e-4 || math.Abs(got.FootL-want.FootL) >= 1e-4 || math.Abs(got.FootR-want.FootR) >= 1e-4 {
			t.Fatalf("precomputed FrameAnchor[%s] mismatch: got=%+v want=%+v", key, got, want)
		}
	}

	// 注入自定义预计算锚点以证明运行时确实零扫描直读 FrameAnchors
	customVar := rv.Clone()
	customVar.FrameAnchors["idle_open"] = FrameAnchor{TopY: 0.2222, BottomY: 0.9111, FootY: 0.8888, FootL: 0.3111, FootR: 0.6888}
	atlasCustom := NewSpriteAtlas(customVar, raw)
	fy, fl, fr := atlasCustom.FootContactMetrics(0, 0, false)
	if math.Abs(fy-0.8888) > 1e-6 || math.Abs(fl-0.3111) > 1e-6 || math.Abs(fr-0.6888) > 1e-6 || math.Abs(atlasCustom.TopYRatio(0, 0)-0.2222) > 1e-6 {
		t.Fatalf("expected sparse-v3 runtime to consume precomputed FrameAnchors directly, got fy=%.4f fl=%.4f fr=%.4f top=%.4f",
			fy, fl, fr, atlasCustom.TopYRatio(0, 0))
	}

	// 2) 删除磁盘 poses/ 目录后，ReadCatPoses 仍可从 sparse-v3 紧凑精灵表按 FrameIndex 无损还原全部已上传帧
	posesDir := filepath.Join(ps.PacksDir, "anchor-v3", "poses", "precomp")
	if err := os.RemoveAll(posesDir); err != nil {
		t.Fatalf("remove poses dir: %v", err)
	}
	res, err := ps.ReadCatPosesWithAnchors("anchor-v3", "precomp")
	if err != nil {
		t.Fatalf("ReadCatPosesWithAnchors after removing poses dir failed: %v", err)
	}
	if len(res.Frames) != 2 || res.Frames["idle_open"] == "" || res.Frames["sleep"] == "" || res.Layout != "sparse-v3" {
		t.Fatalf("expected 2 frames restored from sparse-v3 sheet, got layout=%s keys=%d", res.Layout, len(res.Frames))
	}
	_ = v

	// 3) 内置模板大黑显式声明 poseSchema: 2 与 40 帧 providedPoses，并保持 codex-v2-8x11 100% 只读兼容
	daheiJSON, ok := ps.ReadTemplateBytes("dahei", "pack.json")
	if !ok {
		t.Fatal("failed to read built-in dahei pack.json")
	}
	var daheiPack PetPack
	if err := json.Unmarshal(daheiJSON, &daheiPack); err != nil || len(daheiPack.Variants) != 1 {
		t.Fatalf("invalid dahei pack.json: err=%v variants=%d", err, len(daheiPack.Variants))
	}
	dv := daheiPack.Variants[0]
	if dv.Layout != "codex-v2-8x11" || dv.PoseSchema != 2 || len(dv.ProvidedPoses) != 40 {
		t.Fatalf("expected dahei codex-v2-8x11 poseSchema=2 with 40 providedPoses, got layout=%s schema=%d count=%d",
			dv.Layout, dv.PoseSchema, len(dv.ProvidedPoses))
	}
	daheiAtlas := ps.LoadTestDaheiAtlasHelper(t)
	if !daheiAtlas.HasBlink || !daheiAtlas.HasWalk || !daheiAtlas.HasWave || !daheiAtlas.HasFullJump ||
		!daheiAtlas.HasCustomHold || !daheiAtlas.HasTilt || !daheiAtlas.HasSleep || !daheiAtlas.HasYarnRow ||
		!daheiAtlas.HasRead || !daheiAtlas.HasGazeRows || !daheiAtlas.Asymmetric {
		t.Fatalf("expected dahei declarative schema-2 atlas to enable all 40-pose capabilities: %+v", daheiAtlas)
	}
	// 存量老版 codex-v2-8x11（无 PoseSchema/ProvidedPoses）仍 100% 只读兼容
	legacySheet := BuildProgressive8x11Sheet(map[string]*image.NRGBA{
		"idle_open": idleCell,
		"wave":      makeSolidPoseFixture(110, 120, 0, color.NRGBA{230, 150, 60, 255}),
	})
	legacyRaw, _ := encodePNGBytes(legacySheet)
	legacyAtlas := NewSpriteAtlas(PetVariant{
		ID: "legacy-v1", Layout: "codex-v2-8x11", Cols: 8, Rows: 11,
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, WalkFrames: 1,
	}, legacyRaw)
	if legacyAtlas.IsSingleImage || !legacyAtlas.HasWave || legacyAtlas.HasWalk {
		t.Fatalf("expected legacy v1 codex-v2-8x11 read-only compat (HasWave=true, HasWalk=false), got %+v", legacyAtlas)
	}
	_ = fmt.Sprintf("verified %s", legacyAtlas.Variant.ID)
}
