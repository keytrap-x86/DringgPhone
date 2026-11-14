import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class CallKitCoordinatorTests: XCTestCase {

    // MARK: outgoing

    func testOutgoingCallSequence() async {
        let h = Harness()
        let r = await h.coordinator.startCall(account: account, to: " 600 ")
        guard case .success(let id) = r else { return XCTFail("\(r)") }
        await h.coordinator.settle()
        // CXStartCallAction requested with the trimmed destination, performed, audio configured BEFORE the engine call.
        guard case .start(_, let handle) = h.controller.requests.first else { return XCTFail("no start request") }
        XCTAssertEqual(handle, CallHandle(kind: .phoneNumber, value: "600"))
        XCTAssertEqual(h.audio.log, ["prepare"])
        XCTAssertEqual(h.intents.log, ["place 600"])
        XCTAssertEqual(h.controller.responses.map(\.1), [true])
        XCTAssertNotNil(h.coordinator.uuid(for: id))
        XCTAssertEqual(h.provider.reports, ["startedConnecting"])
        h.intents.state(id, .ringing)
        await h.sync()
        XCTAssertEqual(h.provider.reports, ["startedConnecting"], "reported once")
        h.intents.connect(id)
        await h.sync()
        XCTAssertEqual(h.provider.reports, ["startedConnecting", "connected", "updated"])
        XCTAssertFalse(h.audio.log.contains("activate"), "never activates the session itself")
    }

    func testEventsMayArriveAfterMakeCallReturns() async {
        let h = Harness()
        h.intents.emitDialingOnPlace = false
        guard case .success(let id) = await h.coordinator.startCall(account: account, to: "600") else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(h.provider.reports, [], "a call the store has not seen yet is neither connecting nor ended")
        XCTAssertNotNil(h.coordinator.uuid(for: id))
        h.intents.state(id, .dialing)
        await h.sync()
        XCTAssertEqual(h.provider.reports, ["startedConnecting"])
    }

    func testPlaceCallFailureFailsTheActionAndReturnsTheCoreError() async {
        let h = Harness()
        h.intents.placeFailure = PresentableError(title: "Place call failed", detail: "bad destination")
        let r = await h.coordinator.startCall(account: account, to: "x y")
        await h.coordinator.settle()
        XCTAssertEqual(try? r.get(), nil)
        if case .failure(let e) = r { XCTAssertEqual(e.detail, "bad destination") }
        XCTAssertEqual(h.controller.responses.map(\.1), [false])
        XCTAssertEqual(h.coordinator.knownCallCount, 0)
    }

    func testRefusedStartTransactionNeverCallsTheEngine() async {
        let h = Harness()
        h.controller.refuse = "maximum calls"
        let r = await h.coordinator.startCall(account: account, to: "600")
        if case .failure(let e) = r { XCTAssertEqual(e.detail, "maximum calls") } else { XCTFail() }
        XCTAssertEqual(h.intents.log, [])
        XCTAssertEqual(h.coordinator.knownCallCount, 0)
    }

    func testStartActionNotRequestedByTheAppFails() async {
        let h = Harness()
        h.controller.perform(.start(uuid: UUID(), handle: .make("600")))
        await h.coordinator.settle()
        XCTAssertEqual(h.controller.responses.map(\.1), [false])
        XCTAssertEqual(h.intents.log, [])
    }

    // MARK: ending

    func testRemoteEndIsReportedWithReason() async {
        let h = Harness()
        let id = await h.connectedOutgoing()
        h.intents.state(id, .ended)
        await h.sync()
        XCTAssertEqual(h.provider.reports.last, "ended remoteEnded")
        XCTAssertNil(h.coordinator.uuid(for: id))
        await h.sync()
        XCTAssertEqual(h.provider.reports.filter { $0.hasPrefix("ended") }.count, 1, "reported once")
    }

    func testUserEndThroughCallKitIsNotReportedAgain() async {
        let h = Harness()
        let id = await h.connectedOutgoing()
        let err = await h.coordinator.end(id); XCTAssertNil(err)
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log.last, "hangUp \(id.rawValue)")
        await h.sync()
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("ended") })
        XCTAssertNil(h.coordinator.uuid(for: id))
    }

    func testCoreEndedBeforeEndActionIsPerformed() async {
        let h = Harness()
        let id = await h.connectedOutgoing()
        h.controller.autoPerform = false
        _ = await h.coordinator.end(id)          // requested, CallKit has not performed it yet
        h.intents.state(id, .ended)              // the remote hung up meanwhile
        await h.sync()
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("ended") }, "CallKit is already ending it")
        h.controller.performPending()
        await h.coordinator.settle()
        XCTAssertEqual(h.controller.responses.last?.1, true, "the end action is fulfilled")
        XCTAssertFalse(h.intents.log.contains("hangUp \(id.rawValue)"), "no hang-up for a call that already ended")
    }

    func testEndRefusedByCallKitStillEndsTheCoreCall() async {
        let h = Harness()
        let id = await h.connectedOutgoing()
        h.controller.refuse = "unknown call"
        _ = await h.coordinator.end(id)
        await h.coordinator.settle()
        XCTAssertTrue(h.intents.log.contains("hangUp \(id.rawValue)"))
        XCTAssertEqual(h.provider.reports.last, "ended remoteEnded", "CallKit hears about it through endedAt")
    }

    func testTimedOutStartHangsUpOnceTheCallExists() async {
        let h = Harness()
        h.controller.autoPerform = false
        let start = Task { await h.coordinator.startCall(account: account, to: "600") }
        while h.controller.pending.isEmpty { await Task.yield() }
        guard case .start(let uuid, _)? = h.controller.pending.first else { return XCTFail() }
        // CallKit gives up on the start action; the call the engine then creates is ended at once.
        h.coordinator.timedOut(.start(uuid: uuid, handle: .make("600")))
        h.controller.performPending()
        guard case .success(let id) = await start.value else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["place 600", "hangUp \(id.rawValue)"])
    }

    // MARK: incoming

    func testIncomingIsReportedOnceAndAnsweredThroughCallKit() async {
        let h = Harness()
        let id = CallID(rawValue: 40)
        h.intents.state(id, .incoming, .incoming)
        await h.sync()
        await h.sync()
        XCTAssertEqual(h.provider.reports, ["incoming 4000@example.com"])
        let err = await h.coordinator.answer(id); XCTAssertNil(err)
        await h.coordinator.settle()
        XCTAssertEqual(h.audio.log, ["prepare"])
        XCTAssertEqual(h.intents.log, ["answer 40"])
        XCTAssertEqual(h.controller.responses.map(\.1), [true])
    }

    func testDeclineIsAnEndAction() async {
        let h = Harness()
        let id = CallID(rawValue: 41)
        h.intents.state(id, .incoming, .incoming)
        await h.sync()
        _ = await h.coordinator.end(id)
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["hangUp 41"])
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("ended") })
    }

    func testIncomingRefusedByCallKitIsRejectedWithTheMappedStatus() async {
        for (error, status) in [(IncomingCallReportError.filteredByDoNotDisturb, Int32(480)), (.filteredByBlockList, 603),
                                (.maximumCallGroupsReached, 486), (.unknown, 480)] {
            let h = Harness()
            h.provider.incomingError = error
            let id = CallID(rawValue: 42)
            h.intents.state(id, .incoming, .incoming)
            await h.sync()
            XCTAssertEqual(h.intents.log, ["reject 42 \(status)"], "\(error)")
            XCTAssertNil(h.coordinator.uuid(for: id))
            await h.sync()
            XCTAssertEqual(h.provider.reports.count, 1, "never reported again")
        }
    }

    func testCallerHangsUpWhileCallKitIsStillShowingTheIncomingCall() async {
        let h = Harness()
        h.provider.holdIncoming = true
        let id = CallID(rawValue: 43)
        h.intents.state(id, .incoming, .incoming)
        h.coordinator.stateDidChange(h.intents.callState)
        await Task.yield()
        h.intents.state(id, .ended, .incoming, status: 487)
        h.coordinator.stateDidChange(h.intents.callState)
        XCTAssertFalse(h.provider.reports.contains { $0.hasPrefix("ended") }, "not before CallKit knows the call")
        h.provider.releaseIncoming()
        await h.coordinator.settle()
        XCTAssertEqual(h.provider.reports.last, "ended unanswered")
    }

    func testAnswerFailsWhenTheCallIsNoLongerRinging() async {
        let h = Harness()
        let id = CallID(rawValue: 44)
        h.intents.state(id, .incoming, .incoming)
        await h.sync()
        let uuid = h.coordinator.uuid(for: id)!
        h.intents.state(id, .ended, .incoming, status: 487)
        h.controller.perform(.answer(uuid: uuid))
        await h.coordinator.settle()
        XCTAssertEqual(h.controller.responses.map(\.1), [false])
        XCTAssertEqual(h.intents.log, [])
    }

    // MARK: hold

    func testAnswerWhileAnotherCallIsActiveFollowsTheCoresAutomaticHold() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        let b = CallID(rawValue: 50)
        h.intents.state(b, .incoming, .incoming)
        await h.sync()
        _ = await h.coordinator.answer(b)
        await h.coordinator.settle()
        // The core puts A on hold by itself and connects B.
        h.intents.media(a, .localHold)
        h.intents.connect(b, .incoming)
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true], "CallKit is told A is held")
        XCTAssertFalse(h.intents.log.contains { $0.hasPrefix("held") }, "the engine is never asked to hold again")
        XCTAssertEqual(h.coordinator.callKitHeld(a), true)
        XCTAssertEqual(h.coordinator.callKitHeld(b), false)
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true], "no repeated sync")
    }

    func testEndingTheFocusedCallResumesNothing() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        let b = await h.connectedOutgoing()
        h.intents.media(a, .localHold)
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true])
        h.intents.state(b, .ended)
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true], "A stays held")
        XCTAssertFalse(h.intents.log.contains("held \(a.rawValue) false"))
    }

    func testUserHoldAndResumeDoNotFightTheCoreWhileTheReInviteRuns() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        _ = await h.coordinator.setHeld(a, true)
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log.filter { $0.hasPrefix("held") }, ["held 1 true"])
        h.intents.media(a, .localHold)
        await h.sync()
        _ = await h.coordinator.setHeld(a, false)
        await h.coordinator.settle()
        // media still LOCAL_HOLD: the re-INVITE has not completed; the coordinator must not ask CallKit to hold again
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true, false])
        h.intents.media(a, .active)
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true, false])
        XCTAssertEqual(h.intents.log.filter { $0.hasPrefix("held") }, ["held 1 true", "held 1 false"])
        XCTAssertEqual(h.coordinator.callKitHeld(a), false)
    }

    func testSyncRequestPerformedAfterTheCoreMovedOnDoesNotReachTheEngine() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        h.controller.autoPerform = false
        h.intents.media(a, .localHold)           // automatic hold
        await h.sync()                           // sync request for held=true, not yet performed
        h.intents.media(a, .active)              // the user resumed it elsewhere meanwhile
        h.controller.performPending()
        await h.coordinator.settle()
        XCTAssertFalse(h.intents.log.contains { $0.hasPrefix("held") }, "a sync action never re-holds the call")
        h.controller.autoPerform = true
        await h.sync()
        XCTAssertEqual(h.controller.heldRequests, [true, false], "CallKit follows the core again")
    }

    func testRefusedHoldResyncsAfterTheConfirmationTimeout() async throws {
        let h = Harness(mediaTimeout: 0.05)
        let a = await h.connectedOutgoing()
        _ = await h.coordinator.setHeld(a, true)  // engine accepts, but the peer refuses the re-INVITE: media stays ACTIVE
        await h.coordinator.settle()
        try await Task.sleep(for: .milliseconds(150))
        await h.coordinator.settle()
        XCTAssertEqual(h.controller.heldRequests, [true, false])
        XCTAssertEqual(h.coordinator.callKitHeld(a), false)
    }

    // MARK: mute, DTMF

    func testMuteAndDTMF() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        _ = await h.coordinator.setMuted(a, false)   // already unmuted: no engine call
        _ = await h.coordinator.setMuted(a, true)
        _ = await h.coordinator.playDTMF("5", for: a)
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log.suffix(2), ["muted 1 true", "dtmf 1 5"])
        XCTAssertEqual(h.controller.responses.map(\.1).suffix(3), [true, true, true])
    }

    // MARK: audio session, reset, timeouts

    func testAudioActivationIsForwardedWhateverTheCallState() async {
        let h = Harness()
        h.coordinator.didActivateAudioSession()     // before any call connected (CallKit activates after the start action)
        let a = await h.connectedOutgoing()
        h.coordinator.didDeactivateAudioSession()
        h.coordinator.didActivateAudioSession()     // after the call connected
        XCTAssertEqual(h.audio.log, ["activate", "prepare", "deactivate", "activate"])
        XCTAssertNotNil(h.coordinator.uuid(for: a))
    }

    func testProviderResetEndsEverything() async {
        let h = Harness()
        let a = await h.connectedOutgoing()
        let b = CallID(rawValue: 60)
        h.intents.state(b, .incoming, .incoming)
        await h.sync()
        h.coordinator.providerDidReset()
        await h.coordinator.settle()
        XCTAssertEqual(Set(h.intents.log.filter { $0.hasPrefix("hangUp") }), ["hangUp \(a.rawValue)", "hangUp 60"])
        XCTAssertEqual(h.audio.log.last, "reset")
        XCTAssertEqual(h.coordinator.knownCallCount, 0)
        let reported = h.provider.reports.count
        await h.sync()
        XCTAssertEqual(h.provider.reports.count, reported, "nothing is reported for calls CallKit dropped")
    }

    func testTimedOutAnswerEndsTheCoreCall() async {
        let h = Harness()
        let id = CallID(rawValue: 61)
        h.intents.state(id, .incoming, .incoming)
        await h.sync()
        h.coordinator.timedOut(.answer(uuid: h.coordinator.uuid(for: id)!))
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["hangUp 61"])
    }

    func testCallsUnknownToCallKitFallBackToTheEngine() async {
        let h = Harness()
        let id = CallID(rawValue: 70)
        h.intents.connect(id)
        let err = await h.coordinator.setHeld(id, true); XCTAssertNil(err)
        XCTAssertEqual(h.intents.log, ["held 70 true"])
        XCTAssertEqual(h.controller.requests.count, 0)
    }
}
