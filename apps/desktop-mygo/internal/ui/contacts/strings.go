package contacts

import (
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/i18n"
)

// str is a text of this package that internal/core/i18n has no key for yet (a local table with French and English, the shape
// of internal/ui/strings_todo.go). Each is a candidate for the catalogue; the list is in the report of the lot.
type str int

const (
	strSelectContact str = iota
	strBack
	strRequiredMark
	strRequired
	strFormAddTitle
	strFormEditTitle
	strKeepEditing
	strDiscardTitle
	strDiscardBody
	strDiscard
	strSaveDisabledName
	strFixFields
	strEmail
	strNotes
	strClearSearch
	strShortcutSearch
	strShortcutNew
	strShortcutDelete
	strShortcutCopy
	strKeyCapDelete
	strImportTitle
	strExportTitle
	strCsvFilter
	strCopyNotice
	strRetryTitle
	numStrings
)

type entry struct{ en, fr string }

var table = [numStrings]entry{
	strSelectContact:    {"Select a contact to see the details", "Choisissez un contact pour voir ses détails"},
	strBack:             {"Back to contacts", "Retour aux contacts"},
	strRequiredMark:     {"{label} *", "{label} *"},
	strRequired:         {"required", "obligatoire"},
	strFormAddTitle:     {"New contact", "Nouveau contact"},
	strFormEditTitle:    {"Edit contact", "Modifier le contact"},
	strKeepEditing:      {"Keep editing", "Continuer la modification"},
	strDiscardTitle:     {"Discard your changes?", "Abandonner vos modifications ?"},
	strDiscardBody:      {"The changes made to this contact have not been saved.", "Les modifications de ce contact n’ont pas été enregistrées."},
	strDiscard:          {"Discard changes", "Abandonner les modifications"},
	strSaveDisabledName: {"Enter a name and a number or address to save.", "Saisissez un nom et un numéro ou une adresse pour enregistrer."},
	strFixFields:        {"Correct the highlighted fields to save.", "Corrigez les champs signalés pour enregistrer."},
	strEmail:            {"Email", "E-mail"},
	strNotes:            {"Notes", "Notes"},
	strClearSearch:      {"Clear search", "Effacer la recherche"},
	strShortcutSearch:   {"Search the contacts", "Rechercher dans les contacts"},
	strShortcutNew:      {"Add a contact", "Ajouter un contact"},
	strShortcutDelete:   {"Delete the selected contact", "Supprimer le contact sélectionné"},
	strShortcutCopy:     {"Copy the number of the selected contact", "Copier le numéro du contact sélectionné"},
	strKeyCapDelete:     {"Delete", "Suppr"},
	strImportTitle:      {"Import contacts", "Importer des contacts"},
	strExportTitle:      {"Export contacts", "Exporter des contacts"},
	strCsvFilter:        {"CSV files", "Fichiers CSV"},
	strCopyNotice:       {"Number copied", "Numéro copié"},
	strRetryTitle:       {"The contacts could not be loaded.", "Les contacts n’ont pas pu être chargés."},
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

// RequiredName returns the accessible name of a required contact field in the language of loc.
func RequiredName(loc i18n.Localizer, label string) string {
	return label + ", " + tr(loc, strRequired)
}

// Table lists the table for the report and for the completeness test: the English and French texts of every key.
func Table() [][2]string {
	out := make([][2]string, 0, numStrings)
	for _, e := range table {
		out = append(out, [2]string{e.en, e.fr})
	}
	return out
}
