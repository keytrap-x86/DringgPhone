package org.dringg.phone.ui

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.widget.Toast
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.launch
import org.dringg.app.core.domain.CallId
import org.dringg.phone.R
import org.dringg.phone.telecom.IncomingCallAnswer

/** All visible Answer controls share the same permission, foreground-capability and stale-call gate. */
@Composable
fun rememberIncomingAnswer(
    vm: AppViewModel,
    microphone: MicrophoneGate,
    onResult: (Boolean) -> Unit = {},
): (CallId) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    return remember(vm, microphone, context, scope, onResult) {
        { id ->
            microphone.run {
                scope.launch {
                    val activity = context.activity()
                    val answered = activity != null && IncomingCallAnswer.answer(activity, vm.container, id)
                    if (!answered) {
                        Toast.makeText(context, R.string.incoming_answer_unavailable, Toast.LENGTH_LONG).show()
                    } else {
                        vm.restoreCallScreen()
                    }
                    onResult(answered)
                }
            }
        }
    }
}

private fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}
