import DringgAppCore
import DringgKit
import UIKit

/// One key of a 3x4 pad: Look 1 circular translucent key (76 pt diameter target) with optical digit and tracked letters.
@MainActor
final class DialKeyButton: UIControl {
    let digit: Character
    private let letters: String
    private let digitLabel = UILabel()
    private let lettersLabel = UILabel()
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?
    var darkStage: Bool = false {
        didSet { updateAppearance() }
    }
    var supportsLongZero: Bool = false {
        didSet { updateZeroHint() }
    }

    init(digit: Character, letters: String, darkStage: Bool = false, supportsLongZero: Bool = false) {
        self.digit = digit
        self.letters = letters
        self.darkStage = darkStage
        self.supportsLongZero = supportsLongZero
        super.init(frame: .zero)
        clipsToBounds = true
        digitLabel.text = String(digit)
        let digitSize: CGFloat = (digit == "*" || digit == "#") ? 28 : 32
        digitLabel.font = UIFontMetrics(forTextStyle: .largeTitle).scaledFont(
            for: UIFont.monospacedDigitSystemFont(ofSize: digitSize, weight: .regular),
            maximumPointSize: 38
        )
        digitLabel.adjustsFontForContentSizeCategory = true
        digitLabel.textAlignment = .center

        let lettersFont = UIFontMetrics(forTextStyle: .caption2).scaledFont(
            for: UIFont.systemFont(ofSize: 10, weight: .semibold),
            maximumPointSize: 13
        )
        lettersLabel.font = lettersFont
        lettersLabel.adjustsFontForContentSizeCategory = true
        lettersLabel.textAlignment = .center
        if !letters.isEmpty {
            lettersLabel.attributedText = NSAttributedString(
                string: letters,
                attributes: [.kern: 1.2]
            )
        } else {
            lettersLabel.text = " "
        }

        let stack = UIStackView(arrangedSubviews: [digitLabel, lettersLabel])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 0
        stack.isUserInteractionEnabled = false
        addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: centerYAnchor),
            stack.topAnchor.constraint(greaterThanOrEqualTo: topAnchor, constant: 4),
            stack.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor, constant: -4),
            heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.dialKeyMinimum.height),
            heightAnchor.constraint(equalTo: widthAnchor).withPriority(.defaultHigh),
            widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.dialKeyMinimum.width),
        ])
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: DialKeyButton, _: UITraitCollection) in
            self.updateAppearance()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateAppearance() }
        }
        updateAppearance()
        isAccessibilityElement = true
        accessibilityTraits = [.keyboardKey]
        accessibilityLabel = DialInput.accessibilityLabel(digit: digit, letters: letters)
        updateZeroHint()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    private func updateZeroHint() {
        guard digit == "0" else { return }
        lettersLabel.text = supportsLongZero ? "+" : " "
        accessibilityHint = supportsLongZero ? L("Touch and hold to type plus.") : nil
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        layer.cornerRadius = min(bounds.width, bounds.height) / 2
    }

    override var isHighlighted: Bool {
        didSet {
            guard isHighlighted != oldValue else { return }
            updateAppearance()
            let targetTransform = isHighlighted && !UIAccessibility.isReduceMotionEnabled
                ? CGAffineTransform(scaleX: 0.94, y: 0.94)
                : .identity
            if UIAccessibility.isReduceMotionEnabled {
                transform = targetTransform
            } else {
                UIView.animate(
                    withDuration: isHighlighted ? 0.08 : 0.22,
                    delay: 0,
                    usingSpringWithDamping: 0.78,
                    initialSpringVelocity: 0.4,
                    options: [.allowUserInteraction, .beginFromCurrentState]
                ) {
                    self.transform = targetTransform
                }
            }
        }
    }

    private func updateAppearance() {
        let highContrast = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        if darkStage {
            if reduceTransparency {
                backgroundColor = isHighlighted
                    ? DGLiquidPalette.color(0x3E4656)
                    : (highContrast ? DGLiquidPalette.stageGlassOpaqueHighContrast : DGLiquidPalette.stageGlassOpaque)
            } else {
                backgroundColor = isHighlighted
                    ? UIColor.white.withAlphaComponent(0.30)
                    : (highContrast ? DGLiquidPalette.stageGlassFillHighContrast : DGLiquidPalette.stageGlassFill)
            }
            layer.borderWidth = highContrast ? 1 : 0.5
            layer.borderColor = UIColor.white.withAlphaComponent(highContrast ? 0.45 : 0.20).cgColor
            digitLabel.textColor = DGLiquidPalette.stageInkPrimary
            lettersLabel.textColor = DGLiquidPalette.stageInkSecondary
        } else {
            backgroundColor = isHighlighted ? DGLiquidPalette.controlFillPressed : DGLiquidPalette.controlFill
            layer.borderWidth = highContrast ? 1 : 0
            layer.borderColor = DGLiquidPalette.highContrastBorder.resolvedColor(with: traitCollection).cgColor
            digitLabel.textColor = DGLiquidPalette.inkPrimary
            lettersLabel.textColor = DGLiquidPalette.inkSecondary
        }
    }
}

/// The 12-key grid. `onKey` gets every key; `onLongZero` the long press on 0 (+).
@MainActor
final class DialPadView: UIStackView {
    var onKey: ((Character) -> Void)?
    var onLongZero: (() -> Void)? {
        didSet { updateLongZeroAvailability() }
    }
    private var keyButtons: [DialKeyButton] = []
    private var zeroButton: DialKeyButton?
    private var zeroLongPress: UILongPressGestureRecognizer?
    private var isDarkStage: Bool

    init(darkStage: Bool = false) {
        self.isDarkStage = darkStage
        super.init(frame: .zero)
        axis = .vertical
        spacing = 14
        distribution = .fillEqually
        let keys = DialInput.keys
        for row in 0..<4 {
            let h = UIStackView()
            h.axis = .horizontal
            h.spacing = 20
            h.distribution = .fillEqually
            for col in 0..<3 {
                let k = keys[row * 3 + col]
                let b = DialKeyButton(digit: k.digit, letters: k.letters, darkStage: darkStage, supportsLongZero: false)
                b.addAction(UIAction { [weak self] _ in
                    DGHaptics.digitTap()
                    self?.onKey?(k.digit)
                }, for: .touchUpInside)
                if k.digit == "0" {
                    let lp = UILongPressGestureRecognizer(target: self, action: #selector(longZero(_:)))
                    lp.cancelsTouchesInView = true
                    lp.isEnabled = false
                    b.addGestureRecognizer(lp)
                    zeroButton = b
                    zeroLongPress = lp
                }
                keyButtons.append(b)
                h.addArrangedSubview(b)
            }
            addArrangedSubview(h)
        }
        updateLongZeroAvailability()
    }
    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func setDarkStage(_ darkStage: Bool) {
        isDarkStage = darkStage
        for b in keyButtons { b.darkStage = darkStage }
        updateLongZeroAvailability()
    }

    private func updateLongZeroAvailability() {
        let enabled = !isDarkStage && onLongZero != nil
        zeroLongPress?.isEnabled = enabled
        zeroButton?.supportsLongZero = enabled
    }

    @objc private func longZero(_ g: UILongPressGestureRecognizer) {
        guard g.state == .began else { return }
        DGHaptics.digitTap(intensity: 1.0)
        onLongZero?()
    }
}

/// Keypad tab: account status, account picker (several registered accounts), number field (paste supported, no software
/// keyboard), 12-key pad, Call button with its disabled reason. Dial rules are the shared `DialPadModel`/`DialInput`; the call
/// itself goes through CallKit (`AppEnvironment.placeCall`).
@MainActor
final class KeypadViewController: UIViewController {
    private let env: AppEnvironment
    private let accountPanel: AccountStatusPanel
    private let micNotice = NoticeView()
    private let fromButton = UIButton(type: .system)
    private let masterNotice = MasterDeviceNoticeView()
    private let field = UITextField()
    private let keyboardButton = UIButton(type: .system)
    private let backspace = UIButton(type: .system)
    private let errorLabel = UILabel.dg(.caption, color: DGLiquidPalette.missedText)
    private let pad = DialPadView()
    private let callButton = CircleButton(
        symbol: "phone.fill",
        title: nil,
        size: 74,
        style: .actionSolid(fill: DGLiquidPalette.callGreen, icon: DGLiquidPalette.onCallGreen, glow: DGLiquidPalette.callGreen)
    )
    private let reasonLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private var observation: ObservationLoop?
    private let announcer = StatusAnnouncer()
    private var usingSystemKeyboard = false
    /// 3 x 76 pt circular keys + 2 x 20 pt gaps = 268 pt (matches Cupertino thumb reach).
    static let padMaxWidth: CGFloat = 276
    private var placing = false { didSet { render() } }
    private var callError: PresentableError? { didSet { render() } }

    init(env: AppEnvironment) {
        self.env = env
        accountPanel = AccountStatusPanel(env: env)
        super.init(nibName: nil, bundle: nil)
        title = L("Phone")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        navigationItem.largeTitleDisplayMode = .never

        var fromCfg = UIButton.Configuration.filled()
        fromCfg.baseBackgroundColor = DGLiquidPalette.card
        fromCfg.baseForegroundColor = DGLiquidPalette.inkPrimary
        fromCfg.cornerStyle = .capsule
        fromCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 12, bottom: 6, trailing: 12)
        fromCfg.image = UIImage(systemName: "chevron.up.chevron.down")
        fromCfg.imagePlacement = .trailing
        fromCfg.imagePadding = DGSpace.s1
        fromCfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold)
        fromCfg.titleLineBreakMode = .byTruncatingMiddle
        fromButton.configuration = fromCfg
        fromButton.showsMenuAsPrimaryAction = true
        fromButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        let fromWrap = UIStackView(arrangedSubviews: [fromButton])
        fromWrap.axis = .vertical
        fromWrap.alignment = .center

        field.font = UIFontMetrics(forTextStyle: .largeTitle).scaledFont(
            for: UIFont.monospacedDigitSystemFont(ofSize: 34, weight: .regular)
        )
        field.adjustsFontForContentSizeCategory = true
        field.adjustsFontSizeToFitWidth = true
        field.minimumFontSize = 18
        field.textAlignment = .center
        field.textColor = DGLiquidPalette.inkPrimary
        field.tintColor = DGLiquidPalette.accent
        field.inputView = UIView()   // the pad is the default keyboard; keyboard button switches to system keyboard
        field.keyboardType = .emailAddress
        field.returnKeyType = .done
        field.autocorrectionType = .no
        field.autocapitalizationType = .none
        field.spellCheckingType = .no
        field.accessibilityLabel = L("Number or address")
        field.attributedPlaceholder = NSAttributedString(string: L("Number or address"), attributes: [
            .foregroundColor: DGLiquidPalette.inkTertiary, .font: DGFont.font(.body)])
        field.addAction(UIAction { [weak self] _ in self?.fieldChanged() }, for: .editingChanged)
        field.addAction(UIAction { [weak self] _ in self?.setSystemKeyboard(false) }, for: .editingDidEndOnExit)
        field.addAction(UIAction { [weak self] _ in
            guard let self, self.usingSystemKeyboard else { return }
            self.setSystemKeyboard(false)
        }, for: .editingDidEnd)
        field.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true

        keyboardButton.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.setSystemKeyboard(!self.usingSystemKeyboard)
        }, for: .touchUpInside)
        NSLayoutConstraint.activate([
            keyboardButton.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
            keyboardButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
        ])
        updateKeyboardButton()

        var backCfg = UIButton.Configuration.plain()
        backCfg.image = UIImage(systemName: "delete.left")
        backCfg.baseForegroundColor = DGLiquidPalette.inkSecondary
        backCfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(pointSize: 22, weight: .regular)
        backspace.configuration = backCfg
        backspace.accessibilityLabel = L("Delete")
        backspace.accessibilityHint = L("Touch and hold to clear the number.")
        backspace.addAction(UIAction { [weak self] _ in
            DGHaptics.digitTap(intensity: 0.45)
            self?.callError = nil
            self?.env.dial.backspace()
        }, for: .touchUpInside)
        backspace.addGestureRecognizer(UILongPressGestureRecognizer(target: self, action: #selector(clearAll(_:))))
        NSLayoutConstraint.activate([
            backspace.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
            backspace.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
        ])

        pad.onKey = { [weak self] k in
            guard let self else { return }
            self.callError = nil
            Task { await self.env.dial.press(k) }
        }
        pad.onLongZero = { [weak self] in
            self?.callError = nil
            self?.env.dial.longPressZero()
        }

        callButton.accessibilityLabel = L("Call")
        callButton.addAction(UIAction { [weak self] _ in
            DGHaptics.callAction()
            self?.call()
        }, for: .touchUpInside)
        reasonLabel.textAlignment = .center
        reasonLabel.textColor = DGLiquidPalette.inkSecondary
        errorLabel.textAlignment = .center
        errorLabel.textColor = DGLiquidPalette.missedText
        micNotice.announcesChanges = true

        // One-handed reach: status and notices stay at the top, while the number, pad and Call cluster sit at the bottom
        // (a flexible spacer takes the slack, as in the system Phone app). The Call button sits dead-center under 0 with
        // backspace aligned symmetrically in the right column under #.
        let padWrap = UIView()
        padWrap.addSubview(pad)
        pad.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            pad.topAnchor.constraint(equalTo: padWrap.topAnchor),
            pad.bottomAnchor.constraint(equalTo: padWrap.bottomAnchor),
            pad.centerXAnchor.constraint(equalTo: padWrap.centerXAnchor),
            pad.leadingAnchor.constraint(greaterThanOrEqualTo: padWrap.leadingAnchor),
            pad.widthAnchor.constraint(lessThanOrEqualToConstant: Self.padMaxWidth),
            pad.widthAnchor.constraint(equalTo: padWrap.widthAnchor).withPriority(.defaultHigh),
        ])

        let leftKeyWrap = UIView()
        leftKeyWrap.addSubview(keyboardButton)
        keyboardButton.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            keyboardButton.centerXAnchor.constraint(equalTo: leftKeyWrap.centerXAnchor),
            keyboardButton.centerYAnchor.constraint(equalTo: leftKeyWrap.centerYAnchor),
        ])
        let centerCallWrap = UIView()
        centerCallWrap.addSubview(callButton)
        callButton.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            callButton.centerXAnchor.constraint(equalTo: centerCallWrap.centerXAnchor),
            callButton.topAnchor.constraint(equalTo: centerCallWrap.topAnchor),
            callButton.bottomAnchor.constraint(equalTo: centerCallWrap.bottomAnchor),
        ])
        let rightBackWrap = UIView()
        rightBackWrap.addSubview(backspace)
        backspace.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            backspace.centerXAnchor.constraint(equalTo: rightBackWrap.centerXAnchor),
            backspace.centerYAnchor.constraint(equalTo: rightBackWrap.centerYAnchor),
        ])
        let bottomCluster = UIStackView(arrangedSubviews: [leftKeyWrap, centerCallWrap, rightBackWrap])
        bottomCluster.axis = .horizontal
        bottomCluster.distribution = .fillEqually
        bottomCluster.spacing = 20
        bottomCluster.alignment = .fill
        let bottomWrap = UIView()
        bottomWrap.addSubview(bottomCluster)
        bottomCluster.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            bottomCluster.topAnchor.constraint(equalTo: bottomWrap.topAnchor),
            bottomCluster.bottomAnchor.constraint(equalTo: bottomWrap.bottomAnchor),
            bottomCluster.centerXAnchor.constraint(equalTo: bottomWrap.centerXAnchor),
            bottomCluster.leadingAnchor.constraint(greaterThanOrEqualTo: bottomWrap.leadingAnchor),
            bottomCluster.widthAnchor.constraint(lessThanOrEqualToConstant: Self.padMaxWidth),
            bottomCluster.widthAnchor.constraint(equalTo: bottomWrap.widthAnchor).withPriority(.defaultHigh),
        ])

        let flexible = UIView()
        flexible.setContentHuggingPriority(.init(1), for: .vertical)
        flexible.setContentCompressionResistancePriority(.init(1), for: .vertical)

        let content = UIStackView(arrangedSubviews: [accountPanel, micNotice, fromWrap, masterNotice, flexible, field, errorLabel, padWrap, bottomWrap, reasonLabel])
        content.axis = .vertical
        content.spacing = DGSpace.s3
        content.alignment = .fill
        content.setCustomSpacing(18, after: field)
        content.setCustomSpacing(14, after: padWrap)
        let scroll = UIScrollView()
        scroll.alwaysBounceVertical = true
        scroll.keyboardDismissMode = .onDrag
        view.addSubview(scroll)
        scroll.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(content)
        content.translatesAutoresizingMaskIntoConstraints = false
        let guide = scroll.contentLayoutGuide
        let readable = view.readableContentGuide
        NSLayoutConstraint.activate([
            scroll.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            scroll.topAnchor.constraint(equalTo: view.topAnchor),
            scroll.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),
            content.topAnchor.constraint(equalTo: guide.topAnchor, constant: DGSpace.s2),
            content.bottomAnchor.constraint(equalTo: guide.bottomAnchor, constant: -DGSpace.s4),
            content.leadingAnchor.constraint(greaterThanOrEqualTo: readable.leadingAnchor),
            content.trailingAnchor.constraint(lessThanOrEqualTo: readable.trailingAnchor),
            content.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            content.widthAnchor.constraint(lessThanOrEqualToConstant: 420),
            content.widthAnchor.constraint(equalTo: readable.widthAnchor).withPriority(.defaultHigh),
            // fill at least the visible area so the spacer pushes the pad down to the bottom
            content.heightAnchor.constraint(greaterThanOrEqualTo: view.safeAreaLayoutGuide.heightAnchor,
                                            constant: -(DGSpace.s2 + DGSpace.s4)),
        ])
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    private func setSystemKeyboard(_ show: Bool) {
        usingSystemKeyboard = show
        field.inputView = show ? nil : UIView()
        field.reloadInputViews()
        if show {
            field.becomeFirstResponder()
        } else {
            field.resignFirstResponder()
        }
        updateKeyboardButton()
    }

    private func updateKeyboardButton() {
        var cfg = UIButton.Configuration.plain()
        cfg.image = UIImage(systemName: usingSystemKeyboard ? "keyboard.chevron.compact.down" : "keyboard")
        cfg.baseForegroundColor = usingSystemKeyboard ? DGLiquidPalette.accent : DGLiquidPalette.inkSecondary
        cfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(pointSize: 20, weight: .regular)
        keyboardButton.configuration = cfg
        keyboardButton.accessibilityLabel = usingSystemKeyboard ? L("Hide keyboard") : L("Show keyboard")
        keyboardButton.accessibilityTraits = usingSystemKeyboard ? [.button, .selected] : .button
    }

    private func render() {
        guard isViewLoaded else { return }
        let dial = env.dial
        accountPanel.render()
        if let m = env.microphone.notice {
            let openSettings: @MainActor () -> Void = { UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!) }
            micNotice.apply(kind: .error, text: m.text, detail: m.detail, symbol: "mic.slash.fill",
                            actions: [(L("Open Settings"), openSettings)])
            micNotice.isHidden = false
        } else {
            micNotice.isHidden = true
        }
        // account picker (only with several registered accounts)
        fromButton.isHidden = !dial.showsAccountSelector
        if let p = dial.effectiveProfile, dial.showsAccountSelector {
            fromButton.configuration?.title = L("From: \(p.settings.title)")
            fromButton.accessibilityLabel = L("Calling from \(p.settings.title)")
            fromButton.accessibilityHint = L("Chooses the account for the call.")
            fromButton.menu = UIMenu(title: L("Call from"), children: dial.dialable.map { profile in
                UIAction(title: profile.settings.title, state: profile.id == p.id ? .on : .off) { [weak self] _ in
                    self?.env.dial.selectedProfile = profile.id
                }
            })
        }
        if let profile = dial.effectiveProfile ?? env.store.state.profiles.first {
            masterNotice.isHidden = false
            masterNotice.apply(accountTitle: env.store.state.profiles.count > 1 ? profile.settings.title : nil, notice: env.store.hostedGateway.masterNotice(for: profile.id))
            masterNotice.onReceiveHere = { [weak self] in
                guard let self else { return }
                Task { await self.env.store.hostedGateway.setMasterPreference(.thisDevice, for: profile.id) }
            }
            masterNotice.onAutomatic = { [weak self] in
                guard let self else { return }
                Task { await self.env.store.hostedGateway.setMasterPreference(.automatic, for: profile.id) }
            }
        } else { masterNotice.isHidden = true }
        if field.text != dial.text { field.text = dial.text }
        backspace.isHidden = dial.text.isEmpty
        let shownError = callError ?? dial.error
        let errorText = shownError.map { "\($0.title): \($0.detail)" }
        errorLabel.text = errorText
        errorLabel.isHidden = shownError == nil
        announcer.announce(errorText, key: "keypad.error", priority: .assertive, in: errorLabel)
        let reason = dial.disabledReason ?? (placing ? L("Calling\u{2026}") : nil)
        callButton.isEnabled = reason == nil
        callButton.accessibilityHint = reason
        reasonLabel.text = reason
        reasonLabel.isHidden = reason == nil
    }

    private func fieldChanged() {
        let old = env.dial.text
        let new = field.text ?? ""
        env.dial.text = new
        env.dial.textChanged(old: old, new: new)
        callError = nil
    }

    @objc private func clearAll(_ g: UILongPressGestureRecognizer) {
        if g.state == .began {
            callError = nil
            env.dial.clear()
        }
    }

    private func call() {
        let dial = env.dial
        guard dial.disabledReason == nil, !placing, let profile = dial.effectiveProfile else { return }
        let destination = dial.text
        placing = true
        callError = nil
        Task {
            let error = await env.placeCall(profile: profile, to: destination)
            placing = false
            if let error { callError = error } else { env.dial.clear() }
        }
    }
}
