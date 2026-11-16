import DringgAppCore
import XCTest
@testable import DringgAppleServices

@MainActor
final class FileContactsRepositoryTests: XCTestCase {
    private func temporary() throws -> URL {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("contacts-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        return directory
    }

    func testMissingFileCreatesThenUpdatesAndDeletesAcrossReopen() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("contacts.csv")
        let repo = FileContactsRepository(url: url)
        let empty = try await repo.load()
        XCTAssertTrue(empty.isEmpty)
        let contact = Contact(name: "Alice", address: "600", notes: "line 1\nline 2")
        try await repo.save([contact])
        let reopened = try await FileContactsRepository(url: url).load()
        XCTAssertEqual(reopened, [contact])
        try await repo.save([])
        let deleted = try await repo.load()
        XCTAssertTrue(deleted.isEmpty)
    }

    func testCorruptFileIsNotTreatedAsEmptyAndIsNotOverwritten() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("contacts.csv")
        let bytes = Data("corrupted saved contacts".utf8)
        try bytes.write(to: url)
        let model = ContactsModel(repository: FileContactsRepository(url: url))
        do { try await model.load(); XCTFail("Corrupt file accepted") } catch {}
        do { _ = try await model.save(Contact(name: "New", address: "600"), creating: true); XCTFail("Corrupt file overwritten") } catch {}
        XCTAssertEqual(try Data(contentsOf: url), bytes)
    }

    func testFirstLaunchWithMissingDirectoryAllowsCreatingAndImportingContacts() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("new-install", isDirectory: true).appendingPathComponent("contacts.csv")
        let model = ContactsModel(repository: FileContactsRepository(url: url))

        try await model.load()
        XCTAssertTrue(model.loaded, "A new address book must enable the Add and Import controls")
        XCTAssertFalse(model.busy)
        XCTAssertTrue(model.contacts.isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: url.path), "Loading an empty book does not write a file")

        let alice = try await model.save(Contact(name: "Alice", address: "600"), creating: true)
        let imported = try await model.importCSV("name,address,email,notes\nBob,601,,\n")
        XCTAssertEqual(imported.imported, 1)
        XCTAssertEqual(imported.skipped, 0)
        let reopened = try await FileContactsRepository(url: url).load()
        XCTAssertEqual(reopened, model.contacts)
        XCTAssertEqual(reopened.first, alice)
        XCTAssertEqual(reopened.count, 2)
    }

    func testDirectoryAtStoragePathBlocksEditsAndKeepsItsContents() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("contacts.csv", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false)
        let marker = url.appendingPathComponent("keep")
        let bytes = Data("existing contents".utf8)
        try bytes.write(to: marker)
        let model = ContactsModel(repository: FileContactsRepository(url: url))

        do { try await model.load(); XCTFail("Directory accepted as an empty book") } catch {}
        XCTAssertFalse(model.loaded)
        do {
            _ = try await model.save(Contact(name: "Alice", address: "600"), creating: true)
            XCTFail("Directory replaced by a contacts file")
        } catch { XCTAssertEqual(error as? ContactsError, .notLoaded) }
        do {
            _ = try await model.importCSV("name,address\nBob,601\n")
            XCTFail("Import allowed after a failed load")
        } catch { XCTAssertEqual(error as? ContactsError, .notLoaded) }
        XCTAssertEqual(try Data(contentsOf: marker), bytes)
    }

    func testInvalidSaveKeepsPreviousFile() async throws {
        let directory = try temporary()
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appendingPathComponent("contacts.csv")
        let repo = FileContactsRepository(url: url)
        let contact = Contact(name: "Alice", address: "600")
        try await repo.save([contact])
        let before = try Data(contentsOf: url)
        do { try await repo.save([contact, contact]); XCTFail("Duplicate IDs accepted") } catch {}
        XCTAssertEqual(try Data(contentsOf: url), before)
    }
}
