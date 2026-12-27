package ledger

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	bankID  = "BANKAAAAAAAAAAAAAAAAAAAAAA"
	bankID2 = "BANKBBBBBBBBBBBBBBBBBBBBBB"
)

// payment is an entry of a bank statement.
func payment(id string, amount int64) Entry {
	return Entry{ID: id, Kind: Expense, Date: "2026-12-03", Category: "Прочее", Amount: amount, Currency: "RUB", Note: "MAKRO", Author: "Папа", Checked: "import"}
}

func only(t *testing.T, s *Store) Entry {
	t.Helper()
	es := must(s.Entries())
	if len(es) != 1 {
		t.Fatalf("want one entry, got %+v", es)
	}
	return es[0]
}

// A typed entry a statement confirms takes the statement's amount on every device and stays the family's own in
// everything else. An edit of its sum or date ends that, also one by a version that knows nothing of statements.
func TestStatementConfirmsTypedEntry(t *testing.T) {
	papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	typed := mustSave(t, papa, Entry{Kind: Expense, Date: "2026-12-02", Category: "Продукты", Amount: 150000, Currency: "RUB", Note: "рынок", Author: "Мама"})
	if typed.Confirmed() {
		t.Error("an entry typed by hand is confirmed before any statement")
	}
	bank := payment(bankID, 152000)
	added, err := papa.ImportStatement([]Entry{payment(bankID2, 300)}, []Match{{typed, bank}})
	if err != nil || added != 1 {
		t.Fatalf("added %d, %v; want only the other one", added, err)
	}
	if _, err := mama.Merge(must(papa.All())); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{papa, mama} {
		es := must(s.Entries())
		i := slices.IndexFunc(es, func(e Entry) bool { return e.ID == typed.ID })
		if len(es) != 2 || i < 0 {
			t.Fatalf("holds %+v; want the typed entry and the imported one", es)
		}
		want := typed
		want.Amount, want.Statement, want.Bank = 152000, bankID+" 2026-12-02 expense 152000 RUB", bank.Note
		if es[i] != want {
			t.Errorf("the typed entry is %+v\nwant %+v", es[i], want)
		}
		if !es[0].Confirmed() || !es[1].Confirmed() {
			t.Errorf("both are in the statement, but confirmed are %t, %t", es[0].Confirmed(), es[1].Confirmed())
		}
		mustSave(t, s, es[i])
		if slices.ContainsFunc(must(s.All()), func(c Cell) bool { return c.Field == "bank" }) {
			t.Error("the bank's note of a typed entry is stored twice: its match has it")
		}
	}

	// The next import of the statement: its entry is in already, whatever became of the typed one.
	if n, err := papa.ImportStatement([]Entry{payment(bankID2, 300)}, nil); err != nil || n != 0 {
		t.Errorf("added %d, %v again", n, err)
	}

	for name, edit := range map[string]map[string]string{
		"amount": {"amount": "150000", "currency": "RUB"},
		"date":   {"date": "2026-12-01"},
	} {
		s := newNode(t, testKey()).Store
		if _, err := s.Merge(must(papa.All())); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{typed.ID, bankID2} { // as an older version writes an edit: the fields alone
			if err := s.write(id, edit, false); err != nil {
				t.Fatal(err)
			}
		}
		for _, e := range must(s.Entries()) {
			if e.Confirmed() {
				t.Errorf("still confirmed after an edit of its %s: %+v", name, e)
			}
		}
		if err := s.write(typed.ID, map[string]string{"amount": "152000", "currency": "RUB", "date": "2026-12-02", "note": "Makro", "category": "Еда"}, false); err != nil {
			t.Fatal(err)
		}
		es := must(s.Entries())
		if i := slices.IndexFunc(es, func(e Entry) bool { return e.ID == typed.ID }); !es[i].Confirmed() {
			t.Errorf("not confirmed with the statement's sum and date back: %+v", es[i])
		}
	}
}

// What a person did on another device before the import reached it wins over the statement. A payment is not lost by it:
// that person deleted their own entry, not knowing it stood for the bank's.
func TestStatementYieldsToEdits(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, s *Store, e Entry)
		want func(t *testing.T, s *Store)
	}{
		"amount": {
			func(t *testing.T, s *Store, e Entry) {
				was := e
				e.Amount = 170000
				if err := s.Update(was, e); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, s *Store) {
				if e := only(t, s); e.Amount != 170000 || e.Confirmed() || e.StatementID() != bankID {
					t.Errorf("got %+v; want the person's amount, not confirmed, still standing for the statement's entry", e)
				}
			},
		},
		"delete": {
			func(t *testing.T, s *Store, e Entry) {
				if err := s.Delete(e.ID); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, s *Store) {
				want := payment(bankID, 152000)
				want.Statement = stated(bankID, want)
				if e := only(t, s); e != want {
					t.Errorf("got %+v\nwant the payment %+v in place of the deleted entry", e, want)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			typed := mustSave(t, papa, expense("Продукты", 150000))
			if _, err := mama.Merge(must(papa.All())); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Millisecond) // people edit later than they type; within a millisecond the two would tie
			c.do(t, mama, typed)
			if _, err := papa.ImportStatement(nil, []Match{{typed, payment(bankID, 152000)}}); err != nil {
				t.Fatal(err)
			}
			for _, d := range [][2]*Store{{papa, mama}, {mama, papa}} {
				if _, err := d[1].Merge(must(d[0].All())); err != nil {
					t.Fatal(err)
				}
			}
			c.want(t, papa)
			c.want(t, mama)
			if a, b := must(papa.All()), must(mama.All()); !slices.Equal(a, b) {
				t.Errorf("the devices differ:\n%v\n%v", a, b)
			}
		})
	}
}

// The question about a statement stays open while syncs come in. A payment whose typed entry is no longer the one
// matched is added like the rest, not lost; one another device imported meanwhile is not added again.
func TestStatementMatchOutdated(t *testing.T) {
	bank := payment(bankID, 152000)
	for name, c := range map[string]struct {
		meanwhile func(s *Store, e Entry) error
		added     int
		amounts   []int64
	}{
		"typed entry edited": {func(s *Store, e Entry) error {
			was := e
			e.Amount = 90000
			return s.Update(was, e)
		}, 1, []int64{90000, 152000}},
		"typed entry deleted": {func(s *Store, e Entry) error { return s.Delete(e.ID) }, 1, []int64{152000}},
		"typed entry stands for another": {func(s *Store, e Entry) error {
			_, err := s.ImportStatement(nil, []Match{{e, payment(bankID2, 150000)}})
			return err
		}, 1, []int64{150000, 152000}},
		"another entry stands for the payment": {func(s *Store, e Entry) error { // as another device matched it
			es, err := s.Import([]Entry{{ID: "TYPEDAAAAAAAAAAAAAAAAAAAAA", Kind: Expense, Date: "2026-12-02", Category: "Еда", Amount: 151000, Currency: "RUB"}})
			if err != nil || es != 1 {
				return fmt.Errorf("added %d, %w", es, err)
			}
			other := must(s.Entries())
			i := slices.IndexFunc(other, func(o Entry) bool { return o.ID != e.ID })
			_, err = s.ImportStatement(nil, []Match{{other[i], bank}})
			return err
		}, 0, []int64{150000, 152000}},
		"statement entry imported": {func(s *Store, e Entry) error { _, err := s.Import([]Entry{bank}); return err }, 0, []int64{150000, 152000}},
	} {
		s := newNode(t, testKey()).Store
		typed := mustSave(t, s, expense("Продукты", 150000))
		if err := c.meanwhile(s, typed); err != nil {
			t.Fatal(err)
		}
		added, err := s.ImportStatement(nil, []Match{{typed, bank}})
		if err != nil || added != c.added {
			t.Errorf("%s: added %d, %v; want %d", name, added, err, c.added)
		}
		var got []int64
		for _, e := range must(s.Entries()) {
			got = append(got, e.Amount)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.amounts) {
			t.Errorf("%s: amounts %v, want %v", name, got, c.amounts)
		}
	}
}

// While the question is open, a sync brings an entry that stands for a payment the question calls new: adding the
// payment too would count one purchase twice.
func TestStatementEntryStoodForMeanwhile(t *testing.T) {
	s := newNode(t, testKey()).Store
	bank := payment(bankID, 152000)
	if _, err := s.ImportStatement(nil, []Match{{mustSave(t, s, expense("Продукты", 150000)), bank}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ImportStatement([]Entry{bank}, nil); err != nil || n != 0 {
		t.Errorf("added %d, %v; want none", n, err)
	}
	// An older version deletes the entry: it does not know the field and leaves it.
	if err := s.write(only(t, s).ID, map[string]string{"deleted": "1"}, false); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ImportStatement([]Entry{bank}, nil); err != nil || n != 1 {
		t.Errorf("added %d, %v; want the payment, as no entry stands for it any more", n, err)
	}
}

// Versions before the field "statement" marked what they imported, not what of it the statement had: it shows by the ID.
func TestOldImportIsConfirmedUntilEdited(t *testing.T) {
	es := []Entry{payment("", 152000)}
	FillImportIDs(es)
	e := es[0]
	e.Category = "Продукты"
	if !e.Confirmed() {
		t.Error("an old import filed under another category is not confirmed")
	}
	for name, edit := range map[string]func(*Entry){
		"sum":  func(e *Entry) { e.Amount = 100000 },
		"date": func(e *Entry) { e.Date = "2026-12-02" },
	} {
		e := e
		if edit(&e); e.Confirmed() {
			t.Errorf("still confirmed after an edit of its %s", name)
		}
	}
}

// Two devices that sync only later matched one typed entry with payments of two statements: one match wins whole, and
// the other payment comes in as if imported.
func TestTwoStatementsClaimOneEntry(t *testing.T) {
	papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	typed := mustSave(t, papa, expense("Продукты", 150000))
	if _, err := mama.Merge(must(papa.All())); err != nil {
		t.Fatal(err)
	}
	claims := map[string]Entry{bankID: payment(bankID, 152000), bankID2: payment(bankID2, 150000)}
	if _, err := papa.ImportStatement(nil, []Match{{typed, claims[bankID]}}); err != nil {
		t.Fatal(err)
	}
	if _, err := mama.ImportStatement(nil, []Match{{typed, claims[bankID2]}}); err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]*Store{{papa, mama}, {mama, papa}} {
		if _, err := d[1].Merge(must(d[0].All())); err != nil {
			t.Fatal(err)
		}
	}
	a, b := must(papa.Entries()), must(mama.Entries())
	if len(a) != 2 || !slices.Equal(a, b) {
		t.Fatalf("papa has %+v\nmama has %+v\nwant the typed entry and the payment it does not stand for", a, b)
	}
	stands := map[string]bool{}
	for _, e := range a {
		stands[e.StatementID()] = true
		if !e.Confirmed() || e.Amount != claims[e.StatementID()].Amount || e.ID != typed.ID && e.ID != e.StatementID() {
			t.Errorf("%+v does not have its statement's amount and mark", e)
		}
	}
	if len(stands) != 2 {
		t.Errorf("one payment is there twice: %+v", a)
	}
}

// syncBoth brings each of a and b what the other has, as often as it takes both to hold the same.
func syncBoth(t *testing.T, a, b *Store) {
	t.Helper()
	for range 3 {
		for _, d := range [][2]*Store{{a, b}, {b, a}} {
			if _, err := d[1].Merge(must(d[0].All())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if x, y := must(a.All()), must(b.All()); !slices.Equal(x, y) {
		t.Fatalf("the devices differ:\n%v\n%v", x, y)
	}
}

// A payment comes back only when nobody chose to be without it.
func TestPaymentStaysAway(t *testing.T) {
	bank := payment(bankID, 152000)
	match := func(t *testing.T, s *Store, typed Entry) {
		t.Helper()
		if _, err := s.ImportStatement(nil, []Match{{typed, bank}}); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		do   func(t *testing.T, papa, mama *Store, typed Entry)
		want []string // IDs of the entries left, "typed" for the typed one
	}{
		"the entry deleted after the match synced": {func(t *testing.T, papa, mama *Store, typed Entry) {
			match(t, papa, typed)
			syncBoth(t, papa, mama)
			if err := mama.Delete(typed.ID); err != nil {
				t.Fatal(err)
			}
		}, nil},
		"the payment that came back deleted in its turn": {func(t *testing.T, papa, mama *Store, typed Entry) {
			if err := mama.Delete(typed.ID); err != nil {
				t.Fatal(err)
			}
			match(t, papa, typed)
			syncBoth(t, papa, mama)
			if err := mama.Delete(bankID); err != nil {
				t.Fatal(err)
			}
		}, nil},
		"the payment that came back deleted by an older version": {func(t *testing.T, papa, mama *Store, typed Entry) {
			if err := mama.Delete(typed.ID); err != nil {
				t.Fatal(err)
			}
			match(t, papa, typed)
			syncBoth(t, papa, mama)
			if err := mama.write(bankID, map[string]string{"deleted": "1", "amount": "", "currency": "", "date": "", "kind": "", "category": "",
				"note": "", "author": "", "checked": "", "statement": ""}, false); err != nil { // it knows no other entry holds the payment
				t.Fatal(err)
			}
		}, nil},
		"the payment deleted before the match came": {func(t *testing.T, papa, mama *Store, typed Entry) {
			if _, err := mama.ImportStatement([]Entry{bank}, nil); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{bankID, typed.ID} {
				if err := mama.Delete(id); err != nil {
					t.Fatal(err)
				}
			}
			match(t, papa, typed)
		}, nil},
		"imported on the other device": {func(t *testing.T, papa, mama *Store, typed Entry) {
			if _, err := mama.ImportStatement([]Entry{bank}, nil); err != nil {
				t.Fatal(err)
			}
			if err := mama.Delete(typed.ID); err != nil { // the one of the two she typed
				t.Fatal(err)
			}
			match(t, papa, typed)
		}, []string{bankID}},
		"another entry stands for it": {func(t *testing.T, papa, mama *Store, typed Entry) {
			other := mustSave(t, mama, expense("Еда", 152000))
			match(t, mama, other)
			if err := mama.Delete(typed.ID); err != nil {
				t.Fatal(err)
			}
			match(t, papa, typed)
		}, []string{"typed"}},
		"the match undone by a restore": {func(t *testing.T, papa, mama *Store, typed Entry) {
			path := filepath.Join(t.TempDir(), "before.db")
			if err := papa.snapshot(path); err != nil {
				t.Fatal(err)
			}
			match(t, papa, typed)
			syncBoth(t, papa, mama)
			if err := papa.Restore(path); err != nil {
				t.Fatal(err)
			}
		}, []string{"typed"}},
		"the entry and its match undone by a restore": {func(t *testing.T, papa, mama *Store, typed Entry) {
			path := filepath.Join(t.TempDir(), "before.db")
			if err := papa.snapshot(path); err != nil {
				t.Fatal(err)
			}
			later := mustSave(t, papa, expense("Еда", 152000))
			match(t, papa, later)
			syncBoth(t, papa, mama)
			if err := papa.Restore(path); err != nil {
				t.Fatal(err)
			}
		}, []string{"typed"}},
	} {
		t.Run(name, func(t *testing.T) {
			papa, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
			typed := mustSave(t, papa, expense("Продукты", 150000))
			syncBoth(t, papa, mama)
			time.Sleep(2 * time.Millisecond) // people edit later than they type
			c.do(t, papa, mama, typed)
			syncBoth(t, papa, mama)
			var got []string
			for _, e := range must(papa.Entries()) {
				if e.ID != bankID {
					e.ID = "typed"
				}
				got = append(got, e.ID)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("left are %v, want %v", got, c.want)
			}
			for _, cell := range must(papa.All()) {
				if len(c.want) == 0 && IsID(cell.Entity) && cell.Field != "deleted" && cell.Value != "" {
					t.Errorf("what was deleted still travels: %+v", cell)
				}
			}
		})
	}
}

// A statement confirms one month of a series, not the entries the app adds after it.
func TestMonthlyEntryIsNotConfirmed(t *testing.T) {
	s := newNode(t, testKey()).Store
	rent := must(s.SetRepeat(mustSave(t, s, Entry{Kind: Expense, Date: "2026-11-03", Category: "Жильё", Amount: 3000000, Currency: "RUB"}), true))
	bank := payment(bankID, 3000000)
	bank.Date = "2026-11-03"
	if _, err := s.ImportStatement(nil, []Match{{rent, bank}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Repeat("2026-12-10"); err != nil || n != 1 {
		t.Fatalf("added %d, %v", n, err)
	}
	for _, e := range must(s.Entries()) {
		if e.Confirmed() != (e.Date == "2026-11-03") || (e.Date != "2026-11-03") != (e.Statement == "") {
			t.Errorf("%s: statement %q, confirmed %t", e.Date, e.Statement, e.Confirmed())
		}
	}
}
