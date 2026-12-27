package ui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// period is how far back from the month on screen the search and a category's window look.
type period int

const (
	periodMonth period = iota // the month on screen alone
	periodYear                // the 12 months up to it
	periodAll                 // all there is, later months too
)

func periodNames() []string {
	return []string{tr("Месяц"), tr("12 месяцев"), tr("Всё время")}
}

// entriesOver are the live entries of p, the newest first.
func (u *ui) entriesOver(p period) ([]ledger.Entry, error) {
	switch p {
	case periodMonth:
		return u.entries, nil
	case periodAll:
		return u.store.Entries()
	}
	first := u.month.AddDate(0, -11, 0)
	es, err := u.store.Month(u.month.Format("2006"))
	if err == nil && first.Year() < u.month.Year() {
		var before []ledger.Entry
		before, err = u.store.Month(first.Format("2006"))
		es = append(es, before...)
	}
	from, to := first.Format("2006-01"), u.month.AddDate(0, 1, 0).Format("2006-01")
	return slices.DeleteFunc(es, func(e ledger.Entry) bool { return e.Date < from || e.Date >= to }), err
}

// window are the first and the last day that es, all entries of p, stand for, in whole months: from the first with an
// entry, so a family that began in May is not averaged over a year. A year mistyped as 0202 does not stretch it.
func (u *ui) window(p period, es []ledger.Entry) (from, to time.Time) {
	from, to = u.month, u.month
	if p == periodAll {
		to = monthOf(now())
	}
	first, last := now().AddDate(-50, 0, 0).Format(time.DateOnly), now().AddDate(10, 0, 0).Format(time.DateOnly)
	es = slices.DeleteFunc(slices.Clone(es), func(e ledger.Entry) bool { return e.Date < first || e.Date > last })
	if len(es) > 0 {
		if d, err := time.ParseInLocation(time.DateOnly, es[len(es)-1].Date, time.Local); err == nil {
			from = monthOf(d)
		}
		if d, err := time.ParseInLocation(time.DateOnly, es[0].Date, time.Local); err == nil && p == periodAll && d.After(to) {
			to = monthOf(d)
		}
	}
	return from, to.AddDate(0, 1, -1)
}

// newHints are searches of the kinds one would not guess, to tap.
func (u *ui) newHints() fyne.CanvasObject {
	last := monthOf(now()).AddDate(0, -1, 0)
	var row []fyne.CanvasObject
	for _, h := range []string{tr("больше 10 000"), tr("до 300"), tr("выходные"), "1–10 " + tr(monthShort[last.Month()-1])} {
		t := newSectionName(h, func() { u.search.SetText(h) })
		t.text.Color, t.bg.FillColor = colorNameAccent, themeColor(theme.ColorNameInputBackground)
		row = append(row, t)
	}
	return inset(container.New(layout.NewRowWrapLayout(), row...))
}

// candidate is an entry as the search compares it, worked out once for a period, not at each letter.
type candidate struct {
	e      ledger.Entry
	text   string // its note, shop, category as shown and author, folded, a line each
	bare   string // the words of text, see bare, but not of a preset: its topics say what that is about
	stems  string // bare without the endings, a space around each word
	topics topicSet
	worth  ledger.Worth
}

func newCandidate(e ledger.Entry, w ledger.Worth) candidate {
	said := []string{e.Note, importer.Shop(e.Note), e.Author, categoryName(e.Category)}
	text := fold(strings.Join(said, "\n"))
	if isPreset(e.Category) {
		said = said[:3]
	}
	words := bare(strings.Join(said, " "))
	return candidate{e: e, text: text, bare: words, stems: " " + strings.Join(stems(words), " ") + " ", topics: topicsAbout(e), worth: w}
}

func (u *ui) candidates(es []ledger.Entry) ([]candidate, error) {
	worths, err := u.store.Worths(es)
	if err != nil {
		return nil, err
	}
	out := make([]candidate, len(es))
	for i, e := range es {
		out[i] = newCandidate(e, worths[i])
	}
	return out, nil
}

// sumOf is what those of cs of kind come to in RUB, and how many of them have no rate for it yet.
func sumOf(cs []candidate, kind string) (sum float64, missing int) {
	for _, c := range cs {
		if c.e.Kind != kind {
			continue
		}
		sum += c.worth.RUB
		if c.worth.RUB == 0 {
			missing++
		}
	}
	return sum, missing
}

// query is what a search asks for: every word, and an amount and days if it names any.
type query struct {
	text     string   // all of it, folded: an entry that says just that is found whatever else it means
	words    [][]word // what is left of it for words: one of each, "врачи и аптеки" being two of one
	min, max int64    // in kopecks, both counted in, 0 for no limit
	limits   string   // the same in words, to show how it was understood: "больше 500,00 ₽"
	from, to string   // the days, "2006-01-02", both counted in, "" for any
}

// begin and end stand for a side of the days left open: "с 5 декабря", "до 2025".
const begin, end = "0000-01-01", "9999-12-31"

// word is one word of a query. An entry has it in its text or in what the word means.
type word struct {
	text    string
	forms   []string // its stem, in any case
	topics  topicSet
	kind    string // "расходы" or "доходы"
	weekend bool
	whole   bool // a number or a month left over: its letters in a bank's note are no answer
}

// matches reports whether c is what q asks for, and whether that is only a guess by the shop of an entry in "Прочее".
func (q *query) matches(c candidate) (ok, guess bool) {
	if len(q.words) > 0 && strings.Contains(q.text, " ") && strings.Contains(c.text, q.text) {
		return true, false
	}
	if q.from != "" && (c.e.Date < q.from || c.e.Date > q.to) {
		return false, false
	}
	if q.limits != "" {
		// One without any rate to compare by stays, named as left out of the sum.
		if v := int64(math.Round(100 * c.worth.Guess)); v != 0 && (v < q.min || q.max > 0 && v > q.max) {
			return false, false
		}
	}
	for _, words := range q.words {
		has, sure := anyOf(words, c)
		if !has {
			return false, false
		}
		guess = guess || !sure
	}
	return true, guess
}

// anyOf reports whether c has one of words, and whether that is more than a guess.
func anyOf(words []word, c candidate) (has, sure bool) {
	for _, w := range words {
		switch {
		case w.kind == c.e.Kind, w.weekend && onWeekend(c.e.Date), w.in(c):
			return true, true
		case w.topics&c.topics != 0:
			has, sure = true, sure || c.e.Category != other
		}
	}
	return has, sure
}

// in reports whether the text of c has w. A word with a meaning must stand there whole, in any case, or start a word: its
// letters inside another are no sport in "Транспорт" and no tax in "Taxi".
func (w word) in(c candidate) bool {
	if w.whole {
		return strings.Contains(c.bare, " "+w.text+" ")
	}
	if w.topics == 0 && w.kind == "" && !w.weekend {
		return strings.Contains(c.text, w.text)
	}
	return utf8.RuneCountInString(w.text) >= 4 && strings.Contains(c.bare, " "+w.text) ||
		slices.ContainsFunc(w.forms, func(f string) bool { return strings.Contains(c.stems, " "+f+" ") })
}

func onWeekend(date string) bool {
	d, err := time.Parse(time.DateOnly, date)
	return err == nil && weekend(d.Weekday())
}

// monthWords are how a month is written: by its name, of it, in it, short, in English and short.
var monthWords = [12][]string{
	{"январь", "января", "январе", "янв", "january", "jan"},
	{"февраль", "февраля", "феврале", "фев", "february", "feb"},
	{"март", "марта", "марте", "мар", "march", "mar"},
	{"апрель", "апреля", "апреле", "апр", "april", "apr"},
	{"май", "мая", "мае", "май", "may", "may"},
	{"июнь", "июня", "июне", "июн", "june", "jun"},
	{"июль", "июля", "июле", "июл", "july", "jul"},
	{"август", "августа", "августе", "авг", "august", "aug"},
	{"сентябрь", "сентября", "сентябре", "сен", "september", "sep"},
	{"октябрь", "октября", "октябре", "окт", "october", "oct"},
	{"ноябрь", "ноября", "ноябре", "ноя", "november", "nov"},
	{"декабрь", "декабря", "декабре", "дек", "december", "dec"},
}

// monthNamed is the month s names, 0 for none.
func monthNamed(s string) time.Month {
	return time.Month(1 + slices.IndexFunc(monthWords[:], func(names []string) bool { return slices.Contains(names, s) }))
}

// little words join the others and are not looked for: "бензин за 2025".
var little = strings.Fields("в во на за и или с со по от до для у к о из весь все in on at for from to of and or the by with all up over")

// What a query says other than words, over text with a double space between words, as each match takes one from both sides.
var (
	daysRE   = regexp.MustCompile(`(?:^|\s)(?:(?:с|со|from)\s+)?(\d{1,2})(?:\s+(\p{L}+))?(?:\s+(20\d\d))?` + tillRE + `(\d{1,2})\s+(\p{L}+)(?:\s+(20\d\d))?(?:\s|$)`)
	monthsRE = regexp.MustCompile(`(?:^|\s)(?:(?:с|со|from)\s+)?(\p{L}+)(?:\s+(20\d\d))?` + tillRE + `(\p{L}+)(?:\s+(20\d\d))?(?:\s|$)`)
	yearsRE  = regexp.MustCompile(`(?:^|\s)(?:(?:с|со|from)\s+)?(20\d\d)` + tillRE + `(20\d\d)(?:\s|$)`)
	dayRE    = regexp.MustCompile(`(?:^|\s)` + sideRE + `(\d{1,2})\s+(\p{L}+)(?:\s+(20\d\d))?(?:\s|$)`)
	monthRE  = regexp.MustCompile(`(?:^|\s)` + sideRE + `(\p{L}+)(?:\s+(20\d\d))?(?:\s|$)`)
	yearRE   = regexp.MustCompile(`(?:^|\s)` + sideRE + `(20\d\d)(?:\s|$)`)
	ofYearRE = regexp.MustCompile(`(20\d\d)\s*г(?:\.|од\p{L}*)?(\s|$)`) // "2025 год", "2025 г."
	everRE   = regexp.MustCompile(`(?:^|\s)(?:все\s+время|all\s+time)(?:\s|$)`)
	thisRE   = regexp.MustCompile(`(прошл\p{L}+|last|эт(?:от|ом|ого)|this)\s+(?:год|года|году|year)(\s|$)`)
	lastRE   = regexp.MustCompile(`(?:^|\s)` + sideRE + `(?:за\s+(?:весь\s+|последни\p{L}+\s+)?|for\s+(?:(?:a|the)\s+)?|(прошл\p{L}+|last|эт(?:от|ом|ого)|this)\s+)(?:(\d{1,2})\s+)?(год|года|лет|years?|мес|месяц|месяца|месяцев|месяце|months?)(?:\s|$)`)
	amountRE = regexp.MustCompile(`(?:^|\s)((?:не|not|no)\s+)?(больше|более|свыше|дороже|от|меньше|менее|дешевле|до|over|above|more\s+than|at\s+least|from|to|under|below|less\s+than|at\s+most|up\s+to|>=|<=|>|<)(?:\s+чем)?\s*(\d{1,3}(?:(?:\s+|[.,])\d{3})+(?:[.,]\d{1,2})?|\d+(?:[.,]\d{1,2})?)\s*(к|k|тыс\p{L}*)?\s*(₽|р|руб\p{L}*|rub)?\.?(?:\s|$)`)
)

// sideRE is what leaves one side of a single date open, tillRE what stands between two; "и" does only between neighbours.
const (
	sideRE = `(?:(с|со|from|since|после|after|до|before|по|to|till|until)\s+)?`
	tillRE = `(\s*[-–—]|\s+(?:по|до|to|till|и|and)\s)\s*`
)

// parseQuery reads what someone typed into the search: "такси больше 1000 3–12 октября". names are the categories of
// several words, each a word of its own there: the "и" of "Дом и быт" joins nothing.
func parseQuery(s string, names []string) (q query) {
	q.text = strings.Join(strings.Fields(fold(s)), " ")
	rest := " " + q.text + " "
	for _, c := range names {
		for _, name := range []string{fold(c), fold(categoryName(c))} {
			if strings.Contains(rest, " "+name+" ") {
				rest = strings.Replace(rest, " "+name+" ", "  ", 1)
				w := word{text: name}
				for i, t := range topics {
					if t.home == c {
						w.topics |= 1 << i
					}
				}
				q.words = append(q.words, []word{w})
			}
		}
	}
	rest = ofYearRE.ReplaceAllString(strings.ReplaceAll(rest, " ", "  "), "$1$2")
	rest = thisRE.ReplaceAllStringFunc(rest, func(m string) string { // "октябрь прошлого года" is "октябрь 2025"
		year := now().Year()
		if strings.HasPrefix(m, "прошл") || strings.HasPrefix(m, "last") {
			year--
		}
		return strconv.Itoa(year) + " "
	})
	var take func(re *regexp.Regexp, use func(m []string) bool)
	take = func(re *regexp.Regexp, use func(m []string) bool) { // cuts out of rest what use understood
		for _, m := range re.FindAllStringSubmatch(rest, -1) {
			if use(m) {
				rest = strings.Replace(rest, m[0], "  ", 1)
				take(re, use) // anew: m may have taken the space the next one starts with
				return
			}
		}
	}
	set := func(side string, from, to time.Time) bool { // one term of days to a query: a second one stays a word and is named as not found
		q.from, q.to = from.Format(time.DateOnly), to.Format(time.DateOnly)
		switch side {
		case "с", "со", "from", "since":
			q.to = end
		case "после", "after":
			q.from, q.to = to.AddDate(0, 0, 1).Format(time.DateOnly), end
		case "до", "before":
			q.from, q.to = begin, from.AddDate(0, 0, -1).Format(time.DateOnly)
		case "по", "to", "till", "until":
			q.from = begin
		}
		return true
	}
	term := func(side, d1, m1, y1, d2, m2, y2 string) bool {
		from, to, ok := days(d1, m1, y1, d2, m2, y2)
		return ok && q.from == "" && set(side, from, to)
	}
	next := func(between string, a, b int) bool {
		return !slices.Contains([]string{"и", "and"}, strings.TrimSpace(between)) || b == a+1
	}
	take(daysRE, func(m []string) bool {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[5])
		return next(m[4], a, b) && term("", m[1], m[2], m[3], m[5], m[6], m[7])
	})
	take(monthsRE, func(m []string) bool {
		return next(m[3], int(monthNamed(m[1]))%12, int(monthNamed(m[4]))) && term("", "1", m[1], m[2], "", m[4], m[5])
	})
	take(yearsRE, func(m []string) bool {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[3])
		return next(m[2], a, b) && term("", "1", "янв", m[1], "31", "дек", m[3])
	})
	take(dayRE, func(m []string) bool { return term(m[1], m[2], "", "", m[2], m[3], m[4]) })
	take(everRE, func([]string) bool {
		if q.from == "" {
			q.from, q.to = begin, end
		}
		return true
	})
	take(lastRE, func(m []string) bool {
		from, to := lastDays(m[2], m[3], m[4])
		return q.from == "" && set(m[1], from, to)
	})
	take(amountRE, func(m []string) bool {
		op := strings.Join(strings.Fields(m[2]), " ")
		n, err := num().Parse(m[3])
		if err != nil || m[4]+m[5] == "" && slices.Contains(little, op) && m[3] > "2010" && m[3] <= now().Format("2006") && len(m[3]) == 4 {
			return false // "до 2025" is a year, "до 2000" a sum
		}
		if m[4] != "" {
			n *= 1000
		}
		over := slices.Contains([]string{"больше", "более", "свыше", "дороже", "от", "over", "above", "more than", "at least", "from", ">", ">="}, op)
		with := slices.Contains([]string{"от", "до", "from", "to", "at least", "at most", "up to", ">=", "<="}, op) // n itself too
		if m[1] != "" {                                                                                             // "не больше" is up to n
			over, with = !over, !with
			op = strings.TrimSpace(m[1]) + " " + op
		}
		switch {
		case over && with:
			q.min = n
		case over:
			q.min = n + 1
		case with:
			q.max = n
		default:
			q.max = max(n-1, 1)
		}
		q.limits = details(q.limits, op+" "+rub(float64(n)/100))
		return true
	})
	month, side := "", "" // named without a year, which may stand elsewhere
	take(monthRE, func(m []string) bool {
		n := monthNamed(m[2])
		if n == 0 || m[1]+m[3] == "" && m[2] == monthWords[n-1][1] || !term(m[1], "1", "", "", "", m[2], m[3]) { // "мая" alone may be a name
			return false
		}
		if m[3] == "" {
			month, side = m[2], m[1]
		}
		return true
	})
	take(yearRE, func(m []string) bool {
		if month != "" {
			q.from = ""
			ok := term(side, "1", "", "", "", month, m[2])
			month = ""
			return ok
		}
		return term(m[1], "1", "янв", "", "31", "дек", m[2])
	})
	or, listed := false, false // what stands before a word: "и" or a comma
	typed := strings.Fields(rest)
	for _, t := range typed {
		if slices.Contains(little, t) {
			or = or || slices.Contains([]string{"и", "или", "and", "or"}, t)
			continue
		}
		w, i := newWord(strings.TrimRight(t, ",")), len(q.words)-1
		w.whole = q.from+q.limits != "" && (monthNamed(w.text) != 0 || strings.Trim(w.text, "0123456789") == "")
		var before word
		if i >= 0 {
			before = q.words[i][0]
		}
		if i >= 0 && !w.whole && (or && (w.kind == "") == (before.kind == "") || listed && w.topics != 0 && before.topics != 0) {
			q.words[i] = append(q.words[i], w)
		} else {
			q.words = append(q.words, []word{w})
		}
		or, listed = false, strings.HasSuffix(t, ",")
	}
	if len(q.words) == 0 && q.from+q.limits == "" { // nothing but little words: they are what is looked for
		for _, t := range typed {
			q.words = append(q.words, []word{{text: t}})
		}
	}
	return q
}

// newWord is a folded word with what it means besides its letters.
func newWord(s string) word {
	w := word{text: s, forms: forms(bare(s)), topics: topicsOf(s)}
	w.weekend = strings.HasPrefix(s, "выходн") || strings.HasPrefix(s, "weekend")
	for _, f := range w.forms {
		switch f {
		case "расход", "трат", "expense":
			w.kind = ledger.Expense
		case "доход", "income":
			w.kind = ledger.Income
		}
	}
	return w
}

// lastDays are the days of "прошлый месяц", "этот месяц" or, without which or with n, that many months or years up to this
// month: "за год", "за 3 месяца".
func lastDays(which, n, unit string) (from, to time.Time) {
	this := monthOf(now())
	months, _ := strconv.Atoi(n)
	if months == 0 && (strings.HasPrefix(which, "прошл") || which == "last") {
		return this.AddDate(0, -1, 0), this.AddDate(0, 0, -1)
	}
	months = max(months, 1)
	if !strings.HasPrefix(unit, "м") && !strings.HasPrefix(unit, "m") {
		months *= 12
	}
	return this.AddDate(0, 1-months, 0), this.AddDate(0, 1, -1)
}

// days are those from d1 of month m1, m2 when empty, to d2 of m2, its last day when empty. Without a year they are the
// last such days that have begun. ok reports whether there are such days.
func days(d1, m1, y1, d2, m2, y2 string) (from, to time.Time, ok bool) {
	last := monthNamed(m2)
	first := last
	if m1 != "" {
		first = monthNamed(m1)
	}
	if first == 0 || last == 0 {
		return from, to, false
	}
	a, _ := strconv.Atoi(d1)
	b, _ := strconv.Atoi(d2)
	if m1 == "" && b != 0 && a > b { // "с 28 по 6 декабря" begins in November
		first = (last+10)%12 + 1
	}
	over := 0 // how many New Years in between
	if first > last || first == last && b != 0 && a > b {
		over = 1
	}
	year, _ := strconv.Atoi(y2)
	if since, _ := strconv.Atoi(y1); since != 0 {
		if year == 0 {
			year = since + over
		}
		over = year - since
	}
	years := []int{year}
	if year == 0 {
		years = nil
		for y := now().Year() + 1; y > now().Year()-8; y-- { // far enough back for a February 29
			years = append(years, y)
		}
	}
	for _, y := range years {
		from, to = time.Date(y-over, first, a, 0, 0, 0, 0, time.Local), time.Date(y, last, b, 0, 0, 0, 0, time.Local)
		if b == 0 {
			to = time.Date(y, last+1, 0, 0, 0, 0, 0, time.Local)
		}
		if from.Day() == a && (b == 0 || to.Day() == b) && !from.After(to) && (year != 0 || !from.After(now())) {
			return from, to, true
		}
	}
	return from, to, false
}

// daysName names the days from..to in few letters: "2025", "окт 2025", "янв – авг 2025", "3–12 окт 2025".
func daysName(from, to time.Time) string {
	month := func(t time.Time) string {
		if language == "en" {
			return monthAbbr(t)
		}
		return strings.ToLower(monthAbbr(t))
	}
	day := func(t time.Time) string { return shortDate(t.Format(time.DateOnly)) }
	whole := from.Day() == 1 && to.AddDate(0, 0, 1).Day() == 1
	sameYear, sameMonth := from.Year() == to.Year(), monthTitle(from) == monthTitle(to)
	switch {
	case whole && sameYear && from.Month() == time.January && to.Month() == time.December:
		return strconv.Itoa(to.Year())
	case whole && sameMonth:
		return fmt.Sprintf("%s %d", month(to), to.Year())
	case whole && sameYear:
		return fmt.Sprintf("%s – %s %d", month(from), month(to), to.Year())
	case whole:
		return fmt.Sprintf("%s %d – %s %d", month(from), from.Year(), month(to), to.Year())
	case from.Equal(to):
		return fmt.Sprintf("%s %d", day(to), to.Year())
	case sameMonth:
		return fmt.Sprintf("%d–%s %d", from.Day(), day(to), to.Year())
	case sameYear:
		return fmt.Sprintf("%s – %s %d", day(from), day(to), to.Year())
	}
	return fmt.Sprintf("%s %d – %s %d", day(from), from.Year(), day(to), to.Year())
}
