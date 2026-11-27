package kit

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// gallery2 shows the components of kit lot 2 in representative states, in
// French with long names and addresses. It uses SplitView as its skeleton from
// the medium mode up; in the compact mode everything is one scrolling column
// above the bottom bar. TestPhone2GallerySnapshots writes the PNGs when
// DRINGGPHONE_SNAPSHOTS is set (look at them) and asserts what can be asserted
// without eyes.
type gallery2 struct {
	mode     LayoutMode
	navSel   int
	dial     string
	dialHL   int
	search   string
	segSel   int
	rowOpen  bool
	rl       RowListState
	transfer string
	flags    map[string]bool
	bounds   map[string]ui.Rect
	// events counts what the components reported (name -> times)
	events map[string]int
	// inline and popup say how the suggestions show (the compact layout inlines them).
	forceInline bool
}

func newGallery2() *gallery2 {
	return &gallery2{dial: "ali", dialHL: -1, flags: map[string]bool{}, bounds: map[string]ui.Rect{}, events: map[string]int{}}
}

const (
	longName = "Anne-Sophie de la Fontaine-Beauregard"
	longAddr = "sip:anne-sophie.de-la-fontaine-beauregard@sip.entreprise-exemple.fr"
)

func g2Status(tone CallTone, glyph StateGlyph, icon *ui.SVG, text string) CallStatus {
	return CallStatus{Tone: tone, Glyph: glyph, Icon: icon, Text: text}
}

func g2Actions(held, muted bool) (mute, hold, keypad, transfer, hang ActionProps) {
	mute = ActionProps{Label: "Couper le micro", ShortLabel: "Micro", Icon: muteIcon(muted), Toggle: true, On: muted, Hint: "Ctrl+Maj+M"}
	// The label swaps, so Hold is not a toggle: the name never contradicts a pressed state.
	hold = ActionProps{Label: "Mettre en attente", ShortLabel: "Attente", Icon: IconPause, On: held, OnTone: ToneHeld, Hint: "Ctrl+Maj+H"}
	if held {
		hold.Label, hold.ShortLabel = "Reprendre", "Reprendre"
		hold.Icon = IconPlay
	}
	keypad = ActionProps{Label: "Clavier", ShortLabel: "Clavier", AccessLabel: "Clavier pour Alice Martin", Icon: IconGrid3x3, Toggle: true, Hint: "Ctrl+Maj+K"}
	transfer = ActionProps{Label: "Transférer…", ShortLabel: "Transférer", Icon: IconArrowRightLeft, Hint: "Ctrl+Maj+T"}
	hang = ActionProps{Label: "Raccrocher", AccessLabel: "Raccrocher l'appel avec Alice Martin", Hint: "Ctrl+D"}
	return
}

func (g *gallery2) card(c *ui.Context, key string, w float32, name, addr string, st CallStatus, dur string, held, ended bool, notice *CallNotice, sec SecurityKind) {
	secLabel := "Chiffré (SRTP)"
	if sec == SecurityPlain {
		secLabel = "Non chiffré"
	}
	mute, hold, keypad, transfer, hang := g2Actions(held, false)
	r := CallCard(c, CallCardProps{Key: key, Name: name, Address: addr, Caption: "Vers Bureau . G.711", AccessLabel: name + ", " + st.Text, Status: st,
		Duration: dur, DurationLabel: "Durée " + dur, Security: sec, SecurityLabel: secLabel, Held: held, Ended: ended, Notice: notice,
		Mute: mute, Hold: hold, Keypad: keypad, Transfer: transfer, HangUp: hang,
		Dismiss: ActionProps{Label: "Fermer", AccessLabel: "Fermer"}, Width: w})
	g.bounds["card-"+key] = r.Rect
	if r.HangUp {
		g.events["hangup"]++
	}
}

func (g *gallery2) section(c *ui.Context, env theme.Env, title string, body func()) {
	ui.Column(c.Key("sec-" + title)).Gap(8).AlignSelf(ui.Stretch).Shrink(0).MinWidth(0).Children(func() {
		Text(c, title, tokens.MenuHeading).TextColor(env.P.TextMuted).SingleLine()
		body()
	})
}

func (g *gallery2) incomingBanner(c *ui.Context, w float32) {
	r := IncomingCallCard(c, IncomingCallProps{Key: "banner", Variant: IncomingBanner, Label: "Appel entrant", Name: "Bob Durand-Lefèvre", Address: "+33 4 56 78 90 12", Account: "sur Maison",
		AccessLabel: "Appel entrant de Bob Durand-Lefèvre, sur Maison", AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à Bob Durand-Lefèvre",
		DeclineAccess: "Refuser l'appel de Bob Durand-Lefèvre", AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D", Width: w})
	g.bounds["banner"] = r.Rect
}

func (g *gallery2) incomingSurface(c *ui.Context, w float32) {
	r := IncomingCallCard(c, IncomingCallProps{Key: "surface", Variant: IncomingSurface, Label: "Appel entrant", Name: longName, Address: "+33 1 23 45 67 89", Account: "sur Bureau",
		AccessLabel: "Appel entrant", AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D", Width: w})
	g.bounds["surface"] = r.Rect
}

func (g *gallery2) calls(c *ui.Context, w float32) {
	rows := []struct {
		name   string
		st     CallStatus
		dur    string
		sel    bool
		p1     RowAction
		p2     RowAction
		notice *CallNotice
	}{
		{"Alice Martin", g2Status(ToneLive, GlyphStatic, IconPhoneCall, "Connecté"), "02:14", true, RowAction{Label: "Basculer", Icon: IconArrowRightLeft, AccessLabel: "Basculer vers Alice Martin", Disabled: true, Reason: "Appel déjà actif"}, RowAction{Icon: IconPhoneOff, AccessLabel: "Raccrocher Alice Martin", Kind: RowActionDanger}, nil},
		{longName, g2Status(ToneHeld, GlyphStatic, IconPause, "En attente"), "05:40", false, RowAction{Label: "Basculer", Icon: IconArrowRightLeft, AccessLabel: "Basculer vers " + longName}, RowAction{Icon: IconPhoneOff, AccessLabel: "Raccrocher " + longName, Kind: RowActionDanger}, nil},
		{"Carl Dupont", g2Status(ToneRinging, GlyphRinging, IconPhoneIncoming, "Appel entrant"), "", false, RowAction{Label: "Répondre", Icon: IconPhone, AccessLabel: "Répondre à Carl Dupont", Kind: RowActionSuccess}, RowAction{Icon: IconPhoneOff, AccessLabel: "Refuser Carl Dupont", Kind: RowActionDanger}, nil},
		{"+33 6 12 34 56 78", g2Status(ToneDanger, GlyphStatic, IconCircleAlert, "Échec : 486 Occupé"), "00:00", false, RowAction{Icon: IconX, AccessLabel: "Fermer"}, RowAction{}, &CallNotice{CallStatus: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Transfert échoué (486)"}, Dismissible: true, DismissLabel: "Fermer le message"}},
	}
	ui.Column(c.Key("calls")).AlignSelf(ui.Stretch).Gap(6).MinWidth(0).Children(func() {
		for i, r := range rows {
			res := CallRow(c, CallRowProps{Key: i, Name: r.name, AccessLabel: r.name + ", " + r.st.Text, Status: r.st, Duration: r.dur, DurationLabel: "Durée " + r.dur, Selected: r.sel,
				Actions: []RowAction{r.p1, r.p2}, Overflow: func(m *MenuBuilder) { m.Item(MenuItemProps{Label: "Transférer…"}) }, OverflowOpen: &g.rowOpen,
				OverflowLabel: "Plus d'actions", Width: w, Notice: r.notice})
			g.bounds[fmt.Sprint("row", i)] = res.Rect
		}
	})
}

func (g *gallery2) callBar(c *ui.Context, w float32) {
	r := CallBar(c, CallBarProps{Key: "bar", Name: longName, AccessLabel: "Appel en cours avec " + longName, Status: g2Status(ToneLive, GlyphStatic, IconPhoneCall, "Connecté"), Duration: "02:14", DurationLabel: "Durée 02:14",
		MuteLabel: "Couper le micro", HangUpLabel: "Raccrocher", MuteHint: "Ctrl+Maj+M", Count: 2, CountLabel: "2 appels", Width: w})
	g.bounds["callbar"] = r.Rect
}

func (g *gallery2) dialSection(c *ui.Context, w float32, inline bool) {
	r := DialField(c, DialFieldProps{Key: "dial", Value: &g.dial, Highlight: &g.dialHL, Placeholder: "Numéro, adresse SIP ou nom", AccessLabel: "Numéro, adresse SIP ou nom",
		BackspaceLabel: "Effacer le dernier caractère", CallLabel: "Appeler « " + g.dial + " »", CallHint: "Entrée", ListLabel: "Suggestions", Width: w, Inline: inline,
		Suggestions: []Suggestion{
			{Group: "Contacts", Name: "Alice Martin", Address: "602", Status: StatusAvailable, AccessLabel: "Alice Martin, 602, Disponible"},
			{Group: "Contacts", Name: longName, Address: longAddr, Status: StatusBusy},
			{Group: "Récents", Name: "Alina Roy", Address: "+33 1 23 45 67 89", Hint: "09:12", Status: StatusOffline},
			{Group: "Récents", Name: "Alice B.", Address: "sip:ab@x.org", Hint: "Hier"},
		}})
	g.bounds["dialfield"] = r.FieldRect
	if r.ListRect.W > 0 {
		g.bounds["dialsuggest"] = r.ListRect
	}
}

// dialVariants shows the field empty, with a number (Geist Mono) and with a name (Geist).
func (g *gallery2) dialVariants(c *ui.Context, env theme.Env, w float32) {
	g.section(c, env, "DialField (vide, numéro, nom)", func() {
		for i, v := range []string{"", "+33 1 23 45 67 89", "Anne-Sophie de la Fontaine"} {
			r := DialField(c, DialFieldProps{Key: fmt.Sprint("dv", i), Value: ptr(v), Placeholder: "Numéro, adresse SIP ou nom", AccessLabel: "Numéro, adresse SIP ou nom",
				BackspaceLabel: "Effacer le dernier caractère", Width: w})
			g.bounds[fmt.Sprint("dialvariant", i)] = r.FieldRect
		}
	})
}

func (g *gallery2) shortcuts(c *ui.Context, env theme.Env, w float32) {
	g.section(c, env, "ShortcutSheet", func() {
		ui.Column(c.Key("sheet")).AlignSelf(ui.Stretch).Padding(tokens.CallCardPad).Radius(tokens.Radius).Border(tokens.BorderWidth, env.P.Border).Children(func() {
			ShortcutSheet(c, ShortcutSheetProps{NewLabel: "Nouveau", Groups: []ShortcutGroup{
				{Title: "Appels", Items: []Shortcut{
					{Keys: []string{"Ctrl", "Entrée"}, Label: "Répondre à l'appel entrant", New: true},
					{Keys: []string{"Ctrl", "D"}, Label: "Refuser ou raccrocher", New: true},
					{Keys: []string{"Ctrl", "Maj", "M"}, Label: "Couper ou réactiver le micro", New: true},
					{Keys: []string{"Ctrl", "Maj", "T"}, Label: "Transférer l'appel…", New: true}}},
				{Title: "Navigation", Items: []Shortcut{
					{Keys: []string{"Ctrl", "L"}, Label: "Nouvel appel : aller au champ de composition"},
					{Keys: []string{"Ctrl", "1"}, Label: "Clavier"},
					{Keys: []string{"Échap"}, Label: "Fermer la couche du dessus"}}},
			}})
		})
	})
}

func (g *gallery2) lists(c *ui.Context, env theme.Env, w float32) {
	g.section(c, env, "SearchField", func() {
		SearchField(c, SearchFieldProps{Key: "search", Value: &g.search, Placeholder: "Rechercher dans l'historique", AccessLabel: "Rechercher dans l'historique", ClearLabel: "Effacer la recherche", Shortcut: "Ctrl+F"})
		SearchField(c, SearchFieldProps{Key: "search2", Value: ptr("Dupont"), Placeholder: "Rechercher", AccessLabel: "Rechercher un contact", ClearLabel: "Effacer la recherche"})
	})
	g.section(c, env, "HistoryRow", func() {
		ui.Column(c.Key("hist")).AlignSelf(ui.Stretch).Children(func() {
			HistoryRow(c, HistoryRowProps{Key: 0, Direction: DirIncoming, Name: "Alice Martin", Detail: "Bureau . 02:14", Time: "14:02", Secure: true, SecureLabel: "Chiffré", CanCallBack: true, CallBackLabel: "Rappeler Alice Martin"})
			HistoryRow(c, HistoryRowProps{Key: 1, Direction: DirMissed, DirectionLabel: "Manqué", Name: longName, Detail: "Maison", Time: "09:12", CanCallBack: true, CallBackLabel: "Rappeler", Divider: true, Selected: true})
			HistoryRow(c, HistoryRowProps{Key: 2, Direction: DirOutgoing, Name: "+33 1 23 45 67 89", Detail: "Bureau . Non connecté (486 Occupé)", Time: "Hier", CanCallBack: true, CallBackLabel: "Rappeler", Divider: true})
		})
	})
	g.section(c, env, "RowList (un seul arrêt de tabulation)", func() {
		hist := []struct {
			name, label string
			dir         HistoryDirection
		}{{"Alice Martin", "", DirIncoming}, {longName, "Manqué", DirMissed}, {"+33 1 23 45 67 89", "Sans réponse", DirNotAnswered}, {"Bob Durand", "", DirOutgoing}}
		ui.Column(c.Key("rl")).AlignSelf(ui.Stretch).Height(236).Border(tokens.BorderWidth, env.P.Border).Radius(tokens.Radius).Children(func() {
			RowList(c, RowListProps{State: &g.rl, Count: len(hist), ListLabel: "Historique des appels",
				Key: func(i int) any { return i }, Label: func(i int) string { return hist[i].name },
				Row: func(r RowListRow) {
					h := hist[r.Index]
					HistoryRow(c, HistoryRowProps{Key: r.Index, Direction: h.dir, DirectionLabel: h.label, Name: h.name, Address: "sip:alice@exemple.fr", Detail: "Bureau . 02:14", Time: "14:02",
						CanCallBack: true, CallBackLabel: "Rappeler " + h.name, Divider: r.Index > 0, List: &r})
				}})
		})
	})
	g.section(c, env, "CopyButton", func() {
		ui.Row(c.Key("copy")).AlignItems(ui.Center).Gap(8).Children(func() {
			Text(c, "sip:alice.martin@exemple.fr", tokens.CallerNumber).SingleLine().Shrink(1).MinWidth(0)
			CopyButton(c, CopyButtonProps{Key: "cp", Label: "Copier l'adresse", CopiedLabel: "Adresse copiée"})
		})
	})
	g.section(c, env, "ContactRow", func() {
		ui.Column(c.Key("contacts")).AlignSelf(ui.Stretch).Children(func() {
			ContactRow(c, ContactRowProps{Key: 0, Name: "Alice Martin", Address: "602", Status: StatusAvailable, StatusLabel: "Disponible", CanCall: true, CallLabel: "Appeler Alice Martin"})
			ContactRow(c, ContactRowProps{Key: 1, Name: longName, Address: longAddr, Status: StatusBusy, StatusLabel: "Occupé", CanCall: true, CallLabel: "Appeler", Divider: true})
			ContactRow(c, ContactRowProps{Key: 2, Name: "Alina Roy", Address: "710", Status: StatusAway, StatusLabel: "Absent", CanCall: true, CallLabel: "Appeler", Divider: true, Reveal: true})
			ContactRow(c, ContactRowProps{Key: 3, Name: "Bob Durand", Address: "sip:b@x.org", Status: StatusOffline, StatusLabel: "Hors ligne", CanCall: true, CallLabel: "Appeler", Divider: true})
		})
	})
}

func ptr[T any](v T) *T { return &v }

func (g *gallery2) detail(c *ui.Context, env theme.Env, w float32) {
	g.section(c, env, "Appel entrant au-dessus d'un appel actif", func() {
		g.incomingBanner(c, w)
		g.card(c, "live", w, "Alice Martin", "sip:alice.martin@exemple.fr", g2Status(ToneLive, GlyphStatic, IconPhoneCall, "Connecté"), "02:14", false, false,
			&CallNotice{CallStatus: CallStatus{Tone: ToneRinging, Glyph: GlyphSpinner, Text: "Transfert en cours…"}}, SecurityEncrypted)
	})
	g.section(c, env, "CallBar", func() { g.callBar(c, w) })
	if w >= tokens.CallRowWideWidth {
		g.section(c, env, "CallRow (une ligne)", func() { g.calls(c, w) })
	}
	g.section(c, env, "Appel sortant, en attente, terminé", func() {
		g.card(c, "out", w, longName, longAddr, g2Status(ToneRinging, GlyphSpinner, nil, "Appel en cours…"), "00:03", false, false, nil, SecurityHidden)
		g.card(c, "held", w, "Carl Dupont", "710", g2Status(ToneHeld, GlyphStatic, IconPause, "En attente"), "05:40", true, false,
			&CallNotice{CallStatus: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Échec du transfert (603)"}, Dismissible: true, DismissLabel: "Fermer le message"}, SecurityPlain)
		g.card(c, "ended", w, "Bob Durand", "sip:b@x.org", g2Status(ToneEnded, GlyphStatic, IconPhoneOff, "Appel terminé"), "04:02", false, true, nil, SecurityHidden)
	})
	g.section(c, env, "IncomingCallCard (surface)", func() { g.incomingSurface(c, w) })
	g.section(c, env, "TransferPanel", func() {
		seg := 0
		TransferPanel(c, TransferPanelProps{Key: "transfer", Title: "Transférer Alice Martin", CloseLabel: "Fermer", CancelLabel: "Annuler", ConfirmLabel: "Appeler pour consulter", Width: w,
			ConfirmDisabled: true, DisabledReason: "Terminez d'abord la consultation", Error: "Saisissez un numéro ou une adresse SIP",
			Mode: func() {
				Segmented(c, SegmentedProps{Key: "tmode", Selected: &seg, AccessLabel: "Mode de transfert", Options: []SegmentedOption{{Label: "À l'aveugle"}, {Label: "Supervisé"}}})
			},
			Search: func() {
				SearchField(c, SearchFieldProps{Key: "tsearch", Value: ptr("Car"), Placeholder: "Rechercher un contact", AccessLabel: "Rechercher un contact", ClearLabel: "Effacer"})
			},
			Results: func() {
				TransferResultRow(c, TransferResultProps{Key: 0, Name: "Carl Dupont", Detail: "710", Selected: true})
				TransferResultRow(c, TransferResultProps{Key: 1, Name: "Caroline de la Fontaine", Detail: longAddr})
			},
			Destination: func() {
				DialField(c, DialFieldProps{Key: "tdest", Value: ptr("71x"), Invalid: true, Placeholder: "Transférer vers", AccessLabel: "Transférer vers", BackspaceLabel: "Effacer", Width: w})
			}})
		ConsultPanel(c, ConsultPanelProps{Key: "consult", Title: "Consultation avec Carl Dupont (710)", Subtitle: "Alice Martin en attente", Duration: "02:03", DurationLabel: "Durée 02:03",
			Status: g2Status(ToneLive, GlyphStatic, IconCircleCheck, "Prêt"), CompleteLabel: "Terminer le transfert", ReturnLabel: "Revenir à Alice Martin",
			Controls: func() {
				CallControlRow(c, CallControlRowProps{Key: "cc",
					Mute:   ActionProps{Label: "Couper le micro", Icon: IconMic, Toggle: true},
					Hold:   ActionProps{Label: "Mettre en attente", Icon: IconPause, OnTone: ToneHeld},
					HangUp: ActionProps{Label: "Raccrocher"}})
			}})
	})
}

func (g *gallery2) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	width, _ := c.Size()
	w := float32(width)
	g.bounds = map[string]ui.Rect{}
	navItems := []NavItem{
		{Icon: IconGrid3x3, Label: "Clavier"},
		{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, 2 en cours", Badge: 2},
		{Icon: IconHistory, Label: "Historique"},
		{Icon: IconUsers, Label: "Contacts"},
	}
	nav := func(l SplitLayout) {
		r := NavBar(c, NavBarProps{Items: navItems, Selected: &g.navSel, Variant: l.NavVariant(), WindowWidth: w, AccessLabel: "Navigation"})
		g.bounds["nav"] = r.Rect
	}
	pane := func(width float32, body func(w float32)) func() {
		return func() {
			ui.Column(c).AlignSelf(ui.Stretch).Grow(1).MinWidth(0).Justify(ui.Start).Padding(16).Gap(16).Children(func() { body(width - 32) })
		}
	}
	res := SplitView(c, SplitViewProps{Key: "split", Mode: &g.mode, ShowDetail: g.flags["detail"], Nav: nav,
		List: func(l SplitLayout) {
			pane(l.ListWidth, func(iw float32) {
				if l.Mode == ModeCompact {
					g.dialSection(c, iw, true)
					g.dialVariants(c, env, iw)
					g.detail(c, env, iw)
					g.calls(c, iw)
					g.lists(c, env, iw)
					g.shortcuts(c, env, iw)
					return
				}
				g.dialSection(c, iw, false)
				g.dialVariants(c, env, iw)
				g.section(c, env, "CallRow", func() { g.calls(c, iw) })
				g.lists(c, env, iw)
			})()
		},
		Detail: func(l SplitLayout) {
			pane(l.DetailWidth, func(iw float32) {
				g.detail(c, env, iw)
				g.shortcuts(c, env, iw)
			})()
		}})
	g.bounds["split"] = res.Rect
}

func TestPhone2GallerySnapshots(t *testing.T) {
	heights := map[int]int{360: 5900, 480: 5500, 760: 3500, 1040: 3300}
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 480, 760, 1040} {
			mode := map[bool]string{false: "light", true: "dark"}[dark]
			t.Run(fmt.Sprintf("%s-%d", mode, w), func(t *testing.T) {
				g := newGallery2()
				tt := kittest.New(t, g.view, kittest.Options{W: w, H: heights[w], Dark: dark})
				r := g.bounds["dialfield"]
				tt.ClickAt(r.X+r.W/3, r.Y+r.H/2) // focus the dial field: the suggestions open
				tt.Frame()
				kittest.Settle(tt)
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
				kittest.Snapshot(t, tt, fmt.Sprintf("phone2-%s-%d", mode, w))
				kittest.AssertAllNamed(t, tt)

				if got, want := g.mode, ModeFor(float32(w), ModeUnset); got != want {
					t.Errorf("mode %v, want %v", got, want)
				}
				for name, r := range g.bounds {
					if r.W <= 0 || r.H <= 0 {
						t.Errorf("%s has no size %+v", name, r)
					}
					if r.X < -0.5 || r.X+r.W > float32(w)+0.5 {
						t.Errorf("%s overflows the %d wide window: %+v", name, w, r)
					}
				}
				if b := g.bounds["banner"]; b.H != tokens.IncomingBannerHeight {
					t.Errorf("banner %+v", b)
				}
				if b := g.bounds["callbar"]; b.H != tokens.CallBarHeight {
					t.Errorf("call bar %+v", b)
				}
				if r := g.bounds["dialsuggest"]; r.W == 0 {
					t.Error("the suggestions are not open after focusing the field")
				}
				pal := &tokens.Light
				if dark {
					pal = &tokens.Dark
				}
				if got := kittest.Pixel(tt, float32(w)-3, float32(heights[w])-3); !kittest.Near(got, pal.Surface, 4) && !kittest.Near(got, pal.Border, 40) {
					t.Errorf("corner %+v is neither the surface nor the bar", got)
				}
			})
		}
	}
}

func TestIncomingPopupSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		mode := map[bool]string{false: "light", true: "dark"}[dark]
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				IncomingCallCard(c, IncomingCallProps{Variant: IncomingPopup, AppName: "DringgPhone", Label: "Appel entrant", Name: "Anne-Sophie de la Fontaine-Beauregard",
					Address: "+33 1 23 45 67 89", Account: "sur Bureau", AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à Anne-Sophie", DeclineAccess: "Refuser"})
			})
		}, kittest.Options{W: 380, H: 148, Dark: dark})
		kittest.Settle(tt)
		kittest.Snapshot(t, tt, "incoming-popup-"+mode)
	}
}
