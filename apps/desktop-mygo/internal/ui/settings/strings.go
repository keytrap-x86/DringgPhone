package settings

import (
	"fmt"
	"strings"
	"unicode"

	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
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
	// kAdvanced and kAdvancedSummary label the Advanced SIP & security disclosure of the account form.
	kAdvanced
	kAdvancedSummary
	// kPbxHandoff and kPbxHandoffSummary label the PBX & call handoff disclosure of the account form.
	kPbxHandoff
	kPbxHandoffSummary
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
	// The Compact mode section of the General pane (general.go).
	kCompactMode
	kCompactModeToggle
	kCompactModeNote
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

var table = map[key]uistr.Entry{
	kEnabled:          {En: "Enabled", Fr: "Activé"},
	kBack:             {En: "Back to settings", Fr: "Retour aux paramètres"},
	kSections:         {En: "Settings sections", Fr: "Sections des paramètres"},
	kDiscardTitle:     {En: "Discard your changes?", Fr: "Abandonner les modifications\u00a0?"},
	kDiscardBody:      {En: "The account has not been saved. What you typed will be lost.", Fr: "Le compte n’a pas été enregistré. Ce que vous avez saisi sera perdu."},
	kDiscardConfirm:   {En: "Discard", Fr: "Abandonner"},
	kDiscardKeep:      {En: "Keep editing", Fr: "Continuer la saisie"},
	kSavingSlow:       {En: "Still saving. The system credential store may be asking for access: answer its dialog if one appeared.", Fr: "Enregistrement en cours. Le gestionnaire d’identifiants du système demande peut-être un accès\u00a0: répondez à sa fenêtre si elle est apparue."},
	kRetype:           {En: "Password cleared for your security. Type it again to save.", Fr: "Mot de passe effacé par sécurité. Saisissez-le à nouveau pour enregistrer."},
	kRetypeReason:     {En: "Type the password again.", Fr: "Saisissez à nouveau le mot de passe."},
	kKeepSaved:        {En: "Keep the saved password", Fr: "Conserver le mot de passe enregistré"},
	kNoPassword:       {En: "Continue without a password", Fr: "Continuer sans mot de passe"},
	kRequired:         {En: "required", Fr: "obligatoire"},
	kEnableNamed:       {En: "Enable {title}", Fr: "Activer {title}"},
	kAdvanced:          {En: "Advanced SIP & security", Fr: "SIP avancé et sécurité"},
	kAdvancedSummary:   {En: "Transport, SRTP, proxy, expiry", Fr: "Transport, SRTP, proxy, expiration"},
	kPbxHandoff:        {En: "PBX & call handoff", Fr: "PBX et transfert entre appareils"},
	kPbxHandoffSummary: {En: "Park slots, call pickup code", Fr: "Places de parcage, code d’interception"},
	kRemoved:           {En: "The account “{name}” was removed, so its form was closed and anything not saved was dropped.", Fr: "Le compte «\u00a0{name}\u00a0» a été supprimé\u00a0: son formulaire a été fermé et ce qui n’était pas enregistré a été abandonné."},
	kAppearanceFailed:  {En: "The appearance changed, but one copy of the setting could not be written.", Fr: "L’apparence a changé, mais une copie du réglage n’a pas pu être écrite."},
	kRingtoneNote:      {En: "The ringtone uses the system default output.", Fr: "La sonnerie utilise la sortie système par défaut."},
	kSaveHint:          {En: "Complete the form to save: {reason}", Fr: "Complétez le formulaire pour enregistrer\u00a0: {reason}"},
	kDevices:           {En: "Audio devices", Fr: "Périphériques audio"},
	kSavingThen:        {En: "Saving… then {destination}", Fr: "Enregistrement… puis {destination}"},
	kCancelMove:        {En: "Cancel the move to {destination}", Fr: "Annuler le passage à {destination}"},

	kCompactMode:       {En: "Compact mode", Fr: "Mode compact"},
	kCompactModeToggle: {En: "Use compact spacing", Fr: "Utiliser un affichage compact"},
	kCompactModeNote:   {En: "Tightens padding and gaps across screens while keeping controls comfortable to use.", Fr: "Resserre les marges et les espacements sur tous les écrans tout en gardant les commandes confortables."},

	kVoiceViz:     {En: "Voice visualizer", Fr: "Visualiseur de voix"},
	kVoiceBlob:    {En: "Living blob", Fr: "Blob vivant"},
	kVoiceRipples: {En: "Voice ripples", Fr: "Ondes de voix"},
	kVoiceHalo:    {En: "Soft halo", Fr: "Halo doux"},
	kVoiceOff:     {En: "Off", Fr: "Désactivé"},
	kVoiceNote:    {En: "Behind the other person’s picture during a call, it follows how loudly they speak.", Fr: "Derrière la photo de votre interlocuteur pendant un appel, il suit la force de sa voix."},

	kKeyTones:       {En: "Key tones", Fr: "Tonalités des touches"},
	kKeyTonesToggle: {En: "Play a tone for each key when dialling", Fr: "Jouer une tonalité pour chaque touche lors de la numérotation"},
	kKeyTonesNote:   {En: "Applies to the dial pad, the in-call keypad, and the keyboard. The tones use the system default output.", Fr: "S’applique au clavier de numérotation, au clavier en appel et au clavier de l’ordinateur. Les tonalités utilisent la sortie système par défaut."},

	kRingtone:           {En: "Ringtone", Fr: "Sonnerie"},
	kRingDefault:        {En: "Default ringtone", Fr: "Sonnerie par défaut"},
	kRingCustom:         {En: "Custom ringtone: {name}", Fr: "Sonnerie personnalisée\u00a0: {name}"},
	kRingChoose:         {En: "Choose a file…", Fr: "Choisir un fichier…"},
	kRingReset:          {En: "Use the default ringtone", Fr: "Utiliser la sonnerie par défaut"},
	kRingPickTitle:      {En: "Choose a ringtone", Fr: "Choisir une sonnerie"},
	kRingFilter:         {En: "Audio files", Fr: "Fichiers audio"},
	kRingFallbackTitle:  {En: "Custom ringtone unavailable", Fr: "Sonnerie personnalisée indisponible"},
	kRingFallback:       {En: "The custom ringtone “{name}” could not be loaded, so the default ringtone plays. Choose another file or go back to the default.", Fr: "La sonnerie personnalisée «\u00a0{name}\u00a0» n’a pas pu être chargée, la sonnerie par défaut est donc utilisée. Choisissez un autre fichier ou revenez à la sonnerie par défaut."},
	kRingErrTitle:       {En: "The ringtone was not changed", Fr: "La sonnerie n’a pas été modifiée"},
	kRingErrUnreadable:  {En: "The file could not be read. Check that it still exists and that you may open it.", Fr: "Le fichier n’a pas pu être lu. Vérifiez qu’il existe toujours et que vous avez le droit de l’ouvrir."},
	kRingErrTooLarge:    {En: "The file is too large or the sound is too long. The limits are 20 MB and 60 seconds.", Fr: "Le fichier est trop volumineux ou le son est trop long. Les limites sont de 20\u00a0Mo et de 60 secondes."},
	kRingErrUnsupported: {En: "This file is not in a supported audio format, or it is damaged. Accepted formats: {formats}.", Fr: "Ce fichier n’est pas dans un format audio pris en charge, ou il est endommagé. Formats acceptés\u00a0: {formats}."},
	kRingErrSave:        {En: "The ringtone could not be saved. The previous one is kept.", Fr: "La sonnerie n’a pas pu être enregistrée. La précédente est conservée."},
	kRingErrDialog:      {En: "The file dialog could not be opened.", Fr: "La boîte de dialogue de choix de fichier n’a pas pu s’ouvrir."},
	kRingHelp:           {En: "Accepted: {formats} files, up to 20 MB and 60 seconds.", Fr: "Formats acceptés\u00a0: fichiers {formats}, de 20\u00a0Mo et 60 secondes au maximum."},
	kRingWhileRinging:   {En: "A file cannot be chosen while a call is ringing.", Fr: "Il est impossible de choisir un fichier pendant qu’un appel sonne."},

	kCallRecording:         {En: "Call recording", Fr: "Enregistrement des appels"},
	kAutoRecordToggle:      {En: "Record calls automatically when answered", Fr: "Enregistrer automatiquement les appels dès la réponse"},
	kAutoRecordNote:        {En: "Recordings are saved locally on this computer as standard WAV files. Inform participants when required by law.", Fr: "Les enregistrements sont conservés localement sur cet ordinateur au format WAV standard. Informez les participants lorsque la loi l’exige."},
	kRecordingsFolder:      {En: "Recordings folder", Fr: "Dossier d’enregistrement"},
	kRecordingsFolderSave:  {En: "Save folder", Fr: "Enregistrer le dossier"},
	kRecordingsFolderReset: {En: "Use default folder", Fr: "Utiliser le dossier par défaut"},
	kRecordingsFolderNote:  {En: "Default: {path}", Fr: "Par défaut\u00a0: {path}"},

	kUpdates:           {En: "Updates", Fr: "Mises à jour"},
	kUpdVersion:        {En: "Installed version: {version}", Fr: "Version installée\u00a0: {version}"},
	kUpdUnsupported:    {En: "This copy of the app does not update itself.", Fr: "Cette copie de l’application ne se met pas à jour elle-même."},
	kUpdAutomatic:      {En: "Install updates automatically", Fr: "Installer automatiquement les mises à jour"},
	kUpdCheck:          {En: "Check for updates", Fr: "Rechercher les mises à jour"},
	kUpdChecking:       {En: "Checking for updates…", Fr: "Recherche de mises à jour…"},
	kUpdUpToDate:       {En: "You have the latest version.", Fr: "Vous avez la dernière version."},
	kUpdAvailable:      {En: "Version {version} is available.", Fr: "La version {version} est disponible."},
	kUpdInstall:        {En: "Download and install", Fr: "Télécharger et installer"},
	kUpdDownloading:    {En: "Downloading version {version}…", Fr: "Téléchargement de la version {version}…"},
	kUpdDownloadingPct: {En: "Downloading version {version}… {percent}\u00a0%", Fr: "Téléchargement de la version {version}… {percent}\u00a0%"},
	kUpdReady:          {En: "Version {version} is installed. Restart the app to use it.", Fr: "La version {version} est installée. Redémarrez l’application pour l’utiliser."},
	kUpdRestart:        {En: "Restart now", Fr: "Redémarrer maintenant"},
	kUpdRestartCalls:   {En: "You can restart once your calls have ended. The update also applies the next time the app starts.", Fr: "Vous pourrez redémarrer une fois vos appels terminés. La mise à jour s’applique aussi au prochain démarrage de l’application."},
	kUpdCheckFailed:    {En: "The update check failed.", Fr: "La recherche de mises à jour a échoué."},
	kUpdInstallFailed:  {En: "The update could not be installed.", Fr: "La mise à jour n’a pas pu être installée."},
	kUpdRetry:          {En: "Try again", Fr: "Réessayer"},
	kUpdNotes:          {En: "What’s new", Fr: "Nouveautés"},

	kLogsHelp:   {En: "What the app did since it started, newest first: accounts, network, calls, updates. It holds no call number, no name and no password; folder paths of this computer may appear.", Fr: "Ce que l’application a fait depuis son lancement, du plus récent au plus ancien\u00a0: comptes, réseau, appels, mises à jour. Il ne contient ni numéro d’appel, ni nom, ni mot de passe\u00a0; des chemins de dossiers de cet ordinateur peuvent y figurer."},
	kLogsFile:   {En: "Also saved in: {path}", Fr: "Également enregistré dans\u00a0: {path}"},
	kLogsMemory: {En: "Kept in memory only: it is lost when the app quits.", Fr: "Conservé en mémoire seulement\u00a0: il est perdu à la fermeture de l’application."},
	kLogsCopy:   {En: "Copy the logs", Fr: "Copier le journal"},
	kLogsCopied: {En: "Copied.", Fr: "Copié."},
	kLogsList:   {En: "Log lines", Fr: "Lignes du journal"},
	kLogsEmpty:  {En: "Nothing yet.", Fr: "Rien pour l’instant."},
	kLogsOlder:  {En: "{count} older lines are not shown; “Copy the logs” takes them all.", Fr: "{count} lignes plus anciennes ne sont pas affichées\u00a0; «\u00a0Copier le journal\u00a0» les prend toutes."},
}

// tr returns the text of k in the language of loc, with {name} placeholders filled from args.
func tr(loc i18n.Localizer, k key, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	return uistr.Lookup(loc, e, args...)
}

// Keys lists every text of the table with both languages, for the report and the tests.
func Keys() map[int][2]string { return uistr.MapTable(table) }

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
	if uistr.IsFrench(loc) {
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
