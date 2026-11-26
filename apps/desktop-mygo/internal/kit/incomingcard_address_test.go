package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

// A phone number is never cut in the middle of its digits, however it is written: bare, tel:, or the numeric user part of a SIP
// URI ("sip:0612345678@host": the number is kept whole and the host is what gets cut).
func TestSplitAddressTable(t *testing.T) {
	for _, tc := range []struct {
		addr       string
		kind       addressKind
		keep, rest string
	}{
		{"+33 6 12 34 56 78", addrNumber, "+33 6 12 34 56 78", ""},
		{"0612345678", addrNumber, "0612345678", ""},
		{"(02) 555-0100", addrNumber, "(02) 555-0100", ""},
		{"*21#", addrNumber, "*21#", ""},
		{"tel:+33612345678", addrNumber, "tel:+33612345678", ""},
		{"TEL:+33612345678", addrNumber, "TEL:+33612345678", ""},
		{"tel:+33612345678;phone-context=example.org", addrNumber, "tel:+33612345678;phone-context=example.org", ""},
		{"sip:0612345678@host", addrNumberAtHost, "sip:0612345678", "@host"},
		{"sips:0612345678@host", addrNumberAtHost, "sips:0612345678", "@host"},
		{"SIP:+33 6 12 34 56 78@host.example", addrNumberAtHost, "SIP:+33 6 12 34 56 78", "@host.example"},
		{"sip:0612345678@host:5061", addrNumberAtHost, "sip:0612345678", "@host:5061"},
		{"sip:0612345678@host;transport=tls", addrNumberAtHost, "sip:0612345678", "@host;transport=tls"},
		{"sips:0612345678@host:5061;transport=tls", addrNumberAtHost, "sips:0612345678", "@host:5061;transport=tls"},
		{"sip:0612345678;user=phone@host", addrNumberAtHost, "sip:0612345678", ";user=phone@host"},
		{"sip:0612345678@exämple.org", addrNumberAtHost, "sip:0612345678", "@exämple.org"},
		{"sip:0612345678@例え.jp", addrNumberAtHost, "sip:0612345678", "@例え.jp"},
		{"sip:602@pbx", addrNumberAtHost, "sip:602", "@pbx"},
		{"sip:bob@example.org", addrSIP, "sip:bob@example.org", ""},
		{"sip:bob2@example.org", addrSIP, "sip:bob2@example.org", ""},
		{"sip:anne-sophie@serveur.exemple.org;transport=tls", addrSIP, "sip:anne-sophie@serveur.exemple.org;transport=tls", ""},
		{"bob@example.org", addrSIP, "bob@example.org", ""},
		{"alice", addrSIP, "alice", ""},
		{"", addrSIP, "", ""},
		{"+++", addrSIP, "+++", ""},
	} {
		kind, keep, rest := splitAddress(tc.addr)
		if kind != tc.kind || keep != tc.keep || rest != tc.rest {
			t.Errorf("splitAddress(%q) = %d, %q, %q; want %d, %q, %q", tc.addr, kind, keep, rest, tc.kind, tc.keep, tc.rest)
		}
	}
}

// Rendered: in the banner and the popup at 320, the number of "sip:<number>@<long host>" and a tel: URI are drawn whole.
func TestIncomingNumberIsNeverCutInTheBannerOrPopup(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingBanner, IncomingPopup} {
		for _, dark := range []bool{false, true} {
			for _, addr := range []string{"sip:0612345678@serveur-telephonie.entreprise-exemple.org:5061;transport=tls", "tel:+33612345678"} {
				w, h := 320, 140
				if v == IncomingPopup {
					h = int(tokens.IncomingPopupHeight)
				}
				tt, res := incomingView(t, v, "Anne-Sophie", addr, w, h, dark)
				kittest.Settle(tt)
				_, keep, _ := splitAddress(addr)
				want := keep
				if k, _, _ := splitAddress(addr); k == addrNumber {
					want = addr
				}
				txt, ok := tt.Find(want)
				if !ok {
					t.Fatalf("variant %d: the number %q is not drawn", v, want)
				}
				if nat := labelWidthOf(t, want, tokens.CallerNumber); txt.W < nat-0.5 {
					t.Errorf("variant %d dark=%v %q: the number is %.1f wide, its text takes %.1f: it was cut", v, dark, addr, txt.W, nat)
				}
				if txt.X+txt.W > res.Rect.X+res.Rect.W {
					t.Errorf("variant %d: %q overflows the card", v, want)
				}
				var _ ui.Rect
			}
		}
	}
}

func labelWidthOf(t *testing.T, s string, style tokens.TextStyle) float32 {
	t.Helper()
	var w float32
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { w = Text(c, s, style).SingleLine().Bounds().W })
	}, kittest.Options{W: 900, H: 100})
	kittest.Settle(tt)
	return w
}
