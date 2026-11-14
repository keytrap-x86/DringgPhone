//! Pure builders of the Windows registry content the app writes (all below `HKEY_CURRENT_USER`, never machine-wide):
//! the autostart `Run` value and the call-link handler (a ProgID, the scheme keys, `Capabilities` +
//! `RegisteredApplications` so the app is listed in Settings ▸ Apps ▸ Default apps), plus the decisions that read them
//! back. No I/O here (the writers are in `autostart`/`url_handler` behind `cfg(windows)`).
//! Verification: RUN (unit tests: exact key paths and values) on macOS and in the Linux container.
//!
//! Command lines follow the `CommandLineToArgvW` rules: every argument in double quotes, `\` before a `"` doubled,
//! `"` escaped as `\"`.

use crate::links::LinkScheme;
use dringg_app_core::platform::AppIdentity;

pub const RUN_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Run";
/// Task Manager ▸ Startup apps stores the user's on/off here (binary; first byte odd = disabled).
pub const STARTUP_APPROVED_RUN_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run";
pub const CLASSES: &str = r"Software\Classes";
pub const REGISTERED_APPLICATIONS: &str = r"Software\RegisteredApplications";
pub const URL_ASSOCIATIONS: &str = r"Software\Microsoft\Windows\Shell\Associations\UrlAssociations";

/// One `REG_SZ` value below `HKEY_CURRENT_USER`; `name` None is the key's default value.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RegValue {
    pub key: String,
    pub name: Option<String>,
    pub data: String,
}

fn v(key: impl Into<String>, name: Option<&str>, data: impl Into<String>) -> RegValue {
    RegValue { key: key.into(), name: name.map(str::to_string), data: data.into() }
}

/// One argument quoted for `CommandLineToArgvW`.
pub fn quote_arg(arg: &str) -> String {
    let mut out = String::from("\"");
    let mut backslashes = 0usize;
    for c in arg.chars() {
        match c {
            '\\' => backslashes += 1,
            '"' => {
                out.push_str(&"\\".repeat(backslashes * 2 + 1));
                out.push('"');
                backslashes = 0;
            }
            _ => {
                out.push_str(&"\\".repeat(backslashes));
                out.push(c);
                backslashes = 0;
            }
        }
    }
    out.push_str(&"\\".repeat(backslashes * 2));
    out.push('"');
    out
}

/// `"<exe>" "<arg>" …` (placeholders such as `%1` are quoted like any argument).
pub fn command_line(exe: &str, args: &[&str]) -> String {
    std::iter::once(exe).chain(args.iter().copied()).map(quote_arg).collect::<Vec<_>>().join(" ")
}

/// The `Run` value name: "Dringg Phone", or "Dringg Phone (<id>)" for non-production ids.
pub fn run_value_name(identity: &AppIdentity) -> String {
    crate::desktop_entry::display_name(identity)
}

pub fn autostart_value(identity: &AppIdentity, exe: &str) -> RegValue {
    v(RUN_KEY, Some(&run_value_name(identity)), command_line(exe, &[crate::desktop_entry::START_IN_TRAY_FLAG]))
}

/// Task Manager's flag for our `Run` value: `Some(false)` when the user disabled it there.
pub fn startup_approved(data: Option<&[u8]>) -> Option<bool> {
    data.and_then(|d| d.first()).map(|b| b & 1 == 0)
}

/// `DringgPhoneDesktop.CallLink` / `DringgPhoneDesktop.dev.CallLink` (the folder name is already `[A-Za-z0-9._-]`).
pub fn prog_id(identity: &AppIdentity) -> String {
    format!("{}.CallLink", identity.data_folder_name())
}

/// `Software\<folder>\Capabilities`.
pub fn capabilities_key(identity: &AppIdentity) -> String {
    format!(r"Software\{}\Capabilities", identity.data_folder_name())
}

/// The command a call link opens: `"<exe>" "%1"`.
pub fn open_command(exe: &str) -> String {
    command_line(exe, &["%1"])
}

/// Everything "Make Dringg Phone the handler for call links" writes, in order.
pub fn url_handler_values(identity: &AppIdentity, exe: &str) -> Vec<RegValue> {
    let pid = prog_id(identity);
    let name = run_value_name(identity);
    let cmd = open_command(exe);
    let icon = format!("{},0", quote_arg(exe));
    let caps = capabilities_key(identity);
    let mut out = vec![
        v(format!(r"{CLASSES}\{pid}"), None, "Dringg Phone call link"),
        v(format!(r"{CLASSES}\{pid}"), Some("URL Protocol"), ""),
        v(format!(r"{CLASSES}\{pid}\DefaultIcon"), None, icon.clone()),
        v(format!(r"{CLASSES}\{pid}\shell\open\command"), None, cmd.clone()),
        v(caps.clone(), Some("ApplicationName"), name.clone()),
        v(caps.clone(), Some("ApplicationDescription"), "SIP softphone"),
    ];
    for s in LinkScheme::ALL {
        out.push(v(format!(r"{caps}\URLAssociations"), Some(s.as_str()), pid.clone()));
    }
    out.push(v(REGISTERED_APPLICATIONS, Some(&name), caps));
    // The scheme keys themselves: used by Windows when the user has made no choice for the scheme yet.
    for s in LinkScheme::ALL {
        let k = format!(r"{CLASSES}\{}", s.as_str());
        out.push(v(k.clone(), None, format!("URL:{} link", s.as_str().to_ascii_uppercase())));
        out.push(v(k.clone(), Some("URL Protocol"), ""));
        out.push(v(format!(r"{k}\DefaultIcon"), None, icon.clone()));
        out.push(v(format!(r"{k}\shell\open\command"), None, cmd.clone()));
    }
    out
}

/// `…\UrlAssociations\<scheme>\UserChoice` (value `ProgId`): the user's choice in Default apps.
pub fn user_choice_key(scheme: LinkScheme) -> String {
    format!(r"{URL_ASSOCIATIONS}\{}\UserChoice", scheme.as_str())
}

/// `Software\Classes\<scheme>\shell\open\command`.
pub fn scheme_command_key(scheme: LinkScheme) -> String {
    format!(r"{CLASSES}\{}\shell\open\command", scheme.as_str())
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum SchemeOwner {
    Us,
    OtherApp,
    Nobody,
}

/// Who opens `scheme`: the user's choice wins; without one, the per-user class command.
pub fn scheme_owner(user_choice: Option<&str>, class_command: Option<&str>, our_prog_id: &str, our_command: &str) -> SchemeOwner {
    match user_choice.filter(|c| !c.is_empty()) {
        Some(c) if c.eq_ignore_ascii_case(our_prog_id) => SchemeOwner::Us,
        Some(_) => SchemeOwner::OtherApp,
        None => match class_command {
            Some(c) if c == our_command => SchemeOwner::Us,
            Some(c) if !c.is_empty() => SchemeOwner::OtherApp,
            _ => SchemeOwner::Nobody,
        },
    }
}

/// Microphone privacy ("ConsentStore") keys: the device-wide switch (HKLM), the user's switch and the user's switch for
/// desktop (non-packaged) apps (HKCU). Value `Value` = "Allow" / "Deny".
pub const MIC_CONSENT_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone";
pub const MIC_CONSENT_NONPACKAGED_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone\NonPackaged";

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quoting_table() {
        let rows = [
            (r"C:\Program Files\Dringg\dringg-desktop.exe", r#""C:\Program Files\Dringg\dringg-desktop.exe""#),
            (r"C:\x\", r#""C:\x\\""#),
            (r#"a"b"#, r#""a\"b""#),
            (r#"a\"b"#, r#""a\\\"b""#),
            ("%1", r#""%1""#),
        ];
        for (arg, want) in rows {
            assert_eq!(quote_arg(arg), want, "{arg}");
        }
        assert_eq!(command_line(r"C:\Users\Ann Lee\AppData\Local\Dringg\dringg-desktop.exe", &["--start-in-tray"]), r#""C:\Users\Ann Lee\AppData\Local\Dringg\dringg-desktop.exe" "--start-in-tray""#);
    }

    #[test]
    fn autostart_value_exact() {
        let exe = r"C:\Program Files\Dringg Phone\dringg-desktop.exe";
        assert_eq!(
            autostart_value(&AppIdentity::production(), exe),
            RegValue { key: r"Software\Microsoft\Windows\CurrentVersion\Run".into(), name: Some("Dringg Phone".into()), data: r#""C:\Program Files\Dringg Phone\dringg-desktop.exe" "--start-in-tray""#.into() }
        );
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        assert_eq!(autostart_value(&dev, exe).name.as_deref(), Some("Dringg Phone (org.dringg.phone.desktop.dev)"));
        assert_eq!(startup_approved(Some(&[2, 0, 0])), Some(true));
        assert_eq!(startup_approved(Some(&[3, 0, 0])), Some(false));
        assert_eq!(startup_approved(Some(&[6])), Some(true));
        assert_eq!(startup_approved(None), None);
    }

    #[test]
    fn url_handler_values_exact() {
        let exe = r"C:\Program Files\Dringg Phone\dringg-desktop.exe";
        let vals = url_handler_values(&AppIdentity::production(), exe);
        let q = r#""C:\Program Files\Dringg Phone\dringg-desktop.exe""#;
        let cmd = format!(r#"{q} "%1""#);
        let find = |key: &str, name: Option<&str>| vals.iter().find(|v| v.key == key && v.name.as_deref() == name).map(|v| v.data.clone());
        assert_eq!(find(r"Software\Classes\DringgPhoneDesktop.CallLink", None).as_deref(), Some("Dringg Phone call link"));
        assert_eq!(find(r"Software\Classes\DringgPhoneDesktop.CallLink", Some("URL Protocol")).as_deref(), Some(""));
        assert_eq!(find(r"Software\Classes\DringgPhoneDesktop.CallLink\shell\open\command", None), Some(cmd.clone()));
        assert_eq!(find(r"Software\Classes\DringgPhoneDesktop.CallLink\DefaultIcon", None), Some(format!("{q},0")));
        assert_eq!(find(r"Software\DringgPhoneDesktop\Capabilities\URLAssociations", Some("tel")).as_deref(), Some("DringgPhoneDesktop.CallLink"));
        assert_eq!(find(r"Software\RegisteredApplications", Some("Dringg Phone")).as_deref(), Some(r"Software\DringgPhoneDesktop\Capabilities"));
        for s in ["sip", "sips", "tel"] {
            assert_eq!(find(&format!(r"Software\Classes\{s}\shell\open\command"), None), Some(cmd.clone()), "{s}");
            assert_eq!(find(&format!(r"Software\Classes\{s}"), Some("URL Protocol")).as_deref(), Some(""));
        }
        assert_eq!(vals.len(), 6 + 3 + 1 + 3 * 4);
        assert!(vals.iter().all(|v| !v.key.starts_with("HKEY") && !v.key.contains("HKLM")), "per user only");
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        assert_eq!(prog_id(&dev), "DringgPhoneDesktop.dev.CallLink");
        assert_eq!(capabilities_key(&dev), r"Software\DringgPhoneDesktop.dev\Capabilities");
        assert_eq!(user_choice_key(LinkScheme::Tel), r"Software\Microsoft\Windows\Shell\Associations\UrlAssociations\tel\UserChoice");
    }

    #[test]
    fn scheme_owner_table() {
        use SchemeOwner::*;
        let (pid, cmd) = ("DringgPhoneDesktop.CallLink", r#""C:\x.exe" "%1""#);
        assert_eq!(scheme_owner(Some(pid), None, pid, cmd), Us);
        assert_eq!(scheme_owner(Some("dringgphonedesktop.calllink"), None, pid, cmd), Us);
        assert_eq!(scheme_owner(Some("Skype.tel"), Some(cmd), pid, cmd), OtherApp, "the user's choice wins");
        assert_eq!(scheme_owner(None, Some(cmd), pid, cmd), Us);
        assert_eq!(scheme_owner(Some(""), Some(cmd), pid, cmd), Us);
        assert_eq!(scheme_owner(None, Some(r#""C:\other.exe" "%1""#), pid, cmd), OtherApp);
        assert_eq!(scheme_owner(None, None, pid, cmd), Nobody);
    }
}
