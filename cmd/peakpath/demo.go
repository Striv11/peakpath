package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Striv11/peakpath/internal/api"
	"github.com/Striv11/peakpath/internal/dashboard"
	"github.com/Striv11/peakpath/internal/demo"
	"github.com/Striv11/peakpath/internal/store"
)

// runDemo seeds synthetic events into a temporary data directory, prints a
// funnel and retention report, and (unless -serve=false) serves the dashboard
// with a throwaway API key. Nothing leaves the machine.
func runDemo(args []string) {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	n := fs.Int("events", 50000, "number of synthetic events")
	serve := fs.Bool("serve", true, "serve the dashboard after printing the report")
	fs.Parse(args)

	dir, err := os.MkdirTemp("", "peakpath-demo-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	db, err := store.Open(dir, store.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	start := time.Now()
	for _, e := range demo.Generate(*n, 1) {
		if err := db.Append(e); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("Seeded %d events in %s\n\n", db.Len(), time.Since(start).Round(time.Millisecond))
	rep, err := demo.Report(db)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(rep)
	if !*serve {
		return
	}

	kb := make([]byte, 12)
	if _, err := rand.Read(kb); err != nil {
		log.Fatal(err)
	}
	key := hex.EncodeToString(kb)
	dash, err := dashboard.Open(filepath.Join(dir, "dashboards.json"))
	if err != nil {
		log.Fatal(err)
	}
	srv, err := api.New(db, api.Config{APIKeys: []string{key}, Dashboards: dash})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("\nDashboard: http://%s/  (API key for this session: %s)\nCtrl-C to stop; data is discarded on exit.\n", *addr, key)
	hs := &http.Server{Addr: *addr, Handler: srv, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
	log.Fatal(hs.ListenAndServe())
}
