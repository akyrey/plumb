import type { ConfigSummary, Row, TailEvent } from './types';
import { lookup, parseMessage, stringify } from './json';
import { parseInsightsTime } from './time';

export const MESSAGE = '@message';
export const TIMESTAMP = '@timestamp';
export const SOURCE = '@source';

/** A result row prepared for display. */
export interface DisplayRow {
  index: number;
  raw: Row;
  /** Parsed @message, when the row is a raw entry with a JSON message. */
  entry: Record<string, unknown> | null;
  source: string;
}

export function prepare(rows: Row[]): DisplayRow[] {
  return rows.map((raw, index) => ({ index, raw, entry: parseMessage(raw[MESSAGE]), source: raw[SOURCE] ?? '' }));
}

/** Formats epoch ms the way Insights writes @timestamp: "2026-12-11 23:23:13.574" (UTC). */
export function insightsTimestamp(ms: number): string {
  return new Date(ms).toISOString().replace('T', ' ').slice(0, 23);
}

/** Live Tail events as result rows, so they show in the same table as query results. */
export function tailRows(events: readonly TailEvent[]): DisplayRow[] {
  return prepare(
    events.map((e) => ({ [TIMESTAMP]: insightsTimestamp(e.timestamp), [SOURCE]: e.source ?? '', [MESSAGE]: e.message })),
  );
}

/** Index of the row whose @timestamp is closest to at (epoch ms); null when none has one. */
export function nearestIndex(rows: readonly DisplayRow[], at: number): number | null {
  let best: number | null = null;
  let bestGap = Infinity;
  for (const r of rows) {
    const gap = Math.abs(parseInsightsTime(r.raw[TIMESTAMP] ?? '') - at);
    if (gap < bestGap) {
      bestGap = gap;
      best = r.index;
    }
  }
  return best;
}

/** Entry rows carry @message; aggregated (stats) rows do not. */
export function isEntries(rows: Row[]): boolean {
  return rows.length > 0 && rows.some((r) => MESSAGE in r);
}

/**
 * Columns for entry rows: timestamp, source, then the default columns of
 * every Log Source present, in config order.
 */
export function entryColumns(cfg: ConfigSummary, rows: DisplayRow[]): string[] {
  const present = new Set(rows.map((r) => r.source));
  const cols: string[] = [TIMESTAMP, SOURCE];
  for (const src of cfg.sources) {
    if (!present.has(src.name)) continue;
    for (const c of src.defaultColumns ?? []) if (!cols.includes(c)) cols.push(c);
  }
  if (cols.length === 2) cols.push(MESSAGE);
  return cols;
}

/** Columns for aggregated rows: Insights' field order when known. */
export function aggregateColumns(rows: Row[], fields?: string[]): string[] {
  if (fields?.length) return fields.filter((f) => f !== SOURCE);
  const cols: string[] = [];
  for (const r of rows.slice(0, 50)) for (const k of Object.keys(r)) if (!cols.includes(k)) cols.push(k);
  return cols;
}

/** The value of a column for a row: a result field, or a path in the entry. */
export function cellValue(row: DisplayRow, col: string): string {
  if (col in row.raw) return row.raw[col];
  if (row.entry) return stringify(lookup(row.entry, col));
  return '';
}

function csvCell(v: string): string {
  return /[",\n\r]/.test(v) ? `"${v.replaceAll('"', '""')}"` : v;
}

export function toCSV(rows: DisplayRow[], cols: string[]): string {
  const lines = [cols.map(csvCell).join(',')];
  for (const r of rows) lines.push(cols.map((c) => csvCell(cellValue(r, c))).join(','));
  return lines.join('\n') + '\n';
}

export function toJSON(rows: DisplayRow[]): string {
  return JSON.stringify(
    rows.map((r) => (r.entry ? { '@timestamp': r.raw[TIMESTAMP], '@source': r.source, ...r.entry } : r.raw)),
    null,
    2,
  );
}

export function formatBytes(n: number): string {
  if (!n) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatCount(n: number): string {
  return new Intl.NumberFormat().format(Math.round(n));
}

export function download(name: string, content: string, type: string): void {
  const url = URL.createObjectURL(new Blob([content], { type }));
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Approximate width of one character of the 12px monospace table font. */
const CHAR_PX = 7.2;
const CELL_PADDING_PX = 16;
export const COLUMN_MIN_PX = 72;
export const COLUMN_MAX_PX = 420;
/** Rows inspected when sizing columns; enough to be representative, cheap on 10k rows. */
const SIZING_SAMPLE = 300;
const NUMERIC = /^-?\d+(\.\d+)?([eE][-+]?\d+)?$/;

export interface ColumnLayout {
  /** Minimum width in px, from the longest value in the sample. */
  min: number;
  /** Share of leftover space, proportional to the minimum width. */
  grow: number;
  /** All sampled values are numbers: right-align so the digits line up. */
  numeric: boolean;
}

/** Sizes each column from its header and a sample of its values, as text shows them. */
export function columnLayout(rows: DisplayRow[], cols: string[], text = cellValue): ColumnLayout[] {
  const sample = rows.slice(0, SIZING_SAMPLE);
  return cols.map((col) => {
    let chars = col.length;
    let numeric = sample.length > 0;
    let seen = 0;
    for (const row of sample) {
      const v = text(row, col);
      chars = Math.max(chars, v.length);
      if (v === '') continue;
      seen++;
      if (!NUMERIC.test(v)) numeric = false;
    }
    const min = Math.round(Math.min(COLUMN_MAX_PX, Math.max(COLUMN_MIN_PX, chars * CHAR_PX + CELL_PADDING_PX)));
    return { min, grow: Math.round((min / COLUMN_MIN_PX) * 10) / 10, numeric: numeric && seen > 0 };
  });
}

export function gridTemplate(layout: ColumnLayout[]): string {
  return layout.map((c) => `minmax(${c.min}px, ${c.grow}fr)`).join(' ');
}
