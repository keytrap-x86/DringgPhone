package urlhandler

import "github.com/egoist/mygo"

// new (no Rust test): compile-time proof that mygo.App satisfies the host interface the macOS registrar uses (never called).
var _ MacHost = (*mygo.Application)(nil)
