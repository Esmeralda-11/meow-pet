package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type AppController struct {
	mu              sync.Mutex
	store           *PackStore
	updater         *UpdateManager
	port            int
	headless        bool
	startTime       time.Time
	settings        PetSettings
	status          string
	badge           string
	thinkingText    string
	speechText      string
	clientSource    string
	nextHydrationAt time.Time
	lastBedtimeDate string
	atlasCache      map[string]*SpriteAtlas
	bridge          *BridgeServer
	overlay         *OverlayHost
	quitCh          chan struct{}
	once            sync.Once
}

func NewAppController(port int, headless bool) *AppController {
	store := NewPackStore()
	st := store.LoadSettings()
	if packs := store.Packs(); len(packs) > 0 {
		found := false
		for _, p := range packs {
			if p.ID == st.PackID {
				for _, v := range p.Variants {
					if v.ID == st.VariantID {
						found = true
						break
					}
				}
			}
		}
		if !found {
			st.PackID, st.VariantID = packs[0].ID, packs[0].DefaultVariant
			if st.VariantID == "" && len(packs[0].Variants) > 0 {
				st.VariantID = packs[0].Variants[0].ID
			}
		}
	}
	if !headless && st.PetHidden {
		st.PetHidden = false
		_ = store.SaveSettings(st)
	}
	now := time.Now()
	ctrl := &AppController{
		store: store, updater: NewUpdateManager(store.HomeDir), port: port, headless: headless, startTime: now,
		settings: st, status: "IDLE", badge: "待命", clientSource: "standalone",
		atlasCache: make(map[string]*SpriteAtlas), quitCh: make(chan struct{}),
	}
	ctrl.resetHydrationTimerLocked(now)
	ctrl.bridge = NewBridgeServer(port, ctrl)
	if !headless {
		ctrl.overlay = NewOverlayHost(ctrl)
	}
	go ctrl.runCareReminderLoop()
	if !headless && strings.TrimSpace(os.Getenv("MEOW_DISABLE_UPDATE_CHECK")) != "1" {
		go ctrl.runAutoUpdateLoop()
	}
	return ctrl
}

func (c *AppController) resetHydrationTimerLocked(now time.Time) {
	if c.settings.HydrationMinutes > 0 {
		c.nextHydrationAt = now.Add(time.Duration(c.settings.HydrationMinutes) * time.Minute)
	} else {
		c.nextHydrationAt = time.Time{}
	}
}

func (c *AppController) runCareReminderLoop() {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-c.quitCh:
			return
		case now := <-tk.C:
			c.CheckCareReminders(now)
		}
	}
}

func (c *AppController) CheckCareReminders(now time.Time) string {
	c.mu.Lock()
	var msg string
	if c.settings.HydrationMinutes > 0 && !c.nextHydrationAt.IsZero() && !now.Before(c.nextHydrationAt) {
		msg = "喵～已经专注挺久啦，起来喝口温水、眨眨眼睛休息一下吧！"
		c.nextHydrationAt = now.Add(time.Duration(c.settings.HydrationMinutes) * time.Minute)
	} else if c.settings.BedtimeHour >= 0 && c.settings.BedtimeHour <= 23 && now.Hour() == c.settings.BedtimeHour {
		if today := now.Format("2006-01-02"); c.lastBedtimeDate != today {
			c.lastBedtimeDate, msg = today, "夜深啦喵～早点保存进度去休息吧，明天我再陪你继续！"
		}
	}
	if msg != "" {
		c.speechText = msg
	}
	c.mu.Unlock()
	if msg != "" {
		c.syncOverlay()
		if c.bridge != nil {
			c.bridge.BroadcastSSE("state", c.StateSnapshot())
		}
	}
	return msg
}

func (c *AppController) ListenPort() int          { return c.port }
func (c *AppController) Store() *PackStore        { return c.store }
func (c *AppController) PacksSnapshot() []PetPack { return c.store.Packs() }

func (c *AppController) HealthSnapshot() HealthResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	return HealthResponse{
		OK: true, Engine: EngineName, Version: AppVersion, PID: os.Getpid(), Port: c.port,
		ClientSource: c.clientSource, PetHidden: c.settings.PetHidden, Headless: c.headless,
		UptimeSec: maxInt(0, int(time.Since(c.startTime).Seconds())),
	}
}

func (c *AppController) runAutoUpdateLoop() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-c.quitCh
		cancel()
	}()
	timer := time.NewTimer(5 * time.Second)
	select {
	case <-c.quitCh:
		timer.Stop()
		return
	case <-timer.C:
		c.CheckForUpdates(ctx, false)
	}
	tk := time.NewTicker(UpdateCheckCooldown)
	defer tk.Stop()
	for {
		select {
		case <-c.quitCh:
			return
		case <-tk.C:
			c.CheckForUpdates(ctx, false)
		}
	}
}

func (c *AppController) UpdateSnapshot() UpdateInfo {
	if c.updater == nil {
		return UpdateInfo{CurrentVersion: firstNonEmpty(NormalizeVersionString(AppVersion), AppVersion), Status: "idle"}
	}
	return c.updater.Snapshot()
}

func (c *AppController) CheckForUpdates(ctx context.Context, manual bool) UpdateInfo {
	if c.updater == nil {
		return UpdateInfo{CurrentVersion: firstNonEmpty(NormalizeVersionString(AppVersion), AppVersion), Status: "idle"}
	}
	info, notifyVer := c.updater.Check(ctx, manual)
	if notifyVer != "" {
		c.mu.Lock()
		if c.settings.ShowSpeechBubble {
			c.speechText = "喵～发现 MeowPet v" + notifyVer + " 新版本啦，在工坊设置里可一键下载"
		}
		c.mu.Unlock()
	}
	c.syncOverlay()
	if !manual && c.bridge != nil {
		c.bridge.BroadcastSSE("state", c.StateSnapshot())
	}
	return info
}

func (c *AppController) DismissUpdate(version string) UpdateInfo {
	if c.updater == nil {
		return UpdateInfo{CurrentVersion: firstNonEmpty(NormalizeVersionString(AppVersion), AppVersion), Status: "idle"}
	}
	info := c.updater.Dismiss(version)
	c.syncOverlay()
	return info
}

func (c *AppController) SafeUpdateDownloadURL() string {
	if c.updater == nil {
		return OfficialReleasesPageURL
	}
	return c.updater.SafeDownloadURL()
}

func (c *AppController) OpenUpdateDownload() (string, bool) {
	target := c.SafeUpdateDownloadURL()
	if strings.TrimSpace(os.Getenv("MEOW_PET_NO_OPEN")) == "1" {
		return target, true
	}
	return target, openURLInBrowser(target)
}

func (c *AppController) StateSnapshot() AppStateSnapshot {
	packs := c.store.Packs()
	upd := c.UpdateSnapshot()
	c.mu.Lock()
	defer c.mu.Unlock()
	var active *PetPack
	for i := range packs {
		if packs[i].ID == c.settings.PackID {
			cp := packs[i]
			active = &cp
			break
		}
	}
	if active == nil && len(packs) > 0 {
		cp := packs[0]
		active = &cp
	}
	return AppStateSnapshot{
		OK: true, Version: firstNonEmpty(NormalizeVersionString(AppVersion), AppVersion), Update: &upd,
		Settings: c.settings, Packs: packs, ActivePack: active,
		Status: c.status, Badge: c.badge, ThinkingText: c.thinkingText, SpeechText: c.speechText,
		ClientSource: c.clientSource,
	}
}

func (c *AppController) RenderState() RenderSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return RenderSnapshot{
		Settings: c.settings, Status: c.status, Badge: c.badge,
		ThinkingText: c.thinkingText, SpeechText: c.speechText,
	}
}

func (c *AppController) CachedAtlasIDs() map[uint64]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make(map[uint64]bool, len(c.atlasCache))
	for _, a := range c.atlasCache {
		if a != nil && a.AtlasID > 0 {
			ids[a.AtlasID] = true
		}
	}
	return ids
}

func (c *AppController) ReloadPacksFromDisk() []PetPack {
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	c.mu.Unlock()
	packs := c.store.ReloadPacks()
	c.syncOverlay()
	return packs
}

func (c *AppController) ApplySettingsPatch(patch PetSettingsPatch) (PetSettings, error) {
	c.mu.Lock()
	prevHyd, next := c.settings.HydrationMinutes, c.settings
	patch.Apply(&next)
	c.settings = next
	if next.HydrationMinutes != prevHyd {
		c.resetHydrationTimerLocked(time.Now())
	}
	c.mu.Unlock()
	if err := c.store.SaveSettings(next); err != nil {
		return next, err
	}
	c.syncOverlay()
	return next, nil
}

func (c *AppController) HandleEvent(ev PetEvent) {
	c.ReceiveEvent(ev)
}

func (c *AppController) ReceiveEvent(ev PetEvent) {
	c.mu.Lock()
	if s := strings.TrimSpace(ev.Source); s != "" {
		c.clientSource = s
	}
	if s := strings.TrimSpace(ev.Status); s != "" {
		c.status = normalizeStatus(s)
		if b := strings.TrimSpace(ev.Badge); b != "" {
			c.badge = b
		} else {
			c.badge = defaultBadgeForStatus(c.status)
		}
	} else if b := strings.TrimSpace(ev.Badge); b != "" {
		c.badge = b
	}
	if ev.ThinkingText != "" {
		c.thinkingText = strings.TrimSpace(ev.ThinkingText)
	}
	if s := strings.TrimSpace(ev.Text); s != "" {
		c.speechText = s
	}
	c.mu.Unlock()
	c.syncOverlay()
}

func (c *AppController) ResetCornerPosition() {
	if c.overlay != nil {
		c.overlay.RequestResetPosition()
	}
}
func (c *AppController) OpenPacksDirectory() { openSystemTarget(c.store.PacksDir) }

func (c *AppController) NotifyPackMoved(m MoveResult) {
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	changed := false
	if c.settings.PackID == m.FromPackID && c.settings.VariantID == m.FromVariantID {
		c.settings.PackID, c.settings.VariantID, changed = m.ToPackID, m.ToVariantID, true
	}
	st := c.settings
	c.mu.Unlock()
	if changed {
		_ = c.store.SaveSettings(st)
	}
	c.syncOverlay()
}

func (c *AppController) NotifyPackMutated(deletedPackID, deletedVariantID string) {
	packs := c.store.ReloadPacks()
	c.mu.Lock()
	c.atlasCache = make(map[string]*SpriteAtlas)
	needFallback := deletedPackID != "" && deletedPackID == c.settings.PackID && (deletedVariantID == "" || deletedVariantID == c.settings.VariantID)
	if !needFallback {
		found := false
		for _, p := range packs {
			if p.ID == c.settings.PackID {
				for _, v := range p.Variants {
					if v.ID == c.settings.VariantID {
						found = true
						break
					}
				}
			}
		}
		needFallback = !found
	}
	if needFallback && len(packs) > 0 {
		p, v, _ := c.store.ResolveVariant(packs[0].ID, packs[0].DefaultVariant)
		c.settings.PackID, c.settings.VariantID = p.ID, v.ID
	}
	st := c.settings
	c.mu.Unlock()
	if needFallback {
		_ = c.store.SaveSettings(st)
	}
	c.syncOverlay()
}

func (c *AppController) LoadAtlas(packID, variantID string) *SpriteAtlas {
	key := packID + "/" + variantID
	c.mu.Lock()
	if cached, ok := c.atlasCache[key]; ok {
		c.mu.Unlock()
		return cached
	}
	c.mu.Unlock()
	_, v, raw := c.store.ResolveVariant(packID, variantID)
	atlas := NewSpriteAtlas(v, raw)
	c.mu.Lock()
	if len(c.atlasCache) > 12 {
		c.atlasCache = make(map[string]*SpriteAtlas)
	}
	c.atlasCache[key] = atlas
	c.mu.Unlock()
	return atlas
}

func (c *AppController) syncOverlay() {
	if c.overlay != nil {
		c.overlay.RequestSync()
	}
}

func (c *AppController) QuitApplication() {
	c.once.Do(func() {
		close(c.quitCh)
		if c.bridge != nil {
			c.bridge.Stop()
		}
		if c.overlay != nil {
			c.overlay.Stop()
		}
	})
}

func resolveListenPort() int {
	if raw := strings.TrimSpace(os.Getenv("MEOW_PET_PORT")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 1024 && n < 65536 {
			return n
		}
	}
	return DefaultPort
}

func init() { runtime.LockOSThread() }

func main() {
	port := resolveListenPort()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp":
			os.Exit(RunMCPServer(os.Stdin, os.Stdout, port))
		case "hook":
			os.Exit(RunHookCLI(os.Args[2:], os.Stdin, port))
		case "version", "--version", "-v":
			fmt.Printf("MeowPet %s (%s)\n", AppVersion, EngineName)
			return
		}
	}
	for _, arg := range os.Args[1:] {
		if arg == "--version" || arg == "-v" {
			fmt.Printf("MeowPet %s (%s)\n", AppVersion, EngineName)
			return
		}
	}
	headless := strings.TrimSpace(os.Getenv("MEOW_HEADLESS")) == "1"
	if !headless && WakeExistingInstanceIfRunning(port) {
		return
	}
	ctrl := NewAppController(port, headless)
	if err := ctrl.bridge.Start(); err != nil {
		if !headless && WakeExistingInstanceIfRunning(port) {
			return
		}
		if headless {
			fmt.Fprintf(os.Stderr, "MeowPet 启动本地服务失败 (127.0.0.1:%d): %v\n", port, err)
		} else {
			notifyStartupError(
				"MeowPet 启动失败",
				fmt.Sprintf("无法绑定本地服务端口 127.0.0.1:%d，可能已被其他程序占用。\n请关闭占用该端口的程序，或设置环境变量 MEOW_PET_PORT 后重试。\n\n详细原因：%v", port, err),
			)
		}
		os.Exit(1)
	}
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() { <-sigCh; ctrl.QuitApplication() }()
	if headless {
		<-ctrl.quitCh
		return
	}
	if err := ctrl.overlay.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "MeowPet 桌面悬浮窗运行失败: %v\n", err)
		os.Exit(1)
	}
}
