import Foundation

/// Turns untrusted remote strings (SIP display names and URIs) into text that is safe to show in a system
/// notification. Notification text is plain text, never markup; this removes what could still mislead or
/// disrupt the layout: control characters, bidirectional overrides (spoofing), zero-width and other
/// format characters, line/paragraph separators, private-use and surrogate code points, runaway combining marks
/// and unbounded length.
public enum NotificationText {
    public static let maxCharacters = 64
    /// Upper bound on scalars examined, so a pathological string cannot cost much.
    static let maxScalars = 256
    static let maxCombiningMarks = 2
    public static var unknownCaller: String { L("Unknown caller") }

    public static func sanitize(_ raw: String, maxCharacters: Int = NotificationText.maxCharacters) -> String {
        var out = String.UnicodeScalarView()
        var marks = 0
        var lastWasSpace = true   // swallows leading whitespace
        for scalar in raw.unicodeScalars.prefix(maxScalars) {
            switch scalar.properties.generalCategory {
            case .control:
                // tab, newline, etc. read as a space; every other control character is dropped
                if scalar == "\t" || scalar == "\n" || scalar == "\r" { if !lastWasSpace { out.append(" "); lastWasSpace = true } }
            case .format, .lineSeparator, .paragraphSeparator, .surrogate, .privateUse, .unassigned:
                continue
            case .spaceSeparator:
                if !lastWasSpace { out.append(" "); lastWasSpace = true }
            case .nonspacingMark, .spacingMark, .enclosingMark:
                marks += 1
                if marks <= maxCombiningMarks { out.append(scalar) }
            default:
                marks = 0; lastWasSpace = false; out.append(scalar)
            }
        }
        var text = String(out).trimmingCharacters(in: .whitespaces)
        if text.count > maxCharacters { text = String(text.prefix(maxCharacters)).trimmingCharacters(in: .whitespaces) + "\u{2026}" }
        return text
    }

    /// Caller name for a notification title: the display name or user part of the remote URI, sanitised.
    public static func callerName(fromRemoteURI uri: String) -> String {
        let pre = sanitizeKeepingStructure(uri)
        guard !pre.trimmingCharacters(in: .whitespaces).isEmpty else { return unknownCaller }
        let s = sanitize(RemoteParty.name(from: pre))
        return s.isEmpty ? unknownCaller : s
    }

    /// Removes only the characters that must never reach the parser or the screen, before URI parsing.
    private static func sanitizeKeepingStructure(_ raw: String) -> String {
        String(String.UnicodeScalarView(raw.unicodeScalars.prefix(1024).compactMap { s -> Unicode.Scalar? in
            if s == "\t" || s == "\n" || s == "\r" { return " " }
            return s
        }.filter { s in
            switch s.properties.generalCategory {
            case .control: false
            case .format, .lineSeparator, .paragraphSeparator, .surrogate, .privateUse, .unassigned: false
            default: true
            }
        }))
    }
}

/// The title of an account as shown anywhere: its display name, else "user@domain". Sanitised once here, so no view has
/// to remember to (a display name can be imported or pasted and must not carry control or bidi characters).
public enum AccountTitle {
    public static let maxCharacters = 120

    public static func make(displayName: String?, username: String, domain: String) -> String {
        if let name = displayName {
            let s = NotificationText.sanitize(name, maxCharacters: maxCharacters)
            if !s.isEmpty { return s }
        }
        return NotificationText.sanitize("\(username)@\(domain)", maxCharacters: maxCharacters)
    }
}
