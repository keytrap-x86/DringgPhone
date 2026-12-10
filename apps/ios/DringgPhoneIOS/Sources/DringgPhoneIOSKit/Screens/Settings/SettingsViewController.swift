import DringgAppCore
import DringgKit
import UIKit

/// Settings tab (a screen of the main navigation on mobile): Accounts, Calling & Audio, General, Diagnostics & About.
@MainActor
final class SettingsViewController: UITableViewController {
    private enum Section: Int, CaseIterable { case accounts, callingAndAudio, general, diagnosticsAndAbout }
    private let env: AppEnvironment
    private var observation: ObservationLoop?
    private var profiles: [AccountProfile] = []
    private var snapshotKey = ""

    static var incomingTitle: String { L("Without Background calls, calls are received only while Dringg Phone is open.") }
    static var incomingDetail: String { L("iPhone stops apps shortly after they leave the screen. Waking the app for a call needs a push: set up your own push gateway under Background calls. Otherwise calls ring while Dringg Phone is open, and when you return to the app it signs in again at once.") }

    init(env: AppEnvironment) {
        self.env = env
        super.init(style: .insetGrouped)
        title = L("Settings")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.backgroundColor = .dg(DGColor.bg)
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "cell")
        observation = ObservationLoop { [weak self] in self?.render() }
    }

    private func render() {
        let s = env.store.state
        profiles = s.profiles
        _ = env.preferences.appearance
        _ = env.store.storageIssues
        _ = env.store.persistence
        // Rebuild when anything shown changed (accounts, registration, network, appearance, storage).
        let key = "\(s.profiles)\(s.accounts)\(s.network)\(env.preferences.appearance)\(env.store.storageIssues)\(env.store.persistence)\(s.engine)\(env.backgroundCalls.settings.enabled)\(String(describing: env.store.hostedGateway.snapshot))\(String(describing: env.store.hostedGateway.problem))"
        if key != snapshotKey { snapshotKey = key; tableView.reloadData() }
        let nav = env.navigation
        if let id = nav.accountToEdit {
            nav.accountToEdit = nil
            if let p = s.profiles.first(where: { $0.id == id }) { openForm(editing: p) }
        }
        if nav.addAccountRequested {
            nav.addAccountRequested = false
            openForm(editing: nil)
        }
    }

    private func openForm(editing p: AccountProfile?) {
        navigationController?.popToRootViewController(animated: false)
        navigationController?.pushViewController(AccountFormViewController(env: env, editing: p), animated: true)
    }

    private var storageLines: [String] {
        var lines = env.store.storageIssues.map { "\($0.title): \($0.detail)" }
        if case .unavailable(_, let reason) = env.store.persistence, lines.isEmpty { lines.append(L("Call history is off: \(reason)")) }
        return lines
    }

    // MARK: table

    override func numberOfSections(in tableView: UITableView) -> Int { Section.allCases.count }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        switch Section(rawValue: section)! {
        case .accounts: profiles.count + 2
        case .callingAndAudio: 2
        case .general: 1
        case .diagnosticsAndAbout: 3 + storageLines.count
        }
    }

    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? {
        switch Section(rawValue: section)! {
        case .accounts: L("Accounts")
        case .callingAndAudio: L("Calling & Audio")
        case .general: L("General")
        case .diagnosticsAndAbout: L("Diagnostics & About")
        }
    }

    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        switch Section(rawValue: section)! {
        case .accounts: L("Passwords are kept in the iPhone Keychain, only on this device.")
        case .callingAndAudio: L("Rings while the app is closed, through your own push gateway. Adds one gateway account; other accounts are unchanged.")
        default: nil
        }
    }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = UITableViewCell(style: .default, reuseIdentifier: nil)
        cell.backgroundColor = .dg(DGColor.surface)
        switch Section(rawValue: indexPath.section)! {
        case .accounts:
            if indexPath.row < profiles.count { return accountCell(profiles[indexPath.row]) }
            if indexPath.row == profiles.count {
                var c = cell.defaultContentConfiguration()
                c.text = L("Add Account\u{2026}")
                c.textProperties.color = .dg(DGColor.accent)
                c.image = UIImage(systemName: "plus.circle.fill")
                cell.contentConfiguration = c
                cell.accessibilityTraits = .button
                return cell
            }
            var c = UIListContentConfiguration.subtitleCell()
            c.text = L("Hosted devices")
            c.secondaryText = L("See which device receives calls for each SIP account.")
            c.image = UIImage(systemName: "desktopcomputer")
            cell.contentConfiguration = c
            cell.accessoryType = .disclosureIndicator
        case .callingAndAudio:
            if indexPath.row == 0 {
                var c = UIListContentConfiguration.valueCell()
                c.text = L("Background calls")
                c.image = UIImage(systemName: "bell.badge")
                c.secondaryText = env.backgroundCalls.settings.enabled ? L("On") : L("Off")
                cell.contentConfiguration = c
                cell.accessoryType = .disclosureIndicator
                cell.accessibilityHint = L("Sets up ringing through your push gateway while the app is closed.")
                return cell
            }
            var c = UIListContentConfiguration.subtitleCell()
            c.text = Self.incomingTitle
            c.secondaryText = Self.incomingDetail
            c.image = UIImage(systemName: "phone.badge.waveform")
            c.textProperties.font = DGFont.font(.body)
            c.secondaryTextProperties.font = DGFont.font(.caption)
            c.secondaryTextProperties.color = .dg(DGColor.textSecondary)
            c.textToSecondaryTextVerticalPadding = DGSpace.s1
            cell.contentConfiguration = c
            cell.selectionStyle = .none
        case .general:
            let seg = UISegmentedControl(items: AppearanceMode.allCases.map(\.title))
            seg.selectedSegmentIndex = AppearanceMode.allCases.firstIndex(of: env.preferences.appearance) ?? 0
            seg.addAction(UIAction { [weak self, weak seg] _ in
                guard let seg, let self else { return }
                self.env.preferences.appearance = AppearanceMode.allCases[seg.selectedSegmentIndex]
            }, for: .valueChanged)
            seg.accessibilityLabel = L("Appearance")
            cell.contentView.addSubview(seg)
            seg.translatesAutoresizingMaskIntoConstraints = false
            let m = cell.contentView.layoutMarginsGuide
            NSLayoutConstraint.activate([
                seg.leadingAnchor.constraint(equalTo: m.leadingAnchor), seg.trailingAnchor.constraint(equalTo: m.trailingAnchor),
                seg.topAnchor.constraint(equalTo: m.topAnchor), seg.bottomAnchor.constraint(equalTo: m.bottomAnchor),
                seg.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget - 12),
            ])
            cell.selectionStyle = .none
        case .diagnosticsAndAbout:
            if indexPath.row >= 3 {
                var c = cell.defaultContentConfiguration()
                c.text = storageLines[indexPath.row - 3]
                c.image = UIImage(systemName: "exclamationmark.triangle.fill")
                c.imageProperties.tintColor = .dg(DGColor.stateWarn)
                cell.contentConfiguration = c
                cell.selectionStyle = .none
                return cell
            }
            if indexPath.row == 2 {
                var c = cell.defaultContentConfiguration()
                c.text = L("Diagnostics")
                c.image = UIImage(systemName: "stethoscope")
                cell.contentConfiguration = c
                cell.accessoryType = .disclosureIndicator
                cell.accessibilityHint = L("Shows the engine log, network and registration details to share.")
                return cell
            }
            var c = UIListContentConfiguration.valueCell()
            if indexPath.row == 0 {
                c.text = L("Version")
                let info = Bundle.main.infoDictionary
                c.secondaryText = "\(info?["CFBundleShortVersionString"] as? String ?? "?") (\(info?["CFBundleVersion"] as? String ?? "?"))"
            } else {
                c.text = L("Phone engine")
                switch env.store.state.engine {
                case .starting: c.secondaryText = L("Starting\u{2026}")
                case .running: c.secondaryText = L("Running")
                case .failed: c.secondaryText = L("Failed to start")
                case .stopped: c.secondaryText = L("Stopped")
                }
            }
            c.prefersSideBySideTextAndSecondaryText = !traitCollection.preferredContentSizeCategory.isAccessibilityCategory
            cell.contentConfiguration = c
            cell.selectionStyle = .none
        }
        return cell
    }

    private func accountCell(_ p: AccountProfile) -> UITableViewCell {
        let cell = UITableViewCell(style: .default, reuseIdentifier: nil)
        cell.backgroundColor = .dg(DGColor.surface)
        cell.accessoryType = .disclosureIndicator
        let state = env.store.state
        let reg = state.registration(of: p)
        let title = UILabel.dg(.body)
        title.text = p.settings.title
        let badge = StateBadgeView()
        let presentation: StatePresentation = p.settings.enabled
            ? RegistrationPresentation.make(state: reg?.registration ?? .none, sipStatus: reg?.lastSIPStatus ?? 0, reason: reg?.lastReason ?? "", network: state.network)
            : StatePresentation(color: DGColor.stateEnded, icon: .symbol("pause.circle"), text: L("Turned off"), detail: nil)
        badge.apply(presentation)
        let security = SignallingSecurity.make(p.settings.transport)
        let securityText = p.settings.srtp == .disabled ? security.text : L("\(security.text) \u{00B7} SRTP \(p.settings.srtp.label.lowercased())")
        let sec = UILabel.dg(.caption, color: DGColor.textSecondary)
        sec.text = securityText
        let stack = UIStackView(arrangedSubviews: [title, badge, sec])
        stack.axis = .vertical
        stack.spacing = DGSpace.s1
        stack.alignment = .leading
        var summaryParts = [p.settings.title, presentation.text, securityText]
        var customActions: [UIAccessibilityCustomAction] = []
        if let master = env.store.hostedGateway.masterText(for: p.id) {
            let label = UILabel.dg(.caption, color: DGColor.textSecondary)
            label.text = master
            stack.addArrangedSubview(label)
            summaryParts.append(master)
        }
        if let n = AccountStatusPanel.notice(for: p, reg: reg, network: state.network) {
            let note = UILabel.dg(.caption, color: n.isError ? DGColor.stateError : DGColor.stateWarn)
            note.text = n.text
            stack.addArrangedSubview(note)
            summaryParts.append(n.text)
            if let hint = n.hint {
                let h = UILabel.dg(.caption, color: DGColor.textSecondary)
                h.text = hint
                stack.addArrangedSubview(h)
                summaryParts.append(hint)
            }
            if n.actions.contains(.tryAgain), let id = p.engineID, !n.offline {
                let b = UIButton(configuration: .plain(), primaryAction: UIAction(title: L("Try Again")) { [weak self] _ in
                    guard let self else { return }
                    Task { await self.env.store.setRegistered(true, for: id) }
                })
                b.configuration?.contentInsets = .zero
                b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
                stack.addArrangedSubview(b)
                customActions.append(UIAccessibilityCustomAction(name: L("Try Again")) { [weak self] _ in
                    guard let self else { return false }
                    Task { await self.env.store.setRegistered(true, for: id) }
                    return true
                })
            }
        }
        cell.contentView.addSubview(stack)
        stack.translatesAutoresizingMaskIntoConstraints = false
        let m = cell.contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: m.leadingAnchor), stack.trailingAnchor.constraint(equalTo: m.trailingAnchor),
            stack.topAnchor.constraint(equalTo: cell.contentView.topAnchor, constant: DGSpace.s3),
            stack.bottomAnchor.constraint(equalTo: cell.contentView.bottomAnchor, constant: -DGSpace.s3),
        ])
        cell.configureInteractiveSummaryAccessibility(
            label: summaryParts.filter { !$0.isEmpty }.joined(separator: ", "),
            hint: L("Edits the account."),
            customActions: customActions
        )
        return cell
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        switch Section(rawValue: indexPath.section)! {
        case .accounts:
            if indexPath.row < profiles.count {
                openForm(editing: profiles[indexPath.row])
            } else if indexPath.row == profiles.count {
                openForm(editing: nil)
            } else {
                navigationController?.pushViewController(HostedDevicesViewController(env: env), animated: true)
            }
        case .callingAndAudio:
            if indexPath.row == 0 {
                navigationController?.pushViewController(BackgroundCallsViewController(env: env), animated: true)
            }
        case .general:
            break
        case .diagnosticsAndAbout:
            if indexPath.row == 2 {
                navigationController?.pushViewController(DiagnosticsViewController(env: env), animated: true)
            }
        }
    }

    override func tableView(_ tableView: UITableView, trailingSwipeActionsConfigurationForRowAt indexPath: IndexPath) -> UISwipeActionsConfiguration? {
        guard Section(rawValue: indexPath.section) == .accounts, indexPath.row < profiles.count else { return nil }
        let p = profiles[indexPath.row]
        let delete = UIContextualAction(style: .destructive, title: L("Delete")) { [weak self] _, _, done in
            self?.confirmDelete(p, done: done)
        }
        let toggle = Self.accountToggleSwipeAction(enabled: p.settings.enabled) { [weak self] _, _, done in
            guard let self else { done(false); return }
            Task {
                if let e = await self.env.store.setAccountEnabled(!p.settings.enabled, for: p.id) { self.showError(e) }
                done(true)
            }
        }
        return UISwipeActionsConfiguration(actions: [delete, toggle])
    }

    static func accountToggleSwipeAction(enabled: Bool, handler: @escaping UIContextualAction.Handler) -> UIContextualAction {
        let toggle = UIContextualAction(style: .normal, title: enabled ? L("Turn Off") : L("Turn On"), handler: handler)
        toggle.backgroundColor = .dg(DGControl.neutralSwipeFill)
        return toggle
    }

    private func confirmDelete(_ p: AccountProfile, done: @escaping (Bool) -> Void) {
        let a = UIAlertController(title: L("Delete \u{201C}\(p.settings.title)\u{201D}?"),
                                  message: L("The account and its saved password are removed from this iPhone."), preferredStyle: .alert)
        a.addAction(UIAlertAction(title: L("Delete"), style: .destructive) { [weak self] _ in
            guard let self else { return }
            Task {
                if let e = await self.env.store.deleteAccount(p.id) { self.showError(e) }
                done(true)
            }
        })
        a.addAction(UIAlertAction(title: L("Cancel"), style: .cancel) { _ in done(false) })
        present(a, animated: true)
    }
}
