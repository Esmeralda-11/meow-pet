package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const idleTelemetryExpireAfter = 8 * time.Second

type approvalSlot struct {
	req ApprovalRequest
	ch  chan approvalOutcome
}

type approvalOutcome struct {
	decision string
	auto     bool
}

type AppController struct {
	mu                  sync.Mutex
	store               *PackStore
	port                int
	headless            bool
	startTime           time.Time
	settings            PetSettings
	status              string
	badge               string
	thinkingText        string
	speechText          string
	clientSource        string
	telemetry           TelemetryInfo
	sessionStartAt      time.Time
	sessionCompletedAt  time.Time
	idleEnteredAt       time.Time
	testTelemetryActive bool
	subagents           []SubagentItem
	nextHydrationAt     time.Time
	lastBedtimeDate     string
	approvals           map[string]*approvalSlot
	approvalOrd         []string
	atlasCache          map[string]*SpriteAtlas
	bridge              *BridgeServer
	overlay             *OverlayHost
	quitCh              chan struct{}
	once                sync.Once
}

func NewAppController(port int, headless bool) *AppController {
	store := NewPackStore()
	st := store.LoadSettings()
	if packs := store.Packs(); len(packs) > 0 {
		found := false
		for _, p := range packs {
			if p.ID == st.PackID {
				for _, v := range p.Variants {
					if v.ID == st.VariantID {
						found = true
						break
					}
				}
			}
		}
		if !found {
			st.PackID, st.VariantID = packs[0].ID, packs[0].DefaultVariant
			if st.VariantID == "" && len(packs[0].Variants) > 0 {
				st.VariantID = packs[0].Variants[0].ID
			}
		}
	}
	if !headless && st.PetHidden {
		st.PetHidden = false
		_ = store.SaveSettings(st)
	}
	now := time.Now()
	ctrl := &AppController{
		store: store, port: port, headless: headless, startTime: now,
		settings: st, status: "IDLE", badge: "待命", clientSource: "standalone",
		idleEnteredAt: now,
		approvals:     make(map[string]*approvalSlot),
		atlasCache:    make(map[string]*SpriteAtlas), quitCh: make(chan struct{}),
	}
	ctrl.resetHydrationTimerLocked(now)
	ctrl.bridge = NewBridgeServer(port, ctrl)
	if !headless {
		ctrl.overlay = NewOverlayHost(ctrl)
	}
	go ctrl.runCareReminderLoop()
	return ctrl
}

func (c *AppController) resetHydrationTimerLocked(now time.Time) {
	if c.settings.HydrationMinutes > 0 {
		c.nextHydrationAt = now.Add(time.Duration(c.settings.HydrationMinutes) * time.Minute)
	} else {
		c.nextHydrationAt = time.Time{}
	}
}

func (c *AppController) refreshLiveTelemetryLocked(now time.Time) TelemetryInfo {
	if c.testTelemetryActive {
		return c.telemetry
	}
	if c.status == "IDLE" {
		ref := c.sessionCompletedAt
		if ref.IsZero() {
			ref = c.idleEnteredAt
		}
		if !ref.IsZero() && now.Sub(ref) > idleTelemetryExpireAfter {
			c.sessionStartAt = time.Time{}
			c.sessionCompletedAt = time.Time{}
			c.telemetry = TelemetryInfo{}
		}
		return c.telemetry
	}
	if !c.sessionCompletedAt.IsZero() {
		if !isActiveWork(c.status) && now.Sub(c.sessionCompletedAt) > idleTelemetryExpireAfter {
			c.sessionStartAt = time.Time{}
			c.sessionCompletedAt = time.Time{}
			c.telemetry = TelemetryInfo{}
		}
		return c.telemetry
	}
	if !c.sessionStartAt.IsZero() && isActiveWork(c.status) {
		elapsed := maxInt(1, int(now.Sub(c.sessionStartAt).Seconds()))
		if elapsed > c.telemetry.SessionDurationSec {
			c.telemetry.SessionDurationSec = elapsed
		}
	}
	return c.telemetry
}

func (c *AppController) CapsuleTelemetryText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	tel := c.refreshLiveTelemetryLocked(time.Now())
	return FormatCapsuleTelemetryForStatus(tel, c.status, c.settings.ShowTelemetryBar)
}

func (c *AppController) runCareReminderLoop() {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-c.quitCh:
			return
		case now := <-tk.C:
			c.CheckCareReminders(now)
		}
	}
}

func (c *AppController) CheckCareReminders(now time.Time) string {
	c.mu.Lock()
	var msg string
	if c.settings.HydrationMinutes > 0 && !c.nextHydrationAt.IsZero() && !now.Before(c.nextHydrationAt) {
		msg = "喵～已经专注挺久啦，起来喝口温水、眨眨眼睛休息一下吧！"
		c.nextHydrationAt = now.Add(time.Duration(c.settings.HydrationMinutes) * time.Minute)
	} else if c.settings.BedtimeHour >= 0 && c.settings.BedtimeHour <= 23 && now.Hour() == c.settings.BedtimeHour {
		if today := now.Format("2006-01-02"); c.lastBedtimeDate != today {
			c.lastBedtimeDate, msg = today, "夜深啦喵～早点保存进度去休息吧，明天我再陪你继续！"
		}
	}
	if msg != "" {
		c.speechText = msg
	}
	c.mu.Unlock()
	if msg != "" {
		c.syncOverlay()
		if c.bridge != nil {
			c.bridge.BroadcastSSE("state", c.StateSnapshot())
		}
	}
	return msg
}

func (c *AppController) ListenPort() int          { return c.port }
func (c *AppController) Store() *PackStore        { return c.store }
func (c *AppController) PacksSnapshot() []PetPack { return c.store.Packs() }

func (c *AppController) HealthSnapshot() HealthResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	return HealthResponse{
		OK: true, Engine: EngineName, Version: AppVersion, PID: os.Getpid(), Port: c.port,
		ClientSource: c.clientSource, PetHidden: c.settings.PetHidden,
		UptimeSec: maxInt(0, int(time.Since(c.startTime).Seconds())),
	}
}

func (c *AppController) StateSnapshot() AppStateSnapshot {
	packs := c.store.Packs()
	c.mu.Lock()
	defer c.mu.Unlock()
	tel := c.refreshLiveTelemetryLocked(time.Now())
	var active *PetPack
	for i := range packs {
		if packs[i].ID == c.settings.PackID {
			cp := packs[i]
			active = &cp
			break
		}
	}
	if active == nil && len(packs) > 0 {
		cp := packs[0]
		active = &cp
	}
	subs := make([]SubagentItem, len(c.subagents))
	copy(subs, c.subagents)
	pend := make([]ApprovalRequest, 0, len(c.approvalOrd))
	for _, id := range c.approvalOrd {
		if slot, ok := c.approvals[id]; ok {
			pend = append(pend, slot.req)
		}
	}
	return AppStateSnapshot{
		OK: true, Settings: c.settings, Packs: packs, ActivePack: active,
		Status: c.status, Badge: c.badge, ThinkingText: c.thinkingText, SpeechText: c.speechText,
		ClientSource: c.clientSource, Telemetry: tel, Subagents: subs, PendingApprovals: pend,
	}
}

func (c *AppController) RenderState() RenderSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	tel := c.refreshLiveTelemetryLocked(time.Now())
	var subs []SubagentItem
	if len(c.subagents) > 0 {
		subs = make([]SubagentItem, len(c.subagents))
		copy(subs, c.subagents)
	}
	return RenderSnapshot{
		Settings: c.settings, Status: c.status, Badge: c.badge,
		ThinkingText: c.thinkingText, SpeechText: c.speechText,
		Telemetry: tel, Subagents: subs,
	}
}

func (c *AppController) CachedAtlasIDs() map[uint64]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make(map[uint64]bool, len(c.atlasCache))
	for _, a := range c.atlasCache {
		if a != nil && a.AtlasID > 0 {
			ids[a.AtlasID] = true
		}
	}
	return ids
}

func (c *AppController) ReloadPacksFromDisk() []PetPack {
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	c.mu.Unlock()
	packs := c.store.ReloadPacks()
	c.syncOverlay()
	return packs
}

func (c *AppController) ApplySettingsPatch(patch PetSettingsPatch) (PetSettings, error) {
	c.mu.Lock()
	prevHyd, next := c.settings.HydrationMinutes, c.settings
	patch.Apply(&next)
	c.settings = next
	if next.HydrationMinutes != prevHyd {
		c.resetHydrationTimerLocked(time.Now())
	}
	c.mu.Unlock()
	if err := c.store.SaveSettings(next); err != nil {
		return next, err
	}
	c.syncOverlay()
	return next, nil
}

func (c *AppController) HandleEvent(ev PetEvent) {
	c.ReceiveEvent(ev)
}

func (c *AppController) ReceiveEvent(ev PetEvent) {
	now := time.Now()
	c.mu.Lock()
	prevStatus := c.status
	if s := strings.TrimSpace(ev.Source); s != "" {
		c.clientSource = s
	}
	if s := strings.TrimSpace(ev.Status); s != "" {
		c.status = normalizeStatus(s)
		if b := strings.TrimSpace(ev.Badge); b != "" {
			c.badge = b
		} else {
			c.badge = defaultBadgeForStatus(c.status)
		}
	} else if b := strings.TrimSpace(ev.Badge); b != "" {
		c.badge = b
	}
	if ev.ThinkingText != "" {
		c.thinkingText = strings.TrimSpace(ev.ThinkingText)
	}
	if s := strings.TrimSpace(ev.Text); s != "" {
		c.speechText = s
	}

	evLow := strings.ToLower(strings.TrimSpace(ev.Event))
	isSubOnly := evLow == "subagentstart" || evLow == "subagentupdate" || evLow == "subagentstop" || evLow == "subagentend"
	enteringWork := !isSubOnly && (evLow == "preinvocation" || evLow == "userpromptsubmit" ||
		evLow == "pretooluse" || evLow == "beforetool" || isActiveWork(c.status))
	enteringStop := !isSubOnly && (evLow == "stop" || evLow == "postinvocation" ||
		(strings.TrimSpace(ev.Status) != "" && c.status == "IDLE" && !enteringWork))

	if enteringWork {
		c.idleEnteredAt = time.Time{}
		if c.testTelemetryActive {
			c.telemetry = TelemetryInfo{}
			c.testTelemetryActive = false
		}
		if !c.sessionCompletedAt.IsZero() {
			c.sessionStartAt = now
			c.sessionCompletedAt = time.Time{}
			c.telemetry = TelemetryInfo{}
		} else if c.sessionStartAt.IsZero() {
			c.sessionStartAt = now
		}
		if evLow == "pretooluse" || evLow == "beforetool" ||
			(strings.TrimSpace(ev.ToolName) != "" && evLow != "posttooluse" && evLow != "aftertool") {
			c.telemetry.ToolCalls++
		}
		c.telemetry.SessionDurationSec = maxInt(1, int(now.Sub(c.sessionStartAt).Seconds()))
		if src := strings.TrimSpace(ev.Source); src != "" {
			c.telemetry.SourceLabel = src
		}
	} else if enteringStop {
		if !c.sessionStartAt.IsZero() {
			c.telemetry.SessionDurationSec = maxInt(1, int(now.Sub(c.sessionStartAt).Seconds()))
		}
		c.sessionCompletedAt = now
		if c.status == "IDLE" {
			c.idleEnteredAt = now
		}
	}

	if c.status == "IDLE" {
		if prevStatus != "IDLE" || c.idleEnteredAt.IsZero() {
			c.idleEnteredAt = now
		}
	} else {
		c.idleEnteredAt = time.Time{}
	}

	if ev.Telemetry != nil {
		c.testTelemetryActive = false
		ev.Telemetry.Apply(&c.telemetry)
		if c.status == "IDLE" {
			c.sessionCompletedAt = now
			c.idleEnteredAt = now
		}
	}
	if ev.Subagent != nil && strings.TrimSpace(ev.Subagent.ID) != "" {
		item := *ev.Subagent
		item.Status = normalizeStatus(item.Status)
		nowUnix := float64(now.Unix())
		if item.UpdatedAt == 0 {
			item.UpdatedAt = nowUnix
		}
		if evLow == "subagentstop" || evLow == "subagentend" || item.Status == "DONE" || item.Status == "STOPPED" {
			kept := make([]SubagentItem, 0, len(c.subagents))
			for _, s := range c.subagents {
				if s.ID != item.ID {
					kept = append(kept, s)
				}
			}
			c.subagents = kept
		} else {
			replaced := false
			for i := range c.subagents {
				if c.subagents[i].ID == item.ID {
					c.subagents[i], replaced = item, true
					break
				}
			}
			if !replaced {
				if item.StartedAt == 0 {
					item.StartedAt = nowUnix
				}
				c.subagents = append(c.subagents, item)
			}
		}
	}
	c.mu.Unlock()
	c.syncOverlay()
}

func (c *AppController) RequestApproval(in ApprovalRequestInput) (string, bool) {
	c.mu.Lock()
	if !c.settings.SafetyGateEnabled {
		c.mu.Unlock()
		return "allow", true
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = fmt.Sprintf("apr-%d-%03d", time.Now().UnixMilli(), rand.Intn(900)+100)
	}
	timeoutSec := 30.0
	if in.TimeoutMs > 0 {
		timeoutSec = clampFloat(in.TimeoutMs/1000.0, 0.5, 120.0)
	} else if in.TimeoutSec > 0 {
		timeoutSec = clampFloat(in.TimeoutSec, 0.5, 120.0)
	}
	src := strings.TrimSpace(in.Source)
	if src == "" {
		src = c.clientSource
	}
	req := ApprovalRequest{
		ID: id, Command: in.Command, Title: in.Title, Summary: in.Summary, ToolName: in.ToolName,
		Source: src, RiskReason: in.RiskReason, CreatedAt: float64(time.Now().Unix()), TimeoutSec: timeoutSec,
	}
	slot := &approvalSlot{req: req, ch: make(chan approvalOutcome, 1)}
	c.approvals[id], c.approvalOrd = slot, append(c.approvalOrd, id)
	c.status, c.badge = "WAITING_USER", "待确认"
	c.idleEnteredAt = time.Time{}
	c.mu.Unlock()

	c.syncOverlay()
	if !c.headless && c.overlay != nil {
		c.overlay.PresentApprovalDialog(req)
	}

	timer := time.NewTimer(time.Duration(timeoutSec * float64(time.Second)))
	defer timer.Stop()
	var out approvalOutcome
	select {
	case out = <-slot.ch:
	case <-timer.C:
		c.removeApprovalSlot(id)
		out = approvalOutcome{decision: "deny", auto: true}
	case <-c.quitCh:
		c.removeApprovalSlot(id)
		out = approvalOutcome{decision: "deny", auto: true}
	}
	c.mu.Lock()
	if len(c.approvals) == 0 && c.status == "WAITING_USER" {
		c.status, c.badge = "IDLE", "待命"
		c.idleEnteredAt = time.Now()
	}
	c.mu.Unlock()
	c.syncOverlay()
	return out.decision, out.auto
}

func (c *AppController) RespondApproval(id, decision string) bool {
	norm := "deny"
	if low := strings.ToLower(strings.TrimSpace(decision)); low == "allow" || low == "approved" {
		norm = "allow"
	}
	slot := c.removeApprovalSlot(id)
	if slot == nil {
		return false
	}
	select {
	case slot.ch <- approvalOutcome{decision: norm, auto: false}:
	default:
	}
	return true
}

func (c *AppController) removeApprovalSlot(id string) *approvalSlot {
	c.mu.Lock()
	defer c.mu.Unlock()
	slot, ok := c.approvals[id]
	if !ok {
		return nil
	}
	delete(c.approvals, id)
	nextOrd := c.approvalOrd[:0]
	for _, x := range c.approvalOrd {
		if x != id {
			nextOrd = append(nextOrd, x)
		}
	}
	c.approvalOrd = nextOrd
	return slot
}

func (c *AppController) SpawnTestSubagents() []SubagentItem {
	now := float64(time.Now().Unix())
	s0, s1, s2, p1, p2, p3 := 0, 1, 2, 42, 68, 100
	sample := []SubagentItem{
		{ID: "demo-1", Name: "explorer_ui", Role: "代码探索", Status: "WORKING", Source: "test", SlotIndex: &s0, ProgressText: "扫描界面组件与交互层", ProgressPercent: &p1, StartedAt: now, UpdatedAt: now},
		{ID: "demo-2", Name: "worker_core", Role: "核心工程", Status: "WORKING", Source: "test", SlotIndex: &s1, ProgressText: "推进物理引擎回归核验", ProgressPercent: &p2, StartedAt: now, UpdatedAt: now},
		{ID: "demo-3", Name: "sleep_sentinel", Role: "休眠待命", Status: "WAITING", Source: "test", SlotIndex: &s2, ProgressText: "看板待命小憩中", ProgressPercent: &p3, StartedAt: now, UpdatedAt: now},
	}
	c.mu.Lock()
	c.subagents, c.speechText = sample, "已生成 3 只测试子代理猫！"
	if c.status == "IDLE" {
		c.status, c.badge = "WORKING", "执行任务"
		c.idleEnteredAt = time.Time{}
	}
	c.telemetry = TelemetryInfo{
		ContextUsed:        54000,
		ContextLimit:       128000,
		ContextPercent:     54000.0 / 128000.0 * 100.0,
		OverallTokPerSec:   64.5,
		ToolCalls:          6,
		SessionDurationSec: 48,
		SourceLabel:        "test",
	}
	c.testTelemetryActive = true
	c.mu.Unlock()
	c.syncOverlay()
	return sample
}

func (c *AppController) ClearSubagents() []SubagentItem {
	c.mu.Lock()
	c.subagents = nil
	if c.testTelemetryActive || c.telemetry.SourceLabel == "test" {
		c.telemetry = TelemetryInfo{}
		c.testTelemetryActive = false
		if c.speechText == "已生成 3 只测试子代理猫！" {
			c.speechText = ""
		}
		if c.sessionStartAt.IsZero() && c.status == "WORKING" && c.badge == "执行任务" {
			c.status, c.badge = "IDLE", "待命"
			c.idleEnteredAt = time.Now()
		}
	}
	c.mu.Unlock()
	c.syncOverlay()
	return []SubagentItem{}
}

func (c *AppController) ResetCornerPosition() {
	if c.overlay != nil {
		c.overlay.RequestResetPosition()
	}
}
func (c *AppController) OpenPacksDirectory() { openSystemTarget(c.store.PacksDir) }

func (c *AppController) NotifyPackMoved(m MoveResult) {
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	changed := false
	if c.settings.PackID == m.FromPackID && c.settings.VariantID == m.FromVariantID {
		c.settings.PackID, c.settings.VariantID, changed = m.ToPackID, m.ToVariantID, true
	}
	st := c.settings
	c.mu.Unlock()
	if changed {
		_ = c.store.SaveSettings(st)
	}
	c.syncOverlay()
}

func (c *AppController) NotifyPackMutated(deletedPackID, deletedVariantID string) {
	packs := c.store.ReloadPacks()
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	needFallback := deletedPackID != "" && deletedPackID == c.settings.PackID && (deletedVariantID == "" || deletedVariantID == c.settings.VariantID)
	if !needFallback {
		found := false
		for _, p := range packs {
			if p.ID == c.settings.PackID {
				for _, v := range p.Variants {
					if v.ID == c.settings.VariantID {
						found = true
						break
					}
				}
			}
		}
		needFallback = !found
	}
	if needFallback && len(packs) > 0 {
		p, v, _ := c.store.ResolveVariant(packs[0].ID, packs[0].DefaultVariant)
		c.settings.PackID, c.settings.VariantID = p.ID, v.ID
	}
	st := c.settings
	c.mu.Unlock()
	if needFallback {
		_ = c.store.SaveSettings(st)
	}
	c.syncOverlay()
}

func (c *AppController) LoadAtlas(packID, variantID string) *SpriteAtlas {
	key := packID + "/" + variantID
	c.mu.Lock()
	if cached, ok := c.atlasCache[key]; ok {
		c.mu.Unlock()
		return cached
	}
	c.mu.Unlock()
	_, v, raw := c.store.ResolveVariant(packID, variantID)
	atlas := NewSpriteAtlas(v, raw)
	c.mu.Lock()
	if len(c.atlasCache) > 12 {
		c.atlasCache = make(map[string]*SpriteAtlas)
	}
	c.atlasCache[key] = atlas
	c.mu.Unlock()
	return atlas
}

func (c *AppController) PickSubagentAtlas(index int) *SpriteAtlas {
	packs := c.store.Packs()
	c.mu.Lock()
	curP, curV := c.settings.PackID, c.settings.VariantID
	c.mu.Unlock()
	type pv struct{ p, v string }
	var others []pv
	for _, p := range packs {
		for _, v := range p.Variants {
			if p.ID != curP || v.ID != curV {
				others = append(others, pv{p.ID, v.ID})
			}
		}
	}
	if len(others) > 0 {
		pick := others[index%len(others)]
		return c.LoadAtlas(pick.p, pick.v)
	}
	return c.LoadAtlas(curP, curV)
}

func (c *AppController) syncOverlay() {
	if c.overlay != nil {
		c.overlay.RequestSync()
	}
}

func (c *AppController) QuitApplication() {
	c.once.Do(func() {
		close(c.quitCh)
		if c.bridge != nil {
			c.bridge.Stop()
		}
		if c.overlay != nil {
			c.overlay.Stop()
		}
	})
}

func resolveListenPort() int {
	if raw := strings.TrimSpace(os.Getenv("MEOW_PET_PORT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 1024 && n < 65536 {
			return n
		}
	}
	return DefaultPort
}

func init() { runtime.LockOSThread() }

func main() {
	port := resolveListenPort()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp":
			os.Exit(RunMCPServer(os.Stdin, os.Stdout, port))
		case "hook":
			os.Exit(RunHookCLI(os.Args[2:], os.Stdin, port))
		case "version", "--version", "-v":
			fmt.Printf("MeowPet %s (%s)\n", AppVersion, EngineName)
			return
		}
	}
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-v" {
			fmt.Printf("MeowPet %s (%s)\n", AppVersion, EngineName)
			return
		}
	}
	headless := strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) == "1"
	if !headless && WakeExistingInstanceIfRunning(port) {
		return
	}
	ctrl := NewAppController(port, headless)
	if err := ctrl.bridge.Start(); err != nil {
		if !headless && WakeExistingInstanceIfRunning(port) {
			return
		}
		fmt.Fprintf(os.Stderr, "MeowPet 启动本地服务失败 (127.0.0.1:%d): %v\n", port, err)
		os.Exit(1)
	}
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() { <-sigCh; ctrl.QuitApplication() }()
	if headless {
		<-ctrl.quitCh
		return
	}
	if err := ctrl.overlay.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "MeowPet 桌面悬浮窗运行失败: %v\n", err)
		os.Exit(1)
	}
}
