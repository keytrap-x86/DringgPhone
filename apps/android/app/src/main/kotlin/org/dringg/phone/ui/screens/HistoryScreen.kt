package org.dringg.phone.ui.screens

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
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
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.dringg.app.core.design.MobileSize
import org.dringg.app.core.presentation.HistoryKind
import org.dringg.app.core.presentation.HistoryRowPresentation
import org.dringg.app.core.presentation.Text as DgText
import org.dringg.phone.R
import org.dringg.phone.ui.HistoryUi
import org.dringg.phone.ui.components.EmptyState
import org.dringg.phone.ui.components.ErrorBanner
import org.dringg.phone.ui.components.HistorySkeletonList
import org.dringg.phone.ui.components.InitialsBadge
import org.dringg.phone.ui.components.LocalSnackbarHostState
import org.dringg.phone.ui.components.copyWithFeedback
import org.dringg.phone.ui.theme.DringgIcons
import org.dringg.phone.ui.theme.LocalDringgExtendedColors

private val HistorySingleShape = RoundedCornerShape(16.dp)
private val HistoryTopShape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp)
private val HistoryBottomShape = RoundedCornerShape(bottomStart = 16.dp, bottomEnd = 16.dp)

class HistoryActions(
    val callBack: (Long) -> Unit,
    val delete: (Long) -> Unit,
    val clearAll: () -> Unit,
    val loadMoreIfNeeded: (Long) -> Unit,
    val dismissError: () -> Unit,
    val openKeypad: () -> Unit = {},
)

@Composable
fun HistoryScreen(h: HistoryUi, actions: HistoryActions, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    var confirmClear by remember { mutableStateOf(false) }
    Column(modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = MobileSize.GUTTER.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.history_title),
                style = MaterialTheme.typography.headlineSmall,
                color = scheme.onSurface,
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            if (h.rows.isNotEmpty()) TextButton(onClick = { confirmClear = true }) { Text(stringResource(R.string.history_clear)) }
        }
        h.error?.let { ErrorBanner(it, actions.dismissError, Modifier.padding(horizontal = MobileSize.GUTTER.dp)) }
        when {
            h.unavailableReason != null -> Message(h.unavailableReason)
            !h.loaded -> HistorySkeletonList(modifier = Modifier.fillMaxSize().testTag("historySkeleton"))
            h.rows.isEmpty() -> EmptyState(
                icon = DringgIcons.History,
                title = stringResource(R.string.history_empty_title),
                body = stringResource(R.string.history_empty),
                modifier = Modifier.fillMaxSize().testTag("historyEmpty"),
            ) {
                Button(onClick = actions.openKeypad, modifier = Modifier.testTag("historyOpenKeypad")) {
                    Icon(DringgIcons.Dialpad, null, Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.action_open_keypad))
                }
            }
            else -> {
                val cardBorder = if (extended.cardBorderWidth > 0.dp) BorderStroke(extended.cardBorderWidth, scheme.outline) else null
                LazyColumn(
                    Modifier.fillMaxSize().testTag("historyList"),
                    contentPadding = PaddingValues(horizontal = MobileSize.GUTTER.dp, vertical = 8.dp),
                ) {
                    val thresholdIndex = (h.rows.size - 5).coerceAtLeast(0)
                    items(h.rows.size, key = { h.rows[it].id }) { index ->
                        val r = h.rows[index]
                        val isFirst = index == 0
                        val isLast = index == h.rows.lastIndex
                        val shape = when {
                            isFirst && isLast -> HistorySingleShape
                            isFirst -> HistoryTopShape
                            isLast -> HistoryBottomShape
                            else -> RectangleShape
                        }
                        Surface(shape = shape, color = scheme.surfaceContainerLow, border = cardBorder, modifier = Modifier.fillMaxWidth()) {
                            Column {
                                HistoryRow(r, actions)
                                if (!isLast) {
                                    HorizontalDivider(color = scheme.outlineVariant, modifier = Modifier.padding(start = 66.dp))
                                }
                            }
                        }
                        if (index >= thresholdIndex) {
                            LaunchedEffect(r.id) { actions.loadMoreIfNeeded(r.id) }
                        }
                    }
                }
            }
        }
    }
    if (confirmClear) {
        AlertDialog(
            onDismissRequest = { confirmClear = false },
            title = { Text(stringResource(R.string.history_clear_title)) },
            text = { Text(stringResource(R.string.history_clear_body)) },
            confirmButton = {
                TextButton(onClick = { confirmClear = false; actions.clearAll() }) {
                    Text(stringResource(R.string.history_clear_all), color = scheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { confirmClear = false }) { Text(stringResource(R.string.action_cancel)) } },
        )
    }
}

@Composable
private fun Message(text: String) {
    Box(Modifier.fillMaxSize().padding(32.dp), contentAlignment = Alignment.TopCenter) {
        Text(text, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun HistoryRow(r: HistoryRowPresentation, actions: HistoryActions) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    var menu by remember { mutableStateOf(false) }
    val context = LocalContext.current
    val snackbarHostState = LocalSnackbarHostState.current
    val scope = rememberCoroutineScope()
    val callBackLabel = stringResource(R.string.history_a11y_call_back)
    val copyLabel = stringResource(R.string.history_a11y_copy)
    val copiedLabel = stringResource(R.string.copied_number)
    val deleteLabel = stringResource(R.string.action_delete)
    val iconColor = if (r.kind == HistoryKind.Missed) extended.statusError else scheme.onSurfaceVariant
    val icon = when (r.kind) {
        HistoryKind.Missed -> DringgIcons.CallMissed
        HistoryKind.Incoming -> DringgIcons.CallReceived
        HistoryKind.NotAnswered -> DringgIcons.CallEnd
        HistoryKind.Outgoing -> DringgIcons.CallMade
    }
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = MobileSize.ROW.dp + 8.dp)
                .combinedClickable(
                    onClick = { if (r.canCallBack) actions.callBack(r.id) else menu = true },
                    onLongClick = { menu = true },
                )
                .padding(horizontal = 14.dp, vertical = 11.dp)
                .testTag("history_${r.id}")
                .clearAndSetSemantics {
                    contentDescription = r.accessibilityLabel
                    if (r.canCallBack) onClick(label = callBackLabel) { actions.callBack(r.id); true }
                    customActions = buildList {
                        if (r.copyText != null) add(CustomAccessibilityAction(copyLabel) { copyWithFeedback(context, r.copyText!!, copiedLabel, snackbarHostState, scope); true })
                        add(CustomAccessibilityAction(deleteLabel) { actions.delete(r.id); true })
                    }
                },
        ) {
            InitialsBadge(
                initials = DgText.initials(r.title),
                size = 38,
                colorSeed = r.title,
                missed = r.isMissed,
            )
            Spacer(Modifier.width(14.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    r.title,
                    style = MaterialTheme.typography.titleMedium,
                    color = if (r.isMissed) extended.statusError else scheme.onSurface,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                r.subtitle?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = scheme.onSurfaceVariant) }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(icon, null, Modifier.size(13.dp), tint = iconColor)
                    Text(
                        listOfNotNull(r.label, r.timeText, r.accountLabel).joinToString(" \u00B7 "),
                        style = MaterialTheme.typography.bodySmall,
                        color = scheme.onSurfaceVariant,
                    )
                }
                r.note?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = extended.inkTertiary) }
            }
            Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(3.dp)) {
                r.durationText?.let {
                    Text(it, style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"), color = scheme.onSurfaceVariant)
                }
                if (r.srtp) Icon(DringgIcons.Lock, null, Modifier.size(13.dp), tint = extended.statusOk)
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (r.canCallBack) {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.history_menu_call_back)) },
                    leadingIcon = { Icon(DringgIcons.Call, null) },
                    onClick = { menu = false; actions.callBack(r.id) },
                )
            }
            r.copyText?.let { t ->
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.history_menu_copy)) },
                    leadingIcon = { Icon(DringgIcons.Copy, null) },
                    onClick = { menu = false; copyWithFeedback(context, t, copiedLabel, snackbarHostState, scope) },
                )
            }
            DropdownMenuItem(
                text = { Text(stringResource(R.string.action_delete), color = scheme.error) },
                onClick = { menu = false; actions.delete(r.id) },
            )
        }
    }
}

fun copy(context: Context, text: String) {
    context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText("Dringg Phone", text))
}
