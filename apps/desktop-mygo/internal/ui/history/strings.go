package history

import (
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/i18n"
)

// str is a text of this package that internal/core/i18n has no key for yet (a local table with French and English, the shape
// of internal/ui/strings_todo.go). Each is a candidate for the catalogue; the list is in the report of the lot.
type str int

const (
	strSearchLabel str = iota
	strSearchPlaceholder
	strClearSearch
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
	strKeyCapDelete
	strCallBackDisabled
	strLoadingMore
	strShownOf
	strDatabaseOff
	strDetailRecording
	strRecordingPlay
	strRecordingReveal
	strRecordingMissing
	strRecordingFailed
	numStrings
)

type entry struct{ en, fr string }

var table = [numStrings]entry{
	strSearchLabel:       {"Search history", "Rechercher dans l’historique"},
	strSearchPlaceholder: {"Search name or number", "Rechercher un nom ou un numéro"},
	strClearSearch:       {"Clear search", "Effacer la recherche"},
	strFilterLabel:       {"Filter calls", "Filtrer les appels"},
	strFilterAll:         {"All", "Tous"},
	strFilterMissed:      {"Missed", "Manqués"},
	strGroupToday:        {"Today", "Aujourd’hui"},
	strGroupYesterday:    {"Yesterday", "Hier"},
	strGroupUnknown:      {"Unknown date", "Date inconnue"},
	strSelectCall:        {"Select a call to see its details", "Choisissez un appel pour voir ses détails"},
	strNoMatches:         {"No calls match your search.", "Aucun appel ne correspond à votre recherche."},
	strNoMissed:          {"No missed calls.", "Aucun appel manqué."},
	strDetailAddress:     {"Address", "Adresse"},
	strDetailAccount:     {"Account", "Compte"},
	strDetailWhen:        {"Date and time", "Date et heure"},
	strDetailDuration:    {"Duration", "Durée"},
	strDetailSecurity:    {"Media", "Média"},
	strNoDuration:        {"No duration", "Aucune durée"},
	strBack:              {"Back to history", "Retour à l’historique"},
	strShortcutSearch:    {"Search the history", "Rechercher dans l’historique"},
	strShortcutDelete:    {"Delete the selected call", "Supprimer l’appel sélectionné"},
	strShortcutCopy:      {"Copy the number of the selected call", "Copier le numéro de l’appel sélectionné"},
	strKeyCapDelete:      {"Delete", "Suppr"},
	strCallBackDisabled:  {"This call cannot be called back.", "Cet appel ne peut pas être rappelé."},
	strLoadingMore:       {"Loading older calls…", "Chargement des appels plus anciens…"},
	strShownOf:           {"{shown} of {total} calls shown", "{shown} sur {total} appels affichés"},
	strDatabaseOff:       {"Call history is off because the database could not be opened: {reason}", "L’historique des appels est désactivé, car la base de données n’a pas pu être ouverte\u00a0: {reason}"},
	strDetailRecording:   {"Recording", "Enregistrement"},
	strRecordingPlay:     {"Play", "Lire"},
	strRecordingReveal:   {"Show in folder", "Afficher dans le dossier"},
	strRecordingMissing:  {"Recording file is no longer on disk.", "Le fichier d’enregistrement n’est plus sur le disque."},
	strRecordingFailed:   {"Recording failed.", "L’enregistrement a échoué."},
}

func isFrench(loc i18n.Localizer) bool {
	return strings.HasPrefix(strings.ToLower(loc.Language().Code), "fr")
}

// tr is the text of k in the language of loc, with {name} placeholders replaced by args.
func tr(loc i18n.Localizer, k str, args ...i18n.Arg) string {
	if k < 0 || k >= numStrings {
		return "?"
	}
	e := table[k]
	s := e.en
	if isFrench(loc) {
		s = e.fr
	}
	if len(args) == 0 {
		return s
	}
	pairs := make([]string, 0, len(args)*2)
	for _, a := range args {
		v := ""
		switch x := a.Value.(type) {
		case string:
			v = x
		case int:
			v = strconv.Itoa(x)
		}
		pairs = append(pairs, "{"+a.Key+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Table lists the table for the report and for the completeness test: the English and French texts of every key.
func Table() [][2]string {
	out := make([][2]string, 0, numStrings)
	for _, e := range table {
		out = append(out, [2]string{e.en, e.fr})
	}
	return out
}
