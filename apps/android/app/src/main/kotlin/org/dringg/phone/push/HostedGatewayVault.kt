package org.dringg.phone.push

import android.content.Context
import java.io.File
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.platform.SecretStore
import org.dringg.phone.security.AesGcmCipherBox
import org.dringg.phone.security.AndroidKeystoreKey
import org.dringg.phone.security.FileSecretStore
import org.json.JSONObject

/** All gateway metadata and credentials are encrypted together in atomic, app-private no-backup records. */
class HostedGatewayVault(private val directory: File, private val sessions: SecretStore, private val accounts: SecretStore) : HostedGatewayStorage {
    override fun removeDeprecatedDeviceSetup() = write { sessions.deletePassword(Uuid.of(2)) }
    override fun session(): HostedGatewaySession? = sessions.password(SESSION)?.let { raw -> read {
        val json = JSONObject(raw)
        if (json.getInt("version") != 1 || json.getString("kind") != "session") fail()
        HostedGatewaySession(json.getString("installation"), json.getString("tenant"), json.getString("bearer"))
    } }

    override fun saveSession(session: HostedGatewaySession) = write {
        sessions.setPassword(JSONObject().put("version", 1).put("kind", "session").put("installation", session.installationId)
            .put("tenant", session.tenantId).put("bearer", session.bearer).toString(), SESSION)
    }

    override fun routes(): Map<Uuid, HostedRouteMetadata> = read {
        val files = routeFiles()
        if (files.size > 64) fail()
        files.associate { file ->
            val id = Uuid.parse(file.name.removeSuffix(".pw")) ?: fail()
            val json = routeJson(id) ?: fail()
            id to HostedRouteMetadata(id, json.getString("remote"), json.getInt("revision"), json.getString("username"), json.getString("domain"),
                json.optBoolean("desired_enabled", true), json.optBoolean("pending_availability", false), json.optBoolean("local_availability_only", false))
        }
    }

    override fun saveRoute(account: Uuid, created: HostedCreatedAccount) = write {
        val route = created.route
        accounts.setPassword(JSONObject().put("version", 1).put("kind", "route").put("remote", created.remoteId)
            .put("revision", created.revision).put("username", route.username).put("domain", route.domain)
            .put("password", route.password).put("local_availability_only", created.localAvailabilityOnly).toString(), account)
    }

    override fun route(account: Uuid): GatewayRoute? = routeJson(account)?.let { json -> read {
        GatewayRoute(json.getString("username"), json.getString("domain"), json.getString("password"), json.optBoolean("desired_enabled", true), json.getString("remote"))
    } }

    override fun saveAvailability(account: Uuid, enabled: Boolean, pending: Boolean, revision: Int?) = write {
        val json = routeJson(account) ?: fail()
        json.put("desired_enabled", enabled).put("pending_availability", pending)
        revision?.let { if (it <= 0) fail(); json.put("revision", it) }
        accounts.setPassword(json.toString(), account)
    }
    override fun pendingTokenRemoval(): Boolean = read {
        sessions.password(SESSION)?.let { JSONObject(it).optBoolean("pending_token_removal", false) } ?: false
    }
    override fun setPendingTokenRemoval(pending: Boolean) = write {
        val raw = sessions.password(SESSION) ?: fail()
        sessions.setPassword(JSONObject(raw).put("pending_token_removal", pending).toString(), SESSION)
    }

    override fun removeRoute(account: Uuid) = write { accounts.deletePassword(account) }
    override fun clearRoutes() = write {
        for (file in routeFiles()) {
            val id = Uuid.parse(file.name.removeSuffix(".pw")) ?: fail()
            accounts.deletePassword(id)
        }
    }
    override fun removeSession() = write { sessions.deletePassword(SESSION) }

    private fun routeJson(id: Uuid): JSONObject? = accounts.password(id)?.let { raw -> read {
        JSONObject(raw).also { if (it.getInt("version") != 1 || it.getString("kind") != "route") fail() }
    } }

    private fun routeFiles(): List<File> {
        val folder = File(directory, "accounts")
        if (!folder.exists()) return emptyList()
        if (!folder.isDirectory) fail()
        val files = folder.listFiles()?.filter { it.name.endsWith(".pw") } ?: fail()
        if (files.size > 64 || files.any { !it.isFile || it.length() > 8192 }) fail()
        return files
    }

    private inline fun <T> read(block: () -> T): T = try { block() } catch (_: Exception) { fail() }
    private inline fun <T> write(block: () -> T): T = try { block() } catch (_: Exception) { fail() }
    private fun fail(): Nothing = throw HostedGatewayFailure(HostedGatewayProblem.Storage)

    companion object {
        private val SESSION = Uuid.of(1)
        fun open(context: Context): HostedGatewayVault {
            val directory = File(context.noBackupFilesDir, "hosted-push")
            val cipher = AesGcmCipherBox(AndroidKeystoreKey("${context.packageName}.hosted-push"))
            return HostedGatewayVault(directory, FileSecretStore(File(directory, "session"), cipher), FileSecretStore(File(directory, "accounts"), cipher))
        }
    }
}
