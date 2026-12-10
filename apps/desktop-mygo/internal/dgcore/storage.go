package dgcore

// Saved accounts and call history (persistence, ADR 0004). All of it needs an engine created with
// Config.DBPath; otherwise every call fails with ErrInvalidState. Storage failures are ErrStorage.

import (
	"runtime"
	"time"
	"unsafe"
)

const opSavedPut = "dg_saved_account_put"

// toC fills the C struct; a string that does not fit its fixed field (display name, username, auth
// username at most 127 bytes; domain, outbound proxy at most 255; uuid at most 39) or contains a NUL is
// ErrInvalidArg naming the field. Nothing is truncated.
func (a SavedAccount) toC() (cSavedAccount, error) {
	c := cSavedAccount{StructSize: uint32(unsafe.Sizeof(cSavedAccount{})), Transport: int32(a.Transport), SRTP: int32(a.SRTP),
		SRTPAllowInsecureSignaling: b2i(a.SRTPAllowInsecureSignaling), RegExpirySec: a.RegExpirySec,
		Enabled: b2i(a.Enabled), SortOrder: a.SortOrder}
	for _, f := range []struct {
		dst  []byte
		v    string
		name string
	}{
		{c.UUID[:], a.UUID, "uuid"}, {c.DisplayName[:], a.DisplayName, "display_name"},
		{c.Username[:], a.Username, "username"}, {c.Domain[:], a.Domain, "domain"},
		{c.AuthUsername[:], a.AuthUsername, "auth_username"}, {c.OutboundProxy[:], a.OutboundProxy, "outbound_proxy"},
	} {
		if err := setFixed(opSavedPut, f.dst, f.v, f.name); err != nil {
			return c, err
		}
	}
	return c, nil
}

func savedFromC(c *cSavedAccount) SavedAccount {
	return SavedAccount{
		UUID: fixedString(c.UUID[:]), DisplayName: fixedString(c.DisplayName[:]), Username: fixedString(c.Username[:]),
		Domain: fixedString(c.Domain[:]), AuthUsername: fixedString(c.AuthUsername[:]), OutboundProxy: fixedString(c.OutboundProxy[:]),
		Transport: Transport(c.Transport), SRTP: SRTPMode(c.SRTP), SRTPAllowInsecureSignaling: c.SRTPAllowInsecureSignaling != 0,
		RegExpirySec: c.RegExpirySec, Enabled: c.Enabled != 0, SortOrder: c.SortOrder,
		CreatedAt: fromMillis(c.CreatedAt), UpdatedAt: fromMillis(c.UpdatedAt),
	}
}

func historyFromC(c *cHistoryEntry) HistoryEntry {
	d := c.DurationMs
	if d < 0 {
		d = 0
	}
	rd := c.RecordingDurationMs
	if rd < 0 {
		rd = 0
	}
	return HistoryEntry{
		ID: c.ID, Direction: c.Direction, Answered: c.Answered != 0, Missed: c.Missed != 0, SRTP: c.SRTP != 0,
		EndSIPStatus: c.EndSIPStatus, StartedAt: fromMillis(c.StartedAt), AnsweredAt: fromMillis(c.AnsweredAt),
		EndedAt: fromMillis(c.EndedAt), Duration: time.Duration(d) * time.Millisecond,
		RemoteURI: fixedString(c.RemoteURI[:]), RemoteDisplay: fixedString(c.RemoteDisplay[:]),
		AccountUUID: fixedString(c.AccountUUID[:]), AccountLabel: fixedString(c.AccountLabel[:]),
		EndReason: fixedString(c.EndReason[:]), Codec: fixedString(c.Codec[:]),
		RecordingStatus: c.RecordingStatus, RecordingDuration: time.Duration(rd) * time.Millisecond,
		RecordingPath: fixedString(c.RecordingPath[:]),
	}
}

// SavedAccountPut inserts the account, or updates the one with the same uuid (creation time kept), and
// returns its uuid (generated when a.UUID is ""). Stores settings only: never creates a live account.
// ErrLimit beyond MaxSavedAccounts.
func (e *Engine) SavedAccountPut(a SavedAccount) (string, error) {
	c, err := a.toC()
	if err != nil {
		return "", err
	}
	out := make([]byte, UUIDSize)
	if err := e.with(opSavedPut, func(p uintptr) int32 { return api.savedAccountPut(p, &c, &out[0]) }); err != nil {
		return "", err
	}
	runtime.KeepAlive(out)
	u := fixedString(out)
	if u == "" {
		return "", &Error{Op: opSavedPut, Status: ErrInternal, Message: "core returned an empty uuid"}
	}
	return u, nil
}

// SavedAccountCount is the number of saved accounts.
func (e *Engine) SavedAccountCount() (int, error) {
	var n uint32
	if err := e.with("dg_saved_account_count", func(p uintptr) int32 { return api.savedAccountCount(p, &n) }); err != nil {
		return 0, err
	}
	return int(n), nil
}

// SavedAccountGet reads the account at index of the list ordered by (sort_order, created_at, insertion);
// ErrNotFound when out of range.
func (e *Engine) SavedAccountGet(index int) (SavedAccount, error) {
	if index < 0 || int64(index) > 1<<32-1 {
		return SavedAccount{}, argError("dg_saved_account_get", "index out of range")
	}
	c := cSavedAccount{StructSize: uint32(unsafe.Sizeof(cSavedAccount{}))}
	if err := e.with("dg_saved_account_get", func(p uintptr) int32 { return api.savedAccountGet(p, uint32(index), &c) }); err != nil {
		return SavedAccount{}, err
	}
	return savedFromC(&c), nil
}

// SavedAccounts lists every saved account in list order. Tolerates the list changing while it is read (a
// NotFound mid-way ends the list).
func (e *Engine) SavedAccounts() ([]SavedAccount, error) {
	n, err := e.SavedAccountCount()
	if err != nil {
		return nil, err
	}
	out := make([]SavedAccount, 0, min(n, MaxSavedAccounts))
	for i := 0; i < n; i++ {
		a, err := e.SavedAccountGet(i)
		if err != nil {
			if ce, ok := err.(*Error); ok && ce.Status == ErrNotFound {
				break
			}
			return out, err
		}
		out = append(out, a)
	}
	return out, nil
}

// SavedAccountDelete deletes by uuid (ErrNotFound for an unknown one, ErrInvalidArg for bad syntax).
// History rows of the account keep their uuid and label.
func (e *Engine) SavedAccountDelete(uuid string) error {
	const op = "dg_saved_account_delete"
	u, err := reqStr(op, "uuid", uuid)
	if err != nil {
		return err
	}
	err = e.with(op, func(p uintptr) int32 { return api.savedAccountDelete(p, u) })
	runtime.KeepAlive(u)
	return err
}

// HistoryCount is the number of call history rows (at most HistoryMaxRows).
func (e *Engine) HistoryCount() (int, error) {
	var n uint32
	if err := e.with("dg_history_count", func(p uintptr) int32 { return api.historyCount(p, &n) }); err != nil {
		return 0, err
	}
	return int(n), nil
}

// HistoryGet reads the row at offset counted from the NEWEST (0 = most recent); ErrNotFound when
// offset >= count.
func (e *Engine) HistoryGet(offset int) (HistoryEntry, error) {
	if offset < 0 || int64(offset) > 1<<32-1 {
		return HistoryEntry{}, argError("dg_history_get", "history offset does not fit the ABI (u32)")
	}
	c := cHistoryEntry{StructSize: uint32(unsafe.Sizeof(cHistoryEntry{}))}
	if err := e.with("dg_history_get", func(p uintptr) int32 { return api.historyGet(p, uint32(offset), &c) }); err != nil {
		return HistoryEntry{}, err
	}
	return historyFromC(&c), nil
}

// History returns up to limit rows starting offset rows from the newest in one batched engine call
// and SQLite range query. New calls shift offsets: re-read after EventHistoryChanged.
func (e *Engine) History(offset, limit int) ([]HistoryEntry, error) {
	if offset < 0 || int64(offset) > 1<<32-1 {
		return nil, argError("dg_history_list", "history offset does not fit the ABI (u32)")
	}
	want := min(max(limit, 0), HistoryMaxRows)
	stride := uint32(unsafe.Sizeof(cHistoryEntry{}))
	var buf []cHistoryEntry
	var outPtr *cHistoryEntry
	if want > 0 {
		buf = make([]cHistoryEntry, want)
		for i := range buf {
			buf[i].StructSize = stride
		}
		outPtr = &buf[0]
	}
	var n uint32
	err := e.with("dg_history_list", func(p uintptr) int32 {
		return api.historyList(p, uint32(offset), uint32(want), outPtr, stride, &n)
	})
	runtime.KeepAlive(buf)
	if err != nil {
		return nil, err
	}
	count := min(int(n), len(buf))
	out := make([]HistoryEntry, count)
	for i := 0; i < count; i++ {
		out[i] = historyFromC(&buf[i])
	}
	return out, nil
}

// HistoryDelete deletes one row by id (ErrNotFound if there is none); emits EventHistoryChanged.
func (e *Engine) HistoryDelete(id int64) error {
	return e.with("dg_history_delete", func(p uintptr) int32 { return api.historyDelete(p, id) })
}

// HistoryClear deletes every row; emits EventHistoryChanged once when at least one row was deleted.
func (e *Engine) HistoryClear() error {
	return e.with("dg_history_clear", func(p uintptr) int32 { return api.historyClear(p) })
}
