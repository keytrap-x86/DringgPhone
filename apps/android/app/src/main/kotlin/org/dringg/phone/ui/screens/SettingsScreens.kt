package org.dringg.phone.ui.screens

import android.content.Intent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.error
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.dringg.app.core.design.Colors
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
import org.dringg.phone.ui.FormUi
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.NoticeRow
import org.dringg.phone.ui.components.PillButton
import org.dringg.phone.ui.components.RegistrationNoticeRow
import org.dringg.phone.ui.components.SectionTitle
import org.dringg.phone.ui.components.StatePill
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.color

class SettingsActions(
    val addAccount: () -> Unit,
    val editAccount: (Uuid) -> Unit,
    val setEnabled: (Uuid, Boolean) -> Unit,
    val retry: (Uuid) -> Unit,
    val setAppearance: (AppearanceMode) -> Unit,
    val openDiagnostics: () -> Unit,
    val openMicrophoneSettings: () -> Unit,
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
) {
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Text("Settings", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.padding(top = 4.dp).semantics { heading() })

        SectionTitle("Accounts")
        for (issue in meta.storageIssues) NoticeRow(issue.title, isError = true, detail = issue.detail, modifier = Modifier.padding(bottom = 8.dp))
        val statuses = AppStatus.accountStatuses(state)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (s in statuses) {
                Surface(shape = RoundedCornerShape(20.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier
                                    .weight(1f)
                                    .clickable(onClickLabel = "Edit the account") { actions.editAccount(s.profile) }
                                    .semantics(mergeDescendants = true) { },
                            ) {
                                InitialsBadge(s.initials)
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(s.title, style = MaterialTheme.typography.titleMedium)
                                    StatePill(s.pill, Modifier.padding(top = 4.dp))
                                }
                            }
                            Switch(
                                checked = s.enabled,
                                onCheckedChange = { actions.setEnabled(s.profile, it) },
                                modifier = Modifier.semantics { contentDescription = "Use ${s.title}" },
                            )
                        }
                        s.notice?.let {
                            RegistrationNoticeRow(it, { actions.editAccount(s.profile) }, { actions.retry(s.profile) }, Modifier.fillMaxWidth().padding(top = 8.dp))
                        }
                    }
                }
            }
        }
        PillButton(
            "Add account\u2026", actions.addAccount, Colors.ACCENT.color(), Colors.ON_ACCENT.color(),
            Modifier.padding(top = 12.dp).testTag("addAccount"), DringgIcons.Add, minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )

        SectionTitle("Appearance")
        SegmentedChoice(AppearanceMode.entries, appearance, { it.title }, actions.setAppearance, "Appearance")

        SectionTitle("Audio")
        Text(
            if (microphoneGranted) "Microphone: allowed" else "Microphone: not allowed \u2014 the other party cannot hear you",
            style = MaterialTheme.typography.bodyLarge,
        )
        if (!microphoneGranted) TextButton(onClick = actions.openMicrophoneSettings) { Text("Open system settings") }
        Text(
            "Audio output follows Android for now. Choosing speaker, earpiece or Bluetooth comes with the system call integration.",
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp),
        )

        SectionTitle("About")
        Text("Dringg Phone $appVersion", style = MaterialTheme.typography.bodyLarge)
        Text("Free software: GPL-3.0-or-later. No analytics, no tracking.", style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color())
        Text(
            "About incoming calls: calls are received only while Dringg Phone is open. Staying reachable in the background " +
                "(an optional foreground service) comes in a later version.",
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 8.dp),
        )
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = MobileSize.ROW.dp)
                .clickable(onClickLabel = "Shows the engine log, network and registration details to share.", onClick = actions.openDiagnostics)
                .testTag("diagnostics"),
        ) {
            Icon(DringgIcons.Info, null, tint = Colors.ACCENT.color())
            Spacer(Modifier.width(12.dp))
            Text("Diagnostics", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
        }
        Spacer(Modifier.size(24.dp))
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun <T> SegmentedChoice(
    options: List<T>,
    selected: T,
    label: (T) -> String,
    onSelect: (T) -> Unit,
    description: String,
    enabled: (T) -> Boolean = { true },
) {
    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().semantics { contentDescription = description }) {
        options.forEachIndexed { i, o ->
            SegmentedButton(
                selected = o == selected,
                onClick = { onSelect(o) },
                enabled = enabled(o),
                shape = SegmentedButtonDefaults.itemShape(i, options.size),
                label = { Text(label(o)) },
            )
        }
    }
}

// ---- account form (U-08, stacked) ----

class FormActions(
    val change: (AccountForm) -> Unit,
    val save: () -> Unit,
    val delete: (Uuid) -> Unit,
    val close: () -> Unit,
)

@Composable
fun AccountFormScreen(ui: FormUi, actions: FormActions, modifier: Modifier = Modifier) {
    val f = ui.form
    var showPassword by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = actions.close, modifier = Modifier.semantics { contentDescription = "Back" }) { Icon(DringgIcons.Back, null) }
            Text(if (ui.isNew) "Add Account" else "Edit Account", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
        }
        ui.error?.let { ErrorBanner(it, onDismiss = { actions.change(f) }, modifier = Modifier.padding(vertical = 8.dp)) }

        FormField("Name (optional)", f.displayName, f.problem(Field.DisplayName), "field_displayName") { actions.change(f.copy(displayName = it)) }
        FormField("User name", f.username, f.problem(Field.Username).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() }, "field_username") {
            actions.change(f.copy(username = it))
        }
        FormField("Server (domain)", f.domain, f.problem(Field.Domain).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() }, "field_domain", KeyboardType.Uri) {
            actions.change(f.copy(domain = it))
        }
        FieldLabel("Password")
        OutlinedTextField(
            value = f.password,
            onValueChange = { actions.change(f.copy(password = it)) },
            placeholder = { Text(f.passwordPlaceholder) },
            singleLine = true,
            visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
            trailingIcon = {
                TextButton(onClick = { showPassword = !showPassword }) { Text(if (showPassword) "Hide" else "Show") }
            },
            modifier = Modifier.fillMaxWidth().testTag("field_password"),
        )
        FormField("Authentication name (optional)", f.authUsername, f.problem(Field.AuthUsername), "field_authUsername") { actions.change(f.copy(authUsername = it)) }
        FormField("Outbound proxy (optional)", f.outboundProxy, f.problem(Field.OutboundProxy), "field_proxy", KeyboardType.Uri) { actions.change(f.copy(outboundProxy = it)) }

        FieldLabel("Transport")
        SegmentedChoice(
            StoredTransport.entries, f.transport, { it.label }, { actions.change(f.copy(transport = it)) }, "Transport",
            enabled = { f.isTransportSelectable(it) },
        )
        if (!f.tlsAvailable) {
            Text(f.tlsUnavailableExplanation, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp))
        }
        f.problem(Field.Transport)?.let { FieldError(it) }
        val sig = SignallingSecurity.make(f.transport)
        Text(sig.text, style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(top = 6.dp))
        Text(sig.detail, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())

        FieldLabel("SRTP (media encryption)")
        SegmentedChoice(StoredSrtp.entries, f.srtp, { it.label }, { actions.change(f.copy(srtp = it)) }, "SRTP")
        if (f.srtpNeedsInsecureOptIn) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .padding(top = 8.dp)
                    .toggleable(value = f.allowInsecureSrtp, role = Role.Checkbox) { actions.change(f.copy(allowInsecureSrtp = it)) },
            ) {
                Checkbox(checked = f.allowInsecureSrtp, onCheckedChange = null)
                Text("Allow SRTP keys over unencrypted signalling", style = MaterialTheme.typography.bodyMedium)
            }
            NoticeRow(AccountForm.INSECURE_SRTP_WARNING, isError = false)
            f.problem(Field.Srtp)?.let { FieldError(it) }
        }

        FormField("Registration interval in seconds (optional)", f.expiry, f.problem(Field.Expiry), "field_expiry", KeyboardType.Number) {
            actions.change(f.copy(expiry = it))
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 12.dp)
                .toggleable(value = f.enabled, role = Role.Switch) { actions.change(f.copy(enabled = it)) },
        ) {
            Text("Use this account (register)", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
            Switch(checked = f.enabled, onCheckedChange = null)
        }

        PillButton(
            if (ui.saving) "Saving\u2026" else "Save", actions.save, Colors.ACCENT.color(), Colors.ON_ACCENT.color(),
            Modifier.fillMaxWidth().padding(top = 16.dp).testTag("saveAccount"),
            enabled = f.canSave && !ui.saving, minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )
        f.saveBlockedReason?.let {
            Text(it, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp).testTag("saveBlockedReason"))
        }
        if (!ui.isNew && f.editingId != null) {
            OutlinedButton(onClick = { confirmDelete = true }, modifier = Modifier.fillMaxWidth().padding(top = 16.dp)) {
                Text("Delete Account", color = Colors.DESTRUCTIVE.color())
            }
        }
        Spacer(Modifier.size(32.dp))
    }
    if (confirmDelete && f.editingId != null) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text("Delete \u201C${f.displayName.ifBlank { "${f.username}@${f.domain}" }}\u201D?") },
            text = { Text("The account and its saved password are removed from this device. Call history is kept.") },
            confirmButton = {
                TextButton(onClick = { confirmDelete = false; actions.delete(f.editingId!!) }) { Text("Delete", color = Colors.DESTRUCTIVE.color()) }
            },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun FieldLabel(text: String) {
    Text(text, style = MaterialTheme.typography.labelMedium, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 16.dp, bottom = 6.dp))
}

@Composable
private fun FieldError(text: String) {
    Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(DringgIcons.Warning, null, Modifier.size(16.dp), tint = Colors.STATE_ERROR.color())
        Spacer(Modifier.width(4.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, color = Colors.STATE_ERROR.color())
    }
}

@Composable
private fun FormField(label: String, value: String, problem: String?, tag: String, keyboard: KeyboardType = KeyboardType.Text, onChange: (String) -> Unit) {
    FieldLabel(label)
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        singleLine = true,
        isError = problem != null,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard, autoCorrectEnabled = false),
        modifier = Modifier
            .fillMaxWidth()
            .testTag(tag)
            .semantics {
                contentDescription = label
                if (problem != null) error(problem)
            },
    )
    problem?.let { FieldError(it) }
}

// ---- diagnostics (U-12, like iOS Settings > About > Diagnostics) ----

class DiagnosticsActions(
    val close: () -> Unit,
    val text: suspend () -> String,
    val setLevel: (DiagnosticsLogLevel) -> Unit,
    val simulateIncoming: (() -> Unit)?,
)

@Composable
fun DiagnosticsScreen(levelThisLaunch: DiagnosticsLogLevel, nextLevel: DiagnosticsLogLevel, actions: DiagnosticsActions, modifier: Modifier = Modifier) {
    var report by remember { mutableStateOf("") }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    // Refreshed once a second only while the screen is shown.
    LaunchedEffect(Unit) {
        while (true) {
            report = actions.text()
            delay(1000)
        }
    }
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = actions.close, modifier = Modifier.semantics { contentDescription = "Back" }) { Icon(DringgIcons.Back, null) }
            Text("Diagnostics", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
        }
        Text(
            "For support: engine status, network, accounts and the latest engine log lines. Passwords are never logged, " +
                "but the log contains server and device IP addresses. Nothing is sent anywhere unless you share it.",
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 12.dp)) {
            OutlinedButton(onClick = { scope.launch { copy(context, actions.text()) } }) {
                Icon(DringgIcons.Copy, null, Modifier.size(18.dp)); Spacer(Modifier.width(6.dp)); Text("Copy")
            }
            OutlinedButton(onClick = {
                scope.launch {
                    val send = Intent(Intent.ACTION_SEND).apply {
                        type = "text/plain"
                        putExtra(Intent.EXTRA_SUBJECT, "Dringg Phone diagnostics")
                        putExtra(Intent.EXTRA_TEXT, actions.text())
                    }
                    context.startActivity(Intent.createChooser(send, "Share diagnostics"))
                }
            }) { Text("Share\u2026") }
        }
        SectionTitle("Engine log level")
        SegmentedChoice(DiagnosticsLogLevel.entries, nextLevel, { it.title }, actions.setLevel, "Engine log level")
        Text(
            "This launch: ${levelThisLaunch.title}. A change applies from the next launch; Trace is used for one launch only.",
            style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp),
        )
        actions.simulateIncoming?.let { sim ->
            SectionTitle("Demo mode")
            OutlinedButton(onClick = sim, modifier = Modifier.testTag("simulateIncoming")) { Text("Simulate incoming call") }
        }
        SectionTitle("Report")
        Surface(shape = RoundedCornerShape(10.dp), color = Colors.SURFACE_SUNKEN.color(), modifier = Modifier.fillMaxWidth()) {
            SelectionContainer {
                Text(
                    report, style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    modifier = Modifier.padding(12.dp).testTag("diagnosticsReport"),
                )
            }
        }
        Spacer(Modifier.size(24.dp))
    }
}
