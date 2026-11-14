import DringgKit
import Foundation

/// The menu-bar menu as data: built by a pure function, rendered by `MenuBarController`.
public enum MenuBarItemSpec: Equatable {
    case header(String)
    case account(title: String, status: String)
    case call(id: CallID, title: String, status: String, actionTitle: String)
    case info(String)
    case separator
    case showWindow
    case settings
    case quit
}

public enum MenuBarModel {
    public static func items(for state: AppState) -> [MenuBarItemSpec] {
        var items: [MenuBarItemSpec] = []
        items.append(.header("Accounts"))
        if state.profiles.isEmpty && state.accounts.isEmpty {
            items.append(.info("No accounts"))
        } else if state.profiles.isEmpty {
            for a in state.accountList {
                items.append(.account(title: NotificationText.sanitize(a.config?.title ?? "Account \(a.id.rawValue)"),
                                      status: RegistrationPresentation.make(state: a.registration, sipStatus: a.lastSIPStatus, reason: a.lastReason, network: state.network).text))
            }
        } else {
            for p in state.profiles {
                items.append(.account(title: NotificationText.sanitize(p.settings.title), status: status(of: p, in: state)))
            }
        }

        let live = state.callList.filter { !$0.isEnded }
        if !live.isEmpty {
            items.append(.separator)
            items.append(.header("Calls"))
            for c in live {
                let ringing = c.state == .incoming
                items.append(.call(id: c.id, title: NotificationText.callerName(fromRemoteURI: c.remoteURI),
                                   status: CallPresentation.make(c.presentationInput).text,
                                   actionTitle: ringing ? "Decline" : "Hang Up"))
            }
        }
        items.append(.separator)
        items.append(.showWindow)
        items.append(.settings)
        items.append(.quit)
        return items
    }

    private static func status(of p: AccountProfile, in state: AppState) -> String {
        if !p.settings.enabled { return "Disabled" }
        if p.passwordRequired { return "Password required" }
        if p.engineError != nil { return "Error" }
        guard let a = state.registration(of: p) else { return "Not started" }
        return RegistrationPresentation.make(state: a.registration, sipStatus: a.lastSIPStatus, reason: a.lastReason, network: state.network).text
    }
}

/// Dock badge text: the number of missed calls, none when there are none.
public enum DockBadge {
    public static func label(missedCount: Int) -> String? { missedCount > 0 ? String(missedCount) : nil }
}
