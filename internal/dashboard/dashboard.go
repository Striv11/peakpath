// Package dashboard stores saved dashboard definitions: a named list of
// funnel and retention panels. Definitions are persisted to one JSON file,
// rewritten atomically (temp file, fsync, rename) on every change.
package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
)

// Limits keep a stray client from growing the file without bound.
const (
	MaxDashboards = 100
	MaxPanels     = 50
)

var (
	// ErrInvalid wraps every validation failure.
	ErrInvalid = errors.New("invalid dashboard")
	// ErrNotFound is returned for unknown dashboard names.
	ErrNotFound = errors.New("dashboard not found")
	// ErrFull is returned when MaxDashboards would be exceeded.
	ErrFull = errors.New("too many dashboards")

	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)
)

// Panel is one chart. Spec holds the body of the matching query endpoint
// (/v1/funnel or /v1/retention).
type Panel struct {
	Title string          `json:"title"`
	Type  string          `json:"type"` // "funnel" or "retention"
	Spec  json.RawMessage `json:"spec"`
}

// Dashboard is a named list of panels.
type Dashboard struct {
	Name   string  `json:"name"`
	Panels []Panel `json:"panels"`
}

type funnelSpec struct {
	Steps    []string `json:"steps"`
	WindowMs int64    `json:"window_ms"`
	From     int64    `json:"from"`
	To       int64    `json:"to"`
}

type retentionSpec struct {
	Event string `json:"event"`
	Days  int    `json:"days"`
	From  int64  `json:"from"`
	To    int64  `json:"to"`
}

func strict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

// ValidName reports whether name is usable as a dashboard name.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Validate checks the name, panel types and each panel's spec against the
// same rules the query endpoints enforce.
func (d Dashboard) Validate() error {
	if !ValidName(d.Name) {
		return fmt.Errorf("%w: name must be 1-64 chars of letters, digits, space, _ . -", ErrInvalid)
	}
	if len(d.Panels) > MaxPanels {
		return fmt.Errorf("%w: more than %d panels", ErrInvalid, MaxPanels)
	}
	for i, p := range d.Panels {
		if len(p.Title) > 100 {
			return fmt.Errorf("%w: panel %d: title too long", ErrInvalid, i)
		}
		switch p.Type {
		case "funnel":
			var s funnelSpec
			if err := strict(p.Spec, &s); err != nil {
				return fmt.Errorf("%w: panel %d: %v", ErrInvalid, i, err)
			}
			if len(s.Steps) < 2 || len(s.Steps) > 10 || s.WindowMs < 0 || s.From < 0 || s.To < 0 {
				return fmt.Errorf("%w: panel %d: funnel needs 2-10 steps and non-negative numbers", ErrInvalid, i)
			}
		case "retention":
			var s retentionSpec
			if err := strict(p.Spec, &s); err != nil {
				return fmt.Errorf("%w: panel %d: %v", ErrInvalid, i, err)
			}
			if s.Days < 1 || s.Days > 90 || s.From < 0 || s.To < 0 {
				return fmt.Errorf("%w: panel %d: retention days must be 1-90", ErrInvalid, i)
			}
		default:
			return fmt.Errorf("%w: panel %d: type must be funnel or retention", ErrInvalid, i)
		}
	}
	return nil
}

// Store is a concurrency-safe, file-backed set of dashboards.
type Store struct {
	mu   sync.RWMutex
	path string
	all  map[string]Dashboard
}

// Open loads the dashboards in path (a missing file means none yet).
func Open(path string) (*Store, error) {
	s := &Store{path: path, all: map[string]Dashboard{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Dashboard
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("dashboards file %s: %w", path, err)
	}
	for _, d := range list {
		if err := d.Validate(); err != nil {
			return nil, fmt.Errorf("dashboards file %s: %q: %w", path, d.Name, err)
		}
		s.all[d.Name] = d
	}
	return s, nil
}

// List returns all dashboards sorted by name.
func (s *Store) List() []Dashboard {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sorted(s.all)
}

func sorted(m map[string]Dashboard) []Dashboard {
	out := make([]Dashboard, 0, len(m))
	for _, d := range m {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns one dashboard.
func (s *Store) Get(name string) (Dashboard, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.all[name]
	if !ok {
		return Dashboard{}, ErrNotFound
	}
	return d, nil
}

// Put creates or replaces a dashboard and persists it. On a persistence
// error the in-memory state is left unchanged.
func (s *Store) Put(d Dashboard) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if d.Panels == nil {
		d.Panels = []Panel{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.all[d.Name]; !exists && len(s.all) >= MaxDashboards {
		return ErrFull
	}
	next := make(map[string]Dashboard, len(s.all)+1)
	for k, v := range s.all {
		next[k] = v
	}
	next[d.Name] = d
	if err := s.persist(next); err != nil {
		return err
	}
	s.all = next
	return nil
}

// Delete removes a dashboard and persists the change.
func (s *Store) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.all[name]; !ok {
		return ErrNotFound
	}
	next := make(map[string]Dashboard, len(s.all))
	for k, v := range s.all {
		if k != name {
			next[k] = v
		}
	}
	if err := s.persist(next); err != nil {
		return err
	}
	s.all = next
	return nil
}

func (s *Store) persist(m map[string]Dashboard) error {
	b, err := json.MarshalIndent(sorted(m), "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(s.path)); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
