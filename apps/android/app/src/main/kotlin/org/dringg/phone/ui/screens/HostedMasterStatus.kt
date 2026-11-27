package org.dringg.phone.ui.screens

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import org.dringg.app.core.domain.Uuid
import org.dringg.phone.R
import org.dringg.phone.push.HostedGatewayUiState

/** The selected account's gateway authority, independent of SIP registration and contact presence. */
@Composable
internal fun HostedMasterStatus(id: Uuid, hosted: HostedGatewayUiState) {
    val master = hosted.masterDevices[id]
    val label = when {
        !hosted.realtimeConnected || id !in hosted.masterDevices -> stringResource(R.string.hosted_master_connecting)
        master == null -> stringResource(R.string.hosted_master_none)
        else -> stringResource(R.string.hosted_master_name, master.name)
    }
    Text(label, style = MaterialTheme.typography.bodyMedium,
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
}
