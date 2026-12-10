package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestRequiredAccessLabel(t *testing.T) {
	if got := RequiredAccessLabel("Name", "required"); got != "Name, required" {
		t.Fatalf("got %q, want %q", got, "Name, required")
	}
	if got := RequiredAccessLabel("Nom", "obligatoire"); got != "Nom, obligatoire" {
		t.Fatalf("got %q, want %q", got, "Nom, obligatoire")
	}
	if got := RequiredAccessLabel("Notes", ""); got != "Notes" {
		t.Fatalf("got %q, want %q", got, "Notes")
	}
}

func TestFormFieldLinksErrorMessageAndRequiredName(t *testing.T) {
	val := ""
	errMsg := "Enter a valid name."
	afterCalled := false
	tt := stretchView(t, kittest.Options{W: 400, H: 240}, func(c *ui.Context, env theme.Env) {
		FormField(c, FormFieldProps{
			Key:          "name",
			Label:        "Name",
			Required:     true,
			RequiredText: "required",
			Error:        errMsg,
			Control: func(accessLabel string, invalid bool) ui.Element {
				return Input(c, InputProps{Key: "in", Value: &val, AccessLabel: accessLabel, Invalid: invalid})
			},
			AfterError: func() {
				afterCalled = true
				Text(c, "Recovery action", tokens.FieldHelp)
			},
		})
	})

	fld, ok := tt.AccessByRole(ui.RoleTextField, "Name, required")
	if !ok {
		t.Fatalf("required field not found with required accessible name: %v", tt.Texts())
	}
	if !fld.Invalid {
		t.Fatalf("field is not marked invalid: %+v", fld)
	}
	if !slices.Contains(fld.ErrorMessage, errMsg) {
		t.Fatalf("field ErrorMessage = %v, want %q", fld.ErrorMessage, errMsg)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlert, errMsg); !ok {
		t.Fatalf("error alert %q not found", errMsg)
	}
	if !afterCalled || !tt.HasText("Recovery action") {
		t.Fatalf("AfterError content not rendered")
	}

	// Clearing the error clears Invalid and ErrorMessage.
	errMsg = ""
	afterCalled = false
	kittest.Settle(tt)
	fld, ok = tt.AccessByRole(ui.RoleTextField, "Name, required")
	if !ok {
		t.Fatalf("field disappeared after clearing error")
	}
	if fld.Invalid || len(fld.ErrorMessage) > 0 {
		t.Fatalf("cleared field still invalid=%v err=%v", fld.Invalid, fld.ErrorMessage)
	}
	if afterCalled {
		t.Fatalf("AfterError ran when Error was empty")
	}
}
