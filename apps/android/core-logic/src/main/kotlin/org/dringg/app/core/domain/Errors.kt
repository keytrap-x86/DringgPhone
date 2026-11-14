package org.dringg.app.core.domain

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
        /** `action` is a short verb phrase ("Place call"). Never includes secrets: the message comes from the core. */
        fun fromEngine(e: EngineException, action: String): PresentableError {
            val hint = when (e.kind) {
                ErrorKind.InvalidArgument -> "The value was rejected."
                ErrorKind.InvalidState -> "The phone engine is not in a state that allows this."
                ErrorKind.NotFound -> "The account or call no longer exists."
                ErrorKind.AlreadyExists -> "Another phone engine is already running."
                ErrorKind.Sip -> "The SIP request failed."
                ErrorKind.Media -> "Audio setup failed."
                else -> "The phone engine reported an error."
            }
            val detail = if (e.message.isEmpty()) hint else "$hint ${e.message}"
            return PresentableError("$action failed", detail, e.kind)
        }

        fun engineNotRunning(action: String) = PresentableError("$action failed", "The phone engine is not running.")
    }
}
