package main

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
)

type CompanionPriority uint8

const (
	PrioIdle CompanionPriority = iota
	PrioCare
	PrioDone
	PrioWorking
	PrioError
	PrioAttention
)

const (
	ttlThinking       = 45 * time.Second
	ttlWorking        = 90 * time.Second
	ttlDone           = 4 * time.Second
	ttlError          = 12 * time.Second
	ttlAttention      = 15 * time.Minute
	ttlCare           = 8 * time.Second
	chimeDebounceDur  = 10 * time.Second
	defaultRiskyDelay = 3 * time.Second
	careSlotKey       = "__care__"
)

type AgentSessionSlot struct {
	SourceKey, ClientID, RawSource, HostBundleID, TermProgram        string
	Status, AlertLevel, Badge, SpeechTitle, SpeechText, ThinkingText string
	HostPID                                                          int
	Priority                                                         CompanionPriority
	EnteredAt, UpdatedAt, ExpiresAt                                  time.Time
	EventSeq                                                         uint64
	Dismissed                                                        bool
}

type AttentionCardState struct {
	Visible        bool      `json:"visible"`
	Revision       uint64    `json:"revision"`
	SourceKey      string    `json:"sourceKey,omitempty"`
	ClientID       string    `json:"clientId,omitempty"`
	AlertLevel     string    `json:"alertLevel,omitempty"`
	Title          string    `json:"title,omitempty"`
	Summary        string    `json:"summary,omitempty"`
	QueueExtra     int       `json:"queueExtra,omitempty"`
	TargetPID      int       `json:"targetPid,omitempty"`
	TargetBundleID string    `json:"targetBundleId,omitempty"`
	TermProgram    string    `json:"termProgram,omitempty"`
	ExpiresAt      time.Time `json:"expiresAt,omitempty"`
}

type CompanionSnapshot struct {
	Status         string             `json:"status"`
	Badge          string             `json:"badge,omitempty"`
	ThinkingText   string             `json:"thinkingText,omitempty"`
	SpeechText     string             `json:"speechText,omitempty"`
	ClientSource   string             `json:"clientSource"`
	EventSeq       uint64             `json:"eventSeq"`
	Attention      AttentionCardState `json:"attention"`
	ShouldChime    bool               `json:"shouldChime,omitempty"`
	ActiveSessions int                `json:"activeSessions"`
}

type pendingRiskyGate struct {
	sourceKey string
	clientID  string
	rawSource string
	summary   string
	ev        PetEvent
	dueAt     time.Time
}

type CompanionHub struct {
	mu               sync.Mutex
	nowFn            func() time.Time
	riskyDelay       time.Duration
	slots            map[string]*AgentSessionSlot
	pendingRisky     map[string]pendingRiskyGate
	seq              uint64
	lastFrontAttnRev uint64
	lastClientSource string
	lastChimeAt      time.Time
	lastSnap         CompanionSnapshot
}

func NewCompanionHub() *CompanionHub {
	return &CompanionHub{
		nowFn:            time.Now,
		riskyDelay:       defaultRiskyDelay,
		slots:            map[string]*AgentSessionSlot{},
		pendingRisky:     map[string]pendingRiskyGate{},
		lastClientSource: "standalone",
		lastSnap: CompanionSnapshot{
			Status:       "IDLE",
			Badge:        "待命",
			ClientSource: "standalone",
		},
	}
}

func (h *CompanionHub) SetClock(nowFn func() time.Time, riskyDelay time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if nowFn != nil {
		h.nowFn = nowFn
	}
	if riskyDelay > 0 {
		h.riskyDelay = riskyDelay
	}
}

func (h *CompanionHub) Now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.nowFn()
}

func (h *CompanionHub) Snapshot() CompanionSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastSnap
}

func (h *CompanionHub) unchangedLocked() (CompanionSnapshot, time.Time, bool) {
	s := h.lastSnap
	s.ShouldChime = false
	return s, h.nextDeadlineLocked(), false
}

func resetSlotIdle(s *AgentSessionSlot, dismissed bool) {
	s.Priority = PrioIdle
	s.Status = "IDLE"
	s.Badge = "待命"
	s.AlertLevel = "normal"
	s.SpeechTitle = ""
	s.SpeechText = ""
	s.ThinkingText = ""
	s.Dismissed = dismissed
	s.ExpiresAt = time.Time{}
}

func (h *CompanionHub) ensureSlotLocked(key, cid, raw string) *AgentSessionSlot {
	if h.slots[key] == nil {
		h.slots[key] = &AgentSessionSlot{SourceKey: key, ClientID: cid}
	}
	h.slots[key].RawSource = firstNonEmpty(raw, h.slots[key].RawSource, h.lastClientSource)
	return h.slots[key]
}

func (h *CompanionHub) IngestEvent(ev PetEvent, companionEnabled, soundEnabled bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !companionEnabled {
		return h.unchangedLocked()
	}
	now := h.nowFn()
	rawSrc := strings.TrimSpace(ev.Source)
	h.expireLocked(now)
	h.lastClientSource = firstNonEmpty(rawSrc, h.lastClientSource)
	clientID := normalizeCompanionClientID(rawSrc)
	sid := strings.TrimSpace(ev.SessionID)
	sourceKey := clientID
	if sid != "" {
		sourceKey = clientID + ":" + sid
	}
	evLow := strings.ToLower(strings.TrimSpace(ev.Event))
	isDoneHook := isCompletionHookEvent(evLow)
	if isDoneHook {
		delete(h.pendingRisky, sourceKey)
	}
	isAttn, alertLvl := classifyProtocolAttention(ev)
	if !isAttn && (evLow == "beforeshellexecution" || evLow == "beforemcpexecution") {
		if cmd := extractCommandFromEvent(ev); isHighRiskCommand(cmd) {
			sum := strings.TrimSpace(ev.Text)
			if sum == "" || sum == "在跑命令…" {
				sum = "请求执行：" + clipCompanionRunes(cmd, 32)
			}
			h.pendingRisky[sourceKey] = pendingRiskyGate{
				sourceKey: sourceKey,
				clientID:  clientID,
				rawSource: firstNonEmpty(rawSrc, clientID),
				summary:   sum,
				ev:        ev,
				dueAt:     now.Add(h.riskyDelay),
			}
		}
	}
	slot := h.ensureSlotLocked(sourceKey, clientID, rawSrc)
	if ev.HostPID > 0 {
		slot.HostPID = ev.HostPID
	}
	slot.HostBundleID = firstNonEmpty(strings.TrimSpace(ev.HostBundleID), slot.HostBundleID)
	slot.TermProgram = firstNonEmpty(strings.TrimSpace(ev.TermProgram), slot.TermProgram)
	if isAttn {
		delete(h.pendingRisky, sourceKey)
		h.applyAttentionLocked(slot, ev, alertLvl, "", now)
		return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
	}
	hasExplicitSt := strings.TrimSpace(ev.Status) != ""
	normSt, autoText := mapToolAndEventToCompanion(ev.Event, ev.ToolName, ev.Text)
	if hasExplicitSt {
		normSt = normalizeStatus(ev.Status)
	}
	canClearAttn := isDoneHook ||
		(hasExplicitSt && normSt != "ATTENTION") ||
		evLow == "pretooluse" ||
		evLow == "preinvocation" ||
		evLow == "userpromptsubmit"
	if slot.Priority == PrioAttention && !slot.Dismissed && !canClearAttn {
		return h.unchangedLocked()
	}
	h.seq++
	slot.Dismissed = false
	slot.UpdatedAt = now
	slot.EventSeq = h.seq
	slot.AlertLevel = "normal"
	slot.SpeechTitle = ""
	effText := firstNonEmpty(strings.TrimSpace(ev.Text), autoText)
	explicitBadge := strings.TrimSpace(ev.Badge)
	th := strings.TrimSpace(ev.ThinkingText)
	if normSt == "IDLE" || normSt == "WAITING" {
		if !hasExplicitSt && !isDoneHook && evLow != "sessionstart" && (effText != "" || explicitBadge != "") {
			if slot.Priority <= PrioIdle {
				slot.Status = "IDLE"
				slot.Priority = PrioDone
				slot.EnteredAt = now
			}
			slot.Badge = firstNonEmpty(explicitBadge, slot.Badge, "待命")
			slot.ExpiresAt = now.Add(ttlCare)
			slot.SpeechText = firstNonEmpty(clipCompanionRunes(effText, 120), slot.SpeechText)
			slot.ThinkingText = firstNonEmpty(clipCompanionRunes(th, 120), slot.ThinkingText)
		} else {
			resetSlotIdle(slot, false)
			resolvedSt := firstNonEmpty(normSt, "IDLE")
			slot.Status = resolvedSt
			slot.Badge = firstNonEmpty(explicitBadge, defaultBadgeForStatus(resolvedSt))
		}
		return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
	}
	newPrio, ttl := priorityAndTTLForStatus(normSt)
	if slot.Priority != newPrio {
		slot.EnteredAt = now
	}
	slot.Status = normSt
	slot.Priority = newPrio
	slot.Badge = firstNonEmpty(explicitBadge, defaultBadgeForStatus(normSt))
	slot.ExpiresAt = now.Add(ttl)
	if effText != "" {
		slot.SpeechText = clipCompanionRunes(effText, 120)
	} else if normSt == "DONE" && slot.SpeechText == "" {
		slot.SpeechText = "已完成当前步骤"
	}
	if th != "" || !hasExplicitSt {
		slot.ThinkingText = clipCompanionRunes(th, 120)
	}
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}

func (h *CompanionHub) PushCare(text string, showSpeechBubble bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.nowFn()
	msg := strings.TrimSpace(text)
	h.expireLocked(now)
	if msg == "" || !showSpeechBubble {
		return h.unchangedLocked()
	}
	h.seq++
	h.slots[careSlotKey] = &AgentSessionSlot{
		SourceKey:  careSlotKey,
		ClientID:   "care",
		RawSource:  h.lastClientSource,
		Status:     "IDLE",
		Priority:   PrioCare,
		AlertLevel: "normal",
		Badge:      "待命",
		SpeechText: msg,
		EnteredAt:  now,
		UpdatedAt:  now,
		ExpiresAt:  now.Add(ttlCare),
		EventSeq:   h.seq,
	}
	return h.recomputeLocked(now, false), h.nextDeadlineLocked(), true
}

func (h *CompanionHub) MuteExternal(soundEnabled bool) (CompanionSnapshot, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	clear(h.pendingRisky)
	for k, s := range h.slots {
		if k != careSlotKey && s.Priority > PrioIdle {
			resetSlotIdle(s, false)
		}
	}
	h.seq++
	return h.recomputeLocked(h.nowFn(), soundEnabled), h.nextDeadlineLocked()
}

func (h *CompanionHub) DismissAttention(revision uint64, soundEnabled bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.nowFn()
	h.expireLocked(now)
	pending := h.pendingAttentionLocked(now)
	var target *AgentSessionSlot
	for _, s := range pending {
		if target == nil && (revision == 0 || s.EventSeq == revision) {
			target = s
		}
	}
	for _, s := range h.slots {
		if target == nil && len(pending) == 0 && s.Priority == PrioError && (revision == 0 || s.EventSeq == revision) {
			target = s
		}
	}
	if target == nil {
		return h.unchangedLocked()
	}
	wasHead := len(pending) > 0 && target == pending[0]
	resetSlotIdle(target, len(pending) > 0)
	h.seq++
	if rem := h.pendingAttentionLocked(now); len(rem) > 0 && wasHead {
		rem[0].EventSeq = h.seq
	}
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}

func (h *CompanionHub) Advance(now time.Time, companionEnabled, soundEnabled bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.IsZero() {
		now = h.nowFn()
	}
	expired := h.expireLocked(now)
	promoted := false
	for k, g := range h.pendingRisky {
		if !now.Before(g.dueAt) {
			delete(h.pendingRisky, k)
			if companionEnabled {
				slot := h.ensureSlotLocked(g.sourceKey, g.clientID, g.rawSource)
				h.applyAttentionLocked(slot, g.ev, "terracotta", g.summary, now)
				promoted = true
			}
		}
	}
	if !expired && !promoted {
		return h.unchangedLocked()
	}
	if expired && !promoted {
		h.seq++
	}
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}

func (h *CompanionHub) applyAttentionLocked(slot *AgentSessionSlot, ev PetEvent, alertLvl, overrideSum string, now time.Time) {
	wasActive := slot.Priority == PrioAttention && !slot.Dismissed && (slot.ExpiresAt.IsZero() || now.Before(slot.ExpiresAt))
	h.seq++
	if !wasActive {
		slot.EnteredAt = now
	}
	if !wasActive || (alertLvl == "terracotta" && slot.AlertLevel != "terracotta") {
		slot.EventSeq = h.seq
	}
	if alertLvl == "terracotta" || (wasActive && slot.AlertLevel == "terracotta") {
		slot.AlertLevel = "terracotta"
	} else {
		slot.AlertLevel = "amber"
	}
	slot.UpdatedAt = now
	slot.Dismissed = false
	slot.Status = "ATTENTION"
	slot.Priority = PrioAttention
	slot.Badge = firstNonEmpty(strings.TrimSpace(ev.Badge), "待确认")
	slot.SpeechTitle = companionClientTitle(slot.ClientID) + " · 待确认"
	cmd := extractCommandFromEvent(ev)
	tn := strings.TrimSpace(ev.ToolName)
	cmdHint := ""
	if cmd != "" {
		cmdHint = "请求执行：" + clipCompanionRunes(cmd, 32)
	}
	toolHint := ""
	if tn != "" {
		toolHint = "等待授权工具：" + clipCompanionRunes(tn, 24)
	}
	sum := firstNonEmpty(
		overrideSum,
		strings.TrimSpace(ev.Text),
		cmdHint,
		toolHint,
		"等待你在终端或编辑器中确认操作",
	)
	slot.SpeechText = clipCompanionRunes(sum, 120)
	slot.ThinkingText = strings.TrimSpace(ev.ThinkingText)
	slot.ExpiresAt = now.Add(ttlAttention)
}

func (h *CompanionHub) expireLocked(now time.Time) bool {
	changed := false
	for _, s := range h.slots {
		if s.Priority > PrioIdle && !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt) {
			resetSlotIdle(s, false)
			changed = true
		}
	}
	return changed
}

func (h *CompanionHub) pendingAttentionLocked(now time.Time) []*AgentSessionSlot {
	var list []*AgentSessionSlot
	for _, s := range h.slots {
		if s.Priority == PrioAttention && !s.Dismissed && (s.ExpiresAt.IsZero() || now.Before(s.ExpiresAt)) {
			list = append(list, s)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		iTerra := list[i].AlertLevel == "terracotta"
		jTerra := list[j].AlertLevel == "terracotta"
		if iTerra != jTerra {
			return iTerra
		}
		if !list[i].EnteredAt.Equal(list[j].EnteredAt) {
			return list[i].EnteredAt.Before(list[j].EnteredAt)
		}
		return list[i].EventSeq < list[j].EventSeq
	})
	return list
}

func (h *CompanionHub) recomputeLocked(now time.Time, soundEnabled bool) CompanionSnapshot {
	activeCnt := 0
	defSrc := firstNonEmpty(h.lastClientSource, "standalone")
	for k, s := range h.slots {
		if k != careSlotKey && s.Priority >= PrioDone {
			activeCnt++
		}
	}
	if pending := h.pendingAttentionLocked(now); len(pending) > 0 {
		head := pending[0]
		chime := false
		if head.EventSeq != h.lastFrontAttnRev {
			h.lastFrontAttnRev = head.EventSeq
			chime = soundEnabled && (h.lastChimeAt.IsZero() || now.Sub(h.lastChimeAt) >= chimeDebounceDur)
			if chime {
				h.lastChimeAt = now
			}
		}
		h.lastSnap = CompanionSnapshot{
			Status:         "ATTENTION",
			Badge:          firstNonEmpty(head.Badge, "待确认"),
			ThinkingText:   head.ThinkingText,
			SpeechText:     head.SpeechText,
			ClientSource:   firstNonEmpty(head.RawSource, defSrc),
			EventSeq:       max(h.seq, head.EventSeq),
			ShouldChime:    chime,
			ActiveSessions: activeCnt,
			Attention: AttentionCardState{
				Visible:        true,
				Revision:       head.EventSeq,
				SourceKey:      head.SourceKey,
				ClientID:       head.ClientID,
				AlertLevel:     head.AlertLevel,
				Title:          head.SpeechTitle,
				Summary:        head.SpeechText,
				QueueExtra:     len(pending) - 1,
				TargetPID:      head.HostPID,
				TargetBundleID: head.HostBundleID,
				TermProgram:    head.TermProgram,
				ExpiresAt:      head.ExpiresAt,
			},
		}
		return h.lastSnap
	}
	h.lastFrontAttnRev = 0
	var win *AgentSessionSlot
	for _, s := range h.slots {
		if s.Priority <= PrioIdle {
			continue
		}
		if win == nil || s.Priority > win.Priority {
			win = s
			continue
		}
		if s.Priority == win.Priority {
			if s.UpdatedAt.After(win.UpdatedAt) || (s.UpdatedAt.Equal(win.UpdatedAt) && s.EventSeq > win.EventSeq) {
				win = s
			}
		}
	}
	if win == nil {
		h.lastSnap = CompanionSnapshot{
			Status:         "IDLE",
			Badge:          "待命",
			ClientSource:   defSrc,
			EventSeq:       h.seq,
			ActiveSessions: activeCnt,
		}
		return h.lastSnap
	}
	clientSrc := win.RawSource
	if win.SourceKey == careSlotKey || clientSrc == "" {
		clientSrc = defSrc
	}
	h.lastSnap = CompanionSnapshot{
		Status:         win.Status,
		Badge:          firstNonEmpty(win.Badge, defaultBadgeForStatus(win.Status)),
		ThinkingText:   win.ThinkingText,
		SpeechText:     win.SpeechText,
		ClientSource:   clientSrc,
		EventSeq:       max(h.seq, win.EventSeq),
		ActiveSessions: activeCnt,
	}
	return h.lastSnap
}

func (h *CompanionHub) nextDeadlineLocked() time.Time {
	var earliest time.Time
	pick := func(t time.Time) {
		if !t.IsZero() && (earliest.IsZero() || t.Before(earliest)) {
			earliest = t
		}
	}
	for _, s := range h.slots {
		if s.Priority > PrioIdle {
			pick(s.ExpiresAt)
		}
	}
	for _, g := range h.pendingRisky {
		pick(g.dueAt)
	}
	return earliest
}

func containsAnySub(s string, subs ...string) bool {
	for _, p := range subs {
		if s != "" && (strings.Contains(s, p) || s == strings.TrimSpace(p)) {
			return true
		}
	}
	return false
}

func isCompletionHookEvent(evLow string) bool {
	if evLow == "" {
		return false
	}
	const doneHooks = "|posttooluse|posttoolusefailure|aftershellexecution|aftermcpexecution|postinvocation|stop|sessionend|"
	return strings.Contains(doneHooks, "|"+evLow+"|")
}

func normalizeCompanionClientID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "hook"
	}
	if s == "claude" || s == "claude_code" || s == "claude code" {
		return "claude-code"
	}
	return strings.ReplaceAll(s, " ", "-")
}

func companionClientTitle(clientID string) string {
	if spec, ok := LookupAgentSpec(clientID); ok {
		return spec.DisplayName
	}
	s := strings.TrimSpace(clientID)
	if s != "" && s != "hook" && s != "mcp" {
		return s
	}
	return "AI 助手"
}

func classifyProtocolAttention(ev PetEvent) (bool, string) {
	evName := strings.TrimSpace(ev.Event)
	nt := strings.TrimSpace(ev.NotificationType)
	st := strings.ToUpper(strings.TrimSpace(ev.Status))
	isPerm := strings.EqualFold(evName, "PermissionRequest") ||
		(strings.EqualFold(evName, "Notification") && strings.EqualFold(nt, "permission_prompt")) ||
		st == "ATTENTION" ||
		st == "WAITING_USER" ||
		st == "APPROVAL_REQUIRED"
	if !isPerm {
		return false, ""
	}
	if strings.EqualFold(strings.TrimSpace(ev.AlertLevel), "terracotta") || isHighRiskCommand(extractCommandFromEvent(ev)) {
		return true, "terracotta"
	}
	return true, "amber"
}

func extractCommandFromEvent(ev PetEvent) string {
	var m map[string]string
	_ = json.Unmarshal(ev.ToolArgs, &m)
	return firstNonEmpty(
		strings.TrimSpace(m["command"]),
		strings.TrimSpace(m["cmd"]),
		strings.TrimSpace(m["commandLine"]),
		strings.TrimSpace(m["CommandLine"]),
	)
}

func isHighRiskCommand(raw string) bool {
	norm := strings.ToLower(strings.TrimSpace(raw))
	return containsAnySub(
		norm,
		"rm -rf", "rm -fr", "rm -r /",
		"sudo ", "sudo\t",
		"git push --force", "git push -f",
		"git reset --hard", "git clean -fd", "git branch -d",
		"chmod ", "chown ", "mkfs", "dd if=",
		"del /s", "rmdir /s", "remove-item -recurse",
		"> /etc/", ">> /etc/", "/system/", "c:\\windows\\",
	)
}

func mapToolAndEventToCompanion(evName, toolName, explicitText string) (string, string) {
	tn := strings.ToLower(strings.TrimSpace(toolName))
	evLow := strings.ToLower(strings.TrimSpace(evName))
	txt := strings.TrimSpace(explicitText)
	if evLow == "posttoolusefailure" {
		return "ERROR", "工具执行遇到异常"
	}
	if evLow == "stop" || evLow == "postinvocation" || evLow == "sessionend" || evLow == "sessionstart" {
		if evLow == "sessionstart" {
			return "IDLE", ""
		}
		if txt != "" {
			return "DONE", txt
		}
		return "IDLE", txt
	}
	if tn != "" {
		if containsAnySub(tn, "read", "grep", "glob", "view_file", "find_by_name", "list_dir", "search") {
			return "READING", "在看代码…"
		}
		if containsAnySub(tn, "edit", "write", "replace_file", "patch") {
			return "CODING", "在改代码…"
		}
		return "WORKING", "在跑命令…"
	}
	if evLow == "preinvocation" || evLow == "userpromptsubmit" {
		return "THINKING", "正在整理思路…"
	}
	if evLow == "beforeshellexecution" || evLow == "beforemcpexecution" || evLow == "pretooluse" {
		return "WORKING", "在跑命令…"
	}
	if evLow == "posttooluse" || evLow == "aftershellexecution" || evLow == "aftermcpexecution" {
		return "WORKING", ""
	}
	return "IDLE", ""
}

func priorityAndTTLForStatus(st string) (CompanionPriority, time.Duration) {
	p := map[string]CompanionPriority{
		"ATTENTION": PrioAttention,
		"ERROR":     PrioError,
		"THINKING":  PrioWorking,
		"READING":   PrioWorking,
		"CODING":    PrioWorking,
		"WORKING":   PrioWorking,
		"DONE":      PrioDone,
	}[st]
	d := map[string]time.Duration{
		"ATTENTION": ttlAttention,
		"ERROR":     ttlError,
		"THINKING":  ttlThinking,
		"READING":   ttlWorking,
		"CODING":    ttlWorking,
		"WORKING":   ttlWorking,
		"DONE":      ttlDone,
	}[st]
	return p, d
}

func clipCompanionRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if maxLen <= 0 || len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen-1]) + "…"
}
