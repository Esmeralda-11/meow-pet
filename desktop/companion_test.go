package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompanionHubPriorityLockingQueueTTLAndChime(t *testing.T) {
	hub := NewCompanionHub()
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	hub.SetClock(func() time.Time { return now }, 3*time.Second)

	// 1. 伴读静音时静默忽略外部事件，不干扰低优关怀气泡
	if snap, _, changed := hub.IngestEvent(PetEvent{Source: "claude-code", Event: "PermissionRequest"}, false, true); changed || snap.Status != "IDLE" {
		t.Fatalf("muted companion must ignore external event, got changed=%v snap=%+v", changed, snap)
	}
	careSnap, _, careChanged := hub.PushCare("起来喝口温水", true)
	if !careChanged || careSnap.SpeechText != "起来喝口温水" || careSnap.Status != "IDLE" {
		t.Fatalf("care bubble failed while muted: %+v", careSnap)
	}

	// 2. 五级优先级：DONE > CARE，WORKING > DONE，关怀绝不覆盖高优伴读
	doneSnap, _, _ := hub.IngestEvent(PetEvent{Source: "codex", SessionID: "s1", Status: "DONE", Text: "构建通过"}, true, true)
	if doneSnap.Status != "DONE" || doneSnap.SpeechText != "构建通过" {
		t.Fatalf("expected DONE to override CARE, got %+v", doneSnap)
	}
	if afterCare, _, _ := hub.PushCare("早点休息", true); afterCare.Status != "DONE" || afterCare.SpeechText != "构建通过" {
		t.Fatalf("CARE must not clobber DONE, got %+v", afterCare)
	}
	workSnap, _, _ := hub.IngestEvent(PetEvent{Source: "cursor", SessionID: "c1", Event: "PreToolUse", ToolName: "Read"}, true, true)
	if workSnap.Status != "READING" || workSnap.SpeechText != "在看代码…" {
		t.Fatalf("expected READING auto text, got %+v", workSnap)
	}

	// 3. 普通文本包含“确认/allow/permission”绝不误触发 ATTENTION
	noFalsePos, _, _ := hub.IngestEvent(PetEvent{
		Source: "cursor", SessionID: "c1", Event: "Notification", NotificationType: "info",
		Text: "Please confirm and allow permission in settings",
	}, true, true)
	if noFalsePos.Status == "ATTENTION" || noFalsePos.Attention.Visible {
		t.Fatalf("non-permission notification text must never guess ATTENTION: %+v", noFalsePos)
	}

	// 4. 协议级 ATTENTION 锁定 + 同源解锁 / 异源隔离 + 10 秒音效去抖
	attn1, _, _ := hub.IngestEvent(PetEvent{
		Source: "claude-code", SessionID: "a1", Event: "PermissionRequest", ToolName: "Bash",
		HostPID: 4242, HostBundleID: "com.googlecode.iterm2", TermProgram: "iTerm.app",
	}, true, true)
	if attn1.Status != "ATTENTION" || !attn1.Attention.Visible || attn1.Attention.AlertLevel != "amber" || !attn1.ShouldChime {
		t.Fatalf("expected initial amber ATTENTION with chime=true, got %+v", attn1)
	}
	if attn1.Attention.Title != "Claude Code · 待确认" || attn1.Attention.TargetPID != 4242 {
		t.Fatalf("unexpected attention metadata: %+v", attn1.Attention)
	}
	if companionClientTitle("Claude") != "Claude Code" || companionClientTitle("doubao") != "豆包" || companionClientTitle("mcp") != "AI 助手" {
		t.Fatalf("expected companionClientTitle to reuse normalized LookupAgentSpec")
	}
	if wav := AttentionChimeWAV(); len(wav) != chimeWAVHeaderSize+chimeSampleCount*2 || string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " {
		t.Fatalf("unexpected AttentionChimeWAV header or size: len=%d", len(wav))
	}

	// 异源 WORKING / Stop 绝不冲掉 a1 的 ATTENTION，且重复刷新同一队首不重复响铃
	crossSnap, _, _ := hub.IngestEvent(PetEvent{Source: "cursor", SessionID: "c1", Event: "Stop"}, true, true)
	if crossSnap.Status != "ATTENTION" || crossSnap.Attention.SourceKey != "claude-code:a1" || crossSnap.ShouldChime {
		t.Fatalf("cross-source Stop must not unlock attention or re-chime: %+v", crossSnap)
	}

	// 5. 多源排队：高危 terracotta 优先于 amber，QueueExtra == 1，且 10s 内切换队首音效去抖抑制
	now = now.Add(4 * time.Second)
	attn2, _, _ := hub.IngestEvent(PetEvent{
		Source: "opencode", SessionID: "o1", Event: "Notification", NotificationType: "permission_prompt",
		ToolArgs: json.RawMessage(`{"command":"sudo rm -rf /tmp/build"}`),
	}, true, true)
	if attn2.Attention.SourceKey != "opencode:o1" || attn2.Attention.AlertLevel != "terracotta" || attn2.Attention.QueueExtra != 1 {
		t.Fatalf("expected terracotta attention promoted to queue head with QueueExtra=1, got %+v", attn2.Attention)
	}
	if attn2.ShouldChime {
		t.Fatalf("expected chime suppressed within 10s debounce window, got %+v", attn2)
	}

	// 过期 revision 关闭请求必须安全无操作；精确关闭队首后回退到剩余 amber 队首，超 10s 后允许响铃
	if stale, _, ok := hub.DismissAttention(999999, true); ok || stale.Attention.SourceKey != "opencode:o1" {
		t.Fatalf("stale dismiss revision must be ignored: ok=%v snap=%+v", ok, stale)
	}
	now = now.Add(11 * time.Second)
	afterDismiss, _, ok := hub.DismissAttention(attn2.Attention.Revision, true)
	if !ok || afterDismiss.Attention.SourceKey != "claude-code:a1" || afterDismiss.Attention.QueueExtra != 0 || !afterDismiss.ShouldChime {
		t.Fatalf("expected fallback to claude-code:a1 with fresh chime after 10s, got %+v", afterDismiss)
	}

	// 同源 PostToolUse 解锁 a1 的 ATTENTION
	unlocked, _, _ := hub.IngestEvent(PetEvent{Source: "claude-code", SessionID: "a1", Event: "PostToolUse", ToolName: "Edit"}, true, true)
	if unlocked.Status != "CODING" || unlocked.Attention.Visible || unlocked.SpeechText != "在改代码…" {
		t.Fatalf("same-source PostToolUse must unlock ATTENTION into CODING, got %+v", unlocked)
	}

	// 6. TTL 到期自动清空文案回落 IDLE（防幽灵复弹）
	now = now.Add(91 * time.Second)
	decayed, nextDL, decayedChanged := hub.Advance(now, true, true)
	if !decayedChanged || decayed.Status != "IDLE" || decayed.SpeechText != "" || !nextDL.IsZero() {
		t.Fatalf("expected 90s CODING TTL decay to clean IDLE, got changed=%v next=%v snap=%+v", decayedChanged, nextDL, decayed)
	}
}

func TestCursorRiskyPreHookEscalationAndCancel(t *testing.T) {
	hub := NewCompanionHub()
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	hub.SetClock(func() time.Time { return now }, 3*time.Second)

	// 场景 A：3 秒内收到同源 afterShellExecution，取消升级，不误弹强提醒
	hub.IngestEvent(PetEvent{
		Source: "cursor", SessionID: "fast", Event: "beforeShellExecution",
		ToolArgs: json.RawMessage(`{"command":"git push --force origin feature"}`),
	}, true, false)
	now = now.Add(1500 * time.Millisecond)
	hub.IngestEvent(PetEvent{Source: "cursor", SessionID: "fast", Event: "afterShellExecution"}, true, false)
	now = now.Add(2 * time.Second)
	if snap, _, promoted := hub.Advance(now, true, false); promoted || snap.Status == "ATTENTION" {
		t.Fatalf("completed shell hook before 3s must cancel risky escalation, got %+v", snap)
	}

	// 场景 B：满 3 秒未完成，自动升级为 terracotta ATTENTION
	hub.IngestEvent(PetEvent{
		Source: "cursor", SessionID: "blocked", Event: "beforeShellExecution",
		ToolArgs: json.RawMessage(`{"command":"rm -rf dist/cache"}`),
	}, true, false)
	now = now.Add(3100 * time.Millisecond)
	esc, _, promoted := hub.Advance(now, true, false)
	if !promoted || esc.Status != "ATTENTION" || esc.Attention.AlertLevel != "terracotta" || !strings.Contains(esc.Attention.Summary, "rm -rf") {
		t.Fatalf("expected 3s risky pre-hook escalation to terracotta ATTENTION, got %+v", esc)
	}
}

func TestPhysicsMorandiColorsAttentionWaveAndDefaults(t *testing.T) {
	def := DefaultPetSettings()
	if !def.GeekCompanionEnabled || def.ShowStatusPill || def.SettingsVersion != 4 {
		t.Fatalf("unexpected DefaultPetSettings: geek=%v pill=%v ver=%d", def.GeekCompanionEnabled, def.ShowStatusPill, def.SettingsVersion)
	}
	if normalizeStatus("done") != "DONE" || normalizeStatus("attention") != "ATTENTION" {
		t.Fatalf("normalizeStatus must preserve DONE and ATTENTION")
	}
	rL, gL, bL := statusDotRGBForTheme("ATTENTION", "amber", false)
	rT, gT, bT := statusDotRGBForTheme("ATTENTION", "terracotta", false)
	rD, gD, bD := statusDotRGBForTheme("DONE", "", true)
	if rL != 0xD9 || gL != 0x8A || bL != 0x36 || rT != 0xC8 || gT != 0x5A || bT != 0x4A || rD != 0xAE || gD != 0xB9 || bD != 0xA0 {
		t.Fatalf("unexpected Morandi dual-mode RGB: amber=(%x,%x,%x) terra=(%x,%x,%x) doneDark=(%x,%x,%x)", rL, gL, bL, rT, gT, bT, rD, gD, bD)
	}

	cell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	cellWave := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	for y := 48; y < 168; y++ {
		for x := 56; x < 136; x++ {
			cell.SetNRGBA(x, y, color.NRGBA{45, 48, 55, 255})
			cellWave.SetNRGBA(x, y, color.NRGBA{45, 48, 55, 255})
		}
	}
	for y := 16; y < 48; y++ {
		for x := 120; x < 156; x++ {
			cellWave.SetNRGBA(x, y, color.NRGBA{210, 140, 80, 255})
		}
	}
	raw8x11, _ := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": cell, "wave": cellWave}))
	atlasWave := NewSpriteAtlas(PetVariant{ID: "w", Layout: "codex-v2-8x11", Cols: 8, Rows: 11, FrameWidth: StandardCellW, FrameHeight: StandardCellH}, raw8x11)
	bodyWave := NewCatActor("main", atlasWave, 0, 0, 1440, 900, 1.0, 720, false)
	bodyWave.State = StateNapping
	bodyWave.SetExternalStatus("ATTENTION")
	if bodyWave.State == StateNapping || bodyWave.Gesture != GesturePawWave {
		t.Fatalf("expected 8x11 cat with wave frame to wake and trigger GesturePawWave, state=%v gesture=%v", bodyWave.State, bodyWave.Gesture)
	}

	rawSingle, _ := encodePNGBytes(cell)
	atlasSingle := NewSpriteAtlas(PetVariant{ID: "s", Layout: "single-image", Cols: 1, Rows: 1, FrameWidth: StandardCellW, FrameHeight: StandardCellH}, rawSingle)
	bodySingle := NewCatActor("main", atlasSingle, 0, 0, 1440, 900, 1.0, 720, false)
	bodySingle.State = StateNapping
	bodySingle.SetExternalStatus("ATTENTION")
	if bodySingle.State == StateNapping || bodySingle.Gesture != GestureNone || bodySingle.SquashVel < 0.79 {
		t.Fatalf("expected single-image cat without wave to wake upright with SquashVel bounce, state=%v gesture=%v squashVel=%v", bodySingle.State, bodySingle.Gesture, bodySingle.SquashVel)
	}
}

func TestStreamingHookLargePayloadProvenanceAndSwitchCatPatch(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")

	// 1. 验证宿主溯源采集覆盖全部 6 项环境变量与父进程信号
	envMap := map[string]string{
		"__CFBundleIdentifier": "com.todesktop.230313mzl4w4u92",
		"TERM_PROGRAM":         "vscode",
		"CURSOR_TRACE_ID":      "trace-123",
		"VSCODE_PID":           "8899",
		"WT_SESSION":           "wt-1",
	}
	pid, bundle, term := extractHostProvenance(func(k string) string { return envMap[k] }, 1)
	if pid != 8899 || bundle != "com.todesktop.230313mzl4w4u92" || term != "cursor" {
		t.Fatalf("unexpected provenance: pid=%d bundle=%q term=%q", pid, bundle, term)
	}
	if _, _, wtTerm := extractHostProvenance(func(k string) string {
		if k == "WT_SESSION" {
			return "win-term-guid"
		}
		return ""
	}, 3210); wtTerm != "WindowsTerminal" {
		t.Fatalf("expected WindowsTerminal fallback, got %q", wtTerm)
	}

	// 2. 验证 512KB 与 5MB 超大载荷流式前 32KB 提取（无截断失败、完整排空防 EPIPE、总耗时 <= 80ms）
	for _, sizeBytes := range []int{512 * 1024, 5 * 1024 * 1024} {
		bigBlob := strings.Repeat("A", sizeBytes)
		payload := `{"hook_event_name":"PreToolUse","session_id":"sess-large","tool_name":"Write","tool_input":{"command":"sudo chmod 755 /etc/hosts","content":"` + bigBlob + `"}}`
		pr, pw := io.Pipe()
		var writeErr atomic.Value
		writtenDone := make(chan struct{})
		go func() {
			_, err := io.WriteString(pw, payload)
			if err != nil {
				writeErr.Store(err)
			}
			_ = pw.Close()
			close(writtenDone)
		}()
		t0 := time.Now()
		fields := readHookStdinHeadAndDrain(pr)
		elapsed := time.Since(t0)
		<-writtenDone
		if v := writeErr.Load(); v != nil {
			t.Fatalf("size=%d writer got pipe error (EPIPE risk): %v", sizeBytes, v)
		}
		if elapsed > 80*time.Millisecond {
			t.Fatalf("size=%d hook head+drain exceeded 80ms budget: %v", sizeBytes, elapsed)
		}
		if fields["hook_event_name"] != "PreToolUse" || fields["tool_name"] != "Write" || fields["session_id"] != "sess-large" || fields["command"] != "sudo chmod 755 /etc/hosts" {
			t.Fatalf("size=%d failed to extract head fields: %+v", sizeBytes, fields)
		}
	}

	// 3. 验证 Bridge 新增伴读接口（test-attention / dismiss）与 meow_pet_switch_cat 不误改 petHidden
	ctrl := NewAppController(17991, true)
	defer ctrl.QuitApplication()
	if _, err := ctrl.ApplySettingsPatch(PetSettingsPatch{PetHidden: boolPtrTest(true)}); err != nil {
		t.Fatalf("hide pet failed: %v", err)
	}

	callBridge := func(method, p, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, p, bytes.NewBufferString(body))
		req.Host = "127.0.0.1:17991"
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rec, req)
		return rec
	}

	recTestAttn := callBridge(http.MethodPost, "/api/companion/test-attention", `{"client":"claude-code","alertLevel":"terracotta"}`)
	if recTestAttn.Code != http.StatusOK || ctrl.StateSnapshot().Status != "ATTENTION" {
		t.Fatalf("POST /api/companion/test-attention failed: code=%d body=%s", recTestAttn.Code, recTestAttn.Body.String())
	}

	rev := ctrl.StateSnapshot().Attention.Revision
	recDismiss := callBridge(http.MethodPost, "/api/companion/dismiss", `{"revision":`+jsonNumberStr(rev)+`}`)
	if recDismiss.Code != http.StatusOK || ctrl.StateSnapshot().Status != "IDLE" || ctrl.StateSnapshot().Attention.Visible {
		t.Fatalf("POST /api/companion/dismiss failed: code=%d state=%+v", recDismiss.Code, ctrl.StateSnapshot())
	}

	// 验证 meow_pet_switch_cat 未传 petHidden 时生成的设置补丁绝不强塞 petHidden: false（使用内存传输层兼容禁绑定沙盒）
	origTr := http.DefaultTransport
	http.DefaultTransport = inMemBridgeTransport{h: ctrl.bridge}
	defer func() { http.DefaultTransport = origTr }()

	resSwitch, err := executeMCPTool(17991, "meow_pet_switch_cat", map[string]any{"packId": "dahei", "variantId": "dahei"})
	if err != nil {
		t.Fatalf("meow_pet_switch_cat failed: %v", err)
	}
	applied, _ := resSwitch["applied"].(map[string]any)
	if _, hasHiddenKey := applied["petHidden"]; hasHiddenKey || !ctrl.StateSnapshot().Settings.PetHidden {
		t.Fatalf("meow_pet_switch_cat without petHidden arg must not overwrite PetHidden=true: applied=%+v settings=%+v", applied, ctrl.StateSnapshot().Settings)
	}

	if code := RunHookCLI([]string{"PermissionRequest", "--source", "claude-code"}, strings.NewReader(`{"session_id":"s-hook","tool_name":"Bash","tool_input":{"command":"rm -rf /tmp/x"}}`), 17991); code != 0 {
		t.Fatalf("RunHookCLI returned %d", code)
	}
	if st := ctrl.StateSnapshot(); st.Status != "ATTENTION" || st.Attention.AlertLevel != "terracotta" {
		t.Fatalf("expected RunHookCLI PermissionRequest with risky command to enter terracotta ATTENTION, got %+v", st)
	}
}

func TestWave1WorkshopCutoutAndMCPContracts(t *testing.T) {
	t.Setenv("MEOW_PET_HOME", t.TempDir())
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_PET_NO_OPEN", "1")

	ctrl := NewAppController(17994, true)
	defer ctrl.QuitApplication()

	origTr := http.DefaultTransport
	http.DefaultTransport = inMemBridgeTransport{h: ctrl.bridge}
	defer func() { http.DefaultTransport = origTr }()

	callBridge := func(method, p string, payload any) *httptest.ResponseRecorder {
		var body []byte
		if payload != nil {
			switch v := payload.(type) {
			case string:
				body = []byte(v)
			default:
				body, _ = json.Marshal(v)
			}
		}
		req := httptest.NewRequest(method, p, bytes.NewReader(body))
		req.Host = "127.0.0.1:17994"
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rec, req)
		return rec
	}

	removedRoutes := [][2]string{
		{http.MethodGet, "/api/stream"},
		{http.MethodGet, "/api/update"},
		{http.MethodPost, "/api/packs/reload"},
		{http.MethodPost, "/api/workshop/frame/edit"},
		{http.MethodGet, "/api/workshop/capabilities"},
		{http.MethodPost, "/api/workshop/open-app"},
	}
	for _, rt := range removedRoutes {
		rec := callBridge(rt[0], rt[1], `{}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected removed route %s %s to return 404, got %d (%s)", rt[0], rt[1], rec.Code, rec.Body.String())
		}
	}

	for _, badB64 := range []string{"", "%%%not-base64%%%", base64.StdEncoding.EncodeToString([]byte("corrupt-png-bytes"))} {
		recBad := callBridge(http.MethodPost, "/api/workshop/cutout", map[string]any{"imageBase64": badB64})
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("expected HTTP 400 for corrupt cutout payload %q, got %d (%s)", badB64, recBad.Code, recBad.Body.String())
		}
		if strings.Contains(recBad.Body.String(), "fallbackClientCanvas") {
			t.Fatalf("cutout error must never return fallbackClientCanvas: %s", recBad.Body.String())
		}
	}

	solidImg := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	for y := 0; y < StandardCellH; y++ {
		for x := 0; x < StandardCellW; x++ {
			solidImg.SetNRGBA(x, y, color.NRGBA{255, 0, 255, 255})
		}
	}
	for y := 48; y < 188; y++ {
		for x := 56; x < 136; x++ {
			solidImg.SetNRGBA(x, y, color.NRGBA{230, 145, 70, 255})
		}
	}
	solidPNG, err := encodePNGBytes(solidImg)
	if err != nil {
		t.Fatalf("encode solidPNG: %v", err)
	}
	solidB64 := base64.StdEncoding.EncodeToString(solidPNG)

	recCut := callBridge(http.MethodPost, "/api/workshop/cutout", map[string]any{"imageBase64": solidB64})
	if recCut.Code != http.StatusOK {
		t.Fatalf("valid cutout returned %d: %s", recCut.Code, recCut.Body.String())
	}
	var cutMap map[string]any
	if err := json.Unmarshal(recCut.Body.Bytes(), &cutMap); err != nil {
		t.Fatalf("unmarshal cutout response: %v", err)
	}
	durl, _ := cutMap["dataUrl"].(string)
	if !strings.HasPrefix(durl, "data:image/png;base64,") {
		t.Fatalf("expected cutout dataUrl prefix, got %q", durl)
	}
	for _, forbiddenKey := range []string{"pngBase64", "previewBase64", "fallbackClientCanvas"} {
		if _, exists := cutMap[forbiddenKey]; exists {
			t.Fatalf("cutout response must omit removed key %q: %+v", forbiddenKey, cutMap)
		}
	}

	recPrev := callBridge(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": solidB64})
	if recPrev.Code != http.StatusOK {
		t.Fatalf("preview-cat failed: %d %s", recPrev.Code, recPrev.Body.String())
	}
	var prevMap map[string]any
	_ = json.Unmarshal(recPrev.Body.Bytes(), &prevMap)
	if _, hasB64 := prevMap["previewBase64"]; hasB64 {
		t.Fatalf("preview-cat must omit previewBase64: %+v", prevMap)
	}
	if _, hasSug := prevMap["suggestedColor"]; hasSug {
		t.Fatalf("preview-cat must omit suggestedColor: %+v", prevMap)
	}
	if prevURL, _ := prevMap["previewUrl"].(string); !strings.HasPrefix(prevURL, "data:image/png;base64,") {
		t.Fatalf("preview-cat missing previewUrl: %+v", prevMap)
	}

	recNorm := callBridge(http.MethodPost, "/api/workshop/normalize-poses", map[string]any{
		"frames": map[string]string{"idle_open": durl},
	})
	if recNorm.Code != http.StatusOK {
		t.Fatalf("normalize-poses failed: %d %s", recNorm.Code, recNorm.Body.String())
	}
	var normMap map[string]any
	_ = json.Unmarshal(recNorm.Body.Bytes(), &normMap)
	if _, hasPoses := normMap["poses"]; hasPoses {
		t.Fatalf("normalize-poses must omit legacy poses array: %+v", normMap)
	}
	normFrames, _ := normMap["frames"].(map[string]any)
	normScales, _ := normMap["scales"].(map[string]any)
	if len(normFrames) != 1 || len(normScales) != 1 {
		t.Fatalf("normalize-poses expected 1 frame and 1 scale, got %+v", normMap)
	}

	defs := mcpToolDefs()
	foundOpen, foundNotify := false, false
	for _, d := range defs {
		name, _ := d["name"].(string)
		schema, _ := d["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		switch name {
		case "meow_pet_open_workshop":
			foundOpen = true
			tabProp, _ := props["tab"].(map[string]any)
			gotEnum, _ := tabProp["enum"].([]string)
			wantEnum := []string{"gallery", "create", "settings"}
			if !reflect.DeepEqual(gotEnum, wantEnum) {
				t.Fatalf("meow_pet_open_workshop tab enum = %v, want %v", gotEnum, wantEnum)
			}
		case "meow_pet_notify":
			foundNotify = true
			if _, ok := props["expression"]; ok {
				t.Fatalf("meow_pet_notify schema must omit fake parameter expression: %+v", props)
			}
			if _, ok := props["motion"]; ok {
				t.Fatalf("meow_pet_notify schema must omit fake parameter motion: %+v", props)
			}
		}
	}
	if !foundOpen || !foundNotify {
		t.Fatalf("missing expected MCP tool definitions: open=%v notify=%v", foundOpen, foundNotify)
	}

	openWb, err := executeMCPTool(17994, "meow_pet_open_workshop", map[string]any{"tab": "workbench", "openBrowser": false})
	if err != nil {
		t.Fatalf("meow_pet_open_workshop(workbench) error: %v", err)
	}
	if gotURL, _ := openWb["url"].(string); !strings.HasSuffix(gotURL, "/workshop") || strings.Contains(gotURL, "workbench") {
		t.Fatalf("meow_pet_open_workshop must reject dead workbench hash, got %q", gotURL)
	}
	openCreate, err := executeMCPTool(17994, "meow_pet_open_workshop", map[string]any{"tab": "create", "openBrowser": false})
	if err != nil {
		t.Fatalf("meow_pet_open_workshop(create) error: %v", err)
	}
	if gotURL, _ := openCreate["url"].(string); !strings.HasSuffix(gotURL, "/workshop#create") {
		t.Fatalf("meow_pet_open_workshop(create) unexpected url: %q", gotURL)
	}

	notifyRes, err := executeMCPTool(17994, "meow_pet_notify", map[string]any{
		"text":       "编译完成",
		"status":     "DONE",
		"expression": "happy",
		"motion":     "jump",
	})
	if err != nil {
		t.Fatalf("meow_pet_notify failed: %v", err)
	}
	evDelivered, _ := notifyRes["event"].(map[string]any)
	if _, hasExpr := evDelivered["expression"]; hasExpr {
		t.Fatalf("meow_pet_notify payload must omit expression: %+v", evDelivered)
	}
	if _, hasMot := evDelivered["motion"]; hasMot {
		t.Fatalf("meow_pet_notify payload must omit motion: %+v", evDelivered)
	}

	tmpImgPath := filepath.Join(t.TempDir(), "orange-single.png")
	if err := os.WriteFile(tmpImgPath, solidPNG, 0o644); err != nil {
		t.Fatalf("write tmpImgPath: %v", err)
	}
	if _, err := executeMCPTool(17994, "meow_pet_import_sheet", map[string]any{
		"filePath": tmpImgPath,
		"catName":  "旧别名小猫",
	}); err == nil {
		t.Fatal("meow_pet_import_sheet must reject removed aliases filePath/catName")
	}

	impSingle, err := executeMCPTool(17994, "meow_pet_import_sheet", map[string]any{
		"imagePath": tmpImgPath,
		"name":      "单图小橘",
		"layout":    "single-image",
	})
	if err != nil {
		t.Fatalf("meow_pet_import_sheet(single-image) failed: %v", err)
	}
	if impSingle["layout"] != "single-image" {
		t.Fatalf("meow_pet_import_sheet single-image layout = %v, want single-image", impSingle["layout"])
	}

	sheetPNG, err := encodePNGBytes(BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": solidImg}))
	if err != nil {
		t.Fatalf("encode sheetPNG: %v", err)
	}
	tmpSheetPath := filepath.Join(t.TempDir(), "sheet-cutout.png")
	if err := os.WriteFile(tmpSheetPath, sheetPNG, 0o644); err != nil {
		t.Fatalf("write tmpSheetPath: %v", err)
	}
	impSheet, err := executeMCPTool(17994, "meow_pet_import_sheet", map[string]any{
		"imagePath": tmpSheetPath,
		"name":      "精灵表小橘",
		"layout":    "codex-v2-8x11",
		"cutout":    true,
	})
	if err != nil {
		t.Fatalf("meow_pet_import_sheet(codex-v2-8x11, cutout=true) failed: %v", err)
	}
	if impSheet["layout"] != "codex-v2-8x11" {
		t.Fatalf("meow_pet_import_sheet sheet layout = %v, want codex-v2-8x11", impSheet["layout"])
	}
}

type inMemBridgeTransport struct{ h http.Handler }

func (t inMemBridgeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.h.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func boolPtrTest(v bool) *bool      { return &v }
func jsonNumberStr(v uint64) string { b, _ := json.Marshal(v); return string(b) }
