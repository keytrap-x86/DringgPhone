//go:build windows

package instance

import (
	"strconv"

	"golang.org/x/sys/windows"
)

// currentSessionID is the terminal-services session of this process (ProcessIdToSessionId); "" when the call fails (the
// endpoint then uses session "0": both launches fail alike, never differently).
func currentSessionID() string {
	var id uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id); err != nil {
		return ""
	}
	return strconv.FormatUint(uint64(id), 10)
}
