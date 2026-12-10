package present

import (
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// One call-history row as the History view shows it. Pure mapping from the core's HistoryEntry. Ported from
// `HistoryRowPresentation.swift` through Rust `presentation/history_row.rs`.
//
// The labels use only what the entry says. The core INFERS "missed" vs "declined" from the end status, so an incoming
// call that was not answered and not missed is labelled "Not answered", never "declined by you", and no detail is
// invented for it. Every remote-controlled string goes through [Sanitize].

// HistoryKind is the kind of a history row.
type HistoryKind int

// HistoryKind values.
const (
	HistoryOutgoing HistoryKind = iota
	HistoryIncoming
	HistoryMissed
	HistoryNotAnswered
)

// TimeContext is what "Today"/"Yesterday" and clock times are relative to: injected, never read from the system.
type TimeContext struct {
	Now domain.Timestamp
	// UTCOffsetMinutes is the local time zone offset from UTC in minutes.
	UTCOffsetMinutes int32
}

// HistoryRowPresentation is one history row.
type HistoryRowPresentation struct {
	ID   int64
	Kind HistoryKind
	// Label is "Missed", "Not answered", "Outgoing" or "Incoming".
	Label string
	Icon  Icon
	// IsMissed: missed incoming calls use the error colour (and the word "Missed": never colour alone).
	IsMissed bool
	// Title is the sanitised display name, else the user part of the URI, else "Unknown caller".
	Title string
	// Subtitle is the sanitised "user@host" when it differs from the title.
	Subtitle domain.Option[string]
	// AccountLabel is the sanitised "user@domain" of our account at call time.
	AccountLabel domain.Option[string]
	TimeText     string
	// DurationText is the talk time of an answered call ("00:12").
	DurationText domain.Option[string]
	// Note is only for an outgoing call that did not connect: what the core recorded, e.g. "Not connected (486 Busy
	// Here)".
	Note domain.Option[string]
	Srtp bool
	// CopyText is the sanitised "user@host" for "Copy number/address"; absent when there is nothing usable.
	CopyText domain.Option[string]
	// CanCallBack: the entry has an address to call.
	CanCallBack           bool
	AccessibilityLabel    string
	RecordingStatus       domain.RecordingState
	RecordingDurationText domain.Option[string]
	RecordingPath         string
}

// CopyLimit is the longest copy text.
const CopyLimit = 256

// MakeHistoryRow maps one history entry to its row.
func MakeHistoryRow(loc i18n.Localizer, e domain.HistoryEntry, ctx TimeContext) HistoryRowPresentation {
	var kind HistoryKind
	switch {
	case e.Direction == domain.DirectionIncoming && !e.Answered && e.Missed:
		kind = HistoryMissed
	case e.Direction == domain.DirectionIncoming && !e.Answered && !e.Missed:
		kind = HistoryNotAnswered
	case e.Direction == domain.DirectionIncoming && e.Answered:
		kind = HistoryIncoming
	default:
		kind = HistoryOutgoing
	}
	var label string
	var icon Icon
	switch kind {
	case HistoryMissed:
		label, icon = loc.T(i18n.HistoryMissed), IconPhoneIncoming
	case HistoryNotAnswered:
		label, icon = loc.T(i18n.HistoryNotAnswered), IconPhoneDown
	case HistoryIncoming:
		label, icon = loc.T(i18n.HistoryIncoming), IconPhoneIncoming
	default:
		label, icon = loc.T(i18n.HistoryOutgoing), IconPhoneOutgoing
	}
	display := SanitizeDefault(e.RemoteDisplay)
	title := display
	if display == "" {
		title = CallerNameFromURI(loc, e.RemoteURI)
	}
	address := Sanitize(RemotePartyName(loc, e.RemoteURI), CopyLimit)
	hasAddress := strings.TrimSpace(e.RemoteURI) != "" && address != "" && address != loc.T(i18n.Unknown)
	subtitle := domain.None[string]()
	if hasAddress && address != title {
		subtitle = domain.Some(SanitizeDefault(address))
	}
	account := SanitizeDefault(e.AccountLabel)

	note := domain.None[string]()
	if kind == HistoryOutgoing && !e.Answered {
		reason := Sanitize(e.EndReason, 60)
		detail := reason
		if e.EndSipStatus > 0 {
			detail = strconv.FormatInt(int64(e.EndSipStatus), 10)
			if reason != "" {
				detail += " " + reason
			}
		}
		if detail == "" {
			note = domain.Some(loc.T(i18n.NotConnected))
		} else {
			note = domain.Some(loc.Tr(i18n.NotConnectedDetail, i18n.A("detail", detail)))
		}
	}
	duration := domain.None[string]()
	if e.Answered {
		duration = domain.Some(FormatDuration(e.DurationSecs))
	}
	at := e.StartedAt
	if !at.IsSome() {
		at = e.EndedAt
	}
	time := TimeText(loc, at, ctx)

	parts := []string{label, title}
	if n, ok := note.Get(); ok {
		parts = append(parts, n)
	}
	if account != "" {
		parts = append(parts, loc.Tr(i18n.HistoryA11yAccount, i18n.A("account", account)))
	}
	parts = append(parts, time)
	if d, ok := duration.Get(); ok {
		parts = append(parts, loc.Tr(i18n.HistoryA11yDuration, i18n.A("duration", d)))
	}
	if e.Srtp {
		parts = append(parts, loc.T(i18n.HistoryA11yEncrypted))
	}

	accountLabel := domain.None[string]()
	if account != "" {
		accountLabel = domain.Some(account)
	}
	copyText := domain.None[string]()
	if hasAddress {
		copyText = domain.Some(address)
	}
	recDuration := domain.None[string]()
	if e.RecordingDurationMs > 0 {
		recDuration = domain.Some(FormatDuration(float64(e.RecordingDurationMs) / 1000.0))
	}
	return HistoryRowPresentation{
		ID:                    e.ID,
		Kind:                  kind,
		Label:                 label,
		Icon:                  icon,
		IsMissed:              kind == HistoryMissed,
		Title:                 title,
		Subtitle:              subtitle,
		AccountLabel:          accountLabel,
		TimeText:              time,
		DurationText:          duration,
		Note:                  note,
		Srtp:                  e.Srtp,
		CopyText:              copyText,
		CanCallBack:           hasAddress,
		AccessibilityLabel:    strings.Join(parts, ", "),
		RecordingStatus:       e.RecordingStatus,
		RecordingDurationText: recDuration,
		RecordingPath:         e.RecordingPath,
	}
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func floorMod(a, b int64) int64 { return a - floorDiv(a, b)*b }

// civilFromDays converts days since 1970-01-01 to (year, month, day), proleptic Gregorian (Howard Hinnant's
// algorithm).
func civilFromDays(z int64) (int64, uint32, uint32) {
	z += 719_468
	era := floorDiv(z, 146_097)
	doe := floorMod(z, 146_097)
	yoe := (doe - doe/1460 + doe/36_524 - doe/146_096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := uint32(doy - (153*mp+2)/5 + 1)
	var m uint32
	if mp < 10 {
		m = uint32(mp + 3)
	} else {
		m = uint32(mp - 9)
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}

func zeroPad(n int64, width int) string {
	neg := n < 0
	s := strconv.FormatInt(n, 10)
	if neg {
		s = s[1:]
	}
	if neg {
		width--
	}
	for len(s) < width {
		s = "0" + s
	}
	if neg {
		s = "-" + s
	}
	return s
}

// TimeText is "Today at 14:32", "Yesterday at 14:32", otherwise "2020-09-13 14:32" (24-hour, local time, locale
// independent). An absent time is "Unknown time".
func TimeText(loc i18n.Localizer, at domain.Option[domain.Timestamp], ctx TimeContext) string {
	ts, ok := at.Get()
	if !ok {
		return loc.T(i18n.UnknownTime)
	}
	off := int64(ctx.UTCOffsetMinutes) * 60
	local := floorDiv(ts.Millis(), 1000) + off
	day, sod := floorDiv(local, 86_400), floorMod(local, 86_400)
	today := floorDiv(floorDiv(ctx.Now.Millis(), 1000)+off, 86_400)
	hm := zeroPad(sod/3600, 2) + ":" + zeroPad((sod%3600)/60, 2)
	if day == today {
		return loc.Tr(i18n.TodayAt, i18n.A("time", hm))
	}
	if day == today-1 {
		return loc.Tr(i18n.YesterdayAt, i18n.A("time", hm))
	}
	y, m, d := civilFromDays(day)
	return zeroPad(y, 4) + "-" + zeroPad(int64(m), 2) + "-" + zeroPad(int64(d), 2) + " " + hm
}

// ShortDay tells how a ShortTime relates to today.
type ShortDay int

// ShortDay values.
const (
	// ShortUnknown: the entry has no time.
	ShortUnknown ShortDay = iota
	ShortToday
	ShortYesterday
	// ShortOlder: any other day (a future one too: clock skew never reads as today).
	ShortOlder
)

// ShortTime is the parts of the time of a row that has little room (the recent calls beside the dial pad), in local
// time. The words and the order of a date belong to the language, so the caller writes them (uistr.ShortTime): today is
// the Clock alone, yesterday a word, another day its date, with the year only when it is not the current one. The whole
// TimeText stays in the row's accessible name.
type ShortTime struct {
	Kind ShortDay
	// Clock is "14:32" (24-hour).
	Clock string
	Year  int64
	// Month is 1 to 12.
	Month, Day int
	// ThisYear: the date is in the current local year.
	ThisYear bool
}

// MakeShortTime splits a time for a short row.
func MakeShortTime(at domain.Option[domain.Timestamp], ctx TimeContext) ShortTime {
	ts, ok := at.Get()
	if !ok {
		return ShortTime{}
	}
	off := int64(ctx.UTCOffsetMinutes) * 60
	local := floorDiv(ts.Millis(), 1000) + off
	day, sod := floorDiv(local, 86_400), floorMod(local, 86_400)
	today := floorDiv(floorDiv(ctx.Now.Millis(), 1000)+off, 86_400)
	y, m, d := civilFromDays(day)
	ny, _, _ := civilFromDays(today)
	st := ShortTime{Kind: ShortOlder, Clock: zeroPad(sod/3600, 2) + ":" + zeroPad((sod%3600)/60, 2), Year: y, Month: int(m), Day: int(d), ThisYear: y == ny}
	switch day {
	case today:
		st.Kind = ShortToday
	case today - 1:
		st.Kind = ShortYesterday
	}
	return st
}
