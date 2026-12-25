package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	companionAnchorBegin  = "<!-- >>> meowpet-companion >>> -->"
	companionAnchorEnd    = "<!-- <<< meowpet-companion <<< -->"
	antigravityPluginDesc = "在电脑桌角养一只陪你办公的小猫：支持传自家猫咪照片做成桌面伙伴，也能按需联动 AI 工作状态。"
	msgNoConfigCleanup    = "配置文件不存在，无需清理"
)

func jsonIndentStr(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func removeMeowKeys(m jsonMap) {
	delete(m, "meowpet")
	delete(m, "meow-pet")
}

func agentsMDPath(cfgPath string) string { return filepath.Join(filepath.Dir(cfgPath), "AGENTS.md") }

var (
	antigravityFlatHookEvents       = []string{"SessionStart", "PreInvocation", "PostInvocation", "Stop"}
	antigravityThreeLayerHookEvents = []string{"PreToolUse", "PostToolUse"}
	antigravitySuggestedPrompts     = []string{
		"/meow-pet 启动喵宠或打开猫咪工坊",
		"让桌面上的大黑冒个气泡跟我打个招呼",
		"把我发给你的猫咪照片做成桌面小猫并换上桌",
	}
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

func ensureSubMap(root jsonMap, key string) jsonMap {
	m, _ := root[key].(jsonMap)
	if m == nil {
		m = jsonMap{}
	}
	root[key] = m
	return m
}

func upsertAnchoredBlock(text, begin, end, block string, cleanFallback func(string) string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	sIdx, eIdx := strings.Index(text, begin), strings.Index(text, end)
	if sIdx >= 0 && eIdx > sIdx {
		return strings.TrimRight(text[:sIdx]+block+text[eIdx+len(end):], "\n") + "\n"
	}
	base := text
	if cleanFallback != nil {
		base = cleanFallback(text)
	}
	if trimStr(base) == "" {
		return block + "\n"
	}
	return strings.TrimRight(base, "\n") + "\n\n" + block + "\n"
}

func hasCompanionAgentsAnchor(configDir string) bool {
	if trimStr(configDir) == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(configDir, "AGENTS.md"))
	if err != nil {
		return false
	}
	text := string(raw)
	sIdx, eIdx := strings.Index(text, companionAnchorBegin), strings.Index(text, companionAnchorEnd)
	return sIdx >= 0 && eIdx > sIdx
}

func upsertCompanionAgentsMD(mdPath, clientID string, port int) error {
	raw, _ := os.ReadFile(mdPath)
	block := fmt.Sprintf("%s\n## MeowPet 桌面伴读协议\n%s\n%s", companionAnchorBegin, buildCompanionRuleText(clientID, port), companionAnchorEnd)
	return atomicWriteFile(mdPath, []byte(upsertAnchoredBlock(string(raw), companionAnchorBegin, companionAnchorEnd, block, nil)))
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
	out := trimStr(text[:sIdx] + text[eIdx+len(companionAnchorEnd):])
	if out != "" {
		out += "\n"
	}
	return atomicWriteFile(mdPath, []byte(out))
}

func BuildAIRelaySnippet(clientID, exePath, goos string, port int) string {
	if port <= 0 {
		port = DefaultPort
	}
	cid := firstNonEmpty(lowerTrim(clientID), "universal")
	exe := firstNonEmpty(trimStr(exePath), "MeowPet")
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

func buildOpenCodeMCPEntry(exePath string, port int) jsonMap {
	return jsonMap{
		"type": "local", "command": []string{exePath, "mcp"}, "enabled": true,
		"environment": map[string]string{"MEOW_PET_CLIENT": "opencode", "MEOW_PET_PORT": strconv.Itoa(port)},
	}
}

func buildThreeLayerHookMatcher(exePath, goos, ev, source string) jsonMap {
	return jsonMap{"matcher": ".*", "hooks": []jsonMap{buildHookCommandObj(exePath, goos, ev, source)}}
}

func buildHookCommandStr(exePath, goos, ev, source string) string {
	return fmt.Sprintf("%s hook %s --source %s", QuoteCommandPath(firstNonEmpty(exePath, "MeowPet"), goos), ev, source)
}

func buildHookCommandObj(exePath, goos, ev, source string) jsonMap {
	return jsonMap{"type": "command", "timeout": 5, "command": buildHookCommandStr(exePath, goos, ev, source)}
}

func isMeowHookCommandForSource(cmdStr, source string) bool {
	low := strings.ToLower(cmdStr)
	return strings.Contains(low, "--source "+strings.ToLower(source)) && strings.Contains(low, " hook ")
}

func extractExeFromHookCommand(cmdStr string) string {
	s := trimStr(cmdStr)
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

func (e AgentEnv) editJSONConfig(backupID, cfgPath string, skipMissing bool, mut func(jsonMap)) (string, bool, error) {
	if skipMissing && !fileExistsRegular(cfgPath) {
		return "", false, nil
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false, err
	}
	root := jsonMap{}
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

func inspectHooksMapForOS(hooksMap jsonMap, events []string, source string, threeLayer bool, exePath, dir, goos string) (bool, bool) {
	matched, anyDrift := 0, false
	for _, ev := range events {
		arr, _ := hooksMap[ev].([]any)
		evFound, wantHookArg := false, " hook "+strings.ToLower(ev)+" "
		for _, item := range arr {
			im, _ := item.(jsonMap)
			var candidates []any
			if threeLayer {
				candidates, _ = im["hooks"].([]any)
			} else {
				candidates = []any{im}
			}
			for _, c := range candidates {
				cm, _ := c.(jsonMap)
				if cmd, _ := cm["command"].(string); isMeowHookCommandForSource(cmd, source) {
					evFound = true
					validTarget := isValidMCPCommandTargetForOS(extractExeFromHookCommand(cmd), exePath, dir, goos)
					if !validTarget || !strings.Contains(strings.ToLower(cmd), wantHookArg) {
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

func readJSONHooksSection(p, key string) (jsonMap, bool) {
	raw, err := os.ReadFile(p)
	var root jsonMap
	if err != nil || json.Unmarshal(stripJSONComments(raw), &root) != nil {
		return nil, false
	}
	hm, _ := root[key].(jsonMap)
	return hm, true
}

func inspectAntigravityForOS(cfgDir, exePath, goos string) (conn, drift bool) {
	if cfgDir == "" || !dirExists(cfgDir) {
		return false, false
	}
	c1, d1 := inspectJSONMCPFileForOS(filepath.Join(cfgDir, ".mcp.json"), exePath, goos)
	c2, d2 := inspectJSONMCPFileForOS(filepath.Join(cfgDir, "mcp_config.json"), exePath, goos)
	mcpConn, mcpDrift := c1 || c2, d1 || d2

	lc, ok := readJSONHooksSection(filepath.Join(cfgDir, "hooks.json"), "meow-pet-lifecycle")
	flatConn, flatDrift := inspectHooksMapForOS(lc, antigravityFlatHookEvents, "antigravity", false, exePath, cfgDir, goos)
	threeConn, threeDrift := inspectHooksMapForOS(lc, antigravityThreeLayerHookEvents, "antigravity", true, exePath, cfgDir, goos)
	hooksConn := ok && (flatConn || threeConn)
	enabledOK := true
	if en, hasEn := lc["enabled"].(bool); hasEn && !en {
		enabledOK = false
	}
	hooksValid := ok && enabledOK && flatConn && !flatDrift && threeConn && !threeDrift
	conn = mcpConn || hooksConn
	return conn, conn && (!mcpConn || mcpDrift || !hooksValid)
}

func (e AgentEnv) inspectClientSpec(id, cfgPath string, globalMag bool) (conn, drift, mag bool, snippet, compRule string) {
	if id != "antigravity" && cfgPath != "" {
		mag = isTargetManagedByMagpie(cfgPath, globalMag)
	}
	switch id {
	case "antigravity":
		conn, drift = inspectAntigravityForOS(cfgPath, e.ExecutablePath, e.GOOS)
		mag = cfgPath != "" && (isTargetManagedByMagpie(filepath.Join(cfgPath, "mcp_config.json"), globalMag) ||
			isTargetManagedByMagpie(filepath.Join(cfgPath, ".mcp.json"), globalMag) ||
			isSymlinkToMagpie(cfgPath))
		snippet = buildJSONSnippet(id, e.ExecutablePath, e.Port)
	case "claude-code":
		if hm, ok := readJSONHooksSection(cfgPath, "hooks"); cfgPath != "" && ok {
			conn, drift = inspectHooksMapForOS(hm, claudeHookEvents, "claude-code", true, e.ExecutablePath, filepath.Dir(cfgPath), e.GOOS)
		}
		hooks := jsonMap{}
		for _, ev := range claudeHookEvents {
			hooks[ev] = []jsonMap{buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "claude-code")}
		}
		snippet = jsonIndentStr(jsonMap{"hooks": hooks})
	case "cursor":
		if cfgPath != "" {
			mcpConn, mcpDrift := inspectJSONMCPFileForOS(cfgPath, e.ExecutablePath, e.GOOS)
			hooksPath := filepath.Join(filepath.Dir(cfgPath), "hooks.json")
			hm, _ := readJSONHooksSection(hooksPath, "hooks")
			hooksConn, hooksDrift := inspectHooksMapForOS(hm, cursorHookEvents, "cursor", false, e.ExecutablePath, filepath.Dir(hooksPath), e.GOOS)
			conn, drift = mcpConn || hooksConn, (mcpConn || hooksConn) && (!mcpConn || !hooksConn || mcpDrift || hooksDrift)
		}
		snippet = buildJSONSnippet(id, e.ExecutablePath, e.Port)
	case "opencode":
		if cfgPath != "" {
			conn, drift = inspectOpenCodeForOS(cfgPath, e.ExecutablePath, e.GOOS)
		}
		snippet, compRule = jsonIndentStr(jsonMap{"mcp": jsonMap{"meowpet": buildOpenCodeMCPEntry(e.ExecutablePath, e.Port)}}), buildCompanionRuleText(id, e.Port)
	case "codex":
		if cfgPath != "" {
			codexRaw, _ := os.ReadFile(cfgPath)
			conn, drift = inspectCodexTOMLWithDirForOS(string(codexRaw), e.ExecutablePath, filepath.Dir(cfgPath), e.GOOS)
		}
		snippet, compRule = buildCodexBlock(e.ExecutablePath, e.Port), buildCompanionRuleText(id, e.Port)
	default:
		if cfgPath != "" {
			conn, drift = inspectJSONMCPFileForOS(cfgPath, e.ExecutablePath, e.GOOS)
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
	pluginManifest := jsonMap{
		"name":             "meow-pet",
		"displayName":      "MeowPet",
		"version":          AppVersion,
		"description":      antigravityPluginDesc,
		"mcpServers":       "./mcp_config.json",
		"hooks":            "./hooks.json",
		"suggestedPrompts": slices.Clone(antigravitySuggestedPrompts),
	}
	if err := atomicWriteJSON(filepath.Join(cfgDir, "plugin.json"), pluginManifest); err != nil {
		return "", "", err
	}
	for _, fn := range []string{"mcp_config.json", ".mcp.json"} {
		if err := atomicWriteFile(filepath.Join(cfgDir, fn), []byte(snippet+"\n")); err != nil {
			return "", "", err
		}
	}
	lifecycle := jsonMap{"enabled": true}
	for _, ev := range antigravityFlatHookEvents {
		lifecycle[ev] = []jsonMap{buildHookCommandObj(e.ExecutablePath, e.GOOS, ev, "antigravity")}
	}
	for _, ev := range antigravityThreeLayerHookEvents {
		lifecycle[ev] = []jsonMap{buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "antigravity")}
	}
	hooksManifest := jsonMap{"meow-pet-lifecycle": lifecycle}
	return bak, "已写入 Antigravity 原生插件清单与六事件工具钩子", atomicWriteJSON(filepath.Join(cfgDir, "hooks.json"), hooksManifest)
}

func (e AgentEnv) connectCodex(cfgPath string) (string, string, error) {
	existingRaw, _ := os.ReadFile(cfgPath)
	bak, err := e.createAgentBackup("codex", cfgPath)
	if err != nil {
		return "", "", err
	}
	agentsPath := agentsMDPath(cfgPath)
	_, _ = e.createAgentBackup("codex-agents", agentsPath)
	next := upsertAnchoredBlock(string(existingRaw), codexAnchorBegin, codexAnchorEnd, buildCodexBlock(e.ExecutablePath, e.Port), stripMeowFromCodexTOML)
	if err := atomicWriteFile(cfgPath, []byte(next)); err != nil {
		return "", "", err
	}
	return bak, "已无损接入 Codex 配置与伴读规则锚点", upsertCompanionAgentsMD(agentsPath, "codex", e.Port)
}

func (e AgentEnv) disconnectCodex(cfgPath string) (string, string, error) {
	agentsPath := agentsMDPath(cfgPath)
	raw, err := os.ReadFile(cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		_ = removeCompanionAgentsMD(agentsPath)
		return "", msgNoConfigCleanup, nil
	}
	if err != nil {
		return "", "", err
	}
	bak, err := e.createAgentBackup("codex", cfgPath)
	if err != nil {
		return "", "", err
	}
	_, _ = e.createAgentBackup("codex-agents", agentsPath)
	cleaned := stripMeowFromCodexTOML(string(raw))
	outContent := ""
	if trimStr(cleaned) != "" {
		outContent = cleaned + "\n"
	}
	if err := atomicWriteFile(cfgPath, []byte(outContent)); err != nil {
		return "", "", err
	}
	return bak, "已从 Codex 配置无损移除 MeowPet", removeCompanionAgentsMD(agentsPath)
}

func stripHookEntriesForSource(hooksMap jsonMap, source string, threeLayer bool) {
	for ev, rawArr := range hooksMap {
		arr, ok := rawArr.([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, item := range arr {
			wm, ok := item.(jsonMap)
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
					hm, _ := h.(jsonMap)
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
	bak, _, err := e.editJSONConfig("claude-code", cfgPath, false, func(root jsonMap) {
		hm := ensureSubMap(root, "hooks")
		stripHookEntriesForSource(hm, "claude-code", true)
		for _, ev := range claudeHookEvents {
			arr, _ := hm[ev].([]any)
			hm[ev] = append(arr, buildThreeLayerHookMatcher(e.ExecutablePath, e.GOOS, ev, "claude-code"))
		}
	})
	return bak, "已无损接入 Claude Code 六事件三层钩子", err
}

func (e AgentEnv) disconnectClaudeCode(cfgPath string) (string, string, error) {
	bak, existed, err := e.editJSONConfig("claude-code", cfgPath, true, func(root jsonMap) {
		if hm, ok := root["hooks"].(jsonMap); ok {
			stripHookEntriesForSource(hm, "claude-code", true)
			if len(hm) == 0 {
				delete(root, "hooks")
			}
		}
	})
	if !existed {
		return "", msgNoConfigCleanup, err
	}
	return bak, "已从 Claude Code 配置无损移除 MeowPet 钩子", err
}

func (e AgentEnv) connectCursor(mcpPath string) (string, string, error) {
	hooksPath := filepath.Join(filepath.Dir(mcpPath), "hooks.json")
	bak, _, err := e.editJSONConfig("cursor", mcpPath, false, func(root jsonMap) {
		upsertStandardMCPServer(root, "cursor", e.ExecutablePath, e.Port)
	})
	if err != nil {
		return "", "", err
	}
	_, _, err = e.editJSONConfig("cursor-hooks", hooksPath, false, func(root jsonMap) {
		if _, ok := root["version"]; !ok {
			root["version"] = 1
		}
		hm := ensureSubMap(root, "hooks")
		stripHookEntriesForSource(hm, "cursor", false)
		for _, ev := range cursorHookEvents {
			arr, _ := hm[ev].([]any)
			hm[ev] = append(arr, jsonMap{"command": buildHookCommandStr(e.ExecutablePath, e.GOOS, ev, "cursor")})
		}
	})
	return bak, "已无损接入 Cursor MCP 与单文件钩子", err
}

func (e AgentEnv) disconnectCursor(mcpPath string) (string, string, error) {
	hooksPath := filepath.Join(filepath.Dir(mcpPath), "hooks.json")
	bak, ex1, err := e.editJSONConfig("cursor", mcpPath, true, removeStandardMCPServer)
	if err != nil {
		return "", "", err
	}
	hBak, ex2, err := e.editJSONConfig("cursor-hooks", hooksPath, true, func(root jsonMap) {
		if hm, ok := root["hooks"].(jsonMap); ok {
			stripHookEntriesForSource(hm, "cursor", false)
		}
	})
	if !ex1 && !ex2 {
		return "", msgNoConfigCleanup, err
	}
	return firstNonEmpty(bak, hBak), "已从 Cursor 无损移除 MeowPet MCP 与钩子", err
}

func inspectOpenCodeForOS(cfgPath, exePath, goos string) (bool, bool) {
	mcpMap, ok := readJSONHooksSection(cfgPath, "mcp")
	if !ok || mcpMap == nil {
		return false, false
	}
	entry, ok := lookupMeowEntry(mcpMap)
	if !ok {
		return false, false
	}
	var cmd0 string
	if arr, ok := entry["command"].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok {
				cmd0 = s
				break
			}
		}
	}
	cfgDir := filepath.Dir(cfgPath)
	return true, cmd0 == "" || !hasCompanionAgentsAnchor(cfgDir) || !isValidMCPCommandTargetForOS(cmd0, exePath, cfgDir, goos)
}

func (e AgentEnv) connectOpenCode(cfgPath string) (string, string, error) {
	agentsPath := agentsMDPath(cfgPath)
	bak, _, err := e.editJSONConfig("opencode", cfgPath, false, func(root jsonMap) {
		m := ensureSubMap(root, "mcp")
		removeMeowKeys(m)
		m["meowpet"] = buildOpenCodeMCPEntry(e.ExecutablePath, e.Port)
	})
	if err != nil {
		return "", "", err
	}
	_, _ = e.createAgentBackup("opencode-agents", agentsPath)
	return bak, "已无损接入 OpenCode MCP 与伴读规则锚点", upsertCompanionAgentsMD(agentsPath, "opencode", e.Port)
}

func (e AgentEnv) disconnectOpenCode(cfgPath string) (string, string, error) {
	agentsPath := agentsMDPath(cfgPath)
	bak, exCfg, err := e.editJSONConfig("opencode", cfgPath, true, func(root jsonMap) {
		if m, ok := root["mcp"].(jsonMap); ok {
			removeMeowKeys(m)
		}
	})
	if err != nil || (!exCfg && !fileExistsRegular(agentsPath)) {
		return "", msgNoConfigCleanup, err
	}
	if fileExistsRegular(agentsPath) {
		mdBak, _ := e.createAgentBackup("opencode-agents", agentsPath)
		bak, err = firstNonEmpty(bak, mdBak), removeCompanionAgentsMD(agentsPath)
	}
	return bak, "已从 OpenCode 无损移除 MeowPet MCP 与伴读锚点", err
}

func upsertStandardMCPServer(root jsonMap, cid, exePath string, port int) {
	srvs := ensureSubMap(root, "mcpServers")
	removeMeowKeys(srvs)
	srvs["meowpet"] = buildStandardMCPEntry(cid, exePath, port)
}

func removeStandardMCPServer(root jsonMap) {
	if srvs, ok := root["mcpServers"].(jsonMap); ok {
		removeMeowKeys(srvs)
	}
}
