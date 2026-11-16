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
