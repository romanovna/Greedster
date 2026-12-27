package importer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"greedster/internal/ledger"
)

// Columns are the export's columns in Russian; import finds them by name in either language.
// The first five are required. ID lets a file come back without duplicating the entries it holds.
var Columns = []string{"Дата", "Тип", "Категория", "Сумма", "Валюта", "Заметка", "Автор", "ID"}

// Kinds are the kind names in Russian, expense then income; a file in either language names them.
var Kinds = []string{"Расход", "Доход"}

// oldExpense is what Russian exports called an expense before "Расход"; those files must keep loading.
const oldExpense = "Трата"

// formulaStart are first characters that make a spreadsheet run a cell as a formula.
const formulaStart = "=+-@\t\r"

// maxImport caps a file read into memory; past it the file is refused, never cut short.
const maxImport = 32 << 20

// Read reads a picked file into memory, until ctx ends; a file over maxImport is refused whole.
func Read(ctx context.Context, r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(untilDone{ctx, r}, maxImport+1))
	if err == nil && len(data) > maxImport {
		err = fail("Файл больше 32 МБ")
	}
	return data, err
}

// untilDone reads no further once ctx ends.
type untilDone struct {
	ctx context.Context
	io.Reader
}

func (r untilDone) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// NoFormula keeps a spreadsheet from running text like "=HYPERLINK(…)"; ParseCSV takes the quote off again.
func NoFormula(s string) string {
	if s != "" && strings.ContainsRune(formulaStart, rune(s[0])) {
		return "'" + s
	}
	return s
}

// Words are ui's: a file saved in either language reads back.
type Words struct {
	English  func(ru string) string   // the English of a Russian column or kind name, "" if none
	Category func(name string) string // a category as stored: a preset named in English comes back Russian
}

// ParseCSV reads entries from a file in Columns, in either language, also after a spreadsheet re-saved it.
// Rows without an ID get one from their content; unsigned rows are signed by author.
// Any bad row fails the whole file, so a half-imported file never needs cleaning up.
func ParseCSV(r io.Reader, author string, w Words) ([]ledger.Entry, error) {
	data, err := Read(context.Background(), r)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, fail("файл не в UTF-8: сохраните его как «CSV UTF-8»")
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	header, _, _ := bytes.Cut(data, []byte("\n"))
	format, cr := ledger.EN, csv.NewReader(bytes.NewReader(data))
	if bytes.Count(header, []byte(";")) > bytes.Count(header, []byte(",")) {
		format, cr.Comma = ledger.RU, ';'
	}
	cr.FieldsPerRecord = -1 // spreadsheets drop empty cells at the end of a row
	rows, err := cr.ReadAll()
	if e, ok := errors.AsType[*csv.ParseError](err); ok { // with any number of fields allowed, only a quote can be wrong
		return nil, fail("строка %d: %v", e.StartLine, fail("кавычка не на месте"))
	}
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fail("файл пустой")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.TrimSpace(h)
		for _, c := range Columns {
			if strings.EqualFold(h, c) || strings.EqualFold(h, w.English(c)) {
				col[c] = i
			}
		}
	}
	for _, c := range Columns[:5] {
		if _, ok := col[c]; !ok {
			return nil, fail("нет колонки «%s»", c)
		}
	}

	var es []ledger.Entry
	var errs []error
	for n, row := range rows[1:] {
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue // a spreadsheet's blank line: ";;;;"
		}
		get := func(c string) string {
			i, ok := col[c]
			if !ok || i >= len(row) {
				return ""
			}
			s := strings.TrimSpace(row[i])
			if len(s) > 1 && s[0] == '\'' && strings.ContainsRune(formulaStart, rune(s[1])) {
				s = s[1:]
			}
			return s
		}
		e, err := parseRow(get, format, w)
		if err != nil {
			errs = append(errs, fail("строка %d: %v", n+2, err))
			if len(errs) == 5 {
				break
			}
			continue
		}
		e.Author = cmp.Or(e.Author, author)
		es = append(es, e)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	ledger.FillImportIDs(es)
	return es, nil
}

// dateLayouts: ISO as exported, then how Excel re-saves it under a Russian and an English locale.
var dateLayouts = []string{time.DateOnly, "2.1.2006", "2.1.06", "1/2/2006", "1/2/06"}

func parseRow(get func(string) string, format ledger.Format, w Words) (ledger.Entry, error) {
	e := ledger.Entry{
		Category: w.Category(get("Категория")), Currency: strings.ToUpper(get("Валюта")),
		Note: get("Заметка"), Author: get("Автор"), ID: get("ID"),
	}
	for _, layout := range dateLayouts {
		if d, err := time.Parse(layout, get("Дата")); err == nil {
			e.Date = d.Format(time.DateOnly)
			break
		}
	}
	if e.Date == "" {
		return e, fail("непонятная дата %q", get("Дата"))
	}
	switch kind := get("Тип"); {
	case strings.EqualFold(kind, Kinds[0]) || strings.EqualFold(kind, w.English(Kinds[0])) || strings.EqualFold(kind, oldExpense):
		e.Kind = ledger.Expense
	case strings.EqualFold(kind, Kinds[1]) || strings.EqualFold(kind, w.English(Kinds[1])):
		e.Kind = ledger.Income
	default:
		return e, fail("тип — «Расход» или «Доход»")
	}
	if e.Category == "" {
		return e, fail("укажите категорию")
	}
	var err error
	if e.Amount, err = format.Parse(get("Сумма")); err != nil {
		return e, fail("нужна сумма больше нуля, до 2 знаков после запятой")
	}
	if !slices.Contains(ledger.Currencies, e.Currency) {
		return e, fail("валюта — одна из %s", strings.Join(ledger.Currencies, ", "))
	}
	if e.ID != "" && !ledger.IsID(e.ID) {
		return e, fail("неверный ID %q", e.ID)
	}
	return e, nil
}
