// Package state is everything the views read ([AppState], a pure value type) and the pure event [Reduce]r that folds
// core events into it (Go port of `dringg-app-core/src/state/mod.rs` and `reducer.rs`). No clocks (time is injected),
// no engine, no I/O, no passwords, ever.
//
// Conventions (optional values, sum types): see the documentation of package domain.
//
// Value semantics. Rust's AppState is a plain value: `reduce` clones it. Here an AppState is used through *AppState;
// [AppState.Clone] copies every map and slice (their elements are plain values, so the copy is deep) and [Reduce]
// always returns a fresh state and never mutates its argument. Readers receive copies of the entries (CallInfo,
// AccountState, ...), never pointers into the state. The zero value is a valid default state (engine Starting, network
// Online, everything empty); [AppState.Equal] compares states ignoring nil-vs-empty differences.
//
// Concurrency: an AppState is not safe for concurrent mutation; the store that owns it serialises writers and shares
// immutable snapshots (a state passed to Reduce is only read).
//
// Rust's `pub(crate)` fields (removed_accounts, next_sequence) are unexported here; the reducer is in this package.
package state
