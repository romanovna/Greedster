package ledger

import (
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCategories(t *testing.T) {
	s := newNode(t, testKey()).Store
	mustSave(t, s, expense("Кот", 100))
	mustSave(t, s, expense("Продукты", 100))
	cat := expense("Кот", 200)
	cat.Date = "2026-11-30"
	mustSave(t, s, cat)
	gone := mustSave(t, s, expense("Удалено", 100))
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	mustSave(t, s, Entry{Kind: Income, Date: "2026-12-01", Category: "Фриланс", Amount: 100, Currency: "USD"})

	for kind, want := range map[string][]string{Expense: {"Кот", "Продукты"}, Income: {"Фриланс"}} {
		if got, err := s.Categories(kind); err != nil || !slices.Equal(got, want) {
			t.Errorf("Categories(%s) = %q, %v; want %q", kind, got, err, want)
		}
	}
	all, err := s.Entries()
	if err != nil || len(all) != 4 || all[3].Date != "2026-11-30" {
		t.Fatalf("Entries() = %+v, %v; want 4 live entries over both months, oldest last", all, err)
	}
}

// TestRenameCategory: a rename touches only live entries of that kind and category, in every month, and only their pair.
func TestRenameCategory(t *testing.T) {
	s := newNode(t, testKey()).Store
	cur := expense("Бензин", 100)
	cur.Note = "рынок"
	cur = mustSave(t, s, cur)
	old := expense("Бензин", 200)
	old.Date = "2026-11-30"
	old = mustSave(t, s, old)
	fuel := mustSave(t, s, expense("Заправка", 300))
	income := Entry{Kind: Income, Date: "2026-12-01", Category: "Бензин", Amount: 400, Currency: "RUB"}
	income = mustSave(t, s, income)
	gone := mustSave(t, s, expense("Бензин", 500))
	if err := s.write(gone.ID, map[string]string{"deleted": "1"}, false); err != nil {
		t.Fatal(err)
	}
	const other = "limit/expense/Бензин"
	if err := s.write(other, map[string]string{
		"kind": Expense, "category": "Бензин", "date": "2026-12-05", "amount": "100", "currency": "RUB",
	}, false); err != nil {
		t.Fatal(err)
	}

	if n, err := s.RenameCategory(Expense, "Бензин", "Заправка"); err != nil || n != 2 {
		t.Fatalf("RenameCategory = %d, %v; want 2", n, err)
	}
	if n, err := s.RenameCategory(Expense, "Бензин", "Заправка"); err != nil || n != 0 {
		t.Fatalf("second RenameCategory = %d, %v; want 0", n, err)
	}
	if n, err := s.RenameCategory(Expense, "Заправка", "Заправка"); err != nil || n != 0 {
		t.Fatalf("RenameCategory to itself = %d, %v; want 0", n, err)
	}
	if n, err := s.RenameCategory(Expense, "Заправка", ""); err != nil || n != 0 {
		t.Fatalf("RenameCategory to empty = %d, %v; want 0", n, err)
	}
	es, err := s.Entries()
	if err != nil || len(es) != 4 {
		t.Fatalf("Entries() = %+v, %v; want 4 live entries", es, err)
	}
	for _, e := range es {
		switch e.ID {
		case cur.ID:
			if e.Category != "Заправка" || e.Kind != Expense || e.Amount != 100 || e.Note != "рынок" || e.Date != cur.Date {
				t.Errorf("renamed current entry = %+v", e)
			}
		case old.ID:
			if e.Category != "Заправка" || e.Date != "2026-11-30" {
				t.Errorf("renamed last month's entry = %+v", e)
			}
		case fuel.ID:
			if e.Category != "Заправка" {
				t.Errorf("already Заправка entry changed: %+v", e)
			}
		case income.ID:
			if e.Category != "Бензин" || e.Kind != Income {
				t.Errorf("income entry changed: %+v", e)
			}
		}
	}
	if got, err := cellsOf(s.db, gone.ID); err != nil || got["category"] != "Бензин" || got["deleted"] != "1" {
		t.Errorf("deleted entry = %q, %v; want it left alone", got, err)
	}
	if got, err := cellsOf(s.db, other); err != nil || got["category"] != "Бензин" {
		t.Errorf("non-entry entity = %q, %v; want it left alone", got, err)
	}
}

// TestNotes: the note field offers a category's notes, most used first, without deleted entries, other categories or
// a bank's text from statements, however often it repeats, until a person types another.
func TestNotes(t *testing.T) {
	s := newNode(t, testKey()).Store
	for _, n := range []string{"Lotus", "Makro", "Makro", "", "7-11"} {
		e := expense("Продукты", 100)
		e.Note = n
		mustSave(t, s, e)
	}
	gone := expense("Продукты", 100)
	gone.Note = "удалено"
	gone = mustSave(t, s, gone)
	if err := s.Delete(gone.ID); err != nil {
		t.Fatal(err)
	}
	cafe := expense("Кафе", 100)
	cafe.Note = "Starbucks"
	mustSave(t, s, cafe)
	bank := statement(t, s, "Продукты", "PMT FOR GOODS: MAKRO", "PMT FOR GOODS: MAKRO", "PMT FOR GOODS: MAKRO", "PMT FOR GOODS: TOPS")
	retyped := bank[3]
	retyped.Note = "Tops"
	if err := s.Update(bank[3], retyped); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Notes("Продукты"); err != nil || !slices.Equal(got, []string{"Makro", "7-11", "Lotus", "Tops"}) {
		t.Errorf("Notes = %q, %v; want Makro first, then the rest by name", got, err)
	}
}

// TestAutoFiled: only statement entries whose category nobody has touched count as the app's own, on every device.
func TestAutoFiled(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	mustSave(t, papa.Store, expense("Продукты", 100))
	es := statement(t, papa.Store, "Продукты", "untouched", "note edited", "moved")
	noted, moved := es[1], es[2]
	noted.Note, moved.Category = "Makro", "Дом и быт"
	for i, e := range []Entry{noted, moved} {
		if err := papa.Store.Update(es[i+1], e); err != nil {
			t.Fatal(err)
		}
	}
	mustSync(t, papa, serve(t, mama))
	es[1].Category = "Подарки"
	if n, err := papa.Store.FileImported(es[1:2]); err != nil || n != 1 {
		t.Fatalf("FileImported = %d, %v; want 1", n, err)
	}
	mustSync(t, papa, serve(t, mama))
	want := map[string]Filed{es[0].ID: AsImported, es[1].ID: ByApp}
	for _, s := range []*Store{papa.Store, mama.Store} {
		if got, err := s.AutoFiled(); err != nil || !maps.Equal(got, want) {
			t.Errorf("AutoFiled = %v, %v; want %v", got, err, want)
		}
	}
}

// TestFileImported: only live statement entries nobody chose a category for take one, and another as often as the app sees
// fit, on every device. An edit made on another device meanwhile, and a rename, beat the app's.
func TestFileImported(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	typed := mustSave(t, papa.Store, expense("Прочее", 100))
	es := statement(t, papa.Store, "Прочее", "untouched", "edited elsewhere", "chosen", "deleted")
	renamed := statement(t, papa.Store, "Мотик", "renamed")[0]
	mustSync(t, papa, serve(t, mama))
	update := func(s *Store, e Entry, category string) {
		t.Helper()
		to := e
		to.Category = category
		if err := s.Update(e, to); err != nil {
			t.Fatal(err)
		}
	}
	update(mama.Store, es[1], "Подарки")
	update(papa.Store, es[2], "Дом и быт")
	update(papa.Store, Entry{ID: es[2].ID, Kind: Expense, Category: "Дом и быт"}, "Прочее") // back on purpose
	if err := papa.Store.Delete(es[3].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := papa.Store.RenameCategory(Expense, "Мотик", "Прочее"); err != nil || n != 1 {
		t.Fatalf("RenameCategory = %d, %v; want 1", n, err)
	}

	all := append(slices.Clone(es), typed, renamed)
	file := func(category string, want int) {
		t.Helper()
		es := slices.Clone(all)
		for i := range es {
			es[i].Category = category
		}
		if n, err := papa.Store.FileImported(es); err != nil || n != want {
			t.Errorf("FileImported to %s = %d, %v; want %d", category, n, err, want)
		}
	}
	file("Спорт", 2) // the untouched and the one Mama edited
	mustSync(t, papa, serve(t, mama))
	if _, err := papa.Store.db.Exec(`UPDATE cells SET ts = ? WHERE entity = ? AND field IN ('kind', 'category')`, chosenTS-2, es[0].ID); err != nil {
		t.Fatal(err)
	}
	file("Связь", 1) // now her edit is here too
	file("Спорт", 0) // one more move would pass for a person's
	mustSync(t, papa, serve(t, mama))

	want := map[string]string{es[0].ID: "Связь", es[1].ID: "Подарки", es[2].ID: "Прочее", typed.ID: "Прочее", renamed.ID: "Прочее"}
	for _, s := range []*Store{papa.Store, mama.Store} {
		got := map[string]string{}
		all, err := s.Entries()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range all {
			got[e.ID] = e.Category
		}
		if !maps.Equal(got, want) {
			t.Errorf("categories = %v, want %v", got, want)
		}
		if auto, err := s.AutoFiled(); err != nil || !maps.Equal(auto, map[string]Filed{es[0].ID: ByApp}) {
			t.Errorf("AutoFiled = %v, %v; want only %s", auto, err, es[0].ID)
		}
	}
}

// statement imports entries with these notes as a bank statement brings them.
func statement(t *testing.T, s *Store, category string, notes ...string) []Entry {
	t.Helper()
	var es []Entry
	for _, n := range notes {
		e := expense(category, 100)
		e.Note, e.Checked = n, "import"
		es = append(es, e)
	}
	FillImportIDs(es)
	if _, err := s.Import(es); err != nil {
		t.Fatal(err)
	}
	return es
}

// TestCellQueriesSkipNonEntries: a prefixed entity carrying entry fields stays out of categories, notes and missing rates.
func TestCellQueriesSkipNonEntries(t *testing.T) {
	s := newNode(t, testKey()).Store
	e := expense("Еда", 100)
	e.Note = "обед"
	mustSave(t, s, e)
	const date = "2026-12-05"
	if date < RatesFrom {
		t.Fatalf("test date %s is before RatesFrom %s, so MissingRates would skip it anyway", date, RatesFrom)
	}
	if err := s.write("limit/expense/Еда", map[string]string{
		"kind": Expense, "category": "Лимит", "note": "лимит", "date": date,
	}, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Categories(Expense); err != nil || !slices.Equal(got, []string{"Еда"}) {
		t.Errorf("Categories(Expense) = %q, %v; want only Еда", got, err)
	}
	if got, err := s.Notes("Лимит"); err != nil || len(got) != 0 {
		t.Errorf("Notes(Лимит) = %q, %v; want none", got, err)
	}
	missing, err := s.MissingRates()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(missing, date) {
		t.Errorf("MissingRates() = %q; must not contain the non-entry date %s", missing, date)
	}
}

// TestIsEntryMatchesIsID pins the SQL isEntry fragment to IsID.
func TestIsEntryMatchesIsID(t *testing.T) {
	s := newNode(t, testKey()).Store
	id := rand.Text()
	ids := []string{id, strings.ToLower(id), strings.Repeat("A", 15), strings.Repeat("A", 16),
		strings.Repeat("A", 64), strings.Repeat("A", 65), "AAAA/AAAAAAAAAAAAAA", "rates/2026-12-01",
		strings.Repeat("A", 15) + "1", strings.Repeat("A", 15) + "8", ""}
	q := "SELECT " + strings.ReplaceAll(isEntry, "entity", "?1")
	for _, v := range ids {
		var got bool
		if err := s.db.QueryRow(q, v).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := IsID(v); got != want {
			t.Errorf("SQL isEntry(%q) = %v; IsID = %v", v, got, want)
		}
	}
}

func TestImport(t *testing.T) {
	s := newNode(t, testKey()).Store
	file := []Entry{expense("Кофе", 15000), expense("Кофе", 15000), expense("Кот", 70000)}
	FillImportIDs(file)
	if file[0].ID == file[1].ID || !IsID(file[0].ID) {
		t.Fatalf("two equal coffees got IDs %q and %q", file[0].ID, file[1].ID)
	}
	again := []Entry{expense("Кофе", 15000), expense("Кофе", 15000), expense("Кот", 70000)}
	FillImportIDs(again)
	again[0].Author = "Мама" // another device signs unsigned rows with its own name
	if again[0].ID != file[0].ID {
		t.Fatal("the same file got different IDs on a second read")
	}

	if n, err := s.Import(file); err != nil || n != 3 {
		t.Fatalf("first import added %d, %v; want 3", n, err)
	}
	if got := month(t, s); len(got) != 3 || got[0].Author != "Папа" {
		t.Fatalf("after import: %+v", got)
	}
	// Edited and deleted after the import: importing the file again must not undo either.
	edited := file[2]
	edited.Note = "корм на месяц"
	mustSave(t, s, edited)
	if err := s.Delete(file[0].ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Import(again); err != nil || n != 0 {
		t.Fatalf("second import added %d, %v; want 0", n, err)
	}
	got := month(t, s)
	if len(got) != 2 || !slices.ContainsFunc(got, func(e Entry) bool { return e.Note == "корм на месяц" }) {
		t.Fatalf("second import reverted an edit or brought back a delete: %+v", got)
	}

	if _, err := s.Import([]Entry{{ID: "rates/2026-12-01", Kind: Expense}}); err == nil {
		t.Fatal("imported into a rates entity")
	}
	if !IsID(rand.Text()) || IsID("") || IsID("abc") {
		t.Fatal("IsID disagrees with rand.Text")
	}
}

// TestDayOrder: within a day the entry filed last comes first, and a statement's entries go below the typed ones,
// however late it was imported.
func TestDayOrder(t *testing.T) {
	s := newNode(t, testKey()).Store
	bread := mustSave(t, s, expense("Хлеб", 100))
	mustSave(t, s, expense("Молоко", 200))
	file := []Entry{expense("Банк", 300)}
	FillImportIDs(file)
	if _, err := s.Import(file); err != nil {
		t.Fatal(err)
	}
	mustSave(t, s, expense("Сыр", 400))
	edited := bread
	edited.Amount = 150
	if err := s.Update(bread, edited); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range month(t, s) {
		got = append(got, e.Category)
	}
	if want := []string{"Сыр", "Молоко", "Хлеб", "Банк"}; !slices.Equal(got, want) {
		t.Errorf("the day lists %v, want %v", got, want)
	}
}

// TestImportYieldsToEdits: Papa imports a file and edits an entry, then Mama, not synced yet, imports the same file.
func TestImportYieldsToEdits(t *testing.T) {
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	file := []Entry{expense("Прочее", 15000)}
	FillImportIDs(file)
	if _, err := papa.Store.Import(file); err != nil {
		t.Fatal(err)
	}
	edited := file[0]
	edited.Category, edited.Note = "Дети", "кружок"
	if err := papa.Store.Update(file[0], edited); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond) // by the clock Mama's import is the later write
	if _, err := mama.Store.Import(file); err != nil {
		t.Fatal(err)
	}
	mustSync(t, papa, serve(t, mama))
	assertConverged(t, papa, mama)
	if got := month(t, mama.Store); len(got) != 1 || got[0].Category != "Дети" || got[0].Note != "кружок" {
		t.Fatalf("Mama's import undid Papa's edit: %+v", got)
	}
}

// TestEditAfterFirstImportGoesByTheClock: imported cells carry no clock, so they must not hold the next edit in 1970,
// where it would lose to any older edit of another device.
func TestEditAfterFirstImportGoesByTheClock(t *testing.T) {
	s := newNode(t, testKey()).Store
	file := []Entry{expense("Прочее", 15000)}
	FillImportIDs(file)
	if _, err := s.Import(file); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UnixMilli()
	edited := file[0]
	edited.Note = "кружок"
	if err := s.Update(file[0], edited); err != nil {
		t.Fatal(err)
	}
	cells, err := s.All()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cells, func(c Cell) bool { return c.Field == "note" })
	if i < 0 || cells[i].TS < before {
		t.Fatalf("the edit is stamped %+v, before %d", cells[max(i, 0)], before)
	}
}

// TestCheckedSurvivesEdit: checked round-trips through Import and Entries, and an edit of another field through
// the entry form (Update) or a save that does not carry the field leaves it alone.
func TestCheckedSurvivesEdit(t *testing.T) {
	s := newNode(t, testKey()).Store
	es := []Entry{{ID: "AAAAAAAAAAAAAAAAAAAAAAAAAA", Kind: Expense, Date: "2026-12-01", Category: "Прочее",
		Amount: 100, Currency: "RUB", Note: "выписка", Checked: "import"}}
	if n, err := s.Import(es); err != nil || n != 1 {
		t.Fatalf("Import added %d, %v; want 1", n, err)
	}
	got := month(t, s)
	if len(got) != 1 || got[0].Checked != "import" {
		t.Fatalf("Entries() = %+v; want the import mark", got)
	}
	was := got[0]
	edited := was
	edited.Note = "правка"
	if err := s.Update(was, edited); err != nil {
		t.Fatal(err)
	}
	got = month(t, s)
	if len(got) != 1 || got[0].Note != "правка" || got[0].Checked != "import" {
		t.Fatalf("after an edit: %+v; want the new note and the import mark", got)
	}
	// An older form that does not know the field saves the entry without it: the mark must stay.
	stale := got[0]
	stale.Checked, stale.Note = "", "ещё правка"
	if _, err := s.Save(stale); err != nil {
		t.Fatal(err)
	}
	got = month(t, s)
	if len(got) != 1 || got[0].Note != "ещё правка" || got[0].Checked != "import" {
		t.Fatalf("after a save without the field: %+v; want the new note and the import mark", got)
	}
}

// TestIcons: an icon chosen for a category reaches the other device and goes along with every rename, back to an old
// name too. It gives way to the icon of a category in use, and to one picked for the new name on a device not synced yet.
func TestIcons(t *testing.T) {
	a, b := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	sync := func() {
		t.Helper()
		for _, d := range [][2]*Store{{a, b}, {b, a}} {
			cells, err := d[0].All()
			if err == nil {
				_, err = d[1].Merge(cells)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(category, icon string) {
		t.Helper()
		sync()
		for _, s := range []*Store{a, b} {
			if got, err := s.Icons(); err != nil || got[category] != icon {
				t.Errorf("%s has the icon %q, %v; want %q on both devices", category, got[category], err, icon)
			}
		}
	}
	set := func(s *Store, category, icon string) {
		t.Helper()
		if err := s.SetIcon(category, icon); err != nil {
			t.Fatal(err)
		}
	}
	rename := func(from, to string) {
		t.Helper()
		mustSave(t, a, expense(from, 100))
		if n, err := a.RenameCategory(Expense, from, to); err != nil || n == 0 {
			t.Fatalf("RenameCategory(%s, %s) = %d, %v", from, to, n, err)
		}
	}
	set(a, "Рыбалка", "fish")
	want("Рыбалка", "fish")
	rename("Рыбалка", "Хобби")
	want("Хобби", "fish")
	set(b, "Хобби", "tent")
	want("Хобби", "tent")
	rename("Хобби", "Рыбалка")
	want("Рыбалка", "tent")

	mustSave(t, a, expense("Кот", 100))
	set(a, "Кот", "") // back to its letter: a choice too
	set(a, "Рыбалка", "fish")
	rename("Рыбалка", "Кот")
	want("Кот", "")

	set(b, "Отдых", "tree") // a has not heard of it, and its own pick is newer
	set(a, "Дача", "flower")
	rename("Дача", "Отдых")
	want("Отдых", "tree")
	if es, err := a.Entries(); err != nil || len(es) != 5 {
		t.Errorf("icons show up as entries: %+v, %v", es, err)
	}
}

func TestKin(t *testing.T) {
	a, b := newNode(t, testKey()).Store, newNode(t, testKey()).Store
	for _, acct := range []map[string]string{{"7770123456": "MISS JANE DOE"}, {"40817810000000000002": "Иванов Иван Иванович"}} {
		if err := a.AddKin("accounts", acct); err != nil {
			t.Fatal(err)
		}
	}
	cells, err := a.All()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Merge(cells); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"7770123456": "MISS JANE DOE", "40817810000000000002": "Иванов Иван Иванович"}
	for _, s := range []*Store{a, b} {
		if got, err := s.Kin("accounts"); err != nil || !maps.Equal(got, want) {
			t.Errorf("Kin(accounts) = %q, %v; want %q on both devices", got, err, want)
		}
		if got, err := s.Kin("transfers"); err != nil || len(got) != 0 {
			t.Errorf("Kin(transfers) = %q, %v; want none", got, err)
		}
		if es, err := s.Entries(); err != nil || len(es) != 0 {
			t.Errorf("family facts show up as entries: %+v, %v", es, err)
		}
	}
}
