import DringgAppCore
import DringgKit
import UIKit

/// Collapsible card section for optional settings groups, with explicit VoiceOver expanded/collapsed state.
@MainActor
final class FormDisclosureView: UIView {
    private let header = UIControl()
    private let titleLabel = UILabel.dg(.title, color: DGLiquidPalette.inkPrimary)
    private let summaryLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let chevron = UIImageView(image: UIImage(systemName: "chevron.down"))
    private let bodyStack = UIStackView()

    private(set) var isExpanded: Bool = false {
        didSet { applyExpandedState() }
    }

    init(title: String, summary: String, accessibilityIdentifier: String, arrangedSubviews: [UIView]) {
        super.init(frame: .zero)
        backgroundColor = DGLiquidPalette.card
        layer.cornerRadius = 16
        layer.cornerCurve = .continuous
        let updateBorder: @MainActor (FormDisclosureView) -> Void = { v in
            let hc = v.traitCollection.accessibilityContrast == .high
            v.layer.borderWidth = hc ? 1 : 0.5
            v.layer.borderColor = (hc ? DGLiquidPalette.highContrastBorder : DGLiquidPalette.hairline)
                .resolvedColor(with: v.traitCollection).cgColor
        }
        updateBorder(self)
        clipsToBounds = true
        registerForTraitChanges([UITraitUserInterfaceStyle.self, UITraitAccessibilityContrast.self]) { (self: FormDisclosureView, _: UITraitCollection) in
            updateBorder(self)
        }

        titleLabel.text = title
        summaryLabel.text = summary
        let textStack = UIStackView(arrangedSubviews: [titleLabel, summaryLabel])
        textStack.axis = .vertical
        textStack.spacing = 2
        textStack.isUserInteractionEnabled = false

        chevron.tintColor = DGLiquidPalette.inkSecondary
        chevron.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .body, scale: .small)
        chevron.setContentHuggingPriority(.required, for: .horizontal)
        chevron.setContentCompressionResistancePriority(.required, for: .horizontal)
        chevron.isUserInteractionEnabled = false

        let headerRow = UIStackView(arrangedSubviews: [textStack, chevron])
        headerRow.alignment = .center
        headerRow.spacing = DGSpace.s3
        headerRow.isUserInteractionEnabled = false

        header.addSubview(headerRow)
        headerRow.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            header.heightAnchor.constraint(greaterThanOrEqualToConstant: 64),
            headerRow.topAnchor.constraint(equalTo: header.topAnchor, constant: DGSpace.s3),
            headerRow.bottomAnchor.constraint(equalTo: header.bottomAnchor, constant: -DGSpace.s3),
            headerRow.leadingAnchor.constraint(equalTo: header.leadingAnchor, constant: DGSpace.s4),
            headerRow.trailingAnchor.constraint(equalTo: header.trailingAnchor, constant: -DGSpace.s4),
        ])
        header.isAccessibilityElement = true
        header.accessibilityTraits = .button
        header.accessibilityIdentifier = accessibilityIdentifier
        header.accessibilityLabel = "\(title). \(summary)"
        header.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.setExpanded(!self.isExpanded)
        }, for: .touchUpInside)

        bodyStack.axis = .vertical
        bodyStack.spacing = DGSpace.s4
        bodyStack.isLayoutMarginsRelativeArrangement = true
        bodyStack.directionalLayoutMargins = NSDirectionalEdgeInsets(top: 0, leading: DGSpace.s4, bottom: DGSpace.s4, trailing: DGSpace.s4)
        for subview in arrangedSubviews {
            bodyStack.addArrangedSubview(subview)
        }

        let container = UIStackView(arrangedSubviews: [header, bodyStack])
        container.axis = .vertical
        addSubview(container)
        container.pin(to: self)
        applyExpandedState()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func setExpanded(_ expanded: Bool) {
        guard isExpanded != expanded else { return }
        isExpanded = expanded
    }

    private func applyExpandedState() {
        bodyStack.isHidden = !isExpanded
        chevron.transform = isExpanded ? CGAffineTransform(rotationAngle: .pi) : .identity
        header.accessibilityValue = isExpanded ? L("Expanded") : L("Collapsed")
    }
}

/// Add/edit account form. All rules are the shared `AccountForm` (required fields, core byte limits, TLS unavailable with the
/// engine's reason, SRTP-without-TLS opt-in); saving is `AppStore.saveAccount`. The password field is never pre-filled.
@MainActor
final class AccountFormViewController: UIViewController {
    private struct FormSnapshot: Equatable {
        let displayName: String
        let username: String
        let domain: String
        let authUsername: String
        let outboundProxy: String
        let transport: StoredTransport
        let srtp: StoredSRTP
        let allowInsecureSRTP: Bool
        let expiry: String
        let enabled: Bool
        let parkTemplate: String
        let parkSlots: String
        let pickupCode: String
    }

    private let env: AppEnvironment
    private var form: AccountForm
    private let editedProfile: AccountProfile?
    private let initialSnapshot: FormSnapshot
    private var touched: Set<AccountForm.Field> = []
    private var saving = false
    private var deleting = false
    private var saveError: PresentableError?
    private var deleteButton: UIButton?

    private let errorNotice = NoticeView()
    private let blockedHint = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private let displayName = FormTextField(placeholder: L("Optional"))
    private let username = FormTextField(placeholder: L("For example 1003"))
    private let password: FormTextField
    private let domain = FormTextField(placeholder: L("sip.example.com or host:port"))
    private let authUsername = FormTextField(placeholder: L("Optional, if different from the user name"))
    private let outboundProxy = FormTextField(placeholder: L("Optional"))
    private let transport = UISegmentedControl(items: StoredTransport.allCases.map(\.label))
    private let srtp = UISegmentedControl(items: StoredSRTP.allCases.map(\.label))
    private let insecureSwitch = UISwitch()
    private let insecureWarning = NoticeView()
    private let expiry = FormTextField(placeholder: L("Default"))
    private let enabledSwitch = UISwitch()
    private var fields: [AccountForm.Field: FormField] = [:]
    private var insecureRow: UIStackView!
    private var advancedSipDisclosure: FormDisclosureView!
    private var pbxDisclosure: FormDisclosureView!
    /// "Move to device" (park template + slot range) and call pickup (code): per-account, validated by the shared
    /// `HandoffSettingsForm`, saved with the account (app preferences, not the core database).
    private var handoffForm: HandoffSettingsForm
    private let parkTemplate = FormTextField(placeholder: L("Optional"))
    private let parkSlots = FormTextField(placeholder: L("Optional"))
    private let pickupCode = FormTextField(placeholder: L("Optional"))
    private var handoffFields: [HandoffSettingsForm.Field: FormField] = [:]
    private var handoffTouched: Set<HandoffSettingsForm.Field> = []

    private var hasCustomAdvancedSip: Bool {
        form.transport != .udp ||
            form.srtp != .disabled ||
            form.allowInsecureSRTP ||
            !form.authUsername.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
            !form.outboundProxy.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
            !form.expiry.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
            !form.enabled
    }

    private var hasAdvancedSipProblem: Bool {
        let group: Set<AccountForm.Field> = [.transport, .srtp, .authUsername, .outboundProxy, .expiry]
        return form.problems.contains { group.contains($0.field) }
    }

    private var hasCustomPbx: Bool {
        !handoffForm.parkTemplate.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
            !handoffForm.parkSlots.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
            !handoffForm.pickupCode.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var hasPbxProblem: Bool {
        !handoffForm.problems.isEmpty
    }

    var isDirty: Bool {
        !form.password.isEmpty || currentSnapshot != initialSnapshot
    }

    private var currentSnapshot: FormSnapshot {
        FormSnapshot(
            displayName: form.displayName,
            username: form.username,
            domain: form.domain,
            authUsername: form.authUsername,
            outboundProxy: form.outboundProxy,
            transport: form.transport,
            srtp: form.srtp,
            allowInsecureSRTP: form.allowInsecureSRTP,
            expiry: form.expiry,
            enabled: form.enabled,
            parkTemplate: handoffForm.parkTemplate,
            parkSlots: handoffForm.parkSlots,
            pickupCode: handoffForm.pickupCode
        )
    }

    init(env: AppEnvironment, editing: AccountProfile?) {
        self.env = env
        self.editedProfile = editing
        let store = env.store
        let initialForm: AccountForm
        if let p = editing {
            initialForm = AccountForm(editing: p.settings, tlsAvailable: store.tlsAvailable, tlsUnavailableReason: store.tlsUnavailableReason)
        } else {
            initialForm = AccountForm(tlsAvailable: store.tlsAvailable, tlsUnavailableReason: store.tlsUnavailableReason)
        }
        self.form = initialForm
        password = FormTextField(placeholder: initialForm.passwordPlaceholder, secure: true)
        let initialHandoff = editing.map { HandoffSettingsForm(park: store.handoff.prefs.park($0.id), pickupCode: store.handoff.prefs.pickupCode($0.id)) }
            ?? HandoffSettingsForm()
        self.handoffForm = initialHandoff
        self.initialSnapshot = FormSnapshot(
            displayName: initialForm.displayName,
            username: initialForm.username,
            domain: initialForm.domain,
            authUsername: initialForm.authUsername,
            outboundProxy: initialForm.outboundProxy,
            transport: initialForm.transport,
            srtp: initialForm.srtp,
            allowInsecureSRTP: initialForm.allowInsecureSRTP,
            expiry: initialForm.expiry,
            enabled: initialForm.enabled,
            parkTemplate: initialHandoff.parkTemplate,
            parkSlots: initialHandoff.parkSlots,
            pickupCode: initialHandoff.pickupCode
        )
        super.init(nibName: nil, bundle: nil)
        title = editing == nil ? L("Add Account") : L("Edit Account")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        navigationItem.largeTitleDisplayMode = .never
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: L("Save"), primaryAction: UIAction { [weak self] _ in self?.save() })
        navigationItem.rightBarButtonItem?.style = .done
        errorNotice.announcesChanges = true

        displayName.text = form.displayName
        username.text = form.username
        domain.text = form.domain
        authUsername.text = form.authUsername
        outboundProxy.text = form.outboundProxy
        expiry.text = form.expiry
        expiry.keyboardType = .numberPad
        expiry.addKeyboardDoneButton()
        domain.keyboardType = .URL
        outboundProxy.keyboardType = .URL
        username.textContentType = .username
        password.textContentType = .password
        let eye = UIButton(type: .system)
        eye.setImage(UIImage(systemName: "eye"), for: .normal)
        eye.accessibilityLabel = L("Show password")
        eye.frame = CGRect(x: 0, y: 0, width: DGMobile.touchTarget, height: DGMobile.touchTarget)
        eye.addAction(UIAction { [weak self, weak eye] _ in
            guard let self else { return }
            password.isSecureTextEntry.toggle()
            eye?.setImage(UIImage(systemName: password.isSecureTextEntry ? "eye" : "eye.slash"), for: .normal)
            eye?.accessibilityLabel = password.isSecureTextEntry ? L("Show password") : L("Hide password")
        }, for: .primaryActionTriggered)
        password.rightView = eye
        password.rightViewMode = .always

        for (tf, field) in [(displayName, AccountForm.Field.displayName), (username, .username), (domain, .domain),
                            (authUsername, .authUsername), (outboundProxy, .outboundProxy), (expiry, .expiry)] {
            tf.addAction(UIAction { [weak self, weak tf] _ in self?.textChanged(field, tf?.text ?? "") }, for: .editingChanged)
        }
        password.addAction(UIAction { [weak self] _ in self?.form.password = self?.password.text ?? ""; self?.render() }, for: .editingChanged)

        transport.selectedSegmentIndex = StoredTransport.allCases.firstIndex(of: form.transport) ?? 0
        transport.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        for (i, t) in StoredTransport.allCases.enumerated() { transport.setEnabled(form.isTransportSelectable(t), forSegmentAt: i) }
        transport.addAction(UIAction { [weak self] _ in self?.transportChanged() }, for: .valueChanged)
        srtp.selectedSegmentIndex = StoredSRTP.allCases.firstIndex(of: form.srtp) ?? 0
        srtp.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        srtp.addAction(UIAction { [weak self] _ in self?.srtpChanged() }, for: .valueChanged)
        insecureSwitch.isOn = form.allowInsecureSRTP
        insecureSwitch.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            form.allowInsecureSRTP = insecureSwitch.isOn
            touched.insert(.srtp)
            render()
        }, for: .valueChanged)
        enabledSwitch.isOn = form.enabled
        enabledSwitch.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.form.enabled = self.enabledSwitch.isOn
            self.render()
        }, for: .valueChanged)
        transport.accessibilityLabel = L("Transport")
        srtp.accessibilityLabel = L("SRTP (encrypted audio)")

        func field(_ title: String, _ f: AccountForm.Field?, _ control: UIView) -> FormField {
            let ff = FormField(title: title, control: control)
            if let f { fields[f] = ff }
            return ff
        }
        let passwordField = FormField(title: L("Password"), control: password)
        let transportField = field(L("Transport"), .transport, transport)
        let srtpField = field(L("SRTP (encrypted audio)"), .srtp, srtp)
        insecureRow = UIStackView.dgSwitchRow(title: L("Allow SRTP keys over unencrypted signalling"), toggle: insecureSwitch)
        let enabledRow = UIStackView.dgSwitchRow(title: L("Sign in with this account"), toggle: enabledSwitch)

        parkTemplate.text = handoffForm.parkTemplate
        parkSlots.text = handoffForm.parkSlots
        pickupCode.text = handoffForm.pickupCode
        parkSlots.keyboardType = .numbersAndPunctuation
        pickupCode.keyboardType = .phonePad
        pickupCode.addKeyboardDoneButton()
        parkTemplate.keyboardType = .numbersAndPunctuation
        for (tf, f) in [(parkTemplate, HandoffSettingsForm.Field.parkTemplate), (parkSlots, .parkSlots), (pickupCode, .pickupCode)] {
            tf.addAction(UIAction { [weak self, weak tf] _ in self?.handoffChanged(f, tf?.text ?? "") }, for: .editingChanged)
        }
        let moveTitle = UILabel.dg(.title, color: DGLiquidPalette.inkPrimary)
        moveTitle.text = HandoffSettingsForm.sectionTitle
        moveTitle.accessibilityTraits = .header
        let moveHelp = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        moveHelp.text = HandoffSettingsForm.sectionHelp
        let templateField = FormField(title: HandoffSettingsForm.templateLabel, control: parkTemplate)
        templateField.setHint(HandoffSettingsForm.templateHelp)
        let slotsField = FormField(title: HandoffSettingsForm.slotsLabel, control: parkSlots)
        slotsField.setHint(HandoffSettingsForm.slotsHelp)
        let pickupField = FormField(title: HandoffSettingsForm.pickupLabel, control: pickupCode)
        pickupField.setHint(HandoffSettingsForm.pickupHelp)
        handoffFields = [.parkTemplate: templateField, .parkSlots: slotsField, .pickupCode: pickupField]

        advancedSipDisclosure = FormDisclosureView(
            title: L("Advanced SIP & security"),
            summary: L("Transport, SRTP, proxy, expiry"),
            accessibilityIdentifier: "form-advanced-sip",
            arrangedSubviews: [
                transportField,
                srtpField, insecureRow, insecureWarning,
                field(L("Authentication name"), .authUsername, authUsername),
                field(L("Outbound proxy"), .outboundProxy, outboundProxy),
                field(L("Registration interval (seconds)"), .expiry, expiry),
                enabledRow,
            ]
        )
        pbxDisclosure = FormDisclosureView(
            title: L("PBX & call handoff"),
            summary: L("Park slots, call pickup code"),
            accessibilityIdentifier: "form-pbx-handoff",
            arrangedSubviews: [
                moveTitle, moveHelp, templateField, slotsField, pickupField,
            ]
        )
        advancedSipDisclosure.setExpanded(hasCustomAdvancedSip || hasAdvancedSipProblem)
        pbxDisclosure.setExpanded(hasCustomPbx || hasPbxProblem)

        let content = UIStackView(arrangedSubviews: [
            errorNotice, blockedHint,
            field(L("Name"), .displayName, displayName),
            field(L("User name"), .username, username),
            field(L("Server"), .domain, domain),
            passwordField,
            advancedSipDisclosure,
            pbxDisclosure,
        ])
        content.axis = .vertical
        content.spacing = DGSpace.s4
        if editedProfile != nil {
            var cfg = UIButton.Configuration.bordered()
            cfg.baseForegroundColor = DGLiquidPalette.missedText
            cfg.title = L("Delete Account")
            let delete = UIButton(configuration: cfg, primaryAction: UIAction { [weak self] _ in self?.confirmDelete() })
            delete.titleLabel?.adjustsFontForContentSizeCategory = true
            delete.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            deleteButton = delete
            content.addArrangedSubview(delete)
        }
        let scroll = UIScrollView()
        scroll.keyboardDismissMode = .interactive
        view.addSubview(scroll)
        scroll.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(content)
        content.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            scroll.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            scroll.topAnchor.constraint(equalTo: view.topAnchor),
            scroll.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),
            content.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor, constant: DGSpace.s4),
            content.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s6),
            content.leadingAnchor.constraint(equalTo: view.readableContentGuide.leadingAnchor),
            content.trailingAnchor.constraint(equalTo: view.readableContentGuide.trailingAnchor),
        ])
        render()
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        navigationController?.interactivePopGestureRecognizer?.isEnabled = true
    }

    private func updateNavigationGuard() {
        let busy = saving || deleting
        let guardBack = isDirty || busy
        navigationController?.interactivePopGestureRecognizer?.isEnabled = !guardBack
        if isDirty {
            let cancelItem = UIBarButtonItem(title: L("Cancel"), primaryAction: UIAction { [weak self] _ in
                self?.confirmDiscard()
            })
            cancelItem.isEnabled = !busy
            navigationItem.leftBarButtonItem = cancelItem
        } else {
            navigationItem.leftBarButtonItem = nil
        }
    }

    private func confirmDiscard() {
        guard !saving && !deleting else { return }
        let alert = UIAlertController(title: L("Discard changes?"), message: L("You have unsaved changes."), preferredStyle: .alert)
        alert.addAction(UIAlertAction(title: L("Keep Editing"), style: .cancel))
        alert.addAction(UIAlertAction(title: L("Discard"), style: .destructive) { [weak self] _ in
            self?.navigationController?.popViewController(animated: true)
        })
        present(alert, animated: true)
    }

    private func textChanged(_ field: AccountForm.Field, _ text: String) {
        switch field {
        case .displayName: form.displayName = text
        case .username: form.username = text
        case .domain: form.domain = text
        case .authUsername: form.authUsername = text
        case .outboundProxy: form.outboundProxy = text
        case .expiry: form.expiry = text
        case .transport, .srtp: break
        }
        touched.insert(field)
        saveError = nil
        render()
    }

    private func handoffChanged(_ field: HandoffSettingsForm.Field, _ text: String) {
        switch field {
        case .parkTemplate: handoffForm.parkTemplate = text
        case .parkSlots: handoffForm.parkSlots = text
        case .pickupCode: handoffForm.pickupCode = text
        }
        handoffTouched.insert(field)
        saveError = nil
        render()
    }

    private func transportChanged() {
        form.transport = StoredTransport.allCases[transport.selectedSegmentIndex]
        touched.insert(.transport)
        render()
    }

    private func srtpChanged() {
        form.srtp = StoredSRTP.allCases[srtp.selectedSegmentIndex]
        touched.insert(.srtp)
        render()
    }

    private func render() {
        let advancedProblem = hasAdvancedSipProblem
        let pbxProblem = hasPbxProblem
        if advancedProblem {
            advancedSipDisclosure.setExpanded(true)
        }
        if pbxProblem {
            pbxDisclosure.setExpanded(true)
        }
        for (f, ff) in fields {
            let show = touched.contains(f) || f == .transport || (advancedProblem && [.srtp, .authUsername, .outboundProxy, .expiry].contains(f))
            ff.setError(show ? form.problem(f) : nil)
        }
        fields[.transport]?.setHint(form.tlsAvailable ? SignallingSecurity.make(form.transport).text + ". " + SignallingSecurity.make(form.transport).detail
                                                      : form.tlsUnavailableExplanation)
        fields[.srtp]?.setHint(form.srtpNeedsInsecureOptIn ? nil : (form.transport == .tls && form.srtp != .disabled ? L("The keys travel inside the encrypted signalling.") : nil))
        insecureRow.isHidden = !form.srtpNeedsInsecureOptIn
        insecureWarning.isHidden = !(form.srtpNeedsInsecureOptIn && form.allowInsecureSRTP)
        insecureWarning.apply(kind: .warn, text: AccountForm.insecureSRTPWarning)
        if let e = saveError {
            errorNotice.apply(kind: .error, text: e.title, detail: e.detail)
            errorNotice.isHidden = false
        } else {
            errorNotice.isHidden = true
        }
        for (f, ff) in handoffFields {
            let show = handoffTouched.contains(f) || pbxProblem
            ff.setError(show ? handoffForm.problem(f) : nil)
        }
        let reason = saving ? L("Saving\u{2026}") : (form.saveBlockedReason ?? handoffForm.problems.first?.message)
        blockedHint.text = reason.map { L("To save: \($0)") }
        blockedHint.isHidden = reason == nil || saving
        navigationItem.rightBarButtonItem?.isEnabled = form.canSave && handoffForm.canSave && !saving && !deleting
        navigationItem.rightBarButtonItem?.accessibilityHint = reason
        deleteButton?.isEnabled = !saving && !deleting
        updateNavigationGuard()
    }

    private func save() {
        guard form.canSave, handoffForm.canSave, !saving, !deleting else { return }
        saving = true
        render()
        let settings = form.settings()
        let pw = form.password.isEmpty ? nil : form.password
        let handoffForm = self.handoffForm
        Task {
            let error = await env.store.saveAccount(settings, password: pw)
            saving = false
            if error == nil { _ = env.store.handoff.saveSettings(handoffForm, for: settings.id) }
            if let error {
                saveError = error
                render()
            } else {
                form.password = ""
                navigationController?.popViewController(animated: true)
            }
        }
    }

    private func confirmDelete() {
        guard let p = editedProfile, !saving, !deleting else { return }
        let a = UIAlertController(title: L("Delete \u{201C}\(p.settings.title)\u{201D}?"),
                                  message: L("The account and its saved password are removed from this iPhone."), preferredStyle: .alert)
        a.addAction(UIAlertAction(title: L("Delete"), style: .destructive) { [weak self] _ in
            guard let self, !self.saving, !self.deleting else { return }
            self.deleting = true
            self.render()
            Task {
                if let e = await self.env.store.deleteAccount(p.id) {
                    self.deleting = false
                    self.saveError = e
                    self.render()
                } else {
                    self.deleting = false
                    self.navigationController?.popViewController(animated: true)
                }
            }
        })
        a.addAction(UIAlertAction(title: L("Cancel"), style: .cancel))
        present(a, animated: true)
    }

    // MARK: screenshot / test support (simulator)

    #if targetEnvironment(simulator)
    /// Fills the form through its controls' handlers exactly as typing would, then taps Save (registration check scene).
    func fillAndSaveForTest(username u: String, domain d: String, password p: String, transport t: StoredTransport,
                            srtp s: StoredSRTP, allowInsecure: Bool) -> String? {
        username.text = u; textChanged(.username, u)
        domain.text = d; textChanged(.domain, d)
        password.text = p; form.password = p
        transport.selectedSegmentIndex = StoredTransport.allCases.firstIndex(of: t) ?? 0; transportChanged()
        srtp.selectedSegmentIndex = StoredSRTP.allCases.firstIndex(of: s) ?? 0; srtpChanged()
        insecureSwitch.isOn = allowInsecure; insecureSwitch.sendActions(for: .valueChanged)
        guard navigationItem.rightBarButtonItem?.isEnabled == true else { return form.saveBlockedReason ?? L("Save disabled") }
        save()
        return nil
    }
    #endif

    /// Fills the form and marks the fields as edited, so validation messages show (screenshot script only).
    func fillForScreenshot(username u: String, domain d: String, srtp s: StoredSRTP) {
        username.text = u; textChanged(.username, u)
        domain.text = d; textChanged(.domain, d)
        srtp.selectedSegmentIndex = StoredSRTP.allCases.firstIndex(of: s) ?? 0
        srtpChanged()
    }
}
