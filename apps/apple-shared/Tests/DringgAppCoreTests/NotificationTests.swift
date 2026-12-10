import XCTest
@testable import DringgAppCore

final class NotificationTextTests: XCTestCase {
    func testSanitisationTable() {
        let long = String(repeating: "a", count: 5_000)
        let rows: [(String, String, String)] = [
            ("plain", "Alice", "Alice"),
            ("control characters dropped", "Al\u{0000}i\u{0007}ce\u{001B}[31m", "Alice[31m"),
            ("newline and tab become one space", "Alice\r\n\tSmith", "Alice Smith"),
            ("RTL override", "\u{202E}gpj.exe", "gpj.exe"),
            ("bidi isolates and marks", "A\u{2066}B\u{2069}\u{200F}C\u{200E}", "ABC"),
            ("zero width", "A\u{200B}\u{200D}\u{FEFF}B", "AB"),
            ("line and paragraph separators", "A\u{2028}B\u{2029}C", "ABC"),
            ("surrogate-free private use", "A\u{E000}B", "AB"),
            ("whitespace collapsed", "   A     B   ", "A B"),
            ("markup stays literal text", "<b>bold</b> **x** [l](http://e)", "<b>bold</b> **x** [l](http://e)"),
            ("only invisible characters", "\u{202E}\u{200B}\u{0007}", ""),
            ("empty", "", ""),
        ]
        for (name, input, expected) in rows { XCTAssertEqual(NotificationText.sanitize(input), expected, name) }
        let capped = NotificationText.sanitize(long)
        XCTAssertEqual(capped.count, NotificationText.maxCharacters + 1, "64 characters and an ellipsis")
        XCTAssertTrue(capped.hasSuffix("\u{2026}"))
    }

    func testCombiningMarkFloodIsLimited() {
        let zalgo = "a" + String(repeating: "\u{0301}", count: 100) + "b"
        let out = NotificationText.sanitize(zalgo)
        XCTAssertLessThanOrEqual(out.unicodeScalars.count, 2 + 1 + 1)
        XCTAssertTrue(out.hasSuffix("b"))
    }

    func testPathologicallyLongInputIsBounded() {
        let huge = String(repeating: "x", count: 5_000_000)
        XCTAssertLessThanOrEqual(NotificationText.sanitize(huge).count, NotificationText.maxCharacters + 1)
        XCTAssertLessThanOrEqual(NotificationText.callerName(fromRemoteURI: huge).count, NotificationText.maxCharacters + 1)
    }

    func testCallerNameFromURIs() {
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "\"Alice\" <sip:alice@example.com>"), "Alice")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "sip:600@pbx;tag=1"), "600@pbx")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: ""), NotificationText.unknownCaller)
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "\u{202E}\u{200B}"), NotificationText.unknownCaller)
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: "<sip:\u{202E}12345@evil>"), "12345@evil")
    }

    /// I18N-001: accented names (the core delivers UTF-8) pass through presentation intact.
    func testAccentedNamesAreIntact() {
        let uri = "\"BALL Eug\u{E8}ne\" <sip:612@pbx>;tag=1"
        XCTAssertEqual(RemoteParty.name(from: uri), "BALL Eug\u{E8}ne")
        XCTAssertEqual(NotificationText.callerName(fromRemoteURI: uri), "BALL Eug\u{E8}ne")
        XCTAssertEqual(NotificationText.sanitize("Zo\u{EB} Fran\u{E7}ois \u{1F4DE}"), "Zo\u{EB} Fran\u{E7}ois \u{1F4DE}")
        XCTAssertEqual(AccountTitle.make(displayName: "\u{C9}lodie \u{C7}a", username: "u", domain: "d"), "\u{C9}lodie \u{C7}a")
        // Truncation is on characters, never inside a code point; the Swift side has no initials computation.
        let long = String(repeating: "\u{E8}", count: 200)
        XCTAssertEqual(NotificationText.sanitize(long), String(repeating: "\u{E8}", count: NotificationText.maxCharacters) + "\u{2026}")
    }
}
