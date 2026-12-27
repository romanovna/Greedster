package ui

// End-to-end scenarios for features taken from Actual Budget: categories typed before, duplicates, CSV.
// Same devices and helpers as e2e_test.go.

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestE2EDuplicateEntry(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	lastMonth := time.Now().AddDate(0, 0, -time.Now().Day()).Format(time.DateOnly)
	mama.add(field{"Дата", lastMonth}, field{"Категория", "Коммуналка"}, field{"Сумма", "4200"}, field{"Заметка", "свет"})
	exchange(papa, mama)

	// Papa repeats last month's bill: the duplicate is dated today and signed by him.
	papa.tapIcon(theme.NavigateBackIcon())
	papa.open("Коммуналка")
	papa.tap("Дублировать")
	papa.want(papa.value("Заметка"), "свет")
	papa.form()
	papa.wantRow("Коммуналка", "Мама", "свет") // the original stays in last month
	papa.tapIcon(theme.NavigateNextIcon())
	papa.wantRow("Коммуналка", "Папа", "свет", "4 200,00 RUB")

	exchange(mama, papa)
	mama.wantRow("Коммуналка", "Папа", "свет", "4 200,00 RUB")
}

func TestE2ECSVExportAndImport(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Заметка", "=рынок"})
	papa.add(field{"Категория", "Кот"}, field{"Сумма", "700"})
	papa.tap("Настройки")
	if menu := papa.screenTexts(); !slices.Contains(menu, "Выгрузить в CSV") || !slices.Contains(menu, "Загрузить из файла") {
		t.Fatalf("menu offers %q", menu)
	}
	// The rows open the OS file pickers, which cannot run here: the file goes in and out directly.
	var file bytes.Buffer
	if err := papa.u.exportTo(&file); err != nil {
		t.Fatal(err)
	}

	// A device that never synced loads the file: same entries under the same IDs, so syncing later adds no twins.
	mama := install(t, "Мама", family, "Русский")
	mama.want(mama.importFile(file.String()), "Добавлено: 2, уже были: 0")
	mama.wantRow("Продукты", "Папа", "=рынок", "1 500,00 RUB")
	mama.want(mama.importFile(file.String()), "Добавлено: 0, уже были: 2")
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		if n := len(d.rows()); n != 2 {
			t.Errorf("%d rows after sync, want 2: the import duplicated entries", n)
		}
	}

	// A row typed into the spreadsheet, without ID or author: added once however often the file comes back.
	hand := file.String() + time.Now().Format("02.01.2006") + ";Расход;Кот;250;RUB;миска;;\n"
	mama.want(mama.importFile(hand), "Добавлено: 1, уже были: 2")
	mama.want(mama.importFile(hand), "Добавлено: 0, уже были: 3")
	mama.want(mama.importFile(strings.ReplaceAll(hand, ";Расход;", ";Трата;")), "Добавлено: 0, уже были: 3") // as an export before «Расход» has it
	mama.wantRow("Кот", "Мама", "миска", "250,00 RUB")
	exchange(papa, mama)
	papa.wantRow("Кот", "Мама", "миска", "250,00 RUB")

	// One bad row and nothing is loaded.
	if err := mama.u.importFrom([]byte(hand + "завтра;Расход;Кот;1;RUB\n")); err == nil || !strings.Contains(err.Error(), "строка 5") {
		t.Errorf("bad row: %v; want an error naming строка 5", err)
	}
	// A file that is not UTF-8, Latin-1 or UTF-16, gets a way out, not a missing column or an unsupported-file answer.
	const notUTF8 = "файл не в UTF-8: сохраните его как «CSV UTF-8»"
	if err := mama.u.importFrom([]byte("Date,Type,Category,Amount,Currency,Note\n2026-12-01,Expense,Groceries,1,RUB,caf\xe9\n")); err == nil || err.Error() != notUTF8 {
		t.Errorf("Latin-1 CSV: %v; want %q", err, notUTF8)
	}
	for _, utf16 := range [][]byte{
		{0xff, 0xfe, 'D', 0, 'a', 0, 't', 0, 'e', 0},
		{0xfe, 0xff, 0, 'D', 0, 'a', 0, 't', 0, 'e'},
	} {
		if err := mama.u.importFrom(utf16); err == nil || err.Error() != notUTF8 {
			t.Errorf("UTF-16 CSV: %v; want %q", err, notUTF8)
		}
	}
}

// TestE2EImportOfAnotherFile: a photo or an Excel book is answered with what does load, not with how CSV failed.
func TestE2EImportOfAnotherFile(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	for name, data := range map[string]string{"a photo": "\xff\xd8\xff\xe0\x00\x10JFIF\x00\"", "an Excel book": "PK\x03\x04\x14\x00\x06\x00\n;;;;"} {
		err := papa.u.importFrom([]byte(data))
		if err == nil {
			t.Errorf("%s loads", name)
			continue
		}
		papa.want(err.Error(), "Этот файл не подходит", "PDF", "CSV", "файл семьи")
	}
}

// TestE2ECSVImportKeepsEdits: Papa loads a file and files a row under its category; Mama loads the same file before
// they sync, and his edit reaches her instead of being undone.
func TestE2ECSVImportKeepsEdits(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	file := "Дата;Тип;Категория;Сумма;Валюта\n" + time.Now().Format("02.01.2006") + ";Расход;Прочее;250;RUB\n"
	papa.want(papa.importFile(file), "Добавлено: 1, уже были: 0")
	papa.open("Прочее")
	papa.form(field{"Категория", "Дети"}, field{"Заметка", "кружок"})
	mama.want(mama.importFile(file), "Добавлено: 1, уже были: 0")

	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Дети", "кружок", "250,00 RUB")
		d.wantNoRow("Прочее")
	}
}

// TestE2ECSVImportAfterRename: a row without ID keeps the ID it got from its fields as read, so importing the same
// file after a category rename still adds nothing, and a new spelling joins the renamed category.
func TestE2ECSVImportAfterRename(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.fetchRates(time.Now().Format(time.DateOnly))
	header := "Дата;Тип;Категория;Сумма;Валюта\n"
	file := header + time.Now().Format("02.01.2006") + ";Расход;кот;250;RUB\n"
	papa.want(papa.importFile(file), "Добавлено: 1, уже были: 0")

	papa.tap(tr("Итоги"))
	test.Tap(find(papa.u.sections[sectionCategories], func(a *tapArea) bool { return strings.HasPrefix(texts(a), "кот") }))
	papa.tap(tr("Изменить"))
	papa.set(papa.item(tr("Название")), "Кот")
	papa.tap(tr("Сохранить"))
	papa.want(texts(papa.screen()), fmt.Sprintf(tr("Записей: %d. Переименовать «%s» в «%s»?"), 1, "кот", "Кот"))
	confirm := find(papa.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if confirm == nil {
		t.Fatal("rename asks no confirmation")
	}
	test.Tap(confirm)

	papa.want(papa.importFile(file), "Добавлено: 0, уже были: 1")
	papa.want(papa.importFile(header+time.Now().Format("02.01.2006")+";Расход;КОТ;350;RUB\n"), "Добавлено: 1, уже были: 0")
	papa.tap(tr("Записи"))
	papa.wantRow("Кот", "250,00 RUB")
	papa.wantRow("Кот", "350,00 RUB")
	papa.wantNoRow("КОТ")
}

// importFile stands in for picking a file, confirms the import and returns the report the app shows.
func (d *device) importFile(data string) string {
	d.t.Helper()
	if err := d.u.importFrom([]byte(data)); err != nil {
		d.t.Fatal(err)
	}
	confirm := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if confirm == nil {
		d.t.Fatal("import asks no confirmation")
	}
	test.Tap(confirm)
	report := d.w.Canvas().Overlays().Top()
	if report == nil {
		d.t.Fatal("import shows no report")
	}
	test.Tap(find[*widget.Button](report, nil))
	return texts(report)
}

// screenTexts is the text drawn in screen(), such as a menu's items or a settings page: a hidden code shows as dots.
func (d *device) screenTexts() []string {
	var out []string
	var visit func(fyne.CanvasObject)
	visit = func(o fyne.CanvasObject) { // hidden pages hold text nobody sees
		if o == nil || !o.Visible() {
			return
		}
		if t, ok := o.(*canvas.Text); ok && t.Text != "" {
			out = append(out, t.Text)
		}
		for _, k := range kids(o) {
			visit(k)
		}
	}
	visit(d.screen())
	return out
}
