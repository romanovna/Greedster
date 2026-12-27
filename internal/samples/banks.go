package samples

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Tx is one transaction as a statement prints it. Banks print different columns; each field says which banks use it.
type Tx struct {
	Date     string   // "2006-01-02"
	Booked   string   // VTB: the processing date printed after the operation date; "" prints Date
	Time     string   // KBank, Sber, Halva
	Amount   int64    // minor units: positive in, negative out
	Category string   // Sber, on the transaction's line
	Channel  string   // KBank
	Desc     []string // the description column, a line each; VTB: the other side's name, around the date line
	Details  []string // the second text column: KBank details, Bangkok Bank "Via", BSPB operation, VTB the bank's text
}

// Statement is one account's statement for a period, its totals and balances worked out from its transactions.
type Statement struct {
	Holder, Account string
	From, To        string // the period, "2006-01-02"
	Opening         int64  // the balance before the first transaction
	PerPage         int    // KBank and Bangkok Bank: transactions per page; 0 fills each page
	Txs             []Tx   // oldest first
}

func (s Statement) totals() (in, out int64, nIn, nOut int) {
	for _, t := range s.Txs {
		if t.Amount < 0 {
			out -= t.Amount
			nOut++
		} else {
			in += t.Amount
			nIn++
		}
	}
	return in, out, nIn, nOut
}

// page collects one page's text; empty strings are left out, as a report engine prints no empty cell.
type page []Text

func (p *page) put(x, y float64, s string) {
	if s != "" {
		*p = append(*p, Text{x, y, s})
	}
}

// KBank prints its totals atop page 1, a Beginning Balance line atop every page, the time beside the date,
// details wrapping onto the lines below, and its form code upright in the left margin, across the table's lines.
func KBank(s Statement) [][]Text {
	in, out, nIn, nOut := s.totals()
	var bodies []page
	var p page
	y, count, bal := 0.0, 0, s.Opening
	for i, t := range s.Txs {
		lines := max(len(t.Details), 1)
		if i == 0 || s.PerPage > 0 && count == s.PerPage || y-12-11*float64(lines-1) < 110 {
			if i > 0 {
				bodies = append(bodies, p)
			}
			p, y, count = nil, 641, 0
			p.put(68, y, day(t.Date, "02-01-06"))
			p.put(123, y, "Beginning Balance")
			b := en(bal)
			p.put(rx(330, b), y, b)
		}
		y -= 12
		count++
		bal += t.Amount
		a, b := en(t.Amount), en(bal)
		p.put(57, y+1, "62-")
		p.put(68, y, day(t.Date, "02-01-06"))
		p.put(101, y, t.Time)
		p.put(123, y, strings.Join(t.Desc, " "))
		p.put(rx(270, a), y, a)
		p.put(rx(330, b), y, b)
		p.put(345, y, t.Channel)
		for j, d := range t.Details {
			if j > 0 {
				y -= 11
			}
			p.put(404, y, d)
		}
	}
	bodies = append(bodies, p)
	pages := make([][]Text, len(bodies))
	for i, body := range bodies {
		head := page{{497, 784, fmt.Sprintf("PAGE/OF %d/%d", i+1, len(bodies))},
			{66, 757, "Account " + s.Holder}, {345, 757, "Reference Code 26120000000000000001"},
			{90, 745, "1/1 Example Road Chiang Mai"}, {345, 745, "Account Number " + s.Account}}
		if i == 0 {
			e, w, d := en(s.Opening+in-out), en(out), en(in)
			head = append(head, Text{345, 711, "Ending Balance"}, Text{rx(552, e), 711, e},
				Text{345, 698, fmt.Sprintf("Total Withdrawal %d Items", nOut)}, Text{rx(552, w), 698, w},
				Text{345, 685, fmt.Sprintf("Total Deposit %d Items", nIn)}, Text{rx(552, d), 685, d})
		}
		head = append(head, Text{101, 665, "Time/"}, Text{274, 665, "Outstanding Balance"},
			Text{74, 659, "Date"}, Text{146, 659, "Descriptions"}, Text{209, 659, "Withdrawal / Deposit"}, Text{357, 659, "Channel"}, Text{460, 659, "Details"},
			Text{98, 654, "Eff.Date"}, Text{293, 654, "(THB)"})
		pages[i] = slices.Concat(head, body, page{
			{129, 88, "For more information, call K-Contact Center 02-8888888"}, {46, 84, "KBPDF-FM702-CA_SA-V.2-07-26"}})
	}
	return pages
}

// BangkokBank prints withdrawal and deposit columns, the balance brought forward on page 1 only, and the totals
// at the end of the last page. The real one prints Thai before "Name", "Currency" and "Total", which Helvetica cannot.
func BangkokBank(s Statement) [][]Text {
	in, out, nIn, nOut := s.totals()
	var bodies []page
	var p page
	y, count, bal := 0.0, 0, s.Opening
	for i, t := range s.Txs {
		if i == 0 || s.PerPage > 0 && count == s.PerPage || y-15 < 240 {
			if i > 0 {
				bodies = append(bodies, p)
			}
			p, y, count = nil, 631, 0
			if i == 0 {
				y = 616
				p.put(23, y, day(t.Date, "02/01/06"))
				p.put(57, y, "B/F")
				p.put(385, y, en(bal))
			}
		}
		y -= 15
		count++
		bal += t.Amount
		a := en(t.Amount)
		x := rx(368, a)
		if t.Amount < 0 {
			x = rx(292, a)
		}
		p.put(23, y, day(t.Date, "02/01/06"))
		p.put(57, y, strings.Join(t.Desc, " "))
		p.put(x, y, a)
		p.put(385, y, en(bal))
		p.put(433, y, strings.Join(t.Details, " "))
	}
	bodies = append(bodies, p)
	pages := make([][]Text, len(bodies))
	for i, body := range bodies {
		head := page{{57, 783, "Bangkok Bank Public Company Limited"},
			{20, 716, "Name " + s.Holder}, {298, 716, "Account No."}, {450, 716, s.Account}, {298, 702, "Currency"}, {450, 702, "THB"},
			{28, 633, "Date"}, {76, 633, "Particulars"}, {162, 633, "Chq.No."}, {235, 633, "Withdrawal"}, {322, 633, "Deposit"}, {391, 633, "Balance"}, {497, 633, "Via"}}
		var foot page
		if i == len(bodies)-1 {
			w, d := en(out), en(in)
			foot = page{{20, 223, "Total No. of Debits"}, {274, 223, strconv.Itoa(nOut)}, {297, 223, "Total Debit Amount"}, {rx(580, w), 223, w},
				{20, 207, "Total No. of Credits"}, {274, 207, strconv.Itoa(nIn)}, {297, 207, "Total Credit Amount"}, {rx(580, d), 207, d}}
		}
		foot = append(foot, Text{20, 50, "If no objection is made within 14 Days, all items herein shall be deemed accurate."},
			Text{513, 28, fmt.Sprintf("Page %d / %d", i+1, len(bodies))})
		pages[i] = slices.Concat(head, body, foot)
	}
	return pages
}

// BSPB is Bank Saint Petersburg: signed amounts whose thousands are separate words, no balance column, both text
// columns wrapping, only sums in the totals, the holder's name in the footer. One page.
func BSPB(s Statement) [][]Text {
	in, out, _, _ := s.totals()
	sp := func(v int64) string { return amount(v, " ", ".") }
	o := sp(s.Opening)
	p := page{{20, 807, "Выписка по счёту"}, {22, 747, "Счёт: " + s.Account}, {318, 747, "Входящий остаток на " + day(s.From, "02.01.2006")}, {rx(575, o), 747, o},
		{25, 730, "Дата"}, {93, 730, "Плательщик / Получатель"}, {265, 730, "Операция"}, {511, 730, "Сумма (RUB)"}}
	y := 734.0
	for _, t := range s.Txs {
		y -= 20 // 15 or more apart, or the parser reads a line as the one above's wrapped text
		a := sp(t.Amount)
		if t.Amount < 0 {
			a = "-" + a
		}
		p.put(24, y, day(t.Date, "02.01.2006"))
		p.put(rx(575, a), y, a)
		for i := range max(len(t.Desc), len(t.Details)) {
			if i > 0 {
				y -= 10
			}
			if i < len(t.Desc) {
				p.put(92, y, t.Desc[i])
			}
			if i < len(t.Details) {
				p.put(267, y, t.Details[i])
			}
		}
	}
	y -= 20
	c, i, w := sp(s.Opening+in-out), sp(in), "-"+sp(out)
	to := day(s.To, "02.01.2006")
	p = append(p, Text{313, y, "Исходящий остаток на " + to}, Text{rx(575, c), y, c},
		Text{412, y - 14, "Поступление"}, Text{rx(575, i), y - 14, i},
		Text{428, y - 28, "Списание"}, Text{rx(575, w), y - 28, w},
		Text{20, 54, `ПАО "БАНК "САНКТ-ПЕТЕРБУРГ"`}, Text{288, 54, "1 / 1"}, Text{452, 53, s.Holder},
		Text{20, 43, "БИК 044030790"}, Text{474, 41, to + " | 10:46"})
	return [][]Text{p}
}

// Sber lists transactions newest first: the category on the transaction's line, a second dated line with the
// description under it, which may wrap; totals with their groups as words. One page.
func Sber(s Statement) [][]Text {
	in, out, _, _ := s.totals()
	sp := func(v int64) string { return amount(v, " ", ",") }
	bals := make([]int64, len(s.Txs))
	bal := s.Opening
	for i, t := range s.Txs {
		bal += t.Amount
		bals[i] = bal
	}
	o, i, w := sp(s.Opening), sp(in), sp(out)
	p := page{{171, 813.9, "900 www.sberbank.ru"},
		{57, 705.9, "Владелец счёта"},
		{57, 693.5, s.Holder},
		{349, 688.9, "Остаток на " + day(s.From, "02.01.2006")}, {rx(565, o), 688.9, o},
		{349, 677.9, "Пополнение"}, {rx(565, i), 677.9, i},
		{57, 668.9, "Номер счёта"}, {195, 668.9, s.Account}, {349, 668.9, "Списание"}, {rx(565, w), 668.9, w},
		{57, 640.9, "Валюта"}, {195, 640.9, "Российский рубль"},
		{45, 542.9, "ДАТА ОПЕРАЦИИ (МСК)"}, {152, 542.9, "КАТЕГОРИЯ"}, {370, 542.9, "СУММА В ВАЛЮТЕ СЧЁТА"}, {490, 542.9, "ОСТАТОК СРЕДСТВ"}}
	y := 509.9
	for n, t := range slices.Backward(s.Txs) {
		y -= 17 // 15 or more apart, or the parser reads a line as the one above's wrapped text
		a, b := sp(t.Amount), sp(bals[n])
		if t.Amount > 0 {
			a = "+" + a
		}
		d := day(t.Date, "02.01.2006")
		p.put(45, y, d)
		p.put(102, y, t.Time)
		p.put(152, y, t.Category)
		p.put(rx(470, a), y, a)
		p.put(rx(570, b), y, b)
		y -= 11
		p.put(45, y, d)
		p.put(102, y, strconv.Itoa(204100+37*n)) // the authorisation code
		for j, line := range t.Desc {
			if j > 0 {
				y -= 11
			}
			p.put(152, y, line)
		}
	}
	p.put(45, y-30, "Дата формирования документа "+day(s.To, "02.01.2006"))
	return [][]Text{p}
}

// VTB centres each transaction's text on its line, above and below: the other side's name in a column of its own,
// the bank's text beside it; in and out columns, the unused one zero. The real one sets lines 4pt apart in a small
// font; at this 9pt the parser would merge them into one line, so they are 8pt apart here. One page.
func VTB(s Statement) [][]Text {
	plain := func(v int64) string { return amount(v, "", ".") }
	in, out, _, _ := s.totals()
	p := page{{30, 730.9, s.Holder},
		{20, 696.7, "Номер счёта"}, {110, 696.7, s.Account}, {213, 696.7, "(RUB)"},
		{27, 609.1, "Баланс на начало периода"}, {242, 609.1, plain(s.Opening) + " RUB"}, {304, 609.1, "Поступления"}, {515, 609.1, plain(in) + " RUB"},
		{27, 587.1, "Баланс на конец периода"}, {242, 587.1, plain(s.Opening+in-out) + " RUB"}, {304, 587.1, "Расходные операции"}, {515, 587.1, plain(out) + " RUB"},
		{237, 522.1, "Сумма операции в валюте счета/карты"}, {509, 522.1, "Наименование"},
		{408, 512.1, "Описание операции"}, {514, 512.1, "получателя/"},
		{280, 502.1, "Приход"}, {361, 502.1, "Расход"}, {513, 502.1, "Отправителя"}}
	centre := func(s string) float64 { return 442 - 2.3*float64(len([]rune(s))) }
	bottom := 502.1
	for _, t := range s.Txs {
		// The bank's text centred on the date line: an odd count has its middle line there, an even one splits
		// above and below it; the name's two lines sit just above and below the date line.
		n := len(t.Details)
		up, down := 8*float64(n/2), 8*float64(n/2)
		if len(t.Desc) > 0 {
			up = max(up, 8)
		}
		if len(t.Desc) > 1 {
			down = max(down, 8)
		}
		y := bottom - 12.4 - up // more than 10 apart: the next transaction's text, not this one's
		for i, line := range t.Details {
			off := 8 * float64(n/2-i)
			if n%2 == 0 && i >= n/2 { // even: no line on the date line
				off -= 8
			}
			p.put(centre(line), y+off, line)
		}
		if len(t.Desc) > 0 {
			p.put(527, y+8, t.Desc[0])
		}
		if len(t.Desc) > 1 {
			p.put(527, y-8, t.Desc[1])
		}
		a := plain(t.Amount)
		if t.Amount < 0 {
			a = "-" + a
		}
		d := day(t.Date, "02.01.2006")
		booked := d
		if t.Booked != "" {
			booked = day(t.Booked, "02.01.2006")
		}
		p = append(p, Text{32, y, d}, Text{97, y, booked}, Text{rx(211, a), y, a}, Text{213, y, "RUB"})
		if t.Amount > 0 {
			p = append(p, Text{rx(291, a), y, a}, Text{293, y, "RUB"}, Text{358, y, "0.00"}, Text{373, y, "RUB"})
		} else {
			p = append(p, Text{278, y, "0.00"}, Text{293, y, "RUB"}, Text{rx(371, a), y, a}, Text{373, y, "RUB"})
		}
		bottom = y - down
	}
	p.put(229, bottom-21, "Всегда Ваш, Банк ВТБ (ПАО)")
	return [][]Text{p}
}

// Halva prints the time under the date, signed amounts of own money and no totals: the balance of own money at the
// period's start and end instead, a dated line over the credit limits. One page.
func Halva(s Statement) [][]Text {
	sp := func(v int64) string { return amount(v, " ", ",") }
	in, out, _, _ := s.totals()
	p := page{{22, 770.3, "Клиент:"}, {162, 770.3, "Дата рождения:"}, {277, 770.3, "Счет:"},
		{22, 754.8, s.Holder}, {162, 754.8, "01.01.1970"}, {277, 754.8, s.Account},
		{26, 709.8, "По состоянию на"}, {121, 709.8, "Установленный"},
		{26, 696.3, day(s.To, "02.01.2006")}, {121, 696.3, "Лимит кредитования"},
		{22, 633.8, `Выписка по счету "Халва"`},
		{20, 588.7, "Дата, время"}, {83, 588.7, "Сумма операции (руб.)"}, {442, 588.7, "Описание операции"},
		{87, 543.6, "Собственные"}, {163, 543.6, "Заёмные"},
		{21, 501.1, "Остаток"}, {238, 501.1, sp(s.Opening)}, {316, 501.1, "50 000,00"},
		{21, 490.9, "на начало"},
		{21, 480.8, "периода:"}}
	y, bal := 480.8, s.Opening
	for _, t := range s.Txs {
		y -= 24.6
		bal += t.Amount
		a := "+" + sp(t.Amount)
		if t.Amount < 0 {
			a = "-" + sp(t.Amount)
		}
		p = append(p, Text{21, y, day(t.Date, "02.01.2006")}, Text{88, y, a}, Text{238, y, sp(bal)}, Text{316, y, "50 000,00"})
		for i := range max(len(t.Desc), 2) {
			if i > 0 {
				y -= 10.1
			}
			if i < len(t.Desc) {
				p.put(446, y, t.Desc[i])
			}
			if i == 1 {
				p.put(21, y, t.Time)
			}
		}
	}
	y -= 24.6
	c := sp(s.Opening + in - out)
	p = append(p, Text{21, y, "Остаток на"}, Text{238, y, c}, Text{316, y, "50 000,00"},
		Text{21, y - 10.1, "конец"}, Text{21, y - 20.2, "периода:"})
	return [][]Text{p}
}
