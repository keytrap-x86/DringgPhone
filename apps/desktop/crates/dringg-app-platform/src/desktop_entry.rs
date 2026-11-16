//! Pure text builders for the freedesktop files the Linux integrations write: the call-link handler entry
//! (`$XDG_DATA_HOME/applications/<id>.desktop` with `MimeType=x-scheme-handler/…`), the autostart entry
//! (`$XDG_CONFIG_HOME/autostart/<id>.desktop`) and the `[Default Applications]` section of `mimeapps.list`.
//! No I/O here. Verification: RUN (unit tests, exact file text) on macOS and in the Linux container.
//!
//! Quoting follows the Desktop Entry Specification 1.5, "The Exec key": an argument with a reserved character is put in
//! double quotes with `"`, `` ` ``, `$` and `\` escaped by a backslash; `%` is doubled (field codes); then the whole
//! value is escaped as a string value (`\` -> `\\`), so a path `/opt/My "App"/bin` becomes
//! `"/opt/My \\"App\\"/bin"` in the file.

use crate::links::LinkScheme;
use dringg_app_core::platform::AppIdentity;

/// Flag passed by the autostart entry: start without a window when a tray exists.
pub const START_IN_TRAY_FLAG: &str = "--start-in-tray";
/// Marks files this app wrote (removal only touches files carrying our id).
pub const OWNER_KEY: &str = "X-Dringg-AppId";

/// `org.dringg.phone.desktop.desktop` / `org.dringg.phone.desktop.dev.desktop`.
pub fn desktop_file_name(identity: &AppIdentity) -> String {
    format!("{}.desktop", identity.app_id())
}

/// The visible name: "Dringg Phone", or "Dringg Phone (<id>)" for any non-production id.
pub fn display_name(identity: &AppIdentity) -> String {
    if identity.is_production() {
        "Dringg Phone".into()
    } else {
        format!("Dringg Phone ({})", identity.app_id())
    }
}

fn needs_quotes(arg: &str) -> bool {
    arg.is_empty() || arg.chars().any(|c| c.is_whitespace() || "\"'\\><~|&;$*?#()`".contains(c))
}

/// One Exec argument (before the string-value escaping).
pub fn exec_arg(arg: &str) -> String {
    let arg = arg.replace('%', "%%");
    if !needs_quotes(&arg) {
        return arg;
    }
    let mut q = String::from("\"");
    for c in arg.chars() {
        if matches!(c, '"' | '`' | '$' | '\\') {
            q.push('\\');
        }
        q.push(c);
    }
    q.push('"');
    q
}

/// The `Exec=` value as it appears in the file: quoted arguments, then string-value escaping, then `extra` (field codes
/// such as `%u`, which are not escaped).
pub fn exec_value(program: &str, args: &[&str], extra: &str) -> String {
    let mut parts = vec![exec_arg(program)];
    parts.extend(args.iter().map(|a| exec_arg(a)));
    let mut line = parts.join(" ").replace('\\', "\\\\");
    if !extra.is_empty() {
        line.push(' ');
        line.push_str(extra);
    }
    line
}

fn one_line(s: &str) -> String {
    s.chars().map(|c| if c.is_control() { ' ' } else { c }).collect()
}

/// The launcher and call-link handler entry. Registering supported schemes here does not change their defaults.
pub fn handler_entry(identity: &AppIdentity, exe: &str) -> String {
    let mimes: String = LinkScheme::ALL.iter().map(|s| format!("x-scheme-handler/{};", s.as_str())).collect();
    format!(
        "[Desktop Entry]\nType=Application\nVersion=1.5\nName={}\nComment=Open sip:, sips: and tel: links in Dringg Phone\nExec={}\nIcon={id}\nTerminal=false\nCategories=Network;Telephony;\nStartupWMClass={id}\nMimeType={mimes}\n{OWNER_KEY}={id}\n",
        one_line(&display_name(identity)),
        exec_value(exe, &[], "%u"),
        id = identity.app_id()
    )
}

/// The autostart entry (XDG Autostart Specification).
pub fn autostart_entry(identity: &AppIdentity, exe: &str) -> String {
    format!(
        "[Desktop Entry]\nType=Application\nVersion=1.5\nName={}\nComment=Start Dringg Phone in the tray when you sign in\nExec={}\nIcon={id}\nTerminal=false\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\n{OWNER_KEY}={id}\n",
        one_line(&display_name(identity)),
        exec_value(exe, &[START_IN_TRAY_FLAG], ""),
        id = identity.app_id()
    )
}

/// The value of `key` in the `[Desktop Entry]` group.
pub fn entry_value(text: &str, key: &str) -> Option<String> {
    let mut in_group = false;
    for line in text.lines() {
        let l = line.trim();
        if l.starts_with('[') {
            in_group = l == "[Desktop Entry]";
            continue;
        }
        if in_group {
            if let Some((k, v)) = l.split_once('=') {
                if k.trim() == key {
                    return Some(v.trim().to_string());
                }
            }
        }
    }
    None
}

/// Whether an autostart file (as found on disk) is active: present and not `Hidden=true` and not
/// `X-GNOME-Autostart-enabled=false`.
pub fn autostart_active(text: &str) -> bool {
    entry_value(text, "Hidden").as_deref() != Some("true") && entry_value(text, "X-GNOME-Autostart-enabled").as_deref() != Some("false")
}

/// The first desktop id `[Default Applications]` lists for `mime`.
pub fn mimeapps_default(text: &str, mime: &str) -> Option<String> {
    let mut in_group = false;
    for line in text.lines() {
        let l = line.trim();
        if l.starts_with('[') {
            in_group = l == "[Default Applications]";
            continue;
        }
        if in_group {
            if let Some((k, v)) = l.split_once('=') {
                if k.trim() == mime {
                    return v.split(';').map(str::trim).find(|s| !s.is_empty()).map(str::to_string);
                }
            }
        }
    }
    None
}

/// `mimeapps.list` with `desktop_id` as the default for every `mime` (other lines and groups kept as they were; the
/// `[Default Applications]` group is created when missing).
pub fn mimeapps_with_defaults(text: &str, mimes: &[String], desktop_id: &str) -> String {
    let mut out: Vec<String> = Vec::new();
    let mut in_group = false;
    let mut found_group = false;
    let mut done: Vec<bool> = vec![false; mimes.len()];
    let flush = |out: &mut Vec<String>, done: &mut Vec<bool>| {
        for (i, m) in mimes.iter().enumerate() {
            if !done[i] {
                out.push(format!("{m}={desktop_id};"));
                done[i] = true;
            }
        }
    };
    for line in text.lines() {
        let l = line.trim();
        if l.starts_with('[') {
            if in_group {
                flush(&mut out, &mut done);
            }
            in_group = l == "[Default Applications]";
            found_group |= in_group;
            out.push(line.to_string());
            continue;
        }
        if in_group {
            if let Some((k, _)) = l.split_once('=') {
                if let Some(i) = mimes.iter().position(|m| m == k.trim()) {
                    if !done[i] {
                        out.push(format!("{}={desktop_id};", mimes[i]));
                        done[i] = true;
                    }
                    continue;
                }
            }
        }
        out.push(line.to_string());
    }
    if in_group {
        flush(&mut out, &mut done);
    }
    if !found_group {
        if out.last().map(|l| !l.trim().is_empty()).unwrap_or(false) {
            out.push(String::new());
        }
        out.push("[Default Applications]".into());
        flush(&mut out, &mut done);
    }
    let mut s = out.join("\n");
    s.push('\n');
    s
}

/// The MIME types of the call-link schemes.
pub fn scheme_mimes() -> Vec<String> {
    LinkScheme::ALL.iter().map(|s| format!("x-scheme-handler/{}", s.as_str())).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn dev() -> AppIdentity {
        AppIdentity::new(Some("org.dringg.phone.desktop.dev"))
    }

    #[test]
    fn exec_quoting_table() {
        let rows = [
            ("/usr/bin/dringg-desktop", "/usr/bin/dringg-desktop"),
            ("/opt/Dringg Phone/dringg-desktop", "\"/opt/Dringg Phone/dringg-desktop\""),
            ("/opt/a\"b/x", "\"/opt/a\\\"b/x\""),
            ("/opt/$HOME/x", "\"/opt/\\$HOME/x\""),
            ("/opt/100%/x", "/opt/100%%/x"),
            ("", "\"\""),
        ];
        for (arg, want) in rows {
            assert_eq!(exec_arg(arg), want, "{arg}");
        }
        // String-value escaping doubles the backslashes the quoting introduced.
        assert_eq!(exec_value("/opt/a\"b/x", &["--start-in-tray"], ""), "\"/opt/a\\\\\"b/x\" --start-in-tray");
        assert_eq!(exec_value("/opt/Dringg Phone/dringg-desktop", &[], "%u"), "\"/opt/Dringg Phone/dringg-desktop\" %u");
    }

    #[test]
    fn handler_entry_exact_text() {
        let t = handler_entry(&dev(), "/home/u/My Apps/dringg-desktop");
        assert_eq!(
            t,
            "[Desktop Entry]\nType=Application\nVersion=1.5\nName=Dringg Phone (org.dringg.phone.desktop.dev)\nComment=Open sip:, sips: and tel: links in Dringg Phone\nExec=\"/home/u/My Apps/dringg-desktop\" %u\nIcon=org.dringg.phone.desktop.dev\nTerminal=false\nCategories=Network;Telephony;\nStartupWMClass=org.dringg.phone.desktop.dev\nMimeType=x-scheme-handler/sip;x-scheme-handler/sips;x-scheme-handler/tel;\nX-Dringg-AppId=org.dringg.phone.desktop.dev\n"
        );
        assert_eq!(desktop_file_name(&dev()), "org.dringg.phone.desktop.dev.desktop");
        assert_eq!(desktop_file_name(&AppIdentity::production()), "org.dringg.phone.desktop.desktop");
        assert!(handler_entry(&AppIdentity::production(), "/x").contains("\nName=Dringg Phone\n"));
    }

    #[test]
    fn autostart_entry_exact_text_and_state() {
        let t = autostart_entry(&AppIdentity::production(), "/usr/bin/dringg-desktop");
        assert_eq!(
            t,
            "[Desktop Entry]\nType=Application\nVersion=1.5\nName=Dringg Phone\nComment=Start Dringg Phone in the tray when you sign in\nExec=/usr/bin/dringg-desktop --start-in-tray\nIcon=org.dringg.phone.desktop\nTerminal=false\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\nX-Dringg-AppId=org.dringg.phone.desktop\n"
        );
        assert!(autostart_active(&t));
        assert!(!autostart_active(&format!("{t}Hidden=true\n")));
        assert!(!autostart_active(&t.replace("X-GNOME-Autostart-enabled=true", "X-GNOME-Autostart-enabled=false")));
        assert_eq!(entry_value(&t, OWNER_KEY).as_deref(), Some("org.dringg.phone.desktop"));
        assert_eq!(entry_value("[Other]\nHidden=true\n", "Hidden"), None, "other groups are ignored");
    }

    #[test]
    fn mimeapps_editing() {
        let mimes = scheme_mimes();
        let empty = mimeapps_with_defaults("", &mimes, "a.desktop");
        assert_eq!(empty, "[Default Applications]\nx-scheme-handler/sip=a.desktop;\nx-scheme-handler/sips=a.desktop;\nx-scheme-handler/tel=a.desktop;\n");
        let existing = "[Added Associations]\ntext/plain=gedit.desktop;\n\n[Default Applications]\nx-scheme-handler/tel=other.desktop;\ntext/html=firefox.desktop;\n[Removed Associations]\nimage/png=x.desktop;\n";
        let out = mimeapps_with_defaults(existing, &mimes, "a.desktop");
        assert_eq!(
            out,
            "[Added Associations]\ntext/plain=gedit.desktop;\n\n[Default Applications]\nx-scheme-handler/tel=a.desktop;\ntext/html=firefox.desktop;\nx-scheme-handler/sip=a.desktop;\nx-scheme-handler/sips=a.desktop;\n[Removed Associations]\nimage/png=x.desktop;\n"
        );
        assert_eq!(mimeapps_default(&out, "x-scheme-handler/tel").as_deref(), Some("a.desktop"));
        assert_eq!(mimeapps_default(existing, "x-scheme-handler/tel").as_deref(), Some("other.desktop"));
        assert_eq!(mimeapps_default(existing, "x-scheme-handler/sip"), None);
        assert_eq!(mimeapps_default("[Added Associations]\nx-scheme-handler/sip=z.desktop;\n", "x-scheme-handler/sip"), None);
        // Idempotent.
        assert_eq!(mimeapps_with_defaults(&out, &mimes, "a.desktop"), out);
    }

    #[test]
    fn control_characters_never_reach_the_file() {
        let evil = AppIdentity::new(Some("x\ny"));
        assert!(!handler_entry(&evil, "/x").contains("x\ny"));
    }
}
