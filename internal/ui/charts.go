package ui

import (
	"cmp"
	"fmt"
	"image/color"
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

// plot lays out chart marks given in data units: x from start to w, y from lo up to hi over h pixels, with a band
// under it for axis labels and one right of it for scale labels when a mark asks for them. Its objects pair with
// marks by index.
type plot struct {
	w, lo, hi, h float32
	start        float32 // below 0 for air before a mark at 0
	bar          float32 // the widest a bar may be, in pixels: it never fills its slot, the rest is air
	marks        []mark
	objs         []fyne.CanvasObject
}

// mark places an object: a line from (x0, y0) to (x1, y1); any other object over x0..x1 a bar from y0 to y1; one
// with no width, such as a dot or a label, centred on (x0, y0), or with axis set, in the axis band under x0, or
// with scale set, in the scale band right of the plot by y0.
type mark struct {
	x0, y0, x1, y1 float32
	axis, scale    bool
	flush          bool // a bar that fills its slot edge to edge, so a run of them reads as one band
}

func (p *plot) add(o fyne.CanvasObject, m mark) {
	p.objs = append(p.objs, o)
	p.marks = append(p.marks, m)
}

func (p *plot) container() *fyne.Container { return inset(container.New(p, p.objs...)) }

// inset pads a chart's marks in from the card's edge as far as its text sits, so text and marks share one left edge.
func inset(o fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(0, 0, theme.InnerPadding(), theme.InnerPadding()), o)
}

func (p *plot) axisBand() float32 {
	for i, m := range p.marks {
		if m.axis {
			return p.objs[i].MinSize().Height + theme.Padding()
		}
	}
	return 0
}

func (p *plot) scaleBand() float32 {
	var w float32
	for i, m := range p.marks {
		if m.scale {
			w = max(w, p.objs[i].MinSize().Width+theme.Padding())
		}
	}
	return w
}

func (p *plot) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(p.scaleBand(), p.h+p.axisBand())
}

func (p *plot) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	plotW := size.Width - p.scaleBand()
	sx, sy := plotW/(p.w-p.start), p.h/(p.hi-p.lo)
	x := func(v float32) float32 { return (v - p.start) * sx }
	y := func(v float32) float32 { return (p.hi - v) * sy }
	for i, o := range objs {
		m := p.marks[i]
		switch l, isLine := o.(*canvas.Line); {
		case isLine:
			a, b := fyne.NewPos(x(m.x0), y(m.y0)), fyne.NewPos(x(m.x1), y(m.y1))
			// Square ends: each line runs half its width past its points, so joined lines meet without a notch.
			if dx, dy := b.X-a.X, b.Y-a.Y; dx != 0 || dy != 0 {
				k := l.StrokeWidth / 2 / float32(math.Hypot(float64(dx), float64(dy)))
				a, b = a.SubtractXY(dx*k, dy*k), b.AddXY(dx*k, dy*k)
			}
			l.Position1, l.Position2 = a, b
			l.Refresh()
		case m.x1 > m.x0:
			w := min(x(m.x1)-x(m.x0)-2, p.bar) // 2 px of surface between neighbours
			left := (x(m.x0) + x(m.x1) - w) / 2
			if m.flush {
				w, left = x(m.x1)-x(m.x0)+1, x(m.x0) // 1 px into the next one, so no seam shows where pixels round
			}
			top, bottom := min(y(m.y0), y(m.y1)), max(y(m.y0), y(m.y1))
			o.Move(fyne.NewPos(left, top))
			o.Resize(fyne.NewSize(w, bottom-top))
		default: // dots and labels, centred on their point and kept inside
			s := o.MinSize()
			at := fyne.NewPos(x(m.x0)-s.Width/2, y(m.y0)-s.Height/2)
			switch {
			case m.axis:
				at.Y = p.h + theme.Padding()
			case m.scale:
				at.X = plotW + theme.Padding()
			}
			if !m.scale {
				at.X = max(0, min(at.X, plotW-s.Width))
			}
			o.Move(at)
			o.Resize(s)
		}
	}
}

// grid widens the plot from lo to hi out to whole round steps and draws a hairline at each, labelled in the scale band.
func (p *plot) grid(lo, hi float32) {
	step := niceStep(hi - lo)
	p.lo, p.hi = step*float32(math.Floor(float64(lo/step))), step*float32(math.Ceil(float64(hi/step)))
	for v := p.lo; v <= p.hi+step/2; v += step {
		c := theme.ColorNameSeparator
		if v == 0 {
			c = theme.ColorNameInputBorder // the baseline
		}
		p.add(newLine(themeColor(c), 1), mark{x0: p.start, x1: p.w, y0: v, y1: v})
		if v != 0 {
			p.add(axisLabel(scaleLabel(float64(v)), false), mark{y0: v, scale: true})
		}
	}
}

// niceStep is a round step (1, 2, 2.5 or 5 times a power of ten) that splits span into at most four.
func niceStep(span float32) float32 {
	if span <= 0 {
		return 1
	}
	for p := float32(1); ; p *= 10 {
		for _, k := range []float32{1, 2, 2.5, 5} {
			if span/(k*p) <= 4 {
				return k * p
			}
		}
	}
}

// scaleLabel is a chart scale's round amount in full with its currency, "8 000 ₽": "8 тыс" left readers guessing the unit.
func scaleLabel(x float64) string {
	sign := ""
	if x < 0 {
		sign, x = "−", -x
	}
	return sign + tenths(x) + " " + mainSign()
}

// tenths prints x with one decimal, dropped when it is 0: "1,5", "50".
func tenths(x float64) string {
	n := num().Amount(int64(math.Round(x*10)) * 10)
	n = n[:len(n)-1]
	if n[len(n)-1] == '0' {
		n = n[:len(n)-2]
	}
	return n
}

// rounded is a sum for a narrow place, in whole units but for one under 10, whose tenths tenths keeps: 0,40 € is not "0 €".
func rounded(x float64) float64 {
	if x < 10 {
		return x
	}
	return math.Round(x)
}

func newLine(c color.Color, width float32) *canvas.Line {
	l := canvas.NewLine(c)
	l.StrokeWidth = width
	return l
}

// newDot is a round mark of radius r: a rectangle, as a circle cannot say its size to a layout.
func newDot(c color.Color, r float32) *canvas.Rectangle {
	d := canvas.NewRectangle(c)
	d.CornerRadius = r
	d.SetMinSize(fyne.NewSquareSize(2 * r))
	return d
}

func axisLabel(text string, strong bool) *colorText {
	l := newColorText(text, theme.ColorNamePlaceHolder)
	l.TextSize = theme.CaptionTextSize()
	if strong {
		l.Color, l.TextStyle.Bold = theme.ColorNameForeground, true
	}
	return l
}

func chartTitle(text string) *widget.RichText {
	t := widget.NewRichText(line(text, "", theme.SizeNameSubHeadingText, true))
	t.Truncation = fyne.TextTruncateEllipsis
	return t
}

// monthAbbr is a month's name cut to three letters for a chart's axis: "Мар", "Mar".
func monthAbbr(m time.Time) string { return string([]rune(tr(monthNames[m.Month()-1]))[:3]) }

func daysIn(month time.Time) int {
	return time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, time.Local).Day()
}

// spentByDay adds up the spending of es by day: out[d] is what went out from the 1st to the end of day d, in the main currency.
// In float64, as Totals does: at 200 000 ₽ a float32 is more than a kopeck off, so only the drawing takes those.
func (u *ui) spentByDay(es []ledger.Entry, days int) ([]float64, error) {
	byDay := make([][]ledger.Entry, days+1)
	for _, e := range es {
		d, err := time.Parse(time.DateOnly, e.Date)
		if err == nil && e.Kind == ledger.Expense && d.Day() <= days {
			byDay[d.Day()] = append(byDay[d.Day()], e)
		}
	}
	out := make([]float64, days+1)
	for d := 1; d <= days; d++ {
		t, err := u.store.Totals(byDay[d])
		if err != nil {
			return nil, err
		}
		out[d] = out[d-1] + t.Expense.Main
	}
	return out, nil
}

// kopecks rounds a difference of two sums in the main currency: added up in another order, equal sums differ by some 1e-11.
func kopecks(x float64) float64 { return math.Round(100*x) / 100 }

// corridor spreads past, months added up day by day, over days: the least, the median and the most spent by each day.
// A month shorter than days stays at its total past its end.
func corridor(past [][]float64, days int) (lo, mid, hi []float64) {
	for d := 0; d <= days; d++ {
		v := make([]float64, len(past))
		for i, c := range past {
			v[i] = c[min(d, len(c)-1)]
		}
		slices.Sort(v)
		lo, mid, hi = append(lo, v[0]), append(mid, median(v)), append(hi, v[len(v)-1])
	}
	return lo, mid, hi
}

// median of sorted v, which is not empty.
func median(v []float64) float64 { return (v[(len(v)-1)/2] + v[len(v)/2]) / 2 }

// paceChart sets the month's spending, added up day by day, against the usual: the corridor of the three months
// before it that spent anything, from the least to the most spent by each day, with their median. A running month
// stops at today, a faint line carries it on to forecast, and a meter on top says how much is left before a usual
// month's spending. nil when neither this month nor those spent anything.
func (u *ui) paceChart(forecast float64) fyne.CanvasObject {
	days := daysIn(u.month)
	cur, err := u.spentByDay(u.entries, days)
	if err != nil {
		return nil // the totals stand without it
	}
	var past [][]float64
	var totals []float64
	for i := 1; i <= 3; i++ {
		m := u.month.AddDate(0, -i, 0)
		es, err := u.store.Month(m.Format("2006-01"))
		if err != nil {
			return nil
		}
		c, err := u.spentByDay(es, daysIn(m))
		if err != nil {
			return nil
		}
		if c[len(c)-1] > 0 {
			past, totals = append(past, c), append(totals, c[len(c)-1])
		}
	}
	upto := days
	running := u.monthRunning()
	if running {
		upto = now().Day()
	}
	spent := cur[upto]
	top := max(spent, cur[days], forecast)
	var lo, mid, hi []float64
	if len(past) > 0 {
		lo, mid, hi = corridor(past, days)
		top = max(top, hi[days])
	}
	if top <= 0 {
		return nil
	}
	out := container.NewVBox(chartTitle(tr("Темп расходов")))
	if running && len(past) > 0 {
		slices.Sort(totals)
		out.Add(u.meter(spent, median(totals), upto, days))
	}
	if len(past) > 0 { // the headline: this month against the usual, by today or whole
		vs, base := fmt.Sprintf(tr("к обычному на %d-е число"), upto), mid[upto]
		if !running {
			vs, base = tr("к обычному месяцу"), median(totals)
		}
		if base > 0 {
			out.Add(widget.NewRichText(inline(change(spent, base, ledger.Expense)), caption(" "+vs)))
		}
	}

	p := &plot{start: -0.5, w: float32(days), h: 140} // half a day of air, so the first step stands off the edge
	p.grid(0, float32(top))
	if lo != nil {
		for d := 1; d <= days; d++ {
			p.add(canvas.NewRectangle(themeColor(colorNameBand)), mark{x0: float32(d - 1), x1: float32(d), y0: float32(lo[d]), y1: float32(hi[d]), flush: true})
		}
		steps(p, mid, days, themeColor(theme.ColorNamePlaceHolder), 1)
	}
	if running {
		p.add(newLine(themeColor(theme.ColorNameInputBorder), 1), mark{x0: float32(upto), x1: float32(upto), y1: p.hi})
	}
	legend := []widget.RichTextSegment{dot(colorNameExpenseMark), inline(caption(tr(monthNames[u.month.Month()-1]) + " " + money(spent) + "   "))}
	if lo != nil {
		legend = append(legend, dot(colorNameMuted), inline(caption(tr("Прошлые месяцы"))))
	}
	if running && kopecks(forecast-spent) > 0 {
		p.add(newLine(faded(colorNameExpenseMark), 2), mark{x0: float32(upto), y0: float32(spent), x1: float32(days), y1: float32(forecast)})
		legend[len(legend)-1].(*widget.TextSegment).Style.Inline = false // the forecast on a line of its own: a phone has no room for it beside them
		legend = append(legend, caption(fmt.Sprintf(tr("к концу месяца ≈ %s"), money(forecast))))
	}
	steps(p, cur, upto, themeColor(colorNameExpenseMark), 2)
	p.add(newDot(themeColor(colorNameSurface), 6), mark{x0: float32(upto), y0: float32(spent)}) // a ring of surface where the lines meet
	p.add(newDot(themeColor(colorNameExpenseMark), 4), mark{x0: float32(upto), y0: float32(spent)})
	for _, d := range []int{1, 10, 20, days} {
		if !running || d < upto-3 || d > upto+3 { // today's label stands alone
			p.add(axisLabel(strconv.Itoa(d), false), mark{x0: float32(d) - 0.5, axis: true})
		}
	}
	if running {
		p.add(axisLabel(strconv.Itoa(upto), true), mark{x0: float32(upto) - 0.5, axis: true})
	}
	out.Add(p.container())
	out.Add(widget.NewRichText(legend...))
	return out
}

// steps draws v, a running total by day, up to day n as a staircase: up at the start of each day to its total, then flat across it.
func steps(p *plot, v []float64, n int, c color.Color, width float32) {
	for d := 1; d <= n; d++ {
		x := float32(d - 1)
		if v[d] != v[d-1] {
			p.add(newLine(c, width), mark{x0: x, y0: float32(v[d-1]), x1: x, y1: float32(v[d])})
		}
		p.add(newLine(c, width), mark{x0: x, y0: float32(v[d]), x1: x + 1, y1: float32(v[d])})
	}
}

// meter says how much of a usual month's spending is left with spent gone by day upto of days: a bar filled to the
// share spent, a tick at the share of the month gone.
func (u *ui) meter(spent, usual float64, upto, days int) fyne.CanvasObject {
	left := kopecks(usual - spent)
	head := []widget.RichTextSegment{caption(tr("Осталось до обычных расходов")), line(money(left), "", theme.SizeNameHeadingText, true)}
	if left < 0 {
		head = []widget.RichTextSegment{caption(tr("Сверх обычных расходов")), line(money(-left), colorNameExpense, theme.SizeNameHeadingText, true)}
	}
	track, fill, tick := canvas.NewRectangle(themeColor(theme.ColorNameInputBackground)), canvas.NewRectangle(themeColor(colorNameExpenseMark)), canvas.NewRectangle(themeColor(theme.ColorNameForeground))
	track.CornerRadius, fill.CornerRadius, tick.CornerRadius = 5, 5, 1
	under := []widget.RichTextSegment{caption(fmt.Sprintf(tr("Обычно за месяц ≈ %s"), money(usual)))}
	if left > 0 && upto < days {
		under = append(under, caption(fmt.Sprintf(tr("≈ %s в день до конца месяца"), money(left/float64(days-upto)))))
	}
	return container.NewVBox(widget.NewRichText(head...), inset(container.New(meterLayout{float32(spent / usual), float32(upto) / float32(days)}, track, fill, tick)), widget.NewRichText(under...))
}

// meterLayout is a track (first object) filled to share (second) and a tick (third) at at, both fractions of its width.
type meterLayout struct{ share, at float32 }

func (meterLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 18) }

func (m meterLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.NewPos(0, 4))
	objs[0].Resize(fyne.NewSize(size.Width, 10))
	objs[1].Move(fyne.NewPos(0, 4))
	objs[1].Resize(fyne.NewSize(size.Width*min(m.share, 1), 10))
	objs[2].Move(fyne.NewPos(size.Width*m.at-1, 0))
	objs[2].Resize(fyne.NewSize(2, size.Height))
}

// barChart draws v as bars on names, up in hue and down in spending's pink, the last one solid. Of more than 6 it names
// every few back from the last: whole names fit, and one letter leaves Mar and May alike.
func barChart(v []float32, names []string, hue fyne.ThemeColorName) *plot {
	p := &plot{w: float32(len(v)), h: 100, bar: 24}
	p.grid(min(0, slices.Min(v)), max(0, slices.Max(v)))
	step, last := 1, len(v)-1
	if len(v) > 6 {
		step = (len(v) + 3) / 4
	}
	for i, y := range v {
		c := hue
		if y < 0 {
			c = colorNameExpenseMark
		}
		var fill color.Color = faded(c)
		if i == last {
			fill = themeColor(c)
		}
		bar := canvas.NewRectangle(fill)
		if y >= 0 { // rounded at the data end, square on the baseline
			bar.TopLeftCornerRadius, bar.TopRightCornerRadius = 4, 4
		} else {
			bar.BottomLeftCornerRadius, bar.BottomRightCornerRadius = 4, 4
		}
		p.add(bar, mark{x0: float32(i), x1: float32(i + 1), y1: y})
		if (last-i)%step == 0 {
			p.add(axisLabel(names[i], i == last), mark{x0: float32(i) + 0.5, axis: true})
		}
	}
	return p
}

// spread is what cs come to in kind by month over the days from..to, or by year if that is over 12 months, with the month
// or year that took the most and, over whole months, what one takes on average; nil unless two of them have any.
func spread(kind string, cs []candidate, from, to time.Time) fyne.CanvasObject {
	whole := from.Day() == 1 && to.AddDate(0, 0, 1).Day() == 1
	from, to = monthOf(from), monthOf(to)
	months := 12*(to.Year()-from.Year()) + int(to.Month()) - int(from.Month()) + 1
	key, n := "2006-01", months
	next := func(i int) time.Time { return from.AddDate(0, i, 0) }
	if months > 12 {
		key, n = "2006", to.Year()-from.Year()+1
		next = func(i int) time.Time { return time.Date(from.Year()+i, 1, 1, 0, 0, 0, 0, time.Local) }
	}
	if n < 2 {
		return nil
	}
	by := map[string]float64{}
	over := min(months, 12*(now().Year()-from.Year())+int(now().Month())-int(from.Month())) // how many of them are over
	var past float64
	for _, c := range cs {
		if c.e.Kind != kind {
			continue
		}
		by[c.e.Date[:len(key)]] += c.worth.Main
		if c.e.Date < from.AddDate(0, over, 0).Format("2006-01") {
			past += c.worth.Main
		}
	}
	v, names, some, top := make([]float32, n), make([]string, n), 0, 0
	for i := range v {
		at := next(i)
		v[i], names[i] = float32(by[at.Format(key)]), at.Format("2006")
		if months <= 12 {
			names[i] = monthAbbr(at)
		}
		if v[i] > 0 {
			some++
		}
		if v[i] > v[top] {
			top = i
		}
	}
	if some < 2 {
		return nil
	}
	hue := colorNameExpenseMark
	if kind == ledger.Income {
		hue = colorNameIncomeMark
	}
	most := next(top)
	name := daysName(most, most.AddDate(0, 1, -1))
	if months > 12 {
		name = names[top]
	}
	said := []widget.RichTextSegment{caption(fmt.Sprintf(tr("Больше всего: %s, %s"), name, money(by[most.Format(key)])))}
	if whole && over > 1 {
		said = append(said, caption(fmt.Sprintf(tr("В среднем за полный месяц %s"), money(past/float64(over)))))
	}
	return container.NewVBox(barChart(v, names, hue).container(), widget.NewRichText(said...))
}

// heatCell is one column of a row of the heat table: its amount in compact form, centred on its shade, empty when there
// is none. The darkest shade takes the heat ink, as in the calendar, so the number stays readable on it.
func heatCell(amount, top float64, current bool) fyne.CanvasObject {
	step := heatStep(amount, top)
	ink := theme.ColorNameForeground
	if step == len(heatColors)-1 {
		ink = colorNameHeatInk
	}
	return shadedCell(amount, themeColor(heatColors[step]), ink, current)
}

// goldCell is a heatCell for income, in its gold, at most so deep that the plain ink reads on it.
func goldCell(amount, top float64, current bool) fyne.CanvasObject {
	gold := color.NRGBAModel.Convert(themeColor(colorNameIncomeMark)).(color.NRGBA)
	gold.A = uint8(30 * (heatStep(amount, top) + 1))
	return shadedCell(amount, gold, theme.ColorNameForeground, current)
}

// heatStep is how deep the shade of amount is against top, an index of heatColors.
func heatStep(amount, top float64) int {
	if top <= 0 {
		return 0
	}
	return min(len(heatColors)-1, int(float64(len(heatColors))*amount/top))
}

func shadedCell(amount float64, shade color.Color, ink fyne.ThemeColorName, current bool) fyne.CanvasObject {
	bg := canvas.NewRectangle(themeColor(theme.ColorNameInputBackground)) // none
	bg.CornerRadius = 6
	bg.SetMinSize(fyne.NewSize(0, 28))
	text := newColorText("", ink)
	text.TextSize = theme.CaptionTextSize()
	text.Alignment = fyne.TextAlignCenter
	if amount > 0 {
		bg.FillColor = shade
		text.Text = compact(amount)
	}
	if current {
		bg.StrokeColor, bg.StrokeWidth = themeColor(theme.ColorNameForeground), 1.5
	}
	return container.NewStack(bg, container.NewCenter(text))
}

// spacer is an empty object that keeps a layout at least w by h.
func spacer(w, h float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(w, h))
	return r
}

// whoSpends ranks the family by what each spent in the month on screen; nil unless two or more spent.
func (u *ui) whoSpends() fyne.CanvasObject {
	by := map[string][]ledger.Entry{}
	for _, e := range u.entries {
		if e.Kind == ledger.Expense {
			by[e.Author] = append(by[e.Author], e)
		}
	}
	if len(by) < 2 {
		return nil
	}
	type spender struct {
		name  string
		spent ledger.Money
	}
	var all []spender
	var sum float64
	for name, es := range by {
		t, err := u.store.Totals(es)
		if err != nil {
			return nil // the totals stand without it
		}
		all = append(all, spender{cmp.Or(name, tr("Без автора")), t.Expense})
		sum += t.Expense.Main
	}
	if sum <= 0 {
		return nil
	}
	slices.SortFunc(all, func(a, b spender) int {
		return cmp.Or(cmp.Compare(b.spent.Main, a.spent.Main), cmp.Compare(a.name, b.name))
	})
	rows := container.NewVBox(chartTitle(tr("Кто сколько тратит")))
	for _, s := range all {
		share := []widget.RichTextSegment{caption(fmt.Sprintf("%.0f%%", 100*s.spent.Main/sum))}
		rows.Add(statRow(widget.NewRichText(line(s.name, "", "", false)), money(s.spent.Main), dollars(s.spent), colorNameExpense, facts(share), bullet(s.spent.Main, 0, sum, colorNameExpenseMark)))
	}
	return rows
}

// barColor is a category's colour for its bar: its group's, as on its icon, in the brighter gold and grey of marks.
func barColor(kind, category string) fyne.ThemeColorName {
	switch c := categoryColor(ledger.Entry{Kind: kind, Category: category}); c {
	case colorNameIncome:
		return colorNameIncomeMark
	case theme.ColorNamePlaceHolder:
		return colorNameMuted
	default:
		return c
	}
}

// bullet is a bar in hue as long as v against top. A category's has a tick at was, the same days of last month, against
// the card's biggest: what grew shows without a number.
func bullet(v, was, top float64, hue fyne.ThemeColorName) fyne.CanvasObject {
	track, bar := canvas.NewRectangle(themeColor(theme.ColorNameInputBackground)), canvas.NewRectangle(themeColor(hue))
	track.CornerRadius, bar.CornerRadius = 4, 4
	objs := []fyne.CanvasObject{track, bar}
	if was > 0 {
		objs = append(objs, canvas.NewRectangle(themeColor(theme.ColorNameForeground)))
	}
	return inset(container.New(bulletLayout{float32(v / top), float32(was / top)}, objs...))
}

// bulletLayout is a track (first object), a bar on it (second) as long as v and a tick (third, if any) at tick,
// fractions of its width.
type bulletLayout struct{ v, tick float32 }

func (bulletLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 14) }

func (b bulletLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for i, w := range []float32{size.Width, size.Width * b.v} {
		objs[i].Move(fyne.NewPos(0, 3))
		objs[i].Resize(fyne.NewSize(w, 8))
	}
	if len(objs) > 2 {
		objs[2].Move(fyne.NewPos(min(size.Width*b.tick, size.Width-2), 0))
		objs[2].Resize(fyne.NewSize(2, size.Height))
	}
}
