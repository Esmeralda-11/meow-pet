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
}

type AgentStatusResponse struct {
	OK             bool                `json:"ok"`
	ExecutablePath string              `json:"executablePath"`
	InApplications bool                `json:"inApplications"`
	Platform       string              `json:"platform"`
	MagpieDetected bool                `json:"magpieDetected"`
	Clients        []AgentClientStatus `json:"clients"`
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
	if port <= 0 {
		port = DefaultPort
	}
	if strings.TrimSpace(meowHome) == "" && home != "" {
		meowHome = filepath.Join(home, ".meow-pet")
	}
	return AgentEnv{HomeDir: home, MeowHomeDir: meowHome, ExecutablePath: exe, Port: port, GOOS: runtime.GOOS}
}

func cleanPathForOS(rawPath, goos string) string {
	s := strings.TrimSpace(rawPath)
	if s == "" {
		return ""
	}
	if strings.EqualFold(goos, "windows") {
		isUNC := strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//")
		slashed := strings.ReplaceAll(s, `\`, "/")
		cleaned := path.Clean(slashed)
		win := strings.ReplaceAll(cleaned, "/", `\`)
		if isUNC && !strings.HasPrefix(win, `\\`) {
			win = `\` + win
		}
		if len(win) == 2 && win[1] == ':' {
			win += `\`
		}
		return win
	}
	return filepath.Clean(s)
}

func pathsEqualForOS(a, b, goos string) bool {
	ca := cleanPathForOS(a, goos)
	cb := cleanPathForOS(b, goos)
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
	if strings.EqualFold(goos, "windows") {
		if len(s) >= 3 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
			return true
		}
		return strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//")
	}
	return filepath.IsAbs(s)
}

func joinPathForOS(dir, rel, goos string) string {
	if strings.EqualFold(goos, "windows") {
		return cleanPathForOS(strings.TrimRight(dir, `\/`)+"\\"+strings.TrimLeft(rel, `\/`), "windows")
	}
	return filepath.Join(dir, rel)
}

func (e AgentEnv) normalized() AgentEnv {
	out := e
	if out.Port <= 0 {
		out.Port = DefaultPort
	}
	if out.GOOS == "" {
		out.GOOS = runtime.GOOS
	}
	if out.MeowHomeDir == "" && out.HomeDir != "" {
		out.MeowHomeDir = filepath.Join(out.HomeDir, ".meow-pet")
	}
	if out.ExecutablePath != "" {
		out.ExecutablePath = cleanPathForOS(out.ExecutablePath, out.GOOS)
	}
	return out
}

func (e AgentEnv) isInApplications() bool {
	if strings.EqualFold(e.GOOS, "windows") {
		p := strings.TrimSpace(e.ExecutablePath)
		if p == "" || strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
			return false
		}
		low := strings.ToLower(strings.ReplaceAll(p, "/", `\`))
		for _, tmpMarker := range []string{`\appdata\local\temp\`, `\windows\temp\`, `\downloads\`} {
			if strings.Contains(low, tmpMarker) {
				return false
			}
		}
		return true
	}
	sl := filepath.ToSlash(filepath.Clean(e.ExecutablePath))
	return strings.HasPrefix(sl, "/Applications/") || (e.HomeDir != "" && strings.HasPrefix(sl, filepath.ToSlash(filepath.Join(e.HomeDir, "Applications"))+"/"))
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
	if raw, err := os.ReadFile(targetPath); err == nil {
		low := strings.ToLower(string(raw))
		return strings.Contains(low, "magpie:begin") || strings.Contains(low, "managed by magpie")
	}
	return false
}

func stripJSONComments(raw []byte) []byte {
	var out bytes.Buffer
	inStr, esc, n := false, false, len(raw)
	for i := 0; i < n; i++ {
		c := raw[i]
		if inStr {
			out.WriteByte(c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < n && raw[i+1] == '/' {
			for i += 2; i < n && raw[i] != '\n'; i++ {
			}
			if i < n {
				out.WriteByte('\n')
			}
			continue
		}
		if c == '/' && i+1 < n && raw[i+1] == '*' {
			for i += 2; i+1 < n && !(raw[i] == '*' && raw[i+1] == '/'); i++ {
			}
			i++
			continue
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

func buildCodexBlock(exePath string, port int) string {
	return fmt.Sprintf("%s\n[mcp_servers.meowpet]\ncommand = %s\nargs = [\"mcp\"]\n\n[mcp_servers.meowpet.env]\nMEOW_PET_CLIENT = \"codex\"\nMEOW_PET_PORT = %q\n%s",
		codexAnchorBegin, strconv.Quote(exePath), strconv.Itoa(port), codexAnchorEnd)
}

func buildJSONSnippet(clientID, exePath string, port int) string {
	b, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"meowpet": map[string]any{
		"command": exePath, "args": []string{"mcp"}, "env": map[string]string{"MEOW_PET_CLIENT": clientID, "MEOW_PET_PORT": strconv.Itoa(port)},
	}}}, "", "  ")
	return string(b)
}

func parseTOMLStringArray(raw string) []string {
	s := strings.TrimSpace(raw)
	l, r := strings.IndexByte(s, '['), strings.LastIndexByte(s, ']')
	if l < 0 || r <= l {
		return nil
	}
	inner := s[l+1 : r]
	var out []string
	for i := 0; i < len(inner); {
		for i < len(inner) && (inner[i] == ' ' || inner[i] == '\t' || inner[i] == ',') {
			i++
		}
		if i >= len(inner) {
			break
		}
		q := inner[i]
		if q == '"' {
			j := i + 1
			for esc := false; j < len(inner); j++ {
				if esc {
					esc = false
				} else if inner[j] == '\\' {
					esc = true
				} else if inner[j] == '"' {
					break
				}
			}
			if j < len(inner) {
				if uq, err := strconv.Unquote(inner[i : j+1]); err == nil {
					out = append(out, uq)
				} else {
					out = append(out, inner[i+1:j])
				}
				i = j + 1
				continue
			}
		} else if q == '\'' {
			if j := strings.IndexByte(inner[i+1:], '\''); j >= 0 {
				out = append(out, inner[i+1:i+1+j])
				i = i + 2 + j
				continue
			}
		}
		j := i
		for j < len(inner) && inner[j] != ',' {
			j++
		}
		if tok := strings.Trim(strings.TrimSpace(inner[i:j]), `"'`); tok != "" {
			out = append(out, tok)
		}
		i = j + 1
	}
	return out
}

func isValidMCPCommandTarget(cmd string, args []string, exePath, configDir string) bool {
	return isValidMCPCommandTargetForOS(cmd, args, exePath, configDir, runtime.GOOS)
}

func isValidMCPCommandTargetForOS(cmd string, args []string, exePath, configDir, goos string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	normSlash := strings.ReplaceAll(cmd, "\\", "/")
	base := strings.ToLower(path.Base(normSlash))
	if base == "node" || base == "node.exe" {
		if (strings.Contains(normSlash, "/") || isAbsPathForOS(cmd, goos)) && !fileExistsRegular(cmd) {
			return false
		}
		for _, rawArg := range args {
			arg := strings.TrimSpace(rawArg)
			if arg == "" || strings.HasPrefix(arg, "-") {
				continue
			}
			if fileExistsRegular(arg) {
				return true
			}
			if !isAbsPathForOS(arg, goos) && configDir != "" && fileExistsRegular(filepath.Join(configDir, arg)) {
				return true
			}
			return false
		}
		return false
	}
	if strings.TrimSpace(exePath) != "" {
		if pathsEqualForOS(cmd, exePath, goos) {
			return true
		}
		if !isAbsPathForOS(cmd, goos) && configDir != "" && pathsEqualForOS(joinPathForOS(configDir, cmd, goos), exePath, goos) {
			return true
		}
		return false
	}
	if fileExistsRegular(cmd) {
		return true
	}
	if !isAbsPathForOS(cmd, goos) && configDir != "" && fileExistsRegular(filepath.Join(configDir, cmd)) {
		return true
	}
	return false
}

func inspectCodexTOML(raw, exePath string) (connected, drift bool) {
	return inspectCodexTOMLWithDirForOS(raw, exePath, "", runtime.GOOS)
}

func inspectCodexTOMLWithDir(raw, exePath, configDir string) (connected, drift bool) {
	return inspectCodexTOMLWithDirForOS(raw, exePath, configDir, runtime.GOOS)
}

func inspectCodexTOMLWithDirForOS(raw, exePath, configDir, goos string) (connected, drift bool) {
	inAnchor, inTable, inSubTable, cmdVal := false, false, false, ""
	var argsVal []string
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		tr := strings.TrimSpace(ln)
		if tr == codexAnchorBegin {
			inAnchor, inSubTable, connected = true, false, true
			continue
		}
		if tr == codexAnchorEnd {
			inAnchor, inSubTable = false, false
			continue
		}
		if strings.HasPrefix(tr, "[") && strings.HasSuffix(tr, "]") {
			sec := strings.ToLower(strings.TrimSpace(tr[1 : len(tr)-1]))
			inTable = sec == "mcp_servers.meowpet" || sec == "mcp_servers.meow-pet"
			inSubTable = strings.HasPrefix(sec, "mcp_servers.meowpet.") || strings.HasPrefix(sec, "mcp_servers.meow-pet.")
			if inTable {
				connected = true
			}
			continue
		}
		if (inTable || (inAnchor && !inSubTable)) && strings.HasPrefix(tr, "command") {
			if eq := strings.IndexByte(tr, '='); eq > 0 && strings.TrimSpace(tr[:eq]) == "command" {
				val := strings.TrimSpace(tr[eq+1:])
				if uq, err := strconv.Unquote(val); err == nil {
					cmdVal = uq
				} else {
					cmdVal = strings.Trim(val, `"'`)
				}
			}
		} else if (inTable || (inAnchor && !inSubTable)) && strings.HasPrefix(tr, "args") {
			if eq := strings.IndexByte(tr, '='); eq > 0 && strings.TrimSpace(tr[:eq]) == "args" {
				argsVal = parseTOMLStringArray(tr[eq+1:])
			}
		}
	}
	if !connected {
		return false, false
	}
	return true, !isValidMCPCommandTargetForOS(cmdVal, argsVal, exePath, configDir, goos)
}

func stripMeowFromCodexTOML(raw string) string {
	var out, pending []string
	inAnchor, inTable := false, false
	for _, ln := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		tr := strings.TrimSpace(ln)
		if tr == codexAnchorBegin {
			inAnchor = true
			continue
		}
		if tr == codexAnchorEnd {
			inAnchor = false
			continue
		}
		if inAnchor {
			continue
		}
		if strings.HasPrefix(tr, "[") && strings.HasSuffix(tr, "]") {
			sec := strings.ToLower(strings.TrimSpace(tr[1 : len(tr)-1]))
			isMeow := sec == "mcp_servers.meowpet" || sec == "mcp_servers.meow-pet" || strings.HasPrefix(sec, "mcp_servers.meowpet.") || strings.HasPrefix(sec, "mcp_servers.meow-pet.")
			if inTable && !isMeow && len(pending) > 0 {
				out = append(out, pending...)
			}
			pending, inTable = nil, isMeow
			if isMeow {
				continue
			}
		}
		if inTable {
			if strings.HasPrefix(tr, "#") {
				pending = append(pending, ln)
			} else if tr != "" {
				pending = nil
			}
			continue
		}
		out = append(out, ln)
	}
	if len(pending) > 0 {
		out = append(out, pending...)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func inspectJSONMCPFile(p, exePath string) (bool, bool) {
	return inspectJSONMCPFileForOS(p, exePath, runtime.GOOS)
}

func inspectJSONMCPFileForOS(p, exePath, goos string) (bool, bool) {
	raw, err := os.ReadFile(p)
	if err != nil {
		return false, false
	}
	var root map[string]any
	if json.Unmarshal(stripJSONComments(raw), &root) != nil {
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

func (env AgentEnv) Status() AgentStatusResponse {
	e := env.normalized()
	realHome, _ := os.UserHomeDir()
	isRealHome := e.HomeDir != "" && realHome != "" && pathsEqualForOS(e.HomeDir, realHome, e.GOOS)
	bundles := map[string]string{"antigravity": "Antigravity.app", "codex": "Codex.app", "qoder": "Qoder.app", "workbuddy": "WorkBuddy.app", "doubao": "Doubao.app"}
	hasApp := func(id string) bool {
		return (e.HomeDir != "" && dirExists(filepath.Join(e.HomeDir, "Applications", bundles[id]))) || (isRealHome && findInstalledClientAppPath(id) != "")
	}
	globalMag := e.HomeDir != "" && (dirExists(filepath.Join(e.HomeDir, ".config", "magpie")) || fileExistsRegular(filepath.Join(e.HomeDir, ".config", "magpie", "library.json")))

	agyDir := filepath.Join(e.HomeDir, ".gemini", "config", "plugins", "meow-pet")
	agyInst := dirExists(filepath.Join(e.HomeDir, ".gemini", "config", "plugins")) || dirExists(filepath.Join(e.HomeDir, ".gemini", "antigravity")) || hasApp("antigravity")
	agyConn, agyDrift := false, false
	if dirExists(agyDir) {
		c1, d1 := inspectJSONMCPFileForOS(filepath.Join(agyDir, ".mcp.json"), e.ExecutablePath, e.GOOS)
		c2, d2 := inspectJSONMCPFileForOS(filepath.Join(agyDir, "mcp_config.json"), e.ExecutablePath, e.GOOS)
		if c1 {
			agyConn, agyDrift = true, d1
		} else if c2 {
			agyConn, agyDrift = true, d2
		}
	}
	agyMag := isTargetManagedByMagpie(filepath.Join(agyDir, ".mcp.json"), globalMag) || isSymlinkToMagpie(agyDir)
	codexCfg := filepath.Join(e.HomeDir, ".codex", "config.toml")
	codexRaw, _ := os.ReadFile(codexCfg)
	codexConn, codexDrift := inspectCodexTOMLWithDirForOS(string(codexRaw), e.ExecutablePath, filepath.Dir(codexCfg), e.GOOS)
	codexMag := isTargetManagedByMagpie(codexCfg, globalMag)
	qoderCfg := filepath.Join(e.HomeDir, ".qoder", "mcp.json")
	qoderConn, qoderDrift := inspectJSONMCPFileForOS(qoderCfg, e.ExecutablePath, e.GOOS)
	qoderMag := isTargetManagedByMagpie(qoderCfg, globalMag)
	wbCfg := filepath.Join(e.HomeDir, ".workbuddy", "mcp.json")
	wbConn, wbDrift := inspectJSONMCPFileForOS(wbCfg, e.ExecutablePath, e.GOOS)
	wbMag := isTargetManagedByMagpie(wbCfg, globalMag)

	dtl := func(inst, conn, drift, mag bool) string {
		if mag && !conn {
			return "检测到由 Magpie 统一接管配置，建议复制片段至 Magpie 注册"
		}
		if conn && drift {
			return "原程序位置已移动或删除，点右侧按钮更新即可恢复"
		}
		if conn {
			return "已正常联动，无需额外配置"
		}
		if inst {
			return "已检测到本机客户端，支持无损一键接入"
		}
		return "本机暂未检测到配置目录，仍可写入或复制配置片段"
	}
	clients := []AgentClientStatus{
		{ID: "antigravity", Name: "Antigravity", Mode: "plugin", Installed: agyInst, Connected: agyConn, PathDrift: agyDrift, ManagedByMagpie: agyMag, ConfigPath: agyDir, Detail: dtl(agyInst, agyConn, agyDrift, agyMag), Snippet: buildJSONSnippet("antigravity", e.ExecutablePath, e.Port)},
		{ID: "codex", Name: "Codex", Mode: "direct", Installed: dirExists(filepath.Join(e.HomeDir, ".codex")) || hasApp("codex"), Connected: codexConn, PathDrift: codexDrift, ManagedByMagpie: codexMag, ConfigPath: codexCfg, Detail: dtl(dirExists(filepath.Join(e.HomeDir, ".codex")), codexConn, codexDrift, codexMag), Snippet: buildCodexBlock(e.ExecutablePath, e.Port)},
		{ID: "qoder", Name: "Qoder", Mode: "direct", Installed: dirExists(filepath.Join(e.HomeDir, ".qoder")) || hasApp("qoder"), Connected: qoderConn, PathDrift: qoderDrift, ManagedByMagpie: qoderMag, ConfigPath: qoderCfg, Detail: dtl(dirExists(filepath.Join(e.HomeDir, ".qoder")), qoderConn, qoderDrift, qoderMag), Snippet: buildJSONSnippet("qoder", e.ExecutablePath, e.Port)},
		{ID: "workbuddy", Name: "WorkBuddy", Mode: "direct", Installed: dirExists(filepath.Join(e.HomeDir, ".workbuddy")) || hasApp("workbuddy"), Connected: wbConn, PathDrift: wbDrift, ManagedByMagpie: wbMag, ConfigPath: wbCfg, Detail: dtl(dirExists(filepath.Join(e.HomeDir, ".workbuddy")), wbConn, wbDrift, wbMag), Snippet: buildJSONSnippet("workbuddy", e.ExecutablePath, e.Port)},
		{ID: "doubao", Name: "豆包", Mode: "guide", Installed: dirExists(filepath.Join(e.HomeDir, ".doubao")) || hasApp("doubao"), Detail: "网页端与独立端暂无标准本地配置文件，不做静默写入", Snippet: fmt.Sprintf("豆包引导：打开喵宠工坊 http://127.0.0.1:%d/workshop 复制立绘提示词发给豆包生图，再粘贴回工坊上桌。", e.Port)},
	}
	return AgentStatusResponse{OK: true, ExecutablePath: e.ExecutablePath, InApplications: e.isInApplications(), Platform: e.GOOS, MagpieDetected: globalMag || agyMag || codexMag || qoderMag || wbMag, Clients: clients}
}

func (e AgentEnv) createAgentBackup(clientID, targetPath string) (string, error) {
	backupDir := filepath.Join(e.MeowHomeDir, "backups", "agents")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	ts := strings.ReplaceAll(time.Now().Format("20060102-150405.000"), ".", "")
	bakPath := filepath.Join(backupDir, fmt.Sprintf("%s-%s-%s.bak", clientID, ts, firstNonEmpty(filepath.Base(targetPath), clientID)))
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
			cp := c
			return cid, &cp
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
		return "", "", &AgentConflictError{Client: cid, Snippet: target.Snippet, Msg: "检测到 Magpie 统一接管该客户端配置，为避免双写覆盖已拦截"}
	}
	switch cid {
	case "antigravity":
		if _, err := os.Stat(filepath.Join(target.ConfigPath, ".git")); err == nil {
			return "", "", errors.New("检测到目标插件目录含 .git 开发源码，已拒绝覆盖")
		}
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		hc := func(ev string) []map[string]any {
			return []map[string]any{{"type": "command", "timeout": 5, "command": fmt.Sprintf("%s hook %s --source antigravity", strconv.Quote(e.ExecutablePath), ev)}}
		}
		if err := atomicWriteJSON(filepath.Join(target.ConfigPath, "plugin.json"), map[string]any{"name": "meow-pet", "displayName": "MeowPet", "version": AppVersion, "description": "MeowPet 2.0 原生桌面猫宠插件", "mcpServers": "./.mcp.json", "hooks": "./hooks.json"}); err != nil {
			return "", "", err
		}
		if err := atomicWriteFile(filepath.Join(target.ConfigPath, ".mcp.json"), []byte(target.Snippet+"\n")); err != nil {
			return "", "", err
		}
		if fileExistsRegular(filepath.Join(target.ConfigPath, "mcp_config.json")) {
			_ = atomicWriteFile(filepath.Join(target.ConfigPath, "mcp_config.json"), []byte(target.Snippet+"\n"))
		}
		return bak, "已写入 Antigravity 原生插件清单", atomicWriteJSON(filepath.Join(target.ConfigPath, "hooks.json"), map[string]any{"meow-pet-lifecycle": map[string]any{"enabled": true, "SessionStart": hc("SessionStart"), "PreInvocation": hc("PreInvocation"), "PostInvocation": hc("PostInvocation"), "Stop": hc("Stop")}})
	case "codex":
		existingRaw, _ := os.ReadFile(target.ConfigPath)
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		block, text := buildCodexBlock(e.ExecutablePath, e.Port), strings.ReplaceAll(string(existingRaw), "\r\n", "\n")
		var next string
		if sIdx, eIdx := strings.Index(text, codexAnchorBegin), strings.Index(text, codexAnchorEnd); sIdx >= 0 && eIdx > sIdx {
			next = text[:sIdx] + block + text[eIdx+len(codexAnchorEnd):]
		} else if cleaned := stripMeowFromCodexTOML(text); strings.TrimSpace(cleaned) == "" {
			next = block + "\n"
		} else {
			next = cleaned + "\n\n" + block + "\n"
		}
		if !strings.HasSuffix(next, "\n") {
			next += "\n"
		}
		return bak, "已无损接入 Codex 配置", atomicWriteFile(target.ConfigPath, []byte(next))
	case "qoder", "workbuddy":
		root := map[string]any{}
		if raw, err := os.ReadFile(target.ConfigPath); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			if jerr := json.Unmarshal(stripJSONComments(raw), &root); jerr != nil {
				return "", "", fmt.Errorf("现有配置文件语法解析失败，已中止写入: %w", jerr)
			}
		}
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		srvs, _ := root["mcpServers"].(map[string]any)
		if srvs == nil {
			srvs = map[string]any{}
		}
		delete(srvs, "meow-pet")
		srvs["meowpet"] = map[string]any{"command": e.ExecutablePath, "args": []string{"mcp"}, "env": map[string]string{"MEOW_PET_CLIENT": cid, "MEOW_PET_PORT": strconv.Itoa(e.Port)}}
		root["mcpServers"] = srvs
		return bak, fmt.Sprintf("已无损接入 %s 配置", target.Name), atomicWriteJSON(target.ConfigPath, root)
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
	case "codex":
		raw, err := os.ReadFile(target.ConfigPath)
		if errors.Is(err, os.ErrNotExist) {
			return "", "配置文件不存在，无需清理", nil
		}
		if err != nil {
			return "", "", err
		}
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		cleaned := stripMeowFromCodexTOML(string(raw))
		if strings.TrimSpace(cleaned) != "" {
			cleaned += "\n"
		}
		return bak, "已从 Codex 配置无损移除 MeowPet", atomicWriteFile(target.ConfigPath, []byte(cleaned))
	case "qoder", "workbuddy":
		raw, err := os.ReadFile(target.ConfigPath)
		if errors.Is(err, os.ErrNotExist) {
			return "", "配置文件不存在，无需清理", nil
		}
		if err != nil {
			return "", "", err
		}
		root := map[string]any{}
		if len(bytes.TrimSpace(raw)) > 0 {
			if jerr := json.Unmarshal(stripJSONComments(raw), &root); jerr != nil {
				return "", "", fmt.Errorf("现有配置文件解析失败，已中止修改: %w", jerr)
			}
		}
		bak, err := e.createAgentBackup(cid, target.ConfigPath)
		if err != nil {
			return "", "", err
		}
		if srvs, ok := root["mcpServers"].(map[string]any); ok {
			delete(srvs, "meowpet")
			delete(srvs, "meow-pet")
			root["mcpServers"] = srvs
		}
		return bak, fmt.Sprintf("已从 %s 配置移除 MeowPet", target.Name), atomicWriteJSON(target.ConfigPath, root)
	}
	return "", "", errors.New("未知客户端类型")
}
