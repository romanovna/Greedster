package ui

import (
	"context"
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// deletedEntries offers the deleted entries the backups still hold; unlike a restore, bringing some back leaves
// everything else the family did since as it is.
func (u *ui) deletedEntries() {
	s := u.store
	u.behindCancel(tr("Читаю копии…"), func(ctx context.Context) func() {
		es, err := s.Deleted(ctx)
		return func() {
			switch {
			case err != nil:
				u.showError(err)
			case len(es) == 0:
				u.openDialog(dialog.NewInformation(tr("Удалённые записи"), tr("Возвращать нечего. Запись, удалённая в день добавления, в копию не попадает."), u.w))
			default:
				u.pickDeleted(s, es)
			}
		}
	})
}

// deletedRow is a line of the list: a day of deletion, or an entry deleted that day.
type deletedRow struct {
	day     string
	from, n int // the entries it ticks: all of the day's for a day, itself for an entry
}

// deletedList passes Escape and Back on to the window, like the fields in keys.go.
type deletedList struct{ widget.List }

// CreateRenderer puts the scroll back, as entryList does: after a sleep the list was back at its top.
func (l *deletedList) CreateRenderer() fyne.WidgetRenderer {
	r := l.List.CreateRenderer()
	l.ScrollToOffset(l.GetScrollOffset())
	return r
}

func (l *deletedList) TypedKey(e *fyne.KeyEvent) { typeInto(l, &l.List, e) }

// pickDeleted lists es, deleted entries of s, the last deleted first, under the days they were deleted on, and brings back those ticked.
func (u *ui) pickDeleted(s *ledger.Store, es []ledger.DeletedEntry) {
	var rows []deletedRow
	head := -1 // the row of the day at hand
	for i, e := range es {
		if day := dayYear(e.Deleted); head < 0 || day != rows[head].day {
			head = len(rows)
			rows = append(rows, deletedRow{day: day, from: i})
		}
		rows[head].n++
		rows = append(rows, deletedRow{from: i, n: 1})
	}
	ticked := make([]bool, len(es))
	count := func(from, n int) (c int) {
		for _, t := range ticked[from : from+n] {
			if t {
				c++
			}
		}
		return c
	}

	bring := widget.NewButton("", nil)
	bring.Importance = widget.HighImportance
	list := &deletedList{}
	show := func() {
		n := count(0, len(es))
		bring.SetText(fmt.Sprintf(tr("Вернуть (%d)"), n))
		if n == 0 {
			bring.Disable()
		} else {
			bring.Enable()
		}
		list.Refresh()
	}
	toggle := func(r deletedRow) {
		on := count(r.from, r.n) < r.n
		for i := range r.n {
			ticked[r.from+i] = on
		}
		show()
	}
	list.Length = func() int { return len(rows) }
	list.CreateItem = func() fyne.CanvasObject {
		info := widget.NewRichText(line("", "", "", true), caption(""))
		info.Truncation = fyne.TextTruncateEllipsis
		amount := widget.NewRichText(line("", "", "", true))
		// Centred: a box as tall as the row would swallow a tap above or below its square, here the row takes it.
		return container.NewBorder(nil, nil, container.NewHBox(container.NewCenter(newCheck()), newChip(chipSize)), amount, info)
	}
	list.UpdateItem = func(id widget.ListItemID, o fyne.CanvasObject) {
		r, parts := rows[id], o.(*fyne.Container).Objects
		left := parts[1].(*fyne.Container).Objects
		info, tick, chip, amount := parts[0].(*widget.RichText), left[0].(*fyne.Container).Objects[0].(*check), left[1].(*fyne.Container), parts[2].(*widget.RichText)
		setVisible(chip, r.day == "")
		defer o.Refresh() // a reused row gives a day the chip's room, and takes it back for an entry
		n := count(r.from, r.n)
		tick.Checked, tick.Partial = n == r.n, 0 < n && n < r.n
		tick.OnChanged = func(bool) { toggle(r) }
		tick.Refresh()
		if r.day != "" {
			setLines(info, line(fmt.Sprintf(tr("Удалено %s"), r.day), theme.ColorNamePrimary, "", true), caption(fmt.Sprintf(tr("записей: %d"), r.n)))
			setLines(amount)
			return
		}
		e := es[r.from].Entry
		date := shortDate(e.Date)
		if d, err := time.Parse(time.DateOnly, e.Date); err == nil && d.Year() != time.Now().Year() {
			date = dayYear(d)
		}
		setLines(info, line(categoryName(e.Category), "", "", true), caption(details(date, e.Author, e.Note)))
		u.setChip(chip, e)
		text, hue := entryAmount(e)
		setLines(amount, line(text, hue, "", true))
	}
	list.OnSelected = func(id widget.ListItemID) {
		list.UnselectAll()
		toggle(rows[id])
	}
	list.ExtendBaseWidget(list)
	show()

	// As tall as its rows, but the title and the buttons stay in view.
	room := canvas.NewRectangle(color.Transparent)
	d := dialog.NewCustomWithoutButtons(tr("Удалённые записи"), container.NewStack(room, list), u.w)
	bring.OnTapped = func() {
		d.Hide()
		var chosen []ledger.DeletedEntry
		for i, e := range es {
			if ticked[i] {
				chosen = append(chosen, e)
				u.dropScopeHiding(e.Entry)
			}
		}
		u.behindProgress(tr("Восстанавливаю записи…"), func() func() {
			n, err := s.Revive(chosen)
			return func() {
				if err != nil {
					u.showError(err)
					return
				}
				u.edited()
				u.updateRates(u.running[s])
				// The entries may be of a month not on screen.
				u.openDialog(dialog.NewInformation(tr("Удалённые записи"), fmt.Sprintf(tr("Возвращено записей: %d"), n), u.w))
			}
		})
	}
	d.SetButtons([]fyne.CanvasObject{widget.NewButton(tr("Закрыть"), d.Hide), bring})
	rowH := list.CreateItem().MinSize().Height + theme.Padding()
	h := float32(len(rows)) * rowH
	if _, area := u.w.Canvas().InteractiveArea(); area.Height > 0 { // not above zero on mobile before the first frame
		h = min(h, area.Height-(d.MinSize().Height-list.MinSize().Height)-2*theme.Padding())
	}
	room.SetMinSize(fyne.NewSize(0, max(h, rowH)))
	u.showFitted(d)
}

// dayYear is a day with its year, "15 дек 2026".
func dayYear(t time.Time) string {
	return fmt.Sprintf("%s %d", shortDate(t.Format(time.DateOnly)), t.Year())
}
