import DringgAppCore
import UIKit

// UIKit layer of the design system (docs/specifications/ui-design-system.md): colours from the shared `ColorToken`s (exact
// light/dark values, resolved by the trait collection), fonts from `DGMobile.TypeStyle` scaled with Dynamic Type, the state
// presentation (colour + icon + text, never colour alone) and a few small components. System controls everywhere else.

extension UIColor {
    /// A dynamic colour from a design token: light, dark, and Increase Contrast values resolved from the trait collection.
    public static func dg(_ token: ColorToken) -> UIColor {
        UIColor { traits in
            let v = token.value(
                traits.userInterfaceStyle == .dark ? .dark : .light,
                highContrast: traits.accessibilityContrast == .high
            )
            let c = ColorToken.rgb(v)
            return UIColor(red: c.r, green: c.g, blue: c.b, alpha: 1)
        }
    }
}

/// Fill of controls and pad keys: Look 1 cool-mist surface in light (`#E6E9EF`) and elevated charcoal (`#262629`) in dark.
public enum DGControl {
    public static let fill = ColorToken(
        "control-fill",
        light: 0xE6E9EF,
        dark: 0x262629,
        highContrastLight: 0xDCDFE6,
        highContrastDark: 0x323236
    )
    /// Neutral swipe-action fill behind UIKit's fixed white `UIContextualAction` label, matching `DGLiquidPalette.neutralSwipeFill`
    /// so white text meets WCAG AA 4.5:1 and the action remains distinct from the card surface.
    public static let neutralSwipeFill = ColorToken(
        "control-neutral-swipe-fill",
        light: 0x5A6270,
        dark: 0x636A76,
        highContrastLight: 0x3B404A,
        highContrastDark: 0x575D68
    )
}

public enum DGFont {
    /// The spec's mobile type role, scaled with Dynamic Type through the iOS text style the spec maps it to (`label` has no
    /// mapping in the spec: it scales like `footnote`, the 13 pt style).
    public static func font(_ style: DGMobile.TypeStyle) -> UIFont {
        let weight: UIFont.Weight
        switch style.weight {
        case .regular: weight = .regular
        case .medium: weight = .medium
        case .semibold: weight = .semibold
        }
        let base = style.tabularFigures ? UIFont.monospacedDigitSystemFont(ofSize: style.size, weight: weight)
                                        : UIFont.systemFont(ofSize: style.size, weight: weight)
        return UIFontMetrics(forTextStyle: textStyle(style)).scaledFont(for: base)
    }

    public static func textStyle(_ style: DGMobile.TypeStyle) -> UIFont.TextStyle {
        switch style.dynamicType {
        case .caption1: .caption1
        case .body: .body
        case .headline: .headline
        case .title2: .title2
        case .largeTitle: .largeTitle
        case nil: .footnote
        }
    }

    /// Tabular digits for timers and numbers in a non-display role.
    public static func tabular(_ style: DGMobile.TypeStyle) -> UIFont {
        UIFontMetrics(forTextStyle: textStyle(style)).scaledFont(for: UIFont.monospacedDigitSystemFont(ofSize: style.size, weight: .regular))
    }
}

extension UILabel {
    /// A Dynamic Type label in a spec role that wraps instead of truncating (spec 12: no truncation of state text).
    public static func dg(_ style: DGMobile.TypeStyle, color: ColorToken = DGColor.text, lines: Int = 0) -> UILabel {
        dg(style, color: DGLiquidPalette.color(for: color), lines: lines)
    }

    /// A Dynamic Type label in a spec role styled directly with a Liquid Glass palette colour.
    public static func dg(_ style: DGMobile.TypeStyle, color: UIColor, lines: Int = 0) -> UILabel {
        let l = UILabel()
        l.font = DGFont.font(style)
        l.adjustsFontForContentSizeCategory = true
        l.textColor = color
        l.numberOfLines = lines
        return l
    }

    /// An uppercase section heading scaled with Dynamic Type and marked with the `.header` accessibility trait.
    public static func dgSectionHeading(_ title: String) -> UILabel {
        let l = UILabel.dg(.label, color: DGLiquidPalette.inkSecondary)
        l.text = title.uppercased()
        l.accessibilityTraits.insert(.header)
        return l
    }
}

extension UIStackView {
    /// A horizontal row pairing a visible Dynamic Type label with a `UISwitch` whose accessible name matches the label.
    public static func dgSwitchRow(title: String, toggle: UISwitch) -> UIStackView {
        let label = UILabel.dg(.body)
        label.text = title
        label.isAccessibilityElement = false
        toggle.accessibilityLabel = title
        toggle.setContentHuggingPriority(.required, for: .horizontal)
        let row = UIStackView(arrangedSubviews: [label, toggle])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = DGSpace.s3
        row.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        return row
    }
}

extension UITableViewCell {
    /// Marks an interactive table row as a button for assistive technologies.
    public func configureInteractiveActionAccessibility(label: String? = nil, hint: String? = nil, identifier: String? = nil) {
        isAccessibilityElement = true
        accessibilityTraits.insert(.button)
        if let label { accessibilityLabel = label }
        if let hint { accessibilityHint = hint }
        if let identifier { accessibilityIdentifier = identifier }
    }

    /// Configures a composite interactive table row as a single button element with a summary label, hint, and optional custom actions.
    public func configureInteractiveSummaryAccessibility(label: String, hint: String? = nil,
                                                         customActions: [UIAccessibilityCustomAction] = [],
                                                         identifier: String? = nil) {
        accessibilityElements = nil
        isAccessibilityElement = true
        accessibilityTraits = .button
        accessibilityLabel = label
        accessibilityHint = hint
        accessibilityCustomActions = customActions.isEmpty ? nil : customActions
        if let identifier { accessibilityIdentifier = identifier }
    }
}

/// Posts deduplicated VoiceOver announcements for status changes (WCAG 4.1.3) without moving focus.
/// Polite updates are queued after current speech (ARIA22/ARIA23); errors interrupt immediately (ARIA19).
@MainActor
public final class StatusAnnouncer {
    public enum Priority: Equatable, Sendable {
        /// Queued after current VoiceOver speech.
        case polite
        /// Immediate announcement for blocking errors.
        case assertive
    }

    public typealias AnnouncementSink = @MainActor (_ notification: UIAccessibility.Notification, _ argument: Any?) -> Void

    public static let defaultSink: AnnouncementSink = { notification, argument in
        UIAccessibility.post(notification: notification, argument: argument)
    }

    /// Shared announcement sink; override in unit tests via `withSink(_:body:)` to capture announcements.
    public static var sink: AnnouncementSink = defaultSink

    private let customSink: AnnouncementSink?
    private var lastAnnounced: [String: String] = [:]

    public init(sink: AnnouncementSink? = nil) {
        self.customSink = sink
    }

    /// Runs `body` with a temporary shared announcement sink, restoring the previous sink afterward.
    public static func withSink<T>(_ temporary: @escaping AnnouncementSink, body: () throws -> T) rethrows -> T {
        let previous = sink
        sink = temporary
        defer { sink = previous }
        return try body()
    }

    /// Announces `text` for `key` when it changes and `view` is visible in a window.
    /// Resets the tracked text when `text` is nil/empty or `view` is hidden so a repeated status announces again.
    public func announce(_ text: String?, key: String, priority: Priority = .polite, in view: UIView) {
        guard let text, !text.isEmpty else {
            lastAnnounced.removeValue(forKey: key)
            return
        }
        guard Self.isVisibleInWindow(view) else {
            if Self.isHiddenInHierarchy(view) {
                lastAnnounced.removeValue(forKey: key)
            }
            return
        }
        guard lastAnnounced[key] != text else { return }
        lastAnnounced[key] = text
        emit(text, priority: priority)
    }

    /// Posts a one-shot announcement (such as a clipboard copy confirmation) without key deduplication.
    public func post(_ text: String, priority: Priority = .polite, in view: UIView) {
        guard !text.isEmpty, Self.isVisibleInWindow(view) else { return }
        emit(text, priority: priority)
    }

    /// Clears the deduplication state for `key` so the next identical message announces again.
    public func reset(key: String) {
        lastAnnounced.removeValue(forKey: key)
    }

    /// Clears all tracked deduplication state.
    public func resetAll() {
        lastAnnounced.removeAll()
    }

    private func emit(_ text: String, priority: Priority) {
        let argument = NSAttributedString(
            string: text,
            attributes: [.accessibilitySpeechQueueAnnouncement: priority == .polite]
        )
        (customSink ?? Self.sink)(.announcement, argument)
    }

    private static func isHiddenInHierarchy(_ view: UIView) -> Bool {
        var current: UIView? = view
        while let v = current {
            if v.isHidden { return true }
            current = v.superview
        }
        return false
    }

    private static func isVisibleInWindow(_ view: UIView) -> Bool {
        guard view.window != nil, view.alpha > 0 else { return false }
        return !isHiddenInHierarchy(view)
    }
}

/// Colour + icon + text for a state (call badge, registration status). Spinner states use an activity indicator; ringing uses
/// a static icon under Reduce Motion and a gentle pulse otherwise.
public final class StateBadgeView: UIView {
    private let icon = UIImageView()
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let label = UILabel.dg(.label)
    private let stack = UIStackView()
    private let announcer = StatusAnnouncer()
    private var currentAnnouncement: String?
    private static let announcementKey = "stateBadge"

    /// Opt-in VoiceOver announcement when the badge text transitions while visible in a window.
    public var announcesChanges = false
    public var announcementPriority: StatusAnnouncer.Priority = .polite

    public override var isHidden: Bool {
        didSet {
            if isHidden {
                announcer.reset(key: Self.announcementKey)
            } else {
                announceIfNeeded()
            }
        }
    }

    public init(style: DGMobile.TypeStyle = .label) {
        super.init(frame: .zero)
        label.font = DGFont.font(style)
        icon.contentMode = .scaleAspectFit
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: DGFont.textStyle(style))
        icon.setContentHuggingPriority(.required, for: .horizontal)
        icon.setContentCompressionResistancePriority(.required, for: .horizontal)
        spinner.hidesWhenStopped = true
        stack.axis = .horizontal
        stack.alignment = .center
        stack.spacing = DGSpace.s1
        stack.addArrangedSubview(icon)
        stack.addArrangedSubview(spinner)
        stack.addArrangedSubview(label)
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor), stack.trailingAnchor.constraint(equalTo: trailingAnchor),
            stack.topAnchor.constraint(equalTo: topAnchor), stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        isAccessibilityElement = true
        accessibilityTraits = .staticText
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public func apply(_ s: StatePresentation) {
        let color = DGLiquidPalette.color(for: s.color)
        label.text = s.text
        label.textColor = color
        icon.tintColor = color
        icon.layer.removeAllAnimations()
        switch s.icon {
        case .spinner:
            icon.isHidden = true
            spinner.color = color
            spinner.startAnimating()
        case .symbol(let name):
            spinner.stopAnimating()
            icon.isHidden = false
            icon.image = UIImage(systemName: name)
        case .ringing(let name):
            spinner.stopAnimating()
            icon.isHidden = false
            icon.image = UIImage(systemName: name)
            if !UIAccessibility.isReduceMotionEnabled {
                // motion-ring: opacity 100 % -> 60 %, 1200 ms loop
                let a = CABasicAnimation(keyPath: "opacity")
                a.fromValue = 1.0; a.toValue = 0.6; a.duration = 0.6; a.autoreverses = true; a.repeatCount = .infinity
                a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
                icon.layer.add(a, forKey: "ring")
            }
        }
        accessibilityLabel = s.text
        accessibilityHint = s.detail
        currentAnnouncement = s.text
        announceIfNeeded()
    }

    public func resetAnnouncement() {
        announcer.reset(key: Self.announcementKey)
    }

    private func announceIfNeeded() {
        guard announcesChanges else { return }
        announcer.announce(currentAnnouncement, key: Self.announcementKey, priority: announcementPriority, in: self)
    }
}

/// A non-modal notice (spec "Banners"): icon + text (+ detail) + optional technical details + optional buttons, in the colour of its kind.
public final class NoticeView: UIView {
    public enum Kind { case info, ok, warn, error }
    private let icon = UIImageView()
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let title = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
    private let detail = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let technicalToggle = UIButton(configuration: .plain())
    private let technicalLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let buttons = UIStackView()
    private let announcer = StatusAnnouncer()
    private var currentAnnouncement: (text: String, priority: StatusAnnouncer.Priority)?
    private static let announcementKey = "notice"
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?

    /// Opt-in VoiceOver announcement when the notice text changes while visible in a window.
    public var announcesChanges = false
    /// When true, renders with frosted dark-glass styling over `AmbientCallBackdropView`.
    public var darkStage = false {
        didSet { updateContainerChrome() }
    }
    private var lastKind: Kind = .info

    public override var isHidden: Bool {
        didSet {
            if isHidden {
                announcer.reset(key: Self.announcementKey)
            } else {
                announceIfNeeded()
            }
        }
    }
    private var technicalExpanded = false

    public init() {
        super.init(frame: .zero)
        layer.cornerRadius = 16
        layer.cornerCurve = .continuous
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .body)
        icon.setContentHuggingPriority(.required, for: .horizontal)
        icon.setContentCompressionResistancePriority(.required, for: .horizontal)
        spinner.hidesWhenStopped = true
        spinner.setContentHuggingPriority(.required, for: .horizontal)
        spinner.setContentCompressionResistancePriority(.required, for: .horizontal)
        technicalToggle.contentHorizontalAlignment = .leading
        technicalToggle.tintColor = DGLiquidPalette.inkSecondary
        technicalToggle.titleLabel?.adjustsFontForContentSizeCategory = true
        technicalToggle.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        technicalToggle.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        technicalToggle.addAction(UIAction { [weak self] _ in
            MainActor.assumeIsolated { self?.toggleTechnicalDetail() }
        }, for: .touchUpInside)
        technicalToggle.isHidden = true
        technicalLabel.isHidden = true
        let texts = UIStackView(arrangedSubviews: [title, detail, technicalToggle, technicalLabel, buttons])
        texts.axis = .vertical
        texts.spacing = DGSpace.s1
        buttons.axis = .horizontal
        buttons.spacing = DGSpace.s4
        buttons.alignment = .leading
        let row = UIStackView(arrangedSubviews: [icon, spinner, texts])
        row.axis = .horizontal
        row.alignment = .firstBaseline
        row.spacing = DGSpace.s2
        row.translatesAutoresizingMaskIntoConstraints = false
        addSubview(row)
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 14),
            row.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -14),
            row.topAnchor.constraint(equalTo: topAnchor, constant: 12),
            row.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -12),
        ])
        shouldGroupAccessibilityChildren = true
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: NoticeView, _: UITraitCollection) in
            self.updateContainerChrome()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateContainerChrome() }
        }
        updateContainerChrome()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    private func updateContainerChrome() {
        let hc = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        let tint: UIColor = switch lastKind {
        case .info: DGLiquidPalette.accent
        case .ok: DGLiquidPalette.okText
        case .warn: DGLiquidPalette.warnAmber
        case .error: DGLiquidPalette.endRed
        }
        if darkStage {
            if lastKind == .error {
                backgroundColor = reduceTransparency
                    ? DGLiquidPalette.stageErrorOpaque
                    : (hc ? DGLiquidPalette.stageErrorFillHighContrast : DGLiquidPalette.stageErrorFill)
            } else {
                backgroundColor = reduceTransparency
                    ? (hc ? DGLiquidPalette.stageCardOpaqueHighContrast : DGLiquidPalette.stageCardOpaque)
                    : (hc ? DGLiquidPalette.stageCardFillHighContrast : DGLiquidPalette.stageCardFill)
            }
            layer.borderWidth = hc ? 1 : 0.5
            let border = lastKind == .error
                ? DGLiquidPalette.stageErrorRim
                : (hc ? DGLiquidPalette.stageCardRimHighContrast : DGLiquidPalette.stageCardRim)
            layer.borderColor = border.resolvedColor(with: traitCollection).cgColor
        } else {
            let alpha: CGFloat = traitCollection.userInterfaceStyle == .dark ? 0.16 : 0.08
            backgroundColor = lastKind == .info ? DGLiquidPalette.card : tint.withAlphaComponent(alpha)
            layer.borderWidth = hc ? 1 : 0.5
            layer.borderColor = (hc
                ? DGLiquidPalette.highContrastBorder
                : (lastKind == .info ? DGLiquidPalette.hairline : tint.withAlphaComponent(0.28)))
                .resolvedColor(with: traitCollection).cgColor
        }
        title.textColor = if darkStage {
            lastKind == .error ? DGLiquidPalette.color(0xFFD2CF) : DGLiquidPalette.stageInkPrimary
        } else {
            lastKind == .error ? DGLiquidPalette.missedText : DGLiquidPalette.inkPrimary
        }
        detail.textColor = darkStage ? DGLiquidPalette.stageInkSecondary : DGLiquidPalette.inkSecondary
        technicalLabel.textColor = darkStage ? DGLiquidPalette.stageInkSecondary : DGLiquidPalette.inkSecondary
        technicalToggle.tintColor = darkStage ? DGLiquidPalette.stageInkSecondary : DGLiquidPalette.inkSecondary
    }

    private func toggleTechnicalDetail() {
        technicalExpanded.toggle()
        updateTechnicalToggle()
    }

    private func updateTechnicalToggle() {
        var cfg = UIButton.Configuration.plain()
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 2, trailing: 0)
        cfg.title = L("Technical details")
        cfg.image = UIImage(systemName: technicalExpanded ? "chevron.down" : "chevron.right")
        cfg.imagePadding = DGSpace.s1
        cfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(textStyle: .caption1)
        technicalToggle.configuration = cfg
        technicalLabel.isHidden = !technicalExpanded || (technicalLabel.text?.isEmpty ?? true)
    }

    /// `actions`: (title, handler) shown as plain buttons (at least 44 pt tall).
    public func apply(kind: Kind, text: String, detail: String? = nil, technicalDetail: String? = nil, symbol: String? = nil,
                      busy: Bool = false, actions: [(String, @MainActor () -> Void)] = []) {
        lastKind = kind
        let tint: UIColor
        let defaultSymbol: String
        switch kind {
        case .info: tint = darkStage ? DGLiquidPalette.stageInkSecondary : DGLiquidPalette.inkSecondary; defaultSymbol = "info.circle"
        case .ok: tint = darkStage ? DGLiquidPalette.okText : DGLiquidPalette.okText; defaultSymbol = "checkmark.circle.fill"
        case .warn: tint = DGLiquidPalette.warnAmber; defaultSymbol = "exclamationmark.triangle.fill"
        case .error: tint = darkStage ? DGLiquidPalette.endRed : DGLiquidPalette.missedText; defaultSymbol = "exclamationmark.octagon.fill"
        }
        if busy {
            icon.isHidden = true
            spinner.color = darkStage ? DGLiquidPalette.stageInkPrimary : tint
            spinner.startAnimating()
        } else {
            spinner.stopAnimating()
            icon.isHidden = false
            icon.image = UIImage(systemName: symbol ?? defaultSymbol)
            icon.tintColor = tint
        }
        title.text = text
        updateContainerChrome()
        self.detail.text = detail
        self.detail.isHidden = detail?.isEmpty ?? true
        let hasTechnical = !(technicalDetail?.isEmpty ?? true)
        if technicalLabel.text != technicalDetail {
            technicalExpanded = false
        }
        technicalLabel.text = technicalDetail
        technicalToggle.isHidden = !hasTechnical
        updateTechnicalToggle()
        buttons.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for (t, h) in actions {
            let b = UIButton(configuration: .plain(), primaryAction: UIAction(title: t) { _ in MainActor.assumeIsolated { h() } })
            b.configuration?.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 0, bottom: 0, trailing: 0)
            b.titleLabel?.adjustsFontForContentSizeCategory = true
            b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.tintColor = darkStage ? .white : DGLiquidPalette.accent
            b.setContentHuggingPriority(.required, for: .horizontal)
            buttons.addArrangedSubview(b)
        }
        if !actions.isEmpty {
            let filler = UIView()
            filler.setContentHuggingPriority(.defaultLow, for: .horizontal)
            buttons.addArrangedSubview(filler)
        }
        buttons.isHidden = actions.isEmpty
        let spoken: String
        if let detail, !detail.isEmpty {
            spoken = "\(text). \(detail)"
        } else {
            spoken = text
        }
        currentAnnouncement = (spoken, kind == .error ? .assertive : .polite)
        announceIfNeeded()
    }

    public func resetAnnouncement() {
        announcer.reset(key: Self.announcementKey)
    }

    private func announceIfNeeded() {
        guard announcesChanges, let current = currentAnnouncement else { return }
        announcer.announce(current.text, key: Self.announcementKey, priority: current.priority, in: self)
    }
}

/// Round call-control button with a caption below (in-call grid, keypad call button).
public final class CircleButton: UIControl {
    public enum Style {
        case standard
        case callStageGlass
        case actionSolid(fill: UIColor, icon: UIColor, glow: UIColor?)
    }

    public let circle = UIView()
    private let icon = UIImageView()
    private let caption = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
    private var diameter: NSLayoutConstraint!
    private var circleBottomConstraint: NSLayoutConstraint!
    private var captionTopConstraint: NSLayoutConstraint!
    private var captionBottomConstraint: NSLayoutConstraint!
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?
    public var style: Style = .standard { didSet { update() } }
    public var fill: ColorToken = DGControl.fill { didSet { update() } }
    public var iconColor: ColorToken = DGColor.text { didSet { update() } }
    /// Selected (toggle on) = accent fill (or white fill on `.callStageGlass`).
    public override var isSelected: Bool { didSet { update() } }
    public override var isEnabled: Bool { didSet { update() } }
    public override var isHighlighted: Bool {
        didSet {
            guard isHighlighted != oldValue else { return }
            let targetAlpha: CGFloat = isHighlighted ? 0.78 : 1.0
            let targetTransform = isHighlighted && !UIAccessibility.isReduceMotionEnabled
                ? CGAffineTransform(scaleX: 0.94, y: 0.94)
                : .identity
            if UIAccessibility.isReduceMotionEnabled {
                circle.alpha = targetAlpha
                circle.transform = targetTransform
            } else {
                UIView.animate(
                    withDuration: isHighlighted ? 0.10 : 0.22,
                    delay: 0,
                    usingSpringWithDamping: 0.76,
                    initialSpringVelocity: 0.4,
                    options: [.allowUserInteraction, .beginFromCurrentState]
                ) {
                    self.circle.alpha = targetAlpha
                    self.circle.transform = targetTransform
                }
            }
        }
    }

    public init(symbol: String, title: String?, size: CGFloat = 68, style: Style = .standard) {
        self.style = style
        super.init(frame: .zero)
        circle.isUserInteractionEnabled = false
        circle.translatesAutoresizingMaskIntoConstraints = false
        icon.translatesAutoresizingMaskIntoConstraints = false
        icon.contentMode = .scaleAspectFit
        icon.image = UIImage(systemName: symbol)
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: DGMobile.callControlIcon, weight: .medium)
        caption.text = title
        caption.textAlignment = .center
        caption.isHidden = title == nil
        caption.translatesAutoresizingMaskIntoConstraints = false
        addSubview(circle); circle.addSubview(icon); addSubview(caption)
        diameter = circle.widthAnchor.constraint(equalToConstant: size)
        circleBottomConstraint = circle.bottomAnchor.constraint(equalTo: bottomAnchor)
        captionTopConstraint = caption.topAnchor.constraint(equalTo: circle.bottomAnchor, constant: 6)
        captionBottomConstraint = caption.bottomAnchor.constraint(equalTo: bottomAnchor)
        NSLayoutConstraint.activate([
            diameter, circle.heightAnchor.constraint(equalTo: circle.widthAnchor),
            circle.topAnchor.constraint(equalTo: topAnchor), circle.centerXAnchor.constraint(equalTo: centerXAnchor),
            circle.leadingAnchor.constraint(greaterThanOrEqualTo: leadingAnchor),
            icon.centerXAnchor.constraint(equalTo: circle.centerXAnchor), icon.centerYAnchor.constraint(equalTo: circle.centerYAnchor),
            caption.leadingAnchor.constraint(equalTo: leadingAnchor), caption.trailingAnchor.constraint(equalTo: trailingAnchor),
        ])
        updateCaptionLayout(hasTitle: title != nil)
        circle.layer.cornerRadius = size / 2
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: CircleButton, _: UITraitCollection) in self.update() }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.update() }
        }
        isAccessibilityElement = true
        accessibilityTraits = .button
        accessibilityLabel = title
        update()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    public func setSymbol(_ name: String) { icon.image = UIImage(systemName: name) }
    public func setTitle(_ t: String) {
        caption.text = t
        caption.isHidden = false
        updateCaptionLayout(hasTitle: true)
        accessibilityLabel = t
    }

    private func updateCaptionLayout(hasTitle: Bool) {
        circleBottomConstraint.isActive = !hasTitle
        captionTopConstraint.isActive = hasTitle
        captionBottomConstraint.isActive = hasTitle
    }

    private func update() {
        let highContrast = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        switch style {
        case .standard:
            let bg = isSelected ? DGLiquidPalette.accent : DGLiquidPalette.color(for: fill)
            let fg = isSelected ? DGLiquidPalette.onAccent : (fill == DGControl.fill ? DGLiquidPalette.inkPrimary : DGLiquidPalette.color(for: iconColor))
            circle.backgroundColor = bg
            circle.layer.borderWidth = (fill == DGControl.fill && !isSelected && highContrast) ? 1 : 0
            circle.layer.borderColor = DGLiquidPalette.highContrastBorder.resolvedColor(with: traitCollection).cgColor
            circle.layer.shadowOpacity = 0
            icon.tintColor = fg
            caption.textColor = isEnabled ? DGLiquidPalette.inkPrimary : DGLiquidPalette.inkTertiary
        case .callStageGlass:
            if isSelected {
                circle.backgroundColor = DGLiquidPalette.stageGlassSelectedFill
            } else if isEnabled {
                if reduceTransparency {
                    circle.backgroundColor = highContrast ? DGLiquidPalette.stageGlassOpaqueHighContrast : DGLiquidPalette.stageGlassOpaque
                } else {
                    circle.backgroundColor = highContrast ? DGLiquidPalette.stageGlassFillHighContrast : DGLiquidPalette.stageGlassFill
                }
            } else {
                circle.backgroundColor = reduceTransparency ? DGLiquidPalette.color(0x161A22) : UIColor.white.withAlphaComponent(0.06)
            }
            circle.layer.borderWidth = isSelected ? 0 : (highContrast ? 1.25 : 0.5)
            circle.layer.borderColor = (highContrast ? DGLiquidPalette.stageGlassRimHighContrast : DGLiquidPalette.stageGlassRim).cgColor
            circle.layer.shadowOpacity = 0
            icon.tintColor = isSelected ? DGLiquidPalette.stageGlassSelectedInk : DGLiquidPalette.stageInkPrimary
            caption.textColor = isEnabled
                ? (isSelected ? DGLiquidPalette.stageInkPrimary : DGLiquidPalette.stageInkCaption)
                : UIColor.white.withAlphaComponent(0.38)
        case .actionSolid(let solidFill, let iconTint, let glow):
            circle.backgroundColor = isEnabled ? solidFill : solidFill.withAlphaComponent(0.36)
            circle.layer.borderWidth = highContrast ? 1 : 0
            circle.layer.borderColor = UIColor.white.withAlphaComponent(0.35).cgColor
            icon.tintColor = isEnabled ? iconTint : iconTint.withAlphaComponent(0.75)
            caption.textColor = DGLiquidPalette.stageInkCaption
            if let glow, isEnabled {
                circle.layer.shadowColor = glow.resolvedColor(with: traitCollection).cgColor
                circle.layer.shadowOffset = CGSize(width: 0, height: 6)
                circle.layer.shadowRadius = 14
                circle.layer.shadowOpacity = traitCollection.userInterfaceStyle == .dark ? 0.42 : 0.28
            } else {
                circle.layer.shadowOpacity = 0
            }
        }
        if case .actionSolid = style {
            alpha = 1
        } else {
            alpha = isEnabled ? 1 : 0.44
        }
        var traits: UIAccessibilityTraits = .button
        if !isEnabled { traits.insert(.notEnabled) }
        if isSelected { traits.insert(.selected) }
        accessibilityTraits = traits
    }
}

extension UIViewController {
    /// The top-most presented controller (to present over sheets).
    var topPresented: UIViewController { presentedViewController?.topPresented ?? self }

    /// Shows a store or model error as an alert.
    func showError(_ e: PresentableError) {
        let a = UIAlertController(title: e.title, message: e.detail, preferredStyle: .alert)
        a.addAction(UIAlertAction(title: L("OK"), style: .default))
        topPresented.present(a, animated: true)
    }
}

extension UIView {
    func pin(to other: UIView, insets: NSDirectionalEdgeInsets = .zero) {
        translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            leadingAnchor.constraint(equalTo: other.leadingAnchor, constant: insets.leading),
            trailingAnchor.constraint(equalTo: other.trailingAnchor, constant: -insets.trailing),
            topAnchor.constraint(equalTo: other.topAnchor, constant: insets.top),
            bottomAnchor.constraint(equalTo: other.bottomAnchor, constant: -insets.bottom),
        ])
    }
}

/// Non-modal elevated confirmation toast (spec 7: elev-2, green check icon, 4 s auto-dismiss, VoiceOver announcement).
/// Never intercepts touches so incoming call banners and active call controls remain unobstructed.
@MainActor
public final class ToastBannerView: UIView {
    private static let tagID = 0xD121_0001
    private let icon = UIImageView(image: UIImage(systemName: "checkmark.circle.fill"))
    private let label = UILabel.dg(.body, color: DGColor.text)
    private var dismissTask: Task<Void, Never>?

    public init(message: String) {
        super.init(frame: .zero)
        tag = Self.tagID
        isUserInteractionEnabled = false
        backgroundColor = DGLiquidPalette.cardElevated
        layer.cornerRadius = 999
        layer.borderWidth = 0.5
        layer.shadowColor = UIColor.black.cgColor
        layer.shadowOffset = CGSize(width: 0, height: 6)
        layer.shadowRadius = 16

        icon.tintColor = DGLiquidPalette.okText
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: DGMobile.icon, weight: .medium)
        icon.setContentHuggingPriority(.required, for: .horizontal)
        icon.setContentCompressionResistancePriority(.required, for: .horizontal)

        label.text = message
        label.font = UIFontMetrics(forTextStyle: .body).scaledFont(for: UIFont.systemFont(ofSize: 15, weight: .medium))

        let row = UIStackView(arrangedSubviews: [icon, label])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = DGSpace.s2
        row.translatesAutoresizingMaskIntoConstraints = false
        addSubview(row)
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: leadingAnchor, constant: DGSpace.s4),
            row.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -DGSpace.s4),
            row.topAnchor.constraint(equalTo: topAnchor, constant: 10),
            row.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -10),
        ])

        isAccessibilityElement = true
        accessibilityTraits = .staticText
        accessibilityLabel = message
        updateShadowAndBorder()
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: ToastBannerView, _: UITraitCollection) in
            self.updateShadowAndBorder()
        }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    private func updateShadowAndBorder() {
        let hc = traitCollection.accessibilityContrast == .high
        layer.borderWidth = hc ? 1 : 0.5
        layer.borderColor = (hc ? DGLiquidPalette.highContrastBorder : DGLiquidPalette.hairline).resolvedColor(with: traitCollection).cgColor
        layer.shadowOpacity = traitCollection.userInterfaceStyle == .dark ? 0.40 : 0.12
    }

    /// Shows a 4-second non-modal confirmation toast anchored above the bottom safe area (or tab bar)
    /// and posts a single VoiceOver announcement.
    public static func show(in viewController: UIViewController, message: String, duration: TimeInterval = 4.0) {
        let host: UIView = viewController.navigationController?.view ?? viewController.view
        host.subviews.filter { $0.tag == Self.tagID }.forEach {
            ($0 as? ToastBannerView)?.dismissTask?.cancel()
            $0.removeFromSuperview()
        }
        let toast = ToastBannerView(message: message)
        toast.translatesAutoresizingMaskIntoConstraints = false
        host.addSubview(toast)
        let safe = host.safeAreaLayoutGuide
        NSLayoutConstraint.activate([
            toast.centerXAnchor.constraint(equalTo: host.centerXAnchor),
            toast.leadingAnchor.constraint(greaterThanOrEqualTo: safe.leadingAnchor, constant: DGMobile.gutter),
            toast.trailingAnchor.constraint(lessThanOrEqualTo: safe.trailingAnchor, constant: -DGMobile.gutter),
            toast.bottomAnchor.constraint(equalTo: safe.bottomAnchor, constant: -DGSpace.s4),
        ])
        if UIAccessibility.isReduceMotionEnabled {
            toast.alpha = 1
        } else {
            toast.alpha = 0
            toast.transform = CGAffineTransform(translationX: 0, y: 8)
            UIView.animate(withDuration: DGMotion.base.duration, delay: 0, options: [.curveEaseOut, .allowUserInteraction]) {
                toast.alpha = 1
                toast.transform = .identity
            }
        }
        UIAccessibility.post(notification: .announcement, argument: message)
        toast.dismissTask = Task { @MainActor [weak toast] in
            try? await Task.sleep(nanoseconds: UInt64(duration * 1_000_000_000))
            guard !Task.isCancelled, let toast else { return }
            if UIAccessibility.isReduceMotionEnabled {
                toast.removeFromSuperview()
            } else {
                UIView.animate(withDuration: DGMotion.base.duration, animations: {
                    toast.alpha = 0
                }, completion: { _ in
                    toast.removeFromSuperview()
                })
            }
        }
    }
}

/// Layout-preserving loading skeleton for initial call history loads.
/// Matches `DGMobile.row` height and respects `UIAccessibility.isReduceMotionEnabled`.
@MainActor
public final class HistorySkeletonView: UIView {
    private var placeholders: [UIView] = []
    private nonisolated(unsafe) var reduceMotionObserver: NSObjectProtocol?

    public init(rowCount: Int = 6) {
        super.init(frame: .zero)
        backgroundColor = DGLiquidPalette.canvas
        let stack = UIStackView()
        stack.axis = .vertical
        stack.spacing = 0
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor),
            stack.topAnchor.constraint(equalTo: safeAreaLayoutGuide.topAnchor),
        ])
        for index in 0..<rowCount {
            stack.addArrangedSubview(makeRow(index: index))
        }
        isAccessibilityElement = true
        accessibilityTraits = .staticText
        accessibilityLabel = L("Loading call history…")
        reduceMotionObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceMotionStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateAnimation() }
        }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let reduceMotionObserver { NotificationCenter.default.removeObserver(reduceMotionObserver) }
    }

    public override func didMoveToWindow() {
        super.didMoveToWindow()
        updateAnimation()
    }

    private func makeRow(index: Int) -> UIView {
        let container = UIView()
        container.backgroundColor = DGLiquidPalette.card
        let icon = UIView()
        icon.backgroundColor = DGLiquidPalette.controlFill
        icon.layer.cornerRadius = 19
        icon.translatesAutoresizingMaskIntoConstraints = false

        let titleBar = UIView()
        titleBar.backgroundColor = DGLiquidPalette.controlFill
        titleBar.layer.cornerRadius = DGRadius.sm
        titleBar.translatesAutoresizingMaskIntoConstraints = false

        let subtitleBar = UIView()
        subtitleBar.backgroundColor = DGLiquidPalette.controlFill
        subtitleBar.layer.cornerRadius = DGRadius.sm
        subtitleBar.translatesAutoresizingMaskIntoConstraints = false

        let durationBar = UIView()
        durationBar.backgroundColor = DGLiquidPalette.controlFill
        durationBar.layer.cornerRadius = DGRadius.sm
        durationBar.translatesAutoresizingMaskIntoConstraints = false

        let separator = UIView()
        separator.backgroundColor = DGLiquidPalette.hairline
        separator.translatesAutoresizingMaskIntoConstraints = false

        placeholders.append(contentsOf: [icon, titleBar, subtitleBar, durationBar])

        container.addSubview(icon)
        container.addSubview(titleBar)
        container.addSubview(subtitleBar)
        container.addSubview(durationBar)
        container.addSubview(separator)

        let titleMultiplier: CGFloat = index.isMultiple(of: 2) ? 0.50 : 0.38
        let subtitleMultiplier: CGFloat = index.isMultiple(of: 2) ? 0.65 : 0.52
        NSLayoutConstraint.activate([
            container.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.row + 16),
            icon.leadingAnchor.constraint(equalTo: container.layoutMarginsGuide.leadingAnchor),
            icon.centerYAnchor.constraint(equalTo: container.centerYAnchor),
            icon.widthAnchor.constraint(equalToConstant: 38),
            icon.heightAnchor.constraint(equalToConstant: 38),

            titleBar.leadingAnchor.constraint(equalTo: icon.trailingAnchor, constant: DGSpace.s3),
            titleBar.topAnchor.constraint(equalTo: container.topAnchor, constant: DGSpace.s4),
            titleBar.heightAnchor.constraint(equalToConstant: 14),
            titleBar.widthAnchor.constraint(equalTo: container.widthAnchor, multiplier: titleMultiplier),

            subtitleBar.leadingAnchor.constraint(equalTo: titleBar.leadingAnchor),
            subtitleBar.topAnchor.constraint(equalTo: titleBar.bottomAnchor, constant: DGSpace.s2),
            subtitleBar.bottomAnchor.constraint(lessThanOrEqualTo: container.bottomAnchor, constant: -DGSpace.s4),
            subtitleBar.heightAnchor.constraint(equalToConstant: 11),
            subtitleBar.widthAnchor.constraint(equalTo: container.widthAnchor, multiplier: subtitleMultiplier),

            durationBar.trailingAnchor.constraint(equalTo: container.layoutMarginsGuide.trailingAnchor),
            durationBar.centerYAnchor.constraint(equalTo: container.centerYAnchor),
            durationBar.widthAnchor.constraint(equalToConstant: 40),
            durationBar.heightAnchor.constraint(equalToConstant: 12),

            separator.leadingAnchor.constraint(equalTo: titleBar.leadingAnchor),
            separator.trailingAnchor.constraint(equalTo: container.trailingAnchor),
            separator.bottomAnchor.constraint(equalTo: container.bottomAnchor),
            separator.heightAnchor.constraint(equalToConstant: 0.5),
        ])
        return container
    }

    private func updateAnimation() {
        for v in placeholders {
            v.layer.removeAnimation(forKey: "skeletonPulse")
            if window == nil || UIAccessibility.isReduceMotionEnabled {
                v.alpha = 0.65
            } else {
                v.alpha = 1
                let anim = CABasicAnimation(keyPath: "opacity")
                anim.fromValue = 0.35
                anim.toValue = 0.85
                anim.duration = 0.9
                anim.autoreverses = true
                anim.repeatCount = .infinity
                anim.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
                v.layer.add(anim, forKey: "skeletonPulse")
            }
        }
    }
}

/// Shared actionable empty state view: icon, title, optional body explanation, and optional inline action buttons.
@MainActor
public final class EmptyStateView: UIView {
    public struct Action {
        public let title: String
        public let primary: Bool
        public let enabled: Bool
        public let handler: @MainActor () -> Void

        public init(title: String, primary: Bool = false, enabled: Bool = true, handler: @escaping @MainActor () -> Void) {
            self.title = title
            self.primary = primary
            self.enabled = enabled
            self.handler = handler
        }
    }

    private let iconContainer = UIView()
    private let iconView = UIImageView()
    private let titleLabel = UILabel.dg(.title, color: DGLiquidPalette.inkPrimary)
    private let bodyLabel = UILabel.dg(.body, color: DGLiquidPalette.inkSecondary)
    private let actionsStack = UIStackView()

    public init() {
        super.init(frame: .zero)
        iconContainer.backgroundColor = DGLiquidPalette.controlFill
        iconContainer.layer.cornerRadius = 32
        iconContainer.translatesAutoresizingMaskIntoConstraints = false
        iconView.tintColor = DGLiquidPalette.inkSecondary
        iconView.contentMode = .scaleAspectFit
        iconView.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: 28, weight: .regular)
        iconView.translatesAutoresizingMaskIntoConstraints = false
        iconContainer.addSubview(iconView)
        NSLayoutConstraint.activate([
            iconContainer.widthAnchor.constraint(equalToConstant: 64),
            iconContainer.heightAnchor.constraint(equalToConstant: 64),
            iconView.centerXAnchor.constraint(equalTo: iconContainer.centerXAnchor),
            iconView.centerYAnchor.constraint(equalTo: iconContainer.centerYAnchor),
        ])

        titleLabel.textAlignment = .center
        bodyLabel.textAlignment = .center

        actionsStack.axis = .horizontal
        actionsStack.spacing = DGSpace.s3
        actionsStack.alignment = .center
        actionsStack.distribution = .fill
        actionsStack.dgAdaptAxisForDynamicType(normalAlignment: .center, accessibilityAlignment: .fill)

        let stack = UIStackView(arrangedSubviews: [iconContainer, titleLabel, bodyLabel, actionsStack])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = DGSpace.s2
        stack.setCustomSpacing(DGSpace.s4, after: iconContainer)
        stack.setCustomSpacing(DGSpace.s5, after: bodyLabel)
        stack.translatesAutoresizingMaskIntoConstraints = false

        let scroll = UIScrollView()
        scroll.alwaysBounceVertical = false
        scroll.translatesAutoresizingMaskIntoConstraints = false
        addSubview(scroll)
        scroll.pin(to: self)

        let container = UIView()
        container.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(container)
        container.addSubview(stack)
        NSLayoutConstraint.activate([
            container.leadingAnchor.constraint(equalTo: scroll.contentLayoutGuide.leadingAnchor),
            container.trailingAnchor.constraint(equalTo: scroll.contentLayoutGuide.trailingAnchor),
            container.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor),
            container.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor),
            container.widthAnchor.constraint(equalTo: scroll.frameLayoutGuide.widthAnchor),
            container.heightAnchor.constraint(greaterThanOrEqualTo: scroll.frameLayoutGuide.heightAnchor),

            stack.leadingAnchor.constraint(greaterThanOrEqualTo: container.layoutMarginsGuide.leadingAnchor, constant: DGSpace.s4),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: container.layoutMarginsGuide.trailingAnchor, constant: -DGSpace.s4),
            stack.topAnchor.constraint(greaterThanOrEqualTo: container.topAnchor, constant: DGSpace.s4),
            stack.bottomAnchor.constraint(lessThanOrEqualTo: container.bottomAnchor, constant: -DGSpace.s4),
            stack.centerXAnchor.constraint(equalTo: container.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: container.centerYAnchor).withPriority(.defaultHigh),
        ])
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public func apply(symbol: String, title: String, body: String? = nil, actions: [Action] = []) {
        iconView.image = UIImage(systemName: symbol)
        titleLabel.text = title
        bodyLabel.text = body
        bodyLabel.isHidden = body?.isEmpty ?? true
        actionsStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for action in actions {
            var cfg = action.primary ? UIButton.Configuration.filled() : UIButton.Configuration.bordered()
            cfg.title = action.title
            cfg.cornerStyle = .capsule
            if action.primary {
                cfg.baseBackgroundColor = DGLiquidPalette.accent
                cfg.baseForegroundColor = DGLiquidPalette.onAccent
            } else {
                cfg.baseForegroundColor = DGLiquidPalette.accent
            }
            let button = UIButton(configuration: cfg, primaryAction: UIAction { _ in
                MainActor.assumeIsolated { action.handler() }
            })
            button.isEnabled = action.enabled
            button.titleLabel?.adjustsFontForContentSizeCategory = true
            button.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            actionsStack.addArrangedSubview(button)
        }
        actionsStack.isHidden = actions.isEmpty
    }
}

extension NSLayoutConstraint {
    public func withPriority(_ priority: UILayoutPriority) -> NSLayoutConstraint {
        self.priority = priority
        return self
    }
}

/// A vertical `UIStackView` inside a `UIScrollView` constrained to `contentLayoutGuide` and `readableContentGuide`,
/// matching the Keypad screen pattern so views scroll vertically without clipping or horizontal overflow at
/// accessibility Dynamic Type sizes.
@MainActor
public final class DGVerticalScrollStack: UIScrollView {
    public let stack = UIStackView()
    private var keyboardBottomConstraint: NSLayoutConstraint?
    private var detachedBottomConstraint: NSLayoutConstraint?

    public init(spacing: CGFloat = DGSpace.s2) {
        super.init(frame: .zero)
        alwaysBounceVertical = true
        keyboardDismissMode = .onDrag
        stack.axis = .vertical
        stack.alignment = .fill
        stack.spacing = spacing
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public override func didMoveToWindow() {
        super.didMoveToWindow()
        updateBottomConstraint()
    }

    private func updateBottomConstraint() {
        let inWindow = window != nil
        detachedBottomConstraint?.isActive = !inWindow
        keyboardBottomConstraint?.isActive = inWindow
    }

    /// Embeds this scroll view in `container` and pins `stack` to `contentLayoutGuide` vertically and
    /// `container.readableContentGuide` horizontally (optionally capped at `maxWidth`).
    public func attach(
        to container: UIView,
        topInset: CGFloat = DGSpace.s3,
        bottomInset: CGFloat = DGSpace.s3,
        maxWidth: CGFloat? = nil,
        fillSafeAreaHeight: Bool = false
    ) {
        container.addSubview(self)
        translatesAutoresizingMaskIntoConstraints = false
        let guide = contentLayoutGuide
        let readable = container.readableContentGuide
        keyboardBottomConstraint = bottomAnchor.constraint(equalTo: container.keyboardLayoutGuide.topAnchor)
        detachedBottomConstraint = bottomAnchor.constraint(equalTo: container.bottomAnchor)
        var constraints: [NSLayoutConstraint] = [
            leadingAnchor.constraint(equalTo: container.leadingAnchor),
            trailingAnchor.constraint(equalTo: container.trailingAnchor),
            topAnchor.constraint(equalTo: container.topAnchor),
            guide.widthAnchor.constraint(equalTo: frameLayoutGuide.widthAnchor),
            stack.topAnchor.constraint(equalTo: guide.topAnchor, constant: topInset),
            stack.bottomAnchor.constraint(equalTo: guide.bottomAnchor, constant: -bottomInset),
        ]
        if let maxWidth {
            constraints += [
                stack.leadingAnchor.constraint(greaterThanOrEqualTo: readable.leadingAnchor),
                stack.trailingAnchor.constraint(lessThanOrEqualTo: readable.trailingAnchor),
                stack.centerXAnchor.constraint(equalTo: container.centerXAnchor),
                stack.widthAnchor.constraint(lessThanOrEqualToConstant: maxWidth),
                stack.widthAnchor.constraint(equalTo: readable.widthAnchor).withPriority(.defaultHigh),
            ]
        } else {
            constraints += [
                stack.leadingAnchor.constraint(equalTo: readable.leadingAnchor),
                stack.trailingAnchor.constraint(equalTo: readable.trailingAnchor),
            ]
        }
        if fillSafeAreaHeight {
            constraints.append(
                stack.heightAnchor.constraint(
                    greaterThanOrEqualTo: container.safeAreaLayoutGuide.heightAnchor,
                    constant: -(topInset + bottomInset)
                )
            )
        }
        NSLayoutConstraint.activate(constraints)
        updateBottomConstraint()
    }
}

extension UIStackView {
    /// Adapts this stack's axis between `.horizontal` (default Dynamic Type) and `.vertical` (accessibility Dynamic Type)
    /// using `registerForTraitChanges([UITraitPreferredContentSizeCategory.self])` (WCAG 2.2 G142 / G179).
    @MainActor
    @discardableResult
    public func dgAdaptAxisForDynamicType(
        normalAlignment: UIStackView.Alignment = .center,
        accessibilityAlignment: UIStackView.Alignment = .fill,
        onChange: (@MainActor (Bool) -> Void)? = nil
    ) -> UITraitChangeRegistration {
        let apply: @MainActor (UIStackView, UITraitCollection) -> Void = { stack, traits in
            let isAccessibility = traits.preferredContentSizeCategory.isAccessibilityCategory
            stack.axis = isAccessibility ? .vertical : .horizontal
            stack.alignment = isAccessibility ? accessibilityAlignment : normalAlignment
            onChange?(isAccessibility)
        }
        apply(self, traitCollection)
        return registerForTraitChanges([UITraitPreferredContentSizeCategory.self]) { (self: UIStackView, _: UITraitCollection) in
            apply(self, self.traitCollection)
        }
    }
}
