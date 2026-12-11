// Package api implements peakpath's HTTP ingest API.
package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Striv11/peakpath/internal/dashboard"
	"github.com/Striv11/peakpath/internal/store"
)

// Sink receives validated events. *store.DB satisfies it.
type Sink interface {
	Append(store.Event) error
}

// Config configures a Server.
type Config struct {
	// APIKeys are the accepted keys. At least one is required.
	APIKeys []string
	// MaxBatch is the maximum events per request (default 1000).
	MaxBatch int
	// MaxBodyBytes caps the request body (default 1 MiB).
	MaxBodyBytes int64
	// Dashboards persists saved dashboard definitions. Optional: without
	// it /v1/dashboards answers 501.
	Dashboards *dashboard.Store
}

// Server is the HTTP handler for the peakpath API.
type Server struct {
	sink   Sink
	keys   [][32]byte
	cfg    Config
	router *http.ServeMux
}

// New builds a Server. It fails if no API key is configured, so an
// unauthenticated ingest endpoint can never be started by accident.
func New(sink Sink, cfg Config) (*Server, error) {
	if cfg.MaxBatch <= 0 {
		cfg.MaxBatch = 1000
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 1 << 20
	}
	s := &Server{sink: sink, cfg: cfg, router: http.NewServeMux()}
	for _, k := range cfg.APIKeys {
		if k == "" {
			return nil, errors.New("empty API key")
		}
		s.keys = append(s.keys, sha256.Sum256([]byte(k)))
	}
	if len(s.keys) == 0 {
		return nil, errors.New("at least one API key is required")
	}
	s.router.HandleFunc("/v1/events", s.events)
	s.router.HandleFunc("/v1/funnel", s.funnel)
	s.router.HandleFunc("/v1/retention", s.retention)
	s.router.HandleFunc("/v1/dashboards", s.dashboards)
	s.router.HandleFunc("/v1/dashboards/", s.dashboards)
	s.router.HandleFunc("/", s.ui)
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.router.ServeHTTP(w, r) }

func (s *Server) authorized(r *http.Request) bool {
	key := r.Header.Get("X-API-Key")
	if key == "" {
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			key = strings.TrimPrefix(h, "Bearer ")
		}
	}
	if key == "" {
		return false
	}
	sum := sha256.Sum256([]byte(key))
	ok := 0
	for _, k := range s.keys { // compare every key: no early exit
		ok |= subtle.ConstantTimeCompare(sum[:], k[:])
	}
	return ok == 1
}

type eventIn struct {
	Time int64  `json:"time"`
	User string `json:"user"`
	Name string `json:"name"`
}

type batchIn struct {
	Events []eventIn `json:"events"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// events handles POST /v1/events. A batch is all-or-nothing with respect to
// validation: if any event is invalid nothing is stored (400).
//
//	202 {"accepted": n}
//	400 malformed JSON, empty batch, or invalid event (index reported)
//	401 missing/wrong API key
//	405 wrong method
//	413 body too large or more than MaxBatch events
//	500 storage failure
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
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
	body := http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	var in batchIn
	if err := dec.Decode(&in); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		fail(w, http.StatusBadRequest, "malformed JSON: "+err.Error())
		return
	}
	if _, err := dec.Token(); err != io.EOF {
		fail(w, http.StatusBadRequest, "trailing data after JSON body")
		return
	}
	if len(in.Events) == 0 {
		fail(w, http.StatusBadRequest, "events must be non-empty")
		return
	}
	if len(in.Events) > s.cfg.MaxBatch {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("batch exceeds %d events", s.cfg.MaxBatch))
		return
	}
	evs := make([]store.Event, len(in.Events))
	for i, e := range in.Events {
		evs[i] = store.Event{Time: e.Time, User: e.User, Name: e.Name}
		if err := evs[i].Validate(); err != nil {
			fail(w, http.StatusBadRequest, fmt.Sprintf("event %d: %v", i, err))
			return
		}
	}
	for i, e := range evs {
		if err := s.sink.Append(e); err != nil {
			// Earlier events in the batch are already durable; say so.
			fail(w, http.StatusInternalServerError, fmt.Sprintf("storage error after %d events", i))
			return
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"accepted": len(evs)})
}
