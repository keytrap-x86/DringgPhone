package tray

import (
	"errors"
	"runtime"
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/platform"

	"github.com/egoist/mygo"
)

// ErrProductionTrayID is returned by NewMyGoSurface for the production identity in a build without the release tag:
// a development or test run would otherwise share the owner's tray id (macOS keeps the icon position, Windows the
// shown/hidden choice and Linux the panel settings by that id).
var ErrProductionTrayID = errors.New("tray: the production identity is only allowed in a release build")

// TrayIDSuffix is appended to the app id to make the tray id.
const TrayIDSuffix = ".tray"

// MyGoSurface is the real Surface over mygo.NewTray. COMPILE-CHECKED ONLY: creating it would put an icon in the real
// menu bar / notification area. Build it with NewMyGoSurface (the zero value has an empty tray id, which MyGo
// numbers per run, and the runtime OS).
type MyGoSurface struct {
	id string
	os string
}

var _ Surface = MyGoSurface{}

// NewMyGoSurface derives the tray id from the app identity (AppID + TrayIDSuffix) and refuses a production identity
// unless built with the release tag (platform.ReleaseBuild). os is the GOOS name (empty: runtime.GOOS); it selects
// the label escaping and the click registration (ClickBehaviorFor).
func NewMyGoSurface(identity platform.AppIdentity, os string) (MyGoSurface, error) {
	return newMyGoSurface(identity, os, platform.ReleaseBuild)
}

func newMyGoSurface(identity platform.AppIdentity, os string, release bool) (MyGoSurface, error) {
	if !release && (identity.IsProduction() || strings.EqualFold(identity.AppID(), platform.ProductionAppID) ||
		strings.EqualFold(identity.AppID(), platform.MyGoReleaseAppID)) {
		return MyGoSurface{}, ErrProductionTrayID
	}
	if os == "" {
		os = runtime.GOOS
	}
	return MyGoSurface{id: identity.AppID() + TrayIDSuffix, os: os}, nil
}

// ID is the tray id passed to MyGo (TrayOptions.ID).
func (s MyGoSurface) ID() string { return s.id }

func (s MyGoSurface) osName() string {
	if s.os == "" {
		return runtime.GOOS
	}
	return s.os
}

func menuOf(os string, entries []Entry, onSelect func(string)) *mygo.Menu {
	items := make([]*mygo.MenuItem, 0, len(entries))
	for i, e := range entries {
		switch {
		case e.Separator:
			items = append(items, mygo.Separator())
		default:
			id := e.ID
			it := &mygo.MenuItem{ID: "tray-" + strconv.Itoa(i), Label: LabelFor(os, e.Label), Disabled: id == ""}
			if id != "" {
				it.Click = func(*mygo.MenuItem, *mygo.Window) { onSelect(id) }
			}
			items = append(items, it)
		}
	}
	return mygo.NewMenu(items)
}

// Create implements Surface (blocks until the MyGo app is ready when called off the main thread).
func (s MyGoSurface) Create(icon []byte, template bool, tooltip string, entries []Entry, onSelect func(string)) (Handle, error) {
	os := s.osName()
	t, err := mygo.NewTray(mygo.TrayOptions{ID: s.id, Icon: icon, IconIsTemplate: template, ToolTip: tooltip, Menu: menuOf(os, entries, onSelect)})
	if err != nil {
		return nil, err
	}
	if ClickBehaviorFor(os).RegisterOnClick {
		t.OnClick(func() { onSelect(IDShow) }) // Windows: every left click; Linux: the panel's Activate only
	}
	return myGoHandle{t: t, os: os, onSelect: onSelect}, nil
}

type myGoHandle struct {
	t        *mygo.Tray
	os       string
	onSelect func(string)
}

func (h myGoHandle) SetIcon(png []byte, template bool) { _ = h.t.SetIcon(png, template) }
func (h myGoHandle) SetToolTip(s string)               { h.t.SetToolTip(s) }
func (h myGoHandle) SetMenu(e []Entry)                 { h.t.SetMenu(menuOf(h.os, e, h.onSelect)) }
func (h myGoHandle) Destroy()                          { h.t.Destroy() }
