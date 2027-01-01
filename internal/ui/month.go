package ui

import (
	"fmt"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// monthBar is the top of Entries and Totals: the month between its arrows, the family on screen if the device has
// several, and on Totals their sections. It does not scroll, so another month is a tap or a swipe away wherever the page is.
func (u *ui) monthBar() fyne.CanvasObject {
	u.title = widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	u.title.SizeName = theme.SizeNameSubHeadingText
	month := container.New(layout.NewCustomPaddedHBoxLayout(-theme.InnerPadding()), u.title, widget.NewIcon(theme.MenuDropDownIcon()))
	prev := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() { u.shiftMonth(-1) })
	next := widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() { u.shiftMonth(1) })
	u.chip = widget.NewButtonWithIcon("", theme.MenuDropDownIcon(), u.familyMenu)
	u.chip.IconPlacement = widget.ButtonIconTrailingText
	prev.Importance, next.Importance, u.chip.Importance = widget.LowImportance, widget.LowImportance, widget.LowImportance
	u.monthName = newTapArea(container.NewCenter(month), u.pickMonth)
	row := container.NewBorder(nil, nil, prev, container.NewHBox(next, u.chip), u.monthName)

	pad := theme.Padding()
	u.headRow = container.New(layout.NewCustomPaddedLayout(0, 2*pad, pad, pad), u.newHeadings())
	// Over the entries the bar is one with the blue that scrolls up under it; over Totals it ends the header itself.
	u.barFlat, u.barEnd = canvas.NewRectangle(themeColor(colorNameHeroTop)), heroBackground()
	white := container.NewThemeOverride(container.New(layout.NewCustomPaddedLayout(pad, 0, pad, pad), container.New(layout.NewCustomPaddedVBoxLayout(pad), row, u.headRow)), heroTheme{})
	white.Refresh() // or the arrows stay black: Fyne lays an icon out, and keeps its drawing, before it takes the new theme
	return newTurner(container.NewStack(u.barFlat, u.barEnd, u.offSides(white)), u.turnMonth)
}

func (u *ui) shiftMonth(d int) { u.showMonth(u.month.AddDate(0, d, 0)) }

// showMonth puts month on screen, its entries from the top. Totals stay scrolled as they are: there one month is set
// against another.
func (u *ui) showMonth(month time.Time) {
	u.newDay() // first, or reload would take the month that ended at midnight for the current one and move it on
	u.month, u.from = month, time.Time{}
	u.pages[0].ScrollToTop()
	u.reload()
	u.showUp()
}

// pickMonth lays the twelve months of a year under the month's name, each with what it spent, to go straight to one.
func (u *ui) pickMonth() {
	year := u.month.Year()
	var pop *widget.PopUp
	body := container.NewStack()
	var fill func() bool
	fill = func() bool {
		months, err := u.store.Months(strconv.Itoa(year))
		if err != nil {
			u.showError(err)
			return false
		}
		cells := make([]fyne.CanvasObject, 12)
		for i := range cells {
			m := time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, time.Local)
			cell := newDayCell(monthAbbr(m))
			t := months[m.Format("2006-01")]
			if t.Expense.Main > 0 {
				cell.sum.Text = compact(t.Expense.Main)
			}
			switch {
			case monthTitle(m) == monthTitle(u.month): // by name, as a trip moves midnight
				cell.bg.FillColor = themeColor(theme.ColorNamePrimary)
				cell.day.Color, cell.sum.Color = theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnPrimary
			case len(t.Own) == 0: // no entries: a way there all the same, to add the first
				cell.day.Color = theme.ColorNamePlaceHolder
			default:
				cell.bg.FillColor = themeColor(theme.ColorNameInputBackground)
			}
			if monthTitle(m) == monthTitle(now()) {
				cell.bg.StrokeColor, cell.bg.StrokeWidth = themeColor(theme.ColorNameForeground), 2
			}
			cell.onTap = func() {
				pop.Hide()
				u.showMonth(m)
			}
			cells[i] = cell
		}
		head := pageHead(strconv.Itoa(year), func(by int) { year += by; fill() })
		body.Objects = []fyne.CanvasObject{container.NewBorder(head, nil, nil, nil, container.NewGridWithColumns(4, cells...))}
		body.Refresh()
		return true
	}
	if !fill() {
		return
	}
	pop = widget.NewPopUp(container.NewPadded(body), u.w.Canvas())
	window, gap := u.w.Canvas().Size().Width, 2*theme.Padding()
	size := pop.MinSize().Max(fyne.NewSize(min(320, window-2*gap), 210)) // a finger hits a month of 50 high
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(u.monthName).AddXY((u.monthName.Size().Width-size.Width)/2, u.monthName.Size().Height)
	at.X = max(gap, min(at.X, window-gap-size.Width)) // the name stands left of the family's
	pop.ShowAtPosition(at)
	pop.Resize(size)
}

// pageHead is the head of a calendar that pages: title between two arrows that turn it back (-1) and on (1).
func pageHead(title string, turn func(by int)) fyne.CanvasObject {
	prev := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() { turn(-1) })
	next := widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() { turn(1) })
	prev.Importance, next.Importance = widget.LowImportance, widget.LowImportance
	return container.NewBorder(nil, nil, prev, next, widget.NewLabelWithStyle(title, fyne.TextAlignCenter, fyne.TextStyle{Bold: true}))
}

func monthTitle(month time.Time) string {
	return fmt.Sprintf("%s %d", tr(monthNames[month.Month()-1]), month.Year())
}
