package org.dringg.phone.ui.theme

import android.app.UiModeManager
import android.content.Context
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.IndicationNodeFactory
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.interaction.FocusInteraction
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.Stroke as StrokeStyle
import androidx.compose.ui.node.DelegatableNode
import androidx.compose.ui.node.DelegatingNode
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.LifecycleResumeEffect
import kotlinx.coroutines.launch
import org.dringg.app.core.design.ColorToken
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileTypography
import org.dringg.app.core.design.Radius
import org.dringg.app.core.design.Stroke
import org.dringg.app.core.design.TypeStyle
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.design.ColorScheme as TokenScheme
import org.dringg.app.core.design.FontWeight as TokenWeight

/** Which token column is in use (light or dark). */
val LocalTokenScheme = staticCompositionLocalOf { TokenScheme.Light }

/** A token's colour in the current scheme (kept for core-logic & UI test interop). */
@Composable
@ReadOnlyComposable
fun ColorToken.color(): Color = Color(0xFF000000L or value(LocalTokenScheme.current).toLong())

/** The opaque pill tint of a state colour in the current scheme (contrast-checked in core-logic tests). */
@Composable
@ReadOnlyComposable
fun ColorToken.pillTint(): Color = Color(0xFF000000L or Colors.tint(this, LocalTokenScheme.current).toLong())

/** Text/icon colour on a filled state-ok button (delegates to unified extended colors). */
@Composable
@ReadOnlyComposable
fun onStateOk(): Color = LocalDringgExtendedColors.current.onCallGreen

private fun c(token: ColorToken, scheme: TokenScheme) = Color(0xFF000000L or token.value(scheme).toLong())

fun extendedColorsFor(scheme: TokenScheme, highContrast: Boolean = false): DringgExtendedColors = when {
    scheme == TokenScheme.Dark && highContrast -> HighContrastDarkDringgExtendedColors
    scheme == TokenScheme.Dark -> DarkDringgExtendedColors
    highContrast -> HighContrastLightDringgExtendedColors
    else -> LightDringgExtendedColors
}

fun colorSchemeFor(scheme: TokenScheme, highContrast: Boolean = false): ColorScheme {
    val ext = extendedColorsFor(scheme, highContrast)
    return if (scheme == TokenScheme.Light) {
        lightColorScheme(
            primary = if (highContrast) Color(0xFF002B8F) else Color(0xFF013DC4), // 9.52:1 with white
            onPrimary = Color.White,
            primaryContainer = if (highContrast) Color(0xFFD0DEFF) else Color(0xFFDDE7FF),
            onPrimaryContainer = Color(0xFF001A5C),
            inversePrimary = Color(0xFF8DB4FF),
            secondary = if (highContrast) Color(0xFF002B8F) else Color(0xFF013DC4),
            onSecondary = Color.White,
            secondaryContainer = if (highContrast) Color(0xFFD0DEFF) else Color(0xFFDCE6FF),
            onSecondaryContainer = Color(0xFF001C57),
            tertiary = ext.callGreen,
            onTertiary = ext.onCallGreen,
            tertiaryContainer = ext.statusOkContainer,
            onTertiaryContainer = Color(0xFF06210F),
            background = if (highContrast) Color(0xFFFFFFFF) else Color(0xFFF6F7FA),
            onBackground = if (highContrast) Color(0xFF000000) else Color(0xFF11141A),
            surface = if (highContrast) Color(0xFFFFFFFF) else Color(0xFFF6F7FA),
            onSurface = if (highContrast) Color(0xFF000000) else Color(0xFF11141A),
            surfaceVariant = Color(0xFFE4E7EF),
            onSurfaceVariant = if (highContrast) Color(0xFF2E3440) else Color(0xFF4A5260), // 7.95:1 on white
            surfaceTint = if (highContrast) Color(0xFF002B8F) else Color(0xFF013DC4),
            inverseSurface = Color(0xFF1E222B),
            inverseOnSurface = Color(0xFFF2F4F8),
            surfaceBright = Color(0xFFFFFFFF),
            surfaceDim = Color(0xFFDCE0EA),
            surfaceContainerLowest = Color(0xFFFFFFFF),
            surfaceContainerLow = Color(0xFFFFFFFF),
            surfaceContainer = Color(0xFFEEF0F5),
            surfaceContainerHigh = Color(0xFFE4E7EF),
            surfaceContainerHighest = Color(0xFFD6DBE6),
            outline = if (highContrast) Color(0xFF374151) else Color(0xFF6B7280), // 4.88:1 on white, 4.56:1 on #F6F7FA
            outlineVariant = if (highContrast) Color(0xFF6B7280) else Color(0xFFD8DDE6),
            error = ext.endRed, // 5.55:1 with white & 5.18:1 on #F6F7FA
            onError = ext.onEndRed,
            errorContainer = ext.statusErrorContainer,
            onErrorContainer = Color(0xFF7A100B),
            scrim = Color(0x99000000),
        )
    } else {
        darkColorScheme(
            primary = if (highContrast) Color(0xFFA8C7FF) else Color(0xFF8DB4FF), // 8.24:1 with #0A193D
            onPrimary = if (highContrast) Color(0xFF001033) else Color(0xFF0A193D),
            primaryContainer = Color(0xFF1A3263),
            onPrimaryContainer = Color(0xFFDCE7FF),
            inversePrimary = Color(0xFF013DC4),
            secondary = if (highContrast) Color(0xFFA8C7FF) else Color(0xFF8DB4FF),
            onSecondary = if (highContrast) Color(0xFF001033) else Color(0xFF0A193D),
            secondaryContainer = Color(0xFF1E2F54),
            onSecondaryContainer = Color(0xFFDCE7FF),
            tertiary = ext.callGreen,
            onTertiary = ext.onCallGreen,
            tertiaryContainer = ext.statusOkContainer,
            onTertiaryContainer = ext.statusOk,
            background = if (highContrast) Color(0xFF000000) else Color(0xFF0E1015),
            onBackground = if (highContrast) Color(0xFFFFFFFF) else Color(0xFFF3F5F9),
            surface = if (highContrast) Color(0xFF000000) else Color(0xFF0E1015),
            onSurface = if (highContrast) Color(0xFFFFFFFF) else Color(0xFFF3F5F9),
            surfaceVariant = Color(0xFF242936),
            onSurfaceVariant = if (highContrast) Color(0xFFD8DEE9) else Color(0xFFB3BAC7), // 9.0:1 on #151820
            surfaceTint = if (highContrast) Color(0xFFA8C7FF) else Color(0xFF8DB4FF),
            inverseSurface = Color(0xFFF2F4F8),
            inverseOnSurface = Color(0xFF1A1D24),
            surfaceBright = Color(0xFF33394A),
            surfaceDim = Color(0xFF0B0D11),
            surfaceContainerLowest = Color(0xFF090B0F),
            surfaceContainerLow = if (highContrast) Color(0xFF12141A) else Color(0xFF151820),
            surfaceContainer = Color(0xFF1B1F29),
            surfaceContainerHigh = Color(0xFF242936),
            surfaceContainerHighest = Color(0xFF313747),
            outline = if (highContrast) Color(0xFFB0B8C7) else Color(0xFF8B93A3), // 5.75:1 on #151820
            outlineVariant = if (highContrast) Color(0xFF7A8394) else Color(0xFF2D3340),
            error = ext.statusError, // #FF8A80: 7.1:1 on #151820 for M3 error text & outlines
            onError = Color(0xFF3B0604), // 7.1:1 on #FF8A80
            errorContainer = ext.statusErrorContainer,
            onErrorContainer = Color(0xFFFFDAD6),
            scrim = Color(0xB3000000),
        )
    }
}

private fun TypeStyle.toText(): TextStyle = TextStyle(
    fontFamily = FontFamily.Default,
    fontSize = size.sp,
    lineHeight = lineHeight.sp,
    fontWeight = when (weight) {
        TokenWeight.Regular -> FontWeight.Normal
        TokenWeight.Medium -> FontWeight.Medium
        TokenWeight.Semibold -> FontWeight.SemiBold
    },
    fontFeatureSettings = if (tabularFigures) "tnum" else null,
)

/** Mobile type scale mapped cleanly onto Material 3 roles including headlineLarge. */
val DringgTypography: Typography = Typography().run {
    copy(
        displaySmall = MobileTypography.DISPLAY.toText(),
        displayMedium = MobileTypography.DISPLAY.toText(),
        headlineLarge = MobileTypography.HEADING.toText().copy(fontSize = 28.sp, lineHeight = 34.sp),
        headlineMedium = MobileTypography.HEADING.toText(),
        headlineSmall = MobileTypography.HEADING.toText(),
        titleLarge = MobileTypography.HEADING.toText(),
        titleMedium = MobileTypography.TITLE.toText(),
        titleSmall = MobileTypography.LABEL.toText().copy(fontWeight = FontWeight.SemiBold),
        bodyLarge = MobileTypography.BODY.toText(),
        bodyMedium = MobileTypography.BODY.toText().copy(fontSize = 14.sp, lineHeight = 20.sp),
        bodySmall = MobileTypography.CAPTION.toText(),
        labelLarge = MobileTypography.LABEL.toText().copy(fontSize = 14.sp, lineHeight = 20.sp),
        labelMedium = MobileTypography.LABEL.toText(),
        labelSmall = MobileTypography.CAPTION.toText().copy(fontWeight = FontWeight.Medium),
    )
}

/** Tabular figures for timers, the dial entry and ids. */
val TabularDisplay: TextStyle = MobileTypography.DISPLAY.toText()

/** Material 3 shape scale. */
val DringgShapes = Shapes(
    extraSmall = RoundedCornerShape(4.dp),
    small = RoundedCornerShape(8.dp),
    medium = RoundedCornerShape(12.dp),
    large = RoundedCornerShape(16.dp),
    extraLarge = RoundedCornerShape(24.dp),
)

/**
 * Theme-level [IndicationNodeFactory] that delegates touch ripples to Material 3's [ripple] and draws a
 * high-contrast [Stroke.FOCUS_WIDTH] (2 dp) ring in [Colors.FOCUS] when hardware-keyboard / switch focus is active.
 */
class DringgFocusIndication(
    val focusColor: Color,
    private val rippleIndication: IndicationNodeFactory = ripple(),
) : IndicationNodeFactory {
    override fun create(interactionSource: InteractionSource): DelegatableNode =
        DringgFocusIndicationNode(interactionSource, focusColor, rippleIndication)

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is DringgFocusIndication) return false
        return focusColor == other.focusColor && rippleIndication == other.rippleIndication
    }

    override fun hashCode(): Int = 31 * focusColor.hashCode() + rippleIndication.hashCode()
}

private class DringgFocusIndicationNode(
    private val interactionSource: InteractionSource,
    private val focusColor: Color,
    rippleIndication: IndicationNodeFactory,
) : DelegatingNode(), DrawModifierNode {
    private var isFocused = false

    init {
        delegate(rippleIndication.create(interactionSource))
    }

    override fun onAttach() {
        coroutineScope.launch {
            var focusCount = 0
            interactionSource.interactions.collect { interaction ->
                when (interaction) {
                    is FocusInteraction.Focus -> focusCount++
                    is FocusInteraction.Unfocus -> focusCount = (focusCount - 1).coerceAtLeast(0)
                }
                val focused = focusCount > 0
                if (isFocused != focused) {
                    isFocused = focused
                    invalidateDraw()
                }
            }
        }
    }

    override fun onDetach() {
        isFocused = false
    }

    override fun ContentDrawScope.draw() {
        drawContent()
        if (isFocused) {
            val strokeWidth = Stroke.FOCUS_WIDTH.dp.toPx()
            if (size.width > strokeWidth && size.height > strokeWidth) {
                val halfStroke = strokeWidth / 2f
                val minDim = minOf(size.width, size.height)
                val radius = if (minDim <= 96.dp.toPx()) {
                    (minDim - strokeWidth) / 2f
                } else {
                    Radius.MD.dp.toPx()
                }
                drawRoundRect(
                    color = focusColor,
                    topLeft = Offset(halfStroke, halfStroke),
                    size = Size(size.width - strokeWidth, size.height - strokeWidth),
                    cornerRadius = CornerRadius(radius, radius),
                    style = StrokeStyle(width = strokeWidth),
                )
            }
        }
    }
}

private fun readReducedMotion(context: Context): Boolean = runCatching {
    Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f
}.getOrDefault(false)

private fun readHighContrast(context: Context): Boolean {
    if (Build.VERSION.SDK_INT < 34) return false
    return runCatching {
        val mgr = context.getSystemService(UiModeManager::class.java)
        mgr != null && mgr.contrast >= 0.5f
    }.getOrDefault(false)
}

@Composable
fun DringgTheme(appearance: AppearanceMode = AppearanceMode.System, content: @Composable () -> Unit) {
    val context = LocalContext.current
    var reducedMotion by remember(context) { mutableStateOf(readReducedMotion(context)) }
    var highContrast by remember(context) { mutableStateOf(readHighContrast(context)) }
    LifecycleResumeEffect(context) {
        reducedMotion = readReducedMotion(context)
        highContrast = readHighContrast(context)
        onPauseOrDispose { }
    }
    val dark = when (appearance) {
        AppearanceMode.System -> isSystemInDarkTheme()
        AppearanceMode.Light -> false
        AppearanceMode.Dark -> true
    }
    val scheme = if (dark) TokenScheme.Dark else TokenScheme.Light
    val extended = extendedColorsFor(scheme, highContrast)
    val colorScheme = remember(scheme, highContrast) { colorSchemeFor(scheme, highContrast) }
    val focusIndication = remember(scheme) { DringgFocusIndication(c(Colors.FOCUS, scheme)) }
    CompositionLocalProvider(
        LocalTokenScheme provides scheme,
        LocalDringgExtendedColors provides extended,
        LocalReducedMotion provides reducedMotion,
        LocalHighContrast provides highContrast,
    ) {
        MaterialTheme(colorScheme = colorScheme, typography = DringgTypography, shapes = DringgShapes) {
            CompositionLocalProvider(LocalIndication provides focusIndication, content = content)
        }
    }
}
