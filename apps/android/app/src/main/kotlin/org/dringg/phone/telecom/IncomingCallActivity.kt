package org.dringg.phone.telecom

import android.app.KeyguardManager
import android.content.Intent
import android.graphics.Color as AndroidColor
import android.os.Build
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.first
import org.dringg.app.core.domain.CallId
import org.dringg.app.core.domain.CallState
import org.dringg.app.core.handoff.HandoffTargetPhase
import org.dringg.app.core.presentation.AppStatus
import org.dringg.app.core.presentation.HandoffPresentation
import org.dringg.app.core.presentation.Text as CallText
import org.dringg.phone.AppContainer
import org.dringg.phone.DringgApplication
import org.dringg.phone.MainActivity
import org.dringg.phone.ManualExit
import org.dringg.phone.R
import org.dringg.phone.syncLanguage
import org.dringg.phone.ui.AppViewModel
import org.dringg.phone.ui.MicrophoneGate
import org.dringg.phone.ui.components.AmbientCallStageBackdrop
import org.dringg.phone.ui.components.CircularStageCallButton
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.StatusText
import org.dringg.phone.ui.components.dringgFocusRing
import org.dringg.phone.ui.rememberIncomingAnswer
import org.dringg.phone.ui.rememberMicrophoneGate
import org.dringg.phone.ui.screens.AudioOutputSheet
import org.dringg.phone.ui.screens.AudioRouteControl
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.DringgTheme
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import org.dringg.phone.ui.theme.TabularDisplay

/** A restricted call screen: safe over keyguard, with no access to accounts, history or settings. */
class IncomingCallActivity : ComponentActivity() {
    private val container: AppContainer get() = (application as DringgApplication).container
    private var request by mutableStateOf<IncomingCallRequest?>(null)
    private var answerIntent by mutableStateOf(false)
    /** A "Take over" prompt of "Move to device" (handoff id) instead of a SIP call. */
    private var handoffId by mutableStateOf<String?>(null)
    private var acceptIntent by mutableStateOf(false)
    private val vm: AppViewModel by viewModels {
        object : ViewModelProvider.Factory {
            @Suppress("UNCHECKED_CAST")
            override fun <T : ViewModel> create(modelClass: Class<T>): T = AppViewModel(container) as T
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        syncLanguage(this)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
        )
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
            val callAudio by vm.callAudio.collectAsStateWithLifecycle()
            val audioSheetOpen by vm.audioSheetOpen.collectAsStateWithLifecycle()
            val current = request
            var isKeyguardLocked by remember { mutableStateOf(checkKeyguardLocked()) }
            LifecycleResumeEffect(Unit) {
                isKeyguardLocked = checkKeyguardLocked()
                onPauseOrDispose { }
            }
            val microphone = rememberMicrophoneGate(vm)
            var acting by remember(current?.call?.raw, current?.let { state.calls[it.call]?.state }) { mutableStateOf(false) }
            val answer = rememberIncomingAnswer(vm, microphone) { answered ->
                if (!answered) acting = false
            }
            var consumed by rememberSaveable(current?.call?.raw, answerIntent) { mutableStateOf(false) }
            val takeOver = handoffId
            if (takeOver != null) {
                DringgTheme(appearance) { HandoffScreen(takeOver, microphone, isKeyguardLocked) }
                return@setContent
            }
            LaunchedEffect(current, state.engine, state.calls) {
                if (current == null || !current.isViewable(IncomingCallActionReceiver.session, state)) finish()
            }
            LaunchedEffect(current, answerIntent, consumed) {
                if (answerIntent && !consumed && current != null) {
                    lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                    consumed = true
                    if (current.isIncoming(IncomingCallActionReceiver.session, container.store.state)) {
                        acting = true
                        answer(current.call)
                    }
                }
            }
            DringgTheme(appearance) {
                val stage = LocalDringgExtendedColors.current.stage
                val call = current?.let { state.calls[it.call] }
                if (call != null && current.isViewable(IncomingCallActionReceiver.session, state)) {
                    val callerName = CallText.sanitize(CallText.remotePartyName(CallText.sanitize(call.remoteUri, maxCharacters = 159)), maxCharacters = 159)
                        .ifEmpty { getString(R.string.background_incoming_unknown) }
                    AmbientCallStageBackdrop(seed = callerName, modifier = Modifier.fillMaxSize().testTag("incomingCallScreen")) {
                        Column(
                            Modifier
                                .fillMaxSize()
                                .safeDrawingPadding()
                                .verticalScroll(rememberScrollState())
                                .padding(horizontal = 28.dp, vertical = 32.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(36.dp, Alignment.CenterVertically),
                        ) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                InitialsBadge(
                                    initials = CallText.initials(callerName),
                                    size = 88,
                                    colorSeed = callerName,
                                    darkStage = true,
                                    ringing = current.isIncoming(IncomingCallActionReceiver.session, state),
                                )
                                Text(
                                    callerName,
                                    style = MaterialTheme.typography.headlineLarge.copy(fontWeight = FontWeight.SemiBold),
                                    color = stage.inkPrimary,
                                    textAlign = TextAlign.Center,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.semantics { heading() },
                                )
                                IncomingCallStatusText(call.state, call.userHandled)
                                AppStatus.callDurationText(call, now)?.let { d ->
                                    val durationDescription = stringResource(R.string.call_duration_a11y, d)
                                    Text(
                                        d,
                                        style = TabularDisplay,
                                        color = stage.inkPrimary,
                                        modifier = Modifier.semantics { contentDescription = durationDescription },
                                    )
                                }
                            }
                            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(20.dp)) {
                                if (current.isIncoming(IncomingCallActionReceiver.session, state)) {
                                    IncomingActionControls(
                                        isKeyguardLocked = isKeyguardLocked,
                                        enabled = !acting,
                                        declineLabel = stringResource(R.string.background_decline_call),
                                        answerLabel = stringResource(R.string.incoming_answer),
                                        slideLabel = stringResource(R.string.incoming_slide_to_answer),
                                        declineTag = "incomingDecline",
                                        answerTag = "incomingAnswer",
                                        onDecline = {
                                            acting = true
                                            vm.hangUp(call.id)
                                        },
                                        onAnswer = {
                                            acting = true
                                            answer(call.id)
                                        },
                                    )
                                } else {
                                    if (callAudio.switchFailed) {
                                        NoticeRow(
                                            stringResource(R.string.audio_switch_failed),
                                            isError = true,
                                            darkStage = true,
                                            modifier = Modifier.fillMaxWidth().testTag("incomingAudioError"),
                                        ) {
                                            TextButton(
                                                onClick = vm::dismissAudioError,
                                                colors = ButtonDefaults.textButtonColors(contentColor = Color.White),
                                            ) { Text(stringResource(R.string.action_dismiss)) }
                                        }
                                    }
                                    Row(
                                        horizontalArrangement = Arrangement.spacedBy(28.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        AudioRouteControl(
                                            audio = callAudio,
                                            enabled = !call.isEnded && call.state != CallState.Incoming,
                                            onTap = vm::onAudioControlTap,
                                            darkStage = true,
                                            modifier = Modifier.testTag("incomingAudioControl"),
                                        )
                                        CircularStageCallButton(
                                            icon = DringgIcons.CallEnd,
                                            label = stringResource(R.string.incoming_hang_up),
                                            container = stage.endRed,
                                            contentColor = stage.onEndRed,
                                            enabled = !acting,
                                            onClick = {
                                                acting = true
                                                vm.hangUp(call.id)
                                            },
                                            modifier = Modifier.testTag("incomingHangUp"),
                                        )
                                    }
                                }
                                TextButton(
                                    onClick = ::openApp,
                                    colors = ButtonDefaults.textButtonColors(contentColor = stage.inkCaption),
                                    modifier = Modifier.dringgFocusRing(RoundedCornerShape(50), darkStage = true),
                                ) { Text(stringResource(R.string.incoming_open_app)) }
                            }
                        }
                    }
                    if (audioSheetOpen && callAudio.canPickRoute) {
                        AudioOutputSheet(callAudio, vm::selectAudioEndpoint, vm::closeAudioSheet)
                    }
                }
            }
        }
    }

    /**
     * The takeover of an offered handoff, on the same restricted screen as an incoming call: the prompt, then "Taking over
     * the call…", then the taken-over call with Hang up (or the short outcome). Take over goes through the same microphone
     * gate as Answer; the takeover call itself is an outgoing call placed by the shared model.
     */
    @Composable
    private fun HandoffScreen(id: String, microphone: MicrophoneGate, isKeyguardLocked: Boolean) {
        val stage = LocalDringgExtendedColors.current.stage
        val snapshot by vm.handoffSnapshot.collectAsStateWithLifecycle()
        val state by vm.state.collectAsStateWithLifecycle()
        val now by vm.now.collectAsStateWithLifecycle()
        val callAudio by vm.callAudio.collectAsStateWithLifecycle()
        val audioSheetOpen by vm.audioSheetOpen.collectAsStateWithLifecycle()
        val h = snapshot.incoming.firstOrNull { it.id == id }
        var callId by rememberSaveable(id) { mutableStateOf(-1) }
        h?.call?.let { if (callId != it.raw) callId = it.raw }
        val call = state.calls[CallId(callId)]?.takeIf { callId >= 0 }
        var accepted by rememberSaveable(id) { mutableStateOf(false) }
        val view = h?.let { HandoffPresentation.takeOver(it) }
        var acting by remember(id, view?.ringing, call?.state) { mutableStateOf(false) }
        LaunchedEffect(h == null, call?.isEnded) {
            if (h == null && (call == null || call.isEnded)) finish()
        }
        LaunchedEffect(id, acceptIntent, accepted) {
            if (acceptIntent && !accepted && h?.phase == HandoffTargetPhase.Incoming) {
                lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                accepted = true
                acting = true
                microphone.run { vm.acceptHandoff(id) }
            }
        }
        val name = when {
            call != null -> CallText.sanitize(CallText.remotePartyName(call.remoteUri), maxCharacters = 159)
            h != null -> HandoffPresentation.callerName(h)
            else -> ""
        }
        AmbientCallStageBackdrop(seed = name.ifEmpty { "Dringg" }, modifier = Modifier.fillMaxSize().testTag("handoffScreen")) {
            Column(
                Modifier
                    .fillMaxSize()
                    .safeDrawingPadding()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 28.dp, vertical = 32.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(36.dp, Alignment.CenterVertically),
            ) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    InitialsBadge(
                        initials = CallText.initials(name.ifEmpty { "?" }),
                        size = 88,
                        colorSeed = name,
                        darkStage = true,
                        ringing = view?.ringing == true,
                    )
                    Text(
                        name,
                        style = MaterialTheme.typography.headlineLarge.copy(fontWeight = FontWeight.SemiBold),
                        color = stage.inkPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.semantics { heading() },
                    )
                    val line = when {
                        call != null && call.state == CallState.Active -> stringResource(R.string.incoming_active)
                        view?.ringing == true -> view.label
                        view?.busy == true || call != null -> stringResource(R.string.handoff_taking_over)
                        else -> view?.outcome.orEmpty()
                    }
                    HandoffStatusText(line)
                    call?.let { c ->
                        AppStatus.callDurationText(c, now)?.let { d ->
                            val durationDescription = stringResource(R.string.call_duration_a11y, d)
                            Text(
                                d,
                                style = TabularDisplay,
                                color = stage.inkPrimary,
                                modifier = Modifier.semantics { contentDescription = durationDescription },
                            )
                        }
                    }
                }
                Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(20.dp)) {
                    if (view?.ringing == true) {
                        IncomingActionControls(
                            isKeyguardLocked = isKeyguardLocked,
                            enabled = !acting,
                            declineLabel = stringResource(R.string.handoff_decline),
                            answerLabel = stringResource(R.string.handoff_take_over),
                            slideLabel = stringResource(R.string.incoming_slide_to_take_over),
                            declineTag = "handoffDecline",
                            answerTag = "handoffTakeOver",
                            onDecline = {
                                acting = true
                                vm.declineHandoff(id)
                            },
                            onAnswer = {
                                acting = true
                                microphone.run { vm.acceptHandoff(id) }
                            },
                        )
                    } else if (call != null && !call.isEnded) {
                        if (callAudio.switchFailed) {
                            NoticeRow(
                                stringResource(R.string.audio_switch_failed),
                                isError = true,
                                darkStage = true,
                                modifier = Modifier.fillMaxWidth().testTag("handoffAudioError"),
                            ) {
                                TextButton(
                                    onClick = vm::dismissAudioError,
                                    colors = ButtonDefaults.textButtonColors(contentColor = Color.White),
                                ) { Text(stringResource(R.string.action_dismiss)) }
                            }
                        }
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(28.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            AudioRouteControl(
                                audio = callAudio,
                                enabled = !call.isEnded && call.state != CallState.Incoming,
                                onTap = vm::onAudioControlTap,
                                darkStage = true,
                                modifier = Modifier.testTag("handoffAudioControl"),
                            )
                            CircularStageCallButton(
                                icon = DringgIcons.CallEnd,
                                label = stringResource(R.string.incoming_hang_up),
                                container = stage.endRed,
                                contentColor = stage.onEndRed,
                                enabled = !acting,
                                onClick = {
                                    acting = true
                                    vm.hangUp(call.id)
                                },
                                modifier = Modifier.testTag("handoffHangUp"),
                            )
                        }
                    }
                    TextButton(
                        onClick = ::openApp,
                        colors = ButtonDefaults.textButtonColors(contentColor = stage.inkCaption),
                        modifier = Modifier.dringgFocusRing(RoundedCornerShape(50), darkStage = true),
                    ) { Text(stringResource(R.string.incoming_open_app)) }
                }
            }
        }
        if (audioSheetOpen && callAudio.canPickRoute) {
            AudioOutputSheet(callAudio, vm::selectAudioEndpoint, vm::closeAudioSheet)
        }
    }

    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); setIntent(intent); accept(intent) }

    private fun checkKeyguardLocked(): Boolean =
        getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true

    private fun accept(intent: Intent?) {
        if (ManualExit.blocked(this)) { finish(); return }
        val handoff = IncomingCallIntents.handoffRequest(intent)
        if (handoff != null) {
            // Only a prompt this process still shows; a stale notification of an earlier session never acts.
            if (container.handoff.snapshot.value.incoming.none { it.id == handoff }) { finish(); return }
            handoffId = handoff
            acceptIntent = intent?.action == IncomingCallIntents.ACCEPT_HANDOFF
            request = null
            return
        }
        handoffId = null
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

/**
 * Decline (left) / Answer (right) controls. When the device is keyguard-locked, Answer uses a pocket-safe horizontal
 * slide-to-answer track with an accessible semantic click fallback for TalkBack / switch access.
 */
@Composable
private fun IncomingActionControls(
    isKeyguardLocked: Boolean,
    enabled: Boolean,
    declineLabel: String,
    answerLabel: String,
    slideLabel: String,
    declineTag: String,
    answerTag: String,
    onDecline: () -> Unit,
    onAnswer: () -> Unit,
) {
    val stage = LocalDringgExtendedColors.current.stage
    val stackButtons = LocalDensity.current.fontScale >= 1.5f
    if (isKeyguardLocked) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            SlideToAnswerBar(
                slideLabel = slideLabel,
                answerLabel = answerLabel,
                enabled = enabled,
                onAnswer = onAnswer,
                modifier = Modifier.fillMaxWidth().testTag(answerTag),
            )
            PillButton(
                text = declineLabel,
                onClick = onDecline,
                container = stage.endRed,
                content = stage.onEndRed,
                icon = DringgIcons.CallEnd,
                enabled = enabled,
                minHeight = 56,
                darkStage = true,
                modifier = Modifier.fillMaxWidth().testTag(declineTag),
            )
        }
    } else if (stackButtons) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PillButton(
                text = answerLabel,
                onClick = onAnswer,
                container = stage.callGreen,
                content = stage.onCallGreen,
                icon = DringgIcons.Call,
                enabled = enabled,
                minHeight = 60,
                darkStage = true,
                modifier = Modifier.fillMaxWidth().testTag(answerTag),
            )
            PillButton(
                text = declineLabel,
                onClick = onDecline,
                container = stage.endRed,
                content = stage.onEndRed,
                icon = DringgIcons.CallEnd,
                enabled = enabled,
                minHeight = 60,
                darkStage = true,
                modifier = Modifier.fillMaxWidth().testTag(declineTag),
            )
        }
    } else {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            PillButton(
                text = declineLabel,
                onClick = onDecline,
                container = stage.endRed,
                content = stage.onEndRed,
                icon = DringgIcons.CallEnd,
                enabled = enabled,
                minHeight = 60,
                darkStage = true,
                modifier = Modifier.weight(1f).testTag(declineTag),
            )
            PillButton(
                text = answerLabel,
                onClick = onAnswer,
                container = stage.callGreen,
                content = stage.onCallGreen,
                icon = DringgIcons.Call,
                enabled = enabled,
                minHeight = 60,
                darkStage = true,
                modifier = Modifier.weight(1f).testTag(answerTag),
            )
        }
    }
}

/** Pocket-safe lock-screen slider: touch taps do not trigger answer; dragging >= 75% or TalkBack click answers. */
@Composable
private fun SlideToAnswerBar(
    slideLabel: String,
    answerLabel: String,
    enabled: Boolean,
    onAnswer: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val stage = LocalDringgExtendedColors.current.stage
    val thumbSize = 56.dp
    val trackPadding = 4.dp
    val density = LocalDensity.current
    var dragPx by remember(enabled) { mutableFloatStateOf(0f) }
    var triggered by remember(enabled) { mutableStateOf(false) }
    val animatedOffset by animateFloatAsState(targetValue = dragPx, label = "slideThumb")
    val shape = RoundedCornerShape(50)
    Surface(
        shape = shape,
        color = stage.surfaceFill,
        border = BorderStroke(stage.borderWidth, stage.surfaceBorder),
        modifier = modifier
            .heightIn(min = thumbSize + trackPadding * 2)
            .dringgFocusRing(shape, darkStage = true)
            .semantics(mergeDescendants = true) {
                role = Role.Button
                contentDescription = answerLabel
                if (enabled) {
                    onClick(label = answerLabel) {
                        if (!triggered) {
                            triggered = true
                            onAnswer()
                        }
                        true
                    }
                }
            },
    ) {
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxWidth()
                .padding(trackPadding)
                .height(thumbSize),
            contentAlignment = Alignment.CenterStart,
        ) {
            val maxDragPx = with(density) { (maxWidth - thumbSize).toPx().coerceAtLeast(1f) }
            Text(
                text = slideLabel,
                style = MaterialTheme.typography.titleMedium.copy(fontWeight = FontWeight.SemiBold),
                color = if (enabled) stage.inkPrimary else stage.disabledInk,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = thumbSize + 8.dp),
            )
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier
                    .offset { IntOffset(animatedOffset.roundToInt(), 0) }
                    .size(thumbSize)
                    .clip(CircleShape)
                    .background(if (enabled) stage.callGreen else stage.disabledFill)
                    .border(stage.borderWidth, stage.surfaceBorder, CircleShape)
                    .pointerInput(enabled, maxDragPx) {
                        if (!enabled) return@pointerInput
                        detectHorizontalDragGestures(
                            onDragEnd = {
                                if (!triggered && dragPx >= maxDragPx * 0.75f) {
                                    triggered = true
                                    dragPx = maxDragPx
                                    onAnswer()
                                } else if (!triggered) {
                                    dragPx = 0f
                                }
                            },
                            onDragCancel = {
                                if (!triggered) dragPx = 0f
                            },
                            onHorizontalDrag = { _, delta ->
                                if (!triggered) {
                                    dragPx = (dragPx + delta).coerceIn(0f, maxDragPx)
                                }
                            },
                        )
                    },
            ) {
                Icon(
                    DringgIcons.Call,
                    contentDescription = null,
                    tint = if (enabled) stage.onCallGreen else stage.disabledInk,
                    modifier = Modifier.size(26.dp),
                )
            }
        }
    }
}

@Composable
internal fun IncomingCallStatusText(callState: CallState, userHandled: Boolean, modifier: Modifier = Modifier) {
    val stage = LocalDringgExtendedColors.current.stage
    StatusText(
        text = stringResource(when (callState) {
            CallState.Incoming -> if (userHandled) R.string.incoming_connecting else R.string.background_incoming_title
            CallState.Active -> R.string.incoming_active
            else -> R.string.incoming_connecting
        }),
        style = MaterialTheme.typography.titleMedium,
        color = stage.inkSecondary,
        modifier = modifier,
    )
}

@Composable
internal fun HandoffStatusText(text: String, modifier: Modifier = Modifier) {
    val stage = LocalDringgExtendedColors.current.stage
    StatusText(
        text = text,
        style = MaterialTheme.typography.titleMedium,
        color = stage.inkSecondary,
        textAlign = TextAlign.Center,
        modifier = modifier,
    )
}
