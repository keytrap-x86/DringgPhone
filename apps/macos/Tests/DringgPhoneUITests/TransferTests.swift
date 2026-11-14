import DringgKit
import XCTest
@testable import DringgPhoneUI

/// Blind transfer: reducer folding of `Event.callTransfer`, presentation, sheet model and store intent.
final class TransferReducerTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    let a = CallID(rawValue: 1)

    func cs(_ s: CallState, status: Int32 = 0, reason: String = "") -> Event {
        .callState(callID: a, accountID: acc, state: s, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: status, reason: reason)
    }
    func tr(_ s: TransferState, _ status: Int32 = 0, _ reason: String = "") -> Event {
        .callTransfer(accountID: acc, callID: a, state: s, sipStatus: status, reason: reason)
    }
    func fold(_ events: [Event]) -> CallInfo? {
        events.reduce(AppState()) { reduce($0, $1, now: t0) }.calls[a]
    }
    func phase(_ events: [Event]) -> TransferProgress.Phase? { fold(events)?.transfer?.phase }
    let up: [Event] = []

    func testForwardProgressionAndStatusFollowsTheLatestEvent() {
        let base = [cs(.active)]
        XCTAssertNil(fold(base)?.transfer)
        XCTAssertEqual(phase(base + [tr(.requested)]), .requested)
        XCTAssertEqual(phase(base + [tr(.requested), tr(.accepted, 202, "Accepted")]), .accepted)
        let prog = fold(base + [tr(.requested), tr(.accepted, 202), tr(.progress, 100, "Trying"), tr(.progress, 180, "Ringing")])
        XCTAssertEqual(prog?.transfer?.phase, .progress)
        XCTAssertEqual(prog?.transfer?.sipStatus, 180, "progress repeats and the newest status wins")
        XCTAssertEqual(prog?.transfer?.reason, "Ringing")
        let done = fold(base + [tr(.requested), tr(.accepted), tr(.progress, 180), tr(.succeeded, 200, "OK")])
        XCTAssertEqual(done?.transfer?.phase, .succeeded)
        XCTAssertEqual(done?.state, .active, "the core ends our leg later with its own callState event")
    }

    func testAcceptedMayBeSkipped() {
        XCTAssertEqual(phase([cs(.active), tr(.requested), tr(.progress, 100)]), .progress)
        XCTAssertEqual(phase([cs(.active), tr(.requested), tr(.succeeded, 200)]), .succeeded)
        XCTAssertEqual(phase([cs(.active), tr(.progress, 180)]), .progress, "a missing REQUESTED does not lose the transfer")
    }

    func testStatesNeverMoveBackwards() {
        let base = [cs(.active)]
        XCTAssertEqual(phase(base + [tr(.progress, 180), tr(.accepted, 202)]), .progress)
        XCTAssertEqual(phase(base + [tr(.progress, 180), tr(.requested)]), .progress)
        XCTAssertEqual(phase(base + [tr(.accepted), tr(.requested)]), .accepted)
        XCTAssertEqual(fold(base + [tr(.progress, 180), tr(.accepted, 202)])?.transfer?.sipStatus, 180)
        XCTAssertEqual(phase(base + [tr(.requested), tr(.requested)]), .requested, "duplicates are idempotent")
    }

    func testSucceededIsFinal() {
        let base = [cs(.active), tr(.requested), tr(.succeeded, 200)]
        for later in [tr(.failed, 603), tr(.progress, 180), tr(.requested), tr(.accepted)] {
            XCTAssertEqual(phase(base + [later]), .succeeded)
        }
    }

    func testFailedIsFinalUntilANewTransferStarts() {
        let failed = [cs(.active), tr(.requested), tr(.accepted, 202), tr(.failed, 486, "Busy Here")]
        let f = fold(failed)
        XCTAssertEqual(f?.transfer?.phase, .failed)
        XCTAssertEqual(f?.transfer?.sipStatus, 486); XCTAssertEqual(f?.transfer?.reason, "Busy Here")
        XCTAssertEqual(f?.state, .active, "a failed transfer leaves the call as it was")
        for stray in [tr(.progress, 180), tr(.succeeded, 200), tr(.accepted, 202)] {
            XCTAssertEqual(phase(failed + [stray]), .failed, "stray events after a failure are ignored")
        }
        // The user retries: a new REQUESTED starts over (and the dismissed flag is reset).
        var s = failed.reduce(AppState()) { reduce($0, $1, now: t0) }
        s.dismissTransferFailure(a)
        XCTAssertEqual(s.calls[a]?.transfer?.failureDismissed, true)
        s = reduce(s, tr(.requested), now: t0)
        XCTAssertEqual(s.calls[a]?.transfer?.phase, .requested)
        XCTAssertEqual(s.calls[a]?.transfer?.failureDismissed, false)
        s = reduce(s, tr(.succeeded, 200), now: t0)
        XCTAssertEqual(s.calls[a]?.transfer?.phase, .succeeded)
    }

    func testFailedRightBeforeEndedAndNothingAfterEnded() {
        // Core: "our call ends before a final status: FAILED with sip_status 0 right before ENDED".
        let s = [cs(.active), tr(.requested), tr(.failed, 0, "call ended"), cs(.ended, status: 200)]
        let end = fold(s)
        XCTAssertEqual(end?.state, .ended)
        XCTAssertEqual(end?.transfer?.phase, .failed)
        XCTAssertEqual(end?.transfer?.sipStatus, 0)
        // Nothing counts after ENDED; a transfer still in flight at that point has an unknown outcome (MAC-FIX-003).
        XCTAssertEqual(fold([cs(.active), tr(.requested), cs(.ended), tr(.failed, 0)])?.transfer?.phase, .outcomeUnknown)
        XCTAssertEqual(fold([cs(.active), cs(.ended), tr(.requested)])?.transfer, nil)
    }

    func testSuccessThenEndedGivesTransferredPresentation() {
        let c = fold([cs(.active), tr(.requested), tr(.succeeded, 200), cs(.ended, status: 200, reason: "Normal call clearing")])!
        XCTAssertEqual(CallCardPresentation.make(c, accountTitle: nil).state.text, "Transferred")
        let plain = fold([cs(.active), cs(.ended, status: 200)])!
        XCTAssertEqual(CallCardPresentation.make(plain, accountTitle: nil).state.text, "Call ended")
    }

    func testIgnoredNonTransferValues() {
        XCTAssertNil(fold([cs(.active), tr(.none)])?.transfer)
        XCTAssertNil(fold([cs(.active), tr(.unknown(42))])?.transfer)
    }

    func testTransferEventForUnknownCallCreatesTheEntryLikeOtherEvents() {
        XCTAssertEqual(phase([tr(.requested)]), .requested)
    }

    func testHistoryChangedBumpsRevisionOnly() {
        let s0 = AppState()
        let s1 = reduce(s0, .historyChanged, now: t0)
        XCTAssertEqual(s1.historyRevision, 1)
        XCTAssertEqual(reduce(s1, .historyChanged, now: t0).historyRevision, 2)
        XCTAssertEqual(s1.calls, s0.calls)
    }
}

final class TransferPresentationTests: XCTestCase {
    func p(_ phase: TransferProgress.Phase, _ status: Int32 = 0, _ reason: String = "", dismissed: Bool = false) -> TransferPresentation? {
        TransferPresentation.make(TransferProgress(phase: phase, sipStatus: status, reason: reason, failureDismissed: dismissed))
    }

    func testStateMapping() {
        XCTAssertNil(TransferPresentation.make(nil))
        XCTAssertEqual(p(.requested)?.text, "Transfer requested\u{2026}")
        XCTAssertEqual(p(.accepted, 202)?.text, "Transfer accepted\u{2026}")
        XCTAssertEqual(p(.progress, 100)?.text, "Transferring: trying\u{2026}")
        XCTAssertEqual(p(.progress, 180)?.text, "Transferring: ringing\u{2026}")
        XCTAssertEqual(p(.progress, 182)?.text, "Transferring (182)\u{2026}")
        XCTAssertEqual(p(.succeeded, 200)?.text, "Transferred")
        for phase in [TransferProgress.Phase.requested, .accepted, .progress] { XCTAssertEqual(p(phase)?.kind, .inProgress) }
        XCTAssertEqual(p(.succeeded)?.kind, .succeeded)
        XCTAssertFalse(p(.succeeded)!.isDismissible)
    }

    func testFailureMessageHasStatusAndReasonAndIsDismissible() {
        let f = p(.failed, 400, "Bad Request")
        XCTAssertEqual(f?.text, "Transfer failed (400 Bad Request)")
        XCTAssertEqual(f?.kind, .failed); XCTAssertTrue(f!.isDismissible)
        XCTAssertEqual(p(.failed, 486)?.text, "Transfer failed (486)")
        XCTAssertEqual(p(.failed, 0, "no final status in time")?.text, "Transfer failed (no final status in time)")
        XCTAssertEqual(p(.failed)?.text, "Transfer failed")
        XCTAssertNil(p(.failed, 486, "Busy", dismissed: true), "a dismissed failure is gone")
    }

    func testFailureReasonFromTheNetworkIsSanitised() {
        let hostile = "Busy\u{202E}\u{0007}\nHere" + String(repeating: "x", count: 500)
        let text = p(.failed, 486, hostile)!.text
        XCTAssertFalse(text.unicodeScalars.contains { $0 == "\u{202E}" || $0 == "\u{0007}" || $0 == "\n" })
        XCTAssertLessThan(text.count, 120)
        XCTAssertTrue(text.hasPrefix("Transfer failed (486 Busy"))
    }

    func testSecondTransferDisabledWhileOneIsInFlight() {
        XCTAssertTrue(TransferPresentation.canStart(nil))
        for phase in [TransferProgress.Phase.requested, .accepted, .progress] {
            XCTAssertFalse(TransferPresentation.canStart(TransferProgress(phase: phase)), "\(phase)")
        }
        XCTAssertTrue(TransferPresentation.canStart(TransferProgress(phase: .failed)), "retry after a failure")
        XCTAssertTrue(TransferPresentation.canStart(TransferProgress(phase: .succeeded)))
    }

    func testCardAndRowCarryTheTransferState() {
        func call(_ t: TransferProgress?) -> CallInfo {
            var s = AppState()
            s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: AccountID(rawValue: 1), state: .active, direction: .outgoing,
                                     remoteURI: "sip:600@x", sipStatus: 0, reason: ""), now: Date())
            s = reduce(s, .callMedia(callID: CallID(rawValue: 1), state: .active, srtpActive: true, codec: "opus"), now: Date())
            s.calls[CallID(rawValue: 1)]?.transfer = t
            return s.calls[CallID(rawValue: 1)]!
        }
        XCTAssertTrue(CallCardPresentation.make(call(nil), accountTitle: nil).transferEnabled)
        let busy = CallCardPresentation.make(call(TransferProgress(phase: .progress, sipStatus: 180)), accountTitle: nil)
        XCTAssertTrue(busy.actions.contains(.transfer)); XCTAssertFalse(busy.transferEnabled)
        XCTAssertEqual(busy.transfer?.text, "Transferring: ringing\u{2026}")
        let failed = CallCardPresentation.make(call(TransferProgress(phase: .failed, sipStatus: 603, reason: "Decline")), accountTitle: nil)
        XCTAssertTrue(failed.transferEnabled, "the user can retry")
        XCTAssertEqual(failed.transfer?.text, "Transfer failed (603 Decline)")
        var s = AppState()
        s.calls[CallID(rawValue: 1)] = call(TransferProgress(phase: .requested))
        s.audioFocus = CallID(rawValue: 1)
        let row = CallListPresentation.rows(s)[0]
        XCTAssertFalse(row.transferEnabled); XCTAssertEqual(row.transfer?.kind, .inProgress)
    }
}

@MainActor
final class TransferStoreTests: XCTestCase {
    let acc = AccountID(rawValue: 1), cid = CallID(rawValue: 10)

    func setup() async -> (AppStore, FakeEngine) {
        let fake = FakeEngine()
        let store = AppStore(factory: { fake })
        await store.start()
        fake.send(.callState(callID: cid, accountID: acc, state: .active, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 200, reason: ""))
        let end = Date().addingTimeInterval(5)
        while store.calls[cid] == nil && Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        return (store, fake)
    }
    func waitFor(_ c: @escaping @MainActor () -> Bool) async {
        let end = Date().addingTimeInterval(5)
        while !c() && Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
    }

    func testSheetValidationAndSubmitMapsToEngineCall() async {
        let (store, fake) = await setup()
        let m = TransferSheetModel(store: store, callID: cid, remoteName: "600")
        XCTAssertEqual(m.disabledReason, "Enter a number or address.")
        m.destination = "  602 "
        XCTAssertNil(m.disabledReason)
        let ok = await m.submit()
        XCTAssertTrue(ok)
        XCTAssertEqual(fake.calls.last, "transfer:10:602", "trimmed, nothing else changed: the core validates")
        XCTAssertNil(m.error)
        await store.shutdown()
    }

    func testCoreErrorIsShownInlineAndSheetStaysOpen() async {
        let (store, fake) = await setup()
        let m = TransferSheetModel(store: store, callID: cid, remoteName: "600")
        m.destination = "bad dest"
        fake.failWith = DringgError(rawStatus: 1, code: .invalidArgument, message: "invalid transfer destination")
        let ok = await m.submit()
        XCTAssertFalse(ok)
        XCTAssertTrue(m.error?.detail.contains("invalid transfer destination") == true)
        XCTAssertNil(store.lastError, "inline, not the global banner")
        XCTAssertEqual(m.destination, "bad dest", "input kept so the user can fix it")
        m.destinationChanged(old: "bad dest", new: "bad destx")
        XCTAssertNil(m.error, "editing clears the error")
        await store.shutdown()
    }

    func testPasteIsSanitisedLikeTheDialField() async {
        let (store, _) = await setup()
        let m = TransferSheetModel(store: store, callID: cid, remoteName: "600")
        m.destination = "(555) 123-4567\n"
        m.destinationChanged(old: "", new: m.destination)
        XCTAssertEqual(m.destination, "5551234567")
        await store.shutdown()
    }

    func testDisabledWhileTransferRunsOrCallEnded() async {
        let (store, fake) = await setup(); let cid = self.cid
        let m = TransferSheetModel(store: store, callID: cid, remoteName: "600")
        m.destination = "602"
        fake.send(.callTransfer(accountID: acc, callID: cid, state: .requested, sipStatus: 0, reason: ""))
        await waitFor { store.calls[cid]?.transfer != nil }
        XCTAssertEqual(m.disabledReason, "A transfer of this call is already in progress.")
        let again = await m.submit()
        XCTAssertFalse(again)
        XCTAssertFalse(fake.calls.contains { $0.hasPrefix("transfer:") }, "no second transfer reaches the core")
        fake.send(.callTransfer(accountID: acc, callID: cid, state: .failed, sipStatus: 400, reason: "Bad Request"))
        await waitFor { store.calls[cid]?.transfer?.phase == .failed }
        XCTAssertNil(m.disabledReason, "retry is possible after a failure")
        fake.send(.callState(callID: cid, accountID: acc, state: .ended, direction: .outgoing, remoteURI: "sip:600@x", sipStatus: 200, reason: ""))
        await waitFor { store.calls[cid]?.isEnded == true }
        XCTAssertEqual(m.disabledReason, "The call is no longer active.")
        await store.shutdown()
    }

    func testFailureMessageCanBeDismissedAndCallStaysActive() async {
        let (store, fake) = await setup(); let cid = self.cid
        fake.send(.callTransfer(accountID: acc, callID: cid, state: .failed, sipStatus: 400, reason: "Bad Request"))
        await waitFor { store.calls[cid]?.transfer?.phase == .failed }
        XCTAssertEqual(CallCardPresentation.make(store.calls[cid]!, accountTitle: nil).transfer?.text, "Transfer failed (400 Bad Request)")
        XCTAssertEqual(store.calls[cid]?.state, .active)
        store.dismissTransferFailure(cid)
        XCTAssertNil(CallCardPresentation.make(store.calls[cid]!, accountTitle: nil).transfer)
        XCTAssertEqual(store.calls[cid]?.state, .active)
        await store.shutdown()
    }
}
