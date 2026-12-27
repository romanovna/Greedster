package ledger

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestCauses: each cause is told by the errors the system and SQLite really give, and is taken for no other.
func TestCauses(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := free.Addr().String()
	free.Close()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, refusedErr := net.Dial("tcp", closed)
	_, takenErr := net.Listen("tcp", taken.Addr().String())
	late, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	_, lateErr := (&net.Dialer{}).DialContext(late, "tcp", taken.Addr().String())

	causes := map[string]func(error) bool{"full": DiskFull, "no access": NoAccess, "damaged": Damaged, "refused": Refused, "unreachable": Unreachable, "taken": PortTaken, "denied": PortDenied}
	sock := func(op string, code syscall.Errno) error {
		return &net.OpError{Op: op, Net: "tcp", Err: os.NewSyscallError(op, code)}
	}
	type answer struct {
		name string
		err  error
		want string // the only cause it is, "" for none
	}
	garbage := filepath.Join(t.TempDir(), "garbage.db")
	if err := os.WriteFile(garbage, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, garbageErr := Open(garbage)
	cases := []answer{
		{"SQLite out of room", fullDatabase(t), "full"},
		{"a file that is no database", garbageErr, "damaged"},
		{"nothing listens", refusedErr, "refused"},
		{"no answer in time", lateErr, "unreachable"},
		{"a second listener", takenErr, "taken"},
		{"a dial the system refuses", sock("dial", portDenied[0]), ""}, // as behind a VPN on Android
		{"the networks kept from the app", sock("route", noAccess[0]), ""},
		{"a listener the system refuses", sock("listen", portDenied[0]), "denied"},
		{"anything else", errors.New("boom"), ""},
	}
	if os.Geteuid() != 0 { // root gets in anywhere
		locked := filepath.Join(t.TempDir(), "locked.db")
		if err := os.WriteFile(locked, nil, 0o400); err != nil {
			t.Fatal(err)
		}
		_, err := os.OpenFile(locked, os.O_WRONLY, 0)
		cases = append(cases, answer{"a read-only file", err, "no access"})
		_, err = Open(locked)
		cases = append(cases, answer{"a read-only database", err, "no access"})
		if runtime.GOOS != "windows" { // where a folder's mode keeps nobody out
			dir := filepath.Join(t.TempDir(), "locked")
			if err := os.Mkdir(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			_, err = Open(filepath.Join(dir, "ledger.db"))
			cases = append(cases, answer{"a database in a locked folder", err, "no access"})
		}
	}
	for _, c := range cases {
		if c.err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		for cause, is := range causes {
			if got := is(c.err); got != (cause == c.want) {
				t.Errorf("%s: %q is %s: %v, want only %q", c.name, c.err, cause, got, c.want)
			}
		}
	}
}

// fullDatabase is the error of a save that finds no room.
func fullDatabase(t *testing.T) error {
	s, err := Open(filepath.Join(t.TempDir(), "full.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var pages int
	if err := s.db.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf(`PRAGMA max_page_count = %d`, pages)); err != nil {
		t.Fatal(err)
	}
	e := expense("Еда", 1)
	e.Note = strings.Repeat("x", 1<<20)
	_, err = s.Save(e)
	return err
}

// TestPeerFailed: a device that answers a sync with a failure of its own says so.
func TestPeerFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := newNode(t, testKey()).SyncWith(t.Context(), strings.TrimPrefix(srv.URL, "http://")); !errors.Is(err, ErrPeerFailed) {
		t.Errorf("a sync with a failing device: %v, want ErrPeerFailed", err)
	}
}
