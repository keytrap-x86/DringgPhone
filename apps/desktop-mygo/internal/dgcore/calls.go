package dgcore

// Account, presence and call API. Every method blocks until the core's engine thread executed the
// request (never on a network round trip or the sound device: those outcomes arrive as events), so none
// may run on a UI goroutine. Every status-returning call runs under LockOSThread together with the
// dg_last_error_message fetch (see call). Methods fail with ErrDestroyed after Destroy.

import (
	"runtime"
	"unsafe"
)

// SetAvailability opts into global SIP own presence and local DND (dg_engine_set_availability).
// Call it before adding accounts when restoring a saved policy.
func (e *Engine) SetAvailability(a Availability) error {
	return e.with("dg_engine_set_availability", func(p uintptr) int32 { return api.engineSetAvailability(p, int32(a)) })
}

// AccountAdd adds a live account and returns its id. Events for the new id may be delivered BEFORE it
// returns. Validation errors are *Error with ErrInvalidArg and the core's message. The password goes from
// the argument straight into a byte copy that is zeroed after the call; it is never logged or printed.
func (e *Engine) AccountAdd(c AccountConfig) (int32, error) {
	const op = "dg_account_add"
	var err error
	cc := cAccountConfig{
		StructSize: uint32(unsafe.Sizeof(cAccountConfig{})), Transport: int32(c.Transport), SRTP: int32(c.SRTP),
		RegExpirySec: c.RegExpirySec, RegisterOnAdd: b2i(c.RegisterOnAdd), SRTPAllowInsecureSignaling: b2i(c.SRTPAllowInsecureSignaling),
	}
	if cc.DisplayName, err = optStr(op, "display_name", c.DisplayName); err != nil {
		return 0, err
	}
	if cc.Username, err = reqStr(op, "username", c.Username); err != nil {
		return 0, err
	}
	if cc.Domain, err = reqStr(op, "domain", c.Domain); err != nil {
		return 0, err
	}
	if cc.AuthUsername, err = optStr(op, "auth_username", c.AuthUsername); err != nil {
		return 0, err
	}
	var wipe func()
	if cc.Password, wipe, err = secretStr(op, "password", c.Password); err != nil {
		return 0, err
	}
	defer wipe()
	if cc.OutboundProxy, err = optStr(op, "outbound_proxy", c.OutboundProxy); err != nil {
		return 0, err
	}
	if cc.UUID, err = optStr(op, "uuid", c.UUID); err != nil {
		return 0, err
	}
	if c.Push != nil {
		if cc.PushProvider, err = optStr(op, "push.provider", c.Push.Provider); err != nil {
			return 0, err
		}
		if cc.PushParam, err = optStr(op, "push.param", c.Push.Param); err != nil {
			return 0, err
		}
		if cc.PushPrid, err = optStr(op, "push.prid", c.Push.PRID); err != nil {
			return 0, err
		}
	}
	var id int32
	err = e.with(op, func(p uintptr) int32 { return api.accountAdd(p, &cc, &id) })
	runtime.KeepAlive(&cc)
	return id, err
}

// AccountRemove unregisters (best effort) and removes the account; its calls are ended.
func (e *Engine) AccountRemove(id int32) error {
	return e.with("dg_account_remove", func(p uintptr) int32 { return api.accountRemove(p, id) })
}

// AccountRemoveIfIdle removes the account only if it has no live call (atomically on the engine thread);
// otherwise ErrInvalidState and nothing changes.
func (e *Engine) AccountRemoveIfIdle(id int32) error {
	return e.with("dg_account_remove_if_idle", func(p uintptr) int32 { return api.accountRemoveIfIdle(p, id) })
}

// AccountSetRegistered starts (true) or stops (false) registration; a new attempt also clears a
// 401/403/407 failure, which the core does not retry by itself.
func (e *Engine) AccountSetRegistered(id int32, registered bool) error {
	return e.with("dg_account_set_registered", func(p uintptr) int32 { return api.accountSetRegistered(p, id, b2i(registered)) })
}

// PresenceSubscribe observes a remote destination with the account's server, auth and route set (at most
// MaxPresenceSubscription per engine; a duplicate account+destination is ErrAlreadyExists). An initial
// UNKNOWN event may arrive before it returns. On failure the returned id is 0.
func (e *Engine) PresenceSubscribe(account int32, destination string) (int32, error) {
	const op = "dg_presence_subscribe"
	d, err := reqStr(op, "destination", destination)
	if err != nil {
		return 0, err
	}
	var id int32
	err = e.with(op, func(p uintptr) int32 { return api.presenceSubscribe(p, account, d, &id) })
	runtime.KeepAlive(d)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// PresenceUnsubscribe stops monitoring (unknown id: ErrNotFound). Events already queued may still arrive:
// ignore ids you no longer track.
func (e *Engine) PresenceUnsubscribe(id int32) error {
	return e.with("dg_presence_unsubscribe", func(p uintptr) int32 { return api.presenceUnsubscribe(p, id) })
}

// CallMake places a call. destination is a SIP URI or a bare number/user completed with the account's
// domain. At most MaxCalls live calls (ErrLimit). Events for the new id may be delivered before it returns.
func (e *Engine) CallMake(account int32, destination string) (int32, error) {
	const op = "dg_call_make"
	d, err := reqStr(op, "destination", destination)
	if err != nil {
		return 0, err
	}
	var id int32
	err = e.with(op, func(p uintptr) int32 { return api.callMake(p, account, d, &id) })
	runtime.KeepAlive(d)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// CallAnswer answers an unanswered incoming call (ErrInvalidState otherwise); the call takes the audio focus.
func (e *Engine) CallAnswer(call int32) error {
	return e.with("dg_call_answer", func(p uintptr) int32 { return api.callAnswer(p, call) })
}

// CallHangup ends or rejects a call. sipStatus 0 selects the core's default (486/603 for an unanswered
// incoming call, normal clearing otherwise).
func (e *Engine) CallHangup(call, sipStatus int32) error {
	return e.with("dg_call_hangup", func(p uintptr) int32 { return api.callHangup(p, call, sipStatus) })
}

// CallSetHold holds (true) or resumes (false, taking the audio focus) an ACTIVE call.
func (e *Engine) CallSetHold(call int32, hold bool) error {
	return e.with("dg_call_set_hold", func(p uintptr) int32 { return api.callSetHold(p, call, b2i(hold)) })
}

// CallSetMute stops sending the microphone to this call only.
func (e *Engine) CallSetMute(call int32, mute bool) error {
	return e.with("dg_call_set_mute", func(p uintptr) int32 { return api.callSetMute(p, call, b2i(mute)) })
}

// CallSendDTMF sends digits ([0-9*#A-D]+, RFC 4733) to the call given by id (ErrInvalidState unless its
// media is ACTIVE).
func (e *Engine) CallSendDTMF(call int32, digits string) error {
	const op = "dg_call_send_dtmf"
	d, err := reqStr(op, "digits", digits)
	if err != nil {
		return err
	}
	err = e.with(op, func(p uintptr) int32 { return api.callSendDTMF(p, call, d) })
	runtime.KeepAlive(d)
	return err
}

// CallStats returns the RTP statistics of a call.
func (e *Engine) CallStats(call int32) (CallStats, error) {
	s := cCallStats{StructSize: uint32(unsafe.Sizeof(cCallStats{}))}
	if err := e.with("dg_call_get_stats", func(p uintptr) int32 { return api.callGetStats(p, call, &s) }); err != nil {
		return CallStats{}, err
	}
	return CallStats{DurationMs: s.DurationMs, RxPackets: s.RxPackets, TxPackets: s.TxPackets, RxLost: s.RxLost,
		RxJitterUsec: s.RxJitterUsec, RttUsec: s.RttUsec}, nil
}

// CallAudioLevel returns the instantaneous linear levels (0..1) of the audio of a call: what the remote party sends
// (remote) and what is sent to it (local). 0, 0 and no error for a call without flowing media (not answered, on hold).
// The core runs it on its engine thread and the call BLOCKS until that thread gets to it: never from the UI thread, never
// from a painter. Unknown call: ErrNotFound.
func (e *Engine) CallAudioLevel(call int32) (remote, local float32, err error) {
	err = e.with("dg_call_get_audio_level", func(p uintptr) int32 { return api.callGetAudioLevel(p, call, &remote, &local) })
	if err != nil {
		return 0, 0, err
	}
	return remote, local, nil
}

// CallStartRecording starts recording an ACTIVE call's mixed audio to a mono 16-bit PCM WAV file at outputPath.
func (e *Engine) CallStartRecording(call int32, outputPath string) error {
	const op = "dg_call_start_recording"
	p, err := reqStr(op, "output_path", outputPath)
	if err != nil {
		return err
	}
	err = e.with(op, func(eng uintptr) int32 { return api.callStartRecording(eng, call, p) })
	runtime.KeepAlive(p)
	return err
}

// CallStopRecording stops an active recording on call and finalizes the WAV RIFF header.
func (e *Engine) CallStopRecording(call int32) error {
	return e.with("dg_call_stop_recording", func(p uintptr) int32 { return api.callStopRecording(p, call) })
}

// CallRecordingState returns the current recording state (dg_recording_state) and elapsed/final duration in ms.
func (e *Engine) CallRecordingState(call int32) (state int32, durationMs uint32, err error) {
	err = e.with("dg_call_get_recording_state", func(p uintptr) int32 { return api.callGetRecordingState(p, call, &state, &durationMs) })
	if err != nil {
		return RecordingNone, 0, err
	}
	return state, durationMs, nil
}

// CallTransfer is a blind transfer (REFER) of an ACTIVE call to destination (rules of CallMake). Progress
// arrives as EventCallTransfer events.
func (e *Engine) CallTransfer(call int32, destination string) error {
	const op = "dg_call_transfer"
	d, err := reqStr(op, "destination", destination)
	if err != nil {
		return err
	}
	err = e.with(op, func(p uintptr) int32 { return api.callTransfer(p, call, d) })
	runtime.KeepAlive(d)
	return err
}

// CallTransferAttended replaces the established consultation dialog with call (REFER with Replaces).
func (e *Engine) CallTransferAttended(call, consultation int32) error {
	return e.with("dg_call_transfer_attended", func(p uintptr) int32 { return api.callTransferAttended(p, call, consultation) })
}
