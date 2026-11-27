package shell_test

import (
	"errors"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

type heldCallCore struct {
	shell.Core
	callbacks []func(domain.CallID, error)
	accounts  []domain.Option[domain.UUID]
}

func (c *heldCallCore) PlaceCall(_ string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	c.callbacks = append(c.callbacks, done)
	c.accounts = append(c.accounts, account)
}

// Rejections use the callback exactly as Rust call_destination does. A duplicated old completion must not release a newer request.
// History's PlaceCall remains independent and preserves its explicit account while a Dial request is queued.
// Parity rows: UI-085, UI-156.
func TestSharedDialPlacementCallbackAndIndependentHistory(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			f := uitest.NewFake(t, lang)
			core := &heldCallCore{Core: f}
			w := shell.New(shell.Deps{Core: core})
			selected := domain.Some(domain.UUIDFromUint64(12))
			historyAccount := domain.Some(domain.UUIDFromUint64(24))
			completed := 0
			w.PlaceDialCall("602", selected, func(domain.CallID, error) { completed++ })
			var refused error
			w.PlaceDialCall("710", domain.None[domain.UUID](), func(_ domain.CallID, err error) { refused = err })
			if p, ok := intents.Presentable(refused); !ok || p.Detail != f.Localizer().T(i18n.CallCalling) || p.Title != domain.FailedTitle(f.Localizer(), i18n.ActionPlaceCall) {
				t.Fatalf("localized callback refusal: %+v, %v", p, refused)
			}
			w.PlaceCall("999", historyAccount, nil)
			if len(core.callbacks) != 2 || core.accounts[0] != selected || core.accounts[1] != historyAccount {
				t.Fatalf("History routing changed or a duplicate reached the core: %v", core.accounts)
			}
			core.callbacks[0](0, errors.New("a failed call"))
			if w.DialCallPlacing() || completed != 1 {
				t.Fatalf("failure did not finish: busy %v, completions %d", w.DialCallPlacing(), completed)
			}
			w.PlaceDialCall("603", selected, func(domain.CallID, error) { completed++ })
			core.callbacks[0](1, nil) // duplicated old callback, after another request began
			if !w.DialCallPlacing() || completed != 1 {
				t.Fatal("a stale completion released the new request")
			}
			core.callbacks[2](2, nil)
			if w.DialCallPlacing() || completed != 2 {
				t.Fatal("the current request did not complete")
			}
		})
	}
}
