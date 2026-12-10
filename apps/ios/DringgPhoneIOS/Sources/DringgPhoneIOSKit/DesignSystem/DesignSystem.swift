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

/// Fill of controls and pad keys: generated warm-neutral `surface-sunken` in light (`#F5F5F4`) and
/// `surface-raised` in dark (`#1A1A1A`) so controls stay cleanly separated from `bg`.
public enum DGControl {
    public static let fill = ColorToken(
        "control-fill",
        light: DGColor.surfaceSunken.light,
        dark: DGColor.surfaceRaised.dark,
        highContrastLight: DGColor.surfaceSunken.highContrastLight,
        highContrastDark: DGColor.surfaceRaised.highContrastDark
    )
    /// Neutral swipe-action fill behind UIKit's fixed white `UIContextualAction` label (`state-ended` in light, `border-strong`
    /// in dark so white text meets WCAG AA 4.5:1 and the action remains distinct from `surface`).
    public static let neutralSwipeFill = ColorToken(
        "control-neutral-swipe-fill",
        light: DGColor.stateEnded.light,
        dark: DGColor.borderStrong.dark,
        highContrastLight: DGColor.stateEnded.highContrastLight,
        highContrastDark: DGColor.borderStrong.highContrastDark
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
        let l = UILabel()
        l.font = DGFont.font(style)
        l.adjustsFontForContentSizeCategory = true
        l.textColor = .dg(color)
        l.numberOfLines = lines
        return l
    }

    /// An uppercase section heading scaled with Dynamic Type and marked with the `.header` accessibility trait.
    public static func dgSectionHeading(_ title: String) -> UILabel {
        let l = UILabel.dg(.label, color: DGColor.textSecondary)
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
        let color = UIColor.dg(s.color)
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

/// A non-modal notice (spec "Banners"): icon + text (+ detail) + optional buttons, in the colour of its kind.
public final class NoticeView: UIView {
    public enum Kind { case info, ok, warn, error }
    private let icon = UIImageView()
    private let title = UILabel.dg(.body)
    private let detail = UILabel.dg(.caption, color: DGColor.textSecondary)
    private let buttons = UIStackView()
    private var handlers: [UIAction] = []
    private let announcer = StatusAnnouncer()
    private var currentAnnouncement: (text: String, priority: StatusAnnouncer.Priority)?
    private static let announcementKey = "notice"

    /// Opt-in VoiceOver announcement when the notice text changes while visible in a window.
    public var announcesChanges = false

    public override var isHidden: Bool {
        didSet {
            if isHidden {
                announcer.reset(key: Self.announcementKey)
            } else {
                announceIfNeeded()
            }
        }
    }

    public init() {
        super.init(frame: .zero)
        backgroundColor = .dg(DGColor.surface)
        layer.cornerRadius = DGRadius.lg
        layer.borderWidth = 1
        layer.borderColor = UIColor.dg(DGColor.borderStrong).resolvedColor(with: traitCollection).cgColor
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .body)
        icon.setContentHuggingPriority(.required, for: .horizontal)
        icon.setContentCompressionResistancePriority(.required, for: .horizontal)
        let texts = UIStackView(arrangedSubviews: [title, detail, buttons])
        texts.axis = .vertical
        texts.spacing = DGSpace.s1
        buttons.axis = .horizontal
        buttons.spacing = DGSpace.s4
        buttons.alignment = .leading
        let row = UIStackView(arrangedSubviews: [icon, texts])
        row.axis = .horizontal
        row.alignment = .firstBaseline
        row.spacing = DGSpace.s2
        row.translatesAutoresizingMaskIntoConstraints = false
        addSubview(row)
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: leadingAnchor, constant: DGSpace.s3),
            row.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -DGSpace.s3),
            row.topAnchor.constraint(equalTo: topAnchor, constant: DGSpace.s2),
            row.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -DGSpace.s2),
        ])
        shouldGroupAccessibilityChildren = true
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: NoticeView, _: UITraitCollection) in
            self.layer.borderColor = UIColor.dg(DGColor.borderStrong).resolvedColor(with: self.traitCollection).cgColor
        }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    /// `actions`: (title, handler) shown as plain buttons (at least 44 pt tall).
    public func apply(kind: Kind, text: String, detail: String? = nil, symbol: String? = nil,
                      actions: [(String, @MainActor () -> Void)] = []) {
        let token: ColorToken
        let defaultSymbol: String
        switch kind {
        case .info: token = DGColor.textSecondary; defaultSymbol = "info.circle"
        case .ok: token = DGColor.stateOk; defaultSymbol = "checkmark.circle.fill"
        case .warn: token = DGColor.stateWarn; defaultSymbol = "exclamationmark.triangle.fill"
        case .error: token = DGColor.stateError; defaultSymbol = "exclamationmark.octagon.fill"
        }
        icon.image = UIImage(systemName: symbol ?? defaultSymbol)
        icon.tintColor = .dg(token)
        title.text = text
        title.textColor = kind == .error ? .dg(DGColor.stateError) : .dg(DGColor.text)
        self.detail.text = detail
        self.detail.isHidden = detail?.isEmpty ?? true
        buttons.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for (t, h) in actions {
            let b = UIButton(configuration: .plain(), primaryAction: UIAction(title: t) { _ in MainActor.assumeIsolated { h() } })
            b.configuration?.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 0, bottom: 0, trailing: 0)
            b.titleLabel?.adjustsFontForContentSizeCategory = true
            b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.tintColor = .dg(DGColor.accent)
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
    public let circle = UIView()
    private let icon = UIImageView()
    private let caption = UILabel.dg(.caption, color: DGColor.text)
    private var diameter: NSLayoutConstraint!
    public var fill: ColorToken = DGControl.fill { didSet { update() } }
    public var iconColor: ColorToken = DGColor.text { didSet { update() } }
    /// Selected (toggle on) = accent fill.
    public override var isSelected: Bool { didSet { update() } }
    public override var isEnabled: Bool { didSet { update() } }
    public override var isHighlighted: Bool { didSet { circle.alpha = isHighlighted ? 0.7 : 1 } }

    public init(symbol: String, title: String?, size: CGFloat = 64) {
        super.init(frame: .zero)
        circle.isUserInteractionEnabled = false
        circle.translatesAutoresizingMaskIntoConstraints = false
        icon.translatesAutoresizingMaskIntoConstraints = false
        icon.contentMode = .scaleAspectFit
        icon.image = UIImage(systemName: symbol)
        icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(pointSize: DGMobile.callControlIcon, weight: .regular)
        caption.text = title
        caption.textAlignment = .center
        caption.isHidden = title == nil
        caption.translatesAutoresizingMaskIntoConstraints = false
        addSubview(circle); circle.addSubview(icon); addSubview(caption)
        diameter = circle.widthAnchor.constraint(equalToConstant: size)
        NSLayoutConstraint.activate([
            diameter, circle.heightAnchor.constraint(equalTo: circle.widthAnchor),
            circle.topAnchor.constraint(equalTo: topAnchor), circle.centerXAnchor.constraint(equalTo: centerXAnchor),
            circle.leadingAnchor.constraint(greaterThanOrEqualTo: leadingAnchor),
            icon.centerXAnchor.constraint(equalTo: circle.centerXAnchor), icon.centerYAnchor.constraint(equalTo: circle.centerYAnchor),
            caption.topAnchor.constraint(equalTo: circle.bottomAnchor, constant: DGSpace.s1),
            caption.leadingAnchor.constraint(equalTo: leadingAnchor), caption.trailingAnchor.constraint(equalTo: trailingAnchor),
            caption.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        circle.layer.cornerRadius = size / 2
        circle.layer.borderWidth = 1
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: CircleButton, _: UITraitCollection) in self.update() }
        isAccessibilityElement = true
        accessibilityTraits = .button
        accessibilityLabel = title
        update()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    public func setSymbol(_ name: String) { icon.image = UIImage(systemName: name) }
    public func setTitle(_ t: String) { caption.text = t; accessibilityLabel = t }

    private func update() {
        let bg = isSelected ? DGColor.accent : fill
        let fg = isSelected ? DGColor.onAccent : iconColor
        circle.backgroundColor = .dg(bg)
        circle.layer.borderColor = (fill == DGControl.fill && !isSelected ? UIColor.dg(DGColor.borderStrong) : UIColor.clear)
            .resolvedColor(with: traitCollection).cgColor
        icon.tintColor = .dg(fg)
        alpha = isEnabled ? 1 : 0.4
        caption.textColor = .dg(isEnabled ? DGColor.text : DGColor.textTertiary)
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
