package engine

import (
	"errors"

	"dringgphone/desktop/internal/core/domain"
)

// Resync policy
//
// dgcore inserts ONE in-band overflow marker when its event queue hit the 100 000 safety cap (the sink did
// not keep up) and events were lost; the pump turns it into [Sink.Resync] at that position of the stream.
// The ABI has no query for live accounts or live calls, so a resync cannot be a full state read. The policy
// the app applies in Sink.Resync is:
//
//	(a) re-read what the core can list: saved accounts, call history, audio devices;
//	(b) call HandleNetworkChange, so the core reports the registration state of every live account again
//	    (and re-INVITEs live calls): lost registration events are repaired by the events that follow;
//	(c) treat EVERY tracked call as unverified. A lost Ended event leaves a call that the core no longer
//	    has; a lost Incoming/Dialing event leaves a call the app does not know. The ABI offers no way to
//	    list calls, and a call that really exists reports again with its next call/media event or with its
//	    end. The wiring layer (the state reducer) owns (c): mark tracked calls "unverified", keep them
//	    hang-up-able, drop them when an operation on them fails with NotFound, and let the user clear them.
//
// This file implements (b) and the reads of (a), the part that belongs to the adapter; (c) is the wiring
// layer's. The loss is rare by construction (100 000 queued events) and also reported through
// dgcore.Engine.EventQueueStats (Dropped, Overflows).

// ResyncSource is what [ResyncAfterLoss] needs from the engine: satisfied by *CoreEngine, by
// appengine.EngineClient and by test stubs.
type ResyncSource interface {
	HandleNetworkChange() error
	AudioDevices() ([]domain.AudioDevice, error)
	SavedAccounts() ([]domain.SavedAccount, error)
	HistoryCount() (int, error)
}

// ResyncReport is the fresh state read by [ResyncAfterLoss]. A field whose read failed keeps its zero value;
// the error says which.
type ResyncReport struct {
	// AudioDevices is the core's current device list.
	AudioDevices []domain.AudioDevice
	// SavedAccounts are the persisted accounts (at most dgcore.MaxSavedAccounts).
	SavedAccounts []domain.SavedAccount
	// HistoryCount is the number of history rows; the app re-reads the pages it shows.
	HistoryCount int
}

// ResyncAfterLoss performs steps (b) and the reads of (a) of the resync policy above and returns what it
// read. Every step runs even when an earlier one failed; the returned error joins the failures (nil when all
// succeeded). Each step is one blocking core call: never on the UI goroutine (the pump goroutine, where
// Sink.Resync runs, is fine; marshal the report to the UI yourself). Calling it on a healthy engine is
// harmless: HandleNetworkChange only makes the core re-report registrations, which the reducer applies
// idempotently.
func ResyncAfterLoss(src ResyncSource) (ResyncReport, error) {
	var r ResyncReport
	var errs []error
	errs = append(errs, src.HandleNetworkChange())
	var err error
	if r.AudioDevices, err = src.AudioDevices(); err != nil {
		r.AudioDevices = nil
		errs = append(errs, err)
	}
	if r.SavedAccounts, err = src.SavedAccounts(); err != nil {
		r.SavedAccounts = nil
		errs = append(errs, err)
	}
	if r.HistoryCount, err = src.HistoryCount(); err != nil {
		r.HistoryCount = 0
		errs = append(errs, err)
	}
	return r, errors.Join(errs...)
}

var _ ResyncSource = (*CoreEngine)(nil)
