package org.dringg.phone.ui.screens

import androidx.compose.ui.res.stringResource
import org.dringg.phone.R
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
        Text(stringResource(R.string.settings_title), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.padding(top = 4.dp).semantics { heading() })

        SectionTitle(stringResource(R.string.settings_accounts))
        for (issue in meta.storageIssues) NoticeRow(issue.title, isError = true, detail = issue.detail, modifier = Modifier.padding(bottom = 8.dp))
        val statuses = AppStatus.accountStatuses(state)
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            for (s in statuses) {
                val useAccountDescription = stringResource(R.string.settings_a11y_use_account, s.title)
                Surface(shape = RoundedCornerShape(20.dp), color = Colors.SURFACE.color(), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier
                                    .weight(1f)
                                    .clickable(onClickLabel = stringResource(R.string.settings_a11y_edit_account)) { actions.editAccount(s.profile) }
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
                                modifier = Modifier.semantics { contentDescription = useAccountDescription },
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
            stringResource(R.string.action_add_account), actions.addAccount, Colors.ACCENT.color(), Colors.ON_ACCENT.color(),
            Modifier.padding(top = 12.dp).testTag("addAccount"), DringgIcons.Add, minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )

        SectionTitle(stringResource(R.string.settings_appearance))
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

        SectionTitle(stringResource(R.string.settings_audio))
        Text(
            stringResource(if (microphoneGranted) R.string.settings_mic_allowed else R.string.settings_mic_denied),
            style = MaterialTheme.typography.bodyLarge,
        )
        if (!microphoneGranted) TextButton(onClick = actions.openMicrophoneSettings) { Text(stringResource(R.string.action_open_system_settings)) }
        Text(
            stringResource(R.string.settings_audio_note),
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp),
        )

        SectionTitle(stringResource(R.string.settings_about))
        Text(stringResource(R.string.settings_version, appVersion), style = MaterialTheme.typography.bodyLarge)
        Text(stringResource(R.string.settings_free_software), style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color())
        Text(
            stringResource(R.string.settings_incoming_note),
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 8.dp),
        )
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = MobileSize.ROW.dp)
                .clickable(onClickLabel = stringResource(R.string.settings_diagnostics_hint), onClick = actions.openDiagnostics)
                .testTag("diagnostics"),
        ) {
            Icon(DringgIcons.Info, null, tint = Colors.ACCENT.color())
            Spacer(Modifier.width(12.dp))
            Text(stringResource(R.string.settings_diagnostics), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
        }
        Spacer(Modifier.size(24.dp))
    }
}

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
    val backLabel = stringResource(R.string.action_back)
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = actions.close, modifier = Modifier.semantics { contentDescription = backLabel }) { Icon(DringgIcons.Back, null) }
            Text(stringResource(if (ui.isNew) R.string.form_add_title else R.string.form_edit_title), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
        }
        ui.error?.let { ErrorBanner(it, onDismiss = { actions.change(f) }, modifier = Modifier.padding(vertical = 8.dp)) }

        FormField(stringResource(R.string.form_name), f.displayName, f.problem(Field.DisplayName), "field_displayName") { actions.change(f.copy(displayName = it)) }
        FormField(stringResource(R.string.form_username), f.username, f.problem(Field.Username).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() }, "field_username") {
            actions.change(f.copy(username = it))
        }
        FormField(stringResource(R.string.form_domain), f.domain, f.problem(Field.Domain).takeIf { f.username.isNotEmpty() || f.domain.isNotEmpty() }, "field_domain", KeyboardType.Uri) {
            actions.change(f.copy(domain = it))
        }
        FieldLabel(stringResource(R.string.form_password))
        OutlinedTextField(
            value = f.password,
            onValueChange = { actions.change(f.copy(password = it)) },
            placeholder = { Text(f.passwordPlaceholder) },
            singleLine = true,
            visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
            trailingIcon = {
                TextButton(onClick = { showPassword = !showPassword }) { Text(stringResource(if (showPassword) R.string.form_hide else R.string.form_show)) }
            },
            modifier = Modifier.fillMaxWidth().testTag("field_password"),
        )
        FormField(stringResource(R.string.form_auth_name), f.authUsername, f.problem(Field.AuthUsername), "field_authUsername") { actions.change(f.copy(authUsername = it)) }
        FormField(stringResource(R.string.form_proxy), f.outboundProxy, f.problem(Field.OutboundProxy), "field_proxy", KeyboardType.Uri) { actions.change(f.copy(outboundProxy = it)) }

        FieldLabel(stringResource(R.string.form_transport))
        SegmentedChoice(
            StoredTransport.entries, f.transport, { it.label }, { actions.change(f.copy(transport = it)) }, stringResource(R.string.form_transport),
            enabled = { f.isTransportSelectable(it) },
        )
        if (!f.tlsAvailable) {
            Text(f.tlsUnavailableExplanation, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp))
        }
        f.problem(Field.Transport)?.let { FieldError(it) }
        val sig = SignallingSecurity.make(f.transport)
        Text(sig.text, style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(top = 6.dp))
        Text(sig.detail, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color())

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
                    .padding(top = 8.dp)
                    .toggleable(value = f.allowInsecureSrtp, role = Role.Checkbox) { actions.change(f.copy(allowInsecureSrtp = it)) },
            ) {
                Checkbox(checked = f.allowInsecureSrtp, onCheckedChange = null)
                Text(stringResource(R.string.form_allow_insecure_srtp), style = MaterialTheme.typography.bodyMedium)
            }
            NoticeRow(AccountForm.INSECURE_SRTP_WARNING, isError = false)
            f.problem(Field.Srtp)?.let { FieldError(it) }
        }

        FormField(stringResource(R.string.form_expiry), f.expiry, f.problem(Field.Expiry), "field_expiry", KeyboardType.Number) {
            actions.change(f.copy(expiry = it))
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 12.dp)
                .toggleable(value = f.enabled, role = Role.Switch) { actions.change(f.copy(enabled = it)) },
        ) {
            Text(stringResource(R.string.form_use_account), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
            Switch(checked = f.enabled, onCheckedChange = null)
        }

        PillButton(
            stringResource(if (ui.saving) R.string.form_saving else R.string.form_save), actions.save, Colors.ACCENT.color(), Colors.ON_ACCENT.color(),
            Modifier.fillMaxWidth().padding(top = 16.dp).testTag("saveAccount"),
            enabled = f.canSave && !ui.saving, minHeight = MobileSize.TOUCH_TARGET.toInt(),
        )
        f.saveBlockedReason?.let {
            Text(it, style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp).testTag("saveBlockedReason"))
        }
        if (!ui.isNew && f.editingId != null) {
            OutlinedButton(onClick = { confirmDelete = true }, modifier = Modifier.fillMaxWidth().padding(top = 16.dp)) {
                Text(stringResource(R.string.form_delete_account), color = Colors.DESTRUCTIVE.color())
            }
        }
        Spacer(Modifier.size(32.dp))
    }
    if (confirmDelete && f.editingId != null) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text(stringResource(R.string.form_delete_title, f.displayName.ifBlank { "${f.username}@${f.domain}" })) },
            text = { Text(stringResource(R.string.form_delete_body)) },
            confirmButton = {
                TextButton(onClick = { confirmDelete = false; actions.delete(f.editingId!!) }) { Text(stringResource(R.string.action_delete), color = Colors.DESTRUCTIVE.color()) }
            },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text(stringResource(R.string.action_cancel)) } },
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
    val shareChooserTitle = stringResource(R.string.diag_share_chooser)
    val backLabel = stringResource(R.string.action_back)
    // Refreshed once a second only while the screen is shown.
    LaunchedEffect(Unit) {
        while (true) {
            report = actions.text()
            delay(1000)
        }
    }
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = actions.close, modifier = Modifier.semantics { contentDescription = backLabel }) { Icon(DringgIcons.Back, null) }
            Text(stringResource(R.string.diag_title), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.semantics { heading() })
        }
        Text(
            stringResource(R.string.diag_intro),
            style = MaterialTheme.typography.bodyMedium, color = Colors.TEXT_SECONDARY.color(),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 12.dp)) {
            OutlinedButton(onClick = { scope.launch { copy(context, actions.text()) } }) {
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
            style = MaterialTheme.typography.bodySmall, color = Colors.TEXT_SECONDARY.color(), modifier = Modifier.padding(top = 4.dp),
        )
        actions.simulateIncoming?.let { sim ->
            SectionTitle("Demo mode")
            OutlinedButton(onClick = sim, modifier = Modifier.testTag("simulateIncoming")) { Text("Simulate incoming call") }
        }
        SectionTitle(stringResource(R.string.diag_report))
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
