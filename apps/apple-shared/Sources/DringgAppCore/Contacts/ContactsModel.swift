import Foundation
import Observation

public struct Contact: Identifiable, Equatable, Sendable {
    public let id: UUID
    public var name: String
    public var address: String
    public var email: String
    public var notes: String
    public init(id: UUID = UUID(), name: String, address: String, email: String = "", notes: String = "") {
        self.id = id; self.name = name; self.address = address; self.email = email; self.notes = notes
    }
}

public enum ContactsError: Error, LocalizedError, Equatable, Sendable {
    case notLoaded, busy, invalidName, invalidAddress, invalidEmail, invalidNotes, duplicate, notFound, tooLarge, tooMany, invalidFile
    case invalidCSV(row: Int)
    public var errorDescription: String? {
        switch self {
        case .notLoaded: L("Load contacts successfully before making changes.")
        case .busy: L("A contacts operation is already in progress.")
        case .invalidName: L("Enter a contact name of at most 256 UTF-8 bytes without control characters.")
        case .invalidAddress: L("Enter a phone number or SIP address of at most 1024 UTF-8 bytes without whitespace or control characters.")
        case .invalidEmail: L("Email must be at most 320 UTF-8 bytes without whitespace or control characters.")
        case .invalidNotes: L("Notes must be at most 4096 UTF-8 bytes without control characters other than line breaks or tabs.")
        case .duplicate: L("A contact with this number or SIP address already exists.")
        case .notFound: L("This contact no longer exists.")
        case .tooLarge: L("Contact data exceeds the 5 MiB CSV size limit.")
        case .tooMany: L("The address book can contain at most 10,000 contacts.")
        case .invalidFile: L("The saved contacts file is invalid. It has been left unchanged.")
        case .invalidCSV(let row): L("CSV record \(row) is invalid. Check the columns, quoting, and required name and address fields.")
        }
    }
}

public struct ContactsImportSummary: Equatable, Sendable {
    public let imported: Int
    public let skipped: Int
    public init(imported: Int, skipped: Int) { self.imported = imported; self.skipped = skipped }
}

/// Implementations persist the whole list atomically. Their executor owns disk work, never the UI actor.
public protocol ContactsRepository: Sendable {
    func load() async throws -> [Contact]
    func save(_ contacts: [Contact]) async throws
}

public actor InMemoryContactsRepository: ContactsRepository {
    private var contacts: [Contact]
    public init(contacts: [Contact] = []) { self.contacts = contacts }
    public func load() -> [Contact] { contacts }
    public func save(_ contacts: [Contact]) { self.contacts = contacts }
}

@MainActor
@Observable
public final class ContactsModel {
    private struct SearchKey {
        let name: String
        let address: String
        let email: String
        let notes: String

        init(_ contact: Contact) {
            name = contact.name.folding(options: .caseInsensitive, locale: nil)
            address = contact.address.folding(options: .caseInsensitive, locale: nil)
            email = contact.email.folding(options: .caseInsensitive, locale: nil)
            notes = contact.notes.folding(options: .caseInsensitive, locale: nil)
        }
    }

    public private(set) var contacts: [Contact] = []
    public private(set) var loaded = false
    public private(set) var busy = false
    @ObservationIgnored private let repository: any ContactsRepository
    @ObservationIgnored private var searchIndex: [SearchKey] = []

    public init(repository: any ContactsRepository) { self.repository = repository }

    public func load() async throws {
        guard !busy else { throw ContactsError.busy }
        busy = true; loaded = false
        defer { busy = false }
        let next = try await repository.load()
        try ContactsCSV.validateBook(next)
        apply(next); loaded = true
    }

    public func search(_ query: String) -> [Contact] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        if q.isEmpty { return contacts }
        let folded = q.folding(options: .caseInsensitive, locale: nil)
        let number = DialInput.sanitisePaste(folded)
        let checkNumber = !number.isEmpty && number != folded
        var matches: [Contact] = []
        for (contact, key) in zip(contacts, searchIndex) {
            if key.name.contains(folded)
                || key.address.contains(folded)
                || key.email.contains(folded)
                || key.notes.contains(folded)
                || (checkNumber && key.address.contains(number))
            {
                matches.append(contact)
            }
        }
        return matches
    }

    @discardableResult
    public func save(_ contact: Contact, creating: Bool) async throws -> Contact {
        try begin()
        defer { busy = false }
        let valid = try ContactsCSV.validated(contact)
        let existing = contacts.firstIndex { $0.id == valid.id }
        if creating ? existing != nil : existing == nil { throw ContactsError.notFound }
        if contacts.contains(where: { $0.id != valid.id && ContactsCSV.addressKey($0.address) == ContactsCSV.addressKey(valid.address) }) {
            throw ContactsError.duplicate
        }
        var next = contacts
        if let existing { next[existing] = valid } else { next.append(valid) }
        try await commit(next)
        return valid
    }

    public func delete(_ id: UUID) async throws {
        try begin()
        defer { busy = false }
        guard contacts.contains(where: { $0.id == id }) else { throw ContactsError.notFound }
        try await commit(contacts.filter { $0.id != id })
    }

    public func importCSV(_ text: String) async throws -> ContactsImportSummary {
        try begin()
        defer { busy = false }
        // Parse every record before the first save, including records that duplicate existing contacts.
        let incoming = try ContactsCSV.decode(text)
        var next = contacts
        var addresses = Set(next.map { ContactsCSV.addressKey($0.address) })
        var skipped = 0
        for contact in incoming {
            if addresses.insert(ContactsCSV.addressKey(contact.address)).inserted { next.append(contact) }
            else { skipped += 1 }
        }
        let count = next.count - contacts.count
        if count > 0 { try await commit(next) }
        return ContactsImportSummary(imported: count, skipped: skipped)
    }

    public func exportCSV() throws -> String {
        guard loaded else { throw ContactsError.notLoaded }
        guard !busy else { throw ContactsError.busy }
        return ContactsCSV.encode(contacts)
    }

    private func begin() throws {
        guard loaded else { throw ContactsError.notLoaded }
        guard !busy else { throw ContactsError.busy }
        busy = true
    }
    private func commit(_ next: [Contact]) async throws {
        try ContactsCSV.validateBook(next)
        try await repository.save(next)
        apply(next)
    }
    private func apply(_ next: [Contact]) {
        let ordered = sorted(next)
        contacts = ordered
        searchIndex = ordered.map(SearchKey.init)
    }
    private func sorted(_ contacts: [Contact]) -> [Contact] {
        contacts.map { ($0.name.lowercased(), $0) }
            .sorted { a, b in
                if a.0 != b.0 { return a.0 < b.0 }
                return a.1.address < b.1.address
            }
            .map(\.1)
    }
}

/// Shared UTF-8 interchange contract with desktop and Android. No platform framework or third-party parser.
public enum ContactsCSV {
    public static let maxImportBytes = 5 * 1024 * 1024
    public static let maxStorageBytes = 8 * 1024 * 1024
    public static let maxContacts = 10_000
    public static let storageHeader = "# dringg-contacts 1\n"

    public static func validated(_ contact: Contact) throws -> Contact {
        var c = contact
        c.name = c.name.trimmingCharacters(in: .whitespacesAndNewlines)
        c.address = c.address.trimmingCharacters(in: .whitespacesAndNewlines)
        c.email = c.email.trimmingCharacters(in: .whitespacesAndNewlines)
        func controls(_ s: String) -> Bool { s.unicodeScalars.contains { isControl($0.value) } }
        guard !c.name.isEmpty, c.name.utf8.count <= 256, !controls(c.name) else { throw ContactsError.invalidName }
        guard !c.address.isEmpty, c.address.utf8.count <= 1024, !controls(c.address) else { throw ContactsError.invalidAddress }
        c.address = normalizedDestination(c.address)
        guard !c.address.isEmpty, !c.address.contains(where: { $0.isWhitespace || "<>\"".contains($0) }) else { throw ContactsError.invalidAddress }
        guard c.email.utf8.count <= 320, !controls(c.email), !c.email.contains(where: \.isWhitespace) else { throw ContactsError.invalidEmail }
        guard c.notes.utf8.count <= 4096,
              !c.notes.unicodeScalars.contains(where: { isControl($0.value) && ![9, 10, 13].contains($0.value) })
        else { throw ContactsError.invalidNotes }
        return c
    }

    /// Match Rust char::is_control and Kotlin isISOControl; Unicode joiners in names remain portable.
    private static func isControl(_ scalar: UInt32) -> Bool { scalar < 0x20 || (0x7f...0x9f).contains(scalar) }

    private static func normalizedDestination(_ address: String) -> String {
        let value = String(address.unicodeScalars.filter { !isControl($0.value) }).trimmingCharacters(in: .whitespacesAndNewlines)
        let digits = "0123456789"
        if value.contains(where: { digits.contains($0) }), value.allSatisfy({ "0123456789+*#-().\u{00a0} ".contains($0) }) {
            return String(value.filter { "0123456789+*#".contains($0) })
        }
        return value
    }

    public static func addressKey(_ address: String) -> String {
        let normalized = normalizedDestination(address)
        let lower = normalized.lowercased()
        if lower.hasPrefix("tel:") { return normalizedDestination(String(normalized.dropFirst(4))) }
        var scheme = "sip", rest = normalized
        if lower.hasPrefix("sips:") { scheme = "sips"; rest = String(normalized.dropFirst(5)) }
        else if lower.hasPrefix("sip:") { rest = String(normalized.dropFirst(4)) }
        if let at = rest.lastIndex(of: "@") {
            let user = rest[..<at], hostStart = rest.index(after: at)
            let suffix = rest[hostStart...]
            let end = suffix.firstIndex(where: { $0 == ";" || $0 == "?" }) ?? rest.endIndex
            return "\(scheme):\(user)@\(rest[hostStart..<end].lowercased())\(rest[end...])"
        }
        return lower.hasPrefix("sip:") || lower.hasPrefix("sips:") ? "\(scheme):\(rest)" : normalized
    }

    public static func validateBook(_ contacts: [Contact]) throws {
        guard contacts.count <= maxContacts else { throw ContactsError.tooMany }
        var csvBytes = 26 // "name,address,email,notes\r\n"
        var ids = Set<UUID>(minimumCapacity: contacts.count)
        var addresses = Set<String>(minimumCapacity: contacts.count)
        for contact in contacts {
            guard try validated(contact) == contact, ids.insert(contact.id).inserted else { throw ContactsError.invalidFile }
            guard addresses.insert(addressKey(contact.address)).inserted else { throw ContactsError.duplicate }
            csvBytes += 13 + contact.name.utf8.count + contact.address.utf8.count
                + contact.email.utf8.count + contact.notes.utf8.count
                + quoteCount(contact.name) + quoteCount(contact.address)
                + quoteCount(contact.email) + quoteCount(contact.notes)
        }
        guard csvBytes <= maxImportBytes else { throw ContactsError.tooLarge }
    }

    private static func quoteCount(_ s: String) -> Int {
        var n = 0
        for b in s.utf8 where b == 0x22 { n += 1 }
        return n
    }

    public static func encode(_ contacts: [Contact]) -> String { csv(contacts, ids: false) }
    public static func encodeStorage(_ contacts: [Contact]) -> String { storageHeader + csv(contacts, ids: true) }

    public static func decode(_ text: String) throws -> [Contact] {
        guard text.utf8.count <= maxImportBytes else { throw ContactsError.tooLarge }
        let rows = try parse(text.hasPrefix("\u{feff}") ? String(text.dropFirst()) : text)
        guard let header = rows.first else { throw ContactsError.invalidCSV(row: 1) }
        let columns = header.map { field -> String in
            let name = field.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return ["phone", "number", "phone number", "sip", "sip address"].contains(name) ? "address" : name
        }
        guard !columns.contains(""), Set(columns).count == columns.count,
              let name = columns.firstIndex(of: "name"), let address = columns.firstIndex(of: "address")
        else { throw ContactsError.invalidCSV(row: 1) }
        let email = columns.firstIndex(of: "email"), notes = columns.firstIndex(of: "notes")
        return try rows.enumerated().dropFirst().map { index, row in
            guard row.count == columns.count else { throw ContactsError.invalidCSV(row: index + 1) }
            do {
                return try validated(Contact(name: row[name], address: row[address], email: email.map { row[$0] } ?? "", notes: notes.map { row[$0] } ?? ""))
            } catch { throw ContactsError.invalidCSV(row: index + 1) }
        }
    }

    public static func decodeStorage(_ text: String) throws -> [Contact] {
        guard text.utf8.count <= maxStorageBytes else { throw ContactsError.tooLarge }
        guard text.hasPrefix(storageHeader) else { throw ContactsError.invalidFile }
        let rows = try parse(String(text.dropFirst(storageHeader.count)))
        guard rows.first == ["id", "name", "address", "email", "notes"] else { throw ContactsError.invalidFile }
        let contacts = try rows.dropFirst().map { row -> Contact in
            guard row.count == 5, let id = UUID(uuidString: row[0]) else { throw ContactsError.invalidFile }
            return Contact(id: id, name: row[1], address: row[2], email: row[3], notes: row[4])
        }
        try validateBook(contacts)
        return contacts
    }

    private static func csv(_ contacts: [Contact], ids: Bool) -> String {
        func quoted(_ s: String) -> String { "\"" + s.replacingOccurrences(of: "\"", with: "\"\"") + "\"" }
        var text = (ids ? "id," : "") + "name,address,email,notes\r\n"
        for c in contacts {
            text += (ids ? c.id.uuidString.lowercased() + "," : "")
            text += [c.name, c.address, c.email, c.notes].map(quoted).joined(separator: ",") + "\r\n"
        }
        return text
    }

    private static func parse(_ text: String) throws -> [[String]] {
        let bytes = Array(text.utf8)
        var rows: [[String]] = [], row: [String] = [], field: [UInt8] = []
        var quoted = false, closedQuote = false, started = false, i = 0
        func finishField() { row.append(String(decoding: field, as: UTF8.self)); field.removeAll(keepingCapacity: true) }
        while i < bytes.count {
            let byte = bytes[i]; i += 1
            guard byte != 0 else { throw ContactsError.invalidCSV(row: rows.count + 1) }
            if quoted {
                if byte == 34 {
                    if i < bytes.count, bytes[i] == 34 { i += 1; field.append(34) }
                    else { quoted = false; closedQuote = true }
                } else { field.append(byte) }
                continue
            }
            switch byte {
            case 34:
                guard !started, field.isEmpty else { throw ContactsError.invalidCSV(row: rows.count + 1) }
                quoted = true; started = true
            case 44:
                finishField()
                guard row.count < 64 else { throw ContactsError.invalidCSV(row: rows.count + 1) }
                started = false; closedQuote = false
            case 10, 13:
                if byte == 13, i < bytes.count, bytes[i] == 10 { i += 1 }
                if started || !row.isEmpty || !field.isEmpty { finishField(); rows.append(row); row.removeAll(keepingCapacity: true) }
                guard rows.count <= maxContacts + 1 else { throw ContactsError.tooMany }
                started = false; closedQuote = false
            default:
                guard !closedQuote else { throw ContactsError.invalidCSV(row: rows.count + 1) }
                field.append(byte); started = true
            }
        }
        guard !quoted else { throw ContactsError.invalidCSV(row: rows.count + 1) }
        if started || !row.isEmpty || !field.isEmpty { finishField(); rows.append(row) }
        guard rows.count <= maxContacts + 1 else { throw ContactsError.tooMany }
        return rows
    }
}
