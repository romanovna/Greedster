package ui

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/mobile"
	fynelang "fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// phoneOwner stands in for the phone's own question: it keeps the last one until answer.
type phoneOwner struct {
	t      *testing.T
	title  string
	reply  func(Owner)
	hidden bool // the app's picture in the list of recent apps
	shared string
}

// newPhoneOwner comes after install, which joins by a code and would be asked too.
func newPhoneOwner(t *testing.T) *phoneOwner {
	p := &phoneOwner{t: t}
	hide := HideInRecents
	t.Cleanup(func() { AskOwner, HideInRecents, Share = nil, hide, nil })
	AskOwner = func(title string, answer func(Owner)) { p.title, p.reply = title, answer }
	HideInRecents = func(hide bool) { p.hidden = hide }
	Share = func(text string) { p.shared = text }
	return p
}

// answer wants a question under title and answers it.
func (p *phoneOwner) answer(title string, o Owner) {
	p.t.Helper()
	if p.reply == nil || p.title != title {
		p.t.Fatalf("the phone asks %q (waiting: %v), want %q", p.title, p.reply != nil, title)
	}
	reply := p.reply
	p.reply = nil
	reply(o)
}

// silent fails if the phone asks anything.
func (p *phoneOwner) silent(when string) {
	p.t.Helper()
	if p.reply != nil {
		p.t.Fatalf("%s: the phone asks %q", when, p.title)
	}
}

func (d *device) text() string { return strings.Join(d.screenTexts(), " ") }

// away takes the app installed last off the screen for that long and brings it back.
func away(clock *time.Time, long time.Duration) {
	fyne.CurrentApp().Lifecycle().(interface{ OnExitedForeground() func() }).OnExitedForeground()()
	*clock = clock.Add(long)
	returnToScreen(fyne.CurrentApp())
}

// TestE2EFamilyCodeAsksOwner: on a phone the family's code comes in sight, to another app and as a QR code only for
// the phone's owner, stays in sight until the app leaves the screen, and gives way to another only for the owner. It never
// comes into the clipboard, which the app could not clear. A phone without a screen lock has nothing to ask by.
func TestE2EFamilyCodeAsksOwner(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	phone := newPhoneOwner(t)
	d.familySettings()
	share, qr := theme.NewThemedResource(drawing("share-network")), theme.NewThemedResource(drawing("qr-code"))
	clip := fyne.CurrentApp().Clipboard()
	clip.SetContent("список покупок")
	in := func() bool { return strings.Contains(d.text(), family[:9]) }

	for _, icon := range []fyne.Resource{theme.VisibilityIcon(), share, qr} {
		d.tapIcon(icon)
		if in() || phone.shared != "" || d.w.Canvas().Overlays().Top() != nil {
			t.Fatalf("%s: gives the code away before the phone answers", icon.Name())
		}
		phone.answer("Код семьи", NotOwner)
		if in() || phone.shared != "" || d.w.Canvas().Overlays().Top() != nil {
			t.Fatalf("%s: gives the code away to a stranger", icon.Name())
		}
	}
	for _, o := range []Owner{IsOwner, NoLock} {
		d.tapIcon(theme.VisibilityIcon())
		phone.answer("Код семьи", o)
		if !in() {
			t.Fatalf("owner %v: the code is not shown", o)
		}
		d.tapIcon(theme.VisibilityOffIcon()) // hiding it takes nobody's word
		phone.silent("hiding the code")
		if in() {
			t.Fatal("the code stays in sight")
		}
	}
	d.tapIcon(share)
	phone.answer("Код семьи", IsOwner)
	if phone.shared != family || clip.Content() != "список покупок" {
		t.Errorf("shared %q, the clipboard has %q", phone.shared, clip.Content())
	}
	d.tapIcon(theme.VisibilityIcon()) // stays so under the QR code
	phone.answer("Код семьи", IsOwner)
	d.tapIcon(qr)
	phone.answer("Код семьи", IsOwner)
	d.want(d.text(), "На новом телефоне выберите «Войти по коду»")
	if !phone.hidden {
		t.Error("the list of recent apps shows the QR code")
	}
	clock := time.Now()
	returnToScreen(fyne.CurrentApp()) // from the PIN, which Android 10 has off the app's screen
	if !phone.hidden {
		t.Error("back from the PIN, the list of recent apps shows the QR code")
	}
	away(&clock, time.Second)
	if d.w.Canvas().Overlays().Top() != nil || in() {
		t.Fatalf("back on the screen, the app still shows the code: %s", d.text())
	}
	if phone.hidden {
		t.Error("with the code gone, the list of recent apps still hides the app")
	}

	// A stranger's own code would bring the family's entries to the stranger, also those it does not have yet.
	was := family
	for _, entries := range []int{0, 1} {
		fresh := ledger.NewFamilyCode()
		d.familySettings()
		d.set(d.item("Код семьи"), fresh)
		for _, o := range []Owner{NotOwner, IsOwner} { // a question closed by mistake leaves the form as filled
			d.submit()
			if got, _ := d.u.store.Family(); got != was || d.w.Canvas().Overlays().Top() != nil {
				t.Fatalf("%d entries: the app takes another code before the phone answers", entries)
			}
			phone.answer("Код семьи", o)
		}
		if entries > 0 {
			d.tap("Та же семья — записи остаются")
		}
		if got, _ := d.u.store.Family(); got != fresh {
			t.Errorf("%d entries: the owner's new code is not taken: %q", entries, got)
		}
		was = fresh
		if entries == 0 {
			d.want(d.text(), fresh[len(fresh)-4:]) // settings name the family by it
			d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
		}
	}

	d.tap("Настройки")
	d.tap("Как пользоваться")
	d.tap("Подключить другое устройство")
	phone.answer("Код семьи", NotOwner)
	if top := d.w.Canvas().Overlays().Top(); top != nil {
		t.Errorf("the guide shows a stranger %s", texts(top))
	}

	// Nor can a stranger have the entries go on in a family whose code they know: added, on a first run, or left before.
	joins := func(where string) {
		t.Helper()
		for _, o := range []Owner{NotOwner, IsOwner} {
			d.pill("Войти по коду")
			phone.answer("Войти по коду", o)
			if may := strings.Contains(d.text(), "Код есть на другом устройстве семьи"); may != (o == IsOwner) {
				t.Errorf("%s: owner %v may type a code: %v", where, o, may)
			}
		}
	}
	d.allFamilies()
	d.tap("Добавить семью")
	joins("a family more")
	d.tap("Отмена")
	d.leave("Вернуться можно до")
	joins("the first run")
	d.tap("Вернуть")
	phone.answer("Вернуться в семью", NotOwner)
	if got, _ := d.u.store.Family(); got == was {
		t.Error("a stranger brought a family back")
	}
	d.tap("Вернуть")
	phone.answer("Вернуться в семью", IsOwner)
	if got, _ := d.u.store.Family(); got != was {
		t.Error("the owner's family is not back")
	}
}

// TestE2ELockAndSync: with the lock on, the app opens only for the phone's owner, at a start and after a minute away. Until then
// nothing of the family is on the screen, whatever goes on behind it, and sync does go on.
func TestE2ELockAndSync(t *testing.T) {
	test.NewTempApp(t)
	defer func(f func() time.Time) { now = f }(now)
	clock := time.Now()
	now = func() time.Time { return clock }
	const enter, title = "Вход в Greedster", "Вход по отпечатку или PIN"
	mama, papa := install(t, "Мама", family, "Русский"), install(t, "Папа", family, "Русский")
	phone := newPhoneOwner(t)
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})

	locked := func(when string) {
		t.Helper()
		if got := papa.text(); got != "Открыть" {
			t.Fatalf("%s: the lock shows %q", when, got)
		}
		if papa.w.Canvas().Overlays().Top() != nil {
			t.Fatalf("%s: something lies over the lock", when)
		}
	}

	// Off until the owner turns it on.
	papa.restart()
	away(&clock, time.Hour)
	phone.silent("the lock is off")
	papa.tap("Настройки")
	papa.want(papa.text(), "Безопасность "+title+" Выключен")
	papa.tap(title)
	phone.answer(title, NoLock)
	papa.want(papa.text(), "Сначала включите блокировку экрана в настройках телефона")
	papa.tap(fynelang.L("OK"))
	papa.tap(title)
	phone.answer(title, NotOwner)
	papa.want(papa.text(), title+" Выключен")
	papa.tap(title)
	typePIN := func(asked string) { // on Android 10: off the app's screen, and the answer comes before the app is back on it
		t.Helper()
		fyne.CurrentApp().Lifecycle().(interface{ OnExitedForeground() func() }).OnExitedForeground()()
		clock = clock.Add(lockAfter)
		phone.answer(asked, IsOwner)
		returnToScreen(fyne.CurrentApp())
		phone.silent("the PIN is typed")
	}
	typePIN(title)
	papa.want(papa.text(), title+" Включён")
	if !phone.hidden {
		t.Error("the list of recent apps shows the entries")
	}

	// A start.
	papa.restart()
	locked("started")
	phone.answer(enter, NotOwner)
	locked("closed the question")
	papa.key(fyne.KeyEscape)
	papa.key(mobile.KeyBack)
	locked("Back")
	papa.tap("Открыть")
	phone.answer(enter, IsOwner)
	papa.wantRow("Продукты", "Папа", "1 500,00 RUB")

	// A look into another app, then a longer one with a form open.
	papa.open("Продукты")
	papa.set(papa.item("Сумма"), "1700")
	phone.hidden = false // Android made the window anew
	away(&clock, lockAfter-time.Second)
	phone.silent("away for less than a minute")
	if !phone.hidden {
		t.Error("the new window shows in the list of recent apps")
	}
	away(&clock, lockAfter)
	locked("away for a minute")
	papa.key(mobile.KeyBack)

	// Behind the lock: Mama's entry arrives, one dialog closes and another opens.
	mama.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	exchange(mama, papa)
	locked("a sync")
	work := dialog.NewCustomWithoutButtons("Читаю выписку…", widget.NewLabel(""), papa.u.w)
	papa.u.showDialog(work, nil)
	locked("a dialog opened")
	work.Hide()
	locked("a dialog closed")
	papa.u.openDialog(dialog.NewInformation("Готово", "Новых: 7", papa.u.w))
	locked("another dialog opened")

	phone.answer(enter, IsOwner)
	papa.want(papa.text(), "Новых: 7")
	papa.key(mobile.KeyBack) // each Back closes one: the app still knows how
	if got := papa.value("Сумма"); got != "1700" {
		t.Errorf("the form came back with %q", got)
	}
	papa.tap("Сохранить")
	papa.wantRow("Продукты", "Папа", "1 700,00 RUB")
	papa.wantRow("Кафе", "Мама", "300,00 RUB")
	away(&clock, -time.Hour) // the clock set back is no way past the lock
	locked("the clock went back")
	phone.answer(enter, NoLock) // it took the phone's PIN to take its screen lock off
	papa.wantRow("Кафе", "Мама")

	away(&clock, lockAfter)
	typePIN(enter)
	papa.wantRow("Кафе", "Мама")

	// The setting is of this device alone, and off again takes the owner too.
	if on, err := mama.u.home.Get("lock"); on != "" || err != nil {
		t.Errorf("Mama's phone locks too: %q, %v", on, err)
	}
	papa.tap("Настройки")
	papa.tap(title)
	phone.answer(title, NotOwner)
	papa.want(papa.text(), title+" Включён")
	papa.tap(title)
	phone.answer(title, IsOwner)
	papa.want(papa.text(), title+" Выключен")
	if phone.hidden {
		t.Error("without the lock the list of recent apps hides the app")
	}
	papa.restart()
	papa.wantRow("Продукты", "Папа")
}

// TestE2ESettingsLost: with the device's settings damaged the app opens on the entries and says what it started anew. On a
// phone it asks for the owner first, as nobody knows whether it did before.
func TestE2ESettingsLost(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	// Each starts the app in the system's language: the one chosen is lost too.
	lose := func() (said, locks, enter string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d.dir, "device.db"), []byte("garbage"), 0o600); err != nil {
			t.Fatal(err)
		}
		d.restart()
		return tr("Настройки этого устройства потерялись и начаты заново: язык, тема, адреса других устройств."),
			tr("Вход по отпечатку или PIN включён на всякий случай. Выключить его можно в настройках."), tr("Вход в Greedster")
	}
	said, locks, _ := lose()
	d.want(d.text(), said, tr("Записей это не касается."))
	another := tr("Проверьте, какая семья на экране: могла открыться не та, что раньше.")
	if s := d.text(); strings.Contains(s, locks) || strings.Contains(s, another) {
		t.Errorf("a computer has no lock to speak of, and this one no other family: %s", s)
	}
	d.key(fyne.KeyEscape)
	d.wantRow("Папа", tr("Продукты"))

	if _, _, err := d.u.home.Add(ledger.NewFamilyCode()); err != nil {
		t.Fatal(err)
	}
	phone := newPhoneOwner(t)
	said, locks, enter := lose()
	if s := d.text(); strings.Contains(s, "Папа") || strings.Contains(s, said) {
		t.Errorf("open to anyone: %s", s)
	}
	d.w.Resize(fyne.NewSize(360, 640)) // a phone tells the size of the window only after the start
	phone.answer(enter, IsOwner)
	d.want(d.text(), said, locks, another)
	fits := func() {
		t.Helper()
		d.screen().Refresh() // as the next frame does: a dialog moves to the middle then
		msg := find(d.screen(), func(l *widget.Label) bool { return strings.Contains(l.Text, said) })
		if x := fyne.CurrentApp().Driver().AbsolutePositionForObject(msg).X; x < 0 || x+msg.Size().Width > 360 || msg.Size().Width < 250 {
			t.Errorf("the text is %v wide at %v, want it to fill a window of 360", msg.Size().Width, x)
		}
		d.key(mobile.KeyBack)
	}
	fits()
	// A phone without a screen lock may answer before it tells the size.
	d.w.Resize(fyne.NewSize(0, 0))
	d.u.home.SettingsLost = true
	d.u.settingsLost()
	d.w.Resize(fyne.NewSize(360, 640))
	fits()
	d.restart()
	phone.answer(enter, IsOwner)
	if s := d.text(); strings.Contains(s, said) {
		t.Errorf("said again at the next start: %s", s)
	}
}

// TestE2ELockLooks: the lock looks the same whatever the family has, and behind it the window follows the system's theme.
func TestE2ELockLooks(t *testing.T) {
	test.NewTempApp(t)
	test.ApplyTheme(t, variantTheme{v: theme.VariantLight})
	d := install(t, "Папа", family, "Русский")
	phone := newPhoneOwner(t)
	if err := d.u.home.Set("lock", "on"); err != nil {
		t.Fatal(err)
	}
	shot := func() image.Image { return d.w.Canvas().Capture() }
	d.restart()
	empty := shot()
	phone.answer("Вход в Greedster", IsOwner)
	d.add(field{"Категория", "Зарплата"}, field{"Сумма", "90000"})
	d.restart()
	if !reflect.DeepEqual(shot(), empty) {
		t.Error("the lock gives away that there are entries")
	}
	test.ApplyTheme(t, variantTheme{v: theme.VariantDark})
	phone.answer("Вход в Greedster", IsOwner)
	unlocked := shot()
	if err := d.u.home.Set("lock", ""); err != nil {
		t.Fatal(err)
	}
	d.restart()
	if !reflect.DeepEqual(shot(), unlocked) {
		t.Error("unlocked, the window looks unlike one started in this theme")
	}
}
