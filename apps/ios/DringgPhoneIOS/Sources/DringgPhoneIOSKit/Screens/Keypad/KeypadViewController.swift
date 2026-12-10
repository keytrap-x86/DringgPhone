import DringgAppCore
import DringgKit
import UIKit

/// One key of a 3x4 pad: digit (`title` role) and letters (`caption` role), at least 72 x 56 pt.
@MainActor
final class DialKeyButton: UIControl {
    let digit: Character
    private let digitLabel = UILabel.dg(.title, lines: 1)
    private let lettersLabel = UILabel.dg(.caption, color: DGColor.textSecondary, lines: 1)

    init(digit: Character, letters: String) {
        self.digit = digit
        super.init(frame: .zero)
        layer.cornerRadius = DGRadius.xl
        layer.borderWidth = 1
        updateAppearance()
        digitLabel.text = String(digit)
        digitLabel.font = UIFontMetrics(forTextStyle: .title2).scaledFont(for: UIFont.monospacedDigitSystemFont(ofSize: DGMobile.TypeStyle.heading.size, weight: .regular))
        digitLabel.textAlignment = .center
        lettersLabel.text = letters.isEmpty ? " " : letters
        lettersLabel.textAlignment = .center
        let stack = UIStackView(arrangedSubviews: [digitLabel, lettersLabel])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 0
        stack.isUserInteractionEnabled = false
        addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: centerXAnchor), stack.centerYAnchor.constraint(equalTo: centerYAnchor),
            stack.topAnchor.constraint(greaterThanOrEqualTo: topAnchor, constant: DGSpace.s1),
            stack.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor, constant: -DGSpace.s1),
            heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.dialKeyMinimum.height),
            heightAnchor.constraint(equalToConstant: 64).withPriority(.defaultHigh),
            widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.dialKeyMinimum.width),
        ])
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: DialKeyButton, _: UITraitCollection) in
            self.updateAppearance()
        }
        isAccessibilityElement = true
        accessibilityTraits = [.keyboardKey]
        accessibilityLabel = DialInput.accessibilityLabel(digit: digit, letters: letters)
        if digit == "0" { accessibilityHint = "Touch and hold to type plus." }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override var isHighlighted: Bool {
        didSet { updateAppearance() }
    }

    private func updateAppearance() {
        backgroundColor = .dg(isHighlighted ? DGColor.accentSubtle : DGControl.fill)
        let border = isHighlighted ? DGColor.accent : DGColor.borderStrong
        layer.borderColor = UIColor.dg(border).resolvedColor(with: traitCollection).cgColor
    }
}

/// The 12-key grid. `onKey` gets every key; `onLongZero` the long press on 0 (+).
@MainActor
final class DialPadView: UIStackView {
    var onKey: ((Character) -> Void)?
    var onLongZero: (() -> Void)?
    private let haptic = UIImpactFeedbackGenerator(style: .light)

    init() {
        super.init(frame: .zero)
        axis = .vertical
        spacing = DGSpace.s3
        distribution = .fillEqually
        let keys = DialInput.keys
        for row in 0..<4 {
            let h = UIStackView()
            h.axis = .horizontal
            h.spacing = DGSpace.s3
            h.distribution = .fillEqually
            for col in 0..<3 {
                let k = keys[row * 3 + col]
                let b = DialKeyButton(digit: k.digit, letters: k.letters)
                b.addAction(UIAction { [weak self] _ in self?.haptic.impactOccurred(); self?.onKey?(k.digit) }, for: .touchUpInside)
                if k.digit == "0" {
                    let lp = UILongPressGestureRecognizer(target: self, action: #selector(longZero(_:)))
                    lp.cancelsTouchesInView = false
                    b.addGestureRecognizer(lp)
                }
                h.addArrangedSubview(b)
            }
            addArrangedSubview(h)
        }
    }
    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    @objc private func longZero(_ g: UILongPressGestureRecognizer) {
        guard g.state == .began else { return }
        haptic.impactOccurred(intensity: 1)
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
    private let backspace = UIButton(type: .system)
    private let errorLabel = UILabel.dg(.caption, color: DGColor.stateError)
    private let pad = DialPadView()
    private let callButton = CircleButton(symbol: "phone.fill", title: nil, size: 72)
    private let reasonLabel = UILabel.dg(.caption, color: DGColor.textSecondary)
    private var observation: ObservationLoop?
    private let announcer = StatusAnnouncer()
    /// Widest the 3-column pad gets (keys ~100 pt wide), so a thumb reaches 1/3/7/9 on a Pro Max.
    static let padMaxWidth: CGFloat = 330
    private var placing = false { didSet { render() } }
    private var callError: PresentableError? { didSet { render() } }

    init(env: AppEnvironment) {
        self.env = env
        accountPanel = AccountStatusPanel(env: env)
        super.init(nibName: nil, bundle: nil)
        title = L("Keypad")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .dg(DGColor.bg)
        navigationItem.largeTitleDisplayMode = .never

        var fromCfg = UIButton.Configuration.plain()
        fromCfg.image = UIImage(systemName: "chevron.up.chevron.down")
        fromCfg.imagePlacement = .trailing
        fromCfg.imagePadding = DGSpace.s1
        fromCfg.titleLineBreakMode = .byTruncatingMiddle
        fromButton.configuration = fromCfg
        fromButton.showsMenuAsPrimaryAction = true
        fromButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true

        field.font = DGFont.font(.display)
        field.adjustsFontForContentSizeCategory = true
        field.adjustsFontSizeToFitWidth = true
        field.minimumFontSize = 17
        field.textAlignment = .center
        field.textColor = .dg(DGColor.text)
        field.inputView = UIView()   // the pad is the keyboard; paste still works from the edit menu
        field.autocorrectionType = .no
        field.autocapitalizationType = .none
        field.spellCheckingType = .no
        field.accessibilityLabel = L("Number or address")
        field.attributedPlaceholder = NSAttributedString(string: L("Number or address"), attributes: [
            .foregroundColor: UIColor.dg(DGColor.textTertiary), .font: DGFont.font(.body)])
        field.addAction(UIAction { [weak self] _ in self?.fieldChanged() }, for: .editingChanged)
        field.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true

        backspace.setImage(UIImage(systemName: "delete.left"), for: .normal)
        backspace.tintColor = .dg(DGColor.textSecondary)
        backspace.accessibilityLabel = L("Delete")
        backspace.accessibilityHint = L("Touch and hold to clear the number.")
        backspace.addAction(UIAction { [weak self] _ in self?.env.dial.backspace() }, for: .touchUpInside)
        backspace.addGestureRecognizer(UILongPressGestureRecognizer(target: self, action: #selector(clearAll(_:))))
        NSLayoutConstraint.activate([
            backspace.widthAnchor.constraint(equalToConstant: DGMobile.touchTarget),
            backspace.heightAnchor.constraint(equalToConstant: DGMobile.touchTarget),
        ])
        let spacer = UIView()
        spacer.widthAnchor.constraint(equalToConstant: DGMobile.touchTarget).isActive = true
        let fieldRow = UIStackView(arrangedSubviews: [spacer, field, backspace])
        fieldRow.alignment = .center
        fieldRow.spacing = DGSpace.s1

        pad.onKey = { [weak self] k in guard let self else { return }; Task { await self.env.dial.press(k) } }
        pad.onLongZero = { [weak self] in self?.env.dial.longPressZero() }

        callButton.fill = DGColor.stateOk
        callButton.iconColor = DGColor.onAccent
        callButton.accessibilityLabel = L("Call")
        callButton.addAction(UIAction { [weak self] _ in self?.call() }, for: .touchUpInside)
        reasonLabel.textAlignment = .center
        errorLabel.textAlignment = .center
        micNotice.announcesChanges = true

        // One-handed reach: status and notices stay at the top, while the number, pad and Call button sit at the bottom
        // (a flexible spacer takes the slack, as in the system Phone app). The pad is capped in width so the outer columns
        // stay within thumb reach on large phones. When the content is taller than the screen (notices, large text) it
        // simply scrolls.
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
        let flexible = UIView()
        flexible.setContentHuggingPriority(.init(1), for: .vertical)
        flexible.setContentCompressionResistancePriority(.init(1), for: .vertical)

        let content = UIStackView(arrangedSubviews: [accountPanel, micNotice, fromButton, masterNotice, flexible, fieldRow, errorLabel, padWrap, callButton, reasonLabel])
        content.axis = .vertical
        content.spacing = DGSpace.s3
        content.alignment = .fill
        content.setCustomSpacing(DGSpace.s4, after: padWrap)
        let scroll = UIScrollView()
        scroll.alwaysBounceVertical = true
        scroll.keyboardDismissMode = .onDrag
        view.addSubview(scroll)
        scroll.pin(to: view)
        scroll.addSubview(content)
        content.translatesAutoresizingMaskIntoConstraints = false
        let guide = scroll.contentLayoutGuide
        let readable = view.readableContentGuide
        NSLayoutConstraint.activate([
            content.topAnchor.constraint(equalTo: guide.topAnchor, constant: DGSpace.s3),
            content.bottomAnchor.constraint(equalTo: guide.bottomAnchor, constant: -DGSpace.s4),
            content.leadingAnchor.constraint(greaterThanOrEqualTo: readable.leadingAnchor),
            content.trailingAnchor.constraint(lessThanOrEqualTo: readable.trailingAnchor),
            content.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            content.widthAnchor.constraint(lessThanOrEqualToConstant: 420),
            content.widthAnchor.constraint(equalTo: readable.widthAnchor).withPriority(.defaultHigh),
            // fill at least the visible area so the spacer pushes the pad down to the bottom
            content.heightAnchor.constraint(greaterThanOrEqualTo: view.safeAreaLayoutGuide.heightAnchor,
                                            constant: -(DGSpace.s3 + DGSpace.s4)),
        ])
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        field.becomeFirstResponder()   // shows the cursor; inputView keeps the keyboard away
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
        let reason = dial.disabledReason ?? (placing ? "Calling\u{2026}" : nil)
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
        if g.state == .began { env.dial.clear() }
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

extension NSLayoutConstraint {
    func withPriority(_ p: UILayoutPriority) -> NSLayoutConstraint { priority = p; return self }
}
