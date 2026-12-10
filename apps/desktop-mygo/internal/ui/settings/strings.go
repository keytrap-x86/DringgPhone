package settings

import (
	"fmt"
	"strings"
	"unicode"

	"dringgphone/desktop/internal/core/i18n"
)

// The texts of the Settings screens that internal/core/i18n does not have a key for (the old apps did not show them or showed them
// without a visible text). Each one is a message to add to internal/core/i18n when that catalogue is next extended; the table is
// this package's own so that neither internal/ui/strings_todo.go nor the catalogue is touched. French and English only: the
// language is the one of the Localizer the application chose at launch. Placeholders are {name}.

type key int

const (
	// kEnabled labels the enable switch of an account row.
	kEnabled key = iota
	// kBack names the back button of the compact layout.
	kBack
	// kSections names the list of panes.
	kSections
	// kDiscardTitle, kDiscardBody, kDiscardConfirm and kDiscardKeep are the guard of a form with unsaved changes.
	kDiscardTitle
	kDiscardBody
	kDiscardConfirm
	kDiscardKeep
	// kSavingSlow is the calm hint while saving takes long (the credential store may wait for a system dialog).
	kSavingSlow
	// kRetype, kRetypeReason, kKeepSaved and kNoPassword are the "the password was cleared, type it again" state of the form.
	kRetype
	kRetypeReason
	kKeepSaved
	kNoPassword
	// kRequired is the word announced after the name of a required field.
	kRequired
	// kEnableNamed names the enable switch of an account.
	kEnableNamed
	// kAdvanced is the disclosure of the optional fields of the form.
	kAdvanced
	// kRemoved is the notice that the account of a form was removed while it was open.
	kRemoved
	// kAppearanceFailed is the title of the failure of the live appearance switch.
	kAppearanceFailed
	// kRingtoneNote says where the ringtone plays.
	kRingtoneNote
	// kSaveHint is the line under a disabled Save: why it is disabled.
	kSaveHint
	// kDevices names the group of the two audio pickers.
	kDevices
	// kSavingThen is the line that says a move waits for the save ("Saving… then History"); kCancelMove names its Cancel.
	kSavingThen
	kCancelMove
	// The Voice visualizer section of the General pane (general.go): its title, the four choices and the line that says what it shows.
	kVoiceViz
	kVoiceBlob
	kVoiceRipples
	kVoiceHalo
	kVoiceOff
	kVoiceNote
	// The Key tones section of the Audio pane (audio.go).
	kKeyTones
	kKeyTonesToggle
	kKeyTonesNote
	// The Call recording section of the Audio pane (audio.go).
	kCallRecording
	kAutoRecordToggle
	kAutoRecordNote
	kRecordingsFolder
	kRecordingsFolderSave
	kRecordingsFolderReset
	kRecordingsFolderNote
	// The Ringtone section of the Audio pane (ringtone.go).
	kRingtone
	kRingDefault
	kRingCustom
	kRingChoose
	kRingReset
	kRingPickTitle
	kRingFilter
	kRingFallbackTitle
	kRingFallback
	kRingErrTitle
	kRingErrUnreadable
	kRingErrTooLarge
	kRingErrUnsupported
	kRingErrSave
	kRingErrDialog
	kRingHelp
	kRingWhileRinging
	// The Updates section of the General pane (updates.go).
	kUpdates
	kUpdVersion
	kUpdUnsupported
	kUpdAutomatic
	kUpdCheck
	kUpdChecking
	kUpdUpToDate
	kUpdAvailable
	kUpdInstall
	kUpdDownloading
	kUpdDownloadingPct
	kUpdReady
	kUpdRestart
	kUpdRestartCalls
	kUpdCheckFailed
	kUpdInstallFailed
	kUpdRetry
	kUpdNotes
	// The Logs pane (logs.go).
	kLogsHelp
	kLogsFile
	kLogsMemory
	kLogsCopy
	kLogsCopied
	kLogsList
	kLogsEmpty
	kLogsOlder
	numKeys
)

type entry struct{ en, fr string }

var table = map[key]entry{
	kEnabled:          {"Enabled", "Activé"},
	kBack:             {"Back to settings", "Retour aux paramètres"},
	kSections:         {"Settings sections", "Sections des paramètres"},
	kDiscardTitle:     {"Discard your changes?", "Abandonner les modifications\u00a0?"},
	kDiscardBody:      {"The account has not been saved. What you typed will be lost.", "Le compte n’a pas été enregistré. Ce que vous avez saisi sera perdu."},
	kDiscardConfirm:   {"Discard", "Abandonner"},
	kDiscardKeep:      {"Keep editing", "Continuer la saisie"},
	kSavingSlow:       {"Still saving. The system credential store may be asking for access: answer its dialog if one appeared.", "Enregistrement en cours. Le gestionnaire d’identifiants du système demande peut-être un accès\u00a0: répondez à sa fenêtre si elle est apparue."},
	kRetype:           {"Password cleared for your security. Type it again to save.", "Mot de passe effacé par sécurité. Saisissez-le à nouveau pour enregistrer."},
	kRetypeReason:     {"Type the password again.", "Saisissez à nouveau le mot de passe."},
	kKeepSaved:        {"Keep the saved password", "Conserver le mot de passe enregistré"},
	kNoPassword:       {"Continue without a password", "Continuer sans mot de passe"},
	kRequired:         {"required", "obligatoire"},
	kEnableNamed:      {"Enable {title}", "Activer {title}"},
	kAdvanced:         {"Advanced options", "Options avancées"},
	kRemoved:          {"The account “{name}” was removed, so its form was closed and anything not saved was dropped.", "Le compte «\u00a0{name}\u00a0» a été supprimé\u00a0: son formulaire a été fermé et ce qui n’était pas enregistré a été abandonné."},
	kAppearanceFailed: {"The appearance changed, but one copy of the setting could not be written.", "L’apparence a changé, mais une copie du réglage n’a pas pu être écrite."},
	kRingtoneNote:     {"The ringtone uses the system default output.", "La sonnerie utilise la sortie système par défaut."},
	kSaveHint:         {"Complete the form to save: {reason}", "Complétez le formulaire pour enregistrer\u00a0: {reason}"},
	kDevices:          {"Audio devices", "Périphériques audio"},
	kSavingThen:       {"Saving… then {destination}", "Enregistrement… puis {destination}"},
	kCancelMove:       {"Cancel the move to {destination}", "Annuler le passage à {destination}"},

	kVoiceViz:     {"Voice visualizer", "Visualiseur de voix"},
	kVoiceBlob:    {"Living blob", "Blob vivant"},
	kVoiceRipples: {"Voice ripples", "Ondes de voix"},
	kVoiceHalo:    {"Soft halo", "Halo doux"},
	kVoiceOff:     {"Off", "Désactivé"},
	kVoiceNote:    {"Behind the other person’s picture during a call, it follows how loudly they speak.", "Derrière la photo de votre interlocuteur pendant un appel, il suit la force de sa voix."},

	kKeyTones:       {"Key tones", "Tonalités des touches"},
	kKeyTonesToggle: {"Play a tone for each key when dialling", "Jouer une tonalité pour chaque touche lors de la numérotation"},
	kKeyTonesNote:   {"Applies to the dial pad and the keyboard. The tones use the system default output and are silent during a call.", "S’applique au clavier de numérotation et au clavier de l’ordinateur. Les tonalités utilisent la sortie système par défaut et sont muettes pendant un appel."},

	kCallRecording:         {"Call recording", "Enregistrement des appels"},
	kAutoRecordToggle:      {"Record calls automatically when answered", "Enregistrer automatiquement les appels dès la réponse"},
	kAutoRecordNote:        {"Recordings are saved locally on this computer as standard WAV files. Inform participants when required by law.", "Les enregistrements sont conservés localement sur cet ordinateur au format WAV standard. Informez les participants lorsque la loi l’exige."},
	kRecordingsFolder:      {"Recordings folder", "Dossier d’enregistrement"},
	kRecordingsFolderSave:  {"Save folder", "Enregistrer le dossier"},
	kRecordingsFolderReset: {"Use default folder", "Utiliser le dossier par défaut"},
	kRecordingsFolderNote:  {"Default: {path}", "Par défaut\u00a0: {path}"},

	kRingtone:           {"Ringtone", "Sonnerie"},
	kRingDefault:        {"Default ringtone", "Sonnerie par défaut"},
	kRingCustom:         {"Custom ringtone: {name}", "Sonnerie personnalisée\u00a0: {name}"},
	kRingChoose:         {"Choose a file…", "Choisir un fichier…"},
	kRingReset:          {"Use the default ringtone", "Utiliser la sonnerie par défaut"},
	kRingPickTitle:      {"Choose a ringtone", "Choisir une sonnerie"},
	kRingFilter:         {"Audio files", "Fichiers audio"},
	kRingFallbackTitle:  {"Custom ringtone unavailable", "Sonnerie personnalisée indisponible"},
	kRingFallback:       {"The custom ringtone “{name}” could not be loaded, so the default ringtone plays. Choose another file or go back to the default.", "La sonnerie personnalisée «\u00a0{name}\u00a0» n’a pas pu être chargée, la sonnerie par défaut est donc utilisée. Choisissez un autre fichier ou revenez à la sonnerie par défaut."},
	kRingErrTitle:       {"The ringtone was not changed", "La sonnerie n’a pas été modifiée"},
	kRingErrUnreadable:  {"The file could not be read. Check that it still exists and that you may open it.", "Le fichier n’a pas pu être lu. Vérifiez qu’il existe toujours et que vous avez le droit de l’ouvrir."},
	kRingErrTooLarge:    {"The file is too large or the sound is too long. The limits are 20 MB and 60 seconds.", "Le fichier est trop volumineux ou le son est trop long. Les limites sont de 20\u00a0Mo et de 60 secondes."},
	kRingErrUnsupported: {"This file is not in a supported audio format, or it is damaged. Accepted formats: {formats}.", "Ce fichier n’est pas dans un format audio pris en charge, ou il est endommagé. Formats acceptés\u00a0: {formats}."},
	kRingErrSave:        {"The ringtone could not be saved. The previous one is kept.", "La sonnerie n’a pas pu être enregistrée. La précédente est conservée."},
	kRingErrDialog:      {"The file dialog could not be opened.", "La boîte de dialogue de choix de fichier n’a pas pu s’ouvrir."},
	kRingHelp:           {"Accepted: {formats} files, up to 20 MB and 60 seconds.", "Formats acceptés\u00a0: fichiers {formats}, de 20\u00a0Mo et 60 secondes au maximum."},
	kRingWhileRinging:   {"A file cannot be chosen while a call is ringing.", "Il est impossible de choisir un fichier pendant qu’un appel sonne."},

	kUpdates:           {"Updates", "Mises à jour"},
	kUpdVersion:        {"Installed version: {version}", "Version installée\u00a0: {version}"},
	kUpdUnsupported:    {"This copy of the app does not update itself.", "Cette copie de l’application ne se met pas à jour elle-même."},
	kUpdAutomatic:      {"Install updates automatically", "Installer automatiquement les mises à jour"},
	kUpdCheck:          {"Check for updates", "Rechercher les mises à jour"},
	kUpdChecking:       {"Checking for updates…", "Recherche de mises à jour…"},
	kUpdUpToDate:       {"You have the latest version.", "Vous avez la dernière version."},
	kUpdAvailable:      {"Version {version} is available.", "La version {version} est disponible."},
	kUpdInstall:        {"Download and install", "Télécharger et installer"},
	kUpdDownloading:    {"Downloading version {version}…", "Téléchargement de la version {version}…"},
	kUpdDownloadingPct: {"Downloading version {version}… {percent}\u00a0%", "Téléchargement de la version {version}… {percent}\u00a0%"},
	kUpdReady:          {"Version {version} is installed. Restart the app to use it.", "La version {version} est installée. Redémarrez l’application pour l’utiliser."},
	kUpdRestart:        {"Restart now", "Redémarrer maintenant"},
	kUpdRestartCalls:   {"You can restart once your calls have ended. The update also applies the next time the app starts.", "Vous pourrez redémarrer une fois vos appels terminés. La mise à jour s’applique aussi au prochain démarrage de l’application."},
	kUpdCheckFailed:    {"The update check failed.", "La recherche de mises à jour a échoué."},
	kUpdInstallFailed:  {"The update could not be installed.", "La mise à jour n’a pas pu être installée."},
	kUpdRetry:          {"Try again", "Réessayer"},
	kUpdNotes:          {"What’s new", "Nouveautés"},

	kLogsHelp:   {"What the app did since it started, newest first: accounts, network, calls, updates. It holds no call number, no name and no password; folder paths of this computer may appear.", "Ce que l’application a fait depuis son lancement, du plus récent au plus ancien\u00a0: comptes, réseau, appels, mises à jour. Il ne contient ni numéro d’appel, ni nom, ni mot de passe\u00a0; des chemins de dossiers de cet ordinateur peuvent y figurer."},
	kLogsFile:   {"Also saved in: {path}", "Également enregistré dans\u00a0: {path}"},
	kLogsMemory: {"Kept in memory only: it is lost when the app quits.", "Conservé en mémoire seulement\u00a0: il est perdu à la fermeture de l’application."},
	kLogsCopy:   {"Copy the logs", "Copier le journal"},
	kLogsCopied: {"Copied.", "Copié."},
	kLogsList:   {"Log lines", "Lignes du journal"},
	kLogsEmpty:  {"Nothing yet.", "Rien pour l’instant."},
	kLogsOlder:  {"{count} older lines are not shown; “Copy the logs” takes them all.", "{count} lignes plus anciennes ne sont pas affichées\u00a0; «\u00a0Copier le journal\u00a0» les prend toutes."},
}

func isFrench(loc i18n.Localizer) bool {
	lang := loc.Language()
	return lang != nil && strings.HasPrefix(strings.ToLower(lang.Code), "fr")
}

// tr returns the text of k in the language of loc, with {name} placeholders filled from args.
func tr(loc i18n.Localizer, k key, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	s := e.en
	if isFrench(loc) {
		s = e.fr
	}
	if len(args) == 0 {
		return s
	}
	pairs := make([]string, 0, len(args)*2)
	for _, a := range args {
		pairs = append(pairs, "{"+a.Key+"}", fmt.Sprint(a.Value))
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Keys lists every text of the table with both languages, for the report and the tests.
func Keys() map[int][2]string {
	out := make(map[int][2]string, len(table))
	for k, e := range table {
		out[int(k)] = [2]string{e.en, e.fr}
	}
	return out
}

// requiredName is the accessible name of a required field: the label, then "required" in the language of loc.
func requiredName(loc i18n.Localizer, label string) string { return label + ", " + tr(loc, kRequired) }

// reasonLine is what follows the colon of the hint under a disabled Save: the first problem and, when there are more, how many (+N).
// A French reason starts in lower case after the colon (an acronym such as TLS or SRTP keeps its capitals); the final full stop of a
// reason is dropped when the count follows it.
func reasonLine(loc i18n.Localizer, reasons []string) string {
	if len(reasons) == 0 {
		return ""
	}
	first := strings.TrimSpace(reasons[0])
	if len(reasons) > 1 {
		first = strings.TrimSuffix(first, ".")
	}
	if isFrench(loc) {
		if rs := []rune(first); len(rs) > 1 && unicode.IsUpper(rs[0]) && unicode.IsLower(rs[1]) {
			rs[0] = unicode.ToLower(rs[0])
			first = string(rs)
		}
	}
	if n := len(reasons) - 1; n > 0 {
		first += fmt.Sprintf(" (+%d)", n)
	}
	return first
}
