package ledger

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// within fails the test unless c closes in 5 s.
func within(t *testing.T, what string, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s within 5 s", what)
	}
}

// takePort holds a free TCP port for Run, as a second copy of the app would, so the test never touches Port.
// The rate source is down: Run asks it for the rates of every entry it finds.
func takePort(t *testing.T) net.Listener {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows Firewall would ask the person at the screen")
	}
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	port, retry, rates := lanPort, listenRetry, ratesURL
	t.Cleanup(func() { lanPort, listenRetry, ratesURL = port, retry, rates })
	lanPort, listenRetry, ratesURL = ln.Addr().(*net.TCPAddr).Port, 10*time.Millisecond, "http://127.0.0.1:0/%s"
	return ln
}

// While another program holds the port, the device still syncs with the addresses typed in; once the port is free,
// it serves syncs without a restart.
func TestRunSyncsTypedPeersWhilePortTaken(t *testing.T) {
	taken := takePort(t)
	papa := newNode(t, testKey())
	mustSave(t, papa.Store, expense("Продукты", 100))
	peer := serve(t, papa)
	mama := newNode(t, testKey())
	lan := newLAN(mama)
	lan.Peers = func() []string { return []string{peer} }
	busy, free, synced := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var busyOnce, freeOnce, syncedOnce sync.Once
	lan.OnListen = func(err error) {
		if err != nil {
			busyOnce.Do(func() { close(busy) })
		} else {
			freeOnce.Do(func() { close(free) })
		}
	}
	lan.OnSync = func(addr string, err error) {
		if addr == "127.0.0.1" && err == nil { // the typed peer, reported by host
			syncedOnce.Do(func() { close(synced) })
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	within(t, "report of the taken port", busy)
	within(t, "sync with the typed address", synced)
	if es, err := mama.Store.Entries(); err != nil || len(es) != 1 {
		t.Fatalf("mama holds %v, %v; want papa's entry", es, err)
	}

	taken.Close()
	within(t, "listening once the port is free", free)
	grandma := newNode(t, testKey())
	mustSync(t, grandma, net.JoinHostPort("127.0.0.1", strconv.Itoa(lanPort)))
	if es, err := grandma.Store.Entries(); err != nil || len(es) != 1 {
		t.Fatalf("grandma got %v, %v from the device now listening; want papa's entry", es, err)
	}
}

// A device that cannot tell its own networks says so each time it tries, not only finds no one: a phone once did.
func TestRunReportsUnknownNetworks(t *testing.T) {
	takePort(t).Close()
	nets, pause := ipv4Nets, announceEvery
	t.Cleanup(func() { ipv4Nets, announceEvery = nets, pause })
	announceEvery = 10 * time.Millisecond
	denied := errors.New("permission denied")
	var tries atomic.Int32
	ipv4Nets = func() ([]*net.IPNet, error) {
		if tries.Add(1) > 1 {
			return nil, nil
		}
		return nil, denied
	}
	lan := newLAN(newNode(t, testKey()))
	reports := make(chan error, 100)
	lan.OnNets = func(err error) {
		select {
		case reports <- err:
		default:
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for _, want := range []error{denied, nil} {
		select {
		case got := <-reports:
			if !errors.Is(got, want) {
				t.Fatalf("reported %v, want %v", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no report, want %v", want)
		}
	}
}

// SyncNow waits for no turn, neither to announce the device nor to sync with a typed address.
func TestSyncNow(t *testing.T) {
	takePort(t).Close()
	nets, pause := ipv4Nets, announceEvery
	t.Cleanup(func() { ipv4Nets, announceEvery = nets, pause })
	announceEvery = time.Hour
	ipv4Nets = func() ([]*net.IPNet, error) { return nil, nil }
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	peer := serve(t, papa)
	lan := newLAN(mama)
	lan.Peers = func() []string { return []string{peer} }
	var announced, synced atomic.Int32
	lan.OnNets = func(error) { announced.Add(1) }
	lan.OnSync = func(string, error) { synced.Add(1) }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("no ", what)
			}
		}
	}
	until("first turn", func() bool { return announced.Load() == 1 && synced.Load() == 1 })
	time.Sleep(20 * time.Millisecond)
	if a, s := announced.Load(), synced.Load(); a != 1 || s != 1 {
		t.Fatalf("%d announcements and %d syncs unasked, want one of each an hour", a, s)
	}
	mustSave(t, mama.Store, expense("Продукты", 100))
	lan.SyncNow()
	until("announcement", func() bool { return announced.Load() == 2 })
	until("entry at the typed address", func() bool { es, err := papa.Store.Entries(); return err == nil && len(es) == 1 })
}

// An address taken off the list while a sync with it runs, as a mistyped one is, says nothing more: its answer
// comes after the user has corrected it.
func TestSyncPeersForgetsAddressTakenOff(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var off atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off.Store(true)
		cancel() // no more turns: syncPeers returns once this sync is over
		http.NotFound(w, r)
	}))
	defer srv.Close()
	lan := newLAN(newNode(t, testKey()))
	lan.Peers = func() []string {
		if off.Load() {
			return nil
		}
		return []string{srv.Listener.Addr().String()}
	}
	lan.OnSync = func(addr string, err error) { t.Errorf("%s reported after it was taken off: %v", addr, err) }
	lan.syncPeers(ctx)
	if !off.Load() {
		t.Error("the typed address was never asked")
	}
}

// Run returns soon after its context is done, though a sync it started waits on a device that never answers:
// the ledgers close only after Run returns, and a closing app must not wait out the client's 30 s.
func TestRunStopsMidSync(t *testing.T) {
	takePort(t)
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	hung, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	go func() {
		c, err := silent.Accept()
		if err != nil {
			return
		}
		close(hung)
		<-release
		c.Close()
	}()
	lan := newLAN(newNode(t, testKey()))
	lan.Peers = func() []string { return []string{silent.Addr().String()} }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()

	within(t, "sync with the silent device", hung)
	cancel()
	within(t, "return of Run", done)
}

// Whoever holds a connection to this device open holds up its exit no longer than exitGrace, which a step of a sync under
// way needs.
func TestRunStopsWithPeersConnected(t *testing.T) {
	takePort(t).Close()
	papa := newNode(t, testKey())
	lan := newLAN(papa)
	listening := make(chan struct{})
	heard := sync.OnceFunc(func() { close(listening) })
	lan.OnListen = func(err error) {
		if err == nil { // else another program took the port meanwhile, and Run tries again
			heard()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	within(t, "listening", listening)

	mama := newNode(t, testKey())
	mustSave(t, mama.Store, expense("Продукты", 100))
	cells, err := mama.Store.cellsUnder([]string{""})
	if err != nil {
		t.Fatal(err)
	}
	box, err := mama.seal(syncMsg{Sent: []string{""}, Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n", syncPath, len(box))
	connect := func(sent string) net.Conn {
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(lanPort)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if _, err := io.WriteString(c, sent); err != nil {
			t.Fatal(err)
		}
		return c
	}
	connect("")                                   // says nothing at all
	connect(head)                                 // a stranger silent after the request's head
	connect(head + string(box[:headerSize]))      // a device of the family fallen asleep, or a stranger who replays its header
	c := connect(head + string(box[:len(box)-1])) // a device of the family about to finish
	for lan.serving.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	cancel()
	time.Sleep(50 * time.Millisecond) // the exit is under way
	if _, err := c.Write(box[len(box)-1:]); err != nil {
		t.Fatal(err)
	}
	if resp, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil {
		t.Errorf("a sync under way was cut: %v", err)
	} else if resp.Body.Close(); resp.StatusCode != http.StatusOK {
		t.Errorf("a sync under way got %s", resp.Status)
	}
	<-done
	if took := time.Since(start); took > 2*exitGrace {
		t.Errorf("the exit took %v", took)
	}
	if es, err := papa.Store.Entries(); err != nil || len(es) != 1 {
		t.Errorf("papa holds %v, %v; want mama's entry", es, err)
	}
}

// A merge under way outlasts exitGrace: the ledgers close once Run returns.
func TestRunWaitsForMerge(t *testing.T) {
	takePort(t).Close()
	grace := exitGrace
	t.Cleanup(func() { exitGrace = grace })
	exitGrace = 10 * time.Millisecond
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	mustSave(t, mama.Store, expense("Продукты", 100))
	merging, release := make(chan struct{}), make(chan struct{})
	papa.OnMerge = func() { close(merging); <-release }
	lan := newLAN(papa)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	synced := make(chan struct{})
	go func() {
		defer close(synced)
		for mama.SyncWith(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(lanPort))) != nil && ctx.Err() == nil {
			time.Sleep(time.Millisecond) // not listening yet
		}
	}()
	within(t, "merge", merging)
	cancel()
	select {
	case <-done:
		t.Error("Run returned with a merge under way")
	case <-time.After(time.Second): // well over exitGrace and the pause between two looks of Shutdown
	}
	close(release)
	within(t, "return of Run", done)
	<-synced
}

// A typed address that takes the connection and never answers, as a phone does with the app in the background,
// holds up no other typed address, and gets no second sync while the first waits.
func TestRunSyncsPastSilentTypedPeer(t *testing.T) {
	takePort(t)
	was := announceEvery
	t.Cleanup(func() { announceEvery = was })
	announceEvery = 10 * time.Millisecond
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	var asked atomic.Int32
	go func() {
		for {
			c, err := silent.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			asked.Add(1)
		}
	}()
	papa, mama := newNode(t, testKey()), newNode(t, testKey())
	mustSave(t, mama.Store, expense("Продукты", 100))
	peers := []string{silent.Addr().String(), serve(t, papa)}
	lan := newLAN(mama)
	lan.Peers = func() []string { return peers }
	rounds := make(chan struct{})
	var synced atomic.Int32
	lan.OnSync = func(_ string, err error) {
		if err == nil && synced.Add(1) == 5 { // only papa ever answers
			close(rounds)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { lan.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	within(t, "five syncs with the device after the silent one", rounds)
	if es, err := papa.Store.Entries(); err != nil || len(es) != 1 {
		t.Errorf("papa holds %v, %v; want mama's entry", es, err)
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the silent device was asked %d times while the first sync waits, want 1", n)
	}
}
