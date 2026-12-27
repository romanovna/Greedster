package ui

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// words are the CSV's Russian names in the UI's language: a file saved in either language reads back.
var words = importer.Words{English: func(s string) string { return en[s] }, Category: func(s string) string { return categoryKey(s, nil) }}

// parseCSV reads entries from a file in writeCSV's columns, in either language.
func parseCSV(r io.Reader, author string) ([]ledger.Entry, error) {
	return importer.ParseCSV(r, author, words)
}

func (u *ui) exportCSV() {
	var file bytes.Buffer
	if err := u.exportTo(&file); err != nil {
		u.showError(err)
		return
	}
	u.saveFile("greedster-"+time.Now().Format(time.DateOnly)+".csv", file.Bytes(), func() {})
}

func (u *ui) exportTo(w io.Writer) error {
	es, err := u.store.Entries()
	if err != nil {
		return err
	}
	return writeCSV(w, es)
}

// importFile first says which files load, since OS pickers (Android's above all) show no hint of their own. It asks for no
// kind: importFrom tells by the file itself. The picker has no extension filter: Android pickers label CSV files with
// several MIME types and grey some out.
func (u *ui) importFile() {
	kind := func(c fyne.ThemeColorName, icon fyne.Resource, name, about string) fyne.CanvasObject {
		text := widget.NewRichText(line(name, "", "", true), caption(about))
		text.Wrapping = fyne.TextWrapWord
		return container.NewBorder(nil, nil, hued(c, icon), nil, text)
	}
	d := dialog.NewCustomConfirm(tr("Загрузить из файла"), tr("Выбрать файл"), tr("Отмена"), container.NewVBox(
		widget.NewLabel(tr("Подойдёт любой из этих файлов:")),
		kind(categoryColors[0], drawing("bank"), tr("Выписка банка"), fmt.Sprintf(tr("PDF, не скан: %s"), importer.BankNames())),
		kind(categoryColors[4], theme.GridIcon(), tr("Таблица CSV"), tr("Выгруженная из Greedster или с теми же колонками")),
		kind(categoryColors[5], theme.HomeIcon(), tr("Файл семьи"), tr("Сохранённый в Greedster на другом устройстве или ваша копия")),
	), func(ok bool) {
		if !ok {
			return
		}
		u.openDialog(dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
			fyne.Do(func() { // Android's picker answers on a thread of its own
				if err != nil { // on a computer a reader comes too, with no file in it
					u.showError(err)
				} else if r != nil {
					u.importPicked(r)
				}
			})
		}, fileWindow{u.w}))
	}, u.w)
	u.showFitted(d)
}

// importPicked reads a picked file off the UI goroutine behind a progress dialog, as a cloud folder takes its time, and
// imports it.
func (u *ui) importPicked(r io.ReadCloser) {
	u.behindCancel(tr("Читаю файл…"), func(ctx context.Context) func() {
		data, err := readPicked(ctx, r)
		return func() {
			err := importError(err)
			if err == nil {
				err = u.importFrom(data)
			}
			if err != nil {
				u.showError(err)
			}
		}
	})
}

// readPicked reads r whole and closes it. Once ctx ends it returns without waiting for the source, so a slow one holds up
// neither Cancel nor the closing of the window. The goroutine left behind touches nothing of the app, and closes r only
// after the Read under way: Fyne on Android frees the stream at Close, even one in use.
func readPicked(ctx context.Context, r io.ReadCloser) ([]byte, error) {
	type file struct {
		data []byte
		err  error
	}
	read := make(chan file, 1)
	go func() {
		data, err := importer.Read(ctx, r)
		read <- file{data, errors.Join(err, r.Close())}
	}()
	select {
	case f := <-read:
		return f.data, f.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// importFrom imports a file by its content: a family file, a bank statement in PDF, else entries in CSV.
func (u *ui) importFrom(data []byte) error {
	if ledger.IsFamilyFile(data) {
		u.loadFamily(data)
		return nil
	}
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		u.importPDF(data, "")
		return nil
	}
	utf16 := bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff})
	if bytes.IndexByte(data, 0) >= 0 && !utf16 { // a photo or an Excel book: no text has a zero byte; UTF-16 goes on to ParseCSV's say
		return errors.New(tr("Этот файл не подходит. Загрузить можно выписку банка в PDF, таблицу CSV или файл семьи"))
	}
	name, _ := u.store.Get("name")
	es, err := parseCSV(bytes.NewReader(data), name)
	if err != nil {
		return importError(err)
	}
	// Fold custom categories only now: ParseCSV already derived row IDs from the fields as read, and IDs must not depend on the store.
	used := map[string][]string{}
	for _, kind := range []string{ledger.Expense, ledger.Income} {
		if used[kind], err = u.store.Categories(kind); err != nil {
			return err
		}
	}
	for i := range es {
		e := &es[i]
		e.Category = categoryKey(e.Category, used[e.Kind])
		if !slices.Contains(used[e.Kind], e.Category) {
			used[e.Kind] = append(used[e.Kind], e.Category)
		}
	}
	u.confirmImport(es, len(es), fmt.Sprintf(tr("Записей в файле: %d. Загрузить?"), len(es)), func() (int, error) { return u.store.Import(es) })
	return nil
}

// importError rebuilds an import error in the UI language: importer errors carry Russian text, and rows nest.
func importError(err error) error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		out := make([]error, len(errs))
		for i, e := range errs {
			out[i] = importError(e)
		}
		return errors.Join(out...)
	}
	var e *importer.Error
	if errors.As(err, &e) {
		args := make([]any, len(e.Args))
		for i, a := range e.Args {
			switch a := a.(type) {
			case string:
				args[i] = tr(a)
			case error:
				args[i] = importError(a)
			default:
				args[i] = a
			}
		}
		return fmt.Errorf(tr(e.Text), args...)
	}
	return err
}

// confirmImport asks before writing: a wrong file could add hundreds of entries, and they only go away one by one.
// total is the file's count, skipped entries included, so the report adds up to what the file holds.
// load writes them once the answer is yes.
func (u *ui) confirmImport(es []ledger.Entry, total int, question string, load func() (added int, err error)) {
	u.openDialog(dialog.NewConfirm(tr("Загрузить из файла"), question, func(ok bool) {
		if !ok {
			return
		}
		added, err := load()
		if err == nil {
			u.dropScopeHiding(es...)
		}
		u.edited()
		if err != nil {
			u.showError(err)
			return
		}
		u.updateRates(u.running[u.store])
		u.openDialog(dialog.NewInformation(tr("Загрузить из файла"), fmt.Sprintf(tr("Добавлено: %d, уже были: %d"), added, total-added), u.w))
	}, u.w))
}

// writeCSV writes entries the way a spreadsheet in the UI language opens them by double-click.
func writeCSV(w io.Writer, es []ledger.Entry) error {
	f := num()
	cw := csv.NewWriter(w)
	if f == ledger.RU {
		cw.Comma = ';' // Excel with a Russian locale splits on ';', since ',' is its decimal mark
	}
	if _, err := io.WriteString(w, "\ufeff"); err != nil { // without the BOM Excel reads UTF-8 as cp1251
		return err
	}
	header := make([]string, len(importer.Columns))
	for i, c := range importer.Columns {
		header[i] = tr(c)
	}
	cw.Write(header)
	for _, e := range es {
		kind := kindLabels[0]
		if e.Kind == ledger.Income {
			kind = kindLabels[1]
		}
		amount := fmt.Sprintf("%d%s%02d", e.Amount/100, f.Decimal, e.Amount%100)
		cw.Write([]string{e.Date, tr(kind), importer.NoFormula(categoryName(e.Category)), amount, e.Currency, importer.NoFormula(e.Note), importer.NoFormula(e.Author), e.PaymentID()})
	}
	cw.Flush()
	return cw.Error()
}
