//! The language of the user interface: read from the OS once at startup (`sys-locale`: the preferred UI languages in
//! order, from CoreFoundation on macOS, `GetUserPreferredUILanguages` on Windows, `LC_ALL`/`LC_MESSAGES`/`LANG`/
//! `LANGUAGE` on Linux), negotiated with the supported languages by the core's pure `i18n::choose_language`.
//!
//! `DRINGG_LANG=fr` (or `--lang fr` on the command line) overrides the OS, for testing; an unsupported value is ignored.

use dringg_app_core::i18n::{choose_language, set_language, Language};

/// The environment variable that overrides the OS language.
pub const LANG_ENV: &str = "DRINGG_LANG";

/// The OS preferred UI languages as BCP 47 tags, most preferred first (empty when the OS does not say).
pub fn os_languages() -> Vec<String> {
    sys_locale::get_locales().collect()
}

/// Chooses the language (`explicit` from the command line, else `DRINGG_LANG`, else the OS) and makes it the process
/// language. Returns it.
pub fn init_language(explicit: Option<&str>) -> &'static Language {
    let from_env = std::env::var(LANG_ENV).ok();
    let chosen = choose_language(explicit.or(from_env.as_deref()), &os_languages());
    set_language(chosen);
    chosen
}
