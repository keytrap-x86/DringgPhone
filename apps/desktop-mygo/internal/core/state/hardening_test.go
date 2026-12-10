package state

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// allEventVariants lists every variant of domain.Event. TestEventVariantListIsComplete fails when the domain package
// gains a type that implements Event and is not listed here.
var allEventVariants = []domain.Event{
	domain.PresenceEvent{}, domain.RegistrationEvent{}, domain.CallStateEvent{}, domain.CallMediaEvent{}, domain.DtmfEvent{},
	domain.AudioDevicesChangedEvent{}, domain.CallTransferEvent{}, domain.HistoryChangedEvent{}, domain.AudioStateEvent{},
	domain.CallRecordingEvent{}, domain.UnknownEvent{},
}

// TestEventVariantListIsComplete parses the domain package source for methods named isEvent.
func TestEventVariantListIsComplete(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, "../domain", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	var inSource []string
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || fn.Name.Name != "isEvent" {
					continue
				}
				recv := fn.Recv.List[0].Type
				if star, ok := recv.(*ast.StarExpr); ok {
					recv = star.X
				}
				inSource = append(inSource, recv.(*ast.Ident).Name)
			}
		}
	}
	var listed []string
	for _, e := range allEventVariants {
		listed = append(listed, reflect.TypeOf(e).Name())
	}
	sort.Strings(inSource)
	sort.Strings(listed)
	if !reflect.DeepEqual(inSource, listed) || len(listed) != 11 {
		t.Fatalf("event variants in the domain source %v differ from the test list %v: update allEventVariants and Reduce", inSource, listed)
	}
}

// filled returns a pointer to a variant with every field set to a non-zero value (so that the event does something).
func filled(t reflect.Type) reflect.Value {
	v := reflect.New(t)
	for i := 0; i < t.NumField(); i++ {
		f := v.Elem().Field(i)
		switch f.Kind() {
		case reflect.Int, reflect.Int32, reflect.Int64:
			f.SetInt(int64(i%4) + 1)
		case reflect.Uint32, reflect.Uint64:
			f.SetUint(uint64(i%4) + 1)
		case reflect.String:
			f.SetString("x" + t.Field(i).Name)
		case reflect.Bool:
			f.SetBool(true)
		default:
			panic("unsupported field kind " + f.Kind().String())
		}
	}
	return v
}

// M1: a pointer to a variant is handled exactly as the value; nil pointers and nil interfaces are ignored.
func TestReduceHandlesPointerEventsLikeValues(t *testing.T) {
	base := fold(timed{cs(domain.CallActive), 0}, timed{media(domain.MediaActive), 0}, timed{reg(domain.RegistrationRegistered, 200, ""), 0})
	changed := 0
	for _, variant := range allEventVariants {
		typ := reflect.TypeOf(variant)
		ptr := filled(typ)
		val := ptr.Elem().Interface().(domain.Event)
		ptrEvent := ptr.Interface().(domain.Event)
		for name, s := range map[string]*AppState{"empty": NewAppState(), "populated": base} {
			byValue := Reduce(s, val, at(5))
			byPointer := Reduce(s, ptrEvent, at(5))
			if !byValue.Equal(byPointer) {
				t.Errorf("%s: value and pointer of %s give different states", name, typ.Name())
			}
			if !byValue.Equal(s) {
				changed++
			}
			// The zero variant too.
			zv := reflect.New(typ)
			if !Reduce(s, zv.Elem().Interface().(domain.Event), at(5)).Equal(Reduce(s, zv.Interface().(domain.Event), at(5))) {
				t.Errorf("%s: zero value and pointer differ", typ.Name())
			}
			// A nil pointer of this variant is ignored.
			nilPtr := reflect.Zero(reflect.PointerTo(typ)).Interface().(domain.Event)
			if r := Reduce(s, nilPtr, at(5)); !r.Equal(s) || r == s {
				t.Errorf("%s: a nil pointer must give an unchanged clone", typ.Name())
			}
		}
	}
	if changed < 8 {
		t.Errorf("only %d (variant, state) pairs changed the state: the test is not exercising the reducer", changed)
	}
	if r := Reduce(base, nil, at(5)); !r.Equal(base) || r == base {
		t.Error("a nil event gives an unchanged clone")
	}
	// The concrete bug: a pointer call event must not be dropped.
	s := Reduce(NewAppState(), &domain.CallStateEvent{Call: 7, Account: acc, State: domain.CallActive, Direction: domain.DirectionIncoming}, t0)
	if c, ok := s.Calls[7]; !ok || c.State != domain.CallActive {
		t.Error("pointer call event was dropped")
	}
	end := Reduce(s, &domain.CallStateEvent{Call: 7, Account: acc, State: domain.CallEnded, Direction: domain.DirectionIncoming}, t0)
	if end.Calls[7].State != domain.CallEnded {
		t.Error("pointer end event was dropped: the call would be stuck")
	}
}

type foreignEvent struct{ domain.UnknownEvent }

func TestReducePanicsOnForeignEventTypes(t *testing.T) {
	defer func() {
		r := recover()
		msg, _ := r.(string)
		if !strings.Contains(msg, "pass domain events by value") || !strings.Contains(msg, "foreignEvent") {
			t.Errorf("panic message %v", r)
		}
	}()
	Reduce(NewAppState(), foreignEvent{}, t0)
	t.Error("no panic")
}

func TestReduceOfNilStateStartsFromTheDefault(t *testing.T) {
	r := Reduce(nil, domain.HistoryChangedEvent{}, t0)
	want := NewAppState()
	want.HistoryRevision = 1
	if r == nil || !r.Equal(want) {
		t.Error("nil state is the default state")
	}
	if n := Reduce(nil, nil, t0); n == nil || !n.Equal(NewAppState()) {
		t.Error("nil state and nil event")
	}
}

// m5: whatever creates a call, the reducer never builds it from a zero CallInfo: the direction is unset until an event
// reports one, and the identity and sequence are set.
func TestReducerNeverCreatesACallFromAZeroCallInfo(t *testing.T) {
	events := map[string]domain.Event{
		"state, direction unset": domain.NewCallStateEvent(1, acc, domain.CallRinging, domain.DirectionUnset, "", 0, ""),
		"media":                  domain.NewCallMediaEvent(1, domain.MediaActive, false, ""),
		"transfer":               domain.NewCallTransferEvent(acc, 1, domain.TransferRequested, 0, ""),
	}
	for name, e := range events {
		s := Reduce(NewAppState(), e, t0)
		c, ok := s.Calls[1]
		if !ok {
			t.Fatalf("%s: no call", name)
		}
		if c == (domain.CallInfo{}) || c.ID != 1 {
			t.Errorf("%s: zero or unidentified call %+v", name, c)
		}
		if c.Direction != domain.DirectionUnset {
			t.Errorf("%s: direction %v, want unset (never the zero value Outgoing)", name, c.Direction)
		}
	}
	// A reported direction is taken, and an unknown one never overwrites it.
	s := Reduce(NewAppState(), domain.NewCallStateEvent(1, acc, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b", 0, ""), t0)
	s = Reduce(s, domain.NewCallStateEvent(1, acc, domain.CallRinging, domain.DirectionUnset, "", 0, ""), t0)
	if s.Calls[1].Direction != domain.DirectionIncoming {
		t.Error("an unset direction overwrote a known one")
	}
	// The zero CallInfo in the map is not a call the reducer would produce or accept as live.
	var zero domain.CallInfo
	if zero.Direction != domain.DirectionOutgoing {
		t.Fatal("the hazard this test documents changed")
	}
	for _, e := range allEventVariants {
		for _, c := range Reduce(NewAppState(), e, t0).Calls {
			if c == zero {
				t.Errorf("%T created a zero CallInfo", e)
			}
		}
	}
}

// n2: every element type copied by Clone is plain data (no slice, map, pointer, interface, channel, func), so Clone's
// shallow element copies are deep copies. A future field of such a kind fails here instead of silently sharing memory.
func TestCloneElementTypesArePlainData(t *testing.T) {
	var offending func(reflect.Type, string) []string
	offending = func(typ reflect.Type, path string) []string {
		switch typ.Kind() {
		case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.Func, reflect.UnsafePointer:
			return []string{path + " (" + typ.String() + ")"}
		case reflect.Array:
			return offending(typ.Elem(), path+"[]")
		case reflect.Struct:
			var out []string
			for i := 0; i < typ.NumField(); i++ {
				out = append(out, offending(typ.Field(i).Type, path+"."+typ.Field(i).Name)...)
			}
			return out
		}
		return nil
	}
	explicit := []reflect.Type{
		reflect.TypeFor[domain.CallInfo](), reflect.TypeFor[AccountState](), reflect.TypeFor[AccountProfile](), reflect.TypeFor[MissedCall](),
		reflect.TypeFor[EngineStatus](), reflect.TypeFor[AudioStatus](), reflect.TypeFor[domain.Option[domain.PresentableError]](),
		reflect.TypeFor[AccountSummary](), reflect.TypeFor[domain.StoredAccount](), reflect.TypeFor[domain.TransferProgress](),
		reflect.TypeFor[domain.Option[domain.CallID]](), reflect.TypeFor[domain.Option[domain.CallInfo]](),
	}
	for _, typ := range explicit {
		if bad := offending(typ, typ.Name()); len(bad) > 0 {
			t.Errorf("%s holds reference data: %v", typ, bad)
		}
	}
	// Every field of AppState: the collections Clone copies must have plain elements, and any other field must be plain
	// itself. A new collection field has to be added here AND to Clone.
	copiedByClone := map[string]bool{"Accounts": true, "Calls": true, "Profiles": true, "MissedCalls": true, "removedAccounts": true}
	appType := reflect.TypeFor[AppState]()
	for i := 0; i < appType.NumField(); i++ {
		f := appType.Field(i)
		switch f.Type.Kind() {
		case reflect.Map, reflect.Slice:
			if !copiedByClone[f.Name] {
				t.Errorf("AppState.%s is a %s that Clone does not copy", f.Name, f.Type.Kind())
				continue
			}
			if f.Type.Kind() == reflect.Map {
				if bad := offending(f.Type.Key(), f.Name+".key"); len(bad) > 0 {
					t.Errorf("%v", bad)
				}
			}
			if bad := offending(f.Type.Elem(), f.Name+".elem"); len(bad) > 0 {
				t.Errorf("%v", bad)
			}
		default:
			if bad := offending(f.Type, f.Name); len(bad) > 0 {
				t.Errorf("AppState field holds reference data: %v", bad)
			}
		}
	}
	// And the detector detects.
	type bad struct{ S []int }
	if len(offending(reflect.TypeFor[bad](), "bad")) != 1 {
		t.Error("detector")
	}
}
