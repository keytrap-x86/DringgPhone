@testable import DringgKit
import XCTest
@testable import DringgAppCore

/// Records everything the notifier asks of the system.
final class FakeNotificationCenter: NotificationCenterProtocol, @unchecked Sendable {
    private struct Box {
        var posted: [NotificationContent] = []
        var removed: [String] = []
        var authRequests = 0
        var categoriesRegistered = 0
        var status: NotificationAuthorization = .notDetermined
        var grant: NotificationAuthorization = .authorized
    }
    private let box = NSLock()
    private var b = Box()
    private func with<T>(_ f: (inout Box) -> T) -> T { box.withLock { f(&b) } }

    var status: NotificationAuthorization { get { with { $0.status } } set { with { $0.status = newValue } } }
    /// What `requestAuthorization` resolves to when the status is `notDetermined`.
    var grant: NotificationAuthorization { get { with { $0.grant } } set { with { $0.grant = newValue } } }
    var posted: [NotificationContent] { with { $0.posted } }
    var removed: [String] { with { $0.removed } }
    var authRequests: Int { with { $0.authRequests } }
    var categoriesRegistered: Int { with { $0.categoriesRegistered } }
    var live: [String] { with { b in b.posted.map(\.identifier).filter { !b.removed.contains($0) } } }

    func authorizationStatus() async -> NotificationAuthorization { status }
    func requestAuthorization() async -> NotificationAuthorization {
        with { b in
            b.authRequests += 1
            if b.status == .notDetermined { b.status = b.grant }
            return b.status
        }
    }
    func registerCategories() { with { $0.categoriesRegistered += 1 } }
    func post(_ content: NotificationContent) async { with { $0.posted.append(content) } }
    func remove(identifiers: [String]) { with { $0.removed += identifiers } }
}

@MainActor
final class CallNotifierTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    let call = CallID(rawValue: 7)
    var center = FakeNotificationCenter()
    var actions: [NotificationAction] = []
    var notifier: CallNotifier!
    var state = AppState()

    override func setUp() async throws {
        center = FakeNotificationCenter(); actions = []; state = AppState()
        notifier = CallNotifier(center: center) { [unowned self] in actions.append($0) }
    }

    func feed(_ event: Event, userHandled: Bool = false) async {
        if userHandled, case .callState(let id, _, _, _, _, _, _, _) = event { state.markUserHandled(id) }
        let before = state
        state = reduce(state, event, now: t0)
        notifier.stateDidChange(from: before, to: state) { _ in "Work" }
        await notifier.settle()
    }
    func cs(_ s: CallState, uri: String = "\"Alice\" <sip:alice@example.com>", status: Int32 = 0, id: CallID? = nil) -> Event {
        .callState(callID: id ?? call, accountID: acc, state: s, direction: .incoming, remoteURI: uri, sipStatus: status, reason: "")
    }
    func register() async {
        await feed(.registration(accountID: acc, state: .registered, sipStatus: 200, reason: "OK"))
    }

    func testCategoriesRegisteredAtInit() { XCTAssertEqual(center.categoriesRegistered, 1) }

    func testIncomingNotificationIsSilentWhenAppOwnsTheRingtone() async {
        notifier = CallNotifier(center: center, incomingSound: false) { _ in }
        await register()
        await feed(cs(.incoming))
        XCTAssertEqual(center.posted.count, 1)
        XCTAssertFalse(center.posted[0].playsDefaultSound)
    }

    func testAuthorizationNotRequestedUntilFirstRegisteredAccount() async {
        await feed(.registration(accountID: acc, state: .inProgress, sipStatus: 0, reason: ""))
        XCTAssertEqual(center.authRequests, 0, "nothing at launch or while registering")
        await register()
        XCTAssertEqual(center.authRequests, 1)
        XCTAssertEqual(notifier.authorization, .authorized)
        await feed(.registration(accountID: AccountID(rawValue: 2), state: .registered, sipStatus: 200, reason: ""))
        XCTAssertEqual(center.authRequests, 1, "asked once")
    }

    func testDenialIsRecordedNotNaggedAndNothingPosted() async {
        center.grant = .denied
        await register()
        XCTAssertTrue(notifier.notificationsOff)
        await feed(cs(.incoming))
        XCTAssertTrue(center.posted.isEmpty, "no system notification when denied; the in-window banner still works")
        await feed(cs(.ended))
        XCTAssertEqual(center.authRequests, 1, "never asks again after denial")
    }

    func testPostsOnIncomingWithActionsCategoryAndDefaultSound() async {
        await register()
        await feed(cs(.incoming))
        XCTAssertEqual(center.posted.count, 1)
        let n = center.posted[0]
        XCTAssertEqual(n.identifier, "incoming.7")
        XCTAssertEqual(n.title, "Alice")
        XCTAssertEqual(n.body, "Incoming call on Work")
        XCTAssertEqual(n.categoryID, CallNotificationID.incomingCategory)
        XCTAssertEqual(n.callID, 7)
        XCTAssertEqual(n.level, .active, "time-sensitive needs a restricted entitlement an ad-hoc build cannot carry")
        XCTAssertTrue(n.playsDefaultSound)
    }

    func testIncomingPostedOnlyOncePerCall() async {
        await register()
        await feed(cs(.incoming)); await feed(cs(.incoming)); await feed(.callMedia(callID: call, state: .none, srtpActive: false, codec: ""))
        XCTAssertEqual(center.posted.count, 1)
    }

    func testRemovedWhenAnswered() async {
        await register(); await feed(cs(.incoming)); await feed(cs(.connecting), userHandled: true)
        XCTAssertEqual(center.live, [])
        XCTAssertEqual(center.removed, ["incoming.7"])
        await feed(cs(.active)); await feed(cs(.ended))
        XCTAssertEqual(center.posted.count, 1, "answered then ended: no missed-call notification")
    }

    func testRemovedWhenDeclinedLocally() async {
        await register(); await feed(cs(.incoming)); await feed(cs(.ended, status: 603), userHandled: true)
        XCTAssertEqual(center.live, [])
        XCTAssertEqual(center.posted.count, 1, "declined is not missed")
    }

    func testRemovedWhenCallerCancelsAndMissedPosted() async {
        await register(); await feed(cs(.incoming)); await feed(cs(.ended, status: 487))
        XCTAssertEqual(center.removed, ["incoming.7"])
        XCTAssertEqual(center.posted.map(\.identifier), ["incoming.7", "missed.7"])
        let m = center.posted[1]
        XCTAssertEqual(m.title, "Missed call")
        XCTAssertEqual(m.body, "Alice")
        XCTAssertEqual(m.level, .passive)
        XCTAssertFalse(m.playsDefaultSound)
        XCTAssertEqual(m.categoryID, CallNotificationID.missedCategory)
    }

    func testRemovedWhenCallDisappearsFromState() async {
        await register(); await feed(cs(.incoming))
        let old = state
        state = AppState()   // e.g. engine restarted
        notifier.stateDidChange(from: old, to: state) { _ in nil }
        await notifier.settle()
        XCTAssertEqual(center.removed, ["incoming.7"])
    }

    func testTwoCallsIndependent() async {
        await register()
        let other = CallID(rawValue: 8)
        await feed(cs(.incoming)); await feed(cs(.incoming, id: other))
        XCTAssertEqual(center.live.sorted(), ["incoming.7", "incoming.8"])
        await feed(cs(.connecting), userHandled: true)
        XCTAssertEqual(center.live, ["incoming.8"])
    }

    func testMissedNotificationClearedWhenCallsTabViewed() async {
        await register(); await feed(cs(.incoming)); await feed(cs(.ended))
        let old = state
        state.clearMissedCalls()
        notifier.stateDidChange(from: old, to: state) { _ in nil }
        await notifier.settle()
        XCTAssertTrue(center.removed.contains("missed.7"))
    }

    func testRemovalNeverOvertakesPost() async {
        // Both happen in one burst without settling in between: the order of operations must be preserved.
        await register()
        let a = state
        state = reduce(state, cs(.incoming), now: t0)
        notifier.stateDidChange(from: a, to: state) { _ in nil }
        let b = state
        state = reduce(state, cs(.ended), now: t0)
        notifier.stateDidChange(from: b, to: state) { _ in nil }
        await notifier.settle()
        XCTAssertFalse(center.live.contains("incoming.7"))
    }

    func testActionsAreRoutedToTheHandler() {
        notifier.handle(.answer(call)); notifier.handle(.decline(call)); notifier.handle(.open)
        XCTAssertEqual(actions, [.answer(call), .decline(call), .open])
    }

    func testHostileCallerNeverReachesNotificationRaw() async {
        await register()
        await feed(cs(.incoming, uri: "\"\u{202E}evil\u{0007}\nname\" <sip:x@y>"))
        XCTAssertEqual(center.posted.first?.title, "evil name")
    }
}

final class NotificationPresentationTests: XCTestCase {
    func testIncomingSuppressedOnlyWhenFrontmostAndKey() {
        let c = CallNotificationID.incomingCategory
        XCTAssertEqual(NotificationPresentation.decide(categoryID: c, appIsActive: true, hasKeyWindow: true), .suppress)
        XCTAssertEqual(NotificationPresentation.decide(categoryID: c, appIsActive: true, hasKeyWindow: false), .showBannerAndSound)
        XCTAssertEqual(NotificationPresentation.decide(categoryID: c, appIsActive: false, hasKeyWindow: true), .showBannerAndSound)
        XCTAssertEqual(NotificationPresentation.decide(categoryID: c, appIsActive: false, hasKeyWindow: false), .showBannerAndSound)
    }
    func testMissedAlwaysShownQuietly() {
        let c = CallNotificationID.missedCategory
        for a in [true, false] { for k in [true, false] {
            XCTAssertEqual(NotificationPresentation.decide(categoryID: c, appIsActive: a, hasKeyWindow: k), .showQuietly)
        } }
    }
}

final class NotificationTextTests: XCTestCase {
    func testSanitisationTable() {
        let long = String(repeating: "a", count: 5_000)
        let rows: [(String, String, String)] = [
            ("plain", "Alice", "Alice"),
            ("control characters dropped", "Al\u{0000}i\u{0007}ce\u{001B}[31m", "Alice[31m"),
            ("newline and tab become one space", "Alice\r\n\tSmith", "Alice Smith"),
            ("RTL override", "\u{202E}gpj.exe", "gpj.exe"),
            ("bidi isolates and marks", "A\u{2066}B\u{2069}\u{200F}C\u{200E}", "ABC"),
            ("zero width", "A\u{200B}\u{200D}\u{FEFF}B", "AB"),
            ("line and paragraph separators", "A\u{2028}B\u{2029}C", "ABC"),
            ("surrogate-free private use", "A\u{E000}B", "AB"),
            ("whitespace collapsed", "   A     B   ", "A B"),
            ("markup stays literal text", "<b>bold</b> **x** [l](http://e)", "<b>bold</b> **x** [l](http://e)"),
            ("only invisible characters", "\u{202E}\u{200B}\u{0007}", ""),
            ("empty", "", ""),
        ]
        for (name, input, expected) in rows { XCTAssertEqual(NotificationText.sanitize(input), expected, name) }
        let capped = NotificationText.sanitize(long)
        XCTAssertEqual(capped.count, NotificationText.maxCharacters + 1, "64 characters and an ellipsis")
        XCTAssertTrue(capped.hasSuffix("\u{2026}"))
    }

    func testCombiningMarkFloodIsLimited() {
        let zalgo = "a" + String(repeating: "\u{0301}", count: 100) + "b"
        let out = NotificationText.sanitize(zalgo)
        XCTAssertLessThanOrEqual(out.unicodeScalars.count, 2 + 1 + 1)
        XCTAssertTrue(out.hasSuffix("b"))
    }

    func testPathologicallyLongInputIsBounded() {
        let huge = String(repeating: "x", count: 5_000_000)
        XCTAssertLessThanOrEqual(NotificationText.sanitize(huge).count, NotificationText.maxCharacters + 1)
        XCTAssertLessThanOrEqual(NotificationText.callerName(fromRemoteURI: huge).count, NotificationText.maxCharacters + 1)
    }

    func testCallerNameFromURIs() {
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "\"Alice\" <sip:alice@example.com>"), "Alice")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "sip:600@pbx;tag=1"), "600@pbx")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: ""), NotificationText.unknownCaller)
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "\u{202E}\u{200B}"), NotificationText.unknownCaller)
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "<sip:\u{202E}12345@evil>"), "12345@evil")
    }

    /// I18N-001: accented names (the core delivers UTF-8) pass through presentation intact.
    func testAccentedNamesAreIntact() {
        let uri = "\"BALL Eug\u{E8}ne\" <sip:612@pbx>;tag=1"
        XCTAssertEqual(RemoteParty.name(from: uri), "BALL Eug\u{E8}ne")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: uri), "BALL Eug\u{E8}ne")
        XCTAssertEqual(NotificationText.sanitize("Zo\u{EB} Fran\u{E7}ois \u{1F4DE}"), "Zo\u{EB} Fran\u{E7}ois \u{1F4DE}")
        XCTAssertEqual(AccountTitle.make(displayName: "\u{C9}lodie \u{C7}a", username: "u", domain: "d"), "\u{C9}lodie \u{C7}a")
        // Truncation is on characters, never inside a code point; the Swift side has no initials computation.
        let long = String(repeating: "\u{E8}", count: 200)
        XCTAssertEqual(NotificationText.sanitize(long), String(repeating: "\u{E8}", count: NotificationText.maxCharacters) + "\u{2026}")
    }
}
