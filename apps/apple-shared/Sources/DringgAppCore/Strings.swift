import Foundation

/// `L("English text")`: the text in the user's language, from this target's `Localizable.xcstrings`.
func L(_ value: String.LocalizationValue) -> String { localized(value, in: .module) }

/// This target's resource bundle (tests inspect it).
enum Strings { static var bundle: Bundle { .module } }
