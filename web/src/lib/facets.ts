// Field facets: the most frequent values of useful fields among the rows
// already loaded, counted in the browser (no extra Insights query).

import type { ConfigSummary, Row } from './types';
import { lookup, stringify } from './json';
import { isAggregating } from './insightsText';
import { isEntries, SOURCE, type DisplayRow } from './results';

/** canonical: a Canonical Field; source: the Log Source; raw: a JSON path. */
export type FacetKind = 'canonical' | 'source' | 'raw';

export interface FacetSpec {
  key: string;
  label: string;
  kind: FacetKind;
  /** Canonical Field name, JSON path, or @source. */
  field: string;
  /** Added by the user, who can remove it. */
  removable?: boolean;
}

export interface FacetValue {
  value: string;
  count: number;
}

export interface Facet {
  spec: FacetSpec;
  /** Every value seen, most frequent first. */
  values: FacetValue[];
  /** Rows without the field. */
  missing: number;
  total: number;
}

/** Values shown per facet before "N more". */
export const FACET_TOP = 8;

export const SOURCE_FACET: FacetSpec = { key: SOURCE, label: 'Log Source', kind: 'source', field: SOURCE };

/** Where loggers write the level: by name (level_name) or by name or number (level). */
const LEVEL_PATHS = ['level_name', 'level'];

/** Insights' own columns, and ours, never worth a facet of their own. */
const META_COLUMN = /^@/;

/**
 * Whether a result gets facets: raw entries, or the columns a query ending in
 * `fields` projects (anything not aggregated by stats or pattern).
 */
export function showsFacets(rows: readonly Row[], text: string): boolean {
  return rows.length > 0 && (isEntries([...rows]) || !isAggregating(text));
}

/**
 * Rows without a Log Source (projected rows carry no @message to classify)
 * take the step's, when it reads only one; rows are returned unchanged otherwise.
 */
export function withStepSource(rows: DisplayRow[], sources: readonly string[]): DisplayRow[] {
  if (sources.length !== 1 || rows.every((r) => r.source)) return rows;
  return rows.map((r) => (r.source ? r : { ...r, source: sources[0] }));
}

/** A row's value at a path: from its parsed entry, else from a projected column of that name. */
function valueAt(row: DisplayRow, path: string): string {
  if (row.entry) return stringify(lookup(row.entry, path));
  return row.raw[path] ?? '';
}

/** Canonical Fields worth a facet: not the request id (unique per Request) nor the parts of a composite field. */
function canonicalSpecs(cfg: ConfigSummary): FacetSpec[] {
  const parts = new Set(Object.values(cfg.canonicalFields).flatMap((f) => f.composite ?? []));
  return Object.entries(cfg.canonicalFields)
    .filter(([name]) => name !== cfg.requestIdField && !parts.has(name))
    .map(([name, f]) => ({ key: name, label: f.label ?? name, kind: 'canonical', field: name }));
}

function levelSpec(rows: readonly DisplayRow[]): FacetSpec | null {
  const path = LEVEL_PATHS.find((p) => rows.some((r) => valueAt(r, p) !== ''));
  return path ? { key: path, label: 'Level', kind: 'raw', field: path } : null;
}

/** Every path some Canonical Field reads, the request id's included. */
function canonicalPaths(cfg: ConfigSummary): Set<string> {
  return new Set(Object.values(cfg.canonicalFields).flatMap((f) => Object.values(f.paths ?? {})));
}

/**
 * Projected rows' other columns, in the order the query names them: not
 * Insights' @ columns nor those a Canonical Field or the level already reads.
 */
function columnSpecs(cfg: ConfigSummary, rows: readonly DisplayRow[], taken: ReadonlySet<string>): FacetSpec[] {
  const covered = canonicalPaths(cfg);
  const cols = [...new Set(rows.filter((r) => !r.entry).flatMap((r) => Object.keys(r.raw)))];
  return cols
    .filter((c) => !META_COLUMN.test(c) && !covered.has(c) && !taken.has(c))
    .map((c): FacetSpec => ({ key: c, label: c, kind: 'raw', field: c }));
}

/** The facets to show: Log Source, Canonical Fields, level, projected columns, then the user's own paths. */
export function facetSpecs(cfg: ConfigSummary, rows: readonly DisplayRow[], extraPaths: readonly string[]): FacetSpec[] {
  const level = levelSpec(rows);
  const fixed = [SOURCE_FACET, ...canonicalSpecs(cfg), ...(level ? [level] : [])];
  const base = [...fixed, ...columnSpecs(cfg, rows, new Set(fixed.map((s) => s.key)))];
  const keys = new Set(base.map((s) => s.key));
  const extra = extraPaths
    .filter((p) => !keys.has(p))
    .map((p): FacetSpec => ({ key: p, label: p, kind: 'raw', field: p, removable: true }));
  return [...base, ...extra];
}

function canonicalValue(cfg: ConfigSummary, name: string, row: DisplayRow): string {
  const f = cfg.canonicalFields[name];
  if (!f) return '';
  if (f.composite?.length) {
    const parts = f.composite.map((part) => canonicalValue(cfg, part, row));
    return parts.every(Boolean) ? parts.join(' ') : '';
  }
  const path = f.paths?.[row.source];
  if (row.entry) return path ? valueAt(row, path) : '';
  // A projected row: the column named after the path for its Log Source; when
  // that is unknown, the column of whichever path the query projected.
  const candidates = row.source ? (path ? [path] : []) : Object.values(f.paths ?? {});
  return candidates.map((p) => valueAt(row, p)).find(Boolean) ?? '';
}

/** The row's value for a facet; empty when the row lacks it. */
export function facetValue(cfg: ConfigSummary, spec: FacetSpec, row: DisplayRow): string {
  if (spec.kind === 'source') return row.source;
  if (spec.kind === 'canonical') return canonicalValue(cfg, spec.field, row);
  if (spec.field in row.raw) return row.raw[spec.field];
  return row.entry ? stringify(lookup(row.entry, spec.field)) : '';
}

function byCountThenValue(a: FacetValue, b: FacetValue): number {
  return b.count - a.count || a.value.localeCompare(b.value);
}

export function computeFacet(cfg: ConfigSummary, spec: FacetSpec, rows: readonly DisplayRow[]): Facet {
  const counts = new Map<string, number>();
  let missing = 0;
  for (const row of rows) {
    const v = facetValue(cfg, spec, row);
    if (v === '') missing++;
    else counts.set(v, (counts.get(v) ?? 0) + 1);
  }
  const values = [...counts].map(([value, count]) => ({ value, count })).toSorted(byCountThenValue);
  return { spec, values, missing, total: rows.length };
}

/** Facets with at least one value; a path the user added stays even when empty, so they can see it matched nothing. */
export function computeFacets(cfg: ConfigSummary, specs: readonly FacetSpec[], rows: readonly DisplayRow[]): Facet[] {
  return specs.map((s) => computeFacet(cfg, s, rows)).filter((f) => f.values.length > 0 || f.spec.removable);
}

export function splitTop(values: readonly FacetValue[], n: number, expanded: boolean): { shown: FacetValue[]; hidden: number } {
  if (expanded || values.length <= n) return { shown: [...values], hidden: 0 };
  return { shown: values.slice(0, n), hidden: values.length - n };
}

/** Reads the stored list of user-added facet paths, ignoring anything malformed. */
export function parseFacetPaths(raw: string | null): string[] {
  if (!raw) return [];
  try {
    const data: unknown = JSON.parse(raw);
    return Array.isArray(data) ? data.filter((p): p is string => typeof p === 'string' && p.trim() !== '') : [];
  } catch {
    return [];
  }
}

export function withFacetPath(paths: readonly string[], path: string): string[] {
  const p = path.trim();
  return !p || paths.includes(p) ? [...paths] : [...paths, p];
}

export function withoutFacetPath(paths: readonly string[], path: string): string[] {
  return paths.filter((p) => p !== path);
}
