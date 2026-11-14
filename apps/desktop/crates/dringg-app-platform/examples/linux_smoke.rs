//! Container smoke checks of the Linux integrations that need the real environment (no desktop needed):
//!   linux_smoke xdg          autostart + call-link handler writers against $XDG_CONFIG_HOME / $XDG_DATA_HOME
//!   linux_smoke net          one network snapshot from sysfs/procfs (no addresses printed)
//!   linux_smoke watch <secs> the polling path source for <secs>, printing every reported snapshot and whether the
//!                            core's PathChangePolicy would call handle_network_change
//! Used by `tests/linux_container.sh`; prints only, exits 0 unless a check fails. Linux only.

#[cfg(target_os = "linux")]
fn snap_line(s: &dringg_app_core::platform::NetworkPathSnapshot) -> String {
    format!("satisfied={} primary={:?} names={:?} ipv4={} ipv6={}", s.satisfied, s.primary, s.interface_names, s.supports_ipv4, s.supports_ipv6)
}

#[cfg(target_os = "linux")]
fn main() {
    use dringg_app_core::platform::AppIdentity;
    use dringg_app_platform::autostart::{Autostart, AutostartState, SystemAutostart};
    use dringg_app_platform::fsutil;
    use dringg_app_platform::url_handler::{HandlerStatus, SystemRegistrar, UrlHandlerRegistrar};
    use std::path::PathBuf;

    let args: Vec<String> = std::env::args().collect();
    let id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
    let exe = PathBuf::from("/opt/Dringg Phone/dringg-desktop");
    match args.get(1).map(String::as_str) {
        Some("xdg") => {
            let (config, data) = (fsutil::xdg_config_home(), fsutil::xdg_data_home());
            println!("XDG_CONFIG_HOME -> {config:?}\nXDG_DATA_HOME -> {data:?}");
            let a = SystemAutostart::new(id.clone(), exe.clone(), config.clone());
            assert_eq!(a.state(), AutostartState::Disabled);
            a.set_enabled(true).expect("enable");
            assert_eq!(a.state(), AutostartState::Enabled);
            let path = a.linux_path().unwrap();
            println!("--- {}\n{}", path.display(), std::fs::read_to_string(&path).unwrap());
            a.set_enabled(false).expect("disable");
            assert_eq!(a.state(), AutostartState::Disabled);
            assert!(!path.exists());
            println!("autostart: enabled, file written, disabled, file removed: OK");
            let r = SystemRegistrar::new(id, exe, data.clone(), config.clone());
            println!("handler before: {:?}", r.status());
            let after = r.register().expect("register");
            assert_eq!(after, HandlerStatus::Registered);
            println!("handler after: {after:?}");
            let entry = data.unwrap().join("applications/org.dringg.phone.desktop.dev.desktop");
            println!("--- {}\n{}", entry.display(), std::fs::read_to_string(&entry).unwrap());
            let list = config.unwrap().join("mimeapps.list");
            println!("--- {}\n{}", list.display(), std::fs::read_to_string(&list).unwrap());
        }
        Some("net") => println!("{}", snap_line(&dringg_app_platform::network::linux::probe())),
        Some("watch") => {
            let secs: u64 = args.get(2).and_then(|s| s.parse().ok()).unwrap_or(10);
            let src = dringg_app_platform::network::system_path_source();
            let last = std::sync::Mutex::new(None::<dringg_app_core::platform::NetworkPathSnapshot>);
            src.start(Box::new(move |s| {
                let mut l = last.lock().unwrap();
                let trigger = l.as_ref().map(|old| dringg_app_core::intents::PathChangePolicy::should_trigger(old, &s));
                println!("REPORT {} trigger={trigger:?}", snap_line(&s));
                *l = Some(s);
            }));
            std::thread::sleep(std::time::Duration::from_secs(secs));
            src.stop();
        }
        _ => {
            eprintln!("usage: linux_smoke xdg|net|watch <secs>");
            std::process::exit(2);
        }
    }
}

#[cfg(not(target_os = "linux"))]
fn main() {
    eprintln!("linux_smoke: Linux only");
}
