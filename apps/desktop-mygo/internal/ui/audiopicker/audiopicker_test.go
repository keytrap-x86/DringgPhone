package audiopicker_test

import (
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/audiopicker"
)

func TestChoiceValue(t *testing.T) {
	usb := present.NewAudioDeviceKey("USB Mic", "CoreAudio")
	headset := present.NewAudioDeviceKey("Headset", "CoreAudio")
	missing := present.NewAudioDeviceKey("Missing Mic", "CoreAudio")

	choices := []present.AudioChoice{
		{Key: domain.None[present.AudioDeviceKey](), Title: "System default", Connected: true},
		{Key: domain.Some(usb), Title: "USB Mic", Connected: true},
		{Key: domain.Some(headset), Title: "Headset", Connected: true},
	}

	if got := audiopicker.ChoiceValue(choices, domain.None[present.AudioDeviceKey]()); got != "default" {
		t.Fatalf("none preference: got %q, want %q", got, "default")
	}
	if got := audiopicker.ChoiceValue(choices, domain.Some(usb)); got != choices[1].ID() {
		t.Fatalf("matching saved device: got %q, want %q", got, choices[1].ID())
	}
	if got := audiopicker.ChoiceValue(choices, domain.Some(missing)); got != "default" {
		t.Fatalf("unlisted saved device: got %q, want %q", got, "default")
	}
}

func TestOptionsDisconnectedSuffixAndDisabled(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			loc := i18n.NewLocalizer(i18n.LanguageFor(lang))
			savedKey := present.NewAudioDeviceKey("Old Conference Mic", "CoreAudio")
			otherKey := present.NewAudioDeviceKey("Unplugged Headset", "CoreAudio")
			connectedKey := present.NewAudioDeviceKey("USB Mic", "CoreAudio")

			savedChoice := present.AudioChoice{
				Key:       domain.Some(savedKey),
				Title:     loc.Tr(i18n.DeviceNotConnected, i18n.A("name", "Old Conference Mic")),
				Connected: false,
			}
			otherDisconnected := present.AudioChoice{
				Key:       domain.Some(otherKey),
				Title:     loc.Tr(i18n.DeviceNotConnected, i18n.A("name", "Unplugged Headset")),
				Connected: false,
			}
			choices := []present.AudioChoice{
				{Key: domain.None[present.AudioDeviceKey](), Title: "System default", Connected: true},
				{Key: domain.Some(connectedKey), Title: "USB Mic", Connected: true},
				savedChoice,
				otherDisconnected,
			}

			opts := audiopicker.Options(loc, choices, savedChoice.ID())
			if len(opts) != len(choices) {
				t.Fatalf("got %d options, want %d", len(opts), len(choices))
			}

			// Connected entries have no suffix and are enabled.
			if opts[1].Label != "USB Mic" || opts[1].Suffix != "" || opts[1].Disabled {
				t.Fatalf("connected option: %+v", opts[1])
			}

			// Saved disconnected device stays enabled, with name as Label and non-empty localized Suffix.
			if opts[2].Disabled {
				t.Fatalf("saved disconnected option should stay enabled: %+v", opts[2])
			}
			if opts[2].Label != "Old Conference Mic" {
				t.Fatalf("saved disconnected label: got %q, want %q", opts[2].Label, "Old Conference Mic")
			}
			if opts[2].Suffix == "" {
				t.Fatalf("saved disconnected suffix is empty: %+v", opts[2])
			}

			// Non-selected disconnected device is disabled and also splits its suffix.
			if !opts[3].Disabled {
				t.Fatalf("other disconnected option should be disabled: %+v", opts[3])
			}
			if opts[3].Label != "Unplugged Headset" || opts[3].Suffix == "" {
				t.Fatalf("other disconnected option: %+v", opts[3])
			}
		})
	}
}

func TestReadCoalescing(t *testing.T) {
	var st audiopicker.State
	var pending []func(app.AudioData, bool)
	run := func(done func(app.AudioData, bool)) {
		pending = append(pending, done)
	}

	// Three Reads while the first is in flight must coalesce into a single follow-up read.
	st.Read(run)
	st.Read(run)
	st.Read(run)
	if len(pending) != 1 {
		t.Fatalf("expected 1 in-flight read, got %d", len(pending))
	}

	// Completing the first read launches exactly one coalesced follow-up read.
	first := app.AudioData{Notices: []string{"first"}}
	pending[0](first, true)
	if !st.Loaded || len(st.Data.Notices) != 1 || st.Data.Notices[0] != "first" {
		t.Fatalf("first read did not apply: loaded=%v data=%+v", st.Loaded, st.Data)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 1 coalesced follow-up read (total 2), got %d", len(pending))
	}

	// Completing the second read does not schedule a third.
	second := app.AudioData{Notices: []string{"second"}}
	pending[1](second, true)
	if len(pending) != 2 {
		t.Fatalf("unexpected extra read: total %d", len(pending))
	}
	if len(st.Data.Notices) != 1 || st.Data.Notices[0] != "second" {
		t.Fatalf("second read did not apply: %+v", st.Data)
	}
}

func TestRequestDropsStaleSequenceAndHandlesNotOK(t *testing.T) {
	var st audiopicker.State
	var done1, done2 func(app.AudioData, bool)
	then1, then2 := 0, 0

	st.Request(func(done func(app.AudioData, bool)) { done1 = done }, func() { then1++ })
	st.Request(func(done func(app.AudioData, bool)) { done2 = done }, func() { then2++ })

	// Newer request finishes first.
	done2(app.AudioData{Notices: []string{"newer"}}, true)
	if then2 != 1 || !st.Loaded || len(st.Data.Notices) != 1 || st.Data.Notices[0] != "newer" {
		t.Fatalf("newer request: then=%d loaded=%v data=%+v", then2, st.Loaded, st.Data)
	}

	// Older request finishes later: its then still runs, but its stale data is dropped.
	done1(app.AudioData{Notices: []string{"older"}}, true)
	if then1 != 1 {
		t.Fatalf("older request then did not run: %d", then1)
	}
	if len(st.Data.Notices) != 1 || st.Data.Notices[0] != "newer" {
		t.Fatalf("stale data overwrote newer data: %+v", st.Data)
	}

	// A request returning ok=false runs then without overwriting data or setting Loaded.
	var st2 audiopicker.State
	thenNotOK := 0
	st2.Request(func(done func(app.AudioData, bool)) { done(app.AudioData{Notices: []string{"ignored"}}, false) }, func() { thenNotOK++ })
	if thenNotOK != 1 || st2.Loaded || len(st2.Data.Notices) != 0 {
		t.Fatalf("ok=false request: then=%d loaded=%v data=%+v", thenNotOK, st2.Loaded, st2.Data)
	}
}

func TestResetInvalidatesInFlightGeneration(t *testing.T) {
	var st audiopicker.State
	var oldDone, newDone func(app.AudioData, bool)
	oldThen, newThen := 0, 0

	st.Request(func(done func(app.AudioData, bool)) { oldDone = done }, func() { oldThen++ })
	st.Read(func(done func(app.AudioData, bool)) {}) // mark reading=true in old generation

	st.Reset()
	if st.Loaded || len(st.Data.Notices) != 0 {
		t.Fatalf("Reset did not clear state: loaded=%v data=%+v", st.Loaded, st.Data)
	}

	// Start a new Read/Request after Reset; reading must not be stuck from the old generation.
	st.Request(func(done func(app.AudioData, bool)) { newDone = done }, func() { newThen++ })

	// Old callback arrives after Reset: must be ignored completely (no then, no data update).
	oldDone(app.AudioData{Notices: []string{"stale-gen"}}, true)
	if oldThen != 0 || st.Loaded || len(st.Data.Notices) != 0 {
		t.Fatalf("old generation callback was not dropped: then=%d loaded=%v data=%+v", oldThen, st.Loaded, st.Data)
	}

	// New callback arrives and applies normally.
	newDone(app.AudioData{Notices: []string{"fresh-gen"}}, true)
	if newThen != 1 || !st.Loaded || len(st.Data.Notices) != 1 || st.Data.Notices[0] != "fresh-gen" {
		t.Fatalf("new generation callback failed: then=%d loaded=%v data=%+v", newThen, st.Loaded, st.Data)
	}
}

func TestObserveAndInvalidate(t *testing.T) {
	var st audiopicker.State
	reads := 0
	read := func(done func(app.AudioData, bool)) {
		reads++
		done(app.AudioData{}, true)
	}

	// First Observe triggers a read.
	st.Observe(1, true, read)
	if reads != 1 {
		t.Fatalf("first Observe: reads=%d, want 1", reads)
	}

	// Same reloads and running state is a no-op.
	st.Observe(1, true, read)
	if reads != 1 {
		t.Fatalf("unchanged Observe: reads=%d, want 1", reads)
	}

	// Reload counter bump triggers a read.
	st.Observe(2, true, read)
	if reads != 2 {
		t.Fatalf("reloads changed: reads=%d, want 2", reads)
	}

	// Engine running state change triggers a read.
	st.Observe(2, false, read)
	if reads != 3 {
		t.Fatalf("running changed: reads=%d, want 3", reads)
	}

	// Invalidate forces a read on the next Observe even with identical arguments.
	st.Invalidate()
	st.Observe(2, false, read)
	if reads != 4 {
		t.Fatalf("after Invalidate: reads=%d, want 4", reads)
	}
}
