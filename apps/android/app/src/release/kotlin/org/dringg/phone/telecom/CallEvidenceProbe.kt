package org.dringg.phone.telecom

import android.content.Context
import org.dringg.app.core.engine.EngineClient

/** Release has no fixture collection, file access, diagnostic thread or native probe. */
@Suppress("UNUSED_PARAMETER")
internal object CallEvidenceProbe {
    fun initialize(context: Context, networkCount: () -> Int, cause: () -> Int, mask: () -> Int) = Unit
    fun record(stage: Int, type: Int, account: Int, call: Int, state: Int) = Unit
    fun engineReady(value: EngineClient) = Unit
}
