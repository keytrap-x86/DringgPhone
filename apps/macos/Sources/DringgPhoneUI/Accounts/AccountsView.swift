import DringgKit
import SwiftUI

/// Accounts list (U-07): status pill, enable/disable, edit, delete with confirmation.
struct AccountsView: View {
    let store: AppStore
    let preferences: AppPreferences
    let audio: AudioDeviceModel
    let notifier: CallNotifier?
    @State private var editor: EditorTarget?
    @State private var pendingDelete: AccountProfile?
    @State private var rowError: PresentableError?

    enum EditorTarget: Identifiable {
        case add, edit(StoredAccount)
        var id: String { switch self { case .add: "add"; case .edit(let a): a.id.uuidString } }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Accounts").dgText(.heading)
                Spacer(minLength: 0)
                Button { editor = .add } label: { Label("Add Account", systemImage: "plus") }
                    .buttonStyle(.dg(.primary))
                    .accessibilityLabel("Add account")
            }
            .padding(DGSpace.s4)
            if let rowError { ErrorBanner(error: rowError) { self.rowError = nil }.padding(.bottom, DGSpace.s2) }
            if store.state.profiles.isEmpty {
                VStack(spacing: DGSpace.s2) {
                    Image(systemName: "person.crop.circle.badge.plus").font(.system(size: 28))
                        .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
                    Text("No accounts").dgText(.title)
                    Text("Add a SIP account to place and receive calls.").dgText(.body)
                        .foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding(DGSpace.s4)
            } else {
                ScrollView {
                    VStack(spacing: DGSpace.s2) {
                        ForEach(store.state.profiles) { p in
                            AccountRow(profile: p, runtime: store.state.registration(of: p),
                                       onToggle: { on in toggle(p, on) },
                                       onEdit: { editor = .edit(p.settings) },
                                       onDelete: { pendingDelete = p })
                        }
                    }
                    .padding(.horizontal, DGSpace.s4).padding(.bottom, DGSpace.s4)
                }
            }
            Divider().overlay(Color.dg.borderSubtle)
            AppSection(preferences: preferences, audio: audio, notifier: notifier)
        }
        .sheet(item: $editor) { target in
            AccountSheet(store: store, form: form(for: target)) { editor = nil }
        }
        .confirmationDialog("Delete this account?", isPresented: Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } }),
                            presenting: pendingDelete) { p in
            Button("Delete \u{201C}\(p.settings.title)\u{201D}", role: .destructive) { delete(p) }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The account and its saved password are removed from this Mac. This cannot be undone.")
        }
    }

    private func form(for t: EditorTarget) -> AccountForm {
        switch t {
        case .add: AccountForm(tlsAvailable: store.tlsAvailable, tlsUnavailableReason: store.tlsUnavailableReason)
        case .edit(let a): AccountForm(editing: a, tlsAvailable: store.tlsAvailable, tlsUnavailableReason: store.tlsUnavailableReason)
        }
    }
    private func toggle(_ p: AccountProfile, _ on: Bool) {
        Task { rowError = await store.setAccountEnabled(on, for: p.id) }
    }
    private func delete(_ p: AccountProfile) {
        Task { rowError = await store.deleteAccount(p.id) }
    }
}

struct AccountRow: View {
    let profile: AccountProfile
    let runtime: AccountState?
    let onToggle: @MainActor @Sendable (Bool) -> Void
    let onEdit: () -> Void
    let onDelete: () -> Void

    var body: some View {
        let s = profile.settings
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            HStack(spacing: DGSpace.s2) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(s.title).dgText(.title).lineLimit(1)
                    Text("\(s.username)@\(s.domain) \u{00B7} \(s.transport.label)").dgText(.caption)
                        .foregroundStyle(Color.dg.textSecondary).lineLimit(1)
                    let sec = SignallingSecurity.make(s.transport)
                    Label(sec.text, systemImage: sec.symbol).dgText(.caption)
                        .foregroundStyle(sec.isEncrypted ? Color.dg.textSecondary : Color.dg.stateWarn)
                        .help(sec.detail).accessibilityLabel(sec.detail)
                }
                Spacer(minLength: DGSpace.s2)
                Toggle("Enabled", isOn: Binding(get: { s.enabled }, set: onToggle))
                    .toggleStyle(.switch).labelsHidden().disabled(profile.engineID == nil)
                    .accessibilityLabel("Enable \(s.title)")
                    .help(s.enabled ? "Registered with the server. Turn off to unregister." : "Turn on to register.")
            }
            HStack(spacing: DGSpace.s2) {
                statusView
                Spacer(minLength: 0)
                Button("Edit", action: onEdit).buttonStyle(.dg(.tertiary)).accessibilityLabel("Edit \(s.title)")
                Button("Delete", action: onDelete).buttonStyle(.dg(.tertiary)).accessibilityLabel("Delete \(s.title)")
            }
        }
        .padding(DGSpace.s3)
        .dgElevation(.e1)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder private var statusView: some View {
        if profile.passwordRequired {
            VStack(alignment: .leading, spacing: 2) {
                Label("Password required", systemImage: "key.fill").dgText(.label).foregroundStyle(Color.dg.stateWarn)
                Text("The saved password is missing. Edit the account and enter it again.").dgText(.caption)
                    .foregroundStyle(Color.dg.textSecondary)
            }
        } else if let err = profile.engineError {
            VStack(alignment: .leading, spacing: 2) {
                Label("Not started", systemImage: "exclamationmark.triangle.fill").dgText(.label).foregroundStyle(Color.dg.stateError)
                Text(err).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
            }
        } else if !profile.settings.enabled {
            HStack(spacing: DGSpace.s2) {
                Label("Disabled", systemImage: "phone.down.fill").dgText(.label).foregroundStyle(Color.dg.stateEnded)
            }
        } else {
            AccountStatusPill(state: runtime?.registration ?? .none, sipStatus: runtime?.lastSIPStatus ?? 0, reason: runtime?.lastReason ?? "")
        }
    }
}

/// Add/edit sheet. Labels above fields, inline validation, secrets masked with a show toggle.
struct AccountSheet: View {
    let store: AppStore
    @State var form: AccountForm
    let close: () -> Void
    @State private var saving = false
    @State private var coreError: PresentableError?
    @State private var showPassword = false

    init(store: AppStore, form: AccountForm, close: @escaping () -> Void) {
        self.store = store; _form = State(initialValue: form); self.close = close
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: DGSpace.s4) {
                    Text(form.editingID == nil ? "Add Account" : "Edit Account").dgText(.heading)
                    section("General")
                    field("Display name (optional)") { TextField("", text: $form.displayName) }
                    field("User name", error: form.problem(.username)) { TextField("", text: $form.username).textContentType(.username) }
                    field("Server (domain)", error: form.problem(.domain)) { TextField("", text: $form.domain) }
                    field("Password") {
                        HStack {
                            Group {
                                if showPassword { TextField(form.passwordPlaceholder, text: $form.password) }
                                else { SecureField(form.passwordPlaceholder, text: $form.password) }
                            }
                            Button { showPassword.toggle() } label: { Image(systemName: showPassword ? "eye.slash" : "eye") }
                                .buttonStyle(.dg(.tertiary)).accessibilityLabel(showPassword ? "Hide password" : "Show password")
                        }
                    }
                    Text("Stored in the macOS Keychain only. It is never shown again.").dgText(.caption).foregroundStyle(Color.dg.textSecondary)

                    section("Transport and security")
                    field("Transport", error: form.problem(.transport)) {
                        Picker("Transport", selection: $form.transport) {
                            ForEach(StoredTransport.allCases, id: \.self) { t in
                                Text(t == .tls && !store.tlsAvailable ? "TLS (unavailable)" : t.label)
                                    .tag(t)
                                    .selectionDisabled(!form.isTransportSelectable(t))
                            }
                        }
                        .labelsHidden().pickerStyle(.segmented)
                    }
                    if !store.tlsAvailable {
                        Label(form.tlsUnavailableExplanation, systemImage: "info.circle").dgText(.caption)
                            .foregroundStyle(Color.dg.textSecondary)
                    }
                    field("SRTP (encrypted audio)", error: form.problem(.srtp)) {
                        Picker("SRTP", selection: $form.srtp) {
                            ForEach(StoredSRTP.allCases, id: \.self) { Text($0.label).tag($0) }
                        }
                        .labelsHidden().pickerStyle(.segmented)
                    }
                    if form.srtpNeedsInsecureOptIn {
                        VStack(alignment: .leading, spacing: DGSpace.s1) {
                            Toggle("Allow SRTP keys over unencrypted signalling", isOn: $form.allowInsecureSRTP)
                            Label(AccountForm.insecureSRTPWarning, systemImage: "exclamationmark.triangle.fill")
                                .dgText(.caption).foregroundStyle(Color.dg.stateWarn)
                        }
                        .padding(DGSpace.s3)
                        .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.surfaceSunken))
                    }

                    section("Advanced")
                    field("Auth user name (optional)") { TextField("", text: $form.authUsername) }
                    field("Outbound proxy (optional)") { TextField("", text: $form.outboundProxy) }
                    field("Registration expiry in seconds (optional)", error: form.problem(.expiry)) { TextField("Default", text: $form.expiry) }
                    Toggle("Register this account", isOn: $form.enabled)

                    if let coreError {
                        HStack(alignment: .top, spacing: DGSpace.s2) {
                            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.dg.stateError)
                            VStack(alignment: .leading) {
                                Text(coreError.title).dgText(.title).foregroundStyle(Color.dg.stateError)
                                Text(coreError.detail).dgText(.body)
                            }
                        }
                        .accessibilityElement(children: .combine)
                    }
                }
                .padding(DGSpace.s4)
                .textFieldStyle(.roundedBorder)
            }
            Divider().overlay(Color.dg.borderSubtle)
            HStack {
                if let reason = form.saveBlockedReason {
                    Text(reason).dgText(.caption).foregroundStyle(Color.dg.textSecondary).lineLimit(2)
                }
                Spacer(minLength: DGSpace.s2)
                Button("Cancel", action: close).buttonStyle(.dg(.secondary)).keyboardShortcut(.cancelAction)
                Button(saving ? "Saving\u{2026}" : "Save", action: save).buttonStyle(.dg(.primary))
                    .keyboardShortcut(.defaultAction).disabled(!form.canSave || saving)
            }
            .padding(DGSpace.s4)
        }
        .frame(minWidth: 320, idealWidth: 400, minHeight: 440)
        .background(Color.dg.bg)
        .foregroundStyle(Color.dg.text)
        .onChange(of: form.transport) { _, t in if t == .tls && !store.tlsAvailable { form.transport = .udp } }
    }

    private func save() {
        guard form.canSave else { return }
        saving = true; coreError = nil
        let settings = form.settings()
        let pw = form.password
        Task {
            let err = await store.saveAccount(settings, password: pw)
            saving = false
            if let err { coreError = err } else { close() }
        }
    }

    private func section(_ t: String) -> some View {
        Text(t).dgText(.title).padding(.top, DGSpace.s2).accessibilityAddTraits(.isHeader)
    }

    private func field<C: View>(_ label: String, error: String? = nil, @ViewBuilder _ content: () -> C) -> some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            Text(label).dgText(.label).foregroundStyle(Color.dg.textSecondary)
            content().frame(minHeight: DGSize.textInputHeight - 4).accessibilityLabel(label)
            if let error {
                Label(error, systemImage: "exclamationmark.circle.fill").dgText(.caption).foregroundStyle(Color.dg.stateError)
            }
        }
    }
}

/// Compact "App" section under the account list: the two menu-bar/window preferences and, only when the system has
/// notifications switched off for the app, a single hint line. It lives here (the only settings area until MAC-011)
/// rather than in the menu-bar menu, because the menu-bar item itself can be hidden by the first toggle.
struct AppSection: View {
    @Bindable var preferences: AppPreferences
    let audio: AudioDeviceModel
    let notifier: CallNotifier?

    var body: some View {
        VStack(alignment: .leading, spacing: DGSpace.s2) {
            Text("App").dgText(.title)
            Toggle("Show menu-bar item", isOn: $preferences.showMenuBarItem)
            Toggle("Keep running in the menu bar when the window is closed", isOn: $preferences.keepRunningInMenuBar)
            AudioDevicePicker(model: audio).padding(.top, DGSpace.s1)
            if notifier?.notificationsOff == true {
                Label("Notifications are off for Dringg Phone. Incoming calls still show in this window. Turn them on in System Settings > Notifications.",
                      systemImage: "bell.slash").dgText(.caption).foregroundStyle(Color.dg.textSecondary)
            }
        }
        .toggleStyle(.checkbox)
        .dgText(.body)
        .padding(DGSpace.s4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.dg.surface)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("App settings")
    }
}
