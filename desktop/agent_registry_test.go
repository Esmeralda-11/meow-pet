package main

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAgentRegistryUniquenessAndLookupNormalization(t *testing.T) {
	specs := AllAgentSpecs()
	wantOrder := []string{
		"antigravity",
		"claude-code",
		"cursor",
		"opencode",
		"codex",
		"qoder",
		"workbuddy",
		"doubao",
	}
	wantCLI := map[string]bool{
		"claude-code": true,
		"opencode":    true,
		"codex":       true,
	}
	if len(specs) != len(wantOrder) {
		t.Fatalf("expected %d registered clients, got %d", len(wantOrder), len(specs))
	}

	seenID := make(map[string]bool, len(specs))
	seenName := make(map[string]bool, len(specs))
	validModes := map[string]bool{"plugin": true, "hook": true, "mcp": true, "guide": true}

	for i, s := range specs {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.DisplayName) == "" {
			t.Fatalf("spec[%d] has empty ID or DisplayName: %+v", i, s)
		}
		if s.ID != wantOrder[i] {
			t.Fatalf("spec[%d].ID = %q, want %q", i, s.ID, wantOrder[i])
		}
		if seenID[s.ID] {
			t.Fatalf("duplicate client ID %q", s.ID)
		}
		if seenName[s.DisplayName] {
			t.Fatalf("duplicate DisplayName %q", s.DisplayName)
		}
		if !validModes[s.Mode] {
			t.Fatalf("unexpected mode %q for client %q", s.Mode, s.ID)
		}
		if len(s.DarwinBundleIDs) == 0 || len(s.WindowsExes) == 0 || len(s.HostMatchTokens) == 0 {
			t.Fatalf("spec %q missing host activation metadata: %+v", s.ID, s)
		}
		if s.IsCLIAgent != wantCLI[s.ID] {
			t.Fatalf("spec %q IsCLIAgent = %v, want %v", s.ID, s.IsCLIAgent, wantCLI[s.ID])
		}
		seenID[s.ID] = true
		seenName[s.DisplayName] = true
	}

	// 验证返回副本不可篡改底层全局注册表（含新增宿主激活切片）
	specs[0].ID = "mutated"
	specs[0].DarwinApps[0] = "Mutated.app"
	specs[0].DarwinBundleIDs[0] = "com.mutated.bundle"
	specs[0].WindowsExes[0] = "Mutated.exe"
	specs[0].HostMatchTokens[0] = "mutated-token"
	fresh, ok := LookupAgentSpec("antigravity")
	if !ok || fresh.ID != "antigravity" ||
		fresh.DarwinApps[0] != "Antigravity.app" ||
		fresh.DarwinBundleIDs[0] != "com.google.antigravity" ||
		fresh.WindowsExes[0] != "Antigravity.exe" ||
		fresh.HostMatchTokens[0] != "antigravity" {
		t.Fatalf("registry slice mutated through caller copy: %+v", fresh)
	}

	for _, validRaw := range []string{
		"antigravity",
		"  Claude-Code \t",
		"CURSOR",
		" OpenCode\n",
		"CoDeX",
		"  qoder  ",
		"WorkBuddy",
		"DOUBAO",
	} {
		if !IsRegisteredClientID(validRaw) {
			t.Fatalf("expected IsRegisteredClientID(%q) == true", validRaw)
		}
	}

	for _, invalidRaw := range []string{"", "   ", "web", "standalone", "auto", "calc", "unknown-ide"} {
		if IsRegisteredClientID(invalidRaw) {
			t.Fatalf("expected IsRegisteredClientID(%q) == false", invalidRaw)
		}
		if _, found := LookupAgentSpec(invalidRaw); found {
			t.Fatalf("expected LookupAgentSpec(%q) not found", invalidRaw)
		}
	}
}

func TestResolveHostActivationTargetsAllClientsAndTerminals(t *testing.T) {
	// 1. 校验全部 8 个注册客户端的独立激活目标与 CLI 终端兜底行为
	clientCases := []struct {
		clientID  string
		wantMac0  string
		wantWin0  string
		expectCLI bool
	}{
		{"antigravity", "com.google.antigravity", "Antigravity.exe", false},
		{"claude-code", "com.anthropic.claudefordesktop", "Claude.exe", true},
		{"cursor", "com.todesktop.230313mzl4w4u92", "Cursor.exe", false},
		{"opencode", "ai.opencode.app", "OpenCode.exe", true},
		{"codex", "com.openai.codex", "Codex.exe", true},
		{"qoder", "com.qoder.app", "Qoder.exe", false},
		{"workbuddy", "com.tencent.workbuddy", "WorkBuddy.exe", false},
		{"doubao", "com.bot.pc.doubao", "Doubao.exe", false},
	}
	for _, tc := range clientCases {
		got := ResolveHostActivationTargets(AttentionCardState{TargetPID: 99, ClientID: tc.clientID})
		if got.TargetPID != 99 {
			t.Fatalf("%s: TargetPID = %d, want 99", tc.clientID, got.TargetPID)
		}
		if len(got.DarwinBundleIDs) == 0 || got.DarwinBundleIDs[0] != tc.wantMac0 {
			t.Fatalf("%s: DarwinBundleIDs = %v, want first %q", tc.clientID, got.DarwinBundleIDs, tc.wantMac0)
		}
		if len(got.WindowsExes) == 0 || got.WindowsExes[0] != tc.wantWin0 {
			t.Fatalf("%s: WindowsExes = %v, want first %q", tc.clientID, got.WindowsExes, tc.wantWin0)
		}
		hasITerm := containsString(got.DarwinBundleIDs, "com.googlecode.iterm2")
		hasWinTerm := containsString(got.WindowsExes, "WindowsTerminal.exe")
		if hasITerm != tc.expectCLI || hasWinTerm != tc.expectCLI {
			t.Fatalf("%s: CLI fallback mismatch (expectCLI=%v): mac=%v win=%v",
				tc.clientID, tc.expectCLI, got.DarwinBundleIDs, got.WindowsExes)
		}
	}

	// 2. 校验常见终端 TermProgram（含双端终端与宿主 IDE 别名）解析顺序与大小写去重
	termCases := []struct {
		termProgram string
		wantMac     string
		wantWin     string
	}{
		{"iTerm.app", "com.googlecode.iterm2", ""},
		{"Apple_Terminal", "com.apple.Terminal", ""},
		{"WarpTerminal", "dev.warp.Warp-Stable", "warp.exe"},
		{"WezTerm", "com.github.wez.wezterm", "wezterm-gui.exe"},
		{"ghostty", "com.mitchellh.ghostty", ""},
		{"Alacritty", "org.alacritty", "alacritty.exe"},
		{"kitty", "net.kovidgoyal.kitty", ""},
		{"vscode", "com.microsoft.VSCode", "Code.exe"},
		{"code", "com.microsoft.VSCode", "Code.exe"},
		{"cursor", "com.todesktop.230313mzl4w4u92", "Cursor.exe"},
		{"230313mzl4w4u92", "com.todesktop.230313mzl4w4u92", "Cursor.exe"},
		{"wt", "", "WindowsTerminal.exe"},
		{"wt.exe", "", "WindowsTerminal.exe"},
		{"WindowsTerminal", "", "WindowsTerminal.exe"},
		{"pwsh", "", "WindowsTerminal.exe"},
		{"powershell", "", "WindowsTerminal.exe"},
		{"cmd", "", "WindowsTerminal.exe"},
	}
	for _, tc := range termCases {
		got := ResolveHostActivationTargets(AttentionCardState{TermProgram: tc.termProgram})
		if tc.wantMac != "" && (len(got.DarwinBundleIDs) == 0 || got.DarwinBundleIDs[0] != tc.wantMac) {
			t.Fatalf("TermProgram=%q: DarwinBundleIDs=%v, want first %q", tc.termProgram, got.DarwinBundleIDs, tc.wantMac)
		}
		if tc.wantWin != "" && (len(got.WindowsExes) == 0 || got.WindowsExes[0] != tc.wantWin) {
			t.Fatalf("TermProgram=%q: WindowsExes=%v, want first %q", tc.termProgram, got.WindowsExes, tc.wantWin)
		}
	}

	// 3. 校验 TargetBundleID 最高优先级与大小写不敏感去重
	dupCheck := ResolveHostActivationTargets(AttentionCardState{
		TargetPID:      7788,
		TargetBundleID: "COM.GOOGLECODE.ITERM2",
		TermProgram:    "iTerm.app",
		ClientID:       "Claude Code",
	})
	if len(dupCheck.DarwinBundleIDs) == 0 || dupCheck.DarwinBundleIDs[0] != "COM.GOOGLECODE.ITERM2" {
		t.Fatalf("expected TargetBundleID preserved first, got %v", dupCheck.DarwinBundleIDs)
	}
	itermCount := 0
	for _, id := range dupCheck.DarwinBundleIDs {
		if strings.EqualFold(id, "com.googlecode.iterm2") {
			itermCount++
		}
	}
	if itermCount != 1 {
		t.Fatalf("expected case-insensitive deduplication for iTerm2 bundle ID, count=%d in %v", itermCount, dupCheck.DarwinBundleIDs)
	}
}

func TestFindInstalledClientAppPathForOSDarwinAndWindows(t *testing.T) {
	macHome := t.TempDir()
	if got := FindInstalledClientAppPathForOS("workbuddy", macHome, "darwin"); got != "" {
		t.Fatalf("expected empty macOS temp dir miss, got %q", got)
	}
	if got := FindInstalledClientAppPathForOS("unknown", macHome, "darwin"); got != "" {
		t.Fatalf("expected unknown client miss, got %q", got)
	}
	if got := FindInstalledClientAppPathForOS("antigravity", "", "darwin"); got != "" {
		t.Fatalf("expected empty homeDir miss without host fallback, got %q", got)
	}

	wbBundle := filepath.Join(macHome, "Applications", "WorkBuddy AI.app")
	if err := os.MkdirAll(wbBundle, 0o755); err != nil {
		t.Fatalf("mkdir macOS app bundle: %v", err)
	}
	if got := FindInstalledClientAppPathForOS("  WorkBuddy ", macHome, "darwin"); got != wbBundle {
		t.Fatalf("expected macOS bundle hit %q, got %q", wbBundle, got)
	}

	doubaoBundle := filepath.Join(macHome, "Applications", "豆包.app")
	if err := os.MkdirAll(doubaoBundle, 0o755); err != nil {
		t.Fatalf("mkdir doubao bundle: %v", err)
	}
	if got := FindInstalledClientAppPathForOS("doubao", macHome, "darwin"); got != doubaoBundle {
		t.Fatalf("expected doubao macOS bundle hit %q, got %q", doubaoBundle, got)
	}

	winHome := t.TempDir()
	if got := FindInstalledClientAppPathForOS("cursor", winHome, "windows"); got != "" {
		t.Fatalf("expected empty Windows temp dir miss, got %q", got)
	}

	cursorExe := filepath.Join(winHome, "AppData", "Local", "Programs", "cursor", "Cursor.exe")
	if err := os.MkdirAll(filepath.Dir(cursorExe), 0o755); err != nil {
		t.Fatalf("mkdir cursor win dir: %v", err)
	}
	if err := os.WriteFile(cursorExe, []byte("MZ"), 0o755); err != nil {
		t.Fatalf("write cursor exe: %v", err)
	}
	if got := FindInstalledClientAppPathForOS("CURSOR", winHome, "windows"); got != cursorExe {
		t.Fatalf("expected Windows exe hit %q, got %q", cursorExe, got)
	}

	doubaoWinExe := filepath.Join(winHome, "Program Files", "Doubao", "Application", "Doubao.exe")
	if err := os.MkdirAll(filepath.Dir(doubaoWinExe), 0o755); err != nil {
		t.Fatalf("mkdir doubao win dir: %v", err)
	}
	if err := os.WriteFile(doubaoWinExe, []byte("MZ"), 0o755); err != nil {
		t.Fatalf("write doubao exe: %v", err)
	}
	if got := FindInstalledClientAppPathForOS("doubao", winHome, "windows"); got != doubaoWinExe {
		t.Fatalf("expected Windows doubao exe hit %q, got %q", doubaoWinExe, got)
	}
}

func TestQuoteCommandPathCrossPlatformZeroDoubleBackslash(t *testing.T) {
	macSpaced := "/Applications/Meow Pet/MeowPet.app/Contents/MacOS/MeowPet"
	gotMac := QuoteCommandPath(macSpaced, "darwin")
	wantMac := `"/Applications/Meow Pet/MeowPet.app/Contents/MacOS/MeowPet"`
	if gotMac != wantMac {
		t.Fatalf("QuoteCommandPath(darwin) = %s, want %s", gotMac, wantMac)
	}

	winSpaced := `C:\Program Files\MeowPet\MeowPet.exe`
	gotWin := QuoteCommandPath(winSpaced, "windows")
	wantWin := `"C:\Program Files\MeowPet\MeowPet.exe"`
	if gotWin != wantWin {
		t.Fatalf("QuoteCommandPath(windows) = %s, want %s", gotWin, wantWin)
	}
	if strings.Contains(gotWin, `\\`) {
		t.Fatalf("QuoteCommandPath(windows) produced double backslash: %s", gotWin)
	}

	// 验证幂等去重外层引号与空路径安全返回
	if gotIdem := QuoteCommandPath(`"C:\Program Files\MeowPet\MeowPet.exe"`, "windows"); gotIdem != wantWin {
		t.Fatalf("expected idempotent Windows quoting %s, got %s", wantWin, gotIdem)
	}
	if gotEmpty := QuoteCommandPath("   ", "darwin"); gotEmpty != "" {
		t.Fatalf("expected empty path to quote to empty string, got %q", gotEmpty)
	}
}

func TestGPUPremulSheetOnDemandZeroPersistentCache(t *testing.T) {
	rt := reflect.TypeOf(SpriteAtlas{})
	for i := 0; i < rt.NumField(); i++ {
		fn := rt.Field(i).Name
		if strings.HasPrefix(strings.ToLower(fn), "gpu") {
			t.Fatalf("SpriteAtlas must not retain persistent GPU cache field %q", fn)
		}
	}

	cell := image.NewNRGBA(image.Rect(0, 0, StandardCellW, StandardCellH))
	for y := 40; y < 160; y++ {
		for x := 48; x < 144; x++ {
			cell.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
		}
	}
	sheet := BuildProgressive8x11Sheet(map[string]*image.NRGBA{"idle_open": cell})
	rawPNG, err := encodePNGBytes(sheet)
	if err != nil {
		t.Fatalf("encode test sheet: %v", err)
	}

	atlas := NewSpriteAtlas(PetVariant{
		ID:          "premul-check",
		Layout:      "codex-v2-8x11",
		Cols:        8,
		Rows:        11,
		FrameWidth:  StandardCellW,
		FrameHeight: StandardCellH,
	}, rawPNG)

	buf1, w, h, cols, rows, cw, ch := atlas.GPUPremulSheet()
	if w != 8*StandardCellW || h != 11*StandardCellH || cols != 8 || rows != 11 || cw != StandardCellW || ch != StandardCellH {
		t.Fatalf("unexpected GPUPremulSheet dimensions: %dx%d grid=%dx%d cell=%dx%d", w, h, cols, rows, cw, ch)
	}
	if len(buf1) != w*h*4 {
		t.Fatalf("expected buffer len %d, got %d", w*h*4, len(buf1))
	}

	// 核对半透明像素 (200,100,50,128) 的预乘 RGBA 值
	off := (80*w + 80) * 4
	if buf1[off+3] != 128 || buf1[off+0] != 100 || buf1[off+1] != 50 || buf1[off+2] != 25 {
		t.Fatalf("unexpected premultiplied RGBA at (80,80): [%d,%d,%d,%d]", buf1[off], buf1[off+1], buf1[off+2], buf1[off+3])
	}

	// 修改首次返回的临时切片不得污染后续调用（证明无常驻共享死缓存）
	buf1[off+0] = 7
	buf2, _, _, _, _, _, _ := atlas.GPUPremulSheet()
	if buf2[off+0] != 100 {
		t.Fatalf("expected fresh on-demand buffer without persistent cache, got mutated byte %d", buf2[off+0])
	}
}

func TestLegacyClientFilterJSONIgnoredAndDoubaoHonestGuide(t *testing.T) {
	legacyJSON := `{"packId":"dahei","variantId":"dahei","roam":"free","temperament":"quiet","mainScale":0.9,"clientFilter":"codex","powerSaverFps":60}`
	var st PetSettings
	if err := json.Unmarshal([]byte(legacyJSON), &st); err != nil {
		t.Fatalf("unmarshal legacy settings with clientFilter failed: %v", err)
	}
	st.Sanitize()
	if st.Temperament != "quiet" || st.MainScale != 0.9 || st.PrimaryCat().PackID != "dahei" {
		t.Fatalf("unexpected sanitized settings: %+v", st)
	}
	outBytes, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("marshal sanitized settings: %v", err)
	}
	if strings.Contains(strings.ToLower(string(outBytes)), "clientfilter") {
		t.Fatalf("marshaled PetSettings must not re-emit dead field clientFilter: %s", string(outBytes))
	}

	var patch PetSettingsPatch
	if err := json.Unmarshal([]byte(`{"temperament":"lively","clientFilter":"antigravity"}`), &patch); err != nil {
		t.Fatalf("unmarshal legacy patch with clientFilter failed: %v", err)
	}
	patch.Apply(&st)
	if st.Temperament != "lively" {
		t.Fatalf("expected patch temperament=lively applied, got %q", st.Temperament)
	}

	env := AgentEnv{
		HomeDir:        t.TempDir(),
		MeowHomeDir:    t.TempDir(),
		ExecutablePath: "/Applications/MeowPet.app/Contents/MacOS/MeowPet",
		Port:           17920,
		GOOS:           "darwin",
	}
	resp := env.Status()
	foundDoubao := false
	for _, c := range resp.Clients {
		if c.ID == "doubao" {
			foundDoubao = true
			if !strings.Contains(c.Snippet, "/api/event") || strings.Contains(c.Snippet, "生图") || strings.Contains(c.Snippet, "立绘提示词") {
				t.Fatalf("expected honest companion sync guide for doubao, got %q", c.Snippet)
			}
		}
	}
	if !foundDoubao {
		t.Fatal("expected doubao in AgentEnv.Status().Clients")
	}
}
