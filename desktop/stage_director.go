package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

func externalStatusForMember(m, prim *FleetMember, geekEnabled bool, status string) string {
	if m == prim && geekEnabled {
		return status
	}
	return "IDLE"
}

func formatDisplaysSignature(disps []DisplayRect) string {
	var sb strings.Builder
	for _, d := range disps {
		fmt.Fprintf(&sb, "%s:%.0f,%.0f,%.0f,%.0f:%v|", d.ID, d.Left, d.Top, d.Right, d.Bottom, d.Primary)
	}
	return sb.String()
}

// StageDirector 承载 macOS 与 Windows 共享的纯 Go 舞台编排逻辑：
// 编队对账、主猫与托盘图集选取、帧率与节能降频调度、异步落盘防回弹覆盖、HUD 唤醒与回退调度。
type StageDirector struct {
	fleet               *CatFleet
	hudTracker          HUDTracker
	lastDispSig         string
	lastReconciledScale float64
	lastReconciledCats  []ActiveCatPlacement
	lastAtlasByKey      map[string]*SpriteAtlas

	placementSaveMu     sync.Mutex
	placementSaveCond   *sync.Cond
	placementSaveSeq    uint64
	placementAckSeq     uint64
	pendingSaveCats     []ActiveCatPlacement
	placementQueuedCats []ActiveCatPlacement
	placementQueuedSeq  uint64
	placementWorkerRun  bool
	savePlacementsFn    func([]ActiveCatPlacement) error
}

func newStageDirector(saveFn func([]ActiveCatPlacement) error) StageDirector {
	return StageDirector{
		fleet:            NewCatFleet(),
		lastAtlasByKey:   make(map[string]*SpriteAtlas, 8),
		savePlacementsFn: saveFn,
	}
}

func (s *StageDirector) initStage() {
	if s.fleet == nil {
		s.fleet = NewCatFleet()
	}
	if s.lastAtlasByKey == nil {
		s.lastAtlasByKey = make(map[string]*SpriteAtlas, 8)
	}
}

func (s *StageDirector) ensureCondLocked() {
	if s.placementSaveCond == nil {
		s.placementSaveCond = sync.NewCond(&s.placementSaveMu)
	}
}

func (s *StageDirector) EnqueuePlacementSave(pls []ActiveCatPlacement) {
	if s == nil || len(pls) == 0 {
		return
	}
	cp := append([]ActiveCatPlacement(nil), pls...)
	s.lastReconciledCats = append(s.lastReconciledCats[:0], cp...)

	s.placementSaveMu.Lock()
	s.ensureCondLocked()
	s.placementSaveSeq++
	s.pendingSaveCats = append(s.pendingSaveCats[:0], cp...)
	s.placementQueuedCats, s.placementQueuedSeq = cp, s.placementSaveSeq
	spawn := !s.placementWorkerRun
	s.placementWorkerRun = true
	s.placementSaveMu.Unlock()
	if spawn {
		go s.runPlacementSaveWorker()
	}
}

func (s *StageDirector) runPlacementSaveWorker() {
	for {
		s.placementSaveMu.Lock()
		s.ensureCondLocked()
		if len(s.placementQueuedCats) == 0 {
			s.placementWorkerRun = false
			s.placementSaveCond.Broadcast()
			s.placementSaveMu.Unlock()
			return
		}
		batch, seq, fn := s.placementQueuedCats, s.placementQueuedSeq, s.savePlacementsFn
		s.placementQueuedCats = nil
		s.placementSaveMu.Unlock()

		if fn != nil {
			_ = fn(batch)
		}

		s.placementSaveMu.Lock()
		s.ensureCondLocked()
		if seq > s.placementAckSeq {
			s.placementAckSeq = seq
		}
		if s.placementAckSeq >= s.placementSaveSeq {
			s.pendingSaveCats = nil
		}
		if len(s.placementQueuedCats) == 0 {
			s.placementWorkerRun = false
			s.placementSaveCond.Broadcast()
			s.placementSaveMu.Unlock()
			return
		}
		s.placementSaveMu.Unlock()
	}
}

func (s *StageDirector) CancelPendingPlacementOverlay() {
	if s == nil {
		return
	}
	s.placementSaveMu.Lock()
	s.ensureCondLocked()
	s.placementSaveSeq++
	s.placementAckSeq = s.placementSaveSeq
	s.pendingSaveCats, s.placementQueuedCats = nil, nil
	s.placementSaveMu.Unlock()
}

func (s *StageDirector) ApplyPendingPlacementOverlay(cats []ActiveCatPlacement) []ActiveCatPlacement {
	if s == nil || len(cats) == 0 {
		return cats
	}
	s.placementSaveMu.Lock()
	if s.placementAckSeq >= s.placementSaveSeq || len(s.pendingSaveCats) == 0 {
		s.placementSaveMu.Unlock()
		return cats
	}
	byKey := make(map[string]ActiveCatPlacement, len(s.pendingSaveCats))
	for _, p := range s.pendingSaveCats {
		byKey[CatKey(p.PackID, p.VariantID)] = p
	}
	s.placementSaveMu.Unlock()

	merged := append([]ActiveCatPlacement(nil), cats...)
	for i := range merged {
		if upd, ok := byKey[CatKey(merged[i].PackID, merged[i].VariantID)]; ok {
			merged[i].DisplayID, merged[i].AnchorX, merged[i].AnchorY = upd.DisplayID, upd.AnchorX, upd.AnchorY
		}
	}
	return merged
}

func (s *StageDirector) FlushPendingPlacementsImmediate() {
	if s == nil {
		return
	}
	if s.fleet != nil {
		if pls, ok := s.fleet.FlushDuePlacements(time.Now().Add(AnchorPersistDebounce + time.Second)); ok {
			s.EnqueuePlacementSave(pls)
		}
	}
	s.placementSaveMu.Lock()
	s.ensureCondLocked()
	for s.placementWorkerRun {
		s.placementSaveCond.Wait()
	}
	s.placementSaveMu.Unlock()
}

func (s *StageDirector) NeedsReconcile(
	st PetSettings,
	dispSig string,
	force bool,
	atlasValid func(packID, variantID string, prev *SpriteAtlas) bool,
) bool {
	if s == nil || s.fleet == nil || force || len(s.fleet.Members) == 0 ||
		dispSig != s.lastDispSig || math.Abs(st.MainScale-s.lastReconciledScale) > 1e-4 ||
		!slices.Equal(st.ActiveCats, s.lastReconciledCats) {
		return true
	}
	if atlasValid != nil {
		for _, ac := range st.ActiveCats {
			if !atlasValid(ac.PackID, ac.VariantID, s.lastAtlasByKey[CatKey(ac.PackID, ac.VariantID)]) {
				return true
			}
		}
	}
	return false
}

func (s *StageDirector) ReconcileFleet(
	st PetSettings,
	displays []DisplayRect,
	dispSig, status string,
	loadAtlas func(packID, variantID string) *SpriteAtlas,
) {
	s.initStage()
	s.fleet.Reconcile(st.ActiveCats, displays, st.MainScale, loadAtlas)
	s.lastDispSig, s.lastReconciledScale = dispSig, st.MainScale
	s.lastReconciledCats = append(s.lastReconciledCats[:0], st.ActiveCats...)
	clear(s.lastAtlasByKey)
	for _, m := range s.fleet.Members {
		if m != nil && m.Actor != nil {
			s.lastAtlasByKey[m.Key] = m.Actor.Atlas
		}
	}
	s.SyncMemberStatusAndScale(st, status)
}

func (s *StageDirector) SyncMemberStatusAndScale(st PetSettings, status string) {
	if s == nil || s.fleet == nil {
		return
	}
	prim := s.fleet.PrimaryMember()
	for _, m := range s.fleet.Members {
		if m != nil && m.Actor != nil {
			m.Actor.Scale = st.MainScale
			m.Actor.SetExternalStatus(externalStatusForMember(m, prim, st.GeekCompanionEnabled, status))
		}
	}
}

func (s *StageDirector) ResolveTrayAtlas(snap AppStateSnapshot, loadAtlas func(packID, variantID string) *SpriteAtlas) *SpriteAtlas {
	if s != nil && s.fleet != nil {
		if prim := s.fleet.PrimaryMember(); prim != nil && prim.Actor != nil && prim.Actor.Atlas != nil {
			return prim.Actor.Atlas
		}
	}
	if loadAtlas == nil {
		return nil
	}
	if pls := effectiveActiveCatPlacementsForSnapshot(snap); len(pls) > 0 {
		for _, ac := range pls {
			if ac.Primary {
				return loadAtlas(ac.PackID, ac.VariantID)
			}
		}
		return loadAtlas(pls[0].PackID, pls[0].VariantID)
	}
	return loadAtlas(snap.Settings.PrimaryCat().PackID, snap.Settings.PrimaryCat().VariantID)
}

func (s *StageDirector) MotionFlags(nowSec float64, dragging bool) (interactive, highFreq, dirty bool) {
	interactive = dragging
	if s != nil && s.fleet != nil {
		for _, m := range s.fleet.Members {
			if m != nil && m.Actor != nil {
				interactive = interactive || m.Actor.IsInteractiveMotion()
				highFreq = highFreq || m.Actor.IsHighFreqActive(nowSec)
				dirty = dirty || m.Actor.IsVisuallyDirty()
			}
		}
	}
	return interactive, highFreq, dirty
}

func (s *StageDirector) StepFleet(
	dt, nowSec float64,
	topBars map[string]ActiveWindowTopBar,
	rs RenderSnapshot,
	cursorFor func(m *FleetMember) (float64, float64, bool),
) {
	if s == nil || s.fleet == nil {
		return
	}
	st := rs.Settings
	s.fleet.DistributeWindowPerch(topBars, st.PerchOnWindows)
	prim := s.fleet.PrimaryMember()
	for _, m := range s.fleet.Members {
		if m == nil || m.Actor == nil {
			continue
		}
		m.Actor.SetExternalStatus(externalStatusForMember(m, prim, st.GeekCompanionEnabled, rs.Status))
		if cursorFor != nil {
			if cx, cy, ok := cursorFor(m); ok {
				m.Actor.UpdateCursor(cx, cy, nowSec)
			}
		}
		m.Actor.Step(dt, nowSec, st.Roam, st.Temperament)
	}
	s.fleet.ApplySteadyAntiOverlap(nowSec)
}

func (s *StageDirector) EvalTickCadence(rs RenderSnapshot, nowT time.Time, dragging bool) (intervalMs int, shouldRender, hudDue bool) {
	nowSec := float64(nowT.UnixNano()) / 1e9
	hudAnim := s.hudTracker.IsAnimating(nowT)
	hudDue = s.hudTracker.PollDue(rs, nowT)
	interactive, highFreq, dirty := s.MotionFlags(nowSec, dragging)
	intervalMs = FrameIntervalMsForMotion(rs.Settings.PowerSaverFps, interactive, highFreq || hudAnim)
	return intervalMs, dirty || interactive || hudAnim || hudDue, hudDue
}

func (s *StageDirector) FrameIntervalNow(fps int, nowT time.Time, dragging bool) int {
	interactive, highFreq, _ := s.MotionFlags(float64(nowT.UnixNano())/1e9, dragging)
	return FrameIntervalMsForMotion(fps, interactive, highFreq || s.hudTracker.IsAnimating(nowT))
}

func (s *StageDirector) RecordManualDrop(m *FleetMember, maxDX, maxDY, nowSec float64, nowT time.Time) {
	if s == nil || s.fleet == nil || m == nil || m.Actor == nil {
		return
	}
	s.fleet.MarkManualPerch(m.Key, m.Actor.OnWindowPerch)
	for _, other := range s.fleet.Members {
		if other != nil && other != m && other.Actor != nil && other.EffectiveDisplayID == m.EffectiveDisplayID &&
			math.Abs(other.Actor.X-m.Actor.X) <= maxDX && math.Abs(other.Actor.Y-m.Actor.Y) <= maxDY {
			s.fleet.RecordCuddle(m.Key, other.Key, nowSec)
		}
	}
	s.fleet.MarkAnchorDirty(nowT)
}

func (s *StageDirector) HandleHUDAction(
	ctrl *AppController,
	action int,
	expectRev uint64,
	activate func(HostActivationTargets) bool,
	requestSync func(),
) {
	if s == nil || ctrl == nil {
		return
	}
	if action == 2 {
		go ctrl.DismissCompanionAttention(expectRev)
		return
	}
	if action != 1 {
		return
	}
	go func(rev uint64) {
		rs := ctrl.RenderState()
		if (!rs.Attention.Visible && normalizeStatus(rs.Status) != "ATTENTION") ||
			(rev != 0 && rs.Attention.Revision != 0 && rs.Attention.Revision != rev) {
			return
		}
		if activate != nil && activate(ResolveHostActivationTargets(rs.Attention)) {
			return
		}
		targetRev := rev
		if rs.Attention.Revision != 0 {
			targetRev = rs.Attention.Revision
		}
		s.hudTracker.NotifyActivateFailed(targetRev, time.Now())
		if requestSync != nil {
			requestSync()
			time.AfterFunc(HUDFallbackTipDuration+40*time.Millisecond, requestSync)
		}
	}(expectRev)
}

func DispatchCommonMenuAction(
	ctrl *AppController,
	action, menuTargetKey string,
	onResetSingle func(string),
	openURL func(string),
) {
	if ctrl == nil || ApplyMenuSettingsAction(ctrl, action, menuTargetKey) {
		return
	}
	if tk, ok := resolveMenuTargetKey(action, "reset_cat", menuTargetKey); ok {
		if onResetSingle != nil {
			onResetSingle(tk)
		}
		return
	}
	switch action {
	case "reset_pos":
		ctrl.ResetCornerPosition()
	case "open_workshop":
		if openURL != nil {
			openURL(fmt.Sprintf("http://127.0.0.1:%d/workshop", ctrl.ListenPort()))
		}
	case "open_update":
		if openURL != nil && strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) != "1" {
			go openURL(ctrl.SafeUpdateDownloadURL())
		}
	case "quit":
		ctrl.QuitApplication()
	}
}
