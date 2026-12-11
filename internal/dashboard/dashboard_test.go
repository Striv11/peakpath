package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func funnelPanel(spec string) Panel {
	return Panel{Title: "f", Type: "funnel", Spec: json.RawMessage(spec)}
}

func TestPersistAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dashboards.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatal("expected empty store")
	}
	d := Dashboard{Name: "Growth", Panels: []Panel{
		funnelPanel(`{"steps":["view","buy"],"window_ms":1000}`),
		{Title: "r", Type: "retention", Spec: json.RawMessage(`{"days":7}`)},
	}}
	if err := s.Put(d); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(Dashboard{Name: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	list := s2.List()
	if len(list) != 2 || list[0].Name != "Alpha" || list[1].Name != "Growth" || len(list[1].Panels) != 2 {
		t.Fatalf("got %+v", list)
	}
	if list[0].Panels == nil {
		t.Fatal("panels must be [] not null")
	}
	if err := s2.Delete("Alpha"); err != nil {
		t.Fatal(err)
	}
	s3, _ := Open(path)
	if _, err := s3.Get("Alpha"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s3.Delete("Alpha"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

func TestReplace(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "d.json"))
	s.Put(Dashboard{Name: "x", Panels: []Panel{funnelPanel(`{"steps":["a","b"]}`)}})
	s.Put(Dashboard{Name: "x"})
	d, _ := s.Get("x")
	if len(d.Panels) != 0 || len(s.List()) != 1 {
		t.Fatalf("replace failed: %+v", s.List())
	}
}

func TestValidation(t *testing.T) {
	long := strings.Repeat("a", 65)
	cases := map[string]Dashboard{
		"empty name":       {Name: ""},
		"leading space":    {Name: " x"},
		"slash":            {Name: "a/b"},
		"long name":        {Name: long},
		"bad type":         {Name: "x", Panels: []Panel{{Type: "pie", Spec: json.RawMessage(`{}`)}}},
		"one step":         {Name: "x", Panels: []Panel{funnelPanel(`{"steps":["a"]}`)}},
		"eleven steps":     {Name: "x", Panels: []Panel{funnelPanel(`{"steps":["a","b","c","d","e","f","g","h","i","j","k"]}`)}},
		"negative window":  {Name: "x", Panels: []Panel{funnelPanel(`{"steps":["a","b"],"window_ms":-1}`)}},
		"unknown field":    {Name: "x", Panels: []Panel{funnelPanel(`{"steps":["a","b"],"bogus":1}`)}},
		"missing spec":     {Name: "x", Panels: []Panel{{Type: "funnel"}}},
		"days zero":        {Name: "x", Panels: []Panel{{Type: "retention", Spec: json.RawMessage(`{"days":0}`)}}},
		"days 91":          {Name: "x", Panels: []Panel{{Type: "retention", Spec: json.RawMessage(`{"days":91}`)}}},
		"too many panels":  {Name: "x", Panels: make([]Panel, MaxPanels+1)},
		"long panel title": {Name: "x", Panels: []Panel{{Title: strings.Repeat("t", 101), Type: "retention", Spec: json.RawMessage(`{"days":1}`)}}},
	}
	for name, d := range cases {
		s, _ := Open(filepath.Join(t.TempDir(), "d.json"))
		if err := s.Put(d); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
		if len(s.List()) != 0 {
			t.Errorf("%s: invalid dashboard stored", name)
		}
	}
}

func TestFull(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "d.json"))
	for i := 0; i < MaxDashboards; i++ {
		if err := s.Put(Dashboard{Name: fmt.Sprintf("d%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put(Dashboard{Name: "extra"}); !errors.Is(err, ErrFull) {
		t.Fatalf("want ErrFull, got %v", err)
	}
	if err := s.Put(Dashboard{Name: "d0"}); err != nil { // replacing is fine
		t.Fatal(err)
	}
}

func TestPersistFailureKeepsState(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(filepath.Join(dir, "d.json"))
	s.Put(Dashboard{Name: "keep"})
	// Make the temp path a directory so persisting must fail.
	if err := os.Mkdir(filepath.Join(dir, "d.json.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(Dashboard{Name: "new"}); err == nil {
		t.Fatal("expected persist error")
	}
	if err := s.Delete("keep"); err == nil {
		t.Fatal("expected persist error")
	}
	if l := s.List(); len(l) != 1 || l[0].Name != "keep" {
		t.Fatalf("state changed after failed persist: %+v", l)
	}
}

func TestOpenCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	os.WriteFile(path, []byte(`[{"name":"x"`), 0o644)
	if _, err := Open(path); err == nil {
		t.Fatal("expected error")
	}
	os.WriteFile(path, []byte(`[{"name":"bad/name","panels":[]}]`), 0o644)
	if _, err := Open(path); err == nil {
		t.Fatal("expected validation error")
	}
}
