package main

import (
	"math"
	"strings"
)

func sanitizeDPIScale(dpi float64) float64 {
	if !isFiniteFloat(dpi) || dpi <= 0 {
		return 1.0
	}
	return clampFloat(dpi, 1.0, 3.0)
}

func parseWMDpiChangedScale(wParam uintptr) (float64, bool) {
	if raw := uint32(wParam & 0xFFFF); raw >= 72 && raw <= 480 {
		return sanitizeDPIScale(float64(raw) / 96.0), true
	}
	return 1.0, false
}

func physToLogical(px, dpi float64) float64 { return px / sanitizeDPIScale(dpi) }
func logicalToPhys(pt, dpi float64) float64 { return pt * sanitizeDPIScale(dpi) }
func logicalToPhysInt(pt, dpi float64) int  { return int(math.Round(pt * sanitizeDPIScale(dpi))) }
func unpackSignedLParamPoint(l uintptr) (int32, int32) {
	return int32(int16(uint16(l & 0xFFFF))), int32(int16(uint16((l >> 16) & 0xFFFF)))
}

func physRectToLogical(left, top, right, bottom int32, dpi float64) (l, t, r, b float64) {
	sc := sanitizeDPIScale(dpi)
	return float64(left) / sc, float64(top) / sc, float64(right) / sc, float64(bottom) / sc
}

func rescaleActorForDPIChange(body *CatActor, oldDPI, newDPI float64) {
	o, n := sanitizeDPIScale(oldDPI), sanitizeDPIScale(newDPI)
	if body == nil || math.Abs(n-o) <= 1e-4 {
		return
	}
	ratio := o / n
	for _, p := range []*float64{
		&body.WorkLeft, &body.WorkTop, &body.WorkRight, &body.WorkBottom,
		&body.X, &body.Y, &body.HoldX, &body.HoldY, &body.HoldTargetX, &body.HoldTargetY,
		&body.PressX, &body.PressY, &body.GrabDX, &body.GrabDY, &body.DestinationX,
	} {
		*p *= ratio
	}
	body.FloorY = body.WorkBottom - 2.0
	if body.HasInitHeadY {
		body.SmoothedHeadY *= ratio
	}
	if isFiniteFloat(body.CursorX) && isFiniteFloat(body.CursorY) {
		body.CursorX, body.CursorY = body.CursorX*ratio, body.CursorY*ratio
		body.GazeTargetX, body.GazeTargetY = body.GazeTargetX*ratio, body.GazeTargetY*ratio
	}
	if body.HasLastHover {
		body.LastHoverX, body.LastHoverY = body.LastHoverX*ratio, body.LastHoverY*ratio
	}
	if body.ActiveTopBar.Valid {
		body.ActiveTopBar.Left, body.ActiveTopBar.Right, body.ActiveTopBar.TopY = body.ActiveTopBar.Left*ratio, body.ActiveTopBar.Right*ratio, body.ActiveTopBar.TopY*ratio
	}
	for i := range body.Particles {
		body.Particles[i].X, body.Particles[i].Y = body.Particles[i].X*ratio, body.Particles[i].Y*ratio
	}
	body.MarkDirty()
}

func scalePoseToPhysical(logicalPose PetPose, dpi float64, atlas *SpriteAtlas) PetPose {
	sc := sanitizeDPIScale(dpi)
	physW, physH := max(16, int(math.Round(float64(logicalPose.DrawW)*sc))), max(16, int(math.Round(float64(logicalPose.DrawH)*sc)))
	out := logicalPose
	out.DrawLeft, out.DrawTop, out.DrawW, out.DrawH = logicalPose.DrawLeft*sc, logicalPose.DrawTop*sc, physW, physH
	out.HeadX, out.HeadTopY = logicalPose.HeadX*sc, logicalPose.HeadTopY*sc
	out.ShadowX, out.ShadowY, out.ShadowRX, out.ShadowRY = logicalPose.ShadowX*sc, logicalPose.ShadowY*sc, logicalPose.ShadowRX*sc, logicalPose.ShadowRY*sc
	if atlas != nil {
		out.Frame = atlas.ScaledFrame(logicalPose.Row, logicalPose.Col, logicalPose.Mirrored, physW, physH, logicalPose.TiltDeg)
	}
	return out
}

func particleZBoxMetrics(dpi float64) (half, box int) {
	half = max(1, int(math.Round(12.0*sanitizeDPIScale(dpi))))
	return half, half * 2
}

func clampTraySingleClickDelayMs(sysDoubleClickMs uint32) uint32 {
	if sysDoubleClickMs == 0 {
		return 250
	}
	return uint32(clampInt(int(sysDoubleClickMs), 180, 320))
}

var excludedPerchWindowClasses = map[string]bool{
	"progman": true, "workerw": true, "shell_traywnd": true, "shell_secondarytraywnd": true,
	"notifyiconoverflowwindow": true, "toplevelwindowforoverflowxamlisland": true,
	"windows.ui.core.corewindow": true, "xamlexplorerhostislandwindow": true,
	"shell_inputswitchtoplevelwindow": true, "multitaskingviewframe": true,
	"foregroundstaging": true, "tasklistthumbnailwnd": true, "traynotifywnd": true,
	"#32768": true, "sysshadow": true, "tooltips_class32": true,
	"meowpetlayeredoverlayclass": true, "meowpethudoverlayclass": true,
}

func isExcludedPerchWindowClass(className string) bool {
	return excludedPerchWindowClasses[strings.ToLower(strings.TrimSpace(className))]
}

func computeLogicalWindowTopBar(winL, winT, winR, winB, monWorkL, monWorkT, monWorkR, monWorkB int32, dpi float64) ActiveWindowTopBar {
	sc := sanitizeDPIScale(dpi)
	if winR-winL < int32(math.Round(240.0*sc)) || winB-winT < int32(math.Round(120.0*sc)) || monWorkR <= monWorkL || monWorkB <= monWorkT ||
		winT < monWorkT+int32(math.Round(56.0*sc)) || winT > monWorkB-int32(math.Round(100.0*sc)) {
		return ActiveWindowTopBar{}
	}
	clampedL, clampedR := max(int(monWorkL), int(winL)), min(int(monWorkR), int(winR))
	if clampedR <= clampedL {
		return ActiveWindowTopBar{}
	}
	return ActiveWindowTopBar{Valid: true, Left: float64(clampedL) / sc, Right: float64(clampedR) / sc, TopY: float64(winT) / sc}
}

func hitTestPoseOpaqueWithFallback(atlas *SpriteAtlas, pose PetPose, hasBounds bool, bl, bt, br, bb, lx, ly float64) bool {
	if !isFiniteFloat(lx) || !isFiniteFloat(ly) {
		return false
	}
	if atlas != nil && atlas.HasAnyNonEmptyCell() && atlas.IsCellNonEmpty(pose.Row, pose.Col) {
		return atlas.HitTestPoseOpaque(pose, lx, ly)
	}
	if pose.DrawW > 0 && pose.DrawH > 0 {
		return lx >= pose.DrawLeft && lx <= pose.DrawLeft+float64(pose.DrawW) && ly >= pose.DrawTop && ly <= pose.DrawTop+float64(pose.DrawH)
	}
	return hasBounds && lx >= bl && lx <= br && ly >= bt && ly <= bb
}
