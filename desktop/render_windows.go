//go:build windows

package main

import (
	"image"
	"math"
	"runtime"
	"syscall"
	"unsafe"
)

type winDPIFontSet struct {
	key              int
	dpi              float64
	fontMain, fontSm uintptr
	zMask            []uint8
	zW, zH           int
}

func discreteDPIKey(dpi float64) int {
	return max(100, int(math.Round(sanitizeDPIScale(dpi)*100.0)))
}

func drawTextOnDC(dc, font uintptr, text string, maxW, maxH int, flags uintptr) (winRect, bool) {
	if dc == 0 || font == 0 || text == "" || maxW <= 0 || maxH <= 0 {
		return winRect{}, false
	}
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return winRect{}, false
	}
	old, _, _ := procSelectObject.Call(dc, font)
	rc := winRect{Right: int32(maxW), Bottom: int32(maxH)}
	procDrawTextW.Call(dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), flags)
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&rc)
	procSelectObject.Call(dc, old)
	return rc, true
}

func (fs *winDPIFontSet) ensureZGlyph() ([]uint8, int, int) {
	if fs == nil || fs.fontSm == 0 {
		return nil, 0, 0
	}
	if len(fs.zMask) > 0 && fs.zW > 0 && fs.zH > 0 {
		return fs.zMask, fs.zW, fs.zH
	}
	_, box := particleZBoxMetrics(fs.dpi)
	box = clampInt(box, 12, 96)
	tmp := newDIBSurface(box, box)
	if !tmp.valid() {
		return nil, 0, 0
	}
	defer tmp.destroy()
	procSetBkMode.Call(tmp.dc, 1)
	procSetTextColor.Call(tmp.dc, 0x00FFFFFF)
	drawTextOnDC(tmp.dc, fs.fontSm, "Z", box, box, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
	mask := make([]uint8, box*box)
	for i := range mask {
		mask[i] = max(tmp.pixels[i*4+1], tmp.pixels[i*4+2])
	}
	fs.zMask, fs.zW, fs.zH = mask, box, box
	return fs.zMask, fs.zW, fs.zH
}

func (fs *winDPIFontSet) destroy() {
	if fs == nil {
		return
	}
	if fs.fontMain != 0 {
		procDeleteObject.Call(fs.fontMain)
	}
	if fs.fontSm != 0 {
		procDeleteObject.Call(fs.fontSm)
	}
	fs.fontMain, fs.fontSm, fs.zMask, fs.zW, fs.zH = 0, 0, nil, 0, 0
}

func blendChan(fg, bg, sa, inv uint32) uint8 {
	return uint8(min(255, (fg*sa+127)/255+(bg*inv+127)/255))
}

func blendSurfacePixel(s *dibSurface, x, y int, r, g, b, a uint8) {
	if a == 0 || !s.valid() || x < 0 || y < 0 || x >= s.w || y >= s.h {
		return
	}
	idx := (y*s.w + x) * 4
	pix := s.pixels
	if a == 255 {
		pix[idx+0], pix[idx+1], pix[idx+2], pix[idx+3] = b, g, r, 255
		return
	}
	sa, inv := uint32(a), 255-uint32(a)
	pix[idx+0] = blendChan(uint32(b), uint32(pix[idx+0]), sa, inv)
	pix[idx+1] = blendChan(uint32(g), uint32(pix[idx+1]), sa, inv)
	pix[idx+2] = blendChan(uint32(r), uint32(pix[idx+2]), sa, inv)
	pix[idx+3] = uint8(min(255, sa+(uint32(pix[idx+3])*inv+127)/255))
}

func drawSurfaceCircle(s *dibSurface, cx, cy int, radius float64, r, g, b, a uint8) {
	if !s.valid() {
		return
	}
	x0, x1 := max(0, int(math.Floor(float64(cx)-radius-1))), min(s.w-1, int(math.Ceil(float64(cx)+radius+1)))
	y0, y1 := max(0, int(math.Floor(float64(cy)-radius-1))), min(s.h-1, int(math.Ceil(float64(cy)+radius+1)))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if cov := clampFloat(radius+0.5-math.Hypot(float64(x-cx), float64(y-cy)), 0, 1); cov > 0 {
				blendSurfacePixel(s, x, y, r, g, b, uint8(math.Round(cov*float64(a))))
			}
		}
	}
}

func computeWinCatCanvasRect(
	logicalPose PetPose,
	particles []PetParticle,
	dpi float64,
	vr winRect,
) (physW, physH int, drawL, drawT float64, winX, winY, needW, needH int, ok bool) {
	sc := sanitizeDPIScale(dpi)
	physW, physH = max(16, int(math.Round(float64(logicalPose.DrawW)*sc))), max(16, int(math.Round(float64(logicalPose.DrawH)*sc)))
	drawL, drawT = logicalPose.DrawLeft*sc, logicalPose.DrawTop*sc
	shY, shRY, pad := logicalPose.ShadowY*sc, logicalPose.ShadowRY*sc, 36.0*sc
	minX, maxX := drawL-pad, drawL+float64(physW)+pad
	minY, maxY := math.Min(drawT-pad, shY-shRY-8.0*sc), math.Max(drawT+float64(physH), shY+shRY)+16.0*sc
	for _, pt := range particles {
		ppx, ppy, pPad := logicalToPhys(pt.X, sc), logicalToPhys(pt.Y, sc), math.Max(18.0, pt.Size+8.0)*sc
		minX, maxX = math.Min(minX, ppx-pPad), math.Max(maxX, ppx+pPad)
		minY, maxY = math.Min(minY, ppy-pPad), math.Max(maxY, ppy+pPad)
	}
	if !isFiniteFloat(minX) || !isFiniteFloat(maxX) || !isFiniteFloat(minY) || !isFiniteFloat(maxY) {
		return 0, 0, 0, 0, 0, 0, 0, 0, false
	}
	vl, vt, vrR, vb := float64(vr.Left), float64(vr.Top), float64(vr.Right), float64(vr.Bottom)+28.0*math.Max(1.0, sc)
	minX, minY = math.Max(vl, math.Floor(minX)), math.Max(vt, math.Floor(minY))
	maxX, maxY = math.Max(minX+minCatCanvasSide, math.Min(vrR, math.Ceil(maxX))), math.Max(minY+minCatCanvasSide, math.Min(vb, math.Ceil(maxY)))
	maxW, maxH := min(maxOverlayCanvasSide, max(minCatCanvasSide, int(vrR-vl))), min(maxOverlayCanvasSide, max(minCatCanvasSide, int(vb-vt)))
	needW = clampInt(((int(maxX-minX)+catCanvasQuantize-1)/catCanvasQuantize)*catCanvasQuantize, minCatCanvasSide, maxW)
	needH = clampInt(((int(maxY-minY)+catCanvasQuantize-1)/catCanvasQuantize)*catCanvasQuantize, minCatCanvasSide, maxH)
	winX, winY = min(int(minX), max(int(vl), int(vrR)-needW)), min(int(minY), max(int(vt), int(vb)-needH))
	return physW, physH, drawL, drawT, winX, winY, needW, needH, true
}

func blitSurfaceNRGBA(dst *dibSurface, src *image.NRGBA, dstX, dstY int) {
	if src == nil || !dst.valid() {
		return
	}
	sb := src.Bounds()
	for sy := 0; sy < sb.Dy(); sy++ {
		if ty := dstY + sy; ty >= 0 && ty < dst.h {
			for sx := 0; sx < sb.Dx(); sx++ {
				if tx := dstX + sx; tx >= 0 && tx < dst.w {
					if si := src.PixOffset(sb.Min.X+sx, sb.Min.Y+sy); si >= 0 && si+3 < len(src.Pix) && src.Pix[si+3] > 0 {
						blendSurfacePixel(dst, tx, ty, src.Pix[si+0], src.Pix[si+1], src.Pix[si+2], src.Pix[si+3])
					}
				}
			}
		}
	}
}

func drawSurfaceShadow(dst *dibSurface, winX, winY int, pose PetPose) {
	cx, cy, rx, ry := pose.ShadowX-float64(winX), pose.ShadowY-float64(winY), pose.ShadowRX, pose.ShadowRY
	if !dst.valid() || rx < 1.4 || ry < 1.4 || pose.ShadowAlpha <= 0.01 {
		return
	}
	x0, x1 := max(0, int(math.Floor(cx-rx))), min(dst.w-1, int(math.Ceil(cx+rx)))
	y0, y1 := max(0, int(math.Floor(cy-ry))), min(dst.h-1, int(math.Ceil(cy+ry)))
	for y := y0; y <= y1; y++ {
		dy := (float64(y) + 0.5 - cy) / ry
		for x := x0; x <= x1; x++ {
			if d := math.Hypot((float64(x)+0.5-cx)/rx, dy); d < 1.0 {
				t, h := d/0.62, 1.0-(d-0.62)/0.38
				falloff := 0.78 * h * h * (3.0 - 2.0*h)
				if d <= 0.62 {
					falloff = 1.0 - 0.22*t*t
				}
				blendSurfacePixel(dst, x, y, 10, 12, 18, uint8(math.Round(falloff*pose.ShadowAlpha*255.0)))
			}
		}
	}
}

func drawSurfaceParticles(dst *dibSurface, winX, winY int, particles []PetParticle, dpi float64, fs *winDPIFontSet) {
	zHalf, _ := particleZBoxMetrics(dpi)
	for _, p := range particles {
		alpha := uint8(math.Round(clampFloat(1.0-(p.Age/math.Max(0.01, p.Life)), 0, 1) * 235.0))
		px, py := logicalToPhysInt(p.X, dpi)-winX, logicalToPhysInt(p.Y, dpi)-winY
		physSize := p.Size * sanitizeDPIScale(dpi)
		switch p.Kind {
		case ParticleHeart:
			rad := physSize * 0.34
			drawSurfaceCircle(dst, px-int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			drawSurfaceCircle(dst, px+int(rad*0.7), py-int(rad*0.3), rad, p.R, p.G, p.B, alpha)
			drawSurfaceCircle(dst, px, py+int(rad*0.5), rad*0.9, p.R, p.G, p.B, alpha)
		case ParticleZ:
			if mask, zw, zh := fs.ensureZGlyph(); len(mask) > 0 {
				ox, oy := px-zHalf, py-zHalf
				for sy := 0; sy < zh; sy++ {
					for sx := 0; sx < zw; sx++ {
						if cov := mask[sy*zw+sx]; cov > 0 {
							blendSurfacePixel(dst, ox+sx, oy+sy, p.R, p.G, p.B, uint8((uint32(cov)*uint32(alpha)+127)/255))
						}
					}
				}
			}
		default:
			drawSurfaceCircle(dst, px, py, physSize*0.45, p.R, p.G, p.B, alpha)
		}
	}
}

func (o *OverlayHost) syncHUDTextResources(dpi float64, needBuf bool) *winDPIFontSet {
	dpi = sanitizeDPIScale(dpi)
	o.hudDPI = dpi
	var fs *winDPIFontSet
	if o.pool != nil {
		fs = o.pool.fontForDPI(dpi)
	}
	if !needBuf {
		if o.textBuf != nil {
			o.textBuf.destroy()
			o.textBuf = nil
		}
		return fs
	}
	tbW := clampInt(max(460, int(math.Round(460.0*dpi))), 64, maxOverlayCanvasSide)
	tbH := clampInt(max(152, int(math.Round(152.0*dpi))), 48, maxOverlayCanvasSide)
	if !o.textBuf.valid() || o.textBuf.w != tbW || o.textBuf.h != tbH {
		if o.textBuf != nil {
			o.textBuf.destroy()
		}
		if o.textBuf = newDIBSurface(tbW, tbH); o.textBuf.valid() {
			procSetBkMode.Call(o.textBuf.dc, 1)
			procSetTextColor.Call(o.textBuf.dc, 0x00FFFFFF)
		}
	}
	return fs
}

func (o *OverlayHost) currentGlassPalette(nowSec, dpi float64) winGlassPalette {
	dpi = sanitizeDPIScale(dpi)
	if o.themeCheckedAt == 0 || nowSec-o.themeCheckedAt >= 2.0 {
		o.themeCheckedAt = nowSec
		if procRegGetValueW.Find() == nil {
			subKey, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
			valName, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
			var lightVal, cbData uint32 = 1, 4
			ret, _, _ := procRegGetValueW.Call(
				hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), uintptr(unsafe.Pointer(valName)),
				rrfRtRegDword, 0, uintptr(unsafe.Pointer(&lightVal)), uintptr(unsafe.Pointer(&cbData)),
			)
			runtime.KeepAlive(subKey)
			runtime.KeepAlive(valName)
			runtime.KeepAlive(&lightVal)
			runtime.KeepAlive(&cbData)
			if ret == 0 {
				o.isDarkTheme = lightVal == 0
			}
		}
	}
	if o.isDarkTheme {
		return winGlassPalette{
			isDark: true, fillR: 28, fillG: 29, fillB: 27, fillA: 224,
			borderR: 255, borderG: 255, borderB: 255, borderA: 36, textR: 245, textG: 246, textB: 243,
			shadowOffY: max(2, int(math.Round(3.0*dpi))), shadowSpread: max(4, int(math.Round(5.0*dpi))), shadowAlpha: 68,
		}
	}
	return winGlassPalette{
		isDark: false, fillR: 252, fillG: 251, fillB: 248, fillA: 230,
		borderR: 28, borderG: 28, borderB: 30, borderA: 31, textR: 28, textG: 28, textB: 30,
		shadowOffY: max(2, int(math.Round(2.0*dpi))), shadowSpread: max(3, int(math.Round(4.0*dpi))), shadowAlpha: 26,
	}
}

func (o *OverlayHost) hudPx(pt float64) int {
	return max(1, int(math.Round(pt*sanitizeDPIScale(o.hudDPI))))
}

func (o *OverlayHost) measureText(font uintptr, text string) int {
	if !o.textBuf.valid() {
		return 0
	}
	rc, ok := drawTextOnDC(o.textBuf.dc, font, text, o.textBuf.w, o.textBuf.h, dtCalcRect|dtSingleLine|dtNoPrefix)
	if !ok {
		return 0
	}
	return int(rc.Right - rc.Left)
}

func (o *OverlayHost) measureMultilineText(font uintptr, text string, maxTextW int) (int, int) {
	if !o.textBuf.valid() || maxTextW <= 8 {
		return 0, 0
	}
	rc, ok := drawTextOnDC(o.textBuf.dc, font, text, min(maxTextW, o.textBuf.w), o.textBuf.h, dtCalcRect|dtWordBreak|dtEditControl|dtNoPrefix)
	if !ok {
		return 0, 0
	}
	return clampInt(int(rc.Right-rc.Left), 8, maxTextW), clampInt(int(rc.Bottom-rc.Top), o.hudPx(18), o.hudPx(88))
}

func (o *OverlayHost) renderTextToSurface(dst *dibSurface, font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b, a uint8, centered, multiline bool) {
	if !o.textBuf.valid() || !dst.valid() || maxW <= 2 || maxH <= 2 || a == 0 {
		return
	}
	bw, bh := min(maxW, o.textBuf.w), min(maxH, o.textBuf.h)
	clear(o.textBuf.pixels[:bh*o.textBuf.w*4])
	flags := uintptr(dtNoPrefix | dtEndEllipsis)
	if multiline {
		flags |= dtWordBreak | dtEditControl
	} else {
		flags |= dtSingleLine | dtVCenter
	}
	if centered {
		flags |= dtCenter
	}
	if _, ok := drawTextOnDC(o.textBuf.dc, font, text, bw, bh, flags); !ok {
		return
	}
	for sy := 0; sy < bh; sy++ {
		if ty := dstY + sy; ty >= 0 && ty < dst.h {
			sRow := sy * o.textBuf.w * 4
			for sx := 0; sx < bw; sx++ {
				if tx := dstX + sx; tx >= 0 && tx < dst.w {
					if cov := max(o.textBuf.pixels[sRow+sx*4+1], o.textBuf.pixels[sRow+sx*4+2]); cov > 0 {
						blendSurfacePixel(dst, tx, ty, r, g, b, uint8((uint32(cov)*uint32(a)+127)/255))
					}
				}
			}
		}
	}
}
