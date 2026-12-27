package samples

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

// KBankLocked is a KBank statement of MR. JOHN DOE encrypted with AES-256 (revision 6, as current PDF writers do),
// password "secret". Made outside the repo with recursiveai.org/go/onepdf, a second implementation, so a test of it
// is not gopdf reading itself.
//
//go:embed kbank-secret.pdf
var KBankLocked []byte

const (
	papaRU = "Петров Пётр Петрович"
	mamaRU = "Петрова Мария Ивановна"
)

// Family is one December of a family's statements, by file name. Papa banks with Sber, VTB, Halva and KBank, Mama with
// Bank Saint Petersburg and Bangkok Bank. Of their 48 transactions 8 are the two sides of 4 payments within the family:
// Mama's Bangkok Bank to Papa's KBank, Mama's BSPB to Papa's Sber, Papa's Sber to his VTB, his VTB to his Halva.
func Family() map[string][][]Text {
	return map[string][][]Text{
		"family/papa/kbank-2026-12.pdf": KBank(Statement{Holder: "MR. PYOTR PETROV", Account: "145-3-12345-0", Opening: 1248050, PerPage: 9, Txs: []Tx{
			{Date: "2026-12-01", Time: "10:12", Desc: []string{"Transfer Deposit"}, Channel: "Other Bank", Amount: 500000, Details: []string{"From BBL X5678 MRS. MARIA P+"}},
			{Date: "2026-12-02", Time: "08:41", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -38900, Details: []string{"Ref Code EDC12011 7-ELEVEN"}},
			{Date: "2026-12-03", Time: "19:05", Desc: []string{"Payment"}, Channel: "K PLUS", Amount: -125050, Details: []string{"Paid for Ref X0021 Provincial", "Electricity Authority"}},
			{Date: "2026-12-05", Time: "12:30", Desc: []string{"Transfer Withdrawal"}, Channel: "K PLUS", Amount: -65000, Details: []string{"To PromptPay X4321 SOMCHAI J+"}},
			{Date: "2026-12-07", Time: "17:48", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -214575, Details: []string{"Ref Code EDC64470 TOPS MARKET"}},
			{Date: "2026-12-10", Time: "09:00", Desc: []string{"Transfer Deposit"}, Channel: "Other Bank", Amount: 3500000, Details: []string{"From SCB X9012 ACME TRADING CO.,+"}},
			{Date: "2026-12-10", Time: "09:15", Desc: []string{"Payment"}, Channel: "K PLUS", Amount: -1800000, Details: []string{"Paid for Ref X0016 Rent Co.,", "LTD."}},
			{Date: "2026-12-12", Time: "21:10", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -54000, Details: []string{"Ref Code EDC64492 GRAB"}},
			{Date: "2026-12-13", Time: "11:02", Desc: []string{"Cash Withdrawal"}, Channel: "ATM", Amount: -300000, Details: []string{"ATM KBANK CHIANG MAI 3"}},
			{Date: "2026-12-14", Time: "13:37", Desc: []string{"Transfer Withdrawal"}, Channel: "K PLUS", Amount: -120000, Details: []string{"To X7788 MR. KITTI S+"}},
			{Date: "2026-12-15", Time: "18:20", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -89900, Details: []string{"Ref Code EDC64511 MAKRO"}},
			{Date: "2026-12-16", Time: "07:55", Desc: []string{"Payment"}, Channel: "K PLUS", Amount: -59900, Details: []string{"Paid for Ref X0042 AIS Fibre"}},
		}}),
		"family/mama/bangkokbank-2026-12.pdf": BangkokBank(Statement{Holder: "MRS. MARIA PETROVA", Account: "777-0-12567-8", Opening: 4825000, PerPage: 8, Txs: []Tx{
			{Date: "2026-12-01", Desc: []string{"TRF TO OTH BK"}, Details: []string{"mPhone"}, Amount: -500000},
			{Date: "2026-12-02", Desc: []string{"PMT. PROMPTPAY"}, Details: []string{"mPhone"}, Amount: -12000},
			{Date: "2026-12-03", Desc: []string{"PMT FOR GOODS"}, Details: []string{"BIG C CHIANG MAI"}, Amount: -184500},
			{Date: "2026-12-05", Desc: []string{"TRF FROM OTH BK"}, Details: []string{"mPhone"}, Amount: 1200000},
			{Date: "2026-12-06", Desc: []string{"CASH W/D ATM"}, Details: []string{"ATM CHIANG MAI 2"}, Amount: -200000},
			{Date: "2026-12-08", Desc: []string{"BILL PAYMENT"}, Details: []string{"TRUE MOVE H"}, Amount: -89900},
			{Date: "2026-12-10", Desc: []string{"PMT FOR GOODS"}, Details: []string{"MAKRO"}, Amount: -342050},
			{Date: "2026-12-12", Desc: []string{"INTEREST"}, Details: []string{"-"}, Amount: 1235},
			{Date: "2026-12-15", Desc: []string{"PMT. PROMPTPAY"}, Details: []string{"mPhone"}, Amount: -26000},
			{Date: "2026-12-16", Desc: []string{"PMT FOR GOODS"}, Details: []string{"VILLA MARKET"}, Amount: -71025},
		}}),
		"family/mama/bspb-2026-12.pdf": BSPB(Statement{Holder: mamaRU, Account: "40817 810 0 0000 0000001", From: "2026-12-01", To: "2026-12-17", Opening: 2000000, Txs: []Tx{
			{Date: "2026-12-01", Amount: 9500000, Desc: []string{`ООО "РОГА И КОПЫТА"`}, Details: []string{"ЗАРАБОТНАЯ ПЛАТА ЗА НОЯБРЬ", "2026 Г."}},
			{Date: "2026-12-02", Amount: -234560, Desc: []string{"PYATEROCHKA 1234", "Sankt-Peterbu, RU"}, Details: []string{"Покупка товара 01.12.2026", "12:40 карта *1234"}},
			{Date: "2026-12-03", Amount: -1500000, Desc: []string{papaRU, "40817810900000000001"}, Details: []string{"Перевод денежных средств", ". Интернет-банк"}},
			{Date: "2026-12-05", Amount: -65000, Desc: []string{`ПАО "БАНК "САНКТ-ПЕТЕРБУРГ"`, "47422810000000000001"}, Details: []string{`Оплата за телефон в "MTS SPb"`, "НДС не облагается."}},
			{Date: "2026-12-08", Amount: -689045, Desc: []string{"ЖКС № 2 ВЫБОРГСКОГО", "40702810000000000123"}, Details: []string{"Оплата ЖКУ за ноябрь 2026"}},
			{Date: "2026-12-10", Amount: -112000, Desc: []string{"APTEKA OZERKI", "Sankt-Peterbu, RU"}, Details: []string{"Покупка товара 09.12.2026", "19:05 карта *1234"}},
			{Date: "2026-12-12", Amount: -187000, Desc: []string{"YANDEX.EDA", "Moscow, RU"}, Details: []string{"Покупка товара 11.12.2026", "20:31 карта *1234"}},
			{Date: "2026-12-15", Amount: 31218, Desc: []string{`ПАО "БАНК "САНКТ-ПЕТЕРБУРГ"`}, Details: []string{"Капитализация процентов"}},
		}}),
		"family/papa/sber-2026-12.pdf": Sber(Statement{Holder: papaRU, Account: "40817 810 9 0000 0000001", From: "2026-12-01", To: "2026-12-17", Opening: 512340, Txs: []Tx{
			{Date: "2026-12-01", Time: "09:12", Category: "Прочие операции", Amount: 54320, Desc: []string{"Кэшбэк по программе СберСпасибо.", "Операция по счету ****0001"}},
			{Date: "2026-12-03", Time: "14:05", Category: "Перевод СБП", Amount: 1500000, Desc: []string{"Перевод от М. Марии Ивановны П.", "Операция по счету ****0001"}},
			{Date: "2026-12-05", Time: "08:47", Category: "Автомобиль", Amount: -345000, Desc: []string{"LUKOIL AZS 77. Операция по карте ****0002"}},
			{Date: "2026-12-08", Time: "10:00", Category: "Связь", Amount: -89000, Desc: []string{"MTS. Операция по карте ****0002"}},
			{Date: "2026-12-10", Time: "18:22", Category: "Транспорт", Amount: -250000, Desc: []string{"TROIKA. Операция по карте ****0002"}},
			{Date: "2026-12-12", Time: "11:20", Category: "Перевод СБП", Amount: -1000000, Desc: []string{"Перевод в VTB. Операция по счету ****0001"}},
			{Date: "2026-12-14", Time: "13:40", Category: "Рестораны и кафе", Amount: -185000, Desc: []string{"SHOKOLADNITSA. Операция по карте ****0002"}},
			{Date: "2026-12-15", Time: "19:11", Category: "Супермаркеты", Amount: -321490, Desc: []string{"PEREKRESTOK. Операция по карте ****0002"}},
			{Date: "2026-12-16", Time: "10:15", Category: "Прочие операции", Amount: 8500000, Desc: []string{"Зарплата от ООО Ромашка. Операция по счету", "****0001"}},
		}}),
		"family/papa/vtb-2026-12.pdf": VTB(Statement{Holder: papaRU, Account: "40817810000000000002", Opening: 500000, Txs: []Tx{
			{Date: "2026-12-12", Amount: 1000000, Desc: []string{"ПЕТРОВ ПЁТР", "ПЕТРОВИЧ"}, Details: []string{"Переводы через СБП."}},
			{Date: "2026-12-12", Amount: -124530, Details: []string{"Оплата товаров и услуг.", "VKUSVILL 1234.", "РОССИЯ. Moskva.", "991000000002."}},
			{Date: "2026-12-14", Amount: -56000, Details: []string{"Оплата товаров и услуг.", "YANDEX*GO.", "РОССИЯ. Moskva.", "991000000003."}},
			{Date: "2026-12-15", Amount: -300000, Desc: []string{"ПЕТРОВ ПЁТР", "ПЕТРОВИЧ"}, Details: []string{"Переводы через СБП."}},
			{Date: "2026-12-16", Amount: -219900, Details: []string{"Оплата товаров и услуг.", "OZON.RU.", "РОССИЯ. Moskva.", "991000000004."}},
		}}),
		"family/papa/halva-2026-12.pdf": Halva(Statement{Holder: papaRU, Account: "40817810000000000003", To: "2026-12-17", Opening: 125040, Txs: []Tx{
			{Date: "2026-12-15", Time: "11:33", Amount: 300000, Desc: []string{"Поступление", "перевода СБП от", "Пётр Петрович П,", "БАНК ВТБ (ПАО)"}},
			{Date: "2026-12-15", Time: "12:02", Amount: -189900, Desc: []string{"Покупка", "(WILDBERRIES)"}},
			{Date: "2026-12-16", Time: "09:40", Amount: -56000, Desc: []string{"Оплата услуг", "(МОСЭНЕРГОСБЫТ)"}},
			{Date: "2026-12-17", Time: "20:15", Amount: -32050, Desc: []string{"Покупка", "(APTEKA 36,6)"}},
		}}),
	}
}

// csvFiles are Greedster's own CSV in the shapes people bring it: as exported in either language, and as a
// spreadsheet re-saves it.
var csvFiles = map[string]string{
	"csv/greedster-ru.csv": "\ufeffДата;Тип;Категория;Сумма;Валюта;Заметка;Автор;ID\n" +
		"2026-11-01;Доход;Зарплата;95000,00;RUB;Аванс + остаток;Мама;KQKQFGUWY3C4JNJ4F4BH6JNF3E\n" +
		"2026-11-02;Расход;Продукты;3456,70;RUB;Пятёрочка;Мама;YCPFQGF2JTSIASOBDPW6FAHXBU\n" +
		"2026-11-02;Расход;Кафе и рестораны;1850,00;RUB;\"Шоколадница; на двоих\";Папа;YO4PE2RUG2DKFOBBKUF6MWATYQ\n" +
		"2026-11-05;Расход;Жильё;18000,00;THB;Аренда кондо, ноябрь;Папа;ZW2WR7X6COU5OTQUADXRROGWFQ\n" +
		"2026-11-06;Расход;Коммуналка;1250,50;THB;PEA электричество;Папа;42YMVDRI66HXJ4OVTSXQ2XEQ4U\n" +
		"2026-11-08;Расход;Транспорт;540,00;THB;Grab;Мама;JHCIUFW27OVT7DXC7L4YJEXVQU\n" +
		"2026-11-10;Доход;Фриланс;1200,00;USD;Заказ на Upwork;Папа;GBNSORIXXDLWLO7VSRZ6MMUVXE\n" +
		"2026-11-12;Расход;Связь;599,00;THB;AIS Fibre;;QXFXV77BIBT6CSA5T7BLBCHBNY\n" +
		"2026-11-14;Расход;Здоровье;1120,00;RUB;Аптека Озерки;Мама;QX5WI6T4V65C7ATKCEYJWJ6G4M\n" +
		"2026-11-15;Расход;Кот;890,00;THB;Корм Royal Canin;Мама;CKXFCSSRXZPDLJFJKMLIHH7IJU\n" +
		"2026-11-18;Расход;Подписки;299,00;RUB;'=Яндекс Плюс;Папа;XKTZUAB2JRDKSDGC2USQU54ONQ\n" +
		"2026-11-20;Расход;Путешествия;12500,00;THB;Билеты на Самуи;Папа;EBEE75FCZ2KY4VQSTTGP5WIVDQ\n" +
		"2026-11-25;Доход;Проценты;312,18;RUB;Капитализация;Мама;H5NYQFCYTN3B33QHLZIM6M7QAA\n" +
		"2026-11-28;Расход;Продукты;2145,75;THB;TOPS Market;Мама;RTEM7BWMCQMCQLRRFX3DOPG2TQ\n",
	"csv/greedster-en.csv": "\ufeffDate,Type,Category,Amount,Currency,Note,Author,ID\n" +
		"2026-10-01,Income,Salary,35000.00,THB,ACME Trading,Papa,I4UYNHNGO6GXJXRKCPQ72ZYHAM\n" +
		"2026-10-02,Expense,Groceries,1845.00,THB,Big C,Mama,Z7W6E6NZ7ZBTC6FX3GBN5W4LCU\n" +
		"2026-10-03,Expense,Eating out,420.00,THB,\"Som tam, mango sticky rice\",Mama,ZOZDTWMW7S65X6XHTW7DGFR2U4\n" +
		"2026-10-05,Expense,Housing,18000.00,THB,Condo rent,Papa,VOB5ANB7GIV4OPXE5KGXSNY7BM\n" +
		"2026-10-07,Expense,Transport,1500.00,PHP,Manila taxi,Papa,ML7PLGG3HQHRV57BU52JU7ZJII\n" +
		"2026-10-09,Expense,Entertainment,45.90,EUR,Concert tickets,Mama,E2EDZMFP4QIMCPNCY4ZJY7NUVY\n" +
		"2026-10-12,Income,Freelance,800.00,USD,Upwork,Papa,YTF73EV2CMP57QQMQFPU32UKVE\n" +
		"2026-10-15,Expense,Health,2300.00,CZK,Dentist in Prague,Mama,S2JZ4H2DDGHV3KZD7TGLK47JWU\n" +
		"2026-10-20,Expense,Other,99.00,THB,Laundry,,PUKDBTJNQ3HBWRBPATG4NWSWZQ\n",
	// Excel under a Russian locale: day-first dates, cells empty at a row's end dropped, a blank row.
	"csv/excel-ru-resaved.csv": "Дата;Тип;Категория;Сумма;Валюта;Заметка\n" +
		"03.09.2026;Расход;Продукты;1 234,56;RUB;Магнит\n" +
		"4.9.26;Расход;Одежда;4999;RUB\n" +
		";;;;;\n" +
		"15.09.2026;Доход;Подарки;5000;RUB;От бабушки\n",
	// Excel under an English locale: month-first dates.
	"csv/excel-en-resaved.csv": "Date,Type,Category,Amount,Currency,Note\n" +
		"9/3/2026,Expense,Groceries,560.00,THB,Villa Market\n" +
		"9/14/26,Income,Gifts,1000,THB,Birthday\n",
	// Every row wrong its own way: nothing loads and the error names the rows.
	"bad/broken.csv": "Дата;Тип;Категория;Сумма;Валюта;Заметка\n" +
		"32.13.2026;Расход;Продукты;100;RUB;плохая дата\n" +
		"2026-11-01;Покупка;Продукты;100;RUB;плохой тип\n" +
		"2026-11-01;Расход;;100;RUB;нет категории\n" +
		"2026-11-01;Расход;Продукты;-100;RUB;минус\n" +
		"2026-11-01;Расход;Продукты;100;KZT;нет такой валюты\n",
	// A bank's own export: not Greedster's columns.
	"bad/bank-own-export.csv": "Дата операции;Дата платежа;Номер карты;Статус;Сумма операции;Валюта операции;Категория;Описание\n" +
		"16.12.2026 10:15:00;16.12.2026;*0002;OK;-1450,00;RUB;Супермаркеты;MAGNIT MM\n",
}

// Year is a family's twelve months up to end, as Greedster's Russian CSV: salaries, rent and bills every month,
// groceries, cafés and taxis between them, a trip abroad in the window's third month and another in its seventh,
// a bonus and gifts in December. The same end gives the same file.
func Year(end time.Time) []byte {
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC) // rows are UTC midnights, so compare with end's own day
	r := rand.New(rand.NewPCG(2026, 12))
	type row struct {
		date            time.Time
		kind, cat, note string
		amount          int64 // whole units
		cents           int64
		currency, who   string
	}
	var rows []row
	someone := func() string { return []string{"Мама", "Папа"}[r.IntN(2)] }
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	between := func(lo, hi int64) int64 { return lo + r.Int64N(hi-lo+1) }
	first := time.Date(end.Year(), end.Month()-11, 1, 0, 0, 0, 0, time.UTC)
	for m := range 12 {
		month := first.AddDate(0, m, 0)
		days := month.AddDate(0, 1, -1).Day()
		on := func(d int) time.Time { return month.AddDate(0, 0, min(d, days)-1) }
		add := func(d int, kind, cat string, amount int64, currency, note, who string) {
			rows = append(rows, row{on(d), kind, cat, note, amount, 0, currency, who})
		}
		spend := func(n int, cat, currency string, lo, hi int64, notes ...string) {
			for range n {
				rows = append(rows, row{on(1 + r.IntN(days)), "Расход", cat, pick(notes...), between(lo, hi), r.Int64N(4) * 25, currency, someone()})
			}
		}
		add(1, "Доход", "Зарплата", 35000, "THB", "ACME Trading", "Папа")
		add(5, "Доход", "Зарплата", 95000, "RUB", "ООО «Рога и копыта»", "Мама")
		add(3, "Расход", "Жильё", 18000, "THB", "Аренда кондо", "Папа")
		add(10, "Расход", "Коммуналка", between(900, 1800), "THB", "PEA электричество", "Папа")
		add(12, "Расход", "Связь", 599, "THB", "AIS Fibre", "Папа")
		add(15, "Расход", "Подписки", 299, "RUB", "Яндекс Плюс", "Мама")
		add(20, "Расход", "Питомцы", between(600, 1200), "THB", "Корм для кота", "Мама")
		add(25, "Доход", "Проценты", between(150, 400), "RUB", "Капитализация", "Мама")
		add(28, "Доход", "Кэшбэк", between(50, 300), "RUB", "СберСпасибо", "Папа")
		spend(10+r.IntN(5), "Продукты", "THB", 150, 2500, "7-Eleven", "Big C", "Makro", "Tops", "Villa Market", "Рынок")
		spend(4+r.IntN(4), "Кафе и рестораны", "THB", 120, 1500, "Som tam", "Кофе", "Суши", "Пицца", "Street food")
		spend(5+r.IntN(5), "Транспорт", "THB", 60, 450, "Grab", "Bolt", "Сонгтэо")
		spend(1+r.IntN(2), "Заправка", "THB", 800, 1500, "PTT")
		spend(1, "Дом и быт", "RUB", 500, 5000, "Ozon", "Wildberries")
		spend(r.IntN(3), "Здоровье", "THB", 300, 3000, "Аптека", "Стоматолог", "Клиника")
		spend(r.IntN(2), "Одежда", "THB", 500, 4000, "Uniqlo", "Central")
		spend(r.IntN(3), "Развлечения", "THB", 200, 1500, "Кино", "Боулинг", "Аквапарк")
		if m%3 == 2 {
			add(18, "Доход", "Фриланс", between(600, 1200), "USD", "Upwork", "Папа")
		}
		switch m {
		case 2: // Prague in the window's third month, so a file made on any day of a month still holds the trip
			add(8, "Расход", "Путешествия", 3200, "CZK", "Отель в Праге", "Мама")
			add(9, "Расход", "Путешествия", 890, "CZK", "Ужин в Праге", "Папа")
			add(7, "Расход", "Путешествия", 45, "EUR", "Ryanair", "Папа")
		case 6: // Manila in its seventh
			add(14, "Расход", "Путешествия", 4800, "PHP", "Отель в Маниле", "Папа")
			add(15, "Расход", "Путешествия", 1200, "PHP", "Такси в Маниле", "Мама")
		}
		if month.Month() == time.December {
			add(16, "Доход", "Премия", 50000, "RUB", "Годовая премия", "Мама")
			spend(3, "Подарки", "THB", 1500, 3000, "Подарок детям", "Подарок маме", "Подарок папе")
		}
	}
	rows = slices.DeleteFunc(rows, func(x row) bool { return x.date.After(end) })
	slices.SortStableFunc(rows, func(a, b row) int { return a.date.Compare(b.date) })
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.Comma = ';'
	w.Write([]string{"Дата", "Тип", "Категория", "Сумма", "Валюта", "Заметка", "Автор"})
	for _, x := range rows {
		w.Write([]string{x.date.Format(time.DateOnly), x.kind, x.cat, fmt.Sprintf("%d,%02d", x.amount, x.cents), x.currency, x.note, x.who})
	}
	w.Flush()
	return b.Bytes()
}

// Files is every sample by the path it is written to, year.csv ending on end: the family's statements, CSV files,
// a locked statement, files that must fail, and a README saying what to expect.
func Files(end time.Time) map[string][]byte {
	files := map[string][]byte{
		"README.md":                 []byte(readme),
		"kbank-password-secret.pdf": KBankLocked,
		"csv/year.csv":              Year(end),
	}
	for name, pages := range Family() {
		files[name] = PDF(pages...)
	}
	for name, s := range csvFiles {
		files[name] = []byte(s)
	}
	off := KBank(Statement{Holder: "MR. PYOTR PETROV", Account: "145-3-12345-0", Opening: 100000, Txs: []Tx{
		{Date: "2026-12-02", Time: "08:41", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -38900, Details: []string{"Ref Code EDC12011 7-ELEVEN"}},
		{Date: "2026-12-03", Time: "12:10", Desc: []string{"Debit Card Spending"}, Channel: "EDC/E-Commerce", Amount: -12000, Details: []string{"Ref Code EDC12019 GRAB"}}}})
	Retext(off, "509.00", "509.01") // the withdrawals' total, printed nowhere else
	files["bad/kbank-totals-off.pdf"] = PDF(off...)
	files["bad/unknown-bank.pdf"] = PDF([]Text{{50, 780, "Some Other Bank PLC"}, {50, 700, "01/12/2026"}, {200, 700, "Coffee"}, {400, 700, "120.00"}})
	return files
}

const readme = `# Образцы для импорта

Всё выдумано. Файлы делает ` + "`task samples`" + ` из internal/samples, поэтому править их надо там, а не здесь.
Загружать через «Загрузить из файла». Песочницу без семьи запускает ` + "`task live:samples`" + `,
а с интернетом для курсов валют ` + "`task live:samples NET=bridge`" + `.

Загружать образцы можно только в песочницу или в новую семью, к которой не подключено ни одно другое устройство.
В настоящую семью их загружать нельзя. Из выписок приложение навсегда запоминает владельцев счетов
в синхронизируемых данных, а потом прячет настоящие переводы этим людям из доходов и расходов.

## Выписки за декабрь 2026 в family/

Папа: Сбер, ВТБ, Халва, KBank. Мама: Банк «Санкт-Петербург», Bangkok Bank.
В выписках 48 операций. Восемь из них составляют две стороны четырёх переводов внутри семьи:
- 5 000 THB с Bangkok Bank мамы на KBank папы;
- 15 000 ₽ с БСПБ мамы на Сбер папы;
- 10 000 ₽ со Сбера папы на его ВТБ;
- 3 000 ₽ с ВТБ папы на его Халву.

Когда загружены обе стороны перевода на одном устройстве, его нет ни в доходах, ни в расходах.
Остаётся 40 операций. Порядок загрузки не важен. Сторону, загруженную раньше, приложение удаляет и пишет об этом в диалоге.

## CSV в csv/

- В year.csv год семьи до дня, когда сделаны образцы, примерно 40 записей в месяц в RUB, THB, USD, CZK, EUR и PHP.
  Его удобно загрузить в отдельную семью, чтобы не смешивать с выписками.
- greedster-ru.csv и greedster-en.csv выгружены так, как это делает Greedster на русском и английском.
- excel-ru-resaved.csv и excel-en-resaved.csv пересохранены так, как это делает Excel.

CSV, выгруженный из банка, не загрузится: импорт читает только колонки Greedster.

## Прочее

- kbank-password-secret.pdf защищён паролем ` + "`secret`" + `.
- Файлы в bad/ импорт должен отклонить: в выписке не сходятся итоги, банк неизвестен, в CSV строки с ошибками, CSV выгружен банком.
`
