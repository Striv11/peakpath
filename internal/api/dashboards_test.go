package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Striv11/peakpath/internal/dashboard"
)

func dashServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dashboards.json")
	ds, err := dashboard.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return newServer(t, &memSink{}, Config{Dashboards: ds}), path
}

func req(s *Server, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

const goodDash = `{"panels":[{"title":"F","type":"funnel","spec":{"steps":["a","b"],"window_ms":1000}}]}`

func TestDashboardLifecycle(t *testing.T) {
	s, path := dashServer(t)
	if rec := req(s, "PUT", "/v1/dashboards/My%20Board", goodDash, key); rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	rec := req(s, "GET", "/v1/dashboards", "", key)
	var list struct {
		Dashboards []dashboard.Dashboard `json:"dashboards"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Dashboards) != 1 || list.Dashboards[0].Name != "My Board" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := req(s, "GET", "/v1/dashboards/My%20Board", "", key); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"window_ms":1000`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	// Persisted: a fresh store reading the same file sees it.
	if ds, err := dashboard.Open(path); err != nil || len(ds.List()) != 1 {
		t.Fatalf("not persisted: %v", err)
	}
	if rec := req(s, "DELETE", "/v1/dashboards/My%20Board", "", key); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := req(s, "GET", "/v1/dashboards/My%20Board", "", key); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
	if rec := req(s, "DELETE", "/v1/dashboards/My%20Board", "", key); rec.Code != 404 {
		t.Fatalf("second delete: %d", rec.Code)
	}
}

func TestDashboardStatusCodes(t *testing.T) {
	s, _ := dashServer(t)
	big := `{"panels":[],"x":"` + strings.Repeat("a", 2<<20) + `"}`
	cases := []struct {
		name, method, path, body string
		hdr                      map[string]string
		want                     int
	}{
		{"no key list", "GET", "/v1/dashboards", "", nil, 401},
		{"wrong key put", "PUT", "/v1/dashboards/x", goodDash, map[string]string{"X-API-Key": "nope"}, 401},
		{"bearer ok", "GET", "/v1/dashboards", "", map[string]string{"Authorization": "Bearer k2"}, 200},
		{"list wrong method", "POST", "/v1/dashboards", "", key, 405},
		{"item wrong method", "POST", "/v1/dashboards/x", "", key, 405},
		{"bad json", "PUT", "/v1/dashboards/x", `{`, key, 400},
		{"unknown field", "PUT", "/v1/dashboards/x", `{"panels":[],"extra":1}`, key, 400},
		{"bad name", "PUT", "/v1/dashboards/-x%2Fy", goodDash, key, 400},
		{"bad panel", "PUT", "/v1/dashboards/x", `{"panels":[{"type":"funnel","spec":{"steps":["a"]}}]}`, key, 400},
		{"too large", "PUT", "/v1/dashboards/x", big, key, 413},
		{"missing", "GET", "/v1/dashboards/nope", "", key, 404},
	}
	for _, c := range cases {
		if rec := req(s, c.method, c.path, c.body, c.hdr); rec.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	if len(s.cfg.Dashboards.List()) != 0 {
		t.Fatal("rejected requests stored something")
	}
}

func TestDashboardLimit(t *testing.T) {
	s, _ := dashServer(t)
	for i := 0; i < dashboard.MaxDashboards; i++ {
		if rec := req(s, "PUT", "/v1/dashboards/d"+strings.Repeat("x", i%5)+string(rune('a'+i/5%26))+string(rune('a'+i%26))+"n", `{"panels":[]}`, key); rec.Code != 200 {
			t.Fatalf("%d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if n := len(s.cfg.Dashboards.List()); n != dashboard.MaxDashboards {
		t.Fatalf("setup stored %d", n)
	}
	if rec := req(s, "PUT", "/v1/dashboards/overflow", `{"panels":[]}`, key); rec.Code != 409 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestDashboardsDisabled(t *testing.T) {
	s := newServer(t, &memSink{}, Config{})
	if rec := req(s, "GET", "/v1/dashboards", "", key); rec.Code != 501 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestUIServedAtRoot(t *testing.T) {
	s := newServer(t, &memSink{}, Config{})
	rec := req(s, "GET", "/", "", nil) // no key needed: the page holds no data
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{"/v1/funnel", "/v1/retention", "/v1/dashboards"} {
		if !strings.Contains(body, want) {
			t.Errorf("page does not reference %s", want)
		}
	}
	if strings.Contains(body, "innerHTML") {
		t.Error("page must not use innerHTML (XSS via event names)")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Error("missing CSP")
	}
	if rec := req(s, "HEAD", "/", "", nil); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d len %d", rec.Code, rec.Body.Len())
	}
	if rec := req(s, "POST", "/", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /: %d", rec.Code)
	}
	if rec := req(s, "GET", "/nope", "", nil); rec.Code != 404 {
		t.Errorf("/nope: %d", rec.Code)
	}
}
