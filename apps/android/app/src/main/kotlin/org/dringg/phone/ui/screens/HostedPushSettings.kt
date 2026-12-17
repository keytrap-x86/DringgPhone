package org.dringg.phone.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.AppState
import org.dringg.phone.R
import org.dringg.phone.push.HostedGatewayController
import org.dringg.phone.push.HostedGatewayProblem
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.StatusText
import org.dringg.phone.ui.theme.DringgIcons

/** Saved SIP accounts are the only setup entry point. */
@Composable
fun HostedPushSettings(controller: HostedGatewayController, app: AppState, openAppSettings: () -> Unit) {
    val state by controller.state.collectAsStateWithLifecycle()
    if (!controller.pushHostingAvailable && state.routed.isEmpty()) return
    val context = LocalContext.current
    var notificationsBlocked by remember { mutableStateOf(false) }
    var confirmAccount by remember { mutableStateOf<Uuid?>(null) }
    var confirmRemove by remember { mutableStateOf(false) }
    var confirmOff by remember { mutableStateOf<Uuid?>(null) }
    var confirmDisconnect by remember { mutableStateOf(false) }
    var pendingEnable by remember { mutableStateOf<Uuid?>(null) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        notificationsBlocked = !granted
        val id = pendingEnable
        pendingEnable = null
        if (granted) { if (id != null) controller.enableAccount(id) else controller.startPush() }
    }
    fun authorize(id: Uuid? = null) {
        if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            pendingEnable = id
            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else if (id != null) controller.enableAccount(id) else controller.startPush()
    }
    LaunchedEffect(controller, state.enrolled, state.routed) {
        if (state.enrolled && state.routed.isNotEmpty()) controller.refreshStatuses()
    }

    SettingsDisclosure(
        title = stringResource(R.string.hosted_title),
        modifier = Modifier.testTag("settingsHosted"),
        summary = stringResource(when {
            !state.loaded -> R.string.hosted_loading
            state.busy -> R.string.hosted_working
            state.problem != null -> R.string.settings_permissions_needed
            else -> R.string.settings_hosted_summary
        }),
        icon = DringgIcons.Phone,
    ) {
        if (state.loaded) {
            if (app.profiles.isEmpty()) Text(stringResource(R.string.hosted_add_account_first), modifier = Modifier.padding(top = 8.dp))
            if (controller.pushHostingAvailable && state.enrolled && !state.pushEnabled) OutlinedButton(onClick = { authorize() }, enabled = !state.busy) {
                Text(stringResource(R.string.hosted_enable_notifications))
            }
            if (state.pushEnabled && !state.pushRegistered) StatusText(stringResource(R.string.hosted_registering_push), style = MaterialTheme.typography.bodyLarge)
            for ((index, profile) in app.profiles.withIndex()) {
                val id = profile.id
                val routed = id in state.routed
                if (index > 0) HorizontalDivider(Modifier.padding(vertical = 12.dp))
                Column(Modifier.fillMaxWidth().padding(top = 4.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(profile.settings.title, style = MaterialTheme.typography.titleMedium)
                            Text(stringResource(if (routed) R.string.hosted_routing_hosted else R.string.hosted_direct), style = MaterialTheme.typography.bodyMedium)
                            if (id in state.localAvailabilityOnly) Text(stringResource(R.string.ringing_shared_device_availability), style = MaterialTheme.typography.bodyMedium)
                        }
                        if (routed) {
                            Spacer(Modifier.size(12.dp))
                            val description = stringResource(R.string.settings_a11y_use_account, profile.settings.title)
                            Switch(checked = state.desiredEnabled[id] == true,
                                enabled = !state.busy && app.liveCalls.isEmpty(),
                                onCheckedChange = { if (it || id in state.localAvailabilityOnly) controller.setAccountEnabled(id, it) else confirmOff = id },
                                modifier = Modifier.testTag("hostedAvailability_$id").semantics { contentDescription = description })
                        }
                    }
                    if (routed) {
                        if (id in state.pendingAvailability) TextButton(enabled = !state.busy && app.liveCalls.isEmpty(),
                            onClick = { controller.retryAvailability(id) }) { Text(stringResource(R.string.hosted_retry_availability)) }
                        SettingsDisclosure(stringResource(R.string.settings_hosted_details), Modifier.testTag("hostedDetails_$id")) {
                            HostedAccountConnectionStatus(id, state, app, details = true)
                            TextButton(onClick = { controller.refreshStatuses() }, enabled = !state.busy) { Text(stringResource(R.string.hosted_refresh_status)) }
                        }
                    }
                    if (id in state.setupPending) {
                        StatusText(stringResource(R.string.hosted_setup_pending), style = MaterialTheme.typography.bodyLarge)
                        TextButton(enabled = !state.busy, onClick = { controller.cancelSetup(id) }) { Text(stringResource(R.string.action_cancel)) }
                    }
                    if (routed) {
                        TextButton(onClick = { confirmAccount = id; confirmRemove = true },
                            enabled = !state.busy && app.liveCalls.isEmpty(), modifier = Modifier.testTag("hostedAccount_$id")) {
                            Text(stringResource(R.string.hosted_stop_account))
                        }
                    } else if (controller.pushHostingAvailable) {
                        OutlinedButton(onClick = { confirmAccount = id; confirmRemove = false },
                            enabled = !state.busy && app.liveCalls.isEmpty() && id !in state.setupPending,
                            modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("hostedAccount_$id")) {
                            Text(stringResource(R.string.hosted_use_account))
                        }
                    }
                }
            }
            if (state.enrolled) {
                TextButton(onClick = { confirmDisconnect = true }, enabled = !state.busy && app.liveCalls.isEmpty()) {
                    Text(stringResource(R.string.hosted_disconnect))
                }
            }
            if (state.cleanupPending) TextButton(enabled = !state.busy, onClick = { controller.retryCleanup() }) {
                Text(stringResource(R.string.hosted_retry_cleanup))
            }
            if (state.awaitingReconfiguration.isNotEmpty()) StatusText(stringResource(R.string.hosted_waiting), style = MaterialTheme.typography.bodyLarge)
            Spacer(Modifier.size(4.dp))
            SettingsDisclosure(stringResource(R.string.settings_hosted_help), Modifier.testTag("settingsHostedHelp")) {
                Text(stringResource(R.string.hosted_description), style = MaterialTheme.typography.bodyLarge)
            }
        }
    }
    if (notificationsBlocked) {
        NoticeRow(stringResource(R.string.hosted_error_notifications), isError = true)
        TextButton(onClick = openAppSettings) { Text(stringResource(R.string.action_open_system_settings)) }
    }
    state.problem?.let { problem ->
        val resource = when (problem) {
            HostedGatewayProblem.Storage -> R.string.hosted_error_storage
            HostedGatewayProblem.Network -> R.string.hosted_error_network
            HostedGatewayProblem.Unauthorized -> R.string.hosted_error_authorization
            HostedGatewayProblem.Conflict -> R.string.hosted_error_conflict
            HostedGatewayProblem.PasswordRequired -> R.string.hosted_error_password
            HostedGatewayProblem.UnsupportedSettings -> R.string.hosted_error_unsupported
            HostedGatewayProblem.NotificationsRequired -> R.string.hosted_error_notifications
            HostedGatewayProblem.PushRegistrationPending -> R.string.hosted_registering_push
            HostedGatewayProblem.SetupInProgress -> R.string.hosted_error_setup_in_progress
            HostedGatewayProblem.DisableBeforeEdit -> R.string.hosted_error_edit
            HostedGatewayProblem.AccountDisabled -> R.string.hosted_error_account_disabled
            HostedGatewayProblem.CallInProgress -> R.string.hosted_error_call_in_progress
            HostedGatewayProblem.Cleanup -> R.string.hosted_error_cleanup
            HostedGatewayProblem.Busy -> R.string.hosted_working
            else -> R.string.hosted_error_response
        }
        NoticeRow(stringResource(resource), isError = problem != HostedGatewayProblem.PushRegistrationPending, modifier = Modifier.padding(top = 8.dp))
        if (problem == HostedGatewayProblem.NotificationsRequired) TextButton(onClick = openAppSettings) { Text(stringResource(R.string.action_open_system_settings)) }
        TextButton(onClick = controller::dismissProblem) { Text(stringResource(R.string.action_dismiss)) }
    }
    confirmAccount?.let { id -> AlertDialog(
        onDismissRequest = { confirmAccount = null },
        title = { Text(stringResource(if (confirmRemove) R.string.hosted_stop_account else R.string.hosted_use_account)) },
        text = { Text(stringResource(if (confirmRemove) R.string.hosted_remove_consent else R.string.hosted_upload_consent), modifier = Modifier.verticalScroll(rememberScrollState())) },
        confirmButton = { TextButton(enabled = app.liveCalls.isEmpty() && !state.busy, onClick = {
            if (confirmRemove) controller.disableAccount(id) else authorize(id)
            confirmAccount = null
        }) { Text(stringResource(R.string.action_continue)) } },
        dismissButton = { TextButton(onClick = { confirmAccount = null }) { Text(stringResource(R.string.action_cancel)) } },
    ) }
    confirmOff?.let { id -> HostedOfflineDialog(
        enabled = app.liveCalls.isEmpty() && !state.busy, onDismiss = { confirmOff = null },
        onConfirm = { confirmOff = null; controller.setAccountEnabled(id, false) },
    ) }
    if (confirmDisconnect) AlertDialog(
        onDismissRequest = { confirmDisconnect = false },
        title = { Text(stringResource(R.string.hosted_disconnect)) },
        text = { Text(stringResource(R.string.hosted_disconnect_consent), modifier = Modifier.verticalScroll(rememberScrollState())) },
        confirmButton = { TextButton(enabled = app.liveCalls.isEmpty() && !state.busy, onClick = { confirmDisconnect = false; controller.disconnect() }) { Text(stringResource(R.string.action_continue)) } },
        dismissButton = { TextButton(onClick = { confirmDisconnect = false }) { Text(stringResource(R.string.action_cancel)) } },
    )

}

@Composable
internal fun HostedOfflineDialog(enabled: Boolean, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.hosted_offline_title)) },
        text = { Text(stringResource(R.string.hosted_offline_consent), modifier = Modifier.verticalScroll(rememberScrollState())) },
        confirmButton = { TextButton(enabled = enabled, onClick = onConfirm) { Text(stringResource(R.string.action_continue)) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.action_cancel)) } })
}
