package samples

import (
	"bytes"
	"encoding/csv"
	"slices"
	"testing"
	"time"
)

// TestYear checks what the README promises of year.csv: every currency, twelve months, and nothing after the day it is
// made, whichever time zone that day is in and whichever day of a month it is.
func TestYear(t *testing.T) {
	currencies := []string{"CZK", "EUR", "PHP", "RUB", "THB", "USD"}
	for _, c := range []struct {
		name  string
		end   time.Time
		wants []string // dates that must be there
	}{
		{"July 1 in UTC+7, before the salary", time.Date(2026, 7, 1, 3, 0, 0, 0, time.FixedZone("ICT", 7*3600)), []string{"2026-07-01"}},
		{"October 5", time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC), nil},
		{"December 18", time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := bytes.TrimPrefix(Year(c.end), []byte("\ufeff"))
			r := csv.NewReader(bytes.NewReader(data))
			r.Comma = ';'
			rows, err := r.ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) < 2 {
				t.Fatalf("%d rows, want a header and entries", len(rows))
			}
			if n := len(rows[0]); n != 7 {
				t.Fatalf("header has %d columns, want 7: %q", n, rows[0])
			}
			last := c.end.Format(time.DateOnly)
			dates := map[string]bool{}
			got := map[string]bool{}
			months := map[string]bool{}
			for _, row := range rows[1:] {
				date := row[0]
				if date > last {
					t.Errorf("%s is after %s", date, last)
				}
				if _, err := time.Parse(time.DateOnly, date); err != nil {
					t.Errorf("%q: %v", date, err)
				}
				dates[date] = true
				months[date[:7]] = true
				got[row[4]] = true
			}
			var gotCurrencies []string
			for cur := range got {
				gotCurrencies = append(gotCurrencies, cur)
			}
			slices.Sort(gotCurrencies)
			if !slices.Equal(gotCurrencies, currencies) {
				t.Errorf("currencies %v, want %v", gotCurrencies, currencies)
			}
			if len(months) != 12 {
				t.Errorf("%d months, want 12: %v", len(months), months)
			}
			for _, d := range c.wants {
				if !dates[d] {
					t.Errorf("no row on %s", d)
				}
			}
		})
	}
}
