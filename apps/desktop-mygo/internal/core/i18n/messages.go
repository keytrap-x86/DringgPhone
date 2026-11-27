// Code generated from the Rust i18n tables by a one-off script; the Rust sources are the specification.

package i18n

// Msg is a message id: every user-facing string is a Msg looked up in the active language's table.
type Msg int

const (
	RealtimeAutomatic Msg = iota
	RealtimeConnected
	RealtimeDisconnected
	MasterDevice
	MasterNone
	MasterThisDevice
	CallsRingHere
	CallsRingOn
	ReceiveCallsHere
	ReceiveCallsHereShort
	RealtimeReconnecting
	CallReceptionOptions
	AutomaticSelection
	SwitchingDevices
	DeviceSelectionFailed
	Unknown
	UnknownCaller
	CallIdle
	CallCalling
	CallRinging
	IncomingCall
	CallConnecting
	CallOnHold
	CallHeldByRemote
	CallNoAudio
	CallMuted
	CallConnected
	CallTransferred
	MissedCall
	CallEndedConnectionLost
	CallBusy
	CallDeclined
	CallEnded
	CallFailedStatus
	CallFailedStatusReason
	EngineStarting
	EngineReady
	EngineFailed
	EngineStopped
	PasswordRequired
	EditAccountEnterPassword
	NotAvailable
	TabCalls
	TabCallsCount
	IncomingCallFrom
	NoNetwork
	NoNetworkConnection
	Registered
	Registering
	Failed
	NotRegistered
	SignInRejected
	CouldNotReachServer
	WillRetryAutomatically
	ActionFailed
	ActionAddAccount
	ActionRemoveAccount
	ActionRegister
	ActionUnregister
	ActionSaveAccount
	ActionDeleteAccount
	ActionUpdateAccount
	ActionPlaceCall
	ActionAnswer
	ActionHangUp
	ActionHold
	ActionSwitchCall
	ActionMute
	ActionUnmute
	ActionSendTone
	ActionTransfer
	ActionLoadHistory
	ActionDeleteHistoryEntry
	ActionClearHistory
	ActionHandleNetworkChange
	ActionReadStatistics
	ActionReadAudioDevices
	ActionRefreshAudioDevices
	ActionApplyAudioDevices
	ActionSelectAudioDevice
	ActionStartEngine
	ActionReadSavedAccounts
	ActionReadSavedPassword
	ActionSavePassword
	ActionDeleteSavedPassword
	ActionCallBack
	ErrValueRejected
	ErrInvalidState
	ErrNotFound
	ErrAlreadyExists
	ErrSip
	ErrMedia
	ErrEngineGeneric
	ErrEngineNotRunning
	AccountNotWritten
	AccountNotRemoved
	AccountNotRestored
	SavedPasswordMissing
	AccountUnavailable
	AccountUnknownToEngine
	NoAccountRegistered
	OnlyDtmfCharacters
	NoCallOnSpeaker
	TransferAlreadyInProgress
	CallNoLongerActive
	HistoryEngineNotStarted
	HistoryNoDatabase
	HistoryDatabaseUnavailable
	AccountNotRegistered
	TlsEngineNotStarted
	EnterNumberOrAddress
	Transferring
	DatabaseNotOpened
	DatabaseNotOpenedDetail
	SavedAccountsNotRead
	InsecureSrtpWarning
	TlsEngineCouldNotEnable
	TlsUnavailable
	PasswordKeepPlaceholder
	PasswordOptionalPlaceholder
	EnterUserName
	EnterServerDomain
	NameTooLong
	NameControlChars
	UserNameTooLong
	UserNameControlChars
	AuthNameTooLong
	AuthNameControlChars
	ServerTooLong
	ServerControlChars
	ProxyTooLong
	ProxyControlChars
	SrtpNeedsOptIn
	AllowInsecureSrtp
	SrtpOff
	SrtpOptional
	SrtpMandatory
	EnterExpirySeconds
	SignallingTls
	SignallingTlsDetail
	SignallingUnencrypted
	SignallingUnencryptedDetail
	ConnectingAudio
	AudioFailedDetail
	AudioCouldNotStart
	AudioCouldNotStartReason
	MicrophoneNotConnected
	SpeakerNotConnected
	SystemDefaultNamed
	SystemDefault
	DeviceNotConnected
	IncomingCallOnAccount
	TransferOutcomeUnknown
	TransferOutcomeUnknownDetail
	TransferRequested
	TransferAccepted
	TransferringTrying
	TransferringRinging
	TransferringStatus
	TransferFailed
	TransferFailedDetail
	EncryptedSrtp
	NotEncrypted
	CallActiveNotOnSpeaker
	CallActiveNotOnSpeakerDetail
	CallNotOnSpeakerHint
	NoCallOnSpeakerHint
	TrayNoAccounts
	TrayRegistered
	TrayRegistering
	TrayAccountNotRegistered
	TrayInCall
	TrayIncomingCall
	QuitConfirmation
	EndCallsAndQuit
	MenuAccounts
	NoAccounts
	AccountNumbered
	MenuDecline
	MenuHangUp
	AccountDisabled
	AccountError
	AccountNotStarted
	SettingsGeneral
	SettingsAccounts
	SettingsAudio
	TabDial
	TabHistory
	AppearanceSystem
	AppearanceLight
	AppearanceDark
	KeyStar
	KeyPound
	EngineIsStarting
	EngineFailedToStart
	EngineIsStopped
	AddAccountFirst
	MaxCallsReached
	HistoryMissed
	HistoryNotAnswered
	HistoryIncoming
	HistoryOutgoing
	NotConnected
	NotConnectedDetail
	HistoryA11yAccount
	HistoryA11yDuration
	HistoryA11yEncrypted
	UnknownTime
	TodayAt
	YesterdayAt
	AnswerCallFrom
	Answer
	Decline
	Show
	NotificationsOn
	NotificationsOff
	Checking
	TrayCallAction
	TrayShowWindow
	TraySettings
	TrayQuit
	TrayNoDbus
	TrayNoHostDetail
	TrayNoHost
	AutostartCaption
	AutostartDisabledInSystem
	ErrNoXdgConfig
	ErrNoXdgData
	ErrCannotRemove
	ErrCannotCreate
	ErrCannotWrite
	ErrCannotReplace
	ErrNotWrittenByApp
	ErrAutostartUnsupported
	ErrLinksUnsupported
	ErrRegistryCreate
	ErrRegistryWrite
	ErrRegistryDelete
	LinksOpenHere
	LinksNotOpenedYet
	LinksOtherAppAndNoApp
	LinksOtherApp
	LinksNoApp
	AddAccount
	AddAccountEllipsis
	AddSipAccountHint
	Appearance
	AppearanceSystemNote
	AudioChangeAppliesImmediately
	AudioDevicesAppear
	AuthenticationName
	Call
	CallActions
	CallBack
	CallBackNamed
	CallFrom
	CallFromAccount
	CallHistory
	CallLinks
	CallWithState
	CallingFrom
	CallsAppearHere
	CallsNotRecorded
	Cancel
	CancelTransfer
	ClearCallHistory
	ClearCallHistoryQuestion
	ClearHistory
	ClearHistoryConfirmText
	ClearHistoryEllipsis
	CopyNumber
	CopyNumberOf
	CredOnUiThread
	CredPasswordNotText
	CredShuttingDown
	CredTimeout
	CredentialReadFailed
	CredentialWriteFailed
	CredentialDeleteFailed
	CredentialStoreFailed
	DeclineCallFrom
	Default
	Delete
	DeleteAccountConfirm
	DeleteCallFromHistory
	DeleteEllipsis
	DeleteLastCharacter
	DeleteNamed
	DeleteNamedQuestion
	DialNewCall
	DialPad
	Dismiss
	DismissTransferMessage
	DisplayName
	DurationValue
	EditAccount
	EditAccountNamed
	EditEllipsis
	EditNamed
	ErrorLine
	ExampleUsername
	HangUp
	HangUpCallWith
	HistoryAvailableOnceEngineStarted
	Hold
	HoldCall
	HoldCallWith
	KeepRunningInTray
	Keypad
	KeysSentAsTones
	KeysSentAsTonesList
	LinkOnlyFillsNumber
	Loading
	MakeHandlerForCallLinks
	MaxCallsNote
	MediaEncryptionSrtp
	MicAccountOff
	MicDesktopAppsOff
	MicDeviceOff
	MicOffInWindows
	Microphone
	Mute
	MuteOff
	MuteOn
	NoAccountsYet
	NoCalls
	NoCallsYet
	NoCallsYetDetail
	NoDatabaseSessionOnly
	NoTrayIconQuits
	Notifications
	NumberCopied
	NumberOrSipAddress
	OpenDefaultApps
	OpenMicrophoneSettings
	Optional
	OptionalDefaultsToUserName
	OsIntegrationOff
	OutboundProxy
	PadKeysDo
	Password
	RegisteredNamed
	RegistrationExpirySeconds
	Resume
	ResumeCall
	Save
	Saving
	Sections
	SendTones
	ServerDomain
	Settings
	SettingsTooltip
	SettingsWindowTitle
	ShowKeypad
	ShowOlderCalls
	ShowOlderCallsCount
	ShowTrayIcon
	Speaker
	StartAtLogin
	StartWhenSignIn
	Switch
	SwitchToCallWith
	SystemIntegration
	TitleAndDetail
	TitleCommaStatus
	ToAccount
	Transfer
	CallWindowTitle
	BlindTransfer
	SupervisedTransfer
	TransferMode
	CallToConsult
	CompleteTransfer
	ReturnToCaller
	ConsultationCalling
	ConsultationReady
	ConsultationFailed
	FinishConsultationFirst
	ConsultationLimit
	NoConsultation
	WaitForConsultation
	WaitForTransferOutcome
	ChooseTransferContact
	ChooseTransferNumber
	TransferNumber
	TransferContactNumbers
	CallAudioDevices
	CallKeypadHint
	TransferCall
	TransferCallWith
	TransferDestination
	TransferEllipsis
	TransferHandedOver
	Transport
	Tray
	TrayUnavailable
	TrayUnavailableGnome
	TryAgain
	TryAgainRegister
	Unmute
	UserName
	WindowsKeepsChosenApp
	TlsDisabledInConfiguration
	TabContacts
	ContactAdd
	ContactEdit
	ContactEditAction
	ContactName
	ContactAddress
	ContactEmail
	ContactNotes
	ContactRequiredHint
	ContactSaved
	ContactDeleted
	ContactDeleteConfirm
	ContactDial
	ContactAvailable
	ContactBusy
	ContactAway
	ContactOffline
	ContactUnknown
	ContactsPresenceLimit
	ContactDialNamed
	ContactCopyNamed
	ContactEditNamed
	ContactDeleteNamed
	ContactsSearch
	ContactsImport
	ContactsExport
	ContactsImported
	ContactsExported
	ContactsPickerFailed
	ContactsLoading
	ContactsEmpty
	ContactsNoMatches
	ContactsCsvHint
	ContactsCount
	ContactsShowMore
	ContactsNotLoaded
	ContactInvalidName
	ContactInvalidAddress
	ContactInvalidEmail
	ContactInvalidNotes
	ContactDuplicateAddress
	ContactNotFound
	ContactsTooMany
	ContactsTooLarge
	ContactsCsvError
	ContactsStorageError
	ContactsInvalidStorage
)

// MsgCount is the number of messages.
const MsgCount = 450

var msgNames = [MsgCount]string{
	RealtimeAutomatic:                 "RealtimeAutomatic",
	RealtimeConnected:                 "RealtimeConnected",
	RealtimeDisconnected:              "RealtimeDisconnected",
	MasterDevice:                      "MasterDevice",
	MasterNone:                        "MasterNone",
	MasterThisDevice:                  "MasterThisDevice",
	CallsRingHere:                     "CallsRingHere",
	CallsRingOn:                       "CallsRingOn",
	ReceiveCallsHere:                  "ReceiveCallsHere",
	ReceiveCallsHereShort:             "ReceiveCallsHereShort",
	RealtimeReconnecting:              "RealtimeReconnecting",
	CallReceptionOptions:              "CallReceptionOptions",
	AutomaticSelection:                "AutomaticSelection",
	SwitchingDevices:                  "SwitchingDevices",
	DeviceSelectionFailed:             "DeviceSelectionFailed",
	Unknown:                           "Unknown",
	UnknownCaller:                     "UnknownCaller",
	CallIdle:                          "CallIdle",
	CallCalling:                       "CallCalling",
	CallRinging:                       "CallRinging",
	IncomingCall:                      "IncomingCall",
	CallConnecting:                    "CallConnecting",
	CallOnHold:                        "CallOnHold",
	CallHeldByRemote:                  "CallHeldByRemote",
	CallNoAudio:                       "CallNoAudio",
	CallMuted:                         "CallMuted",
	CallConnected:                     "CallConnected",
	CallTransferred:                   "CallTransferred",
	MissedCall:                        "MissedCall",
	CallEndedConnectionLost:           "CallEndedConnectionLost",
	CallBusy:                          "CallBusy",
	CallDeclined:                      "CallDeclined",
	CallEnded:                         "CallEnded",
	CallFailedStatus:                  "CallFailedStatus",
	CallFailedStatusReason:            "CallFailedStatusReason",
	EngineStarting:                    "EngineStarting",
	EngineReady:                       "EngineReady",
	EngineFailed:                      "EngineFailed",
	EngineStopped:                     "EngineStopped",
	PasswordRequired:                  "PasswordRequired",
	EditAccountEnterPassword:          "EditAccountEnterPassword",
	NotAvailable:                      "NotAvailable",
	TabCalls:                          "TabCalls",
	TabCallsCount:                     "TabCallsCount",
	IncomingCallFrom:                  "IncomingCallFrom",
	NoNetwork:                         "NoNetwork",
	NoNetworkConnection:               "NoNetworkConnection",
	Registered:                        "Registered",
	Registering:                       "Registering",
	Failed:                            "Failed",
	NotRegistered:                     "NotRegistered",
	SignInRejected:                    "SignInRejected",
	CouldNotReachServer:               "CouldNotReachServer",
	WillRetryAutomatically:            "WillRetryAutomatically",
	ActionFailed:                      "ActionFailed",
	ActionAddAccount:                  "ActionAddAccount",
	ActionRemoveAccount:               "ActionRemoveAccount",
	ActionRegister:                    "ActionRegister",
	ActionUnregister:                  "ActionUnregister",
	ActionSaveAccount:                 "ActionSaveAccount",
	ActionDeleteAccount:               "ActionDeleteAccount",
	ActionUpdateAccount:               "ActionUpdateAccount",
	ActionPlaceCall:                   "ActionPlaceCall",
	ActionAnswer:                      "ActionAnswer",
	ActionHangUp:                      "ActionHangUp",
	ActionHold:                        "ActionHold",
	ActionSwitchCall:                  "ActionSwitchCall",
	ActionMute:                        "ActionMute",
	ActionUnmute:                      "ActionUnmute",
	ActionSendTone:                    "ActionSendTone",
	ActionTransfer:                    "ActionTransfer",
	ActionLoadHistory:                 "ActionLoadHistory",
	ActionDeleteHistoryEntry:          "ActionDeleteHistoryEntry",
	ActionClearHistory:                "ActionClearHistory",
	ActionHandleNetworkChange:         "ActionHandleNetworkChange",
	ActionReadStatistics:              "ActionReadStatistics",
	ActionReadAudioDevices:            "ActionReadAudioDevices",
	ActionRefreshAudioDevices:         "ActionRefreshAudioDevices",
	ActionApplyAudioDevices:           "ActionApplyAudioDevices",
	ActionSelectAudioDevice:           "ActionSelectAudioDevice",
	ActionStartEngine:                 "ActionStartEngine",
	ActionReadSavedAccounts:           "ActionReadSavedAccounts",
	ActionReadSavedPassword:           "ActionReadSavedPassword",
	ActionSavePassword:                "ActionSavePassword",
	ActionDeleteSavedPassword:         "ActionDeleteSavedPassword",
	ActionCallBack:                    "ActionCallBack",
	ErrValueRejected:                  "ErrValueRejected",
	ErrInvalidState:                   "ErrInvalidState",
	ErrNotFound:                       "ErrNotFound",
	ErrAlreadyExists:                  "ErrAlreadyExists",
	ErrSip:                            "ErrSip",
	ErrMedia:                          "ErrMedia",
	ErrEngineGeneric:                  "ErrEngineGeneric",
	ErrEngineNotRunning:               "ErrEngineNotRunning",
	AccountNotWritten:                 "AccountNotWritten",
	AccountNotRemoved:                 "AccountNotRemoved",
	AccountNotRestored:                "AccountNotRestored",
	SavedPasswordMissing:              "SavedPasswordMissing",
	AccountUnavailable:                "AccountUnavailable",
	AccountUnknownToEngine:            "AccountUnknownToEngine",
	NoAccountRegistered:               "NoAccountRegistered",
	OnlyDtmfCharacters:                "OnlyDtmfCharacters",
	NoCallOnSpeaker:                   "NoCallOnSpeaker",
	TransferAlreadyInProgress:         "TransferAlreadyInProgress",
	CallNoLongerActive:                "CallNoLongerActive",
	HistoryEngineNotStarted:           "HistoryEngineNotStarted",
	HistoryNoDatabase:                 "HistoryNoDatabase",
	HistoryDatabaseUnavailable:        "HistoryDatabaseUnavailable",
	AccountNotRegistered:              "AccountNotRegistered",
	TlsEngineNotStarted:               "TlsEngineNotStarted",
	EnterNumberOrAddress:              "EnterNumberOrAddress",
	Transferring:                      "Transferring",
	DatabaseNotOpened:                 "DatabaseNotOpened",
	DatabaseNotOpenedDetail:           "DatabaseNotOpenedDetail",
	SavedAccountsNotRead:              "SavedAccountsNotRead",
	InsecureSrtpWarning:               "InsecureSrtpWarning",
	TlsEngineCouldNotEnable:           "TlsEngineCouldNotEnable",
	TlsUnavailable:                    "TlsUnavailable",
	PasswordKeepPlaceholder:           "PasswordKeepPlaceholder",
	PasswordOptionalPlaceholder:       "PasswordOptionalPlaceholder",
	EnterUserName:                     "EnterUserName",
	EnterServerDomain:                 "EnterServerDomain",
	NameTooLong:                       "NameTooLong",
	NameControlChars:                  "NameControlChars",
	UserNameTooLong:                   "UserNameTooLong",
	UserNameControlChars:              "UserNameControlChars",
	AuthNameTooLong:                   "AuthNameTooLong",
	AuthNameControlChars:              "AuthNameControlChars",
	ServerTooLong:                     "ServerTooLong",
	ServerControlChars:                "ServerControlChars",
	ProxyTooLong:                      "ProxyTooLong",
	ProxyControlChars:                 "ProxyControlChars",
	SrtpNeedsOptIn:                    "SrtpNeedsOptIn",
	AllowInsecureSrtp:                 "AllowInsecureSrtp",
	SrtpOff:                           "SrtpOff",
	SrtpOptional:                      "SrtpOptional",
	SrtpMandatory:                     "SrtpMandatory",
	EnterExpirySeconds:                "EnterExpirySeconds",
	SignallingTls:                     "SignallingTls",
	SignallingTlsDetail:               "SignallingTlsDetail",
	SignallingUnencrypted:             "SignallingUnencrypted",
	SignallingUnencryptedDetail:       "SignallingUnencryptedDetail",
	ConnectingAudio:                   "ConnectingAudio",
	AudioFailedDetail:                 "AudioFailedDetail",
	AudioCouldNotStart:                "AudioCouldNotStart",
	AudioCouldNotStartReason:          "AudioCouldNotStartReason",
	MicrophoneNotConnected:            "MicrophoneNotConnected",
	SpeakerNotConnected:               "SpeakerNotConnected",
	SystemDefaultNamed:                "SystemDefaultNamed",
	SystemDefault:                     "SystemDefault",
	DeviceNotConnected:                "DeviceNotConnected",
	IncomingCallOnAccount:             "IncomingCallOnAccount",
	TransferOutcomeUnknown:            "TransferOutcomeUnknown",
	TransferOutcomeUnknownDetail:      "TransferOutcomeUnknownDetail",
	TransferRequested:                 "TransferRequested",
	TransferAccepted:                  "TransferAccepted",
	TransferringTrying:                "TransferringTrying",
	TransferringRinging:               "TransferringRinging",
	TransferringStatus:                "TransferringStatus",
	TransferFailed:                    "TransferFailed",
	TransferFailedDetail:              "TransferFailedDetail",
	EncryptedSrtp:                     "EncryptedSrtp",
	NotEncrypted:                      "NotEncrypted",
	CallActiveNotOnSpeaker:            "CallActiveNotOnSpeaker",
	CallActiveNotOnSpeakerDetail:      "CallActiveNotOnSpeakerDetail",
	CallNotOnSpeakerHint:              "CallNotOnSpeakerHint",
	NoCallOnSpeakerHint:               "NoCallOnSpeakerHint",
	TrayNoAccounts:                    "TrayNoAccounts",
	TrayRegistered:                    "TrayRegistered",
	TrayRegistering:                   "TrayRegistering",
	TrayAccountNotRegistered:          "TrayAccountNotRegistered",
	TrayInCall:                        "TrayInCall",
	TrayIncomingCall:                  "TrayIncomingCall",
	QuitConfirmation:                  "QuitConfirmation",
	EndCallsAndQuit:                   "EndCallsAndQuit",
	MenuAccounts:                      "MenuAccounts",
	NoAccounts:                        "NoAccounts",
	AccountNumbered:                   "AccountNumbered",
	MenuDecline:                       "MenuDecline",
	MenuHangUp:                        "MenuHangUp",
	AccountDisabled:                   "AccountDisabled",
	AccountError:                      "AccountError",
	AccountNotStarted:                 "AccountNotStarted",
	SettingsGeneral:                   "SettingsGeneral",
	SettingsAccounts:                  "SettingsAccounts",
	SettingsAudio:                     "SettingsAudio",
	TabDial:                           "TabDial",
	TabHistory:                        "TabHistory",
	AppearanceSystem:                  "AppearanceSystem",
	AppearanceLight:                   "AppearanceLight",
	AppearanceDark:                    "AppearanceDark",
	KeyStar:                           "KeyStar",
	KeyPound:                          "KeyPound",
	EngineIsStarting:                  "EngineIsStarting",
	EngineFailedToStart:               "EngineFailedToStart",
	EngineIsStopped:                   "EngineIsStopped",
	AddAccountFirst:                   "AddAccountFirst",
	MaxCallsReached:                   "MaxCallsReached",
	HistoryMissed:                     "HistoryMissed",
	HistoryNotAnswered:                "HistoryNotAnswered",
	HistoryIncoming:                   "HistoryIncoming",
	HistoryOutgoing:                   "HistoryOutgoing",
	NotConnected:                      "NotConnected",
	NotConnectedDetail:                "NotConnectedDetail",
	HistoryA11yAccount:                "HistoryA11yAccount",
	HistoryA11yDuration:               "HistoryA11yDuration",
	HistoryA11yEncrypted:              "HistoryA11yEncrypted",
	UnknownTime:                       "UnknownTime",
	TodayAt:                           "TodayAt",
	YesterdayAt:                       "YesterdayAt",
	AnswerCallFrom:                    "AnswerCallFrom",
	Answer:                            "Answer",
	Decline:                           "Decline",
	Show:                              "Show",
	NotificationsOn:                   "NotificationsOn",
	NotificationsOff:                  "NotificationsOff",
	Checking:                          "Checking",
	TrayCallAction:                    "TrayCallAction",
	TrayShowWindow:                    "TrayShowWindow",
	TraySettings:                      "TraySettings",
	TrayQuit:                          "TrayQuit",
	TrayNoDbus:                        "TrayNoDbus",
	TrayNoHostDetail:                  "TrayNoHostDetail",
	TrayNoHost:                        "TrayNoHost",
	AutostartCaption:                  "AutostartCaption",
	AutostartDisabledInSystem:         "AutostartDisabledInSystem",
	ErrNoXdgConfig:                    "ErrNoXdgConfig",
	ErrNoXdgData:                      "ErrNoXdgData",
	ErrCannotRemove:                   "ErrCannotRemove",
	ErrCannotCreate:                   "ErrCannotCreate",
	ErrCannotWrite:                    "ErrCannotWrite",
	ErrCannotReplace:                  "ErrCannotReplace",
	ErrNotWrittenByApp:                "ErrNotWrittenByApp",
	ErrAutostartUnsupported:           "ErrAutostartUnsupported",
	ErrLinksUnsupported:               "ErrLinksUnsupported",
	ErrRegistryCreate:                 "ErrRegistryCreate",
	ErrRegistryWrite:                  "ErrRegistryWrite",
	ErrRegistryDelete:                 "ErrRegistryDelete",
	LinksOpenHere:                     "LinksOpenHere",
	LinksNotOpenedYet:                 "LinksNotOpenedYet",
	LinksOtherAppAndNoApp:             "LinksOtherAppAndNoApp",
	LinksOtherApp:                     "LinksOtherApp",
	LinksNoApp:                        "LinksNoApp",
	AddAccount:                        "AddAccount",
	AddAccountEllipsis:                "AddAccountEllipsis",
	AddSipAccountHint:                 "AddSipAccountHint",
	Appearance:                        "Appearance",
	AppearanceSystemNote:              "AppearanceSystemNote",
	AudioChangeAppliesImmediately:     "AudioChangeAppliesImmediately",
	AudioDevicesAppear:                "AudioDevicesAppear",
	AuthenticationName:                "AuthenticationName",
	Call:                              "Call",
	CallActions:                       "CallActions",
	CallBack:                          "CallBack",
	CallBackNamed:                     "CallBackNamed",
	CallFrom:                          "CallFrom",
	CallFromAccount:                   "CallFromAccount",
	CallHistory:                       "CallHistory",
	CallLinks:                         "CallLinks",
	CallWithState:                     "CallWithState",
	CallingFrom:                       "CallingFrom",
	CallsAppearHere:                   "CallsAppearHere",
	CallsNotRecorded:                  "CallsNotRecorded",
	Cancel:                            "Cancel",
	CancelTransfer:                    "CancelTransfer",
	ClearCallHistory:                  "ClearCallHistory",
	ClearCallHistoryQuestion:          "ClearCallHistoryQuestion",
	ClearHistory:                      "ClearHistory",
	ClearHistoryConfirmText:           "ClearHistoryConfirmText",
	ClearHistoryEllipsis:              "ClearHistoryEllipsis",
	CopyNumber:                        "CopyNumber",
	CopyNumberOf:                      "CopyNumberOf",
	CredOnUiThread:                    "CredOnUiThread",
	CredPasswordNotText:               "CredPasswordNotText",
	CredShuttingDown:                  "CredShuttingDown",
	CredTimeout:                       "CredTimeout",
	CredentialReadFailed:              "CredentialReadFailed",
	CredentialWriteFailed:             "CredentialWriteFailed",
	CredentialDeleteFailed:            "CredentialDeleteFailed",
	CredentialStoreFailed:             "CredentialStoreFailed",
	DeclineCallFrom:                   "DeclineCallFrom",
	Default:                           "Default",
	Delete:                            "Delete",
	DeleteAccountConfirm:              "DeleteAccountConfirm",
	DeleteCallFromHistory:             "DeleteCallFromHistory",
	DeleteEllipsis:                    "DeleteEllipsis",
	DeleteLastCharacter:               "DeleteLastCharacter",
	DeleteNamed:                       "DeleteNamed",
	DeleteNamedQuestion:               "DeleteNamedQuestion",
	DialNewCall:                       "DialNewCall",
	DialPad:                           "DialPad",
	Dismiss:                           "Dismiss",
	DismissTransferMessage:            "DismissTransferMessage",
	DisplayName:                       "DisplayName",
	DurationValue:                     "DurationValue",
	EditAccount:                       "EditAccount",
	EditAccountNamed:                  "EditAccountNamed",
	EditEllipsis:                      "EditEllipsis",
	EditNamed:                         "EditNamed",
	ErrorLine:                         "ErrorLine",
	ExampleUsername:                   "ExampleUsername",
	HangUp:                            "HangUp",
	HangUpCallWith:                    "HangUpCallWith",
	HistoryAvailableOnceEngineStarted: "HistoryAvailableOnceEngineStarted",
	Hold:                              "Hold",
	HoldCall:                          "HoldCall",
	HoldCallWith:                      "HoldCallWith",
	KeepRunningInTray:                 "KeepRunningInTray",
	Keypad:                            "Keypad",
	KeysSentAsTones:                   "KeysSentAsTones",
	KeysSentAsTonesList:               "KeysSentAsTonesList",
	LinkOnlyFillsNumber:               "LinkOnlyFillsNumber",
	Loading:                           "Loading",
	MakeHandlerForCallLinks:           "MakeHandlerForCallLinks",
	MaxCallsNote:                      "MaxCallsNote",
	MediaEncryptionSrtp:               "MediaEncryptionSrtp",
	MicAccountOff:                     "MicAccountOff",
	MicDesktopAppsOff:                 "MicDesktopAppsOff",
	MicDeviceOff:                      "MicDeviceOff",
	MicOffInWindows:                   "MicOffInWindows",
	Microphone:                        "Microphone",
	Mute:                              "Mute",
	MuteOff:                           "MuteOff",
	MuteOn:                            "MuteOn",
	NoAccountsYet:                     "NoAccountsYet",
	NoCalls:                           "NoCalls",
	NoCallsYet:                        "NoCallsYet",
	NoCallsYetDetail:                  "NoCallsYetDetail",
	NoDatabaseSessionOnly:             "NoDatabaseSessionOnly",
	NoTrayIconQuits:                   "NoTrayIconQuits",
	Notifications:                     "Notifications",
	NumberCopied:                      "NumberCopied",
	NumberOrSipAddress:                "NumberOrSipAddress",
	OpenDefaultApps:                   "OpenDefaultApps",
	OpenMicrophoneSettings:            "OpenMicrophoneSettings",
	Optional:                          "Optional",
	OptionalDefaultsToUserName:        "OptionalDefaultsToUserName",
	OsIntegrationOff:                  "OsIntegrationOff",
	OutboundProxy:                     "OutboundProxy",
	PadKeysDo:                         "PadKeysDo",
	Password:                          "Password",
	RegisteredNamed:                   "RegisteredNamed",
	RegistrationExpirySeconds:         "RegistrationExpirySeconds",
	Resume:                            "Resume",
	ResumeCall:                        "ResumeCall",
	Save:                              "Save",
	Saving:                            "Saving",
	Sections:                          "Sections",
	SendTones:                         "SendTones",
	ServerDomain:                      "ServerDomain",
	Settings:                          "Settings",
	SettingsTooltip:                   "SettingsTooltip",
	SettingsWindowTitle:               "SettingsWindowTitle",
	ShowKeypad:                        "ShowKeypad",
	ShowOlderCalls:                    "ShowOlderCalls",
	ShowOlderCallsCount:               "ShowOlderCallsCount",
	ShowTrayIcon:                      "ShowTrayIcon",
	Speaker:                           "Speaker",
	StartAtLogin:                      "StartAtLogin",
	StartWhenSignIn:                   "StartWhenSignIn",
	Switch:                            "Switch",
	SwitchToCallWith:                  "SwitchToCallWith",
	SystemIntegration:                 "SystemIntegration",
	TitleAndDetail:                    "TitleAndDetail",
	TitleCommaStatus:                  "TitleCommaStatus",
	ToAccount:                         "ToAccount",
	Transfer:                          "Transfer",
	CallWindowTitle:                   "CallWindowTitle",
	BlindTransfer:                     "BlindTransfer",
	SupervisedTransfer:                "SupervisedTransfer",
	TransferMode:                      "TransferMode",
	CallToConsult:                     "CallToConsult",
	CompleteTransfer:                  "CompleteTransfer",
	ReturnToCaller:                    "ReturnToCaller",
	ConsultationCalling:               "ConsultationCalling",
	ConsultationReady:                 "ConsultationReady",
	ConsultationFailed:                "ConsultationFailed",
	FinishConsultationFirst:           "FinishConsultationFirst",
	ConsultationLimit:                 "ConsultationLimit",
	NoConsultation:                    "NoConsultation",
	WaitForConsultation:               "WaitForConsultation",
	WaitForTransferOutcome:            "WaitForTransferOutcome",
	ChooseTransferContact:             "ChooseTransferContact",
	ChooseTransferNumber:              "ChooseTransferNumber",
	TransferNumber:                    "TransferNumber",
	TransferContactNumbers:            "TransferContactNumbers",
	CallAudioDevices:                  "CallAudioDevices",
	CallKeypadHint:                    "CallKeypadHint",
	TransferCall:                      "TransferCall",
	TransferCallWith:                  "TransferCallWith",
	TransferDestination:               "TransferDestination",
	TransferEllipsis:                  "TransferEllipsis",
	TransferHandedOver:                "TransferHandedOver",
	Transport:                         "Transport",
	Tray:                              "Tray",
	TrayUnavailable:                   "TrayUnavailable",
	TrayUnavailableGnome:              "TrayUnavailableGnome",
	TryAgain:                          "TryAgain",
	TryAgainRegister:                  "TryAgainRegister",
	Unmute:                            "Unmute",
	UserName:                          "UserName",
	WindowsKeepsChosenApp:             "WindowsKeepsChosenApp",
	TlsDisabledInConfiguration:        "TlsDisabledInConfiguration",
	TabContacts:                       "TabContacts",
	ContactAdd:                        "ContactAdd",
	ContactEdit:                       "ContactEdit",
	ContactEditAction:                 "ContactEditAction",
	ContactName:                       "ContactName",
	ContactAddress:                    "ContactAddress",
	ContactEmail:                      "ContactEmail",
	ContactNotes:                      "ContactNotes",
	ContactRequiredHint:               "ContactRequiredHint",
	ContactSaved:                      "ContactSaved",
	ContactDeleted:                    "ContactDeleted",
	ContactDeleteConfirm:              "ContactDeleteConfirm",
	ContactDial:                       "ContactDial",
	ContactAvailable:                  "ContactAvailable",
	ContactBusy:                       "ContactBusy",
	ContactAway:                       "ContactAway",
	ContactOffline:                    "ContactOffline",
	ContactUnknown:                    "ContactUnknown",
	ContactsPresenceLimit:             "ContactsPresenceLimit",
	ContactDialNamed:                  "ContactDialNamed",
	ContactCopyNamed:                  "ContactCopyNamed",
	ContactEditNamed:                  "ContactEditNamed",
	ContactDeleteNamed:                "ContactDeleteNamed",
	ContactsSearch:                    "ContactsSearch",
	ContactsImport:                    "ContactsImport",
	ContactsExport:                    "ContactsExport",
	ContactsImported:                  "ContactsImported",
	ContactsExported:                  "ContactsExported",
	ContactsPickerFailed:              "ContactsPickerFailed",
	ContactsLoading:                   "ContactsLoading",
	ContactsEmpty:                     "ContactsEmpty",
	ContactsNoMatches:                 "ContactsNoMatches",
	ContactsCsvHint:                   "ContactsCsvHint",
	ContactsCount:                     "ContactsCount",
	ContactsShowMore:                  "ContactsShowMore",
	ContactsNotLoaded:                 "ContactsNotLoaded",
	ContactInvalidName:                "ContactInvalidName",
	ContactInvalidAddress:             "ContactInvalidAddress",
	ContactInvalidEmail:               "ContactInvalidEmail",
	ContactInvalidNotes:               "ContactInvalidNotes",
	ContactDuplicateAddress:           "ContactDuplicateAddress",
	ContactNotFound:                   "ContactNotFound",
	ContactsTooMany:                   "ContactsTooMany",
	ContactsTooLarge:                  "ContactsTooLarge",
	ContactsCsvError:                  "ContactsCsvError",
	ContactsStorageError:              "ContactsStorageError",
	ContactsInvalidStorage:            "ContactsInvalidStorage",
}
