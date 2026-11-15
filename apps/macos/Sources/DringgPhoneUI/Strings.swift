import DringgAppCore
import Foundation

/// `L("English text")`: the text in the user's language, from this target's `Localizable.xcstrings`.
///
/// SwiftUI's string-literal initialisers (`Text`, `Button`, `Label`, `.help`, ...) look in `Bundle.main`, which does not
/// hold this target's tables (they are in its resource bundle, `Bundle.module`), so a bare literal there silently stays
/// English. Pass the result of `L` instead: it is a finished `String`, which SwiftUI shows as is.
func L(_ value: String.LocalizationValue) -> String { localized(value, in: .module) }

/// This target's resource bundle (tests inspect it).
enum Strings { static var bundle: Bundle { .module } }
