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
