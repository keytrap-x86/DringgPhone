import DringgAppCore
import UIKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class StatusAnnouncerTests: XCTestCase {
    private struct RecordedAnnouncement: Equatable {
        let notification: UIAccessibility.Notification
        let text: String
        let queued: Bool?
    }

    private func makeWindow(hosting view: UIView) -> UIWindow {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        let vc = UIViewController()
        vc.view.addSubview(view)
        window.rootViewController = vc
        window.makeKeyAndVisible()
        return window
    }

    private func record(from notification: UIAccessibility.Notification, argument: Any?) -> RecordedAnnouncement {
        if let attributed = argument as? NSAttributedString {
            let queued = attributed.length > 0
                ? attributed.attribute(.accessibilitySpeechQueueAnnouncement, at: 0, effectiveRange: nil) as? Bool
                : nil
            return RecordedAnnouncement(notification: notification, text: attributed.string, queued: queued)
        }
        return RecordedAnnouncement(notification: notification, text: (argument as? String) ?? "", queued: nil)
    }

    func testDeduplicatesPerKeyAndResetsWhenCleared() {
        var recorded: [RecordedAnnouncement] = []
        let announcer = StatusAnnouncer { notification, argument in
            recorded.append(self.record(from: notification, argument: argument))
        }
        let view = UIView()
        let window = makeWindow(hosting: view)
        defer { window.isHidden = true }

        announcer.announce("Dialing", key: "call.state", priority: .polite, in: view)
        announcer.announce("Dialing", key: "call.state", priority: .polite, in: view)
        announcer.announce("Connected", key: "call.state", priority: .polite, in: view)
        announcer.announce("Connected", key: "call.state", priority: .polite, in: view)
        announcer.announce("Audio unavailable", key: "call.audio", priority: .assertive, in: view)

        XCTAssertEqual(recorded, [
            RecordedAnnouncement(notification: .announcement, text: "Dialing", queued: true),
            RecordedAnnouncement(notification: .announcement, text: "Connected", queued: true),
            RecordedAnnouncement(notification: .announcement, text: "Audio unavailable", queued: false),
        ])

        // Clearing resets the logical key so a repeated error announces again.
        announcer.announce(nil, key: "call.audio", priority: .assertive, in: view)
        announcer.announce("Audio unavailable", key: "call.audio", priority: .assertive, in: view)

        XCTAssertEqual(recorded.count, 4)
        XCTAssertEqual(recorded.last, RecordedAnnouncement(notification: .announcement, text: "Audio unavailable", queued: false))
    }

    func testSuppressesWhenDetachedOrHidden() {
        var recorded: [RecordedAnnouncement] = []
        let announcer = StatusAnnouncer { notification, argument in
            recorded.append(self.record(from: notification, argument: argument))
        }

        let detached = UIView()
        announcer.announce("Detached update", key: "detached", priority: .polite, in: detached)
        announcer.post("Number copied", priority: .polite, in: detached)
        XCTAssertTrue(recorded.isEmpty, "announcements must not post while window == nil")

        let container = UIView()
        let child = UIView()
        container.addSubview(child)
        let window = makeWindow(hosting: container)
        defer { window.isHidden = true }

        child.isHidden = true
        announcer.announce("Hidden child", key: "child", priority: .polite, in: child)
        XCTAssertTrue(recorded.isEmpty, "hidden view must suppress announcements")

        child.isHidden = false
        container.isHidden = true
        announcer.announce("Hidden ancestor", key: "child", priority: .polite, in: child)
        XCTAssertTrue(recorded.isEmpty, "hidden ancestor must suppress announcements")

        container.isHidden = false
        announcer.announce("Visible now", key: "child", priority: .polite, in: child)
        XCTAssertEqual(recorded, [
            RecordedAnnouncement(notification: .announcement, text: "Visible now", queued: true),
        ])
    }

    func testPostAnnouncesRepeatedOneShotConfirmations() {
        var recorded: [RecordedAnnouncement] = []
        let announcer = StatusAnnouncer { notification, argument in
            recorded.append(self.record(from: notification, argument: argument))
        }
        let view = UIView()
        let window = makeWindow(hosting: view)
        defer { window.isHidden = true }

        announcer.post(L("Number copied"), priority: .polite, in: view)
        announcer.post(L("Number copied"), priority: .polite, in: view)

        XCTAssertEqual(recorded, [
            RecordedAnnouncement(notification: .announcement, text: L("Number copied"), queued: true),
            RecordedAnnouncement(notification: .announcement, text: L("Number copied"), queued: true),
        ])
    }

    func testStateBadgeViewAnnouncesOnlyWhenOptedInAndChanged() {
        var recorded: [RecordedAnnouncement] = []
        StatusAnnouncer.withSink({ notification, argument in
            recorded.append(self.record(from: notification, argument: argument))
        }) {
            let badge = StateBadgeView(style: .body)
            let window = makeWindow(hosting: badge)
            defer { window.isHidden = true }

            let ringing = StatePresentation(color: DGColor.stateOk, icon: .ringing("phone.fill"), text: "Ringing", detail: nil)
            let active = StatePresentation(color: DGColor.stateOk, icon: .symbol("phone.fill"), text: "Active", detail: nil)

            // Opt-in is false by default.
            badge.apply(ringing)
            XCTAssertTrue(recorded.isEmpty)

            badge.announcesChanges = true
            badge.apply(ringing)
            badge.apply(ringing) // unchanged re-render
            badge.apply(active)
            badge.apply(active) // unchanged re-render

            XCTAssertEqual(recorded, [
                RecordedAnnouncement(notification: .announcement, text: "Ringing", queued: true),
                RecordedAnnouncement(notification: .announcement, text: "Active", queued: true),
            ])

            // Hiding resets tracked state so showing the same state again announces once.
            badge.isHidden = true
            badge.isHidden = false
            XCTAssertEqual(recorded.count, 3)
            XCTAssertEqual(recorded.last, RecordedAnnouncement(notification: .announcement, text: "Active", queued: true))
        }
    }

    func testNoticeViewUsesAssertiveForErrorsPoliteOtherwiseAndReannouncesAfterHide() {
        var recorded: [RecordedAnnouncement] = []
        StatusAnnouncer.withSink({ notification, argument in
            recorded.append(self.record(from: notification, argument: argument))
        }) {
            let notice = NoticeView()
            notice.isHidden = true
            notice.announcesChanges = true
            let window = makeWindow(hosting: notice)
            defer { window.isHidden = true }

            // Mirrors render() order: apply() first while hidden, then isHidden = false.
            notice.apply(kind: .error, text: "Save failed", detail: "Server unreachable")
            XCTAssertTrue(recorded.isEmpty, "must wait until notice becomes visible")

            notice.isHidden = false
            // Repeated unchanged render calls must not duplicate announcements.
            notice.apply(kind: .error, text: "Save failed", detail: "Server unreachable")
            notice.isHidden = false

            XCTAssertEqual(recorded, [
                RecordedAnnouncement(notification: .announcement, text: "Save failed. Server unreachable", queued: false),
            ])

            // Clearing hides the notice and resets dedup so the same error announces again.
            notice.isHidden = true
            notice.apply(kind: .error, text: "Save failed", detail: "Server unreachable")
            notice.isHidden = false

            XCTAssertEqual(recorded.count, 2)
            XCTAssertEqual(recorded.last, RecordedAnnouncement(notification: .announcement, text: "Save failed. Server unreachable", queued: false))

            // Non-error notice uses polite queued announcement.
            notice.apply(kind: .info, text: "Transferring call")
            XCTAssertEqual(recorded.count, 3)
            XCTAssertEqual(recorded.last, RecordedAnnouncement(notification: .announcement, text: "Transferring call", queued: true))
        }
    }
}
