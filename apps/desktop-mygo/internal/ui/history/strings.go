package history

import (
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
)

// str is a text of this package that internal/core/i18n has no key for yet (a local table with French and English, the shape
// of internal/ui/strings_todo.go). Each is a candidate for the catalogue; the list is in the report of the lot.
type str int

const (
	strSearchLabel str = iota
	strSearchPlaceholder
	strFilterLabel
	strFilterAll
	strFilterMissed
	strGroupToday
	strGroupYesterday
	strGroupUnknown
	strSelectCall
	strNoMatches
	strNoMissed
	strDetailAddress
	strDetailAccount
	strDetailWhen
	strDetailDuration
	strDetailSecurity
	strNoDuration
	strBack
	strShortcutSearch
	strShortcutDelete
	strShortcutCopy
	strCallBackDisabled
	strLoadingMore
	strShownOf
	strDatabaseOff
	strDetailRecording
	strRecordingPlay
	strRecordingReveal
	strRecordingMissing
	strRecordingFailed
	strOpenKeypad
	numStrings
)

var table = [numStrings]uistr.Entry{
	strSearchLabel:       {En: "Search history", Fr: "Rechercher dans l’historique"},
	strSearchPlaceholder: {En: "Search name or number", Fr: "Rechercher un nom ou un numéro"},
	strFilterLabel:       {En: "Filter calls", Fr: "Filtrer les appels"},
	strFilterAll:         {En: "All", Fr: "Tous"},
	strFilterMissed:      {En: "Missed", Fr: "Manqués"},
	strGroupToday:        {En: "Today", Fr: "Aujourd’hui"},
	strGroupYesterday:    {En: "Yesterday", Fr: "Hier"},
	strGroupUnknown:      {En: "Unknown date", Fr: "Date inconnue"},
	strSelectCall:        {En: "Select a call to see its details", Fr: "Choisissez un appel pour voir ses détails"},
	strNoMatches:         {En: "No calls match your search.", Fr: "Aucun appel ne correspond à votre recherche."},
	strNoMissed:          {En: "No missed calls.", Fr: "Aucun appel manqué."},
	strDetailAddress:     {En: "Address", Fr: "Adresse"},
	strDetailAccount:     {En: "Account", Fr: "Compte"},
	strDetailWhen:        {En: "Date and time", Fr: "Date et heure"},
	strDetailDuration:    {En: "Duration", Fr: "Durée"},
	strDetailSecurity:    {En: "Media", Fr: "Média"},
	strNoDuration:        {En: "No duration", Fr: "Aucune durée"},
	strBack:              {En: "Back to history", Fr: "Retour à l’historique"},
	strShortcutSearch:    {En: "Search the history", Fr: "Rechercher dans l’historique"},
	strShortcutDelete:    {En: "Delete the selected call", Fr: "Supprimer l’appel sélectionné"},
	strShortcutCopy:      {En: "Copy the number of the selected call", Fr: "Copier le numéro de l’appel sélectionné"},
	strCallBackDisabled:  {En: "This call cannot be called back.", Fr: "Cet appel ne peut pas être rappelé."},
	strLoadingMore:       {En: "Loading older calls…", Fr: "Chargement des appels plus anciens…"},
	strShownOf:           {En: "{shown} of {total} calls shown", Fr: "{shown} sur {total} appels affichés"},
	strDatabaseOff:       {En: "Call history is off because the database could not be opened: {reason}", Fr: "L’historique des appels est désactivé, car la base de données n’a pas pu être ouverte\u00a0: {reason}"},
	strDetailRecording:   {En: "Recording", Fr: "Enregistrement"},
	strRecordingPlay:     {En: "Play", Fr: "Lire"},
	strRecordingReveal:   {En: "Show in folder", Fr: "Afficher dans le dossier"},
	strRecordingMissing:  {En: "Recording file is no longer on disk.", Fr: "Le fichier d’enregistrement n’est plus sur le disque."},
	strRecordingFailed:   {En: "Recording failed.", Fr: "L’enregistrement a échoué."},
	strOpenKeypad:        {En: "Open Keypad", Fr: "Ouvrir le clavier"},
}

// tr is the text of k in the language of loc, with {name} placeholders replaced by args.
func tr(loc i18n.Localizer, k str, args ...i18n.Arg) string {
	if k < 0 || k >= numStrings {
		return "?"
	}
	return uistr.Lookup(loc, table[k], args...)
}

// Table lists the table for the report and for the completeness test: the English and French texts of every key.
func Table() [][2]string { return uistr.SliceTable(table[:]) }
