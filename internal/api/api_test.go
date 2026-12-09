package api

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

type memSink struct {
	evs    []store.Event
	failAt int // fail on the Nth append (1-based); 0 = never
}

func (m *memSink) Append(e store.Event) error {
	if m.failAt > 0 && len(m.evs)+1 == m.failAt {
		return errors.New("disk full")
	}
	m.evs = append(m.evs, e)
	return nil
}

func do(t *testing.T, s *Server, method, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/v1/events", strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func newServer(t *testing.T, sink Sink, cfg Config) *Server {
	t.Helper()
	if cfg.APIKeys == nil {
		cfg.APIKeys = []string{"k1", "k2"}
	}
	s, err := New(sink, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var key = map[string]string{"X-API-Key": "k1"}

const good = `{"events":[{"time":1000,"user":"u1","name":"signup"},{"time":2000,"user":"u2","name":"view"}]}`

func TestStatusCodes(t *testing.T) {
	cases := []struct {
		name   string
		method string
		body   string
		hdr    map[string]string
		cfg    Config
		want   int
	}{
		{"ok", "POST", good, key, Config{}, 202},
		{"ok bearer", "POST", good, map[string]string{"Authorization": "Bearer k2"}, Config{}, 202},
		{"no key", "POST", good, nil, Config{}, 401},
		{"wrong key", "POST", good, map[string]string{"X-API-Key": "nope"}, Config{}, 401},
		{"wrong key bearer", "POST", good, map[string]string{"Authorization": "Bearer nope"}, Config{}, 401},
		{"get", "GET", "", key, Config{}, 405},
		{"bad json", "POST", `{"events":`, key, Config{}, 400},
		{"trailing data", "POST", good + `{}`, key, Config{}, 400},
		{"unknown field", "POST", `{"events":[],"x":1}`, key, Config{}, 400},
		{"empty batch", "POST", `{"events":[]}`, key, Config{}, 400},
		{"invalid event", "POST", `{"events":[{"time":0,"user":"u","name":"n"}]}`, key, Config{}, 400},
		{"missing user", "POST", `{"events":[{"time":5,"name":"n"}]}`, key, Config{}, 400},
		{"batch too big", "POST", good, key, Config{MaxBatch: 1}, 413},
		{"body too big", "POST", good, key, Config{MaxBodyBytes: 20}, 413},
		{"auth before body", "POST", "garbage", nil, Config{}, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := do(t, newServer(t, &memSink{}, c.cfg), c.method, c.body, c.hdr)
			if rec.Code != c.want {
				t.Fatalf("got %d want %d: %s", rec.Code, c.want, rec.Body)
			}
		})
	}
}

func TestAcceptedStoresEvents(t *testing.T) {
	m := &memSink{}
	rec := do(t, newServer(t, m, Config{}), "POST", good, key)
	if rec.Code != 202 || !strings.Contains(rec.Body.String(), `"accepted":2`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(m.evs) != 2 || m.evs[1] != (store.Event{Time: 2000, User: "u2", Name: "view"}) {
		t.Fatalf("stored %+v", m.evs)
	}
}

func TestInvalidEventRejectsWholeBatch(t *testing.T) {
	m := &memSink{}
	body := `{"events":[{"time":1,"user":"a","name":"b"},{"time":2,"user":"","name":"b"}]}`
	rec := do(t, newServer(t, m, Config{}), "POST", body, key)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "event 1") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(m.evs) != 0 {
		t.Fatalf("partial batch stored: %+v", m.evs)
	}
}

func TestRejectedRequestsStoreNothing(t *testing.T) {
	m := &memSink{}
	s := newServer(t, m, Config{MaxBatch: 1})
	do(t, s, "POST", good, key)                                 // 413
	do(t, s, "POST", good, map[string]string{"X-API-Key": "x"}) // 401
	if len(m.evs) != 0 {
		t.Fatalf("stored %+v", m.evs)
	}
}

func TestStorageError(t *testing.T) {
	rec := do(t, newServer(t, &memSink{failAt: 2}, Config{}), "POST", good, key)
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "after 1 events") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestNewRequiresKeys(t *testing.T) {
	if _, err := New(&memSink{}, Config{}); err == nil {
		t.Fatal("expected error without keys")
	}
	if _, err := New(&memSink{}, Config{APIKeys: []string{""}}); err == nil {
		t.Fatal("expected error for empty key")
	}
}

func TestWithRealDB(t *testing.T) {
	db, err := store.Open(t.TempDir(), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := do(t, newServer(t, db, Config{}), "POST", good, key)
	if rec.Code != 202 || db.Len() != 2 {
		t.Fatalf("%d len=%d", rec.Code, db.Len())
	}
}
