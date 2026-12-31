package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/mobile"
	fynelang "fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// tip is the tip on page as shown, empty for none.
func (d *device) tip(page int) string {
	if !d.u.tips[page].Visible() {
		return ""
	}
	return texts(d.u.tips[page])
}

func (d *device) wantTip(page int, want string) {
	d.t.Helper()
	if got := d.tip(page); want == "" && got != "" || !strings.Contains(got, want) {
		d.t.Errorf("the tip is %q, want %q", got, want)
	}
}

func (d *device) closeTip(page int) {
	d.t.Helper()
	test.Tap(find(d.u.tips[page], func(b *widget.Button) bool { return b.Icon != nil }))
}

// freshDevice is at its first run, with the tips a new user gets.
func freshDevice(t *testing.T, name string) *device {
	t.Helper()
	d := newDevice(t)
	d.tips = true
	d.launch()
	d.set(d.item(tr("Язык")), "Русский")
	d.set(d.item(tr("Пользователь")), name)
	return d
}

// TestE2ETips: a new family is told how to begin, then to connect its other devices, then one thing at a time; what is
// closed stays closed, and what compares months waits for a second one.
func TestE2ETips(t *testing.T) {
	test.NewTempApp(t)
	d := freshDevice(t, "Папа")
	d.way("")
	d.tap(tr("Начать"))
	d.want(d.u.hint.Text, "Запишите первый расход")
	if !d.u.load.Visible() {
		t.Error("a new family is not offered to start from a statement")
	}
	d.wantTip(0, "")
	d.tap("Продукты")
	d.form(field{"Сумма", "1500"})
	d.wantTip(0, "Подключить другое устройство")
	d.tap("Показать QR-код")
	d.want(strings.Join(d.screenTexts(), " "), "На новом телефоне выберите «Войти по коду»")
	d.tap("Закрыть")
	d.wantTip(0, "") // the next one waits
	d.restart()
	d.wantTip(0, "Загрузить выписку банка")
	d.closeTip(0)
	d.u.day = d.u.day.AddDate(0, 0, -1)
	d.u.reload() // the next day
	d.wantTip(0, "Изменить или удалить запись")

	d.tap("Итоги")
	d.wantTip(1, "") // the first month has nothing to compare with
	d.pill("Категории")
	d.wantTip(1, "Нажмите на категорию")
	d.pill("По дням")
	d.wantTip(1, "") // it has its own words
	lastMonth := monthOf(time.Now()).AddDate(0, -1, 0).Format(time.DateOnly)
	d.add(field{"Дата", lastMonth}, field{"Категория", "Продукты"}, field{"Сумма", "300"})
	d.pill("Обзор")
	d.wantTip(1, "в сравнении с прошлым месяцем")
	d.closeTip(1)
	d.wantTip(1, "")
}

// TestE2ETipOfLock: a phone's last tip is about the lock, unless it is on already.
func TestE2ETipOfLock(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	phone := newPhoneOwner(t)
	d.tips = true
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	closed := func(tips string) {
		if err := d.u.home.Set("tips", tips); err != nil {
			t.Fatal(err)
		}
	}
	closed("devices statement edit")
	d.u.reload()
	d.wantTip(0, "Найти запись")
	closed("devices statement edit find")
	d.u.reload()
	d.wantTip(0, "Вход по отпечатку или PIN")
	test.Tap(find(d.u.tips[0], func(b *widget.Button) bool { return b.Text == "Настройки" }))
	d.tap("Вход по отпечатку или PIN")
	phone.answer("Вход по отпечатку или PIN", IsOwner)
	closed("devices statement edit find") // the button closed this tip for good
	d.restart()
	phone.answer("Вход в Greedster", IsOwner)
	d.wantTip(0, "")
}

// TestE2ETipLeavesNoGap: the search puts the tip away with the room it took, and it stays away until the search closes;
// a category picked leaves it be, so its tile stays under the finger.
func TestE2ETipLeavesNoGap(t *testing.T) {
	test.NewTempApp(t)
	d := freshDevice(t, "Папа")
	d.way("")
	d.tap(tr("Начать"))
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	top := func() float32 { return fyne.CurrentApp().Driver().AbsolutePositionForObject(d.u.list).Y }
	relaid := func() float32 { // the test canvas lays out only when resized
		d.w.Resize(fyne.NewSize(519, 700))
		d.w.Resize(fyne.NewSize(520, 700))
		return top()
	}
	with := relaid()
	card := d.u.tips[0].MinSize().Height
	d.tapTile("Продукты")
	d.wantTip(0, "Подключить другое устройство")
	d.tapTile("Продукты")

	d.u.openSearch()
	d.wantTip(0, "")
	d.u.showPage(1)
	d.u.showSection(sectionDays) // draws the tips anew
	d.u.showPage(0)
	d.wantTip(0, "")
	searching := relaid()
	d.u.tips[0].RemoveAll()
	if bare := relaid(); searching != bare {
		t.Errorf("the entries start at %v while searching, want %v as without a tip", searching, bare)
	}
	if card == 0 || with == 0 {
		t.Error("no tip to put away")
	}
}

// TestE2EWayIntoFamily: nobody gets a new family without choosing it, on first run or later, as it would never sync with
// the one meant. A device that came by a code hears where its entries are, after a restart too, and is not told to
// connect others.
func TestE2EWayIntoFamily(t *testing.T) {
	test.NewTempApp(t)
	papa := install(t, "Папа", family, "Русский")
	papa.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})

	mama := freshDevice(t, "Мама")
	refused := func(button, why string) {
		t.Helper()
		mama.tap(tr(button))
		mama.want(strings.Join(mama.screenTexts(), " "), tr(why))
		mama.tap(fynelang.L("OK"))
	}
	refused("Начать", "Выберите «Новая семья» или «Войти по коду»")
	mama.pill(tr("Войти по коду"))
	refused("Начать", "Введите код семьи или выберите «Новая семья»")
	if code, _ := mama.u.store.Family(); code != "" {
		t.Fatal("got a family nobody chose")
	}
	mama.way(family)
	mama.tap(tr("Начать"))
	mama.restart()
	mama.want(mama.u.hint.Text, "Записи семьи появятся сами")
	mama.add(field{"Категория", "Кафе"}, field{"Сумма", "300"})
	mama.wantTip(0, "Загрузить выписку банка")
	exchange(mama, papa)
	mama.wantRow("Продукты", "Папа")

	mama.allFamilies()
	mama.tap("Добавить семью")
	refused("Добавить", "Выберите «Новая семья» или «Войти по коду»")
	mama.pill("Войти по коду")
	refused("Добавить", "Введите код семьи или выберите «Новая семья»")
	if n := len(mama.u.home.Ledgers); n != 1 {
		t.Errorf("%d families, want the one chosen", n)
	}
	mama.way("3A3W" + family[4:]) // a wrong code is refused as well
	if add := find(mama.screen(), func(b *widget.Button) bool { return b.Text == "Добавить" }); !add.Disabled() {
		t.Error("a mistyped code can be saved")
	}
	mama.way("")
	mama.tap("Добавить")
	mama.want(mama.u.hint.Text, "Запишите первый расход")
}

// TestE2EGuideCloses: settings list what each part of the app does, a tap goes there, and Escape closes what it opened.
func TestE2EGuideCloses(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	d.add(field{"Категория", "Продукты"}, field{"Сумма", "1500"})
	d.tap("Настройки")
	d.tap("Как пользоваться")
	d.tap("Динамика")
	if d.u.page != 1 || d.u.section != sectionTrends {
		t.Errorf("on page %d, section %d, want the trends", d.u.page, d.u.section)
	}
	entries, totals, family := d.u.guide()
	for _, tip := range slices.Concat(entries, totals, family) {
		tip.open()
		d.u.parsing.Wait()
		d.key(fyne.KeyEscape)
		if top := d.w.Canvas().Overlays().Top(); top != nil {
			t.Errorf("%s: Escape left it open: %s", tip.title, texts(top))
		}
	}
}

// packagedApp is the test app with what only a packaged one has: its version, and a browser to open links in.
type packagedApp struct {
	fyne.App
	version string
	opened  []string
}

func (a *packagedApp) Metadata() fyne.AppMetadata { return fyne.AppMetadata{Version: a.version} }

func (a *packagedApp) OpenURL(u *url.URL) error {
	a.opened = append(a.opened, u.String())
	return nil
}

// gitHub answers that the latest release is 0.4.0 and what is new in it, once it is out.
type gitHub struct {
	http.RoundTripper
	out   chan struct{}
	asked int
}

func (g *gitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "github.com" {
		return g.RoundTripper.RoundTrip(r)
	}
	<-g.out
	resp := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}
	if strings.HasSuffix(r.URL.Path, "/latest") {
		g.asked++
		resp.StatusCode, resp.Header = http.StatusFound, http.Header{"Location": {strings.TrimSuffix(r.URL.Path, "latest") + "tag/v0.4.0"}}
	}
	if strings.HasSuffix(r.URL.Path, "/raw/v0.4.0/packaging/news.json") {
		resp.Body = io.NopCloser(strings.NewReader(`{"0.4.0": {"ru": ["Лимиты по категориям", "Графики"]}, "0.3.1": {"ru": ["Копии"]}}`))
	}
	return resp, nil
}

// TestNewsFile: the news that go with this version tell of it first, say as much in every language, and each fits the card
// of a new version. If it fails after a version bump, write what is new into the file.
func TestNewsFile(t *testing.T) {
	d := install(t, "Папа", family, "Русский")
	file, err := os.ReadFile("../../packaging/news.json")
	if err != nil {
		t.Fatal(err)
	}
	app, err := os.ReadFile("../../FyneApp.toml")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]map[string][]string
	if err := errors.Join(json.Unmarshal(file, &all), d.u.home.Set("news", string(file))); err != nil {
		t.Fatal(err)
	}
	for _, l := range languages {
		news := d.u.home.News("0.0.0", l.code)
		if len(news) == 0 || !strings.Contains(string(app), "\nVersion = \""+news[0].Version+"\"\n") {
			t.Errorf("packaging/news.json has no news in %s of the version in FyneApp.toml", l.name)
		}
		if len(news) != len(all) {
			t.Errorf("packaging/news.json has news in %s of %d versions, want all %d", l.name, len(news), len(all))
		}
		for _, r := range news {
			if len(r.News) != len(all[r.Version]["ru"]) || len(r.News) != len(all[r.Version][l.code]) {
				t.Errorf("%s in %s: %d news fit the card of %d, and there are %d in Russian", r.Version, l.name, len(r.News), len(all[r.Version][l.code]), len(all[r.Version]["ru"]))
			}
		}
	}
}

// TestE2ENewRelease: a new version of the app is told on the entries, a month without any too, and stays there with the
// link to its file until it is installed or closed; closed, it is still in "О программе", by the version installed and
// the link to the source and the licenses. GitHub is asked once a day, however often the app starts.
func TestE2ENewRelease(t *testing.T) {
	app := &packagedApp{App: test.NewTempApp(t), version: "0.3.1"}
	fyne.SetCurrentApp(app)
	github := &gitHub{RoundTripper: http.DefaultTransport, out: make(chan struct{})}
	defer func() { http.DefaultTransport = github.RoundTripper }()
	http.DefaultTransport = github
	d := install(t, "Папа", family, "Русский")
	d.wantTip(0, "")
	close(github.out)
	d.u.stop() // waits for the answer
	d.wantTip(0, "Вышла версия 0.4.0")
	d.want(texts(d.screen()), "Лимиты по категориям", "Скачайте новую версию")
	if s := texts(d.screen()); strings.Contains(s, "Графики") {
		t.Errorf("the card of a new version says more than the main thing: %s", s)
	}
	news := func() {
		t.Helper()
		s := texts(d.screen())
		d.want(s, "0.4.0", "Лимиты по категориям", "Графики")
		if strings.Contains(s, "Копии") {
			t.Errorf("the news tell of what this version has: %s", s)
		}
	}
	d.tap("Что нового")
	news()
	d.key(mobile.KeyBack)
	d.tips = true // a restart leaves alone what is closed by now
	d.restart()
	d.tap("Скачать")
	if want := []string{ledger.ReleaseFile("0.4.0", runtime.GOOS, runtime.GOARCH)}; !slices.Equal(app.opened, want) || !strings.Contains(want[0], "/v0.4.0") {
		t.Errorf("opened %q, want %q", app.opened, want)
	}
	d.wantTip(0, "Вышла версия 0.4.0") // the download may have failed
	d.closeTip(0)
	d.wantTip(0, "")
	d.restart()
	d.wantTip(0, "")
	row := func(title string) *menuRow {
		return find(d.u.view, func(r *menuRow) bool { return r.title == title })
	}
	d.tap("Настройки")
	d.want(texts(d.u.view), "Вышла версия 0.4.0")
	if got := row("О программе").value.Text; got != "0.3.1" {
		t.Errorf("the settings say version %q, want 0.3.1", got)
	}
	row("О программе").onTap()
	d.want(texts(d.u.view), "Версия 0.3.1", "© 2026 romanovna", "Лимиты по категориям")
	for key, value := range map[string]string{"release": "0.3.1", "news": ""} { // withdrawn while the page is open
		if err := d.u.home.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	row("Что нового").onTap()
	news()
	d.tap("Скачать")
	if want := []string{ledger.ReleaseFile("0.4.0", runtime.GOOS, runtime.GOARCH)}; !slices.Equal(app.opened[1:], want) {
		t.Errorf("the news opened %q, want %q", app.opened[1:], want)
	}
	if got := row("Вышла версия 0.4.0").value.Text; got != "Скачать" {
		t.Errorf("the row of the new version says %q of what a tap does, want Скачать", got)
	}
	app.opened = nil
	for _, title := range []string{"Вышла версия 0.4.0", "Исходный код"} {
		row(title).onTap()
	}
	if want := []string{ledger.ReleaseFile("0.4.0", runtime.GOOS, runtime.GOARCH), "https://github.com/romanovna/Greedster"}; !slices.Equal(app.opened, want) {
		t.Errorf("opened %q, want %q", app.opened, want)
	}
	row("Лицензии").onTap()
	for name, want := range map[string]string{
		"Greedster":       "GNU GENERAL PUBLIC LICENSE",
		"Nunito":          "The Nunito Project Authors",
		"Phosphor Icons":  "Copyright (c) 2023 Phosphor Icons",
		"ZXing":           "Apache License",
		"MinGW-w64":       "David M. Gay",              // the author of a part of it
		"fyne.io/fyne/v2": "The Inter Project Authors", // a font inside it
	} {
		row(name).onTap()
		d.want(texts(d.screen()), want)
		d.tap("Закрыть")
	}
	d.key(mobile.KeyBack)
	d.want(texts(d.u.view), "© 2026 romanovna")
	if err := d.u.home.Set("release", "0.5.0"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		news, says string
		more       bool
	}{
		{`{}`, "", false},
		{`{"0.5.0": {"ru": ["Графики"]}}`, "Графики", false},
		{`{"0.4.0": {"ru": ["Лимиты"]}}`, "", true}, // of the release skipped, not of the one on the card
	} {
		if err := d.u.home.Set("news", c.news); err != nil {
			t.Fatal(err)
		}
		d.u.reload()
		d.wantTip(0, "Вышла версия 0.5.0")
		s := texts(d.u.tips[0])
		if strings.Contains(s, "Графики") != (c.says != "") || strings.Contains(s, "Лимиты") || strings.Contains(s, "Что нового") != c.more {
			t.Errorf("with the news %s the card says %s; want %q in it, the button for more: %v", c.news, s, c.says, c.more)
		}
	}
	app.version = "0.5.0"
	d.restart()
	d.wantTip(0, "")
	d.tap("Настройки")
	settings := texts(d.u.view)
	row("О программе").onTap()
	if s := texts(d.u.view); !strings.Contains(s, "Версия 0.5.0") || strings.Contains(settings+s, "Вышла версия") {
		t.Errorf("the latest version tells of itself as %s, in the settings %s", s, settings)
	}

	app.version = "0.0.1" // as Fyne has it for go build
	own := install(t, "Мама", family, "Русский")
	own.u.stop()
	if err := own.u.home.Set("release", "0.4.0"); err != nil { // heard by a packaged one on the same computer
		t.Fatal(err)
	}
	own.wantTip(0, "")
	own.tap("Настройки")
	settings = texts(own.u.view)
	own.u.aboutPage()
	if s := settings + texts(own.u.view); strings.Contains(s, "ерсия") {
		t.Errorf("an app that was not packaged tells of a version: %s", s)
	}
	if github.asked != 1 {
		t.Errorf("GitHub was asked %d times, want once in a day and never by an app that was not packaged", github.asked)
	}
}
