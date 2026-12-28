package ledger

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestRandomFamiliesConverge: random edits, deletes, category renames, imports, statements that confirm typed entries, restores, entries brought back, monthly entries, CSV files loaded back, syncs, family files, restarts and
// copies of databases put on other devices. After a full mesh of syncs every device holds the same cells, no two devices share an ID,
// the device list holds no entry that no device writes any more (a ghost shows as "not synced for a while" for
// 90 days), and no live entry is left in a half state: its amount carries the currency it was written with and
// its kind carries a category of that kind. No payment matched with a typed entry is lost: one nobody left out knowingly
// is in as an entry, or was till a person deleted it, or an entry stands for it. A statement just imported, for the first time or again after
// restores, has each payment in that ledger once, but for those a person deleted. Neither that nor bringing entries back makes a payment count
// once more; two devices still apart can, one with a match and one with an import. A restore keeps the months the app added to a
// series that runs in the backup, but for those matched with a payment. After every step the device it changed has the sync tree
// and the months' totals of its cells as they are now.
func TestRandomFamiliesConverge(t *testing.T) {
	for seed := range uint64(65) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { randomFamily(t, seed) })
	}
}

func randomFamily(t *testing.T, seed uint64) {
	t.Parallel()
	r := rand.New(rand.NewPCG(seed, 21))
	dir := t.TempDir()
	var stores []*Store
	// backups are those each device keeps for Restore, indexed like stores.
	var backups [][]string
	// files are the family files saved so far: one may be loaded much later, on any device.
	var files [][]byte
	node := func(s *Store) *Node {
		n := &Node{Store: s}
		n.SetKey(testKey())
		return n
	}
	// pastForms are earlier Entries() results per device, to model a form left open while a sync came in.
	var pastForms [][][]Entry
	open := func(path string) *Store {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetFamily(testCode); err != nil { // a copy starts without the code
			t.Fatal(err)
		}
		return s
	}
	for i := range 3 {
		stores = append(stores, open(filepath.Join(dir, fmt.Sprintf("d%d", i), "greedster.db")))
		backups = append(backups, nil)
		pastForms = append(pastForms, nil)
	}
	defer func() {
		for _, s := range stores {
			s.Close()
		}
	}()
	// The family clock runs ahead of every device's own: copies then stamp their next writes alike, last+1.
	ahead := Cell{Entity: "clock/ahead", Field: "f", Value: "v", TS: time.Now().Add(time.Hour).UnixMilli(), Device: "PEER"}
	if _, err := stores[0].Merge([]Cell{ahead}); err != nil {
		t.Fatal(err)
	}
	cats := map[string][]string{
		Expense: {"Еда", "Жильё"},
		Income:  {"Зарплата", "Подарки"},
	}
	kinds := []string{Expense, Income}
	currencies := []string{"RUB", "USD", "EUR"}
	var nextAmount int64
	amountCurrency := map[int64]string{}
	newAmount := func(currency string) int64 {
		nextAmount++
		amountCurrency[nextAmount] = currency
		return nextAmount
	}
	matched := map[string]bool{} // payments matched with a typed entry, false once somebody left one out knowingly
	leaves := func(s *Store, entity string) {
		for _, c := range must(s.All()) {
			if id, ok := strings.CutPrefix(c.Field, matchField); ok && c.Value != "" && (entity == "" || c.Entity == entity) {
				matched[id] = false
			}
		}
	}
	var csvs [][]Entry             // the CSV files saved so far
	var statements [][]Entry       // every statement imported so far, to be imported again
	origin := map[string]string{}  // the payment of each ID its entry may have: its own and those after restores
	deleted := map[string]bool{}   // payments whose own entry a person deleted on some device
	killed := map[string]bool{}    // the entries people deleted, whatever a restore made of them on a device that had not heard
	paid := func(e Entry) string { // the payment e stands for, "" if none
		return cmp.Or(e.StatementID(), origin[e.ID])
	}
	standing := func(s *Store) map[string]int { // how many live entries stand for each payment
		out := map[string]int{}
		for _, e := range must(s.Entries()) {
			if id := paid(e); id != "" {
				out[id]++
			}
		}
		return out
	}
	// load imports a statement on s, its last payment as a match with an entry typed by hand if there is one like it.
	load := func(s *Store, stmt []Entry) {
		t.Helper()
		var matches []Match
		last := stmt[len(stmt)-1]
		for _, e := range must(s.Entries()) {
			if last.Checked == "import" && e.Checked == "" && paid(e) == "" && e.Kind == last.Kind && e.Currency == last.Currency {
				matches = []Match{{e, last}}
				break
			}
		}
		before := standing(s)
		if _, err := s.ImportStatement(stmt[:len(stmt)-len(matches)], matches); err != nil {
			t.Fatal(err)
		}
		after := standing(s)
		for _, e := range stmt {
			if n := after[e.ID]; n > max(1, before[e.ID]) || n == 0 && !deleted[e.ID] {
				t.Fatalf("payment %s counts %d times after its statement was imported, %d before", e.ID, n, before[e.ID])
			}
		}
		for _, m := range matches {
			// Left out knowingly on one device it stays so, though another that has not heard matches it again.
			if _, known := matched[last.ID]; !known && must(cellsOf(s.db, m.Typed.ID))[matchField+last.ID] != "" {
				matched[last.ID] = true
			}
		}
	}
	day := 1
	merge := func(from, to *Store) {
		t.Helper()
		cells, err := from.All()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := to.Merge(cells); err != nil {
			t.Fatal(err)
		}
		assertFresh(t, to)
	}
	seen := func(s *Store) {
		t.Helper()
		if err := s.markSeen(fmt.Sprintf("2026-11-%02d", day)); err != nil {
			t.Fatal(err)
		}
	}
	remember := func(i int) {
		t.Helper()
		es, err := stores[i].Entries()
		if err != nil {
			t.Fatal(err)
		}
		pastForms[i] = append(pastForms[i], es)
		if len(pastForms[i]) > 12 {
			pastForms[i] = pastForms[i][len(pastForms[i])-12:]
		}
	}
	backupSeq := 0
	for range 90 {
		i := r.IntN(len(stores))
		s := stores[i]
		switch op := r.IntN(145); {
		case op >= 140 && len(csvs) > 0: // a CSV file saved earlier, on any device, is loaded
			before, file := standing(s), csvs[r.IntN(len(csvs))]
			unheard := map[string]bool{} // payments under an ID from a restore this device has not heard of: two until it syncs
			for _, e := range file {
				if len(must(cellsOf(s.db, e.ID))) == 0 {
					unheard[origin[e.ID]] = true
				}
			}
			if _, err := s.Import(file); err != nil {
				t.Fatal(err)
			}
			for id, n := range standing(s) {
				if n > max(1, before[id]) && !unheard[id] {
					t.Fatalf("payment %s counts %d times after a CSV file was loaded, %d before", id, n, before[id])
				}
			}
		case op >= 137: // a CSV file is saved, by this version or an older one
			var file []Entry
			for _, e := range must(s.Entries()) {
				id := e.PaymentID()
				if r.IntN(2) == 0 {
					id = e.ID
				}
				file = append(file, csvRow(e, id))
			}
			csvs = append(csvs, file)
		case op >= 130: // an entry starts or stops repeating, and months fall due
			if es := must(s.Entries()); len(es) > 0 {
				mustSetRepeat(t, s, es[r.IntN(len(es))], r.IntN(4) > 0)
			}
			mustRepeat(t, s, fmt.Sprintf("2027-%02d-15", 1+r.IntN(4)))
		case op < 25: // a new entry typed in a form
			kind := kinds[r.IntN(len(kinds))]
			currency := currencies[r.IntN(len(currencies))]
			e := Entry{Kind: kind, Date: "2026-11-05", Category: cats[kind][r.IntN(len(cats[kind]))],
				Amount: newAmount(currency), Currency: currency}
			if _, err := s.Save(e); err != nil {
				t.Fatal(err)
			}
		case op < 42: // an edit in a form, sometimes a form left open while a sync came in
			cur, err := s.Entries()
			if err != nil {
				t.Fatal(err)
			}
			var was Entry
			if len(pastForms[i]) > 0 && r.IntN(2) == 0 {
				snap := pastForms[i][r.IntN(len(pastForms[i]))]
				if len(snap) > 0 {
					was = snap[r.IntN(len(snap))]
				}
			}
			if was.ID == "" {
				if len(cur) == 0 {
					continue
				}
				was = cur[r.IntN(len(cur))]
			}
			e := was
			switch r.IntN(4) {
			case 0: // amount and currency together
				e.Currency = currencies[r.IntN(len(currencies))]
				e.Amount = newAmount(e.Currency)
			case 1: // kind and a category of that kind together
				e.Kind = kinds[r.IntN(len(kinds))]
				e.Category = cats[e.Kind][r.IntN(len(cats[e.Kind]))]
			case 2: // note only
				e.Note = fmt.Sprintf("n%d", r.IntN(10))
			default: // amount only, keeping the form's currency
				e.Amount = newAmount(e.Currency)
			}
			if err := s.Update(was, e); err != nil && !errors.Is(err, ErrDeleted) {
				t.Fatal(err)
			}
		case op < 47:
			es := must(s.Entries())
			if len(es) == 0 {
				continue
			}
			e := es[r.IntN(len(es))]
			id := e.ID
			deleted[origin[id]] = true // not of a typed one that stood for it: the next import adds that
			killed[id] = true
			leaves(s, id)
			if err := s.Delete(id); err != nil {
				t.Fatal(err)
			}
		case op < 53: // a category renamed or merged into the other one of its kind, sometimes with an icon just picked
			kind := kinds[r.IntN(len(kinds))]
			from := r.IntN(len(cats[kind]))
			if r.IntN(2) == 0 {
				if err := s.SetIcon(cats[kind][from], fmt.Sprintf("icon %d", r.IntN(3))); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.RenameCategory(kind, cats[kind][from], cats[kind][1-from]); err != nil {
				t.Fatal(err)
			}
		case op < 63: // a small statement imported, sometimes on a second device too
			stmt := make([]Entry, 1+r.IntN(3))
			checked := []string{"", "import"}[r.IntN(2)] // a CSV file or a bank's
			for j := range stmt {
				kind := kinds[r.IntN(len(kinds))]
				currency := currencies[r.IntN(len(currencies))]
				stmt[j] = Entry{Kind: kind, Date: "2026-11-05", Category: cats[kind][r.IntN(len(cats[kind]))],
					Amount: newAmount(currency), Currency: currency, Note: fmt.Sprintf("import %d", r.IntN(3)), Checked: checked}
			}
			first := slices.Clone(stmt)
			FillImportIDs(first)
			for _, e := range first {
				id := e.ID
				for range 100 { // more than the steps of a run
					origin[id], id = e.ID, revived(id)
				}
			}
			statements = append(statements, first)
			load(s, first)
			if r.IntN(2) == 0 {
				other := stores[r.IntN(len(stores))]
				if other != s {
					second := slices.Clone(stmt)
					FillImportIDs(second)
					for j := range first {
						if second[j].ID != first[j].ID || !IsID(first[j].ID) {
							t.Fatalf("the same statement derived %q on one device and %q on another", first[j].ID, second[j].ID)
						}
					}
					load(other, second)
					assertFresh(t, other)
				}
			}
		case op < 69:
			if r.IntN(3) == 0 {
				day++
			}
			seen(s)
		case op < 82:
			remember(i)
			other := r.IntN(len(stores))
			merge(s, stores[other])
		case op < 87 && len(stores) < 7: // a copy of the database starts on another device
			path := filepath.Join(dir, fmt.Sprintf("d%d", len(stores)), "greedster.db")
			if err := s.snapshot(path); err != nil {
				t.Fatal(err)
			}
			stores = append(stores, open(path))
			backups = append(backups, nil)
			pastForms = append(pastForms, nil)
		case op < 93: // back this device up for a possible restore
			backupSeq++
			path := filepath.Join(s.backupDir(), time.Date(2026, 1, backupSeq, 0, 0, 0, 0, time.Local).Format(dailyName)+".db") // where Deleted looks
			if err := s.snapshot(path); err != nil {
				t.Fatal(err)
			}
			backups[i] = append(backups[i], path)
		case op < 97 && len(backups[i]) > 0: // restore one of this device's earlier backups
			leaves(s, "")
			for id := range standing(s) { // in by itself, with no match left to tell
				if matched[id] {
					matched[id] = false
				}
			}
			from := backups[i][r.IntN(len(backups[i]))]
			stay := monthsToKeep(t, s, from)
			mustRestore(t, s, from)
			for _, id := range stay {
				if must(cellsOf(s.db, id))["deleted"] == "1" {
					t.Fatalf("the restore took away the month %s", id)
				}
			}
			if r.IntN(2) == 0 { // and its person loads the statements again
				for _, stmt := range statements {
					load(s, stmt)
				}
			}
		case op >= 124 && len(statements) > 0: // a statement imported again, on any device
			load(s, statements[r.IntN(len(statements))])
		case op >= 118: // the app moves entries as a person's choice tells
			es := slices.DeleteFunc(must(s.Entries()), func(Entry) bool { return r.IntN(2) == 0 })
			for j, e := range es {
				es[j].Category = cats[e.Kind][r.IntN(len(cats[e.Kind]))]
			}
			if _, err := s.FileImported(es); err != nil {
				t.Fatal(err)
			}
		case op >= 112: // some of the deleted entries are brought back
			es, err := s.Deleted(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			es = slices.DeleteFunc(es, func(DeletedEntry) bool { return r.IntN(3) == 0 })
			before := standing(s)
			if _, err := s.Revive(es); err != nil {
				t.Fatal(err)
			}
			for id, n := range standing(s) {
				if n > max(1, before[id]) {
					t.Fatalf("payment %s counts %d times after entries were brought back, %d before", id, n, before[id])
				}
			}
		case op >= 106 && len(files) > 0: // a family file saved earlier is loaded on some device
			if _, _, err := newLAN(node(s)).LoadFile(files[r.IntN(len(files))]); err != nil {
				t.Fatal(err)
			}
		case op >= 100: // a family file is saved
			file, err := node(s).File()
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		default: // a restart
			path := s.path
			s.Close()
			stores[i] = open(path)
		}
		assertFresh(t, stores[i])
	}
	mesh := func() {
		for range 2 {
			for _, a := range stores {
				for _, b := range stores {
					if a != b {
						merge(a, b)
					}
				}
			}
		}
	}
	// Every device syncs on a new day, twice: the first round finds the copies, the second lists the new IDs.
	for range 2 {
		day++
		for _, s := range stores {
			seen(s)
		}
		mesh()
	}
	want, err := stores[0].All()
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range stores[1:] {
		got, err := s.All()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("device %d holds other cells than device 0 after a full mesh", i+1)
		}
	}
	devIDs := map[string]bool{}
	for i, s := range stores {
		id, err := s.Get("device_id")
		if err != nil {
			t.Fatal(err)
		}
		if devIDs[id] {
			t.Fatalf("device %d shares its ID with another", i)
		}
		devIDs[id] = true
	}
	for _, c := range want {
		if len(c.Entity) > 7 && c.Entity[:7] == "device/" && c.Field == "seen" && !devIDs[c.Entity[7:]] {
			t.Fatalf("ghost in the device list: %s seen %s, written by no device", c.Entity, c.Value)
		}
	}
	stands := standing(stores[0])
	for id, wanted := range matched {
		if wanted && !deleted[id] && stands[id] == 0 {
			t.Fatalf("payment %s is lost", id)
		}
	}
	for i, s := range stores {
		es, err := s.Entries()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			currency, ok := amountCurrency[e.Amount]
			if !ok {
				t.Fatalf("device %d entry %s has amount %d that no write in the test made", i, e.ID, e.Amount)
			}
			if e.Statement != "" && !IsID(e.StatementID()) {
				t.Fatalf("device %d entry %s stands for statement entry %q", i, e.ID, e.Statement)
			}
			if e.Currency != currency {
				t.Fatalf("device %d entry %s has amount %d with currency %s, written with %s", i, e.ID, e.Amount, e.Currency, currency)
			}
			if !slices.Contains(cats[e.Kind], e.Category) {
				t.Fatalf("device %d entry %s has kind %s with category %q", i, e.ID, e.Kind, e.Category)
			}
		}
	}
	held := map[string]bool{}
	for _, c := range want {
		held[c.Entity] = true
	}
	for _, stmt := range statements { // the family is whole again, and somebody goes through all its statements
		before := standing(stores[0])
		load(stores[0], stmt)
		after := standing(stores[0])
		for _, e := range stmt {
			last := e.ID // the ID the payment's entry had last
			for held[revived(last)] {
				last = revived(last)
			}
			if killed[last] && before[e.ID] == 0 && after[e.ID] > 0 {
				t.Fatalf("payment %s, deleted by a person, came back with its statement", e.ID)
			}
		}
	}
}

// monthsToKeep returns the entries of s a restore of the backup must leave: months the app added since to a series whose
// rule runs in the backup, unless they stand for a payment.
func monthsToKeep(t *testing.T, s *Store, path string) (ids []string) {
	t.Helper()
	db, err := openBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first := map[string]string{} // the oldest entry of each series in the backup
	for _, e := range must(entries(db, "*")) {
		first[e.Series] = e.Date
	}
	for _, e := range must(s.Entries()) {
		rule := must(cellsOf(db, repeatPrefix+e.Series))
		for m := 1; m <= 12 && e.Series != "" && rule["day"] != "" && e.Statement == "" && first[e.Series] != ""; m++ {
			month := fmt.Sprintf("2027-%02d", m)
			if nextMonth(Entry{Series: e.Series, Date: must(time.Parse("2006-01", month)).AddDate(0, 0, -1).Format(time.DateOnly)}, 1).ID == e.ID &&
				len(must(cellsOf(db, e.ID))) == 0 && month > first[e.Series][:7] && month > rule["from"] {
				ids = append(ids, e.ID)
			}
		}
	}
	return ids
}
