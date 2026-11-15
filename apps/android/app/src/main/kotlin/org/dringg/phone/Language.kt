package org.dringg.phone

import android.content.Context
import org.dringg.app.core.i18n.L10n

/**
 * Points the shared logic's strings (core-logic `L10n`) at the language Android resolved for this app: the device language
 * or the per-app language chosen in system settings, falling back to English when it is not supported. Android resources
 * follow the same locale by themselves. Call at start-up and whenever an activity is (re)created; a locale change
 * re-creates the activity because `locale` is not in its `configChanges`.
 */
fun syncLanguage(context: Context) {
    L10n.select(context.resources.configuration.locales[0].toLanguageTag())
}
