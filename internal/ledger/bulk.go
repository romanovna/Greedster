package ledger

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// fieldsOf encodes an entry's editable fields as cell values. Author is left out: it is written once, on creation.
func fieldsOf(e Entry) map[string]string {
	f := map[string]string{
		"kind": e.Kind, "date": e.Date, "category": e.Category, "amount": strconv.FormatInt(e.Amount, 10),
		"currency": e.Currency, "note": e.Note,
	}
	if e.Series != "" {
		f["series"] = e.Series
	}
	if e.Checked != "" {
		f["checked"] = e.Checked
	}
	if e.Statement != "" {
		f["statement"] = e.Statement
	}
	if e.Bank != "" && !e.Matched() {
		f["bank"] = e.Bank
	}
	return f
}

// stated is the field "statement" of e once the statement entry with this ID confirms it: the ID, then what was
// confirmed. A later import knows by the ID that the statement entry is in already.
func stated(id string, e Entry) string {
	return fmt.Sprintf("%s %s %s %d %s", id, e.Date, e.Kind, e.Amount, e.Currency)
}

// StatementID is the ID of the statement entry e stands for, "" if none.
func (e Entry) StatementID() string {
	id, _, _ := strings.Cut(e.Statement, " ")
	return id
}

// PaymentID is the ID that e, the entry of a statement's payment, has in the statement: its own is another once it came back
// after a restore. Any other entry has only its own, also one typed by hand and matched with a payment.
func (e Entry) PaymentID() string {
	payment := e.StatementID()
	for id, n := payment, 0; id != "" && n < 100; id, n = revived(id), n+1 { // more restores than anyone makes
		if id == e.ID {
			return payment
		}
	}
	return e.ID
}

// Matched reports whether e was typed by hand and stands for a payment of a statement since (confirm). What the bank
// says of that payment is in e's field "match/<payment ID>".
func (e Entry) Matched() bool { return e.Checked == "" && e.Statement != "" }

// Confirmed reports whether a statement confirms e as it is now. An edit of its date or sum ends that by itself,
// whichever version of the app made it and in whatever order the edits synced.
func (e Entry) Confirmed() bool {
	if e.Statement == "" { // imported by a version that did not store what the statement confirmed
		return e.Checked == "import" && e.asRead()
	}
	return e.Statement == stated(e.StatementID(), e)
}

// Categories lists the categories of live entries of a kind, most used first.
func (s *Store) Categories(kind string) ([]string, error) {
	rows, err := s.db.Query(`SELECT value FROM cells
		WHERE field = 'category' AND value != ''
		AND entity IN (SELECT entity FROM cells WHERE field = 'kind' AND value = ?) AND `+notDeleted+` AND `+isEntry+`
		GROUP BY value ORDER BY COUNT(*) DESC, value`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RenameCategory gives every live entry of kind in category from the category to, and returns how many it changed.
// It stamps kind and category one above the cells it replaces, not with nextTS: an edit of the pair made on another
// device meanwhile then wins whole, as the person chose that entry's category and the rename never saw it.
func (s *Store) RenameCategory(kind, from, to string) (int, error) {
	if from == to || to == "" {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT entity, MAX(MAX(ts) + 1, ?) FROM cells WHERE field IN ('kind', 'category')
		AND entity IN (SELECT entity FROM cells WHERE field = 'category' AND value = ?)
		AND entity IN (SELECT entity FROM cells WHERE field = 'kind' AND value = ?) AND `+notDeleted+` AND `+isEntry+`
		GROUP BY entity`, chosenTS, from, kind)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	stamps := map[string]int64{}
	for rows.Next() {
		var id string
		var ts int64
		if err := rows.Scan(&id, &ts); err != nil {
			return 0, err
		}
		if ts > maxTS {
			return 0, errNoTS
		}
		stamps[id] = ts
	}
	if err := rows.Err(); err != nil || len(stamps) == 0 {
		return 0, err
	}
	if err := s.takeIcon(tx, from, to); err != nil {
		return 0, err
	}
	for id, ts := range stamps {
		for f, v := range map[string]string{"kind": kind, "category": to} {
			if _, err := tx.Exec(upsertSQL, id, f, v, ts, s.writer); err != nil {
				return 0, err
			}
		}
	}
	return len(stamps), s.commit(tx)
}

// icons is the entity of the icons chosen for the family's own categories: category as stored → icon name, "" for one
// set back to its letter. Names are the ui's and frozen once shipped, like an entry's fields.
const icons = "icons"

// takeIcon gives to the icon of from, about to be renamed to it, unless live entries go by to already. The name of a
// category renamed away keeps its cell but no claim. The stamp is one above the cell it replaces, generatedTS where
// there is none, so an icon someone picks for to on another device wins.
func (s *Store) takeIcon(tx *sql.Tx, from, to string) error {
	var icon string
	err := tx.QueryRow(`SELECT value FROM cells WHERE entity = ? AND field = ? AND NOT EXISTS
		(SELECT 1 FROM cells WHERE field = 'category' AND value = ? AND `+notDeleted+` AND `+isEntry+`)`, icons, from, to).Scan(&icon)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var ts int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(ts) + 1, ?) FROM cells WHERE entity = ? AND field = ?`, generatedTS, icons, to).Scan(&ts); err != nil {
		return err
	}
	if ts > maxTS {
		return errNoTS
	}
	_, err = tx.Exec(upsertSQL, icons, to, icon, ts, s.writer)
	return err
}

// Icons returns the icon names the family chose, by category.
func (s *Store) Icons() (map[string]string, error) { return cellsOf(s.db, icons) }

// SetIcon stores the icon of a category for every device; "" sets it back to its letter.
func (s *Store) SetIcon(category, icon string) error {
	return s.write(icons, map[string]string{category: icon}, true)
}

// chosenTS is the least that stamps a category a person gave to many entries at once. Below it are those of the import
// (generatedTS) and of the app, which moves an entry as the family's choices change (FileImported), one up each time
// until it stays put at 999.
const chosenTS = 1000

// asImported picks the cells of statement entries stamped up to its parameter: generatedTS for what the import wrote,
// chosenTS-1 to take in what the app filed since.
const asImported = "(ts <= ? AND entity IN (SELECT entity FROM cells WHERE field = 'checked' AND value = 'import'))"

// Filed tells who gave an entry its category: a person, unless AutoFiled says otherwise.
type Filed int

const (
	AsImported Filed = iota + 1 // the import, and nobody since
	ByApp                       // FileImported, as the family's choices told: "Прочее" too, where they disagreed
)

// AutoFiled returns the statement entries whose category nobody has chosen, by ID.
func (s *Store) AutoFiled() (map[string]Filed, error) {
	stamps, err := unchosen(s.db)
	if err != nil {
		return nil, err
	}
	out := map[string]Filed{}
	for id, ts := range stamps {
		out[id] = AsImported
		if ts > generatedTS {
			out[id] = ByApp
		}
	}
	return out, nil
}

// unchosen returns the timestamp of the category of each statement entry nobody has chosen one for, by ID.
func unchosen(q querier) (map[string]int64, error) {
	rows, err := q.Query(`SELECT entity, ts FROM cells WHERE field = 'category' AND `+asImported, chosenTS-1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var ts int64
		if err := rows.Scan(&id, &ts); err != nil {
			return nil, err
		}
		out[id] = ts
	}
	return out, rows.Err()
}

// FileImported gives es, statement entries with their new category, that category as the app's own choice (AutoFiled), but
// for those a person chose one for, and returns how many. An edit made on another device meanwhile beats it.
func (s *Store) FileImported(es []Entry) (n int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, e := range es {
		// Looked up by the entry's own key: a list of all entries, made anew for each, would take minutes over years of them.
		res, err := tx.Exec(`INSERT INTO cells (entity, field, value, ts, device)
			SELECT entity, field, CASE field WHEN 'category' THEN ?1 ELSE value END,
				(SELECT MAX(ts) + 1 FROM cells WHERE entity = c.entity AND field IN ('kind', 'category')), ?2 FROM cells AS c
			WHERE entity = ?3 AND field IN ('kind', 'category')
			AND EXISTS (SELECT 1 FROM cells WHERE entity = c.entity AND field = 'checked' AND value = 'import')
			AND NOT EXISTS (SELECT 1 FROM cells WHERE entity = c.entity AND
				(field IN ('kind', 'category') AND ts + 1 >= ?4 OR field = 'deleted' AND value = '1'))`+ifNewer, e.Category, s.writer, e.ID, chosenTS)
		if err != nil {
			return 0, err
		}
		if cells, err := res.RowsAffected(); err != nil {
			return 0, err
		} else if cells > 0 {
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.commit(tx)
}

// Notes lists the notes of live entries in category, most used first, the 8 most at most: the note field offers them,
// so "Makro" is picked, not typed again as "makro", and the totals by note keep it whole. Statement notes nobody
// has edited are left out: the bank's text would crowd out what people typed.
func (s *Store) Notes(category string) ([]string, error) {
	rows, err := s.db.Query(`SELECT value FROM cells
		WHERE field = 'note' AND value != ''
		AND entity IN (SELECT entity FROM cells WHERE field = 'category' AND value = ?)
		AND NOT `+asImported+` AND `+notDeleted+` AND `+isEntry+`
		GROUP BY value ORDER BY COUNT(*) DESC, value LIMIT 8`, category, generatedTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Match is an entry typed by hand and the statement entry that confirms it.
type Match struct{ Typed, Stated Entry }

// Seen returns the IDs of those entries an import would not add: they are here, or a person deleted them.
func (s *Store) Seen(es []Entry) (map[string]bool, error) {
	out := map[string]bool{}
	for _, e := range es {
		at, err := place(s.db, e.ID)
		if err != nil {
			return nil, err
		}
		if at == "" {
			out[e.ID] = true
		}
	}
	return out, nil
}

// seen reports whether this store holds or held the ID.
func seen(q rowQuerier, id string) (known bool, err error) {
	err = q.QueryRow(`SELECT EXISTS (SELECT 1 FROM cells WHERE entity = ?)`, id).Scan(&known)
	return known, err
}

// Import adds, in one transaction, the entries this store has never seen and reports how many.
// An entry already here, or deleted by a person, is skipped: importing a file again never duplicates an entry,
// never reverts an edit made since, and never brings back a deleted one. One that a restore took away is added
// under another ID (place).
// Their cells carry generatedTS, so the same holds for an edit made on a device this one has not synced with yet.
func (s *Store) Import(es []Entry) (added int, err error) { return s.ImportStatement(es, nil) }

// ImportStatement is Import for a statement: in the same transaction the typed entry of each match takes the
// statement's amount and stands for its entry from now on. If the typed one changed since it was matched, or was
// deleted, the statement's is added like the rest: an entry too many shows, a lost one does not. A sync may have
// brought an entry that stands for the statement's meanwhile: then there is nothing left to do for that one.
func (s *Store) ImportStatement(es []Entry, ms []Match) (added int, err error) {
	es = slices.Clone(es)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stood, err := stoodFor(tx)
	if err != nil {
		return 0, err
	}
	confirmed := false
	for _, m := range ms {
		if stood[m.Stated.ID] {
			continue
		}
		ok, err := s.confirm(tx, m)
		if err != nil {
			return 0, err
		}
		if ok {
			confirmed = true
		} else {
			es = append(es, m.Stated)
		}
	}
	for _, e := range es {
		if stood[e.ID] {
			continue
		}
		if e.Checked == "" { // a CSV file does not tell that a row is a statement's payment; the entry a restore took away does
			f, err := cellsOf(tx, e.ID)
			if err != nil {
				return 0, err
			}
			// Not of a typed entry: its match was a guess, maybe the one the restore was to undo.
			if was := (Entry{ID: e.ID, Statement: f["statement"]}); was.PaymentID() == was.StatementID() {
				e.Statement = was.Statement
			}
			if stood[e.StatementID()] {
				continue
			}
		}
		isNew, err := s.add(tx, e.ID, imported(e))
		if err != nil {
			return 0, err
		}
		if isNew {
			added++
		}
	}
	if added == 0 && !confirmed {
		return 0, nil // the hourly check of monthly entries, as a rule: nothing new must not cost a rereading of the tree
	}
	return added, s.commit(tx)
}

// add writes the fields of an entry as an import does, unless it is here or a person deleted it.
func (s *Store) add(tx *sql.Tx, id string, fields map[string]string) (bool, error) {
	if !IsID(id) {
		return false, fmt.Errorf("bad entry id %q", id)
	}
	id, err := place(tx, id)
	if id == "" || err != nil {
		return false, err
	}
	for f, v := range fields {
		if _, err := tx.Exec(upsertSQL, id, f, v, generatedTS, s.writer); err != nil {
			return false, err
		}
	}
	return true, nil
}

// imported is the fields an import writes for e.
func imported(e Entry) map[string]string {
	if e.Checked == "import" {
		e.Statement = stated(e.ID, e)
	}
	f := fieldsOf(e)
	f["author"] = e.Author
	return f
}

// matchField and a payment's ID name the field of a typed entry that keeps the payment it was matched with, as the JSON
// of imported. Frozen once shipped. A delete blanks every field its device knows, so one still there on a deleted entry
// is of a match unknown to the person who deleted it.
const matchField = "match/"

// forget blanks what matches still say of deleted entries: the payment in the entry it was matched with, and the
// "statement" and the bank's note of an entry deleted before these reached that device. Delete could not blank what it
// did not hold.
// What only a restore took away keeps them: a payment's match, as it must come back if lost with the typed entry (addLost),
// and an entry's "statement", which tells a CSV file loaded later what payment it was (ImportStatement).
func (s *Store) forget(tx *sql.Tx) error {
	const deleted = "(SELECT entity FROM cells WHERE field = 'deleted' AND value = '1')"
	const byRestore = `(SELECT entity FROM cells WHERE field = '` + undoneField + `' AND value = '1'
		EXCEPT SELECT entity FROM cells WHERE value = '' AND field IN ('kind', 'date', 'amount', 'currency'))` // as in place
	const blank = `INSERT INTO cells (entity, field, value, ts, device)
		SELECT entity, field, '', ts + 1, ? FROM cells WHERE value != '' AND ts < ? AND `
	if _, err := tx.Exec(blank+`field IN ('statement', 'bank') AND entity IN `+deleted+` AND entity NOT IN `+byRestore+ifNewer, s.writer, maxTS); err != nil {
		return err
	}
	const payment = "substr(field, length('" + matchField + "') + 1)"
	rows, err := tx.Query("SELECT DISTINCT " + payment + " FROM cells WHERE value != '' AND field GLOB '" + matchField + "*' AND " + payment + " IN " + deleted)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		at, err := place(tx, id)
		if err != nil {
			return err
		}
		if at != "" {
			continue
		}
		if _, err := tx.Exec(blank+`field = ?`+ifNewer, s.writer, maxTS, matchField+id); err != nil {
			return err
		}
	}
	return nil
}

// addLost adds the payments known by a match alone that no entry stands for any more: a payment is money that moved,
// whatever became of the typed entry. Every device writes the same, so none waits for another's sync.
func (s *Store) addLost(tx *sql.Tx) error {
	if err := s.forget(tx); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT field, value FROM cells WHERE field GLOB ? AND value != '' ORDER BY entity, field`, matchField+"*")
	if err != nil {
		return err
	}
	defer rows.Close()
	payments := map[string]map[string]string{}
	for rows.Next() {
		var field, v string
		if err := rows.Scan(&field, &v); err != nil {
			return err
		}
		var f map[string]string
		if json.Unmarshal([]byte(v), &f) != nil {
			continue // a broken peer's
		}
		id := strings.TrimPrefix(field, matchField)
		delete(f, "") // no peer takes a cell without a field
		if _, ok := entryOf(id, f); ok {
			payments[id] = f // whole: a newer version may import fields this one does not know
		}
	}
	if err := rows.Err(); err != nil || len(payments) == 0 {
		return err
	}
	stood, err := stoodFor(tx)
	if err != nil {
		return err
	}
	for id, f := range payments {
		if stood[id] {
			continue
		}
		if _, err := s.add(tx, id, f); err != nil {
			return err
		}
	}
	return nil
}

// stoodFor returns the IDs of the statement entries that live entries stand for. One imported before the field
// "statement" existed has only its own ID to tell.
func stoodFor(q querier) (map[string]bool, error) {
	rows, err := q.Query(`SELECT value FROM cells WHERE field = 'statement' AND value != '' AND ` + notDeleted + `
		UNION SELECT entity FROM cells WHERE field = 'checked' AND value = 'import' AND ` + notDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Statement); err != nil {
			return nil, err
		}
		out[e.StatementID()] = true
	}
	return out, rows.Err()
}

// confirm makes the typed entry of m stand for the statement's, unless either changed since they were matched.
// It stamps its cells one above those it replaces, not with nextTS, as RenameCategory does: an edit of the amount made
// on another device meanwhile wins. All of them each time, so of two statements that claim one entry on two devices
// one wins whole, and addLost finds the other.
func (s *Store) confirm(tx *sql.Tx, m Match) (bool, error) {
	if at, err := place(tx, m.Stated.ID); at == "" || err != nil {
		return false, err
	}
	f, err := cellsOf(tx, m.Typed.ID)
	if err != nil {
		return false, err
	}
	e, ok := entryOf(m.Typed.ID, f)
	if !ok || f["deleted"] == "1" || e.Statement != "" || stated("", e) != stated("", m.Typed) {
		return false, nil
	}
	kept, err := json.Marshal(imported(m.Stated))
	if err != nil {
		return false, err
	}
	match := matchField + m.Stated.ID
	var ts int64
	if err := tx.QueryRow(`SELECT MAX(ts) + 1 FROM cells WHERE entity = ? AND field IN ('amount', 'currency', 'statement', ?)`, e.ID, match).Scan(&ts); err != nil {
		return false, err
	}
	if ts > maxTS {
		return false, errNoTS
	}
	e.Amount = m.Stated.Amount
	for f, v := range map[string]string{"amount": strconv.FormatInt(e.Amount, 10), "currency": e.Currency, "statement": stated(m.Stated.ID, e), match: string(kept)} {
		if _, err := tx.Exec(upsertSQL, e.ID, f, v, ts, s.writer); err != nil {
			return false, err
		}
	}
	return true, nil
}

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// FillImportIDs gives every entry without an ID one derived from its fields, so importing a file twice adds nothing.
// Identical rows are told apart by their order, so two equal coffees on one day stay two entries.
// Author is left out: devices that sign a file's unsigned rows with their own names still derive the same IDs.
func FillImportIDs(es []Entry) {
	seen := map[string]int{}
	for i, e := range es {
		if e.ID != "" {
			continue
		}
		key := importKey(e)
		seen[key]++
		es[i].ID = importID(key, seen[key])
	}
}

func importKey(e Entry) string {
	return fmt.Sprintf("%q %q %q %d %q %q", e.Kind, e.Date, e.Category, e.Amount, e.Currency, e.Note)
}

// importID is the ID of the nth entry with this key in a file.
func importID(key string, n int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %d", key, n))
	return idEncoding.EncodeToString(sum[:16])
}

// FromStatement reports whether e came from a bank statement, not from a person. Versions before 2026-12-17 did not
// mark what they imported, nor does a CSV file: such an entry shows only while it is as read.
func (e Entry) FromStatement() bool { return e.Checked == "import" || e.asRead() }

// asRead reports whether e has the ID a statement entry with its fields gets, so nobody has edited its date, sum or
// note since the import.
func (e Entry) asRead() bool {
	e.Category = "Прочее" // where every statement entry starts, whatever it was filed under since
	key := importKey(e)
	for n := 1; n <= 9; n++ { // equal payments of one day
		if e.ID == importID(key, n) {
			return true
		}
	}
	return false
}

// NoteAsRead reports whether e's note is the one a statement gave it: the ID follows from it and from what "statement"
// says the bank printed beside it, whatever a person changed of the date and the sum since.
func (e Entry) NoteAsRead() bool {
	_, _ = fmt.Sscan(e.Statement, &e.ID, &e.Date, &e.Kind, &e.Amount, &e.Currency) // none in a typed entry or an old one
	return e.asRead()
}

// KeepNotes gives live entries, by ID, the bank's notes that a version without the field "bank" lost, as an import does.
// All at once: a transaction each would freeze the window for seconds over a year of them.
func (s *Store) KeepNotes(notes map[string]string) error {
	if len(notes) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, note := range notes {
		if _, err := tx.Exec(`INSERT INTO cells (entity, field, value, ts, device) SELECT ?1, 'bank', ?2, ?3, ?4
			WHERE NOT EXISTS (SELECT 1 FROM cells WHERE entity = ?1 AND field = 'deleted' AND value = '1')`+ifNewer, id, note, generatedTS, s.writer); err != nil {
			return err
		}
	}
	return s.commit(tx)
}

// isEntry is IsID in SQL: queries over cells pick entries only, and both change together.
const isEntry = "length(entity) BETWEEN 16 AND 64 AND entity NOT GLOB '*[^A-Z2-7]*'"

// IsID reports whether s looks like an entry ID (rand.Text or FillImportIDs), so a file cannot write into rates or other entities.
func IsID(s string) bool {
	return len(s) >= 16 && len(s) <= 64 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

// Kin returns one kind of what the family's imported statements told about it, field to value, from entity
// "family/<kind>". The fields and values are frozen once shipped, like an entry's:
//   - "accounts": account number (digits only) → its holder's name as the bank prints it;
//   - "transfers": entry ID of a payment between those accounts → "<date> <kind> <amount> <currency>".
//
// Payments within the family are the family moving its own money, neither income nor expense.
func (s *Store) Kin(kind string) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT field, value FROM cells WHERE entity = ?`, "family/"+kind)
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

// AddKin stores fields of one kind of Kin on every device.
func (s *Store) AddKin(kind string, fields map[string]string) error {
	return s.write("family/"+kind, fields, true)
}
