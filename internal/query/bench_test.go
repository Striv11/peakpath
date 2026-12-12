package query

import (
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

func benchTable(b *testing.B) *store.Table {
	t := store.NewTable()
	for i := 0; i < 50_000; i++ {
		e := store.Event{Time: 1_793_491_200_000 + int64(i)*40_000, User: "u" + string(rune('a'+i%26)) + string(rune('a'+(i/26)%26)) + string(rune('a'+(i/676)%26)), Name: []string{"signup", "view", "cart", "buy"}[i%4]}
		if err := t.Append(e); err != nil {
			b.Fatal(err)
		}
	}
	return t
}

func BenchmarkFunnel50k(b *testing.B) {
	t := benchTable(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Funnel(t, FunnelSpec{Steps: []string{"signup", "view", "cart", "buy"}, WindowMs: DayMs}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRetention50k(b *testing.B) {
	t := benchTable(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Retention(t, RetentionSpec{Days: 7}); err != nil {
			b.Fatal(err)
		}
	}
}
