package tray

import "github.com/egoist/mygo"

// MyGoSurface is the real Surface over mygo.NewTray. COMPILE-CHECKED ONLY: creating it would put an icon in the real
// menu bar / notification area. ID is TrayOptions.ID (a stable identifier; for the dev app derive it from the dev
// identity, never the production id).
type MyGoSurface struct{ ID string }

var _ Surface = MyGoSurface{}

func menuOf(entries []Entry, onSelect func(string)) *mygo.Menu {
	items := make([]*mygo.MenuItem, 0, len(entries))
	for i, e := range entries {
		switch {
		case e.Separator:
			items = append(items, mygo.Separator())
		default:
			id := e.ID
			it := &mygo.MenuItem{ID: "tray-" + itoa(i), Label: e.Label, Disabled: id == ""}
			if id != "" {
				it.Click = func(*mygo.MenuItem, *mygo.Window) { onSelect(id) }
			}
			items = append(items, it)
		}
	}
	return mygo.NewMenu(items)
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	n := len(b)
	for ; i > 0; i /= 10 {
		n--
		b[n] = byte('0' + i%10)
	}
	return string(b[n:])
}

// Create implements Surface (blocks until the MyGo app is ready when called off the main thread).
func (s MyGoSurface) Create(icon []byte, template bool, tooltip string, entries []Entry, onSelect func(string)) (Handle, error) {
	t, err := mygo.NewTray(mygo.TrayOptions{ID: s.ID, Icon: icon, IconIsTemplate: template, ToolTip: tooltip, Menu: menuOf(entries, onSelect)})
	if err != nil {
		return nil, err
	}
	t.OnClick(func() { onSelect(IDShow) }) // fires only while the icon has no menu
	return myGoHandle{t: t, onSelect: onSelect}, nil
}

type myGoHandle struct {
	t        *mygo.Tray
	onSelect func(string)
}

func (h myGoHandle) SetIcon(png []byte, template bool) { _ = h.t.SetIcon(png, template) }
func (h myGoHandle) SetToolTip(s string)               { h.t.SetToolTip(s) }
func (h myGoHandle) SetMenu(e []Entry)                 { h.t.SetMenu(menuOf(e, h.onSelect)) }
func (h myGoHandle) Destroy()                          { h.t.Destroy() }
