package query

import (
	"errors"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

const sec = int64(1000)

func table(t *testing.T, evs ...store.Event) *store.Table {
	t.Helper()
	tb := store.NewTable()
	for _, e := range evs {
		if err := tb.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	return tb
}

func ev(user, name string, at int64) store.Event {
	return store.Event{Time: at * sec, User: user, Name: name}
}

// Hand-computed fixture, steps view -> cart -> buy, window 100s:
//
//	a: view@10 cart@20 buy@30            -> completes (3)
//	b: view@10 cart@20                   -> 2
//	c: view@10                           -> 1
//	d: cart@5 buy@6                      -> never viewed: not in funnel
//	e: buy@5 view@10 cart@20             -> buy before view ignored: 2
//	f: view@10 cart@20 buy@200           -> buy outside window: 2
//	g: view@1 (stale) view@500 cart@510 buy@520 -> second attempt completes (3)
//	h: view@10 buy@20 cart@30            -> buy before cart: reaches cart (2), not buy
func fixture(t *testing.T) *store.Table {
	return table(t,
		ev("a", "view", 10), ev("a", "cart", 20), ev("a", "buy", 30),
		ev("b", "view", 10), ev("b", "cart", 20),
		ev("c", "view", 10),
		ev("d", "cart", 5), ev("d", "buy", 6),
		ev("e", "buy", 5), ev("e", "view", 10), ev("e", "cart", 20),
		ev("f", "view", 10), ev("f", "cart", 20), ev("f", "buy", 200),
		ev("g", "view", 1), ev("g", "view", 500), ev("g", "cart", 510), ev("g", "buy", 520),
		ev("h", "view", 10), ev("h", "buy", 20), ev("h", "cart", 30),
		ev("noise", "login", 10),
	)
}

func users(r []StepResult) []int {
	out := make([]int, len(r))
	for i := range r {
		out[i] = r[i].Users
	}
	return out
}

func eq(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFunnelFixture(t *testing.T) {
	res, err := Funnel(fixture(t), FunnelSpec{Steps: []string{"view", "cart", "buy"}, WindowMs: 100 * sec})
	if err != nil {
		t.Fatal(err)
	}
	// view: a b c e f g h = 7; cart: a b e f g h = 6; buy: a g = 2
	if got := users(res); !eq(got, []int{7, 6, 2}) {
		t.Fatalf("users = %v", got)
	}
	if res[1].Dropped != 1 || res[2].Dropped != 4 {
		t.Errorf("dropped = %d, %d", res[1].Dropped, res[2].Dropped)
	}
	if res[1].FromPrev != 6.0/7 || res[2].FromPrev != 2.0/6 || res[2].FromFirst != 2.0/7 {
		t.Errorf("ratios = %+v", res)
	}
	if res[0].FromPrev != 1 || res[0].Dropped != 0 {
		t.Errorf("first step = %+v", res[0])
	}
}

func TestFunnelNoWindow(t *testing.T) {
	res, _ := Funnel(fixture(t), FunnelSpec{Steps: []string{"view", "cart", "buy"}})
	// without a window f also completes
	if got := users(res); !eq(got, []int{7, 6, 3}) {
		t.Fatalf("users = %v", got)
	}
}

func TestFunnelWindowBoundaryInclusive(t *testing.T) {
	tb := table(t, ev("a", "x", 0+1), ev("a", "y", 11))
	res, _ := Funnel(tb, FunnelSpec{Steps: []string{"x", "y"}, WindowMs: 10 * sec})
	if res[1].Users != 1 {
		t.Fatalf("exactly-at-window should match: %+v", res)
	}
	res, _ = Funnel(tb, FunnelSpec{Steps: []string{"x", "y"}, WindowMs: 10*sec - 1})
	if res[1].Users != 0 {
		t.Fatalf("just past window should not match: %+v", res)
	}
}

func TestFunnelRepeatedStepNeedsDistinctEvents(t *testing.T) {
	tb := table(t,
		ev("once", "view", 1),
		ev("twice", "view", 1), ev("twice", "view", 2),
	)
	res, _ := Funnel(tb, FunnelSpec{Steps: []string{"view", "view"}})
	if got := users(res); !eq(got, []int{2, 1}) {
		t.Fatalf("users = %v", got)
	}
}

func TestFunnelStartRange(t *testing.T) {
	// Only starts inside [From,To) count; completion may fall after To.
	tb := table(t,
		ev("early", "a", 5), ev("early", "b", 6),
		ev("in", "a", 15), ev("in", "b", 40),
		ev("late", "a", 30), ev("late", "b", 31),
	)
	res, _ := Funnel(tb, FunnelSpec{Steps: []string{"a", "b"}, From: 10 * sec, To: 20 * sec})
	if got := users(res); !eq(got, []int{1, 1}) {
		t.Fatalf("users = %v", got)
	}
}

func TestFunnelUnsortedStorageAndSameTimestamp(t *testing.T) {
	tb := table(t, ev("u", "b", 20), ev("u", "a", 10), ev("v", "a", 10), ev("v", "b", 10))
	res, _ := Funnel(tb, FunnelSpec{Steps: []string{"a", "b"}})
	// u arrives out of order but a@10 < b@20; v ties at 10 and storage order is a,b.
	if got := users(res); !eq(got, []int{2, 2}) {
		t.Fatalf("users = %v", got)
	}
}

func TestFunnelEmptyAndUnknownNames(t *testing.T) {
	res, err := Funnel(store.NewTable(), FunnelSpec{Steps: []string{"a", "b"}})
	if err != nil || !eq(users(res), []int{0, 0}) || res[1].FromPrev != 0 {
		t.Fatalf("empty: %+v %v", res, err)
	}
	res, _ = Funnel(fixture(t), FunnelSpec{Steps: []string{"nope", "view"}})
	if !eq(users(res), []int{0, 0}) {
		t.Fatalf("unknown: %+v", res)
	}
}

func TestFunnelBadSpec(t *testing.T) {
	bad := []FunnelSpec{
		{},
		{Steps: []string{"a"}},
		{Steps: []string{"a", ""}},
		{Steps: []string{"a", "b"}, WindowMs: -1},
		{Steps: make([]string, MaxSteps+1)},
	}
	for i, s := range bad {
		if _, err := Funnel(store.NewTable(), s); !errors.Is(err, ErrSpec) {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
}
