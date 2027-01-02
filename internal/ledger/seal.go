package ledger

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// ErrCodeLost: the family code is here, but sealed for another device or account, or its keys there are gone. Typing it
// again is the way out: the entries are not sealed, and the family's other devices show the code.
var ErrCodeLost = errors.New("the family code does not open on this device")

// sealedMark starts a value of meta that protect sealed, then come codeEnd and, after a colon, the seal. In the clear neither
// a code nor a line of "was" has a colon.
const sealedMark = "dpapi:"

// codeEnd is the last four letters of a code: they tell families apart on screen, and whose code is typed in place of a lost
// one. They are of the code's checksum alone, so they give none of the secret away.
func codeEnd(code string) string { return code[strings.LastIndex(code, "-")+1:] }

// setSecret is Set for what opens the family's data: sealed where the platform can, so a copy of the file taken off this
// device does not let its finder sync with the family. The seal is a part of the value, so one write changes both.
func (s *Store) setSecret(key, value string) error {
	if protect != nil && value != "" {
		box, err := protect([]byte(value))
		if err == nil {
			// Read back before the clear value goes: in the clear is better than lost.
			if back, err := unprotect(box); err == nil && bytes.Equal(back, []byte(value)) {
				end := ""
				if key == "family" {
					end = codeEnd(value)
				}
				value = sealedMark + end + ":" + base64.StdEncoding.EncodeToString(box)
			}
		}
	}
	return s.Set(key, value)
}

// secret reads what setSecret wrote, or a version before it. ErrCodeLost changes nothing here: the seal may open at the next start.
func (s *Store) secret(key string) (string, error) {
	v, err := s.Get(key)
	if err != nil {
		return "", err
	}
	return unsealed(v)
}

// unsealed opens v, a value of meta that setSecret wrote.
func unsealed(v string) (string, error) {
	sealed, ok := strings.CutPrefix(v, sealedMark)
	if !ok {
		return v, nil
	}
	if unprotect == nil {
		return "", ErrCodeLost
	}
	_, sealed, _ = strings.Cut(sealed, ":")
	box, err := base64.StdEncoding.DecodeString(sealed)
	if err == nil {
		box, err = unprotect(box)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCodeLost, err)
	}
	return string(box), nil
}

// sealCodes seals what a version before setSecret left in the clear. The next Open tries again what failed.
func (s *Store) sealCodes() {
	for _, key := range []string{"family", "was"} {
		if v, err := s.Get(key); protect != nil && err == nil && v != "" && !strings.HasPrefix(v, sealedMark) {
			_ = s.setSecret(key, v)
		}
	}
}

// code is Family for what goes on without the code: a lost one reads as none, as in a ledger back from a backup without one.
func (s *Store) code() (code string, lost bool, err error) {
	code, err = s.Family()
	if errors.Is(err, ErrCodeLost) {
		return "", true, nil
	}
	return code, false, err
}

// CodeEnd returns the last four letters of the family's code, of a lost one too, or "" without a code.
func (s *Store) CodeEnd() (string, error) {
	v, err := s.Get("family")
	if sealed, ok := strings.CutPrefix(v, sealedMark); ok {
		end, _, _ := strings.Cut(sealed, ":")
		return end, err
	}
	return codeEnd(v), err
}

// HasCode reports whether code, in canonical form, is the family's. A lost one is told by its end: one other code in a million
// passes for it.
func (s *Store) HasCode(code string) (bool, error) {
	c, lost, err := s.code()
	if !lost || err != nil {
		return err == nil && c == code, err
	}
	end, err := s.CodeEnd()
	return end == codeEnd(code), err
}
