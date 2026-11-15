import DringgAppCore
import Foundation

/// `L("English text")`: the text in the user's language, from this target's `Localizable.xcstrings`.
///
/// The app is UIKit, so text is assigned as plain `String`s: this is the one way to produce it, and it always reads this
/// package's resource bundle (`Bundle.module`), never `Bundle.main`, which does not hold these tables.
func L(_ value: String.LocalizationValue) -> String { localized(value, in: .module) }

/// This target's resource bundle (tests inspect it).
enum Strings { static var bundle: Bundle { .module } }
