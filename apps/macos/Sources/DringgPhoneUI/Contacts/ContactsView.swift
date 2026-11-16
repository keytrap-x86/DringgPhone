import AppKit
import DringgAppCore
import SwiftUI
import UniformTypeIdentifiers

/// The device's address book. Disk operations run through the shared model/file actor; presence is session-only.
@MainActor
struct ContactsView: View {
    let store: AppStore
    let model: ContactsModel
    let presence: ContactPresenceModel
    let dial: DialPadModel
    let navigation: AppNavigation
    let storageURL: URL
    @State private var query = ""
    @State private var selection: UUID?
    @State private var editor: EditorTarget?
    @State private var pendingDelete: Contact?
    @State private var operationError: PresentableError?
    @State private var notice: String?
    @State private var fileBusy = false
    @State private var visible = false
    @State private var callModel = MacContactsCallModel()

    private struct EditorTarget: Identifiable {
        let id = UUID()
        let contact: Contact?
    }

    private var rows: [Contact] { model.search(query) }
    private var busy: Bool { model.busy || fileBusy || callModel.calling }
    private var canEdit: Bool { model.loaded && !busy }

    var body: some View {
        VStack(spacing: 0) {
            header
            searchField
            if let operationError { ErrorBanner(error: operationError) { self.operationError = nil } }
            if let error = callModel.error { ErrorBanner(error: error) { callModel.dismissError() } }
            if let notice {
                Text(notice).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, DGSpace.s4).padding(.bottom, DGSpace.s2)
                    .accessibilityIdentifier("contacts-notice")
            }
            if !model.loaded {
                if model.busy { loading }
                else { placeholder(title: L("Contacts could not be loaded"), detail: L("Reload contacts to try again.")) }
            } else if rows.isEmpty {
                placeholder(title: model.contacts.isEmpty ? L("No contacts yet") : L("No matching contacts"),
                            detail: model.contacts.isEmpty ? L("Add a contact or import a CSV file.") : L("Try a different search."))
            } else {
                contactList
                availabilityHint
            }
        }
        .background(Color.dg.bg)
        .task { if !model.loaded && !model.busy { await reload() } }
        .onAppear { visible = true; refreshPresence() }
        .onDisappear { visible = false; presence.show([]) }
        .onChange(of: rows) { _, _ in refreshPresence() }
        .onChange(of: model.loaded) { _, _ in refreshPresence() }
        .onChange(of: dial.selectedProfile) { _, _ in refreshPresence() }
        // Profile restoration/save also writes observable state directly, after an early registration event.
        .onChange(of: store.state) { _, _ in refreshPresence() }
        .sheet(item: $editor) { target in
            ContactEditorSheet(model: model, contact: target.contact) { saved in
                if let saved { selection = saved.id; notice = L("Contact saved.") }
                editor = nil
            }
        }
        .confirmationDialog(L("Delete this contact?"),
                            isPresented: Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } }),
                            presenting: pendingDelete) { contact in
            Button(L("Delete contact"), role: .destructive) { delete(contact) }
            Button(L("Cancel"), role: .cancel) {}
        } message: { contact in
            Text(L("“\(contact.name)” is removed from this Mac. This cannot be undone."))
        }
    }

    private var header: some View {
        HStack(spacing: DGSpace.s2) {
            Text(L("Contacts")).dgText(.title)
            Spacer(minLength: DGSpace.s1)
            if busy { ProgressView().controlSize(.small).accessibilityLabel(L("Working…")) }
            Button { editor = EditorTarget(contact: nil) } label: { Image(systemName: "plus") }
                .buttonStyle(.dg(.secondary)).disabled(!canEdit)
                .help(L("New contact")).accessibilityLabel(L("New contact"))
                .accessibilityIdentifier("contacts-add")
            Menu {
                Button(L("Import CSV…")) { Task { await importCSV() } }.disabled(!canEdit)
                Button(L("Export CSV…")) { Task { await exportCSV() } }.disabled(!canEdit)
                Divider()
                Button(L("Reload contacts")) { Task { await reload() } }.disabled(busy)
            } label: { Image(systemName: "ellipsis.circle") }
            .menuStyle(.borderlessButton).fixedSize()
            .help(L("Contact actions")).accessibilityLabel(L("Contact actions"))
            .accessibilityIdentifier("contacts-actions")
        }
        .padding(.horizontal, DGSpace.s4).padding(.vertical, DGSpace.s2)
    }

    private var searchField: some View {
        HStack(spacing: DGSpace.s1) {
            Image(systemName: "magnifyingglass").foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
            TextField(L("Search contacts"), text: $query)
                .textFieldStyle(.roundedBorder).accessibilityLabel(L("Search contacts"))
                .accessibilityIdentifier("contacts-search")
            if !query.isEmpty {
                Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.dg(.tertiary)).accessibilityLabel(L("Clear search"))
            }
        }
        .padding(.horizontal, DGSpace.s4).padding(.bottom, DGSpace.s2)
    }

    private var contactList: some View {
        List(selection: $selection) {
            ForEach(rows) { contact in
                ContactRow(contact: contact, status: ContactPresencePresentation.make(presence.state(for: contact.id)),
                           enabled: canEdit, call: { call(contact) }, edit: { editor = EditorTarget(contact: contact) },
                           copy: { copy(contact) }, delete: { pendingDelete = contact })
                    .tag(contact.id)
            }
        }
        .listStyle(.inset)
        .contextMenu(forSelectionType: UUID.self) { ids in
            if let contact = model.contacts.first(where: { ids.contains($0.id) }) {
                Button(L("Call")) { call(contact) }.disabled(!canEdit)
                Button(L("Edit contact…")) { editor = EditorTarget(contact: contact) }.disabled(!canEdit)
                Button(L("Copy number/address")) { copy(contact) }
                Divider()
                Button(L("Delete contact"), role: .destructive) { pendingDelete = contact }.disabled(!canEdit)
            }
        } primaryAction: { ids in
            if canEdit, let contact = model.contacts.first(where: { ids.contains($0.id) }) {
                editor = EditorTarget(contact: contact)
            }
        }
        .onDeleteCommand {
            if canEdit { pendingDelete = model.contacts.first { $0.id == selection } }
        }
        .accessibilityLabel(L("Contacts"))
        .accessibilityIdentifier("contacts-list")
    }

    private var availabilityHint: some View {
        Text(rows.count > ContactPresenceModel.limit
             ? L("Availability is monitored for the first 64 matches. Narrow your search to check other contacts.")
             : L("Availability depends on your provider and the contact’s privacy settings. Unknown means no status has been shared."))
            .dgText(.caption).foregroundStyle(Color.dg.textSecondary)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, DGSpace.s4).padding(.vertical, DGSpace.s2)
    }

    private var loading: some View {
        VStack(spacing: DGSpace.s2) {
            ProgressView()
            Text(L("Loading contacts…")).dgText(.body)
        }.frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func placeholder(title: String, detail: String) -> some View {
        VStack(spacing: DGSpace.s2) {
            Image(systemName: "person.crop.rectangle.stack").font(.system(size: 28))
                .foregroundStyle(Color.dg.textSecondary).accessibilityHidden(true)
            Text(title).dgText(.title)
            Text(detail).dgText(.body).foregroundStyle(Color.dg.textSecondary).multilineTextAlignment(.center)
            if !model.loaded {
                Button(L("Reload contacts")) { Task { await reload() } }.buttonStyle(.dg(.secondary)).disabled(busy)
            }
        }.padding(DGSpace.s4).frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func refreshPresence() {
        presence.updateContext(store.state, selectedProfile: dial.selectedProfile)
        presence.show(visible && model.loaded ? rows : [])
    }

    private func reload() async {
        guard !busy else { return }
        operationError = nil; notice = nil
        do { try await model.load() }
        catch { report(error) }
    }

    private func delete(_ contact: Contact) {
        guard canEdit else { return }
        pendingDelete = nil; operationError = nil; notice = nil
        Task {
            do {
                try await model.delete(contact.id)
                if selection == contact.id { selection = nil }
                notice = L("Contact deleted.")
            } catch { report(error) }
        }
    }

    private func copy(_ contact: Contact) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(contact.address, forType: .string)
        notice = L("Number or address copied.")
    }

    private func call(_ contact: Contact) {
        guard canEdit else { return }
        Task { await callModel.call(contact: contact, store: store, dial: dial, navigation: navigation) }
    }

    private func importCSV() async {
        guard canEdit else { return }
        fileBusy = true; operationError = nil; notice = nil
        defer { fileBusy = false }
        let panel = NSOpenPanel()
        panel.title = L("Import contacts")
        panel.allowedContentTypes = [.commaSeparatedText, .plainText]
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        guard await panel.begin() == .OK, let url = panel.url else { return }
        do {
            let csv = try await ContactsFileAccess.readCSV(at: url)
            let result = try await model.importCSV(csv)
            notice = L("Imported: \(result.imported). Duplicates skipped: \(result.skipped).")
        } catch { report(error) }
    }

    private func exportCSV() async {
        guard canEdit else { return }
        fileBusy = true; operationError = nil; notice = nil
        defer { fileBusy = false }
        let panel = NSSavePanel()
        panel.title = L("Export contacts")
        panel.nameFieldStringValue = "contacts-export.csv"
        panel.allowedContentTypes = [.commaSeparatedText]
        panel.canCreateDirectories = true
        guard await panel.begin() == .OK, let url = panel.url else { return }
        do {
            let csv = try model.exportCSV()
            try await ContactsFileAccess.writeCSV(csv, to: url, protecting: storageURL)
            notice = L("Contacts exported.")
        } catch { report(error) }
    }

    private func report(_ error: Error) {
        operationError = PresentableError(title: L("Contacts"), detail: error.localizedDescription)
    }
}

@MainActor
private struct ContactRow: View {
    let contact: Contact
    let status: StatePresentation
    let enabled: Bool
    let call: () -> Void
    let edit: () -> Void
    let copy: () -> Void
    let delete: () -> Void

    var body: some View {
        HStack(spacing: DGSpace.s2) {
            VStack(alignment: .leading, spacing: DGSpace.s1) {
                Text(contact.name).dgText(.body).lineLimit(1)
                Text(contact.address).dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                    .lineLimit(1).truncationMode(.middle)
                CallStateBadge(presentation: status).accessibilityIdentifier("contact-status-\(contact.id.uuidString)")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button(L("Call"), action: call).buttonStyle(.dg(.secondary)).disabled(!enabled)
                .accessibilityLabel(L("Call \(contact.name)"))
                .accessibilityIdentifier("contact-call-\(contact.id.uuidString)")
            Menu {
                Button(L("Edit contact…"), action: edit).disabled(!enabled)
                Button(L("Copy number/address"), action: copy)
                Divider()
                Button(L("Delete contact"), role: .destructive, action: delete).disabled(!enabled)
            } label: { Image(systemName: "ellipsis") }
            .menuStyle(.borderlessButton).fixedSize().accessibilityLabel(L("Contact actions"))
        }
        .padding(.vertical, DGSpace.s1)
        .contentShape(Rectangle())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("contact-row-\(contact.id.uuidString)")
        .accessibilityAction(named: L("Edit contact")) { if enabled { edit() } }
    }
}

@MainActor
private struct ContactEditorSheet: View {
    let model: ContactsModel
    let creating: Bool
    let close: (Contact?) -> Void
    @State private var draft: Contact
    @State private var saving = false
    @State private var error: PresentableError?
    @FocusState private var nameFocused: Bool

    init(model: ContactsModel, contact: Contact?, close: @escaping (Contact?) -> Void) {
        self.model = model; self.creating = contact == nil; self.close = close
        _draft = State(initialValue: contact ?? Contact(name: "", address: ""))
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: DGSpace.s3) {
                    Text(creating ? L("New contact") : L("Edit contact")).dgText(.heading)
                    Text(L("Name and phone number or SIP address are required. Contacts stay on this Mac until you export them."))
                        .dgText(.caption).foregroundStyle(Color.dg.textSecondary)
                    field(L("Name")) {
                        TextField("", text: $draft.name).focused($nameFocused).accessibilityIdentifier("contact-name")
                    }
                    field(L("Phone number or SIP address")) {
                        TextField("", text: $draft.address).autocorrectionDisabled().accessibilityIdentifier("contact-address")
                    }
                    field(L("Email (optional)")) {
                        TextField("", text: $draft.email).autocorrectionDisabled().accessibilityIdentifier("contact-email")
                    }
                    field(L("Notes (optional)")) {
                        TextEditor(text: $draft.notes).dgText(.body).frame(minHeight: 100)
                            .padding(DGSpace.s1)
                            .overlay(RoundedRectangle(cornerRadius: DGRadius.sm).strokeBorder(Color.dg.borderSubtle, lineWidth: 1))
                            .accessibilityIdentifier("contact-notes")
                    }
                    if let error { ErrorBanner(error: error) { self.error = nil } }
                }
                .padding(DGSpace.s4).textFieldStyle(.roundedBorder)
                .disabled(saving)
            }
            Divider().overlay(Color.dg.borderSubtle)
            HStack(spacing: DGSpace.s2) {
                if saving { ProgressView().controlSize(.small) }
                Spacer(minLength: 0)
                Button(L("Cancel")) { close(nil) }.buttonStyle(.dg(.secondary))
                    .keyboardShortcut(.cancelAction).disabled(saving)
                Button(saving ? L("Saving…") : L("Save"), action: save).buttonStyle(.dg(.primary))
                    .keyboardShortcut(.defaultAction).disabled(saving || model.busy || !model.loaded)
                    .accessibilityIdentifier("contact-save")
            }.padding(DGSpace.s4)
        }
        .frame(minWidth: 320, idealWidth: 400, minHeight: 430, idealHeight: 520)
        .background(Color.dg.bg).foregroundStyle(Color.dg.text)
        .interactiveDismissDisabled(saving)
        .onAppear { nameFocused = true }
    }

    private func field<Content: View>(_ label: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: DGSpace.s1) {
            Text(label).dgText(.label).foregroundStyle(Color.dg.textSecondary)
            content().accessibilityLabel(label)
        }
    }

    private func save() {
        guard !saving, !model.busy, model.loaded else { return }
        saving = true; error = nil
        let contact = draft
        Task {
            do {
                let saved = try await model.save(contact, creating: creating)
                saving = false; close(saved)
            } catch {
                saving = false
                self.error = PresentableError(title: L("Contacts"), detail: error.localizedDescription)
            }
        }
    }
}
