//! GUI-independent core of the Dringg desktop softphone.
//!
//! Everything the user sees is decided here (state, reducer, presentation, design tokens); a GUI crate only renders
//! display models and forwards intents. Ported from the macOS reference app (`apps/macos`), see the crate README.
//!
//! Module map: [`domain`] types, [`engine`] trait, [`state`] + [`reducer`], [`intents`] (user actions against an
//! engine), [`presentation`] (pure display models), [`design`] tokens, [`platform`] traits with fakes, [`storage`].
#![forbid(unsafe_code)]

pub mod design;
pub mod contacts;
pub mod domain;
pub mod engine;
pub mod i18n;
pub mod intents;
pub mod platform;
pub mod presentation;
pub mod reducer;
pub mod state;
pub mod storage;
