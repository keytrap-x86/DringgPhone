package contacts

import (
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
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
	strShortcutSearch
	strShortcutNew
	strShortcutDelete
	strShortcutCopy
	strImportTitle
	strExportTitle
	strCsvFilter
	strCopyNotice
	strRetryTitle
	numStrings
)

var table = [numStrings]uistr.Entry{
	strSelectContact:    {En: "Select a contact to see the details", Fr: "Choisissez un contact pour voir ses détails"},
	strBack:             {En: "Back to contacts", Fr: "Retour aux contacts"},
	strRequiredMark:     {En: "{label} *", Fr: "{label} *"},
	strRequired:         {En: "required", Fr: "obligatoire"},
	strFormAddTitle:     {En: "New contact", Fr: "Nouveau contact"},
	strFormEditTitle:    {En: "Edit contact", Fr: "Modifier le contact"},
	strKeepEditing:      {En: "Keep editing", Fr: "Continuer la modification"},
	strDiscardTitle:     {En: "Discard your changes?", Fr: "Abandonner vos modifications ?"},
	strDiscardBody:      {En: "The changes made to this contact have not been saved.", Fr: "Les modifications de ce contact n’ont pas été enregistrées."},
	strDiscard:          {En: "Discard changes", Fr: "Abandonner les modifications"},
	strSaveDisabledName: {En: "Enter a name and a number or address to save.", Fr: "Saisissez un nom et un numéro ou une adresse pour enregistrer."},
	strFixFields:        {En: "Correct the highlighted fields to save.", Fr: "Corrigez les champs signalés pour enregistrer."},
	strEmail:            {En: "Email", Fr: "E-mail"},
	strNotes:            {En: "Notes", Fr: "Notes"},
	strShortcutSearch:   {En: "Search the contacts", Fr: "Rechercher dans les contacts"},
	strShortcutNew:      {En: "Add a contact", Fr: "Ajouter un contact"},
	strShortcutDelete:   {En: "Delete the selected contact", Fr: "Supprimer le contact sélectionné"},
	strShortcutCopy:     {En: "Copy the number of the selected contact", Fr: "Copier le numéro du contact sélectionné"},
	strImportTitle:      {En: "Import contacts", Fr: "Importer des contacts"},
	strExportTitle:      {En: "Export contacts", Fr: "Exporter des contacts"},
	strCsvFilter:        {En: "CSV files", Fr: "Fichiers CSV"},
	strCopyNotice:       {En: "Number copied", Fr: "Numéro copié"},
	strRetryTitle:       {En: "The contacts could not be loaded.", Fr: "Les contacts n’ont pas pu être chargés."},
}

// tr is the text of k in the language of loc, with {name} placeholders replaced by args.
func tr(loc i18n.Localizer, k str, args ...i18n.Arg) string {
	if k < 0 || k >= numStrings {
		return "?"
	}
	return uistr.Lookup(loc, table[k], args...)
}

// RequiredName returns the accessible name of a required contact field in the language of loc.
func RequiredName(loc i18n.Localizer, label string) string {
	return label + ", " + tr(loc, strRequired)
}

// Table lists the table for the report and for the completeness test: the English and French texts of every key.
func Table() [][2]string { return uistr.SliceTable(table[:]) }
