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
	// Like Rust (read_string): a REG_SZ only, never REG_EXPAND_SZ or another type, and a size cap (the real values are
	// "Allow" and "Deny"; a bigger one is not ours). With no buffer GetValue reports the type and the size only.
	n, typ, err := k.GetValue(name, nil)
	if err != nil || typ != registry.SZ || n > maxValueBytes {
		return "", false
	}
	v, typ, err := k.GetStringValue(name)
	return v, err == nil && typ == registry.SZ
}

// maxValueBytes bounds what is read (UTF-16 bytes including the terminator).
const maxValueBytes = 512
