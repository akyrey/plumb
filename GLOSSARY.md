# Glossary

**App**: One of the team's services whose logs are monitored. Each App writes its own log stream per Environment.

**Environment**: A deployment stage of the Apps, such as staging or production. All Environments live in the same AWS account and region and are told apart only by the names of their log groups.

**AWS Session**: A named way of signing in to AWS: an alias plus SSO start URL, account, role and region. Each user keeps their own and picks the one plumb uses; the team's `plumb.yaml` can provide one more. _Avoid_: profile, connection (the code's `awsx.Connection` is the runtime switch, `awsx.Session` the SSO sign-in behind one AWS Session).

**Team Config Source**: Where plumb reads the team config (`plumb.yaml` and the Saved Queries) from: _plumb's own_ folder (started from the example config), a _local folder_ such as a clone of the team's repository, or a _git repository_ plumb clones and pulls itself, which is read-only. Each user picks one in the UI. _Avoid_: config dir, config folder (only one kind of source).

**Log Group**: The CloudWatch container holding the logs of one App in one Environment, or shared by every Environment (such as `/global/{app}`). Users don't pick Log Groups directly: the tool works them out from the App and the Environment, through the team's log group patterns.

**Log Entry**: One structured (JSON) record written by an App, such as a request, an error or a job event.

**Request**: One inbound API call together with all the work it causes, including the Jobs it starts. Every Log Entry it produces shares the same request id.

**Canonical Field**: A team-wide name for one piece of information, such as request id or account, that may be stored under a different key in each kind of Log Entry. Pivots and query parameters always use Canonical Fields.

**User**: The end user authenticated through SSO on whose behalf a Request runs. Not to be confused with the API client (an API key, say) that makes the call.

**Log Source**: Which producer wrote a Log Entry, as the team config declares them; for example _Access_ (the web server's record of each HTTP request), _Gateway_ (the API gateway's record of each Request) or _Application_ (the services' own logs). _Avoid_: log kind, log type.

**Execution Context**: Where Application code was running when it wrote an entry: _WEB_ (serving an HTTP request) or _TASK_ (a background Job). _Avoid_: kind, which is only a raw field name.

**Endpoint**: An API operation, identified by HTTP method plus route name (for example `GET /v1/categories`). It never refers to a raw URL path.

**Request Set**: A bounded collection of Requests picked out by one Drill-down step, such as the Requests to one Endpoint that failed. The next step uses it to look at those Requests' Log Entries from any Log Source.

**Saved Query**: A named, reusable query shared with the team. It doesn't depend on an Environment and runs against whichever Environment and Apps are selected when it runs.

**Drill-down**: Going from a broader query to a narrower one by acting on a value in the results, for example from errors per endpoint to the errors of one endpoint.

**Pivot**: The field a Drill-down narrows on, such as endpoint, request, user, account or error type.

**Trail**: The ordered chain of Drill-down steps taken in one investigation. The user can go back to any earlier step without losing its context.

**Live Tail**: Watching new Log Entries as they arrive, instead of querying past ones.

**Job**: One background unit of work a Request started, identified by its job id (a UUID that stays the same across retries). A Job can have several attempts, each with a start and, unless it was killed or is still running, a finish or a failure. _Avoid_: task (TASK is the Execution Context Jobs run in).

**Request Timeline**: A visual view of one or more Requests over time: the HTTP part, its Jobs and their attempts, and a mark for every Log Entry. One Request is shown as lanes (per Log Source, Execution Context and Job); a Request Set as stacked rows, one per Request.

**Message Pattern**: A template that many Log Entries share once their variable parts (ids, numbers, times) are replaced by tokens such as `<*>`, found by Logs Insights' `pattern` command. Grouping by pattern counts the entries behind each template; showing a pattern's entries lists them. _Avoid_: cluster, signature.

**Stuck Job**: A Job whose last attempt started but logged no finish or failure for longer than the team's threshold (`timeline.jobs.stuckAfter`, 15 minutes by default). It may have been killed, timed out silently, or still be running far too long.

**Board**: The Endpoint health overview plumb opens on: per Endpoint, Request volume, error rates and latency over the selected Environment, Apps and time range, with Endpoints over the team's thresholds flagged. Declared once in the team config; each row opens a Trail. _Avoid_: dashboard.

**Baseline**: What a step's result is compared against to see what is new or changed: the same query over an earlier time range (the previous period, the same time yesterday or last week, or a custom range) or in another Environment. Running it is a second billed query. _Avoid_: reference, control.

**Profile**: A summary of one value of a profiled Canonical Field (such as one account or one API key) over the selected Environment, Apps and time range: Request volume over time, error rates, top Endpoints, the values of the other profiled fields seen with it and recent errors. The team config lists which fields are profiled. It is a Trail step; each figure opens a Drill-down in a new tab. _Avoid_: customer page, dashboard; not an AWS profile (see AWS Session).
