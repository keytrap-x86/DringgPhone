package org.dringg.phone.engine

import org.dringg.app.core.domain.EngineException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class StartupFailureTest {
    @Test fun copiesCodeLocationWithoutMessagesCausesOrSourcePaths() {
        val error = IllegalStateException("password=private-provider-token", RuntimeException("private-cause-token"))
        error.stackTrace = arrayOf(StackTraceElement("org.dringg.phone.Factory", "create", "/private/source-token.kt", 42))
        val text = StartupFailure.capture(StartupStage.EngineCreation, error).text
        assertEquals("stage=engine-creation; exception=java.lang.IllegalStateException; frames=org.dringg.phone.Factory.create:42", text)
        assertFalse(text.contains("private"))
        assertFalse(text.contains("password"))
    }

    @Test fun recordsNativeStatusWithoutItsMessage() {
        val error = EngineException.fromStatus(8, "private/database/path")
        error.stackTrace = emptyArray()
        val text = StartupFailure.capture(StartupStage.TlsTrust, error).text
        assertTrue(text.contains("stage=tls-trust"))
        assertTrue(text.contains("native-status=8"))
        assertFalse(text.contains("private"))
    }

    @Test fun boundsFramesAndIdentifiersAndRejectsControlCharacters() {
        val error = RuntimeException("hidden")
        error.stackTrace = Array(30) { StackTraceElement("a\n" + "a".repeat(150), "m\r" + "m".repeat(150), "hidden", Int.MAX_VALUE) }
        val text = StartupFailure.capture(StartupStage.NetworkSnapshot, error).text
        assertEquals(4, text.count { it == ':' })
        assertTrue(text.length < 700)
        assertFalse(text.contains('\n'))
        assertFalse(text.contains('\r'))
        assertFalse(text.contains("hidden"))
    }
}
