@testable import DringgKit
import XCTest
@testable import DringgAppCore

/// MAC-FIX-003: transfer outcome unknown, tombstoned calls, user-handled timing, sanitised remote text, history dates from
/// the injected clock, account form limits, notifier missed-call removal. Behaviour mirrors the Rust port (dringg-app-core).

/// Hostile strings from the network: control characters, RTL override, zero-width, newlines, very long.
let hostileStrings: [(name: String, text: String)] = [
    ("control", "Busy\u{0007}\u{0000}\u{001B}[31m Here"),
    ("rtl override", "Busy \u{202E}ereH yzuB\u{202C}"),
    ("embedded newlines", "Busy\nHere\r\nNow\u{2028}Again\u{2029}End"),
    ("zero width", "Bu\u{200B}sy\u{FEFF} Here\u{2066}x"),
    ("very long", String(repeating: "x", count: 5_000)),
]

func assertClean(_ s: String, max: Int, _ name: String, file: StaticString = #filePath, line: UInt = #line) {
    for scalar in s.unicodeScalars {
        switch scalar.properties.generalCategory {
        case .control, .format, .lineSeparator, .paragraphSeparator:
            XCTFail("\(name): U+\(String(scalar.value, radix: 16)) survived in \(s.debugDescription)", file: file, line: line)
        default: break
        }
    }
    XCTAssertLessThanOrEqual(s.count, max, "\(name): too long", file: file, line: line)
}

// MARK: 1. transfer outcome unknown

final class TransferOutcomeUnknownTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    let a = CallID(rawValue: 1)

    func cs(_ s: CallState, status: Int32 = 0) -> Event {
        .callState(callID: a, accountID: acc, state: s, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: status, reason: "")
    }
    func tr(_ s: TransferState, _ status: Int32 = 0, _ reason: String = "") -> Event {
        .callTransfer(accountID: acc, callID: a, state: s, sipStatus: status, reason: reason)
    }
    func state(_ events: [Event]) -> AppState { events.reduce(AppState()) { reduce($0, $1, now: t0) } }

    func testEndedWithoutAFinalStateMakesTheOutcomeUnknown() {
        let cases: [(String, [Event])] = [
            ("requested", [cs(.active), tr(.requested), cs(.ended)]),
            ("accepted", [cs(.active), tr(.requested), tr(.accepted, 202), cs(.ended)]),
            ("accepted without requested", [cs(.active), tr(.accepted, 202), cs(.ended, status: 200)]),
            ("progress", [cs(.active), tr(.requested), tr(.accepted, 202), tr(.progress, 180), cs(.ended)]),
        ]
        for (name, evs) in cases {
            let c = state(evs).calls[a]!
            XCTAssertEqual(c.transfer?.phase, .outcomeUnknown, name)
            XCTAssertFalse(c.transfer!.isInProgress, "\(name): no longer in progress")
            XCTAssertFalse(c.transfer!.failureDismissed, name)
        }
    }

    func testFailedBeforeEndedAndSucceededStayAsTheyAre() {
        XCTAssertEqual(state([cs(.active), tr(.requested), tr(.failed, 0, "call ended"), cs(.ended)]).calls[a]?.transfer?.phase, .failed)
        XCTAssertEqual(state([cs(.active), tr(.requested), tr(.succeeded, 200), cs(.ended)]).calls[a]?.transfer?.phase, .succeeded)
        XCTAssertNil(state([cs(.active), cs(.ended)]).calls[a]?.transfer, "no transfer, nothing to mark")
    }

    func testNothingChangesTheUnknownOutcomeAfterwards() {
        let s = state([cs(.active), tr(.requested), tr(.accepted, 202), cs(.ended)])
        for late in [tr(.failed, 603), tr(.succeeded, 200), tr(.requested), tr(.progress, 180), cs(.ended, status: 500)] {
            XCTAssertEqual(reduce(s, late, now: t0), s)
        }
    }

    func testPresentationIsNeutralDismissibleAndNeverSaysFailedOrTransferring() {
        let c = state([cs(.active), tr(.requested), tr(.accepted, 202), cs(.ended)]).calls[a]!
        let card = CallCardPresentation.make(c, accountTitle: nil)
        let t = card.transfer!
        XCTAssertEqual(t.text, "Transfer outcome unknown")
        XCTAssertEqual(t.detail, "The call ended before the transfer was confirmed. The other party may have completed it.")
        XCTAssertEqual(t.kind, .outcomeUnknown)
        XCTAssertTrue(t.isDismissible)
        XCTAssertFalse((t.text + (t.detail ?? "")).lowercased().contains("fail"))
        XCTAssertFalse(t.text.contains("Transferring"))
        XCTAssertEqual(card.state.text, "Call ended", "not 'Failed', not 'Transferred'")
        XCTAssertTrue(TransferPresentation.canStart(c.transfer), "not in flight")
        // The Calls tab row says the same.
        var s = AppState(); s.calls[a] = c
        XCTAssertEqual(CallListPresentation.rows(s)[0].transfer?.text, "Transfer outcome unknown")
    }

    func testEndedCardWaitsForTheMessageToBeDismissed() {
        var s = state([cs(.active), tr(.requested), tr(.accepted, 202), cs(.ended)])
        XCTAssertNil(CallCardPresentation.make(s.calls[a]!, accountTitle: nil).autoDismissAfter, "stays until dismissed")
        s.dismissTransferFailure(a)
        XCTAssertEqual(s.calls[a]?.transfer?.failureDismissed, true)
        let after = CallCardPresentation.make(s.calls[a]!, accountTitle: nil)
        XCTAssertNil(after.transfer)
        XCTAssertEqual(after.autoDismissAfter, CallCardPresentation.endedCollapseSeconds, "the normal collapse resumes")
        // A plain ended call without a transfer still collapses on its own.
        let plain = state([cs(.active), cs(.ended)])
        XCTAssertEqual(CallCardPresentation.make(plain.calls[a]!, accountTitle: nil).autoDismissAfter, 3)
    }

    func testSucceededThenEndedStillReadsTransferred() {
        let c = state([cs(.active), tr(.requested), tr(.succeeded, 200), cs(.ended, status: 200)]).calls[a]!
        XCTAssertEqual(CallCardPresentation.make(c, accountTitle: nil).state.text, "Transferred")
    }
}

// MARK: 2. tombstones

final class TombstoneTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    func cs(_ id: Int32, _ s: CallState) -> Event {
        .callState(callID: CallID(rawValue: id), accountID: acc, state: s, direction: .outgoing, remoteURI: "sip:x", sipStatus: 0, reason: "")
    }

    func ended(_ id: Int32) -> AppState {
        var s = reduce(reduce(AppState(), cs(id, .active), now: t0), cs(id, .ended), now: t0)
        s.dismissCall(CallID(rawValue: id))
        return s
    }

    func testLateOrDuplicateEventsDoNotRecreateADismissedCall() {
        let s = ended(7)
        XCTAssertTrue(s.calls.isEmpty)
        let id = CallID(rawValue: 7)
        let late: [Event] = [
            cs(7, .ended), cs(7, .active), cs(7, .dialing),
            .callMedia(callID: id, state: .active, srtpActive: true, codec: "opus"),
            .callTransfer(accountID: acc, callID: id, state: .requested, sipStatus: 0, reason: ""),
            .dtmf(callID: id, digit: "1"),
        ]
        for e in late {
            let n = reduce(s, e, now: t0)
            XCTAssertTrue(n.calls.isEmpty, "\(e) created a zombie call")
            XCTAssertTrue(n.liveCalls.isEmpty); XCTAssertTrue(n.canPlaceCall)
            XCTAssertEqual(n.audioFocus, nil)
        }
        // A different id is unaffected.
        XCTAssertEqual(reduce(s, cs(8, .dialing), now: t0).calls.count, 1)
    }

    func testDismissOnlyRetiresEndedCallsAndEndedIdsAreRemembered() {
        var s = reduce(AppState(), cs(1, .active), now: t0)
        s.dismissCall(CallID(rawValue: 1))
        XCTAssertNotNil(s.calls[CallID(rawValue: 1)], "a live call cannot be dismissed")
        s = reduce(s, cs(1, .ended), now: t0)
        s.dismissCall(CallID(rawValue: 1))
        XCTAssertNil(s.calls[CallID(rawValue: 1)])
        XCTAssertNil(reduce(s, cs(1, .active), now: t0).calls[CallID(rawValue: 1)])
    }

    func testTombstonesAreBoundedKeepingTheMostRecent() {
        var s = AppState()
        let total = AppState.retiredCallLimit + 44
        for i in 1...total {
            s = reduce(s, cs(Int32(i), .ended), now: t0)
            s.dismissCall(CallID(rawValue: Int32(i)))
        }
        XCTAssertLessThanOrEqual(s.retiredCalls.count, AppState.retiredCallLimit)
        XCTAssertEqual(s.retiredCalls.count, AppState.retiredCallLimit)
        XCTAssertTrue(reduce(s, cs(Int32(total), .active), now: t0).calls.isEmpty, "the newest are remembered")
        XCTAssertTrue(reduce(s, cs(Int32(total - 255), .active), now: t0).calls.isEmpty, "the last 256 are remembered")
        XCTAssertFalse(reduce(s, cs(1, .active), now: t0).calls.isEmpty, "the oldest fell out of the bounded set")
    }

    func testEngineRestartForgetsTombstones() {
        var s = ended(7)
        XCTAssertTrue(reduce(s, cs(7, .active), now: t0).calls.isEmpty)
        s.engineRestarted()
        XCTAssertTrue(s.retiredCalls.isEmpty)
        XCTAssertEqual(reduce(s, cs(7, .active), now: t0).calls.count, 1, "a new engine reuses call ids")
    }
}

@MainActor
final class TombstoneStoreTests: XCTestCase {
    func testLateEventAfterDismissThroughTheStore() async {
        let fake = FakeEngine(); let store = AppStore(factory: { fake })
        await store.start()
        let id = CallID(rawValue: 3), acc = AccountID(rawValue: 1)
        fake.send(.callState(callID: id, accountID: acc, state: .ended, direction: .outgoing, remoteURI: "sip:x", sipStatus: 200, reason: ""))
        await waitFor { store.calls[id]?.isEnded == true }
        store.dismissCall(id)
        XCTAssertNil(store.calls[id])
        fake.send(.callState(callID: id, accountID: acc, state: .ended, direction: .outgoing, remoteURI: "sip:x", sipStatus: 200, reason: ""))
        fake.send(.callMedia(callID: id, state: .active, srtpActive: false, codec: "x"))
        fake.send(.historyChanged)   // processed after the two above (single ordered stream)
        await waitFor { store.state.historyRevision == 1 }
        XCTAssertNil(store.calls[id], "no zombie card")
        await store.shutdown()
    }
    func waitFor(_ c: @escaping @MainActor () -> Bool) async {
        let end = Date().addingTimeInterval(5)
        while !c() && Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
    }
}

// MARK: 3. user-handled only after the engine call succeeded

@MainActor
final class UserHandledTimingTests: XCTestCase {
    let acc = AccountID(rawValue: 1), id = CallID(rawValue: 5)

    func make() async -> (AppStore, FakeEngine) {
        let fake = FakeEngine()
        let store = AppStore(factory: { fake }, microphone: FakeMicrophone(.authorized))
        await store.start()
        fake.send(.callState(callID: id, accountID: acc, state: .incoming, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 0, reason: ""))
        await waitFor { [id] in store.calls[id]?.state == .incoming }
        return (store, fake)
    }
    func end(_ fake: FakeEngine, _ store: AppStore) async {
        fake.send(.callState(callID: id, accountID: acc, state: .ended, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 487, reason: ""))
        await waitFor { [id] in store.calls[id]?.isEnded == true }
    }
    func waitFor(_ c: @escaping @MainActor () -> Bool) async {
        let end = Date().addingTimeInterval(5)
        while !c() && Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
    }
    let failure = DringgError(rawStatus: 1, code: .invalidState, message: "engine refused")

    func testAnswerThatFailedStillCountsAsMissedWhenTheCallEnds() async {
        let (store, fake) = await make()
        fake.failWith = failure
        await store.answer(id)
        XCTAssertEqual(fake.calls, ["answer:5"])
        XCTAssertEqual(store.calls[id]?.userHandled, false, "the engine call failed: not handled")
        await end(fake, store)
        XCTAssertEqual(store.state.missedCalls.map(\.id), [id])
        await store.shutdown()
    }

    func testHangUpThatFailedStillCountsAsMissed() async {
        let (store, fake) = await make()
        fake.failWith = failure
        await store.hangUp(id)
        XCTAssertEqual(store.calls[id]?.userHandled, false)
        await end(fake, store)
        XCTAssertEqual(store.state.missedCalls.map(\.id), [id])
        await store.shutdown()
    }

    func testSuccessfulDeclineAndAnswerAreNotMissed() async {
        let (store, fake) = await make()
        await store.hangUp(id)   // decline of a ringing call
        XCTAssertEqual(store.calls[id]?.userHandled, true)
        await end(fake, store)
        XCTAssertTrue(store.state.missedCalls.isEmpty, "a declined call is not missed")
        await store.shutdown()

        let (store2, fake2) = await make()
        await store2.answer(id)
        XCTAssertEqual(store2.calls[id]?.userHandled, true)
        await end(fake2, store2)
        XCTAssertTrue(store2.state.missedCalls.isEmpty)
        await store2.shutdown()
    }

    func testAcceptedAnswerAndDeclineNotifyObserversBeforeTheNextCallEvent() async {
        for answering in [true, false] {
            let (store, fake) = await make()
            var handledTransitions = 0
            store.onStateChange = { [id] old, new in
                if old.calls[id]?.userHandled == false && new.calls[id]?.userHandled == true {
                    handledTransitions += 1
                }
            }
            fake.failWith = failure
            if answering { await store.answer(id) } else { await store.hangUp(id) }
            XCTAssertEqual(handledTransitions, 0, "a failed intent must leave the ringtone running")
            fake.failWith = nil
            if answering { await store.answer(id) } else { await store.hangUp(id) }
            XCTAssertEqual(store.calls[id]?.state, .incoming, "the fake has not sent a new signaling event")
            XCTAssertEqual(handledTransitions, 1, "observers can silence the handled call immediately")
            await store.shutdown()
        }
    }

    func testEndedEventThatOvertakesTheSuccessfulHangUpIsNotLeftMissed() {
        // The core's ENDED can be folded in before `hangUp` returns to the main actor; marking afterwards retracts it.
        var s = reduce(AppState(), .callState(callID: id, accountID: acc, state: .incoming, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 0, reason: ""), now: Date())
        s = reduce(s, .callState(callID: id, accountID: acc, state: .ended, direction: .incoming, remoteURI: "sip:a@x", sipStatus: 487, reason: ""), now: Date())
        XCTAssertEqual(s.missedCalls.map(\.id), [id])
        s.markUserHandled(id)
        XCTAssertTrue(s.missedCalls.isEmpty)
        XCTAssertEqual(s.calls[id]?.userHandled, true)
    }
}

// MARK: 4. remote text is sanitised at the presentation layer

final class RemoteTextSanitisationTests: XCTestCase {
    func testCallFailureText() {
        for (name, h) in hostileStrings {
            let p = CallPresentation.make(CallPresentationInput(state: .ended, direction: .outgoing, sipStatus: 500, reason: h))
            XCTAssertTrue(p.text.hasPrefix("Failed: 500"), name)
            assertClean(p.text, max: 100, "call failure \(name)")
            let noAudio = CallPresentation.make(CallPresentationInput(state: .active, media: .error, reason: h))
            assertClean(noAudio.detail ?? "", max: 130, "no audio \(name)")
        }
        let serverErr = CallPresentation.make(CallPresentationInput(state: .ended, sipStatus: 500, reason: "Server Internal Error"))
        XCTAssertEqual(serverErr.text, "Provider temporarily unavailable", "plain-language primary text")
        XCTAssertEqual(serverErr.technicalDetail, "SIP 500 Server Internal Error", "ordinary text is untouched in technicalDetail")
    }

    func testRegistrationDetail() {
        for (name, h) in hostileStrings {
            for status: Int32 in [0, 403, 503] {
                for st in [RegistrationState.failed, .registered, .inProgress] {
                    let p = RegistrationPresentation.make(state: st, sipStatus: status, reason: h)
                    assertClean(p.detail ?? "", max: 130, "registration detail \(name)/\(status)")
                    assertClean(p.technicalDetail ?? "", max: 130, "registration technicalDetail \(name)/\(status)")
                    assertClean(p.text, max: 60, "registration text \(name)")
                }
            }
        }
        let f503 = RegistrationPresentation.make(state: .failed, sipStatus: 503, reason: "Service Unavailable")
        XCTAssertNil(f503.detail)
        XCTAssertEqual(f503.technicalDetail, "SIP 503 Service Unavailable")
        let fDns = RegistrationPresentation.make(state: .failed, sipStatus: 0, reason: "dns failed")
        XCTAssertNil(fDns.detail)
        XCTAssertEqual(fDns.technicalDetail, "dns failed")
    }

    func testRegistrationNotice() {
        for (name, h) in hostileStrings {
            for status: Int32 in [0, 503] {
                let n = RegistrationNotice.make(state: .failed, sipStatus: status, reason: h, network: .online)!
                assertClean(n.text, max: 130, "notice \(name)/\(status)")
                assertClean(n.technicalDetail ?? "", max: 130, "notice technicalDetail \(name)/\(status)")
                XCTAssertTrue(n.text.hasSuffix("will retry automatically"), name)
            }
        }
        let n503 = RegistrationNotice.make(state: .failed, sipStatus: 503, reason: "Service Unavailable", network: .online)
        XCTAssertEqual(n503?.text, "Provider temporarily unavailable \u{2014} will retry automatically")
        XCTAssertEqual(n503?.technicalDetail, "SIP 503 Service Unavailable")
        let nTimeout = RegistrationNotice.make(state: .failed, sipStatus: 0, reason: "  timeout ", network: .online)
        XCTAssertEqual(nTimeout?.text, "Could not reach the server \u{2014} will retry automatically")
        XCTAssertEqual(nTimeout?.technicalDetail, "timeout")
    }

    func testAccountTitles() {
        for (name, h) in hostileStrings {
            var c = AccountConfiguration(username: "u", domain: "d"); c.displayName = h
            assertClean(AccountSummary(c).title, max: 121, "summary title \(name)")
            let stored = StoredAccount(displayName: h, username: "u", domain: "d")
            assertClean(stored.title, max: 121, "stored title \(name)")
            // Hostile user and domain (the fallback title) too.
            assertClean(StoredAccount(username: h, domain: h).title, max: 121, "fallback title \(name)")
        }
        XCTAssertEqual(StoredAccount(displayName: "Work", username: "u", domain: "d").title, "Work")
        XCTAssertEqual(StoredAccount(displayName: "\u{202E}\u{0007}", username: "u", domain: "d").title, "u@d", "nothing left: fall back")
    }

    func testRemoteNameOnCardsAndRows() {
        for (name, h) in hostileStrings {
            let uri = "\"\(h)\" <sip:alice@example.com>"
            var s = AppState()
            s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .incoming, direction: .incoming,
                                     remoteURI: uri, sipStatus: 0, reason: ""), now: Date())
            let c = s.calls[CallID(rawValue: 1)]!
            let card = CallCardPresentation.make(c, accountTitle: nil)
            assertClean(card.remoteName, max: 121, "card name \(name)")
            assertClean(CallListPresentation.rows(s)[0].remoteName, max: 121, "row name \(name)")
        }
    }
}

// MARK: 5. history dates come from the injected clock

final class HistoryDateTests: XCTestCase {
    func cal(_ tz: String) -> Calendar { var c = Calendar(identifier: .gregorian); c.timeZone = TimeZone(identifier: tz)!; return c }
    func iso(_ s: String) -> Date { ISO8601DateFormatter().date(from: s)! }
    func text(_ at: String, now: String, tz: String = "UTC", locale: String = "en_US") -> String {
        HistoryRowPresentation.make(entry(1, started: iso(at)), now: iso(now), calendar: cal(tz), locale: Locale(identifier: locale)).timeText
    }

    func testTodayYesterdayAndOlderFromTheInjectedNow() {
        let now = "2024-03-15T10:00:00Z"
        XCTAssertTrue(text("2024-03-15T09:59:00Z", now: now).hasPrefix("Today"), text("2024-03-15T09:59:00Z", now: now))
        XCTAssertTrue(text("2024-03-14T08:00:00Z", now: now).hasPrefix("Yesterday"))
        let older = text("2024-03-13T08:00:00Z", now: now)
        XCTAssertFalse(older.contains("Today") || older.contains("Yesterday"), older)
        XCTAssertTrue(older.contains("2024"), older)
        // Not relative to the real current date: a fixed date years ago is "Today" for a `now` on that day.
        XCTAssertTrue(text("2001-09-09T01:46:40Z", now: "2001-09-09T23:00:00Z").hasPrefix("Today"))
    }

    func testMidnightBoundary() {
        let now = "2024-03-15T00:00:01Z"   // one second into the day
        XCTAssertTrue(text("2024-03-15T00:00:00Z", now: now).hasPrefix("Today"))
        XCTAssertTrue(text("2024-03-14T23:59:59Z", now: now).hasPrefix("Yesterday"))
        XCTAssertTrue(text("2024-03-14T00:00:00Z", now: now).hasPrefix("Yesterday"))
        let two = text("2024-03-13T23:59:59Z", now: now)
        XCTAssertFalse(two.hasPrefix("Yesterday") || two.hasPrefix("Today"), two)
        let late = "2024-03-15T23:59:59Z"
        XCTAssertTrue(text("2024-03-15T00:00:00Z", now: late).hasPrefix("Today"))
        XCTAssertFalse(text("2024-03-16T00:00:00Z", now: late).hasPrefix("Today"), "tomorrow (clock skew) is not today")
    }

    func testTheTimeZoneDecidesTheDayNotTheMachine() {
        // 2024-03-15T10:00Z is 23:00 on the 15th in Auckland (UTC+13) and 03:00 on the 15th in Los Angeles (UTC-7).
        let now = "2024-03-15T10:00:00Z"
        let a1 = text("2024-03-14T11:30:00Z", now: now, tz: "Pacific/Auckland")   // 00:30 on the 15th there
        XCTAssertTrue(a1.hasPrefix("Today"), a1)
        XCTAssertTrue(a1.contains("12:30"), a1)
        let a2 = text("2024-03-15T11:30:00Z", now: now, tz: "Pacific/Auckland")   // 00:30 on the 16th there
        XCTAssertFalse(a2.hasPrefix("Today"), a2)
        let la = text("2024-03-15T08:00:00Z", now: now, tz: "America/Los_Angeles")  // 01:00 on the 15th
        XCTAssertTrue(la.hasPrefix("Today"), la)
        let la2 = text("2024-03-15T06:59:00Z", now: now, tz: "America/Los_Angeles")  // 23:59 on the 14th
        XCTAssertTrue(la2.hasPrefix("Yesterday"), la2)
        XCTAssertTrue(la2.contains("11:59"), la2)
    }

    func testLocaleStillDecidesTheWordsAndTimeFormat() {
        let now = "2024-03-15T10:00:00Z"
        let de = text("2024-03-15T09:15:00Z", now: now, locale: "de_DE")
        XCTAssertTrue(de.contains("Heute"), de)
        XCTAssertTrue(de.contains("09:15"), de)
        XCTAssertTrue(text("2024-03-14T09:15:00Z", now: now, locale: "de_DE").contains("Gestern"))
        let en = text("2024-03-15T21:15:00Z", now: "2024-03-15T22:00:00Z")
        XCTAssertTrue(en.contains("9:15"), en)
        XCTAssertNotEqual(text("2024-03-01T09:15:00Z", now: now, locale: "de_DE"), text("2024-03-01T09:15:00Z", now: now))
        XCTAssertEqual(HistoryRowPresentation.make(entry(1, started: nil), now: iso(now), calendar: cal("UTC"), locale: Locale(identifier: "en_US")).timeText.isEmpty, false)
    }

    func testDaylightSavingDayKeepsTheWallClockTime() {
        // 2024-03-10 02:30 does not exist in New York; the proxy used for the relative words must not shift what is shown.
        let now = "2024-03-10T20:00:00Z"
        let t = text("2024-03-10T12:30:00Z", now: now, tz: "America/New_York")   // 08:30 EDT
        XCTAssertTrue(t.hasPrefix("Today"), t)
        XCTAssertTrue(t.contains("8:30"), t)
    }
}

// MARK: 6. account form limits

final class AccountFormLimitTests: XCTestCase {
    func valid() -> AccountForm { var f = AccountForm(tlsAvailable: false); f.username = "1003"; f.domain = "pbx"; return f }

    /// Builds a string of exactly `bytes` UTF-8 bytes from repeated `unit`, padded with ASCII.
    func s(_ unit: String, bytes: Int) -> String {
        let per = unit.utf8.count
        let r = String(repeating: unit, count: bytes / per) + String(repeating: "a", count: bytes % per)
        XCTAssertEqual(r.utf8.count, bytes)
        return r
    }

    func testByteLimitsTable() {
        struct F { let field: AccountForm.Field; let limit: Int; let set: (inout AccountForm, String) -> Void }
        let fields: [F] = [
            F(field: .displayName, limit: 127) { $0.displayName = $1 },
            F(field: .username, limit: 127) { $0.username = $1 },
            F(field: .authUsername, limit: 127) { $0.authUsername = $1 },
            F(field: .domain, limit: 255) { $0.domain = $1 },
            F(field: .outboundProxy, limit: 255) { $0.outboundProxy = $1 },
        ]
        for f in fields {
            for unit in ["a", "\u{e9}", "\u{20AC}", "\u{1F600}"] {   // 1, 2, 3 and 4 bytes per character
                var atLimit = valid(); f.set(&atLimit, s(unit, bytes: f.limit))
                XCTAssertNil(atLimit.problem(f.field), "\(f.field) \(f.limit) bytes of \(unit) is allowed")
                XCTAssertTrue(atLimit.canSave, "\(f.field) at limit \(unit)")
                var over = valid(); f.set(&over, s(unit, bytes: f.limit + 1))
                let msg = over.problem(f.field)
                XCTAssertNotNil(msg, "\(f.field) \(f.limit + 1) bytes of \(unit) is rejected")
                XCTAssertTrue(msg?.contains("too long") == true, "\(msg ?? "nil")")
                XCTAssertFalse(msg?.contains("bytes") ?? true, "plain-language message hides byte count: \(msg ?? "nil")")
                XCTAssertFalse(over.canSave)
            }
            // Characters are not bytes: 64 two-byte characters are only 64 characters but 128 bytes.
            var chars = valid(); f.set(&chars, String(repeating: "\u{e9}", count: f.limit / 2 + 1))
            XCTAssertNotNil(chars.problem(f.field), "\(f.field): counted in bytes")
            // Whitespace around the value is trimmed before saving, so it does not count.
            var padded = valid(); f.set(&padded, "  " + s("a", bytes: f.limit) + " ")
            XCTAssertNil(padded.problem(f.field), "\(f.field): trimmed value is what counts")
        }
    }

    func testRequiredFieldMessagesAreUnchanged() {
        var f = AccountForm(tlsAvailable: false)
        XCTAssertEqual(f.problem(.username), "Enter the user name.")
        XCTAssertEqual(f.problem(.domain), "Enter the server (domain).")
        f.username = String(repeating: "a", count: 200)
        XCTAssertTrue(f.problem(.username)?.contains("too long") == true)
    }

    func testExpiryMaximum() {
        let cases: [(String, Bool)] = [("", true), ("0", true), ("1", true), ("3600", true), ("86400", true), (" 86400 ", true),
                                       ("86401", false), ("100000", false), ("4294967295", false), ("4294967296", false), ("-1", false), ("abc", false)]
        for (v, ok) in cases {
            var f = valid(); f.expiry = v
            XCTAssertEqual(f.problem(.expiry) == nil, ok, "expiry \(v.debugDescription)")
            XCTAssertEqual(f.canSave, ok, "expiry \(v.debugDescription)")
        }
        var f = valid(); f.expiry = "86401"
        XCTAssertTrue(f.problem(.expiry)?.contains("86400") == true, f.problem(.expiry) ?? "nil")
    }
}

// MARK: notifier

@MainActor
final class NotifierMissedRemovalTests: XCTestCase {
    func testMissedNotificationRemovedWhenTheListIsReplacedInOneUpdate() async {
        let center = FakeNotificationCenter(); center.status = .authorized
        let notifier = CallNotifier(center: center) { _ in }
        let acc = AccountID(rawValue: 1), a = CallID(rawValue: 7), b = CallID(rawValue: 8)
        func missed(_ id: CallID) -> MissedCall { MissedCall(id: id, accountID: acc, remoteURI: "sip:x@y", time: Date(timeIntervalSince1970: 1)) }
        var s0 = AppState(); s0.missedCalls = [missed(a)]
        notifier.stateDidChange(from: AppState(), to: s0) { _ in nil }
        await notifier.settle()
        XCTAssertEqual(center.posted.map(\.identifier), ["missed.7"])
        // Calls tab viewed (list cleared) and another call missed, coalesced into one state change.
        var s1 = AppState(); s1.missedCalls = [missed(b)]
        notifier.stateDidChange(from: s0, to: s1) { _ in nil }
        await notifier.settle()
        XCTAssertTrue(center.removed.contains("missed.7"), "the cleared call's notification goes away although the list is not empty")
        XCTAssertFalse(center.removed.contains("missed.8"))
        XCTAssertEqual(center.posted.map(\.identifier), ["missed.7", "missed.8"])
    }

    func testMissedRetractedByAHandledMarkRemovesItsNotification() async {
        let center = FakeNotificationCenter(); center.status = .authorized
        let notifier = CallNotifier(center: center) { _ in }
        let acc = AccountID(rawValue: 1), id = CallID(rawValue: 7)
        var s = AppState()
        s = reduce(s, .callState(callID: id, accountID: acc, state: .incoming, direction: .incoming, remoteURI: "sip:x@y", sipStatus: 0, reason: ""), now: Date())
        var old = s
        s = reduce(s, .callState(callID: id, accountID: acc, state: .ended, direction: .incoming, remoteURI: "sip:x@y", sipStatus: 487, reason: ""), now: Date())
        notifier.stateDidChange(from: old, to: s) { _ in nil }
        old = s
        s.markUserHandled(id)
        notifier.stateDidChange(from: old, to: s) { _ in nil }
        await notifier.settle()
        XCTAssertTrue(center.removed.contains("missed.7"))
    }
}
