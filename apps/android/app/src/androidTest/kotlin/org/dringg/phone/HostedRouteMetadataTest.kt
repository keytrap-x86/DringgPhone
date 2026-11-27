package org.dringg.phone

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.InMemorySecretStore
import org.dringg.phone.push.GatewayRoute
import org.dringg.phone.push.HostedCreatedAccount
import org.dringg.phone.push.HostedGatewayVault
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class HostedRouteMetadataTest {
    @Test fun adoptedAvailabilityScopeSurvivesPersistenceAndLegacyRoutesRemainManaged() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val directory = File(context.cacheDir, "route-metadata-fixture-${System.nanoTime()}")
        val sessions = InMemorySecretStore()
        val accounts = InMemorySecretStore()
        val id = Uuid.of(73)
        try {
            File(directory, "accounts").mkdirs()
            File(directory, "accounts/$id.pw").writeText("fixture-index")
            val vault = HostedGatewayVault(directory, sessions, accounts)
            val created = HostedCreatedAccount("acc_" + "3".repeat(32), 1,
                GatewayRoute("dgp_" + "4".repeat(32), "phone.dringg.com:5061", "fixture-generated-secret"), localAvailabilityOnly = true)
            vault.saveRoute(id, created)
            vault.saveAvailability(id, false, false)
            val restored = HostedGatewayVault(directory, sessions, accounts).routes().getValue(id)
            assertTrue(restored.localAvailabilityOnly)
            assertFalse(restored.desiredEnabled)
            assertFalse(vault.route(id)!!.desiredEnabled)
            val legacy = JSONObject(accounts.password(id)!!).apply { remove("local_availability_only") }
            accounts.setPassword(legacy.toString(), id)
            assertFalse(vault.routes().getValue(id).localAvailabilityOnly)
        } finally { directory.deleteRecursively() }
    }
}
