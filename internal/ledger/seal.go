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

// sealedMark starts a value of meta that protect sealed. In the clear neither a code nor a line of "was" has a colon.
const sealedMark = "dpapi:"

// setSecret is Set for what opens the family's data: sealed where the platform can, so a copy of the file taken off this
// device does not let its finder sync with the family. The seal is a part of the value, so one write changes both.
func (s *Store) setSecret(key, value string) error {
	if protect != nil && value != "" {
		box, err := protect([]byte(value))
		if err == nil {
			// Read back before the clear value goes: in the clear is better than lost.
			if back, err := unprotect(box); err == nil && bytes.Equal(back, []byte(value)) {
				value = sealedMark + base64.StdEncoding.EncodeToString(box)
			}
		}
	}
	return s.Set(key, value)
}

// secret reads what setSecret wrote, or a version before it. ErrCodeLost changes nothing here: the seal may open at the next start.
func (s *Store) secret(key string) (string, error) {
	v, err := s.Get(key)
	sealed, ok := strings.CutPrefix(v, sealedMark)
	if err != nil || !ok {
		return v, err
	}
	if unprotect == nil {
		return "", ErrCodeLost
	}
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

// code is Family for what goes on without the code: a lost one reads as none, as in a ledger back from a backup.
func (s *Store) code() (code string, lost bool, err error) {
	code, err = s.Family()
	if errors.Is(err, ErrCodeLost) {
		return "", true, nil
	}
	return code, false, err
}
