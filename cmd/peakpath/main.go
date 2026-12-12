// Command peakpath is a self-hostable product analytics server.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Striv11/peakpath/internal/api"
	"github.com/Striv11/peakpath/internal/dashboard"
	"github.com/Striv11/peakpath/internal/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "demo" {
		runDemo(os.Args[2:])
		return
	}
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	dir := flag.String("data", "./data", "data directory")
	sync := flag.Bool("sync", false, "fsync the WAL on every append")
	flag.Parse()

	// Keys come from the environment so they stay out of process listings.
	var keys []string
	for _, k := range strings.Split(os.Getenv("PEAKPATH_API_KEYS"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	db, err := store.Open(*dir, store.Options{SyncWrites: *sync})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	dash, err := dashboard.Open(filepath.Join(*dir, "dashboards.json"))
	if err != nil {
		log.Fatal(err)
	}
	srv, err := api.New(db, api.Config{APIKeys: keys, Dashboards: dash})
	if err != nil {
		log.Fatalf("%v (set PEAKPATH_API_KEYS=key1,key2)", err)
	}
	hs := &http.Server{Addr: *addr, Handler: srv, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second}
	log.Printf("peakpath listening on %s", *addr)
	log.Fatal(hs.ListenAndServe())
}
