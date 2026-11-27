package org.dringg.phone.telecom

import android.app.KeyguardManager
import android.content.Intent
import android.os.Bundle
import android.os.Build
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.first
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.Text as CallText
import org.dringg.phone.AppContainer
import org.dringg.phone.DringgApplication
import org.dringg.phone.MainActivity
import org.dringg.phone.R
import org.dringg.phone.ManualExit
import org.dringg.phone.syncLanguage
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.rememberIncomingAnswer
import org.dringg.phone.ui.rememberMicrophoneGate
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.DringgTheme

/** A restricted call screen: safe over keyguard, with no access to accounts, history or settings. */
class IncomingCallActivity : ComponentActivity() {
    private val container: AppContainer get() = (application as DringgApplication).container
    private var request by mutableStateOf<IncomingCallRequest?>(null)
    private var answerIntent by mutableStateOf(false)
    private val vm: AppViewModel by viewModels {
        object : ViewModelProvider.Factory {
            @Suppress("UNCHECKED_CAST")
            override fun <T : ViewModel> create(modelClass: Class<T>): T = AppViewModel(container) as T
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        syncLanguage(this)
        super.onCreate(savedInstanceState)
        if (ManualExit.blocked(this)) { finish(); return }
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        @Suppress("DEPRECATION")
        if (Build.VERSION.SDK_INT < 27) window.addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED or WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON)
        accept(intent)
        if (isFinishing) return
        setContent {
            val state by vm.state.collectAsStateWithLifecycle()
            val appearance by vm.appearance.collectAsStateWithLifecycle()
            val now by vm.now.collectAsStateWithLifecycle()
            val current = request
            val microphone = rememberMicrophoneGate(vm)
            val answer = rememberIncomingAnswer(vm, microphone)
            var consumed by rememberSaveable(current?.call?.raw, answerIntent) { mutableStateOf(false) }
            LaunchedEffect(current, state.engine, state.calls) {
                if (current == null || !current.isViewable(IncomingCallActionReceiver.session, state)) finish()
            }
            LaunchedEffect(current, answerIntent, consumed) {
                if (answerIntent && !consumed && current != null) {
                    lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                    consumed = true
                    if (current.isIncoming(IncomingCallActionReceiver.session, container.store.state)) answer(current.call)
                }
            }
            DringgTheme(appearance) {
                val call = current?.let { state.calls[it.call] }
                if (call != null && current.isViewable(IncomingCallActionReceiver.session, state)) {
                    Surface(color = MaterialTheme.colorScheme.background, modifier = Modifier.fillMaxSize().testTag("incomingCallScreen")) {
                        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 28.dp, vertical = 32.dp),
                            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(40.dp, Alignment.CenterVertically)) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
                                Icon(DringgIcons.Call, null, tint = MaterialTheme.colorScheme.primary)
                                Text(CallText.sanitize(CallText.remotePartyName(CallText.sanitize(call.remoteUri, maxCharacters = 159)), maxCharacters = 159).ifEmpty { getString(R.string.background_incoming_unknown) },
                                    style = MaterialTheme.typography.headlineLarge, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                Text(stringResource(when (call.state) {
                                    CallState.Incoming -> if (call.userHandled) R.string.incoming_connecting else R.string.background_incoming_title
                                    CallState.Active -> R.string.incoming_active
                                    else -> R.string.incoming_connecting
                                }), style = MaterialTheme.typography.titleMedium)
                                AppStatus.callDurationText(call, now)?.let { Text(it, style = MaterialTheme.typography.headlineSmall) }
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(20.dp)) {
                                if (current.isIncoming(IncomingCallActionReceiver.session, state)) {
                                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                                        OutlinedButton(onClick = { vm.hangUp(call.id) }, modifier = Modifier.weight(1f).heightIn(min = 64.dp).testTag("incomingDecline")) {
                                            Text(stringResource(R.string.background_decline_call))
                                        }
                                        Button(onClick = { answer(call.id) }, modifier = Modifier.weight(1f).heightIn(min = 64.dp).testTag("incomingAnswer")) {
                                            Text(stringResource(R.string.incoming_answer))
                                        }
                                    }
                                } else {
                                    Button(onClick = { vm.hangUp(call.id) }, colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                                        modifier = Modifier.heightIn(min = 64.dp).testTag("incomingHangUp")) { Text(stringResource(R.string.incoming_hang_up)) }
                                }
                                TextButton(onClick = ::openApp) { Text(stringResource(R.string.incoming_open_app)) }
                            }
                        }
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); setIntent(intent); accept(intent) }

    private fun accept(intent: Intent?) {
        if (ManualExit.blocked(this)) { finish(); return }
        val candidate = IncomingCallIntents.request(intent)
        if (candidate == null || candidate.session != IncomingCallActionReceiver.session || !candidate.isViewable(IncomingCallActionReceiver.session, container.store.state)) { finish(); return }
        request = candidate
        answerIntent = intent?.action == IncomingCallIntents.ANSWER
    }

    private fun openApp() {
        val open = { startActivity(Intent(this, MainActivity::class.java).setAction("org.dringg.phone.SHOW_CALLS")); finish() }
        val keyguard = getSystemService(KeyguardManager::class.java)
        if (keyguard.isKeyguardLocked) keyguard.requestDismissKeyguard(this, object : KeyguardManager.KeyguardDismissCallback() {
            override fun onDismissSucceeded() = open()
        }) else open()
    }
    // No onForeground network recovery here: presenting an incoming call must not tear down its SIP transport.
}
