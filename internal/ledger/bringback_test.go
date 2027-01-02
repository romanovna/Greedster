package ledger

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
)

// damaged starts a device in two families whose first has the entry "Еда" in yesterday's backup, "Кафе" added after it and
// a damaged database since, and returns that one as a start finds it.
func damaged(t *testing.T) (dir string, h *Home, f *FailedLedger) {
	t.Helper()
	dir = t.TempDir()
	h = must(OpenHome(dir))
	lost, _, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	whole, _, err := h.Add(otherCode)
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, whole, expense("Аптека", 300))
	mustSave(t, lost, expense("Еда", 100))
	if err := errors.Join(lost.SetTitle("Ивановы"), lost.backup(time.Now().AddDate(0, 0, -1))); err != nil {
		t.Fatal(err)
	}
	mustSave(t, lost, expense("Кафе", 200))
	if err := errors.Join(h.Close(), os.WriteFile(lost.path, []byte("garbage"), 0o600)); err != nil {
		t.Fatal(err)
	}
	h, f = reopen(t, dir)
	return dir, h, f
}

// reopen is a start of the device, with the one ledger that did not open, if any.
func reopen(t *testing.T, dir string) (*Home, *FailedLedger) {
	t.Helper()
	h := must(OpenHome(dir))
	t.Cleanup(func() { h.Close() })
	if len(h.Failed) == 0 {
		return h, nil
	}
	return h, h.Failed[0]
}

// ready has f's newest backup written beside its database.
func ready(t *testing.T, f *FailedLedger) {
	t.Helper()
	b, _, ok := f.LastBackup(t.Context())
	if !ok {
		t.Fatal("no backup to come back from")
	}
	if err := f.Ready(b.Path); err != nil {
		t.Fatal(err)
	}
}

func categories(t *testing.T, s *Store) (cs []string) {
	t.Helper()
	for _, e := range must(s.Entries()) {
		cs = append(cs, e.Category)
	}
	slices.Sort(cs)
	return cs
}

// TestBringBack: a damaged family comes back from its newest whole backup, without a code, and stays back after a restart.
// The damaged file is set aside whole, the backup stays, and the other family is as it was.
func TestBringBack(t *testing.T) {
	dir, h, f := damaged(t)
	backups := filepath.Join(f.folder, "backups")
	yesterday := filepath.Join(backups, time.Now().AddDate(0, 0, -1).Format(dailyName)+".db")
	older := filepath.Join(backups, time.Now().AddDate(0, 0, -3).Format(dailyName)+".db")
	today := filepath.Join(backups, time.Now().Format(dailyName)+".db")
	empty := filepath.Join(backups, time.Now().Format(undoName)+".db") // of a ledger that had lost its database
	raw := must(os.ReadFile(yesterday))
	s := must(Open(empty))
	if err := errors.Join(s.Close(), os.WriteFile(older, raw, 0o600), os.WriteFile(today, raw[:len(raw)/2], 0o600)); err != nil {
		t.Fatal(err)
	}

	b, title, ok := f.LastBackup(t.Context())
	if !ok || b.Path != yesterday || title != "Ивановы" || b.Entries != 1 {
		t.Fatalf("LastBackup = %+v, %q, %v, want yesterday's of one entry", b, title, ok)
	}
	had := files(t, backups)
	ready(t, f)
	s, err := h.BringBack(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := categories(t, s); !slices.Equal(got, []string{"Еда"}) || must(s.Family()) != "" || must(s.Title()) != "Ивановы" {
		t.Errorf("back with %q, code %q, title %q", got, must(s.Family()), must(s.Title()))
	}
	if len(h.Failed) != 0 || len(h.Ledgers) != 2 || h.Ledgers[1] != s {
		t.Errorf("failed %v, %d ledgers", h.Failed, len(h.Ledgers))
	}
	if got := files(t, backups); !maps.Equal(got, had) {
		t.Error("the backups changed")
	}
	set := must(filepath.Glob(filepath.Join(f.folder, "damaged-*")))
	if len(set) != 1 || string(must(os.ReadFile(set[0]))) != "garbage" {
		t.Errorf("set aside %q, want the damaged file as it was", set)
	}
	if _, err := os.Stat(filepath.Join(f.folder, readyName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a backup is left beside the database: %v", err)
	}

	mustSave(t, s, expense("Такси", 400))
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h, f = reopen(t, dir)
	if f != nil || len(h.Ledgers) != 2 {
		t.Fatalf("after a restart failed %v, %d ledgers", f, len(h.Ledgers))
	}
	for _, s := range h.Ledgers {
		want := []string{"Еда", "Такси"}
		if must(s.Family()) == otherCode {
			want = []string{"Аптека"}
		}
		if got := categories(t, s); !slices.Equal(got, want) {
			t.Errorf("after a restart a family has %q, want %q", got, want)
		}
	}
}

// TestBringBackOfLeft: a backup that holds the day the device left the ledger does not take it away again.
func TestBringBackOfLeft(t *testing.T) {
	dir, h, f := damaged(t)
	b, _, _ := f.LastBackup(t.Context())
	db := must(sql.Open("sqlite3", b.Path))
	_, err := db.Exec(`INSERT INTO meta VALUES ('left', '2026-01-01')`)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	ready(t, f)
	if _, err := h.BringBack(f); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if h, f := reopen(t, dir); f != nil || len(h.Ledgers) != 2 || len(h.Left()) != 0 {
		t.Errorf("after a restart failed %v, %d ledgers, left %v", f, len(h.Ledgers), h.Left())
	}
}

// TestLastBackupOnlyOfDamaged: a database that did not open for any other reason may be whole, so no backup is offered for it.
func TestLastBackupOnlyOfDamaged(t *testing.T) {
	_, _, f := damaged(t)
	for _, err := range []error{os.ErrPermission, errors.New("database is locked"), errors.New("database or disk is full")} {
		if b, _, ok := (&FailedLedger{err, f.folder}).LastBackup(t.Context()); ok {
			t.Errorf("%v: offers %+v", err, b)
		}
	}
	if err := os.RemoveAll(filepath.Join(f.folder, "backups")); err != nil {
		t.Fatal(err)
	}
	if b, _, ok := f.LastBackup(t.Context()); ok {
		t.Errorf("without backups offers %+v", b)
	}
}

// TestLastBackupNewestState: the backup taken is the one with the family's newest state. The name of one made while the clock
// ran ahead says nothing: not before that day comes, not on it, when no other backup of the day can be made, and not after.
func TestLastBackupNewestState(t *testing.T) {
	for _, days := range []int{150, 0, -1} { // from today to the day in that name
		t.Run(fmt.Sprint("ahead backup of day ", days), func(t *testing.T) {
			_, h, f := damaged(t)
			ahead := filepath.Join(f.folder, "backups", time.Now().AddDate(0, 0, days).Format(dailyName)+".db")
			later := filepath.Join(f.folder, "backups", time.Now().AddDate(0, 0, -2).Format(dailyName)+".db")
			b, _, _ := f.LastBackup(t.Context())
			raw := must(os.ReadFile(b.Path))
			for _, more := range []struct {
				of  string
				add func(s *Store) error
			}{
				{"a typed entry", func(s *Store) error { _, err := s.Save(expense("Кафе", 200)); return err }},
				{"an import, which does not raise the newest timestamp", func(s *Store) error {
					e := expense("Такси", 400)
					e.ID = "BANKAAAAAAAAAAAAAAAAAAAAAA"
					_, err := s.Import([]Entry{e})
					return err
				}},
				{"a rename, which adds no cell either", func(s *Store) error {
					e := expense("Дом", 500)
					e.ID = "BANKBBBBBBBBBBBBBBBBBBBBBB"
					if _, err := s.Import([]Entry{e}); err != nil {
						return err
					}
					if err := os.WriteFile(ahead, must(os.ReadFile(s.path)), 0o600); err != nil {
						return err
					}
					_, err := s.RenameCategory(Expense, "Дом", "Дача")
					return err
				}},
				{"a new database in place of a lost one, with less in it", func(s *Store) error {
					_, err := s.db.Exec(`DELETE FROM cells`)
					_, serr := s.Save(expense("Кафе", 200))
					_, terr := s.db.Exec(`UPDATE cells SET ts = ts + 1000`) // a while after
					return errors.Join(err, serr, terr)
				}},
			} {
				if err := errors.Join(os.RemoveAll(b.Path), os.WriteFile(ahead, raw, 0o600), os.WriteFile(later, raw, 0o600)); err != nil {
					t.Fatal(err)
				}
				s := must(Open(later))
				if err := errors.Join(more.add(s), s.Close()); err != nil {
					t.Fatal(err)
				}
				if got, _, ok := f.LastBackup(t.Context()); !ok || got.Path != later {
					t.Errorf("%s: takes %s, want the later state in %s", more.of, filepath.Base(got.Path), filepath.Base(later))
				}
			}

			// The later one is damaged: the one ahead is the newest whole one left. Back from it, the family's next backup is newer.
			if err := os.Truncate(later, int64(len(raw)/2)); err != nil {
				t.Fatal(err)
			}
			if got, _, ok := f.LastBackup(t.Context()); !ok || got.Path != ahead {
				t.Fatalf("takes %+v, want the whole one", got)
			}
			ready(t, f)
			s, err := h.BringBack(f)
			if err != nil {
				t.Fatal(err)
			}
			mustSave(t, s, expense("Аптека", 500))
			if err := s.backup(time.Now().AddDate(0, 0, -3)); err != nil {
				t.Fatal(err)
			}
			f = &FailedLedger{sqlite3.ErrCorrupt, f.folder}
			if got, _, ok := f.LastBackup(t.Context()); !ok || got.Taken.Format(time.DateOnly) != time.Now().AddDate(0, 0, -3).Format(time.DateOnly) {
				t.Errorf("after it was brought back takes %+v, want the backup made since", got)
			}
		})
	}
}

// inside starts a device in one family of 1500 entries, has prepare do what it needs to its ledger, and ends the app. It
// returns the database whole and the size of its pages.
func inside(t *testing.T, prepare func(h *Home, s *Store) error) (dir, db string, raw []byte, page int) {
	t.Helper()
	dir = t.TempDir()
	h := must(OpenHome(dir))
	s, _, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	var es []Entry
	for n := range 1500 {
		e := expense(fmt.Sprint("Категория ", n%7), int64(100+n))
		e.ID = "BANK" + idEncoding.EncodeToString(fmt.Appendf(nil, "%016d", n))
		es = append(es, e)
	}
	must(s.Import(es))
	if err := errors.Join(prepare(h, s), h.Close()); err != nil {
		t.Fatal(err)
	}
	raw = must(os.ReadFile(s.path))
	return dir, s.path, raw, int(raw[16])<<8 | int(raw[17])
}

// spoil writes junk over page n of the database raw, counted from 0, and puts it at db.
func spoil(t *testing.T, db string, raw []byte, page, n int) {
	t.Helper()
	raw = slices.Clone(raw)
	copy(raw[n*page:], bytes.Repeat([]byte{0xAB}, page))
	if err := os.WriteFile(db, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDamagedInside: a database that opens with a page damaged, wherever it is, counts as damaged if a whole backup with
// entries can take its place. Without one it opens as it is: some of its entries may still be readable.
func TestDamagedInside(t *testing.T) {
	index := 0
	dir, db, raw, page := inside(t, func(_ *Home, s *Store) error {
		return errors.Join(s.Backup(), s.db.QueryRow(`SELECT rootpage FROM sqlite_schema WHERE name = 'cells_ts'`).Scan(&index))
	})
	backups := filepath.Join(filepath.Dir(db), "backups")
	backup := must(filepath.Glob(filepath.Join(backups, "*.db")))[0]
	good := must(os.ReadFile(backup))
	pages := len(raw) / page
	places := []int{index - 1} // the entries are read without it
	for i := range 19 {
		places = append(places, 2+i*(pages-3)/19)
	}
	readable := 0
	for _, n := range places {
		spoil(t, db, raw, page, n)
		if err := os.WriteFile(backup, good[:len(good)/2], 0o600); err != nil {
			t.Fatal(err)
		}
		h, f := reopen(t, dir)
		if f != nil || len(h.Ledgers) != 1 || must(h.Ledgers[0].Family()) != testCode {
			t.Fatalf("page %d, no whole backup: failed %v, %d ledgers, want it open", n, f, len(h.Ledgers))
		}
		if es, err := h.Ledgers[0].Entries(); err == nil && len(es) > 0 {
			readable++
		}
		if err := errors.Join(h.Close(), os.WriteFile(backup, good, 0o600)); err != nil {
			t.Fatal(err)
		}

		h, f = reopen(t, dir)
		if f == nil || !Damaged(f.Err) || len(h.Ledgers) != 0 {
			t.Fatalf("page %d: failed %+v, %d ledgers, want it damaged", n, f, len(h.Ledgers))
		}
		ready(t, f)
		s, err := h.BringBack(f)
		if err != nil {
			t.Fatal(err)
		}
		if es, err := s.Entries(); err != nil || len(es) != 1500 {
			t.Errorf("page %d: back with %d entries (%v)", n, len(es), err)
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
		if h, f = reopen(t, dir); f != nil || len(h.Ledgers) != 1 {
			t.Errorf("page %d: after a restart failed %v, %d ledgers", n, f, len(h.Ledgers))
		}
		h.Close()
		for _, set := range must(filepath.Glob(filepath.Join(filepath.Dir(db), "damaged-*"))) {
			if err := os.Remove(set); err != nil { // the next one goes aside within the same second
				t.Fatal(err)
			}
		}
	}
	if readable == 0 {
		t.Error("no damage left entries to read, so opening without a backup proves nothing")
	}
}

// TestDamagedDigit: one digit changed in the file leaves its pages in order, so the sum would be wrong in silence, and no
// sync would mend it. A start finds it, in the entry and in an index alike, and the family comes back with the right sum.
// Until then no daily backup carries it on, unless there is no older one. A backup with such a digit is not whole either.
func TestDamagedDigit(t *testing.T) {
	yesterday := time.Now().AddDate(0, 0, -1)
	dir, db, raw, _ := inside(t, func(_ *Home, s *Store) error { return s.backup(yesterday) })
	backups := filepath.Join(filepath.Dir(db), "backups")
	old := filepath.Join(backups, yesterday.Format(dailyName)+".db")
	good := must(os.ReadFile(old))
	sum := func(s *Store) (sum int64) {
		for _, e := range must(s.Entries()) {
			sum += e.Amount
		}
		return sum
	}
	put := func(path string, raw []byte, at int) {
		t.Helper()
		raw = slices.Clone(raw)
		if at >= 0 {
			raw[at] = '9'
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	places := 0
	for at := 0; ; at++ {
		next := bytes.Index(raw[at:], []byte("1599")) // the sum of the last entry
		if next < 0 {
			break
		}
		at += next
		places++
		put(db, raw, at)
		s := must(Open(db))
		for what, err := range map[string]error{"a daily backup": s.Backup(), "a restore": s.Restore(old)} {
			if !errors.Is(err, ErrRestart) || !Damaged(err) {
				t.Errorf("byte %d: %s says %v, want it to ask for a start", at, what, err)
			}
		}
		s.Close()
		if n := len(must(filepath.Glob(filepath.Join(backups, "*")))); n != 1 {
			t.Errorf("byte %d: %d backups, want only the old one", at, n)
		}

		h, f := reopen(t, dir)
		if f == nil || !Damaged(f.Err) {
			t.Fatalf("byte %d: failed %+v, want it damaged", at, f)
		}
		ready(t, f)
		s, err := h.BringBack(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := sum(s); got != 1500*(100+1599)/2 || must(s.Family()) != testCode {
			t.Errorf("byte %d: back with %d in all, code %q", at, got, must(s.Family()))
		}
		h.Close()
		for _, set := range must(filepath.Glob(filepath.Join(filepath.Dir(db), "damaged-*"))) {
			if err := os.Remove(set); err != nil { // the next one goes aside within the same second
				t.Fatal(err)
			}
		}
	}
	if places < 2 {
		t.Errorf("the sum is at %d places, want it in the entry and in an index", places)
	}

	put(db, raw, -1)
	s := must(Open(db))
	put(old, good, bytes.Index(good, []byte("1599")))
	if err := s.Restore(old); !errors.Is(err, ErrBadBackup) {
		t.Errorf("a restore from a backup with a changed digit says %v", err)
	}
	s.Close()
	put(db, raw, bytes.Index(raw, []byte("1599")))
	s = must(Open(db))
	defer s.Close()
	if err := s.Backup(); err != nil {
		t.Fatalf("no whole backup, and a daily one says %v", err)
	}
	if bs := must(s.Backups(t.Context())); len(bs) != 1 || bs[0].Entries != 1500 {
		t.Errorf("backups %+v, want one with all entries: with the changed digit it is better than none", bs)
	}
}

// TestDamagedKeepsCode: a family back from a backup keeps its code if the damaged database still gives a whole one: not with a
// letter of it changed, not if another ledger here has taken it since, as no two may share one, and not of a family the
// device left, which takes the phone's owner to come back to.
func TestDamagedKeepsCode(t *testing.T) {
	sealing(t)
	for name, c := range map[string]struct {
		set  string // what else happens to meta before the damage
		add  bool   // the family is added anew before it is brought back
		cut  bool   // the app ends halfway through
		want string
	}{
		"whole":     {want: testCode},
		"in clear":  {set: `UPDATE meta SET value = '` + testCode + `' WHERE key = 'family'`, want: testCode},
		"changed":   {set: `UPDATE meta SET value = 'B' || substr('` + testCode + `', 2) WHERE key = 'family'`},
		"no seal":   {set: `UPDATE meta SET value = '` + foreign(testCode) + `' WHERE key = 'family'`},
		"added":     {add: true},
		"cut short": {cut: true, want: testCode},
		"left":      {set: `INSERT INTO meta VALUES ('left', '2026-12-31')`},
		"come back": {set: `INSERT INTO meta VALUES ('left', '')`, want: testCode},
	} {
		t.Run(name, func(t *testing.T) {
			dir, h, f := damaged(t)
			db := filepath.Join(f.folder, dbName)
			b, _, _ := f.LastBackup(t.Context())
			if err := os.WriteFile(db, must(os.ReadFile(b.Path)), 0o600); err != nil {
				t.Fatal(err)
			}
			s := must(Open(db))
			_, err := s.SetFamily(testCode)
			if err == nil && c.set != "" {
				_, err = s.db.Exec(c.set)
			}
			if err := errors.Join(err, s.Close()); err != nil {
				t.Fatal(err)
			}
			if c.add {
				if _, _, err := h.Add(testCode); err != nil {
					t.Fatal(err)
				}
			}
			ready(t, f)
			if c.cut {
				stopAfter(t, 1)
			}
			s, err = h.BringBack(f)
			if c.cut {
				h.Close()
				rename = os.Rename
				h, _ = reopen(t, dir)
				i := slices.IndexFunc(h.Ledgers, func(s *Store) bool { return s.path == db })
				if err == nil || i < 0 {
					t.Fatalf("cut short: %v, %d ledgers after", err, len(h.Ledgers))
				}
				s, err = h.Ledgers[i], nil
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := must(s.Family()); got != c.want {
				t.Errorf("back with the code %q, want %q", got, c.want)
			}
			if got := inClear(t, s.path, testCode); len(got) != 0 {
				t.Error("the code is in the clear")
			}
			h.Close()
			if h, f := reopen(t, dir); f != nil || len(h.Left()) != 0 {
				t.Errorf("after a restart failed %v, left %v", f, h.Left())
			}
		})
	}
}

// TestDamagedBackupForgets: no backup holds the family code, wherever the word it is kept under changed: in its row or in
// the index, by which SQLite looks for the row to delete.
func TestDamagedBackupForgets(t *testing.T) {
	s := must(Open(filepath.Join(t.TempDir(), dbName)))
	_, err := s.SetFamily(testCode)
	mustSave(t, s, expense("Еда", 100))
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	raw := must(os.ReadFile(s.path))
	places := 0
	for at := range raw {
		if !bytes.HasPrefix(raw[at:], []byte("family")) {
			continue
		}
		places++
		spoilt := slices.Clone(raw)
		spoilt[at] = 'g'
		if err := errors.Join(os.RemoveAll(s.backupDir()), os.WriteFile(s.path, spoilt, 0o600)); err != nil {
			t.Fatal(err)
		}
		s := must(Open(s.path))
		if err := errors.Join(s.Backup(), s.Close()); err != nil {
			t.Fatal(err)
		}
		for _, b := range must(filepath.Glob(filepath.Join(s.backupDir(), "*"))) {
			if len(inClear(t, b, testCode)) != 0 || bytes.Contains(must(os.ReadFile(b)), []byte(sealedMark)) {
				t.Errorf("byte %d: a backup holds the family code", at)
			}
		}
	}
	if places < 2 {
		t.Errorf("the word is at %d places, want it in the table and in the index", places)
	}
}

// TestDamagedName: an entry newer than the last backup comes back whole if a byte of its ID or of a field's name changed in
// one place: the app showed it, as the ID and the name are in the index too.
func TestDamagedName(t *testing.T) {
	yesterday := time.Now().AddDate(0, 0, -1)
	late := expense("Такси", 777)
	late.ID = "LATE" + idEncoding.EncodeToString([]byte("0123456789abcdef"))[:22]
	dir, db, raw, _ := inside(t, func(_ *Home, s *Store) error {
		if err := s.backup(yesterday); err != nil {
			return err
		}
		_, err := s.Import([]Entry{late})
		return err
	})
	places, row := 0, 0
	for at := 0; ; at++ {
		next := bytes.Index(raw[at:], []byte(late.ID))
		if next < 0 {
			break
		}
		at += next
		if bytes.HasPrefix(raw[at-6:], []byte{6, 13 + 2*26}) { // the head of a row: its own length, then that of the ID
			row = at - 5
		}
		for _, off := range []int{4, len(late.ID)} { // in the ID, and the first letter of the field after it
			places++
			spoilt := slices.Clone(raw)
			spoilt[at+off] = 'X'
			if err := os.WriteFile(db, spoilt, 0o600); err != nil {
				t.Fatal(err)
			}
			h, f := reopen(t, dir)
			if f == nil {
				t.Fatalf("byte %d opened as whole", at+off)
			}
			ready(t, f)
			s, err := h.BringBack(f)
			if err != nil {
				t.Fatal(err)
			}
			es := must(s.Entries())
			i := slices.IndexFunc(es, func(e Entry) bool { return e.ID == late.ID })
			if len(es) != 1501 || i < 0 || es[i].Amount != late.Amount || es[i].Category != late.Category || es[i].Date != late.Date {
				t.Errorf("byte %d: %d entries came back, the late one at %d", at+off, len(es), i)
			}
			h.Close()
			for _, set := range must(filepath.Glob(filepath.Join(filepath.Dir(db), "damaged-*"))) {
				if err := os.Remove(set); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if places < 20 {
		t.Errorf("the ID is at %d places, want it in the table and in the index for each field", places/2)
	}

	// A row without an ID stays one in a backup, which no restore would take: with no other backup, Backup must not call it done.
	backups := filepath.Join(filepath.Dir(db), "backups")
	raw[row] = 0
	if err := errors.Join(os.RemoveAll(backups), os.WriteFile(db, raw, 0o600)); err != nil {
		t.Fatal(err)
	}
	s := must(Open(db))
	defer s.Close()
	if err := s.Backup(); !Damaged(err) {
		t.Errorf("a backup of a damaged row says %v", err)
	}
	if left := must(filepath.Glob(filepath.Join(backups, "*"))); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
}

// TestDamagedInsideLeft: a family the device left is not offered back from a backup by itself: nobody misses it. It waits its
// days as any, goes after them, and once the person comes back to it the next start offers its backup.
func TestDamagedInsideLeft(t *testing.T) {
	for _, days := range []int{1, LeaveDays} {
		dir, db, raw, page := inside(t, func(h *Home, s *Store) error {
			left := time.Now().AddDate(0, 0, -days)
			return errors.Join(s.Backup(), s.Set("left", left.Format(time.DateOnly)),
				s.Set("gone", left.AddDate(0, 0, LeaveDays).Format(time.DateOnly)), h.Set("heard", time.Now().Format(time.DateOnly)))
		})
		spoil(t, db, raw, page, len(raw)/page/2)
		h, f := reopen(t, dir)
		if f != nil || len(h.Ledgers) != 1 || must(h.Ledgers[0].Family()) != "" {
			t.Fatalf("left %d days ago: failed %v, %d ledgers, want a blank one alone", days, f, len(h.Ledgers))
		}
		if days == LeaveDays {
			if _, err := os.Stat(filepath.Dir(db)); !errors.Is(err, os.ErrNotExist) || len(h.Left()) != 0 {
				t.Errorf("its days are over, and it is still there: %v", err)
			}
			continue
		}
		if len(h.Left()) != 1 {
			t.Fatalf("left %+v, want the one", h.Left())
		}
		if err := errors.Join(h.ComeBack(h.Left()[0].Store), h.Close()); err != nil {
			t.Fatal(err)
		}
		_, f = reopen(t, dir)
		if f == nil {
			t.Fatal("come back to, it is not found damaged")
		}
		ready(t, f)
	}
}

// TestHotJournalNotDamaged: an app killed in the middle of a write leaves pages of it in the database, and SQLite rolls
// them back when it opens. Such a family is whole, with a backup beside it or not.
func TestHotJournalNotDamaged(t *testing.T) {
	dir, db, _, _ := inside(t, func(_ *Home, s *Store) error { return s.Backup() })
	var torn []byte
	journal := hotJournal(t, db, &torn)
	if err := os.WriteFile(db, torn, 0o600); err != nil {
		t.Fatal(err)
	}
	if d, err := openBackup(db); err == nil {
		d.Close()
		t.Fatal("the database is whole without its journal, so this proves nothing")
	}
	if err := errors.Join(os.WriteFile(db, torn, 0o600), os.WriteFile(db+"-journal", journal, 0o600)); err != nil {
		t.Fatal(err)
	}
	h, f := reopen(t, dir)
	if f != nil || len(h.Ledgers) != 1 {
		t.Fatalf("failed %v, %d ledgers, want it open", f, len(h.Ledgers))
	}
	if es, err := h.Ledgers[0].Entries(); err != nil || len(es) != 1500 {
		t.Errorf("%d entries (%v), want all", len(es), err)
	}
}

// hotJournal ends the app in the middle of a write to db, a whole ledger, and returns the journal SQLite left beside it:
// the next one to open a database of that name rolls it back. torn, if any, gets the database as that end left it.
func hotJournal(t *testing.T, db string, torn *[]byte) []byte {
	t.Helper()
	d := must(sql.Open("sqlite3", db))
	defer d.Close()
	d.SetMaxOpenConns(1)
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// With room for hardly a page SQLite writes the database before the commit, and so the journal to disk before it.
	for _, q := range []string{`PRAGMA cache_size = 1`, `UPDATE cells SET value = value || hex(randomblob(3000))`} {
		if _, err := tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if torn != nil {
		*torn = must(os.ReadFile(db))
	}
	return must(os.ReadFile(db + "-journal"))
}

// TestBringBackHotJournal: the journal of a write cut short with the damage would undo it in whatever database lies
// beside it, the backup too. It goes aside with its own.
func TestBringBackHotJournal(t *testing.T) {
	dir, h, f := damaged(t)
	db := filepath.Join(f.folder, dbName)
	b, _, _ := f.LastBackup(t.Context())

	// Of the database as it was before the damage: with more in it than the backup.
	was := filepath.Join(t.TempDir(), "was.db")
	if err := os.WriteFile(was, must(os.ReadFile(b.Path)), 0o600); err != nil {
		t.Fatal(err)
	}
	s := must(Open(was))
	for i := range 200 {
		mustSave(t, s, expense(fmt.Sprint("Категория ", i), 100))
	}
	s.Close()
	journal := hotJournal(t, was, nil)

	// What must not happen: that journal beside the backup changes it.
	mixed := filepath.Join(t.TempDir(), "mixed.db")
	if err := errors.Join(os.WriteFile(mixed, must(os.ReadFile(b.Path)), 0o600), os.WriteFile(mixed+"-journal", journal, 0o600)); err != nil {
		t.Fatal(err)
	}
	if d, err := openBackup(mixed); err == nil {
		n, err := countEntries(d)
		d.Close()
		if err == nil && n == 1 {
			t.Fatal("the journal is not hot: the backup beside it opens as it was")
		}
	}

	if err := os.WriteFile(db+"-journal", journal, 0o600); err != nil {
		t.Fatal(err)
	}
	ready(t, f)
	s, err := h.BringBack(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := categories(t, s); !slices.Equal(got, []string{"Еда"}) {
		t.Errorf("back with %d entries, want the backup's one", len(got))
	}
	set := must(filepath.Glob(filepath.Join(f.folder, "damaged-*.db")))
	if len(set) != 1 || !bytes.Equal(must(os.ReadFile(set[0]+"-journal")), journal) {
		t.Errorf("set aside %q without its journal", set)
	}
	h.Close()

	// The same with the app ended right after the database went aside.
	if err := errors.Join(os.WriteFile(db, []byte("garbage"), 0o600), os.RemoveAll(set[0]), os.RemoveAll(set[0]+"-journal")); err != nil {
		t.Fatal(err)
	}
	h, f = reopen(t, dir)
	if err := os.WriteFile(db+"-journal", journal, 0o600); err != nil {
		t.Fatal(err)
	}
	ready(t, f)
	stopAfter(t, 1)
	if _, err := h.BringBack(f); err == nil {
		t.Fatal("came back after an end of the app")
	}
	h.Close()
	rename = os.Rename
	h, f = reopen(t, dir)
	if f != nil || len(h.Ledgers) != 2 {
		t.Fatalf("the next start failed %v, %d ledgers", f, len(h.Ledgers))
	}
	for _, s := range h.Ledgers {
		if got := categories(t, s); len(got) != 1 {
			t.Errorf("the next start has %d entries, want one", len(got))
		}
	}
	if _, err := os.Stat(db + "-journal"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old journal is still beside the database: %v", err)
	}
}

// stopAfter lets n more renames of a swap happen and none after them: what is on disk then is what an end of the app
// between two of them leaves, as nothing can be put back either.
func stopAfter(t *testing.T, n int) {
	t.Cleanup(func() { rename = os.Rename })
	rename = func(from, to string) error {
		if n--; n < 0 {
			return errors.New("the app has ended")
		}
		return os.Rename(from, to)
	}
}

// TestBringBackCutShort: wherever the app ends, the next start has the family in its backup's state or offers it again. The
// damaged file is somewhere whole, and no blank family is in its place.
func TestBringBackCutShort(t *testing.T) {
	const steps = 1 + 3 + 1 // the database, SQLite's three files, the backup
	for n := range steps + 1 {
		for _, again := range []bool{false, true} { // the starts after are cut short too, before their first rename or after it
			t.Run(fmt.Sprintf("after %d renames, again %v", n, again), func(t *testing.T) {
				dir, h, f := damaged(t)
				db := filepath.Join(f.folder, dbName)
				for _, end := range dbEnds[1:] {
					if err := os.WriteFile(db+end, []byte("old"+end), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				ready(t, f)
				if n > 0 { // before the first, the app may end with no undo of what Ready wrote
					stopAfter(t, n)
					if _, err := h.BringBack(f); (err == nil) != (n == steps) {
						t.Fatalf("BringBack: %v", err)
					}
				}
				h.Close()
				folder := f.folder
				for i := 0; ; i++ {
					if rename = os.Rename; again {
						stopAfter(t, i%2)
					}
					if h, f = reopen(t, dir); f == nil {
						break
					}
					if len(h.Ledgers) != 1 || i > 2*steps {
						t.Fatalf("start %d has %d ledgers beside the one that failed: %v", i, len(h.Ledgers), f.Err)
					}
					if Damaged(f.Err) != (n == 0) {
						t.Fatalf("start %d: %v", i, f.Err)
					}
					if n == 0 {
						if _, err := os.Stat(filepath.Join(folder, readyName)); !errors.Is(err, os.ErrNotExist) {
							t.Errorf("a backup never put in place still takes room: %v", err)
						}
						for _, end := range dbEnds[1:] { // SQLite cleared what it could at the start
							_ = os.WriteFile(db+end, []byte("old"+end), 0o600)
						}
						rename = os.Rename
						ready(t, f)
						if _, err := h.BringBack(f); err != nil {
							t.Fatal(err)
						}
					}
					h.Close()
				}
				if len(h.Ledgers) != 2 {
					t.Fatalf("%d ledgers", len(h.Ledgers))
				}
				for _, s := range h.Ledgers {
					want := []string{"Аптека"}
					if filepath.Dir(s.path) == folder {
						want = []string{"Еда"}
					}
					if got := categories(t, s); !slices.Equal(got, want) {
						t.Errorf("a family has %q, want %q", got, want)
					}
				}
				set := must(filepath.Glob(filepath.Join(folder, "damaged-*.db")))
				if len(set) != 1 || string(must(os.ReadFile(set[0]))) != "garbage" {
					t.Fatalf("set aside %q, want the damaged file", set)
				}
				for _, end := range dbEnds[1:] {
					if raw, err := os.ReadFile(set[0] + end); string(raw) != "old"+end {
						t.Errorf("beside it %s holds %q (%v)", end, raw, err)
					}
				}
			})
		}
	}
}

// TestBringBackFails: a step that fails leaves every file where it was and the family offered again.
func TestBringBackFails(t *testing.T) {
	_, h, f := damaged(t)
	db := filepath.Join(f.folder, dbName)
	for _, end := range dbEnds[1:] {
		if err := os.WriteFile(db+end, []byte("old"+end), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := files(t, f.folder)
	delete(want, f.folder) // the folder itself only has a mode
	check := func(when string, err error) {
		t.Helper()
		got := files(t, f.folder)
		delete(got, f.folder)
		if err == nil || !maps.Equal(got, want) || !slices.Contains(h.Failed, f) || len(h.Ledgers) != 1 {
			t.Fatalf("%s: %v; %d files, had %d; failed %v, %d ledgers", when, err, len(got), len(want), h.Failed, len(h.Ledgers))
		}
	}
	defer func() { rename = os.Rename }()
	for bad := range 5 {
		ready(t, f)
		n := 0
		rename = func(from, to string) error {
			if n++; n == bad+1 {
				return errors.New("refused")
			}
			return os.Rename(from, to)
		}
		_, err := h.BringBack(f)
		check(fmt.Sprint("rename ", bad), err)
	}
	rename = os.Rename

	check("backup gone", f.Ready(filepath.Join(f.folder, "backups", "none.db")))
	_, err := h.BringBack(f)
	check("no backup ready", err)

	ready(t, f)
	stamp := must(os.Stat(filepath.Join(f.folder, readyName))).ModTime().Format(damagedName)
	taken := filepath.Join(f.folder, stamp+".db")
	if err := os.WriteFile(taken, []byte("an earlier one"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = h.BringBack(f)
	if raw := must(os.ReadFile(taken)); string(raw) != "an earlier one" {
		t.Errorf("a file set aside before was overwritten with %q", raw)
	}
	os.Remove(taken)
	check("name taken", err)

	// The backup went in but does not open as a ledger: out again.
	ready(t, f)
	bad := must(sql.Open("sqlite3", filepath.Join(f.folder, readyName)))
	_, err = bad.Exec(`DROP TABLE meta; CREATE VIEW meta AS SELECT 1 AS key`)
	if err := errors.Join(err, bad.Close()); err != nil {
		t.Fatal(err)
	}
	_, err = h.BringBack(f)
	check("does not open", err)

	ready(t, f)
	if s, err := h.BringBack(f); err != nil || !slices.Equal(categories(t, s), []string{"Еда"}) {
		t.Errorf("a try after the failed ones: %v", err)
	}
}

// TestBringBackUndoFails: a journal that cannot go back to its damaged database keeps that aside too: apart they would no
// longer tell what was cut short. The next start has the family from its backup.
func TestBringBackUndoFails(t *testing.T) {
	dir, h, f := damaged(t)
	db := filepath.Join(f.folder, dbName)
	if err := os.WriteFile(db+"-journal", []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	ready(t, f)
	defer func() { rename = os.Rename }()
	rename = func(from, to string) error {
		if to == db+"-journal" || from == filepath.Join(f.folder, readyName) {
			return errors.New("refused")
		}
		return os.Rename(from, to)
	}
	if _, err := h.BringBack(f); err == nil {
		t.Fatal("came back over a rename refused")
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the damaged database is back without its journal: %v", err)
	}
	h.Close()
	rename = os.Rename
	h, f = reopen(t, dir)
	if f != nil || len(h.Ledgers) != 2 {
		t.Fatalf("the next start failed %v, %d ledgers", f, len(h.Ledgers))
	}
}

// TestBringBackOpenFile: Windows does not rename a file another program has open. The family stays as it was until it can.
func TestBringBackOpenFile(t *testing.T) {
	_, h, f := damaged(t)
	db := filepath.Join(f.folder, dbName)
	b, _, _ := f.LastBackup(t.Context())
	if err := os.WriteFile(db, must(os.ReadFile(b.Path)), 0o600); err != nil {
		t.Fatal(err)
	}
	reader := must(openBackup(db))
	defer reader.Close()
	if err := os.WriteFile(db, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := files(t, f.folder)
	ready(t, f)
	s, err := h.BringBack(f)
	if runtime.GOOS == "windows" {
		if got := files(t, f.folder); err == nil || !maps.Equal(got, want) || !slices.Contains(h.Failed, f) {
			t.Fatalf("over an open file: %v; %d files, had %d", err, len(got), len(want))
		}
		reader.Close()
		ready(t, f)
		s, err = h.BringBack(f)
	}
	if err != nil || !slices.Equal(categories(t, s), []string{"Еда"}) {
		t.Errorf("BringBack: %v", err)
	}
}

// TestBringBackSyncs: a family back from its backup under its code gets from the other device what is newer than the backup,
// a delete made after it holds, and what either writes next reaches the other.
func TestBringBackSyncs(t *testing.T) {
	dir := t.TempDir()
	h := must(OpenHome(dir))
	s, key, err := h.Add(testCode)
	if err != nil {
		t.Fatal(err)
	}
	node := func(s *Store, key []byte) *Node {
		n := &Node{Store: s}
		n.SetKey(key)
		return n
	}
	papa, mama := node(s, key), newNode(t, testKey())
	mamaAt := serve(t, mama)
	edited, deleted := mustSave(t, s, expense("Еда", 100)), mustSave(t, s, expense("Кафе", 200))
	kept := mustSave(t, s, expense("Дом", 300))
	if err := errors.Join(s.Set("name", "Папа"), mama.Store.Set("name", "Мама"), s.Backup()); err != nil {
		t.Fatal(err)
	}
	mustSync(t, papa, mamaAt)
	edited.Amount = 150
	mustSave(t, s, edited)
	mustSave(t, s, expense("Такси", 400))
	if err := s.Delete(deleted.ID); err != nil {
		t.Fatal(err)
	}
	mustSync(t, papa, mamaAt)
	want := contents(t, mama.Store)
	if err := errors.Join(h.Close(), os.WriteFile(s.path, []byte("garbage"), 0o600)); err != nil {
		t.Fatal(err)
	}

	h, f := reopen(t, dir)
	ready(t, f)
	if s, err = h.BringBack(f); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, s); slices.Equal(got, want) || len(got) != 3 {
		t.Fatalf("back with %v, want the backup's three", got)
	}
	again, key, err := h.Add(testCode)
	if err != nil || again != s {
		t.Fatalf("its code went into another folder: %v", err)
	}
	papa = node(s, key)
	mustSync(t, papa, mamaAt)
	mustSync(t, papa, mamaAt) // the mark that this device synced goes with the next one
	assertConverged(t, papa, mama)
	if got := contents(t, s); !slices.Equal(got, want) {
		t.Errorf("synced to %v, want %v", got, want)
	}

	kept.Amount = 350
	mustSave(t, s, kept)
	fromMama := mustSave(t, mama.Store, expense("Аптека", 500))
	mustSync(t, papa, mamaAt)
	mustSync(t, papa, mamaAt)
	assertConverged(t, papa, mama)
	for _, n := range []*Node{papa, mama} {
		es := must(n.Store.Entries())
		has := func(id string, amount int64) bool {
			return slices.ContainsFunc(es, func(e Entry) bool { return e.ID == id && e.Amount == amount })
		}
		if !has(kept.ID, 350) || !has(fromMama.ID, 500) || !has(edited.ID, 150) || has(deleted.ID, 200) || len(es) != 4 {
			t.Errorf("after the next edits a device has %+v", es)
		}
	}
}

// TestBringBackRescues: what the damaged database still lets read comes along, as it takes no more backups and the last may
// be old. Only what lay on the damaged page is missing or as in the backup.
func TestBringBackRescues(t *testing.T) {
	const added, edited = 300, 300
	id := func(n int) string { return "BANK" + idEncoding.EncodeToString(fmt.Appendf(nil, "%016d", n)) }
	var device string
	dir, db, raw, page := inside(t, func(_ *Home, s *Store) error {
		err := s.Backup()
		var es []Entry
		for n := range added {
			e := expense("Новая", int64(900000+n))
			e.ID = "NEW" + id(n)
			es = append(es, e)
		}
		must(s.Import(es))
		for _, e := range must(s.Entries()) {
			if n := e.Amount - 100; n < edited {
				e.Amount, e.Currency = 7, "USD"
				mustSave(t, s, e)
			}
		}
		device = must(s.Get("device_id"))
		err = errors.Join(err, s.Delete(id(1499)), s.write("device/"+device, map[string]string{"seen": "2026-12-20"}, false))
		_, verr := s.db.Exec(`VACUUM`) // leaves no free page: SQLite does not read a leaf of the free list, as it holds no data
		return errors.Join(err, verr)
	})
	for i := range 19 {
		n := 2 + i*(len(raw)/page-3)/19
		spoil(t, db, raw, page, n)
		left := filepath.Join(filepath.Dir(db), readyName+"-journal") // by an app killed over it: it would be rolled into the next one
		if err := os.WriteFile(left, []byte("junk"), 0o600); err != nil {
			t.Fatal(err)
		}
		h, f := reopen(t, dir)
		if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("an unfinished journal stays: %v", err)
		}
		if f == nil {
			_, _, ok := (&FailedLedger{nil, filepath.Dir(db)}).LastBackup(t.Context())
			t.Fatalf("page %d opened as whole: the check says %v, a backup found %v", n, checkWhole(h.Ledgers[0].db), ok)
		}
		ready(t, f)
		s, err := h.BringBack(f)
		if err != nil {
			t.Fatal(err)
		}
		news, edits, deleted := 0, 0, true
		for _, e := range must(s.Entries()) {
			switch {
			case e.Amount >= 900000 && e.Currency == "RUB":
				news++
			case e.Amount == 7 && e.Currency == "USD":
				edits++
			case e.Currency != "RUB" || e.Amount == 7:
				t.Errorf("page %d: an entry of %d %s, which nobody wrote", n, e.Amount, e.Currency)
			}
			deleted = deleted && e.ID != id(1499)
		}
		if news < added-20 || edits < edited-20 || !deleted { // a page holds some eight entries
			t.Errorf("page %d: back with %d new entries of %d, %d edits of %d, the delete %v", n, news, added, edits, edited, deleted)
		}
		if must(s.Get("device_id")) != device {
			t.Errorf("page %d: the family will see this device as two", n)
		}
		h.Close()
		for _, set := range must(filepath.Glob(filepath.Join(filepath.Dir(db), "damaged-*"))) {
			if err := os.Remove(set); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestReadable: whichever page is damaged, a page of cells at most is lost, and none comes without the one it means something
// only together with.
func TestReadable(t *testing.T) {
	s := newNode(t, testKey()).Store
	var es []Entry
	for n := range 200 {
		e := expense("Еда", int64(100+n))
		e.ID = "BANK" + idEncoding.EncodeToString(fmt.Appendf(nil, "%016d", n))
		es = append(es, e)
	}
	must(s.Import(es))
	// Half a letter, as a damaged page may leave.
	must(s.db.Exec(`UPDATE cells SET value = CAST(x'D0' AS TEXT) WHERE entity = ? AND field = 'category'`, es[0].ID))
	if err := s.SetMainCurrency("EUR"); err != nil { // has no other half, though a currency
		t.Fatal(err)
	}
	all := len(must(s.All())) - 2 // without it and its kind
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := len(readable(s.path)); got != all {
		t.Errorf("%d cells of a whole database, want %d", got, all)
	}
	raw := must(os.ReadFile(s.path))
	page := int(raw[16])<<8 | int(raw[17])
	cut := 0
	for n := 2; n < len(raw)/page; n++ {
		spoil(t, s.path, raw, page, n)
		got := map[[2]string]bool{}
		for _, c := range readable(s.path) {
			got[[2]string{c.Entity, c.Field}] = true
		}
		if len(got) < all {
			cut++
		}
		if len(got) < all-100 && len(got) > 0 { // none: the page all others hang on, or a schema that no longer reads
			t.Errorf("page %d: %d of %d cells", n, len(got), all)
		}
		for c := range got {
			for _, p := range pairs {
				if i := slices.Index(p[:], c[1]); i >= 0 && !got[[2]string{c[0], p[1-i]}] {
					t.Errorf("page %d: %s of %s without its %s", n, c[1], c[0], p[1-i])
				}
			}
		}
	}
	if cut < 5 {
		t.Errorf("only %d pages held cells, so this proves little", cut)
	}
}
