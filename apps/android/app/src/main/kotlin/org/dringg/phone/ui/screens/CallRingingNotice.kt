package org.dringg.phone.ui.screens

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.Colors
import org.dringg.app.core.domain.Uuid
import org.dringg.phone.R
import org.dringg.phone.push.HostedGatewayProblem
import org.dringg.phone.push.HostedGatewayUiState
import org.dringg.phone.push.HostedRingingDestination
import org.dringg.phone.push.HostedRingingPresentation
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.color

@Composable
internal fun CallRingingNotice(id: Uuid, hosted: HostedGatewayUiState, locallyReady: Boolean,
    receiveHere: () -> Unit, automatic: () -> Unit) {
    val notice = HostedRingingPresentation.notice(id, hosted, locallyReady)
    var menuOpen by remember(id, notice.connected, notice.pending) { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(top = 8.dp).testTag("ringingNotice_$id")) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Icon(DringgIcons.Call, stringResource(if (notice.connected) R.string.ringing_realtime_connected
                else R.string.ringing_realtime_unavailable),
                tint = if (notice.destination == HostedRingingDestination.Here) Colors.STATE_OK.color()
                    else Colors.TEXT_TERTIARY.color(),
                modifier = Modifier.padding(end = 8.dp).size(16.dp))
            Column(Modifier.weight(1f).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }) {
                if (notice.connected) Text(stringResource(if (notice.pending) R.string.ringing_updating else R.string.ringing_receiving_calls),
                    style = MaterialTheme.typography.labelSmall, color = Colors.TEXT_SECONDARY.color(),
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(when (notice.destination) {
                    HostedRingingDestination.Unknown -> stringResource(R.string.ringing_reconnecting)
                    HostedRingingDestination.None -> stringResource(R.string.ringing_no_device)
                    HostedRingingDestination.Here -> stringResource(R.string.ringing_this_device)
                    HostedRingingDestination.OtherDevice -> notice.deviceName.orEmpty()
                }, style = MaterialTheme.typography.bodyMedium,
                    color = if (notice.connected) Colors.TEXT.color() else Colors.TEXT_SECONDARY.color(),
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.testTag("ringingDestination_$id"))
            }
            if (notice.canReceiveHere) {
                val receiveLabel = stringResource(R.string.ringing_receive_here)
                TextButton(onClick = receiveHere,
                    modifier = Modifier.heightIn(min = 48.dp).widthIn(max = 144.dp).testTag("receiveCallsHere_$id")) {
                    Text(stringResource(R.string.ringing_receive_here_short), style = MaterialTheme.typography.labelLarge,
                        modifier = Modifier.clearAndSetSemantics { contentDescription = receiveLabel })
                }
            }
            if (notice.connected && !notice.pending) Box {
                IconButton(onClick = { menuOpen = true }, modifier = Modifier.size(48.dp).testTag("ringingOptions_$id")) {
                    Icon(Icons.Filled.MoreVert, stringResource(R.string.ringing_options),
                        tint = Colors.TEXT_SECONDARY.color(), modifier = Modifier.size(20.dp))
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    DropdownMenuItem(text = { Text(stringResource(R.string.ringing_automatic)) },
                        onClick = { menuOpen = false; automatic() },
                        modifier = Modifier.testTag("automaticRinging_$id"))
                }
            }
        }
        if (notice.connected) notice.problem?.let { problem ->
            Text(stringResource(when (problem) {
                HostedGatewayProblem.AccountDisabled, HostedGatewayProblem.DeviceNotReady -> R.string.ringing_device_not_ready
                HostedGatewayProblem.CallInProgress -> R.string.ringing_finish_calls
                HostedGatewayProblem.GatewayRouteRequired -> R.string.ringing_route_required
                else -> R.string.ringing_switch_failed
            }), color = Colors.STATE_ERROR.color(), style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(start = 24.dp, top = 2.dp).semantics { liveRegion = LiveRegionMode.Polite })
        }
    }
}
