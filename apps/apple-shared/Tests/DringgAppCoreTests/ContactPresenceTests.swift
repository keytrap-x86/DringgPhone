import DringgKit
import XCTest
@testable import DringgAppCore

@MainActor
private final class PresenceClientFake: ContactPresenceClient {
    struct Request: Equatable { let account: AccountID; let destination: String; let id: PresenceID }
    var requests: [Request] = []
    var removed: [PresenceID] = []
    var fail = false
    var delayed = false
    var pending: CheckedContinuation<PresenceID?, Never>?
    var beforeReturn: ((PresenceID, AccountID) -> Void)?

    func subscribePresence(account: AccountID, to destination: String) async -> PresenceID? {
        let id = PresenceID(rawValue: Int32(requests.count + 1))
        requests.append(Request(account: account, destination: destination, id: id))
        beforeReturn?(id, account)
        if delayed { return await withCheckedContinuation { pending = $0 } }
        return fail ? nil : id
    }
    func unsubscribePresence(_ id: PresenceID) async { removed.append(id) }
    func release() { let p = pending; pending = nil; p?.resume(returning: requests.last?.id) }
}

@MainActor
final class ContactPresenceTests: XCTestCase {
    private func state(accounts count: Int = 1) -> AppState {
        var state = AppState(); state.engine = .running
        for n in 1...count {
            let id = AccountID(rawValue: Int32(n))
            var account = AccountState(id: id); account.registration = .registered
            state.accounts[id] = account
            state.profiles.append(AccountProfile(settings: StoredAccount(username: "user\(n)", domain: "example.org"), engineID: id))
        }
        return state
    }
    private func wait(_ condition: @escaping @MainActor () -> Bool, file: StaticString = #filePath, line: UInt = #line) async {
        let deadline = Date().addingTimeInterval(2)
        while !condition() && Date() < deadline { try? await Task.sleep(nanoseconds: 1_000_000) }
        XCTAssertTrue(condition(), file: file, line: line)
    }
    private func update(_ id: Int32, _ state: PresenceState, account: Int32 = 1) -> PresenceUpdate {
        PresenceUpdate(id: PresenceID(rawValue: id), accountID: AccountID(rawValue: account), remoteURI: "sip:600@example.org", state: state)
    }

    func testRegistrationNeverInventsAvailabilityAndOnlyTrackedEventsApply() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        let model = ContactPresenceModel(client: fake)
        model.updateContext(state(), selectedProfile: nil); model.show([contact])
        await wait { model.states.count == 1 }
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        model.receive(update(99, .available)); model.receive(update(1, .available, account: 2))
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        let statuses: [PresenceState] = [.available, .busy, .away, .offline, .unknown]
        for status in statuses {
            model.receive(update(1, status))
            XCTAssertEqual(model.state(for: contact.id), status)
        }
        model.receive(update(1, .unrecognized(88)))
        XCTAssertEqual(model.state(for: contact.id), .unknown)
    }

    func testNoRegisteredAccountLeavesContactsUnknownWithoutSubscribing() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        let model = ContactPresenceModel(client: fake)
        var context = state()
        context.accounts[AccountID(rawValue: 1)]?.registration = .inProgress
        model.updateContext(context, selectedProfile: nil); model.show([contact])
        await Task.yield()
        XCTAssertTrue(fake.requests.isEmpty)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        context.accounts[AccountID(rawValue: 1)]?.registration = .registered
        model.updateContext(context, selectedProfile: nil)
        await wait { model.states.count == 1 }
        context.profiles = []
        model.updateContext(context, selectedProfile: nil)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        await wait { fake.removed.count == 1 }
    }

    func testStoreRoutesPresenceWithoutChangingCallState() {
        let store = AppStore(factory: { FakeEngine() })
        var received: PresenceUpdate?
        store.onPresence = { received = $0 }
        let before = store.state, event = update(12, .away)
        store.apply(.presence(event))
        XCTAssertEqual(received, event)
        XCTAssertEqual(store.state, before)
    }

    func testSelectedAccountFallbackAndNetworkClearQueuedEvents() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        let model = ContactPresenceModel(client: fake)
        var context = state(accounts: 2)
        model.updateContext(context, selectedProfile: context.profiles[1].id); model.show([contact])
        await wait { model.states.count == 1 }
        XCTAssertEqual(fake.requests[0].account.rawValue, 2)
        model.receive(update(1, .available, account: 2))
        context.accounts[AccountID(rawValue: 2)]?.registration = .failed
        model.updateContext(context, selectedProfile: context.profiles[1].id)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        model.receive(update(1, .available, account: 2))
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        await wait { fake.requests.count == 2 && model.states.count == 1 }
        XCTAssertEqual(fake.removed, [PresenceID(rawValue: 1)])
        XCTAssertEqual(fake.requests[1].account.rawValue, 1)
        model.receive(update(2, .busy))
        context.network = .offline
        model.updateContext(context, selectedProfile: nil)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        await wait { fake.removed.count == 2 }
        model.receive(update(2, .available))
        XCTAssertTrue(model.states.isEmpty)
    }

    func testFilteredLimitAndContactEditsRemoveObsoleteSubscriptions() async {
        let fake = PresenceClientFake()
        let model = ContactPresenceModel(client: fake)
        var contacts = (0..<65).map { Contact(name: "Person \($0)", address: "\(600 + $0)") }
        model.updateContext(state(), selectedProfile: nil); model.show(contacts)
        await wait { model.states.count == 64 }
        XCTAssertEqual(fake.requests.count, 64)
        XCTAssertTrue(model.limitReached)
        XCTAssertEqual(model.state(for: contacts[64].id), .unknown)
        model.show([contacts[64]])
        await wait { fake.requests.count == 65 && fake.removed.count == 64 }
        XCTAssertFalse(model.limitReached)
        model.receive(update(65, .available))
        contacts[64].address = "new@example.org"
        model.show([contacts[64]])
        XCTAssertEqual(model.state(for: contacts[64].id), .unknown)
        await wait { fake.requests.count == 66 }
        XCTAssertEqual(fake.requests.last?.destination, "new@example.org")
        model.show([])
        XCTAssertTrue(model.states.isEmpty)
        await wait { fake.removed.count == 66 }
    }

    func testBackgroundAndShutdownClearImmediatelyAndResubscribeOnForeground() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        let model = ContactPresenceModel(client: fake)
        var context = state()
        model.updateContext(context, selectedProfile: nil); model.show([contact])
        await wait { model.states.count == 1 }
        model.receive(update(1, .available)); model.setSuspended(true)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        model.receive(update(1, .available)); XCTAssertTrue(model.states.isEmpty)
        await wait { fake.removed.count == 1 }
        model.setSuspended(false)
        await wait { fake.requests.count == 2 && model.states.count == 1 }
        context.engine = .stopped; model.updateContext(context, selectedProfile: nil)
        XCTAssertTrue(model.states.isEmpty)
        await wait { fake.removed.count == 2 }
    }

    func testUnsupportedSubscriptionDoesNotRetryOnUnrelatedEvents() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        fake.fail = true
        let model = ContactPresenceModel(client: fake), context = state()
        model.updateContext(context, selectedProfile: nil); model.show([contact])
        await wait { fake.requests.count == 1 }
        for _ in 0..<10 {
            model.updateContext(context, selectedProfile: nil); model.show([contact]); model.receive(update(1, .unknown))
            await Task.yield()
        }
        XCTAssertEqual(fake.requests.count, 1)
        XCTAssertEqual(model.state(for: contact.id), .unknown)
        model.show([]); model.show([contact])
        await wait { fake.requests.count == 2 }
    }

    func testEarlyCallbackAppliesOnlyToReturnedSubscriptionID() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        let model = ContactPresenceModel(client: fake)
        fake.beforeReturn = { [weak model] id, account in
            model?.receive(PresenceUpdate(id: PresenceID(rawValue: 99), accountID: account, remoteURI: "", state: .busy))
            model?.receive(PresenceUpdate(id: id, accountID: account, remoteURI: "", state: .away))
        }
        model.updateContext(state(), selectedProfile: nil); model.show([contact])
        await wait { model.state(for: contact.id) == .away }
        XCTAssertEqual(model.states.count, 1)
    }

    func testInFlightSubscriptionIsCleanedAfterItsContactDisappears() async {
        let fake = PresenceClientFake(), contact = Contact(name: "Alice", address: "600")
        fake.delayed = true
        let model = ContactPresenceModel(client: fake)
        model.updateContext(state(), selectedProfile: nil); model.show([contact])
        await wait { fake.pending != nil }
        model.show([]); model.receive(update(1, .available)); fake.release()
        await wait { fake.removed.count == 1 }
        XCTAssertTrue(model.states.isEmpty)
        model.receive(update(1, .available)); XCTAssertTrue(model.states.isEmpty)
    }

    func testEveryStatusHasDistinctTextAndPresentation() {
        let states: [PresenceState] = [.unknown, .available, .busy, .away, .offline, .ringing, .inCall]
        XCTAssertEqual(Set(states.map { ContactPresencePresentation.make($0).text }).count, 7)
        XCTAssertEqual(ContactPresencePresentation.make(.ringing).text, "Ringing")
        XCTAssertEqual(ContactPresencePresentation.make(.inCall).text, "On a call")
        XCTAssertEqual(ContactPresencePresentation.make(.ringing).color, DGColor.stateError)
        XCTAssertEqual(ContactPresencePresentation.make(.inCall).color, DGColor.stateError)
        XCTAssertNotEqual(ContactPresencePresentation.make(.ringing).icon, ContactPresencePresentation.make(.inCall).icon)
        for state in states { XCTAssertFalse(ContactPresencePresentation.make(state).text.isEmpty) }
        XCTAssertEqual(ContactPresencePresentation.make(.available).color, DGColor.stateOk)
        XCTAssertEqual(ContactPresencePresentation.make(.unrecognized(99)), ContactPresencePresentation.make(.unknown))
    }
}
