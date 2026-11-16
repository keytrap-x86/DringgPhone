import DringgKit
import Foundation
import Observation
import os

/// What the user did with a notification.
public enum NotificationAction: Sendable, Equatable {
    case answer(CallID)
    case decline(CallID)
    /// The notification body was clicked.
    case open
}

/// Decides, from state changes, which notifications to post and remove; routes notification actions to the store.
/// Holds no engine or UI knowledge beyond the injected closures, so it is tested with a fake center.
@MainActor
@Observable
public final class CallNotifier {
    public private(set) var authorization: NotificationAuthorization = .notDetermined

    @ObservationIgnored private let center: any NotificationCenterProtocol
    @ObservationIgnored private let route: @MainActor (NotificationAction) -> Void
    @ObservationIgnored private let incomingSound: Bool
    @ObservationIgnored private var posted: Set<CallID> = []      // incoming notifications currently shown
    @ObservationIgnored private var notifiedMissed: Set<CallID> = []
    @ObservationIgnored private var authorizationRequested = false
    /// Posts and removals run strictly in order, so a removal can never overtake the post it belongs to.
    @ObservationIgnored private var last: Task<Void, Never>?
    @ObservationIgnored private var authTask: Task<Void, Never>?
    @ObservationIgnored private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "notifications")

    /// `route` performs the action (store.answer / hangUp / bring the window forward and select Calls).
    /// Set `incomingSound` to false when the app owns a looping ringtone separately from notifications.
    public init(center: any NotificationCenterProtocol, incomingSound: Bool = true,
                route: @escaping @MainActor (NotificationAction) -> Void) {
        self.center = center
        self.incomingSound = incomingSound
        self.route = route
        center.registerCategories()
    }

    /// Whether the system may show notifications; false hides nothing in the app, it only drives the settings hint.
    public var notificationsOff: Bool { authorization == .denied }

    // MARK: authorization (lazy)

    /// Called with every state change; asks for permission the first time an account is registered.
    /// Nothing is asked at launch and a denial is never asked again.
    public func ensureAuthorizationIfNeeded(for state: AppState) {
        guard !authorizationRequested, state.accounts.values.contains(where: { $0.registration == .registered }) else { return }
        authorizationRequested = true
        authTask = Task { @MainActor [self] in
            let result = await center.requestAuthorization()
            authorization = result
            Self.log.info("notification authorization: \(String(describing: result), privacy: .public)")
        }
    }

    /// Re-reads the status (the user may have changed it in System Settings). Cheap; called when the app activates.
    public func refreshAuthorization() {
        Task { @MainActor [self] in authorization = await center.authorizationStatus() }
    }

    // MARK: state changes

    public func stateDidChange(from old: AppState, to new: AppState, accountTitle: (CallInfo) -> String?) {
        ensureAuthorizationIfNeeded(for: new)

        // Ringing now -> post once.
        for call in new.callList where call.state == .incoming && !posted.contains(call.id) {
            posted.insert(call.id)
            let name = NotificationText.callerName(fromRemoteURI: call.remoteURI)
            var body = L("Incoming call")
            if let title = accountTitle(call) {
                let t = NotificationText.sanitize(title)
                if !t.isEmpty { body = L("Incoming call on \(t)") }
            }
            let content = NotificationContent(identifier: CallNotificationID.incoming(call.id.rawValue), title: name, body: body,
                                              categoryID: CallNotificationID.incomingCategory, callID: call.id.rawValue,
                                              level: .active, playsDefaultSound: incomingSound)
            send(content)
        }

        // No longer ringing for any reason (answered, declined, cancelled, removed): take the notification away.
        let stale = posted.filter { id in new.calls[id]?.state != .incoming }
        if !stale.isEmpty {
            posted.subtract(stale)
            let ids = stale.map { CallNotificationID.incoming($0.rawValue) }
            spawn { [center] in center.remove(identifiers: ids) }
        }

        // Missed: passive notification, once per call.
        for missed in new.missedCalls where !notifiedMissed.contains(missed.id) {
            notifiedMissed.insert(missed.id)
            let content = NotificationContent(identifier: CallNotificationID.missed(missed.id.rawValue), title: L("Missed call"),
                                              body: NotificationText.callerName(fromRemoteURI: missed.remoteURI),
                                              categoryID: CallNotificationID.missedCategory, callID: missed.id.rawValue,
                                              level: .passive, playsDefaultSound: false)
            send(content)
        }
        // Gone from the missed list (acknowledged on the Calls tab, or retracted because the user's answer/decline
        // succeeded): the delivered notifications are no longer needed. A diff, so a list that is cleared and refilled
        // within one state change still removes the old entries.
        let stillMissed = Set(new.missedCalls.map(\.id))
        let gone = old.missedCalls.filter { !stillMissed.contains($0.id) }
        if !gone.isEmpty {
            let ids = gone.map { CallNotificationID.missed($0.id.rawValue) }
            spawn { [center] in center.remove(identifiers: ids) }
        }
    }

    /// Sends the post through the center unless notifications are known to be off.
    private func send(_ content: NotificationContent) {
        spawn { [self] in
            if authorization == .notDetermined { authorization = await center.authorizationStatus() }
            guard authorization == .authorized else { return }
            await center.post(content)
        }
    }

    // MARK: actions

    /// Entry point for the UNUserNotificationCenter delegate.
    public func handle(_ action: NotificationAction) { route(action) }

    /// Waits for the work started so far (tests).
    public func settle() async {
        await authTask?.value
        await last?.value
    }

    private func spawn(_ work: @escaping @MainActor () async -> Void) {
        let previous = last
        last = Task { @MainActor in
            await previous?.value
            await work()
        }
    }
}

/// Whether a notification may be shown as a system banner while the app is running.
public enum NotificationPresentation {
    public enum Decision: Sendable, Equatable { case showBannerAndSound, showQuietly, suppress }

    /// Incoming calls are already shown in the window when the app is frontmost and a window is key; otherwise the banner is shown.
    public static func decide(categoryID: String, appIsActive: Bool, hasKeyWindow: Bool) -> Decision {
        if categoryID == CallNotificationID.incomingCategory { return (appIsActive && hasKeyWindow) ? .suppress : .showBannerAndSound }
        return .showQuietly
    }
}
