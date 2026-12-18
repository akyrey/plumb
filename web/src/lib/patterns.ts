// Message Patterns: grouping entries into templates with Logs Insights'
// `pattern` command, and going from a template back to its entries
// (DECISIONS D46). Pure and immutable, like trail.ts.

import type { ConfigSummary, Row } from './types';
import { current, DEFAULT_ENTRIES_TEXT, entriesPrefix, newId, push, type Trail } from './trail';
import { quotePath } from './insightsText';

/** The whole raw line; always available. */
export const DEFAULT_PATTERN_FIELD = '@message';
/** Sorts a pattern step's rows most frequent first. */
export const PATTERN_SORT = 'sort @sampleCount desc';
/** How much of a template a breadcrumb shows. */
const LABEL_MAX = 40;

/**
 * A variable part of a template: `<*>`, or a typed token such as
 * `<Time-1>` or `<Token-2>` (the AWS docs' `<{string}-{number}>`).
 */
const TOKEN_RE = /<\*>|<[A-Za-z][A-Za-z0-9_]*-\d+>/g;
const REGEX_META_RE = /[\\^$.*+?()[\]{}|/]/g;
/** Default columns named like a message: the Application (Laravel/Monolog) `message`. */
const MESSAGE_COLUMN_RE = /(^|\.)(message|msg)$/;

export interface PatternSegment {
  text: string;
  token: boolean;
}

export interface PatternRow {
  /** Index of the row in the raw results. */
  index: number;
  pattern: string;
  count: number;
  /** Share of the entries in [0, 1], when known. */
  ratio?: number;
  severity?: string;
}

/** Splits a template into literal text and tokens, for highlighting. */
export function patternSegments(template: string): PatternSegment[] {
  const out: PatternSegment[] = [];
  let last = 0;
  for (const m of template.matchAll(TOKEN_RE)) {
    if (m.index > last) out.push({ text: template.slice(last, m.index), token: false });
    out.push({ text: m[0], token: true });
    last = m.index + m[0].length;
  }
  if (last < template.length) out.push({ text: template.slice(last), token: false });
  return out;
}

function literalRegex(text: string): string {
  return text
    .split(/(\s+)/)
    .map((part) => (/^\s+$/.test(part) ? '\\s+' : part.replace(REGEX_META_RE, '\\$&')))
    .join('');
}

/**
 * The regex (body of an Insights `/…/` literal) matching the lines a
 * template stands for: literal parts escaped, whitespace runs as `\s+`,
 * tokens as `.*?`, anchored but tolerant of surrounding whitespace.
 */
export function patternRegex(template: string): string {
  const trimmed = template.trim();
  if (!trimmed) throw new Error('Cannot match an empty pattern');
  const body = patternSegments(trimmed)
    .map((s) => (s.token ? '.*?' : literalRegex(s.text)))
    .join('');
  return `^\\s*${body}\\s*$`;
}

// ---------------------------------------------------------------- field

function sourcesInScope(cfg: ConfigSummary, sources: string[]) {
  return cfg.sources.filter((s) => sources.length === 0 || sources.includes(s.name));
}

function messageColumns(cols: string[] | undefined): string[] {
  return (cols ?? []).filter((c) => MESSAGE_COLUMN_RE.test(c));
}

/** Fields worth grouping by pattern: @message, plus message columns of the Log Sources in scope. */
export function patternFieldOptions(cfg: ConfigSummary, sources: string[]): string[] {
  const out = [DEFAULT_PATTERN_FIELD];
  for (const src of sourcesInScope(cfg, sources)) {
    for (const col of messageColumns(src.defaultColumns)) if (!out.includes(col)) out.push(col);
  }
  return out;
}

/**
 * The message column when every Log Source in scope has the same one (an
 * Application-only step: Laravel's `message`), else @message, which every
 * entry has.
 */
export function defaultPatternField(cfg: ConfigSummary, sources: string[]): string {
  if (sources.length === 0) return DEFAULT_PATTERN_FIELD;
  const perSource = sourcesInScope(cfg, sources).map((s) => messageColumns(s.defaultColumns)[0]);
  const first = perSource[0];
  return first && perSource.length === sources.length && perSource.every((c) => c === first) ? first : DEFAULT_PATTERN_FIELD;
}

// ---------------------------------------------------------------- steps

/** Group the current step's entries by Message Pattern of field: a new step. */
export function groupByPattern(t: Trail, field: string): Trail {
  const s = current(t);
  return push(t, {
    ...s,
    id: newId(),
    label: `patterns of ${field}`,
    queryId: undefined,
    text: `${entriesPrefix(s)}pattern ${quotePath(field)}\n| ${PATTERN_SORT}`,
    mode: 'query',
    pattern: field,
    requestSet: undefined,
    view: undefined,
    anchor: undefined,
  });
}

function shorten(text: string): string {
  return text.length > LABEL_MAX ? `${text.slice(0, LABEL_MAX)}…` : text;
}

/** From a pattern step, list the entries whose field matches template. */
export function patternEntries(t: Trail, template: string): Trail {
  const s = current(t);
  if (!s.pattern) return t;
  return push(t, {
    ...s,
    id: newId(),
    label: `${shorten(template)} → entries`,
    text: `${entriesPrefix(s)}filter ${quotePath(s.pattern)} like /${patternRegex(template)}/\n| ${DEFAULT_ENTRIES_TEXT}`,
    pattern: undefined,
  });
}

// ---------------------------------------------------------------- results

export function isPatternResult(rows: Row[]): boolean {
  return rows.length > 0 && rows.every((r) => '@pattern' in r);
}

function numberOr(v: string | undefined): number | undefined {
  if (v === undefined || v.trim() === '') return undefined;
  const n = Number(v);
  return Number.isFinite(n) ? n : undefined;
}

/** Pattern rows, most frequent first; the ratio is derived from counts when absent. */
export function patternRows(rows: Row[]): PatternRow[] {
  const parsed = rows.map((r, index) => ({
    index,
    pattern: r['@pattern'] ?? '',
    count: numberOr(r['@sampleCount']) ?? 0,
    ratio: numberOr(r['@ratio']),
    severity: r['@severityLabel'] || undefined,
  }));
  const total = parsed.reduce((sum, r) => sum + r.count, 0);
  const anyRatio = parsed.some((r) => r.ratio !== undefined);
  return parsed
    .map((r) => (anyRatio || total === 0 ? r : { ...r, ratio: r.count / total }))
    .toSorted((a, b) => b.count - a.count);
}
