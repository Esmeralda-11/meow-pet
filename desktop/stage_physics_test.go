package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacySingleImageAutoUpgradeAndDirtyPowerSaver(t *testing.T) {
	catImg := image.NewNRGBA(image.Rect(0, 0, 192, 208))
	drawTestCatWithGreenEyes(catImg, 96, 118, 48, 62, color.NRGBA{230, 140, 65, 255})
	rawPNG, _ := encodePNGBytes(catImg)

	// 验证磁盘遗留旧版 single-image (1×1) 猫包在 NewSpriteAtlas 入口零拷贝加载：逻辑 8×11 + 物理 1×1 (192×208)，绝不再膨胀成 88 格
	v := PetVariant{
		ID: "single-1", Name: "旧版单图猫", Layout: "single-image",
		FrameWidth: 192, FrameHeight: 208, Cols: 1, Rows: 1,
	}
	atlas := NewSpriteAtlas(v, rawPNG)
	if !atlas.IsSingleImage || atlas.Cols != 8 || atlas.Rows != 11 || atlas.PhysCols != 1 || atlas.PhysRows != 1 || atlas.CellW != StandardCellW || atlas.CellH != StandardCellH {
		t.Fatalf("expected legacy single-image cat to load compactly (logical 8x11, phys 1x1), got layout=%q logical=%dx%d phys=%dx%d cell=%dx%d",
			atlas.Variant.Layout, atlas.Cols, atlas.Rows, atlas.PhysCols, atlas.PhysRows, atlas.CellW, atlas.CellH)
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

}

func TestV3RetinaGPUMotionDragAndRenderState(t *testing.T) {
	// 1. DefaultPetSettings().PowerSaverFps == 60（默认真 60 FPS，省电模式显式勾选才为 24）
	def := DefaultPetSettings()
	if def.PowerSaverFps != 60 {
		t.Fatalf("expected DefaultPetSettings().PowerSaverFps == 60, got %d", def.PowerSaverFps)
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
	if scols != 1 || srows != 1 || sw != StandardCellW || sh != StandardCellH || len(sRGBA) != sw*sh*4 {
		t.Fatalf("expected single-image GPUPremulSheet to upload compact 1x1 192x208 sheet, got %dx%d (%dx%d)", sw, sh, scols, srows)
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
	normFrames, _ := respNorm["frames"].(map[string]any)
	normScales, _ := respNorm["scales"].(map[string]any)
	if len(normFrames) != 2 || respNorm["poses"] != nil {
		t.Fatalf("expected 2 normalized frames without legacy poses array, got %+v", respNorm)
	}
	if scApp, _ := normScales["walk_right_0"].(float64); scApp <= 0.64 || scApp >= 1.0 {
		t.Fatalf("expected oversized walk_right_0 scale < 1.0, got %.4f", scApp)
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
		"name":      "渐进四向橘",
		"packId":    "prog-pack",
		"variantId": "prog-cat",
		"frames":    progFrames,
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
		"packId":    "prog-pack",
		"variantId": "prog-cat",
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
	atlas8 := NewSpriteAtlas(var8, raw8)
	// 验证逻辑 Row 1 步态 4 帧循环 [0,1,2,3,0,1,2,3] 与逻辑 Row 7 毛线 [0,0,1,1,2,2,3,3] 通过 sparse-v3 物理映射精确对齐
	centerColor := func(row, col int) color.NRGBA {
		pr, pc, _ := atlas8.ResolvePhysicalCell(row, col)
		return sheet8.NRGBAAt(pc*StandardCellW+StandardCellW/2, pr*StandardCellH+130)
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
	wantWaveDur := atlas.TimedRowTotalSec(3, pawWaveFrameMs)
	if math.Abs(actor.GestureDuration-wantWaveDur) > 1e-6 {
		t.Fatalf("expected GesturePawWave duration == %.3fs, got %.3fs", wantWaveDur, actor.GestureDuration)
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
	legJumpAtlas := NewSpriteAtlas(legJumpVar, legJumpRaw)
	pr41, pc41, _ := legJumpAtlas.ResolvePhysicalCell(4, 1)
	pr42, pc42, _ := legJumpAtlas.ResolvePhysicalCell(4, 2)
	px41Hop := legJumpSheet.NRGBAAt(pc41*StandardCellW+StandardCellW/2, pr41*StandardCellH+StandardCellH/2)
	px42Leap := legJumpSheet.NRGBAAt(pc42*StandardCellW+StandardCellW/2, pr42*StandardCellH+StandardCellH/2)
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
		Name:      "核心正面跳猫",
		PackID:    "stage3-jump-pack",
		VariantID: "core-front-cat",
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
		Name:      "四段弧线跳猫",
		PackID:    "stage3-jump-pack",
		VariantID: "arc-jump-cat",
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
	if resolvedVar.Layout != "sparse-v3" || resolvedVar.Cols != 1 || resolvedVar.Rows != 1 ||
		sheet.Bounds().Dx() != StandardCellW || sheet.Bounds().Dy() != StandardCellH {
		t.Fatalf("expected compact 1x1 192x208 sparse-v3 sheet for single-image cat, got var=%+v bounds=%v", resolvedVar, sheet.Bounds())
	}

	atlas := NewSpriteAtlas(resolvedVar, raw)
	if !atlas.IsSingleImage || atlas.PhysCols != 1 || atlas.PhysRows != 1 {
		t.Fatal("expected SpriteAtlas.IsSingleImage=true with 1x1 physical grid")
	}
	// 核验任意逻辑槽位均零拷贝回退至物理 (0,0) 端坐帧（零 88 格平铺、零伪眨眼、零压扁）
	for _, rc := range [][2]int{{0, 2}, {6, 0}, {8, 1}, {4, 5}, {5, 1}} {
		if pr, pc, flip := atlas.ResolvePhysicalCell(rc[0], rc[1]); pr != 0 || pc != 0 || flip {
			t.Fatalf("single-image logical cell (%d,%d) resolved to phys (%d,%d) flip=%v, want (0,0) false", rc[0], rc[1], pr, pc, flip)
		}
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
	if v.Layout != "sparse-v3" || v.PoseSchema != 3 || len(v.ProvidedPoses) != 3 || v.Cols != 3 || v.Rows != 1 || len(v.FrameIndex) != 3 || len(v.FrameAnchors) != 3 {
		t.Fatalf("expected sparse-v3 PoseSchema=3 and 3 ProvidedPoses/FrameIndex/FrameAnchors, got layout=%s schema=%d cols=%d rows=%d poses=%v",
			v.Layout, v.PoseSchema, v.Cols, v.Rows, v.ProvidedPoses)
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
	snapNormal := AppStateSnapshot{Settings: DefaultPetSettings()}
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
