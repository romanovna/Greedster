//go:build live

package ledger

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// liveDevices is the LAN of test/live/compose.yaml: each container runs TestLive as the device it is named after.
var liveDevices = map[string]string{"papa": testCode, "mama": testCode, "neighbor": otherCode}

// TestLive is one device running the real app (/greedster) on a virtual screen, as task live starts it.
// It joins the device to its family and adds an entry before the app starts, then watches the app's database
// until the entries of its family arrive and no one else's do.
// Devices tell each other they are done through files in /out/done, and keep their app running until all are.
func TestLive(t *testing.T) {
	me := os.Getenv("LIVE_DEVICE")
	code, ok := liveDevices[me]
	if !ok {
		t.Fatalf("LIVE_DEVICE=%q is not in liveDevices", me)
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	home, err := OpenHome(filepath.Join(userHome, ".config", "fyne", "io.greedster.app")) // the app's Storage().RootURI() on Linux
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := home.Add(code)
	if err != nil {
		t.Fatal(err)
	}
	db := s.path
	// Peers that take the call and never answer, so syncs are under way when the app is told to quit within its first 30 s.
	var silent []string
	for i := range 8 {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.%d:0", i+2))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		silent = append(silent, l.Addr().String())
	}
	tips := "devices edit statement find overview categories trends" // closed: a tip's card would push the list from under the pointer below
	err = errors.Join(s.Set("name", me), home.Set("lang", "ru"), home.Set("tips", tips), home.Set("peers", strings.Join(silent, "\n")))
	for range 20 { // more than the window shows, so the list scrolls
		_, saved := s.Save(Entry{Kind: Expense, Date: time.Now().Format(time.DateOnly), Category: "Еда", Amount: 12300, Currency: "RUB", Note: "от " + me})
		err = errors.Join(err, saved)
	}
	if err = errors.Join(err, home.Close()); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for d, c := range liveDevices {
		if c == code {
			want["от "+d] = true
		}
	}

	log, err := os.Create(filepath.Join("/out", me+".log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	app := exec.Command("/greedster")
	app.Stdout, app.Stderr = log, log
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- app.Wait() }()
	defer func() { _ = app.Process.Kill() }() // already gone if it quit, which wait reports

	// Read-only and outside Open, which writes: the running app owns this database.
	ro, err := sql.Open("sqlite3", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	notes := func() map[string]bool {
		rows, err := ro.Query(`SELECT value FROM cells WHERE field = 'note' AND ` + notDeleted)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]bool{}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			got[n] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return got
	}
	// wait polls until cond holds, for so long at most; the app must stay up all along.
	wait := func(long time.Duration, what string, cond func() bool) {
		for deadline := time.Now().Add(long); !cond(); time.Sleep(time.Second) {
			select {
			case err := <-exited:
				t.Fatalf("%s: the app quit while waiting for %s: %v", me, what, err)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: no %s in %v; entries: %v", me, what, long, notes())
			}
		}
	}
	wait(90*time.Second, "family entries", func() bool {
		got := notes()
		for n := range want {
			if !got[n] {
				return false
			}
		}
		return true
	})
	time.Sleep(2 * time.Second) // the window redraws after the merge
	picture := func(name string) {
		if out, err := exec.Command("import", "-window", "root", filepath.Join("/out", name+".png")).CombinedOutput(); err != nil {
			t.Errorf("%s: screenshot: %v: %s", me, err, out)
		}
	}
	picture(me)
	if me == "neighbor" {
		// A sleep of the computer stops the app like this: past a minute Fyne loses the widgets on screen (ui.afterSleep).
		run := func(name string, args ...string) []byte {
			out, err := exec.Command(name, args...).Output()
			if err != nil {
				t.Fatalf("%s: %s %v: %v", me, name, args, err)
			}
			return out
		}
		screen := func() []byte { return run("import", "-window", "root", "-depth", "8", "rgb:-") }
		point := func(y string) []byte { run("xdotool", "mousemove", "210", y); time.Sleep(time.Second); return screen() }
		if away, onRow := point("60"), point("430"); bytes.Equal(away, onRow) {
			t.Errorf("%s: no row lights up under the pointer, so the sleep below tests nothing", me)
		}
		point("60")
		if err := app.Process.Signal(syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		time.Sleep(75 * time.Second)
		run("xdotool", "mousemove", "210", "430") // a row to light up: something to draw in the first frame
		if err := app.Process.Signal(syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		before := screen()
		run("xdotool", "click", "--repeat", "10", "--delay", "20", "5")
		time.Sleep(2 * time.Second)
		if bytes.Equal(before, screen()) {
			t.Errorf("%s: the list does not scroll after 75s asleep", me)
		}
		picture(me + "-awake")
	}
	if err := os.WriteFile(filepath.Join("/out/done", me), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wait(180*time.Second, "done from every device", func() bool {
		for d := range liveDevices {
			if _, err := os.Stat(filepath.Join("/out/done", d)); err != nil {
				return false
			}
		}
		return true
	})
	// Rechecked now that the family has synced: an entry of another family would have reached us by then.
	if got := notes(); !maps.Equal(got, want) {
		t.Errorf("%s: entries %v, want %v", me, got, want)
	}
	// The end of a session in Linux: the app winds up its syncs while Fyne still runs, as it does when its window is closed.
	if err := app.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Errorf("%s: the app told to quit: %v, see %s", me, err, log.Name())
		}
	case <-time.After(20 * time.Second):
		t.Errorf("%s: the app told to quit still runs after 20s", me)
	}
	logged, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logged), "Error in Fyne call thread") {
		t.Errorf("%s: the app touched widgets off the Fyne thread, see %s", me, log.Name())
	}
}
