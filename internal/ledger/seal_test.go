package ledger

import (
	"bytes"
	"encoding/hex"
	"errors"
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

// TestCodeLost: a code sealed on another computer costs neither the start nor an entry. Its family takes a code typed again
// when it is the only one here. Beside others another family's code goes to a ledger of its own, never to those entries.
func TestCodeLost(t *testing.T) {
	const foreign = sealedMark + "b3RoZXIgY29tcHV0ZXI="
	granny := NewFamilyCode()
	dir := t.TempDir()
	h := must(OpenHome(dir))
	defer func() { h.Close() }()
	restart := func() {
		t.Helper()
		h.Close()
		h = must(OpenHome(dir))
	}
	add := func(code string) *Store {
		t.Helper()
		s, _, err := h.Add(code)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	lose := func(s *Store) {
		t.Helper()
		if err := errors.Join(s.Set("family", foreign), s.Set("was", foreign)); err != nil {
			t.Fatal(err)
		}
		restart()
	}

	lose(add(testCode))
	s := h.Opened()
	if key, err := s.Key(); key != nil || !errors.Is(err, ErrCodeLost) || must(s.Get("family")) != foreign {
		t.Errorf("the key is %x, %v; want ErrCodeLost, and the seal as it was: it may open at the next start", key, err)
	}
	mustSave(t, s, expense("Еда", 100))
	if add(testCode) != s || must(s.Family()) != testCode || len(h.Formers()) != 0 {
		t.Errorf("typed again, the code went to another ledger, or left %d former families", len(h.Formers()))
	}
	if _, err := s.SetFamily(otherCode); err != nil || len(h.Formers()) != 1 { // its old keys are still lost
		t.Errorf("a new code after that: %v, %d former families, want the one of the code before", err, len(h.Formers()))
	}

	lose(s)
	s = h.Ledgers[0]
	other := must(h.create())
	if _, err := other.SetFamily(testCode); err != nil {
		t.Fatal(err)
	}
	if h.Opened() != other {
		t.Error("a start opens the family with the lost code, though another has one")
	}
	third := add(granny)
	if third == s || third == other || len(h.Ledgers) != 3 {
		t.Errorf("a third family's code opened one of the two here, %d ledgers", len(h.Ledgers))
	}
	path := s.path
	lose(third) // joined and not synced yet: without entries it must not pass for a blank ledger
	if len(h.Ledgers) != 3 {
		t.Errorf("%d ledgers after a start, want all 3", len(h.Ledgers))
	}
	s = h.Ledgers[slices.IndexFunc(h.Ledgers, func(x *Store) bool { return x.path == path })]

	if err := h.Leave(s); err != nil {
		t.Fatal(err)
	}
	add(NewFamilyCode()) // a lost code among the families left does not stand in its way
	if err := h.ComeBack(s); err != nil || !slices.Contains(h.Ledgers, s) || len(must(s.Entries())) != 1 {
		t.Errorf("the family with the lost code came back with %v", err)
	}
}
