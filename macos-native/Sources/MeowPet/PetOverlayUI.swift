import AppKit
import Carbon
import QuartzCore

// MARK: - Compact Telemetry Ring & Tooltip Chip Views

private final class ContextRingView: NSView {
    var percent: Double = 0 { didSet { needsDisplay = true } }

    override var isOpaque: Bool { false }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.clear(bounds)
        let pct = min(100.0, max(0.0, percent))
        let color: NSColor = pct >= 85.0
            ? NSColor(calibratedRed: 0.98, green: 0.44, blue: 0.52, alpha: 1.0)
            : (pct >= 62.0
                ? NSColor(calibratedRed: 0.96, green: 0.62, blue: 0.04, alpha: 1.0)
                : NSColor(calibratedRed: 0.20, green: 0.83, blue: 0.60, alpha: 1.0))

        let center = CGPoint(x: bounds.midX, y: bounds.midY)
        let r = min(bounds.width, bounds.height) * 0.5 - 1.8
        ctx.setLineWidth(2.1)
        ctx.setLineCap(.round)
        ctx.setStrokeColor(NSColor(calibratedWhite: 1.0, alpha: 0.22).cgColor)
        ctx.addArc(center: center, radius: r, startAngle: 0, endAngle: .pi * 2, clockwise: false)
        ctx.strokePath()

        if pct > 0.1 {
            ctx.setStrokeColor(color.cgColor)
            let start: CGFloat = .pi * 0.5
            let end: CGFloat = start - CGFloat(pct / 100.0) * .pi * 2.0
            ctx.addArc(center: center, radius: r, startAngle: start, endAngle: end, clockwise: true)
            ctx.strokePath()
        }
    }
}

private final class RoundedPillView: NSView {
    var fillColor: NSColor = NSColor(calibratedRed: 0.09, green: 0.10, blue: 0.13, alpha: 0.84) { didSet { layer?.backgroundColor = fillColor.cgColor } }
    var borderColor: NSColor = NSColor(calibratedWhite: 1.0, alpha: 0.14) { didSet { layer?.borderColor = borderColor.cgColor } }
    var cornerRadiusValue: CGFloat = 10 { didSet { layer?.cornerRadius = cornerRadiusValue } }
    var onClick: (() -> Void)?
    var onRightClick: ((NSEvent) -> Void)?

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.cornerRadius = cornerRadiusValue
        layer?.borderWidth = 0.8
        layer?.backgroundColor = fillColor.cgColor
        layer?.borderColor = borderColor.cgColor
    }
    required init?(coder: NSCoder) { nil }

    override func mouseDown(with event: NSEvent) {
        if let onClick { onClick() }
        else { super.mouseDown(with: event) }
    }

    override func rightMouseDown(with event: NSEvent) {
        if let onRightClick { onRightClick(event) }
        else { super.rightMouseDown(with: event) }
    }
}

// MARK: - Main Pet Dynamic Head-Tracked HUD (Speech Typewriter / Thinking / Status Pill / Telemetry Chips)

public final class MainPetHudView: NSView {
    private let speechPill = RoundedPillView(frame: .zero)
    private let avatarView = NSImageView(frame: .zero)
    private let speechLabel = NSTextField(labelWithString: "")

    private let statusPill = RoundedPillView(frame: .zero)
    private let statusDot = NSView(frame: .zero)
    private let statusLabel = NSTextField(labelWithString: "待机")

    private let ctxChip = RoundedPillView(frame: .zero)
    private let ctxRing = ContextRingView(frame: NSRect(x: 0, y: 0, width: 14, height: 14))
    private let ctxLabel = NSTextField(labelWithString: "0.0%")

    private let tokChip = RoundedPillView(frame: .zero)
    private let tokLabel = NSTextField(labelWithString: "-- tok/s")

    public var onClickBadge: (() -> Void)?
    public private(set) var interactiveRectsInSuperview: [CGRect] = []

    private var fullSpeech: String = ""
    private var typedCount: Int = 0
    private var lastTypeAt: Double = 0
    private var speechClearAt: Double = 0
    private var currentThinking: String = ""
    private var currentStatus: String = "IDLE"
    private var currentBadge: String = "待机"
    private var currentTelemetry = TelemetryInfo()

    public var showSpeech: Bool = true
    public var showStatus: Bool = true
    public var showTelemetry: Bool = true
    public var temperament: String = "daily"

    public override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = nil

        speechPill.cornerRadiusValue = 11
        speechPill.fillColor = NSColor(calibratedRed: 0.10, green: 0.11, blue: 0.15, alpha: 0.90)
        speechPill.borderColor = NSColor(calibratedWhite: 1.0, alpha: 0.16)
        avatarView.imageScaling = .scaleProportionallyUpOrDown
        avatarView.wantsLayer = true
        avatarView.layer?.cornerRadius = 8
        avatarView.layer?.masksToBounds = true
        speechLabel.font = .systemFont(ofSize: 11.5, weight: .medium)
        speechLabel.textColor = .white
        speechLabel.lineBreakMode = .byTruncatingTail
        speechPill.addSubview(avatarView)
        speechPill.addSubview(speechLabel)
        addSubview(speechPill)

        statusPill.cornerRadiusValue = 9.5
        statusPill.fillColor = NSColor(calibratedRed: 0.09, green: 0.10, blue: 0.14, alpha: 0.86)
        statusDot.wantsLayer = true
        statusDot.layer?.cornerRadius = 3.5
        statusLabel.font = .systemFont(ofSize: 10.5, weight: .semibold)
        statusLabel.textColor = NSColor(calibratedWhite: 0.96, alpha: 1.0)
        statusLabel.lineBreakMode = .byTruncatingTail
        statusPill.addSubview(statusDot)
        statusPill.addSubview(statusLabel)
        statusPill.onClick = { [weak self] in self?.onClickBadge?() }
        addSubview(statusPill)

        ctxChip.cornerRadiusValue = 9
        ctxChip.fillColor = NSColor(calibratedRed: 0.08, green: 0.09, blue: 0.12, alpha: 0.84)
        ctxLabel.font = .monospacedDigitSystemFont(ofSize: 10, weight: .semibold)
        ctxLabel.textColor = .white
        ctxChip.addSubview(ctxRing)
        ctxChip.addSubview(ctxLabel)
        addSubview(ctxChip)

        tokChip.cornerRadiusValue = 9
        tokChip.fillColor = NSColor(calibratedRed: 0.08, green: 0.09, blue: 0.12, alpha: 0.84)
        tokLabel.font = .monospacedDigitSystemFont(ofSize: 10, weight: .semibold)
        tokLabel.textColor = NSColor(calibratedWhite: 0.92, alpha: 1.0)
        tokChip.addSubview(tokLabel)
        addSubview(tokChip)
    }
    public required init?(coder: NSCoder) { nil }

    public var isTypingSpeech: Bool {
        !fullSpeech.isEmpty && typedCount < fullSpeech.count
    }

    public func setAvatar(_ img: NSImage?) {
        avatarView.image = img
    }

    public func setSpeech(_ text: String?, now: Double) {
        let clean = (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if clean.isEmpty {
            fullSpeech = ""; typedCount = 0; speechClearAt = 0
            relayout()
            return
        }
        let critical = currentStatus == "ERROR" || currentStatus == "WAITING_USER" ||
            clean.contains("报错") || clean.contains("错误") || clean.contains("异常") || clean.contains("审批") || clean.contains("确认")
        if temperament == "quiet" && !critical { return }
        fullSpeech = String(clean.prefix(42))
        typedCount = 0
        lastTypeAt = now
        speechClearAt = now + max(4.8, Double(fullSpeech.count) * 0.06 + 3.0)
        relayout()
    }

    public func updateStatus(status: String, badge: String?, thinking: String?) {
        currentStatus = status.uppercased()
        currentBadge = (badge?.isEmpty == false) ? badge! : Self.defaultBadge(for: currentStatus)
        currentThinking = (thinking ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        relayout()
    }

    public func updateTelemetry(_ info: TelemetryInfo) {
        currentTelemetry = info
        relayout()
    }

    public func tickTypewriter(now: Double) -> Bool {
        guard !fullSpeech.isEmpty else { return false }
        if speechClearAt > 0 && now >= speechClearAt {
            fullSpeech = ""; typedCount = 0; speechClearAt = 0
            relayout()
            return true
        }
        if typedCount < fullSpeech.count && now - lastTypeAt >= 0.045 {
            lastTypeAt = now
            typedCount = min(fullSpeech.count, typedCount + 1)
            relayout()
            return true
        }
        return false
    }

    public func positionAbove(headX: CGFloat, headTopY: CGFloat, stageSize: CGSize) {
        let sz = frame.size
        let cx = min(max(sz.width * 0.5 + 10, headX), max(sz.width * 0.5 + 10, stageSize.width - sz.width * 0.5 - 10))
        let bottomY = min(max(24, headTopY + 6), max(24, stageSize.height - sz.height - 8))
        let newOrigin = CGPoint(x: (cx - sz.width * 0.5).rounded(), y: bottomY.rounded())
        if frame.origin != newOrigin {
            frame.origin = newOrigin
        }
        rebuildInteractiveRects()
    }

    public func relayout() {
        let maxW: CGFloat = 250
        var yCursor: CGFloat = 0
        var widest: CGFloat = 0

        // 1. Telemetry row (bottom-most, closest to cat head)
        let hasCtx = currentTelemetry.contextLimit > 0 && (currentTelemetry.contextUsed > 0 || currentTelemetry.compacted)
        let hasTok = currentTelemetry.overallTokPerSec > 0 || currentTelemetry.streamTokPerSec > 0 || currentTelemetry.outputTokens > 0
        let showTeleRow = showTelemetry && (hasCtx || hasTok)
        ctxChip.isHidden = !(showTeleRow && hasCtx)
        tokChip.isHidden = !(showTeleRow && hasTok)

        var teleRowW: CGFloat = 0
        var ctxW: CGFloat = 0, tokW: CGFloat = 0
        if !ctxChip.isHidden {
            let pct = min(100.0, max(0.0, currentTelemetry.contextPercent))
            ctxRing.percent = pct
            ctxLabel.stringValue = String(format: "%.1f%%", pct)
            ctxLabel.textColor = pct >= 85 ? NSColor(calibratedRed: 0.99, green: 0.55, blue: 0.62, alpha: 1) : .white
            ctxLabel.sizeToFit()
            ctxW = 14 + 5 + ctxLabel.frame.width + 14
            let prefix = currentTelemetry.compacted ? "已压缩 · " : ""
            ctxChip.toolTip = "\(prefix)\(Self.fmtInt(currentTelemetry.contextUsed)) / \(Self.fmtInt(currentTelemetry.contextLimit)) (\(String(format: "%.1f", pct))%)"
            teleRowW += ctxW
        }
        if !tokChip.isHidden {
            let spd = currentTelemetry.overallTokPerSec > 0 ? currentTelemetry.overallTokPerSec : currentTelemetry.streamTokPerSec
            tokLabel.stringValue = spd > 0 ? String(format: "%.1f tok/s", spd) : "-- tok/s"
            tokLabel.sizeToFit()
            tokW = tokLabel.frame.width + 14
            var parts: [String] = []
            if currentTelemetry.overallTokPerSec > 0 { parts.append(String(format: "综合 %.1f tok/s", currentTelemetry.overallTokPerSec)) }
            if currentTelemetry.streamTokPerSec > 0 { parts.append(String(format: "流式 %.1f", currentTelemetry.streamTokPerSec)) }
            if currentTelemetry.ttftSec > 0 { parts.append(String(format: "首字 %.2fs", currentTelemetry.ttftSec)) }
            if currentTelemetry.outputTokens > 0 { parts.append("\(Self.fmtInt(currentTelemetry.outputTokens)) tok") }
            tokChip.toolTip = parts.isEmpty ? "等待本轮生成统计…" : parts.joined(separator: " · ")
            teleRowW += (ctxW > 0 ? 5 : 0) + tokW
        }
        if showTeleRow {
            widest = max(widest, teleRowW)
            yCursor += 20 + 4
        }

        // 2. Status pill (middle)
        statusPill.isHidden = !showStatus
        var statusW: CGFloat = 0
        if showStatus {
            statusLabel.stringValue = String(currentBadge.prefix(22))
            statusLabel.sizeToFit()
            statusW = min(maxW, 7 + 6 + statusLabel.frame.width + 16)
            statusDot.layer?.backgroundColor = Self.statusDotColor(currentStatus).cgColor
            widest = max(widest, statusW)
            yCursor += 20 + 4
        }

        // 3. Speech / Thinking cloud (top-most)
        let activeSpeech = typedCount > 0 ? String(fullSpeech.prefix(typedCount)) : ""
        let showThinking = activeSpeech.isEmpty && !currentThinking.isEmpty &&
            (currentStatus == "THINKING" || currentStatus == "READING" || currentStatus == "CODING")
        let displayCloudText = !activeSpeech.isEmpty ? activeSpeech : (showThinking ? "思考：\(currentThinking)" : "")
        let showCloud = showSpeech && !displayCloudText.isEmpty
        speechPill.isHidden = !showCloud
        var cloudW: CGFloat = 0
        if showCloud {
            speechLabel.stringValue = String(displayCloudText.prefix(34))
            speechLabel.sizeToFit()
            let hasAvatar = !activeSpeech.isEmpty && avatarView.image != nil
            avatarView.isHidden = !hasAvatar
            cloudW = min(maxW, (hasAvatar ? 22 : 0) + speechLabel.frame.width + 18)
            widest = max(widest, cloudW)
            yCursor += 24 + 4
        }

        let totalW = max(20, ceil(widest))
        let totalH = max(0, yCursor > 0 ? yCursor - 4 : 0)
        isHidden = (totalH <= 0)
        frame.size = CGSize(width: totalW, height: totalH)

        // Place subviews centered horizontally from bottom (y=0) upward
        var curY: CGFloat = 0
        if showTeleRow {
            var rx = (totalW - teleRowW) * 0.5
            if !ctxChip.isHidden {
                ctxChip.frame = NSRect(x: rx, y: curY, width: ctxW, height: 19)
                ctxRing.frame = NSRect(x: 6, y: 2.5, width: 14, height: 14)
                ctxLabel.frame = NSRect(x: 24, y: 2.5, width: ctxW - 30, height: 14)
                rx += ctxW + 5
            }
            if !tokChip.isHidden {
                tokChip.frame = NSRect(x: rx, y: curY, width: tokW, height: 19)
                tokLabel.frame = NSRect(x: 7, y: 2.5, width: tokW - 14, height: 14)
            }
            curY += 23
        }
        if showStatus {
            statusPill.frame = NSRect(x: (totalW - statusW) * 0.5, y: curY, width: statusW, height: 20)
            statusDot.frame = NSRect(x: 8, y: 6.5, width: 7, height: 7)
            statusLabel.frame = NSRect(x: 19, y: 3, width: statusW - 26, height: 14)
            curY += 24
        }
        if showCloud {
            speechPill.frame = NSRect(x: (totalW - cloudW) * 0.5, y: curY, width: cloudW, height: 24)
            let hasAvatar = !avatarView.isHidden
            if hasAvatar {
                avatarView.frame = NSRect(x: 7, y: 4, width: 16, height: 16)
                speechLabel.frame = NSRect(x: 27, y: 4.5, width: cloudW - 34, height: 15)
            } else {
                speechLabel.frame = NSRect(x: 9, y: 4.5, width: cloudW - 18, height: 15)
            }
        }
        rebuildInteractiveRects()
    }

    private func rebuildInteractiveRects() {
        interactiveRectsInSuperview.removeAll(keepingCapacity: true)
        guard !isHidden else { return }
        for v in [speechPill, statusPill, ctxChip, tokChip] where !v.isHidden {
            let r = v.frame.offsetBy(dx: frame.origin.x, dy: frame.origin.y).insetBy(dx: -4, dy: -4)
            interactiveRectsInSuperview.append(r)
        }
    }

    private static func fmtInt(_ n: Int) -> String {
        let f = NumberFormatter(); f.numberStyle = .decimal
        return f.string(from: NSNumber(value: n)) ?? "\(n)"
    }

    private static func defaultBadge(for status: String) -> String {
        switch status {
        case "THINKING": return "深度思考中"
        case "READING": return "查阅资料"
        case "CODING": return "编写代码"
        case "RUNNING_CMD": return "执行命令"
        case "WAITING_USER": return "等待确认"
        case "WAITING": return "休眠待命"
        case "ERROR": return "遇到异常"
        default: return "待机"
        }
    }

    private static func statusDotColor(_ status: String) -> NSColor {
        switch status {
        case "THINKING": return NSColor(calibratedRed: 0.62, green: 0.52, blue: 0.99, alpha: 1)
        case "READING", "CODING", "WORKING": return NSColor(calibratedRed: 0.22, green: 0.74, blue: 0.97, alpha: 1)
        case "RUNNING_CMD": return NSColor(calibratedRed: 0.96, green: 0.62, blue: 0.04, alpha: 1)
        case "WAITING_USER": return NSColor(calibratedRed: 0.98, green: 0.75, blue: 0.14, alpha: 1)
        case "ERROR": return NSColor(calibratedRed: 0.97, green: 0.35, blue: 0.45, alpha: 1)
        case "WAITING": return NSColor(calibratedRed: 0.51, green: 0.55, blue: 0.97, alpha: 1)
        default: return NSColor(calibratedRed: 0.20, green: 0.83, blue: 0.60, alpha: 1)
        }
    }
}

// MARK: - Subagent Overhead HUD Card

private final class SubagentHudCardView: NSView {
    private let card = RoundedPillView(frame: .zero)
    private let dot = NSView(frame: .zero)
    private let titleLabel = NSTextField(labelWithString: "")
    private let progressLabel = NSTextField(labelWithString: "")
    private let barBg = NSView(frame: .zero)
    private let barFill = NSView(frame: .zero)

    var onClick: (() -> Void)? { didSet { card.onClick = onClick } }
    var onRightClick: ((NSEvent) -> Void)? { didSet { card.onRightClick = onRightClick } }
    private(set) var hasVisibleContent: Bool = true

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        card.cornerRadiusValue = 9
        card.fillColor = NSColor(calibratedRed: 0.09, green: 0.10, blue: 0.14, alpha: 0.88)
        dot.wantsLayer = true; dot.layer?.cornerRadius = 3.5
        titleLabel.font = .systemFont(ofSize: 10.5, weight: .semibold)
        titleLabel.textColor = .white
        titleLabel.lineBreakMode = .byTruncatingTail
        progressLabel.font = .systemFont(ofSize: 9.5, weight: .regular)
        progressLabel.textColor = NSColor(calibratedWhite: 0.82, alpha: 1)
        progressLabel.lineBreakMode = .byTruncatingTail
        barBg.wantsLayer = true; barBg.layer?.cornerRadius = 1.5; barBg.layer?.backgroundColor = NSColor(calibratedWhite: 1, alpha: 0.14).cgColor
        barFill.wantsLayer = true; barFill.layer?.cornerRadius = 1.5

        card.addSubview(dot); card.addSubview(titleLabel); card.addSubview(progressLabel)
        card.addSubview(barBg); barBg.addSubview(barFill)
        addSubview(card)
    }
    required init?(coder: NSCoder) { nil }

    func configure(item: SubagentItem, accent: NSColor, showName: Bool = true, showProgress: Bool = true, showBar: Bool = true) {
        let isSleeping = item.status.uppercased() == "WAITING"
        let isDone = item.status.uppercased() == "DONE"
        let color: NSColor = isDone
            ? NSColor(calibratedRed: 0.20, green: 0.83, blue: 0.60, alpha: 1)
            : (isSleeping ? NSColor(calibratedRed: 0.51, green: 0.55, blue: 0.97, alpha: 1) : accent)

        let displayName = (item.name?.isEmpty == false) ? item.name! : item.role
        let roleTag = isSleeping ? "休眠" : item.role
        let header = displayName == roleTag ? displayName : "\(displayName) · \(roleTag)"
        let progress = (item.progressText?.isEmpty == false) ? item.progressText! : (isSleeping ? "待命中" : "协作中")

        let hasName = showName
        let hasProgress = showProgress
        let hasBar = showBar && (item.progressPercent != nil)
        hasVisibleContent = hasName || hasProgress || hasBar

        titleLabel.stringValue = String(header.prefix(20))
        progressLabel.stringValue = String(progress.prefix(24))
        dot.layer?.backgroundColor = color.cgColor
        card.borderColor = color.withAlphaComponent(0.58)
        barFill.layer?.backgroundColor = color.cgColor
        card.toolTip = "\(displayName) (\(roleTag)) · \(progress)"

        guard hasVisibleContent else {
            frame.size = .zero
            card.frame = .zero
            return
        }

        let w: CGFloat = 158
        var y: CGFloat = 5
        barBg.isHidden = !hasBar
        if hasBar, let pct = item.progressPercent {
            let clamped = CGFloat(min(100, max(8, pct))) / 100.0
            barBg.frame = NSRect(x: 8, y: y, width: w - 16, height: 3)
            barFill.frame = NSRect(x: 0, y: 0, width: (w - 16) * clamped, height: 3)
            y += 5
        }
        progressLabel.isHidden = !hasProgress
        if hasProgress {
            if hasName {
                progressLabel.frame = NSRect(x: 8, y: y, width: w - 16, height: 13)
            } else {
                dot.isHidden = false
                dot.frame = NSRect(x: 8, y: y + 3, width: 7, height: 7)
                progressLabel.frame = NSRect(x: 19, y: y, width: w - 27, height: 13)
            }
            y += hasName ? 15 : 17
        }
        titleLabel.isHidden = !hasName
        if hasName {
            dot.isHidden = false
            dot.frame = NSRect(x: 8, y: y + 3.5, width: 7, height: 7)
            titleLabel.frame = NSRect(x: 19, y: y, width: w - 27, height: 14)
            y += 17
        } else if !hasProgress {
            dot.isHidden = true
            y += 3
        }

        let h = max(13, y)
        frame.size = CGSize(width: w, height: h)
        card.frame = NSRect(x: 0, y: 0, width: w, height: h)
    }
}

// MARK: - GPU CALayer Sprite Node (Zero Full-Screen Backing Store)

private final class PetActorNode {
    let id: String
    let body: CatMotionActor
    let containerLayer = CALayer()
    let shadowLayer = CALayer()
    let spriteLayer = CALayer()
    let particleRoot = CALayer()
    var particleLayers: [CATextLayer] = []
    var subHudView: SubagentHudCardView?
    var subItem: SubagentItem?
    var localHudOverride: Bool? = nil
    var accentColor: NSColor = NSColor(calibratedRed: 0.55, green: 0.48, blue: 0.97, alpha: 1)
    var isExiting: Bool = false

    private static let sharedShadowImage: CGImage? = {
        let w = 64, h = 16
        guard let ctx = CGContext(
            data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else { return nil }
        ctx.setFillColor(CGColor(red: 0, green: 0, blue: 0, alpha: 1.0))
        ctx.fillEllipse(in: CGRect(x: 2, y: 2, width: w - 4, height: h - 4))
        return ctx.makeImage()
    }()

    private var lastFrameKey: Int = -1
    private var lastTransformSig: String = ""
    private var backingScale: CGFloat = 2.0

    init(id: String, body: CatMotionActor, backingScale: CGFloat = NSScreen.main?.backingScaleFactor ?? 2.0) {
        self.id = id
        self.body = body
        self.backingScale = max(1.0, backingScale)

        shadowLayer.contents = Self.sharedShadowImage
        shadowLayer.contentsGravity = .resize
        shadowLayer.opacity = 0.24
        shadowLayer.contentsScale = self.backingScale

        spriteLayer.contentsGravity = .resizeAspect
        spriteLayer.magnificationFilter = .trilinear
        spriteLayer.minificationFilter = .trilinear
        spriteLayer.contentsScale = self.backingScale

        particleRoot.contentsScale = self.backingScale
        containerLayer.contentsScale = self.backingScale
        containerLayer.addSublayer(shadowLayer)
        containerLayer.addSublayer(spriteLayer)
        containerLayer.addSublayer(particleRoot)
    }

    func render(now: Double, temperament: String, viewOffset: CGPoint) -> SpriteRenderPose {
        let pose = body.currentPose(now: now, temperament: temperament)
        let localPos = CGPoint(x: pose.position.x - viewOffset.x, y: pose.position.y - viewOffset.y)
        let localShadow = CGPoint(x: pose.shadowCenter.x - viewOffset.x, y: pose.shadowCenter.y - viewOffset.y)
        let frameKey = (pose.row << 10) | (pose.col << 1) | (pose.mirrored ? 1 : 0)
        let pts = body.particles
        let sig = "\(frameKey)|\(Int((localPos.x * 4).rounded()))|\(Int((localPos.y * 4).rounded()))|\(Int((pose.size.width * 2).rounded()))|\(Int((pose.anchorPoint.y * 100).rounded()))|\(Int((pose.scaleX * 200).rounded()))|\(Int((pose.scaleY * 200).rounded()))|\(Int((pose.rotationDeg * 20).rounded()))|\(pts.count)"

        if sig == lastTransformSig && pts.isEmpty && spriteLayer.contents != nil {
            return pose
        }
        lastTransformSig = sig

        CATransaction.begin()
        CATransaction.setDisableActions(true)

        if frameKey != lastFrameKey || spriteLayer.contents == nil {
            spriteLayer.contents = pose.image
            lastFrameKey = frameKey
        }

        spriteLayer.bounds = CGRect(origin: .zero, size: pose.size)
        spriteLayer.anchorPoint = pose.anchorPoint
        spriteLayer.position = localPos

        var transform = CATransform3DIdentity
        if abs(pose.rotationDeg) > 0.02 {
            // AppKit/CoreAnimation Y-up: negative Z angle rotates clockwise (matching CSS positive rotation!)
            transform = CATransform3DRotate(transform, -pose.rotationDeg * .pi / 180.0, 0, 0, 1)
        }
        transform = CATransform3DScale(transform, pose.scaleX, pose.scaleY, 1.0)
        spriteLayer.transform = transform

        // Zero-CPU GPU-scaled ellipse shadow texture
        shadowLayer.bounds = CGRect(x: 0, y: 0, width: pose.shadowRadiusX * 2, height: pose.shadowRadiusY * 2)
        shadowLayer.position = localShadow
        shadowLayer.opacity = Float(pose.shadowAlpha)

        // Lightweight pooled particle layers
        while particleLayers.count < pts.count {
            let tl = CATextLayer()
            tl.contentsScale = backingScale
            tl.alignmentMode = .center
            particleRoot.addSublayer(tl)
            particleLayers.append(tl)
        }
        for i in 0..<particleLayers.count {
            let layer = particleLayers[i]
            if i < pts.count {
                let p = pts[i]
                let progress = min(1.0, max(0.0, p.age / max(0.01, p.life)))
                layer.isHidden = false
                layer.opacity = Float(1.0 - progress)
                let glyph: String = {
                    switch p.kind {
                    case .heart: return "♥"
                    case .dust: return "●"
                    case .z: return progress > 0.5 ? "Z" : "z"
                    case .note: return "♪"
                    case .dizzyStar: return "★"
                    case .spark: return "✦"
                    }
                }()
                layer.string = glyph
                layer.fontSize = p.size * CGFloat(1.0 - progress * 0.2)
                layer.foregroundColor = p.tint.cgColor
                let box = p.size + 6
                layer.bounds = CGRect(x: 0, y: 0, width: box, height: box)
                layer.position = CGPoint(x: p.x - viewOffset.x, y: p.y - viewOffset.y)
            } else {
                layer.isHidden = true
            }
        }

        CATransaction.commit()
        return pose
    }

    func updateBackingScale(_ scale: CGFloat) {
        let next = max(1.0, scale)
        guard abs(next - backingScale) > 0.01 || abs(spriteLayer.contentsScale - next) > 0.01 else { return }
        backingScale = next
        containerLayer.contentsScale = next
        shadowLayer.contentsScale = next
        spriteLayer.contentsScale = next
        particleRoot.contentsScale = next
        for tl in particleLayers {
            tl.contentsScale = next
        }
        invalidateSpriteCache()
    }

    func invalidateSpriteCache() {
        lastFrameKey = -1
        lastTransformSig = ""
    }
}

// MARK: - Root Container NSView (NO draw(_:) -> ZERO Full-Screen Backing Store!)

private final class PetStageContainerView: NSView {
    var onMouseDownAt: ((CGPoint, Int) -> Void)?
    var onMouseDraggedAt: ((CGPoint) -> Void)?
    var onMouseUpAt: ((CGPoint, Int) -> Void)?
    var onMouseMovedAt: ((CGPoint) -> Void)?
    var onRightMouseDownAt: ((CGPoint, NSEvent) -> Void)?

    override var isOpaque: Bool { false }
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer = CALayer()
        layer?.backgroundColor = nil
        layer?.isOpaque = false
    }
    required init?(coder: NSCoder) { nil }

    override func mouseDown(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onMouseDownAt?(pt, event.clickCount)
    }

    override func mouseDragged(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onMouseDraggedAt?(pt)
    }

    override func mouseUp(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onMouseUpAt?(pt, event.clickCount)
    }

    override func mouseMoved(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onMouseMovedAt?(pt)
    }

    override func rightMouseDown(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        onRightMouseDownAt?(pt, event)
    }
}

// MARK: - PetStageWindow (Full-Work-Area GPU Stage + Zero-Polling Click-Through + Adaptive 60fps)

public final class PetStageWindow: NSObject {
    public let panel: NSPanel
    private let stageView: PetStageContainerView
    private let mainNode: PetActorNode
    private let mainHud: MainPetHudView

    private var subNodes: [String: PetActorNode] = [:]
    private var settings = PetSettings()
    private var menuProvider: () -> NSMenu

    private var activeDragActorId: String?
    private var pendingSingleClickWork: DispatchWorkItem?
    private var globalMouseMonitor: Any?
    private var localMouseMonitor: Any?
    private var displayTimer: DispatchSourceTimer?
    private var timerIsHighFPS: Bool = false
    private var lastTickAt: Double = CFAbsoluteTimeGetCurrent()
    private var screenObserver: NSObjectProtocol?
    private var currentScreen: NSScreen?
    private var currentDisplayID: CGDirectDisplayID?
    private var workAreaFrame: NSRect = .zero
    private var isFullStageExpanded: Bool = false
    private var calmSinceAt: Double = 0
    private var hasAppliedInitialSettings: Bool = false

    private var viewOffset: CGPoint {
        CGPoint(x: panel.frame.origin.x - workAreaFrame.origin.x, y: panel.frame.origin.y - workAreaFrame.origin.y)
    }

    public init(
        atlas: SpriteAtlas,
        settings: PetSettings,
        avatarImage: NSImage?,
        menuProvider: @escaping () -> NSMenu
    ) {
        self.settings = settings
        self.menuProvider = menuProvider

        let initialScreen = Self.primaryScreen()
        self.currentScreen = initialScreen
        self.currentDisplayID = Self.displayID(of: initialScreen)
        let initialBacking = max(1.0, initialScreen?.backingScaleFactor ?? 2.0)
        let workArea = Self.overlayBounds(for: initialScreen)
        self.workAreaFrame = workArea
        let startX = max(90, workArea.width - 120)
        let initialSnug = Self.snugFrame(centerWorkX: startX, workArea: workArea, scale: CGFloat(settings.mainScale))
        self.panel = NSPanel(
            contentRect: initialSnug,
            styleMask: [.borderless, .nonactivatingPanel],
            backing: .buffered,
            defer: false
        )
        panel.level = .screenSaver
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary]
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.hidesOnDeactivate = false
        panel.ignoresMouseEvents = true
        panel.acceptsMouseMovedEvents = true

        self.stageView = PetStageContainerView(frame: NSRect(origin: .zero, size: initialSnug.size))
        self.stageView.layer?.contentsScale = initialBacking
        panel.contentView = stageView

        let mainBody = CatMotionActor(
            actorId: "main",
            isSubagent: false,
            atlas: atlas,
            stageSize: workArea.size,
            scale: CGFloat(settings.mainScale),
            startX: startX,
            skyDrop: false
        )
        self.mainNode = PetActorNode(id: "main", body: mainBody, backingScale: initialBacking)
        stageView.layer?.addSublayer(mainNode.containerLayer)

        self.mainHud = MainPetHudView(frame: .zero)
        super.init()
        mainHud.setAvatar(avatarImage)
        mainHud.onClickBadge = { [weak self] in
            self?.mainNode.body.triggerGesture(.pawWave)
            self?.mainNode.body.setExpression(.happy, duration: 1.6)
            self?.wakeLoopNow()
        }
        stageView.addSubview(mainHud)

        mainBody.onSoundCue = { [weak self] cue in
            self?.playCue(cue)
        }

        wireStagePointerEvents()
        screenObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.didChangeScreenParametersNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            self?.updateStageBounds()
        }

        applySettings(settings, atlas: atlas, avatarImage: avatarImage)
        hasAppliedInitialSettings = true
    }

    deinit {
        stopEverything()
        if let obs = screenObserver { NotificationCenter.default.removeObserver(obs) }
    }

    private static func primaryScreen() -> NSScreen? {
        NSScreen.main ?? NSScreen.screens.first
    }

    private static func displayID(of screen: NSScreen?) -> CGDirectDisplayID? {
        guard let num = screen?.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else {
            return nil
        }
        return CGDirectDisplayID(num.uint32Value)
    }

    private static func isSameScreen(_ a: NSScreen?, _ b: NSScreen?) -> Bool {
        if a === b { return true }
        if let idA = displayID(of: a), let idB = displayID(of: b) {
            return idA == idB
        }
        return false
    }

    private static func screenContaining(_ globalPt: CGPoint) -> NSScreen? {
        if let exact = NSScreen.screens.first(where: { $0.frame.contains(globalPt) }) {
            return exact
        }
        return NSScreen.screens.first(where: { $0.frame.insetBy(dx: -1.0, dy: -1.0).contains(globalPt) })
    }

    private static func overlayBounds(for target: NSScreen? = nil) -> NSRect {
        let screen = target ?? primaryScreen()
        let wa = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let full = screen?.frame ?? wa
        var out = wa
        if wa == full {
            out.size.height = max(200, out.size.height - 2)
        }
        return out
    }

    private func applyBackingScale(for screen: NSScreen?) {
        let scale = max(1.0, screen?.backingScaleFactor ?? panel.backingScaleFactor)
        stageView.layer?.contentsScale = scale
        mainNode.updateBackingScale(scale)
        for node in subNodes.values {
            node.updateBackingScale(scale)
        }
    }

    /// Seamlessly migrates the transparent stage panel to `targetScreen` mid-drag without Space clipping or flicker.
    @discardableResult
    private func migrateStageForDrag(
        to targetScreen: NSScreen,
        draggedNode: PetActorNode,
        globalPt: CGPoint,
        now: Double
    ) -> Bool {
        guard targetScreen !== currentScreen && !Self.isSameScreen(targetScreen, currentScreen) else {
            return false
        }
        let oldWork = workAreaFrame
        let newWork = Self.overlayBounds(for: targetScreen)
        currentScreen = targetScreen
        currentDisplayID = Self.displayID(of: targetScreen)
        workAreaFrame = newWork
        isFullStageExpanded = true
        calmSinceAt = 0

        applyBackingScale(for: targetScreen)

        let delta = CGPoint(x: oldWork.origin.x - newWork.origin.x, y: oldWork.origin.y - newWork.origin.y)
        let newWorkPt = CGPoint(x: globalPt.x - newWork.origin.x, y: globalPt.y - newWork.origin.y)
        draggedNode.body.translateForScreenMigration(
            delta: delta,
            newStageSize: newWork.size,
            newHoldTarget: newWorkPt,
            now: now
        )
        draggedNode.invalidateSpriteCache()

        if draggedNode !== mainNode {
            mainNode.body.relocateCompanionToStage(oldStageSize: oldWork.size, newStageSize: newWork.size)
            mainNode.invalidateSpriteCache()
        }
        for node in subNodes.values where !node.isExiting && node !== draggedNode {
            node.body.relocateCompanionToStage(oldStageSize: oldWork.size, newStageSize: newWork.size)
            node.invalidateSpriteCache()
        }

        CATransaction.begin()
        CATransaction.setDisableActions(true)
        stageView.frame = NSRect(origin: .zero, size: newWork.size)
        panel.setFrame(newWork, display: true)
        renderNow(now: now)
        CATransaction.commit()
        return true
    }

    private static func snugFrame(centerWorkX: CGFloat, workArea: NSRect, scale: CGFloat) -> NSRect {
        let w = min(workArea.width, max(290.0, 220.0 * scale + 130.0))
        let h = min(workArea.height, max(310.0, 170.0 * scale + 185.0))
        let originX = min(max(workArea.minX, workArea.minX + centerWorkX - w * 0.5), max(workArea.minX, workArea.maxX - w))
        return NSRect(x: originX.rounded(), y: workArea.minY.rounded(), width: w.rounded(), height: h.rounded())
    }

    private func ensureFullStageIfNeeded(_ needFull: Bool) {
        if needFull {
            calmSinceAt = 0
            if !isFullStageExpanded {
                isFullStageExpanded = true
                panel.setFrame(workAreaFrame, display: false)
                stageView.frame = NSRect(origin: .zero, size: workAreaFrame.size)
                mainNode.invalidateSpriteCache()
                for n in subNodes.values { n.invalidateSpriteCache() }
            }
        } else if isFullStageExpanded {
            let now = CFAbsoluteTimeGetCurrent()
            if calmSinceAt == 0 { calmSinceAt = now; return }
            if now - calmSinceAt >= 1.2 {
                isFullStageExpanded = false
                let snug = Self.snugFrame(centerWorkX: mainNode.body.x, workArea: workAreaFrame, scale: mainNode.body.scale)
                panel.setFrame(snug, display: false)
                stageView.frame = NSRect(origin: .zero, size: snug.size)
                mainNode.invalidateSpriteCache()
                renderNow(now: now)
            }
        }
    }

    private func resolveActiveScreenAfterChange() -> (screen: NSScreen?, stayedOnSameScreen: Bool) {
        let screens = NSScreen.screens
        if let cid = currentDisplayID,
           let matched = screens.first(where: { Self.displayID(of: $0) == cid }) {
            return (matched, true)
        }
        if let cur = currentScreen,
           let matched = screens.first(where: { $0 === cur }) {
            return (matched, true)
        }
        return (Self.primaryScreen(), false)
    }

    private func updateStageBounds() {
        let oldWork = workAreaFrame
        let (resolvedScreen, stayedOnSameScreen) = resolveActiveScreenAfterChange()
        currentScreen = resolvedScreen
        currentDisplayID = Self.displayID(of: resolvedScreen)
        let next = Self.overlayBounds(for: resolvedScreen)
        workAreaFrame = next
        applyBackingScale(for: resolvedScreen)

        if !stayedOnSameScreen {
            activeDragActorId = nil
            mainNode.body.relocateCompanionToStage(oldStageSize: oldWork.size, newStageSize: next.size)
            for node in subNodes.values {
                node.body.relocateCompanionToStage(oldStageSize: oldWork.size, newStageSize: next.size)
                node.invalidateSpriteCache()
            }
        } else {
            mainNode.body.stageSize = next.size
            mainNode.body.x = min(max(40, mainNode.body.x), max(40, next.width - 40))
            for node in subNodes.values {
                node.body.stageSize = next.size
                node.body.x = min(max(40, node.body.x), max(40, next.width - 40))
                node.invalidateSpriteCache()
            }
        }
        mainNode.invalidateSpriteCache()

        if settings.petHidden {
            panel.setFrame(NSRect(x: next.minX, y: next.minY, width: 1, height: 1), display: false)
            return
        }
        let targetFrame = isFullStageExpanded
            ? next
            : Self.snugFrame(centerWorkX: mainNode.body.x, workArea: next, scale: mainNode.body.scale)
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        stageView.frame = NSRect(origin: .zero, size: targetFrame.size)
        panel.setFrame(targetFrame, display: true)
        renderNow()
        CATransaction.commit()
    }

    // MARK: - Public Controls

    public func applySettings(_ next: PetSettings, atlas: SpriteAtlas? = nil, avatarImage: NSImage? = nil) {
        let prevGlobalSubHud = self.settings.showSubagentHud
        self.settings = next
        if let atlas {
            mainNode.body.atlas = atlas
            mainNode.invalidateSpriteCache()
            if hasAppliedInitialSettings {
                mainNode.body.squashVel += 1.1
                mainNode.body.setExpression(.happy, duration: 1.1)
            }
        }
        if let avatarImage {
            mainHud.setAvatar(avatarImage)
        }
        mainNode.body.scale = CGFloat(next.mainScale)
        mainHud.showSpeech = next.showSpeechBubble
        mainHud.showStatus = next.showStatusPill
        mainHud.showTelemetry = next.showTelemetryBar
        mainHud.temperament = next.temperament
        mainHud.relayout()

        for node in subNodes.values {
            node.body.scale = CGFloat(next.subagentScale)
            if next.showSubagentHud != prevGlobalSubHud {
                node.localHudOverride = nil
            }
            refreshSubagentHud(node)
        }

        if next.petHidden {
            stopTimersAndMonitors()
            panel.ignoresMouseEvents = true
            panel.orderOut(nil)
            isFullStageExpanded = false
            panel.setFrame(NSRect(x: workAreaFrame.minX, y: workAreaFrame.minY, width: 1, height: 1), display: false)
        } else {
            if panel.frame.width <= 2 {
                let target = subNodes.isEmpty
                    ? Self.snugFrame(centerWorkX: mainNode.body.x, workArea: workAreaFrame, scale: mainNode.body.scale)
                    : workAreaFrame
                isFullStageExpanded = !subNodes.isEmpty
                panel.setFrame(target, display: false)
                stageView.frame = NSRect(origin: .zero, size: target.size)
                mainNode.invalidateSpriteCache()
            } else if !isFullStageExpanded {
                let snug = Self.snugFrame(centerWorkX: mainNode.body.x, workArea: workAreaFrame, scale: mainNode.body.scale)
                panel.setFrame(snug, display: false)
                stageView.frame = NSRect(origin: .zero, size: snug.size)
                mainNode.invalidateSpriteCache()
            }
            panel.orderFrontRegardless()
            installMouseMonitors()
            if next.clickThroughLocked { panel.ignoresMouseEvents = true }
            renderNow()
            if mainNode.body.needsContinuousTick || !subNodes.isEmpty {
                wakeLoopNow()
            } else {
                scheduleLoop(highFPS: false, delaySec: mainNode.body.nextDiscreteWakeInterval(now: CFAbsoluteTimeGetCurrent()))
            }
        }
    }

    public func resetCornerPosition() {
        activeDragActorId = nil
        let targetScreen = Self.primaryScreen()
        let oldWork = workAreaFrame
        let nextWork = Self.overlayBounds(for: targetScreen)
        let screenChanged = !Self.isSameScreen(targetScreen, currentScreen) || oldWork != nextWork

        currentScreen = targetScreen
        currentDisplayID = Self.displayID(of: targetScreen)
        workAreaFrame = nextWork
        applyBackingScale(for: targetScreen)

        mainNode.body.stageSize = nextWork.size
        mainNode.body.resetToBottomRight()
        mainNode.invalidateSpriteCache()

        for (idx, node) in subNodes.values.enumerated() {
            if screenChanged {
                node.body.relocateCompanionToStage(oldStageSize: oldWork.size, newStageSize: nextWork.size)
            } else {
                node.body.stageSize = nextWork.size
                let laneIdx = node.subItem?.slotIndex ?? idx
                node.body.x = Self.computeSubagentLaneX(slotIndex: laneIdx, stageWidth: nextWork.width)
            }
            node.invalidateSpriteCache()
        }

        guard !settings.petHidden else { return }
        let needFull = !subNodes.isEmpty
        isFullStageExpanded = needFull
        calmSinceAt = 0
        let targetFrame = needFull
            ? nextWork
            : Self.snugFrame(centerWorkX: mainNode.body.x, workArea: nextWork, scale: mainNode.body.scale)
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        stageView.frame = NSRect(origin: .zero, size: targetFrame.size)
        panel.setFrame(targetFrame, display: true)
        renderNow()
        CATransaction.commit()
        wakeLoopNow()
    }

    public func updateTelemetry(_ info: TelemetryInfo) {
        mainHud.updateTelemetry(info)
        if !settings.petHidden { renderNow() }
    }

    public func updateActivity(_ ev: ClientActivityEvent) {
        let now = CFAbsoluteTimeGetCurrent()
        mainNode.body.setExternalStatus(ev.status, workHint: ev.workHint)
        if let exprStr = ev.expression, let expr = PetExpression(rawValue: exprStr.lowercased()) {
            mainNode.body.setExpression(expr, duration: 2.6)
        }
        if let motion = ev.motion, !motion.isEmpty {
            mainNode.body.performMotionCommand(motion)
        }
        mainHud.updateStatus(status: ev.status, badge: ev.badge, thinking: ev.thinkingText)
        if let speech = ev.speechText, !speech.isEmpty {
            mainHud.setSpeech(speech, now: now)
        }
        if !settings.petHidden { wakeLoopNow() }
    }

    public func showSpeech(_ text: String?) {
        let now = CFAbsoluteTimeGetCurrent()
        mainHud.setSpeech(text, now: now)
        if !settings.petHidden { wakeLoopNow() }
    }

    public func triggerMainMotion(_ motion: String?, expression: String?) {
        if let exprStr = expression, let expr = PetExpression(rawValue: exprStr.lowercased()) {
            mainNode.body.setExpression(expr, duration: 2.4)
        }
        if let m = motion, !m.isEmpty {
            mainNode.body.performMotionCommand(m)
        }
        if !settings.petHidden { wakeLoopNow() }
    }

    public func syncSubagents(
        _ list: [SubagentItem],
        atlasResolver: (Int, SubagentItem) -> (atlas: SpriteAtlas, colorHex: String)
    ) {
        let nextMap = Dictionary(uniqueKeysWithValues: list.map { ($0.id, $0) })

        // Smooth 0.45s fade-out removal for retired subagents
        for (sid, node) in subNodes where nextMap[sid] == nil && !node.isExiting {
            node.isExiting = true
            CATransaction.begin()
            CATransaction.setAnimationDuration(0.45)
            node.containerLayer.opacity = 0.0
            CATransaction.commit()
            NSAnimationContext.runAnimationGroup { ctx in
                ctx.duration = 0.45
                node.subHudView?.animator().alphaValue = 0.0
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.48) { [weak self] in
                guard let self, let target = self.subNodes[sid], target.isExiting else { return }
                target.containerLayer.removeFromSuperlayer()
                target.subHudView?.removeFromSuperview()
                self.subNodes.removeValue(forKey: sid)
            }
        }

        // Update existing or stagger-drop new subagents
        for (idx, item) in list.enumerated() {
            if let existing = subNodes[item.id], !existing.isExiting {
                existing.subItem = item
                existing.body.setExternalStatus(item.status, workHint: Self.inferWorkHint(item))
                refreshSubagentHud(existing)
                continue
            }

            let resolved = atlasResolver(idx, item)
            let accent = Self.colorFromHex(resolved.colorHex)
            let laneIdx = item.slotIndex ?? idx
            let laneX = Self.computeSubagentLaneX(slotIndex: laneIdx, stageWidth: workAreaFrame.width)

            let delayMs = 45 + (idx % 6) * 95
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(delayMs)) { [weak self] in
                guard let self, self.subNodes[item.id] == nil else { return }
                self.ensureFullStageIfNeeded(true)
                let subBody = CatMotionActor(
                    actorId: item.id,
                    isSubagent: true,
                    atlas: resolved.atlas,
                    stageSize: self.workAreaFrame.size,
                    scale: CGFloat(self.settings.subagentScale),
                    startX: laneX,
                    skyDrop: true
                )
                subBody.setExternalStatus(item.status, workHint: Self.inferWorkHint(item))
                subBody.setExpression(.determined, duration: 2.6)
                subBody.onSoundCue = { [weak self] cue in self?.playCue(cue) }

                let subScaleFactor = max(1.0, self.currentScreen?.backingScaleFactor ?? self.panel.backingScaleFactor)
                let node = PetActorNode(id: item.id, body: subBody, backingScale: subScaleFactor)
                node.subItem = item
                node.accentColor = accent
                let hud = SubagentHudCardView(frame: .zero)
                hud.onClick = { [weak self, weak node] in
                    guard let node, node.body.state != .napping else { return }
                    node.body.triggerGesture(.pawWave)
                    node.body.setExpression(.wink, duration: 1.6)
                    self?.wakeLoopNow()
                }
                hud.onRightClick = { [weak self, weak node] event in
                    guard let self, let node else { return }
                    self.popUpSubagentMenu(for: node, event: event)
                }
                node.subHudView = hud
                self.refreshSubagentHud(node)

                self.stageView.layer?.addSublayer(node.containerLayer)
                self.stageView.addSubview(hud)
                self.subNodes[item.id] = node
                if !self.settings.petHidden { self.wakeLoopNow() }
            }
        }
        if !settings.petHidden { wakeLoopNow() }
    }

    public func clearSubagentHudOverrides() {
        for node in subNodes.values {
            node.localHudOverride = nil
            refreshSubagentHud(node)
        }
        if !settings.petHidden {
            renderNow()
            wakeLoopNow()
        }
    }

    private func refreshSubagentHud(_ node: PetActorNode) {
        guard let hud = node.subHudView, let item = node.subItem else { return }
        let wantShow = node.localHudOverride ?? settings.showSubagentHud
        var showName = settings.showSubagentName
        var showProgress = settings.showSubagentProgress
        var showBar = settings.showSubagentBar
        // 单只强制展示时若当前启用项实际无内容（含仅开进度条但无百分比），保底展示完整信息避免点击无反馈
        let willHaveContent = showName || showProgress || (showBar && item.progressPercent != nil)
        if node.localHudOverride == true && !willHaveContent {
            showName = true; showProgress = true; showBar = true
        }
        hud.configure(item: item, accent: node.accentColor, showName: showName, showProgress: showProgress, showBar: showBar)
        hud.isHidden = !(wantShow && hud.hasVisibleContent)
    }

    private func popUpSubagentMenu(for node: PetActorNode, event: NSEvent) {
        let menu = menuProvider()
        let currentlyVisible = !(node.subHudView?.isHidden ?? true)
        let toggleItem = NSMenuItem(
            title: currentlyVisible ? "隐藏此子代理头顶信息" : "显示此子代理头顶信息",
            action: #selector(menuToggleSingleSubagentHud(_:)),
            keyEquivalent: ""
        )
        toggleItem.target = self
        toggleItem.representedObject = node.id
        menu.insertItem(toggleItem, at: 0)
        menu.insertItem(.separator(), at: 1)
        NSMenu.popUpContextMenu(menu, with: event, for: stageView)
    }

    @objc private func menuToggleSingleSubagentHud(_ sender: NSMenuItem) {
        guard let sid = sender.representedObject as? String, let node = subNodes[sid], !node.isExiting else { return }
        let currentlyVisible = !(node.subHudView?.isHidden ?? true)
        node.localHudOverride = !currentlyVisible
        refreshSubagentHud(node)
        renderNow()
        wakeLoopNow()
    }

    public func stopEverything() {
        stopTimersAndMonitors()
        panel.orderOut(nil)
    }

    // MARK: - Pointer & Zero-Polling Click-Through Routing

    private func toWorkPoint(_ localPt: CGPoint) -> CGPoint {
        let off = viewOffset
        return CGPoint(x: localPt.x + off.x, y: localPt.y + off.y)
    }

    private func wireStagePointerEvents() {
        stageView.onMouseDownAt = { [weak self] localPt, clickCount in
            guard let self, !self.settings.clickThroughLocked else { return }
            if clickCount >= 2 {
                self.pendingSingleClickWork?.cancel()
                self.pendingSingleClickWork = nil
            }
            let pt = self.toWorkPoint(localPt)
            let now = CFAbsoluteTimeGetCurrent()
            if self.mainNode.body.pointerDown(pt, now: now) {
                self.activeDragActorId = "main"
                // Only expand full stage if already grabbed (mid-air catch); plain click stays in snug box without flashing drag!
                if self.mainNode.body.state == .held {
                    self.ensureFullStageIfNeeded(true)
                    self.renderNow(now: now)
                }
                self.wakeLoopNow()
                return
            }
            for (sid, node) in self.subNodes where !node.isExiting {
                if node.body.pointerDown(pt, now: now) {
                    self.activeDragActorId = sid
                    if node.body.state == .held { self.ensureFullStageIfNeeded(true) }
                    node.body.setExpression(.wink, duration: 1.5)
                    self.wakeLoopNow()
                    return
                }
            }
        }

        stageView.onMouseDraggedAt = { [weak self] _ in
            guard let self, let aid = self.activeDragActorId else { return }
            guard let node = (aid == "main") ? self.mainNode : self.subNodes[aid] else { return }
            let now = CFAbsoluteTimeGetCurrent()
            let globalPt = NSEvent.mouseLocation
            let wasDragging = (node.body.state == .held)

            if wasDragging,
               let targetScreen = Self.screenContaining(globalPt),
               targetScreen !== self.currentScreen {
                self.migrateStageForDrag(to: targetScreen, draggedNode: node, globalPt: globalPt, now: now)
            }

            let pt = CGPoint(x: globalPt.x - self.workAreaFrame.origin.x, y: globalPt.y - self.workAreaFrame.origin.y)
            node.body.pointerDragged(pt, now: now)

            if !wasDragging && node.body.state == .held {
                self.pendingSingleClickWork?.cancel()
                self.pendingSingleClickWork = nil
                self.ensureFullStageIfNeeded(true)
                if let targetScreen = Self.screenContaining(globalPt),
                   targetScreen !== self.currentScreen {
                    self.migrateStageForDrag(to: targetScreen, draggedNode: node, globalPt: globalPt, now: now)
                } else {
                    self.renderNow(now: now)
                }
            }
            self.wakeLoopNow()
        }

        stageView.onMouseUpAt = { [weak self] localPt, clicks in
            guard let self, let aid = self.activeDragActorId else { return }
            let now = CFAbsoluteTimeGetCurrent()
            let node = (aid == "main") ? self.mainNode : self.subNodes[aid]
            let pt: CGPoint
            if let node, node.body.state == .held {
                let globalPt = NSEvent.mouseLocation
                if let targetScreen = Self.screenContaining(globalPt),
                   targetScreen !== self.currentScreen {
                    self.migrateStageForDrag(to: targetScreen, draggedNode: node, globalPt: globalPt, now: now)
                }
                pt = CGPoint(x: globalPt.x - self.workAreaFrame.origin.x, y: globalPt.y - self.workAreaFrame.origin.y)
            } else {
                pt = self.toWorkPoint(localPt)
            }
            let outcome = node?.body.pointerUpResult(pt, clickCount: clicks, now: now, temperament: self.settings.temperament) ?? "none"
            self.activeDragActorId = nil
            self.updateMouseCapture(atWorkPoint: pt)

            if outcome == "double" {
                self.pendingSingleClickWork?.cancel()
                self.pendingSingleClickWork = nil
                self.wakeLoopNow()
            } else if outcome == "single", let targetNode = node {
                // Debounce single-click by 210ms so a double-click cancels it cleanly with ZERO conflict!
                self.pendingSingleClickWork?.cancel()
                let work = DispatchWorkItem { [weak self, weak targetNode] in
                    guard let self, let targetNode else { return }
                    self.pendingSingleClickWork = nil
                    targetNode.body.triggerSingleClick(temperament: self.settings.temperament)
                    self.wakeLoopNow()
                }
                self.pendingSingleClickWork = work
                DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(210), execute: work)
            } else {
                self.wakeLoopNow()
            }
        }

        // localMouseMonitor + globalMouseMonitor already cover all mouseMoved events once (avoids duplicate stroke/hover fires!)
        stageView.onMouseMovedAt = nil

        stageView.onRightMouseDownAt = { [weak self] localPt, event in
            guard let self else { return }
            let pt = self.toWorkPoint(localPt)
            if self.mainNode.body.hitTest(pt) {
                self.mainNode.body.handleRightClick()
                self.wakeLoopNow()
                let menu = self.menuProvider()
                NSMenu.popUpContextMenu(menu, with: event, for: self.stageView)
            } else {
                for node in self.subNodes.values where !node.isExiting && node.body.hitTest(pt) {
                    node.body.handleRightClick()
                    self.wakeLoopNow()
                    self.popUpSubagentMenu(for: node, event: event)
                    break
                }
            }
        }
    }

    private func installMouseMonitors() {
        guard globalMouseMonitor == nil else { return }
        globalMouseMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.mouseMoved]) { [weak self] _ in
            self?.handleGlobalMouseMoved()
        }
        localMouseMonitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved]) { [weak self] ev in
            self?.handleGlobalMouseMoved()
            return ev
        }
    }

    private func stopTimersAndMonitors() {
        displayTimer?.cancel(); displayTimer = nil
        timerIsHighFPS = false
        if let g = globalMouseMonitor { NSEvent.removeMonitor(g); globalMouseMonitor = nil }
        if let l = localMouseMonitor { NSEvent.removeMonitor(l); localMouseMonitor = nil }
    }

    private func handleGlobalMouseMoved() {
        guard !settings.petHidden else { return }
        let screenPt = NSEvent.mouseLocation
        let wa = workAreaFrame
        let workPt = CGPoint(x: screenPt.x - wa.origin.x, y: screenPt.y - wa.origin.y)
        let inside = workPt.x >= 0 && workPt.y >= 0 && workPt.x <= wa.width && workPt.y <= wa.height
        handleStageCursorMove(workPt, inside: inside)
    }

    private func handleStageCursorMove(_ workPt: CGPoint, inside: Bool) {
        let now = CFAbsoluteTimeGetCurrent()
        let petted = inside ? mainNode.body.handleHoverMove(workPt, now: now) : false
        if !inside {
            mainNode.body.updateHostCursor(workPt, insideStage: false, now: now)
        }
        for node in subNodes.values where !node.isExiting {
            if inside { _ = node.body.handleHoverMove(workPt, now: now) }
            else { node.body.updateHostCursor(workPt, insideStage: false, now: now) }
        }
        updateMouseCapture(atWorkPoint: inside ? workPt : nil)

        // Immediate ultra-responsive gaze repaint (no-op if sprite cell & transform unchanged!)
        _ = mainNode.render(now: now, temperament: settings.temperament, viewOffset: viewOffset)
        if petted { wakeLoopNow() }
    }

    private func updateMouseCapture(atWorkPoint pt: CGPoint?) {
        if settings.petHidden || settings.clickThroughLocked {
            if !panel.ignoresMouseEvents { panel.ignoresMouseEvents = true }
            return
        }
        if activeDragActorId != nil {
            if panel.ignoresMouseEvents { panel.ignoresMouseEvents = false }
            return
        }
        guard let pt else {
            if !panel.ignoresMouseEvents { panel.ignoresMouseEvents = true }
            return
        }
        let off = viewOffset
        let localPt = CGPoint(x: pt.x - off.x, y: pt.y - off.y)
        var over = mainNode.body.hitTest(pt)
        if !over {
            for r in mainHud.interactiveRectsInSuperview where r.contains(localPt) { over = true; break }
        }
        if !over {
            for node in subNodes.values where !node.isExiting {
                if node.body.hitTest(pt) { over = true; break }
                if let hud = node.subHudView, !hud.isHidden, hud.frame.insetBy(dx: -4, dy: -4).contains(localPt) {
                    over = true; break
                }
            }
        }
        let shouldIgnore = !over
        if panel.ignoresMouseEvents != shouldIgnore {
            panel.ignoresMouseEvents = shouldIgnore
        }
    }

    // MARK: - Adaptive 60fps Display Loop (Auto-Sleeps When Calm, 0% CPU When Hidden)

    private func wakeLoopNow() {
        guard !settings.petHidden else { return }
        scheduleLoop(highFPS: true, delaySec: 0.0)
    }

    private func scheduleLoop(highFPS: Bool, delaySec: Double) {
        guard !settings.petHidden else { return }
        if displayTimer == nil {
            let t = DispatchSource.makeTimerSource(queue: .main)
            t.setEventHandler { [weak self] in self?.tickFrame() }
            displayTimer = t
            t.resume()
        }
        if highFPS {
            if !timerIsHighFPS {
                timerIsHighFPS = true
                lastTickAt = CFAbsoluteTimeGetCurrent()
                displayTimer?.schedule(deadline: .now() + .milliseconds(Int(delaySec * 1000)), repeating: .milliseconds(16), leeway: .milliseconds(2))
            }
        } else {
            timerIsHighFPS = false
            let ms = max(28, Int(delaySec * 1000))
            displayTimer?.schedule(deadline: .now() + .milliseconds(ms), repeating: .never, leeway: .milliseconds(5))
        }
    }

    private func tickFrame() {
        guard !settings.petHidden else {
            stopTimersAndMonitors()
            return
        }
        let now = CFAbsoluteTimeGetCurrent()
        // Pass real elapsed time so discrete work-beat / yarn animations advance at exact 1.0x speed!
        let dt = max(now - lastTickAt, 0.004)
        lastTickAt = now

        let roamOn = settings.roam == "free"
        mainNode.body.step(dt: dt, now: now, roamEnabled: roamOn, temperament: settings.temperament)
        for node in subNodes.values where !node.isExiting {
            node.body.step(dt: dt, now: now, roamEnabled: false, temperament: settings.temperament)
        }
        _ = mainHud.tickTypewriter(now: now)

        let needFullStage = !subNodes.isEmpty ||
            mainNode.body.state == .held || mainNode.body.state == .airborne ||
            mainNode.body.state == .strolling || mainNode.body.state == .sprinting ||
            mainNode.body.state == .coiling
        ensureFullStageIfNeeded(needFullStage)
        renderNow(now: now)

        var need60 = mainNode.body.needsContinuousTick || mainHud.isTypingSpeech || (isFullStageExpanded && !needFullStage)
        var minWake = mainNode.body.nextDiscreteWakeInterval(now: now)
        for node in subNodes.values where !node.isExiting {
            if node.body.needsContinuousTick { need60 = true }
            minWake = min(minWake, node.body.nextDiscreteWakeInterval(now: now))
        }
        if need60 {
            if !timerIsHighFPS { scheduleLoop(highFPS: true, delaySec: 0.016) }
        } else {
            scheduleLoop(highFPS: false, delaySec: minWake)
        }
    }

    private func renderNow(now: Double = CFAbsoluteTimeGetCurrent()) {
        let off = viewOffset
        let mainPose = mainNode.render(now: now, temperament: settings.temperament, viewOffset: off)
        mainHud.positionAbove(
            headX: mainPose.position.x - off.x,
            headTopY: mainPose.headTopY - off.y,
            stageSize: panel.frame.size
        )

        // Render subagents & resolve non-overlapping overhead HUD layout
        var anchors: [(node: PetActorNode, x: CGFloat, y: CGFloat)] = []
        for node in subNodes.values {
            let p = node.render(now: now, temperament: settings.temperament, viewOffset: off)
            if !node.isExiting, let hud = node.subHudView, !hud.isHidden {
                anchors.append((node, p.position.x - off.x, p.headTopY - off.y + 6))
            }
        }
        anchors.sort { $0.x < $1.x }
        var placed: [(x: CGFloat, y: CGFloat)] = []
        let stageW = panel.frame.width
        let stageH = panel.frame.height
        for entry in anchors {
            guard let hud = entry.node.subHudView else { continue }
            let halfW = hud.frame.width * 0.5
            let cx = min(max(halfW + 10, entry.x), max(halfW + 10, stageW - halfW - 10))
            var by = entry.y
            for prev in placed {
                if abs(cx - prev.x) < halfW * 1.85 && abs(by - prev.y) < 46 {
                    by = prev.y + 48
                }
            }
            by = min(max(24, by), max(24, stageH - hud.frame.height - 8))
            hud.frame.origin = CGPoint(x: (cx - halfW).rounded(), y: by.rounded())
            placed.append((cx, by))
        }
    }

    private func playCue(_ cue: String) {
        guard settings.soundOn else { return }
        let name: String = {
            switch cue {
            case "grab": return "Tink"
            case "land": return "Bottle"
            case "purr": return "Purr"
            case "happy": return "Glass"
            default: return "Pop"
            }
        }()
        NSSound(named: .init(name))?.play()
    }

    private static func computeSubagentLaneX(slotIndex: Int, stageWidth: CGFloat) -> CGFloat {
        let usableRight = max(260, stageWidth - 260)
        let usableLeft: CGFloat = 105
        let span = max(140, usableRight - usableLeft)
        let spacing: CGFloat = 148
        let maxCols = max(1, Int(floor(span / spacing)) + 1)
        let col = slotIndex % maxCols
        let wave = slotIndex / maxCols
        let stagger: CGFloat = (wave % 2 == 1) ? 68 : 0
        return max(usableLeft, min(usableRight, usableRight - CGFloat(col) * spacing - stagger))
    }

    private static func inferWorkHint(_ item: SubagentItem) -> String {
        let text = "\(item.progressText ?? "") \(item.role)".lowercased()
        if text.contains("读") || text.contains("查") || text.contains("搜") || text.contains("审") || text.contains("read") || text.contains("search") {
            return "read"
        }
        if text.contains("等") || text.contains("休") || item.status.uppercased() == "WAITING" { return "wait" }
        if text.contains("跑") || text.contains("测") || text.contains("命令") || text.contains("构建") { return "cmd" }
        if text.contains("写") || text.contains("改") || text.contains("编") || text.contains("修") { return "code" }
        return "think"
    }

    private static func colorFromHex(_ hex: String) -> NSColor {
        let clean = hex.trimmingCharacters(in: CharacterSet(charactersIn: "# "))
        guard clean.count == 6, let val = UInt32(clean, radix: 16) else {
            return NSColor(calibratedRed: 0.55, green: 0.48, blue: 0.97, alpha: 1)
        }
        return NSColor(
            calibratedRed: CGFloat((val >> 16) & 0xFF) / 255.0,
            green: CGFloat((val >> 8) & 0xFF) / 255.0,
            blue: CGFloat(val & 0xFF) / 255.0,
            alpha: 1.0
        )
    }
}

// MARK: - Risky Command Approval Alert Panel

public final class ApprovalAlertPanel {
    private var panel: NSPanel?
    private var currentId: String?
    public var onDecision: ((String, String) -> Void)?

    public func present(_ req: ApprovalRequest) {
        dismiss()
        currentId = req.id
        let screen = NSScreen.main?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let w: CGFloat = 380, h: CGFloat = 152
        let p = NSPanel(
            contentRect: NSRect(x: screen.maxX - w - 28, y: screen.minY + 180, width: w, height: h),
            styleMask: [.titled, .fullSizeContentView, .nonactivatingPanel],
            backing: .buffered, defer: false
        )
        p.titleVisibility = .hidden
        p.titlebarAppearsTransparent = true
        p.level = .screenSaver
        p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        let box = NSVisualEffectView(frame: NSRect(x: 0, y: 0, width: w, height: h))
        box.material = .hudWindow
        box.state = .active

        let titleLbl = NSTextField(labelWithString: "喵宠安全门禁 · 请确认敏感命令")
        titleLbl.font = .systemFont(ofSize: 13, weight: .bold)
        titleLbl.frame = NSRect(x: 18, y: h - 34, width: w - 36, height: 20)

        let cmdText = String((req.command.isEmpty ? (req.summary ?? "未知命令") : req.command).prefix(110))
        let cmdLbl = NSTextField(wrappingLabelWithString: cmdText)
        cmdLbl.font = .monospacedSystemFont(ofSize: 11, weight: .regular)
        cmdLbl.frame = NSRect(x: 18, y: 52, width: w - 36, height: 54)

        let denyBtn = NSButton(title: "拒绝拦截", target: self, action: #selector(handleDeny))
        denyBtn.bezelStyle = .rounded
        denyBtn.frame = NSRect(x: w - 196, y: 14, width: 84, height: 28)

        let allowBtn = NSButton(title: "允许执行", target: self, action: #selector(handleAllow))
        allowBtn.bezelStyle = .rounded
        allowBtn.keyEquivalent = "\r"
        allowBtn.frame = NSRect(x: w - 102, y: 14, width: 84, height: 28)

        box.addSubview(titleLbl); box.addSubview(cmdLbl); box.addSubview(denyBtn); box.addSubview(allowBtn)
        p.contentView = box
        p.orderFrontRegardless()
        self.panel = p
    }

    public func dismiss() {
        panel?.orderOut(nil)
        panel = nil
        currentId = nil
    }

    @objc private func handleAllow() {
        if let id = currentId { onDecision?(id, "allow") }
        dismiss()
    }

    @objc private func handleDeny() {
        if let id = currentId { onDecision?(id, "deny") }
        dismiss()
    }
}

// MARK: - Global Click-Through HotKey (⌥⇧W)

public final class HotKeyMonitor {
    private var hotKeyRef: EventHotKeyRef?
    private var eventHandlerRef: EventHandlerRef?
    public static var sharedCallback: (() -> Void)?

    public init(onToggle: @escaping () -> Void) {
        HotKeyMonitor.sharedCallback = onToggle
        var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        InstallEventHandler(GetApplicationEventTarget(), { _, _, _ -> OSStatus in
            DispatchQueue.main.async { HotKeyMonitor.sharedCallback?() }
            return noErr
        }, 1, &spec, nil, &eventHandlerRef)
        let hkID = EventHotKeyID(signature: OSType(0x4D504554), id: 1)
        RegisterEventHotKey(UInt32(kVK_ANSI_W), UInt32(optionKey | shiftKey), hkID, GetApplicationEventTarget(), 0, &hotKeyRef)
    }

    deinit {
        if let hk = hotKeyRef { UnregisterEventHotKey(hk) }
        if let eh = eventHandlerRef { RemoveEventHandler(eh) }
    }
}

// MARK: - macOS Menu Bar Status Item

public final class StatusBarController: NSObject {
    private var statusItem: NSStatusItem?
    public var menuBuilder: (() -> NSMenu)?

    public func update(trayHidden: Bool, icon: NSImage, tooltip: String) {
        if trayHidden {
            if let item = statusItem { NSStatusBar.system.removeStatusItem(item); statusItem = nil }
            return
        }
        if statusItem == nil {
            statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        }
        statusItem?.button?.image = icon
        statusItem?.button?.toolTip = tooltip
        statusItem?.menu = menuBuilder?()
    }
}
