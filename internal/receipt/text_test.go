package receipt

import (
	"strings"
	"testing"

	"greedster/internal/ledger"
)

func TestFromQR(t *testing.T) {
	for _, c := range []struct {
		name, code string
		want       ledger.Entry // zero if the code is not taken
	}{
		{"a purchase", "t=20261201T1805&s=1250.40&fn=9999000011112222&i=1234&fp=1122334455&n=1",
			ledger.Entry{Kind: ledger.Expense, Date: "2026-12-01", Amount: 125040, Currency: "RUB"}},
		{"any order, seconds, no kopecks", "n=1&fp=1&i=2&fn=3&s=80&t=20261201T180559",
			ledger.Entry{Kind: ledger.Expense, Date: "2026-12-01", Amount: 8000, Currency: "RUB"}},
		{"money back", "t=20261201T1805&s=1250.4&fn=3&i=2&fp=1&n=2",
			ledger.Entry{Kind: ledger.Income, Date: "2026-12-01", Amount: 125040, Currency: "RUB"}},
		{"the shop buys", "t=20261201T1805&s=10.00&fn=3&i=2&fp=1&n=3",
			ledger.Entry{Kind: ledger.Income, Date: "2026-12-01", Amount: 1000, Currency: "RUB"}},
		{"the shop gives it back", "t=20261201T1805&s=10.00&fn=3&i=2&fp=1&n=4",
			ledger.Entry{Kind: ledger.Expense, Date: "2026-12-01", Amount: 1000, Currency: "RUB"}},
		{"no such kind", "t=20261201T1805&s=10.00&fn=3&i=2&fp=1&n=5", ledger.Entry{}},
		{"no kind", "t=20261201T1805&s=10.00&fn=3&i=2&fp=1", ledger.Entry{}},
		{"not from a till", "t=20261201T1805&s=10.00&n=1", ledger.Entry{}},
		{"no such day", "t=20261301T1805&s=10.00&fn=3&i=2&fp=1&n=1", ledger.Entry{}},
		{"nothing paid", "t=20261201T1805&s=0.00&fn=3&i=2&fp=1&n=1", ledger.Entry{}},
		{"more than an entry holds", "t=20261201T1805&s=99999999999999999999.00&fn=3&i=2&fp=1&n=1", ledger.Entry{}},
		{"a link", "https://example.com/?t=20261201T1805&s=10.00&fn=3&i=2&fp=1&n=1", ledger.Entry{}},

		{"a bill", "ST00012|Name=ООО Ромашка|PersonalAcc=40702810000000000001|Sum=125040|Purpose=За свет",
			ledger.Entry{Kind: ledger.Expense, Amount: 125040, Currency: "RUB"}},
		{"parted by another sign", "ST00013§Sum=5§Name=ООО Ромашка", ledger.Entry{Kind: ledger.Expense, Amount: 5, Currency: "RUB"}},
		{"a bill without a sum", "ST00012|Name=ООО Ромашка|Purpose=За свет", ledger.Entry{}},
		{"a bill for nothing", "ST00012|Name=ООО Ромашка|Sum=0", ledger.Entry{}},
		{"a bill for more than an entry holds", "ST00012|Sum=99999999999999999999", ledger.Entry{}},
		{"an empty bill", "ST00012", ledger.Entry{}},
		{"another version", "ST00019|Sum=125040", ledger.Entry{}},
		{"a family code", "some words of another QR code", ledger.Entry{}},
		{"nothing", "", ledger.Entry{}},
	} {
		if got, ok := FromQR(c.code); got != c.want || ok != (c.want != ledger.Entry{}) {
			t.Errorf("%s: got %+v, %v, want %+v", c.name, got, ok, c.want)
		}
	}
}

func TestFromLines(t *testing.T) {
	const today = "2026-12-30"
	for _, c := range []struct {
		name, lines string // parted by " / "
		amount      int64  // 0 if no total is to be taken, less for goods returned
		currency    string
		date        string
	}{
		{"a Russian receipt", "ООО РОМАШКА / 28.12.26 18:05 ЧЕК 0012 / Хлеб 2 * 45.00 =90.00 / Позиций: 1 / ИТОГ =90.00 / СУММА НДС 10% =8.18 / НАЛИЧНЫМИ =100.00 / СДАЧА =10.00",
			9000, "RUB", "2026-12-28"},
		{"letters of two alphabets", "итoг ≡1 250.40 / БEЗHAЛИЧHЫMИ ≡1250.40", 125040, "RUB", ""}, // o, E, H and M are Latin
		{"the discount before the sum to pay", "ИТОГО 5 000,00 / СКИДКА 500,00 / ИТОГО К ОПЛАТЕ: 4 500,00 руб.", 450000, "RUB", ""},
		{"sums in two columns", "Цена Скидка Кол-во Итого НДС / СКИДКА: 0.00 ПОДЫТОГ: 412.35 / ОКРУГЛЕНИЕ: 0.35 ИТОГ: 412.00 / НАЛИЧНЫМИ: 412.00 ПРИНЯТО: 500.00 / ЭЛЕКТРОННЫМИ: 0.00 СДАЧА: 88.00 / В: Сумма НДС 10% 9.15 С: Сумма НДС 18% 47.30",
			41200, "RUB", ""},
		{"a discount in the left column", "СКИДКА: 12.35 ИТОГ: 400.00", 40000, "RUB", ""},
		{"a left column that is not clear", "ОКРУГЛЕНИЕ: ?.35 ИТОГ: 412.00 / ОКРУГЛЕНИЕ: 0 .35 ИТОГ 412.00 / ОКРУГЛЕНИЕ: .?? ИТОГ: 412.00 / ОКРУГЛЕНИЕ: 0 35 ИТОГ: 412.00", 41200, "RUB", ""},
		{"a subtotal in the right column, the left one not clear", "СКИДКА: 0.?0 ПОДЫТОГ: 412.35", 0, "", ""},
		{"the first letter misread", "МТОГ: 412.00 / НТОГО =412.00", 41200, "RUB", ""},
		{"a subtotal like a left column", "SUB?.7 TOTAL 45.00", 0, "", ""},
		{"a subtotal in the right column", "СКИДКА: 0.00 ПОДЫТОГ: 412.35", 0, "", ""},
		{"a dash for the sign =", "ИТОГ -412.00 / СУММА БЕЗ НДС =412.00", 41200, "RUB", ""},
		{"a sharp for the sign ≡", "ИТОГ #412.00", 41200, "RUB", ""},
		{"a minus where no tills print =", "TOTAL -45.00", 0, "", ""},
		{"goods returned", "ВОЗВРАТ ПРИХОДА / ИТОГ ≡550.00 / СНО: УСН доход-расход", -55000, "RUB", ""},
		{"a card receipt", "Сумма (Руб): 1480.00 / Комиссия за операцию 0 Руб.", 148000, "RUB", ""},
		{"another sum", "Сумма за доставку 90.00", 0, "", ""},
		{"only the tax is in sight", "СУММА НДС 20% =246.67 / НДС =246.67", 0, "", ""},
		{"only the cash is in sight", "ВСЕГО ПОЛУЧЕНО НАЛИЧНЫМИ 5000.00 / СДАЧА 520.00", 0, "", ""},
		{"the point is lost", "ИТОГ =148000", 0, "", ""},
		{"a digit is not clear", "ИТОГ =1?80.00", 0, "", ""},
		{"a letter read for a digit", "ИТОГ =S8.00", 0, "", ""},
		{"a digit is not printed", "TOTAL 5 ,000", 0, "", ""},
		{"nothing to pay", "ИТОГ =0.00", 0, "", ""},

		{"a Thai receipt", "ร้านตัวอย่าง / 30/12/2569 12:08 / 1 ข้าวผัด 1,300.00 / รวม 1,300.00 / ส่วนลด 38.00 / ยอดสุทธิ 2 ชิ้น 1,262.00 / เงินสด 2,000.00 / เงินทอน 738.00",
			126200, "THB", "2026-12-30"},
		{"signs of Thai letters misread", "รวมจ่านวนเงินทังหมด 1,245.00 บาท", 124500, "THB", ""},
		{"the least of the Thai words", "กาแฟ 57.00 / รวม 57.00", 5700, "THB", ""},
		{"the head of a Thai table", "รายการ จำนวน ราคา รวม / 1 กาแฟ 57.00", 0, "", ""},
		{"English words of a Thai shop", "ร้านตัวอย่าง / Coffee 57.00 / Total 57.00", 5700, "THB", ""},

		{"a card receipt of a Thai bank", "TRACE:200345 / DATE/TIME:28, Dec,26 16:26:42 / REF#2: 4600-1800 / SAMT THB 45.00 / ***NO REFUND***", 4500, "THB", "2026-12-28"},
		{"its amount in two pieces", "F AMT / THB 45. 00 / SN:V1E0600000", 4500, "THB", ""},
		{"the head of an English table", "QTY PRICE AMOUNT / 1 Coffee 45.00", 0, "", ""},
		{"an amount of the tax", "VAT AMT 3.15", 0, "", ""},
		{"a tip", "TIP AMT 5.00", 0, "", ""},
		{"an English receipt", "Date 2026-12-19 / Sub Total 63,636 / PB1 (10%) 6,364 / Total 70,000 / Cash 100,000 / Change 30,000", 7000000, "", "2026-12-19"},
		{"points between thousands", "SUBTOTAL 60.000 / TOTAL (Qty 2.00 60.000", 6000000, "", ""},
		{"the currency close to the sum", "TOTAL $45.00 / AMOUNT DUE: 45.00EUR", 4500, "", ""},
		{"a misread 8 of a Russian receipt", "ИТОГ =$45.00", 0, "", ""},
		{"thousands and cents", "TOTAL 1,245.00", 124500, "", ""},
		{"no signs in the number", "Total 156000", 15600000, "", ""},
		{"no cents where others have them", "Coffee 45.00 / Total 4500", 0, "", ""},
		{"the grand total", "Total 45.00 / Service 5.00 / GRANDTOTAL: 50.00", 5000, "", ""},
		{"the number on the next line", "Total: / Rp 17.500 / Cash: / 20.000", 1750000, "", ""},
		{"another line next", "Total: / Cash 20.000", 0, "", ""},
		{"how many things", "TOTAL ITEM 3 / TOTAL QTY 2.00 / TOTAL DISC 5.00", 0, "", ""},
		{"a subtotal cut off", "?ubtotal 45.00", 0, "", ""},
		{"a subtotal misread", "SUE TOTAL 45.00", 0, "", ""},
		{"totals that differ", "TOTAL 45.00 / TOTAL 50.00", 0, "", ""},
		{"a total twice", "TOTAL 45.00 / TOTAL 45.00", 4500, "", ""},
		{"a zero lost where others have thousands", "Coffee 15.500 / TOTAL 15.50", 0, "", ""},
		{"something unclear after the number", "TOTAL 45.00?", 0, "", ""},
		{"the word without a number first", "TOTAL / Coffee 45.00 / TOTAL 45.00", 4500, "", ""},
		{"digits for letters", "T0TA1 45.00", 4500, "", ""},
		{"things or thousands", "TOTAL 2 600.00", 0, "", ""},
		{"wide digits apart", "TOTAL 2 6,000", 0, "", ""},
		{"named roubles", "TOTAL 45.00 RUB", 4500, "RUB", ""},
		{"letters misread and lost", "Tatal 45.00 / GRAND TOTA 45.00", 4500, "", ""},
		{"a word like it", "TATAKAN 502100007", 0, "", ""},
		{"the cash given is misread", "TOTAL CSH 50.00", 0, "", ""},
		{"no total", "Coffee 45.00 / Thank you", 0, "", ""},
		{"nothing", "", 0, "", ""},

		{"a date to come", "31.12.2026 / ИТОГ 90.00", 9000, "RUB", ""},
		{"today, in two digits of the Thai year", "30/12/69 / ИТОГ 90.00", 9000, "RUB", "2026-12-30"},
		{"three months ago", "30.09.2026 / ИТОГ 90.00", 9000, "RUB", "2026-09-30"},
		{"a day more", "29.09.2026 / ИТОГ 90.00", 9000, "RUB", ""},
		{"beside the date of a law", "28.12.2026 / Постановление N 1 от 31.12.2020 / ИТОГ 90.00", 9000, "RUB", "2026-12-28"},
		{"either of two dates", "28.12.2026 / Акция с 01.12.2026 / ИТОГ 90.00", 9000, "RUB", ""},
		{"a month in letters, its day not clear", "?8 Dec 2026 / ИТОГ 90.00", 9000, "RUB", ""},
		{"no such day", "31.11.2026 / ИТОГ 90.00", 9000, "RUB", ""},
		{"a day cut off", "?8.12.2026 18:30 / ИТОГ 90.00", 9000, "RUB", ""},
		{"a year cut off", "?2026-12-08 / 28.12.26? / ИТОГ 90.00", 9000, "RUB", ""},
		{"a day of one digit, maybe the last of two", "8.12.2026 / ИТОГ 90.00", 9000, "RUB", ""},
	} {
		var want ledger.Entry
		if c.amount != 0 {
			want = ledger.Entry{Kind: ledger.Expense, Date: c.date, Amount: c.amount, Currency: c.currency}
		}
		if c.amount < 0 { // the shop gave it back
			want.Kind, want.Amount = ledger.Income, -c.amount
		}
		if got, ok := fromLines(strings.Split(c.lines, " / "), today); got != want || ok != (c.amount != 0) {
			t.Errorf("%s: got %+v, %v, want %+v", c.name, got, ok, want)
		}
	}
}
