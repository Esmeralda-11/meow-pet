package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

type ss = []string

var registeredAgents = []AgentSpec{
	{
		ID: "antigravity", DisplayName: "Antigravity", Mode: "plugin", WorkshopVisible: true,
		DarwinApps:      ss{"Antigravity.app"},
		WindowsRelPaths: ss{"Programs/Antigravity/Antigravity.exe", "Antigravity/Antigravity.exe"},
		ConfigDirs:      ss{".gemini/config/plugins", ".gemini/antigravity"},
		ConfigRelPath:   ".gemini/config/plugins/meow-pet",
		DarwinBundleIDs: ss{"com.google.antigravity", "com.antigravity.app"},
		WindowsExes:     ss{"Antigravity.exe"}, HostMatchTokens: ss{"antigravity"},
	},
	{
		ID: "claude-code", DisplayName: "Claude Code", Mode: "hook", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      ss{"Claude.app"},
		WindowsRelPaths: ss{"Programs/Claude/Claude.exe", "AnthropicClaude/claude.exe"},
		ConfigDirs:      ss{".claude"}, ConfigRelPath: ".claude/settings.json",
		DarwinBundleIDs: ss{"com.anthropic.claudefordesktop"},
		WindowsExes:     ss{"Claude.exe"}, HostMatchTokens: ss{"claudefordesktop"},
	},
	{
		ID: "cursor", DisplayName: "Cursor", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      ss{"Cursor.app"},
		WindowsRelPaths: ss{"Programs/cursor/Cursor.exe", "cursor/Cursor.exe"},
		ConfigDirs:      ss{".cursor"}, ConfigRelPath: ".cursor/mcp.json",
		DarwinBundleIDs: ss{"com.todesktop.230313mzl4w4u92", "com.cursor.Cursor"},
		WindowsExes:     ss{"Cursor.exe"}, HostMatchTokens: ss{"cursor", "230313mzl4w4u92"},
	},
	{
		ID: "opencode", DisplayName: "OpenCode", Mode: "mcp", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      ss{"OpenCode.app"},
		WindowsRelPaths: ss{"Programs/OpenCode/OpenCode.exe", "OpenCode/OpenCode.exe"},
		ConfigDirs:      ss{".config/opencode", ".opencode"}, ConfigRelPath: ".config/opencode/opencode.json",
		DarwinBundleIDs: ss{"ai.opencode.app"},
		WindowsExes:     ss{"OpenCode.exe"}, HostMatchTokens: ss{"opencode"},
	},
	{
		ID: "codex", DisplayName: "Codex", Mode: "mcp", WorkshopVisible: true, IsCLIAgent: true,
		DarwinApps:      ss{"Codex.app"},
		WindowsRelPaths: ss{"Programs/Codex/Codex.exe", "Codex/Codex.exe"},
		ConfigDirs:      ss{".codex"}, ConfigRelPath: ".codex/config.toml",
		DarwinBundleIDs: ss{"com.openai.codex"},
		WindowsExes:     ss{"Codex.exe"}, HostMatchTokens: ss{"openai.codex"},
	},
	{
		ID: "qoder", DisplayName: "Qoder", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      ss{"Qoder.app"},
		WindowsRelPaths: ss{"Programs/Qoder/Qoder.exe", "Qoder/Qoder.exe"},
		ConfigDirs:      ss{".qoder"}, ConfigRelPath: ".qoder/mcp.json",
		DarwinBundleIDs: ss{"com.qoder.app", "com.qoder.ide", "com.alibaba.qoder"},
		WindowsExes:     ss{"Qoder.exe"}, HostMatchTokens: ss{"qoder"},
	},
	{
		ID: "workbuddy", DisplayName: "WorkBuddy", Mode: "mcp", WorkshopVisible: true,
		DarwinApps:      ss{"WorkBuddy.app", "WorkBuddy AI.app"},
		WindowsRelPaths: ss{"Programs/WorkBuddy/WorkBuddy.exe", "WorkBuddy/WorkBuddy.exe"},
		ConfigDirs:      ss{".workbuddy"}, ConfigRelPath: ".workbuddy/mcp.json",
		DarwinBundleIDs: ss{"com.tencent.workbuddy", "com.workbuddy.app"},
		WindowsExes:     ss{"WorkBuddy.exe"}, HostMatchTokens: ss{"workbuddy"},
	},
	{
		ID: "doubao", DisplayName: "豆包", Mode: "guide", WorkshopVisible: true,
		DarwinApps:      ss{"Doubao.app", "豆包.app"},
		WindowsRelPaths: ss{"Doubao/Doubao.exe", "Doubao/Application/Doubao.exe"},
		ConfigDirs:      ss{".doubao"},
		DarwinBundleIDs: ss{"com.bot.pc.doubao", "com.bytedance.doubao"},
		WindowsExes:     ss{"Doubao.exe"}, HostMatchTokens: ss{"doubao"},
	},
}

var terminalHostRules = []struct {
	match           string
	macIDs, winExes ss
}{
	{"iterm", ss{"com.googlecode.iterm2"}, nil},
	{"warp", ss{"dev.warp.Warp-Stable", "dev.warp.Warp"}, ss{"warp.exe"}},
	{"apple_terminal", ss{"com.apple.Terminal"}, nil},
	{"wezterm", ss{"com.github.wez.wezterm"}, ss{"wezterm-gui.exe"}},
	{"ghostty", ss{"com.mitchellh.ghostty"}, nil},
	{"alacritty", ss{"org.alacritty"}, ss{"alacritty.exe"}},
	{"kitty", ss{"net.kovidgoyal.kitty"}, nil},
	{"vscode", ss{"com.microsoft.VSCode", "com.microsoft.VSCodeInsiders"}, ss{"Code.exe", "Code - Insiders.exe"}},
	{"windowsterminal", nil, ss{"WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe"}},
	{"terminal", ss{"com.apple.Terminal"}, nil},
	{"pwsh", nil, ss{"WindowsTerminal.exe", "pwsh.exe", "powershell.exe", "wt.exe"}},
	{"powershell", nil, ss{"WindowsTerminal.exe", "powershell.exe", "pwsh.exe", "wt.exe"}},
	{"cmd", nil, ss{"WindowsTerminal.exe", "cmd.exe", "wt.exe"}},
}

var cliFallbackDarwinBundleIDs = ss{
	"com.googlecode.iterm2", "dev.warp.Warp-Stable", "com.mitchellh.ghostty",
	"com.github.wez.wezterm", "com.apple.Terminal", "com.microsoft.VSCode",
	"com.todesktop.230313mzl4w4u92", "com.google.antigravity", "com.qoder.ide",
}

var cliFallbackWindowsExes = ss{
	"WindowsTerminal.exe", "wt.exe", "pwsh.exe", "powershell.exe", "cmd.exe",
	"Code.exe", "Cursor.exe", "Antigravity.exe", "Qoder.exe",
}

func (s AgentSpec) clone() AgentSpec {
	out := s
	out.DarwinApps, out.WindowsRelPaths = slices.Clone(s.DarwinApps), slices.Clone(s.WindowsRelPaths)
	out.ConfigDirs, out.DarwinBundleIDs = slices.Clone(s.ConfigDirs), slices.Clone(s.DarwinBundleIDs)
	out.WindowsExes, out.HostMatchTokens = slices.Clone(s.WindowsExes), slices.Clone(s.HostMatchTokens)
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
	norm := lowerTrim(id)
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
	return ok && home != "" && firstExistingClientPath(ss{home}, spec.ConfigDirs, true) != ""
}

func firstExistingClientPath(roots, relPaths ss, wantDir bool) string {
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
	if firstNonEmpty(lowerTrim(goos), runtime.GOOS) == "darwin" {
		return firstExistingClientPath(ss{filepath.Join(home, "Applications")}, spec.DarwinApps, true)
	}
	roots := ss{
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
		if hit := firstExistingClientPath(ss{"/Applications"}, spec.DarwinApps, true); hit != "" {
			return hit
		}
		return FindInstalledClientAppPathForOS(spec.ID, home, "darwin")
	}
	localAppData := trimStr(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	roots := ss{localAppData, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("APPDATA")}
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
	if tp := lowerTrim(att.TermProgram); tp != "" {
		if tp == "wt" || tp == "wt.exe" {
			add(&out.WindowsExes, seenWin, "WindowsTerminal.exe", "wt.exe", "pwsh.exe", "cmd.exe")
		} else if tp == "code" {
			add(&out.DarwinBundleIDs, seenMac, "com.microsoft.VSCode")
			add(&out.WindowsExes, seenWin, "Code.exe")
		}
		matchToken(tp, true)
	}
	if cid := lowerTrim(att.ClientID); cid != "" {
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
