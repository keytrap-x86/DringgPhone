import DringgKit
import Foundation

/// Per-row actions of the multi-call list (MAC-007). Only operations the core supports exist: there is no
/// transfer and no conference/merge.
public enum CallRowAction: Hashable, Sendable { case answer, decline, switchTo, hold, hangUp, dismiss }

/// One call as the Calls tab shows it. Pure mapping from `AppState` (tested).
public struct CallRowPresentation: Equatable, Sendable, Identifiable {
    public let id: CallID
    public let remoteName: String
    public let state: StatePresentation
    public let showsDuration: Bool
    /// Display order, left to right; hang up / decline last.
    public let actions: [CallRowAction]
    /// The action to emphasise, if any.
    public let prominent: CallRowAction?
    /// This call is connected to the speaker and microphone.
    public let onSpeaker: Bool
}

public enum CallListPresentation {
    /// All calls in creation order, at most `Engine.maxCalls` live ones plus ended ones awaiting dismissal.
    public static func rows(_ s: AppState) -> [CallRowPresentation] {
        let nothingOnSpeaker = !s.hasCallOnSpeaker
        return s.callList.map { c in
            let onSpeaker = s.isOnSpeaker(c)
            let actions = actions(for: c, audioFocus: s.audioFocus)
            // With nothing on the speaker (the focused call ended or was put on hold) the user must choose: Switch leads.
            let prominent: CallRowAction? = c.state == .incoming ? .answer
                : (actions.contains(.switchTo) && nothingOnSpeaker ? .switchTo : nil)
            return CallRowPresentation(id: c.id, remoteName: RemoteParty.name(from: c.remoteURI),
                                       state: state(for: c, audioFocus: s.audioFocus), showsDuration: showsDuration(c),
                                       actions: actions, prominent: prominent, onSpeaker: onSpeaker)
        }
    }

    /// Row actions per call, given which call holds the audio focus.
    ///
    /// - incoming (call waiting): Answer, Decline. Answering holds the others (core policy), nothing is held beforehand.
    /// - active, media ACTIVE and focused: Hold, Hang up.
    /// - active, media ACTIVE, not focused (automatic hold refused): Switch, Hold, Hang up.
    /// - local hold: Switch, Hang up. Held by the remote: Switch unless it is the focused call.
    /// - dialling, ringing, connecting, media without audio: Hang up. Ended: Dismiss.
    public static func actions(for c: CallInfo, audioFocus: CallID?) -> [CallRowAction] {
        let focused = audioFocus == c.id
        switch c.state {
        case .incoming: return [.answer, .decline]
        case .ended: return [.dismiss]
        case .dialing, .ringing, .connecting: return [.hangUp]
        case .active:
            switch c.mediaState {
            case .active: return focused ? [.hold, .hangUp] : [.switchTo, .hold, .hangUp]
            case .localHold: return [.switchTo, .hangUp]
            case .remoteHold: return focused ? [.hangUp] : [.switchTo, .hangUp]
            default: return [.hangUp]
            }
        case .idle, .unknown: return []
        }
    }

    /// The badge. An ACTIVE call that is not the focused one says so, because its party hears silence.
    public static func state(for c: CallInfo, audioFocus: CallID?) -> StatePresentation {
        if c.state == .active, c.mediaState == .active, audioFocus != c.id, !c.isLocallyHeld {
            return StatePresentation(color: DGColor.stateWarn, icon: .symbol("speaker.slash.fill"),
                                     text: "Active (not on speaker)",
                                     detail: "This call is still connected but not linked to your speaker and microphone, so the other party hears silence. Switch to it or hold it.")
        }
        return CallPresentation.make(c.presentationInput)
    }

    static func showsDuration(_ c: CallInfo) -> Bool {
        switch c.state {
        case .connecting, .active: true
        case .ended: c.wasConnected
        default: false
        }
    }

    /// Hint above the list when connected calls exist but none is on the speaker.
    public static func nothingOnSpeakerHint(_ s: AppState) -> String? {
        let connected = s.liveCalls.filter { $0.state == .active }
        guard !connected.isEmpty, !s.hasCallOnSpeaker else { return nil }
        return connected.count == 1 ? "This call is not on the speaker. Switch to it to talk."
            : "No call is on the speaker. Switch to the call you want to talk to."
    }

    /// The call shown as the expanded card: the focused call unless the user put it on hold, or the only call while it
    /// is not connected yet or already over. Held calls and unfocused ACTIVE calls are always rows, so "Switch to this
    /// call" is visible; nil when the user must choose.
    public static func expandedCallID(_ s: AppState) -> CallID? {
        if let c = s.audioFocusCall, c.state != .incoming, c.mediaState != .localHold { return c.id }
        let candidates = s.callList.filter { $0.state != .incoming }
        guard candidates.count == 1, let c = candidates.first else { return nil }
        if c.state == .active, c.mediaState == .localHold || c.mediaState == .active { return nil }
        return c.id
    }
}
