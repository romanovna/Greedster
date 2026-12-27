package importer

import (
	"bytes"
	"path"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"greedster/internal/ledger"
	"greedster/internal/samples"
)

// testWords is the English half of ui's CSV words: the samples are written in both languages.
var testWords = Words{
	English: func(ru string) string {
		return map[string]string{
			"Дата": "Date", "Тип": "Type", "Категория": "Category", "Сумма": "Amount", "Валюта": "Currency",
			"Заметка": "Note", "Автор": "Author", "Расход": "Expense", "Доход": "Income",
		}[ru]
	},
	Category: func(name string) string { return name },
}

// TestSamples checks what the README of `task samples` promises. Every file outside bad/ loads, and 8 of the
// family's 48 December transactions are transfers within the family.
func TestSamples(t *testing.T) {
	k := Kin{Accounts: map[string]string{}, Transfers: map[string]string{}}
	var family []ledger.Entry
	for name, data := range samples.Files(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
		var es []ledger.Entry
		var err error
		switch path.Ext(name) {
		case ".pdf":
			var st Statement
			st, err = ParsePDF(data, "secret", "Мама")
			es = st.Entries
			if strings.HasPrefix(name, "family/") {
				k.Accounts[st.Account] = st.Holder
				family = append(family, es...)
			}
			for _, e := range es {
				if strings.ContainsRune(e.Note, utf8.RuneError) { // a character the PDF's font maps to nothing, such as №
					t.Errorf("%s: %q", name, e.Note)
				}
			}
		case ".csv":
			es, err = ParseCSV(bytes.NewReader(data), "Мама", testWords)
		default:
			continue
		}
		if bad := strings.HasPrefix(name, "bad/"); bad != (err != nil) {
			t.Errorf("%s: %v", name, err)
		}
		if name == "csv/year.csv" {
			months := map[string]bool{}
			for _, e := range es {
				months[e.Date[:7]] = true
			}
			if len(months) != 12 || !months["2026-01"] || !months["2026-12"] {
				t.Errorf("year.csv covers %d months, want 2026-01 to 2026-12", len(months))
			}
		}
	}
	if ids, _ := k.Within(family); len(family) != 48 || len(ids) != 8 {
		t.Errorf("family: %d entries, %d within the family; want 48 and 8", len(family), len(ids))
	}
}
