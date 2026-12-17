import DringgAppCore
import UIKit

/// Look 1 ("Apple Liquid Glass") semantic colour, material, monogram, and haptic primitives for iOS.
/// Lives alongside `DGColor` so cross-platform `tokens.json` parity stays untouched while iOS receives
/// native translucency, true OLED dark depth, and deterministic caller monogram tones.
public enum DGLiquidPalette {
    // MARK: - Helpers

    private static func dynamic(
        light: UInt32,
        dark: UInt32,
        highContrastLight: UInt32? = nil,
        highContrastDark: UInt32? = nil
    ) -> UIColor {
        UIColor { traits in
            let isDark = traits.userInterfaceStyle == .dark
            let isHC = traits.accessibilityContrast == .high
            let hex: UInt32 = switch (isDark, isHC) {
            case (false, false): light
            case (false, true): highContrastLight ?? light
            case (true, false): dark
            case (true, true): highContrastDark ?? dark
            }
            return color(hex)
        }
    }

    public static func color(_ hex: UInt32, alpha: CGFloat = 1) -> UIColor {
        UIColor(
            red: CGFloat((hex >> 16) & 0xFF) / 255.0,
            green: CGFloat((hex >> 8) & 0xFF) / 255.0,
            blue: CGFloat(hex & 0xFF) / 255.0,
            alpha: alpha
        )
    }

    // MARK: - Surfaces

    public static let canvas = dynamic(light: 0xF2F4F7, dark: 0x000000, highContrastLight: 0xEFEFF4, highContrastDark: 0x000000)
    public static let card = dynamic(light: 0xFFFFFF, dark: 0x161618, highContrastLight: 0xFFFFFF, highContrastDark: 0x1C1C1E)
    public static let cardElevated = dynamic(light: 0xFFFFFF, dark: 0x202024, highContrastLight: 0xFFFFFF, highContrastDark: 0x28282C)
    public static let controlFill = dynamic(light: 0xE6E9EF, dark: 0x262629, highContrastLight: 0xDCDFE6, highContrastDark: 0x323236)
    public static let controlFillPressed = dynamic(light: 0xD4DAE4, dark: 0x3A3A3E, highContrastLight: 0xC2C8D4, highContrastDark: 0x48484E)
    public static let hairline = dynamic(light: 0xE2E5EB, dark: 0x2C2C2E, highContrastLight: 0x8E929B, highContrastDark: 0x6E6E73)
    public static let highContrastBorder = dynamic(light: 0x57524D, dark: 0x8E8E93)

    // MARK: - Ink

    public static let inkPrimary = dynamic(light: 0x0B0E14, dark: 0xFFFFFF, highContrastLight: 0x000000, highContrastDark: 0xFFFFFF)
    public static let inkSecondary = dynamic(light: 0x505866, dark: 0xA0A8B5, highContrastLight: 0x2D3139, highContrastDark: 0xD1D5DE)
    public static let inkTertiary = dynamic(light: 0x5F6775, dark: 0x8C94A3, highContrastLight: 0x3B404A, highContrastDark: 0xB8BFC9)

    // MARK: - Accents & Semantic Tones

    public static let accent = dynamic(light: 0x005CE6, dark: 0x5299FF, highContrastLight: 0x0041A8, highContrastDark: 0x80B5FF)
    public static let onAccent = dynamic(light: 0xFFFFFF, dark: 0x051020, highContrastLight: 0xFFFFFF, highContrastDark: 0x000000)
    public static let accentSoft = dynamic(light: 0xE8F1FF, dark: 0x122645, highContrastLight: 0xD6E6FF, highContrastDark: 0x18325B)

    public static let callGreen = dynamic(light: 0x15803D, dark: 0x30D158, highContrastLight: 0x0E5C2B, highContrastDark: 0x5CE67E)
    public static let onCallGreen = dynamic(light: 0xFFFFFF, dark: 0x041A0B, highContrastLight: 0xFFFFFF, highContrastDark: 0x000000)
    public static let endRed = dynamic(light: 0xC41E17, dark: 0xFF665E, highContrastLight: 0x96120B, highContrastDark: 0xFF8C85)
    public static let onEndRed = dynamic(light: 0xFFFFFF, dark: 0x1A0403, highContrastLight: 0xFFFFFF, highContrastDark: 0x000000)
    public static let missedText = dynamic(light: 0xB81B14, dark: 0xFF665E, highContrastLight: 0x8C100A, highContrastDark: 0xFF8C85)
    public static let okText = dynamic(light: 0x137336, dark: 0x34D85E, highContrastLight: 0x0B5425, highContrastDark: 0x5CE67E)
    public static let warnAmber = dynamic(light: 0x8F3F04, dark: 0xFFB340, highContrastLight: 0x6B2D02, highContrastDark: 0xFFC973)
    public static let neutralSwipeFill = dynamic(light: 0x5A6270, dark: 0x636A76, highContrastLight: 0x3B404A, highContrastDark: 0x575D68)

    /// Maps shared `DGColor` / `DGControl` tokens onto the unified iOS Liquid Glass palette.
    public static func color(for token: ColorToken) -> UIColor {
        switch token.name {
        case DGColor.bg.name: canvas
        case DGColor.surface.name: card
        case DGColor.surfaceRaised.name: cardElevated
        case DGColor.surfaceSunken.name, DGControl.fill.name: controlFill
        case DGColor.borderSubtle.name: hairline
        case DGColor.borderStrong.name: highContrastBorder
        case DGColor.text.name: inkPrimary
        case DGColor.textSecondary.name, DGColor.stateEnded.name: inkSecondary
        case DGColor.textTertiary.name: inkTertiary
        case DGColor.accent.name, DGColor.focus.name, DGColor.stateIncoming.name: accent
        case DGColor.onAccent.name: onAccent
        case DGColor.accentSubtle.name: accentSoft
        case DGColor.stateOk.name: okText
        case DGColor.stateWarn.name: warnAmber
        case DGColor.stateError.name, DGColor.destructive.name: missedText
        case DGControl.neutralSwipeFill.name: neutralSwipeFill
        default: .dg(token)
        }
    }

    // MARK: - Deterministic Monograms

    public static let monogramHexes: [UInt32] = [
        0x1D6FD1, // Sky
        0x0F7A6E, // Teal
        0x4A52D4, // Indigo
        0x167D51, // Emerald
        0xBA4A22, // Warm Coral
        0x823EC0, // Plum
    ]
    public static let missedMonogramHex: UInt32 = 0xC8282D

    public static func monogramHex(for seed: String, missed: Bool = false) -> UInt32 {
        if missed { return missedMonogramHex }
        let trimmed = seed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return monogramHexes[0] }
        var hash: UInt64 = 5381
        for byte in trimmed.utf8 {
            hash = ((hash &<< 5) &+ hash) &+ UInt64(byte)
        }
        return monogramHexes[Int(hash % UInt64(monogramHexes.count))]
    }

    public static func monogramColor(for seed: String, missed: Bool = false) -> UIColor {
        color(monogramHex(for: seed, missed: missed))
    }

    /// Computes 1–2 uppercase initials from a caller display name or SIP address.
    public static func initials(from raw: String) -> String {
        let cleaned = raw
            .replacingOccurrences(of: "sip:", with: "", options: [.caseInsensitive, .anchored])
            .replacingOccurrences(of: "sips:", with: "", options: [.caseInsensitive, .anchored])
            .replacingOccurrences(of: "tel:", with: "", options: [.caseInsensitive, .anchored])
        let head = cleaned.split(separator: "@", maxSplits: 1).first.map(String.init) ?? cleaned
        let parts = head.split { $0.isWhitespace || $0 == "." || $0 == "_" || $0 == "-" }
            .filter { !$0.isEmpty }
        var out = ""
        for part in parts.prefix(2) {
            if let ch = part.first(where: { $0.isLetter || $0.isNumber }) {
                out.append(contentsOf: String(ch).uppercased())
            }
        }
        if out.isEmpty {
            let digits = head.filter(\.isNumber)
            if let last = digits.last { return String(last) }
            if let first = head.first(where: { $0.isLetter || $0.isNumber }) { return String(first).uppercased() }
            return "?"
        }
        return out
    }

    // MARK: - Dark Ambient Call Stage Constants

    public static let stageTop = color(0x0B0F1A)
    public static let stageMid = color(0x111827)
    public static let stageBottom = color(0x070A12)
    public static let stageGlassFill = UIColor.white.withAlphaComponent(0.14)
    public static let stageGlassFillHighContrast = UIColor.white.withAlphaComponent(0.22)
    public static let stageGlassOpaque = color(0x252B37)
    public static let stageGlassOpaqueHighContrast = color(0x323A4A)
    public static let stageGlassRim = UIColor.white.withAlphaComponent(0.22)
    public static let stageGlassRimHighContrast = UIColor.white.withAlphaComponent(0.50)
    public static let stageGlassSelectedFill = UIColor.white
    public static let stageGlassSelectedInk = color(0x0B0E14)
    public static let stageCardFill = UIColor.white.withAlphaComponent(0.10)
    public static let stageCardFillHighContrast = UIColor.white.withAlphaComponent(0.18)
    public static let stageCardOpaque = color(0x1C2029)
    public static let stageCardOpaqueHighContrast = color(0x262C38)
    public static let stageCardRim = UIColor.white.withAlphaComponent(0.18)
    public static let stageCardRimHighContrast = UIColor.white.withAlphaComponent(0.45)
    public static let stageErrorFill = color(0x3B1519, alpha: 0.78)
    public static let stageErrorFillHighContrast = color(0x3B1519, alpha: 0.92)
    public static let stageErrorOpaque = color(0x3B1519)
    public static let stageErrorRim = endRed.withAlphaComponent(0.65)
    public static let stageInkPrimary = UIColor.white
    public static let stageInkSecondary = UIColor.white.withAlphaComponent(0.76)
    public static let stageInkCaption = UIColor.white.withAlphaComponent(0.86)
}

/// Subtle tactile feedback matching native Cupertino controls.
@MainActor
public enum DGHaptics {
    private static let digitGenerator = UIImpactFeedbackGenerator(style: .light)
    private static let actionGenerator = UIImpactFeedbackGenerator(style: .medium)

    public static func digitTap(intensity: CGFloat = 0.7) {
        digitGenerator.impactOccurred(intensity: intensity)
    }

    public static func callAction() {
        actionGenerator.impactOccurred()
    }
}

/// Circular monogram avatar supporting tinted list badges (with optional live presence dot) and
/// frosted glass In-Call medallions (with optional ringing halo).
@MainActor
public final class MonogramAvatarView: UIView {
    public enum Style: Equatable {
        case tinted
        case frostedGlass
    }

    private let style: Style
    private let diameter: CGFloat
    private let circle = UIView()
    private let haloLayer = CAShapeLayer()
    private let label = UILabel()
    private let presenceDot = UIView()
    private var seedText = ""
    private var isMissed = false
    private var isRinging = false
    private var presenceHex: UIColor?
    private var ringBorderColor: UIColor = DGLiquidPalette.card
    private nonisolated(unsafe) var motionObserver: NSObjectProtocol?

    public init(size: CGFloat, style: Style = .tinted) {
        self.diameter = size
        self.style = style
        super.init(frame: .zero)
        isAccessibilityElement = false
        accessibilityElementsHidden = true
        translatesAutoresizingMaskIntoConstraints = false

        haloLayer.fillColor = UIColor.clear.cgColor
        haloLayer.strokeColor = UIColor.white.withAlphaComponent(0.32).cgColor
        haloLayer.lineWidth = 1.5
        haloLayer.opacity = 0
        layer.addSublayer(haloLayer)

        circle.clipsToBounds = true
        circle.layer.cornerRadius = size / 2
        circle.translatesAutoresizingMaskIntoConstraints = false
        addSubview(circle)

        label.textAlignment = .center
        label.textColor = .white
        let fontSize = max(13, round(size * 0.39))
        let weight: UIFont.Weight = style == .frostedGlass ? .medium : .semibold
        label.font = UIFont.systemFont(ofSize: fontSize, weight: weight)
        label.adjustsFontSizeToFitWidth = true
        label.minimumScaleFactor = 0.65
        label.translatesAutoresizingMaskIntoConstraints = false
        circle.addSubview(label)

        let dotSize = max(10, round(size * 0.30))
        presenceDot.layer.cornerRadius = dotSize / 2
        presenceDot.layer.borderWidth = 2
        presenceDot.isHidden = true
        presenceDot.translatesAutoresizingMaskIntoConstraints = false
        addSubview(presenceDot)

        NSLayoutConstraint.activate([
            widthAnchor.constraint(equalToConstant: size),
            heightAnchor.constraint(equalToConstant: size),
            circle.leadingAnchor.constraint(equalTo: leadingAnchor),
            circle.trailingAnchor.constraint(equalTo: trailingAnchor),
            circle.topAnchor.constraint(equalTo: topAnchor),
            circle.bottomAnchor.constraint(equalTo: bottomAnchor),
            label.centerXAnchor.constraint(equalTo: circle.centerXAnchor),
            label.centerYAnchor.constraint(equalTo: circle.centerYAnchor),
            label.leadingAnchor.constraint(greaterThanOrEqualTo: circle.leadingAnchor, constant: 4),
            label.trailingAnchor.constraint(lessThanOrEqualTo: circle.trailingAnchor, constant: -4),
            presenceDot.widthAnchor.constraint(equalToConstant: dotSize),
            presenceDot.heightAnchor.constraint(equalToConstant: dotSize),
            presenceDot.trailingAnchor.constraint(equalTo: trailingAnchor, constant: 1),
            presenceDot.bottomAnchor.constraint(equalTo: bottomAnchor, constant: 1),
        ])

        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: MonogramAvatarView, _: UITraitCollection) in
            self.applyVisuals()
        }
        motionObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceMotionStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateRingingAnimation() }
        }
        applyVisuals()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let motionObserver { NotificationCenter.default.removeObserver(motionObserver) }
    }

    public override func layoutSubviews() {
        super.layoutSubviews()
        haloLayer.frame = bounds
        let inset = -6.0
        haloLayer.path = UIBezierPath(ovalIn: bounds.insetBy(dx: inset, dy: inset)).cgPath
    }

    public func configure(name: String, missed: Bool = false) {
        seedText = name
        isMissed = missed
        label.text = DGLiquidPalette.initials(from: name)
        applyVisuals()
    }

    public func setPresenceDot(color: UIColor?, cardBackground: UIColor = DGLiquidPalette.card) {
        presenceHex = color
        ringBorderColor = cardBackground
        presenceDot.isHidden = color == nil
        presenceDot.backgroundColor = color
        presenceDot.layer.borderColor = cardBackground.resolvedColor(with: traitCollection).cgColor
    }

    public func setRinging(_ ringing: Bool) {
        guard isRinging != ringing else { return }
        isRinging = ringing
        updateRingingAnimation()
    }

    private func applyVisuals() {
        switch style {
        case .tinted:
            circle.backgroundColor = DGLiquidPalette.monogramColor(for: seedText, missed: isMissed)
            circle.layer.borderWidth = 0
            circle.layer.borderColor = UIColor.clear.cgColor
        case .frostedGlass:
            let tint = DGLiquidPalette.monogramColor(for: seedText, missed: false)
            circle.backgroundColor = tint.withAlphaComponent(0.24).resolvedColor(with: traitCollection)
            circle.layer.borderWidth = 1
            circle.layer.borderColor = UIColor.white.withAlphaComponent(0.28).cgColor
        }
        if let presenceHex {
            presenceDot.backgroundColor = presenceHex
            presenceDot.layer.borderColor = ringBorderColor.resolvedColor(with: traitCollection).cgColor
        }
    }

    private func updateRingingAnimation() {
        haloLayer.removeAllAnimations()
        guard isRinging, style == .frostedGlass else {
            haloLayer.opacity = 0
            return
        }
        if UIAccessibility.isReduceMotionEnabled {
            haloLayer.opacity = 0.55
            return
        }
        haloLayer.opacity = 0.75
        let scale = CABasicAnimation(keyPath: "transform.scale")
        scale.fromValue = 0.96
        scale.toValue = 1.18
        let fade = CABasicAnimation(keyPath: "opacity")
        fade.fromValue = 0.75
        fade.toValue = 0.0
        let group = CAAnimationGroup()
        group.animations = [scale, fade]
        group.duration = 1.6
        group.repeatCount = .infinity
        group.timingFunction = CAMediaTimingFunction(name: .easeOut)
        haloLayer.add(group, forKey: "ringPulse")
    }
}

/// Full-bleed always-dark ambient blurred backdrop for the In-Call stage.
@MainActor
public final class AmbientCallBackdropView: UIView {
    private let baseGradient = CAGradientLayer()
    private let primaryAura = CAGradientLayer()
    private let secondaryAura = CAGradientLayer()
    private let blurView = UIVisualEffectView(effect: UIBlurEffect(style: .systemUltraThinMaterialDark))
    private let dimOverlay = UIView()
    private var currentSeed = ""
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?

    public override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        backgroundColor = DGLiquidPalette.stageTop

        baseGradient.colors = [
            DGLiquidPalette.stageTop.cgColor,
            DGLiquidPalette.stageMid.cgColor,
            DGLiquidPalette.stageBottom.cgColor,
        ]
        baseGradient.locations = [0.0, 0.52, 1.0]
        layer.addSublayer(baseGradient)

        primaryAura.type = .radial
        primaryAura.startPoint = CGPoint(x: 0.5, y: 0.5)
        primaryAura.endPoint = CGPoint(x: 1.0, y: 1.0)
        layer.addSublayer(primaryAura)

        secondaryAura.type = .radial
        secondaryAura.startPoint = CGPoint(x: 0.5, y: 0.5)
        secondaryAura.endPoint = CGPoint(x: 1.0, y: 1.0)
        layer.addSublayer(secondaryAura)

        blurView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        addSubview(blurView)

        dimOverlay.backgroundColor = UIColor.black.withAlphaComponent(0.24)
        dimOverlay.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        addSubview(dimOverlay)

        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateTransparency() }
        }
        update(seed: "Dringg")
        updateTransparency()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    public override func layoutSubviews() {
        super.layoutSubviews()
        baseGradient.frame = bounds
        let w = bounds.width
        let h = bounds.height
        primaryAura.frame = CGRect(x: -w * 0.15, y: -h * 0.04, width: w * 1.1, height: h * 0.62)
        secondaryAura.frame = CGRect(x: w * 0.12, y: h * 0.34, width: w * 0.95, height: h * 0.55)
        blurView.frame = bounds
        dimOverlay.frame = bounds
    }

    public func update(seed: String) {
        guard seed != currentSeed else { return }
        currentSeed = seed
        let primaryHex = DGLiquidPalette.monogramHex(for: seed)
        let idx = DGLiquidPalette.monogramHexes.firstIndex(of: primaryHex) ?? 0
        let secondaryHex = DGLiquidPalette.monogramHexes[(idx + 2) % DGLiquidPalette.monogramHexes.count]
        let c1 = DGLiquidPalette.color(primaryHex, alpha: 0.34)
        let c2 = DGLiquidPalette.color(secondaryHex, alpha: 0.24)
        primaryAura.colors = [c1.cgColor, c1.withAlphaComponent(0).cgColor]
        secondaryAura.colors = [c2.cgColor, c2.withAlphaComponent(0).cgColor]
    }

    private func updateTransparency() {
        let reduced = UIAccessibility.isReduceTransparencyEnabled
        blurView.isHidden = reduced
        primaryAura.isHidden = reduced
        secondaryAura.isHidden = reduced
        dimOverlay.isHidden = reduced
    }
}

/// Translucent capsule pill used for keypad status and the dark In-Call security chip.
@MainActor
public final class GlassPillView: UIView {
    public enum Style {
        case adaptive
        case darkStage
    }

    private let style: Style
    private let blur = UIVisualEffectView(effect: UIBlurEffect(style: .systemChromeMaterial))
    public let contentView = UIView()
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?

    public init(style: Style = .adaptive) {
        self.style = style
        super.init(frame: .zero)
        clipsToBounds = false
        blur.translatesAutoresizingMaskIntoConstraints = false
        blur.clipsToBounds = true
        addSubview(blur)
        blur.pin(to: self)

        contentView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(contentView)
        contentView.pin(to: self)

        layer.shadowColor = UIColor.black.cgColor
        layer.shadowOffset = CGSize(width: 0, height: 2)
        layer.shadowRadius = 8

        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: GlassPillView, _: UITraitCollection) in
            self.applyStyle()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.applyStyle() }
        }
        applyStyle()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    public override func layoutSubviews() {
        super.layoutSubviews()
        let radius = min(bounds.height / 2, 22)
        layer.cornerRadius = radius
        layer.cornerCurve = .continuous
        blur.layer.cornerRadius = radius
        blur.layer.cornerCurve = .continuous
    }

    private func applyStyle() {
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        let highContrast = traitCollection.accessibilityContrast == .high
        switch style {
        case .adaptive:
            blur.isHidden = reduceTransparency
            backgroundColor = reduceTransparency ? DGLiquidPalette.card : .clear
            layer.borderWidth = highContrast ? 1 : 0.5
            layer.borderColor = (highContrast ? DGLiquidPalette.highContrastBorder : DGLiquidPalette.hairline)
                .resolvedColor(with: traitCollection).cgColor
            layer.shadowOpacity = traitCollection.userInterfaceStyle == .dark ? 0.28 : 0.06
        case .darkStage:
            blur.isHidden = true
            backgroundColor = reduceTransparency
                ? (highContrast ? DGLiquidPalette.stageCardOpaqueHighContrast : DGLiquidPalette.stageCardOpaque)
                : UIColor.white.withAlphaComponent(highContrast ? 0.20 : 0.11)
            layer.borderWidth = highContrast ? 1 : 0.5
            layer.borderColor = UIColor.white.withAlphaComponent(highContrast ? 0.45 : 0.20).cgColor
            layer.shadowOpacity = 0
        }
    }
}

/// 28pt iOS Settings rounded-square tinted symbol badge.
@MainActor
public final class SettingsIconBadgeView: UIView {
    private let iconView = UIImageView()

    public init(symbol: String, tint: UIColor, iconTint: UIColor = .white) {
        super.init(frame: .zero)
        isAccessibilityElement = false
        accessibilityElementsHidden = true
        translatesAutoresizingMaskIntoConstraints = false
        backgroundColor = tint
        layer.cornerRadius = 7
        layer.cornerCurve = .continuous

        iconView.image = UIImage(systemName: symbol)
        iconView.tintColor = iconTint
        iconView.contentMode = .scaleAspectFit
        iconView.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
        iconView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(iconView)

        NSLayoutConstraint.activate([
            widthAnchor.constraint(equalToConstant: 28),
            heightAnchor.constraint(equalToConstant: 28),
            iconView.centerXAnchor.constraint(equalTo: centerXAnchor),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor),
        ])
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }
}

/// Subtle monospaced version tag for iOS navigation bars (e.g. "v0.2.0").
public enum DGAppVersion {
    public static func shortText(raw: String?) -> String? {
        guard let raw else { return nil }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        if trimmed.hasPrefix("v") || trimmed.hasPrefix("V") {
            return "v" + trimmed.dropFirst()
        }
        if trimmed.first?.isNumber == true {
            return "v" + trimmed
        }
        return trimmed
    }

    public static func shortText(bundle: Bundle = .main) -> String? {
        shortText(raw: bundle.infoDictionary?["CFBundleShortVersionString"] as? String)
    }

    @MainActor
    public static func titleBarItem(bundle: Bundle = .main) -> UIBarButtonItem? {
        guard let text = shortText(bundle: bundle) else { return nil }
        let label = UILabel()
        label.text = text
        label.font = UIFontMetrics(forTextStyle: .caption2).scaledFont(
            for: UIFont.monospacedSystemFont(ofSize: 11, weight: .regular)
        )
        label.adjustsFontForContentSizeCategory = true
        label.textColor = DGLiquidPalette.inkTertiary
        label.isAccessibilityElement = true
        label.accessibilityIdentifier = "app-version-label"
        label.accessibilityLabel = "\(L("Version")) \(text)"
        label.accessibilityTraits = .staticText
        return UIBarButtonItem(customView: label)
    }
}
