package ui

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"greedster/internal/ledger"
)

// syncState is what sync last said of this device and of those around it, and what of it is still worth a line in the
// dock. On the UI goroutine only.
type syncState struct {
	on      bool             // the family on screen has a code
	port    string           // why the LAN cannot have its port, if it cannot
	nets    string           // why the device cannot tell its own networks, if it cannot
	heard   map[string]heard // the last word from each device, by address
	brought time.Time        // when a sync last brought this device changes
	quiet   string           // the family's devices not synced for a week, if any
}

// heard is what a sync with a device said: text is the problem, empty when it synced.
type heard struct {
	text     string
	at       time.Time
	stranger bool // another family's device: a neighbour on a shared Wi-Fi, no problem of ours
	calm     bool // a line, though no problem: why a device of a family moved on from refuses
}

// freshFor is how long the dock says a sync brought changes.
const freshFor = 10 * time.Second

// heardFor is how long the last sync with a device, good or bad, tells how it is.
const heardFor = time.Minute

// over reports whether the device has said nothing for so long by at that it may be gone from the network.
func (h heard) over(at time.Time) bool { return at.Sub(h.at) >= heardFor }

// listens notes whether the LAN has its port: err says why not.
func (s *syncState) listens(err error) {
	s.port = ""
	switch {
	case ledger.PortTaken(err):
		err = errors.New(tr("его заняла другая программа, закройте её"))
	case ledger.PortDenied(err):
		err = errors.New(tr("система не даёт его открыть"))
	}
	if err != nil {
		s.port = fmt.Sprintf(tr("Порт %d недоступен, синхронизация только по адресам устройств из настроек: %v"), ledger.Port, err)
	}
}

// knowsNets notes whether the device can tell its networks, err says why not, and reports whether that changed.
func (s *syncState) knowsNets(err error) (changed bool) {
	was := s.nets
	s.nets = ""
	if err != nil {
		s.nets = fmt.Sprintf(tr("Не удалось узнать сети устройства, синхронизация только по адресам устройств из настроек: %v"), err)
	}
	return s.nets != was
}

// hear notes how a sync with peer ended at at, and reports whether that took the place of its last word.
func (s *syncState) hear(peer string, err error, at time.Time) bool {
	h := heard{at: at}
	var f *ledger.Farewell
	switch {
	case errors.As(err, &f) && f.Why == ledger.NewCode:
		h.text = fmt.Sprintf(tr("У устройства %s другой код семьи «%s»"), peer, familyName(f.Store))
	case f != nil && f.Why == ledger.Left:
		h.text, h.calm = fmt.Sprintf(tr("Устройство %s вышло из семьи «%s»"), peer, familyName(f.Store)), true
	case f != nil:
		h.text, h.calm = fmt.Sprintf(tr("У устройства %s ещё старый код семьи «%s»"), peer, familyName(f.Store)), true
	case errors.Is(err, ledger.ErrOtherFamily):
		h.stranger = true
	case errors.Is(err, ledger.ErrOtherVersion):
		h.text = fmt.Sprintf(tr("На устройстве %s другая версия Greedster: поставьте на все устройства одинаковую"), peer)
	case errors.Is(err, ledger.ErrTooBig):
		h.text = tr("Данных семьи больше, чем синхронизация передаёт за раз: нужна новая версия приложения")
	case err != nil:
		h.text = notSynced(peer, err)
	}
	// Each side of a sync hears its own: a bare refusal one way says less than a farewell or another family's
	// sync the other way, so it waits out their minute.
	if last := s.heard[peer]; h.stranger && !last.stranger && !last.over(at) {
		return false
	}
	s.heard[peer] = h
	return true
}

// forget drops what devices said once the typed addresses change: one taken off never answers again; the devices still
// there do, within seconds.
func (s *syncState) forget() { clear(s.heard) }

// recent forgets the devices whose word is over, and returns the devices synced within the minute, the last time one
// did, and how many devices of other families were heard.
func (s *syncState) recent(at time.Time) (synced []string, last time.Time, strangers int) {
	for _, peer := range slices.Sorted(maps.Keys(s.heard)) {
		switch h := s.heard[peer]; {
		case h.over(at):
			delete(s.heard, peer)
		case h.stranger:
			strangers++
		case h.text == "":
			synced = append(synced, peer)
			if h.at.After(last) {
				last = h.at
			}
		}
	}
	return synced, last, strangers
}

// lines is what the dock says at at, and whether any of it is a problem: what holds up sync itself; families, what went
// wrong with those of the device; sync problems, one line per device, so a success with one never hides a problem with
// another; a sync that brought changes, for freshFor; the family's devices not heard from for long. Looking for devices,
// a steady sync and devices of other families go unsaid: the settings tell who synced when (syncInfo).
func (s *syncState) lines(at time.Time, families []string) (lines []string, problem bool) {
	lines = append([]string{s.port, s.nets}, families...)
	problem = s.port+s.nets+s.quiet != "" || len(families) > 0
	synced, _, _ := s.recent(at)
	for _, peer := range slices.Sorted(maps.Keys(s.heard)) {
		h := s.heard[peer]
		lines = append(lines, h.text)
		problem = problem || h.text != "" && !h.calm
	}
	if len(synced) > 0 && at.Sub(s.brought) < freshFor {
		// When the news came: a sync that brings nothing must not move the time, or it reads as more news.
		lines = append(lines, fmt.Sprintf(tr("Синхронизировано с %s в %s"), strings.Join(synced, ", "), s.brought.Format("15:04:05")))
	}
	lines = append(lines, s.quiet)
	if !s.on {
		lines = append(lines, tr("Синхронизация не настроена"))
	}
	return slices.DeleteFunc(lines, func(l string) bool { return l == "" }), problem
}

// silent says how many days of the calendar ago a device was seen, on a "2006-01-02"; here is false past 90, when it is
// taken as gone.
func silent(seen string) (days int, here bool) {
	day, err := time.Parse(time.DateOnly, seen)
	today, _ := time.Parse(time.DateOnly, time.Now().Format(time.DateOnly))
	days = int(today.Sub(day).Hours() / 24)
	return days, err == nil && days <= 90
}

// ago says when a device was seen, on a "2006-01-02"; empty for one gone.
func ago(seen string) string {
	switch days, here := silent(seen); {
	case !here:
		return ""
	case days <= 0:
		return tr("сегодня")
	case days == 1:
		return tr("вчера")
	default:
		return fmt.Sprintf(tr("%d дн. назад"), days)
	}
}

// quietDevices names the family's devices not synced for a week or more, but for those gone.
// No way to forget one sooner: a setting for so rare a case costs every family more than the line does.
func quietDevices(s *ledger.Store) string {
	ds, _ := s.Devices() // the status only informs; the entries are what matters
	var names []string
	for _, d := range ds {
		if days, here := silent(d.Seen); here && days >= ledger.QuietDays {
			names = append(names, d.Name+" — "+ago(d.Seen))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(tr("Давно не было синхронизации: %s"), strings.Join(names, ", "))
}

// othersSeen says whether another device of s's family is not gone yet.
func othersSeen(s *ledger.Store) bool {
	ds, _ := s.Devices() // on error it warns: better a needless warning than a family's entries gone unwarned
	return slices.ContainsFunc(ds, func(d ledger.Device) bool { _, here := silent(d.Seen); return here })
}
