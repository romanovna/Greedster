// Package receipt reads a receipt the phone's camera sees: the QR code on it or, without one, its printed text.
package receipt

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"greedster/internal/ledger"
)

// FromQR is the entry a QR code on a Russian receipt or bill tells of: kind, amount, currency and, on a receipt, the
// date. false for any other code.
func FromQR(code string) (ledger.Entry, bool) {
	code = strings.TrimSpace(code)
	if strings.HasPrefix(code, "ST0001") {
		return fromBill(code)
	}
	q, err := url.ParseQuery(code)
	if err != nil || q.Get("fn") == "" || q.Get("i") == "" || q.Get("fp") == "" {
		return ledger.Entry{}, false
	}
	kind, known := map[string]string{
		"1": ledger.Expense, // the shop sold
		"2": ledger.Income,  // and took it back
		"3": ledger.Income,  // the shop bought from the person
		"4": ledger.Expense, // and gave it back
	}[q.Get("n")]
	at, err := time.Parse("20060102T1504", q.Get("t"))
	if err != nil {
		at, err = time.Parse("20060102T150405", q.Get("t"))
	}
	amount, bad := ledger.EN.Parse(q.Get("s"))
	if !known || err != nil || bad != nil {
		return ledger.Entry{}, false
	}
	return ledger.Entry{Kind: kind, Date: at.Format(time.DateOnly), Amount: amount, Currency: "RUB"}, true
}

// fromBill reads a bill by GOST R 56042-2014: ST00012|Name=…|Sum=148000, with any character between the pairs.
func fromBill(code string) (ledger.Entry, bool) {
	const head = len("ST00012")
	if len(code) <= head || !strings.Contains("123", code[head-1:head]) {
		return ledger.Entry{}, false
	}
	_, n := utf8.DecodeRuneInString(code[head:])
	for _, pair := range strings.Split(code[head+n:], code[head:head+n]) {
		if sum, ok := strings.CutPrefix(pair, "Sum="); ok {
			sum = "00" + sum // in kopecks, maybe less than a rouble of them
			amount, err := ledger.EN.Parse(sum[:len(sum)-2] + "." + sum[len(sum)-2:])
			if err != nil {
				break
			}
			return ledger.Entry{Kind: ledger.Expense, Amount: amount, Currency: "RUB"}, true
		}
	}
	return ledger.Entry{}, false
}

// totals are the words a receipt names its total with, the strongest first: "ИТОГ" may come before a discount and
// "К ОПЛАТЕ" does not. The words of strength 1 name other sums too, so no other word may stand in their line.
var totals = []struct {
	word     *regexp.Regexp
	strength int
	currency string
}{
	{anyOf("ИТОГО К ОПЛАТЕ", "ИТОГ К ОПЛАТЕ", "ВСЕГО К ОПЛАТЕ", "К ОПЛАТЕ"), 3, "RUB"},
	{anyOf("ทั้งสิ้น", "ยอดสุทธิ", "รวมสุทธิ", "เงินสุทธิ"), 3, "THB"},
	{anyOf("GRAND TOTAL", "TOTAL DUE", "AMOUNT DUE", "BALANCE DUE"), 3, ""},
	{regexp.MustCompile(anyOf("ИТОГО", "ИТОГ", "ВСЕГО").String() + `|[MHNW]T[O0]ГO?`), 2, "RUB"}, // small print makes И look like М
	{anyOf("จำนวนเงินทั้งหมด", "ยอดรวม", "รวมเงิน"), 2, "THB"},
	{anyOf("TOTAL"), 2, ""},
	{anyOf("СУММА"), 1, "RUB"},
	{anyOf("รวม"), 1, "THB"},
	{anyOf("DUE"), 1, ""},
	{regexp.MustCompile(anyOf("AMOUNT").String() + `|^[\pL?]? ?AMT`), 1, ""}, // slips of Thai banks, where a letter of the paper's own print runs into it
}

var (
	// Any of these beside a word for the total makes it another sum: a tax, a discount, the cash given, the change.
	others = anyOf("НДС", "НАЛОГ", "СКИДК", "НАЛИЧН", "ПОЛУЧЕН", "СДАЧ", "БОНУС", "БАЛЛ", "БЕЗ", "%",
		"TAX", "VAT", "GST", "DISC", "SAVING", "CASH", "CARD", "CHANGE", "TENDER", "POINT",
		"ภาษี", "ส่วนลด", "ก่อน", "เงินสด", "เงินทอน", "คะแนน", "คงเหลือ")
	counts  = anyOf("ТОВАР", "ПОЗИЦ", "КОЛ", "ШТ", "ITEM", "QTY", "PCS", "ชิ้น", "รายการ") // a number beside these counts things
	refund  = anyOf("ВОЗВРАТ ПРИХОДА")                                                     // the law has a receipt say so when the shop gives the money back
	units   = regexp.MustCompile(`(?:` + anyOf("РУБ", "₽", "RUB", "บาท", "THB", "฿", "RP").String() + `)\.?`)
	roubles = regexp.MustCompile(anyOf("РУБ", "₽").String() + `|\bRUB\b`)
	baht    = regexp.MustCompile(`บาท|฿|\bTHB\b|\p{Thai}{5}`) // fewer Thai letters are misread Latin ones

	column = regexp.MustCompile(`\d[.,]\d\d *$`)                        // the left one of two, with a sum of its own: ОКРУГЛЕНИЕ: 0.35 ИТОГ: 412.00
	worn   = regexp.MustCompile(`(?:[.,] ?[\d?]{1,2}|: ?\d \d\d) *$`)   // the same, not clear, in Russian: ?.35, 0 .35, .??, 0 35
	sub    = regexp.MustCompile(`[A-ZА-Я?]$|(?:^|\PL)[S5?].{0,2}\PL*$`) // of a subtotal, cut off or misread too
	letter = regexp.MustCompile(`[\pL?]`)
	number = regexp.MustCompile(`\d[\d.,]*`)
	amount = regexp.MustCompile(`^((?:[1-9]\d{0,2}(?:(?:,\d{3})+|(?:\.\d{3})+)|0|[1-9]\d*))(?:[.,]+(\d\d))?[.,]*$`)
	spaced = regexp.MustCompile(`\b[1-9]\d{0,2}(?: \d{3})+[.,]+\d\d\b`)
	equals = regexp.MustCompile(`[-–±#+~](\d)`)                             // tills print "=" or "≡" before a sum, and the network sees these
	torn   = regexp.MustCompile(`(\d[.,]) (\d)`)                            // 46, 000
	before = regexp.MustCompile(`(?:[^\s=≡*×·:_().,]|[\pL?][.,]|\d [.,])$`) // a misread digit or a minus
	after  = regexp.MustCompile(`^[^\s=≡*×·:_()-]`)
	// how the other numbers of a receipt are written
	cents     = regexp.MustCompile(`(?:^|[^\d.,])\d+[.,]\d\d(?:[^\d.,]|$)`)
	thousands = regexp.MustCompile(`(?:^|[^\d.,])[1-9]\d{0,2}(?:[.,]\d{3})+(?:[^\d.,]|$)`)
	// Two digits of the day always: 8.12.2026 may be 28.12.2026 with a digit lost, and without a date the form keeps today.
	named = regexp.MustCompile(`(?i)(\d\d)[ ,./-]{0,3}(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*[ ,./-]{0,3}(\d{4}|\d\d)`) // 30, Dec,26
	date  = regexp.MustCompile(`(?:^|[^\d?])(?:(\d{4})[./-](\d\d)[./-](\d\d)|(\d\d)[./-](\d\d)[./-](\d{4}|\d\d))(?:[^\d?]|$)`)
)

// alike turns letters that readings mix up into one of them: those of two alphabets that look the same, and Thai ones.
var alike = strings.NewReplacer("А", "A", "В", "B", "Е", "E", "К", "K", "М", "M", "Н", "H", "О", "O", "Р", "P", "С", "C",
	"Т", "T", "У", "Y", "Х", "X", "І", "I", "Д", "D", "L", "I", "Q", "O", "ำ", "า")

// fold writes a line in capitals, without Thai signs above and below the letters, and as alike.
func fold(line string) string {
	return alike.Replace(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, line))
}

// anyOf finds one of the words in a folded line, with any signs or none for a space, digits in place of letters and, in a
// word long enough to be told from others all the same, one letter misread or lost.
func anyOf(words ...string) *regexp.Regexp {
	loose := strings.NewReplacer(" ", `[^\pL\d]*`, "O", "[O0]", "I", "[I1|]")
	var all []string
	for _, w := range words {
		w = fold(w)
		all = append(all, loose.Replace(w))
		for i, r := range w {
			if i > 0 && r != ' ' && utf8.RuneCountInString(w) > 3 {
				all = append(all, loose.Replace(w[:i])+`[\pL?]?`+loose.Replace(w[i+utf8.RuneLen(r):]))
			}
		}
	}
	return regexp.MustCompile(strings.Join(all, "|"))
}

// namesTotal is how strongly a line names the total, 0 for not at all, and the currency its words tell.
func namesTotal(line string) (strength int, currency string) {
	line = fold(line)
	for _, t := range totals {
		if t.word.MatchString(line) {
			return t.strength, t.currency
		}
	}
	return 0, ""
}

// FromLines is the entry the printed lines of a receipt tell of, top to bottom: the total, the date if it is one a
// receipt taken today may have, and the currency if the words give it away. false without a total, and with one that
// may be another sum: a wrong amount that nobody notices is worse than none.
func FromLines(lines []string, today string) (ledger.Entry, bool) {
	folded := make([]string, len(lines)+1)
	for i, l := range lines {
		folded[i] = fold(l)
	}
	text := strings.Join(folded, "\n")
	e := ledger.Entry{Kind: ledger.Expense, Date: dateIn(lines, today)}
	if refund.MatchString(text) {
		e.Kind = ledger.Income
	}
	best, sure := 0, false
	for i, line := range folded {
		for _, t := range totals {
			at := t.word.FindStringIndex(line)
			if at == nil || t.strength < best {
				continue
			}
			head, rest := line[:at[0]], units.ReplaceAllString(line[at[1]:], " ")
			if column.MatchString(head) || t.currency == "RUB" && worn.MatchString(head) {
				head, line = "", line[at[0]:]
			}
			if others.MatchString(line) || sub.MatchString(head) || t.strength == 1 && letter.MatchString(head+rest) {
				break
			}
			counted := counts.MatchString(line)
			if next := units.ReplaceAllString(folded[min(i+1, len(lines))], " "); !counted && !number.MatchString(rest) && !letter.MatchString(next) {
				rest = next
			}
			sum, clear := amountIn(rest, text, t.currency, counted)
			if sum == 0 && clear {
				break
			}
			if t.strength > best {
				best, sure, e.Amount, e.Currency = t.strength, clear, sum, t.currency
			}
			sure = sure && clear && sum == e.Amount
			break
		}
	}
	switch {
	case !sure:
		return ledger.Entry{}, false
	case e.Currency != "":
	case roubles.MatchString(text):
		e.Currency = "RUB"
	case baht.MatchString(text):
		e.Currency = "THB"
	}
	return e, true
}

// amountIn is the amount in what follows a word for the total, 0 if there is none; not clear if it may be misread.
func amountIn(text, receipt, currency string, counted bool) (sum int64, clear bool) {
	text = torn.ReplaceAllString(text, "$1$2")
	if currency == "RUB" {
		text = equals.ReplaceAllString(text, "=$1")
		text = spaced.ReplaceAllStringFunc(text, func(s string) string { return strings.ReplaceAll(s, " ", "") })
	} else if spaced.MatchString(text) { // 2 600.00 is two things for 600 as well
		return 0, false
	}
	found := number.FindAllStringIndex(text, -1)
	if counted { // the first number is how many things were bought
		found = found[max(len(found)-1, min(len(found), 1)):]
	}
	things := false
	for _, at := range found {
		n := text[at[0]:at[1]]
		plain := !strings.ContainsAny(n, ".,")
		if len(n) < 3 || counted && plain {
			things = true
			continue
		}
		parts := amount.FindStringSubmatch(n)
		if parts == nil || before.MatchString(text[:at[0]]) || after.MatchString(text[at[1]:]) {
			return 0, false
		}
		whole := strings.NewReplacer(".", "", ",", "").Replace(parts[1])
		grouped, round := whole != parts[1], parts[2] == ""
		if round && (currency == "RUB" || !grouped && (currency == "THB" || cents.MatchString(receipt))) || // 4500 for 45.00
			currency == "" && len(whole) < 4 && thousands.MatchString(receipt) { // 15.50 for 15.500
			return 0, false
		}
		value, err := ledger.EN.Parse(whole + "." + parts[2])
		if err != nil && strings.Trim(whole+parts[2], "0") != "" || sum != 0 && value != sum {
			return 0, false
		}
		sum = value
	}
	return sum, sum == 0 || !things // 2 6,000 may be 26,000 in wide print
}

// dateIn is the only date in the lines that a receipt taken today may have, or "". It is at most three months old: people
// catch up with a pocketful of receipts, and an older date is a law's or a contract's more often, or a misread one.
func dateIn(lines []string, today string) (found string) {
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return ""
	}
	for _, line := range lines {
		line = named.ReplaceAllStringFunc(line, func(s string) string {
			m := named.FindStringSubmatch(s)
			return fmt.Sprintf("%s.%02d.%s", m[1], strings.Index("janfebmaraprmayjunjulaugsepoctnovdec", strings.ToLower(m[2]))/3+1, m[3])
		})
		for _, m := range date.FindAllStringSubmatch(line, -1) {
			year, _ := strconv.Atoi(m[1] + m[6])
			for _, y := range []int{year, year + 2000, year - 543, year + 2500 - 543} { // Thai years are 543 ahead
				at, err := time.Parse(time.DateOnly, fmt.Sprintf("%04d-%s-%s", y, m[2]+m[5], m[3]+m[4]))
				if err != nil || at.After(now) || at.Before(now.AddDate(0, -3, 0)) {
					continue
				}
				if d := at.Format(time.DateOnly); found == "" || found == d {
					found = d
				} else {
					return ""
				}
			}
		}
	}
	return found
}
