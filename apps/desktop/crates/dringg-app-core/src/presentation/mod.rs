//! Pure functions from state to display models and strings. Views render these and never decide anything themselves.
//! Every remote-controlled string passes through [`text::sanitize`] before it can reach a screen or a notification.

pub mod account_form;
pub mod app_status;
pub mod audio;
pub mod audio_notice;
pub mod call_card;
pub mod call_list;
pub mod call_window;
pub mod dial;
pub mod history_row;
pub mod menu_bar;
pub mod notifications;
pub mod registration;
pub mod ringtone;
pub mod settings;
pub mod state_view;
pub mod text;
pub mod transfer;

pub use state_view::{Icon, StateIcon, StatePresentation};
