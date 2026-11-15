package org.dringg.app.core.domain

import org.dringg.app.core.i18n.L10n

/** Status codes of the core ABI (`dg_status`), plus [Other] for errors that did not come from the core. */
sealed class ErrorKind {
    data object InvalidArgument : ErrorKind()
    data object InvalidState : ErrorKind()
    data object NotFound : ErrorKind()
    data object AlreadyExists : ErrorKind()
    data object AbiMismatch : ErrorKind()
    data object Sip : ErrorKind()
    data object Media : ErrorKind()
    data object Storage : ErrorKind()
    data object Limit : ErrorKind()
    data object Internal : ErrorKind()
    /** Not a core status (adapter or platform failure). */
    data object Other : ErrorKind()
    data class Unknown(val raw: Int) : ErrorKind()

    companion object {
        fun fromRaw(raw: Int): ErrorKind = when (raw) {
            1 -> InvalidArgument; 2 -> InvalidState; 3 -> NotFound; 4 -> AlreadyExists; 5 -> AbiMismatch
            6 -> Sip; 7 -> Media; 8 -> Storage; 9 -> Limit; 100 -> Internal
            else -> Unknown(raw)
        }
    }
}

/** A failed engine operation. `message` comes from the core (never contains secrets) and is untrusted text. */
class EngineException(val kind: ErrorKind, val status: Int, message: String) : Exception(message) {
    override val message: String get() = super.message ?: ""

    override fun toString(): String = "$kind($status): $message"

    companion object {
        fun of(kind: ErrorKind, message: String) = EngineException(kind, 0, message)
        fun fromStatus(status: Int, message: String) = EngineException(ErrorKind.fromRaw(status), status, message)
    }
}

/** An error in a form the UI can show directly. */
data class PresentableError(val title: String, val detail: String, val code: ErrorKind? = null) {
    companion object {
        /** `action` is a short noun phrase ([org.dringg.app.core.i18n.Strings.action]). Never includes secrets: the message comes from the core. */
        fun fromEngine(e: EngineException, action: String): PresentableError {
            val s = L10n.s
            val hint = s.engineHint(e.kind)
            val detail = if (e.message.isEmpty()) hint else s.errorDetail(hint, e.message)
            return PresentableError(s.actionFailed(action), detail, e.kind)
        }

        fun engineNotRunning(action: String) = L10n.s.let { PresentableError(it.actionFailed(action), it.engineNotRunning) }
    }
}
