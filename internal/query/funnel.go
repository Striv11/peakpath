// Package query implements read-only analytics queries over stored events.
package query

import (
	"errors"
	"sort"

	"github.com/Striv11/peakpath/internal/store"
)

// Scanner is the read side of the store. *store.DB and *store.Table satisfy it.
type Scanner interface {
	Scan(f store.Filter, fn func(store.Event) bool)
}

// FunnelSpec describes an ordered, windowed funnel.
type FunnelSpec struct {
	// Steps are event names, in required order. Names may repeat
	// (e.g. view, view, buy); each step must match a distinct, later event.
	Steps []string
	// WindowMs is the maximum time from the first step's event to the last
	// matched step (inclusive). 0 means no limit.
	WindowMs int64
	// From <= start time < To selects the events that may begin a funnel
	// (To == 0 is unbounded). Later steps may occur after To.
	From, To int64
}

// StepResult is the outcome for one funnel step.
type StepResult struct {
	Name  string `json:"name"`
	Users int    `json:"users"`
	// FromPrev is Users / previous step's Users (1 for the first step).
	FromPrev float64 `json:"from_prev"`
	// FromFirst is Users / first step's Users.
	FromFirst float64 `json:"from_first"`
	// Dropped is the number of users lost since the previous step.
	Dropped int `json:"dropped"`
}

// Limits on funnel shape.
const (
	MinSteps = 2
	MaxSteps = 10
)

// ErrSpec is returned for an invalid FunnelSpec.
var ErrSpec = errors.New("invalid funnel spec")

// Funnel counts, per step, the users who completed that step and every step
// before it in order within the window. A user counts for the deepest step
// reached by any of their attempts; an attempt starts at any step-1 event
// and greedily takes the earliest following match for each step (which is
// optimal for subsequence matching).
func Funnel(src Scanner, spec FunnelSpec) ([]StepResult, error) {
	n := len(spec.Steps)
	if n < MinSteps || n > MaxSteps || spec.WindowMs < 0 || spec.From < 0 || spec.To < 0 {
		return nil, ErrSpec
	}
	for _, s := range spec.Steps {
		if s == "" {
			return nil, ErrSpec
		}
	}
	// Pull every relevant event from From on, grouped by user. Storage order
	// is kept as the tie-break for equal timestamps.
	type ev struct {
		t    int64
		name string
	}
	byUser := map[string][]ev{}
	src.Scan(store.Filter{From: spec.From, Names: spec.Steps}, func(e store.Event) bool {
		byUser[e.User] = append(byUser[e.User], ev{e.Time, e.Name})
		return true
	})

	reached := make([]int, n) // reached[i] = users whose deepest step index is i
	for _, evs := range byUser {
		sort.SliceStable(evs, func(i, j int) bool { return evs[i].t < evs[j].t })
		best := 0
	attempts:
		for i, start := range evs {
			if start.name != spec.Steps[0] || (spec.To > 0 && start.t >= spec.To) {
				continue
			}
			depth := 1
			for _, e := range evs[i+1:] {
				if spec.WindowMs > 0 && e.t-start.t > spec.WindowMs {
					break
				}
				if e.name == spec.Steps[depth] {
					depth++
					if depth == n {
						break
					}
				}
			}
			if depth > best {
				best = depth
				if best == n {
					break attempts
				}
			}
		}
		if best > 0 {
			reached[best-1]++
		}
	}

	res := make([]StepResult, n)
	suffix := 0
	counts := make([]int, n)
	for i := n - 1; i >= 0; i-- { // users at step i = those who got at least that deep
		suffix += reached[i]
		counts[i] = suffix
	}
	for i, name := range spec.Steps {
		r := StepResult{Name: name, Users: counts[i], FromPrev: 1, FromFirst: 1}
		if i > 0 {
			r.Dropped = counts[i-1] - counts[i]
			r.FromPrev = ratio(counts[i], counts[i-1])
		}
		r.FromFirst = ratio(counts[i], counts[0])
		res[i] = r
	}
	return res, nil
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
