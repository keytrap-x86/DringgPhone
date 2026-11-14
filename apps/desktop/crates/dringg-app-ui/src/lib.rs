//! The Dringg desktop softphone UI on GPUI + gpui-component (GPUI Kit 0.9.1 / gpui-pre 0.3.12).
//!
//! Layering (law, see `apps/desktop/README.md` and `ARCHITECTURE.md` next to this crate): views render display models
//! from `dringg_app_core::presentation` (and the few compositions in [`view_model`]) and call intents; every blocking
//! intent runs on the serial intent queue ([`app::intents`]); state reaches the UI thread through [`app::AppModel`].
#![forbid(unsafe_code)]

pub mod app;
pub mod autopilot;
pub mod calls;
pub mod dial;
pub mod main_window;
pub mod platform;
pub mod settings;
pub mod theme;
pub mod view_model;
pub mod widgets;
