package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Monthly entries. Entries of a series carry the ID of the entry it started from (field "series"), and the rule,
// entity "repeat/<series>", holds the day of the month they fall on, empty once stopped. The rule is an entity
// of its own, so deleting an entry, the first one included, skips that month and leaves the series running.
// Its field "from" is the month ("2006-01") of the entry a stopped series was ticked again on, none in a series never stopped.
const repeatPrefix = "repeat/"

// generatedTS stamps the cells of an entry the app adds on its own or reads from a file: an edit a person makes on any device beats them,
// and two devices that add the same entry tie on every cell, so the family keeps one device's version whole.
const generatedTS = 1

// KeepRepeating adds monthly entries as they fall due until ctx is done, and calls added when it adds any. It tells
// tried how each try went and tries again an hour later or when nudged.
// They fall due by the rate source's clock, not this device's: a clock set ahead would add months early for the
// whole family, and set behind it would hold them back.
func (s *Store) KeepRepeating(ctx context.Context, now *Nudge, added func(), tried func(error)) {
	every(ctx, time.Hour, now, func() {
		checkClock(ctx)
		today, ok := Today()
		if !ok {
			return // not heard from the source since the start: no date to go by yet
		}
		n, err := s.Repeat(today)
		if err == nil && n > 0 {
			added()
		}
		tried(err)
	})
}

// RepeatDay is the day of the month a series adds an entry on, 0 once it stopped or if it never ran.
func (s *Store) RepeatDay(series string) (int, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM cells WHERE entity = ? AND field = 'day'`, repeatPrefix+series).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return repeatDay(v), err
}

// SetRepeat starts or stops the monthly entries after a saved one. Starting an entry without a series makes it the first
// of a new series on the day of its date; one that belongs to a series goes on with it on that day, and the months up
// to its own that the series lacks stay out. Stopping ends the series it is in, on every device.
func (s *Store) SetRepeat(e Entry, on bool) (Entry, error) {
	if !on {
		if e.Series == "" {
			return e, nil
		}
		return e, s.write(repeatPrefix+e.Series, map[string]string{"day": ""}, false)
	}
	d, err := time.Parse(time.DateOnly, e.Date)
	if err != nil {
		return e, err
	}
	rule := map[string]string{"day": strconv.Itoa(d.Day())}
	if e.Series == "" { // no "from": its first entry says where it starts, also once its date is corrected
		e.Series = e.ID
		if err := s.write(e.ID, map[string]string{"series": e.ID}, true); err != nil {
			return e, err
		}
	} else if day, err := s.RepeatDay(e.Series); err != nil {
		return e, err
	} else if day == 0 { // a running series keeps its "from": an earlier one fills the gap, a later one loses months due
		rule["from"] = e.Date[:7]
	}
	return e, s.write(repeatPrefix+e.Series, rule, false)
}

// Repeat adds the monthly entries due by today ("2006-01-02") that this device has not seen, and reports how many.
// Every device gives a month's entry the same ID, so two devices never add it twice, and a deleted one stays deleted.
func (s *Store) Repeat(today string) (int, error) {
	t, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return 0, err
	}
	// A year back at most: a series started on a mistyped year would fill the journal with decades of entries.
	since := t.AddDate(-1, 0, 0).Format(time.DateOnly)
	running, err := rules(s.db)
	if err != nil {
		return 0, err
	}
	es, err := s.Entries()
	if err != nil {
		return 0, err
	}
	var due []Entry
	for m := range months(es, running, today) {
		if m.Date <= since {
			continue
		}
		// Months a restore took away stay away, though Import would add them: the restore would undo itself.
		if known, err := seen(s.db, m.ID); err != nil {
			return 0, err
		} else if !known {
			due = append(due, m)
		}
	}
	return s.Import(due)
}

// rule is how a running series repeats.
type rule struct {
	day  int
	from string
}

// rules returns the rules of the series that run, by series.
func rules(q querier) (map[string]rule, error) {
	rows, err := q.Query(`SELECT entity, field, value FROM cells WHERE entity LIKE 'repeat/%' AND field IN ('day', 'from')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]rule{}
	for rows.Next() {
		var entity, f, v string
		if err := rows.Scan(&entity, &f, &v); err != nil {
			return nil, err
		}
		series, _ := strings.CutPrefix(entity, repeatPrefix)
		r := out[series]
		if f == "from" {
			r.from = v
		} else {
			r.day = repeatDay(v)
		}
		out[series] = r
	}
	maps.DeleteFunc(out, func(series string, r rule) bool { return r.day == 0 || !IsID(series) })
	return out, rows.Err()
}

// months returns the entries that the series of es add up to today: one for every month, each a copy of the series' latest
// entry in es before it, so entries a device with its clock ahead added for months to come leave no month of the present
// out. Months up to the rule's "from" get none: the repeat was off. es comes newest first.
// One at a time: a series started on a mistyped year has tens of thousands.
func months(es []Entry, running map[string]rule, today string) iter.Seq[Entry] {
	series := map[string][]Entry{}
	for _, e := range es {
		if _, ok := running[e.Series]; ok {
			series[e.Series] = append(series[e.Series], e)
		}
	}
	return func(yield func(Entry) bool) {
		for id, list := range series {
			day := running[id].day
			// len: past the year 9999 a date sorts before every other.
			for m := nextMonth(list[len(list)-1], day); m.Date <= today && len(m.Date) == len(today); m = nextMonth(m, day) {
				if m.Date[:7] <= running[id].from {
					continue
				}
				i := slices.IndexFunc(list, func(e Entry) bool { return e.Date < m.Date })
				c := list[i]                                                            // found: the oldest entry is before every month after it
				c.Date, c.ID, c.Checked, c.Statement, c.Bank = m.Date, m.ID, "", "", "" // a monthly entry is not a statement's
				if !yield(c) {
					return
				}
			}
		}
	}
}

func repeatDay(v string) int {
	if d, err := strconv.Atoi(v); err == nil && d >= 1 && d <= 31 {
		return d
	}
	return 0
}

// nextMonth is e moved to the next month, on day or the month's last day if it is shorter, under the ID every device gives it.
func nextMonth(e Entry, day int) Entry {
	d, _ := time.Parse(time.DateOnly, e.Date) // entries() lets only valid dates through
	first := time.Date(d.Year(), d.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	e.Date = first.AddDate(0, 0, min(day, first.AddDate(0, 1, -1).Day())-1).Format(time.DateOnly)
	sum := sha256.Sum256([]byte("monthly " + e.Series + " " + e.Date[:7]))
	e.ID = idEncoding.EncodeToString(sum[:16])
	return e
}
