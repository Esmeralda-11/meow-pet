package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AgentSpec 声明单个 AI 客户端在全仓唯一的静态元数据与本机安装探测规则。
type AgentSpec struct {
	ID              string
	DisplayName     string
	Mode            string
	WorkshopVisible bool
	DarwinApps      []string
	WindowsRelPaths []string
	ConfigDirs      []string
	ConfigRelPath   string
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
	},
	{
		ID:              "claude-code",
		DisplayName:     "Claude Code",
		Mode:            "hook",
		WorkshopVisible: false,
		DarwinApps:      []string{"Claude.app"},
		WindowsRelPaths: []string{"Programs/Claude/Claude.exe", "AnthropicClaude/claude.exe"},
		ConfigDirs:      []string{".claude"},
		ConfigRelPath:   ".claude/settings.json",
	},
	{
		ID:              "cursor",
		DisplayName:     "Cursor",
		Mode:            "mcp",
		WorkshopVisible: false,
		DarwinApps:      []string{"Cursor.app"},
		WindowsRelPaths: []string{"Programs/cursor/Cursor.exe", "cursor/Cursor.exe"},
		ConfigDirs:      []string{".cursor"},
		ConfigRelPath:   ".cursor/mcp.json",
	},
	{
		ID:              "opencode",
		DisplayName:     "OpenCode",
		Mode:            "mcp",
		WorkshopVisible: false,
		DarwinApps:      []string{"OpenCode.app"},
		WindowsRelPaths: []string{"Programs/OpenCode/OpenCode.exe", "OpenCode/OpenCode.exe"},
		ConfigDirs:      []string{".config/opencode", ".opencode"},
		ConfigRelPath:   ".config/opencode/opencode.json",
	},
	{
		ID:              "codex",
		DisplayName:     "Codex",
		Mode:            "mcp",
		WorkshopVisible: true,
		DarwinApps:      []string{"Codex.app"},
		WindowsRelPaths: []string{"Programs/Codex/Codex.exe", "Codex/Codex.exe"},
		ConfigDirs:      []string{".codex"},
		ConfigRelPath:   ".codex/config.toml",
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
	},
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
	home := strings.TrimSpace(homeDir)
	if home == "" {
		return false
	}
	spec, ok := LookupAgentSpec(clientID)
	if !ok {
		return false
	}
	for _, rel := range spec.ConfigDirs {
		if dirExists(filepath.Join(home, filepath.FromSlash(rel))) {
			return true
		}
	}
	return false
}

// FindInstalledClientAppPathForOS 在给定用户目录与目标平台下执行无全局副作用的客户端程序探测。
func FindInstalledClientAppPathForOS(clientID, homeDir, goos string) string {
	spec, ok := LookupAgentSpec(clientID)
	if !ok {
		return ""
	}
	home := strings.TrimSpace(homeDir)
	if home == "" {
		return ""
	}
	osName := strings.ToLower(strings.TrimSpace(goos))
	if osName == "" {
		osName = runtime.GOOS
	}
	if osName == "darwin" {
		appsRoot := filepath.Join(home, "Applications")
		for _, appName := range spec.DarwinApps {
			if cand := filepath.Join(appsRoot, appName); dirExists(cand) {
				return cand
			}
		}
		return ""
	}
	winRoots := []string{
		filepath.Join(home, "AppData", "Local"),
		filepath.Join(home, "Program Files"),
		filepath.Join(home, "Program Files (x86)"),
		filepath.Join(home, "AppData", "Roaming"),
	}
	for _, root := range winRoots {
		for _, rel := range spec.WindowsRelPaths {
			normRel := filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))
			if cand := filepath.Join(root, normRel); fileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

// FindInstalledClientAppPath 探测当前宿主机已安装的客户端应用或可执行文件路径。
func FindInstalledClientAppPath(clientID string) string {
	spec, ok := LookupAgentSpec(clientID)
	if !ok {
		return ""
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		for _, appName := range spec.DarwinApps {
			if cand := filepath.Join("/Applications", appName); dirExists(cand) {
				return cand
			}
		}
		return FindInstalledClientAppPathForOS(spec.ID, home, "darwin")
	}
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	roots := []string{
		localAppData,
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("APPDATA"),
	}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, rel := range spec.WindowsRelPaths {
			normRel := filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))
			if cand := filepath.Join(root, normRel); fileExistsRegular(cand) {
				return cand
			}
		}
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
