package i18n

import (
	"fmt"
	"regexp"
)

// Params fills {name} placeholders. Values are formatted with fmt's %v.
type Params map[string]any

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

// Interpolate replaces every {name} of text with the matching entry of params.
// Unknown placeholders stay as written. It is the helper a catalogue calls to
// finish a Translator result; $ and \ in values are kept intact.
func Interpolate(text string, params Params) string {
	if len(params) == 0 {
		return text
	}
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := params[name]
		if !ok {
			return m
		}
		return format(v)
	})
}

func format(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
