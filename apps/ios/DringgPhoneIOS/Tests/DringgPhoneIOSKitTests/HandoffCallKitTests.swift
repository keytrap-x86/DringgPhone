import DringgAppCore
import DringgKit
import XCTest
@testable import DringgPhoneIOSKit

/// "Move to device" and the directed pickup toward CallKit: the retrieve, takeover and pickup calls are outgoing CallKit
/// calls whose handle (the CXStartCallAction, so also the system Recents entry) and caller name are the ORIGINAL party,
/// never the park slot or the pickup dial string; and the audio session survives the park, then the retrieve.
@MainActor
final class HandoffCallKitTests: XCTestCase {
    private func startedHandle(_ h: Harness) -> CallHandle? {
        if case .start(_, let handle)? = h.controller.requests.first { return handle }
        return nil
    }

    func testRetrieveCallShowsTheOriginalPartyNeverTheSlot() async {
        let h = Harness()
        let party = "\"Alice Martin\" <sip:0612345678@pbx.example.com>"
        guard case .success(let id) = await h.coordinator.startCall(account: account, to: "705", party: party) else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["place 705"], "the engine dials the slot")
        XCTAssertEqual(startedHandle(h), CallHandle(kind: .generic, value: "0612345678@pbx.example.com"), "CallKit's handle is the party")
        XCTAssertEqual(h.provider.updates.first?.callerName, "Alice Martin", "the name shows while dialling")
        h.intents.connect(id)
        await h.sync()
        XCTAssertEqual(h.provider.updates.count, 2)
        for u in h.provider.updates {
            XCTAssertFalse(u.handle.value.contains("705"), "never the slot: \(u.handle.value)")
            XCTAssertEqual(u.callerName, "Alice Martin")
        }
    }

    func testTakeoverCallShowsTheGatewaysCaller() async {
        let h = Harness()
        let party = PartyMemo.nameAddr(name: "Alice Martin", number: "0612345678")!
        guard case .success(let id) = await h.coordinator.startCall(account: account, to: "705", party: party) else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(startedHandle(h), CallHandle(kind: .phoneNumber, value: "0612345678"))
        h.intents.connect(id)
        await h.sync()
        XCTAssertEqual(h.provider.updates.last?.handle, CallHandle(kind: .phoneNumber, value: "0612345678"))
        XCTAssertEqual(h.provider.updates.last?.callerName, "Alice Martin")
    }

    func testPickupCallShowsPickedUpFromTheContact() async {
        let h = Harness()
        let party = PickupPresentation.party(name: "Alice Martin", extension: "1001")
        guard case .success(let id) = await h.coordinator.startCall(account: account, to: "**1001", party: party) else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["place **1001"])
        XCTAssertEqual(startedHandle(h), CallHandle(kind: .phoneNumber, value: "1001"), "the extension, never the code")
        h.intents.connect(id)
        await h.sync()
        XCTAssertEqual(h.provider.updates.last?.callerName, "Picked up from Alice Martin")
        XCTAssertFalse(h.provider.updates.contains { $0.handle.value.contains("**") })
    }

    /// A takeover or retrieve whose caller is unknown (empty name and number) shows "Unknown caller" with a generic,
    /// non-dialable handle: never the slot.
    func testAnUnknownCallerNeverShowsTheSlot() async {
        let h = Harness()
        guard case .success(let id) = await h.coordinator.startCall(account: account, to: "705", party: PartyMemo.unknownParty) else { return XCTFail() }
        await h.coordinator.settle()
        XCTAssertEqual(h.intents.log, ["place 705"])
        let handle = startedHandle(h)
        XCTAssertEqual(handle?.kind, .generic)
        XCTAssertFalse(handle?.value.contains("705") ?? true, "never the slot: \(String(describing: handle))")
        h.intents.connect(id)
        await h.sync()
        for u in h.provider.updates {
            XCTAssertEqual(u.callerName, "Unknown caller")
            XCTAssertEqual(u.handle.kind, .generic)
            XCTAssertFalse(u.handle.value.contains("705"))
        }
    }

    /// The unknown caller's handle value is user-visible in the system call details and Recents: it is localized.
    func testTheUnknownCallersHandleIsLocalized() {
        AppLanguage.with("fr") {
            let u = CallDisplayUpdate.make(remoteURI: PartyMemo.unknownParty)
            XCTAssertEqual(u.handle, CallHandle(kind: .generic, value: "Inconnu"))
            XCTAssertEqual(u.callerName, "Appelant inconnu")
        }
    }

    func testAnOrdinaryCallIsUnchanged() async {
        let h = Harness()
        _ = await h.connectedOutgoing()
        XCTAssertEqual(startedHandle(h), CallHandle(kind: .phoneNumber, value: "600"))
        XCTAssertEqual(h.provider.reports, ["startedConnecting", "connected", "updated"], "no extra update without a party")
    }

    /// The app's party override (the shared PartyMemo) also reaches CallKit for a call placed without one.
    func testThePartyOverrideReachesCallKitAtConnect() async {
        let h = Harness()
        h.coordinator.partyOverride = { _ in "\"Bob\" <tel:42>" }
        let id = await h.connectedOutgoing()
        XCTAssertNotNil(h.coordinator.uuid(for: id))
        XCTAssertEqual(h.provider.updates.last?.callerName, "Bob")
        XCTAssertEqual(h.provider.updates.last?.handle, CallHandle(kind: .phoneNumber, value: "42"))
    }

    /// The parked call ends in CallKit once the park transfer succeeded (the core ends it); CallKit then deactivates the
    /// session, and the retrieve call a few seconds later is a new CallKit call that gets it back: the engine is told
    /// false then true, in order, and the app never deactivates the session itself.
    func testParkThenRetrieveKeepsTheAudioSessionContract() async {
        let h = Harness()
        let parked = await h.connectedOutgoing()
        h.coordinator.didActivateAudioSession()
        h.intents.apply(.callTransfer(accountID: account, callID: parked, state: .succeeded, sipStatus: 200, reason: ""))
        h.intents.state(parked, .ended, status: 200)
        await h.sync()
        XCTAssertEqual(h.provider.ended.last?.1, .remoteEnded, "the parked call ends in CallKit as handed over")
        h.coordinator.didDeactivateAudioSession()
        guard case .success(let retrieve) = await h.coordinator.startCall(account: account, to: "705", party: "\"A\" <tel:1>") else { return XCTFail() }
        await h.coordinator.settle()
        h.coordinator.didActivateAudioSession()
        h.intents.connect(retrieve)
        await h.sync()
        XCTAssertEqual(h.audio.log, ["prepare", "activate", "deactivate", "prepare", "activate"])

        // The real coordinator in front of the engine switch: strictly ordered, never deactivating the session itself.
        let session = FakeSession()
        let engine = RecordingSwitch()
        let audio = AudioSessionCoordinator(session: session, engine: engine, hasLiveCalls: { true })
        audio.prepareForCall(); audio.callKitDidActivate()
        audio.callKitDidDeactivate()            // the parked call ended
        audio.prepareForCall(); audio.callKitDidActivate()   // the retrieve call, even right behind it
        await audio.settle()
        let calls = await engine.calls
        XCTAssertEqual(calls, [true, false, true])
        XCTAssertEqual(session.log, ["configure", "configure"], "category set, activation left to CallKit")
        XCTAssertTrue(audio.callKitActive && audio.engineActive)
    }
}
