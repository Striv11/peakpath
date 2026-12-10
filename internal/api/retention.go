package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Striv11/peakpath/internal/query"
)

type retentionIn struct {
	Event string `json:"event"`
	Days  int    `json:"days"`
	From  int64  `json:"from"`
	To    int64  `json:"to"`
}

// retention handles POST /v1/retention. Body: {"days":7,"event":"open",
// "from":ms,"to":ms}; "event" is optional. Responds 200 {"cohorts":[...]}.
//
//	400 malformed JSON or invalid spec (days 1-90, no negatives)
//	401 missing/wrong API key
//	405 wrong method
//	413 body too large
//	501 the configured sink cannot be queried
func (s *Server) retention(w http.ResponseWriter, r *http.Request) {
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
	var in retentionIn
	if err := dec.Decode(&in); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		fail(w, http.StatusBadRequest, "malformed JSON: "+err.Error())
		return
	}
	res, err := query.Retention(src, query.RetentionSpec{Event: in.Event, Days: in.Days, From: in.From, To: in.To})
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid retention: days must be 1-90 and range non-negative")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cohorts": res})
}
