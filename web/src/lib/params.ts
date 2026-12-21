// Query variables: the {{name}} placeholders in a query's text. A Saved Query
// declares them in YAML; anything typed in the editor is detected here and
// given a guessed declaration the user can change (see DECISIONS D3).

import type { CanonicalField, FieldType, Param } from './types';

/** Mirrors placeholderRE in internal/config/types.go. */
const PLACEHOLDER_RE = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g;

/** Names that read as numbers: min_status, max_latency_ms, error_count, limit. */
const INT_NAME_RE = /^(min|max)_|_(count|ms|seconds|limit|size)$|^(limit|count|threshold)$/i;

const ID_SUFFIX_RE = /_?id$/i;

const FIELD_KIND_PREFIX = 'field:';

/** The kind of a variable, as offered by the editor's type picker. */
export type ParamKind = FieldType | `${typeof FIELD_KIND_PREFIX}${string}`;

export interface KindOption {
  kind: ParamKind;
  label: string;
}

/** The distinct placeholder names in text, in order of first appearance. */
export function placeholderNames(text: string): string[] {
  const names = [...text.matchAll(PLACEHOLDER_RE)].map((m) => m[1]);
  return [...new Set(names)];
}

function normalize(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]/g, '');
}

/** The Canonical Field a variable name refers to: account, accountId and account_id all mean "account". */
export function fieldForName(name: string, fields: Record<string, CanonicalField>): string | undefined {
  const candidates = new Set([normalize(name), normalize(name.replace(ID_SUFFIX_RE, ''))]);
  return Object.keys(fields).find((field) => candidates.has(normalize(field)));
}

/** A declaration for a variable nobody declared: a Canonical Field when the name matches one, else a typed literal. */
export function guessParam(name: string, fields: Record<string, CanonicalField>): Param {
  const field = fieldForName(name, fields);
  if (field) return { name, field };
  return { name, type: INT_NAME_RE.test(name) ? 'int' : 'string' };
}

/**
 * The declarations for every placeholder in text: the declared one when
 * there is one, otherwise a guess. Declarations the text no longer uses are
 * left out.
 */
export function reconcileParams(text: string, declared: Param[], fields: Record<string, CanonicalField>): Param[] {
  const byName = new Map(declared.map((p) => [p.name, p]));
  return placeholderNames(text).map((name) => byName.get(name) ?? guessParam(name, fields));
}

export function kindOf(p: Param): ParamKind {
  return p.field ? `${FIELD_KIND_PREFIX}${p.field}` : (p.type ?? 'string');
}

/** The kinds the picker offers for p: plain types, then every Canonical Field. */
export function kindOptions(p: Param, fields: Record<string, CanonicalField>): KindOption[] {
  const plain: KindOption[] = [
    { kind: 'string', label: 'Text' },
    { kind: 'int', label: 'Number' },
  ];
  const keepsEnum = p.type === 'enum' && p.values?.length ? [{ kind: 'enum' as const, label: 'One of a list' }] : [];
  const byField = Object.entries(fields).map(([name, f]) => ({
    kind: `${FIELD_KIND_PREFIX}${name}` as ParamKind,
    label: `Field: ${f.label ?? name}`,
  }));
  return [...plain, ...keepsEnum, ...byField];
}

/** Returns p as the given kind, keeping its name, label, default and required flag. */
export function withKind(p: Param, kind: ParamKind): Param {
  if (kind === kindOf(p)) return p;
  const { name, label, default: def, required } = p;
  const base: Param = { name, label, default: def, required };
  const next: Param = kind.startsWith(FIELD_KIND_PREFIX)
    ? { ...base, field: kind.slice(FIELD_KIND_PREFIX.length) }
    : { ...base, type: kind as FieldType, values: kind === 'enum' ? p.values : undefined };
  return dropUndefined(next);
}

/** Replaces the declaration named param.name, or adds it. */
export function upsertParam(params: Param[], param: Param): Param[] {
  return params.some((p) => p.name === param.name)
    ? params.map((p) => (p.name === param.name ? param : p))
    : [...params, param];
}

/** The values of the given params only, so stale entries do not linger in the Trail. */
export function valuesFor(params: Param[], values: Record<string, string>): Record<string, string> {
  return Object.fromEntries(params.filter((p) => values[p.name] !== undefined).map((p) => [p.name, values[p.name]]));
}

function dropUndefined(p: Param): Param {
  return Object.fromEntries(Object.entries(p).filter(([, v]) => v !== undefined)) as unknown as Param;
}
