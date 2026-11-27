import AppKit
import DringgAppCore
import DringgKit
import SwiftUI

/// Settings > Accounts (spec U-07): master list with status, enable switch, add / remove / edit. The add/edit sheet,
/// its validation and the Keychain behaviour are unchanged from the former Accounts tab.
struct AccountsPane: View {
    let store: AppStore
    @Binding var editRequest: UUID?
    @State private var selection: UUID?
    @State private var editor: EditorTarget?
    @State private var pendingDelete: AccountProfile?
    @State private var rowError: PresentableError?
    @State private var hostedDevices = false

    enum EditorTarget: Identifiable {
        case add, edit(StoredAccount)
        var id: String { switch self { case .add: "add"; case .edit(let a): a.id.uuidString } }
    }

    private var selectedProfile: AccountProfile? { store.state.profiles.first { $0.id == selection } }

    var body: some View {
        VStack(spacing: DGSpace.s2) {
            if let rowError { ErrorBanner(error: rowError) { self.rowError = nil } }
            if store.state.profiles.isEmpty {
                VStack(spacing: DGSpace.s2) {
                    Image(systemName: "person.crop.circle.badge.plus").font(.system(size: 28))
                        .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
                    Text(L("No accounts")).dgText(.title)
                    Text(L("Add a SIP account to place and receive calls.")).dgText(.body)
                        .foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding(DGSpace.s4)
                .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.surfaceSunken))
            } else {
                List(selection: $selection) {
                    ForEach(store.state.profiles) { p in
                        AccountRow(profile: p, runtime: store.state.registration(of: p), network: store.state.network, isSelected: selection == p.id,
                                   masterText: store.hostedGateway.masterText(for: p.id),
                                   onToggle: { on in toggle(p, on) }, onSelect: { selection = p.id }, onEdit: { edit(p) },
                                   onTryAgain: { if let id = p.engineID { Task { await store.setRegistered(true, for: id) } } })
                            .tag(p.id)
                            .contentShape(Rectangle())
                            .accessibilityAction(named: L("Edit")) { edit(p) }
                    }
                }
                .listStyle(.bordered(alternatesRowBackgrounds: true))
                .contextMenu(forSelectionType: UUID.self) { ids in
                    if let profile = store.state.profiles.first(where: { ids.contains($0.id) }) {
                        Button(L("Edit…")) { selection = profile.id; edit(profile) }
                        Button(L("Remove account"), role: .destructive) { selection = profile.id; pendingDelete = profile }
                    }
                } primaryAction: { ids in
                    if let profile = store.state.profiles.first(where: { ids.contains($0.id) }) { selection = profile.id; edit(profile) }
                }
                .accessibilityLabel(L("Accounts")).accessibilityIdentifier("accounts-list")
            }
            HStack(spacing: DGSpace.s2) {
                Button { editor = .add } label: { Image(systemName: "plus") }
                    .accessibilityLabel(L("Add account")).help(L("Add account"))
                Button { pendingDelete = selectedProfile } label: { Image(systemName: "minus") }
                    .disabled(selectedProfile == nil).accessibilityIdentifier("accounts-remove").accessibilityLabel(L("Remove account")).help(L("Remove the selected account"))
                Spacer(minLength: 0)
                Button(L("Hosted devices\u{2026}")) { hostedDevices = true }
                Button(L("Edit\u{2026}")) { if let p = selectedProfile { edit(p) } }
                    .disabled(selectedProfile == nil).accessibilityIdentifier("accounts-edit").accessibilityLabel(L("Edit account"))
            }
        }
        .padding(DGSpace.s4)
        .frame(height: 380)
        .onAppear(perform: consumeEditRequest)
        .onChange(of: editRequest) { _, _ in consumeEditRequest() }
        .sheet(item: $editor) { target in
            AccountSheet(store: store, form: form(for: target)) { editor = nil }
        }
        .sheet(isPresented: $hostedDevices) { HostedDevicesSheet(store: store) }
        .confirmationDialog(L("Delete this account?"), isPresented: Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } }),
                            presenting: pendingDelete) { p in
            Button(L("Delete \u{201C}\(p.settings.title)\u{201D}"), role: .destructive) { delete(p) }
            Button(L("Cancel"), role: .cancel) {}
        } message: { _ in
            Text(L("The account and its saved password are removed from this Mac. This cannot be undone."))
        }
    }

    /// "Edit…" from the status area: select the account and open its editor.
    private func consumeEditRequest() {
        guard let id = editRequest else { return }
        editRequest = nil
        guard let p = store.state.profiles.first(where: { $0.id == id }) else { return }
        selection = id
        edit(p)
    }

    private func edit(_ profile: AccountProfile) {
        editor = .edit(profile.settings)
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
        selection = nil
        Task { rowError = await store.deleteAccount(p.id) }
    }
}

struct AccountRow: View {
    let profile: AccountProfile
    let runtime: AccountState?
    var network: NetworkStatus = .online
    var isSelected = false
    @Environment(\.controlActiveState) private var controlActiveState
    var masterText: String? = nil
    let onToggle: @MainActor @Sendable (Bool) -> Void
    var onSelect: () -> Void = {}
    var onEdit: () -> Void = {}
    var onTryAgain: () -> Void = {}

    private var selectionForeground: Color {
        Color(nsColor: controlActiveState == .inactive ? .unemphasizedSelectedTextColor : .alternateSelectedControlTextColor)
    }
    private var secondaryForeground: Color { isSelected ? selectionForeground.opacity(0.9) : Color.dg.textSecondary }

    var body: some View {
        let s = profile.settings
        HStack(spacing: DGSpace.s2) {
            VStack(alignment: .leading, spacing: 2) {
                Text(s.title).dgText(.title).lineLimit(1)
                Text("\(s.username)@\(s.domain) \u{00B7} \(s.transport.label)").dgText(.caption)
                    .foregroundStyle(secondaryForeground).lineLimit(1)
                let sec = SignallingSecurity.make(s.transport)
                Label(sec.text, systemImage: sec.symbol).dgText(.caption)
                    .foregroundStyle(isSelected ? selectionForeground : sec.isEncrypted ? Color.dg.textSecondary : Color.dg.stateWarn)
                    .help(sec.detail).accessibilityLabel(sec.detail)
                statusView
                if let masterText { Text(masterText).dgText(.caption).foregroundStyle(secondaryForeground) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
            // Selecting account content is explicit; the availability switch remains outside this gesture.
            .simultaneousGesture(TapGesture().onEnded(onSelect))
            Toggle(L("Enabled"), isOn: Binding(get: { s.enabled }, set: onToggle))
                .toggleStyle(.switch).labelsHidden().disabled(profile.engineID == nil)
                .accessibilityLabel(L("Enable \(s.title)"))
                .help(s.enabled ? L("Registered with the server. Turn off to unregister.") : L("Turn on to register."))
        }
        .foregroundStyle(isSelected ? selectionForeground : Color.dg.text)
        .padding(.vertical, DGSpace.s1)
        .accessibilityElement(children: .contain)
    }

    @ViewBuilder private var statusView: some View {
        if profile.passwordRequired {
            VStack(alignment: .leading, spacing: 2) {
                Label(L("Password required"), systemImage: "key.fill").dgText(.label).foregroundStyle(isSelected ? selectionForeground : Color.dg.stateWarn)
                Text(L("The saved password is missing. Edit the account and enter it again.")).dgText(.caption)
                    .foregroundStyle(secondaryForeground)
            }
        } else if let err = profile.engineError {
            VStack(alignment: .leading, spacing: 2) {
                Label(L("Not started"), systemImage: "exclamationmark.triangle.fill").dgText(.label).foregroundStyle(isSelected ? selectionForeground : Color.dg.stateError)
                Text(err).dgText(.caption).foregroundStyle(secondaryForeground)
            }
        } else if !profile.settings.enabled {
            Label(L("Disabled"), systemImage: "phone.down.fill").dgText(.label).foregroundStyle(isSelected ? selectionForeground : Color.dg.stateEnded)
        } else {
            AccountStatusPill(state: runtime?.registration ?? .none, sipStatus: runtime?.lastSIPStatus ?? 0,
                              reason: runtime?.lastReason ?? "", network: network)
            if let r = runtime,
               let notice = RegistrationNotice.make(state: r.registration, sipStatus: r.lastSIPStatus, reason: r.lastReason, network: network) {
                RegistrationNoticeView(notice: notice, onEdit: onEdit, onTryAgain: onTryAgain)
            }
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
                    Text(form.editingID == nil ? L("Add Account") : L("Edit Account")).dgText(.heading)
                    section(L("General"))
                    field(L("Display name (optional)"), error: form.problem(.displayName)) { TextField("", text: $form.displayName) }
                    field(L("User name"), error: form.problem(.username)) { TextField("", text: $form.username).textContentType(.username) }
                    field(L("Server (domain)"), error: form.problem(.domain)) { TextField("", text: $form.domain) }
                    field(L("Password")) {
                        HStack {
                            Group {
                                if showPassword { TextField(form.passwordPlaceholder, text: $form.password) }
                                else { SecureField(form.passwordPlaceholder, text: $form.password) }
                            }
                            Button { showPassword.toggle() } label: { Image(systemName: showPassword ? "eye.slash" : "eye") }
                                .buttonStyle(.dg(.tertiary)).accessibilityLabel(showPassword ? L("Hide password") : L("Show password"))
                        }
                    }
                    Text(L("Stored in the macOS Keychain only. It is never shown again.")).dgText(.caption).foregroundStyle(Color.dg.textSecondary)

                    section(L("Transport and security"))
                    field(L("Transport"), error: form.problem(.transport)) {
                        Picker(L("Transport"), selection: $form.transport) {
                            ForEach(StoredTransport.allCases, id: \.self) { t in
                                Text(t == .tls && !store.tlsAvailable ? L("TLS (unavailable)") : t.label)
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
                    field(L("SRTP (encrypted audio)"), error: form.problem(.srtp)) {
                        Picker(L("SRTP"), selection: $form.srtp) {
                            ForEach(StoredSRTP.allCases, id: \.self) { Text($0.label).tag($0) }
                        }
                        .labelsHidden().pickerStyle(.segmented)
                    }
                    if form.srtpNeedsInsecureOptIn {
                        VStack(alignment: .leading, spacing: DGSpace.s1) {
                            Toggle(L("Allow SRTP keys over unencrypted signalling"), isOn: $form.allowInsecureSRTP)
                            Label(AccountForm.insecureSRTPWarning, systemImage: "exclamationmark.triangle.fill")
                                .dgText(.caption).foregroundStyle(Color.dg.stateWarn)
                        }
                        .padding(DGSpace.s3)
                        .background(RoundedRectangle(cornerRadius: DGRadius.md).fill(Color.dg.surfaceSunken))
                    }

                    section(L("Advanced"))
                    field(L("Auth user name (optional)"), error: form.problem(.authUsername)) { TextField("", text: $form.authUsername) }
                    field(L("Outbound proxy (optional)"), error: form.problem(.outboundProxy)) { TextField("", text: $form.outboundProxy) }
                    field(L("Registration expiry in seconds (optional)"), error: form.problem(.expiry)) { TextField(L("Default"), text: $form.expiry) }
                    Toggle(L("Register this account"), isOn: $form.enabled)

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
                Button(L("Cancel"), action: close).buttonStyle(.dg(.secondary)).keyboardShortcut(.cancelAction)
                Button(saving ? L("Saving\u{2026}") : L("Save"), action: save).buttonStyle(.dg(.primary))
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

