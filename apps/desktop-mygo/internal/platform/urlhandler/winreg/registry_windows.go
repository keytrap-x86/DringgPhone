//go:build windows

package winreg

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// system is the real HKCU registry through golang.org/x/sys/windows/registry (already an indirect requirement of the
// module). COMPILE-CHECKED ONLY: never executed on Windows by this work.
type system struct{}

// NewSystem returns the real HKCU registry.
func NewSystem() Registry { return system{} }

func (system) ReadString(key, name string) (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}

func (system) ReadBinary(key, name string) ([]byte, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return nil, false
	}
	defer k.Close()
	v, _, err := k.GetBinaryValue(name)
	return v, err == nil
}

func (system) WriteString(key, name, data string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, data)
}

func (system) DeleteValue(key, name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// KeyExists: below `Software\Classes` the merged HKCR view is asked (it also shows machine-wide classes of other apps, which
// a per-user class would silently override); everything else is HKCU.
func (system) KeyExists(key string) bool {
	root, path := registry.CURRENT_USER, key
	if rest, ok := strings.CutPrefix(key, Classes+`\`); ok {
		root, path = registry.CLASSES_ROOT, rest
	}
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false
	}
	if err == nil {
		k.Close()
	}
	return true // exists, or cannot be told (access denied): never treated as absent
}
