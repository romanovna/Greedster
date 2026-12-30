package ui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

// topic is something a family asks about in words its entries need not hold: "бензин" is all of "Заправка" and a
// LUKOIL left in "Прочее". A category is about a topic when its name has one of the words, be it the family's own "АЗС".
// An entry is too when its note has one of the words or shops, unless the family filed it elsewhere than under home or
// "Прочее": a coffee from LUKOIL under "Кафе и рестораны" is no fuel. A word stands under one topic only and must mean
// all of it, so a sum is never of more than was asked: "такси" is not all of "Транспорт", it is a topic of its own.
type topic struct {
	home  string // the preset entries on it are filed under
	words string // in Russian and English
	shops string // chains and others that sell just that, as notes name them, a comma between; "?" after a name that means
	// other things too, a hotel or a dinner: a search finds it, but no payment is filed by it (shopHome)
}

var topics = []topic{
	{"Продукты", "продукты супермаркет гипермаркет grocery groceries supermarket",
		"пятерочка, pyaterochka, перекресток, perekrestok, магнит, magnit, дикси, dixy, ашан, auchan, лента, lenta, вкусвилл, vkusvill, makro, lotus?, lotuss, lotus s, cp axtra, ซีพี แอ็กซ์ตร้า, big c, 7 eleven, lidl, aldi, billa, tesco, puregold"},
	{"Кафе и рестораны", "кафе ресторан рестораны общепит cafe restaurant kafe restoran",
		"макдоналдс, mcdonald, mcdonalds, mcd, minor food, kfc, burger king, бургер кинг, вкусно и точка, додо пицца, dodo pizza, starbucks, cafe amazon, inthanin, subway?, шоколадница"},
	{"Доставка еды", "доставка delivery",
		"яндекс еда, yandex eda, delivery club, деливери клаб, foodpanda, grab food, grabfood, uber eats, line man?, lineman?"},
	{"Жильё", "жилье квартира housing apartment", ""},
	{"Коммуналка", "коммуналка коммунальные жкх жку квартплата utilities", "мосэнергосбыт, водоканал, фкр, fkr"},
	{"Связь", "связь telecom", "мтс?, mts?, билайн, beeline, мегафон, megafon, теле2, tele2, yota, ростелеком, rostelecom, ais, dtac, truemove"},
	{"Подписки", "подписка подписки subscription", "netflix, spotify, youtube, яндекс плюс, yandex plus, icloud, google one, кинопоиск, kinopoisk, okko?"},
	{"Дом и быт", "быт хозтовары household", "икеа, ikea, fix price, hoff, zara home"},
	{"Уборка и стирка", "уборка стирка cleaning laundry", "qlean, otteri"},
	{"Техника", "техника электроника electronics",
		"днс, dns, м видео, m video, мвидео, mvideo, ситилинк, citilink, эльдорадо?, eldorado?, jib computer, banana it, power buy, powerbuy, istudio"},
	{"Ремонт", "ремонт renovation",
		"леруа мерлен, leroy merlin, лемана про, lemana pro, стд петрович, std petrovich, thai watsadu, dohome, homepro?, home pro?"},
	{"Транспорт", "транспорт проезд transport", "метрополитен, мосгортранс, bts?, mrt?"},
	{"Такси", "такси taxi", "яндекс go, yandex go, яндекс такси, yandex taxi, uber?, grab?, bolt?, ситимобил, citymobil, indrive"},
	{"Заправка", "заправка бензин топливо азс горючее дизель солярка fuel petrol gasoline diesel",
		"лукойл, lukoil, газпромнефть, gazpromneft, роснефть, rosneft, татнефть, tatneft, башнефть, shell?, ptt, bangchak, caltex, esso, petron, orlen, omv"},
	{"Автосервис", "автосервис autoservice", ""},
	{"Мотосервис", "мотосервис motoservice", ""},
	{"Здоровье", "здоровье медицина health medicine medical", ""},
	{"Здоровье", "аптека лекарства apteka pharmacy drugstore", "ригла, rigla, горздрав, gorzdrav, столички, еаптека, eapteka"},
	{"Здоровье", "врач доктор клиника поликлиника doctor clinic", "стоматолог, стоматология, dentist, инвитро, invitro, гемотест, gemotest, медси, medsi"},
	{"Красота и уход", "красота beauty", "парикмахерская, барбершоп, barbershop, лэтуаль, letual, рив гош, золотое яблоко, магнит косметик, magnit kosmetik"},
	{"Дети", "дети детям детей ребенок kids children", "детский мир, detmir"},
	{"Образование", "образование учеба education", ""},
	{"Одежда", "одежда clothes clothing", "uniqlo, zara, lamoda, gloria jeans"},
	{"Развлечения", "развлечения досуг entertainment leisure", ""},
	{"Хобби", "хобби hobby hobbies", ""},
	{"Спорт", "спорт sport", "спортмастер, sportmaster, декатлон, decathlon"},
	{"Путешествия", "путешествия поездка поездки travel trip", "аэрофлот, aeroflot, airasia, booking com, agoda, airbnb, островок?, ostrovok?"},
	{"Питомцы", "питомцы питомец животные pets", "четыре лапы, petshop"},
	{"Подарки", "подарок подарки gift", ""},
	{"Помощь близким", "близким родным support", ""},
	{"Кредиты", "кредит долги loan debt", ""},
	{"Страховка", "страховка страхование insurance", "росгосстрах, ингосстрах, альфастрахование, согаз"},
	{"Налоги", "налог tax taxes", "фнс"},
	{"Комиссии банка", "комиссия комиссии commission fee", ""},
	{"Визы и документы", "визы документы documents", ""},
	{"Благотворительность", "благотворительность пожертвование пожертвования донаты charity donation", ""},
	{"Зарплата", "зарплата зп salary wage", ""},
	{"Премия", "премия бонус bonus", ""},
	{"Фриланс", "фриланс подработка freelance", ""},
	{"Проценты", "проценты interest", ""},
	{"Инвестиции", "инвестиции investment investments", ""},
	{"Сдача жилья", "сдача rental", ""},
	{"Кэшбэк", "кэшбэк кешбэк кэшбек кешбек cashback", ""},
	{"Возвраты", "возврат возвраты refund", ""},
	{"Налоговый вычет", "вычет вычеты deduction", ""},
	{"Пенсия и пособия", "пенсия пособие пособия pension benefits", ""},
	{"Продажа вещей", "продажа sold", ""},
}

// cameFrom names, for a preset that took chains over from another, that other one: entries filed there stay until the
// family moves one of the chain (saveEdit), and a search for "такси" still finds them.
var cameFrom = map[string]string{"Такси": "Транспорт", "Ремонт": "Дом и быт"}

// other is the preset for what fits none, where a statement puts what the family has not filed yet.
const other = "Прочее"

// delivery is the preset for a meal brought home, eatingOut for one from the same chains that is not.
const delivery, eatingOut = "Доставка еды", "Кафе и рестораны"

// topicSet holds topics by their place in topics, a bit each.
type topicSet uint64

// topicStems are the topics' words without their endings, topicShops their shops as bare spells them, soleShops those of
// them without a "?".
var topicStems, topicShops, soleShops = func() (stem, shops, sole [][]string) {
	for _, t := range topics {
		stem = append(stem, stems(fold(t.words)))
		var names, only []string
		for _, s := range strings.Split(t.shops, ",") {
			name := bare(s)
			if name == " " {
				continue
			}
			names = append(names, name)
			if !strings.HasSuffix(s, "?") {
				only = append(only, name)
			}
		}
		shops, sole = append(shops, names), append(sole, only)
	}
	return stem, shops, sole
}()

// bare is s as its bare words in small letters, a space around each, so a shop is found whole: PTT is not in OPTTION.
// Numbers of 4 digits and more are codes: "YANDEX*4121*GO" is " yandex go ".
func bare(s string) string {
	words := strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	words = slices.DeleteFunc(words, func(w string) bool { return len(w) >= 4 && strings.Trim(w, "0123456789") == "" })
	return " " + strings.Join(append(words, ""), " ")
}

// shopHome is the preset for payments to the shop e's note names, by the shops of topics that sell nothing else; "" where
// it names none, or a word or shop of a topic at home elsewhere: PTT is fuel, "CAFE AMAZON PTT" is not. A name that means
// several things is at home in "Прочее": one ride with Grab does not make its dinners transport.
func shopHome(e ledger.Entry) (home string) {
	if e.Kind != ledger.Expense {
		return ""
	}
	name, _, _ := strings.Cut(importer.Shop(e.Note), ",") // a bank may print the address after it, with a mall's name in it
	shop, said, known, brought := bare(name), topicsNamed(name), false, false
	for i, t := range topics {
		sold := slices.ContainsFunc(soleShops[i], func(s string) bool { return strings.Contains(shop, s) })
		if !sold && said&(1<<i) == 0 {
			continue
		}
		if !sold && t.home == delivery { // groceries brought home are groceries still
			brought = true
			continue
		}
		if home != "" && home != t.home {
			return ""
		}
		home, known = t.home, known || sold
	}
	if known && brought && home == eatingOut {
		return delivery
	}
	if known {
		return home
	}
	if slices.ContainsFunc(topicShops, func(names []string) bool { return slices.Contains(names, shop) }) {
		return other
	}
	return ""
}

// topicsOf are the topics a word typed asks for, whatever its ending. Half typed, from 4 letters on, it is enough:
// "бенз" is "бензин", but "газ" is not "газета".
func topicsOf(word string) (set topicSet) {
	for _, typed := range stems(bare(word)) {
		same := forms(typed)
		half := utf8.RuneCountInString(typed) >= 4 && typed != "поезд" // a train is no half of "поездка"
		for i, words := range topicStems {
			if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(same, w) || half && strings.HasPrefix(w, typed) }) {
				set |= 1 << i
			}
		}
	}
	return set
}

// forms are the stem of a folded word, and that without what else a Russian case ends it with: "продуктов" is "продукт",
// "подписок" is "подписк".
func forms(word string) []string {
	out := stems(word)
	for _, w := range out {
		for _, end := range []string{"ов", "ев", "ам", "ям", "ах", "ях", "ом", "ем"} {
			if cut, ok := strings.CutSuffix(w, end); ok {
				out = append(out, cut)
			}
		}
		if cut, ok := strings.CutSuffix(w, "ок"); ok {
			out = append(out, cut+"к")
		}
	}
	return out
}

// topicsNamed are the topics whose words s has, whole.
func topicsNamed(s string) (set topicSet) {
	said := stems(bare(s))
	for i, words := range topicStems {
		if slices.ContainsFunc(said, func(w string) bool { return slices.Contains(words, w) }) {
			set |= 1 << i
		}
	}
	return set
}

// topicsAbout are the topics e is about.
func topicsAbout(e ledger.Entry) topicSet {
	set := topicsNamed(e.Category)
	shop, noted := "", topicSet(0) // worked out only for an entry that some topic is at home with
	for i, t := range topics {
		was, moved := cameFrom[t.home]
		filed := e.Category == t.home || moved && e.Category == was
		if !filed && isPreset(e.Category) {
			set &^= 1 << i // "Сдача жилья" is about no "Жильё"
		}
		if !filed && e.Category != other {
			continue
		}
		if shop == "" {
			shop, noted = bare(importer.Shop(e.Note)), topicsNamed(e.Note)
		}
		if noted&(1<<i) != 0 || slices.ContainsFunc(topicShops[i], func(s string) bool { return strings.Contains(shop, s) }) {
			set |= 1 << i
		}
	}
	return set
}
