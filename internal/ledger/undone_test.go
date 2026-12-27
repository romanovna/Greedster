package ledger

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// backupNow is a backup of s as it stands, for a restore.
func backupNow(t *testing.T, s *Store) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.db")
	if err := s.snapshot(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustRestore(t *testing.T, s *Store, path string) {
	t.Helper()
	if err := s.Restore(path); err != nil {
		t.Fatal(err)
	}
}

// wantPayments checks which statement entries the live entries stand for, each as often as it is listed.
func wantPayments(t *testing.T, s *Store, want ...string) {
	t.Helper()
	got := []string{}
	for _, e := range must(s.Entries()) {
		got = append(got, e.StatementID())
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("live entries stand for %q, want %q: %+v", got, want, must(s.Entries()))
	}
}

// A restore marks the live entries it deletes, and only those, with the stamp of the delete: old versions keep the
// field and pass it on, so its name and value are frozen.
func TestRestoreMarksWhatItTakesAway(t *testing.T) {
	s := newNode(t, testKey()).Store
	kept := mustSave(t, s, expense("Еда", 100))
	before := backupNow(t, s)
	must(s.Import([]Entry{payment(bankID, 152000), payment(bankID2, 300)}))
	mustDelete(t, s, bankID2)
	mustRestore(t, s, before)
	cells := map[[2]string]Cell{}
	for _, c := range must(s.All()) {
		if c.Field == "undone" || c.Field == "deleted" {
			cells[[2]string{c.Entity, c.Field}] = c
		}
	}
	deleted, undone := cells[[2]string{bankID, "deleted"}], cells[[2]string{bankID, "undone"}]
	if len(cells) != 3 || undone.Value != "1" || deleted.Value != "1" || undone.TS != deleted.TS || undone.Device != deleted.Device {
		t.Errorf("marks %+v; want deleted and undone on %s in one write, deleted alone on %s, none on %s", cells, bankID, bankID2, kept.ID)
	}
}

// A restore takes a statement's payments away, and the statement read again brings them back, each once.
func TestImportAgainAfterRestore(t *testing.T) {
	bank, bank2 := payment(bankID, 152000), payment(bankID2, 300)
	statement := []Entry{bank, bank2}
	both := []string{bankID, bankID2}
	load := func(t *testing.T, s *Store, want int) {
		t.Helper()
		known := must(s.Seen(statement))
		n := must(s.ImportStatement(statement, nil))
		if n != want || len(known) > len(statement)-want {
			t.Fatalf("added %d, want %d; the question took for loaded %v", n, want, known)
		}
	}
	for name, do := range map[string]func(t *testing.T, s *Store, before string){
		"as it was": func(t *testing.T, s *Store, _ string) {
			load(t, s, 2)
			for _, e := range must(s.Entries()) {
				if e.ID != revived(e.StatementID()) || !e.Confirmed() || !e.FromStatement() {
					t.Errorf("%+v is not the statement's entry under its revived ID", e)
				}
			}
			wantPayments(t, s, both...)
		},
		"the third time": func(t *testing.T, s *Store, _ string) {
			load(t, s, 2)
			load(t, s, 0)
			wantPayments(t, s, both...)
		},
		"after a second restore": func(t *testing.T, s *Store, before string) {
			load(t, s, 2)
			mustRestore(t, s, before)
			wantPayments(t, s)
			load(t, s, 2)
			wantPayments(t, s, both...)
		},
		"one deleted by hand since": func(t *testing.T, s *Store, _ string) {
			load(t, s, 2)
			mustDelete(t, s, revived(bankID))
			load(t, s, 0)
			wantPayments(t, s, bankID2)
		},
		"a typed entry matched": func(t *testing.T, s *Store, _ string) {
			match(t, s, mustSave(t, s, expense("Продукты", 150000)), bank)
			wantPayments(t, s, bankID)
			load(t, s, 1)
			wantPayments(t, s, both...)
		},
		"a typed entry matched and deleted": func(t *testing.T, s *Store, _ string) {
			typed := mustSave(t, s, expense("Продукты", 150000))
			match(t, s, typed, bank)
			mustDelete(t, s, typed.ID)
			load(t, s, 2)
			wantPayments(t, s, both...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			before := backupNow(t, s)
			load(t, s, 2)
			mustRestore(t, s, before)
			wantPayments(t, s)
			do(t, s, before)
		})
	}
}

// The backup taken right before a restore undoes it: the statement's entries are back once, loaded again before or not.
func TestUndoRestoreAndImport(t *testing.T) {
	statement := []Entry{payment(bankID, 152000), payment(bankID2, 300)}
	for _, again := range []bool{false, true} {
		s := newNode(t, testKey()).Store
		before := backupNow(t, s)
		must(s.Import(statement))
		undo := backupNow(t, s)
		mustRestore(t, s, before)
		if again {
			must(s.Import(statement))
		}
		mustRestore(t, s, undo)
		wantPayments(t, s, bankID, bankID2)
		if n := must(s.Import(statement)); n != 0 {
			t.Errorf("loaded again before the undo %t: added %d beside those the undo brought back", again, n)
		}
		mustRestore(t, s, before)
		if n := must(s.Import(statement)); n != 2 {
			t.Errorf("loaded again before the undo %t: added %d after the third restore, want both", again, n)
		}
		wantPayments(t, s, bankID, bankID2)
	}
}

// A payment matched with a typed entry before the restore is new again, to be matched again or added.
func TestImportAgainAfterRestoredMatch(t *testing.T) {
	bank := payment(bankID, 152000)
	for name, again := range map[string]func(t *testing.T, s *Store, typed Entry){
		"matched": func(t *testing.T, s *Store, typed Entry) { match(t, s, typed, bank); only(t, s) },
		"added":   func(t *testing.T, s *Store, _ Entry) { must(s.Import([]Entry{bank})) },
	} {
		s := newNode(t, testKey()).Store
		typed := mustSave(t, s, expense("Продукты", 150000))
		before := backupNow(t, s)
		match(t, s, typed, bank)
		mustRestore(t, s, before)
		if only(t, s) != typed || len(must(s.Seen([]Entry{bank}))) != 0 {
			t.Fatalf("%s: the match is not undone: %+v", name, only(t, s))
		}
		again(t, s, typed)
		es := must(s.Entries())
		if n := slices.IndexFunc(es, func(e Entry) bool { return e.StatementID() == bankID }); n < 0 || !es[n].Confirmed() {
			t.Errorf("%s: nothing stands for the payment: %+v", name, es)
		}
		if n := must(s.Import([]Entry{bank})); n != 0 {
			t.Errorf("%s: added %d once more", name, n)
		}
	}
}

// What a person deletes stays deleted, whatever a restore does before it, after it or on another device meanwhile.
func TestImportAgainKeepsDeletes(t *testing.T) {
	statement := []Entry{payment(bankID, 152000), payment(bankID2, 300)}
	for name, do := range map[string]func(t *testing.T, papa, mama *Store, before string){
		"before the restore": func(t *testing.T, papa, mama *Store, before string) {
			mustDelete(t, papa, bankID)
			mustRestore(t, papa, before)
		},
		"on another device before the restore got there": func(t *testing.T, papa, mama *Store, before string) {
			mustRestore(t, papa, before)
			time.Sleep(2 * time.Millisecond) // within a millisecond the two would tie
			mustDelete(t, mama, bankID)
		},
		"on another device before a restore that had not heard": func(t *testing.T, papa, mama *Store, before string) {
			mustDelete(t, mama, bankID)
			time.Sleep(2 * time.Millisecond)
			mustRestore(t, papa, before)
		},
		"on another device after the restore, whose timestamp is ahead": func(t *testing.T, papa, mama *Store, before string) {
			// A phone once set ahead: every write goes one above the last, whenever it is made.
			ahead := Cell{"settings", "name", "Дом", time.Now().Add(20 * 24 * time.Hour).UnixMilli(), "PHONE"}
			for _, s := range []*Store{papa, mama} {
				must(s.Merge([]Cell{ahead}))
			}
			mustDelete(t, papa, mustSave(t, papa, expense("Еда", 100)).ID)
			mustRestore(t, papa, before)
			mustDelete(t, mama, bankID)
		},
		"after the import": func(t *testing.T, papa, mama *Store, before string) {
			mustRestore(t, papa, before)
			must(papa.Import(statement))
			syncBoth(t, papa, mama)
			mustDelete(t, mama, revived(bankID))
		},
	} {
		for _, first := range []int{0, 1} {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			before := backupNow(t, papa)
			must(papa.Import(statement))
			syncBoth(t, papa, mama)
			do(t, papa, mama, before)
			d := []*Store{papa, mama}
			syncBoth(t, d[first], d[1-first])
			for _, s := range d {
				must(s.Import(statement))
				wantPayments(t, s, bankID2)
			}
			syncBoth(t, d[first], d[1-first])
			wantPayments(t, papa, bankID2)
			if t.Failed() {
				t.Fatal(name)
			}
		}
	}
}

// Two devices that restore and load the statement each on its own end up with one entry of each payment.
func TestImportAgainOnTwoDevices(t *testing.T) {
	statement := []Entry{payment(bankID, 152000), payment(bankID2, 300)}
	for _, first := range []int{0, 1} {
		for _, mamaImports := range []bool{false, true} {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			d := []*Store{papa, mama}
			before := backupNow(t, papa)
			must(papa.Import(statement))
			syncBoth(t, papa, mama)
			for i, s := range d {
				mustRestore(t, s, before)
				if i == 0 || mamaImports {
					must(s.Import(statement))
				}
			}
			syncBoth(t, d[first], d[1-first])
			for _, s := range d {
				wantPayments(t, s, bankID, bankID2)
				if n := must(s.Import(statement)); n != 0 {
					t.Errorf("added %d once more", n)
				}
			}
		}
	}
}

// After a restore Papa brings the payments back from "Deleted entries" and Mama loads the statement: one entry of each,
// with what was edited before the restore, and nothing left to bring back.
func TestImportAgainBesideRevive(t *testing.T) {
	statement := []Entry{payment(bankID, 152000), payment(bankID2, 300)}
	for _, first := range []int{0, 1} {
		papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
		d := []*Store{papa, mama}
		before := backupNow(t, papa)
		must(papa.Import(statement))
		edited := payment(bankID, 152000)
		edited.Category = "Продукты"
		if err := papa.Update(statement[0], edited); err != nil {
			t.Fatal(err)
		}
		mustRestore(t, papa, before) // its undo backup holds them
		syncBoth(t, papa, mama)
		revive(t, papa, "Продукты", "Прочее")
		if n := must(mama.Import(statement)); n != 2 {
			t.Fatalf("mama added %d", n)
		}
		syncBoth(t, d[first], d[1-first])
		wantPayments(t, mama, bankID, bankID2)
		if es := must(mama.Entries()); !slices.ContainsFunc(es, func(e Entry) bool { return e.Category == "Продукты" }) {
			t.Errorf("the edit is gone: %+v", es)
		}
		if es := must(papa.Deleted(t.Context())); len(es) != 0 {
			t.Errorf("offered beside the live ones: %+v", es)
		}
	}
}

// Papa matches a payment again after a restore, while Mama deletes the typed entry not knowing of the match: the payment
// comes in once, though its own ID is taken. Deleted knowingly after that, it stays away and leaves nothing behind.
func TestLostPaymentAfterRestore(t *testing.T) {
	bank := payment(bankID, 152000)
	for _, first := range []int{0, 1} {
		papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
		d := []*Store{papa, mama}
		typed := mustSave(t, papa, expense("Продукты", 150000))
		before := backupNow(t, papa)
		must(papa.Import([]Entry{bank}))
		mustRestore(t, papa, before)
		syncBoth(t, papa, mama)
		time.Sleep(2 * time.Millisecond) // people edit later than they type
		match(t, papa, typed, bank)
		mustDelete(t, mama, typed.ID)
		syncBoth(t, d[first], d[1-first])
		for _, s := range d {
			want := bank
			want.ID, want.Statement = revived(bankID), stated(bankID, bank)
			if e := only(t, s); e != want {
				t.Fatalf("got %+v\nwant the payment %+v", e, want)
			}
		}
		mustDelete(t, mama, revived(bankID))
		syncBoth(t, d[first], d[1-first])
		if n := must(papa.Import([]Entry{bank})); n != 0 || len(must(papa.Entries())) != 0 {
			t.Errorf("a payment deleted by hand is back: %+v", must(papa.Entries()))
		}
		for _, c := range must(papa.All()) {
			if c.Value != "" && (c.Field == matchField+bankID || c.Entity == revived(bankID) && c.Field != "deleted") {
				t.Errorf("what a person deleted still travels: %+v", c)
			}
		}
	}
}

// A match made on another device while a restore took the payment's entry away outlives a merge of the two whole.
func TestMatchKeptBesideUndonePayment(t *testing.T) {
	bank := payment(bankID, 152000)
	papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	typed := mustSave(t, papa, expense("Продукты", 150000))
	syncBoth(t, papa, mama)
	before := backupNow(t, papa)
	must(papa.Import([]Entry{bank}))
	mustRestore(t, papa, before)
	match(t, mama, typed, bank)
	syncBoth(t, papa, mama)
	if f := must(cellsOf(papa.db, typed.ID)); only(t, papa).StatementID() != bankID || f[matchField+bankID] == "" {
		t.Errorf("the match is gone: %v", f)
	}
}

// A restore of an older version leaves no mark: its deletes pass for a person's, as ever.
func TestImportAgainAfterOldRestore(t *testing.T) {
	s := newNode(t, testKey()).Store
	bank := payment(bankID, 152000)
	must(s.Import([]Entry{bank}))
	if err := s.write(bankID, map[string]string{"deleted": "1"}, false); err != nil {
		t.Fatal(err)
	}
	if known := must(s.Seen([]Entry{bank})); !known[bankID] {
		t.Error("the payment counts as new")
	}
	if n := must(s.Import([]Entry{bank})); n != 0 {
		t.Errorf("added %d", n)
	}
}

// The months the app added since the backup stay if the backup's series runs, as it would add them to the backup too. A restore
// that takes a month away takes it for good: added anew within the hour, it would undo the restore, or count beside its
// payment once the statement is loaded again.
func TestMonthsAfterRestore(t *testing.T) {
	bank := payment(bankID, 50000_00)
	bank.Date = "2026-12-05"
	deleteDecember := func(t *testing.T, s *Store) {
		t.Helper()
		if err := s.Backup(); err != nil { // "Deleted entries" looks there
			t.Fatal(err)
		}
		mustDelete(t, s, entryOn(t, s, "2026-12-05").ID)
	}
	for name, c := range map[string]struct {
		before, since func(t *testing.T, s *Store)
		want          []string
	}{
		"the series is in the backup": {want: []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"}},
		"stopped in the backup, started again since": {
			before: func(t *testing.T, s *Store) { mustSetRepeat(t, s, only(t, s), false) },
			since:  func(t *testing.T, s *Store) { mustSetRepeat(t, s, only(t, s), true); mustRepeat(t, s, "2026-12-15") },
			want:   []string{"2027-01-05", "2026-10-05"},
		},
		"started since": {
			before: func(t *testing.T, s *Store) { mustDelete(t, s, only(t, s).ID); mustSave(t, s, expense("Еда", 100)) },
			since:  func(t *testing.T, s *Store) { mustSetRepeat(t, s, only(t, s), true); mustRepeat(t, s, "2027-01-15") },
			want:   []string{"2026-12-01"},
		},
		"stopped since": {
			since: func(t *testing.T, s *Store) { mustSetRepeat(t, s, entryOn(t, s, "2026-12-05"), false) },
			want:  []string{"2026-12-05", "2026-11-05", "2026-10-05"},
		},
		"one deleted by a person since": {
			since: func(t *testing.T, s *Store) { mustDelete(t, s, entryOn(t, s, "2026-12-05").ID) },
			want:  []string{"2027-01-05", "2026-11-05", "2026-10-05"},
		},
		"one deleted by a person and brought back since": {
			since: func(t *testing.T, s *Store) { deleteDecember(t, s); revive(t, s, "Жильё") },
			want:  []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"},
		},
		"one deleted in the backup, brought back since": {
			before: func(t *testing.T, s *Store) { mustRepeat(t, s, "2026-12-15"); deleteDecember(t, s) },
			since:  func(t *testing.T, s *Store) { revive(t, s, "Жильё") },
			want:   []string{"2027-01-05", "2026-11-05", "2026-10-05"},
		},
		"all taken away by a restore of another backup before": {
			since: func(t *testing.T, s *Store) {
				empty := newNode(t, testKey()).Store
				mustSave(t, empty, expense("Еда", 100))
				mustRestore(t, s, backupNow(t, empty))
			},
			want: []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"},
		},
		"one deleted by a person, then a restore of another backup": {
			since: func(t *testing.T, s *Store) {
				mustDelete(t, s, entryOn(t, s, "2026-12-05").ID)
				empty := newNode(t, testKey()).Store
				mustSave(t, empty, expense("Еда", 100))
				mustRestore(t, s, backupNow(t, empty))
			},
			want: []string{"2027-01-05", "2026-11-05", "2026-10-05"},
		},
		"one matched with a payment a person deleted elsewhere": {
			since: func(t *testing.T, s *Store) {
				mama := newNode(t, testKey()).Store
				must(mama.Import([]Entry{bank}))
				mustDelete(t, mama, bankID)
				match(t, s, entryOn(t, s, "2026-12-05"), bank)
				syncBoth(t, s, mama)
			},
			want: []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"},
		},
		"one matched with a payment, whose statement is loaded again": {
			since: func(t *testing.T, s *Store) { match(t, s, entryOn(t, s, "2026-12-05"), bank) },
			want:  []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			startRent(t, s, "2026-10-05")
			if c.before != nil {
				c.before(t, s)
			}
			before := backupNow(t, s)
			mustRepeat(t, s, "2026-12-15")
			if c.since != nil {
				c.since(t, s)
			}
			undo, had := backupNow(t, s), dates(t, s)
			mustRestore(t, s, before)
			if strings.Contains(name, "loaded again") {
				must(s.Import([]Entry{bank}))
			}
			for range 2 {
				mustRepeat(t, s, "2027-01-15")
				if got := dates(t, s); !slices.Equal(got, c.want) {
					t.Fatalf("months %v, want %v", got, c.want)
				}
			}
			mustRestore(t, s, undo)
			if got := dates(t, s); !slices.Equal(got[len(got)-len(had):], had) || len(got) > len(had)+1 {
				t.Errorf("months %v after the restore was undone, want %v and January at most", got, had)
			}
			mustRestore(t, s, before)
			if got := dates(t, s); name == "the series is in the backup" && !slices.Equal(got, c.want) {
				t.Errorf("months %v after one more restore, want %v", got, c.want)
			}
		})
	}
}

// A month that stays is what the app would add to the backup: nothing that was done to it since, nor to the month before.
func TestMonthsStayAsTheBackupHasThem(t *testing.T) {
	s := newNode(t, testKey()).Store
	rent := startRent(t, s, "2026-10-05")
	before := backupNow(t, s)
	mustRepeat(t, s, "2026-12-15")
	want := entryOn(t, s, "2026-12-05")
	dearer := rent
	dearer.Amount, dearer.Note = 70000_00, "с парковкой"
	if err := s.Update(rent, dearer); err != nil {
		t.Fatal(err)
	}
	moved := want
	moved.Date, moved.Amount, moved.Currency = "2026-11-30", 999, "USD"
	if err := s.Update(want, moved); err != nil {
		t.Fatal(err)
	}
	must(s.RenameCategory(Expense, "Жильё", "Дом"))
	mustRestore(t, s, before)
	if got := entryOn(t, s, "2026-12-05"); got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got := dates(t, s); len(got) != 3 {
		t.Errorf("months %v", got)
	}
}

// Two devices that restore one backup apart, whatever each knew by then, end up with every month once. A month deleted by
// a person stays deleted, and one matched with a payment leaves with it, to come back with the statement.
func TestMonthsAfterRestoreOnTwoDevices(t *testing.T) {
	bank := payment(bankID, 50000_00)
	bank.Date = "2026-12-05"
	all := []string{"2027-01-05", "2026-12-05", "2026-11-05", "2026-10-05"}
	noDecember := []string{"2027-01-05", "2026-11-05", "2026-10-05"}
	for name, c := range map[string]struct {
		mama func(t *testing.T, s *Store) // what she does before her restore, unheard of on Papa's device
		want []string
	}{
		"nothing": {func(*testing.T, *Store) {}, all},
		"an edit": {func(t *testing.T, s *Store) {
			e := entryOn(t, s, "2026-12-05")
			dearer := e
			dearer.Amount = 70000_00
			if err := s.Update(e, dearer); err != nil {
				t.Fatal(err)
			}
		}, all},
		"a delete": {func(t *testing.T, s *Store) { mustDelete(t, s, entryOn(t, s, "2026-12-05").ID) }, noDecember},
		"a match":  {func(t *testing.T, s *Store) { match(t, s, entryOn(t, s, "2026-12-05"), bank) }, noDecember},
	} {
		for _, first := range []int{0, 1} {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			startRent(t, papa, "2026-10-05")
			before := backupNow(t, papa)
			mustRepeat(t, papa, "2026-12-15")
			syncBoth(t, papa, mama)
			c.mama(t, mama)
			mustRestore(t, papa, before)
			mustRestore(t, mama, before)
			d := []*Store{papa, mama}
			syncBoth(t, d[first], d[1-first])
			for _, s := range d {
				mustRepeat(t, s, "2027-01-15")
				for _, e := range must(s.Entries()) {
					if e.Amount != 50000_00 {
						t.Errorf("%s: %+v is not as the backup has it", name, e)
					}
				}
			}
			syncBoth(t, d[first], d[1-first])
			for _, s := range d {
				if got := dates(t, s); !slices.Equal(got, c.want) {
					t.Fatalf("%s: months %v, want %v", name, got, c.want)
				}
			}
			if name == "a match" {
				for _, s := range d {
					must(s.Import([]Entry{bank}))
				}
				syncBoth(t, d[first], d[1-first])
				if got := dates(t, papa); !slices.Equal(got, all) {
					t.Fatalf("months %v with the statement loaded again, want %v", got, all)
				}
			}
		}
	}
}

// csvRow is what a CSV file keeps of e, saved with that ID.
func csvRow(e Entry, id string) Entry {
	return Entry{ID: id, Kind: e.Kind, Date: e.Date, Category: e.Category, Amount: e.Amount, Currency: e.Currency, Note: e.Note, Author: e.Author}
}

// A CSV file saved while a payment lived under the ID a restore gave it still means that payment, whichever ID it names:
// it comes in once, and as the statement's.
func TestCSVBetweenRestores(t *testing.T) {
	bank := payment(bankID, 152000)
	for id, what := range map[string]string{bankID: "the payment's own ID", revived(bankID): "the ID it had, as older versions save it"} {
		for name, do := range map[string]func(t *testing.T, papa, mama *Store, before string, row Entry){
			"loaded beside a match": func(t *testing.T, papa, mama *Store, _ string, row Entry) {
				match(t, papa, mustSave(t, papa, expense("Продукты", 150000)), bank)
				syncBoth(t, papa, mama)
				if n := must(papa.Import([]Entry{row})); n != 0 {
					t.Errorf("added %d beside the entry that stands for it", n)
				}
			},
			"loaded, then its statement": func(t *testing.T, papa, mama *Store, _ string, row Entry) {
				must(papa.Import([]Entry{row}))
				if e := only(t, papa); !e.Confirmed() || e.Category != row.Category {
					t.Errorf("%+v is not the statement's payment as the file has it", e)
				}
				if known := must(papa.Seen([]Entry{bank})); !known[bankID] {
					t.Error("the payment counts as new")
				}
				syncBoth(t, papa, mama)
				must(mama.Import([]Entry{bank}))
			},
			"loaded, taken away and loaded once more": func(t *testing.T, papa, mama *Store, before string, row Entry) {
				must(papa.Import([]Entry{row}))
				syncBoth(t, papa, mama)
				mustRestore(t, mama, before)
				syncBoth(t, papa, mama)
				must(papa.Import([]Entry{row}))
				must(papa.Import([]Entry{bank}))
			},
			"loaded on two devices": func(t *testing.T, papa, mama *Store, _ string, row Entry) {
				must(papa.Import([]Entry{row}))
				must(mama.Import([]Entry{bank}))
			},
		} {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			before := backupNow(t, papa)
			must(papa.Import([]Entry{bank}))
			mustRestore(t, papa, before)
			must(papa.Import([]Entry{bank}))
			live := only(t, papa)
			live.Category = "Продукты" // a person's choice, which the file keeps
			row := csvRow(live, id)
			if n := must(papa.Import([]Entry{row})); n != 0 {
				t.Fatalf("%s: the file adds %d to the ledger it was saved from", what, n)
			}
			mustRestore(t, papa, before)
			syncBoth(t, papa, mama)
			do(t, papa, mama, before, row)
			syncBoth(t, papa, mama)
			wantPayments(t, papa, bankID)
			if t.Failed() {
				t.Fatalf("%s, %s", what, name)
			}
		}
	}
}

// A CSV file brings a typed entry back as typed. What it was matched with before the restore was a guess, maybe the one the
// restore was to undo: the right payment must still find it.
func TestCSVBringsTypedEntryBackUnmatched(t *testing.T) {
	wrong, right := payment(bankID, 150000), payment(bankID2, 150000)
	s := newNode(t, testKey()).Store
	before := backupNow(t, s)
	typed := mustSave(t, s, expense("Продукты", 150000))
	match(t, s, typed, wrong)
	mustRestore(t, s, before)
	must(s.Import([]Entry{csvRow(typed, typed.ID)}))
	if e := only(t, s); e.Statement != "" {
		t.Fatalf("%+v still stands for the wrong payment", e)
	}
	match(t, s, only(t, s), right)
	wantPayments(t, s, bankID2)
}

// A payment that came back from a CSV file goes into the next one under its own ID too.
func TestPaymentIDAfterCSV(t *testing.T) {
	bank := payment(bankID, 152000)
	s := newNode(t, testKey()).Store
	before := backupNow(t, s)
	must(s.Import([]Entry{bank}))
	for range 3 {
		if e := only(t, s); e.PaymentID() != bankID {
			t.Fatalf("%+v goes by %s", e, e.PaymentID())
		}
		mustRestore(t, s, before)
		must(s.Import([]Entry{csvRow(bank, bankID)}))
	}
	typed := mustSave(t, s, expense("Продукты", 300))
	match(t, s, typed, payment(bankID2, 300))
	if e := entryOn(t, s, typed.Date); e.PaymentID() != typed.ID {
		t.Errorf("a typed entry goes by its payment's ID %s", e.PaymentID())
	}
}

// Papa matches an entry Mama has deleted, then restores a backup without it: the delete is hers, and no word of the match
// travels on.
func TestForgetMatchOfDeletedBeforeRestore(t *testing.T) {
	papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	before := backupNow(t, papa)
	typed := mustSave(t, papa, expense("Продукты", 150000))
	syncBoth(t, papa, mama)
	mustDelete(t, mama, typed.ID)
	match(t, papa, typed, payment(bankID, 152000))
	mustRestore(t, papa, before)
	syncBoth(t, papa, mama)
	if f := must(cellsOf(papa.db, typed.ID)); f["undone"] != "1" || f["statement"] != "" {
		t.Errorf("a delete by a person leaves %v", f)
	}
}

// Months stay on a device whose clock is years behind too.
func TestMonthsAfterRestoreOnASlowClock(t *testing.T) {
	s := newNode(t, testKey()).Store
	year := time.Now().Year() + 3 // for the ledger, the clock here is that much behind
	startRent(t, s, fmt.Sprintf("%d-10-05", year))
	before := backupNow(t, s)
	mustRepeat(t, s, fmt.Sprintf("%d-12-15", year))
	mustRestore(t, s, before)
	if got := dates(t, s); len(got) != 3 {
		t.Errorf("months %v", got)
	}
}
