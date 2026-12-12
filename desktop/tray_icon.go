package main

import (
	"image"
	"math"

	xdraw "golang.org/x/image/draw"
)

func renderTrayCatNRGBASized(atlas *SpriteAtlas, traySize int) *image.NRGBA {
	if traySize <= 0 {
		traySize = 44
	}
	traySize = clampInt(traySize, 16, 128)
	pad := maxInt(1, int(math.Round(float64(traySize)*4.0/44.0)))
	inner := maxInt(1, traySize-pad*2)

	var src *image.NRGBA
	var cellRect image.Rectangle
	if atlas != nil && atlas.sheet != nil {
		src = atlas.sheet
		b := src.Bounds()
		cw, ch := maxInt(1, atlas.CellW), maxInt(1, atlas.CellH)
		r0, c0 := atlas.ResolveNonEmptyCell(0, 0)
		x0 := b.Min.X + c0*cw
		y0 := b.Min.Y + r0*ch
		cellRect = image.Rect(x0, y0, minInt(b.Max.X, x0+cw), minInt(b.Max.Y, y0+ch))
	}
	if src == nil || cellRect.Empty() {
		src = makeFallbackCatImage()
		cellRect = src.Bounds()
	}

	cropRect, ok := findOpaqueBoundsInRect(src, cellRect, 12)
	if !ok || cropRect.Empty() {
		cropRect = cellRect
	}

	dst := image.NewNRGBA(image.Rect(0, 0, traySize, traySize))
	sc := math.Min(float64(inner)/float64(maxInt(1, cropRect.Dx())), float64(inner)/float64(maxInt(1, cropRect.Dy())))
	dw := clampInt(int(math.Round(float64(cropRect.Dx())*sc)), 1, inner)
	dh := clampInt(int(math.Round(float64(cropRect.Dy())*sc)), 1, inner)
	ox := (traySize - dw) / 2
	oy := (traySize - dh) / 2
	xdraw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), src, cropRect, xdraw.Over, nil)
	return dst
}

func renderTrayCatRGBASized(atlas *SpriteAtlas, traySize int) ([]byte, int, int) {
	dst := renderTrayCatNRGBASized(atlas, traySize)
	b := dst.Bounds()
	return dst.Pix, b.Dx(), b.Dy()
}

func renderTrayCatRGBA(atlas *SpriteAtlas) ([]byte, int, int) {
	return renderTrayCatRGBASized(atlas, 44)
}
