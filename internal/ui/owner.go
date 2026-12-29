package ui

import "fyne.io/fyne/v2"

// Owner is what a phone says of whoever holds it.
type Owner int

const (
	NotOwner Owner = iota // or they closed the question
	IsOwner
	NoLock // the phone has no screen lock, so there is nothing to tell them by
)

// AskOwner has the phone ask for its owner's finger or face, or its own PIN, under title. answer may run off the UI
// goroutine, and never if the app asks again first. nil on a device that cannot ask; cmd/greedster sets it on Android.
var AskOwner func(title string, answer func(Owner))

// ask is AskOwner with its answer on the UI goroutine.
func ask(title string, answer func(Owner)) {
	AskOwner(title, func(o Owner) { fyne.Do(func() { answer(o) }) })
}

// asOwner runs do once the phone's owner agrees, or at once on a device that cannot tell who that is.
func asOwner(title string, do func()) {
	if AskOwner == nil {
		do()
		return
	}
	ask(title, func(o Owner) {
		if o != NotOwner {
			do()
		}
	})
}
