package main

import (
	"image"
	"math"
	"strings"
	"sync"
)

const MaxStandbyAtlases = 2

type atlasCacheEntry struct {
	atlas *SpriteAtlas
	seq   uint64
}

type atlasInflight struct {
	done  chan struct{}
	atlas *SpriteAtlas
	valid bool
}

type AtlasCache struct {
	mu       sync.Mutex
	seq      uint64
	entries  map[string]*atlasCacheEntry
	pinned   map[string]bool
	inflight map[string]*atlasInflight
}

func NewAtlasCache() *AtlasCache {
	return &AtlasCache{
		entries:  make(map[string]*atlasCacheEntry),
		pinned:   make(map[string]bool),
		inflight: make(map[string]*atlasInflight),
	}
}

func normalizeAtlasKey(packID, variantID string) string {
	return strings.TrimSpace(packID) + "/" + strings.TrimSpace(variantID)
}

func (c *AtlasCache) nextSeqLocked() uint64 {
	c.seq++
	return c.seq
}

func (c *AtlasCache) Load(packID, variantID string, loader func() *SpriteAtlas) *SpriteAtlas {
	if c == nil {
		if loader != nil {
			return loader()
		}
		return nil
	}
	key := normalizeAtlasKey(packID, variantID)
	c.mu.Lock()
	if ent, ok := c.entries[key]; ok && ent.atlas != nil {
		ent.seq = c.nextSeqLocked()
		atlas := ent.atlas
		c.mu.Unlock()
		return atlas
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-call.done
		return call.atlas
	}
	if loader == nil {
		c.mu.Unlock()
		return nil
	}
	call := &atlasInflight{done: make(chan struct{}), valid: true}
	c.inflight[key] = call
	c.mu.Unlock()

	var loaded *SpriteAtlas
	defer func() {
		c.mu.Lock()
		call.atlas = loaded
		if c.inflight[key] == call {
			delete(c.inflight, key)
		}
		if call.valid && loaded != nil {
			c.entries[key] = &atlasCacheEntry{atlas: loaded, seq: c.nextSeqLocked()}
			c.evictStandbyLocked()
		}
		close(call.done)
		c.mu.Unlock()
	}()
	loaded = loader()
	return loaded
}

func (c *AtlasCache) SetPinned(keys []string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := make(map[string]bool, len(keys))
	for _, raw := range keys {
		if k := strings.TrimSpace(raw); k != "" && k != "/" {
			next[k] = true
		}
	}
	c.pinned = next
	c.evictStandbyLocked()
}

func (c *AtlasCache) evictStandbyLocked() {
	for {
		standby, victimKey := 0, ""
		var victimSeq uint64
		for k, ent := range c.entries {
			if c.pinned[k] {
				continue
			}
			standby++
			if victimKey == "" || ent.seq < victimSeq {
				victimKey, victimSeq = k, ent.seq
			}
		}
		if standby <= MaxStandbyAtlases || victimKey == "" {
			return
		}
		delete(c.entries, victimKey)
	}
}

func (c *AtlasCache) InvalidateKey(packID, variantID string) {
	if c == nil {
		return
	}
	key := normalizeAtlasKey(packID, variantID)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
	if call, ok := c.inflight[key]; ok {
		call.valid = false
		delete(c.inflight, key)
	}
}

func (c *AtlasCache) InvalidatePack(packID string) {
	if c == nil {
		return
	}
	prefix := strings.TrimSpace(packID) + "/"
	if prefix == "/" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if strings.HasPrefix(k, prefix) {
			delete(c.entries, k)
		}
	}
	for k, call := range c.inflight {
		if strings.HasPrefix(k, prefix) {
			call.valid = false
			delete(c.inflight, k)
		}
	}
}

func (c *AtlasCache) InvalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	for k, call := range c.inflight {
		call.valid = false
		delete(c.inflight, k)
	}
}

func (c *AtlasCache) CachedIDs() map[uint64]bool {
	if c == nil {
		return map[uint64]bool{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[uint64]bool, len(c.entries))
	for _, ent := range c.entries {
		if ent != nil && ent.atlas != nil && ent.atlas.AtlasID > 0 {
			out[ent.atlas.AtlasID] = true
		}
	}
	return out
}

func (a *SpriteAtlas) buildHitMaskLocked() {
	if a == nil || len(a.hitMask) > 0 || a.sheet == nil {
		return
	}
	b := a.sheet.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	mask := make([]byte, (w*h+7)/8)
	for y := 0; y < h; y++ {
		rowOff := (b.Min.Y + y) * a.sheet.Stride
		baseBit := y * w
		for x := 0; x < w; x++ {
			if a.sheet.Pix[rowOff+(b.Min.X+x)*4+3] >= 18 {
				bit := baseBit + x
				mask[bit>>3] |= 1 << uint(bit&7)
			}
		}
	}
	a.hitMask, a.hitMaskW, a.hitMaskH = mask, w, h
}

func (a *SpriteAtlas) BuildHitMask() {
	if a != nil {
		a.mu.Lock()
		a.buildHitMaskLocked()
		a.mu.Unlock()
	}
}

func (a *SpriteAtlas) cacheTrayCellLocked() {
	if a == nil || a.trayCell != nil || a.sheet == nil {
		return
	}
	b := a.sheet.Bounds()
	cw, ch := maxInt(1, a.CellW), maxInt(1, a.CellH)
	r0, c0 := a.ResolveNonEmptyCell(0, 0)
	x0, y0 := b.Min.X+c0*cw, b.Min.Y+r0*ch
	x1, y1 := minInt(b.Max.X, x0+cw), minInt(b.Max.Y, y0+ch)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	cell := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	for y := 0; y < y1-y0; y++ {
		sOff := (y0+y-b.Min.Y)*a.sheet.Stride + (x0-b.Min.X)*4
		dOff := y * cell.Stride
		copy(cell.Pix[dOff:dOff+(x1-x0)*4], a.sheet.Pix[sOff:sOff+(x1-x0)*4])
	}
	a.trayCell = cell
}

func (a *SpriteAtlas) TraySourceCell() (*image.NRGBA, image.Rectangle) {
	if a == nil {
		return nil, image.Rectangle{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trayCell != nil {
		return a.trayCell, a.trayCell.Bounds()
	}
	if a.sheet == nil {
		return nil, image.Rectangle{}
	}
	b := a.sheet.Bounds()
	cw, ch := maxInt(1, a.CellW), maxInt(1, a.CellH)
	r0, c0 := a.ResolveNonEmptyCell(0, 0)
	x0, y0 := b.Min.X+c0*cw, b.Min.Y+r0*ch
	return a.sheet, image.Rect(x0, y0, minInt(b.Max.X, x0+cw), minInt(b.Max.Y, y0+ch))
}

func (a *SpriteAtlas) ReleaseSheetAfterGPUUpload() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.buildHitMaskLocked()
	a.cacheTrayCellLocked()
	a.sheet = nil
	a.frameCache = nil
	a.frameOrder = nil
	a.mu.Unlock()
}

func (a *SpriteAtlas) TrimFrameCache(keepMax int) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if keepMax <= 0 {
		clear(a.frameCache)
		a.frameOrder = a.frameOrder[:0]
		return
	}
	if len(a.frameCache) <= keepMax {
		return
	}
	if len(a.frameOrder) > keepMax {
		drop := len(a.frameOrder) - keepMax
		for _, k := range a.frameOrder[:drop] {
			delete(a.frameCache, k)
		}
		copy(a.frameOrder, a.frameOrder[drop:])
		a.frameOrder = a.frameOrder[:keepMax]
	}
	for k := range a.frameCache {
		if len(a.frameCache) <= keepMax {
			break
		}
		delete(a.frameCache, k)
	}
}

func premultiplyNRGBAToRGBA(src *image.NRGBA) ([]byte, int, int) {
	if src == nil {
		return nil, 0, 0
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	dst := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		sRow, dRow := y*src.Stride, y*w*4
		for x := 0; x < w; x++ {
			si, di := sRow+x*4, dRow+x*4
			sa := uint32(src.Pix[si+3])
			if sa == 0 {
				continue
			}
			if sa == 255 {
				dst[di+0], dst[di+1], dst[di+2], dst[di+3] = src.Pix[si+0], src.Pix[si+1], src.Pix[si+2], 255
			} else {
				dst[di+0] = uint8((uint32(src.Pix[si+0])*sa + 127) / 255)
				dst[di+1] = uint8((uint32(src.Pix[si+1])*sa + 127) / 255)
				dst[di+2] = uint8((uint32(src.Pix[si+2])*sa + 127) / 255)
				dst[di+3] = uint8(sa)
			}
		}
	}
	return dst, w, h
}

func (a *SpriteAtlas) GPUPremulSheet() (rgba []byte, imgW, imgH, cols, rows, cellW, cellH int) {
	if a == nil {
		return nil, 0, 0, 0, 0, 0, 0
	}
	a.mu.Lock()
	sheet := a.sheet
	a.mu.Unlock()
	if sheet == nil {
		return nil, 0, 0, 0, 0, 0, 0
	}
	buf, w, h := premultiplyNRGBAToRGBA(sheet)
	return buf, w, h, maxInt(1, a.Cols), maxInt(1, a.Rows), a.CellW, a.CellH
}

func (a *SpriteAtlas) HitTestPoseOpaque(pose PetPose, px, py float64) bool {
	if a == nil || a.Rows <= 0 || a.Cols <= 0 || pose.DrawW <= 0 || pose.DrawH <= 0 || !isFiniteFloat(px) || !isFiniteFloat(py) {
		return false
	}
	a.mu.Lock()
	mask, mw, mh, sheet := a.hitMask, a.hitMaskW, a.hitMaskH, a.sheet
	a.mu.Unlock()
	if len(mask) == 0 && sheet == nil {
		return false
	}
	dw, dh := float64(pose.DrawW), float64(pose.DrawH)
	dx, dy := px-(pose.DrawLeft+dw*0.5), py-(pose.DrawTop+dh*0.5)
	if math.Abs(dx) > dw*0.75 || math.Abs(dy) > dh*0.75 {
		return false
	}
	if math.Abs(pose.TiltDeg) >= 0.1 {
		rad := -pose.TiltDeg * math.Pi / 180.0
		cosR, sinR := math.Cos(rad), math.Sin(rad)
		dx, dy = dx*cosR-dy*sinR, dx*sinR+dy*cosR
	}
	u, v := (dx+dw*0.5)/dw, (dy+dh*0.5)/dh
	if u < 0 || u >= 1.0 || v < 0 || v >= 1.0 {
		return false
	}
	if pose.Mirrored {
		u = 1.0 - u
	}
	row, col := clampInt(pose.Row, 0, a.Rows-1), clampInt(pose.Col, 0, a.Cols-1)
	lx := col*a.CellW + clampInt(int(u*float64(a.CellW)), 0, maxInt(0, a.CellW-1))
	ly := row*a.CellH + clampInt(int(v*float64(a.CellH)), 0, maxInt(0, a.CellH-1))
	if len(mask) > 0 && mw > 0 && mh > 0 {
		if lx < 0 || lx >= mw || ly < 0 || ly >= mh {
			return false
		}
		bit := ly*mw + lx
		byteIdx := bit >> 3
		return byteIdx >= 0 && byteIdx < len(mask) && (mask[byteIdx]&(1<<uint(bit&7))) != 0
	}
	b := sheet.Bounds()
	sx, sy := b.Min.X+lx, b.Min.Y+ly
	if sx < b.Min.X || sx >= b.Max.X || sy < b.Min.Y || sy >= b.Max.Y {
		return false
	}
	return sheet.Pix[(sy-b.Min.Y)*sheet.Stride+(sx-b.Min.X)*4+3] >= 18
}
