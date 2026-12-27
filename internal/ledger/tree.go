package ledger

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// For sync a ledger's cells form a tree. The root holds every cell; its 256 children hold the cells whose
// sha256(entity) starts with that byte, so all cells of one entry share a child. Two devices compare prints
// from the root down and send each other only the cells under children that differ.
// Two levels do: with 260 000 cells (37 500 entries) a child that differs is ~1 000 cells, 16 KB sealed. Deeper
// prints would not speed a sync up, as its time goes into reading the cells (eachCell).

// node is what a print is made of: the sum of the hashes of a node's cells and their count. A sum, not a hash
// of a list: order does not matter, and a cell can be added or taken out without reading the others.
type node struct {
	sum   [32]byte // big-endian, mod 2^256
	count uint64
}

func (n *node) add(sum [32]byte, count uint64) {
	carry := 0
	for i := len(n.sum) - 1; i >= 0; i-- {
		s := int(n.sum[i]) + int(sum[i]) + carry
		n.sum[i], carry = byte(s), s>>8
	}
	n.count += count
}

// print is how devices compare a node: 128 bits, so two different sets of cells never meet by chance.
func (n node) print() []byte {
	h := sha256.Sum256(binary.BigEndian.AppendUint64(n.sum[:], n.count))
	return h[:16]
}

// hash covers every part of a cell, each length-prefixed so no two cells encode the same.
func (c Cell) hash() [32]byte {
	var b []byte
	for _, s := range []string{c.Entity, c.Field, c.Value, c.Device} {
		b = append(binary.AppendUvarint(b, uint64(len(s))), s...)
	}
	return sha256.Sum256(binary.BigEndian.AppendUint64(b, uint64(c.TS)))
}

func root(children [256]node) node {
	var r node
	for _, c := range children {
		r.add(c.sum, c.count)
	}
	return r
}

// children returns the root's children, read from the cells once per change of them.
func (s *Store) children() ([256]node, error) {
	s.tree.Lock()
	defer s.tree.Unlock()
	var out [256]node
	now, err := s.version()
	if err != nil {
		return out, err
	}
	if s.tree.ok && s.tree.of == now {
		return s.tree.children, nil
	}
	err = s.eachCell(func(c Cell, at []byte) {
		out[at[0]].add(c.hash(), 1)
	})
	if err != nil {
		return out, err
	}
	s.tree.children, s.tree.of, s.tree.ok = out, now, true
	return out, nil
}

// cellsUnder returns the cells under the nodes named by hex prefixes of sha256(entity).
func (s *Store) cellsUnder(nodes []string) ([]Cell, error) {
	var out []Cell
	err := s.eachCell(func(c Cell, at []byte) {
		h := hex.EncodeToString(at)
		for _, n := range nodes {
			if strings.HasPrefix(h, n) {
				out = append(out, c)
				return
			}
		}
	})
	return out, err
}

// eachCell calls f with every cell and sha256 of its entity. f must not use the store: the rows hold its one connection.
func (s *Store) eachCell(f func(c Cell, at []byte)) error {
	rows, err := s.db.Query(`SELECT entity, field, value, ts, device FROM cells ORDER BY entity, field`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var c Cell
	var at [32]byte
	entity := ""
	for rows.Next() {
		if err := rows.Scan(&c.Entity, &c.Field, &c.Value, &c.TS, &c.Device); err != nil {
			return err
		}
		if c.Entity != entity || entity == "" { // cells come by entity: one hash for all of an entry's cells
			entity, at = c.Entity, sha256.Sum256([]byte(c.Entity))
		}
		f(c, at[:])
	}
	return rows.Err()
}
