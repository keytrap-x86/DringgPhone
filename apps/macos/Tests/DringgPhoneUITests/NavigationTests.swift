import DringgAppCore
import XCTest
@testable import DringgPhoneUI

@MainActor
final class NavigationTests: XCTestCase {
    func testMainWindowHasDialCallsHistoryAndContacts() {
        XCTAssertEqual(AppTab.allCases, [.dial, .calls, .history, .contacts])
        XCTAssertEqual(AppTab.allCases.map(\.title), ["Dial", "Calls", "History", "Contacts"])
        XCTAssertEqual(AppTab.allCases.map(\.shortcut), ["1", "2", "3", "4"], "Cmd+1 Dial, Cmd+2 Calls, Cmd+3 History, Cmd+4 Contacts")
        XCTAssertEqual(AppTab.history.shortcut, "3")
        XCTAssertEqual(AppTab.contacts.shortcut, "4")
        XCTAssertEqual(Set(AppTab.allCases.map(\.symbol)).count, 4)
    }

    func testContactsCanOpenSettingsWithoutChangingItsTabAndCmdLReturnsToDial() {
        var requested: SettingsPane?
        let nav = AppNavigation(settingsOpener: { requested = $0 })
        nav.tab = .contacts
        nav.requestAddAccount()
        XCTAssertEqual(requested, .accounts)
        XCTAssertEqual(nav.tab, .contacts)
        nav.focusDialField()
        XCTAssertEqual(nav.tab, .dial)
        XCTAssertEqual(nav.dialFocusRequest, 1)
    }

    func testAddAccountOpensSettingsOnAccounts() {
        var requested: [SettingsPane?] = []
        let nav = AppNavigation(settingsOpener: { requested.append($0) })
        nav.requestAddAccount()
        nav.showSettings()
        nav.showSettings(.audio)
        XCTAssertEqual(requested, [.accounts, nil, .audio])
        XCTAssertEqual(nav.tab, .dial, "the main window's tab is untouched")
    }
}
