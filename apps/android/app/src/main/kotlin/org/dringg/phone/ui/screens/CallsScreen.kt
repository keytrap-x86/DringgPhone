package org.dringg.phone.ui.screens

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.design.Radius
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.intents.TransferContact
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AudioNotice
import org.dringg.app.core.presentation.AudioNoticeKind
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.presentation.CallList
import org.dringg.app.core.presentation.CallRowAction
import org.dringg.app.core.presentation.CallRowPresentation
import org.dringg.app.core.presentation.CardAction
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.presentation.Icon as SemanticIcon
import org.dringg.app.core.presentation.IncomingBanner
import org.dringg.app.core.presentation.MoveAction
import org.dringg.app.core.presentation.Security
import org.dringg.app.core.presentation.StateIcon
import org.dringg.app.core.presentation.StatePresentation
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.state.AppState
import org.dringg.app.core.state.SupervisedTransfer
import org.dringg.app.core.state.SupervisedTransferPhase
import org.dringg.app.core.state.TransferMode
import org.dringg.phone.R
import org.dringg.phone.telecom.AudioEndpoint
import org.dringg.phone.telecom.AudioEndpointType
import org.dringg.phone.telecom.CallAudioState
import org.dringg.phone.ui.MoveUi
import org.dringg.phone.ui.TransferUi
import org.dringg.phone.ui.components.AdaptiveDialKey
import org.dringg.phone.ui.components.AmbientCallStageBackdrop
import org.dringg.phone.ui.components.CallControl
import org.dringg.phone.ui.components.CircularStageCallButton
import org.dringg.phone.ui.components.FormField
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.ScrollableSheetContent
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.components.StatusText
import org.dringg.phone.ui.components.dringgFocusRing
import org.dringg.phone.ui.components.statusLiveRegion
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import org.dringg.phone.ui.theme.TabularDisplay
import org.dringg.phone.ui.theme.stateColorsFor

class CallActions(
    val answer: (CallId) -> Unit,
    val decline: (CallId) -> Unit,
    val hangUp: (CallId) -> Unit,
    val toggleMute: (CallId) -> Unit,
    val toggleHold: (CallId) -> Unit,
    val switchTo: (CallId) -> Unit,
    val hold: (CallId) -> Unit,
    val dismiss: (CallId) -> Unit,
    val dismissTransferMessage: (CallId) -> Unit,
    val openTransfer: (CallId) -> Unit,
    val sendTone: (Char) -> Unit,
    val addCall: () -> Unit,
    val openMicrophoneSettings: () -> Unit,
    /** "Move to device": the card's control (hidden, enabled, or disabled with the reason) and opening its sheet. */
    val moveAction: (CallId) -> MoveAction = { MoveAction() },
    val openMove: (CallId) -> Unit = {},
    val onMinimize: () -> Unit = {},
    val completeSupervisedTransfer: (CallId) -> Unit = {},
    val cancelSupervisedTransfer: (CallId) -> Unit = {},
    /** Live Telecom audio-routing state and actions. */
    val audioState: CallAudioState = CallAudioState.Unavailable,
    val onAudioTap: () -> Unit = {},
    val dismissAudioError: () -> Unit = {},
)

@Composable
fun CallsScreen(
    state: AppState,
    now: Timestamp,
    microphoneGranted: Boolean,
    actions: CallActions,
    modifier: Modifier = Modifier,
    drawBackdrop: Boolean = true,
) {
    val rows = CallList.rows(state)
    val expanded = CallList.expandedCallId(state)
    val hideScreenLabel = stringResource(R.string.call_hide_screen)
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    if (rows.isEmpty()) {
        Column(
            modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Spacer(Modifier.size(4.dp))
            Column(Modifier.fillMaxWidth().padding(top = 48.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(DringgIcons.Call, null, Modifier.size(40.dp), tint = extended.inkTertiary)
                Text(stringResource(R.string.calls_empty_title), style = MaterialTheme.typography.titleMedium, color = scheme.onSurface, modifier = Modifier.padding(top = 8.dp))
                Text(
                    stringResource(R.string.calls_empty_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
            }
        }
        return
    }
    val content: @Composable () -> Unit = {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                FilledIconButton(
                    onClick = actions.onMinimize,
                    colors = IconButtonDefaults.filledIconButtonColors(
                        containerColor = stage.surfaceFill,
                        contentColor = stage.inkPrimary,
                    ),
                    modifier = Modifier
                        .size(MobileSize.TOUCH_TARGET.dp)
                        .border(stage.borderWidth, stage.surfaceBorder, CircleShape)
                        .dringgFocusRing(CircleShape, darkStage = true)
                        .testTag("minimizeCallScreen")
                        .semantics { contentDescription = hideScreenLabel },
                ) {
                    Icon(DringgIcons.ChevronDown, null)
                }
            }
            CallList.nothingOnSpeakerHint(state)?.let { NoticeRow(it, isError = false, darkStage = true) }
            AudioNotice.make(state)?.let { n ->
                NoticeRow(n.text, isError = n.kind == AudioNoticeKind.Failed, detail = n.detail, darkStage = true)
            }
            if (actions.audioState.switchFailed && state.liveCalls.isNotEmpty()) {
                NoticeRow(
                    stringResource(R.string.audio_switch_failed),
                    isError = true,
                    darkStage = true,
                    modifier = Modifier.fillMaxWidth().testTag("audioSwitchError"),
                ) {
                    TextButton(
                        onClick = actions.dismissAudioError,
                        colors = ButtonDefaults.textButtonColors(contentColor = Color.White),
                    ) { Text(stringResource(R.string.action_dismiss)) }
                }
            }
            if (!microphoneGranted && state.liveCalls.isNotEmpty()) {
                NoticeRow(
                    stringResource(R.string.mic_off_notice),
                    isError = true,
                    darkStage = true,
                ) {
                    TextButton(
                        onClick = actions.openMicrophoneSettings,
                        colors = ButtonDefaults.textButtonColors(contentColor = Color.White),
                    ) { Text(stringResource(R.string.action_open_settings)) }
                }
            }
            state.supervisedTransfer?.let { t ->
                ConsultationBar(state, t, actions)
            }
            expanded?.let { id -> state.calls[id]?.let { c -> CallCard(state, c, now, actions) } }
            for (r in rows) {
                if (r.id == expanded) continue
                CallRow(r, state.calls[r.id], state.supervisedTransfer, now, actions)
            }
            Spacer(Modifier.size(20.dp))
        }
    }
    if (drawBackdrop) {
        val expandedName = expanded?.let { state.calls[it]?.remoteUri }?.let(DgText::remotePartyName) ?: "Dringg"
        AmbientCallStageBackdrop(seed = expandedName, modifier = modifier.fillMaxSize()) { content() }
    } else {
        Box(modifier.fillMaxSize()) { content() }
    }
}

/** Always-dark ambient stage hero call view: 88 dp monogram, name/timer, SRTP pill, 3x2 controls. */
@Composable
private fun CallCard(state: AppState, c: CallInfo, now: Timestamp, actions: CallActions) {
    val stage = LocalDringgExtendedColors.current.stage
    val card = CallCardPresentation.make(c, accountTitle(state, c))
    var showKeypad by rememberSaveable(c.id.raw) { mutableStateOf(false) }
    BackHandler(enabled = showKeypad) { showKeypad = false }
    val ringing = !c.isEnded && c.state == CallState.Incoming
    // Ended cards collapse after 3 s unless a failure, a missed call or a transfer note must stay.
    card.autoDismissAfterSecs?.let { secs ->
        LaunchedEffect(c.id, c.state) {
            delay((secs * 1000).toLong())
            actions.dismiss(c.id)
        }
    }
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 8.dp).testTag("callCard"),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        InitialsBadge(
            initials = DgText.initials(card.remoteName),
            size = 88,
            colorSeed = card.remoteName,
            darkStage = true,
            ringing = ringing,
        )
        Text(
            card.remoteName,
            style = MaterialTheme.typography.headlineSmall.copy(fontWeight = FontWeight.SemiBold),
            color = stage.inkPrimary,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(top = 14.dp).semantics { heading() },
        )
        card.accountTitle?.let {
            Text(
                stringResource(R.string.call_via, DgText.sanitize(it)),
                style = MaterialTheme.typography.bodySmall,
                color = stage.inkSecondary,
            )
        }
        StatePill(
            card.state,
            modifier = Modifier.padding(top = 8.dp).semantics { liveRegion = LiveRegionMode.Polite },
            darkStage = true,
        )
        if (card.showsDuration) {
            val d = AppStatus.callDurationText(c, now) ?: "00:00"
            val durationDescription = stringResource(R.string.call_duration_a11y, d)
            Text(
                d,
                style = TabularDisplay,
                color = stage.inkPrimary,
                modifier = Modifier.padding(top = 6.dp).semantics { contentDescription = durationDescription },
            )
        }
        SecurityLine(card)
        card.transfer?.let { TransferLine(it, darkStage = true, onDismiss = { actions.dismissTransferMessage(c.id) }) }
        Spacer(Modifier.size(20.dp))
        when {
            CardAction.Answer in card.actions -> Row(
                horizontalArrangement = Arrangement.spacedBy(32.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
            ) {
                CircularStageCallButton(
                    icon = DringgIcons.CallEnd,
                    label = stringResource(R.string.action_decline),
                    container = stage.endRed,
                    contentColor = stage.onEndRed,
                    onClick = { actions.decline(c.id) },
                )
                CircularStageCallButton(
                    icon = DringgIcons.Call,
                    label = stringResource(R.string.action_answer),
                    container = stage.callGreen,
                    contentColor = stage.onCallGreen,
                    onClick = { actions.answer(c.id) },
                    modifier = Modifier.testTag("answerButton"),
                )
            }
            CardAction.Dismiss in card.actions -> OutlinedButton(
                onClick = { actions.dismiss(c.id) },
                border = BorderStroke(stage.borderWidth, stage.surfaceBorder),
                colors = ButtonDefaults.outlinedButtonColors(
                    containerColor = stage.surfaceFill,
                    contentColor = stage.inkPrimary,
                ),
            ) { Text(stringResource(R.string.action_dismiss)) }
            else -> {
                if (showKeypad) InCallKeypad(actions) else Controls(state, c, card, actions) { showKeypad = true }
                if (showKeypad) {
                    TextButton(
                        onClick = { showKeypad = false },
                        colors = ButtonDefaults.textButtonColors(contentColor = stage.inkPrimary),
                    ) { Text(stringResource(R.string.call_hide_keypad)) }
                }
                if (CardAction.HangUp in card.actions) {
                    Box(Modifier.fillMaxWidth().padding(top = 24.dp), contentAlignment = Alignment.Center) {
                        CircularStageCallButton(
                            icon = DringgIcons.CallEnd,
                            label = stringResource(R.string.call_end),
                            container = stage.endRed,
                            contentColor = stage.onEndRed,
                            onClick = { actions.hangUp(c.id) },
                            modifier = Modifier.testTag("hangUp"),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SecurityLine(card: CallCardPresentation) {
    val stage = LocalDringgExtendedColors.current.stage
    val text = listOfNotNull(card.codec, card.securityText).joinToString(" \u00B7 ")
    if (text.isEmpty()) return
    Surface(
        shape = RoundedCornerShape(50),
        color = stage.cardFill,
        border = BorderStroke(stage.borderWidth, stage.surfaceBorder),
        modifier = Modifier.padding(top = 8.dp).semantics(mergeDescendants = true) { },
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 5.dp),
        ) {
            when (card.security) {
                Security.Encrypted -> Icon(DringgIcons.Lock, null, Modifier.size(14.dp), tint = stage.okAccent)
                Security.NotEncrypted -> Icon(DringgIcons.Warning, null, Modifier.size(14.dp), tint = stage.warnAccent)
                Security.Hidden -> Unit
            }
            if (card.security != Security.Hidden) Spacer(Modifier.width(5.dp))
            Text(text, style = MaterialTheme.typography.bodySmall, color = stage.inkCaption)
        }
    }
}

@Composable
private fun TransferLine(t: TransferPresentation, darkStage: Boolean = false, onDismiss: () -> Unit) {
    NoticeRow(
        t.text,
        isError = t.kind == org.dringg.app.core.presentation.TransferKind.Failed,
        detail = t.detail,
        darkStage = darkStage,
        modifier = Modifier.padding(top = 8.dp),
        actions = if (t.isDismissible) {
            {
                TextButton(
                    onClick = onDismiss,
                    colors = if (darkStage) ButtonDefaults.textButtonColors(contentColor = Color.White) else ButtonDefaults.textButtonColors(),
                ) { Text(stringResource(R.string.action_dismiss)) }
            }
        } else null,
    )
}

/**
 * In-call controls in a 3 x 2 grid: Mute, Keypad, Speaker / Hold, Add call, Transfer; "Move" (to
 * another device) follows on a third row when the account has parking settings.
 */
@Composable
private fun Controls(state: AppState, c: CallInfo, card: CallCardPresentation, actions: CallActions, openKeypad: () -> Unit) {
    val stage = LocalDringgExtendedColors.current.stage
    val canMute = CardAction.Mute in card.actions
    val keypad = CardAction.Keypad in card.actions && Dial.dtmfTarget(state.audioFocusCall) == c.id
    val canAdd = state.canPlaceCall
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            CallControl(
                stringResource(if (card.muted) R.string.control_unmute else R.string.control_mute),
                if (card.muted) DringgIcons.MicOff else DringgIcons.Mic,
                { actions.toggleMute(c.id) },
                modifier = Modifier.weight(1f),
                enabled = canMute,
                on = card.muted,
                darkStage = true,
                stateText = stringResource(if (card.muted) R.string.control_state_on else R.string.control_state_off),
            )
            CallControl(
                stringResource(R.string.control_keypad),
                DringgIcons.Dialpad,
                openKeypad,
                modifier = Modifier.weight(1f),
                enabled = keypad,
                darkStage = true,
            )
            AudioRouteControl(
                audio = actions.audioState,
                enabled = !c.isEnded && c.state != CallState.Incoming,
                onTap = actions.onAudioTap,
                darkStage = true,
                modifier = Modifier.weight(1f).testTag("audioRouteControl"),
            )
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            val holdLocked = state.supervisedTransfer?.sourceId == c.id
            CallControl(
                stringResource(if (card.holdIsResume) R.string.control_resume else R.string.control_hold),
                if (card.holdIsResume) DringgIcons.Resume else DringgIcons.Pause,
                { actions.toggleHold(c.id) },
                modifier = Modifier.weight(1f),
                enabled = CardAction.Hold in card.actions && !holdLocked,
                on = card.holdIsResume,
                darkStage = true,
                stateText = if (card.holdIsResume) stringResource(R.string.control_state_on_hold) else null,
            )
            CallControl(
                stringResource(R.string.control_add_call),
                DringgIcons.Add,
                actions.addCall,
                modifier = Modifier.weight(1f),
                enabled = canAdd,
                darkStage = true,
                hint = if (canAdd) stringResource(R.string.hint_add_call) else pluralStringResource(R.plurals.hint_max_calls, MAX_CALLS, MAX_CALLS),
            )
            CallControl(
                stringResource(R.string.control_transfer),
                DringgIcons.Forward,
                { actions.openTransfer(c.id) },
                modifier = Modifier.weight(1f),
                enabled = card.transferEnabled && state.supervisedTransfer == null,
                darkStage = true,
            )
        }
        val move = actions.moveAction(c.id)
        if (move.shown) {
            val name = card.remoteName
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                CallControl(
                    stringResource(R.string.control_move),
                    DringgIcons.MoveToDevice,
                    { actions.openMove(c.id) },
                    modifier = Modifier.testTag("moveControl"),
                    enabled = !move.disabled,
                    darkStage = true,
                    hint = stringResource(R.string.move_call_with_a11y, name),
                )
                if (move.disabled && move.reason.isNotEmpty()) {
                    Text(
                        move.reason,
                        style = MaterialTheme.typography.bodySmall,
                        color = stage.inkSecondary,
                        modifier = Modifier.weight(1f, fill = false).testTag("moveDisabledReason"),
                    )
                }
            }
        }
    }
}

@Composable
private fun InCallKeypad(actions: CallActions) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val gap = if (maxWidth < 260.dp) 8.dp else 16.dp
        val maxKeyWidth = ((maxWidth - gap * 2) / 3).coerceAtLeast(MobileSize.TOUCH_TARGET.dp)
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            for (row in Dial.KEYS.chunked(3)) {
                Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
                    for ((digit, letters) in row) {
                        AdaptiveDialKey(
                            digit = digit,
                            letters = letters,
                            onClick = { actions.sendTone(digit) },
                            maxWidth = maxKeyWidth,
                            darkStage = true,
                            modifier = Modifier.testTag("inCallKey_$digit"),
                        )
                    }
                }
            }
        }
    }
}

/** A collapsed call (held, waiting, unfocused or ended) with its row actions. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CallRow(r: CallRowPresentation, c: CallInfo?, supervised: SupervisedTransfer?, now: Timestamp, actions: CallActions) {
    val stage = LocalDringgExtendedColors.current.stage
    Surface(
        shape = MaterialTheme.shapes.large,
        color = stage.cardFill,
        border = BorderStroke(stage.borderWidth, stage.cardBorder),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.semantics(mergeDescendants = true) { }) {
                InitialsBadge(DgText.initials(r.remoteName), colorSeed = r.remoteName, darkStage = true)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(
                        r.remoteName,
                        style = MaterialTheme.typography.titleMedium,
                        color = stage.inkPrimary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    val d = if (r.showsDuration && c != null) AppStatus.callDurationText(c, now) else null
                    if (d != null) Text(d, style = MaterialTheme.typography.bodySmall, color = stage.inkSecondary)
                    if (r.onSpeaker) Text(stringResource(R.string.call_on_speaker), style = MaterialTheme.typography.bodySmall, color = stage.okAccent)
                }
                Spacer(Modifier.width(8.dp))
                StatePill(r.state, darkStage = true)
            }
            r.transfer?.let { TransferLine(it, darkStage = true, onDismiss = { actions.dismissTransferMessage(r.id) }) }
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(top = 8.dp),
            ) {
                for (a in r.actions) {
                    val prominent = a == r.prominent
                    val (label, run) = when (a) {
                        CallRowAction.Answer -> stringResource(R.string.action_answer) to { actions.answer(r.id) }
                        CallRowAction.Decline -> stringResource(R.string.action_decline) to { actions.decline(r.id) }
                        CallRowAction.SwitchTo -> stringResource(R.string.row_switch_to) to { actions.switchTo(r.id) }
                        CallRowAction.Hold -> stringResource(R.string.control_hold) to { actions.hold(r.id) }
                        CallRowAction.Transfer -> stringResource(R.string.control_transfer) to { actions.openTransfer(r.id) }
                        CallRowAction.HangUp -> stringResource(R.string.row_end) to { actions.hangUp(r.id) }
                        CallRowAction.Dismiss -> stringResource(R.string.action_dismiss) to { actions.dismiss(r.id) }
                    }
                    val lockedSource = supervised?.sourceId == r.id && (a == CallRowAction.Hold || a == CallRowAction.SwitchTo)
                    val enabled = !lockedSource && (a != CallRowAction.Transfer || (r.transferEnabled && supervised == null))
                    val description = stringResource(R.string.row_action_a11y, label, r.remoteName)
                    if (prominent && enabled) {
                        PillButton(
                            label,
                            run,
                            if (a == CallRowAction.Answer) stage.callGreen else stage.selectedFill,
                            if (a == CallRowAction.Answer) stage.onCallGreen else stage.selectedInk,
                            Modifier.semantics { contentDescription = description },
                            minHeight = MobileSize.TOUCH_TARGET.toInt(),
                            darkStage = true,
                        )
                    } else {
                        OutlinedButton(
                            onClick = run,
                            enabled = enabled,
                            border = BorderStroke(stage.borderWidth, stage.surfaceBorder),
                            colors = ButtonDefaults.outlinedButtonColors(
                                containerColor = stage.surfaceFill,
                                contentColor = if (a == CallRowAction.HangUp || a == CallRowAction.Decline) stage.errorAccent else stage.inkPrimary,
                                disabledContainerColor = stage.disabledFill,
                                disabledContentColor = stage.disabledInk,
                            ),
                            modifier = Modifier.heightIn(min = MobileSize.TOUCH_TARGET.dp).semantics { contentDescription = description },
                        ) {
                            Text(label)
                        }
                    }
                }
            }
        }
    }
}

/** Supervised-transfer consultation bar: consultation party, held caller, phase status pill, Complete and Return actions. */
@Composable
private fun ConsultationBar(state: AppState, transfer: SupervisedTransfer, actions: CallActions) {
    val stage = LocalDringgExtendedColors.current.stage
    val stackButtons = LocalDensity.current.fontScale >= 1.5f
    val consultName = transfer.consultationId?.let { state.calls[it]?.remoteUri }?.let(DgText::remotePartyName)
        ?: DgText.sanitize(transfer.destination)
    val sourceName = state.calls[transfer.sourceId]?.remoteUri?.let(DgText::remotePartyName) ?: ""
    val phasePill = when (transfer.phase) {
        SupervisedTransferPhase.Dialing -> StatePresentation(
            text = stringResource(R.string.transfer_consultation_calling),
            color = Colors.ACCENT,
            icon = StateIcon.Spinner,
        )
        SupervisedTransferPhase.Ready -> StatePresentation(
            text = stringResource(R.string.transfer_consultation_ready),
            color = Colors.STATE_OK,
            icon = StateIcon.Static(SemanticIcon.PhoneForwarded),
        )
        SupervisedTransferPhase.Transferring -> StatePresentation(
            text = stringResource(R.string.transfer_consultation_completing),
            color = Colors.ACCENT,
            icon = StateIcon.Spinner,
        )
        SupervisedTransferPhase.Failed -> StatePresentation(
            text = stringResource(R.string.transfer_consultation_return),
            color = Colors.STATE_ERROR,
            icon = StateIcon.Static(SemanticIcon.WarningFilled),
        )
    }
    Surface(
        shape = MaterialTheme.shapes.large,
        color = stage.cardFill,
        border = BorderStroke(stage.borderWidth, stage.cardBorder),
        modifier = Modifier.fillMaxWidth().testTag("consultationBar"),
    ) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text(
                        consultName,
                        style = MaterialTheme.typography.titleMedium,
                        color = stage.inkPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (sourceName.isNotEmpty()) {
                        Text(
                            stringResource(R.string.transfer_consultation_holding, sourceName),
                            style = MaterialTheme.typography.bodySmall,
                            color = stage.inkSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                StatePill(phasePill, Modifier.semantics { liveRegion = LiveRegionMode.Polite }, darkStage = true)
            }
            val returnBtn: @Composable (Modifier) -> Unit = { m ->
                OutlinedButton(
                    onClick = { actions.cancelSupervisedTransfer(transfer.sourceId) },
                    enabled = transfer.canCancel,
                    border = BorderStroke(stage.borderWidth, stage.surfaceBorder),
                    colors = ButtonDefaults.outlinedButtonColors(
                        containerColor = stage.surfaceFill,
                        contentColor = stage.inkPrimary,
                        disabledContainerColor = stage.disabledFill,
                        disabledContentColor = stage.disabledInk,
                    ),
                    modifier = m.heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("consultationReturn"),
                ) {
                    Text(stringResource(R.string.transfer_consultation_return), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            val completeBtn: @Composable (Modifier) -> Unit = { m ->
                PillButton(
                    text = stringResource(R.string.transfer_consultation_complete),
                    onClick = { actions.completeSupervisedTransfer(transfer.sourceId) },
                    container = stage.selectedFill,
                    content = stage.selectedInk,
                    modifier = m.testTag("consultationComplete"),
                    enabled = transfer.canComplete,
                    minHeight = MobileSize.TOUCH_TARGET.toInt(),
                    darkStage = true,
                )
            }
            if (stackButtons) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                    completeBtn(Modifier.fillMaxWidth())
                    returnBtn(Modifier.fillMaxWidth())
                }
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                    returnBtn(Modifier.weight(1f))
                    completeBtn(Modifier.weight(1f))
                }
            }
        }
    }
}

/**
 * Incoming-call banner: Decline (left) / Answer (right) matching CallCard, TakeOverBanner, and IncomingCallActivity.
 * Stacks buttons vertically at large font scales (>= 1.5x).
 */
@Composable
fun IncomingCallBanner(
    b: IncomingBanner,
    onAnswer: () -> Unit,
    onDecline: () -> Unit,
    modifier: Modifier = Modifier,
    darkStage: Boolean = false,
) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val stackButtons = LocalDensity.current.fontScale >= 1.5f
    val containerColor = if (darkStage) stage.cardFill else scheme.surfaceContainerHigh
    val border = if (darkStage) {
        BorderStroke(stage.borderWidth, stage.cardBorder)
    } else {
        BorderStroke(if (extended.cardBorderWidth > 0.dp) extended.cardBorderWidth else 0.5.dp, scheme.outlineVariant)
    }
    val titleColor = if (darkStage) stage.inkPrimary else scheme.onSurface
    val subColor = if (darkStage) stage.inkSecondary else scheme.onSurfaceVariant
    val declineBg = if (darkStage) stage.endRed else extended.endRed
    val declineFg = if (darkStage) stage.onEndRed else extended.onEndRed
    val answerBg = if (darkStage) stage.callGreen else extended.callGreen
    val answerFg = if (darkStage) stage.onCallGreen else extended.onCallGreen
    Surface(
        shape = MaterialTheme.shapes.large,
        color = containerColor,
        border = border,
        shadowElevation = if (darkStage) 0.dp else 6.dp,
        modifier = modifier
            .fillMaxWidth()
            .testTag("incomingBanner")
            .semantics {
                paneTitle = b.announcement
                liveRegion = LiveRegionMode.Assertive
            },
    ) {
        Column(Modifier.padding(16.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.semantics(mergeDescendants = true) { }) {
                InitialsBadge(b.initials, colorSeed = b.caller, darkStage = darkStage)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(b.caller, style = MaterialTheme.typography.titleMedium, color = titleColor)
                    Text(b.uri, style = MaterialTheme.typography.bodySmall, color = subColor, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    b.account?.let { Text(stringResource(R.string.banner_to_account, it), style = MaterialTheme.typography.bodySmall, color = subColor) }
                }
            }
            val declineBtn: @Composable (Modifier) -> Unit = { m ->
                PillButton(
                    stringResource(R.string.action_decline), onDecline, declineBg, declineFg,
                    m.testTag("declineButton"), DringgIcons.CallEnd, minHeight = MobileSize.BANNER_BUTTON.toInt(), darkStage = darkStage,
                )
            }
            val answerBtn: @Composable (Modifier) -> Unit = { m ->
                PillButton(
                    stringResource(R.string.action_answer), onAnswer, answerBg, answerFg,
                    m.testTag("answerButton"), DringgIcons.Call, minHeight = MobileSize.BANNER_BUTTON.toInt(), darkStage = darkStage,
                )
            }
            if (stackButtons) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth().padding(top = 12.dp)) {
                    answerBtn(Modifier.fillMaxWidth())
                    declineBtn(Modifier.fillMaxWidth())
                }
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth().padding(top = 12.dp)) {
                    declineBtn(Modifier.weight(1f))
                    answerBtn(Modifier.weight(1f))
                }
            }
        }
    }
}

/** Blind / supervised transfer bottom sheet with inline contact search and multi-number selection. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun TransferSheet(
    t: TransferUi,
    onModeChange: (TransferMode) -> Unit = {},
    onContactQueryChange: (String) -> Unit = {},
    onSelectContact: (Uuid?) -> Unit = {},
    onSelectNumber: (Uuid?) -> Unit = {},
    onChange: (String) -> Unit,
    onSubmit: () -> Unit,
    onClose: () -> Unit,
) {
    val scheme = MaterialTheme.colorScheme
    ModalBottomSheet(onDismissRequest = onClose) {
        ScrollableSheetContent(Modifier.testTag("transferSheet")) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Text(
                    stringResource(R.string.transfer_title, t.remoteName),
                    style = MaterialTheme.typography.headlineSmall,
                    color = scheme.onSurface,
                    modifier = Modifier.weight(1f).semantics { heading() },
                )
                TextButton(onClick = onClose, modifier = Modifier.testTag("transferCancel")) {
                    Text(stringResource(R.string.action_cancel))
                }
            }
            TransferModeSegment(t.mode, enabled = !t.submitting, onSelect = onModeChange)
            Text(
                if (t.mode == TransferMode.Supervised) {
                    stringResource(R.string.transfer_supervised_explainer, t.remoteName)
                } else {
                    stringResource(R.string.transfer_explainer)
                },
                style = MaterialTheme.typography.bodyMedium,
                color = scheme.onSurfaceVariant,
            )
            if (t.contactsUnavailable) {
                NoticeRow(stringResource(R.string.transfer_contacts_unavailable), isError = false)
            }
            if (t.hasContacts) {
                OutlinedTextField(
                    value = t.contactQuery,
                    onValueChange = onContactQueryChange,
                    placeholder = { Text(stringResource(R.string.transfer_search_contacts)) },
                    singleLine = true,
                    enabled = !t.submitting,
                    shape = RoundedCornerShape(Radius.PILL.dp),
                    modifier = Modifier.fillMaxWidth().testTag("transferContactSearch"),
                )
                if (t.contactChoices.isEmpty()) {
                    Text(
                        stringResource(R.string.contacts_no_matches),
                        style = MaterialTheme.typography.bodySmall,
                        color = scheme.onSurfaceVariant,
                    )
                } else {
                    Surface(
                        shape = MaterialTheme.shapes.large,
                        color = scheme.surfaceContainerLow,
                        border = BorderStroke(1.dp, scheme.outlineVariant),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        // Rendered inline inside ScrollableSheetContent so there is no competing nested scroll container.
                        Column {
                            t.contactChoices.forEachIndexed { index, person ->
                                val isSelected = person.id == t.selectedContactId
                                val displayName = DgText.sanitize(person.name)
                                Column(
                                    Modifier
                                        .fillMaxWidth()
                                        .background(if (isSelected) scheme.primaryContainer.copy(alpha = 0.55f) else Color.Transparent)
                                        .clickable(enabled = !t.submitting) {
                                            onSelectContact(if (isSelected) null else person.id)
                                        }
                                        .padding(horizontal = 12.dp, vertical = 10.dp)
                                        .testTag("transferContact_${person.id}")
                                        .semantics { selected = isSelected },
                                ) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        InitialsBadge(DgText.initials(displayName), size = 34, colorSeed = displayName)
                                        Spacer(Modifier.width(10.dp))
                                        Column(Modifier.weight(1f)) {
                                            Text(
                                                displayName,
                                                style = MaterialTheme.typography.bodyLarge.copy(fontWeight = FontWeight.Medium),
                                                color = scheme.onSurface,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            if (!person.needsNumberChoice) {
                                                Text(
                                                    TransferContact.numberLabel(person.numbers[0]),
                                                    style = MaterialTheme.typography.bodySmall,
                                                    color = scheme.onSurfaceVariant,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                        if (isSelected && !person.needsNumberChoice) {
                                            Icon(DringgIcons.CheckCircle, null, Modifier.size(18.dp), tint = scheme.primary)
                                        }
                                    }
                                    if (isSelected && person.needsNumberChoice) {
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                            modifier = Modifier.padding(start = 44.dp, top = 8.dp),
                                        ) {
                                            for (entry in person.numbers) {
                                                val chosen = entry.id == t.selectedNumberId
                                                FilterChip(
                                                    selected = chosen,
                                                    onClick = { onSelectNumber(entry.id) },
                                                    enabled = !t.submitting,
                                                    leadingIcon = if (chosen) {
                                                        { Icon(DringgIcons.CheckCircle, null, Modifier.size(16.dp)) }
                                                    } else null,
                                                    label = {
                                                        Text(
                                                            TransferContact.numberLabel(entry),
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                        )
                                                    },
                                                    modifier = Modifier
                                                        .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                                                        .testTag("transferNumber_${entry.id}"),
                                                )
                                            }
                                        }
                                    }
                                }
                                if (index < t.contactChoices.lastIndex) {
                                    HorizontalDivider(color = scheme.outlineVariant)
                                }
                            }
                        }
                    }
                    if (t.contactChoicesTruncated) {
                        Text(
                            stringResource(R.string.transfer_more_contacts),
                            style = MaterialTheme.typography.bodySmall,
                            color = scheme.onSurfaceVariant,
                        )
                    }
                }
            }
            val destinationError = t.error?.let {
                if (it.detail.isNotBlank()) "${it.title}: ${it.detail}" else it.title
            }
            FormField(
                label = stringResource(R.string.field_number_or_address),
                value = t.destination,
                problem = destinationError,
                tag = "transferDestination",
                keyboard = KeyboardType.Uri,
                imeAction = ImeAction.Done,
                keyboardActions = KeyboardActions(onDone = { if (t.disabledReason == null) onSubmit() }),
                enabled = !t.submitting,
                showInlineError = false,
                labelTopPadding = 0.dp,
            ) { onChange(it) }
            t.error?.let { NoticeRow(it.title, isError = true, detail = it.detail) }
            if (t.disabledReason != null && (t.destination.isNotBlank() || t.selectedContactId != null)) {
                Text(t.disabledReason, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            }
            val submitLabel = when {
                t.submitting -> stringResource(R.string.transfer_starting)
                t.mode == TransferMode.Supervised -> stringResource(R.string.transfer_call_to_consult)
                else -> stringResource(R.string.control_transfer)
            }
            PillButton(
                text = submitLabel,
                onClick = onSubmit,
                container = scheme.primary,
                content = scheme.onPrimary,
                modifier = Modifier.fillMaxWidth().testTag("transferSubmit"),
                enabled = t.disabledReason == null,
                minHeight = MobileSize.TOUCH_TARGET.toInt(),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TransferModeSegment(selected: TransferMode, enabled: Boolean, onSelect: (TransferMode) -> Unit) {
    val items = listOf(
        TransferMode.Blind to stringResource(R.string.transfer_mode_blind),
        TransferMode.Supervised to stringResource(R.string.transfer_mode_supervised),
    )
    val stackVertically = LocalDensity.current.fontScale >= 1.5f
    if (stackVertically) {
        val scheme = MaterialTheme.colorScheme
        Column(
            modifier = Modifier.fillMaxWidth().selectableGroup().testTag("transferModeSegment"),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for ((mode, label) in items) {
                val active = mode == selected
                Surface(
                    shape = MaterialTheme.shapes.medium,
                    color = if (active) scheme.secondaryContainer else scheme.surfaceContainerLow,
                    border = BorderStroke(1.dp, if (active) scheme.primary else scheme.outline),
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                        .clip(MaterialTheme.shapes.medium)
                        .selectable(selected = active, enabled = enabled, role = Role.RadioButton) { onSelect(mode) }
                        .testTag("transferMode_${mode.name}"),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    ) {
                        if (active) Icon(DringgIcons.Check, null, Modifier.size(18.dp), tint = scheme.onSecondaryContainer)
                        Text(
                            label,
                            style = MaterialTheme.typography.labelLarge,
                            color = if (active) scheme.onSecondaryContainer else scheme.onSurface,
                        )
                    }
                }
            }
        }
    } else {
        SingleChoiceSegmentedButtonRow(
            modifier = Modifier.fillMaxWidth().heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("transferModeSegment"),
        ) {
            items.forEachIndexed { index, (mode, label) ->
                val active = mode == selected
                SegmentedButton(
                    selected = active,
                    onClick = { onSelect(mode) },
                    enabled = enabled,
                    shape = SegmentedButtonDefaults.itemShape(index, items.size),
                    modifier = Modifier.heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("transferMode_${mode.name}"),
                    label = { Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            }
        }
    }
}

/**
 * Speaker / Audio output control shared between the main in-call 3x2 grid and the restricted lock-screen call screen.
 * Toggles directly between earpiece and speaker when no external audio routes exist; adapts to "Audio" with the active
 * route icon and opens [AudioOutputSheet] when Bluetooth or wired headset routes are present.
 */
@Composable
fun AudioRouteControl(
    audio: CallAudioState,
    enabled: Boolean,
    onTap: () -> Unit,
    modifier: Modifier = Modifier,
    darkStage: Boolean = false,
) {
    val canControl = enabled && audio.canControlAudio
    val pickerMode = audio.canPickRoute
    val label = stringResource(if (pickerMode) R.string.control_audio else R.string.control_speaker)
    val icon = if (pickerMode) audioEndpointIcon(audio.activeEndpoint?.type) else DringgIcons.Speaker
    val active = canControl && (if (pickerMode) audio.isHighlighted else audio.isSpeakerOn)
    val stateText = when {
        !canControl -> null
        pickerMode -> audio.activeEndpoint?.let { audioEndpointLabel(it) }
        else -> stringResource(if (audio.isSpeakerOn) R.string.control_state_on else R.string.control_state_off)
    }
    val hint = when {
        !audio.available -> stringResource(R.string.hint_audio_routing_unavailable)
        !canControl -> stringResource(R.string.hint_audio_routing_unavailable)
        pickerMode -> stringResource(R.string.hint_audio_picker)
        else -> stringResource(R.string.hint_speaker_toggle)
    }
    CallControl(
        label = label,
        icon = icon,
        onClick = onTap,
        modifier = modifier,
        enabled = canControl,
        on = active,
        darkStage = darkStage,
        stateText = stateText,
        hint = hint,
    )
}

/** Material 3 bottom sheet for choosing between available Telecom audio output endpoints. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AudioOutputSheet(
    audio: CallAudioState,
    onSelect: (String) -> Unit,
    onClose: () -> Unit,
) {
    val scheme = MaterialTheme.colorScheme
    ModalBottomSheet(onDismissRequest = onClose) {
        ScrollableSheetContent(
            modifier = Modifier.testTag("audioOutputSheet"),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                stringResource(R.string.audio_sheet_title),
                style = MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
                modifier = Modifier
                    .padding(horizontal = 8.dp, vertical = 8.dp)
                    .semantics { heading() },
            )
            for (endpoint in audio.availableEndpoints) {
                val selected = endpoint.id == audio.activeEndpoint?.id
                val routeLabel = audioEndpointLabel(endpoint)
                Surface(
                    shape = MaterialTheme.shapes.medium,
                    color = if (selected) scheme.secondaryContainer else Color.Transparent,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 56.dp)
                            .selectable(
                                selected = selected,
                                role = Role.RadioButton,
                                onClick = { onSelect(endpoint.id) },
                            )
                            .padding(horizontal = 12.dp, vertical = 8.dp)
                            .testTag("audioRoute_${endpoint.id}"),
                    ) {
                        Icon(
                            audioEndpointIcon(endpoint.type),
                            contentDescription = null,
                            modifier = Modifier.size(24.dp),
                            tint = if (selected) scheme.onSecondaryContainer else scheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.width(16.dp))
                        Text(
                            routeLabel,
                            style = if (selected) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge,
                            color = if (selected) scheme.onSecondaryContainer else scheme.onSurface,
                            modifier = Modifier.weight(1f),
                        )
                        if (selected) {
                            Icon(
                                DringgIcons.Check,
                                contentDescription = null,
                                modifier = Modifier.size(22.dp),
                                tint = scheme.onSecondaryContainer,
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun audioEndpointIcon(type: AudioEndpointType?): ImageVector = when (type) {
    AudioEndpointType.Bluetooth -> DringgIcons.BluetoothAudio
    AudioEndpointType.WiredHeadset -> DringgIcons.Headset
    AudioEndpointType.Speaker -> DringgIcons.Speaker
    AudioEndpointType.Earpiece, AudioEndpointType.Streaming, AudioEndpointType.Unknown, null -> DringgIcons.Phone
}

@Composable
private fun audioEndpointLabel(endpoint: AudioEndpoint): String = when (endpoint.type) {
    AudioEndpointType.Earpiece -> stringResource(R.string.audio_route_earpiece)
    AudioEndpointType.Speaker -> stringResource(R.string.audio_route_speaker)
    AudioEndpointType.WiredHeadset -> stringResource(R.string.audio_route_wired_headset)
    AudioEndpointType.Bluetooth -> endpoint.name.ifBlank { stringResource(R.string.audio_route_bluetooth) }
    AudioEndpointType.Streaming, AudioEndpointType.Unknown -> endpoint.name.ifBlank { stringResource(R.string.audio_route_other) }
}

private fun accountTitle(s: AppState, c: CallInfo): String? = org.dringg.app.core.presentation.accountTitleIn(s, c)

/** "Move to device" sheet: the account's other devices, online first, then "Ring". */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MoveSheet(m: MoveUi, onToggle: (String) -> Unit, onRing: () -> Unit, onClose: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    ModalBottomSheet(onDismissRequest = onClose) {
        ScrollableSheetContent(Modifier.testTag("moveSheet")) {
            Text(
                stringResource(R.string.move_sheet_title, m.remoteName),
                style = MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
                modifier = Modifier.semantics { heading() },
            )
            Text(stringResource(R.string.move_sheet_hint), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant)
            if (m.loading) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.testTag("moveLoading").statusLiveRegion(mergeDescendants = true)) {
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.move_loading), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurface)
                }
            } else if (m.choices.isEmpty()) {
                StatusText(stringResource(R.string.move_no_devices), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurface)
            } else {
                if (m.choices.none { it.online }) {
                    StatusText(
                        stringResource(R.string.move_no_online),
                        style = MaterialTheme.typography.bodyMedium,
                        color = scheme.onSurface,
                        modifier = Modifier.testTag("moveNoOnline"),
                    )
                }
                Text(stringResource(R.string.move_devices), style = MaterialTheme.typography.titleSmall, color = scheme.onSurfaceVariant, modifier = Modifier.semantics { heading() })
                for (ch in m.choices) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                            .testTag("moveDevice_${ch.id}")
                            .toggleable(
                                value = ch.id in m.selected,
                                enabled = ch.online && !m.submitting,
                                role = Role.Checkbox,
                                onValueChange = { onToggle(ch.id) },
                            ),
                    ) {
                        Checkbox(checked = ch.id in m.selected, onCheckedChange = null, enabled = ch.online && !m.submitting)
                        Spacer(Modifier.width(8.dp))
                        Icon(
                            if (ch.isPhone) DringgIcons.Phone else DringgIcons.MoveToDevice,
                            null,
                            Modifier.size(20.dp),
                            tint = if (ch.online) scheme.onSurface else extended.inkTertiary,
                        )
                        Spacer(Modifier.width(8.dp))
                        Column(Modifier.weight(1f)) {
                            Text(ch.label, style = MaterialTheme.typography.bodyLarge, color = if (ch.online) scheme.onSurface else extended.inkTertiary)
                            Text(ch.kind, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
                        }
                    }
                }
            }
            m.error?.let { NoticeRow(it, isError = true) }
            if (m.error == null && m.disabledReason != null && !m.submitting && !m.loading && m.choices.any { it.online }) {
                Text(m.disabledReason, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            }
            SheetActionButtons(
                cancelLabel = stringResource(R.string.action_cancel),
                onCancel = onClose,
                primaryLabel = stringResource(R.string.move_ring),
                onPrimary = onRing,
                primaryEnabled = m.disabledReason == null,
                primaryTag = "moveRing",
            )
        }
    }
}

@Composable
private fun SheetActionButtons(
    cancelLabel: String,
    onCancel: () -> Unit,
    primaryLabel: String,
    onPrimary: () -> Unit,
    primaryEnabled: Boolean,
    primaryTag: String,
) {
    val scheme = MaterialTheme.colorScheme
    if (LocalDensity.current.fontScale >= 1.5f) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
            PillButton(
                primaryLabel, onPrimary, scheme.primary, scheme.onPrimary,
                Modifier.fillMaxWidth().testTag(primaryTag),
                enabled = primaryEnabled, minHeight = MobileSize.TOUCH_TARGET.toInt(),
            )
            OutlinedButton(
                onClick = onCancel,
                modifier = Modifier.fillMaxWidth().heightIn(min = MobileSize.TOUCH_TARGET.dp),
            ) { Text(cancelLabel) }
        }
    } else {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            OutlinedButton(
                onClick = onCancel,
                modifier = Modifier.weight(1f).heightIn(min = MobileSize.TOUCH_TARGET.dp),
            ) { Text(cancelLabel) }
            PillButton(
                primaryLabel, onPrimary, scheme.primary, scheme.onPrimary,
                Modifier.weight(1f).testTag(primaryTag),
                enabled = primaryEnabled, minHeight = MobileSize.TOUCH_TARGET.toInt(),
            )
        }
    }
}

/** This device's "Move to device" status: it stays after the parked call's card is gone (Cancel while offered). */
@Composable
fun HandoffStatusBanner(
    n: HandoffPresentation.Notice,
    onCancel: () -> Unit,
    modifier: Modifier = Modifier,
    darkStage: Boolean = false,
) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val (token, icon) = when (n.kind) {
        HandoffPresentation.NoticeKind.Progress, HandoffPresentation.NoticeKind.Neutral -> Colors.ACCENT to DringgIcons.Info
        HandoffPresentation.NoticeKind.Done -> Colors.STATE_OK to DringgIcons.CheckCircle
        HandoffPresentation.NoticeKind.Back -> Colors.STATE_WARN to DringgIcons.Call
        HandoffPresentation.NoticeKind.Failed -> Colors.STATE_ERROR to DringgIcons.Warning
    }
    val (accentColor, _) = stateColorsFor(token, extended, darkStage = darkStage)
    val bgColor = if (darkStage) stage.cardFill else scheme.surfaceContainerLow
    val textColor = if (darkStage) stage.inkPrimary else scheme.onSurface
    val border = if (darkStage) {
        BorderStroke(stage.borderWidth, stage.cardBorder)
    } else if (extended.cardBorderWidth > 0.dp) {
        BorderStroke(extended.cardBorderWidth, scheme.outline)
    } else null
    Surface(
        shape = MaterialTheme.shapes.medium,
        color = bgColor,
        border = border,
        modifier = modifier.fillMaxWidth().testTag("handoffBanner"),
    ) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (n.busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = accentColor)
            else Icon(icon, null, Modifier.size(18.dp), tint = accentColor)
            Spacer(Modifier.width(8.dp))
            Text(
                n.title,
                style = MaterialTheme.typography.bodyMedium,
                color = textColor,
                modifier = Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
            )
            if (n.canCancel) {
                val access = stringResource(R.string.move_cancel_a11y)
                TextButton(
                    onClick = onCancel,
                    colors = if (darkStage) ButtonDefaults.textButtonColors(contentColor = Color.White) else ButtonDefaults.textButtonColors(),
                    modifier = Modifier.testTag("handoffCancel").semantics { contentDescription = access },
                ) {
                    Text(stringResource(R.string.action_cancel))
                }
            }
        }
    }
}

/**
 * The takeover prompt of an incoming handoff: "Take over call from {device}", the caller, Decline (left) / Take over (right);
 * then "Taking over the call…" or a short outcome.
 */
@Composable
fun TakeOverBanner(
    t: HandoffPresentation.TakeOver,
    onTakeOver: () -> Unit,
    onDecline: () -> Unit,
    modifier: Modifier = Modifier,
    darkStage: Boolean = false,
) {
    if (!t.ringing) {
        val text = if (t.busy) t.text else listOf(t.outcome, t.text).filter { it.isNotEmpty() }.joinToString(" \u00B7 ")
        if (text.isEmpty()) return
        NoticeRow(text, isError = false, darkStage = darkStage, modifier = modifier.fillMaxWidth().testTag("takeOverStatus"))
        return
    }
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val stage = extended.stage
    val stackButtons = LocalDensity.current.fontScale >= 1.5f
    val containerColor = if (darkStage) stage.cardFill else scheme.surfaceContainerHigh
    val border = if (darkStage) {
        BorderStroke(stage.borderWidth, stage.cardBorder)
    } else {
        BorderStroke(if (extended.cardBorderWidth > 0.dp) extended.cardBorderWidth else 0.5.dp, scheme.outlineVariant)
    }
    val labelColor = if (darkStage) stage.infoAccent else scheme.primary
    val titleColor = if (darkStage) stage.inkPrimary else scheme.onSurface
    val subColor = if (darkStage) stage.inkSecondary else scheme.onSurfaceVariant
    val declineBg = if (darkStage) stage.endRed else extended.endRed
    val declineFg = if (darkStage) stage.onEndRed else extended.onEndRed
    val acceptBg = if (darkStage) stage.callGreen else extended.callGreen
    val acceptFg = if (darkStage) stage.onCallGreen else extended.onCallGreen
    Surface(
        shape = MaterialTheme.shapes.large,
        color = containerColor,
        border = border,
        shadowElevation = if (darkStage) 0.dp else 6.dp,
        modifier = modifier.fillMaxWidth().testTag("takeOverBanner").semantics {
            paneTitle = t.announcement
            liveRegion = LiveRegionMode.Assertive
        },
    ) {
        Column(Modifier.padding(16.dp)) {
            Text(t.label, style = MaterialTheme.typography.labelLarge, color = labelColor)
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 8.dp).semantics(mergeDescendants = true) { }) {
                InitialsBadge(DgText.initials(t.name), colorSeed = t.name, darkStage = darkStage)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(t.name, style = MaterialTheme.typography.titleMedium, color = titleColor)
                    if (t.address.isNotEmpty()) {
                        Text(t.address, style = MaterialTheme.typography.bodySmall, color = subColor, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            val declineBtn: @Composable (Modifier) -> Unit = { m ->
                PillButton(
                    stringResource(R.string.action_decline), onDecline, declineBg, declineFg,
                    m.testTag("takeOverDecline"), DringgIcons.CallEnd, minHeight = MobileSize.BANNER_BUTTON.toInt(), darkStage = darkStage,
                )
            }
            val acceptBtn: @Composable (Modifier) -> Unit = { m ->
                PillButton(
                    t.answerLabel, onTakeOver, acceptBg, acceptFg,
                    m.testTag("takeOverAccept").semantics { contentDescription = t.answerAccess },
                    DringgIcons.Call, minHeight = MobileSize.BANNER_BUTTON.toInt(), darkStage = darkStage,
                )
            }
            if (stackButtons) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth().padding(top = 12.dp)) {
                    acceptBtn(Modifier.fillMaxWidth())
                    declineBtn(Modifier.fillMaxWidth())
                }
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.fillMaxWidth().padding(top = 12.dp)) {
                    declineBtn(Modifier.weight(1f))
                    acceptBtn(Modifier.weight(1f))
                }
            }
        }
    }
}
