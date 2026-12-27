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
	page     *container.Scroll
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
	s := &swiper{content: content, lean: 1.5, across: u.swiped} // a thumb scrolls in an arc: across is well off the vertical
	s.ExtendBaseWidget(s)
	s.page = container.NewVScroll(s)
	return s.page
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

// swipeFar is how far a finger goes across a page to turn it.
const swipeFar = 48

// swiped turns the page once a finger has gone swipeFar across it: at once, not at the end of the drag, which comes only
// after the flick has run out.
func (u *ui) swiped(by, gone float32) {
	switch {
	case abs(gone-by) > swipeFar:
	case gone < -swipeFar:
		u.turnPage(1)
	case gone > swipeFar:
		u.turnPage(-1)
	}
}

// turnPage goes from Entries to Totals (by 1) or back (-1), the new page sliding in from its side.
func (u *ui) turnPage(by int) {
	i := u.page + by
	if i < 0 || !u.withMonth(i) {
		return
	}
	u.showPage(i)
	if p := u.pages[i]; fyne.CurrentApp().Settings().ShowAnimations() {
		canvas.NewPositionAnimation(fyne.NewPos(float32(by)*u.w.Canvas().Size().Width/3, 0), fyne.Position{}, canvas.DurationShort, p.Move).Start()
	}
}
