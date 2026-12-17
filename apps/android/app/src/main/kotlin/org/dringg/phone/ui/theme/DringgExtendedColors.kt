package org.dringg.phone.ui.theme

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.ColorToken
import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.ContactAvailability

/**
 * Compact semantic color extension layered beside Material 3's [androidx.compose.material3.ColorScheme].
 * Every foreground/background pair meets WCAG AA (>= 4.5:1 text, >= 3.0:1 icons & boundaries) in Light,
 * Dark, High-Contrast, and on the always-dark In-Call stage.
 */
@Immutable
data class DringgExtendedColors(
    val isDark: Boolean,
    val isHighContrast: Boolean,
    val inkTertiary: Color,
    val callGreen: Color,
    val onCallGreen: Color,
    val endRed: Color,
    val onEndRed: Color,
    val statusOk: Color,
    val statusOkContainer: Color,
    val statusWarn: Color,
    val statusWarnContainer: Color,
    val statusError: Color,
    val statusErrorContainer: Color,
    val statusInfo: Color,
    val statusInfoContainer: Color,
    val statusNeutral: Color,
    val statusNeutralContainer: Color,
    val cardBorderWidth: Dp,
    val stage: CallStageColors,
)

/** Always-dark In-Call stage tokens (with opaque high-contrast fallback when system contrast >= 0.5). */
@Immutable
data class CallStageColors(
    val stageTop: Color,
    val stageMid: Color,
    val stageBottom: Color,
    val useAura: Boolean,
    val surfaceFill: Color,
    val surfaceFillPressed: Color,
    val surfaceBorder: Color,
    val borderWidth: Dp,
    val selectedFill: Color,
    val selectedInk: Color,
    val cardFill: Color,
    val cardBorder: Color,
    val inkPrimary: Color,
    val inkSecondary: Color,
    val inkCaption: Color,
    val callGreen: Color,
    val onCallGreen: Color,
    val endRed: Color,
    val onEndRed: Color,
    val okAccent: Color,
    val okContainer: Color,
    val warnAccent: Color,
    val warnContainer: Color,
    val errorAccent: Color,
    val errorContainer: Color,
    val infoAccent: Color,
    val infoContainer: Color,
    val neutralAccent: Color,
    val neutralContainer: Color,
    val disabledFill: Color,
    val disabledInk: Color,
)

val StandardCallStageColors = CallStageColors(
    stageTop = Color(0xFF0B0F1A),
    stageMid = Color(0xFF111827),
    stageBottom = Color(0xFF070A12),
    useAura = true,
    surfaceFill = Color.White.copy(alpha = 0.14f),
    surfaceFillPressed = Color.White.copy(alpha = 0.28f),
    surfaceBorder = Color.White.copy(alpha = 0.24f),
    borderWidth = 0.5.dp,
    selectedFill = Color.White,
    selectedInk = Color(0xFF0B0E14),
    cardFill = Color.White.copy(alpha = 0.11f),
    cardBorder = Color.White.copy(alpha = 0.20f),
    inkPrimary = Color.White,
    inkSecondary = Color(0xFFD0D7E3),
    inkCaption = Color(0xFFE5EAF2),
    callGreen = Color(0xFF16803C), // 5.02:1 with white
    onCallGreen = Color.White,
    endRed = Color(0xFFC82820), // 5.55:1 with white
    onEndRed = Color.White,
    okAccent = Color(0xFF7CE89E),
    okContainer = Color(0xFF123320),
    warnAccent = Color(0xFFFFCC66),
    warnContainer = Color(0xFF3A280A),
    errorAccent = Color(0xFFFF9B94),
    errorContainer = Color(0xFF421614),
    infoAccent = Color(0xFF9AC0FF),
    infoContainer = Color(0xFF15284A),
    neutralAccent = Color(0xFFC8D0DC),
    neutralContainer = Color(0xFF232A38),
    disabledFill = Color.White.copy(alpha = 0.08f),
    disabledInk = Color(0xFF9BA3B2),
)

val HighContrastCallStageColors = CallStageColors(
    stageTop = Color(0xFF06080D),
    stageMid = Color(0xFF06080D),
    stageBottom = Color(0xFF06080D),
    useAura = false,
    surfaceFill = Color(0xFF1E2534),
    surfaceFillPressed = Color(0xFF2E384D),
    surfaceBorder = Color(0xFF9BA6BA),
    borderWidth = 1.dp,
    selectedFill = Color.White,
    selectedInk = Color(0xFF000000),
    cardFill = Color(0xFF151A24),
    cardBorder = Color(0xFF9BA6BA),
    inkPrimary = Color.White,
    inkSecondary = Color(0xFFE2E8F0),
    inkCaption = Color(0xFFF1F5F9),
    callGreen = Color(0xFF30D158), // 8.43:1 with #06210F
    onCallGreen = Color(0xFF06210F),
    endRed = Color(0xFFFF6961), // 6.95:1 with #240403
    onEndRed = Color(0xFF240403),
    okAccent = Color(0xFF8EF0AE),
    okContainer = Color(0xFF0C2918),
    warnAccent = Color(0xFFFFD67A),
    warnContainer = Color(0xFF332106),
    errorAccent = Color(0xFFFFB4AE),
    errorContainer = Color(0xFF3B100E),
    infoAccent = Color(0xFFB5D0FF),
    infoContainer = Color(0xFF0E2142),
    neutralAccent = Color(0xFFE2E8F0),
    neutralContainer = Color(0xFF1D2330),
    disabledFill = Color(0xFF141822),
    disabledInk = Color(0xFFA8B1C2),
)

val LightDringgExtendedColors = DringgExtendedColors(
    isDark = false,
    isHighContrast = false,
    inkTertiary = Color(0xFF555E6D), // 6.5:1 on white, 6.0:1 on #F6F7FA
    callGreen = Color(0xFF16803C), // 5.02:1 with white
    onCallGreen = Color.White,
    endRed = Color(0xFFC82820), // 5.55:1 with white
    onEndRed = Color.White,
    statusOk = Color(0xFF156E3A), // 6.07:1 on white, 5.26:1 on #E6F5EC
    statusOkContainer = Color(0xFFE6F5EC),
    statusWarn = Color(0xFF8A4B00), // 7.0:1 on white, 6.3:1 on #FEF3E2
    statusWarnContainer = Color(0xFFFEF3E2),
    statusError = Color(0xFFB91C1C), // 6.1:1 on white, 5.2:1 on #FDE8E8
    statusErrorContainer = Color(0xFFFDE8E8),
    statusInfo = Color(0xFF013DC4), // 9.5:1 on white, 8.3:1 on #E8F0FF
    statusInfoContainer = Color(0xFFE8F0FF),
    statusNeutral = Color(0xFF4A5260), // 7.95:1 on white, 6.9:1 on #ECEEF3
    statusNeutralContainer = Color(0xFFECEEF3),
    cardBorderWidth = 0.dp,
    stage = StandardCallStageColors,
)

val DarkDringgExtendedColors = DringgExtendedColors(
    isDark = true,
    isHighContrast = false,
    inkTertiary = Color(0xFF9DA5B4), // 7.7:1 on #0E1015, 7.1:1 on #151820
    callGreen = Color(0xFF16803C), // 5.02:1 with white
    onCallGreen = Color.White,
    endRed = Color(0xFFC82820), // 5.55:1 with white
    onEndRed = Color.White,
    statusOk = Color(0xFF7CE89E), // 11.9:1 on #151820, 9.1:1 on #133320
    statusOkContainer = Color(0xFF133320),
    statusWarn = Color(0xFFFFCC66), // 11.7:1 on #151820, 9.3:1 on #38280B
    statusWarnContainer = Color(0xFF38280B),
    statusError = Color(0xFFFF8A80), // 7.1:1 on #151820, 6.5:1 on #3D1414
    statusErrorContainer = Color(0xFF3D1414),
    statusInfo = Color(0xFF8DB4FF), // 9.0:1 on #151820, 7.2:1 on #162544
    statusInfoContainer = Color(0xFF162544),
    statusNeutral = Color(0xFFB3BAC7), // 9.0:1 on #151820, 7.2:1 on #262B36
    statusNeutralContainer = Color(0xFF262B36),
    cardBorderWidth = 0.dp,
    stage = StandardCallStageColors,
)

val HighContrastLightDringgExtendedColors = LightDringgExtendedColors.copy(
    isHighContrast = true,
    inkTertiary = Color(0xFF374151),
    callGreen = Color(0xFF0F6B31),
    onCallGreen = Color.White,
    endRed = Color(0xFFA61B14),
    onEndRed = Color.White,
    statusOk = Color(0xFF0D592B),
    statusWarn = Color(0xFF713B00),
    statusError = Color(0xFF991414),
    statusInfo = Color(0xFF002B8F),
    statusNeutral = Color(0xFF2E3440),
    cardBorderWidth = 1.dp,
    stage = HighContrastCallStageColors,
)

val HighContrastDarkDringgExtendedColors = DarkDringgExtendedColors.copy(
    isHighContrast = true,
    inkTertiary = Color(0xFFC2CAD6),
    callGreen = Color(0xFF30D158),
    onCallGreen = Color(0xFF06210F),
    endRed = Color(0xFFFF6961),
    onEndRed = Color(0xFF240403),
    statusOk = Color(0xFF8EF0AE),
    statusWarn = Color(0xFFFFD67A),
    statusError = Color(0xFFFFB4AE),
    statusInfo = Color(0xFFB5D0FF),
    statusNeutral = Color(0xFFD8DEE9),
    cardBorderWidth = 1.dp,
    stage = HighContrastCallStageColors,
)

val LocalDringgExtendedColors = staticCompositionLocalOf { LightDringgExtendedColors }
val LocalReducedMotion = staticCompositionLocalOf { false }
val LocalHighContrast = staticCompositionLocalOf { false }

/** Monogram fills tuned for >= 5.2:1 contrast with white initials. */
private val MonogramPalette = listOf(
    Color(0xFF1D63B8), // Cobalt
    Color(0xFF0F766E), // Teal
    Color(0xFF4338CA), // Indigo
    Color(0xFF16794B), // Emerald
    Color(0xFFB44B27), // Terracotta
    Color(0xFF7E3AF2), // Plum
)
private val MissedMonogramColor = Color(0xFFC82820)

fun monogramColorFor(seed: String, missed: Boolean = false): Color {
    if (missed) return MissedMonogramColor
    val trimmed = seed.trim()
    if (trimmed.isEmpty()) return MonogramPalette[0]
    var hash = 5381L
    for (byte in trimmed.encodeToByteArray()) {
        hash = ((hash shl 5) + hash) + (byte.toInt() and 0xFF)
    }
    val idx = ((hash % MonogramPalette.size) + MonogramPalette.size) % MonogramPalette.size
    return MonogramPalette[idx.toInt()]
}

fun secondaryAuraColorFor(seed: String): Color {
    val primary = monogramColorFor(seed, missed = false)
    val idx = MonogramPalette.indexOf(primary).coerceAtLeast(0)
    return MonogramPalette[(idx + 2) % MonogramPalette.size]
}

/** Unified semantic colour for contact availability (shared by both avatar badge dot and text label). */
fun availabilityColorFor(availability: ContactAvailability, extended: DringgExtendedColors): Color = when (availability) {
    ContactAvailability.Available -> extended.statusOk
    ContactAvailability.Busy, ContactAvailability.Ringing, ContactAvailability.InCall -> extended.statusError
    ContactAvailability.Away -> extended.statusWarn
    ContactAvailability.Offline -> extended.statusNeutral
    ContactAvailability.Unknown -> extended.inkTertiary
}

/** Avatar overlay dot colour (hidden when availability is Unknown). */
fun availabilityDotColorFor(availability: ContactAvailability, extended: DringgExtendedColors): Color? =
    if (availability == ContactAvailability.Unknown) null else availabilityColorFor(availability, extended)

/** Maps a core-logic semantic [ColorToken] onto unified M3 extended `(foreground, container)` pairs. */
fun stateColorsFor(
    token: ColorToken,
    extended: DringgExtendedColors,
    darkStage: Boolean = false,
): Pair<Color, Color> {
    if (darkStage) {
        val s = extended.stage
        return when (token) {
            Colors.STATE_OK -> s.okAccent to s.okContainer
            Colors.STATE_WARN -> s.warnAccent to s.warnContainer
            Colors.STATE_ERROR, Colors.DESTRUCTIVE -> s.errorAccent to s.errorContainer
            Colors.STATE_INCOMING, Colors.ACCENT -> s.infoAccent to s.infoContainer
            else -> s.neutralAccent to s.neutralContainer
        }
    }
    return when (token) {
        Colors.STATE_OK -> extended.statusOk to extended.statusOkContainer
        Colors.STATE_WARN -> extended.statusWarn to extended.statusWarnContainer
        Colors.STATE_ERROR, Colors.DESTRUCTIVE -> extended.statusError to extended.statusErrorContainer
        Colors.STATE_INCOMING, Colors.ACCENT -> extended.statusInfo to extended.statusInfoContainer
        else -> extended.statusNeutral to extended.statusNeutralContainer
    }
}
