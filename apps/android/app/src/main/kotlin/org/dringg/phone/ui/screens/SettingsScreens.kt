package org.dringg.phone.ui.screens

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.domain.StoredSrtp
import org.dringg.app.core.domain.StoredTransport
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.intents.Meta
import org.dringg.app.core.presentation.AccountForm
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.AppearanceMode
import org.dringg.app.core.presentation.DiagnosticsLogLevel
import org.dringg.app.core.presentation.Field
import org.dringg.app.core.presentation.SignallingSecurity
import org.dringg.app.core.state.AppState
import org.dringg.phone.R
import org.dringg.phone.push.HostedGatewayController
import org.dringg.phone.telecom.BackgroundCalling
import org.dringg.phone.telecom.IncomingCallAccess
import org.dringg.phone.ui.FormUi
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.FieldError
import org.dringg.phone.ui.components.FieldLabel
import org.dringg.phone.ui.components.FormField
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.LocalSnackbarHostState
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.RegistrationNoticeRow
import org.dringg.phone.ui.components.SectionTitle
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.components.copyWithFeedback
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors

class SettingsActions(
    val addAccount: () -> Unit,
    val editAccount: (Uuid) -> Unit,
    val setEnabled: (Uuid, Boolean) -> Unit,
    val retry: (Uuid) -> Unit,
    val setAppearance: (AppearanceMode) -> Unit,
    val openDiagnostics: () -> Unit,
    val openMicrophoneSettings: () -> Unit,
    val exitApp: () -> Boolean = { false },
    /** This device is the source (or the taker) of a live "Move to device" handoff: Exit asks first. */
    val handoffHoldsCall: () -> Boolean = { false },
    /** Withdraws the live offer (best effort, bounded), then runs the exit. */
    val exitAfterHandoff: (() -> Boolean) -> Unit = { it() },
    val requestLocalNetwork: () -> Unit = {},
)

@Composable
fun SettingsScreen(
    state: AppState,
    meta: Meta,
    appearance: AppearanceMode,
    microphoneGranted: Boolean,
    appVersion: String,
    actions: SettingsActions,
    modifier: Modifier = Modifier,
    hostedGateway: HostedGatewayController? = null,
    localNetworkGranted: Boolean = true,
    canRequestLocalNetwork: Boolean = true,
    localNetworkBlockedAccounts: Set<Uuid> = emptySet(),
    hasLocalAccounts: Boolean = false,
) {
    LifecycleStartEffect(hostedGateway) {
        val stop = hostedGateway?.observeStatusWhileVisible()
        onStopOrDispose { stop?.invoke() }
    }
    val hostedState = hostedGateway?.state?.collectAsStateWithLifecycle()?.value
    var confirmHostedOff by remember { mutableStateOf<Uuid?>(null) }
    var confirmExit by remember { mutableStateOf(false) }
    var exitHandoff by remember { mutableStateOf(false) }
    var exitFailed by remember { mutableStateOf(false) }
    var exiting by remember { mutableStateOf(false) }
    fun performExit() { exiting = actions.exitApp(); exitFailed = !exiting }
    if (confirmExit) AlertDialog(
        onDismissRequest = { confirmExit = false },
        title = { Text(stringResource(R.string.settings_exit_title)) },
        text = { Text(stringResource(if (exitHandoff) R.string.settings_exit_handoff_warning else R.string.settings_exit_calls_warning)) },
        confirmButton = {
            TextButton(onClick = {
                confirmExit = false
                if (exitHandoff) {
                    exiting = true
                    actions.exitAfterHandoff { actions.exitApp().also { exiting = it; exitFailed = !it } }
                } else performExit()
            }) { Text(stringResource(R.string.settings_exit_title)) }
        },
        dismissButton = { TextButton(onClick = { confirmExit = false }) { Text(stringResource(R.string.action_cancel)) } },
    )
    confirmHostedOff?.let { id ->
        HostedOfflineDialog(
            enabled = state.liveCalls.isEmpty() && hostedState?.busy != true,
            onDismiss = { confirmHostedOff = null },
            onConfirm = { confirmHostedOff = null; actions.setEnabled(id, false) },
        )
    }
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val cardBorder = if (extended.cardBorderWidth > 0.dp) BorderStroke(extended.cardBorderWidth, scheme.outline) else null

    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp).testTag("settingsPage")) {
        Text(
            stringResource(R.string.settings_title),
            style = MaterialTheme.typography.headlineSmall,
            color = scheme.onSurface,
            modifier = Modifier.padding(top = 8.dp).semantics { heading() },
        )

        SectionTitle(stringResource(R.string.settings_accounts))
        for (issue in meta.storageIssues) NoticeRow(issue.title, isError = true, detail = issue.detail, modifier = Modifier.padding(bottom = 8.dp))
        val statuses = AppStatus.accountStatuses(state, localNetworkBlockedAccounts, canRequestLocalNetwork)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (s in statuses) {
                val useAccountDescription = stringResource(R.string.settings_a11y_use_account, s.title)
                Surface(
                    shape = MaterialTheme.shapes.large,
                    color = scheme.surfaceContainerLow,
                    border = cardBorder,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(16.dp).testTag("settingsAccount_${s.profile}")) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier
                                    .weight(1f)
                                    .clickable(onClickLabel = stringResource(R.string.settings_a11y_edit_account)) { actions.editAccount(s.profile) }
                                    .semantics(mergeDescendants = true) { },
                            ) {
                                InitialsBadge(s.initials, colorSeed = s.title)
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(s.title, style = MaterialTheme.typography.titleMedium, color = scheme.onSurface)
                                    if (hostedState != null && s.profile in hostedState.routed) {
                                        HostedAccountConnectionStatus(s.profile, hostedState, state)
                                    } else {
                                        StatePill(s.pill, Modifier.padding(top = 4.dp))
                                        if (hostedState != null) HostedMasterStatus(s.profile, hostedState)
                                    }
                                }
                            }
                            Spacer(Modifier.width(12.dp))
                            Switch(
                                checked = if (hostedState != null && s.profile in hostedState.routed) hostedState.desiredEnabled[s.profile] == true else s.enabled,
                                enabled = hostedState == null || s.profile !in hostedState.setupPending &&
                                    (s.profile !in hostedState.routed || !hostedState.busy && state.liveCalls.isEmpty()),
                                onCheckedChange = { enabled ->
                                    if (!enabled && hostedState != null && s.profile in hostedState.routed && s.profile !in hostedState.localAvailabilityOnly) {
                                        confirmHostedOff = s.profile
                                    } else {
                                        actions.setEnabled(s.profile, enabled)
                                    }
                                },
                                modifier = Modifier.testTag("accountAvailability_${s.profile}").semantics { contentDescription = useAccountDescription },
                            )
                        }
                        s.notice?.takeIf { hostedState == null || s.profile !in hostedState.routed }?.let {
                            RegistrationNoticeRow(
                                it,
                                onEdit = { actions.editAccount(s.profile) },
                                onTryAgain = { actions.retry(s.profile) },
                                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                                onAllowLocalNetwork = actions.requestLocalNetwork,
                                onOpenSettings = actions.openMicrophoneSettings,
                            )
                        }
                    }
                }
            }
        }
        PillButton(
            stringResource(R.string.action_add_account),
            actions.addAccount,
            scheme.primary,
            scheme.onPrimary,
            Modifier.padding(top = 12.dp).testTag("addAccount"),
            DringgIcons.Add,
            minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )

        SectionTitle(stringResource(R.string.settings_calling))
        hostedGateway?.let { HostedPushSettings(it, state, actions.openMicrophoneSettings) }
        Spacer(Modifier.size(8.dp))
        BackgroundCallingSettings(
            microphoneGranted = microphoneGranted,
            openAppSettings = actions.openMicrophoneSettings,
            localNetworkGranted = localNetworkGranted,
            canRequestLocalNetwork = canRequestLocalNetwork,
            hasLocalAccounts = hasLocalAccounts,
            onRequestLocalNetwork = actions.requestLocalNetwork,
        )

        SectionTitle(stringResource(R.string.settings_general))
        Text(
            stringResource(R.string.settings_appearance),
            style = MaterialTheme.typography.labelMedium,
            color = scheme.onSurfaceVariant,
            modifier = Modifier.padding(bottom = 6.dp),
        )
        SegmentedChoice(
            AppearanceMode.entries, appearance,
            {
                when (it) {
                    AppearanceMode.System -> stringResource(R.string.appearance_system)
                    AppearanceMode.Light -> stringResource(R.string.appearance_light)
                    AppearanceMode.Dark -> stringResource(R.string.appearance_dark)
                }
            },
            actions.setAppearance, stringResource(R.string.settings_appearance),
        )
        OutlinedButton(
            onClick = {
                // A call parked by "Move to device" is not a live call of the core, but leaving would abandon it.
                exitHandoff = actions.handoffHoldsCall()
                if (state.liveCalls.isNotEmpty() || exitHandoff) confirmExit = true else performExit()
            },
            enabled = !exiting,
            modifier = Modifier.fillMaxWidth().padding(top = 16.dp).heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("settingsExitApp"),
        ) {
            Text(stringResource(if (exiting) R.string.settings_exiting else R.string.settings_exit_title))
        }
        Text(
            stringResource(R.string.settings_exit_description),
            style = MaterialTheme.typography.bodyMedium,
            color = scheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 8.dp),
        )
        if (exitFailed) NoticeRow(stringResource(R.string.settings_exit_failed), isError = true)

        SectionTitle(stringResource(R.string.settings_diagnostics_about))
        SettingsDisclosure(
            stringResource(R.string.settings_about),
            Modifier.testTag("settingsAbout"),
            icon = DringgIcons.Info,
        ) {
            Text(stringResource(R.string.settings_version, appVersion), style = MaterialTheme.typography.bodyLarge, color = scheme.onSurface)
            Text(
                stringResource(R.string.settings_free_software),
                style = MaterialTheme.typography.bodyMedium,
                color = scheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 8.dp),
            )
            SettingsActionRow(stringResource(R.string.settings_diagnostics), actions.openDiagnostics, Modifier.testTag("diagnostics"))
        }
        Spacer(Modifier.size(24.dp))
    }
}

/** The opt-in belongs to the Android process, independent of the activity ViewModel and SIP accounts. */
@Composable
private fun BackgroundCallingSettings(
    microphoneGranted: Boolean,
    openAppSettings: () -> Unit,
    localNetworkGranted: Boolean = true,
    canRequestLocalNetwork: Boolean = true,
    hasLocalAccounts: Boolean = false,
    onRequestLocalNetwork: () -> Unit = {},
) {
    val context = LocalContext.current
    var enabled by remember(context) { mutableStateOf(BackgroundCalling.isEnabled(context)) }
    var notificationsBlocked by remember(context) { mutableStateOf(false) }
    var startFailed by remember(context) { mutableStateOf(false) }
    var fullScreenAllowed by remember(context) { mutableStateOf(IncomingCallAccess.canUseFullScreen(context)) }

    fun change(value: Boolean) {
        val success = BackgroundCalling.setEnabled(context, value)
        enabled = BackgroundCalling.isEnabled(context)
        startFailed = value && !success
        notificationsBlocked = !BackgroundCalling.notificationsAllowed(context)
    }

    val notificationPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted && NotificationManagerCompat.from(context).areNotificationsEnabled()) {
            change(true)
        } else {
            // Never keep an enabled preference when the user could not see incoming-call notifications.
            change(false)
            notificationsBlocked = true
        }
    }

    LifecycleResumeEffect(context) {
        enabled = BackgroundCalling.isEnabled(context)
        notificationsBlocked = !BackgroundCalling.notificationsAllowed(context)
        fullScreenAllowed = IncomingCallAccess.canUseFullScreen(context)
        onPauseOrDispose { }
    }

    val localNetworkNeeded = Build.VERSION.SDK_INT >= 37 && hasLocalAccounts && !localNetworkGranted
    SettingsDisclosure(
        title = stringResource(R.string.settings_call_permissions),
        modifier = Modifier.testTag("settingsCallPermissions"),
        summary = stringResource(
            if (microphoneGranted && fullScreenAllowed && !notificationsBlocked && !localNetworkNeeded)
                R.string.settings_permissions_ready else R.string.settings_permissions_needed,
        ),
        icon = DringgIcons.Lock,
    ) {
        val label = stringResource(R.string.settings_keep_connected)
        val onToggle: (Boolean) -> Unit = { value ->
            startFailed = false
            when {
                !value -> change(false)
                Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED ->
                    notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
                !BackgroundCalling.notificationsAllowed(context) -> notificationsBlocked = true
                else -> change(true)
            }
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = MobileSize.ROW.dp)
                .toggleable(value = enabled, role = Role.Switch, onValueChange = onToggle)
                .testTag("backgroundCalling"),
        ) {
            Text(label, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurface, modifier = Modifier.weight(1f))
            Spacer(Modifier.width(12.dp))
            Switch(checked = enabled, onCheckedChange = null)
        }
        SettingsActionRow(
            stringResource(R.string.settings_microphone), openAppSettings,
            value = stringResource(if (microphoneGranted) R.string.settings_allowed else R.string.settings_not_allowed),
            icon = DringgIcons.Mic,
        )
        if (Build.VERSION.SDK_INT >= 37) {
            SettingsActionRow(
                title = stringResource(R.string.settings_local_network),
                onClick = {
                    if (!localNetworkGranted && canRequestLocalNetwork) onRequestLocalNetwork()
                    else openAppSettings()
                },
                value = stringResource(if (localNetworkGranted) R.string.settings_allowed else R.string.settings_not_allowed),
                modifier = Modifier.testTag("localNetworkSettings"),
                icon = DringgIcons.Wifi,
            )
        }
        if (notificationsBlocked) {
            NoticeRow(stringResource(R.string.settings_background_notifications_required), isError = true, modifier = Modifier.padding(top = 8.dp))
            TextButton(onClick = openAppSettings) { Text(stringResource(R.string.action_open_system_settings)) }
        }
        if (startFailed) NoticeRow(stringResource(R.string.settings_background_start_failed), isError = true, modifier = Modifier.padding(top = 8.dp))

        if (Build.VERSION.SDK_INT >= 34) {
            SettingsActionRow(
                title = stringResource(R.string.incoming_full_screen_title),
                value = stringResource(if (fullScreenAllowed) R.string.settings_allowed else R.string.settings_not_allowed),
                onClick = {
                    try {
                        context.startActivity(IncomingCallAccess.settingsIntent(context))
                    } catch (_: ActivityNotFoundException) {
                        openAppSettings()
                    }
                },
                modifier = Modifier.testTag("fullScreenCallSettings"),
                icon = DringgIcons.Phone,
            )
        }
        SettingsActionRow(stringResource(R.string.settings_battery), onClick = {
            try {
                context.startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
            } catch (_: ActivityNotFoundException) {
                openAppSettings()
            }
        })
        SettingsDisclosure(stringResource(R.string.settings_calling_help), Modifier.testTag("settingsCallingHelp")) {
            Text(stringResource(R.string.settings_background_calls_note), style = MaterialTheme.typography.bodyLarge)
            Text(stringResource(R.string.incoming_full_screen_note), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(top = 12.dp))
        }
    }
}

/**
 * Material 3 single-choice segmented button row that stacks cleanly into a vertical radio group when system
 * font scaling >= 1.5x so 3-option labels never crush mid-word on narrow phones.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun <T> SegmentedChoice(
    options: List<T>,
    selected: T,
    label: @Composable (T) -> String,
    onSelect: (T) -> Unit,
    description: String,
    enabled: (T) -> Boolean = { true },
) {
    if (LocalDensity.current.fontScale >= 1.5f) {
        val scheme = MaterialTheme.colorScheme
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .selectableGroup()
                .semantics { contentDescription = description },
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (o in options) {
                val isSelected = o == selected
                val isEnabled = enabled(o)
                Surface(
                    shape = MaterialTheme.shapes.medium,
                    color = if (isSelected) scheme.secondaryContainer else scheme.surfaceContainerLow,
                    border = BorderStroke(1.dp, if (isSelected) scheme.primary else scheme.outline),
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                        .clip(MaterialTheme.shapes.medium)
                        .selectable(selected = isSelected, enabled = isEnabled, role = Role.RadioButton) { onSelect(o) },
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    ) {
                        if (isSelected) {
                            Icon(DringgIcons.Check, null, Modifier.size(18.dp), tint = scheme.onSecondaryContainer)
                        }
                        Text(
                            label(o),
                            style = MaterialTheme.typography.labelLarge,
                            color = when {
                                !isEnabled -> LocalDringgExtendedColors.current.inkTertiary
                                isSelected -> scheme.onSecondaryContainer
                                else -> scheme.onSurface
                            },
                        )
                    }
                }
            }
        }
    } else {
        SingleChoiceSegmentedButtonRow(
            Modifier.fillMaxWidth().heightIn(min = MobileSize.TOUCH_TARGET.dp).semantics { contentDescription = description },
        ) {
            options.forEachIndexed { i, o ->
                SegmentedButton(
                    selected = o == selected,
                    onClick = { onSelect(o) },
                    enabled = enabled(o),
                    shape = SegmentedButtonDefaults.itemShape(i, options.size),
                    modifier = Modifier.heightIn(min = MobileSize.TOUCH_TARGET.dp),
                    label = { Text(label(o)) },
                )
            }
        }
    }
}

// ---- account form ----

class FormActions(
    val change: (AccountForm) -> Unit,
    val save: () -> Unit,
    val delete: (Uuid) -> Unit,
    val close: () -> Unit,
)

@Composable
fun AccountFormScreen(ui: FormUi, actions: FormActions, modifier: Modifier = Modifier) {
    val f = ui.form
    val scheme = MaterialTheme.colorScheme
    val formKey = f.editingId?.toString() ?: "new"
    val initialForm = remember(ui.isNew, formKey) { f }
    val isDirty = f != initialForm
    var showPassword by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var confirmDiscard by remember(ui.isNew, formKey) { mutableStateOf(false) }
    val requestClose = {
        if (isDirty) confirmDiscard = true else actions.close()
    }
    BackHandler(enabled = isDirty && !confirmDiscard && !confirmDelete) {
        confirmDiscard = true
    }

    val advancedSipHasCustom = f.transport != StoredTransport.Udp ||
        f.srtp != StoredSrtp.Disabled ||
        f.allowInsecureSrtp ||
        f.authUsername.isNotBlank() ||
        f.outboundProxy.isNotBlank() ||
        f.expiry.isNotBlank() ||
        !f.enabled
    val advancedSipProblems = f.problems.filter {
        it.field == Field.Transport ||
            it.field == Field.Srtp ||
            it.field == Field.AuthUsername ||
            it.field == Field.OutboundProxy ||
            it.field == Field.Expiry
    }
    val pbxHasCustom = f.parkTemplate.isNotBlank() || f.parkSlots.isNotBlank() || f.pickupCode.isNotBlank()
    val pbxProblems = f.problems.filter {
        it.field == Field.ParkTemplate || it.field == Field.ParkSlots || it.field == Field.PickupCode
    }
    var advancedSipExpanded by rememberSaveable(formKey) {
        mutableStateOf(advancedSipHasCustom || advancedSipProblems.isNotEmpty())
    }
    var pbxExpanded by rememberSaveable(formKey) {
        mutableStateOf(pbxHasCustom || pbxProblems.isNotEmpty())
    }
    LaunchedEffect(advancedSipProblems) {
        if (advancedSipProblems.isNotEmpty()) advancedSipExpanded = true
    }
    LaunchedEffect(pbxProblems) {
        if (pbxProblems.isNotEmpty()) pbxExpanded = true
    }
    val backLabel = stringResource(R.string.action_back)
    val focusManager = LocalFocusManager.current
    val nextAction = KeyboardActions(onNext = { focusManager.moveFocus(FocusDirection.Down) })
    val doneAction = KeyboardActions(onDone = {
        focusManager.clearFocus()
        if (f.canSave && !ui.saving) actions.save()
    })

    Column(
        modifier
            .fillMaxSize()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = MobileSize.GUTTER.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = requestClose, modifier = Modifier.semantics { contentDescription = backLabel }) {
                Icon(DringgIcons.Back, null)
            }
            Text(
                stringResource(if (ui.isNew) R.string.form_add_title else R.string.form_edit_title),
                style = MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
                modifier = Modifier.semantics { heading() },
            )
        }
        ui.error?.let { ErrorBanner(it, onDismiss = { actions.change(f) }, modifier = Modifier.padding(vertical = 8.dp)) }

        FormField(
            label = stringResource(R.string.form_name),
            value = f.displayName,
            problem = f.problem(Field.DisplayName),
            tag = "field_displayName",
            imeAction = ImeAction.Next,
            keyboardActions = nextAction,
        ) { actions.change(f.copy(displayName = it)) }
        FormField(
            label = stringResource(R.string.form_username),
            value = f.username,
            problem = f.problem(Field.Username).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() },
            tag = "field_username",
            imeAction = ImeAction.Next,
            keyboardActions = nextAction,
            required = true,
        ) { actions.change(f.copy(username = it)) }
        FormField(
            label = stringResource(R.string.form_domain),
            value = f.domain,
            problem = f.problem(Field.Domain).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() },
            tag = "field_domain",
            keyboard = KeyboardType.Uri,
            imeAction = ImeAction.Next,
            keyboardActions = nextAction,
            required = true,
        ) { actions.change(f.copy(domain = it)) }
        FormField(
            label = stringResource(R.string.form_password),
            value = f.password,
            problem = null,
            tag = "field_password",
            keyboard = KeyboardType.Password,
            imeAction = if (advancedSipExpanded || pbxExpanded) ImeAction.Next else ImeAction.Done,
            keyboardActions = if (advancedSipExpanded || pbxExpanded) nextAction else doneAction,
            placeholder = f.passwordPlaceholder,
            visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            trailingIcon = {
                TextButton(onClick = { showPassword = !showPassword }) {
                    Text(stringResource(if (showPassword) R.string.form_hide else R.string.form_show))
                }
            },
        ) { actions.change(f.copy(password = it)) }

        Spacer(Modifier.height(16.dp))
        SettingsDisclosure(
            title = stringResource(R.string.form_advanced_sip_title),
            expanded = advancedSipExpanded,
            onExpandedChange = { advancedSipExpanded = it },
            modifier = Modifier.testTag("formAdvancedSip"),
            summary = stringResource(R.string.form_advanced_sip_summary),
        ) {
            FieldLabel(stringResource(R.string.form_transport))
            SegmentedChoice(
                StoredTransport.entries, f.transport, { it.label }, { actions.change(f.copy(transport = it)) }, stringResource(R.string.form_transport),
                enabled = { f.isTransportSelectable(it) },
            )
            if (!f.tlsAvailable) {
                Text(f.tlsUnavailableExplanation, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
            }
            f.problem(Field.Transport)?.let { FieldError(it) }
            val sig = SignallingSecurity.make(f.transport)
            Text(sig.text, style = MaterialTheme.typography.labelMedium, color = scheme.onSurface, modifier = Modifier.padding(top = 6.dp))
            Text(sig.detail, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)

            FieldLabel(stringResource(R.string.form_srtp))
            SegmentedChoice(
                StoredSrtp.entries, f.srtp,
                {
                    when (it) {
                        StoredSrtp.Disabled -> stringResource(R.string.srtp_off)
                        StoredSrtp.Optional -> stringResource(R.string.srtp_optional)
                        StoredSrtp.Mandatory -> stringResource(R.string.srtp_mandatory)
                    }
                },
                { actions.change(f.copy(srtp = it)) }, stringResource(R.string.form_srtp_a11y),
            )
            if (f.srtpNeedsInsecureOptIn) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                        .padding(top = 8.dp)
                        .toggleable(value = f.allowInsecureSrtp, role = Role.Checkbox) { actions.change(f.copy(allowInsecureSrtp = it)) },
                ) {
                    Checkbox(checked = f.allowInsecureSrtp, onCheckedChange = null)
                    Spacer(Modifier.width(12.dp))
                    Text(stringResource(R.string.form_allow_insecure_srtp), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurface)
                }
                NoticeRow(AccountForm.INSECURE_SRTP_WARNING, isError = false)
                f.problem(Field.Srtp)?.let { FieldError(it) }
            }

            FormField(
                label = stringResource(R.string.form_auth_name),
                value = f.authUsername,
                problem = f.problem(Field.AuthUsername),
                tag = "field_authUsername",
                imeAction = ImeAction.Next,
                keyboardActions = nextAction,
            ) { actions.change(f.copy(authUsername = it)) }
            FormField(
                label = stringResource(R.string.form_proxy),
                value = f.outboundProxy,
                problem = f.problem(Field.OutboundProxy),
                tag = "field_proxy",
                keyboard = KeyboardType.Uri,
                imeAction = ImeAction.Next,
                keyboardActions = nextAction,
            ) { actions.change(f.copy(outboundProxy = it)) }
            FormField(
                label = stringResource(R.string.form_expiry),
                value = f.expiry,
                problem = f.problem(Field.Expiry),
                tag = "field_expiry",
                keyboard = KeyboardType.Number,
                imeAction = if (pbxExpanded) ImeAction.Next else ImeAction.Done,
                keyboardActions = if (pbxExpanded) nextAction else doneAction,
            ) { actions.change(f.copy(expiry = it)) }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                    .padding(top = 12.dp)
                    .toggleable(value = f.enabled, role = Role.Switch) { actions.change(f.copy(enabled = it)) },
            ) {
                Text(stringResource(R.string.form_use_account), style = MaterialTheme.typography.bodyLarge, color = scheme.onSurface, modifier = Modifier.weight(1f))
                Spacer(Modifier.width(12.dp))
                Switch(checked = f.enabled, onCheckedChange = null)
            }
        }

        Spacer(Modifier.height(12.dp))
        SettingsDisclosure(
            title = stringResource(R.string.form_pbx_handoff_title),
            expanded = pbxExpanded,
            onExpandedChange = { pbxExpanded = it },
            modifier = Modifier.testTag("formPbxHandoff"),
            summary = stringResource(R.string.form_pbx_handoff_summary),
        ) {
            Text(
                stringResource(R.string.move_settings_title),
                style = MaterialTheme.typography.titleSmall,
                color = scheme.onSurface,
                modifier = Modifier.padding(top = 4.dp).semantics { heading() },
            )
            Text(stringResource(R.string.move_settings_help), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            FormField(
                label = stringResource(R.string.move_settings_code),
                value = f.parkTemplate,
                problem = f.problem(Field.ParkTemplate),
                tag = "field_parkTemplate",
                keyboard = KeyboardType.Ascii,
                imeAction = ImeAction.Next,
                keyboardActions = nextAction,
            ) { actions.change(f.copy(parkTemplate = it)) }
            Text(stringResource(R.string.move_settings_code_help), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            FormField(
                label = stringResource(R.string.move_settings_slots),
                value = f.parkSlots,
                problem = f.problem(Field.ParkSlots),
                tag = "field_parkSlots",
                keyboard = KeyboardType.Ascii,
                imeAction = ImeAction.Next,
                keyboardActions = nextAction,
            ) { actions.change(f.copy(parkSlots = it)) }
            Text(stringResource(R.string.move_settings_slots_help), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
            FormField(
                label = stringResource(R.string.pickup_settings_label),
                value = f.pickupCode,
                problem = f.problem(Field.PickupCode),
                tag = "field_pickupCode",
                keyboard = KeyboardType.Phone,
                imeAction = ImeAction.Done,
                keyboardActions = doneAction,
            ) { actions.change(f.copy(pickupCode = it)) }
            Text(stringResource(R.string.pickup_settings_help), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
        }

        PillButton(
            stringResource(if (ui.saving) R.string.form_saving else R.string.form_save),
            actions.save,
            scheme.primary,
            scheme.onPrimary,
            Modifier.fillMaxWidth().padding(top = 16.dp).testTag("saveAccount"),
            enabled = f.canSave && !ui.saving,
            minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )
        f.saveBlockedReason?.let {
            Text(
                it,
                style = MaterialTheme.typography.bodySmall,
                color = scheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 4.dp).testTag("saveBlockedReason"),
            )
        }
        if (!ui.isNew && f.editingId != null) {
            OutlinedButton(
                onClick = { confirmDelete = true },
                modifier = Modifier.fillMaxWidth().padding(top = 16.dp).heightIn(min = MobileSize.TOUCH_TARGET.dp),
            ) {
                Text(stringResource(R.string.form_delete_account), color = scheme.error)
            }
        }
        Spacer(Modifier.size(32.dp))
    }
    if (confirmDiscard) {
        AlertDialog(
            onDismissRequest = { confirmDiscard = false },
            title = { Text(stringResource(R.string.discard_changes_title)) },
            text = { Text(stringResource(R.string.discard_changes_body)) },
            confirmButton = {
                TextButton(onClick = { confirmDiscard = false; actions.close() }) {
                    Text(stringResource(R.string.action_discard), color = scheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = { confirmDiscard = false }) {
                    Text(stringResource(R.string.action_keep_editing))
                }
            },
        )
    }
    if (confirmDelete && f.editingId != null) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text(stringResource(R.string.form_delete_title, f.displayName.ifBlank { "${f.username}@${f.domain}" })) },
            text = { Text(stringResource(R.string.form_delete_body)) },
            confirmButton = {
                TextButton(onClick = { confirmDelete = false; actions.delete(f.editingId!!) }) {
                    Text(stringResource(R.string.action_delete), color = scheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text(stringResource(R.string.action_cancel)) } },
        )
    }
}

// ---- diagnostics ----

class DiagnosticsActions(
    val close: () -> Unit,
    val text: suspend () -> String,
    val setLevel: (DiagnosticsLogLevel) -> Unit,
    val simulateIncoming: (() -> Unit)?,
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DiagnosticsScreen(levelThisLaunch: DiagnosticsLogLevel, nextLevel: DiagnosticsLogLevel, actions: DiagnosticsActions, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    var report by remember { mutableStateOf("") }
    var paused by rememberSaveable { mutableStateOf(false) }
    val context = LocalContext.current
    val snackbarHostState = LocalSnackbarHostState.current
    val scope = rememberCoroutineScope()
    val copiedLabel = stringResource(R.string.copied_diagnostics)
    val shareChooserTitle = stringResource(R.string.diag_share_chooser)
    val backLabel = stringResource(R.string.action_back)
    val refreshState = stringResource(if (paused) R.string.diag_updates_paused else R.string.diag_updates_live)
    LaunchedEffect(paused) {
        if (paused) {
            if (report.isEmpty()) report = actions.text()
            return@LaunchedEffect
        }
        while (true) {
            report = actions.text()
            delay(1000)
        }
    }
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = actions.close, modifier = Modifier.semantics { contentDescription = backLabel }) { Icon(DringgIcons.Back, null) }
            Text(stringResource(R.string.diag_title), style = MaterialTheme.typography.headlineSmall, color = scheme.onSurface, modifier = Modifier.semantics { heading() })
        }
        Text(
            stringResource(R.string.diag_intro),
            style = MaterialTheme.typography.bodyMedium,
            color = scheme.onSurfaceVariant,
        )
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            modifier = Modifier.padding(top = 12.dp),
        ) {
            OutlinedButton(
                onClick = { paused = !paused },
                modifier = Modifier
                    .testTag("diagnosticsPauseToggle")
                    .semantics { stateDescription = refreshState },
            ) {
                Icon(if (paused) DringgIcons.Resume else DringgIcons.Pause, null, Modifier.size(18.dp))
                Spacer(Modifier.width(6.dp))
                Text(stringResource(if (paused) R.string.diag_resume else R.string.diag_pause))
            }
            OutlinedButton(onClick = { scope.launch { copyWithFeedback(context, actions.text(), copiedLabel, snackbarHostState, scope) } }) {
                Icon(DringgIcons.Copy, null, Modifier.size(18.dp)); Spacer(Modifier.width(6.dp)); Text(stringResource(R.string.action_copy))
            }
            OutlinedButton(onClick = {
                scope.launch {
                    val send = Intent(Intent.ACTION_SEND).apply {
                        type = "text/plain"
                        putExtra(Intent.EXTRA_SUBJECT, "Dringg Phone diagnostics")
                        putExtra(Intent.EXTRA_TEXT, actions.text())
                    }
                    context.startActivity(Intent.createChooser(send, shareChooserTitle))
                }
            }) { Text(stringResource(R.string.action_share)) }
        }
        SectionTitle(stringResource(R.string.diag_log_level))
        SegmentedChoice(DiagnosticsLogLevel.entries, nextLevel, { it.title }, actions.setLevel, stringResource(R.string.diag_log_level))
        Text(
            stringResource(R.string.diag_this_launch, levelThisLaunch.title),
            style = MaterialTheme.typography.bodySmall,
            color = scheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 4.dp),
        )
        actions.simulateIncoming?.let { sim ->
            SectionTitle(stringResource(R.string.settings_demo_mode))
            OutlinedButton(onClick = sim, modifier = Modifier.testTag("simulateIncoming")) { Text(stringResource(R.string.settings_simulate_call)) }
        }
        SectionTitle(stringResource(R.string.diag_report))
        Surface(shape = MaterialTheme.shapes.medium, color = scheme.surfaceContainerHigh, modifier = Modifier.fillMaxWidth()) {
            SelectionContainer {
                Text(
                    report,
                    style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    color = scheme.onSurface,
                    modifier = Modifier.padding(12.dp).testTag("diagnosticsReport"),
                )
            }
        }
        Spacer(Modifier.size(24.dp))
    }
}
