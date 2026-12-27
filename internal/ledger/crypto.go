package ledger

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"math/bits"
	"slices"
	"strings"
)

// A family code is the one secret a family shares. It is 256 random bits, so guessing it is hopeless
// even for someone holding the ciphertext forever, plus a 24-bit checksum that catches a typo.
// People copy it as 56 base32 letters in groups of four.
const (
	rootSize     = 32
	checksumSize = 3
)

// ErrBadFamilyCode: the text is not a whole family code, or a letter in it is wrong.
var ErrBadFamilyCode = errors.New("not a family code")

// NewFamilyCode makes the code of a new family.
func NewFamilyCode() string {
	root := make([]byte, rootSize)
	_, _ = rand.Read(root) // never fails since Go 1.24
	return formatCode(root)
}

// CleanFamilyCode reads a code as typed or pasted (any case, spaces, dashes, line breaks) and returns it in canonical form.
func CleanFamilyCode(s string) (string, error) {
	root, err := parseCode(s)
	if err != nil {
		return "", err
	}
	return formatCode(root), nil
}

func formatCode(root []byte) string {
	sum := sha256.Sum256(root)
	s := base32.StdEncoding.EncodeToString(slices.Concat(root, sum[:checksumSize]))
	var b strings.Builder
	for i := 0; i < len(s); i += 4 {
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(s[i : i+4])
	}
	return b.String()
}

func parseCode(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if 'a' <= r && r <= 'z' {
			r -= 'a' - 'A'
		}
		if 'A' <= r && r <= 'Z' || '2' <= r && r <= '7' {
			return r
		}
		return -1 // separators; a mistyped 0, 1, 8 or 9 then fails on length
	}, s)
	b, err := base32.StdEncoding.DecodeString(s)
	if err != nil || len(b) != rootSize+checksumSize {
		return nil, ErrBadFamilyCode
	}
	sum := sha256.Sum256(b[:rootSize])
	if !bytes.Equal(sum[:checksumSize], b[rootSize:]) {
		return nil, ErrBadFamilyCode
	}
	return b[:rootSize], nil
}

// lanKey is the LAN sync key of a family. Every use of the code gets its own HKDF label, so no key serves two purposes
// and a later cloud key reveals nothing about this one.
func lanKey(code string) ([]byte, error) { return familyKey(code, "greedster/3 lan") }

// fileKey is the key of a family's files. Under lanKey a file's header would show whoever holds the file which
// devices on a LAN are the family's: only those would not refuse it.
func fileKey(code string) ([]byte, error) { return familyKey(code, "greedster-file/1") }

func familyKey(code, label string) ([]byte, error) {
	root, err := parseCode(code)
	if err != nil {
		return nil, err
	}
	return hkdf.Key(sha256.New, root, nil, label, 32)
}

const (
	boxVersion = 1
	saltSize   = 32
	commitSize = 32
	headerSize = 1 + saltSize + commitSize
)

var errBadBox = errors.New("cannot open: another key, or damaged")

// sealBox encrypts plain under a family key for one context ("lan", "lan farewell", fileHead):
//
//	box = version ‖ salt ‖ commitment ‖ nonce ‖ AES-256-GCM(Padmé-padded plain, aad = version ‖ salt ‖ commitment ‖ context)
//
// Each box gets its own AES key and key commitment, both derived by HKDF from a random 256-bit salt, as the
// AWS Encryption SDK does: no nonce budget to track (SP 800-38D allows 2^32 random nonces per key), and a box
// opens under one key only, so it cannot be built to test many keys at once.
func sealBox(key []byte, context string, plain []byte) ([]byte, error) {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails since Go 1.24
	gcm, commit, err := boxKey(key, salt)
	if err != nil {
		return nil, err
	}
	header := slices.Concat([]byte{boxVersion}, salt, commit)
	return gcm.Seal(header, nil, pad(plain), slices.Concat(header, []byte(context))), nil
}

func openBox(key []byte, context string, box []byte) ([]byte, error) {
	if !sealedFor(key, box) {
		return nil, errBadBox
	}
	header := box[:headerSize]
	gcm, _, err := boxKey(key, header[1:1+saltSize])
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nil, box[headerSize:], slices.Concat(header, []byte(context)))
	if err != nil {
		return nil, errBadBox
	}
	return unpad(plain)
}

// sealedFor checks a box's header against key: its commitment proves the key without reading the rest,
// so a server can turn a stranger away before taking the body. A replayed header passes; openBox still authenticates it all.
func sealedFor(key, box []byte) bool {
	if len(box) < headerSize || box[0] != boxVersion {
		return false
	}
	_, commit, err := boxKey(key, box[1:1+saltSize])
	return err == nil && subtle.ConstantTimeCompare(commit, box[1+saltSize:headerSize]) == 1
}

func boxKey(key, salt []byte) (cipher.AEAD, []byte, error) {
	k, err := hkdf.Key(sha256.New, key, salt, "greedster/3 box", 32+commitSize)
	if err != nil {
		return nil, nil, err
	}
	block, err := aes.NewCipher(k[:32])
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	return gcm, k[32:], err
}

// pad appends 0x80 and zeros up to the Padmé length (Nikitin et al., PoPETs 2019): under 12% overhead,
// and the padded length tells only O(log log n) bits of the real one.
func pad(b []byte) []byte {
	n := len(b) + 1
	e := bits.Len(uint(n)) - 1
	mask := 1<<max(e-bits.Len(uint(e)), 0) - 1
	out := make([]byte, (n+mask)&^mask)
	copy(out, b)
	out[len(b)] = 0x80
	return out
}

func unpad(b []byte) ([]byte, error) {
	end := len(bytes.TrimRight(b, "\x00"))
	if end == 0 || b[end-1] != 0x80 {
		return nil, errBadBox
	}
	return b[:end-1], nil
}
