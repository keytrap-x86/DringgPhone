package org.dringg.phone

import android.Manifest
import android.content.pm.PackageManager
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
        container.start()
        setContent { DringgApp(vm) }
    }

    override fun onResume() {
        super.onResume()
        vm.setMicrophoneGranted(
            ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED,
        )
        vm.onForeground()
    }
}
