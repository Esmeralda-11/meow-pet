package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

func mcpToolDefs() []jsonMap {
	sp := func(d string) jsonMap { return jsonMap{"type": "string", "description": d} }
	bp := func(d string) jsonMap { return jsonMap{"type": "boolean", "description": d} }
	ep := func(vals []string, desc string) jsonMap {
		m := jsonMap{"type": "string", "enum": vals}
		if desc != "" {
			m["description"] = desc
		}
		return m
	}
	sc := func(p jsonMap, req ...string) jsonMap {
		if len(req) > 0 {
			return jsonMap{"type": "object", "properties": p, "required": req}
		}
		return jsonMap{"type": "object", "properties": p}
	}
	td := func(name, desc string, schema jsonMap) jsonMap {
		return jsonMap{"name": name, "description": desc, "inputSchema": schema}
	}
	return []jsonMap{
		td("meow_pet_start", "启动或唤醒桌面猫宠（未运行则自动拉起，已隐藏则现身）", sc(jsonMap{})),
		td("meow_pet_notify", "向桌面猫宠发送状态气泡、徽章或强提醒通知", sc(jsonMap{
			"text": sp("气泡短句"), "status": sp("状态"),
			"alertLevel": sp("提醒级别 normal|amber|terracotta"), "badge": sp("徽章"), "source": sp("来源"),
		})),
		td("meow_pet_state", "读取桌面猫宠在线状态、当前猫咪与设置", sc(jsonMap{})),
		td("meow_pet_list_cats", "列出全部可用猫咪（含模板大黑、私有猫包、在桌与主猫状态）", sc(jsonMap{})),
		td("meow_pet_switch_cat", "按标识或中文昵称编排桌面猫咪（增量追加/设主猫/替换清场/下桌），或控制显示/隐藏", sc(jsonMap{
			"packId": sp("猫包标识"), "variantId": sp("角色标识"), "name": sp("中文昵称"),
			"mode":      ep([]string{"add", "replace", "remove", "primary"}, "编排模式（默认增量上桌并设主猫）"),
			"petHidden": bp("是否隐藏"),
		})),
		td("meow_pet_import_sheet", "导入本地猫咪图片到工坊并热加载上桌", sc(jsonMap{
			"imagePath": sp("本地图片路径"), "name": sp("猫咪昵称"), "packId": sp("分组标识"),
			"packName": sp("分组名"), "color": sp("主题色"),
			"layout": ep([]string{"codex-v2-8x11", "single-image"}, ""), "cutout": bp("自动抠底"),
		}, "imagePath", "name")),
		td("meow_pet_open_workshop", "打开猫咪工坊网页", sc(jsonMap{
			"tab": ep([]string{"gallery", "create", "settings"}, ""), "openBrowser": bp("是否打开浏览器"),
		})),
	}
}

func mcpLoopbackJSON(port int, method, p string, body any, timeout time.Duration) (jsonMap, error) {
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
	var out jsonMap
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 400 || (out != nil && out["ok"] == false) {
		msg, _ := out["error"].(string)
		return out, errors.New(firstNonEmpty(msg, fmt.Sprintf("本地服务返回错误 (%d)", resp.StatusCode)))
	}
	if out != nil {
		return out, nil
	}
	return jsonMap{"ok": true}, nil
}

func loopGet(port int, p string, to time.Duration) (jsonMap, error) {
	return mcpLoopbackJSON(port, http.MethodGet, p, nil, to)
}

func loopPost(port int, p string, body any, to time.Duration) (jsonMap, error) {
	return mcpLoopbackJSON(port, http.MethodPost, p, body, to)
}

func ensureEngineOnline(port int, wake bool) (bool, bool) {
	check := func(to time.Duration) bool {
		if r, err := loopGet(port, "/health", to); err == nil && r["ok"] == true {
			if wake {
				_, _ = loopPost(port, "/api/settings", jsonMap{"petHidden": false}, time.Second)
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
	if res, err := loopGet(port, "/api/state", 1500*time.Millisecond); err == nil {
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
	if res, err := loopGet(port, "/api/packs", 1500*time.Millisecond); err == nil {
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
					vn := lowerTrim(v.Name)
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
	targetKey, entry := CatKey(packID, varID), defaultPrimaryPlacement(packID, varID)
	switch mode {
	case "", "primary":
		return upsertPrimaryCatPlacement(cur, packID, varID), nil
	case "add":
		for _, ac := range cur {
			if CatKey(ac.PackID, ac.VariantID) == targetKey {
				return cur, nil
			}
		}
		entry.Primary = len(cur) == 0
		return append(append([]ActiveCatPlacement(nil), cur...), entry), nil
	case "replace":
		for _, ac := range cur {
			if CatKey(ac.PackID, ac.VariantID) == targetKey {
				entry.DisplayID, entry.AnchorX, entry.AnchorY = ac.DisplayID, ac.AnchorX, ac.AnchorY
				break
			}
		}
		return []ActiveCatPlacement{entry}, nil
	case "remove":
		if kept, ok := removeCatFromPlacements(cur, targetKey); ok {
			return kept, nil
		}
		if len(cur) <= 1 && (len(cur) == 0 || CatKey(cur[0].PackID, cur[0].VariantID) == targetKey) {
			return nil, errors.New("桌面至少需保留 1 只在场猫咪，不能移除最后一只")
		}
		return cur, nil
	default:
		return nil, fmt.Errorf("不支持的多猫编排模式: %s", mode)
	}
}

func executeMCPTool(port int, name string, args jsonMap) (jsonMap, error) {
	sa := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := args[k].(string); ok && trimStr(s) != "" {
				return trimStr(s)
			}
		}
		return ""
	}
	post := func(p string, body any, to time.Duration) (jsonMap, error) { return loopPost(port, p, body, to) }
	get := func(p string, to time.Duration) (jsonMap, error) { return loopGet(port, p, to) }
	switch name {
	case "meow_pet_start":
		if on, st := ensureEngineOnline(port, true); on {
			return jsonMap{"ok": true, "online": true, "started": st, "port": port}, nil
		}
		return nil, errors.New("桌面猫宠未启动且自动拉起失败，请手动启动 MeowPet")

	case "meow_pet_notify":
		st := sa("status")
		defTxt := "喵～已完成当前步骤"
		if isAttentionStatus(st) {
			defTxt = "等待你在终端或编辑器中确认操作"
		}
		pid, bundleID, termProg := extractHostProvenance(os.Getenv, os.Getppid())
		ev := jsonMap{
			"source": firstNonEmpty(sa("source"), os.Getenv("MEOW_PET_CLIENT"), "mcp"), "event": "Notify",
			"text": firstNonEmpty(sa("text"), defTxt), "status": st,
			"alertLevel": sa("alertLevel"), "badge": sa("badge"),
			"hostPid": pid, "hostBundleId": bundleID, "termProgram": termProg,
		}
		res, err := post("/api/event", ev, 2*time.Second)
		if err != nil {
			return jsonMap{"ok": false, "delivered": false, "event": ev, "message": err.Error()}, nil
		}
		return jsonMap{"ok": true, "delivered": true, "event": ev, "detail": res}, nil

	case "meow_pet_state":
		st, err := get("/api/state", 2*time.Second)
		if err != nil {
			return jsonMap{"ok": true, "online": false, "port": port, "packs": NewPackStore().Packs()}, nil
		}
		h, _ := get("/health", time.Second)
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
		cats := []jsonMap{}
		for _, p := range packs {
			for _, v := range p.Variants {
				k := CatKey(p.ID, v.ID)
				cats = append(cats, jsonMap{
					"packId": p.ID, "packName": p.Name, "variantId": v.ID, "name": v.Name,
					"layout": v.Layout, "isTemplate": p.ID == "dahei" || p.IsTemplate,
					"onDesk": onDesk[k], "isPrimary": onDesk[k] && k == primaryKey,
				})
			}
		}
		return jsonMap{"ok": true, "count": len(cats), "cats": cats}, nil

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
			patch := jsonMap{}
			if hasH {
				patch["petHidden"] = hidden
			}
			res, err := post("/api/settings", patch, 2*time.Second)
			if err != nil {
				return nil, err
			}
			return jsonMap{"ok": true, "applied": patch, "settings": res["settings"]}, nil
		}
		prim := curSt.PrimaryCat()
		nextCats, merr := buildSwitchActiveCats(sanitizeActiveCatPlacements(curSt.ActiveCats, prim.PackID, prim.VariantID), packID, varID, mode)
		if merr != nil {
			return nil, merr
		}
		reqBody, applied := jsonMap{"activeCats": nextCats}, jsonMap{"packId": packID, "variantId": varID}
		if mode != "" {
			applied["mode"] = mode
		}
		if hasH {
			reqBody["petHidden"], applied["petHidden"] = hidden, hidden
		} else {
			reqBody["preserveHidden"] = true
		}
		res, err := post("/api/settings", reqBody, 2*time.Second)
		if err != nil {
			return nil, err
		}
		return jsonMap{"ok": true, "applied": applied, "settings": res["settings"]}, nil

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
		if !inTokenSet(filepath.Ext(absPath), "|.png|.jpg|.jpeg|.jfif|.webp|.gif|") {
			return nil, errors.New("仅支持 PNG、JPG/JFIF、WebP 或 GIF 图片")
		}
		rawBytes, err := os.ReadFile(absPath)
		if err != nil {
			return nil, fmt.Errorf("读取本地图片失败: %w", err)
		}
		b64, layout := base64.StdEncoding.EncodeToString(rawBytes), firstNonEmpty(sa("layout"), "codex-v2-8x11")
		baseReq := jsonMap{
			"name": catName, "packId": firstNonEmpty(sa("packId"), "my-cats"),
			"packName": firstNonEmpty(sa("packName"), "我的猫咪"),
			"color":    firstNonEmpty(sa("color"), "#5A6B5C"), "activate": true,
		}
		var imp jsonMap
		if layout == "single-image" {
			baseReq["imageBase64"] = b64
			imp, err = post("/api/workshop/import-cat", baseReq, 20*time.Second)
		} else {
			if cut, ok := args["cutout"].(bool); !ok || cut {
				if cRes, cerr := post("/api/workshop/cutout", jsonMap{"imageBase64": b64}, 20*time.Second); cerr == nil {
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
			imp, err = post("/api/workshop/import", baseReq, 20*time.Second)
		}
		if err != nil {
			return nil, err
		}
		return jsonMap{"ok": true, "packId": imp["packId"], "variantId": imp["variantId"], "name": catName, "layout": layout, "imported": imp}, nil

	case "meow_pet_open_workshop":
		on, st := ensureEngineOnline(port, false)
		suf := ""
		if tab := sa("tab"); tab == "gallery" || tab == "create" || tab == "settings" {
			suf = "#" + tab
		}
		u := fmt.Sprintf("http://127.0.0.1:%d/workshop%s", port, suf)
		openB, ok := args["openBrowser"].(bool)
		return jsonMap{"ok": true, "online": on, "started": st, "url": u, "opened": (!ok || openB) && os.Getenv("MEOW_PET_NO_OPEN") != "1" && openURLInBrowser(u)}, nil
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
		m := jsonMap{"jsonrpc": "2.0", "id": idVal}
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
		return reply(jsonMap{
			"protocolVersion": firstNonEmpty(p["protocolVersion"], "2024-11-05"),
			"capabilities":    jsonMap{"tools": jsonMap{}},
			"serverInfo":      jsonMap{"name": "meow-pet", "version": AppVersion},
		}, nil)
	case "ping":
		return reply(jsonMap{}, nil)
	case "tools/list":
		return reply(jsonMap{"tools": mcpToolDefs()}, nil)
	case "tools/call":
		var p struct {
			Name      string
			Arguments jsonMap
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Arguments == nil {
			p.Arguments = jsonMap{}
		}
		data, err := executeMCPTool(port, p.Name, p.Arguments)
		if err != nil {
			return reply(jsonMap{"isError": true, "content": []jsonMap{{"type": "text", "text": err.Error()}}}, nil)
		}
		txt, _ := json.MarshalIndent(data, "", "  ")
		return reply(jsonMap{"content": []jsonMap{{"type": "text", "text": string(txt)}}, "structuredContent": data}, nil)
	}
	return reply(nil, jsonMap{"code": -32601, "message": "不支持的方法: " + req.Method})
}

func ServeMCPStream(in io.Reader, out io.Writer, port int) error {
	br := bufio.NewReader(in)
	forceCL := lowerTrim(os.Getenv("MEOW_MCP_FRAMING")) == "content-length"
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
		obj, expKey bool
		ctx         uint8
		key         string
	}
	for st := []frame{{obj: true, expKey: true}}; len(st) > 0; {
		t, err := dec.Token()
		if err != nil {
			break
		}
		top := &st[len(st)-1]
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				k, nctx := top.key, uint8(4)
				top.expKey, top.key = top.obj, ""
				switch {
				case top.ctx == 0 && inTokenSet(k, "|toolcall|tool_call|"):
					nctx = 1
				case (top.ctx == 0 && inTokenSet(k, "|tool_input|toolinput|input|parameters|approval|")) ||
					(top.ctx == 1 && inTokenSet(k, "|args|arguments|input|")):
					nctx = 2
				case (top.ctx == 2 && inTokenSet(k, "|questions|artifactmetadata|artifact_metadata|")) || (top.ctx == 3 && !top.obj):
					nctx = 3
				}
				st = append(st, frame{obj: d == '{', expKey: d == '{', ctx: nctx})
			} else {
				st = st[:len(st)-1]
			}
			continue
		}
		if top.obj && top.expKey {
			top.key, top.expKey = t.(string), false
			continue
		}
		k := top.key
		top.expKey, top.key = top.obj, ""
		switch v := t.(type) {
		case string:
			vs := trimStr(v)
			if vs == "" {
				continue
			}
			switch top.ctx {
			case 0:
				out[k] = vs
			case 1:
				if k == "name" && out["_tool"] == "" {
					out["_tool"] = vs
				} else if k == "id" && out["_tid"] == "" {
					out["_tid"] = vs
				}
			case 2, 3:
				if strings.EqualFold(k, "question") && out["_q"] == "" {
					out["_q"] = vs
				} else if out["_fb"] == "" && inTokenSet(k, "|prompt|message|header|summary|") {
					out["_fb"] = vs
				} else if top.ctx == 2 && out["_cmd"] == "" && inTokenSet(k, "|command|cmd|commandline|") {
					out["_cmd"] = vs
				} else if top.ctx == 2 && out["_path"] == "" && inTokenSet(k, "|path|file_path|filepath|targetfile|") {
					out["_path"] = vs
				}
			}
		case bool:
			if v && (top.ctx == 2 || top.ctx == 3) {
				if strings.EqualFold(k, "requestFeedback") {
					out["_rf"] = "true"
				} else if strings.EqualFold(k, "blockedOnUser") {
					out["_blk"] = "true"
				}
			}
		case float64:
			if top.ctx == 0 && inTokenSet(k, "|invocationnum|invocation_num|") && v == math.Trunc(v) {
				out["_inv"] = strconv.Itoa(int(v))
			}
		}
	}
	if out["_cmd"] != "" {
		out["command"] = out["_cmd"]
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
	payload := jsonMap{
		"source": firstNonEmpty(sf("source"), source), "sessionId": sf("session_id", "sessionId", "conversationId"),
		"event": firstNonEmpty(evArg, sf("hook_event_name", "hookEventName", "event"), "Notify"), "status": sf("status"),
		"alertLevel": sf("alert_level", "alertLevel"), "notificationType": sf("notification_type", "notificationType"),
		"badge": sf("badge"), "text": firstNonEmpty(sf("text"), sf("message")), "toolName": sf("_tool", "tool_name", "toolName"),
		"hostPid": pid, "hostBundleId": bundleID, "termProgram": termProg,
	}
	toolArgs := map[string]string{}
	for _, kv := range [7][2]string{
		{"command", sf("_cmd")}, {"path", sf("_path")}, {"toolId", sf("_tid", "tool_use_id", "toolUseId")},
		{"prompt", firstNonEmpty(sf("_q"), sf("_fb"))}, {"requestFeedback", sf("_rf")},
		{"blockedOnUser", sf("_blk")}, {"invocationNum", sf("_inv", "invocation_num", "invocationNum")},
	} {
		if kv[1] != "" {
			toolArgs[kv[0]] = kv[1]
		}
	}
	if len(toolArgs) > 0 {
		payload["toolArgs"] = toolArgs
	}
	_, _ = loopPost(port, "/api/event", payload, max(25*time.Millisecond, 75*time.Millisecond-time.Since(start)))
	return 0
}
