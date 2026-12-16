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
	r := o / n
	for _, p := range []*float64{
		&body.WorkLeft, &body.WorkTop, &body.WorkRight, &body.WorkBottom, &body.X, &body.Y,
		&body.HoldX, &body.HoldY, &body.HoldTargetX, &body.HoldTargetY, &body.PressX, &body.PressY,
		&body.DestinationX, &body.LastHoverX, &body.LastHoverY,
		&body.ActiveTopBar.Left, &body.ActiveTopBar.Right, &body.ActiveTopBar.TopY,
	} {
		*p *= r
	}
	body.FloorY = body.WorkBottom - 2.0
	if body.HasInitHeadY {
		body.SmoothedHeadY *= r
	}
	if isFiniteFloat(body.CursorX) && isFiniteFloat(body.CursorY) {
		body.CursorX, body.CursorY = body.CursorX*r, body.CursorY*r
	}
	for i := range body.Particles {
		body.Particles[i].X, body.Particles[i].Y = body.Particles[i].X*r, body.Particles[i].Y*r
	}
	body.MarkDirty()
}

func scalePoseToPhysical(p PetPose, dpi float64, atlas *SpriteAtlas) PetPose {
	sc := sanitizeDPIScale(dpi)
	pw, ph := max(16, int(math.Round(float64(p.DrawW)*sc))), max(16, int(math.Round(float64(p.DrawH)*sc)))
	p.DrawLeft, p.DrawTop, p.DrawW, p.DrawH = p.DrawLeft*sc, p.DrawTop*sc, pw, ph
	p.HeadX, p.HeadTopY = p.HeadX*sc, p.HeadTopY*sc
	p.ShadowX, p.ShadowY, p.ShadowRX, p.ShadowRY = p.ShadowX*sc, p.ShadowY*sc, p.ShadowRX*sc, p.ShadowRY*sc
	if atlas != nil {
		p.Frame = atlas.ScaledPhysicalFrame(p.GPURow, p.GPUCol, p.Mirrored, pw, ph, p.TiltDeg)
	}
	return p
}

func particleZBoxMetrics(dpi float64) (half, box int) {
	half = max(1, int(math.Round(12.0*sanitizeDPIScale(dpi))))
	return half, half * 2
}

func clampTraySingleClickDelayMs(ms uint32) uint32 {
	if ms == 0 {
		return 250
	}
	return uint32(clampInt(int(ms), 180, 320))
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

func isExcludedPerchWindowClass(cls string) bool {
	return excludedPerchWindowClasses[strings.ToLower(trimStr(cls))]
}

func computeLogicalWindowTopBar(winL, winT, winR, winB, monL, monT, monR, monB int32, dpi float64) ActiveWindowTopBar {
	sc := sanitizeDPIScale(dpi)
	if winR-winL < int32(math.Round(240.0*sc)) || winB-winT < int32(math.Round(120.0*sc)) || monR <= monL || monB <= monT ||
		winT < monT+int32(math.Round(56.0*sc)) || winT > monB-int32(math.Round(100.0*sc)) {
		return ActiveWindowTopBar{}
	}
	if l, r := max(int(monL), int(winL)), min(int(monR), int(winR)); r > l {
		return ActiveWindowTopBar{Valid: true, Left: float64(l) / sc, Right: float64(r) / sc, TopY: float64(winT) / sc}
	}
	return ActiveWindowTopBar{}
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
