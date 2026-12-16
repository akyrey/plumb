# Request Timeline: implementation plan

Design: [ADR 0004](adr/0004-request-timeline-is-a-view.md). Agreed in a design session on 2026-12-16.

**Status (2026-12-16):** phases 1–6 implemented on `feat/request-timeline`. Still open: the real job field names (placeholders in `examples/team-config/plumb.yaml`, marked TODO).

## Scope

**In:**
- A timeline for one Request and a stacked one for a Request Set.
- HTTP bar.
- Job bars with their attempts.
- Entry ticks, a level filter, sort options, aligned or absolute time.
- Apps, when a Request spans several.
- Per-step time window.
- Opens from a request id value, from the "Request timeline" and "Logs of a Request Set" Saved Queries, and from a Table ⇄ Timeline toggle.

**Out:**
- Live Tail.
- Comparing two Requests.
- Export from the timeline.
- Nested Jobs.
- A form editor for `timeline:` (edit it in the raw plumb.yaml tab).

**Open:** the real job field names and messages. The example config and the demo use placeholders until then.

## Phases

### 1. Team config: `timeline:` section (Go)
- `config.Timeline` holds:
  - `Request`: `source`, `duration{path, unit: s|ms}`;
  - `Jobs`: `id`, `name`, `start`, `end`, `failed` (each a `Match`).
- Every part is optional.
- `Validate` checks:
  - `request.source` is a known Log Source;
  - `unit` is `s` or `ms`;
  - paths aren't empty;
  - `jobs.id`, `jobs.start` and `jobs.end` are given together;
  - each Match has at least one condition.
- `SavedQuery.View` (`table` | `timeline`), validated.
- `configSummary.timeline` is sent to the UI.
- Tests are table-driven, in `config_test.go`.

### 2. Demo data and example config
- The demo writes `job.processing` / `job.processed` / `job.failed` with `context.job_uuid`, and the job writes a line of its own while it runs.
- Some jobs are retried.
- One job never finishes.
- Some Requests call a second App with the same request id.
- `examples/team-config/plumb.yaml` gets a `timeline:` section.
- Both timeline Saved Queries get `view: timeline` and `fields @timestamp, @message, @log`.

### 3. Timeline model (`web/src/lib/timeline.ts`, pure, unit-tested)
- `buildTimeline(rows, cfg, apps)`, where `rows` are the parsed DisplayRows. It returns Requests, each with:
  - its App(s);
  - the HTTP span (`exact` or `inferred`);
  - its Jobs (attempts with status `ok|failed|open`, open on either side);
  - lanes;
  - ticks (time, source, level, row index).
- It matches entries to a Job by id first, then by time; anything left goes to the unattributed lane.
- `sortRequests` (total, start, http, jobs, errors) and `levelRank`.
- `incompleteRequests` when the result hit the row limit.

### 4. Trail and session
- `Step` gets these optional fields: `view`, `align`, `sort`, `minLevel` and `range`.
- `decodeTrail` validates them.
- The run uses `step.range ?? ctx.range`, and the cache key includes it.
- New actions:
  - `T.openTimeline(t, cfg, requestId, at)`: a new step filtered to the Request, with range [at−5m, at+6h], `limit: 10000` and `view: 'timeline'`;
  - `T.setView` (patches the current step in place);
  - `T.widenRange`.
- A Saved Query with `view: timeline` starts in that view, with `limit: 10000`.

### 5. UI
- `Timeline.svelte`: a canvas renderer.
  - It draws only the visible rows, plus the axis.
  - Hit-testing comes from the model.
  - Hover shows a tooltip; click selects the row.
  - Panel header: sort, aligned/absolute, level, Widen to 24h.
  - An accessible list mirrors the click targets.
  - Clicking a stacked row's label calls `openTimeline` for that Request.
- `Results.svelte`: the timeline panel above the table, collapsible and resizable (layout key), with the selected row synced both ways.
- `ValueMenu`: **Open timeline** on values of the request id field.
- `StepEditor` or the Results header: a Table ⇄ Timeline toggle, enabled when the step is filtered to one Request or holds a Request Set.

### 6. Docs and tests
- Glossary: **Job**, **Request Timeline**.
- DECISIONS: D36 onward.
- README: usage row, `timeline:` config.
- Vitest for the model, Trail and URL.
- Go tests for config.
- Playwright: open the timeline from a request id in demo mode, switch views, and drill from stacked to single.
