package store

import (
	"bufio"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
)

// maxRecord bounds a single WAL record so a corrupt length cannot trigger a huge allocation.
const maxRecord = 1 << 20

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// wal is an append-only log of events. Each record is
// [payload length u32][crc32c of payload u32][payload].
type wal struct {
	f    *os.File
	sync bool
}

func encodeEvent(e Event) []byte {
	b := binary.AppendVarint(nil, e.Time)
	b = binary.AppendUvarint(b, uint64(len(e.User)))
	b = append(b, e.User...)
	b = binary.AppendUvarint(b, uint64(len(e.Name)))
	return append(b, e.Name...)
}

func decodeEvent(b []byte) (Event, bool) {
	r := &reader{b: b}
	ts := r.varint()
	user := r.str()
	name := r.str()
	if r.err != nil || len(r.b) != 0 {
		return Event{}, false
	}
	return Event{Time: ts, User: user, Name: name}, true
}

// openWAL opens (creating if needed) the log at path, replays every intact
// record through fn, truncates any torn or corrupt tail, and positions the
// file for appending.
func openWAL(path string, sync bool, fn func(Event)) (*wal, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	good := replay(f, fn)
	if err := f.Truncate(good); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(good, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return &wal{f: f, sync: sync}, nil
}

// replay returns the byte offset just past the last intact record.
func replay(f *os.File, fn func(Event)) int64 {
	br := bufio.NewReader(f)
	var good int64
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return good // EOF or torn header
		}
		n := binary.LittleEndian.Uint32(hdr[:4])
		if n == 0 || n > maxRecord {
			return good
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(br, payload); err != nil {
			return good // torn payload
		}
		if crc32.Checksum(payload, crcTable) != binary.LittleEndian.Uint32(hdr[4:]) {
			return good
		}
		e, ok := decodeEvent(payload)
		if !ok || e.Validate() != nil {
			return good
		}
		fn(e)
		good += int64(8 + n)
	}
}

func (w *wal) append(e Event) error {
	p := encodeEvent(e)
	rec := make([]byte, 8, 8+len(p))
	binary.LittleEndian.PutUint32(rec[:4], uint32(len(p)))
	binary.LittleEndian.PutUint32(rec[4:], crc32.Checksum(p, crcTable))
	rec = append(rec, p...)
	if _, err := w.f.Write(rec); err != nil {
		return err
	}
	if w.sync {
		return w.f.Sync()
	}
	return nil
}

func (w *wal) close() error { return w.f.Close() }
