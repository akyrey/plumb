// The Jobs view (docs/adr/0005): turns the Job lifecycle lines the jobs
// query returns into Jobs with their attempts, and Jobs into per-name
// figures. Pure: JobsPanel.svelte only shows this.

import type { Row, TimelineConfig } from './types';
import { attemptsOf, matches, parseTimestamp, type Attempt, type JobRole } from './timeline';

/** Columns the jobs query adds (mirrors internal/query/jobs.go). */
export const JOB_ID = 'plumb_job_id';
export const JOB_NAME = 'plumb_job_name';
export const JOB_REQUEST = 'plumb_request_id';
const TIMESTAMP = '@timestamp';

/** Used when the config does not say (mirrors config.DefaultStuckAfter). */
export const DEFAULT_STUCK_AFTER_MS = 15 * 60_000;

export type JobsConfig = NonNullable<TimelineConfig['jobs']>;

/** ok/failed: how its last attempt ended; stuck/running: its last attempt has no finish yet. */
export type JobStatus = 'ok' | 'failed' | 'stuck' | 'running';

export interface JobRun {
  id: string;
  name: string;
  requestId: string;
  attempts: Attempt[];
  failures: number;
  status: JobStatus;
  /** First attempt's start (epoch ms). */
  start: number;
  /** First start to last finish; null when either end was not seen. */
  duration: number | null;
}

export interface JobNameStats {
  name: string;
  /** Distinct Jobs (job ids). */
  runs: number;
  attempts: number;
  failures: number;
  /** Failed attempts over attempts. */
  failureRate: number;
  /** Attempts after each Job's first. */
  retries: number;
  /** Attempt durations (start to finish), over attempts with both ends seen. */
  p50: number | null;
  p95: number | null;
  max: number | null;
  stuck: number;
}

export interface JobsOptions {
  /** End of the queried window, or now if sooner: what "how long ago" is measured from. */
  windowEnd: number;
  stuckAfterMs: number;
}

export type JobFilter = 'stuck' | 'failed';
export const JOB_FILTERS: readonly JobFilter[] = ['stuck', 'failed'];

export type NameSortKey = 'name' | 'runs' | 'attempts' | 'failures' | 'failureRate' | 'retries' | 'p50' | 'p95' | 'max' | 'stuck';
export type RunSortKey = 'id' | 'request' | 'attempts' | 'status' | 'duration' | 'start';
export const NAME_SORT_KEYS: readonly NameSortKey[] = ['name', 'runs', 'attempts', 'failures', 'failureRate', 'retries', 'p50', 'p95', 'max', 'stuck'];
export const RUN_SORT_KEYS: readonly RunSortKey[] = ['id', 'request', 'attempts', 'status', 'duration', 'start'];

export interface JobSort {
  key: NameSortKey | RunSortKey;
  desc: boolean;
}

// ---------------------------------------------------------------- Jobs

interface LifecycleLine {
  t: number;
  role: JobRole;
  row: Row;
}

const column = (entry: Record<string, unknown>, path: string): unknown => entry[path];

function roleOf(row: Row, jobs: JobsConfig): JobRole {
  if (matches(row, jobs.start, column)) return 'start';
  if (jobs.failed && matches(row, jobs.failed, column)) return 'failed';
  if (matches(row, jobs.end, column)) return 'end';
  return null;
}

function toLine(row: Row, jobs: JobsConfig): LifecycleLine | null {
  const t = parseTimestamp(row[TIMESTAMP]);
  if (!row[JOB_ID] || Number.isNaN(t)) return null;
  const role = roleOf(row, jobs);
  return role ? { t, role, row } : null;
}

function statusOf(last: Attempt, opts: JobsOptions): JobStatus {
  if (last.status === 'ok') return 'ok';
  if (last.status === 'failed') return 'failed';
  return !last.openStart && opts.windowEnd - last.start >= opts.stuckAfterMs ? 'stuck' : 'running';
}

function jobRun(id: string, lines: LifecycleLine[], opts: JobsOptions): JobRun {
  const sorted = lines.toSorted((a, b) => a.t - b.t);
  const attempts = attemptsOf(sorted, opts.windowEnd);
  const first = attempts[0];
  const last = attempts[attempts.length - 1];
  const status = statusOf(last, opts);
  const complete = !first.openStart && last.status !== 'open';
  return {
    id,
    name: sorted.find((l) => l.row[JOB_NAME])?.row[JOB_NAME] || id,
    requestId: sorted.find((l) => l.row[JOB_REQUEST])?.row[JOB_REQUEST] ?? '',
    attempts,
    failures: attempts.filter((a) => a.status === 'failed').length,
    status,
    start: first.start,
    duration: complete ? last.end - first.start : null,
  };
}

/** Every Job in the rows, newest first. Lines with no id or no lifecycle role are skipped. */
export function buildJobRuns(rows: readonly Row[], jobs: JobsConfig, opts: JobsOptions): JobRun[] {
  const byId = new Map<string, LifecycleLine[]>();
  for (const row of rows) {
    const line = toLine(row, jobs);
    if (!line) continue;
    const id = row[JOB_ID];
    byId.set(id, [...(byId.get(id) ?? []), line]);
  }
  return [...byId].map(([id, lines]) => jobRun(id, lines, opts)).sort((a, b) => b.start - a.start);
}

// ---------------------------------------------------------------- per name

/** Nearest-rank percentile of ascending values; null when there are none. */
export function percentile(sorted: readonly number[], p: number): number | null {
  if (!sorted.length) return null;
  const rank = Math.ceil((p / 100) * sorted.length);
  return sorted[Math.min(sorted.length, Math.max(1, rank)) - 1];
}

const PERCENT = 100;
const P50 = 50;
const P95 = 95;

function statsOf(name: string, runs: JobRun[]): JobNameStats {
  const attempts = runs.flatMap((r) => r.attempts);
  const failures = attempts.filter((a) => a.status === 'failed').length;
  const durations = attempts
    .filter((a) => a.status !== 'open' && !a.openStart)
    .map((a) => a.end - a.start)
    .sort((a, b) => a - b);
  return {
    name,
    runs: runs.length,
    attempts: attempts.length,
    failures,
    failureRate: attempts.length ? failures / attempts.length : 0,
    retries: attempts.length - runs.length,
    p50: percentile(durations, P50),
    p95: percentile(durations, P95),
    max: percentile(durations, PERCENT),
    stuck: runs.filter((r) => r.status === 'stuck').length,
  };
}

/** Figures per job name, by name. */
export function jobNameStats(runs: readonly JobRun[]): JobNameStats[] {
  const byName = new Map<string, JobRun[]>();
  for (const r of runs) byName.set(r.name, [...(byName.get(r.name) ?? []), r]);
  return [...byName].map(([name, rs]) => statsOf(name, rs)).sort((a, b) => a.name.localeCompare(b.name));
}

// ---------------------------------------------------------------- views

export function filterRuns(runs: readonly JobRun[], filter: JobFilter | undefined): JobRun[] {
  if (filter === 'stuck') return runs.filter((r) => r.status === 'stuck');
  if (filter === 'failed') return runs.filter((r) => r.failures > 0);
  return [...runs];
}

export function filterStats(stats: readonly JobNameStats[], filter: JobFilter | undefined): JobNameStats[] {
  if (filter === 'stuck') return stats.filter((s) => s.stuck > 0);
  if (filter === 'failed') return stats.filter((s) => s.failures > 0);
  return [...stats];
}

type Value = string | number | null;

/** Compares two values; empty values (null) always go last. */
function compare(a: Value, b: Value, desc: boolean): number {
  if (a === null || b === null) return a === b ? 0 : a === null ? 1 : -1;
  const c = typeof a === 'number' && typeof b === 'number' ? a - b : String(a).localeCompare(String(b));
  return desc ? -c : c;
}

function sortBy<T>(items: readonly T[], value: (item: T) => Value, desc: boolean, tie: (a: T, b: T) => number): T[] {
  return items.toSorted((a, b) => compare(value(a), value(b), desc) || tie(a, b));
}

/** A sorted copy of per-name figures; ties by name. */
export function sortStats(stats: readonly JobNameStats[], sort: JobSort): JobNameStats[] {
  const key = (NAME_SORT_KEYS as readonly string[]).includes(sort.key) ? (sort.key as NameSortKey) : 'name';
  return sortBy(stats, (s) => s[key], sort.desc, (a, b) => a.name.localeCompare(b.name));
}

const RUN_VALUES: Record<RunSortKey, (r: JobRun) => Value> = {
  id: (r) => r.id,
  request: (r) => r.requestId || null,
  attempts: (r) => r.attempts.length,
  status: (r) => r.status,
  duration: (r) => r.duration,
  start: (r) => r.start,
};

/** A sorted copy of Jobs; ties newest first. */
export function sortRuns(runs: readonly JobRun[], sort: JobSort): JobRun[] {
  const key = (RUN_SORT_KEYS as readonly string[]).includes(sort.key) ? (sort.key as RunSortKey) : 'start';
  return sortBy(runs, RUN_VALUES[key], sort.desc, (a, b) => b.start - a.start);
}

const SECOND_MS = 1000;
const MINUTE_MS = 60 * SECOND_MS;
const HOUR_MS = 60 * MINUTE_MS;

/** A duration for a table cell: "850 ms", "2.4 s", "3m 20s", "2h 5m"; "–" when unknown. */
export function formatDuration(ms: number | null): string {
  if (ms === null) return '–';
  if (ms < SECOND_MS) return `${Math.round(ms)} ms`;
  if (ms < MINUTE_MS) return `${(ms / SECOND_MS).toFixed(1)} s`;
  if (ms < HOUR_MS) return `${Math.floor(ms / MINUTE_MS)}m ${Math.round((ms % MINUTE_MS) / SECOND_MS)}s`;
  return `${Math.floor(ms / HOUR_MS)}h ${Math.round((ms % HOUR_MS) / MINUTE_MS)}m`;
}
