# Implementation plan

Vocabulary: see [GLOSSARY.md](../GLOSSARY.md). Decisions: see [docs/adr](adr/).

## Architecture

```
┌──────────────── plumb (single Go binary)   ────────────────┐
│ cmd/plumb             CLI: serve, version, validate        │
│ internal/config       team YAML: load, validate, watch     │
│ internal/catalog      App/Environment discovery            │
│ internal/fields       Canonical Fields + Log Source rules  │
│ internal/query        compiler: template → Insights QL     │
│ internal/insights     run/poll/stop, stats, histogram      │
│ internal/trail        Trail model + URL (de)serialisation  │
│ internal/requestset   Request Set collection + capping     │
│ internal/livetail     filter-pattern translation, stream   │
│ internal/personal     SQLite: history, trails, favourites  │
│ internal/awsx         credentials, identity, error mapping │
│ internal/httpapi      JSON API + SSE, serves embedded UI   │
│ web/                  SvelteKit (adapter-static), embedded │
└────────────────────────────────────────────────────────────┘
        │ AWS SSO session (tokens in OS keychain, see D33)
        ▼
  CloudWatch Logs (DescribeLogGroups, StartQuery, GetQueryResults,
  StopQuery, StartLiveTail) + STS GetCallerIdentity
```

Library choices:
- **Go**: stdlib `net/http` (1.22+ routing), `aws-sdk-go-v2` (`cloudwatchlogs`, `sts`, `config`), `modernc.org/sqlite` (pure Go, so cross-compiling needs no cgo), `github.com/goccy/go-yaml`.
- **Web**: SvelteKit static, TypeScript, uPlot (histogram and time series), a virtualised list for result rows.
- **Release**: goreleaser plus GitHub Actions, building darwin/linux for amd64 and arm64.

IAM permissions each user needs: `logs:DescribeLogGroups`, `logs:StartQuery`, `logs:GetQueryResults`, `logs:StopQuery`, `logs:StartLiveTail`, `sts:GetCallerIdentity`.

## Team config shape (starter, from real samples)

```yaml
# plumb.yaml (root of the team repo)
region: eu-west-1               # TODO confirm
logGroupPattern: "/{env}/services/{app}"
apps:                            # optional overrides; discovery does the rest
  orders-api: { label: Orders API }
environments:
  production: { danger: true }
guardrails:
  defaultRange: 1h
  confirmProductionRangeOver: 7d
  requestSetCap: 200

logSources:
  access:      { match: { prefix: { logger: "http.log.access" } } }
  usage:       { match: { equals: { type: "api_usage" } } }
  application: { match: { present: [level_name, channel] } }

canonicalFields:
  request_id:
    type: string
    paths: { access: "resp_headers.X-Request-Id.0", usage: requestId, application: extra.request_id }
  tenant:
    type: int
    paths: { usage: TenantId, application: extra.tenantId }
  integrator:
    type: string
    paths: { usage: ClientId, application: extra.clientId }
  user:
    type: string
    paths: { access: user_id, application: extra.userId }
  endpoint:
    type: string
    composite: ["method", "route"]
    paths: { usage: { method: method, route: route } }
  execution_context:
    type: enum
    values: [WEB, TASK]
    paths: { application: extra.kind }
  exception_class:
    type: string
    paths: { application: context.exception.class }   # verify on a real error
  status:
    type: int
    paths: { access: status, usage: status }
```

```yaml
# queries/errors-by-endpoint.yaml
name: Server errors by endpoint
sources: [usage]
params: {}
query: |
  filter status >= 500
  | stats count(*) as errors by method, route
  | sort errors desc
followUps:
  - on: route
    label: Failing requests
    requestSet: { filter: "status >= 500 and {{endpoint}}" }
    then: application-logs-for-requests
```

## Phases

Every phase is built test-first (unit tests for the pure packages, integration tests behind a fake `insights.Client` interface), with at least 80% coverage on `internal/`.

### Phase 0: Skeleton
- Go module, `plumb serve` / `version`, embedded SvelteKit build, `make dev` (Vite proxy to Go).
- CI: lint (golangci-lint, eslint, svelte-check), tests, goreleaser snapshot build.
- **Done when** the binary serves a hello page from the embedded assets.

### Phase 1: Config, identity, discovery
- `internal/config`: load and validate the team YAML with precise error messages (file:line), reload when files change. `plumb validate` command.
- `internal/awsx`: AWS SSO sign-in with tokens in the OS keychain (D33); `GetCallerIdentity`; turn expired or missing credentials into a typed error telling the user to sign in again.
- `internal/catalog`: `DescribeLogGroups` (paginated) → parse with the pattern → Apps × Environments; apply overrides.
- UI: header with identity, Environment selector (red banner for production), multi-select for Apps.
- **Done when** switching Environment lists the right Apps from real CloudWatch.

### Phase 2: Query compiler and runner (core)
- `internal/fields`: Log Source rules compiled into (a) an Insights filter expression and (b) a Go matcher for tagging result rows. Canonical Field expansion into an `or` across paths with literals of the right type. Backtick-quote paths with hyphens.
- `internal/query`: Saved Query plus typed param values plus Context (Environment, Apps, range, Trail filters, sources) produce the final Insights string and log group list. A pure function with golden-file tests.
- `internal/insights`: StartQuery, then poll GetQueryResults with backoff, then StopQuery when the browser cancels. Return records, `bytesScanned` and `recordsMatched`. Run the histogram query (`stats count(*) by bin(auto)`) alongside it.
- Guardrails: default range, confirmation for large production ranges (enforced server side).
- **Done when** a hand-written query returns tagged rows and stats through `/api/query`.

### Phase 3: Results UI
- Virtualised table with default columns for each Log Source, and an expandable JSON tree for each row.
- Histogram you can drag across to set the time range; time-series chart for `bin()` results.
- Bytes scanned and matched counts, progress and cancel, "showing N of 10,000" limit notice.
- Copy entry JSON, export CSV/JSON, copy the generated query.
- **Done when** a Playwright E2E test (against the fake backend) runs a query, expands a row and exports.

### Phase 4: Trail and Drill-down
- `internal/trail`: Trail = Context plus an ordered list of Steps (filter, exclude, group-by, follow-up, Request Set). Deterministic, compact URL encoding with a version prefix.
- Actions on a value (filter, exclude, group by) using Canonical Fields where a path maps to one, raw paths otherwise.
- Declared `followUps` from Saved Queries.
- Breadcrumb navigation: going back to a step restores its results from a cache, or re-runs the query.
- **Done when** a pasted Trail URL reproduces the same investigation on a fresh tab.

### Phase 5: Request Sets
- `internal/requestset`: run the collecting query (`fields request_id | sort @timestamp desc | limit cap+1`), report "N of M" (M from a `count_distinct` stats query), then feed the next step an `in [...]` filter across every `request_id` path.
- Shown in the Trail as its own step ("37 requests").
- **Done when** the "Server errors by endpoint → Failing requests → Application logs" path works end to end.

### Phase 6: Saved Queries and personal state
- Saved Query library in the UI (search, tags), parameter form generated from typed `params`.
- "Save as Saved Query" writes YAML into the configured clone (validated first; never overwrites without confirmation).
- `internal/personal` (SQLite, migrations embedded): query history, named Trails, favourites.
- **Done when** a query saved in the UI is picked up again from the reloaded YAML.

### Phase 7: Live Tail
- `internal/livetail`: translate simple Trail filters (`=`, `!=` on Canonical Fields or paths) into a JSON filter pattern such as `{ ($.extra.tenantId = 1) || ($.TenantId = "35") }`, and report the filters it dropped.
- StartLiveTail event stream → SSE to the browser; at most 10 log groups (enforced); pause and resume; a client-side buffer cap; auto-stop on tab close or idle (Live Tail is billed per minute).
- **Done when** tailing from a Trail step streams entries matching its filters and shows any dropped filters.

### Phase 8: Release and team onboarding
- goreleaser to GitHub Releases, plus `go install` instructions.
- Team config repo seeded with the starter YAML above and 5–8 Saved Queries covering the common paths (errors by endpoint, slowest endpoints, Request timeline, Tenant activity, Integrator traffic, exceptions by class).
- README: AWS SSO setup, IAM permissions, config repo workflow.

## Risks and open checks
- **Exception path**: `context.exception.class` is assumed. Verify it against a real error in Phase 2.
- **Region**: put the real region in the starter config.
- **Insights limits**: 10,000 rows per query, 50 log groups per query, concurrent query quota per account. Show limit errors clearly instead of retrying them blindly.
- **Long `in [...]` lists**: if 200 IDs makes the query too long, lower the cap or split the query (Phase 5 spike).
- **Live Tail filter syntax**: support for JSON patterns on nested or array paths (`resp_headers.X-Request-Id[0]`) needs a spike at the start of Phase 7.

## Status (2026-12-12)

All phases are implemented. Deviations from the plan are logged in [DECISIONS.md](DECISIONS.md).

| Phase | State | Notes |
|---|---|---|
| 0 Skeleton | ✅ | Plain Vite + Svelte instead of SvelteKit (D18). UI embedded via `-tags embedui` (D13). |
| 1 Config, identity, discovery | ✅ | Config re-read on page load instead of a file watcher (D12). |
| 2 Query compiler and runner | ✅ | Composite `endpoint` (D4), int fields match number or string (D6). |
| 3 Results UI | ✅ | Detail panel instead of inline expansion (D23). |
| 4 Trail and Drill-down | ✅ | Trail encoded in the URL hash (D21), shared Context (D20), page cache (D22). |
| 5 Request Sets | ✅ | One query; total plus "saturated" flag (D9). |
| 6 Saved Queries and personal state | ✅ | |
| 7 Live Tail | ✅ | Untranslatable filters listed (D16), 15-minute auto-stop (D24). |
| 8 Release and onboarding | ✅ | goreleaser plus GitHub Actions, README, starter config with 9 Saved Queries, `--demo` mode (D19). |

Request Timeline (2026-12-16): see [request-timeline-plan.md](request-timeline-plan.md) and ADR 0004.

Not yet verified against real AWS: no credentials were available while building it. See "First run against AWS" below.

### First run against AWS: checklist
1. Set `region` in `plumb.yaml`.
2. Fill in the `sso` section, run `plumb serve --config examples/team-config` and sign in. The header should show your role and account, and both Environments with their Apps.
3. Run **Server errors by endpoint** on staging and check that the columns are `method, route, errors`.
4. Run **Exceptions by class** on a range with a known error. If it returns nothing, look at a real error entry and fix `exception_class` in `plumb.yaml` (open check).
5. Click a request id in an **Access** entry. The filter should say *Request* and match entries from all three sources. This checks that the backtick-quoted `resp_headers.X-Request-Id.0` path works.
6. Filter by Tenant `35`: Usage entries (`TenantId: "35"`) and Application entries (`tenantId: 35`) should both match (D6).
7. Try a Request Set follow-up and check how long the generated query is with 200 ids (open check from the plan).
8. Live Tail with a Tenant filter: check the pattern `$.TenantId = 35 || $.TenantId = "35"` is accepted (D16).
9. **Group by pattern** on Application errors: check the severity labels (the AWS pages disagree: ERROR/WARN/INFO vs Error/Warning/Info/Debug) and the token format (`<Token-1>` vs `<*>`), and that *Show entries* returns the pattern's count (D46).
10. **Jobs explorer**: replace the placeholder job paths in `timeline.jobs`, then check that the lifecycle lines are classified, in particular when a match path holds a `-` (ADR 0005, D47).
11. **Endpoint health board**: check that `sum(status >= 500)` counts matching entries on real Usage logs, and that the 5xx figures agree with **Server errors by endpoint** (ADR 0006).
