//go:build lan

package ledger

import (
	"context"
	"errors"
	"log"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const grannyCode = "22WB-ZPQN-ZEQP-LURS-BIVW-WYKE-WH6K-JPUV-YGHR-MMQN-KPOS-LFGR-NSGW-6GDF"

// lanDevices is the LAN of test/lan/compose.yaml: each container runs TestLAN as the device it is named after.
var lanDevices = map[string]struct {
	codes []string // the families the device is in
	peers string
}{
	"papa":     {[]string{testCode}, ""},
	"mama":     {[]string{testCode, grannyCode}, ""}, // keeps her mother's books too
	"granny":   {[]string{grannyCode}, ""},           // the grandmother's family's laptop
	"win":      {[]string{testCode}, "papa"},         // behind a Windows-style firewall: nobody reaches it, it reaches papa by name
	"neighbor": {[]string{otherCode}, ""},
	"old":      {}, // an app of greedster/2: it only announces itself, as that version did
}

// lanNotes are the entries each family must end up with, and nothing else.
var lanNotes = map[string][]string{
	testCode:   {"papa", "papa 2", "mama", "mama 2", "win", "win 2"},
	grannyCode: {"granny", "mama for granny"},
	otherCode:  {"neighbor"},
}

// TestLAN is one device on a real network, so discovery, port 47231 and the firewall are the real ones.
// Family devices add an entry, wait for everyone's, then add another: sync must keep going after the first round,
// and each round must take a few announce intervals, whoever else is on the LAN.
// Then Papa's device takes a new family code and Mama leaves Grandma's: every device still on an old key hears why
// from that device's own address, and the neighbour hears no farewell at all.
// Devices tell each other they are done through files in /done, and keep serving until all are.
func TestLAN(t *testing.T) {
	me := os.Getenv("LAN_DEVICE")
	dev, ok := lanDevices[me]
	if !ok {
		t.Fatalf("LAN_DEVICE=%q is not in lanDevices", me)
	}
	if me == "old" {
		udp, err := net.ListenUDP("udp4", &net.UDPAddr{})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		go announce(ctx, udp, []byte("greedster/2 OLDDEVICEOLDDEVICEOLDDEVICE"), nil, nil)
		for _, err := os.Stat("/done/mama"); err != nil; _, err = os.Stat("/done/mama") {
			time.Sleep(time.Second)
		}
		cancel()
		return
	}
	var heardOld atomic.Bool
	var mu sync.Mutex
	farewells := map[string]map[Moved]bool{} // by peer
	// log, not t.Logf: syncs answered after the test returns must not panic.
	lan := &LAN{OnSync: func(peer string, err error) {
		if errors.Is(err, ErrOtherVersion) {
			heardOld.Store(true)
		}
		if f := (*Farewell)(nil); errors.As(err, &f) {
			mu.Lock()
			if farewells[peer] == nil {
				farewells[peer] = map[Moved]bool{}
			}
			farewells[peer][f.Why] = true
			mu.Unlock()
		}
		if err != nil {
			log.Printf("%s: sync with %s: %v", me, peer, err)
		}
	}}
	home, err := OpenHome(t.TempDir()) // not closed: syncs answered after the test returns still read it
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range dev.codes {
		s, key, err := home.Add(code)
		if err != nil {
			t.Fatal(err)
		}
		n := &Node{Store: s}
		n.SetKey(key)
		lan.Add(n)
	}
	lan.Peers = func() []string { return strings.Fields(dev.peers) }
	s := lan.Nodes()[0].Store
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() { lan.Run(ctx); close(stopped) }()

	notes := func(s *Store) map[string]bool {
		es, err := s.Entries()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, e := range es {
			got[e.Note] = true
		}
		return got
	}
	add := func(s *Store, note string) {
		if _, err := s.Save(Entry{Kind: Expense, Date: "2026-12-01", Category: "Продукты", Amount: 10000, Currency: "RUB", Note: note, Author: me}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(what string, within time.Duration, ok func() bool) {
		start := time.Now()
		for !ok() {
			select {
			case <-stopped:
				t.Fatalf("%s: Run stopped before its context was done", me)
			default:
			}
			if time.Since(start) > within {
				t.Fatalf("%s: no %s after %s; has %v", me, what, time.Since(start).Round(time.Second), slices.Sorted(maps.Keys(notes(s))))
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Logf("%s: %s after %s", me, what, time.Since(start).Round(100*time.Millisecond))
	}
	has := func(s *Store, want ...string) func() bool {
		return func() bool {
			got := notes(s)
			for _, w := range want {
				if !got[w] {
					return false
				}
			}
			return true
		}
	}
	done := func(devices ...string) func() bool {
		return func() bool {
			for _, d := range devices {
				if _, err := os.Stat(filepath.Join("/done", d)); err != nil {
					return false
				}
			}
			return true
		}
	}

	add(s, me)
	if me == "mama" {
		add(lan.Nodes()[1].Store, "mama for granny")
	}
	round := 3 * announceEvery
	switch me {
	case "neighbor": // no one shares its code: nothing to wait for
	case "granny":
		waitFor("mama's entry", round, has(s, "mama for granny"))
	default:
		waitFor("first round", round, has(s, "papa", "mama", "win"))
		add(s, me+" 2")
		waitFor("second round", round, has(s, "papa 2", "mama 2", "win 2"))
		if me == "mama" {
			waitFor("granny's entry", round, has(lan.Nodes()[1].Store, "granny"))
		}
		if me != "win" { // its firewall drops every announcement
			waitFor("word of the old app", round, heardOld.Load)
		}
	}
	if err := os.WriteFile(filepath.Join("/done", me), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor("everyone done", 2*time.Minute, done("papa", "mama", "granny", "win", "neighbor"))
	// Rechecked once everyone is done: another family's entry would have arrived by then.
	for i, n := range lan.Nodes() {
		for note := range notes(n.Store) {
			if !slices.Contains(lanNotes[dev.codes[i]], note) {
				t.Errorf("%s: %q reached a family it is not from", me, note)
			}
		}
	}

	// heard reports whether device, by name or by address, said why it refuses.
	heard := func(device string, why Moved) func() bool {
		names, _ := net.LookupHost(device)
		names = append(names, device) // win reaches papa by name
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			return slices.ContainsFunc(names, func(n string) bool { return farewells[n][why] })
		}
	}
	switch me {
	case "papa":
		key, err := s.SetFamily(NewFamilyCode())
		if err != nil {
			t.Fatal(err)
		}
		lan.Nodes()[0].SetKey(key)
		lan.SetFormers(home.Formers())
		waitFor("mama on the old code", round, heard("mama", OldCode))
	case "mama":
		g := lan.Nodes()[1]
		if err := home.Leave(g.Store); err != nil {
			t.Fatal(err)
		}
		lan.Remove(g)
		lan.SetFormers(home.Formers())
		waitFor("papa's new code", round, heard("papa", NewCode))
	case "granny":
		waitFor("mama leaving", round, heard("mama", Left))
	case "win":
		waitFor("papa's new code", round, heard("papa", NewCode))
	}
	if err := os.WriteFile(filepath.Join("/done", me+".farewell"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor("everyone's farewells", 2*time.Minute, done("papa.farewell", "mama.farewell", "granny.farewell", "win.farewell", "neighbor.farewell"))
	mu.Lock()
	defer mu.Unlock()
	if me == "neighbor" && len(farewells) > 0 {
		t.Errorf("%s: heard farewells %v, sealed for families it is not in", me, farewells)
	}
}
