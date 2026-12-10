package org.dringg.phone.ui.components

import androidx.compose.ui.res.stringResource
import org.dringg.phone.R
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.design.MotionTokens
import org.dringg.app.core.design.Radius
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.NoticeKind
import org.dringg.app.core.presentation.RegistrationNotice
import org.dringg.app.core.presentation.StateIcon
import org.dringg.app.core.presentation.StatePresentation
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.color
import org.dringg.phone.ui.theme.pillTint

/** True when the user asked Android to remove animations (spec 4: reduced motion). */
@Composable
fun reducedMotion(): Boolean {
    val ctx = LocalContext.current
    var reduced by remember(ctx) {
        mutableStateOf(android.provider.Settings.Global.getFloat(ctx.contentResolver, android.provider.Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f)
    }
    LifecycleResumeEffect(ctx) {
        reduced = android.provider.Settings.Global.getFloat(ctx.contentResolver, android.provider.Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f
        onPauseOrDispose { }
    }
    return reduced
}

/**
 * Tinted state pill (spec 7 + refresh): icon (or spinner / ring pulse) and label text in the state colour on its opaque
 * tint; never colour alone. Grows with the font scale (no fixed height). The SIP detail is read by TalkBack.
 */
@Composable
fun StatePill(p: StatePresentation, modifier: Modifier = Modifier) {
    val c = p.color.color()
    val description = if (p.detail != null) "${p.text}, ${p.detail}" else p.text
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(Radius.PILL.dp))
            .background(p.color.pillTint())
            .heightIn(min = MobileSize.PILL_HEIGHT.dp)
            .padding(horizontal = 10.dp, vertical = 3.dp)
            .clearAndSetSemantics { contentDescription = description },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        when (val icon = p.icon) {
            StateIcon.Spinner ->
                if (reducedMotion()) Icon(DringgIcons.Info, null, Modifier.size(14.dp), tint = c)
                else CircularProgressIndicator(Modifier.size(12.dp), color = c, strokeWidth = 2.dp)
            is StateIcon.Static -> Icon(DringgIcons.forState(icon.icon), null, Modifier.size(14.dp), tint = c)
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
                Icon(DringgIcons.forState(icon.icon), null, Modifier.size(14.dp).alpha(alpha), tint = c)
            }
        }
        Text(p.text, style = MaterialTheme.typography.labelMedium, color = c)
    }
}

/** Round badge with up to two initials on the accent tint (decorative: the name is always shown next to it). */
@Composable
fun InitialsBadge(initials: String, modifier: Modifier = Modifier, size: Int = MobileSize.AVATAR.toInt()) {
    Box(
        modifier = modifier
            .size(size.dp)
            .clip(CircleShape)
            .background(Colors.ACCENT_SUBTLE.color())
            .clearAndSetSemantics { },
        contentAlignment = Alignment.Center,
    ) {
        Text(initials, style = MaterialTheme.typography.titleMedium, color = Colors.ACCENT.color(), maxLines = 1)
    }
}

/** A notice line under a state (registration notice, audio notice): icon + text, tinted background, actions. */
@Composable
fun NoticeRow(
    text: String,
    isError: Boolean,
    modifier: Modifier = Modifier,
    detail: String? = null,
    actions: @Composable () -> Unit = {},
) {
    val token = if (isError) Colors.STATE_ERROR else Colors.STATE_WARN
    Surface(color = token.pillTint(), shape = RoundedCornerShape(Radius.MD.dp), modifier = modifier) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(if (isError) DringgIcons.Warning else DringgIcons.Info, null, Modifier.size(18.dp), tint = token.color())
                Spacer(Modifier.width(8.dp))
                Text(text, style = MaterialTheme.typography.bodyMedium, color = token.color(), modifier = Modifier.weight(1f))
            }
            if (detail != null) {
                Text(detail, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(start = 26.dp, top = 2.dp))
            }
            Row(Modifier.padding(start = 18.dp)) { actions() }
        }
    }
}

/** The registration notice of an account with its actions (Edit, Try Again). */
@Composable
fun RegistrationNoticeRow(n: RegistrationNotice, onEdit: () -> Unit, onTryAgain: () -> Unit, modifier: Modifier = Modifier) {
    NoticeRow(n.text, isError = n.kind == NoticeKind.Rejected, modifier = modifier) {
        for (a in n.actions) {
            when (a) {
                org.dringg.app.core.presentation.NoticeAction.Edit -> TextButton(onClick = onEdit) { Text(stringResource(R.string.action_edit)) }
                org.dringg.app.core.presentation.NoticeAction.TryAgain -> TextButton(onClick = onTryAgain) { Text(stringResource(R.string.action_try_again)) }
            }
        }
    }
}

/** The global error banner (errors use a tinted background, not an outline). */
@Composable
fun ErrorBanner(error: PresentableError, onDismiss: () -> Unit, modifier: Modifier = Modifier) {
    NoticeRow(error.title, isError = true, detail = error.detail, modifier = modifier) {
        TextButton(onClick = onDismiss) { Text(stringResource(R.string.action_dismiss)) }
    }
}

/** A section title (TalkBack heading). */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        style = MaterialTheme.typography.titleSmall,
        color = Colors.TEXT_SECONDARY.color(),
        modifier = modifier.padding(top = 20.dp, bottom = 6.dp).semantics { heading() },
    )
}

/**
 * A round in-call control with its label below (3 x 2 grid, at least 56 dp). `on` draws the toggled state; TalkBack
 * reads "Mute, on".
 */
@Composable
fun CallControl(
    label: String,
    icon: ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    on: Boolean = false,
    stateText: String? = null,
    hint: String? = null,
) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = modifier.sizeIn(minWidth = 72.dp)) {
        val bg = if (on) Colors.ACCENT.color() else Colors.SURFACE_SUNKEN.color()
        val fg = if (on) Colors.ON_ACCENT.color() else if (enabled) Colors.TEXT.color() else Colors.TEXT_TERTIARY.color()
        androidx.compose.material3.FilledIconButton(
            onClick = onClick,
            enabled = enabled,
            modifier = Modifier
                .size(MobileSize.CALL_CONTROL.dp)
                .semantics {
                    contentDescription = label
                    if (stateText != null) this.stateDescription = stateText
                    if (hint != null) this.onClick(label = hint) { onClick(); true }
                },
            colors = androidx.compose.material3.IconButtonDefaults.filledIconButtonColors(
                containerColor = bg, contentColor = fg,
                disabledContainerColor = Colors.SURFACE_SUNKEN.color(), disabledContentColor = Colors.TEXT_TERTIARY.color(),
            ),
        ) {
            Icon(icon, null, Modifier.size(MobileSize.CALL_CONTROL_ICON.dp))
        }
        Text(
            label,
            style = MaterialTheme.typography.labelMedium,
            color = if (enabled) Colors.TEXT_SECONDARY.color() else Colors.TEXT_TERTIARY.color(),
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(top = 4.dp).clearAndSetSemantics { },
        )
    }
}

/** Pill-shaped filled button (refresh: call button 56 dp tall, banner Answer/Decline). */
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
) {
    androidx.compose.material3.Button(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(Radius.PILL.dp),
        colors = androidx.compose.material3.ButtonDefaults.buttonColors(
            containerColor = container, contentColor = content,
            disabledContainerColor = Colors.SURFACE_SUNKEN.color(), disabledContentColor = Colors.TEXT_TERTIARY.color(),
        ),
        modifier = modifier.heightIn(min = minHeight.dp),
    ) {
        if (icon != null) {
            Icon(icon, null, Modifier.size(22.dp))
            Spacer(Modifier.width(8.dp))
        }
        Text(text, style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.SemiBold))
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
) {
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
    OutlinedButton(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
        modifier = modifier
            .widthIn(min = keyWidth)
            .heightIn(min = keyHeight)
            .semantics { contentDescription = Dial.accessibilityLabel(digit, letters) },
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Text(digit.toString(), style = digitStyle)
            if (showLetters && letters.isNotEmpty()) {
                Text(letters, style = lettersStyle, color = Colors.TEXT_SECONDARY.color())
            }
        }
    }
}

/**
 * Vertically scrollable modal-sheet container with standard horizontal gutter, bottom breathing room, and IME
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
