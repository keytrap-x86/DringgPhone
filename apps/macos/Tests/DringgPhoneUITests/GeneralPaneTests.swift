@testable import DringgKit
import DringgAppCore
import XCTest
@testable import DringgPhoneUI

@MainActor
final class EngineSetupDatabaseTests: XCTestCase {
    func testGeneralPaneStatusText() {
        XCTAssertEqual(GeneralPane.databaseStatus(.enabled(path: "/p")), "On")
        XCTAssertEqual(GeneralPane.databaseStatus(.unavailable(path: "/p", reason: "x")), "Could not be opened")
        XCTAssertEqual(GeneralPane.databaseStatus(.disabled), "Off (not configured)")
    }
}
