// Package store implements peakpath's in-memory columnar event table.
package store

import (
	"errors"
	"sort"
)

// Event is one analytics event. Time is Unix milliseconds.
type Event struct {
	Time int64
	User string
	Name string
}

// Table stores events column-wise: timestamps, user ids and name ids live in
// separate slices, with strings dictionary-encoded.
type Table struct {
	times []int64
	users []uint32
	names []uint32
	udict *Dict
	ndict *Dict
	// sorted is true while times is non-decreasing, which lets Scan binary-search.
	sorted bool
}

// NewTable returns an empty table.
func NewTable() *Table {
	return &Table{udict: NewDict(), ndict: NewDict(), sorted: true}
}

// ErrInvalid is returned for events that fail validation.
var ErrInvalid = errors.New("invalid event")

// Validate checks an event's fields.
func (e Event) Validate() error {
	if e.Time <= 0 || e.User == "" || e.Name == "" || len(e.User) > 256 || len(e.Name) > 128 {
		return ErrInvalid
	}
	return nil
}

// Append adds an event after validating it.
func (t *Table) Append(e Event) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if n := len(t.times); n > 0 && e.Time < t.times[n-1] {
		t.sorted = false
	}
	t.times = append(t.times, e.Time)
	t.users = append(t.users, t.udict.ID(e.User))
	t.names = append(t.names, t.ndict.ID(e.Name))
	return nil
}

// Len is the number of stored events.
func (t *Table) Len() int { return len(t.times) }

// Filter selects events with From <= Time < To (To == 0 means unbounded) and,
// if Names is non-empty, whose name is in Names.
type Filter struct {
	From, To int64
	Names    []string
}

// Scan calls fn for each matching event in storage order. fn returns false to stop.
func (t *Table) Scan(f Filter, fn func(Event) bool) {
	var want map[uint32]bool
	if len(f.Names) > 0 {
		want = map[uint32]bool{}
		for _, n := range f.Names {
			if id, ok := t.ndict.Lookup(n); ok {
				want[id] = true
			}
		}
		if len(want) == 0 {
			return
		}
	}
	start := 0
	if t.sorted && f.From > 0 {
		start = sort.Search(len(t.times), func(i int) bool { return t.times[i] >= f.From })
	}
	for i := start; i < len(t.times); i++ {
		ts := t.times[i]
		if t.sorted && f.To > 0 && ts >= f.To {
			return
		}
		if ts < f.From || (f.To > 0 && ts >= f.To) {
			continue
		}
		if want != nil && !want[t.names[i]] {
			continue
		}
		if !fn(Event{Time: ts, User: t.udict.Value(t.users[i]), Name: t.ndict.Value(t.names[i])}) {
			return
		}
	}
}

// Count returns the number of events matching f.
func (t *Table) Count(f Filter) int {
	n := 0
	t.Scan(f, func(Event) bool { n++; return true })
	return n
}
