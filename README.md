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

Status: the in-memory columnar table and segment codec (`internal/store`) exist; the rest follows [PLAN.md](PLAN.md).

## Setup
Requires Go 1.22+.
```
bash check.sh        # gofmt check, go vet, tests with -race
go run ./cmd/peakpath
```

## Demo
Planned (day 7): `go run ./cmd/peakpath demo` seeds 50k synthetic events, prints a signup funnel and a weekly retention table, and serves the dashboard on localhost.

## Design decisions & trade-offs
- Standard library only: no supply-chain surface, easy to audit.
- Dictionary-encode user and event name; delta+zigzag varint for timestamps (events arrive nearly ordered, so deltas are tiny). Tests assert >3x compression vs a naive layout.
- Scan binary-searches the time column while data is sorted and falls back to a linear scan if out-of-order events arrive.
- Event properties are deferred to keep v1 focused on the funnel/retention core.

## Roadmap
- [x] Columnar table, dictionary + delta encoding, segment codec (day 1)
- [ ] WAL, flush, crash recovery
- [ ] Ingest API with API-key auth
- [ ] Funnels, retention
- [ ] Dashboard builder
- [ ] Benchmarks and demo

## License
MIT. See [LICENSE](LICENSE).
