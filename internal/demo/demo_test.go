package demo

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

func TestGenerateDeterministicAndValid(t *testing.T) {
	a, b := Generate(5000, 1), Generate(5000, 1)
	if len(a) != 5000 || !reflect.DeepEqual(a, b) {
		t.Fatalf("not deterministic / wrong length %d", len(a))
	}
	if reflect.DeepEqual(a, Generate(5000, 2)) {
		t.Fatal("seed ignored")
	}
	for i, e := range a {
		if err := e.Validate(); err != nil {
			t.Fatalf("event %d: %v", i, err)
		}
	}
}

func TestReport(t *testing.T) {
	tb := store.NewTable()
	for _, e := range Generate(50000, 7) {
		if err := tb.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	out, err := Report(tb)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"signup", "buy", "week 1", "d7"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "signup") || strings.Contains(out, "NaN") {
		t.Errorf("bad report:\n%s", out)
	}
}
