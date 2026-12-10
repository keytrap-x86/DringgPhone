import XCTest
@testable import DringgAppCore

private actor FailingContactsRepository: ContactsRepository {
    var contacts: [Contact] = []
    var failRead = false
    var failWrite = false
    func setFailure(read: Bool = false, write: Bool = false) { failRead = read; failWrite = write }
    func load() throws -> [Contact] {
        if failRead { throw CocoaError(.fileReadNoPermission) }
        return contacts
    }
    func save(_ contacts: [Contact]) throws {
        if failWrite { throw CocoaError(.fileWriteOutOfSpace) }
        self.contacts = contacts
    }
}

@MainActor
final class ContactsTests: XCTestCase {
    private func fixture(_ name: String) throws -> String {
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<5 { root.deleteLastPathComponent() }
        return try String(contentsOf: root.appendingPathComponent("tests/fixtures/contacts/\(name)"), encoding: .utf8)
    }

    func testPortableFixtureAndMalformedImportAreTransactional() async throws {
        let model = ContactsModel(repository: InMemoryContactsRepository())
        try await model.load()
        let text = try fixture("portable.csv")
        let summary = try await model.importCSV(text)
        XCTAssertEqual(summary, ContactsImportSummary(imported: 3, skipped: 0))
        let elodie = try XCTUnwrap(model.contacts.first { $0.name.hasPrefix("É") })
        XCTAssertEqual(elodie.address, "+33123456789")
        XCTAssertTrue(elodie.notes.contains("\n"))
        let again = try await model.importCSV(text)
        XCTAssertEqual(again, ContactsImportSummary(imported: 0, skipped: 3))
        let before = model.contacts
        do { _ = try await model.importCSV(fixture("malformed.csv")); XCTFail("Malformed input was accepted") }
        catch { XCTAssertEqual(model.contacts, before) }
    }

    func testCRUDSearchAndStableIdentity() async throws {
        let repo = InMemoryContactsRepository()
        let model = ContactsModel(repository: repo)
        try await model.load()
        let first = try await model.save(Contact(name: "  Élodie  ", address: "+33 (1) 23", email: "a@example.org", notes: "Support"), creating: true)
        XCTAssertEqual(first.address, "+33123")
        var edit = first; edit.name = "Alice"
        let saved = try await model.save(edit, creating: false)
        XCTAssertEqual(saved.id, first.id)
        XCTAssertEqual(model.search("ALIC").count, 1)
        XCTAssertEqual(model.search("+33 (1) 23").count, 1)
        XCTAssertEqual(model.search("SUPPORT").count, 1)
        let restarted = ContactsModel(repository: repo)
        try await restarted.load()
        XCTAssertEqual(restarted.contacts, [edit])
        try await model.delete(first.id)
        XCTAssertTrue(model.contacts.isEmpty)
        let stored = await repo.load()
        XCTAssertTrue(stored.isEmpty)
    }

    func testRoundTripPreservesQuotesUnicodeAndMultilineNotes() throws {
        let contact = Contact(name: "Élodie, \"Support\"", address: "sip:Alice@Example.org", notes: "line 1\r\nline 2, \"quote\"\nlast\ttab")
        let parsed = try ContactsCSV.decode("\u{feff}" + ContactsCSV.encode([contact]))
        XCTAssertEqual(parsed.count, 1)
        XCTAssertEqual(parsed[0].name, contact.name)
        XCTAssertEqual(parsed[0].notes, contact.notes)
        XCTAssertEqual(try ContactsCSV.decodeStorage(ContactsCSV.encodeStorage([contact])), [contact])
        let aliases = try ContactsCSV.decode("notes,Phone,Name,Company\r\n\"two\nlines\",(555) 123,Alice,Work\r\n")
        XCTAssertEqual(aliases[0].address, "555123")
        XCTAssertEqual(aliases[0].notes, "two\nlines")
    }

    func testSIPUserCasePreservedAndPhoneDuplicatesSkipped() async throws {
        let model = ContactsModel(repository: InMemoryContactsRepository())
        try await model.load()
        let result = try await model.importCSV("name,address\nA,sip:Alice@EXAMPLE.org\nB,sip:Alice@example.org\nC,sip:alice@example.org\nD,+33 (1) 23\nE,tel:+33123\n")
        XCTAssertEqual(result, ContactsImportSummary(imported: 3, skipped: 2))
    }

    func testInvalidFilesAndLimits() throws {
        for text in ["", "name\nAlice", "name,name,address\nA,B,600", "name,address\nAlice,600,extra", "name,address\n\"Alice\"oops,600", "name,address\nAli\"ce,600", "name,address\nAlice,\"600\nInjected\"", "name,address\nAlice,\0"] {
            XCTAssertThrowsError(try ContactsCSV.decode(text), text)
        }
        XCTAssertThrowsError(try ContactsCSV.decode(String(repeating: "x", count: ContactsCSV.maxImportBytes + 1)))
        XCTAssertThrowsError(try ContactsCSV.decode("name,address\n" + String(repeating: "A,600\n", count: ContactsCSV.maxContacts + 1)))
        XCTAssertThrowsError(try ContactsCSV.decode(String(repeating: "a,", count: 64) + "z"))
        XCTAssertThrowsError(try ContactsCSV.decodeStorage("# dringg-contacts 2\n"))
        let c = Contact(name: "Alice", address: "600")
        XCTAssertThrowsError(try ContactsCSV.decodeStorage(ContactsCSV.encodeStorage([c, c])))
        XCTAssertEqual(try ContactsCSV.decode("name,address\n"), [])
        let joiner = Contact(name: "Family 👩‍👩‍👧‍👧", address: "sip:a\u{200d}b@example.org", notes: "👩‍💻")
        XCTAssertEqual(try ContactsCSV.validated(joiner), joiner)
    }

    func testFailedWritesLeaveMemoryAndDiskUnchanged() async throws {
        let repo = FailingContactsRepository()
        let model = ContactsModel(repository: repo)
        try await model.load()
        let original = try await model.save(Contact(name: "Existing", address: "600"), creating: true)
        await repo.setFailure(write: true)
        var edit = original; edit.name = "Changed"
        do { _ = try await model.save(edit, creating: false); XCTFail("Expected write failure") } catch {}
        do { try await model.delete(original.id); XCTFail("Expected delete failure") } catch {}
        do { _ = try await model.importCSV("name,address\nNew,601"); XCTFail("Expected import failure") } catch {}
        XCTAssertEqual(model.contacts, [original])
        let disk = try await repo.load()
        XCTAssertEqual(disk, [original])
        XCTAssertFalse(model.busy)
    }

    func testReadFailureBlocksWritesAndCanBeRetried() async throws {
        let repo = FailingContactsRepository()
        let model = ContactsModel(repository: repo)
        await repo.setFailure(read: true)
        do { try await model.load(); XCTFail("Expected read failure") } catch {}
        XCTAssertFalse(model.loaded)
        do { _ = try await model.save(Contact(name: "New", address: "600"), creating: true); XCTFail("Should not overwrite unreadable storage") }
        catch { XCTAssertEqual(error as? ContactsError, .notLoaded) }
        XCTAssertThrowsError(try model.exportCSV())
        await repo.setFailure()
        try await model.load()
        XCTAssertTrue(model.loaded)
    }

    func testSearchEquivalenceAcrossUnicodePhoneAndMutations() async throws {
        let repo = InMemoryContactsRepository()
        let model = ContactsModel(repository: repo)
        try await model.load()

        XCTAssertTrue(model.search("").isEmpty)
        XCTAssertTrue(model.search("   ").isEmpty)

        let elodie = try await model.save(
            Contact(name: "Élodie İstanbul", address: "+33 (1) 23-45", email: "Elodie@Example.ORG", notes: "Support équipe"),
            creating: true
        )
        let greek = try await model.save(
            Contact(name: "ΟΔΥΣΣΕΥΣ", address: "sip:Odysseus@EXAMPLE.org", email: "odysseus@ithaca.gr", notes: "Greek"),
            creating: true
        )

        XCTAssertEqual(model.search("").count, 2)
        XCTAssertEqual(model.search("   ").count, 2)
        XCTAssertEqual(model.search("éLO").map(\.id), [elodie.id])
        XCTAssertEqual(model.search("ÉQUIPE").map(\.id), [elodie.id])
        XCTAssertEqual(model.search("(1) 23-45").map(\.id), [elodie.id])
        XCTAssertEqual(model.search("+33 (1) 23-45").map(\.id), [elodie.id])
        XCTAssertEqual(model.search("example.org").count, 2)
        XCTAssertEqual(model.search("οδυσσευς").map(\.id), [greek.id])
        XCTAssertTrue(model.search("no-match").isEmpty)

        var updated = elodie
        updated.name = "Zara Updated"
        updated.address = "+44 (20) 7946-0958"
        updated.notes = "Updated notes"
        _ = try await model.save(updated, creating: false)
        XCTAssertTrue(model.search("éLO").isEmpty)
        XCTAssertEqual(model.search("zara").map(\.id), [elodie.id])
        XCTAssertEqual(model.search("+44 (20) 7946").map(\.id), [elodie.id])

        _ = try await model.importCSV("name,address,email,notes\r\nCharlie,+1 (800) 555-0199,charlie@corp.test,VIP\r\n")
        XCTAssertEqual(model.search("charlie").count, 1)
        XCTAssertEqual(model.search("(800) 555-0199").count, 1)
        XCTAssertEqual(model.search("vip").count, 1)

        try await model.delete(greek.id)
        XCTAssertTrue(model.search("odysseus").isEmpty)

        let reloaded = ContactsModel(repository: repo)
        try await reloaded.load()
        XCTAssertEqual(reloaded.search("zara").map(\.id), [elodie.id])
        XCTAssertEqual(reloaded.search("(800) 555-0199").count, 1)
    }
}
