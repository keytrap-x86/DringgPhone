package org.dringg.phone.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import org.dringg.app.core.design.ColorScheme
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.contrastRatio
import org.dringg.app.core.domain.ContactAvailability
import org.junit.Assert.assertTrue
import org.junit.Test

/** Verifies WCAG 2.1 AA contrast ratios across Light, Dark, High-Contrast, and the dark In-Call stage. */
class DringgThemeContrastTest {
    private fun rgb(c: Color): Int = c.toArgb() and 0x00FFFFFF

    private fun assertContrast(label: String, fg: Color, bg: Color, minRatio: Double) {
        val ratio = contrastRatio(rgb(fg), rgb(bg))
        assertTrue("$label contrast $ratio < $minRatio", ratio >= minRatio)
    }

    @Test
    fun material3AndExtendedTokensMeetWcagAcrossAllModes() {
        for (scheme in ColorScheme.entries) {
            for (hc in listOf(false, true)) {
                val tag = "$scheme/hc=$hc"
                val m3 = colorSchemeFor(scheme, highContrast = hc)
                val ext = extendedColorsFor(scheme, highContrast = hc)

                // Primary, tertiary, error filled buttons >= 4.5:1
                assertContrast("$tag primary", m3.onPrimary, m3.primary, 4.5)
                assertContrast("$tag primaryContainer", m3.onPrimaryContainer, m3.primaryContainer, 4.5)
                assertContrast("$tag secondaryContainer", m3.onSecondaryContainer, m3.secondaryContainer, 4.5)
                assertContrast("$tag callGreen", ext.onCallGreen, ext.callGreen, 4.5)
                assertContrast("$tag endRed", ext.onEndRed, ext.endRed, 4.5)
                assertContrast("$tag m3 error button", m3.onError, m3.error, 4.5)
                assertContrast("$tag m3 error text on surface", m3.error, m3.surface, 4.5)
                assertContrast("$tag m3 error text on card", m3.error, m3.surfaceContainerLow, 4.5)

                // Body & tertiary ink on canvas, card, and container >= 4.5:1
                for ((bgName, bg) in listOf("surface" to m3.surface, "card" to m3.surfaceContainerLow, "container" to m3.surfaceContainer)) {
                    assertContrast("$tag onSurface on $bgName", m3.onSurface, bg, 4.5)
                    assertContrast("$tag onSurfaceVariant on $bgName", m3.onSurfaceVariant, bg, 4.5)
                    assertContrast("$tag inkTertiary on $bgName", ext.inkTertiary, bg, 4.5)
                }

                // Strong outline >= 3.5:1 on surface & card
                assertContrast("$tag outline on surface", m3.outline, m3.surface, 3.5)
                assertContrast("$tag outline on card", m3.outline, m3.surfaceContainerLow, 3.5)

                // Status pills >= 4.5:1
                for (token in listOf(Colors.STATE_OK, Colors.STATE_WARN, Colors.STATE_ERROR, Colors.STATE_INCOMING, Colors.STATE_ENDED)) {
                    val (fg, bg) = stateColorsFor(token, ext, darkStage = false)
                    assertContrast("$tag pill ${token.name}", fg, bg, 4.5)
                }

                // Contact availability labels on card >= 4.5:1
                for (avail in ContactAvailability.entries) {
                    val fg = availabilityColorFor(avail, ext)
                    assertContrast("$tag availability $avail", fg, m3.surfaceContainerLow, 4.5)
                }

                // Dark Call Stage checks (normal & high-contrast)
                val stage = ext.stage
                assertContrast("$tag stage inkPrimary", stage.inkPrimary, stage.stageMid, 4.5)
                assertContrast("$tag stage inkSecondary", stage.inkSecondary, stage.stageMid, 4.5)
                assertContrast("$tag stage inkCaption", stage.inkCaption, stage.stageMid, 4.5)
                assertContrast("$tag stage callGreen", stage.onCallGreen, stage.callGreen, 4.5)
                assertContrast("$tag stage endRed", stage.onEndRed, stage.endRed, 4.5)
                assertContrast("$tag stage selected", stage.selectedInk, stage.selectedFill, 4.5)
                for (token in listOf(Colors.STATE_OK, Colors.STATE_WARN, Colors.STATE_ERROR, Colors.STATE_INCOMING, Colors.STATE_ENDED)) {
                    val (fg, bg) = stateColorsFor(token, ext, darkStage = true)
                    assertContrast("$tag stage pill ${token.name}", fg, bg, 4.5)
                }
            }
        }
    }

    @Test
    fun monogramColorsMeetContrastWithWhiteInitials() {
        for (seed in listOf("Alice", "Bob", "Carol", "Dave", "Eve", "Frank", "Grace", "Heidi", "")) {
            assertContrast("monogram($seed)", Color.White, monogramColorFor(seed), 4.5)
        }
        assertContrast("monogram(missed)", Color.White, monogramColorFor("Alice", missed = true), 4.5)
    }
}
