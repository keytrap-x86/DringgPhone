package org.dringg.phone.ui.screens

import androidx.compose.ui.res.stringResource
import org.dringg.phone.R
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallInfo
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AudioNotice
import org.dringg.app.core.presentation.AudioNoticeKind
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.presentation.CallList
import org.dringg.app.core.presentation.CallRowAction
import org.dringg.app.core.presentation.CallRowPresentation
import org.dringg.app.core.presentation.CardAction
import org.dringg.app.core.presentation.Dial
import org.dringg.app.core.presentation.IncomingBanner
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.presentation.MoveAction
import org.dringg.app.core.presentation.Security
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.state.AppState
import org.dringg.phone.telecom.AudioEndpoint
import org.dringg.phone.telecom.AudioEndpointType
import org.dringg.phone.telecom.CallAudioState
import org.dringg.phone.ui.MoveUi
import org.dringg.phone.ui.TransferUi
import org.dringg.phone.ui.components.CallControl
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.TabularDisplay
import org.dringg.phone.ui.theme.color
import org.dringg.phone.ui.theme.onStateOk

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
    /** Live Telecom audio-routing state and actions. */
    val audioState: CallAudioState = CallAudioState.Unavailable,
    val onAudioTap: () -> Unit = {},
    val dismissAudioError: () -> Unit = {},
)

@Composable
fun CallsScreen(state: AppState, now: Timestamp, microphoneGranted: Boolean, actions: CallActions, modifier: Modifier = Modifier) {
    val rows = CallList.rows(state)
    val expanded = CallList.expandedCallId(state)
    Column(
        modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Spacer(Modifier.size(4.dp))
        if (rows.isEmpty()) {
            Column(Modifier.fillMaxWidth().padding(top = 48.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(DringgIcons.Call, null, Modifier.size(40.dp), tint = Colors.TEXT_TERTIARY.color())
                Text(stringResource(R.string.calls_empty_title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(top = 8.dp))
                Text(
                    stringResource(R.string.calls_empty_body),
                    style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), textAlign = TextAlign.Center,
                )
            }
            return@Column
        }
        CallList.nothingOnSpeakerHint(state)?.let { NoticeRow(it, isError = false) }
        AudioNotice.make(state)?.let { n -> NoticeRow(n.text, isError = n.kind == AudioNoticeKind.Failed, detail = n.detail) }
        if (actions.audioState.switchFailed && state.liveCalls.isNotEmpty()) {
            NoticeRow(
                stringResource(R.string.audio_switch_failed),
                isError = true,
                modifier = Modifier.fillMaxWidth().testTag("audioSwitchError"),
            ) { TextButton(onClick = actions.dismissAudioError) { Text(stringResource(R.string.action_dismiss)) } }
        }
        if (!microphoneGranted && state.liveCalls.isNotEmpty()) {
            NoticeRow(
                stringResource(R.string.mic_off_notice),
                isError = true,
            ) { TextButton(onClick = actions.openMicrophoneSettings) { Text(stringResource(R.string.action_open_settings)) } }
        }
        expanded?.let { id -> state.calls[id]?.let { c -> CallCard(state, c, now, actions) } }
        for (r in rows) {
            if (r.id == expanded) continue
            CallRow(r, state.calls[r.id], now, actions)
        }
        Spacer(Modifier.size(16.dp))
    }
}

/** The expanded call: initials, name, state pill, duration, codec + lock, transfer progress, controls (spec 8). */
@Composable
private fun CallCard(state: AppState, c: CallInfo, now: Timestamp, actions: CallActions) {
    val card = CallCardPresentation.make(c, accountTitle(state, c))
    var showKeypad by rememberSaveable(c.id.raw) { mutableStateOf(false) }
    // Ended cards collapse after 3 s unless a failure, a missed call or a transfer note must stay.
    card.autoDismissAfterSecs?.let { secs ->
        LaunchedEffect(c.id, c.state) {
            delay((secs * 1000).toLong())
            actions.dismiss(c.id)
        }
    }
    Surface(shape = RoundedCornerShape(20.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth().testTag("callCard")) {
        Column(Modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            InitialsBadge(DgText.initials(card.remoteName), size = 64)
            Text(
                card.remoteName, style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 8.dp).semantics { heading() },
            )
            card.accountTitle?.let {
                Text(stringResource(R.string.call_via, DgText.sanitize(it)), style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
            StatePill(card.state, Modifier.padding(top = 8.dp).semantics { liveRegion = LiveRegionMode.Polite })
            if (card.showsDuration) {
                val d = AppStatus.callDurationText(c, now) ?: "00:00"
                val durationDescription = stringResource(R.string.call_duration_a11y, d)
                Text(
                    d, style = TabularDisplay, color = Colors.TEXT.color(),
                    modifier = Modifier.padding(top = 4.dp).semantics { contentDescription = durationDescription },
                )
            }
            SecurityLine(card)
            card.transfer?.let { TransferLine(it, onDismiss = { actions.dismissTransferMessage(c.id) }) }
            Spacer(Modifier.size(12.dp))
            when {
                CardAction.Answer in card.actions -> Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    PillButton(stringResource(R.string.action_decline), { actions.decline(c.id) }, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(), Modifier.weight(1f), DringgIcons.CallEnd)
                    PillButton(stringResource(R.string.action_answer), { actions.answer(c.id) }, Colors.STATE_OK.color(), onStateOk(), Modifier.weight(1f), DringgIcons.Call)
                }
                CardAction.Dismiss in card.actions -> OutlinedButton(onClick = { actions.dismiss(c.id) }) { Text(stringResource(R.string.action_dismiss)) }
                else -> {
                    if (showKeypad) InCallKeypad(actions) else Controls(state, c, card, actions) { showKeypad = true }
                    if (showKeypad) TextButton(onClick = { showKeypad = false }) { Text(stringResource(R.string.call_hide_keypad)) }
                    if (CardAction.HangUp in card.actions) {
                        PillButton(
                            stringResource(R.string.call_end), { actions.hangUp(c.id) }, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(),
                            Modifier.fillMaxWidth().padding(top = 12.dp).testTag("hangUp"), DringgIcons.CallEnd,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SecurityLine(card: CallCardPresentation) {
    val text = listOfNotNull(card.codec, card.securityText).joinToString(" \u00B7 ")
    if (text.isEmpty()) return
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp).semantics(mergeDescendants = true) { }) {
        when (card.security) {
            Security.Encrypted -> Icon(DringgIcons.Lock, null, Modifier.size(16.dp), tint = Colors.STATE_OK.color())
            Security.NotEncrypted -> Icon(DringgIcons.Warning, null, Modifier.size(16.dp), tint = Colors.STATE_WARN.color())
            Security.Hidden -> Unit
        }
        Spacer(Modifier.width(4.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
    }
}

@Composable
private fun TransferLine(t: TransferPresentation, onDismiss: () -> Unit) {
    NoticeRow(
        t.text,
        isError = t.kind == org.dringg.app.core.presentation.TransferKind.Failed,
        detail = t.detail,
        modifier = Modifier.padding(top = 8.dp),
    ) { if (t.isDismissible) TextButton(onClick = onDismiss) { Text(stringResource(R.string.action_dismiss)) } }
}

/**
 * In-call controls in a 3 x 2 grid (spec layout table): Mute, Keypad, Speaker / Hold, Add call, Transfer; "Move" (to
 * another device) follows Transfer on a third row when the account has parking settings, disabled with its reason otherwise.
 */
@Composable
private fun Controls(state: AppState, c: CallInfo, card: CallCardPresentation, actions: CallActions, openKeypad: () -> Unit) {
    val canMute = CardAction.Mute in card.actions
    val keypad = CardAction.Keypad in card.actions && Dial.dtmfTarget(state.audioFocusCall) == c.id
    val canAdd = state.canPlaceCall
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CallControl(
                stringResource(if (card.muted) R.string.control_unmute else R.string.control_mute), if (card.muted) DringgIcons.MicOff else DringgIcons.Mic,
                { actions.toggleMute(c.id) }, enabled = canMute, on = card.muted, stateText = stringResource(if (card.muted) R.string.control_state_on else R.string.control_state_off),
            )
            CallControl(stringResource(R.string.control_keypad), DringgIcons.Dialpad, openKeypad, enabled = keypad)
            AudioRouteControl(
                audio = actions.audioState,
                enabled = !c.isEnded && c.state != CallState.Incoming,
                onTap = actions.onAudioTap,
                modifier = Modifier.testTag("audioRouteControl"),
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CallControl(
                stringResource(if (card.holdIsResume) R.string.control_resume else R.string.control_hold), if (card.holdIsResume) DringgIcons.Resume else DringgIcons.Pause,
                { actions.toggleHold(c.id) }, enabled = CardAction.Hold in card.actions,
                on = card.holdIsResume, stateText = if (card.holdIsResume) stringResource(R.string.control_state_on_hold) else null,
            )
            CallControl(
                stringResource(R.string.control_add_call), DringgIcons.Add, actions.addCall, enabled = canAdd,
                hint = if (canAdd) stringResource(R.string.hint_add_call) else pluralStringResource(R.plurals.hint_max_calls, MAX_CALLS, MAX_CALLS),
            )
            CallControl(stringResource(R.string.control_transfer), DringgIcons.Forward, { actions.openTransfer(c.id) }, enabled = card.transferEnabled)
        }
        val move = actions.moveAction(c.id)
        if (move.shown) {
            val name = card.remoteName
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                CallControl(
                    stringResource(R.string.control_move), DringgIcons.MoveToDevice, { actions.openMove(c.id) },
                    modifier = Modifier.testTag("moveControl"), enabled = !move.disabled,
                    hint = stringResource(R.string.move_call_with_a11y, name),
                )
                if (move.disabled && move.reason.isNotEmpty()) {
                    Text(move.reason, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(),
                        modifier = Modifier.weight(1f, fill = false).testTag("moveDisabledReason"))
                }
            }
        }
    }
}

@Composable
private fun InCallKeypad(actions: CallActions) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        for (row in Dial.KEYS.chunked(3)) {
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                for ((digit, letters) in row) {
                    OutlinedButton(
                        onClick = { actions.sendTone(digit) },
                        shape = RoundedCornerShape(50),
                        modifier = Modifier.size(MobileSize.DIAL_KEY.dp).semantics { contentDescription = Dial.accessibilityLabel(digit, letters) },
                    ) { Text(digit.toString(), style = MaterialTheme.typography.titleMedium) }
                }
            }
        }
    }
}

/** A collapsed call (held, waiting, unfocused or ended) with its row actions. */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
private fun CallRow(r: CallRowPresentation, c: CallInfo?, now: Timestamp, actions: CallActions) {
    Surface(shape = RoundedCornerShape(14.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.semantics(mergeDescendants = true) { }) {
                InitialsBadge(DgText.initials(r.remoteName))
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(r.remoteName, style = MaterialTheme.typography.titleMedium, maxLines = 2)
                    val d = if (r.showsDuration && c != null) AppStatus.callDurationText(c, now) else null
                    if (d != null) Text(d, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
                    if (r.onSpeaker) Text(stringResource(R.string.call_on_speaker), style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
                }
                StatePill(r.state)
            }
            r.transfer?.let { TransferLine(it, onDismiss = { actions.dismissTransferMessage(r.id) }) }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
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
                    val enabled = a != CallRowAction.Transfer || r.transferEnabled
                    val description = stringResource(R.string.row_action_a11y, label, r.remoteName)
                    if (prominent) {
                        PillButton(
                            label, run,
                            if (a == CallRowAction.Answer) Colors.STATE_OK.color() else Colors.ACCENT.color(),
                            if (a == CallRowAction.Answer) onStateOk() else Colors.ON_ACCENT.color(),
                            Modifier.semantics { contentDescription = description }, minHeight = MobileSize.TOUCH_TARGET.toInt(),
                        )
                    } else {
                        OutlinedButton(onClick = run, enabled = enabled, modifier = Modifier.semantics { contentDescription = description }) {
                            Text(label, color = if (a == CallRowAction.HangUp || a == CallRowAction.Decline) Colors.DESTRUCTIVE.color() else Colors.TEXT.color())
                        }
                    }
                }
            }
        }
    }
}

/** The incoming-call banner (spec 7): raised surface, initials, caller, Answer (state-ok) and Decline (destructive). */
@Composable
fun IncomingCallBanner(b: IncomingBanner, onAnswer: () -> Unit, onDecline: () -> Unit, modifier: Modifier = Modifier) {
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = Colors.SURFACE_RAISED.color(),
        shadowElevation = 8.dp,
        modifier = modifier
            .fillMaxWidth()
            .testTag("incomingBanner")
            .semantics {
                paneTitle = b.announcement
                liveRegion = LiveRegionMode.Assertive
            },
    ) {
        Column(Modifier.padding(16.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.semantics(mergeDescendants = true) { contentDescription = b.announcement }) {
                InitialsBadge(b.initials)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(b.caller, style = MaterialTheme.typography.titleMedium)
                    Text(b.uri, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), maxLines = 1)
                    b.account?.let { Text(stringResource(R.string.banner_to_account, it), style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color()) }
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 12.dp)) {
                PillButton(
                    stringResource(R.string.action_answer), onAnswer, Colors.STATE_OK.color(), onStateOk(),
                    Modifier.weight(1f).testTag("answerButton"), DringgIcons.Call, minHeight = MobileSize.BANNER_BUTTON.toInt(),
                )
                PillButton(
                    stringResource(R.string.action_decline), onDecline, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(),
                    Modifier.weight(1f).testTag("declineButton"), DringgIcons.CallEnd, minHeight = MobileSize.BANNER_BUTTON.toInt(),
                )
            }
        }
    }
}

/** Blind-transfer bottom sheet (spec 9, U-04). The core validates the destination; its error shows inline. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TransferSheet(t: TransferUi, onChange: (String) -> Unit, onSubmit: () -> Unit, onClose: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onClose) {
        Column(Modifier.padding(horizontal = MobileSize.GUTTER.dp).padding(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.transfer_title, t.remoteName), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
            Text(
                stringResource(R.string.transfer_explainer),
                style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(),
            )
            OutlinedTextField(
                value = t.destination,
                onValueChange = onChange,
                label = { Text(stringResource(R.string.field_number_or_address)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
                modifier = Modifier.fillMaxWidth().testTag("transferDestination"),
            )
            t.error?.let { NoticeRow(it.title, isError = true, detail = it.detail) }
            if (t.disabledReason != null && t.destination.isNotBlank()) {
                Text(t.disabledReason, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedButton(onClick = onClose, modifier = Modifier.weight(1f)) { Text(stringResource(R.string.action_cancel)) }
                PillButton(
                    stringResource(R.string.control_transfer), onSubmit, Colors.ACCENT.color(), Colors.ON_ACCENT.color(), Modifier.weight(1f),
                    enabled = t.disabledReason == null, minHeight = MobileSize.TOUCH_TARGET.toInt(),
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
    ModalBottomSheet(onDismissRequest = onClose) {
        Column(
            Modifier
                .padding(horizontal = MobileSize.GUTTER.dp)
                .padding(bottom = 24.dp)
                .testTag("audioOutputSheet"),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                stringResource(R.string.audio_sheet_title),
                style = MaterialTheme.typography.headlineSmall,
                modifier = Modifier
                    .padding(horizontal = 8.dp, vertical = 8.dp)
                    .semantics { heading() },
            )
            for (endpoint in audio.availableEndpoints) {
                val selected = endpoint.id == audio.activeEndpoint?.id
                val routeLabel = audioEndpointLabel(endpoint)
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = if (selected) Colors.ACCENT_SUBTLE.color() else Color.Transparent,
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
                            tint = if (selected) Colors.ACCENT.color() else Colors.TEXT_SECONDARY.color(),
                        )
                        Spacer(Modifier.width(16.dp))
                        Text(
                            routeLabel,
                            style = if (selected) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge,
                            color = Colors.TEXT.color(),
                            modifier = Modifier.weight(1f),
                        )
                        if (selected) {
                            Icon(
                                DringgIcons.Check,
                                contentDescription = null,
                                modifier = Modifier.size(22.dp),
                                tint = Colors.ACCENT.color(),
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

/** "Move to device" sheet (same pattern as the transfer sheet): the account's other devices, online first, then "Ring". */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MoveSheet(m: MoveUi, onToggle: (String) -> Unit, onRing: () -> Unit, onClose: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onClose) {
        Column(Modifier.padding(horizontal = MobileSize.GUTTER.dp).padding(bottom = 24.dp).testTag("moveSheet"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.move_sheet_title, m.remoteName), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
            Text(stringResource(R.string.move_sheet_hint), style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color())
            if (m.loading) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.testTag("moveLoading")) {
                    androidx.compose.material3.CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.move_loading), style = MaterialTheme.typography.bodyMedium)
                }
            } else if (m.choices.isEmpty()) {
                Text(stringResource(R.string.move_no_devices), style = MaterialTheme.typography.bodyMedium)
            } else {
                if (m.choices.none { it.online }) Text(stringResource(R.string.move_no_online), style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.testTag("moveNoOnline"))
                Text(stringResource(R.string.move_devices), style = MaterialTheme.typography.titleSmall, modifier = Modifier.semantics { heading() })
                for (ch in m.choices) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().testTag("moveDevice_${ch.id}")
                            .toggleable(
                                value = ch.id in m.selected, enabled = ch.online && !m.submitting,
                                role = androidx.compose.ui.semantics.Role.Checkbox, onValueChange = { onToggle(ch.id) },
                            ),
                    ) {
                        androidx.compose.material3.Checkbox(checked = ch.id in m.selected, onCheckedChange = null, enabled = ch.online && !m.submitting)
                        Spacer(Modifier.width(8.dp))
                        Icon(if (ch.isPhone) DringgIcons.Phone else DringgIcons.MoveToDevice, null, Modifier.size(20.dp),
                            tint = if (ch.online) Colors.TEXT.color() else Colors.TEXT_TERTIARY.color())
                        Spacer(Modifier.width(8.dp))
                        Column(Modifier.weight(1f)) {
                            Text(ch.label, style = MaterialTheme.typography.bodyLarge, color = if (ch.online) Colors.TEXT.color() else Colors.TEXT_TERTIARY.color())
                            Text(ch.kind, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
                        }
                    }
                }
            }
            m.error?.let { NoticeRow(it, isError = true) }
            if (m.error == null && m.disabledReason != null && !m.submitting && !m.loading && m.choices.any { it.online }) {
                Text(m.disabledReason, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedButton(onClick = onClose, modifier = Modifier.weight(1f)) { Text(stringResource(R.string.action_cancel)) }
                PillButton(
                    stringResource(R.string.move_ring), onRing, Colors.ACCENT.color(), Colors.ON_ACCENT.color(), Modifier.weight(1f).testTag("moveRing"),
                    enabled = m.disabledReason == null, minHeight = MobileSize.TOUCH_TARGET.toInt(),
                )
            }
        }
    }
}

/** This device's "Move to device" status: it stays after the parked call's card is gone (Cancel while offered). */
@Composable
fun HandoffStatusBanner(n: HandoffPresentation.Notice, onCancel: () -> Unit, modifier: Modifier = Modifier) {
    val (token, icon) = when (n.kind) {
        HandoffPresentation.NoticeKind.Progress, HandoffPresentation.NoticeKind.Neutral -> Colors.ACCENT to DringgIcons.Info
        HandoffPresentation.NoticeKind.Done -> Colors.STATE_OK to DringgIcons.CheckCircle
        HandoffPresentation.NoticeKind.Back -> Colors.STATE_WARN to DringgIcons.Call
        HandoffPresentation.NoticeKind.Failed -> Colors.STATE_ERROR to DringgIcons.Warning
    }
    Surface(shape = RoundedCornerShape(14.dp), color = Colors.SURFACE.color(), modifier = modifier.fillMaxWidth().testTag("handoffBanner")) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (n.busy) androidx.compose.material3.CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = token.color())
            else Icon(icon, null, Modifier.size(18.dp), tint = token.color())
            Spacer(Modifier.width(8.dp))
            Text(n.title, style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT.color(),
                modifier = Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite })
            if (n.canCancel) {
                val access = stringResource(R.string.move_cancel_a11y)
                TextButton(onClick = onCancel, modifier = Modifier.testTag("handoffCancel").semantics { contentDescription = access }) {
                    Text(stringResource(R.string.action_cancel))
                }
            }
        }
    }
}

/**
 * The takeover prompt of an incoming handoff, in the incoming-call banner's place and form: "Take over call from
 * {device}", the caller, Take over / Decline; then "Taking over the call…" or a short outcome.
 */
@Composable
fun TakeOverBanner(t: HandoffPresentation.TakeOver, onTakeOver: () -> Unit, onDecline: () -> Unit, modifier: Modifier = Modifier) {
    if (!t.ringing) {
        val text = if (t.busy) t.text else listOf(t.outcome, t.text).filter { it.isNotEmpty() }.joinToString(" \u00B7 ")
        if (text.isEmpty()) return
        NoticeRow(text, isError = false, modifier = modifier.fillMaxWidth().testTag("takeOverStatus"))
        return
    }
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = Colors.SURFACE_RAISED.color(),
        shadowElevation = 8.dp,
        modifier = modifier.fillMaxWidth().testTag("takeOverBanner").semantics {
            paneTitle = t.announcement
            liveRegion = LiveRegionMode.Assertive
        },
    ) {
        Column(Modifier.padding(16.dp)) {
            Text(t.label, style = MaterialTheme.typography.labelLarge, color = Colors.ACCENT.color())
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 8.dp).semantics(mergeDescendants = true) { contentDescription = t.announcement }) {
                InitialsBadge(DgText.initials(t.name))
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(t.name, style = MaterialTheme.typography.titleMedium)
                    if (t.address.isNotEmpty()) Text(t.address, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), maxLines = 1)
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 12.dp)) {
                PillButton(
                    stringResource(R.string.action_decline), onDecline, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(),
                    Modifier.weight(1f).testTag("takeOverDecline"), DringgIcons.CallEnd, minHeight = MobileSize.BANNER_BUTTON.toInt(),
                )
                PillButton(
                    t.answerLabel, onTakeOver, Colors.STATE_OK.color(), onStateOk(),
                    Modifier.weight(1f).testTag("takeOverAccept").semantics { contentDescription = t.answerAccess }, DringgIcons.Call,
                    minHeight = MobileSize.BANNER_BUTTON.toInt(),
                )
            }
        }
    }
}
