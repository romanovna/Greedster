package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"greedster/internal/ledger"
)

// TestWriteCSV pins the file a spreadsheet opens, and that reading it back gives the same entries and IDs.
func TestWriteCSV(t *testing.T) {
	defer func(l string) { language = l }(language)
	es := []ledger.Entry{
		{ID: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Kind: ledger.Expense, Date: "2026-12-01", Category: "Продукты", Amount: 123450, Currency: "RUB", Note: "=1+1", Author: "Папа"},
		{ID: "BBBBBBBBBBBBBBBBBBBBBBBBBB", Kind: ledger.Income, Date: "2026-12-02", Category: "Кот; и пёс", Amount: 5, Currency: "USD", Author: "Мама"},
	}
	for lang, want := range map[string]string{
		"ru": "\ufeffДата;Тип;Категория;Сумма;Валюта;Заметка;Автор;ID\n" +
			"2026-12-01;Расход;Продукты;1234,50;RUB;'=1+1;Папа;AAAAAAAAAAAAAAAAAAAAAAAAAA\n" +
			"2026-12-02;Доход;\"Кот; и пёс\";0,05;USD;;Мама;BBBBBBBBBBBBBBBBBBBBBBBBBB\n",
		"en": "\ufeffDate,Type,Category,Amount,Currency,Note,Author,ID\n" +
			"2026-12-01,Expense,Groceries,1234.50,RUB,'=1+1,Папа,AAAAAAAAAAAAAAAAAAAAAAAAAA\n" +
			"2026-12-02,Income,Кот; и пёс,0.05,USD,,Мама,BBBBBBBBBBBBBBBBBBBBBBBBBB\n",
	} {
		language = lang
		var b strings.Builder
		if err := writeCSV(&b, es); err != nil {
			t.Fatal(err)
		}
		if b.String() != want {
			t.Errorf("%s export:\n%q\nwant\n%q", lang, b.String(), want)
		}
		if got, err := parseCSV(strings.NewReader(b.String()), "Никто"); err != nil || !reflect.DeepEqual(got, es) {
			t.Errorf("%s export reads back as\n%+v, %v\nwant\n%+v", lang, got, err, es)
		}
	}
}

func TestParseCSV(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "ru"
	for name, c := range map[string]struct {
		file string
		want []ledger.Entry
	}{
		// Typed or re-saved in Excel with a Russian locale: local dates, any case, a blank row, no ID or author,
		// and the "Трата" that exports wrote before "Расход".
		"russian excel": {"Дата;Тип;Категория;Сумма;Валюта\n14.12.2026;трата;Groceries;1 234,5;rub\n;;;;\n1.12.26;Доход;Зарплата;100;USD\n", []ledger.Entry{
			{Kind: ledger.Expense, Date: "2026-12-14", Category: "Продукты", Amount: 123450, Currency: "RUB", Author: "Мама"},
			{Kind: ledger.Income, Date: "2026-12-01", Category: "Зарплата", Amount: 10000, Currency: "USD", Author: "Мама"},
		}},
		"english excel": {"Date,Type,Category,Amount,Currency,Note\n12/14/2026,Income,Salary,\"1,000.00\",USD,bonus\n", []ledger.Entry{
			{Kind: ledger.Income, Date: "2026-12-14", Category: "Зарплата", Amount: 100000, Currency: "USD", Note: "bonus", Author: "Мама"},
		}},
	} {
		got, err := parseCSV(strings.NewReader(c.file), "Мама")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for i := range got {
			if !ledger.IsID(got[i].ID) {
				t.Errorf("%s: row %d got no ID", name, i)
			}
			got[i].ID = ""
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n%+v\nwant\n%+v", name, got, c.want)
		}
	}

	_, err := parseCSV(strings.NewReader("Дата;Тип;Категория;Сумма;Валюта;ID\n"+
		"32.13.2026;Расход;Кот;1;RUB\n2026-12-01;Расход;Кот;-5;RUB\n2026-12-01;Расход;Кот;5;GBP\n2026-12-01;Расход;Кот;5;RUB;rates/2026-12-01\n"), "")
	for _, row := range []string{"строка 2", "строка 3", "строка 4", "строка 5"} {
		if err == nil || !strings.Contains(err.Error(), row) {
			t.Errorf("bad rows: %v; want it to name %s", err, row)
		}
	}
	if _, err := parseCSV(strings.NewReader("Дата;Тип;Сумма;Валюта\n"), ""); err == nil || !strings.Contains(err.Error(), "Категория") {
		t.Errorf("missing column: %v", err)
	}
}

// TestImportError translates importer errors into the UI language, nested row errors and column names included.
func TestImportError(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "en"
	if _, err := parseCSV(strings.NewReader("Date,Type,Amount,Currency\n"), ""); importError(err).Error() != `no "Category" column` {
		t.Errorf("missing column in English: %v", importError(err))
	}
	if _, err := parseCSV(strings.NewReader("Дата;Тип;Категория;Сумма;Валюта\n32.13.2026;Расход;Кот;1;RUB\n"), ""); importError(err).Error() != `row 2: unreadable date "32.13.2026"` {
		t.Errorf("bad row in English: %v", importError(err))
	}
	if _, err := parseCSV(strings.NewReader("Дата;Тип;Категория;Сумма;Валюта\n2026-12-01;Рас\"ход;Кот;1;RUB\n"), ""); importError(err).Error() != "row 2: a quote out of place" {
		t.Errorf("a stray quote in English: %v", importError(err))
	}
	if _, err := parseCSV(strings.NewReader("Date,Type\n\xe9"), ""); importError(err).Error() != "the file is not in UTF-8: save it as “CSV UTF-8”" {
		t.Errorf("not UTF-8 in English: %v", importError(err))
	}
	if err := errors.New("other"); importError(err).Error() != "other" {
		t.Errorf("a plain error changed: %v", importError(err))
	}
}

// A file past the limit is refused whole, not imported up to where the limit cut it.
func TestCSVTooBig(t *testing.T) {
	// The limit falls inside the note, so the cut file would still read as one valid entry.
	big := "Дата;Тип;Категория;Сумма;Валюта;Заметка\n2026-12-01;Расход;Еда;1;RUB;" + strings.Repeat("a", 32<<20) + "\n"
	if _, err := parseCSV(strings.NewReader(big), "Мама"); err == nil || !strings.Contains(err.Error(), "32") {
		t.Fatalf("a %d MB file: %v", len(big)>>20, err)
	}
}
