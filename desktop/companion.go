package main

import (
	"encoding/json"
	"path/filepath"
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
	SourceKey, ClientID, RawSource, HostBundleID, TermProgram                     string
	Status, AlertLevel, Badge, SpeechTitle, SpeechText, ThinkingText, AttnToolKey string
	HostPID                                                                       int
	Priority                                                                      CompanionPriority
	EnteredAt, UpdatedAt, ExpiresAt                                               time.Time
	EventSeq                                                                      uint64
	Dismissed                                                                     bool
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
	ev        PetEvent
	sourceKey string
	summary   string
	alertLvl  string
	dueAt     time.Time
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

func NewCompanionHub() *CompanionHub {
	return &CompanionHub{
		nowFn: time.Now, riskyDelay: defaultRiskyDelay,
		slots: map[string]*AgentSessionSlot{}, pendingRisky: map[string]pendingRiskyGate{},
		lastClientSource: "standalone", lastSnap: CompanionSnapshot{Status: "IDLE", Badge: "待命", ClientSource: "standalone"},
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

func (h *CompanionHub) changedLocked(now time.Time, soundEnabled bool) (CompanionSnapshot, time.Time, bool) {
	return h.recomputeLocked(now, soundEnabled), h.nextDeadlineLocked(), true
}

func resetSlotIdle(s *AgentSessionSlot, dismissed bool) {
	s.Priority, s.Status, s.Badge, s.AlertLevel = PrioIdle, "IDLE", "待命", "normal"
	s.SpeechTitle, s.SpeechText, s.ThinkingText, s.AttnToolKey = "", "", "", ""
	s.Dismissed, s.ExpiresAt = dismissed, time.Time{}
}

func slotUnexpired(s *AgentSessionSlot, now time.Time) bool {
	return s.ExpiresAt.IsZero() || now.Before(s.ExpiresAt)
}

func resolveEventSource(ev PetEvent) (rawSrc, clientID, sourceKey string) {
	rawSrc = trimStr(ev.Source)
	clientID = normalizeCompanionClientID(rawSrc)
	sourceKey = clientID
	if sid := trimStr(ev.SessionID); sid != "" {
		sourceKey = clientID + ":" + sid
	}
	return rawSrc, clientID, sourceKey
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
	rawSrc, clientID, sourceKey := resolveEventSource(ev)
	h.expireLocked(now)
	h.lastClientSource = firstNonEmpty(rawSrc, h.lastClientSource)
	evLow := lowerTrim(ev.Event)
	if inTokenSet(evLow, "|pretooluse|posttooluse|beforemcpexecution|aftermcpexecution|") &&
		strings.Contains(lowerTrim(ev.ToolName), "meow_pet_notify") {
		return h.unchangedLocked()
	}
	args := extractToolArgsMap(ev)
	toolKey := firstNonEmpty(args["toolId"], lowerTrim(ev.ToolName))
	isFreshTurn := evLow == "userpromptsubmit" || evLow == "sessionstart" ||
		(evLow == "preinvocation" && (args["invocationNum"] == "" || args["invocationNum"] == "0"))
	if sourceKey != clientID && (evLow == "userpromptsubmit" || (evLow == "preinvocation" && args["invocationNum"] == "0")) {
		if root := h.slots[clientID]; root != nil && root.Priority == PrioAttention {
			resetSlotIdle(root, false)
		}
	}
	isDoneHook := isCompletionHookEvent(evLow)
	if isFreshTurn || inTokenSet(evLow, "|stop|sessionend|postinvocation|") {
		h.clearPendingLocked(sourceKey, "")
	} else if isDoneHook {
		h.clearPendingLocked(sourceKey, toolKey)
	}
	isAttn, alertLvl := classifyProtocolAttention(ev)
	if !isAttn && inTokenSet(evLow, "|beforeshellexecution|beforemcpexecution|pretooluse|") {
		if lvl, sum := classifyDelayedApprovalGate(evLow, ev, args); lvl != "" {
			gk := sourceKey + "#" + firstNonEmpty(toolKey, "default")
			if cur, ok := h.pendingRisky[gk]; !ok || cur.alertLvl != "terracotta" || lvl == "terracotta" {
				h.pendingRisky[gk] = pendingRiskyGate{ev: ev, sourceKey: sourceKey, summary: sum, alertLvl: lvl, dueAt: now.Add(h.riskyDelay)}
			}
		}
	}
	slot := h.ensureSlotLocked(sourceKey, clientID, rawSrc)
	if ev.HostPID > 0 {
		slot.HostPID = ev.HostPID
	}
	slot.HostBundleID, slot.TermProgram = firstNonEmpty(ev.HostBundleID, slot.HostBundleID), firstNonEmpty(ev.TermProgram, slot.TermProgram)
	if isAttn {
		h.clearPendingLocked(sourceKey, toolKey)
		h.applyAttentionLocked(slot, ev, alertLvl, "", now)
		if evLow == "pretooluse" {
			slot.AttnToolKey = toolKey
		} else {
			slot.AttnToolKey = ""
		}
		return h.changedLocked(now, soundEnabled)
	}
	hasExplicitSt := trimStr(ev.Status) != ""
	normSt, autoText := mapToolAndEventToCompanion(ev.Event, ev.ToolName, ev.Text)
	if hasExplicitSt {
		normSt = normalizeStatus(ev.Status)
	}
	toolMatch := slot.AttnToolKey == "" || toolKey == "" || toolKey == slot.AttnToolKey
	canClearAttn := (hasExplicitSt && normSt != "ATTENTION") || isFreshTurn ||
		inTokenSet(evLow, "|stop|sessionend|postinvocation|") ||
		(isDoneHook && toolMatch) || (evLow == "pretooluse" && slot.AttnToolKey == "")
	if slot.Priority == PrioAttention && !slot.Dismissed && !canClearAttn {
		return h.unchangedLocked()
	}
	h.seq++
	slot.Dismissed, slot.UpdatedAt, slot.EventSeq, slot.AttnToolKey = false, now, h.seq, ""
	slot.AlertLevel, slot.SpeechTitle = "normal", ""
	effText, explicitBadge, th := firstNonEmpty(ev.Text, autoText), trimStr(ev.Badge), trimStr(ev.ThinkingText)
	if normSt == "IDLE" || normSt == "WAITING" {
		if !hasExplicitSt && !isDoneHook && evLow != "sessionstart" && (effText != "" || explicitBadge != "") {
			if slot.Priority <= PrioIdle {
				slot.Status, slot.Priority, slot.EnteredAt = "IDLE", PrioDone, now
			}
			slot.Badge, slot.ExpiresAt = firstNonEmpty(explicitBadge, slot.Badge, "待命"), now.Add(ttlCare)
			slot.SpeechText = firstNonEmpty(clipCompanionRunes(effText, 120), slot.SpeechText)
			slot.ThinkingText = firstNonEmpty(clipCompanionRunes(th, 120), slot.ThinkingText)
		} else {
			resetSlotIdle(slot, false)
			slot.Status = firstNonEmpty(normSt, "IDLE")
			slot.Badge = firstNonEmpty(explicitBadge, defaultBadgeForStatus(slot.Status))
		}
		return h.changedLocked(now, soundEnabled)
	}
	newPrio, ttl := priorityAndTTLForStatus(normSt)
	if slot.Priority != newPrio {
		slot.EnteredAt = now
	}
	slot.Status, slot.Priority, slot.ExpiresAt = normSt, newPrio, now.Add(ttl)
	slot.Badge = firstNonEmpty(explicitBadge, defaultBadgeForStatus(normSt))
	if effText != "" {
		slot.SpeechText = clipCompanionRunes(effText, 120)
	} else if normSt == "DONE" && slot.SpeechText == "" {
		slot.SpeechText = "已完成当前步骤"
	}
	if th != "" || !hasExplicitSt {
		slot.ThinkingText = clipCompanionRunes(th, 120)
	}
	return h.changedLocked(now, soundEnabled)
}

func (h *CompanionHub) PushCare(text string, showSpeechBubble bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now, msg := h.nowFn(), trimStr(text)
	h.expireLocked(now)
	if msg == "" || !showSpeechBubble {
		return h.unchangedLocked()
	}
	h.seq++
	slot := h.ensureSlotLocked(careSlotKey, "care", h.lastClientSource)
	resetSlotIdle(slot, false)
	slot.Priority, slot.SpeechText = PrioCare, msg
	slot.EnteredAt, slot.UpdatedAt, slot.ExpiresAt, slot.EventSeq = now, now, now.Add(ttlCare), h.seq
	return h.changedLocked(now, false)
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
		if revision == 0 || s.EventSeq == revision {
			target = s
			break
		}
	}
	if len(pending) == 0 {
		for _, s := range h.slots {
			if s.Priority == PrioError && (revision == 0 || s.EventSeq == revision) {
				target = s
				break
			}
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
	return h.changedLocked(now, soundEnabled)
}

func (h *CompanionHub) Advance(now time.Time, companionEnabled, soundEnabled bool) (CompanionSnapshot, time.Time, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.IsZero() {
		now = h.nowFn()
	}
	expired, promoted := h.expireLocked(now), false
	for k, g := range h.pendingRisky {
		if !now.Before(g.dueAt) {
			delete(h.pendingRisky, k)
			if companionEnabled {
				rawSrc, cid, sk := resolveEventSource(g.ev)
				lvl := firstNonEmpty(g.alertLvl, "terracotta")
				h.applyAttentionLocked(h.ensureSlotLocked(sk, cid, firstNonEmpty(rawSrc, cid)), g.ev, lvl, g.summary, now)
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
	return h.changedLocked(now, soundEnabled)
}

func (h *CompanionHub) clearPendingLocked(sourceKey, toolKey string) {
	if toolKey != "" {
		delete(h.pendingRisky, sourceKey+"#"+toolKey)
		return
	}
	for k, g := range h.pendingRisky {
		if g.sourceKey == sourceKey {
			delete(h.pendingRisky, k)
		}
	}
}

func (h *CompanionHub) applyAttentionLocked(slot *AgentSessionSlot, ev PetEvent, alertLvl, overrideSum string, now time.Time) {
	wasActive, args := slot.Priority == PrioAttention && !slot.Dismissed && slotUnexpired(slot, now), extractToolArgsMap(ev)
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
	slot.UpdatedAt, slot.Dismissed, slot.Status, slot.Priority = now, false, "ATTENTION", PrioAttention
	slot.Badge, slot.SpeechTitle = firstNonEmpty(ev.Badge, "待确认"), companionClientTitle(slot.ClientID)+" · 待确认"
	toolHint, argPrompt := "", ""
	if inTokenSet(ev.ToolName, questionTools) || lowerTrim(ev.NotificationType) == "elicitation_dialog" {
		toolHint, argPrompt = "等待你回答问题后继续", args["prompt"]
	} else if isPlanApprovalTool(ev.ToolName, args) {
		toolHint, argPrompt = "等待你审批方案后继续", args["prompt"]
	} else if tn := trimStr(ev.ToolName); tn != "" {
		toolHint = "等待授权工具：" + clipCompanionRunes(tn, 24)
	}
	sum := firstNonEmpty(overrideSum, ev.Text, argPrompt, formatCommandPrompt(extractCommandFromArgs(args)), toolHint, "等待你在终端或编辑器中确认操作")
	slot.SpeechText, slot.ThinkingText, slot.ExpiresAt = clipCompanionRunes(sum, 120), trimStr(ev.ThinkingText), now.Add(ttlAttention)
}

func (h *CompanionHub) expireLocked(now time.Time) bool {
	changed := false
	for _, s := range h.slots {
		if s.Priority > PrioIdle && !slotUnexpired(s, now) {
			resetSlotIdle(s, false)
			changed = true
		}
	}
	return changed
}

func (h *CompanionHub) pendingAttentionLocked(now time.Time) []*AgentSessionSlot {
	var list []*AgentSessionSlot
	for _, s := range h.slots {
		if s.Priority == PrioAttention && !s.Dismissed && slotUnexpired(s, now) {
			list = append(list, s)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if iT, jT := list[i].AlertLevel == "terracotta", list[j].AlertLevel == "terracotta"; iT != jT {
			return iT
		}
		if !list[i].EnteredAt.Equal(list[j].EnteredAt) {
			return list[i].EnteredAt.Before(list[j].EnteredAt)
		}
		return list[i].EventSeq < list[j].EventSeq
	})
	return list
}

func (h *CompanionHub) recomputeLocked(now time.Time, soundEnabled bool) CompanionSnapshot {
	activeCnt, defSrc := 0, firstNonEmpty(h.lastClientSource, "standalone")
	for k, s := range h.slots {
		if k != careSlotKey && s.Priority >= PrioDone {
			activeCnt++
		}
	}
	snap := CompanionSnapshot{Status: "IDLE", Badge: "待命", ClientSource: defSrc, EventSeq: h.seq, ActiveSessions: activeCnt}
	applySlot := func(s *AgentSessionSlot, fallbackBadge string) {
		snap.Status, snap.Badge = s.Status, firstNonEmpty(s.Badge, fallbackBadge)
		snap.ThinkingText, snap.SpeechText = s.ThinkingText, s.SpeechText
		if s.SourceKey != careSlotKey && s.RawSource != "" {
			snap.ClientSource = s.RawSource
		}
		snap.EventSeq = max(h.seq, s.EventSeq)
	}
	if pending := h.pendingAttentionLocked(now); len(pending) > 0 {
		head := pending[0]
		if head.EventSeq != h.lastFrontAttnRev {
			h.lastFrontAttnRev = head.EventSeq
			if soundEnabled && (h.lastChimeAt.IsZero() || now.Sub(h.lastChimeAt) >= chimeDebounceDur) {
				snap.ShouldChime, h.lastChimeAt = true, now
			}
		}
		applySlot(head, "待确认")
		snap.Attention = AttentionCardState{
			Visible: true, Revision: head.EventSeq, SourceKey: head.SourceKey, ClientID: head.ClientID,
			AlertLevel: head.AlertLevel, Title: head.SpeechTitle, Summary: head.SpeechText,
			QueueExtra: len(pending) - 1, TargetPID: head.HostPID, TargetBundleID: head.HostBundleID,
			TermProgram: head.TermProgram, ExpiresAt: head.ExpiresAt,
		}
		h.lastSnap = snap
		return snap
	}
	h.lastFrontAttnRev = 0
	var win *AgentSessionSlot
	for _, s := range h.slots {
		if s.Priority > PrioIdle && (win == nil || s.Priority > win.Priority ||
			(s.Priority == win.Priority && (s.UpdatedAt.After(win.UpdatedAt) || (s.UpdatedAt.Equal(win.UpdatedAt) && s.EventSeq > win.EventSeq)))) {
			win = s
		}
	}
	if win != nil {
		applySlot(win, defaultBadgeForStatus(win.Status))
	}
	h.lastSnap = snap
	return snap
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
	if s == "" {
		return false
	}
	for _, p := range subs {
		if strings.Contains(s, p) || s == trimStr(p) {
			return true
		}
	}
	return false
}

func inTokenSet(raw, set string) bool {
	s := lowerTrim(raw)
	return s != "" && strings.Contains(set, "|"+s+"|")
}

func isCompletionHookEvent(evLow string) bool {
	return inTokenSet(evLow, "|posttooluse|posttoolusefailure|aftershellexecution|aftermcpexecution|postinvocation|stop|sessionend|")
}

func normalizeCompanionClientID(raw string) string {
	switch s := lowerTrim(raw); s {
	case "":
		return "hook"
	case "claude", "claude_code", "claude code":
		return "claude-code"
	default:
		return strings.ReplaceAll(s, " ", "-")
	}
}

func companionClientTitle(clientID string) string {
	if spec, ok := LookupAgentSpec(normalizeCompanionClientID(clientID)); ok {
		return spec.DisplayName
	}
	if s := trimStr(clientID); s != "" && s != "hook" && s != "mcp" {
		return s
	}
	return "AI 助手"
}

const (
	questionTools  = "|ask_question|askuserquestion|ask_user_question|ask_user|request_user_input|"
	planTools      = "|exitplanmode|exit_plan_mode|"
	fastWriteTools = "|write_file|edit_file|write_to_file|replace_file_content|multi_replace_file_content|write|edit|notebookedit|"
)

func isAttentionStatus(st string) bool {
	return inTokenSet(st, "|attention|waiting_user|approval_required|")
}

func isPlanApprovalTool(toolName string, args map[string]string) bool {
	return inTokenSet(toolName, planTools) ||
		strings.EqualFold(args["requestFeedback"], "true") ||
		(lowerTrim(toolName) == "notify_user" && strings.EqualFold(args["blockedOnUser"], "true"))
}

func classifyProtocolAttention(ev PetEvent) (bool, string) {
	evLow, args := lowerTrim(ev.Event), extractToolArgsMap(ev)
	isNotif := evLow == "notification" && inTokenSet(ev.NotificationType, "|permission_prompt|elicitation_dialog|")
	isPre := evLow == "pretooluse" && (inTokenSet(ev.ToolName, questionTools) || isPlanApprovalTool(ev.ToolName, args))
	if evLow != "permissionrequest" && !isNotif && !isPre && !isAttentionStatus(ev.Status) {
		return false, ""
	}
	if lowerTrim(ev.AlertLevel) == "terracotta" || isHighRiskCommand(extractCommandFromArgs(args)) {
		return true, "terracotta"
	}
	return true, "amber"
}

func classifyDelayedApprovalGate(evLow string, ev PetEvent, args map[string]string) (string, string) {
	cmd := extractCommandFromArgs(args)
	if isHighRiskCommand(cmd) {
		sum := trimStr(ev.Text)
		if sum == "" || sum == "在跑命令…" {
			sum = formatCommandPrompt(cmd)
		}
		return "terracotta", sum
	}
	if evLow != "pretooluse" {
		return "", ""
	}
	if inTokenSet(ev.ToolName, fastWriteTools) {
		if p := trimStr(args["path"]); p != "" {
			return "amber", "等待批准修改：" + clipCompanionRunes(filepath.Base(p), 22)
		}
		return "amber", "等待批准修改文件"
	}
	if hasCommandToken(cmd, approvalLikelyCmdTokens) {
		return "amber", formatCommandPrompt(cmd)
	}
	return "", ""
}

func hasCommandToken(raw string, tokens []string) bool {
	low := lowerTrim(raw)
	if low == "" {
		return false
	}
	isSep := func(b byte) bool { return strings.IndexByte(" \t\n;&|(\"'/", b) >= 0 }
	for _, tok := range tokens {
		for off := 0; off < len(low); {
			i := strings.Index(low[off:], tok)
			if i < 0 {
				break
			}
			pos := off + i
			end := pos + len(tok)
			if (pos == 0 || isSep(low[pos-1])) && (tok[len(tok)-1] == ' ' || end == len(low) || isSep(low[end])) {
				return true
			}
			off = pos + 1
		}
	}
	return false
}

func extractToolArgsMap(ev PetEvent) map[string]string {
	var m map[string]string
	_ = json.Unmarshal(ev.ToolArgs, &m)
	return m
}

func extractCommandFromArgs(m map[string]string) string {
	for _, k := range [4]string{"command", "cmd", "commandLine", "CommandLine"} {
		if v := trimStr(m[k]); v != "" {
			return v
		}
	}
	return ""
}

func formatCommandPrompt(cmd string) string {
	if cmd == "" {
		return ""
	}
	return "请求执行：" + clipCompanionRunes(cmd, 32)
}

var (
	highRiskCmdTokens       = strings.Split("rm -rf|rm -fr|rm -r /|sudo |sudo\t|git push --force|git push -f|git reset --hard|git clean -fd|git branch -d|chmod |chown |mkfs|dd if=|del /s|rmdir /s|remove-item -recurse|> /etc/|>> /etc/|/system/|c:\\windows\\", "|")
	approvalLikelyCmdTokens = strings.Split("rm |mv |cp |git push|git reset|git clean|launchctl |osascript |defaults write|kill ", "|")
)

func isHighRiskCommand(raw string) bool {
	return containsAnySub(lowerTrim(raw), highRiskCmdTokens...)
}

func mapToolAndEventToCompanion(evName, toolName, explicitText string) (string, string) {
	tn, evLow, txt := lowerTrim(toolName), lowerTrim(evName), trimStr(explicitText)
	switch evLow {
	case "posttoolusefailure":
		return "ERROR", "工具执行遇到异常"
	case "sessionstart":
		return "IDLE", ""
	case "stop", "postinvocation", "sessionend":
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
	switch evLow {
	case "preinvocation", "userpromptsubmit":
		return "THINKING", "正在整理思路…"
	case "beforeshellexecution", "beforemcpexecution", "pretooluse":
		return "WORKING", "在跑命令…"
	case "posttooluse", "aftershellexecution", "aftermcpexecution":
		return "WORKING", ""
	default:
		return "IDLE", ""
	}
}

func priorityAndTTLForStatus(st string) (CompanionPriority, time.Duration) {
	switch st {
	case "ATTENTION":
		return PrioAttention, ttlAttention
	case "ERROR":
		return PrioError, ttlError
	case "THINKING":
		return PrioWorking, ttlThinking
	case "READING", "CODING", "WORKING":
		return PrioWorking, ttlWorking
	case "DONE":
		return PrioDone, ttlDone
	default:
		return PrioIdle, 0
	}
}

func clipCompanionRunes(s string, maxLen int) string {
	r := []rune(trimStr(s))
	if maxLen <= 0 || len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen-1]) + "…"
}
