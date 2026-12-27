package ui

// End-to-end scenario for daily backups: one device brings the whole family back to a backup, then undoes it.
// Same devices and helpers as e2e_test.go.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
	"greedster/internal/samples"
)

func TestE2ERestoreFromBackup(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.add(field{"Категория", "Кот"}, field{"Сумма", "700"})
	exchange(mama, papa)
	if err := papa.u.store.Backup(); err != nil { // what the app does once a day
		t.Fatal(err)
	}

	// A bad day on Mama's phone, synced to Papa: a delete, an edit, a stray entry.
	mama.delete("Продукты")
	mama.open("Кот")
	mama.form(field{"Сумма", "900"})
	mama.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	exchange(papa, mama)

	papa.tap("Настройки")
	if menu := papa.screenTexts(); !slices.Contains(menu, "Восстановить из копии") {
		t.Fatalf("menu offers %q", menu)
	}
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "1 500,00 RUB")
		d.wantRow("Кот", "700,00 RUB")
		d.wantNoRow("Кафе")
	}

	// The restore was a mistake too: its undo backup brings the bad day back, everywhere.
	papa.restoreFrom(true)
	papa.u.parsing.Wait()
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.wantNoRow("Продукты")
		d.wantRow("Кот", "900,00 RUB")
		d.wantRow("Кафе", "300,00 RUB")
	}
}

// A backup that is not a Greedster database says so in Russian, not with SQLite's own text.
func TestE2ERestoreDamagedBackup(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	bs, err := papa.u.store.Backups(t.Context())
	if err != nil || len(bs) == 0 {
		t.Fatalf("backups %v, %v; want today's", bs, err)
	}
	papa.u.restore()
	papa.u.parsing.Wait()
	if err := os.WriteFile(bs[0].Path, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	papa.tap("Восстановить")
	confirm := find(papa.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if confirm == nil {
		t.Fatal("no restore confirmation")
	}
	test.Tap(confirm)
	papa.u.parsing.Wait()
	msg := texts(papa.screen())
	papa.want(msg, "Копия пропала или повреждена, выберите другую") // dialog.NewError capitalizes the first letter
	if strings.Contains(msg, "not a database") {
		t.Errorf("the error shows raw SQLite text: %q", msg)
	}
}

// restoreFrom picks the newest daily backup, or with undo the newest backup taken before a restore, and confirms.
func (d *device) restoreFrom(undo bool) {
	d.t.Helper()
	d.u.restore()
	d.u.parsing.Wait()
	pick, ok := d.item("Копия").(*picker)
	if !ok {
		d.t.Fatal("no list of backups")
	}
	i := slices.IndexFunc(pick.Options, func(o string) bool { return strings.Contains(o, "до восстановления") == undo })
	if i < 0 {
		d.t.Fatalf("no such backup among %q", pick.Options)
	}
	pick.SetSelectedIndex(i)
	d.tap("Восстановить")
	confirm := find(d.w.Canvas().Overlays().Top(), func(b *widget.Button) bool { return b.Importance == widget.HighImportance })
	if confirm == nil || !strings.Contains(texts(d.w.Canvas().Overlays().Top()), "на всех устройствах семьи") {
		d.t.Fatal("restore asks no confirmation naming the whole family")
	}
	test.Tap(confirm)
}

// Papa takes a statement back with a restore and loads it again: the question calls its payments new, and they are on
// every device once, like any others: a choice made for one shop moves the rest of it.
func TestE2EStatementAgainAfterRestore(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"}, field{"Валюта", "THB"}, field{"Заметка", "рынок"})
	if err := papa.u.store.Backup(); err != nil { // what the app does once a day
		t.Fatal(err)
	}
	statement := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: []samples.Tx{
		{Date: "2026-12-03", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 MAKRO"}, Amount: -152000},
		{Date: "2026-12-10", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64512 SOMCHAI"}, Amount: -30500},
		{Date: "2026-12-11", Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64513 SOMCHAI"}, Amount: -30600},
	}})...)
	load := func(loaded string) {
		t.Helper()
		papa.importPDFFile(statement)
		question := texts(papa.screen())
		papa.want(question, "Операций в выписке: 3, новых: 2.", "Сверено с внесёнными вручную: 1.", "Из них сумма станет как в выписке: 1.")
		if strings.Contains(question, "Загружены раньше") {
			t.Errorf("payments that are not in the journal count as loaded: %s", question)
		}
		papa.want(papa.confirm(), loaded)
		exchange(mama, papa)
		for _, d := range []*device{papa, mama} {
			d.showMonth("2026-12")
			d.wantRow("Продукты", "2 дек", "✓", "рынок", "1 520,00")
			d.wantRow("Прочее", "10 дек", "✓", "SOMCHAI", "305,00")
			d.wantRow("Прочее", "11 дек", "✓", "SOMCHAI", "306,00")
			if n := len(d.rows()); n != 3 {
				t.Errorf("%d entries on screen, want 3", n)
			}
		}
	}
	load("Добавлено: 2, уже были: 1")

	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.showMonth("2026-12")
		d.wantRow("Продукты", "2 дек", "рынок", "1 500,00")
		d.wantNoRow("SOMCHAI")
	}

	load("Добавлено: 2, уже были: 1")
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 3, новых: 0.", "Загружены раньше: 3.")
	papa.want(papa.confirm(), "Добавлено: 0, уже были: 3")
	papa.open("Прочее")
	papa.form(field{"Категория", "Дом и быт"})
	papa.wantRow("Дом и быт", "10 дек", "SOMCHAI")
	papa.wantRow("Дом и быт", "11 дек", "SOMCHAI")
}

// A CSV file loads again after a restore too.
func TestE2ECSVAgainAfterRestore(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	const file = "Дата;Тип;Категория;Сумма;Валюта\n2026-12-03;Расход;Такси;300;RUB\n"
	papa.want(papa.importFile(file), "Добавлено: 1, уже были: 0")
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	papa.want(papa.importFile(file), "Добавлено: 1, уже были: 0")
	papa.want(papa.importFile(file), "Добавлено: 0, уже были: 1")
	papa.showMonth("2026-12")
	papa.wantRow("Такси", "300,00")
}

// A restore leaves the rents the app added since the backup, on every device. One a statement has confirmed goes with that
// statement: loaded again, it counts the rent once.
func TestE2EMonthlyEntriesAfterRestore(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	now := time.Now()
	month := func(n int) string {
		return time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, time.Local).Format(time.DateOnly)
	}
	papa.tap("Добавить")
	papa.tick(true)
	papa.form(field{"Дата", month(0)}, field{"Категория", "Аренда"}, field{"Сумма", "15000"}, field{"Валюта", "THB"})
	if err := papa.u.store.Backup(); err != nil { // what the app does once a day
		t.Fatal(err)
	}
	if n, err := papa.u.store.Repeat(month(2)); err != nil || n != 2 {
		t.Fatalf("added %d months, %v", n, err)
	}
	statement := samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 9000000, Txs: []samples.Tx{
		{Date: month(1), Desc: []string{"Debit Card Spending"}, Details: []string{"Ref Code EDC64511 SOMCHAI"}, Amount: -1500000},
	}})...)
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Сверено с внесёнными вручную: 1.")
	papa.confirm()
	exchange(mama, papa)

	rents := func(want ...int) {
		t.Helper()
		for i, d := range []*device{papa, mama} {
			for n, count := range want {
				d.showMonth(month(n)[:7])
				if rows := d.rows(); len(rows) != count {
					t.Fatalf("device %d has %d entries %d months on, want %d: %v", i, len(rows), n, count, rows)
				}
			}
		}
	}
	rents(1, 1, 1)
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	exchange(mama, papa)
	rents(1, 0, 1)
	mama.wantRow("Аренда", "Папа", "15 000,00 THB")
	papa.importPDFFile(statement)
	papa.want(texts(papa.screen()), "Операций в выписке: 1, новых: 1.")
	papa.confirm()
	for _, d := range []*device{papa, mama} {
		if n, err := d.u.store.Repeat(month(2)); err != nil || n != 0 {
			t.Fatalf("added %d months, %v; the restore undoes itself", n, err)
		}
	}
	exchange(mama, papa)
	rents(1, 1, 1)
}

// A CSV file saved between two restores brings its payment back as the statement's: another one like it in the next
// statement comes in too, and beside an entry that stands for the payment the file adds nothing.
func TestE2ECSVBetweenRestores(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Дата", "2026-12-02"}, field{"Категория", "Продукты"}, field{"Сумма", "700"}, field{"Валюта", "THB"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		t.Helper()
		papa.restoreFrom(false)
		papa.u.parsing.Wait()
	}
	statement := func(days ...string) []byte {
		var txs []samples.Tx
		for i, day := range days {
			txs = append(txs, samples.Tx{Date: day, Desc: []string{"Debit Card Spending"}, Details: []string{fmt.Sprintf("Ref Code EDC6451%d SOMCHAI", i)}, Amount: -30500})
		}
		return samples.PDF(samples.KBank(samples.Statement{Holder: "MR. JOHN DOE", Account: "777-0-12345-6", Opening: 1000000, Txs: txs})...)
	}
	for range 2 { // the second time after a restore, under another ID
		restore()
		papa.importPDFFile(statement("2026-12-10"))
		papa.want(papa.confirm(), "Добавлено: 1, уже были: 0")
	}
	papa.showMonth("2026-12")
	papa.open("Прочее")
	papa.form(field{"Категория", "Дом и быт"})
	var file bytes.Buffer
	if err := papa.u.exportTo(&file); err != nil {
		t.Fatal(err)
	}
	papa.want(papa.importFile(file.String()), "Добавлено: 0, уже были: 2")
	mama := install(t, "Мама", family, "Русский") // her ledger has never heard of the restores
	mama.importFile(file.String())
	mama.importPDFFile(statement("2026-12-10"))
	mama.want(texts(mama.screen()), "Операций в выписке: 1, новых: 0.", "Загружены раньше: 1.")
	mama.confirm()

	restore()
	papa.want(papa.importFile(file.String()), "Добавлено: 1, уже были: 1")
	papa.wantRow("Дом и быт", "10 дек", "✓", "SOMCHAI", "305,00")
	papa.importPDFFile(statement("2026-12-10", "2026-12-12"))
	papa.want(texts(papa.screen()), "Операций в выписке: 2, новых: 1.", "Загружены раньше: 1.")
	papa.want(papa.confirm(), "Добавлено: 1, уже были: 1")
	papa.wantRow("Дом и быт", "10 дек", "✓", "SOMCHAI", "305,00")
	papa.wantRow("12 дек", "✓", "SOMCHAI", "305,00")

	restore()
	papa.add(field{"Дата", "2026-12-10"}, field{"Категория", "Мебель"}, field{"Сумма", "305"}, field{"Валюта", "THB"})
	papa.importPDFFile(statement("2026-12-10"))
	papa.want(texts(papa.screen()), "Сверено с внесёнными вручную: 1.")
	papa.confirm()
	papa.want(papa.importFile(file.String()), "Добавлено: 0, уже были: 2")
	if rows := papa.rows(); len(rows) != 2 {
		t.Errorf("rows %v, want the payment once", rows)
	}
}

// Bringing deleted entries back leaves alone what the family did since the backup, which a restore would take back.
func TestE2EBringBackDeleted(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	papa.add(field{"Категория", "Такси"}, field{"Сумма", "400"})
	papa.add(field{"Категория", "Кот"}, field{"Сумма", "700"})
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} { // what the app does once a day
		if err := d.u.store.Backup(); err != nil {
			t.Fatal(err)
		}
	}
	mama.delete("Продукты")
	mama.delete("Такси")
	mama.open("Кот")
	mama.form(field{"Сумма", "900"})
	mama.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	exchange(papa, mama)

	// Offline, Papa brings one entry back and Mama all of that day's.
	papa.openDeleted()
	papa.want(texts(papa.screen()), "−1 500,00 RUB", "Папа", "Удалено "+dayYear(time.Now()), "записей: 2", "[Вернуть (0)]")
	var chips []string // the day's line has none
	walk(find[*deletedList](papa.screen(), nil), func(o fyne.CanvasObject) bool {
		if c, ok := o.(*fyne.Container); ok && len(c.Objects) == 3 && c.Visible() {
			if _, ok := c.Objects[0].(*widget.RichText); ok {
				chips = append(chips, chipShows(c.Objects[1].(*fyne.Container).Objects[1]))
			}
		}
		return false
	})
	if want := []string{"", "Т", "basket"}; !slices.Equal(chips, want) {
		t.Errorf("deleted entries show %q, want %q", chips, want)
	}
	papa.tickDeleted("Продукты")
	papa.bringBack(1)
	papa.wantRow("Продукты", "1 500,00 RUB")
	papa.wantNoRow("Такси")
	mama.openDeleted()
	mama.tickDeleted("Продукты")
	if day := find[*check](mama.screen(), nil); day.Checked || !day.Partial {
		t.Error("a day with one of its two entries ticked shows as all or nothing")
	}
	mama.tickDeleted("Удалено") // the day's tick adds the rest, a second one takes all off
	mama.tickDeleted("Удалено")
	mama.want(texts(mama.screen()), "[Вернуть (0)]")
	mama.tickDeleted("Удалено")
	mama.bringBack(2)

	exchange(papa, mama)
	exchange(mama, papa)
	for _, d := range []*device{papa, mama} {
		d.wantRow("Продукты", "1 500,00 RUB")
		d.wantRow("Такси", "400,00 RUB")
		d.wantRow("Кот", "900,00 RUB")
		d.wantRow("Кафе", "300,00 RUB")
		if n := len(d.rows()); n != 4 {
			t.Errorf("%d rows, want each entry once", n)
		}
	}

	// Mama from here on: Fyne's test driver takes the window opened last for that of any widget.
	mama.openDeleted()
	mama.want(texts(mama.screen()), "Возвращать нечего")
	mama.key(fyne.KeyEscape)
	mama.delete("Кафе") // added since the backup: no backup holds it
	mama.delete("Продукты")
	mama.openDeleted()
	if s := texts(mama.screen()); strings.Contains(s, "Кафе") || !strings.Contains(s, "Продукты") {
		t.Errorf("the list offers %s, want only Продукты", s)
	}
	mama.w.Canvas().Focus(find[*deletedList](mama.screen(), nil)) // as a tap on a row does
	mama.key(fyne.KeyEscape)
	if top := mama.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("Escape left the list open: %s", texts(top))
	}
}

func (d *device) openDeleted() {
	d.t.Helper()
	d.tap("Настройки")
	d.tap("Удалённые записи")
	d.u.parsing.Wait()
}

// bringBack brings the n ticked entries back and closes the message that says so.
func (d *device) bringBack(n int) {
	d.t.Helper()
	d.tap(fmt.Sprintf("Вернуть (%d)", n))
	d.u.parsing.Wait()
	d.want(texts(d.screen()), fmt.Sprintf("Возвращено записей: %d", n))
	d.key(fyne.KeyEscape)
}

// tickDeleted taps the box of the first line with that text in the list of deleted entries.
func (d *device) tickDeleted(text string) {
	d.t.Helper()
	line := find(d.screen(), func(c *fyne.Container) bool {
		if len(c.Objects) != 3 {
			return false
		}
		info, ok := c.Objects[0].(*widget.RichText)
		return ok && strings.Contains(info.String(), text) && find[*check](c, nil) != nil
	})
	if line == nil {
		d.t.Fatalf("no deleted %q on screen: %s", text, texts(d.screen()))
	}
	test.Tap(find[*check](line, nil))
}

func TestE2ERestoreListReadsBehindProgress(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	var release chan struct{}
	defer func(f func(*ledger.Store, context.Context) ([]ledger.Backup, error)) { listBackups = f }(listBackups)
	listBackups = func(s *ledger.Store, ctx context.Context) ([]ledger.Backup, error) {
		<-release
		return s.Backups(ctx)
	}

	release = make(chan struct{})
	done := make(chan struct{})
	go func() { papa.u.restore(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("restore waits for the read: the window would hang")
	}
	papa.want(texts(papa.screen()), "Читаю копии…")
	close(release)
	papa.u.parsing.Wait()
	papa.want(texts(papa.screen()), "Копия")
	for _, o := range papa.w.Canvas().Overlays().List() {
		if strings.Contains(texts(o), "Читаю копии") {
			t.Error("the progress dialog stays after the read")
		}
	}
	papa.tap("Отмена")

	release = make(chan struct{})
	papa.u.restore()
	papa.tap("Отмена")
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("Cancel during the read leaves %s", texts(top))
	}
	close(release)
	papa.u.parsing.Wait()
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("a cancelled read still opens %s", texts(top))
	}

	release = make(chan struct{})
	papa.u.restore()
	papa.u.cancel() // what closing the window does first
	close(release)
	papa.u.parsing.Wait()
	if top := papa.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("a closed window shows %s", texts(top))
	}
}

func TestE2ERestoreRunsBehindProgress(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	papa.delete("Продукты")
	release := make(chan struct{})
	defer func(f func(*ledger.Store, string) error) { restoreBackup = f }(restoreBackup)
	restoreBackup = func(s *ledger.Store, path string) error {
		select {
		case <-release:
		case <-time.After(10 * time.Second): // it runs on the UI goroutine, which would never get to the release
		}
		return s.Restore(path)
	}

	papa.restoreFrom(false)
	papa.want(texts(papa.screen()), "Восстанавливаю записи…")
	closed := make(chan struct{})
	go func() { papa.u.stop(); close(closed) }()
	select {
	case <-closed:
		t.Error("the window closed over a restore still running")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-closed
	if es, err := papa.u.store.Entries(); err != nil || len(es) != 1 || es[0].Category != "Продукты" {
		t.Errorf("after closing the window mid-restore the store holds %v, %v", es, err)
	}
}

// On a phone the closed list of backups shows how many entries the undo backup holds: the count tells a nearly empty backup.
func TestE2EUndoBackupShowsItsCount(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.w.Resize(fyne.NewSize(360, 780))
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	if err := papa.u.store.Backup(); err != nil {
		t.Fatal(err)
	}
	papa.restoreFrom(false)
	papa.u.parsing.Wait()
	papa.u.restore()
	papa.u.parsing.Wait()
	pick := papa.item("Копия").(*picker)
	if !strings.Contains(pick.Selected, "до восстановления") {
		t.Fatalf("%q comes first, want the undo backup", pick.Selected)
	}
	if find(pick, func(c *canvas.Text) bool { return strings.Contains(c.Text, "записей: 1") }) == nil {
		var shown []string
		walk(pick, func(o fyne.CanvasObject) bool {
			if c, ok := o.(*canvas.Text); ok {
				shown = append(shown, c.Text)
			}
			return false
		})
		t.Errorf("the closed list shows %q, want its count too", shown)
	}
}
