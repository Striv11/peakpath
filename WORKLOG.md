# Work log

Newest entries at the bottom. Each entry records what actually changed, what was learned, and what comes next.

## 2026-12-07 — Day 1
- Chose a self-hostable analytics engine (Go, stdlib only) from the backlog's commercial section; the last projects were mostly browser/TS.
- Built `internal/store`: dictionary-encoded columnar table, filtered Scan (binary search on sorted time), and a segment codec with zigzag-delta varints.
- Tests: validation, filters, unsorted input, round trip, all-truncations-error, compression ratio, plus a decode fuzz target.
- Next: WAL and segment flush with crash recovery (day 2).

## 2026-12-08 — Day 2
- Added `internal/store/wal.go` (CRC32C-framed append-only log, torn-tail truncation on open) and `db.go` (`DB`: Open/Append/Flush/Scan/Close over segments + memtable).
- Flush is crash-safe by ordering: temp file + fsync + rename, then a new WAL with sequence+1; stale WALs (seq <= newest segment) are dropped on open, avoiding duplicates.
- Tests: recovery after reopen, truncating the WAL at *every* byte offset recovers exactly the complete prefix and stays writable, mid-log corruption, crash between rename and WAL cleanup, leftover .tmp, corrupt segment fails Open, scans across segments+memtable.
- Learned: a bad record mid-log discards the rest of that WAL; acceptable for now, documented in README.
- Next: ingest API with API-key auth, batch limits, httptest per status code (day 3).

## 2026-12-09 — Day 3
- Added `internal/api`: `POST /v1/events` with batch limit (1000, 413), body cap (1 MiB, 413), API-key auth (`X-API-Key` or Bearer; 401), method check (405), strict JSON (unknown fields/trailing data -> 400) and all-or-nothing validation (400 with event index).
- `cmd/peakpath` now runs the server: `-addr`, `-data`, `-sync`, keys from `PEAKPATH_API_KEYS`; refuses to start without keys.
- Tests: table-driven httptest per status code, no partial storage on rejection, storage-error path, real `store.DB` integration. Smoke-tested the binary with curl.
- Learned: the WAL has no multi-event atomicity, so a mid-batch storage failure can leave a prefix stored; the 500 message reports the count.
- Next: funnels (ordered steps, conversion window) with hand-computed fixtures (day 4).

## 2026-12-10 — Day 4
- Added `internal/query.Funnel`: ordered, windowed funnels over any `Scan`-able source. Per user, every step-1 event is an attempt start with greedy earliest matching; the user counts at the deepest step reached by any attempt. Output has users, from_prev, from_first and dropped per step.
- Added `POST /v1/funnel` (auth, 400/401/405/413, 501 if the sink is not queryable).
- Tests: hand-computed 8-user fixture (wrong order, outside window, stale first attempt, steps before the start), window boundary, repeated step names, start range, out-of-order storage and timestamp ties, empty table, bad specs, endpoint status codes plus a real `store.DB` integration.
- Learned: my first hand count of the fixture was wrong (a user doing view, buy, cart still reaches cart); the code was right and I fixed the expectation after re-deriving it.
- Next: retention cohorts by UTC first-seen day (day 5).

## 2026-12-11 — Day 5
- Added `query.Retention`: cohorts by UTC first-seen day, N-day matrix (counts and rates), optional event filter, `from`/`to` select cohorts. Added `POST /v1/retention` (same auth/status codes as funnel).
- Design call: first-seen is global, not clipped to `from`, so returning users are not mistaken for new ones when a range is given.
- Tests: hand-computed 5-user fixture, event filter, range semantics, empty table/range (`[]` not null), single user, midnight boundary (23:59:59.999 vs 00:00), out-of-order storage, bad specs, endpoint status codes plus a real `store.DB` integration.
- Learned: retention holds per-user day sets in memory; fine for v1, a streaming/columnar version is a possible stretch.
- Next: embedded dashboard and saved dashboard definitions (day 6).

## 2026-12-12 — Day 6
- Added `internal/dashboard`: validated, file-backed saved dashboards (funnel/retention panels whose specs are checked against the query endpoint rules). Writes are temp+fsync+rename; a failed write leaves in-memory state unchanged. Limits: 100 dashboards, 50 panels.
- Added `/v1/dashboards` (list) and `/v1/dashboards/{name}` (GET/PUT/DELETE), key-protected, and the embedded single-file UI at `/` (bars for funnels, heat table for retention, editor for definitions). `main` stores `dashboards.json` in the data dir.
- Security calls: page is public but data-free, strict CSP, all rendering via `textContent` (a test forbids `innerHTML`), key kept in memory only.
- Tests: store persistence/reopen, validation table, limits, failed-persist rollback, corrupt file; endpoint lifecycle and every status code; UI headers, HEAD/POST/404. Smoke-tested the binary with curl.
- Learned: `store.Open` deletes `*.tmp` in the data dir, which is harmless for `dashboards.json.tmp` (a leftover is just an unfinished write). The JS is not covered by automated tests (no browser in the gate).
- Next: `peakpath demo` with 50k synthetic events, Go benchmarks for ingest and scan, README numbers (day 7).

## 2026-12-13 — Day 7
- Added `internal/demo` (seeded synthetic event generator, text report) and `peakpath demo` (seeds 50k events into a temp dir, prints funnel + weekly retention, serves the dashboard with a random throwaway key; `-serve=false`, `-events`, `-addr`).
- Added benchmarks: table/WAL append, scan (time-range vs full) and funnel/retention over 50k events; numbers in README.
- Tests: generator is deterministic, seed-sensitive and always valid; report contains expected sections and no NaN.
- Learned: the time-range scan is ~10x faster than full scan thanks to binary search, as designed; WAL append without fsync is ~1.6 µs.
- Next: plan complete. Stretch ideas added to PLAN.md (streaming retention, event properties, compaction).
