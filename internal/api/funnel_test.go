package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

func post(s *Server, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestFunnelEndpoint(t *testing.T) {
	db, err := store.Open(t.TempDir(), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newServer(t, db, Config{})
	if rec := post(s, "/v1/events", `{"events":[
		{"time":1000,"user":"a","name":"view"},{"time":2000,"user":"a","name":"buy"},
		{"time":1000,"user":"b","name":"view"}]}`, key); rec.Code != 202 {
		t.Fatalf("ingest: %d %s", rec.Code, rec.Body)
	}
	rec := post(s, "/v1/funnel", `{"steps":["view","buy"],"window_ms":5000}`, key)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Steps []struct {
			Name     string  `json:"name"`
			Users    int     `json:"users"`
			FromPrev float64 `json:"from_prev"`
			Dropped  int     `json:"dropped"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Steps) != 2 || out.Steps[0].Users != 2 || out.Steps[1].Users != 1 ||
		out.Steps[1].FromPrev != 0.5 || out.Steps[1].Dropped != 1 {
		t.Fatalf("%+v", out)
	}
}

func TestFunnelStatusCodes(t *testing.T) {
	s := newServer(t, &memSink{}, Config{MaxBodyBytes: 64})
	db, _ := store.Open(t.TempDir(), store.Options{})
	defer db.Close()
	q := newServer(t, db, Config{MaxBodyBytes: 64})
	cases := []struct {
		name string
		srv  *Server
		body string
		hdr  map[string]string
		want int
	}{
		{"no key", q, `{"steps":["a","b"]}`, nil, 401},
		{"bad key", q, `{"steps":["a","b"]}`, map[string]string{"X-API-Key": "x"}, 401},
		{"malformed", q, `{`, key, 400},
		{"unknown field", q, `{"steps":["a","b"],"x":1}`, key, 400},
		{"one step", q, `{"steps":["a"]}`, key, 400},
		{"negative window", q, `{"steps":["a","b"],"window_ms":-1}`, key, 400},
		{"too large", q, `{"steps":["a","b"],"pad":"` + strings.Repeat("x", 100) + `"}`, key, 413},
		{"ok", q, `{"steps":["a","b"]}`, key, 200},
		{"sink not queryable", s, `{"steps":["a","b"]}`, key, 501},
	}
	for _, c := range cases {
		if rec := post(c.srv, "/v1/funnel", c.body, c.hdr); rec.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/funnel", nil)
	rec := httptest.NewRecorder()
	q.ServeHTTP(rec, req)
	if rec.Code != 405 {
		t.Errorf("GET: %d", rec.Code)
	}
}
