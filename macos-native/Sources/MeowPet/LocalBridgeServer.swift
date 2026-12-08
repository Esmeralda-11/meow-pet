import Darwin
import Foundation

public typealias BridgeResponder = (Int, String, Data, [String: String]) -> Void

public protocol BridgeDelegate: AnyObject {
    var listenPort: Int { get }
    func healthSnapshot() -> HealthResponse
    func stateSnapshot() -> AppStateSnapshot
    func packsSnapshot() -> [PetPack]
    func reloadPacksFromDisk() -> [PetPack]
    func applySettingsPatch(_ patch: PetSettingsPatch) throws -> PetSettings
    func receiveEvent(_ event: PetEvent)
    func requestApproval(_ input: ApprovalRequestInput, respond: @escaping (String, Bool) -> Void)
    func respondApproval(id: String, decision: String) -> Bool
    func spawnTestSubagents() -> [SubagentItem]
    func clearSubagents() -> [SubagentItem]
    func resetCornerPosition()
    func openPacksDirectory()
    func quitApplication()
    func store() -> PackStore
    func notifyPackMutated(deletedPackId: String?, deletedVariantId: String?)
    func notifyPackMoved(fromPackId: String, fromVariantId: String, toPackId: String, toVariantId: String)
}

public final class LocalBridgeServer {
    public let port: UInt16
    private weak var delegate: BridgeDelegate?
    private let serverQueue = DispatchQueue(label: "meow.pet.http-bridge", qos: .userInteractive)
    private var listenFD: Int32 = -1
    private var acceptSource: DispatchSourceRead?

    public init(port: UInt16, delegate: BridgeDelegate) {
        self.port = port
        self.delegate = delegate
    }

    public func start() throws {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw Self.err("创建本地套接字失败") }
        var yes: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &yes, socklen_t(MemoryLayout<Int32>.size))
        _ = fcntl(fd, F_SETFL, fcntl(fd, F_GETFL, 0) | O_NONBLOCK)

        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = port.bigEndian
        addr.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))

        let bindRes = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        guard bindRes == 0 else {
            close(fd)
            throw Self.err("绑定回环端口 127.0.0.1:\(port) 失败 (errno=\(errno))")
        }
        guard Darwin.listen(fd, 64) == 0 else {
            close(fd)
            throw Self.err("监听回环端口失败")
        }
        self.listenFD = fd
        let source = DispatchSource.makeReadSource(fileDescriptor: fd, queue: serverQueue)
        source.setEventHandler { [weak self] in self?.acceptClients() }
        source.setCancelHandler { if fd >= 0 { close(fd) } }
        self.acceptSource = source
        source.resume()
    }

    public func stop() {
        acceptSource?.cancel()
        acceptSource = nil
        listenFD = -1
    }

    private func acceptClients() {
        while true {
            var clientAddr = sockaddr_in()
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            let cfd = withUnsafeMutablePointer(to: &clientAddr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.accept(listenFD, $0, &len) }
            }
            if cfd < 0 { break }
            var yes: Int32 = 1
            setsockopt(cfd, SOL_SOCKET, SO_NOSIGPIPE, &yes, socklen_t(MemoryLayout<Int32>.size))
            _ = fcntl(cfd, F_SETFL, fcntl(cfd, F_GETFL, 0) | O_NONBLOCK)
            handleConnection(fd: cfd)
        }
    }

    private let writeQueue = DispatchQueue(label: "meow.pet.http-write", qos: .userInitiated, attributes: .concurrent)

    private func handleConnection(fd: Int32) {
        var buffer = Data()
        var expectedTotal: Int?
        var headerEndIndex: Int?
        var finished = false
        var dispatched = false
        let readSrc = DispatchSource.makeReadSource(fileDescriptor: fd, queue: serverQueue)
        let readTimeout = DispatchSource.makeTimerSource(queue: serverQueue)

        let finishConn: BridgeResponder = { status, contentType, body, extraHeaders in
            self.serverQueue.async {
                if finished { return }
                finished = true
                readTimeout.cancel()
                readSrc.cancel()
                let p = self.port
                self.writeQueue.async {
                    Self.writeHTTPResponse(fd: fd, port: p, status: status, contentType: contentType, body: body, extraHeaders: extraHeaders)
                    close(fd)
                }
            }
        }

        readTimeout.schedule(deadline: .now() + .seconds(15))
        readTimeout.setEventHandler {
            if !finished && !dispatched {
                finished = true
                readTimeout.cancel()
                readSrc.cancel()
                close(fd)
            }
        }
        readTimeout.resume()

        readSrc.setEventHandler { [weak self] in
            guard let self, !finished, !dispatched else { return }
            var chunk = [UInt8](repeating: 0, count: 65_536)
            var sawEOF = false
            while true {
                let n = Darwin.read(fd, &chunk, chunk.count)
                if n > 0 {
                    buffer.append(chunk, count: n)
                    if buffer.count > 160_000_000 {
                        finishConn(413, "application/json; charset=utf-8", Self.jsonError("单次上传图片总体积过大，请适当精简数量或分辨率后再试"), [:])
                        return
                    }
                } else if n == 0 {
                    sawEOF = true
                    break
                } else {
                    if errno == EAGAIN || errno == EWOULDBLOCK { break }
                    finished = true; readTimeout.cancel(); readSrc.cancel(); close(fd); return
                }
            }

            if headerEndIndex == nil, let range = buffer.range(of: Data("\r\n\r\n".utf8)) {
                headerEndIndex = range.upperBound
                let hdrText = String(decoding: buffer[..<range.lowerBound], as: UTF8.self)
                var contentLen = 0
                for line in hdrText.split(separator: "\r\n").dropFirst() {
                    let parts = line.split(separator: ":", maxSplits: 1)
                    if parts.count == 2 && parts[0].trimmingCharacters(in: .whitespaces).lowercased() == "content-length" {
                        contentLen = Int(parts[1].trimmingCharacters(in: .whitespaces)) ?? 0
                    }
                }
                expectedTotal = range.upperBound + max(0, contentLen)
            }

            if let total = expectedTotal, let hEnd = headerEndIndex, buffer.count >= total {
                dispatched = true
                readTimeout.cancel()
                let hdrText = String(decoding: buffer[..<(hEnd - 4)], as: UTF8.self)
                let body = buffer.subdata(in: hEnd..<total)
                self.dispatchHTTPRequest(headerText: hdrText, body: body, respond: finishConn)
            } else if sawEOF {
                finished = true
                readTimeout.cancel()
                readSrc.cancel()
                close(fd)
            }
        }
        readSrc.resume()
    }

    private func isAllowedOrigin(_ origin: String?) -> Bool {
        guard let origin, !origin.isEmpty else { return true }
        let low = origin.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return low == "http://127.0.0.1:\(port)" || low == "http://localhost:\(port)" || low == "null"
    }

    private func dispatchHTTPRequest(headerText: String, body: Data, respond: @escaping BridgeResponder) {
        let lines = headerText.split(separator: "\r\n", omittingEmptySubsequences: false)
        let firstLine = lines.first.map(String.init) ?? ""
        let tokens = firstLine.split(separator: " ")
        guard tokens.count >= 2 else {
            respond(400, "application/json; charset=utf-8", Self.jsonError("无效 HTTP 请求"), [:])
            return
        }
        var originHeader: String?
        for line in lines.dropFirst() {
            let kv = line.split(separator: ":", maxSplits: 1)
            if kv.count == 2 && kv[0].trimmingCharacters(in: .whitespaces).lowercased() == "origin" {
                originHeader = kv[1].trimmingCharacters(in: .whitespaces)
            }
        }
        let method = String(tokens[0]).uppercased()
        let rawTarget = String(tokens[1])
        if !isAllowedOrigin(originHeader) {
            respond(403, "application/json; charset=utf-8", Self.jsonError("禁止跨站来源访问本地回环服务"), [:])
            return
        }
        if method == "OPTIONS" {
            let cors = originHeader.flatMap { isAllowedOrigin($0) ? $0 : nil } ?? "http://127.0.0.1:\(port)"
            respond(204, "text/plain", Data(), ["Access-Control-Allow-Origin": cors])
            return
        }
        if rawTarget.contains("..") || rawTarget.lowercased().contains("%2e%2e") {
            respond(403, "application/json; charset=utf-8", Self.jsonError("禁止越界路径访问"), [:])
            return
        }
        let parts = rawTarget.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false)
        let rawPath = String(parts[0]).removingPercentEncoding ?? String(parts[0])
        let query = parts.count > 1 ? String(parts[1]) : ""

        DispatchQueue.main.async { [weak self] in
            guard let self, let delegate = self.delegate else {
                respond(503, "application/json; charset=utf-8", Self.jsonError("服务尚未就绪"), [:])
                return
            }
            self.routeOnMain(method: method, path: rawPath, query: query, body: body, delegate: delegate, respond: respond)
        }
    }

    private func routeOnMain(
        method: String, path: String, query: String, body: Data,
        delegate: BridgeDelegate, respond: @escaping BridgeResponder
    ) {
        let dec = JSONDecoder()
        switch (method, path) {
        case ("GET", "/health"):
            Self.sendEncodable(delegate.healthSnapshot(), respond: respond)
        case ("GET", "/api/state"):
            Self.sendEncodable(delegate.stateSnapshot(), respond: respond)
        case ("GET", "/api/packs"):
            Self.sendJSONDict(["ok": true, "packs": Self.toJSONObject(delegate.packsSnapshot())], respond: respond)
        case ("POST", "/api/packs/reload"):
            let packs = delegate.reloadPacksFromDisk()
            Self.sendJSONDict(["ok": true, "packs": Self.toJSONObject(packs)], respond: respond)
        case ("POST", "/api/packs/open-dir"):
            delegate.openPacksDirectory()
            Self.sendJSONDict(["ok": true], respond: respond)
        case ("POST", "/api/settings"):
            do {
                let patch = body.isEmpty ? PetSettingsPatch() : try dec.decode(PetSettingsPatch.self, from: body)
                let updated = try delegate.applySettingsPatch(patch)
                Self.sendJSONDict(["ok": true, "settings": Self.toJSONObject(updated)], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/event"):
            do {
                let ev = try dec.decode(PetEvent.self, from: body)
                delegate.receiveEvent(ev)
                Self.sendJSONDict(["ok": true], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError("事件格式无效: \(error.localizedDescription)"), [:])
            }
        case ("POST", "/api/approval/request"):
            let input = (try? dec.decode(ApprovalRequestInput.self, from: body)) ?? ApprovalRequestInput()
            delegate.requestApproval(input) { decision, auto in
                Self.sendJSONDict(["ok": true, "decision": decision, "allowed": decision == "allow", "auto": auto], respond: respond)
            }
        case ("POST", "/api/approval/respond"):
            guard let input = try? dec.decode(ApprovalRespondInput.self, from: body) else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("缺少审批响应参数"), [:])
                return
            }
            let found = delegate.respondApproval(id: input.id, decision: input.decision)
            Self.sendJSONDict(["ok": found, "decision": input.decision], respond: respond)
        case ("POST", "/api/subagents/test"):
            let subs = delegate.spawnTestSubagents()
            Self.sendJSONDict(["ok": true, "subagents": Self.toJSONObject(subs)], respond: respond)
        case ("POST", "/api/subagents/clear"):
            let subs = delegate.clearSubagents()
            Self.sendJSONDict(["ok": true, "subagents": Self.toJSONObject(subs)], respond: respond)
        case ("POST", "/api/reset-position"):
            delegate.resetCornerPosition()
            Self.sendJSONDict(["ok": true], respond: respond)
        case ("POST", "/api/quit"):
            Self.sendJSONDict(["ok": true], respond: respond)
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(120)) { delegate.quitApplication() }
        case ("POST", "/api/workshop/cutout"):
            guard let req = try? dec.decode(CutoutRequest.self, from: body),
                  let imgData = VisionCutout.decodeBase64Image(req.imageBase64) else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("缺少有效 imageBase64"), [:])
                return
            }
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let res = try VisionCutout.cutout(imageData: imgData, tightCrop: req.crop ?? false, tolerance: req.tolerance ?? 34.0)
                    Self.sendJSONDict([
                        "ok": true, "pngBase64": res.pngData.base64EncodedString(),
                        "width": res.width, "height": res.height, "usedVision": res.usedVision
                    ], respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/analyze"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let resultData = try store.analyzeSmartImport(rawJSON: obj)
                    respond(200, "application/json; charset=utf-8", resultData, [:])
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/synthesize"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let activate = (obj["activate"] as? Bool) != false
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let (pack, variant, meta) = try store.synthesizeSmartImport(rawJSON: obj)
                    DispatchQueue.main.async {
                        if activate {
                            var patch = PetSettingsPatch()
                            patch.packId = pack.id; patch.variantId = variant.id; patch.petHidden = false
                            _ = try? delegate.applySettingsPatch(patch)
                        } else {
                            delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                        }
                        Self.sendJSONDict([
                            "ok": true,
                            "pack": Self.toJSONObject(pack),
                            "variant": Self.toJSONObject(variant),
                            "mode": meta["mode"] ?? "multi-view",
                            "modeLabel": meta["modeLabel"] ?? "多图合成",
                            "warnings": meta["warnings"] ?? []
                        ], respond: respond)
                    }
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/import"):
            do {
                let req = try dec.decode(ImportPackRequest.self, from: body)
                let (pack, variant) = try delegate.store().importPack(req)
                if req.activate != false {
                    var patch = PetSettingsPatch()
                    patch.packId = pack.id; patch.variantId = variant.id; patch.petHidden = false
                    _ = try? delegate.applySettingsPatch(patch)
                } else {
                    delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                }
                Self.sendJSONDict(["ok": true, "pack": Self.toJSONObject(pack), "variant": Self.toJSONObject(variant)], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/pack/rename"):
            do {
                let req = try dec.decode(PackManageRequest.self, from: body)
                try delegate.store().renamePack(req)
                delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                Self.sendJSONDict(["ok": true, "packs": Self.toJSONObject(delegate.packsSnapshot())], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/pack/move"):
            do {
                let req = try dec.decode(PackManageRequest.self, from: body)
                let moved = try delegate.store().moveVariant(req)
                delegate.notifyPackMoved(fromPackId: moved.fromPackId, fromVariantId: moved.fromVariantId, toPackId: moved.toPackId, toVariantId: moved.toVariantId)
                Self.sendJSONDict([
                    "ok": true,
                    "packs": Self.toJSONObject(delegate.packsSnapshot()),
                    "moved": [
                        "fromPackId": moved.fromPackId,
                        "fromVariantId": moved.fromVariantId,
                        "toPackId": moved.toPackId,
                        "toVariantId": moved.toVariantId
                    ]
                ], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/pack/delete"):
            do {
                let req = try dec.decode(PackManageRequest.self, from: body)
                try delegate.store().deletePack(req)
                delegate.notifyPackMutated(deletedPackId: req.packId, deletedVariantId: req.variantId)
                Self.sendJSONDict(["ok": true, "packs": Self.toJSONObject(delegate.packsSnapshot())], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/pack/restore-dahei"):
            do {
                _ = try delegate.store().restoreInitialDahei()
                delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                Self.sendJSONDict(["ok": true, "packs": Self.toJSONObject(delegate.packsSnapshot())], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/frame/edit"):
            do {
                let req = try dec.decode(FrameEditRequest.self, from: body)
                try delegate.store().editFrame(req)
                delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                Self.sendJSONDict(["ok": true], respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("GET", "/api/workshop/template-guide"):
            let layout = Self.queryValue(query, key: "layout") ?? "compact-4x3"
            Self.sendJSONDict(delegate.store().templateGuide(layout: layout), respond: respond)
        case ("GET", "/api/workshop/capabilities"):
            Self.sendJSONDict(delegate.store().detectCapabilities(), respond: respond)
        case ("POST", "/api/workshop/open-app"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any],
                  let appId = obj["appId"] as? String else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("缺少软件标识"), [:])
                return
            }
            do {
                Self.sendJSONDict(try delegate.store().openInstalledApp(appId: appId), respond: respond)
            } catch {
                respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
            }
        case ("POST", "/api/workshop/cartoon/prepare-bundle"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    Self.sendJSONDict(try store.prepareCartoonBundle(rawJSON: obj), respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/cartoon/generate"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    Self.sendJSONDict(try store.generateCartoon(rawJSON: obj), respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/cartoon/import-result"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    Self.sendJSONDict(try store.importCartoonResult(rawJSON: obj), respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/cartoon/commit"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let activate = (obj["activate"] as? Bool) != false
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let (pack, variant) = try store.commitCartoonSession(rawJSON: obj)
                    DispatchQueue.main.async {
                        if activate {
                            var patch = PetSettingsPatch()
                            patch.packId = pack.id; patch.variantId = variant.id; patch.petHidden = false
                            _ = try? delegate.applySettingsPatch(patch)
                        } else {
                            delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                        }
                        Self.sendJSONDict([
                            "ok": true,
                            "pack": Self.toJSONObject(pack),
                            "variant": Self.toJSONObject(variant)
                        ], respond: respond)
                    }
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/row-redraw/prepare-bundle"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    Self.sendJSONDict(try store.prepareRowRedrawBundle(rawJSON: obj), respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/row-redraw/generate"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    Self.sendJSONDict(try store.generateRowRedraw(rawJSON: obj), respond: respond)
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/row-redraw/apply"):
            guard let obj = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式无效"), [:])
                return
            }
            let store = delegate.store()
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    let res = try store.applyRowRedraw(rawJSON: obj)
                    DispatchQueue.main.async {
                        delegate.notifyPackMutated(deletedPackId: nil, deletedVariantId: nil)
                        Self.sendJSONDict(res, respond: respond)
                    }
                } catch {
                    respond(400, "application/json; charset=utf-8", Self.jsonError(error.localizedDescription), [:])
                }
            }
        case ("POST", "/api/workshop/ai-generate"):
            guard let req = try? dec.decode(AiGenerateRequest.self, from: body) else {
                respond(400, "application/json; charset=utf-8", Self.jsonError("请求格式错误"), [:])
                return
            }
            Self.proxyAiGenerate(req: req, store: delegate.store(), respond: respond)
        default:
            if method == "GET" {
                serveStaticAsset(path: path, store: delegate.store(), respond: respond)
            } else {
                respond(404, "application/json; charset=utf-8", Self.jsonError("接口不存在: \(path)"), [:])
            }
        }
    }

    private func serveStaticAsset(path: String, store: PackStore, respond: @escaping BridgeResponder) {
        var fileURL: URL?
        var cacheHeader = "no-cache"
        if path == "/" || path == "/workshop" || path == "/workshop/" {
            fileURL = store.workshopDir.appendingPathComponent("index.html")
        } else if path.hasPrefix("/workshop/") {
            let rel = String(path.dropFirst("/workshop/".count))
            fileURL = PackStore.resolveSafeChild(baseDir: store.workshopDir, relativePath: rel)
        } else if path.hasPrefix("/templates/") {
            let rest = path.dropFirst("/templates/".count).split(separator: "/", maxSplits: 1).map(String.init)
            if rest.count == 2 {
                fileURL = store.resolveSafeAssetURL(isTemplate: true, packId: rest[0], relativePath: rest[1])
                cacheHeader = "public, max-age=300"
            }
        } else if path.hasPrefix("/local-packs/") {
            let rest = path.dropFirst("/local-packs/".count).split(separator: "/", maxSplits: 1).map(String.init)
            if rest.count == 2 {
                fileURL = store.resolveSafeAssetURL(isTemplate: false, packId: rest[0], relativePath: rest[1])
                cacheHeader = "no-store"
            }
        }
        guard let url = fileURL, let data = try? Data(contentsOf: url) else {
            respond(404, "application/json; charset=utf-8", Self.jsonError("未找到静态资源"), [:])
            return
        }
        respond(200, Self.mimeType(for: url.pathExtension), data, ["Cache-Control": cacheHeader])
    }

    private static func isSafeExternalHttpsURL(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "https", let host = url.host?.lowercased(), !host.isEmpty else { return false }
        if host == "localhost" || host == "127.0.0.1" || host == "::1" || host.hasSuffix(".local") || host.hasPrefix("10.") || host.hasPrefix("192.168.") || host.hasPrefix("169.254.") || host.hasPrefix("172.") {
            return false
        }
        return true
    }

    private static func proxyAiGenerate(req: AiGenerateRequest, store: PackStore, respond: @escaping BridgeResponder) {
        let key = (req.apiKey ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else {
            respond(401, "application/json; charset=utf-8", jsonError("请填写生图接口密钥"), [:])
            return
        }
        let provider = (req.provider ?? "gemini").lowercased()
        let basePrompt = req.prompt ?? "请按大黑模板绘制纯白底猫咪精灵图"
        let prompt = req.row != nil ? "\(basePrompt)（仅重绘第 \(req.row!) 行动作）" : basePrompt
        let refB64 = req.referenceImageBase64 ?? req.imageBase64

        var urlReq: URLRequest
        if provider == "openai-compatible" {
            let base = ((req.baseUrl ?? "").isEmpty ? "https://api.openai.com/v1" : req.baseUrl!).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            guard let url = URL(string: "\(base)/images/generations"), isSafeExternalHttpsURL(url) else {
                respond(400, "application/json; charset=utf-8", jsonError("接口地址必须为合法公网 HTTPS 地址"), [:])
                return
            }
            urlReq = URLRequest(url: url, timeoutInterval: 90)
            urlReq.httpMethod = "POST"
            urlReq.setValue("application/json", forHTTPHeaderField: "Content-Type")
            urlReq.setValue("Bearer \(key)", forHTTPHeaderField: "Authorization")
            let payload: [String: Any] = ["model": (req.model?.isEmpty == false ? req.model! : "gpt-image-1"), "prompt": prompt, "response_format": "b64_json"]
            urlReq.httpBody = try? JSONSerialization.data(withJSONObject: payload)
        } else {
            let base = ((req.baseUrl ?? "").isEmpty ? "https://generativelanguage.googleapis.com" : req.baseUrl!).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            let model = (req.model?.isEmpty == false) ? req.model! : "gemini-2.5-flash-image-preview"
            guard let url = URL(string: "\(base)/v1beta/models/\(model):generateContent"), isSafeExternalHttpsURL(url) else {
                respond(400, "application/json; charset=utf-8", jsonError("Gemini 接口地址必须为合法公网 HTTPS 地址"), [:])
                return
            }
            urlReq = URLRequest(url: url, timeoutInterval: 90)
            urlReq.httpMethod = "POST"
            urlReq.setValue("application/json", forHTTPHeaderField: "Content-Type")
            urlReq.setValue(key, forHTTPHeaderField: "x-goog-api-key")
            var parts: [[String: Any]] = [["text": prompt]]
            let daheiThumb = store.templateDir(packId: "dahei").appendingPathComponent("thumbs/dahei.png")
            if let tplData = try? Data(contentsOf: daheiThumb) {
                parts.append(["inlineData": ["mimeType": "image/png", "data": tplData.base64EncodedString()]])
            }
            if let refB64, !refB64.isEmpty, let clean = VisionCutout.decodeBase64Image(refB64) {
                parts.append(["inlineData": ["mimeType": "image/png", "data": clean.base64EncodedString()]])
            }
            let payload: [String: Any] = [
                "contents": [["parts": parts]],
                "generationConfig": ["responseModalities": ["TEXT", "IMAGE"]]
            ]
            urlReq.httpBody = try? JSONSerialization.data(withJSONObject: payload)
        }

        URLSession.shared.dataTask(with: urlReq) { data, response, err in
            let code = (response as? HTTPURLResponse)?.statusCode ?? 502
            guard err == nil, let data else {
                respond(502, "application/json; charset=utf-8", jsonError("连接生图接口超时或失败"), [:])
                return
            }
            guard code >= 200 && code < 300,
                  let json = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
                respond(code, "application/json; charset=utf-8", jsonError("上游生图服务返回状态码 \(code)"), [:])
                return
            }
            if let dataArr = json["data"] as? [[String: Any]], let b64 = dataArr.first?["b64_json"] as? String {
                sendJSONDict(["ok": true, "pngBase64": b64, "imageBase64": b64], respond: respond)
                return
            }
            if let cands = json["candidates"] as? [[String: Any]],
               let content = cands.first?["content"] as? [String: Any],
               let parts = content["parts"] as? [[String: Any]] {
                for p in parts {
                    if let inline = (p["inlineData"] ?? p["inline_data"]) as? [String: Any],
                       let b64 = inline["data"] as? String {
                        sendJSONDict(["ok": true, "pngBase64": b64, "imageBase64": b64], respond: respond)
                        return
                    }
                }
            }
            respond(502, "application/json; charset=utf-8", jsonError("生图模型未返回图像数据"), [:])
        }.resume()
    }

    private static func writeHTTPResponse(fd: Int32, port: UInt16, status: Int, contentType: String, body: Data, extraHeaders: [String: String]) {
        let reason: String = switch status {
        case 200: "OK"; case 204: "No Content"; case 400: "Bad Request"; case 401: "Unauthorized"
        case 403: "Forbidden"; case 404: "Not Found"; case 413: "Payload Too Large"; default: "Server Response"
        }
        var hdr = "HTTP/1.1 \(status) \(reason)\r\n"
        hdr += "Content-Type: \(contentType)\r\n"
        hdr += "Content-Length: \(body.count)\r\n"
        hdr += "Connection: close\r\n"
        if extraHeaders["Access-Control-Allow-Origin"] == nil {
            hdr += "Access-Control-Allow-Origin: http://127.0.0.1:\(port)\r\n"
        }
        hdr += "Access-Control-Allow-Methods: GET, POST, OPTIONS\r\n"
        hdr += "Access-Control-Allow-Headers: Content-Type\r\n"
        hdr += "X-Content-Type-Options: nosniff\r\n"
        for (k, v) in extraHeaders { hdr += "\(k): \(v)\r\n" }
        hdr += "\r\n"

        var out = Data(hdr.utf8)
        out.append(body)
        let deadline = CFAbsoluteTimeGetCurrent() + 10.0
        out.withUnsafeBytes { rawBuf in
            guard let base = rawBuf.baseAddress else { return }
            var sent = 0
            while sent < out.count {
                let n = Darwin.write(fd, base.advanced(by: sent), out.count - sent)
                if n > 0 { sent += n }
                else if n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK) {
                    if CFAbsoluteTimeGetCurrent() > deadline { break }
                    usleep(2_000)
                } else { break }
            }
        }
    }

    private static func sendEncodable<T: Encodable>(_ val: T, respond: BridgeResponder) {
        let data = (try? JSONEncoder().encode(val)) ?? Data("{\"ok\":false}".utf8)
        respond(200, "application/json; charset=utf-8", data, ["Cache-Control": "no-store"])
    }

    private static func sendJSONDict(_ dict: [String: Any], respond: BridgeResponder) {
        let data = (try? JSONSerialization.data(withJSONObject: dict)) ?? Data("{\"ok\":true}".utf8)
        respond(200, "application/json; charset=utf-8", data, ["Cache-Control": "no-store"])
    }

    private static func toJSONObject<T: Encodable>(_ val: T) -> Any {
        guard let d = try? JSONEncoder().encode(val),
              let obj = try? JSONSerialization.jsonObject(with: d) else { return [] }
        return obj
    }

    private static func jsonError(_ msg: String) -> Data {
        (try? JSONSerialization.data(withJSONObject: ["ok": false, "error": msg])) ?? Data("{\"ok\":false}".utf8)
    }

    private static func queryValue(_ query: String, key: String) -> String? {
        for pair in query.split(separator: "&") {
            let kv = pair.split(separator: "=", maxSplits: 1)
            if kv.count == 2 && String(kv[0]) == key {
                return String(kv[1]).removingPercentEncoding ?? String(kv[1])
            }
        }
        return nil
    }

    private static func mimeType(for ext: String) -> String {
        switch ext.lowercased() {
        case "html": return "text/html; charset=utf-8"
        case "css": return "text/css; charset=utf-8"
        case "js", "mjs": return "text/javascript; charset=utf-8"
        case "json": return "application/json; charset=utf-8"
        case "png": return "image/png"
        case "webp": return "image/webp"
        case "gif": return "image/gif"
        case "jpg", "jpeg": return "image/jpeg"
        case "svg": return "image/svg+xml"
        default: return "application/octet-stream"
        }
    }

    private static func err(_ message: String) -> NSError {
        NSError(domain: "LocalBridgeServer", code: 500, userInfo: [NSLocalizedDescriptionKey: message])
    }
}
