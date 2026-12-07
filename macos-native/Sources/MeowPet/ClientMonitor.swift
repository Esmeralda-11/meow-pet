import Foundation
import SQLite3

// MARK: - Protobuf Wire Decoder (Exact Telemetry Paths, Zero Subprocesses)

private enum ProtoValue {
    case varint(UInt64)
    case bytes(Data)
}

private struct DecodedGenMetadata {
    var contextUsed: Int = 0
    var contextLimit: Int = 0
    var ttftDur: Double = 0
    var streamDur: Double = 0
    var outTokens: Int = 0
}

private struct DecodedStepTelemetry {
    var contextUsed: Int = 0
    var contextLimit: Int = 256_000
    var contextPercent: Double = 0
    var overallTokPerSec: Double = 0
    var streamTokPerSec: Double = 0
    var ttftSec: Double = 0
    var outputTokens: Int = 0
    var inputTokens: Int = 0
    var cacheReadTokens: Int = 0
    var compacted: Bool = false
}

// MARK: - Native ClientMonitor (Antigravity SQLite + Transcript + Swarm + Codex)

public final class ClientMonitor {
    public var onTelemetry: ((String, TelemetryPatch) -> Void)?
    public var onSubagents: (([SubagentItem]) -> Void)?
    public var onActivityStatus: ((String, String) -> Void)?
    public var onActivityEvent: ((ClientActivityEvent) -> Void)?

    private static let defaultContextLimit = 256_000

    private let fm = FileManager.default
    private let queue = DispatchQueue(label: "meow.pet.client-monitor", qos: .utility)
    private var watchers: [DispatchSourceFileSystemObject] = []
    private var pollTimer: DispatchSourceTimer?
    private var isPaused = true
    private var clientFilter = "auto"

    private var dbSigCache: [String: String] = [:]
    private var transcriptOffsets: [String: UInt64] = [:]
    private var codexMtimeCache: [String: Date] = [:]

    private var activeConversationId: String?
    private var activeBrainRoot: URL?
    private var lastActivityAt: Date?
    private var lastActiveSource: String?
    private var lastEmittedStatus: String = "IDLE"
    private var lastSubagentSnapshotKey: String = ""

    private var transcriptSubagents: [String: SubagentItem] = [:]
    private var swarmSubagents: [String: SubagentItem] = [:]
    private var retiredSubagentIds: Set<String> = []
    private var closedSwarmCoordinators: Set<String> = []
    private var nextSlotCounter: Int = 0
    private var allocatedSlots: [String: Int] = [:]

    public init() {}

    public func updateState(petHidden: Bool, clientFilter: String) {
        queue.async { [weak self] in
            guard let self else { return }
            self.clientFilter = clientFilter
            if petHidden || clientFilter == "standalone" {
                self.stopInternal()
            } else if self.isPaused {
                self.startInternal()
            }
        }
    }

    public func stop() {
        queue.async { [weak self] in self?.stopInternal() }
    }

    private func stopInternal() {
        isPaused = true
        pollTimer?.cancel(); pollTimer = nil
        watchers.forEach { $0.cancel() }; watchers.removeAll()
    }

    private func startInternal() {
        stopInternal()
        isPaused = false
        let home = fm.homeDirectoryForCurrentUser
        let watchRels = [
            ".gemini/antigravity/conversations",
            ".gemini/antigravity-cli/conversations",
            ".codex/sessions"
        ]
        for rel in watchRels {
            let dir = home.appendingPathComponent(rel)
            guard fm.fileExists(atPath: dir.path) else { continue }
            let fd = open(dir.path, O_EVTONLY)
            if fd >= 0 {
                let src = DispatchSource.makeFileSystemObjectSource(
                    fileDescriptor: fd,
                    eventMask: [.write, .extend, .rename],
                    queue: queue
                )
                src.setEventHandler { [weak self] in self?.scanIncremental() }
                src.setCancelHandler { close(fd) }
                src.resume()
                watchers.append(src)
            }
        }
        // Low-overhead fallback timer (FSEvents handles real-time changes immediately)
        let t = DispatchSource.makeTimerSource(queue: queue)
        t.schedule(deadline: .now() + .seconds(1), repeating: .seconds(8), leeway: .seconds(2))
        t.setEventHandler { [weak self] in self?.scanIncremental() }
        pollTimer = t
        t.resume()
    }

    private func scanIncremental() {
        guard !isPaused else { return }
        if clientFilter == "auto" || clientFilter == "antigravity" {
            scanAntigravity()
        }
        if clientFilter == "auto" || clientFilter == "codex" {
            scanCodexSessions()
        }
    }

    // MARK: - Antigravity SQLite + Transcript + Swarm

    private func scanAntigravity() {
        let home = fm.homeDirectoryForCurrentUser
        let roots: [(convDir: URL, brainDir: URL)] = [
            (home.appendingPathComponent(".gemini/antigravity/conversations"),
             home.appendingPathComponent(".gemini/antigravity/brain")),
            (home.appendingPathComponent(".gemini/antigravity-cli/conversations"),
             home.appendingPathComponent(".gemini/antigravity-cli/brain"))
        ]

        let activeCutoff = Date().addingTimeInterval(-180)
        var newestDB: (url: URL, brainRoot: URL, mtime: Date, cid: String)?

        for pair in roots where fm.fileExists(atPath: pair.convDir.path) {
            guard let items = try? fm.contentsOfDirectory(
                at: pair.convDir,
                includingPropertiesForKeys: [.contentModificationDateKey],
                options: [.skipsHiddenFiles]
            ) else { continue }
            for item in items {
                let ext = item.pathExtension.lowercased()
                guard ext == "db" || ext == "sqlite" else { continue }
                let m1 = (try? item.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate
                let walURL = URL(fileURLWithPath: item.path + "-wal")
                let m2 = (try? walURL.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate
                guard let latest = [m1, m2].compactMap({ $0 }).max() else { continue }
                if newestDB == nil || latest > newestDB!.mtime {
                    newestDB = (item, pair.brainDir, latest, item.deletingPathExtension().lastPathComponent)
                }
            }
        }

        if let db = newestDB {
            let isFresh = db.mtime >= activeCutoff
            if activeConversationId != db.cid {
                activeConversationId = db.cid
                activeBrainRoot = db.brainRoot
                transcriptSubagents.removeAll()
                swarmSubagents.removeAll()
                publishMergedSubagents()
            }

            let sig = sqliteMtimeSignature(db.url)
            if !sig.isEmpty && dbSigCache[db.url.path] != sig {
                dbSigCache[db.url.path] = sig
                if isFresh {
                    lastActivityAt = Date()
                    lastActiveSource = "antigravity"
                }
                if let decoded = inspectAntigravitySQLite(url: db.url) {
                    emitTelemetry(source: "antigravity", decoded: decoded)
                }
            }

            let transcriptURL = db.brainRoot
                .appendingPathComponent(db.cid)
                .appendingPathComponent(".system_generated/logs/transcript.jsonl")
            if fm.fileExists(atPath: transcriptURL.path) {
                tailReadTranscriptJSONL(url: transcriptURL, conversationId: db.cid)
            }
            pollSwarmDirectory(brainRoot: db.brainRoot, coordinatorId: db.cid)
        }

        if let prev = lastActivityAt, lastActiveSource == "antigravity",
           Date().timeIntervalSince(prev) > 35, lastEmittedStatus != "IDLE" {
            lastActivityAt = nil
            emitActivity(ClientActivityEvent(source: "antigravity", status: "IDLE", badge: "待机"))
        }
    }

    private func sqliteMtimeSignature(_ dbURL: URL) -> String {
        guard let a = try? fm.attributesOfItem(atPath: dbURL.path) else { return "" }
        let m1 = (a[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0
        let s1 = (a[.size] as? NSNumber)?.int64Value ?? 0
        var m2: Double = 0, s2: Int64 = 0
        let walPath = dbURL.path + "-wal"
        if let wa = try? fm.attributesOfItem(atPath: walPath) {
            m2 = (wa[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0
            s2 = (wa[.size] as? NSNumber)?.int64Value ?? 0
        }
        return "\(Int64(m1 * 1000)):\(s1):\(Int64(m2 * 1000)):\(s2)"
    }

    private func inspectAntigravitySQLite(url: URL) -> DecodedStepTelemetry? {
        var db: OpaquePointer?
        guard sqlite3_open_v2(url.path, &db, SQLITE_OPEN_READONLY | SQLITE_OPEN_NOMUTEX, nil) == SQLITE_OK, let db else {
            if let db { sqlite3_close(db) }
            return nil
        }
        defer { sqlite3_close(db) }
        sqlite3_busy_timeout(db, 120)

        var parsedGens: [DecodedGenMetadata] = []
        var stmt: OpaquePointer?
        let genSQL = "SELECT idx, data FROM gen_metadata WHERE data IS NOT NULL AND length(data) < 20000 ORDER BY idx DESC LIMIT 8;"
        if sqlite3_prepare_v2(db, genSQL, -1, &stmt, nil) == SQLITE_OK, let stmt {
            while sqlite3_step(stmt) == SQLITE_ROW {
                if let ptr = sqlite3_column_blob(stmt, 1) {
                    let count = max(0, Int(sqlite3_column_bytes(stmt, 1)))
                    let data = Data(bytes: ptr, count: count)
                    if let g = Self.decodeGenMetadataBlob(data), g.contextLimit > 0 {
                        parsedGens.append(g)
                    }
                }
            }
            sqlite3_finalize(stmt)
        }
        let bestGen = parsedGens.first

        var steps: [(idx: Int, stepType: Int, meta: Data?)] = []
        let stepSQL = "SELECT idx, step_type, metadata FROM steps WHERE (metadata IS NOT NULL AND length(metadata) > 40) OR step_type = 23 ORDER BY idx DESC LIMIT 12;"
        if sqlite3_prepare_v2(db, stepSQL, -1, &stmt, nil) == SQLITE_OK, let stmt {
            while sqlite3_step(stmt) == SQLITE_ROW {
                let idx = Int(sqlite3_column_int(stmt, 0))
                let st = Int(sqlite3_column_int(stmt, 1))
                var data: Data?
                if let ptr = sqlite3_column_blob(stmt, 2) {
                    let count = max(0, Int(sqlite3_column_bytes(stmt, 2)))
                    if count > 0 { data = Data(bytes: ptr, count: count) }
                }
                steps.append((idx, st, data))
            }
            sqlite3_finalize(stmt)
        }

        for row in steps {
            let rawParsed = row.meta.flatMap { Self.decodeStepMetadataBlob($0, genInfo: nil) }
            if row.stepType == 23 {
                let limit = bestGen?.contextLimit ?? (((rawParsed?.inputTokens ?? 0) > Self.defaultContextLimit) ? 512_000 : Self.defaultContextLimit)
                let used = max(0, rawParsed?.outputTokens ?? 0)
                let pct = (used > 0 && limit > 0) ? min(100.0, (Double(used) / Double(limit)) * 100.0) : 0.0
                return DecodedStepTelemetry(
                    contextUsed: used,
                    contextLimit: limit,
                    contextPercent: (pct * 10.0).rounded() / 10.0,
                    overallTokPerSec: 0,
                    streamTokPerSec: 0,
                    ttftSec: 0,
                    outputTokens: used,
                    inputTokens: 0,
                    cacheReadTokens: 0,
                    compacted: true
                )
            }
            guard let meta = row.meta, let raw = rawParsed else { continue }
            var matchedGen: DecodedGenMetadata? = {
                if raw.outputTokens > 0, let exact = parsedGens.first(where: { $0.outTokens == raw.outputTokens }) {
                    return exact
                }
                return bestGen
            }()
            // Guard against pairing fresh post-compaction step with stale pre-compaction gen_metadata
            if var mg = matchedGen, raw.contextUsed > 0, mg.contextUsed > 0 {
                let ratio = Double(raw.contextUsed) / Double(mg.contextUsed)
                if ratio < 0.45 || ratio > 2.22 {
                    mg.contextUsed = 0
                    matchedGen = mg
                }
            }
            if let full = Self.decodeStepMetadataBlob(meta, genInfo: matchedGen),
               full.contextUsed > 0 || full.outputTokens > 0 {
                return full
            }
        }

        if let g = bestGen {
            let limit = g.contextLimit > 0 ? g.contextLimit : Self.defaultContextLimit
            let used = g.contextUsed
            let pct = (used > 0 && limit > 0) ? min(100.0, (Double(used) / Double(limit)) * 100.0) : 0.0
            return DecodedStepTelemetry(
                contextUsed: used,
                contextLimit: limit,
                contextPercent: (pct * 10.0).rounded() / 10.0,
                overallTokPerSec: 0,
                streamTokPerSec: 0,
                ttftSec: (g.ttftDur * 100.0).rounded() / 100.0,
                outputTokens: g.outTokens,
                inputTokens: 0,
                cacheReadTokens: 0,
                compacted: false
            )
        }
        return nil
    }

    private func emitTelemetry(source: String, decoded: DecodedStepTelemetry) {
        var patch = TelemetryPatch()
        patch.contextUsed = decoded.contextUsed
        patch.contextLimit = decoded.contextLimit
        patch.contextPercent = decoded.contextPercent
        patch.overallTokPerSec = decoded.overallTokPerSec
        patch.streamTokPerSec = decoded.streamTokPerSec
        patch.ttftSec = decoded.ttftSec
        patch.outputTokens = decoded.outputTokens
        patch.inputTokens = decoded.inputTokens
        patch.cacheReadTokens = decoded.cacheReadTokens
        patch.compacted = decoded.compacted
        DispatchQueue.main.async { [weak self] in
            self?.onTelemetry?(source, patch)
        }
    }

    private func emitActivity(_ ev: ClientActivityEvent) {
        lastEmittedStatus = ev.status
        let lowerStatus: String = {
            switch ev.status.uppercased() {
            case "READING": return "reading"
            case "CODING", "RUNNING_CMD", "WORKING": return "working"
            case "THINKING": return "thinking"
            case "ERROR": return "error"
            case "WAITING_USER": return "waiting"
            default: return "idle"
            }
        }()
        DispatchQueue.main.async { [weak self] in
            self?.onActivityEvent?(ev)
            self?.onActivityStatus?(ev.source, lowerStatus)
        }
    }

    // MARK: - Transcript JSONL Parsing (Activity + Subagent Lifecycle)

    private func tailReadTranscriptJSONL(url: URL, conversationId: String) {
        guard let fh = try? FileHandle(forReadingFrom: url) else { return }
        defer { try? fh.close() }
        let end = (try? fh.seekToEnd()) ?? 0
        let isInitial = transcriptOffsets[url.path] == nil
        let prev = transcriptOffsets[url.path] ?? (end > 49_152 ? end - 49_152 : 0)
        let from = end >= prev ? prev : 0
        guard end > from else { return }
        try? fh.seek(toOffset: from)
        guard let chunk = try? fh.readToEnd(), let text = String(data: chunk, encoding: .utf8) else { return }
        transcriptOffsets[url.path] = end

        let mtime = (try? fm.attributesOfItem(atPath: url.path)[.modificationDate] as? Date) ?? Date()
        let isStale = Date().timeIntervalSince(mtime) > 45

        var latestEvent: ClientActivityEvent?
        var subChanged = false

        for rawLine in text.split(separator: "\n") {
            let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            guard trimmed.hasPrefix("{"),
                  let obj = try? JSONSerialization.jsonObject(with: Data(trimmed.utf8)) as? [String: Any] else { continue }
            let typeStr = ((obj["type"] as? String) ?? "").uppercased()

            if typeStr == "PLANNER_RESPONSE" {
                let calls = (obj["tool_calls"] as? [[String: Any]]) ?? []
                let thought = Self.cleanSnippet((obj["thinking"] as? String) ?? (obj["thought"] as? String))

                if calls.isEmpty {
                    if !isStale {
                        latestEvent = ClientActivityEvent(
                            source: "antigravity",
                            status: "IDLE",
                            badge: "待机",
                            expression: isInitial ? nil : "happy"
                        )
                    }
                } else {
                    for call in calls {
                        let name = ((call["name"] as? String) ?? (call["tool_name"] as? String) ?? "").trimmingCharacters(in: .whitespaces)
                        let args = (call["args"] as? [String: Any]) ?? [:]
                        if name == "invoke_subagent" && !isStale {
                            let role = ((args["Role"] as? String) ?? (args["TypeName"] as? String) ?? "协作子代理").trimmingCharacters(in: .whitespaces)
                            let subName = ((args["Name"] as? String) ?? role).trimmingCharacters(in: .whitespaces)
                            if !Self.isMonitorName(subName) {
                                let key = "tr:\(conversationId):\(subName)"
                                if !retiredSubagentIds.contains(key) {
                                    let now = Date().timeIntervalSince1970
                                    transcriptSubagents[key] = SubagentItem(
                                        id: key,
                                        name: subName,
                                        role: Self.friendlyRole(args["TypeName"] as? String, rawRole: role),
                                        status: "WORKING",
                                        source: "subagent",
                                        slotIndex: allocateSlot(for: key),
                                        progressText: Self.summarizePrompt(args["Prompt"] as? String, fallback: "执行子任务…"),
                                        progressPercent: 28,
                                        startedAt: transcriptSubagents[key]?.startedAt ?? now,
                                        updatedAt: now
                                    )
                                    subChanged = true
                                }
                            }
                        } else if name == "manage_subagents" {
                            let act = ((args["Action"] as? String) ?? "").lowercased()
                            if act == "kill_all" {
                                for k in transcriptSubagents.keys { retiredSubagentIds.insert(k) }
                                transcriptSubagents.removeAll()
                                subChanged = true
                            }
                        } else if name == "post_message" {
                            let msg = ((args["text"] as? String) ?? "").trimmingCharacters(in: .whitespaces)
                            if msg.lowercased().hasPrefix("[done]") {
                                closedSwarmCoordinators.insert(conversationId)
                                swarmSubagents.removeAll()
                                subChanged = true
                            }
                        } else if name == "swarm" {
                            let act = ((args["action"] as? String) ?? "").lowercased()
                            if act == "add" {
                                closedSwarmCoordinators.remove(conversationId)
                            }
                        }
                        if !isStale {
                            latestEvent = Self.mapToolToActivity(toolName: name, args: args, thinking: thought)
                        }
                    }
                }
            } else if typeStr.contains("USER_INPUT") && !isStale {
                lastActivityAt = Date()
                lastActiveSource = "antigravity"
                latestEvent = ClientActivityEvent(
                    source: "antigravity",
                    status: "THINKING",
                    badge: "深度思考中",
                    workHint: "think"
                )
            } else if typeStr.contains("SYSTEM_MESSAGE"), let content = obj["content"] as? String {
                if content.localizedCaseInsensitiveContains("subagent") && content.localizedCaseInsensitiveContains("finished") {
                    if !transcriptSubagents.isEmpty {
                        transcriptSubagents.removeAll()
                        subChanged = true
                    }
                }
            }
        }

        if let ev = latestEvent {
            lastActivityAt = Date()
            lastActiveSource = "antigravity"
            emitActivity(ev)
        }
        if subChanged {
            publishMergedSubagents()
        }
    }

    // MARK: - Swarm Directory Polling (`members.json` + `board.jsonl`)

    private func pollSwarmDirectory(brainRoot: URL, coordinatorId: String) {
        let swarmDir = brainRoot.appendingPathComponent(coordinatorId).appendingPathComponent(".system_generated/swarm")
        let membersURL = swarmDir.appendingPathComponent("members.json")
        guard fm.fileExists(atPath: membersURL.path),
              let data = try? Data(contentsOf: membersURL),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let members = root["members"] as? [String: [String: Any]] else {
            if !swarmSubagents.isEmpty {
                swarmSubagents.removeAll()
                publishMergedSubagents()
            }
            return
        }

        let boardInfo = inspectSwarmBoard(url: swarmDir.appendingPathComponent("board.jsonl"))
        if boardInfo.isDone {
            closedSwarmCoordinators.insert(coordinatorId)
            if !swarmSubagents.isEmpty {
                swarmSubagents.removeAll()
                publishMergedSubagents()
            }
            return
        } else if boardInfo.hasWorkerPost {
            closedSwarmCoordinators.remove(coordinatorId)
        }

        if closedSwarmCoordinators.contains(coordinatorId) {
            return
        }

        var nextSwarm: [String: SubagentItem] = [:]
        let now = Date().timeIntervalSince1970

        for (memberKey, m) in members.sorted(by: { $0.key < $1.key }) {
            let name = ((m["name"] as? String) ?? memberKey).trimmingCharacters(in: .whitespaces)
            if name.isEmpty || name == "coordinator" || Self.isMonitorName(name) { continue }
            let killed = (m["killed"] as? Bool) ?? false
            let phase = ((m["phase"] as? String) ?? "").uppercased()
            let desired = ((m["desired_state"] as? String) ?? "").uppercased()
            if killed || phase == "KILLED" || desired == "KILLED" || phase != "RUNNING" {
                continue
            }

            let wakeMode = ((m["wake_mode"] as? String) ?? "").lowercased()
            let status = (wakeMode == "working") ? "WORKING" : "WAITING"
            let id = "swarm:\(coordinatorId):\(name)"
            let latestPost = boardInfo.latestByAgent[name]
            let progressText: String = {
                if let lp = latestPost, !lp.isEmpty { return String(lp.prefix(38)) }
                return status == "WAITING" ? "看板待命中" : "蜂群协同执行中"
            }()

            nextSwarm[id] = SubagentItem(
                id: id,
                name: name,
                role: (m["role"] as? String)?.isEmpty == false ? (m["role"] as! String) : "蜂群成员",
                status: status,
                source: "swarm",
                slotIndex: allocateSlot(for: id),
                progressText: progressText,
                progressPercent: status == "WAITING" ? 100 : 52,
                startedAt: swarmSubagents[id]?.startedAt ?? now,
                updatedAt: now
            )
        }

        if nextSwarm != swarmSubagents {
            swarmSubagents = nextSwarm
            publishMergedSubagents()
        }
    }

    private func inspectSwarmBoard(url: URL) -> (isDone: Bool, hasWorkerPost: Bool, latestByAgent: [String: String]) {
        guard fm.fileExists(atPath: url.path),
              let fh = try? FileHandle(forReadingFrom: url) else {
            return (false, false, [:])
        }
        defer { try? fh.close() }
        let end = (try? fh.seekToEnd()) ?? 0
        try? fh.seek(toOffset: end > 65_536 ? end - 65_536 : 0)
        guard let chunk = try? fh.readToEnd(), let text = String(data: chunk, encoding: .utf8) else {
            return (false, false, [:])
        }

        var isDone = false
        var hasWorkerPost = false
        var latestByAgent: [String: String] = [:]

        for rawLine in text.split(separator: "\n") {
            let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            guard trimmed.hasPrefix("{"),
                  let post = try? JSONSerialization.jsonObject(with: Data(trimmed.utf8)) as? [String: Any] else { continue }
            let agent = ((post["agent"] as? String) ?? (post["sender"] as? String) ?? "").trimmingCharacters(in: .whitespaces)
            let body = ((post["text"] as? String) ?? "")
                .replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
                .trimmingCharacters(in: .whitespaces)
            guard !agent.isEmpty else { continue }
            latestByAgent[agent] = body
            if agent != "coordinator" {
                hasWorkerPost = true
                isDone = false
            } else if body.lowercased().hasPrefix("[done]") {
                isDone = true
            } else {
                isDone = false
            }
        }
        return (isDone, hasWorkerPost, latestByAgent)
    }

    private func allocateSlot(for key: String) -> Int {
        if let existing = allocatedSlots[key] { return existing }
        let used = Set(transcriptSubagents.values.compactMap(\.slotIndex) + swarmSubagents.values.compactMap(\.slotIndex))
        var idx = 0
        while used.contains(idx) { idx += 1 }
        allocatedSlots[key] = idx
        nextSlotCounter = max(nextSlotCounter, idx + 1)
        return idx
    }

    private func publishMergedSubagents() {
        var combined = Array(transcriptSubagents.values) + Array(swarmSubagents.values)
        combined.sort { ($0.startedAt ?? 0) < ($1.startedAt ?? 0) }
        let key = combined.map { "\($0.id)|\($0.status)|\($0.progressText ?? "")" }.joined(separator: ";")
        guard key != lastSubagentSnapshotKey else { return }
        lastSubagentSnapshotKey = key
        DispatchQueue.main.async { [weak self] in
            self?.onSubagents?(combined)
        }
    }

    // MARK: - Codex Sessions

    private func scanCodexSessions() {
        let cal = Calendar.current
        let now = Date()
        let y = cal.component(.year, from: now), mo = cal.component(.month, from: now), d = cal.component(.day, from: now)
        let todayDir = fm.homeDirectoryForCurrentUser.appendingPathComponent(String(format: ".codex/sessions/%04d/%02d/%02d", y, mo, d))
        guard fm.fileExists(atPath: todayDir.path),
              let items = try? fm.contentsOfDirectory(at: todayDir, includingPropertiesForKeys: [.contentModificationDateKey], options: [.skipsHiddenFiles]) else { return }

        var newest: (url: URL, mtime: Date)?
        for f in items where f.pathExtension == "jsonl" {
            if let m = (try? f.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate,
               Date().timeIntervalSince(m) < 45, (newest == nil || m > newest!.mtime) {
                newest = (f, m)
            }
        }
        guard let hit = newest else {
            if let prev = lastActivityAt, lastActiveSource == "codex", Date().timeIntervalSince(prev) > 30, lastEmittedStatus != "IDLE" {
                lastActivityAt = nil
                emitActivity(ClientActivityEvent(source: "codex", status: "IDLE", badge: "待机"))
            }
            return
        }
        guard codexMtimeCache[hit.url.path] != hit.mtime,
              let fh = try? FileHandle(forReadingFrom: hit.url) else { return }
        codexMtimeCache[hit.url.path] = hit.mtime
        lastActivityAt = Date()
        lastActiveSource = "codex"
        defer { try? fh.close() }
        let end = (try? fh.seekToEnd()) ?? 0
        try? fh.seek(toOffset: end > 24_576 ? end - 24_576 : 0)
        guard let data = try? fh.readToEnd(), let text = String(data: data, encoding: .utf8) else { return }
        for line in text.split(separator: "\n").reversed() where line.contains("token") {
            guard let obj = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [String: Any] else { continue }
            if let total = (obj["total_tokens"] as? Int) ?? ((obj["usage"] as? [String: Any])?["total_tokens"] as? Int), total > 0 {
                var patch = TelemetryPatch()
                patch.contextUsed = total
                patch.contextLimit = 256_000
                patch.contextPercent = min(100.0, (Double(total) / 2560.0 * 10.0).rounded() / 10.0)
                DispatchQueue.main.async { [weak self] in self?.onTelemetry?("codex", patch) }
                emitActivity(ClientActivityEvent(source: "codex", status: "CODING", badge: "Codex 工作中", workHint: "code"))
                break
            }
        }
    }

    // MARK: - Protobuf Helpers (Exact Field Paths)

    private static func readVarint(_ bytes: [UInt8], offset: Int) -> (value: UInt64, next: Int) {
        var shift: UInt64 = 0
        var val: UInt64 = 0
        var i = offset
        while i < bytes.count {
            let b = bytes[i]; i += 1
            val |= UInt64(b & 0x7F) << shift
            if (b & 0x80) == 0 { return (val, i) }
            shift += 7
            if shift > 63 { break }
        }
        return (val, i)
    }

    private static func parseProtoFields(_ data: Data) -> [Int: [ProtoValue]] {
        let bytes = [UInt8](data)
        var fields: [Int: [ProtoValue]] = [:]
        var i = 0
        while i < bytes.count {
            let tagRes = readVarint(bytes, offset: i)
            i = tagRes.next
            let fieldNum = Int(tagRes.value >> 3)
            let wireType = Int(tagRes.value & 0x07)
            if fieldNum <= 0 { break }
            switch wireType {
            case 0:
                let vRes = readVarint(bytes, offset: i)
                i = vRes.next
                fields[fieldNum, default: []].append(.varint(vRes.value))
            case 2:
                let lRes = readVarint(bytes, offset: i)
                i = lRes.next
                let len = Int(lRes.value)
                guard len >= 0 && i + len <= bytes.count else { return fields }
                fields[fieldNum, default: []].append(.bytes(Data(bytes[i..<(i + len)])))
                i += len
            case 5:
                i += 4
            case 1:
                i += 8
            default:
                return fields
            }
        }
        return fields
    }

    private static func firstVarint(_ fields: [Int: [ProtoValue]], _ key: Int) -> Int? {
        guard let list = fields[key] else { return nil }
        for item in list {
            if case .varint(let v) = item { return Int(min(v, UInt64(Int.max))) }
        }
        return nil
    }

    private static func firstBytes(_ fields: [Int: [ProtoValue]], _ key: Int) -> Data? {
        guard let list = fields[key] else { return nil }
        for item in list {
            if case .bytes(let d) = item { return d }
        }
        return nil
    }

    private static func parseProtoTimestampOrDuration(_ data: Data?) -> Double {
        guard let data, !data.isEmpty else { return 0 }
        let f = parseProtoFields(data)
        let sec = Double(firstVarint(f, 1) ?? 0)
        let nanos = Double(firstVarint(f, 2) ?? 0)
        return sec + nanos / 1e9
    }

    private static func decodeGenMetadataBlob(_ genData: Data) -> DecodedGenMetadata? {
        guard !genData.isEmpty else { return nil }
        let root = parseProtoFields(genData)
        guard let m1Data = firstBytes(root, 1) else { return nil }
        let m1 = parseProtoFields(m1Data)

        var out = DecodedGenMetadata()
        if let m9Data = firstBytes(m1, 9) {
            let m9 = parseProtoFields(m9Data)
            if let m10Data = firstBytes(m9, 10) {
                let m10 = parseProtoFields(m10Data)
                out.contextUsed = firstVarint(m10, 1) ?? 0
                out.contextLimit = firstVarint(m10, 4) ?? 0
            }
        }
        out.ttftDur = parseProtoTimestampOrDuration(firstBytes(m1, 11))
        out.streamDur = parseProtoTimestampOrDuration(firstBytes(m1, 12))
        if let m4Data = firstBytes(m1, 4) {
            let m4 = parseProtoFields(m4Data)
            out.outTokens = firstVarint(m4, 3) ?? 0
        }
        if out.contextUsed == 0 && out.contextLimit == 0 && out.outTokens == 0 { return nil }
        return out
    }

    private static func decodeStepMetadataBlob(_ metaData: Data, genInfo: DecodedGenMetadata?) -> DecodedStepTelemetry? {
        guard !metaData.isEmpty else { return nil }
        let f = parseProtoFields(metaData)
        guard let usageData = firstBytes(f, 9) else { return nil }
        let u = parseProtoFields(usageData)

        let inputTokens = firstVarint(u, 2) ?? 0
        let outputTokens = firstVarint(u, 3) ?? 0
        let cacheReadTokens = firstVarint(u, 5) ?? 0
        let thinkingTokens = firstVarint(u, 9) ?? 0
        let visibleOutTokens = firstVarint(u, 10) ?? max(0, outputTokens - thinkingTokens)

        let tStart = parseProtoTimestampOrDuration(firstBytes(f, 1))
        let tFirst = parseProtoTimestampOrDuration(firstBytes(f, 6))
        let tEnd = parseProtoTimestampOrDuration(firstBytes(f, 7))

        let totalSec = tEnd > tStart ? (tEnd - tStart) : ((genInfo?.ttftDur ?? 0) + (genInfo?.streamDur ?? 0))
        let ttftSec = tFirst > tStart ? (tFirst - tStart) : (genInfo?.ttftDur ?? 0)
        let streamSec = (tEnd > tFirst && tFirst > 0) ? (tEnd - tFirst) : (genInfo?.streamDur ?? 0)

        let overallTokPerSec = (totalSec > 0.05 && outputTokens > 0)
            ? ((Double(outputTokens) / totalSec) * 10.0).rounded() / 10.0
            : 0.0
        let streamBasis = visibleOutTokens > 0 ? visibleOutTokens : outputTokens
        let streamTokPerSec = (streamSec > 0.05 && streamBasis > 0)
            ? ((Double(streamBasis) / streamSec) * 10.0).rounded() / 10.0
            : overallTokPerSec

        let rawContextSum = inputTokens + cacheReadTokens
        let contextUsed = (genInfo?.contextUsed ?? 0) > 0 ? genInfo!.contextUsed : rawContextSum
        let contextLimit = (genInfo?.contextLimit ?? 0) > 0
            ? genInfo!.contextLimit
            : (contextUsed > defaultContextLimit ? 512_000 : defaultContextLimit)
        let contextPercent = (contextUsed > 0 && contextLimit > 0)
            ? min(100.0, ((Double(contextUsed) / Double(contextLimit)) * 1000.0).rounded() / 10.0)
            : 0.0

        return DecodedStepTelemetry(
            contextUsed: contextUsed,
            contextLimit: contextLimit,
            contextPercent: contextPercent,
            overallTokPerSec: overallTokPerSec,
            streamTokPerSec: streamTokPerSec,
            ttftSec: ttftSec > 0 ? (ttftSec * 100.0).rounded() / 100.0 : 0.0,
            outputTokens: outputTokens,
            inputTokens: inputTokens,
            cacheReadTokens: cacheReadTokens,
            compacted: false
        )
    }

    // MARK: - Tool & Label Helpers

    private static func isMonitorName(_ name: String) -> Bool {
        let lower = name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return lower == "monitor" || lower.hasSuffix("-monitor") || lower.hasSuffix("_monitor")
    }

    private static func shortFileName(_ raw: String?) -> String {
        guard let raw, !raw.isEmpty else { return "" }
        return URL(fileURLWithPath: raw).lastPathComponent
    }

    private static func cleanSnippet(_ raw: String?) -> String? {
        guard let raw else { return nil }
        let compact = raw.replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !compact.isEmpty else { return nil }
        return compact.count > 44 ? String(compact.prefix(42)) + "…" : compact
    }

    private static func summarizePrompt(_ raw: String?, fallback: String) -> String {
        guard let raw, !raw.isEmpty else { return fallback }
        for line in raw.split(separator: "\n") {
            let s = line.trimmingCharacters(in: CharacterSet(charactersIn: "#>*-` \t"))
            if s.count > 4 { return s.count > 38 ? String(s.prefix(36)) + "…" : s }
        }
        return fallback
    }

    private static func friendlyRole(_ typeName: String?, rawRole: String?) -> String {
        if let rawRole, !rawRole.trimmingCharacters(in: .whitespaces).isEmpty { return rawRole.trimmingCharacters(in: .whitespaces) }
        switch (typeName ?? "").lowercased() {
        case "research": return "调研探查"
        case "browser": return "浏览器操作"
        case "image-generator": return "视觉绘制"
        case "self": return "镜像分身"
        default: return "协作子代理"
        }
    }

    private static func mapToolToActivity(toolName: String, args: [String: Any], thinking: String?) -> ClientActivityEvent {
        let n = toolName.lowercased()
        if n.contains("read_file") || n.contains("view_file") || n.contains("grep") || n.contains("find_by_name") || n.contains("list_dir") {
            let target = shortFileName((args["Path"] as? String) ?? (args["TargetFile"] as? String) ?? (args["SearchPath"] as? String))
            return ClientActivityEvent(source: "antigravity", status: "READING", badge: target.isEmpty ? "查阅资料" : "查阅 \(target)", thinkingText: thinking, workHint: "read")
        }
        if n.contains("write_file") || n.contains("edit_file") || n.contains("replace") {
            let target = shortFileName((args["Path"] as? String) ?? (args["TargetFile"] as? String))
            return ClientActivityEvent(source: "antigravity", status: "CODING", badge: target.isEmpty ? "编写代码" : "编辑 \(target)", thinkingText: thinking, workHint: "code")
        }
        if n.contains("run_command") || n.contains("bash") || n.contains("shell") {
            let summary = ((args["toolSummary"] as? String) ?? "").trimmingCharacters(in: .whitespaces)
            return ClientActivityEvent(source: "antigravity", status: "RUNNING_CMD", badge: summary.isEmpty ? "执行终端命令" : String(summary.prefix(20)), thinkingText: thinking, workHint: "cmd")
        }
        if n == "invoke_subagent" {
            let role = ((args["Role"] as? String) ?? (args["TypeName"] as? String) ?? "协作任务").trimmingCharacters(in: .whitespaces)
            return ClientActivityEvent(source: "antigravity", status: "THINKING", badge: "调度 · \(role)", thinkingText: thinking, expression: "love", motion: "wave", workHint: "think")
        }
        if n == "swarm" || n == "post_message" {
            let label = ((args["name"] as? String) ?? (args["action"] as? String) ?? "蜂群").trimmingCharacters(in: .whitespaces)
            return ClientActivityEvent(source: "antigravity", status: "THINKING", badge: "蜂群 · \(label)", thinkingText: thinking, expression: "excited", motion: "jump", workHint: "think")
        }
        if n == "ask_question" {
            return ClientActivityEvent(source: "antigravity", status: "WAITING_USER", badge: "等待确认", expression: "confused", motion: "wave", workHint: "wait")
        }
        return ClientActivityEvent(source: "antigravity", status: "THINKING", badge: "处理 · \(toolName)", thinkingText: thinking, expression: "thinking", workHint: "think")
    }
}
