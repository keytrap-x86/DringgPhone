package org.dringg.phone.ui.theme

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
import androidx.compose.runtime.remember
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
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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

// The Dringg identity (docs/design/tokens.json + docs/specifications/ui-design-system.md): every colour, radius and type
// size comes from core-logic's generated design tokens. No Material default palette and no dynamic colour (spec 13:
// Material You may only ever be an optional theme, never the default).

/** Which token column is in use (light or dark). */
val LocalTokenScheme = staticCompositionLocalOf { TokenScheme.Light }

/** A token's colour in the current scheme. */
@Composable
@ReadOnlyComposable
fun ColorToken.color(): Color = Color(0xFF000000L or value(LocalTokenScheme.current).toLong())

/** The opaque pill tint of a state colour in the current scheme (contrast-checked in core-logic tests). */
@Composable
@ReadOnlyComposable
fun ColorToken.pillTint(): Color = Color(0xFF000000L or Colors.tint(this, LocalTokenScheme.current).toLong())

/** Text/icon colour on a filled state-ok (Answer, Call) button. */
@Composable
@ReadOnlyComposable
fun onStateOk(): Color = if (LocalTokenScheme.current == TokenScheme.Light) Color.White else Color(0xFF06210F)

private fun c(token: ColorToken, scheme: TokenScheme) = Color(0xFF000000L or token.value(scheme).toLong())

fun colorSchemeFor(scheme: TokenScheme): ColorScheme {
    fun t(token: ColorToken) = c(token, scheme)
    val base = if (scheme == TokenScheme.Light) lightColorScheme() else darkColorScheme()
    return base.copy(
        primary = t(Colors.ACCENT),
        onPrimary = t(Colors.ON_ACCENT),
        primaryContainer = t(Colors.ACCENT_SUBTLE),
        onPrimaryContainer = t(Colors.TEXT),
        inversePrimary = t(Colors.ACCENT),
        secondary = t(Colors.ACCENT),
        onSecondary = t(Colors.ON_ACCENT),
        secondaryContainer = t(Colors.ACCENT_SUBTLE),
        onSecondaryContainer = t(Colors.TEXT),
        tertiary = t(Colors.STATE_OK),
        onTertiary = if (scheme == TokenScheme.Light) Color.White else Color(0xFF06210F),
        background = t(Colors.BG),
        onBackground = t(Colors.TEXT),
        surface = t(Colors.SURFACE),
        onSurface = t(Colors.TEXT),
        surfaceVariant = t(Colors.SURFACE_SUNKEN),
        onSurfaceVariant = t(Colors.TEXT_SECONDARY),
        surfaceTint = t(Colors.SURFACE),
        surfaceBright = t(Colors.SURFACE_RAISED),
        surfaceDim = t(Colors.SURFACE_SUNKEN),
        surfaceContainerLowest = t(Colors.SURFACE),
        surfaceContainerLow = t(Colors.SURFACE),
        surfaceContainer = t(Colors.SURFACE),
        surfaceContainerHigh = t(Colors.SURFACE_RAISED),
        surfaceContainerHighest = t(Colors.SURFACE_SUNKEN),
        outline = t(Colors.BORDER_STRONG),
        outlineVariant = t(Colors.BORDER_SUBTLE),
        error = t(Colors.STATE_ERROR),
        onError = t(Colors.ON_DESTRUCTIVE),
        errorContainer = Color(0xFF000000L or Colors.tint(Colors.STATE_ERROR, scheme).toLong()),
        onErrorContainer = t(Colors.STATE_ERROR),
        scrim = Color(0x99000000),
    )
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

/** Mobile type scale (spec 3) on the Material roles the spec names for Android. */
val DringgTypography: Typography = Typography().run {
    copy(
        displaySmall = MobileTypography.DISPLAY.toText(),
        displayMedium = MobileTypography.DISPLAY.toText(),
        headlineSmall = MobileTypography.HEADING.toText(),
        headlineMedium = MobileTypography.HEADING.toText(),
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

val DringgShapes = Shapes(
    extraSmall = RoundedCornerShape(Radius.SM.dp),
    small = RoundedCornerShape(Radius.MD.dp),
    medium = RoundedCornerShape(Radius.LG.dp),
    large = RoundedCornerShape(Radius.XL.dp),
    extraLarge = RoundedCornerShape(Radius.XL.dp),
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

@Composable
fun DringgTheme(appearance: AppearanceMode = AppearanceMode.System, content: @Composable () -> Unit) {
    val dark = when (appearance) {
        AppearanceMode.System -> isSystemInDarkTheme()
        AppearanceMode.Light -> false
        AppearanceMode.Dark -> true
    }
    val scheme = if (dark) TokenScheme.Dark else TokenScheme.Light
    val focusIndication = remember(scheme) { DringgFocusIndication(c(Colors.FOCUS, scheme)) }
    CompositionLocalProvider(LocalTokenScheme provides scheme) {
        MaterialTheme(colorScheme = colorSchemeFor(scheme), typography = DringgTypography, shapes = DringgShapes) {
            CompositionLocalProvider(LocalIndication provides focusIndication, content = content)
        }
    }
}
