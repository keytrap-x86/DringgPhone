package org.dringg.app.core.i18n

/**
 * Picks the [Strings] of the shared logic. The app calls [select] with the device language at start-up and whenever the
 * UI is re-created; until then (and in unit tests) the text is English. Adding a language = one more [Strings]
 * implementation in [all].
 */
object L10n {
    /** Every supported language. The first one is the fallback. */
    val all: List<Strings> = listOf(EnglishStrings, FrenchStrings)

    @Volatile
    var current: Strings = all.first()
        private set

    /** Shorthand for call sites: `L10n.s.stateEnded`. */
    val s: Strings get() = current

    /** The strings for a BCP 47 tag ("fr", "fr-CA", "fr_CH"); English when the language is not supported or null. */
    fun forTag(tag: String?): Strings {
        val primary = tag?.substringBefore('-')?.substringBefore('_')?.lowercase()
        return all.find { it.language == primary } ?: all.first()
    }

    fun select(tag: String?) { current = forTag(tag) }
}
