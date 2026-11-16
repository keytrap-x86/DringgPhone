import DringgAppCore
import Foundation
import XCTest
@testable import DringgPhoneUI

@MainActor
final class ContactsFileAccessTests: XCTestCase {
    private func temporary() throws -> URL {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("contacts-files-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false)
        return directory
    }

    private func assertProtected(_ target: URL, storage: URL, file: StaticString = #filePath, line: UInt = #line) async {
        do {
            try await ContactsFileAccess.writeCSV("name,address,email,notes\nNew,601,,\n", to: target, protecting: storage)
            XCTFail("Address book export was accepted", file: file, line: line)
        } catch {
            XCTAssertEqual(error as? ContactsFileAccessError, .protectedAddressBook, file: file, line: line)
        }
    }

    func testUTF8CSVExportRoundTripsAndCanReplaceAnEarlierExport() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let target = directory.appendingPathComponent("export.csv")
        let storage = directory.appendingPathComponent("contacts.csv")
        let original = Data("original address book".utf8)
        try original.write(to: storage)
        try Data("old export".utf8).write(to: target)
        let csv = ContactsCSV.encode([Contact(name: "Élodie, 李", address: "600", notes: "first\nsecond \"quoted\" line")])
        try await ContactsFileAccess.writeCSV(csv, to: target, protecting: storage)
        let imported = try await ContactsFileAccess.readCSV(at: target)
        XCTAssertEqual(imported, csv)
        XCTAssertEqual(try ContactsCSV.decode(imported).first?.notes, "first\nsecond \"quoted\" line")
        XCTAssertEqual(try Data(contentsOf: storage), original)
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: directory.path)), ["contacts.csv", "export.csv"])
    }

    func testReadRejectsInvalidUTF8AndBoundsActualBytes() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let target = directory.appendingPathComponent("import.csv")
        try Data([0xff, 0xfe, 0xff]).write(to: target)
        do { _ = try await ContactsFileAccess.readCSV(at: target); XCTFail("Invalid UTF-8 accepted") }
        catch { XCTAssertEqual(error as? ContactsError, .invalidCSV(row: 1)) }
        try Data(repeating: 65, count: ContactsCSV.maxImportBytes).write(to: target)
        let atLimit = try await ContactsFileAccess.readCSV(at: target)
        XCTAssertEqual(atLimit.utf8.count, ContactsCSV.maxImportBytes)
        try Data(repeating: 65, count: ContactsCSV.maxImportBytes + 1).write(to: target)
        do { _ = try await ContactsFileAccess.readCSV(at: target); XCTFail("Oversized file accepted") }
        catch { XCTAssertEqual(error as? ContactsError, .tooLarge) }
    }

    func testOversizedExportLeavesPreviousFileUnchanged() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let target = directory.appendingPathComponent("export.csv")
        let before = Data("keep this export".utf8)
        try before.write(to: target)
        do {
            try await ContactsFileAccess.writeCSV(String(repeating: "é", count: ContactsCSV.maxImportBytes / 2 + 1),
                                                 to: target, protecting: directory.appendingPathComponent("contacts.csv"))
            XCTFail("Oversized export accepted")
        } catch { XCTAssertEqual(error as? ContactsError, .tooLarge) }
        XCTAssertEqual(try Data(contentsOf: target), before)
    }

    func testDirectStoragePathIsProtectedEvenWhenMissingOrCorrupt() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let storage = directory.appendingPathComponent("contacts.csv")
        await assertProtected(storage, storage: storage)
        let linkedParent = directory.appendingPathComponent("linked", isDirectory: true)
        try FileManager.default.createSymbolicLink(at: linkedParent, withDestinationURL: directory)
        await assertProtected(linkedParent.appendingPathComponent("contacts.csv"), storage: storage)
        if try directory.resourceValues(forKeys: [.volumeSupportsCaseSensitiveNamesKey]).volumeSupportsCaseSensitiveNames == false {
            await assertProtected(directory.appendingPathComponent("CONTACTS.csv"), storage: storage)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: storage.path))
        let corrupt = Data("corrupt storage still belongs to the address book".utf8)
        try corrupt.write(to: storage)
        await assertProtected(directory.appendingPathComponent("./contacts.csv"), storage: storage)
        XCTAssertEqual(try Data(contentsOf: storage), corrupt)
    }

    func testSymlinksHardLinksFinderAliasesAndLinkedParentsCannotOverwriteStorage() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let storage = directory.appendingPathComponent("contacts.csv")
        let before = Data("corrupt storage: identity check must work without a header".utf8)
        try before.write(to: storage)
        let symbolic = directory.appendingPathComponent("symbolic.csv")
        try FileManager.default.createSymbolicLink(at: symbolic, withDestinationURL: storage)
        let hard = directory.appendingPathComponent("hard.csv")
        try FileManager.default.linkItem(at: storage, to: hard)
        let alias = directory.appendingPathComponent("alias.csv")
        let bookmark = try storage.bookmarkData(options: .suitableForBookmarkFile, includingResourceValuesForKeys: nil, relativeTo: nil)
        try URL.writeBookmarkData(bookmark, to: alias)
        let linkedParent = directory.appendingPathComponent("linked", isDirectory: true)
        try FileManager.default.createSymbolicLink(at: linkedParent, withDestinationURL: directory)
        for target in [symbolic, hard, alias, linkedParent.appendingPathComponent("contacts.csv")] {
            await assertProtected(target, storage: storage)
            XCTAssertEqual(try Data(contentsOf: storage), before)
        }
    }

    func testRepositoryHeaderProtectsCopiedStorageAndFailedExportKeepsOtherFiles() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let storage = directory.appendingPathComponent("contacts.csv")
        let copied = directory.appendingPathComponent("copied.csv")
        let bytes = Data(ContactsCSV.encodeStorage([Contact(name: "Alice", address: "600")]).utf8)
        try bytes.write(to: copied)
        await assertProtected(copied, storage: storage)
        XCTAssertEqual(try Data(contentsOf: copied), bytes)
        let target = directory.appendingPathComponent("directory.csv", isDirectory: true)
        try FileManager.default.createDirectory(at: target, withIntermediateDirectories: false)
        let marker = target.appendingPathComponent("keep")
        try Data("keep".utf8).write(to: marker)
        do {
            try await ContactsFileAccess.writeCSV("name,address,email,notes\n", to: target, protecting: storage)
            XCTFail("Directory replaced by export")
        } catch {}
        XCTAssertEqual(try Data(contentsOf: marker), Data("keep".utf8))
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: directory.path)), ["copied.csv", "directory.csv"])
    }
}
