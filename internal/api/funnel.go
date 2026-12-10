package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Striv11/peakpath/internal/query"
)

type funnelIn struct {
	Steps    []string `json:"steps"`
	WindowMs int64    `json:"window_ms"`
	From     int64    `json:"from"`
	To       int64    `json:"to"`
}

// funnel handles POST /v1/funnel. Body: {"steps":["view","buy"],
// "window_ms":86400000,"from":ms,"to":ms}. Responds 200 {"steps":[...]}.
//
//	400 malformed JSON or invalid spec (2-10 non-empty steps, no negatives)
//	401 missing/wrong API key
//	405 wrong method
//	413 body too large
//	501 the configured sink cannot be queried
func (s *Server) funnel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		fail(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="peakpath"`)
		fail(w, http.StatusUnauthorized, "missing or invalid API key")
		return
	}
	src, ok := s.sink.(query.Scanner)
	if !ok {
		fail(w, http.StatusNotImplemented, "queries not supported by this store")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
	dec.DisallowUnknownFields()
	var in funnelIn
	if err := dec.Decode(&in); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		fail(w, http.StatusBadRequest, "malformed JSON: "+err.Error())
		return
	}
	res, err := query.Funnel(src, query.FunnelSpec{Steps: in.Steps, WindowMs: in.WindowMs, From: in.From, To: in.To})
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid funnel: need 2-10 non-empty steps and non-negative window/range")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"steps": res})
}
