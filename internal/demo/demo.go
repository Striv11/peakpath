// Package demo generates deterministic synthetic product-analytics events and
// renders query results as text, for `peakpath demo` and benchmarks.
package demo

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/Striv11/peakpath/internal/query"
	"github.com/Striv11/peakpath/internal/store"
)

// Start is the first possible signup: 2026-11-01T00:00:00Z (Unix ms).
const Start = int64(1793491200000)

// SpanDays is how many days signups are spread over.
const SpanDays = 28

// FunnelSteps is the funnel the generator is shaped around.
var FunnelSteps = []string{"signup", "view", "cart", "buy"}

// Generate returns exactly n events from a seeded generator (same seed, same
// events). Each user signs up on a random day, then may view, add to cart and
// buy within hours, and returns on later days with decaying probability.
func Generate(n int, seed int64) []store.Event {
	r := rand.New(rand.NewSource(seed))
	evs := make([]store.Event, 0, n+16)
	for u := 0; len(evs) < n; u++ {
		user := fmt.Sprintf("user-%05d", u)
		t := Start + r.Int63n(SpanDays*query.DayMs)
		evs = append(evs, store.Event{Time: t, User: user, Name: "signup"})
		if r.Float64() < 0.8 {
			t += r.Int63n(3_600_000)
			evs = append(evs, store.Event{Time: t, User: user, Name: "view"})
			if r.Float64() < 0.5 {
				t += r.Int63n(1_800_000)
				evs = append(evs, store.Event{Time: t, User: user, Name: "cart"})
				if r.Float64() < 0.5 {
					t += r.Int63n(1_800_000)
					evs = append(evs, store.Event{Time: t, User: user, Name: "buy"})
				}
			}
		}
		// Return visits: probability decays with days since signup.
		for d := int64(1); d <= 14; d++ {
			if r.Float64() < 0.6/float64(d+1) {
				evs = append(evs, store.Event{Time: t + d*query.DayMs + r.Int63n(query.DayMs/2), User: user, Name: "open"})
			}
		}
	}
	return evs[:n]
}

// Report runs the demo funnel and a 7-day retention query on src and renders
// both as text.
func Report(src query.Scanner) (string, error) {
	var b strings.Builder
	fr, err := query.Funnel(src, query.FunnelSpec{Steps: FunnelSteps, WindowMs: query.DayMs})
	if err != nil {
		return "", err
	}
	b.WriteString("Funnel (24h window)\n")
	fmt.Fprintf(&b, "  %-8s %7s %9s %9s %8s\n", "step", "users", "from_prev", "from_1st", "dropped")
	for _, s := range fr {
		fmt.Fprintf(&b, "  %-8s %7d %8.1f%% %8.1f%% %8d\n", s.Name, s.Users, s.FromPrev*100, s.FromFirst*100, s.Dropped)
	}
	cs, err := query.Retention(src, query.RetentionSpec{Days: 7})
	if err != nil {
		return "", err
	}
	b.WriteString("\nRetention (UTC cohorts by signup week, 7 days; % of cohort active)\n")
	fmt.Fprintf(&b, "  %-10s %6s", "week of", "size")
	for k := 0; k <= 7; k++ {
		fmt.Fprintf(&b, " %5s", fmt.Sprintf("d%d", k))
	}
	b.WriteString("\n")
	// Aggregate daily cohorts into 7-day buckets from Start.
	type agg struct {
		size int
		ret  [8]int
	}
	weeks := map[int64]*agg{}
	var order []int64
	for _, c := range cs {
		w := (c.Day - Start) / (7 * query.DayMs)
		a := weeks[w]
		if a == nil {
			a = &agg{}
			weeks[w] = a
			order = append(order, w)
		}
		a.size += c.Size
		for k, v := range c.Retained {
			a.ret[k] += v
		}
	}
	for _, w := range order {
		a := weeks[w]
		fmt.Fprintf(&b, "  week %-5d %6d", w+1, a.size)
		for k := 0; k <= 7; k++ {
			fmt.Fprintf(&b, " %4.0f%%", 100*float64(a.ret[k])/float64(a.size))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}
