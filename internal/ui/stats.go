package ui

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// The sections of Totals: one on screen at a time, so what is looked for is a tap away, not screens down.
const (
	sectionOverview = iota
	sectionCategories
	sectionDays
	sectionTrends
)

// newHeadings is the row of the sections' names, spread over the bar.
func (u *ui) newHeadings() fyne.CanvasObject {
	row := container.NewHBox()
	for i, name := range []string{tr("Обзор"), tr("Категории"), tr("По дням"), tr("Динамика")} {
		if i > 0 {
			row.Add(layout.NewSpacer())
		}
		u.headings[i] = newSectionName(name, func() { u.showSection(i) })
		row.Add(u.headings[i])
	}
	return container.New(atMost(dockWidth), row)
}

// newSections are the sections themselves, filled by showTotals.
func (u *ui) newSections() fyne.CanvasObject {
	all := container.NewVBox()
	for i := range u.sections {
		u.sections[i] = container.NewVBox()
		all.Add(u.sections[i])
	}
	return all
}

// showSection puts section i of Totals on screen, from its top.
func (u *ui) showSection(i int) {
	if u.section != i && i == sectionTrends {
		defer u.reload() // for what only the trends read, see dearer
	}
	u.section = i
	u.showTips()
	for j, s := range u.sections {
		setVisible(s, j == i)
		u.headings[j].setActive(j == i)
	}
	u.toTop(1)
	u.pages[1].Refresh() // the sections differ in height
	u.work()
}

// fillSection puts cards on section i, each on a panel of its own, or nothing if there is nothing to show.
func (u *ui) fillSection(i int, nothing string, cards ...fyne.CanvasObject) {
	s := u.sections[i]
	s.RemoveAll()
	for _, c := range cards {
		if c != nil {
			s.Add(panel(c))
		}
	}
	if len(s.Objects) == 0 {
		empty := widget.NewLabelWithStyle(nothing, fyne.TextAlignCenter, fyne.TextStyle{})
		empty.Importance = widget.LowImportance
		s.Add(empty)
	}
}

// sectionName is one of a few names to pick from, on a pill while it is the one picked: a section on the header's blue,
// or a period on a card.
type sectionName struct {
	widget.BaseWidget
	bg             *canvas.Rectangle
	text           *colorText
	ink, pill, lit fyne.ThemeColorName // of the text, and of the pill with its text once picked
	onTap          func()
}

func newSectionName(name string, onTap func()) *sectionName {
	t := &sectionName{bg: canvas.NewRectangle(color.Transparent), text: newColorText(name, theme.ColorNameForegroundOnPrimary), onTap: onTap,
		ink: theme.ColorNameForegroundOnPrimary, pill: theme.ColorNameForegroundOnPrimary, lit: colorNameHeroTop}
	t.bg.CornerRadius = 16
	t.bg.SetMinSize(fyne.NewSize(0, 32))
	t.text.TextSize = 13 // four of them fit a 320 px phone
	t.text.TextStyle.Bold = true
	t.ExtendBaseWidget(t)
	return t
}

// newPills is a row of names on a card to pick one from.
func newPills(names []string, pick func(int)) (row fyne.CanvasObject, tabs []*sectionName) {
	cells := container.NewGridWithColumns(len(names))
	for i, name := range names {
		t := newSectionName(name, func() { pick(i) })
		t.ink, t.pill, t.lit = theme.ColorNameForeground, theme.ColorNamePrimary, theme.ColorNameForegroundOnPrimary
		t.setActive(false)
		tabs = append(tabs, t)
		cells.Add(t)
	}
	track := canvas.NewRectangle(themeColor(theme.ColorNameInputBackground))
	track.CornerRadius = 16
	return inset(container.NewStack(track, cells)), tabs
}

func (t *sectionName) Tapped(*fyne.PointEvent) { t.onTap() }

func (t *sectionName) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (t *sectionName) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(t.bg, container.New(layout.NewCustomPaddedLayout(0, 0, 9, 9), container.NewCenter(t.text))))
}

func (t *sectionName) setActive(on bool) {
	t.bg.FillColor, t.text.Color = color.Transparent, t.ink
	if on {
		t.bg.FillColor, t.text.Color = themeColor(t.pill), t.lit
	}
	t.bg.Refresh()
	t.text.Refresh()
}

// showTotals fills the header with the month on screen and the Totals page with its analytics by section: what it came to
// and its pace; its categories; its days; and the year up to it.
// months holds the Totals of every month of this year and the one before; changes and "since January" come from
// bases, the same months but cut to equal days while the month on screen is still running (see sameDays).
func (u *ui) showTotals(months, bases map[string]ledger.Totals) {
	u.bases = bases
	key := func(shift int) string { return u.month.AddDate(0, shift, 0).Format("2006-01") }
	t := months[key(0)]
	b := ledger.Money{Main: t.Income.Main - t.Expense.Main, USD: t.Income.USD - t.Expense.USD}
	balance, balanceColor := money(b.Main), theme.ColorNameForeground
	if strings.HasPrefix(balance, "-") { // the rounded text, so a float remainder never shows a pink "0,00"
		balanceColor = colorNameExpense
	}
	head := func(o *widget.RichText, name string, sum widget.RichTextSegment, inUSD float64) {
		lines := []widget.RichTextSegment{caption(name), sum}
		if mainCurrency != "USD" { // else sum says it already
			lines = append(lines, caption(usd(inUSD)))
		}
		setLines(o, lines...)
	}
	head(u.balance, tr("Баланс"), line(balance, balanceColor, theme.SizeNameHeadingText, true), b.USD)
	head(u.income, tr("Доходы"), line(money(t.Income.Main), colorNameIncome, "", true), t.Income.USD)
	head(u.expense, tr("Расходы"), line(money(t.Expense.Main), colorNameExpense, "", true), t.Expense.USD)
	for _, m := range u.missing {
		setVisible(m, t.MissingUSD != 0)
		setLines(m, line(missingText(t.Missing, t.MissingUSD, u.month.Format(time.DateOnly)), theme.ColorNameWarning, theme.SizeNameCaptionText, false))
	}
	var lastMonth, lastBase ledger.Totals
	if moodForecast { // the rest of a running month as the month before went on from this day; 0 for a past month
		lastMonth, lastBase = months[key(-1)], bases[key(-1)]
	}
	income, expense := moodSums(t, lastMonth, lastBase)
	u.showMood(income, expense, moodForecast && u.monthRunning())

	var sums fyne.CanvasObject
	if t.Income.Main+t.Expense.Main+float64(t.Missing) != 0 {
		rows := container.NewVBox(statRow(chartTitle(tr("Баланс")), balance, dollars(b), balanceColor, facts(), nil))
		for _, kind := range []string{ledger.Expense, ledger.Income} {
			rows.Add(newTapArea(u.kindRow(kind, t), func() { u.showSection(sectionCategories) }))
		}
		sums = rows
	}
	nothing := tr("Нет данных за этот месяц")
	u.fillSection(sectionOverview, nothing, sums, u.paceChart(t.Expense.Main+(lastMonth.Expense.Main-lastBase.Expense.Main)), u.whoSpends())
	u.fillSection(sectionCategories, nothing, u.categoryCards(t)...)
	u.fillSection(sectionDays, nothing, u.calendar())
	u.showTrends(months)
}

// kindHead is what Totals call a kind of money and the colour they give it.
func kindHead(kind string) (string, fyne.ThemeColorName) {
	if kind == ledger.Income {
		return tr("Доходы"), colorNameIncome
	}
	return tr("Расходы"), colorNameExpense
}

// kindRow is what the month on screen, t, comes to in kind, against the same days of the month before and of that month a
// year ago.
func (u *ui) kindRow(kind string, t ledger.Totals) fyne.CanvasObject {
	sum, _ := t.Of(kind)
	base := func(shift int) float64 {
		b := u.bases[u.month.AddDate(0, shift, 0).Format("2006-01")]
		if shift != 0 {
			b = whole(b)
		}
		m, _ := b.Of(kind)
		return m.Main
	}
	title, color := kindHead(kind)
	return statRow(chartTitle(title), money(sum.Main), dollars(sum), color, facts(trend(tr("за месяц"), base(0), base(-1), kind), trend(tr("за год"), base(0), base(-12), kind)), nil)
}

// manyCategories is how many of the biggest a list of categories shows until it is unfolded: the rest are small change.
const manyCategories = 8

// fold is how many of n categories a list shows; it never folds a single one, whose place the row for it would take.
func (u *ui) fold(n int) int {
	if u.unfolded || n <= manyCategories+1 {
		return n
	}
	return manyCategories
}

// moreRow ends a list of categories longer than fold leaves: how many more there are, n, and what they add up to. A tap
// unfolds the lists, and folds them back.
func (u *ui) moreRow(n int, sum string) fyne.CanvasObject {
	text, icon := fmt.Sprintf(tr("Ещё категорий: %d"), n), theme.MenuDropDownIcon()
	if n == 0 {
		text, icon = tr("Свернуть"), theme.MenuDropUpIcon()
	}
	return newTapArea(container.NewHBox(
		widget.NewRichText(line(text, colorNameAccent, "", true)), widget.NewIcon(theme.NewColoredResource(icon, colorNameAccent)),
		layout.NewSpacer(), widget.NewRichText(line(sum, "", "", true)),
	), func() {
		u.unfolded = !u.unfolded
		u.reload()
	})
}

// categoryCards are the month's expenses and its income by category, the biggest first.
func (u *ui) categoryCards(t ledger.Totals) []fyne.CanvasObject {
	base := func(shift int) ledger.Totals { return u.bases[u.month.AddDate(0, shift, 0).Format("2006-01")] }
	var cards []fyne.CanvasObject
	explained := false // what the tick on a bar is, once a page
	for _, kind := range []string{ledger.Expense, ledger.Income} {
		_, by := t.Of(kind)
		cats, unrated := u.categories(kind, by)
		if len(cats) == 0 {
			continue
		}
		_, curBy := base(0).Of(kind)
		_, prevBy := whole(base(-1)).Of(kind)
		link := tr("По магазинам, месяцам и годам")
		if kind == ledger.Income {
			link = tr("По заметкам, месяцам и годам")
		}
		rows := container.NewVBox(newTapArea(container.New(layout.NewCustomPaddedVBoxLayout(-theme.InnerPadding()), u.kindRow(kind, t),
			widget.NewRichText(line(link, colorNameAccent, "", true))), func() { u.byNote(kind, "") }))
		var top float64 // the card's longest bar or tick
		ticks := false
		for _, c := range cats {
			top = max(top, curBy[c].Main, prevBy[c].Main)
			ticks = ticks || prevBy[c].Main > 0
		}
		if ticks && !explained {
			explained = true
			tick := tr("Чёрточка: прошлый месяц")
			if u.monthRunning() {
				tick = fmt.Sprintf(tr("Чёрточка: прошлый месяц на %d-е число"), now().Day())
			}
			rows.Add(widget.NewRichText(caption(tick)))
		}
		n := u.fold(len(cats))
		shown, rest := cats[:n:n], 0.0
		for _, c := range cats[n:] { // one without a rate yet is last by its sum, 0, but may be the biggest
			if rest += by[c].Main; unrated[c] != nil {
				shown = append(shown, c)
			}
		}
		for _, c := range shown {
			sum := money(by[c].Main)
			var bar fyne.CanvasObject // with a tick at the same days of last month
			if es := unrated[c]; es != nil {
				sum = inOwn(es)
			} else if top > 0 {
				bar = bullet(curBy[c].Main, prevBy[c].Main, top, barColor(kind, c))
			}
			rows.Add(newTapArea(u.categoryRow(kind, c, sum, bar), func() { u.byNote(kind, c) }))
		}
		if more := len(cats) - len(shown); more > 0 {
			rows.Add(u.moreRow(more, money(rest)))
		} else if u.unfolded && len(cats) > manyCategories+1 {
			rows.Add(u.moreRow(0, ""))
		}
		cards = append(cards, rows)
	}
	return cards
}

// sinceJanuary is what this year came to up to the month on screen, against the same months a year ago; nil when neither
// kind has anything.
func (u *ui) sinceJanuary(months map[string]ledger.Totals) fyne.CanvasObject {
	key := func(shift int) string { return u.month.AddDate(0, shift, 0).Format("2006-01") }
	rows := container.NewVBox(chartTitle(tr("С января")))
	for _, kind := range []string{ledger.Expense, ledger.Income} {
		var ytd, lastYTD ledger.Money // January to the month on screen, this year and last
		lastWhole := true
		for m := range int(u.month.Month()) {
			from := months // whole months before the one on screen: bases cuts the month before it short
			if m == 0 {
				from = u.bases
			}
			this, _ := from[key(-m)].Of(kind)
			last, _ := from[key(-m-12)].Of(kind)
			lastWhole = lastWhole && from[key(-m-12)].Missing == 0
			ytd.Main, ytd.USD = ytd.Main+this.Main, ytd.USD+this.USD
			lastYTD.Main, lastYTD.USD = lastYTD.Main+last.Main, lastYTD.USD+last.USD
		}
		if !lastWhole {
			lastYTD = ledger.Money{}
		}
		if ytd.Main == 0 {
			continue
		}
		title, color := kindHead(kind)
		rows.Add(statRow(widget.NewRichText(line(title, "", "", false)), money(ytd.Main), dollars(ytd), color, facts(trend(tr("за год"), ytd.Main, lastYTD.Main, kind)), nil))
	}
	if len(rows.Objects) == 1 {
		return nil
	}
	return rows
}

// whole is t as a month to compare with, or empty if it leaves entries out in the main currency: what it counts of a month
// before the rate source began is its entries in that one alone, and beside those any later month looks like growth.
func whole(t ledger.Totals) ledger.Totals {
	if t.Missing > 0 {
		return ledger.Totals{}
	}
	return t
}

// moodForecast puts the running month's hamster in the mood of where the month is heading, not where it stands.
const moodForecast = true

// showMood puts the hamster for a month's income and expense in the header; forecast says they are projected.
func (u *ui) showMood(income, expense float64, forecast bool) {
	m := moodSleep
	if len(u.entries) > 0 && (income > 0 || expense > 0) { // both 0 while moodSums cannot judge
		goal, _ := u.store.Goal(u.month.Format("2006-01")) // on error the default
		m = monthMood(income, expense, goal)
	}
	u.pet.setMood(m)
	setVisible(u.pet, len(u.entries) > 0) // an empty month has its hamster asleep in the list
	var lines []widget.RichTextSegment
	switch m {
	case moodMinus:
		lines = append(lines, line(tr("В минусе"), "", theme.SizeNameCaptionText, true))
	case moodCalm, moodNorm, moodPlus:
		saved := math.Floor(100 * (income - expense) / income) // down, or 19.6% would read as a goal of 20% reached
		lines = append(lines, line(fmt.Sprintf(tr("Отложено %.0f%%"), saved), "", theme.SizeNameCaptionText, true))
	}
	if forecast && len(lines) > 0 {
		lines = append(lines, caption(tr("к концу месяца")))
	}
	for _, l := range lines {
		l.(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
	}
	setLines(u.moodText, lines...)
}

// moodSums weighs t and what the month before added after the same day (prev less base). In one currency that is the
// amounts as entered, so no rate sways the verdict; in several it is the main currency with an entry whose rate is not
// out yet at the last one before (Guess), and both 0 while an entry has no rate before either.
func moodSums(t, prev, base ledger.Totals) (income, expense float64) {
	own := map[string]ledger.Sums{}
	add := func(x ledger.Totals, sign int64) {
		for c, s := range x.Own {
			o := own[c]
			o.Income += sign * s.Income
			o.Expense += sign * s.Expense
			own[c] = o
		}
	}
	add(t, 1)
	add(prev, 1)
	add(base, -1)
	maps.DeleteFunc(own, func(_ string, s ledger.Sums) bool { return s == ledger.Sums{} })
	if len(own) == 1 {
		for _, s := range own {
			return float64(s.Income), float64(s.Expense)
		}
	}
	if t.Guess.Unrated+(prev.Guess.Unrated-base.Guess.Unrated) != 0 {
		return 0, 0
	}
	return t.Guess.Income + (prev.Guess.Income - base.Guess.Income), t.Guess.Expense + (prev.Guess.Expense - base.Guess.Expense)
}

// now is time.Now; tests move it to put a month on screen midway.
var now = time.Now

// monthRunning says whether the month on screen is still going on.
func (u *ui) monthRunning() bool { return u.month.Format("2006-01") == now().Format("2006-01") }

// sameDays is months with the month on screen, the month before and the one a year ago cut to today's day of the month
// while the month on screen is still running, so half a month is set against half months, not whole ones.
func (u *ui) sameDays(months map[string]ledger.Totals) (map[string]ledger.Totals, error) {
	if !u.monthRunning() {
		return months, nil
	}
	out := maps.Clone(months)
	for _, shift := range []int{0, -1, -12} {
		m := u.month.AddDate(0, shift, 0)
		t, err := u.toToday(m)
		if err != nil {
			return nil, err
		}
		out[m.Format("2006-01")] = t
	}
	return out, nil
}

// toToday is what month came to by today's day of the month.
func (u *ui) toToday(month time.Time) (ledger.Totals, error) {
	m := month.Format("2006-01")
	es, err := u.store.Month(m)
	if err != nil {
		return ledger.Totals{}, err
	}
	last := m + now().Format("-02") // past a short month's end it keeps that whole month
	return u.store.Totals(slices.DeleteFunc(es, func(e ledger.Entry) bool { return e.Date > last }))
}

// inOwn adds es up by currency as entered, for those without a rate yet: "600,00 THB + 20,00 EUR".
func inOwn(es []ledger.Entry) string {
	sums := map[string]int64{}
	for _, e := range es {
		sums[e.Currency] += e.Amount
	}
	var out []string
	for _, c := range slices.Sorted(maps.Keys(sums)) {
		out = append(out, num().Amount(sums[c])+" "+c)
	}
	return strings.Join(out, " + ")
}

// categoryRow is a category on Totals: its icon, its name with its sum at the right and a bar, if any, under them.
// What else there is to say about it is one tap away (byNote). The name gives way first on a narrow screen.
func (u *ui) categoryRow(kind, category, sum string, bar fyne.CanvasObject) fyne.CanvasObject {
	name := widget.NewRichText(line(categoryName(category), "", "", false))
	name.Truncation = fyne.TextTruncateEllipsis
	body := container.New(layout.NewCustomPaddedVBoxLayout(-theme.InnerPadding()), // the bar right under the name's text
		container.NewBorder(nil, nil, nil, widget.NewRichText(line(sum, "", "", true)), name))
	if bar != nil {
		body.Add(bar)
	}
	return container.New(layout.NewCustomPaddedLayout(2, 2, theme.InnerPadding(), 0), container.NewBorder(nil, nil, u.chipOf(kind, category), nil, body))
}

func (u *ui) chipOf(kind, category string) fyne.CanvasObject {
	chip := newChip(chipSize)
	u.setChip(chip, ledger.Entry{Kind: kind, Category: category})
	return chip
}

// statRow is a Totals row: name with sum, bold in color, at the right, under them facts with it in USD, then an
// optional bar. The name gives way first on a narrow screen.
func statRow(name fyne.CanvasObject, sum, inUSD string, color fyne.ThemeColorName, facts *widget.RichText, bar fyne.CanvasObject) fyne.CanvasObject {
	if r, ok := name.(*widget.RichText); ok {
		r.Truncation = fyne.TextTruncateEllipsis
	}
	under := container.NewBorder(nil, bar, nil, widget.NewRichText(caption(inUSD)), facts)
	under.Hidden = inUSD == "" && len(facts.Segments) == 0 && bar == nil // else a blank line

	return container.New(layout.NewCustomPaddedVBoxLayout(theme.LineSpacing()-2*theme.InnerPadding()), // the facts as close as a paragraph's next line
		container.NewBorder(nil, nil, nil, widget.NewRichText(line(sum, color, "", true)), name), under)
}

// facts is a row's second line, its parts that are there joined by " · ": "64% · за месяц +17% · за год +2%".
func facts(parts ...[]widget.RichTextSegment) *widget.RichText {
	var segs []widget.RichTextSegment
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		if len(segs) > 0 {
			segs = append(segs, caption(" · "))
		}
		segs = append(segs, p...)
	}
	for _, s := range segs {
		inline(s)
	}
	return widget.NewRichText(segs...)
}

// trend is x against base labelled with what base is, "за месяц +17%"; nil when there is nothing to compare with.
func trend(label string, x, base float64, kind string) []widget.RichTextSegment {
	if base <= 0 {
		return nil
	}
	return []widget.RichTextSegment{caption(label + " "), change(x, base, kind)}
}

// change is x against base, above 0, as a caption "+12%", in the income colour for good news (more income, less
// spending), the spending colour for bad.
func change(x, base float64, kind string) widget.RichTextSegment {
	p := math.Round(100 * (x/base - 1))
	if p == 0 {
		return caption("0%")
	}
	c := colorNameIncome
	if (p > 0) == (kind == ledger.Expense) {
		c = colorNameExpense
	}
	switch {
	case p < 0:
		return line(fmt.Sprintf("−%.0f%%", -p), c, theme.SizeNameCaptionText, false)
	case p > 999: // against next to nothing the figure says no more, and three such tiles are wider than a phone
		return line(">999%", c, theme.SizeNameCaptionText, false)
	}
	return line(fmt.Sprintf("+%.0f%%", p), c, theme.SizeNameCaptionText, false)
}

func dot(c fyne.ThemeColorName) widget.RichTextSegment {
	return inline(line("● ", c, theme.SizeNameCaptionText, false))
}

func inline(s widget.RichTextSegment) widget.RichTextSegment {
	s.(*widget.TextSegment).Style.Inline = true
	return s
}

// byNote shows a category's month: what it comes to (categoryFacts), then by note, most first: where the groceries
// went, Makro or Lotus. Notes count as one in any letter case and spacing, by the shop they name (importer.Shop); past
// the 8 biggest they add up in one row. A tap on a note finds its entries. Without a category it is all of kind: the
// shop that takes the most of the family's money.
func (u *ui) byNote(kind, category string) { u.byNoteOver(kind, category, periodMonth) }

// byNoteOver is byNote over p, with the months or years of p for a longer one than the month.
func (u *ui) byNoteOver(kind, category string, p period) {
	es, err := u.entriesOver(p)
	if err != nil {
		u.showError(err)
		return
	}
	groups, noted, err := u.noteGroups(kind, category, es)
	if err != nil {
		u.showError(err)
		return
	}
	var d dialog.Dialog
	tap := func(note string) {
		d.Hide()
		u.from = time.Time{} // p counts from the month on screen
		u.showPage(0)
		u.over = p
		u.setScope(kind, category, note)
	}
	total, err := u.store.Totals(es)
	if err != nil {
		u.showError(err)
		return
	}
	own := slices.DeleteFunc(slices.Clone(es), func(e ledger.Entry) bool { return e.Kind != kind || category != "" && e.Category != category })
	ownTotal, err := u.store.Totals(own)
	if err != nil {
		u.showError(err)
		return
	}
	hue := barColor(kind, category)
	name, _ := kindHead(kind)
	if category != "" {
		name = categoryName(category)
	} else if kind == ledger.Expense {
		hue = colorNameExpenseMark
	}
	rows := container.NewVBox(u.categoryFacts(kind, category, own, ownTotal, total, p != periodMonth))
	from, to := u.window(p, es)
	if p != periodMonth {
		cs, err := u.candidates(own)
		if err != nil {
			u.showError(err)
			return
		}
		if c := spread(kind, cs, from, to); c != nil {
			rows.Add(c)
		}
	}
	rows.Add(noteRows(kind, hue, groups, noted, tap))
	// The title names the period, and a dialog's title is fixed once shown: switch by building the dialog again.
	periods, names := newPills(periodNames(), func(i int) {
		if period(i) != p {
			d.Hide()
			u.byNoteOver(kind, category, period(i))
		}
	})
	names[p].setActive(true)
	month := tr(monthNames[u.month.Month()-1])
	if language != "en" { // Russian writes a month in lower case mid-phrase, English never does
		month = strings.ToLower(month)
	}
	if p != periodMonth {
		month = daysName(from, to)
	}
	title := fmt.Sprintf("%s · %s", name, month)
	build := func(rows fyne.CanvasObject) dialog.Dialog {
		c := dialog.NewCustom(title, tr("Закрыть"), container.NewVBox(periods, rows), u.w)
		if category != "" && !isPreset(category) {
			edit := widget.NewButton(tr("Изменить"), func() {
				c.Hide()
				u.editCategory(kind, category)
			})
			c.SetButtons([]fyne.CanvasObject{edit, widget.NewButton(tr("Закрыть"), c.Hide)})
		}
		return c
	}
	d = build(rows)
	// A year of notes can be taller than a phone: scroll the rows then, so the title and Close stay in view.
	// InteractiveArea: a dialog lies between a phone's system bars, not under them.
	if _, area := u.w.Canvas().InteractiveArea(); area.Height > 0 && d.MinSize().Height > area.Height {
		scroll := container.NewVScroll(rows)
		scroll.SetMinSize(fyne.NewSize(0, max(area.Height-(d.MinSize().Height-rows.MinSize().Height)-2*theme.Padding(), 0)))
		d = build(scroll)
	}
	u.showFitted(d)
}

// categoryFacts is what a category's entries es come to, over a month or with long set over more, or all of kind without a
// category: its icon and sum, saying what that leaves out of own, their totals, then tiles with its share of total and,
// for a month, its change against the same days of last month and of that month a year ago.
func (u *ui) categoryFacts(kind, category string, es []ledger.Entry, own, total ledger.Totals, long bool) fyne.CanvasObject {
	all, _ := total.Of(kind)
	m, _ := own.Of(kind)
	color, of := colorNameExpense, tr("от всех\nрасходов")
	if kind == ledger.Income {
		color, of = colorNameIncome, tr("от всех\nдоходов")
	}
	var chip fyne.CanvasObject // none for all of a kind
	if category != "" {
		chip = u.chipOf(kind, category)
	}
	if len(es) == 0 {
		return container.NewBorder(nil, nil, chip, nil, widget.NewRichText(caption(tr("Нет данных"))))
	}
	if m.Main == 0 { // none of es has a rate yet: nothing to compare
		sum := widget.NewRichText(line(inOwn(es), color, theme.SizeNameHeadingText, true), caption(noRate(es[len(es)-1].Date))) // the oldest
		return container.NewBorder(nil, nil, chip, nil, sum)
	}
	tiles := container.NewGridWithRows(1)
	tile := func(value widget.RichTextSegment, what string) {
		lines := []widget.RichTextSegment{value, caption(what)}
		for _, l := range lines {
			l.(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
		}
		v := &value.(*widget.TextSegment).Style
		v.SizeName, v.TextStyle.Bold = theme.SizeNameSubHeadingText, true
		bg := canvas.NewRectangle(themeColor(theme.ColorNameInputBackground))
		bg.CornerRadius = 12
		tiles.Add(container.NewStack(bg, widget.NewRichText(lines...)))
	}
	if all.Main > 0 && category != "" { // 0 while no entry has its rate yet
		share := 100 * m.Main / all.Main
		text := fmt.Sprintf("%.0f%%", share)
		if share > 0 && share < 1 {
			text = "<1%"
		}
		tile(line(text, "", "", false), of)
	}
	if !long {
		base := func(shift int) ledger.Totals { return u.bases[u.month.AddDate(0, shift, 0).Format("2006-01")] }
		sum := func(t ledger.Totals) float64 {
			all, by := t.Of(kind)
			if category == "" {
				return all.Main
			}
			return by[category].Main
		}
		month, yearAgo := tr("к прошлому\nмесяцу"), tr("к прошлому\nгоду")
		if u.monthRunning() { // else a rent entered ahead reads as "50 000 ₽, −100%"
			day := ordinal(now().Day())
			month, yearAgo = fmt.Sprintf(tr("к прошлому\nмесяцу на %s"), day), fmt.Sprintf(tr("к прошлому\nгоду на %s"), day)
		}
		for _, was := range []struct {
			month ledger.Totals
			what  string
		}{{base(-1), month}, {base(-12), yearAgo}} {
			if b := sum(whole(was.month)); b > 0 {
				tile(change(sum(base(0)), b, kind), was.what)
			}
		}
	}
	inUSD := dollars(m)
	if own.Missing == 0 && own.MissingUSD > 0 && inUSD != "" {
		inUSD = fmt.Sprintf(tr("%s без учёта %s"), inUSD, records(own.MissingUSD))
	}
	sum := widget.NewRichText(line(money(m.Main), color, theme.SizeNameHeadingText, true))
	if inUSD != "" {
		sum.Segments = append(sum.Segments, caption(inUSD))
	}
	if own.Missing > 0 {
		sum.Segments = append(sum.Segments, caption(leftOut(own.Missing, own.MissingUSD)))
	}
	return container.NewVBox(container.NewBorder(nil, nil, chip, nil, sum), tiles)
}

// isPreset reports whether a stored category comes with the app: its name and icon are fixed.
func isPreset(category string) bool {
	return slices.Contains(expenseCategories, category) || slices.Contains(incomeCategories, category)
}

// editCategory gives a custom category an icon, renames it on all its entries of kind, or merges it into one already
// in use.
func (u *ui) editCategory(kind, category string) {
	often, rest := u.allCategories(kind)
	name := newSelectEntry(translated(slices.DeleteFunc(slices.Concat(often, rest), func(c string) bool { return c == category }), categoryName))
	name.SetText(categoryName(category))
	name.Validator = func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(tr("укажите категорию"))
		}
		return nil
	}
	picker, icon := u.iconPicker(kind, category)
	had := icon() // as the form opened: one that syncs in meanwhile is not ours to write back
	items := []*widget.FormItem{widget.NewFormItem(tr("Название"), name), widget.NewFormItem(tr("Иконка"), picker)}
	u.showForm(tr("Изменить категорию"), tr("Сохранить"), tr("Отмена"), nil, items, func() error {
		setIcon := func(category string) error {
			if icon() == had || isPreset(category) {
				return nil
			}
			return u.store.SetIcon(category, icon())
		}
		used, err := u.store.Categories(kind)
		if err != nil {
			return err
		}
		// Drop the old name first, or "кот" to "Кот" maps back to "кот" and changes nothing.
		used = slices.DeleteFunc(used, func(c string) bool { return c == category })
		to := category
		if name.Text != categoryName(category) { // untouched, it may still be another's in other letters: no reason to merge them
			to = categoryKey(name.Text, used)
		}
		if to == category {
			if err := setIcon(category); err != nil {
				return err
			}
			u.edited()
			return nil
		}
		es, err := u.store.Entries()
		if err != nil {
			return err
		}
		n := 0
		for _, e := range es {
			if e.Kind == kind && e.Category == category {
				n++
			}
		}
		question := fmt.Sprintf(tr("Записей: %d. Переименовать «%s» в «%s»?"), n, categoryName(category), categoryName(to))
		if isPreset(to) || slices.Contains(used, to) { // a preset, even one without entries yet, has no way back either
			question = fmt.Sprintf(tr("Записей: %d. Объединить «%s» с «%s»? Разделить их потом не получится."), n, categoryName(category), categoryName(to))
		}
		u.openDialog(dialog.NewConfirm(tr("Переименовать категорию"), question, func(ok bool) {
			if !ok {
				return
			}
			_, err := u.store.RenameCategory(kind, category, to)
			if err == nil {
				err = setIcon(to) // only now: a "No" above keeps the category as it was, icon and all
			}
			if u.scope != nil && u.scope.kind == kind && u.scope.category == category {
				u.scope = nil
			}
			u.edited()
			if err != nil {
				u.showError(err)
			}
		}, u.w))
		return nil
	})
}

// noteGroup is one note of a category, its entries and what they add up to.
type noteGroup struct {
	note    string // as first written
	es      []ledger.Entry
	sum     ledger.Money
	missing int // entries sum leaves out in USD
}

// noteGroups splits a category's entries by note, biggest first, the 8 biggest apart and the rest in one row, the bare
// ones last. noted holds the groups a note names, which are the only ones a tap can find.
func (u *ui) noteGroups(kind, category string, es []ledger.Entry) (groups, noted []*noteGroup, err error) {
	bare := &noteGroup{}
	byKey := map[string]*noteGroup{}
	for _, e := range es {
		if e.Kind != kind || category != "" && e.Category != category {
			continue
		}
		note := importer.Shop(e.Note)
		key := importer.ShopKey(e.Note)
		g := byKey[key]
		switch {
		case note == "":
			g = bare
		case g == nil:
			g = &noteGroup{note: note}
			byKey[key] = g
			noted = append(noted, g)
		}
		g.es = append(g.es, e)
	}
	for _, g := range append(noted, bare) {
		t, err := u.store.Totals(g.es)
		if err != nil {
			return nil, nil, err
		}
		g.sum, _ = t.Of(kind)
		g.missing = t.MissingUSD
	}
	slices.SortStableFunc(noted, func(a, b *noteGroup) int { return cmp.Compare(b.sum.Main, a.sum.Main) })
	groups = slices.Clone(noted)
	if len(noted) > 8 {
		rest := &noteGroup{note: tr("Другие заметки")}
		for _, g := range noted[8:] {
			rest.es = append(rest.es, g.es...)
			rest.sum.Main, rest.sum.USD = rest.sum.Main+g.sum.Main, rest.sum.USD+g.sum.USD
			rest.missing += g.missing
		}
		groups = append(groups[:8:8], rest)
	}
	if len(bare.es) > 0 {
		bare.note = tr("Без заметки")
		groups = append(groups, bare)
	}
	return groups, noted, nil
}

// noteRows draws note groups, each with a bar in hue against the biggest; tap opens the note's entries.
func noteRows(kind string, hue fyne.ThemeColorName, groups, noted []*noteGroup, tap func(string)) fyne.CanvasObject {
	var top float64
	for _, g := range groups {
		top = max(top, g.sum.Main)
	}
	color := map[bool]fyne.ThemeColorName{true: colorNameIncome, false: colorNameExpense}[kind == ledger.Income]
	rows := container.NewVBox()
	for i, g := range groups {
		if i > 0 {
			rows.Add(widget.NewSeparator())
		}
		var bar fyne.CanvasObject
		sum, inUSD := inOwn(g.es), ""
		if g.sum.Main > 0 { // else none of its entries has a rate yet
			sum, bar = money(g.sum.Main), bullet(g.sum.Main, 0, top, hue)
		}
		if g.missing == 0 { // else a part of it would read as the whole
			inUSD = dollars(g.sum)
		}
		row := statRow(widget.NewRichText(line(g.note, "", "", false)), sum, inUSD, color, facts([]widget.RichTextSegment{caption(fmt.Sprintf(tr("записей: %d"), len(g.es)))}), bar)
		if slices.Contains(noted, g) {
			row = newTapArea(row, func() { tap(g.es[0].Note) })
		}
		rows.Add(row)
	}
	return rows
}

// tapArea makes a whole row tappable, as a Totals category is.
type tapArea struct {
	widget.BaseWidget
	body  fyne.CanvasObject
	onTap func()
}

func newTapArea(body fyne.CanvasObject, onTap func()) fyne.CanvasObject {
	t := &tapArea{body: body, onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tapArea) Tapped(*fyne.PointEvent) { t.onTap() }

// TappedSecondary takes a long press for a tap, a turn later: Fyne hands one that closed a window on to what is under it.
func (t *tapArea) TappedSecondary(*fyne.PointEvent) { nextTurn(t.onTap) }

func (t *tapArea) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (t *tapArea) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(t.body) }
