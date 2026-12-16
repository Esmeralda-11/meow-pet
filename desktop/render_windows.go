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
	return maxInt(100, int(math.Round(sanitizeDPIScale(dpi)*100.0)))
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
	old, _, _ := procSelectObject.Call(tmp.dc, fs.fontSm)
	u16, _ := syscall.UTF16FromString("Z")
	rc := winRect{Left: 0, Top: 0, Right: int32(box), Bottom: int32(box)}
	procDrawTextW.Call(
		tmp.dc,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rc)),
		dtCenter|dtVCenter|dtSingleLine|dtNoPrefix,
	)
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&rc)
	procSelectObject.Call(tmp.dc, old)
	mask := make([]uint8, box*box)
	for i := 0; i < box*box; i++ {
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
		fs.fontMain = 0
	}
	if fs.fontSm != 0 {
		procDeleteObject.Call(fs.fontSm)
		fs.fontSm = 0
	}
	fs.zMask, fs.zW, fs.zH = nil, 0, 0
}

func blendSurfacePixel(s *dibSurface, x, y int, r, g, b, a uint8) {
	if a == 0 || !s.valid() || x < 0 || y < 0 || x >= s.w || y >= s.h {
		return
	}
	idx := (y*s.w + x) * 4
	pix, sa := s.pixels, uint32(a)
	inv := 255 - sa
	sb := (uint32(b)*sa + 127) / 255
	sg := (uint32(g)*sa + 127) / 255
	sr := (uint32(r)*sa + 127) / 255
	pix[idx+0] = uint8(minUint32(255, sb+(uint32(pix[idx+0])*inv+127)/255))
	pix[idx+1] = uint8(minUint32(255, sg+(uint32(pix[idx+1])*inv+127)/255))
	pix[idx+2] = uint8(minUint32(255, sr+(uint32(pix[idx+2])*inv+127)/255))
	pix[idx+3] = uint8(minUint32(255, sa+(uint32(pix[idx+3])*inv+127)/255))
}

func drawSurfaceCircle(s *dibSurface, cx, cy int, radius float64, r, g, b, a uint8) {
	if !s.valid() {
		return
	}
	x0 := maxInt(0, int(math.Floor(float64(cx)-radius-1)))
	x1 := minInt(s.w-1, int(math.Ceil(float64(cx)+radius+1)))
	y0 := maxInt(0, int(math.Floor(float64(cy)-radius-1)))
	y1 := minInt(s.h-1, int(math.Ceil(float64(cy)+radius+1)))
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
	physW = maxInt(16, int(math.Round(float64(logicalPose.DrawW)*sc)))
	physH = maxInt(16, int(math.Round(float64(logicalPose.DrawH)*sc)))
	drawL, drawT = logicalPose.DrawLeft*sc, logicalPose.DrawTop*sc
	shY, shRY := logicalPose.ShadowY*sc, logicalPose.ShadowRY*sc
	pad := 36.0 * sc
	minX, maxX := drawL-pad, drawL+float64(physW)+pad
	minY := math.Min(drawT-pad, shY-shRY-8.0*sc)
	maxY := math.Max(drawT+float64(physH), shY+shRY) + 16.0*sc
	for _, pt := range particles {
		ppx, ppy := logicalToPhys(pt.X, sc), logicalToPhys(pt.Y, sc)
		pPad := math.Max(18.0, pt.Size+8.0) * sc
		minX, maxX = math.Min(minX, ppx-pPad), math.Max(maxX, ppx+pPad)
		minY, maxY = math.Min(minY, ppy-pPad), math.Max(maxY, ppy+pPad)
	}
	if !isFiniteFloat(minX) || !isFiniteFloat(maxX) || !isFiniteFloat(minY) || !isFiniteFloat(maxY) {
		return 0, 0, 0, 0, 0, 0, 0, 0, false
	}
	vl, vt := float64(vr.Left), float64(vr.Top)
	vrR, vb := float64(vr.Right), float64(vr.Bottom)+28.0*math.Max(1.0, sc)
	minX, minY = math.Max(vl, math.Floor(minX)), math.Max(vt, math.Floor(minY))
	maxX, maxY = math.Min(vrR, math.Ceil(maxX)), math.Min(vb, math.Ceil(maxY))
	if maxX <= minX {
		maxX = minX + minCatCanvasSide
	}
	if maxY <= minY {
		maxY = minY + minCatCanvasSide
	}
	maxW := minInt(maxOverlayCanvasSide, maxInt(minCatCanvasSide, int(vrR-vl)))
	maxH := minInt(maxOverlayCanvasSide, maxInt(minCatCanvasSide, int(vb-vt)))
	quantW := ((int(maxX-minX) + catCanvasQuantize - 1) / catCanvasQuantize) * catCanvasQuantize
	quantH := ((int(maxY-minY) + catCanvasQuantize - 1) / catCanvasQuantize) * catCanvasQuantize
	needW = clampInt(quantW, minCatCanvasSide, maxW)
	needH = clampInt(quantH, minCatCanvasSide, maxH)
	winX, winY = int(minX), int(minY)
	if winX+needW > int(vrR) {
		winX = maxInt(int(vl), int(vrR)-needW)
	}
	if winY+needH > int(vb) {
		winY = maxInt(int(vt), int(vb)-needH)
	}
	return physW, physH, drawL, drawT, winX, winY, needW, needH, true
}

func blitSurfaceNRGBA(dst *dibSurface, src *image.NRGBA, dstX, dstY int) {
	if src == nil || !dst.valid() {
		return
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	for sy := 0; sy < sh; sy++ {
		ty := dstY + sy
		if ty < 0 || ty >= dst.h {
			continue
		}
		dRow := ty * dst.w * 4
		for sx := 0; sx < sw; sx++ {
			tx := dstX + sx
			if tx < 0 || tx >= dst.w {
				continue
			}
			si := src.PixOffset(sb.Min.X+sx, sb.Min.Y+sy)
			if si < 0 || si+3 >= len(src.Pix) {
				continue
			}
			sa := uint32(src.Pix[si+3])
			if sa == 0 {
				continue
			}
			di := dRow + tx*4
			if sa == 255 {
				dst.pixels[di+0], dst.pixels[di+1], dst.pixels[di+2], dst.pixels[di+3] = src.Pix[si+2], src.Pix[si+1], src.Pix[si+0], 255
				continue
			}
			sr := (uint32(src.Pix[si+0])*sa + 127) / 255
			sg := (uint32(src.Pix[si+1])*sa + 127) / 255
			sbC := (uint32(src.Pix[si+2])*sa + 127) / 255
			inv := 255 - sa
			dst.pixels[di+0] = uint8(minUint32(255, sbC+(uint32(dst.pixels[di+0])*inv+127)/255))
			dst.pixels[di+1] = uint8(minUint32(255, sg+(uint32(dst.pixels[di+1])*inv+127)/255))
			dst.pixels[di+2] = uint8(minUint32(255, sr+(uint32(dst.pixels[di+2])*inv+127)/255))
			dst.pixels[di+3] = uint8(minUint32(255, sa+(uint32(dst.pixels[di+3])*inv+127)/255))
		}
	}
}

func drawSurfaceShadow(dst *dibSurface, winX, winY int, pose PetPose) {
	cx, cy, rx, ry := pose.ShadowX-float64(winX), pose.ShadowY-float64(winY), pose.ShadowRX, pose.ShadowRY
	if !dst.valid() || rx < 1.4 || ry < 1.4 || pose.ShadowAlpha <= 0.01 {
		return
	}
	x0, x1 := maxInt(0, int(math.Floor(cx-rx))), minInt(dst.w-1, int(math.Ceil(cx+rx)))
	y0, y1 := maxInt(0, int(math.Floor(cy-ry))), minInt(dst.h-1, int(math.Ceil(cy+ry)))
	for y := y0; y <= y1; y++ {
		dy := (float64(y) + 0.5 - cy) / ry
		for x := x0; x <= x1; x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			if d := math.Hypot(dx, dy); d < 1.0 {
				var falloff float64
				if d <= 0.62 {
					t := d / 0.62
					falloff = 1.0 - 0.22*t*t
				} else {
					h := 1.0 - (d-0.62)/0.38
					falloff = 0.78 * h * h * (3.0 - 2.0*h)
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
	tbW := clampInt(maxInt(460, int(math.Round(460.0*dpi))), 64, maxOverlayCanvasSide)
	tbH := clampInt(maxInt(152, int(math.Round(152.0*dpi))), 48, maxOverlayCanvasSide)
	if !o.textBuf.valid() || o.textBuf.w != tbW || o.textBuf.h != tbH {
		if o.textBuf != nil {
			o.textBuf.destroy()
		}
		o.textBuf = newDIBSurface(tbW, tbH)
		if o.textBuf.valid() {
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
				hkeyCurrentUser,
				uintptr(unsafe.Pointer(subKey)),
				uintptr(unsafe.Pointer(valName)),
				rrfRtRegDword,
				0,
				uintptr(unsafe.Pointer(&lightVal)),
				uintptr(unsafe.Pointer(&cbData)),
			)
			runtime.KeepAlive(subKey)
			runtime.KeepAlive(valName)
			runtime.KeepAlive(&lightVal)
			runtime.KeepAlive(&cbData)
			if ret == 0 {
				o.isDarkTheme = (lightVal == 0)
			}
		}
	}
	if o.isDarkTheme {
		return winGlassPalette{
			isDark:       true,
			fillR:        28,
			fillG:        29,
			fillB:        27,
			fillA:        224,
			borderR:      255,
			borderG:      255,
			borderB:      255,
			borderA:      36,
			textR:        245,
			textG:        246,
			textB:        243,
			shadowOffY:   maxInt(2, int(math.Round(3.0*dpi))),
			shadowSpread: maxInt(4, int(math.Round(5.0*dpi))),
			shadowAlpha:  68,
		}
	}
	return winGlassPalette{
		isDark:       false,
		fillR:        252,
		fillG:        251,
		fillB:        248,
		fillA:        230,
		borderR:      28,
		borderG:      28,
		borderB:      30,
		borderA:      31,
		textR:        28,
		textG:        28,
		textB:        30,
		shadowOffY:   maxInt(2, int(math.Round(2.0*dpi))),
		shadowSpread: maxInt(3, int(math.Round(4.0*dpi))),
		shadowAlpha:  26,
	}
}

func (o *OverlayHost) hudPx(pt float64) int {
	return maxInt(1, int(math.Round(pt*sanitizeDPIScale(o.hudDPI))))
}

func (o *OverlayHost) measureText(font uintptr, text string) int {
	if !o.textBuf.valid() || font == 0 || text == "" {
		return 0
	}
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0
	}
	rc := winRect{Right: int32(o.textBuf.w), Bottom: int32(o.textBuf.h)}
	procDrawTextW.Call(
		o.textBuf.dc,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rc)),
		dtCalcRect|dtSingleLine|dtNoPrefix,
	)
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&rc)
	return int(rc.Right - rc.Left)
}

func (o *OverlayHost) measureMultilineText(font uintptr, text string, maxTextW int) (int, int) {
	if !o.textBuf.valid() || font == 0 || text == "" || maxTextW <= 8 {
		return 0, 0
	}
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0, 0
	}
	rc := winRect{Right: int32(minInt(maxTextW, o.textBuf.w)), Bottom: int32(o.textBuf.h)}
	procDrawTextW.Call(
		o.textBuf.dc,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rc)),
		dtCalcRect|dtWordBreak|dtEditControl|dtNoPrefix,
	)
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&rc)
	return clampInt(int(rc.Right-rc.Left), 8, maxTextW), clampInt(int(rc.Bottom-rc.Top), o.hudPx(18), o.hudPx(88))
}

func (o *OverlayHost) renderTextToSurface(dst *dibSurface, font uintptr, text string, dstX, dstY, maxW, maxH int, r, g, b, a uint8, centered, multiline bool) {
	if !o.textBuf.valid() || !dst.valid() || font == 0 || text == "" || maxW <= 2 || maxH <= 2 || a == 0 {
		return
	}
	bw, bh := minInt(maxW, o.textBuf.w), minInt(maxH, o.textBuf.h)
	clear(o.textBuf.pixels[:bh*o.textBuf.w*4])
	old, _, _ := procSelectObject.Call(o.textBuf.dc, font)
	defer procSelectObject.Call(o.textBuf.dc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	flags := uintptr(dtNoPrefix | dtEndEllipsis)
	if multiline {
		flags |= uintptr(dtWordBreak | dtEditControl)
	} else {
		flags |= uintptr(dtSingleLine | dtVCenter)
	}
	if centered {
		flags |= uintptr(dtCenter)
	} else {
		flags |= uintptr(dtLeft)
	}
	rc := winRect{Left: 0, Top: 0, Right: int32(bw), Bottom: int32(bh)}
	procDrawTextW.Call(
		o.textBuf.dc,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&rc)),
		flags,
	)
	runtime.KeepAlive(u16)
	runtime.KeepAlive(&rc)
	for sy := 0; sy < bh; sy++ {
		ty := dstY + sy
		if ty < 0 || ty >= dst.h {
			continue
		}
		sRow := sy * o.textBuf.w * 4
		for sx := 0; sx < bw; sx++ {
			tx := dstX + sx
			if tx >= 0 && tx < dst.w {
				if cov := max(o.textBuf.pixels[sRow+sx*4+1], o.textBuf.pixels[sRow+sx*4+2]); cov > 0 {
					blendSurfacePixel(dst, tx, ty, r, g, b, uint8((uint32(cov)*uint32(a)+127)/255))
				}
			}
		}
	}
}
