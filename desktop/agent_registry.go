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
		ID: "antigravity", DisplayName: "Antigravity", Mode: "plugin", WorkshopVisible: true,
		DarwinApps:      []string{"Antigravity.app"},
		WindowsRelPaths: []string{"Programs/Antigravity/Antigravity.exe", "Antigravity/Antigravity.exe"},
		ConfigDirs:      []string{".gemini/config/plugins", ".gemini/antigravity"},
		ConfigRelPath:   ".gemini/config/plugins/meow-pet",
		DarwinBundleIDs: []string{"com.google.antigravity", "com.antigravity.app"},
		WindowsExes:     []string{"Antigravity.exe"}, HostMatchTokens: []string{"antigravity"},
	},
	{
		ID: "claude-code", DisplayName: "Claude Code", Mode: "hook", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      []string{"Claude.app"},
		WindowsRelPaths: []string{"Programs/Claude/Claude.exe", "AnthropicClaude/claude.exe"},
		ConfigDirs:      []string{".claude"}, ConfigRelPath: ".claude/settings.json",
		DarwinBundleIDs: []string{"com.anthropic.claudefordesktop"},
		WindowsExes:     []string{"Claude.exe"}, HostMatchTokens: []string{"claudefordesktop"},
	},
	{
		ID: "cursor", DisplayName: "Cursor", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      []string{"Cursor.app"},
		WindowsRelPaths: []string{"Programs/cursor/Cursor.exe", "cursor/Cursor.exe"},
		ConfigDirs:      []string{".cursor"}, ConfigRelPath: ".cursor/mcp.json",
		DarwinBundleIDs: []string{"com.todesktop.230313mzl4w4u92", "com.cursor.Cursor"},
		WindowsExes:     []string{"Cursor.exe"}, HostMatchTokens: []string{"cursor", "230313mzl4w4u92"},
	},
	{
		ID: "opencode", DisplayName: "OpenCode", Mode: "mcp", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      []string{"OpenCode.app"},
		WindowsRelPaths: []string{"Programs/OpenCode/OpenCode.exe", "OpenCode/OpenCode.exe"},
		ConfigDirs:      []string{".config/opencode", ".opencode"}, ConfigRelPath: ".config/opencode/opencode.json",
		DarwinBundleIDs: []string{"ai.opencode.app"},
		WindowsExes:     []string{"OpenCode.exe"}, HostMatchTokens: []string{"opencode"},
	},
	{
		ID: "codex", DisplayName: "Codex", Mode: "mcp", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      []string{"Codex.app"},
		WindowsRelPaths: []string{"Programs/Codex/Codex.exe", "Codex/Codex.exe"},
		ConfigDirs:      []string{".codex"}, ConfigRelPath: ".codex/config.toml",
		DarwinBundleIDs: []string{"com.openai.codex"},
		WindowsExes:     []string{"Codex.exe"}, HostMatchTokens: []string{"openai.codex"},
	},
	{
		ID: "qoder", DisplayName: "Qoder", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      []string{"Qoder.app"},
		WindowsRelPaths: []string{"Programs/Qoder/Qoder.exe", "Qoder/Qoder.exe"},
		ConfigDirs:      []string{".qoder"}, ConfigRelPath: ".qoder/mcp.json",
		DarwinBundleIDs: []string{"com.qoder.app", "com.qoder.ide", "com.alibaba.qoder"},
		WindowsExes:     []string{"Qoder.exe"}, HostMatchTokens: []string{"qoder"},
	},
	{
		ID: "workbuddy", DisplayName: "WorkBuddy", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      []string{"WorkBuddy.app", "WorkBuddy AI.app"},
		WindowsRelPaths: []string{"Programs/WorkBuddy/WorkBuddy.exe", "WorkBuddy/WorkBuddy.exe"},
		ConfigDirs:      []string{".workbuddy"}, ConfigRelPath: ".workbuddy/mcp.json",
		DarwinBundleIDs: []string{"com.tencent.workbuddy", "com.workbuddy.app"},
		WindowsExes:     []string{"WorkBuddy.exe"}, HostMatchTokens: []string{"workbuddy"},
	},
	{
		ID: "doubao", DisplayName: "豆包", Mode: "guide", WorkshopVisible: true,
		DarwinApps:      []string{"Doubao.app", "豆包.app"},
		WindowsRelPaths: []string{"Doubao/Doubao.exe", "Doubao/Application/Doubao.exe"},
		ConfigDirs:      []string{".doubao"},
		DarwinBundleIDs: []string{"com.bot.pc.doubao", "com.bytedance.doubao"},
		WindowsExes:     []string{"Doubao.exe"}, HostMatchTokens: []string{"doubao"},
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
	return append([]string(nil), in...)
}

func (s AgentSpec) clone() AgentSpec {
	out := s
	out.DarwinApps, out.WindowsRelPaths = cloneStringSlice(s.DarwinApps), cloneStringSlice(s.WindowsRelPaths)
	out.ConfigDirs, out.DarwinBundleIDs = cloneStringSlice(s.ConfigDirs), cloneStringSlice(s.DarwinBundleIDs)
	out.WindowsExes, out.HostMatchTokens = cloneStringSlice(s.WindowsExes), cloneStringSlice(s.HostMatchTokens)
	return out
}

func AllAgentSpecs() []AgentSpec {
	out := make([]AgentSpec, len(registeredAgents))
	for i, s := range registeredAgents {
		out[i] = s.clone()
	}
	return out
}

func LookupAgentSpec(id string) (AgentSpec, bool) {
	norm := strings.ToLower(trimStr(id))
	for _, s := range registeredAgents {
		if norm != "" && s.ID == norm {
			return s.clone(), true
		}
	}
	return AgentSpec{}, false
}

func IsRegisteredClientID(id string) bool { _, ok := LookupAgentSpec(id); return ok }

func HasInstalledClientConfigDir(clientID, homeDir string) bool {
	spec, ok := LookupAgentSpec(clientID)
	home := trimStr(homeDir)
	return ok && home != "" && firstExistingClientPath([]string{home}, spec.ConfigDirs, true) != ""
}

func firstExistingClientPath(roots, relPaths []string, wantDir bool) string {
	for _, root := range roots {
		if trimStr(root) == "" {
			continue
		}
		for _, rel := range relPaths {
			cand := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/")))
			if (wantDir && dirExists(cand)) || (!wantDir && fileExistsRegular(cand)) {
				return cand
			}
		}
	}
	return ""
}

func FindInstalledClientAppPathForOS(clientID, homeDir, goos string) string {
	spec, ok := LookupAgentSpec(clientID)
	home := trimStr(homeDir)
	if !ok || home == "" {
		return ""
	}
	if firstNonEmpty(strings.ToLower(trimStr(goos)), runtime.GOOS) == "darwin" {
		return firstExistingClientPath([]string{filepath.Join(home, "Applications")}, spec.DarwinApps, true)
	}
	roots := []string{
		filepath.Join(home, "AppData", "Local"), filepath.Join(home, "Program Files"),
		filepath.Join(home, "Program Files (x86)"), filepath.Join(home, "AppData", "Roaming"),
	}
	return firstExistingClientPath(roots, spec.WindowsRelPaths, false)
}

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
	localAppData := trimStr(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	roots := []string{localAppData, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("APPDATA")}
	if hit := firstExistingClientPath(roots, spec.WindowsRelPaths, false); hit != "" {
		return hit
	}
	return FindInstalledClientAppPathForOS(spec.ID, home, runtime.GOOS)
}

func QuoteCommandPath(exePath, goos string) string {
	trimmed := strings.Trim(trimStr(exePath), `"`)
	if trimmed == "" {
		return ""
	}
	if isWinOS(trimStr(goos)) {
		return `"` + strings.ReplaceAll(cleanPathForOS(trimmed, "windows"), `"`, `\"`) + `"`
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(trimmed) + `"`
}

func ResolveHostActivationTargets(att AttentionCardState) HostActivationTargets {
	out := HostActivationTargets{TargetPID: att.TargetPID}
	seenMac, seenWin := map[string]bool{}, map[string]bool{}
	add := func(dst *[]string, seen map[string]bool, items ...string) {
		for _, raw := range items {
			if t := trimStr(raw); t != "" && !seen[strings.ToLower(t)] {
				seen[strings.ToLower(t)] = true
				*dst = append(*dst, t)
			}
		}
	}
	matchToken := func(low string, includeMac bool) {
		for _, r := range terminalHostRules {
			if strings.Contains(low, r.match) {
				if includeMac {
					add(&out.DarwinBundleIDs, seenMac, r.macIDs...)
				}
				add(&out.WindowsExes, seenWin, r.winExes...)
			}
		}
		for _, s := range registeredAgents {
			if containsAnySub(low, s.HostMatchTokens...) {
				if includeMac {
					add(&out.DarwinBundleIDs, seenMac, s.DarwinBundleIDs...)
				}
				add(&out.WindowsExes, seenWin, s.WindowsExes...)
			}
		}
	}
	if bid := trimStr(att.TargetBundleID); bid != "" {
		add(&out.DarwinBundleIDs, seenMac, bid)
		matchToken(strings.ToLower(bid), false)
	}
	if tp := strings.ToLower(trimStr(att.TermProgram)); tp != "" {
		if tp == "wt" || tp == "wt.exe" {
			add(&out.WindowsExes, seenWin, "WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe")
		} else if tp == "code" {
			add(&out.DarwinBundleIDs, seenMac, "com.microsoft.VSCode")
			add(&out.WindowsExes, seenWin, "Code.exe")
		}
		matchToken(tp, true)
	}
	if cid := strings.ToLower(trimStr(att.ClientID)); cid != "" {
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
