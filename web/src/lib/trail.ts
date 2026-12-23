// The Trail: an investigation's shared Context plus its ordered Drill-down
// steps. Everything here is pure and immutable; the URL hash holds the
// encoded Trail so a link reproduces the investigation (Q21).

import type { CanonicalField, ConfigSummary, Filter, Op, Param, QueryInput, Row, SavedQuery, StepView } from './types';
import { formatTime, type TimeRange } from './time';
import { LEVEL_DEBUG, LEVEL_ERROR, LEVEL_INFO, LEVEL_WARNING, type SortKey } from './timeline';
import { AGGREGATING, commandName, groupByColumns, isBinColumn, quotePath, splitPipeline } from './insightsText';
import { JOB_FILTERS, NAME_SORT_KEYS, RUN_SORT_KEYS, type JobFilter, type JobSort } from './jobs';
import { isValidCompare, type Compare } from './compare';
import { sourceLabel } from './sourceLabel';

export const TRAIL_VERSION = 1;
export const DEFAULT_ENTRIES_TEXT = 'sort @timestamp desc';
/** Every entry of the selected Requests, oldest first, with the log group for the App. */
export const TIMELINE_TEXT = 'fields @timestamp, @message, @log\n| sort @timestamp asc';
/** The most rows one Insights query returns. */
export const INSIGHTS_ROW_LIMIT = 10000;
/** A Timeline wants every entry it can get. */
export const TIMELINE_LIMIT = INSIGHTS_ROW_LIMIT;
const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
/** A Timeline window starts this long before the entry it was opened from… */
export const TIMELINE_BEFORE_MS = 5 * MINUTE_MS;
/** …and ends this long after it (or after a Request Set's range), so queued Jobs fit. */
export const TIMELINE_AFTER_MS = 6 * HOUR_MS;
/** "Logs around" shows this long before and after the entry it was opened from. */
export const AROUND_MS = MINUTE_MS;
/** What "Widen" stretches a step's own window to. */
export const WIDE_WINDOW_MS = 24 * HOUR_MS;

/** Board columns a step can be sorted by; board.ts owns their meaning. */
export const BOARD_SORT_KEYS = ['endpoint', 'requests', 'serverErrorPct', 'clientErrorPct', 'p50', 'p95', 'p99'] as const;
export type BoardSortKey = (typeof BOARD_SORT_KEYS)[number];

function isBoardSort(v: unknown): boolean {
  if (typeof v !== 'string') return false;
  const [key, dir] = v.split(':');
  return (BOARD_SORT_KEYS as readonly string[]).includes(key) && (dir === 'asc' || dir === 'desc');
}

export type TimelineAlign = 'aligned' | 'absolute';
const VIEWS: readonly StepView[] = ['table', 'timeline'];
const ALIGNS: readonly TimelineAlign[] = ['aligned', 'absolute'];
const MIN_LEVELS: readonly number[] = [LEVEL_DEBUG, LEVEL_INFO, LEVEL_WARNING, LEVEL_ERROR];
const SORT_KEYS: readonly SortKey[] = ['total', 'start', 'http', 'jobs', 'errors'];

export interface TrailContext {
  env: string;
  apps: string[];
  range: TimeRange;
}

export interface RequestSetInfo {
  count: number;
  total: number;
  saturated: boolean;
}

export interface Step {
  id: string;
  label: string;
  queryId?: string;
  text: string;
  params?: Param[];
  paramValues?: Record<string, string>;
  sources: string[];
  filters: Filter[];
  /** "entries" lists raw entries behind the step's filtering prefix; "jobs" their Jobs (docs/adr/0005); "board" is the Endpoint health board (docs/adr/0006). */
  mode: StepMode;
  requestSet?: RequestSetInfo;
  limit?: number;
  /** How results are shown; table when absent (docs/adr/0004). */
  view?: StepView;
  /** Timeline: Requests lined up on their own start, or wall-clock time. */
  align?: TimelineAlign;
  /** Timeline: order of stacked Requests. */
  sort?: SortKey;
  /** Timeline: hide entries below this level rank. */
  minLevel?: number;
  /** The step's own time range, overriding the Trail Context's (D36). */
  range?: TimeRange;
  /** Time (epoch ms) of the entry the step was opened around; its row is selected when results arrive. */
  anchor?: number;
  /** A Message Pattern step: the field its entries are grouped by (patterns.ts). */
  pattern?: string;
  /** Jobs view: the job name drilled into; all names when absent. */
  jobName?: string;
  /** Jobs view: only stuck Jobs, or only Jobs with a failed attempt. */
  jobFilter?: JobFilter;
  /** Jobs view: the column the table is sorted by. */
  jobSort?: JobSort;
  /** Board: the column rows are sorted by, as "key:asc|desc" (see board.ts). */
  boardSort?: string;
  /** Compare the result with a Baseline (D54); optional, so older links still open. */
  compare?: Compare;
  /** Profile (D55): the Canonical Field summarised; its value is the step's filter on it (profile.ts). */
  profile?: string;
  /** Opened but not run yet: it waits for Run, through reloads and changes to its Context (D60). */
  held?: boolean;
}

export type StepMode = 'query' | 'entries' | 'jobs' | 'board' | 'profile';
const MODES: readonly StepMode[] = ['query', 'entries', 'jobs', 'board', 'profile'];

export interface Trail {
  v: number;
  ctx: TrailContext;
  steps: Step[];
  cursor: number;
}

let counter = 0;
export function newId(): string {
  counter += 1;
  return `${Date.now().toString(36)}${counter.toString(36)}`;
}

export function current(t: Trail): Step {
  return t.steps[t.cursor];
}

/**
 * Appends a step after the cursor, discarding any steps ahead of it. A new
 * step starts without Compare: its Baseline is a second billed query, run
 * only when the user turns it on (D54). It is not held: drilling down asks
 * for its results.
 */
export function push(t: Trail, step: Step): Trail {
  const { compare: _compare, held: _held, ...next } = step;
  return { ...t, steps: [...t.steps.slice(0, t.cursor + 1), next], cursor: t.cursor + 1 };
}

/** Replaces the current step (editing in place). */
export function replaceCurrent(t: Trail, patch: Partial<Step>): Trail {
  const steps = t.steps.map((s, i) => (i === t.cursor ? { ...s, ...patch } : s));
  return { ...t, steps };
}

/** Views that run on their own rules (see Board.needsManualRun), so they are never held as queries are. */
const SELF_RUNNING: readonly StepMode[] = ['board', 'profile'];

function holdStep(s: Step): Step {
  return SELF_RUNNING.includes(s.mode) ? s : { ...s, held: true };
}

/** A Trail to open without running it: each of its steps waits for Run. */
export function hold(t: Trail): Trail {
  return { ...t, steps: t.steps.map(holdStep) };
}

/** Lets the current step run. */
export function release(t: Trail): Trail {
  return { ...t, steps: t.steps.map((s, i) => (i === t.cursor && s.held ? withoutHold(s) : s)) };
}

function withoutHold(s: Step): Step {
  const { held: _held, ...rest } = s;
  return rest;
}

export function goTo(t: Trail, index: number): Trail {
  if (index < 0 || index >= t.steps.length) return t;
  return { ...t, cursor: index };
}

/**
 * Removes the step at index. Steps are self-contained, so the others stay
 * valid. The cursor stays on the same step, or moves back one when the
 * current step is the one removed. Null when it is the only step: the
 * caller decides what an empty Trail means.
 */
export function closeStep(t: Trail, index: number): Trail | null {
  if (index < 0 || index >= t.steps.length) return t;
  if (t.steps.length === 1) return null;
  const steps = t.steps.filter((_, i) => i !== index);
  const cursor = index <= t.cursor ? Math.max(0, t.cursor - 1) : t.cursor;
  return { ...t, steps, cursor };
}

export function withContext(t: Trail, patch: Partial<TrailContext>): Trail {
  return { ...t, ctx: { ...t.ctx, ...patch } };
}

export function stepFromSaved(q: SavedQuery, paramValues: Record<string, string> = {}): Step {
  const step: Step = {
    id: newId(),
    label: q.name,
    queryId: q.id,
    text: q.query,
    params: q.params,
    paramValues,
    sources: q.sources ?? [],
    filters: [],
    mode: 'query',
  };
  if (q.view === 'jobs') return { ...step, mode: 'jobs', limit: INSIGHTS_ROW_LIMIT };
  return q.view === 'timeline' ? { ...step, view: 'timeline', limit: TIMELINE_LIMIT } : step;
}

export function adHocStep(text = DEFAULT_ENTRIES_TEXT): Step {
  return { id: newId(), label: 'Ad-hoc query', text, sources: [], filters: [], mode: 'query' };
}

export function newTrail(ctx: TrailContext, step: Step): Trail {
  return { v: TRAIL_VERSION, ctx, steps: [step], cursor: 0 };
}

export function toInput(s: Step): QueryInput {
  const input: QueryInput = { text: s.text, params: s.params, paramValues: s.paramValues, sources: s.sources, filters: s.filters };
  return s.profile ? { ...input, profile: s.profile } : input;
}

// ---------------------------------------------------------------- fields

/** Finds the Canonical Field whose path for one of the sources is path. */
export function canonicalFor(cfg: ConfigSummary, path: string, sources: string[]): string | undefined {
  for (const [name, f] of Object.entries(cfg.canonicalFields)) {
    for (const [src, p] of Object.entries(f.paths ?? {})) {
      if (p === path && (sources.length === 0 || sources.includes(src))) return name;
    }
  }
  return undefined;
}

/** The Canonical Field behind a raw path, or the Canonical Field named path (a facet, a composite field). */
export function canonicalOf(cfg: ConfigSummary, path: string, sources: string[]): string | undefined {
  return canonicalFor(cfg, path, sources) ?? (cfg.canonicalFields[path] ? path : undefined);
}

/** Builds a filter, preferring the Canonical Field behind a raw path. */
export function filterFor(cfg: ConfigSummary, path: string, value: string, op: Op, sources: string[]): Filter {
  const canonical = canonicalOf(cfg, path, sources);
  return canonical ? { field: canonical, op, values: [value] } : { field: path, raw: true, op, values: [value] };
}

export function fieldLabel(cfg: ConfigSummary, f: Filter): string {
  if (f.raw) return f.field;
  return cfg.canonicalFields[f.field]?.label ?? f.field;
}

export function describeFilter(cfg: ConfigSummary, f: Filter): string {
  if (f.op === 'absent') return `${fieldLabel(cfg, f)} is empty`;
  const op = { eq: '=', neq: '≠', in: 'in' }[f.op];
  const vals = f.op === 'in' ? `${f.values.length} values` : f.values.join(', ');
  return `${fieldLabel(cfg, f)} ${op} ${vals}`;
}

// ---------------------------------------------------------------- actions

/** Narrow (or exclude) the current step on one value: a new step. */
export function addFilter(t: Trail, cfg: ConfigSummary, f: Filter): Trail {
  const s = current(t);
  return push(t, { ...s, id: newId(), label: describeFilter(cfg, f), filters: [...s.filters, f], requestSet: undefined });
}

/** Keep only one Log Source ('eq') or drop it ('neq') as a new step; t unchanged when that selects nothing. */
export function narrowSources(t: Trail, cfg: ConfigSummary, source: string, op: 'eq' | 'neq'): Trail {
  const all = cfg.sources.map((s) => s.name);
  if (!all.includes(source)) return t;
  const s = current(t);
  const base = s.sources.length ? s.sources : all;
  const sources = op === 'eq' ? [source] : base.filter((n) => n !== source);
  if (!sources.length) return t;
  return push(t, { ...s, id: newId(), label: `Log Source ${op === 'eq' ? '=' : '≠'} ${sourceLabel(cfg.sources, source)}`, sources, requestSet: undefined });
}

export function removeFilter(t: Trail, cfg: ConfigSummary, index: number): Trail {
  const s = current(t);
  const removed = s.filters[index];
  if (!removed) return t;
  const next = push(t, {
    ...s,
    id: newId(),
    label: `without ${describeFilter(cfg, removed)}`,
    filters: s.filters.filter((_, i) => i !== index),
    requestSet: undefined,
  });
  // Still preparing a query that has not run: keep waiting.
  return s.held ? replaceCurrent(next, { held: true }) : next;
}

/** Group the current step's entries by a field. */
export function groupBy(t: Trail, cfg: ConfigSummary, field: string, raw: boolean): Trail {
  const s = current(t);
  const text = raw ? groupByRawText(field) : groupByCanonicalText(cfg.canonicalFields[field], field, s.sources, cfg);
  const label = raw ? field : (cfg.canonicalFields[field]?.label ?? field);
  return push(t, {
    ...s,
    id: newId(),
    label: `by ${label}`,
    queryId: undefined,
    text: entriesPrefix(s) + text,
    params: s.params,
    mode: 'query',
    requestSet: undefined,
  });
}

function groupByRawText(path: string): string {
  return `stats count(*) as count by ${quotePath(path)}\n| sort count desc`;
}

function groupByCanonicalText(f: CanonicalField | undefined, name: string, sources: string[], cfg: ConfigSummary): string {
  const parts = f?.composite?.length ? f.composite : [name];
  const exprs = parts.map((part) => {
    const paths = pathsFor(cfg, part, sources);
    if (paths.length === 0) {
      throw new Error(`${cfg.canonicalFields[part]?.label ?? part} is not available in the selected Log Sources`);
    }
    const expr = paths.length === 1 ? quotePath(paths[0]) : `coalesce(${paths.map(quotePath).join(', ')})`;
    return `${expr} as ${part}`;
  });
  return `fields ${exprs.join(', ')}\n| stats count(*) as count by ${parts.join(', ')}\n| sort count desc`;
}

function pathsFor(cfg: ConfigSummary, name: string, sources: string[]): string[] {
  const f = cfg.canonicalFields[name];
  const out: string[] = [];
  for (const src of cfg.sources.map((s) => s.name)) {
    if (sources.length && !sources.includes(src)) continue;
    const p = f?.paths?.[src];
    if (p && !out.includes(p)) out.push(p);
  }
  return out;
}

/**
 * The filtering commands of a step's text (before the first stats or pattern), kept
 * when re-grouping so a query's own conditions survive (mirrors Go D8).
 */
const PRESENTATIONAL = new Set(['fields', 'sort', 'limit', 'display']);

export function entriesPrefix(s: Step): string {
  const kept: string[] = [];
  for (const cmd of splitPipeline(s.text)) {
    const name = commandName(cmd);
    if (AGGREGATING.has(name)) break;
    if (!PRESENTATIONAL.has(name) || (name === 'fields' && /\sas\s/i.test(cmd))) kept.push(cmd);
  }
  return kept.length ? kept.join('\n| ') + '\n| ' : '';
}

/** Filters selecting one aggregated row's group (raw columns, bins excluded). */
export function rowFilters(cfg: ConfigSummary, s: Step, row: Row): Filter[] {
  return groupByColumns(s.text)
    .filter((col) => !isBinColumn(col))
    .map((col) => {
      const value = row[col] ?? '';
      // An empty group value means the field was missing on those entries.
      const op: Op = value === '' ? 'absent' : 'eq';
      const values = value === '' ? [] : [value];
      const field = cfg.canonicalFields[col] ? col : canonicalFor(cfg, col, s.sources);
      const isComposite = !!(field && cfg.canonicalFields[field]?.composite?.length);
      return field && !(op === 'absent' && isComposite) ? { field, op, values } : { field: col, raw: true, op, values };
    });
}

/** From an aggregated row, list the entries behind it. */
export function showEntries(t: Trail, cfg: ConfigSummary, row: Row): Trail {
  const s = current(t);
  const filters = rowFilters(cfg, s, row);
  const label = filters.length ? filters.map((f) => f.values[0]).join(' · ') : 'entries';
  return push(t, { ...s, id: newId(), label: `${label} → entries`, filters: [...s.filters, ...filters], mode: 'entries', requestSet: undefined });
}

/** Open a declared follow-up without a Request Set, binding row values. */
export function followUp(t: Trail, target: SavedQuery, bind: Record<string, string>, row: Row): Trail {
  const s = current(t);
  const values: Record<string, string> = {};
  for (const [param, col] of Object.entries(bind)) values[param] = row[col] ?? '';
  return push(t, { ...stepFromSaved(target, values), filters: [...s.filters] });
}

/**
 * Restrict a target query to a collected Request Set (docs/adr/0003). A
 * target that opens as a Timeline gets the set's window, extended so the
 * Jobs queued near its end still fit.
 */
export function requestSetStep(
  t: Trail,
  cfg: ConfigSummary,
  target: SavedQuery,
  ids: string[],
  info: RequestSetInfo,
  label: string,
  setWindow?: { start: number; end: number },
): Trail {
  const step = stepFromSaved(target);
  const range: TimeRange | undefined =
    step.view === 'timeline' && setWindow ? { kind: 'absolute', start: setWindow.start, end: setWindow.end + TIMELINE_AFTER_MS } : undefined;
  return push(t, {
    ...step,
    label: `${info.count} requests · ${label}`,
    filters: [{ field: cfg.requestIdField, op: 'in', values: ids }],
    requestSet: info,
    ...(range ? { range } : {}),
  });
}

// ---------------------------------------------------------------- timeline

/** The time range a step runs over: its own, or the Trail Context's. */
export function stepRange(t: Trail): TimeRange {
  return current(t).range ?? t.ctx.range;
}

/** Open one Request's Timeline around the entry it was picked from. */
export function openTimeline(t: Trail, cfg: ConfigSummary, requestId: string, at: number): Trail {
  return push(t, {
    id: newId(),
    label: `Timeline · ${requestId}`,
    text: TIMELINE_TEXT,
    sources: [],
    filters: [{ field: cfg.requestIdField, op: 'eq', values: [requestId] }],
    mode: 'query',
    view: 'timeline',
    limit: TIMELINE_LIMIT,
    range: { kind: 'absolute', start: at - TIMELINE_BEFORE_MS, end: at + TIMELINE_AFTER_MS },
  });
}

/**
 * A first step that finds one value from every Log Source (the command
 * palette): its entries, or, for a Request, its Timeline over the Trail range.
 */
export function findStep(cfg: ConfigSummary, f: Filter, timeline: boolean): Step {
  const base: Step = { ...adHocStep(), label: describeFilter(cfg, f), filters: [f] };
  if (!timeline) return base;
  return { ...base, label: `Timeline · ${f.values[0]}`, text: TIMELINE_TEXT, view: 'timeline', limit: TIMELINE_LIMIT };
}

// ---------------------------------------------------------------- jobs

/** Every Job of the Trail's Environment, Apps and range (docs/adr/0005). */
export function jobsStep(): Step {
  return { id: newId(), label: 'Jobs', text: '', sources: [], filters: [], mode: 'jobs', limit: INSIGHTS_ROW_LIMIT };
}

/** Drill from the Jobs view into the Jobs of one name: the same query, so it comes from the cache. */
export function openJobName(t: Trail, name: string): Trail {
  const s = current(t);
  return push(t, { ...s, id: newId(), label: `Jobs · ${name}`, jobName: name, jobSort: undefined });
}

// ---------------------------------------------------------------- around

/**
 * Every Log Entry of the Trail's Environment and Apps around one entry,
 * whatever the filters that found it: no filters, Log Sources or query
 * conditions, over [at − AROUND_MS, at + AROUND_MS].
 */
export function openAround(t: Trail, at: number): Trail {
  return push(t, {
    id: newId(),
    label: `Around ${formatTime(at)}`,
    text: DEFAULT_ENTRIES_TEXT,
    sources: [],
    filters: [],
    mode: 'query',
    limit: INSIGHTS_ROW_LIMIT,
    range: { kind: 'absolute', start: at - AROUND_MS, end: at + AROUND_MS },
    anchor: at,
  });
}

/** Whether a step selects Requests a Timeline can draw: one Request, or a Request Set. */
export function timelineEligible(s: Step, cfg: ConfigSummary): boolean {
  if (s.requestSet) return true;
  const field = cfg.requestIdField;
  if (s.filters.some((f) => !f.raw && f.field === field && f.op === 'eq' && f.values.length === 1)) return true;
  return !!s.params?.some((p) => p.field === field && (s.paramValues?.[p.name] ?? '').trim() !== '');
}

export type ViewSettings = Partial<Pick<Step, 'view' | 'align' | 'sort' | 'minLevel' | 'jobFilter' | 'jobSort' | 'boardSort'>>;

/** Changes how the current step is shown; the same query, so no new step. */
export function setStepView(t: Trail, patch: ViewSettings): Trail {
  return replaceCurrent(t, patch);
}

/** Turns Compare on (with a Baseline) or off for the current step; the same query, so no new step. */
export function setCompare(t: Trail, compare: Compare | undefined): Trail {
  const steps = t.steps.map((s, i) => {
    if (i !== t.cursor) return s;
    const { compare: _old, ...rest } = s;
    return compare ? { ...rest, compare } : rest;
  });
  return { ...t, steps };
}

/** Sets the time range: the current step's own when it has one, else the shared Context's. */
export function withRange(t: Trail, range: TimeRange): Trail {
  return current(t).range ? replaceCurrent(t, { range }) : withContext(t, { range });
}

/** Stretches the current step's own window to a day from its start. */
export function widenStep(t: Trail): Trail {
  const r = current(t).range;
  if (!r || r.kind !== 'absolute') return t;
  return replaceCurrent(t, { range: { kind: 'absolute', start: r.start, end: Math.max(r.end, r.start + WIDE_WINDOW_MS) } });
}

// ---------------------------------------------------------------- URL

function toBase64Url(s: string): string {
  const bytes = new TextEncoder().encode(s);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');
}

function fromBase64Url(s: string): string {
  const b64 = s.replaceAll('-', '+').replaceAll('_', '/');
  const bin = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4));
  return new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0)));
}

export function encodeTrail(t: Trail): string {
  return `v${TRAIL_VERSION}.${toBase64Url(JSON.stringify(t))}`;
}

/** Decodes a Trail from encodeTrail output; null when invalid. */
export function decodeTrail(s: string): Trail | null {
  const m = /^v(\d+)\.(.+)$/.exec(s.trim());
  if (!m || Number(m[1]) !== TRAIL_VERSION) return null;
  try {
    const t = JSON.parse(fromBase64Url(m[2])) as Trail;
    if (!isValidContext(t.ctx) || !Array.isArray(t.steps) || t.steps.length === 0 || !t.steps.every(isValidStep)) return null;
    const cursor = Math.min(Math.max(0, t.cursor | 0), t.steps.length - 1);
    return { ...t, cursor };
  } catch {
    return null;
  }
}

function isStringArray(v: unknown): v is string[] {
  return Array.isArray(v) && v.every((x) => typeof x === 'string');
}

function isValidRange(r: TimeRange | undefined): boolean {
  return (
    !!r &&
    ((r.kind === 'relative' && Number.isFinite(r.ms) && r.ms > 0) ||
      (r.kind === 'absolute' && Number.isFinite(r.start) && Number.isFinite(r.end) && r.end > r.start))
  );
}

function isValidContext(c: unknown): c is TrailContext {
  if (!c || typeof c !== 'object') return false;
  const ctx = c as TrailContext;
  return typeof ctx.env === 'string' && isStringArray(ctx.apps) && isValidRange(ctx.range);
}

function optionalIn<V>(v: V | undefined, allowed: readonly V[]): boolean {
  return v === undefined || allowed.includes(v);
}

function isValidView(x: Step): boolean {
  return (
    optionalIn(x.view, VIEWS) &&
    optionalIn(x.align, ALIGNS) &&
    optionalIn(x.sort, SORT_KEYS) &&
    optionalIn(x.minLevel, MIN_LEVELS) &&
    (x.range === undefined || isValidRange(x.range)) &&
    (x.anchor === undefined || Number.isFinite(x.anchor)) &&
    (x.pattern === undefined || typeof x.pattern === 'string') &&
    (x.boardSort === undefined || isBoardSort(x.boardSort)) &&
    (x.compare === undefined || isValidCompare(x.compare)) &&
    (x.profile === undefined || typeof x.profile === 'string') &&
    (x.held === undefined || typeof x.held === 'boolean') &&
    isValidJobsView(x)
  );
}

const JOB_SORT_KEYS: readonly string[] = [...NAME_SORT_KEYS, ...RUN_SORT_KEYS];

function isValidJobsView(x: Step): boolean {
  const sort = x.jobSort;
  return (
    (x.jobName === undefined || typeof x.jobName === 'string') &&
    optionalIn(x.jobFilter, JOB_FILTERS) &&
    (sort === undefined || (!!sort && JOB_SORT_KEYS.includes(sort.key) && typeof sort.desc === 'boolean'))
  );
}

function isValidFilter(f: unknown): f is Filter {
  if (!f || typeof f !== 'object') return false;
  const x = f as Filter;
  return typeof x.field === 'string' && ['eq', 'neq', 'in', 'absent'].includes(x.op) && isStringArray(x.values);
}

/** Shape-checks a step from an untrusted link (the server validates the rest). */
function isValidStep(s: unknown): s is Step {
  if (!s || typeof s !== 'object') return false;
  const x = s as Step;
  return (
    typeof x.id === 'string' &&
    typeof x.label === 'string' &&
    typeof x.text === 'string' &&
    isStringArray(x.sources) &&
    Array.isArray(x.filters) &&
    x.filters.every(isValidFilter) &&
    MODES.includes(x.mode) &&
    isValidView(x)
  );
}

export function trailFromHash(hash: string): Trail | null {
  const params = new URLSearchParams(hash.replace(/^#/, ''));
  const t = params.get('t');
  return t ? decodeTrail(t) : null;
}

export function hashFor(t: Trail): string {
  return `#t=${encodeTrail(t)}`;
}
