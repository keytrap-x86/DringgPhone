package i18n

// The texts of "Move to device" (the call handoff between devices of one account). They are a table of their own, not
// part of Msg: Msg mirrors the Rust catalogue one to one (TestTablesAreCompleteAndConsistent pins its size), and this
// feature has no Rust counterpart. Same rules: English and French, the same {placeholders} in both, French typography
// (U+00A0 before : ? ! ;, U+2019, U+2026). The feature is never called "Transfer": that word is the SIP transfer.

// HandoffMsg is a text of "Move to device".
type HandoffMsg int

// HandoffMsg values. Keep the tables below complete (TestHandoffTablesAreComplete).
const (
	// call card and panel
	MoveToDevice HandoffMsg = iota
	MoveToDeviceShort
	MoveToDeviceEllipsis
	MoveToDeviceCallWith
	MovePanelTitle
	MovePanelHint
	MoveDevices
	MoveRing
	MoveCancel
	MoveDeviceOffline
	MoveKindComputer
	MoveKindPhone
	MoveNoDevices
	MoveFailed
	// reasons (HandoffRefusal)
	MoveReasonCallNotActive
	MoveReasonTransfer
	MoveReasonNoAccount
	MoveReasonNotConfigured
	MoveReasonNotEnrolled
	MoveReasonNoDevice
	MoveReasonChooseDevice
	MoveReasonNoLine
	MoveReasonBusy
	MoveReasonTooLateToCancel
	MoveReasonNoLongerOffered
	MoveReasonPeersUnknown
	MoveReasonUnsupported
	MoveReasonPeersStale
	// progress and outcomes on the source
	MoveStatusParking
	MoveStatusRinging
	MoveStatusAnswering
	MoveStatusTaken
	MoveStatusRetrieving
	MoveStatusCancelAccess
	MoveAnotherDevice
	MoveBackNobodyAnswered
	MoveBackDeclined
	MoveBackCancelled
	MoveBackTargetFailed
	MoveBackUnreachable
	MoveBack
	MoveFailTransfer
	MoveFailCallEnded
	MoveFailRetrieve
	MoveFailRemoteHungUp
	MoveFailNoLine
	MoveFailTakenOrEnded
	MoveFailOrphan
	// target
	TakeOverFrom
	TakeOver
	TakeOverCallFrom
	TakeOverAnnouncement
	TakingOver
	TakeOverLostTaken
	TakeOverLostCancelled
	TakeOverLostUnavailable
	TakeOverLostFailed
	TakeOverLostEnded
	// settings
	MoveSettingsTitle
	MoveSettingsCode
	MoveSettingsCodeHelp
	MoveSettingsSlots
	MoveSettingsSlotsHelp
	MoveSettingsHelp
	MoveSettingsCodeMissing
	MoveSettingsSlotsMissing
	MoveSettingsCodeInvalid
	MoveSettingsSlotsInvalid

	// HandoffMsgCount is the number of texts.
	HandoffMsgCount
)

var handoffEn = [HandoffMsgCount]string{
	MoveToDevice:              "Move to device",
	MoveToDeviceShort:         "Move",
	MoveToDeviceEllipsis:      "Move…",
	MoveToDeviceCallWith:      "Move the call with {name} to another device",
	MovePanelTitle:            "Move the call with {name}",
	MovePanelHint:             "Choose the devices to ring. The call waits at your provider until one of them answers.",
	MoveDevices:               "Devices to ring",
	MoveRing:                  "Ring",
	MoveCancel:                "Cancel",
	MoveDeviceOffline:         "{name} (offline)",
	MoveKindComputer:          "Computer",
	MoveKindPhone:             "Phone",
	MoveNoDevices:             "No other device uses this account.",
	MoveFailed:                "The call could not be moved.",
	MoveReasonCallNotActive:   "The call is not active.",
	MoveReasonTransfer:        "Wait for the transfer in progress to finish.",
	MoveReasonNoAccount:       "This account is not shared with your other devices.",
	MoveReasonNotConfigured:   "Set the parking codes of this account in Settings.",
	MoveReasonNotEnrolled:     "Device sync is not connected.",
	MoveReasonNoDevice:        "No other device of this account is online.",
	MoveReasonChooseDevice:    "Choose at least one online device.",
	MoveReasonNoLine:          "All lines are in use.",
	MoveReasonBusy:            "A call is already being moved.",
	MoveReasonTooLateToCancel: "Too late to cancel: another device is answering.",
	MoveReasonNoLongerOffered: "This call is no longer offered.",
	MoveReasonPeersUnknown:    "Looking for your other devices…",
	MoveReasonUnsupported:     "Your service does not support moving calls yet.",
	MoveReasonPeersStale:      "Checking your devices again…",
	MoveStatusParking:         "Moving call…",
	MoveStatusRinging:         "Ringing {devices}…",
	MoveStatusAnswering:       "Answering on {device}…",
	MoveStatusTaken:           "Call moved to {device}",
	MoveStatusRetrieving:      "Bringing the call back to this device…",
	MoveStatusCancelAccess:    "Cancel moving the call",
	MoveAnotherDevice:         "another device",
	MoveBackNobodyAnswered:    "Nobody answered, the call is back on this device",
	MoveBackDeclined:          "Declined on your other devices, the call is back on this device",
	MoveBackCancelled:         "Cancelled, the call is back on this device",
	MoveBackTargetFailed:      "The other device could not take the call, it is back on this device",
	MoveBackUnreachable:       "Your other devices could not be reached, the call is back on this device",
	MoveBack:                  "The call is back on this device",
	MoveFailTransfer:          "The call could not be parked. It continues here.",
	MoveFailCallEnded:         "The call ended before it could be moved.",
	MoveFailRetrieve:          "The call could not be brought back. It may still be waiting at your provider.",
	MoveFailRemoteHungUp:      "The other party hung up.",
	MoveFailNoLine:            "No free line to bring the call back. It is still waiting at your provider.",
	MoveFailTakenOrEnded:      "The call was taken on another device or has ended.",
	MoveFailOrphan:            "An earlier offer of this device to your other devices was withdrawn.",
	TakeOverFrom:              "Take over call from {device}",
	TakeOver:                  "Take over",
	TakeOverCallFrom:          "Take over the call with {name} from {device}",
	TakeOverAnnouncement:      "Call to take over from {device}: {name}",
	TakingOver:                "Taking over the call…",
	TakeOverLostTaken:         "Taken on another device",
	TakeOverLostCancelled:     "Cancelled",
	TakeOverLostUnavailable:   "No longer available",
	TakeOverLostFailed:        "The call could not be taken over",
	TakeOverLostEnded:         "The call ended",
	MoveSettingsTitle:         "Move calls between devices",
	MoveSettingsCode:          "Parking code",
	MoveSettingsCodeHelp:      "Write {slot} where the slot number goes, for example 8{slot}.",
	MoveSettingsSlots:         "Parking slots",
	MoveSettingsSlotsHelp:     "The range of slots to use, for example 701-720.",
	MoveSettingsHelp:          "These values come from your telephony provider. Move to device stays hidden until both are set.",
	MoveSettingsCodeMissing:   "Enter the parking code too.",
	MoveSettingsSlotsMissing:  "Enter the parking slots too.",
	MoveSettingsCodeInvalid:   "The code must contain {slot}, with no spaces and no other braces (64 characters at most).",
	MoveSettingsSlotsInvalid:  "Enter a range of numbers such as 701-720.",
}

var handoffFr = [HandoffMsgCount]string{
	MoveToDevice:              "Déplacer vers un appareil",
	MoveToDeviceShort:         "Déplacer",
	MoveToDeviceEllipsis:      "Déplacer…",
	MoveToDeviceCallWith:      "Déplacer l’appel avec {name} vers un autre appareil",
	MovePanelTitle:            "Déplacer l’appel avec {name}",
	MovePanelHint:             "Choisissez les appareils à faire sonner. L’appel patiente chez votre opérateur jusqu’à ce que l’un d’eux réponde.",
	MoveDevices:               "Appareils à faire sonner",
	MoveRing:                  "Faire sonner",
	MoveCancel:                "Annuler",
	MoveDeviceOffline:         "{name} (hors ligne)",
	MoveKindComputer:          "Ordinateur",
	MoveKindPhone:             "Téléphone",
	MoveNoDevices:             "Aucun autre appareil n’utilise ce compte.",
	MoveFailed:                "L’appel n’a pas pu être déplacé.",
	MoveReasonCallNotActive:   "L’appel n’est pas actif.",
	MoveReasonTransfer:        "Attendez la fin du transfert en cours.",
	MoveReasonNoAccount:       "Ce compte n’est pas partagé avec vos autres appareils.",
	MoveReasonNotConfigured:   "Renseignez les codes de parcage de ce compte dans les réglages.",
	MoveReasonNotEnrolled:     "La synchronisation des appareils n’est pas connectée.",
	MoveReasonNoDevice:        "Aucun autre appareil de ce compte n’est en ligne.",
	MoveReasonChooseDevice:    "Choisissez au moins un appareil en ligne.",
	MoveReasonNoLine:          "Toutes les lignes sont occupées.",
	MoveReasonBusy:            "Un appel est déjà en cours de déplacement.",
	MoveReasonTooLateToCancel: "Trop tard pour annuler : un autre appareil répond.",
	MoveReasonNoLongerOffered: "Cet appel n’est plus proposé.",
	MoveReasonPeersUnknown:    "Recherche de vos autres appareils…",
	MoveReasonUnsupported:     "Votre service ne permet pas encore de déplacer les appels.",
	MoveReasonPeersStale:      "Nouvelle vérification de vos appareils…",
	MoveStatusParking:         "Déplacement de l’appel…",
	MoveStatusRinging:         "Sonnerie sur {devices}…",
	MoveStatusAnswering:       "Prise de l’appel sur {device}…",
	MoveStatusTaken:           "Appel déplacé vers {device}",
	MoveStatusRetrieving:      "Retour de l’appel sur cet appareil…",
	MoveStatusCancelAccess:    "Annuler le déplacement de l’appel",
	MoveAnotherDevice:         "un autre appareil",
	MoveBackNobodyAnswered:    "Personne n’a répondu, l’appel est revenu sur cet appareil",
	MoveBackDeclined:          "Refusé sur vos autres appareils, l’appel est revenu sur cet appareil",
	MoveBackCancelled:         "Annulé, l’appel est revenu sur cet appareil",
	MoveBackTargetFailed:      "L’autre appareil n’a pas pu prendre l’appel, il est revenu sur cet appareil",
	MoveBackUnreachable:       "Vos autres appareils sont injoignables, l’appel est revenu sur cet appareil",
	MoveBack:                  "L’appel est revenu sur cet appareil",
	MoveFailTransfer:          "L’appel n’a pas pu être mis en attente. Il continue ici.",
	MoveFailCallEnded:         "L’appel s’est terminé avant d’être déplacé.",
	MoveFailRetrieve:          "L’appel n’a pas pu être récupéré. Il patiente peut-être encore chez votre opérateur.",
	MoveFailRemoteHungUp:      "Votre correspondant a raccroché.",
	MoveFailNoLine:            "Aucune ligne libre pour récupérer l’appel. Il patiente encore chez votre opérateur.",
	MoveFailTakenOrEnded:      "L’appel a été pris sur un autre appareil ou s’est terminé.",
	MoveFailOrphan:            "Une proposition précédente de cet appareil à vos autres appareils a été retirée.",
	TakeOverFrom:              "Reprendre l’appel de {device}",
	TakeOver:                  "Reprendre l’appel",
	TakeOverCallFrom:          "Reprendre l’appel avec {name} depuis {device}",
	TakeOverAnnouncement:      "Appel à reprendre depuis {device} : {name}",
	TakingOver:                "Reprise de l’appel…",
	TakeOverLostTaken:         "Pris sur un autre appareil",
	TakeOverLostCancelled:     "Annulé",
	TakeOverLostUnavailable:   "N’est plus disponible",
	TakeOverLostFailed:        "L’appel n’a pas pu être repris",
	TakeOverLostEnded:         "L’appel s’est terminé",
	MoveSettingsTitle:         "Déplacer les appels entre appareils",
	MoveSettingsCode:          "Code de parcage",
	MoveSettingsCodeHelp:      "Écrivez {slot} à la place du numéro de place, par exemple 8{slot}.",
	MoveSettingsSlots:         "Places de parcage",
	MoveSettingsSlotsHelp:     "La plage de places à utiliser, par exemple 701-720.",
	MoveSettingsHelp:          "Ces valeurs sont fournies par votre opérateur téléphonique. «\u00a0Déplacer vers un appareil\u00a0» reste masqué tant que les deux ne sont pas renseignées.",
	MoveSettingsCodeMissing:   "Renseignez aussi le code de parcage.",
	MoveSettingsSlotsMissing:  "Renseignez aussi les places de parcage.",
	MoveSettingsCodeInvalid:   "Le code doit contenir {slot}, sans espace ni autre accolade (64 caractères au plus).",
	MoveSettingsSlotsInvalid:  "Indiquez une plage de numéros comme 701-720.",
}

// HandoffText is the text of m in lang (English for a language without this table).
func HandoffText(lang *Language, m HandoffMsg, args ...Arg) string {
	if m < 0 || m >= HandoffMsgCount {
		return "HandoffMsg(?)"
	}
	t := handoffEn[m]
	if lang != nil && lang.Code == "fr" {
		t = handoffFr[m]
	}
	return substitute(t, args)
}

// H is a text of "Move to device" with named arguments, in the bound language.
func (l Localizer) H(m HandoffMsg, args ...Arg) string { return HandoffText(l.Language(), m, args...) }

// HandoffTables returns copies of the English and French tables (tests).
func HandoffTables() (en, fr []string) {
	return append([]string(nil), handoffEn[:]...), append([]string(nil), handoffFr[:]...)
}
