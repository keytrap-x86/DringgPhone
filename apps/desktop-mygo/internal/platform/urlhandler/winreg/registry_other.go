//go:build !windows

package winreg

type unsupported struct{}

// NewSystem returns a registry that has nothing and refuses writes (no Windows registry on this OS).
func NewSystem() Registry { return unsupported{} }

func (unsupported) ReadString(string, string) (string, bool) { return "", false }
func (unsupported) ReadBinary(string, string) ([]byte, bool) { return nil, false }
func (unsupported) WriteString(string, string, string) error { return ErrUnsupported }
func (unsupported) DeleteValue(string, string) error         { return ErrUnsupported }
func (unsupported) KeyExists(string) bool                    { return false }
