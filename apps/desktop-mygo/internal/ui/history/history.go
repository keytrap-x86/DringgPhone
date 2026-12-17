// Package history is the History destination of the main window: the list of past calls (All or Missed, filtered by a search over
// name and number, grouped by day, a page at a time), the detail of one call in the medium and wide layouts (and pushed in the
// compact one), the one-gesture call back, copy of the number, delete of one call and clear of the whole history.
//
// The history model belongs to the SLOW lane of the application core: this package never touches it from the UI goroutine. Every
// read and write is a job (Services.SlowJob) that runs one method of the model and hands a copy of the model's state back; the
// view reads the copy. A call back is the CALL lane's: the account is chosen here with the core's own rule
// (intents.AccountForCallBack) and the call placed with Services.PlaceCall, once per press.
//
// What the screens needs of the clock and of the zone is injected (WithUTCOffset), so that the day groups and the times are the
// same in a test as on a machine.
package history

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// Filter values of the Segmented.
const (
	filterAll = iota
	filterMissed
)

// noticeLife is how long an inline confirmation (a number copied) stays.
const noticeLife = 4 * time.Second

// Option configures New.
type Option func(*Dest)

// WithUTCOffset sets where the local time zone is read: the offset from UTC in minutes at a given instant. The default is the
// machine's zone.
func WithUTCOffset(fn func(domain.Timestamp) int32) Option {
	return func(d *Dest) {
		if fn != nil {
			d.offset = fn
		}
	}
}

// WithRowObserver has fn called with the index of every row the view builds (tests count what a frame builds).
func WithRowObserver(fn func(index int)) Option { return func(d *Dest) { d.rowSeen = fn } }

func machineOffset(ts domain.Timestamp) int32 {
	_, off := time.UnixMilli(ts.Millis()).Zone()
	return int32(off / 60)
}

// data is the copy of the History model the view reads (the model itself belongs to the slow lane).
type data struct {
	entries     []domain.HistoryEntry
	total       int
	canMore     bool
	loaded      bool
	err         domain.Option[domain.PresentableError]
	unavailable domain.Option[string]
}

// item is one visible row: the entry, its presentation and where it falls in the days.
type item struct {
	e           domain.HistoryEntry
	p           present.HistoryRowPresentation
	date, clock string
	// when is the time the detail shows: the core's "Today at 14:02" / "Yesterday at 14:02", else the date in the language.
	when string
	// heading is the day heading drawn above the row when it is the first of its day.
	heading string
}

type cacheKey struct {
	version int
	filter  int
	query   string
	today   string
	offset  int32
	// lang is the language of the texts in the rows and the headings: a change of language rebuilds them at once.
	lang string
}

// Dest is the History destination.
type Dest struct {
	svc    shell.Services
	offset func(domain.Timestamp) int32

	data    data
	version int
	pending int
	// last is the state of the previous observation and lastPersist its persistence: a change of the history revision or of
	// the database status re-reads the list.
	last        *state.AppState
	lastPersist domain.PersistenceStatus

	// view state
	filter      int
	query       string
	list        kit.RowListState
	sel         int64
	hasSel      bool
	showDetail  bool
	confirm     bool
	loadingMore bool
	placing     bool
	// the call back's own failure or refusal, and a short confirmation
	callErr     domain.Option[domain.PresentableError]
	callRefusal string
	notice      string
	noticeUntil time.Time
	// the search field takes the focus once when asked (Mod+F)
	focusSearch bool
	searchGen   int
	// pendingCopy is a number to put on the clipboard at the next frame (a shortcut has no context to do it with)
	pendingCopy string
	// clearOpener is bound to the Clear button: the confirmation returns the keyboard to it when it closes.
	clearOpener ui.Handle
	// wantListFocus: the keyboard goes to the list when it is built next (a detail button deleted the call it showed).
	wantListFocus bool
	// listFocus: the list had the keyboard focus in the last frame (Delete and Mod+C act on the row only then)
	listFocus bool
	// pointer: a pointer press reached the list since the last frame (compact: a tap opens the call)
	pointer bool

	// textFocus: a text field had the keyboard in the last frame.
	textFocus bool
	// ring tracks the ringing calls and handoffs already noticed (see noticeRinging).
	ring vm.RingTracker
	// held: an Enter or Space key came as the auto-repeat of a held key since the last frame (the buttons of the detail do not take it).
	held bool
	// ctx is the window's context, kept to ask a shortcut whether its key is an auto-repeat (ui.Context.ShortcutRepeated);
	// the context is stable and answers only while a frame runs, which is when shortcut actions run.
	ctx *ui.Context
	// deleting: a delete asked by the keyboard is on the slow lane; no second one starts before its result is shown.
	deleting  bool
	hiddenGen uint64
	// recStat caches os.Stat results for recording paths, verified off the UI goroutine on the SLOW lane.
	recStat     map[string]bool
	recChecking map[string]bool

	cache    []item
	cacheKey cacheKey
	cacheOK  bool
	rowSeen  func(int)
	// built counts the rows the view built (tests prove a long history builds the visible ones only).
	built int
}

// New builds the destination over the window's services.
func New(svc shell.Services, opts ...Option) *Dest {
	d := &Dest{svc: svc, offset: machineOffset}
	for _, o := range opts {
		o(d)
	}
	return d
}

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestHistory }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.TabHistory) }

// Entered reads the list again: what was shown when the destination was left may be out of date.
func (d *Dest) Entered(f shell.Frame) {
	d.last, d.lastPersist = f.Snap.State, f.Snap.Meta.Persistence
	d.showDetail = false
	d.recStat, d.recChecking = nil, nil
	d.reload()
}

// Left closes the confirmation and the panels that must not outlive the visit.
func (d *Dest) Left() {
	d.confirm = false
	d.showDetail = false
	d.wantListFocus = false // a request for the list does not outlive the visit
	d.callErr, d.callRefusal, d.notice = domain.None[domain.PresentableError](), "", ""
}

// Hidden implements shell.Hider: clears in-flight flags whose SlowJob completions may be dropped while the window is closed to tray.
func (d *Dest) Hidden() {
	d.hiddenGen++
	d.pending = 0
	d.loadingMore = false
	d.deleting = false
	d.confirm = false
	d.recChecking = nil
	d.ctx = nil
}

// Observe re-reads the list when the core reported a change of the history (UI-152) or of the database.
func (d *Dest) Observe(f shell.Frame) {
	st := f.Snap.State
	d.noticeRinging(f)
	if d.last != nil && (intents.HistoryNeedsReload(d.last, st) || d.lastPersist != f.Snap.Meta.Persistence) {
		d.reload()
	}
	d.last, d.lastPersist = st, f.Snap.Meta.Persistence
}

// ShowsDetail: in the compact layout the detail of a call is the top of the stack.
func (d *Dest) ShowsDetail() bool { return d.showDetail && d.hasSel }

// Back pops the compact stack.
func (d *Dest) Back() bool {
	if d.showDetail {
		d.showDetail = false
		return true
	}
	return false
}

// Escape closes the topmost layer: the confirmation, else the compact detail.
func (d *Dest) Escape() bool {
	switch {
	case d.confirm:
		d.confirm = false
		return true
	case d.showDetail:
		d.showDetail = false
		return true
	}
	return false
}

// Typed: History takes no typed key (the list's own type-to-select works inside the list), except that a key typed while a text
// field has the keyboard is the field's: "*", "#" and "+" reach the window through an input observer that cannot ask the toolkit
// whether the focus takes text, so the destination, which does know (the last frame), says so, and no tone goes to a live call.
func (d *Dest) Typed(shell.Frame, rune) bool { return d.textFocus }

// noticeRinging answers a call that has just started to ring: the card of that call must never be hidden behind a question of this
// destination, so the question is closed and takes its safe answer (the history is kept). Edge triggered: a ringing call that was
// not ringing in the previous snapshot.
func (d *Dest) noticeRinging(f shell.Frame) {
	if d.ring.Observe(f.Snap.State, f.Snap.Handoff) {
		d.confirm = false
	}
}

// ---- the slow lane ----

// snapshot copies the model's state; it runs on the slow lane.
func snapshot(e *app.Env) data {
	return data{
		entries: append([]domain.HistoryEntry(nil), e.History.Entries()...), total: e.History.Total(), canMore: e.History.CanLoadMore(),
		loaded: e.History.Loaded(), err: e.History.Error(), unavailable: intents.HistoryUnavailableReason(e.Store),
	}
}

// job runs op on the history model (slow lane), then shows the state it left. Results come back in the order of the jobs.
func (d *Dest) job(op func(*app.Env), after func()) {
	gen := d.hiddenGen
	d.pending++
	var out data
	d.svc.SlowJob(func(e *app.Env) {
		op(e)
		out = snapshot(e)
	}, func() {
		if gen != d.hiddenGen {
			return
		}
		d.pending--
		d.data = out
		d.version++
		d.loadingMore = false
		if after != nil {
			after()
		}
	})
}

func (d *Dest) reload() {
	d.recStat = nil
	d.job(func(e *app.Env) { e.History.Reload(e.Store) }, nil)
}

// recordingExists returns whether recPath exists on disk from the async cache,
// scheduling an off-UI-thread os.Stat on the SLOW lane if not yet checked.
func (d *Dest) recordingExists(recPath string) (exists, known bool) {
	if recPath == "" {
		return false, true
	}
	if d.recStat != nil {
		if ex, ok := d.recStat[recPath]; ok {
			return ex, true
		}
	}
	if d.recChecking[recPath] {
		return false, false
	}
	if d.recChecking == nil {
		d.recChecking = map[string]bool{}
	}
	d.recChecking[recPath] = true
	gen := d.hiddenGen
	var ok bool
	d.svc.SlowJob(func(_ *app.Env) {
		_, err := os.Stat(recPath)
		ok = err == nil
	}, func() {
		if gen != d.hiddenGen {
			return
		}
		delete(d.recChecking, recPath)
		if d.recStat == nil {
			d.recStat = map[string]bool{}
		}
		d.recStat[recPath] = ok
	})
	return false, false
}

func (d *Dest) loadMore() {
	if d.loadingMore || !d.data.canMore {
		return
	}
	d.loadingMore = true
	d.job(func(e *app.Env) { e.History.LoadMore(e.Store) }, nil)
}

// deleteOne deletes one call; a second delete does not start before the first one's result is shown.
// deleteOne deletes a call. toList: the delete came from the detail button of the compact layout, where the list is not built behind
// the detail; once it is done the keyboard goes back to the list, on the row now at the index of the deleted call (the list chooses
// the neighbour, RowListState.Focus gives it the keyboard when the list is built again).
func (d *Dest) deleteOne(id int64, toList bool) {
	if d.deleting {
		return
	}
	d.deleting = true
	d.job(func(e *app.Env) { e.History.Delete(e.Store, id) }, func() {
		d.deleting = false
		if toList {
			d.wantListFocus = true // asked of the list in the frame that builds it (RowListState.Focus)
		}
	})
}

// deleteByKey is the Delete key: one call per PRESS. A held key repeats, and after every delete the list chooses the
// neighbour, so a repeat would delete call after call with no confirmation. A repeat is ignored, and so is a press while the
// previous delete is still being done.
func (d *Dest) deleteByKey() {
	if d.ctx != nil && d.ctx.ShortcutRepeated() {
		return
	}
	if !d.listFocus || d.textFocus || d.confirm {
		return
	}
	if it, ok := d.selectedItem(); ok {
		d.deleteOne(it.e.ID, false)
	}
}

func (d *Dest) clearAll() {
	d.confirm = false
	d.job(func(e *app.Env) { e.History.Clear(e.Store) }, func() {
		d.list = kit.RowListState{}
		d.hasSel, d.showDetail = false, false
	})
}

func (d *Dest) dismissError() {
	d.data.err = domain.None[domain.PresentableError]()
	d.job(func(e *app.Env) { e.History.DismissError() }, nil)
}

// ---- rows ----

// stamp is the local date ("2024-05-01") and clock ("14:02") of an instant, read through the presentation's own writing of a
// time (present.TimeText) by asking for it relative to a day far enough that it is always written in full.
func (d *Dest) stamp(loc i18n.Localizer, at domain.Option[domain.Timestamp]) (date, clock string) {
	ts, ok := at.Get()
	if !ok {
		return "", ""
	}
	far := domain.Timestamp(ts.Millis() + 3*24*3600*1000)
	s := present.TimeText(loc, at, present.TimeContext{Now: far, UTCOffsetMinutes: d.offset(ts)})
	if len(s) != len("2006-01-02 15:04") {
		return "", ""
	}
	return s[:10], s[11:]
}

// splitDate reads the "2024-05-01" of stamp.
func splitDate(date string) (year int64, month, day int, ok bool) {
	if len(date) != len("2006-01-02") || date[4] != '-' || date[7] != '-' {
		return 0, 0, 0, false
	}
	y, e1 := strconv.Atoi(date[:4])
	m, e2 := strconv.Atoi(date[5:7])
	d, e3 := strconv.Atoi(date[8:])
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, 0, 0, false
	}
	return int64(y), m, d, true
}

// compact is a text with the spaces and the separators of a number taken out, so that "33 4 56" finds "+33456...".
func compact(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '-', '.', '(', ')', ' ':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func matches(it item, q, qc string) bool {
	if q == "" {
		return true
	}
	hay := []string{it.p.Title}
	if s, ok := it.p.Subtitle.Get(); ok {
		hay = append(hay, s)
	}
	if s, ok := it.p.CopyText.Get(); ok {
		hay = append(hay, s)
	}
	for _, h := range hay {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
		if qc != "" && strings.Contains(compact(h), qc) {
			return true
		}
	}
	return false
}

// items are the rows of the list for the current data, filter and search. They are built once per change, never per frame: a
// history of a thousand calls costs one pass when it arrives and none while it is drawn.
func (d *Dest) items(loc i18n.Localizer, f shell.Frame) []item {
	todayDate, _ := d.stamp(loc, domain.Some(f.Now))
	off := d.offset(f.Now)
	key := cacheKey{d.version, d.filter, strings.TrimSpace(d.query), todayDate, off, loc.Language().Code}
	if d.cacheOK && key == d.cacheKey {
		return d.cache
	}
	yesterday, _ := d.stamp(loc, domain.Some(domain.Timestamp(f.Now.Millis()-24*3600*1000)))
	ctx := present.TimeContext{Now: f.Now, UTCOffsetMinutes: off}
	q := strings.ToLower(key.query)
	qc := compact(q)
	out := make([]item, 0, len(d.data.entries))
	prev, first := "", true
	for _, e := range d.data.entries {
		p := present.MakeHistoryRow(loc, e, ctx)
		if d.filter == filterMissed && !p.IsMissed {
			continue
		}
		at := e.StartedAt
		if !at.IsSome() {
			at = e.EndedAt
		}
		date, clock := d.stamp(loc, at)
		it := item{e: e, p: p, date: date, clock: clock, when: p.TimeText}
		y, m, day, dated := splitDate(date)
		if dated && date != todayDate && date != yesterday {
			it.when = uistr.LongDateAt(loc, y, m, day, clock)
		}
		if !matches(it, q, qc) {
			continue
		}
		if first || date != prev {
			switch date {
			case "":
				it.heading = tr(loc, strGroupUnknown)
			case todayDate:
				it.heading = tr(loc, strGroupToday)
			case yesterday:
				it.heading = tr(loc, strGroupYesterday)
			default:
				it.heading = date
				if dated {
					it.heading = uistr.LongDate(loc, y, m, day)
				}
			}
		}
		prev, first = date, false
		out = append(out, it)
	}
	d.cache, d.cacheKey, d.cacheOK = out, key, true
	return out
}

// find is the row of an entry id in the items, -1 when it is not there.
func find(items []item, id int64) int {
	for i, it := range items {
		if it.e.ID == id {
			return i
		}
	}
	return -1
}

// ---- call back ----

// reason is why this entry cannot be called back right now, the same rule as the Dial screen's Call button.
func (d *Dest) reason(f shell.Frame, loc i18n.Localizer, e domain.HistoryEntry) domain.Option[string] {
	s := f.Snap.State
	return present.CallDisabledReason(loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, e.RemoteURI, d.placing, len(s.LiveCalls()))
}

// callBack places the call once: the account of the entry when it is registered, else the default one (the core's rule), the
// refusal as an inline line, the failure inline too; success shows the Calls screen.
func (d *Dest) callBack(f shell.Frame, e domain.HistoryEntry) {
	if d.placing {
		return
	}
	loc := d.svc.Loc()
	d.callErr, d.callRefusal, d.notice = domain.None[domain.PresentableError](), "", ""
	if r, ok := d.reason(f, loc, e).Get(); ok {
		d.callRefusal = r
		return
	}
	s := f.Snap.State
	profile, err := intents.AccountForCallBack(loc, wiring.Rules{}, e.AccountUUID, s.Profiles, s.DialableProfiles())
	if err != nil {
		d.callErr = domain.Some(presentable(loc, err))
		return
	}
	d.placing = true
	d.svc.PlaceCall(present.Destination(e.RemoteURI), domain.Some(profile.ID()), func(_ domain.CallID, err error) {
		d.placing = false
		if err != nil {
			d.callErr = domain.Some(presentable(loc, err))
			return
		}
		d.svc.Go(shell.DestCalls)
	})
}

func presentable(loc i18n.Localizer, err error) domain.PresentableError {
	if p, ok := intents.Presentable(err); ok {
		return p
	}
	return domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionCallBack), err.Error())
}

// ---- keyboard ----

// Shortcuts are the keyboard shortcuts of History: Mod+F searches, Delete deletes the selected call and Mod+C copies its number,
// both only while the list has the keyboard focus (a Delete typed in the search field is the field's). Enter on a row calls back
// and needs no shortcut (the list's own).
func (d *Dest) Shortcuts(os kit.OS, loc i18n.Localizer) []shell.Shortcut {
	mod, modName := ui.Ctrl, "Ctrl"
	if os == kit.Darwin {
		mod, modName = ui.Super, "Cmd"
	}
	// the Delete key of a Mac keyboard is the one that deletes backwards
	del, delCap := ui.KeyDelete, uistr.T(loc, uistr.KeyCapDelete)
	if os == kit.Darwin {
		del = ui.KeyBackspace
	}
	return []shell.Shortcut{
		{Mods: mod, Key: ui.KeyF, Caps: []string{modName, "F"}, Label: tr(loc, strShortcutSearch), New: true, Run: func() { d.FocusSearch() }},
		{Mods: 0, Key: del, Caps: []string{delCap}, Label: tr(loc, strShortcutDelete), New: true, Run: d.deleteByKey},
		{Mods: mod, Key: ui.KeyC, Caps: []string{modName, "C"}, Label: tr(loc, strShortcutCopy), New: true, Run: d.copySelected},
	}
}

// FocusSearch moves the keyboard to the search field (Mod+F). It reports whether there was a field to focus: in the compact layout
// the detail of a call covers it.
func (d *Dest) FocusSearch() bool {
	if d.svc.Frame().Compact() && d.ShowsDetail() {
		return false // the field is not on screen
	}
	d.focusSearch = true
	d.searchGen++
	return true
}

func (d *Dest) selectedItem() (item, bool) {
	if !d.hasSel {
		return item{}, false
	}
	items := d.cache
	if i := find(items, d.sel); i >= 0 {
		return items[i], true
	}
	return item{}, false
}

func (d *Dest) copySelected() {
	if !d.listFocus || d.textFocus || d.confirm {
		return
	}
	if it, ok := d.selectedItem(); ok {
		if t, ok := it.p.CopyText.Get(); ok {
			d.pendingCopy = t
		}
	}
}

// Rows is the number of rows the view built since the destination was made (for tests).
func (d *Dest) Rows() int { return d.built }

var (
	_ shell.Destination   = (*Dest)(nil)
	_ shell.SearchFocuser = (*Dest)(nil)
)
