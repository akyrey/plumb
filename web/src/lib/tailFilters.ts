// Local filters on Live Tail (D56): narrow what is shown among the buffered
// and incoming entries without restarting the stream or starting a new billed
// session. "Apply to query" turns them into real Trail filters.

import type { ConfigSummary, Filter } from './types';
import { facetValue, type FacetSpec } from './facets';
import { SOURCE, type DisplayRow } from './results';
import { sourceLabel } from './sourceLabel';
import { canonicalOf, current, describeFilter, newId, push, type Trail } from './trail';

/** canonical: a Canonical Field, read per Log Source; raw: a JSON path; source: the Log Source. */
export type TailFilterKind = 'canonical' | 'raw' | 'source';

/** eq: show only this value; neq: hide it. */
export type TailFilterOp = 'eq' | 'neq';

export interface TailFilter {
  readonly kind: TailFilterKind;
  /** Canonical Field name, JSON path, or @source. */
  readonly field: string;
  readonly op: TailFilterOp;
  readonly value: string;
}

/** A removable chip in the Live Tail header: a field's show-only values, or one hidden value. */
export interface TailFilterChip {
  key: string;
  label: string;
  filters: TailFilter[];
}

/**
 * A filter for a clicked value: the Log Source facet, else the Canonical Field
 * behind the path (for the entry's Log Source when known), else the raw path.
 */
export function tailFilterFor(cfg: ConfigSummary, path: string, value: string, op: TailFilterOp, source?: string): TailFilter {
  if (path === SOURCE) return { kind: 'source', field: SOURCE, op, value };
  const canonical = canonicalOf(cfg, path, source ? [source] : []);
  return canonical ? { kind: 'canonical', field: canonical, op, value } : { kind: 'raw', field: path, op, value };
}

const sameTarget = (a: TailFilter, b: TailFilter) => a.kind === b.kind && a.field === b.field && a.value === b.value;
const same = (a: TailFilter, b: TailFilter) => sameTarget(a, b) && a.op === b.op;

/** Adds f, replacing a filter on the same value (showing a hidden value, or the reverse). */
export function withTailFilter(filters: readonly TailFilter[], f: TailFilter): TailFilter[] {
  if (filters.some((x) => same(x, f))) return [...filters];
  return [...filters.filter((x) => !sameTarget(x, f)), f];
}

export function withoutTailFilters(filters: readonly TailFilter[], remove: readonly TailFilter[]): TailFilter[] {
  return filters.filter((x) => !remove.some((r) => same(r, x)));
}

const groupKey = (f: TailFilter) => `${f.kind}:${f.field}`;

function specOf(f: TailFilter): FacetSpec {
  return { key: f.field, label: f.field, kind: f.kind, field: f.field };
}

/** Log Source filters leave alone entries of no configured Log Source, as the picker always did. */
function exempt(cfg: ConfigSummary, f: TailFilter, row: DisplayRow): boolean {
  return f.kind === 'source' && !cfg.sources.some((s) => s.name === row.source);
}

/**
 * Whether an entry shows: for each field with show-only values, it has one of
 * them (values of one field OR, fields AND); it has no hidden value.
 */
export function matchesTailFilters(cfg: ConfigSummary, filters: readonly TailFilter[], row: DisplayRow): boolean {
  const shown = new Map<string, TailFilter[]>();
  for (const f of filters) {
    if (exempt(cfg, f, row)) continue;
    const v = facetValue(cfg, specOf(f), row);
    if (f.op === 'neq') {
      if (v === f.value) return false;
      continue;
    }
    shown.set(groupKey(f), [...(shown.get(groupKey(f)) ?? []), f]);
  }
  return [...shown.values()].every((group) => group.some((f) => facetValue(cfg, specOf(f), row) === f.value));
}

/** Indexes of the rows that show. */
export function matchingIndexes(cfg: ConfigSummary, filters: readonly TailFilter[], rows: readonly DisplayRow[]): number[] {
  if (!filters.length) return rows.map((_, i) => i);
  return rows.flatMap((r, i) => (matchesTailFilters(cfg, filters, r) ? [i] : []));
}

/** The Log Source picker's selection (empty: all) from the Log Source filters. */
export function shownSources(cfg: ConfigSummary, filters: readonly TailFilter[]): string[] {
  const src = filters.filter((f) => f.kind === 'source');
  if (!src.length) return [];
  const only = src.filter((f) => f.op === 'eq').map((f) => f.value);
  const hidden = new Set(src.filter((f) => f.op === 'neq').map((f) => f.value));
  const base = only.length ? only : cfg.sources.map((s) => s.name);
  return base.filter((n) => !hidden.has(n));
}

/** The picker changed: its selection replaces every Log Source filter. */
export function withShownSources(filters: readonly TailFilter[], names: readonly string[]): TailFilter[] {
  const rest = filters.filter((f) => f.kind !== 'source');
  return [...rest, ...names.map((value): TailFilter => ({ kind: 'source', field: SOURCE, op: 'eq', value }))];
}

function fieldName(cfg: ConfigSummary, f: TailFilter): string {
  if (f.kind === 'source') return 'Log Source';
  if (f.kind === 'canonical') return cfg.canonicalFields[f.field]?.label ?? f.field;
  return f.field;
}

function valueText(cfg: ConfigSummary, f: TailFilter): string {
  return f.kind === 'source' ? sourceLabel(cfg.sources, f.value) : f.value;
}

/** Chips in filter order: one per field's show-only values, one per hidden value. */
export function tailFilterChips(cfg: ConfigSummary, filters: readonly TailFilter[]): TailFilterChip[] {
  const chips: TailFilterChip[] = [];
  for (const f of filters) {
    if (f.op === 'neq') {
      chips.push({ key: `neq:${groupKey(f)}:${f.value}`, label: `${fieldName(cfg, f)} ≠ ${valueText(cfg, f)}`, filters: [f] });
      continue;
    }
    const key = `eq:${groupKey(f)}`;
    const at = chips.findIndex((c) => c.key === key);
    if (at < 0) {
      chips.push({ key, label: `${fieldName(cfg, f)} = ${valueText(cfg, f)}`, filters: [f] });
      continue;
    }
    const group = [...chips[at].filters, f];
    chips[at] = { key, label: `${fieldName(cfg, f)} = ${group.map((g) => valueText(cfg, g)).join(' or ')}`, filters: group };
  }
  return chips;
}

/** Trail filters for the field filters: show-only values of one field become one `in`. */
function trailFilters(filters: readonly TailFilter[]): Filter[] {
  const out: Filter[] = [];
  const shown = new Map<string, number>();
  for (const f of filters) {
    if (f.kind === 'source') continue;
    const base = f.kind === 'raw' ? { field: f.field, raw: true } : { field: f.field };
    if (f.op === 'neq') {
      out.push({ ...base, op: 'neq', values: [f.value] });
      continue;
    }
    const at = shown.get(groupKey(f));
    if (at === undefined) {
      shown.set(groupKey(f), out.length);
      out.push({ ...base, op: 'eq', values: [f.value] });
      continue;
    }
    out[at] = { ...out[at], op: 'in', values: [...out[at].values, f.value] };
  }
  return out;
}

/** The step's Log Sources after the Log Source filters, in config order; null when they select none. */
function stepSources(cfg: ConfigSummary, sources: readonly string[], filters: readonly TailFilter[]): string[] | null {
  const src = filters.filter((f) => f.kind === 'source');
  if (!src.length) return [...sources];
  const known = cfg.sources.map((s) => s.name);
  const base = sources.length ? sources : known;
  const only = new Set(src.filter((f) => f.op === 'eq').map((f) => f.value));
  const hidden = new Set(src.filter((f) => f.op === 'neq').map((f) => f.value));
  const next = known.filter((n) => base.includes(n) && (!only.size || only.has(n)) && !hidden.has(n));
  return next.length ? next : null;
}

/**
 * "Apply to query": one new step with the local filters as Trail filters (the
 * Log Source ones narrow the step's Log Sources). t is returned unchanged when
 * there is nothing to apply or the Log Sources would select nothing.
 */
export function applyToTrail(t: Trail, cfg: ConfigSummary, filters: readonly TailFilter[]): Trail {
  if (!filters.length) return t;
  const s = current(t);
  const sources = stepSources(cfg, s.sources, filters);
  if (!sources) return t;
  const added = trailFilters(filters);
  const label = [
    ...added.map((f) => describeFilter(cfg, f)),
    ...(sources.join() === s.sources.join() ? [] : [`Log Source = ${sources.join(', ')}`]),
  ].join(', ');
  return push(t, { ...s, id: newId(), label, sources, filters: [...s.filters, ...added], requestSet: undefined });
}
