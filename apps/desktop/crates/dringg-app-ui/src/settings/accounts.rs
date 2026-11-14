//! Settings ▸ Accounts: the account list (status pill, enable/disable switch, Edit, Delete with confirmation) and the
//! add/edit form (labels above inputs, explicit Save). All rules are `presentation::account_form::AccountForm`
//! (core crate): required fields and core limits, TLS availability text, the SRTP opt-in toggle only for non-TLS + SRTP,
//! password never pre-filled; the core's own error is shown inline. Escape closes the form / the confirmation.

use crate::app::{intents, AppModel, DringgApp};
use crate::widgets::Density;
use dringg_app_core::presentation::app_status;
use crate::widgets::{self, caption, choice_group, notice_line, probed, section_title, state_pill, text, Choice, IconName};
use dringg_app_core::design::{color, radius, space, typography};
use dringg_app_core::domain::{PresentableError, StoredSrtp, StoredTransport, Uuid};
use dringg_app_core::presentation::account_form::{AccountForm, Field, SignallingSecurity};
use dringg_app_core::storage::AccountStorageMode;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::checkbox::Checkbox;
use gpui_kit::component::input::{Input, InputState};
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{ActiveTheme, Disableable};
use gpui_kit::*;

pub struct FormInputs {
    pub display_name: Entity<InputState>,
    pub username: Entity<InputState>,
    pub domain: Entity<InputState>,
    pub password: Entity<InputState>,
    pub auth_username: Entity<InputState>,
    pub outbound_proxy: Entity<InputState>,
    pub expiry: Entity<InputState>,
}

pub struct FormSheet {
    /// Choices (transport, SRTP, opt-in) and identity; the text fields live in `inputs` and are merged by `form()`.
    pub base: AccountForm,
    pub inputs: FormInputs,
    pub show_problems: bool,
    pub saving: bool,
    pub error: Option<PresentableError>,
}

pub struct AccountsPane {
    model: Entity<AppModel>,
    pub sheet: Option<FormSheet>,
    pub confirm_delete: Option<Uuid>,
    pub error: Option<PresentableError>,
    _sub: Subscription,
}

fn new_input(window: &mut Window, cx: &mut Context<AccountsPane>, value: &str, placeholder: &str, masked: bool) -> Entity<InputState> {
    let value = value.to_string();
    let placeholder = placeholder.to_string();
    cx.new(|cx| {
        let mut s = InputState::new(window, cx).placeholder(placeholder).masked(masked);
        if !value.is_empty() {
            s.set_value(value, window, cx);
        }
        s
    })
}

impl AccountsPane {
    pub fn new(_window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<DringgApp>().model.clone();
        let sub = cx.observe(&model, |_, _, cx| cx.notify());
        AccountsPane { model, sheet: None, confirm_delete: None, error: None, _sub: sub }
    }

    fn tls(&self, cx: &App) -> (bool, Option<String>) {
        let meta = &self.model.read(cx).meta;
        (meta.tls.is_available(), meta.tls_unavailable_reason())
    }

    fn open_form(&mut self, base: AccountForm, window: &mut Window, cx: &mut Context<Self>) {
        let inputs = FormInputs {
            display_name: new_input(window, cx, &base.display_name, "Optional", false),
            username: new_input(window, cx, &base.username, "e.g. 1003", false),
            domain: new_input(window, cx, &base.domain, "sip.example.com[:port]", false),
            // Never pre-filled: an edit keeps the saved password when this stays empty.
            password: new_input(window, cx, "", base.password_placeholder(), true),
            auth_username: new_input(window, cx, &base.auth_username, "Optional (defaults to the user name)", false),
            outbound_proxy: new_input(window, cx, &base.outbound_proxy, "Optional", false),
            expiry: new_input(window, cx, &base.expiry, "Default", false),
        };
        inputs.username.update(cx, |i, cx| i.focus(window, cx));
        self.confirm_delete = None;
        self.sheet = Some(FormSheet { base, inputs, show_problems: false, saving: false, error: None });
        cx.notify();
    }

    pub fn add(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let (tls, why) = self.tls(cx);
        self.open_form(AccountForm::new(tls, why), window, cx);
    }

    pub fn edit(&mut self, profile: Uuid, window: &mut Window, cx: &mut Context<Self>) {
        let (tls, why) = self.tls(cx);
        let Some(p) = self.model.read(cx).state.profiles.iter().find(|p| p.id() == profile).cloned() else { return };
        self.open_form(AccountForm::editing(&p.settings, tls, why), window, cx);
    }

    pub fn close_sheet(&mut self, _window: &mut Window, cx: &mut Context<Self>) {
        self.sheet = None;
        self.confirm_delete = None;
        cx.notify();
    }

    /// The form with the current text of the inputs.
    pub fn form(&self, cx: &App) -> Option<AccountForm> {
        let s = self.sheet.as_ref()?;
        let v = |e: &Entity<InputState>| e.read(cx).value().to_string();
        let mut f = s.base.clone();
        f.display_name = v(&s.inputs.display_name);
        f.username = v(&s.inputs.username);
        f.domain = v(&s.inputs.domain);
        f.password = v(&s.inputs.password);
        f.auth_username = v(&s.inputs.auth_username);
        f.outbound_proxy = v(&s.inputs.outbound_proxy);
        f.expiry = v(&s.inputs.expiry);
        Some(f)
    }

    fn update_base(&mut self, cx: &mut Context<Self>, f: impl FnOnce(&mut AccountForm)) {
        if let Some(s) = self.sheet.as_mut() {
            f(&mut s.base);
            s.error = None;
        }
        cx.notify();
    }

    pub fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(form) = self.form(cx) else { return };
        let Some(sheet) = self.sheet.as_mut() else { return };
        if sheet.saving {
            return;
        }
        if !form.can_save() {
            sheet.show_problems = true;
            cx.notify();
            return;
        }
        sheet.saving = true;
        sheet.error = None;
        let id = cx.global::<DringgApp>().ids.new_uuid();
        let settings = form.settings(id);
        let password = (!form.password.is_empty()).then(|| form.password.clone());
        intents::run_in(
            window,
            cx,
            move |store| store.save_account(&settings, password.as_deref()),
            |this: &mut Self, err, window, cx| {
                match err {
                    None => this.close_sheet(window, cx),
                    Some(e) => {
                        if let Some(s) = this.sheet.as_mut() {
                            s.saving = false;
                            s.error = Some(e);
                        }
                    }
                }
                cx.notify();
            },
        );
        cx.notify();
    }

    fn set_enabled(&mut self, profile: Uuid, enabled: bool, cx: &mut Context<Self>) {
        intents::run(cx, move |s| s.set_account_enabled(enabled, profile), |this: &mut Self, err, cx| {
            this.error = err;
            cx.notify();
        });
    }

    fn delete(&mut self, profile: Uuid, cx: &mut Context<Self>) {
        self.confirm_delete = None;
        intents::run(cx, move |s| s.delete_account(profile), |this: &mut Self, err, cx| {
            this.error = err;
            cx.notify();
        });
        cx.notify();
    }

    fn field(&self, id: &'static str, label: &'static str, input: &Entity<InputState>, problem: Option<String>, window: &Window, cx: &App) -> AnyElement {
        let mut col = div()
            .flex()
            .flex_col()
            .gap(px(2.))
            .child(text(typography::LABEL, label))
            .child(probed(id, Input::new(input).id(id).aria_label(label), window, cx));
        if let Some(p) = problem {
            col = col.child(notice_line(ElementId::Name(format!("{id}-problem").into()), color::STATE_ERROR, IconName::TriangleAlert, p, Role::Alert, cx));
        }
        col.into_any_element()
    }

    fn render_form(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let sheet = self.sheet.as_ref().expect("form open");
        let form = self.form(cx).expect("form open");
        let problem = |f: Field| if sheet.show_problems { form.problem(f) } else { None };
        let view = cx.entity().downgrade();
        let v2 = view.clone();
        let transport_choices = StoredTransport::ALL
            .iter()
            .map(|t| Choice { id: format!("transport-{}", t.label().to_lowercase()).into(), title: t.label().into(), selected: form.transport == *t, enabled: form.is_transport_selectable(*t) })
            .collect();
        let srtp_choices = StoredSrtp::ALL
            .iter()
            .map(|s| Choice { id: format!("srtp-{}", s.label().to_lowercase()).into(), title: s.label().into(), selected: form.srtp == *s, enabled: true })
            .collect();
        let title = if form.editing_id.is_some() { "Edit account" } else { "Add account" };
        let save = Button::new("form-save")
            .label(if sheet.saving { "Saving\u{2026}" } else { "Save" })
            .primary()
            .dense()
            .disabled(sheet.saving)
            .on_click(cx.listener(|this, _, window, cx| this.save(window, cx)));
        let cancel = Button::new("form-cancel").label("Cancel").dense().on_click(cx.listener(|this, _, window, cx| this.close_sheet(window, cx)));
        // Header with the actions first: the form is taller than the compact window; Save never scrolls away.
        let header = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(space::S2))
            .child(div().flex_1().child(text(typography::TITLE, title)))
            .child(cancel)
            .child(probed("form-save", save, window, cx));
        let mut col = div()
            .id("account-form")
            .role(Role::Form)
            .aria_label(title)
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .child(header);
        if let Some(e) = &sheet.error {
            col = col.child(notice_line("form-error", color::STATE_ERROR, IconName::TriangleAlert, format!("{}: {}", e.title, dringg_app_core::presentation::text::sanitize(&e.detail, 300)), Role::Alert, cx));
        }
        col = col
            .child(self.field("field-username", "User name", &sheet.inputs.username, problem(Field::Username), window, cx))
            .child(self.field("field-domain", "Server (domain)", &sheet.inputs.domain, problem(Field::Domain), window, cx))
            .child(self.field("field-password", "Password", &sheet.inputs.password, None, window, cx))
            .child(section_title("Transport", cx))
            .child(choice_group("transport", "Transport", transport_choices, window, cx, move |i, _, cx| {
                if let Some(v) = view.upgrade() {
                    v.update(cx, |p, cx| p.update_base(cx, |f| f.transport = StoredTransport::ALL[i]));
                }
            }))
            .child(caption(SignallingSecurity::make(form.transport).text, cx));
        if !form.tls_available {
            col = col.child(widgets::status_line("tls-unavailable", form.tls_unavailable_explanation(), caption(form.tls_unavailable_explanation(), cx)));
        }
        if let Some(p) = problem(Field::Transport) {
            col = col.child(notice_line("transport-problem", color::STATE_ERROR, IconName::TriangleAlert, p, Role::Alert, cx));
        }
        col = col.child(section_title("Media encryption (SRTP)", cx)).child(choice_group("srtp", "Media encryption (SRTP)", srtp_choices, window, cx, move |i, _, cx| {
            if let Some(v) = v2.upgrade() {
                v.update(cx, |p, cx| p.update_base(cx, |f| f.srtp = StoredSrtp::ALL[i]));
            }
        }));
        if form.srtp_needs_insecure_opt_in() {
            let checked = form.allow_insecure_srtp;
            col = col
                .child(probed(
                    "srtp-optin",
                    Checkbox::new("srtp-optin")
                        .label("Allow SRTP keys over unencrypted signalling")
                        .checked(checked)
                        .on_click(cx.listener(move |this, c: &bool, _, cx| {
                            let c = *c;
                            this.update_base(cx, |f| f.allow_insecure_srtp = c)
                        })),
                    window,
                    cx,
                ))
                .child(notice_line("srtp-warning", color::STATE_WARN, IconName::TriangleAlert, AccountForm::INSECURE_SRTP_WARNING, Role::Note, cx));
        }
        if let Some(p) = problem(Field::Srtp) {
            col = col.child(notice_line("srtp-problem", color::STATE_ERROR, IconName::TriangleAlert, p, Role::Alert, cx));
        }
        col = col
            .child(section_title("Optional", cx))
            .child(self.field("field-display-name", "Display name", &sheet.inputs.display_name, problem(Field::DisplayName), window, cx))
            .child(self.field("field-auth-username", "Authentication name", &sheet.inputs.auth_username, problem(Field::AuthUsername), window, cx))
            .child(self.field("field-outbound-proxy", "Outbound proxy", &sheet.inputs.outbound_proxy, problem(Field::OutboundProxy), window, cx))
            .child(self.field("field-expiry", "Registration expiry (seconds)", &sheet.inputs.expiry, problem(Field::Expiry), window, cx));
        col.test_support().into_any_element()
    }

    fn render_list(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let s = self.model.read(cx);
        let statuses = app_status::account_statuses(&s.state);
        let session_only = s.meta.account_storage_mode == AccountStorageMode::SessionOnly && s.state.engine == dringg_app_core::state::EngineStatus::Running;
        let mut col = div().id("accounts-list").role(Role::List).aria_label("Accounts").flex().flex_col().gap(px(space::S2));
        if statuses.is_empty() {
            col = col.child(caption("No accounts yet.", cx));
        }
        for (i, a) in statuses.iter().enumerate() {
            let profile = a.profile;
            let row_actions = div()
                .flex()
                .flex_row()
                .gap(px(space::S1))
                .items_center()
                .child(
                    Switch::new(ElementId::Name(format!("account-enabled-{i}").into()))
                        .checked(a.enabled)
                        .accessibility_label(format!("Registered: {}", a.title))
                        .on_click(cx.listener(move |this, on: &bool, _, cx| this.set_enabled(profile, *on, cx))),
                )
                .child(
                    Button::new(ElementId::Name(format!("account-edit-{i}").into()))
                        .label("Edit\u{2026}")
                        .dense()
                        .accessibility_label(format!("Edit {}", a.title))
                        .on_click(cx.listener(move |this, _, window, cx| this.edit(profile, window, cx))),
                )
                .child(probed(
                    if i == 0 { "account-delete-0" } else { "account-delete" },
                    Button::new(ElementId::Name(format!("account-delete-{i}").into()))
                        .label("Delete\u{2026}")
                        .dense()
                        .danger()
                        .accessibility_label(format!("Delete {}", a.title))
                        .on_click(cx.listener(move |this, _, _, cx| {
                            this.confirm_delete = Some(profile);
                            cx.notify();
                        })),
                    window,
                    cx,
                ));
            let mut row = div()
                .id(ElementId::Name(format!("account-row-{i}").into()))
                .role(Role::ListItem)
                .aria_label(format!("{}, {}", a.title, a.pill.text))
                .flex()
                .flex_col()
                .gap(px(space::S1))
                .p(px(space::S2))
                .rounded(px(radius::MD))
                .border_1()
                .border_color(cx.theme().border)
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .justify_between()
                        .gap(px(space::S2))
                        .child(text(typography::BODY, a.title.clone()).overflow_hidden().text_ellipsis())
                        .child(state_pill(ElementId::Name(format!("accounts-pill-{i}").into()), &a.pill, cx)),
                )
                .child(row_actions);
            if self.confirm_delete == Some(profile) {
                row = row.child(
                    div()
                        .id("delete-confirmation")
                        .role(Role::AlertDialog)
                        .aria_label(format!("Delete {}?", a.title))
                        .flex()
                        .flex_col()
                        .gap(px(space::S1))
                        .child(text(typography::BODY, format!("Delete {}? Its saved password is removed too. This cannot be undone.", a.title)))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .gap(px(space::S2))
                                .justify_end()
                                .child(Button::new("cancel-delete").label("Cancel").dense().on_click(cx.listener(|this, _, _, cx| {
                                    this.confirm_delete = None;
                                    cx.notify();
                                })))
                                .child(probed(
                                    "confirm-delete",
                                    Button::new("confirm-delete").label("Delete").dense().danger().on_click(cx.listener(move |this, _, _, cx| this.delete(profile, cx))),
                                    window,
                                    cx,
                                )),
                        )
                        .test_support(),
                );
            }
            col = col.child(row.test_support());
        }
        let add = Button::new("accounts-add").label("Add account\u{2026}").primary().on_click(cx.listener(|this, _, window, cx| this.add(window, cx)));
        let mut out = div().flex().flex_col().gap(px(space::S2)).child(col.test_support()).child(probed("accounts-add", add, window, cx));
        if session_only {
            out = out.child(caption("No database: accounts are kept for this session only.", cx));
        }
        if let Some(e) = &self.error {
            out = out.child(notice_line("accounts-error", color::STATE_ERROR, IconName::TriangleAlert, format!("{}: {}", e.title, e.detail), Role::Alert, cx));
        }
        out.into_any_element()
    }
}

impl Render for AccountsPane {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let body = if self.sheet.is_some() { self.render_form(window, cx) } else { self.render_list(window, cx) };
        div().id("pane-accounts-content").flex().flex_col().gap(px(space::S2)).child(body)
    }
}

/// Small helper for the account pill text used by tests.
pub fn pill_text(cx: &App, index: usize) -> Option<String> {
    let m = cx.global::<DringgApp>().model.read(cx);
    app_status::account_statuses(&m.state).get(index).map(|a| a.pill.text.clone())
}
