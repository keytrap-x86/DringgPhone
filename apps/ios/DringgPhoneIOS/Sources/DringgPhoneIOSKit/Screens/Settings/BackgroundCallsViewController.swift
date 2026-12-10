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
    private let enabledSwitch = UISwitch()
    private let address = FormTextField(placeholder: "gateway.example.net:5061")
    private let username = FormTextField(placeholder: L("Gateway username"))
    private let password = FormTextField(placeholder: L("Gateway password"), secure: true)
    private let certLabel = UILabel.dg(.body)
    private let statusLabel = UILabel.dg(.caption)
    private var observation: ObservationLoop?
    private var timer: Timer?

    static var explanation: String { L("Background calls let this iPhone ring while Dringg Phone is closed. Your own push gateway (see the project's infrastructure/push-gateway) stays registered at your SIP provider and wakes the phone with a push for every call. This adds ONE account, \u{201C}Background calls (gateway)\u{201D}, that signs in to the gateway over TLS with mandatory SRTP and sends it this iPhone's push token. It does not replace or turn off any other account: turn off a direct account to the same provider yourself if it should not ring twice.") }

    init(env: AppEnvironment) {
        self.env = env
        super.init(nibName: nil, bundle: nil)
        title = L("Background calls")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .dg(DGColor.bg)
        navigationItem.largeTitleDisplayMode = .never
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: L("Save"), primaryAction: UIAction { [weak self] _ in self?.save() })

        let s = controller.settings
        enabledSwitch.isOn = s.enabled
        enabledSwitch.accessibilityLabel = L("Background calls")
        address.text = s.host.isEmpty ? "" : (s.port == GatewaySettings.defaultPort ? s.host : s.domain)
        address.keyboardType = .URL
        username.text = s.username
        password.textContentType = .password

        let intro = UILabel.dg(.caption, color: DGColor.textSecondary)
        intro.text = Self.explanation
        let toggleRow = UIStackView(arrangedSubviews: [UILabel.dg(.body).with { $0.text = L("Use the push gateway") }, enabledSwitch])
        toggleRow.alignment = .center
        let passwordField = FormField(title: L("Password"), control: password)
        passwordField.setHint(controller.gatewayProfile == nil ? L("Stored in the iPhone Keychain.") : L("Leave empty to keep the saved password."))
        let addressField = FormField(title: L("Gateway address (host:port)"), control: address)
        addressField.setHint(L("The gateway's PUBLIC_ADDRESS and PUBLIC_TLS_PORT (default 5061)."))

        let certButtons = UIStackView(arrangedSubviews: [
            UIButton(configuration: .bordered(), primaryAction: UIAction(title: L("Import ca.crt\u{2026}")) { [weak self] _ in self?.pickCertificate() }),
            UIButton(configuration: .bordered(), primaryAction: UIAction(title: L("Paste PEM\u{2026}")) { [weak self] _ in self?.pastePEM() }),
        ])
        certButtons.spacing = DGSpace.s2
        certButtons.distribution = .fillEqually
        let certNote = UILabel.dg(.caption, color: DGColor.textSecondary)
        certNote.text = L("The gateway's own CA (infrastructure/push-gateway/certs/ca/ca.crt). It is trusted for TLS in addition to the iPhone's system certificates; it takes effect the next time Dringg Phone starts.")
        let remove = UIButton(configuration: .plain(), primaryAction: UIAction(title: L("Remove gateway account")) { [weak self] _ in self?.removeAccount() })
        remove.tintColor = .dg(DGColor.stateError)

        func heading(_ t: String) -> UILabel { let l = UILabel.dg(.label, color: DGColor.textSecondary); l.text = t.uppercased(); return l }
        let stack = UIStackView(arrangedSubviews: [intro, toggleRow, addressField, FormField(title: L("Username"), control: username),
                                                   passwordField, heading(L("CA certificate")), certLabel, certButtons, certNote,
                                                   heading(L("Status")), statusLabel, remove])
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
            scroll.topAnchor.constraint(equalTo: view.topAnchor), scroll.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            scroll.leadingAnchor.constraint(equalTo: view.leadingAnchor), scroll.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            stack.topAnchor.constraint(equalTo: scroll.contentLayoutGuide.topAnchor, constant: DGSpace.s4),
            stack.bottomAnchor.constraint(equalTo: scroll.contentLayoutGuide.bottomAnchor, constant: -DGSpace.s6),
            stack.leadingAnchor.constraint(equalTo: view.readableContentGuide.leadingAnchor),
            stack.trailingAnchor.constraint(equalTo: view.readableContentGuide.trailingAnchor),
        ])
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        timer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in MainActor.assumeIsolated { self?.render() } }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        timer?.invalidate(); timer = nil
    }

    private func render() {
        certLabel.text = controller.caInstalled ? L("Installed") : L("Not installed")
        statusLabel.text = controller.status.lines(now: Date()).map { "\($0.0): \($0.1)" }.joined(separator: "\n")
    }

    private func save() {
        view.endEditing(true)
        var split: (host: String, port: UInt16)? = GatewaySettings.split(address: address.text ?? "")
        if split == nil, !enabledSwitch.isOn { split = (host: "", port: GatewaySettings.defaultPort) }
        guard let split else {
            showError(PresentableError(title: L("Background calls"), detail: L("Enter the gateway address as host or host:port.")))
            return
        }
        var s = controller.settings
        s.enabled = enabledSwitch.isOn
        s.host = split.host
        s.port = split.port
        s.username = (username.text ?? "").trimmingCharacters(in: .whitespaces)
        let pw = password.text
        Task {
            if let e = await controller.save(s, password: pw) { showError(e); return }
            password.text = ""
            navigationController?.popViewController(animated: true)
        }
    }

    private func removeAccount() {
        let a = UIAlertController(title: L("Remove the gateway account?"),
                                  message: L("Background calls are turned off and the gateway password is removed from this iPhone."),
                                  preferredStyle: .alert)
        a.addAction(UIAlertAction(title: L("Remove"), style: .destructive) { [weak self] _ in
            guard let self else { return }
            Task {
                if let e = await self.controller.removeGatewayAccount() { self.showError(e) }
                self.enabledSwitch.isOn = false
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
        let a = UIAlertController(title: L("Paste the CA certificate"),
                                  message: L("Paste the whole text from -----BEGIN CERTIFICATE----- to -----END CERTIFICATE-----."),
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

private extension UILabel {
    func with(_ f: (UILabel) -> Void) -> UILabel { f(self); return self }
}
