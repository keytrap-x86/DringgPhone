import Foundation
import os
import UserNotifications

/// Identifiers shared by the notification categories, actions and requests.
public enum CallNotificationID {
    public static let incomingCategory = "org.dringg.call.incoming"
    public static let missedCategory = "org.dringg.call.missed"
    public static let answerAction = "org.dringg.call.answer"
    public static let declineAction = "org.dringg.call.decline"
    public static func incoming(_ call: Int32) -> String { "incoming.\(call)" }
    public static func missed(_ call: Int32) -> String { "missed.\(call)" }
}

public enum NotificationAuthorization: Sendable, Equatable {
    /// Not asked yet (or cannot be known, see `NoOpNotificationCenter`).
    case notDetermined
    case authorized
    case denied
    /// There is no bundle to attach notifications to (tests, bare executable).
    case unavailable
}

public struct NotificationContent: Sendable, Equatable {
    public enum Level: Sendable, Equatable { case active, passive }
    public var identifier: String
    public var title: String
    public var body: String
    public var categoryID: String
    public var callID: Int32
    public var level: Level
    public var playsDefaultSound: Bool
}

/// The only thing the app logic knows about UNUserNotificationCenter.
public protocol NotificationCenterProtocol: Sendable {
    func authorizationStatus() async -> NotificationAuthorization
    /// Shows the system prompt if the status is `notDetermined`; returns the resulting status.
    func requestAuthorization() async -> NotificationAuthorization
    func registerCategories()
    func post(_ content: NotificationContent) async
    /// Removes both delivered and pending notifications.
    func remove(identifiers: [String])
}

/// Used when there is no app bundle: UNUserNotificationCenter would trap.
public struct NoOpNotificationCenter: NotificationCenterProtocol {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "notifications")
    public init() { Self.log.info("not running as an app bundle: system notifications disabled") }
    public func authorizationStatus() async -> NotificationAuthorization { .unavailable }
    public func requestAuthorization() async -> NotificationAuthorization { .unavailable }
    public func registerCategories() {}
    public func post(_ content: NotificationContent) async {}
    public func remove(identifiers: [String]) {}
}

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
        let answer = UNNotificationAction(identifier: CallNotificationID.answerAction, title: "Answer", options: [])
        let decline = UNNotificationAction(identifier: CallNotificationID.declineAction, title: "Decline", options: [.destructive])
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
