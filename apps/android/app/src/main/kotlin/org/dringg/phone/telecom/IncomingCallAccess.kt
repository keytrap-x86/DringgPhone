package org.dringg.phone.telecom

import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.core.net.toUri
import androidx.annotation.RequiresApi

/** Full-screen access is optional; Android uses a heads-up call notification when it cannot launch the screen. */
object IncomingCallAccess {
    fun canUseFullScreen(context: Context): Boolean = Build.VERSION.SDK_INT < 34 ||
        context.getSystemService(NotificationManager::class.java).canUseFullScreenIntent()

    @RequiresApi(34)
    fun settingsIntent(context: Context): Intent = Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT,
        "package:${context.packageName}".toUri())
}
