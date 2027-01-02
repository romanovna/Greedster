package ui

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"greedster/internal/ledger"
)

// A timer is one the dock set in standStill.
type timer struct {
	at time.Time
	f  func()
}

// standStill runs f in a bubble whose clock moves only by the pass f is given, which runs the dock's timers on their time
// and, as the app does, one after another. The device is made outside: its sync server would keep the bubble from ending.
func standStill(t *testing.T, d *device, f func(pass func(time.Duration))) {
	t.Helper()
	defer func(l func(time.Duration, func())) { later = l }(later)
	var timers []timer
	later = func(d time.Duration, f func()) { timers = append(timers, timer{time.Now().Add(d), f}) }
	pass := func(d time.Duration) {
		end := time.Now().Add(d)
		for {
			slices.SortStableFunc(timers, func(a, b timer) int { return a.at.Compare(b.at) })
			if len(timers) == 0 || timers[0].at.After(end) {
				break
			}
			next := timers[0]
			timers = timers[1:]
			time.Sleep(time.Until(next.at))
			next.f()
		}
		time.Sleep(time.Until(end))
	}
	defer func() { d.t = t }()
	synctest.Test(t, func(t *testing.T) {
		d.t = t
		d.u.reload()
		f(pass)
	})
}

// wantSaid fails unless the dock says exactly these lines, in this order.
func (d *device) wantSaid(when string, want ...string) {
	d.t.Helper()
	var got []string
	for _, s := range d.u.status.Segments {
		got = append(got, s.Textual())
	}
	if !slices.Equal(got, want) || d.u.statusRow.Visible() != (len(want) > 0) {
		d.t.Errorf("%s the dock says %q, shown %t; want %q", when, got, d.u.statusRow.Visible(), want)
	}
}

// wantWho fails unless the sync page tells exactly this of who synced when, under the family's name.
func (d *device) wantWho(when string, want ...string) {
	d.t.Helper()
	d.syncPage()
	who := find(d.screen(), func(r *widget.RichText) bool {
		return strings.HasPrefix(r.String(), "Семья «") && len(r.Segments) > 1
	})
	if who == nil {
		d.t.Fatalf("%s the sync page tells nothing: %s", when, texts(d.screen()))
	}
	var got []string
	for _, s := range who.Segments[1:] {
		got = append(got, s.Textual())
	}
	if !slices.Equal(got, want) {
		d.t.Errorf("%s the sync page says %q, want %q", when, got, want)
	}
	d.tap(tr("Отмена"))
}

// lastSeen has the family's device called name last seen on that day; a higher ts replaces what was said before.
func (d *device) lastSeen(ts int64, name, day string) {
	d.t.Helper()
	cell := ledger.Cell{Entity: "device/" + name, Field: "name", Value: name, TS: ts, Device: name}
	seen := cell
	seen.Field, seen.Value = "seen", day
	if _, err := d.u.store.Merge([]ledger.Cell{cell, seen}); err != nil {
		d.t.Fatal(err)
	}
}

const (
	otherVersion = "На устройстве %s другая версия Greedster: поставьте на все устройства одинаковую"
	noPort       = "Порт 47231 недоступен, синхронизация только по адресам устройств из настроек: "
	noNets       = "Не удалось узнать сети устройства, синхронизация только по адресам устройств из настроек: "
	noDevices    = "Других устройств семьи не видно: введите на них её код"
	notSetUp     = "Синхронизация не настроена"
)

// TestStatusWords: what the dock says of each answer of a device and of the port, and which of it is a problem. The last
// answer of a device takes the place of the one before.
func TestStatusWords(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	const peer = "192.168.1.7"
	bye := func(why ledger.Moved) error { return &ledger.Farewell{Store: d.u.store, Why: why} }
	for _, a := range []struct {
		err     error
		want    string
		problem bool
	}{
		{bye(ledger.NewCode), "У устройства 192.168.1.7 другой код семьи «Без названия 3A3W»", true},
		{bye(ledger.Left), "Устройство 192.168.1.7 вышло из семьи «Без названия 3A3W»", false},
		{ledger.ErrTooBig, "Данных семьи больше, чем синхронизация передаёт за раз: нужна новая версия приложения", true},
		{bye(ledger.OldCode), "У устройства 192.168.1.7 ещё старый код семьи «Без названия 3A3W»", false},
		{ledger.ErrOtherVersion, fmt.Sprintf(otherVersion, peer), true},
		{errors.New("boom"), "Нет связи с 192.168.1.7: boom", true},
	} {
		d.u.onSync(peer, a.err)
		d.wantSaid(fmt.Sprintf("after %v", a.err), a.want)
		d.wantStatus(true, a.problem)
	}
	d.u.onSync(peer, nil)
	d.wantSaid("after a sync")
	d.wantStatus(false, false)

	d.u.onListen(&net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EACCES)})
	d.wantSaid("with the port denied", noPort+"система не даёт его открыть")
	d.u.onListen(errors.New("boom"))
	d.wantSaid("with no port", noPort+"boom")
	d.u.onListen(nil)
	d.u.onNets(errors.New("boom"))
	d.u.onNets(errors.New("bang"))
	d.wantSaid("with no networks", noNets+"bang")
}

// TestStatusOrder: everything at once, from what stops sync altogether down to what is no problem, devices by address.
func TestStatusOrder(t *testing.T) {
	test.NewTempApp(t)
	d := newDevice(t)
	d.launch() // no code yet
	if err := d.u.setLanguage("Русский"); err != nil {
		t.Fatal(err)
	}
	d.wantSaid("before the first settings", notSetUp)
	d.wantStatus(true, false)
	standStill(t, d, func(func(time.Duration)) {
		day := func(n int) string { return time.Now().AddDate(0, 0, -n).Format(time.DateOnly) }
		d.lastSeen(1, "Сын", day(12))
		d.lastSeen(1, "Мама", day(8))
		d.u.reload()
		quiet := "Давно не было синхронизации: Мама — 8 дн. назад, Сын — 12 дн. назад"
		d.wantSaid("with devices long silent", quiet, notSetUp)
		d.wantStatus(true, true)

		d.u.onNets(errors.New("boom"))
		d.u.onListen(errors.New("boom"))
		d.u.running[d.u.store].backupErr = errors.New("disk full")
		for _, n := range []int{38, 34, 32, 36} {
			d.u.onSync(fmt.Sprint("192.168.1.", n), nil)
			d.u.onSync(fmt.Sprint("192.168.1.", n-20), ledger.ErrOtherVersion)
		}
		d.u.onSync("192.168.1.19", &ledger.Farewell{Store: d.u.store, Why: ledger.Left}) // last, and no problem
		d.u.node.OnMerge()
		news := "Синхронизировано с 192.168.1.32, 192.168.1.34, 192.168.1.36, 192.168.1.38 в " + time.Now().Format("15:04:05")
		d.wantSaid("with everything wrong",
			noPort+"boom", noNets+"boom", "Сегодняшняя копия записей семьи «Новая семья» не сохранена, повторю в течение часа: disk full",
			fmt.Sprintf(otherVersion, "192.168.1.12"), fmt.Sprintf(otherVersion, "192.168.1.14"), fmt.Sprintf(otherVersion, "192.168.1.16"),
			fmt.Sprintf(otherVersion, "192.168.1.18"), "Устройство 192.168.1.19 вышло из семьи «Новая семья»", news, quiet, notSetUp)

		for _, name := range []string{"Мама", "Сын"} {
			d.lastSeen(2, name, day(0))
		}
		junk := filepath.Join(t.TempDir(), "junk.db")
		if err := os.WriteFile(junk, []byte("no database, but longer than the head of one: "+strings.Repeat("junk", 200)), 0o600); err != nil {
			t.Fatal(err)
		}
		_, d.u.running[d.u.store].backupErr = ledger.Open(junk)
		d.u.showStatus()
		d.want(d.u.status.String(), "Сегодняшняя копия записей семьи «Новая семья» не сохранена: файл повреждён. Закройте Greedster и откройте снова")
		d.u.running[d.u.store].backupErr = nil
		d.u.onNets(nil)
		d.u.onListen(nil)
		d.u.reload()
		d.wantStatus(true, true) // four devices on another version, though the last to be listed is no problem
	})
}

// TestE2EDeviceWordsAge: a device's word goes from the dock a minute after it, the news of a sync 10 s after it, each on
// time with nothing else happening.
func TestE2EDeviceWordsAge(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	const a, b = "192.168.1.7", "192.168.1.9"
	other := fmt.Sprintf(otherVersion, a)
	standStill(t, d, func(pass func(time.Duration)) {
		d.u.onSync(a, ledger.ErrOtherVersion)
		pass(time.Minute - 1)
		d.wantSaid("just under a minute later", other)
		pass(1)
		d.wantSaid("a minute later")

		// Each new word has its own minute; the end of the first one's changes nothing.
		d.u.onSync(a, ledger.ErrOtherVersion)
		pass(30 * time.Second)
		d.u.onSync(a, ledger.ErrOtherVersion)
		drawn := d.u.status.Segments[0]
		pass(30 * time.Second)
		d.wantSaid("30 s after the second word", other)
		if d.u.status.Segments[0] != drawn {
			t.Error("the dock is drawn again for a word still fresh")
		}
		pass(30 * time.Second)
		d.wantSaid("a minute after the second word")

		// News: with the devices synced within the minute, from when it came.
		d.u.node.OnMerge()
		d.wantSaid("with news and no device synced")
		pass(time.Minute)
		news := func(at time.Time, from ...string) string {
			return fmt.Sprintf("Синхронизировано с %s в %s", strings.Join(from, ", "), at.Format("15:04:05"))
		}
		d.u.onSync(a, nil)
		d.wantSaid("after a sync without news")
		pass(55 * time.Second)
		d.u.onSync(b, nil)
		d.u.node.OnMerge()
		came := time.Now()
		pass(5*time.Second - 1)
		d.u.showStatus()
		d.wantSaid("just under a minute after the first sync", news(came, a, b))
		pass(1)
		d.u.showStatus()
		d.wantSaid("a minute after the first sync", news(came, b))
		d.u.node.OnMerge() // more of it, with 10 s of its own
		pass(5 * time.Second)
		d.wantSaid("10 s after the first news", news(came.Add(5*time.Second), b))
		pass(5*time.Second - 1)
		d.wantSaid("just under 10 s after the last news", news(came.Add(5*time.Second), b))
		pass(1)
		d.wantSaid("10 s after the last news")
	})
}

// TestE2EDeviceRefusals: a bare refusal says less than what the same device said within the minute, so it does not take
// its place; the sync page counts the devices that said nothing else, and tells when the last of the others synced.
func TestE2EDeviceRefusals(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	const a, b = "192.168.1.7", "192.168.1.9"
	near := func(n int) string {
		return fmt.Sprintf("Рядом устройства других семей: %d", n)
	}
	standStill(t, d, func(pass func(time.Duration)) {
		d.wantWho("with no one around", noDevices)
		d.u.onSync(a, ledger.ErrOtherVersion)
		pass(30 * time.Second)
		d.u.onSync(a, ledger.ErrOtherFamily)
		d.wantSaid("after a refusal", fmt.Sprintf(otherVersion, a))
		d.wantWho("after a refusal", noDevices)
		pass(30 * time.Second)
		d.wantSaid("a minute after the word before the refusal")

		d.u.onSync(b, nil)
		pass(10 * time.Second)
		d.u.onSync(a, nil)
		at := time.Now()
		pass(5 * time.Second)
		d.u.onSync(b, nil)
		at = at.Add(5 * time.Second)
		both := func() string {
			return fmt.Sprintf("Синхронизировано с %s, %s в %s", a, b, at.Format("15:04:05"))
		}
		d.wantWho("after syncs with both, the second by address last", both())
		d.u.onSync(a, nil)
		pass(5 * time.Second)
		d.u.onSync(a, nil)
		at = at.Add(5 * time.Second)
		d.wantWho("after syncs with both, the first by address last", both())
		pass(time.Minute - 1)
		d.u.onSync(a, ledger.ErrOtherFamily)
		d.wantWho("refused just under a minute after a sync", fmt.Sprintf("Синхронизировано с %s в %s", a, at.Format("15:04:05")))
		pass(1)
		d.u.onSync(a, ledger.ErrOtherFamily)
		d.wantWho("refused a minute after a sync", noDevices, near(1))

		// Refusals only: each new one counts from its own time, and any other word takes its place.
		pass(30 * time.Second)
		d.u.onSync(a, ledger.ErrOtherFamily)
		d.u.onSync(b, ledger.ErrOtherFamily)
		d.wantSaid("after refusals alone")
		pass(time.Minute - 1)
		d.wantWho("just under a minute after two refusals", noDevices, near(2))
		d.u.onSync(b, ledger.ErrOtherVersion)
		d.wantSaid("after another word", fmt.Sprintf(otherVersion, b))
		pass(1)
		d.wantWho("a minute after the refusals", noDevices)
	})
}

// TestStatusFollowsFamily: the devices long silent and whether sync is set up are the family's on screen. What the devices
// around last said is about the device, so it stays, whatever family opens.
func TestStatusFollowsFamily(t *testing.T) {
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	first := d.u.store
	if err := d.u.addFamily(ledger.NewFamilyCode(), "Бабушка", "Папа"); err != nil { // before the bubble: it opens a database
		t.Fatal(err)
	}
	second := d.u.store
	d.u.open(first)
	standStill(t, d, func(func(time.Duration)) {
		d.lastSeen(1, "Мама", time.Now().AddDate(0, 0, -8).Format(time.DateOnly))
		d.u.reload()
		d.u.onListen(errors.New("boom"))
		d.u.onSync("192.168.1.7", ledger.ErrOtherVersion)
		d.u.onSync("192.168.1.9", nil)
		d.u.node.OnMerge()
		around := []string{noPort + "boom", fmt.Sprintf(otherVersion, "192.168.1.7"), "Синхронизировано с 192.168.1.9 в " + time.Now().Format("15:04:05")}
		quiet := "Давно не было синхронизации: Мама — 8 дн. назад"
		d.wantSaid("in the first family", append(slices.Clone(around), quiet)...)

		d.u.open(second)
		d.wantSaid("in the second family", around...)
		if err := first.Set("family", ""); err != nil {
			t.Fatal(err)
		}
		d.u.open(first)
		d.wantSaid("without a code", append(slices.Clone(around), quiet, notSetUp)...)
		d.u.open(second)
		d.wantSaid("back in the second family", around...)
		d.u.open(first)
		if err := d.u.changeCode(family); err != nil {
			t.Fatal(err)
		}
		d.wantSaid("with a code again", append(slices.Clone(around), quiet)...)
	})
}

// TestStatusSilentDevices: the sync page, the dock and leaving a family all count a silent device's days by the calendar,
// also on the days the clocks change, and take it for gone after the 90th.
func TestStatusSilentDevices(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	var err error
	if time.Local, err = time.LoadLocation("Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	test.NewTempApp(t)
	d := install(t, "Папа", family, "Русский")
	const alone = "других устройств у семьи не видно"
	for i, c := range []struct {
		seen, now, page, dock string
		others                bool
	}{
		{"2000-06-11", "2000-06-10 12:00:00", "сегодня", "", true}, // its clock is ahead
		{"2000-06-10", "2000-06-10 23:59:59", "сегодня", "", true},
		{"2000-06-10", "2000-06-11 00:00:00", "вчера", "", true},
		{"2000-06-10", "2000-06-12 00:00:00", "2 дн. назад", "", true},
		{"2000-06-10", "2000-06-16 23:59:59", "6 дн. назад", "", true},
		{"2000-06-10", "2000-06-17 00:00:00", "7 дн. назад", "7 дн. назад", true},
		{"2000-06-10", "2000-09-08 23:59:59", "90 дн. назад", "90 дн. назад", true},
		{"2000-06-10", "2000-09-09 00:00:00", "", "", false},
		{"2000-03-20", "2000-03-27 00:00:00", "7 дн. назад", "7 дн. назад", true}, // the day before had 23 hours
		{"2000-10-25", "2000-10-31 23:59:59", "6 дн. назад", "", true},            // one day since had 25 hours
	} {
		at, err := time.ParseInLocation(time.DateTime, c.now, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		standStill(t, d, func(pass func(time.Duration)) {
			pass(time.Until(at))
			d.lastSeen(int64(i+1), "Мама", c.seen)
			when := fmt.Sprintf("seen on %s, at %s", c.seen, c.now)
			d.wantSaid(when + ", before the entries are read again")
			d.u.reload()
			if c.dock == "" {
				d.wantSaid(when)
			} else {
				d.wantSaid(when, "Давно не было синхронизации: Мама — "+c.dock)
			}
			if c.page == "" {
				d.wantWho(when, noDevices)
			} else {
				d.wantWho(when, "Мама — "+c.page)
			}
			d.u.confirmLeave()
			if warned := strings.Contains(texts(d.screen()), alone); warned == c.others {
				d.t.Errorf("%s leaving warns that no other device is around: %t", when, warned)
			}
			d.tap(tr("Отмена"))
		})
	}
}

// TestSyncState: the rules of the dock's lines for a given time, with no window: when a word is over, what a refusal may
// not replace, what is a problem and what the typed addresses drop.
func TestSyncState(t *testing.T) {
	defer func(l string) { language = l }(language)
	language = "ru"
	const a, b = "192.168.1.7", "192.168.1.9"
	start := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
	after := func(d time.Duration) time.Time { return start.Add(d) }
	s := syncState{on: true, heard: map[string]heard{}}
	want := func(at time.Time, problem bool, lines ...string) {
		t.Helper()
		if got, bad := s.lines(at, nil); !slices.Equal(got, lines) || bad != problem {
			t.Errorf("%s: %q, a problem: %t; want %q, %t", at.Format(time.TimeOnly), got, bad, lines, problem)
		}
	}
	want(start, false)

	other, near := fmt.Sprintf(otherVersion, a), "Синхронизировано с "+b+" в 12:00:00"
	s.hear(a, ledger.ErrOtherVersion, start)
	s.hear(b, nil, start)
	s.brought = start
	want(after(freshFor-1), true, other, near)
	want(after(freshFor), true, other)
	for _, peer := range []string{a, b} { // a sync says more than a bare refusal too
		if s.hear(peer, ledger.ErrOtherFamily, after(heardFor-1)) {
			t.Errorf("a refusal took the place of what %s said within the minute", peer)
		}
	}
	want(after(heardFor-1), true, other)
	if !s.hear(b, ledger.ErrOtherFamily, after(heardFor)) {
		t.Error("a refusal a minute later is not heard")
	}
	want(after(heardFor), false)
	if synced, _, strangers := s.recent(after(heardFor)); len(synced) != 0 || strangers != 1 || len(s.heard) != 1 {
		t.Errorf("a minute later synced with %q, %d strangers, words of %d devices kept", synced, strangers, len(s.heard))
	}

	if boom := errors.New("boom"); !s.knowsNets(boom) || s.knowsNets(boom) {
		t.Error("the same trouble with the networks is news twice, or never")
	}
	s.hear(a, ledger.ErrOtherVersion, after(heardFor))
	s.forget()
	want(after(heardFor), true, noNets+"boom")
	s.knowsNets(nil)
	want(after(heardFor), false)
	if got, bad := s.lines(start, []string{"no backup"}); !slices.Equal(got, []string{"no backup"}) || !bad {
		t.Errorf("a family's trouble: %q, a problem: %t", got, bad)
	}
}
