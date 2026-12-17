#!/usr/bin/env swift
// Deterministic, zero-dependency exporter for Dringg Phone app icons across
// macOS, Windows, Linux, iOS (light + dark), and Android (adaptive layers).
//
// Reads the committed 1024x1024 full-bleed masters:
//   assets/icons/app-icon-master.png
//   assets/icons/app-icon-master-dark.png
//
// Run on macOS from the repository root:
//   swift scripts/generate-app-icons.swift

import AppKit
import CoreGraphics
import Foundation
import ImageIO
import QuartzCore
import UniformTypeIdentifiers

// MARK: - Paths

let scriptURL = URL(fileURLWithPath: CommandLine.arguments[0]).standardizedFileURL
let repoRoot = scriptURL.deletingLastPathComponent().deletingLastPathComponent()

func repoPath(_ rel: String) -> String {
    repoRoot.appendingPathComponent(rel).path
}

// MARK: - Color & Context Helpers

let sRGB = CGColorSpace(name: CGColorSpace.sRGB)!

func rgba(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat, _ a: CGFloat = 1.0) -> CGColor {
    CGColor(colorSpace: sRGB, components: [r, g, b, a])!
}

func hex(_ h: UInt32, _ a: CGFloat = 1.0) -> CGColor {
    rgba(
        CGFloat((h >> 16) & 0xFF) / 255.0,
        CGFloat((h >> 8) & 0xFF) / 255.0,
        CGFloat(h & 0xFF) / 255.0,
        a
    )
}

func makeContext(width: Int, height: Int) -> CGContext {
    let ctx = CGContext(
        data: nil, width: width, height: height,
        bitsPerComponent: 8, bytesPerRow: width * 4,
        space: sRGB, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    )!
    ctx.interpolationQuality = .high
    ctx.setAllowsAntialiasing(true)
    ctx.setShouldAntialias(true)
    return ctx
}

func loadMaster1024(from path: String) -> CGImage {
    guard let src = NSImage(contentsOfFile: path) else {
        fatalError("Failed to read master icon at \(path)")
    }
    var rect = CGRect(x: 0, y: 0, width: 1024, height: 1024)
    guard let cg = src.cgImage(forProposedRect: &rect, context: nil, hints: nil) else {
        fatalError("Failed to decode CGImage from \(path)")
    }
    let ctx = makeContext(width: 1024, height: 1024)
    ctx.draw(cg, in: CGRect(x: 0, y: 0, width: 1024, height: 1024))
    return ctx.makeImage()!
}

func pngDataRGBA(_ image: CGImage) -> Data {
    NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])!
}

/// Strictly opaque 24-bit sRGB PNG (no alpha channel, required by App Store / iOS).
func pngDataRGB24(_ image: CGImage) -> Data {
    let w = image.width, h = image.height
    let ctx = CGContext(
        data: nil, width: w, height: h,
        bitsPerComponent: 8, bytesPerRow: w * 4,
        space: sRGB, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue
    )!
    ctx.interpolationQuality = .high
    ctx.draw(image, in: CGRect(x: 0, y: 0, width: w, height: h))
    let src = ctx.data!.assumingMemoryBound(to: UInt8.self)

    var rgb = Data(count: w * h * 3)
    rgb.withUnsafeMutableBytes { raw in
        let dst = raw.bindMemory(to: UInt8.self).baseAddress!
        for i in 0..<(w * h) {
            dst[i * 3]     = src[i * 4]
            dst[i * 3 + 1] = src[i * 4 + 1]
            dst[i * 3 + 2] = src[i * 4 + 2]
        }
    }
    let provider = CGDataProvider(data: rgb as CFData)!
    let rgbImage = CGImage(
        width: w, height: h,
        bitsPerComponent: 8, bitsPerPixel: 24, bytesPerRow: w * 3,
        space: sRGB,
        bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.none.rawValue),
        provider: provider, decode: nil, shouldInterpolate: true, intent: .defaultIntent
    )!
    let out = NSMutableData()
    let dest = CGImageDestinationCreateWithData(out, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(dest, rgbImage, nil)
    precondition(CGImageDestinationFinalize(dest), "Failed to encode sRGB RGB24 PNG")
    return out as Data
}

func writeFile(_ data: Data, to path: String) {
    let url = URL(fileURLWithPath: path)
    try! FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try! data.write(to: url)
}

/// Progressive multi-step downscale for crisp small sizes (16px..512px).
func downscale(_ image: CGImage, to size: Int) -> CGImage {
    if image.width == size && image.height == size { return image }
    var current = image
    while current.width > size * 2 {
        let next = max(size, current.width / 2)
        let ctx = makeContext(width: next, height: next)
        ctx.draw(current, in: CGRect(x: 0, y: 0, width: next, height: next))
        current = ctx.makeImage()!
    }
    let ctx = makeContext(width: size, height: size)
    ctx.draw(current, in: CGRect(x: 0, y: 0, width: size, height: size))
    return ctx.makeImage()!
}

// MARK: - Native Apple Continuous Squircle

func appleSquircleMaskRGBA(canvasSize: Int, tileRect: CGRect, cornerRatio: CGFloat = 0.2237) -> CGImage {
    let ctx = makeContext(width: canvasSize, height: canvasSize)
    let layer = CALayer()
    layer.frame = CGRect(x: 0, y: 0, width: canvasSize, height: canvasSize)
    let tile = CALayer()
    tile.frame = tileRect
    tile.backgroundColor = rgba(1, 1, 1, 1)
    tile.cornerRadius = tileRect.width * cornerRatio
    tile.cornerCurve = .continuous
    layer.addSublayer(tile)
    layer.render(in: ctx)
    return ctx.makeImage()!
}

func extractAlphaMask(from rgbaImage: CGImage) -> CGImage {
    let w = rgbaImage.width, h = rgbaImage.height
    let gray = CGColorSpaceCreateDeviceGray()
    let ctx = CGContext(
        data: nil, width: w, height: h,
        bitsPerComponent: 8, bytesPerRow: w,
        space: gray, bitmapInfo: CGImageAlphaInfo.none.rawValue
    )!
    ctx.setFillColor(gray: 0, alpha: 1)
    ctx.fill(CGRect(x: 0, y: 0, width: w, height: h))
    ctx.draw(rgbaImage, in: CGRect(x: 0, y: 0, width: w, height: h))
    return ctx.makeImage()!
}

/// Wraps a 1024x1024 master into a native Apple continuous squircle tile with subtle architectural rim.
func makeSquircleTile(from master: CGImage, inset: CGFloat, dropShadow: Bool, darkMode: Bool) -> CGImage {
    let size = 1024
    let tileSize = CGFloat(size) - inset * 2
    let tileRect = CGRect(x: inset, y: inset, width: tileSize, height: tileSize)
    let full = CGRect(x: 0, y: 0, width: size, height: size)

    let maskRGBA = appleSquircleMaskRGBA(canvasSize: size, tileRect: tileRect)
    let maskGray = extractAlphaMask(from: maskRGBA)

    let ctx = makeContext(width: size, height: size)

    if dropShadow {
        ctx.saveGState()
        ctx.setShadow(offset: CGSize(width: 0, height: -14), blur: 28, color: rgba(0, 0, 0, 0.28))
        ctx.draw(maskRGBA, in: full)
        ctx.restoreGState()
    }

    ctx.saveGState()
    ctx.clip(to: full, mask: maskGray)
    ctx.draw(master, in: tileRect)

    // Subtle inner specular rim (top catches overhead light, bottom grounds the tile)
    let rimWidth: CGFloat = dropShadow ? 3.5 : 4.0
    let innerRGBA = appleSquircleMaskRGBA(canvasSize: size, tileRect: tileRect.insetBy(dx: rimWidth, dy: rimWidth))
    let rimCtx = makeContext(width: size, height: size)
    let rimGrad = CGGradient(
        colorsSpace: sRGB,
        colors: [
            darkMode ? rgba(0.68, 0.82, 1.0, 0.24) : rgba(1.0, 1.0, 1.0, 0.36),
            darkMode ? rgba(0.50, 0.70, 1.0, 0.04) : rgba(1.0, 1.0, 1.0, 0.04),
            rgba(0.0, 0.03, 0.18, darkMode ? 0.44 : 0.24)
        ] as CFArray,
        locations: [0.0, 0.42, 1.0]
    )!
    rimCtx.drawLinearGradient(
        rimGrad,
        start: CGPoint(x: 512, y: tileRect.maxY),
        end: CGPoint(x: 512, y: tileRect.minY),
        options: []
    )
    rimCtx.setBlendMode(.destinationOut)
    rimCtx.draw(innerRGBA, in: full)
    ctx.draw(rimCtx.makeImage()!, in: full)

    ctx.restoreGState()
    return ctx.makeImage()!
}

// MARK: - Android Adaptive Icon Layers (432x432 = 108dp @ xxxhdpi)

/// Builds seamless Android adaptive background (full-bleed edge-matched gradient) and foreground
/// (master artwork scaled cleanly into Android's centered 66dp safe zone with a soft outer feather).
func makeAndroidAdaptiveLayers(from master1024: CGImage) -> (bg: CGImage, fg: CGImage) {
    let w = master1024.width, h = master1024.height
    var pixels = [UInt8](repeating: 0, count: w * h * 4)
    let readCtx = CGContext(
        data: &pixels, width: w, height: h,
        bitsPerComponent: 8, bytesPerRow: w * 4,
        space: sRGB, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    )!
    readCtx.draw(master1024, in: CGRect(x: 0, y: 0, width: w, height: h))

    // Sample vertical gradient profile from the clean outer left & right strips (32px each side)
    var rowR = [Double](repeating: 0, count: h)
    var rowG = [Double](repeating: 0, count: h)
    var rowB = [Double](repeating: 0, count: h)
    for y in 0..<h {
        var sr = 0.0, sg = 0.0, sb = 0.0
        for x in 0..<32 {
            let i = (y * w + x) * 4
            sr += Double(pixels[i]); sg += Double(pixels[i + 1]); sb += Double(pixels[i + 2])
        }
        for x in (w - 32)..<w {
            let i = (y * w + x) * 4
            sr += Double(pixels[i]); sg += Double(pixels[i + 1]); sb += Double(pixels[i + 2])
        }
        rowR[y] = sr / 64.0
        rowG[y] = sg / 64.0
        rowB[y] = sb / 64.0
    }

    // 1. Background layer (432x432): stretch the exact master gradient edge-to-edge
    let outSize = 432
    // Map the centered artwork height (292px inside 432px) so the background gradient matches
    // the exact tone underneath every row of the foreground artwork and fits cleanly inside
    // Android's 66dp circular safe zone with generous margin.
    let fgSize = 292
    let fgOffset = (outSize - fgSize) / 2 // 70px margin each side

    let bgCtx = makeContext(width: outSize, height: outSize)
    let bgBuf = bgCtx.data!.assumingMemoryBound(to: UInt8.self)
    for y in 0..<outSize {
        let t = Double(y - fgOffset) / Double(fgSize - 1)
        let clampedT = min(1.0, max(0.0, t))
        let srcYf = clampedT * Double(h - 1)
        let y0 = Int(floor(srcYf))
        let y1 = min(h - 1, y0 + 1)
        let f = srcYf - Double(y0)
        // Slight smooth extrapolation outside [0..1] so top/bottom bleed bands stay rich
        let r = UInt8(min(255, max(0, Int((rowR[y0] * (1 - f) + rowR[y1] * f).rounded()))))
        let g = UInt8(min(255, max(0, Int((rowG[y0] * (1 - f) + rowG[y1] * f).rounded()))))
        let b = UInt8(min(255, max(0, Int((rowB[y0] * (1 - f) + rowB[y1] * f).rounded()))))
        for x in 0..<outSize {
            let idx = (y * outSize + x) * 4
            bgBuf[idx] = r
            bgBuf[idx + 1] = g
            bgBuf[idx + 2] = b
            bgBuf[idx + 3] = 255
        }
    }
    let bgImage = bgCtx.makeImage()!

    // 2. Foreground layer (432x432 RGBA): draw scaled master in center 316x316 and feather
    // the outer cobalt margin smoothly to transparent so launcher parallax never shows a seam.
    let scaledMaster = downscale(master1024, to: fgSize)
    let fgCtx = makeContext(width: outSize, height: outSize)
    fgCtx.draw(scaledMaster, in: CGRect(x: fgOffset, y: fgOffset, width: fgSize, height: fgSize))
    let fgBuf = fgCtx.data!.assumingMemoryBound(to: UInt8.self)

    let center = Double(outSize) / 2.0
    let innerR = Double(fgSize) * 0.36 // ~114px (fully opaque across handset, arcs & shadow)
    let outerR = Double(fgSize) * 0.49 // ~155px (fully transparent before the square edge at 158px)

    for y in 0..<outSize {
        for x in 0..<outSize {
            let idx = (y * outSize + x) * 4
            let a = fgBuf[idx + 3]
            if a == 0 { continue }
            let dx = Double(x) + 0.5 - center
            let dy = Double(y) + 0.5 - center
            let dist = sqrt(dx * dx + dy * dy)
            if dist <= innerR { continue }
            if dist >= outerR {
                fgBuf[idx] = 0; fgBuf[idx + 1] = 0; fgBuf[idx + 2] = 0; fgBuf[idx + 3] = 0
            } else {
                let u = (dist - innerR) / (outerR - innerR)
                // Smoothstep falloff
                let fade = 1.0 - (u * u * (3.0 - 2.0 * u))
                fgBuf[idx]     = UInt8((Double(fgBuf[idx]) * fade).rounded())
                fgBuf[idx + 1] = UInt8((Double(fgBuf[idx + 1]) * fade).rounded())
                fgBuf[idx + 2] = UInt8((Double(fgBuf[idx + 2]) * fade).rounded())
                fgBuf[idx + 3] = UInt8((Double(fgBuf[idx + 3]) * fade).rounded())
            }
        }
    }
    let fgImage = fgCtx.makeImage()!
    return (bgImage, fgImage)
}

// MARK: - Binary ICO Writer (PNG-compressed frames)

func buildICO(from tile1024: CGImage, sizes: [Int]) -> Data {
    let frames: [(size: Int, png: Data)] = sizes.map { s in
        (s, pngDataRGBA(downscale(tile1024, to: s)))
    }
    var out = Data()
    func appendLE16(_ v: UInt16) {
        var le = v.littleEndian
        out.append(Data(bytes: &le, count: 2))
    }
    func appendLE32(_ v: UInt32) {
        var le = v.littleEndian
        out.append(Data(bytes: &le, count: 4))
    }
    appendLE16(0) // reserved
    appendLE16(1) // type: icon
    appendLE16(UInt16(frames.count))

    var offset = UInt32(6 + 16 * frames.count)
    for f in frames {
        let dim: UInt8 = f.size == 256 ? 0 : UInt8(f.size)
        out.append(dim)
        out.append(dim)
        out.append(0) // color count
        out.append(0) // reserved
        appendLE16(1) // planes
        appendLE16(32) // bpp
        appendLE32(UInt32(f.png.count))
        appendLE32(offset)
        offset += UInt32(f.png.count)
    }
    for f in frames {
        out.append(f.png)
    }
    return out
}

// MARK: - Native macOS ICNS Writer via iconutil

func buildICNS(from macTile1024: CGImage, to outputPath: String) {
    let tmpBase = URL(fileURLWithPath: NSTemporaryDirectory())
        .appendingPathComponent("dringg-iconset-\(ProcessInfo.processInfo.processIdentifier)")
    let iconsetDir = tmpBase.appendingPathComponent("AppIcon.iconset")
    try? FileManager.default.removeItem(at: tmpBase)
    try! FileManager.default.createDirectory(at: iconsetDir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: tmpBase) }

    let entries: [(name: String, px: Int)] = [
        ("icon_16x16.png", 16),
        ("icon_16x16@2x.png", 32),
        ("icon_32x32.png", 32),
        ("icon_32x32@2x.png", 64),
        ("icon_128x128.png", 128),
        ("icon_128x128@2x.png", 256),
        ("icon_256x256.png", 256),
        ("icon_256x256@2x.png", 512),
        ("icon_512x512.png", 512),
        ("icon_512x512@2x.png", 1024)
    ]
    for e in entries {
        let img = downscale(macTile1024, to: e.px)
        writeFile(pngDataRGBA(img), to: iconsetDir.appendingPathComponent(e.name).path)
    }

    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
    proc.arguments = ["-c", "icns", iconsetDir.path, "-o", outputPath]
    try! proc.run()
    proc.waitUntilExit()
    precondition(proc.terminationStatus == 0, "iconutil failed with status \(proc.terminationStatus)")
}

// MARK: - Export All Platform Assets

print("Loading Dringg Phone app icon masters...")
let masterLight = loadMaster1024(from: repoPath("assets/icons/app-icon-master.png"))
let masterDark = loadMaster1024(from: repoPath("assets/icons/app-icon-master-dark.png"))

// 1. Opaque 24-bit RGB full-bleed iOS AppIcon set (no alpha channel)
let masterLightPNG = pngDataRGB24(masterLight)
let masterDarkPNG = pngDataRGB24(masterDark)
writeFile(masterLightPNG, to: repoPath("apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset/AppIcon-1024.png"))
writeFile(masterDarkPNG, to: repoPath("apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset/AppIcon-1024-dark.png"))

// 2. Cross-platform desktop continuous squircle (896x896 inside 1024x1024, 64px inset — Windows, Linux, tray, README)
let desktopTile = makeSquircleTile(from: masterLight, inset: 64, dropShadow: false, darkMode: false)
let desktopPNG1024 = pngDataRGBA(desktopTile)
let desktopPNG256 = pngDataRGBA(downscale(desktopTile, to: 256))
writeFile(desktopPNG1024, to: repoPath("assets/icons/app-icon.png"))
writeFile(desktopPNG1024, to: repoPath("apps/desktop-mygo/resources/icon.png"))
writeFile(desktopPNG256, to: repoPath("assets/icons/app-icon-256.png"))

// 3. Windows ICO (16..256px)
let icoData = buildICO(from: desktopTile, sizes: [16, 24, 32, 48, 64, 128, 256])
writeFile(icoData, to: repoPath("assets/icons/app-icon.ico"))

// 4. macOS ICNS (Apple HIG 824x824 continuous squircle with Dock drop shadow)
let macTile = makeSquircleTile(from: masterLight, inset: 100, dropShadow: true, darkMode: false)
let icnsMain = repoPath("assets/icons/app-icon.icns")
let icnsDesktop = repoPath("apps/desktop-mygo/packaging/macos/app-icon.icns")
buildICNS(from: macTile, to: icnsMain)
try! Data(contentsOf: URL(fileURLWithPath: icnsMain)).write(to: URL(fileURLWithPath: icnsDesktop))

// 5. Android Adaptive Icon layers (432x432 = 108dp @ xxxhdpi)
let (androidBg432, androidFg432) = makeAndroidAdaptiveLayers(from: masterLight)
writeFile(pngDataRGB24(androidBg432), to: repoPath("apps/android/app/src/main/res/drawable-nodpi/ic_launcher_bg_artwork.png"))
writeFile(pngDataRGBA(androidFg432), to: repoPath("apps/android/app/src/main/res/drawable-nodpi/ic_launcher_fg_artwork.png"))

// Optional visual QA preview sheet when DRINGG_ICON_PREVIEW_OUT is set
if let previewPath = ProcessInfo.processInfo.environment["DRINGG_ICON_PREVIEW_OUT"], !previewPath.isEmpty {
    let sheetW = 1400, sheetH = 860
    let s = makeContext(width: sheetW, height: sheetH)
    // Top half light surface, bottom half dark surface
    s.setFillColor(hex(0xF0F1F5))
    s.fill(CGRect(x: 0, y: sheetH / 2, width: sheetW, height: sheetH / 2))
    s.setFillColor(hex(0x13161D))
    s.fill(CGRect(x: 0, y: 0, width: sheetW, height: sheetH / 2))

    let macDarkTile = makeSquircleTile(from: masterDark, inset: 100, dropShadow: true, darkMode: true)

    // Top-left: macOS Dock light tile (280px) + small sizes (64, 32, 16)
    s.draw(macTile, in: CGRect(x: 60, y: 510, width: 280, height: 280))
    s.draw(downscale(macTile, to: 64), in: CGRect(x: 370, y: 690, width: 64, height: 64))
    s.draw(downscale(macTile, to: 32), in: CGRect(x: 454, y: 706, width: 32, height: 32))
    s.draw(downscale(macTile, to: 16), in: CGRect(x: 504, y: 714, width: 16, height: 16))

    // Top-mid: Windows/Linux desktop squircle (224px) + tray sizes (32, 24, 16)
    s.draw(desktopTile, in: CGRect(x: 590, y: 540, width: 224, height: 224))
    s.draw(downscale(desktopTile, to: 32), in: CGRect(x: 840, y: 690, width: 32, height: 32))
    s.draw(downscale(desktopTile, to: 24), in: CGRect(x: 886, y: 694, width: 24, height: 24))
    s.draw(downscale(desktopTile, to: 16), in: CGRect(x: 924, y: 698, width: 16, height: 16))

    // Top-right: Android adaptive icon masked as Circle & Squircle
    func drawAndroidPreview(at origin: CGPoint, size: CGFloat, circle: Bool) {
        s.saveGState()
        let r = CGRect(x: origin.x, y: origin.y, width: size, height: size)
        if circle {
            s.addEllipse(in: r)
            s.clip()
        } else {
            let m = extractAlphaMask(from: appleSquircleMaskRGBA(canvasSize: Int(size), tileRect: CGRect(x: 0, y: 0, width: size, height: size), cornerRatio: 0.25))
            s.clip(to: r, mask: m)
        }
        // Android crops 108dp adaptive layers to the center 72dp (1.5x zoom)
        let fullSize = size * (108.0 / 72.0)
        let off = (fullSize - size) / 2.0
        let drawRect = CGRect(x: origin.x - off, y: origin.y - off, width: fullSize, height: fullSize)
        s.draw(androidBg432, in: drawRect)
        s.draw(androidFg432, in: drawRect)
        s.restoreGState()
    }
    drawAndroidPreview(at: CGPoint(x: 1020, y: 580), size: 150, circle: true)
    drawAndroidPreview(at: CGPoint(x: 1200, y: 580), size: 150, circle: false)

    // Bottom half: Dark backgrounds — Light macOS tile + Dark iOS tile + Dark Windows/Linux + Dark Android
    s.draw(macTile, in: CGRect(x: 60, y: 75, width: 280, height: 280))
    s.draw(macDarkTile, in: CGRect(x: 380, y: 75, width: 280, height: 280))
    s.draw(desktopTile, in: CGRect(x: 710, y: 105, width: 224, height: 224))
    drawAndroidPreview(at: CGPoint(x: 1020, y: 145), size: 150, circle: true)
    drawAndroidPreview(at: CGPoint(x: 1200, y: 145), size: 150, circle: false)

    writeFile(pngDataRGBA(s.makeImage()!), to: previewPath)
}

print("Generated all Dringg Phone app icons successfully.")
