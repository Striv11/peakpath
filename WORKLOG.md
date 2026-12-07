# Work log

Newest entries at the bottom. Each entry records what actually changed, what was learned, and what comes next.

## 2026-12-07 — Day 1
- Chose a self-hostable analytics engine (Go, stdlib only) from the backlog's commercial section; the last projects were mostly browser/TS.
- Built `internal/store`: dictionary-encoded columnar table, filtered Scan (binary search on sorted time), and a segment codec with zigzag-delta varints.
- Tests: validation, filters, unsorted input, round trip, all-truncations-error, compression ratio, plus a decode fuzz target.
- Next: WAL and segment flush with crash recovery (day 2).
