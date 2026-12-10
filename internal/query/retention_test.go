package query

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

func at(day int64, hour int64) int64 { return day*DayMs + hour*3_600_000 }

func rev(user, name string, ms int64) store.Event {
	return store.Event{Time: ms, User: user, Name: name}
}

// Fixture (day numbers are UTC days since epoch, base 20000):
//
//	a: d0, d1, d3        cohort d0
//	b: d0 (twice)        cohort d0, only day 0
//	c: d0, d2            cohort d0
//	e: d1, d2            cohort d1
//	f: d1 23:59, d2 00:00 cohort d1; crosses midnight so returns on d+1
func retFixture(t *testing.T) *store.Table {
	const b = 20000
	return table(t,
		rev("a", "x", at(b, 1)), rev("a", "x", at(b+1, 5)), rev("a", "y", at(b+3, 9)),
		rev("b", "x", at(b, 2)), rev("b", "x", at(b, 20)),
		rev("c", "x", at(b, 3)), rev("c", "x", at(b+2, 3)),
		rev("e", "x", at(b+1, 1)), rev("e", "x", at(b+2, 1)),
		rev("f", "x", at(b+1, 23)+59*60_000), rev("f", "x", at(b+2, 0)),
	)
}

func TestRetentionMatrix(t *testing.T) {
	got, err := Retention(retFixture(t), RetentionSpec{Days: 3})
	if err != nil {
		t.Fatal(err)
	}
	want := []Cohort{
		{Day: 20000 * DayMs, Size: 3, Retained: []int{3, 1, 1, 1}, Rates: []float64{1, 1.0 / 3, 1.0 / 3, 1.0 / 3}},
		{Day: 20001 * DayMs, Size: 2, Retained: []int{2, 2, 0, 0}, Rates: []float64{1, 1, 0, 0}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestRetentionEventFilter(t *testing.T) {
	// Only "y" events count: a is the sole user, first seen d3.
	got, _ := Retention(retFixture(t), RetentionSpec{Days: 1, Event: "y"})
	if len(got) != 1 || got[0].Day != 20003*DayMs || got[0].Size != 1 || !reflect.DeepEqual(got[0].Retained, []int{1, 0}) {
		t.Fatalf("got %+v", got)
	}
}

func TestRetentionRangeUsesGlobalFirstSeen(t *testing.T) {
	// From d1: a, b, c first appeared on d0, so they are not new users on d1
	// even though they are active then. Only e and f form the cohort.
	got, _ := Retention(retFixture(t), RetentionSpec{Days: 2, From: 20001 * DayMs})
	if len(got) != 1 || got[0].Size != 2 {
		t.Fatalf("got %+v", got)
	}
	// To is exclusive: To = d1 midnight keeps only the d0 cohort.
	got, _ = Retention(retFixture(t), RetentionSpec{Days: 2, To: 20001 * DayMs})
	if len(got) != 1 || got[0].Size != 3 {
		t.Fatalf("got %+v", got)
	}
}

func TestRetentionEdges(t *testing.T) {
	// Empty table and empty range give an empty, non-nil result.
	got, err := Retention(table(t), RetentionSpec{Days: 7})
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: %v %v", got, err)
	}
	got, _ = Retention(retFixture(t), RetentionSpec{Days: 7, From: at(30000, 0)})
	if got == nil || len(got) != 0 {
		t.Fatalf("empty range: %v", got)
	}
	// Single user, single event.
	got, _ = Retention(table(t, rev("solo", "x", at(5, 0))), RetentionSpec{Days: 2})
	if len(got) != 1 || got[0].Size != 1 || !reflect.DeepEqual(got[0].Retained, []int{1, 0, 0}) || got[0].Rates[0] != 1 {
		t.Fatalf("single user: %+v", got)
	}
}

func TestRetentionUTCBoundary(t *testing.T) {
	// 23:59:59.999 and 00:00:00.000 are on different UTC days.
	tb := table(t, rev("u", "x", 10*DayMs-1), rev("u", "x", 10*DayMs))
	got, _ := Retention(tb, RetentionSpec{Days: 1})
	if len(got) != 1 || got[0].Day != 9*DayMs || !reflect.DeepEqual(got[0].Retained, []int{1, 1}) {
		t.Fatalf("got %+v", got)
	}
}

func TestRetentionOutOfOrderStorage(t *testing.T) {
	// The later event is stored first; first-seen must still be the earliest.
	tb := table(t, rev("u", "x", at(11, 0)), rev("u", "x", at(10, 0)))
	got, _ := Retention(tb, RetentionSpec{Days: 1})
	if len(got) != 1 || got[0].Day != 10*DayMs || !reflect.DeepEqual(got[0].Retained, []int{1, 1}) {
		t.Fatalf("got %+v", got)
	}
}

func TestRetentionBadSpec(t *testing.T) {
	for _, s := range []RetentionSpec{{Days: 0}, {Days: MaxRetentionDays + 1}, {Days: 1, From: -1}, {Days: 1, To: -1}} {
		if _, err := Retention(table(t), s); !errors.Is(err, ErrSpec) {
			t.Errorf("%+v: err = %v", s, err)
		}
	}
}
