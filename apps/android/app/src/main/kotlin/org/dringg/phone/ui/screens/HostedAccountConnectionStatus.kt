package org.dringg.phone.ui.screens

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import org.dringg.app.core.domain.Uuid
import org.dringg.app.core.state.AppState
import org.dringg.phone.R
import org.dringg.phone.push.HostedAccountPresentation
import org.dringg.phone.push.HostedGatewayUiState
import org.dringg.phone.push.HostedPhoneConnection
import org.dringg.phone.push.HostedProviderDisplay
import org.dringg.phone.ui.theme.LocalDringgExtendedColors
import java.text.DateFormat
import java.util.Date

/** Phone and provider observations are deliberately separate; a phone REGISTER is not provider evidence. */
@Composable
internal fun HostedAccountConnectionStatus(id: Uuid, hosted: HostedGatewayUiState, app: AppState, details: Boolean = false) {
    val scheme = MaterialTheme.colorScheme
    val extended = LocalDringgExtendedColors.current
    val enabled = hosted.desiredEnabled[id] ?: false
    val profile = app.profiles.find { it.id == id }
    val phone = HostedAccountPresentation.phone(enabled, profile?.let(app::registrationOf)?.registration, profile?.settings?.enabled ?: false)
    if (details) Text(
        stringResource(when (phone) {
            HostedPhoneConnection.Off -> R.string.hosted_phone_off
            HostedPhoneConnection.Disconnecting -> R.string.hosted_phone_disconnecting
            HostedPhoneConnection.Connected -> R.string.hosted_phone_connected
            HostedPhoneConnection.Connecting -> R.string.hosted_phone_connecting
            HostedPhoneConnection.Failed -> R.string.hosted_phone_failed
        }),
        style = MaterialTheme.typography.bodyLarge,
        color = scheme.onSurface,
    )
    val status = hosted.accountStatuses[id]
    val localOnly = id in hosted.localAvailabilityOnly
    val provider = HostedAccountPresentation.provider(
        if (localOnly) status?.desiredEnabled ?: true else enabled,
        !localOnly && id in hosted.pendingAvailability,
        status,
    )
    val color = when (provider) {
        HostedProviderDisplay.Registered -> extended.statusOk
        HostedProviderDisplay.Failed -> extended.statusError
        HostedProviderDisplay.PausePending -> extended.statusWarn
        else -> scheme.onSurfaceVariant
    }
    Text(
        stringResource(when (provider) {
            HostedProviderDisplay.PausePending -> R.string.hosted_provider_pause_pending
            HostedProviderDisplay.Disabled -> R.string.hosted_provider_disabled
            HostedProviderDisplay.Registered -> R.string.hosted_provider_registered
            HostedProviderDisplay.Failed -> R.string.hosted_provider_failed
            HostedProviderDisplay.Connecting -> R.string.hosted_provider_connecting
            HostedProviderDisplay.Unknown -> R.string.hosted_provider_unknown
        }),
        style = MaterialTheme.typography.bodyLarge,
        color = color,
    )
    HostedMasterStatus(id, hosted)
    if (details) status?.observedAt?.let { timestamp ->
        val config = LocalConfiguration.current
        val formatter = remember(config) { DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT) }
        Text(
            stringResource(R.string.hosted_observed_at, formatter.format(Date(timestamp * 1000))),
            style = MaterialTheme.typography.bodyMedium,
            color = scheme.onSurfaceVariant,
        )
    }
}
