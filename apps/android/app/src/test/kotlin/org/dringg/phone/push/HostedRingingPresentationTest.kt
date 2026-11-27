package org.dringg.phone.push

import org.dringg.app.core.domain.Uuid
import org.junit.Assert.*
import org.junit.Test

class HostedRingingPresentationTest {
    private val id = Uuid.of(1)
    private val own = "ins_" + "1".repeat(32)
    private val pc = HostedMasterDevice("ins_" + "2".repeat(32), "Office computer", HostedDeviceKind.Desktop)
    private val connected = HostedGatewayUiState(realtimeConnected = true, installationId = own,
        presenceAccounts = setOf(id), readyAccounts = setOf(id), masterDevices = mapOf(id to pc))

    @Test fun onlyFreshEligibleOtherDestinationOffersReceiveHere() {
        val notice = HostedRingingPresentation.notice(id, connected, true)
        assertEquals(HostedRingingDestination.OtherDevice, notice.destination)
        assertEquals("Office computer", notice.deviceName)
        assertTrue(notice.canReceiveHere)
        assertFalse(HostedRingingPresentation.notice(id, connected, false).canReceiveHere)
        assertFalse(HostedRingingPresentation.notice(id, connected.copy(readyAccounts = emptySet()), true).canReceiveHere)
    }

    @Test fun pendingActionNeverChangesDestinationAndFailureRemainsVisible() {
        val pending = HostedRingingPresentation.notice(id, connected.copy(pendingMasterChanges = setOf(id)), true)
        assertEquals(HostedRingingDestination.OtherDevice, pending.destination)
        assertTrue(pending.pending)
        assertFalse(pending.canReceiveHere)
        assertEquals(HostedGatewayProblem.Network, HostedRingingPresentation.notice(id,
            connected.copy(masterChangeProblems = mapOf(id to HostedGatewayProblem.Network)), true).problem)
    }

    @Test fun staleSnapshotCannotNameAnOldMasterOrOfferSwitching() {
        val notice = HostedRingingPresentation.notice(id, connected.copy(realtimeConnected = false), true)
        assertEquals(HostedRingingDestination.Unknown, notice.destination)
        assertNull(notice.deviceName)
        assertFalse(notice.canReceiveHere)
    }

    @Test fun unverifiedAccountIsUnknownRatherThanAnObservedNullMaster() {
        assertEquals(HostedRingingDestination.Unknown, HostedRingingPresentation.notice(id, connected.copy(masterDevices = emptyMap()), true).destination)
        assertEquals(HostedRingingDestination.None, HostedRingingPresentation.notice(id, connected.copy(masterDevices = mapOf(id to null)), true).destination)
    }

    @Test fun authoritativeOwnMasterSaysHereAndOffersNoRedundantTakeover() {
        val notice = HostedRingingPresentation.notice(id, connected.copy(masterDevices = mapOf(id to pc.copy(installationId = own))), true)
        assertEquals(HostedRingingDestination.Here, notice.destination)
        assertFalse(notice.canReceiveHere)
    }
}
