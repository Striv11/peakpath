package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Striv11/peakpath/internal/dashboard"
)

// dashboards handles /v1/dashboards (GET: list) and /v1/dashboards/{name}
// (GET, PUT, DELETE). PUT takes {"panels":[{"title","type","spec"}]}; the
// name comes from the path. All methods need an API key.
//
//	200 ok (PUT replaces), 204 deleted
//	400 malformed JSON or invalid definition
//	401 missing/wrong API key
//	404 unknown dashboard
//	405 wrong method
//	409 dashboard limit reached
//	413 body too large
//	500 persistence failure
//	501 no dashboard store configured
func (s *Server) dashboards(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="peakpath"`)
		fail(w, http.StatusUnauthorized, "missing or invalid API key")
		return
	}
	if s.cfg.Dashboards == nil {
		fail(w, http.StatusNotImplemented, "dashboards not enabled")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/v1/dashboards")
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			fail(w, http.StatusMethodNotAllowed, "use GET")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dashboards": s.cfg.Dashboards.List()})
		return
	}
	switch r.Method {
	case http.MethodGet:
		d, err := s.cfg.Dashboards.Get(name)
		if err != nil {
			fail(w, http.StatusNotFound, "no such dashboard")
			return
		}
		writeJSON(w, http.StatusOK, d)
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
		dec.DisallowUnknownFields()
		var in struct {
			Panels []dashboard.Panel `json:"panels"`
		}
		if err := dec.Decode(&in); err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				fail(w, http.StatusRequestEntityTooLarge, "body too large")
				return
			}
			fail(w, http.StatusBadRequest, "malformed JSON: "+err.Error())
			return
		}
		d := dashboard.Dashboard{Name: name, Panels: in.Panels}
		switch err := s.cfg.Dashboards.Put(d); {
		case err == nil:
			got, _ := s.cfg.Dashboards.Get(name)
			writeJSON(w, http.StatusOK, got)
		case errors.Is(err, dashboard.ErrInvalid):
			fail(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, dashboard.ErrFull):
			fail(w, http.StatusConflict, err.Error())
		default:
			fail(w, http.StatusInternalServerError, "could not save dashboard")
		}
	case http.MethodDelete:
		switch err := s.cfg.Dashboards.Delete(name); {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, dashboard.ErrNotFound):
			fail(w, http.StatusNotFound, "no such dashboard")
		default:
			fail(w, http.StatusInternalServerError, "could not delete dashboard")
		}
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		fail(w, http.StatusMethodNotAllowed, "use GET, PUT or DELETE")
	}
}
