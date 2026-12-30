package ui

import (
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// TestE2ECategoryPicked: a word typed on the category field, in either language or meaning about the same, brings up
// the category there is, and Enter takes it.
func TestE2ECategoryPicked(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	typed := func(q string) *entry {
		t.Helper()
		test.Type(d.item("Категория").(fyne.Focusable), q[:1]) // the letter that opens the window is not lost
		search := d.w.Canvas().Focused().(*entry)
		test.Type(search, q[1:])
		if search.Text != q {
			t.Fatalf("typed %q, the search holds %q", q, search.Text)
		}
		return search
	}
	d.tap("Добавить")
	save := func() *formButton {
		return find(d.screen(), func(b *formButton) bool { return b.Text == "Сохранить" })
	}
	d.set(d.item("Сумма"), "700")
	if !save().Disabled() {
		t.Error("an entry can be saved without a category")
	}
	search := typed("pets")
	if got := d.offered(); !slices.Equal(got, []string{"[Питомцы]"}) || d.create() != nil {
		t.Errorf("pets offers %q, a new category %v; want Питомцы alone", got, d.create() != nil)
	}
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	d.want(d.value("Категория"), "Питомцы")
	if d.w.Canvas().Focused() != d.item("Категория").(fyne.Focusable) {
		t.Error("the keyboard does not go on from the category field")
	}
	if save().Disabled() {
		t.Error("an entry with a category and a sum cannot be saved")
	}
	d.form()
	d.wantRow("Питомцы", "700,00 RUB")

	// A word of about the same meaning finds it too, and may still become a category of its own.
	d.tap("Добавить")
	test.Tap(d.item("Категория").(fyne.Tappable))
	test.Type(d.w.Canvas().Focused(), "животные")
	if got := d.offered(); !slices.Equal(got, []string{"[Питомцы]"}) || d.create() == nil {
		t.Errorf("животные offers %q, a new category %v; want Питомцы and a new one", got, d.create() != nil)
	}
	test.Tap(find(d.screen(), func(a *tapArea) bool { return tileText(a) == "Питомцы" }))
	d.form(field{"Сумма", "50"})
	d.wantRow("Питомцы", "50,00 RUB")
}

// TestE2ECategoryMade: a category nobody has is made only by its button, not by Enter, and the family is offered it from
// then on, once, before the presets.
func TestE2ECategoryMade(t *testing.T) {
	test.NewTempApp(t)
	papa, mama := install(t, "Папа", family, "Русский"), install(t, "Мама", family, "Русский")
	papa.tap("Добавить")
	test.Tap(papa.item("Категория").(fyne.Tappable))
	search := papa.w.Canvas().Focused().(*entry)
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // nothing typed: nothing to take
	test.Type(search, "Вейп")
	if got := papa.offered(); len(got) > 0 {
		t.Errorf("Вейп offers %q, want none", got)
	}
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	add := papa.create()
	if add == nil {
		t.Fatal("Enter with nothing found closed the window")
	}
	test.Tap(add)
	papa.form(field{"Сумма", "900"})
	papa.wantRow("Вейп", "900,00 RUB")
	papa.add(field{"Категория", "вейп "}, field{"Сумма", "300"}) // another letter case joins the same category
	exchange(mama, papa)

	mama.tap("Добавить")
	test.Tap(mama.item("Категория").(fyne.Tappable))
	offered := mama.offered()
	if offered[0] != "Вейп" || offered[1] != "Продукты" || offered[len(offered)-1] != "Прочее" ||
		strings.Count(strings.ToLower(strings.Join(offered, " ")), "вейп") != 1 {
		t.Errorf("the window offers %q, want Вейп once, the presets, Прочее last", offered)
	}
	mama.w.Canvas().Focused().TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape}) // closes the window, not the form under it
	if got := mama.value("Категория"); got != "" {
		t.Errorf("Escape picked %q", got)
	}
	mama.form(field{"Тип", "Доход"}, field{"Категория", "Зарплата"}, field{"Сумма", "100"})
	mama.open("Зарплата")
	test.Tap(mama.item("Категория").(fyne.Tappable))
	if got := mama.offered(); !slices.Contains(got, "[Зарплата]") || slices.Contains(got, "Заправка") {
		t.Errorf("an income offers %q, want its own categories, the one it has marked", got)
	}
}

// TestE2ECategoryOpenedBySpace: the space bar opens the window with its search empty, though the space comes after its
// key and by then the search has the focus.
func TestE2ECategoryOpenedBySpace(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func(func())) { nextTurn = f }(nextTurn)
	var turns []func()
	nextTurn = func(f func()) { turns = append(turns, f) }
	d := install(t, "Папа", family, "Русский")
	d.tap("Добавить")
	c := d.w.Canvas()
	c.Focus(d.item("Категория").(fyne.Focusable))
	c.Focused().TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace}) // as the desktop driver does: the key, then its character
	c.Focused().TypedRune(' ')
	for _, f := range turns {
		f()
	}
	if search, ok := c.Focused().(*entry); !ok || search.Text != "" {
		t.Errorf("the space bar left %T in focus, want the window's search, empty", c.Focused())
	}
}

// TestE2ECategoryHeld: a finger that rests on the field or on a tile, which a phone takes for a long press, taps it.
func TestE2ECategoryHeld(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.tap("Добавить")
	test.TapSecondary(d.item("Категория").(fyne.SecondaryTappable))
	test.TapSecondary(find(d.screen(), func(a *tapArea) bool { return tileText(a) == "Питомцы" }))
	d.want(d.value("Категория"), "Питомцы")
}

// TestE2ECategoryWindowFits: on a small phone, with and without its keyboard, the search and Cancel stay on screen and
// no tile is cut at the side.
func TestE2ECategoryWindowFits(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme{}) // its font decides the width
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Очень длинное название категории нашей семьи"}, field{"Сумма", "100"})
	d.w.Resize(fyne.NewSize(360, 560))
	d.open("Очень длинное название категории нашей семьи")
	fits := func(what string, width float32) {
		t.Helper()
		s := find[*container.Scroll](d.screen(), nil)
		right := fyne.CurrentApp().Driver().AbsolutePositionForObject(s).X + s.Size().Width
		if need := s.Content.MinSize().Width; s.Size().Width < need || right > width {
			t.Errorf("%s: %.0f of %.0f show, up to %.0f on a phone %.0f wide", what, s.Size().Width, need, right, width)
		}
	}
	fits("the form", 360)
	d.w.Resize(fyne.NewSize(320, 560))
	test.Tap(d.item("Категория").(fyne.Tappable))
	cancel := find(d.screen(), func(b *widget.Button) bool { return b.Text == "Отмена" })
	search := find[*entry](d.screen(), nil)
	for _, q := range []string{"", "очень длинное название, какого ещё ни у кого нет"} {
		search.SetText(q)
		for _, height := range []float32{560, 300} {
			d.w.Resize(fyne.NewSize(320, height))
			inside(t, "the search", search, height)
			inside(t, "Cancel", cancel, height)
			fits("searched for "+q, 320)
		}
	}
}

// TestFindCategories: what is typed finds a category by its name in either language or by a word close to it, in any
// form of the word, and not by another word that starts alike. The one named in full comes first, then whole words.
func TestFindCategories(t *testing.T) {
	all := slices.Concat([]string{"Заправка", "Котлеты", "Коты", "Кот", "Рыбалка", "Музыка"}, slices.DeleteFunc(slices.Clone(expenseCategories), func(c string) bool { return c == "Заправка" }))
	for q, want := range map[string]string{
		"pets":        "Питомцы!",
		"PET":         "Питомцы, Заправка", // petrol
		"питом":       "Питомцы",
		"кот":         "Кот!, Коты, Питомцы, Котлеты",
		"каф":         "Кафе и рестораны",
		"eating out":  "Кафе и рестораны!",
		"еда":         "Продукты, Кафе и рестораны, Доставка еды",
		"такси":       "Такси!",
		"uber":        "Такси",
		"ремонт":      "Ремонт!, Автосервис, Мотосервис",
		"техника":     "Техника!",
		"доставка":    "Доставка еды",
		"food":        "Продукты, Кафе и рестораны, Доставка еды",
		"tax":         "Налоги, Такси",
		"поездка":     "Путешествия",
		"перевод":     "Визы и документы",
		"наличные":    "",
		"стирка":      "Уборка и стирка",
		"родители":    "Помощь близким",
		"hobby":       "Хобби",
		"автобус":     "Транспорт",                                       // though "авто" is Заправка's word, and it comes first
		"car":         "Автосервис, Заправка, Транспорт, Красота и уход", // Car repair, Personal care
		"house":       "Жильё, Дом и быт",                                // Household
		"кино":        "Развлечения",
		"жилье":       "Жильё!",
		"\x43порт":    "Спорт!", // a Latin C
		"  дом  и ":   "Дом и быт, Жильё",
		"рыб":         "Рыбалка, Хобби",
		"музыка":      "Музыка!, Подписки",
		"music":       "Подписки",            // a name of the family's own has no English, though the interface has the word
		"о":           "Образование, Одежда", // one letter goes by names alone
		"криптовалют": "",
		// other forms of a word
		"питомец":             "Питомцы",
		"животное":            "Питомцы",
		"собаки":              "Питомцы",
		"cats":                "Питомцы",
		"коты":                "Коты!, Кот, Питомцы",
		"подписка":            "Подписки",
		"виза":                "Визы и документы",
		"путешествие":         "Путешествия",
		"бензина":             "Заправка",
		"аптеку":              "Здоровье",
		"книга":               "Образование",
		"игрушка":             "Дети",
		"grocery":             "Продукты",
		"детский сад":         "Дети",
		"корм для кота":       "Коты, Кот, Питомцы",
		"кофе и день":         "Кафе и рестораны, Подарки",
		"подарок на праздник": "Подарки",
		// other words that start alike
		"газета": "", "деньги": "", "банкет": "", "сушилка": "", "светильник": "",
	} {
		found, named := findCategories(q, all)
		if named {
			found[0] += "!"
		}
		if got := strings.Join(found, ", "); got != want {
			t.Errorf("findCategories(%q) = %q, want %q", q, got, want)
		}
	}
}

// TestCategoryWords: every preset is found by other words in both languages.
func TestCategoryWords(t *testing.T) {
	for _, c := range slices.Concat(expenseCategories, incomeCategories) {
		if w := categoryWords[c]; !strings.ContainsFunc(w, isCyrillic) || !strings.ContainsFunc(w, isLatin) || w != fold(w) {
			t.Errorf("%s has the words %q, want some in Russian and in English, all in lower case and without ё", c, w)
		}
	}
	for c := range categoryWords {
		if !isPreset(c) {
			t.Errorf("%q is no preset", c)
		}
	}
}
