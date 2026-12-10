package org.dringg.phone.ui

import androidx.compose.ui.res.stringResource
import org.dringg.phone.R
import androidx.compose.ui.res.pluralStringResource
import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarDefaults
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.LifecycleResumeEffect
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.CallCardPresentation
import org.dringg.app.core.presentation.CallList
import org.dringg.phone.ui.components.DringgSnackbarHost
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.LocalSnackbarHostState
import org.dringg.phone.ui.screens.AccountFormScreen
import org.dringg.phone.ui.screens.AudioOutputSheet
import org.dringg.phone.ui.screens.CallActions
import org.dringg.phone.ui.screens.CallsScreen
import org.dringg.phone.ui.screens.ContactsScreen
import org.dringg.phone.ui.screens.DiagnosticsActions
import org.dringg.phone.ui.screens.DiagnosticsScreen
import org.dringg.phone.ui.screens.FormActions
import org.dringg.phone.ui.screens.HistoryActions
import org.dringg.phone.ui.screens.HistoryScreen
import org.dringg.phone.ui.screens.IncomingCallBanner
import org.dringg.phone.ui.screens.KeypadActions
import org.dringg.phone.ui.screens.KeypadScreen
import org.dringg.phone.ui.screens.SettingsActions
import org.dringg.phone.ui.screens.SettingsScreen
import org.dringg.phone.ui.screens.TransferSheet
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.DringgTheme
import org.dringg.phone.ui.theme.color
import org.dringg.phone.ui.theme.onStateOk

/**
 * Asks for RECORD_AUDIO only when the user first places or answers a call (never at launch), with a short rationale
 * first. The call proceeds whatever the answer is (a denial shows "Microphone access is off" on the call).
 * Notification permission is requested separately when the user enables background calling in Settings.
 */
class MicrophoneGate(private val hasPermission: () -> Boolean, private val showRationale: (() -> Unit) -> Unit) {
    fun run(action: () -> Unit) {
        if (hasPermission()) action() else showRationale(action)
    }
}

@Composable
fun rememberMicrophoneGate(vm: AppViewModel): MicrophoneGate {
    val context = LocalContext.current
    var pending by remember { mutableStateOf<(() -> Unit)?>(null) }
    var rationale by remember { mutableStateOf(false) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        vm.setMicrophoneGranted(granted)
        pending?.invoke()
        pending = null
    }
    if (rationale) {
        AlertDialog(
            onDismissRequest = { rationale = false; pending?.invoke(); pending = null },
            title = { Text(stringResource(R.string.mic_rationale_title)) },
            text = {
                Text(stringResource(R.string.mic_rationale_body))
            },
            confirmButton = {
                TextButton(onClick = { rationale = false; launcher.launch(Manifest.permission.RECORD_AUDIO) }) { Text(stringResource(R.string.action_continue)) }
            },
            dismissButton = {
                TextButton(onClick = { rationale = false; pending?.invoke(); pending = null }) { Text(stringResource(R.string.action_not_now)) }
            },
        )
    }
    return remember(vm) {
        MicrophoneGate(
            hasPermission = {
                (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
                    .also(vm::setMicrophoneGranted)
            },
            showRationale = { action ->
                pending = action
                rationale = true
            },
        )
    }
}

/**
 * Asks for ACCESS_LOCAL_NETWORK on Android 17 (API 37+) only when an account targets a local/private host
 * (never at cold launch), showing a short plain-language rationale dialog before the Android prompt.
 */
class LocalNetworkGate(private val onRequest: () -> Unit) {
    fun request() = onRequest()
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
fun rememberLocalNetworkGate(vm: AppViewModel): LocalNetworkGate {
    val context = LocalContext.current
    var rationale by remember { mutableStateOf(false) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (Build.VERSION.SDK_INT >= 37) {
            val activity = context.findActivity()
            val canRequest = granted || (activity?.shouldShowRequestPermissionRationale(Manifest.permission.ACCESS_LOCAL_NETWORK) == true)
            vm.setLocalNetworkGranted(granted, canRequest)
        }
    }
    if (rationale && Build.VERSION.SDK_INT >= 37) {
        val dialogTitle = stringResource(R.string.local_network_rationale_title)
        AlertDialog(
            onDismissRequest = { rationale = false },
            modifier = Modifier.testTag("localNetworkRationaleDialog").semantics { contentDescription = dialogTitle },
            icon = {
                Box(
                    modifier = Modifier
                        .size(40.dp)
                        .clip(CircleShape)
                        .background(Colors.ACCENT_SUBTLE.color()),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(DringgIcons.Wifi, contentDescription = null, modifier = Modifier.size(22.dp), tint = Colors.ACCENT.color())
                }
            },
            title = { Text(dialogTitle, textAlign = TextAlign.Center) },
            text = { Text(stringResource(R.string.local_network_rationale_body)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        rationale = false
                        vm.markLocalNetworkRequested()
                        launcher.launch(Manifest.permission.ACCESS_LOCAL_NETWORK)
                    },
                    modifier = Modifier.heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("localNetworkContinue"),
                ) { Text(stringResource(R.string.action_continue)) }
            },
            dismissButton = {
                TextButton(
                    onClick = { rationale = false },
                    modifier = Modifier.heightIn(min = MobileSize.TOUCH_TARGET.dp).testTag("localNetworkNotNow"),
                ) { Text(stringResource(R.string.action_not_now)) }
            },
        )
    }
    return remember(vm, context) {
        LocalNetworkGate {
            if (Build.VERSION.SDK_INT < 37) return@LocalNetworkGate
            val granted = ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.ACCESS_LOCAL_NETWORK,
            ) == PackageManager.PERMISSION_GRANTED
            if (granted) {
                vm.setLocalNetworkGranted(true, canRequest = true)
            } else {
                rationale = true
            }
        }
    }
}

@Composable
fun DringgApp(vm: AppViewModel, exitApp: () -> Boolean = { false }) {
    val appearance by vm.appearance.collectAsStateWithLifecycle()
    DringgTheme(appearance) { DringgRoot(vm, exitApp) }
}

@Composable
private fun DringgRoot(vm: AppViewModel, exitApp: () -> Boolean) {
    val state by vm.state.collectAsStateWithLifecycle()
    val meta by vm.meta.collectAsStateWithLifecycle()
    val tab by vm.tab.collectAsStateWithLifecycle()
    val overlay by vm.overlay.collectAsStateWithLifecycle()
    val callScreenMinimized by vm.callScreenMinimized.collectAsStateWithLifecycle()
    val dial by vm.dialUi.collectAsStateWithLifecycle()
    val contactCalling by vm.contactCalling.collectAsStateWithLifecycle()
    val history by vm.historyUi.collectAsStateWithLifecycle()
    val transfer by vm.transferUi.collectAsStateWithLifecycle()
    val move by vm.moveUi.collectAsStateWithLifecycle()
    val handoff by vm.handoffSnapshot.collectAsStateWithLifecycle()
    val handoffInputs by vm.handoffInputs.collectAsStateWithLifecycle()
    val form by vm.formUi.collectAsStateWithLifecycle()
    val appearance by vm.appearance.collectAsStateWithLifecycle()
    val nextLevel by vm.nextLogLevel.collectAsStateWithLifecycle()
    val micGranted by vm.microphoneGranted.collectAsStateWithLifecycle()
    val localNetworkGranted by vm.localNetworkGranted.collectAsStateWithLifecycle()
    val canRequestLocalNetwork by vm.canRequestLocalNetwork.collectAsStateWithLifecycle()
    val localAccountIds by vm.localAccountIds.collectAsStateWithLifecycle()
    val localNetworkBlockedAccounts by vm.localNetworkBlockedAccounts.collectAsStateWithLifecycle()
    val localNetworkPromptRequested by vm.localNetworkPromptRequested.collectAsStateWithLifecycle()
    val callAudio by vm.callAudio.collectAsStateWithLifecycle()
    val audioSheetOpen by vm.audioSheetOpen.collectAsStateWithLifecycle()
    val inlineError by vm.inlineError.collectAsStateWithLifecycle()
    val hostedState = vm.hostedGateway?.state?.collectAsStateWithLifecycle()?.value
    LifecycleResumeEffect(vm.hostedGateway) {
        vm.hostedGateway?.expireRealtimeOnResume()
        onPauseOrDispose { }
    }
    val context = LocalContext.current
    val mic = rememberMicrophoneGate(vm)
    val localNetworkGate = rememberLocalNetworkGate(vm)
    LaunchedEffect(localNetworkPromptRequested) {
        if (localNetworkPromptRequested) {
            vm.consumeLocalNetworkPromptRequest()
            localNetworkGate.request()
        }
    }
    val answerIncoming = rememberIncomingAnswer(vm, mic)
    val openAppSettings = remember(context) {
        {
            context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
        }
    }
    val formActions = remember(vm) { FormActions(vm::formChanged, vm::saveForm, vm::deleteAccount, { vm.back() }) }
    val diagnosticsActions = remember(vm) {
        DiagnosticsActions({ vm.back() }, vm::diagnosticsText, vm::setNextLogLevel, if (vm.isDemo) vm::simulateIncomingCall else null)
    }
    val keypadActions = remember(vm, mic, localNetworkGate, openAppSettings) {
        KeypadActions(
            press = vm::pressKey, longPressZero = vm::longPressZero, backspace = vm::backspace, clear = vm::clearDial,
            textChanged = vm::dialTextChanged, call = { mic.run { vm.call() } }, setPadMode = vm::setPadMode,
            selectProfile = vm::selectProfile, dismissError = vm::dismissDialError, addAccount = vm::startAddAccount,
            editAccount = vm::startEditAccount, retryRegistration = vm::retryRegistration,
            receiveCallsHere = { vm.hostedGateway?.receiveCallsHere(it) },
            automaticRinging = { vm.hostedGateway?.useAutomaticRinging(it) },
            allowLocalNetwork = { localNetworkGate.request() },
            openSystemSettings = openAppSettings,
        )
    }
    val historyActions = remember(vm, mic) {
        HistoryActions(
            callBack = { id -> mic.run { vm.callBack(id) } }, delete = { vm.deleteHistory(it) },
            clearAll = { vm.clearHistory() }, loadMoreIfNeeded = vm::loadMoreHistoryIfNeeded, dismissError = vm::dismissHistoryError,
            openKeypad = { vm.selectTab(Tab.Keypad) },
        )
    }
    val settingsActions = remember(vm, openAppSettings, exitApp, localNetworkGate) {
        SettingsActions(
            addAccount = vm::startAddAccount, editAccount = vm::startEditAccount,
            setEnabled = { id, on -> vm.setAccountEnabled(id, on) }, retry = vm::retryRegistration,
            setAppearance = vm::setAppearance, openDiagnostics = vm::openDiagnostics, openMicrophoneSettings = openAppSettings,
            exitApp = exitApp,
            handoffHoldsCall = { vm.container.handoff.holdsCall },
            exitAfterHandoff = vm::exitAfterHandoff,
            requestLocalNetwork = { localNetworkGate.request() },
        )
    }

    val snackbarHostState = remember { SnackbarHostState() }
    val showCallOverlay = state.calls.isNotEmpty() && !callScreenMinimized
    val showReturnToCallBar = state.liveCalls.isNotEmpty() && callScreenMinimized

    BackHandler(enabled = audioSheetOpen || transfer != null || move != null || overlay != null || showCallOverlay || tab != Tab.Keypad) { vm.back() }

    CompositionLocalProvider(LocalSnackbarHostState provides snackbarHostState) {
        Scaffold(
            containerColor = Colors.BG.color(),
            snackbarHost = { DringgSnackbarHost(snackbarHostState) },
            bottomBar = { if (overlay == null && !showCallOverlay) BottomNavigation(tab, state.missedCalls.size, vm::selectTab) },
        ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            if (showReturnToCallBar) {
                ReturnToCallBar(vm, state, onReturn = vm::restoreCallScreen)
            }
            state.lastError?.let { ErrorBanner(it, vm::dismissError, Modifier.fillMaxWidth().padding(horizontal = MobileSize.GUTTER.dp, vertical = 4.dp)) }
            inlineError?.let { ErrorBanner(it, vm::dismissInlineError, Modifier.fillMaxWidth().padding(horizontal = MobileSize.GUTTER.dp, vertical = 4.dp)) }
            if (vm.isDemo) {
                Text(
                    "Demo mode: scripted engine, no network",
                    style = MaterialTheme.typography.labelMedium, color = Colors.STATE_WARN.color(),
                    modifier = Modifier.padding(horizontal = MobileSize.GUTTER.dp).testTag("demoBadge"),
                )
            }
            AppStatus.incomingBanner(state)?.let { b ->
                if (!(showCallOverlay && overlay == null && CallList.expandedCallId(state) == b.call)) {
                    IncomingCallBanner(
                        b,
                        onAnswer = { answerIncoming(b.call) },
                        onDecline = { vm.hangUp(b.call) },
                        modifier = Modifier.padding(horizontal = MobileSize.GUTTER.dp, vertical = 8.dp),
                    )
                }
            }
            // "Move to device": the takeover prompts of this device (under a ringing call's banner), then this device's
            // own handoff status, which stays after the parked call's card is gone.
            for (incoming in handoff.incoming) {
                org.dringg.phone.ui.screens.TakeOverBanner(
                    org.dringg.app.core.presentation.HandoffPresentation.takeOver(incoming),
                    onTakeOver = { mic.run { vm.acceptHandoff(incoming.id) } },
                    onDecline = { vm.declineHandoff(incoming.id) },
                    modifier = Modifier.padding(horizontal = MobileSize.GUTTER.dp, vertical = 4.dp),
                )
            }
            handoff.source?.let { src ->
                org.dringg.phone.ui.screens.HandoffStatusBanner(
                    org.dringg.app.core.presentation.HandoffPresentation.sourceNotice(src, handoffInputs), vm::cancelHandoff,
                    Modifier.padding(horizontal = MobileSize.GUTTER.dp, vertical = 4.dp),
                )
            }
            Box(Modifier.fillMaxSize()) {
                when (val o = overlay) {
                    is Overlay.AccountEdit -> form?.let { f ->
                        AccountFormScreen(f, formActions)
                    }
                    Overlay.Diagnostics -> DiagnosticsScreen(
                        vm.logLevelThisLaunch, nextLevel,
                        diagnosticsActions,
                    )
                    null -> if (showCallOverlay) {
                        CallsTabHost(vm, state, micGranted, callAudio, answerIncoming, openAppSettings, handoffInputs)
                    } else when (tab) {
                        Tab.Keypad -> KeypadScreen(
                            state, dial, vm.padSendsTones(),
                            keypadActions,
                            hostedState = hostedState,
                            localNetworkBlockedAccounts = localNetworkBlockedAccounts,
                            canRequestLocalNetwork = canRequestLocalNetwork,
                        )
                        Tab.History -> HistoryScreen(
                            history,
                            historyActions,
                        )
                        Tab.Contacts -> ContactsScreen(
                            vm.contacts,
                            { address -> mic.run { vm.callContact(address) } },
                            org.dringg.app.core.presentation.Dial.callDisabledReason(
                                state.engine, state.profiles.isNotEmpty(), state.dialableProfiles.isNotEmpty(),
                                "contact", contactCalling, state.liveCalls.size,
                            ),
                            pickupAction = { contact, presence, account -> vm.pickupAction(contact.address, presence, account) },
                            pickUp = { contact, presence, account -> mic.run { vm.pickUp(contact.name, contact.address, presence, account) } },
                            placing = contactCalling,
                        )
                        Tab.Settings -> SettingsScreen(
                            state, meta, appearance, micGranted, vm.container.appVersion,
                            settingsActions,
                            hostedGateway = vm.hostedGateway,
                            localNetworkGranted = localNetworkGranted,
                            canRequestLocalNetwork = canRequestLocalNetwork,
                            localNetworkBlockedAccounts = localNetworkBlockedAccounts,
                            hasLocalAccounts = localAccountIds.isNotEmpty(),
                        )
                    }
                }
            }
        }
    }
    }
    transfer?.let { t ->
        TransferSheet(
            t = t,
            onModeChange = vm::setTransferMode,
            onContactQueryChange = vm::transferContactQueryChanged,
            onSelectContact = vm::selectTransferContact,
            onSelectNumber = vm::selectTransferNumber,
            onChange = vm::transferDestinationChanged,
            onSubmit = vm::submitTransfer,
            onClose = vm::closeTransfer,
        )
    }
    move?.let { m -> org.dringg.phone.ui.screens.MoveSheet(m, vm::toggleMoveTarget, vm::submitMove, vm::closeMove) }
    if (audioSheetOpen && callAudio.canPickRoute) {
        AudioOutputSheet(callAudio, vm::selectAudioEndpoint, vm::closeAudioSheet)
    }
}

/** Pinned green bar shown above tabs while a live call is minimized; isolates the 1 Hz duration ticker to the bar. */
@Composable
private fun ReturnToCallBar(
    vm: AppViewModel,
    state: org.dringg.app.core.state.AppState,
    onReturn: () -> Unit,
) {
    val focusedId = CallList.expandedCallId(state) ?: return
    val call = state.calls[focusedId] ?: return
    val now by vm.now.collectAsStateWithLifecycle()
    val card = CallCardPresentation.make(call, null)
    val duration = if (card.showsDuration) AppStatus.callDurationText(call, now) else null
    val text = if (duration != null) {
        stringResource(R.string.return_to_call_duration, card.remoteName, duration)
    } else {
        stringResource(R.string.return_to_call, card.remoteName)
    }
    val description = stringResource(R.string.return_to_call_a11y, card.remoteName, card.state.text)
    Surface(
        color = Colors.STATE_OK.color(),
        contentColor = onStateOk(),
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 44.dp)
            .clickable(role = Role.Button, onClick = onReturn)
            .testTag("returnToCallBar")
            .semantics { contentDescription = description },
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(DringgIcons.Phone, null, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(8.dp))
            Text(
                text = text,
                style = MaterialTheme.typography.labelLarge,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** Isolates the 1 Hz duration ticker to the full-screen call overlay so tabs and chrome do not recompose every second. */
@Composable
private fun CallsTabHost(
    vm: AppViewModel,
    state: org.dringg.app.core.state.AppState,
    micGranted: Boolean,
    callAudio: org.dringg.phone.telecom.CallAudioState,
    answerIncoming: (org.dringg.app.core.domain.CallId) -> Unit,
    openAppSettings: () -> Unit,
    handoffInputs: org.dringg.app.core.handoff.HandoffInputs,
) {
    val now by vm.now.collectAsStateWithLifecycle()
    val callActions = remember(vm, answerIncoming, openAppSettings, handoffInputs, callAudio) {
        CallActions(
            answer = answerIncoming, decline = vm::hangUp, hangUp = vm::hangUp,
            toggleMute = vm::toggleMute, toggleHold = vm::toggleHold, switchTo = vm::switchTo, hold = vm::hold,
            dismiss = vm::dismissCall, dismissTransferMessage = vm::dismissTransferMessage, openTransfer = vm::openTransfer,
            sendTone = vm::sendTone, addCall = vm::addCall, openMicrophoneSettings = openAppSettings,
            moveAction = { id -> vm.moveAction(id, handoffInputs) }, openMove = vm::openMove,
            onMinimize = vm::minimizeCallScreen,
            completeSupervisedTransfer = vm::completeSupervisedTransfer,
            cancelSupervisedTransfer = vm::cancelSupervisedTransfer,
            audioState = callAudio, onAudioTap = vm::onAudioControlTap, dismissAudioError = vm::dismissAudioError,
        )
    }
    CallsScreen(state, now, micGranted, callActions, modifier = Modifier.testTag("callOverlay"))
}

/** Icon above label, equal widths, the selected section on an accent-tinted pill (4 tabs, labels always visible). */
@Composable
internal fun BottomNavigation(selected: Tab, missed: Int, onSelect: (Tab) -> Unit) {
    val labels = Tab.entries.map { tab ->
        when (tab) {
            Tab.Keypad -> stringResource(R.string.tab_keypad)
            Tab.History -> stringResource(R.string.tab_history)
            Tab.Contacts -> stringResource(R.string.tab_contacts)
            Tab.Settings -> stringResource(R.string.tab_settings)
        }
    }
    val textMeasurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val direction = LocalLayoutDirection.current
    val insets = NavigationBarDefaults.windowInsets
    BoxWithConstraints {
        val itemWidth = with(density) {
            ((maxWidth.toPx() - insets.getLeft(density, direction) - insets.getRight(density, direction) -
                8.dp.toPx() * (labels.size - 1)) / labels.size).toInt().coerceAtLeast(1)
        }
        val labelStyle = MaterialTheme.typography.labelMedium
        val maxInlineLabelHeight = with(density) { 40.dp.toPx() }
        val fitsInRow = remember(labels, itemWidth, labelStyle, maxInlineLabelHeight) {
            labels.all { label ->
                val layout = textMeasurer.measure(label, labelStyle,
                    constraints = Constraints(maxWidth = itemWidth))
                layout.lineCount <= 2 && layout.size.height <= maxInlineLabelHeight &&
                    (0 until layout.lineCount - 1).all { line ->
                        label.getOrNull(layout.getLineEnd(line, visibleEnd = true))?.isWhitespace() == true
                    }
            }
        }
        if (fitsInRow) {
            NavigationBar(containerColor = Colors.SURFACE.color()) {
                for (t in Tab.entries) {
                    val icon = tabIcon(t)
                    val label = labels[t.ordinal]
                    val description = if (t == Tab.History && missed > 0) pluralStringResource(R.plurals.tab_calls_missed, missed, label, missed) else label
                    NavigationBarItem(
                        selected = t == selected,
                        onClick = { onSelect(t) },
                        icon = { TabIconWithBadge(t, icon, missed) },
                        label = {
                            Text(
                                label,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.fillMaxWidth().testTag("tabLabel_${t.name}"),
                                textAlign = TextAlign.Center,
                            )
                        },
                        colors = NavigationBarItemDefaults.colors(
                            selectedIconColor = Colors.ACCENT.color(),
                            selectedTextColor = Colors.ACCENT.color(),
                            indicatorColor = Colors.ACCENT_SUBTLE.color(),
                            unselectedIconColor = Colors.TEXT_SECONDARY.color(),
                            unselectedTextColor = Colors.TEXT_SECONDARY.color(),
                        ),
                        modifier = Modifier.testTag("tab_${t.name}").semantics { contentDescription = description },
                    )
                }
            }
        } else {
            Surface(color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .windowInsetsPadding(insets)
                        .horizontalScroll(rememberScrollState())
                        .selectableGroup()
                        .padding(horizontal = 4.dp, vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    for (t in Tab.entries) {
                        val isSelected = t == selected
                        val icon = tabIcon(t)
                        val label = labels[t.ordinal]
                        val description = if (t == Tab.History && missed > 0) pluralStringResource(R.plurals.tab_calls_missed, missed, label, missed) else label
                        val contentColor = if (isSelected) Colors.ACCENT.color() else Colors.TEXT_SECONDARY.color()
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterVertically),
                            modifier = Modifier
                                .widthIn(min = 64.dp)
                                .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                                .clip(RoundedCornerShape(12.dp))
                                .selectable(selected = isSelected, onClick = { onSelect(t) }, role = Role.Tab)
                                .padding(horizontal = 12.dp, vertical = 6.dp)
                                .testTag("tab_${t.name}")
                                .semantics { contentDescription = description },
                        ) {
                            Box(
                                contentAlignment = Alignment.Center,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(16.dp))
                                    .background(if (isSelected) Colors.ACCENT_SUBTLE.color() else androidx.compose.ui.graphics.Color.Transparent)
                                    .padding(horizontal = 16.dp, vertical = 4.dp),
                            ) {
                                TabIconWithBadge(t, icon, missed, tint = contentColor)
                            }
                            Text(
                                label,
                                style = labelStyle,
                                color = contentColor,
                                maxLines = 1,
                                softWrap = false,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.testTag("tabLabel_${t.name}"),
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun tabIcon(tab: Tab) = when (tab) {
    Tab.Keypad -> DringgIcons.Dialpad
    Tab.History -> DringgIcons.History
    Tab.Contacts -> DringgIcons.Contacts
    Tab.Settings -> DringgIcons.Settings
}

@Composable
private fun TabIconWithBadge(
    tab: Tab,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    missed: Int,
    tint: androidx.compose.ui.graphics.Color = androidx.compose.ui.graphics.Color.Unspecified,
) {
    val drawIcon: @Composable () -> Unit = {
        if (tint == androidx.compose.ui.graphics.Color.Unspecified) Icon(icon, null)
        else Icon(icon, null, modifier = Modifier.size(24.dp), tint = tint)
    }
    if (tab == Tab.History && missed > 0) {
        BadgedBox(badge = {
            Badge(
                containerColor = Colors.STATE_ERROR.color(),
                contentColor = Colors.ON_DESTRUCTIVE.color(),
            ) {
                Text(if (missed > 99) stringResource(R.string.badge_overflow) else missed.toString())
            }
        }) {
            drawIcon()
        }
    } else {
        drawIcon()
    }
}
