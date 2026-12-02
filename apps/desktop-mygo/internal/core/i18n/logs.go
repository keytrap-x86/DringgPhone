package i18n

// The title of Settings > Logs. It is not part of Msg: Msg mirrors the Rust catalogue one to one
// (TestTablesAreCompleteAndConsistent pins its size), and the journal exists in this app only.

// SettingsLogsTitle is "Logs" / "Journal".
func SettingsLogsTitle(lang *Language) string {
	if lang != nil && lang.Code == "fr" {
		return "Journal"
	}
	return "Logs"
}
