//go:build darwin

package main

/*
#include <CoreGraphics/CoreGraphics.h>
#include "darwin_internal.h"
*/
import "C"

import (
	"fmt"
	"maps"
	"math"
	"time"
	"unsafe"
)

func (o *OverlayHost) startBackgroundTopBarPoller() {
	o.pollOnce.Do(func() { go o.pollActiveWindowLoop() })
}

func (o *OverlayHost) pollActiveWindowLoop() {
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	var raw [C.MEOW_MAX_SCREENS]C.MeowTopBarDesc
	for {
		select {
		case <-o.stopCh:
			return
		case <-tk.C:
			if o.hiddenAtomic.Load() || !o.perchAtomic.Load() {
				o.topBarMu.Lock()
				clear(o.cachedTopBars)
				o.topBarMu.Unlock()
				continue
			}
			n := int(C.meowDarwinGetActiveWindowTopBars(&raw[0], C.MEOW_MAX_SCREENS))
			next := make(map[string]ActiveWindowTopBar, max(0, n))
			for i := 0; i < n; i++ {
				next[trimStr(C.GoString(&raw[i].displayID[0]))] = ActiveWindowTopBar{
					Valid: true, Left: float64(raw[i].left), Right: float64(raw[i].right), TopY: float64(raw[i].topY),
				}
			}
			o.topBarMu.Lock()
			o.cachedTopBars = next
			o.topBarMu.Unlock()
		}
	}
}

func withCString(s string, fn func(*C.char)) {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	fn(cs)
}

func (o *OverlayHost) refreshTrayIconIfNeeded(snap AppStateSnapshot, atlas *SpriteAtlas) {
	st := snap.Settings
	tooltip := "MeowPet · " + ResolveActiveCatName(snap)
	if o.traySynced && o.trayAtlas == atlas && o.trayTooltip == tooltip && o.trayHidden == st.TrayHidden {
		return
	}
	rgba, w, h := renderTrayCatRGBA(atlas)
	var ptr unsafe.Pointer
	if len(rgba) > 0 {
		ptr = unsafe.Pointer(&rgba[0])
	}
	withCString(tooltip, func(ctip *C.char) {
		C.meowDarwinSetTrayIcon(ptr, C.int(w), C.int(h), ctip, boolToCInt(st.TrayHidden))
	})
	o.trayAtlas, o.trayTooltip, o.trayHidden, o.traySynced = atlas, tooltip, st.TrayHidden, true
}

func (o *OverlayHost) ensureAtlasUploaded(a *SpriteAtlas) bool {
	if a == nil || a.AtlasID == 0 {
		return false
	}
	if o.uploadedAtlases == nil {
		o.uploadedAtlases = make(map[uint64]bool, 8)
	}
	if o.uploadedAtlases[a.AtlasID] {
		return false
	}
	rgba, imgW, imgH, cols, rows, cellW, cellH := a.GPUPremulSheet()
	if len(rgba) == 0 || imgW <= 0 || imgH <= 0 {
		return false
	}
	C.meowDarwinUploadAtlas(C.uint64_t(a.AtlasID), unsafe.Pointer(&rgba[0]), C.int(imgW), C.int(imgH), C.int(cols), C.int(rows), C.int(cellW), C.int(cellH))
	o.uploadedAtlases[a.AtlasID] = true
	a.ReleaseSheetAfterGPUUpload()
	return true
}

func (o *OverlayHost) pruneStaleAtlases() {
	if len(o.uploadedAtlases) == 0 {
		return
	}
	keep := map[uint64]bool{}
	if o.ctrl != nil {
		keep = o.ctrl.CachedAtlasIDs()
	}
	for _, m := range o.fleet.Members {
		if m != nil && m.Actor != nil && m.Actor.Atlas != nil {
			keep[m.Actor.Atlas.AtlasID] = true
		}
	}
	for id := range o.uploadedAtlases {
		if !keep[id] {
			C.meowDarwinReleaseAtlas(C.uint64_t(id))
			delete(o.uploadedAtlases, id)
		}
	}
}

func displaysSignatureDarwin(disps []DisplayRect) string { return formatDisplaysSignature(disps) }

func (o *OverlayHost) refreshScreens() {
	var raw [C.MEOW_MAX_SCREENS]C.MeowDisplayDesc
	n := int(C.meowDarwinGetDisplays(&raw[0], C.MEOW_MAX_SCREENS))
	disps := make([]DisplayRect, 0, max(1, n))
	frames := make(map[string]darwinRect, max(1, n))
	for i := 0; i < n; i++ {
		id := trimStr(C.GoString(&raw[i].displayID[0]))
		if id == "" {
			id = fmt.Sprintf("display-%d", i)
		}
		disps = append(disps, DisplayRect{
			ID: id, Left: float64(raw[i].workL), Top: float64(raw[i].workT),
			Right: float64(raw[i].workR), Bottom: float64(raw[i].workB), Primary: raw[i].primary != 0,
		})
		frames[id] = darwinRect{Left: float64(raw[i].frameL), Top: float64(raw[i].frameT), Right: float64(raw[i].frameR), Bottom: float64(raw[i].frameB)}
	}
	o.displays, _ = normalizeFleetDisplays(disps)
	o.displayFrames = frames
}

func (o *OverlayHost) displayAtPoint(x, y float64) DisplayRect {
	norm, best := normalizeFleetDisplays(o.displays)
	bestD2 := 1e30
	for _, d := range norm {
		fr, ok := o.displayFrames[d.ID]
		if !ok {
			fr = darwinRect{Left: d.Left, Top: d.Top, Right: d.Right, Bottom: d.Bottom}
		}
		if x >= fr.Left && x < fr.Right && y >= fr.Top && y < fr.Bottom {
			return d
		}
		dx, dy := math.Max(0, math.Max(fr.Left-x, x-fr.Right)), math.Max(0, math.Max(fr.Top-y, y-fr.Bottom))
		if d2 := dx*dx + dy*dy; d2 < bestD2 {
			bestD2, best = d2, d
		}
	}
	return best
}

func (o *OverlayHost) snapshotTopBars() map[string]ActiveWindowTopBar {
	o.topBarMu.RLock()
	defer o.topBarMu.RUnlock()
	if o.cachedTopBars == nil {
		return map[string]ActiveWindowTopBar{}
	}
	return maps.Clone(o.cachedTopBars)
}

func (o *OverlayHost) memberByWinID(wid uint32) *FleetMember {
	if wid != 0 {
		if key := o.winToKey[wid]; key != "" {
			return o.fleet.Member(key)
		}
	}
	return nil
}

func updateDarwinWindowBounds(ws *darwinWinState, pose PetPose, particles []PetParticle) int {
	const bufferPad, safeMargin, minWinW, minWinH = 96.0, 28.0, 320, 280
	cMinX := math.Min(pose.DrawLeft-18, pose.ShadowX-pose.ShadowRX-10)
	cMaxX := math.Max(pose.DrawLeft+float64(pose.DrawW)+18, pose.ShadowX+pose.ShadowRX+10)
	cMinY := math.Min(pose.DrawTop-16, pose.ShadowY-pose.ShadowRY-10)
	cMaxY := math.Max(pose.DrawTop+float64(pose.DrawH)+16, pose.ShadowY+pose.ShadowRY+12)
	for _, p := range particles {
		cMinX, cMaxX = math.Min(cMinX, p.X-p.Size-4), math.Max(cMaxX, p.X+p.Size+4)
		cMinY, cMaxY = math.Min(cMinY, p.Y-p.Size-4), math.Max(cMaxY, p.Y+p.Size+4)
	}
	idealW := max(minWinW, ((int(math.Ceil(cMaxX-cMinX+bufferPad*2.0))+31)/32)*32)
	idealH := max(minWinH, ((int(math.Ceil(cMaxY-cMinY+bufferPad*2.0))+31)/32)*32)
	winL, winT, winR, winB := float64(ws.winX), float64(ws.winY), float64(ws.winX+ws.winW), float64(ws.winY+ws.winH)
	if ws.hasFrame && !ws.wasHidden && ws.winW >= minWinW && ws.winH >= minWinH &&
		(cMinX-winL) >= safeMargin && (winR-cMaxX) >= safeMargin &&
		(cMinY-winT) >= safeMargin && (winB-cMaxY) >= safeMargin &&
		ws.winW <= idealW+256 && ws.winH <= idealH+256 {
		return 0
	}
	ws.winW, ws.winH = idealW, idealH
	ws.winX = int(math.Round((cMinX+cMaxX)*0.5 - float64(idealW)*0.5))
	ws.winY = int(math.Round((cMinY+cMaxY)*0.5 - float64(idealH)*0.5))
	ws.hasFrame = true
	return 1
}

func poseRenderSignature(atlas *SpriteAtlas, p PetPose, partCount int) uint64 {
	var h uint64 = 14695981039346656037
	mix := func(v uint64) { h = (h ^ v) * 1099511628211 }
	if atlas != nil {
		mix(atlas.AtlasID)
	}
	var mirrorBit uint64
	if p.Mirrored {
		mirrorBit = 1
	}
	mix(uint64(uint32(p.GPURow))<<16 | uint64(uint32(p.GPUCol))<<1 | mirrorBit)
	mix(uint64(uint32(int32(math.Round(p.TiltDeg * 20)))))
	mix(uint64(uint32(int32(math.Round(p.DrawLeft*4))))<<32 | uint64(uint32(int32(math.Round(p.DrawTop*4)))))
	mix(uint64(uint32(p.DrawW))<<32 | uint64(uint32(p.DrawH)))
	mix(uint64(uint32(int32(math.Round(p.ShadowX*2))))<<32 | uint64(uint32(int32(math.Round(p.ShadowY*2)))))
	mix(uint64(uint32(int32(math.Round(p.ShadowAlpha*255))))<<8 | uint64(uint32(partCount)))
	return h
}

func buildCActorLayerDesc(atlas *SpriteAtlas, p PetPose, winX, winY float64) C.MeowActorLayerDesc {
	var d C.MeowActorLayerDesc
	if atlas != nil {
		d.atlasID = C.uint64_t(atlas.AtlasID)
	}
	d.gpuRow, d.gpuCol, d.mirrored = C.int(p.GPURow), C.int(p.GPUCol), boolToCInt(p.Mirrored)
	d.tiltRad = C.float(p.TiltDeg * math.Pi / 180.0)
	d.drawX, d.drawY, d.drawW, d.drawH = C.float(p.DrawLeft-winX), C.float(p.DrawTop-winY), C.float(p.DrawW), C.float(p.DrawH)
	d.shadowCX, d.shadowCY = C.float(p.ShadowX-winX), C.float(p.ShadowY-winY)
	d.shadowRX, d.shadowRY, d.shadowAlpha = C.float(p.ShadowRX), C.float(p.ShadowRY), C.float(p.ShadowAlpha)
	return d
}

func (o *OverlayHost) hitTestWindowsBatch(winIDs []uint32, x, y float64, out []int) {
	clear(out)
	if o == nil || o.hiddenAtomic.Load() || o.lockedAtomic.Load() || !isFiniteFloat(x) || !isFiniteFloat(y) {
		return
	}
	o.hitMu.RLock()
	defer o.hitMu.RUnlock()
	for i, wid := range winIDs {
		if i >= len(out) {
			break
		}
		if ent, ok := o.hitTable[wid]; ok {
			rc := ent.boundsRect
			if hitTestPoseOpaqueWithFallback(ent.atlas, ent.pose, ent.hasBounds, rc.Left, rc.Top, rc.Right, rc.Bottom, x, y) {
				out[i] = int(C.MEOW_HIT_BODY)
			}
		}
	}
}

func darwinAtlasCellExists(atlasID uint64, row, col int) (cols, rows, cellW, cellH int, hasImg bool) {
	var c, r, cw, ch C.int
	if C.meowDarwinGetAtlasGrid(C.uint64_t(atlasID), &c, &r, &cw, &ch) == 0 {
		return 0, 0, 0, 0, false
	}
	img := C.meowDarwinLookupAtlasCell(C.uint64_t(atlasID), C.int(row), C.int(col))
	if img != nil {
		C.CGImageRelease(C.CGImageRef(img))
	}
	return int(c), int(r), int(cw), int(ch), img != nil
}

func darwinActivateHostWhenStopped(pid int, bundleCSV string) (ret int) {
	withCString(bundleCSV, func(cCSV *C.char) { ret = int(C.meowDarwinActivateHostWindow(C.int(pid), cCSV)) })
	return ret
}
