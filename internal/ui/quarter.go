package ui

import (
	"fmt"
	"image/color"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// settling is how many days after its end a quarter closes: statements come weeks late.
const settling = 14

// verdict is how a quarter stands, as a company closes its own: in plus, in minus, or not closed yet.
type verdict struct {
	span
	mood        mood // moodWork until it closes, moodSleep if it cannot be judged for want of a rate
	title, text string
	saved       float64             // income less expense
	ink         fyne.ThemeColorName // of saved, none until it is final
	goal        int                 // percent
}

// verdict judges the last of quarters; ok is false for one with nothing to say of: still to come, over without an entry,
// or of a family that enters no income, whose every quarter would close in minus. A quarter closed is worked out anew each
// time, as entries still come.
func (u *ui) verdict(quarters []span) (v verdict, ok bool) {
	if !slices.ContainsFunc(quarters, func(s span) bool { return s.Income.Main > 0 }) {
		return v, false
	}
	v.span = quarters[len(quarters)-1]
	end := v.start.AddDate(0, 3, 0)
	in, out := math.Round(100*v.Income.Main), math.Round(100*v.Expense.Main) // whole, so a goal just reached is reached
	v.saved = (in - out) / 100
	v.goal, _ = u.store.Goal(end.AddDate(0, -1, 0).Format("2006-01")) // the one it ended with; on error the default
	title := ""
	switch {
	case v.start.After(now()):
		return v, false
	case end.After(now()):
		left := 0
		for d := now(); d.Before(end); d = d.AddDate(0, 0, 1) { // today too
			left++
		}
		v.mood, title, v.text = moodWork, tr("%s ещё идёт"), fmt.Sprintf(tr("Осталось дней: %d"), left)
	case in == 0 && out == 0 && v.Missing == 0:
		return v, false
	case end.AddDate(0, 0, settling).After(now()):
		v.mood, title = moodWork, tr("%s: подводим итоги")
		v.text = fmt.Sprintf(tr("Закроется %s. Добавьте записи, которых не хватает"), shortDate(end.AddDate(0, 0, settling).Format(time.DateOnly)))
	case v.Missing > 0:
		v.mood, title, v.text = moodSleep, tr("%s закрыт"), missingText(v.Missing, v.Missing, v.start.Format(time.DateOnly))
	case in < out:
		v.mood, title, v.text, v.ink = moodMinus, tr("%s закрыт в минусе"), tr("Расходы больше доходов"), savedInk(v.saved)
	default:
		v.mood, title, v.ink = monthMood(in, out, v.goal), tr("%s закрыт в плюсе"), savedInk(v.saved)
		if in == out {
			title = tr("%s закрыт в ноль")
		}
		v.text = fmt.Sprintf(tr("Отложено %.0f%%, цель %d%%"), math.Floor(100*(in-out)/in), v.goal)
	}
	if v.mood == moodWork && v.Missing > 0 {
		v.text += " · " + leftOut(v.Missing, v.Missing)
	}
	v.title = fmt.Sprintf(title, spanName(v.start, 3, false))
	return v, true
}

// signed is x with its sign, "+1 000,00 ₽" or "−1 000,00 ₽"; zero has none.
func signed(x float64) string {
	switch x = kopecks(x); {
	case x > 0:
		return "+" + money(x)
	case x < 0:
		return "−" + money(-x)
	}
	return money(0)
}

// known reports whether the family had entries by the month of start; if not, it entered only a part of what starts there.
func known(months map[string]ledger.Totals, start time.Time) bool {
	return slices.Min(slices.Collect(maps.Keys(months))) <= start.Format("2006-01")
}

// wholeYear is what the year of the last of quarters came to, its fourth; ok is false for an earlier one, for a year
// entered only in part and for one that waits for a rate.
func wholeYear(quarters []span, months map[string]ledger.Totals) (saved float64, ok bool) {
	last := quarters[len(quarters)-1].start
	for _, q := range quarters {
		if q.start.Year() == last.Year() {
			saved += q.Income.Main - q.Expense.Main
			if q.Missing > 0 {
				return 0, false
			}
		}
	}
	return saved, last.Month() == time.October && known(months, last.AddDate(0, -9, 0))
}

// quarterReport opens the trends by quarter: how the one on screen closed, its income and spending against the quarter
// before and the same one a year ago, and after the fourth the whole year. One still running has its time in place of the
// goal, one not closed yet neither. nil with nothing to say.
func (u *ui) quarterReport(quarters []span, months map[string]ledger.Totals) fyne.CanvasObject {
	v, ok := u.verdict(quarters)
	if !ok {
		return nil
	}
	u.teller.setMood(v.mood)
	title, said := widget.NewRichText(line(v.title, "", "", true)), widget.NewRichText(caption(v.text))
	title.Wrapping, said.Wrapping = fyne.TextWrapWord, fyne.TextWrapWord
	sum, size := signed(v.saved), theme.SizeNameHeadingText
	if fyne.MeasureText(sum, theme.Size(size), fyne.TextStyle{Bold: true}).Width > 180 { // millions, beside the hamster on a phone 320 wide
		size = theme.SizeNameSubHeadingText
	}
	lines := container.New(layout.NewCustomPaddedVBoxLayout(theme.LineSpacing()-2*theme.InnerPadding()),
		title, widget.NewRichText(line(sum, v.ink, size, true)), said) // the sum apart, or it wraps between its thousands
	rows := container.NewVBox(container.NewBorder(nil, nil, container.NewCenter(u.teller), nil, container.New(middle{}, lines)))
	final := v.mood != moodWork && v.mood != moodSleep
	switch {
	case v.start.AddDate(0, 3, 0).After(now()):
		rows.Add(timeBar(v.start))
	case final && v.saved > 0:
		goal := v.Income.Main * float64(v.goal) / 100
		rows.Add(bullet(v.saved, goal, max(v.saved, 1.5*goal), colorNameIncomeMark))
	}
	base := func(back int, kind string) float64 { // 0 without one, or with a part of one
		at := len(quarters) - 1 - back
		if !final || at < 0 || !known(months, quarters[at].start) {
			return 0
		}
		m, _ := whole(quarters[at].Totals).Of(kind)
		return m.Main
	}
	for _, kind := range []string{ledger.Income, ledger.Expense} {
		title, color := kindHead(kind)
		m, _ := v.Of(kind)
		rows.Add(statRow(widget.NewRichText(line(title, "", "", false)), money(m.Main), "", color,
			facts(trend(tr("за квартал"), m.Main, base(1, kind), kind), trend(tr("за год"), m.Main, base(4, kind), kind)), nil))
	}
	if year, ok := wholeYear(quarters, months); ok && final {
		rows.Add(statRow(widget.NewRichText(line(fmt.Sprintf(tr("Весь %d год"), v.start.Year()), "", "", false)), signed(year), "", savedInk(year), facts(), nil))
	}
	return rows
}

// savedInk is the colour of what was saved, none of zero.
func savedInk(saved float64) fyne.ThemeColorName {
	switch x := kopecks(saved); {
	case x > 0:
		return colorNameIncome
	case x < 0:
		return colorNameExpense
	}
	return ""
}

// timeBar is how much of the quarter from start is gone, a bar for each of its months: blue, as time is not money.
func timeBar(start time.Time) fyne.CanvasObject {
	cells := container.NewGridWithColumns(3)
	for i := range 3 {
		m := start.AddDate(0, i, 0)
		gone := 0.0
		if now().After(m) {
			gone = min(1, now().Sub(m).Hours()/24/float64(daysIn(m)))
		}
		name := axisLabel(monthAbbr(m), monthTitle(m) == monthTitle(now()))
		name.Alignment = fyne.TextAlignCenter
		cells.Add(container.NewVBox(bullet(gone, 0, 1, theme.ColorNamePrimary), name))
	}
	return cells
}

// quarterBars draws what each of quarters kept back as a bar h high, up in gold and down in pink, the last one solid, on
// its number.
func quarterBars(quarters []span, h float32) *plot {
	p := &plot{w: float32(len(quarters)), h: h, bar: 26}
	p.add(newLine(themeColor(theme.ColorNameInputBorder), 1), mark{x1: p.w})
	for i, q := range quarters {
		saved := float32(q.Income.Main - q.Expense.Main)
		p.lo, p.hi = min(p.lo, saved), max(p.hi, saved)
		p.add(savedBar(saved, colorNameIncomeMark, i == len(quarters)-1), mark{x0: float32(i), x1: float32(i + 1), y1: saved})
	}
	if p.hi == p.lo {
		p.hi = 1 // all broke even: a flat line
	}
	return p
}

// savedBar is a bar of a chart of savings, up in hue or down in spending's pink, rounded at its end and square on the
// baseline; the last one is solid.
func savedBar(saved float32, hue fyne.ThemeColorName, last bool) *canvas.Rectangle {
	if saved < 0 {
		hue = colorNameExpenseMark
	}
	var fill color.Color = faded(hue)
	if last {
		fill = themeColor(hue)
	}
	bar := canvas.NewRectangle(fill)
	if saved >= 0 {
		bar.TopLeftCornerRadius, bar.TopRightCornerRadius = 4, 4
	} else {
		bar.BottomLeftCornerRadius, bar.BottomRightCornerRadius = 4, 4
	}
	return bar
}

// quarterBalance charts what each of quarters kept back, its sum on its bar and the years under them; nil when they are
// empty.
func quarterBalance(quarters []span) fyne.CanvasObject {
	if !slices.ContainsFunc(quarters, func(s span) bool { return s.Income.Main+s.Expense.Main != 0 }) {
		return nil
	}
	p := quarterBars(quarters, 120)
	room := (p.hi - p.lo) / 5 // for the sums
	p.hi += room
	if p.lo < 0 {
		p.lo -= room
	}
	years := &plot{w: p.w, hi: 1, h: 1}
	from := 0
	for i, q := range quarters {
		x, last := float32(i)+0.5, i == len(quarters)-1
		p.add(axisLabel(fmt.Sprintf(tr("%d кв"), int(q.start.Month())/3+1), last), mark{x0: x, axis: true})
		saved := q.Income.Main - q.Expense.Main
		at, sum := room/2, compact(threeDigits(math.Abs(saved)))
		switch {
		case kopecks(saved) > 0:
			sum = "+" + sum
		case kopecks(saved) < 0:
			at, sum = -at, "−"+sum
		}
		p.add(axisLabel(sum, last), mark{x0: x, y0: float32(saved) + at})
		if last || quarters[i+1].start.Year() != q.start.Year() {
			years.add(newLine(themeColor(theme.ColorNameInputBorder), 1), mark{x0: float32(from) + 0.1, x1: float32(i) + 0.9})
			years.add(axisLabel(strconv.Itoa(q.start.Year()), last), mark{x0: float32(from+i+1) / 2, axis: true})
			from = i + 1
		}
	}
	return container.NewVBox(chartTitle(balanceTitle(1)), p.container(), years.container())
}

// threeDigits rounds x to its first three: in full, "161,7к" is wider than its bar. It keeps the tenths of an amount under 100.
func threeDigits(x float64) float64 {
	step := math.Pow(10, math.Floor(math.Log10(max(x, 10)))-2)
	return math.Round(x/step) * step
}

func balanceTitle(scale int) string {
	return [...]string{tr("Баланс по месяцам"), tr("Баланс по кварталам"), tr("Баланс по годам")}[scale]
}

// quarterCard tells on the entries how the last quarter closed, for a month from that day on, so it meets even those who
// only come to load a statement, until the cross closes it on this device. A tap opens the quarter. nil when there is
// nothing to tell, a rate is still to come or the family has entered only a part of the quarter.
func (u *ui) quarterCard() fyne.CanvasObject {
	day := now().AddDate(0, 0, -settling)
	if day.Month()%3 != 1 {
		return nil
	}
	start := monthOf(day).AddDate(0, -3, 0)
	key := start.Format("2006-01")
	if shut, _ := u.store.Get("quarter"); shut == key { // on error it shows once more
		return nil
	}
	months := map[string]ledger.Totals{}
	for _, year := range []int{start.Year() - 1, start.Year()} { // the one before has bars too, and tells a year entered in part
		m, err := u.store.Months(strconv.Itoa(year))
		if err != nil {
			return nil // the entries stand without it
		}
		maps.Copy(months, m)
	}
	quarters := spansTo(months, start, 3, 4)
	v, ok := u.verdict(quarters)
	if !ok || v.Missing > 0 || !known(months, start) {
		return nil
	}

	lines := []widget.RichTextSegment{caption(v.text)}
	if year, ok := wholeYear(quarters, months); ok {
		lines = append(lines, caption(fmt.Sprintf(tr("Весь год: %s"), signed(year))))
	}
	said := widget.NewRichText(lines...)
	said.Wrapping = fyne.TextWrapWord
	more := container.NewHBox(widget.NewRichText(line(tr("Итоги квартала"), colorNameAccent, "", true)), widget.NewIcon(theme.NewColoredResource(theme.NavigateNextIcon(), colorNameAccent)))
	left := container.New(layout.NewCustomPaddedVBoxLayout(-theme.InnerPadding()), widget.NewRichText(line(signed(v.saved), v.ink, theme.SizeNameSubHeadingText, true)), said, more)

	bars := quarterBars(quarters, 66)
	for i, q := range quarters {
		bars.add(axisLabel(strconv.Itoa(int(q.start.Month())/3+1), i == len(quarters)-1), mark{x0: float32(i) + 0.5, axis: true})
	}
	width := canvas.NewRectangle(color.Transparent)
	width.SetMinSize(fyne.NewSize(28*float32(len(quarters)), 0))

	cross := widget.NewButtonWithIcon("", theme.CancelIcon(), func() {
		if err := u.store.Set("quarter", key); err != nil {
			u.showError(err)
		}
		u.tipped = true // no tip takes its place at once
		u.reload()
	})
	cross.Importance = widget.LowImportance
	head := container.NewBorder(nil, nil, nil, cross, widget.NewRichText(line(v.title, "", "", true)))
	return panel(newTapArea(container.New(layout.NewCustomPaddedVBoxLayout(-theme.InnerPadding()), head,
		container.NewBorder(nil, nil, nil, container.NewStack(width, bars.container()), left)), func() { u.openQuarter(start) }))
}

// work has the hamster over a quarter still running write for a while, as the trends or their scale are picked.
func (u *ui) work() {
	if u.section == sectionTrends && u.scale == 1 && u.teller.mood == moodWork {
		u.teller.Tapped(nil)
	}
}

// openQuarter shows the quarter from start among the trends.
func (u *ui) openQuarter(start time.Time) {
	u.newDay()                            // first, or the month that ended at midnight would be the one to come back to
	u.scale, u.section = 1, sectionTrends // before the month, which fills them
	u.showPage(1)
	from := u.month
	u.showMonth(start.AddDate(0, 2, 0))
	u.from = from
	u.showSection(sectionTrends)
}

// leaveQuarter brings back the month openQuarter led away from, unless another was picked since: a month changed unseen
// would date new entries in the quarter just closed.
func (u *ui) leaveQuarter() {
	if !u.from.IsZero() {
		u.newDay() // first: a month that ended meanwhile moves it on
		u.showMonth(u.from)
	}
}
