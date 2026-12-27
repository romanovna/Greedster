package ledger

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBackup(t *testing.T) {
	s := newNode(t, testKey()).Store
	if _, err := s.SetFamily(otherCode); err != nil { // the code the family had before, kept a week for farewells
		t.Fatal(err)
	}
	if _, err := s.SetFamily(testCode); err != nil {
		t.Fatal(err)
	}
	old, err := lanKey(otherCode)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 15, 23, 0, 0, 0, time.Local)
	// A new device before its first sync: no backup, or it would stand for the month and a restore of it would wipe the family.
	if err := s.backup(day.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if bs, err := s.Backups(t.Context()); err != nil || len(bs) != 0 {
		t.Fatalf("backups of an empty database: %v, %v", bs, err)
	}
	e, err := s.Save(Entry{Kind: Expense, Date: "2026-12-15", Category: "Еда", Amount: 1250, Currency: "RUB"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.backup(day); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(e.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.backup(day); err != nil { // same day: today's backup stays as it was
		t.Fatal(err)
	}
	bs, err := s.Backups(t.Context())
	if err != nil || len(bs) != 1 || filepath.Base(bs[0].Path) != "greedster-2026-12-15.db" || bs[0].Undo || bs[0].Entries != 1 {
		t.Fatalf("backups: %v, %v", bs, err)
	}
	raw, err := os.ReadFile(bs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(testCode)) {
		t.Fatal("the backup holds the family code, freed bytes included")
	}
	if bytes.Contains(raw, []byte(otherCode)) || bytes.Contains(raw, []byte(hex.EncodeToString(old))) || bytes.Contains(raw, old) {
		t.Fatal("the backup holds the family's old code or its key: backups outlive the week it is kept")
	}
	c, err := Open(bs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := c.Entries(); err != nil || len(got) != 1 || got[0] != e {
		t.Fatalf("backup holds %v, %v; want %v", got, err, e)
	}
	if code, err := c.Family(); err != nil || code != "" || mustDeviceID(t, c) != mustDeviceID(t, s) {
		t.Fatalf("backup: family %q, device %s, %v; want no family and the same device", code, mustDeviceID(t, c), err)
	}
	if code, _ := s.Family(); code != testCode {
		t.Fatalf("the database itself lost its code: %q", code)
	}
}

// The list shows how many live entries each backup holds, as Count does for the database itself, and a cancelled read ends.
func TestBackupsCount(t *testing.T) {
	s := newNode(t, testKey()).Store
	var ids []string
	for _, c := range []string{"Еда", "Дом", "Кафе"} {
		ids = append(ids, mustSave(t, s, Entry{Kind: Expense, Date: "2026-12-01", Category: c, Amount: 100, Currency: "RUB"}).ID)
	}
	if err := s.Delete(ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.backup(time.Now()); err != nil {
		t.Fatal(err)
	}
	bs, err := s.Backups(t.Context())
	if err != nil || len(bs) != 1 || bs[0].Entries != 2 {
		t.Fatalf("backups: %v, %v; want one of 2 entries", bs, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if bs, err := s.Backups(ctx); !errors.Is(err, context.Canceled) || bs != nil {
		t.Errorf("a cancelled read gives %v, %v", bs, err)
	}
}

// A restore reaches the rest of the family through sync and can itself be undone.
func TestRestore(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	s := papa.Store
	save := func(e Entry) Entry {
		t.Helper()
		e, err := s.Save(e)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	gone := save(Entry{Kind: Expense, Date: "2026-12-01", Category: "Еда", Amount: 100, Currency: "RUB", Author: "Папа"})
	edited := save(Entry{Kind: Expense, Date: "2026-12-02", Category: "Дом", Amount: 200, Currency: "RUB"})
	kept := save(Entry{Kind: Income, Date: "2026-12-03", Category: "Зарплата", Amount: 300, Currency: "USD"})
	if err := s.backup(time.Now()); err != nil {
		t.Fatal(err)
	}
	before := contents(t, s)
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	edited.Amount, edited.Note = 250, "ремонт"
	save(edited)
	save(Entry{Kind: Expense, Date: "2026-12-04", Category: "Кафе", Amount: 400, Currency: "RUB"})
	after := contents(t, s)

	bs, err := s.Backups(t.Context())
	if err != nil || len(bs) != 1 {
		t.Fatalf("backups: %v, %v", bs, err)
	}
	if err := s.Restore(bs[0].Path); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, s); !slices.Equal(got, before) {
		t.Fatalf("restored %v\nwant %v", got, before)
	}
	cells, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	ts := map[string]int64{}
	for _, c := range cells {
		if c.Entity == edited.ID {
			ts[c.Field] = c.TS
		}
	}
	if ts["currency"] != ts["amount"] { // only the amount differed: its currency goes back with it
		t.Fatalf("restored the amount without its currency: %v", ts)
	}
	if err := mama.SyncWith(t.Context(), serve(t, papa)); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, mama.Store); !slices.Equal(got, before) {
		t.Fatalf("mama got %v\nwant %v", got, before)
	}
	if es, _ := s.Entries(); !slices.ContainsFunc(es, func(e Entry) bool { return e.ID == kept.ID }) {
		t.Fatal("an untouched entry must keep its ID")
	}

	bs, err = s.Backups(t.Context())
	if err != nil || len(bs) != 2 || !bs[0].Undo {
		t.Fatalf("want the undo backup first: %v, %v", bs, err)
	}
	if err := s.Restore(bs[0].Path); err != nil {
		t.Fatal(err)
	}
	if got := contents(t, s); !slices.Equal(got, after) {
		t.Fatalf("undone %v\nwant %v", got, after)
	}
}

// A category nobody chose is still nobody's after a restore, so the entry goes on following the family's choices. One a
// person chose since then is not: it goes back under the restore's own timestamp, as nothing older would beat it.
func TestRestoreKeepsWhoChose(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	s := papa.Store
	es := statement(t, s, "Прочее", "filed by the app", "chosen since", "deleted since", "left alone")
	if err := s.backup(time.Now()); err != nil {
		t.Fatal(err)
	}
	filed := es[0]
	filed.Category = "Заправка"
	if n, err := s.FileImported([]Entry{filed}); err != nil || n != 1 {
		t.Fatalf("FileImported = %d, %v", n, err)
	}
	chosen := es[1]
	chosen.Category = "Подарки"
	if err := errors.Join(s.Update(es[1], chosen), s.Delete(es[2].ID)); err != nil {
		t.Fatal(err)
	}
	mustSync(t, papa, serve(t, mama))
	restore := func(undo bool, category string, want map[string]Filed) {
		t.Helper()
		bs, err := s.Backups(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		b := bs[slices.IndexFunc(bs, func(b Backup) bool { return b.Undo == undo })]
		if err := s.Restore(b.Path); err != nil {
			t.Fatal(err)
		}
		mustSync(t, papa, serve(t, mama))
		for _, s := range []*Store{s, mama.Store} {
			got, err := s.AutoFiled()
			if err != nil {
				t.Fatal(err)
			}
			have, err := s.Entries()
			maps.DeleteFunc(got, func(id string, _ Filed) bool { // a restore deletes the entry another one brought back
				return !slices.ContainsFunc(have, func(e Entry) bool { return e.ID == id })
			})
			if !maps.Equal(got, want) {
				t.Errorf("filed by the app are %v, want %v", got, want)
			}
			if i := slices.IndexFunc(have, func(e Entry) bool { return e.ID == es[0].ID }); err != nil || i < 0 || have[i].Category != category {
				t.Errorf("entries %v, %v; want the first one in %s", have, err, category)
			}
		}
	}
	restore(false, "Прочее", map[string]Filed{es[0].ID: ByApp, revived(es[2].ID): ByApp, es[3].ID: AsImported})
	restore(true, "Заправка", map[string]Filed{es[0].ID: ByApp, es[3].ID: AsImported})
}

// An entry that syncs in while a restore takes its undo backup is in that backup or outlives the restore.
func TestRestoreLosesNoSyncedEntry(t *testing.T) {
	s, mama := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	mustSave(t, s, expense("Еда", 100))
	if err := s.backup(time.Now()); err != nil {
		t.Fatal(err)
	}
	path := must(s.backupFiles())[0].Path
	const synced = 50
	for range synced {
		mustSave(t, mama, expense("Кафе", 200))
	}
	sent := must(entryCells(mama.db))

	// All of them and the restore wait for the store's one connection, so they get it in a random order:
	// some before the undo backup, the rest as soon as the restore lets go of it.
	hold, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := s.Restore(path); err != nil {
			t.Error(err)
		}
	})
	for id, f := range sent {
		wg.Go(func() {
			var cells []Cell
			for k, v := range f {
				cells = append(cells, Cell{Entity: id, Field: k, Value: v, TS: time.Now().UnixMilli(), Device: mama.writer})
			}
			if _, err := s.Merge(cells); err != nil {
				t.Error(err)
			}
		})
	}
	for s.db.Stats().WaitCount < synced+1 {
		time.Sleep(time.Millisecond)
	}
	hold.Close()
	wg.Wait()

	undo, err := openBackup(must(s.backupFiles())[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer undo.Close()
	saved, now := must(entryCells(undo)), must(entryCells(s.db))
	for id := range sent {
		if saved[id] == nil && now[id]["deleted"] == "1" {
			t.Errorf("%s was deleted by the restore and is not in its undo backup", id)
		}
	}
}

// contents describes the live entries without their IDs, which a restore may change.
func contents(t *testing.T, s *Store) []Entry {
	t.Helper()
	es, err := s.Entries()
	if err != nil {
		t.Fatal(err)
	}
	for i := range es {
		es[i].ID = ""
	}
	return es
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2025, 9, 3, 12, 0, 0, 0, time.Local)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	for d := start; !d.After(now); d = d.AddDate(0, 0, 1) {
		if d.Day()%2 == 0 { // gaps, as when the app stays closed
			continue
		}
		name := filepath.Join(dir, "greedster-"+d.Format(time.DateOnly)+".db")
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prune(dir, now); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"greedster-2026-01-01.db", "greedster-2026-02-01.db", "greedster-2026-03-01.db",
		"greedster-2026-04-01.db", "greedster-2026-05-01.db", "greedster-2026-06-01.db",
		"greedster-2026-07-01.db", "greedster-2026-08-01.db", "greedster-2026-09-01.db",
		"greedster-2026-10-01.db", "greedster-2026-11-01.db", "greedster-2026-12-01.db",
		"greedster-2026-12-03.db", "greedster-2026-12-05.db", "greedster-2026-12-07.db",
		"greedster-2026-12-09.db", "greedster-2026-12-11.db", "greedster-2026-12-13.db",
		"greedster-2026-12-15.db",
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, de := range des {
		got = append(got, de.Name())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("kept %v\nwant %v", got, want)
	}
}

func TestPruneUndo(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	edge := now.AddDate(0, 0, -30)
	young, old := edge.Format(undoName)+".db", edge.Add(-time.Second).Format(undoName)+".db" // named as Restore names them
	cases := []struct {
		name  string
		undos []string
		want  []string
	}{
		{
			name:  "old",
			undos: []string{"undo-2026-10-01-100000.db", "undo-2026-10-02-100000.db", "undo-2026-10-03-100000.db", "undo-2026-10-04-100000.db", "undo-2026-10-05-100000.db"},
			want:  []string{"greedster-2026-12-15.db", "undo-2026-10-03-100000.db", "undo-2026-10-04-100000.db", "undo-2026-10-05-100000.db"},
		},
		{
			name:  "fresh",
			undos: []string{"undo-2026-12-10-100000.db", "undo-2026-12-11-100000.db", "undo-2026-12-12-100000.db", "undo-2026-12-13-100000.db", "undo-2026-12-14-100000.db"},
			want:  []string{"greedster-2026-12-15.db", "undo-2026-12-10-100000.db", "undo-2026-12-11-100000.db", "undo-2026-12-12-100000.db", "undo-2026-12-13-100000.db", "undo-2026-12-14-100000.db"},
		},
		{
			name:  "mixed",
			undos: []string{"undo-2026-11-01-100000.db", old, young, "undo-2026-12-12-100000.db", "undo-2026-12-13-100000.db", "undo-2026-12-14-100000.db"},
			want:  []string{"greedster-2026-12-15.db", young, "undo-2026-12-12-100000.db", "undo-2026-12-13-100000.db", "undo-2026-12-14-100000.db"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range append([]string{"greedster-2026-12-15.db"}, c.undos...) {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := prune(dir, now); err != nil {
				t.Fatal(err)
			}
			des, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, de := range des {
				got = append(got, de.Name())
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("kept %v\nwant %v", got, c.want)
			}
		})
	}
}

// A backup that cannot be removed is reported and holds up neither its own kind nor the other.
func TestPruneStuck(t *testing.T) {
	dir := t.TempDir()
	stuck := []string{"greedster-2025-01-02.db", "undo-2026-10-01-100000.db"}
	for _, name := range stuck { // a folder with a file in it: os.Remove fails on every system
		if err := os.MkdirAll(filepath.Join(dir, name, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	gone := []string{"greedster-2025-01-03.db", "undo-2026-10-02-100000.db"}
	stay := []string{
		"greedster-2025-01-01.db", // its month's first
		"greedster-2026-12-01.db", "greedster-2026-12-02.db", "greedster-2026-12-03.db", "greedster-2026-12-04.db",
		"greedster-2026-12-05.db", "greedster-2026-12-06.db", "greedster-2026-12-07.db",
		"undo-2026-10-03-100000.db", "undo-2026-10-04-100000.db", "undo-2026-10-05-100000.db",
	}
	for _, name := range slices.Concat(gone, stay) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prune(dir, time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)); err == nil {
		t.Fatal("no error for the backups left behind")
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, de := range des {
		got = append(got, de.Name())
	}
	want := slices.Concat(stuck, stay)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("kept %v\nwant %v", got, want)
	}
}

// daily runs the hourly check once on each day from first to last, both "2006-01-02", and fails if a day has no backup after it.
func daily(t *testing.T, s *Store, first, last string) {
	t.Helper()
	d := must(time.ParseInLocation(time.DateOnly, first, time.Local)).Add(12 * time.Hour)
	for ; d.Format(time.DateOnly) <= last; d = d.AddDate(0, 0, 1) {
		if err := s.backup(d); err != nil {
			t.Fatal(err)
		}
		if name := d.Format(dailyName) + ".db"; !slices.Contains(folder(t, s.backupDir()), name) {
			t.Fatalf("no %s right after it was made", name)
		}
	}
}

// backupsOf lists the daily backups whose date starts with prefix.
func backupsOf(t *testing.T, s *Store, prefix string) []string {
	t.Helper()
	return slices.DeleteFunc(folder(t, s.backupDir()), func(n string) bool { return !strings.HasPrefix(n, "greedster-"+prefix) })
}

// months2026 is the first backup of every month of 2026.
func months2026() (names []string) {
	for m := 1; m <= 12; m++ {
		names = append(names, fmt.Sprintf("greedster-2026-%02d-01.db", m))
	}
	return names
}

func wantAll(t *testing.T, s *Store, when string, want []string) {
	t.Helper()
	got := folder(t, s.backupDir())
	for _, n := range want {
		if !slices.Contains(got, n) {
			t.Errorf("%s: %s is gone, left %v", when, n, got)
		}
	}
}

// A clock ahead for a day or a week takes no month's backup, and once it is right every day has its backup again.
// The backups made meanwhile stay until there are 7 newer ones, then go.
func TestBackupClockAhead(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Еда", 100))
	daily(t, s, "2026-01-01", "2026-12-20")
	keep := months2026()
	daily(t, s, "2036-05-01", "2036-05-01")
	wantAll(t, s, "after a day in 2036", keep)
	daily(t, s, "2036-05-02", "2036-05-07")
	wantAll(t, s, "after a week in 2036", keep)

	daily(t, s, "2026-12-28", "2026-12-31")
	wantAll(t, s, "the clock right again", keep)
	if got := backupsOf(t, s, "2036"); len(got) != 7 {
		t.Errorf("the backups of the week in 2036 went at once, left %v", got)
	}
	daily(t, s, "2027-01-01", "2027-01-31")
	if got := backupsOf(t, s, "2036"); len(got) != 0 {
		t.Errorf("a month later %v still take room", got)
	}
	if got := backupsOf(t, s, ""); len(got) != 19 {
		t.Errorf("%d backups, want 7 days and 12 months: %v", len(got), got)
	}
}

// A dead battery sets the clock back to 1970: each day there still gets its backup, and none of the real ones goes.
func TestBackupClockSetBack(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Еда", 100))
	daily(t, s, "2026-01-01", "2026-12-20")
	made := folder(t, s.backupDir())
	daily(t, s, "1970-01-01", "1970-01-20")
	wantAll(t, s, "after 20 days in 1970", made)
	daily(t, s, "2026-12-21", "2027-01-31")
	if got := backupsOf(t, s, "1970"); len(got) != 0 {
		t.Errorf("%v still hold the place of a real month", got)
	}
}

// A device that was off for a year keeps the months it has until newer ones take their places.
func TestPruneAfterYearOff(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Еда", 100))
	daily(t, s, "2025-01-01", "2025-12-20")
	daily(t, s, "2026-12-20", "2027-01-07")
	want := []string{"greedster-2025-02-01.db", "greedster-2025-12-01.db", "greedster-2026-12-20.db"}
	wantAll(t, s, "after a year off", want)
	if got := backupsOf(t, s, ""); len(got) != 19 || got[0] != want[0] {
		t.Errorf("%d backups, want 7 days and 12 months: %v", len(got), got)
	}
}

// folder lists the names in dir.
func folder(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, de := range des {
		names = append(names, de.Name())
	}
	return names
}

// failWipe makes a backup of s fail once it is written, before the family code is out of it.
func failWipe(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TRIGGER stuck BEFORE DELETE ON meta BEGIN SELECT RAISE(FAIL, 'wipe refused'); END`); err != nil {
		t.Fatal(err)
	}
}

// A backup that failed leaves nothing behind: it takes room and may still hold the family code.
func TestSnapshotFailedLeavesNothing(t *testing.T) {
	const undo = "undo-2026-12-15-100000.db"
	if path := os.Getenv("GREEDSTER_FULL_DISK"); path != "" { // the child process of "disk full" below
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.snapshot(filepath.Join(s.backupDir(), undo)); err == nil || !strings.Contains(err.Error(), "disk") {
			t.Fatalf("want SQLite's own disk error, got %v", err)
		}
		return
	}
	ledger := func(t *testing.T) *Store {
		s := newNode(t, testKey()).Store
		if _, err := s.SetFamily(testCode); err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Run("disk full", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("no ulimit")
		}
		s := ledger(t)
		e := expense("Еда", 1)
		e.Note = strings.Repeat("n", 4<<20) // past the limit below, and past the page cache: SQLite then leaves its journal too
		mustSave(t, s, e)
		c := exec.Command("sh", "-c", `ulimit -f 400 && exec "$0" -test.run='^TestSnapshotFailedLeavesNothing$'`, os.Args[0])
		c.Env = append(os.Environ(), "GREEDSTER_FULL_DISK="+s.path)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got := folder(t, s.backupDir()); len(got) != 0 {
			t.Fatalf("left %v", got)
		}
	})
	t.Run("wipe", func(t *testing.T) {
		s := ledger(t)
		failWipe(t, s)
		if err := s.snapshot(filepath.Join(s.backupDir(), undo)); err == nil || !strings.Contains(err.Error(), "wipe refused") {
			t.Fatalf("want the wipe's own error, got %v", err)
		}
		if got := folder(t, s.backupDir()); len(got) != 0 {
			t.Fatalf("left %v", got)
		}
	})
	t.Run("rename", func(t *testing.T) {
		s := ledger(t)
		name := filepath.Join(s.backupDir(), undo)
		if err := os.MkdirAll(filepath.Join(name, "x"), 0o700); err != nil { // a folder in the way of the name
			t.Fatal(err)
		}
		if err := s.snapshot(name); err == nil || !strings.Contains(err.Error(), "rename") {
			t.Fatalf("want the rename's own error, got %v", err)
		}
		if got := folder(t, s.backupDir()); !slices.Equal(got, []string{undo}) {
			t.Fatalf("left %v", got)
		}
	})
}

// What a killed app left goes once it is a day old, on tries that make no backup too: the leftover
// may be what fills the disk. A fresh one may be a restore at work, and other files are not ours.
func TestOldUnfinishedBackupsGo(t *testing.T) {
	now := time.Now()
	stay := []string{
		"greedster-2026-12-01.db", "undo-2026-12-01-100000.db", // whole, however old
		"greedster-2026-12-15.db.partial", "greedster-2026-12-15.db.partial-journal",
		"undo-2026-12-15-100000.db.partial", "undo-2026-12-15-100000.db.partial-journal",
		"greedster-2026-99-99.db.partial", "greedster-my-copy.db.partial", "movie.partial", "undo-2026-12-01-100000.db-journal",
	}
	gone := []string{
		"greedster-2026-12-02.db.partial", "greedster-2026-12-02.db.partial-journal",
		"undo-2026-12-02-100000.db.partial", "undo-2026-12-02-100000.db.partial-journal",
		"undo-2026-12-03-100000.db.partial-journal", // alone
		"undo-2027-12-02-100000.db.partial",         // written while the clock ran a year ahead
	}
	for _, c := range []struct {
		name string
		run  func(t *testing.T, s *Store) error
	}{
		{"no entries to back up", func(_ *testing.T, s *Store) error { return s.backup(now) }},
		{"today's backup is there", func(t *testing.T, s *Store) error {
			today := filepath.Join(s.backupDir(), now.Format(dailyName)+".db")
			if err := os.WriteFile(today, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := s.backup(now); err != nil {
				return err
			}
			return os.Remove(today)
		}},
		{"today's backup fails", func(t *testing.T, s *Store) error {
			if _, err := s.SetFamily(testCode); err != nil {
				t.Fatal(err)
			}
			mustSave(t, s, expense("Еда", 1))
			failWipe(t, s)
			if err := s.backup(now); err == nil {
				t.Fatal("the backup was to fail")
			}
			return nil
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newNode(t, testKey()).Store
			if err := os.MkdirAll(s.backupDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, name := range slices.Concat(stay, gone) {
				path, age := filepath.Join(s.backupDir(), name), 25*time.Hour
				if strings.Contains(name, "2026-12-15") {
					age = 23 * time.Hour
				}
				if strings.Contains(name, "2027") {
					age = -365 * 24 * time.Hour
				}
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.run(t, s); err != nil {
				t.Fatal(err)
			}
			want := slices.Sorted(slices.Values(stay))
			if got := folder(t, s.backupDir()); !slices.Equal(got, want) {
				t.Fatalf("kept %v\nwant %v", got, want)
			}
		})
	}
}

// Two devices that restore one backup bring a deleted entry back once, and once more after it is deleted again.
func TestRestoreSameBackupTwice(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	e, err := papa.Store.Save(Entry{Kind: Expense, Date: "2026-12-01", Category: "Еда", Amount: 100, Currency: "RUB", Author: "Папа"})
	if err != nil {
		t.Fatal(err)
	}
	if err := papa.Store.backup(time.Now()); err != nil {
		t.Fatal(err)
	}
	bs, err := papa.Store.Backups(t.Context())
	if err != nil || len(bs) != 1 {
		t.Fatalf("backups: %v, %v", bs, err)
	}
	want := contents(t, papa.Store)
	sync := func() {
		t.Helper()
		if err := mama.SyncWith(t.Context(), serve(t, papa)); err != nil {
			t.Fatal(err)
		}
	}
	restoreBoth := func() {
		t.Helper()
		for _, s := range []*Store{papa.Store, mama.Store} {
			if err := s.Restore(bs[0].Path); err != nil {
				t.Fatal(err)
			}
		}
		sync()
		for _, s := range []*Store{papa.Store, mama.Store} {
			if got := contents(t, s); !slices.Equal(got, want) {
				t.Fatalf("got %v\nwant %v", got, want)
			}
		}
	}
	id := e.ID
	for range 2 { // the second round brings back the entry the first one brought back
		sync()
		if err := papa.Store.Delete(id); err != nil {
			t.Fatal(err)
		}
		sync()
		restoreBoth() // each before the other's restore reaches it
		id = revived(id)
		if es, _ := papa.Store.Entries(); len(es) != 1 || es[0].ID != id {
			t.Fatalf("want the entry under %s: %v", id, es)
		}
	}
}

// A planted backup brings back only entries this version shows: its junk would sync to the family and land in
// everyone's category list. A backup holding an ID and its revived one keeps both, whatever the map order.
func TestRestorePlantedBackup(t *testing.T) {
	s := newNode(t, testKey()).Store
	x := mustSave(t, s, expense("Дом", 200))
	if err := s.Delete(x.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "planted.db")
	p, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	const junk = "BADBADBADBADBADBADBADBADBA"
	var cells []Cell
	add := func(id string, f map[string]string) {
		for k, v := range f {
			cells = append(cells, Cell{Entity: id, Field: k, Value: v, TS: 5, Device: "planter"})
		}
	}
	add(junk, map[string]string{"kind": "expense", "date": "9999-99-99", "category": `=HYPERLINK("evil")`, "amount": "-5", "currency": "rub"})
	add(x.ID, map[string]string{"kind": "expense", "date": "2026-12-02", "category": "Дом", "amount": "200", "currency": "RUB"})
	add(revived(x.ID), map[string]string{"kind": "income", "date": "2026-12-03", "category": "Зарплата", "amount": "999", "currency": "USD"})
	if _, err := p.Merge(cells); err != nil {
		t.Fatal(err)
	}
	p.Close()
	for range 5 { // map order differs run to run; the outcome must not
		if err := s.Restore(path); err != nil {
			t.Fatal(err)
		}
		all, err := s.All()
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(all, func(c Cell) bool { return c.Entity == junk }) {
			t.Fatal("the planted junk entry was written for the family")
		}
		if cats, _ := s.Categories(Expense); !slices.Equal(cats, []string{"Дом"}) {
			t.Fatalf("categories %q", cats)
		}
		es, _ := s.Entries()
		if len(es) != 2 || es[0].Amount != 999 || es[1].Amount != 200 {
			t.Fatalf("want both entries of the backup apart: %+v", es)
		}
	}
}

// A try that made no backup is told, so the app can say so, and so is the next one that worked. An old backup that
// cannot be removed is no reason for alarm: today's is there.
func TestKeepBackupsTellsHowItWent(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Продукты", 1))
	once, cancel := context.WithCancel(t.Context())
	cancel() // each call below makes one try
	var errs []error
	try := func() { s.KeepBackups(once, nil, func(err error) { errs = append(errs, err) }) }

	if err := os.WriteFile(s.backupDir(), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	try()
	if err := os.Remove(s.backupDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.backupDir(), "greedster-2020-01-01.db", "x"), 0o700); err != nil { // not removable, see TestPruneStuck
		t.Fatal(err)
	}
	for d := range 7 {
		if err := os.WriteFile(filepath.Join(s.backupDir(), fmt.Sprintf("greedster-2020-02-0%d.db", d+1)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	try()
	if len(errs) != 2 || errs[0] == nil || errs[1] != nil {
		t.Fatalf("told %v; want an error, then none", errs)
	}
}
