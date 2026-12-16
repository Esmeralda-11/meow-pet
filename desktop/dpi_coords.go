package main

import (
	"math"
	"strings"
)

func sanitizeDPIScale(dpi float64) float64 {
	if math.IsNaN(dpi) || math.IsInf(dpi, 0) || dpi <= 0 {
		return 1.0
	}
	return clampFloat(dpi, 1.0, 3.0)
}

func parseWMDpiChangedScale(wParam uintptr) (float64, bool) {
	raw := uint32(wParam & 0xFFFF)
	if raw < 72 || raw > 480 {
		return 1.0, false
	}
	return sanitizeDPIScale(float64(raw) / 96.0), true
}

func physToLogical(px, dpi float64) float64 {
	return px / sanitizeDPIScale(dpi)
}

func logicalToPhys(pt, dpi float64) float64 {
	return pt * sanitizeDPIScale(dpi)
}

func logicalToPhysInt(pt, dpi float64) int {
	return int(math.Round(pt * sanitizeDPIScale(dpi)))
}

func physRectToLogical(left, top, right, bottom int32, dpi float64) (l, t, r, b float64) {
	sc := sanitizeDPIScale(dpi)
	return float64(left) / sc, float64(top) / sc, float64(right) / sc, float64(bottom) / sc
}

func rescaleActorForDPIChange(body *CatActor, oldDPI, newDPI float64) {
	if body == nil {
		return
	}
	o := sanitizeDPIScale(oldDPI)
	n := sanitizeDPIScale(newDPI)
	if math.Abs(n-o) <= 1e-4 {
		return
	}
	ratio := o / n
	body.WorkLeft *= ratio
	body.WorkTop *= ratio
	body.WorkRight *= ratio
	body.WorkBottom *= ratio
	body.FloorY = body.WorkBottom - 2.0
	body.X *= ratio
	body.Y *= ratio
	body.HoldX *= ratio
	body.HoldY *= ratio
	body.HoldTargetX *= ratio
	body.HoldTargetY *= ratio
	body.PressX *= ratio
	body.PressY *= ratio
	body.DestinationX *= ratio
	if body.HasInitHeadY {
		body.SmoothedHeadY *= ratio
	}
	if isFiniteFloat(body.CursorX) && isFiniteFloat(body.CursorY) {
		body.CursorX *= ratio
		body.CursorY *= ratio
	}
	if body.HasLastHover {
		body.LastHoverX *= ratio
		body.LastHoverY *= ratio
	}
	if body.ActiveTopBar.Valid {
		body.ActiveTopBar.Left *= ratio
		body.ActiveTopBar.Right *= ratio
		body.ActiveTopBar.TopY *= ratio
	}
	for i := range body.Particles {
		body.Particles[i].X *= ratio
		body.Particles[i].Y *= ratio
	}
	body.MarkDirty()
}

func scalePoseToPhysical(logicalPose PetPose, dpi float64, atlas *SpriteAtlas) PetPose {
	sc := sanitizeDPIScale(dpi)
	physW := maxInt(16, int(math.Round(float64(logicalPose.DrawW)*sc)))
	physH := maxInt(16, int(math.Round(float64(logicalPose.DrawH)*sc)))
	out := logicalPose
	out.DrawLeft = logicalPose.DrawLeft * sc
	out.DrawTop = logicalPose.DrawTop * sc
	out.DrawW = physW
	out.DrawH = physH
	out.HeadX = logicalPose.HeadX * sc
	out.HeadTopY = logicalPose.HeadTopY * sc
	out.ShadowX = logicalPose.ShadowX * sc
	out.ShadowY = logicalPose.ShadowY * sc
	out.ShadowRX = logicalPose.ShadowRX * sc
	out.ShadowRY = logicalPose.ShadowRY * sc
	if atlas != nil {
		out.Frame = atlas.ScaledFrame(logicalPose.Row, logicalPose.Col, logicalPose.Mirrored, physW, physH, logicalPose.TiltDeg)
	}
	return out
}

func particleZBoxMetrics(dpi float64) (half, box int) {
	half = maxInt(1, int(math.Round(12.0*sanitizeDPIScale(dpi))))
	return half, half * 2
}

func clampTraySingleClickDelayMs(sysDoubleClickMs uint32) uint32 {
	if sysDoubleClickMs == 0 {
		return 250
	}
	if sysDoubleClickMs < 180 {
		return 180
	}
	if sysDoubleClickMs > 320 {
		return 320
	}
	return sysDoubleClickMs
}

func unpackSignedLParamPoint(lParam uintptr) (x, y int32) {
	x = int32(int16(uint16(lParam & 0xFFFF)))
	y = int32(int16(uint16((lParam >> 16) & 0xFFFF)))
	return x, y
}

var excludedPerchWindowClasses = map[string]bool{
	"progman":                             true,
	"workerw":                             true,
	"shell_traywnd":                       true,
	"shell_secondarytraywnd":              true,
	"notifyiconoverflowwindow":            true,
	"toplevelwindowforoverflowxamlisland": true,
	"windows.ui.core.corewindow":          true,
	"xamlexplorerhostislandwindow":        true,
	"shell_inputswitchtoplevelwindow":     true,
	"multitaskingviewframe":               true,
	"foregroundstaging":                   true,
	"tasklistthumbnailwnd":                true,
	"traynotifywnd":                       true,
	"#32768":                              true,
	"sysshadow":                           true,
	"tooltips_class32":                    true,
	"meowpetlayeredoverlayclass":          true,
	"meowpethudoverlayclass":              true,
}

func isExcludedPerchWindowClass(className string) bool {
	norm := strings.ToLower(strings.TrimSpace(className))
	if norm == "" {
		return false
	}
	return excludedPerchWindowClasses[norm]
}

func computeLogicalWindowTopBar(winL, winT, winR, winB, monWorkL, monWorkT, monWorkR, monWorkB int32, dpi float64) ActiveWindowTopBar {
	sc := sanitizeDPIScale(dpi)
	minW := int32(math.Round(240.0 * sc))
	minH := int32(math.Round(120.0 * sc))
	if winR-winL < minW || winB-winT < minH {
		return ActiveWindowTopBar{}
	}
	if monWorkR <= monWorkL || monWorkB <= monWorkT {
		return ActiveWindowTopBar{}
	}
	topPad := int32(math.Round(56.0 * sc))
	botPad := int32(math.Round(100.0 * sc))
	if winT < monWorkT+topPad || winT > monWorkB-botPad {
		return ActiveWindowTopBar{}
	}
	clampedL := maxInt(int(monWorkL), int(winL))
	clampedR := minInt(int(monWorkR), int(winR))
	if clampedR <= clampedL {
		return ActiveWindowTopBar{}
	}
	return ActiveWindowTopBar{
		Valid: true,
		Left:  float64(clampedL) / sc,
		Right: float64(clampedR) / sc,
		TopY:  float64(winT) / sc,
	}
}

func hitTestPoseOpaqueWithFallback(atlas *SpriteAtlas, pose PetPose, hasBounds bool, bl, bt, br, bb, lx, ly float64) bool {
	if !isFiniteFloat(lx) || !isFiniteFloat(ly) {
		return false
	}
	if atlas != nil && atlas.HasAnyNonEmptyCell() && atlas.IsCellNonEmpty(pose.Row, pose.Col) {
		return atlas.HitTestPoseOpaque(pose, lx, ly)
	}
	if pose.DrawW > 0 && pose.DrawH > 0 {
		r := pose.DrawLeft + float64(pose.DrawW)
		b := pose.DrawTop + float64(pose.DrawH)
		if lx >= pose.DrawLeft && lx <= r && ly >= pose.DrawTop && ly <= b {
			return true
		}
	}
	if hasBounds {
		return lx >= bl && lx <= br && ly >= bt && ly <= bb
	}
	return false
}
