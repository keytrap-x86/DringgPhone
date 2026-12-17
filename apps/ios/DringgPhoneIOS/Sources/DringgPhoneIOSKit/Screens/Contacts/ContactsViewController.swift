import DringgAppCore
import DringgKit
import UIKit
import UniformTypeIdentifiers

@MainActor
private final class ContactCell: UITableViewCell {
    static let id = "contact"
    private let avatar = MonogramAvatarView(size: 38, style: .tinted)
    private let nameLabel = UILabel.dg(.body, color: DGLiquidPalette.inkPrimary)
    private let detailLabel = UILabel.dg(.caption, color: DGLiquidPalette.inkSecondary)

    override init(style: UITableViewCell.CellStyle, reuseIdentifier: String?) {
        super.init(style: style, reuseIdentifier: reuseIdentifier)
        backgroundColor = DGLiquidPalette.card
        nameLabel.font = UIFontMetrics(forTextStyle: .body).scaledFont(for: UIFont.systemFont(ofSize: 16, weight: .semibold))
        nameLabel.textColor = DGLiquidPalette.inkPrimary
        let textStack = UIStackView(arrangedSubviews: [nameLabel, detailLabel])
        textStack.axis = .vertical
        textStack.spacing = 2
        let row = UIStackView(arrangedSubviews: [avatar, textStack])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = DGSpace.s3
        contentView.addSubview(row)
        row.translatesAutoresizingMaskIntoConstraints = false
        let m = contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: m.leadingAnchor),
            row.trailingAnchor.constraint(equalTo: m.trailingAnchor),
            row.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 10),
            row.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -10),
            contentView.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.row + 4),
        ])
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    func apply(contact: Contact, availability: PresenceState, presentation: StatePresentation) {
        avatar.configure(name: contact.name)
        let dotColor: UIColor? = switch availability {
        case .available: DGLiquidPalette.callGreen
        case .busy, .ringing, .inCall: DGLiquidPalette.endRed
        case .away: DGLiquidPalette.warnAmber
        case .offline: DGLiquidPalette.inkTertiary
        case .unknown, .unrecognized: nil
        }
        avatar.setPresenceDot(color: dotColor, cardBackground: DGLiquidPalette.card)
        nameLabel.text = contact.name
        let detail = NSMutableAttributedString(
            string: contact.address + "\n",
            attributes: [.foregroundColor: DGLiquidPalette.inkSecondary]
        )
        detail.append(NSAttributedString(string: presentation.text, attributes: [.foregroundColor: DGLiquidPalette.color(for: presentation.color)]))
        detailLabel.attributedText = detail
    }
}

/// The app's own address book. Import/export use Files; no system Contacts permission is needed.
@MainActor
final class ContactsViewController: UITableViewController, UISearchResultsUpdating, UIDocumentPickerDelegate {
    private struct RowSignature: Equatable {
        let id: UUID
        let name: String
        let address: String
        let state: PresenceState
        let presentation: StatePresentation
        let hasPickup: Bool
    }

    private struct TableSignature: Equatable {
        let rows: [RowSignature]
        let presenceLimitReached: Bool
    }

    private let env: AppEnvironment
    private let search = UISearchController(searchResultsController: nil)
    private let emptyStateView = EmptyStateView()
    private var rows: [Contact] = []
    private var availability: [UUID: StatePresentation] = [:]
    /// "Pick up" per contact: only while the contact rings, its subscription account has a pickup code and is registered,
    /// the extension is dialable and a line is free (shared `PickupPresentation`).
    private var pickups: [UUID: PickupAction] = [:]
    private var subscriptions: [UUID: (AccountID?, PresenceState)] = [:]
    private var lastTableSignature: TableSignature?
    private var presenceVisible = false
    private var presenceLimitReached = false
    private var observation: ObservationLoop?
    private var exportURL: URL?
    private var fileBusy = false
    private var calling = false
    private var loadError: String?

    init(env: AppEnvironment) {
        self.env = env
        super.init(style: .insetGrouped)
        title = L("Contacts")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.register(ContactCell.self, forCellReuseIdentifier: ContactCell.id)
        tableView.backgroundColor = DGLiquidPalette.canvas
        tableView.separatorColor = DGLiquidPalette.hairline
        tableView.separatorInsetReference = .fromAutomaticInsets
        tableView.separatorInset = UIEdgeInsets(top: 0, left: 38 + DGSpace.s3, bottom: 0, right: 0)
        tableView.rowHeight = UITableView.automaticDimension
        tableView.estimatedRowHeight = DGMobile.row + 8
        search.searchResultsUpdater = self
        search.obscuresBackgroundDuringPresentation = false
        search.searchBar.placeholder = L("Search contacts")
        search.searchBar.accessibilityIdentifier = "contacts-search"
        navigationItem.searchController = search
        navigationItem.hidesSearchBarWhenScrolling = false
        definesPresentationContext = true
        navigationItem.rightBarButtonItem = UIBarButtonItem(systemItem: .add, primaryAction: UIAction { [weak self] _ in self?.edit(nil) })
        navigationItem.rightBarButtonItem?.accessibilityLabel = L("New contact")
        navigationItem.rightBarButtonItem?.accessibilityIdentifier = "contacts-add"
        observation = ObservationLoop { [weak self] in self?.render() }
        if !env.contacts.loaded { reload() }
    }

    private func render() {
        let model = env.contacts
        let presence = env.contactPresence
        if !presenceVisible {
            presence.show([])
            return
        }
        rows = model.search(search.searchBar.text ?? "")
        presence.updateContext(env.store.state, selectedProfile: env.dial.selectedProfile)
        presence.show(model.loaded ? rows : [])
        // Read inside ObservationLoop, before UIKit requests cells, so NOTIFY updates redraw the rows.
        availability = Dictionary(uniqueKeysWithValues: rows.map { ($0.id, ContactPresencePresentation.make(presence.state(for: $0.id))) })
        let state = env.store.state
        let codes = env.store.handoff.pickupCodes(state)
        pickups = [:]
        subscriptions = [:]
        for c in rows {
            guard let sub = presence.subscriptionAccount(for: c.id) else { continue }
            let st = presence.state(for: c.id)
            subscriptions[c.id] = (sub, st)
            let a = PickupPresentation.action(state, codes: codes, subscription: sub, presence: st, address: c.address)
            if a.shown { pickups[c.id] = a }
        }
        presenceLimitReached = presence.limitReached
        let tableSignature = TableSignature(
            rows: rows.map { c in
                RowSignature(
                    id: c.id,
                    name: c.name,
                    address: c.address,
                    state: subscriptions[c.id]?.1 ?? .unknown,
                    presentation: availability[c.id] ?? ContactPresencePresentation.make(.unknown),
                    hasPickup: pickups[c.id] != nil
                )
            },
            presenceLimitReached: presenceLimitReached
        )
        if tableSignature != lastTableSignature {
            lastTableSignature = tableSignature
            tableView.reloadData()
        }
        let enabled = model.loaded && !model.busy && !fileBusy && !calling
        if let loadError {
            emptyStateView.apply(symbol: "exclamationmark.triangle", title: loadError)
            tableView.backgroundView = emptyStateView
        } else if model.busy {
            emptyStateView.apply(symbol: "person.2", title: L("Loading contacts…"))
            tableView.backgroundView = emptyStateView
        } else if rows.isEmpty {
            if model.contacts.isEmpty {
                emptyStateView.apply(
                    symbol: "person.2",
                    title: L("No contacts yet"),
                    body: L("Add a contact or import a CSV file."),
                    actions: [
                        EmptyStateView.Action(title: L("Add contact"), primary: true, enabled: enabled) { [weak self] in self?.edit(nil) },
                        EmptyStateView.Action(title: L("Import CSV"), primary: false, enabled: enabled) { [weak self] in self?.importFile() },
                    ]
                )
            } else {
                emptyStateView.apply(symbol: "magnifyingglass", title: L("No matching contacts."))
            }
            tableView.backgroundView = emptyStateView
        } else {
            tableView.backgroundView = nil
        }
        navigationItem.rightBarButtonItem?.isEnabled = enabled
        let menu = UIMenu(children: [
            UIAction(title: L("Import CSV…"), image: UIImage(systemName: "square.and.arrow.down"), attributes: enabled ? [] : .disabled) { [weak self] _ in self?.importFile() },
            UIAction(title: L("Export CSV…"), image: UIImage(systemName: "square.and.arrow.up"), attributes: enabled ? [] : .disabled) { [weak self] _ in self?.exportFile() },
            UIAction(title: L("Reload contacts"), image: UIImage(systemName: "arrow.clockwise"), attributes: model.busy || fileBusy || calling ? .disabled : []) { [weak self] _ in self?.reload() },
        ])
        navigationItem.leftBarButtonItem = UIBarButtonItem(title: L("More"), image: UIImage(systemName: "ellipsis.circle"), primaryAction: nil, menu: menu)
        navigationItem.leftBarButtonItem?.accessibilityLabel = L("Contact actions")
    }

    private func reload() {
        loadError = nil
        Task {
            do { try await env.contacts.load() }
            catch { loadError = error.localizedDescription }
            render()
        }
    }

    func updateSearchResults(for searchController: UISearchController) { render() }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        presenceVisible = true
        render()
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        presenceVisible = false
        env.contactPresence.show([])
    }

    private func edit(_ contact: Contact?) {
        guard env.contacts.loaded, !env.contacts.busy, !fileBusy, !calling else { return }
        let editor = ContactEditorViewController(env: env, contact: contact) { [weak self] contact in self?.call(contact) }
        present(UINavigationController(rootViewController: editor), animated: true)
    }

    private func call(_ contact: Contact) {
        guard !calling else { return }
        calling = true; render()
        Task {
            let error = await env.callContact(contact)
            calling = false; render()
            if let error { (view.window?.rootViewController ?? self).topPresented.showError(error) }
        }
    }

    /// Dials the account's pickup code + the contact's extension through CallKit; the call shows "Picked up from <name>".
    /// The conditions are checked again when the button is pressed.
    private func pickUp(_ contact: Contact) {
        guard !calling, case let (sub, presence)? = subscriptions[contact.id] else { return }
        calling = true; render()
        let handoff = env.store.handoff
        Task {
            let r = await handoff.pickUp(name: contact.name, address: contact.address, subscription: sub, presence: presence)
            calling = false; render()
            if case .failure(let error)? = r { (view.window?.rootViewController ?? self).topPresented.showError(error) }
        }
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { rows.count }
    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        guard !rows.isEmpty else { return nil }
        if presenceLimitReached {
            return L("Availability is monitored for the first 64 matches. Narrow your search to check other contacts.")
        }
        return L("Availability depends on your provider and the contact’s privacy settings. Unknown means no status has been shared.")
    }
    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: ContactCell.id, for: indexPath) as! ContactCell
        let contact = rows[indexPath.row]
        let state = subscriptions[contact.id]?.1 ?? .unknown
        let presence = availability[contact.id] ?? ContactPresencePresentation.make(.unknown)
        cell.apply(contact: contact, availability: state, presentation: presence)
        cell.backgroundColor = DGLiquidPalette.card
        cell.accessoryType = .disclosureIndicator
        cell.accessoryView = nil
        var customActions: [UIAccessibilityCustomAction] = []
        if pickups[contact.id] != nil {
            let b = UIButton(configuration: Self.pickupButtonConfiguration(), primaryAction: UIAction { [weak self] _ in self?.pickUp(contact) })
            b.accessibilityLabel = PickupPresentation.actionAccessibility(name: contact.name)
            b.sizeToFit()
            b.frame.size.height = max(b.frame.height, DGMobile.touchTarget)
            cell.accessoryView = b
            customActions.append(UIAccessibilityCustomAction(name: PickupPresentation.actionAccessibility(name: contact.name)) { [weak self] _ in
                self?.pickUp(contact); return true
            })
        }
        cell.configureInteractiveSummaryAccessibility(
            label: "\(contact.name), \(contact.address), \(presence.text)",
            hint: L("Opens contact details and actions."),
            customActions: customActions,
            identifier: "contact-\(contact.id.uuidString)"
        )
        return cell
    }
    static func pickupButtonConfiguration() -> UIButton.Configuration {
        var cfg = UIButton.Configuration.filled()
        cfg.title = PickupPresentation.actionLabel
        cfg.image = UIImage(systemName: "phone.arrow.down.left")
        cfg.imagePadding = DGSpace.s1
        cfg.cornerStyle = .capsule
        cfg.baseBackgroundColor = DGLiquidPalette.callGreen
        cfg.baseForegroundColor = DGLiquidPalette.onCallGreen
        return cfg
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        edit(rows[indexPath.row])
    }

    private func importFile() {
        let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.commaSeparatedText, .plainText], asCopy: true)
        picker.delegate = self
        picker.allowsMultipleSelection = false
        present(picker, animated: true)
    }

    private func exportFile() {
        guard !fileBusy else { return }
        do {
            let csv = try env.contacts.exportCSV()
            fileBusy = true; render()
            Task {
                do {
                    if let previous = exportURL { exportURL = nil; await ContactsDocumentFiles.cleanup(previous) }
                    let url = try await ContactsDocumentFiles.prepareExport(csv)
                    exportURL = url
                    let picker = UIDocumentPickerViewController(forExporting: [url], asCopy: true)
                    picker.delegate = self
                    present(picker, animated: true)
                } catch {
                    report(error)
                    fileBusy = false
                    render()
                }
            }
        } catch { report(error) }
    }

    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        if let exported = exportURL {
            exportURL = nil
            fileBusy = false
            render()
            Task { await ContactsDocumentFiles.cleanup(exported) }
            return
        }
        guard let url = urls.first, !fileBusy else { return }
        fileBusy = true; render()
        Task {
            do {
                let text = try await ContactsDocumentFiles.readImport(url)
                let result = try await env.contacts.importCSV(text)
                let alert = UIAlertController(title: L("Import complete"), message: L("Imported: \(result.imported). Duplicates skipped: \(result.skipped)."), preferredStyle: .alert)
                alert.addAction(UIAlertAction(title: L("OK"), style: .default))
                present(alert, animated: true)
            } catch { report(error) }
            fileBusy = false; render()
        }
    }
    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
        if let url = exportURL {
            exportURL = nil
            fileBusy = false
            render()
            Task { await ContactsDocumentFiles.cleanup(url) }
        }
    }
    private func report(_ error: Error) {
        showError(PresentableError(title: L("Contacts"), detail: error.localizedDescription))
    }
}

@MainActor
final class ContactEditorViewController: UITableViewController, UIAdaptivePresentationControllerDelegate, UITextViewDelegate {
    private let env: AppEnvironment
    private let original: Contact?
    private let identity: UUID
    private let onCall: @MainActor (Contact) -> Void
    private let name = UITextField(), address = UITextField(), email = UITextField()
    private let notes = UITextView()
    private var fieldViews: [FormField] = []
    private var saving = false

    var isDirty: Bool {
        (name.text ?? "") != (original?.name ?? "") ||
            (address.text ?? "") != (original?.address ?? "") ||
            (email.text ?? "") != (original?.email ?? "") ||
            (notes.text ?? "") != (original?.notes ?? "")
    }

    init(env: AppEnvironment, contact: Contact?, onCall: @escaping @MainActor (Contact) -> Void) {
        self.env = env; self.original = contact; self.identity = contact?.id ?? UUID(); self.onCall = onCall
        super.init(style: .insetGrouped)
        title = contact == nil ? L("New contact") : L("Edit contact")
        name.text = contact?.name; address.text = contact?.address; email.text = contact?.email; notes.text = contact?.notes
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.backgroundColor = DGLiquidPalette.canvas
        tableView.separatorColor = DGLiquidPalette.hairline
        tableView.keyboardDismissMode = .interactive
        navigationItem.leftBarButtonItem = UIBarButtonItem(title: L("Cancel"), primaryAction: UIAction { [weak self] _ in self?.cancel() })
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: L("Save"), primaryAction: UIAction { [weak self] _ in self?.save() })
        name.placeholder = L("Name"); address.placeholder = L("Phone number or SIP address"); email.placeholder = L("Email (optional)")
        name.textContentType = .name; address.textContentType = .telephoneNumber; email.textContentType = .emailAddress
        address.autocapitalizationType = .none; email.autocapitalizationType = .none
        address.autocorrectionType = .no; email.autocorrectionType = .no
        email.keyboardType = .emailAddress
        for (field, identifier) in [(name, "contact-name"), (address, "contact-address"), (email, "contact-email")] {
            field.font = DGFont.font(.body); field.adjustsFontForContentSizeCategory = true
            field.textColor = DGLiquidPalette.inkPrimary
            field.accessibilityIdentifier = identifier
            field.heightAnchor.constraint(greaterThanOrEqualToConstant: DGMobile.touchTarget).isActive = true
            field.addAction(UIAction { [weak self] _ in self?.updateDirtyState() }, for: .editingChanged)
        }
        notes.font = DGFont.font(.body); notes.adjustsFontForContentSizeCategory = true
        notes.textColor = DGLiquidPalette.inkPrimary
        notes.backgroundColor = .clear
        notes.delegate = self
        notes.accessibilityIdentifier = "contact-notes"
        notes.isScrollEnabled = true
        notes.heightAnchor.constraint(greaterThanOrEqualToConstant: 96).isActive = true
        fieldViews = [
            FormField(title: L("Name"), control: name),
            FormField(title: L("Phone number or SIP address"), control: address),
            FormField(title: L("Email (optional)"), control: email),
            FormField(title: L("Notes (optional)"), control: notes),
        ]
        updateDirtyState()
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        navigationController?.presentationController?.delegate = self
        presentationController?.delegate = self
        updateDirtyState()
    }

    func textViewDidChange(_ textView: UITextView) {
        updateDirtyState()
    }

    private func updateDirtyState() {
        let block = isDirty || saving
        isModalInPresentation = block
        navigationController?.isModalInPresentation = block
    }

    func presentationControllerDidAttemptToDismiss(_ presentationController: UIPresentationController) {
        guard !saving else { return }
        confirmDiscard()
    }

    override func numberOfSections(in tableView: UITableView) -> Int { original == nil ? 1 : 2 }
    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { section == 0 ? 4 : 3 }
    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        section == 0 ? L("Name and phone number or SIP address are required. Contacts stay on this device until you export them.") : nil
    }
    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = UITableViewCell(style: .default, reuseIdentifier: nil)
        cell.backgroundColor = DGLiquidPalette.card
        if indexPath.section == 1 {
            let actionTitle = [L("Call"), L("Copy Number or Address"), L("Delete contact")][indexPath.row]
            cell.textLabel?.text = actionTitle
            cell.textLabel?.textColor = indexPath.row == 2 ? DGLiquidPalette.missedText : DGLiquidPalette.accent
            cell.textLabel?.font = DGFont.font(.body)
            cell.textLabel?.adjustsFontForContentSizeCategory = true
            cell.configureInteractiveActionAccessibility(
                label: actionTitle,
                identifier: indexPath.row == 0 ? "contact-call" : nil
            )
            return cell
        }
        let control = fieldViews[indexPath.row]
        control.removeFromSuperview()
        cell.contentView.addSubview(control)
        control.translatesAutoresizingMaskIntoConstraints = false
        let margins = cell.contentView.layoutMarginsGuide
        NSLayoutConstraint.activate([
            control.leadingAnchor.constraint(equalTo: margins.leadingAnchor), control.trailingAnchor.constraint(equalTo: margins.trailingAnchor),
            control.topAnchor.constraint(equalTo: margins.topAnchor), control.bottomAnchor.constraint(equalTo: margins.bottomAnchor),
        ])
        cell.selectionStyle = .none
        return cell
    }
    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? {
        section == 0 ? L("Contact details") : L("Actions")
    }
    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        guard indexPath.section == 1, let original, !saving else { return }
        if indexPath.row == 0 {
            // Finish dismissing before CallKit can emit a new call and present its screen above this editor.
            setSaving(true)
            let call = onCall
            dismiss(animated: true) { call(original) }
        } else if indexPath.row == 1 {
            UIPasteboard.general.string = original.address
            ToastBannerView.show(in: self, message: L("Number copied"))
        } else {
            let alert = UIAlertController(title: L("Delete contact?"), message: L("This removes the contact from this device."), preferredStyle: .alert)
            alert.addAction(UIAlertAction(title: L("Cancel"), style: .cancel))
            alert.addAction(UIAlertAction(title: L("Delete"), style: .destructive) { [weak self] _ in self?.deleteContact() })
            present(alert, animated: true)
        }
    }

    private func cancel() {
        guard !saving else { return }
        if isDirty { confirmDiscard() } else { dismiss(animated: true) }
    }

    private func confirmDiscard() {
        let alert = UIAlertController(title: L("Discard changes?"), message: L("You have unsaved changes."), preferredStyle: .alert)
        alert.addAction(UIAlertAction(title: L("Keep Editing"), style: .cancel))
        alert.addAction(UIAlertAction(title: L("Discard"), style: .destructive) { [weak self] _ in self?.dismiss(animated: true) })
        present(alert, animated: true)
    }

    private func setSaving(_ value: Bool) {
        saving = value
        navigationItem.leftBarButtonItem?.isEnabled = !value
        navigationItem.rightBarButtonItem?.isEnabled = !value
        tableView.isUserInteractionEnabled = !value
        updateDirtyState()
    }
    private func save() {
        guard !saving else { return }
        let contact = Contact(id: identity, name: name.text ?? "", address: address.text ?? "", email: email.text ?? "", notes: notes.text ?? "")
        setSaving(true)
        Task {
            do { try await env.contacts.save(contact, creating: original == nil); dismiss(animated: true) }
            catch { showError(PresentableError(title: L("Could not save contact"), detail: error.localizedDescription)) }
            setSaving(false)
        }
    }
    private func deleteContact() {
        guard !saving else { return }
        setSaving(true)
        Task {
            do { try await env.contacts.delete(identity); dismiss(animated: true) }
            catch { showError(PresentableError(title: L("Could not delete contact"), detail: error.localizedDescription)) }
            setSaving(false)
        }
    }
}

/// Bounded file operations on a worker, separate from UI and the address-book repository.
enum ContactsDocumentFiles {
    static func readImport(_ url: URL) async throws -> String {
        try await Task.detached {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let handle = try FileHandle(forReadingFrom: url)
            defer { try? handle.close() }
            var bytes = Data()
            while bytes.count <= ContactsCSV.maxImportBytes {
                let chunk = try handle.read(upToCount: min(64 * 1024, ContactsCSV.maxImportBytes + 1 - bytes.count)) ?? Data()
                if chunk.isEmpty { break }
                bytes.append(chunk)
            }
            guard bytes.count <= ContactsCSV.maxImportBytes else { throw ContactsError.tooLarge }
            guard let text = String(data: bytes, encoding: .utf8) else { throw ContactsError.invalidCSV(row: 1) }
            return text
        }.value
    }
    static func prepareExport(_ csv: String) async throws -> URL {
        try await Task.detached {
            let directory = FileManager.default.temporaryDirectory.appendingPathComponent("contacts-\(UUID().uuidString)", isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            let url = directory.appendingPathComponent("contacts.csv")
            do { try Data(csv.utf8).write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication]) }
            catch { try? FileManager.default.removeItem(at: directory); throw error }
            return url
        }.value
    }
    static func cleanup(_ url: URL) async {
        _ = await Task.detached {
            let directory = url.deletingLastPathComponent().standardizedFileURL
            guard directory.deletingLastPathComponent() == FileManager.default.temporaryDirectory.standardizedFileURL,
                  directory.lastPathComponent.hasPrefix("contacts-"), url.lastPathComponent == "contacts.csv"
            else { return }
            try? FileManager.default.removeItem(at: directory)
        }.value
    }
}
