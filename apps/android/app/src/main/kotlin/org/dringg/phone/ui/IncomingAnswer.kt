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
fun rememberIncomingAnswer(vm: AppViewModel, microphone: MicrophoneGate): (CallId) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    return remember(vm, microphone, context, scope) {
        { id ->
            microphone.run {
                scope.launch {
                    val activity = context.activity()
                    if (activity == null || !IncomingCallAnswer.answer(activity, vm.container, id)) {
                        Toast.makeText(context, R.string.incoming_answer_unavailable, Toast.LENGTH_LONG).show()
                    } else vm.selectTab(Tab.Calls)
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
