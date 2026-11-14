package org.dringg.app.core.storage

import org.dringg.app.core.domain.EngineException
import org.dringg.app.core.domain.PersistenceStatus
import org.dringg.app.core.domain.PresentableError
import org.dringg.app.core.domain.StoredAccount
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.engine.EngineClient
import org.dringg.app.core.platform.AppIdentity
import org.dringg.app.core.platform.Preferences
import org.dringg.app.core.platform.SecretStore
import org.dringg.app.core.platform.SecretStoreException

/**
 * Account storage (port of storage/mod.rs): the saved accounts come from the core database
 * (`EngineClient.savedAccounts`), the passwords from the Keystore-backed [SecretStore].
 *
 * The core has NO has-password field, so "this account is supposed to have a password" is remembered as a hint in
 * [Preferences] ([PasswordHints]). Resolution per account:
 * - secret present: the password is used;
 * - secret missing and the hint says a password was saved: "password required" (visible, never silent);
 * - secret missing and no hint: an account without password;
 * - secret unreadable (credential store error): "password required" plus an error for the user.
 */
enum class AccountStorageMode {
    /** The core database owns the settings; every change is written to it. */
    Core,
    /** No database (disabled, or it could not be opened): the list lives in memory for this session only. */
    SessionOnly,
}

enum class AccountStorageIssueKind {
    /** The database could not be opened (corrupt file, newer schema, no write access). It was not touched. */
    DatabaseUnavailable,
    /** The saved accounts could not be read from the database. */
    LoadFailed,
}

/** A non-blocking problem with the stored accounts, shown in Settings. Never blocks the app. */
data class AccountStorageIssue(val kind: AccountStorageIssueKind, val title: String, val detail: String, val path: String? = null)

/** Remembers which accounts had a password saved (the core cannot tell). */
class PasswordHints(private val prefs: Preferences, private val identity: AppIdentity) {
    private fun key(id: Uuid) = identity.prefKey("hasPassword.$id")
    fun get(id: Uuid): Boolean = prefs.getBool(key(id)) ?: false
    fun set(id: Uuid, hasPassword: Boolean) {
        if (hasPassword) prefs.setBool(key(id), true) else prefs.remove(key(id))
    }
}

/** One saved account with what the secret store said about it. The password is transient; toString never prints it. */
class LoadedAccount(val settings: StoredAccount, val password: String?, val passwordRequired: Boolean) {
    override fun toString(): String =
        "LoadedAccount(settings=$settings, password=${if (password == null) "null" else "<redacted>"}, passwordRequired=$passwordRequired)"
}

data class AccountLoad(
    val accounts: List<LoadedAccount> = emptyList(),
    val mode: AccountStorageMode? = null,
    val issues: List<AccountStorageIssue> = emptyList(),
    /** Errors to show (credential store failures). */
    val errors: List<PresentableError> = emptyList(),
)

/** Reads the saved accounts and resolves each one's password. Blocking (database and credential store). */
fun loadAccounts(engine: EngineClient, secrets: SecretStore, hints: PasswordHints): AccountLoad {
    when (val p = engine.persistenceStatus) {
        is PersistenceStatus.Enabled -> Unit
        is PersistenceStatus.Unavailable -> return AccountLoad(
            mode = AccountStorageMode.SessionOnly,
            issues = listOf(
                AccountStorageIssue(
                    AccountStorageIssueKind.DatabaseUnavailable,
                    "Database could not be opened",
                    "The phone engine runs without its database, so call history is off and accounts are not remembered " +
                        "after you quit. The file was not modified. ${p.reason}",
                    p.path,
                ),
            ),
        )
        PersistenceStatus.Disabled, PersistenceStatus.Unknown -> return AccountLoad(mode = AccountStorageMode.SessionOnly)
    }
    val saved = try {
        engine.savedAccounts()
    } catch (e: EngineException) {
        return AccountLoad(
            mode = AccountStorageMode.Core,
            issues = listOf(
                AccountStorageIssue(
                    AccountStorageIssueKind.LoadFailed,
                    "Saved accounts could not be read",
                    PresentableError.fromEngine(e, "Read saved accounts").detail,
                ),
            ),
        )
    }
    val accounts = ArrayList<LoadedAccount>()
    val errors = ArrayList<PresentableError>()
    for (row in saved) {
        // A row the core returns always has a uuid; one without is unusable and skipped.
        val s = StoredAccount.fromSaved(row, false) ?: continue
        val hint = hints.get(s.id)
        try {
            val p = secrets.password(s.id)
            accounts += when {
                p != null -> LoadedAccount(s.copy(hasPassword = true), p, false)
                hint -> LoadedAccount(s.copy(hasPassword = true), null, true)
                else -> LoadedAccount(s.copy(hasPassword = false), null, false)
            }
        } catch (e: SecretStoreException) {
            errors += PresentableError("Read saved password failed", e.toString())
            accounts += LoadedAccount(s.copy(hasPassword = true), null, true)
        }
    }
    return AccountLoad(accounts, AccountStorageMode.Core, emptyList(), errors)
}
