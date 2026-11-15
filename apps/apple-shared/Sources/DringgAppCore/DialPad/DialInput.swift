import DringgKit
import Foundation

/// Pure input handling for the dial field and pad.
public enum DialInput {
    /// The 12 keys in spec order with their letters (ITU E.161).
    public static let keys: [(digit: Character, letters: String)] = [
        ("1", ""), ("2", "ABC"), ("3", "DEF"), ("4", "GHI"), ("5", "JKL"), ("6", "MNO"),
        ("7", "PQRS"), ("8", "TUV"), ("9", "WXYZ"), ("*", ""), ("0", "+"), ("#", "")]

    /// DTMF-capable characters.
    public static let dtmfCharacters: Set<Character> = Set("0123456789*#")

    /// Accessible name: digit plus letters ("2, A B C").
    public static func accessibilityLabel(digit: Character, letters: String) -> String {
        let name: String = digit == "*" ? L("star") : (digit == "#" ? L("pound") : String(digit))
        return letters.isEmpty || digit == "0" ? name : "\(name), \(letters.map(String.init).joined(separator: " "))"
    }

    /// The destination handed to the core: whitespace trimmed, nothing else changed (the core validates).
    public static func destination(from text: String) -> String { text.trimmed }

    /// Sanitises PASTED text: removes control characters (CR/LF/tab), trims, and strips visual separators from
    /// telephone-style numbers ("(555) 123-4567" -> "5551234567"). SIP URIs and anything else are kept as typed.
    public static func sanitisePaste(_ s: String) -> String {
        let noControls = String(s.unicodeScalars.filter { !CharacterSet.controlCharacters.contains($0) })
        let t = noControls.trimmed
        let phoneChars = CharacterSet(charactersIn: "0123456789+*#-().\u{00A0} ")
        let looksLikeNumber = !t.isEmpty && t.unicodeScalars.allSatisfy { phoneChars.contains($0) }
            && t.contains(where: \.isNumber)
        guard looksLikeNumber else { return t }
        return String(t.filter { "0123456789+*#".contains($0) })
    }

    /// A text change that inserts several characters at once is a paste (typing adds one at a time).
    public static func sanitiseChange(old: String, new: String) -> String {
        new.count - old.count > 1 ? sanitisePaste(new) : new
    }

    /// The call that pad keys should send DTMF to, if any: the audio-focus call, connected, media ACTIVE (the core
    /// refuses tones otherwise), not on hold. Callers pass `AppState.audioFocusCall`, never another call.
    public static func dtmfTarget(_ focused: CallInfo?) -> CallID? {
        guard let c = focused, c.state == .active, c.mediaState == .active, !c.isLocallyHeld else { return nil }
        return c.id
    }

    /// Why the Call button is disabled, nil when a call can be placed.
    public static func callDisabledReason(engine: EngineStatus, hasAccounts: Bool, hasRegistered: Bool,
                                          text: String, placing: Bool, liveCalls: Int = 0) -> String? {
        switch engine {
        case .starting: return L("The phone engine is starting.")
        case .failed: return L("The phone engine failed to start.")
        case .stopped: return L("The phone engine is stopped.")
        case .running: break
        }
        if !hasAccounts { return L("Add an account first.") }
        if !hasRegistered { return L("No account is registered.") }
        if liveCalls >= Engine.maxCalls { return L("Maximum of \(Int(Engine.maxCalls)) calls reached. End a call first.") }
        if destination(from: text).isEmpty { return L("Enter a number or address.") }
        if placing { return L("Calling\u{2026}") }
        return nil
    }
}
