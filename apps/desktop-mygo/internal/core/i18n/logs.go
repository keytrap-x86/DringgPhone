package i18n

// The title of Settings > Logs. It is not part of Msg: Msg mirrors the Rust catalogue one to one
// (TestTablesAreCompleteAndConsistent pins its size), and the journal exists in this app only.

// SettingsCallingAudioTitle is "Calling & Audio" / "Appels et audio".
func SettingsCallingAudioTitle(lang *Language) string {
	if lang != nil && lang.Code == "fr" {
		return "Appels et audio"
	}
	return "Calling & Audio"
}

// SettingsLogsTitle is "Diagnostics & About" / "Diagnostic et à propos".
func SettingsLogsTitle(lang *Language) string {
	if lang != nil && lang.Code == "fr" {
		return "Diagnostic et à propos"
	}
	return "Diagnostics & About"
}
