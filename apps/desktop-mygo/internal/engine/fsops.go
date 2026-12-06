package engine

import "os"

// Small seams over os so that the data-directory and trust-bundle code reads like the Rust original.
func mkdirAll(p string) error             { return os.MkdirAll(p, 0o700) }
func chmod(p string, m os.FileMode) error { return os.Chmod(p, m) }
