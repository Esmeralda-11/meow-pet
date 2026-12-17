package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testRoundTripFunc func(*http.Request) (*http.Response, error)

func (f testRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestWorkshopAndBridgeHTTPAPI(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")

	ctrl := NewAppController(17999, true)
	defer ctrl.QuitApplication()

	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// 1. /api/health & /health 均返回当前 AppVersion + meow-go-native
	stCode, health := doJSON(http.MethodGet, "/api/health", nil)
	if stCode != 200 || health["version"] != AppVersion || health["engine"] != "meow-go-native" {
		t.Fatalf("unexpected /api/health: %d %+v", stCode, health)
	}

	// 2. POST /api/workshop/preview-cat：杂乱照片 422 messy_photo，纯色图 200 返回去底预览
	messyB64 := encodeTestNRGBADataURL(t, makeMessyLivingRoomPhoto(180, 180))
	code422, res422 := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": messyB64})
	if code422 != 422 || res422["code"] != "messy_photo" {
		t.Fatalf("expected 422 messy_photo on preview-cat, got %d %+v", code422, res422)
	}

	whiteCat := image.NewNRGBA(image.Rect(0, 0, 180, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 180; x++ {
			whiteCat.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	drawTestCatWithGreenEyes(whiteCat, 90, 112, 44, 56, color.NRGBA{64, 68, 76, 255})
	whiteB64 := encodeTestNRGBADataURL(t, whiteCat)

	codePrev, resPrev := doJSON(http.MethodPost, "/api/workshop/preview-cat", map[string]any{"imageBase64": whiteB64})
	if codePrev != 200 || resPrev["ok"] != true || resPrev["bgStripped"] != true || resPrev["previewUrl"] == "" {
		t.Fatalf("unexpected preview-cat response: %d %+v", codePrev, resPrev)
	}

	// 3. POST /api/workshop/import-cat：直接入库为紧凑稀疏图集 sparse-v3 (1×1=192×208) 并热切换为当前激活猫
	codeImp, resImp := doJSON(http.MethodPost, "/api/workshop/import-cat", map[string]any{
		"name":        "煤球二号",
		"packName":    "桌面萌宠",
		"imageBase64": whiteB64,
		"activate":    true,
	})
	if codeImp != 200 || resImp["ok"] != true || resImp["layout"] != "sparse-v3" {
		t.Fatalf("unexpected import-cat response: %d %+v", codeImp, resImp)
	}
	singlePackID, _ := resImp["packId"].(string)
	singleVarID, _ := resImp["variantId"].(string)
	codeSinglePoses, resSinglePoses := doJSON(http.MethodGet, "/api/workshop/cat-poses?packId="+singlePackID+"&variantId="+singleVarID, nil)
	if codeSinglePoses != 200 || resSinglePoses["ok"] != true {
		t.Fatalf("expected cat-poses to work on imported cat: %d %+v", codeSinglePoses, resSinglePoses)
	}

	_, stateSnap := doJSON(http.MethodGet, "/api/state", nil)
	settingsMap, _ := stateSnap["settings"].(map[string]any)
	if ctrl.StateSnapshot().Settings.PrimaryCat().PackID == "dahei" || settingsMap["packId"] != nil || settingsMap["variantId"] != nil {
		t.Fatalf("expected import-cat activate=true to switch primary cat without legacy packId/variantId, got %+v", settingsMap)
	}
	if settingsMap["powerSaverFps"] != float64(60) || settingsMap["perchOnWindows"] != true {
		t.Fatalf("expected 2.0 companion settings defaults (60fps + perchOnWindows) in /api/state, got %+v", settingsMap)
	}

	// 4. 验证已砍掉的 POST /api/toy 与 POST /api/workshop/ai-generate 均彻底移除（返回 404），同时喝水与催睡提醒保持正常
	codeRemovedToy, _ := doJSON(http.MethodPost, "/api/toy", map[string]any{"toy": "laser"})
	if codeRemovedToy != http.StatusNotFound {
		t.Fatalf("expected deleted POST /api/toy to return 404, got %d", codeRemovedToy)
	}
	codeRemovedAI, _ := doJSON(http.MethodPost, "/api/workshop/ai-generate", map[string]any{"provider": "openai", "prompt": "test"})
	if codeRemovedAI != http.StatusNotFound {
		t.Fatalf("expected deleted POST /api/workshop/ai-generate to return 404, got %d", codeRemovedAI)
	}

	hyd := 60
	bed := time.Now().Hour()
	_, _ = ctrl.ApplySettingsPatch(PetSettingsPatch{HydrationMinutes: &hyd, BedtimeHour: &bed})
	msg := ctrl.CheckCareReminders(time.Now().Add(61 * time.Minute))
	if !strings.Contains(msg, "喝口温水") {
		t.Fatalf("expected hydration reminder speech bubble, got %q", msg)
	}
	msgBed := ctrl.CheckCareReminders(time.Now())
	if !strings.Contains(msgBed, "休息") {
		t.Fatalf("expected bedtime reminder speech bubble, got %q", msgBed)
	}
}

func TestAgentConfigLosslessMergeBackupDriftAndMagpie409(t *testing.T) {
	tmpHome := t.TempDir()
	tmpMeow := filepath.Join(tmpHome, ".meow-pet")
	t.Setenv("MEOW_PET_HOME", tmpMeow)
	t.Setenv("MEOW_HEADLESS", "1")

	exeV1 := filepath.Join(tmpHome, "Downloads", "MeowPet")
	exeV2 := "/Applications/MeowPet.app/Contents/MacOS/MeowPet"

	// 预置用户已有配置文件（含注释与其他 MCP server，绝对不可在合并或断开时丢失）
	codexDir := filepath.Join(tmpHome, ".codex")
	qoderDir := filepath.Join(tmpHome, ".qoder")
	wbDir := filepath.Join(tmpHome, ".workbuddy")
	agyPluginsDir := filepath.Join(tmpHome, ".gemini", "config", "plugins")
	for _, d := range []string{codexDir, qoderDir, wbDir, agyPluginsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	origCodexTOML := strings.Join([]string{
		"# 用户顶层全局注释：请勿破坏",
		`model = "gpt-5-codex"`,
		"",
		"# 现有 GitHub MCP 服务",
		"[mcp_servers.github]",
		`command = "npx"`,
		`args = ["-y", "@modelcontextprotocol/server-github"]`,
		"",
	}, "\n")
	codexCfgPath := filepath.Join(codexDir, "config.toml")
	if err := os.WriteFile(codexCfgPath, []byte(origCodexTOML), 0o644); err != nil {
		t.Fatalf("write codex config: %v", err)
	}

	origQoderJSON := `{
  // 用户原有 Qoder 注释与配置
  "theme": "obsidian",
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "server-fs"]
    }
  }
}`
	qoderCfgPath := filepath.Join(qoderDir, "mcp.json")
	if err := os.WriteFile(qoderCfgPath, []byte(origQoderJSON), 0o644); err != nil {
		t.Fatalf("write qoder config: %v", err)
	}

	origWBJSON := `{"workspace":"default","mcpServers":{"git":{"command":"uvx","args":["mcp-server-git"]}}}`
	wbCfgPath := filepath.Join(wbDir, "mcp.json")
	if err := os.WriteFile(wbCfgPath, []byte(origWBJSON), 0o644); err != nil {
		t.Fatalf("write workbuddy config: %v", err)
	}

	ctrl := NewAppController(17996, true)
	defer ctrl.QuitApplication()
	ctrl.bridge.agentEnv = &AgentEnv{
		HomeDir:        tmpHome,
		MeowHomeDir:    tmpMeow,
		ExecutablePath: exeV1,
		Port:           17996,
		GOOS:           "darwin",
	}
	doJSON := func(method, path string, payload any) (int, map[string]any) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	// 1. 初始探测状态：5 个客户端齐全，位于 Downloads 时 inApplications=false
	cSt, rSt := doJSON(http.MethodGet, "/api/agents/status", nil)
	if cSt != 200 || rSt["ok"] != true || rSt["inApplications"] != false {
		t.Fatalf("unexpected initial /api/agents/status: %d %+v", cSt, rSt)
	}
	clientsArr, _ := rSt["clients"].([]any)
	if len(clientsArr) != 8 {
		t.Fatalf("expected 8 agent clients, got %d", len(clientsArr))
	}

	// 2. Codex TOML 锚点无损合并 + 自动备份验证
	cConnCodex, rConnCodex := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex"})
	if cConnCodex != 200 || rConnCodex["ok"] != true {
		t.Fatalf("connect codex failed: %d %+v", cConnCodex, rConnCodex)
	}
	codexBak, _ := rConnCodex["backupPath"].(string)
	if !strings.HasPrefix(codexBak, filepath.Join(tmpMeow, "backups", "agents")) {
		t.Fatalf("expected backup inside backups/agents, got %q", codexBak)
	}
	bakBytes, err := os.ReadFile(codexBak)
	if err != nil || string(bakBytes) != origCodexTOML {
		t.Fatalf("expected codex backup to match original file verbatim: err=%v", err)
	}
	mergedCodexBytes, _ := os.ReadFile(codexCfgPath)
	mergedCodex := string(mergedCodexBytes)
	for _, mustKeep := range []string{
		"# 用户顶层全局注释：请勿破坏",
		`model = "gpt-5-codex"`,
		"# 现有 GitHub MCP 服务",
		"[mcp_servers.github]",
		"@modelcontextprotocol/server-github",
		codexAnchorBegin,
		"[mcp_servers.meowpet]",
		strconv.Quote(cleanPathForOS(exeV1, ctrl.bridge.agentEnv.GOOS)),
		codexAnchorEnd,
	} {
		if !strings.Contains(mergedCodex, mustKeep) {
			t.Fatalf("merged codex config missing %q:\n%s", mustKeep, mergedCodex)
		}
	}

	// 3. Qoder & WorkBuddy JSON 无损合并（保留其他 mcpServers 与顶层字段）+ Antigravity 插件写入
	for _, cid := range []string{"qoder", "workbuddy", "antigravity"} {
		code, res := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": cid})
		if code != 200 || res["ok"] != true {
			t.Fatalf("connect %s failed: %d %+v", cid, code, res)
		}
		bak, _ := res["backupPath"].(string)
		if _, err := os.Stat(bak); err != nil {
			t.Fatalf("expected backup file for %s at %q: %v", cid, bak, err)
		}
	}

	var qoderParsed map[string]any
	qoderRaw, _ := os.ReadFile(qoderCfgPath)
	if err := json.Unmarshal(qoderRaw, &qoderParsed); err != nil {
		t.Fatalf("merged qoder json invalid: %v", err)
	}
	if qoderParsed["theme"] != "obsidian" {
		t.Fatalf("expected top-level theme preserved in qoder json, got %+v", qoderParsed)
	}
	qSrvs, _ := qoderParsed["mcpServers"].(map[string]any)
	if qSrvs["filesystem"] == nil || qSrvs["meowpet"] == nil {
		t.Fatalf("expected both filesystem and meowpet in qoder mcpServers: %+v", qSrvs)
	}

	var wbParsed map[string]any
	wbRaw, _ := os.ReadFile(wbCfgPath)
	if err := json.Unmarshal(wbRaw, &wbParsed); err != nil {
		t.Fatalf("merged workbuddy json invalid: %v", err)
	}
	wbSrvs, _ := wbParsed["mcpServers"].(map[string]any)
	if wbSrvs["git"] == nil || wbSrvs["meowpet"] == nil {
		t.Fatalf("expected both git and meowpet in workbuddy mcpServers: %+v", wbSrvs)
	}

	// 4. 路径漂移 pathDrift 检测 + inApplications 检测 + 一键修复
	ctrl.bridge.agentEnv.ExecutablePath = exeV2
	var driftResp AgentStatusResponse
	stRR := httptest.NewRecorder()
	ctrl.bridge.ServeHTTP(stRR, httptest.NewRequest(http.MethodGet, "/api/agents/status", nil))
	_ = json.Unmarshal(stRR.Body.Bytes(), &driftResp)
	if !driftResp.InApplications {
		t.Fatal("expected inApplications=true when executable is under /Applications/")
	}
	for _, c := range driftResp.Clients {
		if c.ID == "doubao" {
			if c.Mode != "guide" || !strings.Contains(c.Snippet, "17996") {
				t.Fatalf("unexpected doubao guide status: %+v", c)
			}
		} else if c.ID != "claude-code" && c.ID != "cursor" && c.ID != "opencode" && (!c.Connected || !c.PathDrift) {
			t.Fatalf("expected client %s to be connected=true and pathDrift=true after exe move, got %+v", c.ID, c)
		}
	}

	// 重新 connect Codex 一键修复漂移路径，且不重复追加锚点块
	cFix, _ := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex"})
	if cFix != 200 {
		t.Fatalf("expected codex drift repair 200, got %d", cFix)
	}
	fixedCodexBytes, _ := os.ReadFile(codexCfgPath)
	fixedCodex := string(fixedCodexBytes)
	if strings.Count(fixedCodex, codexAnchorBegin) != 1 || !strings.Contains(fixedCodex, strconv.Quote(cleanPathForOS(exeV2, ctrl.bridge.agentEnv.GOOS))) {
		t.Fatalf("expected single updated anchor block after drift repair:\n%s", fixedCodex)
	}

	// 5. 断开后干净清理（保留用户原有配置与其他 server）+ Antigravity .git 仓库防误删保护
	for _, cid := range []string{"codex", "qoder", "workbuddy", "antigravity"} {
		code, res := doJSON(http.MethodPost, "/api/agents/disconnect", map[string]any{"client": cid})
		if code != 200 || res["ok"] != true {
			t.Fatalf("disconnect %s failed: %d %+v", cid, code, res)
		}
	}
	afterCodexBytes, _ := os.ReadFile(codexCfgPath)
	afterCodex := string(afterCodexBytes)
	if strings.Contains(afterCodex, "meowpet") || !strings.Contains(afterCodex, "# 用户顶层全局注释：请勿破坏") || !strings.Contains(afterCodex, "[mcp_servers.github]") {
		t.Fatalf("expected clean codex disconnect preserving comments & github server, got:\n%s", afterCodex)
	}
	afterQoderBytes, _ := os.ReadFile(qoderCfgPath)
	var afterQoder map[string]any
	_ = json.Unmarshal(afterQoderBytes, &afterQoder)
	afterQSrvs, _ := afterQoder["mcpServers"].(map[string]any)
	if afterQSrvs["meowpet"] != nil || afterQSrvs["filesystem"] == nil || afterQoder["theme"] != "obsidian" {
		t.Fatalf("expected clean qoder disconnect preserving filesystem & theme, got: %+v", afterQoder)
	}

	// 验证损坏 JSON 绝不覆写破坏原文件
	brokenJSON := []byte(`{"mcpServers": { broken_syntax`)
	_ = os.WriteFile(qoderCfgPath, brokenJSON, 0o644)
	cBroken, _ := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "qoder"})
	if cBroken == 200 {
		t.Fatal("expected malformed qoder JSON to be rejected without overwriting")
	}
	stillBroken, _ := os.ReadFile(qoderCfgPath)
	if !bytes.Equal(stillBroken, brokenJSON) {
		t.Fatal("malformed qoder JSON file must remain untouched on parse failure")
	}
	_ = os.WriteFile(qoderCfgPath, afterQoderBytes, 0o644)

	// 验证 Antigravity 目录存在 .git 开发仓库时拒绝误删
	agyRepoDir := filepath.Join(agyPluginsDir, "meow-pet", ".git")
	_ = os.MkdirAll(agyRepoDir, 0o755)
	cGitProtect, _ := doJSON(http.MethodPost, "/api/agents/disconnect", map[string]any{"client": "antigravity"})
	if cGitProtect == 200 {
		t.Fatal("expected disconnect to refuse deleting antigravity plugin dir containing .git")
	}
	_ = os.RemoveAll(filepath.Join(agyPluginsDir, "meow-pet"))

	// 6. Magpie 托管避让 409 Conflict 拦截（force=false 拦截且不改文件，force=true 允许写入）
	magpieCodex := "# magpie:begin\n" + afterCodex
	_ = os.WriteFile(codexCfgPath, []byte(magpieCodex), 0o644)

	c409, r409 := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex", "force": false})
	if c409 != http.StatusConflict || r409["ok"] != false || r409["code"] != "MAGPIE_MANAGED" || r409["client"] != "codex" {
		t.Fatalf("expected 409 MAGPIE_MANAGED conflict, got %d %+v", c409, r409)
	}
	if snip, _ := r409["snippet"].(string); !strings.Contains(snip, "[mcp_servers.meowpet]") {
		t.Fatalf("expected copyable snippet in 409 response, got %q", snip)
	}
	untouchedMagpie, _ := os.ReadFile(codexCfgPath)
	if string(untouchedMagpie) != magpieCodex {
		t.Fatal("file managed by Magpie must not be modified when force=false")
	}

	cForce, rForce := doJSON(http.MethodPost, "/api/agents/connect", map[string]any{"client": "codex", "force": true})
	if cForce != 200 || rForce["ok"] != true {
		t.Fatalf("expected force=true to override Magpie block, got %d %+v", cForce, rForce)
	}
}

func TestMCPServerInitializeToolsListAndDualFraming(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmpHome)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_MCP_NO_AUTOSTART", "1")
	t.Setenv("MEOW_PET_NO_OPEN", "1")
	t.Setenv("MEOW_MCP_FRAMING", "")

	port := 17997
	var ctrl *AppController
	ln, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr == nil {
		port = ln.Addr().(*net.TCPAddr).Port
		ctrl = NewAppController(port, true)
		defer ctrl.QuitApplication()
		srv := &http.Server{Handler: ctrl.bridge}
		go func() { _ = srv.Serve(ln) }()
		defer srv.Close()
	} else if !strings.Contains(listenErr.Error(), "operation not permitted") {
		t.Fatalf("listen loopback: %v", listenErr)
	}

	// 1. NDJSON 换行帧协议验证：initialize + notifications/initialized（无响应）+ tools/list（7 个工具齐全）
	ndjsonInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"

	var ndjsonOut bytes.Buffer
	if err := ServeMCPStream(strings.NewReader(ndjsonInput), &ndjsonOut, port); err != nil {
		t.Fatalf("ServeMCPStream NDJSON error: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(ndjsonOut.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON responses (notification ignored), got %d:\n%s", len(lines), ndjsonOut.String())
	}

	var initResp map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("unmarshal initialize response: %v", err)
	}
	resInit, _ := initResp["result"].(map[string]any)
	srvInfo, _ := resInit["serverInfo"].(map[string]any)
	if resInit["protocolVersion"] != "2024-11-05" || srvInfo["name"] != "meow-pet" || srvInfo["version"] != AppVersion {
		t.Fatalf("unexpected initialize result: %+v", initResp)
	}

	var listResp map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("unmarshal tools/list response: %v", err)
	}
	resList, _ := listResp["result"].(map[string]any)
	toolsArr, _ := resList["tools"].([]any)
	wantTools := []string{
		"meow_pet_start",
		"meow_pet_notify",
		"meow_pet_state",
		"meow_pet_list_cats",
		"meow_pet_switch_cat",
		"meow_pet_import_sheet",
		"meow_pet_open_workshop",
	}
	if len(toolsArr) != len(wantTools) {
		t.Fatalf("expected %d MCP tools, got %d: %+v", len(wantTools), len(toolsArr), toolsArr)
	}
	gotToolSet := map[string]bool{}
	for _, item := range toolsArr {
		m, _ := item.(map[string]any)
		name, _ := m["name"].(string)
		gotToolSet[name] = true
	}
	for _, wt := range wantTools {
		if !gotToolSet[wt] {
			t.Fatalf("missing required MCP tool %q in tools/list: %+v", wt, gotToolSet)
		}
	}

	if listenErr != nil {
		if codeOffline := RunHookCLI([]string{"Stop", "--source", "codex"}, strings.NewReader(`{}`), 1); codeOffline != 0 {
			t.Fatalf("expected RunHookCLI offline to return 0 silently, got %d", codeOffline)
		}
		t.Skipf("sandbox blocks loopback bind for live HTTP bridge forwarding: %v", listenErr)
	}

	// 2. Content-Length 头部帧协议验证（含连续多帧无换行拼接：initialize + tools/call meow_pet_list_cats + meow_pet_notify）
	makeCLFrame := func(body string) string {
		return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	clStream := makeCLFrame(`{"jsonrpc":"2.0","id":"cl-1","method":"initialize","params":{"protocolVersion":"2024-11-05"}}`) +
		makeCLFrame(`{"jsonrpc":"2.0","id":"cl-2","method":"tools/call","params":{"name":"meow_pet_list_cats","arguments":{}}}`) +
		makeCLFrame(`{"jsonrpc":"2.0","id":"cl-3","method":"tools/call","params":{"name":"meow_pet_notify","arguments":{"text":"单测气泡通知","status":"WORKING"}}}`)

	var clOut bytes.Buffer
	if err := ServeMCPStream(strings.NewReader(clStream), &clOut, port); err != nil {
		t.Fatalf("ServeMCPStream Content-Length error: %v", err)
	}

	// 逐帧解析输出的 Content-Length 响应，核验头部字节长度与 JSON 载荷严格 1:1 匹配
	br := bufio.NewReader(&clOut)
	var clResponses []map[string]any
	for {
		hdr, herr := br.ReadString('\n')
		if herr == io.EOF && strings.TrimSpace(hdr) == "" {
			break
		}
		if !strings.HasPrefix(hdr, "Content-Length: ") {
			t.Fatalf("expected Content-Length header, got %q (err=%v)", hdr, herr)
		}
		n, nerr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(hdr, "Content-Length:")))
		if nerr != nil || n <= 0 {
			t.Fatalf("invalid Content-Length %q: %v", hdr, nerr)
		}
		sep, _ := br.ReadString('\n')
		if sep != "\r\n" {
			t.Fatalf("expected CRLF blank separator line, got %q", sep)
		}
		payload := make([]byte, n)
		if _, rerr := io.ReadFull(br, payload); rerr != nil {
			t.Fatalf("read Content-Length payload (%d bytes) failed: %v", n, rerr)
		}
		var parsed map[string]any
		if jerr := json.Unmarshal(payload, &parsed); jerr != nil {
			t.Fatalf("unmarshal Content-Length JSON payload: %v (%s)", jerr, string(payload))
		}
		clResponses = append(clResponses, parsed)
	}
	if len(clResponses) != 3 {
		t.Fatalf("expected 3 Content-Length responses, got %d", len(clResponses))
	}
	if clResponses[0]["id"] != "cl-1" || clResponses[1]["id"] != "cl-2" || clResponses[2]["id"] != "cl-3" {
		t.Fatalf("unexpected Content-Length response IDs: %+v", clResponses)
	}
	catsRes, _ := clResponses[1]["result"].(map[string]any)
	catsStruct, _ := catsRes["structuredContent"].(map[string]any)
	if catsStruct["ok"] != true {
		t.Fatalf("expected meow_pet_list_cats ok=true, got %+v", clResponses[1])
	}
	notifyRes, _ := clResponses[2]["result"].(map[string]any)
	notifyStruct, _ := notifyRes["structuredContent"].(map[string]any)
	if notifyStruct["delivered"] != true {
		t.Fatalf("expected meow_pet_notify delivered=true, got %+v", clResponses[2])
	}

	// 3. 验证极速钩子子命令 RunHookCLI（在线投递 + 离线静默返回 0）
	if code := RunHookCLI([]string{"PreInvocation", "--source", "codex"}, strings.NewReader(`{"tool_name":"go test","text":"正在跑测试"}`), port); code != 0 {
		t.Fatalf("expected RunHookCLI online exit 0, got %d", code)
	}
	snapHook := ctrl.StateSnapshot()
	if snapHook.Status != "WORKING" || (snapHook.SpeechText != "正在跑测试" && snapHook.ThinkingText != "正在跑测试") {
		t.Fatalf("expected RunHookCLI event delivered to controller, got status=%q speech=%q thinking=%q", snapHook.Status, snapHook.SpeechText, snapHook.ThinkingText)
	}
	if codeOffline := RunHookCLI([]string{"Stop", "--source", "codex"}, strings.NewReader(`{}`), 1); codeOffline != 0 {
		t.Fatalf("expected RunHookCLI offline to return 0 silently, got %d", codeOffline)
	}
}

func TestRefinementV2AgentNodeScriptSettingsMigrationAndFootPerch(t *testing.T) {
	// ── 精修 1：node + meow-mcp.mjs / 真实存在可执行文件零误报，仅目标确实丢失时才报位置已变动 + 零技术黑话 ──
	tmpHome := t.TempDir()
	tmpMeow := filepath.Join(tmpHome, ".meow-pet")
	t.Setenv("MEOW_PET_HOME", tmpMeow)

	realScript := filepath.Join(tmpHome, "cli", "meow-mcp.mjs")
	if err := os.MkdirAll(filepath.Dir(realScript), 0o755); err != nil {
		t.Fatalf("mkdir cli: %v", err)
	}
	if err := os.WriteFile(realScript, []byte("#!/usr/bin/env node\n"), 0o755); err != nil {
		t.Fatalf("write meow-mcp.mjs: %v", err)
	}
	oldInstalledExe := filepath.Join(tmpHome, "OldDir", "MeowPet")
	if err := os.MkdirAll(filepath.Dir(oldInstalledExe), 0o755); err != nil {
		t.Fatalf("mkdir OldDir: %v", err)
	}
	if err := os.WriteFile(oldInstalledExe, []byte("binary"), 0o755); err != nil {
		t.Fatalf("write oldInstalledExe: %v", err)
	}

	agyDir := filepath.Join(tmpHome, ".gemini", "config", "plugins", "meow-pet")
	codexDir := filepath.Join(tmpHome, ".codex")
	qoderDir := filepath.Join(tmpHome, ".qoder")
	for _, d := range []string{agyDir, codexDir, qoderDir} {
		_ = os.MkdirAll(d, 0o755)
	}
	// Antigravity 使用 command: "node" + 真实存在的 meow-mcp.mjs
	_ = os.WriteFile(filepath.Join(agyDir, "mcp_config.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meow-pet":{"command":"node","args":[%q]}}}`, realScript)), 0o644)
	// Codex 使用 command = "node" + 真实存在的 meow-mcp.mjs
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(fmt.Sprintf("[mcp_servers.meow-pet]\ncommand = \"node\"\nargs = [%q]\n", realScript)), 0o644)
	// Qoder 指向另一处但磁盘上依然真实存在的 MeowPet 可执行文件
	_ = os.WriteFile(filepath.Join(qoderDir, "mcp.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meowpet":{"command":%q,"args":["mcp"]}}}`, oldInstalledExe)), 0o644)

	env := AgentEnv{
		HomeDir:        tmpHome,
		MeowHomeDir:    tmpMeow,
		ExecutablePath: "/Applications/MeowPet.app/Contents/MacOS/MeowPet",
		Port:           17920,
		GOOS:           "darwin",
	}
	stValid := env.Status()
	for _, c := range stValid.Clients {
		if strings.Contains(c.Detail, "二进制") {
			t.Fatalf("client %s detail must never contain developer jargon '二进制': %q", c.ID, c.Detail)
		}
		if c.ID == "antigravity" || c.ID == "codex" || c.ID == "qoder" {
			// 1.x node 脚本残留与不匹配旧可执行文件均统一标记 PathDrift=true 提醒一键升级
			if !c.Connected || !c.PathDrift {
				t.Fatalf("expected %s with legacy node/old target != ExecutablePath to report connected=true and pathDrift=true, got %+v", c.ID, c)
			}
			if c.Detail != "原程序位置已移动或删除，点右侧按钮更新即可恢复" {
				t.Fatalf("expected %s friendly drift detail, got %q", c.ID, c.Detail)
			}
		}
	}

	// 当脚本与旧程序被移动/删除（磁盘上确实不存在）时，才准确标记 pathDrift == true 并给出通俗提示
	_ = os.Remove(realScript)
	_ = os.Remove(oldInstalledExe)
	stMoved := env.Status()
	for _, c := range stMoved.Clients {
		if strings.Contains(c.Detail, "二进制") {
			t.Fatalf("client %s drift detail must never contain '二进制': %q", c.ID, c.Detail)
		}
		if c.ID == "antigravity" || c.ID == "codex" || c.ID == "qoder" {
			if !c.Connected || !c.PathDrift {
				t.Fatalf("expected %s with deleted target to report pathDrift=true, got %+v", c.ID, c)
			}
			if c.Detail != "原程序位置已移动或删除，点右侧按钮更新即可恢复" {
				t.Fatalf("expected %s friendly drift detail, got %q", c.ID, c.Detail)
			}
		}
	}

	// ── 精修 2：旧版无 settingsVersion 且 powerSaverFps=24 自动迁移为 60 并置 version=2，后续用户改回 24 永久尊重 ──
	storeHome := t.TempDir()
	t.Setenv("MEOW_PET_HOME", storeHome)
	legacySettingsPath := filepath.Join(storeHome, "settings.json")
	legacyJSON := `{"packId":"dahei","variantId":"dahei","roam":"free","temperament":"daily","mainScale":1,"subagentScale":0.75,"powerSaverFps":24,"perchOnWindows":true}`
	if err := os.WriteFile(legacySettingsPath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy settings.json: %v", err)
	}
	ps := NewPackStore()
	migrated := ps.LoadSettings()
	if migrated.PowerSaverFps != 60 || migrated.SettingsVersion != 4 {
		t.Fatalf("expected legacy settings (no settingsVersion, powerSaverFps=24) to migrate to 60 & version=4, got fps=%d ver=%d", migrated.PowerSaverFps, migrated.SettingsVersion)
	}
	diskAfterMigrate, err := os.ReadFile(legacySettingsPath)
	if err != nil {
		t.Fatalf("read migrated settings.json: %v", err)
	}
	var rawMigrated map[string]any
	_ = json.Unmarshal(diskAfterMigrate, &rawMigrated)
	if rawMigrated["settingsVersion"] != float64(4) || rawMigrated["powerSaverFps"] != float64(60) || rawMigrated["packId"] != nil || rawMigrated["variantId"] != nil {
		t.Fatalf("expected migrated settings persisted on disk with settingsVersion=4, powerSaverFps=60 & no legacy packId/variantId, got %+v", rawMigrated)
	}
	// 用户主动开启省电模式（24），再次加载必须尊重用户选择保持 24
	migrated.PowerSaverFps = 24
	if err := ps.SaveSettings(migrated); err != nil {
		t.Fatalf("SaveSettings user explicit 24: %v", err)
	}
	reloadedUserChoice := ps.LoadSettings()
	if reloadedUserChoice.PowerSaverFps != 24 || reloadedUserChoice.SettingsVersion != 4 {
		t.Fatalf("expected explicit user powerSaverFps=24 with settingsVersion=4 to stay 24 on reload, got fps=%d ver=%d", reloadedUserChoice.PowerSaverFps, reloadedUserChoice.SettingsVersion)
	}

	// ── 精修 3：底部 20% 透明留白 8×11 精灵图（脚底比例 0.80），停靠 TopY=300 窗口顶边时轻压窗檐 2.5pt ──
	const cellW, cellH = 200, 200
	paddedSheet := image.NewNRGBA(image.Rect(0, 0, cellW*8, cellH*11))
	// 每格仅在 y=[32..159] 绘制不透明猫身与脚掌，底部 y=[160..199] 共 40 行（严格 20%）全透明留白
	for r := 0; r < 11; r++ {
		for c := 0; c < 8; c++ {
			ox, oy := c*cellW, r*cellH
			for y := 32; y < 160; y++ {
				for x := 56; x < 144; x++ {
					paddedSheet.SetNRGBA(ox+x, oy+y, color.NRGBA{40, 42, 48, 255})
				}
			}
		}
	}
	paddedPNG, err := encodePNGBytes(paddedSheet)
	if err != nil {
		t.Fatalf("encode padded sheet: %v", err)
	}
	paddedAtlas := NewSpriteAtlas(PetVariant{
		ID: "padded-cat", Name: "长毛奶牛猫", Layout: "codex-v2-8x11",
		FrameWidth: cellW, FrameHeight: cellH, Cols: 8, Rows: 11,
	}, paddedPNG)

	actor := NewCatActor("perch-tight-test", paddedAtlas, 0, 0, 1440, 900, 1.0, 600, false)
	if math.Abs(actor.FloorY-(900.0-2.0)) > 0.01 {
		t.Fatalf("expected desktop FloorY == workB - 2.0 (898.0), got %.2f", actor.FloorY)
	}
	topBar := ActiveWindowTopBar{Valid: true, Left: 200, Right: 1000, TopY: 300}
	actor.SetActiveWindowTopBar(topBar, true)
	actor.OnWindowPerch = true
	actor.Y = 300
	actor.State = StatePerched
	actor.ElapsedT = 0 // breath = 0

	pose := actor.CurrentPose(10.0, "daily")
	if pose.Frame == nil {
		t.Fatal("expected non-nil rendered software frame in CurrentPose")
	}
	// 实测渲染帧中最低不透明脚底像素行，换算真实屏幕 Y 坐标
	maxOpaqueRow := -1
	fb := pose.Frame.Bounds()
	for y := 0; y < fb.Dy(); y++ {
		rowOff := y * pose.Frame.Stride
		for x := 0; x < fb.Dx(); x++ {
			if pose.Frame.Pix[rowOff+x*4+3] > 24 {
				maxOpaqueRow = y
			}
		}
	}
	if maxOpaqueRow < 0 {
		t.Fatal("expected opaque pixels in rendered pose.Frame")
	}
	actualFootScreenY := pose.DrawTop + float64(maxOpaqueRow+1)
	paddedFyCore, _, _ := paddedAtlas.FootContactMetrics(0, 0, false)
	actualPawCoreY := pose.DrawTop + float64(pose.DrawH)*paddedFyCore
	const expPerchTuck = 2.5
	expPerchRY := clampFloat(132.0*0.022, 2.2, 3.2)
	expPerchShadowY := 300.0 + 1.0
	if math.Abs(actualPawCoreY-(300.0+expPerchTuck)) > 0.05 || actualFootScreenY < 300.0+1.5 || actualFootScreenY > 300.0+3.5 {
		t.Fatalf("expected perched paw core Y=%.2f (300+2.5) and lowest opaque foot Y in [301.5, 303.5], got core=%.2f foot=%.2f (DrawTop=%.2f, DrawH=%d, maxOpaqueRow=%d)",
			300.0+expPerchTuck, actualPawCoreY, actualFootScreenY, pose.DrawTop, pose.DrawH, maxOpaqueRow)
	}
	if math.Abs(pose.ShadowY-expPerchShadowY) > 0.02 || math.Abs(pose.ShadowRY-expPerchRY) > 0.02 {
		t.Fatalf("expected perched ShadowY=%.2f and ShadowRY=%.3f, got Y=%.2f RY=%.3f", expPerchShadowY, expPerchRY, pose.ShadowY, pose.ShadowRY)
	}
	// 验证 HitTest 精确覆盖猫身与轻压窗檐的猫爪，且猫耳上方远端空白不再误命中
	if !actor.HitTest(actor.X, pose.DrawTop+8) || !actor.HitTest(actor.X, 300.0) {
		t.Fatalf("expected HitTest to cover adjusted cat body and perched paws (DrawTop=%.2f)", pose.DrawTop)
	}
	if actor.HitTest(actor.X, 300.0-float64(pose.DrawH)+2.0) {
		t.Fatalf("expected empty air 20pt above shifted cat ears not to falsely trigger HitTest")
	}

	// ── 精修 1/2/4 内存级 HTTP Handler 全链路核验（零回环端口依赖，沙盒内直接跑通）──
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_DEV_WORKSHOP", "1")
	_ = os.WriteFile(legacySettingsPath, []byte(legacyJSON), 0o644) // 再次写入旧版 v1 配置验证 AppController 启动自动迁移
	ctrl := NewAppController(17991, true)
	defer ctrl.QuitApplication()
	ctrl.bridge.agentEnv = &env

	recReq := func(method, path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		ctrl.bridge.ServeHTTP(rr, req)
		return rr
	}

	rrState := recReq(http.MethodGet, "/api/state", "")
	if rrState.Code != http.StatusOK || !strings.Contains(rrState.Body.String(), `"powerSaverFps":60`) || !strings.Contains(rrState.Body.String(), `"settingsVersion":4`) {
		t.Fatalf("expected /api/state to reflect migrated powerSaverFps=60 & settingsVersion=4, got %d %s", rrState.Code, rrState.Body.String())
	}

	rrAgents := recReq(http.MethodGet, "/api/agents/status", "")
	if rrAgents.Code != http.StatusOK || strings.Contains(rrAgents.Body.String(), "二进制") || !strings.Contains(rrAgents.Body.String(), "原程序位置已移动或删除，点右侧按钮更新即可恢复") {
		t.Fatalf("unexpected /api/agents/status response: %d %s", rrAgents.Code, rrAgents.Body.String())
	}
	// 点击「更新位置」（POST /api/agents/connect）一键修复 Antigravity 失效路径后，pathDrift 立即归零
	rrFixAgy := recReq(http.MethodPost, "/api/agents/connect", `{"client":"antigravity"}`)
	if rrFixAgy.Code != http.StatusOK {
		t.Fatalf("expected antigravity connect/repair 200, got %d %s", rrFixAgy.Code, rrFixAgy.Body.String())
	}
	var afterFix AgentStatusResponse
	_ = json.Unmarshal(recReq(http.MethodGet, "/api/agents/status", "").Body.Bytes(), &afterFix)
	for _, c := range afterFix.Clients {
		if c.ID == "antigravity" && (!c.Connected || c.PathDrift || c.Detail != "已正常联动，无需额外配置") {
			t.Fatalf("expected antigravity after repair to be connected with pathDrift=false, got %+v", c)
		}
	}

	// 验证工坊 HTML / JS 文案彻底更新为通俗表达，零旧黑话残留
	htmlBody := recReq(http.MethodGet, "/workshop", "").Body.String()
	if !strings.Contains(htmlBody, "当前正从临时目录运行，建议拖进「应用程序」后再接入") {
		t.Fatalf("expected updated temporary dir notice in workshop/index.html")
	}
	appJS := recReq(http.MethodGet, "/workshop/app.js", "").Body.String()
	agentsJS := recReq(http.MethodGet, "/workshop/agents-panel.js", "").Body.String()
	kitJS := recReq(http.MethodGet, "/workshop/prompt-kit.js", "").Body.String()
	if !strings.Contains(agentsJS, "更新位置") || !strings.Contains(kitJS, "位置已变动") ||
		strings.Contains(appJS, "修复路径") || strings.Contains(agentsJS, "修复路径") || strings.Contains(kitJS, "路径需修复") {
		t.Fatalf("expected updated friendly labels (位置已变动 / 更新位置) and zero legacy labels in workshop JS")
	}
}

func TestStage1SlimmingLegacyEventCompatAndRemovedRoutes404(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17996, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17996, ctrl)

	call := func(method, path, rawBody string) (int, map[string]any) {
		var rdr *bytes.Reader
		if rawBody != "" {
			rdr = bytes.NewReader([]byte(rawBody))
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		if rawBody != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// 1) POST /api/event 携带外部旧钩子 telemetry / subagent / approval 等冗余字段必须静默忽略并返回 200
	legacyEventPayload := `{
		"source": "legacy-codex-hook",
		"event": "PreToolUse",
		"status": "CODING",
		"badge": "旧钩子兼容",
		"text": "正在修改源码",
		"thinkingText": "兼容外部旧字段",
		"telemetry": {"contextUsed": 48000, "contextLimit": 128000, "overallTokPerSec": 62.5},
		"subagent": {"id": "sub-1", "name": "explorer", "status": "WORKING", "progressText": "检索中"},
		"approval": {"id": "apr-1", "command": "rm -rf /tmp/foo", "risky": true}
	}`
	codeEv, resEv := call(http.MethodPost, "/api/event", legacyEventPayload)
	if codeEv != http.StatusOK || resEv["ok"] != true {
		t.Fatalf("expected legacy POST /api/event to return 200 ok, got code=%d res=%+v", codeEv, resEv)
	}
	snap := ctrl.StateSnapshot()
	if snap.Status != "CODING" || snap.Badge != "旧钩子兼容" || snap.SpeechText != "正在修改源码" || snap.ClientSource != "legacy-codex-hook" {
		t.Fatalf("unexpected state after legacy event: %+v", snap)
	}

	// 2) 已移除的审批弹窗与子代理多猫路由必须统一返回 404
	removedRoutes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/approval/pending", ""},
		{http.MethodPost, "/api/approval/pending", `{}`},
		{http.MethodPost, "/api/approval/request", `{"command":"git reset --hard"}`},
		{http.MethodPost, "/api/approval/respond", `{"id":"a1","decision":"allow"}`},
		{http.MethodPost, "/api/subagents/test", `{}`},
		{http.MethodPost, "/api/subagents/clear", `{}`},
	}
	for _, rt := range removedRoutes {
		c, _ := call(rt.method, rt.path, rt.body)
		if c != http.StatusNotFound {
			t.Fatalf("expected removed route %s %s to return 404, got %d", rt.method, rt.path, c)
		}
	}

	// 3) POST /api/settings 携带旧配置字段不报错，且 /api/state 不含已删除字段
	codeSet, resSet := call(http.MethodPost, "/api/settings", `{"temperament":"quiet","subagentScale":0.75,"showTelemetryBar":true,"showSubagentHud":true,"safetyGateEnabled":true}`)
	if codeSet != http.StatusOK || resSet["ok"] != true {
		t.Fatalf("expected POST /api/settings with legacy keys to return 200, got code=%d res=%+v", codeSet, resSet)
	}
	codeState, stateMap := call(http.MethodGet, "/api/state", "")
	if codeState != http.StatusOK {
		t.Fatalf("GET /api/state failed: %d", codeState)
	}
	for _, forbidden := range []string{"telemetry", "subagents", "pendingApprovals"} {
		if _, exists := stateMap[forbidden]; exists {
			t.Fatalf("expected /api/state to omit removed top-level key %q, got %+v", forbidden, stateMap)
		}
	}
	if settingsMap, ok := stateMap["settings"].(map[string]any); ok {
		for _, forbidden := range []string{"subagentScale", "showTelemetryBar", "showSubagentHud", "showSubagentName", "showSubagentProgress", "showSubagentBar", "safetyGateEnabled", "interceptRiskyOnly", "interceptAllCommands"} {
			if _, exists := settingsMap[forbidden]; exists {
				t.Fatalf("expected /api/state.settings to omit removed key %q, got %+v", forbidden, settingsMap)
			}
		}
	}
}

func TestBridgeHostSecFetchSiteWakeHealthAndWindowsAgentPathDrift(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	bridge := NewBridgeServer(17998, ctrl)

	// 1) DNS Rebinding / 非回环 Host 拦截 403，合法回环放行
	for _, badHost := range []string{"evil.rebind.invalid:17998", "192.168.1.20:17998", "attacker.localhost.evil:17998"} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = badHost
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-loopback Host %q, got %d", badHost, rec.Code)
		}
	}
	for _, okHost := range []string{"127.0.0.1:17998", "localhost:17998", "[::1]:17998", "127.0.0.1"} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = okHost
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for loopback Host %q, got %d", okHost, rec.Code)
		}
	}

	// 2) Sec-Fetch-Site: cross-site 跨站浏览器请求拦截 403，无头/同源请求放行
	reqCross := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	reqCross.Host = "127.0.0.1:17998"
	reqCross.RemoteAddr = "127.0.0.1:54321"
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	recCross := httptest.NewRecorder()
	bridge.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %d", recCross.Code)
	}
	reqSame := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	reqSame.Host = "127.0.0.1:17998"
	reqSame.RemoteAddr = "127.0.0.1:54321"
	reqSame.Header.Set("Sec-Fetch-Site", "same-origin")
	recSame := httptest.NewRecorder()
	bridge.ServeHTTP(recSame, reqSame)
	if recSame.Code != http.StatusOK {
		t.Fatalf("expected 200 for Sec-Fetch-Site: same-origin, got %d", recSame.Code)
	}

	// 3) WakeExistingInstance 校验 /health engine == "meow-go-native" 且 !headless（内存 RoundTripper 兼容无套接字沙盒）
	makeMockClient := func(fn func(*http.Request) *http.Response) *http.Client {
		return &http.Client{
			Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return fn(r), nil
			}),
		}
	}
	jsonResp := func(code int, body string) *http.Response {
		return &http.Response{
			StatusCode: code,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}
	}

	otherClient := makeMockClient(func(r *http.Request) *http.Response {
		return jsonResp(http.StatusOK, `{"ok":true,"engine":"other-service","headless":false}`)
	})
	if wakeExistingInstanceWithClient("http://127.0.0.1:17920", otherClient) {
		t.Fatal("expected wakeExistingInstanceWithClient to reject non-MeowPet engine")
	}

	headlessClient := makeMockClient(func(r *http.Request) *http.Response {
		return jsonResp(http.StatusOK, `{"ok":true,"engine":"meow-go-native","headless":true}`)
	})
	if wakeExistingInstanceWithClient("http://127.0.0.1:17920", headlessClient) {
		t.Fatal("expected wakeExistingInstanceWithClient to reject headless instance")
	}

	woke := false
	guiClient := makeMockClient(func(r *http.Request) *http.Response {
		if r.URL.Path == "/health" {
			return jsonResp(http.StatusOK, `{"ok":true,"engine":"meow-go-native","headless":false}`)
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/settings" {
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), `"petHidden":false`) {
				woke = true
			}
			return jsonResp(http.StatusOK, `{"ok":true}`)
		}
		return jsonResp(http.StatusNotFound, `{"ok":false}`)
	})
	if !wakeExistingInstanceWithClient("http://127.0.0.1:17920", guiClient) || !woke {
		t.Fatalf("expected wakeExistingInstanceWithClient to wake real GUI instance via POST /api/settings (woke=%v)", woke)
	}

	// 4) Windows 大小写不敏感路径比对、旧程序未删 PathDrift 检测与 agyConn 有效配置文件校验
	if !pathsEqualForOS(`D:\Apps\MeowPet\MeowPet.exe`, `d:\apps\meowpet\meowpet.exe`, "windows") {
		t.Fatal("expected case-insensitive Windows path match in pathsEqualForOS")
	}
	winHome := t.TempDir()
	winMeow := t.TempDir()
	agyDir := filepath.Join(winHome, ".gemini", "config", "plugins", "meow-pet")
	qoderDir := filepath.Join(winHome, ".qoder")
	_ = os.MkdirAll(agyDir, 0o755)
	_ = os.MkdirAll(qoderDir, 0o755)
	// 仅有空壳 plugin.json 但无 .mcp.json / mcp_config.json 时，agyConn 必须为 false
	_ = os.WriteFile(filepath.Join(agyDir, "plugin.json"), []byte(`{"name":"meow-pet"}`), 0o644)
	oldWinExe := filepath.Join(winHome, "OldPortable", "MeowPet.exe")
	_ = os.MkdirAll(filepath.Dir(oldWinExe), 0o755)
	_ = os.WriteFile(oldWinExe, []byte("MZ"), 0o755)
	_ = os.WriteFile(filepath.Join(qoderDir, "mcp.json"), []byte(fmt.Sprintf(`{"mcpServers":{"meowpet":{"command":%q,"args":["mcp"]}}}`, oldWinExe)), 0o644)

	winEnv := AgentEnv{
		HomeDir:        winHome,
		MeowHomeDir:    winMeow,
		ExecutablePath: `D:\Apps\MeowPet\MeowPet.exe`,
		Port:           17920,
		GOOS:           "windows",
	}
	stWin1 := winEnv.Status()
	if !stWin1.InApplications {
		t.Fatalf("expected fixed Windows folder %q to report InApplications=true", winEnv.ExecutablePath)
	}
	winTempEnv := winEnv
	winTempEnv.ExecutablePath = `C:\Windows\Temp\MeowPet\MeowPet.exe`
	if winTempEnv.Status().InApplications {
		t.Fatal("expected Windows Temp directory to report InApplications=false")
	}
	winUNCEnv := winEnv
	winUNCEnv.ExecutablePath = `\\Mac\Home\Desktop\MeowPet.exe`
	if winUNCEnv.Status().InApplications {
		t.Fatal("expected Windows UNC network path to report InApplications=false")
	}
	for _, c := range stWin1.Clients {
		if c.ID == "antigravity" && c.Connected {
			t.Fatalf("expected antigravity without valid MCP config file to report Connected=false, got %+v", c)
		}
		if c.ID == "qoder" && (!c.Connected || !c.PathDrift) {
			t.Fatalf("expected Windows qoder with undeleted old exe != ExecutablePath to report Connected=true & PathDrift=true, got %+v", c)
		}
	}
	// 写入大小写不同但指向同一 Windows 可执行路径的完整 Antigravity 配置（含 .mcp.json 与 hooks.json）后，Connected=true 且 PathDrift=false
	if _, _, err := winEnv.Connect("antigravity", false); err != nil {
		t.Fatalf("winEnv.Connect(antigravity) failed: %v", err)
	}
	for _, fn := range []string{".mcp.json", "mcp_config.json", "hooks.json"} {
		fp := filepath.Join(agyDir, fn)
		if raw, err := os.ReadFile(fp); err == nil {
			lowered := strings.ReplaceAll(string(raw), `D:\\Apps\\MeowPet\\MeowPet.exe`, `d:\\apps\\meowpet\\meowpet.exe`)
			lowered = strings.ReplaceAll(lowered, `D:\Apps\MeowPet\MeowPet.exe`, `d:\apps\meowpet\meowpet.exe`)
			_ = os.WriteFile(fp, []byte(lowered), 0o644)
		}
	}
	stWin2 := winEnv.Status()
	for _, c := range stWin2.Clients {
		if c.ID == "antigravity" && (!c.Connected || c.PathDrift) {
			t.Fatalf("expected case-insensitive Windows Antigravity config to report Connected=true & PathDrift=false, got %+v", c)
		}
	}
}

func TestUpdateCheckerSemverApiTrayAndPersistence(t *testing.T) {
	// 1) CompareSemver 全边界覆盖
	semverCases := []struct {
		a, b string
		want int
	}{
		{"v2.1.0", "2.0.0", 1},
		{"2.0.0", "v2.1.0", -1},
		{"v2.1.0", "2.1", 0},
		{"2.1", "v2.1.0", 0},
		{"v2.1.0", "v2.1.0-beta.1", 1},
		{"v2.1.0-beta.1", "v2.1.0", -1},
		{"v2.1.0-beta.2", "v2.1.0-beta.10", -1},
		{"v2.1.0-rc.1", "v2.1.0-beta.9", 1},
		{"v2.0.10", "v2.0.9", 1},
		{"v2.0.0+build.9", "2.0.0", 0},
	}
	for _, tc := range semverCases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	// 2) IsAllowedUpdateURL 白名单与非法域名/非安全协议拦截
	httpsPrefix := "https" + "://"
	httpPrefix := "http" + "://"
	ghHost := "github" + ".com"
	ghObjectsHost := "objects.githubusercontent" + ".com"
	ghReleaseAssetsHost := "release-assets.githubusercontent" + ".com"
	repoBase := httpsPrefix + ghHost + "/Esmeralda-11/meow-pet"
	archiveExt := "." + "zip"

	allowedURLs := []string{
		OfficialReleasesPageURL,
		repoBase + "/releases/tag/v2.1.0",
		repoBase + "/releases/download/v2.1.0/MeowPet-macOS" + archiveExt,
		httpsPrefix + ghObjectsHost + "/github-production-release-asset/123/asset",
		httpsPrefix + ghReleaseAssetsHost + "/github-production-release-asset/456/asset",
	}
	for _, u := range allowedURLs {
		if !IsAllowedUpdateURL(u) {
			t.Fatalf("expected allowed update URL %q", u)
		}
	}
	blockedURLs := []string{
		"",
		httpPrefix + ghHost + "/Esmeralda-11/meow-pet/releases/latest",
		httpsPrefix + "other-domain.test/Esmeralda-11/meow-pet/releases/latest",
		httpsPrefix + ghHost + "/other-owner/meow-pet/releases/latest",
		httpsPrefix + ghHost + "/Esmeralda-11/meow-pet-other/releases/latest",
		"localfile" + ":///tmp/item",
		"customscheme" + ":action",
	}
	for _, u := range blockedURLs {
		if IsAllowedUpdateURL(u) {
			t.Fatalf("expected blocked update URL %q", u)
		}
		if got := SanitizeUpdateURL(u); got != OfficialReleasesPageURL {
			t.Fatalf("expected SanitizeUpdateURL(%q) fallback to %q, got %q", u, OfficialReleasesPageURL, got)
		}
	}

	// 3) SelectPlatformDownloadURL 双端匹配（确保 darwin 不会被 windows 的 win 子串误匹配）与安全回退
	macPkg := repoBase + "/releases/download/v2.1.0/MeowPet-darwin-universal" + archiveExt
	winPkg := repoBase + "/releases/download/v2.1.0/MeowPet-windows-amd64" + archiveExt
	releasePage := repoBase + "/releases/tag/v2.1.0"
	sampleAssets := []githubReleaseAsset{
		{Name: "checksums.txt", BrowserDownloadURL: repoBase + "/releases/download/v2.1.0/checksums.txt"},
		{Name: "MeowPet-darwin-universal" + archiveExt, BrowserDownloadURL: macPkg},
		{Name: "MeowPet-windows-amd64" + archiveExt, BrowserDownloadURL: winPkg},
	}
	if got := SelectPlatformDownloadURL("darwin", sampleAssets, releasePage); got != macPkg {
		t.Fatalf("darwin asset selection = %q, want %q", got, macPkg)
	}
	if got := SelectPlatformDownloadURL("windows", sampleAssets, releasePage); got != winPkg {
		t.Fatalf("windows asset selection = %q, want %q", got, winPkg)
	}
	macOnlyAssets := []githubReleaseAsset{{Name: "MeowPet-darwin-arm64" + archiveExt, BrowserDownloadURL: macPkg}}
	if got := SelectPlatformDownloadURL("windows", macOnlyAssets, releasePage); got != releasePage {
		t.Fatalf("windows on darwin-only assets should fallback to %q, got %q", releasePage, got)
	}
	untrustedAssets := []githubReleaseAsset{{Name: "MeowPet-macos" + archiveExt, BrowserDownloadURL: httpsPrefix + "other-domain.test/pkg" + archiveExt}}
	if got := SelectPlatformDownloadURL("darwin", untrustedAssets, httpsPrefix+"other-domain.test/release"); got != OfficialReleasesPageURL {
		t.Fatalf("untrusted asset & html_url should fallback to official releases page, got %q", got)
	}

	// 4) SummarizeReleaseNotes Markdown 清洗、最多 2 行与 <= 160 字符截断
	rawNotes := "## v2.1.0 更新亮点\n\n- **新增** 纯 Go 原生静默版本检测与 [版本说明](" + OfficialReleasesPageURL + ")\n- 优化双端托盘菜单与 `update-state.json` 原子缓存，超长文本测试" +
		strings.Repeat("喵", 180) +
		"\n- 第三行应被省略"
	summary := SummarizeReleaseNotes(rawNotes)
	if strings.Contains(summary, "##") || strings.Contains(summary, "**") || strings.Contains(summary, httpsPrefix) || strings.Contains(summary, "第三行") {
		t.Fatalf("SummarizeReleaseNotes did not clean markdown or cap lines: %q", summary)
	}
	if len(strings.Split(summary, "\n")) > 2 || len([]rune(summary)) > 160 {
		t.Fatalf("SummarizeReleaseNotes exceeded 2 lines or 160 runes: lines=%d runes=%d text=%q", len(strings.Split(summary, "\n")), len([]rune(summary)), summary)
	}

	// 5) 离线模拟 GitHub Release API 全链路校验（httptest.Server，兼容零套接字沙箱回退）
	tmp := t.TempDir()
	t.Setenv("MEOW_PET_HOME", tmp)
	t.Setenv("MEOW_HEADLESS", "1")
	t.Setenv("MEOW_DISABLE_UPDATE_CHECK", "1")
	t.Setenv("MEOW_PET_NO_OPEN", "1")

	prevAppVer := AppVersion
	AppVersion = "2.0.0"
	defer func() { AppVersion = prevAppVer }()

	var (
		hits       int32
		respStatus int32 = http.StatusOK
		respTag          = "v2.1.0"
		respDraft  bool
		respPre    bool
		gotAccept  string
		gotUA      string
	)
	releaseHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		code := int(atomic.LoadInt32(&respStatus))
		if code != http.StatusOK {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"mock status"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		macAssetName := "MeowPet-macos-universal" + archiveExt
		winAssetName := "MeowPet-windows-x64" + archiveExt
		payload := map[string]any{
			"tag_name":     respTag,
			"name":         "MeowPet " + respTag,
			"body":         "- 新增纯 Go 原生新版本检测\n- 保持零打扰陪伴体验",
			"html_url":     repoBase + "/releases/tag/" + respTag,
			"published_at": "2026-12-13T12:00:00Z",
			"draft":        respDraft,
			"prerelease":   respPre,
			"assets": []map[string]any{
				{
					"name":                 macAssetName,
					"browser_download_url": repoBase + "/releases/download/" + respTag + "/" + macAssetName,
				},
				{
					"name":                 winAssetName,
					"browser_download_url": repoBase + "/releases/download/" + respTag + "/" + winAssetName,
				},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	})

	var mockClient *http.Client
	if ln, listenErr := net.Listen("tcp", "127.0.0.1:0"); listenErr == nil {
		srv := httptest.NewUnstartedServer(releaseHandler)
		srv.Listener = ln
		srv.Start()
		defer srv.Close()
		t.Setenv("MEOW_UPDATE_API_URL", srv.URL)
		mockClient = srv.Client()
	} else {
		t.Setenv("MEOW_UPDATE_API_URL", httpPrefix+"127.0.0.1:17999/releases/latest")
		mockClient = &http.Client{
			Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				releaseHandler.ServeHTTP(rec, r)
				return rec.Result(), nil
			}),
		}
	}

	fakeNow := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	wireUpdater := func(u *UpdateManager) {
		u.httpClient = mockClient
		u.goos = "darwin"
		u.nowFn = func() time.Time { return fakeNow }
	}

	ctrl := NewAppController(17998, true)
	defer ctrl.QuitApplication()
	wireUpdater(ctrl.updater)
	bridge := NewBridgeServer(17998, ctrl)

	doBridgeJSON := func(method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Host = "127.0.0.1:17998"
		req.RemoteAddr = "127.0.0.1:54321"
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		bridge.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	// 初始无更新时托盘严格维持 9 项
	if items := BuildTrayMenuItems(ctrl.StateSnapshot()); len(items) != 9 {
		t.Fatalf("expected initial tray menu strictly 9 items, got %d", len(items))
	}

	// 后台静默检查发现 v2.1.0：单次轻气泡 + 托盘变为 10 项 + GET /api/state 与 GET /api/update 同步
	updInfo := ctrl.CheckForUpdates(context.Background(), false)
	if !updInfo.HasUpdate || updInfo.LatestVersion != "2.1.0" || updInfo.Status != "available" {
		t.Fatalf("unexpected background update info: %+v", updInfo)
	}
	if gotAccept != "application/vnd.github+json" || !strings.HasPrefix(gotUA, "MeowPet/2.0.0") {
		t.Fatalf("unexpected request headers Accept=%q User-Agent=%q", gotAccept, gotUA)
	}
	wantBubble := "喵～发现 MeowPet v2.1.0 新版本啦，在工坊设置里可一键下载"
	if snap := ctrl.StateSnapshot(); snap.SpeechText != wantBubble || snap.Version != "2.0.0" || snap.Update == nil || !snap.Update.HasUpdate {
		t.Fatalf("expected speech bubble & state update, got speech=%q ver=%q upd=%+v", snap.SpeechText, snap.Version, snap.Update)
	}
	trayWithUpdate := BuildTrayMenuItems(ctrl.StateSnapshot())
	if len(trayWithUpdate) != 10 || trayWithUpdate[7].Action != "open_update" || trayWithUpdate[7].Title != "发现新版本 v2.1.0…" {
		t.Fatalf("expected 10 tray items with open_update at index 7, got %+v", trayWithUpdate)
	}

	recGetState, bodyGetState := doBridgeJSON(http.MethodGet, "/api/state", "")
	if recGetState.Code != http.StatusOK || bodyGetState["version"] != "2.0.0" {
		t.Fatalf("GET /api/state missing version: code=%d body=%v", recGetState.Code, bodyGetState)
	}

	// 24h 冷却期内后台检查直接命中本地缓存（不重复发请求、不重复弹气泡）
	ctrl.companion.Advance(time.Now().Add(time.Minute), true, false)
	hitsBeforeCooldown := atomic.LoadInt32(&hits)
	fakeNow = fakeNow.Add(2 * time.Hour)
	ctrl.CheckForUpdates(context.Background(), false)
	if atomic.LoadInt32(&hits) != hitsBeforeCooldown {
		t.Fatalf("expected 24h cooldown cache hit without HTTP call, hits %d -> %d", hitsBeforeCooldown, atomic.LoadInt32(&hits))
	}
	if snap := ctrl.StateSnapshot(); snap.SpeechText != "" {
		t.Fatalf("expected speech bubble not to repeat for v2.1.0, got %q", snap.SpeechText)
	}

	// 手动 POST /api/update/check 强制穿透 24h 缓存刷新，但同一版本仍不重弹气泡
	recManualCheck, _ := doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if recManualCheck.Code != http.StatusOK || atomic.LoadInt32(&hits) != hitsBeforeCooldown+1 {
		t.Fatalf("expected manual check to bypass cooldown, code=%d hits=%d", recManualCheck.Code, atomic.LoadInt32(&hits))
	}

	// POST /api/update/open 返回经白名单校验的 macOS 压缩包下载链接
	recOpen, bodyOpen := doBridgeJSON(http.MethodPost, "/api/update/open", "{}")
	wantOpenURL := repoBase + "/releases/download/v2.1.0/MeowPet-macos-universal" + archiveExt
	if recOpen.Code != http.StatusOK || bodyOpen["url"] != wantOpenURL {
		t.Fatalf("POST /api/update/open got code=%d url=%v, want %q", recOpen.Code, bodyOpen["url"], wantOpenURL)
	}

	// POST /api/update/dismiss 忽略当前新版：落盘 update-state.json、托盘恢复 9 项、重启后保持忽略
	recDismiss, _ := doBridgeJSON(http.MethodPost, "/api/update/dismiss", `{"version":"2.1.0"}`)
	if recDismiss.Code != http.StatusOK {
		t.Fatalf("POST /api/update/dismiss failed: %d", recDismiss.Code)
	}
	if !ctrl.StateSnapshot().Update.Dismissed {
		t.Fatalf("expected update dismissed=true after dismiss call")
	}
	if items := BuildTrayMenuItems(ctrl.StateSnapshot()); len(items) != 9 {
		t.Fatalf("expected tray menu back to 9 items after dismiss, got %d", len(items))
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "update-state.json")); statErr != nil {
		t.Fatalf("expected update-state.json persisted on disk: %v", statErr)
	}

	ctrl2 := NewAppController(17997, true)
	defer ctrl2.QuitApplication()
	wireUpdater(ctrl2.updater)
	snap2 := ctrl2.StateSnapshot()
	if snap2.Update == nil || !snap2.Update.HasUpdate || !snap2.Update.Dismissed {
		t.Fatalf("expected restarted controller to preserve dismissed state for v2.1.0, got %+v", snap2.Update)
	}
	if items2 := BuildTrayMenuItems(snap2); len(items2) != 9 {
		t.Fatalf("expected restarted controller tray menu to remain 9 items, got %d", len(items2))
	}

	// 远端发布更高版本 v2.2.0 时自动解除旧版忽略状态
	respTag = "v2.2.0"
	recNewer, _ := doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if recNewer.Code != http.StatusOK {
		t.Fatalf("manual check for v2.2.0 failed: %d", recNewer.Code)
	}
	snapNewer := ctrl.StateSnapshot()
	if snapNewer.Update == nil || snapNewer.Update.LatestVersion != "2.2.0" || snapNewer.Update.Dismissed {
		t.Fatalf("expected newer v2.2.0 to clear dismissed state, got %+v", snapNewer.Update)
	}
	if itemsNewer := BuildTrayMenuItems(snapNewer); len(itemsNewer) != 10 || itemsNewer[7].Title != "发现新版本 v2.2.0…" {
		t.Fatalf("expected tray menu to prompt v2.2.0, got %+v", itemsNewer)
	}

	// 远端版本 <= 当前版本时返回 up_to_date
	respTag = "v2.0.0"
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snapUp := ctrl.StateSnapshot(); snapUp.Update.HasUpdate || snapUp.Update.Status != "up_to_date" {
		t.Fatalf("expected up_to_date when remote == current, got %+v", snapUp.Update)
	}

	// 草稿或预发布版本被忽略：手动检查返回 no_release，后台静默检查不报错
	respTag = "v2.3.0-beta.1"
	respPre = true
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snapPre := ctrl.StateSnapshot(); snapPre.Update.HasUpdate || snapPre.Update.Status != "no_release" || snapPre.Update.Error != "暂未发布公开版本" {
		t.Fatalf("expected prerelease manual check -> no_release, got %+v", snapPre.Update)
	}
	respPre = false

	// HTTP 404 -> 手动检查返回 no_release
	atomic.StoreInt32(&respStatus, http.StatusNotFound)
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snap404 := ctrl.StateSnapshot(); snap404.Update.Status != "no_release" || snap404.Update.Error != "暂未发布公开版本" {
		t.Fatalf("expected 404 manual check -> no_release, got %+v", snap404.Update)
	}

	// HTTP 500 -> 手动检查明确返回中文 error；随后推进 >24h 触发后台静默检查绝不弹红字错误
	atomic.StoreInt32(&respStatus, http.StatusInternalServerError)
	_, _ = doBridgeJSON(http.MethodPost, "/api/update/check", "{}")
	if snap500 := ctrl.StateSnapshot(); snap500.Update.Status != "error" || !strings.Contains(snap500.Update.Error, "暂时无法连接更新服务") {
		t.Fatalf("expected 500 manual check -> Chinese error, got %+v", snap500.Update)
	}

	ctrlSilent := NewAppController(17996, true)
	defer ctrlSilent.QuitApplication()
	wireUpdater(ctrlSilent.updater)
	fakeNow = fakeNow.Add(48 * time.Hour)
	silentInfo := ctrlSilent.CheckForUpdates(context.Background(), false)
	if silentInfo.Status == "error" || silentInfo.Error != "" {
		t.Fatalf("expected background 500 check to remain silent without error, got %+v", silentInfo)
	}
}

func TestUpdateHardeningSecurityAndResilience(t *testing.T) {
	// 1. parseSemver 拒绝非法预发布后缀与超长字符串
	for _, bad := range []string{"2.1.0-", "2.1.0-beta..1", "2.1.0-beta&1", "2.1.0-rc 1", "2.1.0-" + strings.Repeat("a", 70)} {
		if parseSemver(bad).valid {
			t.Fatalf("expected parseSemver(%q) to be invalid", bad)
		}
	}
	if !parseSemver("v2.1.0-beta.1").valid {
		t.Fatal("expected v2.1.0-beta.1 to be valid semver")
	}

	// 2. MEOW_UPDATE_API_URL 仅允许本机回环地址，忽略任意外部地址
	tmp := t.TempDir()
	t.Setenv("MEOW_UPDATE_API_URL", "https://evil.example/releases/latest")
	um := NewUpdateManager(tmp)
	if got := um.effectiveEndpoint(); got != DefaultUpdateAPIEndpoint {
		t.Fatalf("expected external MEOW_UPDATE_API_URL to be ignored, got %q", got)
	}
	t.Setenv("MEOW_UPDATE_API_URL", "http://127.0.0.1:18799/latest")
	if got := um.effectiveEndpoint(); got != "http://127.0.0.1:18799/latest" {
		t.Fatalf("expected loopback MEOW_UPDATE_API_URL to be accepted, got %q", got)
	}
	t.Setenv("MEOW_UPDATE_API_URL", "")

	// 3. 默认 HTTP 客户端重定向钩子拦截跨域名与 HTTPS->HTTP 降级
	defClient := defaultUpdateHTTPClient()
	origReq, _ := http.NewRequest(http.MethodGet, DefaultUpdateAPIEndpoint, nil)
	for _, badTarget := range []string{
		"http://api.github.com/repos/Esmeralda-11/meow-pet/releases/latest",
		"https://evil.example/payload.json",
		"https://github.com.evil.example/releases/latest",
	} {
		nextReq, _ := http.NewRequest(http.MethodGet, badTarget, nil)
		if err := defClient.CheckRedirect(nextReq, []*http.Request{origReq}); err == nil {
			t.Fatalf("expected CheckRedirect to reject %q", badTarget)
		}
	}
	okReq, _ := http.NewRequest(http.MethodGet, "https://github.com/Esmeralda-11/meow-pet/releases/latest", nil)
	if err := defClient.CheckRedirect(okReq, []*http.Request{origReq}); err != nil {
		t.Fatalf("expected CheckRedirect to allow official GitHub HTTPS redirect, got %v", err)
	}

	// 4. 已有缓存新版时，手动检查遇 429 限流或 ctx 取消不得抹掉 HasUpdate、DownloadURL 与托盘项；且手动首检记录 NotifiedVersion 防次日重弹气泡；漏勾 prerelease 标志的测试版标签也需拦截
	repoBase := "https://github.com/Esmeralda-11/meow-pet"
	var mode int32 // 0=v2.1.0, 1=429, 2=untagged-prerelease
	fakeNow := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	mockClient := &http.Client{
		Transport: testRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			m := atomic.LoadInt32(&mode)
			if m == 1 {
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"message":"rate limit"}`)),
					Request:    r,
				}, nil
			}
			tag := "v2.1.0"
			if m == 2 {
				tag = "v2.4.0-rc.1"
			}
			payload := map[string]any{
				"tag_name":   tag,
				"name":       "MeowPet " + tag,
				"body":       "## 新特性\n- 修复若干边界问题",
				"html_url":   repoBase + "/releases/tag/" + tag,
				"draft":      false,
				"prerelease": false,
				"assets": []map[string]any{
					{"name": "MeowPet-macOS-universal.zip", "browser_download_url": repoBase + "/releases/download/" + tag + "/MeowPet-macOS-universal.zip"},
				},
			}
			b, _ := json.Marshal(payload)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(b)),
				Request:    r,
			}, nil
		}),
	}

	um2 := NewUpdateManager(t.TempDir())
	um2.httpClient = mockClient
	um2.goos = "darwin"
	um2.nowFn = func() time.Time { return fakeNow }
	um2.currentVersionFn = func() string { return "2.0.0" }

	// 手动首检发现 v2.1.0 -> 记录 NotifiedVersion，随后 25 小时后后台静默检查不再弹气泡
	infoManual, notifyManual := um2.Check(context.Background(), true)
	if !infoManual.HasUpdate || infoManual.LatestVersion != "2.1.0" || notifyManual != "" {
		t.Fatalf("expected manual discovery of v2.1.0 without bubble, got info=%+v notify=%q", infoManual, notifyManual)
	}
	fakeNow = fakeNow.Add(25 * time.Hour)
	_, notifyBg := um2.Check(context.Background(), false)
	if notifyBg != "" {
		t.Fatalf("expected background check after manual discovery NOT to pop duplicate bubble, got %q", notifyBg)
	}

	// 手动重检遇到 429 限流 -> 必须保留 HasUpdate=true 与 DownloadURL，仅附加错误提示
	atomic.StoreInt32(&mode, 1)
	info429, _ := um2.Check(context.Background(), true)
	wantDL := repoBase + "/releases/download/v2.1.0/MeowPet-macOS-universal.zip"
	if !info429.HasUpdate || info429.LatestVersion != "2.1.0" || info429.DownloadURL != wantDL || !strings.Contains(info429.Error, "检查过于频繁") {
		t.Fatalf("expected transient 429 manual error to preserve cached update & download URL, got %+v", info429)
	}
	if gotDL := um2.SafeDownloadURL(); gotDL != wantDL {
		t.Fatalf("expected SafeDownloadURL to preserve cached asset URL after 429, got %q", gotDL)
	}

	// 手动检查遇到 context.Canceled -> 保持既有快照不被篡改
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	infoCanceled, _ := um2.Check(cancelCtx, true)
	if !infoCanceled.HasUpdate || infoCanceled.LatestVersion != "2.1.0" {
		t.Fatalf("expected canceled manual check to keep cached update, got %+v", infoCanceled)
	}

	// 漏勾 prerelease 的 v2.4.0-rc.1 标签，对稳定版 2.0.0 返回 no_release
	atomic.StoreInt32(&mode, 2)
	um3 := NewUpdateManager(t.TempDir())
	um3.httpClient = mockClient
	um3.goos = "darwin"
	um3.currentVersionFn = func() string { return "2.0.0" }
	infoUntaggedPre, _ := um3.Check(context.Background(), true)
	if infoUntaggedPre.HasUpdate || infoUntaggedPre.Status != "no_release" {
		t.Fatalf("expected untagged prerelease v2.4.0-rc.1 to be ignored for stable client, got %+v", infoUntaggedPre)
	}
}
