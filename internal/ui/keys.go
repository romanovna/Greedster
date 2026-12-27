package ui

import (
	"errors"
	"maps"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/mobile"
	"fyne.io/fyne/v2/widget"
)

// openDialog shows d and lets Escape and a phone's Back dismiss it, as its own Cancel, Close or OK does.
func (u *ui) openDialog(d dialog.Dialog) { u.showDialog(d, d.Dismiss) }

// showDialog shows d; dismiss is for Escape and Back, nil for a dialog without a button of its own to close it, like the
// one over work in progress.
func (u *ui) showDialog(d dialog.Dialog, dismiss func()) {
	overlays := u.w.Canvas().Overlays()
	below := overlays.Top()
	d.Show()
	maps.DeleteFunc(u.dismiss, func(o fyne.CanvasObject, _ func()) bool { return !slices.Contains(overlays.List(), o) })
	if top := overlays.Top(); top != below { // a phone picks files in the system's own window
		u.dismiss[top] = dismiss
	}
}

func (u *ui) showError(err error) { u.openDialog(dialog.NewError(plain(err), u.w)) }

// showErrorFirst shows err and, once it is closed, the first-run settings if they are due: opened at once, they would cover it.
func (u *ui) showErrorFirst(err error) {
	d := dialog.NewError(plain(err), u.w)
	d.SetOnClosed(u.setUp)
	u.openDialog(d)
}

// typedKey takes the keys that no widget in focus does.
func (u *ui) typedKey(e *fyne.KeyEvent) {
	if !closing(e) || u.closeTop() || e.Name != mobile.KeyBack || u.goBack() {
		return
	}
	// Fyne leaves the app on Back only while nothing listens for keys.
	if d, ok := fyne.CurrentApp().Driver().(mobile.Driver); ok {
		d.GoBack()
	}
}

// closeTop closes the dialog, menu or calendar on top, or the search with none, and reports whether it did.
func (u *ui) closeTop() bool {
	overlays := u.w.Canvas().Overlays()
	top := overlays.Top()
	if top == nil && u.store != nil && u.page == 0 && u.search.Visible() {
		u.closeSearch()
		return true
	}
	if dismiss := u.dismiss[top]; dismiss != nil {
		dismiss()
	} else if beside, ok := top.(fyne.Tappable); ok {
		beside.Tapped(&fyne.PointEvent{}) // a tap beside a menu or a calendar closes it, beside a dialog it does nothing
	}
	return overlays.Top() != top
}

func closing(e *fyne.KeyEvent) bool { return e.Name == fyne.KeyEscape || e.Name == mobile.KeyBack }

// Fyne gives a key to the widget in focus and to nothing else, and its fields drop the ones they have no use for.
// So the fields of a dialog and the search are these: they pass Escape and Back on to the window.
type (
	entry struct {
		widget.Entry
		typed
		digits bool // an amount: a phone types into it with its number keyboard
		typing bool // an amount in focus
	}
	selectEntry struct {
		widget.SelectEntry
		typed
	}
	picker struct{ widget.Select }
	check  struct{ widget.Check }
)

// typed is the part of a field that keeps it in view: a phone's keyboard may cover the field, so the scroll it sits in
// moves to it when it gets the focus and when the window changes its height.
type typed struct{ scroll *container.Scroll }

func (t *typed) sits() *typed { return t }

func (t *typed) show(field fyne.CanvasObject) {
	if t.scroll != nil {
		t.scroll.Refresh() // the field left may have just got a hint under it, which moves this one
		at := fyne.CurrentApp().Driver().AbsolutePositionForObject
		bringIn(t.scroll, at(field).Y-at(t.scroll).Y, field.Size().Height, t.scroll.Size().Height)
	}
}

// sitIn tells the fields among items that s is what scrolls them.
func sitIn(s *container.Scroll, items []*widget.FormItem) {
	for _, it := range items {
		if f, ok := it.Widget.(interface{ sits() *typed }); ok {
			f.sits().scroll = s
		}
	}
}

// showFocused scrolls s to the field in focus if it sits in s.
func showFocused(c fyne.Canvas, s *container.Scroll) {
	if f, ok := c.Focused().(interface {
		fyne.CanvasObject
		sits() *typed
	}); ok && f.sits().scroll == s {
		f.sits().show(f)
	}
}

func newEntry() *entry {
	e := &entry{}
	e.ExtendBaseWidget(e)
	return e
}

func newAmountEntry() *entry {
	e := newEntry()
	e.digits = true
	return e
}

func (f *entry) Keyboard() mobile.KeyboardType {
	if f.digits {
		return mobile.NumberKeyboard
	}
	return f.Entry.Keyboard()
}

func newPasswordEntry() *entry {
	e := newEntry()
	e.Password = true
	return e
}

func newSelectEntry(options []string) *selectEntry {
	e := &selectEntry{}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewSelectEntry sets it
	e.ExtendBaseWidget(e)
	e.SetOptions(options)
	return e
}

func newPicker(options []string) *picker {
	p := &picker{}
	p.Options = options
	p.ExtendBaseWidget(p)
	return p
}

func newCheck() *check {
	c := &check{}
	c.ExtendBaseWidget(c)
	return c
}

// Fyne tells a form of a wrong text only once its field is left. An amount tells at once, or Save would stay active and
// the tick shown for the "1,00" of "1,005".
func (f *entry) FocusGained() {
	if f.digits {
		f.typing, f.AlwaysShowValidationError = true, true
	}
	f.Entry.FocusGained()
	f.show(f)
}

func (f *entry) FocusLost() {
	f.typing = false
	f.Entry.FocusLost()
}

func (f *entry) SetOnValidationChanged(changed func(error)) {
	if changed == nil {
		f.Entry.SetOnValidationChanged(nil)
		return
	}
	f.Entry.SetOnValidationChanged(func(err error) {
		if err != nil && f.typing {
			err = errors.New("") // no words yet: "0" on the way to "0,50" is no mistake
		}
		changed(err)
	})
}

func (f *selectEntry) FocusGained() { f.SelectEntry.FocusGained(); f.show(f) }

func (f *entry) TypedKey(e *fyne.KeyEvent)       { typeInto(f, &f.Entry, e) }
func (f *selectEntry) TypedKey(e *fyne.KeyEvent) { typeInto(f, &f.SelectEntry, e) }
func (f *picker) TypedKey(e *fyne.KeyEvent)      { typeInto(f, &f.Select, e) }
func (f *check) TypedKey(e *fyne.KeyEvent)       { typeInto(f, &f.Check, e) }
func (f *dateField) TypedKey(e *fyne.KeyEvent)   { typeInto(f, &f.Button, e) }

// typeInto gives e to the window if it is for closing what is on top, else to field, the Fyne widget inside on.
func typeInto(on fyne.CanvasObject, field fyne.Focusable, e *fyne.KeyEvent) {
	if !closing(e) {
		field.TypedKey(e)
	} else if c := fyne.CurrentApp().Driver().CanvasForObject(on); c != nil && c.OnTypedKey() != nil {
		c.OnTypedKey()(e)
	}
}
