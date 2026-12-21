# The Endpoint health board is declared in plumb.yaml, and plumb writes its queries

Status: accepted (2026-12-18)

Opening plumb used to show an empty query. The first thing most investigations want is an overview: which Endpoints are busy, failing or slow right now. We added an **Endpoint health board**: per Endpoint, for the selected Environment, Apps and time range, the Request count, the share of 5xx and 4xx responses, and latency p50/p95/p99, with rows over the team's thresholds flagged. Each row opens a normal Trail in a new tab: the Endpoint's entries, or its failing Requests as a Request Set (ADR 0003).

The board is one `board:` section of `plumb.yaml`:

```yaml
board:
  source: usage                       # Log Source with one entry per Request
  latency: { path: Latency, unit: ms }
  trend: true                         # one more query, for sparklines
  failing: request-set-logs           # Saved Query opened on failing Requests
  minRequests: 10
  thresholds: { serverErrorPercent: 2, clientErrorPercent: 15, p95Ms: 500, p99Ms: 1000 }
```

plumb **writes the board's queries itself** from the `endpoint` and `status` Canonical Fields (fixed names, like `request_id` for Request Sets) and the latency path. The board groups by the parts of `endpoint` (method and route), counts errors with `sum(status >= 400)` and `sum(status >= 500)`, and takes `pct(latency, 50|95|99)`, all in one query; the sparklines are a second query with `bin()`, only when `trend` is on.

The board is a **Trail step** (`mode: board`), not a separate page. It gets URL round-trips (the sort is stored in the step), tabs, the result cache, cancelling, the production confirmation and bytes scanned without new machinery. The sparkline query takes the place of the histogram query beside it.

## Alternatives rejected

- **A board that points at a Saved Query plus column names and thresholds.** It is more flexible, but Saved Query text can't use Canonical Fields in `stats`, so each team would hardcode raw keys (`method`, `route`, `status`) again, which is what ADR 0002 avoids. plumb would also have to trust the query to return the columns the board reads, and the drill-down from a row would have to guess which filters a row means.
- **Several boards (`boards/*.yaml`).** Nobody has asked for a second one yet. If a team does, `board:` can become a list without changing the query compiler.
- **Three queries (all, 4xx, 5xx) instead of `sum(<condition>)`.** Each would scan the same bytes, so the board would cost three times as much.
- **A Canonical Field for latency.** Only the board reads it, from one Log Source, so a path in that source (as `timeline.request.duration` does) is enough.

## Consequences

- The board needs Canonical Fields named `endpoint` and `status` with paths in its source. `plumb validate` says which one is missing.
- `sum(status >= 500)` relies on Insights counting a true comparison as 1. AWS's own examples use it, but it should be checked against real Gateway logs.
- On a dangerous Environment (production) over more than `guardrails.defaultRange`, the board waits for **Run** instead of running when the tab opens. The server's `confirmRangeOver` confirmation still applies on top.
