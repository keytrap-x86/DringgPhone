//! Operating-system integrations of the Dringg desktop softphone, WITHOUT any GPUI dependency, so every OS's code can be
//! type-checked from any host (`cargo check --target x86_64-pc-windows-msvc -p dringg-app-platform`).
//! The UI crate only wires these in (`dringg_app_ui::os::OsIntegration`).
//!
//! It implements the core crate's platform traits (`NetworkPathSource`, `WakeSource`, `AudioHardwareSource`,
//! `Notifier`) and the integrations the core has no trait for (single instance, call links, autostart, URL-handler
//! registration, tray). Pure logic (parsers, protocol, content generators, decisions) is OS-independent and unit-tested
//! on every host; each OS-specific module starts with its OS APIs and verification status:
//!
//! - RUN on macOS = executed here (unit/integration tests);
//! - RUN-container = executed in the Linux container (Ubuntu 24.04);
//! - TYPE-CHECKED = `cargo check`/`clippy` for that target succeeded;
//! - UNVERIFIED AT RUNTIME = never executed on that OS.
//!
//! `unsafe` appears only in the Windows FFI modules (`win`, `instance::windows`, `network::windows`, `wake`), each
//! block with a `// SAFETY:` comment.

pub mod audio;
pub mod autostart;
pub mod desktop_entry;
pub mod dns;
pub mod foreground;
pub mod fsutil;
pub mod instance;
pub mod links;
pub mod linux_desktop;
pub mod locale;
pub mod network;
pub mod notify;
pub mod registry_model;
pub mod ringtone;
pub mod tray;
pub mod url_handler;
pub mod wake;
#[cfg(windows)]
pub mod win;

/// The OS this build integrates with (for the settings rows and the README matrix).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum HostOs {
    Windows,
    Linux,
    /// Development only: integrations with effects outside the process are not provided.
    MacOsDev,
    Other,
}

pub const HOST_OS: HostOs = if cfg!(windows) {
    HostOs::Windows
} else if cfg!(target_os = "linux") {
    HostOs::Linux
} else if cfg!(target_os = "macos") {
    HostOs::MacOsDev
} else {
    HostOs::Other
};
