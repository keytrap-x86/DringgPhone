import DringgKit
import XCTest
@testable import DringgAppCore

/// The transfer sheet's contact picker: search, people with several numbers, number choice, and both transfer modes
/// for a picked contact and for a typed number.
@MainActor
final class TransferContactTests: XCTestCase {
    let account = AccountID(rawValue: 1)
    let source = CallID(rawValue: 10)
    let consultation = CallID(rawValue: 11)

    static let book = [
        Contact(name: "Alice Martin", address: "602", notes: "Desk\nsecond line"),
        Contact(name: "alice martin ", address: "sip:alice@example.invalid", notes: "Mobile"),
        Contact(name: "Bob", address: "sip:Bob@example.invalid"),
        Contact(name: "Carol", address: "+33123456789", email: "carol@example.invalid"),
    ]

    func setup(book: [Contact] = TransferContactTests.book, load: Bool = true) async throws
        -> (TransferSheetModel, AppStore, FakeEngine, ContactsModel) {
        let engine = FakeEngine()
        engine.nextCall = consultation
        let store = AppStore(factory: { engine })
        await store.start()
        store.apply(.callState(callID: source, accountID: account, state: .active, direction: .outgoing,
                               remoteURI: "sip:600@example.invalid", sipStatus: 200, reason: ""))
        store.apply(.callMedia(callID: source, state: .active, srtpActive: true, codec: "opus"))
        // Saved through the model so the entries are validated exactly like the app's own.
        let seed = ContactsModel(repository: InMemoryContactsRepository())
        try await seed.load()
        var saved: [Contact] = []
        for contact in book { saved.append(try await seed.save(contact, creating: true)) }
        let contacts = ContactsModel(repository: InMemoryContactsRepository(contacts: saved))
        if load { try await contacts.load() }
        return (TransferSheetModel(store: store, callID: source, remoteName: "600", contacts: contacts), store, engine, contacts)
    }

    func person(_ model: TransferSheetModel, _ name: String) throws -> TransferContact {
        try XCTUnwrap(model.contactChoices.first { $0.name.lowercased().hasPrefix(name.lowercased()) })
    }

    func testEntriesSharingANameAreOnePersonWithSeveralNumbers() async throws {
        let (model, store, _, _) = try await setup()
        XCTAssertTrue(model.hasContacts)
        XCTAssertEqual(model.contactChoices.map(\.name), ["Alice Martin", "Bob", "Carol"])
        let alice = try person(model, "alice")
        XCTAssertTrue(alice.needsNumberChoice)
        XCTAssertEqual(alice.numbers.map(\.address), ["602", "sip:alice@example.invalid"])
        XCTAssertEqual(alice.numbers.map(TransferContact.numberLabel), ["602 \u{00B7} Desk", "sip:alice@example.invalid \u{00B7} Mobile"])
        XCTAssertFalse(try person(model, "bob").needsNumberChoice)
        XCTAssertEqual(TransferContact.numberLabel(try person(model, "bob").numbers[0]), "sip:Bob@example.invalid")
        await store.shutdown()
    }

    func testSearchMatchesAnyFieldAndKeepsEveryNumberOfAMatchedPerson() async throws {
        let (model, store, _, _) = try await setup()
        model.contactQuery = "  CAROL@example "
        XCTAssertEqual(model.contactChoices.map(\.name), ["Carol"], "email matches, case-insensitively")
        model.contactQuery = "(33) 123"
        XCTAssertEqual(model.contactChoices.map(\.name), ["Carol"], "telephone formatting is ignored")
        model.contactQuery = "mobile"
        let alice = try XCTUnwrap(model.contactChoices.first)
        XCTAssertEqual(model.contactChoices.count, 1)
        XCTAssertEqual(alice.numbers.count, 2, "one matching entry lists the person with all their numbers")
        model.contactQuery = "nobody"
        XCTAssertTrue(model.contactChoices.isEmpty)
        XCTAssertFalse(model.contactChoicesTruncated)
        await store.shutdown()
    }

    func testLongBookIsCappedAndReportsTruncation() async throws {
        let many = (0..<70).map { Contact(name: String(format: "Person %02d", $0), address: "7\(100 + $0)") }
        let (model, store, _, _) = try await setup(book: many)
        XCTAssertEqual(model.contactChoices.count, TransferSheetModel.contactLimit)
        XCTAssertTrue(model.contactChoicesTruncated)
        model.contactQuery = "Person 6"
        XCTAssertEqual(model.contactChoices.count, 10)
        XCTAssertFalse(model.contactChoicesTruncated)
        await store.shutdown()
    }

    func testSingleNumberContactFillsDestinationAndBlindTransfersItUnchanged() async throws {
        let (model, store, engine, _) = try await setup()
        XCTAssertEqual(model.disabledReason, "Enter a number or address.")
        let bob = try person(model, "bob")
        model.selectContact(bob.id)
        // The view's field reports the programmatic change: the saved address must not be treated as a paste.
        model.destinationChanged(old: "", new: model.destination)
        XCTAssertEqual(model.selectedContact, bob)
        XCTAssertEqual(model.selectedNumberID, bob.numbers[0].id)
        XCTAssertEqual(model.destination, "sip:Bob@example.invalid")
        XCTAssertNil(model.disabledReason)
        XCTAssertEqual(model.mode, .blind, "blind stays the default")
        let accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(engine.calls.last, "transfer:10:sip:Bob@example.invalid")
        await store.shutdown()
    }

    func testSeveralNumbersRequireAChoiceBeforeEitherMode() async throws {
        for mode in TransferMode.allCases {
            let (model, store, engine, _) = try await setup()
            model.mode = mode
            let alice = try person(model, "alice")
            model.selectContact(alice.id)
            XCTAssertEqual(model.destination, "")
            XCTAssertNil(model.selectedNumberID)
            XCTAssertEqual(model.disabledReason, "Choose which number to use.")
            let refused = await model.submit()
            XCTAssertFalse(refused)
            XCTAssertTrue(engine.calls.isEmpty, "nothing reaches the core without a chosen number")
            model.selectNumber(UUID())
            XCTAssertNil(model.selectedNumberID, "an entry of another person is ignored")
            model.selectNumber(alice.numbers[1].id)
            model.destinationChanged(old: "", new: model.destination)
            XCTAssertEqual(model.destination, "sip:alice@example.invalid")
            XCTAssertEqual(model.selectedContact, alice)
            XCTAssertNil(model.disabledReason)
            model.selectNumber(alice.numbers[0].id)
            XCTAssertEqual(model.destination, "602", "the choice can be changed")
            let accepted = await model.submit()
            XCTAssertTrue(accepted)
            switch mode {
            case .blind:
                XCTAssertEqual(engine.calls, ["transfer:10:602"])
            case .supervised:
                XCTAssertEqual(engine.calls, ["hold:10:true", "makeCall:1:602"])
                XCTAssertEqual(store.supervisedTransfer?.destination, "602")
                XCTAssertEqual(store.supervisedTransfer?.phase, .dialing)
            }
            await store.shutdown()
        }
    }

    func testModeCanBeSwitchedForTypedNumberAndPickedContactWithoutLosingTheTarget() async throws {
        let (model, store, engine, _) = try await setup()
        model.destination = "603"
        model.mode = .supervised
        XCTAssertEqual(model.destination, "603")
        model.mode = .blind
        var accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(engine.calls, ["transfer:10:603"])
        store.apply(.callTransfer(accountID: account, callID: source, state: .failed, sipStatus: 486, reason: "Busy"))

        model.selectContact(try person(model, "carol").id)
        model.mode = .supervised
        XCTAssertEqual(model.destination, "+33123456789")
        XCTAssertNotNil(model.selectedContact)
        accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(Array(engine.calls.suffix(2)), ["hold:10:true", "makeCall:1:+33123456789"])
        XCTAssertFalse(engine.calls.dropFirst().contains { $0.hasPrefix("transfer:") }, "supervised never falls back to blind")
        await store.shutdown()
    }

    func testSupervisedFlowFromAPickedContactCanBeCompletedOrCancelled() async throws {
        let (model, store, engine, _) = try await setup()
        model.mode = .supervised
        model.selectContact(try person(model, "bob").id)
        var accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(store.supervisedTransfer?.phase, .dialing)
        XCTAssertEqual(store.supervisedTransfer?.canComplete, false)
        XCTAssertEqual(model.disabledReason, "Finish or cancel the supervised transfer first.")
        // Cancel while it rings: the consultation is hung up and the caller resumed.
        guard case .success = await store.cancelSupervisedTransfer(source) else { return XCTFail("cancel refused") }
        XCTAssertEqual(Array(engine.calls.suffix(2)), ["hangUp:11", "hold:10:false"])
        XCTAssertNil(store.supervisedTransfer)
        XCTAssertNil(model.disabledReason, "the same sheet state can start again")

        engine.nextCall = CallID(rawValue: 12)
        accepted = await model.submit()
        XCTAssertTrue(accepted)
        store.apply(.callState(callID: CallID(rawValue: 12), accountID: account, state: .active, direction: .outgoing,
                               remoteURI: "sip:Bob@example.invalid", sipStatus: 200, reason: ""))
        store.apply(.callMedia(callID: CallID(rawValue: 12), state: .active, srtpActive: true, codec: "opus"))
        XCTAssertEqual(store.supervisedTransfer?.phase, .ready)
        XCTAssertEqual(store.supervisedTransfer?.canComplete, true)
        guard case .success = await store.completeSupervisedTransfer(source) else { return XCTFail("complete refused") }
        XCTAssertEqual(engine.calls.last, "attended:10:12")
        XCTAssertEqual(store.supervisedTransfer?.phase, .transferring)
        XCTAssertEqual(store.supervisedTransfer?.canCancel, false)
        await store.shutdown()
    }

    func testTypingAfterAPickEndsTheSelectionAndTypeANumberClearsIt() async throws {
        let (model, store, engine, _) = try await setup()
        model.selectContact(try person(model, "bob").id)
        let picked = model.destination
        model.destination = picked + "x"
        model.destinationChanged(old: picked, new: model.destination)
        XCTAssertNil(model.selectedContact)
        XCTAssertNil(model.selectedNumberID)
        XCTAssertEqual(model.destination, picked + "x", "the edited text is kept")

        model.selectContact(try person(model, "alice").id)
        XCTAssertEqual(model.destination, "", "switching to a person with several numbers clears the old number")
        model.selectContact(nil)
        XCTAssertNil(model.selectedContact)
        XCTAssertEqual(model.disabledReason, "Enter a number or address.")
        model.destination = "(555) 123-4567"
        model.destinationChanged(old: "", new: model.destination)
        XCTAssertEqual(model.destination, "5551234567", "a typed or pasted number keeps the dial field's rules")
        let accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(engine.calls, ["transfer:10:5551234567"])
        await store.shutdown()
    }

    func testPickedPersonStaysListedWhenTheSearchNoLongerMatches() async throws {
        let (model, store, _, _) = try await setup()
        let bob = try person(model, "bob")
        model.selectContact(bob.id)
        model.contactQuery = "carol"
        XCTAssertEqual(model.contactChoices.map(\.name), ["Bob", "Carol"])
        model.selectContact(UUID())
        XCTAssertEqual(model.selectedContact, bob, "an unknown id changes nothing")
        await store.shutdown()
    }

    func testAddressBookIsLoadedOnDemandAndWithoutOneOnlyTypingIsOffered() async throws {
        let (model, store, _, contacts) = try await setup(load: false)
        XCTAssertFalse(model.hasContacts)
        await model.loadContactsIfNeeded()
        XCTAssertTrue(contacts.loaded)
        XCTAssertNil(model.contactsError)
        XCTAssertEqual(model.contactChoices.count, 3)

        let plain = TransferSheetModel(store: store, callID: source, remoteName: "600")
        await plain.loadContactsIfNeeded()
        XCTAssertFalse(plain.hasContacts)
        XCTAssertTrue(plain.contactChoices.isEmpty)
        plain.selectContact(UUID())
        XCTAssertNil(plain.selectedContact)
        await store.shutdown()
    }

    func testUnreadableAddressBookIsReportedAndTypingStillWorks() async throws {
        let (_, store, engine, _) = try await setup()
        let duplicate = Contact(name: "Dup", address: "600")
        let broken = ContactsModel(repository: InMemoryContactsRepository(contacts: [duplicate, duplicate]))
        let model = TransferSheetModel(store: store, callID: source, remoteName: "600", contacts: broken)
        await model.loadContactsIfNeeded()
        XCTAssertEqual(model.contactsError?.title, "Contacts could not be loaded")
        XCTAssertFalse(model.hasContacts)
        model.destination = "602"
        let accepted = await model.submit()
        XCTAssertTrue(accepted)
        XCTAssertEqual(engine.calls, ["transfer:10:602"])
        await store.shutdown()
    }
}
