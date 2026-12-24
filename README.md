# plumb

A local web UI for **CloudWatch Logs Insights** that makes it easy to drill down into the logs of your services: start broad, narrow down one click at a time, then go back up without losing your place.

- **One toggle between staging and production.** Saved Queries never mention a log group: plumb works them out from the App and the Environment.
- **Typed parameters.** Saved Queries take `{{account}}`, `{{request}}` and similar, and plumb shows a small form to fill them in.
- **Canonical Fields.** "Request id", "account" and others mean the same thing in, say, your web server, API gateway and application logs, even though each stores them under a different key. Click a request id anywhere and you get every entry of that Request, background jobs included.
- **A Trail of Drill-down steps** (filter, exclude, group by, group by Message Pattern, show entries, declared follow-ups, Request Sets). The Trail lives in the URL, so you can paste it to a teammate.
- **An Endpoint health board** to start from: Requests, 5xx/4xx rates and latency percentiles per Endpoint, with the ones over the team's thresholds flagged.
- **Live Tail** that starts from whatever step you're on.
- **Compare with a Baseline** (the previous period, yesterday, last week, or another Environment) to see which groups or Message Patterns are new, gone or changed.
- **Cost safeguards.** plumb shows the bytes scanned for each query, applies a default time range, and asks before a long production query.

Vocabulary: [GLOSSARY.md](GLOSSARY.md). Design decisions: [docs/adr](docs/adr) and [docs/DECISIONS.md](docs/DECISIONS.md).

## Try it without AWS

```sh
make demo          # builds bin/plumb and opens http://localhost:7878 with synthetic logs
```

## Install

**macOS app** (native window, includes the `plumb` CLI):

```sh
brew install --cask akyrey/tap/plumb
```

**CLI only / Linux:** download the archive for your OS/arch from GitHub Releases, then put `plumb` on your `PATH`.

**Windows** (CLI, with the UI in your browser): download the `windows` zip from GitHub Releases, extract it and run `plumb.exe serve` in a terminal. The binary isn't signed, so SmartScreen may warn the first time: choose **More info → Run anyway**.

Building from source needs Go 1.27+ and Node 24+:

```sh
make build         # → bin/plumb (UI embedded)
```

> `go install …@latest` gives you a binary **without the UI** (placeholder page only); see DECISIONS D13.

## Set up

1. **AWS sign-in (IAM Identity Center / SSO).** plumb signs in by itself through AWS SSO, using the `sso` section of `plumb.yaml`:

   ```yaml
   sso:
     startUrl: https://my-org.awsapps.com/start   # AWS access portal URL
     region: eu-west-1                            # region of the Identity Center instance
     accountId: "123456789012"                    # optional: account holding the log groups
     roleName: ReadOnly                           # optional: permission set to use
   ```

   `accountId` and `roleName` can be left out, here and in a session: once you're signed in, plumb lists the accounts and roles your SSO user can open and asks you to pick one. The choice is saved with the session (for the team session, in your local plumb database, since plumb never writes `plumb.yaml`), and **☁ → Change account or role…** changes it later.

   **Named sessions.** Like Leapp, you can keep several AWS connections and switch between them: the **☁** menu in the header shows the session in use and switches to another with one click; its **Manage sessions…** entry opens *AWS sessions*. Each session has an alias, an SSO start URL, SSO region, an account ID and role (both optional, see above), and an optional logs region. **Use** switches plumb to a session at once, with no restart. The `sso` section of `plumb.yaml` appears as the read-only *Team (plumb.yaml)* session and is used until you pick another. Sessions are personal: they live in your local plumb database. If neither exists, `plumb serve` still starts and asks you to add one. `plumb login`/`logout` act on the session in use.

   Click **Sign in with AWS SSO** in the UI (or run `plumb login` beforehand), approve the request in the browser page that opens and check the code matches. plumb keeps the SSO tokens in your **OS keychain** (service `plumb`; macOS Keychain, the Linux Secret Service or Windows Credential Manager) and refreshes them on its own. Role credentials are only ever held in memory. plumb **never reads `~/.aws`** (config, credentials or the SSO cache) and ignores AWS credentials in environment variables. **Sign out** in the header (or `plumb logout`) ends the session and removes the tokens from the keychain.

   The permission set needs:
   `logs:DescribeLogGroups`, `logs:StartQuery`, `logs:GetQueryResults`, `logs:StopQuery`, `logs:StartLiveTail`, `sts:GetCallerIdentity`.

2. **Run.**

   ```sh
   plumb serve
   ```

   This opens `http://localhost:7878`. The server only listens on localhost and protects its API with a per-run token. The desktop app needs no command at all.

3. **Team config.** plumb starts with its own copy of [`examples/team-config`](examples/team-config) (in `~/.config/plumb/team-config/`, without the example's placeholder `sso` section), which you can edit from **⚙ → Team config…**. To use your team's, open **⚙ → Team config source…** (in the desktop app also *File → Team Config Source…*, <kbd>⌘</kbd> + <kbd>⇧</kbd> + <kbd>O</kbd>) and pick:

   - **plumb's own**: the copy above, edited from the UI.
   - **Local folder**: a folder with `plumb.yaml`, such as your clone of the team's repository. plumb edits it; you commit.
   - **Git repository (read-only)**: a repository URL (`git@github.com:acme/plumb-config.git`, `https://…`), with an optional branch and folder inside it. plumb clones it into `~/.config/plumb/repos/`, pulls it at start and on **Pull latest**, and never changes it: the editors and *Save as Saved Query* are turned off, and changes go through the repository. plumb runs your `git`, so SSH keys and credential helpers work as in the terminal; it never prompts for a password, and refuses URLs with a token in them.

   The choice is remembered in your plumb database. If it can't be used at start (the folder is gone, the repository is unreachable and has no clone yet, the config is invalid), plumb falls back to its own copy and says why in a banner. `--config DIR` or `$PLUMB_CONFIG` still pins a folder and overrides the choice.

   A team config looks like this:

   ```
   team-config/
   ├── plumb.yaml          # log group patterns, Environments, Log Sources, Canonical Fields, guardrails, board
   └── queries/*.yaml      # Saved Queries, one per file
   ```

   Run `plumb validate --config path/to/team-config` to check one (in CI, say).

   **Log group patterns.** `logGroupPatterns` lists where the Apps' log groups are. `{app}` is required; `{env}` may be left out for log groups shared by every Environment:

   ```yaml
   logGroupPatterns:
     - "/{env}/usvcs/{app}"                                      # /production/usvcs/orders → App orders in production
     - { pattern: "/{env}/workers/{app}", app: "{app}-worker" }  # /production/workers/orders → App orders-worker
     - "/global/{app}"                                           # /global/gateway → App gateway in every Environment
   ```

   A log group belongs to the first pattern that matches it, so put the more specific ones first. `app` renames the Apps a pattern finds: when two patterns give the same App name in an Environment, plumb keeps the first log group and lists the others in a banner. The older single `logGroupPattern: "…"` still works; the settings form switches it to the list once you add a second pattern.

   **Log Sources.** Each entry gets the first of the `logSources` whose `match` holds. A match lists one or more conditions on fields, and all of them must hold:

   ```yaml
   logSources:
     - name: application
       match:
         equals: { log_type: "app" }        # exactly this value
         prefix: { logger: "app." }         # starts with
         regex: { route: '^/v[12]/' }       # matches the regular expression, anywhere unless anchored
         present: [level]                   # has the field
     - name: worker                         # plain-text lines, here a Laravel queue worker's
       match:
         regex: { "@message": 'App\\Jobs\\\S+ \.{3,} .*(RUNNING|DONE|FAIL)\s*$' }
       defaultColumns: ["@message"]
   ```

   A field is a JSON path, or `@message` for the whole line, which also works for lines that aren't JSON. Give such a Log Source `defaultColumns: ["@message"]`, or its rows look empty next to other sources' columns. Write a regex in single quotes, so YAML leaves its backslashes alone; it must be valid both in Go and in Logs Insights (no lookaheads or backreferences). Live Tail can't filter by `regex`, `present` or anything on `@message`: it says so and shows every source.

## Using it

| You want to… | Do this |
|---|---|
| See how the Endpoints are doing | plumb opens on the **Endpoint health board** (when `plumb.yaml` has a `board:` section): Requests, 5xx and 4xx share, p50/p95/p99 and a sparkline per Endpoint for the selected Environment, Apps and range. Figures over the team's thresholds are red. Click a column header to sort; the sort is in the link. **Bytes scanned** covers both of the board's queries. On production over more than the default range it waits for **Run board**. |
| Drill into an Endpoint | On the board, click the Endpoint to open its entries in a new tab, or **N failing →** to collect its 5xx Requests and open their logs as a Request Set. **Write a query instead** swaps the board for an empty query. |
| See how one customer is doing | Click a value of a profiled field, such as an Account or API key (in results or the **Fields** panel), then **Open Account profile**, or type its id into <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>K</kbd> and pick **Profile of Account …**. A new tab shows its Requests over time, 5xx and 4xx rates, top Endpoints by volume and by errors, the values of the other profiled fields seen with it (an Account's API keys, an API key's Accounts) and its recent errors by type. Every figure opens its entries in a new tab; **Failing Requests** opens its 5xx Requests as a Request Set. |
| Switch account, role or region | **☁** in the header, then pick a session (or **Manage sessions…** to add or edit one). Sign in again if its start URL is new. |
| Switch staging ↔ production | Use the Environment selector. The current step re-runs. Production gets a red banner. |
| Change the team config | **⚙ → Team config…** edits plumb.yaml. *Settings* covers the log group patterns (add, reorder, remove, rename their Apps), region, guardrails, and Environment and App labels; it also adds and removes Environment entries, hides an Environment plumb finds but you don't want in the selector, and adds, edits, reorders and removes Log Sources (a saved Log Source keeps its name, since queries and Canonical Fields refer to it); *plumb.yaml* edits the whole file. plumb checks the result like `plumb validate`, keeps comments, and never overwrites a file that changed on disk in the meantime. Commit the change yourself. A team config from a git repository is shown read-only. |
| Use another team config | **⚙ → Team config source…**: plumb's own, a local folder, or a git repository (read-only). **Pull latest** fetches the repository's newest commit; a commit with an invalid config is refused and the previous one stays in use. |
| Reload the team config | **⚙ → Reload config** re-reads plumb.yaml and the Saved Queries (after a `git pull`, say) and lists the log groups again. |
| Narrow down | Click any value in the table or the JSON panel, then **Filter** or **Exclude**. |
| See the shape of the data | Click a value, then **Group by** (uses the Canonical Field when there is one). |
| See which values are common | The **Fields** panel left of a table of entries counts the top values of the Log Source, the Canonical Fields and the level among the loaded rows (bars show the share, **N more** lists the rest, *missing* counts rows without the field). Click a value for **Filter** / **Exclude**; add any JSON path at the bottom. Counts cover only the loaded rows, never an extra query; plumb says so when the row limit cut the result. Live Tail has the panel too. Saved Queries that end in `fields` get it as well: Canonical Fields are read from their projected columns, every other column gets its own facet, and the Log Source shows when the query reads just one. |
| Go from a count to the entries | Click a row of an aggregated result, then **Show entries for this row**. |
| See what the logs keep saying | **Group by pattern** (results toolbar, on a step that lists entries) clusters similar lines into Message Patterns, most frequent first, with their share and severity; the variable parts are highlighted. The picker next to it chooses the field (`@message`, or a Log Source's message column, such as `message` for Application logs); *Group by pattern of this field* on a value does the same for any field. **Show entries** on a pattern lists the entries that match it. |
| See what's new or changed | On a grouped or pattern step, **Compare with** (results toolbar) runs the same query over a **Baseline**: the previous period, the same time yesterday or last week, a custom range, or another Environment. Grouped rows show now, baseline, Δ and Δ% per figure, with rows marked **new** or **gone**, biggest change first (click any header to sort); patterns are matched on their text; a time series gets the Baseline drawn dashed over it. The Baseline is a second billed query, so it only runs once you pick one, shows its own bytes scanned and asks first on long production ranges. It's part of the step, so the link keeps it. Raw entries can't be compared: group them first. |
| Follow a declared path | Click a value in a column that has a follow-up, then pick **↳ …**. A *Request Set* follow-up first collects the matching Requests, then opens their logs from every source. |
| Go back up | Click a breadcrumb in the Trail. Results are cached, so this is instant. |
| Close a step | Middle-click its breadcrumb, or press <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>W</kbd> to close the current one and go back to the previous step. Closing a tab's last step closes the tab. |
| Work on several queries | Each Saved Query you click opens in its own **tab** above the Trail, so the one you were on keeps its steps; clicking it again goes back to that tab. A query you open (a Saved Query, a new one, or one from *History* or *Trails*) **waits for Run**, so you can set its variables, Environment and range first; drill-downs run right away. Click a tab to switch back, **✕** or middle-click to close it. Opening something from *History* or *Trails* also opens a tab. Each tab keeps its own Environment, Apps and time range, and the tabs are remembered in this browser. |
| Jump anywhere | <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>K</kbd> (or **Search** in the header) opens the command palette. Type to find Saved Queries, saved Trails, History, the board and the Jobs explorer. Paste a value to look it up: a UUID opens that Request's Timeline (or a Job's entries), a number an Account or Status, other values any Canonical Field that can hold them. Each opens in a new tab over the current Environment, Apps and time range. |
| Start over | **+** (right of the tabs) opens a new tab on the board (or an empty ad-hoc query when there is no board). It keeps the Environment, Apps and time range. |
| Zoom in on time | Drag across the histogram or a time-series chart. |
| Share | **🔗 Copy link** copies a link that reopens the same Trail. |
| Inspect Live Tail entries | Live Tail lists entries in the same table as query results: click a row to see the whole entry. Click a value (in the table, the entry or the **Fields** panel) for **Show only this value** / **Hide this value**: local filters that narrow the buffered and incoming entries at once, without restarting the stream or starting a new billed session. They show as chips (✕ brings the entries back), and the Log Source picker is one of them. **Apply to query…** turns them into Trail filters, which restarts Live Tail; so does the menu's Filter / Exclude. |
| Use variables | Type `{{name}}` in the query. An input appears for it, with a type guessed from the name (`{{account}}` → the Account Canonical Field, `{{min_status}}` → number, otherwise text). Change the type with the picker next to it; saving keeps it. |
| Write a query | The editor colors the query, underlines mistakes (an unclosed quote or parenthesis, an unknown command or function) and completes commands, functions, fields and `{{variables}}` as you type; <kbd>Ctrl</kbd> + <kbd>Space</kbd> opens the list. <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>Enter</kbd> runs it. |
| Change a Saved Query | Open it, edit it and choose **Update Saved Query…**, which also changes its name, description, tags and Log Sources. Its follow-ups and the comments in its file stay, and plumb refuses if the file changed on disk in the meantime. **Revert** puts the saved text back. |
| Delete a Saved Query | Point at it in the sidebar and click **✕**. plumb asks first, then deletes its file; commit that and open a PR to delete it for the team. It refuses while a follow-up, the board or a profile still uses the query, and says where. Tabs opened from it stay open. |
| Group Saved Queries in folders | Put the folder in the name: `SSO/Failed logins` shows as *Failed logins* in a folder **SSO** in the sidebar, and `SSO/Login/…` nests. Click a folder to fold it; this browser remembers which are folded. Favourites stay on top and search lists every match, both with full names. A slash that starts a word, as in `Errors on /v1/users`, makes no folder. |
| Keep a query | **Save as Saved Query…** writes `queries/<id>.yaml` into your team config folder. Commit it and open a PR; plumb never commits. It's off when the team config comes from a git repository. |
| See one Request over time | Click a request id, then **Open timeline of this Request**. The Timeline draws the HTTP part, each queued Job (failed attempts red, retries on the same row, jobs with no finish hatched) and a mark for every entry, in lanes per Log Source and Job. It looks from 5 minutes before the entry to 6 hours after; **Widen to 24h** looks further. Hover for details; click a mark to select the entry in the table below. |
| Compare many Requests | A Request Set follow-up (or the **Table / Timeline** switch on it) stacks its Requests, one row each, lined up on their own start (**Clock** shows wall-clock time instead). Sort by total, HTTP time, Jobs or errors; click a Request to open its own Timeline. ⚠ marks Requests the row limit may have cut off. |
| Find flaky or hanging Jobs | **Jobs explorer** (sidebar) lists every job name in the Environment, Apps and range: runs, attempts, failures, failure rate, retries, attempt duration p50/p95/max and **stuck** Jobs (a start with no finish for over 15 minutes). Click a header to sort, **Stuck only** / **Failed only** to narrow, a name to list its Jobs, and a Job to open its Request's Timeline. Needs `timeline.jobs` in plumb.yaml. |
| Watch new entries | **▶ Live Tail** applies the step's filters where Live Tail supports them and lists any it couldn't apply. |
| Make room | Collapse a panel with the chevron in its header (▾ / «), or drag the bar between panels to resize it. Double-click a bar to reset it; **⚙ → Reset layout** restores everything. The layout is remembered per browser. |

Shortcuts: <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>K</kbd> opens the command palette; <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>Enter</kbd> runs the query; <kbd>⌘</kbd>/<kbd>Ctrl</kbd> + <kbd>W</kbd> closes the current step. In the desktop app, <kbd>⌘</kbd> + <kbd>N</kbd> starts a new query and <kbd>⌘</kbd> + <kbd>⇧</kbd> + <kbd>W</kbd> closes the window. In a browser, Chrome and Safari keep <kbd>⌘</kbd> + <kbd>W</kbd> for closing the tab, so middle-click the breadcrumb instead.

### Writing Saved Queries

```yaml
name: Account activity
description: Requests and server errors over time for one Account.
tags: [accounts]
sources: [gateway]               # Log Sources this query reads (omit for all)
params:
  - name: account
    field: account               # a Canonical Field: {{account}} becomes a full condition across sources
    required: true
  - name: min_status
    type: int                    # a plain typed literal
    default: "500"
query: |
  filter {{account}} and status >= {{min_status}}
  | stats count(*) as requests by bin(5m)
followUps:                       # declared Drill-downs offered on result values
  - on: route
    label: Logs of these requests
    query: request-set-logs
    requestSet: true             # collect the Requests behind the row, then open the target on them
```

`view: timeline` opens the query as a Request Timeline (see below); include `@log` in its `fields` so Requests that cross Apps show which App wrote what. `view: jobs` opens the Jobs explorer over the entries its `filter` commands select (for example the Jobs of one Account).

### Request Timeline

The `timeline:` section of `plumb.yaml` tells the Timeline where the HTTP duration is and how Jobs are logged. Both parts are optional; without them the Timeline shows entries as marks only.

```yaml
timeline:
  request:                       # the entry written when the response is sent
    source: access
    duration: { path: request_time, unit: s }   # s or ms
  jobs:
    id: job.id                   # same across retries
    name: job.name
    start: { equals: { message: job.started } }   # Log Source match syntax, except regex
    end: { equals: { message: job.completed } }
    failed: { equals: { message: job.failed } }
    stuckAfter: 15m              # Jobs explorer: an attempt with no finish after this is stuck (default 15m)
```

The Jobs explorer uses `timeline.jobs` too: it runs one query for the Jobs' lifecycle lines and works out every figure in the browser ([ADR 0005](docs/adr/0005-jobs-view-from-projected-lifecycle-lines.md)). It reads at most 10,000 lines (about 5,000 attempts); past that it warns that the oldest Jobs are missing.

### Endpoint health board

The `board:` section of `plumb.yaml` sets up the board plumb opens on ([ADR 0006](docs/adr/0006-endpoint-health-board-is-declared-not-written.md)). plumb writes its queries from the `endpoint` and `status` Canonical Fields, which need a path in `source`.

```yaml
board:
  name: Endpoint health            # optional
  source: gateway                  # Log Source with one entry per Request
  latency: { path: responseLatency, unit: ms }   # s or ms
  trend: true                      # sparklines: one more query, scanning the same bytes again
  failing: request-set-logs        # Saved Query opened on an Endpoint's failing Requests (Request Set)
  minRequests: 10                  # fewer Requests: never flagged
  thresholds:                      # flag an Endpoint over any of these; leave one out to never flag it
    serverErrorPercent: 2
    clientErrorPercent: 15
    p50Ms: 200
    p95Ms: 500
    p99Ms: 1000
```

The Environment, Apps and time range are never written into a query: plumb supplies them from the context.

### Profiles

A profile ([D55](docs/DECISIONS.md)) sums up one value of a Canonical Field, such as a customer account or an API key. List the fields to profile in a `profiles:` section; with a board, the source and the failing Saved Query default to the board's. Recent errors come from every Log Source where both the profiled field and `exception_class` have a path. A profile runs three queries in parallel (figures, trend, errors); on production over more than the default range it waits for **Run profile**.

```yaml
profiles:
  source: gateway                  # Log Source with one entry per Request; default: board.source
  fields: [account, api_key]       # Canonical Fields with a profile (required)
  failing: request-set-logs        # Saved Query opened on the failing Requests; default: board.failing
```

## Development

```sh
make dev           # Go API (:7878) + Vite with hot reload (:5173); add ARGS=--demo to skip AWS
make check         # go vet, gofmt, svelte-check
make test          # Go tests (race, coverage) + Vitest
make e2e           # Playwright against `plumb serve --demo`
```

Code map:

| Path | What |
|---|---|
| `cmd/plumb` | CLI (`serve`, `validate`, `version`) |
| `internal/config` | Loads and validates the team YAML |
| `internal/fields` | Canonical Fields and Log Source rules → Insights expressions; classifies entries |
| `internal/query` | Saved Query + context → final Insights query (also histogram, entries, Request Set) |
| `internal/insights` | Runs queries (start/poll/stop) |
| `internal/catalog` | Discovers Apps × Environments from log group names |
| `internal/livetail` | Filter → CloudWatch filter pattern translation, StartLiveTail stream |
| `internal/personal` | SQLite: history, saved Trails, favourites |
| `internal/httpapi` | JSON + Server-Sent Events API, serves the embedded UI |
| `internal/demo` | In-memory CloudWatch fake for `--demo` and E2E tests |
| `web/` | Svelte 5 frontend (`src/lib` is pure logic with unit tests) |

Releases: push a `v*` tag. CI runs the tests, then goreleaser publishes darwin/linux/windows binaries for amd64 and arm64.
