package ledger

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func mustRepeat(t *testing.T, s *Store, today string) int {
	t.Helper()
	n, err := s.Repeat(today)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func mustSetRepeat(t *testing.T, s *Store, e Entry, on bool) {
	t.Helper()
	if _, err := s.SetRepeat(e, on); err != nil {
		t.Fatal(err)
	}
}

func dates(t *testing.T, s *Store) []string {
	t.Helper()
	es, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Date)
	}
	return out
}

func startRent(t *testing.T, s *Store, date string) Entry {
	t.Helper()
	e := mustSave(t, s, Entry{Kind: Expense, Date: date, Category: "Жильё", Amount: 50000_00, Currency: "RUB", Note: "аренда", Author: "Папа"})
	e, err := s.SetRepeat(e, true)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func entryOn(t *testing.T, s *Store, date string) Entry {
	t.Helper()
	es, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(es, func(e Entry) bool { return e.Date == date })
	if i < 0 {
		t.Fatalf("no entry on %s: %v", date, dates(t, s))
	}
	return es[i]
}

func TestRepeatCatchesUpOnTheDayOrMonthEnd(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-01-31")
	if n := mustRepeat(t, s, "2026-04-29"); n != 2 {
		t.Fatalf("added %d, want Feb and Mar", n)
	}
	if got := dates(t, s); len(got) != 3 || got[0] != "2026-03-31" || got[1] != "2026-02-28" {
		t.Fatalf("dates %v: a short month must not move the day of the next ones", got)
	}
	if n := mustRepeat(t, s, "2026-04-29"); n != 0 {
		t.Fatalf("added %d again", n)
	}
	es, _ := s.Entries()
	if c := es[0]; c.Amount != 50000_00 || c.Note != "аренда" || c.Author != "Папа" || c.Series != es[2].ID {
		t.Fatalf("monthly entry %+v after %+v", c, es[2])
	}
}

func TestEditBeatsMonthAddedLater(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	startRent(t, a.Store, "2026-11-05")
	mustSync(t, a, serve(t, b))
	mustRepeat(t, a.Store, "2026-12-15")
	dec := month(t, a.Store)[0]
	dec.Amount = 55000_00 // the landlord raised the rent
	mustSave(t, a.Store, dec)
	time.Sleep(2 * time.Millisecond)     // b adds it after the edit, by the clock too
	mustRepeat(t, b.Store, "2026-12-15") // b was offline and adds December from November
	mustSync(t, a, serve(t, b))
	assertConverged(t, a, b)
	if got := month(t, b.Store); len(got) != 1 || got[0].Amount != 55000_00 {
		t.Fatalf("december %+v: a monthly entry must not undo a person's edit", got)
	}
}

func TestDeleteSkipsOneMonth(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-09-05")
	mustRepeat(t, s, "2026-11-15")
	nov, _ := s.Month("2026-11")
	if err := s.Delete(nov[0].ID); err != nil {
		t.Fatal(err)
	}
	if n := mustRepeat(t, s, "2026-11-15"); n != 0 {
		t.Fatalf("added %d: a deleted month came back", n)
	}
	if n := mustRepeat(t, s, "2026-12-15"); n != 1 || len(month(t, s)) != 1 {
		t.Fatalf("added %d: the series must go on past a deleted month", n)
	}
}

func TestStopEndsTheSeriesEverywhere(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	first := startRent(t, a.Store, "2026-10-05")
	mustSync(t, a, serve(t, b))
	mustRepeat(t, b.Store, "2026-11-15")
	mustSync(t, a, serve(t, b))
	nov, _ := a.Store.Month("2026-11")
	if _, err := a.Store.SetRepeat(nov[0], false); err != nil { // unticked in a later entry, not in the first
		t.Fatal(err)
	}
	mustSync(t, a, serve(t, b))
	for _, s := range []*Store{a.Store, b.Store} {
		if day, err := s.RepeatDay(first.ID); err != nil || day != 0 {
			t.Fatalf("repeating on day %d, %v after a stop", day, err)
		}
		if n := mustRepeat(t, s, "2027-03-15"); n != 0 {
			t.Fatalf("added %d after a stop", n)
		}
	}
	restarted, err := b.Store.SetRepeat(nov[0], true)
	if err != nil {
		t.Fatal(err)
	}
	if n := mustRepeat(t, b.Store, "2026-12-15"); n != 1 || restarted.Series != first.ID {
		t.Fatalf("added %d, series %q: ticking again goes on with series %q", n, restarted.Series, first.ID)
	}
}

// Ticking an entry of a stopped series again goes on with that series, in any month of it: one entry per month.
func TestRepeatOffOnKeepsOneEntryPerMonth(t *testing.T) {
	for _, at := range []string{"2026-10-16", "2026-11-16", "2026-12-16"} {
		t.Run(at, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			first := startRent(t, s, "2026-10-16")
			mustRepeat(t, s, "2026-12-24")
			e := entryOn(t, s, at)
			e, err := s.SetRepeat(e, false)
			if err != nil {
				t.Fatal(err)
			}
			e, err = s.SetRepeat(e, true)
			if err != nil {
				t.Fatal(err)
			}
			if e.Series != first.ID {
				t.Fatalf("series %q, want %q: ticking again must go on with the series", e.Series, first.ID)
			}
			mustRepeat(t, s, "2026-12-24")
			mustRepeat(t, s, "2027-01-24")
			want := []string{"2027-01-16", "2026-12-16", "2026-11-16", "2026-10-16"}
			if got := dates(t, s); !slices.Equal(got, want) {
				t.Fatalf("dates %v, want %v", got, want)
			}
		})
	}
}

// A deleted month does not come back after the series is stopped and ticked again, also not one deleted while stopped.
func TestRepeatDeletedMonthsStayDeletedAcrossOffOn(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-10-16")
	mustRepeat(t, s, "2026-12-20")
	if err := s.Delete(entryOn(t, s, "2026-11-16").ID); err != nil {
		t.Fatal(err)
	}
	oct, err := s.SetRepeat(entryOn(t, s, "2026-10-16"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(entryOn(t, s, "2026-12-16").ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRepeat(oct, true); err != nil {
		t.Fatal(err)
	}
	if n := mustRepeat(t, s, "2027-01-20"); n != 1 {
		t.Fatalf("added %d, want January only", n)
	}
	want := []string{"2027-01-16", "2026-10-16"}
	if got := dates(t, s); !slices.Equal(got, want) {
		t.Fatalf("dates %v, want %v", got, want)
	}
}

// Moving an entry before ticking it again changes the day of the next months, not the dates already there.
func TestRepeatOffOnOnNewDayKeepsExistingMonths(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-10-16")
	mustRepeat(t, s, "2026-12-20")
	nov, err := s.SetRepeat(entryOn(t, s, "2026-11-16"), false)
	if err != nil {
		t.Fatal(err)
	}
	moved := nov
	moved.Date = "2026-11-20"
	if err := s.Update(nov, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRepeat(moved, true); err != nil {
		t.Fatal(err)
	}
	if n := mustRepeat(t, s, "2026-12-24"); n != 0 {
		t.Fatalf("added %d, want none", n)
	}
	if n := mustRepeat(t, s, "2027-01-24"); n != 1 {
		t.Fatalf("added %d, want January", n)
	}
	want := []string{"2027-01-20", "2026-12-16", "2026-11-20", "2026-10-16"}
	if got := dates(t, s); !slices.Equal(got, want) {
		t.Fatalf("dates %v, want %v", got, want)
	}
}

// Two devices ticking the series off and on apart, in different entries, converge to one entry per month.
func TestRepeatOffOnApartConverges(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	first := startRent(t, a.Store, "2026-10-16")
	mustRepeat(t, a.Store, "2026-11-20")
	mustSync(t, a, serve(t, b))
	for _, x := range []struct {
		s *Store
		e Entry
	}{{a.Store, entryOn(t, a.Store, "2026-10-16")}, {b.Store, entryOn(t, b.Store, "2026-11-16")}} {
		e, err := x.s.SetRepeat(x.e, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := x.s.SetRepeat(e, true); err != nil {
			t.Fatal(err)
		}
	}
	mustRepeat(t, a.Store, "2026-12-20")
	mustRepeat(t, b.Store, "2026-12-20")
	mustSync(t, a, serve(t, b))
	assertConverged(t, a, b)
	want := []string{"2026-12-16", "2026-11-16", "2026-10-16"}
	for _, s := range []*Store{a.Store, b.Store} {
		if got := dates(t, s); !slices.Equal(got, want) {
			t.Fatalf("dates %v, want %v", got, want)
		}
		if es, _ := s.Entries(); len(es) != 3 || es[0].Series != first.ID {
			t.Fatalf("entries %+v, want one per month in series %q", es, first.ID)
		}
	}
}

// A surviving entry of a series goes on with it after the first entry is deleted and the series is ticked again.
func TestRepeatContinuesSeriesAfterFirstEntryDeleted(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-10-16")
	mustRepeat(t, s, "2026-12-20")
	oct, err := s.SetRepeat(entryOn(t, s, "2026-10-16"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(oct.ID); err != nil {
		t.Fatal(err)
	}
	nov := entryOn(t, s, "2026-11-16")
	if _, err := s.SetRepeat(nov, true); err != nil {
		t.Fatal(err)
	}
	if n := mustRepeat(t, s, "2026-12-20"); n != 0 {
		t.Fatalf("added %d, want none", n)
	}
	want := []string{"2026-12-16", "2026-11-16"}
	if got := dates(t, s); !slices.Equal(got, want) {
		t.Fatalf("dates %v, want %v", got, want)
	}
}

// stoppedRent is a rent of January to March 2026 whose repeat was turned off in March's entry, which it returns.
func stoppedRent(t *testing.T, s *Store) Entry {
	t.Helper()
	startRent(t, s, "2026-01-05")
	mustRepeat(t, s, "2026-03-10")
	return must(s.SetRepeat(entryOn(t, s, "2026-03-05"), false))
}

func moveTo(t *testing.T, s *Store, e Entry, date string) Entry {
	t.Helper()
	was := e
	e.Date = date
	if err := s.Update(was, e); err != nil {
		t.Fatal(err)
	}
	return e
}

// Ticking a stopped series again adds nothing before the entry it was ticked on and no second entry for its month,
// whatever becomes of the entries afterwards.
func TestRepeatTickedAgainLeavesTheGap(t *testing.T) {
	tick := func(t *testing.T, s *Store, e Entry) Entry { return must(s.SetRepeat(e, true)) }
	for name, c := range map[string]struct {
		do   func(t *testing.T, s *Store, mar Entry)
		want []string // in October
		next string   // what November adds
	}{
		"moved to October": {
			do:   func(t *testing.T, s *Store, mar Entry) { tick(t, s, moveTo(t, s, mar, "2026-10-07")) },
			want: []string{"2026-10-07", "2026-02-05", "2026-01-05"}, next: "2026-11-07",
		},
		"moved back since": {
			do: func(t *testing.T, s *Store, mar Entry) {
				moveTo(t, s, tick(t, s, moveTo(t, s, mar, "2026-10-07")), "2026-03-05")
			},
			want: []string{"2026-03-05", "2026-02-05", "2026-01-05"}, next: "2026-11-07",
		},
		"deleted since": {
			do: func(t *testing.T, s *Store, mar Entry) {
				mustDelete(t, s, tick(t, s, moveTo(t, s, mar, "2026-10-07")).ID)
			},
			want: []string{"2026-02-05", "2026-01-05"}, next: "2026-11-07",
		},
		"the oldest deleted": {
			do: func(t *testing.T, s *Store, mar Entry) {
				mustDelete(t, s, entryOn(t, s, "2026-01-05").ID)
				tick(t, s, moveTo(t, s, mar, "2026-10-07"))
			},
			want: []string{"2026-10-07", "2026-02-05"}, next: "2026-11-07",
		},
		"ticked in an older entry too, while it runs": { // a form opened before the tick synced in
			do: func(t *testing.T, s *Store, mar Entry) {
				tick(t, s, moveTo(t, s, mar, "2026-10-07"))
				tick(t, s, entryOn(t, s, "2026-01-05"))
			},
			want: []string{"2026-10-07", "2026-02-05", "2026-01-05"}, next: "2026-11-05",
		},
		"ticked in a later entry too, while it runs": {
			do: func(t *testing.T, s *Store, mar Entry) {
				tick(t, s, moveTo(t, s, mar, "2026-10-07"))
				tick(t, s, moveTo(t, s, entryOn(t, s, "2026-02-05"), "2026-11-02"))
			},
			want: []string{"2026-11-02", "2026-10-07", "2026-01-05"}, next: "2026-11-02",
		},
		"months a clock ahead added": {
			do: func(t *testing.T, s *Store, mar Entry) {
				tick(t, s, mar)
				mustRepeat(t, s, "2028-01-20") // adds 2027-02 … 2028-01
				for _, e := range must(s.Entries()) {
					if e.Date > "2027-03" {
						mustDelete(t, s, e.ID) // two are enough to look at
					}
				}
				mar = must(s.SetRepeat(mar, false))
				tick(t, s, moveTo(t, s, mar, "2026-10-07"))
			},
			want: []string{"2027-02-05", "2026-10-07", "2026-02-05", "2026-01-05"}, next: "2026-11-07",
		},
		// Its date says when the repeat goes on from, as with a new series: the months since are due.
		"in March's own entry": {
			do: func(t *testing.T, s *Store, mar Entry) {
				mustDelete(t, s, entryOn(t, s, "2026-02-05").ID)
				tick(t, s, mar)
			},
			want: []string{"2026-10-05", "2026-09-05", "2026-08-05", "2026-07-05", "2026-06-05", "2026-05-05", "2026-04-05", "2026-03-05", "2026-01-05"},
			next: "2026-11-05",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			c.do(t, s, stoppedRent(t, s))
			mustRepeat(t, s, "2026-10-20")
			if got := dates(t, s); !slices.Equal(got, c.want) {
				t.Fatalf("in October %v, want %v", got, c.want)
			}
			if n := mustRepeat(t, s, "2026-11-20"); n != 1 {
				t.Fatalf("added %d in November, want one: %v", n, dates(t, s))
			}
			entryOn(t, s, c.next)
		})
	}
}

// A new series keeps no such month: its first entry, dated wrong and put right, still catches up from the right date.
func TestRepeatFirstEntryDateCorrected(t *testing.T) {
	for wrong, want := range map[string]int{"2026-10-05": 2, "2027-10-05": 2} {
		s := newNode(t, testKey()).Store
		moveTo(t, s, startRent(t, s, wrong), "2026-08-05")
		if n := mustRepeat(t, s, "2026-10-20"); n != want {
			t.Errorf("dated %s first: added %d, want September and October", wrong, n)
		}
	}
}

// Two devices that move the entry and tick it again apart from each other end up with the same entries and no gap filled.
func TestRepeatTickedAgainApartConverges(t *testing.T) {
	for _, first := range []int{0, 1} {
		papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
		d := []*Store{papa, mama}
		mar := stoppedRent(t, papa)
		syncBoth(t, papa, mama)
		for i, date := range []string{"2026-10-07", "2026-10-09"} {
			must(d[i].SetRepeat(moveTo(t, d[i], mar, date), true))
			mustRepeat(t, d[i], "2026-10-20")
			time.Sleep(10 * time.Millisecond) // later by the clock too: writes faster than one a millisecond run ahead of it
		}
		mustRepeat(t, d[first], "2026-11-20")
		syncBoth(t, d[first], d[1-first])
		want := []string{map[int]string{0: "2026-11-07", 1: "2026-11-09"}[first], "2026-10-09", "2026-02-05", "2026-01-05"}
		for _, s := range d {
			mustRepeat(t, s, "2026-11-20")
			if got := dates(t, s); !slices.Equal(got, want) {
				t.Errorf("dates %v, want %v", got, want)
			}
		}
	}
}

// A restore leaves the rule alone, the month it was ticked again in included: the gap stays empty after it and after its undo.
func TestRepeatTickedAgainAfterRestore(t *testing.T) {
	s := newNode(t, testKey()).Store
	mar := stoppedRent(t, s)
	before := backupNow(t, s)
	must(s.SetRepeat(moveTo(t, s, mar, "2026-10-07"), true))
	undo := backupNow(t, s)
	for _, c := range []struct{ path, last string }{{before, "2026-03-05"}, {undo, "2026-10-07"}} {
		mustRestore(t, s, c.path)
		if n := mustRepeat(t, s, "2026-10-20"); n != 0 || dates(t, s)[0] != c.last {
			t.Fatalf("added %d: %v, want none after %s", n, dates(t, s), c.last)
		}
	}
	if n := mustRepeat(t, s, "2026-11-20"); n != 1 {
		t.Fatalf("added %d in November, want one", n)
	}
}

func TestRepeatGoesBackAYearAtMost(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "1926-12-05") // a mistyped year
	if n := mustRepeat(t, s, "2026-12-15"); n != 12 {
		t.Fatalf("added %d, want the last 12 months", n)
	}
}

// A device with its clock 15 months ahead added the series' months a year back from its "today", leaving out the
// months before. Every other device still adds each month of the present, a copy of the latest entry before it.
func TestRepeatFillsMonthsBehindEntriesAhead(t *testing.T) {
	ahead, now := newNode(t, testKey()), newNode(t, testKey())
	startRent(t, ahead.Store, "2026-10-05")
	mustRepeat(t, ahead.Store, "2028-01-20") // adds 2027-02 … 2028-01
	mustSync(t, now, serve(t, ahead))
	if n := mustRepeat(t, now.Store, "2026-12-15"); n != 2 {
		t.Fatalf("added %d, want November and December", n)
	}
	if n := mustRepeat(t, now.Store, "2027-01-15"); n != 1 {
		t.Fatalf("added %d, want January", n)
	}
	jan, err := now.Store.Month("2027-01")
	if err != nil || len(jan) != 1 || jan[0].Amount != 50000_00 {
		t.Fatalf("January %+v, %v: want a copy of the rent", jan, err)
	}
}

// Monthly entries fall due by the rate source's clock: here it is in March 2027, whatever this machine's says.
func TestKeepRepeatingGoesByTheSourceClock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Date", "Sat, 20 Mar 2027 12:00:00 GMT")
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-11-05")
	ctx, cancel := context.WithCancel(t.Context())
	added := make(chan struct{})
	done := make(chan struct{})
	go func() { s.KeepRepeating(ctx, nil, func() { close(added) }, func(error) {}); close(done) }()
	<-added
	cancel()
	<-done
	if got := dates(t, s); got[0] != "2027-03-05" {
		t.Fatalf("dates %v: want the series up to March 2027", got)
	}
	if today, ok := Today(); !ok || today < "2027-03-20" || today > "2027-03-21" {
		t.Fatalf("Today() = %q, %t; want the source's 2027-03-20 in this time zone", today, ok)
	}
}

// Monthly entries that could not be added are told, so the app can say so.
func TestKeepRepeatingTellsHowItWent(t *testing.T) {
	noteClock(http.Header{"Date": {"Sat, 20 Mar 2027 12:00:00 GMT"}})
	s := newNode(t, testKey()).Store
	startRent(t, s, "2026-11-05")
	once, cancel := context.WithCancel(t.Context())
	cancel() // each call below makes one try
	var errs []error
	try := func() { s.KeepRepeating(once, nil, func() {}, func(err error) { errs = append(errs, err) }) }
	try()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	try()
	if len(errs) != 2 || errs[0] != nil || errs[1] == nil {
		t.Fatalf("told %v; want none, then an error", errs)
	}
}

// The year 10000 is no date: an entry dated by mistake at the very end of time adds no months and stops nothing.
func TestRepeatAtTheEndOfTime(t *testing.T) {
	s := newNode(t, testKey()).Store
	startRent(t, s, "9999-12-31")
	if n := mustRepeat(t, s, "2026-12-15"); n != 0 {
		t.Errorf("added %d", n)
	}
	mustRestore(t, s, backupNow(t, s))
}
