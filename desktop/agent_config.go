package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	codexAnchorBegin = "# >>> meowpet-mcp >>>"
	codexAnchorEnd   = "# <<< meowpet-mcp <<<"
)

type AgentEnv struct {
	HomeDir, MeowHomeDir, ExecutablePath, GOOS string
	Port                                       int
}

type AgentClientStatus struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Mode            string `json:"mode"`
	Installed       bool   `json:"installed"`
	Connected       bool   `json:"connected"`
	PathDrift       bool   `json:"pathDrift"`
	ManagedByMagpie bool   `json:"managedByMagpie"`
	ConfigPath      string `json:"configPath"`
	Detail          string `json:"detail"`
	Snippet         string `json:"snippet"`
	CompanionRule   string `json:"companionRule,omitempty"`
}

type AgentStatusResponse struct {
	OK               bool                `json:"ok"`
	ExecutablePath   string              `json:"executablePath"`
	InApplications   bool                `json:"inApplications"`
	Platform         string              `json:"platform"`
	MagpieDetected   bool                `json:"magpieDetected"`
	UniversalSnippet string              `json:"universalSnippet,omitempty"`
	Clients          []AgentClientStatus `json:"clients"`
}

type AgentActionRequest struct {
	Client string `json:"client"`
	Force  bool   `json:"force"`
}

type AgentConflictError struct{ Client, Snippet, Msg string }

func (e *AgentConflictError) Error() string { return e.Msg }

func DefaultAgentEnv(meowHome string, port int) AgentEnv {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	fallbackMeowHome := ""
	if home != "" {
		fallbackMeowHome = filepath.Join(home, ".meow-pet")
	}
	meowHome = firstNonEmpty(strings.TrimSpace(meowHome), fallbackMeowHome)
	effPort := DefaultPort
	if port > 0 {
		effPort = port
	}
	return AgentEnv{
		HomeDir:        home,
		MeowHomeDir:    meowHome,
		ExecutablePath: exe,
		Port:           effPort,
		GOOS:           runtime.GOOS,
	}
}

func cleanPathForOS(rawPath, goos string) string {
	s := strings.TrimSpace(rawPath)
	if s == "" {
		return ""
	}
	if !strings.EqualFold(goos, "windows") {
		return filepath.Clean(s)
	}
	isUNC := strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//")
	win := strings.ReplaceAll(path.Clean(strings.ReplaceAll(s, `\`, "/")), "/", `\`)
	if isUNC && !strings.HasPrefix(win, `\\`) {
		win = `\` + win
	}
	if len(win) == 2 && win[1] == ':' {
		return win + `\`
	}
	return win
}

func pathsEqualForOS(a, b, goos string) bool {
	ca, cb := cleanPathForOS(a, goos), cleanPathForOS(b, goos)
	if ca == "" || cb == "" {
		return false
	}
	if strings.EqualFold(goos, "windows") {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func isAbsPathForOS(p, goos string) bool {
	s := strings.TrimSpace(p)
	if !strings.EqualFold(goos, "windows") {
		return filepath.IsAbs(s)
	}
	hasDrive := len(s) >= 3 &&
		((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) &&
		s[1] == ':' && (s[2] == '\\' || s[2] == '/')
	return hasDrive || strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//")
}

func joinPathForOS(dir, rel, goos string) string {
	if strings.EqualFold(goos, "windows") {
		joined := strings.TrimRight(dir, `\/`) + "\\" + strings.TrimLeft(rel, `\/`)
		return cleanPathForOS(joined, "windows")
	}
	return filepath.Join(dir, rel)
}

func (e AgentEnv) normalized() AgentEnv {
	if e.Port <= 0 {
		e.Port = DefaultPort
	}
	e.GOOS = firstNonEmpty(e.GOOS, runtime.GOOS)
	fallbackMeowHome := ""
	if e.HomeDir != "" {
		fallbackMeowHome = filepath.Join(e.HomeDir, ".meow-pet")
	}
	e.MeowHomeDir = firstNonEmpty(e.MeowHomeDir, fallbackMeowHome)
	if e.ExecutablePath != "" {
		e.ExecutablePath = cleanPathForOS(e.ExecutablePath, e.GOOS)
	}
	return e
}

func (e AgentEnv) isInApplications() bool {
	if strings.EqualFold(e.GOOS, "windows") {
		p := strings.TrimSpace(e.ExecutablePath)
		low := strings.ToLower(strings.ReplaceAll(p, "/", `\`))
		return p != "" && !strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, "//") &&
			!strings.Contains(low, `\appdata\local\temp\`) &&
			!strings.Contains(low, `\windows\temp\`) &&
			!strings.Contains(low, `\downloads\`)
	}
	sl := filepath.ToSlash(filepath.Clean(e.ExecutablePath))
	if strings.HasPrefix(sl, "/Applications/") {
		return true
	}
	if e.HomeDir != "" {
		homeApps := filepath.ToSlash(filepath.Join(e.HomeDir, "Applications")) + "/"
		return strings.HasPrefix(sl, homeApps)
	}
	return false
}

func isSymlinkToMagpie(p string) bool {
	for _, cand := range []string{p, filepath.Dir(p)} {
		if fi, err := os.Lstat(cand); err == nil && (fi.Mode()&os.ModeSymlink) != 0 {
			if dest, lerr := os.Readlink(cand); lerr == nil && strings.Contains(strings.ToLower(dest), "magpie") {
				return true
			}
		}
	}
	return false
}

func isTargetManagedByMagpie(targetPath string, globalMagpie bool) bool {
	if globalMagpie || isSymlinkToMagpie(targetPath) {
		return true
	}
	raw, err := os.ReadFile(targetPath)
	low := strings.ToLower(string(raw))
	return err == nil && (strings.Contains(low, "magpie:begin") || strings.Contains(low, "managed by magpie"))
}

func stripJSONComments(raw []byte) []byte {
	var out bytes.Buffer
	inStr, esc, n := false, false, len(raw)
	for i := 0; i < n; i++ {
		c := raw[i]
		if inStr {
			out.WriteByte(c)
			esc, inStr = !esc && c == '\\', esc || c != '"'
		} else if c == '"' {
			inStr = true
			out.WriteByte(c)
		} else if c == '/' && i+1 < n && raw[i+1] == '/' {
			for i += 2; i < n && raw[i] != '\n'; i++ {
			}
			if i < n {
				out.WriteByte('\n')
			}
		} else if c == '/' && i+1 < n && raw[i+1] == '*' {
			for i += 2; i+1 < n && !(raw[i] == '*' && raw[i+1] == '/'); i++ {
			}
			i++
		} else {
			out.WriteByte(c)
		}
	}
	return out.Bytes()
}

func buildCodexBlock(exePath string, port int) string {
	return fmt.Sprintf(
		"%s\n[mcp_servers.meowpet]\ncommand = %s\nargs = [\"mcp\"]\n\n[mcp_servers.meowpet.env]\nMEOW_PET_CLIENT = \"codex\"\nMEOW_PET_PORT = %q\n%s",
		codexAnchorBegin, strconv.Quote(exePath), strconv.Itoa(port), codexAnchorEnd,
	)
}

func buildJSONSnippet(clientID, exePath string, port int) string {
	payload := map[string]any{
		"mcpServers": map[string]any{
			"meowpet": map[string]any{
				"command": exePath,
				"args":    []string{"mcp"},
				"env": map[string]string{
					"MEOW_PET_CLIENT": clientID,
					"MEOW_PET_PORT":   strconv.Itoa(port),
				},
			},
		},
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b)
}

func parseTOMLStringArray(raw string) []string {
	s := strings.TrimSpace(raw)
	l, r := strings.IndexByte(s, '['), strings.LastIndexByte(s, ']')
	if l < 0 || r <= l {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(s[l:r+1]), &out) == nil {
		return out
	}
	for _, part := range strings.Split(s[l+1:r], ",") {
		tok := strings.TrimSpace(part)
		if uq, err := strconv.Unquote(tok); err == nil {
			out = append(out, uq)
		} else if tr := strings.Trim(tok, `"'`); tr != "" {
			out = append(out, tr)
		}
	}
	return out
}

func isValidMCPCommandTarget(cmd string, args []string, exePath, configDir string) bool {
	return isValidMCPCommandTargetForOS(cmd, args, exePath, configDir, runtime.GOOS)
}

func isValidMCPCommandTargetForOS(cmd string, _ []string, exePath, configDir, goos string) bool {
	cmd, goos = strings.TrimSpace(cmd), firstNonEmpty(goos, runtime.GOOS)
	if cmd == "" {
		return false
	}
	if strings.TrimSpace(exePath) != "" {
		if pathsEqualForOS(cmd, exePath, goos) {
			return true
		}
		if !isAbsPathForOS(cmd, goos) && configDir != "" {
			return pathsEqualForOS(joinPathForOS(configDir, cmd, goos), exePath, goos)
		}
		return false
	}
	if fileExistsRegular(cmd) {
		return true
	}
	return !isAbsPathForOS(cmd, goos) && configDir != "" && fileExistsRegular(filepath.Join(configDir, cmd))
}

func inspectCodexTOML(raw, exePath string) (bool, bool) {
	return inspectCodexTOMLWithDirForOS(raw, exePath, "", runtime.GOOS)
}

func inspectCodexTOMLWithDir(raw, exePath, configDir string) (bool, bool) {
	return inspectCodexTOMLWithDirForOS(raw, exePath, configDir, runtime.GOOS)
}

func inspectCodexTOMLWithDirForOS(raw, exePath, configDir, goos string) (connected, drift bool) {
	inAnchor, inTable, inSubTable, cmdVal := false, false, false, ""
	var argsVal []string
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		tr := strings.TrimSpace(ln)
		if tr == codexAnchorBegin || tr == codexAnchorEnd {
			inAnchor = tr == codexAnchorBegin
			inSubTable = false
			connected = connected || tr == codexAnchorBegin
		} else if strings.HasPrefix(tr, "[") && strings.HasSuffix(tr, "]") {
			sec := strings.ToLower(strings.TrimSpace(tr[1 : len(tr)-1]))
			inTable = sec == "mcp_servers.meowpet" || sec == "mcp_servers.meow-pet"
			inSubTable = strings.HasPrefix(sec, "mcp_servers.meowpet.") || strings.HasPrefix(sec, "mcp_servers.meow-pet.")
			connected = connected || inTable
		} else if (inTable || (inAnchor && !inSubTable)) && strings.Contains(tr, "=") {
			eq := strings.IndexByte(tr, '=')
			key, val := strings.TrimSpace(tr[:eq]), strings.TrimSpace(tr[eq+1:])
			if key == "command" {
				if uq, err := strconv.Unquote(val); err == nil {
					cmdVal = uq
				} else {
					cmdVal = strings.Trim(val, `"'`)
				}
			} else if key == "args" {
				argsVal = parseTOMLStringArray(val)
			}
		}
	}
	return connected, connected && !isValidMCPCommandTargetForOS(cmdVal, argsVal, exePath, configDir, goos)
}

func stripMeowFromCodexTOML(raw string) string {
	var out, pending []string
	inAnchor, inTable := false, false
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		tr := strings.TrimSpace(ln)
		if tr == codexAnchorBegin || tr == codexAnchorEnd {
			inAnchor = tr == codexAnchorBegin
		} else if !inAnchor && strings.HasPrefix(tr, "[") && strings.HasSuffix(tr, "]") {
			sec := strings.ToLower(strings.TrimSpace(tr[1 : len(tr)-1]))
			isMeow := sec == "mcp_servers.meowpet" || sec == "mcp_servers.meow-pet" ||
				strings.HasPrefix(sec, "mcp_servers.meowpet.") || strings.HasPrefix(sec, "mcp_servers.meow-pet.")
			if inTable && !isMeow && len(pending) > 0 {
				out = append(out, pending...)
			}
			pending, inTable = nil, isMeow
			if !isMeow {
				out = append(out, ln)
			}
		} else if !inAnchor && inTable {
			if strings.HasPrefix(tr, "#") {
				pending = append(pending, ln)
			} else if tr != "" {
				pending = nil
			}
		} else if !inAnchor {
			out = append(out, ln)
		}
	}
	return strings.TrimRight(strings.Join(append(out, pending...), "\n"), "\n")
}

func inspectJSONMCPFile(p, exePath string) (bool, bool) {
	return inspectJSONMCPFileForOS(p, exePath, runtime.GOOS)
}

func inspectJSONMCPFileForOS(p, exePath, goos string) (bool, bool) {
	raw, err := os.ReadFile(p)
	var root map[string]any
	if err != nil || json.Unmarshal(stripJSONComments(raw), &root) != nil {
		return false, false
	}
	srvs, _ := root["mcpServers"].(map[string]any)
	entry, ok := srvs["meowpet"].(map[string]any)
	if !ok {
		entry, ok = srvs["meow-pet"].(map[string]any)
	}
	if !ok {
		return false, false
	}
	cmd, _ := entry["command"].(string)
	var args []string
	if rawArgs, ok := entry["args"].([]any); ok {
		for _, item := range rawArgs {
			if s, ok := item.(string); ok {
				args = append(args, s)
			}
		}
	}
	return true, !isValidMCPCommandTargetForOS(cmd, args, exePath, filepath.Dir(p), goos)
}

func statusDetailText(inst, conn, drift, mag bool) string {
	switch {
	case mag && !conn:
		return "检测到由 Magpie 统一接管配置，建议复制片段至 Magpie 注册"
	case conn && drift:
		return "原程序位置已移动或删除，点右侧按钮更新即可恢复"
	case conn:
		return "已正常联动，无需额外配置"
	case inst:
		return "已检测到本机客户端，支持无损一键接入"
	default:
		return "本机暂未检测到配置目录，仍可写入或复制配置片段"
	}
}

func (env AgentEnv) Status() AgentStatusResponse {
	e := env.normalized()
	realHome, _ := os.UserHomeDir()
	isRealHome := e.HomeDir != "" && realHome != "" && pathsEqualForOS(e.HomeDir, realHome, e.GOOS)
	magpieDir := filepath.Join(e.HomeDir, ".config", "magpie")
	globalMag := e.HomeDir != "" && (dirExists(magpieDir) || fileExistsRegular(filepath.Join(magpieDir, "library.json")))
	specs := AllAgentSpecs()
	clients, anyMagpie := make([]AgentClientStatus, 0, len(specs)), globalMag
	for _, spec := range specs {
		if !spec.WorkshopVisible {
			continue
		}
		installed := HasInstalledClientConfigDir(spec.ID, e.HomeDir) ||
			FindInstalledClientAppPathForOS(spec.ID, e.HomeDir, e.GOOS) != "" ||
			(isRealHome && strings.EqualFold(e.GOOS, runtime.GOOS) && FindInstalledClientAppPath(spec.ID) != "")
		cfgPath := ""
		if spec.ConfigRelPath != "" && e.HomeDir != "" {
			cfgPath = filepath.Join(e.HomeDir, filepath.FromSlash(spec.ConfigRelPath))
		}
		if spec.Mode == "guide" {
			clients = append(clients, AgentClientStatus{
				ID:        spec.ID,
				Name:      spec.DisplayName,
				Mode:      spec.Mode,
				Installed: installed,
				Detail:    "支持本地工具/终端的桌面或办公版可复制接力指令自动接通；纯网页版与普通消费端受沙盒限制，无法自动读取对话状态",
				Snippet:   BuildAIRelaySnippet(spec.ID, e.ExecutablePath, e.GOOS, e.Port),
			})
			continue
		}
		conn, drift, mag, snippet, compRule := e.inspectClientSpec(spec.ID, cfgPath, globalMag)
		anyMagpie = anyMagpie || mag
		clients = append(clients, AgentClientStatus{
			ID:              spec.ID,
			Name:            spec.DisplayName,
			Mode:            spec.Mode,
			Installed:       installed,
			Connected:       conn,
			PathDrift:       drift,
			ManagedByMagpie: mag,
			ConfigPath:      cfgPath,
			Detail:          statusDetailText(installed, conn, drift, mag),
			Snippet:         snippet,
			CompanionRule:   compRule,
		})
	}
	return AgentStatusResponse{
		OK:               true,
		ExecutablePath:   e.ExecutablePath,
		InApplications:   e.isInApplications(),
		Platform:         e.GOOS,
		MagpieDetected:   anyMagpie,
		UniversalSnippet: BuildAIRelaySnippet("universal", e.ExecutablePath, e.GOOS, e.Port),
		Clients:          clients,
	}
}

func (e AgentEnv) createAgentBackup(clientID, targetPath string) (string, error) {
	backupDir := filepath.Join(e.MeowHomeDir, "backups", "agents")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	ts := strings.ReplaceAll(time.Now().Format("20060102-150405.000"), ".", "")
	bakName := fmt.Sprintf("%s-%s-%s.bak", clientID, ts, firstNonEmpty(filepath.Base(targetPath), clientID))
	bakPath := filepath.Join(backupDir, bakName)
	var payload []byte
	if fi, err := os.Stat(targetPath); err == nil && !fi.IsDir() {
		if payload, err = os.ReadFile(targetPath); err != nil {
			return "", err
		}
	} else if err == nil && fi.IsDir() {
		snap := map[string]string{}
		for _, fn := range []string{"plugin.json", ".mcp.json", "mcp_config.json", "hooks.json"} {
			if b, rerr := os.ReadFile(filepath.Join(targetPath, fn)); rerr == nil {
				snap[fn] = string(b)
			}
		}
		payload, _ = json.MarshalIndent(snap, "", "  ")
	}
	return bakPath, atomicWriteFile(bakPath, payload)
}

func (e AgentEnv) findTarget(clientID string) (string, *AgentClientStatus) {
	cid := strings.ToLower(strings.TrimSpace(clientID))
	for _, c := range e.Status().Clients {
		if c.ID == cid {
			return cid, &c
		}
	}
	return cid, nil
}

func (env AgentEnv) Connect(clientID string, force bool) (string, string, error) {
	e := env.normalized()
	cid, target := e.findTarget(clientID)
	if target == nil || cid == "doubao" {
		return "", "", errors.New("不支持直接写入该客户端，请使用引导方式或选择受支持的本地客户端")
	}
	if target.ManagedByMagpie && !force {
		return "", "", &AgentConflictError{
			Client:  cid,
			Snippet: target.Snippet,
			Msg:     "检测到 Magpie 统一接管该客户端配置，为避免双写覆盖已拦截",
		}
	}
	switch cid {
	case "antigravity":
		return e.connectAntigravity(target.ConfigPath, target.Snippet)
	case "claude-code":
		return e.connectClaudeCode(target.ConfigPath)
	case "cursor":
		return e.connectCursor(target.ConfigPath)
	case "opencode":
		return e.connectOpenCode(target.ConfigPath)
	case "codex":
		existingRaw, _ := os.ReadFile(target.ConfigPath)
		bak, err := e.createAgentBackup("codex", target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		agentsPath := filepath.Join(filepath.Dir(target.ConfigPath), "AGENTS.md")
		_, _ = e.createAgentBackup("codex-agents", agentsPath)
		block := buildCodexBlock(e.ExecutablePath, e.Port)
		text := strings.ReplaceAll(string(existingRaw), "\r\n", "\n")
		sIdx, eIdx := strings.Index(text, codexAnchorBegin), strings.Index(text, codexAnchorEnd)
		var next string
		if sIdx >= 0 && eIdx > sIdx {
			next = text[:sIdx] + block + text[eIdx+len(codexAnchorEnd):]
		} else if cleaned := stripMeowFromCodexTOML(text); strings.TrimSpace(cleaned) == "" {
			next = block + "\n"
		} else {
			next = cleaned + "\n\n" + block + "\n"
		}
		if err := atomicWriteFile(target.ConfigPath, []byte(strings.TrimRight(next, "\n")+"\n")); err != nil {
			return "", "", err
		}
		return bak, "已无损接入 Codex 配置与伴读规则锚点", upsertCompanionAgentsMD(agentsPath, "codex", e.Port)
	case "qoder", "workbuddy":
		bak, _, err := e.editJSONConfig(cid, target.ConfigPath, false, func(root map[string]any) {
			upsertStandardMCPServer(root, cid, e.ExecutablePath, e.Port)
		})
		return bak, fmt.Sprintf("已无损接入 %s 配置", target.Name), err
	}
	return "", "", errors.New("未知客户端类型")
}

func (env AgentEnv) Disconnect(clientID string) (string, string, error) {
	e := env.normalized()
	cid, target := e.findTarget(clientID)
	if target == nil || cid == "doubao" {
		return "", "", errors.New("不支持对该客户端执行本地断开操作")
	}
	switch cid {
	case "antigravity":
		if _, err := os.Stat(filepath.Join(target.ConfigPath, ".git")); err == nil {
			return "", "", errors.New("检测到 meow-pet 目录含 .git 开发源码仓库，已拒绝误删")
		}
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		return bak, "已移除 Antigravity 的 MeowPet 插件目录", os.RemoveAll(target.ConfigPath)
	case "claude-code":
		return e.disconnectClaudeCode(target.ConfigPath)
	case "cursor":
		return e.disconnectCursor(target.ConfigPath)
	case "opencode":
		return e.disconnectOpenCode(target.ConfigPath)
	case "codex":
		agentsPath := filepath.Join(filepath.Dir(target.ConfigPath), "AGENTS.md")
		raw, err := os.ReadFile(target.ConfigPath)
		if errors.Is(err, os.ErrNotExist) {
			_ = removeCompanionAgentsMD(agentsPath)
			return "", "配置文件不存在，无需清理", nil
		}
		if err != nil {
			return "", "", err
		}
		bak, err := e.createAgentBackup("codex", target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		_, _ = e.createAgentBackup("codex-agents", agentsPath)
		cleaned := stripMeowFromCodexTOML(string(raw))
		outContent := ""
		if strings.TrimSpace(cleaned) != "" {
			outContent = cleaned + "\n"
		}
		if err := atomicWriteFile(target.ConfigPath, []byte(outContent)); err != nil {
			return "", "", err
		}
		return bak, "已从 Codex 配置无损移除 MeowPet", removeCompanionAgentsMD(agentsPath)
	case "qoder", "workbuddy":
		bak, existed, err := e.editJSONConfig(cid, target.ConfigPath, true, removeStandardMCPServer)
		if !existed {
			return "", "配置文件不存在，无需清理", nil
		}
		return bak, fmt.Sprintf("已从 %s 配置移除 MeowPet", target.Name), err
	}
	return "", "", errors.New("未知客户端类型")
}
