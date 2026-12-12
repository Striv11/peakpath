package store

import (
	"fmt"
	"testing"
)

func benchEvents(n int) []Event {
	evs := make([]Event, n)
	for i := range evs {
		evs[i] = Event{Time: 1_793_491_200_000 + int64(i)*50, User: fmt.Sprintf("user-%05d", i%5000), Name: []string{"signup", "view", "cart", "buy"}[i%4]}
	}
	return evs
}

func BenchmarkTableAppend(b *testing.B) {
	evs := benchEvents(b.N)
	t := NewTable()
	b.ResetTimer()
	for _, e := range evs {
		if err := t.Append(e); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDBAppendWAL(b *testing.B) {
	evs := benchEvents(b.N)
	db, err := Open(b.TempDir(), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	b.ResetTimer()
	for _, e := range evs {
		if err := db.Append(e); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkScan100k(b *testing.B) {
	t := NewTable()
	evs := benchEvents(100_000)
	for _, e := range evs {
		if err := t.Append(e); err != nil {
			b.Fatal(err)
		}
	}
	lo, hi := evs[40_000].Time, evs[50_000].Time
	b.Run("time-range-10pct", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			n := 0
			t.Scan(Filter{From: lo, To: hi}, func(Event) bool { n++; return true })
		}
	})
	b.Run("full", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			n := 0
			t.Scan(Filter{}, func(Event) bool { n++; return true })
		}
	})
}
