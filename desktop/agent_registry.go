package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AgentSpec 声明单个 AI 客户端在全仓唯一的静态元数据、本机安装探测与宿主激活规则。
type AgentSpec struct {
	ID              string
	DisplayName     string
	Mode            string
	WorkshopVisible bool
	IsCLIAgent      bool
	DarwinApps      []string
	WindowsRelPaths []string
	ConfigDirs      []string
	ConfigRelPath   string
	DarwinBundleIDs []string
	WindowsExes     []string
	HostMatchTokens []string
}

type HostActivationTargets struct {
	TargetPID                    int
	DarwinBundleIDs, WindowsExes []string
}

var registeredAgents = []AgentSpec{
	{
		ID:              "antigravity",
		DisplayName:     "Antigravity",
		Mode:            "plugin",
		WorkshopVisible: true,
		DarwinApps:      []string{"Antigravity.app"},
		WindowsRelPaths: []string{"Programs/Antigravity/Antigravity.exe", "Antigravity/Antigravity.exe"},
		ConfigDirs:      []string{".gemini/config/plugins", ".gemini/antigravity"},
		ConfigRelPath:   ".gemini/config/plugins/meow-pet",
		DarwinBundleIDs: []string{"com.google.antigravity", "com.antigravity.app"},
		WindowsExes:     []string{"Antigravity.exe"},
		HostMatchTokens: []string{"antigravity"},
	},
	{
		ID:              "claude-code",
		DisplayName:     "Claude Code",
		Mode:            "hook",
		WorkshopVisible: true,
		IsCLIAgent:      true,
		DarwinApps:      []string{"Claude.app"},
		WindowsRelPaths: []string{"Programs/Claude/Claude.exe", "AnthropicClaude/claude.exe"},
		ConfigDirs:      []string{".claude"},
		ConfigRelPath:   ".claude/settings.json",
		DarwinBundleIDs: []string{"com.anthropic.claudefordesktop"},
		WindowsExes:     []string{"Claude.exe"},
		HostMatchTokens: []string{"claudefordesktop"},
	},
	{
		ID:              "cursor",
		DisplayName:     "Cursor",
		Mode:            "mcp",
		WorkshopVisible: true,
		DarwinApps:      []string{"Cursor.app"},
		WindowsRelPaths: []string{"Programs/cursor/Cursor.exe", "cursor/Cursor.exe"},
		ConfigDirs:      []string{".cursor"},
		ConfigRelPath:   ".cursor/mcp.json",
		DarwinBundleIDs: []string{"com.todesktop.230313mzl4w4u92", "com.cursor.Cursor"},
		WindowsExes:     []string{"Cursor.exe"},
		HostMatchTokens: []string{"cursor", "230313mzl4w4u92"},
	},
	{
		ID:              "opencode",
		DisplayName:     "OpenCode",
		Mode:            "mcp",
		WorkshopVisible: true,
		IsCLIAgent:      true,
		DarwinApps:      []string{"OpenCode.app"},
		WindowsRelPaths: []string{"Programs/OpenCode/OpenCode.exe", "OpenCode/OpenCode.exe"},
		ConfigDirs:      []string{".config/opencode", ".opencode"},
		ConfigRelPath:   ".config/opencode/opencode.json",
		DarwinBundleIDs: []string{"ai.opencode.app"},
		WindowsExes:     []string{"OpenCode.exe"},
		HostMatchTokens: []string{"opencode"},
	},
	{
		ID:              "codex",
		DisplayName:     "Codex",
		Mode:            "mcp",
		WorkshopVisible: true,
		IsCLIAgent:      true,
		DarwinApps:      []string{"Codex.app"},
		WindowsRelPaths: []string{"Programs/Codex/Codex.exe", "Codex/Codex.exe"},
		ConfigDirs:      []string{".codex"},
		ConfigRelPath:   ".codex/config.toml",
		DarwinBundleIDs: []string{"com.openai.codex"},
		WindowsExes:     []string{"Codex.exe"},
		HostMatchTokens: []string{"openai.codex"},
	},
	{
		ID:              "qoder",
		DisplayName:     "Qoder",
		Mode:            "mcp",
		WorkshopVisible: true,
		DarwinApps:      []string{"Qoder.app"},
		WindowsRelPaths: []string{"Programs/Qoder/Qoder.exe", "Qoder/Qoder.exe"},
		ConfigDirs:      []string{".qoder"},
		ConfigRelPath:   ".qoder/mcp.json",
		DarwinBundleIDs: []string{"com.qoder.app", "com.qoder.ide", "com.alibaba.qoder"},
		WindowsExes:     []string{"Qoder.exe"},
		HostMatchTokens: []string{"qoder"},
	},
	{
		ID:              "workbuddy",
		DisplayName:     "WorkBuddy",
		Mode:            "mcp",
		WorkshopVisible: true,
		DarwinApps:      []string{"WorkBuddy.app", "WorkBuddy AI.app"},
		WindowsRelPaths: []string{"Programs/WorkBuddy/WorkBuddy.exe", "WorkBuddy/WorkBuddy.exe"},
		ConfigDirs:      []string{".workbuddy"},
		ConfigRelPath:   ".workbuddy/mcp.json",
		DarwinBundleIDs: []string{"com.tencent.workbuddy", "com.workbuddy.app"},
		WindowsExes:     []string{"WorkBuddy.exe"},
		HostMatchTokens: []string{"workbuddy"},
	},
	{
		ID:              "doubao",
		DisplayName:     "豆包",
		Mode:            "guide",
		WorkshopVisible: true,
		DarwinApps:      []string{"Doubao.app", "豆包.app"},
		WindowsRelPaths: []string{"Doubao/Doubao.exe", "Doubao/Application/Doubao.exe"},
		ConfigDirs:      []string{".doubao"},
		ConfigRelPath:   "",
		DarwinBundleIDs: []string{"com.bot.pc.doubao", "com.bytedance.doubao"},
		WindowsExes:     []string{"Doubao.exe"},
		HostMatchTokens: []string{"doubao"},
	},
}

var terminalHostRules = []struct {
	match           string
	macIDs, winExes []string
}{
	{"iterm", []string{"com.googlecode.iterm2"}, nil},
	{"warp", []string{"dev.warp.Warp-Stable", "dev.warp.Warp"}, []string{"warp.exe"}},
	{"apple_terminal", []string{"com.apple.Terminal"}, nil},
	{"wezterm", []string{"com.github.wez.wezterm"}, []string{"wezterm-gui.exe"}},
	{"ghostty", []string{"com.mitchellh.ghostty"}, nil},
	{"alacritty", []string{"org.alacritty"}, []string{"alacritty.exe"}},
	{"kitty", []string{"net.kovidgoyal.kitty"}, nil},
	{"vscode", []string{"com.microsoft.VSCode", "com.microsoft.VSCodeInsiders"}, []string{"Code.exe", "Code - Insiders.exe"}},
	{"windowsterminal", nil, []string{"WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe"}},
	{"terminal", []string{"com.apple.Terminal"}, nil},
	{"pwsh", nil, []string{"WindowsTerminal.exe", "pwsh.exe", "powershell.exe", "wt.exe"}},
	{"powershell", nil, []string{"WindowsTerminal.exe", "powershell.exe", "pwsh.exe", "wt.exe"}},
	{"cmd", nil, []string{"WindowsTerminal.exe", "cmd.exe", "wt.exe"}},
}

var cliFallbackDarwinBundleIDs = []string{
	"com.googlecode.iterm2", "dev.warp.Warp-Stable", "com.mitchellh.ghostty",
	"com.github.wez.wezterm", "com.apple.Terminal", "com.microsoft.VSCode",
	"com.todesktop.230313mzl4w4u92", "com.google.antigravity", "com.qoder.ide",
}

var cliFallbackWindowsExes = []string{
	"WindowsTerminal.exe", "wt.exe", "pwsh.exe", "powershell.exe", "cmd.exe",
	"Code.exe", "Cursor.exe", "Antigravity.exe", "Qoder.exe",
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	cp := make([]string, len(in))
	copy(cp, in)
	return cp
}

func (s AgentSpec) clone() AgentSpec {
	out := s
	out.DarwinApps = cloneStringSlice(s.DarwinApps)
	out.WindowsRelPaths = cloneStringSlice(s.WindowsRelPaths)
	out.ConfigDirs = cloneStringSlice(s.ConfigDirs)
	out.DarwinBundleIDs = cloneStringSlice(s.DarwinBundleIDs)
	out.WindowsExes = cloneStringSlice(s.WindowsExes)
	out.HostMatchTokens = cloneStringSlice(s.HostMatchTokens)
	return out
}

// AllAgentSpecs 返回全仓注册的全部客户端元数据副本。
func AllAgentSpecs() []AgentSpec {
	out := make([]AgentSpec, len(registeredAgents))
	for i, s := range registeredAgents {
		out[i] = s.clone()
	}
	return out
}

// LookupAgentSpec 按大小写与前后空白规范化后的标识查找客户端规格。
func LookupAgentSpec(id string) (AgentSpec, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	if norm == "" {
		return AgentSpec{}, false
	}
	for _, s := range registeredAgents {
		if s.ID == norm {
			return s.clone(), true
		}
	}
	return AgentSpec{}, false
}

// IsRegisteredClientID 判断给定客户端标识是否已在唯一注册表中声明。
func IsRegisteredClientID(id string) bool {
	_, ok := LookupAgentSpec(id)
	return ok
}

// HasInstalledClientConfigDir 检查指定用户目录下是否存在该客户端的标准配置目录。
func HasInstalledClientConfigDir(clientID, homeDir string) bool {
	spec, ok := LookupAgentSpec(clientID)
	if !ok || strings.TrimSpace(homeDir) == "" {
		return false
	}
	return firstExistingClientPath([]string{strings.TrimSpace(homeDir)}, spec.ConfigDirs, true) != ""
}

func firstExistingClientPath(roots, relPaths []string, wantDir bool) string {
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, rel := range relPaths {
			normRel := filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))
			cand := filepath.Join(root, normRel)
			if wantDir && dirExists(cand) {
				return cand
			}
			if !wantDir && fileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

// FindInstalledClientAppPathForOS 在给定用户目录与目标平台下执行无全局副作用的客户端程序探测。
func FindInstalledClientAppPathForOS(clientID, homeDir, goos string) string {
	spec, ok := LookupAgentSpec(clientID)
	home := strings.TrimSpace(homeDir)
	if !ok || home == "" {
		return ""
	}
	osName := firstNonEmpty(strings.ToLower(strings.TrimSpace(goos)), runtime.GOOS)
	if osName == "darwin" {
		return firstExistingClientPath([]string{filepath.Join(home, "Applications")}, spec.DarwinApps, true)
	}
	winRoots := []string{
		filepath.Join(home, "AppData", "Local"),
		filepath.Join(home, "Program Files"),
		filepath.Join(home, "Program Files (x86)"),
		filepath.Join(home, "AppData", "Roaming"),
	}
	return firstExistingClientPath(winRoots, spec.WindowsRelPaths, false)
}

// FindInstalledClientAppPath 探测当前宿主机已安装的客户端应用或可执行文件路径。
func FindInstalledClientAppPath(clientID string) string {
	spec, ok := LookupAgentSpec(clientID)
	if !ok {
		return ""
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		if hit := firstExistingClientPath([]string{"/Applications"}, spec.DarwinApps, true); hit != "" {
			return hit
		}
		return FindInstalledClientAppPathForOS(spec.ID, home, "darwin")
	}
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	winEnvRoots := []string{
		localAppData,
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("APPDATA"),
	}
	if hit := firstExistingClientPath(winEnvRoots, spec.WindowsRelPaths, false); hit != "" {
		return hit
	}
	return FindInstalledClientAppPathForOS(spec.ID, home, runtime.GOOS)
}

// QuoteCommandPath 为命令行参数中的可执行文件生成跨平台干净双引号封装（Windows 下保留单反斜杠，绝不产生 \\ 转义）。
func QuoteCommandPath(exePath, goos string) string {
	trimmed := strings.Trim(strings.TrimSpace(exePath), `"`)
	if trimmed == "" {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		cleaned := cleanPathForOS(trimmed, "windows")
		return `"` + strings.ReplaceAll(cleaned, `"`, `\"`) + `"`
	}
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(trimmed)
	return `"` + escaped + `"`
}

func matchesAnyHostToken(lowInput string, tokens []string) bool {
	for _, tok := range tokens {
		if t := strings.ToLower(strings.TrimSpace(tok)); t != "" && strings.Contains(lowInput, t) {
			return true
		}
	}
	return false
}

// ResolveHostActivationTargets 基于唯一客户端注册表与终端宿主规则解析待激活窗口目标列表。
func ResolveHostActivationTargets(att AttentionCardState) HostActivationTargets {
	out := HostActivationTargets{TargetPID: att.TargetPID}
	seenMac, seenWin := map[string]bool{}, map[string]bool{}
	add := func(dst *[]string, seen map[string]bool, items ...string) {
		for _, raw := range items {
			if t := strings.TrimSpace(raw); t != "" && !seen[strings.ToLower(t)] {
				seen[strings.ToLower(t)] = true
				*dst = append(*dst, t)
			}
		}
	}
	if bid := strings.TrimSpace(att.TargetBundleID); bid != "" {
		add(&out.DarwinBundleIDs, seenMac, bid)
		lowBid := strings.ToLower(bid)
		for _, r := range terminalHostRules {
			if strings.Contains(lowBid, r.match) {
				add(&out.WindowsExes, seenWin, r.winExes...)
			}
		}
		for _, s := range registeredAgents {
			if matchesAnyHostToken(lowBid, s.HostMatchTokens) {
				add(&out.WindowsExes, seenWin, s.WindowsExes...)
			}
		}
	}
	if tp := strings.ToLower(strings.TrimSpace(att.TermProgram)); tp != "" {
		if tp == "wt" || tp == "wt.exe" {
			add(&out.WindowsExes, seenWin, "WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe")
		} else if tp == "code" {
			add(&out.DarwinBundleIDs, seenMac, "com.microsoft.VSCode")
			add(&out.WindowsExes, seenWin, "Code.exe")
		}
		for _, r := range terminalHostRules {
			if strings.Contains(tp, r.match) {
				add(&out.DarwinBundleIDs, seenMac, r.macIDs...)
				add(&out.WindowsExes, seenWin, r.winExes...)
			}
		}
		for _, s := range registeredAgents {
			if matchesAnyHostToken(tp, s.HostMatchTokens) {
				add(&out.DarwinBundleIDs, seenMac, s.DarwinBundleIDs...)
				add(&out.WindowsExes, seenWin, s.WindowsExes...)
			}
		}
	}
	if cid := strings.ToLower(strings.TrimSpace(att.ClientID)); cid != "" {
		if spec, ok := LookupAgentSpec(normalizeCompanionClientID(cid)); ok {
			add(&out.DarwinBundleIDs, seenMac, spec.DarwinBundleIDs...)
			add(&out.WindowsExes, seenWin, spec.WindowsExes...)
			if spec.IsCLIAgent {
				add(&out.DarwinBundleIDs, seenMac, cliFallbackDarwinBundleIDs...)
				add(&out.WindowsExes, seenWin, cliFallbackWindowsExes...)
			}
		}
	}
	return out
}
