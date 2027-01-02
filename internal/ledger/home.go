package ledger

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// LeaveDays is how long a ledger stays at least on a device that left it, so joining again with its code brings it back whole.
const LeaveDays = 30

// QuietDays is how long a family device may stay away before the family hears it has not synced for a while.
// A device that moved on from a family says why to its devices as long: after, that line tells them.
const QuietDays = 7

// ErrAlreadyIn: the device is in the ledger of that code already.
var ErrAlreadyIn = errors.New("already in this ledger")

// Home is where a device keeps its ledgers, a folder each under dir/ledgers with its backups, and device.db with
// what belongs to the device whatever ledger is on screen: language, typed peer addresses, the ledger open last.
// Ledgers and the methods that change it run on the UI goroutine only; settings may be read and set from any.
type Home struct {
	dir     string
	db      *sql.DB
	Ledgers []*Store        // the ledgers the device is in, in folder order
	left    map[*Store]bool // left within LeaveDays; Left has them in order
	Failed  []*FailedLedger // the ledgers that did not open, or are damaged inside and have a backup to come back from
	// SettingsLost: device.db was damaged or empty beside ledgers, and this start made a new one.
	SettingsLost bool
}

// FailedLedger is a ledger that did not open, and why; one damaged inside counts as such, see load. Its folder, backups and
// all, stays as it is until BringBack.
type FailedLedger struct {
	Err    error
	folder string
}

const (
	dbName      = "greedster.db"
	readyName   = dbName + ".new"             // a backup about to take the place of a damaged database, whole under this name
	damagedName = "damaged-2006-01-02-150405" // a damaged database set aside
	damagedEnd  = ".damaged"                  // damaged settings set aside
)

// dbEnds are what SQLite adds to a database's name for the files it keeps beside it; the first is the database itself.
var dbEnds = []string{"", "-journal", "-wal", "-shm"}

// rename is os.Rename; tests swap it to fail or end the app between two steps.
var rename = os.Rename

// OpenHome opens the device's settings and ledgers, and deletes the ledgers whose LeaveDays are over, see CountLeft.
// Damaged settings are set aside for new ones: they hold no entries, and must not keep the families from opening.
// A device in no ledger gets a blank one, without a code, for its first-run settings.
// A ledger that does not open is one of Failed. With no other to show, Ledgers is empty: a blank one, or only ones the
// device left, would read as everything lost.
func OpenHome(dir string) (*Home, error) {
	if err := os.MkdirAll(filepath.Join(dir, "ledgers"), 0o700); err != nil {
		return nil, err
	}
	names, err := os.ReadDir(filepath.Join(dir, "ledgers"))
	if err != nil {
		return nil, err
	}
	settings := filepath.Join(dir, "device.db")
	// Else it is a new device, or ledgers put in by hand. Only the one set aside is there if a start was cut short.
	had := len(names) > 0 && slices.ContainsFunc([]string{settings, settings + damagedEnd}, func(path string) bool { _, err := os.Stat(path); return err == nil })
	db, anew, err := openSettings(settings, had)
	if Damaged(err) {
		if err = setAside(settings); err == nil {
			db, anew, err = openSettings(settings, had)
		}
	}
	if err != nil {
		return nil, err
	}
	h := &Home{dir: dir, db: db, left: map[*Store]bool{}, SettingsLost: had && anew}
	for _, n := range names {
		if err == nil && n.IsDir() {
			err = h.load(filepath.Join(dir, "ledgers", n.Name()))
		}
	}
	if err == nil {
		err = h.dropBlanks(nil)
	}
	if err == nil && len(h.Ledgers)+len(h.Failed) == 0 {
		_, err = h.create()
	}
	if err != nil {
		h.Close()
		return nil, err
	}
	return h, nil
}

// openSettings opens the device's settings at path and says whether it had to make them anew. In place of lost ones (had)
// the app's lock is on from the first: nobody knows whether it was, and one question too many is better than the entries
// open to anyone.
func openSettings(path string, had bool) (db *sql.DB, anew bool, err error) {
	db, err = sql.Open("sqlite3", path)
	if err != nil {
		return nil, false, err
	}
	db.SetMaxOpenConns(1)
	err = db.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = 'meta')`).Scan(&anew)
	if err == nil && anew {
		lock := map[bool]string{true: `INSERT OR IGNORE INTO meta VALUES ('lock', 'on');`}[had]
		_, err = db.Exec(`BEGIN; CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL); ` + lock + ` COMMIT`)
	}
	if err == nil {
		if whole := checkWhole(db); Damaged(whole) { // any other error, as of a locked one, says nothing of its pages
			err = whole
		}
	}
	if err != nil {
		db.Close()
		return nil, false, err
	}
	return db, anew, nil
}

// setAside renames the damaged settings at path, over ones set aside before. The database goes last: cut short, the next
// start finds it damaged again.
func setAside(path string) error {
	for _, end := range slices.Backward(dbEnds) {
		if err := rename(path+end, path+damagedEnd+end); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// load opens the ledger in folder, or notes in Failed why it does not open. One whose LeaveDays are over is deleted instead.
// One that opens but is damaged inside is Failed only with a backup to come back from: without one, the entries that can
// still be read are all there is. One the device left is not checked: nobody misses it, and the start after ComeBack does.
func (h *Home) load(folder string) error {
	var s *Store
	err := finishSwap(folder)
	if err == nil {
		db := filepath.Join(folder, dbName)
		readThrough(db)
		s, err = Open(db)
	}
	if err != nil {
		h.Failed = append(h.Failed, &FailedLedger{err, folder})
		return nil
	}
	left, err := s.Get("left")
	gone, gerr := s.Get("gone")
	heard, herr := h.Get("heard")
	switch {
	case err != nil:
		s.Close()
		h.Failed = append(h.Failed, &FailedLedger{err, folder})
	case left != "" && errors.Join(gerr, herr) == nil && gone != "" && gone <= heard: // on an error it only stays longer
		_ = h.drop(s) // or the next start does: it must not keep the others from opening
	case left != "":
		h.left[s] = true
	default:
		if err := checkWhole(s.db); Damaged(err) { // any other error, as of a locked one, says nothing of its pages
			f := &FailedLedger{err, folder}
			if _, _, ok := f.LastBackup(context.Background()); ok {
				s.Close()
				h.Failed = append(h.Failed, f)
				return nil
			}
		}
		h.Ledgers = append(h.Ledgers, s)
	}
	return nil
}

// dropBlanks deletes blank ledgers beside others: an Add cut short, or a first run that went back to a ledger it had left.
// One whose folder holds backups stays, listed without a name: the family lost its database, not its backups.
// A device in no ledger keeps one blank for its first-run settings, unless one failed to open, see OpenHome. keep, if any,
// stays whatever is in it.
func (h *Home) dropBlanks(keep *Store) error {
	var blanks []*Store
	for _, s := range h.Ledgers {
		b, err := s.blank()
		if err != nil {
			return err
		}
		if b && s != keep {
			blanks = append(blanks, s)
		}
	}
	if len(blanks) > 0 && len(blanks) == len(h.Ledgers) && len(h.Failed) == 0 {
		blanks = blanks[1:]
	}
	for _, b := range blanks {
		h.Ledgers = slices.DeleteFunc(h.Ledgers, func(x *Store) bool { return x == b })
		_ = h.drop(b) // or the next start does, as in load
	}
	return nil
}

// drop closes s and deletes its folder, backups and all. The database goes last: if the rest cannot be deleted, it still
// says that the device left.
func (h *Home) drop(s *Store) error {
	s.Close()
	folder := filepath.Dir(s.path)
	des, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, de := range des {
		if !strings.HasPrefix(de.Name(), dbName) {
			if err := os.RemoveAll(filepath.Join(folder, de.Name())); err != nil {
				return err
			}
		}
	}
	return os.RemoveAll(folder)
}

// blank reports whether s has neither a code, even a lost one, nor cells, nor files beside it: a ledger nobody has written to yet.
func (s *Store) blank() (bool, error) {
	code, lost, err := s.code()
	if err != nil || code != "" || lost || s.hasFiles() {
		return false, err
	}
	var any bool
	err = s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM cells)`).Scan(&any)
	return !any, err
}

// hasFiles reports whether s's folder holds more than its database, such as backups. Without a code, s then stands for
// a family whose database was lost: Open made a new one in its place.
func (s *Store) hasFiles() bool {
	db := filepath.Base(s.path)
	des, err := os.ReadDir(filepath.Dir(s.path))
	return err != nil || slices.ContainsFunc(des, func(de os.DirEntry) bool {
		end, own := strings.CutPrefix(de.Name(), db)
		return !own || !slices.Contains(dbEnds, end)
	})
}

// create makes a blank ledger in a folder of its own.
func (h *Home) create() (*Store, error) {
	folder := filepath.Join(h.dir, "ledgers", rand.Text())
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	s, err := Open(filepath.Join(folder, dbName))
	if err != nil {
		return nil, err
	}
	h.Ledgers = append(h.Ledgers, s)
	return s, nil
}

// Add puts the device in the ledger of code, as typed or pasted: the one here that lost this code, back in it whole if it
// left within LeaveDays, otherwise in a ledger without a code yet (a blank one, or one of v0.1.0 put in by hand) or a new one.
// Beside others, one with backups is a family's that lost its database, and whose code this is nobody can tell: it gets one
// in its settings.
// It returns the ledger and its sync key.
func (h *Home) Add(code string) (*Store, []byte, error) {
	code, err := CleanFamilyCode(code)
	if err != nil {
		return nil, nil, err
	}
	var own, free *Store
	for _, s := range h.Ledgers {
		c, lost, err := s.code()
		has, herr := s.HasCode(code)
		switch {
		case err != nil || herr != nil:
			return nil, nil, cmp.Or(err, herr)
		case has && !lost:
			return nil, nil, ErrAlreadyIn
		case has:
			own = s
		case c == "" && !lost && free == nil && (len(h.Ledgers)+len(h.Failed) == 1 || !s.hasFiles()):
			free = s
		}
	}
	for _, l := range h.Left() {
		has, err := l.Store.HasCode(code)
		if own != nil || err == nil && !has {
			continue
		}
		if err == nil {
			err = h.ComeBack(l.Store)
		}
		if err != nil {
			return nil, nil, err
		}
		own = l.Store
	}
	s := cmp.Or(own, free)
	if s == nil {
		if s, err = h.create(); err != nil {
			return nil, nil, err
		}
	}
	key, err := s.SetFamily(code)
	return s, key, err
}

// ComeBack puts the device back in s, a ledger it left within LeaveDays, whole; one that lost its database or its code has
// none to Add it by. ErrAlreadyIn: another ledger here has taken its code since.
func (h *Home) ComeBack(s *Store) error {
	if !h.left[s] {
		return errors.New("only a ledger left can come back")
	}
	code, _, err := s.code()
	for _, x := range h.Ledgers {
		c, _, cerr := x.code()
		if err = errors.Join(err, cerr); err == nil && c != "" && c == code {
			err = ErrAlreadyIn
		}
	}
	if err == nil {
		err = errors.Join(s.Set("gone", ""), s.Set("left", ""))
	}
	if err != nil {
		return err
	}
	delete(h.left, s)
	h.Ledgers = append(h.Ledgers, s)
	_ = h.dropBlanks(s) // a first run that came back to its old ledger needs no blank one; one left behind goes at the next start
	return nil
}

// Apart reports whether o looks like another family's ledger than s: it has entries, and no write is in both. A cell reaches
// other ledgers, by a sync, a copy or a backup, with the random ID of the write session that made it, so two families that
// began apart have none in common, even with one statement imported into both. Neither have two ledgers of one family that
// has not synced both yet. One without entries tells nothing.
func (s *Store) Apart(o *Store) (bool, error) {
	n, err := o.Count()
	if err != nil || n == 0 {
		return false, err
	}
	const sessions = `SELECT DISTINCT device FROM cells`
	ours, err := s.set(sessions)
	theirs, oerr := o.set(sessions)
	for id := range theirs {
		if ours[id] {
			return false, nil
		}
	}
	err = errors.Join(err, oerr)
	return err == nil, err
}

// Covers reports whether o can go without a loss once Absorb took it in: every entry alive in it is alive in s, which a
// deleted one would not be. One without entries may still have them in its backups.
func (s *Store) Covers(o *Store) (bool, error) {
	const alive = `SELECT entity FROM cells WHERE field = 'date' AND ` + notDeleted + ` AND ` + isEntry
	ours, err := s.set(alive)
	theirs, oerr := o.set(alive)
	if err = errors.Join(err, oerr); err != nil {
		return false, err
	}
	for id := range theirs {
		if !ours[id] {
			return false, nil
		}
	}
	return len(theirs) > 0 || !o.hasFiles(), nil
}

// set is what a query of one column finds.
func (s *Store) set(query string) (map[string]bool, error) {
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		found[v] = true
	}
	return found, rows.Err()
}

// Absorb takes in the cells of left, another ledger of s's family on this device, as a sync would, but for left's own line in
// the device registry: it would pass for one more device that has the entries.
func (s *Store) Absorb(left *Store) error {
	id, err := left.Get("device_id")
	if err != nil {
		return err
	}
	cells, err := left.All()
	if err != nil {
		return err
	}
	_, err = s.Merge(slices.DeleteFunc(cells, func(c Cell) bool { return c.Entity == "device/"+id }))
	return err
}

// LastBackup finds the whole backup with entries and the family's newest state that a damaged ledger can come back from, and
// the family's name in it. A backup's own name does not tell: the clock may have run ahead when it was made.
// There is none for one that did not open for another reason: its database may be whole. It reads backups through until
// ctx is done, so it is not for the UI goroutine.
func (f *FailedLedger) LastBackup(ctx context.Context) (b Backup, title string, ok bool) {
	if !Damaged(f.Err) {
		return b, "", false
	}
	bs, _ := backupFilesIn(filepath.Join(f.folder, "backups")) // on error none, as with no folder
	type state struct {
		Backup
		newest, sum int64
	}
	var states []state
	for _, b := range bs {
		if ctx.Err() != nil {
			break
		}
		st := state{Backup: b}
		if db, err := openUnchecked(b.Path); err == nil {
			// In one database a cell's timestamp only grows and no cell goes, whatever the clock says. The sum tells apart
			// states with one newest timestamp: an import and a rename need not raise it. On an error the backup goes last.
			_ = db.QueryRow(`SELECT MAX(ts), SUM(ts) FROM cells`).Scan(&st.newest, &st.sum)
			db.Close()
		}
		states = append(states, st)
	}
	slices.SortStableFunc(states, func(a, b state) int { // stable: of equal ones the latest name first, as backupFilesIn has them
		return cmp.Or(cmp.Compare(b.newest, a.newest), cmp.Compare(b.sum, a.sum))
	})
	for _, st := range states {
		if ctx.Err() != nil {
			break
		}
		b := st.Backup
		readThrough(b.Path)
		db, err := openBackup(b.Path)
		if err != nil {
			continue
		}
		b.Entries, err = countEntries(db)
		if err == nil {
			title, err = setting(db, "name")
		}
		db.Close()
		if err == nil && b.Entries > 0 { // an undo backup may be of a ledger that had lost its database
			return b, title, true
		}
	}
	return Backup{}, "", false
}

// Ready writes the backup at path beside f's damaged database, with what can still be read of that, for BringBack to put in
// its place. It changes nothing else and may take long, so it is not for the UI goroutine.
func (f *FailedLedger) Ready(path string) error {
	db, err := openBackup(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA query_only = OFF`); err != nil { // it refuses VACUUM INTO too, which leaves the backup itself alone
		return err
	}
	ready := filepath.Join(f.folder, readyName)
	if err := snapshot(db, ready); err != nil {
		return err
	}
	return rescue(filepath.Join(f.folder, dbName), ready)
}

// rescue adds to the ready backup what can still be read of the damaged database, as a sync would: a damaged one takes no
// more backups, so the last may be old.
func rescue(damaged, ready string) error {
	if unfinished(damaged) {
		return nil
	}
	cells := readable(damaged)
	if len(cells) == 0 {
		return nil
	}
	s, err := Open(ready)
	if err != nil {
		return err
	}
	id, err := s.Get("device_id")
	for _, c := range cells {
		if err == nil && c.Entity == "device/"+id && c.TS <= maxTS { // ahead of Merge, which would take it for another device's on a copy
			_, err = s.db.Exec(upsertSQL, c.Entity, c.Field, c.Value, c.TS, c.Device)
		}
	}
	if err == nil {
		_, err = s.Merge(cells)
	}
	return errors.Join(err, s.Close())
}

// unfinished reports whether SQLite's own files lie beside the damaged database at path: the start could not roll them back,
// and reading it would try again and change what is to be set aside.
func unfinished(path string) bool {
	return slices.ContainsFunc(dbEnds[1:], func(end string) bool { _, err := os.Lstat(path + end); return err == nil })
}

// codeIn returns the family code that the damaged database at path still holds whole, or "". None of a family the device
// left: coming back to that takes the phone's owner.
func codeIn(path string) string {
	if unfinished(path) {
		return ""
	}
	db, err := openUnchecked(path)
	if err != nil {
		return ""
	}
	defer db.Close()
	var v string
	_ = db.QueryRow(`SELECT value FROM meta NOT INDEXED WHERE key = 'family'
		AND NOT EXISTS (SELECT 1 FROM meta NOT INDEXED WHERE key = 'left' AND value != '')`).Scan(&v)
	v, _ = unsealed(v)
	code, _ := CleanFamilyCode(v) // its checksum finds a changed letter
	return code
}

// BringBack puts the backup that Ready wrote in the place of f's damaged database, sets that aside in the same folder, and
// opens the ledger. Backups hold no code: it is the one the damaged database still gives, or none, and then the family's
// settings ask for it. On an error the damaged database is where it was and f stays in Failed.
func (h *Home) BringBack(f *FailedLedger) (*Store, error) {
	db := filepath.Join(f.folder, dbName)
	code := codeIn(db)
	for _, s := range slices.Concat(h.Ledgers, slices.Collect(maps.Keys(h.left))) {
		if has, err := s.HasCode(code); err != nil || has {
			code = "" // typed in anew since, for a ledger of its own
		}
	}
	if ready := filepath.Join(f.folder, readyName); code != "" { // before the swap: after a crash nothing would look for it
		if _, err := os.Stat(ready); err != nil { // Open would make a blank one
			return nil, err
		}
		s, err := Open(ready)
		if err == nil {
			_, err = s.SetFamily(code)
			err = errors.Join(err, s.Close())
		}
		if err != nil {
			return nil, err
		}
	}
	undo, err := swap(f.folder)
	if err != nil {
		return nil, err
	}
	s, err := Open(db)
	if err != nil {
		undo()
		return nil, err
	}
	h.Failed = slices.DeleteFunc(h.Failed, func(x *FailedLedger) bool { return x == f })
	h.Ledgers = append(h.Ledgers, s)
	_ = h.dropBlanks(s) // as in ComeBack
	return s, nil
}

// swap sets folder's database aside under a dated name and puts the backup ready beside it in its place. The database goes
// first and SQLite's files beside it after it: a journal left there would be rolled into the backup. So a database still
// in place means that nothing has happened yet, and one missing beside a ready backup that finishSwap has the rest to do.
// On an error, and by undo, everything goes back where it was.
func swap(folder string) (undo func(), err error) {
	db, ready := filepath.Join(folder, dbName), filepath.Join(folder, readyName)
	fi, err := os.Stat(ready)
	if err != nil {
		return nil, err
	}
	aside := filepath.Join(folder, fi.ModTime().Format(damagedName)+".db") // the same name if a crash cuts it in two
	var moved [][2]string
	undo = func() {
		for _, m := range slices.Backward(moved) {
			if rename(m[1], m[0]) != nil {
				return // the ready backup or the one in place is there for the next start
			}
		}
		if _, err := os.Lstat(db); err == nil { // else it is all there is for the next start
			_ = os.Remove(ready)
		}
	}
	move := func(from, to string) error {
		if _, err := os.Lstat(from); err != nil {
			return err
		}
		if _, err := os.Lstat(to); err == nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrExist} // Rename would overwrite it
		}
		err := rename(from, to)
		if err == nil {
			moved = append(moved, [2]string{from, to})
		}
		return err
	}
	for _, end := range dbEnds {
		if err := move(db+end, aside+end); err != nil && !errors.Is(err, os.ErrNotExist) {
			undo()
			return nil, err
		}
	}
	syncDir(folder) // or a power cut might keep only the next rename, over the damaged database
	if err := move(ready, db); err != nil {
		undo()
		return nil, err
	}
	syncDir(folder) // before anything is written to it
	return undo, nil
}

// finishSwap does the rest of a swap that a crash cut short once the damaged database was aside: Open would make a blank
// one in its place. A ready backup beside a database is of a swap that never began, and goes: it only takes room.
func finishSwap(folder string) error {
	ready := filepath.Join(folder, readyName)
	_, err := os.Lstat(filepath.Join(folder, dbName))
	switch {
	case err == nil:
		for _, end := range []string{"", "-journal", ".partial", ".partial-journal"} { // what rescue and snapshot leave unfinished
			_ = os.Remove(ready + end)
		}
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if _, err := os.Lstat(ready); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	_, err = swap(folder)
	return err
}

// Leave takes the device out of s's ledger: it is gone from Ledgers now and from the device after LeaveDays, see CountLeft,
// unless ComeBack or Add brings it back. Leaving the last ledger leaves a blank one for the first-run settings.
func (h *Home) Leave(s *Store) error {
	err := s.Set("gone", "") // first: an older version of the app comes back without it, and that day may be over
	if err == nil {
		err = s.Set("left", time.Now().Format(time.DateOnly))
	}
	if err != nil {
		return err
	}
	h.Ledgers = slices.DeleteFunc(h.Ledgers, func(x *Store) bool { return x == s })
	h.left[s] = true
	if len(h.Ledgers) == 0 {
		_, err = h.create()
	}
	return err
}

// CountLeft counts LeaveDays for the ledgers left, with today ("2006-01-02") by the rate source's clock, not the device's:
// wrong once, that would take a family with its backups at once. They run from the first day the source tells after
// leaving, and the first start after it told the last one deletes the ledger.
func (h *Home) CountLeft(today string) error {
	if len(h.left) == 0 {
		return nil
	}
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return err
	}
	errs := []error{h.Set("heard", today)}
	for s := range h.left {
		gone, err := s.Get("gone")
		if err == nil && gone == "" {
			err = s.Set("gone", t.AddDate(0, 0, LeaveDays).Format(time.DateOnly))
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Forget deletes s, a ledger the device left, now rather than after LeaveDays: its code goes with it, so only the
// family's other devices can bring its entries back.
func (h *Home) Forget(s *Store) error {
	if !h.left[s] {
		return errors.New("only a ledger left can be forgotten")
	}
	delete(h.left, s)
	return h.drop(s)
}

// LeftLedger is a ledger the device left lately: on disk until Gone ("2006-01-02") at least, and ComeBack brings it back.
type LeftLedger struct {
	Store *Store
	Gone  string
}

// Left lists the ledgers the device left within LeaveDays, latest first: ComeBack needs no code typed.
func (h *Home) Left() []LeftLedger {
	var ls []LeftLedger
	for s := range h.left {
		gone, _ := s.Get("gone")
		if gone == "" { // not counted yet: by this device's clock
			day, _ := s.Get("left") // read when it was loaded or left
			d, _ := time.ParseInLocation(time.DateOnly, day, time.Local)
			gone = d.AddDate(0, 0, LeaveDays).Format(time.DateOnly)
		}
		ls = append(ls, LeftLedger{s, gone})
	}
	slices.SortFunc(ls, func(a, b LeftLedger) int {
		return cmp.Or(strings.Compare(b.Gone, a.Gone), strings.Compare(a.Store.path, b.Store.path))
	})
	return ls
}

// Former is a family this device was in within QuietDays: the device took a new code for it since, or left it.
// LAN.SetFormers takes them, so devices still on that code hear why they are refused.
type Former struct {
	store *Store
	left  bool
	key   []byte
	until time.Time
}

// Formers lists the families this device was in within QuietDays.
func (h *Home) Formers() []Former {
	var fs []Former
	add := func(s *Store, key []byte, day string, left bool) {
		if until, ok := farewellUntil(day); ok && len(key) == 32 {
			fs = append(fs, Former{s, left, key, until})
		}
	}
	for _, s := range h.Ledgers {
		was, _ := s.oldKeys() // best effort: without them a device on the old code hears a bare refusal
		for _, l := range was {
			k, day, _ := strings.Cut(l, " ")
			key, _ := hex.DecodeString(k)
			add(s, key, day, false)
		}
	}
	for s := range h.left {
		day, _ := s.Get("left")
		key, _ := s.Key() // none without a code: no device can ask for it
		add(s, key, day, true)
	}
	return fs
}

// farewellUntil is when a family moved on from on day ("2006-01-02") stops hearing why, and whether that is still ahead.
func farewellUntil(day string) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, day, time.Local)
	until := d.AddDate(0, 0, QuietDays)
	return until, err == nil && time.Now().Before(until)
}

// Opened returns the ledger on screen last time, or the first one. One without a code, as of a family that lost its
// database, only when no other has one: it opens on the first-run settings, which nothing closes. A lost code is still one.
func (h *Home) Opened() *Store {
	id, _ := h.Get("open")
	coded := slices.DeleteFunc(slices.Clone(h.Ledgers), func(s *Store) bool { c, err := s.Family(); return err == nil && c == "" })
	for _, s := range coded {
		if filepath.Base(filepath.Dir(s.path)) == id {
			return s
		}
	}
	return append(coded, h.Ledgers...)[0]
}

// SetOpened remembers the ledger on screen for the next start.
func (h *Home) SetOpened(s *Store) error { return h.Set("open", filepath.Base(filepath.Dir(s.path))) }

// Peers returns the addresses typed in by hand, one per line in settings.
func (h *Home) Peers() []string {
	v, _ := h.Get("peers")
	return strings.Fields(v)
}

// Get reads a setting of the device.
func (h *Home) Get(key string) (string, error) {
	var v string
	err := h.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (h *Home) Set(key, value string) error {
	_, err := h.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Close closes device.db and every ledger.
func (h *Home) Close() error {
	errs := []error{h.db.Close()}
	for _, s := range h.Ledgers {
		errs = append(errs, s.Close())
	}
	for s := range h.left {
		errs = append(errs, s.Close())
	}
	return errors.Join(errs...)
}
