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
	PrioIdle, PrioCare, PrioDone, PrioWorking, PrioError, PrioAttention CompanionPriority = 0, 1, 2, 3, 4, 5
	ttlThinking, ttlWorking, ttlDone, ttlError, ttlAttention, ttlCare                     = 45 * time.Second, 90 * time.Second, 4 * time.Second, 12 * time.Second, 15 * time.Minute, 8 * time.Second
	chimeDebounceDur, defaultRiskyDelay, careSlotKey                                      = 10 * time.Second, 3 * time.Second, "__care__"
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
	sourceKey, clientID, rawSource, summary string
	ev                                      PetEvent
	dueAt                                   time.Time
}
type CompanionHub struct {
	mu                    sync.Mutex
	nowFn                 func() time.Time
	riskyDelay            time.Duration
	slots                 map[string]*AgentSessionSlot
	pendingRisky          map[string]pendingRiskyGate
	seq, lastFrontAttnRev uint64
	lastClientSource      string
	lastChimeAt           time.Time
	lastSnap              CompanionSnapshot
}

func iff[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
func NewCompanionHub() *CompanionHub {
	return &CompanionHub{nowFn: time.Now, riskyDelay: defaultRiskyDelay, slots: map[string]*AgentSessionSlot{}, pendingRisky: map[string]pendingRiskyGate{}, lastClientSource: "standalone", lastSnap: CompanionSnapshot{Status: "IDLE", Badge: "待命", ClientSource: "standalone"}}
}
func (h *CompanionHub) SetClock(nowFn func() time.Time, riskyDelay time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nowFn, h.riskyDelay = iff(nowFn != nil, nowFn, h.nowFn), iff(riskyDelay > 0, riskyDelay, h.riskyDelay)
}
func (h *CompanionHub) Now() time.Time              { h.mu.Lock(); defer h.mu.Unlock(); return h.nowFn() }
func (h *CompanionHub) Snapshot() CompanionSnapshot { h.mu.Lock(); defer h.mu.Unlock(); return h.lastSnap }
func (h *CompanionHub) unchangedLocked() (CompanionSnapshot, time.Time, bool) {
	s := h.lastSnap
	s.ShouldChime = false
	return s, h.nextDeadlineLocked(), false
}
func resetSlotIdle(s *AgentSessionSlot, dismissed bool) {
	s.Priority, s.Status, s.Badge, s.AlertLevel, s.SpeechTitle, s.SpeechText, s.ThinkingText, s.Dismissed, s.ExpiresAt = PrioIdle, "IDLE", "待命", "normal", "", "", "", dismissed, time.Time{}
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
	now, rawSrc := h.nowFn(), strings.TrimSpace(ev.Source)
	h.expireLocked(now)
	h.lastClientSource = firstNonEmpty(rawSrc, h.lastClientSource)
	clientID, sid := normalizeCompanionClientID(rawSrc), strings.TrimSpace(ev.SessionID)
	sourceKey, evLow := iff(sid != "", clientID+":"+sid, clientID), strings.ToLower(strings.TrimSpace(ev.Event))
	isDoneHook := isCompletionHookEvent(evLow)
	if isDoneHook {
		delete(h.pendingRisky, sourceKey)
	}
	isAttn, alertLvl := classifyProtocolAttention(ev)
	if !isAttn && (evLow == "beforeshellexecution" || evLow == "beforemcpexecution") {
		if cmd := extractCommandFromEvent(ev); isHighRiskCommand(cmd) {
			sum := strings.TrimSpace(ev.Text)
			h.pendingRisky[sourceKey] = pendingRiskyGate{sourceKey, clientID, firstNonEmpty(rawSrc, clientID), iff(sum == "" || sum == "在跑命令…", "请求执行："+clipCompanionRunes(cmd, 32), sum), ev, now.Add(h.riskyDelay)}
		}
	}
	slot := h.ensureSlotLocked(sourceKey, clientID, rawSrc)
	slot.HostPID = iff(ev.HostPID > 0, ev.HostPID, slot.HostPID)
	slot.HostBundleID, slot.TermProgram = firstNonEmpty(strings.TrimSpace(ev.HostBundleID), slot.HostBundleID), firstNonEmpty(strings.TrimSpace(ev.TermProgram), slot.TermProgram)
	if isAttn {
		delete(h.pendingRisky, sourceKey)
		h.applyAttentionLocked(slot, ev, alertLvl, "", now)
		return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
	}
	hasExplicitSt := strings.TrimSpace(ev.Status) != ""
	normSt, autoText := mapToolAndEventToCompanion(ev.Event, ev.ToolName, ev.Text)
	normSt = iff(hasExplicitSt, normalizeStatus(ev.Status), normSt)
	if slot.Priority == PrioAttention && !slot.Dismissed && !(isDoneHook || (hasExplicitSt && normSt != "ATTENTION") || evLow == "pretooluse" || evLow == "preinvocation" || evLow == "userpromptsubmit") {
		return h.unchangedLocked()
	}
	h.seq++
	slot.Dismissed, slot.UpdatedAt, slot.EventSeq, slot.AlertLevel, slot.SpeechTitle = false, now, h.seq, "normal", ""
	effText, explicitBadge, th := firstNonEmpty(strings.TrimSpace(ev.Text), autoText), strings.TrimSpace(ev.Badge), strings.TrimSpace(ev.ThinkingText)
	if normSt == "IDLE" || normSt == "WAITING" {
		if !hasExplicitSt && !isDoneHook && evLow != "sessionstart" && (effText != "" || explicitBadge != "") {
			if slot.Priority <= PrioIdle {
				slot.Status, slot.Priority, slot.EnteredAt = "IDLE", PrioDone, now
			}
			slot.Badge, slot.ExpiresAt = firstNonEmpty(explicitBadge, slot.Badge, "待命"), now.Add(ttlCare)
			slot.SpeechText, slot.ThinkingText = firstNonEmpty(clipCompanionRunes(effText, 120), slot.SpeechText), firstNonEmpty(clipCompanionRunes(th, 120), slot.ThinkingText)
		} else {
			resetSlotIdle(slot, false)
			slot.Status, slot.Badge = firstNonEmpty(normSt, "IDLE"), firstNonEmpty(explicitBadge, defaultBadgeForStatus(firstNonEmpty(normSt, "IDLE")))
		}
		return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
	}
	newPrio, ttl := priorityAndTTLForStatus(normSt)
	slot.EnteredAt = iff(slot.Priority != newPrio, now, slot.EnteredAt)
	slot.Status, slot.Priority, slot.Badge, slot.ExpiresAt = normSt, newPrio, firstNonEmpty(explicitBadge, defaultBadgeForStatus(normSt)), now.Add(ttl)
	slot.SpeechText = iff(effText != "", clipCompanionRunes(effText, 120), iff(normSt == "DONE" && slot.SpeechText == "", "已完成当前步骤", slot.SpeechText))
	slot.ThinkingText = iff(th != "" || !hasExplicitSt, clipCompanionRunes(th, 120), slot.ThinkingText)
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}
func (h *CompanionHub) PushCare(text string, showSpeechBubble bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now, msg := h.nowFn(), strings.TrimSpace(text)
	h.expireLocked(now)
	if msg == "" || !showSpeechBubble {
		return h.unchangedLocked()
	}
	h.seq++
	h.slots[careSlotKey] = &AgentSessionSlot{SourceKey: careSlotKey, ClientID: "care", RawSource: h.lastClientSource, Status: "IDLE", Priority: PrioCare, AlertLevel: "normal", Badge: "待命", SpeechText: msg, EnteredAt: now, UpdatedAt: now, ExpiresAt: now.Add(ttlCare), EventSeq: h.seq}
	return h.recomputeLocked(now, false), h.nextDeadlineLocked(), true
}
func (h *CompanionHub) ClearCare() (CompanionSnapshot, time.Time) { h.mu.Lock(); defer h.mu.Unlock(); delete(h.slots, careSlotKey); return h.recomputeLocked(h.nowFn(), false), h.nextDeadlineLocked() }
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
	now, expired, promoted := iff(now.IsZero(), h.nowFn(), now), false, false
	expired = h.expireLocked(now)
	for k, g := range h.pendingRisky {
		if !now.Before(g.dueAt) {
			delete(h.pendingRisky, k)
			if companionEnabled {
				h.applyAttentionLocked(h.ensureSlotLocked(g.sourceKey, g.clientID, g.rawSource), g.ev, "terracotta", g.summary, now)
				promoted = true
			}
		}
	}
	if !expired && !promoted {
		return h.unchangedLocked()
	}
	h.seq += iff[uint64](expired && !promoted, 1, 0)
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}
func (h *CompanionHub) applyAttentionLocked(slot *AgentSessionSlot, ev PetEvent, alertLvl, overrideSum string, now time.Time) {
	wasActive := slot.Priority == PrioAttention && !slot.Dismissed && (slot.ExpiresAt.IsZero() || now.Before(slot.ExpiresAt))
	h.seq++
	slot.EnteredAt = iff(!wasActive, now, slot.EnteredAt)
	slot.EventSeq = iff(!wasActive || (alertLvl == "terracotta" && slot.AlertLevel != "terracotta"), h.seq, slot.EventSeq)
	slot.AlertLevel = iff(alertLvl == "terracotta" || (wasActive && slot.AlertLevel == "terracotta"), "terracotta", "amber")
	slot.UpdatedAt, slot.Dismissed, slot.Status, slot.Priority = now, false, "ATTENTION", PrioAttention
	slot.Badge, slot.SpeechTitle = firstNonEmpty(strings.TrimSpace(ev.Badge), "待确认"), companionClientTitle(slot.ClientID)+" · 待确认"
	cmd, tn := extractCommandFromEvent(ev), strings.TrimSpace(ev.ToolName)
	sum := firstNonEmpty(overrideSum, strings.TrimSpace(ev.Text), iff(cmd != "", "请求执行："+clipCompanionRunes(cmd, 32), ""), iff(tn != "", "等待授权工具："+clipCompanionRunes(tn, 24), ""), "等待你在终端或编辑器中确认操作")
	slot.SpeechText, slot.ThinkingText, slot.ExpiresAt = clipCompanionRunes(sum, 120), strings.TrimSpace(ev.ThinkingText), now.Add(ttlAttention)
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
		return iff((list[i].AlertLevel == "terracotta") != (list[j].AlertLevel == "terracotta"), list[i].AlertLevel == "terracotta", iff(!list[i].EnteredAt.Equal(list[j].EnteredAt), list[i].EnteredAt.Before(list[j].EnteredAt), list[i].EventSeq < list[j].EventSeq))
	})
	return list
}
func (h *CompanionHub) recomputeLocked(now time.Time, soundEnabled bool) CompanionSnapshot {
	activeCnt, defSrc := 0, firstNonEmpty(h.lastClientSource, "standalone")
	for k, s := range h.slots {
		activeCnt += iff(k != careSlotKey && s.Priority >= PrioDone, 1, 0)
	}
	if pending := h.pendingAttentionLocked(now); len(pending) > 0 {
		head, chime := pending[0], false
		if head.EventSeq != h.lastFrontAttnRev {
			h.lastFrontAttnRev = head.EventSeq
			chime = soundEnabled && (h.lastChimeAt.IsZero() || now.Sub(h.lastChimeAt) >= chimeDebounceDur)
			h.lastChimeAt = iff(chime, now, h.lastChimeAt)
		}
		h.lastSnap = CompanionSnapshot{Status: "ATTENTION", Badge: firstNonEmpty(head.Badge, "待确认"), ThinkingText: head.ThinkingText, SpeechText: head.SpeechText, ClientSource: firstNonEmpty(head.RawSource, defSrc), EventSeq: max(h.seq, head.EventSeq), ShouldChime: chime, ActiveSessions: activeCnt, Attention: AttentionCardState{Visible: true, Revision: head.EventSeq, SourceKey: head.SourceKey, ClientID: head.ClientID, AlertLevel: head.AlertLevel, Title: head.SpeechTitle, Summary: head.SpeechText, QueueExtra: len(pending) - 1, TargetPID: head.HostPID, TargetBundleID: head.HostBundleID, TermProgram: head.TermProgram, ExpiresAt: head.ExpiresAt}}
		return h.lastSnap
	}
	h.lastFrontAttnRev = 0
	var win *AgentSessionSlot
	for _, s := range h.slots {
		if s.Priority > PrioIdle && (win == nil || s.Priority > win.Priority || (s.Priority == win.Priority && (s.UpdatedAt.After(win.UpdatedAt) || (s.UpdatedAt.Equal(win.UpdatedAt) && s.EventSeq > win.EventSeq)))) {
			win = s
		}
	}
	if win == nil {
		h.lastSnap = CompanionSnapshot{Status: "IDLE", Badge: "待命", ClientSource: defSrc, EventSeq: h.seq, ActiveSessions: activeCnt}
		return h.lastSnap
	}
	h.lastSnap = CompanionSnapshot{Status: win.Status, Badge: firstNonEmpty(win.Badge, defaultBadgeForStatus(win.Status)), ThinkingText: win.ThinkingText, SpeechText: win.SpeechText, ClientSource: iff(win.SourceKey == careSlotKey || win.RawSource == "", defSrc, win.RawSource), EventSeq: max(h.seq, win.EventSeq), ActiveSessions: activeCnt}
	return h.lastSnap
}
func (h *CompanionHub) nextDeadlineLocked() time.Time {
	var earliest time.Time
	pick := func(t time.Time) { earliest = iff(!t.IsZero() && (earliest.IsZero() || t.Before(earliest)), t, earliest) }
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
	return evLow != "" && strings.Contains("|posttooluse|posttoolusefailure|aftershellexecution|aftermcpexecution|postinvocation|stop|sessionend|", "|"+evLow+"|")
}
func normalizeCompanionClientID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	return iff(s == "", "hook", iff(s == "claude" || s == "claude_code" || s == "claude code", "claude-code", strings.ReplaceAll(s, " ", "-")))
}
func companionClientTitle(clientID string) string {
	if spec, ok := LookupAgentSpec(clientID); ok {
		return spec.DisplayName
	}
	s := strings.TrimSpace(clientID)
	return iff(s != "" && s != "hook" && s != "mcp", s, "AI 助手")
}
func classifyProtocolAttention(ev PetEvent) (bool, string) {
	evName, nt, st := strings.TrimSpace(ev.Event), strings.TrimSpace(ev.NotificationType), strings.ToUpper(strings.TrimSpace(ev.Status))
	if !(strings.EqualFold(evName, "PermissionRequest") || (strings.EqualFold(evName, "Notification") && strings.EqualFold(nt, "permission_prompt")) || st == "ATTENTION" || st == "WAITING_USER" || st == "APPROVAL_REQUIRED") {
		return false, ""
	}
	return true, iff(strings.EqualFold(strings.TrimSpace(ev.AlertLevel), "terracotta") || isHighRiskCommand(extractCommandFromEvent(ev)), "terracotta", "amber")
}
func extractCommandFromEvent(ev PetEvent) string {
	var m map[string]string
	_ = json.Unmarshal(ev.ToolArgs, &m)
	return firstNonEmpty(strings.TrimSpace(m["command"]), strings.TrimSpace(m["cmd"]), strings.TrimSpace(m["commandLine"]), strings.TrimSpace(m["CommandLine"]))
}
func isHighRiskCommand(raw string) bool {
	return containsAnySub(strings.ToLower(strings.TrimSpace(raw)), "rm -rf", "rm -fr", "rm -r /", "sudo ", "sudo\t", "git push --force", "git push -f", "git reset --hard", "git clean -fd", "git branch -d", "chmod ", "chown ", "mkfs", "dd if=", "del /s", "rmdir /s", "remove-item -recurse", "> /etc/", ">> /etc/", "/system/", "c:\\windows\\")
}
func mapToolAndEventToCompanion(evName, toolName, explicitText string) (string, string) {
	tn, evLow, txt := strings.ToLower(strings.TrimSpace(toolName)), strings.ToLower(strings.TrimSpace(evName)), strings.TrimSpace(explicitText)
	if evLow == "posttoolusefailure" {
		return "ERROR", "工具执行遇到异常"
	}
	if evLow == "stop" || evLow == "postinvocation" || evLow == "sessionend" || evLow == "sessionstart" {
		return iff(evLow != "sessionstart" && txt != "", "DONE", "IDLE"), iff(evLow != "sessionstart", txt, "")
	}
	if tn != "" {
		if containsAnySub(tn, "read", "grep", "glob", "view_file", "find_by_name", "list_dir", "search") {
			return "READING", "在看代码…"
		}
		isCode := containsAnySub(tn, "edit", "write", "replace_file", "patch")
		return iff(isCode, "CODING", "WORKING"), iff(isCode, "在改代码…", "在跑命令…")
	}
	isThink, isPre := evLow == "preinvocation" || evLow == "userpromptsubmit", evLow == "beforeshellexecution" || evLow == "beforemcpexecution" || evLow == "pretooluse"
	isPost := evLow == "posttooluse" || evLow == "aftershellexecution" || evLow == "aftermcpexecution"
	return iff(isThink, "THINKING", iff(isPre || isPost, "WORKING", "IDLE")), iff(isThink, "正在整理思路…", iff(isPre, "在跑命令…", ""))
}
func priorityAndTTLForStatus(st string) (CompanionPriority, time.Duration) {
	p := map[string]CompanionPriority{"ATTENTION": PrioAttention, "ERROR": PrioError, "THINKING": PrioWorking, "READING": PrioWorking, "CODING": PrioWorking, "WORKING": PrioWorking, "DONE": PrioDone}[st]
	d := map[string]time.Duration{"ATTENTION": ttlAttention, "ERROR": ttlError, "THINKING": ttlThinking, "READING": ttlWorking, "CODING": ttlWorking, "WORKING": ttlWorking, "DONE": ttlDone}[st]
	return p, d
}
func clipCompanionRunes(s string, maxLen int) string {
	if r := []rune(strings.TrimSpace(s)); maxLen <= 0 || len(r) <= maxLen {
		return string(r)
	} else {
		return string(r[:maxLen-1]) + "…"
	}
}
