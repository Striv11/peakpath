package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// DB is a durable event store: appends go to a write-ahead log and an
// in-memory table; Flush turns the table into an immutable segment file.
type DB struct {
	mu      sync.RWMutex
	dir     string
	sync    bool
	segs    []*Table
	mem     *Table
	wal     *wal
	nextSeq int // sequence number of the next segment; also names the live WAL
}

// Options configures Open.
type Options struct {
	// SyncWrites fsyncs the WAL after every append.
	SyncWrites bool
}

func segPath(dir string, seq int) string { return filepath.Join(dir, fmt.Sprintf("seg-%06d.pkp", seq)) }
func walPath(dir string, seq int) string { return filepath.Join(dir, fmt.Sprintf("wal-%06d.log", seq)) }

func parseSeq(name, prefix, suffix string) (int, bool) {
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(name[len(prefix) : len(name)-len(suffix)])
	return n, err == nil && n >= 0
}

// Open loads all segments in dir, replays the live WAL (dropping a torn tail)
// and returns a ready DB. A WAL whose sequence is not newer than the newest
// segment was already flushed (crash between rename and cleanup) and is discarded.
func Open(dir string, opt Options) (*DB, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var segSeqs, walSeqs []int
	for _, e := range entries {
		if n, ok := parseSeq(e.Name(), "seg-", ".pkp"); ok {
			segSeqs = append(segSeqs, n)
		} else if n, ok := parseSeq(e.Name(), "wal-", ".log"); ok {
			walSeqs = append(walSeqs, n)
		} else if strings.HasSuffix(e.Name(), ".tmp") {
			os.Remove(filepath.Join(dir, e.Name())) // unfinished flush
		}
	}
	sort.Ints(segSeqs)
	sort.Ints(walSeqs)
	db := &DB{dir: dir, sync: opt.SyncWrites, mem: NewTable()}
	for _, s := range segSeqs {
		b, err := os.ReadFile(segPath(dir, s))
		if err != nil {
			return nil, err
		}
		t, err := Decode(b)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", s, err)
		}
		db.segs = append(db.segs, t)
		db.nextSeq = s + 1
	}
	live := -1
	for _, w := range walSeqs {
		if w < db.nextSeq {
			os.Remove(walPath(dir, w))
			continue
		}
		if live >= 0 {
			return nil, fmt.Errorf("multiple live WALs in %s", dir)
		}
		live = w
	}
	if live < 0 {
		live = db.nextSeq
	}
	db.nextSeq = live
	db.wal, err = openWAL(walPath(dir, live), opt.SyncWrites, func(e Event) { db.mem.Append(e) })
	if err != nil {
		return nil, err
	}
	return db, nil
}

// Append validates e, logs it durably and adds it to the memtable.
func (db *DB) Append(e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.wal == nil {
		return errors.New("db closed")
	}
	if err := db.wal.append(e); err != nil {
		return err
	}
	return db.mem.Append(e)
}

// Flush writes the memtable as a new segment (temp file, fsync, atomic rename)
// and starts a fresh WAL. It is a no-op when the memtable is empty.
func (db *DB) Flush() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.wal == nil {
		return errors.New("db closed")
	}
	if db.mem.Len() == 0 {
		return nil
	}
	seq := db.nextSeq
	tmp := segPath(db.dir, seq) + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(db.mem.Encode()); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, segPath(db.dir, seq)); err != nil {
		return err
	}
	syncDir(db.dir)
	// The segment is durable; from here a crash only leaves a stale WAL,
	// which Open discards.
	nw, err := openWAL(walPath(db.dir, seq+1), db.sync, func(Event) {})
	if err != nil {
		return err
	}
	old := db.wal
	db.wal = nw
	old.close()
	os.Remove(walPath(db.dir, seq))
	db.segs = append(db.segs, db.mem)
	db.mem = NewTable()
	db.nextSeq = seq + 1
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// Len is the total number of stored events.
func (db *DB) Len() int {
	db.mu.RLock()
	defer db.mu.RUnlock()
	n := db.mem.Len()
	for _, s := range db.segs {
		n += s.Len()
	}
	return n
}

// Scan visits matching events: segments oldest first, then the memtable.
// fn must not call back into db.
func (db *DB) Scan(f Filter, fn func(Event) bool) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	stop := false
	wrap := func(e Event) bool {
		if !fn(e) {
			stop = true
			return false
		}
		return true
	}
	for _, s := range db.segs {
		s.Scan(f, wrap)
		if stop {
			return
		}
	}
	db.mem.Scan(f, wrap)
}

// Close closes the WAL. Unflushed events remain recoverable from it.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.wal == nil {
		return nil
	}
	err := db.wal.close()
	db.wal = nil
	return err
}
