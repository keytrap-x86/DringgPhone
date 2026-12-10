import DringgKit
import Foundation

/// Pure event reducer. No clocks (`now` is injected), no engine, no I/O.
///
/// Tolerances (tested):
/// - events for ids not yet known create the entry (events may precede `addAccount`/`makeCall` returning);
/// - duplicate events are idempotent;
/// - once a call is ENDED, further events for it are ignored; once it is dismissed its id is tombstoned (bounded, see
///   `AppState.retiredCalls`) so a late or duplicate event cannot re-create the card;
/// - a transfer still in flight when the call ENDS has an unknown outcome (RFC 3515, dringg.h `dg_call_transfer`): the
///   peer may have completed it, so it is never shown as failed (`TransferProgress.Phase.outcomeUnknown`);
/// - unknown enum values are stored as-is; an unknown direction or empty URI never overwrites a known value;
/// - DTMF and unknown event types do not change state;
/// - transfer events are folded per call (forward-only, see `.callTransfer`); `.historyChanged` bumps `historyRevision`;
/// - `.audioState` is folded into `AppState.audio` (unknown values change nothing);
/// - the audio focus is derived here (see `AppState.audioFocus`); `.audioDevicesChanged` bumps `audioDevicesRevision`.
public func reduce(_ state: AppState, _ event: Event, now: Date) -> AppState {
    var s = state
    switch event {
    case .registration(let id, let reg, let status, let reason):
        guard !s.removedAccounts.contains(id) else { return state }
        var a = s.accounts[id] ?? AccountState(id: id)
        a.registration = reg
        a.lastSIPStatus = status
        a.lastReason = reason
        s.accounts[id] = a

    case .callState(let id, let account, let cs, let direction, let uri, let status, let reason, let pushToken):
        guard !s.isRetired(id) else { return state }
        var c = s.calls[id] ?? newCall(id, &s)
        if c.isEnded { return state }
        let priorState = c.state
        c.accountID = account
        c.state = cs
        if case .unknown = direction {} else { c.direction = direction }
        if !uri.isEmpty { c.remoteURI = uri }
        c.sipStatus = status
        c.reason = reason
        if let pushToken { c.pushToken = pushToken }
        if cs == .active, c.startTime == nil { c.startTime = now }
        if cs == .ended {
            c.endTime = now; if s.audioFocus == id { s.audioFocus = nil }
            // The core sends no transfer event after ENDED. A transfer that never reached a final state (FAILED is
            // delivered right before ENDED when the core knows it failed) has an unknown outcome, never a failure.
            if var t = c.transfer, t.isInProgress {
                t.phase = .outcomeUnknown
                t.failureDismissed = false
                c.transfer = t
            }
            s.retire(id)
        }
        s.calls[id] = c
        // Missed: a ringing incoming call that ended before the user answered or declined it.
        if cs == .ended, priorState == .incoming, c.direction == .incoming, !c.userHandled, c.startTime == nil,
           !s.missedCalls.contains(where: { $0.id == id }) {
            s.missedCalls.append(MissedCall(id: id, accountID: c.accountID, remoteURI: c.remoteURI, time: now))
            if s.missedCalls.count > AppState.missedCallLimit { s.missedCalls.removeFirst(s.missedCalls.count - AppState.missedCallLimit) }
        }

    case .callMedia(let id, let media, let srtp, let codec):
        guard !s.isRetired(id) else { return state }
        var c = s.calls[id] ?? newCall(id, &s)
        if c.isEnded { return state }
        let priorMedia = c.mediaState
        c.mediaState = media
        c.srtpActive = srtp
        if !codec.isEmpty { c.codec = codec }
        if media == .localHold { c.holdRequested = true } else if media == .active { c.holdRequested = false }
        s.calls[id] = c
        // Audio focus (core policy): media becoming ACTIVE from nothing or from local hold = answered, resumed or a
        // dialled call whose media started. A remote resume or a repeated ACTIVE does not move it. Another call that
        // stays ACTIVE (its automatic hold was refused) simply stops being the focused one.
        if media == .active, priorMedia == .none || priorMedia == .localHold { s.audioFocus = id }

    case .audioDevicesChanged:
        s.audioDevicesRevision += 1

    case .callTransfer(_, let id, let transferState, let status, let reason):
        // States only move forward (ACCEPTED may be skipped, PROGRESS repeats); SUCCEEDED is final; FAILED is final
        // until the user starts a new transfer (REQUESTED). Nothing counts after the call ended.
        guard let phase = TransferProgress.Phase(transferState), !s.isRetired(id) else { return state }
        var c = s.calls[id] ?? newCall(id, &s)
        if c.isEnded { return state }
        if let cur = c.transfer {
            switch cur.phase {
            case .succeeded, .outcomeUnknown: return state
            case .failed: guard phase == .requested else { return state }
            default: guard phase >= cur.phase else { return state }
            }
        }
        c.transfer = TransferProgress(phase: phase, sipStatus: status, reason: reason)
        s.calls[id] = c

    case .historyChanged:
        s.historyRevision += 1

    case .audioState(let audioState, let reason):
        // Closed and "never reported" are the same (.idle). .none and values from a newer core change nothing.
        switch audioState {
        case .opening: s.audio = .opening
        case .open: s.audio = .open
        case .failed: s.audio = .failed(reason: reason ?? "")
        case .closed: s.audio = .idle
        case .waitingForSession: s.audio = .waitingForSession
        case .none, .unknown: return state
        }
    case .dtmf, .presence, .callRecording, .unknown:
        return state
    }
    return s
}

private func newCall(_ id: CallID, _ s: inout AppState) -> CallInfo {
    defer { s.nextSequence += 1 }
    return CallInfo(id: id, accountID: nil, direction: .unknown(-1), remoteURI: "", state: .idle, mediaState: .none,
                    codec: "", srtpActive: false, holdRequested: false, muteRequested: false, startTime: nil,
                    endTime: nil, sipStatus: 0, reason: "", sequence: s.nextSequence)
}

// MARK: user-requested flags and bookkeeping (not events)

extension AppState {
    /// Records the config of an account after `addAccount` returned its id.
    public mutating func accountAdded(_ id: AccountID, config: AccountSummary) {
        removedAccounts.remove(id)
        var a = accounts[id] ?? AccountState(id: id)
        a.config = config
        accounts[id] = a
    }

    public mutating func accountRemoved(_ id: AccountID) {
        accounts[id] = nil
        removedAccounts.insert(id)
    }

    /// Inserts or replaces a profile, keeping its position.
    public mutating func profileUpserted(_ p: AccountProfile) {
        if let i = profiles.firstIndex(where: { $0.id == p.id }) { profiles[i] = p } else { profiles.append(p) }
    }
    public mutating func profileRemoved(_ id: UUID) { profiles.removeAll { $0.id == id } }

    public mutating func setNetwork(_ status: NetworkStatus) { network = status }
    public mutating func setHoldRequested(_ id: CallID, _ on: Bool) { calls[id]?.holdRequested = on }
    public mutating func setMuteRequested(_ id: CallID, _ on: Bool) { calls[id]?.muteRequested = on }
    /// The user answered or declined this ringing call (the engine call SUCCEEDED): its end is not a missed call. The
    /// core's ENDED can be folded in before the intent returns to the main actor; a missed entry it created is retracted.
    public mutating func markUserHandled(_ id: CallID) {
        calls[id]?.userHandled = true
        missedCalls.removeAll { $0.id == id }
    }
    /// A new engine starts counting call ids again: forget the tombstones.
    public mutating func engineRestarted() { retiredCalls.removeAll() }
    public mutating func clearMissedCalls() { missedCalls.removeAll() }
    /// The user asked the core to move the focus to this live call (`setHold(false)` succeeded).
    public mutating func setAudioFocus(_ id: CallID) { if let c = calls[id], !c.isEnded { audioFocus = id } }
    /// Removes an ended call's card and tombstones its id.
    public mutating func dismissCall(_ id: CallID) {
        if calls[id]?.isEnded == true { calls[id] = nil; retire(id) }
    }
    /// The user dismissed the "Transfer failed" / "Transfer outcome unknown" message of this call.
    public mutating func dismissTransferFailure(_ id: CallID) {
        if let p = calls[id]?.transfer?.phase, p == .failed || p == .outcomeUnknown { calls[id]?.transfer?.failureDismissed = true }
    }

    func isRetired(_ id: CallID) -> Bool { retiredCalls.contains(id) }
    /// Call ids are never reused within one engine lifetime; remember the last `retiredCallLimit` ended/dismissed ones.
    mutating func retire(_ id: CallID) {
        guard !retiredCalls.contains(id) else { return }
        retiredCalls.append(id)
        if retiredCalls.count > Self.retiredCallLimit { retiredCalls.removeFirst(retiredCalls.count - Self.retiredCallLimit) }
    }
}
