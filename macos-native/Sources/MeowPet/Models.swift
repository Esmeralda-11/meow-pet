import Foundation

public enum MeowConstants {
    public static let version = "1.0.0"
    public static let engineName = "macos-swift"
    public static let defaultPort: UInt16 = 17920
    public static let templatePackId = "dahei"
}

public enum JSONValue: Codable, Equatable {
    case string(String), number(Double), bool(Bool), object([String: JSONValue]), array([JSONValue]), null

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let o = try? c.decode([String: JSONValue].self) { self = .object(o) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .null }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .string(let s): try c.encode(s)
        case .number(let n): try c.encode(n)
        case .bool(let b): try c.encode(b)
        case .object(let o): try c.encode(o)
        case .array(let a): try c.encode(a)
        case .null: try c.encodeNil()
        }
    }
}

public struct PetSettings: Codable, Equatable {
    public var packId: String = "dahei"
    public var variantId: String = "dahei"
    public var petHidden: Bool = false
    public var trayHidden: Bool = false
    public var roam: String = "free"
    public var temperament: String = "daily"
    public var mainScale: Double = 1.0
    public var subagentScale: Double = 0.75
    public var showTelemetryBar: Bool = true
    public var showSpeechBubble: Bool = true
    public var showStatusPill: Bool = true
    public var showSubagentHud: Bool = true
    public var showSubagentName: Bool = true
    public var showSubagentProgress: Bool = true
    public var showSubagentBar: Bool = true
    public var soundOn: Bool = false
    public var safetyGateEnabled: Bool = true
    public var interceptRiskyOnly: Bool = true
    public var interceptAllCommands: Bool = false
    public var clickThroughLocked: Bool = false
    public var clientFilter: String = "auto"

    public init() {}

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        packId = try c.decodeIfPresent(String.self, forKey: .packId) ?? "dahei"
        variantId = try c.decodeIfPresent(String.self, forKey: .variantId) ?? "dahei"
        petHidden = try c.decodeIfPresent(Bool.self, forKey: .petHidden) ?? false
        trayHidden = try c.decodeIfPresent(Bool.self, forKey: .trayHidden) ?? false
        roam = try c.decodeIfPresent(String.self, forKey: .roam) ?? "free"
        temperament = try c.decodeIfPresent(String.self, forKey: .temperament) ?? "daily"
        mainScale = try c.decodeIfPresent(Double.self, forKey: .mainScale) ?? 1.0
        subagentScale = try c.decodeIfPresent(Double.self, forKey: .subagentScale) ?? 0.75
        showTelemetryBar = try c.decodeIfPresent(Bool.self, forKey: .showTelemetryBar) ?? true
        showSpeechBubble = try c.decodeIfPresent(Bool.self, forKey: .showSpeechBubble) ?? true
        showStatusPill = try c.decodeIfPresent(Bool.self, forKey: .showStatusPill) ?? true
        showSubagentHud = try c.decodeIfPresent(Bool.self, forKey: .showSubagentHud) ?? true
        showSubagentName = try c.decodeIfPresent(Bool.self, forKey: .showSubagentName) ?? true
        showSubagentProgress = try c.decodeIfPresent(Bool.self, forKey: .showSubagentProgress) ?? true
        showSubagentBar = try c.decodeIfPresent(Bool.self, forKey: .showSubagentBar) ?? true
        soundOn = try c.decodeIfPresent(Bool.self, forKey: .soundOn) ?? false
        safetyGateEnabled = try c.decodeIfPresent(Bool.self, forKey: .safetyGateEnabled) ?? true
        interceptRiskyOnly = try c.decodeIfPresent(Bool.self, forKey: .interceptRiskyOnly) ?? true
        interceptAllCommands = try c.decodeIfPresent(Bool.self, forKey: .interceptAllCommands) ?? false
        clickThroughLocked = try c.decodeIfPresent(Bool.self, forKey: .clickThroughLocked) ?? false
        clientFilter = try c.decodeIfPresent(String.self, forKey: .clientFilter) ?? "auto"
    }

    public mutating func sanitize() {
        mainScale = min(1.40, max(0.35, mainScale))
        subagentScale = min(1.35, max(0.30, subagentScale))
        if !["free", "off"].contains(roam) { roam = "free" }
        if !["quiet", "daily", "lively"].contains(temperament) { temperament = "daily" }
        if !["auto", "antigravity", "codex", "qoder", "workbuddy", "doubao", "standalone"].contains(clientFilter) {
            clientFilter = "auto"
        }
        if packId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { packId = "dahei" }
        if variantId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { variantId = "dahei" }
    }
}

public struct PetSettingsPatch: Codable {
    public var packId: String?, variantId: String?, roam: String?, temperament: String?, clientFilter: String?
    public var petHidden: Bool?, trayHidden: Bool?, showTelemetryBar: Bool?, showSpeechBubble: Bool?
    public var showStatusPill: Bool?, showSubagentHud: Bool?, showSubagentName: Bool?, showSubagentProgress: Bool?, showSubagentBar: Bool?, soundOn: Bool?
    public var safetyGateEnabled: Bool?, interceptRiskyOnly: Bool?, interceptAllCommands: Bool?, clickThroughLocked: Bool?
    public var mainScale: Double?, subagentScale: Double?

    public func apply(to t: inout PetSettings) {
        if let v = packId { t.packId = v }; if let v = variantId { t.variantId = v }
        if let v = petHidden { t.petHidden = v }; if let v = trayHidden { t.trayHidden = v }
        if let v = roam { t.roam = v }; if let v = temperament { t.temperament = v }
        if let v = mainScale { t.mainScale = v }; if let v = subagentScale { t.subagentScale = v }
        if let v = showTelemetryBar { t.showTelemetryBar = v }; if let v = showSpeechBubble { t.showSpeechBubble = v }
        if let v = showStatusPill { t.showStatusPill = v }; if let v = showSubagentHud { t.showSubagentHud = v }
        if let v = showSubagentName { t.showSubagentName = v }; if let v = showSubagentProgress { t.showSubagentProgress = v }
        if let v = showSubagentBar { t.showSubagentBar = v }
        if let v = soundOn { t.soundOn = v }; if let v = safetyGateEnabled { t.safetyGateEnabled = v }
        if let v = interceptRiskyOnly { t.interceptRiskyOnly = v }; if let v = interceptAllCommands { t.interceptAllCommands = v }
        if let v = clickThroughLocked { t.clickThroughLocked = v }; if let v = clientFilter { t.clientFilter = v }
        t.sanitize()
    }
}

public struct PetVariant: Codable, Equatable {
    public var id: String, name: String, color: String
    public var thumb: String?, asset: String, layout: String
    public var frameWidth: Int, frameHeight: Int, cols: Int, rows: Int
    public var asymmetric: Bool?, thumbUrl: String?, assetUrl: String?

    public func strippedForDisk() -> PetVariant {
        var c = self; c.thumbUrl = nil; c.assetUrl = nil; return c
    }
}

public struct PetPack: Codable, Equatable {
    public var id: String, name: String, slotLabel: String?, type: String
    public var isTemplate: Bool?, defaultVariant: String, variants: [PetVariant]

    public func strippedForDisk() -> PetPack {
        var c = self; c.variants = variants.map { $0.strippedForDisk() }; return c
    }

    public func enrichedForApi() -> PetPack {
        let builtIn = (isTemplate == true)
        let prefix = builtIn ? "/templates/\(id)" : "/local-packs/\(id)"
        var c = self
        c.isTemplate = builtIn
        c.variants = variants.map { v in
            var item = v
            if let t = v.thumb, !t.isEmpty { item.thumbUrl = "\(prefix)/\(t)" }
            item.assetUrl = "\(prefix)/\(v.asset)"
            return item
        }
        return c
    }
}

public struct TelemetryInfo: Codable, Equatable {
    public var contextUsed: Int = 0, contextLimit: Int = 256_000
    public var contextPercent: Double = 0.0, overallTokPerSec: Double = 0.0, streamTokPerSec: Double = 0.0, ttftSec: Double = 0.0
    public var outputTokens: Int = 0, inputTokens: Int = 0, cacheReadTokens: Int = 0, compacted: Bool = false
    public init() {}
}

public struct TelemetryPatch: Codable {
    public var contextUsed: Int?, contextLimit: Int?, outputTokens: Int?, inputTokens: Int?, cacheReadTokens: Int?
    public var contextPercent: Double?, overallTokPerSec: Double?, streamTokPerSec: Double?, ttftSec: Double?
    public var compacted: Bool?

    public func apply(to info: inout TelemetryInfo) {
        if let v = contextUsed { info.contextUsed = max(0, v) }
        if let v = contextLimit, v > 0 { info.contextLimit = v }
        if let v = contextPercent { info.contextPercent = min(100.0, max(0.0, v)) }
        else if info.contextLimit > 0 && contextUsed != nil {
            info.contextPercent = min(100.0, Double(info.contextUsed) / Double(info.contextLimit) * 100.0)
        }
        if let v = overallTokPerSec { info.overallTokPerSec = max(0, v) }
        if let v = streamTokPerSec { info.streamTokPerSec = max(0, v) }
        if let v = ttftSec { info.ttftSec = max(0, v) }
        if let v = outputTokens { info.outputTokens = max(0, v) }
        if let v = inputTokens { info.inputTokens = max(0, v) }
        if let v = cacheReadTokens { info.cacheReadTokens = max(0, v) }
        if let v = compacted { info.compacted = v }
    }
}

public struct SubagentItem: Codable, Equatable {
    public var id: String
    public var name: String?
    public var role: String
    public var status: String
    public var source: String?
    public var slotIndex: Int?
    public var packId: String?
    public var variantId: String?
    public var progressText: String?
    public var progressPercent: Int?
    public var startedAt: Double?
    public var updatedAt: Double?

    public init(
        id: String,
        name: String? = nil,
        role: String,
        status: String,
        source: String? = nil,
        slotIndex: Int? = nil,
        packId: String? = nil,
        variantId: String? = nil,
        progressText: String? = nil,
        progressPercent: Int? = nil,
        startedAt: Double? = nil,
        updatedAt: Double? = nil
    ) {
        self.id = id
        self.name = name
        self.role = role
        self.status = status
        self.source = source
        self.slotIndex = slotIndex
        self.packId = packId
        self.variantId = variantId
        self.progressText = progressText
        self.progressPercent = progressPercent
        self.startedAt = startedAt
        self.updatedAt = updatedAt
    }
}

public struct ClientActivityEvent: Equatable {
    public var source: String
    public var status: String
    public var badge: String
    public var thinkingText: String?
    public var speechText: String?
    public var expression: String?
    public var motion: String?
    public var workHint: String?

    public init(
        source: String,
        status: String,
        badge: String,
        thinkingText: String? = nil,
        speechText: String? = nil,
        expression: String? = nil,
        motion: String? = nil,
        workHint: String? = nil
    ) {
        self.source = source
        self.status = status
        self.badge = badge
        self.thinkingText = thinkingText
        self.speechText = speechText
        self.expression = expression
        self.motion = motion
        self.workHint = workHint
    }
}

public struct PetEvent: Codable {
    public var source: String?
    public var event: String
    public var status: String?
    public var badge: String?
    public var text: String?
    public var thinkingText: String?
    public var expression: String?
    public var motion: String?
    public var workHint: String?
    public var toolName: String?
    public var toolArgs: JSONValue?
    public var subagent: SubagentItem?
    public var telemetry: TelemetryPatch?
}

public struct ApprovalRequest: Codable, Equatable {
    public var id: String, command: String
    public var title: String?, summary: String?, toolName: String?, source: String?, riskReason: String?
    public var createdAt: Double, timeoutSec: Double
}

public struct ApprovalRequestInput: Codable {
    public var id: String?, command: String?, title: String?, summary: String?
    public var toolName: String?, source: String?, riskReason: String?, timeoutSec: Double?, timeoutMs: Double?
}

public struct ApprovalRespondInput: Codable { public var id: String, decision: String }

public struct HealthResponse: Codable {
    public var ok: Bool = true, engine: String = MeowConstants.engineName, version: String = MeowConstants.version
    public var pid: Int32, port: Int, clientSource: String, petHidden: Bool, uptimeSec: Int
}

public struct AppStateSnapshot: Codable {
    public var ok: Bool = true, settings: PetSettings, packs: [PetPack], activePack: PetPack?
    public var status: String, badge: String?, thinkingText: String?, speechText: String?
    public var telemetry: TelemetryInfo, subagents: [SubagentItem]
    public var pendingApprovals: [ApprovalRequest], clientSource: String
}

public struct CutoutRequest: Codable { public var imageBase64: String, format: String?, crop: Bool?, tolerance: Double? }

public struct ImportPackRequest: Codable {
    public var packId: String?, packName: String?, variantId: String?, name: String?, variantName: String?, color: String?, layout: String?
    public var frameWidth: Int?, frameHeight: Int?, cols: Int?, rows: Int?, asymmetric: Bool?, activate: Bool?
    public var pngBase64: String?, imageBase64: String?, spritesheetBase64: String?, thumbBase64: String?, framesBase64: [String]?
}

public struct PackManageRequest: Codable {
    public var packId: String, variantId: String?, name: String?, variantName: String?, targetPackId: String?, targetPackName: String?
}

public struct FrameEditRequest: Codable {
    public var packId: String, variantId: String, row: Int, col: Int, action: String, pngBase64: String?, dx: Int?, dy: Int?
}

public struct AiGenerateRequest: Codable {
    public var provider: String?, apiKey: String?, baseUrl: String?, model: String?, layout: String?, prompt: String?
    public var row: Int?, imageBase64: String?, referenceImageBase64: String?
}
