//! Pure input handling for the dial field and pad. Ported from `DialInput.swift`.

use crate::domain::*;
use crate::engine::MAX_CALLS;
use crate::state::EngineStatus;

/// The 12 keys in spec order with their letters (ITU E.161).
pub const KEYS: [(char, &str); 12] = [
    ('1', ""), ('2', "ABC"), ('3', "DEF"), ('4', "GHI"), ('5', "JKL"), ('6', "MNO"),
    ('7', "PQRS"), ('8', "TUV"), ('9', "WXYZ"), ('*', ""), ('0', "+"), ('#', ""),
];

/// DTMF-capable characters.
pub fn is_dtmf_character(c: char) -> bool {
    matches!(c, '0'..='9' | '*' | '#')
}

/// Accessible name: digit plus letters ("2, A B C").
pub fn accessibility_label(digit: char, letters: &str) -> String {
    let name = match digit {
        '*' => "star".to_string(),
        '#' => "pound".to_string(),
        d => d.to_string(),
    };
    if letters.is_empty() || digit == '0' {
        name
    } else {
        let spaced: Vec<String> = letters.chars().map(|c| c.to_string()).collect();
        format!("{name}, {}", spaced.join(" "))
    }
}

/// The destination handed to the core: whitespace trimmed, nothing else changed (the core validates).
pub fn destination(text: &str) -> String {
    text.trim().to_string()
}

/// Sanitises PASTED text: removes control characters (CR/LF/tab), trims, and strips visual separators from
/// telephone-style numbers ("(555) 123-4567" -> "5551234567"). SIP URIs and anything else are kept as typed.
pub fn sanitise_paste(s: &str) -> String {
    let no_controls: String = s.chars().filter(|c| !c.is_control()).collect();
    let t = no_controls.trim();
    let looks_like_number = !t.is_empty()
        && t.chars().all(|c| matches!(c, '0'..='9' | '+' | '*' | '#' | '-' | '(' | ')' | '.' | '\u{00A0}' | ' '))
        && t.chars().any(|c| c.is_numeric());
    if !looks_like_number {
        return t.to_string();
    }
    t.chars().filter(|c| matches!(c, '0'..='9' | '+' | '*' | '#')).collect()
}

/// A text change that inserts several characters at once is a paste (typing adds one at a time).
pub fn sanitise_change(old: &str, new: &str) -> String {
    if new.chars().count() > old.chars().count() + 1 {
        sanitise_paste(new)
    } else {
        new.to_string()
    }
}

/// The call that pad keys should send DTMF to, if any: the audio-focus call, connected, media ACTIVE (the core refuses
/// tones otherwise), not on hold. Callers pass `AppState::audio_focus_call`, never another call.
pub fn dtmf_target(focused: Option<&CallInfo>) -> Option<CallId> {
    let c = focused?;
    (c.state == CallState::Active && c.media == MediaState::Active && !c.is_locally_held()).then_some(c.id)
}

/// Why the Call button is disabled, `None` when a call can be placed.
pub fn call_disabled_reason(
    engine: &EngineStatus,
    has_accounts: bool,
    has_registered: bool,
    text: &str,
    placing: bool,
    live_calls: usize,
) -> Option<String> {
    match engine {
        EngineStatus::Starting => return Some("The phone engine is starting.".into()),
        EngineStatus::Failed(_) => return Some("The phone engine failed to start.".into()),
        EngineStatus::Stopped => return Some("The phone engine is stopped.".into()),
        EngineStatus::Running => {}
    }
    if !has_accounts {
        return Some("Add an account first.".into());
    }
    if !has_registered {
        return Some("No account is registered.".into());
    }
    if live_calls >= MAX_CALLS {
        return Some(format!("Maximum of {MAX_CALLS} calls reached. End a call first."));
    }
    if destination(text).is_empty() {
        return Some("Enter a number or address.".into());
    }
    if placing {
        return Some("Calling\u{2026}".into());
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::presentation::call_card::tests::call;

    // From DialAndCallCardTests.DialInputTests.testDestinationOnlyTrims.
    #[test]
    fn destination_only_trims() {
        assert_eq!(destination("  600 \n"), "600");
        assert_eq!(destination("sip:a b@x"), "sip:a b@x", "inner content untouched: the core validates");
        assert_eq!(destination("(555) 12"), "(555) 12");
    }

    #[test]
    fn paste_sanitising() {
        assert_eq!(sanitise_paste(" (555) 123-4567\n"), "5551234567");
        assert_eq!(sanitise_paste("+49 30 1234.5678"), "+493012345678");
        assert_eq!(sanitise_paste("sip:alice@example.com\r\n"), "sip:alice@example.com");
        assert_eq!(sanitise_paste("sip:a@x\r\nInjected: header"), "sip:a@xInjected: header", "CR/LF removed");
        assert_eq!(sanitise_paste("alice@example.com"), "alice@example.com");
        assert_eq!(sanitise_paste("   "), "");
        assert_eq!(sanitise_paste("---"), "---", "no digit: not a number, kept as typed");
    }

    #[test]
    fn only_multi_character_changes_are_sanitised() {
        assert_eq!(sanitise_change("55", "555"), "555");
        assert_eq!(sanitise_change("", "(555) 1"), "5551");
        assert_eq!(sanitise_change("5", "5 "), "5 ", "typing is never rewritten");
    }

    #[test]
    fn keys_and_labels() {
        let digits: String = KEYS.iter().map(|k| k.0).collect();
        assert_eq!(digits, "123456789*0#");
        assert_eq!(KEYS[1].1, "ABC");
        assert_eq!(accessibility_label('2', "ABC"), "2, A B C");
        assert_eq!(accessibility_label('*', ""), "star");
        assert_eq!(accessibility_label('#', ""), "pound");
        assert_eq!(accessibility_label('0', "+"), "0");
        assert!(is_dtmf_character('#') && is_dtmf_character('0') && !is_dtmf_character('+') && !is_dtmf_character('a'));
    }

    #[test]
    fn dtmf_target_only_for_connected_unheld_call() {
        let a = |st, m| CallInfo { media: m, ..call(st) };
        assert!(dtmf_target(Some(&a(CallState::Active, MediaState::Active))).is_some());
        assert_eq!(dtmf_target(Some(&a(CallState::Active, MediaState::Inactive))), None, "the core refuses tones until media is ACTIVE");
        assert_eq!(dtmf_target(None), None);
        for st in [CallState::Dialing, CallState::Ringing, CallState::Ended] {
            assert_eq!(dtmf_target(Some(&a(st, MediaState::Inactive))), None);
        }
        assert_eq!(dtmf_target(Some(&a(CallState::Active, MediaState::LocalHold))), None);
        assert_eq!(dtmf_target(Some(&a(CallState::Active, MediaState::RemoteHold))), None);
        let held = CallInfo { hold_requested: true, ..a(CallState::Active, MediaState::Active) };
        assert_eq!(dtmf_target(Some(&held)), None, "hold requested but not yet reported: no tones");
    }

    #[test]
    fn disabled_reasons() {
        let r = |e: &EngineStatus, accounts, reg, text: &str, placing| call_disabled_reason(e, accounts, reg, text, placing, 0);
        let run = EngineStatus::Running;
        assert_eq!(r(&run, true, true, "600", false), None);
        assert_eq!(r(&run, false, false, "600", false).as_deref(), Some("Add an account first."));
        assert_eq!(r(&run, true, false, "600", false).as_deref(), Some("No account is registered."));
        assert_eq!(r(&run, true, true, "  ", false).as_deref(), Some("Enter a number or address."));
        assert!(r(&EngineStatus::Starting, true, true, "6", false).is_some());
        assert!(r(&EngineStatus::Stopped, true, true, "6", false).is_some());
        assert!(r(&EngineStatus::Failed(PresentableError::new("t", "d")), true, true, "6", false).is_some());
        assert!(r(&run, true, true, "6", true).is_some());
        assert_eq!(call_disabled_reason(&run, true, true, "6", false, 3), None);
        assert_eq!(call_disabled_reason(&run, true, true, "6", false, 4).as_deref(), Some("Maximum of 4 calls reached. End a call first."));
    }
}
