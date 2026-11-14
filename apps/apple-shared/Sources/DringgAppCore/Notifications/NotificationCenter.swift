import Foundation
import os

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
