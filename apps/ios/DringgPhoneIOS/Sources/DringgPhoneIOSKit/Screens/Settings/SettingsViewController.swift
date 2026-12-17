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
        tableView.backgroundColor = DGLiquidPalette.canvas
        tableView.separatorColor = DGLiquidPalette.hairline
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "cell")
        registerForTraitChanges([UITraitPreferredContentSizeCategory.self]) { (self: SettingsViewController, _: UITraitCollection) in
            self.tableView.reloadData()
        }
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
        cell.backgroundColor = DGLiquidPalette.card
        switch Section(rawValue: indexPath.section)! {
        case .accounts:
            if indexPath.row < profiles.count { return accountCell(profiles[indexPath.row]) }
            if indexPath.row == profiles.count {
                return iconRowCell(
                    symbol: "plus",
                    badgeColor: DGLiquidPalette.accent,
                    badgeIconTint: DGLiquidPalette.onAccent,
                    title: L("Add Account\u{2026}"),
                    titleColor: DGLiquidPalette.accent,
                    accessory: .none
                )
            }
            return iconRowCell(
                symbol: "desktopcomputer",
                badgeColor: DGLiquidPalette.color(0x4A52D4),
                title: L("Hosted devices"),
                subtitle: L("See which device receives calls for each SIP account."),
                accessory: .disclosureIndicator
            )
        case .callingAndAudio:
            if indexPath.row == 0 {
                return iconRowCell(
                    symbol: "bell.badge.fill",
                    badgeColor: DGLiquidPalette.callGreen,
                    badgeIconTint: DGLiquidPalette.onCallGreen,
                    title: L("Background calls"),
                    value: env.backgroundCalls.settings.enabled ? L("On") : L("Off"),
                    hint: L("Sets up ringing through your push gateway while the app is closed."),
                    accessory: .disclosureIndicator
                )
            }
            var c = UIListContentConfiguration.subtitleCell()
            c.text = Self.incomingTitle
            c.secondaryText = Self.incomingDetail
            c.image = UIImage(systemName: "phone.badge.waveform")
            c.imageProperties.tintColor = DGLiquidPalette.inkSecondary
            c.textProperties.font = DGFont.font(.body)
            c.secondaryTextProperties.font = DGFont.font(.caption)
            c.secondaryTextProperties.color = DGLiquidPalette.inkSecondary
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
                seg.topAnchor.constraint(equalTo: m.topAnchor, constant: 6), seg.bottomAnchor.constraint(equalTo: m.bottomAnchor, constant: -6),
                seg.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
            ])
            cell.selectionStyle = .none
        case .diagnosticsAndAbout:
            if indexPath.row >= 3 {
                var c = cell.defaultContentConfiguration()
                c.text = storageLines[indexPath.row - 3]
                c.image = UIImage(systemName: "exclamationmark.triangle.fill")
                c.imageProperties.tintColor = DGLiquidPalette.warnAmber
                cell.contentConfiguration = c
                cell.selectionStyle = .none
                return cell
            }
            if indexPath.row == 2 {
                return iconRowCell(
                    symbol: "stethoscope",
                    badgeColor: DGLiquidPalette.color(0x0F7A6E),
                    title: L("Diagnostics"),
                    hint: L("Shows the engine log, network and registration details to share."),
                    accessory: .disclosureIndicator
                )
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
            c.secondaryTextProperties.color = DGLiquidPalette.inkSecondary
            c.prefersSideBySideTextAndSecondaryText = !traitCollection.preferredContentSizeCategory.isAccessibilityCategory
            cell.contentConfiguration = c
            cell.selectionStyle = .none
        }
        return cell
    }

    private func iconRowCell(
        symbol: String,
        badgeColor: UIColor,
        badgeIconTint: UIColor = .white,
        title: String,
        subtitle: String? = nil,
        value: String? = nil,
        hint: String? = nil,
        titleColor: UIColor = DGLiquidPalette.inkPrimary,
        accessory: UITableViewCell.AccessoryType
    ) -> UITableViewCell {
        let cell = UITableViewCell(style: .default, reuseIdentifier: nil)
        cell.backgroundColor = DGLiquidPalette.card
        cell.accessoryType = accessory
        let badge = SettingsIconBadgeView(symbol: symbol, tint: badgeColor, iconTint: badgeIconTint)
        let titleLabel = UILabel.dg(.body, color: titleColor)
        titleLabel.text = title
        let texts = UIStackView(arrangedSubviews: [titleLabel])
        texts.axis = .vertical
        texts.spacing = 2
        if let subtitle {
            let sub = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
            sub.text = subtitle
            texts.addArrangedSubview(sub)
        }
        let leadingRow = UIStackView(arrangedSubviews: [badge, texts])
        leadingRow.axis = .horizontal
        leadingRow.alignment = .center
        leadingRow.spacing = DGSpace.s3
        let row = UIStackView(arrangedSubviews: [leadingRow])
        row.spacing = DGSpace.s2
        if let value {
            let valueLabel = UILabel.dg(.body, color: DGLiquidPalette.inkSecondary)
            valueLabel.text = value
            valueLabel.setContentHuggingPriority(.required, for: .horizontal)
            valueLabel.setContentCompressionResistancePriority(.required, for: .horizontal)
            row.addArrangedSubview(valueLabel)
            row.dgAdaptAxisForDynamicType(normalAlignment: .center, accessibilityAlignment: .leading)
        } else {
            row.axis = .horizontal
            row.alignment = .center
        }
        cell.contentView.addSubview(row)
        row.translatesAutoresizingMaskIntoConstraints = false
        let m = cell.contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: m.leadingAnchor),
            row.trailingAnchor.constraint(equalTo: m.trailingAnchor),
            row.topAnchor.constraint(equalTo: cell.contentView.topAnchor, constant: 10),
            row.bottomAnchor.constraint(equalTo: cell.contentView.bottomAnchor, constant: -10),
            cell.contentView.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget),
        ])
        let summary = [title, subtitle, value].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")
        cell.configureInteractiveSummaryAccessibility(label: summary, hint: hint)
        return cell
    }

    private func accountCell(_ p: AccountProfile) -> UITableViewCell {
        let cell = UITableViewCell(style: .default, reuseIdentifier: nil)
        cell.backgroundColor = DGLiquidPalette.card
        cell.accessoryType = .disclosureIndicator
        let state = env.store.state
        let reg = state.registration(of: p)
        let avatar = MonogramAvatarView(size: 38, style: .tinted)
        avatar.configure(name: p.settings.title)
        let title = UILabel.dg(.body)
        title.text = p.settings.title
        title.font = UIFontMetrics(forTextStyle: .body).scaledFont(for: UIFont.systemFont(ofSize: 16, weight: .semibold))
        title.textColor = DGLiquidPalette.inkPrimary
        let badge = StateBadgeView()
        let presentation: StatePresentation = p.settings.enabled
            ? RegistrationPresentation.make(state: reg?.registration ?? .none, sipStatus: reg?.lastSIPStatus ?? 0, reason: reg?.lastReason ?? "", network: state.network)
            : StatePresentation(color: DGColor.stateEnded, icon: .symbol("pause.circle"), text: L("Turned off"), detail: nil)
        badge.apply(presentation)
        let security = SignallingSecurity.make(p.settings.transport)
        let securityText = p.settings.srtp == .disabled ? security.text : L("\(security.text) \u{00B7} SRTP \(p.settings.srtp.label.lowercased())")
        let sec = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
        sec.text = securityText
        let stack = UIStackView(arrangedSubviews: [title, badge, sec])
        stack.axis = .vertical
        stack.spacing = DGSpace.s1
        stack.alignment = .leading
        let outer = UIStackView(arrangedSubviews: [avatar, stack])
        outer.axis = .horizontal
        outer.alignment = .top
        outer.spacing = DGSpace.s3
        var summaryParts = [p.settings.title, presentation.text, securityText]
        var customActions: [UIAccessibilityCustomAction] = []
        if let master = env.store.hostedGateway.masterText(for: p.id) {
            let label = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
            label.text = master
            stack.addArrangedSubview(label)
            summaryParts.append(master)
        }
        if let n = AccountStatusPanel.notice(for: p, reg: reg, network: state.network) {
            let note = UILabel.dg(.caption, color: n.isError ? DGLiquidPalette.missedText : DGLiquidPalette.warnAmber)
            note.text = n.text
            stack.addArrangedSubview(note)
            summaryParts.append(n.text)
            if let hint = n.hint {
                let h = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)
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
                b.tintColor = DGLiquidPalette.accent
                b.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
                stack.addArrangedSubview(b)
                customActions.append(UIAccessibilityCustomAction(name: L("Try Again")) { [weak self] _ in
                    guard let self else { return false }
                    Task { await self.env.store.setRegistered(true, for: id) }
                    return true
                })
            }
        }
        cell.contentView.addSubview(outer)
        outer.translatesAutoresizingMaskIntoConstraints = false
        let m = cell.contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            outer.leadingAnchor.constraint(equalTo: m.leadingAnchor), outer.trailingAnchor.constraint(equalTo: m.trailingAnchor),
            outer.topAnchor.constraint(equalTo: cell.contentView.topAnchor, constant: DGSpace.s3),
            outer.bottomAnchor.constraint(equalTo: cell.contentView.bottomAnchor, constant: -DGSpace.s3),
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
        toggle.backgroundColor = DGLiquidPalette.neutralSwipeFill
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
