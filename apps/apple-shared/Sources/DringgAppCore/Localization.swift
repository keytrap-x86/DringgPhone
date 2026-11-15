import Foundation
import os

/// Which language user-facing text is produced in.
///
/// Normally nothing is set and the system's preferred languages decide, through the localisations the target's resource
/// bundle declares (standard Apple behaviour: `Localizable.xcstrings` is compiled into `<lang>.lproj`). `override` pins one
/// language; it exists for tests, which must not depend on the language of the machine they run on. Under XCTest it starts
/// as English, so the English assertions hold on any system; a test of another language sets it explicitly.
public enum AppLanguage {
    private static let pinned = OSAllocatedUnfairLock<String?>(
        initialState: NSClassFromString("XCTestCase") != nil ? "en" : nil)

    /// A language code such as "en" or "fr"; nil follows the system.
    public static var override: String? {
        get { pinned.withLock { $0 } }
        set { pinned.withLock { $0 = newValue } }
    }

    /// Runs `body` with `language` pinned, then restores the previous setting (tests).
    public static func with<T>(_ language: String?, _ body: () throws -> T) rethrows -> T {
        let previous = override
        override = language
        defer { override = previous }
        return try body()
    }
}

/// Looks `value` up in the `Localizable` table of `bundle` (a target's `Bundle.module`). Every lookup in package code
/// goes through here, so the bundle cannot be forgotten: a bare `String(localized:)` or SwiftUI `Text("...")` reads
/// `Bundle.main` and silently stays English.
///
/// `value` is a string literal; its interpolations become format arguments (`"\(n) calls"` is looked up as `"%lld calls"`),
/// so translators can reorder them and the catalog can vary the text by plural category. A key missing from the catalog
/// is returned as written, which is the English text.
public func localized(_ value: String.LocalizationValue, in bundle: Bundle) -> String {
    if let pinned = AppLanguage.override {
        // A pinned language the bundle has no table for reads as the development language, never as whatever the system
        // is set to. The compiled catalog has no table for the development language when the keys already are its text.
        for language in [pinned, bundle.developmentLocalization ?? "en"] {
            if let path = bundle.path(forResource: language, ofType: "lproj"), let lproj = Bundle(path: path) {
                return String(localized: value, bundle: lproj, locale: Locale(identifier: language))
            }
        }
        if let none = Bundle(path: "/") {   // no resources at all: the key itself, interpolations filled in
            return String(localized: value, bundle: none, locale: Locale(identifier: bundle.developmentLocalization ?? "en"))
        }
    }
    return String(localized: value, bundle: bundle)
}
