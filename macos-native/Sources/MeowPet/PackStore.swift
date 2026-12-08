import Foundation
import AppKit
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers

public final class PackStore {
    public let homeDir: URL, packsDir: URL, settingsURL: URL, repoRoot: URL
    public let bundleResourcesDir: URL?
    private let fm = FileManager.default
    private let lock = NSLock()
    private(set) public var packs: [PetPack] = []

    public init() {
        let env = ProcessInfo.processInfo.environment
        if let customHome = env["MEOW_PET_HOME"], !customHome.isEmpty {
            self.homeDir = URL(fileURLWithPath: (customHome as NSString).expandingTildeInPath, isDirectory: true)
        } else {
            self.homeDir = fm.homeDirectoryForCurrentUser.appendingPathComponent(".meow-pet", isDirectory: true)
        }
        self.packsDir = homeDir.appendingPathComponent("packs", isDirectory: true)
        self.settingsURL = homeDir.appendingPathComponent("settings.json")
        self.bundleResourcesDir = Self.detectBundleResourcesDir(fm: fm)
        self.repoRoot = Self.detectRepoRoot(env: env, homeDir: homeDir, fm: fm)
        try? fm.createDirectory(at: packsDir, withIntermediateDirectories: true)
        reloadPacks()
    }

    private static func detectBundleResourcesDir(fm: FileManager) -> URL? {
        var candidates: [URL] = []
        if let res = Bundle.main.resourceURL { candidates.append(res) }
        if let exe = CommandLine.arguments.first {
            let exeDir = URL(fileURLWithPath: exe).resolvingSymlinksInPath().deletingLastPathComponent()
            // MeowPet.app/Contents/MacOS/MeowPet -> MeowPet.app/Contents/Resources
            candidates.append(exeDir.deletingLastPathComponent().appendingPathComponent("Resources", isDirectory: true))
        }
        for c in candidates {
            if fm.fileExists(atPath: c.appendingPathComponent("workshop/index.html").path)
                || fm.fileExists(atPath: c.appendingPathComponent("templates/dahei/pack.json").path) {
                return c.standardizedFileURL
            }
        }
        return nil
    }

    public var workshopDir: URL {
        let homeWorkshop = homeDir.appendingPathComponent("workshop", isDirectory: true)
        if fm.fileExists(atPath: homeWorkshop.appendingPathComponent("index.html").path) {
            return homeWorkshop
        }
        if let br = bundleResourcesDir {
            let bw = br.appendingPathComponent("workshop", isDirectory: true)
            if fm.fileExists(atPath: bw.appendingPathComponent("index.html").path) { return bw }
        }
        return repoRoot.appendingPathComponent("workshop", isDirectory: true)
    }

    public var synthesizerScriptURL: URL? {
        let homeScript = homeDir.appendingPathComponent("tools/photo-synthesizer.py")
        if fm.fileExists(atPath: homeScript.path) { return homeScript }
        if let br = bundleResourcesDir {
            let bs = br.appendingPathComponent("tools/photo-synthesizer.py")
            if fm.fileExists(atPath: bs.path) { return bs }
        }
        let repoScript = repoRoot.appendingPathComponent("tools/photo-synthesizer.py")
        if fm.fileExists(atPath: repoScript.path) { return repoScript }
        return nil
    }

    public var cartoonScriptURL: URL? {
        let homeScript = homeDir.appendingPathComponent("tools/cartoon_pipeline.py")
        if fm.fileExists(atPath: homeScript.path) { return homeScript }
        if let br = bundleResourcesDir {
            let bs = br.appendingPathComponent("tools/cartoon_pipeline.py")
            if fm.fileExists(atPath: bs.path) { return bs }
        }
        let repoScript = repoRoot.appendingPathComponent("tools/cartoon_pipeline.py")
        if fm.fileExists(atPath: repoScript.path) { return repoScript }
        return nil
    }

    public var bundlesDir: URL { homeDir.appendingPathComponent("bundles", isDirectory: true) }
    public var cartoonSessionsDir: URL { homeDir.appendingPathComponent("cache/cartoon-sessions", isDirectory: true) }

    public func templateDir(packId: String) -> URL {
        let homeTpl = homeDir.appendingPathComponent("templates/\(packId)", isDirectory: true)
        if fm.fileExists(atPath: homeTpl.appendingPathComponent("pack.json").path) {
            return homeTpl
        }
        if let br = bundleResourcesDir {
            let bt = br.appendingPathComponent("templates/\(packId)", isDirectory: true)
            if fm.fileExists(atPath: bt.appendingPathComponent("pack.json").path) { return bt }
        }
        return repoRoot.appendingPathComponent("assets/templates/\(packId)", isDirectory: true)
    }

    private static func detectRepoRoot(env: [String: String], homeDir: URL, fm: FileManager) -> URL {
        if let explicit = env["MEOW_PET_REPO_ROOT"], !explicit.isEmpty {
            return URL(fileURLWithPath: (explicit as NSString).expandingTildeInPath, isDirectory: true)
        }
        let runtimeJson = homeDir.appendingPathComponent("runtime.json")
        if let d = try? Data(contentsOf: runtimeJson),
           let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any],
           let r = obj["repoRoot"] as? String, !r.isEmpty,
           fm.fileExists(atPath: URL(fileURLWithPath: r).appendingPathComponent("workshop/index.html").path) {
            return URL(fileURLWithPath: r, isDirectory: true).standardizedFileURL
        }
        let cwd = URL(fileURLWithPath: fm.currentDirectoryPath, isDirectory: true)
        var candidates = [cwd, cwd.deletingLastPathComponent()]
        if let exe = CommandLine.arguments.first {
            var dir = URL(fileURLWithPath: exe).resolvingSymlinksInPath().deletingLastPathComponent()
            for _ in 0..<5 { candidates.append(dir); dir = dir.deletingLastPathComponent() }
        }
        for c in candidates where fm.fileExists(atPath: c.appendingPathComponent("assets/templates/dahei/pack.json").path) {
            return c.standardizedFileURL
        }
        return homeDir.standardizedFileURL
    }

    public func loadSettings() -> PetSettings {
        lock.lock(); defer { lock.unlock() }
        guard let d = try? Data(contentsOf: settingsURL), var s = try? JSONDecoder().decode(PetSettings.self, from: d) else { return PetSettings() }
        s.sanitize(); return s
    }

    public func saveSettings(_ settings: PetSettings) throws {
        lock.lock(); defer { lock.unlock() }
        var clean = settings; clean.sanitize()
        try atomicWriteJSON(clean, to: settingsURL)
    }

    @discardableResult
    public func reloadPacks() -> [PetPack] {
        lock.lock(); defer { lock.unlock() }
        return reloadPacksUnlocked()
    }

    @discardableResult
    private func reloadPacksUnlocked() -> [PetPack] {
        ensureInitialDaheiSeeded(force: false)
        var loaded = scanLocalPacksUnlocked()
        if loaded.isEmpty {
            // 若本地目录被手工清空，自动补回一份可编辑的初始大黑，避免桌面无猫可用
            ensureInitialDaheiSeeded(force: true)
            loaded = scanLocalPacksUnlocked()
        }
        if loaded.isEmpty {
            loaded.append(PetPack(
                id: "dahei", name: "大黑", slotLabel: "大黑", type: "sprite", isTemplate: true, defaultVariant: "dahei",
                variants: [PetVariant(id: "dahei", name: "大黑", color: "#443736", thumb: "thumbs/dahei.png",
                                      asset: "spritesheet.webp", layout: "codex-v2-8x11", frameWidth: 192, frameHeight: 208, cols: 8, rows: 11, asymmetric: true)]
            ).enrichedForApi())
        }
        // 将用户自定义分组排在前面，大黑作为初始分组自然排在后面，不再长期占着主位
        loaded.sort { a, b in
            let aInit = (a.id == "dahei")
            let bInit = (b.id == "dahei")
            if aInit != bInit { return !aInit }
            return a.id < b.id
        }
        self.packs = loaded
        return loaded
    }

    private func scanLocalPacksUnlocked() -> [PetPack] {
        var loaded: [PetPack] = []
        if let dirs = try? fm.contentsOfDirectory(at: packsDir, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]) {
            for dir in dirs.sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) {
                let pid = dir.lastPathComponent
                if !Self.isValidIdentifier(pid) { continue }
                if let d = try? Data(contentsOf: dir.appendingPathComponent("pack.json")),
                   var p = try? JSONDecoder().decode(PetPack.self, from: d), !p.variants.isEmpty {
                    p.id = pid; p.isTemplate = false; loaded.append(p.enrichedForApi())
                }
            }
        }
        return loaded
    }

    private func ensureInitialDaheiSeeded(force: Bool) {
        let marker = homeDir.appendingPathComponent(".dahei-seeded")
        let dstDir = packsDir.appendingPathComponent("dahei", isDirectory: true)
        let dstJson = dstDir.appendingPathComponent("pack.json")
        if !force && (fm.fileExists(atPath: marker.path) || fm.fileExists(atPath: dstJson.path)) {
            return
        }
        seedDaheiFromTemplateUnlocked()
        try? Data("1\n".utf8).write(to: marker, options: .atomic)
    }

    private func seedDaheiFromTemplateUnlocked() {
        let srcDir = templateDir(packId: "dahei")
        let dstDir = packsDir.appendingPathComponent("dahei", isDirectory: true)
        try? fm.createDirectory(at: dstDir.appendingPathComponent("thumbs", isDirectory: true), withIntermediateDirectories: true)
        let srcSprite = srcDir.appendingPathComponent("spritesheet.webp")
        let dstSprite = dstDir.appendingPathComponent("spritesheet.webp")
        if fm.fileExists(atPath: srcSprite.path) && !fm.fileExists(atPath: dstSprite.path) {
            try? fm.copyItem(at: srcSprite, to: dstSprite)
        }
        let srcThumb = srcDir.appendingPathComponent("thumbs/dahei.png")
        let dstThumb = dstDir.appendingPathComponent("thumbs/dahei.png")
        if fm.fileExists(atPath: srcThumb.path) && !fm.fileExists(atPath: dstThumb.path) {
            try? fm.copyItem(at: srcThumb, to: dstThumb)
        }
        let daheiVar = PetVariant(
            id: "dahei", name: "大黑", color: "#443736", thumb: "thumbs/dahei.png",
            asset: "spritesheet.webp", layout: "codex-v2-8x11", frameWidth: 192, frameHeight: 208,
            cols: 8, rows: 11, asymmetric: true
        )
        let dstJson = dstDir.appendingPathComponent("pack.json")
        var pack: PetPack
        if let d = try? Data(contentsOf: dstJson), var ex = try? JSONDecoder().decode(PetPack.self, from: d) {
            if !ex.variants.contains(where: { $0.id == "dahei" }) { ex.variants.insert(daheiVar, at: 0) }
            pack = ex
        } else {
            pack = PetPack(id: "dahei", name: "大黑", slotLabel: "大黑", type: "sprite", isTemplate: false, defaultVariant: "dahei", variants: [daheiVar])
        }
        try? atomicWriteJSON(pack.strippedForDisk(), to: dstJson)
    }

    public func restoreInitialDahei() throws -> [PetPack] {
        lock.lock()
        seedDaheiFromTemplateUnlocked()
        lock.unlock()
        return reloadPacks()
    }

    public func resolveVariant(packId: String, variantId: String) -> (PetPack, PetVariant, URL?) {
        let list = packs.isEmpty ? reloadPacks() : packs
        let p = list.first(where: { $0.id == packId }) ?? list[0]
        let v = p.variants.first(where: { $0.id == variantId }) ?? p.variants.first(where: { $0.id == p.defaultVariant }) ?? p.variants[0]
        return (p, v, resolveSafeAssetURL(isTemplate: p.isTemplate == true, packId: p.id, relativePath: v.asset))
    }

    public func resolveSafeAssetURL(isTemplate: Bool, packId: String, relativePath: String) -> URL? {
        guard Self.isValidIdentifier(packId) else { return nil }
        let base = isTemplate ? templateDir(packId: packId) : packsDir.appendingPathComponent(packId)
        return Self.resolveSafeChild(baseDir: base, relativePath: relativePath)
    }

    public static func resolveSafeChild(baseDir: URL, relativePath: String) -> URL? {
        let t = relativePath.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty || t.contains("\0") || t.hasPrefix("/") || t.hasPrefix("\\") { return nil }
        let parts = t.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        if parts.contains("..") || parts.contains(".") { return nil }
        let baseStd = baseDir.resolvingSymlinksInPath().standardizedFileURL.path
        let target = parts.reduce(baseDir) { $0.appendingPathComponent($1) }.resolvingSymlinksInPath().standardizedFileURL
        return (target.path == baseStd || target.path.hasPrefix(baseStd + "/")) ? target : nil
    }

    public static func isValidIdentifier(_ id: String) -> Bool {
        guard !id.isEmpty, id.count <= 64, !id.contains(".."), !id.contains("/"), !id.contains("\\") else { return false }
        return id.unicodeScalars.allSatisfy { CharacterSet.alphanumerics.contains($0) || $0 == "-" || $0 == "_" }
    }

    public static func makeSafeSlug(_ raw: String?, fallback: String) -> String {
        let mapped = (raw ?? "").lowercased().unicodeScalars.map { CharacterSet.alphanumerics.contains($0) ? String($0) : "-" }.joined()
        let clean = mapped.replacingOccurrences(of: "-+", with: "-", options: .regularExpression).trimmingCharacters(in: CharacterSet(charactersIn: "-"))
        return (clean.isEmpty || clean == "dahei") ? "\(fallback)-\(Int(Date().timeIntervalSince1970) % 100_000)" : String(clean.prefix(32))
    }

    public func importPack(_ req: ImportPackRequest) throws -> (PetPack, PetVariant) {
        let packId = Self.isValidIdentifier(req.packId ?? "") ? req.packId! : Self.makeSafeSlug(req.packName, fallback: "my-cats")
        let catName = (req.variantName ?? req.name ?? "新猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let variantId = Self.isValidIdentifier(req.variantId ?? "") ? req.variantId! : Self.makeSafeSlug(catName, fallback: "cat")
        let layout = ["codex-v2-8x11", "compact-4x3", "single-image"].contains(req.layout ?? "") ? req.layout! : "compact-4x3"
        let cols = max(1, req.cols ?? (layout == "codex-v2-8x11" ? 8 : (layout == "compact-4x3" ? 4 : 1)))
        let rows = max(1, req.rows ?? (layout == "codex-v2-8x11" ? 11 : (layout == "compact-4x3" ? 3 : 1)))
        let fw = max(32, req.frameWidth ?? 192), fh = max(32, req.frameHeight ?? 208)

        let sheetData: Data
        if let b64 = req.pngBase64 ?? req.imageBase64 ?? req.spritesheetBase64, let d = VisionCutout.decodeBase64Image(b64) {
            sheetData = d
        } else if let frames = req.framesBase64, !frames.isEmpty {
            sheetData = try Self.stitchFrames(frames, cols: cols, rows: rows, fw: fw, fh: fh)
        } else { throw Self.err("缺少精灵图数据 pngBase64") }

        let isWebP = sheetData.count > 12 && String(decoding: sheetData[0..<4], as: UTF8.self) == "RIFF" && String(decoding: sheetData[8..<12], as: UTF8.self) == "WEBP"
        let packDir = packsDir.appendingPathComponent(packId, isDirectory: true)
        let assetRel = "\(variantId)/spritesheet.\(isWebP ? "webp" : "png")", thumbRel = "thumbs/\(variantId).png"
        try atomicWriteData(sheetData, to: packDir.appendingPathComponent(assetRel))
        if let tb64 = req.thumbBase64, let td = VisionCutout.decodeBase64Image(tb64) {
            try atomicWriteData(td, to: packDir.appendingPathComponent(thumbRel))
        } else if let cg = VisionCutout.loadCGImage(from: sheetData), let tp = Self.makeThumbPNG(sheet: cg, cw: cg.width / cols, ch: cg.height / rows) {
            try atomicWriteData(tp, to: packDir.appendingPathComponent(thumbRel))
        }

        let newVar = PetVariant(id: variantId, name: catName.isEmpty ? "新猫咪" : catName, color: req.color ?? "#005B36",
                                thumb: thumbRel, asset: assetRel, layout: layout, frameWidth: fw, frameHeight: fh,
                                cols: cols, rows: rows, asymmetric: req.asymmetric ?? (layout == "codex-v2-8x11"))
        let pjson = packDir.appendingPathComponent("pack.json")
        let pTitle = (req.packName ?? "我的猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        var pack: PetPack
        if let d = try? Data(contentsOf: pjson), var ex = try? JSONDecoder().decode(PetPack.self, from: d) {
            if let i = ex.variants.firstIndex(where: { $0.id == variantId }) { ex.variants[i] = newVar } else { ex.variants.append(newVar) }
            if !pTitle.isEmpty { ex.name = pTitle; ex.slotLabel = pTitle }
            pack = ex
        } else {
            let t = pTitle.isEmpty ? "我的猫咪" : pTitle
            pack = PetPack(id: packId, name: t, slotLabel: t, type: "sprite", isTemplate: false, defaultVariant: variantId, variants: [newVar])
        }
        try atomicWriteJSON(pack.strippedForDisk(), to: pjson)
        reloadPacks()
        return (pack.enrichedForApi(), newVar)
    }

    public func renamePack(_ req: PackManageRequest) throws {
        guard Self.isValidIdentifier(req.packId) else { throw Self.err("分组标识无效") }
        let pjson = packsDir.appendingPathComponent("\(req.packId)/pack.json")
        guard let d = try? Data(contentsOf: pjson), var pack = try? JSONDecoder().decode(PetPack.self, from: d) else { throw Self.err("猫包不存在") }
        let next = (req.variantName ?? req.name ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !next.isEmpty else { throw Self.err("名称不能为空") }
        if let vid = req.variantId, let i = pack.variants.firstIndex(where: { $0.id == vid }) { pack.variants[i].name = next }
        else { pack.name = next; pack.slotLabel = next }
        try atomicWriteJSON(pack.strippedForDisk(), to: pjson)
        reloadPacks()
    }

    @discardableResult
    public func moveVariant(_ req: PackManageRequest) throws -> (fromPackId: String, fromVariantId: String, toPackId: String, toVariantId: String) {
        lock.lock(); defer { lock.unlock() }
        let rawTargetId = (req.targetPackId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let dstId: String
        if !rawTargetId.isEmpty {
            guard Self.isValidIdentifier(rawTargetId) else { throw Self.err("目标分组标识无效") }
            dstId = rawTargetId
        } else {
            dstId = Self.makeSafeSlug(req.targetPackName, fallback: "group")
        }
        guard let vid = req.variantId, Self.isValidIdentifier(vid), Self.isValidIdentifier(req.packId), Self.isValidIdentifier(dstId) else {
            throw Self.err("角色或目标分组标识无效")
        }
        if req.packId == dstId { return (req.packId, vid, dstId, vid) }
        let srcDir = packsDir.appendingPathComponent(req.packId), dstDir = packsDir.appendingPathComponent(dstId)
        let srcJSON = srcDir.appendingPathComponent("pack.json"), dstJSON = dstDir.appendingPathComponent("pack.json")
        guard let sd = try? Data(contentsOf: srcJSON), var srcPack = try? JSONDecoder().decode(PetPack.self, from: sd),
              let idx = srcPack.variants.firstIndex(where: { $0.id == vid }) else { throw Self.err("未找到待移动角色") }

        let title = (req.targetPackName ?? "我的猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        var dstPack = (try? Data(contentsOf: dstJSON)).flatMap { try? JSONDecoder().decode(PetPack.self, from: $0) }
            ?? PetPack(id: dstId, name: title.isEmpty ? dstId : title, slotLabel: title.isEmpty ? dstId : title, type: "sprite", isTemplate: false, defaultVariant: vid, variants: [])

        // 目标分组若已存在同名标识，自动派生不超过 64 字符的新标识，避免覆盖目标既有猫咪或超长锁死
        let existingIds = Set(dstPack.variants.map(\.id))
        var nextVarId = vid
        if existingIds.contains(nextVarId) {
            var n = 2
            while true {
                let suffix = "-\(n)"
                let prefixMax = max(1, 64 - suffix.count)
                let cand = "\(String(vid.prefix(prefixMax)))\(suffix)"
                if !existingIds.contains(cand) && Self.isValidIdentifier(cand) {
                    nextVarId = cand
                    break
                }
                n += 1
            }
        }

        var moving = srcPack.variants.remove(at: idx)
        let origAssetRel = moving.asset
        let origThumbRel = moving.thumb
        let assetFileName = URL(fileURLWithPath: origAssetRel.replacingOccurrences(of: "\\", with: "/")).lastPathComponent
        let safeAssetBase = (assetFileName.isEmpty || assetFileName == "." || assetFileName == "..") ? "spritesheet.webp" : assetFileName
        let normAssetRel = "\(nextVarId)/\(safeAssetBase)"
        var normThumbRel: String? = nil

        // 两阶段落盘：先复制资产到目标目录并记录回滚点，两份 pack.json 原子写完后再清理源文件
        var copiedDstURLs: [URL] = []
        var srcAssetToDelete: URL? = nil
        var srcThumbToDelete: URL? = nil
        do {
            if let s = Self.resolveSafeChild(baseDir: srcDir, relativePath: origAssetRel),
               let t = Self.resolveSafeChild(baseDir: dstDir, relativePath: normAssetRel),
               fm.fileExists(atPath: s.path) {
                try fm.createDirectory(at: t.deletingLastPathComponent(), withIntermediateDirectories: true)
                if fm.fileExists(atPath: t.path) { try fm.removeItem(at: t) }
                try fm.copyItem(at: s, to: t)
                copiedDstURLs.append(t)
                srcAssetToDelete = s
            }
            if let thumbRel = origThumbRel, !thumbRel.isEmpty,
               let s = Self.resolveSafeChild(baseDir: srcDir, relativePath: thumbRel),
               fm.fileExists(atPath: s.path) {
                let ext = URL(fileURLWithPath: thumbRel.replacingOccurrences(of: "\\", with: "/")).pathExtension
                let candidate = "thumbs/\(nextVarId).\(ext.isEmpty ? "png" : ext)"
                if let t = Self.resolveSafeChild(baseDir: dstDir, relativePath: candidate) {
                    try fm.createDirectory(at: t.deletingLastPathComponent(), withIntermediateDirectories: true)
                    if fm.fileExists(atPath: t.path) { try fm.removeItem(at: t) }
                    try fm.copyItem(at: s, to: t)
                    copiedDstURLs.append(t)
                    srcThumbToDelete = s
                    normThumbRel = candidate
                }
            }

            moving.id = nextVarId
            moving.asset = normAssetRel
            moving.thumb = normThumbRel // 仅当源缩略图真实复制成功时写入，避免撞名复用目标旧缩略图

            dstPack.variants.append(moving)
            if dstPack.defaultVariant.isEmpty || !dstPack.variants.contains(where: { $0.id == dstPack.defaultVariant }) {
                dstPack.defaultVariant = dstPack.variants[0].id
            }
            try atomicWriteJSON(dstPack.strippedForDisk(), to: dstJSON)
            if !srcPack.variants.isEmpty {
                if !srcPack.variants.contains(where: { $0.id == srcPack.defaultVariant }) {
                    srcPack.defaultVariant = srcPack.variants[0].id
                }
                try atomicWriteJSON(srcPack.strippedForDisk(), to: srcJSON)
            }
        } catch {
            for u in copiedDstURLs { try? fm.removeItem(at: u) }
            throw error
        }

        // 清单均已安全落盘，再清理源目录旧文件或移空的源分组
        if srcPack.variants.isEmpty {
            try? fm.removeItem(at: srcDir)
        } else {
            if let s = srcAssetToDelete {
                try? fm.removeItem(at: s)
                let oldParent = s.deletingLastPathComponent().standardizedFileURL
                if oldParent.path != srcDir.standardizedFileURL.path && oldParent.path.hasPrefix(srcDir.standardizedFileURL.path + "/") {
                    if let rem = try? fm.contentsOfDirectory(atPath: oldParent.path), rem.isEmpty {
                        try? fm.removeItem(at: oldParent)
                    }
                }
            }
            if let st = srcThumbToDelete { try? fm.removeItem(at: st) }
        }
        reloadPacksUnlocked()
        return (req.packId, vid, dstId, nextVarId)
    }

    public func deletePack(_ req: PackManageRequest) throws {
        guard Self.isValidIdentifier(req.packId) else { throw Self.err("分组标识无效") }
        let currentPacks = packs.isEmpty ? reloadPacks() : packs
        let totalVariants = currentPacks.reduce(0) { $0 + $1.variants.count }
        guard let targetPack = currentPacks.first(where: { $0.id == req.packId }) else {
            throw Self.err("未找到目标猫咪分组")
        }
        let removingCount: Int
        if let vid = req.variantId, !vid.isEmpty {
            removingCount = targetPack.variants.contains(where: { $0.id == vid }) ? 1 : 0
        } else {
            removingCount = targetPack.variants.count
        }
        guard totalVariants - removingCount >= 1 else {
            throw Self.err("桌面至少需保留 1 只猫咪，请先添加其他猫咪后再删除最后一只")
        }

        let dir = packsDir.appendingPathComponent(req.packId), pjson = dir.appendingPathComponent("pack.json")
        if let vid = req.variantId, !vid.isEmpty, let d = try? Data(contentsOf: pjson), var p = try? JSONDecoder().decode(PetPack.self, from: d) {
            if let rem = p.variants.first(where: { $0.id == vid }) {
                if let a = Self.resolveSafeChild(baseDir: dir, relativePath: rem.asset) {
                    let parentDir = a.deletingLastPathComponent().standardizedFileURL
                    if parentDir.path != dir.standardizedFileURL.path && parentDir.path.hasPrefix(dir.standardizedFileURL.path + "/") {
                        try? fm.removeItem(at: parentDir)
                    } else {
                        try? fm.removeItem(at: a)
                    }
                }
                if let t = rem.thumb, let tu = Self.resolveSafeChild(baseDir: dir, relativePath: t) { try? fm.removeItem(at: tu) }
            }
            p.variants.removeAll { $0.id == vid }
            if p.variants.isEmpty { try? fm.removeItem(at: dir) }
            else { p.defaultVariant = p.variants[0].id; try atomicWriteJSON(p.strippedForDisk(), to: pjson) }
        } else if fm.fileExists(atPath: dir.path) { try fm.removeItem(at: dir) }
        reloadPacks()
    }

    public func editFrame(_ req: FrameEditRequest) throws {
        guard Self.isValidIdentifier(req.packId) else { throw Self.err("分组标识无效") }
        let dir = packsDir.appendingPathComponent(req.packId), pjson = dir.appendingPathComponent("pack.json")
        guard let pd = try? Data(contentsOf: pjson), var pack = try? JSONDecoder().decode(PetPack.self, from: pd),
              let vi = pack.variants.firstIndex(where: { $0.id == req.variantId }),
              let aURL = Self.resolveSafeChild(baseDir: dir, relativePath: pack.variants[vi].asset),
              let sd = try? Data(contentsOf: aURL), let sheetCG = VisionCutout.loadCGImage(from: sd) else { throw Self.err("无法读取目标精灵图") }
        let v = pack.variants[vi], cols = max(1, v.cols), rows = max(1, v.rows)
        guard req.row >= 0, req.row < rows, req.col >= 0, req.col < cols else { throw Self.err("单帧索引越界") }
        let sw = sheetCG.width, sh = sheetCG.height, cw = sw / cols, ch = sh / rows
        guard let ctx = CGContext(data: nil, width: sw, height: sh, bitsPerComponent: 8, bytesPerRow: sw * 4,
                                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { throw Self.err("画布创建失败") }
        ctx.draw(sheetCG, in: CGRect(x: 0, y: 0, width: sw, height: sh))
        let cgRect = CGRect(x: req.col * cw, y: sh - (req.row + 1) * ch, width: cw, height: ch)
        switch req.action {
        case "clear": ctx.clear(cgRect)
        case "nudge":
            let cell = sheetCG.cropping(to: CGRect(x: req.col * cw, y: req.row * ch, width: cw, height: ch))
            ctx.clear(cgRect)
            if let cell { ctx.saveGState(); ctx.clip(to: cgRect); ctx.draw(cell, in: cgRect.offsetBy(dx: CGFloat(req.dx ?? 0), dy: CGFloat(-(req.dy ?? 0)))); ctx.restoreGState() }
        case "replace":
            guard let b64 = req.pngBase64, let d = VisionCutout.decodeBase64Image(b64), let rep = VisionCutout.loadCGImage(from: d) else { throw Self.err("缺少替换帧数据") }
            ctx.clear(cgRect); ctx.draw(rep, in: cgRect)
        default: throw Self.err("不支持的单帧动作")
        }
        guard let outCG = ctx.makeImage(), let png = VisionCutout.encodePNG(outCG) else { throw Self.err("编码失败") }
        var outURL = aURL
        if aURL.pathExtension.lowercased() != "png", let nu = Self.resolveSafeChild(baseDir: dir, relativePath: "\(v.id)/spritesheet.png") {
            outURL = nu; pack.variants[vi].asset = "\(v.id)/spritesheet.png"; try atomicWriteJSON(pack.strippedForDisk(), to: pjson)
        }
        try atomicWriteData(png, to: outURL)
        reloadPacks()
    }

    public func templateGuide(layout: String) -> [String: Any] {
        let norm = (layout == "codex-v2-8x11") ? "codex-v2-8x11" : "compact-4x3"
        let prompt = "请参照「大黑」标准参考图（\(norm)），纯白背景无网格线，将角色替换为照片中的猫咪。"
        return [
            "ok": true, "layout": norm, "templateId": "dahei", "templateName": "大黑（模板）",
            "guideUrl": "/templates/dahei/spritesheet.webp", "templateAssetUrl": "/templates/dahei/spritesheet.webp",
            "thumbUrl": "/templates/dahei/thumbs/dahei.png", "templateThumbUrl": "/templates/dahei/thumbs/dahei.png",
            "cols": norm == "codex-v2-8x11" ? 8 : 4, "rows": norm == "codex-v2-8x11" ? 11 : 3,
            "frameWidth": 192, "frameHeight": 208,
            "clients": ["antigravity", "codex", "qoder", "workbuddy", "doubao"],
            "defaultPrompt": prompt, "prompt": prompt
        ]
    }

    // MARK: - Multi-Angle Photo Analyzer & 8x11 Synthesizer (photo-synthesizer.py)

    public func analyzeSmartImport(rawJSON: [String: Any]) throws -> Data {
        guard let scriptURL = synthesizerScriptURL else {
            throw Self.err("未找到本地多角度识别引擎 photo-synthesizer.py")
        }
        guard let pyBin = Self.findPythonWithThreeView() else {
            throw Self.err("本机 Python 图像环境（Pillow / NumPy / SciPy）暂未就绪")
        }
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-analyze-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        let cfg = try buildSynthesizerConfig(rawJSON: rawJSON, tmpDir: tmpDir)
        return try runPhotoSynthesizer(pythonBin: pyBin, scriptURL: scriptURL, flag: "--analyze", config: cfg, tmpDir: tmpDir)
    }

    public func synthesizeSmartImport(rawJSON: [String: Any]) throws -> (pack: PetPack, variant: PetVariant, buildMeta: [String: Any]) {
        guard let scriptURL = synthesizerScriptURL else {
            throw Self.err("未找到本地多角度合成引擎 photo-synthesizer.py")
        }
        guard let pyBin = Self.findPythonWithThreeView() else {
            throw Self.err("本机 Python 图像环境（Pillow / NumPy / SciPy）暂未就绪")
        }
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-synth-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        var cfg = try buildSynthesizerConfig(rawJSON: rawJSON, tmpDir: tmpDir)
        let outPng = tmpDir.appendingPathComponent("spritesheet.png")
        let outThumb = tmpDir.appendingPathComponent("thumb.png")
        cfg["atlas_png"] = outPng.path
        cfg["thumb"] = outThumb.path
        cfg["asymmetric"] = (rawJSON["asymmetric"] as? Bool) ?? true

        let stdoutData = try runPhotoSynthesizer(pythonBin: pyBin, scriptURL: scriptURL, flag: "--build", config: cfg, tmpDir: tmpDir)
        guard let result = (try? JSONSerialization.jsonObject(with: stdoutData)) as? [String: Any],
              (result["ok"] as? Bool) == true else {
            let errMsg = ((try? JSONSerialization.jsonObject(with: stdoutData)) as? [String: Any])?["error"] as? String
            throw Self.err(errMsg ?? "自动合成动作表失败，请检查上传图片后重试")
        }

        let rawPackId = (rawJSON["packId"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let packName = ((rawJSON["packName"] as? String) ?? (rawJSON["name"] as? String) ?? "我的猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let packId: String = {
            if !rawPackId.isEmpty && rawPackId != "__new__" && Self.isValidIdentifier(rawPackId) { return rawPackId }
            return Self.makeSafeSlug(packName, fallback: "my-cats")
        }()

        let catName = ((rawJSON["variantName"] as? String) ?? (rawJSON["name"] as? String) ?? "新猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let rawVarId = (rawJSON["variantId"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let variantId = (!rawVarId.isEmpty && Self.isValidIdentifier(rawVarId))
            ? rawVarId
            : Self.makeSafeSlug(catName, fallback: "cat")

        let recLayout = (result["recommendedLayout"] as? String) ?? "codex-v2-8x11"
        let finalLayout = ["codex-v2-8x11", "compact-4x3", "single-image"].contains(recLayout) ? recLayout : "codex-v2-8x11"
        let cols = finalLayout == "codex-v2-8x11" ? 8 : (finalLayout == "compact-4x3" ? 4 : 1)
        let rows = finalLayout == "codex-v2-8x11" ? 11 : (finalLayout == "compact-4x3" ? 3 : 1)
        let fw = finalLayout == "single-image" ? 256 : 192
        let fh = finalLayout == "single-image" ? 256 : 208

        let packDir = packsDir.appendingPathComponent(packId, isDirectory: true)
        var assetRel = "\(variantId)/spritesheet.webp"
        let thumbRel = "thumbs/\(variantId).png"

        if finalLayout == "single-image", let inputs = cfg["inputs"] as? [[String: Any]], let firstPath = inputs.first?["path"] as? String {
            let origURL = URL(fileURLWithPath: firstPath)
            let ext = origURL.pathExtension.isEmpty ? "png" : origURL.pathExtension.lowercased()
            assetRel = "\(variantId)/sprite.\(ext)"
            let data = try Data(contentsOf: origURL)
            try atomicWriteData(data, to: packDir.appendingPathComponent(assetRel))
        } else {
            guard fm.fileExists(atPath: outPng.path) else { throw Self.err("合成产物缺失，请重试") }
            let webpURL = tmpDir.appendingPathComponent("spritesheet.webp")
            if Self.encodeWebP(srcPng: outPng, dstWebp: webpURL, pythonBin: pyBin), let wd = try? Data(contentsOf: webpURL) {
                assetRel = "\(variantId)/spritesheet.webp"
                try atomicWriteData(wd, to: packDir.appendingPathComponent(assetRel))
            } else {
                assetRel = "\(variantId)/spritesheet.png"
                try atomicWriteData(try Data(contentsOf: outPng), to: packDir.appendingPathComponent(assetRel))
            }
        }

        if fm.fileExists(atPath: outThumb.path), let td = try? Data(contentsOf: outThumb) {
            try atomicWriteData(td, to: packDir.appendingPathComponent(thumbRel))
        }

        let suggestedColor = (result["suggestedColor"] as? String) ?? "#005B36"
        let finalColor = ((rawJSON["color"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false)
            ? (rawJSON["color"] as! String)
            : suggestedColor
        let asym = (rawJSON["asymmetric"] as? Bool) ?? (finalLayout == "codex-v2-8x11")

        let newVar = PetVariant(
            id: variantId,
            name: catName.isEmpty ? "新猫咪" : catName,
            color: finalColor,
            thumb: thumbRel,
            asset: assetRel,
            layout: finalLayout,
            frameWidth: fw,
            frameHeight: fh,
            cols: cols,
            rows: rows,
            asymmetric: asym
        )

        let pjson = packDir.appendingPathComponent("pack.json")
        var pack: PetPack
        if let d = try? Data(contentsOf: pjson), var ex = try? JSONDecoder().decode(PetPack.self, from: d) {
            if let i = ex.variants.firstIndex(where: { $0.id == variantId }) { ex.variants[i] = newVar }
            else { ex.variants.append(newVar) }
            if !packName.isEmpty && (rawPackId.isEmpty || rawPackId == "__new__") {
                ex.name = packName; ex.slotLabel = packName
            }
            pack = ex
        } else {
            let t = packName.isEmpty ? "我的猫咪" : packName
            pack = PetPack(id: packId, name: t, slotLabel: t, type: "sprite", isTemplate: false, defaultVariant: variantId, variants: [newVar])
        }
        try atomicWriteJSON(pack.strippedForDisk(), to: pjson)
        reloadPacks()
        return (pack.enrichedForApi(), newVar, result)
    }

    private func buildSynthesizerConfig(rawJSON: [String: Any], tmpDir: URL) throws -> [String: Any] {
        var cfg: [String: Any] = [:]
        let layout = (rawJSON["layout"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "auto"
        cfg["layout"] = layout.isEmpty ? "auto" : layout
        let flipSide = (rawJSON["flipSide"] as? Bool) ?? ((rawJSON["facets"] as? [String: Any])?["flipSide"] as? Bool) ?? false
        cfg["flipSide"] = flipSide

        var counter = 0
        func materializeEntry(_ raw: Any, defaultRole: String) throws -> [String: Any]? {
            guard counter < 16 else { throw Self.err("一次最多上传 16 张图片") }
            var b64: String?
            var name = "img_\(counter + 1).png"
            var roleHint = defaultRole
            if let s = raw as? String {
                b64 = s
            } else if let dict = raw as? [String: Any] {
                b64 = (dict["dataUrl"] as? String) ?? (dict["imageDataUrl"] as? String) ?? (dict["imageBase64"] as? String) ?? (dict["base64"] as? String)
                if let n = dict["name"] as? String, !n.isEmpty { name = n }
                let manual = (dict["manualRole"] as? String) ?? ""
                let hint = (dict["roleHint"] as? String) ?? (dict["role"] as? String) ?? ""
                let picked = !manual.isEmpty ? manual : hint
                if !picked.isEmpty && picked != "auto" { roleHint = picked }
            }
            guard let b64, let data = VisionCutout.decodeBase64Image(b64), !data.isEmpty else { return nil }
            let ext = Self.sniffExtension(data)
            let fileURL = tmpDir.appendingPathComponent("in_\(counter)\(ext)")
            try data.write(to: fileURL)
            counter += 1
            return ["path": fileURL.path, "name": name, "roleHint": roleHint, "manualRole": roleHint]
        }

        if let facets = rawJSON["facets"] as? [String: Any] {
            var outFacets: [String: Any] = ["flipSide": flipSide]
            let roles = ["front", "left_side", "right_side", "back", "top", "face_closeup", "action", "side", "extras"]
            var anyFacet = false
            for r in roles {
                guard let val = facets[r] else { continue }
                let arr: [Any] = (val as? [Any]) ?? [val]
                var built: [[String: Any]] = []
                for item in arr {
                    if let m = try materializeEntry(item, defaultRole: r == "extras" ? "action" : r) {
                        built.append(m)
                    }
                }
                if !built.isEmpty { outFacets[r] = built; anyFacet = true }
            }
            if anyFacet {
                cfg["facets"] = outFacets
                if cfg["layout"] as? String == "auto" { cfg["layout"] = "faceted" }
                return cfg
            }
        }

        let rawFiles = (rawJSON["files"] as? [Any]) ?? (rawJSON["inputs"] as? [Any]) ?? []
        var inputs: [[String: Any]] = []
        for item in rawFiles {
            if let m = try materializeEntry(item, defaultRole: "") { inputs.append(m) }
        }
        guard !inputs.isEmpty else { throw Self.err("请先上传至少一张清晰照片") }
        cfg["inputs"] = inputs
        return cfg
    }

    private func runPhotoSynthesizer(pythonBin: String, scriptURL: URL, flag: String, config: [String: Any], tmpDir: URL) throws -> Data {
        let cfgURL = tmpDir.appendingPathComponent("cfg.json")
        let cfgData = try JSONSerialization.data(withJSONObject: config, options: [])
        try cfgData.write(to: cfgURL)

        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: pythonBin)
        proc.arguments = [scriptURL.path, flag, "--config", cfgURL.path]
        var env = ProcessInfo.processInfo.environment
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        proc.environment = env

        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe
        try proc.run()
        let outData = outPipe.fileHandleForReading.readDataToEndOfFile()
        let errData = errPipe.fileHandleForReading.readDataToEndOfFile()
        proc.waitUntilExit()

        let outStr = String(data: outData, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if let lastLine = outStr.split(separator: "\n").last, let lineData = lastLine.data(using: .utf8) {
            if proc.terminationStatus == 0 { return lineData }
            if let errObj = try? JSONSerialization.jsonObject(with: lineData) as? [String: Any],
               let msg = errObj["error"] as? String, !msg.isEmpty {
                throw Self.err(msg)
            }
        }
        let errText = String(data: errData, encoding: .utf8)?.prefix(200) ?? ""
        throw Self.err("图像分析处理失败：\(errText.isEmpty ? "请检查图片格式后重试" : String(errText))")
    }

    private static var cachedPythonBin: String?
    private static func findPythonWithThreeView() -> String? {
        if let cached = cachedPythonBin { return cached.isEmpty ? nil : cached }
        let candidates = [
            ProcessInfo.processInfo.environment["MEOW_PYTHON"],
            "/opt/anaconda3/bin/python3",
            "/opt/homebrew/bin/python3",
            "/usr/bin/python3",
            "/usr/local/bin/python3"
        ].compactMap { $0 }
        for path in candidates where FileManager.default.isExecutableFile(atPath: path) {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: path)
            p.arguments = ["-c", "import PIL.Image, numpy, scipy; print('OK')"]
            let pipe = Pipe()
            p.standardOutput = pipe
            p.standardError = FileHandle.nullDevice
            if (try? p.run()) != nil {
                p.waitUntilExit()
                if p.terminationStatus == 0 {
                    cachedPythonBin = path
                    return path
                }
            }
        }
        cachedPythonBin = ""
        return nil
    }

    private static func encodeWebP(srcPng: URL, dstWebp: URL, pythonBin: String) -> Bool {
        for cwebp in ["/opt/homebrew/bin/cwebp", "/usr/local/bin/cwebp"] where FileManager.default.isExecutableFile(atPath: cwebp) {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: cwebp)
            p.arguments = ["-quiet", "-q", "92", "-alpha_q", "100", srcPng.path, "-o", dstWebp.path]
            p.standardOutput = FileHandle.nullDevice
            p.standardError = FileHandle.nullDevice
            if (try? p.run()) != nil {
                p.waitUntilExit()
                if p.terminationStatus == 0 && FileManager.default.fileExists(atPath: dstWebp.path) { return true }
            }
        }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: pythonBin)
        p.arguments = ["-c", "import sys; from PIL import Image; Image.open(sys.argv[1]).save(sys.argv[2], 'WEBP', quality=92, method=4)", srcPng.path, dstWebp.path]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        if (try? p.run()) != nil {
            p.waitUntilExit()
            return p.terminationStatus == 0 && FileManager.default.fileExists(atPath: dstWebp.path)
        }
        return false
    }

    private static func sniffExtension(_ data: Data) -> String {
        let b = [UInt8](data.prefix(12))
        if b.count >= 12 && b[0] == 0x52 && b[1] == 0x49 && b[2] == 0x46 && b[3] == 0x46 && b[8] == 0x57 && b[9] == 0x45 { return ".webp" }
        if b.count >= 6 && b[0] == 0x47 && b[1] == 0x49 && b[2] == 0x46 { return ".gif" }
        if b.count >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF { return ".jpg" }
        return ".png"
    }

    private static func stitchFrames(_ frames: [String], cols: Int, rows: Int, fw: Int, fh: Int) throws -> Data {
        let sw = cols * fw, sh = rows * fh
        guard let ctx = CGContext(data: nil, width: sw, height: sh, bitsPerComponent: 8, bytesPerRow: sw * 4,
                                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { throw err("画布失败") }
        for (i, b64) in frames.prefix(cols * rows).enumerated() {
            if let d = VisionCutout.decodeBase64Image(b64), let cg = VisionCutout.loadCGImage(from: d) {
                ctx.draw(cg, in: CGRect(x: (i % cols) * fw, y: sh - (i / cols + 1) * fh, width: fw, height: fh))
            }
        }
        guard let out = ctx.makeImage(), let png = VisionCutout.encodePNG(out) else { throw err("编码失败") }
        return png
    }

    private static func makeThumbPNG(sheet: CGImage, cw: Int, ch: Int) -> Data? {
        guard let first = sheet.cropping(to: CGRect(x: 0, y: 0, width: max(1, cw), height: max(1, ch))) else { return nil }
        let c = VisionCutout.cropTransparentBounds(first, padding: 6) ?? first
        guard let ctx = CGContext(data: nil, width: 256, height: 256, bitsPerComponent: 8, bytesPerRow: 1024,
                                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        let sc = min(232.0 / CGFloat(max(1, c.width)), 232.0 / CGFloat(max(1, c.height)))
        let dw = CGFloat(c.width) * sc, dh = CGFloat(c.height) * sc
        ctx.interpolationQuality = .high
        ctx.draw(c, in: CGRect(x: (256 - dw) * 0.5, y: (256 - dh) * 0.5, width: dw, height: dh))
        return ctx.makeImage().flatMap { VisionCutout.encodePNG($0) }
    }

    private func atomicWriteJSON<T: Encodable>(_ val: T, to url: URL) throws {
        let enc = JSONEncoder(); enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        try atomicWriteData(try enc.encode(val), to: url)
    }

    private func atomicWriteData(_ data: Data, to url: URL) throws {
        let dir = url.deletingLastPathComponent()
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        let tmp = dir.appendingPathComponent(".\(url.lastPathComponent).tmp.\(UUID().uuidString)")
        try data.write(to: tmp, options: .atomic)
        if fm.fileExists(atPath: url.path) { _ = try fm.replaceItemAt(url, withItemAt: tmp) }
        else { try fm.moveItem(at: tmp, to: url) }
    }

    private static func err(_ m: String) -> NSError { NSError(domain: "PackStore", code: 400, userInfo: [NSLocalizedDescriptionKey: m]) }

    // MARK: - Cartoonization & Single-Row Redraw Pipeline

    public func detectCapabilities() -> [String: Any] {
        let pyReady = Self.findPythonWithThreeView() != nil
        let agyBin = Self.findAgyBinary()
        let agyReady = agyBin != nil
        let antigravityApp = Self.findInstalledAppURL(for: "antigravity") != nil
        let workbuddyApp = Self.findInstalledAppURL(for: "workbuddy") != nil
        let qoderApp = Self.findInstalledAppURL(for: "qoder") != nil
        let codexApp = Self.findInstalledAppURL(for: "codex") != nil
        let codexInstalled = codexApp || fm.fileExists(atPath: fm.homeDirectoryForCurrentUser.appendingPathComponent(".codex").path)
        let doubaoApp = Self.findInstalledAppURL(for: "doubao") != nil

        let clients: [[String: Any]] = [
            ["id": "antigravity", "name": "Antigravity", "mode": agyReady ? "direct" : "guided", "installed": antigravityApp || agyReady, "ready": agyReady, "canOpenApp": antigravityApp],
            ["id": "workbuddy", "name": "WorkBuddy", "mode": "guided", "installed": workbuddyApp, "ready": workbuddyApp, "canOpenApp": workbuddyApp],
            ["id": "qoder", "name": "Qoder", "mode": "guided", "installed": qoderApp, "ready": qoderApp, "canOpenApp": qoderApp],
            ["id": "codex", "name": "Codex", "mode": "guided", "installed": codexInstalled, "ready": codexInstalled, "canOpenApp": codexApp],
            ["id": "doubao", "name": "豆包", "mode": "guided", "installed": doubaoApp, "ready": doubaoApp, "canOpenApp": doubaoApp],
            ["id": "web", "name": "其他画图", "mode": "guided", "installed": true, "ready": true, "canOpenApp": false],
            ["id": "api", "name": "自填接口", "mode": "direct", "installed": true, "ready": true, "canOpenApp": false],
        ]
        return [
            "ok": true,
            "platform": "darwin",
            "pythonReady": pyReady,
            "agyAvailable": agyReady,
            "agyPath": agyBin ?? "",
            "clients": clients,
        ]
    }

    public func openInstalledApp(appId: String) throws -> [String: Any] {
        let norm = appId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let displayNames: [String: String] = [
            "antigravity": "Antigravity",
            "workbuddy": "WorkBuddy",
            "qoder": "Qoder",
            "codex": "Codex",
            "doubao": "豆包",
        ]
        guard let title = displayNames[norm] else {
            throw Self.err("不支持自动打开该软件")
        }
        guard let appURL = Self.findInstalledAppURL(for: norm) else {
            throw Self.err("本机暂未检测到 \(title)，请手动打开后拖入素材")
        }
        DispatchQueue.main.async {
            let cfg = NSWorkspace.OpenConfiguration()
            cfg.activates = true
            NSWorkspace.shared.openApplication(at: appURL, configuration: cfg, completionHandler: nil)
        }
        return ["ok": true, "opened": true, "appName": title, "appPath": appURL.path]
    }

    private func resolveCartoonSessionId(_ rawJSON: [String: Any]) -> String {
        if let raw = (rawJSON["sessionId"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
           !raw.isEmpty, Self.isValidIdentifier(raw) {
            return raw
        }
        return "cs-\(UUID().uuidString.lowercased().prefix(12))"
    }

    private func resolveFineBatchParams(_ rawJSON: [String: Any]) -> (mode: String, batchIndex: Int, batchTotal: Int) {
        let mode = ((rawJSON["mode"] as? String) == "full") ? "full" : "fast"
        let rawTotal = (rawJSON["batchTotal"] as? Int) ?? (mode == "full" ? 3 : 1)
        let rawIdx = (rawJSON["batchIndex"] as? Int) ?? 1
        let isFine3 = (rawTotal == 3) || (mode == "full" && (1...3).contains(rawIdx))
        return (isFine3 || mode == "full" ? "full" : "fast", (1...3).contains(rawIdx) ? rawIdx : 1, isFine3 ? 3 : 1)
    }

    public func prepareCartoonBundle(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        pruneStaleCartoonSessions()
        let catName = ((rawJSON["catName"] as? String) ?? (rawJSON["variantName"] as? String) ?? "猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let slug = Self.makeSafeSlug(catName, fallback: "cat")
        let stamp = Int(Date().timeIntervalSince1970) % 100_000
        let bundleDir = bundlesDir.appendingPathComponent("\(slug)-\(stamp)", isDirectory: true)
        let sessionId = resolveCartoonSessionId(rawJSON)
        let sessionDir = cartoonSessionsDir.appendingPathComponent(sessionId, isDirectory: true)
        let batch = resolveFineBatchParams(rawJSON)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-bundle-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: bundleDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: sessionDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        let inputs = (try? materializeUploadList(rawJSON: rawJSON, tmpDir: tmpDir)) ?? []
        let styleCfg = try resolveStyleRefConfig(rawJSON["styleRef"], tmpDir: tmpDir)

        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "bundle_dir": bundleDir.path,
            "session_id": sessionId,
            "session_dir": sessionDir.path,
            "mode": batch.mode,
            "batchIndex": batch.batchIndex,
            "batchTotal": batch.batchTotal,
            "client_id": (rawJSON["clientId"] as? String) ?? "workbuddy",
            "cat_name": catName.isEmpty ? "新猫咪" : catName,
            "trait": (rawJSON["trait"] as? String) ?? "",
            "custom_prompt": (rawJSON["customPrompt"] as? String) ?? "",
            "asymmetric": (rawJSON["asymmetric"] as? Bool) ?? true,
            "files": inputs,
            "inputs": inputs,
            "style_ref": styleCfg,
        ]
        var res = try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "prepare-bundle", config: cfg, tmpDir: tmpDir)
        let reveal = (rawJSON["revealInFinder"] as? Bool) != false
        var revealed = false
        if reveal {
            var toReveal: [URL] = []
            for key in ["styleImagePath", "subjectImagePath"] {
                if let p = res[key] as? String, !p.isEmpty, fm.fileExists(atPath: p) {
                    toReveal.append(URL(fileURLWithPath: p))
                }
            }
            if !toReveal.isEmpty {
                DispatchQueue.main.async { NSWorkspace.shared.activateFileViewerSelecting(toReveal) }
                revealed = true
            }
        }
        res["revealed"] = revealed
        return res
    }

    public func generateCartoon(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        pruneStaleCartoonSessions()
        let sessionId = resolveCartoonSessionId(rawJSON)
        let sessionDir = cartoonSessionsDir.appendingPathComponent(sessionId, isDirectory: true)
        let batch = resolveFineBatchParams(rawJSON)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-gen-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: sessionDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        let inputs = (try? materializeUploadList(rawJSON: rawJSON, tmpDir: tmpDir)) ?? []
        let styleCfg = try resolveStyleRefConfig(rawJSON["styleRef"], tmpDir: tmpDir)
        let provider = ((rawJSON["provider"] as? String) ?? "agy").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "session_id": sessionId,
            "session_dir": sessionDir.path,
            "provider": provider,
            "mode": batch.mode,
            "batchIndex": batch.batchIndex,
            "batchTotal": batch.batchTotal,
            "agyPath": Self.findAgyBinary() ?? "",
            "agy_bin": Self.findAgyBinary() ?? "",
            "cat_name": ((rawJSON["catName"] as? String) ?? "新猫咪").trimmingCharacters(in: .whitespacesAndNewlines),
            "trait": (rawJSON["trait"] as? String) ?? "",
            "custom_prompt": (rawJSON["customPrompt"] as? String) ?? "",
            "asymmetric": (rawJSON["asymmetric"] as? Bool) ?? true,
            "api_key": (rawJSON["apiKey"] as? String) ?? "",
            "base_url": (rawJSON["baseUrl"] as? String) ?? "",
            "model": (rawJSON["model"] as? String) ?? "",
            "files": inputs,
            "inputs": inputs,
            "style_ref": styleCfg,
        ]
        return try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "generate-cartoon", config: cfg, tmpDir: tmpDir)
    }

    public func importCartoonResult(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        pruneStaleCartoonSessions()
        let b64 = (rawJSON["imageDataUrl"] as? String) ?? (rawJSON["dataUrl"] as? String) ?? (rawJSON["imageBase64"] as? String) ?? ""
        guard let imgData = VisionCutout.decodeBase64Image(b64), !imgData.isEmpty else {
            throw Self.err("请先拖入或粘贴模型画好的卡通图片")
        }
        let sessionId = resolveCartoonSessionId(rawJSON)
        let sessionDir = cartoonSessionsDir.appendingPathComponent(sessionId, isDirectory: true)
        let batch = resolveFineBatchParams(rawJSON)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-imp-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: sessionDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        let ext = Self.sniffExtension(imgData)
        let inputURL = sessionDir.appendingPathComponent("raw_result_b\(batch.batchIndex)\(ext)")
        try imgData.write(to: inputURL)

        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "session_id": sessionId,
            "session_dir": sessionDir.path,
            "mode": batch.mode,
            "batchIndex": batch.batchIndex,
            "batchTotal": batch.batchTotal,
            "image_path": inputURL.path,
            "name": (rawJSON["name"] as? String) ?? "cartoon.png",
            "cat_name": (rawJSON["catName"] as? String) ?? "新猫咪",
        ]
        return try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "import-result", config: cfg, tmpDir: tmpDir)
    }

    public func commitCartoonSession(rawJSON: [String: Any]) throws -> (pack: PetPack, variant: PetVariant) {
        guard let sid = rawJSON["sessionId"] as? String, Self.isValidIdentifier(sid) else {
            throw Self.err("缺少有效的预览会话编号，请重新生成或拖入卡通图")
        }
        let sessionDir = cartoonSessionsDir.appendingPathComponent(sid, isDirectory: true)
        let metaURL = sessionDir.appendingPathComponent("session.json")
        guard let metaData = try? Data(contentsOf: metaURL),
              let meta = (try? JSONSerialization.jsonObject(with: metaData)) as? [String: Any] else {
            throw Self.err("该次卡通预览已过期，请重新生成或拖入卡通图")
        }

        let detectedKind = (meta["detectedKind"] as? String) ?? "quad-2x2"
        let rawPackId = (rawJSON["packId"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let packName = ((rawJSON["packName"] as? String) ?? (rawJSON["name"] as? String) ?? "我的猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let packId: String = {
            if !rawPackId.isEmpty && rawPackId != "__new__" && Self.isValidIdentifier(rawPackId) { return rawPackId }
            return Self.makeSafeSlug(packName, fallback: "my-cats")
        }()

        let catName = ((rawJSON["variantName"] as? String) ?? (rawJSON["name"] as? String) ?? "新猫咪").trimmingCharacters(in: .whitespacesAndNewlines)
        let rawVarId = (rawJSON["variantId"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let variantId = (!rawVarId.isEmpty && Self.isValidIdentifier(rawVarId))
            ? rawVarId
            : Self.makeSafeSlug(catName, fallback: "cat")
        let color = ((rawJSON["color"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false)
            ? (rawJSON["color"] as! String) : "#005B36"
        let asym = (rawJSON["asymmetric"] as? Bool) ?? true

        // 完整 8x11 或 4x3 成品精灵图直接入库，不重复二次变形
        if (detectedKind == "sheet-8x11" || detectedKind == "sheet-4x3"),
           let sheetPath = meta["sheetPath"] as? String, fm.fileExists(atPath: sheetPath),
           let sheetData = try? Data(contentsOf: URL(fileURLWithPath: sheetPath)) {
            let layout = detectedKind == "sheet-8x11" ? "codex-v2-8x11" : "compact-4x3"
            let req = ImportPackRequest(
                packId: packId, packName: packName, variantId: variantId, name: catName, variantName: catName,
                color: color, layout: layout, frameWidth: 192, frameHeight: 208,
                cols: layout == "codex-v2-8x11" ? 8 : 4, rows: layout == "codex-v2-8x11" ? 11 : 3,
                asymmetric: asym, activate: true,
                pngBase64: sheetData.base64EncodedString(), imageBase64: nil, spritesheetBase64: nil,
                thumbBase64: nil, framesBase64: nil
            )
            return try importPack(req)
        }

        guard let synthURL = synthesizerScriptURL, let pyBin = Self.findPythonWithThreeView() else {
            throw Self.err("本机合成环境暂未就绪")
        }
        guard let primaryFiles = meta["primaryFiles"] as? [[String: Any]], !primaryFiles.isEmpty else {
            throw Self.err("卡通预览图不完整，请重新生成")
        }

        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-commit-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        let outPng = tmpDir.appendingPathComponent("spritesheet.png")
        let outThumb = tmpDir.appendingPathComponent("thumb.png")
        var synthCfg: [String: Any] = [
            "layout": "auto",
            "inputs": primaryFiles,
            "atlas_png": outPng.path,
            "thumb": outThumb.path,
            "asymmetric": asym,
        ]
        if let aiSheets = meta["aiSheets"] as? [String: Any], !aiSheets.isEmpty {
            synthCfg["aiSheets"] = aiSheets
        }

        let stdoutData = try runPhotoSynthesizer(pythonBin: pyBin, scriptURL: synthURL, flag: "--build", config: synthCfg, tmpDir: tmpDir)
        guard let result = (try? JSONSerialization.jsonObject(with: stdoutData)) as? [String: Any],
              (result["ok"] as? Bool) == true, fm.fileExists(atPath: outPng.path) else {
            let errMsg = ((try? JSONSerialization.jsonObject(with: stdoutData)) as? [String: Any])?["error"] as? String
            throw Self.err(errMsg ?? "合成卡通动作失败，请重试")
        }

        let packDir = packsDir.appendingPathComponent(packId, isDirectory: true)
        var assetRel = "\(variantId)/spritesheet.webp"
        let thumbRel = "thumbs/\(variantId).png"
        let webpURL = tmpDir.appendingPathComponent("spritesheet.webp")
        if Self.encodeWebP(srcPng: outPng, dstWebp: webpURL, pythonBin: pyBin), let wd = try? Data(contentsOf: webpURL) {
            try atomicWriteData(wd, to: packDir.appendingPathComponent(assetRel))
        } else {
            assetRel = "\(variantId)/spritesheet.png"
            try atomicWriteData(try Data(contentsOf: outPng), to: packDir.appendingPathComponent(assetRel))
        }
        if fm.fileExists(atPath: outThumb.path), let td = try? Data(contentsOf: outThumb) {
            try atomicWriteData(td, to: packDir.appendingPathComponent(thumbRel))
        }

        let finalColor = (result["suggestedColor"] as? String).flatMap { color == "#005B36" ? $0 : color } ?? color
        let newVar = PetVariant(
            id: variantId, name: catName.isEmpty ? "新猫咪" : catName, color: finalColor,
            thumb: thumbRel, asset: assetRel, layout: "codex-v2-8x11",
            frameWidth: 192, frameHeight: 208, cols: 8, rows: 11, asymmetric: asym
        )
        let pjson = packDir.appendingPathComponent("pack.json")
        var pack: PetPack
        if let d = try? Data(contentsOf: pjson), var ex = try? JSONDecoder().decode(PetPack.self, from: d) {
            if let i = ex.variants.firstIndex(where: { $0.id == variantId }) { ex.variants[i] = newVar }
            else { ex.variants.append(newVar) }
            if !packName.isEmpty && (rawPackId.isEmpty || rawPackId == "__new__") {
                ex.name = packName; ex.slotLabel = packName
            }
            pack = ex
        } else {
            let t = packName.isEmpty ? "我的猫咪" : packName
            pack = PetPack(id: packId, name: t, slotLabel: t, type: "sprite", isTemplate: false, defaultVariant: variantId, variants: [newVar])
        }
        try atomicWriteJSON(pack.strippedForDisk(), to: pjson)
        reloadPacks()
        return (pack.enrichedForApi(), newVar)
    }

    public func prepareRowRedrawBundle(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        let (pack, variant, assetURL) = try resolveEditableVariant(rawJSON: rawJSON)
        let row = (rawJSON["row"] as? Int) ?? 0
        let rowCode = (rawJSON["rowCode"] as? String) ?? String(format: "R%02d", row)
        let stamp = Int(Date().timeIntervalSince1970) % 100_000
        let bundleDir = bundlesDir.appendingPathComponent("row-\(variant.id)-\(rowCode.lowercased())-\(stamp)", isDirectory: true)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-rowb-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: bundleDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        var refPath = ""
        if let refB64 = rawJSON["refImageDataUrl"] as? String, !refB64.isEmpty,
           let rd = VisionCutout.decodeBase64Image(refB64) {
            let u = tmpDir.appendingPathComponent("ref\(Self.sniffExtension(rd))")
            try rd.write(to: u); refPath = u.path
        }

        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "bundle_dir": bundleDir.path,
            "atlas_path": assetURL.path,
            "cat_name": variant.name,
            "row": row,
            "row_code": rowCode,
            "cols": variant.cols,
            "rows": variant.rows,
            "asymmetric": variant.asymmetric ?? true,
            "client_id": (rawJSON["clientId"] as? String) ?? "workbuddy",
            "instruction": (rawJSON["instruction"] as? String) ?? "",
            "ref_image_path": refPath,
            "pack_id": pack.id,
        ]
        var res = try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "prepare-row-bundle", config: cfg, tmpDir: tmpDir)
        let reveal = (rawJSON["revealInFinder"] as? Bool) != false
        var revealed = false
        if reveal {
            var urls: [URL] = []
            for k in ["anchorImagePath", "guideImagePath", "refImagePath"] {
                if let p = res[k] as? String, !p.isEmpty, fm.fileExists(atPath: p) {
                    urls.append(URL(fileURLWithPath: p))
                }
            }
            if !urls.isEmpty {
                DispatchQueue.main.async { NSWorkspace.shared.activateFileViewerSelecting(urls) }
                revealed = true
            }
        }
        res["revealed"] = revealed
        return res
    }

    public func generateRowRedraw(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        pruneStaleCartoonSessions()
        let (_, variant, assetURL) = try resolveEditableVariant(rawJSON: rawJSON)
        let row = (rawJSON["row"] as? Int) ?? 0
        let rowCode = (rawJSON["rowCode"] as? String) ?? String(format: "R%02d", row)
        let rowSessionId = "rs-\(UUID().uuidString.lowercased().prefix(12))"
        let sessionDir = cartoonSessionsDir.appendingPathComponent(rowSessionId, isDirectory: true)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-rowg-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: sessionDir, withIntermediateDirectories: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        var refPath = ""
        if let refB64 = rawJSON["refImageDataUrl"] as? String, !refB64.isEmpty,
           let rd = VisionCutout.decodeBase64Image(refB64) {
            let u = tmpDir.appendingPathComponent("ref\(Self.sniffExtension(rd))")
            try rd.write(to: u); refPath = u.path
        }

        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "row_session_id": rowSessionId,
            "row_session_dir": sessionDir.path,
            "atlas_path": assetURL.path,
            "cat_name": variant.name,
            "row": row,
            "row_code": rowCode,
            "cols": variant.cols,
            "rows": variant.rows,
            "asymmetric": (rawJSON["asymmetric"] as? Bool) ?? (variant.asymmetric ?? true),
            "provider": ((rawJSON["provider"] as? String) ?? "agy").lowercased(),
            "agyPath": Self.findAgyBinary() ?? "",
            "agy_bin": Self.findAgyBinary() ?? "",
            "instruction": (rawJSON["instruction"] as? String) ?? "",
            "ref_image_path": refPath,
            "api_key": (rawJSON["apiKey"] as? String) ?? "",
            "base_url": (rawJSON["baseUrl"] as? String) ?? "",
            "model": (rawJSON["model"] as? String) ?? "",
        ]
        return try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "generate-row", config: cfg, tmpDir: tmpDir)
    }

    public func applyRowRedraw(rawJSON: [String: Any]) throws -> [String: Any] {
        let (pyBin, cartoonURL, synthURL) = try requireCartoonToolchain()
        let (pack, variant, assetURL) = try resolveEditableVariant(rawJSON: rawJSON)
        let row = (rawJSON["row"] as? Int) ?? 0
        let rowCode = (rawJSON["rowCode"] as? String) ?? String(format: "R%02d", row)
        let tmpDir = fm.temporaryDirectory.appendingPathComponent("meow-rowa-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: tmpDir, withIntermediateDirectories: true)
        defer { try? fm.removeItem(at: tmpDir) }

        var rowSessionDir = ""
        var imagePath = ""
        if let rsid = rawJSON["rowSessionId"] as? String, Self.isValidIdentifier(rsid) {
            rowSessionDir = cartoonSessionsDir.appendingPathComponent(rsid, isDirectory: true).path
        } else if let b64 = (rawJSON["imageDataUrl"] as? String) ?? (rawJSON["dataUrl"] as? String) ?? (rawJSON["imageBase64"] as? String),
                  let d = VisionCutout.decodeBase64Image(b64), !d.isEmpty {
            let u = tmpDir.appendingPathComponent("row_in\(Self.sniffExtension(d))")
            try d.write(to: u); imagePath = u.path
        } else {
            throw Self.err("缺少待应用的重绘图片或预览编号")
        }

        let outPng = tmpDir.appendingPathComponent("updated_sheet.png")
        let outThumb = tmpDir.appendingPathComponent("updated_thumb.png")
        let cfg: [String: Any] = [
            "synthesizer_path": synthURL.path,
            "atlas_path": assetURL.path,
            "row": row,
            "row_code": rowCode,
            "cols": variant.cols,
            "rows": variant.rows,
            "row_session_dir": rowSessionDir,
            "image_path": imagePath,
            "out_png": outPng.path,
            "out_thumb": outThumb.path,
        ]
        let res = try runCartoonPipeline(pythonBin: pyBin, scriptURL: cartoonURL, action: "apply-row", config: cfg, tmpDir: tmpDir)
        guard fm.fileExists(atPath: outPng.path) else { throw Self.err("写回动作行失败") }

        let packDir = packsDir.appendingPathComponent(pack.id, isDirectory: true)
        let pjson = packDir.appendingPathComponent("pack.json")
        if assetURL.pathExtension.lowercased() == "webp" {
            let webpURL = tmpDir.appendingPathComponent("updated_sheet.webp")
            if Self.encodeWebP(srcPng: outPng, dstWebp: webpURL, pythonBin: pyBin), let wd = try? Data(contentsOf: webpURL) {
                try atomicWriteData(wd, to: assetURL)
            } else {
                try atomicWriteData(try Data(contentsOf: outPng), to: packDir.appendingPathComponent("\(variant.id)/spritesheet.png"))
                if let pd = try? Data(contentsOf: pjson), var p = try? JSONDecoder().decode(PetPack.self, from: pd),
                   let idx = p.variants.firstIndex(where: { $0.id == variant.id }) {
                    p.variants[idx].asset = "\(variant.id)/spritesheet.png"
                    try atomicWriteJSON(p.strippedForDisk(), to: pjson)
                }
            }
        } else {
            try atomicWriteData(try Data(contentsOf: outPng), to: assetURL)
        }
        if row == 0, fm.fileExists(atPath: outThumb.path), let td = try? Data(contentsOf: outThumb),
           let thumbRel = variant.thumb, let thumbURL = Self.resolveSafeChild(baseDir: packDir, relativePath: thumbRel) {
            try atomicWriteData(td, to: thumbURL)
        }
        reloadPacks()
        return res
    }

    // MARK: - Cartoon Pipeline Helpers

    private func requireCartoonToolchain() throws -> (pythonBin: String, cartoonURL: URL, synthURL: URL) {
        guard let pyBin = Self.findPythonWithThreeView() else {
            throw Self.err("本机 Python 图像环境（Pillow / NumPy / SciPy）暂未就绪")
        }
        guard let cartoonURL = cartoonScriptURL else {
            throw Self.err("未找到卡通转绘引擎 cartoon_pipeline.py")
        }
        guard let synthURL = synthesizerScriptURL else {
            throw Self.err("未找到本地多角度合成引擎 photo-synthesizer.py")
        }
        return (pyBin, cartoonURL, synthURL)
    }

    private func resolveEditableVariant(rawJSON: [String: Any]) throws -> (PetPack, PetVariant, URL) {
        guard let packId = rawJSON["packId"] as? String, Self.isValidIdentifier(packId),
              let variantId = rawJSON["variantId"] as? String, Self.isValidIdentifier(variantId) else {
            throw Self.err("目标猫咪标识无效")
        }
        let list = packs.isEmpty ? reloadPacks() : packs
        guard let pack = list.first(where: { $0.id == packId && $0.isTemplate != true }),
              let variant = pack.variants.first(where: { $0.id == variantId }),
              let assetURL = resolveSafeAssetURL(isTemplate: false, packId: pack.id, relativePath: variant.asset),
              fm.fileExists(atPath: assetURL.path) else {
            throw Self.err("未找到目标猫咪素材文件")
        }
        return (pack, variant, assetURL)
    }

    private func materializeUploadList(rawJSON: [String: Any], tmpDir: URL) throws -> [[String: Any]] {
        let cfg = try buildSynthesizerConfig(rawJSON: rawJSON, tmpDir: tmpDir)
        if let inputs = cfg["inputs"] as? [[String: Any]], !inputs.isEmpty {
            return inputs
        }
        if let facets = cfg["facets"] as? [String: Any] {
            var flat: [[String: Any]] = []
            for role in ["front", "left_side", "right_side", "back", "top", "face_closeup", "action", "side", "extras"] {
                if let arr = facets[role] as? [[String: Any]] { flat.append(contentsOf: arr) }
            }
            if !flat.isEmpty { return flat }
        }
        throw Self.err("请先上传至少一张猫咪照片")
    }

    private func resolveStyleRefConfig(_ rawStyleRef: Any?, tmpDir: URL) throws -> [String: Any] {
        let daheiDir = templateDir(packId: "dahei")
        let daheiSheet = daheiDir.appendingPathComponent("spritesheet.webp")
        let daheiThumb = daheiDir.appendingPathComponent("thumbs/dahei.png")
        let fallback: [String: Any] = [
            "type": "template",
            "name": "大黑",
            "style_text": "",
            "atlas_path": fm.fileExists(atPath: daheiSheet.path) ? daheiSheet.path : "",
            "path": fm.fileExists(atPath: daheiSheet.path) ? daheiSheet.path : daheiThumb.path,
            "thumb_path": fm.fileExists(atPath: daheiThumb.path) ? daheiThumb.path : "",
        ]
        guard let dict = rawStyleRef as? [String: Any] else { return fallback }
        let kind = ((dict["type"] as? String) ?? "template").lowercased()
        let styleText = ((dict["styleText"] as? String) ?? (dict["style_text"] as? String) ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if kind == "text-only" || kind == "none" {
            return [
                "type": "none",
                "name": styleText.isEmpty ? "自定义画风" : styleText,
                "style_text": styleText,
                "atlas_path": "",
                "path": "",
                "thumb_path": "",
            ]
        }
        if kind == "custom", let b64 = (dict["dataUrl"] as? String) ?? (dict["imageBase64"] as? String),
           let data = VisionCutout.decodeBase64Image(b64), !data.isEmpty {
            let customURL = tmpDir.appendingPathComponent("custom_style\(Self.sniffExtension(data))")
            try data.write(to: customURL)
            return ["type": "custom", "name": styleText.isEmpty ? "自定义画风" : styleText, "style_text": styleText, "atlas_path": "", "path": customURL.path, "thumb_path": customURL.path]
        }
        if kind == "variant",
           let pid = dict["packId"] as? String, let vid = dict["variantId"] as? String,
           Self.isValidIdentifier(pid), Self.isValidIdentifier(vid) {
            let (pack, variant, assetURL) = resolveVariant(packId: pid, variantId: vid)
            if let assetURL, fm.fileExists(atPath: assetURL.path) {
                let thumbURL = variant.thumb.flatMap { resolveSafeAssetURL(isTemplate: pack.isTemplate == true || pack.id == "dahei", packId: pack.id, relativePath: $0) }
                return [
                    "type": "variant",
                    "name": variant.name,
                    "style_text": styleText,
                    "atlas_path": assetURL.path,
                    "path": assetURL.path,
                    "thumb_path": thumbURL?.path ?? "",
                ]
            }
        }
        if !styleText.isEmpty {
            var enriched = fallback
            enriched["style_text"] = styleText
            return enriched
        }
        return fallback
    }

    private func runCartoonPipeline(pythonBin: String, scriptURL: URL, action: String, config: [String: Any], tmpDir: URL) throws -> [String: Any] {
        let cfgURL = tmpDir.appendingPathComponent("cartoon_cfg.json")
        let cfgData = try JSONSerialization.data(withJSONObject: config, options: [])
        try cfgData.write(to: cfgURL)

        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: pythonBin)
        proc.arguments = [scriptURL.path, "--action", action, "--config", cfgURL.path]
        var env = ProcessInfo.processInfo.environment
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        let homeBin = fm.homeDirectoryForCurrentUser.appendingPathComponent(".local/bin").path
        env["PATH"] = "\(homeBin):/opt/homebrew/bin:/usr/local/bin:\(env["PATH"] ?? "/usr/bin:/bin")"
        proc.environment = env

        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe
        try proc.run()
        let outData = outPipe.fileHandleForReading.readDataToEndOfFile()
        let errData = errPipe.fileHandleForReading.readDataToEndOfFile()
        proc.waitUntilExit()

        let outStr = String(data: outData, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if let lastLine = outStr.split(separator: "\n").last,
           let lineData = lastLine.data(using: .utf8),
           let parsed = (try? JSONSerialization.jsonObject(with: lineData)) as? [String: Any] {
            if proc.terminationStatus == 0 && (parsed["ok"] as? Bool) != false {
                return parsed
            }
            if let msg = parsed["error"] as? String, !msg.isEmpty {
                throw Self.err(msg)
            }
        }
        let errText = String(data: errData, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines).prefix(240) ?? ""
        throw Self.err(errText.isEmpty ? "卡通转绘处理失败，请重试" : String(errText))
    }

    private func pruneStaleCartoonSessions() {
        guard let items = try? fm.contentsOfDirectory(at: cartoonSessionsDir, includingPropertiesForKeys: [.contentModificationDateKey], options: [.skipsHiddenFiles]) else { return }
        let cutoff = Date().addingTimeInterval(-86_400)
        for url in items {
            if let vals = try? url.resourceValues(forKeys: [.contentModificationDateKey]),
               let mod = vals.contentModificationDate, mod < cutoff {
                try? fm.removeItem(at: url)
            }
        }
    }

    private static func findAgyBinary() -> String? {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let cands = [
            ProcessInfo.processInfo.environment["AGY_BIN"],
            "\(home)/.local/bin/agy",
            "/opt/homebrew/bin/agy",
            "/usr/local/bin/agy",
        ].compactMap { $0 }
        for path in cands where FileManager.default.isExecutableFile(atPath: path) {
            return path
        }
        return nil
    }

    private static func findInstalledAppURL(for id: String) -> URL? {
        let names: [String]
        switch id {
        case "antigravity": names = ["Antigravity.app"]
        case "workbuddy": names = ["WorkBuddy.app", "WorkBuddy AI.app"]
        case "qoder": names = ["Qoder.app"]
        case "codex": names = ["Codex.app"]
        case "doubao": names = ["Doubao.app", "豆包.app"]
        default: return nil
        }
        let roots = ["/Applications", FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Applications").path]
        for root in roots {
            for name in names {
                let p = "\(root)/\(name)"
                if FileManager.default.fileExists(atPath: p) {
                    return URL(fileURLWithPath: p)
                }
            }
        }
        return nil
    }
}
