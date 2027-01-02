package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynelang "fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// variantTheme pins light or dark: the test app reports neither.
type variantTheme struct {
	Theme
	v fyne.ThemeVariant
}

func (t variantTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return t.Theme.Color(n, t.v)
}

// testHome is a device's storage in a temp folder, in one family with a code.
func testHome(t *testing.T) (*ledger.Home, *ledger.Store) {
	home, err := ledger.OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { home.Close() })
	store, _, err := home.Add(ledger.NewFamilyCode())
	if err != nil {
		t.Fatal(err)
	}
	return home, store
}

// TestScreens opens every screen with sample data at desktop and phone width.
// Set GREEDSTER_SHOTS to a directory to draw them as PNGs, in both languages and themes.
func TestScreens(t *testing.T) {
	test.NewTempApp(t)
	defer func() { Scan, AskOwner, Share = nil, nil, nil }()
	home, store := testHome(t)
	closeTips(t, home)
	month := time.Now().Format("2006-01")
	day := func(d int) string { return fmt.Sprintf("%s-%02d", month, d) }
	entries := []ledger.Entry{
		{Kind: ledger.Income, Date: day(1), Category: "Зарплата", Amount: 15000000, Currency: "RUB", Author: "Папа"},
		{Kind: ledger.Expense, Date: day(2), Category: "Коммуналка", Amount: 845000, Currency: "RUB", Author: "Мама", Note: "свет, вода, интернет"},
		{Kind: ledger.Expense, Date: day(3), Category: "Продукты", Amount: 1250000, Currency: "THB", Author: "Мама", Note: "Makro"},
		{Kind: ledger.Expense, Date: day(2), Category: "Прочее", Amount: 40000, Currency: "RUB", Author: "Папа", Note: "Debit Card Spending: Ref Code EDC64511 MAKRO"},
		{Kind: ledger.Expense, Date: day(4), Category: "Благотворительность", Amount: 50000, Currency: "RUB", Author: "Мама"}, // the longest preset
		{Kind: ledger.Expense, Date: day(5), Category: "Транспорт", Amount: 4500, Currency: "USD", Author: "Папа", Note: "Grab"},
		{Kind: ledger.Expense, Date: day(5), Category: "Рыбалка", Amount: 90000, Currency: "RUB", Author: "Папа", Note: "снасти"}, // the family's own category
		{Kind: ledger.Expense, Date: day(6), Category: "Развлечения", Amount: 350000, Currency: "PHP", Author: "Папа"},
		{Kind: ledger.Expense, Date: day(8), Category: "Дети", Amount: 120000, Currency: "RUB", Author: "Мама", Note: "кружок рисования, оплата за два месяца вперёд"},
	}
	for i, e := range entries {
		saved, err := store.Save(e)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 || i == 7 { // a statement confirms two of them; the form opens the second
			_, err = store.ImportStatement(nil, []ledger.Match{{Typed: saved, Stated: ledger.Entry{ID: fmt.Sprintf("BANKBANKBANKBANK%d", i), Amount: saved.Amount}}})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for d := 1; d <= 6; d++ { // day 8 has no rates: its entry in RUB shows the "В $ без учёта" warning
		if err := store.SaveRates(day(d), map[string]float64{"RUB": 92.5, "THB": 34.2, "PHP": 57.8}); err != nil {
			t.Fatal(err)
		}
	}
	// Years of history before this month, for the charts by month, quarter and year and the changes.
	first := time.Now().AddDate(0, 0, 1-time.Now().Day())
	for i := 1; i <= 40; i++ {
		date := first.AddDate(0, -i, 0).Format(time.DateOnly)
		for _, e := range []ledger.Entry{
			{Kind: ledger.Income, Date: date, Category: "Зарплата", Amount: int64(14000000 - i%4*500000), Currency: "RUB"},
			{Kind: ledger.Expense, Date: date, Category: "Продукты", Amount: int64(2500000 + i%5*400000), Currency: "RUB"},
			{Kind: ledger.Expense, Date: date, Category: "Коммуналка", Amount: int64(700000 + i%3*150000), Currency: "RUB"},
			{Kind: ledger.Expense, Date: date, Category: "Заправка", Amount: int64(450000 - i*8000), Currency: "RUB", Note: "Бензин", Author: "Папа"},
			{Kind: ledger.Expense, Date: date, Category: "Подписки", Amount: int64(29900 + min(1, 5/i)*10000), Currency: "RUB", Note: "Кино"}, // dearer for 5 months
		} {
			if _, err := store.Save(e); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.SaveRates(date, map[string]float64{"RUB": 92.5, "THB": 34.2, "PHP": 57.8}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Set("name", "Папа"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(store.SetTitle("Ивановы"), store.Backup(), home.SetOpened(store)); err != nil {
		t.Fatal(err)
	}
	granny, _, err := home.Add(ledger.NewFamilyCode()) // a second family puts its chip over the month
	if err == nil {
		err = granny.SetTitle("Бабушка")
	}
	dacha, _, aerr := home.Add(ledger.NewFamilyCode()) // a family left lately, listed in settings and the welcome
	if err = errors.Join(err, aerr); err == nil {
		err = errors.Join(dacha.SetTitle("Дача"), home.Leave(dacha))
	}
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Set("quarter", closedQuarter().Format("2006-01")); err != nil { // else its card stands in some months, by the day of the run
		t.Fatal(err)
	}

	dir := os.Getenv("GREEDSTER_SHOTS")
	for _, lang := range languages {
		if err := home.Set("lang", lang.code); err != nil {
			t.Fatal(err)
		}
		t.Run(lang.code, func(t *testing.T) { shoot(t, home, dir, lang.code, len(entries)) })
	}
	defer func() { _ = home.Set("lang", "ru") }()

	// Panels repaint in the new variant without being rebuilt; (250, 372) is blank entries card, in the first row.
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(520, 700))
	newUI(w, home)
	for _, v := range []struct {
		v    fyne.ThemeVariant
		want color.Color
	}{{theme.VariantLight, palette[colorNameSurface][0]}, {theme.VariantDark, palette[colorNameSurface][1]}} {
		test.ApplyTheme(t, variantTheme{v: v.v})
		if got := color.NRGBAModel.Convert(w.Canvas().Capture().At(250, 372)); got != v.want {
			t.Errorf("variant %d: entries card is %v, want %v", v.v, got, v.want)
		}
	}
}

// closedQuarter is when the last quarter over by now started.
func closedQuarter() time.Time { return spanStart(monthOf(time.Now()), 3).AddDate(0, -3, 0) }

// closeTips closes every tip on the device, so none stands in the way of what a test is about.
func closeTips(t *testing.T, home *ledger.Home) {
	t.Helper()
	if err := home.Set("tips", "devices edit statement find lock overview categories trends"); err != nil {
		t.Fatal(err)
	}
}

// openTips shows the first tip of the page on screen, as before any was closed.
func openTips(t *testing.T, u *ui) {
	t.Helper()
	if err := u.home.Set("tips", ""); err != nil {
		t.Fatal(err)
	}
	u.reload()
	closeTips(t, u.home)
}

// packaged runs show as in a packaged app, version 0.3.1, that heard of release as the latest and of its news.
func packaged(u *ui, release string, show func()) {
	app := fyne.CurrentApp()
	fyne.SetCurrentApp(&packagedApp{App: app, version: "0.3.1"})
	_ = u.home.Set("news", `{
		"0.4.0": {"ru": ["Исправлена загрузка выписок"], "en": ["Statements load right again"]},
		"0.3.2": {"ru": ["Цель накоплений: хомяк покажет, получается ли откладывать", "Поиск понимает суммы со знаком валюты: «больше $20»"],
			"en": ["A savings goal: the hamster shows how you are doing", "The search understands amounts with a currency sign: “over $20”"]}}`)
	_ = u.home.Set("release", release)
	show()
	_ = u.home.Set("release", "")
	fyne.SetCurrentApp(app)
}

// firstRun opens the app in w as on a device it is new to.
func firstRun(t *testing.T, w fyne.Window, lang string) {
	t.Helper()
	home, err := ledger.OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { home.Close() })
	if err := home.Set("lang", lang); err != nil {
		t.Fatal(err)
	}
	newUI(w, home).setUp()
}

func pickWay(w fyne.Window, way string) {
	test.Tap(find(w.Canvas().Overlays().Top(), func(s *sectionName) bool { return s.text.Text == tr(way) }))
}

func shoot(t *testing.T, home *ledger.Home, dir, lang string, wantEntries int) {
	for _, variant := range []struct {
		name string
		v    fyne.ThemeVariant
	}{{"light", theme.VariantLight}, {"dark", theme.VariantDark}} {
		if dir == "" && (lang == "en") != (variant.name == "dark") {
			continue // nothing is saved: each language and each theme once shows that every screen opens
		}
		test.ApplyTheme(t, variantTheme{v: variant.v})
		// The tall phone shows the whole Totals page, charts below the fold included.
		for _, size := range []fyne.Size{{Width: 520, Height: 700}, {Width: 360, Height: 640}, {Width: 360, Height: 2400}} {
			for _, screen := range []struct {
				name string
				open func(*ui)
			}{
				{"entries", func(*ui) {}},
				{"totals", func(u *ui) { u.showPage(1) }},
				{"edit", func(u *ui) { u.edit(u.entries[1]) }},
				{"new", func(u *ui) { u.addEntry("Продукты") }},
				{"new-from-receipt", func(u *ui) { // on a computer the same as new
					u.addEntry("Продукты")
					if b := find(u.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Icon == theme.MediaPhotoIcon() }); b != nil {
						test.Tap(b)
					}
				}},
				{"categories", func(u *ui) { u.edit(u.entries[1]); u.newCategoryField(ledger.Expense, "Дети").open("") }},
				{"categories-found", func(u *ui) { u.edit(u.entries[1]); u.newCategoryField(ledger.Expense, "Дети").open("ко") }},
				{"day", func(u *ui) { u.showPage(1); u.showDay(u.entries[1].Date) }},
				{"welcome", func(u *ui) { u.settings(true) }},
				{"first-run", func(u *ui) { firstRun(t, u.w, lang) }},
				{"first-run-new", func(u *ui) { firstRun(t, u.w, lang); pickWay(u.w, "Новая семья") }},
				{"first-run-code", func(u *ui) { firstRun(t, u.w, lang); pickWay(u.w, "Войти по коду") }},
				{"new-ledger", func(u *ui) { u.pick(u.home.Ledgers[1]); u.reload() }},
				{"joined", func(u *ui) {
					u.pick(u.home.Ledgers[1])
					_ = u.store.Set("joined", "1")
					u.reload()
					_ = u.store.Set("joined", "")
				}},
				{"tip", func(u *ui) { openTips(t, u) }},
				{"tip-lock", func(u *ui) { // on a computer the entries, which have no such tip
					_ = u.home.Set("tips", "devices edit statement find overview categories trends")
					u.reload()
					closeTips(t, u.home)
				}},
				{"quarter", func(u *ui) {
					defer func(f func() time.Time) { now = f }(now)
					now = func() time.Time { return closedQuarter().AddDate(0, 3, settling) }
					_ = u.store.Set("quarter", "")
					u.reload()
					_ = u.store.Set("quarter", closedQuarter().Format("2006-01"))
				}},
				{"trends-quarter-closed", func(u *ui) {
					defer func(f func() time.Time) { now = f }(now)
					now = func() time.Time { return closedQuarter().AddDate(0, 3, settling) }
					u.openQuarter(closedQuarter())
				}},
				{"trends-quarter-settling", func(u *ui) {
					defer func(f func() time.Time) { now = f }(now)
					now = func() time.Time { return closedQuarter().AddDate(0, 3, 0) }
					u.openQuarter(closedQuarter())
				}},
				{"new-release", func(u *ui) { packaged(u, "0.4.0", u.reload) }},
				{"news", func(u *ui) { packaged(u, "0.4.0", func() { u.reload(); u.showNews(u.newRelease(), u.moreNews()) }) }},
				{"settings-new-release", func(u *ui) { packaged(u, "0.4.0", func() { u.showPage(2) }) }},
				{"about-new-release", func(u *ui) { packaged(u, "0.4.0", func() { u.showPage(2); u.aboutPage() }) }},
				{"about", func(u *ui) { packaged(u, "", func() { u.showPage(2); u.aboutPage() }) }},
				{"licenses", func(u *ui) { u.showPage(2); u.licensesPage() }},
				{"license", func(u *ui) {
					u.showPage(2)
					u.licensesPage()
					find(u.view, func(r *menuRow) bool { return r.title == "Phosphor Icons" }).onTap()
				}},
				{"tip-overview", func(u *ui) { u.showPage(1); openTips(t, u) }},
				{"tip-trends", func(u *ui) { u.showPage(1); u.showSection(sectionTrends); openTips(t, u) }},
				{"guide", func(u *ui) { u.showPage(2); u.guidePage() }},
				{"settings", func(u *ui) { packaged(u, "", func() { u.showPage(2) }) }},
				{"family-settings", func(u *ui) { u.showPage(2); u.settings(false) }},
				{"locked", func(u *ui) { // the entries on a computer, which has no lock
					_ = u.home.Set("lock", "on")
					u.lock()
					_ = u.home.Set("lock", "")
				}},
				{"all-families", func(u *ui) { u.showPage(2); u.familyList() }},
				{"sync-page", func(u *ui) { u.showPage(2); u.syncPage() }},
				{"totals-categories", func(u *ui) { u.showPage(1); u.showSection(sectionCategories) }},
				{"totals-days", func(u *ui) { u.showPage(1); u.showSection(sectionDays) }},
				{"trends", func(u *ui) { u.showPage(1); u.showSection(sectionTrends) }},
				{"trends-quarters", func(u *ui) { u.scale = 1; u.showPage(1); u.showSection(sectionTrends) }},
				{"trends-years", func(u *ui) { u.scale = 2; u.showPage(1); u.showSection(sectionTrends) }},
				{"months", func(u *ui) { u.pickMonth() }},
				{"theme-menu", func(u *ui) {
					u.showPage(2)
					find(u.view, func(r *menuRow) bool { return r.title == tr("Тема") }).onTap()
				}},
				{"scrolled", func(u *ui) {
					u.pages[0].ScrollToBottom()
					u.showUp()
				}},
				{"import", func(u *ui) { u.importFile() }},
				{"statement", func(u *ui) { // every line the question may have
					e := u.entries[0]
					bank := ledger.Entry{ID: "BANKBANKBANKBANKA", Kind: e.Kind, Date: e.Date, Category: "Прочее", Amount: e.Amount + 100, Currency: e.Currency, Checked: "import"}
					fresh, old, kin := bank, u.entries[2], bank
					fresh.ID, fresh.Amount = "BANKBANKBANKBANKB", e.Amount*3
					kin.ID, kin.Note = "BANKBANKBANKBANKC", "ИВАНОВ ИВАН ИВАНОВИЧ 40817810000000000002: Перевод"
					if err := u.offerStatement(importer.Statement{Entries: []ledger.Entry{bank, fresh, old, kin}, Holder: "Иванов Иван Иванович", Account: "40817810000000000002"}); err != nil {
						t.Fatal(err)
					}
				}},
				{"pdf-password", func(u *ui) { u.askPassword(nil, true) }},
				{"restore", func(u *ui) { u.restore(); u.parsing.Wait() }},
				{"restore-confirm", func(u *ui) { u.confirmRestore(ledger.Backup{Taken: time.Now(), Undo: true}) }},
				{"deleted", func(u *ui) {
					var es []ledger.DeletedEntry
					for i, e := range u.entries { // longer than a phone, over two days
						es = append(es, ledger.DeletedEntry{Entry: e, Deleted: time.Now().AddDate(0, 0, -7*(i/3))})
					}
					es[1].Date = "2025-12-30" // a year other than this one shows
					u.pickDeleted(u.store, es)
					test.Tap(find[*check](u.w.Canvas().Overlays().Top(), nil))
				}},
				{"deleted-empty", func(u *ui) { u.deletedEntries(); u.parsing.Wait() }},
				{"new-family-code", func(u *ui) { u.askFamily(ledger.NewFamilyCode(), u.store) }},
				{"families", func(u *ui) { u.familyMenu() }},
				{"new-family", func(u *ui) { u.newFamily() }},
				{"family-qr", func(u *ui) { u.showQR(ledger.NewFamilyCode()) }},
				{"leave", func(u *ui) { u.confirmLeave() }},
				{"empty", func(u *ui) { u.shiftMonth(1) }}, // months before hold history
				{"date-picker", func(u *ui) { u.edit(u.entries[1]); test.Tap(find[*dateField](u.w.Canvas().Overlays().Top(), nil)) }},
				{"picked", func(u *ui) {
					test.Tap(find(u.shelf, func(a *tapArea) bool { return strings.HasPrefix(tileText(a), tr("Продукты")) }))
				}},
				{"search", func(u *ui) { u.search.SetText("Makro") }},
				{"search-open", func(u *ui) { u.openSearch() }},
				{"search-year", func(u *ui) { u.search.SetText("бензин"); u.lookOver(periodYear) }},
				{"search-all", func(u *ui) { u.search.SetText("папа больше 4 000"); u.lookOver(periodAll) }},
				{"empty-search", func(u *ui) { u.shiftMonth(1); u.search.SetText("бензин"); u.lookOver(periodYear) }},
				{"by-note-all", func(u *ui) { u.showPage(1); u.byNoteOver(ledger.Expense, "", periodAll) }},
				{"scoped", func(u *ui) {
					u.setScope(ledger.Expense, "Прочее", "Debit Card Spending: Ref Code EDC64511 MAKRO")
				}},
				{"by-note", func(u *ui) { u.showPage(1); u.byNote(ledger.Expense, "Продукты") }},
				{"by-note-year", func(u *ui) {
					u.showPage(1)
					u.byNoteOver(ledger.Expense, "Продукты", periodYear)
				}},
				{"by-note-own", func(u *ui) { u.showPage(1); u.byNote(ledger.Expense, "Рыбалка") }},
				{"edit-own", func(u *ui) { u.showPage(1); u.editCategory(ledger.Expense, "Рыбалка") }},
				{"forget", func(u *ui) { u.showPage(2); u.familyList(); u.confirmForget(u.home.Left()[0], func() {}) }},
				{"settings-lost", func(u *ui) {
					_ = u.home.Set("lock", "on")
					defer func() { _ = u.home.Set("lock", "") }()
					u.home.SettingsLost = true
					u.settingsLost()
				}},
				{"sync-status", func(u *ui) {
					u.sync.on, u.sync.brought = true, time.Now()
					u.onSync("192.168.1.7", nil)
					u.onSync("192.168.1.9", ledger.ErrOtherVersion)
					u.onSync("192.168.1.12", &ledger.Farewell{Store: u.store, Why: ledger.NewCode})
					u.onSync("192.168.1.15", &ledger.Farewell{Store: u.store, Why: ledger.Left}) // calm: no problem
					u.onSync("192.168.1.20", ledger.ErrOtherFamily)                              // a neighbour's
					u.running[u.store].backupErr = &os.PathError{Op: "mkdir", Path: "backups", Err: errors.New("Access is denied.")}
					u.sync.quiet = fmt.Sprintf(tr("Давно не было синхронизации: %s"), fmt.Sprintf(tr("%s — %d дн. назад"), "Мама", 12))
					u.showStatus()
				}},
			} {
				name := screen.name
				if size.Height > 1000 {
					if name != "totals" && !strings.HasPrefix(name, "trends") && name != "guide" {
						continue
					}
					name += "-full"
				}
				if Scan, AskOwner, Share = nil, nil, nil; size.Width < 400 { // a phone
					Scan = func(_ func(int) string, _ func(string) bool, entry func(ledger.Entry), _ func()) {
						entry(ledger.Entry{Kind: ledger.Expense, Amount: 123450, Currency: "RUB"})
					}
					AskOwner = func(string, func(Owner)) {}
					Share = func(string) {}
				}
				w := test.NewWindow(nil)
				w.Resize(size)
				u := newUI(w, home)
				if len(u.entries) != wantEntries {
					t.Fatalf("got %d entries, want %d", len(u.entries), wantEntries)
				}
				screen.open(u)
				// The real driver re-lays out when min sizes change; the test canvas only on resize.
				w.Resize(size.SubtractWidthHeight(1, 1))
				w.Resize(size)
				if dir == "" { // drawing it for nobody to see is half the work
					w.Close()
					continue
				}
				img := w.Canvas().Capture()
				w.Close()
				writePNG(t, filepath.Join(dir, fmt.Sprintf("%s-%s-%s-%.0f.png", name, lang, variant.name, size.Width)), img)
			}
		}
	}
}

// TestDockCaptionsFit: on a phone narrower than any in the screenshots every caption still fits its column.
func TestDockCaptionsFit(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{})
	home, _ := testHome(t)
	if err := home.Set("lang", "ru"); err != nil { // the longer captions
		t.Fatal(err)
	}
	w := test.NewWindow(nil)
	defer w.Close()
	newUI(w, home)
	w.Resize(fyne.NewSize(301, 600)) // the test canvas lays out only when resized
	w.Resize(fyne.NewSize(300, 600))
	items := 0
	walk(w.Content(), func(o fyne.CanvasObject) bool {
		if n, ok := o.(*navItem); ok && n.text != nil {
			items++
			if got := fyne.MeasureText(n.label, n.text.TextSize, fyne.TextStyle{Bold: true}).Width; got > n.Size().Width-2*theme.InnerPadding() {
				t.Errorf("caption %q is %.0f wide in a %.0f column", n.label, got, n.Size().Width)
			}
		}
		return false
	})
	if items != 3 {
		t.Errorf("found %d pages in the dock, want 3", items)
	}
}

// TestPresetHues: every spending preset but "Прочее" has its group's hue, so none falls back to a hash, and no
// category hue is income's gold.
func TestPresetHues(t *testing.T) {
	for _, c := range expenseCategories {
		if _, ok := categoryHues[c]; !ok && c != "Прочее" {
			t.Errorf("preset %q has no hue", c)
		}
	}
	for _, c := range categoryColors {
		if palette[c] == palette[colorNameIncomeMark] {
			t.Errorf("%s is income's gold", c)
		}
	}
}

// TestPresetIcons: Fyne draws an icon for every preset, no two presets of a kind share one, and it stands out from its
// tint in both variants: 4.5:1 on a spending hue, which a letter may also sit on, 3:1 on gold and grey.
func TestPresetIcons(t *testing.T) {
	test.NewTempApp(t)
	u := &ui{}
	for _, v := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		test.ApplyTheme(t, variantTheme{v: v})
		for kind, presets := range map[string][]string{ledger.Expense: expenseCategories, ledger.Income: incomeCategories} {
			owner := map[string]string{}
			for _, c := range presets {
				res := u.categoryIcon(c)
				if res == nil {
					t.Errorf("preset %q has no icon", c)
					continue
				}
				if o := owner[res.Name()]; o != "" {
					t.Errorf("%q and %q share the icon %s", o, c, res.Name())
				}
				owner[res.Name()] = c

				e := ledger.Entry{Kind: kind, Category: c}
				chip := newChip(chipSize)
				u.setChip(chip, e)
				ink := ink(categoryColor(e))
				drawn, ground := glyph(t, chip, ink)
				if drawn < 20 { // the three dots of "Прочее" are the smallest
					t.Errorf("variant %d: %q draws %d pixels of %s", v, c, drawn, res.Name())
				}
				least := 4.5
				if kind == ledger.Income || c == "Прочее" {
					least = 3
				}
				if got := contrast(color.NRGBAModel.Convert(themeColor(ink)).(color.NRGBA), ground); got < least {
					t.Errorf("variant %d: the icon of %q has contrast %.2f on its tint, want %.1f", v, c, got, least)
				}
			}
		}
	}
}

// TestOwnIcons: Fyne draws every icon to pick for a category of the family's own, each is there once and is no preset's.
// The names below are in families' data: add new ones, never edit or drop one to make a change pass.
func TestOwnIcons(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{})
	for _, name := range strings.Fields(`coffee bread pizza ice-cream cake wine beer-bottle car taxi bicycle train sailboat tent
		fish cat dog tree plant flower soccer-ball swimming-pool music-notes ticket book-open camera palette hammer
		paint-roller washing-machine bed first-aid-kit tooth eyeglasses sneaker handbag storefront package briefcase
		piggy-bank heart star`) {
		if !slices.Contains(ownIcons, name) {
			t.Errorf("%q is gone: families that picked it see a letter", name)
		}
	}
	seen := map[string]bool{}
	for _, name := range categoryIcons {
		seen[name] = true
	}
	for _, name := range ownIcons {
		if seen[name] {
			t.Errorf("%q is taken", name)
		}
		seen[name] = true
		chip := newChip(chipSize)
		drawChip(chip, categoryColors[0], drawing(name), "")
		if drawn, _ := glyph(t, chip, categoryInks[0]); drawn < 40 { // the thin swimming pool has 54
			t.Errorf("%q draws %d pixels", name, drawn)
		}
	}
	seen["qr-code"], seen["share-network"] = true, true // no category's: the buttons by the family code
	if files, err := iconFiles.ReadDir("icons"); err != nil || len(files) != len(seen) {
		t.Errorf("%d icon files for %d names, %v", len(files), len(seen), err)
	}
}

// glyph is how many pixels a chip draws in ink, and the colour of its ground.
func glyph(t *testing.T, chip fyne.CanvasObject, ink fyne.ThemeColorName) (drawn int, ground color.NRGBA) {
	w := test.NewTempWindow(t, container.NewStack(canvas.NewRectangle(themeColor(colorNameSurface)), chip))
	w.Resize(fyne.NewSize(60, 60))
	img := w.Canvas().Capture()
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	c := color.NRGBAModel.Convert(themeColor(ink)).(color.NRGBA)
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if at(x, y) == c {
				drawn++
			}
		}
	}
	return drawn, at(14, 30)
}

// TestDockContrast: the caption of the page shown has 4.5:1 on the dock's glass, over a card and between cards.
func TestDockContrast(t *testing.T) {
	for v := range 2 {
		glass := palette[colorNameGlass][v].(color.NRGBA)
		over := func(b color.NRGBA) color.NRGBA {
			mix := func(top, below uint8) uint8 {
				return uint8((int(top)*int(glass.A) + int(below)*(255-int(glass.A))) / 255)
			}
			return color.NRGBA{R: mix(glass.R, b.R), G: mix(glass.G, b.G), B: mix(glass.B, b.B), A: 0xff}
		}
		for _, ground := range []fyne.ThemeColorName{colorNameSurface, theme.ColorNameBackground} {
			if got := contrast(palette[colorNameAccent][v].(color.NRGBA), over(palette[ground][v].(color.NRGBA))); got < 4.5 {
				t.Errorf("variant %d: contrast %.2f over %s, want 4.5", v, got, ground)
			}
		}
	}
}

// contrast is WCAG's contrast ratio of two opaque colours.
func contrast(a, b color.NRGBA) float64 {
	lum := func(c color.NRGBA) float64 {
		part := func(v uint8) float64 {
			if x := float64(v) / 255; x > 0.04045 {
				return math.Pow((x+0.055)/1.055, 2.4)
			}
			return float64(v) / 255 / 12.92
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// TestCategoryRowEllipsis: a long category name on Totals ends in "…" on a narrow screen instead of being cut off.
func TestCategoryRowEllipsis(t *testing.T) {
	test.NewTempApp(t)
	row := (&ui{}).categoryRow(ledger.Expense, "Благотворительность", money(1234567.89), nil)
	row.Resize(fyne.NewSize(200, row.MinSize().Height))
	name := find(row, func(r *widget.RichText) bool { return r.String() == "Благотворительность" })
	var shown []string
	for _, o := range test.WidgetRenderer(name).Objects() {
		if text, ok := o.(*canvas.Text); ok {
			shown = append(shown, text.Text)
		}
	}
	if len(shown) == 0 || !strings.HasSuffix(shown[0], "…") {
		t.Errorf("name shows %q, want it cut with an ellipsis", shown)
	}
}

// TestShorten: a long category name is cut to fit a quick button, a short one is left alone, and a chip keeps the shop
// a bank's note ends with.
func TestShorten(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{})
	if got := shorten("Жильё", quickText, buttonText); got != "Жильё" {
		t.Errorf("short name became %q", got)
	}
	got := shorten("Благотворительность", quickText, buttonText)
	if w := buttonText(got); !strings.HasSuffix(got, "…") || w > quickText {
		t.Errorf("long name became %q, %.0f wide", got, w)
	}
	label := scopeLabel("Прочее", "Debit Card Spending: Ref Code MAKRO")
	if w := buttonText(label); !strings.HasPrefix(label, tr("Прочее")+" · ") || !strings.HasSuffix(label, "MAKRO") || !strings.Contains(label, "…") || w > scopeText {
		t.Errorf("a bank note's chip became %q, %.0f wide", label, w)
	}
}

// TestCompact: a cell's amount stays short from hundreds to millions, a car bought in a day included.
func TestCompact(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "ru"
	for x, want := range map[float64]string{850: "850", 8500: "8,5к", 999000: "999к", 1500000: "1,5м", 12000000: "12м"} {
		if got := compact(x); got != want {
			t.Errorf("compact(%v) = %q, want %q", x, got, want)
		}
	}
}

// TestQuickNamesFit: an empty month's quick buttons show whole names in a wide window and cut ones on a phone,
// which they never widen.
func TestQuickNamesFit(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{})
	home, _ := testHome(t)
	if err := home.Set("lang", "ru"); err != nil {
		t.Fatal(err)
	}
	w := test.NewWindow(nil)
	defer w.Close()
	u := newUI(w, home)
	for _, width := range []float32{520, 320} {
		w.Resize(fyne.NewSize(width+1, 700)) // the test canvas lays out only when resized
		w.Resize(fyne.NewSize(width, 700))
		if got := w.Content().MinSize().Width; got > 320 {
			t.Errorf("%.0f px: the empty month needs %.0f px, more than a phone's 320", width, got)
		}
		cut := 0
		for i, o := range u.quick.Objects {
			b, name := o.(*widget.Button), u.quick.Layout.(quickLayout)[i]
			if b.MinSize().Width > b.Size().Width {
				t.Errorf("%.0f px: %q needs %.0f px of a %.0f px button", width, b.Text, b.MinSize().Width, b.Size().Width)
			}
			if b.Text != name {
				cut++
			}
		}
		if want := map[float32]bool{520: false, 320: true}[width]; (cut > 0) != want {
			t.Errorf("%.0f px: %d of %q cut, want cut: %v", width, cut, u.quick.Layout, want)
		}
	}
}

func TestMissingText(t *testing.T) {
	defer func(l, c string) { language, mainCurrency = l, c }(language, mainCurrency)
	for _, c := range []struct {
		main          string
		inMain, inUSD int
		ru, en        string
	}{
		{"RUB", 0, 1, "В $ без учёта 1 записи: курс ещё не загружен", "1 entry left out in $: rate not loaded yet"},
		{"RUB", 11, 11, "Без учёта 11 записей: курс ещё не загружен", "11 entries left out: rate not loaded yet"},
		{"RUB", 21, 23, "В ₽ без учёта 21 записи, в $ без учёта 23: курс ещё не загружен", "21 entries left out in ₽, 23 in $: rate not loaded yet"},
		{"THB", 2, 3, "В THB без учёта 2 записей, в $ без учёта 3: курс ещё не загружен", "2 entries left out in THB, 3 in $: rate not loaded yet"},
	} {
		for l, want := range map[string]string{"ru": c.ru, "en": c.en} {
			if language, mainCurrency = l, c.main; missingText(c.inMain, c.inUSD, "2026-12-01") != want {
				t.Errorf("%s: %q, want %q", l, missingText(c.inMain, c.inUSD, "2026-12-01"), want)
			}
		}
	}
}

// TestTranslations fails when a UI string has no English version.
func TestTranslations(t *testing.T) {
	keys := slices.Concat(expenseCategories, incomeCategories, monthNames, monthShort, weekdayShort, weekdayNames, kindLabels, importer.Columns[:7])
	scan := func(files []string, re *regexp.Regexp) {
		for _, file := range files {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range re.FindAllSubmatch(src, -1) {
				s, err := strconv.Unquote(string(m[1]))
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, s)
			}
		}
	}
	sources := func(dir string) []string {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(files, func(f string) bool { return strings.HasSuffix(f, "_test.go") })
	}
	scan(sources("."), regexp.MustCompile(`tr\(("(?:[^"\\]|\\.)*")\)`))
	scan(sources("../importer"), regexp.MustCompile(`fail\(("(?:[^"\\]|\\.)*")`))
	if len(keys) < 80 {
		t.Fatalf("found only %d strings: is the tr( pattern still right?", len(keys))
	}
	for _, k := range keys {
		if _, ok := en[k]; !ok {
			t.Errorf("no English for %q", k)
		}
	}
}

// TestFyneSystemLanguage: Fyne's words are in the app's language whatever the system's, one Fyne does not know included.
func TestFyneSystemLanguage(t *testing.T) {
	saved := language
	t.Cleanup(func() {
		language = saved
		translateFyne()
	})
	for _, system := range []string{"C", "ru_RU", "de_DE", "pt_BR", "zh_HK", "tt_RU"} {
		for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
			t.Setenv(env, system)
		}
		for _, w := range [][2]string{{"ru", "Да"}, {"en", "Yes"}} {
			language = w[0]
			translateFyne()
			if got := fynelang.L("Yes"); got != w[1] {
				t.Errorf("system %s, app %s: %q, want %q", system, language, got, w[1])
			}
		}
	}
}

// TestFyneTranslations: every word Fyne writes by itself has its line in both of our files, and every language it has words
// in is on our list, so a new Fyne cannot bring back words in the system's language.
func TestFyneTranslations(t *testing.T) {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "fyne.io/fyne/v2").Output()
	if errors.Is(err, exec.ErrNotFound) {
		t.Skip("no go tool to find Fyne's sources")
	} else if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	used := regexp.MustCompile(`\blang\.[LX]\(("(?:[^"\\]|\\.)*")`)
	for _, pkg := range []string{"dialog", "widget"} {
		files, err := filepath.Glob(filepath.Join(strings.TrimSpace(string(dir)), pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range used.FindAllSubmatch(src, -1) {
				key, err := strconv.Unquote(string(m[1]))
				if err != nil {
					t.Fatal(err)
				}
				keys[key] = true
			}
		}
	}
	if len(keys) < 15 {
		t.Fatalf("found only %d words: is the lang.L( pattern still right?", len(keys))
	}
	own, err := filepath.Glob(filepath.Join(strings.TrimSpace(string(dir)), "lang", "translations", "base.*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range own {
		own[i] = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "base."), ".json")
	}
	if !slices.Equal(own, fyneLanguages) {
		t.Errorf("Fyne has words in %q, fyneLanguages are %q", own, fyneLanguages)
	}
	var files [2]map[string]any
	for i, words := range [][]byte{fyneRu, fyneEn} {
		if err := json.Unmarshal(words, &files[i]); err != nil {
			t.Fatal(err)
		}
		for key := range files[i] {
			keys[key] = true
		}
	}
	for key := range keys {
		if files[0][key] == nil || files[1][key] == nil {
			t.Errorf("no line for Fyne's %q: Russian %v, English %v", key, files[0][key], files[1][key])
		}
	}
}

// TestCategoryKey: a preset picked in English, or a category typed in another letter case, is stored under
// the name already in use, so totals don't split.
func TestCategoryKey(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "en"
	used := []string{"Кот", "кот", "Кофе", "Пёс"} // most used first
	for in, want := range map[string]string{
		"Groceries": "Продукты", "Salary": "Зарплата", "Other": "Прочее", "Продукты": "Продукты", "Coffee": "Coffee",
		"Fuel": "Заправка", "Sold items": "Продажа вещей", "Gifts": "Подарки",
		"groceries": "Продукты", "ЗАПРАВКА": "Заправка", "кот": "Кот", "КОФЕ": "Кофе", "Ёж": "Ёж",
		"Жилье": "Жильё", "ЖИЛЬЕ": "Жильё", "пес": "Пёс", "ПЕС": "Пёс", "Кофё": "Кофе",
		"Дом  и быт": "Дом и быт", " Новая   категория ": "Новая категория", "Netflix  и кино": "Netflix и кино",
		// \x43 is a Latin C, \x4b a Latin K, \x61 a Latin a: a word typed partly in the English layout
		"\x43порт": "Спорт", "\x4bот": "Кот", "Рыбалк\x61": "Рыбалка",
	} {
		if got := categoryKey(in, used); got != want {
			t.Errorf("categoryKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCategoryName: of all names that are also words of the interface only the presets are translated, and each finds its
// category again as shown.
func TestCategoryName(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "en"
	for c, english := range en {
		want := c
		if isPreset(c) {
			want = english
		}
		if got := categoryName(c); got != want {
			t.Errorf("category %q reads %q, want %q", c, got, want)
		}
		if got := categoryKey(want, []string{c}); got != c {
			t.Errorf("%q typed finds %q, want %q", want, got, c)
		}
	}
}

// TestScaleLabels: chart scales step in round numbers and label them in full with the main currency, in the reader's number format.
func TestScaleLabels(t *testing.T) {
	for span, want := range map[float32]float32{0: 1, 3: 1, 9: 2.5, 43000: 20000, 61000: 20000, 160000: 50000, 1e6: 250000} {
		if got := niceStep(span); got != want {
			t.Errorf("niceStep(%v) = %v, want %v", span, got, want)
		}
	}
	defer func(l, c string) { language, mainCurrency = l, c }(language, mainCurrency)
	for _, c := range []struct {
		lang, main string
		x          float64
		want       string
	}{{"ru", "RUB", 500, "500 ₽"}, {"ru", "RUB", 50000, "50 000 ₽"}, {"ru", "RUB", 2.5, "2,5 ₽"}, {"ru", "RUB", -20000, "−20 000 ₽"}, {"ru", "RUB", 2.5e6, "2 500 000 ₽"},
		{"en", "RUB", 1500, "1,500 ₽"}, {"en", "CZK", 1500, "1,500 Kč"}} {
		language, mainCurrency = c.lang, c.main
		if got := scaleLabel(c.x); got != c.want {
			t.Errorf("%s scaleLabel(%v) = %q, want %q", c.lang, c.x, got, c.want)
		}
	}
}

// TestKindToggle: tapping a segment picks it and reports it, as the entry form's radio did.
func TestKindToggle(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{})
	kinds := []string{"Расход", "Доход"}
	var picked []string
	k := newKindToggle(kinds, func(s string) { picked = append(picked, s) })
	if k.Selected != kinds[0] {
		t.Fatalf("starts with %q, want %q", k.Selected, kinds[0])
	}
	test.Tap(find(k, func(s *kindSegment) bool { return s.label == "Доход" }))
	if k.Selected != kinds[1] || !slices.Equal(picked, []string{kinds[1]}) {
		t.Errorf("after tapping Доход: selected %q, picked %v", k.Selected, picked)
	}
	test.Tap(find(k, func(s *kindSegment) bool { return s.label == "Расход" }))
	if k.Selected != kinds[0] || !slices.Equal(picked, []string{kinds[1], kinds[0]}) {
		t.Errorf("after tapping Расход: selected %q, picked %v", k.Selected, picked)
	}
}
