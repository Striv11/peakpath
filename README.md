# peakpath

> A self-hostable product analytics engine in Go: event ingest, a columnar store, funnels, retention cohorts and a dashboard, all in one dependency-free binary.

![CI](https://github.com/Striv11/peakpath/actions/workflows/ci.yml/badge.svg)

## Problem
Small teams want to answer "where do users drop off?" and "do they come back?" without shipping user data to a third party or running a ClickHouse + Kafka stack. peakpath is a single binary you can run on a $5 VPS.

## Motivation
Analytics queries scan a few columns across many rows, so a columnar layout wins. The project explores dictionary encoding, delta/varint compression, append-only durability (WAL + immutable segments), and the query semantics of funnels (ordered, windowed step matching) and retention (cohort bucketing by time zone-stable days).

## Architecture
```
 HTTP POST /v1/events ──► validate ──► WAL ──► memtable (columnar Table)
                                                  │ flush
                                                  ▼
                                          immutable segments
 /v1/funnel, /v1/retention ──► Scan(filter) ──► query engine ──► JSON ──► dashboard
```
Invariants: a stored event always passed validation; segments decode or fail with `ErrCorrupt` (never panic); queries are read-only.

Status: the columnar table, segment codec and durable `DB` (WAL + segment flush + crash recovery) in `internal/store`, the ingest API in `internal/api`, funnels and retention in `internal/query`, and the dashboard (`internal/dashboard`, embedded page) exist; the rest follows [PLAN.md](PLAN.md).

## Setup
Requires Go 1.22+.
```
bash check.sh        # gofmt check, go vet, tests with -race
PEAKPATH_API_KEYS=key1,key2 go run ./cmd/peakpath -addr 127.0.0.1:8080 -data ./data
```

## Ingest API
```
curl -X POST localhost:8080/v1/events -H 'X-API-Key: key1' \
  -d '{"events":[{"time":1700000000000,"user":"u1","name":"signup"}]}'
```
`time` is Unix ms. Auth via `X-API-Key` or `Authorization: Bearer`. Responses: `202 {"accepted":n}`, `400` malformed/empty/invalid (nothing stored; the bad event index is reported), `401`, `405`, `413` (over 1000 events or 1 MiB), `500` storage failure.

## Funnel API
```
curl -X POST localhost:8080/v1/funnel -H 'X-API-Key: key1' \
  -d '{"steps":["view","cart","buy"],"window_ms":86400000,"from":1700000000000}'
```
Returns `{"steps":[{"name","users","from_prev","from_first","dropped"}]}`. Same auth as ingest; `400` for invalid specs (2-10 steps), `413`, `405`, `401`.

Semantics: a user counts for the deepest step reached in order, where the whole attempt (first step to last matched step) fits in `window_ms` (inclusive; 0 = unlimited). Attempts may start at any step-1 event, so a stale early view does not hide a later successful attempt. Repeated step names need distinct events. `from`/`to` bound when a funnel may *start*; later steps can fall after `to`. Equal timestamps are ordered by storage order.

## Retention API
```
curl -X POST localhost:8080/v1/retention -H 'X-API-Key: key1' \
  -d '{"days":7,"event":"open","from":1700000000000}'
```
Returns `{"cohorts":[{"day","size","retained":[...],"rates":[...]}]}`, one row per UTC day that had new users, sorted by day; `retained[k]` is how many of the cohort were active k days later (`retained[0]` = `size`). `days` is 1-90; `event` is optional (default: any event). Same auth and error codes as funnel.

Semantics: days are UTC days. A user's cohort is the day of their first stored event (of the chosen `event`), regardless of `from`; `from`/`to` only select which cohorts are reported, so a long-time user is never counted as new. Columns beyond the end of the data count zero (they are not marked as unknown).

## Dashboard
Open `http://127.0.0.1:8080/` and enter an API key. The page is a single embedded HTML file (no build step, no external requests) that renders funnel panels as bars and retention panels as a heat table by calling the JSON API; the key lives only in the page's memory. It is served without auth because it contains no data, with a strict CSP, and it renders all data via `textContent`.

Saved dashboards are named lists of panels, persisted to `<data>/dashboards.json` (atomic temp+fsync+rename, so a crash never leaves a half-written file):
```
curl -X PUT localhost:8080/v1/dashboards/Growth -H 'X-API-Key: key1' -d '{"panels":[
  {"title":"Signup funnel","type":"funnel","spec":{"steps":["signup","buy"],"window_ms":604800000}},
  {"title":"Retention","type":"retention","spec":{"days":7}}]}'
```
`GET /v1/dashboards` lists, `GET`/`PUT`/`DELETE /v1/dashboards/{name}` read, replace and remove. A panel `spec` is exactly the body of `/v1/funnel` or `/v1/retention` and is validated on save. Names: 1-64 chars of letters, digits, space, `_ . -`. Limits: 100 dashboards, 50 panels each. Codes: `400` invalid, `401`, `404`, `405`, `409` (dashboard limit), `413`, `500`.

## Demo
```
go run ./cmd/peakpath demo                # seed, print report, serve the dashboard
go run ./cmd/peakpath demo -serve=false   # just print the report
```
Seeds 50k deterministic synthetic events (`-events N`) into a temp directory, prints a signup→view→cart→buy funnel and a weekly retention table, then serves the dashboard on `-addr` with a random throwaway API key printed to the terminal. Data is deleted on exit; no network calls.

## Benchmarks
`go test ./internal/store ./internal/query -run xxx -bench .` (2-core AMD EPYC VM, Go 1.22+, indicative only):

| Benchmark | Result |
|-----------|--------|
| Table append (memtable only) | ~64 ns/event |
| DB append (WAL, no fsync) | ~1.6 µs/event (~600k events/s) |
| Scan 100k rows, 10% time range | ~44 µs (binary search on time) |
| Scan 100k rows, full | ~0.44 ms |
| Funnel (4 steps), 50k events | ~9.6 ms |
| Retention (7 days), 50k events | ~7.2 ms |

With `-sync` every append fsyncs, so throughput is bounded by the disk, not the code.

## Design decisions & trade-offs
- Standard library only: no supply-chain surface, easy to audit.
- Dictionary-encode user and event name; delta+zigzag varint for timestamps (events arrive nearly ordered, so deltas are tiny). Tests assert >3x compression vs a naive layout.
- Scan binary-searches the time column while data is sorted and falls back to a linear scan if out-of-order events arrive.
- WAL records are `[len][crc32c][payload]`. On open, replay stops at the first torn or checksum-failing record and truncates there, so a crash mid-write loses only the unfinished event (a corrupt record mid-log also drops what follows it). Flush writes `seg-N.pkp.tmp`, fsyncs, renames atomically, then switches to `wal-(N+1).log`; a WAL numbered <= the newest segment is known to be flushed and is discarded on open, so a crash between rename and cleanup cannot duplicate events. `SyncWrites` trades throughput for per-append fsync.
- Ingest validates the whole batch before appending anything, so bad input never half-applies. The server refuses to start with no API keys, keys are compared via SHA-256 + constant-time compare, and keys come from the environment, not flags. A storage failure mid-batch reports how many events were already durable (no cross-event transaction in the WAL).
- Event properties are deferred to keep v1 focused on the funnel/retention core.

## Roadmap
- [x] Columnar table, dictionary + delta encoding, segment codec (day 1)
- [x] WAL, flush, crash recovery (day 2)
- [x] Ingest API with API-key auth (day 3)
- [x] Funnels (day 4)
- [x] Retention (day 5)
- [x] Dashboard and saved dashboards (day 6)
- [x] Benchmarks and demo (day 7)

## License
MIT. See [LICENSE](LICENSE).
