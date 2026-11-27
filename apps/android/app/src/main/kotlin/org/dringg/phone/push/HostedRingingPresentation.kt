package org.dringg.phone.push

import org.dringg.app.core.domain.Uuid

enum class HostedRingingDestination { Unknown, None, Here, OtherDevice }

data class HostedRingingNotice(
    val destination: HostedRingingDestination,
    val deviceName: String?,
    val connected: Boolean,
    val canReceiveHere: Boolean,
    val pending: Boolean,
    val problem: HostedGatewayProblem?,
)

/** A server observation alone determines the destination; an action never makes an optimistic selection. */
object HostedRingingPresentation {
    fun notice(id: Uuid, state: HostedGatewayUiState, locallyReady: Boolean): HostedRingingNotice {
        val connected = state.realtimeConnected && id in state.masterDevices
        val master = state.masterDevices[id].takeIf { connected }
        val pending = id in state.pendingMasterChanges
        val destination = when {
            !connected -> HostedRingingDestination.Unknown
            master == null -> HostedRingingDestination.None
            master.installationId == state.installationId -> HostedRingingDestination.Here
            else -> HostedRingingDestination.OtherDevice
        }
        return HostedRingingNotice(destination, master?.name, connected,
            connected && locallyReady && id in state.readyAccounts && destination != HostedRingingDestination.Here && !pending,
            pending, state.masterChangeProblems[id])
    }
}
