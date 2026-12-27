package importer

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"greedster/internal/ledger"
)

// Kin is the family as its imported statements show it. Payments between its accounts are its own money moving,
// neither income nor expense.
type Kin struct {
	Accounts  map[string]string // account number, digits only → its holder's name as the bank prints it
	Transfers map[string]string // entry ID → transferKey of a payment between those accounts, named by its statement
}

var (
	// masked is how KBank names the other side: "From BBL X1234 MISS JANE D+": bank, last four digits, name cut short.
	masked = regexp.MustCompile(`: (?:From|To) (?:\S+ )?X(\d{4}) (?P<name>[^+]{3,})`)
	// blind transfers name no other side (Bangkok Bank, Sber) or only a first name (Halva): only the other side's
	// statement tells whose they are.
	blind = regexp.MustCompile(`^(?:TRF TO OTH BK|TRF FR OTH BK|TRF\. PROMPTPAY|Перевод СБП):|^Поступление перевода СБП `)
)

// named reports whether an imported entry's note names a family account's holder as the other side.
func (k Kin) named(note string) bool {
	m := masked.FindStringSubmatch(note)
	for account, holder := range k.Accounts {
		// Bank Saint Petersburg opens the note with the payee's full name.
		if n := len(holder); len(note) > n && strings.EqualFold(note[:n], holder) && (note[n] == ' ' || note[n] == ':') {
			return true
		}
		if m != nil && strings.HasSuffix(account, m[1]) && strings.HasPrefix(strings.ToUpper(holder), strings.ToUpper(strings.TrimSpace(m[2]))) {
			return true
		}
	}
	return false
}

// Within returns the IDs of entries that are payments within the family, and the named ones to remember.
// A blind transfer counts when a named one of the opposite kind, same amount and currency lies within a day of it:
// the two sides of one payment, each used once.
func (k Kin) Within(es []ledger.Entry) (ids map[string]bool, seen map[string]string) {
	ids, seen = map[string]bool{}, map[string]string{}
	others := maps.Clone(k.Transfers)
	for _, e := range es {
		if k.named(e.Note) {
			ids[e.ID], seen[e.ID], others[e.ID] = true, transferKey(e), transferKey(e)
		}
	}
	for _, e := range es {
		if ids[e.ID] || !blind.MatchString(e.Note) {
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(others)) {
			if pairs(e, others[id]) {
				ids[e.ID] = true
				delete(others, id)
				break
			}
		}
	}
	return ids, seen
}

func transferKey(e ledger.Entry) string {
	return fmt.Sprintf("%s %s %d %s", e.Date, e.Kind, e.Amount, e.Currency)
}

// pairs reports whether e and the transfer under key are the two sides of one payment. Banks book a transfer
// to another bank on the day it is sent or the next.
func pairs(e ledger.Entry, key string) bool {
	var date, kind, currency string
	var amount int64
	if _, err := fmt.Sscan(key, &date, &kind, &amount, &currency); err != nil || kind == e.Kind || amount != e.Amount || currency != e.Currency {
		return false
	}
	a, err1 := time.Parse(time.DateOnly, date)
	b, err2 := time.Parse(time.DateOnly, e.Date)
	return err1 == nil && err2 == nil && a.Sub(b).Abs() <= 24*time.Hour
}

func addDays(date string, n int) string {
	d, _ := time.Parse(time.DateOnly, date) // the statement's reader made it
	return d.AddDate(0, 0, n).Format(time.DateOnly)
}
