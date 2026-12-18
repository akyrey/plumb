// Field facets: the most frequent values of useful fields among the rows
// already loaded, counted in the browser (no extra Insights query).

import type { ConfigSummary } from './types';
import { lookup, stringify } from './json';
import { SOURCE, type DisplayRow } from './results';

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

/** Monolog writes the level by name or by number. */
const LEVEL_PATHS = ['level_name', 'level'];

/** Canonical Fields worth a facet: not the request id (unique per Request) nor the parts of a composite field. */
function canonicalSpecs(cfg: ConfigSummary): FacetSpec[] {
  const parts = new Set(Object.values(cfg.canonicalFields).flatMap((f) => f.composite ?? []));
  return Object.entries(cfg.canonicalFields)
    .filter(([name]) => name !== cfg.requestIdField && !parts.has(name))
    .map(([name, f]) => ({ key: name, label: f.label ?? name, kind: 'canonical', field: name }));
}

function levelSpec(rows: readonly DisplayRow[]): FacetSpec | null {
  const path = LEVEL_PATHS.find((p) => rows.some((r) => r.entry && lookup(r.entry, p) !== undefined));
  return path ? { key: path, label: 'Level', kind: 'raw', field: path } : null;
}

/** The facets to show: Log Source, Canonical Fields, level, then the user's own paths. */
export function facetSpecs(cfg: ConfigSummary, rows: readonly DisplayRow[], extraPaths: readonly string[]): FacetSpec[] {
  const level = levelSpec(rows);
  const base = [SOURCE_FACET, ...canonicalSpecs(cfg), ...(level ? [level] : [])];
  const keys = new Set(base.map((s) => s.key));
  const extra = extraPaths
    .filter((p) => !keys.has(p))
    .map((p): FacetSpec => ({ key: p, label: p, kind: 'raw', field: p, removable: true }));
  return [...base, ...extra];
}

function canonicalValue(cfg: ConfigSummary, name: string, row: DisplayRow): string {
  const f = cfg.canonicalFields[name];
  if (!f || !row.entry) return '';
  if (f.composite?.length) {
    const parts = f.composite.map((part) => canonicalValue(cfg, part, row));
    return parts.every(Boolean) ? parts.join(' ') : '';
  }
  const path = f.paths?.[row.source];
  return path ? stringify(lookup(row.entry, path)) : '';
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
