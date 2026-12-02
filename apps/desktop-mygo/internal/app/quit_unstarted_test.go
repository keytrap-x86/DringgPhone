package app

import "testing"

// A core that was built and never started (the launch installed an update first and restarts: main.go, holdStart) shuts down
// cleanly, with exit code 0: the restart into the installed version depends on it (finishExit relaunches only a clean exit).
func TestQuitBeforeStartIsClean(t *testing.T) {
	h := newHarness(t)
	r := h.bootWith()
	if r.Exit {
		t.Fatalf("boot ended: %d", r.Code)
	}
	h.boot = r.Boot
	c, err := r.Boot.Build()
	if err != nil {
		t.Fatal(err)
	}
	h.core = c
	c.SetUI(h.ui.hooks())
	if code := h.quit(); code != ExitOK {
		t.Fatalf("exit code %d", code)
	}
	if !c.Quitting() {
		t.Fatal("not quitting after the quit")
	}
	c.PrepareRelaunch() // idempotent after the shutdown closed the instance endpoint
}
