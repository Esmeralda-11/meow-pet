package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func mcpToolDefs() []map[string]any {
	sp := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	bp := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	sc := func(p map[string]any, req ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": p}; if len(req) > 0 { m["required"] = req }; return m
	}
	return []map[string]any{
		{"name": "meow_pet_start", "description": "启动或唤醒桌面猫宠（未运行则自动拉起，已隐藏则现身）", "inputSchema": sc(map[string]any{})},
		{"name": "meow_pet_notify", "description": "向桌面猫宠发送状态气泡、徽章或动作通知", "inputSchema": sc(map[string]any{"text": sp("气泡短句"), "status": sp("状态"), "badge": sp("徽章"), "expression": sp("表情"), "motion": sp("动作"), "source": sp("来源")})},
		{"name": "meow_pet_state", "description": "读取桌面猫宠在线状态、当前猫咪、设置与子代理列表", "inputSchema": sc(map[string]any{})},
		{"name": "meow_pet_list_cats", "description": "列出全部可用猫咪（含模板大黑与私有猫包）", "inputSchema": sc(map[string]any{})},
		{"name": "meow_pet_switch_cat", "description": "按标识或中文昵称切换桌面猫咪，或控制显示/隐藏", "inputSchema": sc(map[string]any{"packId": sp("猫包标识"), "variantId": sp("角色标识"), "name": sp("中文昵称"), "petHidden": bp("是否隐藏")})},
		{"name": "meow_pet_import_sheet", "description": "导入本地猫咪图片到工坊并热加载上桌", "inputSchema": sc(map[string]any{"imagePath": sp("本地图片路径"), "name": sp("猫咪昵称"), "packId": sp("分组标识"), "packName": sp("分组名"), "color": sp("主题色"), "layout": map[string]any{"type": "string", "enum": []string{"compact-4x3", "codex-v2-8x11", "single-image"}}, "cutout": bp("自动抠底")}, "imagePath", "name")},
		{"name": "meow_pet_open_workshop", "description": "打开猫咪工坊网页", "inputSchema": sc(map[string]any{"tab": map[string]any{"type": "string", "enum": []string{"gallery", "create", "workbench", "settings"}}, "openBrowser": bp("是否打开浏览器")})},
	}
}

func mcpLoopbackJSON(port int, method, path string, body any, timeout time.Duration) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body); if err != nil { return nil, err }
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), rd)
	if err != nil { return nil, err }
	req.Header.Set("Accept", "application/json")
	if body != nil { req.Header.Set("Content-Type", "application/json") }
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil { return nil, err }
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 400 || (out != nil && out["ok"] == false) {
		if msg, _ := out["error"].(string); msg != "" { return out, errors.New(msg) }
		return out, fmt.Errorf("本地服务返回错误 (%d)", resp.StatusCode)
	}
	if out == nil { out = map[string]any{"ok": true} }
	return out, nil
}

func ensureEngineOnline(port int, wake bool) (bool, bool) {
	if r, err := mcpLoopbackJSON(port, http.MethodGet, "/health", nil, 400*time.Millisecond); err == nil && r["ok"] == true {
		if wake { _, _ = mcpLoopbackJSON(port, http.MethodPost, "/api/settings", map[string]any{"petHidden": false}, time.Second) }
		return true, false
	}
	if strings.TrimSpace(os.Getenv("MEOW_MCP_NO_AUTOSTART")) == "1" { return false, false }
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" { return false, false }
	cmd := exec.Command(exe, "run")
	cmd.Env = append(os.Environ(), fmt.Sprintf("MEOW_PET_PORT=%d", port))
	configureBackgroundCmd(cmd)
	if cmd.Start() != nil { return false, false }
	_ = cmd.Process.Release()
	for dl := time.Now().Add(3500 * time.Millisecond); time.Now().Before(dl); {
		time.Sleep(120 * time.Millisecond)
		if r, err := mcpLoopbackJSON(port, http.MethodGet, "/health", nil, 350*time.Millisecond); err == nil && r["ok"] == true {
			if wake { _, _ = mcpLoopbackJSON(port, http.MethodPost, "/api/settings", map[string]any{"petHidden": false}, time.Second) }
			return true, true
		}
	}
	return false, false
}

func loadPacksOnlineOrDisk(port int) []PetPack {
	if res, err := mcpLoopbackJSON(port, http.MethodGet, "/api/packs", nil, 1500*time.Millisecond); err == nil {
		if b, err := json.Marshal(res["packs"]); err == nil {
			var packs []PetPack
			if json.Unmarshal(b, &packs) == nil && len(packs) > 0 { return packs }
		}
	}
	return NewPackStore().Packs()
}

func executeMCPTool(port int, name string, args map[string]any) (map[string]any, error) {
	sa := func(keys ...string) string {
		for _, k := range keys { if s, ok := args[k].(string); ok && strings.TrimSpace(s) != "" { return strings.TrimSpace(s) } }
		return ""
	}
	switch name {
	case "meow_pet_start":
		on, st := ensureEngineOnline(port, true)
		if !on { return nil, errors.New("桌面猫宠未启动且自动拉起失败，请手动启动 MeowPet") }
		return map[string]any{"ok": true, "online": true, "started": st, "port": port}, nil
	case "meow_pet_notify":
		ev := map[string]any{"source": firstNonEmpty(sa("source"), os.Getenv("MEOW_PET_CLIENT"), "mcp"), "event": "Notify", "text": firstNonEmpty(sa("text"), "喵～已完成当前步骤"), "status": sa("status"), "badge": sa("badge"), "expression": sa("expression"), "motion": sa("motion")}
		res, err := mcpLoopbackJSON(port, http.MethodPost, "/api/event", ev, 2*time.Second)
		if err != nil { return map[string]any{"ok": false, "delivered": false, "event": ev, "message": err.Error()}, nil }
		return map[string]any{"ok": true, "delivered": true, "event": ev, "detail": res}, nil
	case "meow_pet_state":
		st, err := mcpLoopbackJSON(port, http.MethodGet, "/api/state", nil, 2*time.Second)
		if err != nil { return map[string]any{"ok": true, "online": false, "port": port, "packs": NewPackStore().Packs()}, nil }
		h, _ := mcpLoopbackJSON(port, http.MethodGet, "/health", nil, time.Second)
		st["ok"], st["online"], st["health"] = true, true, h
		return st, nil
	case "meow_pet_list_cats":
		cats := []map[string]any{}
		for _, p := range loadPacksOnlineOrDisk(port) {
			for _, v := range p.Variants { cats = append(cats, map[string]any{"packId": p.ID, "packName": p.Name, "variantId": v.ID, "name": v.Name, "layout": v.Layout, "isTemplate": p.ID == "dahei" || p.IsTemplate}) }
		}
		return map[string]any{"ok": true, "count": len(cats), "cats": cats}, nil
	case "meow_pet_switch_cat":
		hidden, hasH := args["petHidden"].(bool)
		if !hasH || !hidden { ensureEngineOnline(port, false) }
		packID, varID, qName := sa("packId"), sa("variantId"), sa("name")
		if qName != "" && (packID == "" || varID == "") {
			packs, qLow := loadPacksOnlineOrDisk(port), strings.ToLower(qName)
			for _, fuzzy := range []bool{false, true} {
				for _, p := range packs {
					for _, v := range p.Variants {
						vn := strings.ToLower(strings.TrimSpace(v.Name))
						if (!fuzzy && (v.Name == qName || v.ID == qName || vn == qLow)) || (fuzzy && (strings.Contains(vn, qLow) || strings.Contains(qLow, vn))) { packID, varID = p.ID, v.ID; break }
					}
					if packID != "" { break }
				}
				if packID != "" { break }
			}
			if packID == "" || varID == "" { return nil, fmt.Errorf("未找到名为「%s」的猫咪", qName) }
		}
		patch := map[string]any{"petHidden": hidden}
		if packID != "" { patch["packId"] = packID }; if varID != "" { patch["variantId"] = varID }
		res, err := mcpLoopbackJSON(port, http.MethodPost, "/api/settings", patch, 2*time.Second)
		if err != nil { return nil, err }
		return map[string]any{"ok": true, "applied": patch, "settings": res["settings"]}, nil
	case "meow_pet_import_sheet":
		ensureEngineOnline(port, false)
		imgPath, catName := sa("imagePath", "filePath", "path"), sa("name", "catName")
		if imgPath == "" || catName == "" { return nil, errors.New("必须提供本地图片路径 imagePath 与猫咪昵称 name") }
		absPath, err := filepath.Abs(imgPath); if err != nil { return nil, err }
		ext := strings.ToLower(filepath.Ext(absPath))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" && ext != ".gif" { return nil, errors.New("仅支持 PNG、JPG、WebP 或 GIF 图片") }
		rawBytes, err := os.ReadFile(absPath); if err != nil { return nil, fmt.Errorf("读取本地图片失败: %w", err) }
		b64, layout := base64.StdEncoding.EncodeToString(rawBytes), firstNonEmpty(sa("layout"), "compact-4x3")
		packID, packName, colHex := firstNonEmpty(sa("packId"), "my-cats"), firstNonEmpty(sa("packName"), "我的猫咪"), firstNonEmpty(sa("color"), "#5E6AD2")
		if layout == "single-image" {
			imp, err := mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/import-cat", map[string]any{"name": catName, "packId": packID, "packName": packName, "color": colHex, "imageBase64": b64, "activate": true}, 20*time.Second)
			if err != nil { return nil, err }
			return map[string]any{"ok": true, "packId": imp["packId"], "variantId": imp["variantId"], "name": catName, "layout": "single-image", "imported": imp}, nil
		}
		if cut, ok := args["cutout"].(bool); !ok || cut {
			if cRes, cerr := mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/cutout", map[string]any{"imageBase64": b64}, 20*time.Second); cerr == nil {
				if cb, _ := cRes["pngBase64"].(string); cb != "" && cRes["fallbackClientCanvas"] != true { b64 = cb }
			}
		}
		cols, rows, asym := 4, 3, false
		if layout == "codex-v2-8x11" { cols, rows, asym = 8, 11, true } else { layout = "compact-4x3" }
		imp, err := mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/import", map[string]any{"packId": packID, "packName": packName, "name": catName, "variantName": catName, "color": colHex, "layout": layout, "frameWidth": StandardCellW, "frameHeight": StandardCellH, "cols": cols, "rows": rows, "asymmetric": asym, "pngBase64": b64, "activate": true}, 20*time.Second)
		if err != nil { return nil, err }
		return map[string]any{"ok": true, "packId": imp["packId"], "variantId": imp["variantId"], "name": catName, "layout": layout, "imported": imp}, nil
	case "meow_pet_open_workshop":
		on, st := ensureEngineOnline(port, false)
		suffix := ""
		if tab := sa("tab"); tab == "gallery" || tab == "create" || tab == "workbench" || tab == "settings" { suffix = "#" + tab }
		u, opened := fmt.Sprintf("http://127.0.0.1:%d/workshop%s", port, suffix), false
		if openB, ok := args["openBrowser"].(bool); (!ok || openB) && os.Getenv("MEOW_PET_NO_OPEN") != "1" { opened = openURLInBrowser(u) }
		return map[string]any{"ok": true, "online": on, "started": st, "url": u, "opened": opened}, nil
	default: return nil, fmt.Errorf("未知工具名称: %s", name)
	}
}

func handleMCPPayload(port int, raw []byte) ([]byte, bool) {
	var req rpcRequest
	if json.Unmarshal(raw, &req) != nil || len(bytes.TrimSpace(req.ID)) == 0 || string(bytes.TrimSpace(req.ID)) == "null" { return nil, false }
	var idVal any
	_ = json.Unmarshal(req.ID, &idVal)
	reply := func(res, errObj any) ([]byte, bool) {
		m := map[string]any{"jsonrpc": "2.0", "id": idVal}; if errObj != nil { m["error"] = errObj } else { m["result"] = res }; b, _ := json.Marshal(m); return b, true
	}
	switch req.Method {
	case "initialize":
		var p struct{ ProtocolVersion string `json:"protocolVersion"` }; _ = json.Unmarshal(req.Params, &p)
		return reply(map[string]any{"protocolVersion": firstNonEmpty(p.ProtocolVersion, "2024-11-05"), "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "meow-pet", "version": AppVersion}}, nil)
	case "ping": return reply(map[string]any{}, nil)
	case "tools/list": return reply(map[string]any{"tools": mcpToolDefs()}, nil)
	case "tools/call":
		var p struct { Name string `json:"name"`; Arguments map[string]any `json:"arguments"` }; _ = json.Unmarshal(req.Params, &p)
		if p.Arguments == nil { p.Arguments = map[string]any{} }
		data, err := executeMCPTool(port, p.Name, p.Arguments)
		if err != nil { return reply(map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}, nil) }
		txt, _ := json.MarshalIndent(data, "", "  ")
		return reply(map[string]any{"content": []map[string]any{{"type": "text", "text": string(txt)}}, "structuredContent": data}, nil)
	default: return reply(nil, map[string]any{"code": -32601, "message": "不支持的方法: " + req.Method})
	}
}

func ServeMCPStream(in io.Reader, out io.Writer, port int) error {
	br, forceCL := bufio.NewReader(in), strings.EqualFold(strings.TrimSpace(os.Getenv("MEOW_MCP_FRAMING")), "content-length")
	for {
		line, err := br.ReadString('\n')
		tr := strings.TrimSpace(line)
		if tr == "" { if err != nil { return nil }; continue }
		var payload []byte
		useCL := forceCL
		if strings.HasPrefix(strings.ToLower(tr), "content-length:") {
			useCL = true
			n, nerr := strconv.Atoi(strings.TrimSpace(tr[15:]))
			if nerr != nil || n < 0 || n > 32*1024*1024 { if err != nil { return nil }; continue }
			for { hl, herr := br.ReadString('\n'); if strings.TrimRight(hl, "\r\n") == "" { break }; if herr != nil { return nil } }
			payload = make([]byte, n)
			if _, rerr := io.ReadFull(br, payload); rerr != nil { return nil }
		} else if strings.HasPrefix(tr, "{") { payload = []byte(tr) }
		if len(payload) > 0 {
			if resp, ok := handleMCPPayload(port, payload); ok {
				if useCL { _, _ = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(resp), resp) } else { _, _ = fmt.Fprintf(out, "%s\n", resp) }
			}
		}
		if err != nil { return nil }
	}
}

func RunMCPServer(in io.Reader, out io.Writer, port int) int {
	_ = ServeMCPStream(in, out, port)
	time.AfterFunc(300*time.Millisecond, func() { os.Exit(0) })
	return 0
}

func numFromMap(m map[string]any, keys ...string) (float64, bool) {
	if m == nil { return 0, false }
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			if v > 0 { return v, true }
		case int:
			if v > 0 { return float64(v), true }
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f > 0 { return f, true }
		}
	}
	return 0, false
}

func parseTranscriptTailUsage(transcriptPath string, deadline time.Time) map[string]any {
	p := strings.TrimSpace(transcriptPath)
	if p == "" || !time.Now().Before(deadline) { return nil }
	f, err := os.Open(p)
	if err != nil { return nil }
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() || fi.Size() <= 0 { return nil }
	const maxTail = 4096
	off := fi.Size() - maxTail
	if off < 0 { off = 0 }
	buf := make([]byte, fi.Size()-off)
	n, _ := f.ReadAt(buf, off)
	if n <= 0 { return nil }
	lines := strings.Split(strings.TrimSpace(string(buf[:n])), "\n")
	for i := len(lines) - 1; i >= 0 && time.Now().Before(deadline); i-- {
		ln := strings.TrimSpace(lines[i])
		if len(ln) < 2 || ln[0] != '{' { continue }
		var obj map[string]any
		if json.Unmarshal([]byte(ln), &obj) != nil { continue }
		out := map[string]any{}
		if pl, ok := obj["payload"].(map[string]any); ok {
			if info, ok := pl["info"].(map[string]any); ok {
				if cw, ok := numFromMap(info, "model_context_window", "context_limit", "max_context_tokens"); ok {
					out["contextLimit"] = int(cw)
				}
				uMap, _ := info["last_token_usage"].(map[string]any)
				if uMap == nil { uMap, _ = info["total_token_usage"].(map[string]any) }
				if uMap != nil {
					if inTok, ok := numFromMap(uMap, "input_tokens"); ok { out["inputTokens"] = int(inTok) }
					if outTok, ok := numFromMap(uMap, "output_tokens"); ok { out["outputTokens"] = int(outTok) }
					if cTok, ok := numFromMap(uMap, "cached_input_tokens", "cache_read_input_tokens"); ok { out["cacheReadTokens"] = int(cTok) }
					if tot, ok := numFromMap(uMap, "total_tokens"); ok { out["contextUsed"] = int(tot) }
				}
			}
		}
		uMap, _ := obj["usage"].(map[string]any)
		if uMap == nil {
			if msg, ok := obj["message"].(map[string]any); ok { uMap, _ = msg["usage"].(map[string]any) }
		}
		if uMap != nil {
			if inTok, ok := numFromMap(uMap, "input_tokens", "inputTokens", "prompt_tokens"); ok { out["inputTokens"] = int(inTok) }
			if outTok, ok := numFromMap(uMap, "output_tokens", "outputTokens", "completion_tokens"); ok { out["outputTokens"] = int(outTok) }
			if cTok, ok := numFromMap(uMap, "cache_read_input_tokens", "cache_read_tokens", "cacheReadTokens"); ok { out["cacheReadTokens"] = int(cTok) }
			if cu, ok := numFromMap(uMap, "context_used", "contextUsed", "total_tokens"); ok { out["contextUsed"] = int(cu) }
			if cl, ok := numFromMap(uMap, "context_limit", "contextLimit", "max_context_tokens"); ok { out["contextLimit"] = int(cl) }
			if spd, ok := numFromMap(uMap, "overallTokPerSec", "tok_per_sec", "tokens_per_second"); ok { out["overallTokPerSec"] = spd }
			if _, hasCU := out["contextUsed"]; !hasCU {
				inV, _ := out["inputTokens"].(int)
				outV, _ := out["outputTokens"].(int)
				if inV+outV > 0 { out["contextUsed"] = inV + outV }
			}
		}
		if len(out) > 0 { return out }
	}
	return nil
}

func extractHookTelemetryPatch(inMap map[string]any, source string, deadline time.Time) map[string]any {
	if inMap == nil { return nil }
	out := map[string]any{}
	if tel, ok := inMap["telemetry"].(map[string]any); ok {
		for k, v := range tel { out[k] = v }
	}
	sources := []map[string]any{inMap}
	if u, ok := inMap["usage"].(map[string]any); ok { sources = append([]map[string]any{u}, sources...) }
	if u, ok := inMap["token_usage"].(map[string]any); ok { sources = append([]map[string]any{u}, sources...) }

	pickInt := func(dst string, keys ...string) {
		if _, exists := out[dst]; exists { return }
		for _, m := range sources {
			if v, ok := numFromMap(m, keys...); ok { out[dst] = int(v); return }
		}
	}
	pickFloat := func(dst string, keys ...string) {
		if _, exists := out[dst]; exists { return }
		for _, m := range sources {
			if v, ok := numFromMap(m, keys...); ok { out[dst] = v; return }
		}
	}
	pickInt("inputTokens", "input_tokens", "inputTokens", "prompt_tokens")
	pickInt("outputTokens", "output_tokens", "outputTokens", "completion_tokens")
	pickInt("cacheReadTokens", "cache_read_input_tokens", "cache_read_tokens", "cacheReadTokens", "cached_input_tokens")
	pickInt("contextUsed", "context_used", "contextUsed", "total_tokens")
	pickInt("contextLimit", "context_limit", "contextLimit", "max_context_tokens", "model_context_window")
	pickFloat("overallTokPerSec", "overallTokPerSec", "tok_per_sec", "tokens_per_second")
	pickFloat("streamTokPerSec", "streamTokPerSec", "stream_tok_per_sec")

	for _, tk := range []string{"transcript_path", "transcriptPath", "rollout_path"} {
		if tp, ok := inMap[tk].(string); ok && strings.TrimSpace(tp) != "" {
			if tailUsage := parseTranscriptTailUsage(tp, deadline); len(tailUsage) > 0 {
				for k, v := range tailUsage {
					if _, exists := out[k]; !exists { out[k] = v }
				}
			}
			break
		}
	}
	if len(out) == 0 { return nil }
	if _, hasSrc := out["sourceLabel"]; !hasSrc && strings.TrimSpace(source) != "" {
		out["sourceLabel"] = strings.TrimSpace(source)
	}
	return out
}

func RunHookCLI(args []string, stdin io.Reader, port int) int {
	parseDeadline := time.Now().Add(29 * time.Millisecond)
	evArg, source := "", firstNonEmpty(os.Getenv("MEOW_PET_CLIENT"), "hook")
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--source" && i+1 < len(args): i++; source = args[i]
		case strings.HasPrefix(a, "--source="): source = a[9:]
		case a == "--event" && i+1 < len(args): i++; evArg = args[i]
		case strings.HasPrefix(a, "--event="): evArg = a[8:]
		case !strings.HasPrefix(a, "-") && evArg == "": evArg = a
		}
	}
	var inMap map[string]any
	readPipe := stdin != nil
	if f, ok := stdin.(*os.File); ok { if fi, err := f.Stat(); err != nil || (fi.Mode()&os.ModeCharDevice) != 0 { readPipe = false } }
	if readPipe {
		ch := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(io.LimitReader(stdin, 256*1024)); ch <- b }()
		select {
		case raw := <-ch:
			_ = json.Unmarshal(bytes.TrimSpace(raw), &inMap)
		case <-time.After(22 * time.Millisecond):
		}
	}
	sf := func(keys ...string) string {
		for _, k := range keys { if s, ok := inMap[k].(string); ok && strings.TrimSpace(s) != "" { return strings.TrimSpace(s) } }; return ""
	}
	evName, status := firstNonEmpty(evArg, sf("hook_event_name", "event"), "Notify"), sf("status")
	if status == "" {
		if low := strings.ToLower(evName); low == "stop" || low == "postinvocation" || low == "subagentstop" || low == "subagentend" { status = "IDLE" } else { status = "WORKING" }
	}
	effSource := firstNonEmpty(sf("source"), source)
	payload := map[string]any{"source": effSource, "event": evName, "status": status, "badge": sf("badge"), "text": sf("text"), "toolName": sf("tool_name", "toolName")}
	if sub, ok := inMap["subagent"]; ok { payload["subagent"] = sub }
	if tel := extractHookTelemetryPatch(inMap, effSource, parseDeadline); len(tel) > 0 {
		payload["telemetry"] = tel
	}
	_, _ = mcpLoopbackJSON(port, http.MethodPost, "/api/event", payload, 600*time.Millisecond)
	return 0
}
