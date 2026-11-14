package org.dringg.app.core.platform

import org.dringg.app.core.domain.Timestamp
import org.dringg.app.core.domain.Uuid
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong

// What the app logic needs from the operating system, as interfaces with in-memory fakes. The Android implementations
// (Keystore secret store, SharedPreferences, ConnectivityManager) live in the app module.

/** Time is injected everywhere; nothing in this module reads the system clock by itself. */
interface Clock {
    fun now(): Timestamp
    /** Offset of the local time zone from UTC in minutes at `at` ("Today"/"Yesterday" and clock times). */
    fun utcOffsetMinutes(at: Timestamp): Int
}

/** A clock the test moves by hand. */
class ManualClock(now: Timestamp) : Clock {
    private val nowMs = AtomicLong(now.millis)
    private val offset = AtomicInteger(0)
    fun set(t: Timestamp) = nowMs.set(t.millis)
    fun advanceSecs(s: Long) { nowMs.addAndGet(s * 1000) }
    fun setUtcOffsetMinutes(m: Int) = offset.set(m)
    override fun now() = Timestamp(nowMs.get())
    override fun utcOffsetMinutes(at: Timestamp) = offset.get()
}

/** New saved-account ids (random UUIDs in the app, predictable in tests). */
fun interface IdGenerator {
    fun newUuid(): Uuid
}

/** A failure of the credential store. Never contains a secret. */
class SecretStoreException(val operation: String, val status: Long?, message: String) : Exception(message) {
    override val message: String get() = super.message ?: ""
    override fun toString(): String = "credential store $operation failed: $message"
}

/**
 * Passwords by account UUID. The core has no "has password" field, so this store is the only truth about whether a
 * password exists. Android: AES-GCM with a Keystore key, ciphertext in app-private storage.
 */
interface SecretStore {
    /** null when no item exists. */
    @Throws(SecretStoreException::class)
    fun password(account: Uuid): String?
    @Throws(SecretStoreException::class)
    fun setPassword(password: String, account: Uuid)
    /** Deleting a missing item is not an error. */
    @Throws(SecretStoreException::class)
    fun deletePassword(account: Uuid)
}

/** In-memory fake with failure injection. */
class InMemorySecretStore : SecretStore {
    private val items = ConcurrentHashMap<Uuid, String>()
    @Volatile private var failure: SecretStoreException? = null
    @Volatile private var failingOp: Pair<String, SecretStoreException>? = null

    /** Every operation fails with `e` until cleared. */
    fun setFailure(e: SecretStoreException?) { failure = e }
    /** Only the given operation ("read", "write", "delete") fails. */
    fun setFailingOp(op: String, message: String) { failingOp = op to SecretStoreException(op, -1, message) }
    fun clearFailingOp() { failingOp = null }
    fun contains(account: Uuid) = items.containsKey(account)
    val count: Int get() = items.size

    private fun check(op: String) {
        failure?.let { throw it }
        failingOp?.let { (o, e) -> if (o == op) throw e }
    }

    override fun password(account: Uuid): String? { check("read"); return items[account] }
    override fun setPassword(password: String, account: Uuid) { check("write"); items[account] = password }
    override fun deletePassword(account: Uuid) { check("delete"); items.remove(account) }
}

/** Typed key-value preferences. Keys are already namespaced by [AppIdentity.prefKey]. Reads never fail. */
interface Preferences {
    fun getString(key: String): String?
    fun setString(key: String, value: String)
    fun remove(key: String)

    fun getBool(key: String): Boolean? = when (getString(key)) { "true" -> true; "false" -> false; else -> null }
    fun setBool(key: String, value: Boolean) = setString(key, if (value) "true" else "false")
}

class InMemoryPreferences : Preferences {
    private val map = ConcurrentHashMap<String, String>()
    val size: Int get() = map.size
    val isEmpty: Boolean get() = map.isEmpty()
    override fun getString(key: String): String? = map[key]
    override fun setString(key: String, value: String) { map[key] = value }
    override fun remove(key: String) { map.remove(key) }
}

/**
 * Everything that must differ between two copies of the app (production `org.dringg.phone` and the debug build
 * `org.dringg.phone.dev`) derives from ONE application id: the Keystore alias, the preference keys and the log tag.
 * Android already gives each application id its own private data directory, so files never mix.
 */
class AppIdentity(appId: String?) {
    val appId: String = appId?.trim().orEmpty().let { if (it.isEmpty()) UNBUNDLED else sanitized(it) }

    val isProduction: Boolean get() = appId == PRODUCTION

    /** Alias of the Keystore key that encrypts the passwords. */
    val keystoreAlias: String get() = "$appId.sip"

    /** Namespaced preference key. */
    fun prefKey(name: String): String = "$appId.pref.$name"

    override fun equals(other: Any?) = other is AppIdentity && other.appId == appId
    override fun hashCode() = appId.hashCode()
    override fun toString() = "AppIdentity($appId)"

    companion object {
        const val PRODUCTION = "org.dringg.phone"
        /** Used when no id is given (tests): never the production data. */
        const val UNBUNDLED = "org.dringg.phone.unbundled"
        const val DATABASE_FILE_NAME = "dringg.sqlite"

        fun production() = AppIdentity(PRODUCTION)

        private fun sanitized(id: String): String =
            id.map { if (it.isLetterOrDigit() && it.code < 128 || it == '.' || it == '-' || it == '_') it else '_' }
                .take(120).joinToString("")
    }
}

/** Whether the device has a usable network path, as far as the OS reports it. */
enum class NetworkStatus { Online, Offline }

/** The kind of the preferred interface of a path. */
enum class InterfaceKind(val label: String) { Wifi("wifi"), Wired("wired"), Cellular("cellular"), Loopback("loopback"), Vpn("vpn"), Other("other") }

/**
 * The parts of a network path the app cares about. Interface NAMES are used only to compare two snapshots and are never
 * logged. No addresses, no SSIDs.
 */
data class NetworkPathSnapshot(
    val satisfied: Boolean,
    val primary: InterfaceKind? = null,
    val interfaceNames: Set<String> = emptySet(),
    val supportsIpv4: Boolean = true,
    val supportsIpv6: Boolean = true,
) {
    val status: NetworkStatus get() = if (satisfied) NetworkStatus.Online else NetworkStatus.Offline
}
