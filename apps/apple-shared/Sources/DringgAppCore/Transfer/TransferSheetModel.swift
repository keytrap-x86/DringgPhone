import DringgKit
import Foundation
import Observation

/// One person in the transfer sheet's contact picker. The address book stores one number per entry, so entries that
/// share a name (ignoring case and surrounding spaces) are shown as one person with several numbers to choose from.
public struct TransferContact: Identifiable, Equatable, Sendable {
    /// The first entry's id: stable while the book is unchanged.
    public let id: UUID
    public let name: String
    /// The person's entries, in address-book order. Never empty.
    public let numbers: [Contact]
    public var needsNumberChoice: Bool { numbers.count > 1 }

    /// Groups `matches` (a search result) by name. A person appears when any of their entries matches, with every
    /// number `book` holds for them, so the choice is never silently narrowed by the search text.
    public static func group(_ matches: [Contact], in book: [Contact]) -> [TransferContact] {
        var byName: [String: [Contact]] = [:]
        for contact in book { byName[key(contact.name), default: []].append(contact) }
        var seen = Set<String>(), people: [TransferContact] = []
        for contact in matches {
            let k = key(contact.name)
            guard seen.insert(k).inserted, let numbers = byName[k], let first = numbers.first else { continue }
            people.append(TransferContact(id: first.id, name: first.name, numbers: numbers))
        }
        return people
    }

    static func key(_ name: String) -> String { name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }

    /// "602" or "602 · Mobile": the first line of the entry's notes tells two numbers of one person apart.
    public static func numberLabel(_ entry: Contact) -> String {
        let note = NotificationText.sanitize(entry.notes.split(whereSeparator: \.isNewline).first.map(String.init) ?? "", maxCharacters: 40)
        let address = NotificationText.sanitize(entry.address, maxCharacters: 160)
        return note.isEmpty ? address : "\(address) \u{00B7} \(note)"
    }
}

/// State of the transfer sheet: blind or supervised, to a typed destination or a picked contact. The destination
/// follows the dial field's input rules (`DialInput`); the core validates it and its error is shown inline in the sheet.
@MainActor
@Observable
public final class TransferSheetModel: Identifiable {
    public let callID: CallID
    public let remoteName: String
    public var destination = ""
    public var mode: TransferMode = .blind
    public private(set) var error: PresentableError?
    public private(set) var submitting = false

    /// Search text of the contact picker.
    public var contactQuery = ""
    /// The picked person, nil while the destination is typed by hand.
    public private(set) var selectedContact: TransferContact?
    /// The entry of `selectedContact` whose number is the destination. nil until chosen when the person has several.
    public private(set) var selectedNumberID: Contact.ID?
    /// Why the address book could not be loaded for the picker (typing a number still works).
    public private(set) var contactsError: PresentableError?

    /// At most this many people are listed; the user refines the search beyond that.
    public static let contactLimit = 64

    @ObservationIgnored private let store: AppStore
    @ObservationIgnored private let contacts: ContactsModel?

    public init(store: AppStore, callID: CallID, remoteName: String, contacts: ContactsModel? = nil) {
        self.store = store; self.callID = callID; self.remoteName = NotificationText.sanitize(remoteName)
        self.contacts = contacts
    }

    // MARK: contact picker

    /// The picker is offered when the app's address book has at least one entry.
    public var hasContacts: Bool { !(contacts?.contacts.isEmpty ?? true) }

    private var matchingContacts: [TransferContact] {
        guard let contacts else { return [] }
        return TransferContact.group(contacts.search(contactQuery), in: contacts.contacts)
    }

    /// People matching `contactQuery`, capped at `contactLimit`. The picked person stays listed even when the search
    /// text no longer matches, so the picker never shows a selection it does not list.
    public var contactChoices: [TransferContact] {
        var list = Array(matchingContacts.prefix(Self.contactLimit))
        if let selectedContact, !list.contains(where: { $0.id == selectedContact.id }) { list.insert(selectedContact, at: 0) }
        return list
    }

    public var contactChoicesTruncated: Bool { matchingContacts.count > Self.contactLimit }

    /// Loads the address book when the sheet opens before the Contacts tab did. A failure leaves typing available.
    public func loadContactsIfNeeded() async {
        guard let contacts, !contacts.loaded, !contacts.busy else { return }
        do { try await contacts.load(); contactsError = nil }
        catch { contactsError = PresentableError(title: L("Contacts could not be loaded"), detail: error.localizedDescription) }
    }

    /// Picks a person (nil: back to a typed destination). One number becomes the destination at once; with several
    /// the destination stays empty until `selectNumber`.
    public func selectContact(_ id: TransferContact.ID?) {
        guard !submitting else { return }
        guard let id else {
            if selectedContact != nil { selectedContact = nil; selectedNumberID = nil; destination = ""; error = nil }
            return
        }
        guard let person = contactChoices.first(where: { $0.id == id }), person != selectedContact else { return }
        selectedContact = person
        error = nil
        if person.needsNumberChoice { selectedNumberID = nil; destination = "" }
        else { selectedNumberID = person.numbers[0].id; destination = person.numbers[0].address }
    }

    /// Chooses which number of the picked person to transfer to.
    public func selectNumber(_ id: Contact.ID?) {
        guard !submitting, let entry = selectedContact?.numbers.first(where: { $0.id == id }) else { return }
        selectedNumberID = entry.id
        destination = entry.address
        error = nil
    }

    private var selectedAddress: String? {
        selectedContact?.numbers.first { $0.id == selectedNumberID }?.address
    }

    /// Why Transfer is disabled, nil when it can be submitted.
    public var disabledReason: String? {
        guard let call = store.state.calls[callID], call.state == .active else { return L("The call is no longer active.") }
        if store.supervisedTransfer != nil { return L("Finish or cancel the supervised transfer first.") }
        if !TransferPresentation.canStart(call.transfer) { return L("A transfer of this call is already in progress.") }
        if DialInput.destination(from: destination).isEmpty {
            if selectedContact?.needsNumberChoice == true, selectedNumberID == nil { return L("Choose which number to use.") }
            return L("Enter a number or address.")
        }
        if submitting { return L("Transferring\u{2026}") }
        return nil
    }

    /// The destination field changed. A picked contact's address is kept exactly as saved; anything else is the user
    /// typing or pasting, which ends the contact selection.
    public func destinationChanged(old: String, new: String) {
        if selectedContact != nil {
            if new == (selectedAddress ?? "") { error = nil; return }
            selectedContact = nil; selectedNumberID = nil
        }
        let s = DialInput.sanitiseChange(old: old, new: new)
        if s != new { destination = s }
        error = nil
    }

    /// Asks the core to transfer. True when it accepted the request (the sheet closes; progress shows on the call).
    /// The core's error (bad destination, wrong state) stays in `error`.
    public func submit() async -> Bool {
        guard disabledReason == nil else { return false }
        submitting = true; error = nil
        defer { submitting = false }
        let destination = DialInput.destination(from: destination)
        let result = mode == .supervised
            ? await store.beginSupervisedTransfer(callID, to: destination)
            : await store.transfer(callID, to: destination)
        switch result {
        case .success: return true
        case .failure(let e): error = e; return false
        }
    }
}
