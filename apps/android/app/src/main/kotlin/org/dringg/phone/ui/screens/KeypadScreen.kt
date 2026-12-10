package org.dringg.phone.ui.screens

import androidx.compose.ui.res.stringResource
import org.dringg.phone.R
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
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.material3.Icon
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
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.design.Radius
import org.dringg.app.core.intents.PadMode
import org.dringg.app.core.presentation.AccountStatus
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.app.core.state.AppState
import org.dringg.phone.ui.DialUi
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.RegistrationNoticeRow
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.TabularDisplay
import org.dringg.phone.ui.theme.color
import org.dringg.phone.push.HostedGatewayUiState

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
) {
    val statuses = AppStatus.accountStatuses(state, localNetworkBlockedAccounts, canRequestLocalNetwork)
    val disabledReason = Dial.callDisabledReason(
        state.engine, state.profiles.isNotEmpty(), state.dialableProfiles.isNotEmpty(), dial.text, dial.placing, state.liveCalls.size,
    )
    BoxWithConstraints(modifier.fillMaxSize()) {
        val landscape = maxWidth > maxHeight && maxWidth >= 560.dp
        val top: @Composable () -> Unit = {
            AccountHeader(statuses, actions, hostedState, state)
            if (state.profiles.isEmpty()) {
                Surface(shape = RoundedCornerShape(20.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
                    Column(Modifier.padding(16.dp)) {
                        Text(stringResource(R.string.keypad_no_account_title), style = MaterialTheme.typography.titleMedium)
                        Text(
                            stringResource(R.string.keypad_no_account_body),
                            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(),
                        )
                        Spacer(Modifier.size(12.dp))
                        PillButton(
                            stringResource(R.string.action_add_account), actions.addAccount, Colors.ACCENT.color(), Colors.ON_ACCENT.color(),
                            icon = DringgIcons.Add, minHeight = 48, modifier = Modifier.testTag("keypadAddAccount"),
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
        val lettersWidth = androidx.compose.runtime.remember(density, bodySmall) {
            with(density) {
                textMeasurer.measure("WXYZ", bodySmall).size.width.toDp()
            }
        }
        val keySize = minOf(byWidth, maxOf(byHeight.coerceIn(60.dp, 92.dp), lettersWidth + 8.dp))
        val pad: @Composable () -> Unit = {
            NumberField(dial, actions)
            AccountSelector(state, dial, actions)
            Keypad(actions, keySize, gap, Modifier.padding(top = 4.dp))
            CallRow(disabledReason, dial, actions, padSendsTones)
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

/** One row per saved account: initials badge, name, tinted state pill, and the notice with its actions (refresh header). */
@Composable
private fun AccountHeader(statuses: List<AccountStatus>, actions: KeypadActions, hosted: HostedGatewayUiState?, app: AppState) {
    Column(Modifier.fillMaxWidth().padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (s in statuses) {
            Surface(shape = RoundedCornerShape(20.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.semantics(mergeDescendants = true) { },
                    ) {
                        InitialsBadge(s.initials)
                        Spacer(Modifier.width(12.dp))
                        Text(
                            s.title, style = MaterialTheme.typography.titleMedium, maxLines = 2,
                            modifier = Modifier.weight(1f),
                        )
                        Spacer(Modifier.width(8.dp))
                        StatePill(s.pill)
                    }
                    if (hosted != null) {
                        val profile = app.profiles.find { it.id == s.profile }
                        val ready = app.engine == org.dringg.app.core.state.EngineStatus.Running &&
                            profile?.settings?.enabled == true &&
                            app.registrationOf(profile)?.registration == org.dringg.app.core.domain.RegistrationState.Registered &&
                            hosted.desiredEnabled[s.profile] != false && s.profile !in hosted.pendingAvailability &&
                            s.profile !in hosted.awaitingReconfiguration
                        CallRingingNotice(s.profile, hosted, ready,
                            receiveHere = { actions.receiveCallsHere(s.profile) }, automatic = { actions.automaticRinging(s.profile) })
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

/** While a call is on the speaker the keys send tones; the user can switch the pad to dialling a second call. */
@Composable
private fun ToneModeBar(padSendsTones: Boolean, dial: DialUi, actions: KeypadActions) {
    Surface(shape = RoundedCornerShape(14.dp), color = Colors.ACCENT_SUBTLE.color(), modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                when {
                    padSendsTones && dial.sentTones.isNotEmpty() -> stringResource(R.string.tones_sent, dial.sentTones)
                    padSendsTones -> stringResource(R.string.tones_keys_send)
                    else -> stringResource(R.string.tones_keys_dial)
                },
                style = MaterialTheme.typography.bodyMedium,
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
    val numberOrAddress = stringResource(R.string.field_number_or_address)
    Box(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
        BasicTextField(
            value = dial.text,
            onValueChange = actions.textChanged,
            singleLine = true,
            textStyle = TabularDisplay.copy(color = Colors.TEXT.color(), textAlign = TextAlign.Center),
            cursorBrush = SolidColor(Colors.ACCENT.color()),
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
                            numberOrAddress, style = MaterialTheme.typography.bodyLarge,
                            color = Colors.TEXT_TERTIARY.color(), modifier = Modifier.clearAndSetSemantics { },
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
                        { Icon(DringgIcons.CheckCircle, null, Modifier.size(18.dp), tint = Colors.ACCENT.color()) }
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
private fun Keypad(actions: KeypadActions, keySize: androidx.compose.ui.unit.Dp, gap: androidx.compose.ui.unit.Dp, modifier: Modifier = Modifier) {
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
private fun DialKey(digit: Char, letters: String, keySize: androidx.compose.ui.unit.Dp, keyHeight: androidx.compose.ui.unit.Dp, actions: KeypadActions) {
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val haptic = LocalHapticFeedback.current
    val label = Dial.accessibilityLabel(digit, letters)
    val typePlus = stringResource(R.string.key_type_plus)
    val keyShape = RoundedCornerShape(Radius.SM.dp)
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .width(keySize)
            .heightIn(min = keyHeight)
            .scale(if (pressed) 0.985f else 1f)
            .clip(keyShape)
            .background(if (pressed) Colors.ACCENT_SUBTLE.color() else Colors.SURFACE.color())
            .border(1.dp, if (pressed) Colors.ACCENT.color() else Colors.BORDER_SUBTLE.color(), keyShape)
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
                color = Colors.TEXT.color(),
            )
            if (letters.isNotEmpty()) {
                Text(letters, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
        }
    }
}

/** Pill call button with the reason it is disabled, and backspace (long press clears). */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun CallRow(disabledReason: String?, dial: DialUi, actions: KeypadActions, padSendsTones: Boolean) {
    val callLabel = stringResource(R.string.button_call)
    val deleteLabel = stringResource(R.string.keypad_delete)
    val clearLabel = stringResource(R.string.keypad_clear_number)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(top = 16.dp),
        horizontalArrangement = Arrangement.Center,
    ) {
        PillButton(
            text = stringResource(if (dial.placing) R.string.button_calling else R.string.button_call),
            onClick = actions.call,
            container = Colors.STATE_OK.color(),
            content = org.dringg.phone.ui.theme.onStateOk(),
            icon = DringgIcons.Call,
            enabled = disabledReason == null,
            minHeight = 64,
            modifier = Modifier
                .weight(1f)
                .testTag("callButton")
                .semantics {
                    contentDescription = callLabel
                    if (disabledReason != null) stateDescription = disabledReason
                },
        )
        if (dial.text.isNotEmpty()) {
            Spacer(Modifier.width(8.dp))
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
                Icon(DringgIcons.Backspace, null, tint = Colors.TEXT_SECONDARY.color())
            }
        }
    }
    if (disabledReason != null && !padSendsTones) {
        Text(
            disabledReason,
            style = MaterialTheme.typography.bodySmall,
            color = Colors.TEXT_SECONDARY.color(),
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(top = 6.dp).testTag("callDisabledReason"),
        )
    }
}
