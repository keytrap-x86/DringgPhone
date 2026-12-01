import DringgAppCore
import DringgKit
import Foundation
import os

/// The CallKit contract of the app (mobile-lifecycle.md 1.1). Every call goes through CallKit: the app's own buttons request
/// CallKit transactions (`startCall`, `answer`, `end`, `setHeld`, `setMuted`, `playDTMF`), CallKit performs them through
/// `perform(_:respond:)`, and only then is the engine asked, through the shared store's intents. The system call UI (lock
/// screen, green pill, Bluetooth buttons) and the app's UI therefore always agree.
///
/// Rules:
/// - outgoing: `CXStartCallAction` -> audio session configured (not activated) -> `placeCall` -> fulfil; then
///   `startedConnecting` (dialling/ringing/connecting) and `connected` (ACTIVE) from the core's call states;
/// - incoming: a ringing core call is reported once (`reportNewIncomingCall`); if CallKit refuses it (Do Not Disturb, blocked,
///   too many calls...) the call is rejected in the core with `CallKitRules.rejectStatus`; answer/decline are CallKit actions;
/// - the core ended a call -> `reportCall(endedAt:reason:)` with `CallKitRules.endedReason`, unless the end came from
///   CallKit itself (an end action was requested or performed: CallKit already knows);
/// - hold: the core holds other calls by itself when one takes the audio focus and never resumes anything. CallKit's held state
///   follows the core: when they differ, the coordinator requests a `CXSetHeldCallAction` that it then fulfils WITHOUT asking the
///   engine (the core already is in that state). It never resumes or holds a call the core did not;
/// - `didActivate`/`didDeactivate` -> `Engine.setAudioSessionActive(true/false)` (through `CallAudioHandling`), whatever the
///   call state (the core waits for the session when audio is needed earlier and opens the device when it is needed later);
/// - provider reset -> every live call is hung up, the mapping cleared, the session reported inactive;
/// - a timed-out start/answer action ends the core call (CallKit has given up on it);
/// - push (PUSH-002, ADR 0014): every VoIP push is reported to CallKit synchronously (`handlePush`), with the gateway's call
///   token as UUID; the INVITE carrying that token is bound to it instead of being reported again; answer/decline given
///   before the INVITE are remembered; the timing rules are `PushCallMachine`'s (apple-shared, unit-tested there).
@MainActor
public final class CallKitCoordinator {
    struct Entry {
        let uuid: UUID
        let outgoing: Bool
        var callID: CallID?
        var reportedConnecting = false
        var reportedConnected = false
        /// The end came through CallKit (an end action was requested/performed, or CallKit gave up on the call).
        var endedByCallKit = false
        var incomingReportPending = false
        /// What CallKit believes about hold (changed only by performed held actions).
        var callKitHeld = false
        /// A held action requested by the app and not yet performed.
        var heldRequestInFlight: Bool?
        /// A held action the coordinator requested only to make CallKit follow the core: performed without the engine.
        var syncHeldRequest: Bool?
        /// A user hold/resume was performed; the core's media event has not confirmed it yet (no sync meanwhile).
        var awaitingMedia: Bool?
        var awaitingSince = Date.distantPast
        /// The store has shown this call at least once (its events may arrive after `makeCall` returned).
        var seenInStore = false
        /// What CallKit shows for a call whose dialled string is not its party ("Move to device" retrieve and takeover
        /// calls dial the park slot, a pickup dials code + extension): the original party. nil: built from the call.
        var display: CallDisplayUpdate?
    }

    private struct PendingStart {
        let account: AccountID
        let destination: String
        let continuation: CheckedContinuation<Result<CallID, PresentableError>, Never>
    }

    private let provider: any CallProviding
    private let controller: any CallControlling
    private let intents: any CallIntentHandling
    private let audio: any CallAudioHandling
    private let makeUUID: () -> UUID
    private let now: () -> Date
    /// How long a performed hold/resume waits for the core's media event before CallKit is synced to the core again.
    let mediaConfirmationTimeout: TimeInterval
    private var entries: [UUID: Entry] = [:]
    private var uuidByCall: [CallID: UUID] = [:]
    private var pendingStarts: [UUID: PendingStart] = [:]
    /// Core calls CallKit must never be told about (it refused them, or they were left behind by a provider reset).
    private var notReported: Set<CallID> = []
    private var running: [UUID: Task<Void, Never>] = [:]
    /// Push <-> INVITE matching (pure rules in apple-shared).
    public private(set) var push: PushCallMachine
    private let schedule: @MainActor (TimeInterval, @escaping @MainActor () -> Void) -> Void
    /// Asked to make sure the engine runs and the gateway account registers now (a push announced a call).
    public var onPushNeedsEngine: (@MainActor () -> Void)?
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "callkit")

    /// Machine-readable trace of what was reported to and performed by CallKit (the autopilot writes it out).
    public var onTrace: ((String) -> Void)?
    /// The party the app shows for a call instead of its remote URI (the shared `HandoffCoordinator.partyOf`: retrieve,
    /// takeover and pickup calls). CallKit's handle, caller name and the system Recents entry use it too.
    public var partyOverride: (@MainActor (CallID) -> String?)?

    public init(provider: any CallProviding, controller: any CallControlling, intents: any CallIntentHandling,
                audio: any CallAudioHandling, makeUUID: @escaping () -> UUID = { UUID() },
                now: @escaping () -> Date = { Date() }, mediaConfirmationTimeout: TimeInterval = 10,
                pushMachine: PushCallMachine = PushCallMachine(),
                schedule: @escaping @MainActor (TimeInterval, @escaping @MainActor () -> Void) -> Void = { delay, work in
                    Task { @MainActor in
                        try? await Task.sleep(for: .seconds(delay))
                        work()
                    }
                }) {
        self.provider = provider; self.controller = controller; self.intents = intents; self.audio = audio; self.makeUUID = makeUUID
        self.now = now; self.mediaConfirmationTimeout = mediaConfirmationTimeout
        self.push = pushMachine; self.schedule = schedule
    }

    // MARK: lookups

    public func uuid(for call: CallID) -> UUID? { uuidByCall[call] }
    public func callID(for uuid: UUID) -> CallID? { entries[uuid]?.callID }
    public var knownCallCount: Int { entries.count }
    /// CallKit's held state of `call` as far as the coordinator knows.
    public func callKitHeld(_ call: CallID) -> Bool? { uuidByCall[call].flatMap { entries[$0]?.callKitHeld } }

    // MARK: requests from the app (UI, autopilot)

    /// Places a call through CallKit. Resolves when the start action was performed (or refused).
    ///
    /// `party` (a remote URI) is who the call is really with when `destination` is not (a "Move to device" retrieve or
    /// takeover call dials the park slot, a directed pickup dials code + extension): CallKit's handle (the
    /// `CXStartCallAction`, so also the system Recents entry) and caller name are the party's, never the dialled string.
    public func startCall(account: AccountID, to destination: String, party: String? = nil) async -> Result<CallID, PresentableError> {
        let dest = DialInput.destination(from: destination)
        let uuid = makeUUID()
        var entry = Entry(uuid: uuid, outgoing: true)
        entry.display = party.map(CallDisplayUpdate.make(remoteURI:))
        entries[uuid] = entry
        let handle = entry.display?.handle ?? .make(dest)
        trace("request start")
        return await withCheckedContinuation { (cont: CheckedContinuation<Result<CallID, PresentableError>, Never>) in
            pendingStarts[uuid] = PendingStart(account: account, destination: dest, continuation: cont)
            spawn { [self] in
                if let err = await controller.request(.start(uuid: uuid, handle: handle)) {
                    entries[uuid] = nil
                    trace("request start refused")
                    finishStart(uuid, .failure(PresentableError(title: L("Place call failed"), detail: err)))
                }
            }
        }
    }

    public func answer(_ id: CallID) async -> PresentableError? {
        guard let uuid = uuidByCall[id] else {
            return await intents.answer(id) ? nil : PresentableError(title: L("Answer failed"), detail: L("The call could not be answered."))
        }
        trace("request answer")
        return await requestOrError(.answer(uuid: uuid), title: L("Answer failed"))
    }

    /// Hangs up or declines.
    public func end(_ id: CallID) async -> PresentableError? {
        guard let uuid = uuidByCall[id] else {
            return await intents.hangUp(id) ? nil : PresentableError(title: L("Hang up failed"), detail: L("The call could not be ended."))
        }
        entries[uuid]?.endedByCallKit = true
        trace("request end")
        if let err = await controller.request(.end(uuid: uuid)) {
            // CallKit no longer knows the call (it ended meanwhile): make sure the core ends it, report what is left.
            entries[uuid]?.endedByCallKit = false
            if let c = intents.callState.calls[id], !c.isEnded { _ = await intents.hangUp(id) }
            stateDidChange(intents.callState)
            Self.log.error("end transaction refused: \(err, privacy: .public)")
        }
        return nil
    }

    public func setHeld(_ id: CallID, _ onHold: Bool) async -> PresentableError? {
        guard let uuid = uuidByCall[id] else {
            return await intents.setHeld(id, onHold) ? nil : PresentableError(title: onHold ? L("Hold failed") : L("Resume failed"), detail: L("The call did not accept the request."))
        }
        entries[uuid]?.heldRequestInFlight = onHold
        trace("request held=\(onHold)")
        if let err = await controller.request(.setHeld(uuid: uuid, onHold: onHold)) {
            entries[uuid]?.heldRequestInFlight = nil
            return PresentableError(title: onHold ? L("Hold failed") : L("Resume failed"), detail: err)
        }
        return nil
    }

    public func setMuted(_ id: CallID, _ muted: Bool) async -> PresentableError? {
        guard let uuid = uuidByCall[id] else {
            return await intents.setMuted(id, muted) ? nil : PresentableError(title: muted ? L("Mute failed") : L("Unmute failed"), detail: L("The call did not accept the request."))
        }
        trace("request muted=\(muted)")
        return await requestOrError(.setMuted(uuid: uuid, muted: muted), title: muted ? L("Mute failed") : L("Unmute failed"))
    }

    public func playDTMF(_ digits: String, for id: CallID) async -> PresentableError? {
        guard let uuid = uuidByCall[id] else {
            return await intents.sendDTMF(digits, to: id) ? nil : PresentableError(title: L("Send tone failed"), detail: L("The call did not accept the tone."))
        }
        trace("request dtmf")
        return await requestOrError(.playDTMF(uuid: uuid, digits: digits), title: L("Send tone failed"))
    }

    private func requestOrError(_ action: CallAction, title: String) async -> PresentableError? {
        guard let err = await controller.request(action) else { return nil }
        return PresentableError(title: title, detail: err)
    }

    // MARK: CXProviderDelegate

    /// An action CallKit performs. `respond(true)` fulfils it, `respond(false)` fails it.
    public func perform(_ action: CallAction, respond: @escaping @MainActor (Bool) -> Void) {
        if case .setHeld(let uuid, _) = action { entries[uuid]?.heldRequestInFlight = nil }
        spawn { [self] in
            let ok = await handle(action)
            trace("perform \(Self.name(action)) \(ok ? "fulfilled" : "failed") \(Self.short(action.uuid))")
            respond(ok)
            stateDidChange(intents.callState)
        }
    }

    private func handle(_ action: CallAction) async -> Bool {
        let state = intents.callState
        switch action {
        case .start(let uuid, _):
            guard let p = pendingStarts[uuid] else { return false }
            audio.prepareForCall()
            switch await intents.placeCall(account: p.account, to: p.destination) {
            case .success(let id):
                var e = entries[uuid] ?? Entry(uuid: uuid, outgoing: true)
                e.callID = id
                entries[uuid] = e
                uuidByCall[id] = uuid
                finishStart(uuid, .success(id))
                if e.endedByCallKit { _ = await intents.hangUp(id) }   // CallKit gave up while the call was being placed
                // The name shows while dialling (a start action carries only the handle).
                if let d = e.display { provider.reportCallUpdated(uuid: uuid, update: d) }
                return true
            case .failure(let err):
                entries[uuid] = nil
                finishStart(uuid, .failure(err))
                return false
            }

        case .answer(let uuid):
            if push.isAwaitingInvite(uuid) {
                // Push call without its INVITE yet: fulfilled now (the gateway keeps the caller ringing); the core call is
                // answered the moment it arrives.
                _ = push.userAnswered(uuid)
                audio.prepareForCall()
                trace("answer remembered until the INVITE \(Self.short(uuid))")
                return true
            }
            guard let id = entries[uuid]?.callID, let c = state.calls[id], c.state == .incoming else { return false }
            audio.prepareForCall()
            return await intents.answer(id)

        case .end(let uuid):
            if push.isAwaitingInvite(uuid) {
                _ = push.userEnded(uuid)   // the INVITE, if it still comes, is rejected
                entries[uuid] = nil
                trace("decline remembered until the INVITE \(Self.short(uuid))")
                return true
            }
            guard entries[uuid] != nil else { return true }   // already gone: nothing to refuse
            entries[uuid]?.endedByCallKit = true
            if let id = entries[uuid]?.callID, let c = state.calls[id], !c.isEnded {
                _ = await intents.hangUp(id)   // a failure (the call ended meanwhile) still ends it in CallKit
            }
            return true

        case .setHeld(let uuid, let onHold):
            guard let id = entries[uuid]?.callID, let c = state.calls[id], c.state == .active else { return false }
            if entries[uuid]?.syncHeldRequest == onHold {
                // Requested only so CallKit follows the core: never sent to the engine. If the core moved on meanwhile, the
                // next state change requests the opposite.
                entries[uuid]?.syncHeldRequest = nil
                entries[uuid]?.callKitHeld = onHold
                return true
            }
            if (c.mediaState == .localHold) == onHold {   // the core is already there (automatic hold): do not ask it again
                entries[uuid]?.callKitHeld = onHold
                return true
            }
            let ok = await intents.setHeld(id, onHold)
            if ok {
                entries[uuid]?.callKitHeld = onHold
                entries[uuid]?.awaitingMedia = onHold
                entries[uuid]?.awaitingSince = now()
                // The core may refuse the re-INVITE without a media event: re-check once the wait is over.
                let delay = mediaConfirmationTimeout
                Task { @MainActor [weak self] in
                    try? await Task.sleep(for: .seconds(delay))
                    guard let self else { return }
                    stateDidChange(intents.callState)
                }
            }
            return ok

        case .setMuted(let uuid, let muted):
            guard let id = entries[uuid]?.callID, let c = state.calls[id], !c.isEnded else { return false }
            if c.muteRequested == muted { return true }
            return await intents.setMuted(id, muted)

        case .playDTMF(let uuid, let digits):
            guard let id = entries[uuid]?.callID else { return false }
            return await intents.sendDTMF(digits, to: id)
        }
    }

    public func didActivateAudioSession() {
        trace("audio activated")
        audio.callKitDidActivate()
    }

    public func didDeactivateAudioSession() {
        trace("audio deactivated")
        audio.callKitDidDeactivate()
    }

    /// CallKit dropped every call (for example the CallKit daemon restarted): end them all in the core.
    public func providerDidReset() {
        trace("provider reset")
        let state = intents.callState
        let ids = entries.values.compactMap(\.callID)
        for (uuid, _) in pendingStarts {
            finishStart(uuid, .failure(PresentableError(title: L("Place call failed"), detail: L("The system reset its call list."))))
        }
        entries.removeAll()
        uuidByCall.removeAll()
        push.reset()
        audio.providerDidReset()
        for id in ids {
            notReported.insert(id)
            if let c = state.calls[id], !c.isEnded { spawn { [self] in _ = await intents.hangUp(id) } }
        }
    }

    /// CallKit gave up waiting for an action. A start or answer that did not complete in time ends the core call too.
    public func timedOut(_ action: CallAction) {
        trace("timed out \(Self.name(action))")
        switch action {
        case .start(let uuid, _), .answer(let uuid):
            entries[uuid]?.endedByCallKit = true
            if let id = entries[uuid]?.callID { spawn { [self] in _ = await intents.hangUp(id) } }
        default:
            break
        }
    }

    // MARK: store

    /// Called with every state change of the store (and after every performed action).
    public func stateDidChange(_ s: AppState) {
        for (uuid, e) in entries {
            guard let id = e.callID else { continue }
            if s.calls[id] == nil, !e.seenInStore { continue }   // placed, but its first event is not folded in yet
            entries[uuid]?.seenInStore = true
            guard let c = s.calls[id], !c.isEnded else {
                if e.incomingReportPending { continue }   // reported once CallKit has the call
                finishEnded(uuid, call: s.calls[id])
                continue
            }
            if e.outgoing {
                if [.dialing, .ringing, .connecting, .active].contains(c.state), !e.reportedConnecting {
                    entries[uuid]?.reportedConnecting = true
                    provider.reportOutgoingCallStartedConnecting(uuid: uuid)
                    trace("report startedConnecting")
                }
                if c.state == .active, !e.reportedConnected {
                    entries[uuid]?.reportedConnected = true
                    provider.reportOutgoingCallConnected(uuid: uuid)
                    provider.reportCallUpdated(uuid: uuid, update: display(for: c, entry: e))
                    trace("report connected")
                }
            }
            let held = c.mediaState == .localHold
            var waiting = e.awaitingMedia
            if let w = waiting, w == held || c.state != .active || c.mediaState == .error
                || now().timeIntervalSince(e.awaitingSince) >= mediaConfirmationTimeout { entries[uuid]?.awaitingMedia = nil; waiting = nil }
            if c.state == .active, !e.incomingReportPending, e.heldRequestInFlight == nil, waiting == nil, held != e.callKitHeld {
                entries[uuid]?.heldRequestInFlight = held
                entries[uuid]?.syncHeldRequest = held
                trace("sync held=\(held)")
                spawn { [self] in
                    if let err = await controller.request(.setHeld(uuid: uuid, onHold: held)) {
                        entries[uuid]?.heldRequestInFlight = nil
                        entries[uuid]?.syncHeldRequest = nil
                        Self.log.error("held sync refused: \(err, privacy: .public)")
                    }
                }
            }
        }
        for c in s.callList where c.state == .incoming && uuidByCall[c.id] == nil && !notReported.contains(c.id) {
            execute(push.incomingCall(c.id, token: c.pushToken, now: now()), call: c)
        }
    }

    // MARK: push (PUSH-002)

    /// A VoIP push arrived (PushKit callback, main queue). Reports the call to CallKit BEFORE returning, as Apple requires for
    /// every push; `completion` (PushKit's) runs once CallKit answered. Everything else follows asynchronously.
    public func handlePush(_ payload: PushPayload, completion: @escaping @MainActor () -> Void) {
        execute(push.pushReceived(payload, now: now()), call: nil, pushCompletion: completion)
    }

    private func pushTimeout(_ uuid: UUID) {
        execute(push.timeoutFired(uuid, now: now()), call: nil)
    }

    private func execute(_ commands: [PushCallCommand], call: CallInfo?, pushCompletion: (@MainActor () -> Void)? = nil) {
        var rest = commands[...]
        while let cmd = rest.popFirst() {
            switch cmd {
            case .reportPushCall(let uuid, let name, let handle, let duplicate):
                // An end for the same call right behind the report waits for CallKit's answer to the report.
                var after: [PushCallCommand] = []
                while case .endCallKitCall(let u, _)? = rest.first, u == uuid { after.append(rest.removeFirst()) }
                if !duplicate { entries[uuid] = Entry(uuid: uuid, outgoing: false) }
                let update = CallDisplayUpdate(handle: CallHandle.make(handle.isEmpty ? name : handle),
                                               callerName: handle.isEmpty || handle == name ? nil : name)
                trace("report push call \(Self.short(uuid))\(duplicate ? " (duplicate)" : "")")
                provider.reportNewIncomingCallNow(uuid: uuid, update: update) { [weak self] err in
                    pushCompletion?()
                    guard let self else { return }
                    if let err, err != .callUUIDAlreadyExists {
                        if !duplicate {
                            entries[uuid] = nil
                            execute(push.pushReportFailed(uuid, reason: "\(err)"), call: nil)
                        }
                        trace("push call refused \(err)")
                    } else {
                        trace("push call shown \(Self.short(uuid))")
                    }
                    execute(after, call: nil)
                }
            case .startEngineAndRegister:
                onPushNeedsEngine?()
            case .scheduleTimeout(let uuid, let delay):
                schedule(delay) { [weak self] in self?.pushTimeout(uuid) }
            case .endCallKitCall(let uuid, let reason):
                if let e = entries[uuid], e.callID == nil { entries[uuid] = nil }
                let r: CallEndedReason = switch reason { case .failed: .failed; case .unanswered: .unanswered; case .remoteEnded: .remoteEnded }
                provider.reportCallEnded(uuid: uuid, reason: r)
                trace("report ended \(r) \(Self.short(uuid)) (push call)")
            case .bind(let id, let uuid):
                var e = entries[uuid] ?? Entry(uuid: uuid, outgoing: false)
                e.callID = id
                e.incomingReportPending = false
                entries[uuid] = e
                uuidByCall[id] = uuid
                trace("bound push call \(Self.short(uuid))")
            case .answer(let id):
                spawn { [self] in
                    audio.prepareForCall()
                    if !(await intents.answer(id)) { Self.log.error("answering the push call failed") }
                    stateDidChange(intents.callState)
                }
            case .reject(let id):
                notReported.insert(id)
                spawn { [self] in _ = await intents.hangUp(id) }
            case .reportInvite(let id, let uuid):
                if let c = call ?? intents.callState.calls[id] { reportIncoming(c, uuid: uuid ?? makeUUID()) }
            case .log(let text):
                Self.log.info("\(text, privacy: .public)")
            }
        }
    }

    /// What CallKit shows for `c`: the entry's display override, else the app's party override, else the call itself.
    private func display(for c: CallInfo, entry: Entry?) -> CallDisplayUpdate {
        if let d = entry?.display { return d }
        if let party = partyOverride?(c.id) { return .make(remoteURI: party) }
        return .make(c)
    }

    private func reportIncoming(_ c: CallInfo, uuid: UUID) {
        var e = Entry(uuid: uuid, outgoing: false)
        e.callID = c.id
        e.incomingReportPending = true
        entries[uuid] = e
        uuidByCall[c.id] = uuid
        trace("report incoming \(Self.short(uuid))")
        let update = display(for: c, entry: nil)
        spawn { [self] in
            let err = await provider.reportNewIncomingCall(uuid: uuid, update: update)
            guard entries[uuid] != nil else { return }   // provider reset meanwhile
            entries[uuid]?.incomingReportPending = false
            if let err {
                entries[uuid] = nil
                uuidByCall[c.id] = nil
                notReported.insert(c.id)
                trace("incoming refused \(err)")
                if intents.callState.calls[c.id]?.state == .incoming {
                    _ = await intents.reject(c.id, sipStatus: CallKitRules.rejectStatus(for: err))
                }
                return
            }
            trace("incoming shown")
            stateDidChange(intents.callState)   // it may have ended while CallKit was showing it
        }
    }

    private func finishEnded(_ uuid: UUID, call: CallInfo?) {
        guard let e = entries.removeValue(forKey: uuid) else { return }
        if let id = e.callID { uuidByCall[id] = nil; push.callEnded(id) }
        guard !e.endedByCallKit else { return }
        let reason = call.map(CallKitRules.endedReason(for:)) ?? .remoteEnded
        provider.reportCallEnded(uuid: uuid, reason: reason)
        trace("report ended \(reason) \(Self.short(uuid))")
    }

    private func finishStart(_ uuid: UUID, _ result: Result<CallID, PresentableError>) {
        pendingStarts.removeValue(forKey: uuid)?.continuation.resume(returning: result)
    }

    // MARK: plumbing

    private func spawn(_ work: @escaping @MainActor () async -> Void) {
        let key = UUID()
        running[key] = Task { @MainActor [weak self] in
            await work()
            self?.running[key] = nil
        }
    }

    /// Waits until every task the coordinator started has finished (tests, autopilot).
    public func settle() async {
        while let t = running.values.first { await t.value }
    }

    private func trace(_ s: String) {
        Self.log.info("\(s, privacy: .public)")
        onTrace?(s)
    }

    static func short(_ u: UUID) -> String { String(u.uuidString.prefix(8)) }

    static func name(_ a: CallAction) -> String {
        switch a {
        case .start: "start"
        case .answer: "answer"
        case .end: "end"
        case .setHeld(_, let h): "held=\(h)"
        case .setMuted(_, let m): "muted=\(m)"
        case .playDTMF: "dtmf"
        }
    }
}
