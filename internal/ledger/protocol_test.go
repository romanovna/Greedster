package ledger

// Family devices run different app versions and merge each other's data. These tests fail when a change
// would split the family into devices that cannot sync. Never edit them to make a change pass: ask first.
// greedster/3 (family code instead of password, sealed box) was such a talk: it broke sync with v0.1.0 on purpose,
// before the app had users. The cell format inside did not change. greedster/4 (2026-12-17, still no users) was another:
// a sync sends only the cells under the tree nodes that differ, not the whole table. The box and the cells stayed.
// Farewells, a reason sealed in a 403 body, came to greedster/4 before its first release: every greedster/4 device has them.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProtocolConstants(t *testing.T) {
	if magic != "greedster/4" || syncPath != "/v4/sync" || Port != 47231 {
		t.Fatalf("discovery or sync address changed: %q %q %d", magic, syncPath, Port)
	}
	b, err := json.Marshal(Cell{Entity: "e", Field: "f", Value: "v", TS: 1, Device: "d"})
	if err != nil || string(b) != `{"e":"e","f":"f","v":"v","t":1,"d":"d"}` {
		t.Fatalf("Cell JSON changed: %s %v", b, err)
	}
	b, err = json.Marshal(syncMsg{Prints: map[string][]byte{"": {1}}, Sent: []string{"3f"}, Cells: []Cell{{}}})
	if err != nil || string(b) != `{"p":{"":"AQ=="},"s":["3f"],"c":[{"e":"","f":"","v":"","t":0,"d":""}]}` {
		t.Fatalf("sync step JSON changed: %s %v", b, err)
	}
	// Checked against an independent HKDF (RFC 5869) in Python.
	if got := hex.EncodeToString(testKey()); got != "0abe6b4f8c4ea95b662601731a401402b936d60caad0934c0673c9a0a6827c04" {
		t.Fatalf("LAN key derivation changed (code format, HKDF label or hash): %s", got)
	}
}

// TestOpensPayloadFromGreedster3: what a greedster/3 device sends must still open and read as the same data.
// The file is a real greedster/3 sync body under testCode; Python's cryptography package opened it from the spec
// in crypto.go. Never regenerate it; a later version that changes what it sends adds its own file next to it.
func TestOpensPayloadFromGreedster3(t *testing.T) {
	blob, err := os.ReadFile("testdata/sync-greedster3.bin")
	if err != nil {
		t.Fatal(err)
	}
	n := newNode(t, testKey())
	var cells []Cell
	if err := n.open(blob, &cells); err != nil {
		t.Fatal(err)
	}
	wantV010Data(t, n, cells)
}

// TestOpensPayloadFromGreedster4: a greedster/4 step carrying the cells of the greedster/3 file and the print of their root.
// The print pins the tree: a device that hashes cells another way finds every node differing and sends them all, forever.
// The file is a real greedster/4 sync body under testCode. Never regenerate it.
func TestOpensPayloadFromGreedster4(t *testing.T) {
	blob, err := os.ReadFile("testdata/sync-greedster4.bin")
	if err != nil {
		t.Fatal(err)
	}
	n := newNode(t, testKey())
	var msg syncMsg
	if err := n.open(blob, &msg); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(msg.Sent, []string{""}) {
		t.Fatalf("sent nodes %q, want the root", msg.Sent)
	}
	wantV010Data(t, n, msg.Cells)
	children, err := n.Store.children()
	if err != nil {
		t.Fatal(err)
	}
	if got := root(children).print(); !bytes.Equal(got, msg.Prints[""]) || hex.EncodeToString(got) != "6b2a70ceb15032cad18ae7bf5959a74a" {
		t.Fatalf("root print %x, the file says %x", got, msg.Prints[""])
	}
}

// TestFarewellsFromGreedster4: a refusal that says why, as greedster/4 devices send it: the device took a new code
// for the family, or left it. The files are real 403 bodies under testCode. Never regenerate them.
func TestFarewellsFromGreedster4(t *testing.T) {
	n := newNode(t, testKey())
	for file, want := range map[string]Moved{"testdata/farewell-code-greedster4.bin": NewCode, "testdata/farewell-left-greedster4.bin": Left} {
		blob, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var f *Farewell
		if err := n.refused(bytes.NewReader(blob)); !errors.As(err, &f) || f.Why != want || f.Store != n.Store {
			t.Fatalf("%s reads as %v", file, err)
		}
	}
	// What every version before sends: a bare refusal.
	if err := n.refused(strings.NewReader("forbidden\n")); !errors.Is(err, ErrOtherFamily) || errors.As(err, new(*Farewell)) {
		t.Fatalf("a bare 403 reads as %v", err)
	}
}

// TestReadsCellsFromV010: v0.1.0 sealed differently (a password key, no box), but its cells are the format
// this version still stores and syncs. The file is a real v0.1.0 sync body: an edited entry, a deleted one
// and a day of rates. Never regenerate it.
func TestReadsCellsFromV010(t *testing.T) {
	blob, err := os.ReadFile("testdata/sync-v0.1.0.bin")
	if err != nil {
		t.Fatal(err)
	}
	// v0.1.0's sealing, kept here only to reach its cells.
	key, err := pbkdf2.Key(sha256.New, "family password", []byte("greedster family v1"), 600_000, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, nil, blob, nil)
	if err != nil {
		t.Fatal(err)
	}
	var cells []Cell
	if err := json.Unmarshal(plain, &cells); err != nil {
		t.Fatal(err)
	}
	wantV010Data(t, newNode(t, testKey()), cells)
}

// wantV010Data merges cells into n and checks they read as the data v0.1.0 sent.
func wantV010Data(t *testing.T, n *Node, cells []Cell) {
	t.Helper()
	if err := n.merge(cells); err != nil {
		t.Fatal(err)
	}
	wantV010Store(t, n.Store)
}

// wantV010Store checks s holds the entries and rates of the v0.1.0 files.
func wantV010Store(t *testing.T, s *Store) {
	t.Helper()
	got, err := s.Month("2026-11")
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i].ID = ""
	}
	want := []Entry{
		{Kind: Income, Date: "2026-11-05", Category: "Зарплата", Amount: 250000, Currency: "USD", Author: "Мама"},
		{Kind: Expense, Date: "2026-11-03", Category: "Продукты", Amount: 160000, Currency: "RUB", Note: "рынок", Author: "Папа"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("v0.1.0 data reads as\n%+v\nwant\n%+v", got, want)
	}
	rates, err := s.Rates("2026-11-03")
	if err != nil || !maps.Equal(rates, map[string]float64{"USD": 1, "RUB": 92.5, "THB": 34.2, "PHP": 57.8}) {
		t.Fatalf("v0.1.0 rates read as %v, %v", rates, err)
	}
}

// TestLoadsFamilyFile1: a family file may be the only copy a family has, so every later version must load version 1.
// The file is a real one under testCode with the cells of the greedster/4 body; Python's cryptography package opened
// it from the spec in crypto.go. Never regenerate it.
func TestLoadsFamilyFile1(t *testing.T) {
	blob, err := os.ReadFile("testdata/family-file-1.greedster")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(blob, []byte("greedster-file/1\n")) || fileHead != "greedster-file/1\n" {
		t.Fatalf("family file head changed: %q", fileHead)
	}
	n := member(t, testCode)
	if _, _, err := newLAN(n).LoadFile(blob); err != nil {
		t.Fatal(err)
	}
	wantV010Store(t, n.Store)
}

// TestWritesFieldsOldVersionsRead: new fields may be added; these names and encodings may not change,
// or older devices stop reading what this one writes.
func TestWritesFieldsOldVersionsRead(t *testing.T) {
	s := newNode(t, testKey()).Store
	e := mustSave(t, s, Entry{Kind: Income, Date: "2026-11-05", Category: "Зарплата", Amount: 250000, Currency: "USD", Note: "аванс", Author: "Мама"})
	gone := mustSave(t, s, expense("Дети", 1000))
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRates("2026-11-05", map[string]float64{"RUB": 92.5}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("name", "Мама"); err != nil {
		t.Fatal(err)
	}
	if err := s.markSeen("2026-11-05"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMainCurrency("EUR"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGoal("2026-11", 30); err != nil {
		t.Fatal(err)
	}
	dev := "device/" + mustDeviceID(t, s)
	cells, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]string]string{}
	for _, c := range cells {
		got[[2]string{c.Entity, c.Field}] = c.Value
	}
	for k, v := range map[[2]string]string{
		{e.ID, "kind"}: "income", {e.ID, "date"}: "2026-11-05", {e.ID, "category"}: "Зарплата", {e.ID, "amount"}: "250000",
		{e.ID, "currency"}: "USD", {e.ID, "note"}: "аванс", {e.ID, "author"}: "Мама",
		{gone.ID, "deleted"}: "1", {"rates/2026-11-05", "RUB"}: "92.5",
		{dev, "name"}: "Мама", {dev, "seen"}: "2026-11-05",
		{"settings", "main"}: "EUR", {"goals", "2026-11"}: "30",
	} {
		if got[k] != v {
			t.Errorf("cell %v = %q, want %q", k, got[k], v)
		}
	}
}

// TestCheckedField: the field "checked" and its value "import" are frozen once shipped: a newer version reads them
// as a statement's entry. A hand-typed entry writes no cell at all, so an older version sees no field it does not know.
// FillImportIDs ignores the field, so a statement imported before it existed keeps its IDs and is not added again.
func TestCheckedField(t *testing.T) {
	s := newNode(t, testKey()).Store
	imported := mustSave(t, s, Entry{Kind: Expense, Date: "2026-12-01", Category: "Прочее", Amount: 100, Currency: "RUB", Checked: "import"})
	typed := mustSave(t, s, expense("Прочее", 200))
	cells, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]string]string{}
	for _, c := range cells {
		got[[2]string{c.Entity, c.Field}] = c.Value
	}
	if v, ok := got[[2]string{imported.ID, "checked"}]; !ok || v != "import" {
		t.Errorf("checked cell = %q, %t; want import", v, ok)
	}
	if v, ok := got[[2]string{typed.ID, "checked"}]; ok {
		t.Errorf("a hand-typed entry wrote checked = %q", v)
	}
	es, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		want := ""
		if e.ID == imported.ID {
			want = "import"
		}
		if e.Checked != want {
			t.Errorf("entry %s reads checked %q, want %q", e.ID, e.Checked, want)
		}
	}

	file := []Entry{{Kind: Expense, Date: "2026-12-02", Category: "Прочее", Amount: 300, Currency: "RUB"}}
	marked := slices.Clone(file)
	file[0].Checked = "import"
	FillImportIDs(file)
	FillImportIDs(marked)
	if file[0].ID != marked[0].ID {
		t.Errorf("checked changed an import ID: %q, %q", file[0].ID, marked[0].ID)
	}
}

// TestStatementField: the value of the field "statement" is frozen once shipped: the next import of a statement finds
// its entries by the ID, and an entry is confirmed while the rest still tells of it.
func TestStatementField(t *testing.T) {
	const id = "ABCDEFGHIJKLMNOPQRSTUVWX24"
	s := newNode(t, testKey()).Store
	typed := mustSave(t, s, Entry{Kind: Expense, Date: "2026-12-01", Category: "Еда", Amount: 100, Currency: "RUB"})
	bank := Entry{ID: id, Kind: Expense, Date: "2026-12-02", Category: "Прочее", Amount: 105, Currency: "RUB", Checked: "import"}
	other := bank
	other.ID = "ABCDEFGHIJKLMNOPQRSTUVWX35"
	if _, err := s.ImportStatement([]Entry{other}, []Match{{typed, bank}}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{typed.ID: id + " 2026-12-01 expense 105 RUB", other.ID: other.ID + " 2026-12-02 expense 105 RUB"}
	got := map[string]string{}
	for _, c := range must(s.All()) {
		if c.Field == "statement" {
			got[c.Entity] = c.Value
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("statement cells %q, want %q", got, want)
	}
}

// TestMatchField: the name and the value of the field that keeps a matched payment are frozen once shipped: another device
// adds the payment from it when the entry it was matched with is gone.
func TestMatchField(t *testing.T) {
	const id, typed = "ABCDEFGHIJKLMNOPQRSTUVWX24", "TYPEDAAAAAAAAAAAAAAAAAAAAA"
	const value = `{"amount":"105","author":"Папа","category":"Прочее","checked":"import","currency":"RUB","date":"2026-12-02","kind":"expense","note":"MAKRO \u0026 Co","statement":"ABCDEFGHIJKLMNOPQRSTUVWX24 2026-12-02 expense 105 RUB"}`
	s := newNode(t, testKey()).Store
	e := Entry{ID: typed, Kind: Expense, Date: "2026-12-01", Category: "Еда", Amount: 100, Currency: "RUB"}
	bank := Entry{ID: id, Kind: Expense, Date: "2026-12-02", Category: "Прочее", Amount: 105, Currency: "RUB", Note: "MAKRO & Co", Author: "Папа", Checked: "import"}
	if _, err := s.Import([]Entry{e}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportStatement(nil, []Match{{e, bank}}); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(must(s.All()), func(c Cell) bool { return c.Entity == typed && c.Field == "match/"+id })
	if i < 0 {
		t.Fatal("no cell keeps the payment")
	}
	if got := must(s.All())[i].Value; got != value {
		t.Errorf("the payment is kept as\n%s\nwant\n%s", got, value)
	}

	other := newNode(t, testKey()).Store
	if _, err := other.Merge([]Cell{
		{Entity: typed, Field: "deleted", Value: "1", TS: 5, Device: "x"},
		{Entity: typed, Field: "match/" + id, Value: `{"later":"1",` + value[1:], TS: 2, Device: "y"}, // with a field of a newer version
		{Entity: typed, Field: "match/" + id + "Z", Value: `{"amount":`, TS: 2, Device: "y"},          // a broken peer's
	}); err != nil {
		t.Fatal(err)
	}
	bank.Statement = stated(id, bank)
	if got := only(t, other); got != bank {
		t.Errorf("another device adds %+v, want %+v", got, bank)
	}
	if !slices.ContainsFunc(must(other.All()), func(c Cell) bool { return c.Entity == id && c.Field == "later" && c.Value == "1" }) {
		t.Error("the payment came in without the field of a newer version")
	}
}

// TestBankField: the name and the value of the field that keeps the bank's note are frozen once shipped: every device of
// the family files later statements by it.
func TestBankField(t *testing.T) {
	const printed, own = "Payment: Paid for Ref X0333 SOMCHAI GARAGE", "Замена масла"
	s := newNode(t, testKey()).Store
	es := []Entry{{Kind: Expense, Date: "2026-12-02", Category: "Прочее", Amount: 50000, Currency: "THB", Note: printed, Checked: "import"}}
	FillImportIDs(es)
	must(s.Import(es))
	edit := func(change func(*Entry)) Entry {
		t.Helper()
		was := only(t, s)
		e := was
		change(&e)
		if err := s.Update(was, e); err != nil {
			t.Fatal(err)
		}
		return only(t, s)
	}
	bank := func(s *Store) (v string, held bool) {
		for _, c := range must(s.All()) {
			if c.Entity == es[0].ID && c.Field == "bank" {
				return c.Value, true
			}
		}
		return "", false
	}
	edit(func(e *Entry) { e.Amount, e.Date, e.Category = 45000, "2026-12-01", "Мотосервис" })
	if v, held := bank(s); held {
		t.Errorf("kept %q though the note is still the bank's", v)
	}
	back := only(t, s)
	back.ID = revived(back.ID)
	if !back.NoteAsRead() {
		t.Error("an entry back from a backup, under another ID, no longer tells the bank's note")
	}
	edit(func(e *Entry) { e.Note = own })
	if got := edit(func(e *Entry) { e.Note = own + " и фильтр" }); got.Bank != printed {
		t.Errorf("the bank's note is kept as %q, want %q", got.Bank, printed)
	}
	if v, _ := bank(s); v != printed {
		t.Errorf("the cell says %q, want %q", v, printed)
	}

	// Next month's entry is typed, not the bank's.
	must(s.SetRepeat(only(t, s), true))
	must(s.Repeat("2027-01-01"))
	es2 := must(s.Entries())
	if len(es2) != 2 || es2[0].Note != own+" и фильтр" || es2[0].Bank != "" {
		t.Errorf("the monthly entry is %+v, want the person's note alone", es2)
	}

	// A person's words are never taken for the bank's, not even of a CSV row whose ID follows from its fields too.
	csv := newNode(t, testKey()).Store
	row := []Entry{{Kind: Expense, Date: "2026-12-01", Category: "Прочее", Amount: 100, Currency: "RUB", Note: "Обед"}}
	FillImportIDs(row)
	must(csv.Import(row))
	e := only(t, csv)
	e.Note = "Ужин"
	if err := csv.Update(only(t, csv), e); err != nil {
		t.Fatal(err)
	}
	if got := only(t, csv); got.Note != "Ужин" || got.Bank != "" {
		t.Errorf("a CSV row with the note %q says the bank wrote %q", got.Note, got.Bank)
	}

	// Nor does a deleted entry get one back.
	if err := csv.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	if err := csv.KeepNotes(map[string]string{e.ID: printed}); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(must(csv.All()), func(c Cell) bool { return c.Value == printed }) {
		t.Error("the bank's note is back on a deleted entry")
	}

	// A deleted entry says it no more, not even where the note was kept after the delete.
	other := newNode(t, testKey()).Store
	must(other.Import(es))
	if err := other.Delete(es[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Merge(must(s.All())); err != nil {
		t.Fatal(err)
	}
	if v, held := bank(other); !held || v != "" {
		t.Errorf("a deleted entry keeps %q (held %v), want it blank", v, held)
	}
}

// TestImportIDsStable: two app versions importing the same file must derive the same IDs, or the family gets
// every row twice. The literals pin FillImportIDs over Cyrillic fields, identical rows told apart by order,
// an existing ID, and Author and Checked (left out of the hash).
func TestImportIDsStable(t *testing.T) {
	file := []Entry{
		{Kind: Expense, Date: "2026-12-02", Category: "Еда", Amount: 150000, Currency: "RUB", Note: "рынок", Author: "Мама", Checked: "import"},
		{Kind: Expense, Date: "2026-12-02", Category: "Еда", Amount: 150000, Currency: "RUB", Note: "рынок", Author: "Мама", Checked: "import"},
		{ID: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Kind: Expense, Date: "2026-12-04", Category: "Жильё", Amount: 50000, Currency: "RUB"},
		{Kind: Income, Date: "2026-12-03", Category: "Зарплата", Amount: 250000, Currency: "USD", Note: "аванс"},
	}
	FillImportIDs(file)
	want := []string{
		"OE5DXVA6T2GDLBLR2ZBZ3IQI4M",
		"TJCRSHSX3KUNH7GRJIZFUZOGKA",
		"AAAAAAAAAAAAAAAAAAAAAAAAAA",
		"KAEEYWD5SU2RCOM6QWY5K6Z2BI",
	}
	for i, e := range file {
		if e.ID != want[i] {
			t.Errorf("import ID %d = %q, want %q", i, e.ID, want[i])
		}
	}
	plain := []Entry{{Kind: Expense, Date: "2026-12-02", Category: "Еда", Amount: 150000, Currency: "RUB", Note: "рынок"}}
	FillImportIDs(plain)
	if plain[0].ID != want[0] {
		t.Errorf("Author and Checked changed the import ID: %q, want %q", plain[0].ID, want[0])
	}
}

// TestMonthlyEntryCells: every device gives a month's entry of a series the same ID, a hash of the series and the
// month, and stamps its cells ts = 1, so two devices add a month once and a person's edit on any device beats it.
// A version that changed either would add months twice or undo edits.
func TestMonthlyEntryCells(t *testing.T) {
	s := newNode(t, testKey()).Store
	const series = "AAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := s.Import([]Entry{{ID: series, Kind: Expense, Date: "2026-11-05", Category: "Жильё", Amount: 50000_00, Currency: "RUB", Author: "Папа"}}); err != nil {
		t.Fatal(err)
	}
	es, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRepeat(es[0], true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Repeat("2026-12-15"); err != nil {
		t.Fatal(err)
	}
	cells, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	const dec = "ORYHVERTNIXWTFTHFRKYYY7C3A"
	got := map[[2]string]Cell{}
	for _, c := range cells {
		got[[2]string{c.Entity, c.Field}] = c
	}
	for f, v := range map[string]string{"kind": "expense", "date": "2026-12-05", "category": "Жильё", "amount": "5000000", "currency": "RUB", "author": "Папа", "series": series} {
		if c := got[[2]string{dec, f}]; c.Value != v || c.TS != 1 {
			t.Errorf("December's %s = %q at ts %d, want %q at ts 1", f, c.Value, c.TS, v)
		}
	}
	if c := got[[2]string{"repeat/" + series, "day"}]; c.Value != "5" {
		t.Errorf("the rule's day = %q, want 5", c.Value)
	}
}

// TestRevivedID: a restore brings a deleted entry back under sha256("revived " + id), its first 16 bytes in base32,
// and an ID deleted in its turn under revived of that ID. Every device must derive the same, or two devices that
// restore one backup add the entry twice.
func TestRevivedID(t *testing.T) {
	const id = "AAAAAAAAAAAAAAAAAAAAAAAAAA"
	if got := revived(id); got != "XE75KDIOCOJIYN7RZPBLUT7ORY" {
		t.Errorf("revived(%s) = %s", id, got)
	}
	if got := revived(revived(id)); got != "454ESA3Y43BNOAWPJEJW6RO5VA" {
		t.Errorf("revived twice = %s", got)
	}
}

// TestRefusesCellsFarAhead: a cell merges with a timestamp up to 1e15 ms (about the year 33658), whatever this device's
// clock and whatever is here already, and never with one above. Agreed 2026-12-22: the window before it, 30 days
// past each device's own clock and newest timestamp, let two devices of a family answer differently about one cell, so a
// clock once far ahead hid the family's entries from a new device for weeks. A ceiling at all was agreed 2026-12-15,
// after a cell near MaxInt64 was shown to freeze every later edit of the family.
func TestRefusesCellsFarAhead(t *testing.T) {
	top := Cell{Entity: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Field: "note", Value: "top", TS: 1_000_000_000_000_000, Device: "x"}
	over := Cell{Entity: "BBBBBBBBBBBBBBBBBBBBBBBBBB", Field: "note", Value: "over", TS: 1_000_000_000_000_001, Device: "x"}
	poison := Cell{Entity: "CCCCCCCCCCCCCCCCCCCCCCCCCC", Field: "note", Value: "max", TS: math.MaxInt64, Device: "\uffff"}
	for _, year := range []int{2001, 2026, 2100} {
		for _, order := range [][]Cell{{top, over, poison}, {poison, over, top}} {
			t.Run(fmt.Sprintf("clock in %d, %s first", year, order[0].Value), func(t *testing.T) {
				clockAt(t, time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), func(t *testing.T) {
					s := newNode(t, testKey()).Store
					for _, c := range order { // one at a time: a cell already here must not move the ceiling
						if _, err := s.Merge([]Cell{c}); err != nil {
							t.Fatal(err)
						}
					}
					if got := must(s.All()); !slices.Equal(got, []Cell{top}) {
						t.Errorf("the ledger holds %+v; want only the cell at the ceiling", got)
					}
				})
			})
		}
	}
}

// TestEqualTSGreaterDeviceWins pins the meaning of d: the write session that last wrote the cell.
// At equal TS every device must keep the cell with the greater d, whichever order they arrive in,
// or a family split by merge order would never converge again.
func TestEqualTSGreaterDeviceWins(t *testing.T) {
	lo := Cell{Entity: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Field: "amount", Value: "100", TS: 1000, Device: "writer-a"}
	hi := Cell{Entity: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Field: "amount", Value: "200", TS: 1000, Device: "writer-z"}
	for name, order := range map[string][]Cell{"lo then hi": {lo, hi}, "hi then lo": {hi, lo}} {
		s := newNode(t, testKey()).Store
		if _, err := s.Merge(order); err != nil {
			t.Fatal(err)
		}
		cells, err := s.All()
		if err != nil || len(cells) != 1 || cells[0] != hi {
			t.Fatalf("%s: cells %v, %v; want only the greater d %v", name, cells, err, hi)
		}
	}
}

// TestRegistryKeyStableAcrossReopen pins the split of the two IDs: meta.device_id keys the device
// registry and survives a reopen, while the write session stamping d is new on every Open and is
// never stored. A version that swapped them would rename the device on every restart.
func TestRegistryKeyStableAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.markSeen("2026-12-01"); err != nil {
		t.Fatal(err)
	}
	id, writer := mustDeviceID(t, s), s.writer
	if writer == id {
		t.Fatalf("write session %q is the stable device id: a database copy would share its stamps", writer)
	}
	stampedWith := func(s *Store, w string) bool {
		cells, err := s.All()
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(cells, func(c Cell) bool {
			return c.Entity == "device/"+id && c.Field == "seen" && c.Device == w
		})
	}
	if !stampedWith(s, writer) {
		t.Fatal("the seen cell is not stamped with this Open's writer")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := mustDeviceID(t, s); got != id {
		t.Fatalf("device_id after reopen = %q, want the stable %q", got, id)
	}
	if s.writer == writer {
		t.Fatal("writer did not change on reopen: two Opens of one database would share stamps")
	}
	if err := s.markSeen("2026-12-02"); err != nil {
		t.Fatal(err)
	}
	if !stampedWith(s, s.writer) {
		t.Fatal("after reopen the seen cell is not under the same registry key with the new writer")
	}
}
