package ledger

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Fixed codes, so the pinned vectors in protocol_test.go stay valid.
const (
	testCode  = "JRZH-MJJW-UW3E-EQKF-FL4L-5JGR-IBWM-UDTJ-PIAA-7I5V-QYLD-G5S6-447O-3A3W"
	otherCode = "KNKZ-W6CF-DGD5-ZQJE-C5J4-OYHA-S5B7-ZJ53-MYQ3-5LRN-DTXO-TDMY-T4MC-64M2"
)

var testKey = sync.OnceValue(func() []byte {
	k, err := lanKey(testCode)
	if err != nil {
		panic(err)
	}
	return k
})

func newNode(t *testing.T, key []byte) *Node {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	n := &Node{Store: s}
	n.SetKey(key)
	return n
}

// serve starts a peer device in b's family and no other, and returns its address.
func serve(t *testing.T, b *Node) string {
	return serveLAN(t, newLAN(b))
}

func newLAN(nodes ...*Node) *LAN {
	l := &LAN{}
	for _, n := range nodes {
		l.Add(n)
	}
	return l
}

func serveLAN(t *testing.T, l *LAN) string {
	srv := httptest.NewServer(l)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func expense(category string, amount int64) Entry {
	return Entry{Kind: Expense, Date: "2026-12-01", Category: category, Amount: amount, Currency: "RUB", Author: "Папа"}
}

func mustSave(t *testing.T, s *Store, e Entry) Entry {
	t.Helper()
	e, err := s.Save(e)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func mustSync(t *testing.T, a *Node, addr string) {
	t.Helper()
	if err := a.SyncWith(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
}

func mustDeviceID(t *testing.T, s *Store) string {
	t.Helper()
	id, err := s.Get("device_id")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func month(t *testing.T, s *Store) []Entry {
	t.Helper()
	es, err := s.Month("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func assertConverged(t *testing.T, a, b *Node) {
	t.Helper()
	ca, _ := a.Store.All()
	cb, _ := b.Store.All()
	if !reflect.DeepEqual(ca, cb) {
		t.Fatalf("stores differ:\nA %+v\nB %+v", ca, cb)
	}
}

func TestSyncAddEditDelete(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, b)

	food := mustSave(t, a.Store, expense("Продукты", 150000))
	mustSave(t, b.Store, expense("Коммуналка", 420000))
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	if got := month(t, b.Store); len(got) != 2 {
		t.Fatalf("want 2 entries, got %+v", got)
	}

	food.Amount = 160000
	mustSave(t, b.Store, food)
	mustSync(t, a, addr)
	if err := a.Store.Delete(food.ID); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	if got := month(t, b.Store); len(got) != 1 || got[0].Category != "Коммуналка" || got[0].Author != "Папа" {
		t.Fatalf("want only Коммуналка by Папа, got %+v", got)
	}
}

// TestOnMergeSaysWhenSyncBroughtChanges: the UI tells of a sync only when it brought something, so OnMerge fires
// for a peer's new entry, and not for a sync with nothing new or one that only sent this device's own entries.
func TestOnMergeSaysWhenSyncBroughtChanges(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	merged := 0
	a.OnMerge = func() { merged++ }
	addr := serve(t, b)
	mustSync(t, a, addr) // the devices learn of each other
	merged = 0
	mustSave(t, b.Store, expense("Продукты", 150000))
	mustSync(t, a, addr)
	mustSync(t, a, addr)
	mustSave(t, a.Store, expense("Коммуналка", 420000))
	mustSync(t, a, addr)
	if merged != 1 {
		t.Errorf("OnMerge fired %d times, want once: for the peer's entry", merged)
	}
}

func TestConcurrentEditsMergePerField(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, b)
	e := mustSave(t, a.Store, expense("Продукты", 100))
	mustSync(t, a, addr)

	// Offline: A changes the amount, B changes the note. Both edits must survive.
	ea, eb := e, e
	ea.Amount = 200
	eb.Note = "рынок"
	mustSave(t, a.Store, ea)
	mustSave(t, b.Store, eb)
	// Both change the category: the later write wins everywhere.
	ea.Category, eb.Category = "Дети", "Здоровье"
	mustSave(t, a.Store, ea)
	time.Sleep(10 * time.Millisecond) // timestamps are ms: writes in the same ms have no "later"
	mustSave(t, b.Store, eb)
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	got := month(t, a.Store)[0]
	if got.Amount != 200 || got.Note != "рынок" || got.Category != "Здоровье" {
		t.Fatalf("per-field merge failed: %+v", got)
	}
}

// Amount and currency, kind and category travel together: the later edit wins as a pair, never a mix of two edits.
func TestPairedFieldsStayTogether(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, b)
	e := mustSave(t, a.Store, expense("Продукты", 150000))
	mustSync(t, a, addr)

	ea, eb := e, e
	ea.Amount, ea.Currency, ea.Kind, ea.Category = 1650, "USD", Income, "Зарплата"
	eb.Amount, eb.Category = 160000, "Кафе"
	if err := a.Store.Update(e, ea); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond) // B writes later, so its amount and category win
	if err := b.Store.Update(e, eb); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	got := month(t, a.Store)[0]
	if got.Amount != 160000 || got.Currency != "RUB" || got.Kind != Expense || got.Category != "Кафе" {
		t.Fatalf("paired fields mixed: %+v", got)
	}
}

// A rename leaves concurrent edits of other fields alone: the amount and note changed offline both survive.
func TestRenameKeepsOtherEdits(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, b)
	e := mustSave(t, a.Store, expense("Бензин", 150000))
	mustSync(t, a, addr)

	eb := e
	eb.Amount, eb.Note = 160000, "рынок"
	if err := b.Store.Update(e, eb); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.RenameCategory(Expense, "Бензин", "Заправка"); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, addr)
	assertConverged(t, a, b)
	got := month(t, a.Store)[0]
	if got.Category != "Заправка" || got.Amount != 160000 || got.Note != "рынок" {
		t.Fatalf("rename lost other edits: %+v", got)
	}
}

// An edit of kind and category made before a sync beats a rename whole, whichever came first: the person chose that
// entry's category, and the rename never saw the choice.
func TestRenameYieldsToPairEdit(t *testing.T) {
	for _, renameLast := range []bool{false, true} {
		a, b := newNode(t, testKey()), newNode(t, testKey())
		addr := serve(t, b)
		e := mustSave(t, a.Store, expense("Бензин", 150000))
		mustSync(t, a, addr)

		rename := func() {
			if n, err := a.Store.RenameCategory(Expense, "Бензин", "Заправка"); err != nil || n != 1 {
				t.Fatalf("RenameCategory = %d, %v; want 1", n, err)
			}
		}
		if !renameLast {
			rename()
		}
		time.Sleep(10 * time.Millisecond)
		eb := e
		eb.Kind, eb.Category = Income, "Зарплата"
		if err := b.Store.Update(e, eb); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
		if renameLast {
			rename()
		}
		mustSync(t, a, addr)
		assertConverged(t, a, b)
		if got := month(t, a.Store)[0]; got.Kind != Income || got.Category != "Зарплата" {
			t.Errorf("rename last %t: it beat the edit: %+v", renameLast, got)
		}
	}
}

// A rename holds when another device imports the same file later, before a sync.
func TestRenameBeatsLaterImport(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	file := []Entry{expense("Бензин", 150000)}
	FillImportIDs(file)
	if _, err := a.Store.Import(file); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.RenameCategory(Expense, "Бензин", "Заправка"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond) // by the clock the import is the later write
	if _, err := b.Store.Import(file); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a, serve(t, b))
	assertConverged(t, a, b)
	if got := month(t, b.Store); len(got) != 1 || got[0].Category != "Заправка" {
		t.Fatalf("a later import undid the rename: %+v", got)
	}
}

func TestDeleteBeatsConcurrentEdit(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, b)
	e := mustSave(t, a.Store, expense("Продукты", 100))
	mustSync(t, a, addr)
	if err := a.Store.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	e.Amount = 999 // B edits after A deleted: newer timestamp, still must not resurrect
	mustSave(t, b.Store, e)
	mustSync(t, a, addr)
	if got := month(t, a.Store); len(got) != 0 {
		t.Fatalf("deleted entry came back: %+v", got)
	}
	if got := month(t, b.Store); len(got) != 0 {
		t.Fatalf("deleted entry came back on peer: %+v", got)
	}
}

// A delete that reached this device refuses an edit from a form that was open, even with no field changed, and leaves
// every cell as it was, timestamps too.
func TestUpdateRefusesDeletedEntry(t *testing.T) {
	s := newNode(t, testKey()).Store
	e := mustSave(t, s, expense("Продукты", 100))
	if err := s.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	before := must(s.All())
	edited := e
	edited.Amount, edited.Note = 200, "секрет"
	for name, to := range map[string]Entry{"changed": edited, "no field changed": e} {
		if err := s.Update(e, to); !errors.Is(err, ErrDeleted) {
			t.Errorf("Update (%s) = %v, want ErrDeleted", name, err)
		}
		if after := must(s.All()); !slices.Equal(after, before) {
			t.Errorf("Update (%s) changed cells:\n%+v\nwant\n%+v", name, after, before)
		}
	}
}

// After one sync each side lists the other under its name and the day; a device never lists itself.
func TestSyncListsDevices(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	for n, name := range map[*Node]string{a: "Папа", b: "Мама"} {
		if err := n.Store.Set("name", name); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, a, serve(t, b))
	today := time.Now().Format(time.DateOnly)
	for n, want := range map[*Node]string{a: "Мама", b: "Папа"} {
		if ds, err := n.Store.Devices(); err != nil || !slices.Equal(ds, []Device{{Name: want, Seen: today}}) {
			t.Errorf("devices = %+v, %v; want only %s today", ds, err, want)
		}
	}
}

// A device on another version of the app is said to be one, whichever side reaches the other, not ignored:
// two versions that ignore each other look like no one around, and the family drifts apart unseen.
func TestOtherVersionIsSaid(t *testing.T) {
	newer := httptest.NewServer(http.NotFoundHandler()) // no /v4/sync there
	defer newer.Close()
	a := newNode(t, testKey())
	if err := a.SyncWith(t.Context(), strings.TrimPrefix(newer.URL, "http://")); !errors.Is(err, ErrOtherVersion) {
		t.Fatalf("sync with a newer app: %v", err)
	}
	var got error
	l := newLAN(a)
	l.OnSync = func(_ string, err error) { got = err }
	w := httptest.NewRecorder()
	l.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v2/sync", strings.NewReader("x")))
	if w.Code != http.StatusNotFound || !errors.Is(got, ErrOtherVersion) {
		t.Fatalf("an older app's sync: %d, %v", w.Code, got)
	}
	for msg, want := range map[string]string{magic: magic, "greedster/2 ABCDEF": "greedster/2", "greedster/5": "greedster/5", "M-SEARCH * HTTP/1.1": ""} {
		if v := announced([]byte(msg)); v != want {
			t.Errorf("announced(%q) = %q, want %q", msg, v, want)
		}
	}
}

// homeNode is a new device in the family of code: its Home and that family's Node.
func homeNode(t *testing.T, code string) (*Home, *Node) {
	t.Helper()
	h, err := OpenHome(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	s, key, err := h.Add(code)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{Store: s}
	n.SetKey(key)
	return h, n
}

// farewell is what err says the peer did, and in which family here; -1 for a bare refusal or none.
func farewell(err error) (Moved, *Store) {
	var f *Farewell
	if errors.As(err, &f) {
		return f.Why, f.Store
	}
	return -1, nil
}

// TestFarewells: a device that moved on from a family says why to its devices for QuietDays, sealed with that family's
// key, so no side has to trust an address it once knew. Anyone else hears a bare refusal.
func TestFarewells(t *testing.T) {
	papaHome, papa := homeNode(t, testCode)
	mamaHome, mama := homeNode(t, testCode)
	other, err := lanKey(otherCode)
	if err != nil {
		t.Fatal(err)
	}
	var papaHeard, mamaHeard error
	papaLAN, mamaLAN := newLAN(papa), newLAN(mama)
	papaLAN.OnSync = func(_ string, err error) { papaHeard = err }
	mamaLAN.OnSync = func(_ string, err error) { mamaHeard = err }
	papaAt, mamaAt := serveLAN(t, papaLAN), serveLAN(t, mamaLAN)
	if err := mamaLAN.SyncWith(t.Context(), serve(t, newNode(t, other))); !errors.Is(err, ErrOtherFamily) || errors.As(err, new(*Farewell)) {
		t.Fatalf("a neighbour: %v", err)
	}
	if err := mamaLAN.SyncWith(t.Context(), papaAt); err != nil {
		t.Fatal(err)
	}

	// Papa's device takes a new family code. Mama, still on the old one, hears it from him; he hears she has the old one.
	newCode := NewFamilyCode()
	key, err := papa.Store.SetFamily(newCode)
	if err != nil {
		t.Fatal(err)
	}
	papa.SetKey(key)
	papaLAN.SetFormers(papaHome.Formers())
	if why, s := farewell(mamaLAN.SyncWith(t.Context(), papaAt)); why != NewCode || s != mama.Store {
		t.Fatalf("Mama to Papa after his new code: %v in %v", why, s)
	}
	if why, s := farewell(papaHeard); why != OldCode || s != papa.Store {
		t.Fatalf("Papa heard Mama on the old code as %v in %v", why, s)
	}
	if err := papaLAN.SyncWith(t.Context(), mamaAt); !errors.Is(err, ErrOtherFamily) || errors.As(err, new(*Farewell)) {
		t.Fatalf("Papa to Mama: she cannot know his new code, so a bare refusal: %v", err)
	}

	// Both in Grandma's family too: that one syncs, yet the new code is news all the same.
	granny := NewFamilyCode()
	gs, gkey, err := mamaHome.Add(granny)
	if err != nil {
		t.Fatal(err)
	}
	mamaG := &Node{Store: gs}
	mamaG.SetKey(gkey)
	mamaLAN.Add(mamaG)
	_, papaG := homeNode(t, granny)
	papaLAN.Add(papaG)
	if why, _ := farewell(mamaLAN.SyncWith(t.Context(), papaAt)); why != NewCode {
		t.Fatalf("a new code hidden by another family's sync: %v", why)
	}

	// Mama leaves Grandma's family: Papa hears it there, and only a bare refusal for his new code.
	if err := mamaHome.Leave(gs); err != nil {
		t.Fatal(err)
	}
	mamaLAN.Remove(mamaG)
	mamaLAN.SetFormers(mamaHome.Formers())
	if why, s := farewell(papaLAN.SyncWith(t.Context(), mamaAt)); why != Left || s != papaG.Store {
		t.Fatalf("Papa to Mama after she left: %v in %v", why, s)
	}
	if !errors.Is(mamaHeard, ErrOtherFamily) || errors.As(mamaHeard, new(*Farewell)) {
		t.Fatalf("Mama left that family: its devices are neighbours to her, heard %v", mamaHeard)
	}
	if _, _, err := mamaHome.Add(granny); err != nil || len(mamaHome.Formers()) != 0 {
		t.Fatalf("back in Grandma's family, Mama still says goodbye there: %v %d", err, len(mamaHome.Formers()))
	}

	// Papa keeps the old code's LAN key, not the code. QuietDays on, the new code is old news: a bare refusal,
	// and the key is gone from his ledger.
	if was, err := papa.Store.secret("was"); err != nil || !strings.HasPrefix(was, hex.EncodeToString(testKey())+" ") || strings.Contains(was, testCode) {
		t.Fatalf("Papa keeps %q, %v: want the old key, not the code", was, err)
	}
	if err := papa.Store.Set("was", hex.EncodeToString(testKey())+" "+time.Now().AddDate(0, 0, -QuietDays).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	papaLAN.SetFormers(papaHome.Formers())
	if err := mamaLAN.SyncWith(t.Context(), papaAt); !errors.Is(err, ErrOtherFamily) || errors.As(err, new(*Farewell)) {
		t.Fatalf("a farewell older than QuietDays: %v", err)
	}
	if was, err := papa.Store.Get("was"); err != nil || was != "" {
		t.Fatalf("Papa still keeps %q, %v after QuietDays", was, err)
	}
}

func TestOtherFamily(t *testing.T) {
	other, err := lanKey(otherCode)
	if err != nil {
		t.Fatal(err)
	}
	a, b := newNode(t, testKey()), newNode(t, other)
	mustSave(t, b.Store, expense("Прочее", 100))
	if err := a.SyncWith(t.Context(), serve(t, b)); !errors.Is(err, ErrOtherFamily) {
		t.Fatalf("want ErrOtherFamily, got %v", err)
	}
	got, _ := a.Store.All()
	if slices.ContainsFunc(got, func(c Cell) bool { return c.Device != a.Store.writer }) { // only a's own write session may be in there
		t.Fatalf("got data from a stranger: %+v", got)
	}
}

// Mama keeps her own family's books and her mother's on one device. Each family gets only its own entries,
// and a device that is in one of her families is not called a stranger for the other.
func TestOneDeviceSeveralFamilies(t *testing.T) {
	granny, err := lanKey(otherCode)
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := newNode(t, testKey()), newNode(t, granny)
	mama := newLAN(ours, theirs)
	papa, laptop := newNode(t, testKey()), newNode(t, granny) // the grandmother's family's laptop
	mustSave(t, ours.Store, expense("Продукты", 100))
	mustSave(t, theirs.Store, expense("Здоровье", 200))
	mustSave(t, papa.Store, expense("Транспорт", 300))
	mustSave(t, laptop.Store, expense("Дом", 400))

	if err := mama.SyncWith(t.Context(), serve(t, papa)); err != nil {
		t.Fatalf("mama with papa: %v", err)
	}
	mustSync(t, laptop, serveLAN(t, mama)) // the server picks the family by the key the cells are sealed with
	for _, c := range []struct {
		who  string
		s    *Store
		want []int64
	}{{"mama's family", ours.Store, []int64{100, 300}}, {"papa", papa.Store, []int64{100, 300}},
		{"grandmother's family on mama's device", theirs.Store, []int64{200, 400}}, {"laptop", laptop.Store, []int64{200, 400}}} {
		var got []int64
		for _, e := range month(t, c.s) {
			got = append(got, e.Amount)
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s has %v, want %v", c.who, got, c.want)
		}
	}
	stranger, err := lanKey(NewFamilyCode())
	if err == nil {
		err = mama.SyncWith(t.Context(), serve(t, newNode(t, stranger)))
	}
	if !errors.Is(err, ErrOtherFamily) {
		t.Errorf("mama with a device in none of her families: %v, want ErrOtherFamily", err)
	}
}

// A family whose ledger cannot be read stops neither direction of another family's sync, whichever comes first,
// and is still reported.
func TestOneFamilyFailsOthersSync(t *testing.T) {
	other := must(lanKey(otherCode))
	for _, brokenFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "broken first", false: "broken last"}[brokenFirst], func(t *testing.T) {
			a1, a2 := newNode(t, testKey()), newNode(t, other)
			b1, b2 := newNode(t, testKey()), newNode(t, other)
			if _, err := b1.Store.db.Exec(`DROP TABLE cells`); err != nil {
				t.Fatal(err)
			}
			mustSave(t, a1.Store, expense("Еда", 100))
			mustSave(t, a2.Store, expense("Продукты", 200))
			mustSave(t, b2.Store, expense("Дом", 300))
			nodesA, nodesB := []*Node{a1, a2}, []*Node{b1, b2}
			if !brokenFirst {
				nodesA, nodesB = []*Node{a2, a1}, []*Node{b2, b1}
			}
			la, lb := newLAN(nodesA...), newLAN(nodesB...)
			addrA, addrB := serveLAN(t, la), serveLAN(t, lb)
			if err := la.SyncWith(t.Context(), addrB); !errors.Is(err, ErrPeerFailed) {
				t.Errorf("a to b: %v, want ErrPeerFailed", err)
			}
			if err := lb.SyncWith(t.Context(), addrA); err == nil || errors.Is(err, ErrOtherFamily) {
				t.Errorf("b to a: %v, want the broken ledger's error", err)
			}
			for who, s := range map[string]*Store{"a's": a2.Store, "b's": b2.Store} {
				var got []int64
				for _, e := range month(t, s) {
					got = append(got, e.Amount)
				}
				if slices.Sort(got); !slices.Equal(got, []int64{200, 300}) {
					t.Errorf("%s family has %v, want both entries: the healthy family never synced", who, got)
				}
			}
		})
	}
}

// A device out of reach is tried once, not once per family: each try may take a whole timeout.
func TestUnreachableDeviceTriedOnce(t *testing.T) {
	var tries atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		tries.Add(1)
		panic(http.ErrAbortHandler) // drops the connection without an answer
	}))
	defer peer.Close()
	l := newLAN(newNode(t, testKey()), newNode(t, must(lanKey(otherCode))))
	if err := l.SyncWith(t.Context(), peer.Listener.Addr().String()); err == nil {
		t.Error("no error from a device that does not answer")
	}
	if n := tries.Load(); n != 1 {
		t.Errorf("tried %d times for two families, want once", n)
	}
}

func TestTotalsAndMissingRates(t *testing.T) {
	a := newNode(t, testKey())
	s := a.Store
	mustSave(t, s, Entry{Kind: Income, Date: "2026-12-01", Category: "Зарплата", Amount: 100000, Currency: "USD"})
	mustSave(t, s, Entry{Kind: Expense, Date: "2026-12-01", Category: "Продукты", Amount: 340000, Currency: "THB"})
	mustSave(t, s, Entry{Kind: Expense, Date: "2026-12-02", Category: "Продукты", Amount: 500, Currency: "RUB"})
	mustSave(t, s, Entry{Kind: Expense, Date: "2023-01-01", Category: "Прочее", Amount: 100, Currency: "RUB"})

	missing, err := s.MissingRates()
	if err != nil || !reflect.DeepEqual(missing, []string{"2026-12-01", "2026-12-02"}) {
		t.Fatalf("MissingRates = %v, %v", missing, err)
	}

	// Rates come from a fake source in the real response shape.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"date":"x","usd":{"rub":80,"eur":0.9,"czk":21,"thb":34,"php":58}}`)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	a.UpdateRates(context.Background())
	if missing, _ := s.MissingRates(); len(missing) != 0 {
		t.Fatalf("rates still missing for %v", missing)
	}

	es := month(t, s)
	tot, err := s.Totals(es)
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.005 }
	// 3400 THB = 100 USD = 8000 RUB; 5 RUB = 0.0625 USD.
	if !near(tot.Income.USD, 1000) || !near(tot.Income.Main, 80000) ||
		!near(tot.Expense.USD, 100.0625) || !near(tot.Expense.Main, 8005) ||
		!near(tot.Expenses["Продукты"].Main, 8005) || tot.Missing != 0 {
		t.Fatalf("totals wrong: %+v", tot)
	}
}

// TestTotalsGuess: an entry whose date has no rate yet counts in Guess at the last one out before it, past a stored 0;
// one with no rate before at all is Unrated, unless in RUB. The real totals leave them out, except that an entry in RUB counts in RUB.
func TestTotalsGuess(t *testing.T) {
	s := newNode(t, testKey()).Store
	for date, perUSD := range map[string]map[string]float64{
		"2026-11-28": {"RUB": 80, "THB": 40, "PHP": 50},
		"2026-11-30": {"RUB": 100, "THB": 34, "PHP": 0},
	} {
		if err := s.SaveRates(date, perUSD); err != nil {
			t.Fatal(err)
		}
	}
	tot, err := s.Totals([]Entry{
		{Kind: Income, Date: "2026-11-30", Amount: 340000, Currency: "THB"},                // its own rate: 10 000 ₽
		{Kind: Expense, Date: "2026-12-01", Amount: 340000, Currency: "THB"},               // the 30th's: 10 000 ₽
		{Kind: Expense, Date: "2026-12-02", Amount: 500000, Currency: "PHP"},               // the 28th's PHP, the 30th's RUB: 10 000 ₽
		{Kind: Expense, Date: "2024-01-01", Amount: 100, Currency: "THB"},                  // before every rate
		{Kind: Expense, Date: "2024-01-01", Amount: 100, Currency: "RUB", Category: "Еда"}, // RUB needs none: 1 ₽
	})
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.005 }
	if err != nil || !near(tot.Income.Main, 10000) || tot.Expense != (Money{Main: 1}) || tot.Expenses["Еда"] != (Money{Main: 1}) || tot.Missing != 3 || tot.MissingUSD != 4 ||
		!near(tot.Guess.Income, 10000) || !near(tot.Guess.Expense, 20001) || tot.Guess.Unrated != 1 {
		t.Fatalf("Totals = %+v, %v", tot, err)
	}
}

// TestTotalsInMainCurrency: totals count in the currency the family picked, RUB until then or while the value there is no
// currency. An entry in it counts at once, any other waits for the rate of its day; with USD both sums are the same.
func TestTotalsInMainCurrency(t *testing.T) {
	s := newNode(t, testKey()).Store
	if err := s.SaveRates("2026-12-01", map[string]float64{"RUB": 80, "EUR": 0.8}); err != nil {
		t.Fatal(err)
	}
	es := []Entry{
		{Kind: Expense, Date: "2026-12-01", Amount: 1000, Currency: "USD"},
		{Kind: Expense, Date: "2026-12-01", Amount: 80000, Currency: "RUB"},
		{Kind: Expense, Date: "2026-12-02", Amount: 500, Currency: "USD"}, // no rates of this day yet
		{Kind: Expense, Date: "2026-12-02", Amount: 8000, Currency: "RUB"},
		{Kind: Expense, Date: "2026-12-02", Amount: 400, Currency: "EUR"},
	}
	for _, c := range []struct {
		picked, main        string
		spent               Money
		guess               float64
		missing, missingUSD int
	}{
		{"", "RUB", Money{Main: 1680, USD: 20}, 2480, 2, 3},
		{"EUR", "EUR", Money{Main: 20, USD: 20}, 24.8, 2, 3},
		{"USD", "USD", Money{Main: 25, USD: 25}, 31, 2, 2},
		{"€", "RUB", Money{Main: 1680, USD: 20}, 2480, 2, 3},
	} {
		if c.picked != "" {
			if err := s.SetMainCurrency(c.picked); err != nil {
				t.Fatal(err)
			}
		}
		if main, err := s.MainCurrency(); err != nil || main != c.main {
			t.Errorf("picked %q: MainCurrency() = %q, %v, want %s", c.picked, main, err, c.main)
		}
		near := func(a, b float64) bool { return math.Abs(a-b) < 0.005 }
		tot, err := s.Totals(es)
		if err != nil || !near(tot.Expense.Main, c.spent.Main) || !near(tot.Expense.USD, c.spent.USD) || !near(tot.Guess.Expense, c.guess) ||
			tot.Missing != c.missing || tot.MissingUSD != c.missingUSD {
			t.Errorf("picked %q: Totals = %+v, %v, want %+v", c.picked, tot, err, c)
		}
	}
}

// TestGoal: a goal holds from the month it was picked in to the next one's, 20 before the first. Any whole percent
// stands, also one only a newer version offers, and what is none counts as not picked.
func TestGoal(t *testing.T) {
	s := newNode(t, testKey()).Store
	if got, err := s.Goal("2026-12"); err != nil || got != 20 {
		t.Errorf("before any pick Goal() = %d, %v, want 20", got, err)
	}
	if err := s.write(goals, map[string]string{"2025-12": "30", "2026-03": "100", "2026-04": "1",
		"2026-05": "0", "2026-06": "101", "2026-07": "12.5", "2026-08": "много", "2026-10": "50",
		"0": "70", "2026-10-05": "70", "2026-13": "70"}, true); err != nil {
		t.Fatal(err)
	}
	for month, want := range map[string]int{"2025-11": 20, "2025-12": 30, "2026-02": 30, "2026-03": 100, "2026-04": 1,
		"2026-05": 1, "2026-08": 1, "2026-09": 1, "2026-10": 50, "2027-01": 50} {
		if got, err := s.Goal(month); err != nil || got != want {
			t.Errorf("Goal(%s) = %d, %v, want %d", month, got, err, want)
		}
	}
}

// TestMonths: a year splits into its months; other years and deleted entries stay out.
func TestMonths(t *testing.T) {
	s := newNode(t, testKey()).Store
	for _, e := range []Entry{
		{Kind: Expense, Date: "2025-11-30", Category: "Продукты", Amount: 10000, Currency: "RUB"},
		{Kind: Expense, Date: "2025-12-01", Category: "Продукты", Amount: 20000, Currency: "RUB"},
		{Kind: Income, Date: "2025-12-31", Category: "Зарплата", Amount: 5000, Currency: "USD"},
		{Kind: Expense, Date: "2026-01-01", Category: "Продукты", Amount: 40000, Currency: "RUB"},
	} {
		mustSave(t, s, e)
		if err := s.SaveRates(e.Date, map[string]float64{"RUB": 80}); err != nil {
			t.Fatal(err)
		}
	}
	gone := mustSave(t, s, Entry{Kind: Expense, Date: "2025-12-05", Category: "Дети", Amount: 70000, Currency: "RUB"})
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}

	months, err := s.Months("2025")
	if err != nil {
		t.Fatal(err)
	}
	dec, _ := months["2025-12"].Of(Expense)
	salary, byIncome := months["2025-12"].Of(Income)
	if len(months) != 2 || months["2025-11"].Expense.Main != 100 || dec.Main != 200 ||
		salary.Main != 4000 || byIncome["Зарплата"].USD != 50 {
		t.Fatalf("Months(2025) = %+v", months)
	}

	var both Totals
	both.Add(months["2025-11"])
	both.Add(months["2025-12"])
	if both.Expense.Main != 300 || both.Income != salary || both.Expenses["Продукты"].Main != 300 || both.Incomes["Зарплата"].USD != 50 {
		t.Fatalf("November and December together are %+v", both)
	}
	if months["2025-11"].Expenses["Продукты"].Main != 100 {
		t.Fatal("adding a month up changed it")
	}
}

// Months keeps what it counted, but never past a change: an edit, a rate, another device's cells, a delete or another main
// currency.
func TestMonthsFollowsChanges(t *testing.T) {
	a, b := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	want := func(after string, spent float64) {
		t.Helper()
		for range 2 { // counted, then kept
			if months, err := a.Months("2026"); err != nil || math.Abs(months["2026-12"].Expense.Main-spent) > 0.005 {
				t.Fatalf("after %s: %v, %v; want %v", after, months["2026-12"].Expense.Main, err, spent)
			}
		}
	}
	want("nothing", 0)
	e := mustSave(t, a, Entry{Kind: Expense, Date: "2026-12-01", Category: "Кафе", Amount: 1000, Currency: "USD"})
	want("an entry without a rate", 0)
	if err := a.SaveRates(e.Date, map[string]float64{"RUB": 80}); err != nil {
		t.Fatal(err)
	}
	want("its rate", 800)
	e.Amount = 2000
	mustSave(t, a, e)
	want("an edit", 1600)
	mustSave(t, b, Entry{Kind: Expense, Date: "2026-12-01", Category: "Кафе", Amount: 500, Currency: "USD"})
	cells, err := b.cellsUnder([]string{""})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Merge(cells); err != nil {
		t.Fatal(err)
	}
	want("a sync", 2000)
	if err := a.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	want("a delete", 400)
	if err := a.SetMainCurrency("USD"); err != nil {
		t.Fatal(err)
	}
	want("USD picked here", 5)
	if err := a.SaveRates(e.Date, map[string]float64{"EUR": 0.8}); err != nil {
		t.Fatal(err)
	}
	syncBoth(t, a, b)
	if err := b.SetMainCurrency("EUR"); err != nil {
		t.Fatal(err)
	}
	syncBoth(t, a, b)
	want("EUR picked on another device", 4)
}

// A second Greedster on the same folder writes past this one's memory: its entries count in the totals and sync all the same.
func TestSecondAppOnTheSameLedger(t *testing.T) {
	n, peer := newNode(t, testKey()), newNode(t, testKey())
	addr := serve(t, peer)
	want := func(after string, spent int64, entries int) {
		t.Helper()
		if months, err := n.Store.Months("2026"); err != nil || months["2026-12"].Own["RUB"].Expense != spent {
			t.Errorf("after %s: spent %d, %v; want %d", after, months["2026-12"].Own["RUB"].Expense, err, spent)
		}
		if err := n.SyncWith(t.Context(), addr); err != nil {
			t.Fatal(err)
		}
		if c, err := peer.Store.Count(); err != nil || c != entries {
			t.Errorf("after %s: the other device has %d entries, %v; want %d", after, c, err, entries)
		}
	}
	e := mustSave(t, n.Store, expense("Кафе", 1000))
	for range 3 { // until a sync brings nothing and what is kept in memory settles
		want("the first entry", 1000, 1)
	}

	second, err := Open(n.Store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	mustSave(t, second, expense("Продукты", 500))
	want("the second app's entry", 1500, 2)
	want("the second app's entry", 1500, 2)
	if err := second.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	want("the second app's delete", 500, 1)
}

// A currency added to the list gets rates on dates that have the others. One the list lacks, from a newer version,
// is not asked for every 10 minutes forever: that version fetches it. A date in USD alone still needs the main currency:
// one picked later gets rates on dates that lack it, unless no rate of it comes from here.
func TestMissingRatesPerCurrency(t *testing.T) {
	defer func(c []string) { Currencies = c }(Currencies)
	Currencies = append(slices.Clone(Currencies), "KZT")
	s := newNode(t, testKey()).Store
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		if err := s.SaveRates(d, map[string]float64{"RUB": 80, "THB": 34, "PHP": 58}); err != nil {
			t.Fatal(err)
		}
	}
	for d, c := range map[string]string{"2026-12-01": "KZT", "2026-12-02": "GBP", "2026-12-03": "USD", "2026-12-04": "USD"} {
		mustSave(t, s, Entry{Kind: Expense, Date: d, Category: "Прочее", Amount: 100, Currency: c})
	}
	for _, main := range []string{"RUB", "THB", "EUR", "USD", "GBP"} {
		if err := s.SetMainCurrency(main); err != nil {
			t.Fatal(err)
		}
		want := []string{"2026-12-01", "2026-12-04"}
		if main == "EUR" {
			want = []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"}
		}
		if missing, err := s.MissingRates(); err != nil || !slices.Equal(missing, want) {
			t.Errorf("in %s: MissingRates = %v, %v, want %v", main, missing, err, want)
		}
	}
}

// An entry of a kind a newer version added stays out of the list and the totals, never counted as an expense.
func TestUnknownKindStaysOut(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Продукты", 100))
	mustSave(t, s, Entry{Kind: "transfer", Date: "2026-12-01", Category: "Перевод", Amount: 500, Currency: "RUB"})
	if es := month(t, s); len(es) != 1 || es[0].Kind != Expense {
		t.Fatalf("shown: %+v; want only the expense", es)
	}
}

func TestFetchRatesKeepsSaneCurrencies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"usd":{"rub":80,"thb":0,"php":1e-300}}`)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	r, err := FetchRates(context.Background(), "2026-12-01")
	if want := map[string]float64{"RUB": 80, "EUR": 0, "CZK": 0, "THB": 0, "PHP": 0}; err != nil || !reflect.DeepEqual(r, want) {
		t.Fatalf("FetchRates = %v, %v; want RUB and 0 for the rest", r, err)
	}
}

// A day the source skipped takes its last published day's rates, and a currency left out of a day its last rate
// before; a day not published yet, while nothing later is either, is asked again later.
func TestFetchRatesFillsSkippedDays(t *testing.T) {
	days := map[string]string{
		"latest":     `{"date":"2026-12-17","usd":{"rub":83}}`,
		"2026-12-02": `{"date":"2026-12-02","usd":{"rub":80,"eur":0.9,"czk":20,"thb":34,"php":58}}`,
		"2026-12-04": `{"date":"2026-12-04","usd":{"rub":79,"eur":0.8,"czk":19,"thb":33,"php":57}}`,
		"2026-12-05": `{"date":"2026-12-05","usd":{"rub":81,"eur":0.91,"czk":21,"thb":35}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if day, ok := days[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			fmt.Fprint(w, day)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	for date, want := range map[string]map[string]float64{
		"2026-12-03": {"RUB": 80, "EUR": 0.9, "CZK": 20, "THB": 34, "PHP": 58},
		"2026-12-05": {"RUB": 81, "EUR": 0.91, "CZK": 21, "THB": 35, "PHP": 57},
	} {
		if got, err := FetchRates(t.Context(), date); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("FetchRates(%s) = %v, %v; want %v", date, got, err, want)
		}
	}
	if got, err := FetchRates(t.Context(), "2026-12-18"); !errors.Is(err, errNotPublished) {
		t.Errorf("FetchRates of a day not published yet = %v, %v; want errNotPublished", got, err)
	}
}

// Calls during a rates pass fold into one more pass after it, which finds the dates saved: each date is asked once.
func TestUpdateRatesOnePassAtATime(t *testing.T) {
	held, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		first := len(asked) == 1 && asked[r.URL.Path] == 1
		mu.Unlock()
		if first {
			close(held)
			<-release
		}
		fmt.Fprint(w, `{"usd":{"rub":80,"eur":0.9,"czk":20,"thb":34,"php":58}}`)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	n := newNode(t, testKey())
	for _, d := range []string{"2026-12-01", "2026-12-02"} {
		mustSave(t, n.Store, Entry{Kind: Expense, Date: d, Category: "Прочее", Amount: 100, Currency: "RUB"})
	}
	done := make(chan struct{})
	go func() { n.UpdateRates(t.Context()); close(done) }()
	<-held
	for range 3 {
		n.UpdateRates(t.Context()) // returns at once: the pass under way runs one more for it
	}
	close(release)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if want := map[string]int{"/2026-12-01": 1, "/2026-12-02": 1}; !maps.Equal(asked, want) {
		t.Fatalf("asked %v; want each date once", asked)
	}
	if missing, err := n.Store.MissingRates(); err != nil || len(missing) != 0 {
		t.Fatalf("MissingRates = %v, %v; want none", missing, err)
	}
}

func TestFetchRatesRejectsNoneSane(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"usd":{"rub":0,"thb":1e-300}}`)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	if r, err := FetchRates(context.Background(), "2026-12-01"); err == nil {
		t.Fatalf("FetchRates = %v, nil; want error", r)
	}
}

func TestUpdateRatesSavesPartialRates(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		fmt.Fprint(w, `{"usd":{"rub":80,"eur":0.9,"czk":20,"thb":34}}`)
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	n := newNode(t, testKey())
	mustSave(t, n.Store, Entry{Kind: Expense, Date: "2026-12-01", Category: "Прочее", Amount: 100, Currency: "RUB"})
	mustSave(t, n.Store, Entry{Kind: Expense, Date: "2026-12-01", Category: "Прочее", Amount: 100, Currency: "PHP"})
	mustSave(t, n.Store, Entry{Kind: Expense, Date: "2026-12-02", Category: "Прочее", Amount: 100, Currency: "RUB"})
	n.UpdateRates(context.Background())
	rates, err := n.Store.Rates("2026-12-01")
	if err != nil || rates["RUB"] != 80 || rates["EUR"] != 0.9 || rates["CZK"] != 20 || rates["THB"] != 34 {
		t.Fatalf("Rates = %v, %v; want the sane currencies saved", rates, err)
	}
	if _, ok := rates["PHP"]; ok {
		t.Fatalf("Rates = %v; want no PHP", rates)
	}
	if missing, err := n.Store.MissingRates(); err != nil || len(missing) != 0 {
		t.Fatalf("MissingRates = %v, %v; want none: the source has no PHP that day and never will", missing, err)
	}
	if tot, err := n.Store.Totals(month(t, n.Store)); err != nil || tot.Missing != 1 || tot.Own["PHP"] != (Sums{Expense: 100}) || tot.Guess.Unrated != 1 {
		t.Fatalf("Totals = %+v, %v; want the PHP entry left out, yet in its own currency's sums", tot, err)
	}
	before := asked.Load()
	n.UpdateRates(context.Background())
	if asked.Load() != before {
		t.Fatal("asked the source again for a day it has answered")
	}
}

// Marking the device seen reaches the sync tree once a day, and only then: every sync marks it.
func TestMarkSeenRereadsTreeOnlyOnChange(t *testing.T) {
	s := newNode(t, testKey()).Store
	before := s.gen.Load()
	for range 2 {
		if err := s.markSeen("2026-12-01"); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.gen.Load(); got != before+1 {
		t.Fatalf("gen moved by %d over two marks of one day; want 1", got-before)
	}
}

func TestSettingsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := s.Key(); k != nil {
		t.Fatal("fresh store must have no key")
	}
	want, err := s.SetFamily(strings.ToLower(testCode)) // as pasted: stored canonical
	if err != nil {
		t.Fatal(err)
	}
	id := mustDeviceID(t, s)
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Key()
	if err != nil || !reflect.DeepEqual(got, want) || mustDeviceID(t, s) != id {
		t.Fatalf("key or device id not persisted: %x %v %s/%s", got, err, mustDeviceID(t, s), id)
	}
	if code, _ := s.Family(); code != testCode {
		t.Fatalf("Family() = %q, want the canonical %q", code, testCode)
	}
}

func TestHasContent(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "j.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func(want bool, what string) {
		t.Helper()
		got, err := s.HasContent()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("HasContent() after %s = %v, want %v", what, got, want)
		}
	}
	check(false, "open")
	if err := s.SaveRates("2026-12-01", map[string]float64{"USD": 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.markSeen("2026-12-01"); err != nil {
		t.Fatal(err)
	}
	check(false, "rates and device cells")
	e := mustSave(t, s, expense("Продукты", 10000))
	check(true, "save")
	if err := s.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	check(true, "delete")

	named, err := Open(filepath.Join(t.TempDir(), "named.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer named.Close()
	if err := named.SetTitle("Ивановы"); err != nil {
		t.Fatal(err)
	}
	if has, err := named.HasContent(); err != nil || !has {
		t.Fatalf("HasContent() with only a name = %v, %v, want true", has, err)
	}
}

func TestCount(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveRates("2026-12-01", map[string]float64{"USD": 1}); err != nil {
		t.Fatal(err)
	}
	mustSave(t, s, expense("Продукты", 10000))
	gone := mustSave(t, s, expense("Кафе", 500))
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Count(); err != nil || n != 1 {
		t.Fatalf("Count() = %d, %v, want the one live entry", n, err)
	}
}

func TestWithPort(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.5": "192.168.1.5:47231", "ROMA-LAPTOP": "ROMA-LAPTOP:47231",
		"10.0.0.2:9000": "10.0.0.2:9000", "fe80::1": "[fe80::1]:47231",
	} {
		if got := WithPort(in); got != want {
			t.Errorf("WithPort(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAmount(t *testing.T) {
	for _, c := range []struct {
		f     Format
		ok    map[string]int64
		bad   []string
		print map[int64]string
	}{{
		f:     RU,
		ok:    map[string]int64{"1234": 123400, "1234,5": 123450, "1234.50": 123450, " 1 234,05 ": 123405, "1 000": 100000, "0,01": 1},
		bad:   []string{"", "0", "-5", "1,234.50", "1.234", "abc", "1e5", ",5", "9999999999999"},
		print: map[int64]string{1234567: "12 345,67", -1234567: "-12 345,67", 5: "0,05", -5: "-0,05"},
	}, {
		f:     EN,
		ok:    map[string]int64{"1234": 123400, "1234.5": 123450, "1,234.50": 123450, "12,345,678": 1234567800, " 1 234.05 ": 123405, "0.01": 1},
		bad:   []string{"", "0", "1,5", "12,34", "1234,567", ",123", "1,234,5", "1.234", "1,234.567", "abc"},
		print: map[int64]string{1234567: "12,345.67", -1234567: "-12,345.67", 5: "0.05", 123456789: "1,234,567.89"},
	}} {
		for in, want := range c.ok {
			got, err := c.f.Parse(in)
			if err != nil || got != want {
				t.Errorf("%+v Parse(%q) = %d, %v; want %d", c.f, in, got, err, want)
			}
			if back, _ := c.f.Parse(c.f.Amount(got)); back != got {
				t.Errorf("%+v round trip of %d via %q gave %d", c.f, got, c.f.Amount(got), back)
			}
		}
		for _, in := range c.bad {
			if _, err := c.f.Parse(in); err == nil {
				t.Errorf("%+v Parse(%q) must fail", c.f, in)
			}
		}
		for n, want := range c.print {
			if got := c.f.Amount(n); got != want {
				t.Errorf("%+v Amount(%d) = %q, want %q", c.f, n, got, want)
			}
		}
	}
}

// FuzzParse: whatever is typed, an accepted amount means what a person reads in it, and prints back the same.
// Run longer with: go test -fuzz=FuzzParse ./internal/ledger/
func FuzzParse(f *testing.F) {
	for _, s := range []string{"1234", "1234,5", "1 234,05", "0,01", "1,234.50", "12,345,678", "1.234", "1,5", "12,34", "-5", "1e5", ",5", "9999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, c := range []struct {
			f        Format
			readable func(string) string // the amount as Go reads a float
		}{
			{RU, func(s string) string { return strings.Replace(s, ",", ".", 1) }},
			{EN, func(s string) string { return strings.ReplaceAll(s, ",", "") }},
		} {
			n, err := c.f.Parse(s)
			if err != nil {
				continue
			}
			x, ferr := strconv.ParseFloat(c.readable(strings.Join(strings.Fields(s), "")), 64)
			if n <= 0 || ferr != nil || int64(math.Round(x*100)) != n {
				t.Fatalf("%+v Parse(%q) = %d, but it reads as %v (%v)", c.f, s, n, x, ferr)
			}
			if back, err := c.f.Parse(c.f.Amount(n)); err != nil || back != n {
				t.Fatalf("%+v %d prints as %q, which parses to %d, %v", c.f, n, c.f.Amount(n), back, err)
			}
		}
	})
}

// FuzzAmountRoundTrip: every amount the app can store prints in a form it reads back unchanged.
func FuzzAmountRoundTrip(f *testing.F) {
	for _, n := range []int64{1, 5, 99, 100, 101, 123456, 100000000, 99999999999999} {
		f.Add(n)
	}
	f.Fuzz(func(t *testing.T, n int64) {
		if n <= 0 || n >= 1e14 { // Parse takes at most 12 whole digits
			return
		}
		for _, f := range []Format{RU, EN} {
			if back, err := f.Parse(f.Amount(n)); err != nil || back != n {
				t.Fatalf("%+v %d prints as %q, which parses to %d, %v", f, n, f.Amount(n), back, err)
			}
		}
	})
}

// pathWithoutTSIndex returns the path of a closed database from before the cells_ts index.
func pathWithoutTSIndex(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`DROP INDEX IF EXISTS cells_ts`); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestCellsTSIndexOnUpgrade: opening an older database adds the index, and lastTS jumps to its end instead of scanning.
func TestCellsTSIndexOnUpgrade(t *testing.T) {
	s, err := Open(pathWithoutTSIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var id, parent, notused int
	var plan string
	if err := s.db.QueryRow(`EXPLAIN QUERY PLAN `+lastTSSQL).Scan(&id, &parent, &notused, &plan); err != nil {
		t.Fatal(err)
	}
	if want := "SEARCH cells USING COVERING INDEX cells_ts"; plan != want {
		t.Fatalf("plan of lastTS = %q, want %q", plan, want)
	}
}

// TestOpenWithoutRoomForIndex: an older database that cannot be written, as on a full disk, still opens and reads.
func TestOpenWithoutRoomForIndex(t *testing.T) {
	path := pathWithoutTSIndex(t)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var made bool
	if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = 'cells_ts')`).Scan(&made); err != nil {
		t.Fatal(err)
	}
	if made {
		t.Skip("file mode does not stop this user, as root")
	}
}

// BenchmarkNextTS measures the MAX(ts) lookup behind every write and merge.
func BenchmarkNextTS(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "test.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	const n = 50_000
	cells := make([]Cell, 0, n)
	past := time.Now().Add(-time.Hour).UnixMilli()
	for i := range n {
		cells = append(cells, Cell{
			Entity: fmt.Sprintf("e/%d", i/7),
			Field:  fmt.Sprintf("f%d", i%7),
			Value:  "v",
			TS:     past + int64(i/7), // one per entity, as a write stamps them
			Device: "peer",
		})
	}
	changed, err := s.Merge(cells)
	if err != nil {
		b.Fatal(err)
	}
	if changed != n {
		b.Fatalf("Merge changed %d cells, want %d", changed, n)
	}
	tx, err := s.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	for b.Loop() {
		if _, err := nextTS(tx); err != nil {
			b.Fatal(err)
		}
	}
}

// TestSyncWhileEditing: peers merge on server goroutines while people save; nothing may fail or get lost.
func TestSyncWhileEditing(t *testing.T) {
	a, b := newNode(t, testKey()), newNode(t, testKey())
	addrA, addrB := serve(t, a), serve(t, b)
	const n = 100
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	for _, side := range []struct {
		node *Node
		peer string
	}{{a, addrB}, {b, addrA}} {
		wg.Add(2)
		go func() { // the discovery loop
			defer wg.Done()
			for range n {
				if err := side.node.SyncWith(t.Context(), side.peer); err != nil {
					errs <- err
					return
				}
			}
		}()
		go func() { // a person adding entries meanwhile
			defer wg.Done()
			for i := range n {
				if _, err := side.node.Store.Save(expense("Продукты", int64(i+1))); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	mustSync(t, a, addrB)
	assertConverged(t, a, b)
	if got := len(month(t, a.Store)); got != 2*n {
		t.Fatalf("got %d entries, want %d", got, 2*n)
	}
}
