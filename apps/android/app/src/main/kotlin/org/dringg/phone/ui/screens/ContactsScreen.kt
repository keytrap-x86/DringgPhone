package org.dringg.phone.ui.screens

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.contacts.ContactError
import org.dringg.app.core.contacts.ContactsPresence
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.presentation.PickupAction
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.phone.R
import org.dringg.phone.ui.ContactsController
import org.dringg.phone.ui.components.EmptyState
import org.dringg.phone.ui.components.FormField
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.LocalSnackbarHostState
import org.dringg.phone.ui.components.copyWithFeedback
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import org.dringg.phone.ui.theme.availabilityColorFor
import org.dringg.phone.ui.theme.availabilityDotColorFor

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ContactsScreen(
    controller: ContactsController,
    call: (String) -> Unit,
    callDisabledReason: String? = null,
    /** The row's "Pick up" action (absent unless the contact rings and every other condition holds). */
    pickupAction: (Contact, ContactAvailability, org.dringg.app.core.domain.AccountId?) -> PickupAction = { _, _, _ -> PickupAction() },
    pickUp: (Contact, ContactAvailability, org.dringg.app.core.domain.AccountId?) -> Unit = { _, _, _ -> },
    placing: Boolean = false,
) {
    val state by controller.state.collectAsStateWithLifecycle()
    LifecycleStartEffect(controller) {
        controller.setPresenceActive(true)
        onStopOrDispose { controller.setPresenceActive(false) }
    }
    val context = LocalContext.current
    val snackbarHostState = LocalSnackbarHostState.current
    val scope = rememberCoroutineScope()
    val copiedLabel = stringResource(R.string.copied_number)
    var deleting by remember { mutableStateOf<Contact?>(null) }
    val importLauncher = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) controller.importFrom { context.contentResolver.openInputStream(uri) ?: throw java.io.IOException("document unavailable") }
    }
    val exportLauncher = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("text/csv")) { uri ->
        if (uri != null) controller.exportTo { text ->
            val out = context.contentResolver.openOutputStream(uri, "wt") ?: throw java.io.IOException("document unavailable")
            out.use { it.write(text.toByteArray(Charsets.UTF_8)); it.flush() }
        }
    }
    val enabled = state.loaded && !state.busy
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val cardBorder = if (extended.cardBorderWidth > 0.dp) BorderStroke(extended.cardBorderWidth, scheme.outline) else null

    Column(Modifier.fillMaxSize().imePadding().padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.tab_contacts),
                style = MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
                modifier = Modifier.padding(vertical = 12.dp).semantics { heading() },
            )
            TextButton(onClick = { controller.edit(null) }, enabled = enabled, modifier = Modifier.testTag("contactsAdd")) {
                Text(stringResource(R.string.contacts_add))
            }
        }
        OutlinedTextField(
            state.query,
            controller::search,
            placeholder = { Text(stringResource(R.string.contacts_search)) },
            singleLine = true,
            shape = RoundedCornerShape(50),
            modifier = Modifier.fillMaxWidth().testTag("contactsSearch"),
        )
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { importLauncher.launch(arrayOf("*/*")) }, enabled = enabled, modifier = Modifier.testTag("contactsImport")) {
                Text(stringResource(R.string.contacts_import))
            }
            TextButton(onClick = { exportLauncher.launch("contacts.csv") }, enabled = enabled, modifier = Modifier.testTag("contactsExport")) {
                Text(stringResource(R.string.contacts_export))
            }
        }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (state.draft == null) state.error?.let { ContactErrorText(it) }
        if (!state.loaded && !state.busy) TextButton(onClick = controller::reload) { Text(stringResource(R.string.contacts_retry)) }
        state.imported?.let {
            Text(stringResource(R.string.contacts_imported, it.imported, it.skipped), Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        }
        if (state.exported) Text(stringResource(R.string.contacts_exported), Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        if (state.total > 0 && callDisabledReason != null) {
            Text(callDisabledReason, Modifier.testTag("contactsCallDisabledReason"), style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant)
        }
        if (state.rows.size > ContactsPresence.LIMIT) {
            Text(
                pluralStringResource(R.plurals.contacts_presence_limit, ContactsPresence.LIMIT, ContactsPresence.LIMIT),
                style = MaterialTheme.typography.bodySmall,
                color = scheme.onSurfaceVariant,
            )
        }
        if (state.loaded && state.rows.isEmpty()) {
            if (state.query.isBlank()) {
                EmptyState(
                    icon = DringgIcons.Contacts,
                    title = stringResource(R.string.contacts_empty_title),
                    body = stringResource(R.string.contacts_empty),
                    modifier = Modifier.weight(1f).fillMaxWidth().testTag("contactsEmpty"),
                ) {
                    Button(onClick = { controller.edit(null) }, enabled = enabled, modifier = Modifier.testTag("contactsEmptyAdd")) {
                        Text(stringResource(R.string.contacts_add))
                    }
                    OutlinedButton(onClick = { importLauncher.launch(arrayOf("*/*")) }, enabled = enabled, modifier = Modifier.testTag("contactsEmptyImport")) {
                        Text(stringResource(R.string.contacts_import))
                    }
                }
            } else {
                EmptyState(
                    icon = DringgIcons.Contacts,
                    title = stringResource(R.string.contacts_no_matches),
                    modifier = Modifier.weight(1f).fillMaxWidth().testTag("contactsNoMatches"),
                )
            }
        } else {
            LazyColumn(
                Modifier.weight(1f).testTag("contactsList"),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(bottom = 16.dp),
            ) {
                items(state.rows, key = { it.id.toString() }) { contact ->
                    val availability = state.availability[contact.id] ?: ContactAvailability.Unknown
                    val dotColor = availabilityDotColorFor(availability, extended)
                    val callDesc = stringResource(R.string.contacts_call_named, contact.name)
                    val editDesc = stringResource(R.string.contacts_edit_named, contact.name)
                    val copyDesc = stringResource(R.string.contacts_copy_named, contact.name)
                    val deleteDesc = stringResource(R.string.contacts_delete_named, contact.name)
                    Surface(
                        shape = MaterialTheme.shapes.large,
                        color = scheme.surfaceContainerLow,
                        border = cardBorder,
                        modifier = Modifier.fillMaxWidth().testTag("contact_${contact.id}"),
                    ) {
                        Column(Modifier.padding(14.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                InitialsBadge(
                                    initials = DgText.initials(contact.name),
                                    size = 40,
                                    colorSeed = contact.name,
                                    presenceColor = dotColor,
                                )
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Column(Modifier.semantics(mergeDescendants = true) { }) {
                                        Text(contact.name, style = MaterialTheme.typography.titleMedium, color = scheme.onSurface)
                                        Text(contact.address, style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant)
                                    }
                                    ContactAvailabilityLabel(contact, availability)
                                }
                            }
                            if (pickupAction(contact, availability, state.presenceAccount).shown) {
                                val named = stringResource(R.string.pickup_action_named, contact.name)
                                Button(
                                    onClick = { pickUp(contact, availability, state.presenceAccount) },
                                    enabled = !placing,
                                    shape = RoundedCornerShape(50),
                                    colors = ButtonDefaults.buttonColors(containerColor = extended.callGreen, contentColor = extended.onCallGreen),
                                    modifier = Modifier
                                        .padding(top = 8.dp)
                                        .heightIn(min = MobileSize.TOUCH_TARGET.dp)
                                        .testTag("contactPickUp_${contact.id}")
                                        .semantics { contentDescription = named },
                                ) { Text(stringResource(R.string.pickup_action)) }
                            }
                            if (contact.email.isNotEmpty()) {
                                Text(contact.email, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
                            }
                            if (contact.notes.isNotEmpty()) {
                                Text(
                                    contact.notes,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = extended.inkTertiary,
                                    maxLines = 3,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            FlowRow(
                                modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                TextButton(
                                    onClick = { call(contact.address) },
                                    enabled = enabled && callDisabledReason == null,
                                    modifier = Modifier.testTag("contactCall_${contact.id}").semantics { contentDescription = callDesc },
                                ) { Text(stringResource(R.string.contacts_call)) }
                                TextButton(
                                    onClick = { controller.edit(contact) },
                                    enabled = enabled,
                                    modifier = Modifier.testTag("contactEdit_${contact.id}").semantics { contentDescription = editDesc },
                                ) { Text(stringResource(R.string.contacts_edit)) }
                                TextButton(
                                    onClick = {
                                        copyWithFeedback(context, contact.address, copiedLabel, snackbarHostState, scope, label = contact.name)
                                    },
                                    enabled = enabled,
                                    modifier = Modifier.semantics { contentDescription = copyDesc },
                                ) { Text(stringResource(R.string.contacts_copy)) }
                                TextButton(
                                    onClick = { deleting = contact },
                                    enabled = enabled,
                                    modifier = Modifier.testTag("contactDelete_${contact.id}").semantics { contentDescription = deleteDesc },
                                ) { Text(stringResource(R.string.action_delete), color = scheme.error) }
                            }
                        }
                    }
                }
            }
        }
    }
    state.draft?.let { draft ->
        val initialDraft = remember(state.editingId) { draft }
        val isDirty = draft != initialDraft
        var confirmDiscard by remember(state.editingId) { mutableStateOf(false) }
        val requestDismiss: () -> Unit = {
            if (isDirty) confirmDiscard = true else controller.cancelEdit()
        }
        val focusManager = LocalFocusManager.current
        AlertDialog(
            onDismissRequest = requestDismiss,
            title = { Text(stringResource(if (state.editingId == null) R.string.contacts_add else R.string.contacts_edit)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()).testTag("contactForm"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val fieldError = state.error
                    val nameError = if (fieldError == ContactError.Name) contactErrorMessage(fieldError) else null
                    val addressError = if (fieldError == ContactError.Address || fieldError == ContactError.Duplicate) contactErrorMessage(fieldError) else null
                    val emailError = if (fieldError == ContactError.Email) contactErrorMessage(fieldError) else null
                    val notesError = if (fieldError == ContactError.Notes) contactErrorMessage(fieldError) else null
                    val generalError = fieldError?.takeIf {
                        it != ContactError.Name && it != ContactError.Address && it != ContactError.Duplicate &&
                            it != ContactError.Email && it != ContactError.Notes
                    }
                    generalError?.let { ContactErrorText(it) }
                    FormField(
                        label = stringResource(R.string.contacts_name),
                        value = draft.name,
                        problem = nameError,
                        tag = "contactName",
                        imeAction = ImeAction.Next,
                        keyboardActions = KeyboardActions(onNext = { focusManager.moveFocus(FocusDirection.Down) }),
                        required = true,
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(name = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_address),
                        value = draft.address,
                        problem = addressError,
                        tag = "contactAddress",
                        keyboard = KeyboardType.Uri,
                        imeAction = ImeAction.Next,
                        keyboardActions = KeyboardActions(onNext = { focusManager.moveFocus(FocusDirection.Down) }),
                        required = true,
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(address = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_email),
                        value = draft.email,
                        problem = emailError,
                        tag = "contactEmail",
                        keyboard = KeyboardType.Email,
                        imeAction = ImeAction.Next,
                        keyboardActions = KeyboardActions(onNext = { focusManager.moveFocus(FocusDirection.Down) }),
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(email = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_notes),
                        value = draft.notes,
                        problem = notesError,
                        tag = "contactNotes",
                        imeAction = ImeAction.Done,
                        keyboardActions = KeyboardActions(onDone = { focusManager.clearFocus() }),
                        enabled = !state.busy,
                        singleLine = false,
                        minLines = 2,
                        maxLines = 5,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(notes = it)) }
                }
            },
            confirmButton = {
                TextButton(onClick = controller::save, enabled = !state.busy, modifier = Modifier.testTag("contactSave")) {
                    Text(stringResource(R.string.contacts_save))
                }
            },
            dismissButton = {
                TextButton(onClick = requestDismiss, enabled = !state.busy) {
                    Text(stringResource(R.string.action_cancel))
                }
            },
        )
        if (confirmDiscard) {
            AlertDialog(
                onDismissRequest = { confirmDiscard = false },
                title = { Text(stringResource(R.string.discard_changes_title)) },
                text = { Text(stringResource(R.string.discard_changes_body)) },
                confirmButton = {
                    TextButton(onClick = { confirmDiscard = false; controller.cancelEdit() }) {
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
    }
    deleting?.let { contact ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.contacts_delete_title)) },
            text = { Text(stringResource(R.string.contacts_delete_body, contact.name)) },
            confirmButton = {
                TextButton(onClick = { deleting = null; controller.delete(contact.id) }, enabled = enabled, modifier = Modifier.testTag("contactDeleteConfirm")) {
                    Text(stringResource(R.string.action_delete), color = scheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.action_cancel)) }
            },
        )
    }
}

@Composable
private fun ContactAvailabilityLabel(contact: Contact, availability: ContactAvailability) {
    val extended = LocalDringgExtendedColors.current
    val labelId = when (availability) {
        ContactAvailability.Available -> R.string.contacts_presence_available
        ContactAvailability.Busy -> R.string.contacts_presence_busy
        ContactAvailability.Away -> R.string.contacts_presence_away
        ContactAvailability.Offline -> R.string.contacts_presence_offline
        ContactAvailability.Ringing -> R.string.contacts_presence_ringing
        ContactAvailability.InCall -> R.string.contacts_presence_in_call
        ContactAvailability.Unknown -> R.string.contacts_presence_unknown
    }
    val statusColor = availabilityColorFor(availability, extended)
    val label = stringResource(labelId)
    val description = stringResource(R.string.contacts_presence_named, contact.name, label)
    Row(
        Modifier
            .testTag("contactPresence_${contact.id}")
            .semantics { contentDescription = description },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(Modifier.size(8.dp).background(statusColor, CircleShape))
        Text(label, color = statusColor, style = MaterialTheme.typography.labelMedium)
    }
}

@Composable
private fun contactErrorMessage(error: ContactError): String {
    val resource = when (error) {
        ContactError.NotLoaded -> R.string.contacts_error_not_loaded
        ContactError.Name -> R.string.contacts_error_name
        ContactError.Address -> R.string.contacts_error_address
        ContactError.Email -> R.string.contacts_error_email
        ContactError.Notes -> R.string.contacts_error_notes
        ContactError.Duplicate -> R.string.contacts_error_duplicate
        ContactError.Missing -> R.string.contacts_error_missing
        ContactError.Limit -> R.string.contacts_error_limit
        ContactError.TooLarge -> R.string.contacts_error_size
        ContactError.Csv -> R.string.contacts_error_csv
        ContactError.Storage -> R.string.contacts_error_storage
    }
    return stringResource(resource)
}

@Composable
private fun ContactErrorText(error: ContactError) {
    Text(
        contactErrorMessage(error),
        color = MaterialTheme.colorScheme.error,
        modifier = Modifier.testTag("contactsError").semantics { liveRegion = LiveRegionMode.Assertive },
    )
}
