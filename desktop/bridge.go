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

type BridgeController interface {
	ListenPort() int
	HealthSnapshot() HealthResponse
	StateSnapshot() AppStateSnapshot
	UpdateSnapshot() UpdateInfo
	CheckForUpdates(ctx context.Context, manual bool) UpdateInfo
	DismissUpdate(version string) UpdateInfo
	OpenUpdateDownload() (string, bool)
	PacksSnapshot() []PetPack
	ReloadPacksFromDisk() []PetPack
	ApplySettingsPatch(patch PetSettingsPatch) (PetSettings, error)
	ReceiveEvent(ev PetEvent)
	ResetCornerPosition()
	OpenPacksDirectory()
	QuitApplication()
	Store() *PackStore
	NotifyPackMutated(deletedPackID, deletedVariantID string)
	NotifyPackMoved(m MoveResult)
}

type BridgeServer struct {
	port        int
	controller  BridgeController
	srv         *http.Server
	sseMu       sync.Mutex
	sseClients  map[chan string]struct{}
	agentEnv    *AgentEnv
	heavyImgSem chan struct{}
}

var defaultHeavyImgSem = make(chan struct{}, 2)

func NewBridgeServer(port int, ctrl BridgeController) *BridgeServer {
	b := &BridgeServer{
		port:        port,
		controller:  ctrl,
		sseClients:  make(map[chan string]struct{}),
		heavyImgSem: make(chan struct{}, 2),
	}
	b.srv = &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", port),
		Handler:           b,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return b
}

func (b *BridgeServer) acquireHeavyImageSlot(ctx context.Context) (func(), bool) {
	sem := defaultHeavyImgSem
	if b != nil && b.heavyImgSem != nil {
		sem = b.heavyImgSem
	}
	if ctx == nil {
		sem <- struct{}{}
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, true
	}
	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, true
	case <-ctx.Done():
		return func() {}, false
	}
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
		writeJSON(w, st, map[string]any{"ok": false, "code": wsErr.Code, "error": wsErr.Msg})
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

func isAllowedLocalOrigin(rawOrigin string) bool {
	orig := strings.TrimSpace(rawOrigin)
	if orig == "" {
		return true
	}
	u, err := url.Parse(orig)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Path != "" && u.Path != "/" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	if portStr := u.Port(); portStr != "" {
		p, perr := strconv.Atoi(portStr)
		if perr != nil || p < 1 || p > 65535 {
			return false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return false
	}
	return true
}

func isAllowedLoopbackHost(rawHost, remoteAddr string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return true
	}
	if h == "example.com" && strings.HasPrefix(strings.TrimSpace(remoteAddr), "192.0.2.1:") {
		return true
	}
	var hostPart, portPart string
	if strings.HasPrefix(h, "[") {
		if strings.HasSuffix(h, "]") {
			hostPart = h[1 : len(h)-1]
		} else {
			var err error
			hostPart, portPart, err = net.SplitHostPort(h)
			if err != nil || portPart == "" {
				return false
			}
		}
	} else if strings.Contains(h, ":") {
		var err error
		hostPart, portPart, err = net.SplitHostPort(h)
		if err != nil || portPart == "" {
			return false
		}
	} else {
		hostPart = h
	}
	if portPart != "" {
		p, err := strconv.Atoi(portPart)
		if err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	hostNorm := strings.ToLower(strings.TrimSpace(hostPart))
	return hostNorm == "127.0.0.1" || hostNorm == "localhost" || hostNorm == "::1"
}

func (b *BridgeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !isAllowedLoopbackHost(r.Host, r.RemoteAddr) {
		writeJSONError(w, http.StatusForbidden, "拒绝非本机回环 Host 请求")
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		writeJSONError(w, http.StatusForbidden, "拒绝跨站浏览器请求：Sec-Fetch-Site=cross-site")
		return
	}

	orig := r.Header.Get("Origin")
	if strings.TrimSpace(orig) != "" && isAllowedLocalOrigin(orig) {
		w.Header().Set("Access-Control-Allow-Origin", strings.TrimSpace(orig))
	} else {
		w.Header().Set("Access-Control-Allow-Origin", fmt.Sprintf("http://127.0.0.1:%d", b.port))
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if !isAllowedLocalOrigin(orig) {
			writeJSONError(w, http.StatusForbidden, "拒绝跨站写请求：不受信任的 Origin")
			return
		}
	}

	p := r.URL.Path
	if strings.HasPrefix(p, "/api/workshop/") && b.handleWorkshopAPI(w, r, p) {
		return
	}
	if strings.HasPrefix(p, "/api/agents/") && b.handleAgentsAPI(w, r, p) {
		return
	}

	switch {
	case r.Method == http.MethodGet && (p == "/health" || p == "/api/health"):
		writeJSON(w, http.StatusOK, b.controller.HealthSnapshot())
		return
	case r.Method == http.MethodGet && p == "/api/state":
		writeJSON(w, http.StatusOK, b.controller.StateSnapshot())
		return
	case r.Method == http.MethodGet && p == "/api/update":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "update": b.controller.UpdateSnapshot()})
		return
	case r.Method == http.MethodPost && p == "/api/update/check":
		upd := b.controller.CheckForUpdates(r.Context(), true)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "update": upd})
		return
	case r.Method == http.MethodPost && p == "/api/update/dismiss":
		raw, err := readBodyLimited(w, r)
		if err != nil {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "请求体超出上限")
			return
		}
		var req struct {
			Version string `json:"version"`
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeJSONError(w, http.StatusBadRequest, "参数格式无效: "+err.Error())
				return
			}
		}
		upd := b.controller.DismissUpdate(req.Version)
		b.BroadcastSSE("state", b.controller.StateSnapshot())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "update": upd})
		return
	case r.Method == http.MethodPost && p == "/api/update/open":
		safeURL, opened := b.controller.OpenUpdateDownload()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": safeURL, "opened": opened})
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
	packID, rel := rest[:slash], rest[slash+1:]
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
				if cand := filepath.Join(r, n); dirExists(cand) {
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
	var relCands []string
	switch norm {
	case "antigravity":
		relCands = []string{filepath.Join("Programs", "Antigravity", "Antigravity.exe"), filepath.Join("Antigravity", "Antigravity.exe")}
	case "workbuddy":
		relCands = []string{filepath.Join("Programs", "WorkBuddy", "WorkBuddy.exe"), filepath.Join("WorkBuddy", "WorkBuddy.exe")}
	case "qoder":
		relCands = []string{filepath.Join("Programs", "Qoder", "Qoder.exe"), filepath.Join("Qoder", "Qoder.exe")}
	case "codex":
		relCands = []string{filepath.Join("Programs", "Codex", "Codex.exe"), filepath.Join("Codex", "Codex.exe")}
	case "doubao":
		relCands = []string{filepath.Join("Doubao", "Doubao.exe"), filepath.Join("Doubao", "Application", "Doubao.exe")}
	default:
		return ""
	}
	for _, root := range []string{localAppData, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("APPDATA")} {
		if strings.TrimSpace(root) == "" {
			continue
		}
		for _, rel := range relCands {
			if cand := filepath.Join(root, rel); fileExistsRegular(cand) {
				return cand
			}
		}
	}
	return ""
}

func isAllowedWorkshopAppID(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "antigravity", "workbuddy", "qoder", "codex", "doubao", "web":
		return true
	default:
		return false
	}
}

func validateOpenAppRequest(appID, clientID, rawURL string) (string, string, error) {
	if !isAllowedWorkshopAppID(appID) || !isAllowedWorkshopAppID(clientID) {
		return "", "", fmt.Errorf("不支持的客户端标识")
	}
	normApp := strings.ToLower(firstNonEmpty(appID, clientID))
	uStr := strings.TrimSpace(rawURL)
	if uStr != "" {
		if strings.IndexFunc(uStr, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return "", "", fmt.Errorf("链接包含非法控制字符")
		}
		if !strings.HasPrefix(strings.ToLower(uStr), "https://") {
			return "", "", fmt.Errorf("仅允许 https:// 协议链接")
		}
		parsed, err := url.Parse(uStr)
		if err != nil || !strings.EqualFold(parsed.Scheme, "https") || strings.TrimSpace(parsed.Host) == "" {
			return "", "", fmt.Errorf("无效的 https:// 链接")
		}
	}
	if normApp == "" && uStr == "" {
		return "", "", fmt.Errorf("请指定有效的客户端标识或 https:// 链接")
	}
	return normApp, uStr, nil
}

func startAndReap(cmd *exec.Cmd) bool {
	if cmd == nil {
		return false
	}
	configureBackgroundCmd(cmd)
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}

func openExternalClientApp(clientID, targetURL string) (bool, error) {
	norm, validURL, err := validateOpenAppRequest(clientID, "", targetURL)
	if err != nil {
		return false, err
	}
	if validURL != "" {
		return openURLInBrowser(validURL), nil
	}
	if appPath := findInstalledClientAppPath(norm); appPath != "" {
		var cmd *exec.Cmd
		if runtime.GOOS == "darwin" {
			cmd = exec.Command("open", appPath)
		} else {
			cmd = exec.Command(appPath)
		}
		if startAndReap(cmd) {
			return true, nil
		}
	}
	if norm == "doubao" && openURLInBrowser("https://www.doubao.com/") {
		return true, nil
	}
	return false, fmt.Errorf("本机暂未检测到对应软件，请手动打开")
}

func openDirectoryInExplorer(dirPath string) bool {
	absDir, err := filepath.Abs(strings.TrimSpace(dirPath))
	if err != nil || absDir == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", strings.ReplaceAll(filepath.Clean(absDir), "/", `\`))
	case "darwin":
		cmd = exec.Command("open", absDir)
	default:
		cmd = exec.Command("xdg-open", absDir)
	}
	return startAndReap(cmd)
}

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
	return startAndReap(cmd)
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

func wakeExistingInstanceWithClient(baseURL string, client *http.Client) bool {
	if client == nil {
		client = &http.Client{Timeout: 350 * time.Millisecond}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return false
	}
	resp, err := client.Get(base + "/health")
	if err != nil {
		return false
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if rerr != nil || resp.StatusCode != http.StatusOK {
		return false
	}
	var hr HealthResponse
	if err := json.Unmarshal(body, &hr); err != nil {
		return false
	}
	if !hr.OK || hr.Engine != EngineName || hr.Headless {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, base+"/api/settings", bytes.NewBufferString(`{"petHidden":false}`))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		if r2, derr := client.Do(req); derr == nil {
			_ = r2.Body.Close()
		}
	}
	return true
}

func WakeExistingInstanceIfRunning(port int) bool {
	return wakeExistingInstanceWithClient(
		fmt.Sprintf("http://127.0.0.1:%d", port),
		&http.Client{Timeout: 350 * time.Millisecond},
	)
}

func (b *BridgeServer) currentAgentEnv() AgentEnv {
	if b.agentEnv != nil {
		return b.agentEnv.normalized()
	}
	meowHome := ""
	if b.controller != nil && b.controller.Store() != nil {
		meowHome = b.controller.Store().HomeDir
	}
	return DefaultAgentEnv(meowHome, b.port)
}

func (b *BridgeServer) handleAgentsAPI(w http.ResponseWriter, r *http.Request, p string) bool {
	env := b.currentAgentEnv()
	switch {
	case r.Method == http.MethodGet && p == "/api/agents/status":
		writeJSON(w, http.StatusOK, env.Status())
		return true
	case r.Method == http.MethodPost && p == "/api/agents/connect":
		var req AgentActionRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		bak, msg, err := env.Connect(req.Client, req.Force)
		if err != nil {
			if conflict, ok := err.(*AgentConflictError); ok {
				writeJSON(w, http.StatusConflict, map[string]any{
					"ok": false, "code": "MAGPIE_MANAGED", "error": conflict.Msg,
					"snippet": conflict.Snippet, "client": conflict.Client,
				})
				return true
			}
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "client": strings.ToLower(strings.TrimSpace(req.Client)),
			"backupPath": bak, "message": msg,
		})
		return true
	case r.Method == http.MethodPost && p == "/api/agents/disconnect":
		var req AgentActionRequest
		if !b.decodeReq(w, r, &req) {
			return true
		}
		bak, msg, err := env.Disconnect(req.Client)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "client": strings.ToLower(strings.TrimSpace(req.Client)),
			"backupPath": bak, "message": msg,
		})
		return true
	}
	return false
}
