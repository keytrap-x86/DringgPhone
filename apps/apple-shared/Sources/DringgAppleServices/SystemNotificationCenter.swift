import DringgAppCore
import Foundation
import os
import UserNotifications

/// UNUserNotificationCenter behind the protocol. Create only inside a bundled app (see `makeDefaultCenter`).
public struct SystemNotificationCenter: NotificationCenterProtocol {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "notifications")
    public init() {}

    private var center: UNUserNotificationCenter { .current() }

    private static func map(_ s: UNAuthorizationStatus) -> NotificationAuthorization {
        switch s {
        case .authorized, .provisional, .ephemeral: .authorized
        case .denied: .denied
        default: .notDetermined
        }
    }

    public func authorizationStatus() async -> NotificationAuthorization {
        Self.map(await center.notificationSettings().authorizationStatus)
    }

    public func requestAuthorization() async -> NotificationAuthorization {
        let current = await authorizationStatus()
        guard current == .notDetermined else { return current }
        do {
            let granted = try await center.requestAuthorization(options: [.alert, .sound, .badge])
            return granted ? .authorized : .denied
        } catch {
            Self.log.error("notification authorization failed: \(error.localizedDescription, privacy: .public)")
            return await authorizationStatus()
        }
    }

    public func registerCategories() {
        let answer = UNNotificationAction(identifier: CallNotificationID.answerAction, title: L("Answer"), options: [])
        let decline = UNNotificationAction(identifier: CallNotificationID.declineAction, title: L("Decline"), options: [.destructive])
        let incoming = UNNotificationCategory(identifier: CallNotificationID.incomingCategory, actions: [answer, decline],
                                              intentIdentifiers: [], options: [])
        let missed = UNNotificationCategory(identifier: CallNotificationID.missedCategory, actions: [],
                                            intentIdentifiers: [], options: [])
        center.setNotificationCategories([incoming, missed])
    }

    public func post(_ content: NotificationContent) async {
        let c = UNMutableNotificationContent()
        c.title = content.title
        c.body = content.body
        c.categoryIdentifier = content.categoryID
        c.userInfo = ["callID": Int(content.callID)]
        if content.playsDefaultSound { c.sound = .default }
        // Time-sensitive needs the `com.apple.developer.usernotifications.time-sensitive` entitlement, which
        // a restricted entitlement an ad-hoc signed build cannot carry. Active (the default) is used instead.
        c.interruptionLevel = content.level == .passive ? .passive : .active
        let request = UNNotificationRequest(identifier: content.identifier, content: c, trigger: nil)
        do { try await center.add(request) } catch {
            Self.log.error("posting notification failed: \(error.localizedDescription, privacy: .public)")
        }
    }

    public func remove(identifiers: [String]) {
        center.removeDeliveredNotifications(withIdentifiers: identifiers)
        center.removePendingNotificationRequests(withIdentifiers: identifiers)
    }
}

public func makeDefaultNotificationCenter() -> any NotificationCenterProtocol {
    AppIdentity.isRunningAsBundledApp ? SystemNotificationCenter() : NoOpNotificationCenter()
}
