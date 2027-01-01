package ui

import (
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// tip says what one part of the app does. All of them are listed in settings; those with a key also stand once on the
// page they are about, until closed.
type tip struct {
	key         string              // names it among those closed, see showTips: a new key shows it to everyone again
	hue         fyne.ThemeColorName // of icon, none for a picture
	icon        fyne.Resource
	title, text string // text is of paragraphs, a line each
	do          string // the button of its card on a page, empty for none
	open        func() // goes to what it is about
}

// paragraphs are those of t's text, none if it is empty.
func (t tip) paragraphs() []string {
	return strings.FieldsFunc(t.text, func(r rune) bool { return r == '\n' })
}

// chip is t's icon as drawn.
func (t tip) chip() fyne.CanvasObject {
	if t.hue == "" {
		return newPicture(t.icon, 32, 32)
	}
	return hued(t.hue, t.icon)
}

// guide is every tip there is: about the entries, about each section of Totals in their order, about the family.
func (u *ui) guide() (entries, totals, family []tip) {
	remove, load := tr("Чтобы удалить, нажмите и удерживайте."), tr("Можно и так: нажмите и удерживайте «+» внизу.")
	months := tr("Проведите пальцем по шапке влево или вправо либо нажмите стрелку. Чтобы выбрать любой другой месяц, нажмите на название.")
	if !fyne.CurrentDevice().IsMobile() {
		remove, load = tr("Чтобы удалить, щёлкните правой кнопкой мыши."), tr("Можно и так: щёлкните правой кнопкой по «+» внизу.")
		months = tr("Стрелки вверху листают месяцы. Нажмите на название месяца, чтобы выбрать любой другой.")
	}
	list := func() { u.showPage(0) }
	section := func(i int) func() { return func() { u.showPage(1); u.showSection(i) } }
	goal, _ := u.store.Goal(now().Format("2006-01")) // on error the default
	entries = []tip{
		{"", categoryColors[1], theme.ContentAddIcon(), tr("Добавить запись"), tr("Нажмите «+» внизу, чтобы записать расход или доход. Валюта у каждой записи своя, а итоги считаются в основной валюте по курсу на дату записи. Её можно сменить в настройках."), "", u.addFromDock},
		{"statement", categoryColors[0], drawing("bank"), tr("Загрузить выписку банка"), tr("Операции из PDF станут записями. Известным магазинам приложение само поставит категорию, остальное попадёт в «Прочее».") + " " + load, tr("Загрузить"), u.importFile},
		{"edit", categoryColors[0], theme.DocumentCreateIcon(), tr("Изменить или удалить запись"), tr("Нажмите на запись, чтобы изменить её.") + " " + remove, "", list},
		{"find", categoryColors[2], theme.SearchIcon(), tr("Найти запись"), fmt.Sprintf(tr("Нажмите на категорию над списком, чтобы видеть только её записи. Поиск понимает магазины, суммы и даты: «бензин», «%s», «октябрь 2025»."), overBig()), "", list},
		{"", categoryColors[2], theme.CalendarIcon(), tr("Другой месяц"), months, "", list},
		{"", categoryColors[4], theme.HistoryIcon(), tr("Ежемесячные записи"), tr("Отметьте в записи «Повторять каждое…», и такая же будет появляться сама каждый месяц. Удобно для квартплаты, подписок и зарплаты."), "", u.addFromDock},
		{"", "", hamsterIcon(moodPlus), tr("Хомяк"), fmt.Sprintf(tr("Показывает, чем закончится месяц: грустит, если расходы превысят доходы, и доволен, если останется не меньше %d%% дохода. Эту цель можно сменить в настройках."), goal), "", list},
	}
	if Scan != nil {
		entries = slices.Insert(entries, 1, tip{"", categoryColors[5], theme.MediaPhotoIcon(), tr("Записать по чеку"), tr("Нажмите в новой записи «Сканировать чек» и наведите камеру на чек: сумма и дата впишутся сами."), "", u.addFromDock})
	}
	totals = []tip{
		{"overview", categoryColors[0], chartIcon, tr("Обзор"), tr("Доходы и расходы в сравнении с прошлым месяцем и с этим же месяцем год назад. Ниже видно, сколько осталось до обычных расходов."), "", section(sectionOverview)},
		{"categories", categoryColors[4], drawing("basket"), tr("Категории"), tr("Нажмите на категорию, чтобы увидеть, в каких магазинах и сколько потрачено за месяц, за 12 месяцев или за всё время."), "", section(sectionCategories)},
		{"", categoryColors[3], theme.CalendarIcon(), tr("По дням"), tr("Чем ярче цвет, тем больше потрачено за день. Нажмите на день, чтобы увидеть его записи."), "", section(sectionDays)}, // the calendar says so itself
		{"trends", categoryColors[5], drawing("chart-line-up"), tr("Динамика"), tr("Что изменилось по сравнению с прошлым месяцем, кварталом или годом и в каких категориях. Здесь же видно, сколько отложено и закрыт ли квартал в плюсе."), "", section(sectionTrends)},
	}
	family = []tip{
		{"devices", categoryColors[5], drawing("device-mobile"), tr("Подключить другое устройство"), tr("На другом телефоне выберите «Войти по коду», нажмите «QR» и наведите камеру на код. На компьютере вставьте или впишите код: он в настройках семьи."), tr("Показать QR-код"), func() {
			code, err := u.store.Family()
			if err != nil {
				u.showError(err)
				return
			}
			u.asOwner(tr("Код семьи"), func() { u.showQR(code) })
		}},
		{"", categoryColors[2], theme.ViewRefreshIcon(), tr("Синхронизация"), tr("Устройства семьи сами обмениваются записями, когда Greedster открыт на них одновременно и они в одной сети Wi-Fi."), "", u.syncPage},
		{"", categoryColors[4], theme.UploadIcon(), tr("Передать записи файлом"), tr("Если устройства не бывают в одной сети Wi-Fi, сохраните файл семьи, отправьте его и загрузите на другом устройстве."), "", u.settingsMenu},
		{"", categoryColors[5], theme.HomeIcon(), tr("Несколько семей"), tr("Например, своя и бабушкина: их записи не смешиваются."), "", u.familyList},
		{"", categoryColors[3], theme.DeleteIcon(), tr("Если запись пропала"), tr("Удалённую запись можно вернуть, если она успела попасть в копию: Greedster сохраняет копию всех записей раз в день."), "", u.deletedEntries},
	}
	if AskOwner != nil {
		family = append(family, tip{"lock", categoryColors[1], drawing("key"), tr("Вход по отпечатку или PIN"), tr("Greedster будет спрашивать отпечаток или PIN телефона при запуске и после минуты вне экрана. Так записи не увидит тот, кому вы дали телефон."), tr("Настройки"), func() { u.showPage(2); u.settingsMenu() }})
	}
	return entries, totals, family
}

// guidePage lists every tip on the settings page; a tap goes to what it is about.
func (u *ui) guidePage() {
	card := func(tips []tip) fyne.CanvasObject {
		var rows []*menuRow
		for _, t := range tips {
			rows = append(rows, newMenuRow(t.chip(), t.title, t.open, t.text))
		}
		return menu(rows...)
	}
	entries, totals, family := u.guide()
	u.subPage(tr("Как пользоваться"), container.NewVBox(
		groupTitle(tr("Записи")), card(entries),
		groupTitle(tr("Итоги")), card(totals),
		groupTitle(tr("Семья и устройства")), card(family),
	))
}

// showTips puts on Entries and on the section of Totals on screen the first tip about it not closed yet, once the month
// has entries to try it on. Entries have several: after one is closed the next waits for another day or start. How a quarter
// closed comes before them, and after a new version.
func (u *ui) showTips() {
	seen, _ := u.home.Get("tips") // on error they show once more
	closed := strings.Fields(seen)
	entries, totals, family := u.guide()
	if joined, _ := u.store.Get("joined"); joined == "" && !othersSeen(u.store) { // the first thing a new family needs
		entries = append(family[:1:1], entries...)
	}
	if AskOwner != nil && !u.locks() { // after what the app is for
		entries = append(entries, family[len(family)-1])
	}
	news := u.newRelease()
	if news.key != "" {
		entries = append([]tip{news}, entries...)
	}
	section := totals[u.section : u.section+1]
	if u.section != sectionCategories && u.bases[u.month.AddDate(0, -1, 0).Format("2006-01")].Expense.Main == 0 {
		section = nil // they tell of a comparison, and there is nothing to compare with yet
	}
	for i, tips := range [][]tip{entries, section} {
		u.tips[i].RemoveAll()
		at := slices.IndexFunc(tips, func(t tip) bool { return t.key != "" && !slices.Contains(closed, t.key) })
		if i == 0 && (at < 0 || tips[at].key != news.key) {
			if card := u.quarterCard(); card != nil {
				u.tips[i].Add(offEdges(card))
				continue
			}
		}
		if at < 0 || tips[at].key != news.key && (len(u.entries) == 0 || i == 0 && u.tipped) {
			continue
		}
		card := u.tipCard(tips[at], func() error { return u.home.Set("tips", strings.Join(append(closed, tips[at].key), " ")) }, tips[at].key == news.key)
		if i == 0 { // the totals keep off the edges themselves
			card = offEdges(card)
		}
		u.tips[i].Add(card)
	}
	setVisible(u.tips[1], len(u.tips[1].Objects) > 0) // empty it still takes a gap; filter shows and hides the entries' one
}

// appVersion is the version of the app, empty if it was not packaged: Fyne calls such an app 0.0.1, and its test app
// nothing.
func appVersion() string {
	if v := fyne.CurrentApp().Metadata().Version; v != "0.0.1" {
		return v
	}
	return ""
}

// newRelease tells of a newer version of the app, until it is installed or closed: then it is back with the next one.
// It is empty without one.
func (u *ui) newRelease() tip {
	version := u.home.NewRelease(appVersion())
	if version == "" {
		return tip{}
	}
	text := ""
	if news := u.home.News(appVersion(), language); len(news) > 0 && news[0].Version == version {
		text = news[0].News[0] + "\n" // the rest is a tap away, see showNews
	}
	if !fyne.CurrentDevice().IsMobile() { // a phone offers to update by itself, and a word of the old one only misleads
		text += tr("Скачайте новую версию, закройте Greedster и установите её поверх старой: записи останутся.")
	}
	return tip{version, "", builderIcon(), fmt.Sprintf(tr("Вышла версия %s"), version), text, tr("Скачать"), func() {
		u.browse(ledger.ReleaseFile(version, runtime.GOOS, runtime.GOARCH))
	}}
}

// moreNews is what the releases since this one brought, none if the card of the latest says it all.
func (u *ui) moreNews() []ledger.ReleaseNews {
	news := u.home.News(appVersion(), language)
	if len(news) == 1 && len(news[0].News) == 1 && news[0].Version == u.home.NewRelease(appVersion()) {
		return nil
	}
	return news
}

// showNews lists news, for whoever decides whether to update, and offers release. Both are as the page under it has them:
// the release may be withdrawn since, or another one heard of whose news are still on their way.
func (u *ui) showNews(release tip, news []ledger.ReleaseNews) {
	rows := container.NewVBox()
	for _, r := range news {
		rows.Add(widget.NewRichText(line(r.Version, "", "", true)))
		for _, n := range r.News {
			text := widget.NewLabel(n)
			text.Wrapping = fyne.TextWrapWord
			rows.Add(container.NewBorder(nil, nil, container.NewVBox(widget.NewLabel("•")), nil, text))
		}
	}
	u.showForm(tr("Что нового"), release.do, tr("Закрыть"), nil, nil, func() error {
		release.open()
		return nil
	}, rows)
}

// browse opens link in the browser.
func (u *ui) browse(link string) {
	to, err := url.Parse(link)
	if err == nil {
		err = fyne.CurrentApp().OpenURL(to)
	}
	if err != nil {
		u.showError(err)
	}
}

// tipCard is t on the page it is about, with a cross. Closing it runs shut to keep it closed. Its button does too, unless
// the card stays: a download may fail, or wait for a Wi-Fi.
func (u *ui) tipCard(t tip, shut func() error, stays bool) fyne.CanvasObject {
	done := func() {
		if err := shut(); err != nil {
			u.showError(err)
		}
		u.tipped = u.tipped || u.page == 0
		u.reload()
	}
	text := widget.NewRichText(line(t.title, "", "", true))
	for _, p := range t.paragraphs() {
		text.Segments = append(text.Segments, caption(p))
	}
	text.Wrapping = fyne.TextWrapWord
	cross := widget.NewButtonWithIcon("", theme.CancelIcon(), done)
	cross.Importance = widget.LowImportance
	card := container.NewVBox(container.NewBorder(nil, nil, t.chip(), container.NewVBox(cross), text))
	if t.do != "" {
		buttons := container.NewHBox(layout.NewSpacer())
		if news := u.moreNews(); stays && len(news) > 0 {
			more := widget.NewButton(tr("Что нового"), func() { u.showNews(t, news) })
			more.Importance = widget.LowImportance
			buttons.Add(more)
		}
		buttons.Add(widget.NewButton(t.do, func() {
			if !stays {
				done()
			}
			t.open()
		}))
		card.Add(buttons)
	}
	return panel(card)
}
