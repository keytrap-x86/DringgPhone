package org.dringg.phone

import android.app.Activity
import android.app.ActivityManager
import android.app.NotificationManager
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.os.Process
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import org.dringg.phone.push.HostedGatewaySupport
import org.dringg.phone.push.PushSupport
import org.dringg.phone.telecom.BackgroundCallingService

/** Stops this application's calling until an explicit launcher open. This does not invoke Android's privileged force-stop. */
object ManualExit {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    @Volatile private var cachedPolicy: ManualExitPolicy? = null

    @SuppressLint("UseKtx") // The exit gate needs commit()'s success result; KTX edit discards it.
    private fun policy(context: Context): ManualExitPolicy = cachedPolicy ?: synchronized(this) {
        cachedPolicy ?: context.applicationContext.getSharedPreferences("manual-exit", Context.MODE_PRIVATE).let { preferences ->
            ManualExitPolicy(preferences.getBoolean("exited", false)) { value ->
                preferences.edit().putBoolean("exited", value).commit()
            }.also { cachedPolicy = it }
        }
    }

    fun blocked(context: Context): Boolean = policy(context).blocked()

    fun acceptActivityEntry(context: Context, intent: Intent?): Boolean = policy(context).explicitLaunch(
        isExplicitUserLaunch(
            action = intent?.action,
            isLauncherCategory = intent?.hasCategory(Intent.CATEGORY_LAUNCHER) == true,
            scheme = intent?.data?.scheme,
        ),
    )

    fun exit(activity: Activity, container: AppContainer): Boolean = ManualExitCoordinator(
        policy(activity), scope,
        stopSources = listOf<() -> Unit>(
            container::beginManualExit,
            { HostedGatewaySupport.controllerFor(container)?.beginManualExit() },
            { PushSupport.stopForManualExit(activity.applicationContext) },
            { activity.stopService(Intent(activity, BackgroundCallingService::class.java)) },
            { activity.getSystemService(NotificationManager::class.java).cancelAll() },
            { activity.getSystemService(ActivityManager::class.java).appTasks.forEach { it.finishAndRemoveTask() }; activity.finishAndRemoveTask() },
        ),
        cleanups = listOf<suspend () -> Unit>(
            { container.shutdownForManualExit() },
            { HostedGatewaySupport.controllerFor(container)?.releaseForManualExit() },
        ),
        terminate = {
            // Notification/task cleanup is best effort above. The independent watchdog always terminates this process.
            Process.killProcess(Process.myPid())
        },
    ).requestExit()
}
