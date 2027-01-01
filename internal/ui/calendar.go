package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// Weekday names by time.Weekday, from Sunday.
var (
	weekdayShort = []string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}
	weekdayNames = []string{"Воскресенье", "Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота"}
)

// weekStart is the day this device's weeks start on: Monday unless its settings say Sunday.
var weekStart = time.Monday

// column is d's place in a week that starts on weekStart, 0 to 6.
func column(d time.Weekday) int { return int(d-weekStart+7) % 7 }

func weekend(d time.Weekday) bool { return d == time.Saturday || d == time.Sunday }

// weekHead is the row of weekday names over a month's days, from weekStart, weekends red.
func weekHead() fyne.CanvasObject {
	head := make([]fyne.CanvasObject, 7)
	for i := range head {
		w := (weekStart + time.Weekday(i)) % 7
		l := axisLabel(tr(weekdayShort[w]), weekend(w))
		l.Alignment = fyne.TextAlignCenter
		if weekend(w) {
			l.Color = theme.ColorNameError
		}
		head[i] = l
	}
	return container.NewGridWithColumns(7, head...)
}

// calendar shades each day of the month on screen by what it spent, from little to much as the heat table does:
// days that spent nothing grey, days still to come outlined, today framed. A tap on a day with entries opens them.
// nil when the month spent nothing.
func (u *ui) calendar() fyne.CanvasObject {
	days := daysIn(u.month)
	cum, err := u.spentByDay(u.entries, days)
	if err != nil || cum[days] <= 0 {
		return nil
	}
	spent := func(d int) float64 { return kopecks(cum[d] - cum[d-1]) }
	var top float64
	for d := 1; d <= days; d++ {
		top = max(top, spent(d))
	}
	gone := days // the days that have come
	running := u.monthRunning()
	switch {
	case running:
		gone = now().Day()
	case u.month.After(now()):
		gone = 0
	}
	dated := map[int]bool{}
	for _, e := range u.entries {
		if d, err := time.Parse(time.DateOnly, e.Date); err == nil {
			dated[d.Day()] = true
		}
	}

	cells := make([]fyne.CanvasObject, 0, 42)
	for range column(u.month.Weekday()) {
		cells = append(cells, spacer(0, 0))
	}
	for d := 1; d <= days; d++ {
		c := newDayCell(strconv.Itoa(d))
		step := 0 // how deep the cell's shade is
		switch v := spent(d); {
		case d > gone:
			c.bg.StrokeColor, c.bg.StrokeWidth = themeColor(theme.ColorNameInputBorder), 1
			c.day.Color = theme.ColorNamePlaceHolder
		case v <= 0:
			c.bg.FillColor = themeColor(theme.ColorNameInputBackground)
		default:
			step = min(len(heatColors)-1, int(float64(len(heatColors))*v/top))
			c.bg.FillColor = themeColor(heatColors[step])
			c.sum.Text = compact(v)
			if step == len(heatColors)-1 {
				c.day.Color, c.sum.Color = colorNameHeatInk, colorNameHeatInk
			}
		}
		// Red reads only on the palest shade: on the deeper pinks it sinks below 3:1, and the red head marks the column.
		if weekend(u.month.AddDate(0, 0, d-1).Weekday()) && step == 0 {
			c.day.Color = theme.ColorNameError
		}
		if running && d == gone {
			c.bg.StrokeColor, c.bg.StrokeWidth = themeColor(theme.ColorNameForeground), 2
		}
		if dated[d] {
			date := u.month.AddDate(0, 0, d-1).Format(time.DateOnly)
			c.onTap = func() { u.showDay(date) }
		}
		cells = append(cells, c)
	}
	return container.NewVBox(
		chartTitle(tr("Календарь расходов")),
		widget.NewRichText(caption(tr("Чем ярче, тем больше. Нажмите на день, чтобы открыть его"))),
		inset(weekHead()),
		inset(container.NewGridWithColumns(7, cells...)),
	)
}

// compact is an amount squeezed into a calendar or heat-table cell: "850", "1,2к", "1,5м".
func compact(x float64) string {
	if x >= 1e6 {
		return fmt.Sprintf(tr("%sм"), tenths(x/1e6))
	}
	if x >= 1e3 {
		return fmt.Sprintf(tr("%sк"), tenths(x/1e3))
	}
	return tenths(x)
}

// dayCell is a day of a calendar, or a month of a year: its name at the top, what it spent at the bottom, on a fill; tappable.
type dayCell struct {
	widget.BaseWidget
	bg       *canvas.Rectangle
	day, sum *colorText
	onTap    func()
}

func newDayCell(name string) *dayCell {
	c := &dayCell{bg: canvas.NewRectangle(color.Transparent), day: newColorText(name, theme.ColorNameForeground),
		sum: newColorText("", theme.ColorNameForeground)}
	c.bg.CornerRadius = 8
	c.day.TextSize, c.day.TextStyle.Bold = theme.CaptionTextSize(), true
	c.sum.TextSize, c.sum.Alignment = theme.CaptionTextSize()-1, fyne.TextAlignTrailing
	c.ExtendBaseWidget(c)
	return c
}

func (c *dayCell) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *dayCell) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.New(dayLayout{}, c.bg, c.day, c.sum))
}

// dayLayout fills the cell with its background (first object), the day (second) top left, the sum (third) bottom right.
type dayLayout struct{}

func (dayLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	day, sum := objs[1].MinSize(), objs[2].MinSize()
	return fyne.NewSize(max(day.Width, sum.Width)+2*theme.Padding(), day.Height+sum.Height+theme.Padding())
}

func (dayLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	p := theme.Padding()
	objs[0].Resize(size)
	day, sum := objs[1].MinSize(), objs[2].MinSize()
	objs[1].Move(fyne.NewPos(p, p/2))
	objs[1].Resize(day)
	objs[2].Move(fyne.NewPos(p, size.Height-sum.Height-p/2))
	objs[2].Resize(fyne.NewSize(size.Width-2*p, sum.Height))
}

// showDay lists the entries of date, "2006-01-02", and offers to open them on the Entries page.
func (u *ui) showDay(date string) {
	var es []ledger.Entry
	for _, e := range u.entries {
		if e.Date == date {
			es = append(es, e)
		}
	}
	t, err := u.store.Totals(es)
	if err != nil {
		u.showError(err)
		return
	}
	text := fmt.Sprintf(tr("Записей: %d"), len(es))
	if t.Expense.Main > 0 {
		text = fmt.Sprintf(tr("Потрачено %s · записей: %d"), money(t.Expense.Main), len(es))
	}
	if t.Missing > 0 {
		text += " · " + missingText(t.Missing, t.Missing, es[0].Date)
	}
	sum := widget.NewRichText(caption(text))
	sum.Wrapping = fyne.TextWrapWord
	rows := container.NewVBox(sum)
	for i, e := range es {
		if i > 0 {
			rows.Add(widget.NewSeparator())
		}
		chip := newChip(chipSize)
		u.setChip(chip, e)
		text, c := entryAmount(e)
		amount := widget.NewRichText(line(text, c, "", true))
		info := widget.NewRichText(line(categoryName(e.Category), "", "", true), caption(details(e.Author, e.Note)))
		info.Truncation = fyne.TextTruncateEllipsis
		rows.Add(container.NewBorder(nil, nil, chip, amount, info))
	}
	d, _ := time.Parse(time.DateOnly, date)
	title := fmt.Sprintf("%s, %s", tr(weekdayNames[d.Weekday()]), shortDate(date))
	dlg := dialog.NewCustomConfirm(title, tr("Открыть в записях"), tr("Закрыть"), rows, func(open bool) {
		if !open {
			return
		}
		u.from = time.Time{} // the day is in the month on screen
		u.showPage(0)
		u.scope = nil // a row tapped on Totals would hide the day's other entries
		u.closeSearch()
		if i := slices.IndexFunc(u.shown, func(e ledger.Entry) bool { return e.Date == date }); i >= 0 {
			u.reveal(i)
		}
	}, u.w)
	u.showFitted(dlg)
}

// dateField picks a day on a month laid out like the spending calendar: weeks from weekStart, weekends red, today
// framed. Its date is "2006-01-02" with no time of day, so no time zone moves it to another day.
type dateField struct {
	widget.Button
	date      string
	OnChanged func(date string)
	canvas    fyne.Canvas // where its calendar opens; asked of the driver, it is nil for a field not yet drawn
}

func newDateField(date string, c fyne.Canvas) *dateField {
	f := &dateField{canvas: c}
	f.Icon, f.Alignment, f.OnTapped = theme.CalendarIcon(), widget.ButtonAlignLeading, f.open
	f.ExtendBaseWidget(f)
	f.SetDate(date)
	return f
}

// SetDate shows date, "2006-01-02", and reports it to OnChanged.
func (f *dateField) SetDate(date string) {
	f.date = date
	text := date
	if d, err := time.Parse(time.DateOnly, date); err == nil {
		text = fmt.Sprintf("%s %d", shortDate(date), d.Year())
	}
	f.SetText(text)
	if f.OnChanged != nil {
		f.OnChanged(date)
	}
}

// open shows the month of the date under the field, as Fyne's date entry does, to page through and tap a day.
func (f *dateField) open() {
	d, err := time.Parse(time.DateOnly, f.date)
	if err != nil {
		d, _ = time.Parse(time.DateOnly, now().Format(time.DateOnly))
	}
	month := d.AddDate(0, 0, 1-d.Day())
	var pop *widget.PopUp
	body := container.NewVBox()
	var fill func()
	fill = func() {
		cells := make([]fyne.CanvasObject, 0, 42)
		for range column(month.Weekday()) {
			cells = append(cells, spacer(0, 0))
		}
		today := now().Format(time.DateOnly)
		for day := month; day.Month() == month.Month(); day = day.AddDate(0, 0, 1) {
			date := day.Format(time.DateOnly)
			cell := newDayCell(strconv.Itoa(day.Day()))
			switch {
			case date == f.date:
				cell.bg.FillColor, cell.day.Color = themeColor(theme.ColorNamePrimary), theme.ColorNameForegroundOnPrimary
			case weekend(day.Weekday()):
				cell.day.Color = theme.ColorNameError
			}
			if date == today {
				cell.bg.StrokeColor, cell.bg.StrokeWidth = themeColor(theme.ColorNameForeground), 2
			}
			cell.onTap = func() {
				pop.Hide()
				f.SetDate(date)
			}
			cells = append(cells, cell)
		}
		body.Objects = []fyne.CanvasObject{pageHead(monthTitle(month), func(by int) { month = month.AddDate(0, by, 0); fill() }), weekHead(), container.NewGridWithColumns(7, cells...)}
		body.Refresh()
	}
	fill()
	pop = widget.NewPopUp(container.NewPadded(body), f.canvas)
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(f)
	pop.ShowAtPosition(at.Add(fyne.NewPos(0, f.Size().Height)))
	pop.Resize(fyne.NewSize(max(f.Size().Width, pop.MinSize().Width), pop.MinSize().Height))
}
