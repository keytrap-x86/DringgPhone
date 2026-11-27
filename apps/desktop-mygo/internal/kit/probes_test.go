package kit_test

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/dringg-native-automation/testhost"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit"
)

// Geometry is produced only while opted in. Omitted controls and old screen
// generations cannot survive as valid input targets; records remain bounded.
func TestNativeProbesDropAbsentAndDisabledRecording(t *testing.T) {
	var probes kit.Probes
	enabled, shown := true, true
	index := 0
	h := testhost.New(71, 320, 240, func(c *ui.Context) {
		var p *kit.Probes
		if enabled {
			p = &probes
		}
		kit.BeginProbes(c, p)
		if shown {
			kit.Probe(c, fmt.Sprintf("control-%d", index), ui.Button(c, "Go").Size(120, 40))
		}
	})
	defer h.Close()
	if p, ok := probes.Lookup("control-0"); !ok || !p.Visible || p.ID == 0 {
		t.Fatalf("no painted control: %+v %v", p, ok)
	}
	for index = 1; index < 300; index++ {
		h.Frame()
	}
	if _, ok := probes.Lookup("control-298"); ok {
		t.Fatal("previous screen's probe is still valid")
	}
	if _, ok := probes.Lookup("control-299"); !ok {
		t.Fatal("stale entries exhausted the bounded recorder")
	}
	shown = false
	h.Frame()
	if _, ok := probes.Lookup("control-299"); ok {
		t.Fatal("omitted control still supplies geometry")
	}
	shown = true
	enabled = false
	h.Frame()
	if probes.Frame() != 0 {
		t.Fatal("disabling recording retained painted input targets")
	}
}
