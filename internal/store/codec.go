package store

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const magic = "PKP1"

// ErrCorrupt is returned when a segment cannot be decoded.
var ErrCorrupt = errors.New("corrupt segment")

// Encode serializes the table: magic, both dictionaries, then the row count
// followed by zigzag-delta-varint timestamps and varint dictionary ids.
func (t *Table) Encode() []byte {
	b := []byte(magic)
	for _, d := range []*Dict{t.udict, t.ndict} {
		b = binary.AppendUvarint(b, uint64(d.Len()))
		for _, s := range d.vals {
			b = binary.AppendUvarint(b, uint64(len(s)))
			b = append(b, s...)
		}
	}
	b = binary.AppendUvarint(b, uint64(len(t.times)))
	var prev int64
	for _, ts := range t.times {
		b = binary.AppendVarint(b, ts-prev)
		prev = ts
	}
	for _, u := range t.users {
		b = binary.AppendUvarint(b, uint64(u))
	}
	for _, n := range t.names {
		b = binary.AppendUvarint(b, uint64(n))
	}
	return b
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) uvarint() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.err = ErrCorrupt
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) varint() int64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.err = ErrCorrupt
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) str() string {
	n := r.uvarint()
	if r.err != nil {
		return ""
	}
	if n > uint64(len(r.b)) {
		r.err = ErrCorrupt
		return ""
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

func (r *reader) dict() *Dict {
	n := r.uvarint()
	d := NewDict()
	for i := uint64(0); i < n && r.err == nil; i++ {
		d.ID(r.str())
	}
	return d
}

// Decode parses a segment produced by Encode. Malformed input yields an
// error wrapping ErrCorrupt rather than a panic.
func Decode(b []byte) (*Table, error) {
	if len(b) < len(magic) || string(b[:len(magic)]) != magic {
		return nil, fmt.Errorf("%w: bad magic", ErrCorrupt)
	}
	r := &reader{b: b[len(magic):]}
	t := NewTable()
	t.udict, t.ndict = r.dict(), r.dict()
	n := r.uvarint()
	if r.err == nil && n > uint64(len(r.b)) { // each row needs >= 1 byte per column
		return nil, fmt.Errorf("%w: row count", ErrCorrupt)
	}
	t.times = make([]int64, 0, n)
	var prev int64
	for i := uint64(0); i < n && r.err == nil; i++ {
		prev += r.varint()
		if i > 0 && prev < t.times[i-1] {
			t.sorted = false
		}
		t.times = append(t.times, prev)
	}
	read := func(d *Dict) []uint32 {
		out := make([]uint32, 0, n)
		for i := uint64(0); i < n && r.err == nil; i++ {
			id := r.uvarint()
			if id >= uint64(d.Len()) {
				r.err = ErrCorrupt
				break
			}
			out = append(out, uint32(id))
		}
		return out
	}
	t.users = read(t.udict)
	t.names = read(t.ndict)
	if r.err != nil {
		return nil, fmt.Errorf("%w", r.err)
	}
	if len(r.b) != 0 {
		return nil, fmt.Errorf("%w: trailing bytes", ErrCorrupt)
	}
	return t, nil
}
