package engine

import "dringgphone/desktop/internal/dgcore"

// bindingCalls is the synchronous command boundary. Production always resolves
// to eng; lifecycle ownership and diagnostic access remain on the real pointer.
// The private seam lets adapter contracts be exercised without SIP or audio.
type bindingCalls interface {
	SetAvailability(dgcore.Availability) error
	AccountAdd(dgcore.AccountConfig) (int32, error)
	AccountRemove(int32) error
	AccountRemoveIfIdle(int32) error
	AccountSetRegistered(int32, bool) error
	CallMake(int32, string) (int32, error)
	PresenceSubscribe(int32, string) (int32, error)
	PresenceUnsubscribe(int32) error
	CallAnswer(int32) error
	CallHangup(int32, int32) error
	CallSetHold(int32, bool) error
	CallSetMute(int32, bool) error
	CallSendDTMF(int32, string) error
	CallAudioLevel(int32) (float32, float32, error)
	CallStartRecording(int32, string) error
	CallStopRecording(int32) error
	CallRecordingState(int32) (int32, uint32, error)
	CallTransfer(int32, string) error
	CallTransferAttended(int32, int32) error
	NetworkChange() error
	CallStats(int32) (dgcore.CallStats, error)
	SavedAccountPut(dgcore.SavedAccount) (string, error)
	SavedAccounts() ([]dgcore.SavedAccount, error)
	SavedAccountDelete(string) error
	History(int, int) ([]dgcore.HistoryEntry, error)
	HistoryCount() (int, error)
	HistoryDelete(int64) error
	HistoryClear() error
	AudioDevices() ([]dgcore.AudioDevice, error)
	AudioGetDevices() (int32, int32, error)
	AudioSetDevices(int32, int32) error
	RefreshAudioDevices() error
}

var _ bindingCalls = (*dgcore.Engine)(nil)

func (c *CoreEngine) binding() bindingCalls {
	if c.calls != nil {
		return c.calls
	}
	return c.eng
}
