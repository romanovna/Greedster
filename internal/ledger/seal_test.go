package ledger

import (
	"bytes"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// sealing gives a platform without a sealer of its own one for the test; Windows uses its real one.
func sealing(t *testing.T) {
	if protect != nil {
		return
	}
	flip := func(b []byte) []byte {
		out := slices.Clone(b)
		for i := range out {
			out[i] ^= 0x5a
		}
		return out
	}
	swapSealer(t, func(b []byte) ([]byte, error) { return append([]byte("box"), flip(b)...), nil }, func(b []byte) ([]byte, error) {
		b, ok := bytes.CutPrefix(b, []byte("box"))
		if !ok {
			return nil, errors.New("not a box")
		}
		return flip(b), nil
	})
}

func swapSealer(t *testing.T, p, u func([]byte) ([]byte, error)) {
	wasP, wasU := protect, unprotect
	t.Cleanup(func() { protect, unprotect = wasP, wasU })
	protect, unprotect = p, u
}

// foreign is code as sealed on another computer.
func foreign(code string) string { return sealedMark + codeEnd(code) + ":b3RoZXIgY29tcHV0ZXI=" }

// inClear is what the file at path holds of the codes and of the LAN keys made from them.
func inClear(t *testing.T, path string, codes ...string) (found []string) {
	raw := must(os.ReadFile(path))
	for _, c := range codes {
		key := must(lanKey(c))
		if bytes.Contains(raw, []byte(c)) || bytes.Contains(raw, key) || bytes.Contains(raw, []byte(hex.EncodeToString(key))) {
			found = append(found, c)
		}
	}
	return found
}

// TestCodeSealed: a ledger of a version before sealing gives its codes up to the platform's sealer once it is opened, freed
// bytes included, and nothing else about the family changes.
func TestCodeSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), dbName)
	s := must(Open(path))
	old := must(lanKey(otherCode))
	if err := errors.Join(s.Set("family", testCode), s.Set("was", hex.EncodeToString(old)+" "+time.Now().Format(time.DateOnly)), s.Close()); err != nil {
		t.Fatal(err)
	}
	if got := inClear(t, path, testCode, otherCode); len(got) != 2 {
		t.Fatalf("the old version's file holds %q in the clear, want both codes: the test looks for the wrong bytes", got)
	}
	sealing(t)
	for _, start := range []string{"first", "second"} {
		s = must(Open(path))
		if code, err := s.Family(); code != testCode || err != nil {
			t.Errorf("%s start: the code is %q, %v", start, code, err)
		}
		if was, err := s.oldKeys(); err != nil || len(was) != 1 || !strings.HasPrefix(was[0], hex.EncodeToString(old)) {
			t.Errorf("%s start: the old keys are %q, %v", start, was, err)
		}
		s.Close()
		if got := inClear(t, path, testCode, otherCode); got != nil {
			t.Errorf("%s start: the file holds %q in the clear", start, got)
		}
	}
}

// TestCodeKeptWithoutSealer: a sealer that fails, or whose seal does not open, leaves the code in the clear, not lost.
func TestCodeKeptWithoutSealer(t *testing.T) {
	box := func([]byte) ([]byte, error) { return []byte("box"), nil }
	fail := func([]byte) ([]byte, error) { return nil, errors.New("no key") }
	for name, f := range map[string][2]func([]byte) ([]byte, error){"does not seal": {fail, box}, "does not open": {box, fail}, "opens wrong": {box, box}} {
		swapSealer(t, f[0], f[1])
		s := must(Open(filepath.Join(t.TempDir(), dbName)))
		if _, err := s.SetFamily(testCode); err != nil || must(s.Family()) != testCode {
			t.Errorf("%s: %v, the code is %q", name, err, must(s.Family()))
		}
		s.Close()
	}
}

// TestCodeLost: codes sealed on another computer cost neither the start nor an entry. A code typed again finds its own family,
// here or left lately, and never another's entries.
func TestCodeLost(t *testing.T) {
	granny := NewFamilyCode()
	dir := t.TempDir()
	h := must(OpenHome(dir))
	defer func() { h.Close() }()
	add := func(code string) *Store {
		t.Helper()
		s, key, err := h.Add(code)
		if err != nil || key == nil || must(s.Family()) != code {
			t.Fatalf("added with the key %x, %v", key, err)
		}
		return s
	}
	// lose has every family's code sealed elsewhere, as when the folder moves to another computer, and starts again.
	lose := func() {
		t.Helper()
		for _, s := range append(slices.Collect(maps.Keys(h.left)), h.Ledgers...) {
			if code, _ := s.Family(); code != "" { // else lost before
				if err := errors.Join(s.Set("family", foreign(code)), s.Set("was", foreign(""))); err != nil {
					t.Fatal(err)
				}
			}
		}
		h.Close()
		h = must(OpenHome(dir))
	}
	// at is the ledger that holds an entry of category, among those here and those left.
	at := func(category string) *Store {
		t.Helper()
		for _, s := range append(slices.Collect(maps.Keys(h.left)), h.Ledgers...) {
			if es := must(s.Entries()); len(es) == 1 && es[0].Category == category {
				return s
			}
		}
		t.Fatalf("no ledger holds %s alone", category)
		return nil
	}

	mustSave(t, add(testCode), expense("Еда", 100))
	lose()
	s := at("Еда")
	if key, err := s.Key(); key != nil || !errors.Is(err, ErrCodeLost) || must(s.Get("family")) != foreign(testCode) {
		t.Errorf("the key is %x, %v; want ErrCodeLost, and the seal as it was: it may open at the next start", key, err)
	}
	if other := add(granny); other == s {
		t.Error("another family's code took the entries of the only family here")
	}
	if add(testCode) != s || len(h.Ledgers) != 2 || len(h.Formers()) != 0 {
		t.Errorf("typed again, the code went to another ledger, one of %d, or left %d former families", len(h.Ledgers), len(h.Formers()))
	}
	if _, err := s.SetFamily(otherCode); err != nil || len(h.Formers()) != 1 { // its old keys are still lost
		t.Errorf("a new code after that: %v, %d former families, want the one of the code before", err, len(h.Formers()))
	}
	mustSave(t, h.Ledgers[slices.IndexFunc(h.Ledgers, func(x *Store) bool { return x != s })], expense("Дом", 100))

	add(testCode) // joined and not synced yet: without entries it must not pass for a blank ledger
	lose()
	if len(h.Ledgers) != 3 {
		t.Errorf("%d ledgers after a start without codes, want all 3", len(h.Ledgers))
	}
	if g := at("Дом"); add(granny) != g || len(h.Ledgers) != 3 {
		t.Errorf("Grandma's code did not go to her entries, one of %d families", len(h.Ledgers))
	}

	s = at("Еда")
	if err := h.Leave(s); err != nil {
		t.Fatal(err)
	}
	add(NewFamilyCode()) // a lost code among the families left does not stand in its way
	if add(otherCode) != s || len(h.Left()) != 0 {
		t.Error("the code of a family left lately, its own one lost, did not bring it back")
	}
	lose()
	s = at("Еда")
	if err := errors.Join(h.Leave(s), h.ComeBack(s)); err != nil || !slices.Contains(h.Ledgers, s) {
		t.Errorf("a family left without a code to read came back with %v", err)
	}
	none := h.Ledgers[0] // one back from a backup would open on the first-run settings, which nothing closes
	if err := errors.Join(none.Set("family", ""), h.SetOpened(none)); err != nil || h.Opened() == none {
		t.Errorf("a start opens the family without a code, not one with a lost code: %v", err)
	}
}
