package org.dringg.app.core.i18n

import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.presentation.Field

/** Operations the user triggers; a failure is titled "<action> failed" ([Strings.actionFailed]). */
enum class Action {
    HandleNetworkChange, SetDnsServers, ReadStatistics, StartEngine, AddAccount, RemoveAccount, Register, Unregister, SaveAccount, DeleteAccount,
    UpdateAccount, ReadSavedPassword, SavePassword, DeleteSavedPassword, ReadSavedAccounts, PlaceCall, Answer, HangUp, Hold,
    SwitchCall, Mute, Unmute, SendTone, Transfer, LoadHistory, DeleteHistoryEntry, ClearHistory, CallBack, SubscribePresence, UnsubscribePresence,
}

/**
 * Every user-facing sentence produced by the shared logic (the screens' own labels live in Android resources). One
 * implementation per language; the compiler therefore refuses a translation that misses a string. To add a language:
 * write another implementation and list it in [L10n.all].
 *
 * Not translated on purpose: log text, protocol tokens ("SIP", "TLS", "SRTP"), the diagnostics report (shared with
 * support) and the brand name.
 */
interface Strings {
    /** Primary language subtag ("en", "fr"). */
    val language: String

    // ---- common ----
    val unknownCaller: String
    val unknownParty: String
    val enterNumberOrAddress: String
    val noAccountRegistered: String
    val engineNotRunning: String
    val callNoLongerActive: String
    val transferInProgress: String
    val calling: String
    val transferring: String

    // ---- errors ----
    fun action(a: Action): String
    /** `action` is the text of [action]. */
    fun actionFailed(action: String): String
    fun engineHint(kind: ErrorKind): String
    /** `hint` and the engine's own message, shown together. */
    fun errorDetail(hint: String, message: String): String
    val accountUnavailableTitle: String
    val accountUnknownToEngine: String
    val passwordMissing: String
    val couldNotRestoreAfterEdit: String
    fun accountWriteFailed(detail: String): String
    fun accountRemoveFailed(detail: String): String
    val onlyDigitsAsTones: String
    val noCallOnSpeaker: String
    val dbCouldNotOpenTitle: String
    fun dbCouldNotOpenDetail(reason: String): String
    val savedAccountsUnreadableTitle: String

    // ---- account form ----
    val tlsEngineCouldNotEnable: String
    val tlsEngineNotStarted: String
    /** Why TLS is off when the device's certificate authorities could not be prepared (also shown after "TLS is unavailable:"). */
    val tlsCaUnavailable: String
    /** The engine refused the certificate bundle; `detail` is its message. */
    fun tlsBundleRefused(detail: String): String
    fun tlsUnavailable(why: String): String
    val enterUserName: String
    val enterServer: String
    fun fieldTooLong(field: Field, max: Int): String
    fun fieldControlCharacters(field: Field): String
    val srtpNeedsOptIn: String
    fun expiryInvalid(max: Int): String
    val insecureSrtpWarning: String
    val passwordKeepSaved: String
    val passwordOptional: String
    val signallingTls: String
    val signallingTlsDetail: String
    val signallingPlain: String
    val signallingPlainDetail: String

    // ---- status ----
    val engineStarting: String
    val engineReady: String
    val engineFailed: String
    val engineStopped: String
    val passwordRequired: String
    val passwordRequiredDetail: String
    val notAvailable: String
    val callsTitle: String
    fun callsTitleWithCount(n: Int): String
    fun incomingAnnouncement(caller: String): String
    val audioConnecting: String
    val audioFailed: String
    fun audioFailedWithReason(reason: String): String
    val audioFailedDetail: String

    // ---- calls ----
    val securityEncrypted: String
    val securityNotEncrypted: String
    val transferOutcomeUnknown: String
    val transferOutcomeUnknownDetail: String
    val transferRequested: String
    val transferAccepted: String
    val transferTrying: String
    val transferRinging: String
    fun transferringWithStatus(status: Int): String
    val transferDone: String
    val transferFailed: String
    /** `inner` is e.g. "486 Busy Here". */
    fun transferFailedWith(inner: String): String
    val activeNotOnSpeaker: String
    val activeNotOnSpeakerDetail: String
    val oneCallNotOnSpeaker: String
    val noCallOnSpeakerHint: String

    // ---- dial ----
    val keyStar: String
    val keyPound: String
    val engineStartingReason: String
    val engineFailedReason: String
    val engineStoppedReason: String
    val addAccountFirst: String
    fun maxCallsReached(max: Int): String

    // ---- history ----
    val historyMissed: String
    val historyNotAnswered: String
    val historyIncoming: String
    val historyOutgoing: String
    val notConnected: String
    fun notConnectedWith(detail: String): String
    fun historyAccountA11y(account: String): String
    fun historyDurationA11y(duration: String): String
    val historyEncrypted: String
    val unknownTime: String
    fun todayAt(time: String): String
    fun yesterdayAt(time: String): String
    /** Calendar date and clock time, in the language's usual order and separators. */
    fun dateTime(year: Long, month: Int, day: Int, time: String): String
    val callBackFailedTitle: String
    fun accountNotRegistered(title: String): String
    val historyEngineNotStarted: String
    val historyNotRecorded: String
    fun historyDatabaseFailed(path: String, reason: String): String

    // ---- registration ----
    val noNetwork: String
    val noNetworkDetail: String
    val registered: String
    val registering: String
    val registrationFailed: String
    fun registrationFailedWith(status: Int): String
    val notRegistered: String
    val unknown: String
    val noticeOffline: String
    val noticeRejected: String
    val noticeLocalNetworkDenied: String
    val noticeNoAnswer: String
    val couldNotReachServer: String
    fun noticeWillRetry(what: String): String

    // ---- call states ----
    val stateIdle: String
    val stateRinging: String
    val stateIncoming: String
    val stateConnecting: String
    val stateOnHold: String
    val stateHeldByRemote: String
    val stateNoAudio: String
    val stateMuted: String
    val stateConnected: String
    val stateTransferred: String
    val stateMissed: String
    val stateConnectionLost: String
    val stateBusy: String
    val stateDeclined: String
    val stateEnded: String
    fun stateFailedWith(status: Int, reason: String): String
    val sipErrorSignInFailed: String
    val sipErrorNumberUnreachable: String
    val sipErrorTimedOut: String
    val sipErrorTemporarilyUnavailable: String
    val sipErrorProviderUnavailable: String
    val sipErrorCallFailed: String
    val sipErrorConnectionFailed: String

    // ---- move to device (call handoff) and call pickup ----
    // The feature is "Move to device"; never call it "Transfer" (that word is the SIP transfer).
    val moveFailed: String
    val moveReasonCallNotActive: String
    val moveReasonTransfer: String
    val moveReasonNoAccount: String
    val moveReasonNotConfigured: String
    val moveReasonNotEnrolled: String
    val moveReasonNoDevice: String
    val moveReasonChooseDevice: String
    val moveReasonNoLine: String
    val moveReasonBusy: String
    val moveReasonTooLateToCancel: String
    val moveReasonNoLongerOffered: String
    val moveReasonPeersUnknown: String
    val moveReasonUnsupported: String
    fun moveDeviceOffline(name: String): String
    val moveKindComputer: String
    val moveKindPhone: String
    val moveAnotherDevice: String
    val moveStatusParking: String
    fun moveStatusRinging(devices: String): String
    fun moveStatusAnswering(device: String): String
    fun moveStatusTaken(device: String): String
    val moveStatusRetrieving: String
    val moveBackNobodyAnswered: String
    val moveBackDeclined: String
    val moveBackCancelled: String
    val moveBackTargetFailed: String
    val moveBackUnreachable: String
    val moveBack: String
    val moveFailTransfer: String
    val moveFailCallEnded: String
    val moveFailRetrieve: String
    val moveFailRemoteHungUp: String
    val moveFailNoLine: String
    val moveFailTakenOrEnded: String
    fun takeOverFrom(device: String): String
    val takeOver: String
    fun takeOverCallFrom(name: String, device: String): String
    fun takeOverAnnouncement(device: String, name: String): String
    val takingOver: String
    val takeOverLostTaken: String
    val takeOverLostCancelled: String
    val takeOverLostUnavailable: String
    val takeOverLostFailed: String
    val takeOverLostEnded: String
    val moveSettingsCodeMissing: String
    val moveSettingsSlotsMissing: String
    val moveSettingsCodeInvalid: String
    val moveSettingsSlotsInvalid: String
    fun pickupCallFrom(name: String): String
    val pickupSettingsInvalid: String

    // ---- supervised transfer ----
    val supervisedTransferInProgress: String
    val supervisedEnterValidDestination: String
    val supervisedEndAnotherCall: String
    val supervisedWaitConsultation: String
    val supervisedWaitOutcome: String
    val chooseNumberToUse: String
}
