package intest

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestX(t *testing.T) { mygo.NewWindow(mygo.WindowOptions{URL: "https://example.org"}) }
