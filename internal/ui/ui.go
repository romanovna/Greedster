// Package ui is the Greedster window: month entries, totals, the entry and settings forms.
// It never imports fyne.io/fyne/v2/app, so it builds and renders headless under Fyne's test driver.
package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"maps"
	"math"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/importer"
	"greedster/internal/ledger"
)

var (
	expenseCategories = []string{ // the first four are what an empty month offers (fillQuick)
		"Продукты", "Кафе и рестораны", "Жильё", "Коммуналка", "Доставка еды", "Связь", "Подписки", "Дом и быт",
		"Уборка и стирка", "Техника", "Ремонт", "Транспорт", "Такси", "Заправка", "Автосервис", "Мотосервис",
		"Здоровье", "Красота и уход", "Дети", "Образование", "Одежда", "Развлечения", "Хобби", "Спорт", "Путешествия",
		"Питомцы", "Подарки", "Помощь близким", "Кредиты", "Страховка", "Налоги", "Комиссии банка",
		"Визы и документы", "Благотворительность", "Прочее",
	}
	incomeCategories = []string{
		"Зарплата", "Премия", "Фриланс", "Проценты", "Инвестиции", "Сдача жилья", "Кэшбэк", "Возвраты",
		"Налоговый вычет", "Пенсия и пособия", "Продажа вещей", "Подарки", "Прочее",
	}
	monthNames = []string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"}
	monthShort = []string{"янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"}
	kindLabels = importer.Kinds
)

type ui struct {
	w         *lockWindow
	home      *ledger.Home
	running   map[*ledger.Store]*runningLedger // every ledger the device is in, at work
	dismiss   map[fyne.CanvasObject]func()     // how to close each open dialog, by its overlay; nil for one that stays
	store     *ledger.Store                    // the family on screen
	node      *ledger.Node                     // its sync
	lan       *ledger.LAN
	syncOnce  sync.Once
	ctx       context.Context // the device's background work runs until it is done
	cancel    context.CancelFunc
	overdue   ledger.Nudge   // starts the hourly part of that work, see wake
	woke      time.Time      // when overdue was last nudged, by the wall clock
	left      time.Time      // when the app last went off the screen, see lockAfter
	unseen    []func()       // each hides a family code in sight, see inSight
	day       time.Time      // the day last noticed, see newDay
	bg        sync.WaitGroup // that work: the ledgers close only once it is over
	parsing   sync.WaitGroup // files and backups read or built off the UI goroutine; stop and tests wait on it
	chip      *widget.Button // the family on screen, tapped to switch, shown with two families or more
	month     time.Time
	from      time.Time // the month the card of a closed quarter led away from, see leaveQuarter; zero otherwise
	entries   []ledger.Entry
	icons     map[string]string        // the icons chosen for the family's own categories, by category
	bases     map[string]ledger.Totals // what the month on screen is set against, by month, see sameDays
	shown     []ledger.Entry           // entries the list shows: the month's, narrowed by scope and search
	shelf     *fyne.Container          // the month's categories as tiles, each a filter, the search first
	shelfRow  fyne.CanvasObject        // shelf, scrolled sideways
	search    *entry                   // over the entries, in shelf's place while open
	searching bool                     // the search is open, be it still empty
	scope     *entryScope              // a tile of shelf or a by-note row of Totals tapped, narrowing Entries to it
	scopeChip *widget.Button           // scope, with a tap to drop it, where no tile shows it
	scopeRow  fyne.CanvasObject        // scopeChip alone, hidden without a scope
	over      period                   // how far back the scope and search look
	overRow   fyne.CanvasObject        // the names of the periods to pick it from
	overNames []*sectionName           // each of them
	hints     *fyne.Container          // what else the search understands, while it is empty
	pool      []candidate              // the entries of pooled as the search compares them, nil to read them anew
	pooled    period
	names     []string         // the categories of several words, see parseQuery
	poolFrom  time.Time        // the first and the last day pool stands for, see window
	poolTo    time.Time        //
	found     *widget.RichText // what the scope and search found adds up to
	spreadBox *fyne.Container  // and by month or year
	list      *entryList
	empty     *fyne.Container    // an empty month: the hamster asleep, hint, quick and load
	hint      *widget.Label      // what an empty month says
	load      *widget.Button     // a new family may start from a statement
	tips      [2]*fyne.Container // over the entries and over the totals: a card on what is there, see showTips
	tipped    bool               // one of the entries' tips was closed: no other until tomorrow
	quick     *fyne.Container    // categories to start an empty month with
	bar       fyne.CanvasObject  // the month over Entries and Totals, see monthBar
	barFlat   *canvas.Rectangle  // its ground over the entries
	barEnd    fyne.CanvasObject  // and over the totals
	title     *widget.Label      // the month on screen
	monthName fyne.CanvasObject  // title, tapped to pick another
	balance   *widget.RichText
	income    *widget.RichText
	expense   *widget.RichText
	missing   [2]*widget.RichText // over the entries and over the totals: how many entries the sums leave out
	pet       *pet                // the header's hamster, in the month's mood
	teller    *pet                // the hamster by the quarter on screen, see quarterReport
	moodText  *widget.RichText    // what pet means, under it
	headRow   fyne.CanvasObject   // the names of Totals' sections in the bar
	headings  [4]*sectionName     // each of them
	sections  [4]*fyne.Container  // the cards of each section, one shown
	section   int                 // the one shown
	scale     int                 // what its trends count by, an index of scales
	unfolded  bool                // Totals list every category, not only the biggest
	status    *widget.RichText
	hero      fyne.CanvasObject    // the blue header under the month, scrolling with the entries
	edges     [4]*canvas.Rectangle // the strips over a phone's clock, home bar and both sides, see edgeColor
	bars      [2]string            // what PaintBars was last told
	pages     [3]*container.Scroll // entries, totals and settings, one shown
	tabs      [3]*navItem          // their buttons in the dock
	page      int                  // the one shown
	trail     []int                // the other pages shown before it, the last one last, for a phone's Back
	view      *fyne.Container      // the settings page's one child: their list or a page under it
	back      func()               // shows the page over the one in view, nil for their list
	dock      fyne.CanvasObject    // the frosted bar at the bottom, floating over the pages
	up        *navItem             // the button back to the top of a page scrolled far down, over the dock
	statusRow fyne.CanvasObject    // status with its hamsters, hidden with nothing to say
	worried   *picture             // the hamster when sync has a problem
	mirror    fyne.CanvasObject    // a blank right of the status as wide as a hamster left of it, so its lines stay centred
	sync      syncState
	lost      map[*ledger.FailedLedger]lastBackup // the damaged families that can come back, see readLost
	lostBox   *fyne.Container                     // their rows, see lostRows
}

// OpenFailed fills w with an error for when the device's settings cannot be opened, in the system language.
func OpenFailed(w fyne.Window, err error) {
	language = systemLanguage()
	w.SetContent(widget.NewLabel(notOpened(err)))
}

// notOpened says why a database cannot be opened, and in which version of the app: there are no settings to tell it.
func notOpened(err error) string {
	text := fmt.Sprintf(tr("Не удалось открыть базу: %v"), plain(err))
	if !strings.HasSuffix(text, err.Error()) && !ledger.Damaged(err) { // SQLite says no more of a damaged file than that
		text += "\n\n" + err.Error() // it may name the file, and the app does not start, so nothing else tells
	}
	if v := appVersion(); v != "" {
		text += "\n\n" + fmt.Sprintf(tr("Версия %s"), v)
	}
	return text
}

// Show opens w on the family open last and syncs every family, both once the app runs. On first run (no name or code yet)
// it opens settings. With no family that opens, it says why and offers the damaged ones back from their backups.
// stop ends the background work and returns once it is over; closing w runs it, and it must run before home closes.
func Show(w fyne.Window, home *ledger.Home) (stop func()) {
	var u *ui
	// Not sooner: until the event loop runs, fyne.Do on Android calls its function at once, on the goroutine that asked.
	fyne.CurrentApp().Lifecycle().SetOnStarted(func() {
		if u != nil {
			return // Android starts a running app again each time it re-creates the screen, as after Back
		}
		u = show(w, home)
		if !fyne.CurrentDevice().IsMobile() { // on a phone Fyne neither hears signals nor quits, and finds the window of a widget it forgot
			quitOnSignal(u.stop)
			frame := afterSleep(time.Now, func() { w.Canvas().Refresh(w.Content()) })
			a := fyne.NewAnimation(time.Hour, func(float32) { frame() }) // draws nothing itself: Fyne just runs it before every frame
			a.RepeatCount = fyne.AnimationRepeatForever
			a.Start()
		}
		w.Show()
	})
	return func() {
		if u != nil {
			u.stop()
		}
	}
}

// quitOnSignal makes Ctrl+C, kill and the end of a session in Linux run stop while the event loop still does, then quit.
// Fyne's own handler ends the loop first, and after that fyne.Do runs its function on the goroutine that asked.
// Fyne hooks in on a goroutine of its own as the loop starts, so unhooking it must come later: after the window is built.
func quitOnSignal(stop func()) {
	told := make(chan os.Signal, 1)
	signal.Reset(os.Interrupt, syscall.SIGTERM)
	signal.Notify(told, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-told
		fyne.Do(func() {
			stop()
			fyne.CurrentApp().Quit() // closing the window alone fails if its button was clicked meanwhile
		})
	}()
}

// afterSleep is run before every frame. Once the clock has jumped since the last one, as over a sleep of the computer, it
// runs repaint before the frame after that. Fyne forgets a widget not drawn for a minute, and the first frame after a
// long pause still goes by the clock from before it: the widgets on screen are forgotten along with the rest, and nothing
// they do shows any more. By the next frame the clock is right, and a repaint makes them known again.
// Fyne has it as https://github.com/fyne-io/fyne/issues/6509; this may go once task e2e-live passes without it.
func afterSleep(clock func() time.Time, repaint func()) (frame func()) {
	last, jumped := clock().Round(0), false // Round: the monotonic clock may stand still in a sleep
	return func() {
		if jumped {
			repaint()
		}
		t := clock().Round(0)
		jumped = t.Sub(last) > 5*time.Second // well under the minute, well over a slow frame
		last = t
	}
}

// show is Show that hands the screen to end-to-end tests.
func show(w fyne.Window, home *ledger.Home) *ui {
	u := newUI(w, home)
	w.SetOnClosed(u.stop) // while the app still runs: work that reports through fyne.Do must end before Fyne does
	if u.store != nil {
		u.setUp()
	}
	fyne.CurrentApp().Lifecycle().SetOnEnteredForeground(u.wake)
	fyne.CurrentApp().Lifecycle().SetOnExitedForeground(u.offScreen)
	u.readLost() // last: it draws on what is built by now
	u.lock()     // but for this, which hides it all
	if !u.w.locked {
		u.settingsLost()
	}
	return u
}

// settingsLost says once what this start began anew, see Home.SettingsLost. Behind the lock it would miss the window's
// size, which a phone tells only after the start.
func (u *ui) settingsLost() {
	if !u.home.SettingsLost {
		return
	}
	u.home.SettingsLost = false
	text := tr("Настройки этого устройства потерялись и начаты заново: язык, тема, адреса других устройств.")
	if len(u.home.Failed) == 0 {
		text += " " + tr("Записей это не касается.")
	}
	if len(u.home.Ledgers) > 1 {
		text += "\n\n" + tr("Проверьте, какая семья на экране: могла открыться не та, что раньше.")
	}
	if u.locks() {
		text += "\n\n" + tr("Вход по отпечатку или PIN включён на всякий случай. Выключить его можно в настройках.")
	}
	msg := widget.NewLabel(text)
	msg.Wrapping = fyne.TextWrapWord
	u.showFitted(dialog.NewCustom(tr("Настройки"), tr("Закрыть"), msg, u.w))
}

// offScreen runs each time the app leaves the screen.
func (u *ui) offScreen() {
	u.left = now()
	for _, hide := range u.unseen {
		hide()
	}
	u.unseen = nil
}

// inSight has a family code just shown on a phone gone by hide once the app leaves the screen: the next to look at it may
// not be the owner. Until then the list of recent apps does not picture it.
func (u *ui) inSight(hide func()) {
	if AskOwner != nil {
		u.unseen = append(u.unseen, hide)
		HideInRecents(true)
	}
}

// stop ends the background work and waits for it, so the ledgers may close.
func (u *ui) stop() {
	u.cancel()
	u.bg.Wait()
	u.parsing.Wait()
}

// wakeEvery is how often at most coming back to the app starts its overdue work: some of it asks the rate source.
const wakeEvery = 10 * time.Minute

// wake runs each time the app comes back to the screen. A phone freezes an app in the background, timers and all, and
// opens it for a minute: what fell due meanwhile must not wait for the next turn. Leaving the screen stops nothing:
// the seconds before the freeze carry the entry just saved to the family, and a file being read or written stays whole.
func (u *ui) wake() {
	HideInRecents(u.locks() || len(u.unseen) > 0) // on Android 10 a code comes in sight before the app is back
	// The phone's clock can be set back; the monotonic one cannot, but stands still while the phone sleeps.
	if t := now(); t.Sub(u.left) >= lockAfter || t.Round(0).Sub(u.left.Round(0)).Abs() >= lockAfter {
		u.lock()
	}
	ledger.RereadZone()
	if u.store == nil {
		return // no family opened
	}
	syncNow(u.lan)
	t, was := now().Round(0), u.woke // Round: the monotonic clock stands still while a phone sleeps
	newDay := t.Format(time.DateOnly) != was.Format(time.DateOnly)
	if !newDay && t.Sub(was) < wakeEvery {
		return
	}
	u.woke = t
	u.overdue.Now()
	for _, r := range u.running {
		u.updateRates(r)
	}
	if u.newDay() {
		u.reload()
	}
}

// newDay reports whether the day changed since the last look, and then moves the month on screen on if it was the
// current one. The window may stay in focus over midnight, so wake alone would miss it.
func (u *ui) newDay() bool {
	t := now()
	if t.Format(time.DateOnly) == u.day.Format(time.DateOnly) {
		return false
	}
	for _, m := range []*time.Time{&u.month, &u.from} {
		if m.Format("2006-01") == u.day.Format("2006-01") { // another month is there by choice
			*m = monthOf(t)
		}
	}
	u.day, u.tipped = t, false
	return true
}

func monthOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
}

func newUI(w fyne.Window, home *ledger.Home) *ui {
	t := now().Round(0)
	u := &ui{w: &lockWindow{Window: w}, home: home, running: map[*ledger.Store]*runningLedger{}, dismiss: map[fyne.CanvasObject]func(){}, month: monthOf(t), woke: t, left: t, day: t, sync: syncState{heard: map[string]heard{}}}
	u.ctx, u.cancel = context.WithCancel(context.Background())
	u.lostBox = container.NewVBox()
	w.Canvas().SetOnTypedKey(u.typedKey)
	u.lan = &ledger.LAN{OnSync: u.onSync, OnListen: u.onListen, OnNets: u.onNets, Peers: home.Peers}
	if len(home.Ledgers) > 0 {
		u.begin()
		return u
	}
	u.look()
	why := widget.NewLabel(notOpened(home.Failed[0].Err))
	why.Wrapping = fyne.TextWrapWord
	w.SetContent(container.NewVScroll(container.NewVBox(container.NewPadded(panel(container.NewVBox(why, u.lostBox))))))
	return u
}

// begin runs the home's ledgers and fills the window with the one open last.
func (u *ui) begin() {
	u.w.SetPadded(false) // the header runs to the edges, see offEdges
	err := u.sweep()
	u.pick(u.home.Opened())
	u.build()
	if err != nil {
		u.showError(err)
	}
	u.bg.Go(func() {
		watchDay(u.ctx, &u.overdue, func(today string) {
			fyne.Do(func() { _ = u.home.CountLeft(today) }) // on an error a family left only stays longer
		})
	})
	if appVersion() != "" { // else there is nothing to compare a release with
		u.bg.Go(func() { u.home.WatchReleases(u.ctx, &u.overdue, func() { fyne.Do(u.reload) }) })
	}
}

// look reads the chosen language, or the system one if none is chosen, the week's start and the theme.
func (u *ui) look() {
	language, _ = u.home.Get("lang")
	if language == "" {
		language = systemLanguage()
	}
	translateFyne()
	readWeek(u.home)
	readTheme(u.home)
}

// build (re)creates the window content.
func (u *ui) build() {
	u.look()
	u.scope, u.searching = nil, false // the search is rebuilt empty too, so a scope must not outlive its chip
	content := u.layout()
	u.reload()
	u.w.SetContent(content)
}

func (u *ui) layout() fyne.CanvasObject {
	u.balance = widget.NewRichText()
	u.income = widget.NewRichText()
	u.expense = widget.NewRichText()
	for i := range u.missing {
		u.missing[i] = widget.NewRichText()
		u.missing[i].Wrapping = fyne.TextWrapWord
	}
	u.status = widget.NewRichText()
	u.status.Wrapping = fyne.TextWrapWord // filled by reload
	u.pet, u.teller = newPet(112, 84), newPet(96, 72)
	u.moodText = widget.NewRichText()
	u.worried = newPicture(hamsterIcon(moodWorried), 32, 32) // for a line of text

	u.list = newEntryList(u)

	u.bar = u.monthBar()
	pet := container.NewVBox(u.pet, u.moodText)
	hero := container.NewBorder(nil, nil, nil, pet, container.NewVBox(u.balance, container.NewGridWithColumns(2, u.income, u.expense)))
	months := newTurner(container.NewStack(heroBackground(), u.offSides(container.NewPadded(container.NewThemeOverride(hero, heroTheme{})))), u.turnMonth)
	u.hero = months
	sides := layout.NewCustomPaddedLayout(0, 0, theme.Padding(), theme.Padding())
	u.tips = [2]*fyne.Container{container.NewVBox(), container.NewVBox()}
	header := container.New(layout.NewCustomPaddedVBoxLayout(0), u.hero, u.offSides(container.New(sides, u.missing[0])), u.offSides(container.NewStack(u.tips[0]))) // the stack drops its room once hidden

	mirror := canvas.NewRectangle(color.Transparent)
	mirror.SetMinSize(u.worried.MinSize())
	u.mirror = mirror
	u.statusRow = glass(theme.Size(theme.SizeNameCardRadius), container.NewPadded(container.NewBorder(nil, nil, u.worried, u.mirror, u.status)))
	u.tabs = [3]*navItem{
		newNavItem(tr("Записи"), theme.ListIcon(), func() { u.openTab(0) }),
		newNavItem(tr("Итоги"), chartIcon, func() { u.openTab(1) }),
		newNavItem(tr("Настройки"), theme.SettingsIcon(), func() { u.openTab(2) }),
	}
	u.dock = newDock(u.statusRow, newCoin(tr("Добавить"), u.addFromDock, u.importFile), u.tabs[0], u.tabs[1], u.tabs[2])

	// An empty month centres its hamster above the dock; the header's hamster steps aside meanwhile (showMood).
	asleep := newPet(128, 96)
	u.hint = widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{}) // filled by filter
	u.quick = container.New(quickLayout(nil))
	u.load = widget.NewButtonWithIcon(tr("Загрузить выписку банка"), theme.NewThemedResource(drawing("bank")), u.importFile)
	u.empty = container.NewBorder(nil, container.New(dockSpace{dock: u.dock}), nil, nil, container.New(middle{}, container.NewVBox(asleep, u.hint, u.quick, container.NewCenter(u.load))))

	// Pages run on under the dock, which floats over them: a page's end scrolls up clear of it.
	u.view = container.NewStack()
	u.search = newEntry()
	u.search.SetPlaceHolder(tr("Поиск: заметка, категория, автор"))
	cancel := widget.NewButtonWithIcon("", theme.CancelIcon(), u.closeSearch)
	cancel.Importance = widget.LowImportance
	u.search.ActionItem = cancel
	u.search.OnChanged = func(string) { u.filter() }
	u.hints = inset(container.New(layout.NewRowWrapLayout()))
	u.scopeChip = widget.NewButtonWithIcon("", theme.CancelIcon(), u.removeScope)
	u.scopeChip.IconPlacement = widget.ButtonIconTrailingText
	u.scopeChip.Importance = widget.LowImportance
	u.scopeRow = container.NewCenter(u.scopeChip)
	setVisible(u.scopeRow, false)
	u.overRow, u.overNames = newPills(periodNames(), func(i int) { u.lookOver(period(i)) })
	u.found = widget.NewRichText()
	u.found.Wrapping = fyne.TextWrapWord
	u.spreadBox = container.NewVBox()
	u.shelf = container.NewHBox()
	row, shelf := newShelfRow(container.New(layout.NewCustomPaddedLayout(0, theme.InnerPadding(), 0, 0), u.shelf)) // room for its bar
	u.shelfRow = row
	if fyne.CurrentDevice().IsMobile() {
		u.shelfRow = container.NewThemeOverride(u.shelfRow, barless{})
	}
	u.up = newUp(tr("Наверх"), func() { u.toTop(u.page) })
	entries := container.NewVBox(u.shelfRow, u.search, u.hints, u.scopeRow, u.overRow, u.found, u.spreadBox, u.list, container.New(dockSpace{u.dock, u.up}))
	feed := u.newPage(container.NewBorder(header, nil, nil, nil, u.offSides(offEdges(panel(container.NewStack(entries, u.empty))))))
	shelf.page, months.page, u.list.page = feed, feed, feed
	totals := u.newPage(u.offSides(container.NewPadded(container.NewVBox(u.missing[1], u.tips[1], u.newSections(), container.New(dockSpace{u.dock, u.up})))))
	u.pages = [3]*container.Scroll{
		feed,
		totals,
		container.NewVScroll(u.offSides(container.NewPadded(container.NewVBox(u.view, container.New(dockSpace{dock: u.dock}))))),
	}
	feed.OnScrolled = func(fyne.Position) { u.list.place(); u.showUp() }
	totals.OnScrolled = func(fyne.Position) { u.showUp() }
	for i := range u.edges {
		u.edges[i] = canvas.NewRectangle(edgeColor{u, i == 0})
	}
	u.showSection(u.section)
	u.showPage(u.page) // a language switch rebuilds the window on the page it was on
	pages := container.New(underBar{}, u.bar, container.NewStack(u.pages[0], u.pages[1], u.pages[2]))
	return container.New(&dockAway{u: u}, pages, offEdges(container.New(overDock{}, u.dock, u.up)),
		u.edges[0], u.edges[1], u.edges[2], u.edges[3])
}

// underBar lays the bar (first object) along the top and the pages (second) right under it: a border leaves a gap between.
type underBar struct{}

func (underBar) MinSize(objs []fyne.CanvasObject) fyne.Size {
	bar, pages := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(max(bar.Width, pages.Width), barHeight(objs[0])+pages.Height)
}

func (underBar) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	bar := barHeight(objs[0])
	objs[0].Resize(fyne.NewSize(size.Width, bar))
	objs[1].Move(fyne.NewPos(0, bar))
	objs[1].Resize(size.SubtractWidthHeight(0, bar))
}

func barHeight(bar fyne.CanvasObject) float32 {
	if !bar.Visible() {
		return 0
	}
	return bar.MinSize().Height
}

// overDock lays the dock (first object) along the bottom and the button back to the top (second) over the coin's place.
type overDock struct{}

func (overDock) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[0].MinSize() }

func (overDock) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	dock, up := objs[0], objs[1]
	bottom := size.Height
	if dock.Visible() {
		bottom -= dock.MinSize().Height
	}
	dock.Resize(fyne.NewSize(size.Width, dock.MinSize().Height))
	dock.Move(fyne.NewPos(0, size.Height-dock.MinSize().Height))
	coin := (size.Width+min(size.Width-2*dockGap, dockWidth))/2 - coinSize/2 // the middle of it
	up.Resize(up.MinSize())
	up.Move(fyne.NewPos(coin-up.MinSize().Width/2, bottom-up.MinSize().Height-dockGap))
}

// offEdges keeps all but the header, which runs from edge to edge, a little off the window's sides and bottom.
func offEdges(o fyne.CanvasObject) fyne.CanvasObject {
	p := theme.Padding()
	return container.New(layout.NewCustomPaddedLayout(0, p, p, p), o)
}

// dockAway stacks the window's content and hides the dock while a phone's keyboard is open: Fyne lays the content out
// above the keyboard, so the dock would cover half of what is left. The settings page then shows the field typed into.
// The pages (first object) run on under a phone's camera or buttons at its sides, for the header's blue to reach them and
// scroll there too; what else they hold keeps clear. The last four objects lie along the screen's edges, see edgeColor.
type dockAway struct {
	u      *ui
	height float32 // as last laid out: a line that comes to the dock lays it out too, and the page must stay put then
}

func (*dockAway) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return layout.NewStackLayout().MinSize(objs[:2])
}

func (a *dockAway) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	const keyboard = 150 // the system's bars take up to about 100, a keyboard 200 and more
	setVisible(a.u.dock, a.u.w.Canvas().Size().Height-size.Height < keyboard)
	left, top, right, bottom := a.u.taken()
	wide := left + size.Width + right
	for i, at := range []struct{ x, y, width, height float32 }{
		{-left, 0, wide, size.Height},
		{0, 0, size.Width, size.Height},
		{-left, -top, wide, top},
		{-left, size.Height, wide, bottom},
		{-left, 0, left, size.Height},
		{size.Width, 0, right, size.Height},
	} {
		objs[i].Move(fyne.NewPos(at.x, at.y))
		objs[i].Resize(fyne.NewSize(at.width, at.height))
		if i > 1 {
			setVisible(objs[i], at.width > 0 && at.height > 0)
		}
	}
	a.u.paintBars()
	if a.height != size.Height {
		a.height = size.Height
		a.u.list.place() // a taller window shows more rows
		showFocused(a.u.w.Canvas(), a.u.pages[2])
	}
}

// taken is what a phone keeps for itself at each edge of the screen: its clock, camera, buttons, and an open keyboard.
// Fyne lays the content and the dialogs between them.
func (u *ui) taken() (left, top, right, bottom float32) {
	all := u.w.Canvas().Size()
	pos, area := u.w.Canvas().InteractiveArea()
	return pos.X, pos.Y, all.Width - pos.X - area.Width, all.Height - pos.Y - area.Height
}

// offSides keeps o, on a page that runs from edge to edge of the screen, clear of the sides a phone has taken.
func (u *ui) offSides(o fyne.CanvasObject) fyne.CanvasObject { return container.New(clearSides{u}, o) }

type clearSides struct{ u *ui }

func (c clearSides) MinSize(objs []fyne.CanvasObject) fyne.Size {
	left, _, right, _ := c.u.taken()
	return objs[0].MinSize().AddWidthHeight(left+right, 0)
}

func (c clearSides) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	left, _, right, _ := c.u.taken()
	objs[0].Move(fyne.NewPos(left, 0))
	objs[0].Resize(size.SubtractWidthHeight(left+right, 0))
}

// bringIn scrolls s so that the height from top down, measured from the top of s, lies within its first room.
func bringIn(s *container.Scroll, top, height, room float32) {
	s.ScrollToOffset(fyne.NewPos(0, s.Offset.Y+min(top, max(top+height-room, 0))))
}

// openTab shows page i; the page on screen it takes back to its top, and settings to their list.
func (u *ui) openTab(i int) {
	if i == u.page {
		u.toTop(i)
	}
	u.showPage(i)
}

// toTop takes page i back to its top.
func (u *ui) toTop(i int) {
	u.pages[i].ScrollToTop()
	u.list.place() // ScrollToTop skips OnScrolled
	u.showUp()
}

// showUp shows the button back to the top once the page on screen is half a screen down: the header is gone by then.
func (u *ui) showUp() {
	s := u.pages[u.page]
	setVisible(u.up, u.withMonth(u.page) && s.Offset.Y > s.Size().Height/2)
}

// goBack does what Back on a phone does with nothing left to close: it goes from a page of settings to the one over it,
// else to the page shown before, and to the entries last. It reports whether it did; if not, Back leaves the app.
func (u *ui) goBack() bool {
	switch last := len(u.trail) - 1; {
	case u.w.Canvas().Overlays().Top() != nil: // a dialog that stays, like the one over work in progress
		return false
	case u.page == 2 && u.back != nil:
		u.back()
	case last >= 0:
		u.showPage(u.trail[last])
		u.trail = u.trail[:last] // without the page just left
	case u.page != 0:
		u.showPage(0)
		u.trail = nil
	default:
		return false
	}
	return true
}

// showPage shows the entries (0), the totals (1) or the list of settings (2). The month stays over the first two and leaves
// settings, whose forms need all the height on a phone; the rest of the header scrolls away with the entries.
func (u *ui) showPage(i int) {
	if i != u.page { // each page once, so Back always comes to an end
		u.trail = append(slices.DeleteFunc(u.trail, func(p int) bool { return p == i }), u.page)
	}
	u.page = i
	u.view.Objects = nil // a form left open must not save later into a family switched to meanwhile
	if i == 2 {
		u.settingsMenu()
	}
	for j, p := range u.pages {
		setVisible(p, j == i)
		u.tabs[j].setActive(j == i)
	}
	setVisible(u.bar, u.withMonth(i))
	setVisible(u.barFlat, i == 0)
	setVisible(u.barEnd, i == 1)
	setVisible(u.headRow, i == 1)
	u.showUp()
	u.edges[0].Refresh()
	u.paintBars()
	if i == 0 {
		u.leaveQuarter()
	}
}

// edgeColor is the colour of a strip along the screen's edge, which a phone keeps for itself: nothing until a dialog
// opens, and then its shade, which Fyne keeps out of there. Under the clock lies the header's blue too, on the pages with
// the header. It is worked out when painted, as themeColor is, so no dialog has to report that it opened or closed.
type edgeColor struct {
	u     *ui
	clock bool // the strip is the one under the clock
}

func (c edgeColor) layers() []fyne.ThemeColorName {
	var names []fyne.ThemeColorName
	if c.clock && c.u.withMonth(c.u.page) {
		names = append(names, colorNameHeroTop)
	}
	for _, o := range c.u.w.Canvas().Overlays().List() {
		if _, shades := c.u.dismiss[o]; shades {
			names = append(names, theme.ColorNameShadow)
		}
	}
	return names
}

func (c edgeColor) RGBA() (r, g, b, a uint32) {
	for _, name := range c.layers() {
		r2, g2, b2, a2 := theme.Color(name).RGBA()
		over := func(top, under uint32) uint32 { return top + under*(0xffff-a2)/0xffff }
		r, g, b, a = over(r2, r), over(g2, g), over(b2, b), over(a2, a)
	}
	return
}

// withMonth says that page i is of a month, which stands in blue over it.
func (u *ui) withMonth(i int) bool { return i < 2 }

// paintBars has a phone's clock white on the blue of edgeColor.
func (u *ui) paintBars() {
	bars := [2]string{themeChoice, themeChoice}
	if above, _ := u.w.Canvas().InteractiveArea(); above.Y > 0 && u.withMonth(u.page) && !u.w.locked {
		bars[0] = "dark"
	}
	if bars != u.bars {
		u.bars = bars
		PaintBars(bars[0], bars[1])
	}
}

// dockSpace is blank as tall as the dock, and the button up over it if the page has one, for the end of a scrolling page.
type dockSpace struct{ dock, up fyne.CanvasObject }

func (s dockSpace) MinSize([]fyne.CanvasObject) fyne.Size {
	height := s.dock.MinSize().Height
	if s.up != nil {
		height += s.up.MinSize().Height + dockGap
	}
	return fyne.NewSize(0, height)
}

func (dockSpace) Layout([]fyne.CanvasObject, fyne.Size) {}

// fillQuick offers the family's most used spending categories, then presets, to start an empty month with.
func (u *ui) fillQuick() {
	used, _ := u.store.Categories(ledger.Expense) // on error the presets still make a start
	var names []string
	var buttons []fyne.CanvasObject
	seen := map[string]bool{other: true} // says nothing as a shortcut
	for _, c := range slices.Concat(used, expenseCategories) {
		if seen[c] {
			continue
		}
		seen[c] = true
		names = append(names, categoryName(c))
		buttons = append(buttons, widget.NewButtonWithIcon(categoryName(c), u.buttonIcon(ledger.Expense, c), func() { u.addEntry(c) }))
		if len(buttons) == 4 {
			break
		}
	}
	u.quick.Layout, u.quick.Objects = quickLayout(names), buttons
	u.quick.Refresh()
}

// quickText is how wide a quick category's name may be at the least: two buttons side by side still fit a 320 px phone.
const quickText = 104

// quickLayout sets the quick buttons two to a row, centred, with their names (in order) cut to the room the window
// gives: a button never shortens its own text, and a whole long one would widen the window past a phone's.
type quickLayout []string

// cell is the size of a button whose name may be text wide.
func (q quickLayout) cell(objs []fyne.CanvasObject, text float32) fyne.Size {
	var c fyne.Size
	for i, o := range objs {
		b := o.(*widget.Button)
		chrome := b.MinSize().Width - buttonText(b.Text)
		c = c.Max(fyne.NewSize(chrome+min(buttonText(q[i]), text), b.MinSize().Height))
	}
	return c
}

func (q quickLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	c, rows := q.cell(objs, quickText), float32((len(objs)+1)/2)
	return fyne.NewSize(2*c.Width+theme.Padding(), rows*c.Height+max(rows-1, 0)*theme.Padding())
}

func (q quickLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	pad := theme.Padding()
	c := q.cell(objs, quickText)
	room := size.Width - pad - 2*theme.InnerPadding() // a margin on each side, clear of the card's edges
	c.Width = max(c.Width, min(q.cell(objs, math.MaxFloat32).Width, room/2))
	left := (size.Width - 2*c.Width - pad) / 2
	for i, o := range objs {
		b := o.(*widget.Button)
		if name := shorten(q[i], c.Width-(b.MinSize().Width-buttonText(b.Text)), buttonText); name != b.Text {
			b.SetText(name)
		}
		o.Resize(c)
		o.Move(fyne.NewPos(left+float32(i%2)*(c.Width+pad), float32(i/2)*(c.Height+pad)))
	}
}

// middle centres its one object top to bottom and stretches it side to side.
type middle struct{}

func (middle) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[0].MinSize() }

func (middle) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	h := objs[0].MinSize().Height
	objs[0].Resize(fyne.NewSize(size.Width, h))
	objs[0].Move(fyne.NewPos(0, (size.Height-h)/2))
}

// buttonText is how wide a button shows s: in bold.
func buttonText(s string) float32 {
	return fyne.MeasureText(s, theme.TextSize(), fyne.TextStyle{Bold: true}).Width
}

// shorten cuts s with an ellipsis to fit width, as text measures it.
func shorten(s string, width float32, text func(string) float32) string {
	r := []rune(s)
	for len(r) > 2 && text(string(r)) > width {
		r = append(r[:len(r)-2], '…')
	}
	return string(r)
}

// addEntry opens a new entry in category, dated today, or the 1st of the month on screen when that is another month.
func (u *ui) addEntry(category string) {
	if u.newDay() {
		u.reload()
	}
	month := u.month
	if !u.from.IsZero() {
		month = u.from // a closed quarter stays on screen, to see what the entry makes of it
	}
	date := now().Format(time.DateOnly)
	if !strings.HasPrefix(date, month.Format("2006-01")) {
		date = month.Format(time.DateOnly)
	}
	currency, _ := u.store.Get("currency")
	u.edit(ledger.Entry{Kind: ledger.Expense, Date: date, Category: category, Currency: cmp.Or(currency, mainCurrency)})
}

// addFromDock opens a new entry from the dock's coin; from settings it goes to the entries first, where it will show.
func (u *ui) addFromDock() {
	if u.page == 2 {
		u.showPage(0)
	}
	u.addEntry("")
}

// heroBackground is the header's blue, deepening downwards, with rounded bottom corners. A gradient cannot
// round its corners, so a rounded rectangle of its last colour ends it.
func heroBackground() fyne.CanvasObject {
	r := theme.Size(theme.SizeNameCardRadius)
	end := canvas.NewRectangle(themeColor(colorNameHeroBottom))
	end.BottomLeftCornerRadius, end.BottomRightCornerRadius = r, r
	return container.New(heroLayout(r), canvas.NewVerticalGradient(themeColor(colorNameHeroTop), themeColor(colorNameHeroBottom)), end)
}

// heroLayout stretches the gradient (first object) down to where the rounded end (second), 2 radii tall, begins. A phone
// softens the end's edges, so its top lies over the gradient and its sides past the window's, or they show as hairlines.
type heroLayout float32

func (heroLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

func (r heroLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	end := 2 * float32(r)
	objs[0].Resize(fyne.NewSize(size.Width, size.Height-end+1))
	objs[1].Move(fyne.NewPos(-1, size.Height-end))
	objs[1].Resize(fyne.NewSize(size.Width+2, end))
}

// picture is an SVG of a size of its own. A canvas.Image draws its SVG anew on every refresh, even when hidden: the
// header's ThemeOverride empties Fyne's cache of them each time. A phone refreshes the whole window whenever its keyboard
// opens or closes; a picture draws only what has changed.
type picture struct {
	widget.BaseWidget
	image *canvas.Image
	size  fyne.Size
	drawn map[raster]image.Image // what it showed before, to show it again at once
}

// raster is an SVG drawn for a place of so many pixels: a window has another scale on another screen.
type raster struct {
	name       string
	wide, high int
}

func newPicture(r fyne.Resource, width, height float32) *picture {
	p := &picture{image: canvas.NewImageFromResource(r), size: fyne.NewSize(width, height), drawn: map[raster]image.Image{}}
	p.image.FillMode = canvas.ImageFillContain
	p.ExtendBaseWidget(p)
	return p
}

func (p *picture) MinSize() fyne.Size { return p.size }

func (p *picture) CreateRenderer() fyne.WidgetRenderer {
	return pictureRenderer{widget.NewSimpleRenderer(p.image)}
}

type pictureRenderer struct{ fyne.WidgetRenderer }

func (pictureRenderer) Refresh() {}

// SetResource shows r, and draws it only the first time: that takes a phone about 30 ms for each layer of the hamster.
func (p *picture) SetResource(r fyne.Resource) {
	var wide, high int
	if c := fyne.CurrentApp().Driver().CanvasForObject(p.image); c != nil {
		wide, high = c.PixelCoordinateForPosition(fyne.NewPos(p.image.Size().Width, p.image.Size().Height))
	}
	if was := p.image.Image; was != nil && (was.Bounds().Dx() == wide || was.Bounds().Dy() == high) { // not one drawn for another scale
		p.drawn[raster{p.image.Resource.Name(), wide, high}] = was
	}
	p.image.Resource, p.image.Image = r, p.drawn[raster{r.Name(), wide, high}]
	if p.image.Image == nil {
		p.image.Refresh()
		return
	}
	canvas.Refresh(p.image) // p.image.Refresh would draw r again
}

// entryAmount is e's amount signed in its own currency, "−1 600,00 RUB", and the colour of its kind.
func entryAmount(e ledger.Entry) (string, fyne.ThemeColorName) {
	if e.Kind == ledger.Income {
		return "+" + num().Amount(e.Amount) + " " + e.Currency, colorNameIncome
	}
	return "−" + num().Amount(e.Amount) + " " + e.Currency, colorNameExpense
}

// iconSize centres its one picture at that size. A canvas.Image asked for its size before it is first drawn reads its SVG
// anew every time, and layouts ask often.
type iconSize float32

func (s iconSize) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSquareSize(float32(s)) }

func (s iconSize) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Resize(s.MinSize(nil))
	objs[0].Move(fyne.NewPos((size.Width-float32(s))/2, (size.Height-float32(s))/2))
}

// chipSize is how big a category's icon is with its ground.
const chipSize = 40

// newChip is the slot for a category's icon on a tint of its colour, so a list is scanned by shape and colour before
// it is read; setChip fills it. It is a square of size, chipSize in a list of entries.
func newChip(size float32) *fyne.Container {
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = size * 0.3
	bg.SetMinSize(fyne.NewSquareSize(size))
	icon := canvas.NewImageFromResource(nil)
	icon.FillMode = canvas.ImageFillContain
	letter := newColorText("", theme.ColorNameForeground)
	letter.Alignment = fyne.TextAlignCenter // not by a container: a new letter in a reused row is not laid out again
	letter.TextStyle.Bold = true
	return container.NewCenter(container.NewStack(bg, container.New(iconSize(size*0.6), icon), letter))
}

// setChip shows the icon of e's category, or the first letter of one without.
func (u *ui) setChip(chip *fyne.Container, e ledger.Entry) {
	drawChip(chip, categoryColor(e), u.categoryIcon(e.Category), categoryName(e.Category))
}

// drawChip draws res in the ink of c on its tint, or without one name's first letter.
func drawChip(chip *fyne.Container, c fyne.ThemeColorName, res fyne.Resource, name string) {
	parts := chip.Objects[0].(*fyne.Container).Objects
	bg, icon, letter := parts[0].(*canvas.Rectangle), parts[1].(*fyne.Container).Objects[0].(*canvas.Image), parts[2].(*colorText)
	bg.FillColor = tinted(c)
	bg.Refresh()
	letter.Text = ""
	if res != nil {
		icon.Resource = theme.NewColoredResource(res, ink(c))
		icon.Refresh()
	} else {
		first, _ := utf8.DecodeRuneInString(name)
		letter.Text, letter.Color = strings.ToUpper(string(first)), ink(c)
	}
	setVisible(icon, res != nil)
	letter.Refresh()
}

// categoryHues colour the presets by group, so one hue means one kind of spending; a category typed in gets one
// by its name, the same on every device.
var categoryHues = map[string]int{
	"Жильё": 0, "Коммуналка": 0, "Связь": 0, "Подписки": 0, "Дом и быт": 0, "Уборка и стирка": 0, "Техника": 0, "Ремонт": 0, // home and bills: blue
	"Транспорт": 1, "Такси": 1, "Заправка": 1, "Автосервис": 1, "Мотосервис": 1, "Путешествия": 1, "Визы и документы": 1, // getting about: orange
	"Здоровье": 2, "Красота и уход": 2, "Спорт": 2, "Одежда": 2, "Развлечения": 2, "Хобби": 2, // body and leisure: teal
	"Кредиты": 3, "Страховка": 3, "Налоги": 3, "Комиссии банка": 3, // dues: pink
	"Продукты": 4, "Кафе и рестораны": 4, "Доставка еды": 4, // food: green
	"Дети": 5, "Образование": 5, "Питомцы": 5, "Подарки": 5, "Помощь близким": 5, "Благотворительность": 5, // those we care for: violet
}

func categoryColor(e ledger.Entry) fyne.ThemeColorName {
	switch {
	case e.Kind == ledger.Income:
		return colorNameIncome
	case e.Category == other:
		return theme.ColorNamePlaceHolder
	}
	i, ok := categoryHues[e.Category]
	if !ok {
		h := fnv.New32a()
		h.Write([]byte(e.Category))
		i = int(h.Sum32() % uint32(len(categoryColors)))
	}
	return categoryColors[i]
}

func (u *ui) reload() {
	u.newDay()
	u.showChip()                         // a sync may bring the family's name
	u.sync.quiet = quietDevices(u.store) // a sync that brought news of a device reloads too
	u.showStatus()
	c, err := u.store.MainCurrency() // each family has its own, and a sync may change it
	if err != nil {
		u.showError(err)
		return
	}
	mainCurrency = c
	es, err := u.store.Month(u.month.Format("2006-01"))
	if err != nil {
		u.showError(err)
		return
	}
	months := map[string]ledger.Totals{}
	for year := min(u.month.Year()-1, u.firstSpan().Year()); year <= u.month.Year(); year++ {
		m, err := u.store.Months(strconv.Itoa(year))
		if err != nil {
			u.showError(err)
			return
		}
		maps.Copy(months, m)
	}
	bases, err := u.sameDays(months)
	if err != nil {
		u.showError(err)
		return
	}
	if u.icons, err = u.store.Icons(); err != nil {
		u.showError(err)
		return
	}
	u.entries, u.pool = es, nil
	u.title.SetText(monthTitle(u.month))
	u.showTotals(months, bases)
	u.pages[1].Refresh() // a scroll does not notice what it holds getting shorter, and would show the blank after it
	if len(es) == 0 {
		u.fillQuick()
	}
	u.showTips()
	u.filter()
}

// filter lists the month's entries, or those of over that the scope and search leave, and says what those found add up
// to. The scope and search stay as another month or family is opened: the same shop in November, then in December.
func (u *ui) filter() {
	text := strings.TrimSpace(u.search.Text)
	narrowed, searching := u.scope != nil || text != "", u.searching || text != ""
	if u.scope == nil && !searching {
		u.over = periodMonth
	}
	some := len(u.entries) > 0
	ever := some
	if !some { // the search is on the shelf, and an empty month is where it is missed most
		n, _ := u.store.Count() // on error an empty month has none
		ever = n > 0
	}
	setVisible(u.shelfRow, ever && !searching)
	setVisible(u.search, searching)
	if setVisible(u.hints, searching && text == ""); u.hints.Visible() {
		u.fillHints()
	}
	setVisible(u.scopeRow, u.scope != nil && (searching || !u.scope.whole)) // else its tile says it all
	setVisible(u.overRow, narrowed)
	setVisible(u.found, narrowed && (!some || searching || !u.scope.whole || u.over != periodMonth))
	setVisible(u.empty, !some && !searching && !narrowed) // the hamster and a quick start
	setVisible(u.tips[0], !searching)                     // a tile tapped must stay under the finger
	joined, _ := u.store.Get("joined")
	setVisible(u.load, !ever && joined == "")
	u.hint.Importance = widget.MediumImportance // what to do now, not a remark
	switch {
	case ever:
		u.hint.Importance = widget.LowImportance
		u.hint.SetText(tr("Записей за этот месяц нет"))
	case joined != "":
		u.hint.SetText(tr("Записи семьи появятся сами.\nОткройте Greedster на другом\nустройстве в той же сети Wi-Fi"))
	default:
		u.hint.SetText(tr("Запишите первый расход:\nвыберите категорию\nили нажмите «+»"))
	}
	if u.shelfRow.Visible() {
		u.fillShelf()
	}
	if u.scope != nil {
		u.scopeChip.SetText(u.scope.label)
	}
	u.shown, u.spreadBox.Objects = u.entries, nil
	if narrowed {
		u.find(text)
	}
	u.list.arrange()
	u.pages[0].Refresh() // lays the list out again at its new height
	u.list.place()       // which may be the one it had
	u.showUp()
}

// find puts what the scope and the search text leave of over into shown, and says what that adds up to, by month too.
func (u *ui) find(text string) {
	if u.pool == nil {
		u.names = nil
		for _, kind := range []string{ledger.Expense, ledger.Income} {
			often, rest := u.allCategories(kind)
			u.names = append(append(u.names, often...), rest...)
		}
		u.names = slices.DeleteFunc(u.names, func(c string) bool { return !strings.Contains(c, " ") && !strings.Contains(categoryName(c), " ") })
	}
	q := parseQuery(text, u.names)
	over := u.over
	if q.from != "" {
		over = periodAll // "такси 2025" is all of 2025, wherever the 12 months begin
	}
	setVisible(u.overRow, q.from == "") // the days named say it instead
	for i, name := range u.overNames {
		name.setActive(period(i) == over)
	}
	if u.pool == nil || u.pooled != over {
		es, err := u.entriesOver(over)
		if err == nil {
			u.pool, err = u.candidates(es)
		}
		if err != nil {
			u.pool, u.shown = nil, nil
			setLines(u.found, caption(plain(err).Error()))
			return
		}
		u.pooled = over
		u.poolFrom, u.poolTo = u.window(over, es)
	}
	var found, guessed []candidate
	u.shown = nil
	outside := false // found by its text in spite of the days
	for _, c := range u.pool {
		if u.scope != nil && !u.scope.matches(c.e) {
			continue
		}
		ok, guess := q.matches(c)
		if !ok {
			continue
		}
		found, u.shown = append(found, c), append(u.shown, c.e)
		if guess {
			guessed = append(guessed, c)
		}
		outside = outside || q.from != "" && (c.e.Date < q.from || c.e.Date > q.to)
	}
	first, last := u.poolFrom, u.poolTo
	if q.from > begin && !outside {
		first, _ = time.ParseInLocation(time.DateOnly, q.from, time.Local)
	}
	if q.from != "" && q.to < end && !outside {
		last, _ = time.ParseInLocation(time.DateOnly, q.to, time.Local)
	}
	said := tr("Ничего не найдено")
	if len(found) > 0 {
		said = fmt.Sprintf(tr("Найдено %d"), len(found))
	}
	if q.limits != "" {
		said += " · " + q.limits
	}
	if over != periodMonth && !first.After(last) {
		said += " · " + daysName(first, last)
	}
	if len(found) == 0 && len(q.words) > 1 { // else the one word is what it says
		why := tr(" · нет записей, где есть всё сразу")
		for _, words := range q.words {
			if !slices.ContainsFunc(u.pool, func(c candidate) bool { has, _ := anyOf(words, c); return has }) {
				why = fmt.Sprintf(tr(" · нет записей со словом «%s»"), words[0].text)
				break
			}
		}
		said += why
	}
	spent, missing := sumOf(found, ledger.Expense)
	received, unpaid := sumOf(found, ledger.Income)
	lines := []widget.RichTextSegment{caption(said)}
	var sums []string
	if spent > 0 {
		sums = append(sums, fmt.Sprintf(tr("потрачено %s"), money(spent)))
	}
	if received > 0 {
		sums = append(sums, fmt.Sprintf(tr("получено %s"), money(received)))
	}
	if len(sums) > 0 {
		// The sums are the answer, and after the rest of the text a phone would tear one between its thousands.
		lines = append(lines, line(strings.Join(sums, " · "), theme.ColorNameForeground, theme.SizeNameCaptionText, true))
	}
	if len(guessed) > 0 {
		out, _ := sumOf(guessed, ledger.Expense)
		in, _ := sumOf(guessed, ledger.Income)
		lines = append(lines, caption(fmt.Sprintf(tr("из них в «Прочем» %d на %s"), len(guessed), money(out+in))))
	}
	if missing += unpaid; missing > 0 {
		oldest := "" // found has the newest first
		for _, c := range found {
			if c.worth.Main == 0 {
				oldest = c.e.Date
			}
		}
		lines = append(lines, caption(missingText(missing, missing, oldest)))
	}
	setLines(u.found, lines...)
	if over == periodMonth {
		return
	}
	if first.Before(u.poolFrom) {
		first = u.poolFrom
	}
	if last.After(u.poolTo) {
		last = u.poolTo
	}
	kind := ledger.Expense
	if spent == 0 {
		kind = ledger.Income
	}
	if c := spread(kind, found, first, last); c != nil {
		u.spreadBox.Objects = []fyne.CanvasObject{c}
	}
}

// lookOver sets how far back the scope and search look.
func (u *ui) lookOver(p period) {
	u.over = p
	u.filter()
}

// entryScope is an Entries filter: a whole category, or one by-note row of it on Totals by its note key, in any category
// if it names none; label names it on the chip.
type entryScope struct {
	kind, category, key, label string
	whole                      bool
}

// matches reports whether e is in the scope: same kind and category, and same note key as noteGroups used.
func (s *entryScope) matches(e ledger.Entry) bool {
	return e.Kind == s.kind && (e.Category == s.category || s.category == "") && (s.whole || importer.ShopKey(e.Note) == s.key)
}

// setScope narrows Entries to exactly the by-note row just tapped, replacing the search text with its chip. note is
// an entry's own, not the row's: the key of a shortened note may differ.
func (u *ui) setScope(kind, category, note string) {
	u.scope = &entryScope{kind: kind, category: category, key: importer.ShopKey(note), label: scopeLabel(category, importer.Shop(note))}
	u.closeSearch() // a note typed in the search narrows inside the scope instead
}

// dropScopeHiding drops the scope when an entry just added falls outside it, so the chip never hides what was added.
func (u *ui) dropScopeHiding(es ...ledger.Entry) {
	if u.scope != nil && slices.ContainsFunc(es, func(e ledger.Entry) bool { return !u.scope.matches(e) }) {
		u.scope = nil
	}
}

// removeScope drops the filter of the chip, leaving the search text as it is.
func (u *ui) removeScope() {
	u.scope = nil
	u.filter()
}

// scopeText is how wide the chip's label may be: a long note still fits a 360 px phone beside the remove icon.
const scopeText = 280

// scopeLabel names the chip: the category as shown and the note, cut in the middle when a phone would not fit it, as
// a bank's note ends with the shop.
func scopeLabel(category, note string) string {
	s := details(categoryName(category), note)
	r := []rune(s)
	for n := len(r) - 1; n > 1 && buttonText(s) > scopeText; n-- {
		s = string(r[:n/2]) + "…" + string(r[len(r)-(n-n/2):])
	}
	return s
}

func (u *ui) edit(e ledger.Entry) {
	category := u.newCategoryField(e.Kind, e.Category)
	kinds := translated(kindLabels, tr)
	kind := newKindToggle(kinds, func(s string) {
		of := ledger.Expense
		if s == kinds[1] {
			of = ledger.Income
		}
		category.set(of, category.category)
	})
	kind.SetSelected(kinds[0])
	if e.Kind == ledger.Income {
		kind.SetSelected(kinds[1])
	}

	date := newDateField(e.Date, u.w.Canvas())
	amount := newAmountEntry()
	amount.SetPlaceHolder(tr("1234,50"))
	if e.Amount > 0 {
		amount.SetText(num().Amount(e.Amount))
	}
	amount.Validator = func(s string) error {
		if _, err := num().Parse(s); err != nil {
			return errors.New(tr("нужна сумма больше нуля, до 2 знаков после запятой"))
		}
		return nil
	}
	currency := newPicker(currenciesWith(e.Currency))
	currency.SetSelected(e.Currency)
	// The category's notes so far: "Makro" picked, not typed again as "makro", keeps the totals by note whole.
	note := newSelectEntry(nil)
	notes := func(category string) {
		ns, _ := u.store.Notes(category) // on error nothing is offered: a hint only
		note.SetOptions(ns)
		setVisible(note.ActionItem, len(ns) > 0)
	}
	notes(e.Category)
	category.OnChanged = notes
	note.SetText(e.Note)
	repeat := newCheck()
	day, err := u.store.RepeatDay(e.Series)
	if err != nil {
		u.showError(err)
	}
	was := day > 0
	repeat.SetChecked(was)
	// The box names the day it repeats on: a series keeps its own, a new one starts on the entry's date.
	onDay := func(d int) { repeat.SetText(fmt.Sprintf(tr("Повторять каждое %s"), ordinal(d))) }
	if was {
		onDay(day)
	} else {
		date.OnChanged = func(s string) {
			if d, err := time.Parse(time.DateOnly, s); err == nil {
				onDay(d.Day())
			}
		}
		date.SetDate(date.date)
	}

	title := tr("Новая запись")
	sum := widget.NewFormItem(tr("Сумма"), amount)
	items := []*widget.FormItem{
		widget.NewFormItem(tr("Тип"), kind),
		widget.NewFormItem(tr("Дата"), date),
		widget.NewFormItem(tr("Категория"), category),
		sum,
		widget.NewFormItem(tr("Валюта"), currency),
		widget.NewFormItem(tr("Заметка"), note),
	}
	last := fyne.CanvasObject(repeat) // one row with Duplicate: a row more and the form scrolls on a phone
	var corner fyne.CanvasObject
	var d dialog.Dialog
	shown := e
	if e.ID == "" && Scan != nil {
		hint := func(text string) {
			sum.HintText = text
			_ = amount.Validate() // redraws the hint
		}
		amount.OnChanged = func(string) {
			if sum.HintText != "" { // typed over, the sum is not the receipt's any more
				hint("")
			}
		}
		corner = widget.NewButtonWithIcon(tr("Сканировать чек"), theme.MediaPhotoIcon(), func() {
			u.scanReceipt(func(r ledger.Entry, check string) {
				kind.SetSelected(kinds[0])
				if r.Kind == ledger.Income {
					kind.SetSelected(kinds[1])
				}
				amount.SetText(num().Amount(r.Amount))
				hint(check)
				if r.Date != "" {
					date.SetDate(r.Date)
				}
				if r.Currency != "" {
					currency.SetSelected(r.Currency)
				}
			})
		})
	}
	if e.ID != "" {
		title = tr("Изменить запись")
		if e.Confirmed() {
			title += " · " + tr("сверено с выпиской") // a line of its own would push Save off a phone's screen
		}
		// Copies the entry as saved, not unsaved edits in this form, dated today: the next rent, the same groceries.
		dup := widget.NewButton(tr("Дублировать"), func() { // no icon: beside "Повторять каждое 23-е" a phone has no room for it
			d.Hide()
			c := shown
			c.ID, c.Author, c.Date, c.Series, c.Checked, c.Statement, c.Bank = "", "", time.Now().Format(time.DateOnly), "", "", "", ""
			u.edit(c)
		})
		last = container.NewBorder(nil, nil, repeat, dup)
		corner = widget.NewButtonWithIcon("", theme.NewColoredResource(theme.DeleteIcon(), colorNameExpense), func() {
			u.confirmDelete(tr("Удалить запись?"), shown, func() { d.Hide() }) // a "No" keeps the form, unsaved edits and all
		})
	}
	d = u.showForm(title, tr("Сохранить"), tr("Отмена"), corner, items, func() error {
		if date.date == "" {
			return errors.New(tr("укажите дату"))
		}
		e = shown // as saved: a try before this one may have failed, or saved the entry and not its monthly part
		e.Kind = ledger.Expense
		if kind.Selected == kinds[1] {
			e.Kind = ledger.Income
		}
		e.Date = date.date
		used, _ := u.store.Categories(e.Kind) // on error the category is kept as picked
		e.Category = categoryKey(category.category, used)
		e.Amount, _ = num().Parse(amount.Text) // the form validated it
		e.Currency = currency.Selected
		e.Note = strings.TrimSpace(note.Text)
		var err error
		moved := 0 // other entries that went along
		saved := e
		if e.ID == "" {
			e.Author, _ = u.store.Get("name")
			saved, err = u.store.Save(e)
		} else {
			moved, err = saveEdit(u.store, shown, e)
		}
		if err == nil {
			shown = saved // if the monthly part fails, the next Save edits this entry, not adds one more
			if e.ID == "" {
				u.dropScopeHiding(saved) // an edit may leave the chip's row: moving bank entries out of «Прочее» one by one
			}
		}
		if err == nil && repeat.Checked != was {
			saved, err = u.store.SetRepeat(saved, repeat.Checked)
			if today, ok := dueToday(); err == nil && saved.Series != "" && ok {
				// An entry dated months back catches up now; offline since the start, within the hour. A try like the hourly
				// one: the dock tells how the last went, and the form has nothing left to save.
				_, u.running[u.store].monthlyErr = u.store.Repeat(today)
			}
		}
		if slices.Contains(ledger.Currencies, e.Currency) { // the next new entry starts in it: never in one without rates here
			_ = u.store.Set("currency", e.Currency) // a convenience; losing it is harmless
		}
		u.edited()
		if moved > 0 && u.scope != nil && len(u.shown) == 0 {
			u.removeScope() // the whole row went along: its chip would list nothing
		}
		u.updateRates(u.running[u.store])
		return err
	}, last)
}

// updateRates fetches the rates r's family lacks now, not at the next pass, so a new entry shows converted.
func (u *ui) updateRates(r *runningLedger) {
	u.bg.Go(func() { r.node.UpdateRates(r.ctx) })
}

// edited shows what the user just changed in the family's entries and sends it to the other devices at once.
func (u *ui) edited() {
	u.reload()
	syncNow(u.lan)
}

// confirmDelete asks before deleting e; on a Yes gone runs first, to close what showed e.
func (u *ui) confirmDelete(question string, e ledger.Entry, gone func()) {
	u.openDialog(dialog.NewConfirm(question, describe(e), func(ok bool) {
		if !ok {
			return
		}
		// A sync may have matched it with a payment meanwhile: deleting that unseen would lose the payment.
		es, err := u.store.Entries() // of every month: a search shows them all, and it may have changed its date
		if err != nil {
			u.showError(err)
			return
		}
		if i := slices.IndexFunc(es, func(now ledger.Entry) bool { return now.ID == e.ID }); i >= 0 && es[i] != e {
			u.confirmDelete(tr("Запись изменилась. Удалить?"), es[i], gone)
			return
		}
		gone()
		if err := u.store.Delete(e.ID); err != nil {
			u.showError(err)
		}
		u.edited()
	}, u.w))
}

// nameEntry is the field for who signs the entries, filled with cur.
func nameEntry(cur string) *entry {
	name := newEntry()
	name.SetText(cur)
	name.SetPlaceHolder(tr("Папа, Мама…"))
	name.Validator = func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(tr("как вас зовут?"))
		}
		return nil
	}
	return name
}

// codeEntry is the field for a family code, filled with family: hidden then, with buttons to show it, to copy it or, on a
// phone, share it, and to give it to a phone. On a phone the camera reads one into it.
func (u *ui) codeEntry(family string) *entry {
	// Wrapped, all of it in view: on one line it scrolled sideways under the buttons.
	code := newEntry()
	code.MultiLine = true
	code.Wrapping = fyne.TextWrapBreak
	if family != "" { // before SetText: it builds the renderer, which takes the action item only once
		code.Password = true // kept out of screenshots and screen sharing until asked for
		show := widget.NewButtonWithIcon("", theme.VisibilityIcon(), nil)
		hide := func() {
			code.Password = true
			show.SetIcon(theme.VisibilityIcon())
			code.Refresh()
		}
		reveal := func() {
			code.Password = false
			show.SetIcon(theme.VisibilityOffIcon())
			code.Refresh()
			u.inSight(hide)
		}
		// Whoever sees the code once has all the family's entries, later ones too, so an unlocked phone in hand is not enough.
		guarded := func(do func()) func() { return func() { u.asOwner(tr("Код семьи"), do) } }
		show.OnTapped = func() {
			if code.Password {
				guarded(reveal)()
			} else {
				hide()
			}
		}
		inField := func() string { // a new code just read or pasted is given on, not the old one
			if c, err := ledger.CleanFamilyCode(code.Text); err == nil {
				return c
			}
			return family
		}
		give := widget.NewButtonWithIcon("", theme.ContentCopyIcon(), guarded(func() { copySecret(inField()) }))
		if Share != nil { // Android lets an app off the screen neither read the clipboard nor run, so a copy would stay there
			give = widget.NewButtonWithIcon("", theme.NewThemedResource(drawing("share-network")), guarded(func() { Share(inField()) }))
		}
		buttons := container.NewGridWithColumns(2, show, give,
			widget.NewButtonWithIcon("", theme.NewThemedResource(drawing("qr-code")), guarded(func() { u.showQR(inField()) })))
		if Scan != nil { // the family may have a new code
			buttons.Add(widget.NewButtonWithIcon("", theme.MediaPhotoIcon(), func() {
				u.scanCode(func(c string) {
					code.SetText(c)
					reveal() // hidden, the new code would look the same, as if nothing was read
				})
			}))
		}
		code.ActionItem = buttons
	} else if Scan != nil {
		code.ActionItem = widget.NewButtonWithIcon("QR", theme.MediaPhotoIcon(), func() { u.scanCode(code.SetText) })
	}
	code.SetText(family)
	code.SetPlaceHolder(tr("Вставьте или впишите код"))
	code.AlwaysShowValidationError = true // by default Fyne hides it while the field has focus, and Start stays enabled
	code.Validator = func(s string) error {
		if _, err := ledger.CleanFamilyCode(s); err != nil && strings.TrimSpace(s) != "" {
			return errors.New(tr("код неполный или с опечаткой"))
		}
		return nil
	}
	return code
}

// subPage shows one category of settings in place of their list, under a row back to it.
func (u *ui) subPage(title string, body fyne.CanvasObject) {
	u.pageUnder(tr("Настройки"), u.settingsMenu, title, body)
}

// pageUnder shows a page of settings under a row back to the page parent, which back shows.
func (u *ui) pageUnder(parent string, back func(), title string, body fyne.CanvasObject) {
	row := widget.NewButtonWithIcon(parent, theme.NavigateBackIcon(), back)
	row.Alignment, row.Importance = widget.ButtonAlignLeading, widget.LowImportance
	u.setView(container.NewVBox(row, pageTitle(title), body))
	u.back = back
}

// formPage shows a category of settings as a form on a card, with below under it.
func (u *ui) formPage(title string, items []*widget.FormItem, onSubmit func() error, below ...fyne.CanvasObject) {
	form := u.pageForm(items, onSubmit)
	u.subPage(title, container.NewVBox(append([]fyne.CanvasObject{panel(form)}, below...)...))
	form.Validate() // as dialog.NewForm does: Save starts disabled while a field is invalid
}

// errAsking is no failure: the form stays as filled while the phone asks for its owner, who may close the question by
// mistake. The answer goes on from there.
var errAsking = errors.New("the phone asks for its owner")

// pageForm is a form on the settings page; Save and Cancel go back to the list, but an error of onSubmit shows over the
// form, which stays as filled.
func (u *ui) pageForm(items []*widget.FormItem, onSubmit func() error) *widget.Form {
	form := widget.NewForm(items...)
	form.Orientation = widget.Vertical // labels above fields fit a phone
	form.SubmitText, form.CancelText = tr("Сохранить"), tr("Отмена")
	form.OnSubmit = func() {
		switch err := onSubmit(); {
		case errors.Is(err, errAsking):
			return
		case err != nil:
			u.showError(err)
			return
		}
		u.settingsMenu() // after the save, to name the family as saved
	}
	form.OnCancel = u.settingsMenu
	sitIn(u.pages[2], items)
	return form
}

// setView puts v on the settings page in place of what was there, scrolled to its top.
func (u *ui) setView(v fyne.CanvasObject) {
	u.view.Objects, u.back = []fyne.CanvasObject{v}, nil
	u.view.Refresh()
	u.pages[2].ScrollToTop()
}

// pageTitle is a settings page's title; it wraps, so a long family name never widens the page past a phone.
func pageTitle(text string) *widget.Label {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName, l.Wrapping = theme.SizeNameSubHeadingText, fyne.TextWrapWord
	return l
}

// showFitted shows d as wide as the window allows, up to a phone's width on a desktop.
func (u *ui) showFitted(d dialog.Dialog) {
	u.openDialog(d)
	cw := u.w.Canvas().Size().Width
	if cw == 0 { // on mobile before the first frame
		cw = 320 // fits any phone, and wrapped text alone would be as narrow as a button
	}
	size := fyne.NewSize(min(cw-2*theme.Padding(), 440), 0)
	d.Resize(size)
	d.Resize(size) // again: wrapped text measured its height at the narrow first layout
}

// readWeek takes the day the device's weeks start on from its settings: Sunday if set so, else Monday.
func readWeek(home *ledger.Home) {
	weekStart = time.Monday
	if w, _ := home.Get("week"); w == "sunday" { // on error Monday, the default
		weekStart = time.Sunday
	}
}

// languageSelect picks the app's language, on the one in use.
func languageSelect() *widget.Select {
	var names []string
	for _, l := range languages {
		names = append(names, l.name)
	}
	s := widget.NewSelect(names, nil)
	for _, l := range languages {
		if l.code == language {
			s.SetSelected(l.name)
		}
	}
	return s
}

// setLanguage switches the app to the language named name, if it is another one, and rebuilds the window in it.
func (u *ui) setLanguage(name string) error {
	for _, l := range languages {
		if l.name == name && l.code != language {
			if err := u.home.Set("lang", l.code); err != nil {
				return err
			}
			u.build()
		}
	}
	return nil
}

// settings edits the family on screen on the settings page: who signs, its name and code (an empty code makes a new
// one), and leaving it. first: nothing is set up yet, so a dialog greets with the families left lately, the choice between
// a new family and one by its code, and the language instead, and cannot be cancelled (nothing works without a name and
// code).
func (u *ui) settings(first bool) {
	cur, _ := u.store.Get("name")
	name := nameEntry(cur)
	family, _ := u.store.Family()
	code := u.codeEntry(family)
	was, _ := u.store.Title()
	title := newEntry()
	title.SetText(was)
	title.SetPlaceHolder(tr("Ивановы, Бабушка…"))
	lang := languageSelect()

	nameItem := widget.NewFormItem(tr("Пользователь"), name)
	nameItem.HintText = tr("Этим именем подписываются новые записи")
	codeItem := widget.NewFormItem(tr("Код семьи"), code)
	titleItem := widget.NewFormItem(tr("Название семьи"), title)
	titleItem.HintText = tr("Видно на всех устройствах семьи")

	has, herr := u.store.HasContent()
	way := wayUnset
	if has || herr != nil || family != "" { // entries back from a backup: their code is most likely on another device
		way = wayCode
	}
	fresh := ledger.NewFamilyCode() // one for every try: a second one would add a second family
	save := func() error {
		c := strings.TrimSpace(code.Text)
		if first {
			var err error
			if c, err = codeFor(way, c); err != nil {
				return err
			}
		}
		family, ferr := u.store.Family() // a try before this one may have got into it, and no further
		lost := errors.Is(ferr, ledger.ErrCodeLost)
		me := strings.TrimSpace(name.Text)
		err := u.store.Set("name", me)
		if t := strings.TrimSpace(title.Text); t != was { // untouched, it must not overwrite a name another device gave since
			err = errors.Join(err, u.store.SetTitle(t))
		}
		has, herr := u.store.HasContent()
		has = has || herr != nil // only a ledger with content has something to carry over or keep back
		if c == "" {
			if !first && (has || lost) && family == "" { // the field was empty before: nobody has cleared it for a new code
				u.askNewCode(fresh)
				return err
			}
			c = fresh
		}
		// Checked again: Enter can submit past the form, and a bad code must not drop the device into a new family.
		if c, cerr := ledger.CleanFamilyCode(c); cerr != nil {
			err = errors.Join(err, errors.New(tr("код неполный или с опечаткой")))
		} else if other := u.otherFamily(c); err == nil && other != nil {
			err = fmt.Errorf(tr("Это код семьи «%s»"), familyName(other))
		} else if err == nil && (c != family || !u.sync.on) { // not on: the code did not open at the start and does now
			alone := len(u.home.Ledgers)+len(u.home.Failed) == 1
			own, _ := u.store.HasCode(c) // a lost one, typed in again
			left, lerr := u.leftFamily(c)
			apart := !has // nothing here to join it with
			if has && left != nil && lerr == nil {
				apart, lerr = u.store.Apart(left)
			}
			take := func() error {
				switch {
				case own:
					return u.changeCode(c)
				case lerr != nil:
					return lerr
				case first && (alone && left == nil || !has):
					return u.addFamily(c, "", me) // back into a family left lately, or into this ledger
				case left != nil && apart:
					return u.openBeside(c, left)
				case lost || has && (family != "" || left != nil || first && c != fresh):
					u.askFamily(c, left) // the same family's code or another's
					return nil
				}
				return u.changeCode(c)
			}
			if first || own || AskOwner == nil { // the first run asks sooner, in familyWay
				err = take()
			} else { // with a code of a stranger's own, what is entered on this phone would go to the stranger
				u.asOwner(tr("Код семьи"), func() {
					if err := take(); err != nil {
						u.showError(err)
						return
					}
					u.settingsMenu()
				})
				return errAsking
			}
		}
		if first && err == nil {
			err = u.setLanguage(lang.Selected)
			if in, _ := u.store.Family(); way == wayCode && in != "" { // else askFamily is asking which it is
				u.cameByCode()
			}
		}
		return err
	}
	if !first {
		codeItem.HintText = tr("Очистите поле, чтобы получить новый код")
		leave := widget.NewButtonWithIcon(tr("Выйти из семьи"), theme.LogoutIcon(), u.confirmLeave)
		leave.Importance = widget.DangerImportance // off the card, away from Save: it takes the family off the device
		u.formPage(fmt.Sprintf(tr("Семья «%s»"), familyName(u.store)), []*widget.FormItem{nameItem, titleItem, codeItem}, save,
			spacer(0, theme.Padding()), leave)
		return
	}
	var greet func()
	greet = func() {
		var d dialog.Dialog
		var items []*widget.FormItem
		// On top: coming back is likelier than a new name after leaving the last family.
		if rows := u.leftRows(func() { d.Hide() }, func() { d.Hide(); u.settings(true) }); len(rows) > 0 {
			items = append(items, widget.NewFormItem(tr("Вернуться в семью"), container.NewVBox(rows...)))
		}
		items = append(items, u.familyWay(way, has, func(w int) {
			way = w
			d.Hide()
			greet() // anew: a form cannot hide a field
		}))
		if way == wayCode {
			items = append(items, codeItem)
		}
		items = append(items, nameItem, widget.NewFormItem(tr("Язык"), lang))
		d = u.showForm(tr("Добро пожаловать в Greedster"), tr("Начать"), "", nil, items, save)
	}
	greet()
}

// changeCode keeps the ledger on screen and syncs it under code: the same family with a new code. Devices still on
// the old one hear so from this device for a week.
func (u *ui) changeCode(code string) error {
	key, err := u.store.SetFamily(code)
	if err != nil {
		return err
	}
	u.node.SetKey(key)
	u.lan.SetFormers(u.home.Formers())
	u.sync.on = true
	u.startSync()
	u.showStatus()
	return err
}

// askNewCode asks before the family on screen, with a lost code or with entries but no code, gets the new code: its other
// devices then need it.
func (u *ui) askNewCode(code string) {
	msg := widget.NewLabel(fmt.Sprintf(tr("Кода семьи «%s» на этом устройстве нет. Он может быть на другом устройстве семьи. С новым кодом записи останутся, но его придётся ввести на всех её устройствах."), familyName(u.store)))
	msg.Wrapping = fyne.TextWrapWord
	u.showFitted(dialog.NewCustomConfirm(tr("Новый код семьи"), tr("Сделать новый код"), tr("Отмена"), msg, func(ok bool) {
		if !ok {
			return
		}
		if err := u.changeCode(code); err != nil {
			u.showError(err)
		}
	}, u.w))
}

// askFamily asks whether a new code is the same family's or another's: the ledger must go only to its own family.
// The buttons say what each answer does, so the question stands alone. left is the family of that code left lately, if any,
// and not known to be another: as the same family, this ledger takes in its entries, and it goes
// from the device unless some are alive in it alone.
func (u *ui) askFamily(code string, left *ledger.Store) {
	s := u.store
	n, _ := s.Count()
	text := fmt.Sprintf(tr("Записей в семье «%s»: %d. Новый код — для этой же семьи или для другой?"), familyName(s), n)
	stay := tr("Та же семья — записи остаются")
	if left != nil {
		text = fmt.Sprintf(tr("Это код семьи «%s», из которой вы вышли. В семье «%s» записей: %d. Это одна и та же семья?"), familyName(left), familyName(s), n)
		stay = tr("Та же семья — записи объединятся")
	}
	msg := widget.NewLabel(text + "\n\n" + tr("Файлы семьи, сохранённые раньше, откроются только со старым кодом: сохраните новый."))
	msg.Wrapping = fyne.TextWrapWord
	var d dialog.Dialog
	done := func(err error) {
		d.Hide() // last: only now it shows whether the family has its code
		if err != nil {
			u.showError(err)
		}
	}
	same := widget.NewButton(stay, func() {
		if left == nil {
			done(u.changeCode(code))
			return
		}
		u.behindProgress(tr("Объединяю записи…"), func() func() {
			err := s.Absorb(left) // before the code: without it that family can still come back
			spent := false
			if err == nil {
				spent, err = s.Covers(left)
			}
			return func() {
				if err == nil {
					err = u.changeCode(code)
				}
				if err == nil && spent {
					err = u.forget(left)
				}
				done(err)
				u.edited()
			}
		})
	})
	other := widget.NewButton(tr("Другая семья — откроется отдельно"), func() { done(u.openBeside(code, left)) })
	// Stacked, not in the button row: the labels are too long for a phone side by side.
	d = dialog.NewCustom(tr("Новый код семьи"), tr("Отмена"), container.NewVBox(msg, same, other), u.w)
	d.SetOnClosed(u.setUp) // cancelled or failed, a first run still needs a code
	u.showFitted(d)
}

// copySecret copies s and takes it back out of the clipboard a minute later, unless something else was copied since.
// Windows clipboard history (Win+V) and cloud clipboard keep their own copy; only not copying avoids those.
func copySecret(s string) {
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent(s)
	later(time.Minute, func() {
		if clip.Content() == s {
			clip.SetContent("")
		}
	})
}

// formView holds the form of a dialog and scrolls it when the window is too short, as above a phone's keyboard or
// with the phone on its side. It keeps the field typed into in view. As wide as the window allows, up to a phone's
// width on a desktop.
type formView struct {
	w      fyne.Window
	scroll *container.Scroll
	corner fyne.CanvasObject // a button in the dialog's top corner, nil for none
	frame  float32           // what the dialog adds above and below the form
	height float32           // as last laid out
}

func (v *formView) MinSize([]fyne.CanvasObject) fyne.Size {
	size := v.scroll.Content.MinSize().SubtractWidthHeight(2*theme.Padding(), 0)
	if _, area := v.w.Canvas().InteractiveArea(); area.Height > 0 { // zero on mobile before the first frame
		const sides = 32 // the dialog's blank on both sides of its content
		size.Width = max(size.Width, min(area.Width-2*theme.Padding(), 440)-sides)
		size.Height = min(size.Height, area.Height-v.frame)
	}
	return size
}

func (v *formView) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	// Over the dialog's blank sides too, so the scroll bar and clipping stay off the fields' edges.
	pad := theme.Padding()
	v.scroll.Move(fyne.NewPos(-pad, 0))
	v.scroll.Resize(size.AddWidthHeight(2*pad, 0))
	if v.corner != nil { // over the form, right of the title: Fyne's dialog has no place for a button there
		b := v.corner.MinSize()
		v.corner.Resize(b)
		v.corner.Move(fyne.NewPos(size.Width+2*pad-b.Width, -b.Height-3*pad))
	}
	if v.height != size.Height {
		v.height = size.Height
		showFocused(v.w.Canvas(), v.scroll)
	}
}

// nextTurn runs f once the event loop is done with what it handles now. Under the test driver, which has no loop, that
// is at once; a test swaps it to do something in between.
var nextTurn = fyne.Do

// showForm works like dialog.ShowForm but puts labels above fields, so the form fits a phone screen, and below under
// them. The buttons stay on screen however short the window is. An empty cancel leaves the form without a Cancel button,
// a nil corner its top right corner empty. An error of onSubmit shows over the form, which stays as filled.
func (u *ui) showForm(title, submit, cancel string, corner fyne.CanvasObject, items []*widget.FormItem, onSubmit func() error, below ...fyne.CanvasObject) dialog.Dialog {
	form := widget.NewForm(items...)
	form.Orientation = widget.Vertical
	sides := layout.NewCustomPaddedLayout(0, 0, theme.Padding(), theme.Padding())
	view := &formView{w: u.w, corner: corner, scroll: container.NewVScroll(container.New(sides, container.NewVBox(append([]fyne.CanvasObject{form}, below...)...)))}
	sitIn(view.scroll, items)
	body := container.New(view, view.scroll)
	if corner != nil {
		body.Add(corner)
	}
	d := dialog.NewCustomWithoutButtons(title, body, u.w)
	dismiss := d.Dismiss
	if cancel == "" {
		dismiss = nil
	}
	save := widget.NewButtonWithIcon(submit, theme.ConfirmIcon(), func() {
		d.Hide() // first: hidden later, it would take along the dialogs onSubmit opens over it
		if err := onSubmit(); err != nil {
			u.showDialog(d, dismiss)
			u.showError(err)
		}
	})
	save.Importance = widget.HighImportance
	buttons := []fyne.CanvasObject{save}
	if cancel != "" {
		buttons = []fyne.CanvasObject{widget.NewButtonWithIcon(cancel, theme.CancelIcon(), d.Hide), save}
	}
	d.SetButtons(buttons)
	view.frame = d.MinSize().Height - body.MinSize().Height
	u.showDialog(d, dismiss)
	// As dialog.NewForm does: Save is disabled while a field is invalid.
	valid := func(err error) {
		if err != nil {
			save.Disable()
		} else {
			save.Enable()
		}
	}
	valid(form.Validate())
	form.SetOnValidationChanged(valid)
	d.Resize(d.MinSize())
	// Again: wrapped hints measured their height at the narrow first layout; at the final width they need less.
	d.Resize(d.MinSize())
	return d
}

// dueToday is the date monthly entries fall due by, the rate source's; end-to-end tests swap it as they are offline.
var dueToday = ledger.Today

// runSync syncs over the LAN until ctx is done; end-to-end tests swap it so they never take the real port.
var runSync = (*ledger.LAN).Run

// syncNow syncs ahead of the LAN's next turn; end-to-end tests swap it as they do runSync.
var syncNow = (*ledger.LAN).SyncNow

// startSync starts the LAN, once, when a first family has its code.
func (u *ui) startSync() {
	u.syncOnce.Do(func() { u.bg.Go(func() { runSync(u.lan, u.ctx) }) })
}

// onListen runs on a sync goroutine.
func (u *ui) onListen(err error) {
	fyne.Do(func() {
		u.sync.listens(err)
		u.showStatus()
	})
}

// onNets runs on a sync goroutine, every few seconds.
func (u *ui) onNets(err error) {
	fyne.Do(func() {
		if u.sync.knowsNets(err) {
			u.showStatus()
		}
	})
}

// onSync runs on a sync goroutine.
func (u *ui) onSync(peer string, err error) {
	at := time.Now()
	fyne.Do(func() {
		if !u.sync.hear(peer, err, at) {
			return
		}
		u.showStatus()
		if u.sync.heard[peer].text != "" { // the line goes on time, even if nothing else redraws the dock
			later(heardFor, func() {
				if u.sync.heard[peer].over(time.Now()) { // no redraw on top for a device that fails every sync
					u.showStatus()
				}
			})
		}
	})
}

// later runs f on the UI goroutine after d; tests swap it to run f when they choose.
var later = func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }

// showStatus speaks in the dock only when there is something to say, so the line never hangs there for nothing: a family
// that did not open; a day without a backup and monthly entries not added, as either is found out too late otherwise;
// and what sync has to say (syncState).
func (u *ui) showStatus() {
	var families []string
	for _, f := range u.home.Failed {
		if c, ok := u.lost[f]; ok {
			families = append(families, fmt.Sprintf(tr("Семья «%s» не открылась: %v. Вернуть её из копии можно в настройках, «Все семьи»"), c.title, reason(f.Err)))
			continue
		}
		families = append(families, fmt.Sprintf(tr("Одна из семей не открылась, её файлы остались на месте: %v"), reason(f.Err)))
	}
	for _, s := range u.home.Ledgers { // the ones not on screen too: their families lose as much
		if r := u.running[s]; r != nil && r.backupErr != nil {
			families = append(families, fmt.Sprintf(tr("Сегодняшняя копия записей семьи «%s» не сохранена, повторю в течение часа: %v"), familyName(s), reason(r.backupErr)))
		}
		if r := u.running[s]; r != nil && r.monthlyErr != nil {
			families = append(families, fmt.Sprintf(tr("Ежемесячные записи семьи «%s» не добавлены, повторю в течение часа: %v"), familyName(s), reason(r.monthlyErr)))
		}
	}
	lines, problem := u.sync.lines(time.Now(), families)
	setVisible(u.worried, problem)
	setVisible(u.mirror, problem)
	setVisible(u.statusRow, len(lines) > 0)
	var segs []widget.RichTextSegment
	for _, l := range lines {
		s := caption(l)
		s.(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
		segs = append(segs, s)
	}
	setLines(u.status, segs...)
}

// reason is err without the path of the file it is about, which alone would take three lines of a phone's dock.
func reason(err error) error {
	err = plain(err)
	if e, ok := errors.AsType[*os.PathError](err); ok {
		return e.Err
	}
	if e, ok := errors.AsType[*os.LinkError](err); ok { // a rename's
		return e.Err
	}
	return err
}

// syncInfo tells on the sync page who synced when: the devices this minute, the family's devices by the
// day each last synced (90 days back, as quietDevices), and how many devices of other families are near.
func (u *ui) syncInfo() fyne.CanvasObject {
	segs := []widget.RichTextSegment{line(fmt.Sprintf(tr("Семья «%s»"), familyName(u.store)), theme.ColorNamePlaceHolder, theme.SizeNameCaptionText, true)}
	synced, last, strangers := u.sync.recent(time.Now())
	if len(synced) > 0 {
		segs = append(segs, caption(fmt.Sprintf(tr("Синхронизировано с %s в %s"), strings.Join(synced, ", "), last.Format("15:04:05"))))
	}
	ds, _ := u.store.Devices() // on error the list is short; the entries are what matters
	for _, d := range ds {
		if when := ago(d.Seen); when != "" {
			segs = append(segs, caption(d.Name+" — "+when))
		}
	}
	if len(segs) == 1 {
		segs = append(segs, caption(tr("Других устройств семьи не видно: введите на них её код")))
	}
	if strangers > 0 {
		segs = append(segs, caption(fmt.Sprintf(tr("Рядом устройства других семей: %d"), strangers)))
	}
	text := widget.NewRichText(segs...)
	text.Wrapping = fyne.TextWrapWord
	return panel(text)
}

// panel puts content on a rounded card above the window background.
func panel(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(themeColor(colorNameSurface))
	bg.CornerRadius = theme.Size(theme.SizeNameCardRadius)
	return container.NewStack(bg, container.NewPadded(content))
}

// line is one paragraph of a RichText; empty color or size mean the theme defaults.
func line(text string, color fyne.ThemeColorName, size fyne.ThemeSizeName, bold bool) widget.RichTextSegment {
	return &widget.TextSegment{Text: text, Style: widget.RichTextStyle{ColorName: color, SizeName: size, TextStyle: fyne.TextStyle{Bold: bold}}}
}

func caption(text string) widget.RichTextSegment {
	return line(text, theme.ColorNamePlaceHolder, theme.SizeNameCaptionText, false)
}

func setVisible(o fyne.CanvasObject, visible bool) {
	if visible {
		o.Show()
	} else {
		o.Hide()
	}
}

func setLines(t *widget.RichText, lines ...widget.RichTextSegment) {
	t.Segments = lines
	t.Refresh()
}

// details is the small line under an entry's category: its parts that are not empty.
func details(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

// shortDate turns "2006-01-02" into "2 янв" / "2 Jan".
func shortDate(s string) string {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%d %s", d.Day(), tr(monthShort[d.Month()-1]))
}

func describe(e ledger.Entry) string {
	sign := ""
	if e.Kind == ledger.Income {
		sign = "+"
	}
	date := shortDate(e.Date)
	if e.Confirmed() {
		date += " ✓"
	}
	s := fmt.Sprintf("%s · %s · %s%s %s", date, categoryName(e.Category), sign, num().Amount(e.Amount), e.Currency)
	if e.Author != "" {
		s += " · " + e.Author
	}
	if e.Note != "" {
		s += " · " + e.Note
	}
	return s
}
