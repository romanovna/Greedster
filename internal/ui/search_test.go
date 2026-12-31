package ui

import (
	"cmp"
	"slices"
	"strings"
	"testing"
	"time"

	"greedster/internal/ledger"
)

// clock stops the time at noon of day until the test ends.
func clock(t *testing.T, day string) {
	t.Helper()
	was := now
	t.Cleanup(func() { now = was })
	at, err := time.ParseInLocation(time.DateOnly, day, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return at.Add(12 * time.Hour) }
}

// presets are the categories the app comes with, as the search is told of them: those of several words in either language.
var presets = slices.DeleteFunc(slices.Concat(expenseCategories, incomeCategories), func(c string) bool { return !strings.Contains(c, " ") && !strings.Contains(en[c], " ") })

func TestParseQuery(t *testing.T) {
	clock(t, "2026-12-24")
	defer func(l, c string) { language, mainCurrency = l, c }(language, mainCurrency)
	for _, c := range []struct {
		in, words string
		min, max  int64
		from, to  string
		main      string // RUB if empty
	}{
		{in: "Мама кафе", words: "мама кафе"},
		{in: "", words: ""},
		{in: "до", words: "до"},
		{in: "из за", words: "из за"},
		{in: "врачи и аптеки", words: "врачи|аптеки"},
		{in: "на такси и на бензин", words: "такси|бензин"},
		{in: "такси, бензин", words: "такси|бензин"},
		{in: "дом и быт", words: "дом и быт"},
		{in: "сдача жилья за год", words: "сдача жилья", from: "2026-01-01", to: "2026-12-31"},
		{in: "подарки и цветы", words: "подарки|цветы"},
		{in: "кафе или ресторан", words: "кафе|ресторан"},
		{in: "доходы и расходы", words: "доходы|расходы"},
		{in: "расходы и такси", words: "расходы такси"},
		{in: "мама, кафе", words: "мама кафе"},

		{in: "больше 10 000", min: 1000001},
		{in: "расходы больше 10к", words: "расходы", min: 1000001},
		{in: "от 500 до 1500 руб", min: 50000, max: 150000},
		{in: "меньше 99,50", max: 9949},
		{in: "меньше 0,01", max: 1},
		{in: ">1000", min: 100001},
		{in: "до 300", max: 30000},
		{in: "кафе до 2000", words: "кафе", max: 200000},
		{in: "от 2025 ₽", min: 202500},
		{in: "расходы не больше 500", words: "расходы", max: 50000},
		{in: "не дороже 500", max: 50000},
		{in: "не менее 500", min: 50000},
		{in: "больше чем 500", min: 50001},
		{in: "taxi over 1,000 in October", words: "taxi", min: 100001, from: "2026-10-01", to: "2026-10-31"},
		{in: "more than 500 October", min: 50001, from: "2026-10-01", to: "2026-10-31"},
		{in: "up to 300 October", max: 30000, from: "2026-10-01", to: "2026-10-31"},

		{in: "больше 500 $", words: "$", min: 50001}, // the limit is in the main currency, another's sign a word
		{main: "EUR", in: "от 10 до 20 €", min: 1000, max: 2000},
		{main: "EUR", in: "кафе больше 5 евро", words: "кафе", min: 501},
		{main: "EUR", in: "больше 500 ₽", words: "₽", min: 50001},
		{main: "USD", in: "до 20 $", max: 2000},
		{main: "USD", in: "over 20 dollars in October", min: 2001, from: "2026-10-01", to: "2026-10-31"},
		{main: "USD", in: "over $1,200.50 in October", min: 120051, from: "2026-10-01", to: "2026-10-31"},
		{main: "EUR", in: "до €5", max: 500},
		{in: "больше $20", words: "больше $20"},
		{main: "CZK", in: "больше 500 Kč", min: 50001}, // its K is no thousand
		{main: "CZK", in: "больше 500 крон", min: 50001},
		{main: "THB", in: "больше 500 бат", min: 50001},
		{main: "THB", in: "больше 500 батон", words: "батон", min: 50001},
		{main: "PHP", in: "до 300 песо", max: 30000},
		{main: "KZT", in: "до 300 KZT", max: 30000}, // a newer version's

		{in: "с 3 по 12 октября", from: "2026-10-03", to: "2026-10-12"},
		{in: "3–12 октября", from: "2026-10-03", to: "2026-10-12"},
		{in: "3-12 окт 2025 отель", words: "отель", from: "2025-10-03", to: "2025-10-12"},
		{in: "from 3 to 12 October 2025", from: "2025-10-03", to: "2025-10-12"},
		{in: "28 декабря - 8 января", from: "2025-12-28", to: "2026-01-08"},
		{in: "20 декабря - 8 января", from: "2026-12-20", to: "2027-01-08"}, // it has begun
		{in: "28 дек 2024 - 8 янв", from: "2024-12-28", to: "2025-01-08"},
		{in: "1 января 2025 - 31 декабря 2026", from: "2025-01-01", to: "2026-12-31"},
		{in: "с 1 ноября 2024 по 31 декабря 2025", from: "2024-11-01", to: "2025-12-31"},
		{in: "с января по март", from: "2026-01-01", to: "2026-03-31"},
		{in: "ноябрь-февраль 2026", from: "2025-11-01", to: "2026-02-28"},
		{in: "29 февраля", from: "2024-02-29", to: "2024-02-29"},
		{in: "31 июня", words: "31 июня"},
		{in: "10 кофе", words: "10 кофе"},
		{in: "такси больше 1000 3–12 октября", words: "такси", min: 100001, from: "2026-10-03", to: "2026-10-12"},

		{in: "продукты за октябрь 2025", words: "продукты", from: "2025-10-01", to: "2025-10-31"},
		{in: "в октябре 2025", from: "2025-10-01", to: "2025-10-31"},
		{in: "октябрь 2025 г.", from: "2025-10-01", to: "2025-10-31"},
		{in: "2025 октябрь", from: "2025-10-01", to: "2025-10-31"},
		{in: "октябрь такси 2025", words: "такси", from: "2025-10-01", to: "2025-10-31"},
		{in: "бензин в октябре", words: "бензин", from: "2026-10-01", to: "2026-10-31"},
		{in: "октябрь и ноябрь", from: "2026-10-01", to: "2026-11-30"},
		{in: "расходы за апрель и март", words: "расходы март", from: "2026-04-01", to: "2026-04-30"}, // no neighbours: the other is named as not found
		{in: "такси октябрь и ноябрь", words: "такси", from: "2026-10-01", to: "2026-11-30"},
		{in: "такси октябрь и декабрь", words: "такси декабрь", from: "2026-10-01", to: "2026-10-31"},
		{in: "5 и 6 декабря", from: "2026-12-05", to: "2026-12-06"},
		{in: "с 28 по 6 декабря", from: "2026-11-28", to: "2026-12-06"},
		{in: "дек прошлого года", from: "2025-12-01", to: "2025-12-31"},
		{in: "расходы с 2025 по 2026", words: "расходы", from: "2025-01-01", to: "2026-12-31"},
		{in: "все расходы за весь 2025 год", words: "расходы", from: "2025-01-01", to: "2025-12-31"},
		{in: "Майя", words: "майя"},
		{in: "мая", words: "мая"},
		{in: "бензин за 2025", words: "бензин", from: "2025-01-01", to: "2025-12-31"},
		{in: "за 2025 год", from: "2025-01-01", to: "2025-12-31"},
		{in: "такси больше 500 2025", words: "такси", min: 50001, from: "2025-01-01", to: "2025-12-31"},

		{in: "расходы с 5 декабря", words: "расходы", from: "2026-12-05", to: end},
		{in: "после 5 декабря", from: "2026-12-06", to: end},
		{in: "до 5 декабря", from: begin, to: "2026-12-04"},
		{in: "по 5 декабря", from: begin, to: "2026-12-05"},
		{in: "такси с октября 2025", words: "такси", from: "2025-10-01", to: end},
		{in: "до марта", from: begin, to: "2026-02-28"},
		{in: "такси с 2025", words: "такси", from: "2025-01-01", to: end},
		{in: "такси до 2025", words: "такси", from: begin, to: "2024-12-31"},

		{in: "с прошлого месяца", from: "2026-11-01", to: end},
		{in: "до прошлого года", from: begin, to: "2024-12-31"},
		{in: "expenses since last month", words: "expenses", from: "2026-11-01", to: end},
		{in: "expenses up to October", words: "expenses", from: begin, to: "2026-10-31"},
		{in: "from 500 to 2000 October", min: 50000, max: 200000, from: "2026-10-01", to: "2026-10-31"},
		{in: "такси за год", words: "такси", from: "2026-01-01", to: "2026-12-31"},
		{in: "за 3 месяца", from: "2026-10-01", to: "2026-12-31"},
		{in: "за 12 мес", from: "2026-01-01", to: "2026-12-31"},
		{in: "last 12 months", from: "2026-01-01", to: "2026-12-31"},
		{in: "makro за всё время", words: "makro", from: begin, to: end},
		{in: "пожертвования за прошлый год", words: "пожертвования", from: "2025-01-01", to: "2025-12-31"},
		{in: "в прошлом месяце makro", words: "makro", from: "2026-11-01", to: "2026-11-30"},
		{in: "в этом году", from: "2026-01-01", to: "2026-12-31"},
		{in: "подарки новый год", words: "подарки новый год"},
	} {
		language = "ru"
		if strings.Contains(c.in, "October") {
			language = "en"
		}
		mainCurrency = cmp.Or(c.main, "RUB")
		q := parseQuery(c.in, presets)
		var words []string
		for _, either := range q.words {
			var texts []string
			for _, w := range either {
				texts = append(texts, w.text)
			}
			words = append(words, strings.Join(texts, "|"))
		}
		if got := strings.Join(words, " "); got != c.words || q.min != c.min || q.max != c.max || q.from != c.from || q.to != c.to {
			t.Errorf("%q asks for %q, %d..%d, %s..%s, want %q, %d..%d, %s..%s", c.in, got, q.min, q.max, q.from, q.to, c.words, c.min, c.max, c.from, c.to)
		}
	}
}

// TestTopics: a word finds what it means, and never more than that.
func TestTopics(t *testing.T) {
	clock(t, "2026-12-24")
	for _, c := range []struct {
		q, category, note string
		want              bool
	}{
		{"бензин", "Заправка", "", true},
		{"бензина", "Заправка", "", true},
		{"бенз", "Заправка", "", true},
		{"топливо", "Прочее", "LUKOIL AZS 77", true},
		{"fuel", "АЗС", "", true},                            // the family's own category
		{"бензин", "Кафе и рестораны", "LUKOIL кофе", false}, // the family filed it elsewhere
		{"бензин", "Прочее", "OPTTION", false},               // PTT inside a word is no fuel
		{"газ", "Прочее", "газета", true},                    // its letters, as ever
		{"газета", "Коммуналка", "газ", false},
		{"такси", "Транспорт", "Yandex*4121*Go", true},
		{"такси", "Транспорт", "Метро", false},
		{"транспорт", "Транспорт", "Такси", true},
		{"такси", "Такси", "", true},
		{"транспорт", "Такси", "Yandex Go", false},
		{"ремонт", "Ремонт", "", true},
		{"ремонт", "Дом и быт", "LEROY MERLIN", true}, // from before "Ремонт" came with the app
		{"ремонт", "Дом и быт", "IKEA", false},
		{"ремонт", "Автосервис", "Ремонт подвески", true},
		{"ремонт", "Автосервис", "Авторемонт", false}, // letters inside another word, as with "спорт"
		{"доставка еды", "Доставка еды", "", true},
		{"комиссии", "Комиссии банка", "", true},
		{"пенсия", "Пенсия и пособия", "", true},
		{"здоровье", "Здоровье", "Стоматолог", true},
		{"аптека", "Здоровье", "Стоматолог", false},
		{"жилье", "Сдача жилья", "", false},
		{"врач", "Здоровье", "Стоматолог", true},
		{"врачи и аптеки", "Здоровье", "Аптека", true},
		{"врачи и аптеки", "Здоровье", "Массаж", false},
		{"стоматолог", "Здоровье", "Окулист", false}, // no word finds more than it says
		{"обувь", "Одежда", "Куртка", false},
		{"парикмахерская", "Красота и уход", "Крем", false},
		{"поезд", "Путешествия", "Отель", false},
		{"поездка", "Путешествия", "Отель", true},
		{"продуктов", "Продукты", "", true}, // in any case
		{"подписок", "Подписки", "", true},
		{"подарков", "Подарки", "", true},
		{"аптекам", "Здоровье", "Аптека", true},
		{"страховка 2026", "Страховка", "ОСАГО 2025", true},
		{"страховка 2025", "Страховка", "ОСАГО 2025", false}, // that year is not when it was paid
		{"осаго 2025", "Страховка", "ОСАГО 2025", true},      // but its text is found as ever
		{"супермаркет", "Продукты", "Рынок", true},
		{"кофейня", "Продукты", "Кофейня у дома", true},
		{"спорт", "Транспорт", "", false}, // letters inside another word
		{"спорт", "Прочее", "Спортзал", true},
		{"спорта", "Прочее", "Зал спорта", true},
		{"tax", "Прочее", "Taxi", false},
		{"дом и быт", "Дом и быт", "", true},
		{"дом и быт", "Коммуналка", "Мосэнергосбыт", false},
		{"дом и быт", "Дети", "Дом игрушек", false},
		{"сдача жилья 2026", "Сдача жилья", "", true},
		{"за ноябрь и дек", "Транспорт", "Яндекс", true},
		{"1 декабря дек", "Транспорт", "Яндекс", false}, // what is left of the days is not looked for by its letters
		{"1 декабря 1500", "Продукты", "MAKRO 1500", false},
		{"порт", "Транспорт", "", true}, // a word of no topic is found anywhere, as ever
		{"расходы за дек", "Транспорт", "Яндекс", true},
		{"расходы за апр", "Заправка", "", false}, // days go by the date, not by the text
		{"за 2025", "Налоги", "Налог за 2025 год", false},
		{"1 декабря", "Подарки", "Ко дню 21 декабря", true},
		{"1 ноября", "Подарки", "Ко дню 21 ноября", false},
	} {
		e := ledger.Entry{Kind: ledger.Expense, Date: "2026-12-01", Category: c.category, Note: c.note, Amount: 100, Currency: "RUB"}
		q := parseQuery(c.q, presets)
		if got, _ := q.matches(newCandidate(e, ledger.Worth{Money: ledger.Money{Main: 1}, Guess: 1})); got != c.want {
			t.Errorf("%q over %s, %q: %t", c.q, c.category, c.note, got)
		}
	}

	// Each preset has words, in both languages, that are its own.
	for _, presets := range [][]string{expenseCategories, incomeCategories} {
		said := map[string]string{}
		for _, c := range presets {
			var letters string
			for i, topic := range topics {
				if topic.home != c {
					continue
				}
				letters += topic.words
				for _, w := range topicStems[i] {
					if in := said[w]; in != "" && in != topic.words {
						t.Errorf("%q stands under both %q and %q", w, in, topic.words)
					}
					said[w] = topic.words
				}
			}
			latin := strings.ContainsFunc(letters, func(r rune) bool { return r >= 'a' && r <= 'z' })
			cyrillic := strings.ContainsFunc(letters, func(r rune) bool { return r >= 'а' && r <= 'я' })
			if c != other && !(latin && cyrillic) {
				t.Errorf("%s has the words %q, want some in both languages", c, letters)
			}
		}
	}
	for _, topic := range topics {
		if !slices.Contains(expenseCategories, topic.home) && !slices.Contains(incomeCategories, topic.home) {
			t.Errorf("a topic is at home in %q, no preset", topic.home)
		}
	}
	if len(topics) > 64 {
		t.Errorf("%d topics do not fit a topicSet", len(topics))
	}
}

// TestShopHome: a chain goes home from any bank's note, and nothing is guessed where one name sells several things.
func TestShopHome(t *testing.T) {
	for note, want := range map[string]string{
		"Payment: Paid for Ref X0001 บริษัท ซีพี แอ็กซ์ตร้า จำกัด (มหาชน) (A/C Name: CP AXTRA)": "Продукты",
		"Payment: Paid for Ref X0002 CP AXTRA PUBLIC COMPANY LIMITED":                           "Продукты",
		"Payment: Paid for Ref X0003 TrueMove H Prepaid":                                        "Связь",
		"Payment: Paid for Ref X0004 MCD-00001BANGKOK (A/C Name: MC THAI)":                      "Кафе и рестораны",
		"Payment: Paid for Ref X0005 BANGCHAK-SOMCHAI (A/C Name: SOMCHAI)":                      "Заправка",
		"fkr.example,UL LESNAYA, 1, SANKT-PETERBU, RU: Покупка товара 01.12.2026":               "Коммуналка",
		"Автомобиль: LUKOIL AZS 77. Операция по карте ****0002":                                 "Заправка",
		"Payment: Paid for Ref X0006 SOMCHAI SHOP":                                              "",
		"PMT FOR GOODS: GRAB":               "Прочее", // a ride or a dinner
		"PMT FOR GOODS: GRAB 0042":          "Прочее",
		"PMT FOR GOODS: YANDEX*4121*GO":     "Такси",
		"PMT FOR GOODS: YANDEX*4121*EDA":    "Доставка еды",
		"PMT FOR GOODS: GRAB FOOD":          "Доставка еды",
		"PMT FOR GOODS: KFC DELIVERY":       "Доставка еды",
		"PMT FOR GOODS: MAKRO DELIVERY":     "Продукты",
		"PMT FOR GOODS: SOMCHAI DELIVERY":   "",
		"PMT FOR GOODS: DNS-SHOP.RU":        "Техника",
		"PMT FOR GOODS: M.VIDEO":            "Техника",
		"PMT FOR GOODS: LEROY MERLIN":       "Ремонт",
		"PMT FOR GOODS: PTT":                "Заправка",
		"PMT FOR GOODS: PTT 7-ELEVEN":       "",
		"PMT FOR GOODS: LOTUS'S CHIANG MAI": "Продукты",
		"PMT FOR GOODS: CAFE AMAZON":        "Кафе и рестораны",
		// a chain's name in another's, or that of a hotel, a mall or a stop
		"PMT FOR GOODS: CAFE AMAZON PTT CHIANG MAI": "",
		"PMT FOR GOODS: INTHANIN COFFEE BANGCHAK":   "",
		"PMT FOR GOODS: LOTUS SPA":                  "",
		"PMT FOR GOODS: SEA SHELL RESORT":           "",
		"PMT FOR GOODS: WATSONS BTS SIAM":           "",
		"PMT FOR GOODS: MTS BANK":                   "",
		"PMT FOR GOODS: ZARA HOME":                  "",
		"PMT FOR GOODS: ELDORADO HOTEL":             "",
		"ПЕТРОВ ПЁТР ПЕТРОВИЧ: Переводы через СБП.": "",
		"Супермаркеты: MAGNIT KOSMETIK. Операция по карте ****0002":                 "",
		"Супермаркеты: MAGNIT APTEKA. Операция по карте ****0002":                   "",
		"APTEKA,TK LENTA, UL LESNAYA, SANKT-PETERBU, RU: Покупка товара 01.12.2026": "",
		"KAFE OSTROVOK,UL LESNAYA, SANKT-PETERBU, RU: Покупка товара 01.12.2026":    "",
	} {
		if got := shopHome(ledger.Entry{Kind: ledger.Expense, Note: note}); got != want {
			t.Errorf("%q is at home in %q, want %q", note, got, want)
		}
		if got := shopHome(ledger.Entry{Kind: ledger.Income, Note: note}); got != "" {
			t.Errorf("money back from %q went to %q", note, got)
		}
	}
}

func TestRises(t *testing.T) {
	// paid makes a payment a month up to December 2026, the last amount in December; 0 skips a month.
	paid := func(note string, amounts ...int64) (es []ledger.Entry) {
		for i, a := range amounts {
			if a != 0 {
				month := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local).AddDate(0, i+1-len(amounts), 0)
				es = append(es, ledger.Entry{Kind: ledger.Expense, Date: month.Format(time.DateOnly), Category: "Подписки", Note: note, Amount: a, Currency: "RUB"})
			}
		}
		return es
	}
	for name, c := range map[string]struct {
		es   []ledger.Entry
		want []rise
	}{
		"up":               {paid("Кино", 299, 299, 299, 399, 399), []rise{{"Подписки", "Кино", "RUB", 299, 399, "2026-11"}}},
		"not paid yet":     {paid("Кино", 299, 299, 299, 399, 0), []rise{{"Подписки", "Кино", "RUB", 299, 399, "2026-11"}}},
		"stopped":          {paid("Кино", 299, 299, 299, 399, 0, 0), nil},
		"down":             {paid("Кино", 399, 399, 399, 299), nil},
		"the same":         {paid("Кино", 299, 299, 299, 299), nil},
		"never the same":   {paid("Вода", 310, 295, 330, 350), nil},
		"in steps":         {paid("Кино", 299, 299, 299, 299, 349, 399), []rise{{"Подписки", "Кино", "RUB", 299, 399, "2026-11"}}},
		"long ago":         {paid("Кино", 299, 299, 299, 399, 399, 399, 399), []rise{{"Подписки", "Кино", "RUB", 299, 399, "2026-09"}}},
		"up, down":         {paid("Кино", 299, 299, 299, 450, 399), nil},
		"too short":        {paid("Кино", 299, 299, 399), nil},
		"twice in a month": {append(paid("Кино", 299, 299, 299, 399), paid("Кино", 100)...), nil},
		"the dearest rise first": {append(paid("Кино", 100, 100, 100, 110), paid("Музыка", 100, 100, 100, 150)...),
			[]rise{{"Подписки", "Музыка", "RUB", 100, 150, "2026-12"}, {"Подписки", "Кино", "RUB", 100, 110, "2026-12"}}},
	} {
		if got := rises(c.es, time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestDaysName(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "ru"
	for days, want := range map[string]string{
		"2025-01-01 2025-12-31": "2025",
		"2025-10-01 2025-10-31": "окт 2025",
		"2025-01-01 2025-08-31": "янв – авг 2025",
		"2025-02-01 2026-01-31": "фев 2025 – янв 2026",
		"2025-10-03 2025-10-12": "3–12 окт 2025",
		"2025-10-03 2025-10-03": "3 окт 2025",
		"2025-10-28 2025-11-02": "28 окт – 2 ноя 2025",
		"2025-12-28 2026-01-08": "28 дек 2025 – 8 янв 2026",
	} {
		from, _ := time.Parse(time.DateOnly, days[:10])
		to, _ := time.Parse(time.DateOnly, days[11:])
		if got := daysName(from, to); got != want {
			t.Errorf("%s is %q, want %q", days, got, want)
		}
	}
}
