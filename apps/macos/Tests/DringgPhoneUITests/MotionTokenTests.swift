import DringgAppCore
import SwiftUI
import XCTest
@testable import DringgPhoneUI

final class TokenTests: XCTestCase {
    func testMotionDurationsMatchSpec() {
        XCTAssertEqual([DGMotion.instant, .fast, .base, .slow].map(\.milliseconds), [0, 100, 160, 240])
        XCTAssertEqual(DGMotion.ringMilliseconds, 1200)
        XCTAssertEqual(DGMotion.ringMinOpacity, 0.6)
        XCTAssertNil(DGMotion.base.animation(reduceMotion: true))
        XCTAssertNotNil(DGMotion.base.animation(reduceMotion: false))
        // opacity cross-fades <= 100 ms survive reduced motion
        XCTAssertNotNil(DGMotion.fast.animation(reduceMotion: true, opacityOnly: true))
        XCTAssertNil(DGMotion.slow.animation(reduceMotion: true, opacityOnly: true))
    }
}
