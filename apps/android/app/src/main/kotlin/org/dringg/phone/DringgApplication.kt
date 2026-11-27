package org.dringg.phone

import android.app.Application

/** Owns the shared [AppContainer], started by the Activity or the opted-in background calling service. */
class DringgApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        syncLanguage(this)
    }

    /** Tests may replace it before the activity starts (see androidTest). */
    @Volatile var containerOverride: AppContainer? = null

    private val defaultContainer: AppContainer by lazy { AppContainer.forApp(this) }

    val container: AppContainer get() {
        check(!ManualExit.blocked(this)) { "Calling is stopped until the app is reopened" }
        return containerOverride ?: defaultContainer
    }
}
