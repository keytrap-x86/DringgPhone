@testable import DringgKit
import AppKit
import XCTest
@testable import DringgPhoneUI

final class MenuBarStateTests: XCTestCase {
    typealias H = MenuBarState.AccountHealth

    func testAggregateTable() {
        let rows: [(String, [H], Bool, Bool, MenuBarState)] = [
            ("no accounts", [], false, false, .noAccounts),
            ("all registered", [.registered, .registered], false, false, .allRegistered),
            ("one account registered", [.registered], false, false, .allRegistered),
            ("some pending", [.registered, .pending], false, false, .connecting),
            ("failed beats pending", [.pending, .failed], false, false, .someFailed),
            ("one failed", [.registered, .failed], false, false, .someFailed),
            ("in call", [.registered], false, true, .inCall),
            ("in call beats failed", [.failed], false, true, .inCall),
            ("in call with no accounts", [], false, true, .inCall),
            ("incoming", [.registered], true, true, .incoming),
            ("incoming beats everything", [.failed, .pending], true, true, .incoming),
        ]
        for (name, accounts, incoming, live, expected) in rows {
            XCTAssertEqual(MenuBarState.compute(accounts: accounts, hasIncomingCall: incoming, hasLiveCall: live), expected, name)
        }
    }

    func testEverySymbolExistsOnThisOS() {
        for s in MenuBarState.allCases {
            XCTAssertNotNil(NSImage(systemSymbolName: s.symbolName, accessibilityDescription: nil), "\(s) -> \(s.symbolName)")
            XCTAssertFalse(s.accessibilityDescription.isEmpty)
        }
        XCTAssertEqual(Set(MenuBarState.allCases.map(\.symbolName)).count, MenuBarState.allCases.count, "distinct icons")
    }

    // From AppState.
    let acc = AccountID(rawValue: 1)
    func stored(_ id: UUID = UUID(), enabled: Bool = true) -> StoredAccount {
        StoredAccount(id: id, username: "1003", domain: "pbx", enabled: enabled)
    }

    func testFromStateUsesProfilesAndIgnoresDisabled() {
        var s = AppState()
        s.profileUpserted(AccountProfile(settings: stored(), engineID: acc))
        s.profileUpserted(AccountProfile(settings: stored(enabled: false), engineID: nil))
        s = reduce(s, .registration(accountID: acc, state: .registered, sipStatus: 200, reason: ""), now: Date())
        XCTAssertEqual(MenuBarState.compute(s), .allRegistered)
        s.profileUpserted(AccountProfile(settings: stored(), passwordRequired: true))
        XCTAssertEqual(MenuBarState.compute(s), .someFailed, "password required counts as not registered")
    }

    func testFromStateWithoutProfilesUsesEngineAccounts() {
        var s = reduce(AppState(), .registration(accountID: acc, state: .failed, sipStatus: 403, reason: ""), now: Date())
        XCTAssertEqual(MenuBarState.compute(s), .someFailed)
        s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: acc, state: .incoming, direction: .incoming,
                                 remoteURI: "sip:a@b", sipStatus: 0, reason: ""), now: Date())
        XCTAssertEqual(MenuBarState.compute(s), .incoming)
        s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: acc, state: .ended, direction: .incoming,
                                 remoteURI: "sip:a@b", sipStatus: 0, reason: ""), now: Date())
        XCTAssertEqual(MenuBarState.compute(s), .someFailed, "ended calls do not count")
    }

    func testQuitPolicy() {
        var s = AppState()
        XCTAssertFalse(QuitPolicy.needsConfirmation(s))
        s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: acc, state: .active, direction: .outgoing,
                                 remoteURI: "sip:a@b", sipStatus: 200, reason: ""), now: Date())
        XCTAssertTrue(QuitPolicy.needsConfirmation(s)); XCTAssertEqual(QuitPolicy.liveCallCount(s), 1)
        s = reduce(s, .callState(callID: CallID(rawValue: 1), accountID: acc, state: .ended, direction: .outgoing,
                                 remoteURI: "sip:a@b", sipStatus: 0, reason: ""), now: Date())
        XCTAssertFalse(QuitPolicy.needsConfirmation(s))
    }

    func testMenuModelListsAccountsCallsAndFixedItems() {
        var s = AppState()
        XCTAssertEqual(MenuBarModel.items(for: s), [.header("Accounts"), .info("No accounts"), .separator, .showWindow, .settings, .quit])
        s.profileUpserted(AccountProfile(settings: stored(), engineID: acc))
        s = reduce(s, .registration(accountID: acc, state: .registered, sipStatus: 200, reason: ""), now: Date())
        s = reduce(s, .callState(callID: CallID(rawValue: 3), accountID: acc, state: .active, direction: .outgoing,
                                 remoteURI: "\"Bob\u{202E}\" <sip:bob@x>", sipStatus: 200, reason: ""), now: Date())
        s = reduce(s, .callState(callID: CallID(rawValue: 4), accountID: acc, state: .incoming, direction: .incoming,
                                 remoteURI: "sip:600@x", sipStatus: 0, reason: ""), now: Date())
        let items = MenuBarModel.items(for: s)
        XCTAssertTrue(items.contains(.account(title: "1003@pbx", status: "Registered")))
        XCTAssertTrue(items.contains(.call(id: CallID(rawValue: 3), title: "Bob", status: "Connected", actionTitle: "Hang Up")))
        XCTAssertTrue(items.contains(.call(id: CallID(rawValue: 4), title: "600@x", status: "Incoming call", actionTitle: "Decline")))
        XCTAssertEqual(items.suffix(4), [.separator, .showWindow, .settings, .quit][...])
    }

    func testDockBadgeLabel() {
        XCTAssertNil(DockBadge.label(missedCount: 0))
        XCTAssertEqual(DockBadge.label(missedCount: 3), "3")
    }
}

final class MissedCallReducerTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_000)
    let acc = AccountID(rawValue: 1)
    func cs(_ id: Int32, _ s: CallState, dir: CallDirection = .incoming) -> Event {
        .callState(callID: CallID(rawValue: id), accountID: acc, state: s, direction: dir, remoteURI: "sip:a\(id)@x", sipStatus: 0, reason: "")
    }
    func fold(_ events: [Event], from s: AppState = AppState()) -> AppState { events.reduce(s) { reduce($0, $1, now: t0) } }

    func testRingingThenEndedIsMissed() {
        let s = fold([cs(1, .incoming), cs(1, .ended)])
        XCTAssertEqual(s.missedCalls.map(\.id), [CallID(rawValue: 1)])
        XCTAssertEqual(s.missedCalls[0].remoteURI, "sip:a1@x")
        XCTAssertEqual(s.missedCalls[0].time, t0)
    }
    func testAnsweredIsNotMissed() {
        XCTAssertTrue(fold([cs(1, .incoming), cs(1, .connecting), cs(1, .active), cs(1, .ended)]).missedCalls.isEmpty)
        XCTAssertTrue(fold([cs(1, .incoming), cs(1, .connecting), cs(1, .ended)]).missedCalls.isEmpty, "failed after answering")
    }
    func testOutgoingNeverMissed() {
        XCTAssertTrue(fold([cs(1, .dialing, dir: .outgoing), cs(1, .ringing, dir: .outgoing), cs(1, .ended, dir: .outgoing)]).missedCalls.isEmpty)
    }
    func testDeclinedOrAnsweredByUserIsNotMissed() {
        var s = fold([cs(1, .incoming)])
        s.markUserHandled(CallID(rawValue: 1))
        XCTAssertTrue(fold([cs(1, .ended)], from: s).missedCalls.isEmpty)
    }
    func testDuplicateEndedEventsCountOnce() {
        XCTAssertEqual(fold([cs(1, .incoming), cs(1, .ended), cs(1, .ended)]).missedCalls.count, 1)
    }
    func testEndedWithoutPriorRingingIsNotMissed() {
        XCTAssertTrue(fold([cs(1, .ended)]).missedCalls.isEmpty)
    }
    func testClearAndCap() {
        var s = fold((1...150).flatMap { [cs(Int32($0), .incoming), cs(Int32($0), .ended)] })
        XCTAssertEqual(s.missedCalls.count, AppState.missedCallLimit)
        XCTAssertEqual(s.missedCalls.last?.id, CallID(rawValue: 150), "newest kept")
        s.clearMissedCalls()
        XCTAssertTrue(s.missedCalls.isEmpty)
    }

    @MainActor func testStoreIntentsMarkHandledAndClear() async {
        let fake = FakeEngine(); let store = AppStore(factory: { fake })
        await store.start()
        fake.send(cs(1, .incoming)); fake.send(cs(2, .incoming))
        let end = Date().addingTimeInterval(5)
        while store.state.calls.count < 2, Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        await store.hangUp(CallID(rawValue: 1))
        fake.send(cs(1, .ended)); fake.send(cs(2, .ended))
        while store.state.calls.values.contains(where: { !$0.isEnded }), Date() < end { try? await Task.sleep(nanoseconds: 10_000_000) }
        XCTAssertEqual(store.state.missedCalls.map(\.id), [CallID(rawValue: 2)])
        var changes = 0
        store.onStateChange = { _, _ in changes += 1 }
        store.clearMissedCalls()
        XCTAssertTrue(store.state.missedCalls.isEmpty)
        XCTAssertEqual(changes, 1)
        store.clearMissedCalls()
        XCTAssertEqual(changes, 1, "no change, no callback")
        await store.shutdown()
    }
}

@MainActor
final class PreferencesAndIdentityTests: XCTestCase {
    func suite() -> (UserDefaults, String) {
        let name = "org.dringg.phone.tests.MenuBarTests-160"
        UserDefaults.standard.removePersistentDomain(forName: name)   // fixed name: no new plist per run
        return (UserDefaults(suiteName: name)!, name)
    }

    func testDefaultsAreOnAndPersistUnderBundleDerivedKeys() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        let p = AppPreferences(defaults: d, identity: id)
        XCTAssertTrue(p.showMenuBarItem); XCTAssertTrue(p.keepRunningInMenuBar)
        p.showMenuBarItem = false
        XCTAssertEqual(d.object(forKey: "org.dringg.phone.dev.pref.showMenuBarItem") as? Bool, false)
        XCTAssertNil(d.object(forKey: "org.dringg.phone.dev.pref.keepRunningInMenuBar"), "untouched stays unset")
        let again = AppPreferences(defaults: d, identity: id)
        XCTAssertFalse(again.showMenuBarItem); XCTAssertTrue(again.keepRunningInMenuBar)
        again.keepRunningInMenuBar = false
        XCTAssertFalse(AppPreferences(defaults: d, identity: id).keepRunningInMenuBar)
    }

    func testDifferentBundleIdentifiersDoNotShareValues() {
        let (d, name) = suite(); defer { d.removePersistentDomain(forName: name) }
        AppPreferences(defaults: d, identity: AppIdentity(bundleIdentifier: "org.dringg.phone")).showMenuBarItem = false
        XCTAssertTrue(AppPreferences(defaults: d, identity: AppIdentity(bundleIdentifier: "org.dringg.phone.dev")).showMenuBarItem)
    }

    func testProductionIdentityKeepsExistingLocations() {
        let id = AppIdentity(bundleIdentifier: "org.dringg.phone")
        XCTAssertTrue(id.isProduction)
        XCTAssertEqual(id.keychainService, "org.dringg.phone.sip", "the owner's existing Keychain items")
        XCTAssertEqual(id.applicationSupportFolderName, "DringgPhone", "the owner's existing accounts.json folder")
        XCTAssertEqual(id.logSubsystem, "org.dringg.phone")
        let base = URL(fileURLWithPath: "/tmp/base")
        XCTAssertEqual(id.applicationSupportDirectory(base: base).path, "/tmp/base/DringgPhone")
    }

    func testDevIdentityIsDisjointFromProduction() {
        let prod = AppIdentity(bundleIdentifier: "org.dringg.phone"), dev = AppIdentity(bundleIdentifier: "org.dringg.phone.dev")
        XCTAssertEqual(dev.applicationSupportFolderName, "DringgPhone.dev")
        XCTAssertEqual(dev.keychainService, "org.dringg.phone.dev.sip")
        XCTAssertEqual(dev.logSubsystem, "org.dringg.phone.dev")
        XCTAssertNotEqual(dev.keychainService, prod.keychainService)
        XCTAssertNotEqual(dev.applicationSupportFolderName, prod.applicationSupportFolderName)
        XCTAssertNotEqual(dev.defaultsKey("x"), prod.defaultsKey("x"))
        let base = URL(fileURLWithPath: "/tmp/base")
        XCTAssertFalse(dev.applicationSupportDirectory(base: base).path.hasPrefix(prod.applicationSupportDirectory(base: base).path + "/"))
        XCTAssertNotEqual(LegacyAccountsFile(directory: dev.applicationSupportDirectory(base: base)).fileURL,
                          LegacyAccountsFile(directory: prod.applicationSupportDirectory(base: base)).fileURL)
        // The core database sits in the same bundle-derived folder, so the dev copy never opens the production file.
        XCTAssertEqual(EngineSetup.databasePath(identity: prod, base: base), "/tmp/base/DringgPhone/dringg.sqlite")
        XCTAssertEqual(EngineSetup.databasePath(identity: dev, base: base), "/tmp/base/DringgPhone.dev/dringg.sqlite")
    }

    func testMissingOrHostileIdentifiersNeverFallBackToProduction() {
        XCTAssertEqual(AppIdentity(bundleIdentifier: nil).bundleIdentifier, AppIdentity.unbundled)
        XCTAssertEqual(AppIdentity(bundleIdentifier: "  ").bundleIdentifier, AppIdentity.unbundled)
        XCTAssertFalse(AppIdentity(bundleIdentifier: nil).isProduction)
        let evil = AppIdentity(bundleIdentifier: "../../x/y z")
        XCTAssertFalse(evil.applicationSupportFolderName.contains("/"))
        XCTAssertFalse(evil.isProduction)
        XCTAssertEqual(AppIdentity(bundleIdentifier: "org.dringg.phone/../x").applicationSupportFolderName.contains("/"), false)
    }

    func testTestProcessIsUnbundledAndUsesIsolatedLocations() {
        XCTAssertFalse(AppIdentity.isRunningAsBundledApp)
        XCTAssertEqual(AppIdentity.current.bundleIdentifier, AppIdentity.unbundled)
        XCTAssertNotEqual(KeychainSecretStore.defaultService, "org.dringg.phone.sip")
        XCTAssertFalse(AppIdentity.current.applicationSupportDirectory().lastPathComponent == "DringgPhone")
        XCTAssertFalse(EngineSetup.databasePath().contains("/DringgPhone/dringg.sqlite"), "tests never open the production database")
    }

    func testNoOpCenterWhenNotBundled() async {
        let c = makeDefaultNotificationCenter()
        XCTAssertTrue(c is NoOpNotificationCenter)
        let status = await c.authorizationStatus()
        XCTAssertEqual(status, .unavailable)
        await c.post(NotificationContent(identifier: "x", title: "t", body: "b", categoryID: "c", callID: 1, level: .active, playsDefaultSound: true))
        c.remove(identifiers: ["x"])
    }
}
