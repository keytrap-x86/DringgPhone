package org.dringg.phone.ui.screens

import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.intents.PadMode
import org.dringg.app.core.presentation.AccountStatus
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.app.core.state.AppState
import org.dringg.phone.R
import org.dringg.phone.push.HostedAccountPresentation
import org.dringg.phone.push.HostedGatewayUiState
import org.dringg.phone.push.HostedProviderDisplay
import org.dringg.phone.ui.DialUi
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.RegistrationNoticeRow
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.components.dringgFocusRing
import org.dringg.phone.ui.components.reducedMotion
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import org.dringg.phone.ui.theme.TabularDisplay

/** Callbacks of the Keypad screen (the ViewModel's intents, wrapped with the microphone gate where needed). */
class KeypadActions(
    val press: (Char) -> Unit,
    val longPressZero: () -> Unit,
    val backspace: () -> Unit,
    val clear: () -> Unit,
    val textChanged: (String) -> Unit,
    val call: () -> Unit,
    val setPadMode: (PadMode) -> Unit,
    val selectProfile: (org.dringg.app.core.domain.Uuid) -> Unit,
    val dismissError: () -> Unit,
    val addAccount: () -> Unit,
    val editAccount: (org.dringg.app.core.domain.Uuid) -> Unit,
    val retryRegistration: (org.dringg.app.core.domain.Uuid) -> Unit,
    val receiveCallsHere: (org.dringg.app.core.domain.Uuid) -> Unit = {},
    val automaticRinging: (org.dringg.app.core.domain.Uuid) -> Unit = {},
    val allowLocalNetwork: () -> Unit = {},
    val openSystemSettings: () -> Unit = {},
)

@Composable
fun KeypadScreen(
    state: AppState,
    dial: DialUi,
    padSendsTones: Boolean,
    actions: KeypadActions,
    modifier: Modifier = Modifier,
    hostedState: HostedGatewayUiState? = null,
    localNetworkBlockedAccounts: Set<org.dringg.app.core.domain.Uuid> = emptySet(),
    canRequestLocalNetwork: Boolean = true,
    @Suppress("UNUSED_PARAMETER") appVersion: String = "",
) {
    val statuses = AppStatus.accountStatuses(state, localNetworkBlockedAccounts, canRequestLocalNetwork)
    val disabledReason = Dial.callDisabledReason(
        state.engine, state.profiles.isNotEmpty(), state.dialableProfiles.isNotEmpty(), dial.text, dial.placing, state.liveCalls.size,
    )
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    BoxWithConstraints(modifier.fillMaxSize().imePadding()) {
        val landscape = maxWidth > maxHeight && maxWidth >= 560.dp
        val top: @Composable () -> Unit = {
            AccountHeader(statuses, actions, hostedState, state)
            if (state.profiles.isEmpty()) {
                val cardBorder = if (extended.cardBorderWidth > 0.dp) BorderStroke(extended.cardBorderWidth, scheme.outline) else null
                Surface(
                    shape = MaterialTheme.shapes.large,
                    color = scheme.surfaceContainerLow,
                    border = cardBorder,
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                ) {
                    Column(Modifier.padding(16.dp)) {
                        Text(stringResource(R.string.keypad_no_account_title), style = MaterialTheme.typography.titleMedium, color = scheme.onSurface)
                        Text(
                            stringResource(R.string.keypad_no_account_body),
                            style = MaterialTheme.typography.bodyMedium,
                            color = scheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.size(12.dp))
                        PillButton(
                            stringResource(R.string.action_add_account),
                            actions.addAccount,
                            scheme.primary,
                            scheme.onPrimary,
                            icon = DringgIcons.Add,
                            minHeight = MobileSize.TOUCH_TARGET.toInt(),
                            modifier = Modifier.testTag("keypadAddAccount"),
                        )
                    }
                }
            }
            if (padSendsTones || state.liveCalls.isNotEmpty()) ToneModeBar(padSendsTones, dial, actions)
            dial.error?.let { ErrorBanner(it, actions.dismissError, Modifier.padding(top = 8.dp)) }
        }
        val contentWidth = maxWidth - MobileSize.GUTTER.dp * 2
        val padWidth = if (landscape) (contentWidth - 24.dp) / 2 else contentWidth
        val gap = if (padWidth < 360.dp) 12.dp else 20.dp
        val byWidth = (padWidth - gap * 2) / 3
        val byHeight = (maxHeight - if (state.profiles.isEmpty()) 330.dp else 250.dp) / 4.6f
        val density = LocalDensity.current
        val textMeasurer = rememberTextMeasurer()
        val bodySmall = MaterialTheme.typography.bodySmall
        val lettersWidth = remember(density, bodySmall) {
            with(density) {
                textMeasurer.measure("WXYZ", bodySmall).size.width.toDp()
            }
        }
        val keySize = minOf(byWidth, maxOf(byHeight.coerceIn(60.dp, 92.dp), lettersWidth + 8.dp))
        val pad: @Composable () -> Unit = {
            NumberField(dial, actions)
            AccountSelector(state, dial, actions)
            Keypad(actions, keySize, gap, Modifier.padding(top = 6.dp))
            CallRow(disabledReason, dial, actions, padSendsTones, padWidth = minOf(padWidth, keySize * 3 + gap * 2))
        }
        if (landscape) {
            Row(Modifier.fillMaxSize().padding(horizontal = MobileSize.GUTTER.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) { top() }
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally) { pad() }
            }
        } else {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                    .heightIn(min = maxHeight).padding(horizontal = MobileSize.GUTTER.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Bottom,
            ) {
                top()
                pad()
                Spacer(Modifier.size(12.dp))
            }
        }
    }
}

/** Status capsules per saved account (expanding into cards when notices or hosted routing need attention). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AccountHeader(statuses: List<AccountStatus>, actions: KeypadActions, hosted: HostedGatewayUiState?, app: AppState) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val fontScale = LocalDensity.current.fontScale
    val border = BorderStroke(
        if (extended.cardBorderWidth > 0.dp) extended.cardBorderWidth else 0.5.dp,
        if (extended.cardBorderWidth > 0.dp) scheme.outline else scheme.outlineVariant,
    )
    Column(
        Modifier.fillMaxWidth().padding(top = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        for (s in statuses) {
            val profile = app.profiles.find { it.id == s.profile }
            val reg = profile?.let { app.registrationOf(it) }?.registration
            val dotColor = when {
                app.network == org.dringg.app.core.platform.NetworkStatus.Offline -> extended.statusWarn
                reg == org.dringg.app.core.domain.RegistrationState.Registered -> extended.statusOk
                reg == org.dringg.app.core.domain.RegistrationState.Failed -> extended.statusError
                else -> extended.statusInfo
            }
            val needsExpandedCard = s.notice != null || hosted != null
            if (!needsExpandedCard) {
                val capsuleDescription = listOfNotNull(s.title, s.pill.text, s.pill.detail).joinToString(", ")
                Surface(
                    shape = RoundedCornerShape(50),
                    color = scheme.surfaceContainerLow,
                    border = border,
                    shadowElevation = 1.dp,
                ) {
                    if (fontScale >= 1.3f) {
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
                            verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                            modifier = Modifier
                                .padding(horizontal = 14.dp, vertical = 7.dp)
                                .clearAndSetSemantics { contentDescription = capsuleDescription },
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
                                Text(s.title, style = MaterialTheme.typography.labelLarge, color = scheme.onSurface)
                            }
                            Text("\u00B7 ${s.pill.text}", style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
                        }
                    } else {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier
                                .padding(horizontal = 14.dp, vertical = 7.dp)
                                .clearAndSetSemantics { contentDescription = capsuleDescription },
                        ) {
                            Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
                            Spacer(Modifier.width(8.dp))
                            Text(
                                s.title,
                                style = MaterialTheme.typography.labelLarge,
                                color = scheme.onSurface,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            Spacer(Modifier.width(6.dp))
                            Text(
                                "\u00B7 ${s.pill.text}",
                                style = MaterialTheme.typography.labelMedium,
                                color = scheme.onSurfaceVariant,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            } else {
                Surface(
                    shape = MaterialTheme.shapes.large,
                    color = scheme.surfaceContainerLow,
                    border = border,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.semantics(mergeDescendants = true) { },
                        ) {
                            InitialsBadge(s.initials, colorSeed = s.title)
                            Spacer(Modifier.width(12.dp))
                            Text(
                                s.title,
                                style = MaterialTheme.typography.titleMedium,
                                color = scheme.onSurface,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            Spacer(Modifier.width(8.dp))
                            StatePill(s.pill)
                        }
                        if (hosted != null) {
                            if (s.profile in hosted.routed) {
                                val desiredEnabled = hosted.desiredEnabled[s.profile] ?: false
                                val status = hosted.accountStatuses[s.profile]
                                val localOnly = s.profile in hosted.localAvailabilityOnly
                                val provider = HostedAccountPresentation.provider(
                                    if (localOnly) status?.desiredEnabled ?: true else desiredEnabled,
                                    !localOnly && s.profile in hosted.pendingAvailability,
                                    status,
                                )
                                if (provider != HostedProviderDisplay.Registered) {
                                    val providerColor = when (provider) {
                                        HostedProviderDisplay.Failed -> extended.statusError
                                        HostedProviderDisplay.PausePending, HostedProviderDisplay.Unknown -> extended.statusWarn
                                        else -> scheme.onSurfaceVariant
                                    }
                                    val providerText = stringResource(when (provider) {
                                        HostedProviderDisplay.PausePending -> R.string.hosted_provider_pause_pending
                                        HostedProviderDisplay.Disabled -> R.string.hosted_provider_disabled
                                        HostedProviderDisplay.Registered -> R.string.hosted_provider_registered
                                        HostedProviderDisplay.Failed -> R.string.hosted_provider_failed
                                        HostedProviderDisplay.Connecting -> R.string.hosted_provider_connecting
                                        HostedProviderDisplay.Unknown -> R.string.hosted_provider_unknown
                                    })
                                    Text(
                                        providerText,
                                        style = MaterialTheme.typography.labelLarge,
                                        color = providerColor,
                                        modifier = Modifier.padding(top = 6.dp).testTag("keypadProviderStatus"),
                                    )
                                }
                            }
                            val ready = app.engine == org.dringg.app.core.state.EngineStatus.Running &&
                                profile?.settings?.enabled == true &&
                                reg == org.dringg.app.core.domain.RegistrationState.Registered &&
                                hosted.desiredEnabled[s.profile] != false && s.profile !in hosted.pendingAvailability &&
                                s.profile !in hosted.awaitingReconfiguration
                            CallRingingNotice(
                                s.profile, hosted, ready,
                                receiveHere = { actions.receiveCallsHere(s.profile) },
                                automatic = { actions.automaticRinging(s.profile) },
                            )
                        }
                        s.notice?.let { n ->
                            RegistrationNoticeRow(
                                n,
                                onEdit = { actions.editAccount(s.profile) },
                                onTryAgain = { actions.retryRegistration(s.profile) },
                                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                                onAllowLocalNetwork = actions.allowLocalNetwork,
                                onOpenSettings = actions.openSystemSettings,
                            )
                        }
                    }
                }
            }
        }
    }
}

/** While a call is on the speaker the keys send tones; the user can switch the pad to dialling a second call. */
@Composable
private fun ToneModeBar(padSendsTones: Boolean, dial: DialUi, actions: KeypadActions) {
    val scheme = MaterialTheme.colorScheme
    Surface(
        shape = MaterialTheme.shapes.medium,
        color = scheme.primaryContainer,
        contentColor = scheme.onPrimaryContainer,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
    ) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                when {
                    padSendsTones && dial.sentTones.isNotEmpty() -> stringResource(R.string.tones_sent, dial.sentTones)
                    padSendsTones -> stringResource(R.string.tones_keys_send)
                    else -> stringResource(R.string.tones_keys_dial)
                },
                style = MaterialTheme.typography.bodyMedium,
                color = scheme.onPrimaryContainer,
                modifier = Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
            )
            if (padSendsTones) {
                TextButton(onClick = { actions.setPadMode(PadMode.Dial) }) { Text(stringResource(R.string.tones_dial_new_call)) }
            } else if (dial.padMode == PadMode.Dial) {
                TextButton(onClick = { actions.setPadMode(PadMode.Tones) }) { Text(stringResource(R.string.tones_send_tones)) }
            }
        }
    }
}

@Composable
private fun NumberField(dial: DialUi, actions: KeypadActions) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val numberOrAddress = stringResource(R.string.field_number_or_address)
    Box(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
        BasicTextField(
            value = dial.text,
            onValueChange = actions.textChanged,
            singleLine = true,
            textStyle = TabularDisplay.copy(color = scheme.onSurface, textAlign = TextAlign.Center),
            cursorBrush = SolidColor(scheme.primary),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go, autoCorrectEnabled = false),
            keyboardActions = KeyboardActions(onGo = { actions.call() }),
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                .testTag("dialField")
                .semantics { contentDescription = numberOrAddress },
            decorationBox = { inner ->
                Box(contentAlignment = Alignment.Center) {
                    if (dial.text.isEmpty()) {
                        Text(
                            numberOrAddress,
                            style = MaterialTheme.typography.bodyLarge,
                            color = extended.inkTertiary,
                            modifier = Modifier.clearAndSetSemantics { },
                        )
                    }
                    inner()
                }
            },
        )
    }
}

@Composable
private fun AccountSelector(state: AppState, dial: DialUi, actions: KeypadActions) {
    val dialable = state.dialableProfiles
    if (dialable.size < 2) return
    val current = dialable.find { it.id == dial.selectedProfile } ?: dialable.first()
    var open by remember { mutableStateOf(false) }
    val currentTitle = DgText.sanitize(current.settings.title)
    val selectorDescription = stringResource(R.string.calling_from_a11y, currentTitle)
    val menuState = stringResource(if (open) R.string.settings_details_expanded else R.string.settings_details_collapsed)
    val scheme = MaterialTheme.colorScheme
    Box {
        TextButton(
            onClick = { open = true },
            modifier = Modifier
                .testTag("accountSelector")
                .semantics {
                    contentDescription = selectorDescription
                    stateDescription = menuState
                },
        ) {
            Text(stringResource(R.string.calling_from, currentTitle), style = MaterialTheme.typography.labelLarge)
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            for (p in dialable) {
                val isSelected = p.id == current.id
                DropdownMenuItem(
                    text = { Text(DgText.sanitize(p.settings.title)) },
                    trailingIcon = if (isSelected) {
                        { Icon(DringgIcons.CheckCircle, null, Modifier.size(18.dp), tint = scheme.primary) }
                    } else null,
                    modifier = Modifier
                        .testTag("accountOption_${p.id}")
                        .semantics { selected = isSelected },
                    onClick = {
                        open = false
                        actions.selectProfile(p.id)
                    },
                )
            }
        }
    }
}

/** 3 x 4 grid: keys grow vertically with accessibility text sizes. */
@Composable
private fun Keypad(actions: KeypadActions, keySize: Dp, gap: Dp, modifier: Modifier = Modifier) {
    val minimumHeight = with(LocalDensity.current) {
        MaterialTheme.typography.headlineSmall.lineHeight.toDp() + MaterialTheme.typography.bodySmall.lineHeight.toDp()
    } + 16.dp
    Column(modifier, verticalArrangement = Arrangement.spacedBy(gap * 0.6f)) {
        for (row in Dial.KEYS.chunked(3)) {
            Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
                for ((digit, letters) in row) DialKey(digit, letters, keySize, maxOf(keySize, minimumHeight), actions)
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun DialKey(digit: Char, letters: String, keySize: Dp, keyHeight: Dp, actions: KeypadActions) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && !reducedMotion()) 0.94f else 1f,
        animationSpec = spring(dampingRatio = 0.78f, stiffness = Spring.StiffnessMedium),
        label = "dialKeyScale",
    )
    val haptic = LocalHapticFeedback.current
    val label = Dial.accessibilityLabel(digit, letters)
    val typePlus = stringResource(R.string.key_type_plus)
    val keyShape = RoundedCornerShape(50)
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .width(keySize)
            .heightIn(min = keyHeight)
            .scale(scale)
            .clip(keyShape)
            .background(if (pressed) scheme.surfaceContainerHighest else scheme.surfaceContainerHigh)
            .then(if (extended.cardBorderWidth > 0.dp) Modifier.border(extended.cardBorderWidth, scheme.outline, keyShape) else Modifier)
            .combinedClickable(
                interactionSource = interaction,
                indication = LocalIndication.current,
                onClick = { actions.press(digit) },
                onLongClick = if (digit == '0') {
                    {
                        haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        actions.longPressZero()
                    }
                } else {
                    null
                },
            )
            .testTag("key_$digit")
            .clearAndSetSemantics {
                contentDescription = label
                role = Role.Button
                if (digit == '0') onLongClick(label = typePlus) { actions.longPressZero(); true }
            },
    ) {
        Column(Modifier.padding(vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(
                digit.toString(),
                style = if (keySize >= 76.dp) MaterialTheme.typography.headlineMedium else MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
            )
            if (letters.isNotEmpty()) {
                Text(letters, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            }
        }
    }
}

/** Centered circular green Call button with symmetric backspace under #, plus disabled reason below. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CallRow(
    disabledReason: String?,
    dial: DialUi,
    actions: KeypadActions,
    padSendsTones: Boolean,
    padWidth: Dp,
) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val callLabel = stringResource(if (dial.placing) R.string.button_calling else R.string.button_call)
    val deleteLabel = stringResource(R.string.keypad_delete)
    val clearLabel = stringResource(R.string.keypad_clear_number)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.width(padWidth).padding(top = 14.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Box(Modifier.weight(1f))
        Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
            FilledIconButton(
                onClick = actions.call,
                enabled = disabledReason == null,
                colors = IconButtonDefaults.filledIconButtonColors(
                    containerColor = extended.callGreen,
                    contentColor = extended.onCallGreen,
                    disabledContainerColor = scheme.surfaceContainerHighest,
                    disabledContentColor = extended.inkTertiary,
                ),
                modifier = Modifier
                    .size(68.dp)
                    .dringgFocusRing(CircleShape)
                    .testTag("callButton")
                    .semantics {
                        contentDescription = callLabel
                        if (disabledReason != null) stateDescription = disabledReason
                    },
            ) {
                Icon(DringgIcons.Call, null, modifier = Modifier.size(28.dp))
            }
        }
        Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
            if (dial.text.isNotEmpty()) {
                Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier
                        .size(MobileSize.TOUCH_TARGET.dp)
                        .clip(CircleShape)
                        .combinedClickable(onClick = actions.backspace, onLongClick = actions.clear)
                        .testTag("backspace")
                        .semantics {
                            contentDescription = deleteLabel
                            role = Role.Button
                            onLongClick(label = clearLabel) { actions.clear(); true }
                        },
                ) {
                    Icon(DringgIcons.Backspace, null, tint = scheme.onSurfaceVariant)
                }
            }
        }
    }
    if (disabledReason != null && !padSendsTones) {
        Text(
            disabledReason,
            style = MaterialTheme.typography.bodySmall,
            color = scheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(top = 6.dp).testTag("callDisabledReason"),
        )
    }
}
