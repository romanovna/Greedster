package ledger

import (
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Port       = 47231 // TCP for sync, UDP for discovery
	magic      = "greedster/4"
	syncPath   = "/v4/sync"
	ratesEvery = 10 * time.Minute
	maxBody    = 64 << 20
	// maxSyncs bounds syncs in each direction, but for those this device starts with typed addresses; a family has a handful of devices.
	maxSyncs = 8
)

var (
	ErrOtherFamily = errors.New("peer belongs to another family")
	// ErrOtherVersion: the peer speaks another version of the sync protocol, so the two cannot sync until both run one app version.
	ErrOtherVersion = errors.New("peer runs another version of the app")
	// ErrTooBig: the cells of one sync step outgrew maxBody, as a first sync of a huge family could; it fails until the tree goes deeper.
	ErrTooBig = errors.New("the family's data is more than one sync carries")
	// ErrPeerFailed: the peer answered a sync step with an unexpected status.
	ErrPeerFailed = errors.New("peer failed")
	errNoKey      = errors.New("family code is not set")
)

// Farewell is why a device refuses a family both were in within QuietDays: one of them moved on. The device that
// moved says so in its refusal, sealed with the family's key, so no address has to be trusted for it.
type Farewell struct {
	Store *Store // the family's ledger on this device
	Why   Moved
}

// Moved is what one device of a family did that the other hears in a Farewell.
type Moved int

const (
	NewCode Moved = iota // the peer took a new code for the family: this device needs it to sync on
	Left                 // the peer left the family
	OldCode              // the peer is still on the code this device left behind for a new one
)

func (f *Farewell) Error() string {
	return [...]string{"peer took a new family code", "peer left the family", "peer has the old family code"}[f.Why]
}

// Unwrap: a farewell is a refusal all the same.
func (f *Farewell) Unwrap() error { return ErrOtherFamily }

// farewellContext seals a farewell, so it never opens as a sync step, nor a step as it. Its words, "code" and "left",
// are one length: the size of a refusal tells an onlooker nothing.
const farewellContext = "lan farewell"

// webClient asks the internet: the rate source and the page of the app's releases.
var webClient = &http.Client{Timeout: 30 * time.Second}

// lanPort is where Run serves syncs and hears and sends announcements: Port, but in tests, so go test never takes
// the family's port nor announces itself to the family's devices.
var lanPort = Port

// announceEvery is how often a device announces itself and syncs with the addresses typed in. Var so tests need not wait.
var announceEvery = 10 * time.Second

// exitGrace is how long serve, once told to stop, waits for a peer to send the rest of a sync step and take the answer. Var
// so tests need not wait.
var exitGrace = 2 * time.Second

// listenRetry is how long Run waits before it tries for its port again. Var so tests need not wait.
var listenRetry = 10 * time.Second

// lanClient talks only to family devices: no proxy and no redirects, so a stranger answering a sync
// cannot point it at localhost or a VPN, and an unreachable device costs 5 s, not 30.
var lanClient = &http.Client{
	Timeout:       30 * time.Second,
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Node syncs one family's ledger with peers and fetches its exchange rates; a LAN carries the syncs of every Node on a device.
type Node struct {
	Store *Store
	// OnChange fires when background work changed data. It runs on background goroutines.
	OnChange func()
	// OnMerge fires, before OnChange, when a sync brought this device changes. It runs on background goroutines.
	OnMerge func()
	key     atomic.Pointer[[]byte]
	// One rates pass at a time: a call during a pass asks for one more after it.
	ratesWanted, ratesRunning atomic.Bool
}

// LAN syncs every family on this device over the local network: one port and one announcement for all of them.
// Each sync carries one family's cells sealed with its key, so a peer takes only the families it is in.
type LAN struct {
	// OnSync reports each sync with a peer, all its families together. It runs on background goroutines.
	OnSync func(peer string, err error)
	// OnListen reports why Run cannot take its port, each time it tries, and nil once it has it.
	// It runs on background goroutines.
	OnListen func(err error)
	// OnNets reports why the device cannot tell its own networks, without which it neither announces itself nor
	// answers announcements, and nil when it can. It runs on background goroutines, about every announceEvery.
	OnNets  func(err error)
	Peers   func() []string // addresses typed in by hand, if any
	nodes   atomic.Pointer[[]*Node]
	formers atomic.Pointer[[]Former]
	// mu orders Add and Remove; readers take the slice as it is and never see it change.
	mu      sync.Mutex
	serving atomic.Int32 // sync requests being answered
	soon    Nudge        // see SyncNow
}

// SyncNow announces the device and syncs with the addresses typed in at once, not at their next turn: a person who
// saves an entry on a phone puts it away in seconds, and one who opens it looks at the entries right then.
func (l *LAN) SyncNow() { l.soon.Now() }

// Add starts syncing n's family.
func (l *LAN) Add(n *Node) {
	l.mu.Lock()
	defer l.mu.Unlock()
	nodes := append(slices.Clone(l.Nodes()), n)
	l.nodes.Store(&nodes)
}

// Remove stops syncing n's family. A sync of it under way finishes.
func (l *LAN) Remove(n *Node) {
	l.mu.Lock()
	defer l.mu.Unlock()
	nodes := slices.DeleteFunc(slices.Clone(l.Nodes()), func(x *Node) bool { return x == n })
	l.nodes.Store(&nodes)
}

// Nodes returns the families the LAN syncs, one Node each.
func (l *LAN) Nodes() []*Node {
	if n := l.nodes.Load(); n != nil {
		return *n
	}
	return nil
}

// SetFormers sets the families this device was in lately (Home.Formers): their devices hear why they are refused now.
func (l *LAN) SetFormers(fs []Former) { l.formers.Store(&fs) }

func (n *Node) SetKey(key []byte) { n.key.Store(&key) }

func (n *Node) keyed() bool { k := n.key.Load(); return k != nil && *k != nil }

// Run syncs every family with the LAN and keeps their rates up to date until ctx is done. It returns once all
// that work has stopped, so the ledgers may close then. Syncs with addresses typed in go on while another program
// holds the port; Run tries for it again every listenRetry.
func (l *LAN) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { l.syncPeers(ctx) })
	wg.Go(func() {
		every(ctx, ratesEvery, nil, func() {
			for _, n := range l.Nodes() {
				if n.keyed() { // a ledger without a family stays blank, so a device that drops it loses nothing
					n.UpdateRates(ctx)
				}
			}
		})
	})
	for {
		err := l.serve(ctx)
		if ctx.Err() != nil {
			return
		}
		if l.OnListen != nil {
			l.OnListen(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(listenRetry):
		}
	}
}

// serve answers syncs and syncs with every device that announces itself until ctx is done, or returns why it
// cannot: the port is taken, or the network failed under it. It returns once the syncs it started are over.
func (l *LAN) serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", lanPort))
	if err != nil {
		return err
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{Port: lanPort})
	if err != nil {
		ln.Close()
		return err
	}
	if l.OnListen != nil {
		l.OnListen(nil)
	}
	// Open connections of peers, for hangUp. Not srv.Close: it forgets them, and Shutdown would not wait for a merge in one.
	var conns sync.Map
	srv := &http.Server{Handler: l, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute,
		WriteTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
		ConnState: func(c net.Conn, state http.ConnState) {
			if state == http.StateClosed {
				conns.Delete(c)
			} else {
				conns.Store(c, nil)
			}
		}}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel() // before the Wait: it ends the goroutines below
	wg.Go(func() { srv.Serve(ln) })
	wg.Go(func() { announce(ctx, udp, []byte(magic), &l.soon, l.OnNets) })
	wg.Go(func() {
		<-ctx.Done()
		udp.Close()
		hangUp := time.AfterFunc(exitGrace, func() {
			conns.Range(func(c, _ any) bool { c.(net.Conn).Close(); return true })
		})
		defer hangUp.Stop()
		_ = srv.Shutdown(context.Background()) // waits: a merge under way finishes before the ledger may close
	})
	return l.listen(ctx, udp)
}

// Nudge starts periodic work ahead of its next turn. The zero Nudge is ready to use.
type Nudge struct {
	mu sync.Mutex
	c  chan struct{} // closed by Now; nil while no work waits
}

// Now starts the work that waits on n. Work under way runs once more after it.
func (n *Nudge) Now() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.c != nil {
		close(n.c)
		n.c = nil
	}
}

// next is closed by the first Now after it.
func (n *Nudge) next() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.c == nil {
		n.c = make(chan struct{})
	}
	return n.c
}

// every runs f now, each d and, unless now is nil, each time it is nudged, until ctx is done.
func every(ctx context.Context, d time.Duration, now *Nudge, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		var nudged <-chan struct{}
		if now != nil {
			nudged = now.next() // before f: a nudge during it counts
		}
		f()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-nudged:
		}
	}
}

// ServeHTTP takes a peer's cells, merges them into the ledger of the family they are sealed for and answers with its cells.
// A replayed request is harmless: merging old cells changes nothing.
func (l *LAN) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != syncPath {
		if r.Method == http.MethodPost && r.URL.Path != syncPath && strings.HasPrefix(r.URL.Path, "/v") && strings.HasSuffix(r.URL.Path, "/sync") {
			l.report(r.RemoteAddr, ErrOtherVersion) // an older or newer app knocking at its own path
		}
		http.NotFound(w, r)
		return
	}
	// The header alone tells a family device from a stranger: up to 64 MiB of a stranger's body is never read.
	in := http.MaxBytesReader(w, r.Body, maxBody)
	header := make([]byte, headerSize)
	var n *Node
	if readFull(in, header) {
		n = l.sealedFor(header)
	}
	if n == nil {
		l.refuse(w, r.RemoteAddr, header)
		return
	}
	// Not sooner: strangers who connect and stay silent would take every place from the family.
	if l.serving.Add(1) > maxSyncs {
		l.serving.Add(-1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	defer l.serving.Add(-1)
	rest, err := io.ReadAll(in)
	if err != nil {
		code := http.StatusBadRequest // a peer gets no internals
		if over := (*http.MaxBytesError)(nil); errors.As(err, &over) {
			code = http.StatusRequestEntityTooLarge
			l.report(r.RemoteAddr, ErrTooBig)
		}
		http.Error(w, http.StatusText(code), code)
		return
	}
	ours, code, err := n.answer(append(header, rest...))
	l.report(r.RemoteAddr, err)
	if err != nil {
		http.Error(w, http.StatusText(code), code)
		return
	}
	w.Write(ours)
}

// refuse turns away a device in none of the families here. One sealing for a family this device was in lately
// also hears why, sealed with that family's key: this device left it, or took a new code for it.
func (l *LAN) refuse(w http.ResponseWriter, addr string, header []byte) {
	f := l.formerFor(header)
	var box []byte
	if f != nil {
		box, _ = sealBox(f.key, farewellContext, []byte(map[bool]string{false: "code", true: "left"}[f.left])) // fails only on a short key
	}
	switch {
	case f == nil || f.left:
		l.report(addr, ErrOtherFamily) // after leaving, that family's devices are neighbours like any other
	default:
		l.report(addr, &Farewell{f.store, OldCode})
	}
	if box == nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusForbidden)
	w.Write(box)
}

// formerFor returns the family a box header is sealed for that this device was in lately, or nil.
func (l *LAN) formerFor(header []byte) *Former {
	fs := l.formers.Load()
	if fs == nil {
		return nil
	}
	for i := range *fs {
		if f := &(*fs)[i]; time.Now().Before(f.until) && sealedFor(f.key, header) {
			return f
		}
	}
	return nil
}

// sealedFor returns the Node of the family a box header is sealed for, or nil for a stranger.
func (l *LAN) sealedFor(header []byte) *Node {
	for _, n := range l.Nodes() {
		if k := n.key.Load(); k != nil && sealedFor(*k, header) {
			return n
		}
	}
	return nil
}

// syncMsg is one step of a sync, either way, sealed like every body. The device that syncs sends the print of its root;
// the other answers nothing when its root prints the same, or else the prints of the root's children.
// The device then sends its cells under the children that differ, naming them in Sent, and gets the other's back.
type syncMsg struct {
	// Prints by node: "" is the root, "3f" a child, as hex of the leading bytes of sha256(entity). Prints of deeper
	// nodes get no answer from this version: a device that asks for them sends such a node whole instead.
	Prints map[string][]byte `json:"p,omitempty"`
	Sent   []string          `json:"s,omitempty"` // nodes whose cells are all in Cells
	Cells  []Cell            `json:"c,omitempty"`
}

// answer takes a peer's step of a sync and returns ours, or the HTTP status that tells the peer why not.
func (n *Node) answer(box []byte) ([]byte, int, error) {
	var in syncMsg
	err := n.open(box, &in)
	if err != nil {
		// Only a wrong key is another family: anything else sent people retyping a code that was right.
		code := map[bool]int{true: http.StatusForbidden, false: http.StatusBadRequest}[errors.Is(err, ErrOtherFamily) || errors.Is(err, errNoKey)]
		if errors.Is(err, ErrTooBig) {
			code = http.StatusRequestEntityTooLarge
		}
		return nil, code, err
	}
	n.seen()
	err = n.merge(in.Cells)
	var out syncMsg
	if err == nil {
		// After the merge, though it sends theirs back: a merge that finds a copy rotates its registry ID, and the reply carries the cells as they now stand.
		out, err = n.reply(in)
	}
	var ours []byte
	if err == nil {
		ours, err = n.seal(out)
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	return ours, http.StatusOK, nil
}

func (n *Node) reply(in syncMsg) (syncMsg, error) {
	var out syncMsg
	if theirs, ok := in.Prints[""]; ok {
		children, err := n.Store.children()
		if err != nil {
			return out, err
		}
		if r := root(children).print(); !bytes.Equal(r, theirs) {
			out.Prints = map[string][]byte{"": r} // never empty, even with no cells here: empty would read as the same
			for i, c := range children {
				if c.count > 0 {
					out.Prints[hex.EncodeToString([]byte{byte(i)})] = c.print()
				}
			}
		}
	}
	if len(in.Sent) > 0 {
		cells, err := n.Store.cellsUnder(in.Sent)
		out.Sent, out.Cells = in.Sent, cells
		return out, err
	}
	return out, nil
}

// SyncWith syncs every family on this device with the device at addr ("host:port").
// That device turns away the families it is not in, so ErrOtherFamily only when it is in none of them, and then
// a Farewell instead if it said why. A Farewell for a new code comes back even when other families synced.
// One family's failure comes back too, after the others synced.
func (l *LAN) SyncWith(ctx context.Context, addr string) error {
	refused, keyed := 0, 0
	var failed, newCode, why error
	for _, n := range l.Nodes() {
		if !n.keyed() {
			continue // no family yet: nothing to sync
		}
		keyed++
		var f *Farewell
		switch err := n.SyncWith(ctx, addr); {
		case errors.As(err, &f):
			refused++
			if f.Why == NewCode {
				newCode = err // this family is cut off from that device, whatever the others do
			} else {
				why = err // says more than a bare refusal
			}
		case errors.Is(err, ErrOtherFamily):
			refused++
		case errors.As(err, new(net.Error)):
			return err // the device is out of reach: one timeout is enough for all families
		case err != nil:
			failed = err // this family's ledger is too big or cannot be read, here or there; the others still go
		}
	}
	switch {
	case newCode != nil:
		return newCode
	case refused > 0 && refused == keyed:
		return cmp.Or(why, ErrOtherFamily)
	}
	return failed
}

// SyncWith syncs this family's ledger with the device at addr ("host:port"): one small step when both hold the same,
// a second with the cells under the children that differ otherwise.
func (n *Node) SyncWith(ctx context.Context, addr string) error {
	n.seen()
	children, err := n.Store.children()
	if err != nil {
		return err
	}
	var theirs syncMsg
	if err := n.step(ctx, addr, syncMsg{Prints: map[string][]byte{"": root(children).print()}}, &theirs); err != nil || theirs.Prints == nil {
		return err
	}
	var differ []string
	for i, c := range children {
		p, ours := hex.EncodeToString([]byte{byte(i)}), []byte(nil)
		if c.count > 0 {
			ours = c.print()
		}
		if !bytes.Equal(ours, theirs.Prints[p]) {
			differ = append(differ, p)
		}
	}
	if len(differ) == 0 {
		return nil // changed since the print was taken: the next sync sees it
	}
	cells, err := n.Store.cellsUnder(differ)
	if err != nil {
		return err
	}
	return n.step(ctx, addr, syncMsg{Sent: differ, Cells: cells}, nil)
}

// step sends msg to the device at addr and opens its answer into reply, or merges the cells it carries when reply is nil.
func (n *Node) step(ctx context.Context, addr string, msg syncMsg, reply *syncMsg) error {
	body, err := n.seal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+syncPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := lanClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusForbidden:
		return n.refused(resp.Body)
	case http.StatusRequestEntityTooLarge:
		return ErrTooBig
	case http.StatusNotFound:
		return ErrOtherVersion // every version that serves this path answers 200, 403, 413 or 400
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: peer answered %s", ErrPeerFailed, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(data) > maxBody {
		return ErrTooBig
	}
	if reply != nil {
		return n.open(data, reply)
	}
	var theirs syncMsg
	if err := n.open(data, &theirs); err != nil {
		return err
	}
	return n.merge(theirs.Cells)
}

// refused reads why the device refuses this family: a Farewell sealed with its key if it was in the family lately.
func (n *Node) refused(body io.Reader) error {
	box, _ := io.ReadAll(io.LimitReader(body, 1<<10)) // a farewell is under 100 bytes
	if k := n.key.Load(); k != nil {
		if why, err := openBox(*k, farewellContext, box); err == nil {
			switch string(why) {
			case "code":
				return &Farewell{n.Store, NewCode}
			case "left":
				return &Farewell{n.Store, Left}
			}
		}
	}
	return ErrOtherFamily // an old version's refusal, or a stranger's
}

// seen notes in the family's device list that this device syncs today. Before sealing, so the peer gets it
// in this very sync; if the sync fails, the note stays here, where nobody reads it.
func (n *Node) seen() {
	_ = n.Store.markSeen(time.Now().Format(time.DateOnly)) // best effort: the list only informs
}

func (n *Node) merge(cells []Cell) error {
	if len(cells) == 0 {
		return nil
	}
	changed, err := n.Store.Merge(cells)
	if changed > 0 && n.OnMerge != nil {
		n.OnMerge()
	}
	if changed > 0 && n.OnChange != nil {
		n.OnChange()
	}
	return err
}

// announce broadcasts msg on every network of the device. Ours is the bare magic: no device ID,
// since a stable ID in the clear lets anyone on any network follow the device. onNets, if any, is LAN.OnNets.
func announce(ctx context.Context, udp *net.UDPConn, msg []byte, now *Nudge, onNets func(error)) {
	every(ctx, announceEvery, now, func() {
		nets, err := ipv4Nets()
		if onNets != nil {
			onNets(err)
		}
		for _, ipn := range nets {
			b := make(net.IP, 4)
			for i, mask := range ipn.Mask[len(ipn.Mask)-4:] {
				b[i] = ipn.IP.To4()[i] | ^mask
			}
			// 255.255.255.255 is not enough: Windows sends it out of one interface only, often a virtual one.
			udp.WriteToUDP(msg, &net.UDPAddr{IP: b, Port: lanPort}) // best effort: an interface may be down
		}
	})
}

// listen syncs with every device that announces itself. Both sides do this, so either direction is enough.
// Each sync gets its own goroutine: a device behind a firewall stays silent until the client timeout,
// and waiting that out must not hold up everyone else. One sync per device at a time, so its announcements don't pile up.
func (l *LAN) listen(ctx context.Context, udp *net.UDPConn) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	var busy sync.Map
	syncs := make(chan struct{}, maxSyncs)
	var nets []*net.IPNet
	var netsAt time.Time
	buf := make([]byte, 64<<10) // as long as a packet gets: on Windows a longer one is an error, and would end serve
	for {
		nr, src, err := udp.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		version := announced(buf[:nr])
		if version == "" {
			continue
		}
		if time.Since(netsAt) > announceEvery {
			nets, _ = ipv4Nets() // announce reports the error
			netsAt = time.Now()
		}
		// Our own broadcast comes back from our address. Not by ID: a device on a copy of our database shares it.
		if slices.ContainsFunc(nets, func(ipn *net.IPNet) bool { return ipn.IP.Equal(src.IP) }) {
			continue
		}
		// Broadcast never crosses a router, so a family device is always on one of ours; a spoofed source
		// elsewhere would make this device send its (sealed) data out to the internet.
		if !slices.ContainsFunc(nets, func(ipn *net.IPNet) bool { return ipn.Contains(src.IP) }) {
			continue
		}
		addr := net.JoinHostPort(src.IP.String(), strconv.Itoa(lanPort))
		if version != magic {
			l.report(addr, ErrOtherVersion) // said, not dropped: two versions that ignore each other look like no one around
			continue
		}
		if _, syncing := busy.LoadOrStore(addr, true); syncing {
			continue
		}
		select {
		case syncs <- struct{}{}:
		default: // full: the device announces again in 10 s
			busy.Delete(addr)
			continue
		}
		wg.Go(func() {
			defer func() { busy.Delete(addr); <-syncs }()
			l.report(addr, l.SyncWith(ctx, addr))
		})
	}
}

// announced returns the protocol a discovery packet names ("greedster/3"), or "" when it is not Greedster's.
func announced(msg []byte) string {
	m, _, _ := strings.Cut(string(msg), " ") // older versions append their device ID
	if !strings.HasPrefix(m, "greedster/") {
		return ""
	}
	return m
}

// syncPeers covers networks where broadcast does not reach: the user typed the peer's IP or computer name.
// Every family on the device tries every address: a device there may be in any of them.
// Each sync gets its own goroutine, one per address at a time, as in listen: a phone with the app in the background
// takes the connection and stays silent until the client timeout.
func (l *LAN) syncPeers(ctx context.Context) {
	if l.Peers == nil {
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	var busy sync.Map
	every(ctx, announceEvery, &l.soon, func() {
		for _, p := range l.Peers() {
			if ctx.Err() != nil {
				return
			}
			addr := WithPort(p)
			if _, syncing := busy.LoadOrStore(addr, true); syncing {
				continue
			}
			wg.Go(func() {
				defer busy.Delete(addr)
				err := l.SyncWith(ctx, addr)
				// Else taken off the list meanwhile, as a mistyped address is.
				if slices.ContainsFunc(l.Peers(), func(p string) bool { return WithPort(p) == addr }) {
					l.report(addr, err)
				}
			})
		}
	})
}

// WithPort adds the default port to "192.168.1.5" or "ROMA-LAPTOP"; "host:port" stays as is.
func WithPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), strconv.Itoa(Port))
}

// LocalIPs lists this device's IPv4 addresses, to type into another device's settings.
func LocalIPs() []string {
	var out []string
	nets, _ := ipv4Nets()
	for _, ipn := range nets {
		out = append(out, ipn.IP.String())
	}
	return out
}

// ipv4Nets lists this device's addresses on networks it can broadcast on. Var for Android, which needs its own way
// (nets_linux.go), and for tests.
var ipv4Nets = interfaceNets

func interfaceNets() ([]*net.IPNet, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []*net.IPNet
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ipn)
			}
		}
	}
	return out, nil
}

// ratesURL answers units of every currency per 1 USD on a date. Var so tests can point it elsewhere.
// It sees which days have entries, but no sums. A source that answers a range of days (Frankfurter) revises past
// ones, and a day's rates are stored for good.
var ratesURL = "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@%s/v1/currencies/usd.json"

// UpdateRates fetches rates for every entry date that lacks them. One pass runs at a time: calls during a pass
// fold into one more after it, which asks only for the dates still missing, so saves made during the long pass
// after a big import do not ask for the same dates again. Two devices fetching the same day write the same numbers.
func (n *Node) UpdateRates(ctx context.Context) {
	n.ratesWanted.Store(true)
	for ctx.Err() == nil && n.ratesWanted.Load() && n.ratesRunning.CompareAndSwap(false, true) {
		for ctx.Err() == nil && n.ratesWanted.Swap(false) {
			n.ratesPass(ctx)
		}
		n.ratesRunning.Store(false) // then wanted again: a call came between the last Swap and here
	}
}

func (n *Node) ratesPass(ctx context.Context) {
	dates, err := n.Store.MissingRates()
	if err != nil {
		return
	}
	today := time.Now().Format(time.DateOnly)
	changed := false
	for _, d := range dates {
		if d > today {
			continue // the source has no future rates; retried once the day comes
		}
		r, err := FetchRates(ctx, d)
		if err == nil && n.Store.SaveRates(d, r) == nil {
			changed = true
		}
	}
	if changed && n.OnChange != nil {
		n.OnChange()
	}
}

// lookBack is how many days before a date FetchRates looks for a rate the source has not for that date itself.
const lookBack = 7

// errNotPublished: the source has no file for the day, not yet or never.
var errNotPublished = errors.New("no rates published for the day")

// FetchRates returns units of each of Currencies per 1 USD in force on date ("2006-01-02"): the source's own for
// that day or, for a day it skipped or a currency it left out, its last before, up to lookBack days earlier, as
// banks do over a weekend; 0 where it has none in that span. The source never changes a published day, so the
// answer is final: stored, it keeps the date out of MissingRates on every version, which reads 0 as no rate.
func FetchRates(ctx context.Context, date string) (map[string]float64, error) {
	day, err := fetchDay(ctx, date)
	if errors.Is(err, errNotPublished) {
		// Skipped for good only once the source has published a later day; before that it may just be early.
		latest, lerr := fetchDay(ctx, "latest")
		if lerr != nil {
			return nil, lerr
		}
		if latest.Date <= date {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	missing := 0
	for _, c := range Currencies {
		if c != "USD" {
			out[c] = day.rate(c)
			if out[c] == 0 {
				missing++
			}
		}
	}
	for back := 1; missing > 0 && back <= lookBack; back++ {
		prev, err := fetchDay(ctx, t.AddDate(0, 0, -back).Format(time.DateOnly))
		if errors.Is(err, errNotPublished) {
			continue // skipped as well
		}
		if err != nil {
			return nil, err // not the source's answer: the whole date is asked again later
		}
		for c, v := range out {
			if r := prev.rate(c); v == 0 && r != 0 {
				out[c] = r
				missing--
			}
		}
	}
	if missing == len(out) { // more likely a source changed than a week without rates: asked again later
		return nil, fmt.Errorf("rates for %s: no sane rates", date)
	}
	return out, nil
}

// published is one day's file of the rate source.
type published struct {
	Date string             `json:"date"`
	USD  map[string]float64 `json:"usd"`
}

// rate is units of currency per 1 USD on the day, 0 unless sane.
func (p published) rate(currency string) float64 {
	if v := p.USD[strings.ToLower(currency)]; saneRate(v) {
		return v
	}
	return 0
}

// fetchDay reads the source's file for date, or for "latest", the newest it has published.
func fetchDay(ctx context.Context, date string) (published, error) {
	var day published
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(ratesURL, date), nil)
	if err != nil {
		return day, err
	}
	resp, err := webClient.Do(req)
	if err != nil {
		return day, err
	}
	defer resp.Body.Close()
	noteClock(resp.Header)
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return day, fmt.Errorf("rates for %s: %w", date, errNotPublished)
	default:
		return day, fmt.Errorf("rates for %s: %s", date, resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&day)
	return day, err
}

// sourceClock is the rate source's clock as last heard: its time then, and this device's time then with its
// monotonic reading, so a change of this device's wall clock since does not move it.
type sourceClock struct{ then, at time.Time }

var clock atomic.Pointer[sourceClock]

// noteClock keeps the time in the Date header of the rate source's answer, and reports whether it holds one.
func noteClock(h http.Header) bool {
	t, err := http.ParseTime(h.Get("Date"))
	if err == nil {
		clock.Store(&sourceClock{t, time.Now()})
	}
	return err == nil
}

// checkClock asks the rate source for its time and reports whether it told. Unreached, it keeps the time last heard.
func checkClock(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, fmt.Sprintf(ratesURL, "latest"), nil)
	if err != nil {
		return false
	}
	resp, err := webClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return noteClock(resp.Header)
}

// Today is today's date ("2006-01-02") in this device's time zone by the rate source's clock, which a wrong clock
// on the device does not move, or false before the device has heard from the source since it started.
func Today() (string, bool) {
	c := clock.Load()
	if c == nil {
		return "", false
	}
	return c.then.Add(time.Since(c.at)).In(time.Local).Format(time.DateOnly), true
}

// WatchDay asks the rate source for today's date each hour, and when nudged, until ctx is done, and runs f with each
// answer. Without one it waits: Today goes on from the last by a clock that stands still while a device sleeps, and is
// behind then.
func WatchDay(ctx context.Context, now *Nudge, f func(today string)) {
	every(ctx, time.Hour, now, func() {
		if checkClock(ctx) {
			today, _ := Today()
			f(today)
		}
	})
}

// RereadZone sets time.Local to the zone the device is in now. cmd/greedster gives it on Android, where a
// running app never closes and would file entries by the zone it started in; elsewhere time.Local stays as at the start.
var RereadZone = func() {}

func readFull(r io.Reader, b []byte) bool {
	_, err := io.ReadFull(r, b)
	return err == nil
}

func (l *LAN) report(addr string, err error) {
	if l.OnSync != nil {
		l.OnSync(host(addr), err)
	}
}

// host is addr without its port, as peers are reported.
func host(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// seal packs v for a peer.
func (n *Node) seal(v any) ([]byte, error) {
	k := n.key.Load()
	if k == nil {
		return nil, errNoKey
	}
	return sealJSON(*k, "lan", v)
}

func (n *Node) open(data []byte, v any) error {
	k := n.key.Load()
	if k == nil {
		return errNoKey
	}
	return openJSON(*k, "lan", data, v)
}

// sealJSON packs v under a family key for one context: JSON, deflated, sealed.
func sealJSON(key []byte, context string, v any) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return sealBox(key, context, buf.Bytes())
}

func openJSON(key []byte, context string, data []byte, v any) error {
	plain, err := openBox(key, context, data)
	if err != nil && !sealedFor(key, data) {
		return ErrOtherFamily
	}
	if err != nil {
		return err // our header over a cut or damaged body: the code is right, retyping it would not help
	}
	// Authenticated before inflating, so only a family device can send a bomb; the cap stops a buggy one.
	js, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(plain)), maxBody+1))
	if err != nil {
		return err
	}
	if len(js) > maxBody {
		return ErrTooBig // not cut short: a cut JSON reads as a broken one
	}
	return json.Unmarshal(js, v)
}
