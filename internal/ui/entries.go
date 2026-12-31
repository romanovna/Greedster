package ui

import (
	"cmp"
	"image/color"
	"slices"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// entryList is the month's entries on the entries page, each day under a line with its name and what it cost. The page
// scrolls, not the list, so the header goes up with the entries. The list is as tall as all of them but draws only
// those on screen: a thousand would take half a second at each letter in the search.
type entryList struct {
	widget.BaseWidget
	u          *ui
	page       *container.Scroll
	body       *fyne.Container
	rowH, dayH float32     // heights of a row and of a day's line
	days       map[int]int // where a day ends, by its first entry
	tops       []float32   // where each entry's row starts, its day's line above it
	height     float32
	rows       []*entryRow // entry i is drawn by rows[i%len(rows)]
	lit        int         // the entry the arrow keys are at
	focused    bool
}

func newEntryList(u *ui) *entryList {
	l := &entryList{u: u}
	l.body = container.New(rowsLayout{l})
	r := newEntryRow(l)
	l.rowH, l.dayH = r.MinSize().Height, r.day.MinSize().Height
	l.ExtendBaseWidget(l)
	return l
}

func (l *entryList) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(l.body) }

// rowsLayout lays out entryList.body.
type rowsLayout struct{ *entryList }

func (l rowsLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, l.height) }

func (l rowsLayout) Layout([]fyne.CanvasObject, fyne.Size) { l.place() }

// arrange measures where the rows of the entries to show go; place then draws each anew.
func (l *entryList) arrange() {
	es := l.u.shown
	l.days, l.tops, l.height = map[int]int{}, l.tops[:0], 0
	for i := 0; i < len(es); {
		end := i + 1
		for end < len(es) && es[end].Date == es[i].Date {
			end++
		}
		l.days[i] = end
		l.height += l.dayH
		for ; i < end; i++ {
			l.tops = append(l.tops, l.height)
			l.height += l.rowH
		}
	}
	l.lit = max(min(l.lit, len(es)-1), 0)
	for _, r := range l.rows {
		r.id = -1
	}
}

// place puts rows under the entries on screen, with some to spare on both sides.
func (l *entryList) place() {
	if l.page == nil {
		return // the page is still being built
	}
	above := l.page.Content.Size().Height - l.Size().Height // the entries start no lower in the page than this
	from, to := l.page.Offset.Y-above, l.page.Offset.Y+l.page.Size().Height
	first := max(sort.Search(len(l.tops), func(i int) bool { return l.tops[i] > from })-1, 0)
	end := sort.Search(len(l.tops), func(i int) bool { return l.tops[i]-l.dayH >= to })
	if end-first > len(l.rows) {
		for len(l.rows) < end-first {
			r := newEntryRow(l)
			l.rows = append(l.rows, r)
			l.body.Objects = append(l.body.Objects, r.day, r)
		}
		for _, r := range l.rows {
			r.id = -1 // i%len(rows) is another row now
		}
	}
	n := len(l.rows)
	for k, r := range l.rows {
		i := first + (k-first%n+n)%n
		if i >= end {
			r.id = -1
			r.Hide()
			r.day.Hide()
			continue
		}
		if r.id != i {
			r.show(i)
		}
		r.Move(fyne.NewPos(0, l.tops[i]))
		r.Resize(fyne.NewSize(l.Size().Width, l.rowH))
		r.day.Move(fyne.NewPos(0, l.tops[i]-l.dayH))
		r.day.Resize(fyne.NewSize(l.Size().Width, l.dayH))
	}
}

func (l *entryList) FocusGained() { l.focused = true; l.paint() }
func (l *entryList) FocusLost()   { l.focused = false; l.paint() }

func (l *entryList) TypedRune(rune) {}

// TypedKey moves the light with the arrows, scrolling the page to it, and opens the entry lit with Space.
func (l *entryList) TypedKey(e *fyne.KeyEvent) {
	step, ok := map[fyne.KeyName]int{fyne.KeyDown: 1, fyne.KeyUp: -1, fyne.KeySpace: 0}[e.Name]
	if !ok || len(l.u.shown) == 0 {
		return
	}
	if step == 0 {
		l.open(l.lit)
		return
	}
	l.lit = max(min(l.lit+step, len(l.u.shown)-1), 0)
	l.u.reveal(l.lit)
	l.paint()
}

func (l *entryList) open(id int) {
	l.lit = id
	l.paint()
	l.u.edit(l.u.shown[id])
}

func (l *entryList) paint() {
	for _, r := range l.rows {
		r.paint()
	}
}

// reveal scrolls the entries page so that entry id shows whole, with its day's line if it has one, clear of the dock and
// the button over it.
func (u *ui) reveal(id int) {
	page, l := u.list.page, u.list
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	top, height := at(l).Y+l.tops[id]-at(page).Y, l.rowH
	if _, ok := l.days[id]; ok {
		top, height = top-l.dayH, height+l.dayH
	}
	bringIn(page, top, height, page.Size().Height-dockSpace{u.dock, u.up}.MinSize(nil).Height-theme.Padding()) // the dock lies in offEdges
	l.place()
}

// entryRow draws one entry: a tap opens it, a long press or a right click asks whether to delete it.
type entryRow struct {
	widget.BaseWidget
	l            *entryList
	id           int // which of the entries shown, -1 for none
	bg           *canvas.Rectangle
	chip         *fyne.Container
	info, amount *widget.RichText
	day          *fyne.Container // the line over a day's first entry, no part of the row: a tap there does nothing
	name, cost   *widget.RichText
	hovered      bool
}

func newEntryRow(l *entryList) *entryRow {
	r := &entryRow{l: l, id: -1, bg: canvas.NewRectangle(color.Transparent), chip: newChip(chipSize)}
	r.bg.CornerRadius = 12
	r.info = widget.NewRichText(line("", "", "", true), caption(""))
	r.info.Truncation = fyne.TextTruncateEllipsis
	r.amount = widget.NewRichText(line("", "", "", true))
	r.name = widget.NewRichText(line("", "", theme.SizeNameCaptionText, true))
	r.cost = widget.NewRichText(caption(""))
	r.day = container.NewBorder(nil, nil, r.name, r.cost)
	r.ExtendBaseWidget(r)
	return r
}

func (r *entryRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(r.bg, container.NewBorder(nil, nil, r.chip, r.amount, r.info)))
}

func (r *entryRow) show(id int) {
	e := r.l.u.shown[id]
	r.id, r.hovered = id, false // the pointer was over another entry
	tick := ""
	if e.Confirmed() {
		tick = "✓"
	}
	setLines(r.info, line(categoryName(e.Category), "", "", true), caption(details(tick, e.Author, e.Note)))
	r.l.u.setChip(r.chip, e)
	text, c := entryAmount(e)
	setLines(r.amount, line(text, c, "", true))
	r.paint()
	r.Show()
	end, starts := r.l.days[id]
	if starts {
		setLines(r.name, line(dayName(e.Date, r.l.u.month.Year()), "", theme.SizeNameCaptionText, true))
		setLines(r.cost, caption(r.l.u.spent(r.l.u.shown[id:end]))) // only of days on screen: years have thousands
	}
	setVisible(r.day, starts)
}

func (r *entryRow) paint() {
	r.bg.FillColor = color.Transparent
	switch {
	case r.l.focused && r.id == r.l.lit:
		r.bg.FillColor = themeColor(theme.ColorNameSelection)
	case r.hovered:
		r.bg.FillColor = themeColor(theme.ColorNameHover)
	}
	r.bg.Refresh()
}

func (r *entryRow) Tapped(*fyne.PointEvent) {
	if r.id < 0 {
		return
	}
	if !fyne.CurrentDevice().IsMobile() { // there the focus would call up the keyboard
		r.l.u.w.Canvas().Focus(r.l)
	}
	r.l.open(r.id)
}

// TappedSecondary only asks: a phone takes any press over 0.4 s for a long one.
func (r *entryRow) TappedSecondary(*fyne.PointEvent) {
	if r.id >= 0 {
		r.l.u.confirmDelete(tr("Удалить запись?"), r.l.u.shown[r.id], func() {})
	}
}

func (r *entryRow) MouseIn(*desktop.MouseEvent)    { r.hovered = true; r.paint() }
func (r *entryRow) MouseMoved(*desktop.MouseEvent) {}
func (r *entryRow) MouseOut()                      { r.hovered = false; r.paint() }

// spent is what the expenses among es come to in the main currency, or as entered while one of them has no rate yet; empty
// for none.
func (u *ui) spent(es []ledger.Entry) string {
	es = slices.DeleteFunc(slices.Clone(es), func(e ledger.Entry) bool { return e.Kind != ledger.Expense })
	if len(es) == 0 {
		return ""
	}
	if t, err := u.store.Totals(es); err == nil && t.Missing == 0 {
		return "−" + scaleLabel(rounded(t.Expense.Main))
	}
	return "−" + strings.ReplaceAll(inOwn(es), " + ", " − ")
}

// dayName is "Сегодня", "Вчера", "21 дек, понедельник" or, for a day of another year than the one on screen,
// "21 дек 2025, воскресенье".
func dayName(date string, year int) string {
	switch date {
	case now().Format(time.DateOnly):
		return tr("Сегодня")
	case now().AddDate(0, 0, -1).Format(time.DateOnly):
		return tr("Вчера")
	}
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	weekday := tr(weekdayNames[d.Weekday()])
	if language != "en" {
		weekday = strings.ToLower(weekday)
	}
	day := shortDate(date)
	if d.Year() != year {
		day += d.Format(" 2006")
	}
	return day + ", " + weekday
}

// fillShelf puts the month's spending over the entries as a row of tiles, the biggest category first: a tap leaves
// its entries alone, another brings all back. The first tile opens the search in the shelf's place.
func (u *ui) fillShelf() {
	months, err := u.store.Months(u.month.Format("2006-01"))
	if err != nil {
		u.showError(err)
		return
	}
	by := months[u.month.Format("2006-01")].Expenses
	names, unrated := u.categories(ledger.Expense, by)
	picked := ""
	if u.scope != nil && u.scope.whole {
		picked = u.scope.category
		if !slices.Contains(names, picked) {
			names = append(names, picked) // none of it this month, yet the tile must be there to take the filter off
		}
	}
	search := newTile(shelfTile, theme.ColorNamePlaceHolder, theme.SearchIcon(), tr("Поиск"), "", true, false)
	u.shelf.Objects = []fyne.CanvasObject{newTapArea(search, u.openSearch)}
	for _, c := range names {
		sum := tenths(rounded(by[c].Main))
		if es := unrated[c]; es != nil {
			sum = inOwn(es)
		}
		tile := newTile(shelfTile, categoryColor(ledger.Entry{Kind: ledger.Expense, Category: c}), u.categoryIcon(c), categoryName(c), sum, true, c == picked)
		u.shelf.Add(newTapArea(tile, func() {
			u.scope = &entryScope{kind: ledger.Expense, category: c, whole: true, label: shorten(categoryName(c), scopeText, buttonText)}
			if c == picked {
				u.scope = nil
			}
			u.filter()
		}))
	}
	u.shelf.Refresh()
}

// shelfTile is how wide a tile on the shelf is.
const shelfTile = 72

func captionWidth(s string, bold bool) float32 {
	return fyne.MeasureText(s, theme.CaptionTextSize(), fyne.TextStyle{Bold: bold}).Width
}

// tileRoom is how wide a line under the icon of a tile that is width wide may be.
func tileRoom(width float32) float32 { return width - theme.Padding() }

// newTile is a category to tap, on the shelf and in the window to pick one: a round icon, or the first letter,
// over two lines, both cut to its width.
func newTile(width float32, c fyne.ThemeColorName, icon fyne.Resource, first, second string, bold, picked bool) fyne.CanvasObject {
	chip := newChip(chipSize)
	bg := chip.Objects[0].(*fyne.Container).Objects[0].(*canvas.Rectangle)
	bg.SetMinSize(fyne.NewSquareSize(46))
	bg.CornerRadius = 23
	drawChip(chip, c, icon, first)
	text := func(s string, bold bool) *colorText {
		t := newColorText("", theme.ColorNameForeground)
		t.TextSize, t.TextStyle.Bold, t.Alignment = theme.CaptionTextSize(), bold, fyne.TextAlignCenter
		t.Text = shorten(s, tileRoom(width), func(s string) float32 { return captionWidth(s, bold) })
		return t
	}
	ground := canvas.NewRectangle(color.Transparent)
	ground.CornerRadius = 14
	ground.SetMinSize(fyne.NewSize(width, 0))
	if picked {
		ground.FillColor = themeColor(theme.ColorNameSelection)
	}
	pad := theme.Padding()
	return container.NewStack(ground, container.New(layout.NewCustomPaddedLayout(pad, pad, 0, 0),
		container.New(layout.NewCustomPaddedVBoxLayout(0), chip, text(first, false), text(second, bold))))
}

// categories are those of the month's entries of kind: by sum as in by, then those none of whose entries has a rate
// yet, which by leaves out, with their entries in unrated.
func (u *ui) categories(kind string, by map[string]ledger.Money) (names []string, unrated map[string][]ledger.Entry) {
	unrated = map[string][]ledger.Entry{}
	for _, e := range u.entries {
		if _, rated := by[e.Category]; !rated && e.Kind == kind {
			unrated[e.Category] = append(unrated[e.Category], e)
		}
	}
	for c := range by {
		names = append(names, c)
	}
	for c := range unrated {
		names = append(names, c)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(by[b].Main, by[a].Main), cmp.Compare(a, b)) })
	return names, unrated
}

// openSearch puts the search in the shelf's place.
func (u *ui) openSearch() {
	u.searching = true
	u.filter()
	u.w.Canvas().Focus(u.search)
}

// closeSearch clears the search and puts the shelf back.
func (u *ui) closeSearch() {
	if u.w.Canvas().Focused() == u.search {
		u.w.Canvas().Unfocus()
	}
	u.searching = false
	u.search.SetText("")
	u.filter() // SetText filters only when there was text to clear
}
