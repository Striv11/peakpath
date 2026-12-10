package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Striv11/peakpath/internal/store"
)

func TestRetentionEndpoint(t *testing.T) {
	db, err := store.Open(t.TempDir(), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := newServer(t, db, Config{})
	body := `{"events":[
		{"time":1000,"user":"a","name":"open"},{"time":` + "86401000" + `,"user":"a","name":"open"},
		{"time":2000,"user":"b","name":"open"}]}`
	if rec := post(s, "/v1/events", body, key); rec.Code != 202 {
		t.Fatalf("ingest: %d %s", rec.Code, rec.Body)
	}
	rec := post(s, "/v1/retention", `{"days":1}`, key)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Cohorts []struct {
			Day      int64     `json:"day"`
			Size     int       `json:"size"`
			Retained []int     `json:"retained"`
			Rates    []float64 `json:"rates"`
		} `json:"cohorts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Cohorts) != 1 || out.Cohorts[0].Day != 0 || out.Cohorts[0].Size != 2 ||
		out.Cohorts[0].Retained[1] != 1 || out.Cohorts[0].Rates[1] != 0.5 {
		t.Fatalf("%+v", out)
	}
	// Empty result serialises as [] not null.
	rec = post(s, "/v1/retention", `{"days":1,"from":999999999999}`, key)
	if !strings.Contains(rec.Body.String(), `"cohorts":[]`) {
		t.Fatalf("empty: %s", rec.Body)
	}
}

func TestRetentionStatusCodes(t *testing.T) {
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
		{"no key", q, `{"days":7}`, nil, 401},
		{"bad key", q, `{"days":7}`, map[string]string{"X-API-Key": "x"}, 401},
		{"malformed", q, `{`, key, 400},
		{"unknown field", q, `{"days":7,"x":1}`, key, 400},
		{"zero days", q, `{}`, key, 400},
		{"too many days", q, `{"days":91}`, key, 400},
		{"negative from", q, `{"days":7,"from":-1}`, key, 400},
		{"too large", q, `{"days":7,"pad":"` + strings.Repeat("x", 100) + `"}`, key, 413},
		{"ok", q, `{"days":7}`, key, 200},
		{"sink not queryable", s, `{"days":7}`, key, 501},
	}
	for _, c := range cases {
		if rec := post(c.srv, "/v1/retention", c.body, c.hdr); rec.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	q.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/retention", nil))
	if rec.Code != 405 {
		t.Errorf("GET: %d", rec.Code)
	}
}
