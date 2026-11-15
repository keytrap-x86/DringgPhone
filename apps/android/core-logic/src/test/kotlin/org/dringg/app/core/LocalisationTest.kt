package org.dringg.app.core

import org.dringg.app.core.domain.CallDirection
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.i18n.Action
import org.dringg.app.core.i18n.EnglishStrings
import org.dringg.app.core.i18n.FrenchStrings
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.i18n.Strings
import org.dringg.app.core.platform.NetworkStatus
import org.dringg.app.core.presentation.CallPresentationInput
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.TimeContext
import org.dringg.app.core.presentation.callPresentation
import org.dringg.app.core.presentation.registrationPresentation
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LocalisationTest {
    @After fun resetLanguage() = L10n.select(null)

    @Test fun defaultsToEnglishAndFallsBackForUnsupportedLanguages() {
        assertEquals("en", L10n.current.language)
        for (tag in listOf(null, "", "de", "de-DE", "zz")) assertEquals(tag, "en", L10n.forTag(tag).language)
        for (tag in listOf("fr", "fr-CA", "fr_CH", "FR")) assertEquals(tag, "fr", L10n.forTag(tag).language)
    }

    @Test fun everyLanguageIsRegisteredOnceWithADistinctTag() {
        assertEquals(L10n.all.size, L10n.all.map { it.language }.toSet().size)
        assertEquals("en", L10n.all.first().language)
    }

    /** Every plain string of every language is set, and a translation is never a copy of the English text. */
    @Test fun translationsAreCompleteAndTranslated() {
        val plain = Strings::class.java.methods.filter { it.parameterCount == 0 && it.returnType == String::class.java }
        assertTrue(plain.size > 80)
        val identicalAllowed = setOf("getLanguage")
        for (lang in L10n.all) for (m in plain) {
            val v = m.invoke(lang) as String
            assertTrue("${lang.language}.${m.name} is blank", v.isNotBlank())
            if (lang !== EnglishStrings && m.name !in identicalAllowed) {
                assertNotEquals("${lang.language}.${m.name} is not translated", m.invoke(EnglishStrings), v)
            }
        }
        for (lang in L10n.all) for (a in Action.entries) assertTrue(lang.action(a).isNotBlank())
    }

    @Test fun frenchFollowsTheGlossary() {
        L10n.select("fr-FR")
        fun call(state: CallState, dir: CallDirection = CallDirection.Outgoing, connected: Boolean = false) =
            callPresentation(CallPresentationInput(state, direction = dir, wasConnected = connected)).text
        assertEquals("Appel entrant", call(CallState.Incoming))
        assertEquals("Appel manqué", call(CallState.Ended, CallDirection.Incoming))
        assertEquals("Refusé", callPresentation(CallPresentationInput(CallState.Ended, sipStatus = 603)).text)
        assertEquals("Enregistré", registrationPresentation(RegistrationState.Registered, 200, "", NetworkStatus.Online).text)
        assertEquals("Enregistrement…", registrationPresentation(RegistrationState.InProgress, 0, "", NetworkStatus.Online).text)
        assertEquals("Pas de réseau", registrationPresentation(RegistrationState.Failed, 0, "", NetworkStatus.Offline).text)
        assertEquals("Échec : appel", FrenchStrings.actionFailed(FrenchStrings.action(Action.PlaceCall)))
    }

    @Test fun historyDatesFollowTheLanguage() {
        val now = Timestamp.fromSecs(1_600_000_000) // 2020-09-13 12:26:40 UTC
        val ctx = TimeContext(now, 0)
        val earlier = Timestamp.fromSecs(1_600_000_000 - 10 * 86_400L)
        assertEquals("2020-09-03 12:26", HistoryRowPresentation.timeText(earlier, ctx))
        assertEquals("Today at 12:26", HistoryRowPresentation.timeText(now, ctx))
        L10n.select("fr")
        assertEquals("03/09/2020 12:26", HistoryRowPresentation.timeText(earlier, ctx))
        assertEquals("Aujourd’hui à 12:26", HistoryRowPresentation.timeText(now, ctx))
        assertEquals("Hier à 12:26", HistoryRowPresentation.timeText(Timestamp.fromSecs(1_600_000_000 - 86_400L), ctx))
    }
}
