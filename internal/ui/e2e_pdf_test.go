package ui

// End-to-end scenario for bank statements in PDF. Same devices and helpers as e2e_test.go.

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
	"greedster/internal/samples"
)

// importPDFFile feeds a statement as the picker does and waits for the background parse to show its dialog.
func (d *device) importPDFFile(data []byte) {
	d.t.Helper()
	if err := d.u.importFrom(data); err != nil {
		d.t.Fatal(err)
	}
	d.u.parsing.Wait()
}

func TestE2EBankStatementPDF(t *testing.T) {
	test.NewTempApp(t)
	mama := install(t, "Мама", family, "Русский")
	// Mama typed one card payment herself before the statement came.
	mama.add(field{"Дата", "2026-12-05"}, field{"Категория", "Продукты"}, field{"Сумма", "80"}, field{"Валюта", "THB"}, field{"Заметка", "кофе"})
	locked := samples.KBankLocked

	// Before the picker the app names the banks whose statements it reads.
	mama.u.importFile()
	mama.want(texts(mama.screen()), "KBank, Bangkok Bank, Банк «Санкт-Петербург», Сбербанк, ВТБ, Совкомбанк «Халва»")
	mama.tap("Отмена")

	// The bank locked the file: a wrong password asks again, the right one opens it.
	mama.importPDFFile(locked)
	mama.unlock("1234")
	mama.want(strings.Join(mama.screenTexts(), " | "), "Неверный пароль") // the hint under the field
	mama.want(mama.unlock("secret"), "Операций в выписке: 4, новых: 3.", "Сверено с внесёнными вручную: 1.")
	mama.want(mama.confirm(), "Добавлено: 3, уже были: 1")
	mama.showMonth("2026-12")
	mama.wantRow("Прочее", "Payment: Paid for Ref X0016 Rent Co., LTD.", "Мама", "4 500,00")
	mama.wantRow("Прочее", "Transfer Deposit: From X5678 MS. EXAMPLE", "5 000,00")
	mama.wantRow("Продукты", "✓", "кофе", "80,00")
	mama.wantNoRow("EDC64445") // the payment she typed is not there twice

	// The same statement again adds nothing.
	mama.importPDFFile(locked)
	mama.want(mama.unlock("secret"), "Операций в выписке: 4, новых: 0.", "Загружены раньше: 4.")
	mama.want(mama.confirm(), "Добавлено: 0, уже были: 4")
}

// A statement checks what the family typed by hand: a sum typed from memory becomes the statement's on both devices,
// an entry the statement does not have stays as typed, and two that fit one payment are left for a person to sort out.
func TestE2EStatementChecksTypedEntries(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	typed := func(date, category, sum, note string) {
		mama.add(field{"Дата", date}, field{"Категория", category}, field{"Сумма", sum}, field{"Валюта", "THB"}, field{"Заметка", note})
	}
	typed("2026-12-02", "Продукты", "1500", "рынок") // paid by card, booked the next day as 1,520
	typed("2026-12-05", "Подарки", "700", "наличные")
	typed("2026-12-09", "Кафе и рестораны", "300", "обед")
	typed("2026-12-10", "Транспорт", "310", "такси")
	exchange(mama, papa)

	statement := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 MAKRO"}, Amount: -152000},
		{Date: "2026-12-10", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64512 GRAB"}, Amount: -30500},
	}})...)
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 1.", "Сверено с внесёнными вручную: 1.",
		"Из них сумма станет как в выписке: 1.", "Возможно, внесены дважды: 2.", "Внесены вручную, в выписке не найдены: 1.")
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 1")
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Продукты", "2 дек", "✓ · Мама · рынок", "1 520,00")
		d.wantRow("Прочее", "10 дек", "✓ · Папа · Debit Card Spending: Ref Code EDC64512 GRAB", "305,00")
		d.wantRow("Подарки", "5 дек", "Мама · наличные", "700,00")
		d.wantRow("Кафе и рестораны", "9 дек", "Мама · обед", "300,00")
		d.wantRow("Транспорт", "10 дек", "Мама · такси", "310,00")
	}
	mama.open("Продукты")
	mama.want(strings.Join(mama.screenTexts(), " | "), "сверено с выпиской")

	// Mama knows better: the mark goes, and the same statement does not take her sum away again.
	mama.submit(field{"Сумма", "1510"})
	exchange(mama, papa)
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 0.", "Загружены раньше: 2.")
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 2")
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Продукты Мама · рынок", "2 дек", "1 510,00")
	}
	mama.open("Продукты")
	if got := strings.Join(mama.screenTexts(), " | "); strings.Contains(got, "сверено с выпиской") {
		t.Errorf("an entry edited since still says it is confirmed: %s", got)
	}
}

// A year's statement on a clean install: the chains everybody knows are filed at once, and what else its owner moves by hand
// takes the rest of its shop or person along without a question, on every device and in later statements. A shop needs one
// such choice, a known name and a person two of like amounts, and a friend, who pays back, follows none.
func TestE2EStatementShopsFiled(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	type tx struct {
		who  string
		baht int64 // income if positive
	}
	day := 0
	load := func(txs ...tx) {
		t.Helper()
		var out []samples.Tx
		for _, x := range txs {
			day++
			s := samples.Tx{Date: fmt.Sprintf("2026-12-%02d", day), Amount: x.baht * 100, Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", day), x.who}}
			if strings.HasSuffix(x.who, "+") {
				s.Desc, s.Details = []string{"Transfer Withdrawal"}, []string{"To " + x.who}
				if x.baht > 0 {
					s.Desc, s.Details = []string{"Transfer Deposit"}, []string{"From BBL " + x.who}
				}
			}
			out = append(out, s)
		}
		papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: out})...))
		papa.want(papa.confirm(), fmt.Sprintf("Добавлено: %d, уже были: 0", len(txs)))
		papa.showMonth("2026-12")
	}
	// want checks the categories of the entries whose notes name who, by their amounts.
	want := func(d *device, who string, want map[int64]string) {
		t.Helper()
		es, err := d.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, e := range es {
			if strings.Contains(e.Note, who) {
				got[e.Amount/100] = e.Category
			}
		}
		if !maps.Equal(got, want) {
			name, _ := d.u.store.Get("name")
			t.Errorf("%s: %s lies in %v, want %v", name, who, got, want)
		}
	}
	// move opens the entry of that amount in the form and picks another category.
	move := func(who string, baht int64, category string) {
		t.Helper()
		es, err := papa.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(es, func(e ledger.Entry) bool { return strings.Contains(e.Note, who) && e.Amount == baht*100 })
		papa.u.edit(es[i])
		papa.form(field{"Категория", category}) // fails if a question stands there after it
	}

	load(tx{"MAKRO", -900}, tx{"MAKRO", -1000}, tx{"MAKRO", -1100}, tx{"MAKRO", -9000},
		tx{"SOMCHAI GARAGE", -400}, tx{"SOMCHAI GARAGE", -500}, tx{"SOMCHAI GARAGE", -6000},
		tx{"X7788 MR. KITTI S+", -800}, tx{"X7788 MR. KITTI S+", -1000}, tx{"X7788 MR. KITTI S+", -1500}, tx{"X7788 MR. KITTI S+", -8000}, tx{"X1111 MR. KITTI S+", -900},
		tx{"X4321 MISS NOK P+", -300}, tx{"X4321 MISS NOK P+", -310}, tx{"X4321 MISS NOK P+", -320}, tx{"X9876 NOK PETCH+", 200})
	want(papa, "MAKRO", map[int64]string{900: "Продукты", 1000: "Продукты", 1100: "Продукты", 9000: "Продукты"})
	want(papa, "GARAGE", map[int64]string{400: "Прочее", 500: "Прочее", 6000: "Прочее"})

	// The garage: one choice tells, in the row its chip shows too, and a wrong pick is put right in one go.
	papa.u.setScope(ledger.Expense, "Прочее", "SOMCHAI GARAGE")
	papa.u.filter()
	move("GARAGE", 500, "Подарки")
	want(papa, "GARAGE", map[int64]string{400: "Подарки", 500: "Подарки", 6000: "Подарки"})
	if papa.u.scope != nil {
		t.Error("the chip of the emptied row stays")
	}
	move("GARAGE", 500, "Прочее")
	want(papa, "GARAGE", map[int64]string{400: "Прочее", 500: "Прочее", 6000: "Прочее"})
	move("GARAGE", 500, "Мотосервис")
	move("GARAGE", 6000, "Подарки") // one of its own kind leaves the rest
	want(papa, "GARAGE", map[int64]string{400: "Мотосервис", 500: "Мотосервис", 6000: "Подарки"})

	// A known chain: one gift takes nothing along, a second choice takes the like amounts.
	move("MAKRO", 1000, "Дом и быт")
	want(papa, "MAKRO", map[int64]string{900: "Продукты", 1000: "Дом и быт", 1100: "Продукты", 9000: "Продукты"})
	move("MAKRO", 1100, "Дом и быт")
	makro := map[int64]string{900: "Дом и быт", 1000: "Дом и быт", 1100: "Дом и быт", 9000: "Продукты"}
	want(papa, "MAKRO", makro)

	// Grab is a ride or a dinner: a known name, so one choice tells nothing of the rest.
	load(tx{"GRAB", -150}, tx{"GRAB", -160}, tx{"GRAB", -170}, tx{"GRAB", -900})
	move("GRAB", 150, "Транспорт")
	want(papa, "GRAB", map[int64]string{150: "Транспорт", 160: "Прочее", 170: "Прочее", 900: "Прочее"})
	move("GRAB", 160, "Транспорт")
	want(papa, "GRAB", map[int64]string{150: "Транспорт", 160: "Транспорт", 170: "Транспорт", 900: "Прочее"})

	// The mechanic, paid by transfers: two choices take the like amounts, not a loan nor his namesake's. The tile stays.
	papa.tapTile("Прочее")
	move("KITTI", 800, "Мотосервис")
	want(papa, "X7788", map[int64]string{800: "Мотосервис", 1000: "Прочее", 1500: "Прочее", 8000: "Прочее"})
	move("KITTI", 1000, "Мотосервис")
	want(papa, "X7788", map[int64]string{800: "Мотосервис", 1000: "Мотосервис", 1500: "Мотосервис", 8000: "Прочее"})
	want(papa, "X1111", map[int64]string{900: "Прочее"})
	if papa.u.scope == nil || papa.u.scope.category != "Прочее" {
		t.Error("the tile of what is left to file is off")
	}
	papa.u.removeScope()

	// A friend, who sent money too.
	move("NOK", 300, "Кафе и рестораны")
	move("NOK", 310, "Кафе и рестораны")
	want(papa, "X4321", map[int64]string{300: "Кафе и рестораны", 310: "Кафе и рестораны", 320: "Прочее"})

	load(tx{"MAKRO", -950}, tx{"SOMCHAI GARAGE", -450}, tx{"X7788 MR. KITTI S+", -900}, tx{"X7788 MR. KITTI S+", -7000}, tx{"X4321 MISS NOK P+", -305})
	exchange(papa, mama)
	makro[950] = "Дом и быт"
	for _, d := range []*device{papa, mama} {
		want(d, "MAKRO", makro)
		want(d, "GARAGE", map[int64]string{400: "Мотосервис", 450: "Прочее", 500: "Мотосервис", 6000: "Подарки"}) // two kinds by now: it takes 3 to tell
		want(d, "X7788", map[int64]string{800: "Мотосервис", 900: "Мотосервис", 1000: "Мотосервис", 1500: "Мотосервис", 7000: "Прочее", 8000: "Прочее"})
		want(d, "X4321", map[int64]string{300: "Кафе и рестораны", 305: "Прочее", 310: "Кафе и рестораны", 320: "Прочее"})
	}

	// The next choice disagrees: what the app had filed by the two before is unclear again.
	move("X7788", 900, "Подарки")
	want(papa, "X7788", map[int64]string{800: "Мотосервис", 900: "Подарки", 1000: "Мотосервис", 1500: "Прочее", 7000: "Прочее", 8000: "Прочее"})

	// A landlord turns out to be a friend: once a statement shows money back, what the app filed is unclear too.
	load(tx{"X5555 MRS. DAO L+", -5000}, tx{"X5555 MRS. DAO L+", -5100}, tx{"X5555 MRS. DAO L+", -5200})
	move("DAO", 5000, "Жильё")
	move("DAO", 5100, "Жильё")
	want(papa, "X5555", map[int64]string{5000: "Жильё", 5100: "Жильё", 5200: "Жильё"})
	load(tx{"X6666 DAO LEK+", 700})
	want(papa, "X5555", map[int64]string{5000: "Жильё", 5100: "Жильё", 5200: "Прочее"})
}

// A person who picks a category often writes what it was for over the bank's note: the rest follows all the same, and stays
// when that choice is gone, though one more payment goes elsewhere.
func TestE2EStatementShopsFiledByRewrittenNote(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(fmt.Sprintf("the bank's note lost %v", lost), func(t *testing.T) { testRewrittenNote(t, lost) })
	}
}

func testRewrittenNote(t *testing.T, lost bool) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	var txs []samples.Tx
	for i, baht := range []int64{400, 500, 600, 6000} {
		txs = append(txs, samples.Tx{Date: fmt.Sprintf("2026-12-%02d", i+1), Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", i), "SOMCHAI GARAGE"}, Amount: -baht * 100})
	}
	papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...))
	papa.want(papa.confirm(), "Добавлено: 4, уже были: 0")
	papa.showMonth("2026-12")
	edit := func(baht int64, fields ...field) {
		t.Helper()
		es, err := papa.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })])
		papa.form(fields...)
	}
	want := func(categories ...string) {
		t.Helper()
		es, err := papa.u.store.Entries() // newest first
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range slices.Backward(es) {
			got = append(got, e.Category)
		}
		if !slices.Equal(got, categories) {
			t.Errorf("400, 500, 600 and 6000 lie in %q, want %q", got, categories)
		}
	}
	if lost {
		edit(500, field{"Категория", "Мотосервис"})
		papa.loseNote(500)
	} else {
		edit(500, field{"Категория", "Мотосервис"}, field{"Заметка", "Замена масла"})
	}
	want("Мотосервис", "Мотосервис", "Мотосервис", "Мотосервис")
	edit(6000, field{"Категория", "Подарки"})
	want("Мотосервис", "Мотосервис", "Мотосервис", "Подарки")

	// Of two choices one is taken back: the other still holds the rest.
	edit(400, field{"Категория", "Прочее"})
	edit(400, field{"Категория", "Мотосервис"})
	edit(6000, field{"Категория", "Мотосервис"})
	edit(6000, field{"Категория", "Подарки"})
	want("Мотосервис", "Мотосервис", "Мотосервис", "Подарки")

	// The other may be the one with the rewritten note: 600 went by that, so it does not go along, now or at a second try.
	edit(400, field{"Категория", "Дети"})
	want("Дети", "Мотосервис", "Прочее", "Подарки")
	edit(400, field{"Категория", "Прочее"})
	edit(400, field{"Категория", "Дети"})
	want("Дети", "Мотосервис", "Прочее", "Подарки")
}

// The next statement goes where the family put the last one's payments, though every note was written over since: the
// bank's own is kept beside it, on the other device too. One lost to an older version comes back with its statement.
func TestE2EStatementFollowsRewrittenNotes(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	statement := func(month string, baht map[string][]int64) []byte {
		var txs []samples.Tx
		for _, who := range slices.Sorted(maps.Keys(baht)) {
			for _, b := range baht[who] {
				tx := samples.Tx{Date: fmt.Sprintf("%s-%02d", month, len(txs)+1), Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", len(txs)), who}, Amount: -b * 100}
				switch who {
				case "KITTI":
					tx.Desc, tx.Details = []string{"Transfer Withdrawal"}, []string{"To X7788 MR. KITTI S+"}
				case "ATM":
					tx.Desc, tx.Details = []string{"Cash Withdrawal"}, []string{"ATM KBANK CHIANG MAI 3"}
				}
				txs = append(txs, tx)
			}
		}
		return samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...)
	}
	edit := func(baht int64, fields ...field) {
		t.Helper()
		es, err := papa.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })])
		papa.form(fields...)
	}
	want := func(d *device, month string, want map[int64]string) {
		t.Helper()
		es, err := d.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, e := range es {
			if strings.HasPrefix(e.Date, month) {
				got[e.Amount/100] = e.Category
			}
		}
		if !maps.Equal(got, want) {
			name, _ := d.u.store.Get("name")
			t.Errorf("%s: %s lies in %v, want %v", name, month, got, want)
		}
	}
	october := statement("2026-10", map[string][]int64{"SOMCHAI GARAGE": {400}, "BAAN SHOP": {700}, "KITTI": {1000, 1100}, "ATM": {3000}})
	papa.importPDFFile(october)
	papa.want(papa.confirm(), "Добавлено: 5, уже были: 0")
	papa.showMonth("2026-10")
	edit(400, field{"Заметка", "Замена масла"}, field{"Сумма", "410"}) // the sum too, and the category only later
	edit(410, field{"Категория", "Мотосервис"}, field{"Заметка", "Масло и фильтр"})
	edit(1000, field{"Категория", "Автосервис"}, field{"Заметка", "Механику"})
	edit(1100, field{"Категория", "Автосервис"}, field{"Заметка", "Ему же"})
	edit(3000, field{"Категория", "Продукты"}, field{"Заметка", "На рынок"})
	edit(700, field{"Категория", "Дом и быт"})
	papa.loseNote(700)
	exchange(papa, mama)

	november := map[int64]string{450: "Мотосервис", 4000: "Мотосервис", 1200: "Автосервис", 5000: "Прочее", 3100: "Прочее", 750: "Прочее"}
	next := statement("2026-11", map[string][]int64{"SOMCHAI GARAGE": {450, 4000}, "BAAN SHOP": {750}, "KITTI": {1200, 5000}, "ATM": {3100}})
	for _, d := range []*device{papa, mama} {
		d.importPDFFile(next)
		d.want(d.confirm(), "Добавлено: 6, уже были: 0")
		want(d, "2026-11", november)
	}

	papa.importPDFFile(october)
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 5")
	november[750] = "Дом и быт"
	want(papa, "2026-11", november)
	want(papa, "2026-10", map[int64]string{410: "Мотосервис", 700: "Дом и быт", 1000: "Автосервис", 1100: "Автосервис", 3000: "Продукты"})
	exchange(papa, mama)
	want(mama, "2026-11", november)
	es, err := mama.u.store.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, e := range es {
		if strings.HasPrefix(e.Date, "2026-10") {
			notes = append(notes, e.Note)
		}
	}
	slices.Sort(notes)
	if want := []string{"Ему же", "Замена масла", "Масло и фильтр", "Механику", "На рынок"}; !slices.Equal(notes, want) {
		t.Errorf("October's notes are %q, want the family's own %q", notes, want)
	}

	// A duplicate of such a payment is typed by hand: it takes the family's words alone.
	papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Note == "Масло и фильтр" })])
	papa.tap("Дублировать")
	papa.form(field{"Сумма", "77"})
	if es, err = papa.u.store.Entries(); err != nil {
		t.Fatal(err)
	}
	if c := es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == 7700 })]; c.Note != "Масло и фильтр" || c.Bank != "" {
		t.Errorf("the duplicate has the note %q and the bank's %q", c.Note, c.Bank)
	}
}

// loseNote writes over the bank's note of the payment of baht as versions before the field "bank" do: nothing keeps it.
func (d *device) loseNote(baht int64) {
	d.t.Helper()
	es, err := d.u.store.Entries()
	if err != nil {
		d.t.Fatal(err)
	}
	id := es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })].ID
	if err := d.u.store.Update(ledger.Entry{ID: id}, ledger.Entry{ID: id, Note: "Замена масла"}); err != nil {
		d.t.Fatal(err)
	}
}

// Entries typed by hand and matched with a statement's payments tell of the shop as well where nothing else does, but only
// two that agree, and of like amounts: cash may be matched with anyone's payment of those days.
func TestE2EStatementFollowsTypedEntries(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	type tx struct {
		date, who string
		baht      int64
	}
	load := func(d *device, report string, list ...tx) {
		t.Helper()
		var txs []samples.Tx
		for i, x := range list {
			txs = append(txs, samples.Tx{Date: x.date, Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", i), x.who}, Amount: -x.baht * 100})
		}
		d.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...))
		d.want(d.confirm(), report)
	}
	want := func(d *device, when string, want map[int64]string) {
		t.Helper()
		es, err := d.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, e := range es {
			got[e.Amount/100] = e.Category
		}
		if !maps.Equal(got, want) {
			name, _ := d.u.store.Get("name")
			t.Errorf("%s, %s: they lie in %v, want %v", name, when, got, want)
		}
	}
	typed := func(date, category, baht, note string) {
		t.Helper()
		papa.add(field{"Дата", date}, field{"Категория", category}, field{"Сумма", baht}, field{"Валюта", "THB"}, field{"Заметка", note})
	}
	typed("2026-10-05", "Мотосервис", "500", "Замена масла")
	typed("2026-10-08", "Кафе и рестораны", "100", "Кофе") // in cash, but like the payment of the 9th
	const garage, shop = "SOMCHAI GARAGE", "BAAN SHOP"
	load(papa, "Добавлено: 2, уже были: 2", tx{"2026-10-05", garage, 500}, tx{"2026-10-09", shop, 105}, tx{"2026-10-20", garage, 900}, tx{"2026-10-25", shop, 2000})
	all := map[int64]string{500: "Мотосервис", 105: "Кафе и рестораны", 900: "Прочее", 2000: "Прочее"}
	want(papa, "one match of each shop", all)

	typed("2026-11-05", "Мотосервис", "600", "Фильтр")
	load(papa, "Добавлено: 2, уже были: 1", tx{"2026-11-05", garage, 600}, tx{"2026-11-20", garage, 7000}, tx{"2026-11-25", shop, 110})
	all[600], all[900], all[7000], all[110] = "Мотосервис", "Мотосервис", "Прочее", "Прочее"
	want(papa, "two of the garage", all)

	exchange(papa, mama)
	load(mama, "Добавлено: 2, уже были: 0", tx{"2026-12-05", garage, 450}, tx{"2026-12-06", shop, 120})
	all[450], all[120] = "Мотосервис", "Прочее"
	want(mama, "the next statement on another device", all)
	exchange(papa, mama)

	// The two no longer agree: what was filed stays, the next payment waits.
	papa.showMonth("2026-11")
	es, err := papa.u.store.Entries()
	if err != nil {
		t.Fatal(err)
	}
	papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Note == "Фильтр" })])
	papa.form(field{"Категория", "Подарки"})
	all[600] = "Подарки"
	want(papa, "one of the two filed apart", all)
	load(papa, "Добавлено: 1, уже были: 0", tx{"2026-12-15", garage, 480})
	all[480] = "Прочее"
	want(papa, "a payment after that", all)

	// Matches that come with the statement count for its other payments too, but not against a chain everybody knows.
	typed("2026-12-20", "Дети", "3000", "Самокат")
	typed("2026-12-21", "Дети", "3300", "Шлем")
	typed("2026-12-20", "Дети", "1000", "Кубики")
	typed("2026-12-26", "Дети", "1000", "Мяч")
	const mart, makro = "SIAM MART", "MAKRO"
	load(papa, "Добавлено: 2, уже были: 4", tx{"2026-12-20", mart, 3000}, tx{"2026-12-21", mart, 3300}, tx{"2026-12-28", mart, 3200},
		tx{"2026-12-20", makro, 1090}, tx{"2026-12-26", makro, 1095}, tx{"2026-12-28", makro, 1200})
	all[3000], all[3300], all[3200] = "Дети", "Дети", "Дети"
	all[1090], all[1095], all[1200] = "Дети", "Дети", "Продукты"
	want(papa, "a statement with its own matches", all)
	typed("2026-12-30", "Подарки", "3100", "Кукла")
	load(papa, "Добавлено: 1, уже были: 1", tx{"2026-12-30", mart, 3100}, tx{"2026-12-31", mart, 3050})
	all[3100], all[3050] = "Подарки", "Прочее"
	want(papa, "a statement whose match disagrees with those before", all)

	// An entry that names a shop itself still leads that shop's payments, whatever its own was matched with.
	typed("2026-12-22", "Подарки", "9000", "Baan Toys")
	typed("2026-12-27", "Подарки", "5000", "Baan Toys Chiang Mai") // holds none of the other shop's
	load(papa, "Добавлено: 1, уже были: 1", tx{"2026-12-22", "BAAN TOYS CHIANG MAI", 9000}, tx{"2026-12-29", "BAAN TOYS", 8000})
	all[9000], all[5000], all[8000] = "Подарки", "Подарки", "Подарки"
	want(papa, "a shop named by hand", all)
	papa.showMonth("2026-12")
	if es, err = papa.u.store.Entries(); err != nil {
		t.Fatal(err)
	}
	papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Note == "Baan Toys" })])
	papa.form(field{"Категория", "Дети"})
	all[9000], all[8000] = "Дети", "Дети"
	want(papa, "that one put right", all)

	// Payments of the garage put right by hand outweigh the typed entries: the first one stops them, the second leads those of
	// like amounts, and the next statement the rest.
	papa.showMonth("2026-12")
	for i, baht := range []int64{450, 480} {
		if es, err = papa.u.store.Entries(); err != nil {
			t.Fatal(err)
		}
		papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })])
		papa.form(field{"Категория", "Автосервис"})
		all[baht], all[900] = "Автосервис", "Прочее"
		if i == 1 {
			all[900] = "Автосервис"
		}
		want(papa, fmt.Sprintf("%d put right", baht), all)
	}
	load(papa, "Добавлено: 1, уже были: 0", tx{"2027-01-05", garage, 650})
	all[650], all[7000] = "Автосервис", "Автосервис"
	want(papa, "the statement after that", all)
}

// The bank's notes an older version lost come back with their statement once the question is answered with a yes, to an
// entry that came by CSV too. One deleted while the question stood open stays deleted and stops nothing.
func TestE2EStatementBringsBackNotes(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	var txs []samples.Tx
	for i, who := range []string{"SOMCHAI GARAGE", "BAAN SHOP", "SIAM MART"} {
		txs = append(txs, samples.Tx{Date: fmt.Sprintf("2026-12-%02d", i+1), Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", i), who}, Amount: -int64(i+1) * 10000})
	}
	statement := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...)
	papa.importPDFFile(statement)
	papa.want(papa.confirm(), "Добавлено: 3, уже были: 0")
	printed, err := papa.u.store.Entries()
	if err != nil {
		t.Fatal(err)
	}
	byCSV := slices.Clone(printed)
	for i := range byCSV { // a CSV file has the ID, but nothing of the statement
		byCSV[i].Checked, byCSV[i].Statement, byCSV[i].Note, byCSV[i].Category = "", "", "Своими словами", "Подарки"
	}
	for _, baht := range []int64{100, 200, 300} {
		papa.loseNote(baht)
	}
	banks := func(d *device) map[string]string {
		t.Helper()
		es, err := d.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, e := range es {
			got[e.ID] = e.Bank
		}
		return got
	}
	want := map[string]string{}
	for _, e := range printed {
		want[e.ID] = ""
	}

	papa.importPDFFile(statement)
	papa.tap("Нет")
	if got := banks(papa); !maps.Equal(got, want) {
		t.Errorf("after a no the bank's notes are %q, want none", got)
	}

	papa.importPDFFile(statement)
	if err := papa.u.store.Delete(printed[0].ID); err != nil { // as a sync does under the question
		t.Fatal(err)
	}
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 3")
	for _, e := range printed {
		want[e.ID] = e.Note
	}
	left := maps.Clone(want)
	delete(left, printed[0].ID)
	if got := banks(papa); !maps.Equal(got, left) {
		t.Errorf("after a yes the bank's notes are %q, want %q", got, left)
	}

	mama := install(t, "Мама", family, "Русский")
	if _, err := mama.u.store.Import(byCSV); err != nil {
		t.Fatal(err)
	}
	mama.importPDFFile(statement)
	mama.want(mama.confirm(), "Добавлено: 0, уже были: 3")
	if got := banks(mama); !maps.Equal(got, want) {
		t.Errorf("entries from a CSV file have the bank's notes %q, want %q", got, want)
	}
}

// What the app put back in "Прочее", as choices disagreed, stays there at the next start and in the next statement, though
// only one of the two choices can be seen by then: an older version lost the other's note.
func TestE2EStatementShopsDisputedStay(t *testing.T) {
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	load := func(day int, baht ...int64) {
		t.Helper()
		var txs []samples.Tx
		for i, b := range baht {
			txs = append(txs, samples.Tx{Date: fmt.Sprintf("2026-12-%02d", day+i), Desc: []string{"Payment"}, Details: []string{fmt.Sprintf("Paid for Ref X%04d", day+i), "SOMCHAI GARAGE"}, Amount: -b * 100})
		}
		papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...))
		papa.want(papa.confirm(), fmt.Sprintf("Добавлено: %d, уже были: 0", len(baht)))
		papa.showMonth("2026-12")
	}
	edit := func(baht int64, fields ...field) {
		t.Helper()
		es, err := papa.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })])
		papa.form(fields...)
	}
	want := func(when string, want map[int64]string) {
		t.Helper()
		es, err := papa.u.store.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, e := range es {
			got[e.Amount/100] = e.Category
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s they lie in %v, want %v", when, got, want)
		}
	}
	load(1, 400, 500, 600, 700, 9000)
	edit(500, field{"Категория", "Мотосервис"})
	papa.loseNote(500)
	edit(600, field{"Категория", "Подарки"})
	disputed := map[int64]string{400: "Прочее", 500: "Мотосервис", 600: "Подарки", 700: "Прочее", 9000: "Мотосервис"}
	want("after the gift", disputed)

	built := make(chan struct{})
	upkeep = func(ctx context.Context, s *ledger.Store, now *ledger.Nudge, changed func(), backup, monthly func(error)) {
		<-built
		once, stop := context.WithCancel(ctx)
		stop()
		realUpkeep(once, s, now, changed, backup, monthly)
	}
	papa.restart()
	close(built)
	papa.u.bg.Wait()
	papa.showMonth("2026-12")
	want("after a restart", disputed)

	load(11, 650)
	disputed[650] = "Прочее"
	want("after the next statement", disputed)
}

// Cash goes nowhere by itself, nor does a shop filed under two categories, whatever way a person comes to a choice. A
// payment filed apart does not keep the others from going along with a choice corrected.
func TestE2EStatementCashStays(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	var txs []samples.Tx
	add := func(baht int64, desc string, details ...string) {
		txs = append(txs, samples.Tx{Date: fmt.Sprintf("2026-12-%02d", len(txs)+1), Desc: []string{desc}, Details: details, Amount: -baht * 100})
	}
	for _, baht := range []int64{300, 1000, 9000} {
		add(baht, "Cash Withdrawal", "ATM KBANK CHIANG MAI 3")
	}
	for _, baht := range []int64{100, 500, 600, 8000} {
		add(baht, "Payment", "Paid for Ref X0001", "SOMCHAI GARAGE")
	}
	papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: txs})...))
	papa.want(papa.confirm(), "Добавлено: 7, уже были: 0")
	papa.showMonth("2026-12")
	edit := func(baht int64, categories ...string) {
		t.Helper()
		for _, c := range categories {
			es, err := papa.u.store.Entries()
			if err != nil {
				t.Fatal(err)
			}
			papa.u.edit(es[slices.IndexFunc(es, func(e ledger.Entry) bool { return e.Amount == baht*100 })])
			papa.form(field{"Категория", c})
		}
	}
	edit(1000, "Продукты", "Прочее", "Дети")
	edit(500, "Мотосервис", "Прочее", "Автосервис", "Мотосервис")
	edit(600, "Подарки", "Прочее", "Дети")
	edit(500, "Автосервис")
	want := map[int64]string{300: "Прочее", 1000: "Дети", 9000: "Прочее", 100: "Автосервис", 500: "Автосервис", 600: "Дети", 8000: "Автосервис"}
	es, err := papa.u.store.Entries()
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, e := range es {
		got[e.Amount/100] = e.Category
	}
	if !maps.Equal(got, want) {
		t.Errorf("they lie in %v, want %v", got, want)
	}
}

// restartWithUpkeep starts the app anew with one round of its real upkeep, over once the window is built. The caller puts
// upkeep back.
func (d *device) restartWithUpkeep() {
	d.t.Helper()
	built := make(chan struct{})
	upkeep = func(ctx context.Context, s *ledger.Store, now *ledger.Nudge, changed func(), backup, monthly func(error)) {
		<-built
		once, stop := context.WithCancel(ctx)
		stop()
		realUpkeep(once, s, now, changed, backup, monthly)
	}
	d.restart()
	close(built)
	d.u.bg.Wait()
}

// Entries a version that knew no shops left in "Прочее" are filed once the app starts anew, by what the shop is known for
// or by the family's own choice, but for those a person put there.
func TestE2EKnownShopsFiledAtStart(t *testing.T) {
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	bank := func(day, note string) ledger.Entry {
		return ledger.Entry{Kind: ledger.Expense, Date: "2026-12-" + day, Category: "Прочее", Amount: 10000, Currency: "THB", Note: note, Author: "Папа", Checked: "import"}
	}
	es := []ledger.Entry{bank("01", "PMT FOR GOODS: MAKRO"), bank("02", "PMT FOR GOODS: MAKRO"), bank("03", "PMT FOR GOODS: SOMCHAI"), bank("04", "PMT FOR GOODS: SOMCHAI"),
		bank("05", "PMT FOR GOODS: BIG C"), bank("06", "PMT FOR GOODS: BIG C"), bank("07", "PMT FOR GOODS: SOMCHAI"),
		bank("08", "PMT FOR GOODS: DNS"), bank("09", "PMT FOR GOODS: YANDEX GO"), bank("10", "PMT FOR GOODS: YANDEX GO"), bank("11", "PMT FOR GOODS: YANDEX GO")}
	es[8].Category, es[9].Category, es[10].Category = "Транспорт", "Транспорт", "Транспорт" // as a version without "Такси" filed them
	es[9].Amount = 90000                                                                    // to the airport, unlike the others
	ledger.FillImportIDs(es)
	if _, err := papa.u.store.Import(es); err != nil {
		t.Fatal(err)
	}
	move := func(e ledger.Entry, category string) {
		t.Helper()
		to := e
		to.Category = category
		if err := papa.u.store.Update(e, to); err != nil {
			t.Fatal(err)
		}
	}
	move(es[1], "Подарки")
	put := es[1]
	put.Category = "Подарки"
	move(put, "Прочее") // on purpose
	move(es[2], "Дом и быт")
	move(es[4], "Подарки") // one gift, of a shop the app knows by now

	papa.restartWithUpkeep()
	papa.w.Resize(fyne.NewSize(400, 1400)) // the list draws only the rows on screen
	papa.showMonth("2026-12")
	papa.wantRow("Продукты", "1 дек", "MAKRO")
	papa.wantRow("Прочее", "2 дек", "MAKRO")
	papa.wantRow("Дом и быт", "3 дек", "SOMCHAI")
	papa.wantRow("Дом и быт", "4 дек", "SOMCHAI")
	papa.wantRow("Подарки", "5 дек", "BIG C")
	papa.wantRow("Продукты", "6 дек", "BIG C")
	papa.wantRow("Техника", "8 дек", "DNS")
	papa.wantRow("Транспорт", "9 дек", "YANDEX GO") // a start takes nothing out of it
	papa.wantRow("Транспорт", "10 дек", "YANDEX GO")
	backups, err := papa.u.store.Backups(t.Context())
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups %v, %v, want one taken before the filing", backups, err)
	}
	if err := papa.u.store.Restore(backups[0].Path); err != nil {
		t.Fatal(err)
	}
	papa.u.reload()
	papa.wantRow("Прочее", "1 дек", "MAKRO")
	papa.restartWithUpkeep()
	papa.w.Resize(fyne.NewSize(400, 1400)) // the list draws only the rows on screen
	papa.showMonth("2026-12")
	papa.wantRow("Прочее", "1 дек", "MAKRO") // the restore was asked for: a start does not take it back
	papa.wantRow("Прочее", "4 дек", "SOMCHAI")
	papa.u.list.open(slices.IndexFunc(papa.u.shown, func(e ledger.Entry) bool { return e.ID == es[3].ID }))
	papa.form(field{"Категория", "Дом и быт"})
	papa.wantRow("Дом и быт", "7 дек", "SOMCHAI") // but the family's next choice moves the rest of that shop
	ride := func(e ledger.Entry, category string) {
		t.Helper()
		papa.u.list.open(slices.IndexFunc(papa.u.shown, func(s ledger.Entry) bool { return s.ID == e.ID }))
		papa.form(field{"Категория", category})
	}
	ride(es[8], "Путешествия") // of the ride alone: nobody asked for "Такси"
	papa.wantRow("Транспорт", "10 дек", "YANDEX GO")
	papa.wantRow("Транспорт", "11 дек", "YANDEX GO")
	ride(es[10], "Такси") // now the old rides go along, of any amount, but not one a person chose for
	papa.wantRow("Такси", "10 дек", "YANDEX GO")
	papa.wantRow("Путешествия", "9 дек", "YANDEX GO")
}

// A new version may bring a preset for a category the family has made itself, in other letters or in English. At the
// start its entries go into the preset, a backup taken first, and those the app filed go on following the family's choices.
func TestE2EOwnCategoryJoinsNewPresetAtStart(t *testing.T) {
	defer func(f upkeepFunc) { upkeep = f }(upkeep)
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	es := []ledger.Entry{{Kind: ledger.Expense, Date: "2026-12-05", Category: "мотосервис", Amount: 140000, Currency: "THB", Note: "PMT FOR GOODS: SOMCHAI", Author: "Папа", Checked: "import"}}
	ledger.FillImportIDs(es)
	if _, err := papa.u.store.Import(es); err != nil {
		t.Fatal(err)
	}
	for _, e := range []ledger.Entry{
		{Kind: ledger.Expense, Date: "2026-12-06", Category: "мотосервис", Amount: 210000, Currency: "THB", Note: "замена масла"},
		{Kind: ledger.Expense, Date: "2026-12-07", Category: "car REPAIR", Amount: 90000, Currency: "THB", Note: "мойка"},
		{Kind: ledger.Expense, Date: "2026-12-09", Category: "taxi", Amount: 20000, Currency: "THB", Note: "аэропорт"},
		{Kind: ledger.Expense, Date: "2026-12-08", Category: "кот", Amount: 50000, Currency: "THB", Note: "корм"},
	} {
		if _, err := papa.u.store.Save(e); err != nil {
			t.Fatal(err)
		}
	}
	papa.restartWithUpkeep()
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Мотосервис", "5 дек", "SOMCHAI")
		d.wantRow("Мотосервис", "6 дек", "замена масла")
		d.wantRow("Автосервис", "7 дек", "мойка")
		d.wantRow("кот", "8 дек", "корм")
		d.wantRow("Такси", "9 дек", "аэропорт")
	}
	if auto, err := papa.u.store.AutoFiled(); err != nil || len(auto) != 1 || auto[es[0].ID] == 0 {
		t.Errorf("the app's own choices are %v, %v; want the statement's entry alone", auto, err)
	}
	backups, err := papa.u.store.Backups(t.Context())
	if err != nil || len(backups) != 1 || backups[0].Entries != 5 {
		t.Fatalf("backups %v, %v, want one taken before", backups, err)
	}
}

// Mama deletes an entry while Papa's phone, not synced yet, matches it with a payment of his statement: the payment is
// money spent all the same, so it comes in as if imported. Deleted knowingly it stays away on both devices.
func TestE2EStatementPaymentOutlivesDeletedEntry(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	mama.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "THB"}, field{"Заметка", "рынок"})
	exchange(mama, papa)
	mama.showMonth("2026-12")
	mama.delete("Продукты")
	papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 MAKRO"}, Amount: -152000},
	}})...))
	papa.want(texts(papa.screen()), "Операций в выписке: 1, новых: 0.", "Сверено с внесёнными вручную: 1.")
	papa.confirm()

	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Продукты", "3 дек", "✓ · Папа", "MAKRO", "1 520,00")
		d.wantNoRow("рынок")
	}

	mama.delete("Продукты")
	exchange(mama, papa)
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantNoRow("MAKRO")
	}
}

// A sync brings the match while Mama's phone asks whether to delete the entry: the answer was about the entry she saw, so
// the app asks again about the one there is now. Deleted after that, the payment stays away.
func TestE2EDeleteAsksAgainAfterMatch(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	mama.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "THB"}, field{"Заметка", "рынок"})
	exchange(mama, papa)
	mama.showMonth("2026-12")
	test.TapSecondary(mama.rows()[0].box)
	mama.want(texts(mama.screen()), "Удалить запись?", "1 500,00")

	papa.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 MAKRO"}, Amount: -152000},
	}})...))
	papa.confirm()
	exchange(papa, mama)
	yes := func() {
		t.Helper()
		b := find(mama.screen(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
		if b == nil {
			t.Fatal("no question about the entry")
		}
		test.Tap(b)
	}
	yes()
	mama.want(texts(mama.screen()), "Запись изменилась. Удалить?", "2 дек ✓", "1 520,00")
	mama.wantRow("Продукты", "рынок", "1 520,00")

	yes()
	exchange(mama, papa)
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantNoRow("рынок")
		d.wantNoRow("MAKRO")
	}
}

// Mama's statement confirmed the entry she typed, and Papa imported the same one before her entry reached him: the
// purchase is there twice on both devices. The next import of the statement says so and leaves the choice to a person.
func TestE2EStatementTellsOfExtraEntry(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	mama.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "THB"}, field{"Заметка", "рынок"})
	statement := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 MAKRO"}, Amount: -152000},
	}})...)
	for _, d := range []*device{papa, mama} {
		d.importPDFFile(statement)
		d.confirm()
	}
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		if es, err := d.u.store.Entries(); err != nil || len(es) != 2 {
			t.Fatalf("%v, %v: the purchase is not there twice, so this test sees no extra entry", es, err)
		}
	}

	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 1, новых: 0.", "Возможно, внесены дважды: 1.")
	papa.confirm()
	papa.showMonth("2026-12")
	papa.wantRow("Продукты", "2 дек", "✓ · Мама · рынок", "1 520,00")
	papa.wantRow("Продукты", "3 дек", "✓ · Папа", "MAKRO", "1 520,00")
}

// A statement is read off the UI goroutine: the window is free and says so meanwhile, and once it is closed
// the parse shows nothing.
func TestE2EStatementReadsBehindProgress(t *testing.T) {
	test.NewTempApp(t)
	mama := install(t, "Мама", family, "Русский")
	var release chan struct{}
	defer func(p func([]byte, string, string) (importer.Statement, error)) { parsePDF = p }(parsePDF)
	parsePDF = func(data []byte, password, author string) (importer.Statement, error) {
		<-release
		return importer.ParsePDF(data, password, author)
	}
	statement := samples.PDF(samples.BSPB(samples.IvanovaBSPB)...)

	// importFrom returns with the parse held open, so the UI goroutine is not the one reading.
	release = make(chan struct{})
	done := make(chan error)
	go func() { done <- mama.u.importFrom(statement) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("importFrom waits for the parse: the window would hang")
	}
	mama.want(texts(mama.screen()), "Читаю выписку…")
	close(release)
	mama.u.parsing.Wait()
	mama.want(texts(mama.screen()), "Операций в выписке: 4")
	for _, o := range mama.w.Canvas().Overlays().List() {
		if strings.Contains(texts(o), "Читаю выписку") {
			t.Error("the progress dialog stays after the parse")
		}
	}
	mama.want(mama.confirm(), "Добавлено: 4, уже были: 0")

	// The window closes while the next one is read: no question comes after it.
	release = make(chan struct{})
	if err := mama.u.importFrom(statement); err != nil {
		t.Fatal(err)
	}
	mama.u.cancel() // what closing the window does first
	close(release)
	mama.u.parsing.Wait()
	if top := mama.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("a closed window shows %s", texts(top))
	}
}

func TestE2ETransfersWithinFamilyStayOut(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	// Papa's statement: money from Mama, unknown to the app yet, and a move between his own accounts.
	papaStatement := samples.PDF(samples.BSPB(samples.Statement{Holder: "Иванов Иван Иванович", Account: "40817 810 0 0000 0000002",
		From: "2026-08-01", To: "2026-08-31", Opening: 2000000, Txs: []samples.Tx{
			{Date: "2026-08-25", Amount: 5000000, Desc: []string{"Иванова Мария Петровна"}, Details: []string{"Перевод денежных средств"}},
			{Date: "2026-08-26", Amount: -1000000, Desc: []string{"Иванов Иван Иванович"}, Details: []string{"Перевод денежных средств"}},
		}})...)
	papa.importPDFFile(papaStatement)
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 1.", "Переводы внутри семьи, не загружаются: 1.")
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")
	exchange(papa, mama)

	// Mama's statement makes her a holder too: her transfer to Papa stays out, and his side of it goes.
	mama.importPDFFile(samples.PDF(samples.BSPB(samples.IvanovaBSPB)...))
	mama.want(texts(mama.screen()), "Операций в выписке: 4, новых: 3.", "Переводы внутри семьи, не загружаются: 1.",
		"Уже загруженные переводы внутри семьи будут удалены: 1.")
	mama.want(mama.confirm(), "Добавлено: 3, уже были: 0")
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-08")
		d.wantRow("Прочее", "ЗАРАБОТНАЯ ПЛАТА.", "123 456,78")
		d.wantNoRow("Перевод денежных средств")
	}
}

// TestE2EHandTypedEntryNamedAfterHolderSurvivesImport: a statement that makes its holder a family account
// must not turn a hand-typed entry whose note starts with that name into a stale transfer and delete it everywhere.
func TestE2EHandTypedEntryNamedAfterHolderSurvivesImport(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	mama.add(field{"Дата", "2026-08-15"}, field{"Категория", "Прочее"}, field{"Сумма", "1000"},
		field{"Заметка", "ИВАНОВА МАРИЯ ПЕТРОВНА подарок на ДР"})
	exchange(mama, papa)

	// Papa loads Mama's statement: from now on its holder is a family account.
	papa.importPDFFile(samples.PDF(samples.BSPB(samples.IvanovaBSPB)...))
	papa.want(texts(papa.screen()), "Операций в выписке: 4, новых: 4.")
	if q := texts(papa.screen()); strings.Contains(q, "будут удалены") {
		t.Fatalf("import offers to delete a hand-typed entry: %s", q)
	}
	papa.want(papa.confirm(), "Добавлено: 4, уже были: 0")
	exchange(papa, mama)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-08")
		d.wantRow("Прочее", "ИВАНОВА МАРИЯ ПЕТРОВНА подарок на ДР", "1 000,00")
	}
}

func TestE2EThaiTransfersWithinFamilyStayOut(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	mama := install(t, "Мама", family, "Русский")
	// Papa's KBank statement has 5,000 from Mama's Bangkok Bank account, unknown to the app yet: income for now.
	papa.importPDFFile(samples.PDF(samples.KBank(samples.DoeKBank)...))
	papa.want(papa.confirm(), "Добавлено: 4, уже были: 0")
	exchange(papa, mama)

	// Mama's statement names her account, which KBank printed as X5678 MS. EXAMPLE. Her side names nobody,
	// but sent the same 5,000 that day: both sides are the family's own money and go.
	mamaBBL := samples.PDF(samples.BangkokBank(samples.Statement{Holder: "MS. EXAMPLE PERSON", Account: "777-0-12567-8", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"TRF TO OTH BK"}, Details: []string{"mPhone"}, Amount: -500000},
		{Date: "2026-12-04", Desc: []string{"PMT FOR GOODS"}, Details: []string{"mPhone"}, Amount: -50000},
	}})...)
	mama.importPDFFile(mamaBBL)
	mama.want(texts(mama.screen()), "Операций в выписке: 2, новых: 1.", "Переводы внутри семьи, не загружаются: 1.",
		"Уже загруженные переводы внутри семьи будут удалены: 1.")
	mama.want(mama.confirm(), "Добавлено: 1, уже были: 0")
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Прочее", "PMT FOR GOODS", "500,00")
		d.wantNoRow("MS. EXAMPLE")
		d.wantNoRow("TRF TO OTH BK")
	}

	// The KBank side is remembered, so her side stays out when she loads the statement again.
	mama.importPDFFile(mamaBBL)
	mama.want(texts(mama.screen()), "Переводы внутри семьи, не загружаются: 1.")
	mama.want(mama.confirm(), "Добавлено: 0, уже были: 1")
}

// Loaded again after a restore, a statement's payments have other IDs. They are the same payments still when they turn
// out to be transfers within the family: counted once, deleted, and remembered once, or a like payment would go as their
// other side. So are those from a CSV file.
func TestE2ETransfersLoadedAgainAfterRestore(t *testing.T) {
	t.Run("from the statement", func(t *testing.T) { transfersLoadedAgain(t, false) })
	t.Run("from a CSV file", func(t *testing.T) { transfersLoadedAgain(t, true) })
}

func transfersLoadedAgain(t *testing.T, fromCSV bool) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	// Neither side of this transfer names the other yet.
	statement := samples.PDF(samples.BangkokBank(samples.Statement{Holder: "MS. EXAMPLE PERSON", Account: "777-0-12567-8", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"TRF TO OTH BK"}, Details: []string{"mPhone"}, Amount: -500000},
		{Date: "2026-12-04", Desc: []string{"PMT FOR GOODS"}, Details: []string{"mPhone"}, Amount: -50000},
	}})...)
	papa.importPDFFile(statement)
	papa.want(papa.confirm(), "Добавлено: 2, уже были: 0")
	exchange(mama, papa)
	var file bytes.Buffer
	if err := papa.u.exportTo(&file); err != nil {
		t.Fatal(err)
	}
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	if fromCSV {
		papa.want(papa.importFile(file.String()), "Добавлено: 2, уже были: 1")
	} else {
		papa.importPDFFile(statement)
		papa.want(papa.confirm(), "Добавлено: 2, уже были: 0")
	}

	// Mama has not heard of that. Her statement names the other side, so she deletes the entry she knows.
	mama.importPDFFile(samples.PDF(samples.KBank(samples.DoeKBank)...))
	mama.want(texts(mama.screen()), "Операций в выписке: 4, новых: 3.", "Уже загруженные переводы внутри семьи будут удалены: 1.")
	mama.confirm()
	exchange(mama, papa)
	papa.showMonth("2026-12")
	papa.wantRow("TRF TO OTH BK", "5 000,00")

	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 0.", "Загружены раньше: 1.", "Переводы внутри семьи, не загружаются: 1.",
		"Уже загруженные переводы внутри семьи будут удалены: 1.")
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 1")
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantNoRow("TRF TO OTH BK")
		d.wantRow("Прочее", "PMT FOR GOODS", "500,00")
	}
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 0.", "Загружены раньше: 1.", "Переводы внутри семьи, не загружаются: 1.")
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 1")
}

// The same with a transfer that names its other side, whose holder the family gets to know later.
func TestE2ENamedTransferLoadedAgainAfterRestore(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Дата", "2026-08-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	statement := samples.PDF(samples.BSPB(samples.Statement{Holder: "Иванов Иван Иванович", Account: "40817 810 0 0000 0000002",
		From: "2026-08-01", To: "2026-08-31", Opening: 2000000, Txs: []samples.Tx{
			{Date: "2026-08-25", Amount: 5000000, Desc: []string{"Иванова Мария Петровна"}, Details: []string{"Перевод денежных средств"}},
		}})...)
	papa.importPDFFile(statement)
	papa.confirm()
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	papa.importPDFFile(statement)
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")
	papa.importPDFFile(samples.PDF(samples.BSPB(samples.IvanovaBSPB)...))
	papa.want(texts(papa.screen()), "Уже загруженные переводы внутри семьи будут удалены: 1.")
	papa.confirm()
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 1, новых: 0.", "Переводы внутри семьи, не загружаются: 1.")
	papa.confirm()
	papa.showMonth("2026-08")
	papa.wantNoRow("Перевод денежных средств")
	if known, err := papa.u.store.Kin("transfers"); err != nil || len(known) != 2 {
		t.Errorf("transfers known: %v, %v; want his side and hers", known, err)
	}
}

func TestE2ERussianTransfersBetweenOwnAccountsStayOut(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	// Sber names nobody on its side of a transfer: with no other side known yet, it is spending.
	papa.importPDFFile(samples.PDF(samples.Sber(samples.PetrovSber)...))
	papa.want(texts(papa.screen()), "Операций в выписке: 3, новых: 3.")
	papa.want(papa.confirm(), "Добавлено: 3, уже были: 0")

	// VTB names him on both of its transfers; the Sber side of the first one goes with it.
	papa.importPDFFile(samples.PDF(samples.VTB(samples.PetrovVTB)...))
	papa.want(texts(papa.screen()), "Операций в выписке: 3, новых: 1.", "Переводы внутри семьи, не загружаются: 2.",
		"Уже загруженные переводы внутри семьи будут удалены: 1.")
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")

	// Halva names only his first name; the VTB side it came from tells it is his own money.
	papa.importPDFFile(samples.PDF(samples.Halva(samples.PetrovHalva)...))
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 1.", "Переводы внутри семьи, не загружаются: 1.")
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")

	papa.showMonth("2026-12")
	papa.wantRow("Прочее", "Зарплата от ООО Ромашка", "12 300,00")
	papa.wantRow("Продукты", "Супермаркеты: MAGNIT MM", "1 450,00")
	papa.wantRow("Продукты", "MAGNIT MM CENTR", "450,10")
	papa.wantRow("Прочее", "Оплата услуг (ВЫВОЗ ТКО)", "15,20")
	for _, transfer := range []string{"Перевод СБП", "ПЕТРОВ", "Поступление перевода"} {
		papa.wantNoRow(transfer)
	}
}

// TestE2EStatementShopsFiledAsBefore: a shop the family filed once is filed the same from another bank's statement.
// A transfer that names nobody is not, and what a device knows of the shops changes nothing in who is a duplicate.
func TestE2EStatementShopsFiledAsBefore(t *testing.T) {
	test.NewTempApp(t)
	mama := install(t, "Мама", family, "Русский")
	papa := install(t, "Папа", family, "Русский")
	kbank := samples.PDF(samples.KBank(samples.Statement{Holder: "MRS. MARIA PETROVA", Account: "145-3-12345-0", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-02", Time: "08:41", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -38900, Details: []string{"Ref Code EDC12011 BAAN SHOP"}},
		{Date: "2026-12-15", Time: "18:20", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -89900, Details: []string{"Ref Code EDC64511 SIAM MART"}},
	}})...)
	bangkok := samples.PDF(samples.BangkokBank(samples.Statement{Holder: "MRS. MARIA PETROVA", Account: "777-0-12567-8", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-02", Desc: []string{"PMT. PROMPTPAY"}, Details: []string{"mPhone"}, Amount: -12000},
		{Date: "2026-12-10", Desc: []string{"PMT FOR GOODS"}, Details: []string{"SIAM MART"}, Amount: -342050},
		{Date: "2026-12-16", Desc: []string{"PMT FOR GOODS"}, Details: []string{"VILLA MARKET"}, Amount: -71025},
		{Date: "2026-12-17", Desc: []string{"PMT FOR GOODS"}, Details: []string{"SIAM MART"}, Amount: -15000},
	}})...)

	mama.importPDFFile(kbank)
	mama.want(mama.confirm(), "Добавлено: 2, уже были: 0")
	mama.showMonth("2026-12")
	mama.set(mama.u.search, "siam")
	mama.open("Прочее")
	mama.form(field{"Категория", "Продукты"})
	mama.set(mama.u.search, "")
	// A blind transfer she filed too: the next ones may go to anyone.
	mama.add(field{"Дата", "2026-12-01"}, field{"Категория", "Транспорт"}, field{"Сумма", "50"}, field{"Валюта", "THB"}, field{"Заметка", "PMT. PROMPTPAY: mPhone"})

	mama.importPDFFile(bangkok)
	mama.want(mama.confirm(), "Добавлено: 4, уже были: 0")
	mama.wantRow("Продукты", "PMT FOR GOODS: SIAM MART", "3 420,50")
	mama.wantRow("Продукты", "PMT FOR GOODS: SIAM MART", "150,00")
	mama.wantRow("Прочее", "PMT. PROMPTPAY: mPhone", "120,00")
	mama.wantRow("Прочее", "PMT FOR GOODS: VILLA MARKET", "710,25")
	mama.wantRow("Прочее", "BAAN SHOP", "389,00")
	mama.importPDFFile(bangkok)
	mama.want(mama.confirm(), "Добавлено: 0, уже были: 4")
	mama.importPDFFile(kbank)
	mama.want(mama.confirm(), "Добавлено: 0, уже были: 2")

	// She corrects one the app filed: her two choices count, not the app's own, and they disagree, so it stops guessing.
	mama.set(mama.u.search, "siam")
	mama.open("Продукты") // the newest, of the 17th
	mama.form(field{"Категория", "Дом и быт"})
	mama.set(mama.u.search, "")
	mama.wantRow("Дом и быт", "PMT FOR GOODS: SIAM MART", "150,00")
	mama.wantRow("Продукты", "PMT FOR GOODS: SIAM MART", "3 420,50") // closer in amount to her first choice
	mama.importPDFFile(samples.PDF(samples.KBank(samples.Statement{Holder: "MRS. MARIA PETROVA", Account: "145-3-12345-0", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-20", Time: "10:05", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -77700, Details: []string{"Ref Code EDC70001 SIAM MART"}},
	}})...))
	mama.want(mama.confirm(), "Добавлено: 1, уже были: 0")
	mama.wantRow("Прочее", "Ref Code EDC70001 SIAM MART", "777,00")

	// Papa loads the same statements before his device has heard of the shop: the same entries, not six more.
	papa.importPDFFile(bangkok)
	papa.want(papa.confirm(), "Добавлено: 4, уже были: 0")
	papa.importPDFFile(kbank)
	papa.want(papa.confirm(), "Добавлено: 2, уже были: 0")
	papa.showMonth("2026-12")
	papa.wantRow("Прочее", "PMT FOR GOODS: SIAM MART", "3 420,50")
	exchange(papa, mama)
	shown := func(d *device) (rows []string) {
		for _, r := range d.rows() {
			rows = append(rows, r.text)
		}
		return rows
	}
	papa.wantRow("Продукты", "Ref Code EDC64511 SIAM MART", "899,00") // what Mama chose beats his own import
	papa.wantRow("Дом и быт", "PMT FOR GOODS: SIAM MART", "150,00")
	if m, p := shown(mama), shown(papa); len(m) != 8 || !slices.Equal(m, p) {
		t.Errorf("after the sync Mama has\n%q\nPapa has\n%q\nwant the same 8 entries", m, p)
	}
}

// TestE2EStatementMixedShopFiledByAmount: a station sells fuel and coffee under one name, so the amount tells them
// apart. Where it does not, as on a marketplace, the payment stays in "Прочее" for the family to file.
func TestE2EStatementMixedShopFiledByAmount(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	for _, e := range []struct{ date, category, sum, note string }{
		{"2026-11-01", "Заправка", "2900", "Lukoil AZS"}, {"2026-11-02", "Кафе и рестораны", "250", "Lukoil AZS"},
		{"2026-11-03", "Заправка", "3100", "Lukoil AZS"}, {"2026-11-04", "Кафе и рестораны", "310", "Lukoil AZS"},
		{"2026-11-05", "Заправка", "2500", "Lukoil AZS"}, {"2026-11-06", "Кафе и рестораны", "270", "Lukoil AZS"},
		{"2026-11-01", "Одежда", "1000", "Ozon"}, {"2026-11-02", "Дети", "1100", "Ozon"},
		{"2026-11-03", "Одежда", "1200", "Ozon"}, {"2026-11-04", "Дети", "1300", "Ozon"},
		{"2026-11-05", "Одежда", "1400", "Ozon"}, {"2026-11-06", "Дети", "1500", "Ozon"},
	} {
		papa.add(field{"Дата", e.date}, field{"Категория", e.category}, field{"Сумма", e.sum}, field{"Валюта", "RUB"}, field{"Заметка", e.note})
	}
	papa.importPDFFile(samples.PDF(samples.Sber(samples.Statement{Holder: "ПЕТРОВ ПЁТР ПЕТРОВИЧ", Account: "40817 810 9 0000 0000001", From: "2026-12-01", To: "2026-12-17", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-08", Time: "08:47", Category: "Автомобиль", Amount: -280000, Desc: []string{"LUKOIL AZS 77. Операция по карте ****0002"}},
		{Date: "2026-12-09", Time: "08:50", Category: "Автомобиль", Amount: -29000, Desc: []string{"LUKOIL AZS 12. Операция по карте ****0002"}},
		{Date: "2026-12-10", Time: "20:15", Category: "Прочие покупки", Amount: -125000, Desc: []string{"OZON. Операция по карте ****0002"}},
	}})...))
	papa.want(papa.confirm(), "Добавлено: 3, уже были: 0")
	papa.showMonth("2026-12")
	papa.wantRow("Заправка", "LUKOIL AZS 77", "2 800,00")
	papa.wantRow("Кафе и рестораны", "LUKOIL AZS 12", "290,00")
	papa.wantRow("Прочее", "OZON", "1 250,00")
}

// unlock types a password into the open password form, taps Open and returns what the app shows next.
func (d *device) unlock(password string) string {
	d.t.Helper()
	d.set(d.item("Пароль"), password)
	d.tap("Открыть")
	d.u.parsing.Wait()
	return texts(d.w.Canvas().Overlays().Top())
}

// confirm accepts the open import question and returns the report, closing it.
func (d *device) confirm() string {
	d.t.Helper()
	yes := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if yes == nil {
		d.t.Fatalf("no import question: %s", texts(d.screen()))
	}
	test.Tap(yes)
	report := texts(d.w.Canvas().Overlays().Top())
	test.Tap(find[*widget.Button](d.w.Canvas().Overlays().Top(), nil))
	return report
}
