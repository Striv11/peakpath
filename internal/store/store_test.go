package store

import (
	"errors"
	"fmt"
	"testing"
)

func fill(t *testing.T, n int) *Table {
	t.Helper()
	tb := NewTable()
	for i := 0; i < n; i++ {
		e := Event{Time: int64(1000 + i*10), User: fmt.Sprintf("u%d", i%7), Name: []string{"view", "signup", "buy"}[i%3]}
		if err := tb.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	return tb
}

func TestAppendValidation(t *testing.T) {
	tb := NewTable()
	for _, e := range []Event{{0, "u", "n"}, {1, "", "n"}, {1, "u", ""}} {
		if err := tb.Append(e); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want ErrInvalid, got %v", e, err)
		}
	}
	if tb.Len() != 0 {
		t.Fatal("invalid events stored")
	}
}

func TestScanFilter(t *testing.T) {
	tb := fill(t, 30)
	if got := tb.Count(Filter{}); got != 30 {
		t.Fatalf("all: %d", got)
	}
	if got := tb.Count(Filter{Names: []string{"buy"}}); got != 10 {
		t.Fatalf("buy: %d", got)
	}
	if got := tb.Count(Filter{Names: []string{"nope"}}); got != 0 {
		t.Fatalf("unknown name: %d", got)
	}
	// times 1000..1290; [1100,1200) holds 10 events
	if got := tb.Count(Filter{From: 1100, To: 1200}); got != 10 {
		t.Fatalf("range: %d", got)
	}
}

func TestScanUnsortedAndEarlyStop(t *testing.T) {
	tb := NewTable()
	for _, ts := range []int64{50, 10, 30} {
		_ = tb.Append(Event{ts, "u", "e"})
	}
	if got := tb.Count(Filter{From: 20, To: 60}); got != 2 {
		t.Fatalf("unsorted range: %d", got)
	}
	n := 0
	tb.Scan(Filter{}, func(Event) bool { n++; return false })
	if n != 1 {
		t.Fatalf("early stop: %d", n)
	}
}

func TestRoundTrip(t *testing.T) {
	tb := fill(t, 100)
	got, err := Decode(tb.Encode())
	if err != nil {
		t.Fatal(err)
	}
	var a, b []Event
	tb.Scan(Filter{}, func(e Event) bool { a = append(a, e); return true })
	got.Scan(Filter{}, func(e Event) bool { b = append(b, e); return true })
	if len(a) != len(b) {
		t.Fatalf("len %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("row %d: %+v vs %+v", i, a[i], b[i])
		}
	}
}

func TestDecodeCorrupt(t *testing.T) {
	enc := fill(t, 20).Encode()
	for i := 0; i < len(enc); i++ { // every truncation must error, never panic
		if _, err := Decode(enc[:i]); err == nil {
			t.Fatalf("truncation at %d accepted", i)
		}
	}
	if _, err := Decode(append(enc, 0)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("trailing byte: %v", err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(fill(&testing.T{}, 5).Encode())
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = Decode(b) })
}

func TestCompression(t *testing.T) {
	tb := fill(t, 10000)
	raw := tb.Len() * (8 + 8 + 8) // naive: int64 time + two string-ish refs
	if enc := len(tb.Encode()); enc*3 > raw {
		t.Fatalf("encoded %d bytes, want < %d", enc, raw/3)
	}
}
