import Foundation

/// Design tokens from docs/specifications/ui-design-system.md (sections 2, 3, 4): plain values only, no SwiftUI or UIKit.
/// These are the DESKTOP values (macOS: 1 pt == 1 spec px); the mobile set is `DGMobile` (MobileTokens.swift).
public enum DGSpace {
    public static let s0: CGFloat = 0
    public static let s1: CGFloat = 4
    public static let s2: CGFloat = 8
    public static let s3: CGFloat = 12
    public static let s4: CGFloat = 16
    public static let s5: CGFloat = 20
    public static let s6: CGFloat = 24
    public static let s8: CGFloat = 32
    public static let s10: CGFloat = 40
    public static let s12: CGFloat = 48
    /// The spec's scale in order, for tests and the gallery.
    public static let scale: [CGFloat] = [s0, s1, s2, s3, s4, s5, s6, s8, s10, s12]
}

public enum DGRadius {
    public static let sm: CGFloat = 4
    public static let md: CGFloat = 6
    public static let lg: CGFloat = 8
    public static let xl: CGFloat = 12
    public static let pill: CGFloat = 999
}

public enum DGStroke {
    /// 1 device pixel on high-DPI: callers use `hairline(scale:)`.
    public static let hairlinePoints: CGFloat = 1
    public static func hairline(displayScale: CGFloat) -> CGFloat { 1 / max(displayScale, 1) }
    public static let focusWidth: CGFloat = 2
    public static let focusOffset: CGFloat = 2
}

public enum DGSize {
    public static let controlHeight: CGFloat = 28       // buttons
    public static let textInputHeight: CGFloat = 32
    public static let row: CGFloat = 36
    public static let icon: CGFloat = 16
    public static let pillHeight: CGFloat = 20
    public static let pillDot: CGFloat = 8
    public static let meterHeight: CGFloat = 4
    public static let topBar: CGFloat = 40
    public static let bottomNav: CGFloat = 48
    public static let minWindow = CGSize(width: 320, height: 480)
    public static let defaultWindow = CGSize(width: 360, height: 600)
}

// MARK: Type scale

/// Font weight of a type role, independent of SwiftUI/UIKit (`Font.Weight` / `UIFont.Weight` are built from it).
public enum DGFontWeight: Sendable, Hashable { case regular, medium, semibold }

public struct DGTypeStyle: Sendable, Hashable {
    public let name: String
    public let size: CGFloat
    public let lineHeight: CGFloat
    public let weight: DGFontWeight
    public let tabularFigures: Bool

    /// Extra inter-line spacing that yields the spec line height.
    public var lineSpacing: CGFloat { max(0, lineHeight - size * 1.2) }

    public static let caption = DGTypeStyle(name: "caption", size: 11, lineHeight: 16, weight: .regular, tabularFigures: false)
    public static let label = DGTypeStyle(name: "label", size: 12, lineHeight: 16, weight: .medium, tabularFigures: false)
    public static let body = DGTypeStyle(name: "body", size: 13, lineHeight: 20, weight: .regular, tabularFigures: false)
    public static let title = DGTypeStyle(name: "title", size: 15, lineHeight: 20, weight: .semibold, tabularFigures: false)
    public static let heading = DGTypeStyle(name: "heading", size: 20, lineHeight: 28, weight: .semibold, tabularFigures: false)
    public static let display = DGTypeStyle(name: "display", size: 28, lineHeight: 36, weight: .regular, tabularFigures: true)
    public static let all: [DGTypeStyle] = [.caption, .label, .body, .title, .heading, .display]
}

// MARK: Motion

public struct DGMotion: Sendable, Hashable {
    public let name: String
    public let milliseconds: Int
    public let curve: (Double, Double, Double, Double)

    public static func == (l: DGMotion, r: DGMotion) -> Bool { l.name == r.name }
    public func hash(into h: inout Hasher) { h.combine(name) }

    public var duration: Double { Double(milliseconds) / 1000 }

    public static let instant = DGMotion(name: "motion-instant", milliseconds: 0, curve: (0, 0, 1, 1))
    public static let fast = DGMotion(name: "motion-fast", milliseconds: 100, curve: (0.2, 0, 0, 1))
    public static let base = DGMotion(name: "motion-base", milliseconds: 160, curve: (0.2, 0, 0, 1))
    public static let slow = DGMotion(name: "motion-slow", milliseconds: 240, curve: (0.2, 0, 0, 1))
    /// Ringing pulse: 1200 ms loop, ease-in-out, opacity 100 % to 60 %.
    public static let ringMilliseconds = 1200
    public static let ringMinOpacity = 0.6
}

// MARK: Elevation

public enum DGElevation: Sendable, CaseIterable {
    case e0, e1, e2, e3
    /// (y, blur, light alpha, dark alpha) from spec section 4.
    var shadow: (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? {
        switch self {
        case .e0: nil
        case .e1: (1, 2, 0.08, 0)        // dark: no shadow, raised surface + border
        case .e2: (4, 12, 0.16, 0.40)
        case .e3: (8, 24, 0.24, 0.56)
        }
    }
    public static func shadowSpec(_ e: DGElevation) -> (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? { e.shadow }
}
