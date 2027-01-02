package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// A runningLedger is a family's ledger at work on this device: a device may be in several (its own, grandma's), each synced
// only with that family's devices. One is on screen; the others sync and keep their backups all the same.
type runningLedger struct {
	node *ledger.Node
	ctx  context.Context    // its background work runs until it is done
	stop context.CancelFunc // ends that work
	// Why the last try at today's backup and at its monthly entries failed, nil once one works; the dock says so.
	backupErr, monthlyErr error
}

// upkeep files what s has left in "Прочее", then takes its daily backup and its monthly entries until ctx is done, at once
// when nudged, and returns once both have stopped; it tells backup and monthly how each try at them went. Tests swap it
// so neither runs behind their back.
var upkeep = func(ctx context.Context, s *ledger.Store, now *ledger.Nudge, changed func(), backup, monthly func(error)) {
	n, err := fileLeft(s)
	if err != nil {
		fyne.LogError("Cannot file the entries left in Прочее", err) // they stay there until the next start
	}
	if n > 0 {
		changed()
	}
	var wg sync.WaitGroup
	wg.Go(func() { s.KeepBackups(ctx, now, backup) })
	s.KeepRepeating(ctx, now, changed, monthly)
	wg.Wait()
}

// watchDay is ledger.WatchDay, which the days of the families left are counted by. Tests swap it so none run out behind
// their back.
var watchDay = ledger.WatchDay

// start runs s's family: its node on the LAN, syncing once s has a code, and its upkeep.
func (u *ui) start(s *ledger.Store) error {
	ctx, stop := context.WithCancel(u.ctx)
	changed := func() {
		fyne.Do(func() {
			u.lan.SetFormers(u.home.Formers()) // a shut-out synced in silences the old code here too
			if u.store == s {
				u.reload()
			}
		})
	}
	n := &ledger.Node{Store: s, OnChange: changed, OnMerge: func() {
		fyne.Do(func() {
			u.sync.brought = time.Now()
			u.showStatus()
			later(freshFor, u.showStatus) // the line goes once it is no news
		})
	}}
	r := &runningLedger{node: n, ctx: ctx, stop: stop}
	u.running[s] = r
	u.lan.Add(n)
	note := func(last *error) func(error) {
		return func(err error) { fyne.Do(func() { *last = err; u.showStatus() }) }
	}
	u.bg.Go(func() { upkeep(ctx, s, &u.overdue, changed, note(&r.backupErr), note(&r.monthlyErr)) })
	key, err := s.Key()
	if key != nil {
		n.SetKey(key)
		u.startSync()
	}
	if err != nil && len(u.home.Ledgers) > 1 {
		return fmt.Errorf(tr("Семья «%s»: %w"), familyName(s), plain(err))
	}
	return err
}

// sweep runs the home's ledgers and stops the rest: at the start, and after Add or Leave changed which ledgers the device is in.
func (u *ui) sweep() error {
	for s, r := range u.running {
		if !slices.Contains(u.home.Ledgers, s) {
			r.stop()
			u.lan.Remove(r.node)
			delete(u.running, s)
		}
	}
	var errs []error
	for _, s := range u.home.Ledgers {
		if _, ok := u.running[s]; !ok {
			errs = append(errs, u.start(s))
		}
	}
	u.lan.SetFormers(u.home.Formers()) // a family left is a former one now, one come back to is not
	return errors.Join(errs...)
}

// pick puts s's family on screen for reload to show.
func (u *ui) pick(s *ledger.Store) {
	u.store, u.node = s, u.running[s].node
	key, _ := s.Key() // an error showed when the family started
	u.sync.on = key != nil
	if key != nil { // its code may open only now, see ledger.ErrCodeLost
		u.node.SetKey(key)
		u.startSync()
	}
}

// open shows s's family, now and at the next start. Opened from settings, which named the one before, it shows its entries.
func (u *ui) open(s *ledger.Store) {
	u.pick(s)
	_ = u.home.SetOpened(s) // a convenience: otherwise the next start opens the first family
	if u.page == 2 {
		u.showPage(0)
	}
	u.reload()
}

// setUp opens the first-run settings while the family on screen has no name or code yet. Only over the family a start
// would open: nothing closes them, and beside a family with a code one without gets its own in its settings. So does one
// whose code is lost: its entries are here to see, and the error at the start sent the person there.
func (u *ui) setUp() {
	if u.store != u.home.Opened() {
		return
	}
	key, err := u.store.Key() // an error showed when the family started
	if errors.Is(err, ledger.ErrCodeLost) {
		return
	}
	if name, _ := u.store.Get("name"); key == nil || name == "" {
		u.settings(true)
	}
}

// addFamily puts the device in the family of code and opens it: back whole if it left within ledger.LeaveDays.
// title, if any, names the family for every device in it; name signs this device's entries there.
func (u *ui) addFamily(code, title, name string) error {
	if _, err := ledger.CleanFamilyCode(code); err != nil { // Enter can submit past a form's check
		return errors.New(tr("код неполный или с опечаткой"))
	}
	s, key, err := u.home.Add(code)
	if errors.Is(err, ledger.ErrAlreadyIn) {
		return errors.New(tr("Эта семья уже есть на устройстве"))
	}
	// Add may have dropped a blank ledger, or made one and failed after: not running, it would crash the app once opened.
	if err = cmp.Or(err, u.sweep()); err != nil {
		return err
	}
	u.running[s].node.SetKey(key)
	u.startSync()
	return u.sign(s, title, name)
}

// sign has name sign this device's entries in s's family, names the family title, if any, and opens it.
func (u *ui) sign(s *ledger.Store, title, name string) error {
	err := s.Set("name", name)
	if title != "" {
		err = errors.Join(err, s.SetTitle(title))
	}
	u.open(s)
	return err
}

// otherFamily is the device's other family with that code, a lost one included, if any.
func (u *ui) otherFamily(code string) *ledger.Store {
	for _, s := range u.home.Ledgers {
		if has, _ := s.HasCode(code); has && s != u.store {
			return s
		}
	}
	return nil
}

// leftFamily is the family of that code left lately, if any. Its code in another ledger would keep it from coming back.
func (u *ui) leftFamily(code string) (*ledger.Store, error) {
	for _, l := range u.home.Left() {
		if has, err := l.Store.HasCode(code); has || err != nil {
			return l.Store, err
		}
	}
	return nil, nil
}

// openBeside opens the family of code beside the one on screen: left, if given, under the name it signs with, or one that
// signs as this one does.
func (u *ui) openBeside(code string, left *ledger.Store) error {
	me, _ := u.store.Get("name")
	if left != nil {
		name, _ := left.Get("name")
		me = cmp.Or(name, me)
	}
	return u.addFamily(code, "", me)
}

// leave takes the device out of s's family and opens another, or the first-run settings when none is left.
func (u *ui) leave(s *ledger.Store) {
	if err := u.home.Leave(s); err != nil {
		u.showError(err)
		return
	}
	err := u.sweep()
	u.open(u.home.Opened())
	if err != nil {
		u.showError(err)
		return
	}
	u.setUp()
}

// leftRows are the families left within ledger.LeaveDays, each with the day its entries go: a button brings one back,
// another forgets it now. hide closes what they sit on before coming back; refresh shows them again after a forget.
func (u *ui) leftRows(hide, refresh func()) []fyne.CanvasObject {
	var rows []fyne.CanvasObject
	for _, l := range u.home.Left() {
		when := fmt.Sprintf(tr("Вы вышли · хранится до %s"), shortDate(l.Gone))
		text := widget.NewRichText(line(familyName(l.Store), "", "", true), caption(when))
		text.Truncation = fyne.TextTruncateEllipsis // the buttons keep their place on a phone
		back := widget.NewButton(tr("Вернуть"), func() {
			u.asOwner(tr("Вернуться в семью"), func() { // whoever knows its code gets what is entered there
				hide()
				u.comeBack(l.Store)
			})
		})
		forget := widget.NewButtonWithIcon("", theme.NewColoredResource(theme.DeleteIcon(), theme.ColorNameError), func() { u.confirmForget(l, refresh) })
		forget.Importance = widget.LowImportance
		rows = append(rows, container.NewBorder(nil, nil, widget.NewIcon(hamsterIcon(moodSleep)), container.NewHBox(back, forget), text))
	}
	return rows
}

// A lastBackup is what a damaged family can come back from.
type lastBackup struct {
	ledger.Backup
	title string // the family's name in it
}

// readLost finds the backup each damaged family can come back from, off the UI goroutine as it reads them through, and
// then offers it.
func (u *ui) readLost() {
	failed := slices.Clone(u.home.Failed)
	if len(failed) == 0 {
		return
	}
	unnamed := tr("Без названия")
	u.parsing.Go(func() {
		lost := map[*ledger.FailedLedger]lastBackup{}
		for _, f := range failed {
			if b, title, ok := f.LastBackup(u.ctx); ok {
				lost[f] = lastBackup{b, cmp.Or(title, unnamed)}
			}
		}
		fyne.Do(func() {
			if u.ctx.Err() != nil {
				return // the window is closing
			}
			u.lost = lost
			u.lostRows()
			if u.store != nil {
				u.showStatus()
			}
		})
	})
}

// lostRows fills lostBox, on the page of all families or in the window with none to open, with the damaged families that
// have a backup: a button brings one back.
func (u *ui) lostRows() {
	u.lostBox.Objects = nil
	for _, f := range u.home.Failed {
		c, ok := u.lost[f]
		if !ok {
			continue
		}
		text := widget.NewRichText(line(c.title, "", "", true), caption(tr("Файл повреждён")), caption(fmt.Sprintf(tr("копия от %s"), dayYear(c.Taken))))
		text.Truncation = fyne.TextTruncateEllipsis
		back := widget.NewButton(tr("Вернуть"), func() { u.confirmBack(f, c) })
		u.lostBox.Add(container.NewBorder(nil, nil, widget.NewIcon(hamsterIcon(moodWorried)), container.NewCenter(back), text))
	}
	u.lostBox.Refresh()
}

// confirmBack asks before the damaged family f comes back from its backup c, and opens it then.
func (u *ui) confirmBack(f *ledger.FailedLedger, c lastBackup) {
	msg := widget.NewLabel(fmt.Sprintf(tr("Записи семьи «%s» вернутся из копии от %s вместе с теми, что ещё читаются в повреждённом файле. Остальные придут с других устройств семьи."), c.title, dayYear(c.Taken)))
	msg.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(tr("Вернуть семью?"), tr("Вернуть"), tr("Отмена"), msg, func(ok bool) {
		if !ok {
			return
		}
		u.behindProgress(tr("Возвращаю семью…"), func() func() {
			err := f.Ready(c.Path)
			return func() {
				var s *ledger.Store
				if err == nil {
					s, err = u.home.BringBack(f)
				}
				if err != nil {
					u.readLost() // the backup may be gone since: another takes its place
					u.showError(err)
					return
				}
				if u.store == nil { // no family was open
					u.begin()
				} else {
					err = u.sweep()
					u.open(s)
				}
				if err != nil {
					u.showError(err)
					return
				}
				u.setUp()
			}
		})
	}, u.w)
	u.showFitted(d)
}

// forget deletes s, a family left, from the device now.
func (u *ui) forget(s *ledger.Store) error {
	err := u.home.Forget(s)
	u.lan.SetFormers(u.home.Formers()) // its farewell goes with it
	return err
}

// confirmForget asks before the device forgets l now: no button brings it back after, only the family's other devices.
func (u *ui) confirmForget(l ledger.LeftLedger, done func()) {
	text := tr("На других устройствах семьи записи останутся.")
	if !othersSeen(l.Store) {
		text = tr("Записи пропадут навсегда: других устройств у семьи не видно.")
	}
	msg := widget.NewLabel(text)
	msg.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(fmt.Sprintf(tr("Удалить семью «%s» с устройства?"), familyName(l.Store)), tr("Удалить"), tr("Отмена"), msg, func(ok bool) {
		if !ok {
			return
		}
		if err := u.forget(l.Store); err != nil {
			u.showError(err)
		}
		done()
	}, u.w)
	d.SetConfirmImportance(widget.DangerImportance)
	u.showFitted(d)
}

// familyList shows every family of the device on the settings page, the one on screen marked: a tap opens one, or
// brings back one damaged or left lately; and it adds one.
func (u *ui) familyList() {
	box := container.NewVBox()
	for _, s := range u.home.Ledgers {
		b := widget.NewButtonWithIcon(familyName(s), hamsterIcon(familyMood(s)), func() { u.open(s) })
		b.Alignment, b.Importance = widget.ButtonAlignLeading, widget.LowImportance
		if s == u.store {
			b.Importance = widget.MediumImportance
		}
		box.Add(b)
	}
	u.lostRows()
	box.Add(u.lostBox)
	if rows := u.leftRows(func() {}, u.familyList); len(rows) > 0 {
		box.Add(widget.NewSeparator())
		box.Objects = append(box.Objects, rows...)
	}
	add := widget.NewButtonWithIcon(tr("Добавить семью"), theme.ContentAddIcon(), u.newFamily)
	add.Alignment, add.Importance = widget.ButtonAlignLeading, widget.LowImportance
	box.Add(widget.NewSeparator())
	box.Add(add)
	u.subPage(tr("Все семьи"), panel(box))
}

// comeBack puts the device back in s's family, left lately: whole, under the name it signed with, whether or not it has a code.
func (u *ui) comeBack(s *ledger.Store) {
	err := u.home.ComeBack(s)
	if err == nil {
		err = u.sweep() // before open: it runs s
		u.open(s)
	}
	if err != nil {
		d := dialog.NewError(plain(err), u.w)
		d.SetOnClosed(u.setUp) // the first-run settings again while the device is in no family
		u.openDialog(d)
		return
	}
	u.setUp()
}

// familyName is the name the family gave itself, or the end of its code until it does.
func familyName(s *ledger.Store) string {
	if t, _ := s.Title(); t != "" {
		return t
	}
	if end, _ := s.CodeEnd(); end != "" {
		return tr("Без названия") + " " + end
	}
	return tr("Новая семья")
}

// familyMood is the hamster of s's running month as it stands, without the header's forecast.
func familyMood(s *ledger.Store) mood {
	months, err := s.Months(now().Format("2006"))
	if err != nil {
		return moodSleep
	}
	income, expense := moodSums(months[now().Format("2006-01")], ledger.Totals{}, ledger.Totals{})
	if income == 0 && expense == 0 {
		return moodSleep
	}
	goal, _ := s.Goal(now().Format("2006-01")) // on error the default
	return monthMood(income, expense, goal)
}

// chipText is how wide the family's name may be beside the month: a phone has no room for more.
const chipText = 76

// showChip names the family on screen beside the month, once there are families to switch between.
func (u *ui) showChip() {
	name := strings.TrimPrefix(familyName(u.store), tr("Без названия")+" ") // the end of its code alone tells it from others
	u.chip.SetText(shorten(name, chipText, buttonText))
	setVisible(u.chip, len(u.home.Ledgers) > 1)
}

// familyMenu lists the device's families, each with its hamster, to switch to, and adds one.
func (u *ui) familyMenu() {
	var items []*fyne.MenuItem
	for _, s := range u.home.Ledgers {
		it := fyne.NewMenuItem(familyName(s), func() { u.open(s) })
		it.Icon = hamsterIcon(familyMood(s))
		it.Checked = s == u.store
		items = append(items, it)
	}
	add := fyne.NewMenuItem(tr("Добавить семью"), u.newFamily)
	add.Icon = theme.ContentAddIcon()
	pop := widget.NewPopUpMenu(fyne.NewMenu("", append(items, fyne.NewMenuItemSeparator(), add)...), u.w.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, u.chip.Size().Height), u.chip)
}

// The ways into a family: a new one, or one that is on another device already.
const (
	wayUnset = iota - 1
	wayNew
	wayCode
)

// familyWay is the choice of the way into a family, on way. None is chosen for the person: a new family made by someone
// who meant to join would never sync with the one meant. has: the ledger has entries already, which a new family keeps.
// Only the phone's owner joins by a code: a stranger could carry the entries by CSV into a family of their own, and go on
// getting those entered there. The code of a new family no stranger gets to see.
func (u *ui) familyWay(way int, has bool, pick func(way int)) *widget.FormItem {
	row, names := newPills([]string{tr("Новая семья"), tr("Войти по коду")}, func(w int) {
		switch w {
		case way:
		case wayCode:
			u.asOwner(tr("Войти по коду"), func() { pick(w) })
		default:
			pick(w)
		}
	})
	about := tr("Если семья уже пользуется Greedster на другом устройстве, войдите по коду")
	switch {
	case way == wayCode:
		about = tr("Код есть на другом устройстве семьи: откройте там «Настройки» и нажмите на название семьи")
	case way == wayNew && has:
		about = tr("Записи останутся, но код семьи будет новым")
	case way == wayNew:
		about = tr("Записи хранятся только на ваших устройствах. Другие устройства подключите потом, по коду семьи")
	}
	if way != wayUnset {
		names[way].setActive(true)
	}
	why := widget.NewRichText(caption(about)) // a form's own hint never wraps
	why.Wrapping = fyne.TextWrapWord
	return widget.NewFormItem(tr("Семья"), container.NewVBox(row, why))
}

// codeFor is the code to save with the way chosen: the one typed, or none for a new family to make its own.
func codeFor(way int, typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	switch {
	case way == wayUnset:
		return "", errors.New(tr("Выберите «Новая семья» или «Войти по коду»"))
	case way == wayNew:
		return "", nil // whatever was typed before the choice changed
	case typed == "":
		return "", errors.New(tr("Введите код семьи или выберите «Новая семья»"))
	}
	return typed, nil
}

// cameByCode remembers that the family on screen was on another device first: an empty month then says where its entries
// are, and no tip tells to connect one. A write that fails costs no more than those words.
func (u *ui) cameByCode() {
	_ = u.store.Set("joined", "1")
	u.reload()
}

// newFamily adds a family: an existing one by its code, or a new one to give its code out.
func (u *ui) newFamily() {
	code := u.codeEntry("")
	title := newEntry()
	title.SetPlaceHolder(tr("Ивановы, Бабушка…"))
	cur, _ := u.store.Get("name") // most sign the same in every family
	name := nameEntry(cur)
	codeItem := widget.NewFormItem(tr("Код семьи"), code)
	titleItem := widget.NewFormItem(tr("Название семьи"), title)
	titleItem.HintText = tr("Видно на всех устройствах семьи")
	nameItem := widget.NewFormItem(tr("Пользователь"), name)
	nameItem.HintText = tr("Этим именем подписываются новые записи")
	fresh, was := ledger.NewFamilyCode(), u.store // one code for every try: a second one would add a second family
	way := wayUnset
	save := func() error {
		typed, err := codeFor(way, code.Text)
		if err != nil {
			return err
		}
		c, _ := ledger.CleanFamilyCode(cmp.Or(typed, fresh)) // addFamily tells of a bad one
		called, me := strings.TrimSpace(title.Text), strings.TrimSpace(name.Text)
		if in, _ := u.store.Family(); u.store != was && in == c { // a try before this one added it, but failed to name it
			err = u.sign(u.store, called, me)
		} else {
			err = u.addFamily(c, called, me)
		}
		if err == nil && way == wayCode {
			u.cameByCode()
		}
		return err
	}
	var ask func()
	ask = func() {
		var d dialog.Dialog
		items := []*widget.FormItem{u.familyWay(way, false, func(w int) {
			way = w
			d.Hide()
			ask() // anew: a form cannot hide a field
		})}
		if way == wayCode {
			items = append(items, codeItem)
		}
		d = u.showForm(tr("Добавить семью"), tr("Добавить"), tr("Отмена"), nil, append(items, titleItem, nameItem), save)
	}
	ask()
}

// confirmLeave asks before the device leaves the family on screen: when its entries go, and how to have them back.
func (u *ui) confirmLeave() {
	s := u.store
	gone := shortDate(now().AddDate(0, 0, ledger.LeaveDays).Format(time.DateOnly))
	text := tr("На других устройствах семьи записи останутся. До %s можно вернуться без кода.")
	if !othersSeen(u.store) {
		text = tr("Вернуться можно до %s. Потом записи пропадут навсегда: других устройств у семьи не видно.")
	}
	msg := widget.NewLabel(fmt.Sprintf(text, gone))
	msg.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(fmt.Sprintf(tr("Выйти из семьи «%s»?"), familyName(s)), tr("Выйти"), tr("Отмена"), msg, func(ok bool) {
		if ok {
			u.leave(s)
		}
	}, u.w)
	u.showFitted(d)
}
