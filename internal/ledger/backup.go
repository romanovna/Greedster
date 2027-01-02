package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattn/go-sqlite3"
)

const (
	dailyName = "greedster-2006-01-02"
	undoName  = "undo-2006-01-02-150405" // taken right before a restore
)

// Backup is one copy of the database in the backups folder next to it.
type Backup struct {
	Path  string
	Taken time.Time // the day for a daily backup, the second for an undo backup
	Undo  bool      // the state right before a restore: restoring it undoes that restore
	// Entries the backup holds, deleted ones not counted: a date alone hides a backup taken before the family's entries arrived.
	Entries int
}

// ErrBadBackup is what a restore answers for a file that is gone or is not a whole Greedster database.
var ErrBadBackup = errors.New("not a whole Greedster database")

// ErrRestart: the database is damaged and there is a whole backup of it, which only the next start offers to come back from.
var ErrRestart = errors.New("the database is damaged, the next start brings it back")

// KeepBackups backs the database up once a day until ctx is done. It tells tried how each try went, nil when today's
// backup is there or there is nothing to back up, and tries again an hour later or when nudged.
func (s *Store) KeepBackups(ctx context.Context, now *Nudge, tried func(error)) {
	every(ctx, time.Hour, now, func() { tried(s.Backup()) })
}

// Backup takes today's backup unless there is one already.
func (s *Store) Backup() error { return s.backup(time.Now()) }

func (s *Store) backupDir() string { return filepath.Join(filepath.Dir(s.path), "backups") }

func (s *Store) backup(now time.Time) error {
	pruneUnfinished(s.backupDir(), now) // before the backup, not in prune after it: a leftover may be what fills the disk
	name := filepath.Join(s.backupDir(), now.Format(dailyName)+".db")
	if _, err := os.Stat(name); err == nil {
		return nil
	}
	// With its indexes built anew (finishBackup) a backup of a damaged database passes for whole with the damage in it, and as
	// the newest it is what the family would come back from. Only with no other is it better than none.
	if err := checkWhole(s.db); err != nil {
		if _, _, ok := (&FailedLedger{err, filepath.Dir(s.path)}).LastBackup(context.Background()); ok {
			return errors.Join(ErrRestart, err)
		}
		if !Damaged(err) { // says nothing of its pages
			return err
		}
	}
	// An empty backup is worth nothing, and kept as the month's backup for a year it would let a restore wipe the family.
	if es, err := s.Entries(); err != nil || len(es) == 0 {
		return err
	}
	if err := s.snapshot(name); err != nil {
		return err
	}
	_ = prune(s.backupDir(), now) // today's backup is there; an old one that stays only takes room until tomorrow's prune
	return nil
}

func (s *Store) snapshot(name string) error { return snapshot(s.db, name) }

// execer is a *sql.DB or the one connection of it that a restore holds.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// snapshot writes a consistent copy of the database db is open on to name: whole, or not under that name at all.
func snapshot(db execer, name string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	tmp := name + ".partial"
	_ = os.Remove(tmp) // left by a crash midway; VACUUM INTO refuses an existing file
	// A failed one takes room and may still hold the family code; after the rename there is nothing to remove.
	defer func() {
		_ = os.Remove(tmp)
		_ = os.Remove(tmp + "-journal")
	}()
	if _, err := db.ExecContext(context.Background(), "VACUUM INTO ?", tmp); err != nil {
		return err
	}
	if err := finishBackup(tmp); err != nil {
		return err
	}
	// VACUUM INTO does not fsync, and a dated name must only ever point at a whole file. Windows syncs only a file open for writing.
	f, err := os.OpenFile(tmp, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	syncDir(filepath.Dir(name)) // before a restore commits
	return nil
}

// syncDir puts the renames in dir on disk, which btrfs may hold back; Windows cannot sync a directory.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// finishBackup wipes the family code, and the keys of those it replaced, from a fresh backup: backups pile up and travel
// with the system's own, and any of them would let its finder sync with the family and open its files. One put back in
// place by hand asks for the code again. The day the device left goes too: a ledger put back with it would be deleted by it.
// VACUUM INTO copies damage as it is, and openBackup would refuse that backup when it is needed. So the indexes are built
// anew, and with a damaged row the backup fails now. The wipe finds its rows by an index, so it goes before and after that.
func finishBackup(path string) error {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // the pragmas hold per connection
	const wipe = `DELETE FROM meta WHERE key IN ('family', 'was', 'left', 'gone');`
	// secure_delete zeroes the deleted bytes; no journal, so no file ever holds the old page (an unfinished backup is thrown away anyway).
	_, err = db.Exec(`PRAGMA secure_delete = ON; PRAGMA journal_mode = OFF;` + wipe + `REINDEX;` + wipe)
	if err == nil {
		err = checkWhole(db)
	}
	return err
}

// prune keeps the 7 newest daily backups and, of those before them, the first backup of each of the 12 newest months,
// so a bug noticed weeks later still has a backup from before it. The clock may be wrong, so it counts backups, not days
// back from now, and one dated after today takes no place: it goes once the 7 days and 12 months are all there.
// Of the undo backups it keeps the 3 newest and any younger than 30 days, so the state before a series of tried
// restores is not lost at once.
func prune(dir string, now time.Time) error {
	names, err := filepath.Glob(filepath.Join(dir, "greedster-????-??-??.db"))
	if err != nil {
		return err
	}
	slices.Sort(names) // the date in the name sorts them oldest first
	tomorrow, _ := slices.BinarySearch(names, filepath.Join(dir, now.AddDate(0, 0, 1).Format(dailyName)+".db"))
	names, ahead := names[:tomorrow], names[tomorrow:]
	var gone, months []string
	month := ""
	for _, n := range names[:max(len(names)-7, 0)] {
		if m := filepath.Base(n)[len("greedster-"):][:7]; m != month {
			month = m
			months = append(months, n)
		} else {
			gone = append(gone, n)
		}
	}
	gone = append(gone, months[:max(len(months)-12, 0)]...)
	if len(months) >= 12 {
		gone = append(gone, ahead...)
	}
	var errs []error // a backup that cannot be removed (open in another program on Windows) must not keep the rest
	for _, n := range gone {
		errs = append(errs, os.Remove(n))
	}
	undos, err := filepath.Glob(filepath.Join(dir, "undo-????-??-??-??????.db"))
	if err != nil {
		return err
	}
	slices.Sort(undos) // the time in the name sorts them oldest first
	cutoff := now.AddDate(0, 0, -30).Format(undoName)
	for _, n := range undos[:max(len(undos)-3, 0)] {
		if filepath.Base(n) < cutoff {
			errs = append(errs, os.Remove(n))
		}
	}
	return errors.Join(errs...)
}

// pruneUnfinished removes what a killed app or a power cut left of a backup: snapshot had no chance to.
// Only a day later, as a fresh one may belong to a restore at work. One that cannot be removed waits for the next try.
func pruneUnfinished(dir string, now time.Time) {
	des, _ := os.ReadDir(dir) // no folder before the first backup
	for _, de := range des {
		name, ok := strings.CutSuffix(strings.TrimSuffix(de.Name(), "-journal"), ".db.partial")
		_, notDaily := time.Parse(dailyName, name)
		_, notUndo := time.Parse(undoName, name)
		if !ok || notDaily != nil && notUndo != nil {
			continue // not a name snapshot writes under
		}
		// Abs: one written while the clock ran ahead would otherwise stay until that day comes.
		if f, err := de.Info(); err == nil && f.Mode().IsRegular() && now.Sub(f.ModTime()).Abs() > 24*time.Hour {
			_ = os.Remove(filepath.Join(dir, de.Name()))
		}
	}
}

// Backups lists the backups, newest first. Once ctx is done it ends with ctx's error, after the backup at hand.
func (s *Store) Backups(ctx context.Context) ([]Backup, error) {
	bs, err := s.backupFiles()
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, b := range bs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if b.Entries, err = countBackup(b.Path); err != nil {
			continue // a broken or planted file cannot be restored anyway
		}
		out = append(out, b)
	}
	return out, nil
}

// backupFiles lists the files in the backups folder named as backups, newest first, without opening them.
func (s *Store) backupFiles() ([]Backup, error) { return backupFilesIn(s.backupDir()) }

func backupFilesIn(dir string) ([]Backup, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.db"))
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, n := range names {
		base := strings.TrimSuffix(filepath.Base(n), ".db")
		b := Backup{Path: n}
		if b.Taken, err = time.ParseInLocation(dailyName, base, time.Local); err != nil {
			if b.Taken, err = time.ParseInLocation(undoName, base, time.Local); err != nil {
				continue
			}
			b.Undo = true
		}
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Backup) int { return b.Taken.Compare(a.Taken) })
	return out, nil
}

// Restore brings the entries of the whole family back to a backup, as new edits that sync like any other:
// entries added since get deleted, marked so that an import can bring them back (undoneField), changed fields get
// their old values, and deleted entries come back under revived IDs, because a delete is permanent. Months the app added
// to a series that runs in the backup stay, as the backup's entries have them. A category nobody chose, neither in the backup
// nor since, stays nobody's choice (AutoFiled). Rates, the rules of monthly entries and entities of newer versions are left alone.
// The state before is saved as an undo backup first, so a restore can itself be undone. None of a damaged database: the next
// start brings that back, and would take the undo backup for its newest whole one (see backup).
func (s *Store) Restore(path string) error {
	was, err := readForRestore(path)
	if err != nil {
		return err
	}
	if err := checkWhole(s.db); Damaged(err) {
		return errors.Join(ErrRestart, err)
	} else if err != nil {
		return err
	}
	old, oldAuto := was.cells, was.unchosen
	// The store's one connection, held until the commit: an entry synced in after the undo backup would be deleted
	// below as added since, and be in no backup. VACUUM INTO cannot run inside the transaction.
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := snapshot(conn, filepath.Join(s.backupDir(), time.Now().Format(undoName)+".db")); err != nil {
		return err
	}
	tx, err := conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := entryCells(tx)
	if err != nil {
		return err
	}
	curAuto, err := unchosen(tx)
	if err != nil {
		return err
	}
	fresh, err := nextTS(tx)
	if err != nil {
		return err
	}
	put := func(id, f, v string, ts int64) error {
		_, err := tx.Exec(upsertSQL, id, f, v, ts, s.writer)
		return err
	}
	// Where each entry of the backup goes, worked out before any delete: an entry already brought back lives under
	// an ID the backup does not hold, and the loop below would delete it as added since.
	// In ID order, skipping IDs taken: a backup holding both an ID and its revived one keeps two entries, the same on every device.
	to, back := map[string]string{}, map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		if _, ok := entryAmount(id, old[id]); !ok || old[id]["deleted"] == "1" {
			continue // a planted backup's junk would sync to the family and land in its category list
		}
		at := id
		for cur[at]["deleted"] == "1" || back[at] {
			at = revived(at)
		}
		to[id], back[at] = at, true
	}
	until := time.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	for _, f := range cur {
		if isDate(f["date"]) {
			until = max(until, f["date"]) // the clock may be years behind; one ahead adds nothing, as only months held here stay
		}
	}
	for m := range months(was.entries, was.rules, until) {
		if old[m.ID] != nil {
			continue
		}
		at, err := monthAt(tx, cur, m.ID)
		if err != nil {
			return err
		}
		if at != "" {
			old[m.ID], to[m.ID], back[at] = imported(m), at, true
		}
	}
	for id, f := range cur {
		if back[id] {
			continue
		}
		if f["deleted"] != "1" {
			for _, k := range []string{"deleted", undoneField} {
				if err := put(id, k, "1", fresh); err != nil {
					return err
				}
			}
		}
		for k, v := range f {
			if v != "" && strings.HasPrefix(k, matchField) { // or addLost would add a payment the restore took away
				if err := put(id, k, "", fresh); err != nil {
					return err
				}
			}
		}
	}
	for was, id := range to {
		f := old[was]
		changed := map[string]string{} // nothing when another device brought the entry back already
		for k, v := range f {
			if c, ok := cur[id][k]; !ok || c != v {
				changed[k] = v
			}
		}
		for k, v := range cur[id] {
			if _, ok := f[k]; !ok && v != "" && (k == "statement" || strings.HasPrefix(k, matchField)) {
				changed[k] = "" // its payment came with an import the restore undoes, so the next import must see it as new
			}
		}
		withPairs(changed, f)
		filed := fresh
		if ts, ok := oldAuto[was]; ok { // ByApp in either case, or the next start would file the entry again (AsImported)
			if now, ok := curAuto[id]; ok && now+1 < chosenTS {
				filed = max(ts, now+1)
			} else if _, ok := cur[id]["category"]; !ok {
				filed = max(ts, generatedTS+1)
			}
		}
		for k, v := range changed {
			ts := fresh
			if k == "kind" || k == "category" {
				ts = filed
			}
			if err := put(id, k, v, ts); err != nil {
				return err
			}
		}
	}
	return s.commit(tx)
}

// forRestore is what Restore reads of a backup.
type forRestore struct {
	cells    map[string]map[string]string // of every entry, by ID
	unchosen map[string]int64
	entries  []Entry
	rules    map[string]rule
}

func readForRestore(path string) (c forRestore, err error) {
	db, err := openBackup(path)
	if err != nil {
		return c, err
	}
	defer db.Close()
	if c.cells, err = entryCells(db); err != nil {
		return c, err
	}
	if c.unchosen, err = unchosen(db); err != nil {
		return c, err
	}
	if c.entries, err = entries(db, "*"); err != nil {
		return c, err
	}
	c.rules, err = rules(db)
	return c, err
}

// monthAt returns the ID a month of a series that runs in the backup has after a restore, "" for none. The app would add the
// month to the backup, but adds none twice (Repeat), so nothing else would fill the hole: it stays if it is in cur, the
// entries here, and comes back if a restore took it away. Not one a person deleted, nor one matched with a payment that
// can come back with its statement and would count beside it.
func monthAt(q rowQuerier, cur map[string]map[string]string, id string) (string, error) {
	at := id
	for cur[at]["deleted"] == "1" && cur[revived(at)] != nil {
		at = revived(at)
	}
	month := cur[at]
	if month == nil {
		return "", nil // Repeat has not added it yet
	}
	if month["statement"] != "" {
		if payment, err := place(q, Entry{Statement: month["statement"]}.StatementID()); payment != "" || err != nil {
			return "", err
		}
	}
	if month["deleted"] != "1" {
		return at, nil
	}
	return place(q, id)
}

// undoneField is "1" on an entry a restore deleted as added since its backup: no person chose to be without it. A person may
// have deleted it on another device, before or after, unheard of here: that blanked its fields, and a blank one of those
// every entry has makes the delete theirs. Frozen once shipped.
const undoneField = "undone"

// place returns the ID an import may add the entry id under, "" for none: it is here, or a person deleted it. One that
// a restore took away goes where Restore and Revive would put it, so devices that do either apart end up with one entry.
func place(q rowQuerier, id string) (string, error) {
	for {
		var held, undone bool
		if err := q.QueryRow(`SELECT COUNT(*) > 0, TOTAL(value = '1' AND field IN ('deleted', ?2)) = 2
			AND TOTAL(value = '' AND field IN ('kind', 'date', 'amount', 'currency')) = 0
			FROM cells WHERE entity = ?1`, id, undoneField).Scan(&held, &undone); err != nil {
			return "", err
		}
		switch {
		case !held:
			return id, nil
		case !undone:
			return "", nil
		}
		id = revived(id)
	}
}

// revived is the ID a deleted entry comes back under. Every device derives the same one, so two devices that bring
// one entry back make one entry; an ID deleted in its turn comes back as revived of that ID.
func revived(id string) string {
	sum := sha256.Sum256([]byte("revived " + id))
	return idEncoding.EncodeToString(sum[:16])
}

// readThrough reads the file at path once, so SQLite finds it in memory: a check of the whole database asks for its pages
// out of order, which from the disk takes ten times as long. Only while nothing here has it open: on Linux closing a
// file drops this process's locks on it, SQLite's too.
func readThrough(path string) {
	if f, err := os.Open(path); err == nil { // on an error SQLite says what is wrong
		_, _ = io.Copy(io.Discard, f)
		f.Close()
	}
}

// checkWhole reads the whole database through. Its error is Damaged if it is not as SQLite wrote it. Not quick_check, which
// takes half the time but does not compare the indexes with their table: a changed digit of a sum is whole to it.
func checkWhole(db rowQuerier) error {
	var found string
	err := db.QueryRow(`PRAGMA integrity_check(1)`).Scan(&found)
	if err == nil && found != "ok" {
		err = sqlite3.ErrCorrupt
	}
	return err
}

// openBackup opens a backup for reading only, and only a whole Greedster database: anyone can drop a file into the backups folder.
func openBackup(path string) (*sql.DB, error) {
	db, err := openUnchecked(path)
	if err != nil {
		return nil, err
	}
	if err := checkWhole(db); err != nil {
		db.Close()
		return nil, errors.Join(ErrBadBackup, err)
	}
	return db, nil
}

// openUnchecked is openBackup of a backup whose pages may be damaged.
func openUnchecked(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, errors.Join(ErrBadBackup, err) // sql.Open would create an empty database there
	}
	db, err := sql.Open("sqlite3", path+"?_query_only=1")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // the pragma holds per connection
	var kind string
	_, err = db.Exec(`PRAGMA trusted_schema = OFF`) // no functions with side effects run from the backup's own schema
	if err == nil {
		// A view could hand Restore any rows, or endless ones, and a trigger copy the family code into a cell. The app makes neither.
		err = db.QueryRow(`SELECT type FROM sqlite_schema WHERE name = 'cells' AND NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE type IN ('view', 'trigger'))`).Scan(&kind)
	}
	if err == nil && kind != "table" {
		err = ErrBadBackup
	}
	if err != nil {
		db.Close()
		return nil, errors.Join(ErrBadBackup, err)
	}
	return db, nil
}

// readable returns the cells of the database at path that can still be read: from either end up to a damaged page. An amount
// without its currency, or a kind without its category, stays out: beside it the backup may hold what it does not belong to.
func readable(path string) []Cell {
	db, err := openUnchecked(path)
	if err != nil {
		return nil
	}
	defer db.Close()
	cells, err := allCells(db, "NOT INDEXED ORDER BY rowid")
	if err != nil {
		more, _ := allCells(db, "NOT INDEXED ORDER BY rowid DESC")
		cells = append(cells, more...)
	}
	// The app shows a cell under the entity and field its index has, so one changed in the table alone is still right there.
	byIndex, _ := allCells(db, "INDEXED BY sqlite_autoindex_cells_1 ORDER BY entity, field")
	known, got := map[string]bool{}, map[[2]string]bool{}
	cells = slices.DeleteFunc(cells, notText)
	for _, c := range cells {
		known[c.Entity], known[c.Field], got[[2]string{c.Entity, c.Field}] = true, true, true
	}
	for _, c := range slices.DeleteFunc(byIndex, notText) {
		// Nothing else from there: if the index is what is damaged, it may name a cell that never was or point at another one.
		if k := [2]string{c.Entity, c.Field}; known[c.Entity] && known[c.Field] && !got[k] {
			cells, got[k] = append(cells, c), true
		}
	}
	return slices.DeleteFunc(cells, func(c Cell) bool {
		return slices.ContainsFunc(pairs, func(p [2]string) bool {
			i := slices.Index(p[:], c.Field)
			return i >= 0 && !got[[2]string{c.Entity, p[1-i]}]
		})
	})
}

// notText reports a cell that JSON would send with another value than is kept here.
func notText(c Cell) bool { return !utf8.ValidString(c.Entity + c.Field + c.Value + c.Device) }

// countBackup is Store.Count of a backup.
func countBackup(path string) (int, error) {
	db, err := openBackup(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	return countEntries(db)
}

// entryCells returns the fields of every entry, deleted ones included, by entry ID.
func entryCells(q querier) (map[string]map[string]string, error) {
	rows, err := q.Query(`SELECT entity, field, value FROM cells`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var id, f, v string
		if err := rows.Scan(&id, &f, &v); err != nil {
			return nil, err
		}
		if !IsID(id) {
			continue
		}
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][f] = v
	}
	return out, rows.Err()
}
