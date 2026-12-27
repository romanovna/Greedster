package importer

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"greedster/internal/ledger"
	"greedster/internal/samples"
)

// misprint prints to where a statement prints old, which it must print exactly once.
func misprint(t *testing.T, pages [][]samples.Text, old, to string) []byte {
	t.Helper()
	if n := samples.Retext(pages, old, to); n != 1 {
		t.Fatalf("the statement prints %q %d times, want once", old, n)
	}
	return samples.PDF(pages...)
}

// withoutLine drops the printed lines that hold s.
func withoutLine(pages [][]samples.Text, s string) [][]samples.Text {
	for i, page := range pages {
		if j := slices.IndexFunc(page, func(t samples.Text) bool { return t.S == s }); j >= 0 {
			y := page[j].Y
			pages[i] = slices.DeleteFunc(page, func(t samples.Text) bool { return t.Y == y })
		}
	}
	return pages
}

var kbankEntries = []ledger.Entry{
	{Kind: ledger.Expense, Date: "2026-12-01", Category: "Прочее", Amount: 17000, Currency: "THB", Note: "Transfer Withdrawal: To PromptPay X1234 SOMCHAI", Author: "Мама", Checked: "import"},
	{Kind: ledger.Income, Date: "2026-12-03", Category: "Прочее", Amount: 500000, Currency: "THB", Note: "Transfer Deposit: From X5678 MS. EXAMPLE", Author: "Мама", Checked: "import"},
	{Kind: ledger.Expense, Date: "2026-12-04", Category: "Прочее", Amount: 450000, Currency: "THB", Note: "Payment: Paid for Ref X0016 Rent Co., LTD.", Author: "Мама", Checked: "import"},
	{Kind: ledger.Expense, Date: "2026-12-05", Category: "Прочее", Amount: 8000, Currency: "THB", Note: "Debit Card Spending: Ref Code EDC64445", Author: "Мама", Checked: "import"},
}

func TestParsePDF(t *testing.T) {
	plain := samples.PDF(samples.KBank(samples.DoeKBank)...)
	st, err := ParsePDF(plain, "", "Мама")
	if err != nil {
		t.Fatal(err)
	}
	if st.Holder != "MR. JOHN DOE" || st.Account != "1453123450" {
		t.Errorf("holder %q, account %q; want MR. JOHN DOE, 1453123450", st.Holder, st.Account)
	}
	es := st.Entries
	for i := range es {
		if !ledger.IsID(es[i].ID) {
			t.Errorf("entry %d has ID %q", i, es[i].ID)
		}
	}
	ids := func(es []ledger.Entry) []ledger.Entry {
		out := slices.Clone(es)
		for i := range out {
			out[i].ID = ""
		}
		return out
	}
	if !slices.Equal(ids(es), kbankEntries) {
		t.Errorf("parsed\n%+v\nwant\n%+v", ids(es), kbankEntries)
	}

	for _, pw := range []string{"", "wrong"} {
		if _, err := ParsePDF(samples.KBankLocked, pw, "Мама"); !errors.Is(err, ErrPassword) {
			t.Errorf("password %q: %v, want ErrPassword", pw, err)
		}
	}
	unlocked, err := ParsePDF(samples.KBankLocked, "secret", "Мама")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(unlocked.Entries, es) { // same IDs too: one statement, one set of entries
		t.Errorf("locked copy parsed to\n%+v\nwant\n%+v", unlocked, es)
	}

	// A long balance starts further left, where a short amount would; no deposits makes a zero total.
	payment := []samples.Tx{{Date: "2026-12-01", Time: "12:53", Desc: []string{"Payment"}, Amount: -17000}}
	rich := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "145-3-12345-0", Opening: 12345678, Txs: payment})...)
	if st, err := ParsePDF(rich, "", "Мама"); err != nil || len(st.Entries) != 1 || st.Entries[0].Amount != 17000 || st.Entries[0].Kind != ledger.Expense {
		t.Errorf("long balance: %+v, %v; want one expense of 170.00", st.Entries, err)
	}

	// No Beginning Balance: nothing tells a withdrawal from a deposit.
	noStart := withoutLine(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "145-3-12345-0", Opening: 100000, Txs: payment}), "Beginning Balance")
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"totals off by a satang", misprint(t, samples.KBank(samples.DoeKBank), "4,750.00", "4,750.01"), "итоги"},
		{"another bank", samples.PDF([]samples.Text{{X: 68, Y: 629, S: "01-12-26"}, {X: 234, Y: 629, S: "170.00"}}), "неизвестная выписка"},
		{"no starting balance", samples.PDF(noStart...), "01-12-26 12:53: сумма не сходится"},
		{"cut short", plain[:len(plain)/2], "не удалось прочитать PDF"},
	} {
		if _, err := ParsePDF(c.data, "", "Мама"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}
}

func TestParseBangkokBankPDF(t *testing.T) {
	// Two pages: the balance carries over to page 2, which brings nothing forward.
	st, err := ParsePDF(samples.PDF(samples.BangkokBank(samples.Statement{Holder: "MISS JANE DOE", Account: "777-0-12345-6", Opening: 100000, PerPage: 2, Txs: []samples.Tx{
		{Date: "2026-12-01", Desc: []string{"PMT. PROMPTPAY"}, Details: []string{"mPhone"}, Amount: -4700},
		{Date: "2026-12-02", Desc: []string{"TRF FROM OTH BK"}, Details: []string{"mPhone"}, Amount: 200000},
		{Date: "2026-12-03", Desc: []string{"CASH W/D ATM"}, Details: []string{"ATM CHIANG MAI 2"}, Amount: -100000},
	}})...), "", "Мама")
	if err != nil {
		t.Fatal(err)
	}
	if st.Holder != "MISS JANE DOE" || st.Account != "7770123456" {
		t.Errorf("holder %q, account %q; want MISS JANE DOE, 7770123456", st.Holder, st.Account)
	}
	es := st.Entries
	want := []ledger.Entry{
		{Kind: ledger.Expense, Date: "2026-12-01", Category: "Прочее", Amount: 4700, Currency: "THB", Note: "PMT. PROMPTPAY: mPhone", Author: "Мама", Checked: "import"},
		{Kind: ledger.Income, Date: "2026-12-02", Category: "Прочее", Amount: 200000, Currency: "THB", Note: "TRF FROM OTH BK: mPhone", Author: "Мама", Checked: "import"},
		{Kind: ledger.Expense, Date: "2026-12-03", Category: "Прочее", Amount: 100000, Currency: "THB", Note: "CASH W/D ATM: ATM CHIANG MAI 2", Author: "Мама", Checked: "import"},
	}
	for i := range es {
		es[i].ID = ""
	}
	if !slices.Equal(es, want) {
		t.Errorf("parsed\n%+v\nwant\n%+v", es, want)
	}
}

func TestParseBankSaintPetersburgPDF(t *testing.T) {
	st, err := ParsePDF(samples.PDF(samples.BSPB(samples.IvanovaBSPB)...), "", "Мама")
	if err != nil {
		t.Fatal(err)
	}
	if st.Holder != "Иванова Мария Петровна" || st.Account != "40817810000000000001" {
		t.Errorf("holder %q, account %q; want the name in the footer and the account in the header", st.Holder, st.Account)
	}
	es := st.Entries
	want := []ledger.Entry{
		{Kind: ledger.Expense, Date: "2026-08-01", Category: "Прочее", Amount: 30000, Currency: "RUB", Author: "Мама", Checked: "import",
			Note: `ПАО "БАНК "САНКТ-ПЕТЕРБУРГ" 47422810000000000001: Оплата за телефон в "MTS SPb" НДС не облагается.`},
		{Kind: ledger.Income, Date: "2026-08-14", Category: "Прочее", Amount: 12345678, Currency: "RUB", Author: "Мама", Checked: "import",
			Note: `АО "АЛЬФА-БАНК": ЗАРАБОТНАЯ ПЛАТА.`},
		{Kind: ledger.Expense, Date: "2026-08-21", Category: "Прочее", Amount: 123456, Currency: "RUB", Author: "Мама", Checked: "import",
			Note: "SHOP,ul Sadovaya Sankt-Peterbu, RU: Покупка товара 19.08.2026 17:50 карта *1234"},
		{Kind: ledger.Expense, Date: "2026-08-25", Category: "Прочее", Amount: 5000000, Currency: "RUB", Author: "Мама", Checked: "import",
			Note: "Иванов Иван Иванович 40817810000000000002: Перевод денежных средств . Интернет-банк"},
	}
	for i := range es {
		es[i].ID = ""
	}
	if !slices.Equal(es, want) {
		t.Errorf("parsed\n%+v\nwant\n%+v", es, want)
	}
}

func TestParseRussianStatements(t *testing.T) {
	entry := func(kind, date string, amount int64, note string) ledger.Entry {
		return ledger.Entry{Kind: kind, Date: date, Category: "Прочее", Amount: amount, Currency: "RUB", Note: note, Author: "Папа", Checked: "import"}
	}
	for _, c := range []struct {
		name, account string
		data          []byte
		want          []ledger.Entry
	}{
		{"Sber", "40817810900000000001", samples.PDF(samples.Sber(samples.PetrovSber)...), []ledger.Entry{
			entry(ledger.Income, "2026-12-16", 1230000, "Прочие операции: Зарплата от ООО Ромашка. Операция по счету ****0001"),
			entry(ledger.Expense, "2026-12-12", 100000, "Перевод СБП: Перевод в VTB. Операция по счету ****0001"),
			entry(ledger.Expense, "2026-12-11", 145000, "Супермаркеты: MAGNIT MM. Операция по карте ****0002")}},
		{"VTB", "40817810000000000002", samples.PDF(samples.VTB(samples.PetrovVTB)...), []ledger.Entry{
			entry(ledger.Income, "2026-12-12", 100000, "ПЕТРОВ ПЁТР ПЕТРОВИЧ: Переводы через СБП."),
			entry(ledger.Expense, "2026-12-12", 45010, "Оплата товаров и услуг. MAGNIT MM CENTR. РОССИЯ. Moskva. 991000000001."),
			entry(ledger.Expense, "2026-12-13", 3000, "ПЕТРОВ ПЁТР ПЕТРОВИЧ: Переводы через СБП.")}},
		{"Halva", "40817810000000000003", samples.PDF(samples.Halva(samples.PetrovHalva)...), []ledger.Entry{
			entry(ledger.Income, "2026-12-13", 3000, "Поступление перевода СБП от Пётр Петрович П, БАНК ВТБ (ПАО)"),
			entry(ledger.Expense, "2026-12-13", 1520, "Оплата услуг (ВЫВОЗ ТКО)")}},
	} {
		st, err := ParsePDF(c.data, "", "Папа")
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if st.Holder != "Петров Пётр Петрович" || st.Account != c.account {
			t.Errorf("%s: holder %q, account %q; want Петров Пётр Петрович, %s", c.name, st.Holder, st.Account, c.account)
		}
		for i := range st.Entries {
			st.Entries[i].ID = ""
		}
		if !slices.Equal(st.Entries, c.want) {
			t.Errorf("%s: parsed\n%+v\nwant\n%+v", c.name, st.Entries, c.want)
		}
	}
	for name, data := range map[string][]byte{
		"Sber totals off":   misprint(t, samples.Sber(samples.PetrovSber), "2 450,00", "2 450,01"),
		"VTB totals off":    misprint(t, samples.VTB(samples.PetrovVTB), "480.10 RUB", "480.11 RUB"),
		"Halva balance off": misprint(t, samples.Halva(samples.PetrovHalva), "1,50", "1,51"),
	} {
		if _, err := ParsePDF(data, "", "Папа"); err == nil || !strings.Contains(err.Error(), "итоги") {
			t.Errorf("%s: %v, want the totals not to add up", name, err)
		}
	}
}

// TestShop: a bank's note groups by the shop it names. A transfer, cash and a note typed
// by hand stay themselves, without the words carrying reference codes, card masks or account numbers.
func TestShop(t *testing.T) {
	for file, want := range map[string][]string{ // as the statements print them, Sber newest first
		"family/papa/kbank-2026-12.pdf": {"Transfer Deposit: From BBL MRS. MARIA P+", "7-ELEVEN", "Provincial Electricity Authority",
			"Transfer Withdrawal: To PromptPay SOMCHAI J+", "TOPS MARKET", "Transfer Deposit: From SCB ACME TRADING CO.,+", "Rent Co., LTD.", "GRAB",
			"Cash Withdrawal: ATM KBANK CHIANG MAI 3", "Transfer Withdrawal: To MR. KITTI S+", "MAKRO", "AIS Fibre"},
		"family/mama/bangkokbank-2026-12.pdf": {"TRF TO OTH BK: mPhone", "PMT. PROMPTPAY: mPhone", "BIG C CHIANG MAI", "TRF FROM OTH BK: mPhone",
			"CASH W/D ATM: ATM CHIANG MAI 2", "TRUE MOVE H", "MAKRO", "INTEREST: -", "PMT. PROMPTPAY: mPhone", "VILLA MARKET"},
		"family/mama/bspb-2026-12.pdf": {`ООО "РОГА И КОПЫТА": ЗАРАБОТНАЯ ПЛАТА ЗА НОЯБРЬ Г.`, "PYATEROCHKA",
			"Петров Пётр Петрович Перевод денежных средств . Интернет-банк",
			`ПАО "БАНК "САНКТ-ПЕТЕРБУРГ" Оплата за телефон в "MTS SPb" НДС не облагается.`, "ЖКС № 2 ВЫБОРГСКОГО", "APTEKA OZERKI", "YANDEX.EDA",
			`ПАО "БАНК "САНКТ-ПЕТЕРБУРГ": Капитализация процентов`},
		"family/papa/sber-2026-12.pdf": {"Прочие операции: Зарплата от ООО Ромашка. Операция по счету", "PEREKRESTOK", "SHOKOLADNITSA",
			"Перевод СБП: Перевод в VTB. Операция по счету", "TROIKA", "MTS", "LUKOIL AZS 77",
			"Перевод СБП: Перевод от М. Марии Ивановны П. Операция по счету", "Прочие операции: Кэшбэк по программе СберСпасибо. Операция по счету"},
		"family/papa/vtb-2026-12.pdf":   {"ПЕТРОВ ПЁТР ПЕТРОВИЧ: Переводы через СБП.", "VKUSVILL", "YANDEX*GO", "ПЕТРОВ ПЁТР ПЕТРОВИЧ: Переводы через СБП.", "OZON.RU"},
		"family/papa/halva-2026-12.pdf": {"Поступление перевода СБП от Пётр Петрович П, БАНК ВТБ (ПАО)", "WILDBERRIES", "МОСЭНЕРГОСБЫТ", "APTEKA 36,6"},
	} {
		st, err := ParsePDF(samples.PDF(samples.Family()[file]...), "", "Мама")
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		var got []string
		for _, e := range st.Entries {
			got = append(got, Shop(e.Note))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%q\nwant\n%q", file, got, want)
		}
	}
	for in, want := range map[string]string{
		"Debit Card Spending: Ref Code EDC64511 MAKRO": "MAKRO",
		"PMT FOR GOODS: FOREVER 21":                    "FOREVER 21",
		"Debit Card Spending: Ref Code EDC64511 77":    "77",
		"PMT FOR GOODS: 1234":                          "1234",
		"Транспорт: YANDEX*4121*GO Moscow RUS. Операция по карте ****0002":      "YANDEX*4121*GO Moscow RUS", // the digits are not a code of their own
		"MAKRO Chiang Mai, TH: Покупка товара 01.12.2026 12:40 карта *1234":     "MAKRO",
		"MAKRO 1234 MOSCOW, RU: Покупка товара 01.12.2026 12:40 карта *1234":    "MAKRO",
		"Cafe Pushkin Moscow, RU: Покупка товара 01.12.2026 12:40 карта *1234":  "Cafe Pushkin",
		"ИП ИВАНОВ И. И. 40802810000000000123: Оплата заказа":                   "ИП ИВАНОВ И. И.",
		"Оплата товаров и услуг. ИП ИВАНОВ И. И. РОССИЯ. Moskva. 991000000002.": "ИП ИВАНОВ И. И",

		// No shop, though the note looks like a payment to one.
		"Debit Card Spending: Ref Code EDC64445": "Debit Card Spending: Ref Code",
		"PMT FOR GOODS: mPhone":                  "PMT FOR GOODS: mPhone",
		"PMT FOR GOODS: -":                       "PMT FOR GOODS: -",
		"BILL PAYMENT: mPhone":                   "BILL PAYMENT: mPhone",
		"BILL PAYMENT: ATM CHIANG MAI 2":         "BILL PAYMENT: ATM CHIANG MAI 2",
		"Прочие расходы: Перевод для П. Пётр. Операция по карте ****0002": "Прочие расходы: Перевод для П. Пётр. Операция по карте",
		"Прочие операции: TINKOFF CARD2CARD. Операция по карте ****0002":  "Прочие операции: TINKOFF CARD2CARD. Операция по карте",
		"BILL PAYMENT: AUTO": "BILL PAYMENT: AUTO",
		"Перевод с карты: TINKOFF. Операция по карте ****0002":                  "Перевод с карты: TINKOFF. Операция по карте",
		"Выдача наличных: ATM 60012345 MOSCOW RUS. Операция по карте ****0002":  "Выдача наличных: ATM MOSCOW RUS. Операция по карте",
		"Иванов Иван 40817810000000000002: Возврат на 40702810000000000123: ок": "Иванов Иван Возврат на ок",

		"PYATEROCHKA 1234": "PYATEROCHKA",
		"MTS. Операция по карте ****0002":          "MTS. Операция по карте",
		"From BBL X5678 MRS. MARIA P+":             "From BBL MRS. MARIA P+",
		"ЖКС № 2 ВЫБОРГСКОГО 40702810000000000123": "ЖКС № 2 ВЫБОРГСКОГО",
		"7-11":             "7-11",
		"7-ELEVEN":         "7-ELEVEN",
		"APTEKA 36,6":      "APTEKA 36,6",
		"LUKOIL AZS 77":    "LUKOIL AZS 77",
		"12345":            "12345",
		"  12345   6789  ": "12345 6789",
		"  Makro   ":       "Makro",
		"":                 "",
	} {
		if got := Shop(in); got != want {
			t.Errorf("Shop(%q) = %q, want %q", in, got, want)
		}
	}
	if a, b := ShopKey("Покупка (ПЯТЁРОЧКА)"), ShopKey("пятерочка "); a != b {
		t.Errorf("one shop has two keys: %q and %q", a, b)
	}
}

// TestWithCategories: a statement's shop goes where the family filed that shop and kind before, whoever
// wrote their notes and whatever the outlet. What nobody decided, and a note that names no shop, stays in "Прочее".
func TestWithCategories(t *testing.T) {
	entry := func(kind, category, note string) ledger.Entry {
		return ledger.Entry{Kind: kind, Date: "2026-12-10", Category: category, Amount: 100, Currency: "THB", Note: note}
	}
	have := []ledger.Entry{ // newest first
		entry(ledger.Expense, "Продукты", "Makro"),
		entry(ledger.Income, "Возвраты", "Makro"),

		entry(ledger.Expense, "Кафе и рестораны", "GRAB"), // two each, all for the same amount: nothing tells them apart
		entry(ledger.Expense, "Транспорт", "Grab"),
		entry(ledger.Expense, "Кафе и рестораны", "Grab"),
		entry(ledger.Expense, "Транспорт", "grab"),

		entry(ledger.Expense, "Прочее", "PMT FOR GOODS: TOPS"),
		entry(ledger.Expense, "Прочее", "PMT FOR GOODS: TOPS"),
		entry(ledger.Expense, "Продукты", "TOPS"),
		entry(ledger.Expense, "Прочее", "Ozon"), // typed there by choice
		entry(ledger.Expense, "Прочее", "Ozon"),
		entry(ledger.Expense, "Подарки", "Ozon"),
		entry(ledger.Expense, "Заправка", "Автомобиль: LUKOIL AZS 77. Операция по карте ****0002"),
		entry(ledger.Expense, "Одежда", "Forever 21"),
		entry(ledger.Expense, "Прочее", "VILLA MARKET"),

		entry(ledger.Expense, "Рынок", "PMT. PROMPTPAY: mPhone"),
		entry(ledger.Expense, "Рынок", "PMT FOR GOODS: mPhone"),
		entry(ledger.Expense, "Няня", "Transfer Withdrawal: To X7788 MR. KITTI S+"),
		entry(ledger.Expense, "Рынок", "Cash Withdrawal: ATM KBANK CHIANG MAI 3"),
	}
	var es, want []ledger.Entry
	for _, c := range []struct{ kind, note, category string }{
		{ledger.Expense, "Debit Card Spending: Ref Code EDC70001 MAKRO", "Продукты"},
		{ledger.Income, "PMT FOR GOODS: MAKRO", "Возвраты"},
		{ledger.Expense, "PMT FOR GOODS: GRAB", "Прочее"},
		{ledger.Income, "PMT FOR GOODS: GRAB", "Прочее"},
		{ledger.Expense, "PMT FOR GOODS: TOPS", "Продукты"},
		{ledger.Expense, "PMT FOR GOODS: OZON", "Прочее"},
		{ledger.Expense, "Автомобиль: LUKOIL AZS 12. Операция по карте ****0002", "Заправка"}, // another outlet
		{ledger.Expense, "PMT FOR GOODS: FOREVER 21", "Одежда"},
		{ledger.Expense, "PMT FOR GOODS: VILLA MARKET", "Прочее"},
		{ledger.Expense, "PMT FOR GOODS: BIG C", "Прочее"},
		{ledger.Expense, "PMT. PROMPTPAY: mPhone", "Прочее"},
		{ledger.Expense, "PMT FOR GOODS: mPhone", "Прочее"},
		{ledger.Expense, "Transfer Withdrawal: To X7788 MR. KITTI S+", "Прочее"},
		{ledger.Expense, "Cash Withdrawal: ATM KBANK CHIANG MAI 3", "Прочее"},
	} {
		es = append(es, entry(c.kind, "Прочее", c.note))
		want = append(want, entry(c.kind, c.category, c.note))
	}
	ledger.FillImportIDs(es)
	for i := range es {
		want[i].ID = es[i].ID // a statement's IDs are the same whatever a device knows of its shops
	}
	was := slices.Clone(es)
	if got := WithCategories(es, have, nil, unknown); !slices.Equal(got, want) {
		t.Errorf("filed\n%+v\nwant\n%+v", got, want)
	}
	if !slices.Equal(es, was) {
		t.Errorf("the statement itself changed to\n%+v", es)
	}
}

// unknown is for shops nobody knows but the family.
func unknown(ledger.Entry) string { return "" }

// TestWithCategoriesKnownShop: a shop everybody knows goes home unless the family chose otherwise. Those the app filed at
// home keep the rest there until two choices of like amounts say otherwise, so a coffee does not take the station along; what
// it filed elsewhere has no say.
func TestWithCategoriesKnownShop(t *testing.T) {
	entry := func(category string, rubles int64) ledger.Entry {
		return ledger.Entry{Kind: ledger.Expense, Category: category, Amount: rubles * 100, Currency: "RUB", Note: "PMT FOR GOODS: LUKOIL"}
	}
	home := func(ledger.Entry) string { return "Заправка" }
	chose := func(rubles ...int64) (es []ledger.Entry) {
		for _, r := range rubles {
			es = append(es, entry("Кафе", r))
		}
		return es
	}
	auto := map[string]ledger.Filed{}
	filed := func(category string, rubles ...int64) (es []ledger.Entry) {
		for _, r := range rubles {
			e := entry(category, r)
			e.ID = rand.Text()
			auto[e.ID] = ledger.AsImported
			es = append(es, e)
		}
		return es
	}
	fuel := filed("Заправка", 3000, 2900, 1500)
	for _, c := range []struct {
		name   string
		have   []ledger.Entry
		rubles int64
		want   string
	}{
		{"nobody chose", nil, 2800, "Заправка"},
		{"the app's own are no choice", filed("Кафе", 2800, 2900, 3000), 2800, "Заправка"},
		{"left where they lie", filed("Прочее", 2800), 2800, "Заправка"},
		{"one gift, the rest still where an older version left them", append(chose(2500), filed("Прочее", 2800, 2900)...), 2800, "Заправка"},
		{"the family files it elsewhere", chose(2500, 3000), 2800, "Кафе"},
		{"fuel after one coffee moved", slices.Concat(chose(250), fuel), 2800, "Заправка"},
		{"a second coffee", slices.Concat(chose(250), fuel), 260, "Заправка"},
		{"a third coffee", slices.Concat(chose(250, 270), fuel), 260, "Кафе"},
		{"3 times a coffee", slices.Concat(chose(250, 270), fuel), 750, "Кафе"},
		{"fuel after two coffees", slices.Concat(chose(250, 270), fuel), 800, "Заправка"},
		{"coffee the family told apart from a meal", slices.Concat(chose(250), []ledger.Entry{entry("Подарки", 260)}, fuel), 255, "Заправка"},
	} {
		if got := WithCategories([]ledger.Entry{entry("Прочее", c.rubles)}, c.have, auto, home)[0].Category; got != c.want {
			t.Errorf("%s: %d ₽ filed under %s, want %s", c.name, c.rubles, got, c.want)
		}
	}
	transfer := entry("Прочее", 100)
	transfer.Note = "Transfer Withdrawal: To X7788 MR. LUKOIL"
	if got := WithCategories([]ledger.Entry{transfer}, nil, nil, home)[0].Category; got != "Прочее" {
		t.Errorf("a transfer filed under %s, want it left alone", got)
	}
}

// TestWithCategoriesMatched: typed entries say something of the shop their payments were matched with only if the family
// never filed it and it is no known one, for like amounts, and if none like it lies elsewhere.
func TestWithCategoriesMatched(t *testing.T) {
	const garage, kitti = "PMT FOR GOODS: SOMCHAI GARAGE", "Transfer Withdrawal: To X7788 MR. KITTI S+"
	entry := func(category, note string, baht int64) ledger.Entry {
		return ledger.Entry{ID: rand.Text(), Kind: ledger.Expense, Category: category, Amount: baht * 100, Currency: "THB", Note: note}
	}
	confirmed := func(e ledger.Entry) ledger.Entry {
		e.Statement = fmt.Sprintf("%s %s %s %d %s", rand.Text(), e.Date, e.Kind, e.Amount, e.Currency)
		return e
	}
	typed := func(category, bank string, baht int64) ledger.Entry { // and matched
		e := entry(category, "своими словами", baht)
		e.Bank = bank
		return confirmed(e)
	}
	named := typed("Мото", garage, 500)
	named.Note = "Somchai Garage"
	rubles, refund := typed("Мото", garage, 500), typed("Мото", garage, 500)
	rubles.Currency, refund.Kind = "RUB", ledger.Income
	rubles, refund = confirmed(rubles), confirmed(refund)
	changed := typed("Мото", garage, 550)
	changed.Amount = 60000
	back := typed("Подарки", "Transfer Deposit: From BBL X7788 KITTI S+", 200)
	back.Kind = ledger.Income // changed since, too: who sent it is no guess
	auto := map[string]ledger.Filed{}
	filed := func(category string, baht int64) ledger.Entry {
		e := entry(category, garage, baht)
		auto[e.ID] = ledger.AsImported
		return e
	}
	oil := typed("Мото", garage, 500)
	for _, c := range []struct {
		name string
		have []ledger.Entry
		home string
		e    ledger.Entry
		want string
	}{
		{"one alone", []ledger.Entry{oil}, "", filed("Прочее", 600), "Прочее"},
		{"two that agree", []ledger.Entry{oil, typed("Мото", garage, 550)}, "", filed("Прочее", 600), "Мото"},
		{"an amount like neither", []ledger.Entry{oil, typed("Мото", garage, 550)}, "", filed("Прочее", 5000), "Прочее"},
		{"an amount like one of the two", []ledger.Entry{oil, typed("Мото", garage, 1800)}, "", filed("Прочее", 5000), "Прочее"},
		{"two that agree and one apart", []ledger.Entry{oil, typed("Мото", garage, 550), typed("Подарки", garage, 600)}, "", filed("Прочее", 510), "Прочее"},
		{"two and one in Прочее, which is no choice", []ledger.Entry{oil, typed("Мото", garage, 550), typed("Прочее", garage, 520)}, "", filed("Прочее", 600), "Мото"},
		{"another shop's", []ledger.Entry{oil, typed("Мото", "PMT FOR GOODS: BAAN SHOP", 550)}, "", filed("Прочее", 600), "Прочее"},
		{"whose sum a person changed since", []ledger.Entry{oil, changed}, "", filed("Прочее", 600), "Прочее"},
		{"another currency", []ledger.Entry{oil, rubles}, "", filed("Прочее", 600), "Прочее"},
		{"another kind", []ledger.Entry{oil, refund}, "", filed("Прочее", 600), "Прочее"},
		{"named by hand, one choice and not two", []ledger.Entry{named}, "Прочее", filed("Прочее", 600), "Прочее"},
		{"beside one the app filed", []ledger.Entry{oil, filed("Мото", 550)}, "", filed("Прочее", 600), "Прочее"},
		{"a known shop", []ledger.Entry{oil, typed("Мото", garage, 550)}, "Продукты", filed("Прочее", 600), "Продукты"},
		{"a name for several things", []ledger.Entry{oil, typed("Мото", garage, 550)}, "Прочее", filed("Прочее", 600), "Мото"},
		{"against a person's choice", []ledger.Entry{oil, typed("Мото", garage, 550), entry("Подарки", garage, 3000)}, "", filed("Прочее", 600), "Подарки"},
		{"against it, filed by it", []ledger.Entry{oil, typed("Мото", garage, 550), entry("Подарки", garage, 3000)}, "", filed("Подарки", 600), "Подарки"},
		{"against it, though matches filed some", []ledger.Entry{oil, typed("Мото", garage, 550), filed("Мото", 600), entry("Подарки", garage, 3000)}, "", filed("Прочее", 610), "Прочее"},
		{"where a person's choices disagree", []ledger.Entry{oil, typed("Мото", garage, 550), entry("Мото", garage, 520), entry("Подарки", garage, 3000)}, "", filed("Прочее", 600), "Прочее"},
		{"filed by a choice, others far from it", []ledger.Entry{oil, typed("Мото", garage, 550), entry("Дети", garage, 2000), entry("Подарки", garage, 100)}, "", filed("Дети", 520), "Дети"},
		{"filed elsewhere already", []ledger.Entry{oil, typed("Мото", garage, 550)}, "", filed("Подарки", 600), "Подарки"},
		{"a person", []ledger.Entry{typed("Мото", kitti, 500), typed("Мото", kitti, 550)}, "", entry("Прочее", kitti, 600), "Мото"},
		{"a person, one beside a choice", []ledger.Entry{typed("Мото", kitti, 500), entry("Мото", kitti, 550)}, "", entry("Прочее", kitti, 600), "Мото"},
		{"a person who pays back, typed too", []ledger.Entry{typed("Мото", kitti, 500), typed("Мото", kitti, 550), back}, "", entry("Прочее", kitti, 600), "Прочее"},
		{"cash", []ledger.Entry{typed("Рынок", "Cash Withdrawal: ATM KBANK CHIANG MAI 3", 500), typed("Рынок", "Cash Withdrawal: ATM KBANK CHIANG MAI 3", 550)}, "", entry("Прочее", "Cash Withdrawal: ATM KBANK CHIANG MAI 3", 600), "Прочее"},
	} {
		home := func(ledger.Entry) string { return c.home }
		if got := WithCategories([]ledger.Entry{c.e}, AsPrinted(c.have), auto, home)[0].Category; got != c.want {
			t.Errorf("%s: filed under %s, want %s", c.name, got, c.want)
		}
	}
}

// TestWithCategoriesPerson: a transfer goes where the family put two of like amounts to the same person, and only if that
// person never sent money back. A bank may print a name with a title or cut it short, and two people may share one.
func TestWithCategoriesPerson(t *testing.T) {
	entry := func(kind, category, note string, sum int64) ledger.Entry {
		return ledger.Entry{Kind: kind, Category: category, Amount: sum * 100, Currency: "THB", Note: note}
	}
	const (
		kitti   = "Transfer Withdrawal: To X7788 MR. KITTI S+"
		bspb    = "Иванов Иван Иванович 40817810000000000002: Перевод денежных средств . Интернет-банк"
		foreign = "SMITH JOHN 40820810000000000002: Перевод денежных средств"
		vtb     = "ИВАНОВ ИВАН ИВАНОВИЧ: Переводы через СБП."
		sber    = "Перевод СБП: Перевод в VTB. Операция по счету ****0001"
	)
	chose := func(note string, sums ...int64) (es []ledger.Entry) {
		for _, s := range sums {
			es = append(es, entry(ledger.Expense, "Мото", note, s))
		}
		return es
	}
	from := func(note string) ledger.Entry { return entry(ledger.Income, "Прочее", note, 50) }
	for _, c := range []struct {
		name string
		have []ledger.Entry
		note string
		sum  int64
		want string
	}{
		{"one choice", chose(kitti, 800), kitti, 800, "Прочее"},
		{"two", chose(kitti, 800, 1000), kitti, 900, "Мото"},
		{"a loan", chose(kitti, 800, 1000), kitti, 3100, "Прочее"},
		{"two that disagree", append(chose(kitti, 800), entry(ledger.Expense, "Подарки", kitti, 1000)), kitti, 900, "Прочее"},
		{"a namesake", chose(kitti, 800, 1000), "Transfer Withdrawal: To X1111 MR. KITTI S+", 900, "Прочее"},
		{"by another bank", chose(kitti, 800, 1000), "Transfer Withdrawal: To SCB X7788 KITTI S+", 900, "Мото"},
		{"who sent money", append(chose(kitti, 800, 1000), from("Transfer Deposit: From BBL X2222 KITTI SOMBOON+")), kitti, 900, "Прочее"},
		{"who sent money under a shorter name", append(chose(kitti, 800, 1000), from("Transfer Deposit: From BBL X2222 KITTI+")), kitti, 900, "Прочее"},
		{"while another did", append(chose(kitti, 800, 1000), from("Transfer Deposit: From BBL X2222 MR. KIT S+")), kitti, 900, "Мото"},
		{"Bank Saint Petersburg", chose(bspb, 800, 1000), bspb, 900, "Мото"},
		{"a foreigner there", chose(foreign, 800, 1000), foreign, 900, "Мото"},
		{"VTB", chose(vtb, 800, 1000), vtb, 900, "Мото"},
		{"paid from one bank, paying back to the other", append(chose(bspb, 800, 1000), from(vtb)), bspb, 900, "Прочее"},
		{"by a double name, paying back to it", append(chose("Анна Иванова-Петрова 40817810000000000002: Перевод", 800, 1000), from("АННА ИВАНОВА-ПЕТРОВА: Переводы через СБП.")), "Анна Иванова-Петрова 40817810000000000002: Перевод", 900, "Прочее"},
		{"typed by hand", chose("Иванов Иван Иванович", 800, 1000), vtb, 900, "Мото"},
		{"Sber, which names nobody", chose(sber, 800, 1000), sber, 900, "Прочее"},
	} {
		if got := WithCategories([]ledger.Entry{entry(ledger.Expense, "Прочее", c.note, c.sum)}, c.have, nil, unknown)[0].Category; got != c.want {
			t.Errorf("%s: filed under %s, want %s", c.name, got, c.want)
		}
	}
	paid, back := entry(ledger.Expense, "Прочее", kitti, 900), from("Transfer Deposit: From BBL X7788 KITTI S+")
	if got := WithCategories([]ledger.Entry{paid, back}, chose(kitti, 800, 1000), nil, unknown); got[0].Category != "Прочее" {
		t.Errorf("filed under %s though the same statement shows money back", got[0].Category)
	}
}

// TestWithCategoriesAgain: an entry the app has filed in a shop's category moves on once two choices of like amounts say so,
// and back to "Прочее" when one does; no other choice moves it, nor the loss of the one it followed.
func TestWithCategoriesAgain(t *testing.T) {
	entry := func(category string, sum int64) ledger.Entry {
		return ledger.Entry{Kind: ledger.Expense, Category: category, Amount: sum * 100, Currency: "THB", Note: "PMT FOR GOODS: SOMCHAI GARAGE"}
	}
	for _, c := range []struct {
		name string
		have []ledger.Entry
		sum  int64
		want string
	}{
		{"the choice stands", []ledger.Entry{entry("Мото", 500)}, 400, "Мото"},
		{"no choice is left", nil, 400, "Мото"},
		{"another like it", []ledger.Entry{entry("Подарки", 1000), entry("Мото", 500)}, 700, "Прочее"},
		{"another like it, none left for its own", []ledger.Entry{entry("Подарки", 1000)}, 700, "Прочее"},
		{"two others like it", []ledger.Entry{entry("Подарки", 1000), entry("Подарки", 900), entry("Мото", 500)}, 950, "Подарки"},
		{"two others, the second not like it", []ledger.Entry{entry("Подарки", 1000), entry("Подарки", 2200)}, 700, "Прочее"},
		{"far from another", []ledger.Entry{entry("Подарки", 6000), entry("Мото", 500)}, 400, "Мото"},
		{"far from another, none left for its own", []ledger.Entry{entry("Подарки", 6000), entry("Подарки", 5000)}, 400, "Мото"},
		{"another in another currency", []ledger.Entry{{Kind: ledger.Expense, Category: "Подарки", Amount: 70000, Currency: "RUB", Note: "PMT FOR GOODS: SOMCHAI GARAGE"}}, 700, "Мото"},
	} {
		if got := WithCategories([]ledger.Entry{entry("Мото", c.sum)}, c.have, nil, unknown)[0].Category; got != c.want {
			t.Errorf("%s: goes to %s, want %s", c.name, got, c.want)
		}
	}
	// Those already with a chain's preset or the family's own category for it stay there too, for as long.
	market := func(ledger.Entry) string { return "Продукты" }
	kept := []ledger.Entry{entry("Подарки", 6000), entry("Мото", 500)}
	if got := WithCategories([]ledger.Entry{entry("Мото", 400), entry("Мото", 5000)}, kept, nil, market); got[0].Category != "Мото" || got[1].Category != "Продукты" {
		t.Errorf("of a known chain, 400 goes to %s and 5000 to %s, want Мото and Продукты", got[0].Category, got[1].Category)
	}

	// The choice the app went by is gone, and one gift is all there is: new payments wait for a second one.
	for _, lies := range []string{"Мото", "Прочее"} {
		old := entry(lies, 700)
		old.ID = "old"
		auto := map[string]ledger.Filed{"old": ledger.ByApp}
		for gifts, want := range map[int]string{1: "Прочее", 2: "Подарки"} {
			have := append(slices.Repeat([]ledger.Entry{entry("Подарки", 600)}, gifts), old)
			if got := WithCategories([]ledger.Entry{entry("Прочее", 650)}, have, auto, unknown)[0].Category; got != want {
				t.Errorf("after %d gifts, with the shop's rest in %s, a new payment goes to %s, want %s", gifts, lies, got, want)
			}
		}
	}
}

// TestWithCategoriesMixedShop: a shop the family files under several categories goes by the 3 choices closest in
// amount, and stays in "Прочее" where they disagree or are fewer.
func TestWithCategoriesMixedShop(t *testing.T) {
	entry := func(category string, rubles int64) ledger.Entry {
		return ledger.Entry{Kind: ledger.Expense, Date: "2026-12-10", Category: category, Amount: rubles * 100, Currency: "RUB", Note: "PMT FOR GOODS: SHOP"}
	}
	chose := func(category string, rubles ...int64) (es []ledger.Entry) {
		for _, r := range rubles {
			es = append(es, entry(category, r))
		}
		return es
	}
	inBaht := func(es []ledger.Entry) []ledger.Entry {
		for i := range es {
			es[i].Currency = "THB"
		}
		return es
	}
	fuel, coffee := chose("Заправка", 3000, 2900, 1500), chose("Кафе", 250, 310, 280)
	for _, c := range []struct {
		name   string
		have   []ledger.Entry // newest first
		rubles int64
		want   string
	}{
		{"fuel", slices.Concat(coffee, fuel), 2800, "Заправка"},
		{"coffee", slices.Concat(coffee, fuel), 270, "Кафе"},
		{"dearer than any coffee, far from fuel", slices.Concat(coffee, fuel), 450, "Кафе"},
		{"3 times a coffee, under 2 times less than fuel", slices.Concat(coffee, chose("Заправка", 1500, 1600, 1700)), 900, "Заправка"},
		{"a second coffee after one", slices.Concat(coffee[:1], fuel), 260, "Прочее"},
		{"a third coffee after two", slices.Concat(coffee[:2], fuel), 260, "Прочее"},
		{"fuel after one coffee", slices.Concat(coffee[:1], fuel), 2800, "Заправка"},
		{"fuel after a top-up as small as a coffee", slices.Concat(chose("Заправка", 400), coffee, fuel), 2800, "Заправка"},
		{"fuel before a month of coffee typed daily", slices.Concat(slices.Repeat(coffee, 10), fuel), 2800, "Заправка"},
		{"near the only gift", slices.Concat(chose("Продукты", 900, 1400), chose("Подарки", 1500), chose("Продукты", 1600, 2000, 500)), 1500, "Прочее"},
		{"far from the only gift", slices.Concat(chose("Продукты", 900, 700), chose("Подарки", 1500), chose("Продукты", 1600, 2000, 500)), 600, "Продукты"},
		{"a marketplace", slices.Concat(chose("Одежда", 1000), chose("Дети", 1100), chose("Одежда", 1200), chose("Дети", 1300), chose("Одежда", 1400), chose("Дети", 1500)), 1250, "Прочее"},
		{"closer amounts in another currency", slices.Concat(inBaht(chose("Кафе", 2800, 2700, 2600)), fuel), 2800, "Заправка"},
		{"two choices in this currency", slices.Concat(inBaht(chose("Кафе", 2800, 2700, 2600)), fuel[:2]), 2800, "Прочее"},
	} {
		if got := WithCategories([]ledger.Entry{entry("Прочее", c.rubles)}, c.have, nil, unknown)[0].Category; got != c.want {
			t.Errorf("%s: %d ₽ filed under %s, want %s", c.name, c.rubles, got, c.want)
		}
	}
}

// A file that would take gigabytes or minutes to read is refused first: too many pages, or a page too heavy to be
// a statement's by itself, by the forms it draws again and again or by the letters its font makes of one.
func TestPDFTooBig(t *testing.T) {
	many := make([][]samples.Text, maxPDFPages+1)
	heavy := make([]samples.Text, maxPageContent/30) // each prints as a ~40-byte line of content
	for i := range heavy {
		heavy[i] = samples.Text{X: 10, Y: 10, S: "A"}
	}
	dense := make([][]samples.Text, maxPDFLetters/maxPageLetters+1)
	for i := range dense {
		dense[i] = []samples.Text{{X: 10, Y: 10, S: strings.Repeat("A ", maxPageLetters/2-5)}}
	}
	word, draws := "BT /F1 9 Tf (A) Tj ET ", strings.Repeat("/X Do ", 1000)
	unfold := "1 beginbfchar <41> <" + strings.Repeat("0041", 1000) + "> endbfchar"
	for name, file := range map[string][]byte{
		"pages":           samples.PDF(many...),
		"content":         samples.PDF(heavy),
		"word":            formPDF("", "BT /F1 9 Tf ("+strings.Repeat("A", maxPageLetters)+") Tj ET"),
		"letters":         samples.PDF(dense...),
		"unfolded letter": formPDF("/ToUnicode 6 0 R", strings.Repeat(word, 100), unfold),
		"form":            formPDF("", draws, strings.Repeat(word, 100)),
		"form in a form":  formPDF("", draws, draws, word),
		"form in itself":  formPDF("", "/X Do ", "/X Do /X Do /X Do /X Do "),
	} {
		if _, err := ParsePDF(file, "", "Мама"); err == nil || !strings.Contains(err.Error(), "Файл слишком большой для выписки") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A page within every limit may still be slow to read, as one that draws an empty form over and over is.
func TestPDFTooSlow(t *testing.T) {
	was := maxPDFTime
	t.Cleanup(func() { maxPDFTime = was })
	maxPDFTime = 10 * time.Millisecond
	_, err := ParsePDF(formPDF("", strings.Repeat("/X Do ", 200_000), ""), "", "Мама")
	if err == nil || !strings.Contains(err.Error(), "Файл слишком большой для выписки") {
		t.Error(err)
	}
}

// A form drawn once, as a letterhead is, does not make a file too big.
func TestPDFFormDrawnOnce(t *testing.T) {
	_, err := ParsePDF(formPDF("", "/X Do", "BT /F1 9 Tf (A) Tj ET"), "", "Мама")
	if err == nil || !strings.Contains(err.Error(), "неизвестная выписка") { // read through, only no bank's
		t.Error(err)
	}
}

// formPDF is a page of content with forms: it draws the first as /X, each form the next one, and the last itself.
// Font is what to add to the font /F1; the first form is object 6.
func formPDF(font, content string, forms ...string) []byte {
	stream := func(dict, s string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(s), s)
	}
	resources := func(form int) string {
		return fmt.Sprintf("/Resources << /Font << /F1 3 0 R >> /XObject << /X %d 0 R >> >>", form)
	}
	const first = 6 // object number of the first form
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [4 0 R] /Count 1 >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica " + font + " >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 5 0 R " + resources(first) + " >>", stream("", content)}
	for i, f := range forms {
		next := min(first+i+1, first+len(forms)-1)
		objs = append(objs, stream("/Type /XObject /Subtype /Form /BBox [0 0 595 842] "+resources(next), f))
	}
	return samples.Objects(objs...)
}
