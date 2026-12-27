// Package importer reads bank statements in PDF and entries in CSV, and finds transfers within the family.
// It has no Fyne imports, so statements are parsed off the UI goroutine.
package importer

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	gopdf "github.com/Detective-XH/gopdf"

	"greedster/internal/ledger"
)

// ErrPassword is what ParsePDF returns for a locked statement opened with the wrong password.
var ErrPassword = gopdf.ErrInvalidPassword

// Statement is what a bank statement says: its entries and whose account it is.
type Statement struct {
	Entries []ledger.Entry
	Holder  string // the holder's name as printed; "" if not found
	Account string // the account number in digits; "" if not found
}

// other is the category every statement entry starts in, by its stored name: ui's last preset.
const other = "Прочее"

// WithCategories returns es, statement entries nobody chose a category for, each where people's choices for its shop or
// person tell, or home, where its shop is known to belong, "" if unknown. have comes newest first, as Store.Entries gives
// it, with those of auto, which the app filed itself (Store.AutoFiled): they are no choice. An entry whose note names
// nobody stays where it is: one category would spread over unrelated transfers. Of a shop the family never filed, and of a
// person where their choices do not tell, typed entries matched with such payments may (byMatches).
func WithCategories(es, have []ledger.Entry, auto map[string]ledger.Filed, home func(ledger.Entry) string) []ledger.Entry {
	type group struct{ kind, key string }
	chosen, filed := map[group][]ledger.Entry{}, map[group][]ledger.Entry{} // filed: where the app has put some already
	matched := map[group][]ledger.Entry{}                                   // typed entries, by whom the payment of each went to
	people := map[string][]string{}                                         // the persons that transfers of a kind name
	meet := func(e ledger.Entry, name string) {
		if name != "" && !slices.Contains(people[e.Kind], name) {
			people[e.Kind] = append(people[e.Kind], name)
		}
	}
	for _, e := range have {
		shop, person, key := OtherSide(e.Note)
		meet(e, person)
		g := group{e.Kind, key}
		switch by := auto[e.ID]; {
		case by == ledger.ByApp || by == ledger.AsImported && e.Category != other:
			filed[g] = append(filed[g], e)
		case by == 0 && (e.Category != other || shop == "" && person == ""): // "Прочее" is where statements put it, nobody's decision
			chosen[g] = append(chosen[g], e)
		}
		if !e.Matched() || e.Bank == "" {
			continue
		}
		_, person, g.key = OtherSide(e.Bank)
		meet(e, person)
		if e.Confirmed() && e.Category != other {
			matched[g] = append(matched[g], e)
		}
	}
	for _, e := range es {
		_, person, _ := OtherSide(e.Note)
		meet(e, person)
	}
	out := slices.Clone(es)
	for i, e := range out {
		shop, person, key := OtherSide(e.Note)
		c, g := "", group{e.Kind, key}
		cs := chosen[g]
		switch {
		case shop == "" && person == "":
			continue
		case person != "":
			if !paysBack(person, e.Kind, people) {
				c = cmp.Or(twice(e, cs), byMatches(e, slices.Concat(cs, matched[g])))
			}
		default:
			at := home(e)
			// One gift must not take along a year of groceries, nor what the app filed by a choice that is gone since.
			wary := at != "" || agree(cs) && !agree(slices.Concat(cs, filed[g]))
			c = cmp.Or(choose(e, cs, wary), at)
			if len(cs) == 0 && cmp.Or(c, other) == other {
				c = byMatches(e, matched[g])
			}
		}
		out[i].Category = cmp.Or(c, other)
	}
	return out
}

// paysBack reports whether money goes both ways between the family and a person a transfer of kind names: a friend or a
// relative, paid for anything. A bank may cut a name short, so its beginning is enough: two people taken for one leave
// a payment in "Прочее", no worse.
func paysBack(name, kind string, people map[string][]string) bool {
	back := ledger.Income
	if kind == ledger.Income {
		back = ledger.Expense
	}
	return slices.ContainsFunc(people[back], func(p string) bool { return strings.HasPrefix(p, name) || strings.HasPrefix(name, p) })
}

// choose returns e's category by what people chose for its shop, "" if that does not tell. One the app has filed stays
// unless a choice of a like amount differs, and moves on only for two. One in "Прочее" goes with a single choice that no
// other contradicts, or with the 3 closest in amount, for coffee and fuel at one station, but if wary only for two too: a
// wrong category goes unnoticed, a payment left in "Прочее" does not.
func choose(e ledger.Entry, chosen []ledger.Entry, wary bool) string {
	near, filed := closest(e, chosen), e.Category != other
	switch {
	case filed && !slices.ContainsFunc(near, func(c ledger.Entry) bool { return c.Category != e.Category && times(e, c) <= like }):
		return e.Category
	case filed || wary:
		return twice(e, chosen)
	case len(chosen) > 0 && agree(chosen):
		return chosen[0].Category
	case len(near) >= 3 && agree(near[:3]):
		return near[0].Category
	}
	return ""
}

// agree reports whether es are all in one category.
func agree(es []ledger.Entry) bool {
	return !slices.ContainsFunc(es, func(e ledger.Entry) bool { return e.Category != es[0].Category })
}

// like is how many times two amounts may differ and still speak of one kind of payment.
const like = 3

// twice returns the category of the 2 choices closest to e's amount if they agree and both are like it, else "". One is not
// enough where a single payment may be out of the ordinary: a loan to the mechanic, coffee among the fuel.
func twice(e ledger.Entry, chosen []ledger.Entry) string {
	near := closest(e, chosen)
	if len(near) < 2 || near[0].Category != near[1].Category || times(e, near[1]) > like {
		return ""
	}
	return near[0].Category
}

// byMatches returns e's category by choices that matches are among, "" if they do not tell. All of a like amount must
// agree, and be two at least: a match may be wrong, as a coffee paid in cash may be like anyone's payment of those days.
func byMatches(e ledger.Entry, choices []ledger.Entry) string {
	alike := slices.DeleteFunc(slices.Clone(choices), func(c ledger.Entry) bool { return c.Currency != e.Currency || times(e, c) > like })
	if len(alike) < 2 || !agree(alike) {
		return ""
	}
	return alike[0].Category
}

// closest returns those of chosen in e's currency, the closest to its amount first, the newest of equals.
func closest(e ledger.Entry, chosen []ledger.Entry) []ledger.Entry {
	near := slices.DeleteFunc(slices.Clone(chosen), func(c ledger.Entry) bool { return c.Currency != e.Currency })
	slices.SortStableFunc(near, func(a, b ledger.Entry) int { return cmp.Compare(times(e, a), times(e, b)) })
	return near
}

// times is how many times the amounts of a and b differ: 250 is as far from 500 as 1000 is.
func times(a, b ledger.Entry) float64 {
	return float64(max(a.Amount, b.Amount)) / float64(min(a.Amount, b.Amount))
}

// Far above any bank statement: its pages hold up to 4 000 letters and 60 KB of content, read in milliseconds.
const (
	maxPDFPages    = 500
	maxPageContent = 2 << 20
	maxPageLetters = 50_000 // gopdf's time grows with the square of a word's length
	maxPDFLetters  = 4_000_000
)

// maxPDFTime is how long tooBig may read. Var so tests need not wait it out.
var maxPDFTime = 10 * time.Second

// maxFormDepth is how deep gopdf follows forms drawn within forms.
const maxFormDepth = 10

// tooBig reports whether gopdf would take gigabytes or minutes to read r's pages, which it does not check itself.
// All pages count before the first is read, as gopdf looks through other pages too for a watermark.
func tooBig(r *gopdf.Reader) bool {
	if r.NumPage() > maxPDFPages {
		return true
	}
	until, letters := time.Now().Add(maxPDFTime), int64(0)
	for i := 1; i <= r.NumPage(); i++ {
		n, ok := pageLetters(r.Page(i), until)
		if letters += n; !ok || letters > maxPDFLetters {
			return true
		}
	}
	return false
}

// pageLetters returns the most letters gopdf may read from p, and false once p is past a page's limits or the time is
// past until. It follows a form (a piece of content with a name) every time it is drawn, forms within forms included,
// as gopdf reads it anew each time: a small page can draw gigabytes.
func pageLetters(p gopdf.Page, until time.Time) (letters int64, ok bool) {
	content := int64(0)
	within := func() bool {
		return content <= maxPageContent && letters <= maxPageLetters && time.Now().Before(until)
	}
	defer func() {
		if recover() != nil { // gopdf stops reading a broken page at the same place
			ok = within()
		}
	}()
	var draw func(stream, resources gopdf.Value, depth int)
	draw = func(stream, resources gopdf.Value, depth int) {
		if content += inflated(stream, maxPageContent-content); !within() {
			return
		}
		fonts, most := map[string]int64{}, int64(1) // letters one byte may turn into, by font and in any so far
		gopdf.Interpret(stream, func(stk *gopdf.Stack, op string) {
			var first gopdf.Value // operand, the last off the stack
			shown := int64(1)     // gopdf may add a break after a text
			for stk.Len() > 0 {
				first = stk.Pop()
				shown += textLen(first)
			}
			if !within() {
				return
			}
			switch op {
			case "Tf":
				name := first.Name()
				if _, seen := fonts[name]; !seen {
					fonts[name] = unfolds(resources.Key("Font").Key(name))
				}
				most = max(most, fonts[name])
			case "Tj", "TJ", "'", "\"":
				letters += shown * most
			case "Do":
				if x := resources.Key("XObject").Key(first.Name()); depth < maxFormDepth && x.Key("Subtype").Name() == "Form" {
					draw(x, x.Key("Resources"), depth+1)
				}
			}
		})
	}
	draw(p.V.Key("Contents"), p.Resources(), 0)
	return letters, within()
}

// textLen is how many bytes of text an operand holds: a string's, or those of an array's strings and the spaces between them.
func textLen(v gopdf.Value) int64 {
	n := int64(len(v.RawString()))
	for i := range v.Len() {
		n += int64(len(v.Index(i).RawString())) + 1
	}
	return n
}

// unfolds returns the most letters a byte of text in font may turn into: its ToUnicode map gives a ligature's letters
// for one code, and may give thousands.
func unfolds(font gopdf.Value) (most int64) {
	most = 1
	m := font.Key("ToUnicode")
	if m.Kind() != gopdf.Stream {
		return most
	}
	if inflated(m, maxPageContent) > maxPageContent {
		return maxPageLetters + 1 // no text fits the page
	}
	defer func() { _ = recover() }() // gopdf drops a broken map
	gopdf.Interpret(m, func(stk *gopdf.Stack, _ string) {
		for stk.Len() > 0 {
			v := stk.Pop()
			most = max(most, int64(len(v.RawString())/2)) // UTF-16
			for i := range v.Len() {
				most = max(most, int64(len(v.Index(i).RawString())/2))
			}
		}
	})
	return most
}

// inflated reads content streams through, without keeping them, and returns how many bytes they inflate to, or more than limit once past it.
func inflated(v gopdf.Value, limit int64) (n int64) {
	streams := []gopdf.Value{v}
	if v.Kind() == gopdf.Array {
		streams = streams[:0]
		for i := range v.Len() {
			streams = append(streams, v.Index(i))
		}
	}
	for _, s := range streams {
		rc := s.Reader()
		m, _ := io.Copy(io.Discard, io.LimitReader(rc, limit-n+1)) // a broken stream is gopdf's to report
		rc.Close()
		if n += m; n > limit {
			break
		}
	}
	return n
}

// pdfRow is one printed line of a page: words whose baselines lie within a few points of each other.
type pdfRow []gopdf.Word

// ParsePDF reads a bank statement. The empty password opens copy-protected files; a wrong one gives ErrPassword.
func ParsePDF(data []byte, password, author string) (st Statement, err error) {
	// gopdf recovers its parser's panics, but a broken file must not close the app through some other getter.
	defer func() {
		if p := recover(); p != nil {
			st, err = Statement{}, fail("не удалось прочитать PDF: %v", p)
		}
	}()
	r, err := gopdf.NewReaderEncrypted(bytes.NewReader(data), int64(len(data)), func() string {
		p := password
		password = "" // tried once; "" stops gopdf asking
		return p
	})
	if errors.Is(err, ErrPassword) {
		return Statement{}, err
	}
	if err != nil {
		return Statement{}, fail("не удалось прочитать PDF: %v", err)
	}
	if tooBig(r) {
		return Statement{}, fail("Файл слишком большой для выписки")
	}
	var pages [][]pdfRow
	for i := 1; i <= r.NumPage(); i++ {
		ws, err := r.Page(i).Words()
		if err != nil {
			return Statement{}, fail("не удалось прочитать PDF: %v", err)
		}
		var rows []pdfRow
		for _, w := range ws { // gopdf gives words top to bottom
			if n := len(rows); n > 0 && math.Abs(rows[n-1][0].Y-w.Y) <= 4 {
				rows[n-1] = append(rows[n-1], w)
			} else {
				rows = append(rows, pdfRow{w})
			}
		}
		pages = append(pages, rows)
	}
	if st, err = parseStatement(pages); err != nil {
		return Statement{}, err
	}
	for i := range st.Entries {
		st.Entries[i].Author = author
		st.Entries[i].Checked = "import"
	}
	ledger.FillImportIDs(st.Entries)
	return st, nil
}

// bank is one bank's statement layout. Statements are checked against their own totals, so a layout read wrong
// fails the import instead of filing wrong entries.
type bank struct {
	name, marker    string         // marker: a word only this bank's statements print
	margin          float64        // words left of it are not the table (KBank prints its form code upright there)
	date            string         // layout of the date that opens a transaction line
	desc, details   [2]float64     // x ranges of the two text columns, which may wrap onto the lines below; details may be none
	figures         [2]float64     // x range of the amount and, unless signed, the balance after it
	bare            string         // the kind of an amount printed without a sign ("+" is income, "-" expense); "": no signs, the balance tells
	opening         string         // description on the line with the balance to start from, when unsigned
	block           float64        // VTB centres a transaction's text on its line: rows closer than this are its text, above it too
	currency, total *regexp.Regexp // the account's currency, a code or one of currencyNames; a total per kind: kind, n (if printed)
	// and sum, or where the bank prints none (Halva), the balance at the period's start and end
	holder, account *regexp.Regexp // the holder's name and account number over the statement's lines, to tell payments within the family
	// the shop or company a payment's note names; the group is empty where a transfer, cash or an ATM stands in its place.
	// An entry does not say which bank it came from, so every bank's pattern is tried on a note.
	shop *regexp.Regexp
	// the person on the other side of a transfer, by their name and any digits of their account; nil where the bank names
	// none, or no more than a first name, as Sber
	person *regexp.Regexp
}

var banks = []bank{
	{name: "KBank", marker: "Eff.Date", margin: 60, date: "02-01-06",
		desc: [2]float64{120, 205}, details: [2]float64{400, math.Inf(1)}, figures: [2]float64{0, 400}, opening: "Beginning Balance",
		currency: regexp.MustCompile(`Eff\.Date \(([A-Z]{3})\)`),
		total:    regexp.MustCompile(`Total (?P<kind>Withdrawal|Deposit) (?P<n>\d+) Items (?P<sum>[\d,]+\.\d\d)`),
		holder:   regexp.MustCompile(`(?m)^Account (\S+ \S+.*?) Reference Code`), account: regexp.MustCompile(`Account Number ([\d-]+)`),
		shop: regexp.MustCompile(`^(?:Debit Card Spending: Ref Code|Payment: Paid for Ref) [A-Z]*\d+ (.+)`), person: masked},
	{name: "Bangkok Bank", marker: "Chq.No.", date: "02/01/06",
		desc: [2]float64{55, 230}, details: [2]float64{430, math.Inf(1)}, figures: [2]float64{0, 430}, opening: "B/F",
		currency: regexp.MustCompile(`Currency ([A-Z]{3})`),
		total:    regexp.MustCompile(`Total No\. of (?P<kind>Debits|Credits) (?P<n>\d+) .*Amount (?P<sum>[\d,]+\.\d\d)`),
		holder:   regexp.MustCompile(`Name (\S+ \S+.*?) \S*Account No\.`), account: regexp.MustCompile(`Account No\. ([\d-]+)`),
		// "mPhone", an ATM and the like are the channel paid through, "-" is nothing
		shop: regexp.MustCompile(`^(?:PMT FOR GOODS|BILL PAYMENT): (?:ATM .*|AUTO|INTERNET|([^-a-z][^a-z]*))$`)},
	{name: "Банк «Санкт-Петербург»", marker: "044030790", date: "02.01.2006", // its BIK
		desc: [2]float64{90, 265}, details: [2]float64{265, 505}, figures: [2]float64{505, math.Inf(1)}, bare: ledger.Income,
		currency: regexp.MustCompile(`Сумма \(([A-Z]{3})\)`),
		total:    regexp.MustCompile(`^(?P<kind>Поступление|Списание) -?(?P<sum>[\d ]+\.\d\d)$`),
		holder:   regexp.MustCompile(`(?m)^ПАО "БАНК "САНКТ-ПЕТЕРБУРГ" \d+ / \d+ (\S+ \S+.*)$`), // the footer: bank, page, full name
		account:  regexp.MustCompile(`(?m)^Счёт: ([\d ]*\d) Входящий`),
		// Then a card payment's city, which may be two words after a shop in capitals ("MAKRO Chiang Mai, TH"), or the account
		// of a company or sole trader: a person's starts with 40817.
		shop:   regexp.MustCompile(`^([^a-z:]+|[^:]+) (?:(?:[A-Z][a-z][^:,]*|\S+), [A-Z]{2}: Покупка товара|40(?:[567]\d\d|802)\d{15}: )`),
		person: regexp.MustCompile(`^(?P<name>[^:]+) (408(?:17|20)\d{15}): `)},
	// Sber prints the category on the transaction's line and the description on a dated line under it.
	{name: "Сбербанк", marker: "www.sberbank.ru", date: "02.01.2006",
		desc: [2]float64{150, 370}, figures: [2]float64{370, 490}, bare: ledger.Expense,
		currency: regexp.MustCompile(`^Валюта (.+)$`),
		total:    regexp.MustCompile(`(?P<kind>Пополнение|Списание) (?P<sum>[\d ]+,\d\d)$`),
		holder:   regexp.MustCompile(`(?m)^Владелец счёта\n(\S+ \S+.*)$`), account: regexp.MustCompile(`Номер счёта ([\d ]*\d)`),
		// transfers, cash and purchases end alike, and "Перевод для П. Пётр" is a person
		shop: regexp.MustCompile(`^(?:(?:Перевод|Выдача|Внесение|Прочие операции)[^:]*: |[^:]+: ([^а-яё]+)\. Операция по карте)`)},
	// VTB: the other side's name, then what the bank says; amounts in in and out columns, the other one zero.
	{name: "ВТБ", marker: "счета/карты", date: "02.01.2006", block: 10,
		desc: [2]float64{499, math.Inf(1)}, details: [2]float64{385, 499}, figures: [2]float64{237, 385}, bare: ledger.Income,
		currency: regexp.MustCompile(`^Номер счёта \d+ \(([A-Z]{3})\)$`),
		total:    regexp.MustCompile(`(?P<kind>Поступления|Расходные операции) (?P<sum>\d+\.\d\d) [A-Z]{3}$`),
		holder:   regexp.MustCompile(`(?m)^(\S+ \S+.*)\nНомер счёта `), account: regexp.MustCompile(`Номер счёта (\d+)`),
		// then the country
		shop:   regexp.MustCompile(`^Оплата товаров и услуг\. (.+?)\. [А-ЯЁ]{2}[А-ЯЁ ]*\.`),
		person: regexp.MustCompile(`^(?P<name>[А-ЯЁ-]+(?: [А-ЯЁ-]+){1,3}): Перевод`)},
	// Halva prints the time under the date, and no totals: its own money at the period's start and end instead.
	// shortcut: own money only, so a statement with a purchase on credit fails; read the borrowed column when one shows up.
	{name: "Совкомбанк «Халва»", marker: `"Халва"`, date: "02.01.2006",
		desc: [2]float64{440, 530}, figures: [2]float64{80, 160}, bare: ledger.Expense,
		currency: regexp.MustCompile(`Сумма операции \((руб)\.\)`),
		total:    regexp.MustCompile(`^Остаток (?:(?P<start>\d[\d ]*?,\d\d)|на (?P<end>\d[\d ]*?,\d\d)) `),
		holder:   regexp.MustCompile(`(?m)^Клиент:.*\n(\S+ \S+.*?) \d\d\.\d\d\.\d{4} `), account: regexp.MustCompile(`(?m)^Клиент:.*\n.* (\d{20})$`),
		shop: regexp.MustCompile(`^(?:Покупка|Оплата услуг) \((.+)\)`)},
}

var (
	figure = regexp.MustCompile(`^[\d,]+\.\d\d$`)
	zero   = regexp.MustCompile(`^0(?:[.,]00)?$`)
	kinds  = map[string]string{
		"Withdrawal": ledger.Expense, "Debits": ledger.Expense, "Списание": ledger.Expense, "Расходные операции": ledger.Expense,
		"Deposit": ledger.Income, "Credits": ledger.Income, "Поступление": ledger.Income, "Пополнение": ledger.Income, "Поступления": ledger.Income,
	}
	currencyNames = map[string]string{"Российский рубль": "RUB", "Доллар США": "USD", "руб": "RUB"}
)

// BankNames names the banks whose statements ParsePDF reads, for the picker's hint.
func BankNames() string {
	names := make([]string, len(banks))
	for i, b := range banks {
		names[i] = b.name
	}
	return strings.Join(names, ", ")
}

// bankShop is the shop or company a bank's note names, "" if none.
func bankShop(note string) string {
	for _, b := range banks {
		if m := b.shop.FindStringSubmatch(note); m != nil {
			return m[1]
		}
	}
	return ""
}

// Shop is what a note groups by: the shop a bank's note names, else the note itself. Words that carry a reference code,
// card mask or account number (4+ digits) go, so a month of imports groups by shop rather than by purchase; in a shop
// the bank names only numbers do, as "YANDEX*4121*GO" is a name. A note with nothing else stays whole.
func Shop(note string) string {
	words := strings.Fields(bankShop(note))
	named := len(words) > 0
	if !named {
		words = strings.Fields(note)
	}
	var kept []string
	for _, w := range words {
		digits := 0
		for _, r := range w {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits < 4 || named && strings.ContainsFunc(w, unicode.IsLetter) {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		return strings.Join(words, " ")
	}
	return strings.Join(kept, " ")
}

// ShopKey is how notes group: Shop in any letter case and with ё as е.
func ShopKey(note string) string { return fold(Shop(note)) }

func fold(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ё", "е") }

// chainKey is ShopKey without the outlet's number at its end: every "LUKOIL AZS 77" sells fuel.
func chainKey(note string) string {
	words := strings.Fields(ShopKey(note))
	for len(words) > 1 && strings.Trim(words[len(words)-1], "0123456789") == "" {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// titles stand before a name in one statement and not in another.
var titles = regexp.MustCompile(`(^| )(?:mr|mrs|ms|miss)\.? `)

// OtherSide tells what a note names, its shop or, in a bank's transfer, the person: "" for both in a note typed by hand
// and in one that names nobody. key is the same in all notes of a shop, typed ones too, whatever the outlet, or of a
// person: the name with the digits of the account, as KBank cuts names short and two people may get one.
func OtherSide(note string) (shop, person, key string) {
	if shop = bankShop(note); shop != "" {
		return shop, "", chainKey(note)
	}
	for _, b := range banks {
		if b.person == nil {
			continue
		}
		if m := b.person.FindStringSubmatch(note); m != nil {
			untitled := func(s string) string { return strings.TrimSpace(titles.ReplaceAllString(fold(s), "$1")) }
			return "", untitled(m[b.person.SubexpIndex("name")]), untitled(strings.Join(m[1:], " "))
		}
	}
	return "", "", chainKey(note)
}

// AsPrinted returns es with the bank's own note in place of a person's words where it names a shop or a person, so that a
// payment is known by it whatever it is called now. Where it names nobody, a person's words may tell more. An entry typed
// by hand keeps its note: that its payment is the one it was matched with is a guess (WithCategories).
func AsPrinted(es []ledger.Entry) []ledger.Entry {
	out := slices.Clone(es)
	for i, e := range out {
		if e.Bank == "" || e.Matched() {
			continue // nearly all: years of them are read on every edit
		}
		if shop, person, _ := OtherSide(e.Bank); shop != "" || person != "" {
			out[i].Note = e.Bank
		}
	}
	return out
}

// parseStatement reads the statement of whichever bank in banks printed it.
func parseStatement(pages [][]pdfRow) (st Statement, err error) {
	words := slices.Concat(slices.Concat(pages...)...)
	i := slices.IndexFunc(banks, func(b bank) bool {
		return slices.ContainsFunc(words, func(w gopdf.Word) bool { return w.S == b.marker })
	})
	if i < 0 {
		return Statement{}, fail("неизвестная выписка: читаю PDF только от %s", BankNames())
	}
	b := banks[i]
	type count struct{ n, sum int64 }
	type tx struct {
		e             ledger.Entry
		desc, details []string // a piece per printed line
	}
	want, got, ends := map[string]count{}, map[string]count{}, map[string]int64{}
	var txs []tx
	var lines []string // the holder and account may sit under their labels
	currency, balance := "", int64(-1)
	for _, rows := range pages {
		last, y := -1, 0.0 // the transaction on the line above, whose text may wrap onto this one, and that line's Y
		var lead tx        // VTB: text on the lines above the next transaction's
		for _, row := range rows {
			row = slices.DeleteFunc(row, func(w gopdf.Word) bool { return w.X < b.margin })
			if len(row) == 0 {
				continue
			}
			in := func(r [2]float64, w gopdf.Word) bool { return w.X >= r[0] && w.X < r[1] }
			col := func(r [2]float64) string {
				var s []string
				for _, w := range row {
					if in(r, w) {
						s = append(s, w.S)
					}
				}
				return strings.Join(s, " ")
			}
			line := col([2]float64{0, math.Inf(1)})
			lines = append(lines, line)
			bad := fail("непонятная строка выписки: %s", line)
			// Text wraps only onto lines right under it (9–12pt down), not onto a footer further down.
			prev, near := last, y-row[0].Y < 15
			if b.block > 0 {
				near = y-row[0].Y < b.block
			}
			last, y = -1, row[0].Y
			if !near {
				lead = tx{}
			}
			text := !slices.ContainsFunc(row, func(w gopdf.Word) bool { return !in(b.desc, w) && !in(b.details, w) })
			date, dateErr := time.Parse(b.date, row[0].S)
			dated := dateErr == nil && row[0].X < 100
			switch m := b.total.FindStringSubmatch(line); {
			case m != nil && b.total.SubexpIndex("start") >= 0:
				for _, end := range []string{"start", "end"} {
					if s := m[b.total.SubexpIndex(end)]; s != "" {
						if ends[end], err = statementAmount(s); err != nil {
							return Statement{}, bad
						}
					}
				}
			case m != nil:
				c, err := count{n: -1}, error(nil) // n -1: the bank prints no count, only the sum is checked
				if i := b.total.SubexpIndex("n"); i >= 0 {
					c.n, err = strconv.ParseInt(m[i], 10, 64)
				}
				sum, err2 := statementAmount(m[b.total.SubexpIndex("sum")])
				if err != nil || err2 != nil {
					return Statement{}, bad
				}
				c.sum = sum
				want[kinds[m[b.total.SubexpIndex("kind")]]] = c
			case b.currency.MatchString(line):
				currency = b.currency.FindStringSubmatch(line)[1]
				if code, ok := currencyNames[currency]; ok {
					currency = code
				}
			// Without an amount, a line keeps only its text: under Sber's a second date and a code, under Halva's the time.
			case prev >= 0 && near && (col(b.figures) == "" || text):
				t := &txs[prev]
				if dated { // Sber's description under its category
					t.desc[len(t.desc)-1] += ":"
				}
				t.desc, t.details = append(t.desc, col(b.desc)), append(t.details, col(b.details))
				last = prev
			case dated:
				t := tx{e: ledger.Entry{Date: date.Format(time.DateOnly), Category: other, Currency: currency},
					desc: append(lead.desc, col(b.desc)), details: append(lead.details, col(b.details))}
				lead = tx{}
				figures := col(b.figures)
				if b.bare != "" {
					// One amount, its groups maybe words: VTB's in and out columns also print a zero and the currency.
					fs := slices.DeleteFunc(strings.Fields(figures), func(s string) bool {
						return zero.MatchString(s) || !strings.ContainsAny(s, "0123456789")
					})
					figures = strings.Join(fs, " ")
					if figures == "" { // Halva dates its credit limits too; a transaction skipped so fails the totals
						break
					}
					amount, err := ledger.RU.Parse(strings.TrimLeft(figures, "+-")) // RU reads "2 500.00" and "2 500,00"
					if err != nil {
						return Statement{}, bad
					}
					t.e.Amount, t.e.Kind = amount, b.bare
					switch figures[0] {
					case '+':
						t.e.Kind = ledger.Income
					case '-':
						t.e.Kind = ledger.Expense
					}
				} else {
					// The amount, then the balance: right-aligned, so where they start moves with their length.
					fs := slices.DeleteFunc(strings.Fields(figures), func(s string) bool { return !figure.MatchString(s) })
					if len(fs) == 0 {
						return Statement{}, bad
					}
					after, err := statementAmount(fs[len(fs)-1])
					if err != nil {
						return Statement{}, bad
					}
					if t.desc[0] == b.opening {
						balance = after
						continue
					}
					if len(fs) != 2 {
						return Statement{}, bad
					}
					if t.e.Amount, err = ledger.EN.Parse(fs[0]); err != nil {
						return Statement{}, bad
					}
					switch {
					case balance >= 0 && balance-t.e.Amount == after:
						t.e.Kind = ledger.Expense
					case balance >= 0 && balance+t.e.Amount == after:
						t.e.Kind = ledger.Income
					default:
						return Statement{}, fail("%s: сумма не сходится с остатком", col([2]float64{0, b.desc[0]}))
					}
					balance = after
				}
				txs, last = append(txs, t), len(txs)
				c := got[t.e.Kind]
				got[t.e.Kind] = count{c.n + 1, c.sum + t.e.Amount}
			case b.block > 0 && text:
				lead.desc, lead.details = append(lead.desc, col(b.desc)), append(lead.details, col(b.details))
			default:
				lead = tx{}
			}
		}
	}
	all := strings.Join(lines, "\n")
	if m := b.holder.FindStringSubmatch(all); m != nil {
		st.Holder = m[1]
	}
	if m := b.account.FindStringSubmatch(all); m != nil {
		st.Account = strings.NewReplacer("-", "", " ", "").Replace(m[1]) // the account patterns allow only these
	}
	if !slices.Contains(ledger.Currencies, currency) {
		return Statement{}, fail("валюта — одна из %s", strings.Join(ledger.Currencies, ", "))
	}
	mismatch := fail("итоги выписки не сходятся с операциями, ничего не загружено")
	if b.total.SubexpIndex("start") >= 0 {
		start, ok1 := ends["start"]
		end, ok2 := ends["end"]
		if !ok1 || !ok2 || end-start != got[ledger.Income].sum-got[ledger.Expense].sum {
			return Statement{}, mismatch
		}
	} else {
		for _, kind := range []string{ledger.Expense, ledger.Income} {
			w, g := want[kind], got[kind]
			if _, ok := want[kind]; !ok || w.sum != g.sum || w.n >= 0 && w.n != g.n {
				return Statement{}, mismatch
			}
		}
	}
	join := func(parts []string) string {
		return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " ")
	}
	for _, t := range txs {
		// Bank Saint Petersburg and VTB open the note with the other side's name, which tells transfers within the family.
		switch d, s := join(t.desc), join(t.details); {
		case b.details == [2]float64{}: // one text column (Sber, Halva)
			t.e.Note = d
		case d == "": // VTB names no other side for a purchase
			t.e.Note = s
		default:
			t.e.Note = d + ": " + s
		}
		st.Entries = append(st.Entries, t.e)
	}
	return st, nil
}

// statementAmount reads "1,234.56" or "1 234,56", zero included: a balance or a total can be nothing.
// Statements print two decimals, so a comma before them never reads as EN.
func statementAmount(s string) (int64, error) {
	if s != "" && strings.Trim(s, "0., ") == "" {
		return 0, nil
	}
	if n, err := ledger.EN.Parse(s); err == nil {
		return n, nil
	}
	return ledger.RU.Parse(s)
}
