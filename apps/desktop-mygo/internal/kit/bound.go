package kit

// Bound keeps a widget-owned copy of a value the model owns, for controls that
// edit another type than the model's (a select over a string, a text field over
// a number): Sync adopts the model's value when it changed since the last
// frame, Taken reports the widget's edit once. Keep it in the view's state
// (ui.Local) and use it on the UI thread only.
type Bound[T comparable] struct {
	// V is the value the widget edits: pass &b.V as the control's value.
	V    T
	last T
	seen bool
}

// Sync adopts model when it differs from what the previous frame saw.
func (b *Bound[T]) Sync(model T) {
	if !b.seen || model != b.last {
		b.V, b.last, b.seen = model, model, true
	}
}

// Taken reports whether the widget changed V since the last Sync or Taken and
// returns it; the change is reported once.
func (b *Bound[T]) Taken() (T, bool) {
	if b.V != b.last {
		b.last = b.V
		return b.V, true
	}
	return b.V, false
}

// Set replaces the widget's value without reporting it as an edit (the view
// normalised what the user typed).
func (b *Bound[T]) Set(v T) { b.V, b.last, b.seen = v, v, true }
