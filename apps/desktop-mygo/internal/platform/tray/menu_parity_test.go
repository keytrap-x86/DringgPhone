package tray

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo"
)

// PLAT-126: build the actual MyGo Menu data without creating a tray/window or
// rendering a platform menu. Only ids bind activation; passive items stay inert.
func TestNativeMenuDataPreservesEnabledIDsAndSeparators(t *testing.T) {
	for _, os := range []string{"darwin", "windows"} {
		var selected []string
		m := menuOf(os, []Entry{{ID: "show", Label: "Show"}, {Label: "Status"}, {Separator: true}, {ID: "quit", Label: "Quit"}}, func(id string) { selected = append(selected, id) })
		items := m.Items()
		if len(items) != 4 || !items[0].IsEnabled() || items[1].IsEnabled() || items[2].Type != mygo.MenuItemSeparator || !items[3].IsEnabled() {
			t.Fatalf("%s menu lost disabled/separator semantics", os)
		}
		if items[1].Click != nil || items[2].Click != nil {
			t.Fatal("passive menu data has an action")
		}
		items[0].Click(items[0], nil)
		items[3].Click(items[3], nil)
		if !reflect.DeepEqual(selected, []string{"show", "quit"}) {
			t.Fatal("menu activation lost stable command ids")
		}
	}
}
