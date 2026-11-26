package i18n

// Platform wording. The tables of table_en.go and table_fr.go are the port of the Rust catalogue (a parity test holds their size and
// their texts), and they speak of the "tray" / « zone de notification », the word of Windows and Linux. macOS has no tray: the same
// icon lives in the menu bar. The variants below are DOCUMENTED ADDITIONS, not replacements: a message of this table is shown instead
// of the catalogue's only where the caller asks for the macOS wording (TOn, TrOn), so the catalogue keeps its Rust texts byte for byte
// and Windows and Linux are unchanged. The presentation layer picks the platform in one place (the kit.OS its services report).

// Platform is the operating system the wording is for. It is a string so that kit.OS values convert to it.
type Platform string

// PlatformMacOS is the platform whose wording differs (kit.Darwin).
const PlatformMacOS Platform = "darwin"

// macVariants holds, per language code, the messages that read differently on macOS.
var macVariants = map[string]map[Msg]string{
	"en": {
		Tray:                 "Menu bar",
		ShowTrayIcon:         "Show menu bar icon",
		KeepRunningInTray:    "Keep running in the menu bar when the window is closed",
		NoTrayIconQuits:      "Without the menu bar icon, closing the window quits Dringg Phone.",
		AutostartCaption:     "Starts in the menu bar, without a window, when a menu bar icon is available.",
		OsIntegrationOff:     "Turned off for this run (--no-os-integration): no menu bar icon, notifications, start at login or call-link handling.",
		TrayUnavailable:      "No menu bar icon is available ({why}), so closing the window quits Dringg Phone.",
		TrayNoHost:           "the menu bar icon could not be created",
		TrayUnavailableGnome: "No menu bar icon is available ({why}), so closing the window quits Dringg Phone.", // GNOME is a Linux desktop: never shown on macOS
	},
	"fr": {
		Tray:                 "Barre des menus",
		ShowTrayIcon:         "Afficher l’icône dans la barre des menus",
		KeepRunningInTray:    "Continuer à s’exécuter dans la barre des menus à la fermeture de la fenêtre",
		NoTrayIconQuits:      "Sans l’icône de la barre des menus, fermer la fenêtre quitte Dringg Phone.",
		AutostartCaption:     "Démarre dans la barre des menus, sans fenêtre, lorsque son icône est disponible.",
		OsIntegrationOff:     "Désactivée pour cette exécution (--no-os-integration) : ni icône dans la barre des menus, ni notifications, ni démarrage à l’ouverture de session, ni gestion des liens d’appel.",
		TrayUnavailable:      "Aucune icône de la barre des menus n’est disponible ({why}) : fermer la fenêtre quitte donc Dringg Phone.",
		TrayNoHost:           "l’icône de la barre des menus n’a pas pu être créée",
		TrayUnavailableGnome: "Aucune icône de la barre des menus n’est disponible ({why}) : fermer la fenêtre quitte donc Dringg Phone.",
	},
}

// MacVariantMsgs lists the messages that have a macOS variant (for tests and for the parity-gap document).
func MacVariantMsgs() []Msg {
	var out []Msg
	for _, m := range AllMessages() {
		if _, ok := macVariants["en"][m]; ok {
			out = append(out, m)
		}
	}
	return out
}

// MacVariant is the macOS text of msg in the language of l, with named arguments substituted; ok is false when msg reads the same on
// macOS. A language without variants answers with the English one.
func (l Localizer) MacVariant(msg Msg, args ...Arg) (string, bool) {
	code := l.Language().Code
	table, ok := macVariants[code]
	if !ok {
		table = macVariants["en"]
	}
	s, ok := table[msg]
	if !ok {
		return "", false
	}
	return substitute(s, args), true
}

// TOn is T for a platform: the macOS wording where there is one, else the catalogue's.
func (l Localizer) TOn(p Platform, msg Msg) string { return l.TrOn(p, msg) }

// TrOn is Tr for a platform.
func (l Localizer) TrOn(p Platform, msg Msg, args ...Arg) string {
	if p == PlatformMacOS {
		if s, ok := l.MacVariant(msg, args...); ok {
			return s
		}
	}
	return l.Tr(msg, args...)
}
