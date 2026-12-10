import DringgAppCore
import UIKit
import XCTest
@testable import DringgPhoneIOSKit

@MainActor
final class FormFieldTests: XCTestCase {
    func testSetErrorUpdatesAccessibilityHintAndRestoresBaseHint() {
        let textField = FormTextField(placeholder: "1003")
        textField.accessibilityHint = "Enter your SIP username"
        let field = FormField(title: "User name", control: textField)

        XCTAssertEqual(textField.accessibilityLabel, "User name")
        XCTAssertEqual(textField.accessibilityHint, "Enter your SIP username")

        field.setError("User name is required.")
        XCTAssertEqual(textField.accessibilityLabel, "User name")
        XCTAssertEqual(textField.accessibilityHint, "User name is required. Enter your SIP username")

        field.setError(nil)
        XCTAssertEqual(textField.accessibilityLabel, "User name")
        XCTAssertEqual(textField.accessibilityHint, "Enter your SIP username")
    }

    func testSetErrorWithoutBaseHintSetsAndClearsAccessibilityHint() {
        let textField = FormTextField(placeholder: "Number or SIP address")
        let field = FormField(title: "Transfer to", control: textField)

        XCTAssertEqual(textField.accessibilityLabel, "Transfer to")
        XCTAssertNil(textField.accessibilityHint)

        field.setError("Enter a valid destination.")
        XCTAssertEqual(textField.accessibilityLabel, "Transfer to")
        XCTAssertEqual(textField.accessibilityHint, "Enter a valid destination.")

        field.setError(nil)
        XCTAssertEqual(textField.accessibilityLabel, "Transfer to")
        XCTAssertNil(textField.accessibilityHint)
    }
}
