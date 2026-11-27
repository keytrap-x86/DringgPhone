//! The Dringg desktop softphone UI on GPUI + gpui-component (GPUI Kit 0.9.1 / gpui-pre 0.3.12).
//!
//! Layering (law, see `apps/desktop/README.md` and `ARCHITECTURE.md` next to this crate): views render display models
//! from `dringg_app_core::presentation` (compositions live in `presentation::app_status`) and call intents; every blocking
//! intent runs on the serial intent queue ([`app::intents`]); state reaches the UI thread through [`app::AppModel`].
#![forbid(unsafe_code)]

pub mod app;
pub mod autopilot;
pub mod calls;
pub mod call_window;
pub mod contacts;
pub mod dial;
pub mod history;
pub mod main_window;
pub mod os;
pub mod platform;
pub mod settings;
pub mod transfer;
pub mod theme;
pub mod widgets;
