import Foundation
import CoreGraphics
import CoreImage
import ImageIO
import UniformTypeIdentifiers
import Vision

public struct CutoutResult {
    public let cgImage: CGImage
    public let pngData: Data
    public let width: Int
    public let height: Int
    public let usedVision: Bool
}

public enum VisionCutout {
    private static let ciContext = CIContext(options: [.useSoftwareRenderer: false])

    public static func decodeBase64Image(_ raw: String) -> Data? {
        if let comma = raw.firstIndex(of: ","), raw[..<comma].contains("base64") {
            return Data(base64Encoded: String(raw[raw.index(after: comma)...]), options: .ignoreUnknownCharacters)
        }
        return Data(base64Encoded: raw, options: .ignoreUnknownCharacters)
    }

    public static func loadCGImage(from data: Data) -> CGImage? {
        guard let src = CGImageSourceCreateWithData(data as CFData, nil),
              let raw = CGImageSourceCreateImageAtIndex(src, 0, nil) else { return nil }
        let props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any]
        let rawOri = (props?[kCGImagePropertyOrientation] as? UInt32) ?? 1
        if rawOri == 1 { return raw }
        let ci = CIImage(cgImage: raw).oriented(forExifOrientation: Int32(rawOri))
        return ciContext.createCGImage(ci, from: ci.extent) ?? raw
    }

    public static func encodePNG(_ image: CGImage) -> Data? {
        let out = NSMutableData()
        guard let dest = CGImageDestinationCreateWithData(out, UTType.png.identifier as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dest, image, nil)
        return CGImageDestinationFinalize(dest) ? (out as Data) : nil
    }

    public static func cutout(imageData: Data, tightCrop: Bool = false, tolerance: Double = 34.0) throws -> CutoutResult {
        guard let inputCG = loadCGImage(from: imageData) else {
            throw NSError(domain: "VisionCutout", code: 400, userInfo: [NSLocalizedDescriptionKey: "无法解码输入图片数据"])
        }
        var resultImage: CGImage?
        var usedVision = false
        if hasExistingTransparency(inputCG) {
            resultImage = inputCG
        } else if let visionMasked = tryVisionForegroundMask(inputCG) {
            resultImage = visionMasked; usedVision = true
        }
        var finalCG = resultImage ?? fallbackBorderColorKeyCutout(inputCG, tolerance: tolerance) ?? inputCG
        if tightCrop, let cropped = cropTransparentBounds(finalCG, padding: 4) { finalCG = cropped }
        guard let png = encodePNG(finalCG) else {
            throw NSError(domain: "VisionCutout", code: 500, userInfo: [NSLocalizedDescriptionKey: "编码透明 PNG 失败"])
        }
        return CutoutResult(cgImage: finalCG, pngData: png, width: finalCG.width, height: finalCG.height, usedVision: usedVision)
    }

    private static func tryVisionForegroundMask(_ cgImage: CGImage) -> CGImage? {
        let req = VNGenerateForegroundInstanceMaskRequest()
        let handler = VNImageRequestHandler(cgImage: cgImage, options: [:])
        guard (try? handler.perform([req])) != nil,
              let obs = req.results?.first, !obs.allInstances.isEmpty,
              let maskBuf = try? obs.generateScaledMaskForImage(forInstances: obs.allInstances, from: handler),
              let blend = CIFilter(name: "CIBlendWithMask") else { return nil }
        let inputCI = CIImage(cgImage: cgImage)
        blend.setValue(inputCI, forKey: kCIInputImageKey)
        blend.setValue(CIImage(color: .clear).cropped(to: inputCI.extent), forKey: kCIInputBackgroundImageKey)
        blend.setValue(CIImage(cvPixelBuffer: maskBuf), forKey: kCIInputMaskImageKey)
        guard let outCI = blend.outputImage else { return nil }
        return ciContext.createCGImage(outCI, from: inputCI.extent)
    }

    private static func hasExistingTransparency(_ img: CGImage) -> Bool {
        guard let rgba = renderRGBA(img) else { return false }
        let total = img.width * img.height
        var count = 0
        for i in stride(from: 0, to: total, by: max(1, total / 2048)) where rgba[i * 4 + 3] < 20 { count += 1 }
        return count > 8
    }

    public static func fallbackBorderColorKeyCutout(_ img: CGImage, tolerance: Double = 34.0) -> CGImage? {
        let w = img.width, h = img.height
        guard w > 2, h > 2, var buf = renderRGBA(img) else { return nil }
        var rSum = 0.0, gSum = 0.0, bSum = 0.0, cnt = 0.0
        for (cx, cy) in [(0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1), (w / 2, 0), (0, h / 2)] {
            let idx = (cy * w + cx) * 4
            if buf[idx + 3] > 200 { rSum += Double(buf[idx]); gSum += Double(buf[idx + 1]); bSum += Double(buf[idx + 2]); cnt += 1 }
        }
        guard cnt > 0 else { return nil }
        let bgR = rSum / cnt, bgG = gSum / cnt, bgB = bSum / cnt
        let hardSq = tolerance * tolerance * 3.0, softSq = (tolerance + 18.0) * (tolerance + 18.0) * 3.0
        var visited = [UInt8](repeating: 0, count: w * h)
        var queue: [Int] = []
        func push(_ x: Int, _ y: Int) {
            let p = y * w + x
            if visited[p] != 0 { return }
            let idx = p * 4
            let dr = Double(buf[idx]) - bgR, dg = Double(buf[idx + 1]) - bgG, db = Double(buf[idx + 2]) - bgB
            if dr * dr + dg * dg + db * db <= softSq { visited[p] = 1; queue.append(p) }
        }
        for x in 0..<w { push(x, 0); push(x, h - 1) }
        for y in 0..<h { push(0, y); push(w - 1, y) }
        var head = 0
        while head < queue.count {
            let p = queue[head]; head += 1
            let idx = p * 4
            let dr = Double(buf[idx]) - bgR, dg = Double(buf[idx + 1]) - bgG, db = Double(buf[idx + 2]) - bgB
            let dSq = dr * dr + dg * dg + db * db
            if dSq <= hardSq {
                buf[idx] = 0; buf[idx + 1] = 0; buf[idx + 2] = 0; buf[idx + 3] = 0
            } else {
                let factor = max(0.0, min(1.0, (dSq - hardSq) / max(1.0, softSq - hardSq)))
                buf[idx] = UInt8(Double(buf[idx]) * factor)
                buf[idx + 1] = UInt8(Double(buf[idx + 1]) * factor)
                buf[idx + 2] = UInt8(Double(buf[idx + 2]) * factor)
                buf[idx + 3] = UInt8(Double(buf[idx + 3]) * factor)
            }
            let x = p % w, y = p / w
            if x > 0 { push(x - 1, y) }; if x + 1 < w { push(x + 1, y) }
            if y > 0 { push(x, y - 1) }; if y + 1 < h { push(x, y + 1) }
        }
        return makeCGImageFromRGBA(buf, width: w, height: h)
    }

    public static func cropTransparentBounds(_ img: CGImage, padding: Int = 4) -> CGImage? {
        let w = img.width, h = img.height
        guard let buf = renderRGBA(img) else { return nil }
        var minX = w, minY = h, maxX = -1, maxY = -1
        for y in 0..<h {
            for x in 0..<w where buf[(y * w + x) * 4 + 3] > 12 {
                if x < minX { minX = x }; if x > maxX { maxX = x }
                if y < minY { minY = y }; if y > maxY { maxY = y }
            }
        }
        guard maxX >= minX, maxY >= minY else { return nil }
        let x0 = max(0, minX - padding), y0 = max(0, minY - padding)
        let x1 = min(w - 1, maxX + padding), y1 = min(h - 1, maxY + padding)
        return img.cropping(to: CGRect(x: x0, y: y0, width: x1 - x0 + 1, height: y1 - y0 + 1))
    }

    private static func renderRGBA(_ img: CGImage) -> [UInt8]? {
        let w = img.width, h = img.height
        var buf = [UInt8](repeating: 0, count: w * h * 4)
        guard let ctx = CGContext(data: &buf, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        return buf
    }

    private static func makeCGImageFromRGBA(_ buf: [UInt8], width: Int, height: Int) -> CGImage? {
        var mutable = buf
        guard let ctx = CGContext(data: &mutable, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                                  space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        return ctx.makeImage()
    }
}
