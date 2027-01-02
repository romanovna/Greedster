package ledger

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// TestHome: a device's families across restarts. A ledger left within LeaveDays comes back whole by its code and
// stays on disk until then; blank ledgers beside real ones do not pile up; device settings live apart from ledgers.
func TestHome(t *testing.T) {
	dir := t.TempDir()
	h, err := OpenHome(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Ledgers) != 1 || h.Opened() != h.Ledgers[0] {
		t.Fatalf("a new device has %d ledgers, want one blank for its first run", len(h.Ledgers))
	}
	ours, theirs := NewFamilyCode(), NewFamilyCode()
	a, _, err := h.Add(ours)
	if err != nil || a != h.Ledgers[0] {
		t.Fatalf("first Add = %v, %v: want the blank ledger", a, err)
	}
	b, key, err := h.Add(theirs)
	if err == nil {
		_, err = b.Save(Entry{Kind: Expense, Date: "2026-12-01", Category: "Еда", Amount: 100, Currency: "RUB"})
	}
	if err != nil || key == nil {
		t.Fatal(err, key)
	}
	if _, _, err := h.Add(ours); !errors.Is(err, ErrAlreadyIn) {
		t.Errorf("adding a family twice: %v, want ErrAlreadyIn", err)
	}
	err = errors.Join(h.SetOpened(b), h.Set("peers", "192.168.1.5\nROMA-LAPTOP"), h.Leave(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Ledgers) != 1 || h.Opened() != a {
		t.Errorf("after leaving, %d ledgers and %v open, want only the other one", len(h.Ledgers), h.Opened())
	}
	// A day short of LeaveDays: still on disk after a restart, and back whole.
	if err = b.Set("left", time.Now().AddDate(0, 0, 1-LeaveDays).Format(time.DateOnly)); err == nil {
		err = h.Close()
	}
	if err == nil {
		h, err = OpenHome(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { h.Close() }()
	if got := h.Peers(); len(got) != 2 || got[1] != "ROMA-LAPTOP" {
		t.Errorf("peers after restart: %q", got)
	}
	gone := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	if left := h.Left(); len(left) != 1 || left[0].Gone != gone {
		t.Errorf("left %+v, want the one ledger, gone on %s", left, gone)
	}
	back, _, err := h.Add(theirs)
	if err != nil {
		t.Fatal(err)
	}
	if left := h.Left(); len(left) != 0 {
		t.Errorf("left %+v after coming back, want none", left)
	}
	if es, err := back.Entries(); err != nil || len(es) != 1 {
		t.Errorf("came back with %d entries (%v), want the one left", len(es), err)
	}
	if h.Opened() != back {
		t.Error("the ledger open last is not opened after it came back")
	}
	if len(h.Ledgers) != 2 {
		t.Errorf("%d ledgers, want 2: a blank one was left over", len(h.Ledgers))
	}

	// Forgotten: off the disk at once, and its code with it, so adding it again starts it empty.
	if err := h.Forget(back); err == nil {
		t.Error("forgot a ledger the device is in")
	}
	if err := errors.Join(h.Leave(back), h.Forget(back)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(back.path)); !errors.Is(err, os.ErrNotExist) || len(h.Left()) != 0 {
		t.Errorf("forgotten ledger still there: %v, left %+v", err, h.Left())
	}
	again, _, err := h.Add(theirs)
	if err != nil {
		t.Fatal(err)
	}
	if es, err := again.Entries(); err != nil || len(es) != 0 {
		t.Errorf("a forgotten ledger came back with %d entries (%v)", len(es), err)
	}
}

// TestLostDatabaseKeepsBackups: a family whose database is gone keeps its folder and stays listed, start after start.
// The code typed next is that family's if the device had no other, and its backups are there to restore. Beside others
// nobody can tell, so it goes into another folder, and one of the others opens. A ledger truly blank still goes.
func TestLostDatabaseKeepsBackups(t *testing.T) {
	for how, lose := range map[string]func(db string) error{
		"moved aside": func(db string) error { return os.Rename(db, db+".broken") },
		"truncated":   func(db string) error { return os.Truncate(db, 0) },
	} {
		for _, codes := range [][]string{{testCode}, {testCode, otherCode}} {
			dir := t.TempDir()
			h := must(OpenHome(dir))
			for _, code := range codes {
				s, _, err := h.Add(code)
				if err != nil {
					t.Fatal(err)
				}
				mustSave(t, s, expense("Еда", 100))
			}
			lost := h.Ledgers[0].path
			err := errors.Join(h.Ledgers[0].Backup(), h.Close(), lose(lost))
			for range 2 {
				if err != nil {
					t.Fatal(err)
				}
				h = must(OpenHome(dir))
				if len(h.Ledgers) != len(codes) {
					t.Fatalf("%s: %d ledgers after a start, want all %d", how, len(h.Ledgers), len(codes))
				}
				err = h.Close()
			}
			h = must(OpenHome(dir))
			defer h.Close()
			var kept *Store
			for _, s := range h.Ledgers {
				if s.path == lost {
					kept = s
				}
			}
			if bs := must(kept.Backups(t.Context())); len(bs) != 1 || bs[0].Entries != 1 {
				t.Errorf("%s: backups %+v, want the one of one entry", how, bs)
			}
			if _, err := os.Stat(lost + ".broken"); how == "moved aside" && err != nil {
				t.Errorf("the database moved aside: %v", err)
			}

			if err := h.SetOpened(kept); err != nil {
				t.Fatal(err)
			}
			if only := len(codes) == 1; (h.Opened() == kept) != only {
				t.Errorf("%s, %d families: the lost one opens: %v", how, len(codes), !only)
			}
			for _, when := range []string{"lost", "restored"} { // its entries, back without a code, are no other family's either
				added, _, err := h.Add(NewFamilyCode())
				if err != nil || (added == kept) != (len(codes) == 1 && when == "lost") {
					t.Errorf("%s, %d families, %s: a new code went into the folder with the backups: %v (%v)", how, len(codes), when, added == kept, err)
				}
				if err := kept.Restore(must(kept.backupFiles())[0].Path); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	h := must(OpenHome(t.TempDir()))
	defer h.Close()
	if _, _, err := h.Add(testCode); err != nil {
		t.Fatal(err)
	}
	blank := must(h.create())
	for _, end := range []string{"-journal", "-wal", "-shm"} { // SQLite's own
		if err := os.WriteFile(blank.path+end, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.dropBlanks(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(blank.path)); !errors.Is(err, os.ErrNotExist) || len(h.Ledgers) != 1 {
		t.Errorf("a blank ledger beside another: %v, %d ledgers, want it gone", err, len(h.Ledgers))
	}
}

// TestAddTakesTheOnlyLedger: a ledger without a code, the device's only one, gets the code typed at the first start,
// though a backup of it is there already.
func TestAddTakesTheOnlyLedger(t *testing.T) {
	h := must(OpenHome(t.TempDir()))
	defer h.Close()
	s := h.Ledgers[0]
	mustSave(t, s, expense("Еда", 100))
	if err := s.Backup(); err != nil {
		t.Fatal(err)
	}
	if got, _, err := h.Add(testCode); err != nil || got != s {
		t.Errorf("Add = %v, %v, want the ledger already there", got, err)
	}
}

// TestComeBackWithoutCode: families left without a code, as those that lost their database, are each listed, come back
// whole by their ledger, and are closed by Close. One with a code comes back by it or by its ledger, once.
func TestComeBackWithoutCode(t *testing.T) {
	dir := t.TempDir()
	h := must(OpenHome(dir))
	defer func() { h.Close() }()
	coded, _, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, coded, expense("Еда", 100))
	for _, c := range []string{"Кафе", "Связь"} {
		mustSave(t, must(h.create()), expense(c, 100))
	}
	for _, s := range slices.Clone(h.Ledgers) {
		if err := h.Leave(s); err != nil {
			t.Fatal(err)
		}
	}
	if fs := h.Formers(); len(fs) != 1 || fs[0].store != coded {
		t.Errorf("formers %+v, want the one with a code", fs)
	}

	want := h.Left()
	for range 10 {
		if got := h.Left(); len(got) != 3 || !slices.Equal(got, want) {
			t.Fatalf("left %+v, then %+v, want all 3 in one order", want, got)
		}
	}
	h.Close()
	for _, l := range want {
		if _, err := l.Store.Get("left"); err == nil {
			t.Errorf("%s is still open after Close", l.Store.path)
		}
	}
	h = must(OpenHome(dir))

	var back []string
	for i, l := range h.Left() {
		if l.Store.path != want[i].Store.path {
			t.Errorf("the list has another order after a restart")
		}
		if err := h.ComeBack(l.Store); err != nil {
			t.Fatal(err)
		}
		if es := must(l.Store.Entries()); len(es) != 1 {
			t.Errorf("came back with %d entries, want 1", len(es))
		} else {
			back = append(back, es[0].Category)
		}
		if len(h.Left()) != 2-i || len(h.Ledgers) != 1+i || h.Ledgers[i] != l.Store { // the blank one went with the first
			t.Errorf("%d ledgers and %d left after %d came back", len(h.Ledgers), len(h.Left()), i+1)
		}
	}
	slices.Sort(back)
	if !slices.Equal(back, []string{"Еда", "Кафе", "Связь"}) {
		t.Errorf("came back: %q", back)
	}
	for _, s := range slices.Clone(h.Ledgers) {
		if err := h.ComeBack(s); err == nil {
			t.Error("a ledger the device is in came back")
		}
	}
	h.Close()
	h = must(OpenHome(dir))
	if len(h.Ledgers) != 3 || len(h.Left()) != 0 {
		t.Errorf("after a restart, %d ledgers and %d left, want all 3 back", len(h.Ledgers), len(h.Left()))
	}

	// Its code taken by another ledger meanwhile, a family left stays left: two under one code would never sync with each other.
	coded = h.Ledgers[slices.IndexFunc(h.Ledgers, func(s *Store) bool { return must(s.Family()) != "" })]
	if err := h.Leave(coded); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Ledgers[0].SetFamily(testCode); err != nil {
		t.Fatal(err)
	}
	if err := h.ComeBack(coded); !errors.Is(err, ErrAlreadyIn) || len(h.Left()) != 1 {
		t.Errorf("came back beside a ledger of its code: %v, want ErrAlreadyIn", err)
	}
	// Both left, each still listed; the code typed brings back one of them.
	if err := h.Leave(h.Ledgers[0]); err != nil || len(h.Left()) != 2 {
		t.Fatalf("left %+v (%v), want both of that code", h.Left(), err)
	}
	if s, key, err := h.Add(testCode); err != nil || key == nil || must(s.Family()) != testCode || len(h.Left()) != 1 {
		t.Errorf("the code typed brought back %v, %v", s, err)
	}
}

// TestApart: two families stay apart whatever both imported, and one family's ledgers are known by any entry that reached both.
func TestApart(t *testing.T) {
	h := must(OpenHome(t.TempDir()))
	defer h.Close()
	a, _, err := h.Add(testCode)
	b, _, berr := h.Add(otherCode)
	if err := errors.Join(err, berr); err != nil {
		t.Fatal(err)
	}
	want := func(when string, apart bool) {
		t.Helper()
		if ab := must(a.Apart(b)); ab != apart {
			t.Errorf("%s: apart %v, want %v", when, ab, apart)
		}
	}
	statement := []Entry{payment(bankID, 100)}
	must(a.Import(statement))
	want("the other has no entries", false)
	must(b.Import(statement))
	want("one statement in both", true)
	mustSave(t, a, expense("Кафе", 200))
	if err := b.Absorb(a); err != nil {
		t.Fatal(err)
	}
	mustSave(t, b, expense("Подарки", 300))
	want("entries of one in the other", false)
}

// TestAbsorb: a ledger takes in another one of its family from this device, but not as one more device: that would pass for
// one that has the entries too when this one leaves.
func TestAbsorb(t *testing.T) {
	h := must(OpenHome(t.TempDir()))
	defer h.Close()
	a, _, err := h.Add(testCode)
	b, _, berr := h.Add(otherCode)
	if err := errors.Join(err, berr, a.markSeen("2026-12-27"), b.markSeen("2026-12-28")); err != nil {
		t.Fatal(err)
	}
	mustSave(t, a, expense("Еда", 100))
	mustSave(t, b, expense("Кафе", 200))
	mama := []Cell{{"device/MAMA", "name", "Мама", 1, "x"}, {"device/MAMA", "seen", "2026-12-28", 1, "x"}}
	if _, err := b.Merge(mama); err != nil {
		t.Fatal(err)
	}
	if err := a.Absorb(b); err != nil {
		t.Fatal(err)
	}
	if es, ds := must(a.Entries()), must(a.Devices()); len(es) != 2 || len(ds) != 1 || ds[0].Name != "Мама" {
		t.Errorf("%d entries and the devices %+v, want both entries and Mama alone", len(es), ds)
	}

	// The other may go once nothing is alive in it alone.
	covers := func(when string, want bool) {
		t.Helper()
		if got := must(a.Covers(b)); got != want {
			t.Errorf("%s: covers %v, want %v", when, got, want)
		}
	}
	covers("all taken in", true)
	es := must(b.Entries())
	if err := a.Delete(es[0].ID); err != nil {
		t.Fatal(err)
	}
	covers("an entry deleted here", false)
	if err := b.Delete(es[0].ID); err != nil {
		t.Fatal(err)
	}
	covers("no entries", true)
	if err := os.Mkdir(b.backupDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	covers("no entries but files beside it", false)
}

// TestComeBackEmpty: a ledger with nothing in it may be left and come back too, and is not taken for the blank one it replaces.
func TestComeBackEmpty(t *testing.T) {
	h := must(OpenHome(t.TempDir()))
	defer h.Close()
	s := h.Ledgers[0]
	if err := errors.Join(h.Leave(s), h.ComeBack(s)); err != nil || len(h.Ledgers) != 1 || h.Ledgers[0] != s {
		t.Errorf("%d ledgers (%v), want only the one that came back", len(h.Ledgers), err)
	}
}

// files is what a folder holds: every name under it with its mode, size and, if it can be read, content.
func files(t *testing.T, folder string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, de os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := de.Info()
		if err == nil && de.IsDir() {
			m[path] = fi.Mode().String()
		} else if err == nil {
			raw, _ := os.ReadFile(path)
			m[path] = fmt.Sprint(fi.Mode(), fi.Size(), " ", string(raw))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// unreadable takes the value of key away from the meta table in db, as a damaged sector may: SQLite finds the row, not what it says.
func unreadable(db, key string) error {
	raw, err := os.ReadFile(db)
	row := regexp.MustCompile(fmt.Sprintf(`\x%02x[\x0d-\x7f]%s`, 13+2*len(key), key)) // the types of key and value, then key
	if err == nil && !row.Match(raw) {
		err = errors.New("no such row: " + key)
	}
	if err != nil {
		return err
	}
	return os.WriteFile(db, row.ReplaceAllFunc(raw, func(b []byte) []byte { return append([]byte{b[0], 0}, b[2:]...) }), 0o600)
}

// TestDamagedFamilyLeavesTheRest: a family whose database does not open is told of, and the others open. Its folder
// stays as it is, start after start, even if it was left long ago. Its file whole again, it is back on screen.
func TestDamagedFamilyLeavesTheRest(t *testing.T) {
	for how, c := range map[string]struct {
		damage func(db string) error
		says   func(error) bool
	}{
		"garbage": {func(db string) error {
			return os.WriteFile(db, []byte("not a database, whatever its name says"), 0o600)
		}, Damaged},
		"truncated":     {func(db string) error { return os.Truncate(db, 3*4096) }, Damaged},
		"no permission": {func(db string) error { return os.Chmod(db, 0) }, NoAccess},
		"no left day":   {func(db string) error { return unreadable(db, "left") }, nil},
		"no device_id, from before cells_ts": {func(db string) error {
			d, err := sql.Open("sqlite3", db)
			if err == nil {
				_, err = d.Exec(`DROP INDEX cells_ts`)
				err = errors.Join(err, d.Close(), unreadable(db, "device_id"))
			}
			return err
		}, nil},
	} {
		for _, left := range []string{"", time.Now().AddDate(0, 0, -2*LeaveDays).Format(time.DateOnly)} {
			t.Run(how+" left "+left, func(t *testing.T) {
				dir := t.TempDir()
				h := must(OpenHome(dir))
				lost, _, err := h.Add(testCode)
				if err != nil {
					t.Fatal(err)
				}
				whole, _, err := h.Add(otherCode)
				if err != nil {
					t.Fatal(err)
				}
				mustSave(t, lost, expense("Еда", 100))
				mustSave(t, whole, expense("Кафе", 200))
				db, folder := lost.path, filepath.Dir(lost.path)
				if err := errors.Join(lost.Backup(), h.SetOpened(lost), lost.Set("left", left), lost.Set("gone", left), h.Set("heard", left), h.Close()); err != nil {
					t.Fatal(err)
				}
				good, err := os.ReadFile(db)
				if err := errors.Join(err, c.damage(db)); err != nil {
					t.Fatal(err)
				}
				if _, err := os.ReadFile(db); how == "no permission" && err == nil {
					t.Skip("the system lets this user read any file")
				}

				want := files(t, folder)
				for range 2 {
					if h, err = OpenHome(dir); err != nil {
						t.Fatal(err)
					}
					if len(h.Ledgers) != 1 || h.Opened() != h.Ledgers[0] || len(h.Left()) != 0 || len(h.Formers()) != 0 {
						t.Fatalf("%d ledgers, left %+v, want the whole one alone", len(h.Ledgers), h.Left())
					}
					if es, err := h.Opened().Entries(); err != nil || len(es) != 1 || es[0].Category != "Кафе" {
						t.Errorf("the whole family has %+v (%v)", es, err)
					}
					if len(h.Failed) != 1 || c.says != nil && !c.says(h.Failed[0].Err) {
						t.Errorf("failed %v, want the one, for its reason", h.Failed)
					}
					// Nothing holds a file in it: Windows would not move the folder then.
					if err := errors.Join(os.Rename(folder, folder+"-"), os.Rename(folder+"-", folder)); err != nil {
						t.Error(err)
					}
					if err := h.Close(); err != nil {
						t.Fatal(err)
					}
					if got := files(t, folder); !maps.Equal(got, want) {
						t.Fatalf("the damaged folder changed: %d files, had %d", len(got), len(want))
					}
				}

				if err := errors.Join(os.Chmod(db, 0o600), os.WriteFile(db, good, 0o600)); err != nil {
					t.Fatal(err)
				}
				h = must(OpenHome(dir))
				defer h.Close()
				if left != "" { // whole again, it goes: its days were over long ago
					if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) || len(h.Failed) != 0 {
						t.Errorf("left long ago and mended: %v, failed %v", err, h.Failed)
					}
					return
				}
				if es, err := h.Opened().Entries(); err != nil || len(h.Ledgers) != 2 || len(h.Failed) != 0 || len(es) != 1 || es[0].Category != "Еда" {
					t.Errorf("mended: %d ledgers, failed %v, on screen %+v (%v)", len(h.Ledgers), h.Failed, es, err)
				}
			})
		}
	}
}

// TestLeaveDaysByTheSourceClock: the days of a ledger left run by the rate source's clock from the first time it is heard
// after leaving. Whatever this device's clock says, it stays with its backups until they are over.
func TestLeaveDaysByTheSourceClock(t *testing.T) {
	dir := t.TempDir()
	h := must(OpenHome(dir))
	s, _, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, s, expense("Еда", 100))
	folder := filepath.Dir(s.path)
	if err := errors.Join(s.Backup(), h.Leave(s), s.Set("left", "2001-01-01")); err != nil { // the battery of its clock is dead
		t.Fatal(err)
	}
	for _, c := range []struct {
		today, gone string // "" gone: deleted at the next start
		back        bool   // it came back and was left again before today
	}{
		{"", "2001-01-31", false}, // the source not heard yet
		{"2027-01-10", "2027-02-09", false},
		{"2027-02-08", "2027-02-09", false},
		{"2027-02-09", "2027-02-09", true}, // over, and not deleted under the app that runs
		{"2027-02-10", "2027-03-12", false},
		{"2027-03-12", "", false},
	} {
		if c.today != "" {
			if err := h.CountLeft(c.today); err != nil {
				t.Fatal(err)
			}
		}
		if c.back {
			if l := h.Left(); len(l) != 1 || l[0].Gone != c.gone {
				t.Fatalf("on %s left %+v, want it until %s", c.today, l, c.gone)
			}
			s := h.Left()[0].Store
			if err := h.ComeBack(s); err != nil || must(s.Get("gone")) != "" {
				t.Fatalf("came back: %v, and its day is still %q", err, must(s.Get("gone")))
			}
			if err := errors.Join(s.Set("gone", c.gone), h.Leave(s)); err != nil { // as if an older version had come back
				t.Fatal(err)
			}
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
		h = must(OpenHome(dir))
		_, err := os.Stat(folder)
		if c.gone == "" {
			if !errors.Is(err, os.ErrNotExist) || len(h.Left()) != 0 {
				t.Errorf("on %s its days are over, and it is still there: %v", c.today, err)
			}
			continue
		}
		if err != nil || len(h.Left()) != 1 || !c.back && h.Left()[0].Gone != c.gone {
			t.Fatalf("after a start on %q left %+v (%v), want it until %s", c.today, h.Left(), err, c.gone)
		}
		if es, err := h.Left()[0].Store.Entries(); err != nil || len(es) != 1 {
			t.Fatalf("it has %+v (%v)", es, err)
		}
	}
	h.Close()
}

// TestWatchDayWaitsForTheSource: the days of a ledger left start with an answer that came after leaving. The clock kept
// from an earlier one stands still while the device sleeps, and would start them in the past.
func TestWatchDayWaitsForTheSource(t *testing.T) {
	noteClock(http.Header{"Date": {"Tue, 15 Dec 2026 12:00:00 GMT"}})
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			panic(http.ErrAbortHandler) // no answer
		}
		w.Header().Set("Date", "Sat, 02 Jan 2027 12:00:00 GMT")
	}))
	defer srv.Close()
	defer func(u string) { ratesURL = u }(ratesURL)
	ratesURL = srv.URL + "/%s"
	ctx, cancel := context.WithCancel(t.Context())
	var heard []string
	once, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	WatchDay(once, nil, func(today string) { heard = append(heard, today) })
	if len(heard) != 0 {
		t.Fatalf("with the source silent the day is %v", heard)
	}
	up.Store(true)
	WatchDay(ctx, nil, func(today string) { heard = append(heard, today); cancel() })
	if len(heard) != 1 || heard[0] < "2027-01-02" || heard[0] > "2027-01-03" { // by time zone
		t.Errorf("the day is %v, want the source's", heard)
	}
}

// TestLeftNotDeleted: a ledger left whose files, or the emptied folder, cannot be deleted keeps no other from opening.
func TestLeftNotDeleted(t *testing.T) {
	for _, stuck := range []string{"backups", "folder"} {
		t.Run(stuck, func(t *testing.T) {
			dir := t.TempDir()
			h := must(OpenHome(dir))
			s, _, err := h.Add(testCode)
			if err != nil {
				t.Fatal(err)
			}
			mustSave(t, s, expense("Еда", 100))
			stays, _, err := h.Add(otherCode)
			if err != nil {
				t.Fatal(err)
			}
			mustSave(t, stays, expense("Кафе", 200))
			held := map[string]string{"backups": s.backupDir(), "folder": filepath.Join(dir, "ledgers")}[stuck] // nothing in it can be deleted
			if err := errors.Join(s.Backup(), h.Leave(s), h.CountLeft("2027-01-01"), h.CountLeft("2027-02-01"), h.Close(), os.Chmod(held, 0o500)); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.Chmod(held, 0o700) }() // or the temporary folder stays
			for start := range 3 {
				if start == 2 {
					_ = os.Chmod(held, 0o700) // on Windows it is deleted by now
				}
				h, err = OpenHome(dir)
				if err != nil {
					t.Fatalf("start %d: %v", start, err)
				}
				if es, err := h.Opened().Entries(); err != nil || len(es) != 1 || es[0].Category != "Кафе" || len(h.Ledgers) != 1 {
					t.Errorf("start %d: %d families, the one open has %+v (%v)", start, len(h.Ledgers), es, err)
				}
				h.Close()
			}
			if _, err := os.Stat(filepath.Dir(s.path)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the family left is still on the device: %v", err)
			}
		})
	}
}

// TestDamagedSettings: device.db holds no entries, so without a whole one the families open all the same, on new settings.
// After a damaged one the app asks for the phone's owner, as nobody knows whether it did before.
func TestDamagedSettings(t *testing.T) {
	for how, c := range map[string]struct {
		damage      func(path string) error
		lost, aside bool
	}{
		"garbage": {func(path string) error { return os.WriteFile(path, []byte("garbage"), 0o600) }, true, true},
		"zeros":   {func(path string) error { return os.WriteFile(path, make([]byte, 4096), 0o600) }, true, true},
		"a page": {func(path string) error {
			raw, err := os.ReadFile(path)
			if err == nil {
				copy(raw[4096:], bytes.Repeat([]byte{0xAB}, 4096))
				err = os.WriteFile(path, raw, 0o600)
			}
			return err
		}, true, true},
		"empty":     {func(path string) error { return os.Truncate(path, 0) }, true, false},
		"cut short": {func(path string) error { return os.Rename(path, path+damagedEnd) }, true, true}, // right after it was set aside
		"none":      {os.Remove, false, false},                                                         // as where a person puts the ledgers in by hand
	} {
		t.Run(how, func(t *testing.T) {
			dir := t.TempDir()
			h := must(OpenHome(dir))
			s, _, err := h.Add(testCode)
			if err != nil {
				t.Fatal(err)
			}
			mustSave(t, s, expense("Еда", 100))
			if err := errors.Join(h.Set("lang", "en"), h.Close()); err != nil {
				t.Fatal(err)
			}
			if h = must(OpenHome(dir)); h.SettingsLost || must(h.Get("lang")) != "en" {
				t.Fatalf("whole settings: lost %v, language %q", h.SettingsLost, must(h.Get("lang")))
			}
			settings := filepath.Join(dir, "device.db")
			if err := errors.Join(h.Close(), c.damage(settings)); err != nil {
				t.Fatal(err)
			}
			lock := map[bool]string{true: "on"}[c.lost]
			for start, lost := range []bool{c.lost, false} {
				h, err := OpenHome(dir)
				if err != nil {
					t.Fatal(err)
				}
				es, err := h.Opened().Entries()
				if err != nil || len(h.Ledgers) != 1 || len(h.Failed) != 0 || len(es) != 1 || must(h.Opened().Family()) != testCode {
					t.Errorf("start %d: %d ledgers, failed %v, entries %+v (%v)", start, len(h.Ledgers), h.Failed, es, err)
				}
				if h.SettingsLost != lost || must(h.Get("lang")) != "" || must(h.Get("lock")) != lock {
					t.Errorf("start %d: lost %v, language %q, lock %q", start, h.SettingsLost, must(h.Get("lang")), must(h.Get("lock")))
				}
				if err := h.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(settings + ".damaged"); (err == nil) != c.aside {
				t.Errorf("the damaged settings set aside: %v, want %v", err, c.aside)
			}
		})
	}
	if h := must(OpenHome(t.TempDir())); h.SettingsLost || must(h.Get("lock")) != "" {
		t.Error("a new device takes its first start for lost settings")
	} else {
		h.Close()
	}
}

// TestDamagedOnlyFamily: with no other family open to fall back to, a start opens none and says why. A blank family in its
// place, or one the device left, would read as everything lost.
func TestDamagedOnlyFamily(t *testing.T) {
	for _, leftOne := range []bool{false, true} {
		dir := t.TempDir()
		h := must(OpenHome(dir))
		lost, _, err := h.Add(testCode)
		if err != nil {
			t.Fatal(err)
		}
		folders := []string{filepath.Base(filepath.Dir(lost.path))}
		if leftOne {
			other, _, err := h.Add(otherCode)
			if err == nil {
				err = h.Leave(other)
			}
			if err != nil {
				t.Fatal(err)
			}
			folders = append(folders, filepath.Base(filepath.Dir(other.path)))
			must(h.create()) // as Leave makes when nothing else is open
		}
		good, err := os.ReadFile(lost.path)
		if err := errors.Join(err, h.Close(), os.WriteFile(lost.path, []byte("garbage"), 0o600)); err != nil {
			t.Fatal(err)
		}
		slices.Sort(folders)
		for range 2 {
			h, err := OpenHome(dir)
			if err != nil || len(h.Ledgers) != 0 || len(h.Failed) != 1 || !Damaged(h.Failed[0].Err) {
				t.Fatalf("left another: %v: opened %+v (%v), want no ledger and the reason", leftOne, h, err)
			}
			h.Close()
			var got []string
			for _, de := range must(os.ReadDir(filepath.Join(dir, "ledgers"))) {
				got = append(got, de.Name())
			}
			if !slices.Equal(got, folders) {
				t.Errorf("left another: %v: folders %q, want %q", leftOne, got, folders)
			}
		}
		if err := os.WriteFile(lost.path, good, 0o600); err != nil {
			t.Fatal(err)
		}
		h = must(OpenHome(dir))
		if len(h.Ledgers) != 1 || must(h.Opened().Family()) != testCode {
			t.Errorf("mended: %d ledgers", len(h.Ledgers))
		}
		h.Close()
	}
}

// TestAddBesideDamaged: a family added again by its code gets a folder of its own, not the only open ledger, which has
// no code to tell whose it is.
func TestAddBesideDamaged(t *testing.T) {
	dir := t.TempDir()
	h := must(OpenHome(dir))
	lost, _, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	other := must(h.create())
	mustSave(t, other, expense("Кафе", 200))
	if err := errors.Join(other.Backup(), h.Close(), os.WriteFile(lost.path, []byte("garbage"), 0o600)); err != nil {
		t.Fatal(err)
	}
	want := files(t, filepath.Dir(lost.path))
	h = must(OpenHome(dir))
	defer h.Close()
	again, _, err := h.Add(testCode)
	if err != nil || again.path == other.path || again.path == lost.path || len(h.Ledgers) != 2 {
		t.Errorf("Add = %+v, %v, want a new folder", again, err)
	}
	if got := files(t, filepath.Dir(lost.path)); !maps.Equal(got, want) {
		t.Error("the damaged folder changed")
	}
}
