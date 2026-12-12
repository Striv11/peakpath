# Plan

Seven-day arc. Every milestone has acceptance criteria that can be checked by a test or a command.

| Day | Milestone | Acceptance criteria | Status |
|-----|-----------|---------------------|--------|
| 1 | Columnar store | Append validates events; Scan filters by time range and name; Encode/Decode round-trips; every truncated segment errors without panic; >3x compression test; `bash check.sh` passes | [x] |
| 2 | Durability | WAL with CRC per record; flush memtable to segment files; reopen after simulated crash (torn WAL tail) recovers all fully written events | [x] |
| 3 | Ingest API | `POST /v1/events` accepts batches (max size enforced), API-key auth, 400 on invalid events; httptest tests for each status code | [x] |
| 4 | Funnels | Ordered multi-step funnel with a conversion window; per-step counts and drop-off verified against a hand-computed fixture | [x] |
| 5 | Retention | Cohort by first-seen day, N-day retention matrix; fixture-verified, UTC day bucketing, edge cases (single user, empty range) | [x] |
| 6 | Dashboard | Embedded HTML/JS page served at `/`, queries via the JSON API, saved dashboard definitions persisted to disk | [x] |
| 7 | Benchmarks and demo | `peakpath demo` seeds 50k events and prints funnel + retention; Go benchmarks for ingest and scan documented in README; docs finalised | [x] |

## Stretch
- Event properties and breakdown-by queries
- Segment compaction
- Streaming/columnar retention (avoid per-user day sets in memory)
- Demo: add a `-seed` flag and a screenshot in the README
