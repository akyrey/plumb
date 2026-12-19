// Lines a step's result up with its Baseline's (DECISIONS D54): grouped rows
// joined on their group-by columns, Message Patterns on their text, and
// time series shifted onto the current range. Pure and immutable.

import type { Row } from './types';
import { patternSegments } from './patterns';
import { parseInsightsTime } from './time';
import { groupByColumns, isBinColumn } from './insightsText';

export type CompareStatus = 'new' | 'gone' | 'both';

/** One numeric column of a joined row. Null means no value (row missing on that side, or empty). */
export interface MetricCell {
  current: number | null;
  baseline: number | null;
  /** current − baseline, a missing row counting as 0; null when a value is empty. */
  delta: number | null;
  /** Change in percent of the baseline; null when the baseline is 0 or missing. */
  pct: number | null;
}

export interface CompareRow {
  /** Joined key, for {#each} keys. */
  id: string;
  keys: Record<string, string>;
  status: CompareStatus;
  metrics: Record<string, MetricCell>;
  /** Non-numeric columns: the current value, else the baseline's. */
  info: Record<string, string>;
  current?: Row;
  baseline?: Row;
}

export interface CompareTable {
  keyCols: string[];
  metricCols: string[];
  infoCols: string[];
  rows: CompareRow[];
}

export type CompareSortBy = 'key' | 'status' | 'current' | 'baseline' | 'delta' | 'absDelta' | 'pct';

export interface CompareSort {
  /** A key column, or a metric column; ignored for status. */
  col: string;
  by: CompareSortBy;
  desc: boolean;
}

const NUMERIC = /^-?\d+(\.\d+)?([eE][-+]?\d+)?$/;
const PERCENT = 100;
/** Separates key parts; cannot appear in a value Insights returns. */
const KEY_SEP = '\u0000';
const PATTERN = '@pattern';
const PATTERN_COUNT = '@sampleCount';
const PATTERN_SEVERITY = '@severityLabel';

function columnsOf(current: Row[], baseline: Row[], fields?: string[]): string[] {
  const cols = [...(fields ?? [])];
  for (const r of [...current, ...baseline]) for (const k of Object.keys(r)) if (!cols.includes(k)) cols.push(k);
  return cols.filter((c) => c !== '@source');
}

function isNumericColumn(col: string, rows: Row[]): boolean {
  let seen = 0;
  for (const r of rows) {
    const v = r[col];
    if (v === undefined || v === '') continue;
    if (!NUMERIC.test(v)) return false;
    seen++;
  }
  return seen > 0;
}

function num(row: Row | undefined, col: string): number | null {
  const v = row?.[col];
  return v === undefined || v === '' ? null : Number(v);
}

function cell(cur: Row | undefined, base: Row | undefined, col: string): MetricCell {
  const current = num(cur, col);
  const baseline = num(base, col);
  // A missing row counts as 0; an empty value on a present row is unknown.
  const c = cur ? current : 0;
  const b = base ? baseline : 0;
  const delta = c === null || b === null ? null : c - b;
  const pct = delta === null || !b ? null : (delta / b) * PERCENT;
  return { current, baseline, delta, pct };
}

/** Sums numeric columns of rows that share a key (e.g. patterns that differ only in token numbering). */
function indexBy(rows: Row[], keyOf: (r: Row) => string, metricCols: string[]): Map<string, Row> {
  const out = new Map<string, Row>();
  for (const r of rows) {
    const k = keyOf(r);
    const prev = out.get(k);
    if (!prev) {
      out.set(k, r);
      continue;
    }
    const merged: Row = { ...prev };
    for (const c of metricCols) merged[c] = String((num(prev, c) ?? 0) + (num(r, c) ?? 0));
    out.set(k, merged);
  }
  return out;
}

interface JoinOptions {
  fields?: string[];
  metrics?: string[];
  info?: string[];
  normalize?: (col: string, value: string) => string;
}

function join(current: Row[], baseline: Row[], keyCols: string[], opts: JoinOptions): CompareTable {
  const cols = columnsOf(current, baseline, opts.fields).filter((c) => !keyCols.includes(c));
  const all = [...current, ...baseline];
  const metricCols = opts.metrics ?? cols.filter((c) => isNumericColumn(c, all));
  const infoCols = opts.info ?? cols.filter((c) => !metricCols.includes(c));
  const normalize = opts.normalize ?? ((_c: string, v: string) => v);
  const keyOf = (r: Row) => keyCols.map((c) => normalize(c, r[c] ?? '')).join(KEY_SEP);
  const cur = indexBy(current, keyOf, metricCols);
  const base = indexBy(baseline, keyOf, metricCols);
  const ids = [...cur.keys(), ...[...base.keys()].filter((k) => !cur.has(k))];
  const rows = ids.map((id): CompareRow => {
    const c = cur.get(id);
    const b = base.get(id);
    const shown = (c ?? b)!;
    return {
      id,
      keys: Object.fromEntries(keyCols.map((k) => [k, shown[k] ?? ''])),
      status: c && b ? 'both' : c ? 'new' : 'gone',
      metrics: Object.fromEntries(metricCols.map((m) => [m, cell(c, b, m)])),
      info: Object.fromEntries(infoCols.map((i) => [i, c?.[i] || b?.[i] || ''])),
      current: c,
      baseline: b,
    };
  });
  return { keyCols, metricCols, infoCols, rows };
}

/** Joins grouped (stats … by …) rows on the group-by columns. */
export function joinResults(current: Row[], baseline: Row[], keyCols: string[], fields?: string[]): CompareTable {
  return join(current, baseline, keyCols, { fields });
}

/** A template with every token written `<*>`, so Insights' token numbering doesn't split a pattern. */
function patternKey(template: string): string {
  return patternSegments(template.trim())
    .map((s) => (s.token ? '<*>' : s.text))
    .join('');
}

/** Joins Message Pattern rows on their template text, comparing their counts. */
export function joinPatterns(current: Row[], baseline: Row[]): CompareTable {
  return join(current, baseline, [PATTERN], {
    metrics: [PATTERN_COUNT],
    info: [PATTERN_SEVERITY],
    normalize: (_c, v) => patternKey(v),
  });
}

/** The parts of a step that decide how its result is joined. */
export interface JoinableStep {
  text: string;
  pattern?: string;
}

/**
 * The joined table for a step compared with its Baseline: Message Patterns on
 * their text, grouped rows on the group-by columns. Null for a time series
 * (bin()), which the chart overlays instead: its bins never match by time.
 */
export function compareTable(step: JoinableStep, current: Row[], baseline: Row[], fields?: string[]): CompareTable | null {
  if (step.pattern) return joinPatterns(current, baseline);
  const keys = groupByColumns(step.text);
  if (keys.some(isBinColumn)) return null;
  return joinResults(current, baseline, keys, fields);
}

const MINUS = '\u2212';
const DECIMALS = 2;
const numberFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: DECIMALS });

/** A figure as the table writes it: grouped thousands, at most two decimals. */
export function formatMetric(n: number | null): string {
  return n === null ? '' : numberFormat.format(n).replace('-', MINUS);
}

/** A change with its sign. */
export function formatDelta(n: number | null): string {
  if (n === null) return '';
  const abs = numberFormat.format(Math.abs(n));
  if (abs === '0') return '0';
  return (n > 0 ? '+' : MINUS) + abs;
}

/** A change in percent; a figure that was 0 or missing in the Baseline is new. */
export function formatPct(m: MetricCell): string {
  if (m.pct === null) return m.current !== null && m.current !== 0 && !m.baseline ? 'new' : '';
  const r = Math.round(m.pct);
  if (r === 0) return '0%';
  return `${r > 0 ? '+' : MINUS}${Math.abs(r).toLocaleString('en-US')}%`;
}

/** Biggest change of the first numeric column first. */
export function defaultSort(t: CompareTable): CompareSort {
  return t.metricCols.length ? { col: t.metricCols[0], by: 'absDelta', desc: true } : { col: '', by: 'status', desc: true };
}

const STATUS_RANK: Record<CompareStatus, number> = { new: 2, gone: 1, both: 0 };

function sortValue(r: CompareRow, s: CompareSort): number | string | null {
  if (s.by === 'status') return STATUS_RANK[r.status];
  if (s.by === 'key') {
    const v = r.keys[s.col] ?? '';
    if (v === '') return null;
    return NUMERIC.test(v) ? Number(v) : v;
  }
  const m = r.metrics[s.col];
  if (!m) return null;
  if (s.by === 'absDelta') return m.delta === null ? null : Math.abs(m.delta);
  return m[s.by];
}

function compareValues(a: number | string, b: number | string): number {
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  return String(a).localeCompare(String(b));
}

/** Sorted copy of rows; empty values last in both directions. */
export function sortCompare(rows: readonly CompareRow[], s: CompareSort): CompareRow[] {
  return rows.toSorted((x, y) => {
    const a = sortValue(x, s);
    const b = sortValue(y, s);
    if (a === null || b === null) return a === b ? 0 : a === null ? 1 : -1;
    const d = compareValues(a, b);
    return s.desc ? -d : d;
  });
}

// ---------------------------------------------------------------- time series

export interface ChartSeries {
  label: string;
  values: (number | null)[];
  /** Drawn as the Baseline (dashed). */
  baseline?: boolean;
}

export interface TimeSeries {
  /** Epoch seconds. */
  xs: number[];
  series: ChartSeries[];
}

const MS_PER_S = 1000;

/**
 * Adds the Baseline's bins to a time series, moved forward by offset (ms) so
 * they line up with the current range: one more series per column, and the
 * union of both sides' bins on the x axis. With binMs (Insights bins
 * start on multiples of their size), a shifted bin that falls between two
 * bins, as after a custom range, is snapped onto the nearest one.
 */
export function overlaySeries(ts: TimeSeries, baselineRows: Row[], binCol: string, offset: number, binMs?: number): TimeSeries {
  const snap = (t: number) => (binMs && binMs > 0 ? Math.round(t / binMs) * binMs : t);
  const shifted = new Map<number, Row>();
  for (const r of baselineRows) {
    const t = parseInsightsTime(r[binCol] ?? '');
    if (!Number.isNaN(t)) shifted.set(Math.round(snap(t + offset) / MS_PER_S), r);
  }
  const xs = [...new Set([...ts.xs, ...shifted.keys()])].toSorted((a, b) => a - b);
  const at = new Map(ts.xs.map((x, i) => [x, i]));
  const current = ts.series.map((s) => ({ ...s, values: xs.map((x) => (at.has(x) ? s.values[at.get(x)!] : null)) }));
  const base = ts.series.map((s) => ({
    label: `${s.label} (baseline)`,
    values: xs.map((x) => num(shifted.get(x), s.label)),
    baseline: true,
  }));
  return { xs, series: [...current, ...base] };
}
