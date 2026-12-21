# The Request Timeline is a way to view entries, not a query of its own

Status: accepted (2026-12-16)

Looking at one Request means reading Access, Gateway and Application entries together, along with the Jobs the Request queued, and seeing how long each part took. A flat table sorted by time shows the entries but not the shape: when the response went out, when each Job started, which attempt failed, and where the gaps are. The same question comes up for a Request Set: which Requests were slow, and was it the HTTP part or the Jobs?

We draw a **Request Timeline** from the same rows an entries step already returns. The Timeline is a setting on the Trail step (`view: 'timeline'`), shown in a panel above the usual entries table. The backend query, the compiler and the result cache are unchanged: the Timeline is computed in the browser from `@timestamp`, `@source`, `@log` and the parsed `@message`. One component draws both one Request (a lane per Log Source, Execution Context and Job) and a Request Set (one row per Request, stacked).

What the Timeline must know about the logs lives in a new `timeline:` section of `plumb.yaml`, as with Log Sources and Canonical Fields (ADR 0002):

- where the HTTP part's duration is (`request.source`, `request.duration.path`, `request.duration.unit`);
- how Jobs are recognised (`jobs.id`, `jobs.name`, plus `start`, `end` and `failed` conditions in the Log Source `match` syntax).

Without that section the Timeline still draws the entries as markers, just with no Job bars.

A Timeline step can carry its own time range, which overrides the Trail's shared Context (D20). That way a Request's Jobs, which can run hours after the response, are not cut off by the range the investigation started with.

## Alternatives rejected

- **A backend endpoint that returns spans.** It would duplicate the compiler and Request Set logic and add a second cache, only to save the browser some arithmetic on at most 10,000 rows.
- **Building the Timeline from Insights `stats` queries** (min and max time per Job). Insights can't tell attempts of the same Job apart, and every view setting would need another billed query.
- **Fixing the Job conventions in code** (such as a queue library's `JobProcessing` / `JobProcessed` events). Every team logs Jobs differently, and the rest of plumb already keeps assumptions about the logs in the team config.

## Consequences

- A Request Set's Timeline is limited to the 10,000 rows Insights returns. Requests that may be cut off are flagged, and opening one runs a complete query of its own.
- No parent/child link between Jobs is logged, so Jobs are drawn side by side, not nested.
- Lines a Job writes while it runs are matched to the Job by its id when they carry it. If they don't, they're matched by time when only one Job could fit, and otherwise go in a shared "TASK (unattributed)" lane.
