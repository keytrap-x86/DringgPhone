package org.dringg.app.core

import org.dringg.app.core.design.ColorScheme
import org.dringg.app.core.design.ColorToken
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.Elevation
import org.dringg.app.core.design.FontWeight
import org.dringg.app.core.design.Level
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.design.MobileTypography
import org.dringg.app.core.design.MotionTokens
import org.dringg.app.core.design.Radius
import org.dringg.app.core.design.Size
import org.dringg.app.core.design.Space
import org.dringg.app.core.design.Stroke
import org.dringg.app.core.design.Typography
import org.dringg.app.core.design.contrastRatio
import org.dringg.app.core.domain.Event
import org.dringg.app.core.domain.RegistrationState
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.InterfaceKind
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.DiagnosticsReport
import org.dringg.app.core.presentation.LogRingBuffer
import org.dringg.app.core.presentation.LogSeverity
import org.dringg.app.core.presentation.NetworkSummary
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of design/mod.rs tests (TokenTests, MobileTokenTests) plus the Diagnostics report (iOS DiagnosticsTests). */
class TokensAndDiagnosticsTest {
    @Test
    fun spacingRadiusAndSizesMatchSpec() {
        assertEquals(listOf(0f, 4f, 8f, 12f, 16f, 20f, 24f, 32f, 40f, 48f), Space.SCALE)
        assertEquals(listOf(6f, 10f, 14f, 20f, 999f), listOf(Radius.SM, Radius.MD, Radius.LG, Radius.XL, Radius.PILL))
        assertEquals(listOf(28f, 32f, 36f, 20f), listOf(Size.CONTROL_HEIGHT, Size.TEXT_INPUT_HEIGHT, Size.ROW, Size.PILL_HEIGHT))
        assertEquals(64f, Size.DIAL_KEY)
        assertEquals(2f, Stroke.FOCUS_WIDTH)
        assertEquals(0.5f, Stroke.hairline(2f))
        assertEquals(1f, Stroke.hairline(0.5f))
    }

    @Test
    fun mobileSizesMeetTheAndroidTouchTarget() {
        assertEquals(48f, MobileSize.TOUCH_TARGET)
        assertEquals(56f, MobileSize.ROW)
        assertTrue("round dial keys are never below the touch target", MobileSize.DIAL_KEY >= MobileSize.TOUCH_TARGET)
        assertEquals("refresh: round 64 dp keys", 64f, MobileSize.DIAL_KEY)
        assertEquals("refresh: pill call button 56 dp tall", 56f, MobileSize.CALL_BUTTON_HEIGHT)
        assertTrue(MobileSize.CALL_CONTROL >= 56f && MobileSize.BANNER_BUTTON >= 48f)
        assertEquals(listOf("Keypad", "Calls", "History", "Settings"), MobileSize.NAVIGATION_ITEMS)
    }

    @Test
    fun typeScalesMatchSpec() {
        assertEquals(listOf("caption", "label", "body", "title", "heading", "display"), Typography.ALL.map { it.name })
        assertEquals(listOf(11f, 12f, 13f, 15f, 20f, 28f), Typography.ALL.map { it.size })
        assertEquals(listOf(16f, 16f, 20f, 20f, 28f, 36f), Typography.ALL.map { it.lineHeight })
        assertEquals(listOf(false, false, false, false, false, true), Typography.ALL.map { it.tabularFigures })
        assertEquals(FontWeight.Medium, Typography.LABEL.weight)
        assertEquals(FontWeight.Semibold, Typography.TITLE.weight)
        // Mobile column of spec section 3.
        assertEquals(listOf(12f, 13f, 16f, 17f, 22f, 34f), MobileTypography.ALL.map { it.size })
        assertEquals(listOf(16f, 18f, 22f, 24f, 28f, 40f), MobileTypography.ALL.map { it.lineHeight })
        assertTrue(MobileTypography.DISPLAY.tabularFigures)
        assertEquals("headlineSmall", MobileTypography.MATERIAL_ROLE["heading"])
    }

    @Test
    fun motionDurationsMatchSpecAndReduceMotion() {
        assertEquals(listOf(0, 100, 160, 240), listOf(MotionTokens.INSTANT, MotionTokens.FAST, MotionTokens.BASE, MotionTokens.SLOW).map { it.milliseconds })
        assertEquals(1200, MotionTokens.RING_MILLISECONDS)
        assertEquals(0.6f, MotionTokens.RING_MIN_OPACITY)
        assertEquals(0, MotionTokens.effectiveMs(MotionTokens.BASE, true, false))
        assertEquals(160, MotionTokens.effectiveMs(MotionTokens.BASE, false, false))
        assertEquals("opacity cross-fades <= 100 ms survive", 100, MotionTokens.effectiveMs(MotionTokens.FAST, true, true))
        assertEquals(0, MotionTokens.effectiveMs(MotionTokens.SLOW, true, true))
    }

    @Test
    fun elevationShadows() {
        assertNull(Elevation.E0.shadow)
        assertEquals(0f, Elevation.E1.shadow!!.darkAlpha)
        assertEquals(8f, Elevation.E3.shadow!!.y)
        assertEquals(24f, Elevation.E3.shadow.blur)
    }

    @Test
    fun colourHexValuesMatchTheRefreshedPalette() {
        val expected = listOf(
            Triple(Colors.BG, "#F5F5FA", "#0E0E14"), Triple(Colors.SURFACE, "#FFFFFF", "#17171F"),
            Triple(Colors.SURFACE_RAISED, "#FFFFFF", "#21212C"), Triple(Colors.SURFACE_SUNKEN, "#EBEBF3", "#1D1D27"),
            Triple(Colors.BORDER_SUBTLE, "#E2E2EC", "#2A2A37"), Triple(Colors.BORDER_STRONG, "#7B7B90", "#70708A"),
            Triple(Colors.TEXT, "#15151C", "#EEEEF5"), Triple(Colors.TEXT_SECONDARY, "#54546A", "#AAAABD"),
            Triple(Colors.TEXT_TERTIARY, "#63637A", "#9393A8"), Triple(Colors.ACCENT, "#5746E0", "#A69BFF"),
            Triple(Colors.ON_ACCENT, "#FFFFFF", "#0F0B26"), Triple(Colors.ACCENT_SUBTLE, "#EAE7FD", "#282352"),
            Triple(Colors.FOCUS, "#5746E0", "#A69BFF"), Triple(Colors.STATE_OK, "#14803C", "#3DD68C"),
            Triple(Colors.STATE_WARN, "#8A5700", "#E8B04B"), Triple(Colors.STATE_ERROR, "#C0262D", "#FF7A7A"),
            Triple(Colors.STATE_INCOMING, "#5746E0", "#A69BFF"), Triple(Colors.STATE_ENDED, "#5E6674", "#9AA3B0"),
            Triple(Colors.DESTRUCTIVE, "#C0262D", "#FF7A7A"), Triple(Colors.ON_DESTRUCTIVE, "#FFFFFF", "#1A0505"),
        )
        assertEquals("every token is covered", Colors.ALL.size, expected.size)
        for ((t, l, d) in expected) {
            assertEquals(t.name, l, t.hex(ColorScheme.Light))
            assertEquals(t.name, d, t.hex(ColorScheme.Dark))
            assertEquals(t.light, ColorToken.parseHex(t.hex(ColorScheme.Light)))
            assertEquals(t.dark, ColorToken.parseHex(t.hex(ColorScheme.Dark)))
            assertTrue(t in Colors.ALL)
        }
        assertNull(ColorToken.parseHex("2B5FD9"))
        assertNull(ColorToken.parseHex("#2B5FD"))
        assertNull(ColorToken.parseHex("#2B5FDZ"))
        assertEquals("unique names", Colors.ALL.size, Colors.ALL.map { it.name }.toSet().size)
    }

    @Test
    fun contrastRatiosMeetSpec() {
        assertTrue(contrastRatio(Colors.TEXT.light, Colors.SURFACE.light) >= 15.0)
        assertTrue(contrastRatio(Colors.TEXT.dark, Colors.SURFACE.dark) >= 14.0)
        assertTrue(contrastRatio(Colors.STATE_OK.dark, Colors.SURFACE_SUNKEN.dark) >= 7.0)
        for (t in listOf(Colors.TEXT, Colors.TEXT_SECONDARY, Colors.TEXT_TERTIARY)) {
            assertTrue("${t.name} light on bg", contrastRatio(t.light, Colors.BG.light) >= 4.5)
            assertTrue("${t.name} dark on bg", contrastRatio(t.dark, Colors.BG.dark) >= 4.5)
            assertTrue("${t.name} light on sunken", contrastRatio(t.light, Colors.SURFACE_SUNKEN.light) >= 4.5)
            assertTrue("${t.name} dark on sunken", contrastRatio(t.dark, Colors.SURFACE_SUNKEN.dark) >= 4.5)
        }
        for (t in listOf(Colors.TEXT, Colors.TEXT_SECONDARY, Colors.TEXT_TERTIARY, Colors.ACCENT, Colors.STATE_OK, Colors.STATE_WARN, Colors.STATE_ERROR, Colors.STATE_ENDED)) {
            assertTrue("${t.name} light", contrastRatio(t.light, Colors.SURFACE.light) >= 4.5)
            assertTrue("${t.name} dark", contrastRatio(t.dark, Colors.SURFACE.dark) >= 4.5)
        }
        assertTrue(contrastRatio(Colors.BORDER_STRONG.light, Colors.SURFACE.light) >= 3.0)
        assertTrue(contrastRatio(Colors.ON_ACCENT.light, Colors.ACCENT.light) >= 4.5)
        assertTrue(contrastRatio(Colors.ON_ACCENT.dark, Colors.ACCENT.dark) >= 4.5)
        assertTrue(contrastRatio(Colors.ON_DESTRUCTIVE.light, Colors.DESTRUCTIVE.light) >= 4.5)
        assertTrue(contrastRatio(Colors.ON_DESTRUCTIVE.dark, Colors.DESTRUCTIVE.dark) >= 4.5)
        assertEquals(21.0, Math.round(contrastRatio(0xFFFFFF, 0x000000)).toDouble(), 0.0)
    }

    // NEW: the tinted state pills keep their text readable (state colour on its own tint).
    @Test
    fun tintedPillTextKeepsContrast() {
        for (scheme in ColorScheme.entries) {
            for (t in listOf(Colors.STATE_OK, Colors.STATE_WARN, Colors.STATE_ERROR, Colors.STATE_INCOMING, Colors.STATE_ENDED)) {
                val ratio = contrastRatio(t.value(scheme), Colors.tint(t, scheme))
                assertTrue("${t.name} $scheme: $ratio", ratio >= 4.5)
            }
        }
    }

    @Test
    fun levelMeterThresholds() {
        assertEquals(Colors.STATE_OK, Level.color(-30.0))
        assertEquals(Colors.STATE_OK, Level.color(-12.0))
        assertEquals(Colors.STATE_WARN, Level.color(-11.9))
        assertEquals(Colors.STATE_WARN, Level.color(-3.0))
        assertEquals(Colors.STATE_ERROR, Level.color(-2.9))
        assertEquals(0.0, Level.fraction(-60.0), 0.0)
        assertEquals(1.0, Level.fraction(5.0), 0.0)
        assertEquals(0.5, Level.fraction(-30.0), 1e-9)
    }

    @Test
    fun appearanceModeReadsUnknownAsSystem() {
        assertEquals(AppearanceMode.Dark, AppearanceMode.fromStored("Dark"))
        assertEquals(AppearanceMode.Light, AppearanceMode.fromStored("light"))
        assertEquals(AppearanceMode.System, AppearanceMode.fromStored(null))
        assertEquals(AppearanceMode.System, AppearanceMode.fromStored("sepia"))
    }

    // ---- diagnostics (port of the iOS DiagnosticsTests) ----

    @Test
    fun ringBufferKeepsTheNewestLinesOldestFirstAndOneLinePerEntry() {
        val b = LogRingBuffer(3)
        for (i in 1..5) b.append(LogSeverity.Info, "line $i", Timestamp(i.toLong()))
        assertEquals(listOf("line 3", "line 4", "line 5"), b.lines().map { it.message })
        assertEquals(5L, b.totalAppended)
        b.append(LogSeverity.Warn, "a\nb\tc\u001B[0m", Timestamp(6))
        assertEquals("a b c [0m", b.lines().last().message)
        b.clear()
        assertTrue(b.lines().isEmpty())
        assertEquals(1, LogRingBuffer(0).capacity)
    }

    @Test
    fun traceIsUsedForOneLaunchOnly() {
        assertEquals(DiagnosticsLogLevel.Trace to DiagnosticsLogLevel.Info, DiagnosticsLogLevel.forLaunch(DiagnosticsLogLevel.Trace))
        assertEquals(DiagnosticsLogLevel.Debug to DiagnosticsLogLevel.Debug, DiagnosticsLogLevel.forLaunch(DiagnosticsLogLevel.Debug))
        assertEquals(DiagnosticsLogLevel.Info, DiagnosticsLogLevel.fromStored("bogus"))
    }

    @Test
    fun reportListsNetworkAccountsAndLogWithoutSecrets() {
        val r = Rig.started()
        r.store.saveAccount(StoredAccount(Uuid.of(1), "1003", "pbx", displayName = "Wo\u202Erk"), "hunter2")
        r.send(Event.Registration(org.dringg.app.core.domain.AccountId(1), RegistrationState.Failed, 0, "no answer from the server (nothing received over IPv4)"))
        val accounts = DiagnosticsReport.accounts(r.store.state)
        assertEquals("failed", accounts[0].registration)
        val net = NetworkSummary(true, true, listOf(InterfaceKind.Wifi), ipv4 = true, ipv6 = false, metered = false, dnsServerCount = 2)
        val log = listOf(org.dringg.app.core.presentation.LogLine(Timestamp(3_723_004), LogSeverity.Warn, "REGISTER timed out"))
        val text = DiagnosticsReport.make("Dringg Phone 0.1.0", "Android 17", "Engine ready", "Info", net, accounts, log, 60)
        assertTrue(text, text.contains("Network: connected; validated: yes; interfaces: wifi; IPv4: yes; IPv6: no; metered: no; DNS servers: 2"))
        assertTrue(text, text.contains("  Work [UDP, SRTP off]: failed no answer from the server"))
        assertTrue(text, text.contains("02:02:03.004 WARN REGISTER timed out"))
        assertFalse("never a password", text.contains("hunter2"))
        assertTrue(DiagnosticsReport.make("a", "s", "e", "Info", null, emptyList(), emptyList(), 0).contains("Accounts:\n  none"))
    }

    @Test
    fun tlsTrustLineSaysCountAndFilePresenceButNoContents() {
        val on = org.dringg.app.core.presentation.TlsTrustSummary(true, 142, true, "system certificate authorities (file only)")
        assertEquals(
            "TLS: on (certificates verified); trust: system certificate authorities (file only); certificate authorities: 142; bundle file: present",
            on.text,
        )
        val off = org.dringg.app.core.presentation.TlsTrustSummary(false, 0, false, "none", "no system certificate authorities were found\n")
        assertEquals(
            "TLS: off; trust: none; certificate authorities: 0; bundle file: missing; reason: no system certificate authorities were found",
            off.text,
        )
        val report = DiagnosticsReport.make("a", "s", "e", "Info", null, emptyList(), emptyList(), 0, on)
        assertTrue(report, report.contains("Network: unknown\nTLS: on (certificates verified)"))
        assertFalse(report.contains("BEGIN CERTIFICATE"))
    }
}
