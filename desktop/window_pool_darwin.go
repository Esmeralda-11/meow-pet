//go:build darwin

package main

/*
#include "darwin_internal.h"
*/
import "C"

import (
	"fmt"
	"math"
	"strings"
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
			next := make(map[string]ActiveWindowTopBar, maxInt(0, n))
			for i := 0; i < n; i++ {
				id := trimStr(C.GoString(&raw[i].displayID[0]))
				next[id] = ActiveWindowTopBar{
					Valid: true, Left: float64(raw[i].left), Right: float64(raw[i].right), TopY: float64(raw[i].topY),
				}
			}
			o.topBarMu.Lock()
			o.cachedTopBars = next
			o.topBarMu.Unlock()
		}
	}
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
	ctip := C.CString(tooltip)
	C.meowDarwinSetTrayIcon(ptr, C.int(w), C.int(h), ctip, C.int(iff(st.TrayHidden, 1, 0)))
	C.free(unsafe.Pointer(ctip))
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
	C.meowDarwinUploadAtlas(
		C.uint64_t(a.AtlasID), unsafe.Pointer(&rgba[0]),
		C.int(imgW), C.int(imgH), C.int(cols), C.int(rows), C.int(cellW), C.int(cellH),
	)
	o.uploadedAtlases[a.AtlasID] = true
	a.ReleaseSheetAfterGPUUpload()
	return true
}

func (o *OverlayHost) pruneStaleAtlases() {
	if len(o.uploadedAtlases) == 0 {
		return
	}
	keep := o.ctrl.CachedAtlasIDs()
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

func activePlacementsEqual(a, b []ActiveCatPlacement) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (o *OverlayHost) fleetNeedsReconcile(st PetSettings, dispSig string, force bool) bool {
	if force || len(o.fleet.Members) == 0 || dispSig != o.lastDispSig || math.Abs(st.MainScale-o.lastReconciledScale) > 1e-4 {
		return true
	}
	if !activePlacementsEqual(st.ActiveCats, o.lastReconciledCats) {
		return true
	}
	for _, ac := range st.ActiveCats {
		if o.ctrl.LoadAtlas(ac.PackID, ac.VariantID) != o.lastAtlasByKey[CatKey(ac.PackID, ac.VariantID)] {
			return true
		}
	}
	return false
}

func displaysSignatureDarwin(disps []DisplayRect) string {
	var sb strings.Builder
	for _, d := range disps {
		fmt.Fprintf(&sb, "%s:%.0f,%.0f,%.0f,%.0f:%v|", d.ID, d.Left, d.Top, d.Right, d.Bottom, d.Primary)
	}
	return sb.String()
}

func (o *OverlayHost) refreshScreens() {
	var raw [C.MEOW_MAX_SCREENS]C.MeowDisplayDesc
	n := int(C.meowDarwinGetDisplays(&raw[0], C.MEOW_MAX_SCREENS))
	disps := make([]DisplayRect, 0, maxInt(1, n))
	frames := make(map[string]darwinRect, maxInt(1, n))
	for i := 0; i < n; i++ {
		id := trimStr(C.GoString(&raw[i].displayID[0]))
		if id == "" {
			id = fmt.Sprintf("display-%d", i)
		}
		disps = append(disps, DisplayRect{
			ID: id, Left: float64(raw[i].workL), Top: float64(raw[i].workT),
			Right: float64(raw[i].workR), Bottom: float64(raw[i].workB), Primary: raw[i].primary != 0,
		})
		frames[id] = darwinRect{float64(raw[i].frameL), float64(raw[i].frameT), float64(raw[i].frameR), float64(raw[i].frameB)}
	}
	norm, _ := normalizeFleetDisplays(disps)
	o.displays, o.displayFrames = norm, frames
}

func (o *OverlayHost) displayAtPoint(x, y float64) DisplayRect {
	norm, primary := normalizeFleetDisplays(o.displays)
	best, bestD2 := primary, 1e30
	for _, d := range norm {
		fr, ok := o.displayFrames[d.ID]
		if !ok {
			fr = darwinRect{d.Left, d.Top, d.Right, d.Bottom}
		}
		if x >= fr.Left && x < fr.Right && y >= fr.Top && y < fr.Bottom {
			return d
		}
		dx := math.Max(0, math.Max(fr.Left-x, x-fr.Right))
		dy := math.Max(0, math.Max(fr.Top-y, y-fr.Bottom))
		if d2 := dx*dx + dy*dy; d2 < bestD2 {
			bestD2, best = d2, d
		}
	}
	return best
}

func (o *OverlayHost) snapshotTopBars() map[string]ActiveWindowTopBar {
	o.topBarMu.RLock()
	defer o.topBarMu.RUnlock()
	out := make(map[string]ActiveWindowTopBar, len(o.cachedTopBars))
	for k, v := range o.cachedTopBars {
		out[k] = v
	}
	return out
}

func (o *OverlayHost) memberByWinID(wid uint32) *FleetMember {
	if wid == 0 {
		return nil
	}
	if key := o.winToKey[wid]; key != "" {
		return o.fleet.Member(key)
	}
	return nil
}

func updateDarwinWindowBounds(ws *darwinWinState, pose PetPose, particles []PetParticle) int {
	const (
		bufferPad  = 96.0
		safeMargin = 28.0
		minWinW    = 320
		minWinH    = 280
	)
	cMinX := math.Min(pose.DrawLeft-18, pose.ShadowX-pose.ShadowRX-10)
	cMaxX := math.Max(pose.DrawLeft+float64(pose.DrawW)+18, pose.ShadowX+pose.ShadowRX+10)
	cMinY := math.Min(pose.DrawTop-16, pose.ShadowY-pose.ShadowRY-10)
	cMaxY := math.Max(pose.DrawTop+float64(pose.DrawH)+16, pose.ShadowY+pose.ShadowRY+12)
	for _, p := range particles {
		cMinX, cMaxX = math.Min(cMinX, p.X-p.Size-4), math.Max(cMaxX, p.X+p.Size+4)
		cMinY, cMaxY = math.Min(cMinY, p.Y-p.Size-4), math.Max(cMaxY, p.Y+p.Size+4)
	}
	idealW := maxInt(minWinW, ((int(math.Ceil(cMaxX-cMinX+bufferPad*2.0))+31)/32)*32)
	idealH := maxInt(minWinH, ((int(math.Ceil(cMaxY-cMinY+bufferPad*2.0))+31)/32)*32)
	winL, winT := float64(ws.winX), float64(ws.winY)
	winR, winB := float64(ws.winX+ws.winW), float64(ws.winY+ws.winH)
	inSafe := ws.hasFrame && !ws.wasHidden && ws.winW >= minWinW && ws.winH >= minWinH &&
		(cMinX-winL) >= safeMargin && (winR-cMaxX) >= safeMargin &&
		(cMinY-winT) >= safeMargin && (winB-cMaxY) >= safeMargin &&
		ws.winW <= idealW+256 && ws.winH <= idealH+256
	if inSafe {
		return 0
	}
	cx, cy := (cMinX+cMaxX)*0.5, (cMinY+cMaxY)*0.5
	ws.winW, ws.winH = idealW, idealH
	ws.winX = int(math.Round(cx - float64(idealW)*0.5))
	ws.winY = int(math.Round(cy - float64(idealH)*0.5))
	ws.hasFrame = true
	return 1
}

func poseRenderSignature(atlas *SpriteAtlas, p PetPose, partCount int) uint64 {
	var h uint64 = 14695981039346656037
	mix := func(v uint64) { h = (h ^ v) * 1099511628211 }
	if atlas != nil {
		mix(atlas.AtlasID)
	}
	mix(uint64(uint32(p.GPURow))<<16 | uint64(uint32(p.GPUCol))<<1 | uint64(iff(p.Mirrored, 1, 0)))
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
	d.gpuRow, d.gpuCol = C.int(p.GPURow), C.int(p.GPUCol)
	d.mirrored = C.int(iff(p.Mirrored, 1, 0))
	d.tiltRad = C.float(p.TiltDeg * math.Pi / 180.0)
	d.drawX, d.drawY = C.float(p.DrawLeft-winX), C.float(p.DrawTop-winY)
	d.drawW, d.drawH = C.float(p.DrawW), C.float(p.DrawH)
	d.shadowCX, d.shadowCY = C.float(p.ShadowX-winX), C.float(p.ShadowY-winY)
	d.shadowRX, d.shadowRY, d.shadowAlpha = C.float(p.ShadowRX), C.float(p.ShadowRY), C.float(p.ShadowAlpha)
	return d
}

func hitTestActorEntry(entry actorHitEntry, x, y float64) bool {
	if !isFiniteFloat(x) || !isFiniteFloat(y) {
		return false
	}
	if entry.atlas != nil && entry.atlas.HasAnyNonEmptyCell() && entry.atlas.IsCellNonEmpty(entry.pose.Row, entry.pose.Col) {
		return entry.atlas.HitTestPoseOpaque(entry.pose, x, y)
	}
	if entry.pose.DrawW > 0 && entry.pose.DrawH > 0 {
		l, t := entry.pose.DrawLeft, entry.pose.DrawTop
		if x >= l && x <= l+float64(entry.pose.DrawW) && y >= t && y <= t+float64(entry.pose.DrawH) {
			return true
		}
	}
	if entry.hasBounds {
		rc := entry.boundsRect
		return x >= rc.Left && x <= rc.Right && y >= rc.Top && y <= rc.Bottom
	}
	return false
}

func (o *OverlayHost) hitTestWindowsBatch(winIDs []uint32, x, y float64, out []int) {
	for i := range out {
		out[i] = 0
	}
	if o == nil || o.hiddenAtomic.Load() || o.lockedAtomic.Load() || !isFiniteFloat(x) || !isFiniteFloat(y) {
		return
	}
	o.hitMu.RLock()
	defer o.hitMu.RUnlock()
	for i, wid := range winIDs {
		if i >= len(out) {
			break
		}
		if ent, ok := o.hitTable[wid]; ok && hitTestActorEntry(ent, x, y) {
			out[i] = int(C.MEOW_HIT_BODY)
		}
	}
}

func darwinAtlasCellExists(atlasID uint64, row, col int) (cols, rows, cellW, cellH int, hasImg bool) {
	var c, r, cw, ch C.int
	if C.meowDarwinGetAtlasGrid(C.uint64_t(atlasID), &c, &r, &cw, &ch) == 0 {
		return 0, 0, 0, 0, false
	}
	img := C.meowDarwinLookupAtlasCell(C.uint64_t(atlasID), C.int(row), C.int(col))
	return int(c), int(r), int(cw), int(ch), img != nil
}
