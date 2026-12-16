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
		entries: make(map[string]*atlasCacheEntry), pinned: make(map[string]bool), inflight: make(map[string]*atlasInflight),
	}
}

func (c *AtlasCache) dropKeyLocked(key string) {
	delete(c.entries, key)
	if call, ok := c.inflight[key]; ok {
		call.valid = false
		delete(c.inflight, key)
	}
}

func (c *AtlasCache) Load(packID, variantID string, loader func() *SpriteAtlas) *SpriteAtlas {
	if c == nil {
		if loader != nil {
			return loader()
		}
		return nil
	}
	key := CatKey(packID, variantID)
	c.mu.Lock()
	if ent, ok := c.entries[key]; ok && ent.atlas != nil {
		c.seq++
		ent.seq = c.seq
		a := ent.atlas
		c.mu.Unlock()
		return a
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
			c.seq++
			c.entries[key] = &atlasCacheEntry{atlas: loaded, seq: c.seq}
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
	next := make(map[string]bool, len(keys))
	for _, raw := range keys {
		if k := trimStr(raw); k != "" && k != "/" {
			next[k] = true
		}
	}
	c.pinned = next
	c.evictStandbyLocked()
	c.mu.Unlock()
}

func (c *AtlasCache) evictStandbyLocked() {
	for {
		standby, victim, minSeq := 0, "", uint64(0)
		for k, ent := range c.entries {
			if !c.pinned[k] {
				standby++
				if victim == "" || ent.seq < minSeq {
					victim, minSeq = k, ent.seq
				}
			}
		}
		if standby <= MaxStandbyAtlases || victim == "" {
			return
		}
		delete(c.entries, victim)
	}
}

func (c *AtlasCache) InvalidateKey(packID, variantID string) {
	if c != nil {
		c.mu.Lock()
		c.dropKeyLocked(CatKey(packID, variantID))
		c.mu.Unlock()
	}
}

func (c *AtlasCache) InvalidatePack(packID string) {
	pfx := trimStr(packID) + "/"
	if c == nil || pfx == "/" {
		return
	}
	c.mu.Lock()
	for k := range c.entries {
		if strings.HasPrefix(k, pfx) {
			c.dropKeyLocked(k)
		}
	}
	for k := range c.inflight {
		if strings.HasPrefix(k, pfx) {
			c.dropKeyLocked(k)
		}
	}
	c.mu.Unlock()
}

func (c *AtlasCache) CachedIDs() map[uint64]bool {
	out := make(map[uint64]bool)
	if c != nil {
		c.mu.Lock()
		for _, ent := range c.entries {
			if ent != nil && ent.atlas != nil && ent.atlas.AtlasID > 0 {
				out[ent.atlas.AtlasID] = true
			}
		}
		c.mu.Unlock()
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
		off, base := (b.Min.Y+y)*a.sheet.Stride, y*w
		for x := 0; x < w; x++ {
			if a.sheet.Pix[off+(b.Min.X+x)*4+3] >= 18 {
				bit := base + x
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

func (a *SpriteAtlas) trayCellRectLocked() image.Rectangle {
	if a == nil || a.sheet == nil {
		return image.Rectangle{}
	}
	b, cw, ch := a.sheet.Bounds(), max(1, a.CellW), max(1, a.CellH)
	r0, c0, _ := a.ResolvePhysicalCell(0, 0)
	x0, y0 := b.Min.X+c0*cw, b.Min.Y+r0*ch
	return image.Rect(x0, y0, min(b.Max.X, x0+cw), min(b.Max.Y, y0+ch))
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
	return a.sheet, a.trayCellRectLocked()
}

func (a *SpriteAtlas) ReleaseSheetAfterGPUUpload() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.buildHitMaskLocked()
	if a.trayCell == nil && a.sheet != nil {
		if rc := a.trayCellRectLocked(); !rc.Empty() {
			b, cell := a.sheet.Bounds(), image.NewNRGBA(image.Rect(0, 0, rc.Dx(), rc.Dy()))
			for y := 0; y < rc.Dy(); y++ {
				sOff, dOff := (rc.Min.Y+y-b.Min.Y)*a.sheet.Stride+(rc.Min.X-b.Min.X)*4, y*cell.Stride
				copy(cell.Pix[dOff:dOff+rc.Dx()*4], a.sheet.Pix[sOff:sOff+rc.Dx()*4])
			}
			a.trayCell = cell
		}
	}
	a.sheet, a.frameCache, a.frameOrder = nil, nil, nil
	a.mu.Unlock()
}

func (a *SpriteAtlas) TrimFrameCache(keepMax int) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if keepMax <= 0 {
		clear(a.frameCache)
		a.frameOrder = a.frameOrder[:0]
	} else {
		if drop := len(a.frameOrder) - keepMax; drop > 0 {
			for _, k := range a.frameOrder[:drop] {
				delete(a.frameCache, k)
			}
			a.frameOrder = append(a.frameOrder[:0], a.frameOrder[drop:]...)
		}
		for k := range a.frameCache {
			if len(a.frameCache) <= keepMax {
				break
			}
			delete(a.frameCache, k)
		}
	}
	a.mu.Unlock()
}

func (a *SpriteAtlas) GPUPremulSheet() (rgba []byte, imgW, imgH, cols, rows, cellW, cellH int) {
	if a == nil {
		return nil, 0, 0, 0, 0, 0, 0
	}
	a.mu.Lock()
	src := a.sheet
	a.mu.Unlock()
	if src == nil || src.Bounds().Dx() <= 0 || src.Bounds().Dy() <= 0 {
		return nil, 0, 0, 0, 0, 0, 0
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		sRow, dRow := y*src.Stride, y*w*4
		for x := 0; x < w; x++ {
			si, di := sRow+x*4, dRow+x*4
			if sa := uint32(src.Pix[si+3]); sa == 255 {
				copy(dst[di:di+4], src.Pix[si:si+4])
			} else if sa > 0 {
				dst[di], dst[di+1] = uint8((uint32(src.Pix[si])*sa+127)/255), uint8((uint32(src.Pix[si+1])*sa+127)/255)
				dst[di+2], dst[di+3] = uint8((uint32(src.Pix[si+2])*sa+127)/255), uint8(sa)
			}
		}
	}
	return dst, w, h, max(1, a.PhysCols), max(1, a.PhysRows), a.CellW, a.CellH
}

func (a *SpriteAtlas) HitTestPoseOpaque(pose PetPose, px, py float64) bool {
	if a == nil || a.PhysRows <= 0 || a.PhysCols <= 0 || pose.DrawW <= 0 || pose.DrawH <= 0 || !isFiniteFloat(px) || !isFiniteFloat(py) {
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
	pRow, pCol, mir := pose.GPURow, pose.GPUCol, pose.Mirrored
	if pRow == 0 && pCol == 0 && (pose.Row != 0 || pose.Col != 0) {
		if rRow, rCol, rFlip := a.ResolvePhysicalCell(pose.Row, pose.Col); rRow != 0 || rCol != 0 {
			pRow, pCol, mir = rRow, rCol, mir != rFlip
		}
	}
	if mir {
		u = 1.0 - u
	}
	lx := clampInt(pCol, 0, a.PhysCols-1)*a.CellW + clampInt(int(u*float64(a.CellW)), 0, max(0, a.CellW-1))
	ly := clampInt(pRow, 0, a.PhysRows-1)*a.CellH + clampInt(int(v*float64(a.CellH)), 0, max(0, a.CellH-1))
	if len(mask) > 0 && mw > 0 && mh > 0 {
		bit := ly*mw + lx
		return lx >= 0 && lx < mw && ly >= 0 && ly < mh && (bit>>3) < len(mask) && (mask[bit>>3]&(1<<uint(bit&7))) != 0
	}
	b := sheet.Bounds()
	sx, sy := b.Min.X+lx, b.Min.Y+ly
	return sx >= b.Min.X && sx < b.Max.X && sy >= b.Min.Y && sy < b.Max.Y &&
		sheet.Pix[(sy-b.Min.Y)*sheet.Stride+(sx-b.Min.X)*4+3] >= 18
}
