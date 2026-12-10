package org.dringg.phone

import androidx.compose.foundation.Indication
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.dringg.app.core.design.ColorScheme
import org.dringg.app.core.design.Colors
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.phone.ui.BottomNavigation
import org.dringg.phone.ui.DialUi
import org.dringg.phone.ui.Tab
import org.dringg.phone.ui.components.CallControl
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.screens.KeypadActions
import org.dringg.phone.ui.screens.KeypadScreen
import org.dringg.phone.ui.theme.DringgFocusIndication
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.DringgTheme
import org.dringg.phone.ui.theme.color
import org.dringg.app.core.state.AppState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class FocusIndicationTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun dringgThemeProvidesDringgFocusIndicationForLightAndDark() {
        var lightIndication: Indication? = null
        var darkIndication: Indication? = null
        compose.setContent {
            DringgTheme(AppearanceMode.Light) { lightIndication = LocalIndication.current }
            DringgTheme(AppearanceMode.Dark) { darkIndication = LocalIndication.current }
        }
        compose.waitForIdle()
        assertTrue("Light theme must provide DringgFocusIndication", lightIndication is DringgFocusIndication)
        assertTrue("Dark theme must provide DringgFocusIndication", darkIndication is DringgFocusIndication)
        assertEquals(
            Color(0xFF000000L or Colors.FOCUS.value(ColorScheme.Light).toLong()),
            (lightIndication as DringgFocusIndication).focusColor,
        )
        assertEquals(
            Color(0xFF000000L or Colors.FOCUS.value(ColorScheme.Dark).toLong()),
            (darkIndication as DringgFocusIndication).focusColor,
        )
    }

    @Test
    fun focusedControlsRenderFocusRingInLightMode() {
        verifyFocusedControlsRenderFocusColor(AppearanceMode.Light, ColorScheme.Light)
    }

    @Test
    fun focusedControlsRenderFocusRingInDarkMode() {
        verifyFocusedControlsRenderFocusColor(AppearanceMode.Dark, ColorScheme.Dark)
    }

    private fun verifyFocusedControlsRenderFocusColor(appearance: AppearanceMode, scheme: ColorScheme) {
        val expectedArgb = Color(0xFF000000L or Colors.FOCUS.value(scheme).toLong()).toArgb()
        compose.setContent {
            DringgTheme(appearance) {
                Column(
                    modifier = Modifier.padding(16.dp).testTag("focusContainer"),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    CallControl(
                        label = "Mute",
                        icon = DringgIcons.MicOff,
                        onClick = {},
                        modifier = Modifier.testTag("callControl"),
                    )
                    PillButton(
                        text = "Call",
                        onClick = {},
                        container = Colors.STATE_OK.color(),
                        content = Colors.ON_ACCENT.color(),
                        modifier = Modifier.testTag("pillButton"),
                    )
                    TextButton(onClick = {}, modifier = Modifier.testTag("textButton")) { Text("Action") }
                    OutlinedButton(onClick = {}, modifier = Modifier.testTag("outlinedButton")) { Text("Outline") }
                    BottomNavigation(selected = Tab.Keypad, callCount = 0, callsTitle = "Calls", onSelect = {})
                }
            }
        }

        val targets = listOf(
            "callControl" to compose.onNodeWithContentDescription("Mute"),
            "pillButton" to compose.onNodeWithTag("pillButton"),
            "textButton" to compose.onNodeWithTag("textButton"),
            "outlinedButton" to compose.onNodeWithTag("outlinedButton"),
            "tab_Keypad" to compose.onNodeWithTag("tab_Keypad"),
        )
        for ((name, node) in targets) {
            node.requestFocus()
            node.assertIsFocused()
            compose.waitForIdle()
            val img = compose.onNodeWithTag("focusContainer").captureToImage()
            val pixels = IntArray(img.width * img.height)
            img.readPixels(pixels)
            assertTrue("Expected focus ring color for $name in $scheme", pixels.any { it == expectedArgb })
        }
    }

    @Test
    fun dialKeyAcceptsFocusAndRendersCircularFocusRing() {
        val expectedArgb = Color(0xFF000000L or Colors.FOCUS.value(ColorScheme.Light).toLong()).toArgb()
        val actions = KeypadActions(
            press = {}, longPressZero = {}, backspace = {}, clear = {}, textChanged = {},
            call = {}, setPadMode = {}, selectProfile = {}, dismissError = {},
            addAccount = {}, editAccount = {}, retryRegistration = {},
        )
        compose.setContent {
            DringgTheme(AppearanceMode.Light) {
                KeypadScreen(AppState(), DialUi(), padSendsTones = false, actions = actions)
            }
        }
        compose.onNodeWithTag("key_5").requestFocus()
        compose.onNodeWithTag("key_5").assertIsFocused()
        compose.waitForIdle()
        val img = compose.onNodeWithTag("key_5").captureToImage()
        val pixels = IntArray(img.width * img.height)
        img.readPixels(pixels)
        assertTrue("Expected circular focus ring pixels on DialKey", pixels.any { it == expectedArgb })
    }
}
