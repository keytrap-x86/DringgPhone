import DringgAppCore
import DringgKit
import UIKit
import UniformTypeIdentifiers

/// Settings > Background calls (PUSH-002, ADR 0014): the push gateway account, its CA certificate and the push status.
/// Off by default. The gateway account is an ordinary account entry (shown in the Accounts list too), flagged "via gateway":
/// TLS, SRTP mandatory, carrying this iPhone's push token. It replaces nothing: other accounts keep registering as before.
@MainActor
final class BackgroundCallsViewController: UIViewController, UIDocumentPickerDelegate {
    private let env: AppEnvironment
    private var controller: BackgroundCallsController { env.backgroundCalls }
    private let noticeBanner = NoticeView()
    private let enabledSwitch = UISwitch()
    private let address = FormTextField(placeholder: "gateway.example.net:5061")
    private let username = FormTextField(placeholder: L("Push server username"))
    private let password = FormTextField(placeholder: L("Push server password"), secure: true)
    private let certLabel = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
    private let setupHelpToggle = UIButton(configuration: .plain())
    private let certNote = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
    private var setupHelpExpanded = false
    private let statusLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
    private var removeButton: UIButton!
    private var observation: ObservationLoop?
    private nonisolated(unsafe) var timer: Timer?
    private var initialEnabled = false
    private var initialAddress = ""
    private var initialUsername = ""
    private var saving = false
    private var deleting = false

    var isDirty: Bool {
        enabledSwitch.isOn != initialEnabled ||
            (address.text ?? "") != initialAddress ||
            (username.text ?? "") != initialUsername ||
            !(password.text ?? "").isEmpty
    }

    static var explanation: String { L("Keep this iPhone able to ring for incoming calls even when Dringg Phone is closed. Your push server receives calls on your behalf and wakes this phone when a call arrives.") }

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
        title = L("Background calls")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    deinit {
        timer?.invalidate()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = DGLiquidPalette.canvas
        navigationItem.largeTitleDisplayMode = .never
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: L("Save"), primaryAction: UIAction { [weak self] _ in self?.save() })

        let s = controller.settings
        enabledSwitch.isOn = s.enabled
        enabledSwitch.accessibilityLabel = L("Enable background calls")
        let initialAddr = s.host.isEmpty ? "" : (s.port == GatewaySettings.defaultPort ? s.host : s.domain)
        address.text = initialAddr
        address.keyboardType = .URL
        username.text = s.username
        password.textContentType = .password
        initialEnabled = s.enabled
        initialAddress = initialAddr
        initialUsername = s.username
        enabledSwitch.addAction(UIAction { [weak self] _ in self?.updateFormControls() }, for: .valueChanged)
        for tf in [address, username, password] {
            tf.addAction(UIAction { [weak self] _ in self?.updateFormControls() }, for: .editingChanged)
        }

        noticeBanner.isHidden = true
        let intro = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        intro.text = Self.explanation
        let toggleRow = UIStackView.dgSwitchRow(title: L("Enable background calls"), toggle: enabledSwitch)
        let passwordField = FormField(title: L("Password"), control: password)
        passwordField.setHint(controller.gatewayProfile == nil ? L("Saved securely in iPhone Keychain.") : L("Leave empty to keep the saved password."))
        let addressField = FormField(title: L("Push server address"), control: address)
        addressField.setHint(L("Provided by your phone administrator. Uses port 5061 by default."))

        let importCert = UIButton(configuration: .bordered(), primaryAction: UIAction(title: L("Import certificate file")) { [weak self] _ in self?.pickCertificate() })
        let pasteCert = UIButton(configuration: .bordered(), primaryAction: UIAction(title: L("Paste certificate text")) { [weak self] _ in self?.pastePEM() })
        for b in [importCert, pasteCert] {
            b.titleLabel?.adjustsFontForContentSizeCategory = true
            b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            b.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        }
        let certButtons = UIStackView(arrangedSubviews: [importCert, pasteCert])
        certButtons.spacing = DGSpace.s2
        certButtons.dgAdaptAxisForDynamicType(normalAlignment: .fill, accessibilityAlignment: .fill) { [weak certButtons] isAccessibility in
            certButtons?.distribution = isAccessibility ? .fill : .fillEqually
        }
        certNote.text = L("Your phone administrator provides this certificate so Dringg Phone can verify your push server securely. After installing it, restart Dringg Phone for it to take effect.")
        certNote.isHidden = true
        setupHelpToggle.contentHorizontalAlignment = .leading
        setupHelpToggle.tintColor = DGLiquidPalette.inkSecondary
        setupHelpToggle.titleLabel?.adjustsFontForContentSizeCategory = true
        setupHelpToggle.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        setupHelpToggle.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        setupHelpToggle.addAction(UIAction { [weak self] _ in
            MainActor.assumeIsolated { self?.toggleSetupHelp() }
        }, for: .touchUpInside)
        updateSetupHelpToggle()

        let remove = UIButton(configuration: .plain(), primaryAction: UIAction(title: L("Remove push server account")) { [weak self] _ in self?.removeAccount() })
        remove.tintColor = DGLiquidPalette.missedText
        remove.titleLabel?.adjustsFontForContentSizeCategory = true
        remove.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        remove.widthAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
        removeButton = remove

        let stack = UIStackView(arrangedSubviews: [noticeBanner, intro, toggleRow, addressField, FormField(title: L("Username"), control: username),
                                                   passwordField, UILabel.dgSectionHeading(L("Server certificate")), certLabel, certButtons, setupHelpToggle, certNote,
                                                   UILabel.dgSectionHeading(L("Status")), statusLabel, remove])
        stack.axis = .vertical
        stack.spacing = DGSpace.s3
        stack.setCustomSpacing(DGSpace.s5, after: passwordField)
        stack.setCustomSpacing(DGSpace.s5, after: certNote)
        let scroll = UIScrollView()
        scroll.keyboardDismissMode = .interactive
        view.addSubview(scroll)
        scroll.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            scroll.topAnchor.constraint(equalTo: view.topAnchor), scroll.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),
            scroll.leadingAnchor.constraint(equalTo: view.leadingAnchor), scroll.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            stack.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor, constant: DGSpace.s4),
            stack.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s6),
            stack.leadingAnchor.constraint(equalTo: view.readableContentGuide.leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: view.readableContentGuide.trailingAnchor),
        ])
        updateFormControls()
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        timer?.invalidate()
        timer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in MainActor.assumeIsolated { self?.render() } }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        navigationController?.interactivePopGestureRecognizer?.isEnabled = true
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        timer?.invalidate(); timer = nil
    }

    private func updateFormControls() {
        let busy = saving || deleting
        navigationItem.rightBarButtonItem?.isEnabled = !busy
        removeButton?.isEnabled = !busy
        navigationController?.interactivePopGestureRecognizer?.isEnabled = !(isDirty || busy)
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

    private func toggleSetupHelp() {
        setupHelpExpanded.toggle()
        updateSetupHelpToggle()
    }

    private func updateSetupHelpToggle() {
        var cfg = UIButton.Configuration.plain()
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 2, trailing: 0)
        cfg.title = L("Setup help")
        cfg.image = UIImage(systemName: setupHelpExpanded ? "chevron.down" : "chevron.right")
        cfg.imagePadding = DGSpace.s1
        cfg.preferredSymbolConfigurationForImage = UIImage.SymbolConfiguration(textStyle: .caption1)
        setupHelpToggle.configuration = cfg
        certNote.isHidden = !setupHelpExpanded
    }

    private func render() {
        if let profile = controller.gatewayProfile,
           let reg = env.store.state.registration(of: profile),
           let notice = RegistrationNotice.make(state: reg.registration, sipStatus: reg.lastSIPStatus, reason: reg.lastReason, network: env.store.state.network) {
            noticeBanner.apply(
                kind: notice.kind == .rejected ? .error : .warn,
                text: notice.text,
                technicalDetail: notice.technicalDetail,
                symbol: notice.kind == .offline ? "wifi.slash" : nil
            )
            noticeBanner.isHidden = false
        } else {
            noticeBanner.isHidden = true
        }
        certLabel.text = controller.caInstalled ? L("Status: Installed") : L("Status: Not installed")
        statusLabel.text = controller.status.lines(now: Date()).map { "\($0.0): \($0.1)" }.joined(separator: "\n")
    }

    private func save() {
        guard !saving, !deleting else { return }
        view.endEditing(true)
        var split: (host: String, port: UInt16)? = GatewaySettings.split(address: address.text ?? "")
        if split == nil, !enabledSwitch.isOn { split = (host: "", port: GatewaySettings.defaultPort) }
        guard let split else {
            showError(PresentableError(title: L("Background calls"), detail: L("Enter the server address, for example gateway.example.net or gateway.example.net:5061.")))
            return
        }
        var s = controller.settings
        s.enabled = enabledSwitch.isOn
        s.host = split.host
        s.port = split.port
        s.username = (username.text ?? "").trimmingCharacters(in: .whitespaces)
        let pw = password.text
        saving = true
        updateFormControls()
        Task {
            let err = await controller.save(s, password: pw)
            saving = false
            if let err {
                updateFormControls()
                showError(err)
                return
            }
            password.text = ""
            initialEnabled = s.enabled
            initialAddress = s.host.isEmpty ? "" : (s.port == GatewaySettings.defaultPort ? s.host : s.domain)
            initialUsername = s.username
            updateFormControls()
            navigationController?.popViewController(animated: true)
        }
    }

    private func removeAccount() {
        guard !saving, !deleting else { return }
        let a = UIAlertController(title: L("Remove the push server account?"),
                                  message: L("Background calls are turned off and the saved password is removed from this iPhone."),
                                  preferredStyle: .alert)
        a.addAction(UIAlertAction(title: L("Remove"), style: .destructive) { [weak self] _ in
            guard let self, !self.saving, !self.deleting else { return }
            self.deleting = true
            self.updateFormControls()
            Task {
                if let e = await self.controller.removeGatewayAccount() {
                    self.showError(e)
                } else {
                    self.enabledSwitch.isOn = false
                    self.initialEnabled = false
                }
                self.deleting = false
                self.updateFormControls()
            }
        })
        a.addAction(UIAlertAction(title: L("Cancel"), style: .cancel))
        present(a, animated: true)
    }

    // MARK: certificate

    private func pickCertificate() {
        let types: [UTType] = [.x509Certificate, UTType(filenameExtension: "crt") ?? .data, UTType(filenameExtension: "pem") ?? .data, .data]
        let picker = UIDocumentPickerViewController(forOpeningContentTypes: types, asCopy: true)
        picker.delegate = self
        picker.allowsMultipleSelection = false
        present(picker, animated: true)
    }

    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        guard let url = urls.first else { return }
        Task {
            let data = await Task.detached(priority: .userInitiated) { () -> Data in
                defer { try? FileManager.default.removeItem(at: url) }
                guard let handle = try? FileHandle(forReadingFrom: url) else { return Data() }
                defer { try? handle.close() }
                let maxBytes = 256 * 1024 + 1
                var buf = Data()
                while buf.count < maxBytes {
                    guard let chunk = try? handle.read(upToCount: min(64 * 1024, maxBytes - buf.count)), !chunk.isEmpty else { break }
                    buf.append(chunk)
                }
                return buf
            }.value
            if let e = self.controller.installCertificate(data) { showError(e) } else { render() }
        }
    }

    private func pastePEM() {
        let a = UIAlertController(title: L("Paste server certificate"),
                                  message: L("Paste the full certificate text provided by your phone administrator."),
                                  preferredStyle: .alert)
        a.addTextField { $0.placeholder = "-----BEGIN CERTIFICATE-----\u{2026}"; $0.autocorrectionType = .no; $0.autocapitalizationType = .none }
        a.addAction(UIAlertAction(title: L("Install"), style: .default) { [weak self, weak a] _ in
            guard let self, let text = a?.textFields?.first?.text else { return }
            if let e = self.controller.installCertificate(Data(text.utf8)) { self.showError(e) } else { self.render() }
        })
        a.addAction(UIAlertAction(title: L("Cancel"), style: .cancel))
        present(a, animated: true)
    }
}
