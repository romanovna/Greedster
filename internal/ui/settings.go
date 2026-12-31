package ui

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// settingsMenu fills the settings page with their list, sorted by what they are about: the family and the app itself, who
// may open it, the entries and files, how the app looks on this device. What takes one tap to do or to choose is done
// right from here.
func (u *ui) settingsMenu() {
	who, _ := u.store.Get("name") // on error the row goes without it
	family := newMenuRow(newPicture(hamsterIcon(familyMood(u.store)), 32, 32), fmt.Sprintf(tr("Семья «%s»"), familyName(u.store)), func() { u.settings(false) }, tr("Пользователь, название и код"))
	family.setValue(who)
	options, coin := currenciesWith(mainCurrency), newChip(32)
	drawChip(coin, categoryColors[1], nil, mainSign())
	currency := u.choice(coin, tr("Основная валюта"), options, slices.Index(options, mainCurrency), func(i int) error {
		if err := u.store.SetMainCurrency(options[i]); err != nil {
			return err
		}
		u.edited()
		u.updateRates(u.running[u.store])
		u.settingsMenu() // the chip, with the new sign
		return nil
	}, tr("Одна на всю семью"))
	goals, percents := []int{10, 20, 30, 50}, []string{}
	inUse, _ := u.store.Goal(now().Format("2006-01")) // on error the default
	if !slices.Contains(goals, inUse) {               // one only a newer version offers
		goals = append(goals, inUse)
		slices.Sort(goals)
	}
	for _, g := range goals {
		percents = append(percents, fmt.Sprintf("%d%%", g))
	}
	goal := u.choice(hued(categoryColors[3], drawing("piggy-bank")), tr("Цель накоплений"), percents, slices.Index(goals, inUse), func(i int) error {
		if err := u.store.SetGoal(now().Format("2006-01"), goals[i]); err != nil {
			return err
		}
		u.edited()
		u.settingsMenu() // the family's hamster, by the new goal
		return nil
	}, tr("Доля дохода, при которой хомяк доволен"), tr("Одна на семью, прошлые месяцы не меняет"))
	sync := newMenuRow(hued(categoryColors[2], theme.ViewRefreshIcon()), tr("Синхронизация"), u.syncPage)
	if ds, _ := u.store.Devices(); len(ds) > 0 { // on error, as with no devices, the page has the details
		last := slices.MinFunc(ds, func(a, b ledger.Device) int { return strings.Compare(b.Seen, a.Seen) })
		sync.setValue(ago(last.Seen))
	}

	themes := []string{"", "light", "dark"} // as stored, in the order of their names
	look := u.choice(hued(categoryColors[5], theme.ColorPaletteIcon()), tr("Тема"), []string{tr("Как в системе"), tr("Светлая"), tr("Тёмная")}, max(slices.Index(themes, themeChoice), 0), func(i int) error {
		if err := u.home.Set("theme", themes[i]); err != nil {
			return err
		}
		readTheme(u.home)
		u.paintBars()
		return nil
	})
	var names []string
	at := 0
	for i, l := range languages {
		names = append(names, l.name)
		if l.code == language {
			at = i
		}
	}
	letter := newChip(32)
	drawChip(letter, categoryColors[0], nil, names[at])
	speech := u.choice(letter, tr("Язык"), names, at, func(i int) error { return u.setLanguage(names[i]) })
	weeks := []string{"monday", "sunday"}
	week := u.choice(hued(categoryColors[2], theme.CalendarIcon()), tr("Неделя начинается"), []string{tr("с понедельника"), tr("с воскресенья")}, map[time.Weekday]int{time.Sunday: 1}[weekStart], func(i int) error {
		if err := u.home.Set("week", weeks[i]); err != nil {
			return err
		}
		readWeek(u.home)
		u.reload() // the spending calendar, in the new order
		return nil
	})

	var news []string
	if t := u.newRelease(); t.key != "" {
		news = append(news, t.title)
	}
	about := newMenuRow(hued(categoryColors[4], theme.InfoIcon()), tr("О программе"), u.aboutPage, news...)
	about.setValue(appVersion())

	security := container.NewVBox(groupTitle(tr("Безопасность")), menu(u.lockRow()))
	security.Hidden = AskOwner == nil
	u.setView(container.NewVBox(
		pageTitle(tr("Настройки")),
		menu(family, currency, goal, newMenuRow(hued(categoryColors[5], theme.HomeIcon()), tr("Все семьи"), u.familyList, u.aboutFamilies()...), sync,
			newMenuRow(hued(categoryColors[0], theme.QuestionIcon()), tr("Как пользоваться"), u.guidePage), about),
		security,
		groupTitle(tr("Записи и файлы")),
		// Arrows say where the data goes from the app: out of it up, into it down.
		menu(
			newMenuRow(hued(categoryColors[0], theme.DownloadIcon()), tr("Загрузить из файла"), u.importFile),
			newMenuRow(hued(categoryColors[4], theme.UploadIcon()), tr("Выгрузить в CSV"), u.exportCSV),
			newMenuRow(hued(categoryColors[4], theme.UploadIcon()), tr("Сохранить файл семьи"), u.saveFamily),
			newMenuRow(hued(categoryColors[3], theme.DeleteIcon()), tr("Удалённые записи"), u.deletedEntries),
			newMenuRow(hued(categoryColors[1], theme.HistoryIcon()), tr("Восстановить из копии"), u.restore),
		),
		groupTitle(tr("Внешний вид")),
		menu(look, speech, week),
	))
}

// aboutPage tells which version this is, offers a newer one and leads to the source and the licenses.
func (u *ui) aboutPage() {
	name := []widget.RichTextSegment{line("Greedster", theme.ColorNameForeground, theme.SizeNameText, true)}
	if v := appVersion(); v != "" {
		name = append(name, caption(fmt.Sprintf(tr("Версия %s"), v)))
	}
	name = append(name, caption("© 2026 romanovna"))
	page := container.NewVBox(container.NewHBox(newPicture(hamsterIcon(moodPlus), 64, 64), container.NewCenter(widget.NewRichText(name...))))
	if t := u.newRelease(); t.key != "" { // the way back to it once its card is closed
		row := newMenuRow(t.chip(), t.title, t.open, t.paragraphs()...)
		row.setValue(t.do)
		rows := []*menuRow{row}
		if news := u.moreNews(); len(news) > 0 {
			rows = append(rows, newMenuRow(hued(categoryColors[4], theme.ListIcon()), tr("Что нового"), func() { u.showNews(t, news) }))
		}
		page.Add(menu(rows...))
	}
	page.Add(menu(
		newMenuRow(hued(categoryColors[5], theme.ComputerIcon()), tr("Исходный код"), func() { u.browse(ledger.Repository) }, strings.TrimPrefix(ledger.Repository, "https://")),
		newMenuRow(hued(categoryColors[2], theme.DocumentIcon()), tr("Лицензии"), u.licensesPage, tr("GNU GPL v3.0 или более поздняя")),
	))
	u.subPage(tr("О программе"), page)
}

// licenses are the texts that the authors of what is in the app ask to go with every copy, each under "=== " and a name:
// first the app's own. task licenses writes them.
//
//go:embed licenses.txt
var licenses string

// licensesPage lists the app and everything in it that others wrote; a tap opens the license over the list.
func (u *ui) licensesPage() {
	var rows []*menuRow
	for _, l := range strings.Split(licenses, "\n=== ")[1:] {
		name, text, _ := strings.Cut(l, "\n")
		rows = append(rows, newMenuRow(hued(categoryColors[2], theme.DocumentIcon()), name, func() {
			label := widget.NewLabel(strings.TrimSpace(text))
			label.Wrapping, label.SizeName = fyne.TextWrapWord, theme.SizeNameCaptionText // small: the texts come in lines of 75 letters
			d := dialog.NewCustom(name, tr("Закрыть"), container.NewVScroll(label), u.w)
			_, area := u.w.Canvas().InteractiveArea() // a dialog lies between a phone's system bars, not under them
			d.Resize(fyne.NewSize(min(area.Width-2*theme.Padding(), 600), area.Height-2*theme.Padding()))
			u.openDialog(d) // sized by now, or a long text wraps at its narrowest first, for seconds on a phone
		}))
	}
	u.pageUnder(tr("О программе"), u.aboutPage, tr("Лицензии"), menu(rows...))
}

// aboutFamilies names the device's families once it has more than the one on screen, and those left lately.
func (u *ui) aboutFamilies() (about []string) {
	var in, left []string
	for _, s := range u.home.Ledgers {
		in = append(in, familyName(s))
	}
	if len(in) > 1 {
		about = append(about, strings.Join(in, ", "))
	}
	for _, l := range u.home.Left() {
		left = append(left, familyName(l.Store))
	}
	if len(left) > 0 {
		about = append(about, fmt.Sprintf(tr("Вы вышли: %s"), strings.Join(left, ", ")))
	}
	return about
}

// syncPage tells who synced when, and takes the addresses of devices that do not find each other. Those belong to the
// device, whatever family is on screen.
func (u *ui) syncPage() {
	peers := newEntry()
	peers.MultiLine = true
	peers.SetText(strings.Join(u.home.Peers(), "\n"))
	peers.SetPlaceHolder("192.168.1.5\nROMA-LAPTOP")
	peers.SetMinRowsVisible(3)
	// RichTexts: a form's HintText never wraps and would stretch the page past a phone's screen.
	hint := widget.NewRichText(caption(tr("В одной сети Wi-Fi устройства находят друг друга сами. Если не нашли, впишите IP-адрес или сетевое имя другого устройства, по одному в строке")))
	hint.Wrapping = fyne.TextWrapWord
	ips := widget.NewRichText(caption(tr("Адреса этого устройства")), line(strings.Join(ledger.LocalIPs(), ", "), "", "", false))
	ips.Wrapping = fyne.TextWrapWord
	items := []*widget.FormItem{widget.NewFormItem(tr("Устройства не видят друг друга?"), container.NewVBox(hint, ips)), widget.NewFormItem(tr("Адреса устройств"), peers)}
	form := u.pageForm(items, func() error {
		if err := u.home.Set("peers", strings.Join(strings.Fields(peers.Text), "\n")); err != nil {
			return err
		}
		u.sync.forget()
		u.showStatus()
		syncNow(u.lan)
		return nil
	})
	u.subPage(tr("Синхронизация"), container.NewVBox(u.syncInfo(), panel(form)))
}

// choice is a row that picks one of options in a menu under it, the one in use first at chosen; pick applies it at once.
func (u *ui) choice(icon fyne.CanvasObject, title string, options []string, chosen int, pick func(i int) error, about ...string) *menuRow {
	var r *menuRow
	r = newMenuRow(icon, title, func() {
		items := make([]*fyne.MenuItem, len(options))
		for i, o := range options {
			items[i] = fyne.NewMenuItem(o, func() {
				if err := pick(i); err != nil {
					u.showError(err)
					return
				}
				chosen = i
				r.setValue(o)
			})
			items[i].Checked = i == chosen
		}
		pop := widget.NewPopUpMenu(fyne.NewMenu("", items...), u.w.Canvas())
		pop.ShowAtRelativePosition(fyne.NewPos(r.Size().Width-pop.MinSize().Width, r.Size().Height), r)
	}, about...)
	r.setValue(options[chosen])
	return r
}

// hued is icon in the ink of c on its tint, as a category has it, small enough for a row of a menu.
func hued(c fyne.ThemeColorName, icon fyne.Resource) fyne.CanvasObject {
	chip := newChip(32)
	drawChip(chip, c, icon, "")
	return chip
}

// menu is a card of rows.
func menu(rows ...*menuRow) fyne.CanvasObject {
	box := container.NewVBox()
	for i, r := range rows {
		if i > 0 {
			box.Add(widget.NewSeparator())
		}
		box.Add(r)
	}
	return panel(box)
}

func groupTitle(text string) fyne.CanvasObject {
	return widget.NewRichText(line(text, theme.ColorNamePlaceHolder, theme.SizeNameCaptionText, true))
}

// menuRow is a row of a menu: an icon, a title over what lies inside, how it is set and a chevron; a tap opens it.
type menuRow struct {
	widget.BaseWidget
	title string
	value *colorText
	body  *fyne.Container
	onTap func()
}

func newMenuRow(icon fyne.CanvasObject, title string, onTap func(), about ...string) *menuRow {
	segs := []widget.RichTextSegment{line(title, theme.ColorNameForeground, theme.SizeNameText, true)}
	for _, a := range about {
		segs = append(segs, caption(a))
	}
	text := widget.NewRichText(segs...)
	text.Wrapping = fyne.TextWrapWord
	r := &menuRow{title: title, value: newColorText("", theme.ColorNamePlaceHolder), onTap: onTap}
	r.value.TextSize = theme.CaptionTextSize()
	r.body = container.NewBorder(nil, nil, icon, container.NewHBox(r.value, widget.NewIcon(theme.NewColoredResource(theme.NavigateNextIcon(), theme.ColorNamePlaceHolder))), text)
	r.ExtendBaseWidget(r)
	return r
}

// rowValue is how wide a row's value may be: past it a long user name would squeeze the title.
const rowValue = 100

func (r *menuRow) setValue(s string) {
	r.value.Text = shorten(s, rowValue, func(s string) float32 {
		return fyne.MeasureText(s, r.value.TextSize, r.value.TextStyle).Width
	})
	r.body.Refresh()
}

func (r *menuRow) Tapped(*fyne.PointEvent) { r.onTap() }

func (r *menuRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.body) }
