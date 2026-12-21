// The Request Timeline model (docs/adr/0004): turns the entry rows of a
// step into Requests with an HTTP bar, Jobs and their attempts, and ticks
// for every entry, grouped in lanes. Pure: the canvas only draws this.

import type { ConfigSummary, Match } from './types';
import type { DisplayRow } from './results';
import { MESSAGE, TIMESTAMP } from './results';
import { lookup, stringify } from './json';

/** The Canonical Field holding WEB / TASK (see GLOSSARY: Execution Context). */
export const EXECUTION_CONTEXT_FIELD = 'execution_context';
const TASK = 'TASK';
const LOG = '@log';
/** How long after a Request its Jobs may still run: the truncation lookahead. */
export const JOB_LOOKAHEAD_MS = 6 * 3600_000;

const LEVELS: Record<string, number> = { debug: 100, info: 200, notice: 250, warning: 300, warn: 300, error: 400, critical: 500, alert: 550, emergency: 600 };
export const LEVEL_DEBUG = LEVELS.debug;
export const LEVEL_INFO = LEVELS.info;
export const LEVEL_WARNING = LEVELS.warning;
export const LEVEL_ERROR = LEVELS.error;
const SERVER_ERROR_STATUS = 500;

export interface HttpSpan {
  app: string;
  start: number;
  end: number;
  /** From the configured duration; false when inferred from WEB entries. */
  exact: boolean;
}

export type AttemptStatus = 'ok' | 'failed' | 'open';

export interface Attempt {
  start: number;
  end: number;
  status: AttemptStatus;
  /** Its start line was not seen (before the window). */
  openStart: boolean;
  /** Its finish line was not seen (still running, killed, or after the window). */
  openEnd: boolean;
}

export interface Job {
  id: string;
  name: string;
  app: string;
  attempts: Attempt[];
}

export type LaneKind = 'source' | 'web' | 'job' | 'task';

export interface Lane {
  key: string;
  label: string;
  app: string;
  kind: LaneKind;
}

export interface Tick {
  t: number;
  /** Index of the row in the step's results. */
  row: number;
  source: string;
  app: string;
  level: number;
  message: string;
  lane: string;
}

export interface TimelineRequest {
  id: string;
  apps: string[];
  start: number;
  end: number;
  firstEntry: number;
  lastEntry: number;
  http: HttpSpan[];
  jobs: Job[];
  ticks: Tick[];
  lanes: Lane[];
  errors: number;
}

export interface Timeline {
  requests: TimelineRequest[];
  start: number;
  end: number;
}

export interface BuildOptions {
  /** App name for a log group (the row's @log, "account:group"). */
  appOf: (logGroup: string) => string;
  /** End of the queried window: where Jobs with no finish stop. */
  windowEnd?: number;
}

type Getter = (entry: Record<string, unknown>, path: string) => unknown;

/**
 * Same rules as the Log Source match in Go (fields.matches). `get` reads a
 * path: a lookup in parsed JSON by default, or a projected column.
 */
export function matches(entry: Record<string, unknown>, m: Match, get: Getter = lookup): boolean {
  for (const [path, want] of Object.entries(m.equals ?? {})) {
    const v = get(entry, path);
    if (v === undefined || stringify(v) !== want) return false;
  }
  for (const [path, prefix] of Object.entries(m.prefix ?? {})) {
    const v = get(entry, path);
    if (v === undefined || !stringify(v).startsWith(prefix)) return false;
  }
  return (m.present ?? []).every((path) => {
    const v = get(entry, path);
    return v !== undefined && v !== null;
  });
}

/** Severity of an entry: its level_name or level (a name or a number), raised to error for HTTP 5xx. */
export function levelRank(entry: Record<string, unknown>, status: string): number {
  const raw = entry.level_name ?? entry.level;
  let rank = LEVEL_INFO;
  if (typeof raw === 'number' && raw >= LEVEL_DEBUG) rank = raw;
  else if (typeof raw === 'string') rank = LEVELS[raw.toLowerCase()] ?? LEVEL_INFO;
  return Number(status) >= SERVER_ERROR_STATUS ? Math.max(rank, LEVEL_ERROR) : rank;
}

/** "2026-12-11 23:23:13.574" (UTC, as Insights writes it) to epoch ms. */
export function parseTimestamp(s: string | undefined): number {
  return s ? Date.parse(s.replace(' ', 'T') + 'Z') : NaN;
}

// ---------------------------------------------------------------- lines

/** What a Job lifecycle line marks. */
export type JobRole = 'start' | 'end' | 'failed' | null;
type Role = JobRole;

interface Line {
  t: number;
  row: number;
  source: string;
  app: string;
  entry: Record<string, unknown>;
  context: 'web' | 'task' | null;
  level: number;
  message: string;
  jobId: string;
  role: Role;
}

function pathFor(cfg: ConfigSummary, field: string, source: string): string | undefined {
  return cfg.canonicalFields[field]?.paths?.[source];
}

function toLine(cfg: ConfigSummary, r: DisplayRow, appOf: BuildOptions['appOf']): { requestId: string; line: Line } | null {
  const entry = r.entry;
  const t = parseTimestamp(r.raw[TIMESTAMP]);
  if (!entry || Number.isNaN(t)) return null;
  const idPath = pathFor(cfg, cfg.requestIdField, r.source);
  const requestId = idPath ? stringify(lookup(entry, idPath)) : '';
  if (!requestId) return null;
  const ctxPath = pathFor(cfg, EXECUTION_CONTEXT_FIELD, r.source);
  const context = ctxPath ? (stringify(lookup(entry, ctxPath)) === TASK ? 'task' : 'web') : null;
  const statusPath = pathFor(cfg, 'status', r.source);
  const jobs = cfg.timeline?.jobs;
  const jobId = jobs ? stringify(lookup(entry, jobs.id)) : '';
  let role: Role = null;
  if (jobs && jobId) {
    if (matches(entry, jobs.start)) role = 'start';
    else if (jobs.failed && matches(entry, jobs.failed)) role = 'failed';
    else if (matches(entry, jobs.end)) role = 'end';
  }
  const line: Line = {
    t,
    row: r.index,
    source: r.source,
    app: appOf((r.raw[LOG] ?? '').replace(/^[^:]*:/, '')),
    entry,
    context,
    level: levelRank(entry, statusPath ? stringify(lookup(entry, statusPath)) : ''),
    message: stringify(entry.message ?? entry.msg ?? r.raw[MESSAGE] ?? ''),
    jobId,
    role,
  };
  return { requestId, line };
}

/** Groups items by key, keeping their order; builds only new arrays. */
function groupBy<T>(items: readonly T[], key: (item: T) => string): Map<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const item of items) {
    const k = key(item);
    const group = groups.get(k);
    if (group) group.push(item);
    else groups.set(k, [item]);
  }
  return groups;
}

// ---------------------------------------------------------------- jobs

function buildJobs(cfg: ConfigSummary, lines: Line[], windowEnd: number): Job[] {
  const byId = groupBy(lines.filter((l) => l.jobId), (l) => l.jobId);
  const jobs: Job[] = [];
  for (const [id, jl] of byId) {
    if (!jl.some((l) => l.role)) continue;
    const named = jl.find((l) => l.role) ?? jl[0];
    const namePath = cfg.timeline?.jobs?.name;
    const name = (namePath && stringify(lookup(named.entry, namePath))) || id;
    jobs.push({ id, name, app: jl[0].app, attempts: attemptsOf(jl, windowEnd) });
  }
  return jobs.sort((a, b) => a.attempts[0].start - b.attempts[0].start);
}

/** Pairs start and finish lines (sorted by time) into attempts. */
export function attemptsOf(lines: readonly Pick<Line, 't' | 'role'>[], windowEnd: number): Attempt[] {
  const attempts: Attempt[] = [];
  let open: number | null = null;
  const lastSeenAfter = (from: number, before = Infinity) =>
    lines.filter((l) => l.t > from && l.t < before).reduce((max, l) => Math.max(max, l.t), from);
  for (const l of lines) {
    if (l.role === 'start') {
      if (open !== null) attempts.push(openAttempt(open, lastSeenAfter(open, l.t)));
      open = l.t;
    } else if (l.role === 'end' || l.role === 'failed') {
      const status: AttemptStatus = l.role === 'end' ? 'ok' : 'failed';
      const start = open ?? firstLineAfter(lines, attempts.at(-1)?.end ?? -Infinity, l.t);
      attempts.push({ start, end: l.t, status, openStart: open === null, openEnd: false });
      open = null;
    }
  }
  if (open !== null) {
    const last = lastSeenAfter(open);
    attempts.push(openAttempt(open, last > open ? last : Math.max(open, windowEnd)));
  }
  return attempts;
}

/** Time of the first line after `after`: where an attempt whose start line is missing begins. */
function firstLineAfter(lines: readonly Pick<Line, 't'>[], after: number, fallback: number): number {
  return lines.find((l) => l.t > after)?.t ?? fallback;
}

function openAttempt(start: number, end: number): Attempt {
  return { start, end, status: 'open', openStart: false, openEnd: true };
}

// ---------------------------------------------------------------- lanes

function laneFor(l: Line, jobs: Job[]): string {
  const job = jobs.find((j) => j.id === l.jobId);
  if (job) return `${job.app}|job:${job.id}`;
  if (l.context === 'task') {
    const fits = jobs.filter((j) => j.app === l.app && j.attempts.some((a) => a.start <= l.t && l.t <= a.end));
    return fits.length === 1 ? `${l.app}|job:${fits[0].id}` : `${l.app}|task`;
  }
  if (l.context === 'web') return `${l.app}|web:${l.source}`;
  return `${l.app}|src:${l.source || 'other'}`;
}

function buildLanes(cfg: ConfigSummary, apps: string[], ticks: Tick[], jobs: Job[]): Lane[] {
  const used = new Set(ticks.map((t) => t.lane));
  const prefix = (app: string) => (apps.length > 1 ? `${app} · ` : '');
  const lanes: Lane[] = [];
  for (const app of apps) {
    for (const s of [...cfg.sources, { name: 'other', label: 'Other' }]) {
      const label = s.label ?? s.name;
      if (used.has(`${app}|src:${s.name}`)) lanes.push({ key: `${app}|src:${s.name}`, label: prefix(app) + label, app, kind: 'source' });
      if (used.has(`${app}|web:${s.name}`)) lanes.push({ key: `${app}|web:${s.name}`, label: `${prefix(app)}${label} WEB`, app, kind: 'web' });
    }
    for (const j of jobs.filter((x) => x.app === app)) lanes.push({ key: `${app}|job:${j.id}`, label: prefix(app) + j.name, app, kind: 'job' });
    if (used.has(`${app}|task`)) lanes.push({ key: `${app}|task`, label: `${prefix(app)}TASK (unattributed)`, app, kind: 'task' });
  }
  return lanes;
}

// ---------------------------------------------------------------- requests

/** A non-negative number, or null: an empty or missing duration is not zero. */
function durationOf(v: unknown): number | null {
  if (typeof v !== 'number' && (typeof v !== 'string' || v.trim() === '')) return null;
  const d = Number(v);
  return Number.isFinite(d) && d >= 0 ? d : null;
}

function httpSpans(cfg: ConfigSummary, lines: Line[], apps: string[]): HttpSpan[] {
  const req = cfg.timeline?.request;
  const factor = req?.duration.unit === 'ms' ? 1 : 1000;
  const spans: HttpSpan[] = [];
  for (const app of apps) {
    const exact = req
      ? lines.filter((l) => l.app === app && l.source === req.source).flatMap((l) => {
          const d = durationOf(lookup(l.entry, req.duration.path));
          return d === null ? [] : [{ app, start: l.t - d * factor, end: l.t, exact: true }];
        })
      : [];
    if (exact.length) {
      spans.push(...exact);
      continue;
    }
    const web = lines.filter((l) => l.app === app && l.context === 'web').map((l) => l.t);
    if (web.length) spans.push({ app, start: Math.min(...web), end: Math.max(...web), exact: false });
  }
  return spans;
}

function buildRequest(cfg: ConfigSummary, id: string, lines: Line[], windowEnd: number): TimelineRequest {
  const sorted = [...lines].sort((a, b) => a.t - b.t);
  const jobs = buildJobs(cfg, sorted, windowEnd);
  const firstSeen = new Map<string, number>();
  for (const l of sorted) if (!firstSeen.has(l.app)) firstSeen.set(l.app, l.t);
  const provisional = [...firstSeen.keys()];
  const http = httpSpans(cfg, sorted, provisional);
  for (const s of http) firstSeen.set(s.app, Math.min(firstSeen.get(s.app)!, s.start));
  const apps = [...firstSeen.entries()].sort((a, b) => a[1] - b[1]).map(([app]) => app);
  const ticks: Tick[] = sorted.map((l) => ({ t: l.t, row: l.row, source: l.source, app: l.app, level: l.level, message: l.message, lane: laneFor(l, jobs) }));
  const times = [...sorted.map((l) => l.t), ...http.flatMap((s) => [s.start, s.end]), ...jobs.flatMap((j) => j.attempts.flatMap((a) => [a.start, a.end]))];
  const failed = jobs.reduce((n, j) => n + j.attempts.filter((a) => a.status === 'failed').length, 0);
  return {
    id,
    apps,
    start: Math.min(...times),
    end: Math.max(...times),
    firstEntry: sorted[0].t,
    lastEntry: sorted[sorted.length - 1].t,
    http,
    jobs,
    ticks,
    lanes: buildLanes(cfg, apps, ticks, jobs),
    errors: ticks.filter((t) => t.level >= LEVEL_ERROR).length + failed,
  };
}

/** Builds the Timeline of every Request in the rows, in order of first entry. */
export function buildTimeline(rows: DisplayRow[], cfg: ConfigSummary, opts: BuildOptions): Timeline {
  const parsed = rows.map((r) => toLine(cfg, r, opts.appOf)).filter((p) => p !== null);
  const byRequest = new Map([...groupBy(parsed, (p) => p.requestId)].map(([id, ps]) => [id, ps.map((p) => p.line)]));
  const lastEntry = parsed.reduce((max, p) => Math.max(max, p.line.t), -Infinity);
  const windowEnd = opts.windowEnd ?? lastEntry;
  const requests = [...byRequest.entries()].map(([id, lines]) => buildRequest(cfg, id, lines, windowEnd)).sort((a, b) => a.firstEntry - b.firstEntry);
  return {
    requests,
    start: requests.length ? Math.min(...requests.map((r) => r.start)) : 0,
    end: requests.length ? Math.max(...requests.map((r) => r.end)) : 0,
  };
}

// ---------------------------------------------------------------- views

export type SortKey = 'total' | 'start' | 'http' | 'jobs' | 'errors';

const httpDuration = (r: TimelineRequest) => Math.max(0, ...r.http.map((s) => s.end - s.start));
const SORTS: Record<SortKey, (a: TimelineRequest, b: TimelineRequest) => number> = {
  total: (a, b) => b.end - b.start - (a.end - a.start),
  start: (a, b) => a.start - b.start,
  http: (a, b) => httpDuration(b) - httpDuration(a),
  jobs: (a, b) => b.jobs.length - a.jobs.length,
  errors: (a, b) => b.errors - a.errors,
};

/** A sorted copy; ties keep start order. */
export function sortRequests(requests: readonly TimelineRequest[], key: SortKey): TimelineRequest[] {
  return [...requests].sort((a, b) => SORTS[key](a, b) || a.start - b.start);
}

export function visibleTicks(r: TimelineRequest, minLevel: number): Tick[] {
  return minLevel > 0 ? r.ticks.filter((t) => t.level >= minLevel) : r.ticks;
}

/**
 * Requests whose entries the row limit may have cut off. Rows come sorted by
 * time, so the cut falls at the far end: any Request whose entries reach
 * within a Job lookahead of it may have more, as may one with an open Job.
 */
export function incompleteRequests(tl: Timeline, rowCount: number, limit: number): Set<string> {
  if (rowCount < limit || !tl.requests.length) return new Set();
  const lastEntry = Math.max(...tl.requests.map((r) => r.lastEntry));
  const threshold = lastEntry - JOB_LOOKAHEAD_MS;
  const open = (r: TimelineRequest) => r.jobs.some((j) => j.attempts.some((a) => a.openEnd));
  return new Set(tl.requests.filter((r) => r.lastEntry >= threshold || open(r)).map((r) => r.id));
}
