package calls

import (
	"strconv"

	"dringgphone/desktop/internal/core/domain"
)

// hangUpProbe uses only the numeric call identity, never remote-party text.
func hangUpProbe(id domain.CallID) string {
	return "hang-up-" + strconv.FormatUint(uint64(id), 10)
}
