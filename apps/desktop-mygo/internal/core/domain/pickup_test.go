package domain

import "testing"

func TestCheckPickupCode(t *testing.T) {
	for in, want := range map[string]struct {
		code string
		p    PickupProblem
	}{
		"":          {"", PickupNotConfigured},
		"   ":       {"", PickupNotConfigured},
		"**":        {"**", PickupOK},
		" *8# ":     {"*8#", PickupOK},
		"12345678":  {"12345678", PickupOK},
		"123456789": {"", PickupInvalid},
		"+8":        {"", PickupInvalid},
		"8 8":       {"", PickupInvalid},
		"a":         {"", PickupInvalid},
		"8{slot}":   {"", PickupInvalid},
	} {
		if code, p := CheckPickupCode(in); code != want.code || p != want.p {
			t.Errorf("%q: %q %v, want %q %v", in, code, p, want.code, want.p)
		}
	}
}

func TestPickupExtension(t *testing.T) {
	for in, want := range map[string]string{
		"1001":                              "1001",
		"1001@pbx.example.org":              "1001",
		"sip:1001@pbx.example.org":          "1001",
		"SIPS:1001@pbx.example.org":         "1001",
		`Alice <sip:1001@x;user=phone>`:     "1001",
		"sip:1001;phone-context=x@h":        "1001",
		"tel:+33123456":                     "+33123456",
		"*55#":                              "*55#",
		"alice@pbx.example.org":             "",
		"sip:alice@pbx.example.org":         "",
		"sip:10 01@x":                       "",
		"":                                  "",
		"sip:@x":                            "",
		"Alice <sip:1001@x":                 "",
		"sip:10%2301@x":                     "",
		"123456789012345678901234567890123": "",
	} {
		got, ok := PickupExtension(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestPickupDialString(t *testing.T) {
	if got := PickupDialString("**", "1001", false); got != "**1001" {
		t.Error(got)
	}
	if got := PickupDialString("*8#", "+33", false); got != "*8#+33" {
		t.Error(got)
	}
	// a group pickup code is dialled alone: the extension never follows it
	if got := PickupDialString("*8", "2027", true); got != "*8" {
		t.Error(got)
	}
}
