import AppKit
import CoreGraphics
import Foundation
import ImageIO

// MARK: - SpriteAtlas (Cached Decode + Per-Cell Alpha Head-Height & Hold-Frame Scan)

public final class SpriteAtlas {
    public let variant: PetVariant
    public let cols: Int
    public let rows: Int
    public let asymmetric: Bool
    public let cellW: Int
    public let cellH: Int

    public private(set) var animatedFrames: [CGImage] = []
    public private(set) var animatedDelaysMs: [Int] = []
    public private(set) var hasHoldCell: Bool = false
    public private(set) var hasHoldSwayLeft: Bool = false
    public private(set) var hasHoldSwayRight: Bool = false
    public private(set) var hasGazeRows: Bool = false

    private var sheetImage: CGImage?
    private var cellCache: [Int: CGImage] = [:]
    private var topYRatios: [CGFloat] = []

    public init(variant: PetVariant, assetURL: URL?) {
        self.variant = variant
        self.cols = max(1, variant.cols)
        self.rows = max(1, variant.rows)
        self.asymmetric = variant.asymmetric ?? (variant.layout == "codex-v2-8x11")

        var loadedSheet: CGImage?
        var animFrames: [CGImage] = []
        var animDelays: [Int] = []
        var cw = max(1, variant.frameWidth)
        var ch = max(1, variant.frameHeight)

        if let url = assetURL {
            let opts: [CFString: Any] = [
                kCGImageSourceShouldCache: true,
                kCGImageSourceShouldCacheImmediately: true
            ]
            if let src = CGImageSourceCreateWithURL(url as CFURL, opts as CFDictionary) {
                let count = CGImageSourceGetCount(src)
                if count > 0, let first = CGImageSourceCreateImageAtIndex(src, 0, opts as CFDictionary) {
                    if variant.layout == "single-image" && count > 1 {
                        for i in 0..<count {
                            if let cg = CGImageSourceCreateImageAtIndex(src, i, opts as CFDictionary) {
                                animFrames.append(cg)
                                animDelays.append(Self.frameDelayMs(source: src, index: i))
                            }
                        }
                        loadedSheet = animFrames.first ?? first
                        cw = first.width
                        ch = first.height
                    } else {
                        // Detach from ImageIO lazy backing immediately into a single owned bitmap (prevents 200MB+ ImageIO crop duplication!)
                        loadedSheet = Self.materializeOwnedBitmap(first) ?? first
                        cw = max(1, first.width / self.cols)
                        ch = max(1, first.height / self.rows)
                    }
                }
            }
        }

        if loadedSheet == nil && animFrames.isEmpty {
            let ph = Self.makeFallbackCatImage()
            loadedSheet = ph
            cw = ph.width
            ch = ph.height
        }

        self.sheetImage = loadedSheet
        self.animatedFrames = animFrames
        self.animatedDelaysMs = animDelays
        self.cellW = cw
        self.cellH = ch
        self.topYRatios = Array(repeating: 0.14, count: self.rows * self.cols)
        self.scanAtlasMetrics()
    }

    public var aspectRatio: CGFloat {
        guard cellH > 0 else { return 192.0 / 208.0 }
        return CGFloat(cellW) / CGFloat(cellH)
    }

    /// Normalized top opaque Y fraction from top of cell (`0.0` = very top edge, `1.0` = bottom edge).
    public func topYRatio(row: Int, col: Int) -> CGFloat {
        let r = min(max(0, row), rows - 1)
        let c = min(max(0, col), cols - 1)
        let idx = r * cols + c
        return idx < topYRatios.count ? topYRatios[idx] : 0.14
    }

    public func frame(row: Int, col: Int, mirrored: Bool = false) -> CGImage? {
        if variant.layout == "single-image", let first = animatedFrames.first ?? sheetImage {
            if !mirrored { return first }
            if let cached = cellCache[0x10000] { return cached }
            let out = Self.mirrorHorizontally(first) ?? first
            cellCache[0x10000] = out
            return out
        }
        guard let sheet = sheetImage else { return nil }
        let r = min(max(0, row), rows - 1)
        let c = min(max(0, col), cols - 1)
        let key = (r << 8) | c | (mirrored ? 0x10000 : 0)
        if let cached = cellCache[key] { return cached }
        let rect = CGRect(x: c * cellW, y: r * cellH, width: cellW, height: cellH)
        guard let cropped = sheet.cropping(to: rect) else { return sheet }
        // Copy only the 192x208 cell pixels (~156KB) into a tiny standalone CGImage so CALayer uploads 156KB instead of the 14MB full sheet!
        let out = Self.copyCellBitmap(cropped, mirrored: mirrored) ?? cropped
        if cellCache.count > 96 { cellCache.removeAll(keepingCapacity: true) }
        cellCache[key] = out
        return out
    }

    /// Sharp @2x (`44x44` -> `22x22pt`) menu bar icon with tight alpha crop and balanced padding.
    public func makeTrayIcon(pointSize: CGFloat = 22, thumbURL: URL? = nil) -> NSImage {
        let base: CGImage = {
            if let u = thumbURL,
               let src = CGImageSourceCreateWithURL(u as CFURL, nil),
               let cg = CGImageSourceCreateImageAtIndex(src, 0, nil) {
                return cg
            }
            return frame(row: 0, col: 0) ?? Self.makeFallbackCatImage()
        }()

        let canvasPx = Int(pointSize * 2.0) // 44x44 @2x
        let innerMax = CGFloat(canvasPx) - 8.0 // 36x36 inner max
        let cropped = Self.cropOpaqueBounds(base, alphaThreshold: 8) ?? base

        guard let ctx = CGContext(
            data: nil,
            width: canvasPx,
            height: canvasPx,
            bitsPerComponent: 8,
            bytesPerRow: canvasPx * 4,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            let fallback = NSImage(cgImage: base, size: NSSize(width: pointSize, height: pointSize))
            return fallback
        }
        ctx.interpolationQuality = .high
        let sc = min(innerMax / CGFloat(max(1, cropped.width)), innerMax / CGFloat(max(1, cropped.height)))
        let dw = CGFloat(cropped.width) * sc
        let dh = CGFloat(cropped.height) * sc
        let dx = (CGFloat(canvasPx) - dw) * 0.5
        let dy = (CGFloat(canvasPx) - dh) * 0.5
        ctx.draw(cropped, in: CGRect(x: dx, y: dy, width: dw, height: dh))

        if let rendered = ctx.makeImage() {
            let img = NSImage(size: NSSize(width: pointSize, height: pointSize))
            let rep = NSBitmapImageRep(cgImage: rendered)
            rep.size = NSSize(width: pointSize, height: pointSize)
            img.addRepresentation(rep)
            return img
        }
        return NSImage(cgImage: base, size: NSSize(width: pointSize, height: pointSize))
    }

    private func scanAtlasMetrics() {
        guard let sheet = sheetImage else { return }
        if variant.layout == "single-image" {
            if let ratio = Self.singleImageTopRatio(sheet) { topYRatios = [ratio] }
            return
        }
        // Downsample moderately if very large for ultra-fast (<4ms) single-pass alpha scan
        let maxScanW = min(sheet.width, 768)
        let scale = CGFloat(maxScanW) / CGFloat(max(1, sheet.width))
        let scanW = max(cols, Int((CGFloat(sheet.width) * scale).rounded()))
        let scanH = max(rows, Int((CGFloat(sheet.height) * scale).rounded()))
        guard let ctx = CGContext(
            data: nil,
            width: scanW,
            height: scanH,
            bitsPerComponent: 8,
            bytesPerRow: scanW * 4,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else { return }
        ctx.interpolationQuality = .low
        ctx.draw(sheet, in: CGRect(x: 0, y: 0, width: scanW, height: scanH))
        guard let rawPtr = ctx.data else { return }
        let buf = rawPtr.assumingMemoryBound(to: UInt8.self)

        let scW = CGFloat(scanW) / CGFloat(cols)
        let scH = CGFloat(scanH) / CGFloat(rows)

        for r in 0..<rows {
            let y0 = max(0, Int(floor(CGFloat(r) * scH)))
            let y1 = min(scanH, Int(ceil(CGFloat(r + 1) * scH)))
            for c in 0..<cols {
                let x0 = max(0, Int(floor(CGFloat(c) * scW)))
                let x1 = min(scanW, Int(ceil(CGFloat(c + 1) * scW)))
                var firstOpaqueY: Int?
                var opaqueCount = 0
                for y in y0..<y1 {
                    let rowBase = y * scanW
                    for x in x0..<x1 {
                        let a = buf[(rowBase + x) * 4 + 3]
                        if a > 20 {
                            opaqueCount += 1
                            if firstOpaqueY == nil { firstOpaqueY = y }
                        }
                    }
                }
                if let fy = firstOpaqueY, y1 > y0 {
                    topYRatios[r * cols + c] = CGFloat(fy - y0) / CGFloat(y1 - y0)
                }
                if variant.layout == "codex-v2-8x11" && r == 4 {
                    let threshold = max(6, Int(24.0 * scale * scale))
                    if c == 5 && opaqueCount >= threshold { hasHoldCell = true }
                    if c == 6 && opaqueCount >= threshold { hasHoldSwayLeft = true }
                    if c == 7 && opaqueCount >= threshold { hasHoldSwayRight = true }
                }
            }
        }
        hasGazeRows = (variant.layout == "codex-v2-8x11" && rows >= 11)
    }

    private static func singleImageTopRatio(_ img: CGImage) -> CGFloat? {
        let w = min(img.width, 160)
        let h = min(img.height, 160)
        guard let ctx = CGContext(
            data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else { return nil }
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        guard let ptr = ctx.data?.assumingMemoryBound(to: UInt8.self) else { return nil }
        for y in 0..<h {
            for x in 0..<w where ptr[(y * w + x) * 4 + 3] > 20 {
                return CGFloat(y) / CGFloat(max(1, h))
            }
        }
        return nil
    }

    private static func cropOpaqueBounds(_ img: CGImage, alphaThreshold: UInt8) -> CGImage? {
        let w = img.width, h = img.height
        guard w > 0, h > 0,
              let ctx = CGContext(
                data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
              ) else { return nil }
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        guard let ptr = ctx.data?.assumingMemoryBound(to: UInt8.self) else { return nil }
        var minX = w, minY = h, maxX = -1, maxY = -1
        for y in 0..<h {
            let row = y * w
            for x in 0..<w where ptr[(row + x) * 4 + 3] > alphaThreshold {
                if x < minX { minX = x }
                if y < minY { minY = y }
                if x > maxX { maxX = x }
                if y > maxY { maxY = y }
            }
        }
        guard maxX >= minX, maxY >= minY else { return nil }
        return img.cropping(to: CGRect(x: minX, y: minY, width: maxX - minX + 1, height: maxY - minY + 1))
    }

    private static func frameDelayMs(source: CGImageSource, index: Int) -> Int {
        guard let props = CGImageSourceCopyPropertiesAtIndex(source, index, nil) as? [CFString: Any] else { return 120 }
        if let gif = props[kCGImagePropertyGIFDictionary] as? [CFString: Any],
           let d = (gif[kCGImagePropertyGIFUnclampedDelayTime] as? Double) ?? (gif[kCGImagePropertyGIFDelayTime] as? Double) {
            return max(40, Int(d * 1000.0))
        }
        if let webp = props[kCGImagePropertyWebPDictionary] as? [CFString: Any],
           let d = (webp[kCGImagePropertyWebPUnclampedDelayTime] as? Double) ?? (webp[kCGImagePropertyWebPDelayTime] as? Double) {
            return max(40, Int(d * 1000.0))
        }
        return 120
    }

    private static func materializeOwnedBitmap(_ img: CGImage) -> CGImage? {
        let w = img.width, h = img.height
        guard w > 0, h > 0,
              let ctx = CGContext(
                data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
              ) else { return nil }
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        return ctx.makeImage()
    }

    private static func copyCellBitmap(_ img: CGImage, mirrored: Bool) -> CGImage? {
        let w = img.width, h = img.height
        guard w > 0, h > 0,
              let ctx = CGContext(
                data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
              ) else { return nil }
        if mirrored {
            ctx.translateBy(x: CGFloat(w), y: 0)
            ctx.scaleBy(x: -1, y: 1)
        }
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        return ctx.makeImage()
    }

    private static func mirrorHorizontally(_ img: CGImage) -> CGImage? {
        copyCellBitmap(img, mirrored: true)
    }

    private static func makeFallbackCatImage() -> CGImage {
        let ctx = CGContext(
            data: nil, width: 96, height: 104, bitsPerComponent: 8, bytesPerRow: 384,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        )!
        ctx.setFillColor(CGColor(red: 0.22, green: 0.20, blue: 0.21, alpha: 1.0))
        ctx.fillEllipse(in: CGRect(x: 20, y: 14, width: 56, height: 52))
        ctx.fillEllipse(in: CGRect(x: 24, y: 50, width: 48, height: 42))
        return ctx.makeImage()!
    }
}

// MARK: - Physics, Particles, Expressions & Work-Beat Types

public enum PetBodyMode: Equatable {
    case idle, walk, run, crouch, air, land, drag, sit, sleep, wake, look, dizzy, dance
}

public enum PetAirKind: Equatable {
    case jump, drop, throw_
}

public enum PetPulseKind: Equatable {
    case none, nod, shake, shiver, wave, spin
}

public enum PetExpression: String {
    case neutral, happy, love, wink, blush, shy, excited, sleepy, thinking, determined, confused, flustered, dizzy
}

public enum PetParticleKind {
    case heart, dust, z, note, dizzyStar, spark
}

public struct PetParticle {
    public var kind: PetParticleKind
    public var x: CGFloat
    public var y: CGFloat
    public var vx: CGFloat
    public var vy: CGFloat
    public var age: Double
    public var life: Double
    public var size: CGFloat
    public var phase: Double
    public var tint: NSColor
}

public struct SpriteRenderPose {
    public var image: CGImage?
    public var row: Int
    public var col: Int
    public var mirrored: Bool
    public var position: CGPoint
    public var anchorPoint: CGPoint
    public var size: CGSize
    public var scaleX: CGFloat
    public var scaleY: CGFloat
    public var rotationDeg: CGFloat // positive = clockwise visually (applied as -rad in Y-up CoreAnimation)
    public var shadowCenter: CGPoint
    public var shadowRadiusX: CGFloat
    public var shadowRadiusY: CGFloat
    public var shadowAlpha: CGFloat
    public var headTopY: CGFloat
}

// MARK: - PetPhysicsBody (60fps Springs, Drag Sway, Gravity Jump/Throw/Land, 19° Gaze Hysteresis, WorkBeat)

public final class PetPhysicsBody {
    private static let gravity: CGFloat = 2300.0
    private static let scruffFromTopRatio: CGFloat = 36.0 / 256.0
    private static let maxYarnBeatSec: Double = 3.5

    private static let idleBlinkDurationsMs = [280, 110, 110, 140, 140, 320]
    private static let waveDurationsMs = [140, 140, 140, 280]
    private static let failDurationsMs = [220, 170, 170, 170, 170, 170, 170, 360]
    private static let sleepDurationsMs = [260, 220, 220, 220, 220, 420]
    private static let yarnDurationsMs = [190, 165, 160, 175, 165, 245]
    private static let reviewDurationsMs = [440, 210, 210, 240, 210, 520]
    private static let gentleGlanceDirs = [1, 2, 3, 13, 14, 15]

    public let actorId: String
    public let isSubagent: Bool
    public var atlas: SpriteAtlas
    public var personaSeed: UInt32
    public var scale: CGFloat = 0.85

    // Stage bounds (AppKit Y-up, origin bottom-left)
    public var stageSize: CGSize = CGSize(width: 1440, height: 900)
    public var floorY: CGFloat = 14.0

    // Core position & kinematics (feet center in stage points)
    public var x: CGFloat = 1280.0
    public var y: CGFloat = 14.0
    public var vx: CGFloat = 0.0
    public var vy: CGFloat = 0.0
    public var facing: CGFloat = -1.0 // +1 right, -1 left

    // Drag scruff kinematics
    public private(set) var pressing: Bool = false
    private var pressStartTime: Double = 0
    private var pressPoint: CGPoint = .zero
    private var dragX: CGFloat = 0
    private var dragY: CGFloat = 0
    private var dragTarget: CGPoint = .zero
    private var dragVx: CGFloat = 0
    private var dragVy: CGFloat = 0
    private var dragHistory: [(t: Double, x: CGFloat, y: CGFloat)] = []

    // Mode, external AI status, expression & pulse overlays
    public private(set) var mode: PetBodyMode = .idle
    public private(set) var modeT: Double = 0
    public private(set) var airKind: PetAirKind = .drop
    public private(set) var expr: PetExpression = .neutral
    private var exprRemaining: Double = 0

    public private(set) var pulse: PetPulseKind = .none
    private var pulseT: Double = 0
    private var pulseDuration: Double = 0

    public var externalStatus: String = "IDLE"
    public var workHint: String = ""
    public var isThinking: Bool = false
    private var statusElapsed: Double = 0

    // Springs & smooth head tracking
    public private(set) var sq: CGFloat = 0
    public var sqv: CGFloat = 0
    public private(set) var tilt: CGFloat = 0
    public private(set) var tiltV: CGFloat = 0
    private var smoothedHeadTopY: CGFloat = 0
    private var hasInitializedHeadY: Bool = false

    // Gaze (never mutates mode!)
    private var cursorPt: CGPoint = .zero
    private var cursorUpdatedAt: Double = -999
    private var cursorInsideStage: Bool = false
    private var prevGazeSector: Int?
    private var blinkNextAt: Double = 4.2
    private var blinkStartAt: Double = -1

    // Petting / stroking accumulator
    private var lastHoverPt: CGPoint?
    private var lastHoverOnCatAt: Double = -99
    private var strokeAcc: CGFloat = 0
    private var lastPurrAt: Double = -99
    private var pettingVisualUntil: Double = -99

    // Roam & autonomous behavior
    private var walkTargetX: CGFloat = 0
    private var nextDecisionAt: Double = 18.0
    private var roamHoldUntil: Double = 0
    private var crouchNextJumpV: CGFloat = 480.0
    private var crouchNextJumpVx: CGFloat = 0.0
    private var nextSleepZAt: Double = 0.8
    private var nextRunDustAt: Double = 0.12

    // Clock & particles
    public private(set) var elapsedT: Double = 0
    public private(set) var particles: [PetParticle] = []

    // Optional sound feedback callback (main thread)
    public var onSoundCue: ((String) -> Void)?

    public init(
        actorId: String,
        isSubagent: Bool,
        atlas: SpriteAtlas,
        stageSize: CGSize,
        scale: CGFloat,
        startX: CGFloat,
        skyDrop: Bool
    ) {
        self.actorId = actorId
        self.isSubagent = isSubagent
        self.atlas = atlas
        self.stageSize = stageSize
        self.scale = scale
        self.personaSeed = Self.fnv1a(actorId)
        self.x = startX
        self.facing = -1.0
        self.blinkNextAt = 3.6 + Double.random(in: 0.0...1.4)
        self.nextDecisionAt = Double.random(in: 18.0...34.0)

        if skyDrop {
            self.y = max(floorY + 260, stageSize.height - 60)
            self.vy = -120
            self.mode = .air
            self.airKind = .drop
            self.modeT = 0
        } else {
            self.y = floorY
            self.mode = .idle
            self.modeT = 0
        }
    }

    public var displaySize: CGSize {
        let h = max(44.0, 132.0 * scale)
        let w = h * atlas.aspectRatio
        return CGSize(width: w, height: h)
    }

    public func hitRect() -> CGRect {
        let sz = displaySize
        if mode == .drag {
            let bottomY = dragY - sz.height * (1.0 - Self.scruffFromTopRatio)
            return CGRect(x: dragX - sz.width * 0.52, y: bottomY - 6, width: sz.width * 1.04, height: sz.height + 14)
        }
        return CGRect(x: x - sz.width * 0.48, y: y - 4, width: sz.width * 0.96, height: sz.height + 8)
    }

    public func hitTest(_ pt: CGPoint) -> Bool {
        hitRect().contains(pt)
    }

    public func headTopStageY() -> CGFloat {
        if hasInitializedHeadY { return smoothedHeadTopY }
        return y + displaySize.height * 0.86
    }

    public func resetToBottomRight() {
        let sz = displaySize
        let targetX = max(sz.width * 0.6 + 24, stageSize.width - sz.width * 0.5 - 64)
        x = targetX
        y = floorY
        vx = 0; vy = 0
        facing = -1
        pressing = false
        mode = .idle
        modeT = 0
        sqv += 1.6
        setExpression(.happy, duration: 1.5)
        doPulse(.wave)
    }

    // MARK: - External AI & Interactive Commands

    public func setExternalStatus(_ raw: String, workHint hint: String? = nil) {
        let norm = Self.normalizeStatus(raw)
        if let hint, !hint.isEmpty { self.workHint = hint.lowercased() }
        if norm != externalStatus {
            externalStatus = norm
            statusElapsed = 0
        }
        if norm == "WAITING" || norm == "SLEEP" {
            if mode != .drag && mode != .air {
                setMode(.sleep)
            }
        } else if mode == .sleep && isActiveWorkStatus(norm) {
            setMode(.idle)
            sqv += 1.1
        }
        if norm == "ERROR" && mode != .drag {
            doPulse(.shiver)
            setExpression(.flustered, duration: 2.8)
        }
    }

    public func setExpression(_ next: PetExpression, duration: Double = 2.4) {
        expr = next
        exprRemaining = max(0.3, duration)
    }

    public func holdRoam(_ seconds: Double) {
        roamHoldUntil = max(roamHoldUntil, elapsedT + seconds)
    }

    public func doWord(_ word: String) {
        let w = word.lowercased()
        switch w {
        case "wave", "greet":
            doPulse(.wave)
        case "nod":
            doPulse(.nod)
        case "shake":
            doPulse(.shake)
        case "shiver", "error":
            doPulse(.shiver)
        case "spin":
            doPulse(.spin)
        case "dance":
            if mode != .drag && mode != .air {
                setMode(.dance)
                setExpression(.excited, duration: 2.4)
                spawnParticle(.note, count: 3)
            }
        case "hop", "jump":
            if mode != .drag && mode != .air {
                startCrouchToHop(jumpV: 480, vx: 0)
            }
        case "sleep":
            if mode != .drag && mode != .air { setMode(.sleep) }
        case "stand", "wake":
            if mode == .sleep || mode == .sit {
                setMode(.air)
                airKind = .jump
                vy = 320
                sqv -= 1.2
            }
        default:
            break
        }
    }

    public func doPulse(_ kind: PetPulseKind) {
        pulse = kind
        pulseT = 0
        switch kind {
        case .wave: pulseDuration = 0.85
        case .nod: pulseDuration = 0.55
        case .shake: pulseDuration = 0.65
        case .shiver: pulseDuration = 0.90
        case .spin: pulseDuration = 0.65
        case .none: pulseDuration = 0
        }
    }

    // MARK: - Pointer Interactions (Drag Sway, Throw/Jump, Click Hop, Double-Click Dance, Petting, Gaze)

    public func updateHostCursor(_ pt: CGPoint, insideStage: Bool, now: Double) {
        cursorPt = pt
        cursorInsideStage = insideStage
        cursorUpdatedAt = now
    }

    public func handleHoverMove(_ pt: CGPoint, now: Double) -> Bool {
        updateHostCursor(pt, insideStage: true, now: now)
        guard !pressing && mode != .drag && mode != .air && mode != .dizzy else {
            lastHoverPt = nil
            return false
        }
        guard hitTest(pt) else {
            lastHoverPt = nil
            // Gentle time-based decay only after cursor leaves body for >0.45s (prevents 1px edge graze reset)
            if now - lastHoverOnCatAt > 0.45 {
                strokeAcc = max(0, strokeAcc - 32)
            }
            return false
        }
        lastHoverOnCatAt = now
        if let prev = lastHoverPt {
            let d = hypot(pt.x - prev.x, pt.y - prev.y)
            if d > 1.0 && d < 120 {
                strokeAcc += d
                // Proportional threshold (~105-150px = 1.5 gentle strokes across the cat!)
                let threshold = max(85.0, min(155.0, displaySize.width * 1.35))
                if strokeAcc >= threshold && now - lastPurrAt >= 0.85 {
                    strokeAcc = 0
                    lastPurrAt = now
                    pettingVisualUntil = now + 1.25
                    prevGazeSector = nil
                    spawnParticle(.heart, count: mode == .sleep ? 2 : 3)
                    sqv += 1.45
                    if mode != .sleep {
                        setExpression(Bool.random() ? .love : .shy, duration: 2.2)
                    }
                    onSoundCue?("purr")
                    return true
                }
            }
        }
        lastHoverPt = pt
        return false
    }

    public func pointerDown(_ pt: CGPoint, now: Double) -> Bool {
        guard hitTest(pt) else { return false }
        pressing = true
        pressStartTime = now
        pressPoint = pt
        dragTarget = pt
        dragHistory.removeAll(keepingCapacity: true)
        dragHistory.append((now, pt.x, pt.y))
        // Only grab immediately if catching a falling/flying cat mid-air; never flash drag pose on normal clicks!
        if mode == .air {
            grab(at: pt, now: now)
        }
        return true
    }

    public func pointerDragged(_ pt: CGPoint, now: Double) {
        guard pressing else { return }
        updateHostCursor(pt, insideStage: true, now: now)
        dragTarget = pt

        if mode != .drag {
            if hypot(pt.x - pressPoint.x, pt.y - pressPoint.y) > 6.0 {
                grab(at: pt, now: now)
            }
            return
        }

        dragHistory.append((now, pt.x, pt.y))
        while dragHistory.count > 2 && now - dragHistory[0].t > 0.11 {
            dragHistory.removeFirst()
        }
        if let first = dragHistory.first {
            let span = max(0.016, now - first.t)
            let rawVx = (pt.x - first.x) / CGFloat(span)
            let rawVy = (pt.y - first.y) / CGFloat(span)
            dragVx = dragVx * 0.35 + rawVx * 0.65
            dragVy = dragVy * 0.35 + rawVy * 0.65
        }
    }

    public func triggerSingleClick(temperament: String) {
        handleSingleClick(temperament: temperament)
    }

    public func triggerDoubleClick() {
        if isSubagent {
            doPulse(.spin)
            setExpression(.excited, duration: 2.0)
        } else if mode != .drag && mode != .air {
            setMode(.dance)
            setExpression(.excited, duration: 2.4)
            spawnParticle(.note, count: 3)
        }
        onSoundCue?("happy")
    }

    /// Returns `.singleClick` if caller should debounce single-click before firing (so double-click never collides!).
    public func pointerUpResult(_ pt: CGPoint, clickCount: Int, now: Double, temperament: String) -> String {
        guard pressing else { return "none" }
        pressing = false

        if mode == .drag {
            releaseDrag()
            return "drag"
        }

        let heldDur = now - pressStartTime
        if clickCount >= 2 {
            triggerDoubleClick()
            return "double"
        }

        if heldDur < 0.42 {
            return "single"
        }
        return "none"
    }

    public func pointerUp(_ pt: CGPoint, clickCount: Int, now: Double, temperament: String) {
        if pointerUpResult(pt, clickCount: clickCount, now: now, temperament: temperament) == "single" {
            handleSingleClick(temperament: temperament)
        }
    }

    public func handleRightClick() {
        guard mode != .drag else { return }
        doPulse(.wave)
        setExpression(.happy, duration: 1.8)
    }

    private func grab(at pt: CGPoint, now: Double) {
        let sz = displaySize
        dragX = x
        dragY = y + sz.height * (1.0 - Self.scruffFromTopRatio)
        dragTarget = pt
        dragVx = 0
        dragVy = 0
        dragHistory = [(now, pt.x, pt.y)]
        setMode(.drag)
        setExpression(.flustered, duration: 1.4)
        sqv -= 1.4
        onSoundCue?("grab")
    }

    private func releaseDrag() {
        let sz = displaySize
        x = min(max(sz.width * 0.45, dragX), max(sz.width * 0.45, stageSize.width - sz.width * 0.45))
        y = max(floorY, dragY - sz.height * (1.0 - Self.scruffFromTopRatio))
        let speed = hypot(dragVx, dragVy)
        if speed > 220 {
            airKind = .throw_
            vx = min(max(dragVx * 0.72, -1350), 1350)
            vy = min(max(dragVy * 0.72, -500), 1100)
        } else {
            airKind = .drop
            vx = dragVx * 0.25
            vy = min(dragVy * 0.25, 180)
            // Ensure even a near-floor drop plays a crisp little settle hop into land (r4c4)
            if y <= floorY + 6 && vy < 120 {
                vy = 150
            }
        }
        if abs(vx) > 30 { facing = vx >= 0 ? 1 : -1 }
        setMode(.air)
        dragHistory.removeAll(keepingCapacity: true)
        dragVx = 0
        dragVy = 0
        sqv -= 1.0
    }

    private func handleSingleClick(temperament: String) {
        holdRoam(5.0)
        if mode == .sleep || mode == .sit {
            setMode(.air)
            airKind = .jump
            vy = 340
            vx = 0
            sqv -= 1.5
            setExpression(.flustered, duration: 1.4)
            onSoundCue?("pop")
            return
        }
        let cute: [PetExpression] = [.happy, .love, .wink, .blush]
        setExpression(cute.randomElement() ?? .happy, duration: 1.8)
        spawnParticle(Bool.random() ? .heart : .note, count: 1)
        onSoundCue?("pop")

        if temperament != "quiet" && mode == .idle && Bool.random() {
            startCrouchToHop(jumpV: 480, vx: CGFloat.random(in: -55...55))
        } else {
            sqv += 1.6
            doPulse(.nod)
        }
    }

    private func startCrouchToHop(jumpV: CGFloat, vx: CGFloat) {
        crouchNextJumpV = jumpV
        crouchNextJumpVx = vx
        setMode(.crouch)
        sqv += 1.8
    }

    // MARK: - 60fps Step Update & Adaptive Sleep Query

    public var needsContinuousTick: Bool {
        if pressing { return true }
        if mode == .drag || mode == .air || mode == .crouch || mode == .land || mode == .walk || mode == .run || mode == .dance || mode == .dizzy {
            return true
        }
        if pulse != .none { return true }
        if !particles.isEmpty { return true }
        if abs(sq) > 0.004 || abs(sqv) > 0.02 || abs(tilt) > 0.18 || abs(tiltV) > 0.5 { return true }
        return false
    }

    public func nextDiscreteWakeInterval(now: Double) -> TimeInterval {
        if mode == .sleep {
            return Self.remainingMsInCycle(Self.sleepDurationsMs, tSec: modeT) / 1000.0
        }
        if isActiveWorkStatus(externalStatus) && mode == .idle && pulse == .none {
            let beat = Self.selectWorkBeat(
                status: externalStatus,
                temperament: lastTemperament,
                workHint: workHint,
                t: statusElapsed,
                personaSeed: personaSeed
            )
            switch beat.kind {
            case "yarn":
                return min(0.14, Self.remainingMsInCycle(Self.yarnDurationsMs, tSec: beat.elapsed) / 1000.0)
            case "review":
                return Self.remainingMsInCycle(Self.reviewDurationsMs, tSec: beat.elapsed) / 1000.0
            case "rest":
                return Self.remainingMsInCycle(Self.sleepDurationsMs, tSec: beat.elapsed) / 1000.0
            case "greet":
                return Self.remainingMsInCycle(Self.waveDurationsMs, tSec: beat.elapsed) / 1000.0
            default:
                return 0.14
            }
        }
        if atlas.variant.layout == "single-image" && !atlas.animatedDelaysMs.isEmpty {
            return Double(atlas.animatedDelaysMs.first ?? 120) / 1000.0
        }
        if blinkStartAt >= 0 {
            return Self.remainingMsInCycle(Self.idleBlinkDurationsMs, tSec: elapsedT - blinkStartAt) / 1000.0
        }
        if cursorInsideStage && (now - cursorUpdatedAt) < 2.2 { return 0.16 }
        return max(0.18, min(1.8, blinkNextAt - elapsedT))
    }

    private var lastTemperament: String = "daily"

    public func step(dt rawDt: Double, now: Double, roamEnabled: Bool, temperament: String) {
        self.lastTemperament = temperament
        // Real wall-clock advancement for sprite/work-beat timelines (never freeze yarn/review at 50ms per wake!)
        let clockDt = min(max(rawDt, 0.001), 1.0)
        // Bounded physics step so springs/gravity stay rock-stable across sleep wakes
        let dt = min(max(rawDt, 0.001), 0.05)
        let dtf = CGFloat(dt)
        elapsedT += clockDt
        modeT += clockDt
        statusElapsed += clockDt

        if exprRemaining > 0 {
            exprRemaining -= clockDt
            if exprRemaining <= 0 { expr = .neutral }
        }

        if pulse != .none {
            pulseT += clockDt
            if pulseT >= pulseDuration {
                pulse = .none
                pulseT = 0
            }
        }

        // Update mode kinematics
        let sz = displaySize
        let minX = max(24, sz.width * 0.45)
        let maxX = max(minX + 10, stageSize.width - sz.width * 0.45)
        let maxY = max(floorY + 120, stageSize.height - sz.height * 0.65)

        var tiltTarget: CGFloat = 0
        var sqTarget: CGFloat = 0

        switch mode {
        case .drag:
            let alpha = 1.0 - exp(-28.0 * dtf)
            dragX += (dragTarget.x - dragX) * alpha
            dragY += (dragTarget.y - dragY) * alpha
            // Decay velocity gently when pointer holds still
            if let last = dragHistory.last, now - last.t > 0.06 {
                let decay = exp(-14.0 * dtf)
                dragVx *= decay
                dragVy *= decay
            }
            tiltTarget = min(max(dragVx * 0.035, -40.0), 40.0)
            sqTarget = -0.06

        case .air:
            vy -= Self.gravity * dtf
            vx *= exp(-0.4 * dtf)
            x += vx * dtf
            y += vy * dtf

            if x < minX {
                x = minX
                vx = abs(vx) * 0.55
                facing = 1
                sqv += 1.2
            } else if x > maxX {
                x = maxX
                vx = -abs(vx) * 0.55
                facing = -1
                sqv += 1.2
            }
            if y > maxY {
                y = maxY
                vy = -abs(vy) * 0.45
                sqv += 1.0
            }
            tiltTarget = min(max(vx * 0.025, -30.0), 30.0)
            sqTarget = -min(0.12, abs(vy) / 6000.0)

            if y <= floorY {
                let impact = abs(vy)
                y = floorY
                vx *= 0.25
                vy = 0
                land(impact: impact)
            }

        case .crouch:
            sqTarget = 0.28
            if modeT >= 0.16 {
                setMode(.air)
                airKind = .jump
                vy = crouchNextJumpV
                vx = crouchNextJumpVx
                if abs(vx) > 8 { facing = vx >= 0 ? 1 : -1 }
                sqv -= 2.4
            }

        case .land:
            sqTarget = 0.18
            if modeT >= 0.24 {
                vx = 0
                setMode(.idle)
            }

        case .dizzy:
            if Int(modeT * 10) % 4 == 0 && particles.filter({ $0.kind == .dizzyStar }).count < 3 {
                spawnParticle(.dizzyStar, count: 1)
            }
            tiltTarget = sin(CGFloat(modeT * 12.0)) * 5.0
            if modeT >= 2.4 {
                setMode(.idle)
                doPulse(.shake)
                setExpression(.neutral, duration: 0.4)
            }

        case .dance:
            sqTarget = sin(CGFloat(modeT * 14.0)) * 0.12
            tiltTarget = sin(CGFloat(modeT * 7.0)) * 6.0
            if modeT >= 2.0 {
                setMode(.idle)
            }

        case .walk, .run:
            let isRunning = (mode == .run)
            let maxSpd: CGFloat = isRunning ? 250.0 : 78.0
            let dist = walkTargetX - x
            if abs(dist) <= 6.0 {
                if isRunning && abs(vx) > 120 {
                    spawnParticle(.dust, count: 3)
                    sqv += 1.4
                }
                vx = 0
                setMode(.idle)
            } else {
                let dir: CGFloat = dist >= 0 ? 1.0 : -1.0
                facing = dir
                let desired = dir * min(maxSpd, max(36.0, abs(dist) * 3.0))
                vx += (desired - vx) * min(1.0, dtf * (isRunning ? 10.0 : 8.0))
                x = min(max(minX, x + vx * dtf), maxX)
                tiltTarget = dir * (isRunning ? 5.5 : 2.0)
                if isRunning {
                    nextRunDustAt -= dt
                    if nextRunDustAt <= 0 {
                        nextRunDustAt = 0.14
                        spawnParticle(.dust, count: 1)
                    }
                }
            }

        case .sleep:
            vx = 0
            nextSleepZAt -= dt
            if nextSleepZAt <= 0 {
                nextSleepZAt = Double.random(in: 1.05...1.65)
                spawnParticle(.z, count: 1)
            }

        case .sit, .wake, .look:
            vx = 0
            if mode == .wake && modeT >= 0.45 { setMode(.idle) }
            if mode == .look && modeT >= 2.2 { setMode(.idle) }
            if mode == .sit && modeT >= 10.0 { setMode(.idle) }

        case .idle:
            vx = 0
            if !isSubagent && roamEnabled && temperament != "quiet" && elapsedT >= roamHoldUntil && elapsedT >= nextDecisionAt {
                decideAutonomousAction(temperament: temperament, minX: minX, maxX: maxX)
            }
        }

        // Squash/stretch spring (k=280, c=14)
        let sqAcc = (sqTarget - sq) * 280.0 - sqv * 14.0
        sqv += sqAcc * dtf
        sq += sqv * dtf
        if abs(sq) < 0.001 && abs(sqv) < 0.005 && sqTarget == 0 { sq = 0; sqv = 0 }

        // Tilt spring (drag: k=90 c=5, air: k=70 c=8, ground: k=160 c=12)
        let tk: CGFloat = (mode == .drag) ? 90.0 : (mode == .air ? 70.0 : 160.0)
        let tc: CGFloat = (mode == .drag) ? 5.0 : (mode == .air ? 8.0 : 12.0)
        let tiltAcc = (tiltTarget - tilt) * tk - tiltV * tc
        tiltV += tiltAcc * dtf
        tilt += tiltV * dtf
        if abs(tilt) < 0.05 && abs(tiltV) < 0.1 && tiltTarget == 0 { tilt = 0; tiltV = 0 }

        // Pulse overlays
        if pulse == .nod {
            sq += sin(CGFloat(pulseT / max(0.01, pulseDuration)) * .pi * 2.0) * 0.06
        } else if pulse == .shake || pulse == .shiver {
            let amp: CGFloat = (pulse == .shiver) ? 3.5 : 7.0
            tilt += sin(CGFloat(pulseT * 36.0)) * amp * 0.12
        }

        updateParticles(dt: dt)
    }

    private func land(impact: CGFloat) {
        sqv += min(max(impact * 0.0024, 0.8), 4.5)
        spawnParticle(.dust, count: impact > 500 ? 7 : 3)
        onSoundCue?("land")

        if airKind == .throw_ && impact > 1000 {
            setMode(.dizzy)
            setExpression(.dizzy, duration: 2.5)
            spawnParticle(.dizzyStar, count: 3)
            return
        }
        setMode(.land)
    }

    private func decideAutonomousAction(temperament: String, minX: CGFloat, maxX: CGFloat) {
        let working = isActiveWorkStatus(externalStatus)
        if temperament == "daily" {
            if working && statusElapsed < 22.0 {
                nextDecisionAt = elapsedT + 6.0
                return
            }
            nextDecisionAt = elapsedT + (working ? Double.random(in: 26.0...44.0) : Double.random(in: 30.0...55.0))
            let roll = Double.random(in: 0...1)
            if roll < 0.72 {
                let delta = CGFloat.random(in: 55...115) * (Bool.random() ? 1 : -1)
                walkTargetX = min(max(minX + 16, x + delta), maxX - 16)
                if abs(walkTargetX - x) < 28 {
                    walkTargetX = (x > stageSize.width * 0.5) ? max(minX + 16, x - 85) : min(maxX - 16, x + 85)
                }
                setMode(.walk)
            } else if !working && roll < 0.88 {
                startCrouchToHop(jumpV: 440, vx: CGFloat.random(in: -35...35))
            }
            return
        }

        // lively temperament
        nextDecisionAt = elapsedT + Double.random(in: 7.0...14.0)
        let roll = Double.random(in: 0...1)
        if roll < 0.44 {
            let delta = CGFloat.random(in: 90...240) * (Bool.random() ? 1 : -1)
            walkTargetX = min(max(minX + 16, x + delta), maxX - 16)
            setMode(.walk)
        } else if !working && roll < 0.68 {
            let delta = CGFloat.random(in: 180...360) * (Bool.random() ? 1 : -1)
            walkTargetX = min(max(minX + 20, x + delta), maxX - 20)
            setMode(.run)
        } else if !working && roll < 0.84 {
            startCrouchToHop(jumpV: 490, vx: CGFloat.random(in: -70...70))
        } else if !working && roll < 0.93 {
            setMode(.sit)
        } else {
            doPulse(.wave)
        }
    }

    private func setMode(_ next: PetBodyMode) {
        if mode != next {
            mode = next
            modeT = 0
            if next != .idle && next != .sit && next != .look && next != .land {
                prevGazeSector = nil
                blinkStartAt = -1
            }
        }
    }

    // MARK: - Sprite Cell Selection & Render Pose

    public func currentPose(now: Double, temperament: String) -> SpriteRenderPose {
        let cell = selectCell(now: now, temperament: temperament)
        let sz = displaySize

        // Smooth head-top tracking using exact per-cell opaque top scan
        let topFrac = atlas.topYRatio(row: cell.row, col: cell.col)
        let spriteBottomY: CGFloat = (mode == .drag)
            ? (dragY - sz.height * (1.0 - Self.scruffFromTopRatio))
            : y
        let rawHeadTop = spriteBottomY + sz.height * (1.0 - topFrac)
        if !hasInitializedHeadY {
            smoothedHeadTopY = rawHeadTop
            hasInitializedHeadY = true
        } else {
            let alpha: CGFloat = 0.26
            smoothedHeadTopY += (rawHeadTop - smoothedHeadTopY) * alpha
            if abs(rawHeadTop - smoothedHeadTopY) < 0.25 { smoothedHeadTopY = rawHeadTop }
        }

        // Breathing when calm on ground
        let calm = (mode == .idle || mode == .sit || mode == .sleep) && pulse == .none
        let breath: CGFloat = calm ? sin(CGFloat(elapsedT * 2.4)) * 0.012 : 0.0

        var sx = 1.0 + sq * 0.24 - breath * 0.5
        let sy = 1.0 - sq * 0.22 + breath
        if pulse == .spin {
            sx *= cos(CGFloat(pulseT / max(0.01, pulseDuration)) * .pi * 2.0)
        }

        let anchor: CGPoint
        let pos: CGPoint
        if mode == .drag {
            anchor = CGPoint(x: 0.5, y: 1.0 - Self.scruffFromTopRatio)
            pos = CGPoint(x: dragX, y: dragY)
        } else {
            anchor = CGPoint(x: 0.5, y: 0.0)
            pos = CGPoint(x: x, y: y)
        }

        // Ground shadow scales smoothly with height above floor
        let heightAboveFloor = max(0, spriteBottomY - floorY)
        let shadowRatio = min(max(1.0 - heightAboveFloor / 400.0, 0.25), 1.0)
        let shadowCenterX = (mode == .drag) ? dragX : x
        let shadowRX = sz.width * 0.30 * shadowRatio
        let shadowRY = max(3.5, sz.height * 0.048 * shadowRatio)
        let shadowAlpha = 0.24 * shadowRatio

        let img = atlas.frame(row: cell.row, col: cell.col, mirrored: cell.mirrored)
        return SpriteRenderPose(
            image: img,
            row: cell.row,
            col: cell.col,
            mirrored: cell.mirrored,
            position: pos,
            anchorPoint: anchor,
            size: sz,
            scaleX: sx,
            scaleY: sy,
            rotationDeg: tilt,
            shadowCenter: CGPoint(x: shadowCenterX, y: floorY + 2.0),
            shadowRadiusX: shadowRX,
            shadowRadiusY: shadowRY,
            shadowAlpha: shadowAlpha,
            headTopY: smoothedHeadTopY
        )
    }

    private func selectCell(now: Double, temperament: String) -> (row: Int, col: Int, mirrored: Bool) {
        let layout = atlas.variant.layout
        if layout == "single-image" {
            if !atlas.animatedFrames.isEmpty {
                let idx = Int(elapsedT * 8.0) % atlas.animatedFrames.count
                return (0, idx, facing < 0)
            }
            return (0, 0, facing < 0)
        }
        if layout == "compact-4x3" {
            return selectCompact4x3Cell()
        }
        return selectCodex8x11Cell(now: now, temperament: temperament)
    }

    private func selectCodex8x11Cell(now: Double, temperament: String) -> (row: Int, col: Int, mirrored: Bool) {
        // 1. Dragging (ONLY after exceeding 6px drag threshold or mid-air catch!) -> HOLD / Left-sway (c6) / Right-sway (c7)
        if mode == .drag {
            if atlas.hasHoldCell {
                var col = 5
                if abs(dragVx) > 28 || abs(tilt) > 3.5 {
                    let wantLeftSway = dragVx > 28 || (abs(dragVx) <= 28 && tilt > 3.5)
                    if wantLeftSway {
                        col = atlas.hasHoldSwayLeft ? 6 : (atlas.hasHoldSwayRight ? 7 : 5)
                    } else {
                        col = atlas.hasHoldSwayRight ? 7 : (atlas.hasHoldSwayLeft ? 6 : 5)
                    }
                } else if abs(dragVy) > 45 && (atlas.hasHoldSwayLeft || atlas.hasHoldSwayRight) {
                    let tick = Int(floor(elapsedT / 0.22)) % 2
                    col = tick == 0 ? (atlas.hasHoldSwayLeft ? 6 : 7) : (atlas.hasHoldSwayRight ? 7 : 6)
                }
                return (4, col, false)
            }
            return (4, 2, false)
        }

        // 3. Jump / Air / Crouch / Land
        if mode == .crouch { return (4, 0, false) }
        if mode == .air {
            let col = vy > 130 ? 1 : (vy < -130 ? 3 : 2)
            return (4, col, false)
        }
        if mode == .land { return (4, 4, false) }

        // 4. Dizzy / Error
        if mode == .dizzy || externalStatus == "ERROR" || pulse == .shiver {
            let col = Self.pickTimedFrame(Self.failDurationsMs, tSec: mode == .dizzy ? modeT : elapsedT)
            return (5, col, false)
        }

        // 5. Walk / Run (asymmetric uses row 1 right, row 2 left!)
        if mode == .walk || mode == .run {
            let fps = (mode == .run) ? 10.5 : 8.33
            let col = Int(floor(elapsedT * fps)) % 8
            if facing < 0 {
                return atlas.asymmetric ? (2, col, false) : (1, col, true)
            }
            return (1, col, false)
        }

        // 6. Wave / Dance
        if mode == .dance || pulse == .wave {
            let col = Self.pickTimedFrame(Self.waveDurationsMs, tSec: pulse == .wave ? pulseT : modeT)
            return (3, col, false)
        }

        // 7. Sleep
        if mode == .sleep || externalStatus == "WAITING" {
            let col = Self.pickTimedFrame(Self.sleepDurationsMs, tSec: modeT)
            return (6, col, false)
        }

        // 8. Active Work Choreography (`selectWorkBeat`)
        if isActiveWorkStatus(externalStatus) && mode == .idle && pulse == .none {
            let beat = Self.selectWorkBeat(
                status: externalStatus,
                temperament: temperament,
                workHint: workHint,
                t: statusElapsed,
                personaSeed: personaSeed
            )
            switch beat.kind {
            case "yarn":
                return (7, Self.pickTimedFrame(Self.yarnDurationsMs, tSec: beat.elapsed), false)
            case "review":
                return (8, Self.pickTimedFrame(Self.reviewDurationsMs, tSec: beat.elapsed), false)
            case "rest":
                return (6, Self.pickTimedFrame(Self.sleepDurationsMs, tSec: beat.elapsed), false)
            case "greet":
                return (3, Self.pickTimedFrame(Self.waveDurationsMs, tSec: beat.elapsed), false)
            case "glance":
                if atlas.hasGazeRows {
                    let dir = beat.glanceDirIdx
                    return dir < 8 ? (9, dir, false) : (10, dir - 8, false)
                }
                return (0, 0, false)
            default:
                break // fall through to idle blink
            }
        }

        // 8.5 Joyful petting response (happy closed-eye blink / gentle paw wave while being stroked)
        if now < pettingVisualUntil && mode != .sleep {
            let petCol = Self.pickTimedFrame(Self.waveDurationsMs, tSec: now - lastPurrAt)
            return (3, petCol, false)
        }

        // 9. Smooth 16-Direction Mouse Gaze (calm pose ONLY, 19° hysteresis, 2.2s freshness, NEVER mutates mode!)
        // Suppress gaze while cursor is directly ON the cat body or right after petting so stroking works cleanly!
        let isCalmPose = (mode == .idle || mode == .sit || mode == .look) && pulse == .none
        let cursorOnBody = cursorInsideStage && hitTest(cursorPt)
        let recentlyPetted = (now - lastPurrAt) < 1.8
        if isCalmPose && atlas.hasGazeRows && cursorInsideStage && !cursorOnBody && !recentlyPetted && (now - cursorUpdatedAt) <= 2.2 {
            let sz = displaySize
            let headX = x
            let headY = y + sz.height * 0.68
            let dx = cursorPt.x - headX
            let dy = cursorPt.y - headY
            let dist = hypot(dx, dy)
            let maxDist: CGFloat = (temperament == "quiet") ? 200.0 : 360.0
            if dist >= 38.0 && dist <= maxDist {
                let rawDeg = atan2(Double(dx), Double(dy)) * 180.0 / .pi
                let deg = ((rawDeg.truncatingRemainder(dividingBy: 360.0)) + 360.0).truncatingRemainder(dividingBy: 360.0)
                var sector = Int((deg / 22.5).rounded()) % 16
                if let prev = prevGazeSector {
                    let prevCenter = Double(prev) * 22.5
                    var diff = abs(deg - prevCenter).truncatingRemainder(dividingBy: 360.0)
                    if diff > 180.0 { diff = 360.0 - diff }
                    if diff <= 19.0 {
                        sector = prev
                    }
                }
                prevGazeSector = sector
                blinkStartAt = -1
                return sector < 8 ? (9, sector, false) : (10, sector - 8, false)
            } else {
                prevGazeSector = nil
            }
        } else if !isCalmPose || cursorOnBody || recentlyPetted {
            prevGazeSector = nil
        }

        // 10. Calm Idle Blink Cycle (every 3.6–5.0s)
        if blinkStartAt >= 0 {
            let bElapsed = elapsedT - blinkStartAt
            let totalBlinkSec = Double(Self.idleBlinkDurationsMs.reduce(0, +)) / 1000.0
            if bElapsed >= totalBlinkSec {
                blinkStartAt = -1
                blinkNextAt = elapsedT + Double.random(in: 3.6...5.0)
                return (0, 0, false)
            }
            return (0, Self.pickTimedFrame(Self.idleBlinkDurationsMs, tSec: bElapsed), false)
        } else if elapsedT >= blinkNextAt {
            blinkStartAt = elapsedT
            return (0, 0, false)
        }
        return (0, 0, false)
    }

    private func selectCompact4x3Cell() -> (row: Int, col: Int, mirrored: Bool) {
        switch mode {
        case .walk, .run:
            return (1, Int(floor(elapsedT * 8.0)) % 4, facing < 0)
        case .drag:
            return (0, 3, dragVx < 0)
        case .air, .crouch, .land, .dance:
            return (0, 2, facing < 0)
        case .sleep:
            return (2, 2 + (Int(floor(elapsedT * 2.5)) % 2), false)
        case .dizzy:
            return (0, 3, false)
        default:
            if isActiveWorkStatus(externalStatus) {
                return (2, Int(floor(elapsedT * 4.5)) % 2, false)
            }
            return (0, blinkStartAt >= 0 ? 1 : 0, false)
        }
    }

    // MARK: - Particles

    public func spawnParticle(_ kind: PetParticleKind, count: Int) {
        let sz = displaySize
        for _ in 0..<count {
            if particles.count >= 24 { particles.removeFirst() }
            let p: PetParticle
            switch kind {
            case .heart:
                p = PetParticle(
                    kind: .heart,
                    x: x + CGFloat.random(in: -sz.width * 0.28...sz.width * 0.28),
                    y: y + sz.height * 0.78 + CGFloat.random(in: -6...8),
                    vx: CGFloat.random(in: -18...18),
                    vy: CGFloat.random(in: 34...58),
                    age: 0, life: Double.random(in: 0.95...1.35),
                    size: CGFloat.random(in: 12...16),
                    phase: Double.random(in: 0...6.28),
                    tint: NSColor(calibratedRed: 0.98, green: 0.44, blue: 0.62, alpha: 1)
                )
            case .dust:
                p = PetParticle(
                    kind: .dust,
                    x: x + CGFloat.random(in: -sz.width * 0.28...sz.width * 0.28),
                    y: floorY + CGFloat.random(in: 2...8),
                    vx: CGFloat.random(in: -75...75),
                    vy: CGFloat.random(in: 22...68),
                    age: 0, life: Double.random(in: 0.35...0.58),
                    size: CGFloat.random(in: 6...11),
                    phase: 0,
                    tint: NSColor(calibratedWhite: 0.85, alpha: 0.75)
                )
            case .z:
                p = PetParticle(
                    kind: .z,
                    x: x + sz.width * 0.22,
                    y: y + sz.height * 0.72,
                    vx: CGFloat.random(in: 10...20),
                    vy: CGFloat.random(in: 24...36),
                    age: 0, life: 1.55,
                    size: CGFloat.random(in: 11...15),
                    phase: Double.random(in: 0...6.28),
                    tint: NSColor(calibratedRed: 0.62, green: 0.70, blue: 0.98, alpha: 1)
                )
            case .note:
                p = PetParticle(
                    kind: .note,
                    x: x + CGFloat.random(in: -sz.width * 0.26...sz.width * 0.26),
                    y: y + sz.height * 0.80,
                    vx: CGFloat.random(in: -22...22),
                    vy: CGFloat.random(in: 38...62),
                    age: 0, life: 1.15,
                    size: 14,
                    phase: Double.random(in: 0...6.28),
                    tint: NSColor(calibratedRed: 0.38, green: 0.78, blue: 0.98, alpha: 1)
                )
            case .dizzyStar:
                p = PetParticle(
                    kind: .dizzyStar,
                    x: x,
                    y: y + sz.height * 0.90,
                    vx: 0, vy: 0,
                    age: 0, life: 1.2,
                    size: 13,
                    phase: Double.random(in: 0...6.28),
                    tint: NSColor(calibratedRed: 0.99, green: 0.82, blue: 0.22, alpha: 1)
                )
            case .spark:
                p = PetParticle(
                    kind: .spark,
                    x: x + CGFloat.random(in: -24...24),
                    y: y + sz.height * 0.7,
                    vx: CGFloat.random(in: -40...40),
                    vy: CGFloat.random(in: 30...70),
                    age: 0, life: 0.65,
                    size: 10,
                    phase: 0,
                    tint: NSColor(calibratedRed: 0.98, green: 0.85, blue: 0.32, alpha: 1)
                )
            }
            particles.append(p)
        }
    }

    private func updateParticles(dt: Double) {
        guard !particles.isEmpty else { return }
        let dtf = CGFloat(dt)
        let sz = displaySize
        for i in particles.indices.reversed() {
            particles[i].age += dt
            if particles[i].age >= particles[i].life {
                particles.remove(at: i)
                continue
            }
            if particles[i].kind == .dizzyStar {
                let ang = particles[i].phase + particles[i].age * 5.2
                particles[i].x = x + CGFloat(cos(ang)) * sz.width * 0.34
                particles[i].y = y + sz.height * 0.88 + CGFloat(sin(ang)) * 8.0
            } else {
                particles[i].x += particles[i].vx * dtf
                particles[i].y += particles[i].vy * dtf
                if particles[i].kind == .dust {
                    particles[i].vx *= exp(-4.5 * dtf)
                    particles[i].vy -= 140.0 * dtf
                } else {
                    particles[i].x += sin(CGFloat(particles[i].age * 4.5 + particles[i].phase)) * 12.0 * dtf
                }
            }
        }
    }

    // MARK: - Deterministic Work Beat Choreographer

    private static func selectWorkBeat(
        status: String,
        temperament: String,
        workHint: String,
        t: Double,
        personaSeed: UInt32
    ) -> (kind: String, elapsed: Double, glanceDirIdx: Int) {
        let seedHash = hash32(personaSeed &+ 1)
        let blockLen = 5.4 + (Double(hash32(seedHash ^ 0x9e3779b9)) / 4294967296.0) * 1.8
        let phaseOffset = (Double(hash32(seedHash ^ 0x7f4a7c15)) / 4294967296.0) * blockLen
        let shifted = max(0, t) + phaseOffset
        let blockIdx = Int(floor(shifted / blockLen))
        let localT = shifted - Double(blockIdx) * blockLen

        let weights = workBeatWeights(status: status, temperament: temperament, hint: workHint)
        let u0 = Double(hash32(seedHash ^ 0x45d9f3b)) / 4294967296.0
        func rawKind(_ b: Int) -> String {
            let u = (u0 + Double(b + 1) * 0.6180339887498949).truncatingRemainder(dividingBy: 1.0)
            return pickWeighted(weights: weights, u: u)
        }

        var kind = rawKind(blockIdx)
        if kind == "yarn" {
            var runBefore = 0
            var k = blockIdx - 1
            while k >= 0 && runBefore < 64 {
                if rawKind(k) == "yarn" { runBefore += 1; k -= 1 } else { break }
            }
            if runBefore % 2 == 1 {
                let uAlt = Double(hash32(seedHash ^ UInt32(truncatingIfNeeded: (blockIdx + 1) &* 0x27d4eb2d))) / 4294967296.0
                kind = pickCalmFallback(weights: weights, u: uAlt)
            }
        }

        var beatElapsed = localT
        if kind == "yarn" && localT >= maxYarnBeatSec {
            let uTail = Double(hash32(seedHash ^ UInt32(truncatingIfNeeded: (blockIdx + 1) &* 0x6c8e9cf5))) / 4294967296.0
            kind = pickCalmFallback(weights: weights, u: uTail)
            beatElapsed = localT - maxYarnBeatSec
        }

        let glanceSlot = beatElapsed < blockLen * 0.5 ? 0 : 1
        let idx0 = Int(hash32(seedHash ^ UInt32(truncatingIfNeeded: (blockIdx + 1) &* 0x165667b1))) % gentleGlanceDirs.count
        let gStep = Int(hash32(seedHash ^ UInt32(truncatingIfNeeded: (blockIdx + 1) &* 0x517cc1b7)))
        let idx1 = (idx0 + (gStep % 3 == 0 ? 0 : 1 + (gStep % 2))) % gentleGlanceDirs.count
        return (kind, beatElapsed, gentleGlanceDirs[glanceSlot == 0 ? idx0 : idx1])
    }

    private static func workBeatWeights(status: String, temperament: String, hint: String) -> [(String, Int)] {
        if temperament == "quiet" {
            if status == "READING" || (status == "WORKING" && hint == "read") {
                return [("review", 64), ("idle", 26), ("glance", 10)]
            }
            if status == "WORKING" && hint == "wait" {
                return [("rest", 40), ("idle", 42), ("review", 12), ("glance", 6)]
            }
            if status == "RUNNING_CMD" || (status == "WORKING" && hint == "cmd") {
                return [("review", 42), ("idle", 34), ("rest", 16), ("glance", 8)]
            }
            if status == "CODING" || (status == "WORKING" && hint == "code") {
                return [("review", 52), ("idle", 36), ("glance", 12)]
            }
            return [("idle", 44), ("review", 42), ("glance", 14)]
        }
        if temperament == "lively" {
            switch status {
            case "THINKING": return [("idle", 24), ("review", 24), ("glance", 14), ("greet", 6), ("yarn", 32)]
            case "READING": return [("review", 46), ("idle", 22), ("glance", 18), ("greet", 4), ("yarn", 10)]
            case "CODING": return [("review", 14), ("idle", 10), ("glance", 10), ("greet", 6), ("yarn", 60)]
            case "RUNNING_CMD": return [("review", 22), ("idle", 18), ("rest", 14), ("glance", 12), ("greet", 6), ("yarn", 28)]
            default:
                if hint == "read" { return [("review", 46), ("idle", 22), ("glance", 18), ("greet", 4), ("yarn", 10)] }
                if hint == "wait" { return [("rest", 36), ("idle", 34), ("review", 12), ("glance", 10), ("greet", 8)] }
                if hint == "cmd" { return [("review", 22), ("rest", 18), ("idle", 16), ("glance", 10), ("greet", 6), ("yarn", 28)] }
                if hint == "code" { return [("review", 16), ("idle", 12), ("glance", 10), ("greet", 6), ("yarn", 56)] }
                return [("review", 22), ("idle", 20), ("glance", 14), ("greet", 8), ("yarn", 36)]
            }
        }
        // daily
        switch status {
        case "THINKING": return [("idle", 36), ("review", 32), ("glance", 14), ("yarn", 18)]
        case "READING": return [("review", 58), ("idle", 26), ("glance", 16)]
        case "CODING": return [("review", 20), ("idle", 15), ("glance", 8), ("greet", 3), ("yarn", 54)]
        case "RUNNING_CMD": return [("review", 28), ("idle", 22), ("rest", 18), ("glance", 10), ("yarn", 22)]
        default:
            if hint == "read" { return [("review", 56), ("idle", 28), ("glance", 16)] }
            if hint == "wait" { return [("rest", 42), ("idle", 40), ("review", 12), ("glance", 6)] }
            if hint == "cmd" { return [("review", 30), ("rest", 24), ("idle", 22), ("glance", 8), ("yarn", 16)] }
            if hint == "code" { return [("review", 30), ("idle", 24), ("glance", 12), ("greet", 4), ("yarn", 30)] }
            return [("review", 30), ("idle", 28), ("glance", 12), ("rest", 6), ("yarn", 24)]
        }
    }

    private static func pickWeighted(weights: [(String, Int)], u: Double) -> String {
        let total = weights.reduce(0) { $0 + max(0, $1.1) }
        guard total > 0 else { return "idle" }
        var r = min(max(u, 0), 0.999999) * Double(total)
        for (k, w) in weights where w > 0 {
            r -= Double(w)
            if r < 0 { return k }
        }
        return "idle"
    }

    private static func pickCalmFallback(weights: [(String, Int)], u: Double) -> String {
        let wRev = weights.first(where: { $0.0 == "review" })?.1 ?? 0
        let wIdle = weights.first(where: { $0.0 == "idle" })?.1 ?? 0
        let sum = wRev + wIdle
        guard sum > 0 else { return "idle" }
        return u * Double(sum) < Double(wRev) ? "review" : "idle"
    }

    private static func pickTimedFrame(_ durationsMs: [Int], tSec: Double) -> Int {
        let total = durationsMs.reduce(0, +)
        guard total > 0 else { return 0 }
        let ms = ((tSec * 1000.0).truncatingRemainder(dividingBy: Double(total)) + Double(total)).truncatingRemainder(dividingBy: Double(total))
        var acc = 0.0
        for (i, d) in durationsMs.enumerated() {
            acc += Double(d)
            if ms < acc { return i }
        }
        return durationsMs.count - 1
    }

    private static func remainingMsInCycle(_ durationsMs: [Int], tSec: Double) -> Double {
        let total = durationsMs.reduce(0, +)
        guard total > 0 else { return 140.0 }
        let ms = ((tSec * 1000.0).truncatingRemainder(dividingBy: Double(total)) + Double(total)).truncatingRemainder(dividingBy: Double(total))
        var acc = 0.0
        for d in durationsMs {
            acc += Double(d)
            if ms < acc {
                return max(24.0, acc - ms)
            }
        }
        return 140.0
    }

    private func isActiveWorkStatus(_ s: String) -> Bool {
        s == "THINKING" || s == "READING" || s == "CODING" || s == "RUNNING_CMD" || s == "WORKING"
    }

    private static func normalizeStatus(_ raw: String) -> String {
        let u = raw.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        if u.isEmpty || u == "IDLE" || u == "READY" { return "IDLE" }
        if u.contains("ERROR") || u.contains("FAIL") { return "ERROR" }
        if u.contains("WAIT_USER") || u == "WAITING_USER" { return "WAITING_USER" }
        if u.contains("WAIT") || u.contains("SLEEP") || u.contains("NAP") { return "WAITING" }
        if u.contains("READ") || u.contains("SEARCH") || u.contains("REVIEW") { return "READING" }
        if u.contains("CMD") || u.contains("SHELL") || u.contains("BASH") { return "RUNNING_CMD" }
        if u.contains("CODE") || u.contains("EDIT") || u.contains("WRITE") { return "CODING" }
        if u.contains("THINK") || u.contains("PLAN") { return "THINKING" }
        if u.contains("WORK") || u.contains("RUN") || u.contains("BUSY") { return "WORKING" }
        return u
    }

    private static func fnv1a(_ str: String) -> UInt32 {
        var h: UInt32 = 2166136261
        for b in str.utf8 {
            h ^= UInt32(b)
            h = h &* 16777619
        }
        return h == 0 ? 1 : h
    }

    private static func hash32(_ n: UInt32) -> UInt32 {
        var x = (n &* 0x9e3779b1) ^ 0x85ebca6b
        x ^= x >> 16
        x = x &* 0x7feb352d
        x ^= x >> 15
        x = x &* 0x846ca68b
        x ^= x >> 16
        return x
    }
}
