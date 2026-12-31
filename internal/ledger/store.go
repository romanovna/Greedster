// Package ledger keeps family income and expenses in SQLite and syncs them between devices on a LAN.
//
// Data lives in one table of cells (entity, field, value). Every cell carries the time and write session
// of its last write, and the newest write wins per cell, so two people editing different fields
// of one entry both keep their edits. Exchange rates are cells too (entity "rates/<date>"),
// so they travel with the same sync.
package ledger

import (
	"cmp"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const (
	Expense = "expense"
	Income  = "income"
	// RatesFrom is the first date the rate source has data for.
	RatesFrom = "2024-03-06"
)

// Currencies are those an entry can be in. A new one also gets its sign, search words and sums in currencies of internal/ui.
var Currencies = []string{"RUB", "USD", "EUR", "CZK", "THB", "PHP"}

// Entry is one income or expense as the UI sees it.
type Entry struct {
	ID        string
	Kind      string // Expense or Income
	Date      string // calendar date "2006-01-02", no time zone: every device files it under the same month
	Category  string
	Amount    int64 // minor units (kopecks, cents, haléře, satang, centavos)
	Currency  string
	Note      string
	Author    string // name of whoever created it; written once
	Series    string // ID of the entry a monthly series started from, if it is in one (see Repeat)
	Checked   string // "import" when a PDF statement created it; empty for entries typed by hand
	Statement string // which statement entry this one stands for and what that confirmed of it, see stated; empty if none
	Bank      string // the bank's note of the payment this is where Note is a person's: see Update and, for a typed entry, Matched
}

// Cell is the unit of storage and sync.
type Cell struct {
	Entity string `json:"e"`
	Field  string `json:"f"`
	Value  string `json:"v"`
	TS     int64  `json:"t"` // unix ms, see nextTS
	Device string `json:"d"` // the write session that last wrote it; breaks ties on equal TS
}

type Store struct {
	db     *sql.DB
	path   string
	writer string        // stamp of every cell written in this Open, never stored: a database copy gets a different one, so copies never tie
	gen    atomic.Uint64 // counts committed changes of cells, see version
	tree   struct {
		sync.Mutex
		children [256]node
		of       version
		ok       bool
	}
	months struct {
		sync.Mutex
		byPrefix map[string]map[string]Totals
		of       version
	}
}

// version is a state of the cells: what was read at one version, the tree and months above, is good until the next.
// ours counts this Store's commits, others changes when another one commits: a second Greedster on the same folder.
type version struct {
	ours   uint64
	others int64
}

// version is taken before the read it stands for: a change during that read leaves the result stale for the next call.
func (s *Store) version() (version, error) {
	v := version{ours: s.gen.Load()}
	err := s.db.QueryRow(`PRAGMA data_version`).Scan(&v.others)
	return v, err
}

// commit ends a transaction that changed cells, so the sync tree and the months' totals are read anew.
func (s *Store) commit(tx *sql.Tx) error {
	err := tx.Commit()
	s.gen.Add(1) // even on error: a rereading costs time, a stale tree would hold back a sync
	return err
}

const schema = `
CREATE TABLE IF NOT EXISTS cells (
	entity TEXT NOT NULL,
	field  TEXT NOT NULL,
	value  TEXT NOT NULL,
	ts     INTEGER NOT NULL,
	device TEXT NOT NULL,
	PRIMARY KEY (entity, field)
);
CREATE INDEX IF NOT EXISTS cells_field_value ON cells (field, value);
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

// upsertSQL keeps the newest write of a cell, compared by (ts, device).
const upsertSQL = `
INSERT INTO cells (entity, field, value, ts, device) VALUES (?, ?, ?, ?, ?)` + ifNewer

const ifNewer = `
ON CONFLICT (entity, field) DO UPDATE SET value = excluded.value, ts = excluded.ts, device = excluded.device
WHERE (excluded.ts, excluded.device) > (cells.ts, cells.device)`

// notDeleted filters out entities that have ever been deleted: a delete wins over any concurrent edit.
const notDeleted = `entity NOT IN (SELECT entity FROM cells WHERE field = 'deleted' AND value = '1')`

func Open(path string) (*Store, error) {
	// secure_delete: a blanked note or a wiped code is zeroed in the file, not left in a free page.
	db, err := sql.Open("sqlite3", path+"?_secure_delete=FAST")
	if err != nil {
		return nil, err
	}
	// UI and sync goroutines share one connection, so SQLite never answers "database is locked".
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, path: path, writer: rand.Text()}
	id, err := s.Get("device_id")
	if err == nil && id == "" {
		err = s.Set("device_id", rand.Text())
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	// Spares lastTS a scan of all cells. Not in schema: without room for it a ledger still opens, only slower, and the next Open tries again.
	// Last: a damaged ledger that does not open is left as it was.
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS cells_ts ON cells (ts)`)
	s.sealCodes()
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Save writes a local edit and returns the entry with its ID.
// Only fields that changed get a new timestamp, so concurrent edits of other fields survive the merge.
// An edit made in a form goes through Update.
func (s *Store) Save(e Entry) (Entry, error) {
	fields := fieldsOf(e)
	if e.ID == "" {
		e.ID = rand.Text()
		fields["author"] = e.Author
	}
	return e, s.write(e.ID, fields, true)
}

// ErrDeleted refuses an edit of an entry deleted on another device while its form was open.
var ErrDeleted = errors.New("entry was deleted on another device")

// Update writes the fields of a saved entry where e differs from was, the entry as the form showed it.
// Save compares with the stored entry instead, so it would undo an edit that synced in while the form was open.
func (s *Store) Update(was, e Entry) error {
	// The bank's note tells whose payment this is, for the statements to come. A CSV row may look as read too: hence Checked.
	if e.Bank == "" && e.Note != was.Note && was.Checked == "import" && was.NoteAsRead() {
		e.Bank = was.Note
	}
	now, before := fieldsOf(e), fieldsOf(was)
	fields := map[string]string{}
	for f, v := range now {
		if v != before[f] {
			fields[f] = v
		}
	}
	withPairs(fields, now)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := cellsOf(tx, e.ID)
	if err != nil {
		return err
	}
	if cur["deleted"] == "1" {
		return ErrDeleted // in the same transaction: a delete cannot slip in between the check and the write
	}
	ts, err := nextTS(tx)
	if err != nil {
		return err
	}
	return s.writeIn(tx, ts, e.ID, fields, false) // a partner equal to the stored value still needs the new timestamp
}

// pairs are entry fields that mean something only together. A write of one writes the other under the same timestamp,
// so concurrent edits never merge into a new amount in an old currency, or an income in an expense category.
var pairs = [][2]string{{"amount", "currency"}, {"kind", "category"}}

// withPairs adds to changed the partner of each paired field it holds, valued as in all.
func withPairs(changed, all map[string]string) {
	for _, p := range pairs {
		_, a := changed[p[0]]
		_, b := changed[p[1]]
		if !a && !b {
			continue
		}
		for _, f := range p {
			if v, ok := all[f]; ok {
				changed[f] = v
			}
		}
	}
}

// Delete marks an entry deleted on every device and blanks its other fields, so its amount and note
// stop travelling with every sync and sitting in every new backup. There is no undelete.
func (s *Store) Delete(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts, err := nextTS(tx)
	if err != nil {
		return err
	}
	cur, err := cellsOf(tx, id)
	if err != nil {
		return err
	}
	fields := map[string]string{"deleted": "1"}
	for f := range cur {
		if f != "deleted" {
			fields[f] = ""
		}
	}
	for f, v := range fields {
		if _, err := tx.Exec(upsertSQL, id, f, v, ts, s.writer); err != nil {
			return err
		}
	}
	if err := s.forget(tx); err != nil {
		return err
	}
	return s.commit(tx)
}

// write stores fields of one entity under one fresh timestamp. With onlyChanged it skips fields whose value is already stored.
func (s *Store) write(entity string, fields map[string]string, onlyChanged bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts, err := nextTS(tx)
	if err != nil {
		return err
	}
	return s.writeIn(tx, ts, entity, fields, onlyChanged)
}

// writeIn is write within tx at ts, stamped with this Open's write session; it commits tx only if a field changed.
func (s *Store) writeIn(tx *sql.Tx, ts int64, entity string, fields map[string]string, onlyChanged bool) error {
	cur := map[string]string{}
	var err error
	if onlyChanged {
		if cur, err = cellsOf(tx, entity); err != nil {
			return err
		}
	}
	wrote := false
	for f, v := range fields {
		if old, ok := cur[f]; ok && old == v {
			continue
		}
		if _, err := tx.Exec(upsertSQL, entity, f, v, ts, s.writer); err != nil {
			return err
		}
		wrote = true
	}
	if !wrote {
		return nil // every sync marks the device seen: nothing new must not cost a rereading of the tree
	}
	return s.commit(tx)
}

// maxTS is the highest timestamp a cell may carry, about the year 33658: near MaxInt64, last+1 would overflow and every
// later edit would lose. It does not move with this device's clock: devices of a family that answer differently about
// one cell end up with different entries.
const maxTS = 1_000_000_000_000_000

// errNoTS: at maxTS a write would lose to the cell already there without a word, and above it no peer takes it.
var errNoTS = errors.New("no timestamp is left for this change: the family's data already holds the highest one")

// maxAhead is how far past the newest timestamp seen nextTS follows the clock.
const maxAhead = 30 * 24 * int64(time.Hour/time.Millisecond)

// nextTS gives a write a timestamp above every one seen, so a peer with a fast clock cannot shadow newer local edits.
// It follows the wall clock, but at most maxAhead past the newest timestamp seen: a clock set years ahead
// must not take the family's timestamps there, and older versions of the app refuse a cell further ahead of them.
// A device's first write has only the clock to go by, wherever that is; its mark can do without (see markSeen).
func nextTS(tx *sql.Tx) (int64, error) {
	last, err := lastTS(tx)
	if err == nil && last >= maxTS {
		err = errNoTS
	}
	now := time.Now().UnixMilli()
	if last < maxAhead {
		return max(last+1, now), err // nothing seen yet that went by a clock, at most entries with generatedTS: only the clock to go by
	}
	return max(last+1, min(now, last+maxAhead)), err
}

const lastTSSQL = `SELECT COALESCE(MAX(ts), 0) FROM cells`

func lastTS(tx *sql.Tx) (int64, error) {
	var last int64
	err := tx.QueryRow(lastTSSQL).Scan(&last)
	return last, err
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// deviceID reads this device's stable ID in tx: it keys only the device registry, never cell stamps,
// which go by write session; Merge rotates it in tx when a copy of this database wins our seen cell.
func deviceID(tx *sql.Tx) (string, error) {
	id, err := get(tx, "device_id")
	if err == nil && id == "" {
		err = errors.New("no device id") // a cell stamped with none is dropped by every peer
	}
	return id, err
}

func cellsOf(q querier, entity string) (map[string]string, error) {
	rows, err := q.Query(`SELECT field, value FROM cells WHERE entity = ?`, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var f, v string
		if err := rows.Scan(&f, &v); err != nil {
			return nil, err
		}
		out[f] = v
	}
	return out, rows.Err()
}

// Merge applies cells from a peer and returns how many changed here.
// Cells of unknown fields are kept, so a newer app version can add fields without breaking older ones.
// A cell above maxTS is refused for good.
func (s *Store) Merge(in []Cell) (changed int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := deviceID(tx)
	if err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(upsertSQL)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	cloned, matches := false, false
	for _, c := range in {
		if c.Entity == "" || c.Field == "" || c.Device == "" || c.TS > maxTS {
			continue
		}
		res, err := stmt.Exec(c.Entity, c.Field, c.Value, c.TS, c.Device)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		// Only seen decides a copy: name and seen carry separate stamps, so checking every field could
		// rotate both copies and leave a ghost; seen is one (ts, writer) order, so exactly the older rotates.
		if n > 0 && c.Entity == "device/"+id && c.Field == "seen" {
			cloned = true
		}
		if n > 0 && (c.Field == "deleted" || c.Field == "statement" || c.Field == "bank" || strings.HasPrefix(c.Field, matchField)) {
			matches = true
		}
		changed += int(n)
	}
	if changed == 0 {
		return 0, nil // a peer hands back what it was just sent: that must not cost a rereading of the tree
	}
	if matches {
		if err := s.addLost(tx); err != nil {
			return 0, err
		}
	}
	if cloned {
		// Another device runs on a copy of this database and won our registry entry: take a new stable ID
		// in this transaction; cell stamps are write sessions, so nothing needs restamping to converge.
		if _, err := tx.Exec(`UPDATE meta SET value = ? WHERE key = 'device_id'`, rand.Text()); err != nil {
			return 0, err
		}
	}
	return changed, s.commit(tx)
}

func isDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// isCurrency checks the form, not the list: a newer version may add a currency, and its entries must still show.
func isCurrency(s string) bool {
	return len(s) == 3 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

// All returns every cell: this is what a peer receives.
func (s *Store) All() ([]Cell, error) {
	return allCells(s.db, "ORDER BY entity, field")
}

// allCells returns the cells of db in the order given, those read before an error along with it.
func allCells(db *sql.DB, order string) ([]Cell, error) {
	rows, err := db.Query(`SELECT entity, field, value, ts, device FROM cells ` + order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cell
	for rows.Next() {
		var c Cell
		if err := rows.Scan(&c.Entity, &c.Field, &c.Value, &c.TS, &c.Device); err != nil {
			return out, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// HasContent reports whether the ledger holds anything besides exchange rates and the device registry.
func (s *Store) HasContent() (bool, error) {
	var any bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM cells WHERE entity NOT GLOB 'rates/*' AND entity NOT GLOB 'device/*')`).Scan(&any)
	return any, err
}

// Month returns the live entries dated under a month ("2006-01") or a whole year ("2006"), in the order of Entries.
func (s *Store) Month(month string) ([]Entry, error) { return entries(s.db, month+"-*") }

// Entries returns every live entry, newest date first and, within a day, the last filed under it first.
func (s *Store) Entries() ([]Entry, error) { return entries(s.db, "*") }

// Count returns how many live entries there are without reading them, ones this version cannot show included.
func (s *Store) Count() (int, error) { return countEntries(s.db) }

func countEntries(q rowQuerier) (int, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM cells WHERE field = 'date' AND ` + notDeleted + ` AND ` + isEntry).Scan(&n)
	return n, err
}

// entries returns the live entries whose date matches a GLOB pattern, in the order of Entries. Not LIKE,
// here and in other queries: it takes any case, so an index cannot narrow it down and it reads every date, or every cell.
func entries(q querier, datePattern string) ([]Entry, error) {
	rows, err := q.Query(`SELECT entity, field, value, ts FROM cells
		WHERE entity IN (SELECT entity FROM cells WHERE field = 'date' AND value GLOB ?) AND `+notDeleted, datePattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]map[string]string{}
	filed := map[string]int64{} // when each got its date: an edit of the rest does not move it, and imported and monthly ones, at generatedTS, go last
	for rows.Next() {
		var id, f, v string
		var ts int64
		if err := rows.Scan(&id, &f, &v, &ts); err != nil {
			return nil, err
		}
		if byID[id] == nil {
			byID[id] = map[string]string{}
		}
		byID[id][f] = v
		if f == "date" {
			filed[id] = ts
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Entry
	for id, f := range byID {
		if e, ok := entryOf(id, f); ok {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(filed[b.ID], filed[a.ID]), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// entryOf is the entry with fields f, and whether it is one this version shows.
func entryOf(id string, f map[string]string) (Entry, bool) {
	amount, ok := entryAmount(id, f)
	e := Entry{ID: id, Kind: f["kind"], Date: f["date"], Category: f["category"], Amount: amount,
		Currency: f["currency"], Note: f["note"], Author: f["author"], Series: f["series"], Checked: f["checked"], Statement: f["statement"], Bank: f["bank"]}
	if e.Matched() {
		var payment map[string]string
		_ = json.Unmarshal([]byte(f[matchField+e.StatementID()]), &payment) // a broken peer's tells nothing
		e.Bank = payment["note"]
	}
	return e, ok
}

// entryAmount returns the amount of an entry with fields f, and whether it is one this version shows.
func entryAmount(id string, f map[string]string) (int64, bool) {
	amount, err := strconv.ParseInt(f["amount"], 10, 64)
	if err != nil || amount <= 0 || amount > maxAmount || !IsID(id) || !isDate(f["date"]) || !isCurrency(f["currency"]) {
		return 0, false // incomplete or corrupt: never show half an entry, nor a formula a spreadsheet would run from the CSV
	}
	// A kind a newer version added: counting it as an expense would skew every total.
	return amount, f["kind"] == Expense || f["kind"] == Income
}

// Device is a family device as the family knows it from its device/<id> cells: who uses it and the last day it synced.
type Device struct{ Name, Seen string }

// Devices lists the family's devices other than this one. A device writes its own cells, so the day shown
// is the last one its news reached this device, through any device in between.
func (s *Store) Devices() ([]Device, error) {
	rows, err := s.db.Query(`SELECT entity, field, value FROM cells WHERE entity GLOB 'device/*'
		AND entity != 'device/' || (SELECT value FROM meta WHERE key = 'device_id')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]map[string]string{}
	for rows.Next() {
		var id, f, v string
		if err := rows.Scan(&id, &f, &v); err != nil {
			return nil, err
		}
		if byID[id] == nil {
			byID[id] = map[string]string{}
		}
		byID[id][f] = v
	}
	var out []Device
	for _, f := range byID {
		if isDate(f["seen"]) {
			out = append(out, Device{Name: f["name"], Seen: f["seen"]})
		}
	}
	slices.SortFunc(out, func(a, b Device) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Seen, b.Seen)) })
	return out, rows.Err()
}

// markSeen tells the family that this device synced on today ("2006-01-02"), under the name it signs entries with.
// Once a day at most: an unchanged cell is not written again.
func (s *Store) markSeen(today string) error {
	name, err := s.Get("name")
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := deviceID(tx)
	if err != nil {
		return err
	}
	last, err := lastTS(tx)
	if err != nil {
		return err
	}
	// A device that joins marks itself before it gets the family's cells. A clock set to 2100 would take the family there
	// for good, and no other device writes this mark: it needs no clock to win.
	ts := last + 1
	if last >= maxAhead {
		if ts, err = nextTS(tx); err != nil {
			return err
		}
	}
	return s.writeIn(tx, ts, "device/"+id, map[string]string{"name": name, "seen": today}, true) // the stable ID keys the entry; writeIn stamps it with the writer
}

// Rates returns units of each currency per 1 USD on a date: USD alone if not fetched yet.
func (s *Store) Rates(date string) (map[string]float64, error) {
	rows, err := s.db.Query(`SELECT field, value FROM cells WHERE entity = ?`, "rates/"+date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{"USD": 1}
	for rows.Next() {
		var c, v string
		if err := rows.Scan(&c, &v); err != nil {
			return nil, err
		}
		if r, err := strconv.ParseFloat(v, 64); err == nil && saneRate(r) {
			out[c] = r // else left out: the day counts as without rates, as when the rate is missing
		}
	}
	return out, rows.Err()
}

// lastRate is the last sane rate of currency c out on or before date, 0 if none: a stored 0 or a poisoned value is
// passed over, so a currency the source dropped keeps its last real rate.
func (s *Store) lastRate(date, c string) (float64, error) {
	if c == "USD" {
		return 1, nil
	}
	// +field keeps SQLite walking the primary key back from date instead of sorting every stored rate of c.
	rows, err := s.db.Query(`SELECT value FROM cells WHERE entity >= 'rates/' AND entity <= ? AND +field = ?
		ORDER BY entity DESC`, "rates/"+date, c)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		if r, err := strconv.ParseFloat(v, 64); err == nil && saneRate(r) {
			return r, nil
		}
	}
	return 0, rows.Err()
}

// saneRate bounds units of a currency per 1 USD (KWD 0.3 … IRR 10^6), so NaN, Inf or 1e-300
// from a broken peer or the rate source never reaches the totals.
func saneRate(v float64) bool { return v > 1e-4 && v < 1e7 }

func (s *Store) SaveRates(date string, perUSD map[string]float64) error {
	fields := map[string]string{}
	for c, v := range perUSD {
		fields[c] = strconv.FormatFloat(v, 'g', -1, 64)
	}
	return s.write("rates/"+date, fields, true) // a date asked again for a currency added later keeps its other cells as they are
}

// MissingRates lists dates of live entries that the source can answer for and that lack the main currency's rate, which
// every conversion needs, or the rate of an entry's currency. A currency added to Currencies so gets rates on dates that
// have the others; one not in the list, from a newer version, is left to that version to fetch.
func (s *Store) MissingRates() ([]string, error) {
	main, err := s.MainCurrency()
	if err != nil {
		return nil, err
	}
	if main == "USD" || !slices.Contains(Currencies, main) { // FetchRates gives no rate of it, so the day would be asked for ever: RUB stands for it
		main = "RUB"
	}
	args := []any{RatesFrom, main}
	for _, c := range Currencies {
		args = append(args, c)
	}
	rows, err := s.db.Query(`SELECT DISTINCT value FROM cells e
		WHERE field = 'date' AND value >= ? AND `+notDeleted+` AND `+isEntry+`
		AND (NOT EXISTS (SELECT 1 FROM cells r WHERE r.entity = 'rates/' || e.value AND r.field = ?)
			OR EXISTS (SELECT 1 FROM cells c WHERE c.entity = e.entity AND c.field = 'currency'
				AND c.value != 'USD' AND c.value IN (?`+strings.Repeat(",?", len(Currencies)-1)+`)
				AND NOT EXISTS (SELECT 1 FROM cells r WHERE r.entity = 'rates/' || e.value AND r.field = c.value)))
		ORDER BY value`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Money is a sum shown in both report currencies: the main one and USD.
type Money struct{ Main, USD float64 }

func (m *Money) add(o Money) { m.Main += o.Main; m.USD += o.USD }

type Totals struct {
	Income, Expense   Money
	Incomes, Expenses map[string]Money // by category
	Missing           int              // entries the sums in Main leave out: no rate for their date yet
	MissingUSD        int              // entries the sums in USD leave out: those and the ones in the main currency without a rate
	Own               map[string]Sums  // by currency as entered, entries without a rate too
	Guess             Guess            // in the main currency, entries without a rate too
}

// Sums are what came in and went out in one currency, in minor units.
type Sums struct{ Income, Expense int64 }

// Guess is income and expense in the main currency with an entry whose date has no rate yet at the last one out before
// it, as a rule a day or two older, for the hamster that cannot wait for it; Unrated are those without any rate before either.
type Guess struct {
	Income, Expense float64
	Unrated         int
}

// Add counts o, such as another month, into the sums in both currencies and what they leave out.
func (t *Totals) Add(o Totals) {
	t.Income.add(o.Income)
	t.Expense.add(o.Expense)
	t.Missing += o.Missing
	t.MissingUSD += o.MissingUSD
	for _, by := range []struct {
		to   *map[string]Money
		from map[string]Money
	}{{&t.Incomes, o.Incomes}, {&t.Expenses, o.Expenses}} {
		if *by.to == nil {
			*by.to = map[string]Money{}
		}
		for c, m := range by.from {
			sum := (*by.to)[c]
			sum.add(m)
			(*by.to)[c] = sum
		}
	}
}

// Of returns the total and the by-category sums of one kind: Expense or Income.
func (t Totals) Of(kind string) (Money, map[string]Money) {
	if kind == Income {
		return t.Income, t.Incomes
	}
	return t.Expense, t.Expenses
}

// Months returns the Totals of each month ("2006-01") that has live entries dated under prefix, such as a year "2006".
// They are counted once per change of cells and shared by every caller, so callers only read them.
func (s *Store) Months(prefix string) (map[string]Totals, error) {
	s.months.Lock()
	defer s.months.Unlock()
	now, err := s.version()
	if err != nil {
		return nil, err
	}
	if s.months.byPrefix == nil || s.months.of != now {
		s.months.byPrefix, s.months.of = map[string]map[string]Totals{}, now
	}
	if out, ok := s.months.byPrefix[prefix]; ok {
		return out, nil
	}
	es, err := s.Month(prefix)
	if err != nil {
		return nil, err
	}
	byMonth := map[string][]Entry{}
	for _, e := range es {
		m := e.Date[:min(len(e.Date), 7)] // a malformed date from a peer must not panic
		byMonth[m] = append(byMonth[m], e)
	}
	out := map[string]Totals{}
	for m, es := range byMonth {
		if out[m], err = s.Totals(es); err != nil {
			return nil, err
		}
	}
	s.months.byPrefix[prefix] = out
	return out, nil
}

// Totals converts entries to the main currency and USD at the rate of each entry's date; Own and Guess count those
// without one too, and the sums in the main currency those entered in it.
func (s *Store) Totals(entries []Entry) (Totals, error) {
	t := Totals{Incomes: map[string]Money{}, Expenses: map[string]Money{}, Own: map[string]Sums{}}
	worths, err := s.Worths(entries)
	if err != nil {
		return t, err
	}
	for i, e := range entries {
		w, own := worths[i], t.Own[e.Currency]
		total, by, guess := &t.Expense, t.Expenses, &t.Guess.Expense
		if e.Kind == Income {
			own.Income += e.Amount
			total, by, guess = &t.Income, t.Incomes, &t.Guess.Income
		} else {
			own.Expense += e.Amount
		}
		t.Own[e.Currency] = own
		*guess += w.Guess
		if w.USD == 0 {
			t.MissingUSD++
		}
		if w.Main == 0 {
			t.Missing++
			if w.Guess == 0 {
				t.Guess.Unrated++
			}
			continue
		}
		total.add(w.Money)
		c := by[e.Category]
		c.add(w.Money)
		by[e.Category] = c
	}
	return t, nil
}

// Worth is what one entry comes to at the rate of its date, 0 in a currency while that has no rate; an entry in the main
// currency needs none for that. Guess is in the main currency too, for one without a rate at the last one out before its
// date, 0 if there is none.
type Worth struct {
	Money
	Guess float64
}

// Worths returns what each of entries comes to.
func (s *Store) Worths(entries []Entry) ([]Worth, error) {
	main, err := s.MainCurrency()
	if err != nil {
		return nil, err
	}
	out := make([]Worth, len(entries))
	rates := map[string]map[string]float64{}
	last := map[[2]string]float64{} // s.lastRate by date and currency: a month's entries share a few dates
	before := func(date, c string) (float64, error) {
		k := [2]string{date, c}
		if r, ok := last[k]; ok {
			return r, nil
		}
		r, err := s.lastRate(date, c)
		last[k] = r
		return r, err
	}
	for i, e := range entries {
		r, ok := rates[e.Date]
		if !ok {
			if r, err = s.Rates(e.Date); err != nil {
				return nil, err
			}
			rates[e.Date] = r
		}
		amount, w := float64(e.Amount)/100, &out[i]
		switch {
		case r[e.Currency] > 0 && r[main] > 0:
			w.USD = amount / r[e.Currency]
			w.Main = w.USD * r[main]
		case e.Currency == main:
			w.Main = amount
		default:
			m, err := before(e.Date, main)
			if err != nil {
				return nil, err
			}
			c, err := before(e.Date, e.Currency)
			if err != nil {
				return nil, err
			}
			if m > 0 && c > 0 {
				w.Guess = amount / c * m
			}
			continue
		}
		w.Guess = w.Main
	}
	return out, nil
}

// Family returns this device's family code, or "" before it joins a family.
func (s *Store) Family() (string, error) { return s.secret("family") }

// Key returns the sync key of the family saved by SetFamily, or nil if none is set yet.
func (s *Store) Key() ([]byte, error) {
	code, err := s.Family()
	if err != nil || code == "" {
		return nil, err
	}
	return lanKey(code)
}

// fileKey returns the key of the family's files.
func (s *Store) fileKey() ([]byte, error) {
	code, err := s.Family()
	if err == nil && code == "" {
		err = errNoKey
	}
	if err != nil {
		return nil, err
	}
	return fileKey(code)
}

// SetFamily joins the family of code, as typed or pasted, and returns its sync key.
func (s *Store) SetFamily(code string) ([]byte, error) {
	code, err := CleanFamilyCode(code)
	if err != nil {
		return nil, err
	}
	key, err := lanKey(code)
	if err != nil {
		return nil, err
	}
	old, _, err := s.code() // devices on a lost one hear a bare refusal
	if err != nil {
		return nil, err
	}
	if old != "" && old != code {
		if err := s.keepOldKey(old, key); err != nil {
			return nil, err
		}
	}
	return key, s.setSecret("family", code)
}

// keepOldKey remembers the LAN key of old, the code replaced by the one of key, for QuietDays in meta "was"
// ("hex-key day" a line), so devices still on it hear why they are refused (Home.Formers). The key, not the code:
// it serves the LAN only, and no other key derives from it.
func (s *Store) keepOldKey(old string, key []byte) error {
	oldKey, err := lanKey(old)
	if err != nil {
		return err
	}
	lines, err := s.oldKeys()
	if err != nil {
		return err
	}
	lines = slices.DeleteFunc(lines, func(l string) bool {
		k, _, _ := strings.Cut(l, " ")
		return k == hex.EncodeToString(oldKey) || k == hex.EncodeToString(key)
	})
	return s.setSecret("was", strings.Join(append(lines, hex.EncodeToString(oldKey)+" "+time.Now().Format(time.DateOnly)), "\n"))
}

// oldKeys returns the lines of meta "was" still within QuietDays, and drops the rest from it: a week means a week.
func (s *Store) oldKeys() ([]string, error) {
	was, err := s.secret("was")
	if errors.Is(err, ErrCodeLost) {
		return nil, nil // lost with the code
	}
	if err != nil || was == "" {
		return nil, err
	}
	all := strings.Split(was, "\n")
	fresh := slices.DeleteFunc(slices.Clone(all), func(l string) bool { _, day, _ := strings.Cut(l, " "); _, ok := farewellUntil(day); return !ok })
	if len(fresh) < len(all) {
		err = s.setSecret("was", strings.Join(fresh, "\n"))
	}
	return fresh, err
}

// settings is the entity of what a family sets once for all its devices.
const settings = "settings"

// Title returns the name the family gave its ledger, or "" before it gives one.
func (s *Store) Title() (string, error) { return setting(s.db, "name") }

// setting reads a field of settings, "" while the family has not set it.
func setting(q rowQuerier, field string) (string, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM cells WHERE entity = ? AND field = ?`, settings, field).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetTitle names the family's ledger on every device of the family.
func (s *Store) SetTitle(name string) error {
	return s.write(settings, map[string]string{"name": name}, true)
}

// mainField is not "currency": readable takes one without an "amount" beside it for half of an entry's pair and drops it.
const mainField = "main"

// MainCurrency returns the currency the family counts its totals in: RUB until it picks one, or while a broken peer's
// value is there.
func (s *Store) MainCurrency() (string, error) {
	c, err := setting(s.db, mainField)
	if !isCurrency(c) {
		c = "RUB"
	}
	return c, err
}

// SetMainCurrency picks the currency of the totals on every device of the family.
func (s *Store) SetMainCurrency(c string) error {
	return s.write(settings, map[string]string{mainField: c}, true)
}

// goals is the entity of the savings goals: the month one was picked in ("2006-01") → a whole percent of income. Each
// holds until the month of the next, so a new goal leaves the months before it as they were judged.
const goals = "goals"

// Goal returns the share of its income, in percent, the family means to save in month: 20 until it picks one. The
// 50/30/20 rule puts a fifth of income into savings.
func (s *Store) Goal(month string) (int, error) {
	picked, err := cellsOf(s.db, goals)
	goal, since := 20, ""
	for m, v := range picked {
		_, noMonth := time.Parse("2006-01", m) // from a broken peer or a newer version, like the percents left out
		g, noNumber := strconv.Atoi(v)
		if noMonth == nil && noNumber == nil && g >= 1 && g <= 100 && since < m && m <= month {
			goal, since = g, m
		}
	}
	return goal, err
}

// SetGoal picks the share to save from month until that of a later pick, on every device of the family.
func (s *Store) SetGoal(month string, percent int) error {
	return s.write(goals, map[string]string{month: strconv.Itoa(percent)}, true)
}

// Get reads a setting of this device in this ledger. They are never synced.
func (s *Store) Get(key string) (string, error) { return get(s.db, key) }

func get(q rowQuerier, key string) (string, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) Set(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
