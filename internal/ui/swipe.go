package ui

import (
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// swiper fills a scroll and takes the finger in it. One that goes along the page scrolls the page, one that goes across
// is for across to deal with; which of the two its first step decides, so a scroll that bends never turns the page. Only
// a phone's build has it take drags (swipe_mobile.go): a mouse that moves a little during a click would drag it and lose
// the click.
type swiper struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	page     *container.Scroll      // nil for none
	lean     float32                // how many times further across than along the first step of a finger across goes
	across   func(by, gone float32) // a step of the finger, and how far across it is with it
	dragging bool
	aside    bool // the finger goes across
	gone     float32
}

func (s *swiper) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(s.content) }

func (s *swiper) drag(by fyne.Delta) {
	if !s.dragging {
		s.dragging, s.aside, s.gone = true, abs(by.DX) > s.lean*abs(by.DY), 0
	}
	if !s.aside {
		if s.page == nil {
			return
		}
		s.page.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.NewDelta(0, by.DY)})
		return
	}
	s.gone += by.DX
	s.across(by.DX, s.gone)
}

func (s *swiper) dragEnd() { s.dragging = false }

func abs(x float32) float32 { return float32(math.Abs(float64(x))) }

// newPage is a page that scrolls, and that a finger across it turns.
func (u *ui) newPage(content fyne.CanvasObject) *container.Scroll {
	s := newTurner(content, u.turnPage)
	s.page = container.NewVScroll(s)
	return s.page
}

// newTurner is content that a finger across it turns, on (by 1) or back (-1), once it has gone swipeFar: at once, not at
// the end of the drag, which comes only after the flick has run out. A finger turns once, however it trembles there.
func newTurner(content fyne.CanvasObject, turn func(by int)) *swiper {
	turned := false
	s := &swiper{content: content, lean: 1.5} // a thumb scrolls in an arc: across is well off the vertical
	s.across = func(by, gone float32) {
		if gone == by { // the finger's first step
			turned = false
		}
		if turned || abs(gone) <= swipeFar {
			return
		}
		turned = true
		if gone < 0 {
			turn(1)
		} else {
			turn(-1)
		}
	}
	s.ExtendBaseWidget(s)
	return s
}

// newShelfRow is the shelf, holding content: it scrolls sideways, and leaves a finger that goes up or down to the page it
// lies on, for the caller to set.
func newShelfRow(content fyne.CanvasObject) (*container.Scroll, *swiper) {
	s := &swiper{content: content, lean: 1}
	s.ExtendBaseWidget(s)
	row := container.NewHScroll(s)
	s.across = func(by, _ float32) {
		if by != 0 { // Fyne takes a drag of 0 across for one along, turned by a wheel
			row.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.NewDelta(by, 0)})
		}
	}
	return row, s
}

// swipeFar is how far a finger goes across a page to turn it, or across the header to another month.
const swipeFar = 48

// turnPage goes from Entries to Totals (by 1) or back (-1), the new page sliding in from its side.
func (u *ui) turnPage(by int) {
	i := u.page + by
	if i < 0 || !u.withMonth(i) {
		return
	}
	u.showPage(i)
	u.slideIn(by)
}

// turnMonth goes to the month after (by 1) or before (-1), sliding in from its side.
func (u *ui) turnMonth(by int) {
	u.shiftMonth(by)
	u.slideIn(by)
}

// slideIn has the page on screen come in from the right (by 1) or the left (-1).
func (u *ui) slideIn(by int) {
	if p := u.pages[u.page]; fyne.CurrentApp().Settings().ShowAnimations() {
		canvas.NewPositionAnimation(fyne.NewPos(float32(by)*u.w.Canvas().Size().Width/3, 0), fyne.Position{}, canvas.DurationShort, p.Move).Start()
	}
}
