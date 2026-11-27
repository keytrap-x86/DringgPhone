package org.dringg.phone.push

import android.content.Context
import org.dringg.app.core.domain.AccountConfiguration
import org.dringg.phone.AppContainer

/** Builds without Firebase retain their existing offline-capable SIP behavior and never advertise a push token. */
object PushSupport {
    fun initialize(context: Context, container: AppContainer) = Unit
    fun configuration(config: AccountConfiguration): PushRegistration? = null
    fun isEnabled(context: Context): Boolean = false
    fun setEnabled(context: Context, enabled: Boolean): Boolean = !enabled
    fun tokenForEnrollment(context: Context): String? = null
    fun stopForManualExit(context: Context) = Unit
}
