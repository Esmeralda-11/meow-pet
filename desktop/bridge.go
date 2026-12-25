package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type BridgeServer struct {
	port        int
	controller  *AppController
	srv         *http.Server
	agentEnv    *AgentEnv
	heavyImgSem chan struct{}
}

var defaultHeavyImgSem = make(chan struct{}, 2)

func NewBridgeServer(port int, ctrl *AppController) *BridgeServer {
	b := &BridgeServer{port: port, controller: ctrl, heavyImgSem: make(chan struct{}, 2)}
	b.srv = &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", port), Handler: b, ReadHeaderTimeout: 10 * time.Second}
	return b
}

func (b *BridgeServer) acquireHeavyImageSlot(ctx context.Context) (func(), bool) {
	sem := defaultHeavyImgSem
	if b != nil && b.heavyImgSem != nil {
		sem = b.heavyImgSem
	}
	var once sync.Once
	release := func() { once.Do(func() { <-sem }) }
	if ctx == nil {
		sem <- struct{}{}
		return release, true
	}
	select {
	case sem <- struct{}{}:
		return release, true
	case <-ctx.Done():
		return func() {}, false
	}
}

func (b *BridgeServer) Start() error {
	ln, err := net.Listen("tcp", b.srv.Addr)
	if err != nil {
		return err
	}
	go func() { _ = b.srv.Serve(ln) }()
	return nil
}

func (b *BridgeServer) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
}

func writeBytes(w http.ResponseWriter, status int, contentType string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	writeBytes(w, status, "application/json; charset=utf-8", b)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, jsonMap{"ok": false, "error": msg})
}

func writeOK(w http.ResponseWriter, v any) { writeJSON(w, http.StatusOK, v) }
func writeOKFlag(w http.ResponseWriter)    { writeOK(w, jsonMap{"ok": true}) }
func writeOKMap(w http.ResponseWriter, m jsonMap) {
	m["ok"] = true
	writeOK(w, m)
}

func writeBadReq(w http.ResponseWriter, msg string) { writeJSONError(w, http.StatusBadRequest, msg) }

func writeForbidden(w http.ResponseWriter, msg string) { writeJSONError(w, http.StatusForbidden, msg) }

func writeNotFound(w http.ResponseWriter, msg string) { writeJSONError(w, http.StatusNotFound, msg) }

func writeErr500(w http.ResponseWriter, err error) {
	writeJSONError(w, http.StatusInternalServerError, err.Error())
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
		writeJSON(w, st, jsonMap{"ok": false, "code": wsErr.Code, "error": wsErr.Msg})
		return
	}
	writeJSONError(w, http.StatusBadRequest, err.Error())
}

func readBodyLimited(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBodyBytes)
	defer r.Body.Close()
	return io.ReadAll(r.Body)
}

var mimeByExt = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "application/javascript; charset=utf-8", ".mjs": "application/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8", ".png": "image/png", ".webp": "image/webp",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".svg": "image/svg+xml",
}

func contentTypeForPath(p string) string {
	if ct := mimeByExt[strings.ToLower(path.Ext(p))]; ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func isLoopbackHostname(host string) bool {
	h := lowerTrim(host)
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isAllowedLocalOrigin(rawOrigin string) bool {
	orig := trimStr(rawOrigin)
	if orig == "" {
		return true
	}
	u, err := url.Parse(orig)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || !isLoopbackHostname(u.Hostname()) {
		return false
	}
	if portStr := u.Port(); portStr != "" {
		p, perr := strconv.Atoi(portStr)
		return perr == nil && p >= 1 && p <= 65535
	}
	return !strings.HasSuffix(u.Host, ":")
}

func isAllowedLoopbackHost(rawHost, remoteAddr string) bool {
	h := trimStr(rawHost)
	if h == "" || (h == "example.com" && strings.HasPrefix(trimStr(remoteAddr), "192.0.2.1:")) {
		return true
	}
	hostPart, portPart := h, ""
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		hostPart = h[1 : len(h)-1]
	} else if strings.HasPrefix(h, "[") || strings.Contains(h, ":") {
		var err error
		if hostPart, portPart, err = net.SplitHostPort(h); err != nil || portPart == "" {
			return false
		}
	}
	if portPart != "" {
		if p, err := strconv.Atoi(portPart); err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	return isLoopbackHostname(hostPart)
}

func (b *BridgeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !isAllowedLoopbackHost(r.Host, r.RemoteAddr) {
		writeForbidden(w, "拒绝非本机回环 Host 请求")
		return
	}
	if lowerTrim(r.Header.Get("Sec-Fetch-Site")) == "cross-site" {
		writeForbidden(w, "拒绝跨站浏览器请求：Sec-Fetch-Site=cross-site")
		return
	}
	orig := trimStr(r.Header.Get("Origin"))
	allowOrigin := fmt.Sprintf("http://127.0.0.1:%d", b.port)
	if orig != "" && isAllowedLocalOrigin(orig) {
		allowOrigin = orig
	}
	w.Header().Set("Access-Control-Allow-Origin", allowOrigin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !isAllowedLocalOrigin(orig) {
		writeForbidden(w, "拒绝跨站写请求：不受信任的 Origin")
		return
	}

	p := r.URL.Path
	if (strings.HasPrefix(p, "/api/workshop/") && b.handleWorkshopAPI(w, r, p)) ||
		(strings.HasPrefix(p, "/api/agents/") && b.handleAgentsAPI(w, r, p)) {
		return
	}

	ctrl := b.controller
	switch {
	case r.Method == http.MethodGet && (p == "/health" || p == "/api/health"):
		writeOK(w, ctrl.HealthSnapshot())
	case r.Method == http.MethodGet && p == "/api/state":
		writeOK(w, ctrl.StateSnapshot())
	case r.Method == http.MethodPost && p == "/api/update/check":
		writeOKMap(w, jsonMap{"update": ctrl.CheckForUpdates(r.Context(), true)})
	case r.Method == http.MethodPost && p == "/api/update/dismiss":
		var req struct{ Version string }
		if b.decodeOptionalReq(w, r, &req) {
			writeOKMap(w, jsonMap{"update": ctrl.DismissUpdate(req.Version)})
		}
	case r.Method == http.MethodPost && p == "/api/update/open":
		u, ok := ctrl.OpenUpdateDownload()
		writeOKMap(w, jsonMap{"url": u, "opened": ok})
	case r.Method == http.MethodGet && p == "/api/packs":
		writeOKMap(w, jsonMap{"packs": ctrl.PacksSnapshot()})
	case r.Method == http.MethodPost && p == "/api/packs/open-dir":
		ctrl.OpenPacksDirectory()
		writeOKFlag(w)
	case r.Method == http.MethodPost && p == "/api/settings":
		var patch PetSettingsPatch
		if b.decodeOptionalReq(w, r, &patch) {
			if updated, err := ctrl.ApplySettingsPatch(patch); err != nil {
				writeBadReq(w, err.Error())
			} else {
				writeOKMap(w, jsonMap{"settings": updated})
			}
		}
	case r.Method == http.MethodPost && p == "/api/event":
		var ev PetEvent
		if b.decodeReq(w, r, &ev) {
			ctrl.ReceiveEvent(ev)
			writeOKFlag(w)
		}
	case r.Method == http.MethodPost && p == "/api/companion/dismiss":
		var req struct{ Revision uint64 }
		if b.decodeOptionalReq(w, r, &req) {
			writeOKMap(w, jsonMap{"companion": ctrl.DismissCompanionAttention(req.Revision)})
		}
	case r.Method == http.MethodPost && p == "/api/companion/test-attention":
		var req struct{ Client, AlertLevel, Text string }
		if b.decodeOptionalReq(w, r, &req) {
			writeOKMap(w, jsonMap{"companion": ctrl.TriggerTestAttention(req.Client, req.AlertLevel, req.Text)})
		}
	case r.Method == http.MethodPost && p == "/api/reset-position":
		ctrl.ResetCornerPosition()
		writeOKFlag(w)
	case r.Method == http.MethodPost && p == "/api/quit":
		writeOKFlag(w)
		go func() { time.Sleep(120 * time.Millisecond); ctrl.QuitApplication() }()
	case r.Method == http.MethodGet && (p == "/" || p == "/workshop" || strings.HasPrefix(p, "/workshop/")):
		rel := "index.html"
		if strings.HasPrefix(p, "/workshop/") && p != "/workshop/" {
			rel = strings.TrimPrefix(p, "/workshop/")
		}
		if data, ok := ctrl.Store().ReadWorkshopBytes(rel); ok {
			writeBytes(w, http.StatusOK, contentTypeForPath(rel), data)
		} else {
			writeNotFound(w, "工坊资源不存在")
		}
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/templates/"):
		b.servePackAsset(w, strings.TrimPrefix(p, "/templates/"), true)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/local-packs/"):
		b.servePackAsset(w, strings.TrimPrefix(p, "/local-packs/"), false)
	default:
		writeNotFound(w, "接口不存在")
	}
}

func (b *BridgeServer) servePackAsset(w http.ResponseWriter, rest string, isTemplate bool) {
	packID, rel, ok := strings.Cut(rest, "/")
	if !ok || packID == "" {
		writeBadReq(w, "非法资源路径")
		return
	}
	if !IsValidIdentifier(packID) || !isSafeRelSubpath(rel) {
		writeForbidden(w, "非法分组或文件路径")
		return
	}
	if isTemplate {
		if d, ok := b.controller.Store().ReadTemplateBytes(packID, rel); ok {
			writeBytes(w, http.StatusOK, contentTypeForPath(rel), d)
		} else {
			writeNotFound(w, "模板资源不存在")
		}
		return
	}
	p, ok := ResolveSafeChild(filepath.Join(b.controller.Store().PacksDir, packID), rel)
	if !ok {
		writeForbidden(w, "非法文件路径")
		return
	}
	if d, err := os.ReadFile(p); err == nil {
		writeBytes(w, http.StatusOK, contentTypeForPath(rel), d)
	} else {
		writeNotFound(w, "猫包资源不存在")
	}
}

func fileExistsRegular(p string) bool {
	st, err := os.Stat(trimStr(p))
	return trimStr(p) != "" && err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(trimStr(p))
	return trimStr(p) != "" && err == nil && st.IsDir()
}

func startAndReap(name string, args ...string) bool {
	cmd := exec.Command(name, args...)
	configureBackgroundCmd(cmd)
	if cmd.Start() != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}

func openOSCommand(winCmd, arg string, winPrefix ...string) bool {
	if runtime.GOOS == "windows" {
		return startAndReap(winCmd, append(winPrefix, arg)...)
	}
	if runtime.GOOS == "darwin" {
		return startAndReap("open", arg)
	}
	return startAndReap("xdg-open", arg)
}

func openURLInBrowser(targetURL string) bool {
	u := trimStr(targetURL)
	return u != "" && openOSCommand("rundll32", u, "url.dll,FileProtocolHandler")
}

func openSystemTarget(target string) bool {
	t := trimStr(target)
	if t == "" {
		return false
	}
	if low := strings.ToLower(t); strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
		return openURLInBrowser(t)
	}
	absDir, err := filepath.Abs(t)
	if err != nil || absDir == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		absDir = strings.ReplaceAll(filepath.Clean(absDir), "/", `\`)
	}
	return openOSCommand("explorer.exe", absDir)
}

func wakeExistingInstanceWithClient(baseURL string, client *http.Client) bool {
	if client == nil {
		client = &http.Client{Timeout: 350 * time.Millisecond}
	}
	base := strings.TrimRight(trimStr(baseURL), "/")
	if base == "" {
		return false
	}
	resp, err := client.Get(base + "/health")
	if err != nil {
		return false
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	var hr HealthResponse
	if rerr != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(body, &hr) != nil || !hr.OK || hr.Engine != EngineName || hr.Headless {
		return false
	}
	if req, err := http.NewRequest(http.MethodPost, base+"/api/settings", bytes.NewBufferString(`{"petHidden":false}`)); err == nil {
		req.Header.Set("Content-Type", "application/json")
		if r2, derr := client.Do(req); derr == nil {
			_ = r2.Body.Close()
		}
	}
	return true
}

func WakeExistingInstanceIfRunning(port int) bool {
	return wakeExistingInstanceWithClient(fmt.Sprintf("http://127.0.0.1:%d", port), nil)
}

func (b *BridgeServer) handleAgentsAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	env := DefaultAgentEnv("", b.port)
	if b.agentEnv != nil {
		env = b.agentEnv.normalized()
	} else if b.controller != nil && b.controller.Store() != nil {
		env = DefaultAgentEnv(b.controller.Store().HomeDir, b.port)
	}
	if r.Method == http.MethodGet && p == "/api/agents/status" {
		writeOK(w, env.Status())
		return true
	}
	if r.Method != http.MethodPost || (p != "/api/agents/connect" && p != "/api/agents/disconnect") {
		return false
	}
	var req AgentActionRequest
	if !b.decodeReq(w, r, &req) {
		return true
	}
	var (
		bak, msg string
		err      error
	)
	if p == "/api/agents/connect" {
		bak, msg, err = env.Connect(req.Client, req.Force)
	} else {
		bak, msg, err = env.Disconnect(req.Client)
	}
	if err != nil {
		if conflict, ok := err.(*AgentConflictError); ok {
			writeJSON(w, http.StatusConflict, jsonMap{
				"ok": false, "code": "MAGPIE_MANAGED", "error": conflict.Msg, "snippet": conflict.Snippet, "client": conflict.Client,
			})
		} else {
			writeBadReq(w, err.Error())
		}
		return true
	}
	writeOKMap(w, jsonMap{"client": lowerTrim(req.Client), "backupPath": bak, "message": msg})
	return true
}
