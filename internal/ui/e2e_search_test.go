package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// at puts d's clock at noon of day, "2006-01-02", with its month on screen.
func (d *device) at(day string) {
	d.t.Helper()
	clock(d.t, day)
	d.showMonth(day[:7])
}

// file saves entries past the form, a line each: date, category, sum in roubles, then author and note if any. A sum with
// a plus is income.
func (d *device) file(lines ...string) {
	d.t.Helper()
	for _, l := range lines {
		f := append(strings.Split(l, "|"), "", "")
		kind := ledger.Expense
		if strings.HasPrefix(f[2], "+") {
			kind = ledger.Income
		}
		sum, err := ledger.RU.Parse(strings.TrimPrefix(f[2], "+"))
		if err == nil {
			_, err = d.u.store.Save(ledger.Entry{Kind: kind, Date: f[0], Category: f[1], Amount: sum, Currency: "RUB", Author: f[3], Note: f[4]})
		}
		if err != nil {
			d.t.Fatalf("%s: %v", l, err)
		}
	}
	d.u.reload()
}

// look types q into the search over a period and wants found under it.
func (d *device) look(q, over, found string) {
	d.t.Helper()
	d.set(d.u.search, q)
	if over != "" {
		d.pill(over)
	}
	if got := d.found(); got != found {
		d.t.Errorf("%q over %q says\n%q, want\n%q", q, over, got, found)
	}
}

// found is what the search says of its answer, its lines in one.
func (d *device) found() string {
	var lines []string
	for _, l := range d.u.found.Segments {
		lines = append(lines, l.Textual())
	}
	return strings.Join(lines, " · ")
}

// TestE2EFamilyQuestions goes through the family questions that a search or Totals answer, over two years of a
// family's entries. The sums are added up by hand.
func TestE2EFamilyQuestions(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.at("2026-12-24") // a Thursday
	for m := time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local); m.Year() < 2027; m = m.AddDate(0, 1, 0) {
		month, makro, cinema := m.Format("2006-01"), "10000", "299"
		switch month {
		case "2026-11":
			makro = "16000"
		case "2026-12":
			makro = "12000"
		}
		if month >= "2026-09" {
			cinema = "399"
		}
		d.file(month+"-05|Зарплата|+100000", month+"-10|Продукты|"+makro+"|Мама|Makro", month+"-08|Подписки|"+cinema+"|Папа|Кино")
		if m.Year() == 2026 {
			d.file(month + "-12|Коммуналка|" + map[bool]string{true: "9000", false: "5000"}[month == "2026-01"])
		}
	}
	d.file("2025-05-15|Кэшбэк|+900", "2026-03-15|Кэшбэк|+500", "2026-09-15|Кэшбэк|+700",
		"2026-11-03|Заправка|2500|Папа|Бензин", "2026-12-03|Заправка|2000|Папа", "2026-12-07|Прочее|1500|Папа|LUKOIL AZS 77",
		"2025-12-30|Транспорт|900|Папа|такси", "2026-05-20|Транспорт|600|Папа|Yandex Go", "2026-12-12|Транспорт|400|Мама|Такси", "2026-12-02|Транспорт|70|Мама|Метро",
		"2026-02-10|Здоровье|1200|Мама|Аптека", "2026-10-20|Здоровье|8000|Папа|Стоматолог",
		"2025-04-01|Благотворительность|3000", "2025-10-01|Благотворительность|2000", "2026-04-01|Благотворительность|1000",
		"2025-03-20|Страховка|8500|Папа|ОСАГО", "2026-03-20|Страховка|9000|Папа|ОСАГО",
		"2026-12-19|Кафе и рестораны|1100|Мама", "2026-12-15|Кафе и рестораны|700|Папа",
		"2025-10-05|Путешествия|7000|Папа|Отель", "2026-10-03|Путешествия|30000|Папа|Отель", "2026-10-12|Путешествия|12000|Папа|Билеты", "2026-10-13|Путешествия|5000|Папа|Чемодан")

	d.tapTile("Поиск")
	const year, all = "12 месяцев", "Всё время"
	d.look("бензин", "", "Найдено 2 · потрачено 3 500,00 ₽ · из них в «Прочем» 1 на 1 500,00 ₽") // 1
	d.look("такси", year, "Найдено 2 · 2026 · потрачено 1 000,00 ₽")                             // 2
	d.look("здоровье", year, "Найдено 2 · 2026 · потрачено 9 200,00 ₽")                          // 3
	d.look("makro", all, "Найдено 24 · янв 2025 – дек 2026 · потрачено 248 000,00 ₽")            // 4
	d.want(texts(d.u.spreadBox), "Больше всего: 2026, 128 000,00 ₽")
	d.look("пожертвования 2025", "", "Найдено 2 · 2025 · потрачено 5 000,00 ₽")         // 5
	d.look("страховка", all, "Найдено 2 · янв 2025 – дек 2026 · потрачено 17 500,00 ₽") // 6
	d.want(d.rows()[0].text, "20 мар, пятница", "9 000,00")
	d.want(d.rows()[1].text, "20 мар 2025, четверг")
	d.look("кэшбэк", year, "Найдено 2 · 2026 · получено 1 200,00 ₽")     // 9
	d.look("подписки", year, "Найдено 12 · 2026 · потрачено 3 988,00 ₽") // 10: 8 × 299 + 4 × 399
	d.look("продукты", year, "Найдено 12 · 2026 · потрачено 128 000,00 ₽")
	d.want(texts(d.u.spreadBox), "В среднем за полный месяц 10 545,45 ₽")                                  // 21: 116 000 over 11 months, December runs
	d.look("расходы больше 10 000", year, "Найдено 4 · больше 10 000,00 ₽ · 2026 · потрачено 70 000,00 ₽") // 22
	d.look("расходы до 300", year, "Найдено 9 · до 300,00 ₽ · 2026 · потрачено 2 462,00 ₽")                // 23
	d.look("коммуналка", year, "Найдено 12 · 2026 · потрачено 64 000,00 ₽")
	d.want(texts(d.u.spreadBox), "Больше всего: янв 2026, 9 000,00 ₽")                                           // 25
	d.look("мама кафе", "Месяц", "Найдено 1 · потрачено 1 100,00 ₽")                                             // 8
	d.look("расходы выходные", "Месяц", "Найдено 3 · потрачено 6 500,00 ₽")                                      // 26: the 12th and the 19th
	d.look("с 3 по 12 октября", "", "Найдено 6 · 3–12 окт 2026 · потрачено 57 399,00 ₽ · получено 100 000,00 ₽") // 24
	d.look("makro", "", "Найдено 1 · потрачено 12 000,00 ₽")
	d.tapIcon(theme.NavigateBackIcon())
	if got := d.found(); got != "Найдено 1 · потрачено 16 000,00 ₽" { // 7
		t.Errorf("Makro last month says %q", got)
	}
	d.tapIcon(theme.NavigateNextIcon())

	d.tap("Итоги")
	moved := func(against string, rows ...string) {
		t.Helper()
		card := texts(d.card("Что изменилось"))
		d.want(card, against)
		last := 0
		for _, r := range rows {
			at := strings.Index(card, r)
			if at < last {
				t.Errorf("%s: %q is missing or out of place in %s", against, r, card)
			}
			last = max(at, last)
		}
	}
	d.pill("Динамика")
	moved("Дек 2026 против ноя 2026, за те же дни", "Расходы | −730,00 ₽", "Продукты | −4 000,00 ₽", // 18
		"Кафе и рестораны | +1 800,00 ₽", "Прочее | +1 500,00 ₽", "Заправка | −500,00 ₽", "Транспорт | +470,00 ₽ | было 0,00 ₽, стало 470,00 ₽")
	d.want(texts(d.card("Подорожали регулярные платежи")), "Кино | 399,00 RUB | +33% · было 299,00 · с сен 2026 · Подписки") // 28
	d.pill("Кварталы")
	moved("4 кв. 2026 против 3 кв. 2026, за те же дни", "Расходы | +71 470,00 ₽ | было 45 997,00 ₽, стало 117 467,00 ₽", // 19, 20
		"Путешествия | +47 000,00 ₽", "Здоровье | +8 000,00 ₽", "Продукты | +8 000,00 ₽", "Заправка | +4 500,00 ₽", "Кафе и рестораны | +1 800,00 ₽")
	d.pill("Годы")
	moved("2026 против 2025, за те же дни", "Расходы | +126 970,00 ₽ | было 144 088,00 ₽, стало 271 058,00 ₽", "Коммуналка | +64 000,00 ₽")
	d.want(texts(d.card("Баланс по годам")), "Отложено 1 986 054,00 ₽, считая с 2025") // 14
	if got := d.cells("Категории по годам", "Расходы"); !slices.Equal(got, []string{"145к", "271,1к"}) {
		t.Errorf("spending by year is %q", got)
	}
	if got := d.cells("Категории по годам", "Благотворительность"); !slices.Equal(got, []string{"5к", "1к"}) {
		t.Errorf("charity by year is %q", got)
	}

	d.pill("Категории") // 27
	test.Tap(find(d.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Расходы") }))
	d.pill(year)
	said := texts(d.screen())
	d.want(said, "Расходы · 2026", "271 058,00 ₽", "Больше всего: окт 2026, 70 399,00 ₽", "Makro | 128 000,00 ₽ | записей: 12")
	if strings.Index(said, "Makro") > strings.Index(said, "Отель") {
		t.Errorf("the shop that took the most is not first: %s", said)
	}
	test.Tap(find(d.screen(), func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Makro") }))
	if d.u.scopeChip.Text != "Makro" || len(d.u.shown) != 12 {
		t.Errorf("a tap on the shop shows the chip %q over %d entries, want Makro over 12", d.u.scopeChip.Text, len(d.u.shown))
	}
}

// cells are the amounts of the row named name in the heat table titled title.
func (d *device) cells(title, name string) (out []string) {
	d.t.Helper()
	row := find(d.card(title), func(c *fyne.Container) bool {
		return len(c.Objects) == 2 && texts(c.Objects[0]) == name
	})
	if row == nil {
		d.t.Fatalf("no row %q in %s", name, texts(d.card(title)))
	}
	walk(row.Objects[1], func(o fyne.CanvasObject) bool {
		if c, ok := o.(*colorText); ok {
			out = append(out, c.Text)
		}
		return false
	})
	return out
}

// TestE2ESearchPeriods: the search looks over the month, 12 months or all time, from an empty month too, and keeps on
// over an entry of another month edited or deleted from it. An entry without a rate is named, not passed over.
func TestE2ESearchPeriods(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.at("2027-01-15")
	if papa.u.shelfRow.Visible() {
		t.Error("a family without entries has a search")
	}
	papa.file("2025-06-10|Транспорт|300|Папа|Такси", "2026-06-11|Транспорт|500|Папа|Такси", "2026-12-12|Транспорт|700|Папа|Такси", "2026-12-13|Продукты|900")
	if !papa.u.empty.Visible() {
		t.Error("the empty January has no hamster")
	}
	papa.tapTile("Поиск")
	if !papa.u.hints.Visible() || papa.u.overRow.Visible() || papa.u.empty.Visible() {
		t.Errorf("the open search shows hints %t, periods %t, the hamster %t", papa.u.hints.Visible(), papa.u.overRow.Visible(), papa.u.empty.Visible())
	}
	papa.look("такси", "", "Ничего не найдено")
	papa.look("такси", "12 месяцев", "Найдено 2 · июн 2026 – янв 2027 · потрачено 1 200,00 ₽")
	papa.want(papa.rows()[0].text, "12 дек 2026, суббота")
	papa.look("такси", "Всё время", "Найдено 3 · июн 2025 – янв 2027 · потрачено 1 500,00 ₽")

	papa.u.list.open(1)
	papa.form(field{"Сумма", "550"})
	papa.look("такси", "", "Найдено 3 · июн 2025 – янв 2027 · потрачено 1 550,00 ₽")

	// Mama changes an entry of another month while Papa is about to delete it from the search: he is asked again.
	exchange(papa, mama)
	r := papa.rows()[0]
	test.TapSecondary(r.box)
	mama.showMonth("2026-12")
	mama.open("Транспорт")
	mama.form(field{"Сумма", "750"})
	exchange(papa, mama)
	papa.tap("Да")
	papa.want(texts(papa.screen()), "Запись изменилась. Удалить?", "750,00 RUB")
	papa.tap("Да")
	papa.look("такси", "", "Найдено 2 · июн 2025 – янв 2027 · потрачено 850,00 ₽")

	if _, err := papa.u.store.Save(ledger.Entry{Kind: ledger.Expense, Date: "2026-07-01", Category: "Транспорт", Amount: 10000, Currency: "THB", Note: "такси"}); err != nil {
		t.Fatal(err)
	}
	papa.u.reload()
	papa.look("такси больше 200", "", "Найдено 3 · больше 200,00 ₽ · июн 2025 – янв 2027 · потрачено 850,00 ₽ · Без учёта 1 записи: курс ещё не загружен")

	test.Tap(papa.u.search.ActionItem.(*widget.Button))
	if papa.u.over != periodMonth || !papa.u.empty.Visible() {
		t.Error("the search closed, yet its period or its results stay")
	}
	// A category picked on the shelf over 12 months, and back with the tile.
	papa.showMonth("2026-12")
	papa.tapTile("Продукты")
	papa.pill("12 месяцев")
	papa.want(papa.found(), "Найдено 1", "2026", "900,00 ₽")
	papa.tapTile("Продукты")
	if papa.u.overRow.Visible() || papa.u.over != periodMonth || len(papa.u.shown) != 1 {
		t.Errorf("the tile let go: periods %t, %d entries", papa.u.overRow.Visible(), len(papa.u.shown))
	}
}

// TestE2ESearchHints: a hint of the search types itself in, in either language.
func TestE2ESearchHints(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	defer func(l string) { language = l }(language)
	d.at("2026-12-24")
	d.file("2026-12-12|Продукты|20000", "2026-12-14|Продукты|100", "2026-11-05|Продукты|777")
	for _, lang := range []string{"Русский", "English"} {
		if lang != "Русский" {
			d.choose("Язык", lang)
			d.tap("Entries")
		}
		for i, want := range []string{"20 000", "100", "20 000", "777"} {
			d.tapTile(tr("Поиск"))
			hint := []string{map[string]string{"Русский": "больше 10 000", "English": "over 10,000"}[lang], map[string]string{"Русский": "до 300", "English": "under 300"}[lang], tr("выходные"), "1–10 " + tr("ноя")}[i]
			d.pill(hint)
			if len(d.u.shown) != 1 || !strings.Contains(strings.ReplaceAll(fmt.Sprint(ledger.RU.Amount(d.u.shown[0].Amount)), ",00", ""), want) {
				t.Errorf("%s: %q finds %v, want %s alone", lang, hint, d.u.shown, want)
			}
			d.u.closeSearch()
		}
	}
}

// TestE2ESearchSaysTheTruth: what a search adds up is what it says it does, and it never lies over what is under it.
func TestE2ESearchSaysTheTruth(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.at("2026-06-15")
	for m := 1; m <= 12; m++ {
		papa.file(fmt.Sprintf("2025-%02d-10|Транспорт|1000|Папа|Такси", m))
	}
	papa.file("2024-12-20|Страховка|9000|Папа|ОСАГО 2025", "2026-05-02|Продукты|700|Мама", "0202-01-05|Продукты|5|Мама")
	exchange(papa, mama)
	papa.tapTile("Поиск")
	papa.look("такси 2025", "12 месяцев", "Найдено 12 · 2025 · потрачено 12 000,00 ₽") // all of the year, though the 12 months begin in July
	papa.want(texts(papa.u.spreadBox), "В среднем за полный месяц 1 000,00 ₽")
	papa.look("с 7 января по 7 марта 2025", "", "Найдено 2 · 7 янв – 7 мар 2025 · потрачено 2 000,00 ₽")
	if said := texts(papa.u.spreadBox); strings.Contains(said, "В среднем") {
		t.Errorf("an average month over parts of months: %s", said)
	}
	papa.look("страховка 2025", "", "Ничего не найдено · 2025")
	papa.look("осаго 2025", "", "Найдено 1 · дек 2024 – июн 2026 · потрачено 9 000,00 ₽") // by its text, so not as of 2025
	papa.look("такси кофе", "Всё время", "Ничего не найдено · дек 2024 – июн 2026 · нет записей со словом «кофе»")
	papa.look("продукты", "", "Найдено 2 · дек 2024 – июн 2026 · потрачено 705,00 ₽") // a mistyped year neither hides nor stretches

	papa.look("страховка кофе", "", "Ничего не найдено · дек 2024 – июн 2026 · нет записей со словом «кофе»")
	papa.look("страховка такси", "", "Ничего не найдено · дек 2024 – июн 2026 · нет записей, где есть всё сразу")
	papa.look("такси октябрь и декабрь", "", "Ничего не найдено · окт 2025 · нет записей со словом «декабрь»")
	papa.look("такси октябрь и ноябрь", "", "Найдено 2 · окт – ноя 2025 · потрачено 2 000,00 ₽")
	papa.look("такси с октября 2025", "", "Найдено 3 · окт 2025 – июн 2026 · потрачено 3 000,00 ₽")
	papa.look("расходы не больше 700", "", "Найдено 2 · не больше 700,00 ₽ · дек 2024 – июн 2026 · потрачено 705,00 ₽")
	papa.look("страховка за апр", "", "Ничего не найдено · апр 2026")
	if papa.u.overRow.Visible() {
		t.Error("the days are named, yet a period is there to pick")
	}

	// A category stays picked in an empty month: it says so in the hamster's place.
	test.Tap(papa.u.search.ActionItem.(*widget.Button))
	papa.showMonth("2026-05")
	papa.tapTile("Продукты")
	papa.showMonth("2026-06")
	if papa.u.empty.Visible() || !papa.u.found.Visible() || papa.found() != "Ничего не найдено" {
		t.Errorf("a category in an empty month: the hamster %t, %q", papa.u.empty.Visible(), papa.found())
	}

	// Mama moves an entry to another month and changes it while Papa is about to delete it.
	papa.showMonth("2026-05")
	test.TapSecondary(papa.rows()[0].box)
	mama.showMonth("2026-05")
	mama.open("Продукты")
	mama.form(field{"Дата", "2026-04-02"}, field{"Сумма", "7000"})
	exchange(papa, mama)
	papa.tap("Да")
	papa.want(texts(papa.screen()), "Запись изменилась. Удалить?", "7 000,00 RUB")
}

// TestE2ESearchSumsWhole: on a narrow phone a sum of millions is not torn between its thousands.
func TestE2ESearchSumsWhole(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.at("2026-12-24")
	d.w.Resize(fyne.NewSize(360, 800))
	d.file("2026-11-03|Дом и быт|1621572.98", "2026-11-05|Зарплата|+2011300", "2025-11-05|Зарплата|+2011300")
	d.look("расходы больше 100 000 за все время", "", "Найдено 1 · больше 100 000,00 ₽ · ноя 2025 – дек 2026 · потрачено 1 621 572,98 ₽")
	d.look("1–10 ноя", "", "Найдено 2 · 1–10 ноя 2026 · потрачено 1 621 572,98 ₽ · получено 2 011 300,00 ₽")
	const sums = "потрачено 1 621 572,98 ₽ · получено 2 011 300,00 ₽"
	if find(d.u.found, func(l *canvas.Text) bool { return l.Text == sums }) == nil {
		t.Errorf("the sums are torn: %s", texts(d.u.found))
	}
}

// TestE2EFirstSpans: a family that began in the middle of a quarter is not told it spends three times as much since.
func TestE2EFirstSpans(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.at("2027-02-20")
	d.file("2026-11-10|Продукты|20000", "2026-12-10|Продукты|20000", "2027-01-10|Продукты|20000", "2027-02-10|Продукты|21000")
	d.tap("Итоги")
	d.pill("Динамика")
	d.pill("Кварталы")
	d.want(texts(d.card("Что изменилось")), "1 кв. 2027 против 4 кв. 2026, за те же дни", "было 20 000,00 ₽, стало 21 000,00 ₽")

	mama := install(t, "Мама", family, "Русский")
	mama.at("2027-01-15")
	mama.file("2026-12-10|Продукты|20000", "2027-01-10|Продукты|10000", "2027-03-01|Продукты|3000") // the last one planned ahead
	mama.tap("Итоги")
	mama.pill("Динамика")
	mama.pill("Кварталы")
	if said := texts(mama.u.sections[sectionTrends]); strings.Contains(said, "Что изменилось") {
		t.Errorf("a plan for March is set against December: %s", said)
	}
}

// TestE2EQuarterVerdict: a quarter closes two weeks after its end, as statements come late. For a month from then on the
// entries tell how it closed, by the sums as they are now, until the cross; a tap opens it among the trends. There a
// quarter closed is in plus or in minus and one before that only under way. Nothing is judged without a rate or for a
// family that enters no income, and no card tells of a quarter entered in part.
func TestE2EQuarterVerdict(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.at("2027-01-14") // a month without an entry yet
	d.file("2025-11-10|Зарплата|+500000", "2025-11-10|Продукты|400000",
		"2026-05-10|Зарплата|+800000", "2026-05-10|Продукты|961700",
		"2026-08-10|Зарплата|+800000", "2026-08-10|Продукты|800000",
		"2026-10-10|Зарплата|+900000", "2026-12-31|Продукты|738000.50")

	report := func(title string, want ...string) {
		t.Helper()
		d.want(texts(d.card(title)), want...)
	}
	labels := func(o fyne.CanvasObject) (out []string) { // of bars, which texts passes over
		walk(o, func(o fyne.CanvasObject) bool {
			if l, ok := o.(*colorText); ok {
				out = append(out, l.Text)
			}
			return false
		})
		return out
	}
	looks := func(title string, m mood, ink fyne.ThemeColorName) {
		t.Helper()
		sum := find(d.card(title), func(r *widget.RichText) bool { return strings.Contains(r.String(), "₽") })
		if got := sum.Segments[0].(*widget.TextSegment).Style.ColorName; d.u.teller.mood != m || got != ink {
			t.Errorf("%s: the hamster's mood is %d and the sum %q, want %d and %q", title, d.u.teller.mood, got, m, ink)
		}
	}
	d.wantTip(0, "")
	d.tap("Итоги")
	d.pill("Динамика")
	d.pill("Кварталы")
	d.showMonth("2026-12")
	report("4 кв. 2026: подводим итоги", "+161 999,50 ₽", "Закроется 15 янв. Добавьте записи, которых не хватает")
	looks("4 кв. 2026: подводим итоги", moodWork, "")
	if s := texts(d.card("4 кв. 2026: подводим итоги")); strings.Contains(s, "за квартал") || strings.Contains(s, "цель") || strings.Contains(s, "Весь") || len(labels(d.card("4 кв. 2026: подводим итоги"))) > 0 {
		t.Errorf("a quarter not closed yet says %s", s)
	}
	d.tap("Записи")
	d.at("2027-01-15")
	d.wantTip(0, "4 кв. 2026 закрыт в плюсе | [] | +161 999,50 ₽ | Отложено 17%, цель 20%Весь год: +299,50 ₽ | Итоги квартала")
	d.file("2026-12-20|Техника|200000||Телевизор") // a statement loaded late
	d.wantTip(0, "4 кв. 2026 закрыт в минусе | [] | −38 000,50 ₽ | Расходы больше доходовВесь год: −199 700,50 ₽")
	d.file("2026-12-21|Премия|+218000.50")
	d.wantTip(0, "+180 000,00 ₽ | Отложено 16%, цель 20%")
	for _, goal := range []struct {
		month   string
		percent int
		want    string
	}{{"2027-01", 50, "цель 20%"}, {"2026-12", 10, "цель 10%"}, {"2026-12", 20, "цель 20%"}} { // the one the quarter ended with
		if err := d.u.store.SetGoal(goal.month, goal.percent); err != nil {
			t.Fatal(err)
		}
		d.u.reload()
		d.wantTip(0, goal.want)
	}

	test.Tap(find[*tapArea](d.u.tips[0], nil))
	if d.u.page != 1 || d.u.title.Text != "Декабрь 2026" || d.card("С января") != nil || d.card("Подорожали регулярные платежи") != nil {
		t.Errorf("the card opens page %d, %s: %s", d.u.page, d.u.title.Text, texts(d.u.sections[sectionTrends]))
	}
	report("4 кв. 2026 закрыт в плюсе", "+180 000,00 ₽", "Отложено 16%, цель 20%",
		"Доходы | 1 118 000,50 ₽ | за квартал +40% | Расходы | 938 000,50 ₽ | за квартал +17% | Весь 2026 год | +18 300,00 ₽") // of 2025 there is a part of its quarter
	looks("4 кв. 2026 закрыт в плюсе", moodNorm, colorNameIncome)
	d.file("2025-10-01|Такси|100")
	report("4 кв. 2026 закрыт в плюсе", "за квартал +40% · за год +124%", "за квартал +17% · за год +134%")
	sums := labels(d.card("Баланс по кварталам"))
	if want := []string{"4 кв", "+99,9к", "1 кв", "0", "2 кв", "−162к", "3 кв", "0", "4 кв", "+180к", "2025", "2026"}; !slices.Equal(sums, want) {
		t.Errorf("the balance by quarter says %q, want %q", sums, want)
	}
	d.showMonth("2026-07")
	report("3 кв. 2026 закрыт в ноль", "0,00 ₽", "Отложено 0%, цель 20%", "за квартал 0%")
	if s := texts(d.card("3 кв. 2026 закрыт в ноль")); strings.Contains(s, "Весь") {
		t.Errorf("the whole year is summed up after its third quarter: %s", s)
	}
	d.showMonth("2026-04")
	report("2 кв. 2026 закрыт в минусе", "−161 700,00 ₽", "Расходы больше доходов")
	looks("2 кв. 2026 закрыт в минусе", moodMinus, colorNameExpense)
	d.showMonth("2026-02")
	if s := texts(d.u.sections[sectionTrends]); strings.Contains(s, "1 кв. 2026") {
		t.Errorf("a quarter without an entry is judged: %s", s)
	}
	d.showMonth("2027-02")
	report("1 кв. 2027 ещё идёт", "Осталось дней: 76", "Доходы | 0,00 ₽")
	d.file("2027-01-01|Зарплата|+1000")
	if s := texts(d.card("1 кв. 2027 ещё идёт")); !strings.Contains(s, "+1 000,00 ₽") || strings.Contains(s, "за квартал") || strings.Contains(s, "цель") {
		t.Errorf("a quarter still running says %s", s)
	}
	looks("1 кв. 2027 ещё идёт", moodWork, "")
	d.showMonth("2027-05")
	if s := texts(d.u.sections[sectionTrends]); strings.Contains(s, "2 кв. 2027 ") {
		t.Errorf("a quarter to come is judged: %s", s)
	}

	d.tap("Записи")
	d.showMonth("2027-01")
	dated := func(way, month, date string) { // a month left unseen in December would date new entries then
		t.Helper()
		if d.u.title.Text != month {
			t.Errorf("%s from a closed quarter leads to %s, want %s", way, d.u.title.Text, month)
		}
		if way != "the coin" {
			d.tap("Добавить")
		}
		if got := d.item("Дата").(*dateField).date; got != date {
			t.Errorf("%s from a closed quarter dates a new entry %s, want %s", way, got, date)
		}
		d.tap("Отмена")
		d.tap("Записи")
		d.showMonth("2027-01")
	}
	for _, way := range []struct {
		name, month, date string
		leave             func()
	}{
		{"the dock", "Январь 2027", "2027-01-15", func() { d.tap("Записи") }},
		{"Back", "Январь 2027", "2027-01-15", func() { d.u.goBack() }},
		{"a finger", "Январь 2027", "2027-01-15", func() { d.u.turnPage(-1) }},
		{"the coin", "Декабрь 2026", "2027-01-15", func() { d.tap("Добавить") }}, // it stays, to see what the entry makes of it
		{"settings", "Январь 2027", "2027-01-15", func() { d.tap("Настройки"); d.tap("Записи") }},
		{"an arrow", "Ноябрь 2026", "2026-11-01", func() { d.showMonth("2026-11"); d.tap("Записи") }},
		{"a day", "Декабрь 2026", "2026-12-01", func() { d.u.showDay("2026-12-21"); d.tap("Открыть в записях") }},
		{"a note", "Декабрь 2026", "2026-12-01", func() {
			d.u.byNote(ledger.Expense, "Техника")
			test.Tap(find(d.screen(), func(a *tapArea) bool { return strings.HasPrefix(texts(a), "Телевизор") }))
		}},
	} {
		test.Tap(find[*tapArea](d.u.tips[0], nil))
		way.leave()
		dated(way.name, way.month, way.date)
	}

	d.at("2027-01-31")
	d.add(field{"Дата", "2026-12-31"}, field{"Категория", "Продукты"}, field{"Сумма", "10"}, field{"Валюта", "THB"})
	d.wantTip(0, "") // its rate is not out yet
	d.u.scale = 1
	d.showMonth("2026-12")
	report("4 кв. 2026 закрыт", "Без учёта 1 записи: курс ещё не загружен")
	d.fetchRates("2026-12-31")
	d.u.reload()
	d.wantTip(0, "4 кв. 2026 закрыт в плюсе")
	for _, late := range []bool{false, true} { // a month that ends before the card is tapped, or after
		d.at("2027-01-31")
		d.u.reload()
		if late {
			clock(t, "2027-02-01")
		}
		test.Tap(find[*tapArea](d.u.tips[0], nil))
		clock(t, "2027-02-01")
		d.tap("Записи")
		dated("midnight", "Февраль 2027", "2027-02-01")
	}
	d.at("2027-02-14")
	d.wantTip(0, "4 кв. 2026 закрыт в плюсе")
	d.at("2027-02-15")
	d.u.reload()
	d.wantTip(0, "") // the news are a month old
	d.at("2027-04-14")
	d.wantTip(0, "")
	d.at("2027-04-15")
	d.u.reload()
	d.wantTip(0, "1 кв. 2027 закрыт в плюсе | [] | +1 000,00 ₽ | Отложено 100%, цель 50% | Итоги квартала")
	if got, want := labels(d.u.tips[0]), []string{"2", "3", "4", "1"}; !slices.Equal(got, want) {
		t.Errorf("the card has the bars of quarters %q, want %q", got, want)
	}
	d.closeTip(0)
	d.restart()
	d.wantTip(0, "")
	d.file("2027-05-10|Зарплата|+1000")
	d.at("2027-07-15")
	d.wantTip(0, "2 кв. 2027 закрыт в плюсе") // the cross was for the one before

	mama := install(t, "Мама", "", "Русский")
	mama.at("2027-01-20")
	mama.file("2026-10-10|Продукты|20000", "2027-01-05|Продукты|1000")
	mama.wantTip(0, "")
	mama.u.openQuarter(time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local))
	if s := texts(mama.u.sections[sectionTrends]); strings.Contains(s, "закрыт") || !strings.Contains(s, "Баланс по кварталам") {
		t.Errorf("a family that enters no income is judged: %s", s)
	}

	son := install(t, "Сын", "", "Русский") // came in the middle of a quarter
	son.at("2027-01-20")
	son.file("2026-11-10|Зарплата|+50000", "2026-12-10|Продукты|20000")
	son.wantTip(0, "")
	son.file("2026-08-10|Продукты|1000")
	son.wantTip(0, "4 кв. 2026 закрыт в плюсе")
	if s := son.tip(0); strings.Contains(s, "Весь год") {
		t.Errorf("half a year is summed up as a whole one: %s", s)
	}
}
