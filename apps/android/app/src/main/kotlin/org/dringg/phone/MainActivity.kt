package org.dringg.phone

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.core.content.ContextCompat
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.DringgApp
import org.dringg.phone.ui.Tab
import org.dringg.phone.telecom.BackgroundCalling

/** The single activity: edge-to-edge Compose UI over the process-wide [AppContainer]. */
class MainActivity : ComponentActivity() {
    private val container: AppContainer get() = (application as DringgApplication).container

    private val vm: AppViewModel by viewModels {
        object : ViewModelProvider.Factory {
            @Suppress("UNCHECKED_CAST")
            override fun <T : ViewModel> create(modelClass: Class<T>): T = AppViewModel(container) as T
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        syncLanguage(this)
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        if (!ManualExit.acceptActivityEntry(this, intent)) { finishAndRemoveTask(); return }
        container.start()
        showRequestedCall(intent)
        setContent { DringgApp(vm, exitApp = { ManualExit.exit(this, container) }) }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (!ManualExit.acceptActivityEntry(this, intent)) { finishAndRemoveTask(); return }
        setIntent(intent)
        showRequestedCall(intent)
    }

    private fun showRequestedCall(intent: Intent?) {
        if (intent?.action == "org.dringg.phone.SHOW_CALLS") vm.selectTab(Tab.Calls)
    }

    override fun onResume() {
        super.onResume()
        if (ManualExit.blocked(this)) { finishAndRemoveTask(); return }
        BackgroundCalling.resume(this)
        vm.setMicrophoneGranted(
            ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED,
        )
        if (Build.VERSION.SDK_INT >= 37) {
            val localGranted = ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.ACCESS_LOCAL_NETWORK,
            ) == PackageManager.PERMISSION_GRANTED
            val canRequest = localGranted || !vm.hasRequestedLocalNetworkBefore() ||
                shouldShowRequestPermissionRationale(Manifest.permission.ACCESS_LOCAL_NETWORK)
            vm.setLocalNetworkGranted(localGranted, canRequest)
        }
        vm.onForeground()
    }
}
