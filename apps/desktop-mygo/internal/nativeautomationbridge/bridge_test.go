//go:build !mygo_noinspector

package nativeautomation_test

import (
	"context"
	"errors"
	"math"
	"testing"

	native "github.com/egoist/mygo/dringg-native-automation"
	"github.com/egoist/mygo/dringg-native-automation/testhost"
	"github.com/egoist/mygo/ui"
)

func TestClosedBridgeRevokesPreviouslyObtainedTarget(t *testing.T) {
	b, err := native.Start()
	if err != nil {
		t.Fatal(err)
	}
	h := testhost.New(11, 200, 100, func(c *ui.Context) { ui.Button(c, "Go") })
	defer h.Close()
	target, ok := b.Target(11)
	if !ok {
		t.Fatal("native hook did not attach")
	}
	if err := target.Click(math.NaN(), 0); err == nil {
		t.Fatal("nonfinite pointer accepted")
	}
	b.Close()
	newBridge, err := native.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer newBridge.Close()
	for _, op := range []func() error{target.Refresh, target.Settle, func() error { _, e := target.FocusedID(); return e }, func() error { _, e := target.InputFocus(); return e }, func() error { return target.Click(1, 1) }, target.SelectAll, func() error { return target.Text(context.Background(), "not-inserted") }} {
		if err := op(); !errors.Is(err, native.ErrClosed) {
			t.Fatalf("stale target after reinstall: %v", err)
		}
	}
	if _, ok := newBridge.Target(11); ok {
		t.Fatal("old window attached to replacement bridge")
	}
}
