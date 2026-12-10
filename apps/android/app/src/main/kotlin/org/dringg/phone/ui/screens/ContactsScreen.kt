package org.dringg.phone.ui.screens

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.background
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.Alignment
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.LifecycleStartEffect
import org.dringg.app.core.contacts.Contact
import org.dringg.app.core.contacts.ContactError
import org.dringg.app.core.contacts.ContactsPresence
import org.dringg.app.core.domain.ContactAvailability
import org.dringg.app.core.design.Colors
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.presentation.PickupAction
import org.dringg.phone.R
import org.dringg.phone.ui.ContactsController
import org.dringg.phone.ui.components.EmptyState
import org.dringg.phone.ui.components.FormField
import org.dringg.phone.ui.components.LocalSnackbarHostState
import org.dringg.phone.ui.components.copyWithFeedback
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.color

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
    Column(Modifier.fillMaxSize().padding(horizontal = MobileSize.GUTTER.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(stringResource(R.string.tab_contacts), style = MaterialTheme.typography.headlineSmall, modifier = Modifier.padding(vertical = 12.dp).semantics { heading() })
            TextButton(onClick = { controller.edit(null) }, enabled = enabled, modifier = Modifier.testTag("contactsAdd")) { Text(stringResource(R.string.contacts_add)) }
        }
        OutlinedTextField(state.query, controller::search, label = { Text(stringResource(R.string.contacts_search)) }, singleLine = true, modifier = Modifier.fillMaxWidth().testTag("contactsSearch"))
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { importLauncher.launch(arrayOf("*/*")) }, enabled = enabled, modifier = Modifier.testTag("contactsImport")) { Text(stringResource(R.string.contacts_import)) }
            TextButton(onClick = { exportLauncher.launch("contacts.csv") }, enabled = enabled, modifier = Modifier.testTag("contactsExport")) { Text(stringResource(R.string.contacts_export)) }
        }
        if (state.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (state.draft == null) state.error?.let { ContactErrorText(it) }
        if (!state.loaded && !state.busy) TextButton(onClick = controller::reload) { Text(stringResource(R.string.contacts_retry)) }
        state.imported?.let { Text(stringResource(R.string.contacts_imported, it.imported, it.skipped), Modifier.semantics { liveRegion = LiveRegionMode.Polite }) }
        if (state.exported) Text(stringResource(R.string.contacts_exported), Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        if (state.total > 0 && callDisabledReason != null) Text(callDisabledReason, Modifier.testTag("contactsCallDisabledReason"), style = MaterialTheme.typography.bodySmall)
        if (state.rows.size > ContactsPresence.LIMIT) Text(pluralStringResource(R.plurals.contacts_presence_limit, ContactsPresence.LIMIT, ContactsPresence.LIMIT), style = MaterialTheme.typography.bodySmall)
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
        LazyColumn(Modifier.weight(1f).testTag("contactsList"), verticalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(bottom = 16.dp)) {
            items(state.rows, key = { it.id.toString() }) { contact ->
                OutlinedCard(Modifier.fillMaxWidth().testTag("contact_${contact.id}")) {
                    Column(Modifier.padding(12.dp)) {
                        Text(contact.name, style = MaterialTheme.typography.titleMedium)
                        val availability = state.availability[contact.id] ?: ContactAvailability.Unknown
                        ContactAvailabilityLabel(contact, availability)
                        if (pickupAction(contact, availability, state.presenceAccount).shown) {
                            val named = stringResource(R.string.pickup_action_named, contact.name)
                            Button(
                                onClick = { pickUp(contact, availability, state.presenceAccount) }, enabled = !placing,
                                colors = ButtonDefaults.buttonColors(containerColor = Colors.STATE_OK.color(), contentColor = org.dringg.phone.ui.theme.onStateOk()),
                                modifier = Modifier.padding(top = 4.dp).testTag("contactPickUp_${contact.id}").semantics { contentDescription = named },
                            ) { Text(stringResource(R.string.pickup_action)) }
                        }
                        Text(contact.address, style = MaterialTheme.typography.bodyMedium)
                        if (contact.email.isNotEmpty()) Text(contact.email, style = MaterialTheme.typography.bodySmall)
                        if (contact.notes.isNotEmpty()) Text(contact.notes, style = MaterialTheme.typography.bodySmall, maxLines = 3)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            TextButton(onClick = { call(contact.address) }, enabled = enabled && callDisabledReason == null, modifier = Modifier.testTag("contactCall_${contact.id}")) { Text(stringResource(R.string.contacts_call)) }
                            TextButton(onClick = { controller.edit(contact) }, enabled = enabled, modifier = Modifier.testTag("contactEdit_${contact.id}")) { Text(stringResource(R.string.contacts_edit)) }
                            TextButton(onClick = {
                                copyWithFeedback(context, contact.address, copiedLabel, snackbarHostState, scope, label = contact.name)
                            }, enabled = enabled) { Text(stringResource(R.string.contacts_copy)) }
                        }
                        TextButton(onClick = { deleting = contact }, enabled = enabled, modifier = Modifier.testTag("contactDelete_${contact.id}")) { Text(stringResource(R.string.action_delete), color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }
        }
    }
    state.draft?.let { draft ->
        AlertDialog(
            onDismissRequest = { controller.cancelEdit() },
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
                        required = true,
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(name = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_address),
                        value = draft.address,
                        problem = addressError,
                        tag = "contactAddress",
                        required = true,
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(address = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_email),
                        value = draft.email,
                        problem = emailError,
                        tag = "contactEmail",
                        enabled = !state.busy,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(email = it)) }
                    FormField(
                        label = stringResource(R.string.contacts_notes),
                        value = draft.notes,
                        problem = notesError,
                        tag = "contactNotes",
                        enabled = !state.busy,
                        singleLine = false,
                        minLines = 2,
                        maxLines = 5,
                        labelTopPadding = 4.dp,
                    ) { controller.change(draft.copy(notes = it)) }
                }
            },
            confirmButton = { TextButton(onClick = controller::save, enabled = !state.busy, modifier = Modifier.testTag("contactSave")) { Text(stringResource(R.string.contacts_save)) } },
            dismissButton = { TextButton(onClick = { controller.cancelEdit() }, enabled = !state.busy) { Text(stringResource(R.string.action_cancel)) } },
        )
    }
    deleting?.let { contact ->
        AlertDialog(
            onDismissRequest = { deleting = null }, title = { Text(stringResource(R.string.contacts_delete_title)) },
            text = { Text(stringResource(R.string.contacts_delete_body, contact.name)) },
            confirmButton = { TextButton(onClick = { deleting = null; controller.delete(contact.id) }, enabled = enabled, modifier = Modifier.testTag("contactDeleteConfirm")) { Text(stringResource(R.string.action_delete)) } },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.action_cancel)) } },
        )
    }
}

@Composable
private fun ContactAvailabilityLabel(contact: Contact, availability: ContactAvailability) {
    val (labelId, token) = when (availability) {
        ContactAvailability.Available -> R.string.contacts_presence_available to Colors.STATE_OK
        ContactAvailability.Busy -> R.string.contacts_presence_busy to Colors.STATE_ERROR
        ContactAvailability.Away -> R.string.contacts_presence_away to Colors.STATE_WARN
        ContactAvailability.Offline -> R.string.contacts_presence_offline to Colors.STATE_ENDED
        ContactAvailability.Ringing -> R.string.contacts_presence_ringing to Colors.STATE_ERROR
        ContactAvailability.InCall -> R.string.contacts_presence_in_call to Colors.STATE_ERROR
        ContactAvailability.Unknown -> R.string.contacts_presence_unknown to Colors.TEXT_SECONDARY
    }
    val label = stringResource(labelId)
    val description = stringResource(R.string.contacts_presence_named, contact.name, label)
    Row(Modifier.testTag("contactPresence_${contact.id}").semantics { contentDescription = description; liveRegion = LiveRegionMode.Polite },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Box(Modifier.size(8.dp).background(token.color(), CircleShape))
        Text(label, color = token.color(), style = MaterialTheme.typography.labelMedium)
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
    Text(contactErrorMessage(error), color = MaterialTheme.colorScheme.error, modifier = Modifier.testTag("contactsError").semantics { liveRegion = LiveRegionMode.Assertive })
}
