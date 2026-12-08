package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type BridgeController interface {
	ListenPort() int
	HealthSnapshot() HealthResponse
	StateSnapshot() AppStateSnapshot
	PacksSnapshot() []PetPack
	ReloadPacksFromDisk() []PetPack
	ApplySettingsPatch(patch PetSettingsPatch) (PetSettings, error)
	ReceiveEvent(ev PetEvent)
	RequestApproval(in ApprovalRequestInput) (decision string, auto bool)
	RespondApproval(id, decision string) bool
	SpawnTestSubagents() []SubagentItem
	ClearSubagents() []SubagentItem
	ResetCornerPosition()
	OpenPacksDirectory()
	QuitApplication()
	Store() *PackStore
	NotifyPackMutated(deletedPackID, deletedVariantID string)
	NotifyPackMoved(m MoveResult)
}

type BridgeServer struct {
	port       int
	controller BridgeController
	srv        *http.Server
	sseMu      sync.Mutex
	sseClients map[chan string]struct{}
}

func NewBridgeServer(port int, ctrl BridgeController) *BridgeServer {
	b := &BridgeServer{
		port:       port,
		controller: ctrl,
		sseClients: make(map[chan string]struct{}),
	}
	b.srv = &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", port),
		Handler:           b,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return b
}

func (b *BridgeServer) Start() error {
	ln, err := net.Listen("tcp", b.srv.Addr)
	if err != nil {
		return err
	}
	go func() {
		_ = b.srv.Serve(ln)
	}()
	return nil
}

func (b *BridgeServer) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
}

func (b *BridgeServer) BroadcastSSE(eventName string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	msg := fmt.Sprintf("event: %s\ndata: %s\n\n", eventName, string(raw))
	b.sseMu.Lock()
	defer b.sseMu.Unlock()
	for ch := range b.sseClients {
		select {
		case ch <- msg:
		default:
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func readBodyLimited(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes)
	defer r.Body.Close()
	return io.ReadAll(r.Body)
}

func contentTypeForPath(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

func (b *BridgeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", fmt.Sprintf("http://127.0.0.1:%d", b.port))
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	p := r.URL.Path
	switch {
	case r.Method == http.MethodGet && p == "/health":
		writeJSON(w, http.StatusOK, b.controller.HealthSnapshot())
		return
	case r.Method == http.MethodGet && p == "/api/state":
		writeJSON(w, http.StatusOK, b.controller.StateSnapshot())
		return
	case r.Method == http.MethodGet && p == "/api/packs":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return
	case r.Method == http.MethodPost && p == "/api/packs/reload":
		packs := b.controller.ReloadPacksFromDisk()
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": packs})
		return
	case r.Method == http.MethodPost && p == "/api/packs/open-dir":
		b.controller.OpenPacksDirectory()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case r.Method == http.MethodGet && p == "/api/stream":
		b.handleSSE(w, r)
		return
	case r.Method == http.MethodPost && p == "/api/settings":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var patch PetSettingsPatch
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &patch); err != nil {
				writeJSONError(w, http.StatusBadRequest, "设置格式无效: "+err.Error())
				return
			}
		}
		updated, err := b.controller.ApplySettingsPatch(patch)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": updated})
		return
	case r.Method == http.MethodPost && p == "/api/event":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var ev PetEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			writeJSONError(w, http.StatusBadRequest, "事件格式无效: "+err.Error())
			return
		}
		b.controller.ReceiveEvent(ev)
		b.BroadcastSSE("event", map[string]any{"text": ev.Text, "status": ev.Status, "state": b.controller.StateSnapshot()})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case r.Method == http.MethodPost && p == "/api/approval/request":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var in ApprovalRequestInput
		if err := json.Unmarshal(raw, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, "审批请求格式无效")
			return
		}
		b.BroadcastSSE("approval", map[string]any{"pending": true})
		decision, auto := b.controller.RequestApproval(in)
		b.BroadcastSSE("approval", map[string]any{"pending": false})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"decision": decision,
			"approved": decision == "allow",
			"auto":     auto,
		})
		return
	case r.Method == http.MethodPost && p == "/api/approval/respond":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		var in struct {
			ID       string `json:"id"`
			Decision string `json:"decision"`
		}
		if err := json.Unmarshal(raw, &in); err != nil || in.ID == "" {
			writeJSONError(w, http.StatusBadRequest, "缺少审批响应参数")
			return
		}
		found := b.controller.RespondApproval(in.ID, in.Decision)
		writeJSON(w, http.StatusOK, map[string]any{"ok": found, "decision": in.Decision})
		return
	case r.Method == http.MethodPost && p == "/api/subagents/test":
		subs := b.controller.SpawnTestSubagents()
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subagents": subs})
		return
	case r.Method == http.MethodPost && p == "/api/subagents/clear":
		subs := b.controller.ClearSubagents()
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subagents": subs})
		return
	case r.Method == http.MethodPost && p == "/api/reset-position":
		b.controller.ResetCornerPosition()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case r.Method == http.MethodPost && p == "/api/quit":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		go func() {
			time.Sleep(120 * time.Millisecond)
			b.controller.QuitApplication()
		}()
		return
	case r.Method == http.MethodPost && p == "/api/workshop/cutout":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var in struct {
			ImageBase64 string `json:"imageBase64"`
			PNGBase64   string `json:"pngBase64"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return
		}
		src := in.ImageBase64
		if src == "" {
			src = in.PNGBase64
		}
		outPNG, err := SmartCornerCutout(src)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fallbackClientCanvas": true, "error": err.Error()})
			return
		}
		b64 := base64.StdEncoding.EncodeToString(outPNG)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"pngBase64": b64,
			"dataUrl":   "data:image/png;base64," + b64,
		})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/import":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var req ImportSpriteRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "导入参数无效: "+err.Error())
			return
		}
		pack, variant, err := b.controller.Store().ImportSprite(req)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.controller.NotifyPackMutated("", "")
		if req.Activate {
			pid, vid, hidden := pack.ID, variant.ID, false
			_, _ = b.controller.ApplySettingsPatch(PetSettingsPatch{PackID: &pid, VariantID: &vid, PetHidden: &hidden})
		}
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pack": pack, "variant": variant, "packs": b.controller.PacksSnapshot()})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/pack/rename":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		var req PackManageRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "改名参数无效")
			return
		}
		if err := b.controller.Store().RenamePack(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/pack/move":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		var req PackManageRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "移动参数无效")
			return
		}
		moved, err := b.controller.Store().MoveVariant(req)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.controller.NotifyPackMoved(moved)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot(), "moved": moved})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/pack/delete":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		var req PackManageRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "删除参数无效")
			return
		}
		if err := b.controller.Store().DeletePack(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.controller.NotifyPackMutated(req.PackID, req.VariantID)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/pack/restore-dahei":
		packs := b.controller.Store().RestoreDahei()
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": packs})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/frame/edit":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var req EditFrameRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "帧编辑参数无效")
			return
		}
		if err := b.controller.Store().EditFrame(req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "packs": b.controller.PacksSnapshot()})
		return
	case r.Method == http.MethodGet && p == "/api/workshop/capabilities":
		writeJSON(w, http.StatusOK, detectWorkshopCapabilities())
		return
	case r.Method == http.MethodPost && p == "/api/workshop/open-app":
		raw, _ := readBodyLimited(w, r)
		var in struct {
			ClientID string `json:"clientId"`
			URL      string `json:"url"`
		}
		_ = json.Unmarshal(raw, &in)
		opened := openExternalClientApp(in.ClientID, in.URL)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": opened})
		return
	case r.Method == http.MethodPost && (p == "/api/workshop/analyze" || p == "/api/workshop/synthesize"):
		b.handlePythonDelegate(w, r, "photo-synthesizer.py", p)
		return
	case r.Method == http.MethodPost && (strings.HasPrefix(p, "/api/workshop/cartoon/") || strings.HasPrefix(p, "/api/workshop/row-redraw/")):
		b.handleCartoonOrRowDelegate(w, r, p)
		return
	case r.Method == http.MethodGet && (p == "/" || p == "/workshop" || p == "/workshop/"):
		data, ok := b.controller.Store().ReadWorkshopBytes("index.html")
		if !ok {
			writeJSONError(w, http.StatusNotFound, "工坊首页不存在")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/workshop/"):
		rel := strings.TrimPrefix(p, "/workshop/")
		data, ok := b.controller.Store().ReadWorkshopBytes(rel)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "工坊资源不存在")
			return
		}
		w.Header().Set("Content-Type", contentTypeForPath(rel))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/templates/"):
		b.servePackAsset(w, strings.TrimPrefix(p, "/templates/"), true)
		return
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/local-packs/"):
		b.servePackAsset(w, strings.TrimPrefix(p, "/local-packs/"), false)
		return
	default:
		writeJSONError(w, http.StatusNotFound, "接口不存在")
	}
}

func (b *BridgeServer) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "不支持流式推送")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := make(chan string, 16)
	b.sseMu.Lock()
	b.sseClients[ch] = struct{}{}
	b.sseMu.Unlock()
	defer func() {
		b.sseMu.Lock()
		delete(b.sseClients, ch)
		b.sseMu.Unlock()
	}()

	if initJSON, err := json.Marshal(b.controller.StateSnapshot()); err == nil {
		_, _ = fmt.Fprintf(w, "event: state\ndata: %s\n\n", string(initJSON))
		flusher.Flush()
	}
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			_, _ = io.WriteString(w, msg)
			flusher.Flush()
		}
	}
}

func (b *BridgeServer) servePackAsset(w http.ResponseWriter, rest string, isTemplate bool) {
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		writeJSONError(w, http.StatusBadRequest, "非法资源路径")
		return
	}
	packID := rest[:slash]
	rel := rest[slash+1:]
	if !IsValidIdentifier(packID) || !isSafeRelSubpath(rel) {
		writeJSONError(w, http.StatusForbidden, "非法分组或文件路径")
		return
	}
	var data []byte
	if isTemplate {
		d, ok := b.controller.Store().ReadTemplateBytes(packID, rel)
		if !ok {
			writeJSONError(w, http.StatusNotFound, "模板资源不存在")
			return
		}
		data = d
	} else {
		p, ok := ResolveSafeChild(filepath.Join(b.controller.Store().PacksDir, packID), rel)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "非法文件路径")
			return
		}
		d, err := os.ReadFile(p)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, "猫包资源不存在")
			return
		}
		data = d
	}
	w.Header().Set("Content-Type", contentTypeForPath(rel))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (b *BridgeServer) handlePythonDelegate(w http.ResponseWriter, r *http.Request, scriptName, routePath string) {
	raw, err := readBodyLimited(w, r)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
		return
	}
	action := "analyze"
	if strings.HasSuffix(routePath, "/synthesize") {
		action = "synthesize"
	}
	out, err := b.controller.Store().RunPythonTool(scriptName, []string{"--" + action}, raw, 180*time.Second)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if action == "synthesize" {
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func (b *BridgeServer) handleCartoonOrRowDelegate(w http.ResponseWriter, r *http.Request, routePath string) {
	raw, err := readBodyLimited(w, r)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
		return
	}
	actionMap := map[string]string{
		"/api/workshop/cartoon/prepare-bundle":    "prepare-bundle",
		"/api/workshop/cartoon/generate":          "generate-cartoon",
		"/api/workshop/cartoon/import-result":     "import-result",
		"/api/workshop/cartoon/commit":            "commit-session",
		"/api/workshop/row-redraw/prepare-bundle": "prepare-row-bundle",
		"/api/workshop/row-redraw/generate":       "generate-row",
		"/api/workshop/row-redraw/apply":          "apply-row",
	}
	action := actionMap[routePath]
	if action == "" {
		writeJSONError(w, http.StatusNotFound, "未知工坊操作")
		return
	}
	out, err := b.controller.Store().RunPythonTool("cartoon_pipeline.py", []string{"--action", action}, raw, 300*time.Second)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if action == "commit-session" || action == "apply-row" {
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func detectWorkshopCapabilities() map[string]any {
	hasAgy := false
	if _, err := exec.LookPath("agy"); err == nil {
		hasAgy = true
	}
	home, _ := os.UserHomeDir()
	existsDir := func(name string) bool {
		_, err := os.Stat(filepath.Join(home, name))
		return err == nil
	}
	clients := []map[string]any{
		{"id": "antigravity", "name": "Antigravity", "installed": hasAgy || existsDir(".gemini"), "direct": hasAgy},
		{"id": "workbuddy", "name": "WorkBuddy", "installed": existsDir(".workbuddy"), "direct": false},
		{"id": "qoder", "name": "Qoder", "installed": existsDir(".qoder"), "direct": false},
		{"id": "codex", "name": "Codex", "installed": existsDir(".codex"), "direct": false},
		{"id": "doubao", "name": "豆包", "installed": false, "direct": false},
		{"id": "other", "name": "其他画图", "installed": true, "direct": false},
		{"id": "custom-api", "name": "自填接口", "installed": true, "direct": true},
	}
	return map[string]any{
		"ok":        true,
		"platform":  runtime.GOOS,
		"hasPython": findPythonExe() != "",
		"clients":   clients,
	}
}

func openExternalClientApp(clientID, targetURL string) bool {
	if strings.HasPrefix(targetURL, "https://") || strings.HasPrefix(targetURL, "http://127.0.0.1") {
		return openSystemTarget(targetURL)
	}
	if clientID == "doubao" {
		return openSystemTarget("https://www.doubao.com/")
	}
	return false
}

func openSystemTarget(target string) bool {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start() == nil
}

func WakeExistingInstanceIfRunning(port int) bool {
	client := &http.Client{Timeout: 350 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/settings", port), bytes.NewBufferString(`{"petHidden":false}`))
	req.Header.Set("Content-Type", "application/json")
	if r2, err := client.Do(req); err == nil {
		_ = r2.Body.Close()
	}
	return true
}
