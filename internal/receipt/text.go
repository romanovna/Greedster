package receipt

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"greedster/internal/ledger"
)

// lazy is a regexp compiled when first used: all of them take 10 ms and 9 MB, and most starts of the app see no receipt.
func lazy(pattern string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

// anyOf is the pattern of any of the words in a folded line, with any signs or none for a space, digits in place of letters
// and, in a word long enough to be told from others all the same, one letter misread or lost.
func anyOf(words ...string) string {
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
	return strings.Join(all, "|")
}

// alike turns letters that readings mix up into one of them: those of two alphabets that look the same, and Thai ones.
var alike = strings.NewReplacer("А", "A", "В", "B", "Е", "E", "К", "K", "М", "M", "Н", "H", "О", "O", "Р", "P", "С", "C",
	"Т", "T", "У", "Y", "Х", "X", "І", "I", "Д", "D", "L", "I", "Q", "O", "ำ", "า")

// fold writes a text in capitals, without Thai signs above and below the letters, and as alike.
func fold(text string) string {
	return alike.Replace(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, text))
}

// naming is words a receipt names its total with, and the currency they give away.
type naming struct {
	words    func() *regexp.Regexp
	strength int
	currency string
}

// namings go from the strongest: "ИТОГ" may come before a discount and "К ОПЛАТЕ" does not. The words of strength 1 name
// other sums too, so no other word may stand in their line.
var namings = []naming{
	{lazy(anyOf("ИТОГО К ОПЛАТЕ", "ИТОГ К ОПЛАТЕ", "ВСЕГО К ОПЛАТЕ", "К ОПЛАТЕ")), 3, "RUB"},
	{lazy(anyOf("ทั้งสิ้น", "ยอดสุทธิ", "รวมสุทธิ", "เงินสุทธิ")), 3, "THB"},
	{lazy(anyOf("GRAND TOTAL", "TOTAL DUE", "AMOUNT DUE", "BALANCE DUE")), 3, ""},
	{lazy(anyOf("ИТОГО", "ИТОГ", "ВСЕГО") + `|[MHNW]T[O0]ГO?`), 2, "RUB"}, // small print makes И look like М
	{lazy(anyOf("จำนวนเงินทั้งหมด", "ยอดรวม", "รวมเงิน")), 2, "THB"},
	{lazy(anyOf("TOTAL")), 2, ""},
	{lazy(anyOf("СУММА")), 1, "RUB"},
	{lazy(anyOf("รวม")), 1, "THB"},
	{lazy(anyOf("DUE")), 1, ""},
	{lazy(anyOf("AMOUNT") + `|^[\pL?]? ?AMT`), 1, ""}, // at Thai banks a letter of the paper's own print runs into it
}

// namedIn finds the strongest words for the total in a folded line and where they stand, nil for none.
func namedIn(line string) (naming, []int) {
	for _, n := range namings {
		if at := n.words().FindStringIndex(line); at != nil {
			return n, at
		}
	}
	return naming{}, nil
}

var (
	refund  = lazy(anyOf("ВОЗВРАТ ПРИХОДА")) // the law has a receipt say so when the shop gives the money back
	roubles = lazy(anyOf("РУБ", "₽") + `|\bRUB\b`)
	baht    = lazy(`บาท|฿|\bTHB\b|\p{Thai}{5}`) // fewer Thai letters are misread Latin ones
)

// fromLines is the entry the printed lines of a receipt tell of, top to bottom: the total, the date if it is one a
// receipt taken today may have, and the currency if the words give it away. false without a clear total.
func fromLines(lines []string, today string) (ledger.Entry, bool) {
	_, sum, currency := totalOf(lines)
	if sum == 0 {
		return ledger.Entry{}, false
	}
	e := ledger.Entry{Kind: ledger.Expense, Date: dateIn(lines, today), Amount: sum, Currency: currency}
	text := fold(strings.Join(lines, "\n"))
	if refund().MatchString(text) {
		e.Kind = ledger.Income
	}
	switch {
	case currency != "":
	case roubles().MatchString(text):
		e.Currency = "RUB"
	case baht().MatchString(text):
		e.Currency = "THB"
	}
	return e, true
}

var (
	// Any of these beside a word for the total makes it another sum: a tax, a discount, the cash given, the change.
	others = lazy(anyOf("НДС", "НАЛОГ", "СКИДК", "НАЛИЧН", "ПОЛУЧЕН", "СДАЧ", "БОНУС", "БАЛЛ", "БЕЗ", "%",
		"TAX", "VAT", "GST", "DISC", "SAVING", "CASH", "CARD", "CHANGE", "TENDER", "POINT",
		"ภาษี", "ส่วนลด", "ก่อน", "เงินสด", "เงินทอน", "คะแนน", "คงเหลือ"))
	things  = lazy(anyOf("ТОВАР", "ПОЗИЦ", "КОЛ", "ШТ", "ITEM", "QTY", "PCS", "ชิ้น", "รายการ")) // a number beside these counts them
	units   = lazy(`(?:` + anyOf("РУБ", "₽", "RUB", "บาท", "THB", "฿", "RP") + `)\.?`)
	foreign = lazy(`[$€]|USD|EUR|CZK|PHP`) // only on a receipt that is neither Russian nor Thai: there a "$" is a misread 8
	number  = lazy(`\d[\d.,]*`)

	// The end of the left one of two columns, with a sum of its own, clear or not: ОКРУГЛЕНИЕ: 0.35 ИТОГ: 412.00, ?.35, 0 .35, 0 35
	leftSum   = lazy(`(?:[.,] ?[\d?]{1,2}|: ?\d \d\d) *$`)
	subtotal  = lazy(`[A-ZА-Я?]$|(?:^|\PL)[S5?].{0,2}\PL*$`) // what stands before its "total", cut off or misread too
	anyLetter = lazy(`[\pL?]`)                               // a "?" may be one
)

// totalOf finds the total: its line, sum, and the currency its words give away. The sum is 0 without a total and for one that
// may be another sum or misread: a wrong amount that nobody notices is worse than none.
func totalOf(lines []string) (at int, sum int64, currency string) {
	text := fold(strings.Join(lines, "\n"))
	lines = strings.Split(text, "\n")
	strength, clear := 0, false
	for i, line := range lines {
		n, words := namedIn(line)
		if words == nil || n.strength < strength {
			continue
		}
		head, rest := line[:words[0]], units().ReplaceAllString(line[words[1]:], " ")
		if n.currency == "RUB" && leftSum().MatchString(head) {
			head, line = "", line[words[0]:]
		}
		if n.currency == "" {
			rest = foreign().ReplaceAllString(rest, " ")
		}
		if others().MatchString(line) || subtotal().MatchString(head) || n.strength == 1 && anyLetter().MatchString(head+rest) {
			continue
		}
		counted := things().MatchString(line)
		if !counted && !number().MatchString(rest) && i+1 < len(lines) {
			if next := units().ReplaceAllString(lines[i+1], " "); !anyLetter().MatchString(next) {
				rest = next
			}
		}
		amount, sure := amountIn(rest, text, n.currency, counted)
		if amount == 0 && sure {
			continue
		}
		if n.strength > strength {
			strength, clear = n.strength, true
			at, sum, currency = i, amount, n.currency
		}
		clear = clear && sure && amount == sum
	}
	if !clear {
		return 0, 0, ""
	}
	return at, sum, currency
}

var (
	amount    = lazy(`^((?:[1-9]\d{0,2}(?:(?:,\d{3})+|(?:\.\d{3})+)|0|[1-9]\d*))(?:[.,]+(\d\d))?[.,]*$`)
	gap       = lazy(`(\d[.,]) (\d)`)                            // 46, 000
	equals    = lazy(`[-–±#+~](\d)`)                             // tills print "=" or "≡" before a sum, and the network sees these
	spaced    = lazy(`\b[1-9]\d{0,2}(?: \d{3})+[.,]+\d\d\b`)     // 2 600.00
	badBefore = lazy(`(?:[^\s=≡*×·:_().,]|[\pL?][.,]|\d [.,])$`) // a misread digit or a minus
	badAfter  = lazy(`^[^\s=≡*×·:_()-]`)
	// how the other numbers of a receipt are written
	cents     = lazy(`(?:^|[^\d.,])\d+[.,]\d\d(?:[^\d.,]|$)`)
	thousands = lazy(`(?:^|[^\d.,])[1-9]\d{0,2}(?:[.,]\d{3})+(?:[^\d.,]|$)`)
)

// amountIn is the amount in what follows words for the total, 0 if there is none; not clear if it may be misread. counted is
// for a line that also tells how many things were bought.
func amountIn(text, receipt, currency string, counted bool) (sum int64, clear bool) {
	text = gap().ReplaceAllString(text, "$1$2")
	if currency == "RUB" {
		text = equals().ReplaceAllString(text, "=$1")
		text = spaced().ReplaceAllStringFunc(text, func(s string) string { return strings.ReplaceAll(s, " ", "") })
	} else if spaced().MatchString(text) { // 2 600.00 is two things for 600 as well
		return 0, false
	}
	found := number().FindAllStringIndex(text, -1)
	if counted { // the first number is how many
		if len(found) < 2 {
			return 0, true
		}
		found = found[len(found)-1:]
	}
	small := false
	for _, at := range found {
		n := text[at[0]:at[1]]
		plain := !strings.ContainsAny(n, ".,")
		if len(n) < 3 || counted && plain {
			small = true
			continue
		}
		parts := amount().FindStringSubmatch(n)
		if parts == nil || badBefore().MatchString(text[:at[0]]) || badAfter().MatchString(text[at[1]:]) {
			return 0, false
		}
		whole := strings.NewReplacer(".", "", ",", "").Replace(parts[1])
		grouped, round := whole != parts[1], parts[2] == ""
		pointLost := round && (currency == "RUB" || !grouped && (currency == "THB" || cents().MatchString(receipt))) // 4500 for 45.00
		zeroLost := currency == "" && len(whole) < 4 && thousands().MatchString(receipt)                             // 15.50 for 15.500
		value, err := ledger.EN.Parse(whole + "." + parts[2])
		if err != nil && strings.Trim(whole+parts[2], "0") == "" {
			err = nil // Parse takes no 0.00
		}
		if pointLost || zeroLost || err != nil || sum != 0 && value != sum {
			return 0, false
		}
		sum = value
	}
	return sum, sum == 0 || !small // 2 6,000 may be 26,000 in wide print
}

var (
	months        = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	letteredMonth = lazy(`(?i)(\d\d)[ ,./-]{0,3}(` + strings.Join(months, "|") + `)[a-z]*[ ,./-]{0,3}(\d{4}|\d\d)`) // 30, Dec,26
	// Two digits of the day always: 8.12.2026 may be 28.12.2026 with a digit lost, and without a date the form keeps today.
	date = lazy(`(?:^|[^\d?])(?:(\d{4})[./-](\d\d)[./-](\d\d)|(\d\d)[./-](\d\d)[./-](\d{4}|\d\d))(?:[^\d?]|$)`)
)

// dateIn is the only date in the lines that a receipt taken today may have, or "". It is at most three months old: people
// catch up with a pocketful of receipts, and an older date is a law's or a contract's more often, or a misread one.
func dateIn(lines []string, today string) (found string) {
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return ""
	}
	for _, line := range lines {
		line = letteredMonth().ReplaceAllStringFunc(line, func(s string) string {
			m := letteredMonth().FindStringSubmatch(s)
			return fmt.Sprintf("%s.%02d.%s", m[1], slices.Index(months, strings.ToLower(m[2]))+1, m[3])
		})
		for _, m := range date().FindAllStringSubmatch(line, -1) {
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
