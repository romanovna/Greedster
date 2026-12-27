package ledger

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// clockAt runs f in a bubble whose clock shows when, so every device that f opens goes by that clock.
func clockAt(t *testing.T, when time.Time, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(when))
		f(t)
	})
}

// device opens the ledger of one of a family's devices in dir, as the app does when it starts.
func device(t *testing.T, dir, name string) *Node {
	t.Helper()
	n := &Node{Store: must(Open(filepath.Join(dir, name+".db")))}
	t.Cleanup(func() { n.Store.Close() })
	n.SetKey(testKey())
	return n
}

// TestOneSyncBringsEveryEntry: Papa's clock runs ahead for one day, and Mama syncs with him that day. His mark in the
// device list is the first step of the timestamps past that day, and the next day overwrites it. A new device and one
// that was off that day get every entry in one sync all the same, whoever starts it.
func TestOneSyncBringsEveryEntry(t *testing.T) {
	for _, off := range []int{45, 365} {
		t.Run(fmt.Sprintf("clock %d days ahead", off), func(t *testing.T) {
			dir, badDay := t.TempDir(), time.Now() // Mama's part of it runs on the real clock, beside Papa's bubble
			day := func(n int) time.Time { return badDay.Add(time.Duration(n) * 24 * time.Hour) }
			clockAt(t, day(-1), func(t *testing.T) {
				papa := device(t, dir, "papa")
				mustSave(t, papa.Store, expense("Продукты", 100))
				addr := serve(t, papa)
				mustSync(t, device(t, dir, "mama"), addr)
				mustSync(t, device(t, dir, "off"), addr)
			})
			t.Run("bad day", func(t *testing.T) {
				mama := httptest.NewServer(newLAN(device(t, dir, "mama")))
				t.Cleanup(mama.Close)
				mama.Config.SetKeepAlivesEnabled(false) // an idle connection would outlive the bubble that opened it
				clockAt(t, day(off), func(t *testing.T) {
					papa := device(t, dir, "papa")
					mustSync(t, papa, mama.Listener.Addr().String())
					mustSave(t, papa.Store, expense("Продукты", 200))
					mustSync(t, papa, mama.Listener.Addr().String())
				})
			})
			for n := 1; n <= 3; n++ {
				clockAt(t, day(n), func(t *testing.T) {
					papa := device(t, dir, "papa")
					mustSave(t, papa.Store, expense("Продукты", int64(200+n)))
					mustSync(t, papa, serve(t, device(t, dir, "mama")))
				})
			}

			clockAt(t, day(3), func(t *testing.T) {
				papa, mama, fresh, wasOff := device(t, dir, "papa"), device(t, dir, "mama"), device(t, dir, "new"), device(t, dir, "off")
				papaAt := serve(t, papa)
				mustSync(t, fresh, papaAt)          // it asks
				mustSync(t, papa, serve(t, wasOff)) // it answers
				for name, n := range map[string]*Node{"new": fresh, "off": wasOff} {
					if es := must(n.Store.Entries()); len(es) != 5 {
						t.Errorf("after one sync the device %q has %d of 5 entries", name, len(es))
					}
				}
				others := map[string]*Node{"mama": mama, "new": fresh, "off": wasOff}
				for range 2 { // each one's mark in the device list goes round
					for _, n := range others {
						mustSync(t, n, papaAt)
					}
				}
				want := must(papa.Store.All())
				for name, n := range others {
					if got := must(n.Store.All()); !slices.Equal(got, want) {
						t.Errorf("the ledger of %q holds %d cells that are not Papa's %d", name, len(got), len(want))
					}
				}
			})
		})
	}
}

// TestLaterEditStays: Papa edits a note while his clock runs ahead, each edit in place of the one before, so no
// timestamp is left between that day and the last. He edits it again the next day, by a right clock, and Mama two days
// after him. Hers is the later edit: it stays on both, months later too, when the clock reaches those timestamps.
func TestLaterEditStays(t *testing.T) {
	dir, badDay := t.TempDir(), time.Now()
	day := func(n int) time.Time { return badDay.Add(time.Duration(n) * 24 * time.Hour) }
	const hers = "рынок и аптека"
	edit := func(t *testing.T, n *Node, note string) {
		t.Helper()
		was := must(n.Store.Entries())[0]
		e := was
		e.Note = note
		if err := n.Store.Update(was, e); err != nil {
			t.Fatal(err)
		}
	}
	clockAt(t, day(-1), func(t *testing.T) {
		papa := device(t, dir, "papa")
		mustSave(t, papa.Store, expense("Продукты", 100))
		mustSync(t, device(t, dir, "mama"), serve(t, papa))
	})
	clockAt(t, day(90), func(t *testing.T) {
		papa := device(t, dir, "papa")
		for _, note := range []string{"р", "ры", "рын"} {
			edit(t, papa, note)
		}
	})
	clockAt(t, day(1), func(t *testing.T) {
		papa := device(t, dir, "papa")
		edit(t, papa, "рынок")
		mustSync(t, papa, serve(t, device(t, dir, "mama")))
	})
	clockAt(t, day(3), func(t *testing.T) { edit(t, device(t, dir, "mama"), hers) })
	for _, n := range []int{3, 100} {
		t.Run(fmt.Sprintf("day %d", n), func(t *testing.T) {
			clockAt(t, day(n), func(t *testing.T) {
				papa, mama := device(t, dir, "papa"), device(t, dir, "mama")
				mustSync(t, mama, serve(t, papa))
				for name, d := range map[string]*Node{"Papa": papa, "Mama": mama} {
					if got := must(d.Store.Entries())[0].Note; got != hers {
						t.Errorf("%s has the note %q, want Mama's %q", name, got, hers)
					}
				}
			})
		})
	}
}

// TestNewDeviceKeepsFamilyClock: a device whose clock shows 2100 joins a family. Its mark in the device list is its first
// write, before it has any cell of the family's, and must not take the family's timestamps to 2100 for good.
func TestNewDeviceKeepsFamilyClock(t *testing.T) {
	dir, today := t.TempDir(), time.Now()
	clockAt(t, today, func(t *testing.T) { mustSave(t, device(t, dir, "papa").Store, expense("Продукты", 100)) })
	t.Run("joins", func(t *testing.T) {
		papa := httptest.NewServer(newLAN(device(t, dir, "papa"))) // on the real clock, beside the new device's bubble
		t.Cleanup(papa.Close)
		papa.Config.SetKeepAlivesEnabled(false) // an idle connection would outlive the bubble that opened it
		clockAt(t, time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), func(t *testing.T) {
			fresh := device(t, dir, "new")
			mustSync(t, fresh, papa.Listener.Addr().String())
			if es := must(fresh.Store.Entries()); len(es) != 1 {
				t.Errorf("the new device has %d of 1 entries", len(es))
			}
		})
	})
	clockAt(t, today.Add(24*time.Hour), func(t *testing.T) {
		papa := device(t, dir, "papa")
		if ds := must(papa.Store.Devices()); len(ds) != 1 {
			t.Errorf("Papa's list has %d devices, want the new one", len(ds))
		}
		mustSave(t, papa.Store, expense("Продукты", 200))
		for _, c := range must(papa.Store.All()) {
			if c.TS > time.Now().Add(time.Hour).UnixMilli() {
				t.Errorf("%s %s is stamped %s", c.Entity, c.Field, time.UnixMilli(c.TS).Format(time.DateOnly))
			}
		}
	})
}
