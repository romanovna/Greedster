package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// categoryWords are other words for a preset, in Russian and English: whoever types one is offered the preset. They
// only find it and are never stored. A word may stand under several presets. Of those found alike the first in the
// window's order leads, and Enter takes it: give a preset no word that means another one first, as "перевод" for a fee.
var categoryWords = map[string]string{
	"Продукты":            "еда магазин супермаркет гипермаркет рынок овощи фрукты мясо хлеб молоко вода чай пиво алкоголь food grocery supermarket market",
	"Кафе и рестораны":    "еда кофе кофейня столовая обед ужин завтрак пицца суши бар фастфуд cafe coffee restaurant lunch dinner breakfast pizza bar food",
	"Доставка еды":        "еда курьер готовая пицца суши food takeaway courier pizza",
	"Жильё":               "аренда квартира квартплата дом съем ипотека комната rent mortgage apartment flat house home",
	"Коммуналка":          "жкх свет вода газ электричество электроэнергия отопление мусор квартплата electricity water gas heating bills",
	"Связь":               "интернет телефон мобильный сотовый симка роуминг internet mobile sim wifi",
	"Подписки":            "музыка сервисы netflix spotify youtube music streaming",
	"Дом и быт":           "мебель посуда хозтовары бытовая химия furniture kitchen",
	"Уборка и стирка":     "клининг прачечная химчистка уборщица домработница горничная cleaner maid laundromat",
	"Техника":             "электроника телефон смартфон ноутбук компьютер планшет наушники телевизор холодильник гаджеты phone laptop computer tablet headphones appliances gadgets",
	"Ремонт":              "стройка стройматериалы инструменты краска обои плитка сантехника мастер repair building materials tools paint",
	"Транспорт":           "метро автобус электричка проезд парковка каршеринг самокат машина авто автомойка мойка bus metro subway parking car",
	"Такси":               "яндекс убер uber grab bolt cab ride",
	"Заправка":            "бензин топливо азс дизель машина авто gas petrol gasoline diesel car",
	"Автосервис":          "сто шиномонтаж шины запчасти ремонт техосмотр мойка машина авто repair garage mechanic tires",
	"Мотосервис":          "мотоцикл мопед скутер байк шиномонтаж шины запчасти ремонт техосмотр motorcycle scooter bike repair garage mechanic tires",
	"Здоровье":            "аптека врач доктор лекарства таблетки стоматолог зубной зубы клиника поликлиника больница анализы медицина pharmacy doctor medicine dentist clinic hospital",
	"Красота и уход":      "стрижка парикмахерская салон косметика маникюр барбершоп духи beauty haircut cosmetics salon barber nails",
	"Дети":                "ребенок игрушки детский сад садик кружок няня подгузники children child toys kindergarten nanny diapers",
	"Образование":         "учеба курсы школа университет книги репетитор school university courses books tutor study",
	"Одежда":              "обувь ботинки кроссовки куртка платье футболка джинсы shoes clothing wear",
	"Развлечения":         "кино кинотеатр театр игры концерт музей отдых cinema movies theatre games concert museum fun",
	"Хобби":               "увлечение рукоделие творчество коллекция рыбалка охота hobby craft collection fishing hunting",
	"Спорт":               "фитнес спортзал тренировка бассейн йога тренажерный зал fitness gym pool yoga",
	"Путешествия":         "отпуск билеты отель гостиница самолет поезд поездка тур flight hotel tickets trip vacation train",
	"Питомцы":             "питомец животные кот кошка собака щенок корм ветеринар зоомагазин animals cat dog vet",
	"Подарки":             "подарок цветы букет праздник день рождения открытка presents flowers birthday",
	"Помощь близким":      "родители родные родственники мама папа бабушка дедушка parents relatives mother father",
	"Кредиты":             "долги рассрочка банк ипотека займ credit debt bank mortgage",
	"Страховка":           "осаго каско дмс полис страхование policy",
	"Налоги":              "штраф пошлина госпошлина ндфл tax fines duty",
	"Комиссии банка":      "обслуживание commission charge",
	"Визы и документы":    "паспорт загранпаспорт нотариус справка перевод мфц passport notary papers",
	"Благотворительность": "пожертвование помощь донат фонд donation donate help",
	"Зарплата":            "аванс оклад зп работа wage payroll pay job",
	"Премия":              "бонус тринадцатая award",
	"Фриланс":             "заказ подработка проект клиент gig project client",
	"Проценты":            "вклад депозит накопительный банк deposit savings bank",
	"Инвестиции":          "акции облигации дивиденды биржа фонд stocks bonds dividends shares",
	"Сдача жилья":         "аренда квартира квартиранты rent tenants",
	"Кэшбэк":              "кешбек кэшбек бонусы баллы cash back points",
	"Возвраты":            "возмещение компенсация return reimbursement",
	"Налоговый вычет":     "ндфл декларация налог deduction",
	"Пенсия и пособия":    "маткапитал материнский капитал детские выплаты стипендия allowance scholarship",
	"Продажа вещей":       "авито объявление sale second hand",
	"Прочее":              "разное другое misc",
}

// fold is s as compared in a search: in any letter case, with ё or е.
func fold(s string) string { return strings.ToLower(yo.Replace(s)) }

// stems are the words of s without their endings, so that "подписка" and "подписки" are one, and "газета" is not "газ".
// One-letter words, as the "и" of "Дом и быт", say nothing.
func stems(s string) (out []string) {
	for _, w := range strings.Fields(s) {
		r := []rune(w)
		if len(r) < 2 {
			continue
		}
		for len(r) > 2 && strings.ContainsRune("аеиоуыэюяйьs", r[len(r)-1]) {
			r = r[:len(r)-1]
		}
		out = append(out, string(r))
	}
	return out
}

// findCategories are those of all (as stored) that fit q, what someone typed so far: first the one q names in full,
// then those that share a word with q, whatever its ending, then those with a word that starts with q. A word of the
// name, in either language, goes before one of categoryWords. named reports whether q names one in full.
func findCategories(q string, all []string) (found []string, named bool) {
	key := categoryKey(q, all)
	q = fold(tidyCategory(q))
	typed := stems(q)
	shares := func(words string) bool {
		return slices.ContainsFunc(stems(words), func(w string) bool { return slices.Contains(typed, w) })
	}
	starts := func(words string) bool { return strings.Contains(" "+words, " "+q) }
	const none = 5
	rank := func(c string) int {
		name, near := fold(c), categoryWords[c]
		if isPreset(c) {
			name += " " + fold(en[c])
		}
		if c == delivery { // "еда" is groceries first, though the word is in this name
			name = "доставка delivery"
		}
		switch {
		case c == key:
			return 0
		case shares(name):
			return 1
		case shares(near):
			return 2
		case starts(name):
			return 3
		case utf8.RuneCountInString(q) > 1 && starts(near): // one letter starts too many words
			return 4
		}
		return none
	}
	found = slices.DeleteFunc(slices.Clone(all), func(c string) bool { return rank(c) == none })
	slices.SortStableFunc(found, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	return found, slices.Contains(all, key)
}

// oftenShown is how many of the family's most used categories come first: a row of tiles.
const oftenShown = 4

// allCategories lists the categories to pick from for kind, as stored: those the family uses most, then the presets
// and its own, "Прочее" last: it says nothing as a shortcut.
func (u *ui) allCategories(kind string) (often, rest []string) {
	presets := expenseCategories
	if kind == ledger.Income {
		presets = incomeCategories
	}
	used, _ := u.store.Categories(kind) // on error the presets alone still make a working form
	for _, c := range used {
		if c != other && len(often) < oftenShown {
			often = append(often, c)
		}
	}
	for _, c := range slices.Concat(presets, used) {
		if c != other && !slices.Contains(often, c) && !slices.Contains(rest, c) {
			rest = append(rest, c)
		}
	}
	return often, append(rest, other)
}

// buttonIcon is a category's icon for a button, in its colour; a dot for one that goes by its first letter.
func (u *ui) buttonIcon(kind, category string) fyne.Resource {
	icon := u.categoryIcon(category)
	if icon == nil {
		icon = dotIcon
	}
	return theme.NewColoredResource(icon, ink(categoryColor(ledger.Entry{Kind: kind, Category: category})))
}

// categoryField shows an entry's category by icon and name; a tap, or a letter typed on it, opens the window to pick
// another. So a category is only made on purpose, not by a slip in the name of one there is.
type categoryField struct {
	widget.Button
	u              *ui
	kind, category string // as stored; no category yet is ""
	OnChanged      func(category string)
	onValid        func(error)
}

func (u *ui) newCategoryField(kind, category string) *categoryField {
	f := &categoryField{u: u}
	f.Alignment, f.OnTapped = widget.ButtonAlignLeading, func() { f.open("") }
	f.ExtendBaseWidget(f)
	f.set(kind, category)
	return f
}

// set shows category of kind and reports it.
func (f *categoryField) set(kind, category string) {
	f.kind, f.category = kind, category
	f.Text, f.Icon = tr("Выбрать"), theme.GridIcon()
	if category != "" {
		const width = 200 // of a 320 px phone, beside the icon
		f.Text, f.Icon = shorten(categoryName(category), width, buttonText), f.u.buttonIcon(kind, category)
	}
	f.Refresh()
	if f.OnChanged != nil {
		f.OnChanged(category)
	}
	if f.onValid != nil {
		f.onValid(f.Validate())
	}
}

// Validate keeps Save off until there is a category.
func (f *categoryField) Validate() error {
	if f.category == "" {
		return errors.New(tr("укажите категорию"))
	}
	return nil
}

func (f *categoryField) SetOnValidationChanged(changed func(error)) { f.onValid = changed }

// TappedSecondary takes a long press for a tap, as a tile does.
func (f *categoryField) TappedSecondary(*fyne.PointEvent) { nextTurn(func() { f.open("") }) }

func (f *categoryField) TypedRune(r rune) {
	if r != ' ' { // its key opens the window
		f.open(string(r))
	}
}

func (f *categoryField) TypedKey(e *fyne.KeyEvent) {
	if e.Name == fyne.KeySpace {
		nextTurn(func() { f.open("") }) // the space itself comes after its key, and would land in the search
		return
	}
	typeInto(f, &f.Button, e)
}

// open shows the categories of the field's kind as tiles, under a search that already holds q: typing leaves those
// that fit, and Enter takes the first, marked. Only a button makes a name nobody has yet: a new category is rare, and one
// made by a slip goes to the whole family.
func (f *categoryField) open(q string) {
	u := f.u
	often, rest := u.allCategories(f.kind)
	all := slices.Concat(often, rest)
	mobile := fyne.CurrentDevice().IsMobile()

	var d dialog.Dialog
	pick := func(category string) {
		u.w.Canvas().Unfocus() // puts a phone's keyboard away
		d.Hide()
		if !mobile { // on a phone the focus is for typing only
			u.w.Canvas().Focus(f)
		}
		f.set(f.kind, category)
	}
	list := container.NewVBox()
	sides := layout.NewCustomPaddedLayout(0, 0, theme.Padding(), theme.Padding())
	view := &formView{w: u.w, scroll: container.NewVScroll(container.New(sides, list))}
	grid := func(categories []string, marked string) fyne.CanvasObject {
		// No wider than on a 360 px phone: opened with the phone on its side, they fit it upright as well.
		width := min((view.MinSize(nil).Width-(oftenShown-1)*theme.Padding())/oftenShown, 77)
		g := container.NewGridWithColumns(oftenShown)
		for _, c := range categories {
			first, second := twoLines(categoryName(c), tileRoom(width))
			hue := categoryColor(ledger.Entry{Kind: f.kind, Category: c})
			tile := newTile(width, hue, u.categoryIcon(c), first, second, false, c == marked)
			g.Add(newTapArea(tile, func() { pick(c) }))
		}
		return g
	}
	head := func(s string) fyne.CanvasObject { return widget.NewRichText(caption(s)) }

	search := newEntry()
	search.SetPlaceHolder(tr("Поиск или новая категория"))
	take := func() {} // what Enter does
	fill := func(q string) {
		take = func() {}
		if strings.TrimSpace(q) == "" {
			list.Objects = []fyne.CanvasObject{grid(rest, f.category)}
			if len(often) > 0 {
				list.Objects = []fyne.CanvasObject{head(tr("Частые")), grid(often, f.category), head(tr("Все")), grid(rest, f.category)}
			}
			return
		}
		found, named := findCategories(q, all)
		list.Objects = nil
		if len(found) > 0 {
			take = func() { pick(found[0]) }
			list.Add(grid(found, found[0]))
		}
		if !named {
			name := categoryKey(q, all)
			const width = 140 // of a 320 px phone, beside the rest of the button
			b := newFormButton(fmt.Sprintf(tr("Создать «%s»"), shorten(categoryName(name), width, buttonText)), theme.ContentAddIcon(), func() { pick(name) })
			b.Alignment = widget.ButtonAlignLeading
			list.Add(b)
		}
	}
	search.SetText(q)
	search.CursorColumn = utf8.RuneCountInString(q)
	fill(q)

	tiles := container.New(view, view.scroll)
	search.OnChanged = func(q string) {
		fill(q)
		list.Refresh()
		view.scroll.ScrollToTop()
	}
	search.OnSubmitted = func(string) { take() }
	d = dialog.NewCustom(tr("Категория"), tr("Отмена"), container.NewBorder(search, nil, nil, nil, tiles), u.w)
	view.frame = d.MinSize().Height - tiles.MinSize().Height
	u.openDialog(d)
	d.Resize(d.MinSize())
	if !mobile { // there the keyboard would cover the tiles before anyone asked to type
		u.w.Canvas().Focus(search)
	}
}

// twoLines splits a category's name over a tile's two lines, as many words on the first as fit in room.
func twoLines(name string, room float32) (first, second string) {
	for i, word := range strings.Fields(name) {
		switch longer := strings.TrimSpace(first + " " + word); {
		case i == 0 || second == "" && captionWidth(longer, false) <= room:
			first = longer
		default:
			second = strings.TrimSpace(second + " " + word)
		}
	}
	return first, second
}
