package org.dringg.phone

import android.content.res.Configuration
import android.graphics.Bitmap
import android.view.KeyEvent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.util.Locale
import org.dringg.app.core.domain.AccountId
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.i18n.L10n
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.state.AccountProfile
import org.dringg.app.core.state.AccountState
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.ui.BottomNavigation
import org.dringg.phone.ui.DialUi
import org.dringg.phone.ui.Tab
import org.dringg.phone.ui.screens.KeypadActions
import org.dringg.phone.ui.screens.KeypadScreen
import org.dringg.phone.ui.theme.DringgTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class KeypadLayoutTest {
    @get:Rule val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    @Test fun compactEnglish() = exercise("en", 320, 480, 1f)
    @Test fun compactFrench() = exercise("fr", 320, 480, 1f)
    @Test fun phoneEnglish() = exercise("en", 360, 640, 1f)
    @Test fun phoneFrench() = exercise("fr", 360, 640, 1f)
    @Test fun largeTextEnglish() = exercise("en", 320, 480, 2f)
    @Test fun largeTextFrench() = exercise("fr", 320, 480, 2f)
    @Test fun landscapeEnglish() = exercise("en", 640, 360, 2f)
    @Test fun landscapeFrench() = exercise("fr", 640, 360, 2f)

    @Test fun accountSelectorSemantics() {
        val base = instrumentation.targetContext
        val configuration = Configuration(base.resources.configuration).apply {
            setLocale(Locale.ENGLISH)
            fontScale = 1f
        }
        val context = base.createConfigurationContext(configuration)
        val officeId = Uuid.of(11)
        val studioId = Uuid.of(12)
        val officeEngine = AccountId(1)
        val studioEngine = AccountId(2)
        val appState = AppState(
            engine = EngineStatus.Running,
            accounts = mapOf(
                officeEngine to AccountState(officeEngine, registration = RegistrationState.Registered),
                studioEngine to AccountState(studioEngine, registration = RegistrationState.Registered),
            ),
            profiles = listOf(
                AccountProfile(StoredAccount(officeId, "desk", "office.example.test", displayName = "Office"), engineId = officeEngine),
                AccountProfile(StoredAccount(studioId, "studio", "studio.example.test", displayName = "Studio"), engineId = studioEngine),
            ),
        )
        var dial by mutableStateOf(DialUi(selectedProfile = officeId))
        val actions = KeypadActions(
            press = {}, longPressZero = {}, backspace = {}, clear = {}, textChanged = {},
            call = {}, setPadMode = {}, selectProfile = { dial = dial.copy(selectedProfile = it) },
            dismissError = {}, addAccount = {}, editAccount = {}, retryRegistration = {},
        )
        compose.setContent {
            CompositionLocalProvider(
                LocalContext provides context,
                LocalConfiguration provides configuration,
                LocalDensity provides Density(1f, 1f),
            ) {
                DringgTheme(AppearanceMode.Light) {
                    Box(Modifier.requiredSize(360.dp, 640.dp)) {
                        KeypadScreen(appState, dial, false, actions, Modifier.testTag("keypadViewport"))
                    }
                }
            }
        }

        val collapsed = SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, context.getString(R.string.settings_details_collapsed))
        val expanded = SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, context.getString(R.string.settings_details_expanded))

        compose.onNodeWithTag("accountSelector").assertIsDisplayed().assert(collapsed)
        compose.onNodeWithTag("accountSelector").performClick()
        compose.onNodeWithTag("accountSelector").assert(expanded)
        compose.onNodeWithTag("accountOption_$officeId").assertIsDisplayed().assertIsSelected()
        compose.onNodeWithTag("accountOption_$studioId").assertIsDisplayed().assertIsNotSelected()

        instrumentation.sendKeyDownUpSync(KeyEvent.KEYCODE_BACK)
        compose.waitForIdle()
        compose.onNodeWithTag("accountSelector").assert(collapsed)

        compose.onNodeWithTag("accountSelector").performClick()
        compose.onNodeWithTag("accountSelector").assert(expanded)
        compose.onNodeWithTag("accountOption_$studioId").performClick()
        assertEquals(studioId, dial.selectedProfile)
        compose.onNodeWithTag("accountSelector").assert(collapsed)

        compose.onNodeWithTag("accountSelector").performClick()
        compose.onNodeWithTag("accountOption_$officeId").assertIsDisplayed().assertIsNotSelected()
        compose.onNodeWithTag("accountOption_$studioId").assertIsDisplayed().assertIsSelected()
    }

    private fun exercise(language: String, width: Int, height: Int, fontScale: Float) {
        val previousLanguage = L10n.current.language
        L10n.select(language)
        try {
            val base = instrumentation.targetContext
            val configuration = Configuration(base.resources.configuration).apply {
                setLocale(Locale.forLanguageTag(language))
                this.fontScale = fontScale
            }
            val context = base.createConfigurationContext(configuration)
            var dial by mutableStateOf(DialUi())
            var selected by mutableStateOf(Tab.Keypad)
            var added = 0
            val actions = KeypadActions(
                press = { dial = dial.copy(text = dial.text + it) },
                longPressZero = { dial = dial.copy(text = dial.text + "+") },
                backspace = { dial = dial.copy(text = dial.text.dropLast(1)) },
                clear = { dial = dial.copy(text = "") }, textChanged = { dial = dial.copy(text = it) },
                call = {}, setPadMode = {}, selectProfile = {}, dismissError = {},
                addAccount = { added++ }, editAccount = {}, retryRegistration = {},
            )
            compose.setContent {
                CompositionLocalProvider(LocalContext provides context, LocalConfiguration provides configuration,
                    LocalDensity provides Density(1f, fontScale)) {
                    DringgTheme(AppearanceMode.Light) {
                        Box(Modifier.requiredSize(width.dp, height.dp).testTag("layoutFixture")) {
                            Scaffold(bottomBar = {
                                BottomNavigation(selected, 0) { selected = it }
                            }) { padding ->
                                Box(Modifier.fillMaxSize().padding(padding)) {
                                    KeypadScreen(AppState(engine = EngineStatus.Failed(PresentableError("Engine", "Fixture"))),
                                        dial, false, actions, Modifier.testTag("keypadViewport"))
                                }
                            }
                        }
                    }
                }
            }

            screenshot("$language-${width}x$height-$fontScale-initial")
            for (tab in Tab.entries) {
                scrollTabIntoView(tab)
                compose.onNodeWithTag("tab_${tab.name}").assertIsDisplayed().performClick()
                assertEquals(tab, selected)
                assertNavigationLabels()
                assertVisibleTextFits()
            }
            scrollTabIntoView(Tab.Keypad)
            compose.onNodeWithTag("tab_Keypad").performClick()
            compose.onNodeWithText(context.getString(R.string.keypad_no_account_title)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(context.getString(R.string.keypad_no_account_body)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithTag("keypadAddAccount").performScrollTo().assertIsDisplayed().performClick()
            assertEquals(1, added)
            assertFullyVisible("keypadAddAccount")
            assertVisibleTextFits()
            screenshot("$language-${width}x$height-$fontScale-account")

            for (digit in "123456789*0#") {
                compose.onNodeWithTag("key_$digit").performScrollTo().assertIsDisplayed().performClick()
                assertFullyVisible("key_$digit")
                assertVisibleTextFits()
            }
            assertEquals("123456789*0#", dial.text)
            compose.onNodeWithTag("dialField").performScrollTo().assertIsDisplayed()
            compose.onNodeWithTag("backspace").performScrollTo().assertIsDisplayed().performClick()
            assertEquals("123456789*0", dial.text)
            compose.onNodeWithTag("callButton").performScrollTo().assertIsDisplayed().assertIsNotEnabled()
            assertFullyVisible("callButton")
            compose.onNodeWithTag("callDisabledReason").performScrollTo().assertIsDisplayed()
            assertVisibleTextFits()
            screenshot("$language-${width}x$height-$fontScale-pad")
        } finally {
            L10n.select(previousLanguage)
        }
    }

    private fun assertFullyVisible(tag: String) {
        val viewport = compose.onNodeWithTag("keypadViewport").fetchSemanticsNode().boundsInRoot
        val node = compose.onNodeWithTag(tag).fetchSemanticsNode()
        val bounds = node.boundsInRoot
        assertTrue("$tag must fit horizontally", bounds.left >= viewport.left - 1 && bounds.right <= viewport.right + 1)
        assertTrue("$tag must fit vertically", bounds.top >= viewport.top - 1 && bounds.bottom <= viewport.bottom + 1)
        assertTrue("$tag must not be clipped", bounds.width >= node.size.width - 1 && bounds.height >= node.size.height - 1)
        assertTrue("$tag must retain a 48px touch target at fixture density 1", bounds.width >= 48 && bounds.height >= 48)
    }

    private fun scrollTabIntoView(tab: Tab) {
        val node = compose.onNodeWithTag("tab_${tab.name}")
        var parent = node.fetchSemanticsNode().parent
        while (parent != null) {
            if (parent.config.getOrNull(SemanticsActions.ScrollBy) != null) {
                node.performScrollTo()
                return
            }
            parent = parent.parent
        }
    }

    private fun assertNavigationLabels() {
        for (tab in Tab.entries) {
            val nodes = compose.onAllNodesWithTag("tabLabel_${tab.name}", useUnmergedTree = true)
            nodes.assertCountEquals(1)
            val item = compose.onNodeWithTag("tab_${tab.name}").fetchSemanticsNode().boundsInRoot
            nodes.fetchSemanticsNodes().forEach { node ->
                val layouts = mutableListOf<TextLayoutResult>()
                node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
                assertTrue("Navigation label must stay single-line", layouts.all { it.lineCount == 1 })
                assertTrue("Navigation label must stay inside its item", node.boundsInRoot.left >= item.left - 1 &&
                    node.boundsInRoot.right <= item.right + 1 && node.boundsInRoot.bottom <= item.bottom + 1)
            }
        }
    }

    private fun assertVisibleTextFits() {
        val nodes = compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.Text), useUnmergedTree = true).fetchSemanticsNodes()
        for (node in nodes.filter { it.boundsInRoot.width > 0 && it.boundsInRoot.height > 0 }) {
            val layouts = mutableListOf<TextLayoutResult>()
            node.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
            val text = node.config.getOrNull(SemanticsProperties.Text).orEmpty().joinToString(" ")
            val allowEllipsis = node.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("tabLabel_") == true
            assertTrue("Synthetic dialer text overflows: $text; " + layouts.joinToString { layout ->
                "size=${layout.size}, heightOverflow=${layout.didOverflowHeight}, bounds=${node.boundsInRoot}, " +
                    (0 until layout.lineCount).joinToString { line ->
                        "line$line=${layout.getLineLeft(line)}..${layout.getLineRight(line)}, ellipsized=${layout.isLineEllipsized(line)}"
                    }
            }, layouts.none { layout ->
                layout.didOverflowHeight || (0 until layout.lineCount).any { line ->
                    (!allowEllipsis && layout.isLineEllipsized(line)) || layout.getLineLeft(line) < -1f || layout.getLineRight(line) > layout.size.width + 1f
                }
            })
        }
    }

    private fun screenshot(name: String) {
        compose.waitForIdle()
        val directory = File(instrumentation.targetContext.noBackupFilesDir, "keypad-layout-fixture").apply { mkdirs() }
        val bitmap = compose.onNodeWithTag("layoutFixture").captureToImage().asAndroidBitmap()
        File(directory, "$name.png").outputStream().use { assertTrue(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)) }
    }
}
