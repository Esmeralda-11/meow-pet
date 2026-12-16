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

const (
	hookHeadLimitBytes = 32 * 1024
	hookHeadWaitMax    = 35 * time.Millisecond
	hookDrainWaitMax   = 40 * time.Millisecond
)

type rpcRequest struct {
	JSONRPC, Method string
	ID, Params      json.RawMessage
}

func mcpToolDefs() []map[string]any {
	sp := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	bp := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	ep := func(vals []string, desc string) map[string]any {
		m := map[string]any{"type": "string", "enum": vals}
		if desc != "" {
			m["description"] = desc
		}
		return m
	}
	sc := func(p map[string]any, req ...string) map[string]any {
		if len(req) > 0 {
			return map[string]any{"type": "object", "properties": p, "required": req}
		}
		return map[string]any{"type": "object", "properties": p}
	}
	td := func(name, desc string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}
	return []map[string]any{
		td("meow_pet_start", "启动或唤醒桌面猫宠（未运行则自动拉起，已隐藏则现身）", sc(map[string]any{})),
		td("meow_pet_notify", "向桌面猫宠发送状态气泡、徽章或强提醒通知", sc(map[string]any{
			"text": sp("气泡短句"), "status": sp("状态"),
			"alertLevel": sp("提醒级别 normal|amber|terracotta"), "badge": sp("徽章"), "source": sp("来源"),
		})),
		td("meow_pet_state", "读取桌面猫宠在线状态、当前猫咪与设置", sc(map[string]any{})),
		td("meow_pet_list_cats", "列出全部可用猫咪（含模板大黑、私有猫包、在桌与主猫状态）", sc(map[string]any{})),
		td("meow_pet_switch_cat", "按标识或中文昵称编排桌面猫咪（增量追加/设主猫/替换清场/下桌），或控制显示/隐藏", sc(map[string]any{
			"packId": sp("猫包标识"), "variantId": sp("角色标识"), "name": sp("中文昵称"),
			"mode":      ep([]string{"add", "replace", "remove", "primary"}, "编排模式（默认增量上桌并设主猫）"),
			"petHidden": bp("是否隐藏"),
		})),
		td("meow_pet_import_sheet", "导入本地猫咪图片到工坊并热加载上桌", sc(map[string]any{
			"imagePath": sp("本地图片路径"), "name": sp("猫咪昵称"), "packId": sp("分组标识"),
			"packName": sp("分组名"), "color": sp("主题色"),
			"layout": ep([]string{"codex-v2-8x11", "single-image"}, ""), "cutout": bp("自动抠底"),
		}, "imagePath", "name")),
		td("meow_pet_open_workshop", "打开猫咪工坊网页", sc(map[string]any{
			"tab": ep([]string{"gallery", "create", "settings"}, ""), "openBrowser": bp("是否打开浏览器"),
		})),
	}
}

func mcpLoopbackJSON(port int, method, p string, body any, timeout time.Duration) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, p), rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 400 || (out != nil && out["ok"] == false) {
		msg, _ := out["error"].(string)
		return out, errors.New(firstNonEmpty(msg, fmt.Sprintf("本地服务返回错误 (%d)", resp.StatusCode)))
	}
	if out != nil {
		return out, nil
	}
	return map[string]any{"ok": true}, nil
}

func ensureEngineOnline(port int, wake bool) (bool, bool) {
	check := func(to time.Duration) bool {
		if r, err := mcpLoopbackJSON(port, http.MethodGet, "/health", nil, to); err == nil && r["ok"] == true {
			if wake {
				_, _ = mcpLoopbackJSON(port, http.MethodPost, "/api/settings", map[string]any{"petHidden": false}, time.Second)
			}
			return true
		}
		return false
	}
	if check(400 * time.Millisecond) {
		return true, false
	}
	exe, err := os.Executable()
	if trimStr(os.Getenv("MEOW_MCP_NO_AUTOSTART")) == "1" || err != nil || trimStr(exe) == "" {
		return false, false
	}
	cmd := exec.Command(exe, "run")
	cmd.Env = append(os.Environ(), fmt.Sprintf("MEOW_PET_PORT=%d", port))
	configureBackgroundCmd(cmd)
	if cmd.Start() != nil {
		return false, false
	}
	_ = cmd.Process.Release()
	for dl := time.Now().Add(3500 * time.Millisecond); time.Now().Before(dl); time.Sleep(120 * time.Millisecond) {
		if check(350 * time.Millisecond) {
			return true, true
		}
	}
	return false, false
}

func loadStatePacksAndSettings(port int) ([]PetPack, PetSettings) {
	if res, err := mcpLoopbackJSON(port, http.MethodGet, "/api/state", nil, 1500*time.Millisecond); err == nil {
		var packs []PetPack
		var st PetSettings
		bp, _ := json.Marshal(res["packs"])
		bs, _ := json.Marshal(res["settings"])
		if json.Unmarshal(bp, &packs) == nil && json.Unmarshal(bs, &st) == nil && len(packs) > 0 {
			st.Sanitize()
			return packs, st
		}
	}
	ps := NewPackStore()
	packs := ps.Packs()
	if res, err := mcpLoopbackJSON(port, http.MethodGet, "/api/packs", nil, 1500*time.Millisecond); err == nil {
		var online []PetPack
		if b, _ := json.Marshal(res["packs"]); json.Unmarshal(b, &online) == nil && len(online) > 0 {
			packs = online
		}
	}
	return packs, ps.LoadSettings()
}

func resolvePackAndVariant(packs []PetPack, packID, varID, qName string) (string, string, error) {
	if qName != "" && (packID == "" || varID == "") {
		qLow := strings.ToLower(qName)
		for _, fuzzy := range []bool{false, true} {
			for _, p := range packs {
				for _, v := range p.Variants {
					vn := strings.ToLower(trimStr(v.Name))
					if (!fuzzy && (v.Name == qName || v.ID == qName || vn == qLow)) ||
						(fuzzy && (strings.Contains(vn, qLow) || strings.Contains(qLow, vn))) {
						packID, varID = p.ID, v.ID
						break
					}
				}
				if packID != "" && varID != "" {
					break
				}
			}
			if packID != "" && varID != "" {
				break
			}
		}
		if packID == "" || varID == "" {
			return "", "", fmt.Errorf("未找到名为「%s」的猫咪", qName)
		}
	}
	if packID != "" && varID == "" {
		for _, p := range packs {
			if p.ID == packID && len(p.Variants) > 0 {
				varID = firstNonEmpty(p.DefaultVariant, p.Variants[0].ID)
				break
			}
		}
	} else if packID == "" && varID != "" {
		for _, p := range packs {
			if containsVariant(p.Variants, varID) {
				packID = p.ID
				break
			}
		}
	}
	return packID, varID, nil
}

func buildSwitchActiveCats(cur []ActiveCatPlacement, packID, varID, mode string) ([]ActiveCatPlacement, error) {
	targetKey := CatKey(packID, varID)
	switch mode {
	case "", "primary":
		return upsertPrimaryCatPlacement(cur, packID, varID), nil
	case "add":
		for _, ac := range cur {
			if CatKey(ac.PackID, ac.VariantID) == targetKey {
				return cur, nil
			}
		}
		return append(append([]ActiveCatPlacement(nil), cur...), ActiveCatPlacement{
			PackID: packID, VariantID: varID, Primary: len(cur) == 0, AnchorX: 0.90, AnchorY: 1.0,
		}), nil
	case "replace":
		entry := ActiveCatPlacement{PackID: packID, VariantID: varID, Primary: true, AnchorX: 0.90, AnchorY: 1.0}
		for _, ac := range cur {
			if CatKey(ac.PackID, ac.VariantID) == targetKey {
				entry.DisplayID, entry.AnchorX, entry.AnchorY = ac.DisplayID, ac.AnchorX, ac.AnchorY
				break
			}
		}
		return []ActiveCatPlacement{entry}, nil
	case "remove":
		var kept []ActiveCatPlacement
		rmPrim := false
		for _, ac := range cur {
			if CatKey(ac.PackID, ac.VariantID) == targetKey {
				rmPrim = rmPrim || ac.Primary
			} else {
				kept = append(kept, ac)
			}
		}
		if len(kept) == 0 {
			return nil, errors.New("桌面至少需保留 1 只在场猫咪，不能移除最后一只")
		}
		if rmPrim {
			kept[0].Primary = true
		}
		return kept, nil
	default:
		return nil, fmt.Errorf("不支持的多猫编排模式: %s", mode)
	}
}

func executeMCPTool(port int, name string, args map[string]any) (map[string]any, error) {
	sa := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := args[k].(string); ok && trimStr(s) != "" {
				return trimStr(s)
			}
		}
		return ""
	}
	switch name {
	case "meow_pet_start":
		if on, st := ensureEngineOnline(port, true); on {
			return map[string]any{"ok": true, "online": true, "started": st, "port": port}, nil
		}
		return nil, errors.New("桌面猫宠未启动且自动拉起失败，请手动启动 MeowPet")

	case "meow_pet_notify":
		st := sa("status")
		defTxt := "喵～已完成当前步骤"
		if strings.EqualFold(st, "ATTENTION") || strings.EqualFold(st, "WAITING_USER") || strings.EqualFold(st, "APPROVAL_REQUIRED") {
			defTxt = "等待你在终端或编辑器中确认操作"
		}
		pid, bundleID, termProg := extractHostProvenance(os.Getenv, os.Getppid())
		ev := map[string]any{
			"source": firstNonEmpty(sa("source"), os.Getenv("MEOW_PET_CLIENT"), "mcp"), "event": "Notify",
			"text": firstNonEmpty(sa("text"), defTxt), "status": st,
			"alertLevel": sa("alertLevel"), "badge": sa("badge"),
			"hostPid": pid, "hostBundleId": bundleID, "termProgram": termProg,
		}
		res, err := mcpLoopbackJSON(port, http.MethodPost, "/api/event", ev, 2*time.Second)
		if err != nil {
			return map[string]any{"ok": false, "delivered": false, "event": ev, "message": err.Error()}, nil
		}
		return map[string]any{"ok": true, "delivered": true, "event": ev, "detail": res}, nil

	case "meow_pet_state":
		st, err := mcpLoopbackJSON(port, http.MethodGet, "/api/state", nil, 2*time.Second)
		if err != nil {
			return map[string]any{"ok": true, "online": false, "port": port, "packs": NewPackStore().Packs()}, nil
		}
		h, _ := mcpLoopbackJSON(port, http.MethodGet, "/health", nil, time.Second)
		st["ok"], st["online"], st["health"] = true, true, h
		return st, nil

	case "meow_pet_list_cats":
		packs, st := loadStatePacksAndSettings(port)
		prim := st.PrimaryCat()
		primaryKey := CatKey(prim.PackID, prim.VariantID)
		onDesk := make(map[string]bool, len(st.ActiveCats))
		for _, ac := range st.ActiveCats {
			k := CatKey(ac.PackID, ac.VariantID)
			onDesk[k] = true
			if ac.Primary {
				primaryKey = k
			}
		}
		cats := []map[string]any{}
		for _, p := range packs {
			for _, v := range p.Variants {
				k := CatKey(p.ID, v.ID)
				cats = append(cats, map[string]any{
					"packId": p.ID, "packName": p.Name, "variantId": v.ID, "name": v.Name,
					"layout": v.Layout, "isTemplate": p.ID == "dahei" || p.IsTemplate,
					"onDesk": onDesk[k], "isPrimary": onDesk[k] && k == primaryKey,
				})
			}
		}
		return map[string]any{"ok": true, "count": len(cats), "cats": cats}, nil

	case "meow_pet_switch_cat":
		hidden, hasH := args["petHidden"].(bool)
		if !hasH || !hidden {
			ensureEngineOnline(port, false)
		}
		mode := strings.ToLower(sa("mode"))
		packs, curSt := loadStatePacksAndSettings(port)
		packID, varID, rerr := resolvePackAndVariant(packs, sa("packId"), sa("variantId"), sa("name"))
		if rerr != nil {
			return nil, rerr
		}
		if packID == "" && varID == "" {
			if mode != "" {
				return nil, errors.New("指定编排模式 mode 时必须提供目标猫咪（packId/variantId 或 name）")
			}
			patch := map[string]any{}
			if hasH {
				patch["petHidden"] = hidden
			}
			res, err := mcpLoopbackJSON(port, http.MethodPost, "/api/settings", patch, 2*time.Second)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "applied": patch, "settings": res["settings"]}, nil
		}
		prim := curSt.PrimaryCat()
		nextCats, merr := buildSwitchActiveCats(sanitizeActiveCatPlacements(curSt.ActiveCats, prim.PackID, prim.VariantID), packID, varID, mode)
		if merr != nil {
			return nil, merr
		}
		reqBody, applied := map[string]any{"activeCats": nextCats}, map[string]any{"packId": packID, "variantId": varID}
		if mode != "" {
			applied["mode"] = mode
		}
		if hasH {
			reqBody["petHidden"], applied["petHidden"] = hidden, hidden
		} else {
			reqBody["preserveHidden"] = true
		}
		res, err := mcpLoopbackJSON(port, http.MethodPost, "/api/settings", reqBody, 2*time.Second)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "applied": applied, "settings": res["settings"]}, nil

	case "meow_pet_import_sheet":
		ensureEngineOnline(port, false)
		imgPath, catName := sa("imagePath"), sa("name")
		if imgPath == "" || catName == "" {
			return nil, errors.New("必须提供本地图片路径 imagePath 与猫咪昵称 name")
		}
		absPath, err := filepath.Abs(imgPath)
		if err != nil {
			return nil, err
		}
		if ext := strings.ToLower(filepath.Ext(absPath)); ext == "" || !strings.Contains("|.png|.jpg|.jpeg|.jfif|.webp|.gif|", "|"+ext+"|") {
			return nil, errors.New("仅支持 PNG、JPG/JFIF、WebP 或 GIF 图片")
		}
		rawBytes, err := os.ReadFile(absPath)
		if err != nil {
			return nil, fmt.Errorf("读取本地图片失败: %w", err)
		}
		b64, layout := base64.StdEncoding.EncodeToString(rawBytes), firstNonEmpty(sa("layout"), "codex-v2-8x11")
		baseReq := map[string]any{
			"name": catName, "packId": firstNonEmpty(sa("packId"), "my-cats"),
			"packName": firstNonEmpty(sa("packName"), "我的猫咪"),
			"color":    firstNonEmpty(sa("color"), "#5A6B5C"), "activate": true,
		}
		var imp map[string]any
		if layout == "single-image" {
			baseReq["imageBase64"] = b64
			imp, err = mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/import-cat", baseReq, 20*time.Second)
		} else {
			if cut, ok := args["cutout"].(bool); !ok || cut {
				if cRes, cerr := mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/cutout", map[string]any{"imageBase64": b64}, 20*time.Second); cerr == nil {
					if durl, _ := cRes["dataUrl"].(string); trimStr(durl) != "" {
						if _, after, ok := strings.Cut(trimStr(durl), ";base64,"); ok && after != "" {
							b64 = after
						}
					}
				}
			}
			baseReq["variantName"], baseReq["layout"], baseReq["pngBase64"] = catName, "codex-v2-8x11", b64
			baseReq["frameWidth"], baseReq["frameHeight"] = StandardCellW, StandardCellH
			baseReq["cols"], baseReq["rows"], baseReq["asymmetric"] = 8, 11, true
			imp, err = mcpLoopbackJSON(port, http.MethodPost, "/api/workshop/import", baseReq, 20*time.Second)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "packId": imp["packId"], "variantId": imp["variantId"], "name": catName, "layout": layout, "imported": imp}, nil

	case "meow_pet_open_workshop":
		on, st := ensureEngineOnline(port, false)
		suf := ""
		if tab := sa("tab"); tab == "gallery" || tab == "create" || tab == "settings" {
			suf = "#" + tab
		}
		u := fmt.Sprintf("http://127.0.0.1:%d/workshop%s", port, suf)
		openB, ok := args["openBrowser"].(bool)
		return map[string]any{"ok": true, "online": on, "started": st, "url": u, "opened": (!ok || openB) && os.Getenv("MEOW_PET_NO_OPEN") != "1" && openURLInBrowser(u)}, nil
	}
	return nil, fmt.Errorf("未知工具名称: %s", name)
}

func handleMCPPayload(port int, raw []byte) ([]byte, bool) {
	var req rpcRequest
	if json.Unmarshal(raw, &req) != nil || len(bytes.TrimSpace(req.ID)) == 0 || string(bytes.TrimSpace(req.ID)) == "null" {
		return nil, false
	}
	var idVal any
	_ = json.Unmarshal(req.ID, &idVal)
	reply := func(res, errObj any) ([]byte, bool) {
		m := map[string]any{"jsonrpc": "2.0", "id": idVal}
		if errObj != nil {
			m["error"] = errObj
		} else {
			m["result"] = res
		}
		b, _ := json.Marshal(m)
		return b, true
	}
	switch req.Method {
	case "initialize":
		var p map[string]string
		_ = json.Unmarshal(req.Params, &p)
		return reply(map[string]any{
			"protocolVersion": firstNonEmpty(p["protocolVersion"], "2024-11-05"),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "meow-pet", "version": AppVersion},
		}, nil)
	case "ping":
		return reply(map[string]any{}, nil)
	case "tools/list":
		return reply(map[string]any{"tools": mcpToolDefs()}, nil)
	case "tools/call":
		var p struct {
			Name      string
			Arguments map[string]any
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		data, err := executeMCPTool(port, p.Name, p.Arguments)
		if err != nil {
			return reply(map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}, nil)
		}
		txt, _ := json.MarshalIndent(data, "", "  ")
		return reply(map[string]any{"content": []map[string]any{{"type": "text", "text": string(txt)}}, "structuredContent": data}, nil)
	}
	return reply(nil, map[string]any{"code": -32601, "message": "不支持的方法: " + req.Method})
}

func ServeMCPStream(in io.Reader, out io.Writer, port int) error {
	br := bufio.NewReader(in)
	forceCL := strings.EqualFold(trimStr(os.Getenv("MEOW_MCP_FRAMING")), "content-length")
	for {
		line, err := br.ReadString('\n')
		tr, useCL := trimStr(line), forceCL
		var payload []byte
		if strings.HasPrefix(strings.ToLower(tr), "content-length:") {
			useCL = true
			if n, nerr := strconv.Atoi(trimStr(tr[15:])); nerr == nil && n >= 0 && n <= 32*1024*1024 {
				for {
					if hl, herr := br.ReadString('\n'); strings.TrimRight(hl, "\r\n") == "" {
						break
					} else if herr != nil {
						return nil
					}
				}
				payload = make([]byte, n)
				if _, rerr := io.ReadFull(br, payload); rerr != nil {
					return nil
				}
			}
		} else if strings.HasPrefix(tr, "{") {
			payload = []byte(tr)
		}
		if resp, ok := handleMCPPayload(port, payload); len(payload) > 0 && ok {
			if useCL {
				_, _ = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(resp), resp)
			} else {
				_, _ = fmt.Fprintf(out, "%s\n", resp)
			}
		}
		if err != nil {
			return nil
		}
	}
}

func RunMCPServer(in io.Reader, out io.Writer, port int) int {
	_ = ServeMCPStream(in, out, port)
	time.AfterFunc(300*time.Millisecond, func() { os.Exit(0) })
	return 0
}

func extractHostProvenance(getenv func(string) string, ppid int) (int, string, string) {
	pid, bundleID, termProg := ppid, trimStr(getenv("__CFBundleIdentifier")), trimStr(getenv("TERM_PROGRAM"))
	if vp := trimStr(getenv("VSCODE_PID")); vp != "" {
		if n, err := strconv.Atoi(vp); err == nil && n > 0 && pid <= 1 {
			pid = n
		}
		termProg = firstNonEmpty(termProg, "vscode")
	}
	if trimStr(getenv("CURSOR_TRACE_ID")) != "" && (termProg == "" || termProg == "vscode") {
		termProg = "cursor"
	}
	if trimStr(getenv("WT_SESSION")) != "" && termProg == "" {
		termProg = "WindowsTerminal"
	}
	return pid, bundleID, termProg
}

func scanHookJSONHead(head []byte) map[string]string {
	out, dec := map[string]string{}, json.NewDecoder(bytes.NewReader(head))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return out
	}
	type frame struct {
		isObj, expectKey, inInput bool
		key                       string
	}
	for stack := []frame{{isObj: true, expectKey: true}}; len(stack) > 0; {
		t, terr := dec.Token()
		if terr != nil {
			break
		}
		top := &stack[len(stack)-1]
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				k := top.key
				top.expectKey, top.key = top.isObj, ""
				inIn := len(stack) == 1 && strings.Contains("|tool_input|toolInput|input|parameters|approval|", "|"+k+"|")
				stack = append(stack, frame{isObj: d == '{', expectKey: d == '{', inInput: inIn})
			} else {
				stack = stack[:len(stack)-1]
			}
		} else if top.isObj && top.expectKey {
			top.key, _ = t.(string)
			top.expectKey = false
		} else {
			k := top.key
			top.expectKey, top.key = top.isObj, ""
			if vs, ok := t.(string); ok && trimStr(vs) != "" {
				if len(stack) == 1 {
					out[k] = trimStr(vs)
				} else if len(stack) == 2 && top.inInput && out["command"] == "" &&
					strings.Contains("|command|cmd|commandLine|CommandLine|", "|"+k+"|") {
					out["command"] = trimStr(vs)
				}
			}
		}
	}
	return out
}

func readHookStdinHeadAndDrain(stdin io.Reader) map[string]string {
	if stdin == nil {
		return nil
	}
	if f, ok := stdin.(*os.File); ok {
		if fi, err := f.Stat(); err != nil || (fi.Mode()&os.ModeCharDevice) != 0 {
			return nil
		}
	}
	ch, drained := make(chan []byte, 1), make(chan struct{})
	go func() {
		buf := make([]byte, hookHeadLimitBytes)
		n, err := io.ReadFull(stdin, buf)
		ch <- buf[:n]
		if err != io.EOF && err != io.ErrUnexpectedEOF {
			_, _ = io.Copy(io.Discard, stdin)
		}
		close(drained)
	}()
	select {
	case head := <-ch:
		out := scanHookJSONHead(head)
		select {
		case <-drained:
		case <-time.After(hookDrainWaitMax):
		}
		return out
	case <-time.After(hookHeadWaitMax):
		return nil
	}
}

func RunHookCLI(args []string, stdin io.Reader, port int) int {
	start := time.Now()
	evArg, source := "", firstNonEmpty(os.Getenv("MEOW_PET_CLIENT"), "hook")
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "--source" || a == "--event") && i+1 < len(args) {
			i++
			if a == "--source" {
				source = args[i]
			} else {
				evArg = args[i]
			}
		} else if v, ok := strings.CutPrefix(a, "--source="); ok {
			source = v
		} else if v, ok := strings.CutPrefix(a, "--event="); ok {
			evArg = v
		} else if !strings.HasPrefix(a, "-") && evArg == "" {
			evArg = a
		}
	}
	fields := readHookStdinHeadAndDrain(stdin)
	sf := func(keys ...string) string {
		for _, k := range keys {
			if s := trimStr(fields[k]); s != "" {
				return s
			}
		}
		return ""
	}
	pid, bundleID, termProg := extractHostProvenance(os.Getenv, os.Getppid())
	payload := map[string]any{
		"source": firstNonEmpty(sf("source"), source), "sessionId": sf("session_id", "sessionId"),
		"event": firstNonEmpty(evArg, sf("hook_event_name", "event"), "Notify"), "status": sf("status"),
		"alertLevel": sf("alert_level", "alertLevel"), "notificationType": sf("notification_type", "notificationType"),
		"badge": sf("badge"), "text": firstNonEmpty(sf("text"), sf("message")), "toolName": sf("tool_name", "toolName"),
		"hostPid": pid, "hostBundleId": bundleID, "termProgram": termProg,
	}
	if cmd := sf("command"); cmd != "" {
		payload["toolArgs"] = map[string]string{"command": cmd}
	}
	_, _ = mcpLoopbackJSON(port, http.MethodPost, "/api/event", payload, max(25*time.Millisecond, 75*time.Millisecond-time.Since(start)))
	return 0
}
