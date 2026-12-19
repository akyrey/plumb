// Tenant / Integrator profiles (docs/DECISIONS.md D55): the profile step,
// adding up its query's rows into totals, top Endpoints and counterparts,
// its trend and exceptions, and the steps every figure drills into. Pure
// functions only.

import type { ConfigSummary, Filter, ProfilesConfig, Row } from './types';
import { DEFAULT_ENTRIES_TEXT, INSIGHTS_ROW_LIMIT, newId, type Step } from './trail';
import { COL, ENDPOINT_FIELD, SERVER_ERROR_STATUS, STATUS_FIELD, endpointOf } from './board';
import { isBinColumn, quotePath } from './insightsText';
import { parseInsightsTime } from './time';

/** The Canonical Field exceptions are grouped by; mirrors config.ExceptionClassField. */
export const EXCEPTION_FIELD = 'exception_class';
/** Columns of the exceptions query; mirrors query.CountAlias and query.LastSeenAlias. */
const EXC_COL = { count: 'count', lastSeen: 'plumb_last_seen' } as const;
const CLIENT_ERROR_STATUS = 400;
const PERCENT = 100;
const MS_PER_S = 1000;

export interface Counts {
  requests: number;
  serverErrors: number;
  clientErrors: number;
}

export interface Totals extends Counts {
  serverErrorPct: number;
  clientErrorPct: number;
}

export interface ProfileEndpoint extends Counts {
  /** "GET api.v1.categories.index": the endpoint Canonical Field's value. */
  endpoint: string;
  parts: Record<string, string>;
}

export interface CounterpartValue extends Counts {
  /** The value; '' for Requests without one. */
  value: string;
}

/** Another profiled field's values: the Integrators of a Tenant, the Tenants of an Integrator. */
export interface Counterpart {
  field: string;
  values: CounterpartValue[];
}

export interface ProfileSummary {
  total: Totals;
  endpoints: ProfileEndpoint[];
  counterparts: Counterpart[];
}

export interface ExceptionRow {
  cls: string;
  count: number;
  /** Epoch ms; NaN when unknown. */
  lastSeen: number;
}

export type StatusClass = '5xx' | '4xx';

/** What a drill-down narrows the profile to; nothing: all its entries. */
export interface Drill {
  endpoint?: string;
  counterpart?: { field: string; value: string };
  status?: StatusClass;
}

// ---------------------------------------------------------------- fields

/** Whether a profile can be opened for values of Canonical Field field. */
export function canProfile(cfg: ConfigSummary, field: string | undefined): boolean {
  return !!field && !!cfg.profiles?.fields.includes(field);
}

export function fieldLabel(cfg: ConfigSummary, field: string): string {
  return cfg.canonicalFields[field]?.label ?? field;
}

// ---------------------------------------------------------------- step

/** A profile of one value of field, over the profile source, at the row maximum. */
export function profileStep(cfg: ConfigSummary, field: string, value: string): Step {
  return {
    id: newId(),
    label: `${fieldLabel(cfg, field)} ${value}`,
    text: '',
    sources: cfg.profiles ? [cfg.profiles.source] : [],
    filters: [{ field, op: 'eq', values: [value] }],
    mode: 'profile',
    profile: field,
    limit: INSIGHTS_ROW_LIMIT,
  };
}

function valueFilter(step: Step): Filter | undefined {
  return step.filters.find((f) => f.field === step.profile && f.op === 'eq' && f.values.length === 1);
}

/** The profiled value of a profile step; '' when it has none. */
export function profileValue(step: Step): string {
  return valueFilter(step)?.values[0] ?? '';
}

// ---------------------------------------------------------------- summary

function count(v: string | undefined): number {
  const n = Number(v);
  return v === undefined || v === '' || Number.isNaN(n) ? 0 : n;
}

function countsOf(row: Row): Counts {
  const serverErrors = count(row[COL.serverErrors]);
  return { requests: count(row[COL.requests]), serverErrors, clientErrors: Math.max(0, count(row[COL.errors]) - serverErrors) };
}

function add(a: Counts, b: Counts): Counts {
  return { requests: a.requests + b.requests, serverErrors: a.serverErrors + b.serverErrors, clientErrors: a.clientErrors + b.clientErrors };
}

const ZERO: Counts = { requests: 0, serverErrors: 0, clientErrors: 0 };

function share(part: number, whole: number): number {
  return whole > 0 ? (PERCENT * part) / whole : 0;
}

/** Adds the rows up by key, keeping the first row of each key for its extra fields. */
function sumBy<T extends Counts>(rows: Row[], key: (r: Row) => string, make: (k: string, r: Row) => Omit<T, keyof Counts>): T[] {
  const out = new Map<string, T>();
  for (const r of rows) {
    const k = key(r);
    const prev = out.get(k);
    out.set(k, prev ? { ...prev, ...add(prev, countsOf(r)) } : ({ ...make(k, r), ...countsOf(r) } as T));
  }
  return [...out.values()].toSorted((a, b) => b.requests - a.requests);
}

/** Adds up the profile query's rows (one per Endpoint and counterpart values). */
export function summarizeProfile(rows: Row[], profiles: ProfilesConfig, field: string): ProfileSummary {
  const sum = rows.map(countsOf).reduce(add, ZERO);
  const endpoints = sumBy<ProfileEndpoint>(
    rows,
    (r) => endpointOf(r, profiles),
    (endpoint, r) => ({ endpoint, parts: Object.fromEntries(profiles.endpointColumns.map((c) => [c, r[c] ?? ''])) }),
  );
  const counterparts = profiles.fields
    .filter((f) => f !== field)
    .map((f) => ({ field: f, values: sumBy<CounterpartValue>(rows, (r) => r[f] ?? '', (value) => ({ value })) }));
  return {
    total: { ...sum, serverErrorPct: share(sum.serverErrors, sum.requests), clientErrorPct: share(sum.clientErrors, sum.requests) },
    endpoints,
    counterparts,
  };
}

/** The n busiest Endpoints, or the n with the most errors (5xx + 4xx), leaving out those without. */
export function topBy(endpoints: ProfileEndpoint[], by: 'requests' | 'errors', n: number): ProfileEndpoint[] {
  if (by === 'requests') return endpoints.toSorted((a, b) => b.requests - a.requests).slice(0, n);
  const errors = (e: Counts) => e.serverErrors + e.clientErrors;
  return endpoints
    .filter((e) => errors(e) > 0)
    .toSorted((a, b) => errors(b) - errors(a) || b.serverErrors - a.serverErrors)
    .slice(0, n);
}

// ---------------------------------------------------------------- trend and exceptions

export interface TrendChart {
  /** Epoch seconds, ascending. */
  xs: number[];
  series: { label: string; values: number[] }[];
}

/** Requests, 5xx and 4xx per bin, for Chart.svelte; null without rows. */
export function trendChart(rows: Row[]): TrendChart | null {
  const points = rows
    .map((r) => {
      const bin = Object.keys(r).find(isBinColumn);
      return { at: bin ? parseInsightsTime(r[bin]) : NaN, c: countsOf(r) };
    })
    .filter((p) => !Number.isNaN(p.at))
    .toSorted((a, b) => a.at - b.at);
  if (!points.length) return null;
  return {
    xs: points.map((p) => p.at / MS_PER_S),
    series: [
      { label: 'Requests', values: points.map((p) => p.c.requests) },
      { label: '5xx', values: points.map((p) => p.c.serverErrors) },
      { label: '4xx', values: points.map((p) => p.c.clientErrors) },
    ],
  };
}

export function exceptionRows(rows: Row[]): ExceptionRow[] {
  return rows.map((r) => ({ cls: r[EXCEPTION_FIELD] ?? '', count: count(r[EXC_COL.count]), lastSeen: parseInsightsTime(r[EXC_COL.lastSeen] ?? '') }));
}

// ---------------------------------------------------------------- drill-downs

function statusText(cfg: ConfigSummary, source: string, status: StatusClass | undefined): string {
  if (!status) return DEFAULT_ENTRIES_TEXT;
  const path = quotePath(cfg.canonicalFields[STATUS_FIELD]?.paths?.[source] ?? STATUS_FIELD);
  const cond =
    status === '5xx' ? `${path} >= ${SERVER_ERROR_STATUS}` : `${path} >= ${CLIENT_ERROR_STATUS} and ${path} < ${SERVER_ERROR_STATUS}`;
  return `filter ${cond}\n| ${DEFAULT_ENTRIES_TEXT}`;
}

function drillFilter(d: Drill): Filter | undefined {
  if (d.endpoint !== undefined) return { field: ENDPOINT_FIELD, op: 'eq', values: [d.endpoint] };
  if (!d.counterpart) return undefined;
  const { field, value } = d.counterpart;
  return value === '' ? { field, op: 'absent', values: [] } : { field, op: 'eq', values: [value] };
}

function drillLabel(cfg: ConfigSummary, profile: Step, d: Drill): string {
  const parts = [profile.label];
  if (d.endpoint !== undefined) parts.push(d.endpoint);
  if (d.counterpart) parts.push(`${fieldLabel(cfg, d.counterpart.field)} ${d.counterpart.value || '(none)'}`);
  if (d.status) parts.push(d.status);
  return parts.join(' · ');
}

/** The profile's entries in its source, narrowed to an Endpoint, a counterpart and/or a status class. */
export function drillStep(cfg: ConfigSummary, profile: Step, d: Drill): Step {
  const source = cfg.profiles?.source ?? profile.sources[0] ?? '';
  const own = valueFilter(profile);
  const extra = drillFilter(d);
  return {
    id: newId(),
    label: drillLabel(cfg, profile, d),
    text: statusText(cfg, source, d.status),
    sources: [source],
    filters: [...(own ? [own] : []), ...(extra ? [extra] : [])],
    mode: 'query',
  };
}

/** The profile's failing (5xx) entries: the step its Request Set is collected from. */
export function failingStep(cfg: ConfigSummary, profile: Step): Step {
  return drillStep(cfg, profile, { status: '5xx' });
}

/** The profile's entries of one exception class, from the Log Sources its exceptions are read from. */
export function exceptionStep(cfg: ConfigSummary, profile: Step, cls: string): Step {
  const own = valueFilter(profile);
  return {
    id: newId(),
    label: `${profile.label} · ${cls}`,
    text: DEFAULT_ENTRIES_TEXT,
    sources: cfg.profiles?.exceptionSources[profile.profile ?? ''] ?? [],
    filters: [...(own ? [own] : []), { field: EXCEPTION_FIELD, op: 'eq', values: [cls] }],
    mode: 'query',
  };
}
