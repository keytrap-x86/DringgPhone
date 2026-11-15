package org.dringg.phone

import android.app.Application
import org.dringg.app.core.intents.Subscriber

/** Owns the one [AppContainer] of the process; the engine lives as long as the process (no service yet). */
class DringgApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        syncLanguage(this)
    }

    /** Tests may replace it before the activity starts (see androidTest). */
    @Volatile var containerOverride: AppContainer? = null

    val container: AppContainer by lazy {
        (containerOverride ?: AppContainer.forApp(this)).also { c ->
            c.store.subscribe(Subscriber { old, new -> c.callIntegration.stateChanged(old, new) })
        }
    }
}
