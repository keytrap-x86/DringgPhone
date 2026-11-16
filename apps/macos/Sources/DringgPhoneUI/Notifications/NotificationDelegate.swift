import AppKit
import DringgAppCore
import DringgKit
import UserNotifications

/// Bridges UNUserNotificationCenter callbacks to `CallNotifier` / `NotificationPresentation`.
/// Only created inside a bundled app.
final class NotificationDelegate: NSObject, UNUserNotificationCenterDelegate, @unchecked Sendable {
    private let notifier: @MainActor () -> CallNotifier?

    init(notifier: @escaping @MainActor () -> CallNotifier?) { self.notifier = notifier }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping @Sendable (UNNotificationPresentationOptions) -> Void) {
        let category = notification.request.content.categoryIdentifier
        Task { @MainActor in
            let decision = NotificationPresentation.decide(categoryID: category, appIsActive: NSApp.isActive,
                                                           hasKeyWindow: NSApp.keyWindow != nil)
            switch decision {
            case .suppress: completionHandler([])
            // AppServices owns the ringtone even while this banner is visible.
            case .showBannerAndSound: completionHandler([.banner, .list])
            case .showQuietly: completionHandler([.banner, .list])
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping @Sendable () -> Void) {
        let actionID = response.actionIdentifier
        let callValue = (response.notification.request.content.userInfo["callID"] as? Int).flatMap { Int32(exactly: $0) }
        Task { @MainActor in
            defer { completionHandler() }
            guard let notifier = notifier() else { return }
            switch (actionID, callValue) {
            case (CallNotificationID.answerAction, let v?): notifier.handle(.answer(CallID(rawValue: v)))
            case (CallNotificationID.declineAction, let v?): notifier.handle(.decline(CallID(rawValue: v)))
            case (UNNotificationDefaultActionIdentifier, _): notifier.handle(.open)
            default: break
            }
        }
    }
}
