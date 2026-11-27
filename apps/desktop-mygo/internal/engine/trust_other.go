//go:build !windows

package engine

import "dringgphone/desktop/internal/dgcore"

// configureTrust does nothing outside Windows: the core's SYSTEM trust (macOS Keychain trust settings,
// Linux bundle) is used. Rust compiles the bundle code for Windows only.
func configureTrust(cfg dgcore.Config) dgcore.Config { return cfg }
