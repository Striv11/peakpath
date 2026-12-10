package query

import (
	"sort"

	"github.com/Striv11/peakpath/internal/store"
)

// DayMs is the length of a UTC day in milliseconds.
const DayMs = int64(86_400_000)

// MaxRetentionDays bounds the width of the retention matrix.
const MaxRetentionDays = 90

// RetentionSpec describes an N-day cohort retention query.
type RetentionSpec struct {
	// Event restricts both the cohort-defining and the returning activity to
	// this event name. Empty means any event.
	Event string
	// Days is N: the matrix has columns for day 0..N after the cohort day.
	Days int
	// From <= first-seen time < To selects cohorts (To == 0 is unbounded).
	From, To int64
}

// Cohort is one row of the retention matrix.
type Cohort struct {
	// Day is the UTC midnight (Unix ms) of the cohort's first-seen day.
	Day  int64 `json:"day"`
	Size int   `json:"size"`
	// Retained[k] is the number of cohort users active on day Day+k.
	// Retained[0] always equals Size.
	Retained []int `json:"retained"`
	// Rates[k] is Retained[k] / Size.
	Rates []float64 `json:"rates"`
}

// dayOf buckets a Unix-ms timestamp into a UTC day number (floor division).
func dayOf(t int64) int64 {
	d := t / DayMs
	if t%DayMs < 0 {
		d--
	}
	return d
}

// Retention groups users into cohorts by the UTC day of their first event
// (the first *ever* stored one, not merely the first inside From/To, so a
// returning user is never miscounted as new) and counts how many are active
// again on each of the following N days. Cohorts are sorted by day; days
// with no new users are omitted. Columns past the end of the data simply
// count zero.
func Retention(src Scanner, spec RetentionSpec) ([]Cohort, error) {
	if spec.Days < 1 || spec.Days > MaxRetentionDays || spec.From < 0 || spec.To < 0 {
		return nil, ErrSpec
	}
	f := store.Filter{}
	if spec.Event != "" {
		f.Names = []string{spec.Event}
	}
	type userDays struct {
		first int64 // earliest event time
		days  map[int64]struct{}
	}
	users := map[string]*userDays{}
	src.Scan(f, func(e store.Event) bool {
		u := users[e.User]
		if u == nil {
			u = &userDays{first: e.Time, days: map[int64]struct{}{}}
			users[e.User] = u
		}
		if e.Time < u.first {
			u.first = e.Time
		}
		u.days[dayOf(e.Time)] = struct{}{}
		return true
	})

	byDay := map[int64]*Cohort{}
	for _, u := range users {
		if u.first < spec.From || (spec.To > 0 && u.first >= spec.To) {
			continue
		}
		d0 := dayOf(u.first)
		c := byDay[d0]
		if c == nil {
			c = &Cohort{Day: d0 * DayMs, Retained: make([]int, spec.Days+1)}
			byDay[d0] = c
		}
		c.Size++
		for k := 0; k <= spec.Days; k++ {
			if _, ok := u.days[d0+int64(k)]; ok {
				c.Retained[k]++
			}
		}
	}

	out := make([]Cohort, 0, len(byDay))
	for _, c := range byDay {
		c.Rates = make([]float64, len(c.Retained))
		for k, n := range c.Retained {
			c.Rates[k] = ratio(n, c.Size)
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}
