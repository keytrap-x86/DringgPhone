package org.dringg.phone.engine

import org.dringg.app.core.domain.EngineException

internal enum class StartupStage(val label: String) {
    TlsTrust("tls-trust"), NetworkSnapshot("network-snapshot"), EngineCreation("engine-creation"),
}

internal class StartupFailure private constructor(val text: String) {
    companion object {
        fun capture(stage: StartupStage, error: Throwable): StartupFailure {
            val status = (error as? EngineException)?.let { "; native-status=${it.status}" }.orEmpty()
            val frames = error.stackTrace.take(4).joinToString(",") { frame ->
                "${identifier(frame.className, 80)}.${identifier(frame.methodName, 40)}:${frame.lineNumber}"
            }
            return StartupFailure("stage=${stage.label}; exception=${identifier(error.javaClass.name, 100)}$status; frames=$frames")
        }

        // Only code identifiers and line numbers are copied; messages, causes and source paths can contain secrets.
        private fun identifier(value: String, limit: Int): String = value.take(limit).map {
            if (it in 'a'..'z' || it in 'A'..'Z' || it in '0'..'9' || it in ".$<>_-") it else '_'
        }.joinToString("")
    }
}
