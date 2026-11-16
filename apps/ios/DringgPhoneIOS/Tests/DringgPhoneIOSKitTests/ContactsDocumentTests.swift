import DringgAppCore
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class ContactsDocumentTests: XCTestCase {
    func testExportProducesImportableUTF8AndCleansOnlyItsOwnDirectory() async throws {
        let contacts = [Contact(name: "Élodie", address: "600", notes: "two\nlines")]
        let url = try await ContactsDocumentFiles.prepareExport(ContactsCSV.encode(contacts))
        XCTAssertEqual(url.lastPathComponent, "contacts.csv")
        let imported = try await ContactsDocumentFiles.readImport(url)
        let parsed = try ContactsCSV.decode(imported)
        XCTAssertEqual(parsed[0].name, "Élodie")
        XCTAssertEqual(parsed[0].notes, "two\nlines")
        await ContactsDocumentFiles.cleanup(url)
        XCTAssertFalse(FileManager.default.fileExists(atPath: url.deletingLastPathComponent().path))
    }

    func testImportsRejectNonUTF8AndOversizedFiles() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("contacts-read-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let url = dir.appendingPathComponent("import.csv")
        try Data([0xff, 0xfe, 0xff]).write(to: url)
        do { _ = try await ContactsDocumentFiles.readImport(url); XCTFail("Invalid UTF-8 accepted") }
        catch { XCTAssertEqual(error as? ContactsError, .invalidCSV(row: 1)) }
        try Data(repeating: 65, count: ContactsCSV.maxImportBytes + 1).write(to: url)
        do { _ = try await ContactsDocumentFiles.readImport(url); XCTFail("Oversized file accepted") }
        catch { XCTAssertEqual(error as? ContactsError, .tooLarge) }
    }

    func testCleanupRefusesUnrelatedDirectory() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("unrelated-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("contacts.csv")
        try Data("keep".utf8).write(to: url)
        await ContactsDocumentFiles.cleanup(url)
        XCTAssertEqual(try Data(contentsOf: url), Data("keep".utf8))
    }

    func testContactsTabKeepsRecentsIndexAndGivesSettingsItsOwnIndex() {
        XCTAssertEqual(AppTab.allCases, [.keypad, .recents, .contacts, .settings])
        XCTAssertEqual(AppTab.recents.rawValue, 1)
        XCTAssertEqual(AppTab.contacts.rawValue, 2)
        XCTAssertEqual(AppTab.settings.rawValue, 3)
    }
}
