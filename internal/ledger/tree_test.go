package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// steps records what each step of a sync to l carries.
type steps struct {
	n     int
	bytes int
	last  syncMsg
}

func serveCounted(t *testing.T, b *Node) (string, *steps) {
	l, st := newLAN(b), &steps{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		st.n++
		st.bytes += len(body)
		st.last = syncMsg{}
		_ = b.open(body, &st.last)
		rec := httptest.NewRecorder()
		r.Body = io.NopCloser(bytes.NewReader(body))
		l.ServeHTTP(rec, r)
		st.bytes += rec.Body.Len()
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String(), st
}

// Synced devices with nothing new exchange one small step; one new entry sends the cells under one child only.
func TestSyncSendsOnlyWhatDiffers(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	for i := range 500 {
		mustSave(t, a.Store, expense("Продукты", int64(100+i)))
		mustSave(t, b.Store, expense("Транспорт", int64(100+i)))
	}
	addr, st := serveCounted(t, b)
	mustSync(t, a, addr)
	assertConverged(t, a, b)

	*st = steps{}
	mustSync(t, a, addr)
	if st.n != 1 || st.bytes > 400 {
		t.Errorf("a sync with nothing new took %d steps, %d bytes; want one small step", st.n, st.bytes)
	}

	*st = steps{}
	mustSave(t, a.Store, expense("Кафе", 999))
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	if st.n != 2 || len(st.last.Sent) != 1 || len(st.last.Cells) > 100 {
		t.Errorf("one new entry took %d steps, sent %v with %d cells; want two steps and one child", st.n, st.last.Sent, len(st.last.Cells))
	}
}

// Devices that edit, delete, import and fetch rates in any order end up with the same cells after a sync each way.
func TestSyncConvergesOnAnything(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	nodes := []*Node{newNode(t, testKey()), newNode(t, testKey()), newNode(t, testKey())}
	addrs := []string{serve(t, nodes[0]), serve(t, nodes[1]), serve(t, nodes[2])}
	var saved []Entry
	for round := range 30 {
		for i, n := range nodes {
			s := n.Store
			switch r.IntN(5) {
			case 0, 1:
				saved = append(saved, mustSave(t, s, expense("Продукты", int64(r.IntN(9000)+1))))
			case 2:
				if len(saved) > 0 {
					e := saved[r.IntN(len(saved))]
					e.Amount, e.Note = int64(r.IntN(9000)+1), fmt.Sprint("правка ", round, i)
					if err := s.Update(e, e); err != nil && !errors.Is(err, ErrDeleted) {
						t.Fatal(err)
					}
				}
			case 3:
				if len(saved) > 0 {
					if err := s.Delete(saved[r.IntN(len(saved))].ID); err != nil {
						t.Fatal(err)
					}
				}
			case 4:
				if err := s.SaveRates(fmt.Sprintf("2026-11-%02d", r.IntN(28)+1), map[string]float64{"RUB": float64(r.IntN(20) + 80)}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if r.IntN(2) == 0 { // syncs happen now and then, with anyone
			from, to := r.IntN(3), r.IntN(3)
			if from != to {
				mustSync(t, nodes[from], addrs[to])
			}
		}
	}
	for range 2 { // a ring each way: what one device has reaches every other
		for i := range nodes {
			mustSync(t, nodes[i], addrs[(i+1)%3])
		}
	}
	assertConverged(t, nodes[0], nodes[1])
	assertConverged(t, nodes[1], nodes[2])
}

// assertFresh compares what s keeps in memory with what a store that has read nothing yet makes of the same cells.
func assertFresh(t *testing.T, s *Store) {
	t.Helper()
	fresh := &Store{db: s.db}
	if must(s.children()) != must(fresh.children()) {
		t.Fatal("the sync tree is stale")
	}
	if got, want := must(s.Months("")), must(fresh.Months("")); !reflect.DeepEqual(got, want) {
		t.Fatalf("the months' totals are stale: %+v\nwant %+v", got, want)
	}
}

// A merge or an import that changes no cell costs no rereading; one that changes any, in whatever way, is seen at once.
func TestOnlyChangesRereadTheLedger(t *testing.T) {
	bank, known := payment(bankID, 152000), payment(bankID2, 300)
	merge := func(cells ...Cell) func(*Store) (int, error) {
		return func(s *Store) (int, error) { return s.Merge(cells) }
	}
	const typed, gone = "TYPEDAAAAAAAAAAAAAAAAAAAAA", "GONEAAAAAAAAAAAAAAAAAAAAAA"
	hand := Entry{ID: typed, Kind: Expense, Date: "2026-12-02", Category: "Продукты", Amount: 150000, Currency: "RUB"}
	kept := string(must(json.Marshal(imported(bank))))
	for name, c := range map[string]struct {
		do    func(*Store) (int, error)
		n     int // what do returns
		moves bool
		holds Cell // a cell there afterwards, by entity, field and value
	}{
		"merge of nothing":            {do: merge()},
		"merge of its own cells":      {do: func(s *Store) (int, error) { return s.Merge(must(s.All())) }},
		"merge of an older cell":      {do: merge(Cell{typed, "note", "old", 0, "PEER"})},
		"import of nothing":           {do: func(s *Store) (int, error) { return s.Import(nil) }},
		"import of known entries":     {do: func(s *Store) (int, error) { return s.Import([]Entry{known, hand, {ID: gone}}) }},
		"import of a match in by now": {do: func(s *Store) (int, error) { return s.ImportStatement(nil, []Match{{hand, known}}) }},
		"merge of a newer cell": {merge(Cell{typed, "amount", "7", 2, "PEER"}), 1, true,
			Cell{Entity: typed, Field: "amount", Value: "7"}},
		"merge that brings a lost payment back": {merge(Cell{gone, matchField + bankID, kept, 2, "PEER"}), 1, true,
			Cell{Entity: bankID, Field: "amount", Value: "152000"}},
		"merge that blanks a field of a deleted entry": {merge(Cell{gone, "statement", stated(bankID, bank), 2, "PEER"}), 1, true,
			Cell{Entity: gone, Field: "statement"}},
		"import of a new entry": {func(s *Store) (int, error) { return s.Import([]Entry{known, bank}) }, 1, true,
			Cell{Entity: bankID, Field: "amount", Value: "152000"}},
		"import of a match alone": {func(s *Store) (int, error) { return s.ImportStatement(nil, []Match{{hand, bank}}) }, 0, true,
			Cell{Entity: typed, Field: "amount", Value: "152000"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			lost := hand
			lost.ID = gone
			must(s.Import([]Entry{hand, lost, known}))
			mustDelete(t, s, gone)
			assertFresh(t, s) // and both are in memory from here on
			before := must(s.version())
			if n, err := c.do(s); err != nil || n != c.n {
				t.Fatalf("returned %d, %v; want %d", n, err, c.n)
			}
			if moved := must(s.version()) != before; moved != c.moves {
				t.Errorf("the ledger is read anew: %t, want %t", moved, c.moves)
			}
			if v, ok := must(cellsOf(s.db, c.holds.Entity))[c.holds.Field]; c.moves && (!ok || v != c.holds.Value) {
				t.Errorf("%s of %s is %q; want %q", c.holds.Field, c.holds.Entity, v, c.holds.Value)
			}
			assertFresh(t, s)
		})
	}
}
