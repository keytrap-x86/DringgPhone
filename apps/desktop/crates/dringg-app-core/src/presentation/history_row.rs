//! One call-history row as the History view shows it. Pure mapping from the core's `HistoryEntry`. Ported from
//! `HistoryRowPresentation.swift`.
//!
//! The labels use only what the entry says. The core INFERS "missed" vs "declined" from the end status, so an incoming
//! call that was not answered and not missed is labelled "Not answered", never "declined by you", and no detail is
//! invented for it. Every remote-controlled string goes through `text::sanitize`.

use super::state_view::Icon;
use super::text::{caller_name_from_uri, format_duration, remote_party_name, sanitize, sanitize_default};
use crate::domain::*;
use crate::i18n::{t, Msg};
use crate::tr;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum HistoryKind {
    Outgoing,
    Incoming,
    Missed,
    NotAnswered,
}

/// What "Today"/"Yesterday" and clock times are relative to: injected, never read from the system.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct TimeContext {
    pub now: Timestamp,
    /// Local time zone offset from UTC in minutes.
    pub utc_offset_minutes: i32,
}

#[derive(Clone, Debug, PartialEq)]
pub struct HistoryRowPresentation {
    pub id: i64,
    pub kind: HistoryKind,
    /// "Missed", "Not answered", "Outgoing" or "Incoming".
    pub label: String,
    pub icon: Icon,
    /// Missed incoming calls use the error colour (and the word "Missed": never colour alone).
    pub is_missed: bool,
    /// Sanitised display name, else the user part of the URI, else "Unknown caller".
    pub title: String,
    /// Sanitised "user@host" when it differs from the title.
    pub subtitle: Option<String>,
    /// Sanitised "user@domain" of our account at call time.
    pub account_label: Option<String>,
    pub time_text: String,
    /// Talk time of an answered call ("00:12").
    pub duration_text: Option<String>,
    /// Only for an outgoing call that did not connect: what the core recorded, e.g. "Not connected (486 Busy Here)".
    pub note: Option<String>,
    pub srtp: bool,
    /// Sanitised "user@host" for "Copy number/address"; `None` when there is nothing usable.
    pub copy_text: Option<String>,
    /// The entry has an address to call.
    pub can_call_back: bool,
    pub accessibility_label: String,
}

pub const COPY_LIMIT: usize = 256;

impl HistoryRowPresentation {
    pub fn make(e: &HistoryEntry, ctx: TimeContext) -> HistoryRowPresentation {
        let kind = match (e.direction, e.answered, e.missed) {
            (CallDirection::Incoming, false, true) => HistoryKind::Missed,
            (CallDirection::Incoming, false, false) => HistoryKind::NotAnswered,
            (CallDirection::Incoming, true, _) => HistoryKind::Incoming,
            _ => HistoryKind::Outgoing,
        };
        let (label, icon) = match kind {
            HistoryKind::Missed => (t(Msg::HistoryMissed), Icon::PhoneIncoming),
            HistoryKind::NotAnswered => (t(Msg::HistoryNotAnswered), Icon::PhoneDown),
            HistoryKind::Incoming => (t(Msg::HistoryIncoming), Icon::PhoneIncoming),
            HistoryKind::Outgoing => (t(Msg::HistoryOutgoing), Icon::PhoneOutgoing),
        };
        let display = sanitize_default(&e.remote_display);
        let title = if display.is_empty() { caller_name_from_uri(&e.remote_uri) } else { display };
        let address = sanitize(&remote_party_name(&e.remote_uri), COPY_LIMIT);
        let has_address = !e.remote_uri.trim().is_empty() && !address.is_empty() && address != t(Msg::Unknown);
        let subtitle = (has_address && address != title).then(|| sanitize_default(&address));
        let account = sanitize_default(&e.account_label);

        let note = if kind == HistoryKind::Outgoing && !e.answered {
            let reason = sanitize(&e.end_reason, 60);
            let detail = if e.end_sip_status > 0 {
                format!("{}{}", e.end_sip_status, if reason.is_empty() { String::new() } else { format!(" {reason}") })
            } else {
                reason
            };
            Some(if detail.is_empty() { t(Msg::NotConnected) } else { tr!(Msg::NotConnectedDetail, detail = detail) })
        } else {
            None
        };
        let duration = e.answered.then(|| format_duration(e.duration_secs));
        let time = time_text(e.started_at.or(e.ended_at), ctx);

        let mut parts = vec![label.clone(), title.clone()];
        if let Some(n) = &note {
            parts.push(n.clone());
        }
        if !account.is_empty() {
            parts.push(tr!(Msg::HistoryA11yAccount, account = account));
        }
        parts.push(time.clone());
        if let Some(d) = &duration {
            parts.push(tr!(Msg::HistoryA11yDuration, duration = d));
        }
        if e.srtp {
            parts.push(t(Msg::HistoryA11yEncrypted));
        }

        HistoryRowPresentation {
            id: e.id,
            kind,
            label,
            icon,
            is_missed: kind == HistoryKind::Missed,
            title,
            subtitle,
            account_label: (!account.is_empty()).then_some(account),
            time_text: time,
            duration_text: duration,
            note,
            srtp: e.srtp,
            copy_text: has_address.then(|| address.clone()),
            can_call_back: has_address,
            accessibility_label: parts.join(", "),
        }
    }
}

/// Days since 1970-01-01 to (year, month, day), proleptic Gregorian (Howard Hinnant's algorithm).
fn civil_from_days(z: i64) -> (i64, u32, u32) {
    let z = z + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = (doy - (153 * mp + 2) / 5 + 1) as u32;
    let m = if mp < 10 { mp + 3 } else { mp - 9 } as u32;
    (if m <= 2 { y + 1 } else { y }, m, d)
}

/// "Today at 14:32", "Yesterday at 14:32", otherwise "2020-09-13 14:32" (24-hour, local time, locale independent).
/// `None` is "Unknown time".
pub fn time_text(at: Option<Timestamp>, ctx: TimeContext) -> String {
    let Some(ts) = at else { return t(Msg::UnknownTime) };
    let off = ctx.utc_offset_minutes as i64 * 60;
    let local = ts.millis().div_euclid(1000) + off;
    let (day, sod) = (local.div_euclid(86_400), local.rem_euclid(86_400));
    let today = (ctx.now.millis().div_euclid(1000) + off).div_euclid(86_400);
    let hm = format!("{:02}:{:02}", sod / 3600, (sod % 3600) / 60);
    if day == today {
        return tr!(Msg::TodayAt, time = hm);
    }
    if day == today - 1 {
        return tr!(Msg::YesterdayAt, time = hm);
    }
    let (y, m, d) = civil_from_days(day);
    format!("{y:04}-{m:02}-{d:02} {hm}")
}

#[cfg(test)]
pub(crate) mod tests {
    use super::*;

    pub fn entry(id: i64) -> HistoryEntry {
        HistoryEntry {
            id,
            direction: CallDirection::Outgoing,
            answered: true,
            missed: false,
            srtp: false,
            end_sip_status: 200,
            started_at: Some(Timestamp::from_secs(1_600_000_000)),
            answered_at: Some(Timestamp::from_secs(1_600_000_000)),
            ended_at: Some(Timestamp::from_secs(1_600_000_012)),
            duration_secs: 12.0,
            remote_uri: "sip:600@pbx.example".into(),
            remote_display: String::new(),
            account_uuid: None,
            account_label: "1003@pbx.example".into(),
            end_reason: String::new(),
            codec: String::new(),
        }
    }
    /// A never-answered entry.
    fn unanswered(id: i64) -> HistoryEntry {
        HistoryEntry { answered: false, answered_at: None, duration_secs: 0.0, ..entry(id) }
    }
    const NOW: Timestamp = Timestamp::from_secs(1_600_100_000); // 2020-09-14 16:13:20 UTC
    fn ctx() -> TimeContext {
        TimeContext { now: NOW, utc_offset_minutes: 0 }
    }
    fn row(e: &HistoryEntry) -> HistoryRowPresentation {
        HistoryRowPresentation::make(e, ctx())
    }
    fn incoming(id: i64, answered: bool, missed: bool, status: i32) -> HistoryEntry {
        HistoryEntry { direction: CallDirection::Incoming, answered, missed, end_sip_status: status, duration_secs: if answered { 12.0 } else { 0.0 }, ..entry(id) }
    }

    // From HistoryTests.HistoryRowPresentationTests.testKindTable.
    #[test]
    fn kind_table() {
        let cases = [
            ("answered outgoing", entry(1), HistoryKind::Outgoing, "Outgoing", false),
            ("outgoing that never connected", HistoryEntry { end_sip_status: 486, ..unanswered(2) }, HistoryKind::Outgoing, "Outgoing", false),
            ("answered incoming", incoming(3, true, false, 200), HistoryKind::Incoming, "Incoming", false),
            ("missed incoming", incoming(4, false, true, 487), HistoryKind::Missed, "Missed", true),
            ("unanswered not missed incoming", incoming(5, false, false, 603), HistoryKind::NotAnswered, "Not answered", false),
        ];
        for (name, e, kind, label, missed) in &cases {
            let r = row(e);
            assert_eq!((r.kind, r.label.as_str(), r.is_missed), (*kind, *label, *missed), "{name}");
            assert!(r.accessibility_label.starts_with(label), "the label is spoken, never colour alone: {name}");
        }
        assert_ne!(row(&cases[3].1).icon, row(&cases[0].1).icon);
        let unknown_dir = HistoryEntry { direction: CallDirection::Unknown(9), ..entry(6) };
        assert_eq!(row(&unknown_dir).kind, HistoryKind::Outgoing);
    }

    #[test]
    fn no_detail_is_invented_for_the_heuristic_rows() {
        let declined = HistoryEntry { end_reason: "Decline".into(), ..incoming(5, false, false, 603) };
        let r = row(&declined);
        assert!(r.note.is_none() && r.duration_text.is_none());
        assert!(!r.accessibility_label.to_lowercase().contains("declined by you"));
        let missed = HistoryEntry { end_reason: "Request Terminated".into(), ..incoming(4, false, true, 487) };
        assert!(row(&missed).note.is_none(), "no SIP jargon on incoming calls that did not connect");
    }

    #[test]
    fn outgoing_that_did_not_connect_states_only_what_the_core_recorded() {
        let u = |status, reason: &str| row(&HistoryEntry { end_sip_status: status, end_reason: reason.into(), ..unanswered(1) }).note;
        assert_eq!(u(486, "Busy Here").as_deref(), Some("Not connected (486 Busy Here)"));
        assert_eq!(u(0, "").as_deref(), Some("Not connected"));
        assert_eq!(u(0, "local error").as_deref(), Some("Not connected (local error)"));
        assert_eq!(row(&entry(1)).note, None);
    }

    #[test]
    fn duration_only_for_answered_calls() {
        assert_eq!(row(&HistoryEntry { duration_secs: 75.0, ..entry(1) }).duration_text.as_deref(), Some("01:15"));
        assert_eq!(row(&HistoryEntry { duration_secs: 3725.0, ..entry(1) }).duration_text.as_deref(), Some("1:02:05"));
        assert_eq!(row(&unanswered(2)).duration_text, None);
    }

    #[test]
    fn srtp_lock_only_when_the_entry_says_so() {
        let on = row(&HistoryEntry { srtp: true, ..entry(1) });
        assert!(on.srtp && on.accessibility_label.contains("encrypted"));
        let off = row(&entry(1));
        assert!(!off.srtp && !off.accessibility_label.contains("encrypted"));
    }

    #[test]
    fn title_subtitle_and_account() {
        let r = row(&HistoryEntry { remote_uri: "sip:alice@pbx.example;transport=tls".into(), remote_display: "Alice".into(), ..entry(1) });
        assert_eq!((r.title.as_str(), r.subtitle.as_deref()), ("Alice", Some("alice@pbx.example")));
        assert_eq!((r.account_label.as_deref(), r.copy_text.as_deref()), (Some("1003@pbx.example"), Some("alice@pbx.example")));
        assert!(r.can_call_back);
        let bare = row(&entry(2));
        assert_eq!(bare.title, "600@pbx.example");
        assert_eq!(bare.subtitle, None, "no duplicate line");
        let none = row(&HistoryEntry { remote_uri: String::new(), account_label: String::new(), ..entry(3) });
        assert_eq!(none.title, "Unknown caller");
        assert!(!none.can_call_back && none.copy_text.is_none() && none.account_label.is_none());
    }

    // From testHostileRemoteStringsAreSanitised.
    #[test]
    fn hostile_remote_strings_are_sanitised() {
        let evil = format!("\u{202E}Admin\u{200B}\u{7}\nRoot\u{2028}{}", "A".repeat(1000));
        let r = row(&HistoryEntry {
            remote_uri: "sip:\u{202E}x\u{0}y\u{7}@evil\n.example".into(),
            remote_display: evil,
            account_label: "u\u{202E}@d\n".into(),
            end_reason: "r\u{202E}".into(),
            answered: false,
            ..entry(1)
        });
        let all = [r.title.clone(), r.subtitle.clone().unwrap_or_default(), r.account_label.clone().unwrap_or_default(),
                   r.copy_text.clone().unwrap_or_default(), r.accessibility_label.clone(), r.note.clone().unwrap_or_default()];
        for s in all {
            assert!(!s.chars().any(|c| matches!(c, '\u{202E}' | '\u{200B}' | '\u{2028}') || (c as u32) < 0x20), "{s:?}");
        }
        assert!(r.title.chars().count() <= 65);
        assert!(r.copy_text.unwrap_or_default().chars().count() <= COPY_LIMIT + 1);
        assert!(r.title.starts_with("AdminRoot") || r.title.starts_with("Admin Root"));
        assert_eq!(row(&HistoryEntry { remote_display: "<b>**bold**</b>".into(), ..entry(2) }).title, "<b>**bold**</b>");
    }

    #[test]
    fn notification_helper_is_reused() {
        let uri = "sip:\u{202E}bob\u{200B}@x";
        assert_eq!(row(&HistoryEntry { remote_uri: uri.into(), ..entry(1) }).title, caller_name_from_uri(uri));
    }

    // From testTimeTextTodayYesterdayAndOlder (locale-independent format).
    #[test]
    fn time_text_today_yesterday_and_older() {
        // NOW = 2020-09-14 16:13:20 UTC; 1_600_000_000 = 2020-09-13 12:26:40 UTC.
        assert_eq!(time_text(Some(NOW), ctx()), "Today at 16:13");
        assert_eq!(time_text(Some(NOW.plus_secs(-86_400.0)), ctx()), "Yesterday at 16:13");
        assert_eq!(time_text(Some(Timestamp::from_secs(1_600_000_000)), ctx()), "Yesterday at 12:26");
        assert_eq!(time_text(Some(NOW.plus_secs(-2.0 * 86_400.0)), ctx()), "2020-09-12 16:13");
        assert_eq!(time_text(Some(Timestamp::from_secs(0)), ctx()), "1970-01-01 00:00");
        assert_eq!(time_text(Some(Timestamp::from_secs(951_782_400)), ctx()), "2000-02-29 00:00", "leap day");
        assert_eq!(time_text(Some(NOW.plus_secs(3.0 * 86_400.0)), ctx()), "2020-09-17 16:13", "clock skew: no 'Today'");
        assert_eq!(time_text(None, ctx()), "Unknown time");
        // The time zone decides what day it is: 16:13 UTC is 01:13 the next day at UTC+9.
        let tokyo = TimeContext { now: NOW, utc_offset_minutes: 9 * 60 };
        assert_eq!(time_text(Some(NOW), tokyo), "Today at 01:13");
        assert_eq!(time_text(Some(NOW.plus_secs(-3.0 * 3600.0)), tokyo), "Yesterday at 22:13");
        let la = TimeContext { now: NOW, utc_offset_minutes: -7 * 60 };
        assert_eq!(time_text(Some(NOW), la), "Today at 09:13");
        assert_eq!(row(&HistoryEntry { started_at: None, ended_at: None, ..entry(1) }).time_text, "Unknown time");
        assert_eq!(row(&HistoryEntry { started_at: None, ..entry(1) }).time_text, "Yesterday at 12:26", "falls back to the end time");
    }
}
