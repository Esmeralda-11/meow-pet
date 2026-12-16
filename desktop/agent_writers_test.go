package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllSevenAgentWritersLosslessRoundtripAndRelayZeroPlaceholders(t *testing.T) {
	tmpHome := t.TempDir()
	tmpMeow := t.TempDir()
	exeDir := filepath.Join(t.TempDir(), "Applications", "Meow Pet.app", "Contents", "MacOS")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatalf("mkdir exeDir: %v", err)
	}
	exePath := filepath.Join(exeDir, "MeowPet")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write dummy exe: %v", err)
	}

	env := AgentEnv{
		HomeDir:        tmpHome,
		MeowHomeDir:    tmpMeow,
		ExecutablePath: exePath,
		Port:           17935,
		GOOS:           "darwin",
	}

	// 0. 验证全量 8 个客户端均在工坊可见，且通用与豆包 AI 自配置接力指令零尖括号占位符
	initSt := env.Status()
	if len(initSt.Clients) != 8 {
		t.Fatalf("expected all 8 registered clients visible in Status(), got %d", len(initSt.Clients))
	}
	if strings.ContainsAny(initSt.UniversalSnippet, "<>") ||
		!strings.Contains(initSt.UniversalSnippet, "/api/event") ||
		!strings.Contains(initSt.UniversalSnippet, "17935") {
		t.Fatalf("UniversalSnippet must contain real port/endpoint and zero <> placeholders: %s", initSt.UniversalSnippet)
	}
	for _, c := range initSt.Clients {
		if c.ID == "doubao" {
			if strings.ContainsAny(c.Snippet, "<>") || !strings.Contains(c.Snippet, "/api/event") || !strings.Contains(c.Detail, "沙盒限制") {
				t.Fatalf("unexpected doubao relay status: detail=%q snippet=%q", c.Detail, c.Snippet)
			}
		}
	}

	// 1. Antigravity (决策 1B): 三层 PreToolUse/PostToolUse 钩子 + Windows 单反斜杠无双转义 + .git 防覆盖 + Magpie 409
	winEnv := AgentEnv{
		HomeDir:        t.TempDir(),
		MeowHomeDir:    t.TempDir(),
		ExecutablePath: `C:\Program Files\Meow Pet\MeowPet.exe`,
		Port:           17935,
		GOOS:           "windows",
	}
	if _, _, err := winEnv.Connect("antigravity", false); err != nil {
		t.Fatalf("connect antigravity (windows) failed: %v", err)
	}
	agHooksPath := filepath.Join(winEnv.HomeDir, ".gemini", "config", "plugins", "meow-pet", "hooks.json")
	agHooksRaw, err := os.ReadFile(agHooksPath)
	if err != nil {
		t.Fatalf("read antigravity hooks.json: %v", err)
	}
	var agDoc map[string]any
	if err := json.Unmarshal(agHooksRaw, &agDoc); err != nil {
		t.Fatalf("unmarshal antigravity hooks.json: %v", err)
	}
	agLC, _ := agDoc["meow-pet-lifecycle"].(map[string]any)
	for _, ev := range []string{"PreToolUse", "PostToolUse"} {
		arr, ok := agLC[ev].([]any)
		if !ok || len(arr) != 1 {
			t.Fatalf("expected 1 matcher wrapper on Antigravity %s, got %+v", ev, agLC[ev])
		}
		wm, _ := arr[0].(map[string]any)
		inner, _ := wm["hooks"].([]any)
		if wm["matcher"] != ".*" || len(inner) != 1 {
			t.Fatalf("expected 3-layer matcher+hooks on Antigravity %s, got %+v", ev, wm)
		}
		hm, _ := inner[0].(map[string]any)
		cmd, _ := hm["command"].(string)
		if strings.Contains(cmd, `\\`) || !strings.Contains(cmd, `"C:\Program Files\Meow Pet\MeowPet.exe" hook `+ev+` --source antigravity`) {
			t.Fatalf("expected clean single-backslash Windows command, got %s", cmd)
		}
	}
	if stWin := findClientStatus(winEnv.Status(), "antigravity"); !stWin.Connected || stWin.PathDrift {
		t.Fatalf("expected antigravity windows connected without drift, got %+v", stWin)
	}

	// Antigravity .git 保护与 Magpie 拦截校验
	agDir := filepath.Join(tmpHome, ".gemini", "config", "plugins", "meow-pet")
	_ = os.MkdirAll(filepath.Join(agDir, ".git"), 0o755)
	if _, _, err := env.Connect("antigravity", false); err == nil {
		t.Fatal("expected .git guard to block Connect(antigravity)")
	}
	if _, _, err := env.Disconnect("antigravity"); err == nil {
		t.Fatal("expected .git guard to block Disconnect(antigravity)")
	}
	_ = os.RemoveAll(filepath.Join(agDir, ".git"))

	// 2. Claude Code: 6 事件三层嵌套无损合并、保留同事件其他用户钩子、幂等重连、对称卸载与备份
	claudePath := filepath.Join(tmpHome, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(claudePath), 0o755)
	origClaude := `{
  "model": "claude-sonnet-4-5",
  "permissions": {"allow": ["Read"]},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "/usr/local/bin/audit-bash"}]}
    ]
  }
}`
	_ = os.WriteFile(claudePath, []byte(origClaude), 0o644)
	claudeBak, _, err := env.Connect("claude-code", false)
	if err != nil {
		t.Fatalf("connect claude-code failed: %v", err)
	}
	if bakRaw, rerr := os.ReadFile(claudeBak); rerr != nil || string(bakRaw) != origClaude {
		t.Fatalf("claude backup mismatch: err=%v", rerr)
	}
	// 幂等二次连接不得重复堆叠钩子
	if _, _, err := env.Connect("claude-code", false); err != nil {
		t.Fatalf("idempotent re-connect claude-code failed: %v", err)
	}
	if stClaude := findClientStatus(env.Status(), "claude-code"); !stClaude.Connected || stClaude.PathDrift {
		t.Fatalf("expected claude-code connected without drift, got %+v", stClaude)
	}
	var claudeMerged map[string]any
	claudeMergedRaw, _ := os.ReadFile(claudePath)
	_ = json.Unmarshal(claudeMergedRaw, &claudeMerged)
	if claudeMerged["model"] != "claude-sonnet-4-5" {
		t.Fatalf("claude top-level model clobbered: %+v", claudeMerged)
	}
	claudeHooks, _ := claudeMerged["hooks"].(map[string]any)
	for _, ev := range claudeHookEvents {
		arr, _ := claudeHooks[ev].([]any)
		wantLen := 1
		if ev == "PreToolUse" {
			wantLen = 2
		}
		if len(arr) != wantLen {
			t.Fatalf("claude %s expected %d matcher items, got %d: %+v", ev, wantLen, len(arr), arr)
		}
	}
	if _, _, err := env.Disconnect("claude-code"); err != nil {
		t.Fatalf("disconnect claude-code failed: %v", err)
	}
	if stAfter := findClientStatus(env.Status(), "claude-code"); stAfter.Connected {
		t.Fatalf("expected claude-code disconnected, got %+v", stAfter)
	}
	claudeAfterRaw, _ := os.ReadFile(claudePath)
	if !strings.Contains(string(claudeAfterRaw), "/usr/local/bin/audit-bash") || strings.Contains(string(claudeAfterRaw), "--source claude-code") {
		t.Fatalf("claude symmetric disconnect must keep user hook and remove meow hook: %s", string(claudeAfterRaw))
	}

	// 3. Cursor: mcp.json + 单文件 hooks.json 无损合并、严禁写 .cursor/rules、对称卸载
	cursorDir := filepath.Join(tmpHome, ".cursor")
	_ = os.MkdirAll(cursorDir, 0o755)
	_ = os.WriteFile(filepath.Join(cursorDir, "mcp.json"), []byte(`{"mcpServers":{"github":{"command":"npx","args":["gh-mcp"]}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(cursorDir, "hooks.json"), []byte(`{"version":1,"hooks":{"stop":[{"command":"/usr/local/bin/notify-done"}]}}`), 0o644)
	if _, _, err := env.Connect("cursor", false); err != nil {
		t.Fatalf("connect cursor failed: %v", err)
	}
	if _, _, err := env.Connect("cursor", false); err != nil {
		t.Fatalf("idempotent re-connect cursor failed: %v", err)
	}
	if dirExists(filepath.Join(cursorDir, "rules")) {
		t.Fatal("cursor writer must never create .cursor/rules directory")
	}
	if stCur := findClientStatus(env.Status(), "cursor"); !stCur.Connected || stCur.PathDrift {
		t.Fatalf("expected cursor connected without drift, got %+v", stCur)
	}
	if _, _, err := env.Disconnect("cursor"); err != nil {
		t.Fatalf("disconnect cursor failed: %v", err)
	}
	curMCPAfter, _ := os.ReadFile(filepath.Join(cursorDir, "mcp.json"))
	curHooksAfter, _ := os.ReadFile(filepath.Join(cursorDir, "hooks.json"))
	if !strings.Contains(string(curMCPAfter), `"github"`) || strings.Contains(string(curMCPAfter), `"meowpet"`) {
		t.Fatalf("cursor mcp.json asymmetric disconnect: %s", string(curMCPAfter))
	}
	if !strings.Contains(string(curHooksAfter), `/usr/local/bin/notify-done`) || strings.Contains(string(curHooksAfter), `--source cursor`) {
		t.Fatalf("cursor hooks.json asymmetric disconnect: %s", string(curHooksAfter))
	}

	// 4. OpenCode: JSONC 注释兼容、顶层 "mcp" 结构、AGENTS.md 锚点读写、零 .js 插件、锚点缺失漂移检测与对称卸载
	ocDir := filepath.Join(tmpHome, ".config", "opencode")
	_ = os.MkdirAll(ocDir, 0o755)
	ocOrig := "// 用户带注释配置\n{\n  \"$schema\": \"https://opencode.ai/config.json\",\n" +
		"  /* 保留已有服务 */\n  \"mcp\": {\"fetch\": {\"type\": \"local\", \"command\": [\"uvx\", \"mcp-server-fetch\"]}}\n}\n"
	_ = os.WriteFile(filepath.Join(ocDir, "opencode.json"), []byte(ocOrig), 0o644)
	_ = os.WriteFile(filepath.Join(ocDir, "AGENTS.md"), []byte("# 团队通用规范\n保持测试纯净。\n"), 0o644)
	if _, _, err := env.Connect("opencode", false); err != nil {
		t.Fatalf("connect opencode failed: %v", err)
	}
	if stOC := findClientStatus(env.Status(), "opencode"); !stOC.Connected || stOC.PathDrift {
		t.Fatalf("expected opencode connected without drift, got %+v", stOC)
	}
	entries, _ := os.ReadDir(ocDir)
	for _, ent := range entries {
		if strings.HasSuffix(strings.ToLower(ent.Name()), ".js") {
			t.Fatalf("opencode writer must never emit .js plugin file: %s", ent.Name())
		}
	}
	// 移除 AGENTS.md 锚点应标记为漂移，再次 Connect 一键修复且保留用户原有章节
	_ = os.WriteFile(filepath.Join(ocDir, "AGENTS.md"), []byte("# 团队通用规范\n保持测试纯净。\n"), 0o644)
	if stDrift := findClientStatus(env.Status(), "opencode"); !stDrift.Connected || !stDrift.PathDrift {
		t.Fatalf("expected opencode pathDrift=true when AGENTS.md anchor missing, got %+v", stDrift)
	}
	if _, _, err := env.Connect("opencode", false); err != nil {
		t.Fatalf("repair opencode failed: %v", err)
	}
	if _, _, err := env.Disconnect("opencode"); err != nil {
		t.Fatalf("disconnect opencode failed: %v", err)
	}
	ocJSONAfter, _ := os.ReadFile(filepath.Join(ocDir, "opencode.json"))
	ocMDAfter, _ := os.ReadFile(filepath.Join(ocDir, "AGENTS.md"))
	if !strings.Contains(string(ocJSONAfter), `"fetch"`) || strings.Contains(string(ocJSONAfter), `"meowpet"`) {
		t.Fatalf("opencode.json asymmetric disconnect: %s", string(ocJSONAfter))
	}
	if !strings.Contains(string(ocMDAfter), "团队通用规范") || strings.Contains(string(ocMDAfter), companionAnchorBegin) {
		t.Fatalf("opencode AGENTS.md asymmetric disconnect: %s", string(ocMDAfter))
	}

	// 5. Codex (config.toml + AGENTS.md + 原文备份兼容) 与 Qoder/WorkBuddy CompanionRule 及损坏 JSON 中止保护
	codexDir := filepath.Join(tmpHome, ".codex")
	_ = os.MkdirAll(codexDir, 0o755)
	origTOML := "model = \"o3\"\n"
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(origTOML), 0o644)
	_ = os.WriteFile(filepath.Join(codexDir, "AGENTS.md"), []byte("# Codex User Guide\n"), 0o644)
	codexBak, _, err := env.Connect("codex", false)
	if err != nil {
		t.Fatalf("connect codex failed: %v", err)
	}
	if bakB, _ := os.ReadFile(codexBak); string(bakB) != origTOML {
		t.Fatalf("codex Connect must return verbatim config.toml backup, got %q", string(bakB))
	}
	codexMD, _ := os.ReadFile(filepath.Join(codexDir, "AGENTS.md"))
	if !strings.Contains(string(codexMD), companionAnchorBegin) || !strings.Contains(string(codexMD), "Codex User Guide") {
		t.Fatalf("expected codex AGENTS.md anchor merged losslessly, got %s", string(codexMD))
	}
	_, _, _ = env.Disconnect("codex")
	codexMDAfter, _ := os.ReadFile(filepath.Join(codexDir, "AGENTS.md"))
	if strings.Contains(string(codexMDAfter), companionAnchorBegin) || !strings.Contains(string(codexMDAfter), "Codex User Guide") {
		t.Fatalf("codex AGENTS.md anchor not cleanly removed: %s", string(codexMDAfter))
	}

	for _, cid := range []string{"qoder", "workbuddy"} {
		st := findClientStatus(env.Status(), cid)
		if !strings.Contains(st.CompanionRule, "meow_pet_notify") {
			t.Fatalf("expected CompanionRule populated for %s, got %q", cid, st.CompanionRule)
		}
	}

	qoderPath := filepath.Join(tmpHome, ".qoder", "mcp.json")
	_ = os.MkdirAll(filepath.Dir(qoderPath), 0o755)
	_ = os.WriteFile(qoderPath, []byte(`{corrupt-json`), 0o644)
	if _, _, err := env.Connect("qoder", false); err == nil {
		t.Fatal("expected corrupt JSON to abort Connect(qoder) without overwriting")
	}
}

func findClientStatus(resp AgentStatusResponse, id string) AgentClientStatus {
	for _, c := range resp.Clients {
		if c.ID == id {
			return c
		}
	}
	return AgentClientStatus{}
}
