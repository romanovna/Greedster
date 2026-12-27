package ledger

import (
	"context"
	"errors"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// takeBackup backs s up as the daily backup of 2026-11-<day>.
func takeBackup(t *testing.T, s *Store, day int) {
	t.Helper()
	name := time.Date(2026, 11, day, 0, 0, 0, 0, time.Local).Format(dailyName) + ".db"
	if err := s.snapshot(filepath.Join(s.backupDir(), name)); err != nil {
		t.Fatal(err)
	}
}

func mustDelete(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.Delete(id); err != nil {
		t.Fatal(err)
	}
}

// revive brings back everything the list offers, which must be entries of these categories, the last deleted first.
func revive(t *testing.T, s *Store, categories ...string) {
	t.Helper()
	es := must(s.Deleted(t.Context()))
	var got []string
	for _, e := range es {
		got = append(got, e.Category)
	}
	if !slices.Equal(got, categories) {
		t.Fatalf("deleted entries %q, want %q", got, categories)
	}
	if n := must(s.Revive(es)); n != len(es) {
		t.Fatalf("%d of %d entries are back", n, len(es))
	}
}

func syncTo(t *testing.T, to, from *Node) {
	t.Helper()
	if err := to.SyncWith(t.Context(), serve(t, from)); err != nil {
		t.Fatal(err)
	}
}

// Bringing an entry back leaves everything done since the backup as it is, unlike a restore of that backup.
func TestRevive(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	s := papa.Store
	food := mustSave(t, s, Entry{Kind: Expense, Date: "2026-11-01", Category: "Еда", Amount: 150000, Currency: "RUB",
		Note: "рынок", Author: "Мама", Checked: "import"})
	cat := mustSave(t, s, expense("Кот", 70000))
	takeBackup(t, s, 1)
	food.Amount = 152000
	mustSave(t, s, food)
	takeBackup(t, s, 2)
	cat.Amount = 90000
	mustSave(t, s, cat)
	cafe := mustSave(t, s, expense("Кафе", 30000))
	brief := mustSave(t, s, expense("Такси", 40000))
	mustDelete(t, s, brief.ID) // no backup ever held it
	mustDelete(t, s, food.ID)
	takeBackup(t, s, 3) // the day after: the newest backup knows only that they are deleted

	es := must(s.Deleted(t.Context()))
	if len(es) != 1 || es[0].Entry != food {
		t.Fatalf("deleted entries %v, want the last backup of %v", es, food)
	}
	if ago := time.Since(es[0].Deleted); ago < 0 || ago > time.Minute {
		t.Errorf("deleted %v ago, want just now", ago)
	}
	revive(t, s, "Еда")
	food.ID = revived(food.ID)
	want := []Entry{food, cat, cafe}
	syncTo(t, mama, papa)
	for _, s := range []*Store{papa.Store, mama.Store} {
		got := must(s.Entries())
		for _, e := range want {
			if !slices.Contains(got, e) {
				t.Errorf("no %v among %v", e, got)
			}
		}
		if len(got) != len(want) {
			t.Errorf("entries %v, want %v", got, want)
		}
	}
	revive(t, s) // nothing is left to bring back

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Deleted(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled read gives %v", err)
	}
}

// Papa brings an entry back and corrects it; Mama, not synced since, brings it back later from an older backup.
// The family ends up with one entry, and it is the corrected one.
func TestReviveTwoDevices(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	food := mustSave(t, papa.Store, expense("Еда", 100))
	syncTo(t, mama, papa)
	takeBackup(t, mama.Store, 1)
	food.Note = "рынок"
	mustSave(t, papa.Store, food)
	takeBackup(t, papa.Store, 2)
	mustDelete(t, papa.Store, food.ID)
	syncTo(t, mama, papa)

	revive(t, papa.Store, "Еда")
	food.ID = revived(food.ID)
	food.Amount = 200
	mustSave(t, papa.Store, food)
	time.Sleep(5 * time.Millisecond) // later by the clock too, or a fresh timestamp would not beat Papa's edit
	revive(t, mama.Store, "Еда")
	syncTo(t, mama, papa)
	syncTo(t, papa, mama)
	for _, n := range []*Node{papa, mama} {
		if got := must(n.Store.Entries()); len(got) != 1 || got[0] != food {
			t.Errorf("entries %v, want only %v", got, food)
		}
	}
}

// An entry brought back and deleted again the same day is in no backup under its new ID, only under the old one.
func TestReviveAgain(t *testing.T) {
	s := newNode(t, testKey()).Store
	food := mustSave(t, s, expense("Еда", 100))
	takeBackup(t, s, 1)
	id := food.ID
	for range 3 {
		mustDelete(t, s, id)
		revive(t, s, "Еда")
		id = revived(id)
		if got := must(s.Entries()); len(got) != 1 || got[0].ID != id || got[0].Amount != 100 {
			t.Fatalf("entries %v, want the entry under %s", got, id)
		}
	}
	// A restore of the backup that knows the first ID only keeps the entry where it is.
	if err := s.Restore(must(s.Backups(t.Context()))[0].Path); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Entries()); len(got) != 1 || got[0].ID != id {
		t.Errorf("after a restore: %v, want the entry under %s", got, id)
	}
}

// A month of a series brought back is that month's entry: the app does not add the month beside it.
func TestReviveMonth(t *testing.T) {
	s := newNode(t, testKey()).Store
	rent := mustSave(t, s, Entry{Kind: Expense, Date: "2026-09-05", Category: "Дом", Amount: 100, Currency: "RUB"})
	if _, err := s.SetRepeat(rent, true); err != nil {
		t.Fatal(err)
	}
	if n := must(s.Repeat("2026-11-10")); n != 2 {
		t.Fatalf("%d months added, want October and November", n)
	}
	takeBackup(t, s, 10)
	mustDelete(t, s, must(s.Entries())[0].ID)
	revive(t, s, "Дом")
	if n := must(s.Repeat("2026-11-10")); n != 0 {
		t.Errorf("%d months added again", n)
	}
	var dates []string
	for _, e := range must(s.Entries()) {
		dates = append(dates, e.Date)
	}
	if want := []string{"2026-11-05", "2026-10-05", "2026-09-05"}; !slices.Equal(dates, want) {
		t.Errorf("entries of %q, want %q", dates, want)
	}
}

// A series goes on until its rule is stopped, and deleting its entries does not stop it: with none left it only rests.
// One brought back wakes it, so the months missed since come too, as after a restore; the deleted ones stay deleted.
func TestReviveWakesSeries(t *testing.T) {
	s := newNode(t, testKey()).Store
	rent := mustSave(t, s, Entry{Kind: Expense, Date: "2026-09-05", Category: "Дом", Amount: 100, Currency: "RUB"})
	if _, err := s.SetRepeat(rent, true); err != nil {
		t.Fatal(err)
	}
	must(s.Repeat("2026-11-10"))
	takeBackup(t, s, 10)
	for _, e := range must(s.Entries()) {
		mustDelete(t, s, e.ID)
	}
	if n := must(s.Repeat("2027-01-10")); n != 0 {
		t.Fatalf("%d months added to a series without entries", n)
	}
	es := slices.DeleteFunc(must(s.Deleted(t.Context())), func(e DeletedEntry) bool { return e.Date != rent.Date })
	must(s.Revive(es))
	must(s.Repeat("2027-01-10"))
	var dates []string
	for _, e := range must(s.Entries()) {
		dates = append(dates, e.Date)
	}
	if want := []string{"2027-01-05", "2026-12-05", "2026-09-05"}; !slices.Equal(dates, want) {
		t.Errorf("entries of %q, want %q", dates, want)
	}
}

// A restore deletes what the family added since the backup; its undo backup still holds that.
func TestReviveAfterRestore(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Еда", 100))
	takeBackup(t, s, 1)
	mustSave(t, s, expense("Кафе", 300))
	if err := s.Restore(must(s.backupFiles())[0].Path); err != nil {
		t.Fatal(err)
	}
	revive(t, s, "Кафе")
	if got := must(s.Entries()); len(got) != 2 {
		t.Errorf("entries %v, want both", got)
	}
}

// While the list is open, the entry syncs in as brought back and deleted once more: it stays deleted, and Revive says so.
func TestReviveLosesToNewerDelete(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	food := mustSave(t, papa.Store, expense("Еда", 100))
	takeBackup(t, papa.Store, 1)
	syncTo(t, mama, papa)
	takeBackup(t, mama.Store, 1)
	mustDelete(t, papa.Store, food.ID)
	syncTo(t, mama, papa)
	open := must(mama.Store.Deleted(t.Context()))
	revive(t, papa.Store, "Еда")
	mustDelete(t, papa.Store, revived(food.ID))
	syncTo(t, mama, papa)
	if n := must(mama.Store.Revive(open)); n != 0 || len(must(mama.Store.Entries())) != 0 {
		t.Errorf("%d entries are back over a newer delete", n)
	}
}

// Anyone can drop a file into the backups folder. Its half entries are not offered, and a timestamp at the ceiling
// must not reach the family: no edit would ever win over it.
func TestRevivePlantedBackup(t *testing.T) {
	s := newNode(t, testKey()).Store
	food, junk := mustSave(t, s, expense("Еда", 100)), mustSave(t, s, expense("Дом", 200))
	mustDelete(t, s, food.ID)
	mustDelete(t, s, junk.ID)
	takeBackup(t, s, 1) // a whole database, with the cells below planted into it
	p := must(Open(must(s.backupFiles())[0].Path))
	if _, err := p.db.Exec(`DELETE FROM cells`); err != nil {
		t.Fatal(err)
	}
	whole := fieldsOf(food)
	whole["author"] = food.Author
	for id, f := range map[string]map[string]string{food.ID: whole, junk.ID: {"kind": "expense", "date": "9999-99-99", "category": "Дом", "amount": "-5", "currency": "rub"}} {
		for k, v := range f {
			if _, err := p.db.Exec(upsertSQL, id, k, v, int64(math.MaxInt64), "planter"); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.Close()

	revive(t, s, "Еда")
	food.ID, food.Amount = revived(food.ID), 300
	mustSave(t, s, food)
	if got := must(s.Entries()); len(got) != 1 || got[0] != food {
		t.Errorf("entries %v, want the edit %v", got, food)
	}
}

// match makes the typed entry stand for the payment, as an import of the statement does.
func match(t *testing.T, s *Store, typed, bank Entry) {
	t.Helper()
	if _, err := s.ImportStatement(nil, []Match{{typed, bank}}); err != nil {
		t.Fatal(err)
	}
}

// A deleted entry whose payment a live entry stands for would count the payment twice: it is not offered, and one
// chosen before that came to be so does not come back.
func TestRevivePaymentOnce(t *testing.T) {
	bank := payment(bankID, 152000)
	old := bank // as versions before the field "statement" imported it
	old.Checked = ""
	importOld := func(t *testing.T, s *Store) {
		t.Helper()
		must(s.Import([]Entry{old}))
		if err := s.write(bankID, map[string]string{"checked": "import"}, false); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		lose func(t *testing.T, papa, mama *Node, typed Entry) // the entry in question goes from Papa's journal
		come func(t *testing.T, papa, mama *Node, typed Entry) // and its payment gets there
	}{
		"the statement read again": {func(t *testing.T, papa, _ *Node, typed Entry) {
			match(t, papa.Store, typed, bank)
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			must(papa.Store.Import([]Entry{bank}))
		}},
		"edited after the match": {func(t *testing.T, papa, _ *Node, typed Entry) {
			match(t, papa.Store, typed, bank)
			typed = only(t, papa.Store)
			typed.Amount = 170000
			mustSave(t, papa.Store, typed)
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			must(papa.Store.Import([]Entry{bank}))
		}},
		"matched by a version that did not keep the payment": {func(t *testing.T, papa, _ *Node, typed Entry) {
			if err := papa.Store.write(typed.ID, map[string]string{"statement": stated(bankID, typed)}, false); err != nil {
				t.Fatal(err)
			}
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			must(papa.Store.Import([]Entry{bank}))
		}},
		"no backup since the match": {func(t *testing.T, papa, _ *Node, typed Entry) {
			match(t, papa.Store, typed, bank)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			must(papa.Store.Import([]Entry{bank}))
		}},
		"deleted before the match synced in": {func(t *testing.T, papa, _ *Node, typed Entry) {
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, mama *Node, typed Entry) {
			match(t, mama.Store, typed, bank)
			syncTo(t, papa, mama)
		}},
		"another entry matched": {func(t *testing.T, papa, _ *Node, typed Entry) {
			match(t, papa.Store, typed, bank)
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			match(t, papa.Store, mustSave(t, papa.Store, expense("Еда", 152000)), bank)
		}},
		"the payment deleted, a typed entry matched": {func(t *testing.T, papa, _ *Node, typed Entry) {
			must(papa.Store.Import([]Entry{bank}))
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, bankID)
		}, func(t *testing.T, papa, mama *Node, typed Entry) {
			match(t, mama.Store, typed, bank)
			syncTo(t, papa, mama)
		}},
		"the payment of an older version deleted, a typed entry matched": {func(t *testing.T, papa, _ *Node, typed Entry) {
			importOld(t, papa.Store)
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, bankID)
		}, func(t *testing.T, papa, mama *Node, typed Entry) {
			match(t, mama.Store, typed, bank)
			syncTo(t, papa, mama)
		}},
		"the payment imported by an older version": {func(t *testing.T, papa, _ *Node, typed Entry) {
			match(t, papa.Store, typed, bank)
			takeBackup(t, papa.Store, 2)
			mustDelete(t, papa.Store, typed.ID)
		}, func(t *testing.T, papa, _ *Node, _ Entry) {
			importOld(t, papa.Store)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			papa, mama := newNode(t, testKey()), newNode(t, testKey())
			typed := mustSave(t, papa.Store, expense("Продукты", 150000))
			syncTo(t, mama, papa)
			takeBackup(t, papa.Store, 1)
			c.lose(t, papa, mama, typed)
			open := must(papa.Store.Deleted(t.Context()))
			if len(open) != 1 {
				t.Fatalf("deleted entries %v, want the one whose payment is not in the journal", open)
			}
			c.come(t, papa, mama, typed)
			want := only(t, papa.Store)
			if es := must(papa.Store.Deleted(t.Context())); len(es) != 0 {
				t.Errorf("%v is offered beside %v", es, want)
			}
			if n := must(papa.Store.Revive(open)); n != 0 {
				t.Errorf("%d entries are back, want none", n)
			}
			if got := only(t, papa.Store); got != want {
				t.Errorf("the journal holds %v, want %v", got, want)
			}
		})
	}
}

// Mama deletes her entry before Papa's match with a statement reaches her, so the payment comes in by itself.
func TestReviveAfterLostPayment(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	typed := mustSave(t, mama.Store, expense("Продукты", 150000))
	syncTo(t, papa, mama)
	match(t, papa.Store, typed, payment(bankID, 150000))
	takeBackup(t, papa.Store, 1)
	mustDelete(t, mama.Store, typed.ID)
	syncTo(t, papa, mama)
	revive(t, papa.Store)
	if e := only(t, papa.Store); e.ID != bankID {
		t.Errorf("the journal holds %v, want the payment", e)
	}
}

// With its payment not in the journal the entry comes back whole, its match included. It is offered again once the
// person deletes the payment that came in its place.
func TestReviveWithMatch(t *testing.T) {
	s := newNode(t, testKey()).Store
	bank := payment(bankID, 152000)
	match(t, s, mustSave(t, s, expense("Продукты", 150000)), bank)
	typed := only(t, s)
	kept := must(cellsOf(s.db, typed.ID))
	takeBackup(t, s, 1)
	mustDelete(t, s, typed.ID)
	revive(t, s, "Продукты")
	typed.ID = revived(typed.ID)
	if got := only(t, s); got != typed || !got.Confirmed() || !maps.Equal(must(cellsOf(s.db, typed.ID)), kept) {
		t.Errorf("back is %v, want %v with its match", got, typed)
	}
	if n := must(s.Import([]Entry{bank})); n != 0 {
		t.Errorf("the statement read again added %d entries beside it", n)
	}

	mustDelete(t, s, typed.ID)
	must(s.Import([]Entry{bank}))
	revive(t, s)
	// As a version that knows no statements deletes it: their fields stay.
	if err := s.write(bankID, map[string]string{"deleted": "1"}, false); err != nil {
		t.Fatal(err)
	}
	revive(t, s, "Продукты")
	typed.ID = revived(typed.ID)
	if got := only(t, s); got != typed {
		t.Errorf("back is %v, want %v", got, typed)
	}
}

// Of two deleted entries that stand for one payment only one comes back, whichever is first.
func TestReviveTwoOfOnePayment(t *testing.T) {
	bank := payment(bankID, 152000)
	for name, lose := range map[string]func(t *testing.T, s *Store, typed Entry){
		"both matched": func(t *testing.T, s *Store, typed Entry) {
			match(t, s, typed, bank)
			takeBackup(t, s, 2)
			mustDelete(t, s, typed.ID)
			other := mustSave(t, s, expense("Еда", 152000))
			match(t, s, other, bank)
			takeBackup(t, s, 3)
			mustDelete(t, s, other.ID)
		},
		"the payment and one matched after the last backup": func(t *testing.T, s *Store, typed Entry) {
			match(t, s, typed, bank)
			mustDelete(t, s, typed.ID)
			must(s.Import([]Entry{bank}))
			takeBackup(t, s, 2)
			mustDelete(t, s, bankID)
		},
	} {
		for _, first := range []int{0, 1} {
			s := newNode(t, testKey()).Store
			typed := mustSave(t, s, expense("Продукты", 150000))
			takeBackup(t, s, 1)
			lose(t, s, typed)
			es := must(s.Deleted(t.Context()))
			if len(es) != 2 {
				t.Fatalf("%s: deleted entries %v, want both", name, es)
			}
			if n := must(s.Revive([]DeletedEntry{es[first], es[1-first]})); n != 1 {
				t.Errorf("%s: %d entries are back, want one", name, n)
			}
			if got := only(t, s); got.ID != revived(es[first].ID) {
				t.Errorf("%s: the journal holds %v, want %v", name, got, es[first])
			}
		}
	}
}

// Payments of two statements claimed the entry, and only the one it lost to the other match is in the journal.
func TestReviveOneOfTwoClaims(t *testing.T) {
	papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	typed := mustSave(t, papa, expense("Продукты", 150000))
	takeBackup(t, papa, 1)
	syncBoth(t, papa, mama)
	match(t, papa, typed, payment(bankID, 152000))
	match(t, mama, typed, payment(bankID2, 150000))
	syncBoth(t, papa, mama)
	mustDelete(t, papa, typed.ID)
	only(t, papa)
	revive(t, papa, "Продукты")
}

// Another device brought the entry back while the list was open: it is back, not in its own way.
func TestReviveAlreadyBack(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	match(t, papa.Store, mustSave(t, papa.Store, expense("Продукты", 150000)), payment(bankID, 152000))
	takeBackup(t, papa.Store, 1)
	syncTo(t, mama, papa)
	takeBackup(t, mama.Store, 1)
	mustDelete(t, papa.Store, only(t, papa.Store).ID)
	syncTo(t, mama, papa)
	open := must(mama.Store.Deleted(t.Context()))
	revive(t, papa.Store, "Продукты")
	syncTo(t, mama, papa)
	if n := must(mama.Store.Revive(open)); n != 1 {
		t.Errorf("%d entries are back, want one", n)
	}
	only(t, mama.Store)
}
