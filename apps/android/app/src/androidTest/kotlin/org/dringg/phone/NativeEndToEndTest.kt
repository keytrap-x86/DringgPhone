package org.dringg.phone

import android.Manifest
import android.util.Log
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.rule.GrantPermissionRule
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.InMemoryPreferences
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.app.core.state.EngineStatus
import org.dringg.phone.engine.NativeEngine
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.DringgApp
import org.junit.After
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/**
 * End to end through the UI on the NATIVE engine (null sound device, scratch database, in-memory settings and
 * secrets; nothing of the installed app's data is touched): add account 1002@<server>, the state pill reaches
 * "Registered", dial 600 (echo), the call card reaches "Connected" with a running duration, hang up, the call is in
 * History. Needs the instrumentation arguments dringgServer, dringgPassword1002 and dringgMedia=true (the server must
 * advertise an address the emulator reaches: EXTERNAL_ADDRESS=10.0.2.2); skipped otherwise.
 */
@RunWith(AndroidJUnit4::class)
class NativeEndToEndTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule val mic: GrantPermissionRule = GrantPermissionRule.grant(Manifest.permission.RECORD_AUDIO)

    private val args = InstrumentationRegistry.getArguments()
    private val server = args.getString("dringgServer")?.takeIf { it.isNotBlank() }
    private val password = args.getString("dringgPassword1002")?.takeIf { it.isNotEmpty() }
    private val media = args.getString("dringgMedia") == "true"
    private var container: AppContainer? = null

    @Before
    fun requireServer() {
        assumeTrue("native library not packaged", NativeEngine.isNativeAvailable)
        assumeTrue("no SIP test server given (dringgServer + dringgPassword1002)", server != null && password != null)
        assumeTrue("the call needs a server that advertises an emulator-reachable address (dringgMedia=true)", media)
        grantLocalNetwork()
    }

    @After
    fun shutDown() {
        container?.holder?.target?.shutdown() // one engine per process: free it for the next test
    }

    private fun waitFor(what: String, ms: Long = 20_000, matcher: SemanticsMatcher) {
        try {
            compose.waitUntil(ms) { compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        } catch (e: Throwable) {
            throw AssertionError("timed out waiting for $what; registration/calls: ${container?.store?.state?.let { s -> s.accounts to s.calls }}", e)
        }
    }

    private fun durationTexts(): List<String> =
        compose.onAllNodes(hasContentDescription("Duration ", substring = true), useUnmergedTree = true).fetchSemanticsNodes()
            .mapNotNull { it.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull() }

    @Test
    fun addAccountRegisterCallEchoHangUpAndSeeItInHistory() {
        val ctx = InstrumentationRegistry.getInstrumentation().targetContext
        val db = File(ctx.cacheDir, "e2e/dringg.sqlite").apply { parentFile!!.deleteRecursively(); parentFile!!.mkdirs() }
        val c = AppContainer.native(
            ctx, AppIdentity("org.dringg.phone.e2e"), InMemoryPreferences(), InMemorySecretStore(),
            databasePath = db.path, nullAudio = true,
        )
        container = c
        c.start()
        compose.waitUntil(15_000) { c.store.state.engine == EngineStatus.Running }
        val vm = AppViewModel(c)
        vm.setMicrophoneGranted(true)
        compose.setContent { DringgApp(vm) }

        // Add the account through the form.
        compose.onNodeWithTag("tab_Settings").performClick()
        compose.onNodeWithTag("addAccount").performScrollTo().performClick()
        compose.onNodeWithTag("field_username").performTextInput("1002")
        compose.onNodeWithTag("field_domain").performTextInput(server!!)
        compose.onNodeWithTag("field_password").performScrollTo().performTextInput(password!!)
        compose.onNodeWithTag("saveAccount").performScrollTo().performClick()
        compose.waitUntil(10_000) { compose.onAllNodes(hasTestTag("saveAccount")).fetchSemanticsNodes().isEmpty() }

        // The state pill reaches "Registered".
        waitFor("the Registered pill", 30_000, hasContentDescription("Registered", substring = true))
        Log.i("DringgE2E", "UI: account 1002@$server shows Registered")

        // Dial 600 from the keypad.
        compose.onNodeWithTag("tab_Keypad").performClick()
        for (k in "600") compose.onNodeWithTag("key_$k").performScrollTo().performClick()
        compose.onNodeWithTag("callButton").performScrollTo().performClick()
        if (compose.onAllNodes(hasTestTag("callCard")).fetchSemanticsNodes().isEmpty()) {
            runCatching { compose.onNodeWithTag("tab_Calls").performClick() }
        }
        waitFor("the call card", 15_000, hasTestTag("callCard"))
        waitFor("the Connected pill", 30_000, hasContentDescription("Connected", substring = true))
        waitFor("the duration", 10_000, hasContentDescription("Duration ", substring = true))
        val first = durationTexts().first()
        Thread.sleep(2_500)
        compose.waitForIdle()
        val later = durationTexts().first()
        Log.i("DringgE2E", "UI: call card Connected, $first -> $later")
        assertNotEquals("the duration runs ($first -> $later)", first, later)
        val callId = c.store.state.calls.keys.single()
        val stats = c.holder.target.statistics(callId)
        Log.i("DringgE2E", "RTP during the UI call: rx=${stats.rxPackets} tx=${stats.txPackets}")

        // Hang up; the card goes away and the call appears in History.
        compose.onNodeWithTag("hangUp").performScrollTo().performClick()
        compose.waitUntil(15_000) { c.store.state.calls.isEmpty() }
        compose.onNodeWithTag("tab_History").performClick()
        val historyRow = SemanticsMatcher("history row") { n ->
            n.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("history_") == true
        }
        waitFor("a History row", 15_000, historyRow)
        val label = compose.onAllNodes(historyRow, useUnmergedTree = true).fetchSemanticsNodes()
            .first().config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull().orEmpty()
        Log.i("DringgE2E", "UI: History row: $label")
        assertTrue("the History row names 600: $label", label.contains("600"))
    }
}

/** Android 17 (API 37) blocks traffic to private addresses (10.0.2.2) with EPERM unless ACCESS_LOCAL_NETWORK is granted. */
internal fun grantLocalNetwork() {
    if (android.os.Build.VERSION.SDK_INT < 37) return
    val inst = InstrumentationRegistry.getInstrumentation()
    inst.uiAutomation.grantRuntimePermission(inst.targetContext.packageName, "android.permission.ACCESS_LOCAL_NETWORK")
}
