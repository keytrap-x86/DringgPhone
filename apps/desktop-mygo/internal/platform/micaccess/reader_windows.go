//go:build windows

package micaccess

import "golang.org/x/sys/windows/registry"

type systemRegistry struct{}

// systemReader is the real registry, read only (QUERY_VALUE). COMPILED ONLY: never executed on Windows by this work.
func systemReader() Reader { return systemRegistry{} }

func (systemRegistry) ReadString(h Hive, key, name string) (string, bool) {
	root := registry.CURRENT_USER
	if h == LocalMachine {
		root = registry.LOCAL_MACHINE
	}
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err == nil
}
