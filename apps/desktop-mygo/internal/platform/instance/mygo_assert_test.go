package instance

import "github.com/egoist/mygo"

// new (no Rust test): compile-time proof that mygo.App satisfies URLHost (never called).
var _ URLHost = (*mygo.Application)(nil)
