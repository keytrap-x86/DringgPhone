//go:build mygo_noinspector

package nativeautomation

import (
	"errors"
	"testing"
)

func TestUnavailableBuildFailsExplicitly(t *testing.T) {
	if _, err := Start(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Start=%v", err)
	}
}
