package org.dringg.phone.ui.components

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.scale
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawOutline
import androidx.compose.ui.graphics.drawscope.Stroke as StrokeStyle
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.error
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.design.MotionTokens
import org.dringg.app.core.design.Radius
import org.dringg.app.core.design.Stroke
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.NoticeKind
import org.dringg.app.core.presentation.RegistrationNotice
import org.dringg.app.core.presentation.StateIcon
import org.dringg.app.core.presentation.StatePresentation
import org.dringg.phone.R
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import org.dringg.phone.ui.theme.LocalReducedMotion
import org.dringg.phone.ui.theme.color
import org.dringg.phone.ui.theme.monogramColorFor
import org.dringg.phone.ui.theme.secondaryAuraColorFor
import org.dringg.phone.ui.theme.stateColorsFor

/** True when the user asked Android to remove animations (hoisted once in [org.dringg.phone.ui.theme.DringgTheme]). */
@Composable
@ReadOnlyComposable
fun reducedMotion(): Boolean = LocalReducedMotion.current

/**
 * Tinted state pill: icon (or spinner / ring pulse) and label text in the semantic colour on its tinted container;
 * never colour alone. Adapts automatically to the always-dark In-Call stage when [darkStage] is true.
 */
@Composable
fun StatePill(p: StatePresentation, modifier: Modifier = Modifier, darkStage: Boolean = false) {
    val extended = LocalDringgExtendedColors.current
    val (fg, bg) = stateColorsFor(p.color, extended, darkStage = darkStage)
    val description = if (p.detail != null) "${p.text}, ${p.detail}" else p.text
    val border = if (extended.isHighContrast) {
        BorderStroke(1.dp, fg.copy(alpha = 0.65f))
    } else if (darkStage) {
        BorderStroke(0.5.dp, extended.stage.surfaceBorder)
    } else null
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(Radius.PILL.dp))
            .background(bg)
            .then(if (border != null) Modifier.border(border, RoundedCornerShape(Radius.PILL.dp)) else Modifier)
            .heightIn(min = MobileSize.PILL_HEIGHT.dp)
            .padding(horizontal = 10.dp, vertical = 3.dp)
            .clearAndSetSemantics { contentDescription = description },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        when (val icon = p.icon) {
            StateIcon.Spinner ->
                if (reducedMotion()) Icon(DringgIcons.Info, null, Modifier.size(14.dp), tint = fg)
                else CircularProgressIndicator(Modifier.size(12.dp), color = fg, strokeWidth = 2.dp)
            is StateIcon.Static -> Icon(DringgIcons.forState(icon.icon), null, Modifier.size(14.dp), tint = fg)
            is StateIcon.Ringing -> {
                val alpha = if (reducedMotion()) 1f else {
                    val t = rememberInfiniteTransition(label = "ring")
                    val a by t.animateFloat(
                        initialValue = 1f,
                        targetValue = MotionTokens.RING_MIN_OPACITY,
                        animationSpec = infiniteRepeatable(tween(MotionTokens.RING_MILLISECONDS / 2, easing = FastOutSlowInEasing), RepeatMode.Reverse),
                        label = "ringAlpha",
                    )
                    a
                }
                Icon(DringgIcons.forState(icon.icon), null, Modifier.size(14.dp).alpha(alpha), tint = fg)
            }
        }
        Text(p.text, style = MaterialTheme.typography.labelMedium, color = fg, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/**
 * Always-dark ambient stage shared across all in-call screens in Light and Dark mode.
 * Uses [drawWithCache] so brushes are never reallocated per frame, and drops radial auras in high-contrast mode.
 */
@Composable
fun AmbientCallStageBackdrop(
    seed: String,
    modifier: Modifier = Modifier,
    content: @Composable BoxScope.() -> Unit,
) {
    val stage = LocalDringgExtendedColors.current.stage
    val primary = remember(seed) { monogramColorFor(seed) }
    val secondary = remember(seed) { secondaryAuraColorFor(seed) }
    Box(
        modifier = modifier.drawWithCache {
            if (!stage.useAura) {
                onDrawBehind { drawRect(color = stage.stageTop) }
            } else {
                val baseBrush = Brush.verticalGradient(
                    colors = listOf(stage.stageTop, stage.stageMid, stage.stageBottom),
                )
                val primaryBrush = Brush.radialGradient(
                    colors = listOf(primary.copy(alpha = 0.28f), Color.Transparent),
                    center = Offset(size.width * 0.32f, size.height * 0.20f),
                    radius = (size.maxDimension * 0.56f).coerceAtLeast(1f),
                )
                val secondaryBrush = Brush.radialGradient(
                    colors = listOf(secondary.copy(alpha = 0.22f), Color.Transparent),
                    center = Offset(size.width * 0.72f, size.height * 0.52f),
                    radius = (size.maxDimension * 0.52f).coerceAtLeast(1f),
                )
                onDrawBehind {
                    drawRect(brush = baseBrush)
                    drawRect(brush = primaryBrush)
                    drawRect(brush = secondaryBrush)
                }
            }
        },
        content = content,
    )
}

/**
 * Round monogram avatar: tinted 6-hue circle in lists (with optional live presence dot), or dark-stage
 * medallion with optional ringing halo on the always-dark In-Call stage.
 * Font size scales relative to the fixed circle diameter so initials never clip at 2.0x system font scale.
 */
@Composable
fun InitialsBadge(
    initials: String,
    modifier: Modifier = Modifier,
    size: Int = MobileSize.AVATAR.toInt(),
    colorSeed: String? = null,
    missed: Boolean = false,
    darkStage: Boolean = false,
    ringing: Boolean = false,
    presenceColor: Color? = null,
) {
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val dotRingColor = MaterialTheme.colorScheme.surfaceContainerLow
    val tintColor = remember(colorSeed, initials, missed) { monogramColorFor(colorSeed ?: initials, missed = missed) }
    val reduceMotion = reducedMotion()
    val haloFraction = if (darkStage && ringing && !reduceMotion) {
        val transition = rememberInfiniteTransition(label = "avatarHalo")
        val f by transition.animateFloat(
            initialValue = 0f,
            targetValue = 1f,
            animationSpec = infiniteRepeatable(tween(1600, easing = FastOutSlowInEasing), RepeatMode.Restart),
            label = "haloFraction",
        )
        f
    } else 0f
    val circleTextSize = with(LocalDensity.current) { (size * 0.38f).dp.toSp() }
    val circleFill = when {
        darkStage && extended.isHighContrast -> tintColor
        darkStage -> tintColor.copy(alpha = 0.28f)
        else -> tintColor
    }
    val circleBorder = when {
        darkStage && extended.isHighContrast -> Modifier.border(1.dp, Color.White, CircleShape)
        darkStage -> Modifier.border(1.dp, stage.surfaceBorder, CircleShape)
        else -> Modifier
    }
    Box(
        modifier = modifier.size(size.dp).clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        if (darkStage && ringing) {
            val scale = if (reduceMotion) 1.12f else 0.96f + 0.22f * haloFraction
            val alpha = if (reduceMotion) 0.45f else (1f - haloFraction) * 0.65f
            Box(
                Modifier
                    .size(size.dp)
                    .scale(scale)
                    .border(1.5.dp, Color.White.copy(alpha = alpha), CircleShape),
            )
        }
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier
                .size(size.dp)
                .clip(CircleShape)
                .background(circleFill)
                .then(circleBorder),
        ) {
            Text(
                initials,
                style = MaterialTheme.typography.titleMedium.copy(
                    fontSize = circleTextSize,
                    lineHeight = circleTextSize * 1.15f,
                    fontWeight = if (size >= 72) FontWeight.Medium else FontWeight.SemiBold,
                ),
                color = Color.White,
                maxLines = 1,
                softWrap = false,
            )
        }
        if (presenceColor != null) {
            val dotSize = (size * 0.30f).coerceAtLeast(10f).dp
            Box(
                Modifier
                    .align(Alignment.BottomEnd)
                    .offset(x = 1.dp, y = 1.dp)
                    .size(dotSize)
                    .clip(CircleShape)
                    .background(presenceColor)
                    .border(2.dp, dotRingColor, CircleShape),
            )
        }
    }
}

/** Marks a status container or text node as an accessibility live region (WCAG 4.1.3). */
fun Modifier.statusLiveRegion(
    mode: LiveRegionMode = LiveRegionMode.Polite,
    mergeDescendants: Boolean = false,
): Modifier = semantics(mergeDescendants = mergeDescendants) {
    liveRegion = mode
}

/** Status message text announced by TalkBack without moving focus (defaults to [LiveRegionMode.Polite]). */
@Composable
fun StatusText(
    text: String,
    modifier: Modifier = Modifier,
    style: TextStyle = LocalTextStyle.current,
    color: Color = Color.Unspecified,
    textAlign: TextAlign? = null,
    liveRegionMode: LiveRegionMode = LiveRegionMode.Polite,
) {
    Text(
        text = text,
        style = style,
        color = color,
        textAlign = textAlign,
        modifier = modifier.statusLiveRegion(liveRegionMode),
    )
}

/** A notice line under a state (registration notice, audio notice): icon + text, tinted background, optional actions. */
@Composable
fun NoticeRow(
    text: String,
    isError: Boolean,
    modifier: Modifier = Modifier,
    detail: String? = null,
    technicalDetail: String? = null,
    darkStage: Boolean = false,
    actions: (@Composable RowScope.() -> Unit)? = null,
) {
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val (fgColor, bgColor) = stateColorsFor(if (isError) Colors.STATE_ERROR else Colors.STATE_WARN, extended, darkStage = darkStage)
    val detailColor = if (darkStage) stage.inkSecondary else MaterialTheme.colorScheme.onSurfaceVariant
    val border = when {
        darkStage -> BorderStroke(stage.borderWidth, if (isError) stage.errorAccent.copy(alpha = 0.65f) else stage.cardBorder)
        extended.cardBorderWidth > 0.dp -> BorderStroke(extended.cardBorderWidth, fgColor.copy(alpha = 0.65f))
        else -> null
    }
    val liveRegionMode = if (isError) LiveRegionMode.Assertive else LiveRegionMode.Polite
    var showTechnical by remember(technicalDetail) { mutableStateOf(false) }
    Surface(color = bgColor, shape = MaterialTheme.shapes.large, border = border, modifier = modifier) {
        Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp).statusLiveRegion(liveRegionMode, mergeDescendants = true)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(if (isError) DringgIcons.Warning else DringgIcons.Info, null, Modifier.size(18.dp), tint = fgColor)
                Spacer(Modifier.width(8.dp))
                Text(text, style = MaterialTheme.typography.bodyMedium, color = fgColor, modifier = Modifier.weight(1f))
            }
            if (detail != null) {
                Text(detail, style = MaterialTheme.typography.bodySmall, color = detailColor, modifier = Modifier.padding(start = 26.dp, top = 2.dp))
            }
            if (technicalDetail != null) {
                TextButton(
                    onClick = { showTechnical = !showTechnical },
                    colors = ButtonDefaults.textButtonColors(
                        contentColor = if (darkStage) Color.White else MaterialTheme.colorScheme.primary,
                    ),
                    modifier = Modifier.padding(start = 18.dp),
                ) {
                    Text(stringResource(R.string.technical_details))
                }
                if (showTechnical) {
                    Text(
                        technicalDetail,
                        style = MaterialTheme.typography.bodySmall,
                        color = detailColor,
                        modifier = Modifier.padding(start = 26.dp, bottom = 4.dp),
                    )
                }
            }
            if (actions != null) {
                Row(Modifier.padding(start = 18.dp), content = actions)
            }
        }
    }
}

/** The registration notice of an account with its actions (Edit, Try Again, Allow local network, Open system settings). */
@Composable
fun RegistrationNoticeRow(
    n: RegistrationNotice,
    onEdit: () -> Unit,
    onTryAgain: () -> Unit,
    modifier: Modifier = Modifier,
    onAllowLocalNetwork: () -> Unit = {},
    onOpenSettings: () -> Unit = {},
) {
    NoticeRow(
        n.text,
        isError = n.kind == NoticeKind.Rejected || n.kind == NoticeKind.LocalNetworkDenied,
        technicalDetail = n.technicalDetail,
        modifier = modifier,
        actions = if (n.actions.isNotEmpty()) {
            {
                for (a in n.actions) {
                    when (a) {
                        org.dringg.app.core.presentation.NoticeAction.Edit -> TextButton(onClick = onEdit) { Text(stringResource(R.string.action_edit)) }
                        org.dringg.app.core.presentation.NoticeAction.TryAgain -> TextButton(onClick = onTryAgain) { Text(stringResource(R.string.action_try_again)) }
                        org.dringg.app.core.presentation.NoticeAction.AllowLocalNetwork -> TextButton(onClick = onAllowLocalNetwork) { Text(stringResource(R.string.action_allow_local_network)) }
                        org.dringg.app.core.presentation.NoticeAction.OpenSettings -> TextButton(onClick = onOpenSettings) { Text(stringResource(R.string.action_open_system_settings)) }
                    }
                }
            }
        } else null,
    )
}

/** The global error banner (adapts to dark call stage when shown above it). */
@Composable
fun ErrorBanner(
    error: PresentableError,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    darkStage: Boolean = false,
) {
    NoticeRow(error.title, isError = true, detail = error.detail, darkStage = darkStage, modifier = modifier) {
        TextButton(
            onClick = onDismiss,
            colors = if (darkStage) ButtonDefaults.textButtonColors(contentColor = Color.White) else ButtonDefaults.textButtonColors(),
        ) {
            Text(stringResource(R.string.action_dismiss))
        }
    }
}

/** A section title (TalkBack heading). */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier.padding(top = 20.dp, bottom = 6.dp).semantics { heading() },
    )
}

/**
 * Draws a shape-aware [Stroke.FOCUS_WIDTH] (2 dp) focus ring in [Colors.FOCUS], offset outward by
 * [Stroke.FOCUS_OFFSET] (2 dp), so clipped circular and pill controls show an unclipped focus ring on keyboard focus.
 * When [darkStage] is true, always uses the high-contrast light-blue dark-stage focus ring (#6E9BFF).
 */
@Composable
fun Modifier.dringgFocusRing(shape: Shape, darkStage: Boolean = false): Modifier {
    var focused by remember { mutableStateOf(false) }
    val focusColor = if (darkStage) Color(0xFF000000L or Colors.FOCUS.dark.toLong()) else Colors.FOCUS.color()
    return this
        .onFocusChanged { focused = it.isFocused }
        .drawWithContent {
            drawContent()
            if (focused) {
                val strokeWidth = Stroke.FOCUS_WIDTH.dp.toPx()
                val offset = Stroke.FOCUS_OFFSET.dp.toPx()
                val expand = offset + strokeWidth / 2f
                val outlineSize = Size(size.width + expand * 2f, size.height + expand * 2f)
                val outline = shape.createOutline(outlineSize, layoutDirection, this)
                translate(left = -expand, top = -expand) {
                    drawOutline(
                        outline = outline,
                        color = focusColor,
                        style = StrokeStyle(width = strokeWidth),
                    )
                }
            }
        }
}

/** Shared circular 72 dp stage action button (Answer, Decline, Hang up) for CallsScreen and IncomingCallActivity. */
@Composable
fun CircularStageCallButton(
    icon: ImageVector,
    label: String,
    container: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val stage = LocalDringgExtendedColors.current.stage
    FilledIconButton(
        onClick = onClick,
        enabled = enabled,
        colors = IconButtonDefaults.filledIconButtonColors(
            containerColor = container,
            contentColor = contentColor,
            disabledContainerColor = stage.disabledFill,
            disabledContentColor = stage.disabledInk,
        ),
        modifier = modifier
            .size(72.dp)
            .dringgFocusRing(CircleShape, darkStage = true)
            .semantics { contentDescription = label },
    ) {
        Icon(icon, null, Modifier.size(30.dp))
    }
}

/**
 * A round in-call control with its label below (3 x 2 grid, at least 56 dp). `on` draws the toggled state; TalkBack
 * reads "Mute, on". Disabled controls never expose an accessibility click bypass; their hint moves into stateDescription.
 */
@Composable
fun CallControl(
    label: String,
    icon: ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    on: Boolean = false,
    darkStage: Boolean = false,
    stateText: String? = null,
    hint: String? = null,
) {
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val scheme = MaterialTheme.colorScheme
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && !reducedMotion()) 0.94f else 1f,
        animationSpec = spring(dampingRatio = 0.78f, stiffness = Spring.StiffnessMedium),
        label = "callControlScale",
    )
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = modifier.sizeIn(minWidth = 72.dp)) {
        val bg = when {
            darkStage && on -> stage.selectedFill
            darkStage -> stage.surfaceFill
            on -> scheme.primary
            else -> scheme.surfaceContainerHigh
        }
        val fg = when {
            darkStage && on -> stage.selectedInk
            darkStage && enabled -> stage.inkPrimary
            darkStage -> stage.disabledInk
            on -> scheme.onPrimary
            enabled -> scheme.onSurface
            else -> extended.inkTertiary
        }
        val disabledBg = if (darkStage) stage.disabledFill else scheme.surfaceContainerHighest.copy(alpha = 0.6f)
        val disabledFg = if (darkStage) stage.disabledInk else extended.inkTertiary
        val rimModifier = if (darkStage && !on) {
            Modifier.border(stage.borderWidth, stage.surfaceBorder, CircleShape)
        } else if (!darkStage && extended.cardBorderWidth > 0.dp && !on) {
            Modifier.border(extended.cardBorderWidth, scheme.outline, CircleShape)
        } else Modifier
        FilledIconButton(
            onClick = onClick,
            enabled = enabled,
            interactionSource = interaction,
            modifier = Modifier
                .size(64.dp)
                .scale(scale)
                .then(rimModifier)
                .dringgFocusRing(CircleShape, darkStage = darkStage)
                .semantics {
                    contentDescription = label
                    val combinedState = if (!enabled && hint != null) {
                        listOfNotNull(stateText, hint).joinToString(", ")
                    } else {
                        stateText
                    }
                    if (combinedState != null) this.stateDescription = combinedState
                    if (enabled && hint != null) this.onClick(label = hint) { onClick(); true }
                },
            colors = IconButtonDefaults.filledIconButtonColors(
                containerColor = bg,
                contentColor = fg,
                disabledContainerColor = disabledBg,
                disabledContentColor = disabledFg,
            ),
        ) {
            Icon(icon, null, Modifier.size(MobileSize.CALL_CONTROL_ICON.dp))
        }
        Text(
            label,
            style = MaterialTheme.typography.labelMedium,
            color = when {
                darkStage && enabled -> if (on) stage.inkPrimary else stage.inkCaption
                darkStage -> stage.disabledInk
                enabled -> scheme.onSurfaceVariant
                else -> extended.inkTertiary
            },
            textAlign = TextAlign.Center,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(top = 6.dp).clearAndSetSemantics { },
        )
    }
}

/** Pill-shaped filled button (call button 56 dp tall, banner Answer/Decline, form primary actions). */
@Composable
fun PillButton(
    text: String,
    onClick: () -> Unit,
    container: Color,
    content: Color,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    minHeight: Int = MobileSize.CALL_BUTTON_HEIGHT.toInt(),
    darkStage: Boolean = false,
) {
    val extended = LocalDringgExtendedColors.current
    val shape = RoundedCornerShape(Radius.PILL.dp)
    Button(
        onClick = onClick,
        enabled = enabled,
        shape = shape,
        colors = ButtonDefaults.buttonColors(
            containerColor = container,
            contentColor = content,
            disabledContainerColor = if (darkStage) extended.stage.disabledFill else MaterialTheme.colorScheme.surfaceContainerHighest,
            disabledContentColor = if (darkStage) extended.stage.disabledInk else extended.inkTertiary,
        ),
        modifier = modifier
            .heightIn(min = minHeight.dp)
            .dringgFocusRing(shape, darkStage = darkStage),
    ) {
        if (icon != null) {
            Icon(icon, null, Modifier.size(22.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(
            text,
            style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.SemiBold),
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** Label above a form control. */
@Composable
fun FieldLabel(text: String, modifier: Modifier = Modifier, topPadding: Dp = 16.dp) {
    Text(
        text,
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier.padding(top = topPadding, bottom = 6.dp),
    )
}

/** Inline validation error row below a form control (icon + text, never colour alone). */
@Composable
fun FieldError(text: String, modifier: Modifier = Modifier) {
    val errorColor = MaterialTheme.colorScheme.error
    Row(
        modifier.padding(top = 4.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(DringgIcons.Warning, null, Modifier.size(16.dp), tint = errorColor)
        Spacer(Modifier.width(4.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, color = errorColor)
    }
}

/** Root snackbar host state provided by [org.dringg.phone.ui.DringgApp] for non-modal 4-second confirmations. */
val LocalSnackbarHostState = compositionLocalOf<SnackbarHostState?> { null }

/**
 * Shared confirmation toast host: elevated rounded Material 3 surface with a green check icon and polite
 * live-region semantics for TalkBack.
 */
@Composable
fun DringgSnackbarHost(hostState: SnackbarHostState, modifier: Modifier = Modifier) {
    SnackbarHost(hostState = hostState, modifier = modifier) { data ->
        val scheme = MaterialTheme.colorScheme
        val extended = LocalDringgExtendedColors.current
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = MobileSize.GUTTER.dp, vertical = 12.dp),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                shape = RoundedCornerShape(Radius.PILL.dp),
                color = scheme.surfaceContainerHigh,
                border = BorderStroke(if (extended.isHighContrast) 1.dp else 0.5.dp, scheme.outlineVariant),
                shadowElevation = 6.dp,
                modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                ) {
                    Icon(
                        DringgIcons.CheckCircle,
                        contentDescription = null,
                        modifier = Modifier.size(MobileSize.ICON.dp),
                        tint = extended.statusOk,
                    )
                    Text(
                        text = data.visuals.message,
                        style = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.Medium),
                        color = scheme.onSurface,
                    )
                }
            }
        }
    }
}

/**
 * Responsive dial key whose minimum dimensions grow from measured text bounds so digits (and optional letters)
 * never clip at 200% font scale while preserving a >= 48 dp touch target (WCAG 2.2 F69 / F80).
 */
@Composable
fun AdaptiveDialKey(
    digit: Char,
    letters: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    minDiameter: Dp = MobileSize.DIAL_KEY.dp,
    maxWidth: Dp = Dp.Unspecified,
    digitStyle: TextStyle = MaterialTheme.typography.titleMedium,
    showLetters: Boolean = false,
    lettersStyle: TextStyle = MaterialTheme.typography.bodySmall,
    darkStage: Boolean = false,
) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val density = LocalDensity.current
    val textMeasurer = rememberTextMeasurer()
    val measured = remember(density, digitStyle, showLetters, lettersStyle) {
        val digitBounds = textMeasurer.measure("0", digitStyle).size
        val lettersBounds = if (showLetters) textMeasurer.measure("WXYZ", lettersStyle).size else null
        with(density) {
            val w = maxOf(
                digitBounds.width.toDp() + 20.dp,
                lettersBounds?.width?.toDp()?.plus(16.dp) ?: 0.dp,
            )
            val h = digitBounds.height.toDp() + (lettersBounds?.height?.toDp() ?: 0.dp) + 16.dp
            w to h
        }
    }
    val baseMin = maxOf(minDiameter, MobileSize.TOUCH_TARGET.dp)
    val desiredWidth = maxOf(baseMin, measured.first)
    val keyWidth = if (maxWidth != Dp.Unspecified) {
        minOf(maxWidth, desiredWidth).coerceAtLeast(MobileSize.TOUCH_TARGET.dp)
    } else {
        desiredWidth
    }
    val keyHeight = maxOf(baseMin, measured.second)
    val shape = RoundedCornerShape(50)
    OutlinedButton(
        onClick = onClick,
        shape = shape,
        border = when {
            darkStage -> BorderStroke(stage.borderWidth, stage.surfaceBorder)
            extended.cardBorderWidth > 0.dp -> BorderStroke(extended.cardBorderWidth, scheme.outline)
            else -> null
        },
        colors = ButtonDefaults.outlinedButtonColors(
            containerColor = if (darkStage) stage.surfaceFill else scheme.surfaceContainerHigh,
            contentColor = if (darkStage) stage.inkPrimary else scheme.onSurface,
        ),
        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
        modifier = modifier
            .widthIn(min = keyWidth)
            .heightIn(min = keyHeight)
            .dringgFocusRing(shape, darkStage = darkStage)
            .semantics { contentDescription = Dial.accessibilityLabel(digit, letters) },
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Text(digit.toString(), style = digitStyle)
            if (showLetters && letters.isNotEmpty()) {
                Text(
                    letters,
                    style = lettersStyle,
                    color = if (darkStage) stage.inkSecondary else scheme.onSurfaceVariant,
                )
            }
        }
    }
}

/**
 * Shared accessible form field wrapper: visible label, OutlinedTextField with contentDescription, required
 * indicator, invalid state and semantics error linkage, IME actions, plus optional inline error text.
 */
@Composable
fun FormField(
    label: String,
    value: String,
    problem: String?,
    tag: String,
    keyboard: KeyboardType = KeyboardType.Text,
    modifier: Modifier = Modifier,
    imeAction: ImeAction = ImeAction.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    required: Boolean = false,
    placeholder: String? = null,
    enabled: Boolean = true,
    singleLine: Boolean = true,
    minLines: Int = 1,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    trailingIcon: (@Composable () -> Unit)? = null,
    showInlineError: Boolean = true,
    labelTopPadding: Dp = 16.dp,
    onChange: (String) -> Unit,
) {
    val requiredWord = stringResource(R.string.field_required)
    val accessLabel = if (required && !label.contains(requiredWord, ignoreCase = true)) {
        "$label, $requiredWord"
    } else {
        label
    }
    FieldLabel(label, topPadding = labelTopPadding)
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        placeholder = placeholder?.let { { Text(it) } },
        enabled = enabled,
        singleLine = singleLine,
        minLines = minLines,
        maxLines = maxLines,
        isError = problem != null,
        visualTransformation = visualTransformation,
        keyboardOptions = KeyboardOptions(
            keyboardType = keyboard,
            autoCorrectEnabled = false,
            imeAction = imeAction,
        ),
        keyboardActions = keyboardActions,
        trailingIcon = trailingIcon,
        modifier = modifier
            .fillMaxWidth()
            .testTag(tag)
            .semantics {
                contentDescription = accessLabel
                if (problem != null) error(problem)
            },
    )
    if (showInlineError && problem != null) {
        FieldError(problem)
    }
}

/**
 * Copies [text] to the system clipboard and displays a 4-second non-modal confirmation snackbar
 * (Material3 [SnackbarDuration.Short] = 4000 ms) with polite TalkBack announcement.
 */
fun copyWithFeedback(
    context: Context,
    text: String,
    confirmation: String,
    snackbarHostState: SnackbarHostState?,
    scope: CoroutineScope,
    label: String = "Dringg Phone",
) {
    context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(label, text))
    if (snackbarHostState != null) {
        scope.launch {
            snackbarHostState.currentSnackbarData?.dismiss()
            snackbarHostState.showSnackbar(message = confirmation, duration = SnackbarDuration.Short)
        }
    }
}

/**
 * Layout-preserving loading skeleton for initial call history loads.
 * Matches [MobileSize.ROW] row height and respects [reducedMotion].
 */
@Composable
fun HistorySkeletonList(rowCount: Int = 6, modifier: Modifier = Modifier) {
    val loadingDescription = stringResource(R.string.history_loading)
    val placeholderAlpha = if (reducedMotion()) {
        0.65f
    } else {
        val transition = rememberInfiniteTransition(label = "historySkeleton")
        val a by transition.animateFloat(
            initialValue = 0.35f,
            targetValue = 0.85f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 900, easing = FastOutSlowInEasing),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "historySkeletonAlpha",
        )
        a
    }
    val scheme = MaterialTheme.colorScheme
    val barColor = scheme.surfaceContainerHigh
    Surface(
        shape = MaterialTheme.shapes.large,
        color = scheme.surfaceContainerLow,
        modifier = modifier.padding(horizontal = MobileSize.GUTTER.dp, vertical = 8.dp)
            .clearAndSetSemantics { contentDescription = loadingDescription },
    ) {
        Column {
            repeat(rowCount) { index ->
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = MobileSize.ROW.dp)
                        .padding(horizontal = 16.dp, vertical = 10.dp)
                        .alpha(placeholderAlpha),
                ) {
                    Box(Modifier.size(38.dp).clip(CircleShape).background(barColor))
                    Spacer(Modifier.width(14.dp))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Box(
                            Modifier
                                .fillMaxWidth(if (index % 2 == 0) 0.55f else 0.42f)
                                .height(14.dp)
                                .clip(RoundedCornerShape(Radius.SM.dp))
                                .background(barColor),
                        )
                        Box(
                            Modifier
                                .fillMaxWidth(if (index % 2 == 0) 0.72f else 0.60f)
                                .height(11.dp)
                                .clip(RoundedCornerShape(Radius.SM.dp))
                                .background(barColor),
                        )
                    }
                    Spacer(Modifier.width(12.dp))
                    Box(
                        Modifier
                            .width(40.dp)
                            .height(12.dp)
                            .clip(RoundedCornerShape(Radius.SM.dp))
                            .background(barColor),
                    )
                }
                if (index < rowCount - 1) {
                    HorizontalDivider(color = scheme.outlineVariant, modifier = Modifier.padding(start = 68.dp))
                }
            }
        }
    }
}

/**
 * Shared actionable empty state: icon, title, optional body explanation, and optional inline action buttons.
 * Exposes polite live-region semantics so empty/no-matches transitions announce cleanly to TalkBack.
 */
@Composable
fun EmptyState(
    icon: ImageVector,
    title: String,
    body: String? = null,
    modifier: Modifier = Modifier,
    actions: (@Composable RowScope.() -> Unit)? = null,
) {
    val scheme = MaterialTheme.colorScheme
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
        modifier = modifier.padding(horizontal = 32.dp, vertical = 24.dp),
    ) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier
                .size(64.dp)
                .clip(CircleShape)
                .background(scheme.surfaceContainerHigh)
                .clearAndSetSemantics { },
        ) {
            Icon(icon, contentDescription = null, modifier = Modifier.size(28.dp), tint = scheme.onSurfaceVariant)
        }
        Spacer(Modifier.height(16.dp))
        Text(
            text = title,
            style = MaterialTheme.typography.titleMedium,
            color = scheme.onSurface,
            textAlign = TextAlign.Center,
            modifier = Modifier.statusLiveRegion(LiveRegionMode.Polite),
        )
        if (body != null) {
            Spacer(Modifier.height(8.dp))
            Text(
                text = body,
                style = MaterialTheme.typography.bodyMedium,
                color = scheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.statusLiveRegion(LiveRegionMode.Polite),
            )
        }
        if (actions != null) {
            Spacer(Modifier.height(20.dp))
            Row(
                horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically,
                content = actions,
            )
        }
    }
}

/**
 * Vertically scrollable modal-sheet container with standard horizontal gutter, navigation bar insets, and IME
 * padding so inputs, lists, and action buttons stay reachable at 200% font scale and when the keyboard opens.
 */
@Composable
fun ScrollableSheetContent(
    modifier: Modifier = Modifier,
    verticalArrangement: Arrangement.Vertical = Arrangement.spacedBy(12.dp),
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = MobileSize.GUTTER.dp)
            .padding(bottom = 24.dp),
        verticalArrangement = verticalArrangement,
        content = content,
    )
}

/**
 * Adaptive notice layout that keeps [leading], [content], and [actions] inline when horizontal space is comfortable
 * (preserving compact height at 1.0x text scale), and reflows [actions] below [content] when text is enlarged or
 * horizontal space is tight (WCAG 2.2 G179).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun AdaptiveNoticeLayout(
    leading: @Composable () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
    modifier: Modifier = Modifier,
    contentModifier: Modifier = Modifier,
    actions: (@Composable RowScope.() -> Unit)? = null,
    footer: (@Composable () -> Unit)? = null,
    inlineBreakpoint: Dp = 240.dp,
) {
    val density = LocalDensity.current
    BoxWithConstraints(modifier.fillMaxWidth()) {
        val stackActions = actions != null && (density.fontScale >= 1.3f || maxWidth < inlineBreakpoint)
        Column(Modifier.fillMaxWidth()) {
            if (stackActions) {
                Row(verticalAlignment = Alignment.Top, modifier = Modifier.fillMaxWidth()) {
                    leading()
                    Column(Modifier.weight(1f).then(contentModifier), content = content)
                }
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                    modifier = Modifier.fillMaxWidth().padding(start = 24.dp, top = 4.dp),
                    content = actions,
                )
            } else {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                    leading()
                    Column(Modifier.weight(1f).then(contentModifier), content = content)
                    if (actions != null) {
                        Row(verticalAlignment = Alignment.CenterVertically, content = actions)
                    }
                }
            }
            footer?.invoke()
        }
    }
}
