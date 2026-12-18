# The Jobs view aggregates projected lifecycle lines in the browser, not Insights `stats`

Status: accepted (2026-12-18)

The Request Timeline (ADR 0004) shows the Jobs of one Request. To see Jobs across an Environment, Apps and time range (which job fails most, which retries, which are stuck, how long attempts take) we need figures per job name: runs, attempts, failures, retries, attempt duration p50/p95/max, and stuck Jobs.

We run **one Insights query** per Jobs step (run mode `jobs`, `query.Compiler.Jobs`), compiled from the `timeline.jobs` Match conditions:

```
<Log Sources, Drill-down filters, the step's filtering prefix>
| filter ispresent(<jobs.id>) and ((<start>) or (<end>) or (<failed>))
| fields @timestamp, @log, <jobs.id> as plumb_job_id, <jobs.name> as plumb_job_name,
         coalesce(<request_id paths>) as plumb_request_id, <every path the matches test>
| sort @timestamp desc
```

It returns only the lifecycle lines, projected to a handful of short fields (no `@message`), always at the 10,000-row maximum. The browser (`web/src/lib/jobs.ts`) tells start, end and failed lines apart with the same Match rules as the Timeline, pairs them into attempts with the Timeline's own `attemptsOf`, and computes every figure, the per-name table and the list of one name's Jobs from those rows. Drilling into a name, filtering (stuck only, failed only) and sorting reuse the cached rows: no new query.

A Job is **stuck** when its last attempt has a start but no finish and started at least `timeline.jobs.stuckAfter` (default 15 minutes) before the end of the window (or now, if sooner).

## Alternatives rejected

- **Insights `stats` queries** (`count(*)`, `pct(...)` by job name). Insights can't tell the attempts of one Job apart, so per-attempt durations, retries and "last attempt has no finish" need the individual lines anyway. Insights has no conditional expressions to classify start/end/failed lines inside one `stats`, so the figures would take a query per Match condition plus one for durations: each query scans, and is billed for, the same bytes again. Bytes **scanned** are what Insights bills; the projection already keeps bytes **transferred** small.
- **Raw entries** (`@message`). Same scan cost, many times the transfer, and the 10,000-row limit is reached sooner because every line a Job writes would come back, not just its lifecycle lines.
- **A histogram for Jobs steps.** It would scan the same logs a second time for a chart the view doesn't need, so Jobs steps have none.

## Consequences

- At most 10,000 lifecycle lines (about 5,000 attempts) per step. Lines come newest first, so when the limit is hit the oldest Jobs are missing or lose their start; the view says the counts are lower bounds and suggests a narrower range or fewer Apps. A Job whose start was not seen has no duration.
- The browser classifies lines by the projected match fields, read by their path as the column name. A path with characters such as `-` is backtick-quoted in the query; that its column comes back under the plain path is assumed, not yet checked against real Insights.
- Without `timeline.jobs` the server refuses to compile a Jobs step and says what to add to plumb.yaml.
