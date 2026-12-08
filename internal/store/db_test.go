package store

import (
	"os"
	"path/filepath"
	"testing"
)

func ev(i int) Event {
	return Event{Time: int64(1000 + i), User: "u" + string(rune('a'+i%7)), Name: "n" + string(rune('a'+i%3))}
}

func fillDB(t *testing.T, db *DB, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		if err := db.Append(ev(i)); err != nil {
			t.Fatal(err)
		}
	}
}

func collect(db *DB) []Event {
	var out []Event
	db.Scan(Filter{}, func(e Event) bool { out = append(out, e); return true })
	return out
}

func open(t *testing.T, dir string) *DB {
	t.Helper()
	db, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestReopenRecoversWAL(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 50)
	db.Close()
	db = open(t, dir)
	defer db.Close()
	got := collect(db)
	if len(got) != 50 {
		t.Fatalf("got %d events, want 50", len(got))
	}
	for i, e := range got {
		if e != ev(i) {
			t.Fatalf("event %d = %+v", i, e)
		}
	}
}

func TestFlushAndReopen(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 30)
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	fillDB(t, db, 30, 45)
	db.Close()
	db = open(t, dir)
	defer db.Close()
	if db.Len() != 45 {
		t.Fatalf("Len = %d, want 45", db.Len())
	}
	if n := len(collect(db)); n != 45 {
		t.Fatalf("scan = %d", n)
	}
	// flushing again and an empty flush both work
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	if db.Len() != 45 {
		t.Fatal("len changed by flush")
	}
}

// Every possible torn WAL tail must recover exactly the fully written prefix.
func TestTornWALTailEveryOffset(t *testing.T) {
	src := t.TempDir()
	db := open(t, src)
	fillDB(t, db, 0, 10)
	db.Close()
	full, err := os.ReadFile(walPath(src, 0))
	if err != nil {
		t.Fatal(err)
	}
	// record boundaries
	var bounds []int
	off := 0
	for off < len(full) {
		n := int(full[off]) | int(full[off+1])<<8 | int(full[off+2])<<16 | int(full[off+3])<<24
		off += 8 + n
		bounds = append(bounds, off)
	}
	for cut := 0; cut <= len(full); cut++ {
		want := 0
		for _, b := range bounds {
			if b <= cut {
				want++
			}
		}
		dir := t.TempDir()
		os.WriteFile(walPath(dir, 0), full[:cut], 0o644)
		db := open(t, dir)
		if db.Len() != want {
			t.Fatalf("cut %d: recovered %d, want %d", cut, db.Len(), want)
		}
		// the DB must stay writable and the new event must survive another reopen
		if err := db.Append(ev(99)); err != nil {
			t.Fatal(err)
		}
		db.Close()
		db = open(t, dir)
		if db.Len() != want+1 {
			t.Fatalf("cut %d: after append+reopen %d, want %d", cut, db.Len(), want+1)
		}
		db.Close()
	}
}

func TestCorruptWALRecordStopsReplay(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 10)
	db.Close()
	p := walPath(dir, 0)
	b, _ := os.ReadFile(p)
	b[len(b)/2] ^= 0xff // flip a byte mid-log
	os.WriteFile(p, b, 0o644)
	db = open(t, dir)
	defer db.Close()
	if n := db.Len(); n >= 10 || n == 0 {
		t.Fatalf("recovered %d events, want a strict nonzero prefix", n)
	}
	for i, e := range collect(db) {
		if e != ev(i) {
			t.Fatalf("event %d corrupted: %+v", i, e)
		}
	}
}

// Crash after the segment rename but before the old WAL was removed must not duplicate events.
func TestCrashBetweenSegmentAndWALCleanup(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 20)
	walBytes, _ := os.ReadFile(walPath(dir, 0))
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	os.WriteFile(walPath(dir, 0), walBytes, 0o644) // resurrect the stale WAL
	db = open(t, dir)
	defer db.Close()
	if db.Len() != 20 {
		t.Fatalf("Len = %d, want 20 (no duplicates)", db.Len())
	}
	if _, err := os.Stat(walPath(dir, 0)); !os.IsNotExist(err) {
		t.Fatal("stale WAL not removed")
	}
}

func TestUnfinishedFlushTempIgnored(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 5)
	db.Close()
	os.WriteFile(segPath(dir, 0)+".tmp", []byte("garbage"), 0o644)
	db = open(t, dir)
	defer db.Close()
	if db.Len() != 5 {
		t.Fatalf("Len = %d", db.Len())
	}
	if _, err := os.Stat(segPath(dir, 0) + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp not cleaned")
	}
}

func TestCorruptSegmentFailsOpen(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	fillDB(t, db, 0, 5)
	db.Flush()
	db.Close()
	p := filepath.Join(dir, "seg-000000.pkp")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, b[:len(b)-3], 0o644)
	if _, err := Open(dir, Options{}); err == nil {
		t.Fatal("expected error for truncated segment")
	}
}

func TestInvalidEventNotLogged(t *testing.T) {
	dir := t.TempDir()
	db := open(t, dir)
	if err := db.Append(Event{}); err == nil {
		t.Fatal("expected error")
	}
	db.Close()
	if err := db.Append(ev(1)); err == nil {
		t.Fatal("append after close should fail")
	}
	db = open(t, dir)
	defer db.Close()
	if db.Len() != 0 {
		t.Fatal("invalid event persisted")
	}
}

func TestScanFilterAcrossSegmentsAndMemtable(t *testing.T) {
	db := open(t, t.TempDir())
	defer db.Close()
	fillDB(t, db, 0, 20)
	db.Flush()
	fillDB(t, db, 20, 40)
	f := Filter{From: 1010, To: 1030, Names: []string{"na"}}
	want := 0
	for i := 10; i < 30; i++ {
		if ev(i).Name == "na" {
			want++
		}
	}
	n := 0
	db.Scan(f, func(Event) bool { n++; return true })
	if n != want {
		t.Fatalf("got %d want %d", n, want)
	}
	n = 0
	db.Scan(Filter{}, func(Event) bool { n++; return n < 3 })
	if n != 3 {
		t.Fatalf("early stop failed: %d", n)
	}
}
