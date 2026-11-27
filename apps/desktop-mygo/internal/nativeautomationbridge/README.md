# DringgPhone native automation compatibility module

This is locally authored application code, not an upstream MyGo package. The
module path `github.com/egoist/mygo/dringg-native-automation` gives Go's compiler
the common parent prefix required to import MyGo's `internal/surface` and
`internal/platform`. The application resolves it exclusively through its local
`replace` directive. The parent dependency is pinned to MyGo **v0.10.0**.

The narrow integration point is `surface.Automate`, also used by MyGo's shipped
automation plugin. `Start` installs it explicitly before native Content attaches;
ordinary launches never call `Start`. The shim retains the real native
`surface.Conn` and `surface.Automated` for each opted-in window. It dispatches
pointer and committed keyboard text events through that window's `windowHost`,
and uses the SDK's own `Settle` for waiting hidden-window frames.

No official automation plugin, socket, network transport, page evaluation,
clipboard, window capture, OS-wide input or native OS activation is provided.
The focus query returns only the current element ID. Closing a window or the
bridge revokes previously obtained targets. Builds with `mygo_noinspector` fail
explicitly because MyGo removes this native hook in that configuration.

`testhost` is a test-only consumer: it attaches a real `ui.View`/`windowHost` to a
memory surface, without creating a platform window or using `ui.Tester`.
Application integration tests exercise the exact same shim and dispatch path.
`make build`, `make vet`, `make modcheck`, all test targets and `make cross` include
this nested module explicitly; the native-only source guard walks its files too.
