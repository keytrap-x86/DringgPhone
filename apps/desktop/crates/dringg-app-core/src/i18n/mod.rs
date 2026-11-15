//! Internationalisation: every user-facing string is a [`Msg`] looked up in the active language's table.
//!
//! Design (no dependencies, compile-time completeness):
//! - [`Msg`] (see `messages.rs`) lists every message id once. Each language is ONE file (`en.rs`, `fr.rs`) holding an
//!   exhaustive `match` over [`Msg`]: a missing translation does not compile.
//! - Messages are whole sentences with named placeholders (`{name}`), never concatenated fragments. Plural messages
//!   have a `one` and an `other` form; the language's rule picks one for a count (English: 1 is singular; French:
//!   0 and 1 are singular).
//! - The active language is process-wide ([`set_language`], set once at startup from [`choose_language`]) and
//!   overridable per thread ([`with_language`]) so tests never depend on the machine's locale: the default is English.
//!
//! Adding a language: copy `en.rs` to `xx.rs` and translate it, then add `xx` to the one `languages!` line below.
//! Not translated on purpose: log/trace lines, SIP tokens, element and test ids, config keys, file names, the brand name.

use std::cell::Cell;
use std::fmt::Display;
use std::sync::atomic::{AtomicUsize, Ordering};

mod messages;
pub use messages::Msg;

/// One entry of a language table.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Entry {
    Text(&'static str),
    /// Singular and general form, chosen with the language's plural rule. The count is available as `{n}`.
    Plural { one: &'static str, other: &'static str },
}

/// The plural category of a count (the CLDR categories English and French need; extend when a language needs more).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Plural {
    One,
    Other,
}

/// A language: its BCP 47 primary subtag, its own name, its table and its plural rule.
pub struct Language {
    pub code: &'static str,
    /// Written in the language itself (for a language picker).
    pub native_name: &'static str,
    pub lookup: fn(Msg) -> Entry,
    pub plural: fn(u64) -> Plural,
}

mod en;
mod fr;

/// Register a language here: one module (`xx.rs` exporting `LANGUAGE`) and one name in this list. English is first and
/// is the fallback.
macro_rules! languages {
    ($($lang:ident),+ $(,)?) => {
        pub static LANGUAGES: &[&Language] = &[$(&$lang::LANGUAGE),+];
    };
}
languages!(en, fr);

pub fn english() -> &'static Language {
    LANGUAGES[0]
}

/// The language for a code ("fr", "fr-CA", "fr_FR.UTF-8", case-insensitive), by primary subtag only.
pub fn language_for(tag: &str) -> Option<&'static Language> {
    let primary = tag.trim().split(['-', '_', '.', '@']).next().unwrap_or("").to_ascii_lowercase();
    LANGUAGES.iter().copied().find(|l| l.code == primary)
}

/// The first supported language of an ordered preference list (`["de-CH", "fr-CA", "en"]` gives French), else English.
pub fn negotiate<S: AsRef<str>>(preferred: &[S]) -> &'static Language {
    preferred.iter().find_map(|t| language_for(t.as_ref())).unwrap_or_else(english)
}

/// Startup choice: an explicit override (`DRINGG_LANG` / `--lang`) when it names a supported language, otherwise the
/// OS preference list. Pure: the caller reads the environment and the OS.
pub fn choose_language<S: AsRef<str>>(override_tag: Option<&str>, os_preferred: &[S]) -> &'static Language {
    override_tag.and_then(language_for).unwrap_or_else(|| negotiate(os_preferred))
}

static ACTIVE: AtomicUsize = AtomicUsize::new(0);
thread_local! {
    static OVERRIDE: Cell<Option<usize>> = const { Cell::new(None) };
}

fn index_of(lang: &Language) -> usize {
    LANGUAGES.iter().position(|l| l.code == lang.code).unwrap_or(0)
}

/// Sets the language of the whole process (call once at startup).
pub fn set_language(lang: &'static Language) {
    ACTIVE.store(index_of(lang), Ordering::Relaxed);
}

/// The language in effect on this thread: the thread's override ([`with_language`]) or the process language.
pub fn language() -> &'static Language {
    let i = OVERRIDE.with(Cell::get).unwrap_or_else(|| ACTIVE.load(Ordering::Relaxed));
    LANGUAGES.get(i).copied().unwrap_or_else(english)
}

/// Runs `f` with `lang` as this thread's language (tests; restores the previous one, also on panic).
pub fn with_language<R>(lang: &'static Language, f: impl FnOnce() -> R) -> R {
    struct Restore(Option<usize>);
    impl Drop for Restore {
        fn drop(&mut self) {
            OVERRIDE.with(|o| o.set(self.0));
        }
    }
    let _restore = Restore(OVERRIDE.with(|o| o.replace(Some(index_of(lang)))));
    f()
}

/// Substitutes `{name}` placeholders. A placeholder without an argument is kept as written.
fn substitute(template: &str, args: &[(&str, &dyn Display)]) -> String {
    let mut out = String::with_capacity(template.len() + 16);
    let mut rest = template;
    while let Some(open) = rest.find('{') {
        out.push_str(&rest[..open]);
        let after = &rest[open + 1..];
        match after.find('}') {
            Some(close) => {
                let name = &after[..close];
                match args.iter().find(|(k, _)| *k == name) {
                    Some((_, v)) => out.push_str(&v.to_string()),
                    None => {
                        out.push('{');
                        out.push_str(name);
                        out.push('}');
                    }
                }
                rest = &after[close + 1..];
            }
            None => {
                out.push_str(&rest[open..]);
                rest = "";
            }
        }
    }
    out.push_str(rest);
    out
}

/// A message without placeholders (or with them left as written).
pub fn t(msg: Msg) -> String {
    tr_in(language(), msg, &[])
}

/// A message with named arguments; usually called through [`tr!`](crate::tr).
pub fn tr(msg: Msg, args: &[(&str, &dyn Display)]) -> String {
    tr_in(language(), msg, args)
}

/// A plural message for the count `n` (also available as `{n}`); usually called through [`tn!`](crate::tn).
pub fn tn(msg: Msg, n: u64, args: &[(&str, &dyn Display)]) -> String {
    let lang = language();
    match (lang.lookup)(msg) {
        Entry::Text(s) => substitute(s, args),
        Entry::Plural { one, other } => {
            let form = if (lang.plural)(n) == Plural::One { one } else { other };
            let mut all: Vec<(&str, &dyn Display)> = vec![("n", &n)];
            all.extend_from_slice(args);
            substitute(form, &all)
        }
    }
}

/// The same in an explicit language.
pub fn tr_in(lang: &Language, msg: Msg, args: &[(&str, &dyn Display)]) -> String {
    match (lang.lookup)(msg) {
        Entry::Text(s) => substitute(s, args),
        Entry::Plural { one, .. } => substitute(one, args),
    }
}

/// `tr!(Msg::AnswerCallFrom, name = caller)`: a message with named placeholders.
#[macro_export]
macro_rules! tr {
    ($msg:expr $(, $k:ident = $v:expr)* $(,)?) => {
        $crate::i18n::tr($msg, &[$((stringify!($k), &$v as &dyn ::std::fmt::Display)),*])
    };
}

/// `tn!(Msg::QuitConfirmation, count)` or `tn!(Msg::Some, count, name = v)`: a plural message for a count (`{n}`).
#[macro_export]
macro_rules! tn {
    ($msg:expr, $n:expr $(, $k:ident = $v:expr)* $(,)?) => {
        $crate::i18n::tn($msg, ($n) as u64, &[$((stringify!($k), &$v as &dyn ::std::fmt::Display)),*])
    };
}

/// The `{name}` placeholders of a template, in order of appearance (completeness tests).
pub fn placeholders(template: &str) -> Vec<String> {
    let mut v: Vec<String> = Vec::new();
    let mut rest = template;
    while let Some(open) = rest.find('{') {
        let after = &rest[open + 1..];
        let Some(close) = after.find('}') else { break };
        let name = after[..close].to_string();
        if !v.contains(&name) {
            v.push(name);
        }
        rest = &after[close + 1..];
    }
    v.sort();
    v
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fr() -> &'static Language {
        language_for("fr").unwrap()
    }

    #[test]
    fn negotiation_picks_first_supported_primary_subtag() {
        assert_eq!(negotiate(&["fr-CA", "en"]).code, "fr");
        assert_eq!(negotiate(&["en-GB"]).code, "en");
        assert_eq!(negotiate(&["de-CH", "fr_FR.UTF-8", "en"]).code, "fr");
        assert_eq!(negotiate(&["FR"]).code, "fr");
        assert_eq!(negotiate(&["zh-Hans-CN", "ja"]).code, "en");
        assert_eq!(negotiate::<&str>(&[]).code, "en");
        assert_eq!(negotiate(&["", "C", "POSIX"]).code, "en");
        assert_eq!(negotiate(&["fr@euro"]).code, "fr");
        // a prefix of a code is not the code
        assert_eq!(negotiate(&["fra", "frr"]).code, "en");
    }

    #[test]
    fn override_wins_when_supported_and_is_ignored_otherwise() {
        assert_eq!(choose_language(Some("en"), &["fr-FR"]).code, "en");
        assert_eq!(choose_language(Some("fr"), &["en-US"]).code, "fr");
        assert_eq!(choose_language(Some("xx"), &["fr-FR"]).code, "fr");
        assert_eq!(choose_language(Some(""), &["fr-FR"]).code, "fr");
        assert_eq!(choose_language(None, &["en-US"]).code, "en");
    }

    #[test]
    fn plural_rules_differ_per_language() {
        let en = english();
        let fr = fr();
        assert_eq!(((en.plural)(0), (en.plural)(1), (en.plural)(2)), (Plural::Other, Plural::One, Plural::Other));
        assert_eq!(((fr.plural)(0), (fr.plural)(1), (fr.plural)(2)), (Plural::One, Plural::One, Plural::Other));
    }

    #[test]
    fn substitution_handles_names_missing_arguments_and_stray_braces() {
        let n: &dyn Display = &3;
        assert_eq!(substitute("a {x} b {x} {y}", &[("x", n)]), "a 3 b 3 {y}");
        assert_eq!(substitute("open { brace", &[]), "open { brace");
        assert_eq!(substitute("no placeholders", &[]), "no placeholders");
    }

    #[test]
    fn plural_lookup_uses_the_active_language() {
        assert_eq!(tn!(Msg::QuitConfirmation, 0), "Quit Dringg Phone? 0 calls will be ended.");
        assert_eq!(tn!(Msg::QuitConfirmation, 1), "Quit Dringg Phone? 1 call will be ended.");
        with_language(fr(), || {
            assert_eq!(tn!(Msg::QuitConfirmation, 0), "Quitter Dringg Phone\u{a0}? 0 appel sera terminé.");
            assert_eq!(tn!(Msg::QuitConfirmation, 1), "Quitter Dringg Phone\u{a0}? 1 appel sera terminé.");
            assert_eq!(tn!(Msg::QuitConfirmation, 2), "Quitter Dringg Phone\u{a0}? 2 appels seront terminés.");
        });
        // restored after the closure
        assert_eq!(language().code, "en");
    }

    #[test]
    fn presentation_texts_follow_the_active_language() {
        use crate::domain::{CallState, Timestamp};
        use crate::presentation::history_row::{time_text, TimeContext};
        use crate::presentation::state_view::{call_presentation, CallPresentationInput};
        let incoming = || call_presentation(&CallPresentationInput::new(CallState::Incoming)).text;
        assert_eq!(incoming(), "Incoming call");
        let now = Timestamp::from_secs(1_700_000_000); // 2023-11-14 22:13:20 UTC
        let ctx = TimeContext { now, utc_offset_minutes: 0 };
        with_language(fr(), || {
            assert_eq!(incoming(), "Appel entrant");
            assert_eq!(time_text(Some(now), ctx), "Aujourd\u{2019}hui \u{e0} 22:13");
            assert_eq!(time_text(Some(Timestamp::from_secs(1_700_000_000 - 86_400)), ctx), "Hier \u{e0} 22:13");
            assert_eq!(time_text(None, ctx), "Heure inconnue");
        });
        assert_eq!(time_text(Some(now), ctx), "Today at 22:13");
    }

    #[test]
    fn english_is_first_and_the_default() {
        assert_eq!(LANGUAGES[0].code, "en");
        assert_eq!(language().code, "en");
    }

    #[test]
    fn named_arguments() {
        assert_eq!(tr!(Msg::AnswerCallFrom, name = "Alice"), "Answer call from Alice");
        with_language(fr(), || assert_eq!(tr!(Msg::AnswerCallFrom, name = "Alice"), "Répondre à l\u{2019}appel de Alice"));
    }

    #[test]
    fn every_language_has_the_same_placeholders_and_plural_shape_as_english() {
        for lang in LANGUAGES.iter().skip(1) {
            for &m in Msg::ALL {
                let (e, l) = ((english().lookup)(m), (lang.lookup)(m));
                let forms = |x: Entry| -> Vec<&'static str> {
                    match x {
                        Entry::Text(s) => vec![s],
                        Entry::Plural { one, other } => vec![one, other],
                    }
                };
                assert_eq!(
                    std::mem::discriminant(&e),
                    std::mem::discriminant(&l),
                    "{:?}: {} differs from English in being plural or not",
                    m,
                    lang.code
                );
                let (ef, lf) = (forms(e), forms(l));
                for (a, b) in ef.iter().zip(lf.iter()) {
                    let mut pa = placeholders(a);
                    let mut pb = placeholders(b);
                    // a plural's singular form may spell the number out instead of using {n}
                    if matches!(e, Entry::Plural { .. }) {
                        pa.retain(|p| p != "n");
                        pb.retain(|p| p != "n");
                    }
                    assert_eq!(pa, pb, "{:?}: placeholders of {} differ from English", m, lang.code);
                }
                for s in &lf {
                    assert!(!s.trim().is_empty(), "{:?}: empty text in {}", m, lang.code);
                }
            }
        }
    }

    #[test]
    fn french_typography() {
        // no ASCII space before : ? ! (a no-break space U+00A0 is required) and no three dots
        for &m in Msg::ALL {
            let forms: Vec<&str> = match (fr().lookup)(m) {
                Entry::Text(s) => vec![s],
                Entry::Plural { one, other } => vec![one, other],
            };
            for s in forms {
                for p in [" :", " ?", " !", " ;"] {
                    assert!(!s.contains(p), "{m:?}: use U+00A0 before the punctuation in {s:?}");
                }
                assert!(!s.contains("..."), "{m:?}: use U+2026 in {s:?}");
            }
        }
    }
}
