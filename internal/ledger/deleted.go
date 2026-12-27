package ledger

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

// DeletedEntry is a deleted entry as the newest backup that holds it has it: the delete blanked its cells here.
type DeletedEntry struct {
	Entry             // its ID is the one it was deleted under
	Deleted time.Time // now at the latest, as a family's timestamps may run ahead of the clock
	cells   []Cell    // what that backup holds of it, fields of newer versions included
}

// payments returns the IDs of the statement entries e stood for. The backup may be from before the match, or the match
// from another device that did not know of the delete: then the fields left of e here still name them.
func (e DeletedEntry) payments(q querier) ([]string, error) {
	if e.Statement != "" || e.Checked == "import" {
		return []string{cmp.Or(e.StatementID(), e.ID)}, nil
	}
	f, err := cellsOf(q, e.ID)
	var ids []string
	for k := range f {
		if id, ok := strings.CutPrefix(k, matchField); ok {
			ids = append(ids, id)
		}
	}
	return ids, err
}

// counted reports whether live entries stand for all of these payments, so that one more would count them twice.
func counted(stood map[string]bool, payments []string) bool {
	return len(payments) > 0 && !slices.ContainsFunc(payments, func(id string) bool { return !stood[id] })
}

// Deleted lists the deleted entries this device's backups still hold, the last deleted first. One added and deleted
// between two backups is in none, and one whose payment another entry stands for by now is left out. Once ctx is done
// it ends with ctx's error.
func (s *Store) Deleted(ctx context.Context) ([]DeletedEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT entity, MAX(CASE WHEN field = 'deleted' AND value = '1' THEN ts END)
		FROM cells WHERE `+isEntry+` GROUP BY entity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stamps := map[string]sql.Null[int64]{} // of the delete, for every entry here
	for rows.Next() {
		var id string
		var ts sql.Null[int64]
		if err := rows.Scan(&id, &ts); err != nil {
			return nil, err
		}
		stamps[id] = ts
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// An entry brought back lives on under its revived ID, so only the last ID of such a chain can be missing.
	missing, before := map[string]bool{}, map[string]string{}
	for id, ts := range stamps {
		if !ts.Valid {
			continue
		}
		if _, back := stamps[revived(id)]; back {
			before[revived(id)] = id
		} else {
			missing[id] = true
		}
	}
	stood, err := stoodFor(s.db)
	if err != nil {
		return nil, err
	}
	backups, err := s.backupFiles()
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	var out []DeletedEntry
	for _, b := range backups {
		if len(missing) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, e := range fromBackup(ctx, b.Path, missing, before) {
			delete(missing, e.ID)
			ids, err := e.payments(s.db)
			if err != nil {
				return nil, err
			}
			if counted(stood, ids) {
				continue
			}
			e.Deleted = time.UnixMilli(min(stamps[e.ID].V, now))
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b DeletedEntry) int {
		return cmp.Or(b.Deleted.Compare(a.Deleted), cmp.Compare(b.Date, a.Date), cmp.Compare(a.ID, b.ID))
	})
	return out, ctx.Err()
}

// fromBackup returns those of the missing entries that the backup at path holds. One deleted again before any backup saw it
// brought back is there under an earlier ID, which before leads to.
func fromBackup(ctx context.Context, path string, missing map[string]bool, before map[string]string) (out []DeletedEntry) {
	db, err := openBackup(path)
	if err != nil {
		return nil // a broken or planted file, as in Backups
	}
	defer db.Close()
	for id := range missing {
		for at := id; at != ""; at = before[at] {
			cells, f, err := backedUp(ctx, db, at)
			if err != nil {
				return out
			}
			if e, ok := entryOf(id, f); ok && f["deleted"] != "1" {
				out = append(out, DeletedEntry{Entry: e, cells: cells})
				break
			}
		}
	}
	return out
}

// backedUp returns the cells of one entity in a backup but the deleted one, and all its fields by name.
func backedUp(ctx context.Context, db *sql.DB, id string) (cells []Cell, fields map[string]string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT field, value, ts FROM cells WHERE entity = ?`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	fields = map[string]string{}
	for rows.Next() {
		var c Cell
		if err := rows.Scan(&c.Field, &c.Value, &c.TS); err != nil {
			return nil, nil, err
		}
		fields[c.Field] = c.Value
		if c.Field != "deleted" {
			cells = append(cells, c)
		}
	}
	return cells, fields, rows.Err()
}

// Revive brings deleted entries back on every device, each under its revived ID, as a delete is permanent. Their cells
// keep the timestamps they have in the backup, not nextTS: another device may have brought the entry back and edited it
// already, and that edit must win. When two devices bring one back from different backups, each field's newer edit does.
// It reports how many are back: one that synced in brought back and deleted once more since Deleted stays deleted, and
// one whose payment came in since, or with another of es, would count it twice.
func (s *Store) Revive(es []DeletedEntry) (back int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	last, err := lastTS(tx)
	if err != nil {
		return 0, err
	}
	stood, err := stoodFor(tx)
	if err != nil {
		return 0, err
	}
	for _, e := range es {
		ids, err := e.payments(tx)
		if err != nil {
			return 0, err
		}
		known, err := seen(tx, revived(e.ID)) // brought back on another device: it may be the one that stands for the payment
		if err != nil {
			return 0, err
		}
		if !known && counted(stood, ids) {
			continue
		}
		for _, c := range e.cells {
			// min: a planted backup could hold a timestamp that no later edit beats.
			if _, err := tx.Exec(upsertSQL, revived(e.ID), c.Field, c.Value, min(c.TS, last), s.writer); err != nil {
				return 0, err
			}
		}
		f, err := cellsOf(tx, revived(e.ID))
		if err != nil {
			return 0, err
		}
		if f["deleted"] != "1" {
			back++
			for _, id := range ids {
				stood[id] = true
			}
		}
	}
	return back, s.commit(tx)
}
