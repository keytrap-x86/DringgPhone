//! Untrusted remote strings (SIP display names and URIs) into text that is safe to show. Ported from
//! `NotificationText.swift`, `RemoteParty` and `DurationFormat`.
//!
//! The standard library has no Unicode general-category tables, so the categories the Swift code drops are covered by
//! explicit ranges: Cc (control), Cf (format, incl. bidi controls, zero-width), Zl/Zp, private use, and noncharacters.
//! Unassigned code points that are not noncharacters are NOT detected (the Swift version drops them); this cannot
//! make text misleading, only slightly less clean.

use crate::i18n::{t, Msg};

pub const MAX_CHARACTERS: usize = 64;
/// Upper bound on scalars examined, so a pathological string cannot cost much.
const MAX_SCALARS: usize = 256;
const MAX_COMBINING_MARKS: usize = 2;
/// "Unknown caller" in the active language.
pub fn unknown_caller() -> String {
    t(Msg::UnknownCaller)
}

fn is_format(c: char) -> bool {
    matches!(c as u32,
        0x00AD | 0x0600..=0x0605 | 0x061C | 0x06DD | 0x070F | 0x0890..=0x0891 | 0x08E2 | 0x180E
        | 0x200B..=0x200F | 0x202A..=0x202E | 0x2060..=0x2064 | 0x2066..=0x206F | 0xFEFF
        | 0xFFF9..=0xFFFB | 0x110BD | 0x110CD | 0x13430..=0x1343F | 0x1BCA0..=0x1BCA3 | 0x1D173..=0x1D17A
        | 0xE0001 | 0xE0020..=0xE007F)
}

fn is_separator_line_or_para(c: char) -> bool {
    matches!(c as u32, 0x2028 | 0x2029)
}

fn is_private_or_noncharacter(c: char) -> bool {
    let v = c as u32;
    matches!(v, 0xE000..=0xF8FF | 0xF0000..=0xFFFFD | 0x100000..=0x10FFFD | 0xFDD0..=0xFDEF) || (v & 0xFFFE) == 0xFFFE
}

fn is_combining_mark(c: char) -> bool {
    matches!(c as u32,
        0x0300..=0x036F | 0x0483..=0x0489 | 0x0591..=0x05BD | 0x05BF | 0x05C1..=0x05C2 | 0x05C4..=0x05C5 | 0x05C7
        | 0x0610..=0x061A | 0x064B..=0x065F | 0x0670 | 0x06D6..=0x06DC | 0x06DF..=0x06E4 | 0x06E7..=0x06E8
        | 0x06EA..=0x06ED | 0x0E31 | 0x0E34..=0x0E3A | 0x0E47..=0x0E4E | 0x1AB0..=0x1AFF | 0x1DC0..=0x1DFF
        | 0x20D0..=0x20FF | 0x3099..=0x309A | 0xFE00..=0xFE0F | 0xFE20..=0xFE2F)
}

/// Never reaches the screen: format, line/paragraph separators, private use, noncharacters.
fn is_dropped_invisible(c: char) -> bool {
    is_format(c) || is_separator_line_or_para(c) || is_private_or_noncharacter(c)
}

/// Removes what could mislead or disrupt a layout: control characters, bidirectional overrides, zero-width and other
/// format characters, line/paragraph separators, private-use code points, runaway combining marks and unbounded length.
/// Tab/CR/LF read as one space; runs of spaces collapse.
pub fn sanitize(raw: &str, max_characters: usize) -> String {
    let mut out = String::new();
    let mut marks = 0usize;
    let mut last_was_space = true; // swallows leading whitespace
    for c in raw.chars().take(MAX_SCALARS) {
        if c.is_control() {
            if matches!(c, '\t' | '\n' | '\r') && !last_was_space {
                out.push(' ');
                last_was_space = true;
            }
        } else if is_dropped_invisible(c) {
            continue;
        } else if c.is_whitespace() {
            if !last_was_space {
                out.push(' ');
                last_was_space = true;
            }
        } else if is_combining_mark(c) {
            marks += 1;
            if marks <= MAX_COMBINING_MARKS {
                out.push(c);
            }
        } else {
            marks = 0;
            last_was_space = false;
            out.push(c);
        }
    }
    let mut text = out.trim_matches(' ').to_string();
    if text.chars().count() > max_characters {
        let cut: String = text.chars().take(max_characters).collect();
        text = format!("{}\u{2026}", cut.trim_matches(' '));
    }
    text
}

/// `sanitize` with the default limit of 64 characters.
pub fn sanitize_default(raw: &str) -> String {
    sanitize(raw, MAX_CHARACTERS)
}

/// Removes only the characters that must never reach the parser or the screen, before URI parsing.
fn sanitize_keeping_structure(raw: &str) -> String {
    raw.chars()
        .take(1024)
        .map(|c| if matches!(c, '\t' | '\n' | '\r') { ' ' } else { c })
        .filter(|c| !c.is_control() && !is_dropped_invisible(*c))
        .collect()
}

/// Caller name for a notification title: the display name or user part of the remote URI, sanitised.
pub fn caller_name_from_uri(uri: &str) -> String {
    let pre = sanitize_keeping_structure(uri);
    if pre.trim().is_empty() {
        return unknown_caller();
    }
    let s = sanitize_default(&remote_party_name(&pre));
    if s.is_empty() {
        unknown_caller()
    } else {
        s
    }
}

/// How a remote URI is shown: the display name if there is one, else user@host without the scheme/parameters.
pub fn remote_party_name(uri: &str) -> String {
    let trimmed = uri.trim();
    if trimmed.is_empty() {
        return t(Msg::Unknown);
    }
    if let Some(lt) = trimmed.find('<') {
        if lt > 0 {
            let n = trimmed[..lt].trim_matches(|c| c == ' ' || c == '"' || c == '\t');
            if !n.is_empty() {
                return n.to_string();
            }
        }
    }
    let mut core = trimmed.to_string();
    if let (Some(lt), Some(gt)) = (trimmed.find('<'), trimmed.find('>')) {
        if lt < gt {
            core = trimmed[lt + 1..gt].to_string();
        }
    }
    for scheme in ["sips:", "sip:", "tel:"] {
        if core.get(..scheme.len()).map(|p| p.eq_ignore_ascii_case(scheme)).unwrap_or(false) {
            core = core[scheme.len()..].to_string();
        }
    }
    if let Some(semi) = core.find(';') {
        core.truncate(semi);
    }
    if core.is_empty() {
        t(Msg::Unknown)
    } else {
        core
    }
}

/// mm:ss, or h:mm:ss from one hour. Whole seconds, rounded down; negative (or NaN) clamps to zero.
pub fn format_duration(t: f64) -> String {
    let total = if t.is_finite() && t > 0.0 { t.floor() as u64 } else { 0 };
    let (h, m, s) = (total / 3600, (total % 3600) / 60, total % 60);
    if h > 0 {
        format!("{h}:{m:02}:{s:02}")
    } else {
        format!("{m:02}:{s:02}")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // From NotificationTests.NotificationTextTests.testSanitisationTable.
    #[test]
    fn sanitisation_table() {
        let rows: [(&str, String, &str); 12] = [
            ("plain", "Alice".into(), "Alice"),
            ("control characters dropped", "Al\u{0}i\u{7}ce\u{1B}[31m".into(), "Alice[31m"),
            ("newline and tab become one space", "Alice\r\n\tSmith".into(), "Alice Smith"),
            ("RTL override", "\u{202E}gpj.exe".into(), "gpj.exe"),
            ("bidi isolates and marks", "A\u{2066}B\u{2069}\u{200F}C\u{200E}".into(), "ABC"),
            ("zero width", "A\u{200B}\u{200D}\u{FEFF}B".into(), "AB"),
            ("line and paragraph separators", "A\u{2028}B\u{2029}C".into(), "ABC"),
            ("private use", "A\u{E000}B".into(), "AB"),
            ("whitespace collapsed", "   A     B   ".into(), "A B"),
            ("markup stays literal text", "<b>bold</b> **x** [l](http://e)".into(), "<b>bold</b> **x** [l](http://e)"),
            ("only invisible characters", "\u{202E}\u{200B}\u{7}".into(), ""),
            ("empty", String::new(), ""),
        ];
        for (name, input, expected) in rows {
            assert_eq!(sanitize_default(&input), expected, "{name}");
        }
        let capped = sanitize_default(&"a".repeat(5_000));
        assert_eq!(capped.chars().count(), MAX_CHARACTERS + 1, "64 characters and an ellipsis");
        assert!(capped.ends_with('\u{2026}'));
    }

    #[test]
    fn noncharacters_and_nbsp_and_nel() {
        assert_eq!(sanitize_default("A\u{FFFF}B\u{FDD0}C"), "ABC");
        assert_eq!(sanitize_default("A\u{00A0}\u{3000}B"), "A B", "space separators collapse to one space");
        assert_eq!(sanitize_default("A\u{85}B"), "AB", "NEL is a control character");
    }

    // From NotificationTests.testCombiningMarkFloodIsLimited.
    #[test]
    fn combining_mark_flood_is_limited() {
        let zalgo = format!("a{}b", "\u{301}".repeat(100));
        let out = sanitize_default(&zalgo);
        assert!(out.chars().count() <= 2 + 1 + 1);
        assert!(out.ends_with('b'));
    }

    // From NotificationTests.testPathologicallyLongInputIsBounded.
    #[test]
    fn pathologically_long_input_is_bounded() {
        let huge = "x".repeat(5_000_000);
        assert!(sanitize_default(&huge).chars().count() <= MAX_CHARACTERS + 1);
        assert!(caller_name_from_uri(&huge).chars().count() <= MAX_CHARACTERS + 1);
    }

    // From NotificationTests.testCallerNameFromURIs.
    #[test]
    fn caller_name_from_uris() {
        assert_eq!(caller_name_from_uri("\"Alice\" <sip:alice@example.com>"), "Alice");
        assert_eq!(caller_name_from_uri("sip:600@pbx;tag=1"), "600@pbx");
        assert_eq!(caller_name_from_uri(""), "Unknown caller");
        assert_eq!(caller_name_from_uri("\u{202E}\u{200B}"), "Unknown caller");
        assert_eq!(caller_name_from_uri("<sip:\u{202E}12345@evil>"), "12345@evil");
        assert_eq!(caller_name_from_uri("\"\u{202E}evil\u{7}\nname\" <sip:x@y>"), "evil name");
    }

    // From DialAndCallCardTests.CallCardPresentationTests.testDurationFormat.
    #[test]
    fn duration_format() {
        for (t, s) in [(0.0, "00:00"), (59.9, "00:59"), (61.0, "01:01"), (3599.0, "59:59"), (3600.0, "1:00:00"),
                       (3725.0, "1:02:05"), (-4.0, "00:00"), (f64::NAN, "00:00"), (f64::INFINITY, "00:00")] {
            assert_eq!(format_duration(t), s, "{t}");
        }
    }

    // I18N-001: accented names (the core delivers UTF-8) pass through presentation intact.
    #[test]
    fn accented_names_are_intact() {
        let uri = "\"BALL Eug\u{e8}ne\" <sip:612@pbx>;tag=1";
        assert_eq!(remote_party_name(uri), "BALL Eug\u{e8}ne");
        assert_eq!(caller_name_from_uri(uri), "BALL Eug\u{e8}ne");
        assert_eq!(sanitize_default("Zo\u{eb} Fran\u{e7}ois \u{1F4DE}"), "Zo\u{eb} Fran\u{e7}ois \u{1F4DE}");
        // Truncation is on characters, never inside a code point.
        let long = "\u{e8}".repeat(200);
        assert_eq!(sanitize_default(&long), format!("{}\u{2026}", "\u{e8}".repeat(MAX_CHARACTERS)));
    }

    // From DialAndCallCardTests.testRemotePartyNames.
    #[test]
    fn remote_party_names() {
        assert_eq!(remote_party_name("sip:600@pbx"), "600@pbx");
        assert_eq!(remote_party_name("\"Alice\" <sip:1001@pbx>"), "Alice");
        assert_eq!(remote_party_name("<sip:1001@pbx;transport=tcp>"), "1001@pbx");
        assert_eq!(remote_party_name(""), "Unknown");
        assert_eq!(remote_party_name("SIP:Bob@X"), "Bob@X");
        assert_eq!(remote_party_name("sips:sip:x@y"), "x@y");
        assert_eq!(remote_party_name("<>"), "Unknown");
    }
}
