package ledger

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestFamilyCode(t *testing.T) {
	code := NewFamilyCode()
	if len(code) != 56+13 || code == NewFamilyCode() {
		t.Fatalf("NewFamilyCode() = %q: want 14 groups of 4, different every time", code)
	}
	// Pasted from a messenger: lower case, spaces and a line break instead of dashes.
	messy := strings.ToLower(strings.ReplaceAll(code, "-", " ")[:30] + "\n" + strings.ReplaceAll(code, "-", " ")[30:])
	if got, err := CleanFamilyCode(messy); err != nil || got != code {
		t.Fatalf("CleanFamilyCode(%q) = %q, %v; want %q", messy, got, err, code)
	}
	typo := strings.Replace(testCode, "MJJW", "MJJV", 1) // one letter off; a fixed code, so the checksum verdict is too
	for _, bad := range []string{"", "family password", testCode[:len(testCode)-5], typo, testCode + "-AAAA"} {
		if _, err := CleanFamilyCode(bad); !errors.Is(err, ErrBadFamilyCode) {
			t.Errorf("CleanFamilyCode(%q) = %v, want ErrBadFamilyCode", bad, err)
		}
	}
}

func TestBox(t *testing.T) {
	key, other := testKey(), must(lanKey(otherCode))
	plain := []byte(`[{"e":"x","f":"amount","v":"150000"}]`)
	box, err := sealBox(key, "lan", plain)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := sealBox(key, "lan", plain); bytes.Equal(box, again) {
		t.Fatal("two boxes of the same data are equal: salt or nonce is not random")
	}
	if bytes.Contains(box, []byte("amount")) {
		t.Fatal("plaintext visible in the box")
	}
	if got, err := openBox(key, "lan", box); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("openBox = %q, %v", got, err)
	}
	if _, err := openBox(other, "lan", box); err == nil {
		t.Error("opened with another family's key")
	}
	if _, err := openBox(key, "nostr", box); err == nil {
		t.Error("opened in another context: the context is not bound")
	}
	for i := range box { // every byte counts: version, salt, commitment, nonce, ciphertext and tag
		bad := bytes.Clone(box)
		bad[i] ^= 1
		if _, err := openBox(key, "lan", bad); err == nil {
			t.Fatalf("opened with byte %d flipped", i)
		}
	}
	for _, short := range [][]byte{nil, box[:headerSize], box[:len(box)-1]} {
		if _, err := openBox(key, "lan", short); err == nil {
			t.Errorf("opened a %d-byte box", len(short))
		}
	}
}

// TestPadme: the padded length is all an observer sees, so it must take few values and cost little.
func TestPadme(t *testing.T) {
	sizes := map[int]bool{}
	for n := 0; n < 200_000; n += 1 + n/1000 { // a step far below what padding rounds to; every size takes over a minute under -race
		p := pad(bytes.Repeat([]byte{1}, n))
		if over := float64(len(p)-n-1) / float64(n+1); over > 0.12 {
			t.Fatalf("pad(%d bytes) = %d: %.0f%% overhead", n, len(p), over*100)
		}
		if got, err := unpad(p); err != nil || len(got) != n {
			t.Fatalf("unpad(pad(%d bytes)) = %d bytes, %v", n, len(got), err)
		}
		if n >= 1000 {
			sizes[len(p)] = true
		}
	}
	if len(sizes) > 1000 {
		t.Errorf("%d distinct padded sizes for 1 KB–200 KB: padding hides little", len(sizes))
	}
	for _, bad := range [][]byte{nil, {0, 0}, {1, 2}} {
		if _, err := unpad(bad); err == nil {
			t.Errorf("unpad(%v) accepted", bad)
		}
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
