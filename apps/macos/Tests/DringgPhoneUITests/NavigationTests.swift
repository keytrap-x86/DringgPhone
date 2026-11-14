import DringgAppCore
import XCTest
@testable import DringgPhoneUI

@MainActor
final class NavigationTests: XCTestCase {
    func testMainWindowHasDialCallsAndHistory() {
        XCTAssertEqual(AppTab.allCases, [.dial, .calls, .history])
        XCTAssertEqual(AppTab.allCases.map(\.title), ["Dial", "Calls", "History"])
        XCTAssertEqual(AppTab.allCases.map(\.shortcut), ["1", "2", "3"], "Cmd+1 Dial, Cmd+2 Calls, Cmd+3 History")
        XCTAssertEqual(AppTab.history.shortcut, "3")
        XCTAssertEqual(Set(AppTab.allCases.map(\.symbol)).count, 3)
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
