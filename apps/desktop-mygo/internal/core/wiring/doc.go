// Package wiring adapts the real presentation rules (package present) and the real account storage (package store)
// to the consumer-owned seams of package intents (intents/seams.go). It is the only place that knows both sides: the
// application builds its intents.Store through [NewStore], so a store can never be assembled with mismatched seams or
// with two different Localizers.
//
// The adapters are stateless and safe for concurrent use. The conversions between the intents mirror types and the
// real types are field by field and pinned by reflection tests: a field added on either side without a conversion
// fails a test.
package wiring
