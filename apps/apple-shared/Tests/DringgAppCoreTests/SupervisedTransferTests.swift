import DringgKit
import XCTest
@testable import DringgAppCore

@MainActor
final class SupervisedTransferTests: XCTestCase {
    let source = CallID(rawValue: 10)
    let consultation = CallID(rawValue: 11)
    let account = AccountID(rawValue: 1)

    func setup() async -> (AppStore, FakeEngine) {
        let engine = FakeEngine()
        engine.nextCall = consultation
        let store = AppStore(factory: { engine })
        await store.start()
        connect(store, source)
        return (store, engine)
    }

    func connect(_ store: AppStore, _ call: CallID, account: AccountID? = nil) {
        store.apply(.callState(callID: call, accountID: account ?? self.account, state: .active, direction: .outgoing,
                               remoteURI: "sip:600@example.invalid", sipStatus: 200, reason: ""))
        store.apply(.callMedia(callID: call, state: .active, srtpActive: true, codec: "opus"))
    }

    func assertSuccess(_ result: Result<Void, PresentableError>, file: StaticString = #filePath, line: UInt = #line) {
        if case .failure(let error) = result { XCTFail(error.detail, file: file, line: line) }
    }

    func assertFailure(_ result: Result<Void, PresentableError>, file: StaticString = #filePath, line: UInt = #line) {
        if case .success = result { XCTFail("Expected failure", file: file, line: line) }
    }

    func waitUntil(_ condition: @escaping @MainActor () -> Bool) async {
        let deadline = Date().addingTimeInterval(3)
        while !condition(), Date() < deadline { try? await Task.sleep(for: .milliseconds(10)) }
        XCTAssertTrue(condition())
    }

    func testConsultationUsesSourceAccountAndCanReturnBeforeFirstEvent() async {
        let (store, engine) = await setup()
        assertSuccess(await store.beginSupervisedTransfer(source, to: "  sip:602@example.invalid  "))
        XCTAssertEqual(Array(engine.calls.suffix(2)), ["hold:10:true", "makeCall:1:sip:602@example.invalid"])
        XCTAssertTrue(store.calls[source]?.isLocallyHeld == true)
        XCTAssertEqual(store.supervisedTransfer?.consultationID, consultation)
        XCTAssertEqual(store.supervisedTransfer?.phase, .dialing)
        assertFailure(await store.completeSupervisedTransfer(source))
        assertFailure(await store.beginSupervisedTransfer(source, to: "603"))
        assertSuccess(await store.cancelSupervisedTransfer(source))
        XCTAssertEqual(Array(engine.calls.suffix(2)), ["hangUp:11", "hold:10:false"])
        XCTAssertNil(store.supervisedTransfer)
        XCTAssertEqual(store.dtmfTarget, source)
        XCTAssertEqual(engine.mainThreadCalls, 0)
        await store.shutdown()
    }

    func testCompletionWaitsForAnswerReservesTransferAndCleansConsultationAfterSuccess() async {
        let (store, engine) = await setup()
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        connect(store, consultation)
        XCTAssertEqual(store.supervisedTransfer?.phase, .ready)
        assertSuccess(await store.completeSupervisedTransfer(source))
        XCTAssertEqual(engine.calls.last, "attended:10:11")
        XCTAssertEqual(store.calls[source]?.transfer?.phase, .requested)
        assertFailure(await store.completeSupervisedTransfer(source))
        assertFailure(await store.cancelSupervisedTransfer(source))
        store.apply(.callTransfer(accountID: account, callID: source, state: .succeeded, sipStatus: 200, reason: "OK"))
        await waitUntil { store.supervisedTransfer == nil }
        XCTAssertEqual(engine.calls.last, "hangUp:11")
        XCTAssertEqual(engine.mainThreadCalls, 0)
        await store.shutdown()
    }

    func testFailedReferRetainsCallsUntilReturnAndUnknownDoesNotEndConsultation() async {
        let (store, engine) = await setup()
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        connect(store, consultation)
        assertSuccess(await store.completeSupervisedTransfer(source))
        store.apply(.callTransfer(accountID: account, callID: source, state: .failed, sipStatus: 486, reason: "Busy"))
        XCTAssertEqual(store.supervisedTransfer?.phase, .failed)
        XCTAssertFalse(engine.calls.contains("hangUp:11"))
        assertSuccess(await store.cancelSupervisedTransfer(source))
        XCTAssertEqual(engine.calls.last, "hold:10:false")
        engine.nextCall = CallID(rawValue: 12)
        assertSuccess(await store.beginSupervisedTransfer(source, to: "603"))
        connect(store, CallID(rawValue: 12))
        assertSuccess(await store.completeSupervisedTransfer(source))
        store.apply(.callState(callID: source, accountID: account, state: .ended, direction: .outgoing,
                               remoteURI: "sip:600@example.invalid", sipStatus: 200, reason: ""))
        XCTAssertNil(store.supervisedTransfer)
        XCTAssertEqual(store.calls[source]?.transfer?.phase, .outcomeUnknown)
        XCTAssertFalse(engine.calls.contains("hangUp:12"))
        await store.shutdown()
    }

    func testFailedDialRestoresCallerAndRejectedCompletionKeepsReturnAvailable() async {
        let (store, engine) = await setup()
        engine.failMakeCall = DringgError(rawStatus: 2, code: .invalidState, message: "Call unavailable")
        assertFailure(await store.beginSupervisedTransfer(source, to: "602"))
        XCTAssertEqual(engine.calls.last, "hold:10:false")
        XCTAssertNil(store.supervisedTransfer)
        XCTAssertTrue(store.calls[source]?.isLocallyHeld == false)
        engine.failMakeCall = nil
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        connect(store, consultation)
        engine.failAttendedTransfer = DringgError(rawStatus: 2, code: .invalidState, message: "Transfer unavailable")
        assertFailure(await store.completeSupervisedTransfer(source))
        XCTAssertEqual(store.supervisedTransfer?.phase, .failed)
        XCTAssertNil(store.calls[source]?.transfer)
        assertSuccess(await store.cancelSupervisedTransfer(source))
        XCTAssertNil(store.supervisedTransfer)
        await store.shutdown()
    }

    func testDismissedFailedConsultationStillReturnsToCaller() async {
        let (store, engine) = await setup()
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        store.apply(.callState(callID: consultation, accountID: account, state: .ended, direction: .outgoing,
                               remoteURI: "sip:602@example.invalid", sipStatus: 486, reason: "Busy"))
        store.dismissCall(consultation)
        XCTAssertEqual(store.supervisedTransfer?.phase, .failed)
        assertSuccess(await store.cancelSupervisedTransfer(source))
        XCTAssertFalse(engine.calls.contains("hangUp:11"))
        XCTAssertEqual(engine.calls.last, "hold:10:false")
        await store.shutdown()
    }

    func testSourceEndsDuringDialAndNewConsultationIsCleanedWithoutLateResurrection() async {
        let (store, engine) = await setup()
        let gate = DispatchSemaphore(value: 0)
        engine.makeCallGate = gate
        let request = Task { await store.beginSupervisedTransfer(source, to: "602") }
        await waitUntil { engine.calls.contains("makeCall:1:602") }
        assertFailure(await store.beginSupervisedTransfer(source, to: "603"))
        store.apply(.callState(callID: source, accountID: account, state: .ended, direction: .outgoing,
                               remoteURI: "sip:600@example.invalid", sipStatus: 200, reason: ""))
        gate.signal()
        assertFailure(await request.value)
        XCTAssertNil(store.supervisedTransfer)
        XCTAssertEqual(engine.calls.last, "hangUp:11")
        await store.shutdown()
    }

    func testSourceCannotBeResumedOrBlindTransferredDuringConsultation() async {
        let (store, engine) = await setup()
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        let before = engine.calls
        await store.switchTo(source)
        await store.toggleHold(source)
        assertFailure(await store.transfer(source, to: "603"))
        XCTAssertEqual(engine.calls, before)
        await store.shutdown()
    }

    func testSupervisedSheetMapsContactAddressOrTypedNumberWithoutBlindFallback() async {
        for destination in ["sip:contact@example.invalid", "602"] {
            let (store, engine) = await setup()
            let sheet = TransferSheetModel(store: store, callID: source, remoteName: "600")
            sheet.mode = .supervised
            sheet.destination = destination
            let submitted = await sheet.submit()
            XCTAssertTrue(submitted)
            XCTAssertEqual(engine.calls.last, "makeCall:1:\(destination)")
            XCTAssertFalse(engine.calls.contains { $0.hasPrefix("transfer:") })
            await store.shutdown()
        }
    }

    func testCrossAccountAndInvalidDestinationCannotCompleteOrDisturbCall() async {
        let (store, engine) = await setup()
        assertFailure(await store.beginSupervisedTransfer(source, to: "\n"))
        XCTAssertTrue(engine.calls.isEmpty)
        assertSuccess(await store.beginSupervisedTransfer(source, to: "602"))
        connect(store, consultation, account: AccountID(rawValue: 2))
        assertFailure(await store.completeSupervisedTransfer(source))
        XCTAssertFalse(engine.calls.contains { $0.hasPrefix("attended:") })
        await store.shutdown()
    }

    func testStaleKeypadNeverSendsToDifferentFocusedCall() async {
        let (store, engine) = await setup()
        connect(store, consultation)
        XCTAssertEqual(store.dtmfTarget, consultation)
        await store.sendDTMF("1", for: source)
        XCTAssertFalse(engine.calls.contains { $0.hasPrefix("dtmf:") })
        await store.sendDTMF("1*#", for: consultation)
        XCTAssertEqual(engine.calls.last, "dtmf:11:1*#")
        await store.sendDTMF(String(repeating: "1", count: 33), for: consultation)
        await store.sendDTMF("abc", for: consultation)
        XCTAssertEqual(engine.calls.filter { $0.hasPrefix("dtmf:") }.count, 1)
        await store.shutdown()
    }
}
