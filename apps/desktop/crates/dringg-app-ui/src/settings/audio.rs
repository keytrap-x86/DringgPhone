//! Settings ▸ Audio: microphone and speaker pickers from the engine's device list ("System default" first), the saved
//! preference via `AudioDeviceModel` (core crate), notices for saved devices that are absent. Selecting applies
//! immediately (also mid-call). Rendered as two radio lists (each option a Tab stop).

use crate::app::AppModel;
use crate::widgets::{caption, choice_group, notice_line, section_title, Choice, IconName};
use dringg_app_core::design::{color, space};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::presentation::audio::AudioChoice;
use gpui_kit::*;

fn choices(prefix: &str, list: &[AudioChoice], selected: Option<&dringg_app_core::presentation::audio::AudioDeviceKey>) -> Vec<Choice> {
    list.iter()
        .enumerate()
        .map(|(i, c)| Choice { id: format!("{prefix}-{i}").into(), title: c.title.clone().into(), selected: c.key.as_ref() == selected, enabled: c.connected || c.key.as_ref() == selected })
        .collect()
}

pub fn render(model: &Entity<AppModel>, window: &mut Window, cx: &mut App) -> impl IntoElement {
    let m = model.read(cx);
    let a = m.audio.clone();
    let mut col = div().id("pane-audio-content").flex().flex_col().gap(px(space::S2));
    if !a.loaded {
        return col.child(caption(t(Msg::AudioDevicesAppear), cx));
    }
    let inputs = a.input_choices.clone();
    let outputs = a.output_choices.clone();
    let mic = choices("mic", &inputs, a.preference.input.as_ref());
    let spk = choices("speaker", &outputs, a.preference.output.as_ref());
    let m1 = model.clone();
    let m2 = model.clone();
    col = col
        .child(section_title(t(Msg::Microphone), cx))
        .child(choice_group("microphone", t(Msg::Microphone), mic, window, cx, move |i, _, cx| {
            let key = inputs.get(i).and_then(|c| c.key.clone());
            m1.update(cx, |m, cx| m.audio_job(cx, move |am, s| am.select_input(s, key)));
        }))
        .child(section_title(t(Msg::Speaker), cx))
        .child(choice_group("speaker", t(Msg::Speaker), spk, window, cx, move |i, _, cx| {
            let key = outputs.get(i).and_then(|c| c.key.clone());
            m2.update(cx, |m, cx| m.audio_job(cx, move |am, s| am.select_output(s, key)));
        }));
    for (i, n) in a.notices.iter().enumerate() {
        col = col.child(notice_line(ElementId::Name(format!("audio-notice-{i}").into()), color::STATE_WARN, IconName::TriangleAlert, n.clone(), Role::Status, cx));
    }
    // Windows: microphone access off in the privacy settings (dringg-app-platform `audio::microphone_access`).
    if let Some(dringg_app_platform::audio::MicrophoneAccess::Denied { notice, detail, settings_uri }) = cx.try_global::<crate::os::OsIntegration>().map(|o| o.microphone.clone()) {
        col = col
            .child(notice_line("microphone-access", color::STATE_WARN, IconName::TriangleAlert, tr!(Msg::TitleAndDetail, title = notice, detail = detail), Role::Alert, cx))
            .child(
                gpui_kit::component::button::Button::new("microphone-settings")
                    .label(t(Msg::OpenMicrophoneSettings))
                    .on_click(move |_, _, cx| cx.open_url(settings_uri)),
            );
    }
    if let Some(e) = &a.error {
        col = col.child(notice_line("audio-error", color::STATE_ERROR, IconName::TriangleAlert, tr!(Msg::ErrorLine, title = e.title, detail = e.detail), Role::Alert, cx));
    }
    col.child(caption(t(Msg::AudioChangeAppliesImmediately), cx))
}
