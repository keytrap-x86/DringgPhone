//! Local address book. Rules and persistence transactions live in `ContactsModel`; all model/file work runs on
//! the serial intent queue. Native pickers return paths only. Call places a call through the existing dial account.

use crate::app::{intents, DringgApp};
use crate::platform::contacts_file;
use crate::theme::tokens;
use crate::widgets::{self, caption, probed, text, Density, IconName};
use dringg_app_core::contacts::{Contact, ContactDraft, ContactsError, ContactsModel};
use dringg_app_core::design::{color, radius, space, typography};
use dringg_app_core::domain::{AccountId, CallId, Event, PresenceState, PresentableError, Uuid};
use dringg_app_core::intents::{presence_account, ContactsPresence, PresenceSnapshot, MAX_CONTACT_PRESENCE};
use futures::channel::mpsc::unbounded;
use futures::StreamExt;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::{tn, tr};
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState, Textarea, TextareaState};
use gpui_kit::component::{ActiveTheme, Disableable};
use gpui_kit::*;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

pub enum ContactsEvent {
    Call(String),
    CallPlaced,
}

#[derive(Clone, Debug, Default)]
pub struct ContactsSnapshot {
    pub rows: Vec<Contact>,
    pub total: usize,
    pub loaded: bool,
    pub error: Option<ContactsError>,
}

impl ContactsSnapshot {
    fn of(model: &ContactsModel, query: &str) -> Self {
        Self { rows: model.search(query), total: model.contacts().len(), loaded: model.loaded(), error: None }
    }
}

pub struct ContactForm {
    pub id: Option<Uuid>,
    pub name: Entity<InputState>,
    pub address: Entity<InputState>,
    pub email: Entity<InputState>,
    pub notes: Entity<TextareaState>,
}

#[derive(PartialEq, Eq)]
struct PresenceRequest {
    account: Option<AccountId>,
    revision: u64,
    contacts: Vec<(Uuid, String)>,
}

pub struct ContactsView {
    presence: Arc<Mutex<ContactsPresence>>,
    pub availability: PresenceSnapshot,
    presence_active: bool,
    selected_profile: Option<Uuid>,
    presence_request: Option<PresenceRequest>,
    presence_sequence: u64,
    book: Arc<Mutex<ContactsModel>>,
    pub snap: ContactsSnapshot,
    pub search: Entity<InputState>,
    pub form: Option<ContactForm>,
    pub confirm_delete: Option<Contact>,
    pub notice: Option<String>,
    pub call_error: Option<PresentableError>,
    pub placing: bool,
    busy: bool,
    picking: bool,
    visible: usize,
    snapshot_sequence: u64,
    focus: FocusHandle,
    return_focus: Option<FocusHandle>,
    _subs: Vec<Subscription>,
}

impl EventEmitter<ContactsEvent> for ContactsView {}

impl ContactsView {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let book = cx.global::<DringgApp>().contacts.clone();
        let presence = Arc::new(Mutex::new(ContactsPresence::default()));
        let model = cx.global::<DringgApp>().model.clone();
        let model_sub = cx.observe(&model, |this: &mut Self, _, cx| this.refresh_presence(cx));
        let (tx, mut rx) = unbounded::<Event>();
        let close_events = tx.clone();
        cx.global::<DringgApp>().store.subscribe_events(Arc::new(move |event| {
            !tx.is_closed() && (!matches!(event, Event::Presence { .. }) || tx.unbounded_send(event.clone()).is_ok())
        }));
        cx.spawn(async move |this, cx| {
            while let Some(event) = rx.next().await {
                if this.update(cx, |this, cx| this.presence_event(event, cx)).is_err() { break; }
            }
        }).detach();
        let release_sub = cx.on_release(move |this: &mut Self, cx| {
            close_events.close_channel();
            let presence = this.presence.clone();
            intents::submit(cx, move |store| presence.lock().unwrap_or_else(|p| p.into_inner()).clear(store));
        });
        let search = cx.new(|cx| InputState::new(window, cx).placeholder(t(Msg::ContactsSearch)));
        let sub = cx.subscribe(&search, |this: &mut Self, _, event: &InputEvent, cx| {
            if matches!(event, InputEvent::Change) {
                this.search_changed(cx);
            }
        });
        let mut view = Self {
            presence,
            availability: PresenceSnapshot::new(),
            presence_active: false,
            selected_profile: None,
            presence_request: None,
            presence_sequence: 0,
            book,
            snap: ContactsSnapshot::default(),
            search,
            form: None,
            confirm_delete: None,
            notice: None,
            call_error: None,
            placing: false,
            busy: false,
            picking: false,
            visible: 50,
            snapshot_sequence: 0,
            focus: cx.focus_handle(),
            return_focus: None,
            _subs: vec![sub, model_sub, release_sub],
        };
        view.reload(cx);
        view
    }

    fn reload(&mut self, cx: &mut Context<Self>) {
        self.job(cx, |m| {
            if !m.loaded() {
                m.load()?;
            }
            Ok(None)
        });
    }

    pub fn set_presence_context(&mut self, active: bool, selected: Option<Uuid>, cx: &mut Context<Self>) {
        self.presence_active = active;
        self.selected_profile = selected;
        self.refresh_presence(cx);
    }

    fn refresh_presence(&mut self, cx: &mut Context<Self>) {
        let state = &cx.global::<DringgApp>().model.read(cx).state;
        let account = (self.presence_active && self.snap.loaded).then(|| presence_account(state, self.selected_profile)).flatten();
        let contacts: Vec<_> = if account.is_some() { self.snap.rows.iter().take(MAX_CONTACT_PRESENCE).cloned().collect() } else { Vec::new() };
        let request = PresenceRequest { account, revision: state.presence_revision, contacts: contacts.iter().map(|c| (c.id, c.address.clone())).collect() };
        if self.presence_request.as_ref() == Some(&request) { return; }
        self.presence_request = Some(request);
        self.presence_sequence += 1;
        let sequence = self.presence_sequence;
        self.availability.clear();
        let presence = self.presence.clone();
        let selected = self.selected_profile;
        let active = self.presence_active && self.snap.loaded;
        intents::run(cx, move |store| {
            let mut presence = presence.lock().unwrap_or_else(|p| p.into_inner());
            presence.reconcile(store, &contacts, selected, active);
            presence.snapshot()
        }, move |this: &mut Self, snapshot, cx| {
            if sequence == this.presence_sequence { this.availability = snapshot; cx.notify(); }
        });
        cx.notify();
    }

    fn presence_event(&mut self, event: Event, cx: &mut Context<Self>) {
        let presence = self.presence.clone();
        self.presence_sequence += 1;
        let sequence = self.presence_sequence;
        intents::run(cx, move |store| {
            let mut presence = presence.lock().unwrap_or_else(|p| p.into_inner());
            presence.apply(store, &event);
            presence.snapshot()
        }, move |this: &mut Self, snapshot, cx| {
            if sequence == this.presence_sequence { this.availability = snapshot; cx.notify(); }
        });
    }

    fn search_changed(&mut self, cx: &mut Context<Self>) {
        self.visible = 50;
        self.snapshot_sequence += 1;
        let sequence = self.snapshot_sequence;
        let query = self.search.read(cx).value().to_string();
        let book = self.book.clone();
        intents::run(cx, move |_| {
            let model = book.lock().unwrap_or_else(|p| p.into_inner());
            ContactsSnapshot::of(&model, &query)
        }, move |this: &mut Self, snap, cx| {
            if sequence != this.snapshot_sequence { return; }
            this.snap.rows = snap.rows;
            this.snap.total = snap.total;
            this.snap.loaded = snap.loaded;
            this.refresh_presence(cx);
            cx.notify();
        });
    }

    fn apply_snapshot(&mut self, snap: ContactsSnapshot, sequence: u64, cx: &mut Context<Self>) {
        if sequence == self.snapshot_sequence {
            self.snap = snap;
        } else {
            self.snap.total = snap.total;
            self.snap.loaded = snap.loaded;
            // A search changed while this operation ran. Re-read with the current query so older work cannot
            // replace a newer filter, including when completion callbacks arrive in a different order.
            self.search_changed(cx);
        }
        self.refresh_presence(cx);
    }

    fn job(&mut self, cx: &mut Context<Self>, work: impl FnOnce(&mut ContactsModel) -> Result<Option<String>, ContactsError> + Send + 'static) {
        if self.busy {
            return;
        }
        self.busy = true;
        self.snap.error = None;
        self.notice = None;
        self.snapshot_sequence += 1;
        let sequence = self.snapshot_sequence;
        let query = self.search.read(cx).value().to_string();
        let book = self.book.clone();
        intents::run(cx, move |_| {
            let mut model = book.lock().unwrap_or_else(|p| p.into_inner());
            let result = work(&mut model);
            (result, ContactsSnapshot::of(&model, &query))
        }, move |this: &mut Self, (result, snap), cx| {
            this.busy = false;
            this.apply_snapshot(snap, sequence, cx);
            match result {
                Ok(notice) => this.notice = notice,
                Err(error) => this.snap.error = Some(error),
            }
            cx.notify();
        });
        cx.notify();
    }

    pub fn open_form(&mut self, contact: Option<Contact>, window: &mut Window, cx: &mut Context<Self>) {
        if self.busy || self.placing || !self.snap.loaded {
            return;
        }
        let draft = contact.as_ref().map(ContactDraft::from).unwrap_or_default();
        let input = |value: String, window: &mut Window, cx: &mut Context<Self>| {
            cx.new(|cx| {
                let mut input = InputState::new(window, cx);
                input.set_value(value, window, cx);
                input
            })
        };
        self.return_focus = window.focused(cx);
        let form = ContactForm {
            id: contact.map(|c| c.id),
            name: input(draft.name, window, cx),
            address: input(draft.address, window, cx),
            email: input(draft.email, window, cx),
            notes: cx.new(|cx| {
                let mut notes = TextareaState::new(window, cx);
                notes.set_value(draft.notes, window, cx);
                notes
            }),
        };
        form.name.update(cx, |input, cx| input.focus(window, cx));
        self.form = Some(form);
        self.confirm_delete = None;
        self.snap.error = None;
        self.notice = None;
        cx.notify();
    }

    pub fn close_sheet(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.busy {
            return;
        }
        if self.form.take().is_none() && self.confirm_delete.take().is_none() {
            return;
        }
        self.confirm_delete = None;
        self.snap.error = None;
        if let Some(focus) = self.return_focus.take() {
            focus.focus(window, cx);
        } else {
            self.focus.focus(window, cx);
        }
        cx.notify();
    }

    pub fn save(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.busy {
            return;
        }
        let Some(form) = &self.form else { return };
        let draft = ContactDraft {
            name: form.name.read(cx).value().to_string(),
            address: form.address.read(cx).value().to_string(),
            email: form.email.read(cx).value().to_string(),
            notes: form.notes.read(cx).value().to_string(),
        };
        let id = form.id;
        let query = self.search.read(cx).value().to_string();
        let book = self.book.clone();
        self.busy = true;
        self.snap.error = None;
        self.snapshot_sequence += 1;
        let sequence = self.snapshot_sequence;
        intents::run_in(window, cx, move |_| {
            let mut model = book.lock().unwrap_or_else(|p| p.into_inner());
            let result = match id {
                Some(id) => model.update(id, draft),
                None => model.create(draft),
            };
            (result, ContactsSnapshot::of(&model, &query))
        }, move |this: &mut Self, (result, snap), window, cx| {
            this.busy = false;
            this.apply_snapshot(snap, sequence, cx);
            match result {
                Ok(_) => {
                    this.close_sheet(window, cx);
                    this.notice = Some(t(Msg::ContactSaved));
                }
                Err(error) => this.snap.error = Some(error),
            }
            cx.notify();
        });
        cx.notify();
    }

    fn ask_delete(&mut self, contact: Contact, window: &mut Window, cx: &mut Context<Self>) {
        self.return_focus = window.focused(cx);
        self.confirm_delete = Some(contact);
        self.snap.error = None;
        self.notice = None;
        self.focus.focus(window, cx);
        cx.notify();
    }

    fn delete(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(contact) = self.confirm_delete.as_ref() else { return };
        if self.busy { return; }
        let id = contact.id;
        let query = self.search.read(cx).value().to_string();
        let book = self.book.clone();
        self.busy = true;
        self.snap.error = None;
        self.snapshot_sequence += 1;
        let sequence = self.snapshot_sequence;
        intents::run_in(window, cx, move |_| {
            let mut model = book.lock().unwrap_or_else(|p| p.into_inner());
            let result = model.delete(id);
            (result, ContactsSnapshot::of(&model, &query))
        }, move |this: &mut Self, (result, snap), window, cx| {
            this.busy = false;
            this.apply_snapshot(snap, sequence, cx);
            match result {
                Ok(()) => {
                    this.confirm_delete = None;
                    this.return_focus = None;
                    this.focus.focus(window, cx);
                    this.notice = Some(t(Msg::ContactDeleted));
                }
                Err(error) => this.snap.error = Some(error),
            }
            cx.notify();
        });
        cx.notify();
    }

    pub fn import_path(&mut self, path: PathBuf, cx: &mut Context<Self>) {
        self.job(cx, move |model| {
            let csv = contacts_file::read_csv(&path)?;
            let result = model.import_csv(&csv)?;
            Ok(Some(tr!(Msg::ContactsImported, imported = result.imported, skipped = result.skipped)))
        });
    }

    pub fn export_path(&mut self, path: PathBuf, cx: &mut Context<Self>) {
        let identity = cx.global::<DringgApp>().identity.clone();
        let protected_path = crate::platform::dirs::data_base_dir().map(|base| identity.data_directory(&base).join(contacts_file::FILE_NAME));
        self.job(cx, move |model| {
            contacts_file::write_csv(&path, &model.export_csv()?, protected_path.as_deref())?;
            Ok(Some(t(Msg::ContactsExported)))
        });
    }

    fn call(&mut self, destination: String, cx: &mut Context<Self>) {
        if self.busy || self.placing { return; }
        self.placing = true;
        self.call_error = None;
        cx.emit(ContactsEvent::Call(destination));
        cx.notify();
    }

    pub fn finish_call(&mut self, result: Result<CallId, PresentableError>, cx: &mut Context<Self>) {
        self.placing = false;
        match result {
            Ok(_) => cx.emit(ContactsEvent::CallPlaced),
            Err(error) => self.call_error = Some(error),
        }
        cx.notify();
    }

    fn choose_import(&mut self, cx: &mut Context<Self>) {
        if self.picking || self.busy { return; }
        self.picking = true;
        let picker = cx.prompt_for_paths(PathPromptOptions { files: true, directories: false, multiple: false, prompt: Some(t(Msg::ContactsImport).into()) });
        cx.spawn(async move |this, cx| {
            let result = picker.await;
            let _ = this.update(cx, |this, cx| {
                this.picking = false;
                match result {
                    Ok(Ok(Some(paths))) => {
                        if let Some(path) = paths.into_iter().next() { this.import_path(path, cx); }
                    }
                    Ok(Ok(None)) => {},
                    Ok(Err(error)) => this.snap.error = Some(ContactsError::Storage(error.to_string())),
                    Err(_) => this.snap.error = Some(ContactsError::Storage(t(Msg::ContactsPickerFailed))),
                }
                cx.notify();
            });
        }).detach();
        cx.notify();
    }

    fn choose_export(&mut self, cx: &mut Context<Self>) {
        if self.picking || self.busy { return; }
        self.picking = true;
        let dir = crate::platform::dirs::data_base_dir().unwrap_or_else(|| PathBuf::from("."));
        let picker = cx.prompt_for_new_path(&dir, Some("contacts-export.csv"));
        cx.spawn(async move |this, cx| {
            let result = picker.await;
            let _ = this.update(cx, |this, cx| {
                this.picking = false;
                match result {
                    Ok(Ok(Some(path))) => this.export_path(path, cx),
                    Ok(Ok(None)) => {},
                    Ok(Err(error)) => this.snap.error = Some(ContactsError::Storage(error.to_string())),
                    Err(_) => this.snap.error = Some(ContactsError::Storage(t(Msg::ContactsPickerFailed))),
                }
                cx.notify();
            });
        }).detach();
        cx.notify();
    }

    fn feedback(&self, cx: &App) -> Vec<AnyElement> {
        let mut result = Vec::new();
        if let Some(error) = &self.call_error {
            let message = tr!(Msg::ErrorLine, title = error.title, detail = dringg_app_core::presentation::text::sanitize(&error.detail, 300));
            result.push(widgets::notice_line("contacts-call-error", color::STATE_ERROR, IconName::TriangleAlert, message, Role::Alert, cx).into_any_element());
        }
        if let Some(error) = &self.snap.error {
            result.push(widgets::notice_line("contacts-error", color::STATE_ERROR, IconName::TriangleAlert, error_text(error), Role::Alert, cx).into_any_element());
        }
        if let Some(notice) = &self.notice {
            result.push(widgets::status_line("contacts-notice", notice.clone(), caption(notice.clone(), cx)).into_any_element());
        }
        result
    }

    fn field(&self, id: &'static str, label: Msg, input: &Entity<InputState>, window: &Window, cx: &App) -> AnyElement {
        div().flex().flex_col().gap(px(space::S1))
            .child(text(typography::LABEL, t(label)))
            .child(probed(id, Input::new(input).id(id).aria_label(t(label)).disabled(self.busy), window, cx))
            .into_any_element()
    }

    fn render_form(&self, form: &ContactForm, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let title = t(if form.id.is_some() { Msg::ContactEdit } else { Msg::ContactAdd });
        div().id("contact-form").role(Role::Form).aria_label(title.clone()).test_support()
            .flex().flex_col().gap(px(space::S3))
            .child(text(typography::TITLE, title))
            .child(caption(t(Msg::ContactRequiredHint), cx))
            .children(self.feedback(cx))
            .child(self.field("contact-name", Msg::ContactName, &form.name, window, cx))
            .child(self.field("contact-address", Msg::ContactAddress, &form.address, window, cx))
            .child(self.field("contact-email", Msg::ContactEmail, &form.email, window, cx))
            .child(div().flex().flex_col().gap(px(space::S1))
                .child(text(typography::LABEL, t(Msg::ContactNotes)))
                .child(div().id("contact-notes").test_support()
                    .child(Textarea::new(&form.notes).accessibility_id("contact-notes").aria_label(t(Msg::ContactNotes)).h(px(76.)).disabled(self.busy))))
            .child(div().flex().justify_end().gap(px(space::S2))
                .child(Button::new("contact-cancel").label(t(Msg::Cancel)).disabled(self.busy).on_click(cx.listener(|this, _, window, cx| this.close_sheet(window, cx))))
                .child(Button::new("contact-save").label(t(if self.busy { Msg::Saving } else { Msg::Save })).primary().disabled(self.busy).on_click(cx.listener(|this, _, window, cx| this.save(window, cx)))))
            .into_any_element()
    }

    fn render_delete(&self, contact: &Contact, cx: &mut Context<Self>) -> AnyElement {
        let title = tr!(Msg::ContactDeleteConfirm, name = contact.name);
        div().id("contact-delete-dialog").role(Role::AlertDialog).aria_label(title.clone()).test_support()
            .flex().flex_col().gap(px(space::S3))
            .child(text(typography::TITLE, title))
            .child(caption(contact.address.clone(), cx))
            .children(self.feedback(cx))
            .child(div().flex().justify_end().gap(px(space::S2))
                .child(Button::new("contact-delete-cancel").label(t(Msg::Cancel)).disabled(self.busy).on_click(cx.listener(|this, _, window, cx| this.close_sheet(window, cx))))
                .child(Button::new("contact-delete-confirm").label(t(Msg::Delete)).danger().disabled(self.busy).on_click(cx.listener(|this, _, window, cx| this.delete(window, cx)))))
            .into_any_element()
    }

    fn row(&self, contact: &Contact, cx: &mut Context<Self>) -> AnyElement {
        let id = contact.id;
        let edit = contact.clone();
        let delete = contact.clone();
        let destination = contact.address.clone();
        let copy = destination.clone();
        let availability = self.availability.get(&id).copied().unwrap_or_default();
        let (status, tint) = match availability {
            PresenceState::Available => (Msg::ContactAvailable, color::STATE_OK),
            PresenceState::Busy => (Msg::ContactBusy, color::STATE_ERROR),
            PresenceState::Away => (Msg::ContactAway, color::STATE_WARN),
            PresenceState::Offline => (Msg::ContactOffline, color::TEXT_SECONDARY),
            PresenceState::Unknown => (Msg::ContactUnknown, color::TEXT_SECONDARY),
        };
        div().id(ElementId::Name(format!("contact-{id}").into())).role(Role::ListItem)
            .aria_label(format!("{}, {}, {}", contact.name, contact.address, t(status))).test_support()
            .p(px(space::S3)).rounded(px(radius::LG)).bg(tokens(color::SURFACE_RAISED, cx))
            .border_1().border_color(cx.theme().border).flex().flex_col().gap(px(space::S2))
            .child(text(typography::LABEL, contact.name.clone()).overflow_hidden().text_ellipsis())
            .child(caption(contact.address.clone(), cx).overflow_hidden().text_ellipsis())
            .child(div().id(ElementId::Name(format!("contact-status-{id}").into())).role(Role::Status).aria_label(t(status)).test_support()
                .flex().items_center().gap(px(space::S2))
                .child(div().size(px(7.0)).rounded_full().bg(tokens(tint, cx)))
                .child(caption(t(status), cx)))
            .child(div().flex().flex_row().justify_end().gap(px(space::S1))
                .child(Button::new(ElementId::Name(format!("contact-dial-{id}").into())).icon(IconName::Phone).label(t(Msg::ContactDial)).tight()
                    .accessibility_label(tr!(Msg::ContactDialNamed, name = contact.name)).disabled(self.busy || self.placing)
                    .on_click(cx.listener(move |this, _, _, cx| this.call(destination.clone(), cx))))
                .child(Button::new(ElementId::Name(format!("contact-copy-{id}").into())).icon(IconName::Copy).ghost().tight()
                    .accessibility_label(tr!(Msg::ContactCopyNamed, name = contact.name)).tooltip(t(Msg::CopyNumber))
                    .on_click(cx.listener(move |this, _, _, cx| {
                        cx.write_to_clipboard(ClipboardItem::new_string(copy.clone()));
                        this.notice = Some(t(Msg::NumberCopied)); cx.notify();
                    })))
                .child(Button::new(ElementId::Name(format!("contact-edit-{id}").into())).label(t(Msg::ContactEditAction)).ghost().tight().disabled(self.busy)
                    .accessibility_label(tr!(Msg::ContactEditNamed, name = contact.name))
                    .on_click(cx.listener(move |this, _, window, cx| this.open_form(Some(edit.clone()), window, cx))))
                .child(Button::new(ElementId::Name(format!("contact-delete-{id}").into())).icon(IconName::Trash).ghost().tight().disabled(self.busy)
                    .accessibility_label(tr!(Msg::ContactDeleteNamed, name = contact.name)).tooltip(t(Msg::Delete))
                    .on_click(cx.listener(move |this, _, window, cx| this.ask_delete(delete.clone(), window, cx)))))
            .into_any_element()
    }
}

impl Render for ContactsView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let mut panel = div().id("contacts-view").track_focus(&self.focus).flex().flex_col().min_w_0().p(px(space::S3)).gap(px(space::S3));
        if let Some(form) = &self.form {
            return panel.child(self.render_form(form, window, cx));
        }
        if let Some(contact) = &self.confirm_delete {
            return panel.child(self.render_delete(contact, cx));
        }
        let disabled = !self.snap.loaded || self.busy || self.picking || self.placing;
        panel = panel
            .child(div().flex().items_center().gap(px(space::S2))
                .child(div().flex_1().child(text(typography::TITLE, t(Msg::TabContacts))))
                .child(Button::new("contacts-add").icon(IconName::Plus).label(t(Msg::ContactAdd)).primary().dense().disabled(disabled)
                    .on_click(cx.listener(|this, _, window, cx| this.open_form(None, window, cx)))))
            .child(div().flex().gap(px(space::S2))
                .child(Button::new("contacts-import").label(t(Msg::ContactsImport)).ghost().dense().disabled(disabled).on_click(cx.listener(|this, _, _, cx| this.choose_import(cx))))
                .child(Button::new("contacts-export").label(t(Msg::ContactsExport)).ghost().dense().disabled(disabled).on_click(cx.listener(|this, _, _, cx| this.choose_export(cx)))))
            .child(Input::new(&self.search).id("contacts-search").aria_label(t(Msg::ContactsSearch)))
            .children(self.feedback(cx));
        if !self.snap.loaded {
            if self.busy { panel = panel.child(caption(t(Msg::ContactsLoading), cx)); }
            if !self.busy {
                panel = panel.child(Button::new("contacts-retry").label(t(Msg::TryAgain)).on_click(cx.listener(|this, _, _, cx| this.reload(cx))));
            }
        } else if self.snap.rows.is_empty() {
            panel = panel.child(caption(t(if self.snap.total == 0 { Msg::ContactsEmpty } else { Msg::ContactsNoMatches }), cx));
            if self.snap.total == 0 { panel = panel.child(caption(t(Msg::ContactsCsvHint), cx)); }
        } else {
            panel = panel.child(caption(tn!(Msg::ContactsCount, self.snap.rows.len()), cx));
            if self.snap.rows.len() > MAX_CONTACT_PRESENCE { panel = panel.child(caption(t(Msg::ContactsPresenceLimit), cx)); }
            let rows = self.snap.rows.iter().take(self.visible).map(|contact| self.row(contact, cx)).collect::<Vec<_>>();
            panel = panel.child(div().id("contacts-list").role(Role::List).aria_label(t(Msg::TabContacts)).flex().flex_col().gap(px(space::S2)).children(rows));
            if self.snap.rows.len() > self.visible {
                panel = panel.child(Button::new("contacts-show-more").label(t(Msg::ContactsShowMore)).on_click(cx.listener(|this, _, _, cx| { this.visible += 50; cx.notify(); })));
            }
        }
        panel
    }
}

pub(crate) fn error_text(error: &ContactsError) -> String {
    match error {
        ContactsError::NotLoaded => t(Msg::ContactsNotLoaded),
        ContactsError::InvalidName => t(Msg::ContactInvalidName),
        ContactsError::InvalidAddress => t(Msg::ContactInvalidAddress),
        ContactsError::InvalidEmail => t(Msg::ContactInvalidEmail),
        ContactsError::InvalidNotes => t(Msg::ContactInvalidNotes),
        ContactsError::DuplicateAddress => t(Msg::ContactDuplicateAddress),
        ContactsError::NotFound => t(Msg::ContactNotFound),
        ContactsError::TooManyContacts => t(Msg::ContactsTooMany),
        ContactsError::TooLarge => t(Msg::ContactsTooLarge),
        ContactsError::Csv { row, detail } => tr!(Msg::ContactsCsvError, row = row, detail = detail),
        ContactsError::Storage(detail) => tr!(Msg::ContactsStorageError, detail = detail),
        ContactsError::InvalidStorage(detail) => tr!(Msg::ContactsInvalidStorage, detail = detail),
    }
}
