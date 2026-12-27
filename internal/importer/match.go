package importer

import (
	"cmp"
	"slices"

	"greedster/internal/ledger"
)

// near is how many days a purchase and its payment in the statement may be apart.
const near = 3

// alike are the ways an entry typed by hand (t) may tell of a payment in a statement (e), the surest first. In all of
// them kind and currency are the same and the days are near.
var alike = []func(t, e ledger.Entry) bool{
	func(t, e ledger.Entry) bool { return t.Date == e.Date && t.Amount == e.Amount },
	// A card payment reaches the statement days after the purchase, and one is typed from memory days after it too.
	func(t, e ledger.Entry) bool { return t.Amount == e.Amount },
	// The sum was rounded, or a tip or a fee came on top of it.
	func(t, e ledger.Entry) bool { return max(t.Amount-e.Amount, e.Amount-t.Amount)*10 <= e.Amount },
}

// byDay is entries by their date, so that comparing two years of them does not hold the window for half a second.
type byDay map[string][]ledger.Entry

func days(es []ledger.Entry) byDay {
	out := byDay{}
	for _, e := range es {
		out[e.Date] = append(out[e.Date], e)
	}
	return out
}

// around returns the entries at most near days from date.
func (b byDay) around(date string) []ledger.Entry {
	var out []ledger.Entry
	for n := -near; n <= near; n++ {
		out = append(out, b[addDays(date, n)]...)
	}
	return out
}

// Comparison is a statement held against the entries the family typed by hand.
type Comparison struct {
	Fresh   []ledger.Entry // to import
	Matches []ledger.Match // each typed entry stands for one of the statement's at most
	Twice   int            // entries to look at: beside another that stands for the same payment, or typed and like one
	Alone   int            // typed entries of the statement's days and currency like none in it: cash, or another account
}

// Check finds which of the statement's entries es the family typed by hand already. have is the ledger's live entries,
// seen the IDs of es that were imported before. A pair not alike in both date and sum counts only if neither side
// fits another: an entry that is there twice shows, one matched wrongly loses a payment without a word.
func Check(es, have []ledger.Entry, seen map[string]bool) Comparison {
	if len(es) == 0 {
		return Comparison{}
	}
	var c Comparison
	live, stated := map[string]bool{}, map[string]bool{} // stated: payments that entries stand for since an earlier import
	confirm := map[string]int{}                          // how many entries each payment confirms
	for _, h := range have {
		live[h.ID] = true
		stated[h.StatementID()] = true
		if h.Confirmed() {
			confirm[cmp.Or(h.StatementID(), h.ID)]++
		}
	}
	first, last, currencies := es[0].Date, es[0].Date, map[string]bool{}
	for _, e := range es {
		first, last, currencies[e.Currency] = min(first, e.Date), max(last, e.Date), true
		c.Twice += max(confirm[e.ID]-1, 0) // two devices imported the payment before they synced
	}
	from, to := addDays(first, -near), addDays(last, near)
	typed := slices.DeleteFunc(slices.Clone(have), func(h ledger.Entry) bool {
		return !currencies[h.Currency] || h.Date < from || h.Date > to || h.Statement != "" || seen[h.ID] || h.FromStatement()
	})
	c.Fresh = slices.DeleteFunc(slices.Clone(es), func(e ledger.Entry) bool { return seen[e.ID] || stated[e.ID] })
	var fits func(t, e ledger.Entry) bool
	for i, like := range alike {
		fits = func(t, e ledger.Entry) bool { return t.Kind == e.Kind && t.Currency == e.Currency && like(t, e) }
		// Two equal coffees typed once leave one to import: it does not matter which, unlike with entries that differ.
		ms := pair(typed, c.Fresh, fits, i == 0)
		for _, m := range ms {
			typed = slices.DeleteFunc(typed, func(t ledger.Entry) bool { return t.ID == m.Typed.ID })
			c.Fresh = slices.DeleteFunc(c.Fresh, func(e ledger.Entry) bool { return e.ID == m.Stated.ID })
		}
		c.Matches = append(c.Matches, ms...)
	}
	payments := days(es)
	for _, t := range typed {
		twice, there := false, false
		for _, e := range payments.around(t.Date) {
			if fits(t, e) { // by the loosest of alike
				there = true
				twice = twice || !seen[e.ID] || live[e.ID] || stated[e.ID] // not one a person deleted, maybe for t
			}
		}
		if twice {
			c.Twice++
		} else if !there && first <= t.Date && t.Date <= last {
			c.Alone++
		}
	}
	return c
}

// pair matches each of es with the typed entry that fits it, each used once. Without anyOf only those match where
// neither fits another.
func pair(typed, es []ledger.Entry, fits func(t, e ledger.Entry) bool, anyOf bool) []ledger.Match {
	var out []ledger.Match
	used := map[string]bool{}
	entries, payments := days(typed), days(es)
	for _, e := range es {
		var found []ledger.Entry
		for _, t := range entries.around(e.Date) {
			if !used[t.ID] && fits(t, e) {
				found = append(found, t)
			}
		}
		if len(found) == 0 {
			continue
		}
		t, rivals := found[0], 0
		for _, other := range payments.around(t.Date) {
			if fits(t, other) {
				rivals++
			}
		}
		if anyOf || len(found) == 1 && rivals == 1 {
			used[t.ID] = true
			out = append(out, ledger.Match{Typed: t, Stated: e})
		}
	}
	return out
}
