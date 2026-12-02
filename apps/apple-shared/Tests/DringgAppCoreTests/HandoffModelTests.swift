import DringgKit
import XCTest
@testable import DringgAppCore

// Port of the Android HandoffModelTest (itself the desktop intents/handoff_test.go): a saved account linked to a hosted
// account, park settings "8{slot}" over 701-720, this device and one online peer. The model is pure: this rig plays the
// engine (the park transfer, placing and hanging up calls) and records the gateway requests, answered by hand.

let hoHosted = "acc_33333333333333333333333333333333"
let hoSelf = "ins_11111111111111111111111111111111"
let hoPeer = "ins_22222222222222222222222222222222"
let hoPeer2 = "ins_44444444444444444444444444444444"
let hoID = "hof_55555555555555555555555555555555"
let hoParty = "\"Alice Martin\" <sip:0612345678@pbx>"
let hoProfile = UUID(uuidString: "00000000-0000-0000-0000-000000000001")!

func hoRecord(_ role: HandoffRole, _ st: HandoffState, claimer: String = "", account: String = hoHosted) -> HandoffRecord {
    HandoffRecord(id: hoID, accountID: account, role: role, state: st, from: HandoffDevice(installationID: hoPeer, name: "Phone", kind: "mobile"),
                  callerName: "Alice Martin", callerNumber: "0612345678",
                  claimedBy: claimer.isEmpty ? nil : HandoffDevice(installationID: claimer, name: "x", kind: "mobile"), expiresIn: 30)
}

func hoInputs() -> HandoffInputs {
    HandoffInputs(enrolled: true, installationID: hoSelf,
                  peers: [hoHosted: [HandoffPeer(device: HandoffDevice(installationID: hoPeer, name: "Phone", kind: "mobile"), online: true),
                                     HandoffPeer(device: HandoffDevice(installationID: hoPeer2, name: "Old PC", kind: "desktop"), online: false)]],
                  links: [hoProfile: hoHosted], park: [hoProfile: ParkSettings(template: "8{slot}", slots: "701-720")],
                  // The Move sheet's fetch, always fresh in the rig (a move needs a fetch younger than 15 s).
                  peersFetchedAt: [hoHosted: .distantFuture])
}

final class HoRig {
    var st = AppState()
    var now = Date(timeIntervalSince1970: 1_000_000)
    let m: HandoffModel
    var inputs = hoInputs()
    let account = AccountID(rawValue: 1)
    var reqs: [HandoffRequest] = []
    /// The engine operations, as the store's FakeEngine names them.
    var engine: [String] = []
    var nextCall: Int32 = 10
    var failPlace = false
    var failTransfer = false

    init(random: @escaping (Int) -> Int = { min(4, $0 - 1) }) {
        m = HandoffModel(random: random)
        st.profiles = [AccountProfile(settings: StoredAccount(id: hoProfile, username: "alice", domain: "pbx"), engineID: account)]
        st = reduce(st, .registration(accountID: account, state: .registered, sipStatus: 200, reason: "OK"), now: now)
    }

    func send(_ e: Event) { st = reduce(st, e, now: now) }
    func call(_ id: Int32, _ s: CallState, account acc: AccountID? = nil, direction: CallDirection = .outgoing) {
        send(.callState(callID: CallID(rawValue: id), accountID: acc ?? account, state: s, direction: direction, remoteURI: hoParty, sipStatus: 200, reason: ""))
    }
    func transfer(_ id: Int32, _ s: TransferState, status: Int32 = 200) {
        send(.callTransfer(accountID: account, callID: CallID(rawValue: id), state: s, sipStatus: status, reason: ""))
    }
    func advance(_ secs: TimeInterval) { now = now.addingTimeInterval(secs) }
    var makeCalls: [String] { engine.filter { $0.hasPrefix("makeCall") } }

    /// Runs effects as the coordinator would (the engine answers at once); returns the gateway requests they produced.
    @discardableResult
    func run(_ effects: [HandoffEffect]) -> [HandoffRequest] {
        var out: [HandoffRequest] = []
        for e in effects {
            switch e {
            case .request(let r): out.append(r); reqs.append(r)
            case .hangUp(let id): engine.append("hangUp:\(id.rawValue)")
            case .place(let p):
                engine.append("makeCall:\(p.account.rawValue):\(p.dial)")
                if failPlace { out += run(m.placed(token: p.token, call: nil, now: now)) }
                else {
                    let id = CallID(rawValue: nextCall); nextCall += 1
                    out += run(m.placed(token: p.token, call: id, now: now))
                }
            }
        }
        return out
    }

    /// The coordinator's begin: the park transfer through the "store" (which marks it requested), then `parkSent`.
    func begin(_ call: Int32 = 1, _ targets: [String] = [hoPeer], inputs: HandoffInputs? = nil, party: String? = nil) -> HandoffRefusal? {
        switch m.begin(st, call: CallID(rawValue: call), targets: targets, inputs: inputs ?? self.inputs, party: party, now: now) {
        case .failure(let r): return r.refusal
        case .success(let park):
            engine.append("transfer:\(call):\(park.destination)")
            if failTransfer { m.parkSent(accepted: false, now: now); return nil }
            st.calls[park.call]?.transfer = TransferProgress(phase: .requested)
            m.parkSent(accepted: true, now: now)
            return nil
        }
    }

    @discardableResult func reconcile() -> [HandoffRequest] { run(m.reconcile(st, now: now)) }
    @discardableResult func reply(_ r: HandoffRequest, _ rep: HandoffReply) -> [HandoffRequest] { run(m.result(st, seq: r.seq, reply: rep, now: now)) }
    @discardableResult func observe(_ recs: HandoffRecord...) -> [HandoffRequest] {
        run(m.observe(st, list: recs, installationID: hoSelf, resolve: { $0 == hoHosted ? hoProfile : nil }, now: now))
    }
    @discardableResult func listed(_ seq: Int, _ list: [HandoffRecord]?) -> [HandoffRequest] { run(m.listed(st, seq: seq, list: list, now: now)) }

    var source: SourceHandoff { m.snapshot().source! }
    var incoming: IncomingHandoff { XCTAssertEqual(m.snapshot().incoming.count, 1); return m.snapshot().incoming[0] }

    func only(_ r: [HandoffRequest], _ what: String, file: StaticString = #filePath, line: UInt = #line) -> HandoffRequest {
        XCTAssertEqual(r.count, 1, what, file: file, line: line)
        return r[0]
    }

    func sourceRec(_ s: HandoffState) -> HandoffRecord { hoRecord(.source, s, claimer: s == .claimed || s == .completed ? hoPeer : "") }
    func targetRec(_ s: HandoffState, claimer: String = "") -> HandoffRecord { hoRecord(.target, s, claimer: claimer) }

    /// Starts a handoff of call 1 to the peer and parks it (transfer SUCCEEDED, the core ends the call); the offer.
    func beginParked(file: StaticString = #filePath, line: UInt = #line) -> HandoffRequest {
        call(1, .active)
        XCTAssertNil(begin(), "begin", file: file, line: line)
        XCTAssertEqual(source.phase, .parking, file: file, line: line)
        XCTAssertEqual(reconcile().count, 0, "nothing before the transfer outcome", file: file, line: line)
        transfer(1, .accepted)
        XCTAssertEqual(reconcile().count, 0, "nothing on ACCEPTED", file: file, line: line)
        transfer(1, .succeeded)
        call(1, .ended)
        let offer = only(reconcile(), "offer", file: file, line: line)
        XCTAssertTrue(offer.isOffer, file: file, line: line)
        return offer
    }

    func offered(file: StaticString = #filePath, line: UInt = #line) {
        let offer = beginParked(file: file, line: line)
        reply(offer, HandoffReply(.ok, handoffID: hoID))
        XCTAssertEqual(source.phase, .offering, file: file, line: line)
        XCTAssertTrue(source.canCancel, "cancellable while offered", file: file, line: line)
    }

    /// Checks the retrieve call to the slot and completes it (answered and still up 2 s later).
    func retrieved(_ why: HandoffRetrieveReason, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(source.phase, .retrieving, file: file, line: line)
        XCTAssertEqual(source.retrieve, why, file: file, line: line)
        XCTAssertTrue(engine.contains("makeCall:\(account.rawValue):705"), "the slot is called on the same account", file: file, line: line)
        let id = source.retrieveCall!
        call(id.rawValue, .active)
        reconcile()
        XCTAssertEqual(source.phase, .retrieving, "not yet: an empty slot is also answered", file: file, line: line)
        XCTAssertEqual(m.nextDeadline(), now.addingTimeInterval(HandoffTiming.emptySlot), "deadline at the 2 s mark", file: file, line: line)
        advance(2)
        reconcile()
        XCTAssertEqual(source.phase, .retrieved, file: file, line: line)
        XCTAssertEqual(source.party, hoParty, "the original party is kept", file: file, line: line)
        XCTAssertEqual(m.snapshot().partyFor(id)?.uri, hoParty, "the retrieve call shows the original party", file: file, line: line)
    }

    func accept(file: StaticString = #filePath, line: UInt = #line) -> HandoffRequest {
        observe(targetRec(.offered))
        let out = m.accept(st, handoffID: hoID, inputs: inputs, now: now)
        XCTAssertTrue(out.isOK, "accept", file: file, line: line)
        let claim = only(run(out.effects), "claim", file: file, line: line)
        XCTAssertEqual(claim.action, .claim, file: file, line: line)
        XCTAssertEqual(incoming.phase, .claiming, file: file, line: line)
        return claim
    }
}

final class HandoffModelTests: XCTestCase {
    func testSourceHappyPathToTaken() {
        let r = HoRig()
        let offer = r.beginParked()
        XCTAssertTrue(r.engine.contains("transfer:1:8705"), "parked with the blind transfer to the template")
        XCTAssertEqual(offer.accountID, hoHosted)
        XCTAssertEqual(offer.targets, [hoPeer])
        XCTAssertEqual(offer.slot, "705", "the retrieve dial string is the slot")
        XCTAssertEqual(offer.offerName, "Alice Martin")
        XCTAssertEqual(offer.offerNumber, "0612345678")
        r.reply(offer, HandoffReply(.ok, handoffID: hoID))
        XCTAssertEqual(r.source.handoffID, hoID)
        r.observe(r.sourceRec(.offered))
        XCTAssertEqual(r.source.phase, .offering)
        r.observe(r.sourceRec(.claimed))
        XCTAssertEqual(r.source.phase, .claimed)
        XCTAssertEqual(r.source.claimedBy?.installationID, hoPeer)
        r.observe(r.sourceRec(.completed))
        XCTAssertEqual(r.source.phase, .taken)
        XCTAssertTrue(r.makeCalls.isEmpty, "no retrieve")
        r.advance(5)
        r.reconcile()
        XCTAssertNil(r.m.snapshot().source, "the outcome lingers 5 s, then goes")
    }

    func testTransferFailedLeavesTheCall() {
        let r = HoRig()
        r.call(1, .active)
        XCTAssertNil(r.begin())
        r.transfer(1, .failed, status: 404)
        XCTAssertEqual(r.reconcile().count, 0, "no offer")
        XCTAssertEqual(r.source.phase, .failed)
        XCTAssertEqual(r.source.failure, .transfer)
        XCTAssertEqual(r.engine, ["transfer:1:8705"], "the call is left as it is")
        XCTAssertEqual(r.st.calls[CallID(rawValue: 1)]?.state, .active)
        // The engine refusing the transfer outright starts nothing.
        let r2 = HoRig()
        r2.call(1, .active)
        r2.failTransfer = true
        XCTAssertNil(r2.begin())
        XCTAssertNil(r2.m.snapshot().source, "no session")
    }

    func testOfferFailureAfterParkRetrieves() {
        // A definite refusal retrieves at once.
        for status in [HandoffStatus.conflict, .rejected] {
            let r = HoRig()
            let offer = r.beginParked()
            XCTAssertEqual(r.reply(offer, HandoffReply(status)).count, 0)
            r.retrieved(.offerFailed)
        }
    }

    /// Rule 6 (lost offer reply): the slot is not dialled until a listing showed no live offer of ours, or a live one was
    /// cancelled with a confirmed answer (409: the claimed path; 404: gone), or 34 s have passed since the offer was SENT; the listing
    /// and the cancel are retried meanwhile.
    func testLostOfferReplyHoldsTheSlotUntilKnownOr34Seconds() {
        XCTAssertEqual(HandoffTiming.lostOfferHold, 20 + 12 + 3 + 2)
        func lost(_ r: HoRig) -> (list: HandoffRequest, sent: Date) {
            let offer = r.beginParked()
            let sent = r.now
            r.advance(3)   // the reply is lost after the 3 s request bound
            let list = r.only(r.reply(offer, HandoffReply(.unreachable)), "listing")
            XCTAssertTrue(list.listing && !list.isOffer, "a listing, not an offer")
            XCTAssertTrue(r.makeCalls.isEmpty, "nothing retrieved yet")
            return (list, sent)
        }
        // No listing ever arrives: retried every 2 s, the slot waits until 37 s after the offer was sent.
        let r = HoRig()
        let (list, sent) = lost(r)
        XCTAssertEqual(r.listed(list.seq, nil).count, 0)
        var listings = 1
        while r.now < sent.addingTimeInterval(HandoffTiming.lostOfferHold) {
            r.advance(1)
            for q in r.reconcile() where q.listing { listings += 1; r.listed(q.seq, nil) }
            if r.now < sent.addingTimeInterval(HandoffTiming.lostOfferHold) { XCTAssertTrue(r.makeCalls.isEmpty, "no dial at \(r.now.timeIntervalSince(sent)) s") }
        }
        XCTAssertGreaterThan(listings, 5, "the listing is retried")
        r.retrieved(.offerFailed)
        // The listing shows no live offer: retrieved at once.
        let r1 = HoRig()
        r1.listed(lost(r1).list.seq, [])
        r1.retrieved(.offerFailed)
        // A live offer: cancelled first, retrieved on the confirmed answer.
        let r2 = HoRig()
        let cancel = r2.only(r2.listed(lost(r2).list.seq, [r2.sourceRec(.offered)]), "cancel")
        XCTAssertEqual(cancel.action, .cancel)
        XCTAssertEqual(cancel.handoffID, hoID)
        r2.reply(cancel, HandoffReply(.ok, state: .cancelled))
        r2.retrieved(.offerFailed)
        // The cancel is unreachable: retried, no dial before the 34 s.
        let r3 = HoRig()
        let (l3, sent3) = lost(r3)
        var c3 = r3.only(r3.listed(l3.seq, [r3.sourceRec(.offered)]), "cancel")
        var cancels = 1
        while true {
            XCTAssertEqual(r3.reply(c3, HandoffReply(.unreachable)).count, 0)
            XCTAssertTrue(r3.makeCalls.isEmpty)
            r3.advance(2)
            let next = r3.reconcile()
            if r3.now >= sent3.addingTimeInterval(HandoffTiming.lostOfferHold) { XCTAssertTrue(next.isEmpty); break }
            c3 = r3.only(next, "cancel again"); cancels += 1
            XCTAssertEqual(c3.action, .cancel)
        }
        XCTAssertGreaterThan(cancels, 3)
        r3.retrieved(.offerFailed)
        // The cancel answers 404 (the offer is gone): retrieved at once.
        let r8 = HoRig()
        let c8 = r8.only(r8.listed(lost(r8).list.seq, [r8.sourceRec(.offered)]), "cancel")
        r8.reply(c8, HandoffReply(.rejected))
        r8.retrieved(.offerFailed)
        // Interrupted (background time ending) during the recovery: no dial before the bound either.
        let r9 = HoRig()
        let (l9, sent9) = lost(r9)
        r9.listed(l9.seq, nil)
        _ = r9.m.interrupted()
        r9.advance(30)
        for q in r9.reconcile() where q.listing { r9.listed(q.seq, nil) }
        XCTAssertTrue(r9.makeCalls.isEmpty)
        r9.now = sent9.addingTimeInterval(HandoffTiming.lostOfferHold)
        r9.reconcile()
        XCTAssertEqual(r9.source.phase, .retrieving)
        // The cancel answers 409 (claimed meanwhile): the claimed path, no retrieve.
        let r4 = HoRig()
        let c4 = r4.only(r4.listed(lost(r4).list.seq, [r4.sourceRec(.offered)]), "cancel")
        XCTAssertTrue(r4.only(r4.reply(c4, HandoffReply(.conflict)), "refresh").refresh)
        XCTAssertEqual(r4.source.phase, .claimed)
        XCTAssertTrue(r4.makeCalls.isEmpty)
        r4.observe(r4.sourceRec(.completed))
        XCTAssertEqual(r4.source.phase, .taken)
        // Already claimed in the listing: followed.
        let r5 = HoRig()
        XCTAssertEqual(r5.listed(lost(r5).list.seq, [r5.sourceRec(.claimed)]).count, 0)
        XCTAssertEqual(r5.source.phase, .claimed)
        XCTAssertEqual(r5.source.handoffID, hoID)
        // A stale listing reply is ignored.
        let r6 = HoRig()
        XCTAssertEqual(r6.listed(lost(r6).list.seq + 100, nil).count, 0)
        XCTAssertEqual(r6.source.phase, .offering)
        // A live source handoff of another account is not ours to cancel here: retrieve.
        let r7 = HoRig()
        r7.listed(lost(r7).list.seq, [hoRecord(.source, .offered, account: "acc_77777777777777777777777777777777")])
        r7.retrieved(.offerFailed)
    }

    /// Rule 7: after a cancel answered 409 the source is in the claimed phase at once, with ONE wait of 15 s counted from
    /// the 409; a claimed listing arriving late does not restart it.
    func testCancel409IsOneClaimedWaitEvenWithALateListing() {
        let r = HoRig()
        r.offered()
        let cancel = r.only(r.run(r.m.cancel().effects), "cancel")
        r.reply(cancel, HandoffReply(.conflict))
        XCTAssertEqual(r.source.phase, .claimed)
        r.advance(14)
        r.observe(r.sourceRec(.claimed))
        XCTAssertEqual(r.source.claimedBy?.installationID, hoPeer, "the listing fills in who")
        r.reconcile()
        XCTAssertEqual(r.source.phase, .claimed)
        r.advance(1)
        r.reconcile()
        XCTAssertEqual(r.source.phase, .retrieving, "15 s after the 409, not after the listing")
    }

    /// Rule 8: a withdrawal while parking means the offer is never sent (the call comes back); during the offer in flight it
    /// means a cancel as soon as the offer is accepted.
    func testWithdrawalDuringParkingOrInFlightOffer() {
        let r = HoRig()
        r.call(1, .active)
        XCTAssertNil(r.begin())
        XCTAssertTrue(r.m.interrupted().effects.isEmpty)
        r.transfer(1, .succeeded)
        XCTAssertFalse(r.reconcile().contains { $0.isOffer }, "the offer is not sent at all")
        XCTAssertEqual(r.source.phase, .retrieving)
        XCTAssertTrue(r.source.interrupted)
        let r2 = HoRig()
        let offer = r2.beginParked()
        XCTAssertTrue(r2.m.interrupted().effects.isEmpty)
        XCTAssertEqual(r2.only(r2.reply(offer, HandoffReply(.ok, handoffID: hoID)), "cancel").action, .cancel)
    }

    /// Corrected behaviour 1 (second half): an unknown live source-role record is cancelled, not ignored.
    func testAnUnknownLiveSourceHandoffIsCancelled() {
        let r = HoRig()
        let cancel = r.only(r.observe(r.sourceRec(.offered)), "cancel")
        XCTAssertEqual(cancel.action, .cancel)
        XCTAssertEqual(cancel.handoffID, hoID)
        XCTAssertEqual(r.observe(r.sourceRec(.offered)).count, 0, "only once")
        let c = HoRig()
        XCTAssertEqual(c.observe(c.sourceRec(.claimed)).count, 0, "a claimed one cannot be cancelled")
        // The current session's own offer in flight is not touched.
        let r2 = HoRig()
        _ = r2.beginParked()
        XCTAssertEqual(r2.observe(r2.sourceRec(.offered)).count, 0)
    }

    /// Corrected behaviour 5: the provider's parking timeout rings the parked party back as an ordinary incoming call; it
    /// stays a normal call, and a retrieve that then finds the slot empty is the neutral "taken or ended".
    func testParkRingBackStaysAnswerableAndAnEmptySlotIsNeutral() {
        let r = HoRig()
        r.offered()
        r.call(50, .incoming, direction: .incoming)
        r.reconcile()
        XCTAssertEqual(r.st.calls[CallID(rawValue: 50)]?.state, .incoming, "an ordinary incoming call (nothing hangs it up)")
        XCTAssertFalse(r.engine.contains("hangUp:50"))
        XCTAssertEqual(r.m.snapshot().liveSourceProfile, hoProfile, "the store keeps this account's incoming calls answerable")
        r.observe(r.sourceRec(.expired))
        let id = r.source.retrieveCall!
        r.call(id.rawValue, .active)
        r.advance(1)
        r.call(id.rawValue, .ended)
        r.reconcile()
        XCTAssertEqual(r.source.failure, .takenOrEnded, "the slot was empty: neutral")
    }

    func testNobodyTakesItRetrieves() {
        for (state, why) in [(HandoffState.declined, HandoffRetrieveReason.declined), (.expired, .expired), (.failed, .targetFailed), (.cancelled, .cancelled)] {
            let r = HoRig()
            r.offered()
            if state == .failed { r.observe(r.sourceRec(.claimed)) }
            r.observe(r.sourceRec(state))
            r.retrieved(why)
        }
        // the user's cancel
        let r = HoRig()
        r.offered()
        let out = r.m.cancel()
        XCTAssertTrue(out.isOK)
        let cancel = r.only(r.run(out.effects), "cancel")
        XCTAssertEqual(cancel.action, .cancel)
        XCTAssertEqual(cancel.handoffID, hoID)
        XCTAssertEqual(r.m.cancel().refusal, .notCancellable, "no second cancel in flight")
        r.reply(cancel, HandoffReply(.ok, state: .cancelled))
        r.retrieved(.cancelled)
    }

    func testCancelRefusedOnceClaimed() {
        let r = HoRig()
        r.offered()
        r.observe(r.sourceRec(.claimed))
        XCTAssertEqual(r.m.cancel().refusal, .notCancellable, "refused once claimed")
        // The race: cancel posted while offered, the gateway answers 409 (claimed meanwhile): no retrieve.
        let r2 = HoRig()
        r2.offered()
        let out = r2.m.cancel()
        r2.reply(out.requests[0], HandoffReply(.conflict))
        XCTAssertEqual(r2.source.phase, .claimed, "the 409 is the claim")
        XCTAssertTrue(r2.makeCalls.isEmpty, "no retrieve")
        r2.observe(r2.sourceRec(.claimed))
        r2.observe(r2.sourceRec(.completed))
        XCTAssertEqual(r2.source.phase, .taken)
        // A user cancel refused for another reason keeps the offer cancellable.
        let r3 = HoRig()
        r3.offered()
        r3.reply(r3.m.cancel().requests[0], HandoffReply(.unreachable))
        XCTAssertTrue(r3.source.canCancel, "the user may try again")
        XCTAssertEqual(r3.source.phase, .offering)
    }

    /// Fix 1: a cancel answered 409 (user cancel or give-up cancel) follows the claimed path: a listing refresh, one bounded
    /// claimed wait, never a second cancel; the eventual empty slot is the neutral "taken or ended".
    func testACancelAnswered409FollowsTheClaimedPath() {
        for byUser in [true, false] {
            let r = HoRig()
            r.offered()
            let cancel: HandoffRequest
            if byUser { cancel = r.only(r.run(r.m.cancel().effects), "cancel") } else {
                r.advance(HandoffTiming.giveUp)
                cancel = r.only(r.reconcile(), "give-up cancel")
            }
            let refresh = r.only(r.reply(cancel, HandoffReply(.conflict)), "listing refresh")
            XCTAssertTrue(refresh.refresh && !refresh.isOffer)
            XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(HandoffTiming.claimedWait))
            r.advance(HandoffTiming.claimedWait)
            XCTAssertFalse(r.reconcile().contains { $0.action == .cancel }, "no second cancel")
            XCTAssertEqual(r.source.phase, .retrieving)
            let id = r.source.retrieveCall!
            r.call(id.rawValue, .active)
            r.advance(1)
            r.call(id.rawValue, .ended)
            r.reconcile()
            XCTAssertEqual(r.source.failure, .takenOrEnded, "byUser \(byUser)")
            XCTAssertEqual(r.reqs.filter { $0.action == .cancel }.count, 1)
        }
    }

    /// Fix 7: the give-up deadline counts from when the offer was sent, not from its reply.
    func testGiveUpCountsFromTheOfferRequest() {
        let r = HoRig()
        let offer = r.beginParked()
        let sent = r.now
        r.advance(4)
        r.reply(offer, HandoffReply(.ok, handoffID: hoID))
        XCTAssertEqual(r.m.nextDeadline(), sent.addingTimeInterval(HandoffTiming.giveUp))
    }

    /// Fix 4: a ringing prompt goes at the listed `expires_in` + 2 s when no newer listing came; a newer listing re-arms it.
    func testARingingPromptExpiresLocally() {
        let r = HoRig()
        r.observe(r.targetRec(.offered))   // expires_in 30
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(32))
        r.advance(10)
        var rec = r.targetRec(.offered); rec.expiresIn = 5
        r.run(r.m.observe(r.st, list: [rec], installationID: hoSelf, resolve: nil, now: r.now))
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(7), "re-armed from the newer listing")
        r.advance(6)
        r.reconcile()
        XCTAssertEqual(r.incoming.phase, .incoming)
        r.advance(1)
        r.reconcile()
        XCTAssertEqual(r.incoming.lost, .expired, "no longer available")
        XCTAssertEqual(HandoffPresentation.takeOver(r.incoming).outcome, "No longer available")
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(HandoffTiming.linger), "no deadline in the past")
        // Accepting clears the ringing deadline.
        let r2 = HoRig()
        _ = r2.accept()
        XCTAssertNil(r2.m.nextDeadline())
    }

    /// Fix 2: a caller with neither name nor number is announced as "Unknown caller", never as the slot.
    func testAnEmptyCallerIsAnnouncedAsUnknown() {
        let r = HoRig()
        var rec = r.targetRec(.offered); rec.callerName = ""; rec.callerNumber = ""
        r.run(r.m.observe(r.st, list: [rec], installationID: hoSelf, resolve: { _ in hoProfile }, now: r.now))
        let claim = r.only(r.run(r.m.accept(r.st, handoffID: hoID, inputs: r.inputs, now: r.now).effects), "claim")
        let effects = r.m.result(r.st, seq: claim.seq, reply: HandoffReply(.ok, slot: "705"), now: r.now)
        guard case .place(let p)? = effects.first else { return XCTFail("a placement") }
        XCTAssertEqual(p.party, PartyMemo.unknownParty)
        XCTAssertEqual(PartyMemo.unknownParty, "\"Unknown caller\" <tel:>")
        AppLanguage.with("fr") { XCTAssertEqual(PartyMemo.unknownParty, "\"Appelant inconnu\" <tel:>") }
    }

    func testRetrieveAnsweredThenEndedIsRemoteHangUp() {
        let r = HoRig()
        r.offered()
        r.observe(r.sourceRec(.expired))
        let id = r.source.retrieveCall!
        r.call(id.rawValue, .active)
        r.advance(1)
        r.call(id.rawValue, .ended)
        r.reconcile()
        XCTAssertEqual(r.source.phase, .failed)
        XCTAssertEqual(r.source.failure, .remoteHungUp, "the other party hung up while parked")
        // A retrieve call that is never answered is hung up after the setup time.
        let r2 = HoRig()
        r2.offered()
        r2.observe(r2.sourceRec(.declined))
        let id2 = r2.source.retrieveCall!
        r2.call(id2.rawValue, .ringing)
        r2.advance(15)
        r2.reconcile()
        XCTAssertEqual(r2.source.failure, .retrieve)
        XCTAssertTrue(r2.engine.contains("hangUp:\(id2.rawValue)"), "unanswered retrieve hung up")
        // A retrieve call that ends unanswered failed.
        let r3 = HoRig()
        r3.offered()
        r3.observe(r3.sourceRec(.declined))
        r3.call(r3.source.retrieveCall!.rawValue, .ended)
        r3.reconcile()
        XCTAssertEqual(r3.source.failure, .retrieve)
        // The retrieve call could not be placed.
        let r4 = HoRig()
        r4.offered()
        r4.failPlace = true
        r4.observe(r4.sourceRec(.declined))
        XCTAssertEqual(r4.source.failure, .retrieve)
    }

    func testEmptySlotAfterAClaimIsNeutral() {
        let r = HoRig()
        r.offered()
        r.observe(r.sourceRec(.claimed))
        r.observe(r.sourceRec(.failed))
        let id = r.source.retrieveCall!
        r.call(id.rawValue, .active)
        r.advance(1)
        r.call(id.rawValue, .ended)
        r.reconcile()
        XCTAssertEqual(r.source.failure, .takenOrEnded, "neutral outcome")
        XCTAssertGreaterThan(HandoffTiming.claimedWait, HandoffTiming.claimDeadline, "the source outlasts the gateway's 12 s claim deadline")
    }

    /// Corrected behaviour 9 (call-count limit): checked before parking.
    func testNoFreeLineFailsBeforeParking() {
        let r = HoRig()
        for id: Int32 in 1...4 { r.call(id, .active) }
        XCTAssertEqual(r.begin(), .noLine)
        XCTAssertTrue(r.engine.isEmpty, "nothing sent")
        // No line for the retrieve call later: failed, still waiting at the provider.
        let r2 = HoRig()
        r2.offered()
        for id: Int32 in 2...5 { r2.call(id, .active) }
        r2.observe(r2.sourceRec(.declined))
        XCTAssertEqual(r2.source.failure, .noLine)
        XCTAssertTrue(r2.makeCalls.isEmpty)
    }

    /// Corrected behaviour 4: gives up and retrieves 25 s after the offer; waits 15 s once claimed.
    /// Fix 1: a give-up cancel that is not confirmed (unreachable) is sent again and the slot is not dialled before the
    /// blind bound (a claim made just before the offer expired may still be live); a 404 on it means gone: retrieve.
    func testAnUnconfirmedGiveUpCancelHoldsTheSlotUntilTheBlindBound() {
        let r = HoRig()
        let offer = r.beginParked()
        let sent = r.now
        r.reply(offer, HandoffReply(.ok, handoffID: hoID))
        r.advance(HandoffTiming.giveUp)
        var cancel = r.only(r.reconcile(), "give-up cancel")
        var cancels = 1
        while true {
            r.reply(cancel, HandoffReply(.unreachable))
            XCTAssertTrue(r.makeCalls.isEmpty, "no dial at \(r.now.timeIntervalSince(sent)) s")
            r.advance(2)
            let next = r.reconcile()
            if r.now >= sent.addingTimeInterval(HandoffTiming.lostOfferHold) { XCTAssertTrue(next.isEmpty); break }
            cancel = r.only(next, "cancel again"); cancels += 1
        }
        XCTAssertGreaterThanOrEqual(cancels, 6)
        r.retrieved(.noAnswer)
        // Answered 404 (gone): retrieved at once.
        let r2 = HoRig()
        r2.offered()
        r2.advance(HandoffTiming.giveUp)
        r2.reply(r2.only(r2.reconcile(), "cancel"), HandoffReply(.rejected))
        r2.retrieved(.noAnswer)
        // A user cancel that is unreachable: the offer keeps running (Cancel again), the give-up cancel follows the same rule.
        let r3 = HoRig()
        r3.offered()
        r3.advance(10)
        r3.reply(r3.only(r3.run(r3.m.cancel().effects), "user cancel"), HandoffReply(.unreachable))
        XCTAssertTrue(r3.source.canCancel)
        XCTAssertTrue(r3.makeCalls.isEmpty)
        r3.advance(15)
        let giveUp = r3.only(r3.reconcile(), "give-up cancel")
        r3.reply(giveUp, HandoffReply(.unreachable))
        XCTAssertTrue(r3.makeCalls.isEmpty, "no dial on an unconfirmed cancel")
    }

    /// Fix 2: the bounds count from when the offer's request exchange STARTED (the client reports it), not from the model.
    func testTheBlindBoundCountsFromTheExchangeStart() {
        let r = HoRig()
        let offer = r.beginParked()
        let started = r.now.addingTimeInterval(4)   // queued 4 s behind other requests
        r.advance(7)
        let list = r.only(r.reply(offer, HandoffReply(.unreachable, sentAt: started)), "listing")
        r.listed(list.seq, nil)
        while r.now < started.addingTimeInterval(HandoffTiming.lostOfferHold) {
            r.advance(0.5)
            for q in r.reconcile() where q.listing { r.listed(q.seq, nil) }
            if r.now < started.addingTimeInterval(37) { XCTAssertNotEqual(r.source.phase, .retrieving, "held") }
        }
        r.reconcile()
        XCTAssertEqual(r.source.phase, .retrieving, "dials 37 s after the exchange started")
        // The give-up also counts from the exchange start.
        let r2 = HoRig()
        let o2 = r2.beginParked()
        r2.advance(3)
        r2.reply(o2, HandoffReply(.ok, handoffID: hoID, sentAt: r2.now.addingTimeInterval(-1)))
        XCTAssertEqual(r2.m.nextDeadline(), r2.now.addingTimeInterval(-1 + HandoffTiming.giveUp))
    }

    func testGivesUpAfter25Seconds() {
        let r = HoRig()
        r.offered()
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(25), "give-up deadline")
        r.advance(24)
        XCTAssertEqual(r.reconcile().count, 0, "not yet")
        r.advance(1)
        let cancel = r.only(r.reconcile(), "withdraw before retrieving")
        XCTAssertEqual(cancel.action, .cancel)
        r.reply(cancel, HandoffReply(.ok, state: .cancelled))
        r.retrieved(.noAnswer)
        // Claimed but never completed: bounded too.
        let r2 = HoRig()
        r2.offered()
        r2.observe(r2.sourceRec(.claimed))
        XCTAssertEqual(r2.m.nextDeadline(), r2.now.addingTimeInterval(15))
        r2.advance(15)
        XCTAssertEqual(r2.reconcile().count, 0, "no cancel once claimed")
        r2.retrieved(.noAnswer)
    }

    func testParkOutcomeUnknownRetrieves() {
        // The call ended before the core reported the park transfer's outcome: probably parked, so retrieved (not offered).
        let r = HoRig()
        r.call(1, .active)
        XCTAssertNil(r.begin())
        r.transfer(1, .accepted)
        r.call(1, .ended)
        XCTAssertEqual(r.reconcile().count, 0, "no offer")
        r.retrieved(.parkUnknown)
        // A call that is gone before any outcome is a plain end.
        let r2 = HoRig()
        r2.call(1, .active)
        XCTAssertNil(r2.begin())
        r2.call(1, .ended)
        r2.st.dismissCall(CallID(rawValue: 1))
        r2.reconcile()
        XCTAssertEqual(r2.source.failure, .callEnded)
    }

    /// Corrected behaviour 9: targets not in the call's account (and offline, self, repeated, none) are refused before parking.
    func testAvailabilityAndRefusals() {
        let r = HoRig()
        r.call(1, .active)
        let av = handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: r.inputs)
        XCTAssertTrue(av.available)
        XCTAssertEqual(av.candidates.count, 2, "the account's other devices")
        XCTAssertEqual(av.profile, hoProfile)
        func check(_ what: String, _ want: HandoffRefusal, _ change: (inout HandoffInputs) -> Void) {
            var i = r.inputs
            change(&i)
            let got = handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: i)
            XCTAssertFalse(got.available, what)
            XCTAssertEqual(got.reason, want, what)
        }
        check("no settings", .notConfigured) { $0.park = [hoProfile: ParkSettings()] }
        check("template without slot", .notConfigured) { $0.park = [hoProfile: ParkSettings(template: "8", slots: "701-720")] }
        check("bad range", .notConfigured) { $0.park = [hoProfile: ParkSettings(template: "8{slot}", slots: "720-701")] }
        check("not enrolled", .notEnrolled) { $0.enrolled = false }
        check("no link", .noAccount) { $0.links = [:] }
        check("unsupported gateway: hidden", .unsupported) { $0.supported = false }
        // The button does not depend on the devices (fetched by the sheet); the move itself does.
        var none = r.inputs; none.peers[hoHosted] = none.peers[hoHosted]!.map { HandoffPeer(device: $0.device, online: false) }
        XCTAssertTrue(handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: none).available)
        XCTAssertEqual(r.begin(1, [hoPeer], inputs: none), .noDevice, "nobody online")
        var unknown = r.inputs; unknown.peers = [:]; unknown.peersFetchedAt = [:]
        XCTAssertTrue(handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: unknown).available)
        XCTAssertEqual(r.begin(1, [hoPeer], inputs: unknown), .peersUnknown, "never fetched")
        var stale = r.inputs; stale.peersFetchedAt = [hoHosted: r.now.addingTimeInterval(-15.5)]
        XCTAssertEqual(r.begin(1, [hoPeer], inputs: stale), .peersStale, "older than 15 s")
        stale.peersFetchedAt = [hoHosted: r.now.addingTimeInterval(-15)]
        XCTAssertEqual(r.begin(1, [hoPeer2], inputs: stale), .invalidTargets, "15 s is still fresh (offline target refused)")
        XCTAssertEqual(r.begin(1, [hoPeer2]), .invalidTargets, "offline target refused")
        XCTAssertEqual(r.begin(1, [hoSelf]), .invalidTargets, "self refused")
        XCTAssertEqual(r.begin(1, []), .invalidTargets, "no target refused")
        XCTAssertEqual(r.begin(1, [hoPeer, hoPeer]), .invalidTargets, "repeated target refused")
        XCTAssertTrue(r.engine.isEmpty, "nothing sent")
        // Locally held is still active and allowed; ringing or a transfer in flight is not.
        r.send(.callMedia(callID: CallID(rawValue: 1), state: .localHold, srtpActive: false, codec: ""))
        XCTAssertTrue(handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: r.inputs).available, "held call")
        r.transfer(1, .requested)
        XCTAssertEqual(handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: r.inputs).reason, .transferInProgress)
        r.call(2, .ringing)
        XCTAssertEqual(handoffAvailability(r.st, call: CallID(rawValue: 2), inputs: r.inputs).reason, .callNotActive)
        XCTAssertEqual(handoffAvailability(r.st, call: CallID(rawValue: 99), inputs: r.inputs).reason, .callNotActive)
    }

    func testEarlierFailedTransferIsNotThisParksOutcome() {
        let r = HoRig()
        r.call(1, .active)
        r.transfer(1, .requested)
        r.transfer(1, .failed)
        XCTAssertNil(r.begin())
        XCTAssertEqual(r.reconcile().count, 0, "nothing yet")
        XCTAssertEqual(r.source.phase, .parking, "still parking: the old FAILED is not this park's outcome")
        r.transfer(1, .requested)
        r.transfer(1, .succeeded)
        XCTAssertTrue(r.only(r.reconcile(), "offer").isOffer)
    }

    func testCandidatesArePerAccount() {
        let r = HoRig()
        let bobProfile = UUID(uuidString: "00000000-0000-0000-0000-000000000002")!
        let bob = AccountID(rawValue: 2)
        r.st.profiles.append(AccountProfile(settings: StoredAccount(id: bobProfile, username: "bob", domain: "pbx"), engineID: bob))
        let hosted2 = "acc_77777777777777777777777777777777"
        let peer3 = "ins_88888888888888888888888888888888"
        r.inputs.links[bobProfile] = hosted2
        r.inputs.park[bobProfile] = ParkSettings(template: "9{slot}", slots: "1-9")
        r.inputs.peers[hosted2] = [HandoffPeer(device: HandoffDevice(installationID: peer3, name: "Tablet", kind: "mobile"), online: true)]
        r.call(1, .active)
        r.call(2, .active, account: bob)
        let a1 = handoffAvailability(r.st, call: CallID(rawValue: 1), inputs: r.inputs)
        let a2 = handoffAvailability(r.st, call: CallID(rawValue: 2), inputs: r.inputs)
        XCTAssertEqual(a1.candidates[0].device.installationID, hoPeer, "alice's devices")
        XCTAssertEqual(a2.candidates.count, 1, "bob's devices only")
        XCTAssertEqual(a2.candidates[0].device.installationID, peer3)
        XCTAssertEqual(r.begin(1, [peer3]), .invalidTargets, "a device of another account")
        XCTAssertEqual(r.begin(1, ["ins_99999999999999999999999999999999"]), .invalidTargets, "unknown device")
        XCTAssertTrue(r.engine.isEmpty, "nothing sent")
    }

    func testSlotAvoidsRecentlyUsed() {
        let r = HoRig(random: { _ in 0 })
        r.call(1, .active)
        XCTAssertNil(r.begin(), "begin 1")
        r.transfer(1, .failed)
        r.reconcile()
        XCTAssertNil(r.begin(), "begin 2 (a final outcome does not block a new handoff)")
        r.transfer(1, .requested)
        r.transfer(1, .failed)
        r.reconcile()
        r.advance(60)
        r.reconcile()
        XCTAssertNil(r.begin(), "begin 3")
        XCTAssertEqual(r.engine, ["transfer:1:8701", "transfer:1:8702", "transfer:1:8701"], "a slot is avoided for a minute")
        XCTAssertEqual(r.begin(), .busy, "one handoff at a time")
    }

    // MARK: target

    func testIncomingAppearsAndGoesWithTheRightOutcome() {
        for (state, claimer, want) in [(HandoffState.claimed, hoPeer2, HandoffLostReason.takenElsewhere), (.cancelled, "", .cancelled),
                                       (.expired, "", .expired), (.declined, "", .declined)] {
            let r = HoRig()
            r.observe(r.targetRec(.offered))
            let inc = r.incoming
            XCTAssertEqual(inc.phase, .incoming)
            XCTAssertEqual(inc.id, hoID)
            XCTAssertEqual(inc.from.name, "Phone")
            XCTAssertEqual(inc.callerName, "Alice Martin")
            XCTAssertEqual(inc.callerNumber, "0612345678")
            XCTAssertEqual(inc.profile, hoProfile, "local account")
            XCTAssertEqual(r.m.snapshot().ringing.count, 1)
            r.observe(r.targetRec(state, claimer: claimer))
            XCTAssertEqual(r.incoming.phase, .lost, "\(state)")
            XCTAssertEqual(r.incoming.lost, want, "\(state)")
            r.advance(5)
            r.reconcile()
            XCTAssertEqual(r.m.snapshot().incoming.count, 0, "gone after the linger")
            r.observe(r.targetRec(state, claimer: claimer))
            XCTAssertEqual(r.m.snapshot().incoming.count, 0, "a finished handoff still listed is not shown again")
        }
        let r = HoRig()
        r.observe(r.targetRec(.offered))
        r.observe()
        XCTAssertEqual(r.incoming.lost, .expired, "gone from the listing")
    }

    func testAcceptWinnerConnects() {
        let r = HoRig()
        let claim = r.accept()
        XCTAssertEqual(r.reply(claim, HandoffReply(.ok, slot: "705")).count, 0, "nothing posted yet")
        XCTAssertTrue(r.engine.contains("makeCall:\(r.account.rawValue):705"), "the slot is called on the handoff's account")
        let inc = r.incoming
        XCTAssertEqual(inc.phase, .connecting)
        let id = inc.call!
        r.call(id.rawValue, .ringing)
        XCTAssertEqual(r.reconcile().count, 0, "nothing before ACTIVE")
        r.call(id.rawValue, .active)
        XCTAssertEqual(r.reconcile().count, 0, "not before it stayed up 2 s (an empty slot is answered too)")
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(2))
        r.advance(2)
        let complete = r.only(r.reconcile(), "complete")
        XCTAssertEqual(complete.action, .complete, "complete posted once ACTIVE for 2 s")
        XCTAssertEqual(r.incoming.phase, .connected)
        r.observe(r.targetRec(.completed, claimer: hoSelf))
        XCTAssertEqual(r.incoming.phase, .connected, "stays connected")
    }

    func testLateCompleteKeepsTheConnectedCall() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        let id = r.incoming.call!
        r.call(id.rawValue, .active)
        r.advance(2)
        let complete = r.only(r.reconcile(), "complete")
        XCTAssertEqual(r.reply(complete, HandoffReply(.conflict)).count, 0, "nothing more")
        r.observe(r.targetRec(.failed, claimer: hoSelf))
        XCTAssertEqual(r.incoming.phase, .connected, "the call is real: still connected")
        XCTAssertFalse(r.engine.contains("hangUp:\(id.rawValue)"), "not hung up")
        let party = r.m.snapshot().partyFor(id)
        XCTAssertEqual(party?.name, "Alice Martin", "the takeover call shows the caller")
        XCTAssertEqual(party?.number, "0612345678")
    }

    /// Corrected behaviour 6: a 409 on claim takes its displayed reason from the next listing.
    func testAcceptLoserTakesTheReasonFromTheNextListing() {
        for (state, claimer, want) in [(HandoffState.claimed, hoPeer2, HandoffLostReason.takenElsewhere), (.cancelled, "", .cancelled), (.expired, "", .expired)] {
            let r = HoRig()
            r.reply(r.accept(), HandoffReply(.conflict))
            XCTAssertEqual(r.incoming.phase, .claiming, "waiting for the listing")
            r.observe(r.targetRec(state, claimer: claimer))
            XCTAssertEqual(r.incoming.lost, want, "\(state)")
            XCTAssertTrue(r.makeCalls.isEmpty, "no call")
        }
        let gone = HoRig()
        gone.reply(gone.accept(), HandoffReply(.conflict))
        gone.observe()
        XCTAssertEqual(gone.incoming.lost, .expired, "left the listing")
        let silent = HoRig()
        silent.reply(silent.accept(), HandoffReply(.conflict))
        silent.advance(HandoffTiming.conflictWait)
        silent.reconcile()
        XCTAssertEqual(silent.incoming.lost, .takenElsewhere, "no listing in time")
    }

    func testTakeoverEndingInsideTheEmptySlotWindowIsReleased() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        let id = r.incoming.call!
        r.call(id.rawValue, .active)
        r.reconcile()
        r.advance(1)
        r.call(id.rawValue, .ended)
        let release = r.only(r.reconcile(), "release")
        XCTAssertEqual(release.action, .release)
        XCTAssertEqual(r.incoming.lost, .callEnded, "the call had ended")
        XCTAssertFalse(r.reqs.contains { $0.action == .complete }, "never completed")
    }

    /// Corrected behaviour 4: the takeover setup is budgeted from the claim (claim + one retry + setup before the 12 s
    /// deadline, at most 8 s); no budget: no call, release.
    func testTakeoverSetupIsBudgetedFromTheClaim() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        XCTAssertEqual(r.m.nextDeadline(), r.now.addingTimeInterval(8))
        let r2 = HoRig()
        let claim2 = r2.accept()
        r2.advance(6)
        let retry = r2.only(r2.reply(claim2, HandoffReply(.unreachable)), "retry")
        r2.reply(retry, HandoffReply(.ok, slot: "705"))
        XCTAssertEqual(r2.m.nextDeadline(), r2.now.addingTimeInterval(12 - 0.5 - 2 - 6), "the rest of the budget")
        let r3 = HoRig()
        let claim3 = r3.accept()
        r3.advance(10)
        XCTAssertEqual(r3.only(r3.reply(claim3, HandoffReply(.ok, slot: "705")), "release").action, .release)
        XCTAssertTrue(r3.makeCalls.isEmpty)
        XCTAssertEqual(r3.incoming.lost, .failed)
    }

    /// Corrected behaviour 6: complete is retried once on a transport error.
    func testCompleteIsRetriedOnceOnTransportError() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        let id = r.incoming.call!
        r.call(id.rawValue, .active)
        r.advance(2)
        let complete = r.only(r.reconcile(), "complete")
        let again = r.only(r.reply(complete, HandoffReply(.unreachable)), "retry")
        XCTAssertEqual(again.action, .complete)
        XCTAssertEqual(r.reply(again, HandoffReply(.unreachable)).count, 0, "only once")
        XCTAssertEqual(r.incoming.phase, .connected)
    }

    /// Corrected behaviour 6: an already ACTIVE takeover call is never hung up because of a late listing.
    func testAnActiveTakeoverIsNeverHungUpByALateListing() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        let id = r.incoming.call!
        r.call(id.rawValue, .active)
        r.reconcile()
        r.observe(r.targetRec(.failed, claimer: hoSelf))
        XCTAssertFalse(r.engine.contains("hangUp:\(id.rawValue)"), "not hung up")
        r.advance(2)
        r.reconcile()
        XCTAssertEqual(r.incoming.phase, .connected, "the call is real")
    }

    func testClaimRetriedOnceOnTransportError() {
        let r = HoRig()
        let retry = r.only(r.reply(r.accept(), HandoffReply(.unreachable)), "retry")
        XCTAssertEqual(retry.action, .claim, "claim again")
        r.reply(retry, HandoffReply(.ok, slot: "705"))
        XCTAssertEqual(r.incoming.phase, .connecting, "won on the retry")
        let r2 = HoRig()
        let retry2 = r2.reply(r2.accept(), HandoffReply(.unreachable))[0]
        XCTAssertEqual(r2.reply(retry2, HandoffReply(.unreachable)).count, 0, "no third claim")
        XCTAssertEqual(r2.incoming.lost, .failed)
        // A rejected claim fails at once; an invalid slot is released.
        let r3 = HoRig()
        r3.reply(r3.accept(), HandoffReply(.rejected))
        XCTAssertEqual(r3.incoming.lost, .failed)
        let r4 = HoRig()
        XCTAssertEqual(r4.only(r4.reply(r4.accept(), HandoffReply(.ok, slot: "70 5")), "release").action, .release)
        XCTAssertTrue(r4.makeCalls.isEmpty)
    }

    func testTakeoverFailurePostsRelease() {
        let r = HoRig()
        r.reply(r.accept(), HandoffReply(.ok, slot: "705"))
        r.call(r.incoming.call!.rawValue, .ended)
        XCTAssertEqual(r.only(r.reconcile(), "release").action, .release)
        XCTAssertEqual(r.incoming.lost, .failed)
        // The engine refusing the call releases at once.
        let r2 = HoRig()
        let claim = r2.accept()
        r2.failPlace = true
        XCTAssertEqual(r2.only(r2.reply(claim, HandoffReply(.ok, slot: "705")), "release").action, .release)
        // Not ACTIVE within the setup time: hung up and released.
        let r3 = HoRig()
        r3.reply(r3.accept(), HandoffReply(.ok, slot: "705"))
        let id3 = r3.incoming.call!
        r3.call(id3.rawValue, .ringing)
        r3.advance(15)
        XCTAssertEqual(r3.only(r3.reconcile(), "release").action, .release, "release on timeout")
        XCTAssertTrue(r3.engine.contains("hangUp:\(id3.rawValue)"), "hung up")
        // The gateway dropped the claim (deadline): the takeover is hung up, the source retrieves.
        let r4 = HoRig()
        r4.reply(r4.accept(), HandoffReply(.ok, slot: "705"))
        let id4 = r4.incoming.call!
        r4.call(id4.rawValue, .ringing)
        r4.observe(r4.targetRec(.failed, claimer: hoSelf))
        XCTAssertEqual(r4.incoming.lost, .failed)
        XCTAssertTrue(r4.engine.contains("hangUp:\(id4.rawValue)"), "hung up")
    }

    /// A call placed for a step that is over meanwhile (the placement answered late) is hung up.
    func testALatePlacementIsHungUp() {
        // A slow CallKit start: the placement is answered only after the budget.
        let r2 = HoRig()
        _ = r2.accept()
        let claim = r2.reqs.last!
        let effects = r2.m.result(r2.st, seq: claim.seq, reply: HandoffReply(.ok, slot: "705"), now: r2.now)
        guard case .place(let p)? = effects.first else { return XCTFail("a placement") }
        r2.advance(9)
        XCTAssertEqual(r2.reconcile().first?.action, .release, "the budget ran out while placing")
        XCTAssertEqual(r2.m.placed(token: p.token, call: CallID(rawValue: 77), now: r2.now), [.hangUp(CallID(rawValue: 77))])
    }

    func testDeclinePostsDecline() {
        let r = HoRig()
        r.observe(r.targetRec(.offered))
        let decline = r.only(r.run(r.m.decline(handoffID: hoID).effects), "decline")
        XCTAssertEqual(decline.action, .decline)
        XCTAssertEqual(decline.handoffID, hoID)
        XCTAssertEqual(r.m.snapshot().incoming.count, 0, "gone at once")
        r.observe(r.targetRec(.offered))
        XCTAssertEqual(r.m.snapshot().incoming.count, 0, "not shown again")
        XCTAssertEqual(r.m.decline(handoffID: hoID).refusal, .unknownHandoff)
    }

    /// Corrected behaviour 9 (target side): the call-count limit is checked before claiming.
    func testAcceptRefusedWithoutLineOrAccount() {
        let r = HoRig()
        for id: Int32 in 1...4 { r.call(id, .active) }
        r.observe(r.targetRec(.offered))
        XCTAssertEqual(r.m.accept(r.st, handoffID: hoID, inputs: r.inputs, now: r.now).refusal, .noLine, "no line: refused before claiming")
        XCTAssertEqual(r.incoming.phase, .incoming, "still ringing (decline remains possible)")
        let r2 = HoRig()
        r2.observe(hoRecord(.target, .offered, account: "acc_99999999999999999999999999999999"))
        XCTAssertEqual(r2.m.accept(r2.st, handoffID: hoID, inputs: r2.inputs, now: r2.now).refusal, .noAccount, "unlinked account")
        // Links unknown when the listing arrived, known at accept: resolved then.
        let r3 = HoRig()
        r3.run(r3.m.observe(r3.st, list: [r3.targetRec(.offered)], installationID: hoSelf, resolve: nil, now: r3.now))
        XCTAssertNil(r3.incoming.profile, "unresolved")
        XCTAssertTrue(r3.m.accept(r3.st, handoffID: hoID, inputs: r3.inputs, now: r3.now).isOK, "resolved at accept")
        XCTAssertEqual(r3.m.accept(r3.st, handoffID: "hof_00000000000000000000000000000000", inputs: r3.inputs, now: r3.now).refusal, .unknownHandoff)
    }

    /// Corrected behaviour 10: no type that carries the slot, the caller name or number prints them.
    func testTypesRedactPersonalData() {
        let r = HoRig()
        let offer = r.beginParked()
        r.reply(offer, HandoffReply(.ok, handoffID: hoID))
        r.observe(r.targetRec(.offered))
        r.observe(r.sourceRec(.declined))   // a retrieve call (a placement) exists now
        let values: [Any] = [offer, offer.offer(), r.m, r.m.snapshot(), r.source, r.incoming, hoRecord(.target, .offered),
                             HandoffReply(.ok, slot: "705"), HandoffParty(uri: hoParty, name: "Alice", number: "0612345678"),
                             HandoffPlacement(token: 1, account: r.account, dial: "705", party: hoParty),
                             HandoffPark(call: CallID(rawValue: 1), destination: "8705"),
                             HandoffEffect.place(HandoffPlacement(token: 1, account: r.account, dial: "705", party: hoParty)),
                             HandoffPresentation.takeOver(r.incoming), PartyMemo(),
                             HandoffObservation(revision: 1, handoffs: [hoRecord(.target, .offered)])]
        for v in values {
            for text in [String(describing: v), String(reflecting: v)] {
                for secret in ["705", "Alice", "0612345678"] {
                    XCTAssertFalse(text.contains(secret), "\(type(of: v)) shows \(secret): \(text)")
                }
            }
        }
    }

    /// Corrected behaviour 8: the caller name and number are sanitised before offering.
    func testPartyOfOffersTheNameAndTheUserPartSanitised() {
        XCTAssertTrue(HandoffModel.partyOf(hoParty) == ("Alice Martin", "0612345678"))
        XCTAssertTrue(HandoffModel.partyOf("sip:600@pbx") == ("", "600"))
        XCTAssertTrue(HandoffModel.partyOf("<sips:600@pbx;transport=tls>") == ("", "600"))
        XCTAssertTrue(HandoffModel.partyOf("") == ("", ""))
        let dirty = HandoffModel.partyOf("\"Al\u{202E}ice\u{2028}\u{0007}\" <sip:06\u{200B}12\u{2029}@pbx>")
        XCTAssertEqual(dirty.name, "Alice", "Cf, Zl and Cc removed")
        XCTAssertEqual(dirty.number, "0612", "Cf and Zp removed")
        let long = HandoffModel.partyOf("\"\(String(repeating: "é", count: 200))\" <sip:\(String(repeating: "1", count: 100))@pbx>")
        XCTAssertEqual(long.name.unicodeScalars.count, 128)
        XCTAssertEqual(long.number.unicodeScalars.count, 64)
        // The offer posted carries the sanitised values.
        let r = HoRig()
        r.call(1, .active)
        XCTAssertNil(r.begin(party: "\"Bob\u{200E}\u{2028}\" <sip:\u{2029}42@pbx>"))
        r.transfer(1, .succeeded)
        let offer = r.only(r.reconcile(), "offer")
        XCTAssertEqual(offer.offerName, "Bob")
        XCTAssertEqual(offer.offerNumber, "42")
        XCTAssertEqual(r.source.party, "\"Bob\u{200E}\u{2028}\" <sip:\u{2029}42@pbx>", "the party override is the one offered (corrected behaviour 7)")
    }

    /// The iOS background limit: the offer is withdrawn when the platform interrupts a live source handoff.
    func testInterruptionWithdrawsTheOffer() {
        let r = HoRig()
        r.offered()
        let cancel = r.only(r.run(r.m.interrupted().effects), "cancel")
        XCTAssertEqual(cancel.action, .cancel)
        XCTAssertTrue(r.source.interrupted)
        r.reply(cancel, HandoffReply(.ok, state: .cancelled))
        XCTAssertEqual(r.source.retrieve, .noAnswer)
        // Interrupted while the offer is in flight: withdrawn as soon as it is accepted.
        let r2 = HoRig()
        let offer = r2.beginParked()
        XCTAssertEqual(r2.run(r2.m.interrupted().effects).count, 0)
        XCTAssertEqual(r2.only(r2.reply(offer, HandoffReply(.ok, handoffID: hoID)), "cancel").action, .cancel)
        XCTAssertFalse(r2.source.canCancel)
        XCTAssertEqual(HoRig().m.interrupted().refusal, .notCancellable, "nothing live")
        // After an interruption the app no longer knows what the gateway said: an empty slot is the neutral outcome.
        let r3 = HoRig()
        r3.offered()
        let c3 = r3.only(r3.run(r3.m.interrupted().effects), "cancel")
        r3.reply(c3, HandoffReply(.rejected))   // the record had already left the listing
        let id = r3.source.retrieveCall!
        r3.call(id.rawValue, .active)
        r3.advance(1)
        r3.call(id.rawValue, .ended)
        r3.reconcile()
        XCTAssertEqual(r3.source.failure, .takenOrEnded)
    }
}
