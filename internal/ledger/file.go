package ledger

import (
	"bytes"
	"errors"
)

// A family file carries a family's whole ledger to a device the LAN does not reach, and is a copy off the device.
// The head has its own version, not magic: the file may be the only copy, so every later version must read it.
const (
	fileKind = "greedster-file/"
	fileHead = fileKind + "1\n" // also the box's context
)

// fileBody is not a syncMsg, which a later sync protocol may change.
type fileBody struct {
	Cells []Cell `json:"c"`
}

var ErrDamaged = errors.New("family file is damaged")

// IsFamilyFile reports whether data starts like a family file, any version.
func IsFamilyFile(data []byte) bool {
	return bytes.HasPrefix(data, []byte(fileKind))
}

// File returns the family's whole ledger as a family file. It opens its own result, so a ledger too big to load
// (ErrTooBig) fails here, not when the file is the only copy left.
func (n *Node) File() ([]byte, error) {
	// A family's only device leaves no mark: once it is lost, the mark would pass for a device that keeps the entries.
	if ds, err := n.Store.Devices(); err == nil && len(ds) > 0 {
		n.seen()
	}
	key, err := n.Store.fileKey()
	if err != nil {
		return nil, err
	}
	cells, err := n.Store.All()
	if err != nil {
		return nil, err
	}
	box, err := sealJSON(key, fileHead, fileBody{cells})
	if err != nil {
		return nil, err
	}
	if err := openJSON(key, fileHead, box, new(fileBody)); err != nil {
		return nil, err
	}
	return append([]byte(fileHead), box...), nil
}

// LoadFile merges a family file into the family it is sealed for, whichever is on screen, and counts the entries that
// changed. OnMerge stays quiet: it credits the news to a device on the LAN.
func (l *LAN) LoadFile(data []byte) (*Store, int, error) {
	box, ok := bytes.CutPrefix(data, []byte(fileHead))
	if !ok && IsFamilyFile(data) {
		return nil, 0, ErrOtherVersion
	}
	if !ok || len(box) < headerSize {
		return nil, 0, ErrDamaged
	}
	n, key, err := l.fileFor(box)
	if err != nil {
		return nil, 0, err
	}
	var body fileBody
	if err := openJSON(key, fileHead, box, &body); errors.Is(err, ErrTooBig) {
		return nil, 0, err
	} else if err != nil {
		return nil, 0, errors.Join(ErrDamaged, err)
	}
	before, err := n.Store.Entries()
	if err != nil {
		return nil, 0, err
	}
	changed, err := n.Store.Merge(body.Cells)
	if changed > 0 && n.OnChange != nil {
		n.OnChange()
	}
	if err != nil {
		return nil, 0, err
	}
	after, err := n.Store.Entries()
	return n.Store, differ(before, after), err
}

// fileFor returns the Node of the family a file's box is sealed for, and the key that opens it.
func (l *LAN) fileFor(box []byte) (*Node, []byte, error) {
	none := ErrOtherFamily
	for _, n := range l.Nodes() {
		key, err := n.Store.fileKey()
		if errors.Is(err, errNoKey) {
			continue
		}
		if errors.Is(err, ErrCodeLost) {
			none = err // it may be that family's
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if sealedFor(key, box) {
			return n, key, nil
		}
	}
	return nil, nil, none
}

// differ counts the entries added, edited or deleted between two lists.
func differ(before, after []Entry) int {
	was := map[string]Entry{}
	for _, e := range before {
		was[e.ID] = e
	}
	n := 0
	for _, e := range after {
		if old, ok := was[e.ID]; !ok || old != e {
			n++
		}
		delete(was, e.ID)
	}
	return n + len(was)
}
