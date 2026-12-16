package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	companionAnchorBegin = "<!-- >>> meowpet-companion >>> -->"
	companionAnchorEnd   = "<!-- <<< meowpet-companion <<< -->"
)

var (
	claudeHookEvents = []string{"SessionStart", "PreToolUse", "PostToolUse", "PermissionRequest", "Notification", "Stop"}
	cursorHookEvents = []string{"preToolUse", "postToolUse", "postToolUseFailure", "beforeShellExecution", "afterShellExecution", "stop"}
)

func buildCompanionRuleText(clientID string, port int) string {
	effPort := DefaultPort
	if port > 0 {
		effPort = port
	}
	return fmt.Sprintf(
		"MeowPet 桌面伴读联动规则（来源 %s）：仅在 4 个关键节点调用 meow_pet_notify（或 POST http://127.0.0.1:%d/api/event）："+
			"1) 开始推理传 status=\"THINKING\"；2) 关键工具或命令阶段切换传 status=\"WORKING\"；"+
			"3) 等待用户确认或高危命令传 status=\"ATTENTION\" 与 alertLevel=\"amber\"|\"terracotta\"；4) 任务收尾传 status=\"DONE\"。",
		clientID, effPort,
	)
}

func upsertCompanionAgentsMD(mdPath, clientID string, port int) error {
	raw, _ := os.ReadFile(mdPath)
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	block := fmt.Sprintf(
		"%s\n## MeowPet 桌面伴读协议\n%s\n%s",
		companionAnchorBegin, buildCompanionRuleText(clientID, port), companionAnchorEnd,
	)
	sIdx, eIdx := strings.Index(text, companionAnchorBegin), strings.Index(text, companionAnchorEnd)
	var next string
	if sIdx >= 0 && eIdx > sIdx {
		next = text[:sIdx] + block + text[eIdx+len(companionAnchorEnd):]
	} else if strings.TrimSpace(text) == "" {
		next = block + "\n"
	} else {
		next = strings.TrimRight(text, "\n") + "\n\n" + block + "\n"
	}
	return atomicWriteFile(mdPath, []byte(strings.TrimRight(next, "\n")+"\n"))
}

func removeCompanionAgentsMD(mdPath string) error {
	raw, err := os.ReadFile(mdPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	sIdx, eIdx := strings.Index(text, companionAnchorBegin), strings.Index(text, companionAnchorEnd)
	if sIdx < 0 || eIdx <= sIdx {
		return nil
	}
	cleaned := strings.TrimSpace(text[:sIdx] + text[eIdx+len(companionAnchorEnd):])
	outContent := ""
	if cleaned != "" {
		outContent = cleaned + "\n"
	}
	return atomicWriteFile(mdPath, []byte(outContent))
}

func BuildAIRelaySnippet(clientID, exePath, goos string, port int) string {
	if port <= 0 {
		port = DefaultPort
	}
	cid := firstNonEmpty(strings.ToLower(strings.TrimSpace(clientID)), "universal")
	exe := firstNonEmpty(strings.TrimSpace(exePath), "MeowPet")
	return fmt.Sprintf(
		"请自动为当前环境接入 MeowPet 桌面猫宠伴读（全程已填入本机真实路径与端口，无需手动替换）：\n"+
			"1. 若当前客户端支持本地 MCP 服务配置，请无损合并以下 JSON 配置（保留你原有的其他服务，程序命令为 %s）：\n%s\n"+
			"2. 若当前环境不支持 MCP 但可执行本地终端命令或 HTTP 请求，请在以下 4 个关键节点向 http://127.0.0.1:%d/api/event 发送 JSON POST 事件：\n"+
			"   - 开始思考：{\"source\":%q,\"status\":\"THINKING\",\"text\":\"正在整理思路…\"}\n"+
			"   - 工具执行：{\"source\":%q,\"status\":\"WORKING\",\"text\":\"正在处理任务…\"}\n"+
			"   - 等待确认：{\"source\":%q,\"status\":\"ATTENTION\",\"alertLevel\":\"amber\",\"text\":\"等待你确认下一步操作\"}\n"+
			"   - 任务完成：{\"source\":%q,\"status\":\"DONE\",\"text\":\"已完成当前任务\"}\n"+
			"3. 配置完成后，请立即执行一次握手测试通知桌面小猫：\n"+
			"   curl -sS -X POST http://127.0.0.1:%d/api/event -H \"Content-Type: application/json\" "+
			"-d '{\"source\":%q,\"status\":\"DONE\",\"text\":\"喵～伴读通道已就绪\"}'",
		QuoteCommandPath(exe, goos), buildJSONSnippet(cid, exe, port), port, cid, cid, cid, cid, port, cid,
	)
}

func buildOpenCodeMCPEntry(exePath string, port int) map[string]any {
	return map[string]any{
		"type":    "local",
		"command": []string{exePath, "mcp"},
		"enabled": true,
		"environment": map[string]string{
			"MEOW_PET_CLIENT": "opencode",
			"MEOW_PET_PORT":   strconv.Itoa(port),
		},
	}
}

func buildThreeLayerHookMatcher(exePath, goos, ev, source string) map[string]any {
	return map[string]any{
		"matcher": ".*",
		"hooks":   []map[string]any{buildHookCommandObj(exePath, goos, ev, source)},
	}
}

func buildHookCommandObj(exePath, goos, ev, source string) map[string]any {
	qExe := QuoteCommandPath(firstNonEmpty(exePath, "MeowPet"), goos)
	return map[string]any{
		"type":    "command",
		"timeout": 5,
		"command": fmt.Sprintf("%s hook %s --source %s", qExe, ev, source),
	}
}

func isMeowHookCommandForSource(cmdStr, source string) bool {
	low := strings.ToLower(cmdStr)
	return strings.Contains(low, "--source "+strings.ToLower(source)) && strings.Contains(low, " hook ")
}

func extractExeFromHookCommand(cmdStr string) string {
	s := strings.TrimSpace(cmdStr)
	if strings.HasPrefix(s, `"`) {
		var out strings.Builder
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '$' || s[i+1] == '`') {
				i++
				out.WriteByte(s[i])
			} else if s[i] == '"' {
				return strings.ReplaceAll(out.String(), `\\`, `\`)
			} else {
				out.WriteByte(s[i])
			}
		}
	}
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

func (e AgentEnv) editJSONConfig(backupID, cfgPath string, skipMissing bool, mut func(map[string]any)) (string, bool, error) {
	if skipMissing && !fileExistsRegular(cfgPath) {
		return "", false, nil
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false, err
	}
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if jerr := json.Unmarshal(stripJSONComments(raw), &root); jerr != nil {
			return "", true, fmt.Errorf("现有配置文件语法解析失败，已中止写入: %w", jerr)
		}
	}
	bak, err := e.createAgentBackup(backupID, cfgPath)
	if err != nil {
		return "", true, err
	}
	mut(root)
	return bak, true, atomicWriteJSON(cfgPath, root)
}

func inspectHooksMapForOS(hooksMap map[string]any, events []string, source string, threeLayer bool, exePath, dir, goos string) (bool, bool) {
	matched, anyDrift := 0, false
	for _, ev := range events {
		arr, _ := hooksMap[ev].([]any)
		evFound := false
		for _, item := range arr {
			im, _ := item.(map[string]any)
			var candidates []any
			if threeLayer {
				candidates, _ = im["hooks"].([]any)
			} else {
				candidates = []any{im}
			}
			for _, c := range candidates {
				cm, _ := c.(map[string]any)
				if cmd, _ := cm["command"].(string); isMeowHookCommandForSource(cmd, source) {
					evFound = true
					if !isValidMCPCommandTargetForOS(extractExeFromHookCommand(cmd), nil, exePath, dir, goos) {
						anyDrift = true
					}
				}
			}
		}
		if evFound {
			matched++
		}
	}
	return matched > 0, matched > 0 && (anyDrift || matched < len(events))
}

func readJSONHooksSection(p, key string) (map[string]any, bool) {
	raw, err := os.ReadFile(p)
	var root map[string]any
	if err != nil || json.Unmarshal(stripJSONComments(raw), &root) != nil {
		return nil, false
	}
	hm, _ := root[key].(map[string]any)
	return hm, true
}

func (e AgentEnv) inspectClientSpec(id, cfgPath string, globalMag bool) (conn, drift, mag bool, snippet, compRule string) {
	switch id {
	case "antigravity":
		if cfgPath != "" && dirExists(cfgPath) {
			c1, d1 := inspectJSONMCPFileForOS(filepath.Join(cfgPath, ".mcp.json"), e.ExecutablePath, e.GOOS)
			c2, d2 := inspectJSONMCPFileForOS(filepath.Join(cfgPath, "mcp_config.json"), e.ExecutablePath, e.GOOS)
			conn = c1 || c2
			if c1 {
				drift = d1
			} else {
				drift = d2
			}
			if conn && !drift && fileExistsRegular(filepath.Join(cfgPath, "hooks.json")) {
				lc, ok := readJSONHooksSection(filepath.Join(cfgPath, "hooks.json"), "meow-pet-lifecycle")
				hc, hd := inspectHooksMapForOS(lc, []string{"PreToolUse", "PostToolUse"}, "antigravity", true, e.ExecutablePath, cfgPath, e.GOOS)
				drift = !ok || !hc || hd
			}
		}
		mag = cfgPath != "" && (isTargetManagedByMagpie(filepath.Join(cfgPath, ".mcp.json"), globalMag) || isSymlinkToMagpie(cfgPath))
		snippet = buildJSONSnippet(id, e.ExecutablePath, e.Port)
	case "claude-code":
		if cfgPath != "" {
			if hm, ok := readJSONHooksSection(cfgPath, "hooks"); ok {
				conn, drift = inspectHooksMapForOS(hm, claudeHookEvents, "claude-code", true, e.ExecutablePath, filepath.Dir(cfgPath), e.GOOS)
			}
			mag = isTargetManagedByMagpie(cfgPath, globalMag)
		}
		hooks := map[string]any{}
		for _, ev := range claudeHookEvents {
			hooks[ev] = []map[string]any{buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "claude-code")}
		}
		b, _ := json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
		snippet = string(b)
	case "cursor":
		if cfgPath != "" {
			mcpConn, mcpDrift := inspectJSONMCPFileForOS(cfgPath, e.ExecutablePath, e.GOOS)
			hooksPath := filepath.Join(filepath.Dir(cfgPath), "hooks.json")
			hm, _ := readJSONHooksSection(hooksPath, "hooks")
			hooksConn, hooksDrift := inspectHooksMapForOS(hm, cursorHookEvents, "cursor", false, e.ExecutablePath, filepath.Dir(hooksPath), e.GOOS)
			conn, mag = mcpConn || hooksConn, isTargetManagedByMagpie(cfgPath, globalMag)
			drift = conn && (!mcpConn || !hooksConn || mcpDrift || hooksDrift)
		}
		snippet = buildJSONSnippet(id, e.ExecutablePath, e.Port)
	case "opencode":
		if cfgPath != "" {
			conn, drift = inspectOpenCodeForOS(cfgPath, e.ExecutablePath, e.GOOS)
			mag = isTargetManagedByMagpie(cfgPath, globalMag)
		}
		b, _ := json.MarshalIndent(map[string]any{"mcp": map[string]any{"meowpet": buildOpenCodeMCPEntry(e.ExecutablePath, e.Port)}}, "", "  ")
		snippet, compRule = string(b), buildCompanionRuleText(id, e.Port)
	case "codex":
		if cfgPath != "" {
			codexRaw, _ := os.ReadFile(cfgPath)
			conn, drift = inspectCodexTOMLWithDirForOS(string(codexRaw), e.ExecutablePath, filepath.Dir(cfgPath), e.GOOS)
			mag = isTargetManagedByMagpie(cfgPath, globalMag)
		}
		snippet, compRule = buildCodexBlock(e.ExecutablePath, e.Port), buildCompanionRuleText(id, e.Port)
	default:
		if cfgPath != "" {
			conn, drift = inspectJSONMCPFileForOS(cfgPath, e.ExecutablePath, e.GOOS)
			mag = isTargetManagedByMagpie(cfgPath, globalMag)
		}
		snippet, compRule = buildJSONSnippet(id, e.ExecutablePath, e.Port), buildCompanionRuleText(id, e.Port)
	}
	return
}

func (e AgentEnv) connectAntigravity(cfgDir, snippet string) (string, string, error) {
	if _, err := os.Stat(filepath.Join(cfgDir, ".git")); err == nil {
		return "", "", errors.New("检测到目标插件目录含 .git 开发源码，已拒绝覆盖")
	}
	bak, err := e.createAgentBackup("antigravity", cfgDir)
	if err != nil {
		return "", "", err
	}
	flat := func(ev string) []map[string]any {
		return []map[string]any{buildHookCommandObj(e.ExecutablePath, e.GOOS, ev, "antigravity")}
	}
	three := func(ev string) []map[string]any {
		return []map[string]any{buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "antigravity")}
	}
	pluginManifest := map[string]any{
		"name":        "meow-pet",
		"displayName": "MeowPet",
		"version":     AppVersion,
		"description": "MeowPet 2.0 原生桌面猫宠插件",
		"mcpServers":  "./.mcp.json",
		"hooks":       "./hooks.json",
	}
	if err := atomicWriteJSON(filepath.Join(cfgDir, "plugin.json"), pluginManifest); err != nil {
		return "", "", err
	}
	if err := atomicWriteFile(filepath.Join(cfgDir, ".mcp.json"), []byte(snippet+"\n")); err != nil {
		return "", "", err
	}
	if fileExistsRegular(filepath.Join(cfgDir, "mcp_config.json")) {
		_ = atomicWriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(snippet+"\n"))
	}
	hooksManifest := map[string]any{
		"meow-pet-lifecycle": map[string]any{
			"enabled":        true,
			"SessionStart":   flat("SessionStart"),
			"PreInvocation":  flat("PreInvocation"),
			"PreToolUse":     three("PreToolUse"),
			"PostToolUse":    three("PostToolUse"),
			"PostInvocation": flat("PostInvocation"),
			"Stop":           flat("Stop"),
		},
	}
	return bak, "已写入 Antigravity 原生插件清单与三层工具钩子", atomicWriteJSON(filepath.Join(cfgDir, "hooks.json"), hooksManifest)
}

func stripHookEntriesForSource(hooksMap map[string]any, source string, threeLayer bool) {
	for ev, rawArr := range hooksMap {
		arr, ok := rawArr.([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, item := range arr {
			wm, ok := item.(map[string]any)
			if !ok {
				kept = append(kept, item)
				continue
			}
			if cmd, _ := wm["command"].(string); isMeowHookCommandForSource(cmd, source) {
				continue
			}
			if inner, hasInner := wm["hooks"].([]any); threeLayer && hasInner {
				var keptInner []any
				for _, h := range inner {
					hm, _ := h.(map[string]any)
					if cmd, _ := hm["command"].(string); !isMeowHookCommandForSource(cmd, source) {
						keptInner = append(keptInner, h)
					}
				}
				if len(keptInner) > 0 {
					wm["hooks"] = keptInner
					kept = append(kept, wm)
				}
				continue
			}
			kept = append(kept, wm)
		}
		if len(kept) > 0 {
			hooksMap[ev] = kept
		} else {
			delete(hooksMap, ev)
		}
	}
}

func (e AgentEnv) connectClaudeCode(cfgPath string) (string, string, error) {
	bak, _, err := e.editJSONConfig("claude-code", cfgPath, false, func(root map[string]any) {
		hm, _ := root["hooks"].(map[string]any)
		if hm == nil {
			hm = map[string]any{}
		}
		stripHookEntriesForSource(hm, "claude-code", true)
		for _, ev := range claudeHookEvents {
			arr, _ := hm[ev].([]any)
			hm[ev] = append(arr, buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "claude-code"))
		}
		root["hooks"] = hm
	})
	return bak, "已无损接入 Claude Code 六事件三层钩子", err
}

func (e AgentEnv) disconnectClaudeCode(cfgPath string) (string, string, error) {
	bak, existed, err := e.editJSONConfig("claude-code", cfgPath, true, func(root map[string]any) {
		if hm, ok := root["hooks"].(map[string]any); ok {
			stripHookEntriesForSource(hm, "claude-code", true)
			if len(hm) == 0 {
				delete(root, "hooks")
			}
		}
	})
	if !existed {
		return "", "配置文件不存在，无需清理", err
	}
	return bak, "已从 Claude Code 配置无损移除 MeowPet 钩子", err
}

func (e AgentEnv) connectCursor(mcpPath string) (string, string, error) {
	hooksPath := filepath.Join(filepath.Dir(mcpPath), "hooks.json")
	q := QuoteCommandPath(firstNonEmpty(e.ExecutablePath, "MeowPet"), e.GOOS)
	bak, _, err := e.editJSONConfig("cursor", mcpPath, false, func(root map[string]any) {
		upsertStandardMCPServer(root, "cursor", e.ExecutablePath, e.Port)
	})
	if err != nil {
		return "", "", err
	}
	_, _, err = e.editJSONConfig("cursor-hooks", hooksPath, false, func(root map[string]any) {
		if _, ok := root["version"]; !ok {
			root["version"] = 1
		}
		hm, _ := root["hooks"].(map[string]any)
		if hm == nil {
			hm = map[string]any{}
		}
		stripHookEntriesForSource(hm, "cursor", false)
		for _, ev := range cursorHookEvents {
			arr, _ := hm[ev].([]any)
			hm[ev] = append(arr, map[string]any{"command": fmt.Sprintf("%s hook %s --source cursor", q, ev)})
		}
		root["hooks"] = hm
	})
	return bak, "已无损接入 Cursor MCP 与单文件钩子", err
}

func (e AgentEnv) disconnectCursor(mcpPath string) (string, string, error) {
	hooksPath := filepath.Join(filepath.Dir(mcpPath), "hooks.json")
	bak, ex1, err := e.editJSONConfig("cursor", mcpPath, true, removeStandardMCPServer)
	if err != nil {
		return "", "", err
	}
	hBak, ex2, err := e.editJSONConfig("cursor-hooks", hooksPath, true, func(root map[string]any) {
		if hm, ok := root["hooks"].(map[string]any); ok {
			stripHookEntriesForSource(hm, "cursor", false)
		}
	})
	if !ex1 && !ex2 {
		return "", "配置文件不存在，无需清理", err
	}
	return firstNonEmpty(bak, hBak), "已从 Cursor 无损移除 MeowPet MCP 与钩子", err
}

func inspectOpenCodeForOS(cfgPath, exePath, goos string) (bool, bool) {
	mcpMap, ok := readJSONHooksSection(cfgPath, "mcp")
	if !ok || mcpMap == nil {
		return false, false
	}
	entry, ok := mcpMap["meowpet"].(map[string]any)
	if !ok {
		entry, ok = mcpMap["meow-pet"].(map[string]any)
	}
	if !ok {
		return false, false
	}
	var cmdSlice []string
	if arr, ok := entry["command"].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok {
				cmdSlice = append(cmdSlice, s)
			}
		}
	}
	mdRaw, mdErr := os.ReadFile(filepath.Join(filepath.Dir(cfgPath), "AGENTS.md"))
	hasAnchor := mdErr == nil &&
		strings.Contains(string(mdRaw), companionAnchorBegin) &&
		strings.Contains(string(mdRaw), companionAnchorEnd)
	drift := len(cmdSlice) == 0 || !hasAnchor ||
		!isValidMCPCommandTargetForOS(cmdSlice[0], cmdSlice[1:], exePath, filepath.Dir(cfgPath), goos)
	return true, drift
}

func (e AgentEnv) connectOpenCode(cfgPath string) (string, string, error) {
	agentsPath := filepath.Join(filepath.Dir(cfgPath), "AGENTS.md")
	bak, _, err := e.editJSONConfig("opencode", cfgPath, false, func(root map[string]any) {
		mcpMap, _ := root["mcp"].(map[string]any)
		if mcpMap == nil {
			mcpMap = map[string]any{}
		}
		delete(mcpMap, "meow-pet")
		mcpMap["meowpet"] = buildOpenCodeMCPEntry(e.ExecutablePath, e.Port)
		root["mcp"] = mcpMap
	})
	if err != nil {
		return "", "", err
	}
	_, _ = e.createAgentBackup("opencode-agents", agentsPath)
	return bak, "已无损接入 OpenCode MCP 与伴读规则锚点", upsertCompanionAgentsMD(agentsPath, "opencode", e.Port)
}

func (e AgentEnv) disconnectOpenCode(cfgPath string) (string, string, error) {
	agentsPath := filepath.Join(filepath.Dir(cfgPath), "AGENTS.md")
	bak, exCfg, err := e.editJSONConfig("opencode", cfgPath, true, func(root map[string]any) {
		if mcpMap, ok := root["mcp"].(map[string]any); ok {
			delete(mcpMap, "meowpet")
			delete(mcpMap, "meow-pet")
		}
	})
	if err != nil || (!exCfg && !fileExistsRegular(agentsPath)) {
		return "", "配置文件不存在，无需清理", err
	}
	if fileExistsRegular(agentsPath) {
		mdBak, _ := e.createAgentBackup("opencode-agents", agentsPath)
		bak, err = firstNonEmpty(bak, mdBak), removeCompanionAgentsMD(agentsPath)
	}
	return bak, "已从 OpenCode 无损移除 MeowPet MCP 与伴读锚点", err
}

func upsertStandardMCPServer(root map[string]any, cid, exePath string, port int) {
	srvs, _ := root["mcpServers"].(map[string]any)
	if srvs == nil {
		srvs = map[string]any{}
	}
	delete(srvs, "meow-pet")
	srvs["meowpet"] = map[string]any{
		"command": exePath,
		"args":    []string{"mcp"},
		"env": map[string]string{
			"MEOW_PET_CLIENT": cid,
			"MEOW_PET_PORT":   strconv.Itoa(port),
		},
	}
	root["mcpServers"] = srvs
}

func removeStandardMCPServer(root map[string]any) {
	if srvs, ok := root["mcpServers"].(map[string]any); ok {
		delete(srvs, "meowpet")
		delete(srvs, "meow-pet")
	}
}
