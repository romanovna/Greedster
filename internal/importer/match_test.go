package importer

import (
	"slices"
	"testing"

	"greedster/internal/ledger"
)

func TestCheck(t *testing.T) {
	entry := func(id, date string, amount int64) ledger.Entry {
		return ledger.Entry{ID: id, Kind: ledger.Expense, Date: date, Amount: amount, Currency: "RUB"}
	}
	with := func(e ledger.Entry, change func(*ledger.Entry)) ledger.Entry {
		change(&e)
		return e
	}
	bank := entry("BANK", "2026-12-10", 152000)
	old := entry("", "2026-12-09", 150000) // imported by a version that did not mark it, and filed by a person since
	old.Category, old.Note = other, "Debit Card Spending: Ref Code EDC64511 MAKRO"
	olds := []ledger.Entry{old, old}
	ledger.FillImportIDs(olds)
	old = olds[1] // the second of two equal ones
	old.Category = "Продукты"
	stands := with(entry("T", "2026-12-09", 152000), func(e *ledger.Entry) { e.Statement = "BANK 2026-12-09 expense 152000 RUB" })
	imported := with(bank, func(e *ledger.Entry) { e.Checked, e.Statement = "import", "BANK 2026-12-10 expense 152000 RUB" })
	for name, c := range map[string]struct {
		es, have []ledger.Entry
		seen     []string
		fresh    []string // IDs
		matches  []string // "typed=stated"
		twice    int
		alone    int
	}{
		"same day and sum":            {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-10", 152000)}, matches: []string{"T=BANK"}},
		"three days before":           {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-07", 152000)}, matches: []string{"T=BANK"}},
		"three days after":            {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-13", 152000)}, matches: []string{"T=BANK"}},
		"four days apart":             {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-06", 152000)}, fresh: []string{"BANK"}},
		"a rounded sum":               {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-09", 150000)}, matches: []string{"T=BANK"}},
		"a tenth off":                 {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-10", 152000-15200)}, matches: []string{"T=BANK"}},
		"over a tenth off":            {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-10", 152000-15201)}, fresh: []string{"BANK"}, alone: 1},
		"another currency":            {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("T", "2026-12-10", 152000), func(e *ledger.Entry) { e.Currency = "THB" })}, fresh: []string{"BANK"}},
		"an income":                   {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("T", "2026-12-10", 152000), func(e *ledger.Entry) { e.Kind = ledger.Income })}, fresh: []string{"BANK"}, alone: 1},
		"two typed ones fit":          {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T1", "2026-12-09", 150000), entry("T2", "2026-12-11", 151000)}, fresh: []string{"BANK"}, twice: 2},
		"one typed fits two":          {es: []ledger.Entry{bank, entry("BANK2", "2026-12-12", 151000)}, have: []ledger.Entry{entry("T", "2026-12-11", 150000)}, fresh: []string{"BANK", "BANK2"}, twice: 1},
		"the exact one goes first":    {es: []ledger.Entry{bank, entry("BANK2", "2026-12-12", 150000)}, have: []ledger.Entry{entry("T1", "2026-12-10", 152000), entry("T2", "2026-12-11", 150000)}, matches: []string{"T1=BANK", "T2=BANK2"}},
		"two equal, typed once":       {es: []ledger.Entry{bank, entry("BANK2", "2026-12-10", 152000)}, have: []ledger.Entry{entry("T", "2026-12-10", 152000)}, fresh: []string{"BANK2"}, matches: []string{"T=BANK"}},
		"two equal, typed twice":      {es: []ledger.Entry{bank, entry("BANK2", "2026-12-10", 152000)}, have: []ledger.Entry{entry("T1", "2026-12-10", 152000), entry("T2", "2026-12-10", 152000)}, matches: []string{"T1=BANK", "T2=BANK2"}},
		"imported before":             {es: []ledger.Entry{bank}, have: []ledger.Entry{with(bank, func(e *ledger.Entry) { e.Checked = "import" }), entry("T", "2026-12-10", 152000)}, seen: []string{"BANK"}, twice: 1},
		"imported, then deleted":      {es: []ledger.Entry{bank}, have: []ledger.Entry{entry("T", "2026-12-10", 150000)}, seen: []string{"BANK"}},
		"confirmed before":            {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("T", "2026-12-09", 152000), func(e *ledger.Entry) { e.Statement = "BANK 2026-12-09 expense 152000 RUB" })}},
		"confirmed, then edited":      {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("T", "2026-12-10", 150000), func(e *ledger.Entry) { e.Statement = "BANK 2026-12-10 expense 152000 RUB" })}},
		"stands for another payment":  {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("T", "2026-12-10", 152000), func(e *ledger.Entry) { e.Statement = "LAST 2026-12-10 expense 152000 RUB" })}, fresh: []string{"BANK"}},
		"an old import":               {es: []ledger.Entry{bank}, have: []ledger.Entry{old}, fresh: []string{"BANK"}},
		"an old import, seen again":   {es: []ledger.Entry{old, bank}, have: []ledger.Entry{old}, seen: []string{old.ID}, fresh: []string{"BANK"}},
		"imported and confirmed":      {es: []ledger.Entry{bank}, have: []ledger.Entry{stands, imported}, seen: []string{"BANK"}, twice: 1},
		"confirmed twice":             {es: []ledger.Entry{bank}, have: []ledger.Entry{stands, with(stands, func(e *ledger.Entry) { e.ID = "T2" })}, twice: 1},
		"another statement's, twice":  {es: []ledger.Entry{entry("NEW", "2026-12-20", 100)}, have: []ledger.Entry{stands, imported}, fresh: []string{"NEW"}},
		"an old import, note edited":  {es: []ledger.Entry{old, bank}, have: []ledger.Entry{with(old, func(e *ledger.Entry) { e.Note = "рынок" })}, seen: []string{old.ID}, fresh: []string{"BANK"}},
		"confirmed wrongly, imported": {es: []ledger.Entry{bank}, have: []ledger.Entry{with(stands, func(e *ledger.Entry) { e.Amount = 30000 }), imported}, seen: []string{"BANK"}},
		"from another bank's account": {es: []ledger.Entry{bank}, have: []ledger.Entry{with(entry("SBER", "2026-12-10", 152000), func(e *ledger.Entry) { e.Checked = "import" })}, fresh: []string{"BANK"}},
	} {
		seen := map[string]bool{}
		for _, id := range c.seen {
			seen[id] = true
		}
		got := Check(c.es, c.have, seen)
		var fresh, matches []string
		for _, e := range got.Fresh {
			fresh = append(fresh, e.ID)
		}
		for _, m := range got.Matches {
			matches = append(matches, m.Typed.ID+"="+m.Stated.ID)
		}
		if !slices.Equal(fresh, c.fresh) || !slices.Equal(matches, c.matches) || got.Twice != c.twice || got.Alone != c.alone {
			t.Errorf("%s: fresh %q, matches %q, %d twice, %d alone; want %q, %q, %d, %d", name,
				fresh, matches, got.Twice, got.Alone, c.fresh, c.matches, c.twice, c.alone)
		}
	}
	if got := Check(nil, []ledger.Entry{bank}, nil); len(got.Fresh)+len(got.Matches)+got.Alone != 0 {
		t.Errorf("nothing but transfers within the family gives %+v", got)
	}
}
