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
                        // Detach from ImageIO lazy backing into an owned bitmap so per-cell crops stay lightweight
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

        let canvasPx = Int(pointSize * 2.0)
        let innerMax = CGFloat(canvasPx) - 8.0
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
            return NSImage(cgImage: base, size: NSSize(width: pointSize, height: pointSize))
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

// MARK: - Locomotion States, Micro-Gestures, Particles & Render Pose

public enum CatLocomotionState: Equatable {
    case resting
    case strolling
    case sprinting
    case perched
    case napping
    case coiling
    case airborne
    case touchdown
    case held
    case dazed
    case celebrating
    case awakening
    case peeking
}

public enum FlightOrigin: Equatable {
    case drop
    case leap
    case toss
}

public enum MicroGesture: Equatable {
    case none
    case pawWave
    case nod
    case headShake
    case tremble
    case twirl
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
    public var rotationDeg: CGFloat
    public var shadowCenter: CGPoint
    public var shadowRadiusX: CGFloat
    public var shadowRadiusY: CGFloat
    public var shadowAlpha: CGFloat
    public var headTopY: CGFloat
}

// MARK: - ActivityRhythmPlanner (64-Bit SplitMix Deterministic Work Activity Scheduler)

public struct ActivityRhythmPlanner {
    public enum WorkActivityKind: Equatable {
        case calm
        case focus
        case play
        case rest
        case glance
        case greet
    }

    public struct PlannedActivity {
        public let kind: WorkActivityKind
        public let localElapsed: Double
        public let glanceSector: Int
    }

    public static let maxPlayBurstSec: Double = 3.2
    private static let calmLookSectors = [1, 2, 3, 4, 12, 13, 14, 15]

    public static func plan(
        status: String,
        temperament: String,
        workHint: String,
        elapsed: Double,
        actorSeed: UInt64
    ) -> PlannedActivity {
        let jitter = unitSample(seed: actorSeed, stream: 1)
        let segmentDuration = 6.0 + jitter * 1.6
        let initialPhase = unitSample(seed: actorSeed, stream: 2) * segmentDuration
        let timeline = max(0.0, elapsed) + initialPhase
        let segmentIndex = Int(floor(timeline / segmentDuration))
        let segmentOffset = timeline - Double(segmentIndex) * segmentDuration

        let table = weightTable(status: status, temperament: temperament, hint: workHint)

        func rawPick(_ seg: Int) -> WorkActivityKind {
            let u = unitSample(seed: actorSeed ^ 0xc6a4a7935bd1e995, stream: UInt64(max(0, seg)) &+ 17)
            return chooseWeighted(table: table, u: u)
        }

        var activity = rawPick(segmentIndex)

        // Prevent consecutive high-intensity play rounds across adjacent segments
        if activity == .play {
            var priorStreak = 0
            var cursor = segmentIndex - 1
            while cursor >= 0 && priorStreak < 32 {
                if rawPick(cursor) == .play {
                    priorStreak += 1
                    cursor -= 1
                } else {
                    break
                }
            }
            if priorStreak % 2 == 1 {
                let uDemote = unitSample(seed: actorSeed ^ 0x5851f42d4c957f2d, stream: UInt64(max(0, segmentIndex)) &+ 101)
                activity = settleFromPlay(table: table, u: uDemote)
            }
        }

        // Cap any single play burst to 3.2s, settling smoothly into focus/calm afterward
        var localElapsed = segmentOffset
        if activity == .play && segmentOffset >= maxPlayBurstSec {
            let uSettle = unitSample(seed: actorSeed ^ 0x2545f4914f6cdd1d, stream: UInt64(max(0, segmentIndex)) &+ 257)
            activity = settleFromPlay(table: table, u: uSettle)
            localElapsed = segmentOffset - maxPlayBurstSec
        }

        let halfIdx: UInt64 = (localElapsed < segmentDuration * 0.5) ? 0 : 1
        let rawSector = splitMix64(
            seed: actorSeed ^ 0x9e6c63d0676a9a99,
            stream: (UInt64(max(0, segmentIndex)) &* 2) &+ halfIdx &+ 513
        )
        let sector = calmLookSectors[Int(rawSector % UInt64(calmLookSectors.count))]
        return PlannedActivity(kind: activity, localElapsed: localElapsed, glanceSector: sector)
    }

    private static func weightTable(
        status: String,
        temperament: String,
        hint: String
    ) -> [(WorkActivityKind, Int)] {
        if temperament == "quiet" {
            if status == "READING" || (status == "WORKING" && hint == "read") {
                return [(.focus, 62), (.calm, 27), (.glance, 11)]
            }
            if status == "WORKING" && hint == "wait" {
                return [(.rest, 42), (.calm, 40), (.focus, 12), (.glance, 6)]
            }
            if status == "RUNNING_CMD" || (status == "WORKING" && hint == "cmd") {
                return [(.focus, 44), (.calm, 32), (.rest, 15), (.glance, 9)]
            }
            if status == "CODING" || (status == "WORKING" && hint == "code") {
                return [(.focus, 54), (.calm, 34), (.glance, 12)]
            }
            return [(.calm, 45), (.focus, 41), (.glance, 14)]
        }

        if temperament == "lively" {
            switch status {
            case "THINKING":
                return [(.play, 30), (.focus, 25), (.calm, 23), (.glance, 15), (.greet, 7)]
            case "READING":
                return [(.focus, 48), (.calm, 21), (.glance, 17), (.play, 10), (.greet, 4)]
            case "CODING":
                return [(.play, 56), (.focus, 16), (.calm, 11), (.glance, 11), (.greet, 6)]
            case "RUNNING_CMD":
                return [(.play, 26), (.focus, 24), (.calm, 18), (.rest, 14), (.glance, 12), (.greet, 6)]
            default:
                switch hint {
                case "read":
                    return [(.focus, 48), (.calm, 21), (.glance, 17), (.play, 10), (.greet, 4)]
                case "wait":
                    return [(.rest, 38), (.calm, 33), (.focus, 12), (.glance, 10), (.greet, 7)]
                case "cmd":
                    return [(.play, 26), (.focus, 23), (.rest, 18), (.calm, 17), (.glance, 10), (.greet, 6)]
                case "code":
                    return [(.play, 52), (.focus, 18), (.calm, 13), (.glance, 11), (.greet, 6)]
                default:
                    return [(.play, 34), (.focus, 23), (.calm, 21), (.glance, 14), (.greet, 8)]
                }
            }
        }

        // Default "daily" temperament
        switch status {
        case "THINKING":
            return [(.calm, 35), (.focus, 33), (.play, 18), (.glance, 14)]
        case "READING":
            return [(.focus, 60), (.calm, 25), (.glance, 15)]
        case "CODING":
            return [(.play, 50), (.focus, 22), (.calm, 16), (.glance, 9), (.greet, 3)]
        case "RUNNING_CMD":
            return [(.focus, 30), (.calm, 22), (.play, 20), (.rest, 18), (.glance, 10)]
        default:
            switch hint {
            case "read":
                return [(.focus, 58), (.calm, 27), (.glance, 15)]
            case "wait":
                return [(.rest, 44), (.calm, 38), (.focus, 12), (.glance, 6)]
            case "cmd":
                return [(.focus, 32), (.rest, 24), (.calm, 21), (.play, 15), (.glance, 8)]
            case "code":
                return [(.focus, 31), (.play, 29), (.calm, 24), (.glance, 12), (.greet, 4)]
            default:
                return [(.focus, 31), (.calm, 27), (.play, 23), (.glance, 13), (.rest, 6)]
            }
        }
    }

    private static func chooseWeighted(table: [(WorkActivityKind, Int)], u: Double) -> WorkActivityKind {
        let total = table.reduce(0) { $0 + max(0, $1.1) }
        guard total > 0 else { return .calm }
        var ticket = min(max(u, 0.0), 0.999999) * Double(total)
        for (kind, weight) in table where weight > 0 {
            ticket -= Double(weight)
            if ticket < 0 { return kind }
        }
        return .calm
    }

    private static func settleFromPlay(table: [(WorkActivityKind, Int)], u: Double) -> WorkActivityKind {
        let focusW = table.first(where: { $0.0 == .focus })?.1 ?? 0
        let calmW = table.first(where: { $0.0 == .calm })?.1 ?? 0
        let sum = focusW + calmW
        guard sum > 0 else { return .calm }
        return (u * Double(sum) < Double(focusW)) ? .focus : .calm
    }

    /// 64-bit SplitMix bijection using Stafford Mix13 multipliers and an odd full-period Weyl step.
    private static func splitMix64(seed: UInt64, stream: UInt64) -> UInt64 {
        var z = seed &+ (stream &* 0xd1b54a32d192ed03)
        z = (z ^ (z >> 30)) &* 0xbf58476d1ce4e5b9
        z = (z ^ (z >> 27)) &* 0x94d049bb133111eb
        return z ^ (z >> 31)
    }

    private static func unitSample(seed: UInt64, stream: UInt64) -> Double {
        Double(splitMix64(seed: seed, stream: stream) >> 11) * (1.0 / 9007199254740992.0)
    }
}

// MARK: - CatMotionActor (60fps Springs, Hold Sway, Gravity Leap/Toss/Touchdown, 17.5° Gaze Hysteresis)

public final class CatMotionActor {
    private static let gravityAccel: CGFloat = 2080.0
    private static let holdAnchorTopRatio: CGFloat = 0.15
    private static let gazeHysteresisDeg: Double = 17.5

    private static let squashStiffness: CGFloat = 245.0
    private static let squashDamping: CGFloat = 13.2
    private static let heldLeanStiffness: CGFloat = 84.0
    private static let heldLeanDamping: CGFloat = 5.4
    private static let airborneLeanStiffness: CGFloat = 66.0
    private static let airborneLeanDamping: CGFloat = 7.8
    private static let groundedLeanStiffness: CGFloat = 148.0
    private static let groundedLeanDamping: CGFloat = 11.6

    private static let dazeImpactThreshold: CGFloat = 920.0
    private static let strollSpeed: CGFloat = 72.0
    private static let sprintSpeed: CGFloat = 228.0

    private static let blinkFrameMs = [300, 95, 105, 125, 130, 310]
    private static let pawWaveFrameMs = [135, 130, 145, 260]
    private static let dazedFrameMs = [200, 160, 160, 165, 165, 165, 165, 340]
    private static let napFrameMs = [280, 240, 230, 230, 240, 440]
    private static let playFrameMs = [180, 155, 155, 170, 160, 230]
    private static let focusFrameMs = [420, 200, 205, 225, 205, 490]

    public let actorId: String
    public let isSubagent: Bool
    public var atlas: SpriteAtlas
    public var actorSeed: UInt64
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

    // Hold / drag kinematics
    public private(set) var pressing: Bool = false
    private var pressStartTime: Double = 0
    private var pressPoint: CGPoint = .zero
    private var holdX: CGFloat = 0
    private var holdY: CGFloat = 0
    private var holdTarget: CGPoint = .zero
    private var holdVx: CGFloat = 0
    private var holdVy: CGFloat = 0
    private var holdSamples: [(t: Double, x: CGFloat, y: CGFloat)] = []

    // Locomotion state, external AI status, expression & micro-gesture overlays
    public private(set) var state: CatLocomotionState = .resting
    public private(set) var stateElapsed: Double = 0
    public private(set) var flightOrigin: FlightOrigin = .drop
    public private(set) var expr: PetExpression = .neutral
    private var exprRemaining: Double = 0

    public private(set) var gesture: MicroGesture = .none
    private var gestureElapsed: Double = 0
    private var gestureDuration: Double = 0

    public var externalStatus: String = "IDLE"
    public var workHint: String = ""
    public var isThinking: Bool = false
    private var statusElapsed: Double = 0

    // Springs & smooth head tracking
    public private(set) var squash: CGFloat = 0
    public var squashVel: CGFloat = 0
    public private(set) var leanDeg: CGFloat = 0
    public var leanVel: CGFloat = 0
    private var smoothedHeadTopY: CGFloat = 0
    private var hasInitializedHeadY: Bool = false

    // 16-direction gaze tracking (never mutates locomotion state)
    private var cursorPt: CGPoint = .zero
    private var cursorUpdatedAt: Double = -999
    private var cursorInsideStage: Bool = false
    private var prevGazeSector: Int?
    private var blinkNextAt: Double = 4.2
    private var blinkStartAt: Double = -1

    // Petting / stroking accumulator
    private var lastHoverPt: CGPoint?
    private var lastHoverOnCatAt: Double = -99
    private var petStrokePx: CGFloat = 0
    private var lastPurrAt: Double = -99
    private var pettingVisualUntil: Double = -99

    // Autonomous roaming & hopping
    private var destinationX: CGFloat = 0
    private var nextDecisionAt: Double = 18.0
    private var roamCooldownUntil: Double = 0
    private var coilLaunchVy: CGFloat = 465.0
    private var coilLaunchVx: CGFloat = 0.0
    private var nextSleepZAt: Double = 0.8
    private var nextSprintDustAt: Double = 0.12
    private var lastTemperament: String = "daily"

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
        self.actorSeed = Self.fnv1a64(actorId)
        self.x = startX
        self.facing = -1.0
        self.blinkNextAt = 3.6 + Double.random(in: 0.0...1.4)
        self.nextDecisionAt = Double.random(in: 18.0...34.0)

        if skyDrop {
            self.y = max(floorY + 260, stageSize.height - 60)
            self.vy = -120
            self.state = .airborne
            self.flightOrigin = .drop
            self.stateElapsed = 0
        } else {
            self.y = floorY
            self.state = .resting
            self.stateElapsed = 0
        }
    }

    public var displaySize: CGSize {
        let h = max(44.0, 132.0 * scale)
        let w = h * atlas.aspectRatio
        return CGSize(width: w, height: h)
    }

    public func hitRect() -> CGRect {
        let sz = displaySize
        if state == .held {
            let bottomY = holdY - sz.height * (1.0 - Self.holdAnchorTopRatio)
            return CGRect(x: holdX - sz.width * 0.52, y: bottomY - 6, width: sz.width * 1.04, height: sz.height + 14)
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
        vx = 0
        vy = 0
        facing = -1
        pressing = false
        state = .resting
        stateElapsed = 0
        squashVel += 1.6
        setExpression(.happy, duration: 1.5)
        triggerGesture(.pawWave)
    }

    // MARK: - External AI Status & Motion Commands

    public func setExternalStatus(_ raw: String, workHint hint: String? = nil) {
        let norm = Self.normalizeStatus(raw)
        if let hint, !hint.isEmpty { self.workHint = hint.lowercased() }
        if norm != externalStatus {
            externalStatus = norm
            statusElapsed = 0
        }
        if norm == "WAITING" || norm == "SLEEP" {
            if state != .held && state != .airborne {
                transition(to: .napping)
            }
        } else if state == .napping && isActiveWorkStatus(norm) {
            transition(to: .resting)
            squashVel += 1.1
        }
        if norm == "ERROR" && state != .held {
            triggerGesture(.tremble)
            setExpression(.flustered, duration: 2.8)
        }
    }

    public func setExpression(_ next: PetExpression, duration: Double = 2.4) {
        expr = next
        exprRemaining = max(0.3, duration)
    }

    public func deferRoam(_ seconds: Double) {
        roamCooldownUntil = max(roamCooldownUntil, elapsedT + seconds)
    }

    public func performMotionCommand(_ word: String) {
        switch word.lowercased() {
        case "wave", "greet":
            triggerGesture(.pawWave)
        case "nod":
            triggerGesture(.nod)
        case "shake":
            triggerGesture(.headShake)
        case "shiver", "tremble", "error":
            triggerGesture(.tremble)
        case "spin", "twirl":
            triggerGesture(.twirl)
        case "dance", "celebrate":
            if state != .held && state != .airborne {
                transition(to: .celebrating)
                setExpression(.excited, duration: 2.4)
                spawnParticle(.note, count: 3)
            }
        case "hop", "jump":
            if state != .held && state != .airborne {
                beginCoilLeap(jumpVy: 465, horizontalVx: 0)
            }
        case "sleep", "nap":
            if state != .held && state != .airborne {
                transition(to: .napping)
            }
        case "stand", "wake":
            if state == .napping || state == .perched {
                transition(to: .airborne)
                flightOrigin = .leap
                vy = 310
                squashVel -= 1.2
            }
        default:
            break
        }
    }

    public func triggerGesture(_ kind: MicroGesture) {
        gesture = kind
        gestureElapsed = 0
        switch kind {
        case .pawWave: gestureDuration = 0.82
        case .nod: gestureDuration = 0.54
        case .headShake: gestureDuration = 0.64
        case .tremble: gestureDuration = 0.88
        case .twirl: gestureDuration = 0.64
        case .none: gestureDuration = 0
        }
    }

    // MARK: - Pointer Interactions (Hold Sway, Toss/Leap, Click Hop, Double-Click Celebrate, Petting, Gaze)

    public func updateHostCursor(_ pt: CGPoint, insideStage: Bool, now: Double) {
        cursorPt = pt
        cursorInsideStage = insideStage
        cursorUpdatedAt = now
    }

    public func handleHoverMove(_ pt: CGPoint, now: Double) -> Bool {
        updateHostCursor(pt, insideStage: true, now: now)
        guard !pressing && state != .held && state != .airborne && state != .dazed else {
            lastHoverPt = nil
            return false
        }
        guard hitTest(pt) else {
            lastHoverPt = nil
            if now - lastHoverOnCatAt > 0.45 {
                petStrokePx = max(0, petStrokePx - 32)
            }
            return false
        }
        lastHoverOnCatAt = now
        if let prev = lastHoverPt {
            let d = hypot(pt.x - prev.x, pt.y - prev.y)
            if d > 1.0 && d < 120 {
                petStrokePx += d
                let threshold = max(85.0, min(155.0, displaySize.width * 1.35))
                if petStrokePx >= threshold && now - lastPurrAt >= 0.85 {
                    petStrokePx = 0
                    lastPurrAt = now
                    pettingVisualUntil = now + 1.25
                    prevGazeSector = nil
                    spawnParticle(.heart, count: state == .napping ? 2 : 3)
                    squashVel += 1.45
                    if state != .napping {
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
        holdTarget = pt
        holdSamples.removeAll(keepingCapacity: true)
        holdSamples.append((now, pt.x, pt.y))
        // Catch immediately only when airborne; normal clicks wait for the 6px drag threshold
        if state == .airborne {
            engageHold(at: pt, now: now)
        }
        return true
    }

    public func pointerDragged(_ pt: CGPoint, now: Double) {
        guard pressing else { return }
        updateHostCursor(pt, insideStage: true, now: now)
        holdTarget = pt

        if state != .held {
            if hypot(pt.x - pressPoint.x, pt.y - pressPoint.y) > 6.0 {
                engageHold(at: pt, now: now)
            }
            return
        }

        holdSamples.append((now, pt.x, pt.y))
        while holdSamples.count > 2 && now - holdSamples[0].t > 0.11 {
            holdSamples.removeFirst()
        }
        if let first = holdSamples.first {
            let span = max(0.016, now - first.t)
            let rawVx = (pt.x - first.x) / CGFloat(span)
            let rawVy = (pt.y - first.y) / CGFloat(span)
            holdVx = holdVx * 0.35 + rawVx * 0.65
            holdVy = holdVy * 0.35 + rawVy * 0.65
        }
    }

    public func triggerSingleClick(temperament: String) {
        handleSingleClick(temperament: temperament)
    }

    public func triggerDoubleClick() {
        if isSubagent {
            triggerGesture(.twirl)
            setExpression(.excited, duration: 2.0)
        } else if state != .held && state != .airborne {
            transition(to: .celebrating)
            setExpression(.excited, duration: 2.4)
            spawnParticle(.note, count: 3)
        }
        onSoundCue?("happy")
    }

    public func pointerUpResult(_ pt: CGPoint, clickCount: Int, now: Double, temperament: String) -> String {
        guard pressing else { return "none" }
        pressing = false

        if state == .held {
            releaseHold()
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
        guard state != .held else { return }
        triggerGesture(.pawWave)
        setExpression(.happy, duration: 1.8)
    }

    /// Seamlessly translates an actively dragged actor's coordinates, velocity samples, and particles
    /// into the target screen's work-area coordinate system without velocity spikes or visual jumps.
    public func translateForScreenMigration(
        delta: CGPoint,
        newStageSize: CGSize,
        newHoldTarget: CGPoint,
        now: Double
    ) {
        stageSize = newStageSize
        pressPoint = CGPoint(x: pressPoint.x + delta.x, y: pressPoint.y + delta.y)
        holdX += delta.x
        holdY += delta.y
        holdTarget = newHoldTarget
        x += delta.x
        y = max(floorY, y + delta.y)
        destinationX += delta.x
        if hasInitializedHeadY {
            smoothedHeadTopY += delta.y
        }
        cursorPt = newHoldTarget
        cursorInsideStage = true
        cursorUpdatedAt = now
        for i in holdSamples.indices {
            holdSamples[i].x += delta.x
            holdSamples[i].y += delta.y
        }
        for i in particles.indices {
            particles[i].x += delta.x
            particles[i].y += delta.y
        }
    }

    /// Smoothly relocates a non-dragged companion actor into a new screen's work-area bounds.
    public func relocateCompanionToStage(oldStageSize: CGSize, newStageSize: CGSize) {
        let prevX = x
        let prevY = y
        stageSize = newStageSize
        let sz = displaySize
        let minX = max(24, sz.width * 0.45)
        let maxX = max(minX + 10, newStageSize.width - sz.width * 0.45)
        let ratioX: CGFloat = oldStageSize.width > 1 ? (prevX / oldStageSize.width) : 0.78
        let mappedX = min(max(minX, ratioX * newStageSize.width), maxX)
        x = mappedX
        if state == .held {
            pressing = false
            transition(to: .resting)
        }
        if state == .airborne {
            let maxY = max(floorY + 120, newStageSize.height - sz.height * 0.65)
            y = min(max(floorY, y), maxY)
        } else {
            y = floorY
            squashVel += 0.85
        }
        if state == .strolling || state == .sprinting {
            let destRatio: CGFloat = oldStageSize.width > 1 ? (destinationX / oldStageSize.width) : ratioX
            destinationX = min(max(minX + 16, destRatio * newStageSize.width), maxX - 16)
        }
        let shiftX = x - prevX
        let shiftY = y - prevY
        for i in particles.indices {
            particles[i].x += shiftX
            particles[i].y += shiftY
        }
        hasInitializedHeadY = false
        cursorInsideStage = false
    }

    private func engageHold(at pt: CGPoint, now: Double) {
        let sz = displaySize
        holdX = x
        holdY = y + sz.height * (1.0 - Self.holdAnchorTopRatio)
        holdTarget = pt
        holdVx = 0
        holdVy = 0
        holdSamples = [(now, pt.x, pt.y)]
        transition(to: .held)
        setExpression(.flustered, duration: 1.4)
        squashVel -= 1.4
        onSoundCue?("grab")
    }

    private func releaseHold() {
        let sz = displaySize
        x = min(max(sz.width * 0.45, holdX), max(sz.width * 0.45, stageSize.width - sz.width * 0.45))
        y = max(floorY, holdY - sz.height * (1.0 - Self.holdAnchorTopRatio))
        let speed = hypot(holdVx, holdVy)
        if speed > 215 {
            flightOrigin = .toss
            vx = min(max(holdVx * 0.72, -1320), 1320)
            vy = min(max(holdVy * 0.72, -480), 1060)
        } else {
            flightOrigin = .drop
            vx = holdVx * 0.25
            vy = min(holdVy * 0.25, 175)
            if y <= floorY + 6 && vy < 115 {
                vy = 145
            }
        }
        if abs(vx) > 30 { facing = vx >= 0 ? 1 : -1 }
        transition(to: .airborne)
        holdSamples.removeAll(keepingCapacity: true)
        holdVx = 0
        holdVy = 0
        squashVel -= 1.0
    }

    private func handleSingleClick(temperament: String) {
        deferRoam(5.0)
        if state == .napping || state == .perched {
            transition(to: .airborne)
            flightOrigin = .leap
            vy = 325
            vx = 0
            squashVel -= 1.5
            setExpression(.flustered, duration: 1.4)
            onSoundCue?("pop")
            return
        }
        let cute: [PetExpression] = [.happy, .love, .wink, .blush]
        setExpression(cute.randomElement() ?? .happy, duration: 1.8)
        spawnParticle(Bool.random() ? .heart : .note, count: 1)
        onSoundCue?("pop")

        if temperament != "quiet" && state == .resting && Bool.random() {
            beginCoilLeap(jumpVy: 465, horizontalVx: CGFloat.random(in: -52...52))
        } else {
            squashVel += 1.6
            triggerGesture(.nod)
        }
    }

    private func beginCoilLeap(jumpVy: CGFloat, horizontalVx: CGFloat) {
        coilLaunchVy = jumpVy
        coilLaunchVx = horizontalVx
        transition(to: .coiling)
        squashVel += 1.8
    }

    // MARK: - 60fps Step Update & Adaptive Wake Scheduling

    public var needsContinuousTick: Bool {
        if pressing { return true }
        switch state {
        case .held, .airborne, .coiling, .touchdown, .strolling, .sprinting, .celebrating, .dazed:
            return true
        case .resting, .perched, .napping, .awakening, .peeking:
            break
        }
        if gesture != .none { return true }
        if !particles.isEmpty { return true }
        if abs(squash) > 0.004 || abs(squashVel) > 0.02 || abs(leanDeg) > 0.18 || abs(leanVel) > 0.5 { return true }
        return false
    }

    public func nextDiscreteWakeInterval(now: Double) -> TimeInterval {
        if state == .napping {
            return Self.remainingMsInCycle(Self.napFrameMs, tSec: stateElapsed) / 1000.0
        }
        if isActiveWorkStatus(externalStatus) && state == .resting && gesture == .none {
            let planned = ActivityRhythmPlanner.plan(
                status: externalStatus,
                temperament: lastTemperament,
                workHint: workHint,
                elapsed: statusElapsed,
                actorSeed: actorSeed
            )
            switch planned.kind {
            case .play:
                let frameLeft = Self.remainingMsInCycle(Self.playFrameMs, tSec: planned.localElapsed) / 1000.0
                let burstLeft = max(0.03, ActivityRhythmPlanner.maxPlayBurstSec - planned.localElapsed)
                return min(0.14, min(frameLeft, burstLeft))
            case .focus:
                return Self.remainingMsInCycle(Self.focusFrameMs, tSec: planned.localElapsed) / 1000.0
            case .rest:
                return Self.remainingMsInCycle(Self.napFrameMs, tSec: planned.localElapsed) / 1000.0
            case .greet:
                return Self.remainingMsInCycle(Self.pawWaveFrameMs, tSec: planned.localElapsed) / 1000.0
            case .calm, .glance:
                return 0.14
            }
        }
        if atlas.variant.layout == "single-image" && !atlas.animatedDelaysMs.isEmpty {
            return Double(atlas.animatedDelaysMs.first ?? 120) / 1000.0
        }
        if blinkStartAt >= 0 {
            return Self.remainingMsInCycle(Self.blinkFrameMs, tSec: elapsedT - blinkStartAt) / 1000.0
        }
        if cursorInsideStage && (now - cursorUpdatedAt) < 2.2 { return 0.16 }
        return max(0.18, min(1.8, blinkNextAt - elapsedT))
    }

    public func step(dt rawDt: Double, now: Double, roamEnabled: Bool, temperament: String) {
        self.lastTemperament = temperament
        let clockDt = min(max(rawDt, 0.001), 1.0)
        let dt = min(max(rawDt, 0.001), 0.05)
        let dtf = CGFloat(dt)
        elapsedT += clockDt
        stateElapsed += clockDt
        statusElapsed += clockDt

        if exprRemaining > 0 {
            exprRemaining -= clockDt
            if exprRemaining <= 0 { expr = .neutral }
        }

        if gesture != .none {
            gestureElapsed += clockDt
            if gestureElapsed >= gestureDuration {
                gesture = .none
                gestureElapsed = 0
            }
        }

        let sz = displaySize
        let minX = max(24, sz.width * 0.45)
        let maxX = max(minX + 10, stageSize.width - sz.width * 0.45)
        let maxY = max(floorY + 120, stageSize.height - sz.height * 0.65)

        var leanTarget: CGFloat = 0
        var squashTarget: CGFloat = 0

        switch state {
        case .held:
            let alpha = 1.0 - exp(-27.0 * dtf)
            holdX += (holdTarget.x - holdX) * alpha
            holdY += (holdTarget.y - holdY) * alpha
            if let last = holdSamples.last, now - last.t > 0.06 {
                let decay = exp(-13.5 * dtf)
                holdVx *= decay
                holdVy *= decay
            }
            leanTarget = min(max(holdVx * 0.035, -39.0), 39.0)
            squashTarget = -0.06

        case .airborne:
            vy -= Self.gravityAccel * dtf
            vx *= exp(-0.38 * dtf)
            x += vx * dtf
            y += vy * dtf

            if x < minX {
                x = minX
                vx = abs(vx) * 0.55
                facing = 1
                squashVel += 1.2
            } else if x > maxX {
                x = maxX
                vx = -abs(vx) * 0.55
                facing = -1
                squashVel += 1.2
            }
            if y > maxY {
                y = maxY
                vy = -abs(vy) * 0.45
                squashVel += 1.0
            }
            leanTarget = min(max(vx * 0.025, -29.0), 29.0)
            squashTarget = -min(0.12, abs(vy) / 5800.0)

            if y <= floorY {
                let impact = abs(vy)
                y = floorY
                vx *= 0.24
                vy = 0
                resolveTouchdown(impact: impact)
            }

        case .coiling:
            squashTarget = 0.27
            if stateElapsed >= 0.16 {
                transition(to: .airborne)
                flightOrigin = .leap
                vy = coilLaunchVy
                vx = coilLaunchVx
                if abs(vx) > 8 { facing = vx >= 0 ? 1 : -1 }
                squashVel -= 2.3
            }

        case .touchdown:
            squashTarget = 0.17
            if stateElapsed >= 0.24 {
                vx = 0
                transition(to: .resting)
            }

        case .dazed:
            if Int(stateElapsed * 10) % 4 == 0 && particles.filter({ $0.kind == .dizzyStar }).count < 3 {
                spawnParticle(.dizzyStar, count: 1)
            }
            leanTarget = sin(CGFloat(stateElapsed * 11.6)) * 5.0
            if stateElapsed >= 2.4 {
                transition(to: .resting)
                triggerGesture(.headShake)
                setExpression(.neutral, duration: 0.4)
            }

        case .celebrating:
            squashTarget = sin(CGFloat(stateElapsed * 13.6)) * 0.12
            leanTarget = sin(CGFloat(stateElapsed * 6.8)) * 6.0
            if stateElapsed >= 2.0 {
                transition(to: .resting)
            }

        case .strolling, .sprinting:
            let sprinting = (state == .sprinting)
            let maxSpd: CGFloat = sprinting ? Self.sprintSpeed : Self.strollSpeed
            let dist = destinationX - x
            if abs(dist) <= 6.0 {
                if sprinting && abs(vx) > 110 {
                    spawnParticle(.dust, count: 3)
                    squashVel += 1.35
                }
                vx = 0
                transition(to: .resting)
            } else {
                let dir: CGFloat = dist >= 0 ? 1.0 : -1.0
                facing = dir
                let desired = dir * min(maxSpd, max(34.0, abs(dist) * 3.0))
                vx += (desired - vx) * min(1.0, dtf * (sprinting ? 9.6 : 7.8))
                x = min(max(minX, x + vx * dtf), maxX)
                leanTarget = dir * (sprinting ? 5.2 : 1.9)
                if sprinting {
                    nextSprintDustAt -= dt
                    if nextSprintDustAt <= 0 {
                        nextSprintDustAt = 0.14
                        spawnParticle(.dust, count: 1)
                    }
                }
            }

        case .napping:
            vx = 0
            nextSleepZAt -= dt
            if nextSleepZAt <= 0 {
                nextSleepZAt = Double.random(in: 1.05...1.65)
                spawnParticle(.z, count: 1)
            }

        case .perched, .awakening, .peeking:
            vx = 0
            if state == .awakening && stateElapsed >= 0.45 { transition(to: .resting) }
            if state == .peeking && stateElapsed >= 2.2 { transition(to: .resting) }
            if state == .perched && stateElapsed >= 10.0 { transition(to: .resting) }

        case .resting:
            vx = 0
            if !isSubagent && roamEnabled && temperament != "quiet" && elapsedT >= roamCooldownUntil && elapsedT >= nextDecisionAt {
                decideAutonomousAction(temperament: temperament, minX: minX, maxX: maxX)
            }
        }

        // Squash / stretch spring (stiffness = 245.0, damping = 13.2)
        let sqAcc = (squashTarget - squash) * Self.squashStiffness - squashVel * Self.squashDamping
        squashVel += sqAcc * dtf
        squash += squashVel * dtf
        if abs(squash) < 0.001 && abs(squashVel) < 0.005 && squashTarget == 0 {
            squash = 0
            squashVel = 0
        }

        // Lean spring (held: 84/5.4, airborne: 66/7.8, grounded: 148/11.6)
        let leanK: CGFloat
        let leanC: CGFloat
        switch state {
        case .held:
            leanK = Self.heldLeanStiffness
            leanC = Self.heldLeanDamping
        case .airborne:
            leanK = Self.airborneLeanStiffness
            leanC = Self.airborneLeanDamping
        default:
            leanK = Self.groundedLeanStiffness
            leanC = Self.groundedLeanDamping
        }
        let leanAcc = (leanTarget - leanDeg) * leanK - leanVel * leanC
        leanVel += leanAcc * dtf
        leanDeg += leanVel * dtf
        if abs(leanDeg) < 0.05 && abs(leanVel) < 0.1 && leanTarget == 0 {
            leanDeg = 0
            leanVel = 0
        }

        // Micro-gesture overlays
        if gesture == .nod {
            squash += sin(CGFloat(gestureElapsed / max(0.01, gestureDuration)) * .pi * 2.0) * 0.06
        } else if gesture == .headShake || gesture == .tremble {
            let amp: CGFloat = (gesture == .tremble) ? 3.5 : 7.0
            leanDeg += sin(CGFloat(gestureElapsed * 35.0)) * amp * 0.12
        }

        updateParticles(dt: dt)
    }

    private func resolveTouchdown(impact: CGFloat) {
        squashVel += min(max(impact * 0.0023, 0.8), 4.4)
        spawnParticle(.dust, count: impact > 480 ? 7 : 3)
        onSoundCue?("land")

        if flightOrigin == .toss && impact > Self.dazeImpactThreshold {
            transition(to: .dazed)
            setExpression(.dizzy, duration: 2.5)
            spawnParticle(.dizzyStar, count: 3)
            return
        }
        transition(to: .touchdown)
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
                destinationX = min(max(minX + 16, x + delta), maxX - 16)
                if abs(destinationX - x) < 28 {
                    destinationX = (x > stageSize.width * 0.5) ? max(minX + 16, x - 85) : min(maxX - 16, x + 85)
                }
                transition(to: .strolling)
            } else if !working && roll < 0.88 {
                beginCoilLeap(jumpVy: 425, horizontalVx: CGFloat.random(in: -34...34))
            }
            return
        }

        // Lively temperament
        nextDecisionAt = elapsedT + Double.random(in: 7.0...14.0)
        let roll = Double.random(in: 0...1)
        if roll < 0.44 {
            let delta = CGFloat.random(in: 90...240) * (Bool.random() ? 1 : -1)
            destinationX = min(max(minX + 16, x + delta), maxX - 16)
            transition(to: .strolling)
        } else if !working && roll < 0.68 {
            let delta = CGFloat.random(in: 180...350) * (Bool.random() ? 1 : -1)
            destinationX = min(max(minX + 20, x + delta), maxX - 20)
            transition(to: .sprinting)
        } else if !working && roll < 0.84 {
            beginCoilLeap(jumpVy: 475, horizontalVx: CGFloat.random(in: -68...68))
        } else if !working && roll < 0.93 {
            transition(to: .perched)
        } else {
            triggerGesture(.pawWave)
        }
    }

    private func transition(to next: CatLocomotionState) {
        if state != next {
            state = next
            stateElapsed = 0
            if next != .resting && next != .perched && next != .peeking && next != .touchdown {
                prevGazeSector = nil
                blinkStartAt = -1
            }
        }
    }

    // MARK: - Sprite Cell Selection & Render Pose

    public func currentPose(now: Double, temperament: String) -> SpriteRenderPose {
        let cell = selectCell(now: now, temperament: temperament)
        let sz = displaySize

        let topFrac = atlas.topYRatio(row: cell.row, col: cell.col)
        let spriteBottomY: CGFloat = (state == .held)
            ? (holdY - sz.height * (1.0 - Self.holdAnchorTopRatio))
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

        let calmOnGround = (state == .resting || state == .perched || state == .napping) && gesture == .none
        let breath: CGFloat = calmOnGround ? sin(CGFloat(elapsedT * 2.4)) * 0.012 : 0.0

        var sx = 1.0 + squash * 0.24 - breath * 0.5
        let sy = 1.0 - squash * 0.22 + breath
        if gesture == .twirl {
            sx *= cos(CGFloat(gestureElapsed / max(0.01, gestureDuration)) * .pi * 2.0)
        }

        let anchor: CGPoint
        let pos: CGPoint
        if state == .held {
            anchor = CGPoint(x: 0.5, y: 1.0 - Self.holdAnchorTopRatio)
            pos = CGPoint(x: holdX, y: holdY)
        } else {
            anchor = CGPoint(x: 0.5, y: 0.0)
            pos = CGPoint(x: x, y: y)
        }

        let heightAboveFloor = max(0, spriteBottomY - floorY)
        let shadowRatio = min(max(1.0 - heightAboveFloor / 400.0, 0.25), 1.0)
        let shadowCenterX = (state == .held) ? holdX : x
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
            rotationDeg: leanDeg,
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
        // 1. Held state (entered after 6px drag threshold or mid-air catch) -> row 4 col 5/6/7 with empty-frame fallback
        if state == .held {
            if atlas.hasHoldCell {
                var col = 5
                if abs(holdVx) > 28 || abs(leanDeg) > 3.5 {
                    let wantLeftSway = holdVx > 28 || (abs(holdVx) <= 28 && leanDeg > 3.5)
                    if wantLeftSway {
                        col = atlas.hasHoldSwayLeft ? 6 : (atlas.hasHoldSwayRight ? 7 : 5)
                    } else {
                        col = atlas.hasHoldSwayRight ? 7 : (atlas.hasHoldSwayLeft ? 6 : 5)
                    }
                } else if abs(holdVy) > 45 && (atlas.hasHoldSwayLeft || atlas.hasHoldSwayRight) {
                    let tick = Int(floor(elapsedT / 0.22)) % 2
                    col = tick == 0 ? (atlas.hasHoldSwayLeft ? 6 : 7) : (atlas.hasHoldSwayRight ? 7 : 6)
                }
                return (4, col, false)
            }
            return (4, 2, false)
        }

        // 2. Leap / Airborne / Coiling / Touchdown
        if state == .coiling { return (4, 0, false) }
        if state == .airborne {
            let col = vy > 130 ? 1 : (vy < -130 ? 3 : 2)
            return (4, col, false)
        }
        if state == .touchdown { return (4, 4, false) }

        // 3. Dazed / Error
        if state == .dazed || externalStatus == "ERROR" || gesture == .tremble {
            let col = Self.pickTimedFrame(Self.dazedFrameMs, tSec: state == .dazed ? stateElapsed : elapsedT)
            return (5, col, false)
        }

        // 4. Strolling / Sprinting (asymmetric uses row 1 right, row 2 left)
        if state == .strolling || state == .sprinting {
            let fps = (state == .sprinting) ? 10.4 : 8.2
            let col = Int(floor(elapsedT * fps)) % 8
            if facing < 0 {
                return atlas.asymmetric ? (2, col, false) : (1, col, true)
            }
            return (1, col, false)
        }

        // 5. PawWave / Celebrating
        if state == .celebrating || gesture == .pawWave {
            let col = Self.pickTimedFrame(Self.pawWaveFrameMs, tSec: gesture == .pawWave ? gestureElapsed : stateElapsed)
            return (3, col, false)
        }

        // 6. Napping
        if state == .napping || externalStatus == "WAITING" {
            let col = Self.pickTimedFrame(Self.napFrameMs, tSec: stateElapsed)
            return (6, col, false)
        }

        // 7. Active Work Activity Rhythm (`ActivityRhythmPlanner`)
        if isActiveWorkStatus(externalStatus) && state == .resting && gesture == .none {
            let planned = ActivityRhythmPlanner.plan(
                status: externalStatus,
                temperament: temperament,
                workHint: workHint,
                elapsed: statusElapsed,
                actorSeed: actorSeed
            )
            switch planned.kind {
            case .play:
                return (7, Self.pickTimedFrame(Self.playFrameMs, tSec: planned.localElapsed), false)
            case .focus:
                return (8, Self.pickTimedFrame(Self.focusFrameMs, tSec: planned.localElapsed), false)
            case .rest:
                return (6, Self.pickTimedFrame(Self.napFrameMs, tSec: planned.localElapsed), false)
            case .greet:
                return (3, Self.pickTimedFrame(Self.pawWaveFrameMs, tSec: planned.localElapsed), false)
            case .glance:
                if atlas.hasGazeRows {
                    let dir = planned.glanceSector
                    return dir < 8 ? (9, dir, false) : (10, dir - 8, false)
                }
                return (0, 0, false)
            case .calm:
                break // fall through to calm gaze / blink
            }
        }

        // 8. Joyful petting response
        if now < pettingVisualUntil && state != .napping {
            let petCol = Self.pickTimedFrame(Self.pawWaveFrameMs, tSec: now - lastPurrAt)
            return (3, petCol, false)
        }

        // 9. Smooth 16-Direction Mouse Gaze (17.5° hysteresis, 2.2s freshness, never mutates state)
        let isCalmPose = (state == .resting || state == .perched || state == .peeking) && gesture == .none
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
                    if diff <= Self.gazeHysteresisDeg {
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

        // 10. Calm Blink Cycle
        if blinkStartAt >= 0 {
            let bElapsed = elapsedT - blinkStartAt
            let totalBlinkSec = Double(Self.blinkFrameMs.reduce(0, +)) / 1000.0
            if bElapsed >= totalBlinkSec {
                blinkStartAt = -1
                blinkNextAt = elapsedT + Double.random(in: 3.6...5.0)
                return (0, 0, false)
            }
            return (0, Self.pickTimedFrame(Self.blinkFrameMs, tSec: bElapsed), false)
        } else if elapsedT >= blinkNextAt {
            blinkStartAt = elapsedT
            return (0, 0, false)
        }
        return (0, 0, false)
    }

    private func selectCompact4x3Cell() -> (row: Int, col: Int, mirrored: Bool) {
        switch state {
        case .strolling, .sprinting:
            return (1, Int(floor(elapsedT * 8.0)) % 4, facing < 0)
        case .held:
            return (0, 3, holdVx < 0)
        case .airborne, .coiling, .touchdown, .celebrating:
            return (0, 2, facing < 0)
        case .napping:
            return (2, 2 + (Int(floor(elapsedT * 2.5)) % 2), false)
        case .dazed:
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

    // MARK: - Timing & Status Helpers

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

    private static func fnv1a64(_ str: String) -> UInt64 {
        var h: UInt64 = 14695981039346656037
        for b in str.utf8 {
            h ^= UInt64(b)
            h = h &* 1099511628211
        }
        return h == 0 ? 1 : h
    }
}
