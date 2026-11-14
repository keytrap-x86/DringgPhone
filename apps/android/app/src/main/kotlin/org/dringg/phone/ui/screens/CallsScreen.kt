package org.dringg.phone.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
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
import org.dringg.app.core.presentation.Security
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.app.core.presentation.TransferPresentation
import org.dringg.app.core.engine.MAX_CALLS
import org.dringg.app.core.state.AppState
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
                Text("No calls", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(top = 8.dp))
                Text(
                    "Calls you place or answer appear here.",
                    style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), textAlign = TextAlign.Center,
                )
            }
            return@Column
        }
        CallList.nothingOnSpeakerHint(state)?.let { NoticeRow(it, isError = false) }
        AudioNotice.make(state)?.let { n -> NoticeRow(n.text, isError = n.kind == AudioNoticeKind.Failed, detail = n.detail) }
        if (!microphoneGranted && state.liveCalls.isNotEmpty()) {
            NoticeRow(
                "Microphone access is off \u2014 the other party cannot hear you",
                isError = true,
            ) { TextButton(onClick = actions.openMicrophoneSettings) { Text("Open settings") } }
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
                Text("via ${DgText.sanitize(it)}", style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
            StatePill(card.state, Modifier.padding(top = 8.dp).semantics { liveRegion = LiveRegionMode.Polite })
            if (card.showsDuration) {
                val d = AppStatus.callDurationText(c, now) ?: "00:00"
                Text(
                    d, style = TabularDisplay, color = Colors.TEXT.color(),
                    modifier = Modifier.padding(top = 4.dp).semantics { contentDescription = "Duration $d" },
                )
            }
            SecurityLine(card)
            card.transfer?.let { TransferLine(it, onDismiss = { actions.dismissTransferMessage(c.id) }) }
            Spacer(Modifier.size(12.dp))
            when {
                CardAction.Answer in card.actions -> Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    PillButton("Decline", { actions.decline(c.id) }, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(), Modifier.weight(1f), DringgIcons.CallEnd)
                    PillButton("Answer", { actions.answer(c.id) }, Colors.STATE_OK.color(), onStateOk(), Modifier.weight(1f), DringgIcons.Call)
                }
                CardAction.Dismiss in card.actions -> OutlinedButton(onClick = { actions.dismiss(c.id) }) { Text("Dismiss") }
                else -> {
                    if (showKeypad) InCallKeypad(actions) else Controls(state, c, card, actions) { showKeypad = true }
                    if (showKeypad) TextButton(onClick = { showKeypad = false }) { Text("Hide keypad") }
                    if (CardAction.HangUp in card.actions) {
                        PillButton(
                            "End call", { actions.hangUp(c.id) }, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(),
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
    ) { if (t.isDismissible) TextButton(onClick = onDismiss) { Text("Dismiss") } }
}

/** In-call controls in a 3 x 2 grid (spec layout table): Mute, Keypad, Speaker / Hold, Add call, Transfer. */
@Composable
private fun Controls(state: AppState, c: CallInfo, card: CallCardPresentation, actions: CallActions, openKeypad: () -> Unit) {
    val canMute = CardAction.Mute in card.actions
    val keypad = CardAction.Keypad in card.actions && Dial.dtmfTarget(state.audioFocusCall) == c.id
    val canAdd = state.canPlaceCall
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CallControl(
                if (card.muted) "Unmute" else "Mute", if (card.muted) DringgIcons.MicOff else DringgIcons.Mic,
                { actions.toggleMute(c.id) }, enabled = canMute, on = card.muted, stateText = if (card.muted) "on" else "off",
            )
            CallControl("Keypad", DringgIcons.Dialpad, openKeypad, enabled = keypad)
            CallControl(
                "Speaker", DringgIcons.Speaker, {}, enabled = false,
                hint = "Audio routing (speaker, Bluetooth) comes with the system call integration.",
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CallControl(
                if (card.holdIsResume) "Resume" else "Hold", if (card.holdIsResume) DringgIcons.Resume else DringgIcons.Pause,
                { actions.toggleHold(c.id) }, enabled = CardAction.Hold in card.actions,
                on = card.holdIsResume, stateText = if (card.holdIsResume) "on hold" else null,
            )
            CallControl(
                "Add call", DringgIcons.Add, actions.addCall, enabled = canAdd,
                hint = if (canAdd) "Returns to the keypad to place another call." else "Maximum of $MAX_CALLS calls reached.",
            )
            CallControl("Transfer", DringgIcons.Forward, { actions.openTransfer(c.id) }, enabled = card.transferEnabled)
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
                    if (r.onSpeaker) Text("On speaker", style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
                }
                StatePill(r.state)
            }
            r.transfer?.let { TransferLine(it, onDismiss = { actions.dismissTransferMessage(r.id) }) }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
                for (a in r.actions) {
                    val prominent = a == r.prominent
                    val (label, run) = when (a) {
                        CallRowAction.Answer -> "Answer" to { actions.answer(r.id) }
                        CallRowAction.Decline -> "Decline" to { actions.decline(r.id) }
                        CallRowAction.SwitchTo -> "Switch to this call" to { actions.switchTo(r.id) }
                        CallRowAction.Hold -> "Hold" to { actions.hold(r.id) }
                        CallRowAction.Transfer -> "Transfer" to { actions.openTransfer(r.id) }
                        CallRowAction.HangUp -> "End" to { actions.hangUp(r.id) }
                        CallRowAction.Dismiss -> "Dismiss" to { actions.dismiss(r.id) }
                    }
                    val enabled = a != CallRowAction.Transfer || r.transferEnabled
                    val description = "$label, ${r.remoteName}"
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
                    b.account?.let { Text("to $it", style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color()) }
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 12.dp)) {
                PillButton(
                    "Answer", onAnswer, Colors.STATE_OK.color(), onStateOk(),
                    Modifier.weight(1f).testTag("answerButton"), DringgIcons.Call, minHeight = MobileSize.BANNER_BUTTON.toInt(),
                )
                PillButton(
                    "Decline", onDecline, Colors.DESTRUCTIVE.color(), Colors.ON_DESTRUCTIVE.color(),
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
            Text("Transfer ${t.remoteName}", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
            Text(
                "The other party is asked to call this number or address (blind transfer). Your call ends when it succeeds.",
                style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(),
            )
            OutlinedTextField(
                value = t.destination,
                onValueChange = onChange,
                label = { Text("Number or address") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
                modifier = Modifier.fillMaxWidth().testTag("transferDestination"),
            )
            t.error?.let { NoticeRow(it.title, isError = true, detail = it.detail) }
            if (t.disabledReason != null && t.destination.isNotBlank()) {
                Text(t.disabledReason, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedButton(onClick = onClose, modifier = Modifier.weight(1f)) { Text("Cancel") }
                PillButton(
                    "Transfer", onSubmit, Colors.ACCENT.color(), Colors.ON_ACCENT.color(), Modifier.weight(1f),
                    enabled = t.disabledReason == null, minHeight = MobileSize.TOUCH_TARGET.toInt(),
                )
            }
        }
    }
}

private fun accountTitle(s: AppState, c: CallInfo): String? = org.dringg.app.core.presentation.accountTitleIn(s, c)
