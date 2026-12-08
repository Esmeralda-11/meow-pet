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

func writeWorkshopError(w http.ResponseWriter, err error) {
	if err == nil {
		writeJSONError(w, http.StatusBadRequest, "未知错误")
		return
	}
	if wsErr, ok := err.(*WorkshopHTTPStatusError); ok {
		st := wsErr.Status
		if st < 400 || st >= 600 {
			st = http.StatusBadRequest
		}
		writeJSON(w, st, map[string]any{
			"ok":    false,
			"code":  wsErr.Code,
			"error": wsErr.Msg,
		})
		return
	}
	writeJSONError(w, http.StatusBadRequest, err.Error())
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
			ImageBase64  string `json:"imageBase64"`
			PNGBase64    string `json:"pngBase64"`
			ImageDataURL string `json:"imageDataUrl"`
			DataURL      string `json:"dataUrl"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			writeJSONError(w, http.StatusBadRequest, "参数无效")
			return
		}
		src := in.ImageBase64
		if src == "" {
			src = in.PNGBase64
		}
		if src == "" {
			src = in.ImageDataURL
		}
		if src == "" {
			src = in.DataURL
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
		if err := b.controller.Store().Workshop().EditFrameCellOrSheet(raw); err != nil {
			writeWorkshopError(w, err)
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
			AppID    string `json:"appId"`
			ClientID string `json:"clientId"`
			URL      string `json:"url"`
		}
		_ = json.Unmarshal(raw, &in)
		targetID := strings.TrimSpace(in.AppID)
		if targetID == "" {
			targetID = strings.TrimSpace(in.ClientID)
		}
		opened, err := openExternalClientApp(targetID, in.URL)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "opened": opened})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/analyze":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().AnalyzePhotos(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/synthesize":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		pack, variant, res, err := b.controller.Store().Workshop().SynthesizePhotos(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		b.controller.NotifyPackMutated("", "")
		if act, _ := res["activate"].(bool); act {
			pid, vid, hidden := pack.ID, variant.ID, false
			_, _ = b.controller.ApplySettingsPatch(PetSettingsPatch{PackID: &pid, VariantID: &vid, PetHidden: &hidden})
		}
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		res["packs"] = b.controller.PacksSnapshot()
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/cartoon/prepare-bundle":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().PrepareCartoonBundle(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/cartoon/generate":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().GenerateCartoon(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/cartoon/import-result":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().ImportCartoonResult(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/cartoon/commit":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		pack, variant, activate, err := b.controller.Store().Workshop().CommitCartoonSession(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		b.controller.NotifyPackMutated("", "")
		if activate {
			pid, vid, hidden := pack.ID, variant.ID, false
			_, _ = b.controller.ApplySettingsPatch(PetSettingsPatch{PackID: &pid, VariantID: &vid, PetHidden: &hidden})
		}
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"pack":    pack,
			"variant": variant,
			"packs":   b.controller.PacksSnapshot(),
		})
		return
	case r.Method == http.MethodPost && p == "/api/workshop/row-redraw/prepare-bundle":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().PrepareRowRedrawBundle(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/row-redraw/generate":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().GenerateRowRedraw(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	case r.Method == http.MethodPost && p == "/api/workshop/row-redraw/apply":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		res, err := b.controller.Store().Workshop().ApplyRowRedraw(raw)
		if err != nil {
			writeWorkshopError(w, err)
			return
		}
		b.controller.NotifyPackMutated("", "")
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, res)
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

func fileExistsRegular(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func findAgyBinary() string {
	if explicit := strings.TrimSpace(os.Getenv("AGY_BIN")); explicit != "" && !isWindowsStoreStubPath(explicit) {
		if fileExistsRegular(explicit) {
			return explicit
		}
	}
	home, _ := os.UserHomeDir()
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	var cands []string
	if runtime.GOOS == "windows" {
		if home != "" {
			cands = append(cands,
				filepath.Join(home, ".local", "bin", "agy.exe"),
				filepath.Join(home, ".local", "bin", "agy.cmd"),
			)
		}
		if localAppData != "" {
			cands = append(cands,
				filepath.Join(localAppData, "Programs", "Antigravity", "bin", "agy.exe"),
				filepath.Join(localAppData, "Programs", "Antigravity", "bin", "agy.cmd"),
				filepath.Join(localAppData, "Programs", "Antigravity", "resources", "app", "bin", "agy.cmd"),
			)
		}
	} else if home != "" {
		cands = append(cands,
			filepath.Join(home, ".local", "bin", "agy"),
			"/opt/homebrew/bin/agy",
			"/usr/local/bin/agy",
		)
	}
	for _, c := range cands {
		if !isWindowsStoreStubPath(c) && fileExistsRegular(c) {
			return c
		}
	}
	if p, err := exec.LookPath("agy"); err == nil && !isWindowsStoreStubPath(p) {
		return p
	}
	return ""
}

func findInstalledClientAppPath(clientID string) string {
	norm := strings.ToLower(strings.TrimSpace(clientID))
	home, _ := os.UserHomeDir()

	if runtime.GOOS == "darwin" {
		var appNames []string
		switch norm {
		case "antigravity":
			appNames = []string{"Antigravity.app"}
		case "workbuddy":
			appNames = []string{"WorkBuddy.app", "WorkBuddy AI.app"}
		case "qoder":
			appNames = []string{"Qoder.app"}
		case "codex":
			appNames = []string{"Codex.app"}
		case "doubao":
			appNames = []string{"Doubao.app", "豆包.app"}
		}
		roots := []string{"/Applications"}
		if home != "" {
			roots = append(roots, filepath.Join(home, "Applications"))
		}
		for _, r := range roots {
			for _, n := range appNames {
				cand := filepath.Join(r, n)
				if dirExists(cand) {
					return cand
				}
			}
		}
		return ""
	}

	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" && home != "" {
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	progFiles := strings.TrimSpace(os.Getenv("ProgramFiles"))
	progFilesX86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))

	var relCands []string
	switch norm {
	case "antigravity":
		relCands = []string{
			filepath.Join("Programs", "Antigravity", "Antigravity.exe"),
			filepath.Join("Antigravity", "Antigravity.exe"),
		}
	case "workbuddy":
		relCands = []string{
			filepath.Join("Programs", "WorkBuddy", "WorkBuddy.exe"),
			filepath.Join("Programs", "WorkBuddy AI", "WorkBuddy.exe"),
			filepath.Join("Programs", "WorkBuddy AI", "WorkBuddy AI.exe"),
			filepath.Join("WorkBuddy", "WorkBuddy.exe"),
		}
	case "qoder":
		relCands = []string{
			filepath.Join("Programs", "Qoder", "Qoder.exe"),
			filepath.Join("Qoder", "Qoder.exe"),
		}
	case "codex":
		relCands = []string{
			filepath.Join("Programs", "Codex", "Codex.exe"),
			filepath.Join("Codex", "Codex.exe"),
		}
	case "doubao":
		relCands = []string{
			filepath.Join("Doubao", "Doubao.exe"),
			filepath.Join("Doubao", "Application", "Doubao.exe"),
			filepath.Join("Programs", "Doubao", "Doubao.exe"),
		}
	default:
		return ""
	}

	roots := []string{localAppData, progFiles, progFilesX86, appData}
	for _, root := range roots {
		if root == "" {
			continue
		}
		for _, rel := range relCands {
			cand := filepath.Join(root, rel)
			if fileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

// detectWorkshopCapabilities 与 macOS PackStore.swift 100% 对齐客户端 ID 与字段契约
func detectWorkshopCapabilities() map[string]any {
	agyBin := findAgyBinary()
	agyReady := agyBin != ""

	home, _ := os.UserHomeDir()
	hasUserDir := func(name string) bool {
		return home != "" && dirExists(filepath.Join(home, name))
	}

	antigravityExe := findInstalledClientAppPath("antigravity")
	workbuddyExe := findInstalledClientAppPath("workbuddy")
	qoderExe := findInstalledClientAppPath("qoder")
	codexExe := findInstalledClientAppPath("codex")
	doubaoExe := findInstalledClientAppPath("doubao")

	antigravityApp := antigravityExe != ""
	workbuddyInstalled := workbuddyExe != "" || hasUserDir(".workbuddy")
	qoderInstalled := qoderExe != "" || hasUserDir(".qoder")
	codexInstalled := codexExe != "" || hasUserDir(".codex")
	if !codexInstalled {
		if p, err := exec.LookPath("codex"); err == nil && !isWindowsStoreStubPath(p) {
			codexInstalled = true
		}
	}
	doubaoInstalled := doubaoExe != ""

	agyMode := "guided"
	if agyReady {
		agyMode = "direct"
	}

	clients := []map[string]any{
		{
			"id":         "antigravity",
			"name":       "Antigravity",
			"mode":       agyMode,
			"installed":  antigravityApp || agyReady || hasUserDir(".gemini"),
			"ready":      agyReady || antigravityApp,
			"canOpenApp": antigravityApp,
		},
		{
			"id":         "workbuddy",
			"name":       "WorkBuddy",
			"mode":       "guided",
			"installed":  workbuddyInstalled,
			"ready":      workbuddyInstalled,
			"canOpenApp": workbuddyExe != "",
		},
		{
			"id":         "qoder",
			"name":       "Qoder",
			"mode":       "guided",
			"installed":  qoderInstalled,
			"ready":      qoderInstalled,
			"canOpenApp": qoderExe != "",
		},
		{
			"id":         "codex",
			"name":       "Codex",
			"mode":       "guided",
			"installed":  codexInstalled,
			"ready":      codexInstalled,
			"canOpenApp": codexExe != "",
		},
		{
			"id":         "doubao",
			"name":       "豆包",
			"mode":       "guided",
			"installed":  doubaoInstalled,
			"ready":      doubaoInstalled,
			"canOpenApp": true,
		},
		{
			"id":         "web",
			"name":       "其他画图",
			"mode":       "guided",
			"installed":  true,
			"ready":      true,
			"canOpenApp": false,
		},
		{
			"id":         "api",
			"name":       "自填接口",
			"mode":       "direct",
			"installed":  true,
			"ready":      true,
			"canOpenApp": false,
		},
	}

	return map[string]any{
		"ok":           true,
		"platform":     runtime.GOOS,
		"pythonReady":  true,
		"agyAvailable": agyReady,
		"agyPath":      agyBin,
		"clients":      clients,
	}
}

func openExternalClientApp(clientID, targetURL string) (bool, error) {
	if strings.HasPrefix(targetURL, "https://") || strings.HasPrefix(targetURL, "http://127.0.0.1") {
		return openURLInBrowser(targetURL), nil
	}
	norm := strings.ToLower(strings.TrimSpace(clientID))
	if appPath := findInstalledClientAppPath(norm); appPath != "" {
		var cmd *exec.Cmd
		if runtime.GOOS == "darwin" {
			cmd = exec.Command("open", appPath)
		} else {
			cmd = exec.Command(appPath)
		}
		configureBackgroundCmd(cmd)
		if err := cmd.Start(); err == nil {
			return true, nil
		}
	}
	if norm == "doubao" {
		if openURLInBrowser("https://www.doubao.com/") {
			return true, nil
		}
	}
	displayNames := map[string]string{
		"antigravity": "Antigravity",
		"workbuddy":   "WorkBuddy",
		"qoder":       "Qoder",
		"codex":       "Codex",
		"doubao":      "豆包",
	}
	if title, ok := displayNames[norm]; ok {
		return false, fmt.Errorf("本机暂未检测到 %s，请手动打开对应软件后拖入参考图", title)
	}
	return false, fmt.Errorf("不支持自动打开该软件")
}

// revealFileInExplorer 打开资源管理器并高亮选中目标文件（隐藏控制台窗口属性，零黑框闪烁）
func revealFileInExplorer(targetFile string) bool {
	absPath, err := filepath.Abs(strings.TrimSpace(targetFile))
	if err != nil || absPath == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		winPath := strings.ReplaceAll(filepath.Clean(absPath), "/", `\`)
		cmd = exec.Command("explorer.exe", "/select,"+winPath)
	case "darwin":
		cmd = exec.Command("open", "-R", absPath)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(absPath))
	}
	configureBackgroundCmd(cmd)
	return cmd.Start() == nil
}

// openDirectoryInExplorer 打开资源管理器展示目标文件夹（隐藏控制台窗口属性，零黑框闪烁）
func openDirectoryInExplorer(dirPath string) bool {
	absDir, err := filepath.Abs(strings.TrimSpace(dirPath))
	if err != nil || absDir == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		winDir := strings.ReplaceAll(filepath.Clean(absDir), "/", `\`)
		cmd = exec.Command("explorer.exe", winDir)
	case "darwin":
		cmd = exec.Command("open", absDir)
	default:
		cmd = exec.Command("xdg-open", absDir)
	}
	configureBackgroundCmd(cmd)
	return cmd.Start() == nil
}

// openURLInBrowser 调用系统默认浏览器打开网址（Windows 使用 rundll32 url.dll,FileProtocolHandler，零黑框闪烁）
func openURLInBrowser(targetURL string) bool {
	u := strings.TrimSpace(targetURL)
	if u == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	configureBackgroundCmd(cmd)
	return cmd.Start() == nil
}

func openSystemTarget(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
		return openURLInBrowser(t)
	}
	return openDirectoryInExplorer(t)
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
