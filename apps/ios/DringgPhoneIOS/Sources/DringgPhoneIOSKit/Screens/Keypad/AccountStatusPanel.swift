import DringgAppCore
import DringgKit
import UIKit

/// The accounts' registration status for the Keypad: per account its status badge (shared `RegistrationPresentation`, offline
/// first) and, when there is something to do, the shared `RegistrationNotice` with its actions (Edit / Try again). No accounts:
/// "Add account".
@MainActor
final class AccountStatusPanel: UIStackView {
    private struct ItemSignature: Equatable {
        let profileID: UUID
        let engineID: AccountID?
        let title: String
        let presentation: StatePresentation
        let notice: AccountNotice?
    }

    private struct RenderSignature: Equatable {
        let starting: Bool
        let items: [ItemSignature]
    }

    private let env: AppEnvironment
    private var lastSignature: RenderSignature?

    init(env: AppEnvironment) {
        self.env = env
        super.init(frame: .zero)
        axis = .vertical
        alignment = .center
        spacing = DGSpace.s2
    }
    required init(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func render() {
        let state = env.store.state
        let starting: Bool = if case .starting = state.engine { true } else { false }
        let items: [ItemSignature] = starting ? [] : state.profiles.map { p in
            let reg = state.registration(of: p)
            var presentation = RegistrationPresentation.make(
                state: reg?.registration ?? .none,
                sipStatus: reg?.lastSIPStatus ?? 0,
                reason: reg?.lastReason ?? "",
                network: state.network
            )
            var notice = Self.notice(for: p, reg: reg, network: state.network)
            if state.network == .online, reg?.registration == .registered {
                let providerHealth = env.store.hostedGateway.providerHealth(for: p.id)
                if let degraded = providerHealth.presentation {
                    presentation = degraded
                }
                if notice == nil, let text = providerHealth.noticeText {
                    notice = AccountNotice(isError: providerHealth == .failed, offline: false, text: text, actions: [])
                }
            }
            return ItemSignature(profileID: p.id, engineID: p.engineID, title: p.settings.title, presentation: presentation, notice: notice)
        }
        let signature = RenderSignature(starting: starting, items: items)
        guard signature != lastSignature else { return }
        lastSignature = signature

        arrangedSubviews.forEach { $0.removeFromSuperview() }
        if starting { return }
        guard !state.profiles.isEmpty else {
            let n = NoticeView()
            let addAccount: @MainActor () -> Void = { [weak self] in self?.env.navigation.addAccountRequested = true }
            n.apply(kind: .info, text: L("Add an account to make calls."), symbol: "person.crop.circle.badge.plus",
                    actions: [(L("Add Account"), addAccount)])
            addArrangedSubview(n)
            n.widthAnchor.constraint(equalTo: widthAnchor).isActive = true
            return
        }
        for (p, item) in zip(state.profiles, items) {
            let pill = makeStatusCapsule(profile: p, presentation: item.presentation)
            addArrangedSubview(pill)
            if let notice = item.notice {
                let n = makeNotice(notice, profile: p)
                addArrangedSubview(n)
                n.widthAnchor.constraint(equalTo: widthAnchor).isActive = true
            }
        }
    }

    private func makeStatusCapsule(
        profile p: AccountProfile,
        presentation: StatePresentation
    ) -> UIView {
        let glass = GlassPillView(style: .adaptive)
        let tone = DGLiquidPalette.color(for: presentation.color)
        let statusVisual: UIView
        switch presentation.icon {
        case .spinner:
            let spinner = UIActivityIndicatorView(style: .medium)
            spinner.color = tone
            spinner.transform = CGAffineTransform(scaleX: 0.72, y: 0.72)
            spinner.startAnimating()
            statusVisual = spinner
        case .symbol(let name), .ringing(let name):
            let icon = UIImageView(image: UIImage(systemName: name))
            icon.tintColor = tone
            icon.contentMode = .scaleAspectFit
            icon.preferredSymbolConfiguration = UIImage.SymbolConfiguration(textStyle: .caption1)
            icon.setContentHuggingPriority(.required, for: .horizontal)
            icon.setContentCompressionResistancePriority(.required, for: .horizontal)
            statusVisual = icon
        }

        let textLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkPrimary)
        textLabel.text = "\(p.settings.title) \u{00B7} \(presentation.text)"
        textLabel.lineBreakMode = .byTruncatingMiddle

        let row = UIStackView(arrangedSubviews: [statusVisual, textLabel])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = 6
        glass.contentView.addSubview(row)
        row.pin(to: glass.contentView, insets: NSDirectionalEdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 14))

        glass.isAccessibilityElement = true
        glass.accessibilityTraits = .staticText
        glass.accessibilityLabel = "\(p.settings.title): \(presentation.text)"
        glass.accessibilityHint = presentation.detail
        return glass
    }

    /// What to show under an account: the shared `RegistrationNotice`, plus the two cases where the account never reached the
    /// engine (password missing from the Keychain, engine refused it).
    struct AccountNotice: Equatable {
        var isError: Bool
        var offline: Bool
        var text: String
        var actions: [RegistrationNotice.Action]
        /// A second line saying what to check (timeouts).
        var hint: String? = nil
        var technicalDetail: String? = nil
    }

    /// SIP 408 (or the core's transport timeout) while registering: the server never answered. Shown actionably instead of
    /// the shared "SIP 408 Request Timeout - will retry automatically" (iOS-side for now; see README shared changes).
    static var timeoutText: String { L("No response from the server \u{2014} will retry automatically") }
    static var timeoutHint: String { L("Check the server address and that this iPhone can reach it. For a server on your local network, allow Local Network access for Dringg Phone in Settings.") }

    static func isTimeout(_ reg: AccountState) -> Bool {
        reg.registration == .failed && (reg.lastSIPStatus == 408 || (reg.lastSIPStatus == 0 && reg.lastReason.lowercased().contains("timeout")))
    }

    static func notice(for p: AccountProfile, reg: AccountState?, network: NetworkStatus) -> AccountNotice? {
        if p.passwordRequired {
            return AccountNotice(isError: true, offline: false, text: L("Password required \u{2014} enter it again to sign in"), actions: [.edit])
        }
        if let e = p.engineError {
            return AccountNotice(isError: true, offline: false, text: L("Could not be started: \(NotificationText.sanitize(e, maxCharacters: 120))"), actions: [.edit])
        }
        if let reg, network == .online, isTimeout(reg) {
            let tech = SIPErrorCopy.technicalDetail(sipStatus: reg.lastSIPStatus, reason: reg.lastReason)
            return AccountNotice(isError: false, offline: false, text: timeoutText, actions: [.edit, .tryAgain], hint: timeoutHint, technicalDetail: tech)
        }
        guard let reg, let n = RegistrationNotice.make(state: reg.registration, sipStatus: reg.lastSIPStatus, reason: reg.lastReason, network: network) else { return nil }
        return AccountNotice(isError: n.kind == .rejected, offline: n.kind == .offline, text: n.text, actions: n.actions, technicalDetail: n.technicalDetail)
    }

    private func makeNotice(_ n: AccountNotice, profile p: AccountProfile) -> NoticeView {
        let v = NoticeView()
        var actions: [(String, @MainActor () -> Void)] = []
        for a in n.actions {
            switch a {
            case .edit: actions.append((L("Edit"), { [weak self] in self?.env.navigation.accountToEdit = p.id }))
            case .tryAgain:
                if let id = p.engineID {
                    actions.append((L("Try Again"), { [weak self] in
                        guard let env = self?.env else { return }
                        Task { await env.store.setRegistered(true, for: id) }
                    }))
                }
            }
        }
        v.apply(kind: n.isError ? .error : .warn, text: n.text, detail: n.hint, technicalDetail: n.technicalDetail, symbol: n.offline ? "wifi.slash" : nil, actions: actions)
        return v
    }
}
