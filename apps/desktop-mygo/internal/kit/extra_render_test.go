package kit

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TestExtraRenders writes extra PNGs (320 and 1600 wide, long French, CJK, RTL and
// emoji names, keyboard focus) when DRINGGPHONE_SNAPSHOTS is set; it asserts only that the
// components keep inside their width.
func TestExtraRenders(t *testing.T) {
	names := []string{"Anne-Sophie de la Fontaine-Beauregard", "山田太郎 田中花子 佐藤次郎", "مرحبا بك في الشركة العربية", "Émilie 👨‍👩‍👧‍👦 Dupont 🇫🇷"}
	for _, dark := range []bool{false, true} {
		for _, w := range []int{320, 1600} {
			mode := map[bool]string{false: "light", true: "dark"}[dark]
			var rl RowListState
			bounds := map[string]ui.Rect{}
			open := false
			tt := kittest.New(t, func(c *ui.Context) {
				env := theme.Of(c)
				c.SetTheme(theme.Build(env.Dark, c.Preferences()))
				ui.Column(c).Fill().Padding(16).Gap(12).AlignItems(ui.Stretch).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
					cw := float32(w) - 32
					for i, n := range names {
						if i == 0 {
							r := IncomingCallCard(c, IncomingCallProps{Key: "s", Variant: IncomingSurface, CallID: 1, Label: "Appel entrant", Name: n, Address: "+33 1 23 45 67 89", Account: "sur Bureau",
								AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à " + n, DeclineAccess: "Refuser " + n, AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D", Width: cw})
							bounds["surface"] = r.Rect
						}
						r := IncomingCallCard(c, IncomingCallProps{Key: fmt.Sprint("b", i), Variant: IncomingBanner, CallID: i, Label: "Appel entrant", Name: n, Address: "+33 4 56 78 90 12", Account: "sur Maison",
							AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à " + n, DeclineAccess: "Refuser " + n, Width: cw})
						bounds[fmt.Sprint("banner", i)] = r.Rect
					}
					for i, n := range names {
						r := CallBar(c, CallBarProps{Key: fmt.Sprint("bar", i), Name: n, AccessLabel: n, Status: g2Status(ToneLive, GlyphStatic, IconPhoneCall, "Connecté"), Duration: "02:14", DurationLabel: "Durée 02:14",
							MuteLabel: "Micro", HangUpLabel: "Raccrocher", Count: 2, CountLabel: "2 appels", Width: cw})
						bounds[fmt.Sprint("callbar", i)] = r.Rect
						cr := CallRow(c, CallRowProps{Key: fmt.Sprint("row", i), Name: n, AccessLabel: n, Status: g2Status(ToneHeld, GlyphStatic, IconPause, "En attente"), Duration: "05:40", OnSpeaker: i == 1, OnSpeakerLabel: "Sur haut-parleur",
							Actions:      []RowAction{{Label: "Basculer", Icon: IconArrowRightLeft, AccessLabel: "Basculer"}, {Icon: IconPhoneOff, AccessLabel: "Raccrocher", Kind: RowActionDanger}, {Label: "Transférer…", AccessLabel: "Transférer"}},
							OverflowOpen: &open, OverflowLabel: "Plus", Width: cw})
						bounds[fmt.Sprint("callrow", i)] = cr.Rect
					}
					g := ui.Column(c.Key("list")).Height(260).AlignSelf(ui.Stretch)
					g.Children(func() {
						RowList(c, RowListProps{State: &rl, Count: len(names), ListLabel: "Historique", Label: func(i int) string { return names[i] }, Key: func(i int) any { return i },
							Row: func(r RowListRow) {
								HistoryRow(c, HistoryRowProps{Key: r.Index, Direction: HistoryDirection(r.Index % 4), DirectionLabel: []string{"", "", "Manqué", "Sans réponse"}[r.Index%4], Name: names[r.Index], Address: "sip:abc@exemple.fr",
									Detail: "Bureau . 02:14", Time: "14:02", CanCallBack: true, CallBackLabel: "Rappeler", List: &r, Divider: r.Index > 0})
							}})
					})
				})
			}, kittest.Options{W: w, H: 2300, Dark: dark})
			kittest.Tab(tt) // the card's own stop
			kittest.Tab(tt)
			kittest.Snapshot(t, tt, fmt.Sprintf("extra-%s-%d", mode, w))
			for n, r := range bounds {
				if r.X < -0.5 || r.X+r.W > float32(w)+0.5 {
					t.Errorf("%s %d: %s overflows: %+v", mode, w, n, r)
				}
			}
		}
	}
	_ = tokens.Radius
}

// TestFocusRenders writes PNGs of the keyboard focus on Answer, Decline and Hang up
// (card, bar, consult panel) in both themes for review (DRINGGPHONE_SNAPSHOTS).
func TestFocusRenders(t *testing.T) {
	for _, dark := range []bool{false, true} {
		mode := map[bool]string{false: "light", true: "dark"}[dark]
		for stop, name := range map[int]string{2: "decline", 3: "answer"} {
			tt := kittest.New(t, func(c *ui.Context) {
				env := theme.Of(c)
				c.SetTheme(theme.Build(env.Dark, c.Preferences()))
				ui.Column(c).Fill().Padding(16).Gap(12).AlignItems(ui.Stretch).Background(env.P.Surface).Children(func() {
					IncomingCallCard(c, IncomingCallProps{Key: "s", Variant: IncomingSurface, CallID: 1, Label: "Appel entrant", Name: "Bob Durand", Address: "+33 4 56 78 90 12", Account: "sur Maison",
						AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre", DeclineAccess: "Refuser", AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D"})
					IncomingCallCard(c, IncomingCallProps{Key: "b", Variant: IncomingBanner, CallID: 2, Label: "Appel entrant", Name: "Bob Durand", Address: "+33 4 56 78 90 12",
						AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre b", DeclineAccess: "Refuser b"})
				})
			}, kittest.Options{W: 480, H: 560, Dark: dark, ReduceMotion: true})
			for i := 0; i < stop; i++ {
				kittest.Tab(tt)
			}
			kittest.Snapshot(t, tt, fmt.Sprintf("focus-incoming-%s-%s", name, mode))
		}
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Padding(16).Gap(12).AlignItems(ui.Stretch).Background(env.P.Surface).Children(func() {
				CallCard(c, frCard())
				CallBar(c, frBar())
				ConsultPanel(c, ConsultPanelProps{Key: "consult", Title: "Consultation avec Carl", Status: g2Status(ToneLive, GlyphStatic, IconCircleCheck, "Prêt"), CompleteLabel: "Terminer le transfert", ReturnLabel: "Revenir",
					Controls: func() {
						CallControlRow(c, CallControlRowProps{Key: "cc", Mute: ActionProps{Label: "Micro", Icon: IconMic, Toggle: true}, HangUp: ActionProps{Label: "Raccrocher Carl"}})
					}})
			})
		}, kittest.Options{W: 480, H: 900, Dark: dark, ReduceMotion: true})
		for i := 0; i < 5; i++ {
			kittest.Tab(tt) // the four actions, then Hang up
		}
		kittest.Snapshot(t, tt, "focus-hangup-card-"+mode)
		for i := 0; i < 3; i++ {
			kittest.Tab(tt)
		}
		kittest.Snapshot(t, tt, "focus-hangup-bar-"+mode)
		for i := 0; i < 5; i++ {
			kittest.Tab(tt)
		}
		kittest.Snapshot(t, tt, "focus-hangup-consult-"+mode)
	}
}
