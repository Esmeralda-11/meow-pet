import AppKit
import Foundation

// MARK: - AppController (Main Coordinator + BridgeDelegate)

final class AppController: NSObject, NSApplicationDelegate, BridgeDelegate {
    private let packStore = PackStore()
    private let clientMonitor = ClientMonitor()
    private let approvalPanel = ApprovalAlertPanel()
    private let statusBar = StatusBarController()
    private var hotKeyMonitor: HotKeyMonitor?
    private var server: LocalBridgeServer?

    private let startTime = Date()
    private let headless = ProcessInfo.processInfo.environment["MEOW_HEADLESS"] == "1"
    private(set) var listenPort: Int

    private var settings: PetSettings
    private var currentStatus = "IDLE"
    private var currentBadge: String? = "待机"
    private var currentThinkingText: String?
    private var currentSpeechText: String?
    private var clientSource = "standalone"
    private var telemetry = TelemetryInfo()
    private var subagents: [SubagentItem] = []
    private var pendingApprovals: [ApprovalRequest] = []
    private var approvalCallbacks: [String: (String, Bool) -> Void] = [:]
    private var approvalTimers: [String: DispatchWorkItem] = [:]

    private var stageWindow: PetStageWindow?
    private var atlasCache: [String: SpriteAtlas] = [:]
    private var avatarCache: [String: NSImage] = [:]

    override init() {
        let envPort = Int(ProcessInfo.processInfo.environment["MEOW_PET_PORT"] ?? "") ?? Int(MeowConstants.defaultPort)
        self.listenPort = max(1024, min(65535, envPort))
        self.settings = packStore.loadSettings()
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        if !headless {
            NSApp.setActivationPolicy(.accessory)
        }
        setupBridgeAndMonitors()
        if !headless {
            DispatchQueue.main.async { [weak self] in
                self?.setupUI()
            }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        shutdownAll()
    }

    private func setupBridgeAndMonitors() {
        let srv = LocalBridgeServer(port: UInt16(listenPort), delegate: self)
        do {
            try srv.start()
            self.server = srv
        } catch {
            fputs("[meow-pet] HTTP bridge start failed: \(error.localizedDescription)\n", stderr)
            NSApp.terminate(nil)
            return
        }

        approvalPanel.onDecision = { [weak self] id, decision in
            _ = self?.respondApproval(id: id, decision: decision)
        }

        clientMonitor.onTelemetry = { [weak self] src, patch in
            guard let self else { return }
            self.clientSource = src
            patch.apply(to: &self.telemetry)
            self.stageWindow?.updateTelemetry(self.telemetry)
        }
        clientMonitor.onActivityEvent = { [weak self] ev in
            guard let self else { return }
            self.clientSource = ev.source
            self.currentStatus = ev.status
            self.currentBadge = ev.badge
            self.currentThinkingText = ev.thinkingText
            if let s = ev.speechText { self.currentSpeechText = s }
            self.stageWindow?.updateActivity(ev)
        }
        clientMonitor.onSubagents = { [weak self] list in
            self?.syncSubagents(list)
        }
        clientMonitor.updateState(petHidden: settings.petHidden || headless, clientFilter: settings.clientFilter)
    }

    private func setupUI() {
        let atlas = loadAtlas(packId: settings.packId, variantId: settings.variantId)
        let avatar = loadAvatarImage(packId: settings.packId, variantId: settings.variantId)
        let stage = PetStageWindow(
            atlas: atlas,
            settings: settings,
            avatarImage: avatar,
            menuProvider: { [weak self] in self?.buildMenu() ?? NSMenu() }
        )
        stage.updateTelemetry(telemetry)
        self.stageWindow = stage

        statusBar.menuBuilder = { [weak self] in self?.buildMenu() ?? NSMenu() }
        refreshTray()

        hotKeyMonitor = HotKeyMonitor { [weak self] in
            guard let self else { return }
            var patch = PetSettingsPatch()
            patch.clickThroughLocked = !self.settings.clickThroughLocked
            _ = try? self.applySettingsPatch(patch)
        }
    }

    private func loadAtlas(packId: String, variantId: String) -> SpriteAtlas {
        let (p, v, url) = packStore.resolveVariant(packId: packId, variantId: variantId)
        let key = "\(p.id)::\(v.id)::\(url?.path ?? "")"
        if let cached = atlasCache[key] { return cached }
        let atlas = SpriteAtlas(variant: v, assetURL: url)
        atlasCache[key] = atlas
        return atlas
    }

    private func loadAvatarImage(packId: String, variantId: String) -> NSImage {
        let (p, v, _) = packStore.resolveVariant(packId: packId, variantId: variantId)
        let key = "\(p.id)::\(v.id)"
        if let cached = avatarCache[key] { return cached }
        let thumbURL = v.thumb.flatMap {
            packStore.resolveSafeAssetURL(isTemplate: p.isTemplate == true, packId: p.id, relativePath: $0)
        }
        let icon = loadAtlas(packId: p.id, variantId: v.id).makeTrayIcon(pointSize: 22, thumbURL: thumbURL)
        avatarCache[key] = icon
        return icon
    }

    private func refreshTray() {
        guard !headless else { return }
        let (p, v, _) = packStore.resolveVariant(packId: settings.packId, variantId: settings.variantId)
        let icon = loadAvatarImage(packId: p.id, variantId: v.id)
        let hiddenTag = settings.petHidden ? " · 已隐藏" : ""
        let lockTag = settings.clickThroughLocked ? " · 穿透锁定" : ""
        statusBar.update(
            trayHidden: settings.trayHidden,
            icon: icon,
            tooltip: "喵宠 · \(p.name) · \(v.name)\(hiddenTag)\(lockTag)"
        )
    }

    private func syncSubagents(_ nextList: [SubagentItem]) {
        self.subagents = nextList
        guard !headless, let stage = stageWindow else { return }

        // Prefer unused variants from the active pack so every subagent looks like a distinct cat!
        let activePack = packStore.packs.first(where: { $0.id == settings.packId }) ?? packStore.packs.first
        let pool: [(String, PetVariant)] = {
            if let ap = activePack, !ap.variants.isEmpty {
                let others = ap.variants.filter { $0.id != settings.variantId }.map { (ap.id, $0) }
                let mainPair = ap.variants.filter { $0.id == settings.variantId }.map { (ap.id, $0) }
                return others + mainPair
            }
            return packStore.packs.flatMap { p in p.variants.map { (p.id, $0) } }
        }()

        stage.syncSubagents(nextList) { [weak self] idx, item in
            guard let self else {
                let fallback = SpriteAtlas(variant: PetVariant(id: "dahei", name: "大黑", color: "#8B7BF7", thumb: nil, asset: "", layout: "single-image", frameWidth: 192, frameHeight: 208, cols: 1, rows: 1, asymmetric: false, thumbUrl: nil, assetUrl: nil), assetURL: nil)
                return (fallback, "#8B7BF7")
            }
            if let pid = item.packId, let vid = item.variantId {
                let (_, v, _) = self.packStore.resolveVariant(packId: pid, variantId: vid)
                return (self.loadAtlas(packId: pid, variantId: vid), v.color)
            }
            if !pool.isEmpty {
                let chosen = pool[idx % pool.count]
                return (self.loadAtlas(packId: chosen.0, variantId: chosen.1.id), chosen.1.color)
            }
            return (self.loadAtlas(packId: self.settings.packId, variantId: self.settings.variantId), "#8B7BF7")
        }
    }

    // MARK: - Complete Native Tray & Right-Click Menu (Full Parity)

    private func buildMenu() -> NSMenu {
        let menu = NSMenu(title: "喵宠 MeowPet")

        // 1. 高频控场
        let hidePet = NSMenuItem(title: "隐藏桌宠", action: #selector(menuToggleHidePet), keyEquivalent: "")
        hidePet.state = settings.petHidden ? .on : .off
        hidePet.target = self
        menu.addItem(hidePet)

        let resetPos = NSMenuItem(title: "回到右下角", action: #selector(menuResetPosition), keyEquivalent: "")
        resetPos.target = self
        menu.addItem(resetPos)

        let lockItem = NSMenuItem(title: "穿透锁定 (⌥⇧W)", action: #selector(menuToggleClickLock), keyEquivalent: "")
        lockItem.state = settings.clickThroughLocked ? .on : .off
        lockItem.target = self
        menu.addItem(lockItem)

        menu.addItem(.separator())

        // 2. 形象与成员切换
        let packRoot = NSMenuItem(title: "形象", action: nil, keyEquivalent: "")
        let packSub = NSMenu(title: "形象")
        for p in packStore.packs {
            let tag = (p.isTemplate == true) ? " [模板]" : ""
            let it = NSMenuItem(title: "\(p.slotLabel ?? p.name)\(tag)", action: #selector(menuSelectPack(_:)), keyEquivalent: "")
            it.target = self
            it.representedObject = p.id
            it.state = (settings.packId == p.id) ? .on : .off
            packSub.addItem(it)
        }
        packRoot.submenu = packSub
        menu.addItem(packRoot)

        let activePack = packStore.packs.first(where: { $0.id == settings.packId }) ?? packStore.packs.first
        let memberRoot = NSMenuItem(title: "成员", action: nil, keyEquivalent: "")
        let memberSub = NSMenu(title: "成员")
        for v in activePack?.variants ?? [] {
            let it = NSMenuItem(title: v.name, action: #selector(menuSelectCat(_:)), keyEquivalent: "")
            it.target = self
            it.representedObject = [activePack?.id ?? settings.packId, v.id]
            it.state = (settings.variantId == v.id) ? .on : .off
            memberSub.addItem(it)
        }
        memberRoot.submenu = memberSub
        menu.addItem(memberRoot)

        menu.addItem(.separator())

        // 3. 表现、尺寸与头顶信息
        let tempRoot = NSMenuItem(title: "模式", action: nil, keyEquivalent: "")
        let tempSub = NSMenu(title: "模式")
        for (id, label) in [("lively", "活泼"), ("daily", "日常"), ("quiet", "内敛")] {
            let it = NSMenuItem(title: label, action: #selector(menuSelectTemperament(_:)), keyEquivalent: "")
            it.target = self; it.representedObject = id
            it.state = settings.temperament == id ? .on : .off
            tempSub.addItem(it)
        }
        tempRoot.submenu = tempSub
        menu.addItem(tempRoot)

        let mainScaleRoot = NSMenuItem(title: "主宠尺寸", action: nil, keyEquivalent: "")
        let mainScaleSub = NSMenu(title: "主宠尺寸")
        for (label, val) in [("大 (110%)", 1.10), ("中 (85%)", 0.85), ("小 (65%)", 0.65)] {
            let it = NSMenuItem(title: label, action: #selector(menuSelectMainScale(_:)), keyEquivalent: "")
            it.target = self; it.representedObject = val
            it.state = abs(settings.mainScale - val) < 0.03 ? .on : .off
            mainScaleSub.addItem(it)
        }
        mainScaleRoot.submenu = mainScaleSub
        menu.addItem(mainScaleRoot)

        let subScaleRoot = NSMenuItem(title: "子代理尺寸", action: nil, keyEquivalent: "")
        let subScaleSub = NSMenu(title: "子代理尺寸")
        for (label, val) in [("大 (100%)", 1.00), ("中 (80%)", 0.80), ("小 (60%)", 0.60)] {
            let it = NSMenuItem(title: label, action: #selector(menuSelectSubScale(_:)), keyEquivalent: "")
            it.target = self; it.representedObject = val
            it.state = abs(settings.subagentScale - val) < 0.03 ? .on : .off
            subScaleSub.addItem(it)
        }
        subScaleRoot.submenu = subScaleSub
        menu.addItem(subScaleRoot)

        let hudRoot = NSMenuItem(title: "头顶信息", action: nil, keyEquivalent: "")
        let hudSub = NSMenu(title: "头顶信息")
        let hudSpeech = NSMenuItem(title: "对话与思考", action: #selector(menuToggleBubble), keyEquivalent: "")
        hudSpeech.state = settings.showSpeechBubble ? .on : .off; hudSpeech.target = self; hudSub.addItem(hudSpeech)
        let hudStatus = NSMenuItem(title: "状态", action: #selector(menuToggleStatusPill), keyEquivalent: "")
        hudStatus.state = settings.showStatusPill ? .on : .off; hudStatus.target = self; hudSub.addItem(hudStatus)
        let hudTele = NSMenuItem(title: "上下文与速率", action: #selector(menuToggleTelemetry), keyEquivalent: "")
        hudTele.state = settings.showTelemetryBar ? .on : .off; hudTele.target = self; hudSub.addItem(hudTele)
        hudSub.addItem(.separator())
        let hudSubs = NSMenuItem(title: "子代理头顶信息", action: #selector(menuToggleSubHud), keyEquivalent: "")
        hudSubs.state = settings.showSubagentHud ? .on : .off; hudSubs.target = self; hudSub.addItem(hudSubs)
        let hudSubName = NSMenuItem(title: "　名称与角色", action: #selector(menuToggleSubName), keyEquivalent: "")
        hudSubName.state = settings.showSubagentName ? .on : .off; hudSubName.target = self; hudSubName.isEnabled = settings.showSubagentHud; hudSub.addItem(hudSubName)
        let hudSubProg = NSMenuItem(title: "　任务进度", action: #selector(menuToggleSubProgress), keyEquivalent: "")
        hudSubProg.state = settings.showSubagentProgress ? .on : .off; hudSubProg.target = self; hudSubProg.isEnabled = settings.showSubagentHud; hudSub.addItem(hudSubProg)
        let hudSubBar = NSMenuItem(title: "　进度条", action: #selector(menuToggleSubBar), keyEquivalent: "")
        hudSubBar.state = settings.showSubagentBar ? .on : .off; hudSubBar.target = self; hudSubBar.isEnabled = settings.showSubagentHud; hudSub.addItem(hudSubBar)
        hudSub.addItem(.separator())
        let hudShowAll = NSMenuItem(title: "全部显示", action: #selector(menuShowAllHud), keyEquivalent: "")
        hudShowAll.target = self; hudSub.addItem(hudShowAll)
        let hudHideAll = NSMenuItem(title: "全部隐藏", action: #selector(menuHideAllHud), keyEquivalent: "")
        hudHideAll.target = self; hudSub.addItem(hudHideAll)
        hudRoot.submenu = hudSub
        menu.addItem(hudRoot)

        let roamItem = NSMenuItem(title: "自由走动", action: #selector(menuToggleRoam), keyEquivalent: "")
        roamItem.state = settings.roam == "free" ? .on : .off
        roamItem.target = self
        menu.addItem(roamItem)

        let soundItem = NSMenuItem(title: "音效", action: #selector(menuToggleSound), keyEquivalent: "")
        soundItem.state = settings.soundOn ? .on : .off
        soundItem.target = self
        menu.addItem(soundItem)

        menu.addItem(.separator())

        // 4. 安全与维护
        let gateRoot = NSMenuItem(title: "命令确认", action: nil, keyEquivalent: "")
        let gateSub = NSMenu(title: "命令确认")
        let gateAll = NSMenuItem(title: "全部命令", action: #selector(menuGateAll), keyEquivalent: "")
        gateAll.target = self; gateAll.state = (settings.safetyGateEnabled && settings.interceptAllCommands) ? .on : .off
        let gateRisky = NSMenuItem(title: "仅高危命令", action: #selector(menuGateRisky), keyEquivalent: "")
        gateRisky.target = self; gateRisky.state = (settings.safetyGateEnabled && !settings.interceptAllCommands && settings.interceptRiskyOnly) ? .on : .off
        let gateOff = NSMenuItem(title: "关闭", action: #selector(menuGateOff), keyEquivalent: "")
        gateOff.target = self; gateOff.state = (!settings.safetyGateEnabled || (!settings.interceptAllCommands && !settings.interceptRiskyOnly)) ? .on : .off
        gateSub.addItem(gateAll); gateSub.addItem(gateRisky); gateSub.addItem(gateOff)
        gateRoot.submenu = gateSub
        menu.addItem(gateRoot)

        let subPreviewRoot = NSMenuItem(title: "子代理预览", action: nil, keyEquivalent: "")
        let subPreviewSub = NSMenu(title: "子代理预览")
        let subTest = NSMenuItem(title: "生成测试子代理", action: #selector(menuTestSubagents), keyEquivalent: "")
        subTest.target = self; subPreviewSub.addItem(subTest)
        let subClear = NSMenuItem(title: "清空子代理", action: #selector(menuClearSubagents), keyEquivalent: "")
        subClear.target = self; subPreviewSub.addItem(subClear)
        subPreviewRoot.submenu = subPreviewSub
        menu.addItem(subPreviewRoot)

        let reload = NSMenuItem(title: "重新加载形象", action: #selector(menuReloadPacks), keyEquivalent: "")
        reload.target = self
        menu.addItem(reload)

        let openDir = NSMenuItem(title: "打开本地私猫目录", action: #selector(menuOpenPacksDir), keyEquivalent: "")
        openDir.target = self
        menu.addItem(openDir)

        menu.addItem(.separator())

        // 5. 工坊、状态栏与退出
        let workshop = NSMenuItem(title: "设置与猫咪工坊…", action: #selector(menuOpenWorkshop), keyEquivalent: "")
        workshop.target = self
        menu.addItem(workshop)

        let trayItem = NSMenuItem(title: settings.trayHidden ? "显示状态栏" : "关闭状态栏", action: #selector(menuToggleTray), keyEquivalent: "")
        trayItem.target = self
        menu.addItem(trayItem)

        let quitItem = NSMenuItem(title: "退出", action: #selector(menuQuit), keyEquivalent: "q")
        quitItem.target = self
        menu.addItem(quitItem)

        return menu
    }

    @objc private func menuToggleHidePet() {
        var p = PetSettingsPatch(); p.petHidden = !settings.petHidden
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuResetPosition() {
        if settings.petHidden {
            var p = PetSettingsPatch(); p.petHidden = false
            _ = try? applySettingsPatch(p)
        }
        resetCornerPosition()
    }
    @objc private func menuToggleClickLock() {
        var p = PetSettingsPatch(); p.clickThroughLocked = !settings.clickThroughLocked
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuSelectPack(_ sender: NSMenuItem) {
        guard let pid = sender.representedObject as? String else { return }
        let pack = packStore.packs.first(where: { $0.id == pid })
        var p = PetSettingsPatch()
        p.packId = pid
        p.variantId = pack?.defaultVariant ?? pack?.variants.first?.id ?? pid
        p.petHidden = false
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuSelectCat(_ sender: NSMenuItem) {
        guard let arr = sender.representedObject as? [String], arr.count == 2 else { return }
        var p = PetSettingsPatch(); p.packId = arr[0]; p.variantId = arr[1]; p.petHidden = false
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuSelectTemperament(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String else { return }
        var p = PetSettingsPatch(); p.temperament = id
        if id == "lively" { p.roam = "free" }
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuSelectMainScale(_ sender: NSMenuItem) {
        guard let v = sender.representedObject as? Double else { return }
        var p = PetSettingsPatch(); p.mainScale = v
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuSelectSubScale(_ sender: NSMenuItem) {
        guard let v = sender.representedObject as? Double else { return }
        var p = PetSettingsPatch(); p.subagentScale = v
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleRoam() {
        var p = PetSettingsPatch(); p.roam = settings.roam == "free" ? "off" : "free"
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleTelemetry() {
        var p = PetSettingsPatch(); p.showTelemetryBar = !settings.showTelemetryBar
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleBubble() {
        var p = PetSettingsPatch(); p.showSpeechBubble = !settings.showSpeechBubble
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleStatusPill() {
        var p = PetSettingsPatch(); p.showStatusPill = !settings.showStatusPill
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleSubHud() {
        var p = PetSettingsPatch()
        let next = !settings.showSubagentHud
        p.showSubagentHud = next
        if next && !settings.showSubagentName && !settings.showSubagentProgress && !settings.showSubagentBar {
            p.showSubagentName = true; p.showSubagentProgress = true; p.showSubagentBar = true
        }
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleSubName() {
        var p = PetSettingsPatch()
        let next = !settings.showSubagentName
        p.showSubagentName = next
        if !next && !settings.showSubagentProgress && !settings.showSubagentBar { p.showSubagentHud = false }
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleSubProgress() {
        var p = PetSettingsPatch()
        let next = !settings.showSubagentProgress
        p.showSubagentProgress = next
        if !settings.showSubagentName && !next && !settings.showSubagentBar { p.showSubagentHud = false }
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleSubBar() {
        var p = PetSettingsPatch()
        let next = !settings.showSubagentBar
        p.showSubagentBar = next
        if !settings.showSubagentName && !settings.showSubagentProgress && !next { p.showSubagentHud = false }
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuShowAllHud() {
        var p = PetSettingsPatch()
        p.showSpeechBubble = true; p.showStatusPill = true; p.showTelemetryBar = true; p.showSubagentHud = true
        p.showSubagentName = true; p.showSubagentProgress = true; p.showSubagentBar = true
        _ = try? applySettingsPatch(p)
        stageWindow?.clearSubagentHudOverrides()
    }
    @objc private func menuHideAllHud() {
        var p = PetSettingsPatch()
        p.showSpeechBubble = false; p.showStatusPill = false; p.showTelemetryBar = false; p.showSubagentHud = false
        _ = try? applySettingsPatch(p)
        stageWindow?.clearSubagentHudOverrides()
    }
    @objc private func menuToggleSound() {
        var p = PetSettingsPatch(); p.soundOn = !settings.soundOn
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuGateAll() {
        var p = PetSettingsPatch(); p.safetyGateEnabled = true; p.interceptAllCommands = true; p.interceptRiskyOnly = true
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuGateRisky() {
        var p = PetSettingsPatch(); p.safetyGateEnabled = true; p.interceptAllCommands = false; p.interceptRiskyOnly = true
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuGateOff() {
        var p = PetSettingsPatch(); p.safetyGateEnabled = false; p.interceptAllCommands = false; p.interceptRiskyOnly = false
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuToggleTray() {
        var p = PetSettingsPatch(); p.trayHidden = !settings.trayHidden
        _ = try? applySettingsPatch(p)
    }
    @objc private func menuOpenWorkshop() {
        if let url = URL(string: "http://127.0.0.1:\(listenPort)/workshop") {
            NSWorkspace.shared.open(url)
        }
    }
    @objc private func menuOpenPacksDir() {
        NSWorkspace.shared.open(packStore.packsDir)
    }
    @objc private func menuReloadPacks() { _ = reloadPacksFromDisk() }
    @objc private func menuTestSubagents() { _ = spawnTestSubagents() }
    @objc private func menuClearSubagents() { _ = clearSubagents() }
    @objc private func menuQuit() { quitApplication() }

    // MARK: - BridgeDelegate

    func healthSnapshot() -> HealthResponse {
        HealthResponse(
            pid: getpid(),
            port: listenPort,
            clientSource: clientSource,
            petHidden: settings.petHidden,
            uptimeSec: max(0, Int(Date().timeIntervalSince(startTime)))
        )
    }

    func stateSnapshot() -> AppStateSnapshot {
        let packs = packStore.packs
        let active = packs.first(where: { $0.id == settings.packId }) ?? packs.first
        return AppStateSnapshot(
            settings: settings,
            packs: packs,
            activePack: active,
            status: currentStatus,
            badge: currentBadge,
            thinkingText: currentThinkingText,
            speechText: currentSpeechText,
            telemetry: telemetry,
            subagents: subagents,
            pendingApprovals: pendingApprovals,
            clientSource: clientSource
        )
    }

    func packsSnapshot() -> [PetPack] { packStore.packs }

    func reloadPacksFromDisk() -> [PetPack] {
        atlasCache.removeAll()
        avatarCache.removeAll()
        let loaded = packStore.reloadPacks()
        let (p, v, _) = packStore.resolveVariant(packId: settings.packId, variantId: settings.variantId)
        settings.packId = p.id
        settings.variantId = v.id
        try? packStore.saveSettings(settings)
        if !headless {
            let atlas = loadAtlas(packId: settings.packId, variantId: settings.variantId)
            let avatar = loadAvatarImage(packId: settings.packId, variantId: settings.variantId)
            stageWindow?.applySettings(settings, atlas: atlas, avatarImage: avatar)
            refreshTray()
        }
        return loaded
    }

    func applySettingsPatch(_ patch: PetSettingsPatch) throws -> PetSettings {
        let oldPack = settings.packId
        let oldVar = settings.variantId
        patch.apply(to: &settings)
        let (p, v, _) = packStore.resolveVariant(packId: settings.packId, variantId: settings.variantId)
        settings.packId = p.id
        settings.variantId = v.id
        try packStore.saveSettings(settings)

        clientMonitor.updateState(petHidden: settings.petHidden || headless, clientFilter: settings.clientFilter)
        if !headless {
            if settings.petHidden {
                atlasCache.removeAll()
                stageWindow?.applySettings(settings, atlas: nil, avatarImage: nil)
            } else {
                let changedVisual = (oldPack != settings.packId || oldVar != settings.variantId || atlasCache.isEmpty)
                let newAtlas = changedVisual ? loadAtlas(packId: settings.packId, variantId: settings.variantId) : nil
                let newAvatar = changedVisual ? loadAvatarImage(packId: settings.packId, variantId: settings.variantId) : nil
                stageWindow?.applySettings(settings, atlas: newAtlas, avatarImage: newAvatar)
            }
            refreshTray()
        }
        return settings
    }

    func receiveEvent(_ event: PetEvent) {
        if let src = event.source, !src.isEmpty {
            if settings.clientFilter != "auto" && settings.clientFilter != "standalone" && settings.clientFilter != src {
                return
            }
            clientSource = src
        }
        if let tp = event.telemetry {
            tp.apply(to: &telemetry)
            stageWindow?.updateTelemetry(telemetry)
        }

        let evLower = event.event.lowercased()
        if evLower == "resetposition" {
            resetCornerPosition()
            return
        }
        if evLower == "subagentstart" || evLower == "subagentupdate", let sub = event.subagent {
            var next = subagents.filter { $0.id != sub.id }
            next.append(sub)
            syncSubagents(next)
            return
        }
        if evLower == "subagentend", let sub = event.subagent {
            syncSubagents(subagents.filter { $0.id != sub.id })
            return
        }

        let nextStatus: String = event.status?.uppercased() ?? {
            switch evLower {
            case "preinvocation", "sessionstart": return "THINKING"
            case "pretooluse": return "CODING"
            case "posttooluse": return "READING"
            case "postinvocation", "stop": return "IDLE"
            default: return currentStatus
            }
        }()
        let actEv = ClientActivityEvent(
            source: clientSource,
            status: nextStatus,
            badge: event.badge ?? (nextStatus == "IDLE" ? "待机" : "处理中"),
            thinkingText: event.thinkingText,
            speechText: event.text,
            expression: event.expression,
            motion: event.motion,
            workHint: event.workHint
        )
        currentStatus = actEv.status
        currentBadge = actEv.badge
        currentThinkingText = actEv.thinkingText
        if let t = actEv.speechText { currentSpeechText = t }
        stageWindow?.updateActivity(actEv)
    }

    func requestApproval(_ input: ApprovalRequestInput, respond: @escaping (String, Bool) -> Void) {
        if !settings.safetyGateEnabled {
            respond("allow", true)
            return
        }
        let id = (input.id?.isEmpty == false) ? input.id! : "apr-\(Int(Date().timeIntervalSince1970 * 1000))-\(Int.random(in: 100...999))"
        let timeoutSec: Double = {
            if let ms = input.timeoutMs, ms > 0 { return max(0.5, min(120.0, ms / 1000.0)) }
            if let s = input.timeoutSec, s > 0 { return max(0.5, min(120.0, s)) }
            return 30.0
        }()
        let req = ApprovalRequest(
            id: id,
            command: input.command ?? "",
            title: input.title,
            summary: input.summary,
            toolName: input.toolName,
            source: input.source ?? clientSource,
            riskReason: input.riskReason,
            createdAt: Date().timeIntervalSince1970,
            timeoutSec: timeoutSec
        )
        pendingApprovals.append(req)
        approvalCallbacks[id] = respond

        let timer = DispatchWorkItem { [weak self] in
            _ = self?.resolveApprovalInternal(id: id, decision: "deny", auto: true)
        }
        approvalTimers[id] = timer
        DispatchQueue.main.asyncAfter(deadline: .now() + timeoutSec, execute: timer)

        if !headless && pendingApprovals.count == 1 {
            approvalPanel.present(req)
            stageWindow?.showSpeech("检测到高危命令，请确认是否允许执行。")
        }
    }

    func respondApproval(id: String, decision: String) -> Bool {
        let norm = (decision.lowercased() == "allow" || decision.lowercased() == "approved") ? "allow" : "deny"
        return resolveApprovalInternal(id: id, decision: norm, auto: false)
    }

    private func resolveApprovalInternal(id: String, decision: String, auto: Bool) -> Bool {
        approvalTimers.removeValue(forKey: id)?.cancel()
        pendingApprovals.removeAll { $0.id == id }
        guard let cb = approvalCallbacks.removeValue(forKey: id) else { return false }
        if !headless {
            if pendingApprovals.isEmpty { approvalPanel.dismiss() }
            else if let nextReq = pendingApprovals.first { approvalPanel.present(nextReq) }
        }
        cb(decision, auto)
        return true
    }

    func spawnTestSubagents() -> [SubagentItem] {
        let now = Date().timeIntervalSince1970
        let sample = [
            SubagentItem(id: "demo-1", name: "explorer_ui", role: "代码探索", status: "WORKING", source: "test", slotIndex: 0, progressText: "扫描界面组件与交互层", progressPercent: 42, startedAt: now, updatedAt: now),
            SubagentItem(id: "demo-2", name: "worker_core", role: "核心工程", status: "WORKING", source: "test", slotIndex: 1, progressText: "推进物理引擎回归核验", progressPercent: 68, startedAt: now + 0.1, updatedAt: now),
            SubagentItem(id: "demo-3", name: "sleep_sentinel", role: "休眠待命", status: "WAITING", source: "test", slotIndex: 2, progressText: "看板待命小憩中", progressPercent: 100, startedAt: now + 0.2, updatedAt: now)
        ]
        syncSubagents(sample)
        stageWindow?.showSpeech("已生成 3 只测试子代理猫！")
        return subagents
    }

    func clearSubagents() -> [SubagentItem] {
        syncSubagents([])
        return subagents
    }

    func resetCornerPosition() {
        stageWindow?.resetCornerPosition()
    }

    func quitApplication() {
        shutdownAll()
        if headless { exit(0) } else { NSApp.terminate(nil) }
    }

    func store() -> PackStore { packStore }

    func notifyPackMoved(fromPackId: String, fromVariantId: String, toPackId: String, toVariantId: String) {
        atlasCache.removeAll()
        avatarCache.removeAll()
        if settings.packId == fromPackId && settings.variantId == fromVariantId {
            settings.packId = toPackId
            settings.variantId = toVariantId
            try? packStore.saveSettings(settings)
        }
        if !headless {
            let atlas = loadAtlas(packId: settings.packId, variantId: settings.variantId)
            let avatar = loadAvatarImage(packId: settings.packId, variantId: settings.variantId)
            stageWindow?.applySettings(settings, atlas: atlas, avatarImage: avatar)
            refreshTray()
        }
    }

    func notifyPackMutated(deletedPackId: String?, deletedVariantId: String?) {
        atlasCache.removeAll()
        avatarCache.removeAll()
        _ = packStore.reloadPacks()
        if let dp = deletedPackId, dp == settings.packId {
            if deletedVariantId == nil || deletedVariantId == settings.variantId {
                let firstPack = packStore.packs.first
                let (p, v, _) = packStore.resolveVariant(packId: firstPack?.id ?? "", variantId: firstPack?.defaultVariant ?? "")
                settings.packId = p.id
                settings.variantId = v.id
                try? packStore.saveSettings(settings)
            }
        }
        if !headless {
            let atlas = loadAtlas(packId: settings.packId, variantId: settings.variantId)
            let avatar = loadAvatarImage(packId: settings.packId, variantId: settings.variantId)
            stageWindow?.applySettings(settings, atlas: atlas, avatarImage: avatar)
            refreshTray()
        }
    }

    private func shutdownAll() {
        clientMonitor.stop()
        server?.stop()
        stageWindow?.stopEverything()
        for (id, cb) in approvalCallbacks {
            approvalTimers.removeValue(forKey: id)?.cancel()
            cb("deny", true)
        }
        approvalCallbacks.removeAll()
    }
}

// MARK: - CLI Subcommands (run | cutout | hook | pack-check | version)

func runCutoutCLI(args: [String]) -> Int32 {
    guard args.count >= 2 else {
        fputs("用法: meow-pet cutout <输入图片> <输出PNG> [--crop]\n", stderr)
        return 2
    }
    let inURL = URL(fileURLWithPath: args[0])
    let outURL = URL(fileURLWithPath: args[1])
    let tightCrop = args.contains("--crop")
    do {
        let data = try Data(contentsOf: inURL)
        let res = try VisionCutout.cutout(imageData: data, tightCrop: tightCrop)
        try FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
        try res.pngData.write(to: outURL, options: .atomic)
        let out: [String: Any] = ["ok": true, "width": res.width, "height": res.height, "usedVision": res.usedVision, "output": outURL.path]
        if let j = try? JSONSerialization.data(withJSONObject: out), let s = String(data: j, encoding: .utf8) { print(s) }
        return 0
    } catch {
        fputs("[meow-pet cutout] \(error.localizedDescription)\n", stderr)
        return 1
    }
}

func runPackCheckCLI(args: [String]) -> Int32 {
    let store = PackStore()
    let targetDir = args.first.map { URL(fileURLWithPath: ($0 as NSString).expandingTildeInPath) }
    if let dir = targetDir {
        let pj = dir.appendingPathComponent("pack.json")
        guard let d = try? Data(contentsOf: pj), let pack = try? JSONDecoder().decode(PetPack.self, from: d) else {
            fputs("[meow-pet pack-check] 无法读取或解析 \(pj.path)\n", stderr)
            return 1
        }
        var ok = true
        for v in pack.variants {
            let assetURL = dir.appendingPathComponent(v.asset)
            if !FileManager.default.fileExists(atPath: assetURL.path) {
                fputs("[meow-pet pack-check] 缺少素材文件: \(assetURL.path)\n", stderr)
                ok = false
            }
        }
        print("{\"ok\":\(ok),\"packId\":\"\(pack.id)\",\"variants\":\(pack.variants.count)}")
        return ok ? 0 : 1
    }
    print("{\"ok\":true,\"packs\":\(store.packs.count)}")
    return 0
}

func runHookCLI(args: [String]) -> Int32 {
    let eventName = args.first ?? "Notify"
    var cliSource: String?
    for i in 0..<args.count {
        if args[i] == "--source", i + 1 < args.count { cliSource = args[i + 1] }
        else if args[i].hasPrefix("--source=") { cliSource = String(args[i].dropFirst("--source=".count)) }
    }
    let port = Int(ProcessInfo.processInfo.environment["MEOW_PET_PORT"] ?? "") ?? Int(MeowConstants.defaultPort)
    let stdinData = FileHandle.standardInput.readDataToEndOfFile()
    let stdinObj = (try? JSONSerialization.jsonObject(with: stdinData) as? [String: Any]) ?? [:]
    let toolName = (stdinObj["tool_name"] as? String) ?? (stdinObj["toolName"] as? String)
    let toolArgs = stdinObj["tool_input"] ?? stdinObj["toolArgs"]
    let source = cliSource ?? (stdinObj["source"] as? String) ?? ProcessInfo.processInfo.environment["MEOW_CLIENT_SOURCE"] ?? "antigravity"

    var payload: [String: Any] = ["source": source, "event": eventName]
    if let tn = toolName { payload["toolName"] = tn }
    if let ta = toolArgs { payload["toolArgs"] = ta }

    var bridgeReachable = false
    let sem = DispatchSemaphore(value: 0)
    if let url = URL(string: "http://127.0.0.1:\(port)/api/event"),
       let body = try? JSONSerialization.data(withJSONObject: payload) {
        var req = URLRequest(url: url, timeoutInterval: 0.045)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = body
        URLSession.shared.dataTask(with: req) { _, resp, err in
            if err == nil, (resp as? HTTPURLResponse) != nil { bridgeReachable = true }
            sem.signal()
        }.resume()
        _ = sem.wait(timeout: .now() + .milliseconds(50))
    }

    if bridgeReachable, eventName.lowercased() == "pretooluse", let tn = toolName?.lowercased(),
       (tn.contains("command") || tn.contains("bash") || tn.contains("shell")) {
        let cmdStr: String = {
            if let dict = toolArgs as? [String: Any] {
                return (dict["CommandLine"] as? String) ?? (dict["command"] as? String) ?? ""
            }
            return ""
        }()
        let risky = ["rm -rf", "mkfs", "dd if=", "shutdown", "reboot", "drop table", "drop database", "git push --force", "git reset --hard"]
        let isRisky = risky.contains { cmdStr.lowercased().contains($0) }
        if isRisky, let url = URL(string: "http://127.0.0.1:\(port)/api/approval/request"),
           let body = try? JSONSerialization.data(withJSONObject: ["command": cmdStr, "toolName": tn, "source": source, "timeoutSec": 30.0]) {
            var req = URLRequest(url: url, timeoutInterval: 32.0)
            req.httpMethod = "POST"
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = body
            var decision = "deny"
            let gateSem = DispatchSemaphore(value: 0)
            URLSession.shared.dataTask(with: req) { data, _, _ in
                if let data, let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   let d = obj["decision"] as? String { decision = d }
                gateSem.signal()
            }.resume()
            _ = gateSem.wait(timeout: .now() + .seconds(33))
            if decision == "deny" {
                print("{\"decision\":\"deny\",\"reason\":\"已被喵宠高危命令门禁拒绝或审批超时\"}")
                return 0
            }
        }
    }
    return 0
}

// MARK: - Entrypoint

let cliArgs = Array(CommandLine.arguments.dropFirst())
let subcommand = cliArgs.first ?? "run"

switch subcommand {
case "version", "--version", "-v":
    print("meow-pet \(MeowConstants.version) (\(MeowConstants.engineName))")
    exit(0)
case "cutout":
    exit(runCutoutCLI(args: Array(cliArgs.dropFirst())))
case "hook":
    exit(runHookCLI(args: Array(cliArgs.dropFirst())))
case "pack-check":
    exit(runPackCheckCLI(args: Array(cliArgs.dropFirst())))
case "run":
    let controller = AppController()
    if ProcessInfo.processInfo.environment["MEOW_HEADLESS"] == "1" {
        controller.applicationDidFinishLaunching(Notification(name: NSApplication.didFinishLaunchingNotification))
        RunLoop.main.run()
    } else {
        let app = NSApplication.shared
        app.delegate = controller
        app.run()
    }
default:
    fputs("未知子命令: \(subcommand)。支持: run | cutout | hook | pack-check | version\n", stderr)
    exit(2)
}
