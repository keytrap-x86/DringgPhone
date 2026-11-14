@testable import DringgKit
import XCTest
@testable import DringgPhoneUI

func entry(_ id: Int64, direction: CallDirection = .outgoing, answered: Bool = true, missed: Bool = false, srtp: Bool = false,
           status: Int32 = 200, started: Date? = Date(), duration: TimeInterval = 12, uri: String = "sip:600@pbx.example",
           display: String = "", account: UUID? = nil, label: String = "1003@pbx.example", reason: String = "") -> HistoryEntry {
    HistoryEntry(id: id, direction: direction, answered: answered, missed: missed, srtp: srtp, endSIPStatus: status,
                 startedAt: started, answeredAt: answered ? started : nil, endedAt: started, duration: answered ? duration : 0,
                 remoteURI: uri, remoteDisplay: display, accountUUID: account, accountLabel: label, endReason: reason, codec: "")
}

final class HistoryRowPresentationTests: XCTestCase {
    let cal: Calendar = { var c = Calendar(identifier: .gregorian); c.timeZone = TimeZone(identifier: "UTC")!; return c }()
    let loc = Locale(identifier: "en_US")
    func row(_ e: HistoryEntry) -> HistoryRowPresentation { .make(e, calendar: cal, locale: loc) }

    func testKindTable() {
        struct Case { let name: String; let e: HistoryEntry; let kind: HistoryRowPresentation.Kind; let label: String; let missed: Bool }
        let cases = [
            Case(name: "answered outgoing", e: entry(1), kind: .outgoing, label: "Outgoing", missed: false),
            Case(name: "outgoing that never connected", e: entry(2, answered: false, status: 486), kind: .outgoing, label: "Outgoing", missed: false),
            Case(name: "answered incoming", e: entry(3, direction: .incoming), kind: .incoming, label: "Incoming", missed: false),
            Case(name: "missed incoming", e: entry(4, direction: .incoming, answered: false, missed: true, status: 487), kind: .missed, label: "Missed", missed: true),
            Case(name: "unanswered not missed incoming", e: entry(5, direction: .incoming, answered: false, missed: false, status: 603),
                 kind: .notAnswered, label: "Not answered", missed: false),
        ]
        for c in cases {
            let r = row(c.e)
            XCTAssertEqual(r.kind, c.kind, c.name); XCTAssertEqual(r.label, c.label, c.name); XCTAssertEqual(r.isMissed, c.missed, c.name)
            XCTAssertTrue(r.accessibilityLabel.hasPrefix(c.label), "the label is spoken, never colour alone: \(c.name)")
        }
        XCTAssertNotEqual(row(cases[3].e).symbol, row(cases[0].e).symbol)
    }

    func testNoDetailIsInventedForTheHeuristicRows() {
        let declined = row(entry(5, direction: .incoming, answered: false, missed: false, status: 603, reason: "Decline"))
        XCTAssertNil(declined.note); XCTAssertNil(declined.durationText)
        XCTAssertFalse(declined.accessibilityLabel.lowercased().contains("declined by you"))
        let missed = row(entry(4, direction: .incoming, answered: false, missed: true, status: 487, reason: "Request Terminated"))
        XCTAssertNil(missed.note, "no SIP jargon on incoming calls that did not connect")
    }

    func testOutgoingThatDidNotConnectStatesOnlyWhatTheCoreRecorded() {
        XCTAssertEqual(row(entry(1, answered: false, status: 486, reason: "Busy Here")).note, "Not connected (486 Busy Here)")
        XCTAssertEqual(row(entry(1, answered: false, status: 0)).note, "Not connected")
        XCTAssertNil(row(entry(1)).note)
    }

    func testDurationOnlyForAnsweredCalls() {
        XCTAssertEqual(row(entry(1, duration: 75)).durationText, "01:15")
        XCTAssertEqual(row(entry(1, duration: 3725)).durationText, "1:02:05")
        XCTAssertNil(row(entry(2, answered: false)).durationText)
    }

    func testSRTPLockOnlyWhenTheEntrySaysSo() {
        XCTAssertTrue(row(entry(1, srtp: true)).srtp)
        XCTAssertTrue(row(entry(1, srtp: true)).accessibilityLabel.contains("encrypted"))
        XCTAssertFalse(row(entry(1, srtp: false)).srtp)
        XCTAssertFalse(row(entry(1, srtp: false)).accessibilityLabel.contains("encrypted"))
    }

    func testTitleSubtitleAndAccount() {
        let r = row(entry(1, uri: "sip:alice@pbx.example;transport=tls", display: "Alice", label: "1003@pbx.example"))
        XCTAssertEqual(r.title, "Alice"); XCTAssertEqual(r.subtitle, "alice@pbx.example")
        XCTAssertEqual(r.accountLabel, "1003@pbx.example"); XCTAssertEqual(r.copyText, "alice@pbx.example")
        XCTAssertTrue(r.canCallBack)
        let bare = row(entry(2, uri: "sip:600@pbx.example", display: ""))
        XCTAssertEqual(bare.title, "600@pbx.example"); XCTAssertNil(bare.subtitle, "no duplicate line")
        let none = row(entry(3, uri: "", display: "", label: ""))
        XCTAssertEqual(none.title, "Unknown caller"); XCTAssertFalse(none.canCallBack); XCTAssertNil(none.copyText)
        XCTAssertNil(none.accountLabel)
    }

    func testHostileRemoteStringsAreSanitised() {
        let evil = "\u{202E}Admin\u{200B}\u{0007}\nRoot\u{2028}" + String(repeating: "A", count: 1000)
        let r = row(entry(1, uri: "sip:\u{202E}x\u{0000}y\u{0007}@evil\n.example", display: evil, label: "u\u{202E}@d\n"))
        for s in [r.title, r.subtitle ?? "", r.accountLabel ?? "", r.copyText ?? "", r.accessibilityLabel, r.note ?? ""] {
            XCTAssertFalse(s.unicodeScalars.contains { $0 == "\u{202E}" || $0 == "\u{200B}" || $0 == "\u{2028}" || $0.value < 0x20 },
                           "no bidi override, zero-width, line separator or control character: \(s.debugDescription)")
        }
        XCTAssertLessThanOrEqual(r.title.count, NotificationText.maxCharacters + 1)
        XCTAssertLessThanOrEqual((r.copyText ?? "").count, HistoryRowPresentation.copyLimit + 1)
        XCTAssertTrue(r.title.hasPrefix("AdminRoot") || r.title.hasPrefix("Admin Root"))
        // Markup-looking text stays plain text (the view renders Text, never markdown/HTML).
        XCTAssertEqual(row(entry(2, display: "<b>**bold**</b>")).title, "<b>**bold**</b>")
    }

    func testNotificationHelperIsReused() {
        let uri = "sip:\u{202E}bob\u{200B}@x"
        XCTAssertEqual(row(entry(1, uri: uri)).title, NotificationText.callerName(fromRemoteURI: uri))
    }

    func testTimeTextTodayYesterdayAndOlder() {
        let now = Date()
        let yesterday = cal.date(byAdding: .day, value: -1, to: now)!
        let today = row(entry(1, started: now)).timeText
        XCTAssertTrue(today.contains("Today"), today)
        XCTAssertTrue(row(entry(1, started: yesterday)).timeText.contains("Yesterday"))
        let old = row(entry(1, started: Date(timeIntervalSince1970: 1_600_000_000))).timeText   // 2020-09-13
        XCTAssertFalse(old.contains("Today") || old.contains("Yesterday"))
        XCTAssertTrue(old.contains("2020"), old)
        // Locale-aware, not a fixed format.
        let de = HistoryRowPresentation.make(entry(1, started: Date(timeIntervalSince1970: 1_600_000_000)), calendar: cal, locale: Locale(identifier: "de_DE")).timeText
        XCTAssertNotEqual(de, old)
        XCTAssertEqual(row(entry(1, started: nil)).timeText.isEmpty, false)
    }
}

@MainActor
final class HistoryModelTests: XCTestCase {
    var fake: FakeEngine!
    var store: AppStore!
    var model: HistoryModel!
    let work = StoredAccount(displayName: "Work", username: "1003", domain: "pbx.example")
    let home = StoredAccount(displayName: "Home", username: "1004", domain: "pbx.example")

    override func setUp() async throws {
        fake = FakeEngine(); fake.autoIncrement = true
        store = AppStore(factory: { [fake] in fake! })
        model = HistoryModel(store: store)
        store.onStateChange = { [model] old, new in model!.stateDidChange(old: old, new: new) }
    }

    func start(registered: [StoredAccount] = []) async {
        fake.seedSaved([work.saved(), home.saved()].enumerated().map { var s = $0.element; s.sortOrder = Int32($0.offset); return s })
        await store.start()
        for (i, a) in [work, home].enumerated() where registered.contains(where: { $0.id == a.id }) {
            fake.send(.registration(accountID: AccountID(rawValue: Int32(i + 1)), state: .registered, sipStatus: 200, reason: "OK"))
        }
        _ = await waitUntil { self.store.state.dialableProfiles.count == registered.count }
    }
    func waitUntil(_ cond: @escaping @MainActor () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(5)
        while Date() < end { if cond() { return true }; try? await Task.sleep(nanoseconds: 10_000_000) }
        return cond()
    }
    func rows(_ n: Int) -> [HistoryEntry] { (0..<n).map { entry(Int64(n - $0)) } }   // ids n...1 newest first

    // MARK: paging

    func testFirstPageThenPagingOnScroll() async {
        fake.historyRows = rows(120)
        await start()
        await model.reload()
        XCTAssertEqual(model.entries.count, 50, "page size 50")
        XCTAssertEqual(model.total, 120); XCTAssertTrue(model.canLoadMore)
        XCTAssertEqual(model.entries.first?.id, 120, "newest first")
        await model.loadMoreIfNeeded(after: model.entries[10].id)
        XCTAssertEqual(model.entries.count, 50, "a row in the middle does not load more")
        await model.loadMoreIfNeeded(after: model.entries.last!.id)
        XCTAssertEqual(model.entries.count, 100)
        await model.loadMoreIfNeeded(after: model.entries.last!.id)
        XCTAssertEqual(model.entries.count, 120); XCTAssertFalse(model.canLoadMore)
        XCTAssertEqual(Set(model.entries.map(\.id)).count, 120, "no duplicates")
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("history:") }, ["history:0:50", "history:50:50", "history:100:50"])
        await model.loadMore()
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("history:") }.count, 3, "nothing to load: no extra read")
        await store.shutdown()
    }

    func testEmptyHistory() async {
        await start()
        await model.reload()
        XCTAssertTrue(model.loaded); XCTAssertTrue(model.entries.isEmpty); XCTAssertEqual(model.total, 0)
        XCTAssertNil(model.unavailableReason)
        await store.shutdown()
    }

    // MARK: reload on event

    func testReloadsOnHistoryChangedKeepingTheLoadedRange() async {
        fake.historyRows = rows(120)
        await start()
        await model.reload(); await model.loadMore()
        XCTAssertEqual(model.entries.count, 100)
        fake.historyRows = [entry(121)] + fake.historyRows      // a call ended
        fake.send(.historyChanged)
        let refreshed = await waitUntil { self.model.total == 121 }
        XCTAssertTrue(refreshed, "the model re-reads on the event")
        XCTAssertEqual(model.entries.first?.id, 121)
        XCTAssertEqual(model.entries.count, 100, "the pages already shown are re-read, not reset to one page")
        await store.shutdown()
    }

    func testNoReadIsMadeWithoutAChangeEvent() async {
        fake.historyRows = rows(3)
        await start()
        await model.reload()
        let before = fake.dbCalls.count
        fake.send(.callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing, remoteURI: "sip:x", sipStatus: 0, reason: ""))
        try? await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual(fake.dbCalls.count, before)
        await store.shutdown()
    }

    func testReadErrorIsSurfaced() async {
        await start()
        fake.failHistory = DringgError(rawStatus: 5, code: .storage, message: "disk I/O error")
        await model.reload()
        XCTAssertTrue(model.error?.detail.contains("disk I/O error") == true)
        await store.shutdown()
    }

    func testNoPersistenceMeansAnExplanationNotAnError() async {
        fake.persistenceStatus = .unavailable(path: "/x/dringg.sqlite", reason: "file is not a database")
        await start()
        await model.reload()
        XCTAssertTrue(model.unavailableReason?.contains("/x/dringg.sqlite") == true)
        XCTAssertNil(model.error); XCTAssertTrue(model.entries.isEmpty)
        XCTAssertEqual(fake.dbCalls, [], "the engine is not asked")
        await store.shutdown()
        fake = FakeEngine(); fake.persistenceStatus = .disabled
        let s2 = AppStore(factory: { [fake] in fake! }); let m2 = HistoryModel(store: s2)
        await s2.start()
        XCTAssertTrue(m2.unavailableReason?.contains("not recorded") == true)
        await s2.shutdown()
    }

    // MARK: delete / clear

    func testDeleteAndClearMapToEngineCallsAndReload() async {
        fake.historyRows = rows(3)
        await start()
        await model.reload()
        await model.delete(2)
        XCTAssertEqual(fake.dbCalls.filter { $0.hasPrefix("deleteHistoryEntry") }, ["deleteHistoryEntry:2"])
        XCTAssertEqual(model.entries.map(\.id), [3, 1])
        await model.delete(2)           // already gone: not an error
        XCTAssertNil(model.error)
        await model.clear()
        XCTAssertTrue(fake.dbCalls.contains("clearHistory"))
        XCTAssertTrue(model.entries.isEmpty); XCTAssertEqual(model.total, 0)
        await store.shutdown()
    }

    // MARK: call back

    func testAccountResolutionTable() {
        let w = AccountProfile(settings: work, engineID: AccountID(rawValue: 1))
        let h = AccountProfile(settings: home, engineID: AccountID(rawValue: 2))
        func resolve(_ uuid: UUID?, profiles: [AccountProfile], dialable: [AccountProfile]) -> UUID? {
            try? HistoryModel.accountForCallBack(accountUUID: uuid, profiles: profiles, dialable: dialable).get().id
        }
        XCTAssertEqual(resolve(home.id, profiles: [w, h], dialable: [w, h]), home.id, "the entry's own account")
        XCTAssertEqual(resolve(nil, profiles: [w, h], dialable: [w, h]), work.id, "no account on the entry: default")
        XCTAssertEqual(resolve(UUID(), profiles: [w, h], dialable: [w, h]), work.id, "deleted account: default")
        XCTAssertEqual(resolve(UUID(), profiles: [w, h], dialable: [h]), home.id, "default = first registered")
        XCTAssertNil(resolve(home.id, profiles: [w, h], dialable: [w]), "the entry's account exists but is not registered: no silent switch")
        if case .failure(let e) = HistoryModel.accountForCallBack(accountUUID: home.id, profiles: [w, h], dialable: [w]) {
            XCTAssertTrue(e.detail.contains("not registered")); XCTAssertTrue(e.detail.contains("Home"))
        } else { XCTFail("expected failure") }
        XCTAssertNil(resolve(nil, profiles: [w], dialable: []))
    }

    func testCallBackUsesTheEntrysAccount() async {
        await start(registered: [work, home])
        var placed = 0
        model.onCallPlaced = { placed += 1 }
        await model.callBack(entry(1, uri: "sip:alice@pbx.example", account: home.id))
        XCTAssertEqual(fake.calls.last, "makeCall:2:sip:alice@pbx.example", "the entry's account (engine id 2), full URI")
        XCTAssertEqual(placed, 1); XCTAssertNil(model.error)
        await store.shutdown()
    }

    func testCallBackFallsBackToTheDefaultAccountWhenTheEntrysAccountIsGone() async {
        await start(registered: [work, home])
        await model.callBack(entry(1, uri: "sip:alice@pbx.example", account: UUID()))
        XCTAssertEqual(fake.calls.last, "makeCall:1:sip:alice@pbx.example")
        await model.callBack(entry(2, uri: "sip:bob@pbx.example", account: nil))
        XCTAssertEqual(fake.calls.last, "makeCall:1:sip:bob@pbx.example")
        await store.shutdown()
    }

    func testCallBackErrorsAreShownNotThrown() async {
        await start(registered: [work])
        await model.callBack(entry(1, uri: "sip:alice@pbx.example", account: home.id))
        XCTAssertTrue(model.error?.detail.contains("not registered") == true)
        XCTAssertFalse(fake.calls.contains { $0.hasPrefix("makeCall") })
        model.dismissError()
        fake.failWith = DringgError(rawStatus: 1, code: .invalidArgument, message: "invalid destination")
        await model.callBack(entry(2, uri: "sip:???", account: work.id))
        XCTAssertTrue(model.error?.detail.contains("invalid destination") == true)
        await model.callBack(entry(3, uri: ""))
        XCTAssertEqual(model.error?.detail, "Enter a number or address.")
        await store.shutdown()
    }

    func testCallBackDisabledAtTheCallLimitLikeTheDialTab() async {
        await start(registered: [work])
        for i in 0..<4 {
            fake.send(.callState(callID: CallID(rawValue: Int32(i + 1)), accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing, remoteURI: "sip:x", sipStatus: 0, reason: ""))
        }
        _ = await waitUntil { self.store.state.liveCalls.count == 4 }
        XCTAssertEqual(model.callBackDisabledReason(entry(1)), "Maximum of 4 calls reached. End a call first.")
        await store.shutdown()
    }

    func testHistoryIsAReadThroughNotMirroredIntoAppState() async {
        fake.historyRows = rows(5)
        await start()
        await model.reload()
        XCTAssertEqual(model.entries.count, 5)
        XCTAssertEqual(store.state.historyRevision, 0)
        XCTAssertFalse(String(reflecting: store.state).contains("HistoryEntry"))
        await store.shutdown()
    }
}
