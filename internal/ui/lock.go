package ui

import (
	"errors"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// lockAfter is how long the app may be off the screen and still open without a question: a look into the bank's app for
// a sum takes less.
const lockAfter = time.Minute

// HideInRecents keeps the app's picture out of the phone's list of recent apps. Only cmd/greedster on Android needs it.
var HideInRecents = func(hide bool) {}

// locks says whether this device's settings have the app ask for the phone's owner.
func (u *ui) locks() bool {
	on, err := u.home.Get("lock")
	return AskOwner != nil && (on != "" || err != nil)
}

// lock takes the window over until the phone's owner agrees, if the settings ask for that. Only the window: sync, imports
// and the rest of the work in the background go on.
func (u *ui) lock() {
	if !u.locks() {
		return
	}
	open := func() {
		asOwner(tr("Вход в Greedster"), func() {
			u.left = now() // on Android 10 the PIN is typed off the app's screen, for over a minute at times, and wake runs next
			u.w.unlock()
			u.paintBars()
		})
	}
	button := widget.NewButton(tr("Открыть"), open) // the phone's question may be closed, or gone after a call
	button.Importance = widget.HighImportance
	u.w.lock(container.NewCenter(container.NewVBox(newPicture(hamsterIcon(moodPlus), 128, 128), button)))
	u.paintBars()
	open()
}

// lockRow is the row of settings that turns the lock on and off, each only for the phone's owner.
func (u *ui) lockRow() *menuRow {
	title := tr("Вход по отпечатку или PIN")
	state := func() string {
		if u.locks() {
			return tr("Включён")
		}
		return tr("Выключен")
	}
	var r *menuRow
	r = newMenuRow(hued(categoryColors[1], drawing("key")), title, func() {
		ask(title, func(o Owner) {
			on := map[bool]string{false: "on"}[u.locks()]
			switch {
			case o == NotOwner:
				return
			case o == NoLock && on != "":
				u.showError(errors.New(tr("Сначала включите блокировку экрана в настройках телефона")))
				return
			}
			if err := u.home.Set("lock", on); err != nil {
				u.showError(err)
				return
			}
			HideInRecents(on != "")
			r.setValue(state())
		})
	})
	r.setValue(state())
	return r
}

// lockWindow is the app's window. While it is locked the screen of the lock is all that is in it, and what the app puts
// there waits outside. An overlay would not do: a dialog that work in the background opens would come over it, and
// Fyne takes it away along with one that closes under it.
type lockWindow struct {
	fyne.Window
	locked   bool
	content  fyne.CanvasObject // these two wait, only while locked
	overlays []fyne.CanvasObject
}

func (w *lockWindow) lock(screen fyne.CanvasObject) {
	if !w.locked {
		w.Window.Canvas().Unfocus() // closes the keyboard
		on := w.Window.Canvas().Overlays()
		w.content, w.overlays = w.Window.Content(), slices.Clone(on.List())
		if len(w.overlays) > 0 {
			on.Remove(w.overlays[0]) // and all over it
		}
		w.locked = true
	}
	w.Window.SetContent(screen)
}

func (w *lockWindow) unlock() {
	if !w.locked {
		return
	}
	content, overlays := w.content, w.overlays
	w.locked, w.content, w.overlays = false, nil, nil
	w.Window.SetContent(content)
	content.Refresh() // the theme may have changed meanwhile
	for _, o := range overlays {
		w.Window.Canvas().Overlays().Add(o)
		o.Refresh()
	}
}

func (w *lockWindow) Content() fyne.CanvasObject {
	if w.locked {
		return w.content
	}
	return w.Window.Content()
}

func (w *lockWindow) SetContent(o fyne.CanvasObject) {
	if w.locked {
		w.content = o
		return
	}
	w.Window.SetContent(o)
}

func (w *lockWindow) Canvas() fyne.Canvas { return lockCanvas{w.Window.Canvas(), w} }

type lockCanvas struct {
	fyne.Canvas
	w *lockWindow
}

func (c lockCanvas) Overlays() fyne.OverlayStack {
	if c.w.locked {
		return waiting{c.w}
	}
	return c.Canvas.Overlays()
}

// waiting is the stack of a locked window's overlays, by the rules of Fyne's own.
type waiting struct{ w *lockWindow }

func (s waiting) Add(o fyne.CanvasObject)   { s.w.overlays = append(s.w.overlays, o) }
func (s waiting) List() []fyne.CanvasObject { return s.w.overlays }

func (s waiting) Remove(o fyne.CanvasObject) {
	if i := slices.Index(s.w.overlays, o); i >= 0 {
		s.w.overlays = s.w.overlays[:i]
	}
}

func (s waiting) Top() fyne.CanvasObject {
	if len(s.w.overlays) == 0 {
		return nil
	}
	return s.w.overlays[len(s.w.overlays)-1]
}
