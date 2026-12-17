import AVKit
import DringgAppCore
import DringgKit
import UIKit

/// The app's call screen, shown full screen while any call exists (CallKit's own screen appears only on the lock screen or
/// from the green pill). Shows the primary call as the shared `CallCardPresentation` (state badge, duration, SRTP lock only
/// when active, codec, audio notice, transfer progress) with the controls Mute, Keypad (DTMF), Speaker/route, Hold, Add call,
/// Transfer and End/Answer/Decline; other calls as the shared call-list rows. Every action is a CallKit transaction.
@MainActor
final class InCallViewController: UIViewController {
    private let env: AppEnvironment
    private var observation: ObservationLoop?
    private nonisolated(unsafe) var timer: Timer?
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?
    private var primary: CallID?
    private var showingKeypad = false
    private var sentTones = ""
    private var dismissScheduled: Set<CallID> = []
    private let announcer = StatusAnnouncer()

    private let backdrop = AmbientCallBackdropView()
    private let minimizeButton = UIButton(type: .system)
    private let avatarView = MonogramAvatarView(size: 88, style: .frostedGlass)
    private let accountLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkSecondary)
    private let nameLabel = UILabel.dg(.heading, color: DGLiquidPalette.stageInkPrimary)
    private let uriLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkSecondary)
    private let badge = StateBadgeView(style: .body)
    private let durationLabel = UILabel.dg(.display, color: DGLiquidPalette.stageInkPrimary, lines: 1)
    private let securityIcon = UIImageView()
    private let securityLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkPrimary)
    private let securityRow = UIStackView()
    private let securityPill = GlassPillView(style: .darkStage)
    private let audioNotice = NoticeView()
    private let micNotice = NoticeView()
    private let transferNotice = NoticeView()
    private let hintLabel = UILabel.dg(.caption, color: DGLiquidPalette.warnAmber)
    private let rowsStack = UIStackView()
    private let grid = UIStackView()
    private let muteButton = CircleButton(symbol: "mic.slash.fill", title: L("Mute"), size: 72, style: .callStageGlass)
    private let keypadButton = CircleButton(symbol: "circle.grid.3x3.fill", title: L("Keypad"), size: 72, style: .callStageGlass)
    private let speakerButton = CircleButton(symbol: "speaker.wave.2.fill", title: L("Speaker"), size: 72, style: .callStageGlass)
    private let routePicker = AVRoutePickerView()
    private let holdButton = CircleButton(symbol: "pause.fill", title: L("Hold"), size: 72, style: .callStageGlass)
    private let addButton = CircleButton(symbol: "plus", title: L("Add Call"), size: 72, style: .callStageGlass)
    private let transferButton = CircleButton(symbol: "arrow.turn.up.right", title: L("Transfer"), size: 72, style: .callStageGlass)
    /// "Move to device": shown only when the call's account has valid parking settings and is shared with other devices.
    private let moveButton = CircleButton(symbol: "iphone.and.arrow.forward", title: HandoffPresentation.shortTitle, size: 72, style: .callStageGlass)
    private let moveRow = UIStackView()
    private let moveReasonLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkSecondary)
    private let handoffBanner = HandoffBannerView()
    private let takeOver = TakeOverView()
    private let consultationBar = ConsultationBarView()
    private var header: UIStackView!
    private let dtmfPad = DialPadView(darkStage: true)
    private let tonesLabel = UILabel.dg(.display, color: DGLiquidPalette.stageInkPrimary, lines: 1)
    private let dtmfBox = UIStackView()
    private let declineButton = CircleButton(symbol: "phone.down.fill", title: L("Decline"), size: 74, style: .actionSolid(fill: DGLiquidPalette.endRed, icon: DGLiquidPalette.onEndRed, glow: DGLiquidPalette.endRed))
    private let answerButton = CircleButton(symbol: "phone.fill", title: L("Answer"), size: 74, style: .actionSolid(fill: DGLiquidPalette.callGreen, icon: DGLiquidPalette.onCallGreen, glow: DGLiquidPalette.callGreen))
    private let endButton = CircleButton(symbol: "phone.down.fill", title: L("End"), size: 74, style: .actionSolid(fill: DGLiquidPalette.endRed, icon: DGLiquidPalette.onEndRed, glow: DGLiquidPalette.endRed))
    private let doneButton = UIButton(configuration: .filled())
    private let bottomRow = UIStackView()
    private let bottomWrap = UIView()
    private var bottomRowWidthConstraint: NSLayoutConstraint!

    override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        timer?.invalidate()
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = .dark
        view.backgroundColor = DGLiquidPalette.stageTop
        view.addSubview(backdrop)
        backdrop.pin(to: view)

        var minCfg = UIButton.Configuration.filled()
        minCfg.image = UIImage(systemName: "chevron.down")
        minCfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(pointSize: 16, weight: .semibold)
        minCfg.baseBackgroundColor = DGLiquidPalette.stageGlassFill
        minCfg.baseForegroundColor = .white
        minCfg.cornerStyle = .capsule
        minimizeButton.configuration = minCfg
        minimizeButton.accessibilityLabel = L("Hide call screen")
        minimizeButton.addAction(UIAction { [weak self] _ in self?.env.navigation.callScreenMinimized = true }, for: .primaryActionTriggered)
        badge.announcesChanges = true
        handoffBanner.darkStage = true
        audioNotice.darkStage = true
        micNotice.darkStage = true
        transferNotice.darkStage = true
        audioNotice.announcesChanges = true
        micNotice.announcesChanges = true
        transferNotice.announcesChanges = true
        NSLayoutConstraint.activate([minimizeButton.widthAnchor.constraint(equalToConstant: DGMobile.touchTarget),
                                     minimizeButton.heightAnchor.constraint(equalToConstant: DGMobile.touchTarget)])
        for l in [accountLabel, nameLabel, uriLabel, durationLabel, securityLabel, hintLabel, tonesLabel] { l.textAlignment = .center }
        nameLabel.lineBreakMode = .byWordWrapping
        nameLabel.font = UIFontMetrics(forTextStyle: .title1).scaledFont(for: UIFont.systemFont(ofSize: 28, weight: .semibold))
        nameLabel.textColor = DGLiquidPalette.stageInkPrimary
        accountLabel.textColor = DGLiquidPalette.stageInkSecondary
        uriLabel.textColor = DGLiquidPalette.stageInkSecondary
        uriLabel.lineBreakMode = .byTruncatingMiddle
        durationLabel.font = UIFontMetrics(forTextStyle: .title3).scaledFont(for: UIFont.monospacedDigitSystemFont(ofSize: 20, weight: .medium))
        durationLabel.textColor = UIColor.white.withAlphaComponent(0.92)
        tonesLabel.font = DGFont.font(.heading)
        tonesLabel.textColor = .white
        tonesLabel.adjustsFontSizeToFitWidth = true
        securityIcon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .caption1)
        securityIcon.setContentHuggingPriority(.required, for: .horizontal)
        securityLabel.textColor = UIColor.white.withAlphaComponent(0.90)
        securityRow.addArrangedSubview(securityIcon)
        securityRow.addArrangedSubview(securityLabel)
        securityRow.spacing = 5
        securityRow.alignment = .center
        securityRow.isAccessibilityElement = true
        securityPill.contentView.addSubview(securityRow)
        securityRow.pin(to: securityPill.contentView, insets: NSDirectionalEdgeInsets(top: 5, leading: 12, bottom: 5, trailing: 12))

        header = UIStackView(arrangedSubviews: [avatarView, accountLabel, nameLabel, uriLabel, badge, durationLabel, securityPill])
        header.axis = .vertical
        header.alignment = .center
        header.spacing = DGSpace.s2
        header.setCustomSpacing(DGSpace.s3, after: avatarView)
        header.setCustomSpacing(DGSpace.s2, after: durationLabel)

        rowsStack.axis = .vertical
        rowsStack.spacing = DGSpace.s2

        // controls: 3 x 2 grid (spec: action order mute, hold, transfer, dial pad, add; hang up last)
        speakerButton.accessibilityHint = L("Switches between the receiver and the loudspeaker.")
        routePicker.prioritizesVideoDevices = false
        routePicker.activeTintColor = DGLiquidPalette.callGreen
        routePicker.tintColor = .white
        routePicker.accessibilityLabel = L("Audio output")
        routePicker.isHidden = true
        speakerButton.isAccessibilityElement = routePicker.isHidden
        let routeSlot = UIView()
        routeSlot.addSubview(speakerButton)
        speakerButton.pin(to: routeSlot)
        routeSlot.addSubview(routePicker)
        routePicker.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            routePicker.centerXAnchor.constraint(equalTo: speakerButton.circle.centerXAnchor),
            routePicker.centerYAnchor.constraint(equalTo: speakerButton.circle.centerYAnchor),
            routePicker.widthAnchor.constraint(equalTo: speakerButton.circle.widthAnchor),
            routePicker.heightAnchor.constraint(equalTo: speakerButton.circle.heightAnchor),
        ])
        let row1 = UIStackView(arrangedSubviews: [muteButton, keypadButton, routeSlot])
        let row2 = UIStackView(arrangedSubviews: [holdButton, addButton, transferButton])
        for r in [row1, row2] { r.distribution = .fillEqually; r.alignment = .top; r.spacing = DGSpace.s3 }
        grid.axis = .vertical
        grid.spacing = DGSpace.s5
        grid.addArrangedSubview(row1)
        grid.addArrangedSubview(row2)
        // Move sits under Transfer (its neighbour in the reference apps), with the reason it is disabled below.
        for v in [UIView(), UIView(), moveButton] { moveRow.addArrangedSubview(v) }
        moveRow.distribution = .fillEqually
        moveRow.alignment = .top
        moveRow.spacing = DGSpace.s3
        moveReasonLabel.textAlignment = .center
        moveReasonLabel.textColor = DGLiquidPalette.stageInkSecondary
        let moveBlock = UIStackView(arrangedSubviews: [moveRow, moveReasonLabel])
        moveBlock.axis = .vertical
        moveBlock.spacing = DGSpace.s2
        grid.addArrangedSubview(moveBlock)

        var hideCfg = UIButton.Configuration.plain()
        hideCfg.title = L("Hide Keypad")
        hideCfg.baseForegroundColor = .white
        let hide = UIButton(configuration: hideCfg, primaryAction: UIAction { [weak self] _ in self?.showingKeypad = false; self?.render() })
        hide.titleLabel?.adjustsFontForContentSizeCategory = true
        hide.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        tonesLabel.accessibilityLabel = L("Tones sent")
        updateTonesDisplay()
        let padWrap = UIView()
        padWrap.addSubview(dtmfPad)
        dtmfPad.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            dtmfPad.topAnchor.constraint(equalTo: padWrap.topAnchor),
            dtmfPad.bottomAnchor.constraint(equalTo: padWrap.bottomAnchor),
            dtmfPad.centerXAnchor.constraint(equalTo: padWrap.centerXAnchor),
            dtmfPad.leadingAnchor.constraint(greaterThanOrEqualTo: padWrap.leadingAnchor),
            dtmfPad.widthAnchor.constraint(lessThanOrEqualToConstant: KeypadViewController.padMaxWidth),
            dtmfPad.widthAnchor.constraint(equalTo: padWrap.widthAnchor).withPriority(.defaultHigh),
        ])
        dtmfBox.axis = .vertical
        dtmfBox.spacing = DGSpace.s3
        dtmfBox.addArrangedSubview(tonesLabel)
        dtmfBox.addArrangedSubview(padWrap)
        dtmfBox.addArrangedSubview(hide)
        dtmfPad.onKey = { [weak self] k in self?.sendTone(k) }

        doneButton.configuration?.title = L("Done")
        doneButton.configuration?.cornerStyle = .capsule
        doneButton.configuration?.baseBackgroundColor = DGLiquidPalette.stageGlassFill
        doneButton.configuration?.baseForegroundColor = .white
        doneButton.configuration?.contentInsets = NSDirectionalEdgeInsets(top: 12, leading: 32, bottom: 12, trailing: 32)
        doneButton.titleLabel?.adjustsFontForContentSizeCategory = true
        doneButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        bottomRow.axis = .horizontal
        bottomRow.distribution = .equalCentering
        bottomRow.alignment = .top
        bottomRow.spacing = DGSpace.s8
        [declineButton, answerButton, endButton, doneButton].forEach { bottomRow.addArrangedSubview($0) }
        bottomWrap.addSubview(bottomRow)
        bottomRow.translatesAutoresizingMaskIntoConstraints = false
        bottomRowWidthConstraint = bottomRow.widthAnchor.constraint(equalTo: bottomWrap.widthAnchor)
        NSLayoutConstraint.activate([
            bottomRow.topAnchor.constraint(equalTo: bottomWrap.topAnchor),
            bottomRow.bottomAnchor.constraint(equalTo: bottomWrap.bottomAnchor),
            bottomRow.centerXAnchor.constraint(equalTo: bottomWrap.centerXAnchor),
            bottomRow.leadingAnchor.constraint(greaterThanOrEqualTo: bottomWrap.leadingAnchor),
            bottomRow.trailingAnchor.constraint(lessThanOrEqualTo: bottomWrap.trailingAnchor),
        ])

        muteButton.addAction(UIAction { [weak self] _ in self?.act(.mute) }, for: .touchUpInside)
        keypadButton.addAction(UIAction { [weak self] _ in self?.showingKeypad = true; self?.render() }, for: .touchUpInside)
        speakerButton.addAction(UIAction { [weak self] _ in self?.toggleSpeaker() }, for: .touchUpInside)
        holdButton.addAction(UIAction { [weak self] _ in self?.act(.hold) }, for: .touchUpInside)
        addButton.addAction(UIAction { [weak self] _ in self?.addCall() }, for: .touchUpInside)
        transferButton.addAction(UIAction { [weak self] _ in self?.openTransfer(self?.primary) }, for: .touchUpInside)
        moveButton.addAction(UIAction { [weak self] _ in self?.openMove(self?.primary) }, for: .touchUpInside)
        handoffBanner.onError = { [weak self] e in self?.showError(e) }
        takeOver.onAccept = { [weak self] id in self?.acceptHandoff(id) }
        takeOver.onDecline = { [weak self] id in
            guard let handoff = self?.env.store.handoff else { return }
            Task { _ = await handoff.decline(id) }
        }
        consultationBar.onComplete = { [weak self] sourceID in
            guard let self else { return }
            Task {
                if case .failure(let err) = await self.env.store.completeSupervisedTransfer(sourceID) {
                    self.showError(err)
                }
            }
        }
        consultationBar.onReturn = { [weak self] sourceID in
            guard let self else { return }
            Task {
                if case .failure(let err) = await self.env.store.cancelSupervisedTransfer(sourceID) {
                    self.showError(err)
                }
            }
        }
        declineButton.addAction(UIAction { [weak self] _ in self?.act(.decline) }, for: .touchUpInside)
        answerButton.addAction(UIAction { [weak self] _ in self?.act(.answer) }, for: .touchUpInside)
        endButton.addAction(UIAction { [weak self] _ in self?.act(.hangUp) }, for: .touchUpInside)
        doneButton.addAction(UIAction { [weak self] _ in self?.act(.dismiss) }, for: .primaryActionTriggered)

        let spacer = UIView()
        spacer.setContentHuggingPriority(.defaultLow, for: .vertical)
        let content = UIStackView(arrangedSubviews: [handoffBanner, takeOver, consultationBar, header, audioNotice, micNotice, transferNotice, hintLabel, rowsStack, spacer, grid, dtmfBox, bottomWrap])
        content.axis = .vertical
        content.spacing = DGSpace.s4
        content.setCustomSpacing(DGSpace.s8, after: grid)
        content.setCustomSpacing(DGSpace.s6, after: dtmfBox)

        let scroll = UIScrollView()
        scroll.alwaysBounceVertical = true
        view.addSubview(scroll)
        view.addSubview(minimizeButton)
        scroll.translatesAutoresizingMaskIntoConstraints = false
        minimizeButton.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(content)
        content.translatesAutoresizingMaskIntoConstraints = false
        let safe = view.safeAreaLayoutGuide
        let readable = view.readableContentGuide
        NSLayoutConstraint.activate([
            minimizeButton.topAnchor.constraint(equalTo: safe.topAnchor),
            minimizeButton.leadingAnchor.constraint(equalTo: safe.leadingAnchor, constant: DGSpace.s2),
            scroll.topAnchor.constraint(equalTo: minimizeButton.bottomAnchor),
            scroll.leadingAnchor.constraint(equalTo: view.leadingAnchor), scroll.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            scroll.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            content.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor),
            content.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s6),
            content.leadingAnchor.constraint(equalTo: readable.leadingAnchor),
            content.trailingAnchor.constraint(equalTo: readable.trailingAnchor),
            content.heightAnchor.constraint(greaterThanOrEqualTo: scroll.safeAreaLayoutGuide.heightAnchor, constant: -DGSpace.s6),
        ])
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: InCallViewController, _: UITraitCollection) in
            self.updateDarkStageChrome()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateDarkStageChrome() }
        }
        updateDarkStageChrome()
        observation = ObservationLoop { [weak self] in self?.render() }
        timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.renderDurations() }
        }
    }

    private func updateDarkStageChrome() {
        let hc = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        let glassFill: UIColor = if reduceTransparency {
            hc ? DGLiquidPalette.stageGlassOpaqueHighContrast : DGLiquidPalette.stageGlassOpaque
        } else {
            hc ? DGLiquidPalette.stageGlassFillHighContrast : DGLiquidPalette.stageGlassFill
        }
        let strokeColor: UIColor = hc ? DGLiquidPalette.stageGlassRimHighContrast : DGLiquidPalette.stageGlassRim
        let strokeWidth: CGFloat = hc ? 1.25 : 0.5
        for button in [minimizeButton, doneButton] {
            var cfg = button.configuration ?? .filled()
            cfg.baseBackgroundColor = glassFill
            cfg.baseForegroundColor = DGLiquidPalette.stageInkPrimary
            cfg.background.strokeColor = strokeColor
            cfg.background.strokeWidth = strokeWidth
            button.configuration = cfg
        }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if presentingViewController == nil { timer?.invalidate(); observation?.cancel() }
    }

    // MARK: render

    /// The primary call as the screen shows it (retrieve, takeover and pickup calls with their real party).
    private var currentCall: CallInfo? { primary.flatMap { env.displayState.calls[$0] } }

    private func render() {
        guard isViewLoaded else { return }
        let store = env.store
        // Screens draw the display state (the one party override); engine decisions read the raw state.
        let s = env.displayState
        let raw = store.state
        _ = env.audio.route
        let call = CallListPresentation.expandedCallID(s).flatMap { s.calls[$0] } ?? s.focusedCall
        primary = call?.id
        scheduleDismissals(s)
        handoffBanner.render(env)
        takeOver.render(store.handoff.snapshot)
        consultationBar.render(store.supervisedTransfer, state: s)
        // Without a call the screen is up only for a takeover prompt: the call parts are hidden.
        for v in [header, audioNotice, micNotice, transferNotice, hintLabel, rowsStack, grid, dtmfBox, bottomWrap] as [UIView] where call == nil {
            v.isHidden = true
        }
        header.isHidden = call == nil
        minimizeButton.isHidden = s.liveCalls.isEmpty
        guard let call else {
            badge.resetAnnouncement()
            announcer.reset(key: "inCall.hint")
            return
        }
        bottomWrap.isHidden = false
        let card = CallCardPresentation.make(call, accountTitle: store.accountTitle(for: call))

        minimizeButton.isHidden = s.liveCalls.isEmpty
        backdrop.update(seed: card.remoteName)
        avatarView.configure(name: card.remoteName)
        let isRingingIcon: Bool = if case .ringing = card.state.icon { true } else { false }
        avatarView.setRinging(!call.isEnded && (call.state == .incoming || isRingingIcon))
        accountLabel.text = card.accountTitle
        accountLabel.isHidden = card.accountTitle == nil
        nameLabel.text = card.remoteName
        uriLabel.text = card.remoteURI
        uriLabel.isHidden = card.remoteURI.isEmpty || card.remoteURI == card.remoteName
        badge.apply(card.state)
        renderDurations()
        switch card.security {
        case .hidden:
            securityPill.isHidden = card.codec == nil
            securityIcon.isHidden = true
            securityLabel.text = card.codec
        case .encrypted, .notEncrypted:
            securityPill.isHidden = false
            securityIcon.isHidden = false
            let enc = card.security == .encrypted
            securityIcon.image = UIImage(systemName: enc ? "lock.fill" : "exclamationmark.triangle.fill")
            securityIcon.tintColor = enc ? DGLiquidPalette.callGreen : DGLiquidPalette.warnAmber
            securityLabel.text = [card.securityText, card.codec].compactMap { $0 }.joined(separator: " \u{00B7} ")
        }
        securityRow.accessibilityLabel = securityLabel.text

        if let n = AudioNotice.make(s) {
            audioNotice.apply(kind: n.kind == .failed ? .error : .info, text: n.text,
                              detail: n.kind == .failed ? L("The call continues, but you cannot hear or be heard until the audio works.") : nil,
                              symbol: n.kind == .failed ? nil : "speaker.wave.2")
            audioNotice.isHidden = false
        } else {
            audioNotice.isHidden = true
        }
        if let m = env.microphone.notice, !call.isEnded {
            let openSettings: @MainActor () -> Void = { UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!) }
            micNotice.apply(kind: .error, text: m.text, detail: m.detail, symbol: "mic.slash.fill",
                            actions: [(L("Open Settings"), openSettings)])
            micNotice.isHidden = false
        } else {
            micNotice.isHidden = true
        }
        if let t = card.transfer {
            let kind: NoticeView.Kind = t.kind == .failed ? .error : (t.kind == .succeeded ? .ok : .info)
            let id = call.id
            var actions: [(String, @MainActor () -> Void)] = []
            if t.isDismissible { actions.append((L("Dismiss"), { [weak self] in self?.env.store.dismissTransferFailure(id) })) }
            transferNotice.apply(kind: kind, text: t.text, detail: t.detail, symbol: t.kind == .inProgress ? "arrow.turn.up.right" : nil,
                                 actions: actions)
            transferNotice.isHidden = false
        } else {
            transferNotice.isHidden = true
        }
        let hintText = CallListPresentation.nothingOnSpeakerHint(s)
        hintLabel.text = hintText
        hintLabel.isHidden = hintText == nil
        announcer.announce(hintText, key: "inCall.hint", priority: .polite, in: hintLabel)

        rowsStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for row in CallListPresentation.rows(s) where row.id != call.id {
            let v = CallRowView(row: row, transfer: row.transfer, supervised: store.supervisedTransfer) { [weak self] a in self?.rowAction(a, row.id) }
            rowsStack.addArrangedSubview(v)
        }
        rowsStack.isHidden = rowsStack.arrangedSubviews.isEmpty

        // controls
        let live = !call.isEnded && call.state != .incoming
        let a = card.actions
        grid.isHidden = !live || showingKeypad
        dtmfBox.isHidden = !live || !showingKeypad || !a.contains(.keypad)
        if showingKeypad && !a.contains(.keypad) { showingKeypad = false; grid.isHidden = !live }
        updateTonesDisplay()
        muteButton.isEnabled = a.contains(.mute)
        muteButton.isSelected = card.muted
        muteButton.accessibilityValue = card.muted ? L("On") : L("Off")
        keypadButton.isEnabled = a.contains(.keypad)
        let routeAvailable = env.audio.routeControlAvailable
        speakerButton.isEnabled = live && routeAvailable
        speakerButton.isSelected = env.audio.route.speakerActive
        speakerButton.accessibilityValue = env.audio.route.speakerActive ? L("On") : L("Off")
        speakerButton.accessibilityHint = routeAvailable ? L("Switches between the receiver and the loudspeaker.") : L("Not available with the test audio device.")
        routePicker.isHidden = !(routeAvailable && env.audio.route.hasExternalRoutes)
        speakerButton.isAccessibilityElement = routePicker.isHidden
        speakerButton.setTitle(routePicker.isHidden ? L("Speaker") : L("Audio"))
        let supervised = store.supervisedTransfer
        holdButton.isEnabled = a.contains(.hold) && supervised?.sourceID != call.id
        holdButton.isSelected = card.holdIsResume
        holdButton.setTitle(card.holdIsResume ? L("Resume") : L("Hold"))
        holdButton.setSymbol(card.holdIsResume ? "play.fill" : "pause.fill")
        addButton.isEnabled = live && s.canPlaceCall
        addButton.accessibilityHint = s.canPlaceCall ? L("Returns to the keypad to place another call.") : L("Maximum of \(Engine.maxCalls) calls reached.")
        transferButton.isEnabled = card.transferEnabled && TransferPresentation.canStart(raw.calls[call.id]?.transfer) && supervised == nil
        _ = store.hostedGateway.handoffPeersRevision
        let move = HandoffPresentation.moveAction(store.handoff.availability(raw, call: call.id), raw)
        moveRow.isHidden = !move.shown || !live
        moveReasonLabel.text = move.reason
        moveReasonLabel.isHidden = !move.shown || !live || move.reason.isEmpty
        moveButton.isEnabled = move.shown && !move.disabled
        moveButton.accessibilityHint = move.reason.isEmpty ? HandoffPresentation.moveAccessibility(name: card.remoteName) : move.reason

        declineButton.isHidden = !a.contains(.decline)
        answerButton.isHidden = !a.contains(.answer)
        endButton.isHidden = !a.contains(.hangUp)
        doneButton.isHidden = !a.contains(.dismiss)
        // An ended card that stays (failure, missed call, unknown transfer outcome) is closed with Done.
        doneButton.isHidden = doneButton.isHidden || card.autoDismissAfter != nil
        let isIncoming = !declineButton.isHidden && !answerButton.isHidden
        bottomRowWidthConstraint.isActive = isIncoming
        bottomRow.distribution = isIncoming ? .fillEqually : .fill
        bottomRow.alignment = isIncoming ? .top : .center
    }

    private func renderDurations() {
        let s = env.displayState
        if let c = currentCall {
            let card = CallCardPresentation.make(c, accountTitle: nil)
            let d = card.showsDuration ? c.duration(at: Date()) : nil
            durationLabel.text = d.map(DurationFormat.string) ?? (card.showsDuration ? "00:00" : nil)
            durationLabel.isHidden = !card.showsDuration
            durationLabel.accessibilityLabel = d.map { L("Duration \(DurationFormat.string($0))") }
        }
        for case let row as CallRowView in rowsStack.arrangedSubviews {
            row.durationLabel.text = s.calls[row.callID]?.duration(at: Date()).map(DurationFormat.string)
        }
    }

    /// Ended calls collapse after the shared delay; failures, missed calls and unknown transfer outcomes stay until Done.
    private func scheduleDismissals(_ s: AppState) {
        for c in s.callList where c.isEnded && !dismissScheduled.contains(c.id) {
            guard let delay = CallCardPresentation.make(c, accountTitle: nil).autoDismissAfter else { continue }
            dismissScheduled.insert(c.id)
            let id = c.id
            Task { [weak self] in
                try? await Task.sleep(for: .seconds(delay))
                self?.env.store.dismissCall(id)
            }
        }
    }

    // MARK: actions (all through CallKit)

    private func act(_ a: CallCardPresentation.Action) {
        guard let call = currentCall else { return }
        let ck = env.callKit
        let id = call.id
        let card = CallCardPresentation.make(call, accountTitle: nil)
        Task {
            var err: PresentableError?
            switch a {
            case .answer: err = await ck.answer(id)
            case .decline, .hangUp: err = await ck.end(id)
            case .mute: err = await ck.setMuted(id, !card.muted)
            case .hold: err = await ck.setHeld(id, !card.holdIsResume)
            case .dismiss: env.store.dismissCall(id)
            case .transfer, .keypad: break
            }
            if let err { showError(err) }
        }
    }

    private func rowAction(_ a: CallRowAction, _ id: CallID) {
        let ck = env.callKit
        Task {
            var err: PresentableError?
            switch a {
            case .answer: err = await ck.answer(id)
            case .decline, .hangUp: err = await ck.end(id)
            case .switchTo: err = await ck.setHeld(id, false)
            case .hold: err = await ck.setHeld(id, true)
            case .transfer: openTransfer(id)
            case .dismiss: env.store.dismissCall(id)
            }
            if let err { showError(err) }
        }
    }

    private func updateTonesDisplay() {
        tonesLabel.text = sentTones.isEmpty ? " " : sentTones
        tonesLabel.accessibilityValue = sentTones.isEmpty ? nil : sentTones
    }

    private func sendTone(_ k: Character) {
        guard let id = env.store.dtmfTarget, DialInput.dtmfCharacters.contains(k) else { return }
        sentTones.append(k)
        updateTonesDisplay()
        Task { if let e = await env.callKit.playDTMF(String(k), for: id) { showError(e) } }
    }

    private func toggleSpeaker() {
        do { try env.audio.setSpeaker(!env.audio.route.speakerActive) } catch {
            showError(PresentableError(title: L("Speaker"), detail: error.localizedDescription))
        }
    }

    private func addCall() {
        env.navigation.tab = .phone
        env.navigation.callScreenMinimized = true
    }

    private func openMove(_ id: CallID?) {
        guard let id, env.store.state.calls[id] != nil else { return }
        let nav = UINavigationController(rootViewController: MoveViewController(env: env, call: id))
        if let sheet = nav.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = DGRadius.xl
        }
        present(nav, animated: true)
    }

    /// Take over: the microphone prompt (first call only) comes before the claim; a refusal is shown.
    private func acceptHandoff(_ id: String) {
        let handoff = env.store.handoff
        Task { [weak self] in
            if let r = await handoff.accept(id) {
                self?.showError(PresentableError(title: HandoffPresentation.failedText, detail: HandoffPresentation.refusalText(r)))
            }
        }
    }

    private func openTransfer(_ id: CallID?) {
        guard let id, let c = env.displayState.calls[id] else { return }
        let model = TransferSheetModel(store: env.store, callID: id, remoteName: RemoteParty.name(from: c.remoteURI), contacts: env.contacts)
        let nav = UINavigationController(rootViewController: TransferViewController(model: model))
        if let sheet = nav.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = DGRadius.xl
        }
        present(nav, animated: true)
    }

    // MARK: screenshot support

    func showKeypadForScreenshot(_ tones: String) { showingKeypad = true; sentTones = tones; render() }
    func openTransferForScreenshot(_ text: String) {
        openTransfer(primary)
        if let t = (presentedViewController as? UINavigationController)?.viewControllers.first as? TransferViewController {
            t.loadViewIfNeeded(); t.prefill(text)
        }
    }
}

/// Supervised-transfer consultation bar shown while a consultation call is active.
@MainActor
private final class ConsultationBarView: UIView {
    private let titleLabel = UILabel.dg(.title, color: DGLiquidPalette.stageInkPrimary)
    private let subtitleLabel = UILabel.dg(.caption, color: DGLiquidPalette.stageInkSecondary)
    private let badge = StateBadgeView(style: .label)
    private let returnButton = UIButton(configuration: .filled())
    private let completeButton = UIButton(configuration: .filled())
    private var sourceID: CallID?
    private nonisolated(unsafe) var transparencyObserver: NSObjectProtocol?

    var onComplete: (@MainActor (CallID) -> Void)?
    var onReturn: (@MainActor (CallID) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        layer.cornerRadius = 18
        layer.cornerCurve = .continuous

        titleLabel.lineBreakMode = .byWordWrapping
        subtitleLabel.lineBreakMode = .byWordWrapping
        badge.setContentHuggingPriority(.required, for: .horizontal)
        badge.setContentCompressionResistancePriority(.required, for: .horizontal)

        let titles = UIStackView(arrangedSubviews: [titleLabel, subtitleLabel])
        titles.axis = .vertical
        titles.spacing = DGSpace.s1

        let topRow = UIStackView(arrangedSubviews: [titles, badge])
        topRow.spacing = DGSpace.s2
        topRow.dgAdaptAxisForDynamicType(normalAlignment: .center, accessibilityAlignment: .leading)

        var returnCfg = UIButton.Configuration.filled()
        returnCfg.title = L("Return to caller")
        returnCfg.baseBackgroundColor = DGLiquidPalette.stageGlassFill
        returnCfg.baseForegroundColor = .white
        returnCfg.cornerStyle = .capsule
        returnButton.configuration = returnCfg
        returnButton.titleLabel?.adjustsFontForContentSizeCategory = true
        returnButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        returnButton.addAction(UIAction { [weak self] _ in
            if let id = self?.sourceID { self?.onReturn?(id) }
        }, for: .primaryActionTriggered)

        var completeCfg = UIButton.Configuration.filled()
        completeCfg.title = L("Complete transfer")
        completeCfg.cornerStyle = .capsule
        completeCfg.baseBackgroundColor = .white
        completeCfg.baseForegroundColor = DGLiquidPalette.stageGlassSelectedInk
        completeButton.configuration = completeCfg
        completeButton.titleLabel?.adjustsFontForContentSizeCategory = true
        completeButton.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        completeButton.addAction(UIAction { [weak self] _ in
            if let id = self?.sourceID { self?.onComplete?(id) }
        }, for: .primaryActionTriggered)

        let buttons = UIStackView(arrangedSubviews: [returnButton, completeButton])
        buttons.spacing = DGSpace.s2
        buttons.dgAdaptAxisForDynamicType(normalAlignment: .fill, accessibilityAlignment: .fill) { [weak buttons] isAccessibility in
            buttons?.distribution = isAccessibility ? .fill : .fillEqually
        }

        let stack = UIStackView(arrangedSubviews: [topRow, buttons])
        stack.axis = .vertical
        stack.spacing = DGSpace.s3
        addSubview(stack)
        stack.pin(to: self, insets: NSDirectionalEdgeInsets(top: DGSpace.s3, leading: DGSpace.s3, bottom: DGSpace.s3, trailing: DGSpace.s3))
        isHidden = true

        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: ConsultationBarView, _: UITraitCollection) in
            self.updateDarkStageChrome()
        }
        transparencyObserver = NotificationCenter.default.addObserver(
            forName: UIAccessibility.reduceTransparencyStatusDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated { self?.updateDarkStageChrome() }
        }
        updateDarkStageChrome()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        if let transparencyObserver { NotificationCenter.default.removeObserver(transparencyObserver) }
    }

    private func updateDarkStageChrome() {
        let hc = traitCollection.accessibilityContrast == .high
        let reduceTransparency = UIAccessibility.isReduceTransparencyEnabled
        backgroundColor = reduceTransparency
            ? (hc ? DGLiquidPalette.stageCardOpaqueHighContrast : DGLiquidPalette.stageCardOpaque)
            : (hc ? DGLiquidPalette.stageCardFillHighContrast : DGLiquidPalette.stageCardFill)
        layer.borderWidth = hc ? 1 : 0.5
        layer.borderColor = (hc ? DGLiquidPalette.stageCardRimHighContrast : DGLiquidPalette.stageCardRim).cgColor
        var returnCfg = returnButton.configuration ?? .filled()
        returnCfg.baseBackgroundColor = reduceTransparency
            ? (hc ? DGLiquidPalette.stageGlassOpaqueHighContrast : DGLiquidPalette.stageGlassOpaque)
            : (hc ? DGLiquidPalette.stageGlassFillHighContrast : DGLiquidPalette.stageGlassFill)
        returnCfg.background.strokeColor = hc ? DGLiquidPalette.stageGlassRimHighContrast : DGLiquidPalette.stageGlassRim
        returnCfg.background.strokeWidth = hc ? 1 : 0.5
        returnButton.configuration = returnCfg
    }

    func render(_ transfer: SupervisedTransfer?, state: AppState) {
        guard let transfer else {
            sourceID = nil
            isHidden = true
            return
        }
        sourceID = transfer.sourceID
        isHidden = false
        let consultName = transfer.consultationID.flatMap { state.calls[$0]?.remoteURI }.map { RemoteParty.name(from: $0) }
            ?? NotificationText.sanitize(transfer.destination)
        let sourceName = state.calls[transfer.sourceID].map { RemoteParty.name(from: $0.remoteURI) } ?? ""
        titleLabel.text = consultName
        subtitleLabel.text = sourceName.isEmpty ? nil : L("Holding \(sourceName)")
        subtitleLabel.isHidden = sourceName.isEmpty
        let phaseState: StatePresentation = switch transfer.phase {
        case .dialing:
            StatePresentation(color: DGColor.accent, icon: .spinner, text: L("Calling to consult"), detail: nil)
        case .ready:
            StatePresentation(color: DGColor.stateOk, icon: .symbol("arrow.turn.up.right"), text: L("Consulting"), detail: nil)
        case .transferring:
            StatePresentation(color: DGColor.accent, icon: .spinner, text: L("Completing transfer\u{2026}"), detail: nil)
        case .failed:
            StatePresentation(color: DGColor.stateError, icon: .symbol("exclamationmark.triangle.fill"), text: L("Return to caller"), detail: nil)
        }
        badge.apply(phaseState)
        completeButton.isEnabled = transfer.canComplete
        returnButton.isEnabled = transfer.canCancel
    }
}
