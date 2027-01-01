package ui

// End-to-end regression: whole family devices (real UI, store and sync code), each on its own DB,
// driven through their forms the way a person taps them, syncing over HTTP on loopback.
// Only UDP discovery and its 10 s timer are replaced by exchange(): they need a real LAN.
// Every user-visible feature gets a scenario here.

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/mobile"
	fynelang "fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// family is the code every test family shares; install with "" starts a new family instead.
const family = "JRZH-MJJW-UW3E-EQKF-FL4L-5JGR-IBWM-UDTJ-PIAA-7I5V-QYLD-G5S6-447O-3A3W"

type upkeepFunc = func(context.Context, *ledger.Store, *ledger.Nudge, func(), func(error), func(error))

// realUpkeep is the app's own, which TestMain swaps out.
var realUpkeep = upkeep

func TestMain(m *testing.M) {
	// No test reaches the internet: the rate source is "down", loopback peers still answer.
	http.DefaultTransport = offline{http.DefaultTransport}
	// Nor the real sync port: devices meet through exchange().
	runSync = func(*ledger.LAN, context.Context) {}
	// Nor backups and monthly entries on their own clock: tests take them when they choose.
	upkeep = func(context.Context, *ledger.Store, *ledger.Nudge, func(), func(error), func(error)) {}
	// Nor timers that take lines off the dock: tests move what they tell back in time instead.
	later = func(time.Duration, func()) {}
	// Nor the rate source's clock: monthly entries fall due by this one.
	dueToday = func() (string, bool) { return time.Now().Format(time.DateOnly), true }
	os.Exit(m.Run())
}

type offline struct{ http.RoundTripper }

func (o offline) RoundTrip(r *http.Request) (*http.Response, error) {
	if ip := net.ParseIP(r.URL.Hostname()); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("tests are offline")
	}
	return o.RoundTripper.RoundTrip(r)
}

func TestE2EFirstRunAndRestart(t *testing.T) {
	test.NewTempApp(t)
	today := time.Now().Format(time.DateOnly)
	d := install(t, "Папа", family, "Русский")
	d.wantStatus(false, false) // looking for devices goes unsaid
	d.fetchRates(today)

	d.tap("Добавить")
	if d.submit(field{"Категория", "Продукты"}, field{"Сумма", "0"}) {
		t.Fatal("saved a zero amount")
	}
	d.tap("Отмена")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Заметка", "рынок"})
	d.wantRow("Продукты", "Папа", "рынок", "1 500,00 RUB")
	d.want(d.u.balance.String(), "-1 500,00 ₽", "-18,75 $")

	// An entry for last month is filed there, not here.
	lastMonth := time.Now().AddDate(0, 0, -time.Now().Day()).Format(time.DateOnly)
	d.add(field{"Дата", lastMonth}, field{"Категория", "Транспорт"}, field{"Сумма", "300"})
	d.wantNoRow("Транспорт")
	d.tapIcon(theme.NavigateBackIcon())
	d.wantRow("Транспорт", "300,00 RUB")
	d.wantNoRow("Продукты")

	id, _ := d.u.store.Get("device_id")
	d.restart()
	if top := d.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("settings asked again after restart: %s", texts(top))
	}
	d.wantRow("Продукты", "Папа", "рынок", "1 500,00 RUB")
	if got, _ := d.u.store.Get("device_id"); got != id {
		t.Fatal("device id changed on restart: peers would see a new device")
	}
}

func TestE2EEditsAndDeletesReachEveryDevice(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Заметка", "рынок"})

	exchange(mama, papa)
	mama.want(mama.u.status.String(), "Синхронизировано с 127.0.0.1")
	mama.wantStatus(true, false)
	// A sync that brings nothing keeps the line's time: it tells when the news came, not when a sync last ran.
	mama.u.sync.brought = mama.u.sync.brought.Add(-freshFor / 2)
	exchange(mama, papa)
	mama.want(mama.u.status.String(), "Синхронизировано с 127.0.0.1 в "+mama.u.sync.brought.Format("15:04:05"))
	// The line is news for freshFor, then the dock is quiet again; a sync that brings nothing stays unsaid.
	mama.u.sync.brought = mama.u.sync.brought.Add(-freshFor)
	exchange(mama, papa)
	mama.wantStatus(false, false)
	mama.syncPage()
	mama.want(strings.Join(mama.screenTexts(), " "), "Синхронизировано с 127.0.0.1", "Папа — сегодня")
	mama.tap(tr("Отмена"))
	mama.tap(tr("Записи"))
	mama.wantRow("Продукты", "Папа", "рынок", "1 500,00 RUB")
	mama.want(mama.u.balance.String(), "-1 500,00 ₽") // the rates came with the sync

	// Offline, both edit the same entry: Mama the amount, Papa the note. Both edits survive.
	mama.open("Продукты")
	mama.form(field{"Сумма", "2000"})
	papa.open("Продукты")
	papa.form(field{"Заметка", "рынок и аптека"})
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "рынок и аптека", "2 000,00 RUB")
	}

	// Papa has the entry open while Mama's new amount syncs in: saving his note keeps her amount.
	papa.open("Продукты")
	mama.open("Продукты")
	mama.form(field{"Сумма", "2500"})
	exchange(papa, mama)
	papa.form(field{"Заметка", "аптека"})
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "аптека", "2 500,00 RUB")
	}

	mama.delete("Продукты")
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantNoRow("Продукты")
		d.want(d.u.balance.String(), "0,00 ₽")
		if !d.u.empty.Visible() {
			t.Error("empty month shows no hint")
		}
	}
}

// Papa's form is open when Mama's delete syncs in: Save says why and keeps what he typed, and Cancel leaves the entry
// gone with none of his words in any cell.
func TestE2EEditOfEntryDeletedMeanwhile(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	exchange(papa, mama)
	papa.open("Продукты")
	mama.delete("Продукты")
	exchange(papa, mama)
	papa.refused("Запись удалили на другом устройстве", field{"Сумма", "1700"}, field{"Заметка", "секрет"})
	papa.tap("Отмена")
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("the form is still open after Cancel: %s", texts(top))
	}
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantNoRow("Продукты")
		d.wantEntries(0)
		cells, err := d.u.store.All()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cells {
			if strings.Contains(c.Value, "секрет") {
				t.Errorf("a cell %+v holds the typed note", c)
			}
		}
	}
}

func TestE2ENewDeviceGetsEverything(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	mama.add(field{"Категория", "Коммуналка"}, field{"Сумма", "4200"})
	exchange(mama, papa)

	// A newer app version on Mama's phone wrote a field this version does not know: it must travel on.
	bill := mama.u.entries[slices.IndexFunc(mama.u.entries, func(e ledger.Entry) bool { return e.Category == "Коммуналка" })]
	future := ledger.Cell{Entity: bill.ID, Field: "receipt", Value: "photo-1", TS: time.Now().UnixMilli(), Device: "newer-app"}
	if _, err := mama.u.store.Merge([]ledger.Cell{future}); err != nil {
		t.Fatal(err)
	}
	exchange(papa, mama)

	son := install(t, "Сын", family, "Русский")
	exchange(son, papa) // never met Mama: her entry comes through Papa
	son.wantRow("Продукты", "Папа", "1 500,00 RUB")
	son.wantRow("Коммуналка", "Мама", "4 200,00 RUB")
	son.want(son.u.balance.String(), "-5 700,00 ₽")
	cells, err := son.u.store.All()
	if err != nil || !slices.Contains(cells, future) {
		t.Fatalf("unknown field was not forwarded: %v", err)
	}
}

func TestE2EOtherFamilyGetsNothing(t *testing.T) {
	test.NewTempApp(t)
	papa, neighbour := install(t, "Папа", family, "Русский"), install(t, "Сосед", "", "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})

	exchange(neighbour, papa)
	// Never synced before: a neighbour on a shared Wi-Fi, counted calmly, not shown as a wrong code to retype.
	for _, d := range []*device{papa, neighbour} {
		d.wantStatus(false, false)
	}
	papa.syncPage()
	papa.want(strings.Join(papa.screenTexts(), " "), "Рядом устройства других семей: 1")
	papa.tap(tr("Отмена"))
	neighbour.wantNoRow("Продукты")

	// The family's code pasted in settings later: now it syncs.
	neighbour.familySettings()
	neighbour.form(field{"Код семьи", family})
	exchange(neighbour, papa)
	neighbour.wantRow("Продукты", "Папа")
	neighbour.wantStatus(true, false)
}

// TestE2EDockLeavesLastEntryClear: the dock floats over the list, yet the last entry scrolls up clear of it,
// also once the status in the dock has grown by a line.
func TestE2EDockLeavesLastEntryClear(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for _, c := range []string{"Продукты", "Транспорт", "Здоровье", "Дети", "Одежда", "Развлечения", "Коммуналка", "Прочее"} {
		d.add(field{"Категория", c}, field{"Сумма", "100"})
	}
	for _, status := range []func(){func() {}, func() { d.u.onSync("192.168.1.9", ledger.ErrOtherVersion) }} {
		status()
		d.w.Resize(fyne.NewSize(520, 699)) // the test canvas lays out again only when resized
		d.w.Resize(fyne.NewSize(520, 700))
		d.u.pages[0].ScrollToBottom()
		last := categoryName(d.u.entries[len(d.u.entries)-1].Category)
		at := fyne.CurrentApp().Driver().AbsolutePositionForObject
		i := slices.IndexFunc(d.rows(), func(r row) bool { return strings.HasPrefix(r.text, last) })
		if i < 0 {
			t.Fatalf("last entry %q not shown at the bottom of the list", last)
		}
		if box := d.rows()[i].box; at(box).Y+box.Size().Height > at(d.u.dock).Y {
			t.Errorf("last entry %q ends at %.0f, under the dock from %.0f", last, at(box).Y+box.Size().Height, at(d.u.dock).Y)
		}
	}
}

// TestE2ELatestEntryOnTop: on a phone the expense just added is checked with a glance, so within its day it comes first,
// on every device alike, and an edit of anything but the date leaves it where it was.
func TestE2ELatestEntryOnTop(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	order := func(d *device) (out []string) {
		for _, e := range d.u.shown {
			out = append(out, e.Category)
		}
		return out
	}
	want := func(after string, categories ...string) {
		t.Helper()
		exchange(papa, mama)
		for name, d := range map[string]*device{"Папа": papa, "Мама": mama} {
			if got := order(d); !slices.Equal(got, categories) {
				t.Errorf("%s: %s lists %v, want %v", after, name, got, categories)
			}
		}
	}
	yesterday := time.Now().AddDate(0, 0, -1)
	if yesterday.Month() != time.Now().Month() {
		yesterday = time.Now().AddDate(0, 0, 1) // the 1st: any other day of the month on screen
	}
	for _, c := range []string{"Продукты", "Транспорт", "Здоровье", "Дети", "Одежда"} {
		papa.add(field{"Категория", c}, field{"Сумма", "100"})
	}
	want("added", "Одежда", "Дети", "Здоровье", "Транспорт", "Продукты")
	mama.open("Транспорт")
	mama.form(field{"Сумма", "250"})
	want("amount edited", "Одежда", "Дети", "Здоровье", "Транспорт", "Продукты")
	for _, day := range []time.Time{yesterday, time.Now()} { // away and back
		papa.open("Продукты")
		papa.form(field{"Дата", day.Format(time.DateOnly)})
	}
	want("moved to the day last", "Продукты", "Одежда", "Дети", "Здоровье", "Транспорт")
}

// TestE2EAmountTakesDigits: a phone opens its number keyboard for the amount and letters for the rest.
func TestE2EAmountTakesDigits(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.tap(tr("Добавить"))
	for label, want := range map[string]mobile.KeyboardType{"Сумма": mobile.NumberKeyboard, "Заметка": mobile.SingleLineKeyboard} {
		if got := d.item(label).(mobile.Keyboardable).Keyboard(); got != want {
			t.Errorf("%s opens keyboard %v, want %v", label, got, want)
		}
	}
}

// TestE2EKeyboardPutsDockAway: a phone's keyboard leaves half the screen, and the dock on top of it covered Save.
func TestE2EKeyboardPutsDockAway(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.w.Resize(fyne.NewSize(360, 800))
	d.syncPage()
	window := d.w.Content().Size()
	for _, c := range []struct {
		what   string
		bottom float32 // how much of the window a phone keeps for itself
		dock   bool
	}{{"keyboard open", 290, false}, {"keyboard closed", 0, true}, {"system buttons", 72, true}} {
		d.w.Content().Resize(window.SubtractWidthHeight(0, c.bottom)) // as Fyne does on a phone
		if d.u.dock.Visible() != c.dock {
			t.Errorf("%s: dock shown is %v, want %v", c.what, d.u.dock.Visible(), c.dock)
		}
	}
}

// inside checks that o shows whole in the first height of the window.
func inside(t *testing.T, what string, o fyne.CanvasObject, height float32) {
	t.Helper()
	top := fyne.CurrentApp().Driver().AbsolutePositionForObject(o).Y
	if bottom := top + o.Size().Height; top < 0 || bottom > height {
		t.Errorf("%s spans %.0f–%.0f in a window %.0f tall", what, top, bottom, height)
	}
}

// TestE2EFormFitsAboveKeyboard: a phone's keyboard, or the phone on its side, leaves less height than the entry form
// needs. The form scrolls then under Save and Cancel, which stay on screen, the field typed into stays in view, and
// with the height back all of it shows again.
func TestE2EFormFitsAboveKeyboard(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.w.Resize(fyne.NewSize(100, 100)) // a phone shows the welcome before it knows its size
	d.tap(tr("Добавить"))
	d.w.Resize(fyne.NewSize(360, 800))
	if w := d.item("Заметка").Size().Width; w < 300 {
		t.Errorf("the form keeps %.0f of width in a window 360 wide", w)
	}
	button := func(label string) *formButton { // itself, not the widget.Button inside, which has no place on screen
		return find(d.screen(), func(b *formButton) bool { return b.Text == tr(label) })
	}
	inside(t, "Save, no keyboard", button("Сохранить"), 800)
	for _, label := range []string{"Заметка", "Сумма"} {
		d.w.Canvas().Focus(d.item(label).(fyne.Focusable))
		d.w.Resize(fyne.NewSize(360, 420))
		inside(t, label+" above the keyboard", d.item(label), 420)
		inside(t, "Save above the keyboard", button("Сохранить"), 420)
		inside(t, "Cancel above the keyboard", button("Отмена"), 420)
		d.w.Resize(fyne.NewSize(360, 800))
		inside(t, "Save, keyboard closed", button("Сохранить"), 800)
		inside(t, "Type, keyboard closed", d.item("Тип"), 800)
	}
	d.w.Resize(fyne.NewSize(360, 420))
	for _, label := range []string{"Заметка", "Сумма", "Заметка"} { // the keyboard stays open from field to field
		d.w.Canvas().Focus(d.item(label).(fyne.Focusable))
		inside(t, label+" tapped with the keyboard open", d.item(label), fyne.CurrentApp().Driver().AbsolutePositionForObject(button("Сохранить")).Y)
	}
	d.form(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	d.wantRow("Продукты", "100,00 RUB")

	d.w.Resize(fyne.NewSize(360, 640)) // a small phone still shows all of the form
	d.open("Продукты")
	if s := find[*container.Scroll](d.screen(), nil); s.Size().Height < s.Content.MinSize().Height {
		t.Errorf("on a small phone %.0f of the form's %.0f show", s.Size().Height, s.Content.MinSize().Height)
	}
}

// TestE2EFormFitsPhoneWidth: the form of an entry late in the month, whose repeat box names a two-digit day beside
// "Duplicate", is no wider than a phone, or the right edge of every field is cut off.
func TestE2EFormFitsPhoneWidth(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the width
	for _, lang := range []string{"Русский", "English"} {
		d := install(t, "Папа", family, lang)
		d.w.Resize(fyne.NewSize(360, 640))
		d.add(field{tr("Дата"), time.Now().Format("2006-01") + "-28"}, field{tr("Категория"), "Кот"}, field{tr("Сумма"), "100"})
		d.open("Кот")
		if s := find[*container.Scroll](d.screen(), nil); s.Size().Width < s.Content.MinSize().Width {
			t.Errorf("%s: %.0f of the form's %.0f of width show on a phone", lang, s.Size().Width, s.Content.MinSize().Width)
		}
	}
}

// TestE2ESettingsFieldAboveKeyboard: the settings page brings the field typed into above a phone's keyboard, and
// a line that comes or goes in the dock meanwhile does not take the page back to the field.
func TestE2ESettingsFieldAboveKeyboard(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.w.Resize(fyne.NewSize(360, 800))
	d.syncPage()
	peers := find(d.screen(), func(e *entry) bool { return e.MultiLine })
	window := d.w.Content().Size()
	keyboard := func(height float32) { d.w.Content().Resize(window.SubtractWidthHeight(0, height)) } // as Fyne does on a phone
	d.w.Canvas().Focus(peers)
	keyboard(window.Height - 200)
	page := d.u.pages[2]
	bottom := fyne.CurrentApp().Driver().AbsolutePositionForObject(page).Y + 200
	inside(t, "the addresses above the keyboard", peers, bottom)

	page.ScrollToTop()
	d.w.Content().Refresh() // as when a line comes to the dock: laid out again at the same height
	if page.Offset.Y != 0 {
		t.Errorf("the page jumped to %.0f with the keyboard as it was", page.Offset.Y)
	}
	d.w.Canvas().Unfocus()
	d.w.Canvas().Focus(peers)
	inside(t, "the addresses tapped with the keyboard open", peers, bottom)
}

// TestE2EHeaderScrollsWithEntries: on a phone the balance and its hamster take a third of the screen, so they scroll up
// with the entries, while the month stays; at the end the last entry sits above the dock, and a tap there still opens the
// entry. The button back to the top comes with the entries far down only, over the dock's coin.
func TestE2EHeaderScrollsWithEntries(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for i := range 24 {
		d.add(field{"Категория", "Продукты"}, field{"Сумма", fmt.Sprint(100 + i)})
	}
	d.w.Resize(fyne.NewSize(360, 640))
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	top := at(d.u.title).Y
	if first := d.rows()[0].box; at(first).Y < at(d.u.hero).Y+d.u.hero.Size().Height {
		t.Errorf("the first entry at %.0f is under the header, which ends at %.0f", at(first).Y, at(d.u.hero).Y+d.u.hero.Size().Height)
	}
	if d.u.up.Visible() {
		t.Error("the button back to the top shows at the top")
	}
	arrow := find(d.u.bar, func(i *canvas.Image) bool { return i.Resource.Name() == theme.NavigateBackIcon().Name() })
	if r, g, b, a := arrow.Image.At(arrow.Image.Bounds().Dx()/2, arrow.Image.Bounds().Dy()/2).RGBA(); r != a || g != a || b != a {
		t.Error("the arrow to the month before is not white on the blue")
	}

	test.Scroll(d.w.Canvas(), fyne.NewPos(180, at(d.u.dock).Y-40), 0, -10000) // the wheel over the entries
	if y := at(d.u.title).Y; y != top || !d.drawn(d.u.title) {
		t.Errorf("the month went from %.0f to %.0f with the entries scrolled to the end, want it to stay", top, y)
	}
	if end := at(d.u.hero).Y + d.u.hero.Size().Height; end > at(d.u.bar).Y+d.u.bar.Size().Height {
		t.Errorf("the balance still shows down to %.0f with the entries scrolled to the end", end)
	}
	if up := at(d.u.up).Y + d.u.up.Size().Height; !d.u.up.Visible() || up > at(d.u.dock).Y {
		t.Errorf("the button back to the top, visible %t, ends at %.0f, want it above the dock at %.0f", d.u.up.Visible(), up, at(d.u.dock).Y)
	}
	test.TapCanvas(d.w.Canvas(), at(d.u.up).AddXY(10, 10))
	if y := d.u.pages[0].Offset.Y; y != 0 || d.u.up.Visible() {
		t.Errorf("the button back to the top leaves the entries at %.0f, itself visible %t", y, d.u.up.Visible())
	}
	test.Scroll(d.w.Canvas(), fyne.NewPos(180, at(d.u.dock).Y-40), 0, -10000)
	e := d.u.entries[len(d.u.entries)-1]
	amount, _ := entryAmount(e)
	i := slices.IndexFunc(d.rows(), func(r row) bool { return strings.HasSuffix(r.text, amount) })
	if i < 0 {
		t.Fatalf("the last entry, %s, is not in the list", amount)
	}
	box := d.rows()[i].box
	lit := box.id
	if bottom := at(box).Y + box.Size().Height; bottom > at(d.u.dock).Y {
		t.Errorf("the last entry ends at %.0f, under the dock from %.0f", bottom, at(d.u.dock).Y)
	}
	test.TapCanvas(d.w.Canvas(), fyne.NewPos(180, at(box).Y+box.Size().Height/2))
	if dlg := d.w.Canvas().Overlays().Top(); dlg == nil || find(dlg, func(f *entry) bool { return f.Text == num().Amount(e.Amount) }) == nil {
		t.Errorf("a tap on the last entry does not open it with its amount %s", num().Amount(e.Amount))
	}

	// Back at the top, the entry the tap lit is far below: an arrow brings the one above it into view.
	d.tap(tr("Отмена"))
	test.Scroll(d.w.Canvas(), fyne.NewPos(180, at(d.u.dock).Y-40), 0, 10000)
	d.w.Canvas().Focus(d.u.list)
	d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	box = d.rows()[slices.IndexFunc(d.rows(), func(r row) bool { return r.box.id == lit-1 })].box
	if bottom := at(box).Y + box.Size().Height; at(box).Y < 0 || bottom > at(d.u.dock).Y {
		t.Errorf("the entry lit by arrow Up spans %.0f–%.0f, not in view above the dock from %.0f", at(box).Y, bottom, at(d.u.dock).Y)
	}
}

// TestE2ERedrawKeepsNoMemory: each letter in the search and each sync redraws the entries page, and the memory it took
// comes back. Fyne 2.8.4 kept about 1 MB each time: the fonts, parsed again for the header's theme.
func TestE2ERedrawKeepsNoMemory(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"}, field{"Заметка", "хлеб"})
	live := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	redraw := func(times int) {
		for range times {
			d.u.search.SetText("хлеб")
			d.u.search.SetText("")
		}
	}
	redraw(1)
	before := live()
	const letters = 10
	redraw(letters / 2)
	if kept := (live() - before) / letters; kept > 200_000 {
		t.Errorf("a letter keeps %d KB", kept/1000)
	}
}

// TestE2ELongListDrawsWhatShows: of a thousand entries only a few screens are drawn, or a letter in the search would take
// half a second, and those on screen are the right ones wherever the page is: scrolled, searched, resized, back from Totals.
func TestE2ELongListDrawsWhatShows(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	es := make([]ledger.Entry, 1000)
	for i := range es {
		es[i] = ledger.Entry{Kind: ledger.Expense, Date: "2026-12-01", Category: "Продукты", Amount: int64(10000 + i), Currency: "RUB", Note: fmt.Sprint("чек ", i)}
		if i < 20 {
			es[i].Date = "2026-12-02" // a day of its own to open from Totals: that dialog draws every entry
		}
	}
	ledger.FillImportIDs(es)
	if _, err := d.u.store.Import(es); err != nil {
		t.Fatal(err)
	}
	d.u.reload()
	d.showMonth("2026-12")
	d.w.Resize(fyne.NewSize(360, 640))
	page := d.u.pages[0]
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	check := func(when string) {
		t.Helper()
		rows := d.rows()
		if len(rows) > 60 {
			t.Errorf("%s: %d rows are drawn, want about a screenful", when, len(rows))
		}
		top, bottom := at(page).Y, at(page).Y+page.Size().Height
		list := at(d.u.list).Y
		seen := 0
		for id, e := range d.u.shown {
			y := list + d.u.list.tops[id]
			if y+d.u.list.rowH <= top || y >= bottom {
				continue
			}
			seen++
			amount, _ := entryAmount(e)
			if !slices.ContainsFunc(rows, func(r row) bool {
				return strings.HasSuffix(r.text, amount) && at(r.box).Y == y
			}) {
				t.Errorf("%s: entry %d, %s, is missing at %.0f", when, id, amount, y)
				return
			}
		}
		if seen < 3 {
			t.Errorf("%s: only %d entries are on screen", when, seen)
		}
	}
	wheel := func(dy float32) {
		t.Helper()
		was := page.Offset.Y
		test.Scroll(d.w.Canvas(), fyne.NewPos(180, at(d.u.dock).Y-40), 0, dy)
		if page.Offset.Y == was {
			t.Fatalf("the page stays at %.0f under the wheel", was)
		}
	}

	wheel(-300)
	check("scrolled past the header")
	for range 5 {
		wheel(-1234.5)
		check("scrolled down")
	}
	d.w.Resize(fyne.NewSize(360, 1200))
	check("in a taller window")
	d.w.Resize(fyne.NewSize(360, 640))
	d.tap(tr("Итоги"))
	d.u.reload() // a sync, while the header is out of the entries page
	d.tap(tr("Записи"))
	page.Content.Resize(fyne.NewSize(page.Content.Size().Width, page.Content.MinSize().Height)) // as the real driver does once the header is back in it
	check("back from Totals")
	wheel(-1e6)
	check("at the end")
	wheel(3000)
	check("scrolled up")
	// Fyne drops a widget's renderer once it was not painted for a minute, as over a phone's sleep, and makes a new one.
	t.Run("sleep", func(t *testing.T) { test.TempWidgetRenderer(t, d.u.list) })
	test.TempWidgetRenderer(t, d.u.list).Layout(d.u.list.Size())
	check("back from a minute away")
	d.u.search.SetText("чек 1")
	check("searched")
	d.u.search.SetText("чек 11")
	check("searched for less")
	d.u.search.SetText("")
	check("with the search over")

	// The entry a key lit is far away by now: a key brings it back.
	wheel(1e6)
	d.w.Canvas().Focus(d.u.list)
	for range 30 {
		d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	}
	check("30 entries down by keys")
	wheel(-20000)
	check("scrolled away from the lit entry")
	d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if dlg := d.w.Canvas().Overlays().Top(); dlg == nil || find(dlg, func(f *entry) bool { return f.Text == num().Amount(d.u.shown[30].Amount) }) == nil {
		t.Error("Space does not open the lit entry")
	}
	d.tap(tr("Отмена"))
	check("with the lit entry opened from afar")
	d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	check("back at the lit entry by a key")
	if y := at(d.u.list).Y + d.u.list.tops[29]; y < at(page).Y || y+d.u.list.rowH > at(d.u.dock).Y {
		t.Errorf("the entry lit by arrow Up is at %.0f, not in view", y)
	}

	// Rows that showed other entries before, as the list recycles them, act on the one they show now.
	wheel(-1e6)
	wheel(900)
	wheel(-900)
	last := d.u.shown[len(d.u.shown)-1]
	lastAt := fyne.NewPos(60, at(d.u.list).Y+d.u.list.tops[len(d.u.shown)-1]+d.u.list.rowH/2)
	test.TapCanvas(d.w.Canvas(), lastAt)
	if dlg := d.w.Canvas().Overlays().Top(); dlg == nil || find(dlg, func(f *entry) bool { return f.Text == num().Amount(last.Amount) }) == nil {
		t.Error("a tap on the last entry does not open it")
	}
	d.tap(tr("Отмена"))
	amount, _ := entryAmount(last)
	rows := d.rows()
	i := slices.IndexFunc(rows, func(r row) bool { return strings.HasSuffix(r.text, amount) })
	test.TapSecondary(rows[i].box)
	if q := d.w.Canvas().Overlays().Top(); q == nil || !strings.Contains(texts(q), last.Note) {
		t.Errorf("a long press on the last entry asks about another entry: %q", texts(q))
	}
	d.tap("Нет")
	d.u.showDay("2026-12-02")
	d.tap(tr("Открыть в записях"))
	check("at the day picked on Totals")
}

// TestE2EDockRowStaysBlank: the blank the dock leaves under the last entry lights up neither under the pointer
// nor on a tap, the way an entry does.
func TestE2EDockRowStaysBlank(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // the app's own, faint hover
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	c := d.w.Canvas()
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	box := d.rows()[0].box
	x := at(d.u.list).X + d.u.list.Size().Width/2
	entry := fyne.NewPos(x, at(box).Y+2)                                 // above the entry's text
	blank := fyne.NewPos(x, at(box).Y+box.Size().Height+d.u.list.rowH/2) // the blank is as tall as the dock
	pixel := func(p fyne.Position) color.Color { return c.Capture().At(int(p.X), int(p.Y)) }
	idle := pixel(blank)

	test.MoveMouse(c, entry)
	if pixel(entry) == idle {
		t.Fatal("an entry does not light up under the pointer, so this test sees no highlight")
	}
	test.MoveMouse(c, blank)
	if got := pixel(blank); got != idle {
		t.Errorf("the blank under the pointer is %v, want %v as idle", got, idle)
	}
	test.TapCanvas(c, blank)
	if got := pixel(blank); got != idle {
		t.Errorf("the blank once tapped is %v, want %v as idle", got, idle)
	}

	c.Focus(d.u.list)
	d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown}) // from the last entry
	if got := pixel(blank); got != idle {
		t.Errorf("the blank after arrow Down is %v, want %v as idle", got, idle)
	}
	if pixel(entry) == idle {
		t.Error("the last entry lost its keyboard highlight to the blank")
	}
	d.u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if d.w.Canvas().Overlays().Top() == nil {
		t.Error("Space after arrow Down does not open the last entry")
	}
}

// TestE2ELongPressSaves: on a phone a slow finger makes a tap on Save a long press. It still saves, and the form's other
// buttons do what they say too.
func TestE2ELongPressSaves(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	button := func(label string) *formButton {
		t.Helper()
		b := find(d.screen(), func(b *formButton) bool { return b.Text == label })
		if b == nil {
			t.Fatalf("the form has no %q", label)
		}
		return b
	}
	press := func(label string) { t.Helper(); test.TapSecondary(button(label)) }
	d.tap("Жильё")
	press("Сохранить")
	if d.w.Canvas().Overlays().Top() == nil {
		t.Fatal("a long press on a disabled Save closed the form")
	}
	d.set(d.item("Сумма"), "300")
	press("Сохранить")
	d.wantRow("Жильё", "300,00 RUB")

	d.tap("Добавить")
	press("Отмена")
	if d.w.Canvas().Overlays().Top() != nil {
		t.Error("a long press on Cancel left the form open")
	}

	d.open("Жильё")
	press("") // the trash has no words
	d.want(strings.Join(d.screenTexts(), " "), "Удалить запись?")
	d.tap("Нет")
	press("Дублировать")
	d.want(strings.Join(d.screenTexts(), " "), "Новая запись")
	d.tap("Отмена")

	// A busy app gets to more taps on Save before the turn of the long press comes: still one entry.
	defer func(f func(func())) { nextTurn = f }(nextTurn)
	var turns []func()
	nextTurn = func(f func()) { turns = append(turns, f) }
	d.tap("Добавить")
	d.set(d.item("Категория"), "Кафе и рестораны")
	d.set(d.item("Сумма"), "70")
	save := button("Сохранить")
	test.TapSecondary(save)
	test.TapSecondary(save)
	test.Tap(save)
	for _, f := range turns {
		f()
	}
	if n, err := d.u.store.Count(); n != 2 || err != nil {
		t.Errorf("Save pressed three times left %d entries in all, %v; want 2", n, err)
	}
}

// TestE2EEmptyMonthOffersCategories: an empty month shows its hamster asleep in the list, not in the header, and
// offers the family's most used spending categories, then presets: a tap opens a new entry in that category.
func TestE2EEmptyMonthOffersCategories(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.wantQuick("Продукты", "Кафе и рестораны", "Жильё", "Коммуналка")
	if d.u.pet.Visible() {
		t.Error("an empty month shows a hamster in the header as well as in the list")
	}
	d.tap("Жильё")
	d.form(field{"Сумма", "300"})
	d.wantRow("Жильё", "300,00 RUB")
	if d.u.empty.Visible() || !d.u.pet.Visible() {
		t.Error("the month got an entry, but its hamster still sleeps in the list")
	}

	for range 2 {
		d.add(field{"Категория", "Кофе"}, field{"Сумма", "200"})
	}
	d.tapIcon(theme.NavigateNextIcon())
	d.wantQuick("Кофе", "Жильё", "Продукты", "Кафе и рестораны")
}

// TestE2ECategoryIcons: a preset goes by its icon in either language, a category typed in by its first letter, also in
// a list row that showed the other before.
func TestE2ECategoryIcons(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.wantQuickIcon("Продукты", "basket")
	papa.add(field{"Категория", "Рыбалка"}, field{"Сумма", "900"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.wantChip("Продукты", "basket")
	papa.wantChip("Рыбалка", "Р")
	for range 2 {
		papa.u.search.SetText("Рыбалка") // moves the entry up into the row of the other
		papa.wantChip("Рыбалка", "Р")
		papa.u.search.SetText("Продукты")
		papa.wantChip("Продукты", "basket")
	}
	papa.u.search.SetText("")
	papa.tapIcon(theme.NavigateNextIcon())
	papa.wantQuickIcon("Рыбалка", "dot")

	mama := install(t, "Mom", family, "English") // the language is process-wide: from here only Mama acts
	exchange(mama, papa)
	mama.wantChip("Groceries", "basket")
	mama.wantChip("Рыбалка", "Р")
}

// TestE2EOwnIcon: an icon picked for a category typed in shows on every screen of both devices, goes along with a
// rename and gives way to the letter again. A form saved without a pick writes none: neither over one that synced in
// while it was open, nor over one that only a newer version can draw.
func TestE2EOwnIcon(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.add(field{"Категория", "Рыбалка"}, field{"Сумма", "900"})
	mama.add(field{"Категория", "рыбалка"}, field{"Сумма", "50"}) // before they sync: two categories
	exchange(mama, papa)
	papa.wantChip("Рыбалка", "Р")
	// edit opens the form of a category of Papa's own; pick outlines an icon there, "" the letter; answer closes the question.
	edit := func(category string) {
		t.Helper()
		papa.tap("Итоги")
		test.Tap(find(papa.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), category) }))
		papa.tap("Изменить")
	}
	pick := func(icon string) {
		t.Helper()
		test.Tap(papa.item("Иконка").(*fyne.Container).Objects[slices.Index(ownIcons, icon)+1].(*tapArea))
	}
	answer := func(yes bool) {
		t.Helper()
		test.Tap(find(papa.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return (b.Importance == widget.HighImportance) == yes }))
	}
	edit("Рыбалка")
	pick("cat")
	pick("fish")
	papa.tap("Сохранить")
	if o := papa.w.Canvas().Overlays().Top(); o != nil {
		t.Errorf("a new icon alone asks: %s", texts(o))
	}
	papa.wantChip("Рыбалка", "fish")
	row := find(papa.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Рыбалка") })
	if got := chipShows(row.body.(*fyne.Container).Objects[0].(*fyne.Container).Objects[1]); got != "fish" {
		t.Errorf("Totals show %q for fishing, want the fish", got)
	}
	exchange(mama, papa)
	mama.wantChip("Рыбалка", "fish")

	edit("Рыбалка")
	if err := mama.u.store.SetIcon("Рыбалка", "sailboat"); err != nil {
		t.Fatal(err)
	}
	exchange(mama, papa) // under Papa's open form
	papa.tap("Сохранить")
	papa.wantChip("Рыбалка", "sailboat")

	for _, yes := range []bool{false, true} { // a new name and icon at once
		edit("Рыбалка")
		pick("tent")
		papa.set(papa.item("Название"), "Охота")
		papa.tap("Сохранить")
		answer(yes)
		if !yes {
			papa.wantChip("Рыбалка", "sailboat")
		}
	}
	exchange(mama, papa)
	papa.wantChip("Охота", "tent")
	mama.wantChip("Охота", "tent")
	edit("Охота") // a new name alone, one that had an icon before
	papa.set(papa.item("Название"), "Рыбалка на море")
	papa.tap("Сохранить")
	answer(true)
	papa.wantChip("Рыбалка на море", "tent")

	edit("Рыбалка на море")
	pick("")
	papa.tap("Сохранить")
	exchange(mama, papa)
	papa.wantChip("Рыбалка на море", "Р")
	mama.wantChip("Рыбалка на море", "Р")

	if err := mama.u.store.SetIcon("Рыбалка на море", "from-a-newer-version"); err != nil {
		t.Fatal(err)
	}
	exchange(mama, papa)
	papa.wantChip("Рыбалка на море", "Р")
	edit("Рыбалка на море")
	papa.tap("Сохранить")
	if icons, err := papa.u.store.Icons(); err != nil || icons["Рыбалка на море"] != "from-a-newer-version" {
		t.Errorf("saving without a pick left %q, %v", icons, err)
	}
}

// TestE2EHamsterMood: the header's hamster is the month's balance: fat with a wide smile when the savings goal, a fifth of
// income by default, is reached, winking when less is saved, calm by its one coin when next to nothing, thin when spending
// outran income, asleep on an empty month. A running month goes by its forecast: the rest of it as the month before went on
// from the same day.
func TestE2EHamsterMood(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for _, date := range []string{"2025-02-05", "2025-02-20", "2025-03-05", "2025-03-06"} {
		d.fetchRates(date)
	}
	d.showMonth("2025-02")
	d.wantMood(moodSleep)
	d.add(field{"Тип", "Доход"}, field{"Дата", "2025-02-05"}, field{"Категория", "Зарплата"}, field{"Сумма", "10000"})
	d.add(field{"Дата", "2025-02-05"}, field{"Категория", "Продукты"}, field{"Сумма", "1000"})
	d.wantMood(moodPlus, "Отложено 90%")
	d.add(field{"Дата", "2025-02-20"}, field{"Категория", "Продукты"}, field{"Сумма", "7040"})
	d.wantMood(moodNorm, "Отложено 19%") // 19.6: "20%" would say that the goal is reached
	d.add(field{"Дата", "2025-02-20"}, field{"Категория", "Продукты"}, field{"Сумма", "1460"})
	d.wantMood(moodNorm, "Отложено 5%")
	if strings.Contains(d.u.moodText.String(), "к концу месяца") {
		t.Error("a past month is called a forecast")
	}

	// On March 12 March has saved 90% so far, but February spent 8 500 more after the 12th.
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2025, 3, 12, 20, 0, 0, 0, time.Local) }
	d.add(field{"Тип", "Доход"}, field{"Дата", "2025-03-05"}, field{"Категория", "Зарплата"}, field{"Сумма", "10000"})
	d.add(field{"Дата", "2025-03-05"}, field{"Категория", "Продукты"}, field{"Сумма", "1000"})
	d.showMonth("2025-03")
	d.wantMood(moodNorm, "Отложено 5%", "к концу месяца")
	d.add(field{"Дата", "2025-03-06"}, field{"Категория", "Транспорт"}, field{"Сумма", "500"})
	d.wantMood(moodCalm, "Отложено 0%", "к концу месяца")
	d.add(field{"Дата", "2025-03-06"}, field{"Категория", "Транспорт"}, field{"Сумма", "2000"})
	d.wantMood(moodMinus, "В минусе", "к концу месяца")
}

// Another program on the sync port (a second copy of the app) shows, with what still syncs, until the port is free.
func TestE2EStatusSaysPortTaken(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, err = net.Listen("tcp", taken.Addr().String())
	d.u.onListen(err)
	d.want(d.u.status.String(), "Порт 47231 недоступен, синхронизация только по адресам устройств из настроек: его заняла другая программа, закройте её")
	d.wantStatus(true, true)
	d.u.onListen(nil)
	d.wantStatus(false, false)
}

// Closing the window ends every family's background work and waits for it: the ledgers close right after.
func TestE2ECloseWaitsForBackgroundWork(t *testing.T) {
	test.NewTempApp(t)
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	started := make(chan struct{})
	var once sync.Once
	var finished atomic.Bool
	upkeep = func(ctx context.Context, _ *ledger.Store, _ *ledger.Nudge, _ func(), _, _ func(error)) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond) // a daily backup being finished
		finished.Store(true)
	}
	d := install(t, "Папа", family, "Русский")
	<-started
	d.w.Close()
	if !finished.Load() {
		t.Fatal("the window closed while a family's upkeep still ran")
	}
}

// shownWindow notes, each time it is shown, whether it had content by then.
type shownWindow struct {
	fyne.Window
	shown []bool
}

func (w *shownWindow) Show() {
	w.shown = append(w.shown, w.Content() != nil)
	w.Window.Show()
}

// Until Fyne's event loop runs, fyne.Do on Android calls its function at once, on the goroutine that asked: background
// work that starts earlier reaches widgets not built yet. Android also starts a running app again each time it
// re-creates the screen, as after Back, and that must not sync every family twice.
func TestE2EBackgroundWorkStartsOnceWithTheEventLoop(t *testing.T) {
	a := test.NewTempApp(t)
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	defer func(f func(*ledger.LAN, context.Context)) { runSync = f }(runSync)
	var upkeeps, syncs atomic.Int32
	upkeep = func(context.Context, *ledger.Store, *ledger.Nudge, func(), func(error), func(error)) { upkeeps.Add(1) }
	runSync = func(*ledger.LAN, context.Context) { syncs.Add(1) }
	home, err := ledger.OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()
	defer signal.Reset(os.Interrupt, syscall.SIGTERM) // Show takes them; Ctrl+C must still end the tests
	if _, _, err := home.Add(family); err != nil {
		t.Fatal(err)
	}
	for starts, want := range []int32{0, 1, 1} {
		upkeeps.Store(0)
		syncs.Store(0)
		w := &shownWindow{Window: test.NewWindow(nil)}
		stop := Show(w, home)
		for range starts {
			if f := a.Lifecycle().(interface{ OnStarted() func() }).OnStarted(); f != nil {
				f()
			}
		}
		stop() // waits for all that started
		if u, s := upkeeps.Load(), syncs.Load(); u != want || s != want {
			t.Errorf("event loop started %d times: %d upkeeps and %d syncs of the one family, want %d of each", starts, u, s, want)
		}
		if !slices.Equal(w.shown, slices.Repeat([]bool{true}, int(want))) {
			t.Errorf("event loop started %d times: window shown with content %v, want %d times true", starts, w.shown, want)
		}
	}
}

// Told to quit by a signal, as at the end of a session in Linux, the app ends its syncs while Fyne's event loop still runs,
// as it does when its window is closed. Fyne's own handler would end the loop first, so it must not hear the signal.
func TestE2ESignalQuits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send itself a signal there")
	}
	a := test.NewTempApp(t)
	defer func(f func(*ledger.LAN, context.Context)) { runSync = f }(runSync)
	ended := make(chan struct{})
	runSync = func(_ *ledger.LAN, ctx context.Context) { <-ctx.Done(); close(ended) }
	home, err := ledger.OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()
	if _, _, err := home.Add(family); err != nil {
		t.Fatal(err)
	}
	fynes := make(chan os.Signal, 1) // in place of Fyne's handler, which the test driver has none of
	signal.Notify(fynes, os.Interrupt, syscall.SIGTERM)
	defer signal.Reset(os.Interrupt, syscall.SIGTERM)
	defer Show(test.NewWindow(nil), home)()
	a.Lifecycle().(interface{ OnStarted() func() }).OnStarted()()

	me, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := me.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the signal did not end the sync")
	}
	select {
	case <-fynes:
		t.Error("Fyne's handler heard the signal too")
	default:
	}
}

// A saved entry leaves for the family at once: a phone is put away seconds after. Back on the screen, the app catches up
// with what it slept through: the family's entries and, away for long, the backup of the day.
func TestE2EPhoneSyncsOnSaveAndOnReturn(t *testing.T) {
	a := test.NewTempApp(t)
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	defer func(f func(*ledger.LAN)) { syncNow = f }(syncNow)
	papa := install(t, "Папа", family, "Русский")
	upkeep = func(ctx context.Context, s *ledger.Store, now *ledger.Nudge, _ func(), _, _ func(error)) {
		realUpkeep(ctx, s, now, func() {}, func(error) {}, func(error) {}) // off the widgets: here fyne.Do stays on its goroutine
	}
	phone := install(t, "Мама", family, "Русский")
	asleep := false
	syncNow = func(l *ledger.LAN) {
		if l == phone.u.lan {
			exchange(phone, papa)
		} else if !asleep {
			exchange(papa, phone)
		}
	}

	phone.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.wantRow("Продукты", "Мама", "1 500,00 RUB")
	papa.delete("Продукты")
	phone.wantNoRow("Продукты")

	asleep = true
	papa.add(field{"Категория", "Транспорт"}, field{"Сумма", "300"})
	phone.wantNoRow("Транспорт")
	returnToScreen(a)
	phone.wantRow("Транспорт", "300,00 RUB")
	if bs, err := phone.u.store.Backups(t.Context()); err != nil || len(bs) > 0 {
		t.Fatalf("backups %v, %v: a glance away must not start the hourly work", bs, err)
	}
	phone.u.woke = phone.u.woke.Add(-time.Hour)
	returnToScreen(a)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if bs, err := phone.u.store.Backups(t.Context()); err == nil && len(bs) == 1 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("backups %v, %v; want today's", bs, err)
		}
	}
}

// returnToScreen does what Fyne does when a brings its window back from the background, for the device installed last.
func returnToScreen(a fyne.App) {
	a.Lifecycle().(interface{ OnEnteredForeground() func() }).OnEnteredForeground()()
}

// Back on the screen after a journey or a night, the app goes by the day and month it is there and then: a phone's app
// runs for weeks, and a new entry must not get the date of the place and day it started in.
func TestE2EPhoneReturnsOnAnotherDay(t *testing.T) {
	a := test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	defer func(f func(), zone *time.Location) { ledger.RereadZone, time.Local = f, zone }(ledger.RereadZone, time.Local)
	phone := install(t, "Мама", family, "Русский")

	// One of the world's two ends always has another date.
	home := time.Now().Format(time.DateOnly)
	ledger.RereadZone = func() {
		phone.u.bg.Wait() // the race detector: rates are fetched by the date in time.Local
		for _, hours := range []int{14, -12} {
			if zone := time.FixedZone("", hours*3600); time.Now().In(zone).Format(time.DateOnly) != home {
				time.Local = zone
			}
		}
	}
	returnToScreen(a)
	phone.add(field{"Категория", "Кафе и рестораны"}, field{"Сумма", "200"})
	es, err := phone.u.store.Entries()
	i := slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Category == "Кафе и рестораны" })
	if err != nil || i < 0 || es[i].Date != time.Now().Format(time.DateOnly) || es[i].Date == home {
		t.Fatalf("entries %v, %v: want the new one on the day it is here, not %s", es, err, home)
	}

	// The month turned while the phone lay there.
	next := monthOf(time.Now()).AddDate(0, 1, 0)
	now = func() time.Time { return next }
	returnToScreen(a)
	phone.want(phone.u.title.Text, tr(monthNames[next.Month()-1]))
	// Not under a person who looks at another one.
	phone.tapIcon(theme.NavigateBackIcon())
	looked := phone.u.title.Text
	next = next.AddDate(0, 1, 0)
	returnToScreen(a)
	phone.want(phone.u.title.Text, looked)
}

// TestE2ENewDayWithSync: the window stays open and in focus across midnight into December. A sync reloads it on
// December 1, and the person adds an entry: the screen is on December and the entry is dated today, not the 1st of
// November.
func TestE2ENewDayWithSync(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 11, 30, 23, 59, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")
	d.want(d.u.title.Text, monthTitle(time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)))

	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	now = func() time.Time { return day }
	d.u.node.OnChange() // a sync after midnight, the window never left
	d.want(d.u.title.Text, monthTitle(day))
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "500"})
	es, err := d.u.store.Entries()
	i := slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Category == "Продукты" })
	if err != nil || i < 0 || es[i].Date != "2026-12-01" {
		t.Fatalf("entries %v, %v: want the new one dated 2026-12-01", es, err)
	}
	d.want(d.u.title.Text, monthTitle(day))
	d.wantRow("Продукты", "500,00 RUB", tr("Сегодня"))
}

// TestE2EAddAfterMidnight: no sync and no return to the window; tapping Add alone after midnight opens a form dated
// today and puts December behind it.
func TestE2EAddAfterMidnight(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 11, 30, 23, 59, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")

	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	now = func() time.Time { return day }
	d.tap(tr("Добавить"))
	d.want(d.u.title.Text, monthTitle(day))
	if got := d.item("Дата").(*dateField).date; got != "2026-12-01" {
		t.Errorf("the form is dated %s, want 2026-12-01", got)
	}
	d.form(field{"Категория", "Продукты"}, field{"Сумма", "500"})
	es, err := d.u.store.Entries()
	i := slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Category == "Продукты" })
	if err != nil || i < 0 || es[i].Date != "2026-12-01" {
		t.Fatalf("entries %v, %v: want the new one dated 2026-12-01", es, err)
	}
	d.wantRow("Продукты", "500,00 RUB", tr("Сегодня"))
}

// TestE2ENewDayKeepsChosenMonth: a month picked by hand stays, on screen and in the form's date, whether picked before
// midnight or right after it, when the month just over is no longer the current one.
func TestE2ENewDayKeepsChosenMonth(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 11, 30, 23, 59, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")
	d.showMonth("2026-10")
	now = func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local) }
	d.u.node.OnChange()
	d.want(d.u.title.Text, "Октябрь 2026")
	d.tap("Добавить")
	if got := d.item("Дата").(*dateField).date; got != "2026-10-01" {
		t.Errorf("the form is dated %s, want 2026-10-01", got)
	}
	d.tap("Отмена")

	d.showMonth("2026-11")
	now = func() time.Time { return time.Date(2027, 1, 1, 0, 1, 0, 0, time.Local) }
	d.tapIcon(theme.NavigateNextIcon())
	d.want(d.u.title.Text, "Декабрь 2026")
}

// TestE2ENewDaySyncThenWakeNudgesUpkeep: a sync reloads the window on the new day first; returning to the window then
// still starts today's overdue work (a backup), since wake has not run on this day yet.
func TestE2ENewDaySyncThenWakeNudgesUpkeep(t *testing.T) {
	a := test.NewTempApp(t)
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 11, 30, 23, 55, 0, 0, time.Local) }
	upkeep = func(ctx context.Context, s *ledger.Store, n *ledger.Nudge, _ func(), _, _ func(error)) {
		realUpkeep(ctx, s, n, func() {}, func(error) {}, func(error) {})
	}
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "500"})

	now = func() time.Time { return time.Date(2026, 12, 1, 0, 1, 0, 0, time.Local) }
	d.u.node.OnChange() // reload first, under ten minutes after the last wake
	d.want(d.u.title.Text, "Декабрь 2026")
	returnToScreen(a)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if bs, err := d.u.store.Backups(t.Context()); err == nil && len(bs) == 1 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("backups %v, %v after waking on the new day; want today's", bs, err)
		}
	}
}

// A day without a backup shows in the dock until there is one: found out at a restore, it is too late. So do
// monthly entries that could not be added.
func TestE2EStatusSaysUpkeepFailed(t *testing.T) {
	test.NewTempApp(t)
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	d.u.bg.Wait()
	// start restarts the app and waits for one try of its upkeep, which begins once the window is built.
	start := func(try upkeepFunc) {
		built := make(chan struct{})
		upkeep = func(ctx context.Context, s *ledger.Store, now *ledger.Nudge, changed func(), backup, monthly func(error)) {
			<-built
			once, stop := context.WithCancel(ctx)
			stop()
			try(once, s, now, changed, backup, monthly)
		}
		d.restart()
		close(built)
		d.u.bg.Wait()
	}

	folders, err := filepath.Glob(filepath.Join(d.dir, "ledgers", "*"))
	if err != nil || len(folders) != 1 {
		t.Fatal(folders, err)
	}
	backups := filepath.Join(folders[0], "backups")
	if err := os.WriteFile(backups, nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	start(realUpkeep)
	d.want(d.u.status.String(), "Сегодняшняя копия записей семьи «Без названия 3A3W» не сохранена, повторю в течение часа: ")
	if s := d.u.status.String(); strings.Contains(s, d.dir) {
		t.Errorf("the dock spells out a path: %s", s)
	}
	d.wantStatus(true, true)

	if err := os.Remove(backups); err != nil {
		t.Fatal(err)
	}
	start(realUpkeep)
	d.wantStatus(false, false)
	if bs, err := d.u.store.Backups(t.Context()); err != nil || len(bs) != 1 {
		t.Fatalf("backups %v, %v; want today's", bs, err)
	}

	start(func(_ context.Context, _ *ledger.Store, _ *ledger.Nudge, _ func(), _, monthly func(error)) {
		monthly(errors.New("disk full"))
	})
	d.want(d.u.status.String(), "Ежемесячные записи семьи «Без названия 3A3W» не добавлены, повторю в течение часа: disk full")
	d.wantStatus(true, true)

	// A new monthly entry adds the months itself, so the alarm ends with it, not at the next hourly try.
	d.tap(tr("Добавить"))
	d.tick(true)
	d.form(field{"Категория", "Аренда"}, field{"Сумма", "50000"})
	d.wantStatus(false, false)
}

// TestE2EDamagedFamilyDevice: one family's database is damaged. The app opens on the other, and the dock says why one is
// missing, start after start. Added again by its code, the family comes from its other devices, into a folder of its own.
func TestE2EDamagedFamilyDevice(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	exchange(papa, mama)
	folders := func() []string {
		dirs, err := filepath.Glob(filepath.Join(papa.dir, "ledgers", "*"))
		if err != nil {
			t.Fatal(err)
		}
		return dirs
	}
	db := filepath.Join(folders()[0], "greedster.db")
	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	papa.pickFamily("Без названия 3A3W") // on screen last
	papa.wantRow("Продукты", "1 500,00 RUB")
	if err := os.WriteFile(db, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}

	said := "Одна из семей не открылась, её файлы остались на месте: файл повреждён"
	papa.restart()
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("a dialog over the family that opened: %s", texts(top))
	}
	papa.wantRow("Аптека", "300,00 RUB")
	papa.want(papa.u.status.String(), said)
	papa.wantStatus(true, true)

	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way(family)
	papa.tap("Добавить")
	papa.wantNoRow("Аптека")
	exchange(papa, mama)
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.want(papa.u.status.String(), said)
	papa.restart()
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.want(papa.u.status.String(), said)
	if raw, err := os.ReadFile(db); err != nil || string(raw) != "garbage" || len(folders()) != 3 {
		t.Errorf("the damaged file holds %q (%v), %d folders, want it untouched beside two others", raw, err, len(folders()))
	}
}

// damage writes garbage over the database of the family named name, which the app then finds at its next start, and
// returns the family's folder.
func (d *device) damage(name string) string {
	d.t.Helper()
	i := slices.IndexFunc(d.u.home.Ledgers, func(s *ledger.Store) bool { return familyName(s) == name })
	if i < 0 {
		d.t.Fatalf("no family %q", name)
	}
	if err := d.u.home.SetOpened(d.u.home.Ledgers[i]); err != nil { // which names its folder
		d.t.Fatal(err)
	}
	id, err := d.u.home.Get("open")
	folder := filepath.Join(d.dir, "ledgers", id)
	if err := errors.Join(err, os.WriteFile(filepath.Join(folder, "greedster.db"), []byte("garbage"), 0o600)); err != nil {
		d.t.Fatal(err)
	}
	return folder
}

// askBack taps "Bring back" beside the damaged family name.
func (d *device) askBack(name string) {
	d.t.Helper()
	row := find(d.screen(), func(c *fyne.Container) bool {
		if len(c.Objects) == 0 {
			return false
		}
		r, ok := c.Objects[0].(*widget.RichText)
		return ok && len(r.Segments) > 0 && r.Segments[0].Textual() == name
	})
	if row == nil {
		d.t.Fatalf("no damaged family %q to bring back: %s", name, texts(d.screen()))
	}
	test.Tap(find(row, func(b *widget.Button) bool { return b.Text == "Вернуть" }))
}

// bringBackDamaged brings the damaged family name back, wanting the question to name today's backup.
func (d *device) bringBackDamaged(name string) {
	d.t.Helper()
	d.askBack(name)
	d.want(texts(d.screen()), "Вернуть семью?", "Записи семьи «"+name+"» вернутся из копии от "+dayYear(time.Now()), "вместе с теми, что ещё читаются в повреждённом файле", "придут с других устройств семьи")
	d.tap("Вернуть")
	d.u.parsing.Wait()
}

// TestE2EDamagedFamilyBackDevice: one of two families is damaged. The dock says where to bring it back, "All families"
// lists it under its name, and from its backup it is on screen again, syncing once its code is typed in.
func TestE2EDamagedFamilyBackDevice(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.familySettings()
	papa.form(field{"Название семьи", "Ивановы"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.add(field{"Категория", "Такси"}, field{"Сумма", "400"})
	if err := papa.u.store.Backup(); err != nil { // what the app does once a day
		t.Fatal(err)
	}
	papa.add(field{"Категория", "Кафе"}, field{"Сумма", "300"}) // after the backup, and synced
	exchange(papa, mama)
	mama.delete("Такси")
	exchange(papa, mama)
	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	folder := papa.damage("Ивановы")

	papa.restart()
	papa.wantRow("Аптека", "300,00 RUB")
	papa.want(papa.u.status.String(), "Семья «Ивановы» не открылась: файл повреждён", "Вернуть её из копии можно в настройках, «Все семьи»")
	papa.wantStatus(true, true)
	papa.allFamilies()
	papa.want(texts(papa.screen()), "Ивановы", "Файл повреждён", "копия от "+dayYear(time.Now()))
	papa.bringBackDamaged("Ивановы")

	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.wantRow("Такси", "400,00 RUB")
	papa.wantNoRow("Кафе")
	papa.wantNoRow("Аптека")
	if s := papa.u.status.String(); strings.Contains(s, "не открылась") || !strings.Contains(s, "Синхронизация не настроена") {
		t.Errorf("the dock says %q of a family that is back without its code", s)
	}
	if set, err := filepath.Glob(filepath.Join(folder, "damaged-*.db")); err != nil || len(set) != 1 {
		t.Errorf("set aside %q (%v), want the damaged file", set, err)
	}
	papa.allFamilies()
	if s := texts(papa.screen()); strings.Contains(s, "повреждён") {
		t.Errorf("the list still calls a family damaged: %s", s)
	}

	papa.familySettings()
	papa.form(field{"Код семьи", family})
	papa.tap("Записи")
	exchange(papa, mama)
	exchange(mama, papa)
	papa.restart()
	papa.pickFamily("Ивановы")
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "1 500,00 RUB")
		d.wantRow("Кафе", "300,00 RUB")
		d.wantNoRow("Такси")
		d.wantEntries(2)
	}
}

// TestE2EDamagedOnlyFamilyBackDevice: the only family is damaged. The window says so and offers its backup; from it the app
// goes on into the family without a restart, asks for the code, and syncs.
func TestE2EDamagedOnlyFamilyBackDevice(t *testing.T) {
	fyne.SetCurrentApp(&packagedApp{App: test.NewTempApp(t), version: "0.4.0"})
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.familySettings()
	papa.form(field{"Название семьи", "Ивановы"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	papa.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	exchange(papa, mama)
	papa.damage("Ивановы")

	papa.restart()
	papa.want(texts(papa.screen()), "Не удалось открыть базу: файл повреждён", "Версия 0.4.0", "Ивановы", "копия от "+dayYear(time.Now()))
	if got := texts(papa.screen()); strings.Contains(got, "database") {
		t.Errorf("the window adds SQLite's own words: %s", got)
	}
	papa.key(fyne.KeyEscape) // nothing to close
	papa.u.woke, papa.u.day = time.Time{}, time.Time{}
	papa.u.wake() // a phone comes back to the app days later
	papa.askBack("Ивановы")
	papa.key(fyne.KeyEscape)
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("Escape left the question open: %s", texts(top))
	}
	papa.bringBackDamaged("Ивановы")

	if got := papa.value("Пользователь"); got != "Папа" {
		t.Errorf("the first-run settings sign as %q, want the name in the backup", got)
	}
	papa.set(papa.item("Код семьи"), family)
	papa.tap("Начать")
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("a dialog over the family: %s", texts(top))
	}
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.wantNoRow("Кафе")
	exchange(papa, mama)
	exchange(mama, papa)
	papa.restart()
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "1 500,00 RUB")
		d.wantRow("Кафе", "300,00 RUB")
		d.wantEntries(2)
	}
}

// TestE2EDamagedAllFamiliesBackDevice: with both families damaged, the code typed after the first is back may be either's.
// The app asks, and does not open a new family beside the entries.
func TestE2EDamagedAllFamiliesBackDevice(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.familySettings()
	papa.form(field{"Название семьи", "Ивановы"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	ours := papa.u.store
	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	if err := errors.Join(ours.Backup(), papa.u.store.Backup()); err != nil {
		t.Fatal(err)
	}
	papa.damage("Ивановы")
	papa.damage("Бабушка")

	papa.restart()
	papa.want(texts(papa.screen()), "Ивановы", "Бабушка")
	papa.bringBackDamaged("Ивановы")
	papa.set(papa.item("Код семьи"), family)
	papa.tap("Начать")
	papa.tap("Та же семья — записи остаются")
	papa.wantRow("Продукты", "1 500,00 RUB")
	papa.want(papa.u.status.String(), "Семья «Бабушка» не открылась")
	exchange(papa, mama)
	mama.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.allFamilies()
	papa.bringBackDamaged("Бабушка")
	papa.wantRow("Аптека", "300,00 RUB")
	if n := len(papa.u.home.Ledgers); n != 2 {
		t.Errorf("%d families on the device, want the two it had", n)
	}
}

// TestE2EDamagedInsideDevice: the only family's database opens, but one page inside it is damaged. The window offers its
// backup as for one that does not open, and the family from it syncs with its other device.
func TestE2EDamagedInsideDevice(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.familySettings()
	papa.form(field{"Название семьи", "Ивановы"})
	var past []ledger.Entry
	base32 := strings.NewReplacer("0", "A", "1", "B", "8", "C", "9", "D") // what an ID is made of
	for i := range 500 {                                                  // a database of many pages, whose damage no start would run into
		past = append(past, ledger.Entry{ID: base32.Replace(fmt.Sprintf("BANK%022d", i)), Kind: ledger.Expense, Date: "2024-05-05", Category: "Продукты", Amount: 100, Currency: "RUB"})
	}
	if n, err := papa.u.store.Import(past); err != nil || n != len(past) {
		t.Fatalf("%d past entries: %v", n, err)
	}
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	papa.add(field{"Категория", "Кафе"}, field{"Сумма", "300"}) // after the backup, and synced
	exchange(papa, mama)

	if err := papa.u.home.SetOpened(papa.u.store); err != nil { // which names its folder
		t.Fatal(err)
	}
	id, err := papa.u.home.Get("open")
	db := filepath.Join(papa.dir, "ledgers", id, "greedster.db")
	raw, rerr := os.ReadFile(db)
	if err := errors.Join(err, rerr); err != nil {
		t.Fatal(err)
	}
	const page = 4096
	copy(raw[len(raw)/page/2*page:], strings.Repeat("\xab", page))
	if err := os.WriteFile(db, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	papa.restart()
	papa.want(texts(papa.screen()), "Не удалось открыть базу: файл повреждён", "Ивановы", "копия от "+dayYear(time.Now()))
	papa.bringBackDamaged("Ивановы")
	papa.set(papa.item("Код семьи"), family)
	papa.tap("Начать")
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.wantRow("Кафе", "300,00 RUB") // read from the damaged file, before any sync
	papa.add(field{"Категория", "Такси"}, field{"Сумма", "400"})
	exchange(papa, mama)
	exchange(mama, papa)
	papa.restart()
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "1 500,00 RUB")
		d.wantRow("Кафе", "300,00 RUB")
		d.wantRow("Такси", "400,00 RUB")
		if n, err := d.u.store.Count(); err != nil || n != len(past)+3 {
			t.Errorf("%d entries (%v), want the past ones and three", n, err)
		}
	}
}

// TestE2EDamagedNoBackupDevice: a damaged family is not offered back without a whole backup, nor one out of reach with it.
func TestE2EDamagedNoBackupDevice(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	folder := papa.damage(familyName(papa.u.store))
	backups, err := filepath.Glob(filepath.Join(folder, "backups", "*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups %q, %v", backups, err)
	}
	if err := os.WriteFile(backups[0], []byte("garbage too"), 0o600); err != nil {
		t.Fatal(err)
	}
	papa.restart()
	if s := texts(papa.screen()); !strings.Contains(s, "файл повреждён") || strings.Contains(s, "Вернуть") {
		t.Errorf("with no whole backup the window shows %s", s)
	}
}

// A device address typed in that has no Greedster running answers in the dock's words, not the system's.
func TestE2ETypedDeviceNotRunning(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	papa.syncPage()
	papa.form(field{tr("Адреса устройств"), addr})
	if got := papa.u.home.Peers(); !slices.Equal(got, []string{addr}) {
		t.Errorf("peers %q, want %q", got, addr)
	}
	peer, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	papa.u.lan.OnSync(peer, papa.u.lan.SyncWith(t.Context(), addr))
	msg := papa.u.status.String()
	papa.want(msg, "Нет связи с "+peer+": Greedster на нём не запущен")
	if strings.Contains(msg, "refused") || strings.Contains(msg, "http://") {
		t.Errorf("the dock shows raw system text: %q", msg)
	}
}

// TestE2ETypedDeviceCorrected: with a mistyped address corrected, the dock forgets its complaint at once, and the
// device looks for the corrected one without waiting for its turn.
func TestE2ETypedDeviceCorrected(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func(*ledger.LAN)) { syncNow = f }(syncNow)
	var asked []string
	syncNow = func(l *ledger.LAN) { asked = l.Peers() }
	papa := install(t, "Папа", family, "Русский")
	papa.syncPage()
	papa.form(field{tr("Адреса устройств"), "ROMA-LPATOP"})
	papa.u.lan.OnSync("ROMA-LPATOP", &net.DNSError{Err: "no such host", Name: "ROMA-LPATOP", IsNotFound: true})
	papa.want(papa.u.status.String(), "Нет связи с ROMA-LPATOP")
	papa.wantStatus(true, true)

	papa.syncPage()
	papa.form(field{tr("Адреса устройств"), "ROMA-LAPTOP"})
	papa.wantStatus(false, false)
	if want := []string{"ROMA-LAPTOP"}; !slices.Equal(asked, want) {
		t.Errorf("synced at once with %q, want %q", asked, want)
	}
}

// The status keeps a line per device, so a sync with one never hides a device on another version of the app,
// and it names the family's devices not heard from for a week or more: none of it may drift apart unseen.
func TestE2EStatusSaysWhoIsOutOfReach(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	exchange(papa, mama)
	newer := httptest.NewServer(http.NotFoundHandler()) // a newer app has no /v4/sync
	t.Cleanup(newer.Close)
	papa.u.lan.OnSync("192.168.1.7", papa.u.lan.SyncWith(t.Context(), newer.Listener.Addr().String()))
	papa.want(papa.u.status.String(), "Синхронизировано с 127.0.0.1", "На устройстве 192.168.1.7 другая версия Greedster")

	// News of Son's phone, last synced 12 days ago, and of an old phone given up 200 days ago reach Papa through Mama.
	day := func(n int) string { return time.Now().AddDate(0, 0, -n).Format(time.DateOnly) }
	var cells []ledger.Cell
	for id, d := range map[string][2]string{"SON": {"Сын", day(12)}, "OLD": {"Старый телефон", day(200)}} {
		cells = append(cells, ledger.Cell{Entity: "device/" + id, Field: "name", Value: d[0], TS: 1, Device: id},
			ledger.Cell{Entity: "device/" + id, Field: "seen", Value: d[1], TS: 1, Device: id})
	}
	if _, err := mama.u.store.Merge(cells); err != nil {
		t.Fatal(err)
	}
	exchange(papa, mama)
	papa.want(papa.u.status.String(), "Давно не было синхронизации: Сын — 12 дн. назад")
	for _, quiet := range []string{"Старый телефон", "Мама —", "Папа —"} {
		if s := papa.u.status.String(); strings.Contains(s, quiet) {
			t.Errorf("status names %q: %s", quiet, s)
		}
	}
}

// TestE2EClockOnceFarAhead: a clock once set far ahead left the family's timestamps months past every clock, with none
// between. A new device, and one that missed that day, get every entry in one sync, and the dock has nothing to say of it.
func TestE2EClockOnceFarAhead(t *testing.T) {
	test.NewTempApp(t)
	papa, son := install(t, "Папа", family, "Русский"), install(t, "Сын", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	exchange(son, papa)
	start := time.Now()
	for _, days := range []int{29, 58, 87} { // the mark of a third device, each in place of the one before
		c := ledger.Cell{Entity: "device/OLD", Field: "seen", Value: start.Format(time.DateOnly), TS: start.AddDate(0, 0, days).UnixMilli(), Device: "OLD"}
		if n, err := papa.u.store.Merge([]ledger.Cell{c}); n != 1 || err != nil {
			t.Fatalf("%d days ahead: %d, %v", days, n, err)
		}
	}
	papa.add(field{"Категория", "Транспорт"}, field{"Сумма", "300"})

	mama := install(t, "Мама", family, "Русский")
	exchange(mama, papa) // the new device asks
	exchange(papa, son)  // the one that missed the day answers
	for _, d := range []*device{mama, son} {
		d.wantRow("Продукты", "Папа", "1 500,00 RUB")
		d.wantRow("Транспорт", "Папа", "300,00 RUB")
		d.u.sync.brought = d.u.sync.brought.Add(-freshFor) // the word that the sync brought news is over
		d.u.showStatus()
		d.wantStatus(false, false)
	}
}

// TestE2EFamilyByQR: a phone joins a family by the QR code another device shows, and passes by any other QR code in view.
// Without the camera it says what to do, and the code can still be typed.
func TestE2EFamilyByQR(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", "", "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	code := papa.code()
	papa.familySettings()
	papa.wantQR(code)

	var read func(string) bool
	var failed func()
	defer func() { Scan = nil }()
	Scan = func(_ func(int) string, r func(string) bool, entry func(ledger.Entry), f func()) {
		if read, failed = r, f; entry != nil {
			t.Error("the scanner reads print in search of a family code")
		}
	}
	mama := newDevice(t)
	mama.launch()
	mama.set(mama.item(tr("Язык")), "Русский")
	mama.set(mama.item(tr("Пользователь")), "Мама")
	mama.pill(tr("Войти по коду"))
	mama.tap("QR")
	failed()
	mama.want(strings.Join(mama.screenTexts(), " "), tr("Камера недоступна. Разрешите её для Greedster в настройках телефона или введите код семьи вручную"))
	mama.tap(fynelang.L("OK"))

	mama.tap("QR")
	if read("https://example.com/menu") || mama.value(tr("Код семьи")) != "" {
		t.Error("took a QR code that is no family's")
	}
	if !read(strings.ReplaceAll(code, "-", "")) || mama.value(tr("Код семьи")) != code {
		t.Fatalf("read the family's QR code as %q, want %q", mama.value(tr("Код семьи")), code)
	}
	mama.tap(tr("Начать"))
	exchange(mama, papa)
	mama.wantRow("Продукты", "Папа")

	// Papa changes the family's code. Mama reads the new one over the old, and it is in sight: hidden, both look the same.
	papa.familySettings()
	papa.submit(field{"Код семьи", ""})
	papa.tap("Та же семья — записи остаются")
	fresh := papa.code()
	papa.add(field{"Категория", "Транспорт"}, field{"Сумма", "300"})
	mama.familySettings()
	mama.tapIcon(theme.MediaPhotoIcon())
	read(strings.ReplaceAll(fresh, "-", ""))
	mama.want(strings.Join(mama.screenTexts(), " "), fresh[:9]) // the rest is on other lines
	mama.wantQR(fresh)
	mama.tapIcon(theme.ContentCopyIcon())
	if got := fyne.CurrentApp().Clipboard().Content(); got != fresh {
		t.Errorf("copied %q, not the code in the field", got)
	}
	mama.submit()
	mama.tap("Та же семья — записи остаются")
	exchange(mama, papa)
	mama.wantRow("Транспорт", "Папа")
}

// TestE2EReceipt: the camera fills a new entry in from a receipt, by its QR code or, with a hint to check it, by its print.
// What the receipt does not tell stays as it was.
func TestE2EReceipt(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local) }
	const hint = "С чека. Проверьте сумму, валюту и дату"
	d := install(t, "Папа", family, "Русский")
	d.tap("Добавить")
	if b := find(d.screen(), func(b *widget.Button) bool { return b.Icon == theme.MediaPhotoIcon() }); b != nil {
		t.Error("the form offers a camera the device does not have")
	}
	d.tap("Отмена")

	var tell func(tries int) string
	var read func(string) bool
	var printed func(ledger.Entry)
	var failed func()
	defer func() { Scan = nil }()
	Scan = func(h func(int) string, r func(string) bool, p func(ledger.Entry), f func()) {
		tell, read, printed, failed = h, r, p, f
	}
	filled := func(amount, currency, date string, check bool) {
		t.Helper()
		if a, c, day := d.value("Сумма"), d.value("Валюта"), d.item("Дата").(*dateField).date; a != amount || c != currency || day != date {
			t.Errorf("the form has %s %s on %s, want %s %s on %s", a, c, day, amount, currency, date)
		}
		if shown := slices.Contains(d.screenTexts(), hint); shown != check {
			t.Errorf("the hint to check the sum shows: %t, want %t", shown, check)
		}
	}

	d.tap("Добавить")
	d.set(d.item("Дата"), "2026-12-19")
	d.set(d.item("Категория"), "Кафе")
	d.set(d.item("Валюта"), "USD")
	d.set(d.item("Заметка"), "с бабушкой")
	d.tap("Сканировать чек")
	failed()
	d.want(strings.Join(d.screenTexts(), " "), "Камера недоступна. Разрешите её для Greedster в настройках телефона или введите сумму вручную")
	d.tap(fynelang.L("OK"))

	d.tap("Сканировать чек")
	for tries, want := range map[int]string{0: "Наведите камеру", 1: "Не двигайте телефон", 5: "Не двигайте телефон", 6: "Поднесите камеру ближе", 20: "Поднесите камеру ближе"} {
		if got := tell(tries); !strings.Contains(got, want) {
			t.Errorf("after %d tries the scanner says %q, want %q", tries, got, want)
		}
	}
	if read("https://example.com/menu") {
		t.Error("took a QR code that is no receipt's")
	}
	filled("", "USD", "2026-12-19", false)
	printed(ledger.Entry{Kind: ledger.Expense, Amount: 8430})
	filled("84,30", "USD", "2026-12-19", true)
	d.set(d.item("Сумма"), "85")
	filled("85", "USD", "2026-12-19", false)

	printed = nil
	test.TapSecondary(find(d.screen(), func(b *formButton) bool { return b.Text == "Сканировать чек" }))
	if printed == nil {
		t.Fatal("a slow finger on the button does not open the camera")
	}
	printed(ledger.Entry{Kind: ledger.Income, Date: "2026-12-17", Amount: 8430, Currency: "THB"})
	filled("84,30", "THB", "2026-12-17", true)
	if k := d.item("Тип").(*kindToggle).Selected; k != "Доход" {
		t.Errorf("goods returned by print are %s", k)
	}

	// By a QR code all is exact, so nothing is left to check.
	d.tap("Сканировать чек")
	const code = "t=20261218T1830&s=1234.50&fn=9960440300000000&i=12345&fp=1234567890&n="
	if !read(code + "2") {
		t.Fatal("the QR code of a receipt is not taken")
	}
	filled("1 234,50", "RUB", "2026-12-18", false)
	if k := d.item("Категория").(*categoryField).kind; d.item("Тип").(*kindToggle).Selected != "Доход" || k != ledger.Income {
		t.Errorf("goods returned are %s, with categories of %s", d.item("Тип").(*kindToggle).Selected, k)
	}
	d.tap("Сканировать чек")
	read(code + "1")
	d.form()
	d.wantRow("Кафе", "Папа", "с бабушкой", "1 234,50 RUB")
	if got := d.u.shown[0]; got.Date != "2026-12-18" || got.Kind != ledger.Expense {
		t.Errorf("saved %+v", got)
	}

	d.open("Кафе")
	if b := find(d.screen(), func(b *widget.Button) bool { return b.Icon == theme.MediaPhotoIcon() }); b != nil {
		t.Error("the camera would write over an entry already saved")
	}
	d.tap("Отмена")
	d.tap("Настройки")
	d.tap("Как пользоваться")
	d.want(texts(d.u.view), "Записать по чеку")
}

// TestE2EFamilyByCode: the first device starts a family, the next joins by its code copied from settings.
// A mistyped code cannot be saved. A new code shuts out devices that still hold the old one until they get it.
func TestE2EFamilyByCode(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", "", "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.familySettings()
	code := papa.value("Код семьи")
	if shown := strings.Join(papa.screenTexts(), " "); strings.Contains(shown, code[:9]) {
		t.Fatal("settings show the family code before the eye is tapped")
	}
	papa.tapIcon(theme.VisibilityIcon())
	if shown := strings.Join(papa.screenTexts(), " "); !strings.Contains(shown, code[:9]) {
		t.Fatalf("the eye does not show the code: %q", shown)
	}
	// The code leaves the clipboard a minute later, unless something else was copied over it.
	var minuteLater []func()
	defer func(f func(time.Duration, func())) { later = f }(later)
	later = func(_ time.Duration, f func()) { minuteLater = append(minuteLater, f) }
	clip := fyne.CurrentApp().Clipboard()
	papa.tapIcon(theme.ContentCopyIcon())
	if got := clip.Content(); got != code || len(code) != 69 {
		t.Fatalf("copied %q; settings show %q", got, code)
	}
	minuteLater[0]()
	if clip.Content() != "" {
		t.Error("the family code stays in the clipboard")
	}
	papa.tapIcon(theme.ContentCopyIcon())
	clip.SetContent("список покупок")
	minuteLater[1]()
	if got := clip.Content(); got != "список покупок" {
		t.Errorf("clipboard %q: the app wiped what was copied after the code", got)
	}
	papa.tap("Отмена")

	mama := newDevice(t)
	mama.launch() // in the system language until she picks one
	mama.set(mama.item(tr("Пользователь")), "Мама")
	mama.set(mama.item(tr("Язык")), "Русский")
	mama.pill(tr("Войти по коду"))
	typo := code[:5] + map[bool]string{true: "B", false: "A"}[code[5] == 'A'] + code[6:]
	mama.set(mama.item(tr("Код семьи")), typo)
	if start := find(mama.screen(), func(b *widget.Button) bool { return b.Text == tr("Начать") }); !start.Disabled() {
		t.Error("a code with one wrong letter can be saved")
	}
	mama.set(mama.item(tr("Код семьи")), strings.ToLower(strings.ReplaceAll(code, "-", " "))) // as a messenger may mangle it
	mama.tap(tr("Начать"))
	exchange(mama, papa)
	mama.wantRow("Продукты", "Папа")

	// Papa empties the code: a new family code. Mama keeps the old one and is out until she pastes the new one.
	papa.familySettings()
	if papa.submit(field{"Код семьи", ""}) {
		t.Fatal("a new code on a device with entries does not ask whose family it is")
	}
	papa.tap("Та же семья — записи остаются")
	papa.familySettings()
	newCode := papa.value("Код семьи")
	papa.tap("Отмена")
	if newCode == code {
		t.Fatal("emptying the code kept the old one")
	}
	papa.add(field{"Категория", "Транспорт"}, field{"Сумма", "300"})
	papa.restart() // he keeps the old code for a week: after a restart too, Mama hears from him why
	exchange(mama, papa)
	mama.want(mama.u.status.String(), "У устройства 127.0.0.1 другой код семьи «")
	mama.wantStatus(true, true)
	papa.want(papa.u.status.String(), "У устройства 127.0.0.1 ещё старый код семьи «") // his doing: no problem
	papa.wantStatus(true, false)
	exchange(papa, mama) // the other way each hears a bare refusal, which says less: the lines stay
	mama.want(mama.u.status.String(), "У устройства 127.0.0.1 другой код семьи «")
	papa.want(papa.u.status.String(), "У устройства 127.0.0.1 ещё старый код семьи «")
	mama.wantNoRow("Транспорт")
	mama.familySettings()
	mama.submit(field{"Код семьи", newCode})
	mama.tap("Та же семья — записи остаются")
	exchange(mama, papa)
	mama.wantRow("Транспорт", "Папа")
}

// TestE2EAnotherFamilysCode: a code typed into a family that already holds entries is asked about; another family's
// opens beside it, and the old one keeps its ledger and its devices.
func TestE2EAnotherFamilysCode(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	neighbour := install(t, "Сосед", "", "Русский")
	neighbour.add(field{"Категория", "Транспорт"}, field{"Сумма", "300"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	exchange(mama, papa)

	theirs := neighbour.code()
	papa.familySettings()
	if papa.submit(field{"Код семьи", theirs}) {
		t.Fatal("a new code in a family with entries does not ask whose code it is")
	}
	papa.tap("Другая семья — откроется отдельно")
	papa.wantNoRow("Продукты")
	exchange(neighbour, papa)
	neighbour.wantNoRow("Продукты")
	papa.wantRow("Транспорт", "Сосед")

	// The old family is still there, with its code, and still syncs with mama.
	papa.pickFamily("Без названия 3A3W")
	papa.wantRow("Продукты", "Папа")
	mama.add(field{"Категория", "Кафе и рестораны"}, field{"Сумма", "700"})
	exchange(mama, papa)
	papa.wantRow("Кафе и рестораны", "Мама")
	neighbour.wantNoRow("Кафе и рестораны")
}

// TestE2EFamilies: mama keeps grandma's family beside her own on one device; each syncs only with its own
// devices. She leaves grandma's and can come back whole within ledger.LeaveDays; later it is gone from her device.
func TestE2EFamilies(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	granny := install(t, "Бабушка", "", "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	granny.add(field{"Категория", "Здоровье"}, field{"Сумма", "450"})
	exchange(mama, papa)
	if mama.u.chip.Visible() {
		t.Error("one family shows a chip to switch families")
	}

	// Mama adds grandma's family by its code, under her own name, and names it for both of them.
	grannys := granny.code()
	mama.allFamilies()
	mama.tap("Добавить семью")
	if got := mama.value("Пользователь"); got != "Мама" {
		t.Errorf("a new family signs as %q, want Мама as in the family on screen", got)
	}
	mama.way(grannys)
	mama.set(mama.item("Название семьи"), "Бабушка")
	mama.tap("Добавить")
	mama.wantNoRow("Продукты")
	exchange(mama, granny)
	mama.wantRow("Здоровье", "Бабушка")
	granny.wantNoRow("Продукты")
	if got := familyName(granny.u.store); got != "Бабушка" {
		t.Errorf("grandma's family is %q on her device, want the name mama gave it", got)
	}
	mama.add(field{"Категория", "Подарки"}, field{"Сумма", "2000"})
	exchange(mama, granny)
	granny.wantRow("Подарки", "Мама")

	// Papa syncs with mama and gets his family's entries only.
	exchange(papa, mama)
	papa.want(papa.u.status.String(), "Синхронизировано")
	papa.wantNoRow("Здоровье")
	papa.wantNoRow("Подарки")

	// The chip switches families; a restart opens the one on screen last.
	if !mama.u.chip.Visible() || mama.u.chip.Text != "Бабушка" {
		t.Errorf("chip %q, visible %t: want Бабушка over the month", mama.u.chip.Text, mama.u.chip.Visible())
	}
	test.Tap(mama.u.chip)
	if shown := mama.screenTexts(); !slices.Contains(shown, "Без названия 3A3W") || !slices.Contains(shown, "Добавить семью") {
		t.Errorf("family menu shows %q", shown)
	}
	mama.pick("Без названия 3A3W")
	mama.wantRow("Продукты", "Папа")
	mama.restart()
	mama.wantRow("Продукты", "Папа")
	mama.pickFamily("Бабушка")
	mama.wantRow("Здоровье", "Бабушка")

	// A family already on the device is not added twice.
	mama.allFamilies()
	mama.tap("Добавить семью")
	mama.way(family)
	mama.tap("Добавить")
	mama.want(strings.Join(mama.screenTexts(), " "), "Эта семья уже есть на устройстве")
	mama.tap("ОК")
	mama.tap("Отмена")

	// Leaving: grandma's entries stay with grandma, and settings list her family to bring them back at once.
	mama.leave("На других устройствах семьи записи останутся")
	mama.wantRow("Продукты", "Папа")
	if mama.u.chip.Visible() {
		t.Error("the chip stays with one family left")
	}
	exchange(granny, mama)
	granny.want(granny.u.status.String(), "Устройство 127.0.0.1 вышло из семьи «Бабушка»") // Mama says so herself
	granny.wantStatus(true, false)
	mama.allFamilies()
	mama.comeBack("Бабушка")
	mama.wantRow("Здоровье", "Бабушка")
	mama.wantRow("Подарки", "Мама")
	mama.allFamilies()
	if strings.Contains(texts(mama.screen()), "Вы вышли") {
		t.Error("grandma's family is still listed as left after coming back")
	}
	mama.tap(tr("Записи"))

	// Forgotten: gone at once with its code, so adding it again starts empty; grandma still has it all to sync back.
	mama.leave("")
	mama.allFamilies()
	mama.forget("Бабушка", "На других устройствах семьи записи останутся")
	if strings.Contains(texts(mama.screen()), "Вы вышли") {
		t.Error("a forgotten family is still listed")
	}
	mama.tap("Добавить семью")
	mama.way(grannys)
	mama.tap("Добавить")
	mama.wantNoRow("Здоровье")
	exchange(mama, granny)
	mama.wantRow("Здоровье", "Бабушка")

	// Left ledger.LeaveDays ago, it is gone at the next start: adding it again starts empty, then syncs.
	left := mama.u.store
	mama.leave("")
	if err := left.Set("left", time.Now().AddDate(0, 0, -ledger.LeaveDays).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	mama.restart()
	mama.allFamilies()
	if strings.Contains(texts(mama.screen()), "Вы вышли") {
		t.Error("a family left ledger.LeaveDays ago is still listed")
	}
	mama.tap("Добавить семью")
	mama.way(grannys)
	mama.tap("Добавить")
	mama.wantNoRow("Здоровье")
	exchange(mama, granny)
	mama.wantRow("Здоровье", "Бабушка")
}

// TestE2ELostDatabase: the family open last lost its database. The next start opens the other one, untouched, and the lost
// one stays in the list under no name. Its backup brings its entries back there, and its code typed in its settings the rest.
func TestE2ELostDatabase(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Категория", "Здоровье"}, field{"Сумма", "450"})
	code := papa.code()
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	folder, err := papa.u.home.Get("open")
	if err != nil {
		t.Fatal(err)
	}
	papa.w.Close()
	papa.u.home.Close()
	if err := os.Truncate(filepath.Join(papa.dir, "ledgers", folder, "greedster.db"), 0); err != nil {
		t.Fatal(err)
	}
	papa.launch()
	papa.wantRow("Продукты", "Папа")

	papa.pickFamily("Новая семья")
	papa.wantNoRow("Продукты")
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	papa.wantRow("Здоровье", "Папа")
	papa.familySettings()
	papa.submit(field{"Пользователь", "Папа"}, field{"Код семьи", code})
	if papa.code() != code || len(papa.u.home.Ledgers) != 2 {
		t.Errorf("the family's code is %q in one of %d families, want %q in one of 2", papa.code(), len(papa.u.home.Ledgers), code)
	}
	papa.tap("Записи")
	papa.wantRow("Здоровье", "Папа")
}

// TestE2ELostCode: codes that no longer open on this device, as on a disk moved to another computer. The start says so and
// shows the entries; in its settings a family takes its own code back into sync, and no other family's.
func TestE2ELostCode(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	granny, son := install(t, "Бабушка", "", "Русский"), install(t, "Сын", family, "Русский")
	theirs := granny.code()
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	const lost = "од семьи больше не читается на этом устройстве"
	// lose has every code of d sealed elsewhere, starts it again and closes the error, wanting it to name names.
	lose := func(d *device, names ...string) {
		t.Helper()
		for _, s := range d.u.home.Ledgers {
			code, err := s.Family()
			if err == nil {
				err = s.Set("family", "dpapi:"+code[len(code)-4:]+":b3RoZXIgY29tcHV0ZXI=")
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		d.restart()
		d.want(strings.Join(d.screenTexts(), " "), append(names, lost)...)
		d.key(fyne.KeyEscape)
		if top := d.w.Canvas().Overlays().Top(); top != nil {
			t.Fatalf("over the entries: %s", texts(top))
		}
	}
	ask := func(d *device, want string, fields ...field) {
		t.Helper()
		d.familySettings()
		if d.submit(fields...) {
			t.Error("saved without a word about the lost code")
		}
		d.want(texts(d.screen()), want)
	}

	lose(papa)
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")
	// No code of this family, as far as the device can tell: it may have a new one.
	ask(papa, "Записей в семье «Без названия 3A3W»: 1. Новый код — для этой же семьи или для другой?", field{"Код семьи", theirs})
	papa.tap("Другая семья — откроется отдельно")
	papa.wantNoRow("Продукты")
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	exchange(papa, granny)
	granny.wantRow("Аптека", "Папа")
	granny.wantNoRow("Продукты")

	papa.pickFamily("Без названия 3A3W")
	papa.familySettings()
	papa.form(field{"Код семьи", family}, field{"Название семьи", "Ивановы"}) // its own: nothing to ask
	exchange(papa, mama)
	mama.wantRow("Продукты", "Папа", "1 500,00 RUB")
	papa.pickFamily("Без названия " + theirs[len(theirs)-4:])
	papa.familySettings()
	papa.form(field{"Название семьи", "Бабушка"})

	// Both lost: the start opens the one on screen last, and neither takes the other's code.
	lose(papa, "Семья «Ивановы»", "Семья «Бабушка»")
	papa.wantRow("Аптека")
	was, _ := papa.u.store.Get("family")
	ask(papa, "Сделать новый код", field{"Пользователь", "Папуля"})
	papa.tap("Отмена")
	name, _ := papa.u.store.Get("name")
	if now, _ := papa.u.store.Get("family"); now != was || name != "Папуля" {
		t.Errorf("after Cancel the code is %q, want %q; signed as %q", now, was, name)
	}
	papa.familySettings()
	papa.refused("Это код семьи «Ивановы»", field{"Код семьи", family})
	papa.form(field{"Код семьи", theirs})
	papa.pickFamily("Ивановы")
	papa.familySettings()
	papa.form(field{"Код семьи", family})
	exchange(papa, mama)
	exchange(papa, granny)
	mama.wantNoRow("Аптека")
	granny.wantNoRow("Продукты")
	papa.restart()
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("the next start still says: %s", texts(top))
	}

	// Windows opens the codes after all, once the app runs: a family syncs again when opened, or its settings saved as they are.
	lose(papa)
	for s, code := range map[string]string{"Ивановы": family, "Бабушка": theirs} {
		for _, l := range papa.u.home.Ledgers {
			if familyName(l) == s {
				if err := l.Set("family", code); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	mama.add(field{"Категория", "Подарки"}, field{"Сумма", "700"})
	granny.add(field{"Категория", "Дом"}, field{"Сумма", "800"})
	papa.familySettings()
	papa.form()
	exchange(papa, mama)
	papa.wantRow("Подарки", "Мама")
	papa.pickFamily("Бабушка")
	exchange(papa, granny)
	papa.wantRow("Дом", "Бабушка")

	// No other device has the code: a new one, asked for, keeps the entries.
	lose(papa)
	ask(papa, "Кода семьи «Бабушка» на этом устройстве нет")
	papa.tap("Сделать новый код")
	if got, err := papa.u.store.Family(); err != nil || got == family || got == theirs || len(papa.u.home.Ledgers) != 2 {
		t.Errorf("a new code: %q, %v, in one of %d families", got, err, len(papa.u.home.Ledgers))
	}
	papa.wantEntries(2)

	// A family joined and not synced yet has no entries to lose, but would never sync under a new code.
	lose(son)
	ask(son, "Сделать новый код")
}

// TestE2EComeBackWithoutCode: a family without a code, its entries back from a backup, is left and brought back whole. Beside
// another family nothing is asked: its code goes into its settings. Alone on the device it is asked for at once.
func TestE2EComeBackWithoutCode(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	grannys, lost := papa.code(), papa.u.home.Ledgers[0]
	if err := errors.Join(lost.Set("family", ""), lost.Set("name", "Папа")); err != nil { // as a backup restored into a new database leaves it
		t.Fatal(err)
	}
	papa.restart()
	papa.pickFamily("Новая семья")
	papa.wantRow("Продукты", "Папа")

	papa.leave("Потом записи пропадут навсегда")
	papa.wantNoRow("Продукты")
	papa.allFamilies()
	papa.comeBack("Новая семья")
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("a dialog over the family that came back: %s", texts(top))
	}
	papa.wantRow("Продукты", "Папа")
	papa.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	papa.wantRow("Кафе", "Папа")

	// The code of the other family here is refused; its own keeps the entries and syncs.
	papa.familySettings()
	papa.submit(field{"Код семьи", grannys})
	papa.want(strings.Join(papa.screenTexts(), " "), "Это код семьи «Бабушка»")
	papa.tap("ОК")
	papa.familySettings()
	papa.submit(field{"Код семьи", family})
	papa.tap("Записи")
	papa.wantRow("Продукты", "Папа")
	mama := install(t, "Мама", family, "Русский")
	exchange(mama, papa)
	mama.wantRow("Продукты", "Папа")
	mama.wantRow("Кафе", "Папа")

	// With a code it comes back syncing, nothing asked.
	papa.leave("")
	papa.allFamilies()
	papa.comeBack("Без названия 3A3W")
	papa.wantRow("Продукты", "Папа")
	mama.add(field{"Категория", "Подарки"}, field{"Сумма", "700"})
	exchange(mama, papa)
	papa.wantRow("Подарки", "Мама")

	// Left last, without a code again: back alone, it is asked for the code, and the entries stay under it.
	if err := papa.u.store.Set("family", ""); err != nil {
		t.Fatal(err)
	}
	papa.leave("")
	papa.leave("")
	papa.comeBack("Новая семья")
	papa.wantRow("Продукты", "Папа")
	if got := papa.value("Пользователь"); got != "Папа" {
		t.Errorf("asked again who signs: %q, want Папа", got)
	}
	papa.set(papa.item("Код семьи"), family)
	papa.tap("Начать")
	papa.wantRow("Продукты", "Папа")
	if papa.code() != family || len(papa.u.home.Ledgers) != 1 {
		t.Errorf("code %q in one of %d families, want %q in the only one", papa.code(), len(papa.u.home.Ledgers), family)
	}

	// The code of a family left without entries, typed into the settings of one with them, tells nothing, so it is asked about,
	// even in a family without a code. Another family comes back under the name it signs with, and the entries here never go to it.
	for _, own := range []string{family, ""} {
		s := papa.u.store
		if err := s.Set("family", own); err != nil {
			t.Fatal(err)
		}
		if err := papa.u.home.Left()[0].Store.Set("name", "Сын"); err != nil {
			t.Fatal(err)
		}
		papa.familySettings()
		papa.submit(field{"Код семьи", grannys})
		papa.want(texts(papa.screen()), "Это код семьи «Бабушка», из которой вы вышли. В семье «"+familyName(s)+"» записей: 3. Это одна и та же семья?")
		papa.tap("Другая семья — откроется отдельно")
		name, _ := papa.u.store.Get("name")
		if now, _ := s.Family(); familyName(papa.u.store) != "Бабушка" || now != own || len(papa.u.home.Left()) != 0 || name != "Сын" {
			t.Fatalf("own code %q: it is %q now, on screen «%s» signed %q, %d families left", own, now, familyName(papa.u.store), name, len(papa.u.home.Left()))
		}
		papa.wantNoRow("Продукты")
		if err := s.Set("family", family); err != nil {
			t.Fatal(err)
		}
		papa.leave("")
	}

	// Alone here and without a code, it is asked about in the first-run settings as well.
	if err := papa.u.store.Set("family", ""); err != nil {
		t.Fatal(err)
	}
	papa.restart()
	start := func(answer string) {
		papa.set(papa.item("Код семьи"), grannys)
		papa.tap("Начать")
		papa.tap(answer)
	}
	start("Отмена") // still without a code, cancelled or failed, it is asked for again
	free := papa.fill("meta", "NEW.key = 'left'")
	start("Другая семья — откроется отдельно")
	papa.want(strings.Join(papa.screenTexts(), " "), "disk is full")
	papa.tap("ОК")
	free()
	start("Другая семья — откроется отдельно")
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "50"})
	granny := install(t, "Нина", grannys, "Русский")
	exchange(granny, papa)
	papa.leave("")
	if err := papa.u.store.Set("family", family); err != nil {
		t.Fatal(err)
	}
	papa.restart()

	// With entries of its own it is seen to be another family, so nothing is asked: a wrong answer would mix the two for good.
	for _, own := range []string{family, ""} {
		s := papa.u.store
		if err := s.Set("family", own); err != nil {
			t.Fatal(err)
		}
		papa.familySettings()
		papa.form(field{"Код семьи", grannys})
		papa.wantRow("Аптека", "Сын")
		papa.wantNoRow("Продукты")
		exchange(granny, papa)
		granny.wantRow("Аптека", "Сын")
		granny.wantNoRow("Продукты")
		if err := s.Set("family", family); err != nil {
			t.Fatal(err)
		}
		papa.leave("")
	}

	// Versions before gave its code to the family on screen. It stays left then: two of one code would never sync with each other.
	if err := papa.u.changeCode(grannys); err != nil {
		t.Fatal(err)
	}
	papa.allFamilies()
	papa.comeBack("Бабушка")
	papa.want(strings.Join(papa.screenTexts(), " "), "Эта семья уже есть на устройстве")
	papa.tap("ОК")
	papa.leftRow("Бабушка")
	papa.tap("Записи")
	papa.wantRow("Продукты", "Папа")
	papa.familySettings() // a new code for the one on screen lets it come back, and both keep their entries
	papa.submit(field{"Код семьи", ""})
	papa.tap("Та же семья — записи остаются")
	papa.allFamilies()
	papa.comeBack("Бабушка")
	if got := familyName(papa.u.store); got != "Бабушка" || len(papa.u.home.Ledgers) != 2 {
		t.Errorf("came back to «%s», one of %d families", got, len(papa.u.home.Ledgers))
	}

	// Left again and not to be read: whose code it is cannot be told, so nobody gets it.
	left := papa.u.store
	papa.leave("")
	was := papa.code()
	left.Close()
	papa.familySettings()
	papa.refused("database is closed", field{"Код семьи", grannys})
	papa.tap("Отмена")
	if now := papa.code(); now != was {
		t.Errorf("the code is %q after an error, want %q as it was", now, was)
	}
}

// TestE2EOneFamilyTwiceSyncs: the new code of papa's family opened beside it by a wrong answer. He leaves that one and answers
// again: the family has the entries of both, those no other device has too, and syncs.
func TestE2EOneFamilyTwiceSyncs(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	exchange(mama, papa)
	papa.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	mama.familySettings()
	mama.submit(field{"Код семьи", ""})
	mama.tap("Та же семья — записи остаются")
	code := mama.code()

	papa.familySettings()
	papa.submit(field{"Код семьи", code})
	papa.tap("Другая семья — откроется отдельно")
	exchange(papa, mama)
	papa.wantNoRow("Аптека")
	papa.add(field{"Категория", "Подарки"}, field{"Сумма", "700"})
	papa.leave("")
	papa.familySettings()
	papa.submit(field{"Код семьи", code})
	papa.tap("Та же семья — записи объединятся")
	papa.u.parsing.Wait()
	papa.tap("Записи")
	for _, d := range []*device{papa, mama} { // papa at once, mama by sync
		for _, category := range []string{"Продукты", "Аптека", "Подарки"} {
			d.wantRow(category, "Папа")
		}
		exchange(papa, mama)
	}
	if n := len(papa.u.home.Left()); n != 0 {
		t.Errorf("%d families to bring back, want none: the entries of the one left are all here", n)
	}

	// One without entries tells nothing, so it is asked about, and joined it goes as well.
	empty := func() string {
		papa.allFamilies()
		papa.tap("Добавить семью")
		papa.way("")
		papa.tap("Добавить")
		return papa.code()
	}
	code = empty()
	papa.leave("")
	papa.familySettings()
	papa.submit(field{"Код семьи", code})
	papa.tap("Та же семья — записи объединятся")
	papa.u.parsing.Wait()
	if n := len(papa.u.home.Left()); n != 0 || papa.code() != code {
		t.Errorf("%d families to bring back, want none: there is nothing in the one left", n)
	}

	// Into a family as empty it comes back unasked.
	code = empty()
	papa.leave("")
	empty()
	papa.familySettings()
	papa.form(field{"Код семьи", code})
	if n := len(papa.u.home.Left()); n != 0 || papa.code() != code {
		t.Errorf("%d families to bring back, want the last one back on screen", n)
	}

	// Joined with an entry deleted here, the one left stays: it is the only place that entry is still alive in.
	papa.add(field{"Категория", "Кафе"}, field{"Сумма", "90"})
	papa.add(field{"Категория", "Дом"}, field{"Сумма", "80"})
	left := papa.u.store
	es, err := left.Entries()
	papa.leave("")
	s := papa.u.store
	if err = errors.Join(err, s.Absorb(left), s.Delete(es[0].ID)); err != nil {
		t.Fatal(err)
	}
	papa.familySettings()
	papa.submit(field{"Код семьи", code})
	papa.tap("Та же семья — записи объединятся")
	papa.u.parsing.Wait()
	if n := len(papa.u.home.Left()); n != 1 || papa.code() != code {
		t.Errorf("%d families to bring back, want the one with an entry deleted here", n)
	}
}

// TestE2ELeavingTheOnlyFamily: a device with no other in its family is warned that the entries go for good, then
// greeted as on first run; the welcome lists the family to bring it back, and its code does too.
func TestE2ELeavingTheOnlyFamily(t *testing.T) {
	test.NewTempApp(t)
	alone := install(t, "Папа", "", "Русский")
	alone.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	code := alone.code()
	name := familyName(alone.u.store)
	alone.leave("Потом записи пропадут навсегда: других устройств у семьи не видно")
	if alone.w.Canvas().Overlays().Top() == nil || find(alone.screen(), func(b *widget.Button) bool { return b.Text == tr("Начать") }) == nil {
		t.Fatal("no first-run settings after leaving the only family")
	}
	alone.wantNoRow("Продукты")
	alone.comeBack(name)
	alone.wantRow("Продукты", "Папа")
	if top := alone.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("a form still open after coming back: %s", texts(top))
	}

	alone.leave("Потом записи пропадут навсегда: других устройств у семьи не видно")
	alone.set(alone.item(tr("Пользователь")), "Папа")
	alone.way(code)
	alone.tap(tr("Начать"))
	alone.wantRow("Продукты", "Папа")
	if len(alone.u.home.Ledgers) != 1 {
		t.Errorf("%d families after coming back, want 1: the blank one is left over", len(alone.u.home.Ledgers))
	}

	// Forgotten from the welcome: warned that nothing is left anywhere, then welcomed again without it.
	alone.leave("Потом записи пропадут навсегда: других устройств у семьи не видно")
	alone.forget(name, "Записи пропадут навсегда: других устройств у семьи не видно")
	if len(alone.u.home.Left()) != 0 || find(alone.screen(), func(b *widget.Button) bool { return b.Text == tr("Начать") }) == nil {
		t.Errorf("after forgetting, left %d families; on screen: %s", len(alone.u.home.Left()), texts(alone.screen()))
	}
	if strings.Contains(texts(alone.screen()), "Вы вышли") {
		t.Error("the welcome still lists the family forgotten")
	}

	// Left again and a new family made in its place by mistake: the code typed there brings back the one left, entries and all.
	alone.set(alone.item("Пользователь"), "Папа")
	alone.way("")
	alone.tap("Начать")
	alone.add(field{"Категория", "Аптека"}, field{"Сумма", "300"})
	code = alone.code()
	alone.leave("")
	alone.set(alone.item("Пользователь"), "Папа")
	alone.way("")
	alone.tap("Начать")
	alone.familySettings()
	alone.form(field{"Код семьи", code})
	alone.wantRow("Аптека", "Папа")
	if n := len(alone.u.home.Left()); n != 0 {
		t.Errorf("%d families still left after the code of the only one was typed", n)
	}
}

// TestE2EDeviceSettings: what belongs to the device sits apart from its families: the language and the addresses typed in.
func TestE2EDeviceSettings(t *testing.T) {
	test.NewTempApp(t)
	defer func(l string) { language = l }(language)
	papa := install(t, "Папа", "", "Русский")
	papa.syncPage()
	papa.form(field{tr("Адреса устройств"), "192.168.1.5 ROMA-LAPTOP"})
	if got := papa.u.home.Peers(); !slices.Equal(got, []string{"192.168.1.5", "ROMA-LAPTOP"}) {
		t.Errorf("peers %q, want both typed", got)
	}
	papa.choose("Язык", "English") // at once, with no form to save
	row := find(papa.screen(), func(r *menuRow) bool { return r.title == "Language" })
	if row == nil || !papa.drawn(row) || row.value.Text != "English" {
		t.Fatalf("not on the list of settings, in English, after the language switch: %s", texts(papa.screen()))
	}
}

// TestE2EFyneLanguage: Fyne's own dialog buttons, menus and titles follow the app's language, not the system's,
// and switch at once without a restart.
func TestE2EFyneLanguage(t *testing.T) {
	test.NewTempApp(t)
	saved := language
	t.Cleanup(func() {
		language = saved
		translateFyne()
	})
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		t.Setenv(env, "de_DE.UTF-8")
	}
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	top := func() string { return texts(d.w.Canvas().Overlays().Top()) }
	question := func() {
		t.Helper()
		test.TapSecondary(d.rows()[0].box)
	}

	question()
	d.want(top(), "Удалить запись?", "[Да]", "[Нет]")
	d.tap("Нет")
	d.u.showError(errors.New("поломка"))
	d.want(top(), "Ошибка", "[ОК]")
	d.tap("ОК")

	d.choose("Язык", "English")
	question()
	d.want(top(), "Delete entry?", "[Yes]", "[No]")
	d.tap("No")
	d.u.showError(errors.New("failure"))
	d.want(top(), "Error", "[OK]")
	d.tap("OK")
}

// TestE2ESettingsPage: "Settings" is a page of the dock like "Entries" and "Totals", without the blue header: a
// category opens in place, and a row at the top leads back. "Totals" has the month back.
func TestE2ESettingsPage(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates(time.Now().Format(time.DateOnly))
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"}) // Totals cards, taller than a phone
	d.w.Resize(fyne.NewSize(360, 640))
	active := func(label string) bool {
		return find(d.w.Content(), func(n *navItem) bool { return n.label == label }).text.TextStyle.Bold
	}

	d.syncPage()
	if f := find[*widget.Form](d.screen(), nil); d.w.Canvas().Overlays().Top() != nil || f == nil || !d.drawn(f) {
		t.Fatalf("the sync page is not on the page: %s", texts(d.screen()))
	}
	back := find(d.screen(), func(b *widget.Button) bool { return b.Text == tr("Настройки") && d.drawn(b) })
	if back == nil {
		t.Fatal("no row back to the list of settings")
	}
	test.Tap(back)
	if row := find(d.screen(), func(r *menuRow) bool { return r.title == tr("Синхронизация") }); row == nil || !d.drawn(row) {
		t.Errorf("the row back does not lead to the list: %s", texts(d.screen()))
	}
	if !active(tr("Настройки")) || active(tr("Записи")) {
		t.Error("the dock does not mark Settings as the page shown")
	}
	if d.drawn(d.u.title) {
		t.Error("the blue header shows over the settings")
	}
	if strings.Contains(d.text(), "Безопасность") {
		t.Error("a computer, which cannot ask for its owner, has settings of security")
	}
	d.familySettings()
	d.form(field{tr("Название семьи"), "Петровы"})
	if row := find(d.screen(), func(r *menuRow) bool { return r.title == fmt.Sprintf(tr("Семья «%s»"), "Петровы") }); row == nil {
		t.Errorf("the list after Save does not name the family as saved: %s", texts(d.screen()))
	}
	d.tap(tr("Добавить")) // the new entry is to show in the list, so the coin leaves the settings for it
	if !active(tr("Записи")) || d.w.Canvas().Overlays().Top() == nil {
		t.Error("the coin on the settings page does not open a new entry over the entries")
	}
	d.tap(tr("Отмена"))

	for _, page := range []string{"Итоги", "Записи"} {
		d.tap(page)
		if !d.drawn(d.u.title) || !active(page) || active("Настройки") {
			t.Errorf("%s do not bring the month back", page)
		}
	}
}

// TestE2EDock: a tap on the page already open takes it to its top, or settings to their list; a tap lights the button
// up and lets go of it; on a wide window the dock keeps a phone's width in the middle.
func TestE2EDock(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for i := range 12 { // more than a phone shows
		d.add(field{"Категория", "Продукты"}, field{"Сумма", fmt.Sprint(100 + i)})
	}
	d.w.Resize(fyne.NewSize(360, 640))

	first := d.rows()[0].text
	page := d.u.pages[0]
	page.ScrollToBottom()
	if page.Offset.Y == 0 {
		t.Fatal("the entries fit the phone, so there is nothing to scroll")
	}
	d.tap("Записи")
	if top := d.rows()[0].text; page.Offset.Y != 0 || top != first {
		t.Errorf("a second tap on Entries leaves them at %.0f under %q, want the top under %q", page.Offset.Y, top, first)
	}

	d.syncPage()
	d.tap("Итоги")
	d.syncPage()
	settings := find(d.screen(), func(n *navItem) bool { return n.label == "Настройки" })
	test.Tap(settings)
	if row := find(d.screen(), func(r *menuRow) bool { return r.title == "Синхронизация" }); row == nil {
		t.Errorf("a second tap on Settings does not lead back to their list: %s", texts(d.screen()))
	}

	coin := find(d.screen(), func(n *navItem) bool { return n.label == "Добавить" })
	coin.MouseIn(nil)
	if coin.light.FillColor != themeColor(theme.ColorNameHover) {
		t.Errorf("the coin under the pointer is lit %v", coin.light.FillColor)
	}
	test.Tap(coin)
	d.tap("Отмена")
	coin.MouseOut()
	if coin.light.FillColor != color.Transparent {
		t.Errorf("the coin stays lit %v after a tap", coin.light.FillColor)
	}

	d.w.Resize(fyne.NewSize(1100, 700))
	left := fyne.CurrentApp().Driver().AbsolutePositionForObject(d.u.tabs[0]).X
	right := fyne.CurrentApp().Driver().AbsolutePositionForObject(coin).X + coin.Size().Width
	if right-left != 440 || left != 1100-right {
		t.Errorf("on a wide window the dock runs from %.0f to %.0f, want 440 in the middle", left, right)
	}
}

// swipe draws a finger over page i in steps, as a phone reports it.
func (d *device) swipe(i int, steps ...fyne.Delta) { swipe(d.u.pages[i].Content, steps...) }

func swipe(over fyne.CanvasObject, steps ...fyne.Delta) {
	s := over.(*swiper)
	for _, by := range steps {
		s.drag(by)
	}
	s.dragEnd()
}

// TestE2EBack: with nothing to close, Back on a phone goes over the pages seen, the last one first, and leaves the app only
// from the entries. A category of settings goes to their list first. Escape on a desktop turns no page.
func TestE2EBack(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	at := func(when string, page int) {
		t.Helper()
		if d.u.page != page || !d.u.pages[page].Visible() {
			t.Errorf("%s: page %d, want %d", when, d.u.page, page)
		}
	}
	left := func(when string) {
		t.Helper()
		if d.u.goBack() {
			t.Errorf("%s: Back went to page %d, want it to leave the app", when, d.u.page)
		}
	}
	left("a fresh start")

	d.tap("Итоги")
	d.syncPage()
	d.key(fyne.KeyEscape)
	at("Escape", 2)
	if d.u.back == nil {
		t.Error("Escape closed a category of settings with what was typed there")
	}
	d.key(mobile.KeyBack)
	at("Back from a category of settings", 2)
	if d.u.back != nil {
		t.Error("Back left the category of settings open")
	}
	d.key(mobile.KeyBack)
	at("Back from settings", 1)
	d.key(mobile.KeyBack)
	at("Back from totals", 0)
	left("all pages gone back over")

	d.tap("Итоги")
	d.u.showDay(d.u.entries[0].Date)
	d.tap("Открыть в записях")
	at("a day opened", 0)
	d.key(mobile.KeyBack)
	at("Back from a day's entries", 1)
	d.key(mobile.KeyBack)
	at("Back from the page the day was opened on", 0)
	left("back where it began")

	d.tap("Итоги")
	d.tap(tr("Добавить"))
	d.key(mobile.KeyBack)
	at("Back from a form", 1)
	if d.w.Canvas().Overlays().Top() != nil {
		t.Error("Back left the form open")
	}
	release := make(chan struct{})
	d.u.behindProgress("", func() func() {
		<-release
		return func() {}
	})
	d.key(mobile.KeyBack)
	at("Back over work in progress", 1)
	close(release)
	d.u.parsing.Wait()
}

// TestE2EHamsterReacts: a tap on the hamster in the header has it act out the month's mood, be it one that changes
// meanwhile, and touches nothing else.
func TestE2EHamsterReacts(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	d.wantMood(moodMinus, "В минусе")
	pet := d.u.pet
	test.TapCanvas(d.w.Canvas(), fyne.CurrentApp().Driver().AbsolutePositionForObject(pet).AddXY(56, 42))
	if d.w.Canvas().Overlays().Top() != nil || d.u.page != 0 {
		t.Error("a tap on the hamster opened something")
	}
	d.wantMood(moodMinus, "В минусе") // the test driver runs an animation to its end at once

	pet.acting = pet.reaction()
	pet.acting.Tick(0.5)
	if pet.shown() == looks[moodMinus] {
		t.Error("the hamster tapped keeps its face")
	}
	d.add(field{"Тип", "Доход"}, field{"Категория", "Зарплата"}, field{"Сумма", "1000"})
	d.wantMood(moodPlus, "Отложено 90%")
}

// TestE2ESwipe: a finger across Entries turns to Totals and back, one along them scrolls, however it bends on the way,
// and the shelf of categories keeps the ones across for itself. Across the header it goes to another month.
func TestE2ESwipe(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for i, c := range append(slices.Clone(expenseCategories[:12]), expenseCategories[:12]...) {
		d.add(field{"Категория", c}, field{"Сумма", fmt.Sprint(100 + i)})
	}
	d.w.Resize(fyne.NewSize(360, 640))
	at := func(when string, page int) {
		t.Helper()
		if d.u.page != page || !d.u.pages[page].Visible() {
			t.Errorf("%s: page %d, want %d", when, d.u.page, page)
		}
	}
	left, right := fyne.NewDelta(-30, 2), fyne.NewDelta(30, -2)
	d.swipe(0, right, right, right)
	at("right on Entries, the first page", 0)
	d.swipe(0, left)
	at("a finger that hardly moved", 0)
	d.swipe(0, left, left, left, left, left)
	at("left on Entries", 1)
	d.swipe(1, left, left, left)
	at("left on Totals, beyond which are the settings", 1)
	d.swipe(1, right, right)
	at("right on Totals", 0)
	if y := d.u.pages[0].Offset.Y; y != 0 {
		t.Errorf("the swipes scrolled the entries to %.0f", y)
	}

	down := fyne.NewDelta(-3, -40)
	d.swipe(0, down, down, fyne.NewDelta(-90, -20)) // a thumb goes in an arc
	at("along the entries", 0)
	if y := d.u.pages[0].Offset.Y; y != 100 {
		t.Errorf("the entries are scrolled to %.0f, want 100, as far as the finger went", y)
	}

	shelf := d.u.shelfRow.(*container.Scroll)
	finger := shelf.Content.(*swiper)
	for range 3 {
		finger.drag(fyne.NewDelta(-60, 1))
	}
	finger.dragEnd()
	at("across the shelf", 0)
	if shelf.Offset.X != 180 || d.u.pages[0].Offset.Y != 100 {
		t.Errorf("a finger across the shelf took it to %.0f and the page to %.0f, want 180 and 100", shelf.Offset.X, d.u.pages[0].Offset.Y)
	}
	finger.drag(fyne.NewDelta(-1, -50))
	finger.dragEnd()
	if shelf.Offset.X != 180 || d.u.pages[0].Offset.Y != 150 {
		t.Errorf("a finger up the shelf took it to %.0f and the page to %.0f, want 180 and 150", shelf.Offset.X, d.u.pages[0].Offset.Y)
	}

	swipe(d.u.hero, down, down)
	if y := d.u.pages[0].Offset.Y; y != 230 {
		t.Errorf("a finger up the balance took the page to %.0f, want 230", y)
	}
	month := func(when, want string) {
		t.Helper()
		if d.u.title.Text != want {
			t.Errorf("%s: %s, want %s", when, d.u.title.Text, want)
		}
	}
	d.showMonth("2026-04")
	swipe(d.u.hero, left, left, left, left, left)
	month("left on the balance", "Май 2026")
	swipe(d.u.hero, left)
	month("a finger that hardly moved on the balance", "Май 2026")
	swipe(d.u.hero, left, left, fyne.NewDelta(15, 0), left) // a finger that trembles where it turns the month
	swipe(d.u.hero, left, left)
	month("left on the balance twice more", "Июль 2026")
	swipe(d.u.bar, right, right)
	month("right on the month's name", "Июнь 2026")
	swipe(d.u.bar, down, down)
	month("down the month's name", "Июнь 2026")
	at("across the header", 0)
	d.tap("Итоги")
	swipe(d.u.bar, right, right)
	month("right on the month's name over Totals", "Май 2026")
	at("across the month's name over Totals", 1)
}

// TestE2EPickMonth: with the entries scrolled far down another month is still a tap or two away: the arrows, or the name
// between them, which opens the year with what each month spent.
func TestE2EPickMonth(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for i := range 24 {
		d.add(field{"Дата", "2026-03-10"}, field{"Категория", "Продукты"}, field{"Сумма", fmt.Sprint(100 + i)})
	}
	d.add(field{"Дата", "2026-01-10"}, field{"Категория", "Аренда"}, field{"Сумма", "50000"})
	d.add(field{"Дата", "2025-11-10"}, field{"Категория", "Ёлки"}, field{"Сумма", "700"})
	d.w.Resize(fyne.NewSize(360, 640))
	d.showMonth("2026-03")
	bar := fyne.CurrentApp().Driver().AbsolutePositionForObject(d.u.monthName).AddXY(d.u.monthName.Size().Width/2, 10)
	month := func(name string) *dayCell {
		t.Helper()
		c := find(d.w.Canvas().Overlays().Top(), func(c *dayCell) bool { return c.day.Text == name })
		if c == nil {
			t.Fatalf("no %s among the months: %s", name, texts(d.screen()))
		}
		return c
	}

	d.u.pages[0].ScrollToBottom()
	d.u.month = time.Date(2026, 3, 1, 0, 0, 0, 0, time.FixedZone("", 11*3600)) // set before a trip across time zones
	test.TapCanvas(d.w.Canvas(), bar)
	if c := month("Янв"); c.sum.Text != "50к" {
		t.Errorf("January says it spent %q, want 50к", c.sum.Text)
	}
	if c := month("Мар"); c.bg.FillColor != themeColor(theme.ColorNamePrimary) {
		t.Error("the month on screen is not marked")
	}
	test.Tap(month("Янв"))
	if d.u.title.Text != "Январь 2026" || d.u.pages[0].Offset.Y != 0 || d.w.Canvas().Overlays().Top() != nil {
		t.Errorf("a tap on January shows %s at %.0f under %v", d.u.title.Text, d.u.pages[0].Offset.Y, d.w.Canvas().Overlays().Top())
	}
	d.wantRow("Аренда", "10 янв")

	test.TapCanvas(d.w.Canvas(), bar)
	find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Icon.Name() == theme.NavigateBackIcon().Name() }).OnTapped() // the year before
	test.Tap(month("Ноя"))
	d.wantRow("Ёлки", "10 ноя")

	d.tap("Итоги") // the same bar there
	test.TapCanvas(d.w.Canvas(), bar)
	d.key(fyne.KeyEscape)
	if d.w.Canvas().Overlays().Top() != nil || d.u.title.Text != "Ноябрь 2025" {
		t.Errorf("Escape leaves the months open or the month changed: %s", d.u.title.Text)
	}
	d.tapIcon(theme.NavigateNextIcon())
	if d.u.title.Text != "Декабрь 2025" {
		t.Errorf("the arrow on Totals shows %s, want December", d.u.title.Text)
	}
}

// TestE2ETotalsSections: Totals show one section at a time, picked by its name over them, from its top; the choice stays
// over another month and page. A long list of categories shows the biggest, the rest in one row that unfolds them.
func TestE2ETotalsSections(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the width
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2026-03-10")
	for i, c := range expenseCategories[:12] {
		d.add(field{"Дата", "2026-03-10"}, field{"Категория", c}, field{"Сумма", fmt.Sprint(1200 - 100*i)})
	}
	d.showMonth("2026-03")
	d.tap("Итоги")
	d.w.Resize(fyne.NewSize(320, 568)) // the narrowest phone; after the tap, as the test canvas lays out only when resized
	shown := func(when, card string) {
		t.Helper()
		for _, c := range []string{"Баланс", "Расходы", "Календарь расходов", "С января"} {
			if p := d.card(c); p == nil || d.drawn(p) != (c == card) {
				t.Errorf("%s: card %q drawn %t, want only %q", when, c, p != nil && d.drawn(p), card)
			}
		}
	}
	shown("at first", "Баланс")
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	for i, card := range []string{"Баланс", "Расходы", "Календарь расходов", "С января"} {
		tab := d.u.headings[i]
		if room := tab.Size().Width - fyne.MeasureText(tab.text.Text, tab.text.TextSize, tab.text.TextStyle).Width; room < 0 || at(tab).X+tab.Size().Width > 320 {
			t.Errorf("the name %q has %.0f to spare and ends at %.0f on a phone 320 wide", tab.text.Text, room, at(tab).X+tab.Size().Width)
		}
		d.u.pages[1].ScrollToBottom()
		test.TapCanvas(d.w.Canvas(), at(tab).AddXY(tab.Size().Width/2, tab.Size().Height/2))
		shown("tapped", card)
		if y := d.u.pages[1].Offset.Y; y != 0 {
			t.Errorf("%s opens at %.0f, want its top", card, y)
		}
	}
	d.showMonth("2026-03")
	d.tap("Записи")
	d.tap("Итоги")
	shown("back from Entries", "С января")

	d.u.showSection(sectionOverview)
	test.Tap(find(d.card("Баланс"), func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Расходы") }))
	shown("a tap on the month's spending", "Расходы")
	folded := func(when string, listed int, more string) {
		t.Helper()
		n, last := 0, ""
		walk(d.card("Расходы"), func(o fyne.CanvasObject) bool {
			if a, ok := o.(*tapArea); ok {
				n, last = n+1, texts(a)
			}
			return false
		})
		if n != listed+2 || !strings.Contains(last, more) { // the head and more besides the categories
			t.Errorf("%s: %d rows, the last %q, want %d categories and %q", when, n, last, listed, more)
		}
	}
	folded("at first", 8, "Ещё категорий: 4 | 1 000,00 ₽") // 400 + 300 + 200 + 100
	more := func(name string) {
		test.Tap(find(d.card("Расходы"), func(a *tapArea) bool { return strings.HasPrefix(texts(a), name) }))
	}
	inBounds := func(when string) {
		t.Helper()
		if p := d.u.pages[1]; p.Offset.Y > max(p.Content.MinSize().Height-p.Size().Height, 0) {
			t.Errorf("%s: Totals are %.0f high and scrolled to %.0f, past their end", when, p.Content.MinSize().Height, p.Offset.Y)
		}
	}
	more("Ещё")
	folded("unfolded", 12, "Свернуть")
	d.u.pages[1].ScrollToBottom()
	more("Свернуть")
	folded("folded back", 8, "Ещё категорий: 4")
	inBounds("folded back")
	d.u.pages[1].ScrollToBottom()
	d.tapIcon(theme.NavigateBackIcon())
	inBounds("an empty month")

	d.add(field{"Дата", "2026-03-11"}, field{"Категория", "Визы и документы"}, field{"Сумма", "30000"}, field{"Валюта", "THB"}) // no rate for that day
	d.showMonth("2026-03")
	folded("with a category without a rate", 9, "Ещё категорий: 4 | 1 000,00 ₽")
	d.want(texts(d.card("Расходы")), "30 000,00 THB")
}

// TestE2ECoinHeld: a long press on the coin says which files load and has one button to pick any of them; a tap still
// opens one new entry.
func TestE2ECoinHeld(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	coin := find(d.screen(), func(n *navItem) bool { return n.label == "Добавить" })
	test.TapSecondary(coin)
	d.want(texts(d.screen()), "Подойдёт любой", "Выписка банка", "Таблица CSV", "Файл семьи")
	if r := find(d.w.Canvas().Overlays().Top(), func(*menuRow) bool { return true }); r != nil {
		t.Errorf("%q looks like a choice, which would change nothing", r.title)
	}
	d.tap("Выбрать файл")
	if shown := texts(d.screen()); strings.Contains(shown, "Выписка банка") || d.w.Canvas().Overlays().Top() == nil {
		t.Errorf("the button leaves %q, want the file picker", shown)
	}
	d.key(fyne.KeyEscape)
	if d.w.Canvas().Overlays().Top() != nil {
		t.Error("Escape leaves the file picker open")
	}
	test.Tap(coin)
	d.want(texts(d.screen()), "Новая запись")
	d.tap("Отмена")
	test.TapSecondary(d.u.tabs[1]) // a slow tap on a page's button is a tap
	if d.u.page != 1 {
		t.Errorf("a long press on Totals leaves page %d", d.u.page)
	}
}

func TestE2EMonthlyEntry(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	now := time.Now()
	month := func(n int) time.Time {
		return time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, time.Local)
	}
	papa.tap(tr("Добавить"))
	papa.tick(true)
	papa.form(field{"Дата", month(-2).Format(time.DateOnly)}, field{"Категория", "Аренда"}, field{"Сумма", "50000"})
	papa.wantRow("Аренда", "Папа", "50 000,00 RUB") // the months since came in at once

	// On the 1st both devices add the new month before they meet: the family still gets it once.
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		if _, err := d.u.store.Repeat(month(1).Format(time.DateOnly)); err != nil {
			t.Fatal(err)
		}
	}
	exchange(mama, papa)
	mama.showMonth(month(1).Format("2006-01"))
	if rows := mama.rows(); len(rows) != 1 {
		t.Fatalf("rows %v, want one rent", rows)
	}
	// The month after falls due before she stops it, so it exists when she ticks it again.
	for _, d := range []*device{papa, mama} {
		if _, err := d.u.store.Repeat(month(2).Format(time.DateOnly)); err != nil {
			t.Fatal(err)
		}
	}
	exchange(mama, papa)

	// Mama unticks it in January's rent: no device adds rent any more.
	mama.open("Аренда")
	if !mama.tick(false) {
		t.Fatal("January's rent does not show that it repeats")
	}
	mama.form()
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		if n, err := d.u.store.Repeat(month(3).Format(time.DateOnly)); err != nil || n != 0 {
			t.Fatalf("added %d, %v after the stop", n, err)
		}
	}

	// Mama ticks it again in that entry: the same series goes on, so February stays one rent.
	mama.open("Аренда")
	if mama.tick(true) {
		t.Fatal("an entry of a stopped series shows that it repeats")
	}
	mama.form()
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		if _, err := d.u.store.Repeat(month(3).Format(time.DateOnly)); err != nil {
			t.Fatal(err)
		}
	}
	exchange(mama, papa)
	mama.showMonth(month(2).Format("2006-01"))
	if rows := mama.rows(); len(rows) != 1 {
		t.Fatalf("rows %v, want one rent after ticking again", rows)
	}
	mama.showMonth(month(3).Format("2006-01"))
	if rows := mama.rows(); len(rows) != 1 {
		t.Fatalf("rows %v, want the next month added after ticking again", rows)
	}
}

// A rent stopped months ago, moved to this month and ticked again in one Save: the months it was off stay empty, this
// month has it once, and the next one gets it on both devices, also after another Save.
func TestE2EMonthlyTickedAgainAfterAGap(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	now := time.Now()
	month := func(n int) string {
		return time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, time.Local).Format(time.DateOnly)
	}
	rent, err := papa.u.store.Save(ledger.Entry{Kind: ledger.Expense, Date: month(-8), Category: "Аренда", Amount: 50000_00, Currency: "RUB"})
	if err == nil {
		rent, err = papa.u.store.SetRepeat(rent, true)
	}
	if err == nil {
		_, err = papa.u.store.Repeat(month(-7))
	}
	if err == nil {
		_, err = papa.u.store.SetRepeat(rent, false)
	}
	if err != nil {
		t.Fatal(err)
	}
	papa.showMonth(month(-7)[:7])
	papa.open("Аренда")
	papa.tick(true)
	papa.form(field{"Дата", month(0)})
	papa.showMonth(month(0)[:7])
	papa.open("Аренда")
	papa.form(field{"Заметка", "за квартиру"})
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		for due, want := range []int{2, 3} { // this month, then the next
			if _, err := d.u.store.Repeat(month(due)); err != nil {
				t.Fatal(err)
			}
			if es, err := d.u.store.Entries(); err != nil || len(es) != want || es[0].Date != month(due) {
				t.Fatalf("%d months on: %+v, %v; want %d entries, the last on %s", due, es, err, want, month(due))
			}
		}
	}
}

// TestE2ESaveFails: a full disk closes no form: what was typed stays, and Save works once there is room, exactly once.
func TestE2ESaveFails(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	lastMonth := time.Now().AddDate(0, 0, -time.Now().Day()).Format(time.DateOnly)
	typed := []field{{"Категория", "Продукты"}, {"Сумма", "1234,56"}, {"Валюта", "THB"}, {"Заметка", "рынок, рыба"}}
	d.tap("Добавить")
	d.item("Дата").(*dateField).SetDate("")
	d.refused("Укажите дату", typed...)
	d.item("Дата").(*dateField).SetDate(lastMonth)
	free := d.fill("cells", "")
	for range 2 {
		d.refused("disk is full", typed...)
	}
	if got := d.item("Дата").(*dateField).date; got != lastMonth {
		t.Errorf("the date is %q after an error, want %s as picked", got, lastMonth)
	}
	free()
	save := find(d.screen(), func(b *widget.Button) bool { return b.Text == "Сохранить" })
	test.Tap(save)
	test.Tap(save) // twice before the window redraws
	if o := d.w.Canvas().Overlays().Top(); o != nil {
		t.Fatalf("the form is still open: %s", texts(o))
	}
	d.showMonth(lastMonth[:7])
	d.wantRow("Продукты", "рынок, рыба", "1 234,56 THB")
	d.wantEntries(1)

	// An edit that failed is no entry yet: Duplicate copies the one saved. Back leaves the form as before the error.
	defer d.fill("cells", "")()
	d.open("Продукты")
	d.refused("disk is full", field{"Сумма", "99"})
	d.key(mobile.KeyBack)
	if o := d.w.Canvas().Overlays().Top(); o != nil {
		t.Errorf("Back leaves the form open after an error: %s", texts(o))
	}
	d.open("Продукты")
	d.refused("disk is full", field{"Сумма", "99"})
	d.tap("Дублировать")
	if got := d.value("Сумма"); got != "1234,56" && got != "1 234,56" {
		t.Errorf("Duplicate after a failed edit copies %q, want the amount saved", got)
	}
}

// TestE2EMonthlyPartFails: an entry saved without its monthly rule is there already, so the next Save edits it.
func TestE2EMonthlyPartFails(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "500"})
	d.tapTile("Продукты") // the entry to come lies outside this chip
	free := d.fill("cells", "NEW.entity LIKE 'repeat/%'")
	d.tap("Добавить")
	d.tick(true)
	d.refused("disk is full", field{"Категория", "Аренда"}, field{"Сумма", "50000"})
	d.wantRow("Аренда", "50 000,00 RUB")
	free()
	d.form(field{"Сумма", "45000"})
	d.wantRow("Аренда", "Папа", "45 000,00 RUB")
	d.wantRow("Продукты")
	d.wantEntries(2)
	d.open("Аренда")
	if !d.tick(true) {
		t.Error("the entry does not repeat after the second Save")
	}
	d.tap("Отмена")

	// Its amount put back before the second Save is one more edit, not none.
	free = d.fill("cells", "NEW.entity LIKE 'repeat/%'")
	d.open("Продукты")
	d.tick(true)
	d.refused("disk is full", field{"Сумма", "700"})
	free()
	d.form(field{"Сумма", "500"})
	d.wantRow("Продукты", "500,00 RUB")

	// The months since come in by themselves later: the entry and its rule are saved, and the dock says what is not.
	free = d.fill("cells", "NEW.ts = 1")
	d.tap("Добавить")
	d.tick(true)
	d.form(field{"Дата", time.Now().AddDate(0, -2, 0).Format(time.DateOnly)}, field{"Категория", "Связь"}, field{"Сумма", "300"})
	d.want(d.u.status.String(), "Ежемесячные записи", "не добавлены")
	d.wantEntries(3)
	free()
}

// TestE2ESettingsSaveFails: the forms on the settings page and a category's stay with what was typed too.
func TestE2ESettingsSaveFails(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	free := d.fill("cells", "")
	d.familySettings()
	d.refused("disk is full", field{"Название семьи", "Ивановы"}, field{"Пользователь", "Роман"})
	free()
	d.form()
	if got := familyName(d.u.store); got != "Ивановы" {
		t.Errorf("the family is %q after the second Save, want Ивановы", got)
	}

	free = d.fill("meta", "NEW.key = 'peers'")
	d.syncPage()
	d.refused("disk is full", field{"Адреса устройств", "192.168.1.5"})
	free()
	d.form()
	if got := d.u.home.Peers(); !slices.Equal(got, []string{"192.168.1.5"}) {
		t.Errorf("peers %q after the second Save, want the one typed", got)
	}

	d.tap("Записи")
	d.add(field{"Категория", "Рыбалка"}, field{"Сумма", "900"})
	free = d.fill("cells", "")
	d.u.editCategory(ledger.Expense, "Рыбалка")
	test.Tap(d.item("Иконка").(*fyne.Container).Objects[slices.Index(ownIcons, "fish")+1].(*tapArea))
	d.refused("disk is full")
	free()
	d.form()
	d.wantChip("Рыбалка", "fish")
}

// TestE2EFirstRunSaveFails: the welcome keeps the name and the code, Back does not leave it, and a try that got into
// the family but no further is finished by the next one, in the same family.
func TestE2EFirstRunSaveFails(t *testing.T) {
	test.NewTempApp(t)
	defer func(l string) { language = l; translateFyne() }(language)
	start := func(code, lang string) *device {
		t.Helper()
		d := newDevice(t)
		d.launch()
		d.way(code)
		d.set(d.item(tr("Пользователь")), "Папа")
		d.set(d.item(tr("Язык")), lang)
		return d
	}
	refused := func(d *device, code, lang string) {
		t.Helper()
		d.tap(tr("Начать"))
		d.want(strings.Join(d.screenTexts(), " "), "disk is full")
		test.Tap(find[*widget.Button](d.screen(), nil)) // its OK, in the language of the system so far
		d.key(mobile.KeyBack)
		typed := []field{{tr("Пользователь"), "Папа"}, {tr("Язык"), lang}}
		if code != "" {
			typed = append(typed, field{tr("Код семьи"), code})
		}
		for _, f := range typed {
			if got := d.value(f.label); got != f.value {
				t.Errorf("%s is %q after an error, want %q as typed", f.label, got, f.value)
			}
		}
	}
	started := func(d *device, code string) {
		t.Helper()
		d.tap(tr("Начать"))
		if top := d.w.Canvas().Overlays().Top(); top != nil {
			t.Fatalf("the welcome is still open: %s", texts(top))
		}
		got, _ := d.u.store.Family()
		if name, _ := d.u.store.Get("name"); len(d.u.home.Ledgers) != 1 || got != code || name != "Папа" {
			t.Errorf("%d families, on screen %s signed by %q; want one, %s, by Папа", len(d.u.home.Ledgers), got, name, code)
		}
	}

	d := start(family, "Русский")
	free := d.fill("meta", "NEW.key = 'family'")
	refused(d, family, "Русский")
	free()
	started(d, family)

	d = start("", "Русский")
	other := map[string]string{"ru": "English", "en": "Русский"}[language] // than the system's: it has to be stored
	d.set(d.item(tr("Язык")), other)
	free = d.fill("meta", "NEW.key = 'lang'")
	refused(d, "", other)
	code, _ := d.u.store.Family()
	if code == "" {
		t.Fatal("in no family: the language should be all that failed")
	}
	refused(d, "", other)
	free()
	started(d, code)
}

// TestE2ENewFamilySaveFails: a family added without its name gets it by the next Save, and no second one is added.
func TestE2ENewFamilySaveFails(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	// A ledger without a code, for the new family to take: one made by the form could not be broken in time.
	folder := filepath.Join(d.dir, "ledgers", "BLANK")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	blank, err := ledger.Open(filepath.Join(folder, "greedster.db"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(failed bool) {
		t.Helper()
		d.tap("Добавить")
		if !failed {
			return
		}
		d.want(strings.Join(d.screenTexts(), " "), "disk is full")
		d.tap("ОК")
		if title, name := d.value("Название семьи"), d.value("Пользователь"); title != "Дача" || name != "Роман" {
			t.Errorf("the form shows %q, %q after an error, want what was typed", title, name)
		}
	}
	d.allFamilies()
	d.tap("Добавить семью")
	d.way("")
	d.u.home.Ledgers = append(d.u.home.Ledgers, blank)
	d.set(d.item("Название семьи"), "Дача")
	d.set(d.item("Пользователь"), "Роман")
	for _, f := range []field{{"meta", "NEW.key = 'family'"}, {"cells", ""}, {"cells", ""}} {
		free := d.fill(f.label, f.value)
		add(true)
		if d.u.running[blank] == nil {
			t.Error("the family list holds a family that is not running: opening it would crash the app")
		}
		free()
	}
	code, _ := blank.Family()
	add(false)
	if top := d.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("the form is still open: %s", texts(top))
	}
	now, _ := d.u.store.Family()
	name, _ := d.u.store.Get("name")
	if len(d.u.home.Ledgers) != 2 || now != code || name != "Роман" || d.u.chip.Text != "Дача" {
		t.Errorf("%d families, on screen %q of %s signed by %q; want 2, Дача of %s by Роман", len(d.u.home.Ledgers), d.u.chip.Text, now, name, code)
	}
	d.allFamilies() // the code of the family on screen is still refused in a new form
	d.tap("Добавить семью")
	d.way(code)
	d.tap("Добавить")
	d.want(strings.Join(d.screenTexts(), " "), "Эта семья уже есть на устройстве")
}

func TestE2ELanguagesShareCategories(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})

	// The UI language is process-wide, so from here only Mama acts until Papa restarts.
	mama := install(t, "Mom", family, "English")
	exchange(mama, papa)
	mama.wantRow("Groceries", "Папа", "1,500.00 RUB")
	mama.add(field{"Category", "Groceries"}, field{"Amount", "12.50"})
	exchange(papa, mama)

	var groceries int
	walk(mama.u.sections[sectionCategories], func(o fyne.CanvasObject) bool {
		if r, ok := o.(*widget.RichText); ok && strings.Contains(r.String(), "Groceries") {
			groceries++
		}
		return false
	})
	if groceries != 1 {
		t.Errorf("totals show Groceries in %d rows, want 1: the languages split the category", groceries)
	}
	papa.restart()
	papa.wantRow("Продукты", "Mom", "12,50 RUB")
}

// TestE2EOwnCategoryKeepsItsName: "Музыка", a word of the interface too, is the family's own category and reads so in
// English on every screen and in CSV, so "Music" typed beside it is another one, told apart from it.
func TestE2EOwnCategoryKeepsItsName(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.at("2026-12-24")
	for m := 7; m <= 12; m++ {
		d.fetchRates(fmt.Sprintf("2026-%02d-10", m))
		up := m / 12 // both payments cost more in December
		d.file(fmt.Sprintf("2026-%02d-10|Музыка|%d", m, 300+up*100), fmt.Sprintf("2026-%02d-10|Музыка|%d|Папа|Джаз", m, 40+up*10))
	}
	d.file("2026-12-10|Продукты|100")
	d.choose("Язык", "English")
	reads := func(where string, text ...string) {
		t.Helper()
		if said := strings.Join(text, " | "); !strings.Contains(said, "Музыка") || strings.Contains(said, "Music") {
			t.Errorf("%s: %s; want Музыка and no Music", where, said)
		}
	}
	d.tap("Entries")
	d.wantRow("Groceries", "100.00 RUB")
	d.wantRow("Музыка", "400.00 RUB")
	d.wantChip("Музыка", "М")
	reads("entries", d.screenTexts()...)
	d.tapTile("Музыка")
	if d.u.scopeChip.Text != "Музыка" {
		t.Errorf("the filter reads %q", d.u.scopeChip.Text)
	}
	d.tapTile("Музыка")
	d.look("музыка", "Month", "Found 2 · spent 450.00 ₽")
	d.look("groceries", "", "Found 1 · spent 100.00 ₽")
	d.set(d.u.search, "")

	d.open("Музыка")
	picked := d.item("Category").(*categoryField)
	reads("the category field", picked.Text)
	test.Tap(picked)
	reads("the window to pick from", d.offered()...)
	d.set(find[*entry](d.screen(), nil), "Видео") // "Videos" of the interface
	d.want(d.create().Text, "Видео")
	d.tap("Cancel")
	d.tap("Cancel")
	test.TapSecondary(d.rows()[slices.IndexFunc(d.rows(), func(r row) bool { return strings.HasPrefix(r.text, "Музыка") })].box)
	reads("the question before a delete", d.screenTexts()...)
	d.tap("No")

	d.tap("Totals")
	reads("the categories on Totals", texts(d.u.sections[sectionCategories]))
	d.u.showDay("2026-12-10")
	reads("a day of the calendar", d.screenTexts()...)
	d.tap("Close")
	d.pill("Trends")
	reads("what changed", texts(d.card("What changed")))
	reads("the heat table", texts(d.card("Categories over 6 months")))
	reads("payments that went up", texts(d.card("Regular payments that went up")))

	d.u.byNote(ledger.Expense, "Музыка")
	reads("the category's window", d.screenTexts()...)
	d.tap("Edit")
	reads("the form of the category", d.value("Name"))
	d.set(d.item("Name"), "Movies")
	d.tap("Save")
	reads("the question before a rename", d.screenTexts()...)
	d.key(fyne.KeyEscape)
	d.u.setScope(ledger.Expense, "Музыка", "Джаз")
	reads("the filter by a note", d.u.scopeChip.Text)
	d.u.removeScope()

	d.tap("Entries")
	d.showMonth("2027-01")
	d.wantQuick("Музыка", "Groceries", "Eating out", "Housing")
	d.wantQuickIcon("Музыка", "dot")
	d.showMonth("2026-12")
	d.add(field{"Category", "Music"}, field{"Amount", "7"})
	d.wantRow("Music", "7.00 RUB")
	d.wantRow("Музыка", "400.00 RUB")
	d.add(field{"Category", "музыка"}, field{"Amount", "8"})
	d.wantRow("Музыка", "8.00 RUB")
	d.u.editCategory(ledger.Expense, "Music")
	name := d.item("Name").(*selectEntry)
	test.Tap(name.ActionItem.(fyne.Tappable))
	reads("the names to merge into", d.screenTexts()...)
	d.key(fyne.KeyEscape)
	d.set(name, "Музыка")
	d.tap("Save")
	d.want(texts(d.screen()), "Entries: 1. Merge “Music” into “Музыка”?")
	d.key(fyne.KeyEscape)

	// The file names both as they are, and brings both back.
	var file bytes.Buffer
	if err := d.u.exportTo(&file); err != nil {
		t.Fatal(err)
	}
	d.want(file.String(), ",Expense,Музыка,400.00,RUB,", ",Expense,Music,7.00,RUB,", ",Expense,Groceries,100.00,RUB,")
	d.want(d.importFile(file.String()), "Added: 0")
	mama := install(t, "Mom", family, "English")
	mama.at("2026-12-24")
	mama.importFile(file.String())
	if err := mama.u.store.Backup(); err != nil { // the deleted are read from it
		t.Fatal(err)
	}
	mama.delete("8.00 RUB")
	mama.tap("Settings")
	mama.tap("Deleted entries")
	mama.u.parsing.Wait()
	reads("deleted entries", mama.screenTexts()...)
	own, _ := mama.u.store.Categories(ledger.Expense)
	if want := []string{"Музыка", "Music", "Продукты"}; !slices.Equal(own, want) {
		t.Errorf("the file brings back %q, want %q", own, want)
	}
}

// TestE2EUnknownCurrency: an entry in a currency only a newer version knows keeps it through an edit on an older one.
func TestE2EUnknownCurrency(t *testing.T) {
	test.NewTempApp(t)
	defer func(c string) { mainCurrency = c }(mainCurrency)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Транспорт"}, field{"Сумма", "200"}, field{"Валюта", "THB"})
	// Mama's version knows the tenge.
	if _, err := mama.u.store.Save(ledger.Entry{Kind: ledger.Expense, Date: time.Now().Format(time.DateOnly), Category: "Продукты",
		Amount: 1000000, Currency: "KZT", Note: "базар", Author: "Мама"}); err != nil {
		t.Fatal(err)
	}
	exchange(papa, mama)

	papa.open("Продукты")
	if got := papa.value("Валюта"); got != "KZT" {
		t.Errorf("the form shows the currency %q, want KZT", got)
	}
	papa.form(field{"Заметка", "рынок"})
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "рынок", "10 000,00 KZT")
	}

	papa.tap("Добавить")
	if got := papa.value("Валюта"); got != "THB" {
		t.Errorf("a new entry starts in %q, want THB, the last used that has rates", got)
	}
	papa.tap("Отмена")

	papa.open("Продукты")
	papa.form(field{"Валюта", "EUR"})
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "рынок", "10 000,00 EUR")
	}

	if err := mama.u.store.SetMainCurrency("KZT"); err != nil {
		t.Fatal(err)
	}
	exchange(papa, mama)
	papa.tap("Настройки")
	papa.want(texts(papa.screen()), "Основная валюта", "KZT")
	papa.choose("Основная валюта", "RUB") // KZT among the others, and a way back
	papa.want(papa.u.balance.String(), "₽")
}

// TestE2EHamsterWithoutRates: a running month in one currency is judged by its amounts as entered, so an expense
// whose day has no rate yet still puts the hamster in the minus. Once its forecast brings another currency, it is
// judged in RUB with that expense at the last rate out before its day, while the totals leave it out until its own.
func TestE2EHamsterWithoutRates(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 3, 17, 20, 0, 0, 0, time.Local) }
	d := install(t, "Мама", family, "Русский")
	for _, date := range []string{"2026-02-25", "2026-03-04"} {
		d.fetchRates(date)
	}
	d.showMonth("2026-03")
	d.add(field{"Тип", "Доход"}, field{"Дата", "2026-03-04"}, field{"Категория", "Зарплата"}, field{"Сумма", "1000"}, field{"Валюта", "THB"})
	d.add(field{"Дата", "2026-03-18"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "THB"})
	d.want(d.u.missing[0].String(), "Без учёта 1 записи")
	d.wantMood(moodMinus, "В минусе", "к концу месяца") // was "Отложено 100%": the 18th's expense left out

	// February after the 17th spent RUB: 1000 THB = 2 352,94 ₽ against the 18th's 1500 THB at the 4th's rate + 500 ₽.
	d.add(field{"Дата", "2026-02-25"}, field{"Категория", "Транспорт"}, field{"Сумма", "500"}, field{"Валюта", "RUB"})
	d.wantMood(moodMinus, "В минусе", "к концу месяца")
	d.want(d.u.missing[0].String(), "Без учёта 1 записи") // the totals still wait for the 18th's own rate

	d.fetchRates("2026-03-18")
	d.wantMood(moodMinus, "В минусе")
}

// TestE2EMissingRatesArriveBySync: until a day's rates come, its entry in RUB counts in ₽ and only its $ waits, one in
// another currency waits whole, and the line under the header says which sums leave out how many.
func TestE2EMissingRatesArriveBySync(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	mama.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}) // her rate download fails: tests are offline
	if !mama.u.missing[0].Visible() {
		t.Fatal("an entry without a rate is left out of the totals in $ silently")
	}
	mama.want(mama.u.missing[0].String(), "В $ без учёта 1 записи: курс ещё не загружен")
	mama.want(mama.u.balance.String(), "-1 500,00 ₽0,00 $")
	mama.add(field{"Категория", "Кафе и рестораны"}, field{"Сумма", "340"}, field{"Валюта", "THB"})
	mama.want(mama.u.missing[0].String(), "В ₽ без учёта 1 записи, в $ без учёта 2: курс ещё не загружен")
	mama.want(mama.u.balance.String(), "-1 500,00 ₽0,00 $")

	exchange(papa, mama)
	papa.fetchRates(time.Now().Format(time.DateOnly))
	exchange(mama, papa)
	if mama.u.missing[0].Visible() {
		t.Error("warning stays after the rates arrived")
	}
	mama.want(mama.u.balance.String(), "-2 300,00 ₽", "-28,75 $") // 340 THB = 10 $ = 800 ₽
}

// TestE2EMainCurrencySync: the currency of the totals, picked in the settings of one device, reaches the family's others
// and no other family. With USD there is no second line that says the same.
func TestE2EMainCurrencySync(t *testing.T) {
	test.NewTempApp(t)
	defer func(c string) { mainCurrency = c }(mainCurrency)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	header := func(d *device, want string) {
		t.Helper()
		if got := d.u.balance.String(); got != "Баланс"+want {
			t.Errorf("the header says %q, want %q", got, want)
		}
	}
	setting := func(d *device, want string) {
		t.Helper()
		d.tap("Настройки")
		row := find(d.screen(), func(r *menuRow) bool { return r.title == "Основная валюта" })
		if row == nil || row.value.Text != want {
			t.Errorf("no main currency %s in the settings: %s", want, texts(d.screen()))
		}
		d.tap("Записи")
	}
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "800"})
	papa.add(field{"Категория", "Подарки"}, field{"Сумма", "340"}, field{"Валюта", "THB"})
	header(papa, "-800,00 ₽0,00 $")
	setting(papa, "RUB")
	papa.choose("Основная валюта", "EUR")
	setting(papa, "EUR")

	exchange(papa, mama)
	setting(mama, "EUR")
	mama.tap("Добавить")
	if got := mama.value("Валюта"); got != "EUR" {
		t.Errorf("mama's first entry starts in %q, want the main currency", got)
	}
	mama.form(field{"Категория", "Кафе и рестораны"}, field{"Сумма", "8"})
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		header(d, "-8,00 €0,00 $")
		d.want(d.u.missing[0].String(), "В € без учёта 2 записей, в $ без учёта 3")
	}

	papa.fetchRates(time.Now().Format(time.DateOnly))
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} { // each of the three is 8 € and 10 $
		header(d, "-24,00 €-30,00 $")
		d.want(d.stat("Расходы", "Расходы"), "24,00 €", "30,00 $")
		d.want(texts(d.card("Темп расходов")), "24,00 €")
		d.look("больше 7 евро", "", "Найдено 3 · больше 7,00 € · потрачено 24,00 €")
		d.u.closeSearch()
		d.tapTile("Поиск")
		d.pill("больше 100") // sums usual in euros, not the 10 000 of roubles
		d.want(d.found(), "больше 100,00 €")
		d.u.closeSearch()
		d.tap("Настройки")
		d.tap("Как пользоваться")
		d.want(texts(d.screen()), "«бензин», «больше 100», «октябрь 2025»")
		d.tap("Записи")
	}
	two := mama.statRow("Баланс", "Баланс").MinSize().Height

	mama.choose("Основная валюта", "USD")
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		header(d, "-30,00 $")
		if got := d.stat("Баланс", "Баланс"); got != "Баланс | -30,00 $" {
			t.Errorf("Totals say %q, want the balance once", got)
		}
		if one := d.statRow("Баланс", "Баланс").MinSize().Height; one >= two {
			t.Errorf("the balance is %v high, in euros with its dollars %v: a blank line is left", one, two)
		}
		if got := d.facts("Продукты"); !strings.HasPrefix(got, "10,00 $ | 33%от всех") {
			t.Errorf("a tap on Groceries says %q, want their sum once", got)
		}
	}
	papa.restart()
	header(papa, "-30,00 $")

	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Категория", "Здоровье"}, field{"Сумма", "450"}, field{"Валюта", "RUB"})
	header(papa, "-450,00 ₽0,00 $")
	setting(papa, "RUB")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	papa.choose("Основная валюта", "EUR")
	papa.tap("Записи")
	if got, day := papa.tiles(), papa.rows()[0].box.cost.String(); !slices.Contains(got, "Здоровье 4,5") || day != "−4,5 €" { // a few euros keep their tenths
		t.Errorf("4,50 € shows as %q and %q", got, day)
	}
	papa.add(field{"Категория", "Здоровье"}, field{"Сумма", "0,30"}, field{"Валюта", "RUB"})
	papa.look("больше 5 евро", "", "Ничего не найдено · больше 5,00 €") // it has a rate, if it comes to no cent
	papa.u.closeSearch()
	papa.pickFamily("Без названия 3A3W")
	header(papa, "-30,00 $")
	setting(papa, "USD")
}

// TestE2ESavingsGoalSync: the share of income to save, picked in the settings of one device, is what the hamster goes by
// on all of the family's, and on none of another family's.
func TestE2ESavingsGoalSync(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	goal := func(d *device, want string, m mood) { // in the header, and in the settings beside the family's name
		t.Helper()
		d.wantMood(m, "Отложено 25%", "к концу месяца")
		d.tap("Настройки")
		row := find(d.screen(), func(r *menuRow) bool { return r.title == "Цель накоплений" })
		if row == nil || row.value.Text != want {
			t.Errorf("no goal of %s in the settings: %s", want, texts(d.screen()))
		}
		if home := find(d.screen(), func(r *menuRow) bool { return strings.HasPrefix(r.title, "Семья «") }); home == nil {
			t.Error("no family in the settings")
		} else if pet := find(home.body, func(*picture) bool { return true }); pet == nil || pet.image.Resource.Name() != hamsterIcon(m).Name() {
			t.Errorf("the family's hamster in the settings is not in mood %d", m)
		}
		d.tap("Как пользоваться")
		d.want(texts(d.screen()), "не меньше "+want+" дохода")
		d.tap("Записи")
	}
	papa.add(field{"Тип", "Доход"}, field{"Категория", "Зарплата"}, field{"Сумма", "1000"})
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "750"})
	goal(papa, "20%", moodPlus)

	papa.choose("Цель накоплений", "30%")
	goal(papa, "30%", moodNorm)
	exchange(papa, mama)
	goal(mama, "30%", moodNorm)

	if err := mama.u.store.SetGoal(now().Format("2006-01"), 25); err != nil { // as a newer version may offer
		t.Fatal(err)
	}
	exchange(papa, mama)
	goal(papa, "25%", moodPlus)
	papa.choose("Цель накоплений", "50%")
	papa.restart()
	goal(papa, "50%", moodNorm)

	papa.allFamilies()
	papa.tap("Добавить семью")
	papa.way("")
	papa.set(papa.item("Название семьи"), "Бабушка")
	papa.tap("Добавить")
	papa.add(field{"Тип", "Доход"}, field{"Категория", "Пенсия и пособия"}, field{"Сумма", "1000"})
	papa.add(field{"Категория", "Здоровье"}, field{"Сумма", "750"})
	goal(papa, "20%", moodPlus)
}

// TestE2EGoalLeavesPastMonths: another savings goal counts from the month it is picked in; the hamsters of the months before
// stay as they were. Each month here saves a quarter.
func TestE2EGoalLeavesPastMonths(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	quarter := func(month string) {
		t.Helper()
		clock(t, month+"-10")
		d.restart()
		d.add(field{"Тип", "Доход"}, field{"Дата", month + "-05"}, field{"Категория", "Зарплата"}, field{"Сумма", "1000"})
		d.add(field{"Дата", month + "-05"}, field{"Категория", "Продукты"}, field{"Сумма", "750"})
	}
	want := func(month string, m mood) {
		t.Helper()
		d.tap("Записи")
		d.showMonth(month)
		d.wantMood(m, "Отложено 25%")
	}
	quarter("2026-02")
	want("2026-02", moodPlus)
	quarter("2026-03")
	d.choose("Цель накоплений", "30%")
	want("2026-03", moodNorm)
	want("2026-02", moodPlus)
	quarter("2026-04")
	want("2026-04", moodNorm) // March's goal goes on
	d.choose("Цель накоплений", "10%")
	want("2026-04", moodPlus)
	want("2026-03", moodNorm)
	want("2026-02", moodPlus)
}

// TestE2EHistoryWithoutRates: the rate source began in March 2024. Roubles entered before leave the totals of a family that
// moves to another currency, and both the month and the trends over the years say so, not that a rate is on its way.
func TestE2EHistoryWithoutRates(t *testing.T) {
	test.NewTempApp(t)
	defer func(c string) { mainCurrency = c }(mainCurrency)
	clock(t, "2026-03-15")
	d := install(t, "Папа", family, "Русский")
	for _, date := range []string{"2023-05-10", "2024-03-01", "2026-03-10"} {
		d.add(field{"Дата", date}, field{"Категория", "Продукты"}, field{"Сумма", "800"}, field{"Валюта", "RUB"})
	}
	d.fetchRates("2026-03-10")
	const never = "курсов до 6 марта 2024 нет"
	years := func() string {
		t.Helper()
		d.showMonth("2026-03")
		d.tap("Итоги")
		d.u.showSection(sectionTrends)
		d.pill("Годы")
		return texts(d.u.sections[sectionTrends])
	}
	if got := years(); !strings.Contains(got, "на 2 400,00 ₽, считая с 2023") || strings.Contains(got, "Без учёта") {
		t.Errorf("in roubles the years say %q, want them whole", got)
	}
	d.choose("Основная валюта", "EUR")
	d.want(years(), "на 8,00 €, считая с 2023", "Без учёта 2 записей: "+never)
	d.showMonth("2023-05")
	d.want(d.u.missing[0].String(), "Без учёта 1 записи: "+never)
	d.want(d.facts("Продукты"), "800,00 RUB", never)
}

// TestE2EPaceSaysTheSameSum: a month of hundreds of thousands spent in baht reads the same to the kopeck under
// "Spending pace" as in the month's totals, and so does a usual month.
func TestE2EPaceSaysTheSameSum(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 3, 31, 20, 0, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")
	for _, month := range []string{"2026-02", "2026-03"} {
		for day, sum := range map[string]string{"-03": "31234,56", "-11": "28765,43", "-24": "33689,21"} {
			d.fetchRates(month + day)
			d.add(field{"Дата", month + day}, field{"Категория", "Продукты"}, field{"Сумма", sum}, field{"Валюта", "THB"})
		}
	}
	d.showMonth("2026-03")

	const sum = "220 445,18 ₽" // 93 689,20 ฿ at 34 ฿ and 80 ₽ to the dollar
	d.want(d.stat("Расходы", "Расходы"), sum)
	d.want(texts(d.card("Темп расходов")), "Март "+sum, "Обычно за месяц ≈ "+sum)
}

// TestE2EPaceComparesToTheKopeck: float64 adds up the same amounts to sums some 1e-11 ₽ apart when their order
// differs, and nothing on "Totals" may tell those apart.
func TestE2EPaceComparesToTheKopeck(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 3, 31, 20, 0, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")
	spend := func(date, sum, currency string) {
		d.fetchRates(date)
		d.add(field{"Дата", date}, field{"Категория", "Продукты"}, field{"Сумма", sum}, field{"Валюта", currency})
	}
	for _, e := range [][2]string{
		{"2026-02-03", "37815,95"}, {"2026-02-11", "38325,52"}, {"2026-02-24", "19728,52"},
		{"2026-03-03", "37815,95"}, {"2026-03-11", "19728,52"}, {"2026-03-24", "38325,52"},
	} {
		spend(e[0], e[1], "THB")
	}
	d.showMonth("2026-03")
	pace := texts(d.card("Темп расходов"))
	d.want(pace, "Осталось до обычных расходов0,00 ₽") // as much as in February, not over it
	if strings.Contains(pace, "к концу месяца") {
		t.Errorf("the month is over, yet its pace has a forecast: %q", pace)
	}

	spend("2026-01-05", "8150,89", "RUB")
	spend("2026-01-06", "1000", "RUB")
	d.showMonth("2026-01")
	day := find(d.card("Календарь расходов"), func(c *dayCell) bool { return c.day.Text == "6" })
	if day.sum.Text != "1к" {
		t.Errorf("a day of 1 000 ₽ reads %q, want 1к", day.sum.Text)
	}
}

// TestE2ENoGrowthOverPartOfAMonth: a month before the rate source began counts only its entries in RUB, so nothing is
// said to have grown since it.
func TestE2ENoGrowthOverPartOfAMonth(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2025-02-10")
	for _, date := range []string{"2024-02-10", "2025-02-10"} {
		d.add(field{"Дата", date}, field{"Категория", "Продукты"}, field{"Сумма", "2000"}, field{"Валюта", "RUB"})
	}
	d.showMonth("2025-02")
	for _, card := range []string{"Расходы", "С января"} {
		d.want(d.stat(card, "Расходы"), "за год 0%")
	}
	d.want(d.facts("Продукты"), "0%к прошлому\nгоду")
	for _, date := range []string{"2024-02-10", "2025-02-10"} {
		d.add(field{"Дата", date}, field{"Категория", "Продукты"}, field{"Сумма", "3400"}, field{"Валюта", "THB"})
	}
	d.showMonth("2025-02")
	if got := d.facts("Продукты"); !strings.Contains(got, "10 000,00 ₽") || strings.Contains(got, "к прошлому") {
		t.Errorf("a tap on Groceries says %q, want 10 000,00 ₽ and no change against 2 000 ₽ of a like month", got)
	}
	for _, card := range []string{"Расходы", "С января"} {
		if got := d.stat(card, "Расходы"); !strings.Contains(got, "10 000,00 ₽") || strings.Contains(got, "за год") {
			t.Errorf("%s says %q, want 10 000,00 ₽ and no change against 2 000 ₽ of a like month", card, got)
		}
	}
}

// TestE2EDynamics: the Totals page compares the month on screen with the month before and the same month a year ago,
// in total, since January and by category, sets its pace against the usual and charts what 12 months kept back. Entries synced from another device count too.
func TestE2EDynamics(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	for _, date := range []string{"2025-01-20", "2025-03-10", "2025-06-01", "2026-02-10", "2026-03-10"} {
		papa.fetchRates(date)
	}
	for _, date := range []string{"2026-02-10", "2026-03-10"} {
		papa.add(field{"Тип", "Доход"}, field{"Дата", date}, field{"Категория", "Зарплата"}, field{"Сумма", "10000"})
	}
	papa.add(field{"Дата", "2026-02-10"}, field{"Категория", "Продукты"}, field{"Сумма", "1000"})
	papa.add(field{"Дата", "2026-03-10"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	mama.add(field{"Дата", "2025-03-10"}, field{"Категория", "Продукты"}, field{"Сумма", "3000"})
	mama.add(field{"Дата", "2025-01-20"}, field{"Категория", "Транспорт"}, field{"Сумма", "500"})
	mama.add(field{"Дата", "2025-06-01"}, field{"Категория", "Транспорт"}, field{"Сумма", "10000"}) // after March: not in "since January"
	exchange(papa, mama)
	papa.showMonth("2026-03")

	papa.want(papa.stat("Расходы", "Расходы"), "1 500,00 ₽", "за месяц +50% · за год −50%") // more spent: pink
	if row, want := papa.stat("Расходы", "Продукты"), "Продукты | 1 500,00 ₽"; row != want {
		t.Errorf("Groceries' row says %q, want %q alone: the rest is a tap away", row, want)
	}
	papa.want(papa.facts("Продукты"), "1 500,00 ₽", "100%от всех", "+50%к прошлому\nмесяцу", "−50%к прошлому\nгоду")
	papa.want(texts(papa.card("Расходы")), "Чёрточка: прошлый месяц")
	papa.want(papa.stat("С января", "Расходы"), "2 500,00 ₽", "за год −29%") // 2 500 against 3 500
	income := papa.stat("Доходы", "Доходы")
	papa.want(income, "10 000,00 ₽", "за месяц 0%")
	if strings.Contains(income, "за год") {
		t.Errorf("income row shows %q, want no change against a year that earned nothing", income)
	}
	if c := find(papa.u.sections[sectionCategories], func(o fyne.CanvasObject) bool {
		r, ok := o.(*widget.RichText)
		return ok && r.String() == "за месяц +50% · за год −50%" && r.Segments[1].(*widget.TextSegment).Style.ColorName == colorNameExpense
	}); c == nil {
		t.Error("spending more than last month is not shown in the spending colour")
	}

	// What each of April 2025 to March 2026 kept back: June 2025 spent 10 000 with no income, the third month.
	balance := find(papa.card("Баланс по месяцам"), func(c *fyne.Container) bool { p, ok := c.Layout.(*plot); return ok && p.w == 12 })
	if balance == nil {
		t.Fatal("no chart of the balance by month")
	}
	var saved []float32
	for _, m := range balance.Layout.(*plot).marks {
		if m.x1 > m.x0 && m.y0 == 0 && m.x1-m.x0 == 1 { // a month's bar, not a hairline across the plot
			saved = append(saved, m.y1)
		}
	}
	if want := []float32{0, 0, -10000, 0, 0, 0, 0, 0, 0, 0, 9000, 8500}; !slices.Equal(saved, want) {
		t.Errorf("the bars of the balance = %v, want %v", saved, want)
	}
	// March against the months before that spent anything, February only; Groceries against February's.
	papa.want(texts(papa.card("Темп расходов")), "+50% к обычному месяцу", "Март 1 500,00 ₽", "Прошлые месяцы")
	groceries := find(papa.statRow("Расходы", "Продукты"), func(c *fyne.Container) bool { _, ok := c.Layout.(bulletLayout); return ok })
	if b := groceries.Layout.(bulletLayout); b.v != 1 || b.tick != float32(1000)/1500 {
		t.Errorf("Groceries bar %v, want full with February's tick at 2/3", b)
	}
	// All income, all spending and Groceries over October to March: only February and March have any, March spent the most.
	var cells []color.Color
	var shown []string
	var march *colorText
	walk(papa.card("Категории за полгода"), func(o fyne.CanvasObject) bool {
		if r, ok := o.(*canvas.Rectangle); ok && r.MinSize() == fyne.NewSize(0, 28) {
			cells = append(cells, r.FillColor)
		}
		if tx, ok := o.(*colorText); ok && tx.Text != "" {
			shown = append(shown, tx.Text)
			if tx.Text == "1,5к" {
				march = tx
			}
		}
		return false
	})
	empty := themeColor(theme.ColorNameInputBackground)
	if want := []color.Color{empty, empty, empty, empty, themeColor(heatColors[3]), themeColor(heatColors[4])}; len(cells) != 18 ||
		!slices.Equal(cells[:4], want[:4]) || cells[4] == empty || cells[4] != cells[5] || !slices.Equal(cells[6:12], want) || !slices.Equal(cells[12:], want) {
		t.Errorf("Groceries over 6 months = %v, want %v", cells, want)
	}
	papa.want(texts(papa.card("Категории за полгода")), "Продукты")
	papa.want(strings.Join(shown, " | "), "1,5к")
	if march == nil || march.Color != colorNameHeatInk {
		t.Errorf("March amount %v, want the darkest cell's text in the heat ink", march)
	}
	// March's calendar: the 10th spent the most, the 1st nothing; a tap on the 10th lists its entries, then opens them.
	cal := papa.card("Календарь расходов")
	day := func(n int) *dayCell { return find(cal, func(c *dayCell) bool { return c.day.Text == fmt.Sprint(n) }) }
	if c := day(10); c.bg.FillColor != themeColor(heatColors[4]) || c.sum.Text != "1,5к" {
		t.Errorf("March 10 is %v %q, want the darkest with 1,5к", c.bg.FillColor, c.sum.Text)
	}
	if c := day(1); c.bg.FillColor != themeColor(theme.ColorNameInputBackground) || c.onTap != nil {
		t.Error("March 1 has no entries, yet it is not grey or it opens")
	}
	test.Tap(day(10))
	papa.want(texts(papa.w.Canvas().Overlays().Top()), "Вторник, 10 мар", "Потрачено 1 500,00 ₽ · записей: 2", "Продукты", "Зарплата")
	papa.tap("Открыть в записях")
	if !papa.u.pages[0].Visible() || papa.w.Canvas().Overlays().Top() != nil {
		t.Error("Open in Entries did not close the day and show the Entries page")
	}
	if papa.card("Кто сколько тратит") != nil {
		t.Error("one person's spending is ranked")
	}

	// On March 12 March is still running: it is set against February 1–12 and March 1–12 a year ago,
	// and "since January" runs to the 12th in both years. Later days of those months stay out.
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 3, 12, 20, 0, 0, 0, time.Local) }
	for _, date := range []string{"2026-02-20", "2025-03-25"} {
		papa.fetchRates(date)
	}
	papa.add(field{"Дата", "2026-02-20"}, field{"Категория", "Продукты"}, field{"Сумма", "5000"})
	papa.add(field{"Дата", "2025-03-25"}, field{"Категория", "Продукты"}, field{"Сумма", "4000"})
	papa.want(papa.stat("Расходы", "Расходы"), "1 500,00 ₽", "за месяц +50% · за год −50%")
	papa.want(papa.facts("Продукты"), "1 500,00 ₽", "+50%к прошлому\nмесяцу на 12-е", "−50%к прошлому\nгоду на 12-е")
	papa.want(texts(papa.card("Расходы")), "Чёрточка: прошлый месяц на 12-е число")
	papa.want(papa.stat("С января", "Расходы"), "7 500,00 ₽", "за год +114%") // 1 000 + 5 000 + 1 500 against 500 + 3 000
	// March so far against February to the 12th, a usual month of February's 6 000 with 4 500 left for 19 days,
	// and on to March's forecast: 1 500 plus February's 5 000 after the 12th.
	papa.want(texts(papa.card("Темп расходов")), "Осталось до обычных расходов4 500,00 ₽",
		"Обычно за месяц ≈ 6 000,00 ₽≈ 236,84 ₽ в день до конца месяца", "+50% к обычному на 12-е", "Март 1 500,00 ₽", "к концу месяца ≈ 6 500,00 ₽")

	// Mama spends in March too: the family is ranked by what each spent.
	papa.fetchRates("2026-03-11")
	mama.add(field{"Дата", "2026-03-11"}, field{"Категория", "Продукты"}, field{"Сумма", "500"})
	exchange(papa, mama)
	papa.want(texts(papa.card("Кто сколько тратит")), "Папа | 1 500,00 ₽ | 75%", "Мама | 500,00 ₽ | 25%")

	// A day names what it spent only when it did, and says what still waits for a rate, in a line no wider than a phone.
	papa.fetchRates("2026-03-05")
	if err := papa.u.store.SaveRates("2026-03-07", map[string]float64{"RUB": 80}); err != nil { // no baht
		t.Fatal(err)
	}
	papa.add(field{"Тип", "Доход"}, field{"Дата", "2026-03-05"}, field{"Категория", "Зарплата"}, field{"Сумма", "10000"})
	papa.add(field{"Дата", "2026-03-06"}, field{"Категория", "Продукты"}, field{"Сумма", "700"}, field{"Валюта", "THB"})
	papa.add(field{"Дата", "2026-03-06"}, field{"Категория", "Продукты"}, field{"Сумма", "300"}, field{"Валюта", "RUB"}) // needs no rate in ₽
	papa.add(field{"Дата", "2026-03-07"}, field{"Категория", "Продукты"}, field{"Сумма", "700"}, field{"Валюта", "RUB"})
	papa.add(field{"Дата", "2026-03-07"}, field{"Категория", "Продукты"}, field{"Сумма", "100"}, field{"Валюта", "THB"})
	papa.w.Resize(fyne.NewSize(360, 640))
	for _, c := range []struct{ day, want string }{
		{"5", "Записей: 1"},
		{"6", "Потрачено 300,00 ₽ · записей: 2 · Без учёта 1 записи: курс ещё не загружен"},
		{"7", "Потрачено 700,00 ₽ · записей: 2 · Без учёта 1 записи: курс ещё не загружен"},
		{"10", "Потрачено 1 500,00 ₽ · записей: 2"},
	} {
		test.Tap(find(papa.card("Календарь расходов"), func(d *dayCell) bool { return d.day.Text == c.day }))
		top := papa.w.Canvas().Overlays().Top()
		if l := find(top, func(r *widget.RichText) bool { return r.String() == c.want }); l == nil {
			t.Errorf("March %s says %q, want the line %q", c.day, texts(top), c.want)
		} else if got, room := l.MinSize().Width, 360-2*theme.Padding(); got > room {
			t.Errorf("March %s asks for %v, wider than the phone's %v", c.day, got, room)
		}
		papa.tap("Закрыть")
	}
}

// TestE2EWeekStart: the device's weeks start on Monday, or on Sunday once its settings say so, in the spending
// calendar and in the date field alike. Weekends are red in both, but for a day on a deeper shade, where red sinks.
// The monthly box names the day the entry repeats on, following the date picked.
func TestE2EWeekStart(t *testing.T) {
	test.NewTempApp(t)
	defer func(w time.Weekday) { weekStart = w }(weekStart)
	d := install(t, "Папа", family, "Русский")
	for _, date := range []string{"2026-03-01", "2026-03-07"} {
		d.fetchRates(date)
	}
	d.add(field{"Дата", "2026-03-01"}, field{"Категория", "Продукты"}, field{"Сумма", "100"})  // a Sunday, palest
	d.add(field{"Дата", "2026-03-07"}, field{"Категория", "Продукты"}, field{"Сумма", "5000"}) // a Saturday, deepest
	red, ink, plain := theme.ColorNameError, colorNameHeatInk, theme.ColorNameForeground
	calendar := func(first string) {
		t.Helper()
		d.showMonth("2026-03")
		cal := d.card("Календарь расходов")
		d.wantWeek(cal, first)
		day := func(n int) *dayCell { return find(cal, func(c *dayCell) bool { return c.day.Text == fmt.Sprint(n) }) }
		for n, want := range map[int]fyne.ThemeColorName{1: red, 7: ink, 2: plain, 14: red} {
			if got := day(n).day.Color; got != want {
				t.Errorf("week from %s: March %d in %v, want %v", first, n, got, want)
			}
		}
	}
	calendar("Пн")

	d.choose("Неделя начинается", "с воскресенья")
	d.restart()
	calendar("Вс")

	d.tap(tr("Добавить"))
	test.Tap(find[*dateField](d.screen(), nil))
	pop := d.screen()
	d.wantWeek(pop, "Вс")
	for day := d.u.month; day.Month() == d.u.month.Month(); day = day.AddDate(0, 0, 1) { // March, on screen
		c := find(pop, func(c *dayCell) bool { return c.day.Text == fmt.Sprint(day.Day()) })
		if want := map[bool]fyne.ThemeColorName{false: plain, true: red}[weekend(day.Weekday())]; day.Day() != 1 && c.day.Color != want { // the 1st picked
			t.Errorf("the date field shows %s in %v, want %v", day.Format(time.DateOnly), c.day.Color, want)
		}
	}
	test.Tap(find(pop, func(c *dayCell) bool { return c.day.Text == "1" }))
	d.set(d.item("Дата"), "2026-03-15")
	if c := find[*check](d.screen(), nil); c.Text != "Повторять каждое 15-е" {
		t.Errorf("monthly box says %q, want the 15th named", c.Text)
	}
	d.form(field{"Категория", "Аренда"}, field{"Сумма", "50000"})
	d.showMonth("2026-03")
	d.wantRow("Аренда", "15 мар")
}

// TestE2EThemeSwitch: when the system goes from light to dark, every text already on screen gets its dark colour. A
// drawn text is reused on a real screen while its Color is the same value, so the value has to change with the look.
func TestE2EThemeSwitch(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	for i, date := range []string{"2025-12-05", "2026-01-05", "2026-02-05", "2026-03-05", "2026-03-06"} { // cells of several shades
		d.add(field{"Категория", "Продукты"}, field{"Сумма", strconv.Itoa(100 * (i + 1))}, field{"Дата", date})
	}
	d.add(field{"Категория", "Ёлки"}, field{"Сумма", "50"}, field{"Дата", "2026-03-06"}) // no icon: its first letter
	d.showMonth("2026-03")

	seen := map[string]bool{}
	for _, open := range []func(){
		func() { d.tap("Записи") },
		func() { d.tap("Итоги") },
		func() { d.tap("Добавить") },
		func() { test.Tap(find[*dateField](d.screen(), nil)) },
	} {
		test.ApplyTheme(t, variantTheme{v: theme.VariantLight})
		open()
		was, light := map[*canvas.Text]color.Color{}, map[*canvas.Text]color.Color{}
		look := func(visit func(*canvas.Text)) {
			for _, o := range append([]fyne.CanvasObject{d.w.Content()}, d.w.Canvas().Overlays().List()...) {
				walk(o, func(o fyne.CanvasObject) bool {
					if tx, ok := o.(*canvas.Text); ok && tx.Text != "" {
						visit(tx)
					}
					return false
				})
			}
		}
		look(func(tx *canvas.Text) { was[tx], light[tx] = tx.Color, color.NRGBAModel.Convert(tx.Color) })
		test.ApplyTheme(t, variantTheme{v: theme.VariantDark})
		look(func(tx *canvas.Text) {
			if was[tx] == nil || color.NRGBAModel.Convert(tx.Color) == light[tx] {
				return // new, or alike in both themes
			}
			seen[tx.Text] = true
			if tx.Color == was[tx] {
				t.Errorf("%q keeps its light drawing in the dark theme", tx.Text)
			}
		})
	}
	for _, s := range []string{"Записи", "Продукты", "Ё", "Доход", "Расход", "Мар", "Пн", "15"} {
		if !seen[s] {
			t.Errorf("no text %q was there to switch", s)
		}
	}
}

// TestE2ETheme: a theme picked in the device's settings repaints the whole window at once, just as it looks after a
// restart, whatever the system's theme is, tells the phone's bars, and goes back to the system's when asked.
func TestE2ETheme(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, variantTheme{v: theme.VariantDark}) // the system's
	defer func(c string, p func(_, _ string)) { themeChoice, PaintBars = c, p }(themeChoice, PaintBars)
	var bars []string
	PaintBars = func(clock, buttons string) { bars = append(bars, clock+" "+buttons) }

	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	shots := func() (all []image.Image) {
		for _, page := range []string{"Записи", "Итоги", "Настройки"} {
			d.tap(page)
			d.w.Resize(fyne.NewSize(520, 699)) // the test canvas lays out again only when resized
			d.w.Resize(fyne.NewSize(520, 700))
			all = append(all, d.w.Canvas().Capture())
		}
		return all
	}
	system := shots()
	for _, c := range []struct {
		name string
		v    int // its column of palette
	}{{"Светлая", 0}, {"Тёмная", 1}, {"Как в системе", 1}} {
		d.choose("Тема", c.name)
		now := shots()
		if got, want := color.NRGBAModel.Convert(now[2].At(2, 400)), palette[theme.ColorNameBackground][c.v]; got != want {
			t.Errorf("%s: the settings' background is %v, want %v", c.name, got, want)
		}
		if same := reflect.DeepEqual(now[:2], system[:2]); same != (c.v == 1) { // the settings name the theme picked
			t.Errorf("%s: looks like the system's dark theme: %v", c.name, same)
		}
		themeChoice = "" // a new process has yet to read it
		d.restart()
		if !reflect.DeepEqual(shots(), now) {
			t.Errorf("%s: looks different after a restart", c.name)
		}
	}
	if want := []string{"light light", "light light", "dark dark", "dark dark", " "}; !slices.Equal(bars, want) {
		t.Errorf("the phone's bars were told %q, want %q", bars, want)
	}
}

// TestE2EHeaderEdges: the header runs to the window's edges and, on a phone, on under its clock, which is white there in a
// light theme too. That strip stays with the page scrolled down, goes on Settings, and darkens under a dialog.
func TestE2EHeaderEdges(t *testing.T) {
	test.NewTempApp(t)
	defer func(c string, p func(_, _ string)) { themeChoice, PaintBars = c, p }(themeChoice, PaintBars)
	var bars string
	PaintBars = func(clock, buttons string) { bars = clock + "/" + buttons }

	d := newDevice(t)
	d.edges = &edges{top: clockHeight}
	d.launch()
	want := func(when, clock string, strip ...fyne.ThemeColorName) {
		t.Helper()
		got := d.u.edges[0].FillColor.(edgeColor).layers()
		if !slices.Equal(got, strip) || bars != clock || !d.u.edges[0].Visible() {
			t.Errorf("%s: the strip under the clock is %q and the bars %q, want %q and %q", when, got, bars, strip, clock)
		}
	}
	const blue, shade = colorNameHeroTop, theme.ColorNameShadow
	want("welcome", "dark/", blue, shade)
	d.way("")
	d.set(d.item(tr("Пользователь")), "Папа")
	d.set(d.item(tr("Язык")), "Русский")
	d.tap(tr("Начать"))
	want("no entries", "dark/", blue)
	for range 12 {
		d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	}
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	d.w.Resize(fyne.NewSize(520, 400)) // both pages are longer
	for _, page := range []string{"Записи", "Итоги"} {
		d.tap(page)
		if pos, size := at(d.u.bar), d.u.bar.Size(); pos != (fyne.Position{}) || size.Width != 520 {
			t.Errorf("%s: the header is %v wide at %v, want all 520 from the corner", page, size.Width, pos)
		}
		if pos, size := at(d.u.edges[0]), d.u.edges[0].Size(); pos != fyne.NewPos(0, -clockHeight) || size != fyne.NewSize(520, clockHeight) {
			t.Errorf("%s: the strip is %v at %v, want it over the whole width above the header", page, size, pos)
		}
		want(page, "dark/", blue)
		d.u.pages[d.u.page].ScrollToBottom()
		if d.u.pages[d.u.page].Offset.Y == 0 {
			t.Errorf("%s has nothing to scroll", page)
		}
		want(page+", scrolled down", "dark/", blue)
	}
	d.tap("Настройки")
	want("settings", "/")
	d.choose("Тема", "Светлая")
	want("settings, light", "light/light")
	d.tap("Записи")
	want("light", "dark/light", blue)

	d.open("Продукты")
	want("an entry's form", "dark/light", blue, shade)
	test.Tap(find(d.screen(), func(b *widget.Button) bool { return b.Icon != nil && strings.Contains(b.Icon.Name(), "delete") }))
	want("a question over it", "dark/light", blue, shade, shade)
	d.tap("Нет")
	want("the question answered", "dark/light", blue, shade)
	d.key(fyne.KeyEscape)
	want("the form closed", "dark/light", blue)
}

// TestE2EHeaderBesideCamera: with the phone on its side the header's blue runs on beside the camera, on either side, and
// scrolls there with its page, while all the rest keeps clear of it. A form darkens that strip and the one under the dock.
func TestE2EHeaderBesideCamera(t *testing.T) {
	test.NewTempApp(t)
	d := newDevice(t)
	d.edges = &edges{top: clockHeight, left: 50, bottom: 16}
	d.launch()
	d.way("")
	d.set(d.item(tr("Пользователь")), "Папа")
	d.set(d.item(tr("Язык")), "Русский")
	d.tap(tr("Начать"))
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})
	d.add(field{"Категория", "Транспорт"}, field{"Сумма", "5"}, field{"Валюта", "USD"}) // no rate yet, which has a line of its own
	d.w.Resize(fyne.NewSize(700, 300))

	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	for _, camera := range []edges{{top: clockHeight, left: 50, bottom: 16}, {top: clockHeight, right: 50, bottom: 16}} {
		*d.edges = camera
		d.w.Content().Refresh() // as Fyne does on a phone turned over, whose window keeps its size
		left, right := -camera.left, 700+camera.right
		across := func(what string, o fyne.CanvasObject, from, to float32) {
			t.Helper()
			if x := at(o).X; x != from || x+o.Size().Width != to {
				t.Errorf("%+v: %s runs from %v to %v, want %v to %v", camera, what, x, x+o.Size().Width, from, to)
			}
		}
		clear := func(what string, o fyne.CanvasObject) {
			t.Helper()
			if x := at(o).X; x < 0 || x+o.Size().Width > 700 {
				t.Errorf("%+v: %s runs from %v to %v, under the camera", camera, what, x, x+o.Size().Width)
			}
		}
		for i, page := range []string{"Записи", "Итоги", "Настройки"} {
			d.tap(page)
			clear("what is on "+page, []fyne.CanvasObject{d.u.list, d.u.sections[d.u.section], d.u.view}[i])
			if i < 2 {
				across(page+", the month", d.u.bar, left, right)
			}
			across(page, d.u.pages[i], left, right)
		}
		d.tap("Записи")
		across("the header", d.u.hero, left, right)
		across("the strip under the clock", d.u.edges[0], left, right)
		clear("the month's name", d.u.monthName)
		clear("the balance", d.u.balance)
		clear("the line about rates", d.u.missing[0])
		y := at(d.u.hero).Y
		d.u.pages[0].ScrollToOffset(fyne.NewPos(0, 40))
		if now := at(d.u.hero).Y; now != y-40 {
			t.Errorf("%+v: the header went from %v to %v with the page scrolled by 40", camera, y, now)
		}
		d.u.pages[0].ScrollToTop()

		shaded := func(when string, want ...fyne.ThemeColorName) {
			t.Helper()
			for i, e := range d.u.edges[1:] {
				if got := e.FillColor.(edgeColor).layers(); !slices.Equal(got, want) {
					t.Errorf("%+v, %s: edge %d is painted %q, want %q", camera, when, i+1, got, want)
				}
			}
		}
		shaded("no form")
		d.open("Продукты")
		shaded("a form", theme.ColorNameShadow)
		d.key(fyne.KeyEscape)
		if pos, size := at(d.u.edges[1]), d.u.edges[1].Size(); pos != fyne.NewPos(left, 300) || size != fyne.NewSize(right-left, 16) {
			t.Errorf("%+v: the strip under the dock is %v at %v, want it as wide as the screen", camera, size, pos)
		}
		side := d.u.edges[2]
		if camera.right > 0 {
			side = d.u.edges[3]
		}
		if size := side.Size(); size != fyne.NewSize(50, 300) || !side.Visible() {
			t.Errorf("%+v: the strip beside the camera is %v, want 50 wide and as tall as the window", camera, size)
		}
	}
}

// TestE2EEscape: Escape, and Back on a phone, closes what is on top as its own Cancel does, whichever field has the focus, and leaves alone
// what has no Cancel.
func TestE2EEscape(t *testing.T) {
	test.NewTempApp(t)
	fresh := newDevice(t)
	fresh.launch()
	fresh.key(fyne.KeyEscape)
	if fresh.w.Canvas().Overlays().Top() == nil {
		t.Error("Escape closed the first-run settings, and nothing works without them")
	}

	d := install(t, "Папа", family, "Русский")
	top := func() fyne.CanvasObject { return d.w.Canvas().Overlays().Top() }
	today := time.Now().Format(time.DateOnly)
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"})

	d.tap(tr("Добавить"))
	form := top()
	date := d.item("Дата").(*dateField)
	test.Tap(date)
	if top() == form {
		t.Fatal("no calendar open")
	}
	d.key(fyne.KeyEscape)
	if top() != form || date.date != today {
		t.Errorf("Escape in the calendar left %q on top and the date %s, want the form and %s", texts(top()), date.date, today)
	}
	d.set(d.item("Категория"), "Такси")
	d.set(d.item("Сумма"), "500")
	d.key(fyne.KeyEscape)
	if top() != nil {
		t.Fatalf("Escape left the form open: %s", texts(top()))
	}
	d.wantNoRow("Такси")

	d.open("Продукты")
	d.set(d.item("Сумма"), "999")
	d.key(fyne.KeyEscape)
	d.wantRow("Продукты", "100,00")

	for _, label := range []string{"Дата", "Категория", "Сумма", "Валюта", "Заметка", "monthly"} {
		for _, key := range []fyne.KeyName{fyne.KeyEscape, mobile.KeyBack} {
			d.tap(tr("Добавить"))
			o := fyne.Focusable(find[*check](d.screen(), nil))
			if label != "monthly" { // the box stands under the form
				o = d.item(label).(fyne.Focusable)
			}
			d.w.Canvas().Focus(o)
			if d.w.Canvas().Focused() != o {
				t.Fatalf("field %q did not take the focus", label)
			}
			d.key(key)
			if top() != nil {
				t.Fatalf("%s in the field %q left the form open", key, label)
			}
		}
	}

	window := d.w.Canvas().OnTypedKey()
	var got fyne.KeyName
	d.w.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) { got = e.Name; window(e) })
	d.w.Canvas().Focus(d.u.search)
	d.key(mobile.KeyBack)
	if got != mobile.KeyBack {
		t.Error("the search field kept Back to itself, so a phone cannot leave the app")
	}
	d.w.Canvas().Unfocus()

	test.TapSecondary(d.rows()[0].box)
	d.key(fyne.KeyEscape)
	if top() != nil {
		t.Errorf("Escape left the question open: %s", texts(top()))
	}
	d.wantRow("Продукты", "100,00")

	release := make(chan struct{})
	d.u.behindProgress("", func() func() {
		<-release
		return func() { d.u.showError(errors.New("no such file")) }
	})
	d.key(fyne.KeyEscape)
	if top() == nil {
		t.Error("Escape closed the progress dialog over work still running")
	}
	close(release)
	d.u.parsing.Wait()
	d.key(fyne.KeyEscape)
	if top() != nil {
		t.Errorf("Escape left the error open: %s", texts(top()))
	}
}

// key presses a key as Fyne's drivers do: the widget in focus gets it, and the window only with none.
func (d *device) key(name fyne.KeyName) {
	e := &fyne.KeyEvent{Name: name}
	if f := d.w.Canvas().Focused(); f != nil {
		f.TypedKey(e)
	} else if typed := d.w.Canvas().OnTypedKey(); typed != nil {
		typed(e)
	}
}

// wantWeek fails unless the weekday names in o start on first, Saturday and Sunday red.
func (d *device) wantWeek(o fyne.CanvasObject, first string) {
	d.t.Helper()
	var names []string
	walk(o, func(c fyne.CanvasObject) bool {
		if l, ok := c.(*canvas.Text); ok && slices.Contains(weekdayShort, l.Text) {
			names = append(names, l.Text)
			if weekend := l.Text == "Сб" || l.Text == "Вс"; weekend != (l.Color == theme.Color(theme.ColorNameError)) {
				d.t.Errorf("%s in %v", l.Text, l.Color)
			}
		}
		return false
	})
	if len(names) != 7 || names[0] != first {
		d.t.Errorf("weekdays %v, want 7 from %s", names, first)
	}
}

// TestE2EFactsOnAPhone: the window of a category that spent hundreds of times what it did is no wider than a phone, and
// says no "0,00 $" for roubles without a rate yet.
func TestE2EFactsOnAPhone(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the width
	d := install(t, "Папа", family, "Русский")
	for date, sum := range map[string]string{"2025-04-10": "60", "2026-03-10": "60", "2026-04-10": "90000"} {
		d.add(field{"Дата", date}, field{"Категория", "Продукты"}, field{"Сумма", sum})
	}
	d.w.Resize(fyne.NewSize(360, 640))
	d.showMonth("2026-04")
	s := d.facts("Продукты")
	d.want(s, "90 000,00 ₽", ">999%к прошлому\nмесяцу", ">999%к прошлому\nгоду")
	if strings.Contains(s, "$") {
		t.Errorf("April says %s, want no dollars without a rate", s)
	}
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	if got, room := d.w.Canvas().Overlays().Top().MinSize().Width, 360-2*theme.Padding(); got > room {
		t.Errorf("the window with three tiles needs %v, a phone has %v", got, room)
	}
}

// TestE2EFactsLeaveOut: a category's window says which of its entries have no rate yet, as today's never do, and a
// note's row shows no dollars rather than a part of them.
func TestE2EFactsLeaveOut(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the width
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2026-04-10")
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Жильё"}, field{"Сумма", "900000"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "800"}, field{"Заметка", "Makro"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "160"}, field{"Заметка", "Lotus"})
	d.showMonth("2026-04")
	if s := d.facts("Продукты"); strings.Contains(s, "без учёта") {
		t.Errorf("the window says %s, want nothing left out", s)
	}
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Продукты"}, field{"Сумма", "80"}, field{"Заметка", "Makro"})
	d.showMonth("2026-04")
	s := d.facts("Продукты")
	d.want(s, "1 040,00 ₽", "12,00 $ без учёта 1 записи", "<1%", "880,00 ₽", "2,00 $")
	if strings.Contains(s, "10,00 $") {
		t.Errorf("the window says %s, want no dollars for a part of Makro", s)
	}
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Продукты"}, field{"Сумма", "500"}, field{"Валюта", "THB"})
	d.showMonth("2026-04")
	d.w.Resize(fyne.NewSize(360, 640))
	d.want(d.facts("Продукты"), "1 040,00 ₽", "12,00 $", "В ₽ без учёта 1 записи, в $ без учёта 2")
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	if got, room := d.w.Canvas().Overlays().Top().MinSize().Width, 360-2*theme.Padding(); got > room {
		t.Errorf("the window needs %v, a phone has %v", got, room)
	}
}

// TestE2EDayFeed: the entries stand under a line for each day with its name and what it cost, in the currencies
// entered while a rate is missing. A long press asks before it deletes, a tap on the line does nothing, and the form of
// an entry deletes it too: a "No" keeps the form with what was typed.
func TestE2EDayFeed(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the widths
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 4, 11, 20, 0, 0, 0, time.Local) }
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2026-04-10")
	d.fetchRates("2026-04-06")
	d.add(field{"Дата", "2026-04-06"}, field{"Категория", "Продукты"}, field{"Сумма", "999,60"})
	d.add(field{"Дата", "2026-04-06"}, field{"Категория", "Транспорт"}, field{"Сумма", "20"}, field{"Валюта", "USD"})
	d.add(field{"Тип", "Доход"}, field{"Дата", "2026-04-08"}, field{"Категория", "Зарплата"}, field{"Сумма", "5000"}, field{"Валюта", "RUB"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "50"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Продукты"}, field{"Сумма", "600"}, field{"Валюта", "THB"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Продукты"}, field{"Сумма", "30"}, field{"Валюта", "RUB"})
	d.showMonth("2026-04")
	d.w.Resize(fyne.NewSize(360, 1200))
	days := func() (out []string) {
		for _, r := range d.rows() {
			if r.box.day.Visible() {
				out = append(out, strings.TrimSpace(r.box.name.String()+" "+r.box.cost.String()))
			}
		}
		return out
	}
	want := []string{"Сегодня −30,00 RUB − 600,00 THB", "Вчера −50 ₽", "8 апр, среда", "6 апр, понедельник −2 600 ₽"}
	if got := days(); !slices.Equal(got, want) {
		t.Errorf("the days say %q, want %q", got, want)
	}

	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	top := func() string { return texts(d.w.Canvas().Overlays().Top()) }
	first := d.rows()[0].box
	test.TapCanvas(d.w.Canvas(), at(first.day).AddXY(60, 10))
	if s := top(); s != "" {
		t.Errorf("a tap on a day's line opens %s", s)
	}
	test.TapSecondaryAt(first, fyne.NewPos(60, 10))
	d.want(top(), "Удалить запись?", "30,00 RUB")
	d.tap("Нет")
	d.delete("Зарплата")
	d.wantNoRow("Зарплата")
	if got := days(); len(got) != 3 {
		t.Errorf("with the salary gone the days are %q, want its day gone too", got)
	}

	d.open("Транспорт")
	d.set(d.item("Заметка"), "такси")
	bin := func() *formButton {
		return find(d.w.Canvas().Overlays().Top(), func(b *formButton) bool { return b.Icon != nil && strings.Contains(b.Icon.Name(), "delete") })
	}
	title := find(d.w.Canvas().Overlays().Top(), func(l *widget.Label) bool { return l.Text == "Изменить запись" })
	if b := bin(); at(b).X < at(title).X+title.MinSize().Width || at(b).Y < at(title).Y || at(b).X+b.Size().Width > 360 {
		t.Errorf("the form's delete button is at %v, the title at %v", at(b), at(title))
	}
	test.TapCanvas(d.w.Canvas(), at(bin()).AddXY(18, 18))
	d.want(top(), "Удалить запись?", "20,00 USD")
	d.tap("Нет")
	if got := d.value("Заметка"); got != "такси" {
		t.Errorf("after a No the form's note is %q, want it as typed", got)
	}
	test.Tap(bin())
	d.tap("Да")
	if s := top(); s != "" {
		t.Errorf("the entry is deleted, yet its form is still open: %s", s)
	}
	d.wantNoRow("Транспорт")
	d.tap(tr("Добавить"))
	if bin() != nil {
		t.Error("the form of a new entry offers to delete it")
	}
}

// TestE2EShelf: the month's spending categories stand over the entries as tiles, biggest first; a tap lists one alone,
// another tap all again, in the next month too. The search opens in the shelf's place and closes on ✕, Escape or Back.
func TestE2EShelf(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2026-04-10")
	d.add(field{"Дата", "2026-05-02"}, field{"Категория", "Жильё"}, field{"Сумма", "100"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "800"}, field{"Заметка", "Makro"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "1200,40"})
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Кафе и рестораны"}, field{"Сумма", "3000"}, field{"Заметка", "Makro"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Дети"}, field{"Сумма", "90"}, field{"Валюта", "THB"})
	d.add(field{"Тип", "Доход"}, field{"Дата", "2026-04-10"}, field{"Категория", "Зарплата"}, field{"Сумма", "9000"})
	d.showMonth("2026-04")
	want := func(rows int, tiles ...string) {
		t.Helper()
		if got := d.tiles(); !slices.Equal(got, tiles) || len(d.rows()) != rows {
			t.Errorf("the shelf is %q over %d rows, want %q over %d", got, len(d.rows()), tiles, rows)
		}
		if d.u.scopeRow.Visible() || d.u.found.Visible() {
			t.Error("the tile picked shows, and so does its chip or sum")
		}
	}
	cafe := d.tiles()[1]
	if !strings.HasPrefix(cafe, "Кафе") || !strings.HasSuffix(cafe, "… 3 000") {
		t.Errorf("the biggest category's tile says %q, want it cut and 3 000", cafe)
	}
	want(5, "Поиск", cafe, "Продукты 2 000", "Дети 90,00 THB")
	d.tapTile("Продукты")
	want(2, "Поиск", cafe, "[Продукты 2 000]", "Дети 90,00 THB")
	d.tapTile("Дети")
	want(1, "Поиск", cafe, "Продукты 2 000", "[Дети 90,00 THB]")
	d.tapTile("Дети")
	want(5, "Поиск", cafe, "Продукты 2 000", "Дети 90,00 THB")
	d.tapTile("Продукты")
	d.showMonth("2026-05")
	want(0, "Поиск", "Жильё 100", "[Продукты 0]")
	d.showMonth("2026-04")

	// The search looks inside the category picked, which its chip says meanwhile.
	d.tapTile("Поиск")
	if d.u.shelfRow.Visible() || !d.u.search.Visible() || d.w.Canvas().Focused() != d.u.search || d.u.scopeChip.Text != "Продукты" || !d.u.scopeRow.Visible() {
		t.Errorf("the search tile: shelf %t, search %t, chip %t %q", d.u.shelfRow.Visible(), d.u.search.Visible(), d.u.scopeRow.Visible(), d.u.scopeChip.Text)
	}
	test.Type(d.u.search, "makro")
	if len(d.rows()) != 1 || !strings.Contains(d.found(), "Найдено 1 · потрачено 800,00 ₽") {
		t.Errorf("makro in the groceries: %d rows, %q", len(d.rows()), d.found())
	}
	test.Tap(d.u.scopeChip)
	if len(d.rows()) != 2 {
		t.Errorf("makro anywhere: %d rows, want 2", len(d.rows()))
	}
	for _, closeIt := range []func(){func() { test.Tap(d.u.search.ActionItem.(*widget.Button)) }, func() { d.key(mobile.KeyBack) }, func() { d.w.Canvas().Unfocus(); d.key(fyne.KeyEscape) }} {
		closeIt()
		if !d.u.shelfRow.Visible() || d.u.search.Visible() || d.u.search.Text != "" || d.w.Canvas().Focused() != nil {
			t.Errorf("the search does not close: %q", d.u.search.Text)
		}
		want(5, "Поиск", cafe, "Продукты 2 000", "Дети 90,00 THB")
		d.tapTile("Поиск")
		test.Type(d.u.search, "makro")
	}
}

// TestE2ERatelessCategory: a category none of whose entries has a rate yet is on Totals all the same, last and in its
// own currency; its window says why, can edit it, and turns into the usual one once the rate comes.
func TestE2ERatelessCategory(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates("2026-04-10")
	d.add(field{"Дата", "2026-04-10"}, field{"Категория", "Продукты"}, field{"Сумма", "800"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Рыбалка"}, field{"Сумма", "400"}, field{"Валюта", "THB"}, field{"Заметка", "Наживка"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Рыбалка"}, field{"Сумма", "200"}, field{"Валюта", "THB"})
	d.add(field{"Дата", "2026-04-11"}, field{"Категория", "Рыбалка"}, field{"Сумма", "20"}, field{"Валюта", "EUR"})
	d.add(field{"Тип", "Доход"}, field{"Дата", "2026-04-11"}, field{"Категория", "Зарплата"}, field{"Сумма", "50"}, field{"Валюта", "USD"})
	d.showMonth("2026-04")
	d.tap("Итоги")
	rows := func() (out []string) {
		walk(d.u.sections[sectionCategories], func(o fyne.CanvasObject) bool {
			if a, ok := o.(*tapArea); ok && strings.ContainsAny(texts(a), "₽|") { // not a day of the calendar
				out = append(out, texts(a))
			}
			return false
		})
		return out
	}
	const shops, notes = " | По магазинам, месяцам и годам", " | По заметкам, месяцам и годам"
	want := []string{"Расходы | 800,00 ₽ | 10,00 $" + shops, "Продукты | 800,00 ₽", "Рыбалка | 20,00 EUR + 600,00 THB", "Доходы | 0,00 ₽ | 0,00 $" + notes, "Зарплата | 50,00 USD"}
	if got := rows(); !slices.Equal(got, want) {
		t.Errorf("Totals list %q, want %q", got, want)
	}
	s := d.facts("Рыбалка")
	d.want(s, "20,00 EUR + 600,00 THB", "курс ещё не загружен", "Наживка | 400,00 THB | записей: 1", "Без заметки | 20,00 EUR + 200,00 THB", "[Изменить]")
	if strings.ContainsAny(s, "%₽$") {
		t.Errorf("the window says %s, want nothing worked out without a rate", s)
	}
	d.fetchRates("2026-04-11")
	want = []string{"Расходы | 4 211,76 ₽ | 52,65 $" + shops, "Рыбалка | 3 411,76 ₽", "Продукты | 800,00 ₽", "Доходы | 4 000,00 ₽ | 50,00 $" + notes, "Зарплата | 4 000,00 ₽"}
	if got := rows(); !slices.Equal(got, want) {
		t.Errorf("with the rate Totals list %q, want %q", got, want)
	}
}

// TestE2ENotes: where the groceries went, Makro or Lotus. The note field offers the category's notes, the Entries
// page finds entries by note, category or author with what they add up to, and a category on Totals splits by note,
// in any letter case, a tap on a note finding its entries.
func TestE2ENotes(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates(time.Now().Format(time.DateOnly))
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1000"}, field{"Заметка", "Makro"})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "500"}, field{"Заметка", "MAKRO "})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "300"}, field{"Заметка", "Lotus"})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "200"})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "400"}, field{"Заметка", "Debit Card Spending: Ref Code EDC64511 MAKRO"})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "300"}, field{"Заметка", "PMT FOR GOODS: MAKRO"})
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "50"}, field{"Заметка", "Покупка 12345 (KITTI)"}) // reads as a shop only without its code
	d.add(field{"Категория", "Прочее"}, field{"Сумма", "100"}, field{"Заметка", "Debit Card Spending: Ref Code EDC64511 MAKRO"})
	d.add(field{"Категория", "Кафе и рестораны"}, field{"Сумма", "700"}, field{"Заметка", "Ёлки-палки"})
	// Another month of the same year, for the year switch on Totals: the form's calendar pages over to it, and the
	// year's sums need a rate on its day too.
	other := d.u.month.AddDate(0, 1, 0)
	if other.Year() != d.u.month.Year() { // December has no month after it in its year
		other = d.u.month.AddDate(0, -1, 0)
	}
	otherDate := other.Format("2006-01") + "-15"
	d.fetchRates(otherDate)
	d.add(field{"Дата", otherDate}, field{"Категория", "Продукты"}, field{"Сумма", "900"}, field{"Заметка", "Makro"})

	d.tap(tr("Добавить"))
	d.set(d.item("Категория"), "Продукты")
	note := d.item("Заметка").(*selectEntry)
	test.Tap(note.ActionItem.(fyne.Tappable))
	d.pick("Makro")
	if note.Text != "Makro" {
		t.Errorf("note %q after picking Makro", note.Text)
	}
	d.set(d.item("Категория"), "Кафе и рестораны")
	test.Tap(note.ActionItem.(fyne.Tappable))
	if m := find[*widget.PopUpMenu](d.screen(), nil); m == nil || len(m.Items) != 1 || find(m, func(c *canvas.Text) bool { return c.Text == "Ёлки-палки" }) == nil {
		t.Error("a café's note field does not offer only its own note")
	}
	d.w.Canvas().Overlays().Top().Hide()
	d.tap(tr("Отмена"))

	search := func(q string, rows int, found string) {
		t.Helper()
		d.set(d.u.search, q)
		if got := len(d.rows()); got != rows {
			t.Errorf("search %q shows %d entries, want %d", q, got, rows)
		}
		if d.u.found.Visible() != (found != "") || found != "" && d.found() != found {
			t.Errorf("search %q says %q, want %q", q, d.found(), found)
		}
	}
	search("makro", 5, "Найдено 5 · потрачено 2 300,00 ₽")
	search("Покупка (KITTI)", 1, "Найдено 1 · потрачено 50,00 ₽") // as its row on Totals says it
	search("елки", 1, "Найдено 1 · потрачено 700,00 ₽")           // ё typed as е
	search("кафе", 1, "Найдено 1 · потрачено 700,00 ₽")
	search("Папа", 9, "Найдено 9 · потрачено 3 550,00 ₽")
	search("Bangkok", 0, "Ничего не найдено")
	search("", 9, "")

	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	d.want(strings.ReplaceAll(texts(d.screen()), "MAKRO | 2 200", "Makro | 2 200"), "Продукты · ", "Makro | 2 200,00 ₽ | записей: 4",
		"Lotus | 300,00 ₽ | записей: 1", "Покупка (KITTI) | 50,00 ₽ | записей: 1", "Без заметки | 200,00 ₽ | записей: 1")
	if s := texts(d.screen()); strings.Index(s, "akro | 2 200,00 ₽") > strings.Index(s, "Lotus") ||
		strings.Index(s, "Lotus") > strings.Index(s, "KITTI") || strings.Index(s, "KITTI") > strings.Index(s, "Без заметки") {
		t.Errorf("notes not by amount, the bare ones last: %s", s)
	}
	test.Tap(find(d.screen(), func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Lotus") }))
	if !d.u.pages[0].Visible() || d.u.search.Text != "" || !d.u.scopeRow.Visible() || d.u.scopeChip.Text != "Продукты · Lotus" || len(d.rows()) != 1 {
		t.Errorf("a tap on Lotus shows page 0 %t, search %q, chip %t %q, %d rows", d.u.pages[0].Visible(), d.u.search.Text, d.u.scopeRow.Visible(), d.u.scopeChip.Text, len(d.rows()))
	}
	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	test.Tap(find(d.screen(), func(a *tapArea) bool {
		return strings.HasPrefix(texts(a), "Покупка (KITTI)")
	}))
	if !d.u.pages[0].Visible() || d.u.search.Text != "" || !d.u.scopeRow.Visible() || !strings.HasPrefix(d.u.scopeChip.Text, "Продукты · ") || !strings.HasSuffix(d.u.scopeChip.Text, "Покупка (KITTI)") || len(d.rows()) != 1 {
		t.Errorf("a tap on the bank-note group shows page 0 %t, search %q, chip %t %q, %d rows", d.u.pages[0].Visible(), d.u.search.Text, d.u.scopeRow.Visible(), d.u.scopeChip.Text, len(d.rows()))
	}

	// Makro's row is exactly its four entries in this category, by hand and from two banks, not the one in another.
	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	test.Tap(find(d.screen(), func(a *tapArea) bool {
		return strings.HasPrefix(strings.ToLower(texts(a)), "makro")
	}))
	if !d.u.pages[0].Visible() || d.u.search.Text != "" || !d.u.scopeRow.Visible() || !strings.EqualFold(d.u.scopeChip.Text, "Продукты · Makro") ||
		len(d.rows()) != 4 || !strings.Contains(d.found(), "Найдено 4 · потрачено 2 200,00 ₽") {
		t.Errorf("a tap on Makro shows page 0 %t, search %q, chip %t %q, %d rows, found %q", d.u.pages[0].Visible(), d.u.search.Text, d.u.scopeRow.Visible(), d.u.scopeChip.Text, len(d.rows()), d.found())
	}
	// The search typed with the chip on narrows inside its row, and clearing it brings the row back.
	d.set(d.u.search, "lotus")
	if len(d.rows()) != 0 || d.found() != "Ничего не найдено" {
		t.Errorf("search lotus inside Makro: %d rows, found %q", len(d.rows()), d.found())
	}
	d.set(d.u.search, "")
	if len(d.rows()) != 4 {
		t.Errorf("clearing the search inside Makro shows %d rows, want 4", len(d.rows()))
	}
	// The chip stays as the month changes: the same shop in the other month.
	toOther, back := theme.NavigateNextIcon(), theme.NavigateBackIcon()
	if other.Before(d.u.month) {
		toOther, back = back, toOther
	}
	d.tapIcon(toOther)
	if !d.u.scopeRow.Visible() || len(d.rows()) != 1 || !strings.Contains(d.found(), "Найдено 1 · потрачено 900,00 ₽") {
		t.Errorf("the Makro chip in the other month: chip %t, %d rows, found %q", d.u.scopeRow.Visible(), len(d.rows()), d.found())
	}
	d.tapIcon(back)
	// Tapping the chip drops the scope, leaving the whole month on Entries.
	test.Tap(d.u.scopeChip)
	if d.u.scopeRow.Visible() || len(d.rows()) != 9 {
		t.Errorf("a tap on the scope chip hides it %t and shows %d rows, want 9", !d.u.scopeRow.Visible(), len(d.rows()))
	}
	// A day opened from the spending calendar clears the scope too, as it clears the search.
	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	test.Tap(find(d.screen(), func(a *tapArea) bool {
		return strings.HasPrefix(strings.ToLower(texts(a)), "makro")
	}))
	d.tap(tr("Итоги"))
	cal := d.card("Календарь расходов")
	test.Tap(find(cal, func(c *dayCell) bool { return c.day.Text == fmt.Sprint(time.Now().Day()) }))
	d.tap("Открыть в записях")
	if d.u.scopeRow.Visible() || len(d.rows()) != 9 {
		t.Errorf("a day from the calendar leaves chip %t and %d rows, want hidden and 9", d.u.scopeRow.Visible(), len(d.rows()))
	}

	// 12 months count the same category up to the month on screen. The month before it is among them, the month after is
	// not, and is under all time. A tap on a note there finds its entries over the same period.
	joined := "12 месяцев"
	if other.After(d.u.month) {
		joined = "Всё время"
	}
	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
	d.pill(joined)
	if year := texts(d.screen()); !strings.Contains(year, "%от всех") || strings.Contains(year, "к прошлому") {
		t.Errorf("Groceries over %s say %s, want their share and no change", joined, year)
	}
	d.want(strings.ReplaceAll(texts(d.screen()), "MAKRO | 3 100", "Makro | 3 100"), "Makro | 3 100,00 ₽ | записей: 5",
		"Lotus | 300,00 ₽ | записей: 1", "Без заметки | 200,00 ₽ | записей: 1")
	d.pill("Месяц")
	d.want(strings.ReplaceAll(texts(d.screen()), "MAKRO | 2 200", "Makro | 2 200"),
		fmt.Sprintf("Продукты · %s", strings.ToLower(tr(monthNames[d.u.month.Month()-1]))),
		"Makro | 2 200,00 ₽ | записей: 4", "Без заметки | 200,00 ₽ | записей: 1")
	d.pill(joined)
	test.Tap(find(d.screen(), func(a *tapArea) bool { return strings.HasPrefix(strings.ToLower(texts(a)), "makro") }))
	if !d.u.pages[0].Visible() || !strings.EqualFold(d.u.scopeChip.Text, "Продукты · Makro") || len(d.rows()) != 5 {
		t.Errorf("a tap on Makro over %s shows the entries %t, chip %q, %d rows, want 5", joined, d.u.pages[0].Visible(), d.u.scopeChip.Text, len(d.rows()))
	}
	d.want(d.found(), "Найдено 5", "потрачено 3 100,00 ₽")
	test.Tap(d.u.scopeChip)
	if len(d.rows()) != 9 || d.u.overRow.Visible() {
		t.Errorf("without the chip %d rows, periods shown %t, want the month's 9 and none", len(d.rows()), d.u.overRow.Visible())
	}

	// A new entry in the chip's row keeps the chip; one it would hide, typed or imported, takes it off.
	tapMakro := func() {
		t.Helper()
		d.tap(tr("Итоги"))
		test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Продукты") }))
		test.Tap(find(d.screen(), func(a *tapArea) bool { return strings.HasPrefix(strings.ToLower(texts(a)), "makro") }))
	}
	tapMakro()
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "100"}, field{"Заметка", "makro"})
	if !d.u.scopeRow.Visible() || len(d.rows()) != 5 {
		t.Errorf("a new Makro entry under the Makro chip: chip %t, %d rows, want shown and 5", d.u.scopeRow.Visible(), len(d.rows()))
	}
	d.add(field{"Категория", "Транспорт"}, field{"Сумма", "50"})
	if d.u.scopeRow.Visible() || len(d.rows()) != 11 {
		t.Errorf("a new Транспорт entry under the Makro chip: chip %t, %d rows, want hidden and 11", d.u.scopeRow.Visible(), len(d.rows()))
	}
	tapMakro()
	d.want(d.importFile("Дата;Тип;Категория;Сумма;Валюта\n"+time.Now().Format("02.01.2006")+";Расход;Кот;250;RUB\n"), "Добавлено: 1")
	if d.u.scopeRow.Visible() || len(d.rows()) != 12 {
		t.Errorf("an imported Кот entry under the Makro chip: chip %t, %d rows, want hidden and 12", d.u.scopeRow.Visible(), len(d.rows()))
	}

	// What is found names only the sums it has: income alone says nothing of spending, nor does an entry without a rate.
	// In ₽, so an entry in RUB is all there before the day's rate.
	d.add(field{"Тип", "Доход"}, field{"Дата", "2026-03-10"}, field{"Категория", "Зарплата"}, field{"Сумма", "3400"}, field{"Валюта", "THB"})
	d.showMonth("2026-03")
	search("Зарплата", 1, "Найдено 1 · Без учёта 1 записи: курс ещё не загружен")
	d.add(field{"Дата", "2026-03-10"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "RUB"})
	search("Продукты", 1, "Найдено 1 · потрачено 1 500,00 ₽")
	d.fetchRates("2026-03-10")
	search("Зарплата", 1, "Найдено 1 · получено 8 000,00 ₽")
	search("Папа", 2, "Найдено 2 · потрачено 1 500,00 ₽ · получено 8 000,00 ₽")
	d.showMonth(time.Now().Format("2006-01"))

	// A language switch rebuilds the window: the chip goes with the search text, leaving no filter unseen.
	defer func(l string) { language = l }(language)
	tapMakro()
	d.choose("Язык", "English")
	d.tap("Entries")
	if d.u.scopeRow.Visible() || len(d.rows()) != 12 {
		t.Errorf("after a language switch: chip %t, %d rows, want hidden and 12", d.u.scopeRow.Visible(), len(d.rows()))
	}
}

// While a sum is typed, Save and the tick go by what is typed so far: "1,005" keeps neither from "1,00". What is wrong is
// said once the field is left, as "0" on the way to "0,50" is no mistake.
func TestE2EWrongAmountWhileTyped(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.tap("Добавить")
	papa.set(papa.item("Категория"), "Продукты")
	amount := papa.item("Сумма").(*entry)
	papa.w.Canvas().Focus(amount)
	const why = "нужна сумма больше нуля"
	typed := func(s string, right bool) {
		t.Helper()
		amount.SetText("")
		test.Type(amount, s)
		save := find(papa.screen(), func(b *widget.Button) bool { return b.Text == "Сохранить" })
		tick := find(amount, func(i *canvas.Image) bool {
			return i.Visible() && i.Resource != nil && i.Resource.Name() == theme.ConfirmIcon().Name()
		})
		if save.Disabled() == right || (tick != nil) != right {
			t.Errorf("%q typed: Save enabled %v, a tick %v; want %v", s, !save.Disabled(), tick != nil, right)
		}
		if strings.Contains(strings.Join(papa.screenTexts(), " "), why) {
			t.Errorf("%q: the form corrects a sum still being typed", s)
		}
	}
	typed("1,00", true)
	typed("1,005", false)
	typed("0", false)
	typed("0,50", true)
	typed("1,005", false)
	papa.w.Canvas().Unfocus()
	papa.want(strings.Join(papa.screenTexts(), " "), why)
	papa.form(field{"Сумма", "1,05"})
	papa.wantRow("Продукты", "1,05 RUB")
}

// TestE2ERenameCategory: a custom category is renamed on every entry of its kind, merging into a name already in use,
// while a preset category has no edit button and a case-only rename still changes the stored name.
func TestE2ERenameCategory(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	today := time.Now().Format(time.DateOnly)
	lastMonth := time.Now().AddDate(0, 0, -time.Now().Day()).Format(time.DateOnly)
	papa.fetchRates(today)
	papa.fetchRates(lastMonth)
	mama.fetchRates(today)
	papa.add(field{"Категория", "Бензин"}, field{"Сумма", "1000"})
	papa.add(field{"Дата", lastMonth}, field{"Категория", "Бензин"}, field{"Сумма", "500"})
	mama.add(field{"Категория", "Заправка"}, field{"Сумма", "2000"})
	exchange(mama, papa)

	rename := func(d *device, from, typed, question string) {
		t.Helper()
		d.tap(tr("Итоги"))
		test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), from) }))
		d.tap(tr("Изменить"))
		d.set(d.item(tr("Название")), typed)
		d.tap(tr("Сохранить"))
		d.want(texts(d.screen()), question)
		confirm := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
		if confirm == nil {
			t.Fatal("rename asks no confirmation")
		}
		test.Tap(confirm)
	}
	rename(papa, "Бензин", "заправка", fmt.Sprintf(tr("Записей: %d. Объединить «%s» с «%s»? Разделить их потом не получится."), 2, "Бензин", "Заправка"))

	exchange(mama, papa)
	mama.tap(tr("Итоги"))
	mama.want(mama.stat("Расходы", "Заправка"), "3 000,00 ₽")
	if card := texts(mama.card("Расходы")); strings.Contains(card, "Бензин") || strings.Count(card, "Заправка") != 1 {
		t.Errorf("Mama's expense card = %q; want one Заправка row and no Бензин", card)
	}

	// A preset category's dialog has no edit button.
	test.Tap(find(mama.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Заправка") }))
	if find(mama.screen(), func(b *widget.Button) bool { return b.Text == tr("Изменить") }) != nil {
		t.Error("a preset category offers to edit it")
	}
	mama.tap(tr("Закрыть"))

	// Renaming only the letter case changes the stored name rather than mapping back to the old one.
	papa.add(field{"Категория", "кот"}, field{"Сумма", "700"})
	rename(papa, "кот", "Кот", fmt.Sprintf(tr("Записей: %d. Переименовать «%s» в «%s»?"), 1, "кот", "Кот"))
	papa.want(papa.stat("Расходы", "Кот"), "700,00 ₽")
	if card := texts(papa.card("Расходы")); strings.Contains(card, "кот") {
		t.Errorf("Papa's expense card = %q; want no lowercase кот", card)
	}

	// A preset without entries yet takes the category in for good as well, so the question warns.
	rename(papa, "Кот", "питомцы", fmt.Sprintf(tr("Записей: %d. Объединить «%s» с «%s»? Разделить их потом не получится."), 1, "Кот", "Питомцы"))
	papa.want(papa.stat("Расходы", "Питомцы"), "700,00 ₽")
}

// TestE2EByNoteOnAPhone: a category with more notes than a phone screen holds splits into 8 rows, «Другие заметки»
// and «Без заметки», which scroll so the title and «Закрыть» stay on screen, and «Закрыть» still closes it.
func TestE2EByNoteOnAPhone(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.fetchRates(time.Now().Format(time.DateOnly))
	for i := range 10 {
		d.add(field{"Категория", "Рыбалка"}, field{"Сумма", fmt.Sprint(100 * (i + 1))}, field{"Заметка", fmt.Sprintf("Shop %c", 'A'+i)})
	}
	d.add(field{"Категория", "Рыбалка"}, field{"Сумма", "50"})
	d.w.Resize(fyne.NewSize(360, 639)) // the test canvas lays out again only when resized
	d.w.Resize(fyne.NewSize(360, 640))
	d.tap(tr("Итоги"))
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Рыбалка") }))
	d.want(texts(d.screen()), "Shop J | 1 000,00 ₽ | записей: 1", "Shop C | 300,00 ₽ | записей: 1",
		"Другие заметки | 300,00 ₽ | записей: 2", "Без заметки | 50,00 ₽ | записей: 1")
	if got, room := d.w.Canvas().Overlays().Top().MinSize().Width, 360-2*theme.Padding(); got > room {
		t.Errorf("the dialog of an own category, with «Изменить», needs %v, a phone has %v", got, room)
	}
	scroll := find(d.screen(), func(*container.Scroll) bool { return true })
	closeButton := find(d.screen(), func(b *widget.Button) bool { return b.Text == tr("Закрыть") })
	if scroll == nil || closeButton == nil {
		t.Fatalf("11 rows do not scroll on a phone, or no «Закрыть»: %s", texts(d.screen()))
	}
	// Fyne cuts a tall dialog to the screen and lays its rows under the buttons: the rows must end above «Закрыть».
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject
	if rows, button := at(scroll).Y+scroll.Size().Height, at(closeButton).Y; rows > button || at(scroll).Y < 0 {
		t.Errorf("the rows run from %v to %v, under «Закрыть» at %v", at(scroll).Y, rows, button)
	}
	test.Tap(closeButton)
	if o := d.w.Canvas().Overlays().Top(); o != nil {
		t.Errorf("«Закрыть» left the dialog open: %s", texts(o))
	}
}

// TestE2EUpgradeFromV010: this version opens a v0.1.0 database with its ledger whole: entries, device id, name and
// last currency. v0.1.0 kept it outside ledger folders and is not moved in: one is put there by hand. The family
// password is gone (greedster/3 asks for the family's code instead), and so are language and peers: they are the
// device's settings now, in device.db.
// testdata/v0.1.0.db was written by v0.1.0: never regenerate it.
func TestE2EUpgradeFromV010(t *testing.T) {
	test.NewTempApp(t)
	papa := newDevice(t)
	folder := filepath.Join(papa.dir, "ledgers", "v010")
	db, err := os.ReadFile("testdata/v0.1.0.db")
	if err == nil {
		err = os.MkdirAll(folder, 0o700)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(folder, "greedster.db"), db, 0o600) // a copy: opening may write to it
	}
	if err != nil {
		t.Fatal(err)
	}
	papa.launch()
	if got := papa.value(tr("Пользователь")); got != "Папа" {
		t.Errorf("asking for the family code, the name shows %q, want the saved Папа", got)
	}
	papa.set(papa.item(tr("Код семьи")), family)
	papa.set(papa.item(tr("Язык")), "Русский")
	papa.tap(tr("Начать"))
	if got, _ := papa.u.store.Get("device_id"); got != "K3LXIRPVP7MIQQIV4BTPRMGKH4" {
		t.Error("device id changed: peers would see a new device")
	}
	papa.showMonth("2026-11")
	papa.want(papa.u.title.Text, "Ноябрь 2026")
	papa.wantRow("Продукты", "3 ноя", "Папа", "рынок", "1 600,00 RUB")
	papa.wantRow("Зарплата", "5 ноя", "Мама", "2 500,00 USD")
	papa.wantNoRow("Дети")
	papa.want(papa.u.balance.String(), "229 650,00 ₽", "2 482,70 $")

	papa.familySettings()
	if got := papa.value("Пользователь"); got != "Папа" {
		t.Errorf("settings name = %q, want Папа", got)
	}
	papa.tap("Отмена")
	papa.tap("Добавить")
	if got := papa.value("Валюта"); got != "THB" {
		t.Errorf("new entry currency = %q, want the last used THB", got)
	}
	papa.form(field{"Категория", "Здоровье"}, field{"Сумма", "450"}) // browsing November: dated its 1st

	mama := install(t, "Мама", family, "Русский")
	exchange(mama, papa)
	mama.showMonth("2026-11")
	mama.wantRow("Продукты", "Папа", "рынок", "1 600,00 RUB")
	mama.wantRow("Здоровье", "1 ноя", "Папа", "450,00 THB")
}

// device is one installed copy of the app.
type device struct {
	t    *testing.T
	dir  string // its app storage folder, kept across restarts
	addr string // where peers reach its sync server
	w    fyne.Window
	u    *ui

	edges *edges // a phone, whose clock, camera and buttons lie over the edges of its window
	tips  bool   // it shows tips, closed on the other devices from the start
}

const clockHeight = 24

// edges is what a phone takes at each edge of its screen, beside the window's content.
type edges struct{ left, top, right, bottom float32 }

// phoneWindow is a phone's window, with the content between edges: the content is the test window's, and the canvas
// larger by edges.
type phoneWindow struct {
	fyne.Window
	edges *edges
}

func (w phoneWindow) Canvas() fyne.Canvas { return phoneCanvas{w.Window.Canvas(), w.edges} }

type phoneCanvas struct {
	fyne.Canvas
	edges *edges
}

func (c phoneCanvas) Size() fyne.Size {
	return c.Canvas.Size().AddWidthHeight(c.edges.left+c.edges.right, c.edges.top+c.edges.bottom)
}

func (c phoneCanvas) InteractiveArea() (fyne.Position, fyne.Size) {
	return fyne.NewPos(c.edges.left, c.edges.top), c.Canvas.Size()
}

type field struct{ label, value string }

// install starts the app on a fresh DB and fills in the first-run settings.
func install(t *testing.T, name, code, lang string) *device {
	t.Helper()
	d := newDevice(t)
	d.launch()
	// No way out but filling it in: a Cancel here used to reopen the dialog and looked dead.
	if b := find(d.screen(), func(b *widget.Button) bool { return b.Text == tr("Отмена") && b.Visible() }); b != nil {
		t.Fatal("first-run settings offer Cancel")
	}
	d.way(code)
	d.set(d.item(tr("Пользователь")), name)
	d.set(d.item(tr("Язык")), lang)
	d.tap(tr("Начать"))
	if top := d.w.Canvas().Overlays().Top(); top != nil {
		t.Fatalf("first-run settings still open after Get started: %s", texts(top))
	}
	return d
}

// way chooses in the open form between a new family, for an empty code, and one by its code.
func (d *device) way(code string) {
	d.t.Helper()
	if code == "" {
		d.pill(tr("Новая семья"))
		return
	}
	d.pill(tr("Войти по коду"))
	d.set(d.item(tr("Код семьи")), code)
}

// newDevice picks the device's storage folder and starts the sync server peers reach it at; launch starts the app.
func newDevice(t *testing.T) *device {
	d := &device{t: t, dir: t.TempDir()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { d.u.lan.ServeHTTP(w, r) }))
	t.Cleanup(srv.Close)
	d.addr = srv.Listener.Addr().String()
	return d
}

// launch opens the app on d's storage folder, as main does.
func (d *device) launch() {
	d.t.Helper()
	home, err := ledger.OpenHome(d.dir)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { home.Close() })
	if !d.tips {
		closeTips(d.t, home)
	}
	d.w = test.NewWindow(nil)
	if d.edges != nil {
		d.w = phoneWindow{d.w, d.edges}
	}
	// Fyne's test driver moves its renderer-cache clock only on a capture, the real one every frame: built on a clock
	// left stale by a slow suite, the window would be born expired and its first capture would drop what is on screen.
	d.w.Canvas().Capture()
	d.w.Resize(fyne.NewSize(520, 700))
	d.u = show(d.w, home)
	d.u.parsing.Wait()    // a start with a damaged family looks for its backup
	d.t.Cleanup(d.u.stop) // before home.Close above: cleanups run last first
}

func (d *device) restart() {
	d.t.Helper()
	d.w.Close()
	d.u.home.Close()
	d.launch()
}

// exchange is one round of what discovery does every 10 s: a sends its cells to b and merges the answer.
func exchange(a, b *device) {
	a.u.lan.OnSync("127.0.0.1", a.u.lan.SyncWith(a.t.Context(), b.addr))
}

// fetchRates stands in for a successful rate download on d; rates are cells, so they sync like entries.
func (d *device) fetchRates(date string) {
	d.t.Helper()
	if err := d.u.store.SaveRates(date, map[string]float64{"RUB": 80, "EUR": 0.8, "CZK": 20, "THB": 34, "PHP": 58}); err != nil {
		d.t.Fatal(err)
	}
	d.u.node.OnChange()
}

func (d *device) add(fields ...field) {
	d.t.Helper()
	d.tap(tr("Добавить"))
	d.form(fields...)
}

// showMonth taps the month arrows until month ("2006-01") is on screen.
func (d *device) showMonth(month string) {
	d.t.Helper()
	for range 1200 {
		switch shown := d.u.month.Format("2006-01"); {
		case shown == month:
			return
		case shown > month:
			d.tapIcon(theme.NavigateBackIcon())
		default:
			d.tapIcon(theme.NavigateNextIcon())
		}
	}
	d.t.Fatalf("cannot reach month %s", month)
}

// open taps the visible row of the first entry in that category.
func (d *device) open(category string) {
	d.t.Helper()
	i := slices.IndexFunc(d.u.shown, func(e ledger.Entry) bool { return categoryName(e.Category) == category })
	if i < 0 {
		d.t.Fatalf("no %q entry to open", category)
	}
	d.u.list.open(i)
}

func (d *device) delete(category string) {
	d.t.Helper()
	for _, r := range d.rows() {
		if strings.Contains(r.text, category) {
			test.TapSecondary(r.box) // a long press on a phone
			confirm := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
			if confirm == nil {
				d.t.Fatal("no delete confirmation")
			}
			test.Tap(confirm)
			return
		}
	}
	d.t.Fatalf("no %q row to delete", category)
}

// form fills the open form and saves it; the form must close.
func (d *device) form(fields ...field) {
	d.t.Helper()
	if !d.submit(fields...) {
		d.t.Fatalf("form still open after Save: %s", texts(d.screen()))
	}
}

// submit fills the open form's fields by their labels, taps Save and reports whether the form closed: no dialog
// is left, nor a form on the settings page.
func (d *device) submit(fields ...field) bool {
	d.t.Helper()
	for _, f := range fields {
		d.set(d.item(f.label), f.value)
	}
	d.tap(tr("Сохранить"))
	return d.w.Canvas().Overlays().Top() == nil && find[*widget.Form](d.w.Content(), nil) == nil
}

// refused fills the open form and saves it, wanting an error that says why and then the same form as it was filled.
func (d *device) refused(why string, fields ...field) {
	d.t.Helper()
	if d.submit(fields...) {
		d.t.Fatalf("saved, want an error: %s", why)
	}
	d.want(strings.Join(d.screenTexts(), " "), why)
	d.tap("ОК")
	for _, f := range fields {
		if got := d.value(f.label); got != f.value {
			d.t.Errorf("%s is %q after an error, want %q as typed", f.label, got, f.value)
		}
	}
}

// fill has d's databases refuse rows of table that match when, "" for all, as a full disk does, until free.
func (d *device) fill(table, when string) (free func()) {
	d.t.Helper()
	run := func(query string) {
		d.t.Helper()
		files, _ := filepath.Glob(filepath.Join(d.dir, "ledgers", "*", "greedster.db"))
		for _, f := range append(files, filepath.Join(d.dir, "device.db")) {
			db, err := sql.Open("sqlite3", f)
			if err != nil {
				d.t.Fatal(err)
			}
			_, err = db.Exec(query)
			db.Close()
			if err != nil && !strings.Contains(err.Error(), "no such table") { // device.db has no cells
				d.t.Fatal(err)
			}
		}
	}
	run(`CREATE TRIGGER full BEFORE INSERT ON ` + table + ` WHEN ` + cmp.Or(when, "1") + ` BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`)
	return func() { run(`DROP TRIGGER IF EXISTS full`) }
}

// wantEntries fails unless the family on screen has n entries.
func (d *device) wantEntries(n int) {
	d.t.Helper()
	if got, err := d.u.store.Count(); err != nil || got != n {
		d.t.Errorf("%d entries, %v; want %d", got, err, n)
	}
}

// item is the widget of the open form's field with that label: in a dialog, or on the settings page.
func (d *device) item(label string) fyne.CanvasObject {
	d.t.Helper()
	f := find[*widget.Form](d.screen(), nil)
	if f == nil {
		d.t.Fatal("no form open")
	}
	i := slices.IndexFunc(f.Items, func(it *widget.FormItem) bool { return it.Text == label })
	if i < 0 {
		d.t.Fatalf("form has no field %q", label)
	}
	return f.Items[i].Widget
}

// value is what the open form shows in the field with that label.
func (d *device) value(label string) string {
	d.t.Helper()
	switch w := d.item(label).(type) {
	case *widget.Select:
		return w.Selected
	case *picker:
		return w.Selected
	case *entry:
		return w.Text
	case *selectEntry:
		return w.Text
	case *categoryField:
		return categoryName(w.category)
	case *fyne.Container, *widget.Accordion: // an entry with a hint under it, or folded away
		return find[*entry](w, nil).Text
	}
	d.t.Fatalf("cannot read field %q", label)
	return ""
}

// set puts value into a form widget the way a person would: typing into entries, picking from lists.
func (d *device) set(o fyne.CanvasObject, value string) {
	d.t.Helper()
	switch w := o.(type) {
	case *dateField: // its calendar paged to the month, then the day tapped
		want, err := time.Parse(time.DateOnly, value)
		if err != nil {
			d.t.Fatal(err)
		}
		was, _ := time.Parse(time.DateOnly, w.date)
		test.Tap(w)
		icon, months := theme.NavigateNextIcon(), (want.Year()-was.Year())*12+int(want.Month())-int(was.Month())
		if months < 0 {
			icon, months = theme.NavigateBackIcon(), -months
		}
		for range months {
			d.tapIcon(icon)
		}
		cell := find(d.screen(), func(c *dayCell) bool { return c.day.Text == strconv.Itoa(want.Day()) })
		if cell == nil {
			d.t.Fatalf("no day %d in the calendar: %s", want.Day(), texts(d.screen()))
		}
		test.Tap(cell)
	case *categoryField: // its window searched, then the category of that very name taken, or made
		test.Tap(w)
		search := find[*entry](d.screen(), nil)
		test.Type(search, value)
		if add := d.create(); add != nil {
			test.Tap(add)
		} else {
			search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
		}
	case *kindToggle:
		segment := find(w, func(s *kindSegment) bool { return s.label == value })
		if segment == nil {
			d.t.Fatalf("kind toggle has no %q segment: %s", value, texts(w))
		}
		test.Tap(segment)
	case interface { // an entry of any kind
		fyne.Focusable
		SetText(string)
	}:
		w.SetText("")
		test.Type(w, value)
	case interface{ SetSelected(string) }: // a list or radio buttons
		w.SetSelected(value)
	default:
		d.t.Fatalf("cannot fill %T", o)
	}
}

// create is the button that makes a category of the name searched for, nil if there is one already.
func (d *device) create() *formButton {
	return find(d.screen(), func(b *formButton) bool { return b.Icon != nil && b.Icon.Name() == theme.ContentAddIcon().Name() })
}

// offered are the categories in the open window to pick one from, in order, the one marked in brackets.
func (d *device) offered() (out []string) {
	walk(d.screen(), func(o fyne.CanvasObject) bool {
		if tile, ok := o.(*tapArea); ok {
			out = append(out, tileName(tile))
		}
		return false
	})
	return out
}

// tick sets the open form's Monthly box by tapping it and reports whether it was ticked.
func (d *device) tick(on bool) (was bool) {
	d.t.Helper()
	c := find[*check](d.w.Canvas().Overlays().Top(), nil)
	if c == nil {
		d.t.Fatal("form has no Monthly box")
	}
	was = c.Checked
	if was != on {
		test.Tap(c)
	}
	return was
}

// tap taps the button with that label: in the open dialog if there is one, else on the page shown or the dock.
func (d *device) tap(label string) {
	d.t.Helper()
	if b := find(d.screen(), func(b *widget.Button) bool { return b.Text == label }); b != nil {
		test.Tap(b)
		return
	}
	if n := find(d.screen(), func(n *navItem) bool { return n.label == label }); n != nil {
		test.Tap(n)
		return
	}
	if r := find(d.screen(), func(r *menuRow) bool { return r.title == label }); r != nil {
		test.Tap(r)
		return
	}
	d.t.Fatalf("no %q button on screen: %s", label, texts(d.screen()))
}

// pick taps the item with that label in the open menu.
func (d *device) pick(label string) {
	d.t.Helper()
	if m := find[*widget.PopUpMenu](d.screen(), nil); m != nil {
		for _, it := range m.Items {
			if find(it, func(t *canvas.Text) bool { return t.Text == label }) != nil {
				test.Tap(it.(fyne.Tappable))
				return
			}
		}
	}
	d.t.Fatalf("no %q in a menu on screen: %s", label, texts(d.screen()))
}

// pickFamily switches to the family of that name through the chip over the month.
func (d *device) pickFamily(name string) {
	d.t.Helper()
	test.Tap(d.u.chip)
	d.pick(name)
}

// code is the code of the family on screen, read from settings.
func (d *device) code() string {
	d.t.Helper()
	d.familySettings()
	defer d.tap(tr("Отмена"))
	return d.value(tr("Код семьи"))
}

// comeBack brings back the family left named name, from the families left on screen.
func (d *device) comeBack(name string) {
	d.t.Helper()
	test.Tap(find(d.leftRow(name), func(b *widget.Button) bool { return b.Text == tr("Вернуть") }))
}

// forget forgets the family left named name, from the families left on screen, wanting the confirmation to say warn.
func (d *device) forget(name, warn string) {
	d.t.Helper()
	test.Tap(find(d.leftRow(name), func(b *widget.Button) bool { return b.Icon != nil && b.Text == "" }))
	d.want(strings.Join(d.screenTexts(), " "), fmt.Sprintf(tr("Удалить семью «%s» с устройства?"), name), warn)
	d.tap(tr("Удалить"))
}

// leftRow is the row of the family left named name on screen, wanting the day its entries go, a month on.
func (d *device) leftRow(name string) fyne.CanvasObject {
	d.t.Helper()
	gone := "Вы вышли · удалится " + shortDate(time.Now().AddDate(0, 0, ledger.LeaveDays).Format(time.DateOnly))
	row := find(d.screen(), func(c *fyne.Container) bool {
		if len(c.Objects) == 0 {
			return false
		}
		r, ok := c.Objects[0].(*widget.RichText)
		return ok && len(r.Segments) == 2 && r.Segments[0].Textual() == name && r.Segments[1].Textual() == gone
	})
	if row == nil {
		d.t.Fatalf("no family left %q, going in %d days: %s", name, ledger.LeaveDays, texts(d.screen()))
	}
	return row
}

// familySettings opens the settings of the family on screen.
func (d *device) familySettings() {
	d.t.Helper()
	d.tap(tr("Настройки"))
	d.tap(fmt.Sprintf(tr("Семья «%s»"), familyName(d.u.store)))
}

// syncPage opens the page of who synced when, from settings.
func (d *device) syncPage() {
	d.t.Helper()
	d.tap(tr("Настройки"))
	d.tap(tr("Синхронизация"))
}

// choose picks option in the menu of the row titled title in settings.
func (d *device) choose(title, option string) {
	d.t.Helper()
	d.tap(tr("Настройки"))
	d.tap(title)
	d.pick(option)
}

// allFamilies opens the list of the device's families from settings.
func (d *device) allFamilies() {
	d.t.Helper()
	d.tap(tr("Настройки"))
	d.tap(tr("Все семьи"))
}

// leave takes d out of the family on screen through settings, wanting the confirmation to say warn.
func (d *device) leave(warn string) {
	d.t.Helper()
	d.familySettings()
	d.tap(tr("Выйти из семьи"))
	d.want(strings.Join(d.screenTexts(), " "), shortDate(time.Now().AddDate(0, 0, ledger.LeaveDays).Format(time.DateOnly)), warn)
	d.tap(tr("Выйти"))
}

func (d *device) tapIcon(icon fyne.Resource) {
	d.t.Helper()
	b := find(d.screen(), func(b *widget.Button) bool { return b.Icon != nil && b.Icon.Name() == icon.Name() })
	if b == nil {
		d.t.Fatalf("no %s button on screen: %T %s", icon.Name(), d.screen(), texts(d.screen()))
	}
	test.Tap(b)
}

// wantQR opens the QR code by the "Family code" field, checks that it holds code, and closes it.
func (d *device) wantQR(code string) {
	d.t.Helper()
	d.tapIcon(theme.NewThemedResource(drawing("qr-code")))
	qr := find(d.screen(), func(i *canvas.Image) bool { return i.Image != nil })
	if want := qrCode(strings.ReplaceAll(code, "-", "")); qr == nil || !bytes.Equal(qr.Image.(*image.Gray).Pix, want.Pix) {
		d.t.Fatal("no QR code of the family on screen")
	}
	d.tap("Закрыть")
}

// screen is the open dialog or menu if there is one, else the window: the page shown and the dock.
func (d *device) screen() fyne.CanvasObject {
	if top := d.w.Canvas().Overlays().Top(); top != nil {
		return top
	}
	return d.w.Content()
}

type row struct {
	text string // category, details, day and amount as shown
	chip string // the category's icon by its file's name, or its letter
	box  *entryRow
}

// rows are the entry rows the list currently draws, top to bottom.
func (d *device) rows() []row {
	var out []row
	drawn := slices.DeleteFunc(slices.Clone(d.u.list.rows), func(r *entryRow) bool { return !r.Visible() })
	slices.SortFunc(drawn, func(a, b *entryRow) int { return cmp.Compare(a.Position().Y, b.Position().Y) })
	day := ""
	for _, r := range drawn {
		if r.day.Visible() {
			day = r.name.String()
		}
		out = append(out, row{strings.Join([]string{r.info.Segments[0].Textual(), r.info.Segments[1].Textual(), day, r.amount.String()}, " "), chipShows(r.chip), r})
	}
	return out
}

// tileText is the name and the sum on a tile of the shelf.
func tileText(tile *tapArea) string {
	lines := tile.body.(*fyne.Container).Objects[1].(*fyne.Container).Objects[0].(*fyne.Container).Objects
	return strings.TrimSpace(lines[1].(*colorText).Text + " " + lines[2].(*colorText).Text)
}

// tileName is tileText, in brackets if the tile is picked.
func tileName(tile *tapArea) string {
	if tile.body.(*fyne.Container).Objects[0].(*canvas.Rectangle).FillColor != color.Transparent {
		return "[" + tileText(tile) + "]"
	}
	return tileText(tile)
}

// tiles are the shelf's, left to right, the one picked in brackets.
func (d *device) tiles() (out []string) {
	for _, o := range d.u.shelf.Objects {
		out = append(out, tileName(o.(*tapArea)))
	}
	return out
}

// pill taps the name of a period, a scale or a hint of the search on screen.
func (d *device) pill(name string) {
	d.t.Helper()
	p := find(d.screen(), func(s *sectionName) bool { return s.text.Text == name && s.Visible() })
	if p == nil {
		d.t.Fatalf("no %q to pick on screen: %s", name, texts(d.screen()))
	}
	test.Tap(p)
}

func (d *device) tapTile(name string) {
	d.t.Helper()
	tile := find(d.u.shelfRow, func(a *tapArea) bool { return strings.HasPrefix(tileText(a), name) })
	if tile == nil || !d.u.shelfRow.Visible() {
		d.t.Fatalf("no tile %q on the shelf %q", name, d.tiles())
	}
	test.Tap(tile)
}

// chipShows is what a chip draws: "basket" for an icon, "Р" for a letter, both run together if both show.
func chipShows(chip fyne.CanvasObject) (shown string) {
	if !chip.Visible() {
		return ""
	}
	walk(chip, func(o fyne.CanvasObject) bool {
		switch o := o.(type) {
		case *canvas.Image:
			if o.Visible() && o.Resource != nil {
				shown += iconName(o.Resource)
			}
		case *canvas.Text:
			shown += o.Text
		}
		return false
	})
	return shown
}

// iconName is the file name of a coloured icon without the colour Fyne puts before it.
func iconName(r fyne.Resource) string {
	name := strings.TrimSuffix(r.Name(), ".svg")
	return name[strings.LastIndex(name, "_")+1:]
}

func (d *device) wantChip(category, want string) {
	d.t.Helper()
	for _, r := range d.rows() {
		if strings.HasPrefix(r.text, category) {
			if r.chip != want {
				d.t.Errorf("%s shows %q, want %q", category, r.chip, want)
			}
			return
		}
	}
	d.t.Errorf("no row of %s", category)
}

func (d *device) wantQuickIcon(category, want string) {
	d.t.Helper()
	b := find(d.u.quick, func(b *widget.Button) bool { return b.Text == category })
	if b == nil {
		d.t.Fatalf("the empty month does not offer %s", category)
	}
	if got := iconName(b.Icon); got != want {
		d.t.Errorf("the button of %s shows %q, want %q", category, got, want)
	}
}

// wantStatus fails unless the dock shows its status line, and the hamster worried beside it, as said.
func (d *device) wantStatus(shown, worried bool) {
	d.t.Helper()
	if d.u.statusRow.Visible() != shown || d.u.worried.Visible() != worried {
		d.t.Errorf("status shown %t, worried %t (%q); want %t, %t", d.u.statusRow.Visible(), d.u.worried.Visible(), d.u.status.String(), shown, worried)
	}
}

// wantQuick fails unless the empty month offers exactly these categories, in this order.
func (d *device) wantQuick(want ...string) {
	d.t.Helper()
	if !d.u.empty.Visible() {
		d.t.Fatal("the month is not shown as empty")
	}
	if got := d.u.quick.Layout.(quickLayout); !slices.Equal(got, want) {
		d.t.Errorf("empty month offers %q, want %q", got, want)
	}
}

// wantMood fails unless the header's hamster is in mood m, with every part of text under it.
func (d *device) wantMood(m mood, text ...string) {
	d.t.Helper()
	if d.u.pet.mood != m || d.u.pet.shown() != looks[m] {
		d.t.Errorf("hamster in mood %d looks %v, want mood %d", d.u.pet.mood, d.u.pet.shown(), m)
	}
	d.want(d.u.moodText.String(), text...)
}

// wantRow fails unless one visible row shows every part.
func (d *device) wantRow(parts ...string) {
	d.t.Helper()
	var shown []string
	for _, r := range d.rows() {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(r.text, p) }) {
			return
		}
		shown = append(shown, r.text)
	}
	d.t.Errorf("no row with %q; rows: %q", parts, shown)
}

func (d *device) wantNoRow(part string) {
	d.t.Helper()
	for _, r := range d.rows() {
		if strings.Contains(r.text, part) {
			d.t.Errorf("row %q should be gone", r.text)
		}
	}
}

func (d *device) want(got string, parts ...string) {
	d.t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			d.t.Errorf("got %q, want it to contain %q", got, p)
		}
	}
}

// find returns the first T inside o, drawn or not, that matches (nil matches any). A form's button is a widget.Button too.
func find[T fyne.CanvasObject](o fyne.CanvasObject, match func(T) bool) (found T) {
	walk(o, func(c fyne.CanvasObject) bool {
		if b, ok := c.(*formButton); ok {
			if _, own := any(found).(*formButton); !own {
				c = &b.Button
			}
		}
		v, ok := c.(T)
		if ok && (match == nil || match(v)) {
			found = v
			return true
		}
		return false
	})
	return found
}

// walk visits o and everything inside it, through widget renderers, until visit returns true.
func walk(o fyne.CanvasObject, visit func(fyne.CanvasObject) bool) bool {
	if o == nil || visit(o) {
		return o != nil
	}
	return slices.ContainsFunc(kids(o), func(k fyne.CanvasObject) bool { return walk(k, visit) })
}

// kids are what o holds: a container's objects, a widget's drawn ones.
func kids(o fyne.CanvasObject) []fyne.CanvasObject {
	switch c := o.(type) {
	case *fyne.Container:
		return c.Objects
	case fyne.Widget:
		return test.WidgetRenderer(c).Objects()
	}
	return nil
}

// drawn says whether o is on screen: shown, inside the window or its top popup, and so is all that holds it.
func (d *device) drawn(o fyne.CanvasObject) bool {
	var in func(fyne.CanvasObject) bool
	in = func(c fyne.CanvasObject) bool {
		return c.Visible() && (c == o || slices.ContainsFunc(kids(c), in))
	}
	return in(d.screen())
}

// stat is what Totals show in the row named name of the card titled card.
func (d *device) stat(card, name string) string {
	d.t.Helper()
	return texts(d.statRow(card, name))
}

// facts is what a tap on category in Totals says about the month.
func (d *device) facts(category string) string {
	d.t.Helper()
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), category) }))
	said := texts(d.w.Canvas().Overlays().Top())
	d.tap("Закрыть")
	return said
}

// statRow is the row named name in the Totals card titled card.
func (d *device) statRow(card, name string) fyne.CanvasObject {
	d.t.Helper()
	named := func(n string) func(*fyne.Container) bool {
		return func(c *fyne.Container) bool {
			if len(c.Objects) < 2 { // a row's lines, the first holding the name
				return false
			}
			first, ok := c.Objects[0].(*fyne.Container)
			if !ok || len(first.Objects) < 2 {
				return false
			}
			r, ok := first.Objects[0].(*widget.RichText)
			return ok && len(r.Segments) > 0 && r.Segments[0].Textual() == n
		}
	}
	if row := find(d.card(card), named(name)); row != nil {
		return row
	}
	d.t.Fatalf("no %q row in a %q card: %s", name, card, texts(d.u.pages[1]))
	return nil
}

// card is the Totals card titled title, in whichever section, nil when there is none.
func (d *device) card(title string) fyne.CanvasObject {
	for _, s := range d.u.sections {
		for _, p := range s.Objects {
			if strings.HasPrefix(texts(p), title) {
				return p
			}
		}
	}
	return nil
}

// texts is what o shows, for failure messages.
func texts(o fyne.CanvasObject) string {
	var out []string
	walk(o, func(c fyne.CanvasObject) bool {
		switch w := c.(type) {
		case *widget.Label:
			out = append(out, w.Text)
		case *widget.Button:
			out = append(out, "["+w.Text+"]")
		case *widget.RichText:
			out = append(out, w.String())
		}
		return false
	})
	return strings.Join(slices.DeleteFunc(out, func(s string) bool { return s == "" }), " | ")
}
