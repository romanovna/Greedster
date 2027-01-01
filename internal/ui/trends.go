package ui

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// scales are what the trends count by: spans of so many months each, so many of them drawn as bars, and the period a
// tap on a category opens.
var scales = [...]struct {
	months, bars int
	over         period
}{{1, 12, periodMonth}, {3, 8, periodYear}, {12, 10, periodAll}}

func scaleNames() []string {
	return []string{tr("Месяцы"), tr("Кварталы"), tr("Годы")}
}

// columns is how many spans the heat table has room for on a phone, the last ones.
const columns = 6

// span is a month, a quarter or a year and what it came to.
type span struct {
	start time.Time
	name  string // on an axis: "Мар", "1 кв 27", "2027"
	ledger.Totals
}

// firstSpan is where the earliest span the trends draw starts.
func (u *ui) firstSpan() time.Time {
	s := scales[u.scale]
	return spanStart(u.month, s.months).AddDate(0, -s.months*(s.bars-1), 0)
}

func spanStart(month time.Time, months int) time.Time {
	return month.AddDate(0, -((int(month.Month()) - 1) % months), 0)
}

// spanName names the span of so many months from start, in full or short enough for an axis.
func spanName(start time.Time, months int, short bool) string {
	switch {
	case months == 1 && short:
		return monthAbbr(start)
	case months == 3 && short:
		return fmt.Sprintf(tr("%d кв %s"), int(start.Month())/3+1, start.Format("06"))
	case months == 3:
		return fmt.Sprintf(tr("%d кв. %d"), int(start.Month())/3+1, start.Year())
	}
	return daysName(start, start.AddDate(0, months, -1))
}

// spansTo are the last count spans, each so many months long, up to that of month, the oldest first. Quarters and years
// before the family's first entry are left out; months are not.
func spansTo(months map[string]ledger.Totals, month time.Time, long, count int) []span {
	out := make([]span, 0, count)
	for i := range count {
		start := spanStart(month, long).AddDate(0, (i+1-count)*long, 0)
		sp := span{start: start, name: spanName(start, long, true)}
		some := long == 1
		for m := range long {
			t, ok := months[start.AddDate(0, m, 0).Format("2006-01")]
			sp.Add(t)
			some = some || ok
		}
		if some || len(out) > 0 {
			out = append(out, sp)
		}
	}
	return out
}

// showTrends fills the trends: how the family's money goes from month to month, quarter to quarter or year to year.
func (u *ui) showTrends(months map[string]ledger.Totals) {
	spans := spansTo(months, u.month, scales[u.scale].months, scales[u.scale].bars)
	var cards []fyne.CanvasObject
	if u.scale == 1 {
		cards = []fyne.CanvasObject{u.quarterReport(spans, months), quarterBalance(spans), u.changes(months), u.heatTable(spans)}
	} else {
		cards = []fyne.CanvasObject{u.changes(months), u.savingsChart(spans), u.heatTable(spans), u.sinceJanuary(months), u.dearer()}
	}
	u.fillSection(sectionTrends, tr("Нет данных"), cards...)
	row, tabs := newPills(scaleNames(), func(i int) {
		u.scale = i
		u.reload()
		u.work()
	})
	tabs[u.scale].setActive(true)
	s := u.sections[sectionTrends]
	s.Objects = slices.Insert(s.Objects, 0, row)
	never := 0 // entries no rate will come for, which the line under the header counts for the month on screen alone
	for m, t := range months {
		if m >= u.firstSpan().Format("2006-01") && m+"-01" < ledger.RatesFrom {
			never += t.Missing
		}
	}
	if never > 0 {
		said := widget.NewRichText(line(missingText(never, never, ""), theme.ColorNameWarning, theme.SizeNameCaptionText, false))
		said.Wrapping = fyne.TextWrapWord
		s.Objects = slices.Insert(s.Objects, 1, fyne.CanvasObject(said))
	}
}

// changes says what made the span on screen cost more or less than the one before: the categories whose spending moved
// the most. A span still running is set against as many days of the one before, and one after the family began against
// the same months of it. nil with nothing to compare.
func (u *ui) changes(months map[string]ledger.Totals) fyne.CanvasObject {
	n := scales[u.scale].months
	start := spanStart(u.month, n)
	before := start.AddDate(0, -n, 0)
	if len(months) == 0 {
		return nil
	}
	var cur, was ledger.Totals
	running, cut := false, false
	for i := 0; i < n && !running; i++ {
		a, b := start.AddDate(0, i, 0), before.AddDate(0, i, 0)
		if a.After(now()) {
			break // a plan for March is nothing to set against December
		}
		if b.Format("2006-01") < slices.Min(slices.Collect(maps.Keys(months))) {
			cut = true
			continue
		}
		x, y := months[a.Format("2006-01")], months[b.Format("2006-01")]
		if running = monthTitle(a) == monthTitle(now()); running {
			var err, werr error
			x, err = u.toToday(a)
			y, werr = u.toToday(b)
			if err != nil || werr != nil {
				return nil // the totals stand without it
			}
		}
		cur.Add(x)
		was.Add(y)
	}
	if whole(was).Expense.Main <= 0 || cur.Expense.Main <= 0 {
		return nil
	}
	moved := func(c string) float64 { return kopecks(cur.Expenses[c].Main - was.Expenses[c].Main) }
	all := maps.Clone(cur.Expenses)
	maps.Copy(all, was.Expenses)
	cats := slices.DeleteFunc(slices.Collect(maps.Keys(all)), func(c string) bool { return moved(c) == 0 })
	slices.SortFunc(cats, func(a, b string) int {
		return cmp.Or(cmp.Compare(math.Abs(moved(b)), math.Abs(moved(a))), cmp.Compare(a, b))
	})
	cats = cats[:min(len(cats), 5)]
	row := func(name string, a, b float64, bar fyne.CanvasObject) fyne.CanvasObject {
		color := colorNameExpense
		switch d := kopecks(a - b); {
		case d < 0:
			color = colorNameIncome
		case d == 0:
			color = theme.ColorNameForeground
		}
		return statRow(widget.NewRichText(line(name, "", "", false)), signed(a-b), "", color, facts([]widget.RichTextSegment{caption(fmt.Sprintf(tr("было %s, стало %s"), money(b), money(a)))}), bar)
	}
	against := []rune(fmt.Sprintf(tr("%s против %s"), spanName(start, n, false), spanName(before, n, false)))
	against[0] = unicode.ToUpper(against[0])
	said := string(against)
	if running || cut {
		said += ", " + tr("за те же дни")
	}
	if cur.Missing > 0 {
		said += " · " + missingText(cur.Missing, cur.Missing, start.Format(time.DateOnly))
	}
	head := widget.NewRichText(caption(said))
	head.Wrapping = fyne.TextWrapWord
	rows := container.NewVBox(chartTitle(tr("Что изменилось")), head, row(tr("Расходы"), cur.Expense.Main, was.Expense.Main, nil))
	for _, c := range cats {
		hue := colorNameExpenseMark
		if moved(c) < 0 {
			hue = colorNameIncomeMark
		}
		rows.Add(newTapArea(row(categoryName(c), cur.Expenses[c].Main, was.Expenses[c].Main, bullet(math.Abs(moved(c)), 0, math.Abs(moved(cats[0])), hue)),
			func() { u.byNoteOver(ledger.Expense, c, scales[u.scale].over) }))
	}
	return rows
}

// savingsChart is the balance of each span, what it kept back: income less spending, up in gold and down in pink, the last
// one solid; nil when they are empty. Quarters have their own, see quarterBalance.
func (u *ui) savingsChart(spans []span) fyne.CanvasObject {
	var saved []float32
	var names []string
	var sum float64
	empty := true
	for _, s := range spans {
		saved, names = append(saved, float32(s.Income.Main-s.Expense.Main)), append(names, s.name)
		sum += s.Income.Main - s.Expense.Main
		empty = empty && s.Income.Main+s.Expense.Main == 0
	}
	if empty {
		return nil
	}
	total := fmt.Sprintf(tr("За 12 месяцев отложено %s"), money(sum))
	if sum < 0 {
		total = fmt.Sprintf(tr("За 12 месяцев расходы больше доходов на %s"), money(-sum))
	}
	if n := scales[u.scale].months; n > 1 {
		since := spanName(spans[0].start, n, false)
		total = fmt.Sprintf(tr("Отложено %s, считая с %s"), money(sum), since)
		if sum < 0 {
			total = fmt.Sprintf(tr("Расходы больше доходов на %s, считая с %s"), money(-sum), since)
		}
	}
	said := widget.NewRichText(caption(total))
	said.Wrapping = fyne.TextWrapWord
	return container.NewVBox(chartTitle(balanceTitle(u.scale)), said, barChart(saved, names, colorNameIncomeMark).container())
}

// heatTable shades the last spans of all income, all spending and each spending category, darker for more within its own
// row, the last one outlined: what grows from span to span, the biggest category first and the rest folded. Each name
// gets its own line at full width, so it never truncates, and the amounts sit inside the cells under a header of the
// spans' names. nil unless two of them spent anything.
func (u *ui) heatTable(spans []span) fyne.CanvasObject {
	spans = spans[max(0, len(spans)-columns):]
	sums := map[string]float64{}
	spent := 0
	for _, s := range spans {
		if s.Expense.Main > 0 {
			spent++
		}
		for c, m := range s.Expenses {
			sums[c] += m.Main
		}
	}
	if spent < 2 {
		return nil
	}
	cats := slices.DeleteFunc(slices.Collect(maps.Keys(sums)), func(c string) bool { return sums[c] <= 0 })
	slices.SortFunc(cats, func(a, b string) int { return cmp.Or(cmp.Compare(sums[b], sums[a]), cmp.Compare(a, b)) })

	grid := func(cell func(i int) fyne.CanvasObject) fyne.CanvasObject {
		cells := make([]fyne.CanvasObject, 0, columns)
		for i := range spans {
			cells = append(cells, cell(i))
		}
		return inset(container.NewGridWithColumns(len(spans), cells...))
	}
	row := func(name string, cell func(amount, top float64, current bool) fyne.CanvasObject, of func(span) float64) fyne.CanvasObject {
		var top float64
		for _, s := range spans {
			top = max(top, of(s))
		}
		title := widget.NewRichText(line(name, "", "", false))
		title.Truncation = fyne.TextTruncateEllipsis
		return container.NewVBox(title, grid(func(i int) fyne.CanvasObject { return cell(of(spans[i]), top, i == len(spans)-1) }))
	}
	title := [...]string{tr("Категории за полгода"), tr("Категории по кварталам"), tr("Категории по годам")}[u.scale]
	hint := widget.NewRichText(caption(tr("Чем ярче, тем больше; у каждой строки своя шкала")))
	hint.Wrapping = fyne.TextWrapWord
	rows := container.NewVBox(chartTitle(title), hint,
		grid(func(i int) fyne.CanvasObject {
			l := axisLabel(spans[i].name, i == len(spans)-1)
			l.Alignment = fyne.TextAlignCenter
			return l
		}),
		row(tr("Доходы"), goldCell, func(s span) float64 { return s.Income.Main }),
		row(tr("Расходы"), heatCell, func(s span) float64 { return s.Expense.Main }))
	n := u.fold(len(cats))
	for _, c := range cats[:n] {
		rows.Add(row(categoryName(c), heatCell, func(s span) float64 { return s.Expenses[c].Main }))
	}
	if len(cats) > manyCategories+1 {
		rows.Add(u.moreRow(len(cats)-n, ""))
	}
	return rows
}

// rise is a regular payment that costs more than it did.
type rise struct {
	category, note, currency string
	was, is                  int64
	since                    string // the month it did first, "2006-01"
}

// steady is how many months in a row a payment must have cost the same to call the next price a rise: a bill for water
// differs every month, a subscription does not.
const steady = 3

// rises are the regular payments among es that cost more now than before, the dearest rise first. Regular is once a
// month under one category and note, up to the month last or the one before it. A rise in steps, 299, 349, 399, is one.
// shortcut: a payment that slips over a month's end, two in one month and none in the next, starts anew; count days
// between payments if families miss rises.
func rises(es []ledger.Entry, last time.Time) []rise {
	type key struct{ category, shop, currency string }
	byMonth := map[key]map[string][]ledger.Entry{}
	for _, e := range es {
		if e.Kind != ledger.Expense {
			continue
		}
		k := key{e.Category, importer.ShopKey(e.Note), e.Currency}
		if byMonth[k] == nil {
			byMonth[k] = map[string][]ledger.Entry{}
		}
		byMonth[k][e.Date[:7]] = append(byMonth[k][e.Date[:7]], e)
	}
	var out []rise
	for k, months := range byMonth {
		m := last
		if len(months[m.Format("2006-01")]) == 0 { // not paid yet
			m = m.AddDate(0, -1, 0)
		}
		var paid []ledger.Entry // back from the last
		for ; len(months[m.Format("2006-01")]) == 1; m = m.AddDate(0, -1, 0) {
			paid = append(paid, months[m.Format("2006-01")][0])
		}
		i := 0 // the last payment of the old price: back past the new one and the steps up to it
		for i+1 < len(paid) && paid[i+1].Amount <= paid[i].Amount && !held(paid[i:], paid[0].Amount) {
			i++
		}
		if len(paid) == 0 || !held(paid[i:], paid[0].Amount) {
			continue
		}
		out = append(out, rise{k.category, importer.Shop(paid[0].Note), k.currency, paid[i].Amount, paid[0].Amount, paid[i-1].Date[:7]})
	}
	slices.SortFunc(out, func(a, b rise) int {
		return cmp.Or(cmp.Compare(float64(b.is)/float64(b.was), float64(a.is)/float64(a.was)), strings.Compare(a.category+a.note, b.category+b.note))
	})
	return out
}

// held reports whether paid, back from its last payment, starts with a price lower than now that stayed for steady months.
func held(paid []ledger.Entry, now int64) bool {
	return len(paid) >= steady && paid[0].Amount < now &&
		!slices.ContainsFunc(paid[:steady], func(e ledger.Entry) bool { return e.Amount != paid[0].Amount })
}

// dearer lists the regular payments that went up over the 12 months to the one on screen, nil for none.
func (u *ui) dearer() fyne.CanvasObject {
	if u.section != sectionTrends {
		return nil // it reads a year of entries, so not at each save
	}
	es, err := u.entriesOver(periodYear)
	if err != nil {
		return nil // the totals stand without it
	}
	all := rises(es, u.month)
	if len(all) == 0 {
		return nil
	}
	rows := container.NewVBox(chartTitle(tr("Подорожали регулярные платежи")))
	for _, r := range all {
		since, _ := time.Parse("2006-01", r.since)
		name, what := cmp.Or(r.note, categoryName(r.category)), ""
		if r.note != "" {
			what = " · " + categoryName(r.category)
		}
		rows.Add(newTapArea(statRow(widget.NewRichText(line(name, "", "", false)), num().Amount(r.is)+" "+r.currency, "", colorNameExpense,
			facts([]widget.RichTextSegment{change(float64(r.is), float64(r.was), ledger.Expense), caption(fmt.Sprintf(tr(" · было %s · с %s"), num().Amount(r.was), daysName(since, since.AddDate(0, 1, -1))) + what)}), nil),
			func() { u.byNoteOver(ledger.Expense, r.category, periodYear) }))
	}
	return rows
}
